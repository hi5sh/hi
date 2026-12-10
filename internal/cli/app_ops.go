package cli

// A team's ops channel (docs/specs/ideas/hi_app_ops.md, release 1): its
// incidents, warnings, security, keys, and access go to a second Slack
// channel for the people with the know-how, so the main one stays for
// releases, ideas, and the app. Without one, everything goes to the main
// channel, as before.

import (
	"fmt"
	"io"
	"path/filepath"
)

// opsChannel is where operations and security go: the ops channel, or
// the main one when the team has none.
func (c appConfig) opsChannel() string {
	return firstNonEmpty(c.OpsChannel, c.Channel)
}

// ownersChannel is where what only the app's owners and developers need
// goes: the ops channel, unless that is the server's ops feed, whose
// admins have nothing to do with it; then the app's own channel, where
// its owners are (v2.6.434).
func (c appConfig) ownersChannel() string {
	if appOnOpsFeed(c) {
		return c.Channel
	}
	return c.opsChannel()
}

// incidentChannel is where an incident that starts its own thread is
// posted: the ops channel, but a job's in the owners' channel. A job is
// the app's own work, and its owners and developers see to it.
func (c appConfig) incidentChannel(incident appIncident) string {
	if incident.Kind == "job" {
		return c.ownersChannel()
	}
	return c.opsChannel()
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
	usage := usageError{"usage: hi app ops <name> [feed]"}
	if len(args) == 0 || len(args) > 2 {
		return usage
	}
	name := args[0]
	config, err := loadApp(name)
	if err != nil {
		return err
	}
	if len(args) == 1 {
		if appOnOpsFeed(config) {
			fmt.Fprintf(stdout, "App %s: releases, ideas, and the app in %s; incidents, breakage, and security in the server's ops channel, %s: a short line each, the rest in its thread.\n", name, config.Channel, config.OpsChannel)
			return nil
		}
		fmt.Fprintf(stdout, "App %s: releases, ideas, and the app in %s; incidents, warnings, security, keys, and access in %s. The server's ops channel is another: hi app ops %s feed\n", name, config.Channel, firstNonEmpty(config.OpsChannel, config.Channel), name)
		return nil
	}
	// One ops channel for the server and all its apps
	// (hi_slack_one_ops_channel.md).
	feed := appServerOpsFeed()
	if id := args[1]; feed == "" || (id != "feed" && id != feed) {
		return fmt.Errorf("app %s posts its operations in the server's ops channel; to move that channel for all apps: hi server slack ops <channel ID>", name)
	}
	if config.OpsChannel == feed {
		fmt.Fprintf(stdout, "App %s posts its operations in the server's ops channel, %s.\n", name, feed)
		return nil
	}
	secrets, err := loadAppSecrets(name)
	if err != nil {
		return fmt.Errorf("the app's secrets: %w", err)
	}
	channel, err := appCheckChannel(appBotHandle(config), secrets.SlackBotToken, feed)
	if err != nil {
		return err
	}
	config.OpsChannel = feed
	fmt.Fprintf(stdout, "App %s posts incidents, breakage, and security in the server's ops channel, #%s, now: a short line each, the rest in its thread. Releases, ideas, and the app stay in %s.\n", name, channel, config.Channel)
	if err := saveApp(config); err != nil {
		return err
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
  of every app on it. hi posts each of this app's incidents, warnings,
  downtime, advisories, keys, access, and the dev box's site asks there
  as one short line, "*%[3]s* · …", with the detail in its thread, and
  wakes you in those threads. You hear this app's threads
  only, and you answer only in them: you can't start a post in the feed,
  or read or touch another app's threads. Answer there, and be technical.
  Keep the first line of anything you post short; put logs and detail in
  the thread.

People reach you in the feed by answering in one of this app's threads,
or with a new message that starts "@%[4]s %[3]s …".

A job's incident (a job failed, is blocked, or stopped moving) isn't in
the feed: hi posts it in the main channel, tags the app's owners and
developers, and wakes you in its thread. The job is their work, so be
technical in that thread, as in the feed.

Asked in the main channel about something that's in ops (the app is
down), say what it means for the people in plain words,
and that the owners have it in the ops feed. Don't copy technical
detail, keys, hosts, or logs into the main channel.

Changes to permissions are said only in the ops feed: who is an
owner, a developer, or a contributor, who may use the dev
page, the addresses' privacy and sign-in, the sites the dev box may
reach, the app's keys and sign-ins. Asked about them in the main
channel, point the person to an owner.
`, config.Channel, config.OpsChannel, config.Name, appServerBotHandle)
}
