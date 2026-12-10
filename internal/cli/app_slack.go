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
	"       hi app slack shared <name>\n" +
	"                                                    the server's Slack app, @hi, for the app\n" +
	"       hi app slack channel <name> <channel ID>     move the app's channel, App Dev, to another\n" +
	"       hi app slack ingest <name> [add <channel> --by <owner> [--label L] [--from F] | remove <channel>]\n" +
	"                                                    the Slack channels the app records without taking part"

func appSlackCommand(args []string, stdout io.Writer) error {
	switch {
	case len(args) == 1:
		config, err := loadApp(args[0])
		if err != nil {
			return err
		}
		if appUsesServerSlack(config) {
			fmt.Fprintf(stdout, "App %s's bot is the server's Slack app, @%s, in %s.\n", config.Name, appServerBotHandle, strings.Join(config.appChannels(), " and "))
		} else {
			fmt.Fprintf(stdout, "App %s has a Slack app of its own, @%s. To use the server's instead: hi app slack shared %s\n", config.Name, appBotHandle(config), config.Name)
		}
		return nil
	case len(args) == 2 && args[0] == "shared":
		return appSlackShare(args[1], stdout)
	case len(args) == 3 && args[0] == "channel":
		return appSlackSetChannel(args[1], args[2], stdout)
	case len(args) >= 1 && args[0] == "ingest":
		return appSlackIngestCommand(args[1:], stdout)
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
	_, err := newSlackClient(token).InviteUsersToConversation(channel, people...)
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
	api := newSlackClient(token)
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
func appSlackShare(name string, stdout io.Writer) error {
	config, err := loadApp(name)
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
	// Its own channel, and the server's ops channel, the one for every
	// app's operations (hi_slack_one_ops_channel.md); @hi in each.
	opsChannel := appServerOpsFeed()
	if opsChannel == "" {
		return errors.New("the server's Slack app has no ops channel: Server → Slack on the admin page, or hi server slack ops <channel ID>")
	}
	if opsChannel == config.Channel {
		return fmt.Errorf("the app's channel, %s, is the server's ops channel; give the app a channel of its own first", config.Channel)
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
	if err := saveApp(config); err != nil {
		return err
	}
	// The app's own tokens go: the server's bot speaks for it now.
	if err := updateAppSecretsFile(name, func(secrets *appSecrets) error {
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

// appSlackSetChannel moves an app's own channel, App Dev, to another: the
// lead talks there, and hi posts there, from now on. Threads in the old
// channel stay there: an open incident keeps its thread.
func appSlackSetChannel(name, channel string, stdout io.Writer) error {
	config, err := loadApp(name)
	if err != nil {
		return err
	}
	if !appUsesServerSlack(config) {
		return fmt.Errorf("app %s has a Slack app of its own, which hi no longer runs; move it to @%s first: hi app slack shared %s", name, appServerBotHandle, name)
	}
	if channel == config.Channel {
		fmt.Fprintf(stdout, "App %s's channel is %s already.\n", name, channel)
		return nil
	}
	token, err := appServerSlackReady()
	if err != nil {
		return err
	}
	switch {
	case channel == appServerOpsFeed():
		return errors.New("that is the server's ops channel; the app's channel is one of its own")
	case channel == config.OpsChannel:
		return errors.New("that is the app's ops channel, App Ops; App Dev is a channel of its own")
	}
	if err := appCheckChannelFree(config, channel); err != nil {
		return err
	}
	channelName, err := appCheckChannel(appServerBotHandle, token, channel)
	if err != nil {
		return err
	}
	old := config.Channel
	for _, incident := range loadAppIncidents(name) {
		if incident.Status != "closed" && incident.Thread != "" && incident.Channel == "" {
			incident.Channel = old
			saveAppIncident(name, incident)
		}
	}
	config.Channel = channel
	if err := saveApp(config); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "App %s's channel, App Dev, is #%s now: people talk to @%s there, and hi posts new versions there. Threads in the old channel stay there.\n", name, channelName, appServerBotHandle)
	if err := appSlackInvite(token, channel, appOpsPeople(config)); err != nil {
		fmt.Fprintf(stdout, "Slack didn't invite the app's owners and developers to #%s: %v\n", channelName, err)
	}
	return appTakeChannels(config, stdout)
}
