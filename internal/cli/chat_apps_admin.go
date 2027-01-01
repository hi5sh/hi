package cli

// The apps in the chat as an admin has them: a switch, who, the coders and
// who pays them, the limits, and numbers. No names of apps, and nothing of
// what is in them.

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

// chatAppsChange is a change to the apps' part of the settings.
type chatAppsChange struct {
	// Switch is on or off: the apps', or a coder's.
	Switch string `json:"switch,omitempty"`
	Who    string `json:"who,omitempty"`
	Coder  string `json:"coder,omitempty"`
	First  bool   `json:"first,omitempty"` // it builds when nobody is chosen
	// Member is who pays the coder, its model, fallback and effort: the
	// change an app's role takes.
	Member     memberChange `json:"member,omitzero"`
	NoFallback *bool        `json:"no_fallback,omitempty"`
	// Models and Efforts are what people may choose on the card.
	Models  *[]string `json:"models,omitempty"`
	Efforts *[]string `json:"efforts,omitempty"`
	// From is the shared Claude token of the plan, or machine.
	From   string         `json:"from,omitempty"`
	Limits *chatAppLimits `json:"limits,omitempty"`
	App    string         `json:"app,omitempty"`
}

func chatAppsWhoWords(config chatConfig) string {
	if config.Apps.Who == chatAppsAll {
		return "everyone who has Chat"
	}
	return "the server's admins"
}

var chatEfforts = []string{"low", "medium", "high", "xhigh", "max"}

