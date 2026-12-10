package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/slack-go/slack"
)

// hi server slack and hi server approvers, and the admin page's Slack setup.

func orgSlackCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("slack", stderr)
	positional, err := flags.parse(args)
	if err != nil {
		return err
	}
	switch {
	case len(positional) == 1 && positional[0] == "manifest":
		fmt.Fprintln(stdout, slackManifest)
		return nil
	case len(positional) >= 1 && len(positional) <= 2 && positional[0] == "ops":
		return orgSlackOpsCommand(*dirFlag, positional[1:], stdout)
	case len(positional) == 1 && (positional[0] == "off" || positional[0] == "on"):
		return orgSlackOnOff(*dirFlag, positional[0] == "on", stdout)
	case len(positional) == 1 && positional[0] == "setup":
	default:
		return usageError{"usage: hi server slack setup | manifest | ops [<channel ID>] | off | on"}
	}
	dir, err := orgDirectory(*dirFlag)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "config.json")); err != nil {
		return fmt.Errorf("no server in %s; run `hi server init` first", dir)
	}
	existing, err := loadSlackConfig(dir)
	if err != nil {
		return err
	}
	config := slackConfig{Approvers: map[string]string{}}
	if existing != nil {
		// New tokens keep who approves, and everyone's /hi link.
		config.Approvers, config.Links = existing.Approvers, existing.Links
	}
	// The org's owner and admins approve.
	for _, person := range loadOrgPeople(dir).all() {
		config.Approvers[person.Slack] = person.Name
	}
	if isTerminal(stdin) {
		fmt.Fprintln(stdout, "Create the Slack app from the manifest (`hi server slack manifest`) first.")
	}
	if config.AppToken, err = readSetting("App-Level Token with connections:write (xapp-…)", true, stdin, stdout); err != nil {
		return err
	}
	if config.BotToken, err = readSetting("Bot User OAuth Token (xoxb-…)", true, stdin, stdout); err != nil {
		return err
	}
	if config.Channel, err = readSetting("Channel ID of the private ops channel, for admins (C…)", false, stdin, stdout); err != nil {
		return err
	}
	team, user, err := slackSetupCheck(config)
	if err != nil {
		return err
	}
	if err := saveSlackConfig(dir, config); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Slack is set up for workspace %s as @%s, posting in %s.\n", team, user, config.Channel)
	if len(config.Approvers) == 0 {
		fmt.Fprintln(stdout, "Add approvers: hi server approvers add <Slack member ID> --name <hi user name>")
	}
	fmt.Fprintf(stdout, "Restart the server to connect: %s\n", orgRestartLine())
	return nil
}

// slackTokensProblem says what's wrong with the tokens' shapes, or "".
// An empty one isn't checked: the page keeps the one there is.
func slackTokensProblem(appToken, botToken string) string {
	switch {
	case appToken != "" && !strings.HasPrefix(appToken, "xapp-"):
		return "the app-level token starts with xapp-; create one under Basic Information with connections:write"
	case botToken != "" && !strings.HasPrefix(botToken, "xoxb-"):
		return "the bot token starts with xoxb-; find it under OAuth & Permissions"
	}
	return ""
}

