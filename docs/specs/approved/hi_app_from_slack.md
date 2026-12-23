# A new app from Slack, and apps that sleep

Status: Approved (2026-12-02). Release 1 built in v2.6.343. Releases
2 and 3 are not built.

Dependencies: [hi_slack_one_app.md](hi_slack_one_app.md)
(`@hi`, the router, the Home tab), [hi_slack_one_ops_channel.md](hi_slack_one_ops_channel.md)
(the server's ops channel), [hi_app.md](hi_app.md),
[hi_model_spend.md](hi_model_spend.md).

## Goal

A new app takes the admin page's wizard today: nine steps, most of them
answered the same way every time on a server with `@hi`. Many apps are
small and short-lived: a tool for one channel, a script that runs at
night.

- **A new app in one form, from Slack.** A server's owner or admin
  clicks **Create app** on `@hi`'s Home tab, or types `/hi app create`.
  One Slack form, good defaults, and the app answers in its channel a
  few minutes later.
- **Two kinds cover most apps:** a web app, or a server app with no web
  page. No adopt, no Git in the form.
- **Apps sleep and wake.** An app nobody used for a day sleeps: all of
  it stops. `@hi` in its channel wakes it. `/hi app sleep` puts it to
  sleep now.

## Decided

Decided with the owner on 2026-12-01:

1. **Memory is not limited.** The server's admins are warned in the ops
   channel when the machine's memory in use (the admin page's Memory bar,
   "18.5 GB of 122 GB") reaches 80%, and again at 90%.
2. **Start-up time is acceptable.** A new or waking app may take a few
   minutes.
3. **Only the server's owner and admins create apps.** Inviting `@hi` to
   a channel creates nothing. The Home tab's **Create app** and `/hi app
   create` open the same form.
4. **No spend limit by default.** The server's admins set one if they
   want it (the app's model spend, as today).
5. **People from other companies (Slack Connect)** may use an app when
   its Slack settings allow it. Off by default.
6. **Idle apps sleep, and wake on demand.** Asleep, everything stops:
   the lead, memory, dev, Stage and Production. The server's Slack
   gateway still takes the channel's messages, and `@hi` in the channel
   wakes the whole app. Sleep after idle days is on or off, with a number
   of days: 1 by default, set on the admin page or with `/hi app
   sleep-time <days|off>`. `/hi app sleep` puts an app to sleep at once.
7. **No new Slack event.** Nothing happens on an invite, so the manifest
   needs no `member_joined_channel`.
8. **The simple cases only.** A web app or a server app. Adopting a
   project and a Git remote come later: a coder can fetch a repository in
   a task, and the dev page connects a Git remote (below).

## What there is today

- The wizard's steps: `adminNewSteps` (`admin_new.go:31`). On `@hi`,
  `lead` and `slack` are skipped (`admin_new.go:1143`).
- `adminCreate` (`admin_new.go:1124`) writes the answers and runs `hi app
  new --from`, then `hi app up`, as an admin job.
- Templates: `hi-app` (a web app, the webapp template with a blank page).
  No app template is without a web page: `service` (FastAPI) doesn't
  extend `hi-app`, so it isn't an app's. The wizard's **Empty** starts a
  project with only a README and the team's rules.
- `/hi` is for approvers only (`slack.go:767`). `app` is not one of its
  words (`slackServerWords`, `slack_router.go:283`), so `/hi app …` in an
  app's channel goes to that app's lead today.
- The router drops events in channels no app has (`slack_router.go:328`).
  When an app's lead isn't connected, it says so once an hour
  (`noticeDown`).
- The Home tab shows **Admin page** to the server's admins and owner
  (`homeAdminURL`, `home.go:167`).
- `hi app down` stops an app and keeps its folder; `hi app up` starts it.

## The design

### Create app

**Where.** On the Home tab, a **Create app** button under **Your server**,
next to **Admin page**, for the same people. `/hi app create` opens the
same form. Anyone else gets: "Only the server's admins create apps. Ask
your IT team." The button is not shown to them.

**The form** (a Slack modal):

| Field | Default |
|---|---|
| Name | empty; `^[a-z][a-z0-9-]{0,19}$`, not `admin` or `app`, checked on Create |
| Kind | Web app · Server app (no web page) |
| What it is for | empty; becomes the app's purpose and the lead's first brief |
| Channel | New channel `#<name>` · or a channel `@hi` is in |
| Private channel | off |
| Owners | you; more people picked from the workspace |
| Lead's model | `gpt-sol-latest`, hi's default lead model, on OpenRouter |

Under the form, in one line: "Uses the server's keys. No spend limit.
Addresses on the server's network. Change these later on the admin page."

**What hi fills in:**

- **Agents and models:** hi's defaults for a new app, as the wizard
  offers them (decided 2026-12-02): the lead on the form's model, the
  coder Claude Code, the reviewer Codex. Paid as the wizard's defaults
  are: the shared key `openrouter`, else this machine's; the shared key
  `claude`, else this machine's Claude sign-in; this machine's Codex
  (ChatGPT sign-in or key). When one is missing, @hi says so after
  Create, and the draft waits on the admin page.
- **Code:** `hi-app` for a web app. An empty project for a server app,
  whose purpose ends "A server app with no web page: it answers / with
  its status only", since hi asks production's `/` whether it answers
  (`app_health.go`). No Git remote.
- **Network:** the server's NetBird key when it has one, else "later".
  Addresses on the machine's domain when it has one, else NetBird names.
- **Heartbeats:** none.
- **Ops:** the server's ops channel.
- **Spend:** no limit.

