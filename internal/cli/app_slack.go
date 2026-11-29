package cli

// hi app slack: which Slack app an app's bot is, and moving it onto the
// server's (hi_slack_one_app.md). On the server's, the app has no Slack
// app of its own: the bot is @hi, the server hands the lead its two
// channels' events, hi posts with the server's token, and nobody DMs the
// lead.

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/slack-go/slack"
)

// appServerBotHandle is the server's bot, as people invite it.
const appServerBotHandle = "hi"

// appSlackLeadScopes are what the server's bot needs to be a lead's: an
// older server's Slack app lacks them until its new manifest is pasted.
var appSlackLeadScopes = []string{"app_mentions:read", "channels:history", "groups:history", "files:read", "files:write", "reactions:read", "reactions:write"}

const appSlackUsage = "usage: hi app slack <name>                           which Slack app the app's bot is\n" +
	"       hi app slack shared <name> [--ops <channel ID> | --make-ops]\n" +
	"                                                    the server's Slack app, @hi, for the app"

func appSlackCommand(args []string, stdout io.Writer) error {
	switch {
	case len(args) == 1:
		config, err := loadTeam(args[0])
		if err != nil {
			return err
		}
		if appUsesServerSlack(config) {
			fmt.Fprintf(stdout, "App %s's bot is the server's Slack app, @%s, in %s.\n", config.Name, appServerBotHandle, strings.Join(config.appChannels(), " and "))
		} else {
			fmt.Fprintf(stdout, "App %s has a Slack app of its own, @%s. To use the server's instead: hi app slack shared %s\n", config.Name, appBotHandle(config), config.Name)
		}
		return nil
	case len(args) >= 2 && args[0] == "shared":
		ops, makeOps := "", false
		for i := 2; i < len(args); i++ {
			switch {
			case args[i] == "--ops" && i+1 < len(args):
				ops = args[i+1]
				i++
			case args[i] == "--make-ops":
				makeOps = true
			default:
				return usageError{appSlackUsage}
			}
		}
		return appSlackShare(args[1], ops, makeOps, stdout)
	}
	return usageError{appSlackUsage}
}

// appServerSlackReady is the server's bot token when the server's Slack
// app can be an app's bot: set up, from a manifest with the leads' scopes.
func appServerSlackReady() (string, error) {
	token, err := appServerSlackToken()
	if err != nil {
		return "", errors.New("set up the server's Slack app first: Server → Slack on the admin page, or hi server slack setup")
	}
	if missing := slackMissingScopes(token, appSlackLeadScopes); len(missing) > 0 {
		return "", fmt.Errorf("the server's Slack app lacks %s: paste its new manifest in Slack (hi server slack manifest; api.slack.com/apps → the app → App Manifest), save, and reinstall", strings.Join(missing, ", "))
	}
	return token, nil
}

// appSlackInvite invites people to a channel with the server's bot, those
// already there aside; tests replace it.
var appSlackInvite = func(token, channel string, people []string) error {
	if len(people) == 0 {
		return nil
	}
	_, err := slack.New(token).InviteUsersToConversation(channel, people...)
	if err != nil && strings.Contains(err.Error(), "already_in_channel") {
		return nil
	}
	return err
}

// appSlackIDs are the Slack member IDs among people, who may be emails.
func appSlackIDs(people []string) []string {
	var ids []string
	for _, person := range people {
		if slackIDPattern.MatchString(person) {
			ids = append(ids, person)
		}
	}
	return ids
}