// chatAppsDo makes one change to the apps, and says what it did.
func chatAppsDo(change chatChange, by string) (string, error) {
	config, _ := loadChatConfig()
	ask := chatAppsChange{}
	if change.Apps != nil {
		ask = *change.Apps
	}
	set := func(what string, edit func(*chatAppsConfig) error) error {
		if _, err := changeChatConfig(func(c *chatConfig) error { return edit(&c.Apps) }); err != nil {
			return err
		}
		adminRecord(by, "", what)
		return nil
	}
	switch change.What {
	case "apps":
		if ask.Who != "" && ask.Who != chatWhoAdmins && ask.Who != chatAppsAll {
			return "", fmt.Errorf("apps are for %s or %s", chatWhoAdmins, chatAppsAll)
		}
		if ask.Switch == "off" {
			if err := set("turned apps in the chat off", func(c *chatAppsConfig) error { c.On = false; return nil }); err != nil {
				return "", err
			}
			if _, err := chatVersion(); err != nil {
				chatStopAllApps() // the service would have
			}
			return "Apps in Chat are off. They stop within seconds, and are kept.", nil
		}
		if ask.Switch != "on" && ask.Switch != "" {
			return "", errors.New("apps are on or off")
		}
		next := config
		next.Apps.On, next.Apps.Who = next.Apps.On || ask.Switch == "on", firstNonEmpty(ask.Who, next.Apps.Who)
		if next.Apps.On {
			if problem := chatAppsProblem(next); problem != "" {
				return "", errors.New(problem)
			}
		}
		if err := set("gave apps in the chat to "+chatAppsWhoWords(next), func(c *chatAppsConfig) error { c.On, c.Who = next.Apps.On, next.Apps.Who; return nil }); err != nil {
			return "", err
		}
		if !next.Apps.On {
			return "Apps in Chat are for " + chatAppsWhoWords(next) + ", when they are on.", nil
		}
		text := "Apps in Chat are on, for " + chatAppsWhoWords(next) + "."
		if domain := chatAppsDomain(next); domain != "" {
			text += " Each has an address of its own, <app>." + domain + ". The name and its certificate are there in a few minutes."
		}
		return text, nil
	case "apps-coder":
		if !slices.Contains(chatCoderKinds, ask.Coder) {
			return "", fmt.Errorf("the coders are %s", strings.Join(chatCoderKinds, " and "))
		}
		coder := config.Apps.coder(ask.Coder)
		coder.Models, coder.Efforts = slices.Clone(coder.Models), slices.Clone(coder.Efforts)
		if ask.Switch != "" {
			if ask.Switch != "on" && ask.Switch != "off" {
				return "", errors.New("a coder is on or off")
			}
			coder.Off = ask.Switch == "off"
		}
		if ask.Member.Fallback == "off" {
			no := true
			ask.NoFallback, ask.Member.Fallback = &no, ""
		} else if ask.Member.Fallback != "" && ask.NoFallback == nil {
			no := false
			ask.NoFallback = &no
		}
		if ask.NoFallback != nil {
			coder.NoFallback = *ask.NoFallback
		}
		if ask.Member.Effort != "" && !slices.Contains(chatEfforts, ask.Member.Effort) {
			return "", fmt.Errorf("the effort is one of %s", strings.Join(chatEfforts, ", "))
		}
		if provider := ask.Member.Provider; provider != "" && provider != appProviderOpenRouter && provider != appProvider(appMember{Agent: ask.Coder}) {
			return "", fmt.Errorf("%s is paid by %s or %s", agentDisplayName(ask.Coder), appProviderOpenRouter, appProvider(appMember{Agent: ask.Coder}))
		}
		payer := appProvider(coder.Member)
		if ask.Member != (memberChange{}) {
			if err := ask.Member.apply(&coder.Member, readCodexChatGPT); err != nil {
				return "", err
			}
			if appProvider(coder.Member) == appProviderOpenRouter && coder.Member.Model == "" {
				coder.Member.Model = chatCoderStart(ask.Coder).Member.Model
			}
		}
		if appProvider(coder.Member) != payer {
			coder.Models = nil // they were another payer's
		}
		if ask.Models != nil {
			coder.Models = nil
			for _, model := range *ask.Models {
				if model = strings.TrimSpace(model); model == "" || slices.Contains(coder.Models, model) {
					continue
				}
				member := coder.Member
				member.Model = model
				if err := appCheckModelListed(member); err != nil {
					return "", err
				}
				coder.Models = append(coder.Models, model)
			}
		}
		if ask.Efforts != nil {
			coder.Efforts = nil
			for _, effort := range chatEfforts {
				if slices.Contains(*ask.Efforts, effort) {
					coder.Efforts = append(coder.Efforts, effort)
				}
			}
		}
		from := config.Apps.ClaudeFrom
		if ask.From != "" {
			if ask.Coder != "claude" {
				return "", errors.New("a shared token is for Claude Code's plan")
			}
			if from = strings.TrimPrefix(ask.From, "shared/"); from == "machine" {
				from = ""
			} else if token, err := vaultSharedValue(from); err != nil {
				return "", err
			} else if err := appCheckClaudeToken(strings.TrimSpace(token)); err != nil {
				return "", fmt.Errorf("shared/%s: %w", from, err)
			}
		}
		next := config.Apps
		next.Coders, next.ClaudeFrom = next.with(ask.Coder, coder), from
		if ask.First {
			next.Default = ask.Coder
		}
		if next.first() == "" && next.On {
			return "", errors.New("one coder stays on; to have none, turn the apps off")
		}
		if ask.First && coder.Off {
			return "", fmt.Errorf("%s is off: turn it on first", agentDisplayName(ask.Coder))
		}
		if err := set("changed the coder "+agentDisplayName(ask.Coder)+" in the chat", func(c *chatAppsConfig) error {
			c.Coders, c.Default, c.ClaudeFrom = next.Coders, next.Default, next.ClaudeFrom
			return nil
		}); err != nil {
			return "", err
		}
		return chatCoderWords(next, ask.Coder) + ". It counts from the next build.", nil
	case "apps-ai":
		if ask.Switch != "on" && ask.Switch != "off" {
			return "", errors.New("AI in apps is on or off")
		}
		off := ask.Switch == "off"
		if err := set("turned AI in the chat's apps "+ask.Switch, func(c *chatAppsConfig) error { c.NoAI = off; return nil }); err != nil {
			return "", err
		}
		if off {
			return "AI in apps is off, at once. The rest of each app works. What was made with AI while an app was built stays in it.", nil
		}
		config, _ = loadChatConfig()
		if problem := chatAIProblem(config); problem != "" {
			return "AI in apps is on. But " + problem + ".", nil
		}
		return fmt.Sprintf("AI in apps is on. Each app asks its person first, and stops at %s a month until they say another sum. It counts in their month in Chat.", formatDollars(config.Apps.limits().AI)), nil
	case "apps-limits":
		if ask.Limits == nil {
			return "", errors.New("give limits")
		}
		if err := ask.Limits.check(); err != nil {
			return "", err
		}
		return "The limits are saved.", set("changed the limits of apps in the chat", func(c *chatAppsConfig) error { c.Limits = *ask.Limits; return nil })
	case "apps-rm":
		person, err := chatFindPerson(change.Person)
		if err != nil {
			return "", err
		}
		if ask.App == "" {
			if err := chatDropApps(person.ID); err != nil {
				return "", err
			}
			adminRecord(by, "", "deleted the apps of "+person.label()+" in the chat")
			return "The apps of " + person.label() + " are deleted, with their data.", nil
		}
		app, ok := loadChatApp(person.ID, ask.App)
		if !ok {
			return "", fmt.Errorf("%s has no app %q", person.label(), ask.App)
		}
		if err := chatDropApp(app); err != nil {
			return "", err
		}
		adminRecord(by, "", "deleted an app of "+person.label()+" in the chat")
		return "The app is deleted, with its data.", nil
	}
	return "", fmt.Errorf("the chat has no change %q", change.What)
}

