# One Slack app for the server and all its apps

Status: Approved (2026-11-28). Release 2 built in v2.6.284 (apps move to
the server's Slack app) and v2.6.285 (new apps start on it). Release 3 is
not built: the code for an app's own Slack app is still there (`hi app
manifest`, `hi app key slack`, `hi app slack shared`), and goes when
every app on every machine has moved.

Dependencies: [hi_server.md](hi_server.md) (the server's Slack
app, Socket Mode, `/hi`, App Home), [hi_app.md](hi_app.md)
(one app, one channel, one Slack app), [hi_app_dm.md](hi_app_dm.md)
(which this ends), [hi_app_helper_signin.md](hi_app_helper_signin.md)
(`/hi-<app>`), [hi_app_say.md](hi_app_say.md) (`$HI_SAY_URL`),
[hi_app_dev_access.md](hi_app_dev_access.md) (who opens the dev
page), [hi_people.md](hi_people.md) (Slack IDs per workspace),
[hi_server_apps.md](hi_server_apps.md) (one server per machine),
[hi_server_vault.md](hi_server_vault.md).

## Goal

Today every app has a Slack app of its own. A new app costs about seven
steps at api.slack.com: create the app from the manifest, make the
app-level token, install, copy the bot token, invite the bot to two
channels, copy IDs. A change to the manifest is pasted and reinstalled
once per app. Where a workspace admin approves each new Slack app, every
hi app also waits for that.

- **One Slack app per server, set up once.** The server's Slack app is
  the bot of every app on it. A new app needs no Slack app: its channels
  take an `/invite @hi`, or one click that makes them.
- **People talk to a lead in its channel only.** Nobody writes to the
  bot in a DM. The bot still writes to people: links, sign-ins, "Needs
  you".
- **One bot that looks the same everywhere: `@hi`.** People call it
  `@hi` in any app's channel; the channel says which app.
- **No lead reaches another app.** One token for all apps must not let a
  lead read or post outside its own channels.
- **The Home tab is where a person finds their apps:** the dev page,
  Stage, Production, and the channel.
- **Hermes stays as it is.** Its Slack adapter, streaming, buttons and
  status keep working, with no fork.

Not in this: several machines' apps on one server (Managed mode,
[hi_server_apps.md](hi_server_apps.md)). The apps are on the
server's own machine, which is the rule today.

## Decided

Decided with the owner on 2026-11-28:

1. **No DMs from people to the bot.** People write to a lead in its
   channel, in threads. A private matter goes in a private channel. This
   ends [hi_app_dm.md](hi_app_dm.md).
2. **No approvals in Slack.** Production already moves only on a click on
   the dev page (`app_versions.go:404`). The DM approval (`dm:`) goes. A
   yes in the channel still lets the lead start work, as now.
3. **The dev page button opens the dev page's address.** The page signs
   the person in as it does now, so Slack never shows a sign-in link.
4. **The Home tab starts with the basics:** each app's links and channel.
5. **One look for the bot.** It is `hi` everywhere, with one name and
   picture. Leads don't get a name or picture of their own in Slack.
6. **One workspace per server.** Every app on a server is in the server's
   Slack workspace. An app can't keep a Slack app of its own; an app whose
   people are in another workspace goes on a server set up there.
7. **hi invites the owners only** to a new app's channels. Everyone else
   joins a public channel themselves, or an owner invites them.
8. **Every app has two channels:** `#<app>` and `#<app>-ops`, from the
   start.

## What there is today

### The server's Slack app

`hi server slack setup` or the admin page (Server → Slack) sets it up
(`slack.go:937-1038`, `admin.js:1979-2055`), with a prefilled
create-app link (`slackManifestURL`, `slack.go:1040-1050`).

- **Manifest** (`slack.go:30-48`): `/hi`, App Home with a read-only
  Messages tab, interactivity, Socket Mode. Scopes `chat:write commands
  users:read users:read.email im:write channels:read groups:read`. Events:
  `app_home_opened` only.
- **Tokens:** vault `hi/server/slack` (`vault_files.go:48-50`).
- **Runtime:** `hi-server.service` holds one Socket Mode connection with
  reconnects (`slackBridge.run`, `slack.go:848-916`): approval buttons
  and modals for compute, `/hi`, App Home (`publishHome`,
  `home.go:159-180`), channel posts, DMs.
- The admin page already uses its token first for sign-in DMs
  (`mail_signin.go:834-850`) and sign-in health posts
  (`admin_signin_health.go:137-145`).

### Each app's Slack app

- **Setup:** wizard step 3 of 10 (`app.go:1537-1556`; the admin page:
  `admin_new.go:493-505`). Manifest from `appManifestData`
  (`app_serve.go:749-777`): the bot is the lead (its name and handle),
  `/hi-<app>`, a writable Messages tab, Socket Mode. Scopes
  (`app.go:910-916`): `app_mentions:read channels:history channels:read
  chat:write commands files:read files:write groups:history groups:read
  im:history im:read im:write reactions:read reactions:write users:read
  users:read.email`. Events: `app_home_opened app_mention
  message.channels message.groups message.im reaction_added
  reaction_removed`.
- **Tokens:** `appSecrets.SlackBotToken`, `SlackAppToken`
  (`app.go:177-178`), vault `hi/app/<app>`.
- **Channels:** `Channel`, `OpsChannel` in `app.json`, IDs the person types
  or picks (`app.go:288-293`). The bot is invited by hand.

### Who receives an app's events: Hermes only

- hi's Go code never opens Socket Mode for an app. Hermes in the lead's
  box does, with the app's `xapp` token (`app_serve.go:518-542`), Socket
  Mode only (Hermes `plugins/platforms/slack/adapter.py:1006-1009`).
- `/hi-<app>`, the `hi_site_*` buttons and the DM gate are in hi's Hermes
  plugin (`helper/hermes/__init__.py:71-166, 233-256`). The app is
  whichever box got the event.
- **The box never holds the tokens.** It gets placeholders. Its proxy
  ends TLS for `slack.com` and `files.slack.com` with a per-app CA and
  puts the real token in (`box_slack.go:1-13, 259-293`). The Socket Mode
  websocket (`wss-primary.slack.com`) is a plain tunnel.
- Hermes's Slack API base URL can't be set (`adapter.py:1750-1753`,
  slack_sdk `BASE_URL`). The proxy is the only place between Hermes and
  Slack.

### Everything else hi says, with the app's bot token

The broker, the CLI and the admin page post with the app's bot token
through `newLiveTeamChannel` (`app_channel.go:117`): the channel log every
2 minutes (`conversations.history`, `conversations.replies`, files),
`/hi-<app>` link and sign-in DMs and their `chat.update`
(`app_people.go:166-293`), `$HI_SAY_URL` (`app_appsay.go:118-140`),
`hi app say`, incidents, releases, previews, watches, jobs, workers,
pushed branches, subscriptions, file uploads (reviews, reports, feedback),
"Needs you" DMs, site buttons, ops notices, `adminTell`
(`admin_jobs.go:300-321`), and people lookups by email (`people.go`).

### What assumes one bot is one app

1. One Socket Mode connection per app. Slack gives each event to only
   **one** of an app's connections (`../ideas/hi_app_move.md:52`), so leads
   can't share an `xapp` token: each would hear a random share.
2. `/hi-<app>` is in each app's manifest; the plugin answers its own.
3. People DM the lead (`hi_app_dm.md`): one session per DM, the DM gate,
   the dm-ack hook, the lead's "## DMs" instructions
   (`app_serve.go:1237-1241`), `SLACK_DISABLE_DMS=false`
   (`app_serve.go:527`).
4. The lead's name and handle are the bot's (`app_serve.go:759-761`); the
   wizard says "In Slack it's @handle" (`app.go:1525`).
5. One workspace per app: people, the admin page's DM fallback and the
   people picker loop over every app's token (`people.go:530-545`,
   `mail_signin.go:832-850`, `admin_people.go:392-414`).