// slackSetupCheck says whether Slack takes the server's tokens and its
// channel: it posts there to say so. It answers the bot's workspace and
// its name. Tests replace it.
var slackSetupCheck = func(config slackConfig) (team, user string, err error) {
	if problem := slackTokensProblem(config.AppToken, config.BotToken); problem != "" {
		return "", "", errors.New(problem)
	}
	if !strings.HasPrefix(config.Channel, "C") && !strings.HasPrefix(config.Channel, "G") {
		return "", "", errors.New("use the channel's ID, such as C0123456789, not its name; it is at the bottom of the channel's details")
	}
	client := newSlackClient(config.BotToken)
	auth, err := client.AuthTest()
	if err != nil {
		return "", "", fmt.Errorf("Slack rejected the bot token: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, _, err := newSlackClient(config.BotToken, slack.OptionAppLevelToken(config.AppToken)).StartSocketModeContext(ctx); err != nil {
		return "", "", fmt.Errorf("Slack rejected the app-level token (it needs connections:write): %w", err)
	}
	if _, _, err := client.PostMessage(config.Channel, slack.MsgOptionText(
		"hi server is connected. Requests to use GPUs, warnings, and reports will appear here.", false)); err != nil {
		if strings.Contains(err.Error(), "not_in_channel") || strings.Contains(err.Error(), "channel_not_found") {
			return "", "", fmt.Errorf("the app can't post in %s; invite it with `/invite @%s` in the channel", config.Channel, auth.User)
		}
		return "", "", fmt.Errorf("post to the channel: %w", err)
	}
	return auth.Team, auth.User, nil
}

// slackManifestURL opens Slack's new-app dialog with the manifest filled
// in. Slack's dialog turns a link's newlines into spaces and keeps the
// indent, so the link carries the manifest compact.
func slackManifestURL(manifest string) string {
	compact := manifest
	var buffer bytes.Buffer
	if json.Compact(&buffer, []byte(manifest)) == nil {
		compact = buffer.String()
	}
	return "https://api.slack.com/apps?new_app=1&manifest_json=" + url.QueryEscape(compact)
}

// readSetting reads one value: hidden in a terminal, or a line from stdin.
func readSetting(label string, secret bool, stdin io.Reader, stdout io.Writer) (string, error) {
	if file, ok := stdin.(*os.File); ok && isTerminal(stdin) {
		fmt.Fprintf(stdout, "%s: ", label)
		if secret {
			value, err := readSecret(file, stdout)
			fmt.Fprintln(stdout)
			return strings.TrimSpace(string(value)), err
		}
		line, err := readLine(stdin)
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		return strings.TrimSpace(line), nil
	}
	line, err := readLine(stdin)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if strings.TrimSpace(line) == "" {
		return "", fmt.Errorf("no %s given", label)
	}
	return strings.TrimSpace(line), nil
}

func orgApproversCommand(args []string, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("approvers", stderr)
	name := flags.String("name", "", "the approver's hi user name")
	as := flags.String("as", currentUserName(), "who is acting")
	positional, err := flags.parse(args)
	if err != nil {
		return err
	}
	dir, err := orgDirectory(*dirFlag)
	if err != nil {
		return err
	}
	running := false
	if _, err := os.Stat(filepath.Join(dir, "admin.sock")); err == nil {
		running = true
	}
	var approvers map[string]string
	switch {
	case len(positional) == 1 && positional[0] == "list":
		if running {
			err = adminCall(*dirFlag, http.MethodGet, "/admin/approvers", nil, &approvers)
		} else if config, loadErr := loadSlackConfig(dir); loadErr != nil {
			err = loadErr
		} else if config != nil {
			approvers = config.Approvers
		}
		if err != nil {
			return err
		}
		if len(approvers) == 0 {
			fmt.Fprintln(stdout, "No approvers yet.")
			return nil
		}
		table := newTable(stdout)
		fmt.Fprintln(table, "SLACK MEMBER\tHI USER")
		ids := make([]string, 0, len(approvers))
		for id := range approvers {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			fmt.Fprintf(table, "%s\t%s\n", id, approvers[id])
		}
		return table.Flush()
	case len(positional) == 2 && positional[0] == "add":
		if *name == "" || !validServerName(*name) {
			return usageError{"usage: hi server approvers add <Slack member ID> --name <hi user name>"}
		}
		if !strings.HasPrefix(positional[1], "U") && !strings.HasPrefix(positional[1], "W") {
			return usageError{"use the Slack member ID, such as U0123456789: profile → ⋮ → Copy member ID"}
		}
	case len(positional) == 2 && positional[0] == "remove":
	default:
		return usageError{"usage: hi server approvers add <member ID> --name <user> | remove <member ID> | list"}
	}
	body := map[string]string{"as": *as, "id": positional[1], "name": *name, "action": positional[0]}
	if running {
		if err := adminCall(*dirFlag, http.MethodPost, "/admin/approvers", body, nil); err != nil {
			return err
		}
	} else {
		config, err := loadSlackConfig(dir)
		if err != nil {
			return err
		}
		if config == nil {
			return errors.New("Slack is not set up; run `hi server slack setup` first")
		}
		if positional[0] == "add" {
			config.Approvers[positional[1]] = *name
		} else {
			delete(config.Approvers, positional[1])
		}
		if err := saveSlackConfig(dir, *config); err != nil {
			return err
		}
	}
	if positional[0] == "add" {
		fmt.Fprintf(stdout, "%s can now approve and stop from Slack as %s.\n", positional[1], *name)
	} else {
		fmt.Fprintf(stdout, "%s can no longer approve or stop from Slack.\n", positional[1])
	}
	return nil
}

// slackSetupInput is the admin page's Slack setup: empty tokens keep the
// ones there are.
type slackSetupInput struct {
	As       string `json:"as"`
	AppToken string `json:"app_token"`
	BotToken string `json:"bot_token"`
	Channel  string `json:"channel"`
}

// slackSetupHandler sets Slack up from the admin page, as hi server slack
// setup does on the machine: check reads the workspace and the channels
// the app is in; the setup itself posts in the channel, keeps the tokens,
// and connects at once when Slack wasn't running yet.
func (s *orgServer) slackSetupHandler(mux *http.ServeMux) {
	// An app came onto the server's bot, or left it (hi app slack shared):
	// its socket and channels now, not at the next refresh.
	mux.HandleFunc("POST /admin/slack/apps", func(w http.ResponseWriter, r *http.Request) {
		if s.bridge() == nil || s.bridge().router == nil {
			writeAPIError(w, http.StatusConflict, "the server's Slack app isn't connected: Server → Slack on the admin page")
			return
		}
		if config, err := loadSlackConfig(s.dir); err == nil && config != nil {
			s.alignAppsOps(*config)
		}
		s.bridge().router.refresh()
		writeJSON(w, http.StatusOK, map[string]any{"apps": s.bridge().router.apps()})
	})
	// The ops channel (hi_slack_one_ops_channel.md): the server's and
	// every app's operations. The apps move with it.
	mux.HandleFunc("POST /admin/slack/ops", func(w http.ResponseWriter, r *http.Request) {
		var input slackSetupInput
		decodeBody(r, serverMaxBody, &input)
		s.slackSetup.Lock()
		defer s.slackSetup.Unlock()
		text, err := s.setOpsChannel(strings.TrimSpace(input.Channel))
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.audit(input.As, "moved the ops channel", input.Channel, "")
		writeJSON(w, http.StatusOK, map[string]any{"text": text})
	})
	merge := func(input slackSetupInput) (slackConfig, error) {
		config := slackConfig{Approvers: map[string]string{}}
		existing, err := loadSlackConfig(s.dir)
		if err != nil {
			return config, err
		}
		if existing != nil {
			config = *existing
		}
		if problem := slackTokensProblem(input.AppToken, input.BotToken); problem != "" {
			return config, errors.New(problem)
		}
		if input.AppToken != "" {
			config.AppToken = input.AppToken
		}
		if input.BotToken != "" {
			config.BotToken = input.BotToken
		}
		if input.Channel != "" {
			config.Channel = input.Channel
		}
		switch {
		case config.AppToken == "":
			return config, errors.New("paste the app-level token (xapp-…)")
		case config.BotToken == "":
			return config, errors.New("paste the bot token (xoxb-…)")
		}
		return config, nil
	}
	mux.HandleFunc("POST /admin/slack/check", func(w http.ResponseWriter, r *http.Request) {
		var input slackSetupInput
		decodeBody(r, serverMaxBody, &input)
		config, err := merge(input)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		team, user, err := slackWhoAmI(config.BotToken)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "Slack rejected the bot token: "+err.Error())
			return
		}
		// A Slack app made from an older manifest lacks scopes: the page
		// says which, and takes the channel's ID when it can't list them.
		answer := map[string]any{"team": team, "user": user, "channel": config.Channel}
		var problems []string
		if missing := slackMissingScopes(config.BotToken, slackServerScopes); len(missing) > 0 {
			answer["missing_scopes"] = missing
			problems = append(problems, "The Slack app lacks "+strings.Join(missing, ", ")+
				": in Slack's app settings (api.slack.com/apps → the app), add them under OAuth & Permissions → Bot Token Scopes, then Reinstall to Workspace, and check again.")
		}
		if channels, err := adminSlackChannels(config.BotToken); err != nil {
			if !strings.Contains(err.Error(), "missing_scope") {
				problems = append(problems, "Slack didn't list the channels the app is in ("+err.Error()+").")
			}
			problems = append(problems, "Until it can, give the channel's ID.")
		} else {
			answer["channels"] = channels
		}
		if len(problems) > 0 {
			answer["channels_problem"] = strings.Join(problems, " ")
		}
		writeJSON(w, http.StatusOK, answer)
	})
	mux.HandleFunc("POST /admin/slack", func(w http.ResponseWriter, r *http.Request) {
		var input slackSetupInput
		decodeBody(r, serverMaxBody, &input)
		s.slackSetup.Lock()
		defer s.slackSetup.Unlock()
		config, err := merge(input)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		if config.Channel == "" {
			writeAPIError(w, http.StatusBadRequest, "choose the ops channel")
			return
		}
		var oldChannel string
		if existing, _ := loadSlackConfig(s.dir); existing != nil {
			oldChannel = existing.Channel
		}
		// The org's owner and admins approve.
		for _, person := range loadOrgPeople(s.dir).all() {
			config.Approvers[person.Slack] = person.Name
		}
		team, user, err := slackSetupCheck(config)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := saveSlackConfig(s.dir, config); err != nil {
			writeAPIError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(input.As, "set up Slack", config.Channel, team)
		if oldChannel != "" && oldChannel != config.Channel {
			s.movedSlackChannel(config.Channel)
		}
		s.alignAppsOps(config)
		text := "Slack is set up in " + team + " as @" + user + ", posting in the channel."
		restart := false
		if s.bridge() == nil && s.runCtx != nil {
			if err := s.startSlack(s.runCtx); err != nil {
				fmt.Fprintf(s.log, "slack: %v\n", err)
				restart = true
			}
		} else {
			// The bridge that runs has the old tokens: a restart takes the new.
			restart = true
		}
		writeJSON(w, http.StatusOK, map[string]any{"text": text, "restart": restart})
	})
}

