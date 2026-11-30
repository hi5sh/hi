package cli

// A team's ops channel (docs/specs/ideas/hi_app_ops.md, release 1): its
// incidents, warnings, security, keys, and access go to a second Slack
// channel for the people with the know-how, so the main one stays for
// releases, ideas, and the app. Without one, everything goes to the main
// channel, as before.

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
)

// opsChannel is where operations and security go: the ops channel, or
// the main one when the team has none.
func (c appConfig) opsChannel() string {
	return firstNonEmpty(c.OpsChannel, c.Channel)
}

// appChannels are the channels the lead talks in.
func (c appConfig) appChannels() []string {
	if c.OpsChannel == "" || c.OpsChannel == c.Channel {
		return []string{c.Channel}
	}
	return []string{c.Channel, c.OpsChannel}
}

// appChannelLogDir is a channel's log: the main channel's in channel/,
// the ops channel's in channel/ops/.
func appChannelLogDir(team string, config appConfig, channel string) string {
	if channel != "" && channel == config.OpsChannel && channel != config.Channel {
		return filepath.Join(appChannelDir(team), "ops")
	}
	return appChannelDir(team)
}

// appOpsCommand is hi app ops <name> [<channel ID>|off].
func appOpsCommand(args []string, stdout io.Writer) error {
	usage := usageError{"usage: hi app ops <name> [<channel ID>|feed|off]"}
	if len(args) == 0 || len(args) > 2 {
		return usage
	}
	name := args[0]
	config, err := loadTeam(name)
	if err != nil {
		return err
	}
	if len(args) == 1 {
		if config.OpsChannel == "" {
			fmt.Fprintf(stdout, "App %s posts everything in its channel, %s. A second channel for operations and security: hi app ops %s <channel ID>\n", name, config.Channel, name)
			return nil
		}
		if appOnOpsFeed(config) {
			fmt.Fprintf(stdout, "App %s: releases, ideas, and the app in %s; incidents, warnings, security, keys, and access in the server's ops feed, %s: a short line each, the rest in its thread.\n", name, config.Channel, config.OpsChannel)
			return nil
		}
		fmt.Fprintf(stdout, "App %s: releases, ideas, and the app in %s; incidents, warnings, security, keys, and access in %s.\n", name, config.Channel, config.OpsChannel)
		if feed := appServerOpsFeed(); feed != "" && appUsesServerSlack(config) {
			fmt.Fprintf(stdout, "To use the server's ops feed instead: hi app ops %s feed\n", name)
		}
		return nil
	}
	id := args[1]
	if id == "feed" || (id != "off" && id == appServerOpsFeed()) {
		// The server's ops feed (app_ops_feed.go).
		if !appUsesServerSlack(config) {
			return errors.New("the server's ops feed is for apps on the server's Slack app, @" + appServerBotHandle + ": hi app slack shared " + name + " first")
		}
		if id = appServerOpsFeed(); id == "" {
			return errors.New("the server has no ops feed: Server → Slack on the admin page, or hi server slack ops <channel ID>")
		}
	}
	switch {
	case id == "off" && appUsesServerSlack(config):
		return errors.New("an app on the server's Slack app keeps two channels; give another ops channel's ID instead")
	case id == "off":
		if config.OpsChannel == "" {
			fmt.Fprintf(stdout, "App %s has no ops channel.\n", name)
			return nil
		}
		config.OpsChannel = ""
	case !slackIDPattern.MatchString(id):
		return fmt.Errorf("the ops channel is a Slack channel ID, such as C07ABC123, not %q", id)
	case id == config.Channel:
		return fmt.Errorf("%s is the app's main channel; the ops channel is a second one", id)
	default:
		secrets, err := loadTeamSecrets(name)
		if err != nil {
			return fmt.Errorf("the app's secrets: %w", err)
		}
		channel, err := appCheckChannel(appBotHandle(config), secrets.SlackBotToken, id)
		if err != nil {
			return err
		}
		config.OpsChannel = id
		if appOnOpsFeed(config) {
			fmt.Fprintf(stdout, "App %s posts incidents, warnings, security, keys, and access in the server's ops feed, #%s, now: a short line each, the rest in its thread. Releases, ideas, and the app stay in %s.\n", name, channel, config.Channel)
			if err := appSlackInvite(secrets.SlackBotToken, id, appSlackIDs(config.Owners)); err != nil {
				fmt.Fprintf(stdout, "Slack didn't invite the owners to #%s: %v\n", channel, err)
			}
			break
		}
		fmt.Fprintf(stdout, "App %s posts incidents, warnings, security, keys, and access in #%s now; releases, ideas, and the app stay in %s.\n", name, channel, config.Channel)
		fmt.Fprintln(stdout, "Keep it to people with the know-how: a private channel, for owners and developers.")
	}
	if err := saveTeam(config); err != nil {
		return err
	}
	if config.OpsChannel == "" {
		fmt.Fprintf(stdout, "App %s posts everything in %s again.\n", name, config.Channel)
	}
	if appState(name) != "up" {
		fmt.Fprintf(stdout, "The lead hears it from the app's next start: hi app up %s.\n", name)
		return nil
	}
	fmt.Fprintln(stdout, "The lead restarts to talk in both channels; the app stays up.")
	return appUp(name, stdout)
}