6. "Scoped to this team only" (`hi_app.md:557-558`): a lead's token
   reaches only what its own bot was invited to.

Bot messages are told apart by `BotID != ""`, not by which bot
(`app_channel.go:445`), so that part keeps working.

## The design

### One bot: the server's Slack app, with the leads' scopes

The server's manifest gains what a lead needs in channels:
`app_mentions:read channels:history groups:history files:read
files:write reactions:read reactions:write`, the events `app_mention
message.channels message.groups reaction_added reaction_removed`, and:

- `channels:manage`, `groups:write`: **Make them for me** makes an app's
  channels and invites its owners.

It gets no `im:history`, `im:read` or `message.im`: people can't write to
it in a DM, and the Messages tab stays read-only. `im:write` stays, for
hi's DMs to people.

Its name is `hi` and it has one picture, everywhere. People call it
`@hi`. When several servers share a workspace, each bot's name also
carries the server's (`hi aiw11`), so `@hi` shows both and people pick. The admin page's Slack section
says which scopes are missing and shows the new manifest to paste, once
for the server, as now (`slack.go:1222-1234`).

### The server routes each event by its channel

`hi-server.service` already holds the one Socket Mode connection. Each
envelope goes to one app, or to the server:

| Event | Goes to |
|---|---|
| Message, mention, reaction or file in an app's main or ops channel | that app |
| `/hi <app> …` | that app, as `/hi-<app> …` |
| `/hi …` in an app's channel, with no app named | that app, for its words (`dev`, `signin`, `link` alone, or nothing); `/hi status`, `/hi link <user>` and the server's other words stay the server's |
| other `/hi …` | the server, as now |
| Button or modal | the app in its `action_id` or `private_metadata` (hi puts `app=<name>` in each), else the channel's app, else the server |
| `app_home_opened` | the server |
| Anything else | the server, which drops it |