// setOpsChannel makes channel the server's ops channel: its approvals and
// warnings, and the ops lines of every app on its Slack app, go there
// (hi_slack_one_ops_channel.md).
func (s *orgServer) setOpsChannel(channel string) (string, error) {
	config, err := loadSlackConfig(s.dir)
	if err != nil {
		return "", err
	}
	if config == nil || config.BotToken == "" {
		return "", errors.New("set up the server's Slack app first")
	}
	if channel == "" || channel == "off" {
		return "", errors.New("the server always has an ops channel; give another channel's ID to move it")
	}
	if channel == config.Channel {
		return "The ops channel stays as it is.", nil
	}
	for _, name := range adminAppNames() {
		if app, err := loadApp(name); err == nil && appUsesServerSlack(app) && app.Channel == channel {
			return "", fmt.Errorf("that is the app channel of %s; the ops channel is a channel of its own", name)
		} else if err == nil && app.OpsOwn && app.OpsChannel == channel {
			return "", fmt.Errorf("that is the App Ops channel of %s; the server's ops channel is a channel of its own", name)
		}
	}
	name, err := appCheckChannel(appServerBotHandle, config.BotToken, channel)
	if err != nil {
		return "", err
	}
	config.Channel = channel
	if err := saveSlackConfig(s.dir, *config); err != nil {
		return "", err
	}
	s.movedSlackChannel(channel)
	moved := s.alignAppsOps(*config)
	text := "The ops channel is #" + name + ". The server's approvals and warnings go there, and the ops lines of every app without an App Ops channel."
	if len(moved) > 0 {
		text += " " + strings.Join(moved, ", ") + " moved to it."
	}
	return text, nil
}