// chatStopAllApps stops the apps and the coders, when no service does.
func chatStopAllApps() {
	for _, app := range chatAppsOf("") {
		if fileExists(chatAppRunDir(app.ID)) {
			chatStopBoxes(app)
		}
	}
}

// chatPayerWords is who pays, in words.
func chatPayerWords(provider string) string {
	return map[string]string{appProviderOpenRouter: "OpenRouter", appProviderClaude: "a Claude plan", appProviderChatGPT: "a ChatGPT plan"}[provider]
}

// chatCoderWords is a coder in a line.
func chatCoderWords(config chatAppsConfig, kind string) string {
	coder := config.coder(kind)
	if coder.Off {
		return agentDisplayName(kind) + " is off"
	}
	provider := appProvider(coder.Member)
	text := fmt.Sprintf("%s runs on %s, with %s and %s effort", agentDisplayName(kind), chatPayerWords(provider), firstNonEmpty(coder.Member.Model, "the agent's own model"), coder.effort())
	if provider != appProviderOpenRouter {
		switch {
		case coder.NoFallback:
			text += ", and waits when the plan is used up"
		default:
			text += ", and OpenRouter when the plan is used up"
		}
	}
	if config.first() == kind {
		text += "; it is the first choice"
	}
	return text
}

// ---------------------------------------------------------------------------
// what is shown

// chatAppsView is the apps as an admin sees them.
type chatAppsView struct {
	On      bool             `json:"on"`
	Who     string           `json:"who"`
	WhoText string           `json:"who_text"`
	Problem string           `json:"problem,omitempty"`
	Domain  string           `json:"domain,omitempty"`
	Coders  []chatCoderAdmin `json:"coders"`
	From    string           `json:"from,omitempty"`
	AI      bool             `json:"ai"` // apps may call AI models
	Limits  chatAppLimits    `json:"limits"`
	// In numbers.
	Apps    int             `json:"apps"`
	Awake   int             `json:"awake"`
	Shared  int             `json:"shared,omitempty"` // with a link that works
	Working int             `json:"working"`
	Built   int             `json:"built"` // this month, and what they came to
	Failed  int             `json:"failed"`
	Stopped int             `json:"stopped"`
	Seconds int             `json:"seconds"` // the middle one
	USD     float64         `json:"usd"`
	WithAI  int             `json:"with_ai"` // apps whose people allowed it
	AIUSD   float64         `json:"ai_usd"`  // what it cost this month
	MB      int64           `json:"mb"`
	People  []chatAppsOwner `json:"people"`
}