**On Create.** What Slack's 3 seconds allow is checked while the form is
open, and said under its field: the name, whether a draft has it
already, a channel that is another app's or the ops channel or without
`@hi`, Private with a picked channel, no owner, a model's name. Then the
form closes, and the rest goes on in the background:

1. The draft, as the admin page starts one, with the purpose.
2. The channel: made, with the person in it, or the picked one.
3. `@hi` posts in it: "<person> is creating the app *<name>* here. Its
   lead answers in a few minutes."
4. The wizard's other steps, with their checks, then the admin page's
   Create job, which `@hi` watches.
5. Done: the message says the app is created, `@hi` here reaches its
   lead, and `/hi dev` opens its dev page. The server asks the app's
   service (`POST /greet` on its socket) for the lead's hello, which the
   lead writes and the service posts in the message's thread.

A failure updates the message (or, before there is a channel, is a DM
from `@hi`) with why, the job's last line when it was the job, and goes
to the ops channel too.

The draft is kept as the wizard's drafts are, so a failed app can be
fixed on the admin page and created again.

### Sleep and wake

**Asleep** means the whole app is stopped (`hi app down`): the lead,
memory, the dev box, Stage and Production. Its addresses don't answer.
The folder, the data, the channel and the settings stay. The server's
Slack gateway is up all the time, so it still takes the channel's
events.

**When.** An app sleeps after N days with no message to its lead, no
work or worker running, no visit to its dev page, and no visit to Stage
or Production (the relays count visits).

- **The server's setting:** on or off, and N. On, with N = 1, by
  default. On the admin page: Server → Apps → **Sleep when idle**, a
  switch and a number of days.
- **An app's own setting** overrides it: the app's Settings → **Sleep
  when idle**: the server's, off, or N days.
- **`/hi app sleep-time <days|off>`** sets it from Slack. In an app's
  channel it sets that app's; elsewhere the server's. `/hi app
  sleep-time` alone says what it is. A server admin may set the
  server's; an app's owner or a server admin the app's.
- Apps made before this sleep too, by the server's setting. The release
  note says so, and how to turn it off for an app.

**`/hi app sleep [<app>]`.** In an app's channel the app is that
channel's. An owner or a server admin may do it. The lead finishes its
current reply first; running work is asked to stop, as `hi app down`
does. `@hi` posts in the channel: "*<name>* is asleep. Write to @hi
here to wake it."

**Waking.** The router knows the server's sleeping apps. In a sleeping
app's channel:

1. **A message to `@hi`** (an `app_mention`) wakes the app: the server
   starts it (`hi app up`), reacts with ⏳ on the message, and holds the
   channel's events from then on. When the lead's socket connects, it
   hands them to the lead in order and removes the ⏳.
2. **Other messages and reactions** don't wake it. The broker's channel
   log takes them in when the app is up again, as it does after any
   stop.
3. **A slash command or a button** in a sleeping app's channel wakes it
   too, and is acked at once: "*<name>* is waking up, about a minute.
   Try again then."
4. Held events wait up to 10 minutes. After that the server says in the
   thread that the app didn't start, and tells the ops channel.
5. Only people who may use the app wake it (decided, 5): a message from
   someone in another company doesn't wake an app that doesn't let them
   in.

`/hi app wake [<app>]` and the admin page's **Start** wake it too. A
visit to a sleeping app's address gets a page from the relay: "*<name>*
is asleep. Write to @hi in #<channel> to wake it." (Waking from a visit
is not in this.)

The Home tab and the admin page's app list show "asleep" for the app.

### People from other companies

The app's Slack page on the admin page (Bot, Channel, Ops Channel, then
Name) gets one setting under Ops Channel:

**Other companies**: a switch, off by default. "People from other
companies in a shared channel (Slack Connect) may talk to the lead."

- Off: the router doesn't give the lead events from people whose team
  isn't the server's workspace (the event's `user_team`). The first such
  message in a thread gets one reply: "This app only answers people in
  <workspace>."
- On: they talk to the lead as anyone in the channel does. They get no
  level in the app, as now: being in the channel gives nobody a level.

### Memory warning

The server reads the machine's memory every minute, as the admin page's
Memory bar does (`adminReadMemory`, `admin_usage.go:374`). When memory in
use stays at 80% or more for 5 minutes, the ops channel gets one line:

> Memory: 82% in use (100 of 122 GB). 12 apps are up, 3 asleep. Apps
> that sleep free memory: Admin page → Apps.

At 90% it says so again. Each level is told once, until memory has been
under it again for an hour. Nothing is stopped.

### Git later, on the dev page

The dev page's Pro view gets **Connect a Git repository**: GitHub or
GitLab, a new repository or an existing empty one, with the checks the
wizard makes today (`appCheckGitHub`, `appCheckGitLab`). The app pushes
its branch there from then on.

### `/hi` words

`app` becomes one of `/hi`'s own words, so `/hi app create|sleep|wake|sleep-time`
reaches the server from any channel. The `/hi`'s approvers-only gate
stays for the server's words, and `/hi app …` checks its own rights per
subcommand.

## Releases

1. **Create app.** The Home tab button, `/hi app create`, the form, the
   defaults, and the progress message.
2. **Sleep and wake.** Held events, ⏳, `/hi app sleep|wake|sleep-time`,
   sleep after idle days (the server's and each app's setting), the
   relay's "asleep" page, "asleep" on the Home tab and the admin page.
3. **People from other companies**, the **memory warning**, and **Connect
   a Git repository** on the dev page.

## Open questions

1. **Waking from a visit** to Production, through the relay, for apps
   whose users never write in Slack. Not in this; the page says how to
   wake the app.