// movedSlackChannel follows the server's channel to another: the bridge
// posts there, and open requests' cards are posted there afresh, since
// Slack updates a message only in its own channel.
func (s *orgServer) movedSlackChannel(channel string) {
	if s.bridge() == nil {
		return
	}
	s.bridge().mu.Lock()
	s.bridge().config.Channel = channel
	s.bridge().mu.Unlock()
	var open []string
	s.mu.Lock()
	for id, request := range s.state.Requests {
		if request.SlackTS != "" {
			request.SlackTS = ""
			switch request.State {
			case "pending", "starting", "running":
				open = append(open, id)
			}
		}
	}
	s.saveLocked()
	s.mu.Unlock()
	sort.Strings(open)
	for _, id := range open {
		s.notifyRequest(id)
	}
}

// alignAppsOps puts every app on the server's Slack app without an App
// Ops channel of its own on the server's ops channel, and answers the
// apps it moved.
func (s *orgServer) alignAppsOps(config slackConfig) []string {
	if config.Channel == "" {
		return nil
	}
	var moved []string
	for _, name := range adminAppNames() {
		app, err := loadApp(name)
		if err != nil || !appUsesServerSlack(app) || app.OpsChannel == config.Channel {
			continue
		}
		if app.OpsOwn && app.OpsChannel != "" {
			continue
		}
		if app.Channel == config.Channel {
			fmt.Fprintf(s.log, "slack: app %s's own channel is the server's ops channel; give it another: hi app slack channel %s <channel ID>\n", name, name)
			continue
		}
		app.OpsChannel = config.Channel
		if err := saveApp(app); err != nil {
			fmt.Fprintf(s.log, "slack: moving %s to the ops channel: %v\n", name, err)
			continue
		}
		boxSlackSetChannels(appKeysDir(name), app.appChannels(), config.Channel)
		moved = append(moved, name)
	}
	if s.bridge() != nil && s.bridge().router != nil {
		s.bridge().router.refresh()
	}
	return moved
}