type chatCoderAdmin struct {
	Agent      string   `json:"agent"`
	Role       string   `json:"role"` // as the page's fields name it
	Off        bool     `json:"off,omitempty"`
	First      bool     `json:"first,omitempty"`
	Provider   string   `json:"provider"`
	Model      string   `json:"model,omitempty"`
	Fallback   string   `json:"fallback,omitempty"`
	NoFallback bool     `json:"no_fallback,omitempty"`
	Effort     string   `json:"effort"`
	Models     []string `json:"models"`
	Efforts    []string `json:"efforts"`
	Text       string   `json:"text"`
	// Plan is how the plan's sign-in is, when it pays.
	Plan string `json:"plan,omitempty"`
}

type chatAppsOwner struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Apps  int     `json:"apps"`
	Awake int     `json:"awake"`
	MB    int64   `json:"mb"`
	USD   float64 `json:"usd"`
}

// chatAppsAwake are the apps whose boxes run, asked of the engine.
var chatAppsAwake = func() map[string]bool {
	awake := map[string]bool{}
	engine, _, err := detectBoxEngine()
	if err != nil {
		return awake
	}
	out, _ := engine.output("ps", "--filter", "label="+chatAppLabel, "--format", "{{.Names}}")
	for _, name := range strings.Fields(out) {
		if id, ok := strings.CutPrefix(name, chatAppBoxName("")); ok {
			awake[id] = true
		}
	}
	return awake
}

func chatAppsViewOf(config chatConfig, uses []chatUse, month time.Time) chatAppsView {
	view := chatAppsView{On: config.Apps.On, Who: firstNonEmpty(config.Apps.Who, chatWhoAdmins), WhoText: chatAppsWhoWords(config), Problem: chatAppsProblem(config),
		Domain: chatAppsDomain(config), From: config.Apps.ClaudeFrom, AI: !config.Apps.NoAI, Limits: config.Apps.limits(), People: []chatAppsOwner{}, Coders: []chatCoderAdmin{}}
	for _, kind := range chatCoderKinds {
		coder := config.Apps.coder(kind)
		one := chatCoderAdmin{Agent: kind, Role: agentDisplayName(kind), Off: coder.Off, First: config.Apps.first() == kind, Provider: appProvider(coder.Member), Model: coder.Member.Model,
			Fallback: coder.Member.Fallback, NoFallback: coder.NoFallback, Effort: coder.effort(), Models: append([]string{}, coder.Models...), Efforts: append([]string{}, coder.Efforts...), Text: chatCoderWords(config.Apps, kind)}
		view.Coders = append(view.Coders, one)
	}
	apps := chatAppsOf("")
	if len(apps) == 0 {
		return view
	}
	awake, owners := chatAppsAwake(), map[string]*chatAppsOwner{}
	var seconds []int
	for _, app := range apps {
		owner := owners[app.Person]
		if owner == nil {
			person, _ := loadChatPerson(app.Person)
			owner = &chatAppsOwner{ID: app.Person, Name: firstNonEmpty(person.label(), "someone removed"), MB: chatAppsUsed(app.Person) >> 20}
			owners[app.Person] = owner
			view.MB += owner.MB
		}
		if !app.moved() { // a hi app now
			owner.Apps++
			view.Apps++
			if app.Share.on() {
				view.Shared++
			}
			if app.AI != nil && app.AI.On {
				view.WithAI++
			}
		}
		if awake[app.ID] {
			owner.Awake++
			view.Awake++
		}
		for _, b := range app.Builds {
			if b.going() {
				view.Working++
				continue
			}
			if chatMonth(b.Ended) != chatMonth(month) {
				continue
			}
			switch b.State {
			case chatBuildFailed:
				view.Failed++
			case chatBuildStopped:
				view.Stopped++
			default:
				view.Built++
				seconds = append(seconds, int(b.Ended.Sub(b.Began).Seconds()))
			}
		}
	}
	for _, use := range uses {
		if use.For == chatForBuild || use.For == chatForApp {
			if use.For == chatForApp {
				view.AIUSD += use.USD
			} else {
				view.USD += use.USD
			}
			if owner := owners[use.Person]; owner != nil {
				owner.USD += use.USD
			}
		}
	}
	if sort.Ints(seconds); len(seconds) > 0 {
		view.Seconds = seconds[len(seconds)/2]
	}
	for _, owner := range owners {
		view.People = append(view.People, *owner)
	}
	sort.Slice(view.People, func(i, j int) bool { return view.People[i].Name < view.People[j].Name })
	return view
}