// appSlackChannelNamePattern is a channel's name as Slack keeps it.
var appSlackChannelNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,79}$`)

// appSlackChannelName is a channel's name as Slack keeps it: lowercase,
// with dashes for spaces, without the #.
func appSlackChannelName(text string) (string, error) {
	name := strings.Join(strings.Fields(strings.ToLower(strings.TrimPrefix(strings.TrimSpace(text), "#"))), "-")
	if !appSlackChannelNamePattern.MatchString(name) {
		return "", fmt.Errorf("%q isn't a Slack channel name: lowercase letters, digits, - and _, up to 80", text)
	}
	return name, nil
}

// appSlackMakeChannel makes a channel with the server's bot and invites
// people to it; tests replace it.
var appSlackMakeChannel = func(token, name string, private bool, invite []string) (string, error) {
	api := slack.New(token)
	channel, err := api.CreateConversation(slack.CreateConversationParams{ChannelName: name, IsPrivate: private})
	if err != nil && strings.Contains(err.Error(), "name_taken") {
		return "", fmt.Errorf("#%s is taken in Slack: type another name, or invite @%s to #%s and pick it", name, appServerBotHandle, name)
	}
	if err != nil {
		return "", fmt.Errorf("Slack didn't make #%s: %w", name, err)
	}
	if len(invite) > 0 {
		if _, err := api.InviteUsersToConversation(channel.ID, invite...); err != nil {
			return channel.ID, fmt.Errorf("#%s is made, but Slack didn't invite %s: %w", name, strings.Join(invite, ", "), err)
		}
	}
	return channel.ID, nil
}

// appSlackShare moves an app onto the server's Slack app.
func appSlackShare(name, ops string, makeOps bool, stdout io.Writer) error {
	config, err := loadTeam(name)
	if err != nil {
		return err
	}
	if appUsesServerSlack(config) {
		fmt.Fprintf(stdout, "App %s already uses the server's Slack app, @%s.\n", name, appServerBotHandle)
		return nil
	}
	token, err := appServerSlackReady()
	if err != nil {
		return err
	}
	// Both channels, with @hi in each (decided, 8).
	if ops != "" && makeOps {
		return usageError{appSlackUsage}
	}
	opsChannel := config.OpsChannel
	if opsChannel == config.Channel {
		opsChannel = ""
	}
	switch {
	case ops != "":
		if ops == config.Channel {
			return fmt.Errorf("%s is the app's main channel; the ops channel is a second one", ops)
		}
		opsChannel = ops
	case makeOps && opsChannel == "":
		id, err := appSlackMakeChannel(token, name+"-ops", true, appSlackIDs(config.Owners))
		if id == "" {
			return err
		}
		if err != nil {
			fmt.Fprintf(stdout, "%v\n", err)
		}
		opsChannel = id
		fmt.Fprintf(stdout, "Made the private channel #%s-ops, with the owners in it.\n", name)
	case opsChannel == "":
		return fmt.Errorf("an app on the server's Slack app has two channels, and %s has one: invite @%s to a second one and give its ID with --ops, or make #%s-ops with --make-ops", name, appServerBotHandle, name)
	}
	var missing []string
	for _, channel := range []string{config.Channel, opsChannel} {
		if _, err := appCheckChannel(appServerBotHandle, token, channel); err != nil {
			missing = append(missing, err.Error())
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s; then run this again", strings.Join(missing, "; "))
	}
	config.OpsChannel, config.Slack = opsChannel, appSlackServer
	if err := saveTeam(config); err != nil {
		return err
	}
	// The app's own tokens go: the server's bot speaks for it now.
	if err := updateTeamSecretsFile(name, func(secrets *appSecrets) error {
		secrets.SlackBotToken, secrets.SlackAppToken = "", ""
		return nil
	}, false); err != nil {
		fmt.Fprintf(stdout, "The app's own Slack tokens stay in its secrets: %v\n", err)
	}
	if err := adminOrgCall(http.MethodPost, "/admin/slack/apps", nil, nil); err != nil {
		fmt.Fprintf(stdout, "The server takes the app's channels within a minute (%v).\n", err)
	}
	fmt.Fprintf(stdout, "App %s's bot is the server's Slack app now: people write to @%s in its channels, and nobody DMs the lead.\n", name, appServerBotHandle)
	if appState(name) == "up" {
		fmt.Fprintln(stdout, "The lead restarts on it; the app stays up.")
		if err := appUp(name, stdout); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(stdout, "The lead takes it from the app's next start: hi app up %s.\n", name)
	}
	fmt.Fprintf(stdout, "You can delete the app's own Slack app, @%s, at https://api.slack.com/apps.\n", appBotHandle(appConfig{Name: name, Members: config.Members}))
	return nil
}