// orgSlackOnOff is hi server slack off and on: off keeps the tokens and
// settings but the server holds no connection to Slack, so another server
// on the same Slack app gets every event; on connects again. Both take
// effect when the server starts again. Off is refused while an app on this
// machine is on the server's Slack app: its lead would hear nothing.
func orgSlackOnOff(dirFlag string, on bool, stdout io.Writer) error {
	dir, err := orgDirectory(dirFlag)
	if err != nil {
		return err
	}
	config, err := loadSlackConfig(dir)
	if err != nil {
		return err
	}
	if config == nil {
		return errors.New("the server's Slack app isn't set up: hi server slack setup")
	}
	if !on {
		var apps []string
		for name := range slackSharedApps() {
			apps = append(apps, name)
		}
		if len(apps) > 0 {
			sort.Strings(apps)
			return fmt.Errorf("these apps use the server's Slack app, so it stays on: %s", strings.Join(apps, ", "))
		}
	}
	if config.Off == !on {
		fmt.Fprintf(stdout, "The server's Slack app is %s already.\n", map[bool]string{true: "on", false: "off"}[on])
		return nil
	}
	config.Off = !on
	if err := saveSlackConfig(dir, *config); err != nil {
		return err
	}
	if on {
		fmt.Fprintln(stdout, "The server's Slack app is on. It connects when the server starts again: systemctl --user restart hi-server.service")
	} else {
		fmt.Fprintln(stdout, "The server's Slack app is off; its tokens stay. It disconnects when the server starts again: systemctl --user restart hi-server.service. hi server slack on turns it on.")
	}
	return nil
}

// orgSlackOpsCommand is hi server slack ops: the server's ops channel, one
// channel for admins and the operations of every app on its Slack app.
func orgSlackOpsCommand(dirFlag string, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		dir, err := orgDirectory(dirFlag)
		if err != nil {
			return err
		}
		config, err := loadSlackConfig(dir)
		if err != nil {
			return err
		}
		if config == nil || config.Channel == "" {
			fmt.Fprintln(stdout, "The server's Slack app isn't set up: hi server slack setup, or Server → Slack on the admin page.")
			return nil
		}
		fmt.Fprintf(stdout, "The ops channel is %s: the server's approvals and warnings, and the ops lines of every app on @%s. To move it: hi server slack ops <channel ID>\n", config.Channel, appServerBotHandle)
		return nil
	}
	var answer struct {
		Text string `json:"text"`
	}
	if err := adminOrgCall(http.MethodPost, "/admin/slack/ops", slackSetupInput{As: currentUserName(), Channel: args[0]}, &answer); err != nil {
		return err
	}
	fmt.Fprintln(stdout, answer.Text)
	return nil
}

// slackWhoAmI is the bot token's workspace and the bot's name. Tests
// replace it.
var slackWhoAmI = func(botToken string) (team, user string, err error) {
	auth, err := newSlackClient(botToken).AuthTest()
	if err != nil {
		return "", "", err
	}
	return auth.Team, auth.User, nil
}

// approversHandler lets the admin CLI change approvers while the server runs.
func (s *orgServer) approversHandler(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/approvers", func(w http.ResponseWriter, _ *http.Request) {
		approvers := map[string]string{}
		if s.bridge() != nil {
			s.bridge().mu.Lock()
			for id, name := range s.bridge().config.Approvers {
				approvers[id] = name
			}
			s.bridge().mu.Unlock()
		} else if config, err := loadSlackConfig(s.dir); err == nil && config != nil {
			approvers = config.Approvers
		}
		writeJSON(w, http.StatusOK, approvers)
	})
	mux.HandleFunc("POST /admin/approvers", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			As     string `json:"as"`
			ID     string `json:"id"`
			Name   string `json:"name"`
			Action string `json:"action"`
		}
		decodeBody(r, serverMaxBody, &input)
		config, err := loadSlackConfig(s.dir)
		if err != nil || config == nil {
			writeAPIError(w, http.StatusBadRequest, "Slack is not set up; run `hi server slack setup` first")
			return
		}
		if input.Action == "add" {
			config.Approvers[input.ID] = input.Name
		} else {
			delete(config.Approvers, input.ID)
		}
		if err := saveSlackConfig(s.dir, *config); err != nil {
			writeAPIError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if s.bridge() != nil {
			s.bridge().mu.Lock()
			s.bridge().config.Approvers = config.Approvers
			s.bridge().mu.Unlock()
		}
		s.audit(input.As, input.Action+" approver", input.ID, input.Name)
		writeJSON(w, http.StatusOK, map[string]string{"ok": input.ID})
	})
}