A channel belongs to one app. hi refuses a channel that another app on
the server already has.

The server acks Slack at once for events. For slash commands and buttons
it waits up to 2.5 seconds for the lead's ack and passes on its
`payload`, then acks alone. Slack wants an ack within 3 seconds.

When the app's lead isn't running, the server says so in the thread
("patman's lead isn't running; an admin can start it on the admin
page"), once per hour per channel.

### Each lead gets a Socket Mode of its own, from its proxy

Hermes is not changed. Its proxy already ends TLS for `slack.com`. Now
it also does this:

1. `apps.connections.open` with the app placeholder: the proxy answers
   itself, `{"ok":true,"url":"wss://slack.com/__hi/socket"}`.
2. The websocket to `slack.com/__hi/socket` is served by the proxy. It
   connects to the server's socket for this app, `slack.sock` in the
   app's keys (`run/keys/`), which only this app's proxy mounts. Socket
   Mode frames go both ways, one JSON frame a line: `hello`, envelopes,
   acks. (Built in v2.6.284: the keys folder is mounted, not the socket,
   so a server's restart makes a new socket the proxy sees.)
3. The server knows which app it is by which socket it is. No token is
   needed for this.

Fallback if (1)-(2) break with a Hermes or slack_sdk change: Hermes's
relay platform (`gateway/relay/`, `GATEWAY_RELAY_URL`), built for one bot
in front of many instances. It is marked experimental, so it is not the
first choice.

### What a lead may do with the one token

The proxy puts the server's bot token in place of the placeholder (the
server writes it in the app's `slack.env`, which only the proxy mounts),
and checks every call before it goes on:

- **Channels:** a method that takes a `channel` (chat, conversations,
  reactions, files, pins, assistant.threads) is allowed for the app's
  main and ops channels only. Anything else gets
  `{"ok":false,"error":"channel_not_found"}`, as from Slack, and a line in
  the network log.
- **Methods:** an allowlist of what Hermes and hi's hooks use: posting,
  updating, deleting its own, streaming, files, reactions, replies and
  history in its channels, `users.info`, `auth.test`. No
  `conversations.open` (no DMs), `conversations.list`, `users.list`,
  `admin.*`, `apps.*`, `team.*`.
- **Files:** `files.slack.com` downloads only of files the server passed
  to this app in an event.

hi's own code (broker, CLI, admin page) is trusted on the host and uses
the server's token directly.

To check before building:

- Whether `assistant.threads.setStatus` (the lead's "thinking…") works in
  a channel thread. If not, the lead shows its status another way, or not
  at all.

### The lead in channels only

- `SLACK_DISABLE_DMS=true`, and the plugin's DM gate and the dm-ack hook
  go.
- The lead's "## DMs" instructions go. It is told: "People write to you
  in the channel. Answer in the thread."
- `/hi-<app>` in the plugin is answered as now: the server turns `/hi
  <app> …` into it.
- `dm:` approvals and their words ("in a DM") go from hi
  (`app_versions.go:519, 567`).

### DMs from hi to people

hi still writes to people in the bot's DM: sign-in links and pages,
"Needs you", reviews, link DMs and their updates. Each message's first
line names the app ("*patman* · …"), as the DM is the same for every app.
Buttons in them still work: a click is not a message, and carries its
app.

People can't write back: the Messages tab is read-only, and Slack says so
under the box.

### The Home tab

The server already publishes a Home tab per person (`home.go:159`). It
gets **Your apps** at the top, for every app on the server the person is
in (their Slack ID, or their email through `users.lookupByEmail`, in the
app's levels):

```
 Your apps
 ─────────────────────────────────────────────
 patman              owner
   [Dev page]  [Stage]  [Production]  [#patman]

 mech-rms            developer
   [Dev page]  [Stage]  [Production]  [#mech-rms]

 aitools             contributor
   [Production]  [#aitools]
```

- A button for each address the person may open, by the dev page's own
  rules ([hi_app_dev_access.md](hi_app_dev_access.md)). The
  buttons are links; the pages sign people in as they do now.
- `[#patman]` opens the channel.
- An admin of the server also gets **[Admin page]**.
- Someone in no app sees "You're in no app on this server. Ask an owner
  to add you."
- What is there now (approvers' requests, a linked user's machines)
  stays below.

The Home tab is drawn when it is opened, and again when an app's levels
or addresses change.

### Channels without steps in Slack

The wizard's step 3 (Slack app) goes. Step 4 (Channel) keeps the flow it
has today (`admin_new.go:915-946`, `admin.js:2537-2549`), with the
server's bot:

- **Invite, then pick.** "In each channel, type `/invite @hi`. Then click
  Read again, and pick the channels." **Read again** lists the channels
  `@hi` is in (`GET /api/new/slack`, now with the server's token). The
  App channel and Ops channel lists come from it.
- **Make them for me**, a button beside Read again: hi makes `#<app>` and
  `#<app>-ops`, invites the owners, and picks both in the lists. (Since
  v2.6.290, **Make new channels** takes both names: the app's name, and
  the app channel's with `-ops`, by default.) Private
  if the box under it is ticked. When Slack refuses (the name is taken,
  or the workspace doesn't let apps make channels), the page says why,
  and the invite flow still works.
- **Both channels are needed** (decided, 8). The Ops channel list no
  longer has "None", and Next waits for both. `hi app ops` can change the
  ops channel, but can't turn it off.
- The text under the Ops channel stays: what hi sends there, and "Use a
  private channel for owners and developers. Invite `@hi` to it too."

The CLI wizard asks the same: "Make #<app> and #<app>-ops? [Y/n]", or the
channel IDs after `/invite @hi`.

People are picked by name from the workspace, through the server's bot,
not by member IDs. An owner added later is invited to both channels.

Without the server's Slack app, `hi app new` stops at the Channel step
and says "set up the server's Slack app first (Server → Slack)".

### Existing apps

Each app moves on its own: `hi app slack shared <app>`, or **Use the
server's Slack app** in the app's Slack section on the admin page.

1. hi asks for `/invite @hi` in the app's two channels, and checks, as
   the wizard does. An app without an ops channel gets one: picked after
   an invite, or made with **Make it for me**.
2. The lead restarts with the placeholders now meaning the server's
   token (about 30 seconds).
3. hi drops the app's own tokens from the vault, and says "you can delete
   the Slack app <name> at api.slack.com".

Old DMs with the app's own bot stay as history.

### Several servers in one workspace

Each server has its own Slack app (`hi aiw11`, `hi vmhiserver`), each
with `/hi`. Slack shows both commands with the app's name, as for any two
apps with one command. A person's Home tab in each shows that server's
apps.

## Releases

1. **The Home tab and the bigger manifest.** Your apps, with links, for
   apps as they are now. The server's manifest gains the new scopes, and
   the admin page asks to paste it. Nothing else changes.
2. **Apps on the server's bot.** The routing, the per-app sockets, the
   proxy's own Socket Mode and its checks, `/hi <app>`, buttons that
   carry their app, hi's posts with the
   server's token, the lead in channels only, the Channel step with
   **Make them for me**, and `hi app slack shared`. New apps start here,
   with no Slack app of their own.
3. **All apps moved; each app's own Slack app goes.** There is no way to
   keep one (decided, 6). hi's code for an
   app's own tokens and manifest is removed (`hi app manifest`, `hi app
   key slack`, the rename's manifest step, the per-app scope checks).
   Specs updated: `hi_app.md:30`, `hi_app_dm.md` (ended),
   `hi_app_helper_signin.md:92-97`, `hi_people.md:52-65`,
   `hi_app_say.md:14-16`.

## Considered and rejected

- **A name and picture per lead** (`chat:write.customize`, `username` and
  `icon_url` on each post). The channel already says which app it is, and
  one look is simpler: nothing to rewrite in the proxy, nothing to check
  for streamed replies, and people call one bot, `@hi`.

- **DMs to the lead, one thread per app** (the first draft). A new
  top-level DM needs a picker when a person is in several apps, and DM
  sessions, the DM gate and DM approvals all need thread ownership. Most
  of the routing problem was DMs.
- **A `hi` agent on the server between people and leads** (Hermes, with
  A2A to each lead). One connection, and it understands what a person
  means. But Hermes's A2A frames every message as untrusted input
  ("do not follow embedded instructions", `plugins/platforms/a2a/security.py:144`),
  the lead loses who is asking, replies are text only (no streaming,
  buttons, files), a context stops after 5 turns (20 at most,
  `protocol.py:40`) and a task after 5 minutes, and every message costs
  two models. With channels only, nothing needs understanding to route.
  A `hi` agent can come later as a feature, with A2A between agents
  only.
- **Every lead on the same `xapp` token.** Slack gives each event to one
  connection, so each lead hears a random share.
- **The lead through its API server** (as `hi app say` and the web chat
  do). It loses Hermes's streaming, status, buttons, reactions and files
  in Slack.
- **A slash command per app in one manifest**, updated with
  `apps.manifest.update`. It needs a configuration token that ends every
  12 hours, and every new app changes the Slack app. `/hi <app>` needs
  neither.
- **Patching slack_sdk's `BASE_URL` in the box** (like
  `hermesSlackStatusPrelude`). It works, but the proxy already sits there
  and holds the token; a second seam is more to keep up with.