// ---------------------------------------------------------------------------
// hi server chat apps

const chatAppsUsage = `hi server chat apps is about the apps people have built in the chat: a coder, Claude Code or Codex, builds
them in a box, and each runs in a box of its own at <app>.chat-apps.<domain>.

  hi server chat apps                  On or off, how many, and what they cost this month
  hi server chat apps on [--who admins|all]
  hi server chat apps off              Stop them all; they are kept
  hi server chat apps coder            The coders, and who pays each
  hi server chat apps coder claude|codex [on|off] [--default] [--provider openrouter|claude|chatgpt]
                    [--model <model>] [--fallback <model>|off] [--effort low|medium|high|xhigh|max]
                    [--models <model,...>|none] [--efforts <effort,...>|none] [--from shared/<name>|machine]
                                       The options are those of hi app member. --fallback off waits for the plan;
                                       --models and --efforts are what people may choose themselves; --from is a
                                       shared Claude token for the plan. A plan's terms must allow this use
  hi server chat apps ai on|off        Whether apps may call AI models. Each asks its person first
  hi server chat apps limit <which> <number>|default
                                       apps, awake and builds (a person's), awake-all and builds-all (everyone's),
                                       dollars and minutes (a build), ai (dollars, an app's AI a month), plan (percent of its week), memory and data (MB)
  hi server chat apps rm <email> [<app>]
                                       Delete someone's apps, or one of them, with their data`

func (l *chatAppLimits) field(name string) *int {
	return map[string]*int{"apps": &l.Apps, "awake": &l.Awake, "awake-all": &l.AwakeAll, "builds": &l.Builds, "builds-all": &l.BuildsAll, "minutes": &l.Minutes,
		"plan": &l.Plan, "memory": &l.MemoryMB, "data": &l.DataMB}[name]
}

