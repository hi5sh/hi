# One ops channel per server

Status: Approved (2026-11-30).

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

Kept: incidents and their threads (not jobs', below), production down, failed
snapshots, budgets, the Vault source, the server unreachable, sign-in news
(stopped, limit, low, about to end, works again), pushes to production,
first email sign-ins, the dev box's site asks, freezes and pauses (one
line, with who and why), restores, failed admin page jobs,
an address made public, sign-in turned off on an address, someone made an
owner, server admins changed, shared keys spent outside hi.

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

### Jobs go to the app's channel (v2.6.434)

A job's incident (JOB FAILED, JOB BLOCKED, JOB STALLED) is the app's own
work, and its owners and developers see to it. They aren't in the ops
channel, and its admins had nothing to do with patman's news-poll. On
the ops channel, a job's incident is posted in the app's own channel
instead, its thread is the lead's there, and the post tags the app's
owners and developers. An app with an ops channel of its own keeps its
jobs' incidents there, tagged the same way.

"Production now has a copy of the preview's data", an owner's step on
their own app, goes to the app's channel the same way: its owners are
there, and the admins have nothing to do.

## Considered and rejected

- **Keep the approvals channel, move the apps' lines there.** The apps
  already post in the feed and its threads are theirs; moving the
  approvals is one card per open request.
- **A filter on the channel's side (a level per notice).** Each post's
  site knows what it is; dropping it there is simpler than a level on
  every notice.
