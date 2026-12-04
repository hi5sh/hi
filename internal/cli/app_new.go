package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// hi app new: the questions, the answers from a file, and making the app.

// appAnswers is what --from reads: app.json's fields, and a repository
// to clone instead of a new one.
type appAnswers struct {
	appConfig
	Clone  string `json:"clone,omitempty"`
	GitHub string `json:"github,omitempty"` // owner/name of a new private repository
	// GitLab is group/name on gitlab.com, or host/group/name on a GitLab
	// of one's own: a new private project there instead (app_gitlab.go).
	GitLab string `json:"gitlab,omitempty"`
	// Empty starts a new repository with only a README and the team's rules,
	// instead of a web app on Bun.
	Empty bool `json:"empty,omitempty"`
	// Adopt is a project someone else wrote to adopt (hi app adopt), from
	// Ref; Shallow fetches only its latest commit, and NoSurvey skips the
	// first task. PushToSource makes a clone or an adoption push its
	// merges back to where it came from, as a project of your own does.
	Adopt   string `json:"adopt,omitempty"`
	Ref     string `json:"ref,omitempty"`
	Shallow bool   `json:"shallow,omitempty"`
	// Full fetches the whole history of a project over 1 GB, which the
	// terminal asks about.
	Full         bool `json:"full,omitempty"`
	NoSurvey     bool `json:"no_survey,omitempty"`
	PushToSource bool `json:"push_to_source,omitempty"`
	// NetBirdKey is the setup key the dev box joins the team's NetBird
	// network with, once (app_dev.go).
	NetBirdKey string `json:"netbird_key,omitempty"`
	// NetBirdFrom is "server" when the dev box joins with the server's
	// reusable key (hi server netbird), read when the app is made: an
	// answers file never holds it.
	NetBirdFrom string `json:"netbird_from,omitempty"`
	// HeartbeatURL is the team's heartbeat, kept in its secrets, and
	// MachineHeartbeatURL this machine's, when it has none yet
	// (app_heartbeat.go).
	HeartbeatURL        string `json:"heartbeat_url,omitempty"`
	MachineHeartbeatURL string `json:"machine_heartbeat_url,omitempty"`
	// adoption is the adoption the wizard or the answers prepared.
	adoption *appAdoption
	// checked: the wizard checked Slack as it went.
	checked bool
}

