package cli

// An app's three channels (hi_slack_one_ops_channel.md, "Three
// channels"):
//
//   - App Dev, the app's channel (Channel): people talk to @hi there, and
//     hi posts new versions, feedback, and the developers' asks.
//   - App Ops, the app's own ops channel (OpsChannel with OpsOwn): its
//     incidents, warnings, security, keys, and access, for its owners and
//     developers, whom hi invites.
//   - The server's ops channel: the server's approvals and warnings, and
//     the operations of every app without an App Ops channel.
//
// An app with a Slack app of its own, from before @hi, has its ops
// channel or none; without one, everything goes to its channel.

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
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

// appOpsPeople are those who see to an app's operations, its owners and
// developers, by their Slack IDs: hi invites them to its App Ops channel,
// and tags them on a job's incident.
func appOpsPeople(config appConfig) []string {
	var ids []string
	for _, id := range appSlackIDs(slices.Concat(config.Owners, config.Developers)) {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// appInviteToOps invites someone just made an owner or developer to the
// app's App Ops channel.
func appInviteToOps(config appConfig, user string) error {
	if !config.OpsOwn || !appUsesServerSlack(config) || !slackIDPattern.MatchString(user) {
		return nil
	}
	token, err := appServerSlackToken()
	if err != nil {
		return err
	}
	return appSlackInvite(token, config.OpsChannel, []string{user})
}

// appCheckChannelFree refuses a channel another app on the machine talks
// in, or one the app records: one channel is one app's.
func appCheckChannelFree(config appConfig, channel string) error {
	if !slackIDPattern.MatchString(channel) {
		return fmt.Errorf("a channel ID looks like C07ABC123, not %q", channel)
	}
	for _, ingest := range config.SlackIngest {
		if ingest.Channel == channel {
			return fmt.Errorf("app %s records that channel without taking part; stop that first: hi app slack ingest %s remove %s", config.Name, config.Name, channel)
		}
	}
	for _, name := range adminAppNames() {
		other, err := loadApp(name)
		if err != nil || name == config.Name {
			continue
		}
		if other.Channel == channel || (other.OpsOwn && other.OpsChannel == channel) {
			return fmt.Errorf("that is a channel of app %s; an app's channels are its own", name)
		}
	}
	return nil
}

const appOpsUsage = "usage: hi app ops <name> [<channel ID> | new [<channel name>] | feed]"

// appOpsCommand is hi app ops: where the app's operations go, and its
// App Ops channel, picked, made by hi, or given back to the server's.
func appOpsCommand(args []string, stdout io.Writer) error {
	if len(args) == 0 || len(args) > 3 {
		return usageError{appOpsUsage}
	}
	name := args[0]
	config, err := loadApp(name)
	if err != nil {
		return err
	}
	if len(args) == 1 {
		switch {
		case appOnOpsFeed(config):
			fmt.Fprintf(stdout, "App %s: people and new versions in %s, its App Dev channel. It has no App Ops channel, so its incidents, breakage, and security go to the server's ops channel, %s. To give it one: hi app ops %s <channel ID>, or hi app ops %s new\n", name, config.Channel, config.OpsChannel, name, name)
		case config.OpsOwn:
			fmt.Fprintf(stdout, "App %s: people and new versions in %s, its App Dev channel; incidents, breakage, and security in %s, its App Ops channel. To use the server's ops channel instead: hi app ops %s feed\n", name, config.Channel, config.OpsChannel, name)
		default:
			fmt.Fprintf(stdout, "App %s: releases, ideas, and the app in %s; incidents, warnings, security, keys, and access in %s.\n", name, config.Channel, config.opsChannel())
		}
		return nil
	}
	if !appUsesServerSlack(config) {
		return fmt.Errorf("app %s has a Slack app of its own, which hi no longer runs; move it to @%s first: hi app slack shared %s", name, appServerBotHandle, name)
	}
	token, err := appServerSlackReady()
	if err != nil {
		return err
	}
	feed := appServerOpsFeed()
	target := args[1]
	switch {
	case target == "feed" || (target == feed && feed != ""):
		if len(args) != 2 {
			return usageError{appOpsUsage}
		}
		if feed == "" {
			return errors.New("the server's Slack app has no ops channel: Server → Slack on the admin page, or hi server slack ops <channel ID>")
		}
		if config.OpsChannel == feed && !config.OpsOwn {
			fmt.Fprintf(stdout, "App %s posts its operations in the server's ops channel, %s.\n", name, feed)
			return nil
		}
		config.OpsChannel, config.OpsOwn = feed, false
		fmt.Fprintf(stdout, "App %s posts its incidents, breakage, and security in the server's ops channel, %s, now: a short line each, the rest in its thread. hi no longer posts in its own ops channel.\n", name, feed)
	case target == "new":
		channelName := name + "-ops"
		if len(args) == 3 {
			channelName = args[2]
		}
		if channelName, err = appSlackChannelName(channelName); err != nil {
			return err
		}
		// A private channel, as the server's: incidents name hosts and
		// show logs.
		id, err := appSlackMakeChannel(token, channelName, true, appOpsPeople(config))
		if id == "" {
			return err
		}
		if err != nil {
			fmt.Fprintf(stdout, "%v\n", err)
		}
		config.OpsChannel, config.OpsOwn = id, true
		fmt.Fprintf(stdout, "hi made #%s, a private channel, with the app's owners and developers in it. App %s posts its incidents, breakage, and security there now, its App Ops channel.\n", channelName, name)
	default:
		if len(args) != 2 {
			return usageError{appOpsUsage}
		}
		if target == config.Channel {
			return fmt.Errorf("%s is the app's own channel, App Dev; App Ops is a channel of its own", target)
		}
		if err := appCheckChannelFree(config, target); err != nil {
			return err
		}
		channelName, err := appCheckChannel(appServerBotHandle, token, target)
		if err != nil {
			return err
		}
		if config.OpsOwn && config.OpsChannel == target {
			fmt.Fprintf(stdout, "App %s's App Ops channel is #%s already.\n", name, channelName)
			return nil
		}
		config.OpsChannel, config.OpsOwn = target, true
		fmt.Fprintf(stdout, "App %s posts its incidents, breakage, and security in #%s now, its App Ops channel.\n", name, channelName)
		if err := appSlackInvite(token, target, appOpsPeople(config)); err != nil {
			fmt.Fprintf(stdout, "Slack didn't invite the app's owners and developers to #%s: %v\n", channelName, err)
		} else {
			fmt.Fprintln(stdout, "hi invited its owners and developers.")
		}
	}
	if err := saveApp(config); err != nil {
		return err
	}
	return appTakeChannels(config, stdout)
}

// appTakeChannels has the server and the lead take an app's channels:
// the server's router at once, and the lead when it starts again.
func appTakeChannels(config appConfig, stdout io.Writer) error {
	feed := ""
	if appOnOpsFeed(config) {
		feed = config.OpsChannel
	}
	boxSlackSetChannels(appKeysDir(config.Name), config.appChannels(), feed)
	if err := adminOrgCall(http.MethodPost, "/admin/slack/apps", nil, nil); err != nil {
		fmt.Fprintln(stdout, "The server takes the app's channels within a minute.")
	}
	if appState(config.Name) != "up" {
		fmt.Fprintf(stdout, "The lead takes them from the app's next start: hi app up %s.\n", config.Name)
		return nil
	}
	fmt.Fprintln(stdout, "The lead restarts to take them; the app stays up.")
	return appUp(config.Name, stdout)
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
channel, %[3]s.
`, config.Channel, config.OpsChannel, map[bool]string{true: "point the person to an owner", false: "answer the person in a DM or point them to an owner"}[appUsesServerSlack(config)])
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
  of every app on it, as this app has no ops channel of its own. hi
  posts each of this app's incidents, jobs, warnings, downtime,
  advisories, keys, access, and the dev box's site asks there as one
  short line, "*%[3]s* · …", with the detail in its thread, and wakes
  you in those threads. You hear this app's threads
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