// appSkillOps tells the lead about the ops channel, when there is one.
func appSkillOps(config appConfig) string {
	if config.OpsChannel == "" || config.OpsChannel == config.Channel {
		return ""
	}
	if appOnOpsFeed(config) {
		return appSkillOpsFeed(config)
	}
	return fmt.Sprintf(`
## Two channels

The app has two Slack channels, and you're in both:

- **The main channel** (%[1]s) is for the people who use and shape the
  app: releases, Stage, tasks, ideas, the helper's feedback. Talk there in
  plain words.
- **The ops channel** (%[2]s) is for the owners and the technical people:
  incidents, jobs, warnings, downtime, advisories, keys, access, and the
  dev box's site asks. hi posts those there, and wakes you in their
  threads; answer there, and be technical.

Asked in the main channel about something that's in ops (the app is
down, a job stopped), say what it means for the people in plain words,
and that the owners have it in the ops channel. Don't copy technical
detail, keys, hosts, or logs into the main channel.

Changes to permissions are said only in the ops channel: who is an
owner, a developer, or a contributor, who may use the dev
page, the addresses' privacy and sign-in, the sites the dev box may
reach, the app's keys and sign-ins. Asked about them in the main
channel, answer the person in a DM or point them to an owner.
`, config.Channel, config.OpsChannel)
}

// appSkillOpsFeed tells the lead about the server's ops feed.
func appSkillOpsFeed(config appConfig) string {
	return fmt.Sprintf(`
## Two channels

The app has two Slack channels:

- **The main channel** (%[1]s) is for the people who use and shape the
  app: releases, Stage, tasks, ideas, the helper's feedback. Talk there in
  plain words.
- **The ops feed** (%[2]s) is the server's one channel for the operations
  of every app on it. hi posts each of this app's incidents, jobs,
  warnings, downtime, advisories, keys, access, and the dev box's site
  asks there as one short line, "*%[3]s* · …", with the detail in its
  thread, and wakes you in those threads. You hear this app's threads
  only, and you answer only in them: you can't start a post in the feed,
  or read or touch another app's threads. Answer there, and be technical.
  Keep the first line of anything you post short; put logs and detail in
  the thread.

People reach you in the feed by answering in one of this app's threads,
or with a new message that starts "@%[4]s %[3]s …".

Asked in the main channel about something that's in ops (the app is
down, a job stopped), say what it means for the people in plain words,
and that the owners have it in the ops feed. Don't copy technical
detail, keys, hosts, or logs into the main channel.

Changes to permissions are said only in the ops feed: who is an
owner, a developer, or a contributor, who may use the dev
page, the addresses' privacy and sign-in, the sites the dev box may
reach, the app's keys and sign-ins. Asked about them in the main
channel, point the person to an owner.
`, config.Channel, config.OpsChannel, config.Name, appServerBotHandle)
}
