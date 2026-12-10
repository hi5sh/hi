# One ops channel per server

Status: Approved (2026-11-30). Amended 2026-12-10: each app may have an
ops channel of its own again (Three channels, below).

Dependencies: [hi_slack_ops_feed.md](hi_slack_ops_feed.md) (the ops
feed, its short lines and threads), [hi_slack_one_app.md](hi_slack_one_app.md)
(`@hi`, the server's Slack app), [hi_app_signin_health.md](hi_app_signin_health.md)
(the server's sign-in news).

## Goal

A server with `@hi` had two channels for its admins: the approvals
channel (requests, the server's warnings, sign-in news) and the ops feed
(every app's operations). The same people read both, and one breakage
was posted in each: "ChatGPT stopped working for …" in one, "The lead's
ChatGPT sign-in doesn't work …" for each app in the other. Routine
changes ("X changed the app's sign-in") filled the feed between them.

- **One channel.** The server's ops channel is for the admins and the
  people who run the apps. Approvals, the server's warnings, and every
  app's ops lines go there.
- **One place sets it:** Server → Slack on the admin page, or `hi server
  slack ops <channel ID>`. Every app on `@hi` uses it; an app has no ops
  channel of its own there.
- **Only what needs someone.** Incidents, something broken or stuck, and
  security that matters. Routine changes stay in the admin page's
  Activity.

## The design

### The setting

- `slack.json` keeps one channel, `channel`. A file with `ops_channel`
  (the old feed) makes the feed the channel and drops `ops_channel`; the
  server writes it so at its next start. Open requests' cards are posted
  again in the new channel, since Slack updates a message only in its own.
- `hi server slack ops <channel ID>` and the admin page's **Ops channel**
  move it. It can't be turned off. Every app on `@hi` moves with it.
- hi invites nobody to it: not a new app's owners, not an app's owners
  when it moves. The server's admins add the people who need it
  themselves (v2.6.312). An app's owners are invited to its own channel.
- The server puts every app on `@hi` on it: at its start, when an app
  comes onto `@hi`, and when the channel moves. An app whose own channel
  is the ops channel is left, and the server's log says so.
- `hi app ops <app> <channel ID>` is refused for an app on `@hi`. The new
  app wizard and `hi app slack shared` don't ask for an ops channel. An
  app with a Slack app of its own keeps its own ops channel, as before.

### One post for one breakage

- An app on the ops channel no longer posts its own "The lead's … sign-in
  doesn't work, so it uses OpenRouter" or "… is signed in again". The
  server's sign-in news says it once for every app on the sign-in, and
  again when it works. The app still keeps count, so it doesn't post the
  old ones later.

### What the channel hears

Kept: incidents and their threads, production down, stuck jobs, failed
snapshots, budgets, the Vault source, the server unreachable, sign-in news
(stopped, limit, low, about to end, works again), pushes to production,
first email sign-ins, the dev box's site asks, freezes and pauses (one
line, with who and why), restores, data copies, failed admin page jobs,
an address made public, sign-in turned off on an address, someone made an
owner, server admins changed, shared keys spent outside hi.
An app with an App Ops channel posts its own there instead (Three
channels, below).

Dropped (Activity keeps the admin page's):

- Admin page settings saved, jobs that worked, terminals opened and
  closed, renames started.
- An app's sign-in rule changed (unless turned off), levels other than
  owner, an address made internal again.
- "X asked the app to freeze" and "App X did freeze": the freeze's own
  line says it.

### Quieter still (v2.6.319)

A weekly "demo's production looked up 1 hosts this week it hadn't in 30
days: fastdl.mongodb.org" read as an alert, and the lead's answer
in its thread could only guess. Nothing in it needed anyone. The rule:
a line goes in the channel only when someone has to act or check; what
hi noticed or mended itself goes in the admin page's Activity, as `hi`,
with the app's name.

Moved to Activity:

- The week's hosts production looked up that it hadn't in 30 days. The
  hosts that matter are incidents of their own (watch-hosts.txt, big
  uploads).
- A host added to a box's allowlist (`allowlist-added`): an owner
  allowed it. It was an incident.
- The week's advisories for the app's packages: none of them is urgent,
  as the urgent ones are incidents. The admin page's Advisories and `hi
  app advisories` list them.
- "hi removed a production box a stopped deploy left running": mended.

Moved to the app's own channel: hi's one-time asks to the lead about a
new rule ("hi now watches the app's long work", "hi now hands the app's
background work over at every release"). The task the lead files is
the owners', and the owners are there.

Off by default: the server's daily, weekly, and monthly spend reports
(the policy's `reports` turns them on; the admin page's Spend shows the
same). A report for a period with nothing in it isn't posted.

### Three channels (v2.6.436)

One channel for every app's operations proved too many: the admins saw
patman's stuck news-poll and keepalive's data copies, which only the
apps' owners and developers can act on, and those people aren't in the
ops channel. v2.6.434 and v2.6.435 moved jobs' incidents and data
copies to the app's channel; this replaces that. An app on `@hi` has
three channels now:

| Channel | Who is in it | What hi posts there |
| --- | --- | --- |
| **App Dev**, the app's channel | the app's people | new versions, when Publish's Notify in Slack is on (one line: App, Docs, Changelog); feedback, bug reports, help asks, the dev box's notes. People talk to `@hi` here. |
| **App Ops**, the app's own | its owners and developers | its incidents (jobs too, tagging owners and developers), production down, data copies, restores, freezes, security, keys, access, the dev box's site asks |
| **The server's ops channel** | the server's admins | approvals, the server's warnings, sign-in news; and all of App Ops for an app without one |

- **Setting them.** The app's Slack view on the admin page sets both:
  pick a channel `@hi` is in, or **Make the channel**, which makes a
  private `#<app>-ops` and invites the owners and developers. On the
  machine: `hi app slack channel <app> <channel ID>` for App Dev, and
  `hi app ops <app> <channel ID> | new [<name>] | feed` for App Ops.
- **App Ops is optional.** Without one, the app's operations go to the
  server's ops channel as before, and move with it. `ops_own` in
  `app.json` marks an App Ops channel, so the server's channel moving
  leaves it alone. `hi app ops <app> feed` gives it back.
- **People.** hi invites the owners and developers to App Ops when it is
  set, and anyone made an owner or developer later. A job's incident
  tags them, wherever it is posted.
- **One post for one breakage stays.** Sign-in news is the server's: an
  app on `@hi` never posts its own, in App Ops either.
- **Moving App Dev** leaves the old channel's threads there; an open
  incident keeps its thread. The lead restarts on the new channels.

## Considered and rejected

- **Keep the approvals channel, move the apps' lines there.** The apps
  already post in the feed and its threads are theirs; moving the
  approvals is one card per open request.
- **A filter on the channel's side (a level per notice).** Each post's
  site knows what it is; dropping it there is simpler than a level on
  every notice.