func chatAppsCommand(args []string, stdin io.Reader, stdout io.Writer, by string) error {
	say := func(text string, err error) error {
		if err == nil {
			fmt.Fprintln(stdout, text)
		}
		return err
	}
	config, ok := loadChatConfig()
	if !ok {
		return errors.New("the chat was never turned on here: hi server chat on")
	}
	if len(args) == 0 {
		view := chatAppsViewOf(config, chatUses(time.Now()), time.Now())
		if !view.On {
			fmt.Fprintln(stdout, "Apps in Chat are off. hi server chat apps on turns them on; hi server chat apps help says more.")
		} else {
			fmt.Fprintf(stdout, "Apps in Chat are on, for %s.\n", view.WhoText)
		}
		if view.Problem != "" {
			fmt.Fprintln(stdout, view.Problem)
		}
		fmt.Fprintf(stdout, "%d apps, %d awake, %d shared by a link, %d MB. This month: %d builds done, %d failed, %d stopped, %s.\n", view.Apps, view.Awake, view.Shared, view.MB, view.Built, view.Failed, view.Stopped, formatDollars(view.USD))
		if view.AI {
			fmt.Fprintf(stdout, "AI models: %d apps may call them, for %s this month.\n", view.WithAI, formatDollars(view.AIUSD))
		} else {
			fmt.Fprintln(stdout, "AI models are off in apps.")
		}
		return nil
	}
	rest := args[1:]
	switch args[0] {
	case "help", "--help", "-h":
		fmt.Fprintln(stdout, chatAppsUsage)
		return nil
	case "on", "off":
		change := chatAppsChange{Switch: args[0]}
		if len(rest) == 2 && rest[0] == "--who" && args[0] == "on" {
			change.Who = rest[1]
		} else if len(rest) != 0 {
			return usageError{chatAppsUsage}
		}
		return say(chatDo(chatChange{What: "apps", Apps: &change}, by))
	case "coder":
		if len(rest) == 0 {
			for _, kind := range chatCoderKinds {
				fmt.Fprintln(stdout, chatCoderWords(config.Apps, kind)+".")
			}
			return nil
		}
		change := chatAppsChange{Coder: rest[0]}
		list := func(text string) *[]string {
			none := []string{}
			if text == "none" {
				return &none
			}
			all := strings.Split(text, ",")
			return &all
		}
		for i := 1; i < len(rest); i++ {
			if rest[i] == "on" || rest[i] == "off" {
				change.Switch = rest[i]
				continue
			}
			if rest[i] == "--default" {
				change.First = true
				continue
			}
			if i+1 >= len(rest) {
				return usageError{chatAppsUsage}
			}
			value := rest[i+1]
			switch rest[i] {
			case "--provider":
				change.Member.Provider = value
			case "--model":
				change.Member.Model = value
			case "--fallback":
				change.Member.Fallback = value
			case "--effort":
				change.Member.Effort = value
			case "--models":
				change.Models = list(value)
			case "--efforts":
				change.Efforts = list(value)
			case "--from":
				change.From = value
			default:
				return usageError{chatAppsUsage}
			}
			i++
		}
		return say(chatDo(chatChange{What: "apps-coder", Apps: &change}, by))
	case "ai":
		if len(rest) != 1 {
			return usageError{chatAppsUsage}
		}
		return say(chatDo(chatChange{What: "apps-ai", Apps: &chatAppsChange{Switch: rest[0]}}, by))
	case "limit":
		if len(rest) != 2 {
			return usageError{chatAppsUsage}
		}
		limits, value := config.Apps.Limits, 0.0
		if rest[1] != "default" {
			var err error
			if value, err = strconv.ParseFloat(strings.TrimPrefix(rest[1], "$"), 64); err != nil || value <= 0 {
				return fmt.Errorf("%q isn't a number above 0, or default", rest[1])
			}
		}
		if field := limits.field(rest[0]); field != nil {
			*field = int(value)
		} else if rest[0] == "dollars" {
			limits.USD = value
		} else if rest[0] == "ai" {
			limits.AI = value
		} else {
			return usageError{chatAppsUsage}
		}
		return say(chatDo(chatChange{What: "apps-limits", Apps: &chatAppsChange{Limits: &limits}}, by))
	case "rm":
		if len(rest) < 1 || len(rest) > 2 {
			return usageError{chatAppsUsage}
		}
		person, err := chatFindPerson(rest[0])
		if err != nil {
			return err
		}
		change, what := chatAppsChange{}, fmt.Sprintf("every app of %s (%d)", person.label(), len(chatAppsOf(person.ID)))
		if len(rest) == 2 {
			change.App, what = rest[1], "the app "+rest[1]+" of "+person.label()
		} else if apps := chatAppsOf(person.ID); len(apps) > 0 {
			table := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
			for _, app := range apps {
				fmt.Fprintf(table, "%s\tmade %s\t%d MB\n", app.ID, app.Made.Format("2006-01-02"), chatFolderSize(filepath.Join(chatAppsDir(), app.Person, app.ID))>>20)
			}
			table.Flush()
		}
		fmt.Fprintf(stdout, "Delete %s, with what is in it? It can't be brought back. Type yes: ", what)
		answer, _ := bufio.NewReader(stdin).ReadString('\n')
		if strings.TrimSpace(answer) != "yes" {
			fmt.Fprintln(stdout, "Nothing was deleted.")
			return nil
		}
		return say(chatDo(chatChange{What: "apps-rm", Person: person.ID, Apps: &change}, by))
	}
	return usageError{chatAppsUsage}
}
