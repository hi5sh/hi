# One ops feed for all apps

Status: Approved (2026-11-30). The feed and the approvals channel are one
channel since [hi_slack_one_ops_channel.md](hi_slack_one_ops_channel.md),
and an app on `@hi` has no ops channel of its own.

Dependencies: [hi_slack_one_app.md](hi_slack_one_app.md) (one Slack
app, `@hi`, for every app on a server; the router; the lead's proxy),
[hi_app_ops.md](hi_app_ops.md) (an app's ops channel).

## Goal

Every app on `@hi` has two channels: `#<app>` and `#<app>-ops`. With
six apps that is twelve channels, and the ops ones are the same people.
Too many channels to keep track of.

- **One place sets the ops feed for all apps:** Server → Slack on the
  admin page, or `hi server slack ops <channel ID>`.
- **New apps take it.** The new app wizard picks the feed as the ops
  channel. A person can still pick or make another, as today.
- **Short lines.** Each notice in an ops channel is one short line. The
  detail is in that line's thread.
- **Threads go back to their app.** A reply in a notice's thread reaches
  that app's lead, and only that one.

## The design

### The setting

- `slack.json` (the server's Slack app) gets `ops_channel`: the feed.
- An app is on the feed when it is on `@hi` and its `ops_channel` is the
  feed. Nothing else marks it.
- Changing the feed moves the apps on the old one with it. Turning it off
  waits until no app uses it.
- When an app's own ops channel becomes the feed, that app is on it at
  once.
- `hi app ops <app> feed` moves an app onto it; `hi app ops <app> <channel
  ID>` takes it off again. The admin page has **Use the ops feed** on
  the app's Slack section and on Server → Slack, per app.

### Short lines

hi posts a notice in an app's ops channel (own or the feed) as its first
line. A first line over 140 characters is cut after its first sentence.
The rest goes in the line's thread. In the feed, the line starts with the
app's name: `*payments* · :warning: …`. Buttons stay on their post.

### Whose thread

- hi keeps the feed's threads of each app in `run/keys/ops-threads`, a
  timestamp a line, for 90 days. The lead's proxy mounts that folder.
- The router sends an event in the feed to the app whose thread it is in
  (a reply, a reaction on the line, a button on it).
- A new message `@hi payments …` in the feed goes to payments, and its thread
  is payments's from then on.
- Any other message to `@hi` in the feed gets an answer in its thread:
  how to reach an app's lead there, and the apps.

### What a lead may do in the feed

The proxy checks every call that names the feed:

- Post, set its status, upload: only in the app's threads.
- React, update, delete: only messages the server gave it, or it posted.
- Replies: only of the app's threads. `conversations.info` and
  `conversations.members` are allowed.
- No new top-level posts, no channel history, no pins.

### The channel log

The broker's log of the ops channel keeps the app's threads in the feed,
not other apps'.

## Considered and rejected

- **A marker in app.json ("ops": "server").** Equal channel IDs say the
  same, and nothing has to be kept in step.
- **Message metadata to find the app.** A reply's event doesn't carry its
  parent's metadata; hi would look up each parent in Slack.