func appNew(args []string, stdin io.Reader, stdout io.Writer) error {
	var name, from, folder string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--from" && i+1 < len(args):
			i++
			from = args[i]
		case strings.HasPrefix(args[i], "--from="):
			from = strings.TrimPrefix(args[i], "--from=")
		case args[i] == "--dir" && i+1 < len(args):
			i++
			folder = args[i]
		case strings.HasPrefix(args[i], "--dir="):
			folder = strings.TrimPrefix(args[i], "--dir=")
		case strings.HasPrefix(args[i], "-"):
			return usageError{"unknown option " + args[i]}
		case name == "":
			name = args[i]
		default:
			return usageError{"usage: hi app new <name> [--dir <folder>] [--from <file.json>]"}
		}
	}
	if err := appNeedsServer("hi app new"); err != nil {
		return err
	}
	if name == "" && from == "" && appStyled(stdin, stdout) {
		// The team's name is asked first: its folder is named after it.
		appSetupBanner(stdout, true, "", "")
		appSay(stdout, true, "A short name for the app, such as payments: lowercase letters, digits, and dashes.")
		var err error
		if name, err = appFieldAsk(stdin, stdout, "App name", false, func(answer string) error {
			if !appNamePattern.MatchString(answer) {
				return errors.New("an app's name starts with a letter and has lowercase letters, digits, and dashes, up to 20")
			}
			if _, err := loadTeam(answer); err == nil {
				return fmt.Errorf("app %s already exists in %s", answer, appDir(answer))
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if name == "" {
		return usageError{"usage: hi app new <name> [--dir <folder>] [--from <file.json>]"}
	}
	return appCreate(name, folder, from, nil, stdin, stdout)
}

// appCreate sets up a team, from the wizard or answers in a file, with a
// project that's new, cloned, or adopted (hi app adopt).
func appCreate(name, folder, from string, adopt *appAdoption, stdin io.Reader, stdout io.Writer) error {
	if !appNamePattern.MatchString(name) {
		return fmt.Errorf("an app's name starts with a letter and has lowercase letters, digits, and dashes, up to 20: %q", name)
	}
	if err := appCheckNotPageName(name); err != nil {
		return err
	}
	if _, err := loadTeam(name); err == nil {
		return fmt.Errorf("app %s already exists in %s", name, appDir(name))
	}
	dir, err := filepath.Abs(firstNonEmpty(folder, "app-"+name))
	if err != nil {
		return err
	}
	if fileExists(dir) {
		return fmt.Errorf("%s already exists; choose another folder with --dir", dir)
	}
	if vaultRemovedApp(name) {
		use := false
		if interactive(stdin, stdout) {
			fmt.Fprintf(stdout, "Settings from a removed app called %s are kept in the server's vault. Use them? [y/N] ", name)
			answer, _ := readLine(stdin)
			answer = strings.ToLower(strings.TrimSpace(answer))
			use = answer == "y" || answer == "yes"
		}
		// Not used, they stay in the history, under the new app's own
		// values, until hi app rm --purge.
		if use {
			if err := vaultReviveApp(name); err != nil {
				return err
			}
		}
	}
	if err := hermesInstalled(); err != nil {
		return err
	}

	var answers appAnswers
	var secrets appSecrets
	if from != "" {
		if answers, secrets, err = appAnswersFromFile(name, from); err != nil {
			return err
		}
		// A URL to clone that this machine can't push to is someone
		// else's project: adopted, unless the answers say to push there.
		if adopt == nil && answers.Adopt == "" && reviewIsURL(answers.Clone) {
			answers.Adopt, answers.Clone = answers.Clone, ""
		}
		adopt = appAdoptFromAnswers(adopt, answers)
	}
	if adopt != nil {
		defer adopt.discard()
		ok, err := adopt.prepare(dir, stdin, stdout)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("nothing was adopted or set up")
		}
		if adopt.Push {
			// A project of the owner's own: cloned, and pushed to, as before.
			answers.Clone, adopt = adopt.url, nil
		}
	}
	if from == "" {
		answers, secrets, err = appWizard(name, dir, adopt, stdin, stdout)
		if answers.adoption != nil && answers.adoption != adopt {
			defer answers.adoption.discard()
		}
		if err != nil {
			return err
		}
	} else {
		answers.adoption = adopt
	}
	if answers.adoption != nil {
		answers.adoption.GitHub = firstNonEmpty(answers.adoption.GitHub, answers.GitHub)
		answers.GitHub = answers.adoption.GitHub
	}
	config := answers.appConfig
	config.Name, config.Created = name, time.Now().UTC()
	if made := appFreeMadeAs(name); made != name {
		config.MadeAs = made
	}
	if config.Purpose == "" && answers.adoption != nil {
		config.Purpose = answers.adoption.summary.Description
	}
	if err := validateTeam(config); err != nil {
		return err
	}
	if config.OpenRouterFrom != "" {
		shared, ok := appSharedName(config.OpenRouterFrom)
		if !ok || !slices.Contains(appSharedKeyNames(), shared) {
			return fmt.Errorf("openrouter_from: the server has no shared key %q (hi server vault shared)", config.OpenRouterFrom)
		}
		secrets.OpenRouterAPIKey = ""
	}
	if config.ClaudeFrom != "" {
		shared, ok := appSharedName(config.ClaudeFrom)
		if !ok || !slices.Contains(appSharedKeyNames(), shared) {
			return fmt.Errorf("claude_from: the server has no shared key %q (hi server vault shared)", config.ClaudeFrom)
		}
		secrets.ClaudeToken = ""
	}
	if secrets.OpenRouterAPIKey == "" && config.OpenRouterFrom == "" {
		if key, err := readDotEnvValue(hermesEnvPath(), "OPENROUTER_API_KEY"); err != nil || key == "" {
			return errors.New(strings.ReplaceAll(errAppNoOpenRouterKey.Error(), "<name>", name))
		}
	}
	if !answers.checked {
		if err := appCheckSlack(config, secrets, stdout); err != nil {
			return err
		}
	}
	if answers.GitLab != "" {
		switch {
		case answers.GitHub != "":
			return errors.New("the project goes to GitHub or GitLab, not both")
		case answers.adoption != nil && answers.adoption.Shallow:
			return errors.New("a copy with only the latest commit can't go to a new GitLab project; leave out gitlab, or fetch the whole history")
		}
		if err := appCheckGitLab(answers.GitLab); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := appRegister(name, dir); err != nil {
		os.RemoveAll(dir)
		return err
	}
	if err := createTeamFolder(&config, secrets, answers.Clone, answers.Empty, answers.adoption, stdout); err != nil {
		os.RemoveAll(dir)
		os.Remove(filepath.Join(appsDir(), name))
		return err
	}
	// The new app may use the shared keys it was made with.
	var given []string
	for _, from := range []string{config.OpenRouterFrom, config.ClaudeFrom} {
		if shared, ok := appSharedName(from); ok && !slices.Contains(given, shared) {
			given = append(given, shared)
			if _, err := vaultSharedGive(shared, []string{name}, false, vaultActor()); err != nil {
				fmt.Fprintf(stdout, "The app is set up, but shared/%s isn't shared to it: %v\nTry again with: hi server vault shared give %s %s\n", shared, err, shared, name)
			}
		}
	}
	if len(given) > 0 {
		if err := writeTeamKeys(name, secrets); err != nil {
			fmt.Fprintf(stdout, "hi: the app's keys: %v\n", err)
		}
	}
	if answers.GitHub != "" {
		if err := appConnectGitHub(&config, answers.GitHub, stdout); err != nil {
			fmt.Fprintf(stdout, "The app is set up, but not on GitHub: %v\nTry again with: hi app github %s %s\n", err, name, answers.GitHub)
		}
	}
	if answers.GitLab != "" {
		if err := appConnectGitLab(&config, answers.GitLab, stdout); err != nil {
			fmt.Fprintf(stdout, "The app is set up, but not on GitLab: %v\nTry again with: hi app gitlab %s %s\n", err, name, answers.GitLab)
		}
	}
	applyTeamHeartbeats(name, answers, stdout)
	if answers.NetBirdKey == "" && answers.NetBirdFrom == appNetBirdFromServer {
		key, err := serverNetBirdKeyOf()
		if err != nil {
			fmt.Fprintf(stdout, "The app joins NetBird later: %v. Then: hi app dev %s netbird --server\n", err, name)
		}
		answers.NetBirdKey = key
	}
	if answers.NetBirdKey != "" {
		if err := setTeamDevNetBird(name, answers.NetBirdKey); err != nil {
			fmt.Fprintf(stdout, "The dev box isn't on NetBird: %v\nTry again with: hi app dev %s netbird\n", err, name)
		}
	}
	fmt.Fprintf(stdout, "\nTeam %s is ready in %s.\n", name, dir)
	for _, role := range appRoles(config) {
		member := config.Members[role]
		fmt.Fprintf(stdout, "  %-10s %s\n", role, appMemberLabel(member))
	}
	if config.Adopted != nil {
		fmt.Fprintf(stdout, "\nIn the dev box, ask your agent to survey %s first: it makes it run and maps it (the hi-dev-survey skill).\n", config.Adopted.Name)
	}
	fmt.Fprintf(stdout, "\nStart it with:\n  hi app up %s\n", name)
	return nil
}

// appAskProvider asks who pays for a Hermes member: OpenRouter, or the
// team's ChatGPT plan. On ChatGPT it signs the team in (once, for every
// role on it), offers the account's models, and checks the fallback, the
// same model on OpenRouter.
func appAskProvider(stdin io.Reader, stdout io.Writer, member *appMember, secrets *appSecrets, signIn *string) error {
	provider, err := appChoose(stdin, stdout, "         provider", []appOption{
		{appProviderOpenRouter, "pay per call, with the app's OpenRouter key"},
		{appProviderChatGPT, "a ChatGPT plan, falling back to OpenRouter"},
	}, appProviderOpenRouter)
	if err != nil {
		return err
	}
	if firstNonEmpty(provider, appProviderOpenRouter) == appProviderOpenRouter {
		member.Provider, member.Fallback = "", ""
		return nil
	}
	member.Provider = appProviderChatGPT
	if err := appAskChatGPTSignIn(stdin, stdout, secrets, signIn); err != nil {
		return err
	}
	grant := appChatGPTGrant{}
	if secrets.ChatGPT != nil {
		grant = *secrets.ChatGPT
	} else if grant, err = readCodexChatGPT(); err != nil {
		return err
	}
	models, err := chatGPTModels(grant)
	if err != nil {
		return err
	}
	return appAskChatGPTModel(stdin, stdout, member, models)
}

// appAskCodex signs the team in to ChatGPT for a Codex member, unless a
// role on it did already, and shows what it falls back to on OpenRouter.
// A machine whose Codex is on an API key keeps it, as before.
func appAskCodex(stdin io.Reader, stdout io.Writer, member *appMember, secrets *appSecrets, signIn *string) error {
	if _, err := readCodexChatGPT(); err != nil && *signIn == "" && fileExists(codexAuthPath()) {
		appNote(stdin, stdout, "         Codex here is on an API key; the reviewer keeps it.")
		return nil
	}
	if err := appAskChatGPTSignIn(stdin, stdout, secrets, signIn); err != nil {
		return err
	}
	model := firstNonEmpty(member.Model, defaultAgentModel("codex"))
	if model == "" {
		return nil
	}
	return appAskFallback(stdin, stdout, member, appFallbackModel(appMember{Agent: "codex", Model: model}))
}

// appAskChatGPTSignIn asks, once for the whole team, whose ChatGPT sign-in
// its roles on ChatGPT use, and signs the team in when it's its own.
func appAskChatGPTSignIn(stdin io.Reader, stdout io.Writer, secrets *appSecrets, signIn *string) error {
	if *signIn == "" {
		appNote(stdin, stdout, "         The app signs in to ChatGPT once, for every role on it: app signs in with a code on any device")
		appNote(stdin, stdout, "         (only the app's server refreshes it); machine uses this machine's, Codex's, which Codex refreshes.")
		answer, err := appChoose(stdin, stdout, "         ChatGPT sign-in", []appOption{
			{"app", "the app's own, with a code on any device"},
			{"machine", "this machine's, Codex's"},
		}, "app")
		if err != nil {
			return err
		}
		if answer == "machine" {
			if _, err := readCodexChatGPT(); err != nil {
				return err
			}
		}
		*signIn = answer
		if *signIn == "app" {
			grant, err := appChatGPTSignIn(stdout)
			if err != nil {
				return err
			}
			secrets.ChatGPT = &grant
			appNote(stdin, stdout, fmt.Sprintf("         Signed in: %s.", chatGPTPlanName(grant)))
		}
	}
	return nil
}

// appAskChatGPTModel asks a Hermes member's model from the plan's, and
// checks its fallback.
func appAskChatGPTModel(stdin io.Reader, stdout io.Writer, member *appMember, models []string) error {
	if chatGPTOffers(models, appDefaultLeadModel) {
		// The newest Sol, as the plan has it at each call.
		models = append([]string{appDefaultLeadModel}, models...)
	}
	offered := openAIOnChatGPT(member.Model)
	if !slices.Contains(models, offered) && len(models) > 0 {
		offered = models[0]
	}
	if len(models) > 0 && !appStyled(stdin, stdout) {
		appNote(stdin, stdout, fmt.Sprintf("         The plan offers %s.", strings.Join(models, ", ")))
	}
	var model string
	var err error
	if len(models) > 0 {
		var options []appOption
		for _, name := range models {
			options = append(options, appOption{value: name})
		}
		model, err = appChoose(stdin, stdout, "         model", options, offered)
	} else {
		model, err = appAskUntil(stdin, stdout, "         model", false, func(answer string) error {
			if answer == "" {
				return errors.New("give the model")
			}
			return nil
		})
	}
	if err != nil {
		return err
	}
	member.Model, member.Fallback = firstNonEmpty(model, offered), ""
	return appAskFallback(stdin, stdout, member, appFallbackModel(*member))
}

// appAskFallback checks a member's usual fallback is on OpenRouter, and
// asks for one that is when it isn't.
func appAskFallback(stdin io.Reader, stdout io.Writer, member *appMember, usual string) error {
	fallback := usual
	for {
		has, err := appOpenRouterHasModel(fallback)
		if err != nil {
			return err
		}
		if has {
			break
		}
		appNote(stdin, stdout, fmt.Sprintf("         OpenRouter has no %s to fall back on.", fallback))
		if fallback, err = appAskUntil(stdin, stdout, "         fallback on OpenRouter", false, func(answer string) error {
			if !agentModelName.MatchString(answer) {
				return fmt.Errorf("%q isn't a model name", answer)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if fallback != usual {
		member.Fallback = fallback
	}
	appNote(stdin, stdout, fmt.Sprintf("         Fallback: %s on OpenRouter.", fallback))
	return nil
}

// appAskClaude asks, once, for the team's own Claude token (Enter: this
// machine's sign-in), and shows what a Claude member falls back to on
// OpenRouter, asking for one when OpenRouter has none.
func appAskClaude(stdin io.Reader, stdout io.Writer, member *appMember, secrets *appSecrets, asked *bool) error {
	if !*asked {
		*asked = true
		appNote(stdin, stdout, "         Claude: a token of the app's own, from claude setup-token signed in to the account that pays")
		appNote(stdin, stdout, "         (it lasts a year), or Enter for this machine's sign-in.")
		var token string
		check := func(answer string) error {
			if answer == "" {
				_, err := boxClaudeSecret()
				return err
			}
			return appCheckClaudeToken(answer)
		}
		if appStyled(stdin, stdout) {
			answer, err := appFieldAsk(stdin, stdout, "Claude token [Enter: this machine's]", true, check)
			if err != nil {
				return err
			}
			token = answer
		} else {
			for attempt := 1; ; attempt++ {
				answer, err := appReadSecret(stdin, stdout, "         Claude token [Enter: this machine's]")
				if err == nil {
					err = check(answer)
				}
				if err == nil {
					token = answer
					break
				}
				if !isTerminal(stdin) || attempt == 5 || errors.Is(err, io.EOF) {
					return err
				}
				fmt.Fprintf(stdout, "  %v. Try again.\n", err)
			}
		}
		if token != "" {
			secrets.ClaudeToken, secrets.ClaudeSignedIn = token, time.Now().UTC()
		}
	}
	for {
		fallback, err := appClaudeFallback(*member)
		if err != nil {
			return err
		}
		has := false
		if fallback != "" {
			if has, err = appOpenRouterHasModel(fallback); err != nil {
				return err
			}
		}
		if has {
			appNote(stdin, stdout, fmt.Sprintf("         Fallback: %s on OpenRouter.", fallback))
			return nil
		}
		appNote(stdin, stdout, fmt.Sprintf("         OpenRouter has no fallback for %s.", firstNonEmpty(member.Model, "opus")))
		answer, err := appAskUntil(stdin, stdout, "         fallback on OpenRouter", false, func(answer string) error {
			if !agentModelName.MatchString(answer) {
				return fmt.Errorf("%q isn't a model name", answer)
			}
			return nil
		})
		if err != nil {
			return err
		}
		member.Fallback = answer
	}
}

func appAnswersFromFile(name, path string) (appAnswers, appSecrets, error) {
	var answers appAnswers
	data, err := os.ReadFile(path)
	if err != nil {
		return answers, appSecrets{}, err
	}
	if err := json.Unmarshal(data, &answers); err != nil {
		return answers, appSecrets{}, fmt.Errorf("%s: %w", path, err)
	}
	if answers.Members == nil {
		answers.Members = defaultTeamMembers()
	}
	secrets := appSecrets{SlackBotToken: os.Getenv("HI_APP_SLACK_BOT_TOKEN"), SlackAppToken: os.Getenv("HI_APP_SLACK_APP_TOKEN"),
		OpenRouterAPIKey: os.Getenv("HI_APP_OPENROUTER_API_KEY")}
	if appUsesServerSlack(answers.appConfig) {
		// The server's bot (hi_slack_one_app.md): no tokens of its own.
		secrets.SlackBotToken, secrets.SlackAppToken = "", ""
	} else if secrets.SlackBotToken == "" || secrets.SlackAppToken == "" {
		return answers, secrets, errors.New("set HI_APP_SLACK_BOT_TOKEN and HI_APP_SLACK_APP_TOKEN to the Slack app's tokens")
	}
	if token := os.Getenv("HI_APP_CLAUDE_TOKEN"); token != "" {
		if err := appCheckClaudeToken(token); err != nil {
			return answers, secrets, err
		}
		secrets.ClaudeToken, secrets.ClaudeSignedIn = token, time.Now().UTC()
	}
	if appUsesChatGPT(answers.appConfig) {
		// The team's own ChatGPT sign-in from a file, else this machine's.
		if path := os.Getenv("HI_APP_CHATGPT_AUTH"); path != "" {
			grant, err := readChatGPTAuthFile(path)
			if err != nil {
				return answers, secrets, err
			}
			secrets.ChatGPT = &grant
		} else if _, err := readCodexChatGPT(); err != nil {
			return answers, secrets, fmt.Errorf("a member is on ChatGPT: set HI_APP_CHATGPT_AUTH to a ChatGPT auth.json, or %w", err)
		}
	}
	return answers, secrets, nil
}

func appWizard(name, dir string, adopt *appAdoption, stdin io.Reader, stdout io.Writer) (appAnswers, appSecrets, error) {
	var answers appAnswers
	var secrets appSecrets
	config := &answers.appConfig
	config.Name = name
	config.Members = defaultTeamMembers()
	styled := appStyled(stdin, stdout)
	var err error

	appSetupBanner(stdout, styled, name, dir)
	// On the server's Slack app when it can be the app's bot
	// (hi_slack_one_app.md); else a Slack app of the app's own.
	serverToken, serverErr := appServerSlackReady()
	if serverErr == nil {
		config.Slack = appSlackServer
	}

	// The steps: on @hi the lead has no name or Slack app of its own to
	// give, and the purpose is no step (the GitHub description, when
	// adopted, or none).
	total, n := 9, 0
	if serverErr == nil {
		total = 7
	}
	step := func(title string) {
		n++
		appStep(stdout, styled, fmt.Sprintf("%d/%d %s", n, total, title))
	}
	if adopt != nil {
		config.Purpose = adopt.summary.Description
	}
	handle := appBotHandle(*config)
	if serverErr != nil {
		step("Lead")
		appSay(stdout, styled, "The lead talks with the people in the app's Slack channel. Its name is the Slack app's name.",
			"Give it a name of its own, such as a person's, or press Enter to call it "+name+".")
		leadName, err := appAskUntil(stdin, stdout, "Lead's name ["+name+"]", false, appCheckLeadName)
		if err != nil {
			return answers, secrets, err
		}
		if leadName != "" && leadName != name {
			lead := config.Members["lead"]
			lead.Name = leadName
			config.Members["lead"] = lead
		}
		handle = appBotHandle(*config)
		appSay(stdout, styled, "In Slack it's @"+handle+".")
	}

	if serverErr == nil {
		if err := appWizardServerSlack(stdin, stdout, styled, config, serverToken, step); err != nil {
			return answers, secrets, err
		}
	} else {
		step("Slack app")
		appSay(stdout, styled, "Each app has a Slack app of its own. Create it from this manifest:",
			"  api.slack.com/apps → Create New App → From a manifest → YAML → paste it → Create.")
		if err := appShowManifest(stdin, stdout, styled, *config); err != nil {
			return answers, secrets, err
		}
		appSay(stdout, styled, "The app token is on the page Slack opens, Basic Information → App-Level Tokens:",
			"generate one with the connections:write scope (xapp-…).")
		if secrets.SlackAppToken, err = appAskUntil(stdin, stdout, "App token", true, appCheckAppToken); err != nil {
			return answers, secrets, err
		}
		appSay(stdout, styled, "Then Install to Workspace; the bot token is under OAuth & Permissions (xoxb-…).")
		workspace := ""
		if secrets.SlackBotToken, err = appAskUntil(stdin, stdout, "Bot token", true, func(token string) error {
			workspace, err = appCheckBotToken(token)
			return err
		}); err != nil {
			return answers, secrets, err
		}
		appSay(stdout, styled, fmt.Sprintf("Slack: both tokens work, in workspace %s.", workspace))

		step("Channel")
		appSay(stdout, styled, "Invite the Slack app to the app's channel first: /invite @"+handle,
			"Then copy the channel's ID: click the channel's name; the ID is at the bottom (C…).")
		channel := ""
		if config.Channel, err = appAskUntil(stdin, stdout, "Channel ID", false, func(id string) error {
			channel, err = appCheckChannel(handle, secrets.SlackBotToken, id)
			return err
		}); err != nil {
			return answers, secrets, err
		}
		appSay(stdout, styled, fmt.Sprintf("Slack: the app is in #%s.", channel))
		appSay(stdout, styled, "A second channel for operations and security, optional: incidents, warnings, downtime,",
			"advisories, keys, and access, for the people with the know-how. A private one, for owners and developers.",
			"Without it, all of that goes to the main channel. Invite the app there too.")
		if config.OpsChannel, err = appAskUntil(stdin, stdout, "Ops channel ID [Enter: none]", false, func(id string) error {
			if id == "" {
				return nil
			}
			if id == config.Channel {
				return errors.New("that's the main channel; the ops channel is a second one")
			}
			channel, err = appCheckChannel(handle, secrets.SlackBotToken, id)
			return err
		}); err != nil {
			return answers, secrets, err
		}
		if config.OpsChannel != "" {
			appSay(stdout, styled, fmt.Sprintf("Slack: the app is in #%s, for operations.", channel))
		}
	}

	step("People")
	appSay(stdout, styled, "Owners build the app in the dev box and release it from the dev page. Give Slack member IDs,",
		"separated by commas: a person's profile → ⋯ → Copy member ID (U…).")
	owners, err := appAskUntil(stdin, stdout, "Owners", false, appCheckPeople)
	if err != nil {
		return answers, secrets, err
	}
	config.Owners = splitList(owners)
	if appUsesServerSlack(*config) {
		// The owners into the app's channel (hi_slack_one_app.md); the
		// server's admins add people to the ops channel themselves.
		if err := appSlackInvite(serverToken, config.Channel, appSlackIDs(config.Owners)); err != nil {
			appSay(stdout, styled, fmt.Sprintf("Slack didn't invite the owners to %s: %v. Invite them there yourself.", config.Channel, err))
		}
	}

	step("Agents")
	if styled {
		appSay(stdout, styled, "Each role's agent and model, and for Hermes who pays: OpenRouter, or a ChatGPT plan (falling",
			"back to OpenRouter), and how hard it thinks. Enter keeps what's offered.")
	} else {
		appSay(stdout, styled, "Each role's agent (claude, codex, or hermes) and model, and for Hermes who pays: OpenRouter, or a",
			"ChatGPT plan (falling back to OpenRouter), and how hard it thinks. Enter keeps what's offered.")
	}
	chatGPTSignIn := "" // app or machine, once asked
	claudeAsked := false
	for _, role := range appRoles(*config) {
		member := config.Members[role]
		if styled {
			err = appAskMemberStyled(stdin, stdout, *config, role, &member)
		} else {
			err = appAskMemberLine(stdin, stdout, *config, role, &member)
		}
		if err != nil {
			return answers, secrets, err
		}
		if member.Agent == "hermes" {
			if err := appAskProvider(stdin, stdout, &member, &secrets, &chatGPTSignIn); err != nil {
				return answers, secrets, err
			}
		}
		if member.Agent == "claude" {
			if err := appAskClaude(stdin, stdout, &member, &secrets, &claudeAsked); err != nil {
				return answers, secrets, err
			}
		}
		if member.Agent == "codex" {
			if err := appAskCodex(stdin, stdout, &member, &secrets, &chatGPTSignIn); err != nil {
				return answers, secrets, err
			}
		}
		var efforts []appOption
		for _, effort := range agentEfforts {
			efforts = append(efforts, appOption{value: effort})
		}
		effort, err := appChoose(stdin, stdout, "         effort", efforts, appDefaultEffort)
		if err != nil {
			return answers, secrets, err
		}
		if member.Effort = effort; effort == appDefaultEffort {
			member.Effort = ""
		}
		config.Members[role] = member
	}

	step("Models")
	if appUsesChatGPT(*config) {
		appSay(stdout, styled, "OpenRouter is what the roles on ChatGPT fall back on, and the lead's memory and the app itself",
			"use it. Give the app a key of its")
	} else {
		appSay(stdout, styled, "The lead, and the app itself, use models through OpenRouter. Give the app a key of its")
	}
	appSay(stdout, styled, "own (openrouter.ai/settings/keys), so its use is billed and limited apart, or press Enter for this",
		"machine's (Hermes'). No box ever holds the key; nobody needs to paste one into Slack.")
	if shared := appSharedKeyNames(); len(shared) > 0 {
		appSay(stdout, styled, "Or: a shared key's name ("+strings.Join(shared, ", ")+"), one key several apps use; own for a key of its own you give.")
		choice, err := appAskUntil(stdin, stdout, "OpenRouter key [Enter: this machine's]", false, func(text string) error {
			text = strings.TrimPrefix(strings.TrimSpace(text), "shared/")
			if text == "" || text == "own" || text == "machine" || slices.Contains(shared, text) {
				return nil
			}
			return fmt.Errorf("%s isn't one: %s", text, strings.Join(append(shared, "own", "machine"), ", "))
		})
		if err != nil {
			return answers, secrets, err
		}
		choice = strings.TrimPrefix(strings.TrimSpace(choice), "shared/")
		switch choice {
		case "", "machine":
		case "own":
			if secrets.OpenRouterAPIKey, err = appAskOpenRouterKey(stdin, stdout, "OpenRouter key"); err != nil {
				return answers, secrets, err
			}
		default:
			if err := appCheckSharedOpenRouter(choice); err != nil {
				return answers, secrets, err
			}
			config.OpenRouterFrom = "shared/" + choice
		}
	} else if secrets.OpenRouterAPIKey, err = appAskOpenRouterKey(stdin, stdout, "OpenRouter key [Enter: this machine's]"); err != nil {
		return answers, secrets, err
	}

	step("Code")
	appSay(stdout, styled, "The app keeps its own copy of the project in "+filepath.Join(dir, "repo")+".")
	if adopt != nil {
		if adopt.local != "" {
			appSay(stdout, styled, fmt.Sprintf("It's a copy of %s, without its history: nothing there changes.", adopt.local))
		} else {
			appSay(stdout, styled, fmt.Sprintf("It's %s, adopted: the app never pushes to it.", adopt.displayName()))
		}
		answers.adoption = adopt
	} else if err := appAskRepository(stdin, stdout, styled, dir, &answers); err != nil {
		return answers, secrets, err
	}
	adoption := answers.adoption
	switch {
	case adoption != nil && (adoption.GitHub != "" || adoption.Shallow):
		if adoption.Shallow {
			appSay(stdout, styled, "With only its latest commit, the copy stays on this machine.")
		}
	case adoption != nil:
		appSay(stdout, styled, "Keep the app's copy on GitHub too? Give owner/name, and hi creates a private repository with",
			"the project's history, with this machine's GitHub sign-in (gh); the app pushes every merge there.",
			"For GitLab, give gitlab.com/group/name, or your GitLab's host/group/name, with its sign-in (glab).")
	case answers.Clone == "":
		appSay(stdout, styled, "Put it on GitHub too? Give owner/name, such as octocat/world-clock, and hi creates a private",
			"repository with this machine's GitHub sign-in (gh); the app pushes every merge there.",
			"For GitLab, give gitlab.com/group/name, or your GitLab's host/group/name, with its sign-in (glab).")
	}
	if answers.Clone == "" && !(adoption != nil && (adoption.GitHub != "" || adoption.Shallow)) {
		var place string
		if place, err = appAskUntil(stdin, stdout, "GitHub or GitLab [Enter: none, it stays on this machine]", false, func(name string) error {
			switch {
			case name == "":
				return nil
			case appIsGitLabAnswer(name):
				return appCheckGitLab(name)
			}
			return appCheckGitHub(name)
		}); err != nil {
			return answers, secrets, err
		}
		if appIsGitLabAnswer(place) {
			answers.GitLab = place
		} else {
			answers.GitHub = place
		}
	}

	step("Network")
	appSay(stdout, styled, "The app's addresses are on your NetBird network, and the owners build in its dev box over SSH there.")
	if styled {
		appSay(stdout, styled, strings.Split(strings.TrimRight(appDevNetBirdHelp(name), "\n"), "\n")...)
	} else {
		fmt.Fprint(stdout, appDevNetBirdHelp(name))
	}
	prompt := "NetBird setup key [Enter: later, with hi app dev " + name + " netbird]"
	if serverHasNetBirdKey() {
		appSay(stdout, styled, "The server keeps a NetBird setup key for its apps. Press Enter to join with it, give another key for another network, or type later.")
		prompt = "NetBird setup key [Enter: the server's]"
	}
	key, err := appReadSecret(stdin, stdout, prompt)
	if err != nil && !errors.Is(err, io.EOF) {
		return answers, secrets, err
	}
	switch key = strings.TrimSpace(key); {
	case key == "" && serverHasNetBirdKey():
		answers.NetBirdFrom = appNetBirdFromServer
	case strings.EqualFold(key, "later"):
	default:
		answers.NetBirdKey = key
	}
	// Without a terminal, answers that end before it keep the default.
	if err := appAskAddresses(stdin, stdout, styled, config); err != nil && !errors.Is(err, io.EOF) {
		return answers, secrets, err
	}

	step("Heartbeats")
	if err := appAskHeartbeats(stdin, stdout, styled, &answers); err != nil && !errors.Is(err, io.EOF) {
		return answers, secrets, err
	}
	answers.checked = true
	return answers, secrets, nil
}

// appAskMemberLine asks a role's agent and model on one line, as
// agent:model.
func appAskMemberLine(stdin io.Reader, stdout io.Writer, config appConfig, role string, member *appMember) error {
	offered := member.Agent + appModelSuffix(member.Model)
	answer, err := appAskUntil(stdin, stdout, fmt.Sprintf("%-8s [%s]", role, offered), false, func(answer string) error {
		agent, model, _ := strings.Cut(firstNonEmpty(answer, offered), ":")
		return appCheckMember(config, role, appMember{Agent: strings.TrimSpace(agent), Model: strings.TrimSpace(model)})
	})
	if err != nil {
		return err
	}
	agent, model, _ := strings.Cut(firstNonEmpty(answer, offered), ":")
	member.Agent, member.Model = strings.TrimSpace(agent), strings.TrimSpace(model)
	return nil
}

// appAskMemberStyled asks a role's agent from a list, the lead's being
// Hermes, then its model, offering the agent's usual one.
func appAskMemberStyled(stdin io.Reader, stdout io.Writer, config appConfig, role string, member *appMember) error {
	agent := member.Agent
	if role != "lead" {
		var err error
		if agent, err = appChoose(stdin, stdout, role, []appOption{
			{"claude", "Claude Code"},
			{"codex", "Codex"},
			{"hermes", "Hermes"},
		}, member.Agent); err != nil {
			return err
		}
	} else {
		(&styledUI{in: stdin, out: stdout}).answered(role, "hermes")
	}
	offered := member.Model
	if agent != member.Agent {
		offered = defaultAgentModel(agent)
	}
	question := role + "'s model [" + firstNonEmpty(offered, "the agent's own") + "]"
	model, err := appAskUntil(stdin, stdout, question, false, func(answer string) error {
		return appCheckMember(config, role, appMember{Agent: agent, Model: firstNonEmpty(answer, offered)})
	})
	if err != nil {
		return err
	}
	member.Agent, member.Model = agent, firstNonEmpty(model, offered)
	return nil
}

// appCheckMember checks one role's agent and model, with the others'.
func appCheckMember(config appConfig, role string, member appMember) error {
	if role == "lead" && member.Agent != "hermes" {
		return errors.New("the lead is Hermes")
	}
	if !agentKinds[member.Agent] {
		return fmt.Errorf("the agent is claude, codex, or hermes, not %q", member.Agent)
	}
	if member.Model != "" && !agentModelName.MatchString(member.Model) {
		return fmt.Errorf("%q isn't a model name", member.Model)
	}
	if coder := config.Members["coder"]; role == "reviewer" && coder.Agent == member.Agent && coder.Model == member.Model {
		return errors.New("the reviewer must be a different agent or model from the coder")
	}
	return nil
}

// appAskRepository asks what the team's project starts from: a new web
// app, an empty repository, a team template, or someone's project.
func appAskRepository(stdin io.Reader, stdout io.Writer, styled bool, dir string, answers *appAnswers) error {
	var offered []*templateLayer
	if catalog, err := loadTemplateCatalog(io.Discard); err == nil {
		offered = appTemplates(catalog)
	}
	templates := map[string]bool{}
	for _, template := range offered {
		templates[firstNonEmpty(template.key, template.Name)] = true
	}
	check := func(answer string) error {
		if answer == "" || answer == "new" || answer == "empty" || templates[answer] || !reviewIsURL(answer) {
			return nil
		}
		// Someone else's project, or one of yours to push to.
		adoption := &appAdoption{Source: answer}
		ok, err := adoption.prepare(dir, stdin, stdout)
		switch {
		case err != nil:
			return err
		case !ok:
			return errors.New("not adopted; give another, or press Enter for a new app")
		case adoption.Push:
			answers.Clone = adoption.url
		default:
			answers.adoption = adoption
		}
		return nil
	}
	var clone string
	var err error
	if styled {
		options := []appOption{
			{"new", "a new web app: a blank page on Bun, with a database, tests, and the helper's chat"},
			{"empty", "a repository with only a README"},
		}
		for _, template := range offered {
			options = append(options, appOption{firstNonEmpty(template.key, template.Name), template.Summary})
		}
		options = append(options, appOption{"adopt", "someone's project, such as github.com/owner/name, or a folder here"})
		if clone, err = appChoose(stdin, stdout, "Project", options, "new"); err != nil {
			return err
		}
		if clone == "adopt" {
			appSay(stdout, styled, "The app works on its own copy and never pushes to theirs. A folder on this machine is cloned,",
				"and its owner pulls from the app.")
			if clone, err = appAskUntil(stdin, stdout, "Project to adopt", false, func(answer string) error {
				if answer == "" {
					return errors.New("give github.com/owner/name, a URL, or a folder")
				}
				return check(answer)
			}); err != nil {
				return err
			}
		}
	} else {
		appSay(stdout, styled, "Enter starts a new web app there: a blank page on Bun, with a database and tests, and the",
			"helper's chat on every page. Type empty for a repository with only a README. Or give a project",
			"someone else wrote, such as github.com/owner/name, to adopt it: the app works on its own copy",
			"and never pushes to theirs. A folder on this machine is cloned, and its owner pulls from the app.")
		if len(offered) > 0 {
			fmt.Fprintln(stdout, "Or name an app template, a web app ready for a kind of work:")
			for _, template := range offered {
				fmt.Fprintf(stdout, "  %-20s %s\n", firstNonEmpty(template.key, template.Name), template.Summary)
			}
		}
		if clone, err = appAskUntil(stdin, stdout, "Repository [new]", false, check); err != nil {
			return err
		}
	}
	switch {
	case answers.adoption != nil || answers.Clone != "":
	case clone == "" || clone == "new":
	case clone == "empty":
		answers.Empty = true
	case templates[clone]:
		answers.Template = clone
	default:
		answers.Clone = clone
	}
	return nil
}

// appAskUntil asks until check accepts the answer; Enter gives "". In a
// terminal a wrong answer is asked again; otherwise it ends the setup.
func appAskUntil(stdin io.Reader, stdout io.Writer, question string, secret bool, check func(string) error) (string, error) {
	if appStyled(stdin, stdout) {
		return appFieldAsk(stdin, stdout, question, secret, check)
	}
	for attempt := 1; ; attempt++ {
		var answer string
		var err error
		if secret {
			answer, err = appAskSecret(stdin, stdout, question)
		} else {
			fmt.Fprintf(stdout, "%s: ", question)
			var line string
			line, err = readLine(stdin)
			if !isTerminal(stdin) {
				fmt.Fprintln(stdout)
			}
			if errors.Is(err, io.EOF) && line != "" {
				err = nil
			}
			answer = strings.TrimSpace(stripTerminalCodes(line))
		}
		if err == nil {
			if err = check(answer); err == nil {
				return answer, nil
			}
		}
		if !isTerminal(stdin) || attempt == 5 || errors.Is(err, io.EOF) {
			return "", err
		}
		fmt.Fprintf(stdout, "  %v. Try again.\n", err)
	}
}

func appCheckBotToken(token string) (string, error) {
	if !strings.HasPrefix(token, "xoxb-") {
		return "", errors.New("the bot token starts with xoxb-; it is under OAuth & Permissions")
	}
	workspace, _, err := appSlack.botIdentity(token)
	if err != nil {
		return "", fmt.Errorf("Slack refused the bot token: %w", err)
	}
	if missing := appMissingScopes(token); len(missing) > 0 {
		return "", fmt.Errorf("%s, and paste the bot token again", appScopesAdvice(missing))
	}
	return workspace, nil
}

func appCheckAppToken(token string) error {
	if !strings.HasPrefix(token, "xapp-") {
		return errors.New("the app token starts with xapp-; generate one under Basic Information → App-Level Tokens")
	}
	if err := appSlack.checkAppToken(token); err != nil {
		return fmt.Errorf("Slack refused the app token (it needs connections:write, and Socket Mode on): %w", err)
	}
	return nil
}

// appCheckChannel checks the app, @handle in Slack, is in the channel.
func appCheckChannel(handle, botToken, id string) (string, error) {
	if !slackIDPattern.MatchString(id) {
		return "", fmt.Errorf("a channel ID looks like C07ABC123, not %q", id)
	}
	channel, member, err := appSlack.channel(botToken, id)
	if err != nil {
		return "", fmt.Errorf("the app can't see channel %s (invite it with /invite @%s): %w", id, handle, err)
	}
	if !member {
		return "", fmt.Errorf("the app isn't in #%s yet; invite it there with /invite @%s", channel, handle)
	}
	return channel, nil
}

func appCheckPeople(answer string) error {
	ids := splitList(answer)
	if len(ids) == 0 {
		return errors.New("give at least one member ID")
	}
	for _, id := range ids {
		// Someone outside Slack, or not in the app's workspace, is their
		// email (hi_people.md).
		if appIsEmail(appPersonID(id)) {
			continue
		}
		if !slackIDPattern.MatchString(id) || (!strings.HasPrefix(id, "U") && !strings.HasPrefix(id, "W")) {
			return fmt.Errorf("a member ID looks like U07ABC123, or an email address, not %q", id)
		}
	}
	return nil
}

// stripTerminalCodes removes escape sequences a terminal may send, such as
// the markers around a paste.
func stripTerminalCodes(text string) string {
	return terminalCodes.ReplaceAllString(text, "")
}

var terminalCodes = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b`)

func appModelSuffix(model string) string {
	if model == "" {
		return ""
	}
	return ":" + model
}

func appMemberLabel(member appMember) string {
	label := agentDisplayName(member.Agent)
	if member.Model != "" {
		label += ", " + member.Model
	}
	switch {
	case appProvider(member) == appProviderChatGPT && firstNonEmpty(member.Fallback, appFallbackModel(member)) == "":
		label += " on ChatGPT, falling back to OpenRouter"
	case appProvider(member) == appProviderChatGPT:
		label += " on ChatGPT, falling back to " + firstNonEmpty(member.Fallback, appFallbackModel(member)) + " on OpenRouter"
	case member.Agent == "claude" && member.Fallback != "":
		label += " on Claude, falling back to " + member.Fallback + " on OpenRouter"
	case member.Agent == "claude":
		label += " on Claude, falling back to OpenRouter"
	}
	if effort := appEffort(member); effort != appDefaultEffort {
		label += ", effort " + effort
	}
	if member.Bundle != "" {
		label += ", bundle " + member.Bundle
	}
	return label
}

// appDefaultEffort is how hard a member thinks unless app.json says.
const appDefaultEffort = "medium"

func appEffort(member appMember) string { return firstNonEmpty(member.Effort, appDefaultEffort) }

// appRoles lists the lead first, then the others by name.
func appRoles(config appConfig) []string {
	roles := []string{}
	for role := range config.Members {
		if role != "lead" {
			roles = append(roles, role)
		}
	}
	sort.Strings(roles)
	if _, ok := config.Members["lead"]; ok {
		roles = append([]string{"lead"}, roles...)
	}
	return roles
}

func splitList(text string) []string {
	// nil, not an empty list, when there is nothing: app.json leaves it out.
	return append([]string(nil), strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' })...)
}

// appAsk asks one question; Enter takes the fallback.
func appAsk(stdin io.Reader, stdout io.Writer, question, fallback string) (string, error) {
	if appStyled(stdin, stdout) {
		hint := ""
		if fallback != "" {
			hint = " [" + fallback + "]"
		}
		answer, err := appFieldAsk(stdin, stdout, question+hint, false, func(answer string) error {
			if answer == "" && fallback == "" {
				return errors.New("give an answer")
			}
			return nil
		})
		return firstNonEmpty(answer, fallback), err
	}
	if fallback != "" {
		fmt.Fprintf(stdout, "%s [%s]: ", question, fallback)
	} else {
		fmt.Fprintf(stdout, "%s: ", question)
	}
	line, err := readLine(stdin)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if !isTerminal(stdin) {
		fmt.Fprintln(stdout)
	}
	if line = strings.TrimSpace(stripTerminalCodes(line)); line != "" {
		return line, nil
	}
	if fallback != "" {
		return fallback, nil
	}
	if errors.Is(err, io.EOF) {
		return "", fmt.Errorf("no answer for %s", strings.ToLower(question))
	}
	return appAsk(stdin, stdout, question, fallback)
}

// appAskSecret reads a token without showing it.
func appAskSecret(stdin io.Reader, stdout io.Writer, label string) (string, error) {
	value, err := appReadSecret(stdin, stdout, label)
	if err == nil && value == "" {
		err = fmt.Errorf("no %s was entered", strings.ToLower(label))
	}
	return value, err
}

// appReadSecret reads a secret without showing it; Enter gives "".
func appReadSecret(stdin io.Reader, stdout io.Writer, label string) (string, error) {
	if appStyled(stdin, stdout) {
		return appFieldAsk(stdin, stdout, label, true, func(string) error { return nil })
	}
	var value string
	if file, ok := stdin.(*os.File); ok && isTerminal(stdin) {
		fmt.Fprintf(stdout, "%s (paste it; it shows as *): ", label)
		secret, err := readSecret(file, stdout)
		fmt.Fprintln(stdout)
		if err != nil {
			return "", err
		}
		value = string(secret)
	} else {
		// Piped in, as the admin page does: no prompt, which would end
		// up in the command's output.
		line, err := readLine(stdin)
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		value = line
	}
	return strings.TrimSpace(stripTerminalCodes(value)), nil
}

// appWizardServerSlack is the wizard's channel step on the server's Slack
// app: the app's channel, made by hi or picked after /invite @hi. Its
// operations go to the server's ops channel (hi_slack_one_ops_channel.md).
func appWizardServerSlack(stdin io.Reader, stdout io.Writer, styled bool, config *appConfig, token string, step func(string)) error {
	feed := appServerOpsFeed()
	if feed == "" {
		return errors.New("the server's Slack app has no ops channel; set it first: hi server slack ops <channel ID>")
	}
	config.OpsChannel = feed
	step("Channel")
	appSay(stdout, styled, "The app's bot is the server's Slack app, @"+appServerBotHandle+". The app's channel is for the people",
		"who use and shape it. Its operations go to the server's ops channel ("+feed+"), with the other apps.")
	answer, err := appAsk(stdin, stdout, "Have hi make the app's channel? [Y/n]", "")
	if err != nil {
		return err
	}
	if answer = strings.ToLower(strings.TrimSpace(answer)); answer == "" || answer == "y" || answer == "yes" {
		mainName, err := appAskUntil(stdin, stdout, "App channel's name ["+config.Name+"]", false, func(text string) error {
			_, err := appSlackChannelName(firstNonEmpty(text, config.Name))
			return err
		})
		if err != nil {
			return err
		}
		mainName, _ = appSlackChannelName(firstNonEmpty(mainName, config.Name))
		main, err := appSlackMakeChannel(token, mainName, false, nil)
		if err == nil {
			config.Channel = main
			appSay(stdout, styled, "Slack: made #"+mainName+".")
			return nil
		}
		appSay(stdout, styled, fmt.Sprintf("%v. Use a channel you made instead.", err))
	}
	return appWizardPickChannel(stdin, stdout, styled, config, token, feed)
}

// appWizardPickChannel asks for the app's channel, made before, with @hi
// in it.
func appWizardPickChannel(stdin io.Reader, stdout io.Writer, styled bool, config *appConfig, token, feed string) error {
	var err error
	appSay(stdout, styled, "Invite the bot to the channel first: /invite @"+appServerBotHandle,
		"Then copy the channel's ID: click the channel's name; the ID is at the bottom (C…).")
	var channel string
	if config.Channel, err = appAskUntil(stdin, stdout, "Channel ID", false, func(id string) error {
		if id == feed {
			return errors.New("that's the server's ops channel; the app channel is the app's own")
		}
		channel, err = appCheckChannel(appServerBotHandle, token, id)
		return err
	}); err != nil {
		return err
	}
	appSay(stdout, styled, fmt.Sprintf("Slack: @%s is in #%s.", appServerBotHandle, channel))
	return nil
}

// appCheckSlack checks both tokens and that the bot is in the channel.
func appCheckSlack(config appConfig, secrets appSecrets, stdout io.Writer) error {
	if appUsesServerSlack(config) {
		// The server's bot, in both channels.
		token, err := appServerSlackReady()
		if err != nil {
			return err
		}
		for _, id := range config.appChannels() {
			channel, err := appCheckChannel(appServerBotHandle, token, id)
			if err != nil {
				return err
			}
			fmt.Fprintf(stdout, "Slack: @%s is in #%s.\n", appServerBotHandle, channel)
		}
		return nil
	}
	workspace, err := appCheckBotToken(secrets.SlackBotToken)
	if err != nil {
		return err
	}
	if err := appCheckAppToken(secrets.SlackAppToken); err != nil {
		return err
	}
	channel, err := appCheckChannel(appBotHandle(config), secrets.SlackBotToken, config.Channel)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Slack: workspace %s, channel #%s.\n", workspace, channel)
	if config.OpsChannel != "" {
		ops, err := appCheckChannel(appBotHandle(config), secrets.SlackBotToken, config.OpsChannel)
		if err != nil {
			return fmt.Errorf("the ops channel: %w", err)
		}
		fmt.Fprintf(stdout, "Slack: ops channel #%s.\n", ops)
	}
	return nil
}

// createTeamFolder makes the folder, the repository, and the lead's first
