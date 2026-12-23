---
title: The admin page
description: "The admin page is the hi server's, on the machine that runs it: one web page for the people who run the machine, with every app on it, the server, restarts, snapshots, approvals, what runs and what it costs, jobs, logs, incidents, and hi's updates, without the command line."
---

Every machine with apps runs its own [hi server](/guide/compute/managed/),
and a machine can run a server with no apps. Each app has a [dev
page](/guide/app/dev/) for its people. Whoever runs the machine has the
server's **admin page**: one web page with the server, every app on the
machine, and what used to need SSH and a command.

```sh
hi server init --owner <Slack member ID> --email <address>
```

makes the server and starts it with its admin page, keeps both up, also
after a reboot, and prints your link. The server's owner is the page's
first admin ([below](#on-the-servers-machine)). `hi server status` says
whether the page runs, its address, and its admins.

## What it has

The dev page's design: the same look and bar, with a theme picked from
the bar, and a panel on each side of the middle. Each panel can be dragged wider, hidden, and
remembered. On a phone they lie over the middle, one at a time.

**Who's here:** the bar's right end has a pill for each admin on the
page, and an app's dev page one for each owner and developer on it:
yours first, ringed, each person in a colour of their own while they're
there, with how many windows they have open when it's more than one.
A pill greys after three minutes without a key, a click, or a scroll in
any of that person's windows, and goes when their last window closes or
its connection is cut (within about 45 seconds).

- **Home:** the machine's health: how busy its CPU is, its load, its
  memory, swap, and each disk, filling up green, then yellow, then red.
  Then the server's card, and every
  app as a card, with its state, production's version, its
  open incidents, its addresses, and what it uses: its share of the CPU
  and the memory of its lead and its boxes together, and its folder on
  disk (measured every ten minutes). The page measures while it's open.
  Under it, a card of the machine's **Agents**: Claude Code, Codex,
  Hermes, and Hindsight (the apps' memory) as installed here, with the newer version beside each one that
  is behind (checked each hour). The apps' boxes run the agents of the
  machine, and nothing updates them by itself. **Update agents** updates
  them as a job (`hi agent update`); when it ends, the page asks to
  restart the apps, and the dev boxes too, so they run the new versions
  (`hi agent restart --dev`). A running box keeps the version it started
  with until then.
- **Home** (left): the server and the apps, each with its state and what
  it's for; the apps that are down or frozen, and the server's requests
  waiting, counted on the icon. Pick one to open it in the middle.
- **An app's Overview**, in cards: **Where it is** (its addresses and dev
  page), **What to do**, **Sign-ins**, **What it is** (its members, owners, snapshots,
  and heartbeat), its latest **Releases**, and its **Boxes**: each container
  it has on the machine (the lead, production, Stage, the dev box, the
  memory, the proxies, the NetBird peer), running or not, with what it's
  for, how long it has run, its CPU and its memory against its limit,
  its image, and production's and Stage's version and command.
  **Terminal** beside a box opens a shell in it. **Restart** (or **Start**),
  **Stop**, **Rebuild**, **Snapshot now**, **Freeze…**, **Pause…**,
  **Move…**, and **Tell the lead**. Each runs the command it stands for:
  `hi app up`, `hi app down`, `hi app rebuild`, `hi app snapshot`,
  `hi app freeze`, `hi app pause`, `hi app move`, `hi app say`.
  **Move…** picks another machine, shows what it has and lacks for the
  app, and moves it as a job; the app then stays on Home as moved, with
  where it went.
- **Sign-ins:** the subscriptions the app's agents run on, Claude's,
  ChatGPT's, and agy's: whose (its own, a shared key, or the machine's),
  the plan, whether it works, how much of its weekly limit is left and
  when it resets, and who signs it in again when it stopped. The app's
  service checks each without spending it, hourly (ChatGPT's every 15
  minutes), and learns the rest from the agents' own calls. An app whose
  sign-in stopped, reached its limit, or has under 10% of its weekly
  limit left gets **!** on Home: red when it stopped, amber when low. The
  server's Slack channel hears it too, once per sign-in, naming the apps
  that share it, and again when one that stopped works again.
- **Open ▾:** production, Stage, and the app's **dev page**, opened as
  you are in the app: an owner or developer with a link of their own; and
  its docs. An admin with no level there gets **Make me an owner** instead,
  which the app's ops channel hears, like any new owner. The admin page never
  gets round the dev page's own access.
- **Machine** (left): hi's version and **Update**, with a dot on the
  icon when a new hi is out; the admin page's address and what to ask
  your IT team for; what the apps need on the machine, with **Install**;
  **3D models**: SolidCraft on or off for every app
  ([3D models](/guide/app/3d/));
  **Other machines**: the machines this one moves apps to, this
  machine's key, and the machines it takes apps from.
- **Activity** (left): what admins did here, with who and when, and on
  the server's machine the server's audit.

The left panel is the same on every machine: Home, People, Keys,
Network, Machine, Activity. The right panel is about what's open: an
app's Jobs, Logs, Incidents, and Advisories with an app; the server's
Requests, Running, Spend, Logs, and Incidents with the server; on Home,
every app's, or the server's on a machine with no apps.

- **Jobs** (right): the open app's long actions, running and done, with
  their output; on Home, every job, the machine's too, such as an update.
  A blue dot while one runs, a red one when one failed.
- **Logs** (right): the open app's lead and service, as `hi app logs`
  shows them; on Home, the admin page's own, or the server's on its
  machine. Its dot pulses when new lines come in behind another view, red
  when one says something failed.
- **Incidents** (right): the open app's, the open ones first; on Home,
  every app's, and the server's.

Every change is in Activity, with the admin's name. The app's ops channel
hears only of an action that failed, and of a new owner.

## New apps

**+ New app** (on Home, in the middle and on the left) makes one without
a terminal: hi app new's seven steps as pages, with **Back** and **Next**. Each answer
is checked by the machine as it's given, the same checks as the
terminal's, and kept, so a reload or a closed laptop loses nothing: the
new apps under way are listed to carry on with, or discard.

Before the steps, the page checks what every app needs on the machine:
Podman, Hermes, herdr (the dev box, and with it the app's NetBird peer),
restic (the snapshots), and **Start at boot** (lingering). At Create it
checks what the answers add: Claude Code, Codex, gh, or glab. Whatever
is missing has **Install**, and **Install all** installs the lot as one
job. What needs root takes the sudo password of the account that runs
hi, typed on the page: it goes to `sudo` for that job alone, and is
never written to disk or a log. Start and Create wait until nothing is
missing. The machine's view has the same list.

1. **Channel:** the app's bot is the server's Slack app, `@hi`. **Make
   the channel** makes the app's channel, or pick one `@hi` is in
   (`/invite @hi` there first). The ops channel is the server's.
2. **People:** the owners, picked by name from the workspace's people.
3. **Agents:** each role's agent, model, who pays, and effort. The model
   box searches the models the agent can run as you type: OpenRouter's,
   the ChatGPT plan's, or Claude's; a model not on the list is refused.
   A ChatGPT
   sign-in of the app's own shows its code and link on the page, and the
   page sees when it's done; a Claude token is pasted, picked from the
   vault's shared keys, or the machine's sign-in used. Each role's
   fallback on OpenRouter is checked.
4. **Models:** the app's own OpenRouter key, the machine's, or a shared
   key from the vault. **New shared key**, beside a shared key's list,
   makes one in place.
5. **Code:** a new web app, an empty repository, a template, or someone's
   project to adopt (GitHub, a URL, or a folder here), with **Check it**
   first: what GitHub says of it, or what the folder holds. Kept on
   GitHub or GitLab too, if you like.
6. **Network:** the NetBird setup key, or later, and how the addresses
   are named.
7. **Heartbeats:** the app's, and the machine's if it has none.

**Create** makes it as `hi app new --from` would with the same answers,
then starts it, as a job: Jobs follows it, and the app opens when it's
up. A token is sent to the machine once, never shown again, and kept for
the job in a file only it reads, which it deletes. If creating it fails,
the answers stay: fix the step and **Create** again. The field
**Answers from a file**, beside the app's name, starts from answers someone
wrote before, as `--from` takes them.

**Bring an app back** lists the app folders beside the apps' folders that
aren't apps here (one removed with its folder kept, or moved, or copied
from another machine), or takes a folder's path, and starts it:
`hi app up <folder>`.

## Each app's settings

An app open in the middle has its sections in the bar, after Overview.
Each change runs the `hi app` command it stands for, under your name, and
Activity keeps it. The app's ops channel hears only of an action that
failed, and of a new owner. A secret is sent once and never shown again: the page says
only whether one is set, and whose.

- **People:** the owners, developers, and contributors, each one's
  level as a list to change, and their SSH keys for the dev box; **Add**
  someone by their email, or their Slack member ID. `hi app owners`,
  `hi app access`.
- **Agents:** each role's model, who pays for it, its fallback on
  OpenRouter, and its effort (the app restarts); the app's own OpenRouter
  key or the machine's; its ChatGPT sign-in (the code to type shows in
  Jobs) and its Claude token, or the machine's; what Stage's model calls
  may cost a day; the boxes' memory; whether the developers pick the dev
  page chat's model and effort (off, the picker isn't there), and which
  models and efforts that picker shows for each agent, or the server's
  list. `hi app
  member`, `key`, `signin`, `limit`, `models`.
- **Slack:** the bot (`@hi`, the server's Slack app); **App Dev**, the
  app's channel, with **Change App Dev…**; **App Ops**, for its incidents
  and warnings, with **Set App Ops…** (pick a channel, or **Make the
  channel**) and **Use the server's ops channel**; and **Rename…**. An
  app that still has a Slack app of its own has **Use the server's Slack
  app** here. `hi app slack channel`, `ops`, `slack shared`, `rename`.
- **Settings:** the settings the app's boxes get, by name only, to add,
  give a new value, or remove, for Stage and production, production's
  own, Stage's own, or the dev box's, and **+ From a shared key** for
  one that takes a [shared key](/guide/reference/vault/#shared-keys)
  given to the app; the helper on Stage and production;
  the watcher's automatic freeze; **Security patches** (on their own, ask
  first, or off); the heartbeat; GitHub or GitLab, and an
  adopted project's upstream; and **Remove…**. `hi app env`, `helper`,
  `watch`, `heartbeat`, `github`, `gitlab`, `upstream`, `rm`.

- **Network:** its NetBird peer, and **Join** with a setup key (kept in
  a file the command reads once and deletes); how its addresses are named,
  and **Change addresses** (the app restarts); its name on the machine's domain;
  the addresses let in; the sign-in on top, with a provider, email
  domains, and groups; hi's check of the sites the dev box asks for,
  with **Turn off** or **Turn on again** after a pause; and what to ask
  your IT team for it, to copy. `hi app dev … netbird`, `addresses`,
  `domain`, `allow-ip`, `sso`, `hi app dev … sites check`.
- **Data:** its snapshots, each with **Restore…**, and **Snapshot now**;
  its releases, with **Roll back…** and each one's bill of materials;
  Stage's data: a new fork, starting empty at every release, or **Copy
  stage data to production…**; its backups, how many are kept, and copying
  them offsite: the server's bucket, another bucket of its own (its address,
  region, and keys), or none; its jobs. A restore, a rollback, and a
  copy to production each need the app's name typed, and say what they do
  first. `hi app snapshots`, `restore`, `rollback`, `data`, `backups`,
  `jobs`, `bom`.
- **Spend:** what the app's model calls cost through hi: the last 12
  months, a bar a month, or one month by day; by who and by model; and the
  calls a Claude or ChatGPT plan paid, in tokens; its monthly and daily
  budget, with **Set budget**. `hi app budget`.
- **Terminal:** a shell in one of the app's boxes that run (the lead's,
  production's, Stage's, the dev box, the memory's), as the box's own
  user, for the machine's owner only. Each one is in Activity, and
  closes after 30 minutes without a key. Not
  on the machine itself: the boxes hold none of the app's keys.
  The machine's owner is the server's: `hi server owner` says who, or
  hands it on.

On the left, **Network** has the apps' domain, the sign-in providers
(**Add one**), each app's peer and addresses, the dev boxes' sites (the
ones for every app, the organisation's domains **On** or **Off**, and
sites several apps allowed, to allow for all), the server's public
address for cloud runs on its machine, and **What to ask your IT team**:
every policy and record the admin page and the apps need, as text to
send. On the right, **Advisories** has the open app's, or every app's,
worst first: exploited, then to act on, then for the weekly report,
then ignored; **Ignore…** asks why, and the app's people see it.
**Check now** matches production's packages against the advisories now,
not at the day's check.

On the left, **People** has everyone with a level in any app, one row a
person, by email, as a list or a grid with a column per app. Each row
shows the person's time on the dev pages: the time a dev page was open,
shown, and in use (a key, a click, or a scroll in the last 3 minutes),
added up over the apps. A person opens in the middle: their level in
each app; their Slack accounts; their SSH key, for every
dev box where they build; **Email a sign-in link**; and **Remove from
everything…**, with their email typed. **+ Add** adds someone by email,
with a level in each app, and the organisation's email domains are set
below the list. **Server** in the dropdown (above the apps) has the
server's owner and admins instead, with **New link**, **By Slack**, and
for the owner **+** and **Remove** (`hi server admins`); on a machine
without a server it says **Admins**, the machine's own. The same as `hi people` (see
[People and signing in by email](/guide/app/people/)). The server's users are the
server's (its **Users**), not here. **Keys** has whether the server's
vault is open, the machine's keys and sign-ins (Hermes' OpenRouter key,
Claude Code's, and Codex's), which apps use their own or a shared one
(agy too), with a dot for whether each works, and
**Email**: the SMTP account the machine sends sign-in links and
invitations through, with **Send a test** (`hi server mail`); the
server's are in its **Keys**.

On an app's dev page, the notes that send people to an admin of the
machine (owners, the app's keys, restoring a snapshot) link to the admin
page, at the app's section, for someone who is one of its admins.

In an app's Overview, **Rename…** and **Remove…** each need the app's
name typed. Remove keeps the app's folder unless you say otherwise, so
it can come back.

## On the server's machine

The admin page has the server as a card on Home, and first in Home on
the left. A machine with only the server, such as a small VM, has the
server and no apps.

- **Home:** the server's card: requests waiting, what runs and at what rate,
  today's spend and the month's against its budgets, and its open
  incidents. It opens the server, as an app's card opens the app.
- **The server opened** has its sections on the bar, as an app's:
  - **Overview:** the same numbers, the server, and **Restart**, and
    what each app's models cost this month.
  - **Vault:** [the server's vault](/guide/reference/vault/#on-the-admin-page):
    open or locked, the ways it opens, each secret's versions, shared
    keys, and team stores.
  - **Backups:** one S3 bucket for every app's snapshots
    (`hi server backups`): **Set the bucket…** (its address, region,
    this server's folder in it, and its keys), the plan (when, how many
    to keep, whether new apps are copied, and an upload limit), each app
    and **This server** (its vault, admins, and settings) with where it
    copies, its last snapshot, copy, weekly check, and restore test, with
    **Back up** and **Test** (restore the newest copy to a folder of its
    own, read it back, and remove it; nothing else changes);
    for the apps picked, **Copy to the bucket** and **Do not copy**; and
    **Recent runs**: each step of each backup, how long it took, and how
    much was new.
  - **Users:** the server's users, by their hi user name, their groups and
    devices; **Add**, and **Remove** with their name typed.
  - **Admins:** the owner, and **Change owner…** for the owner; the admins,
    whom the owner adds and removes. Each approves, in Slack and here.
  - **Budgets and approval:** the policy: each group's limits, hardware,
    approvals without a person, and budgets, with this month's spend,
    as a form, checked by the server before it's saved (**Check and
    save**), or **As text**.
  - **Keys:** the provider keys (RunPod, Shadeform) and the server's
    OpenRouter key for `hi q`, each checked before it's kept, and shown
    only as set or not; and **NetBird for apps**, the setup key new apps
    join with (`hi server netbird set`).
  - **Slack:** the server's Slack app, where approvals, warnings, and
    reports go. Its owner sets it up here, as `hi server slack setup`
    does on the machine: **Create the Slack app** opens Slack with the
    manifest filled in; the app and bot tokens; **Check the tokens**
    reads the channels the app is in; pick the ops channel (approvals,
    warnings, and the incidents of apps with no App Ops channel), and
    **Connect** posts there to say so. Set up, **Change tokens…** takes
    new tokens, keeping the ones left empty, and restarts the server;
    **Change the ops channel…** picks another channel. An app from an older manifest
    shows which scopes it lacks, with the manifest to paste in Slack.
  - **Firecrawl:** the key the apps read web pages with, the credits
    left, the warnings, each app's defaults, Firecrawl Local, and each
    app on or off (`hi server firecrawl`; [Read web
    pages](/guide/app/web/)).
  - **Developer cost:** what an hour of the people who build the apps
    costs, how hi counts their time on the dev pages, and each app's
    hours and cost (`hi server devcost`).
  - **Models:** which models and efforts the dev page chat shows, the
    models hi uses itself (the apps' memory, pages, media), **Endpoints**
    (your organisation's own model servers, `hi server endpoint`), and
    the models served on the team's machines.
  - **Templates**, **Data** (Hugging Face), and **Wall screens**.
- **Requests** (right, with the server open): devices that want to join and
  compute waiting for an approval, each with **Approve** (and the group,
  for someone new) and **Deny…** with a reason. It is the same as `hi server
  approve`, under the admin's own name, and nobody approves their own.
  **Approve, and auto-approve similar…** also widens the group's
  auto-approval, so the like of the request starts without a person.
- **Running** (right): everything running, for every user, with its cost
  so far, when it stops, and **Stop**; and **Stop all** of someone's,
  with their name typed.
- **Spend** (right): per user and group, compute and models, over a week
  or a month.
- **Incidents** (right): what the server's check warns of: an
  instance on the server's accounts that no request started, and a failed
  start's machine it hasn't deleted yet, while they last.
- **Logs** (right): the server's. On a machine with only the server,
  Home has the server's views on the right.
- **Activity** has the server's audit.

**Its admins:** the page's admins are the server's owner and admins, as
`hi server admins` lists them, one list. They run the machine and its
apps, and approve; the owner is the machine's owner too, the one who opens
a terminal in an app's boxes. A new link comes by DM from the server's
Slack app, or an app's bot. `hi server init` on a machine with apps:

- refuses while the machine is joined to another server as a device:
  `hi server leave` first, since every machine with apps runs its own;
- joins the machine to the new server, under the owner's hi user name, so
  its apps' compute goes through it;
- makes the page's admins with a Slack member ID admins of the server,
  and names any without one, to add with `hi server admins add`;
- starts the admin page, if it doesn't run yet. The server and the apps
  run as the same account, and `hi update` restarts them together.

**Wall screens:** in the server's Wall screens, **+** makes a link for a
screen. Opened in a browser, full screen, it shows Running and Requests,
with initials for names and no reasons unless the link says otherwise. It
can't approve, stop, or open anything, and it works until an admin ends
it. It replaces `hi server live --wall` and the screens that showed it over
SSH: a screen needs only a browser on NetBird.

**The server is a user service** here, `hi-server.service`, so the page
restarts it, and `hi update` does without `sudo`. hi no longer moves a
server that a hi from before 2.6.203 set up: see
[A server from before hi 2.6.203](/guide/compute/managed/#a-server-from-before-hi-26203).

## Signing in

Your link signs you in for 14 days, and the sign-in keeps going while
you use it. It works on more than one device. Keep it to yourself:
whoever opens it can do what you can on the machine.

- **More admins:** in the server's Admins, the owner adds one. Their link
  is shown once to copy, or sent by Slack DM. On the machine: `hi server
  admins add <Slack member ID> --name <user>`.
- **Signing in again** (a link that ended, or a new address of the
  page): the sign-in page takes your email, as an app's dev page does,
  and sends a link and six digits to type on the page, which work once
  for 15 minutes. **Send it to my Slack** sends them by DM from the
  server's Slack app or an app's bot, to the account with your email in
  that workspace (its Slack app needs `users:read.email`; without it, to
  the member ID you were added with). **Email me a link** sends them by
  email, when the machine sends email (Keys, **Email**). The page says
  the same whether or not the email is an admin's. Without either, an
  admin makes one on the machine: `hi server link <name>`.
- **Your Slack member ID** also tells each app who you are, so Open ▾
  opens its dev page as you. Add yours in People, **Server**, if you didn't give it
  at the start (in Slack: your profile, ⋮, **Copy member ID**).

## Reaching it

It can do anything the account that runs hi can do, so it is on
NetBird, never public, and asks for a sign-in on top of that. It is on
port 1984, which needs no root:

- **On a NetBird peer of its own,** on a machine with podman:
  `<machine>-admin` (`ws1-admin.corp.example:1984`), the small rootless
  container apps' addresses use. It needs a NetBird setup key once:
  `hi server init --netbird <file>`, or on the page, in Machine. Ask
  your IT team for a NetBird policy from the admins' group to that peer,
  TCP 1984: then only admins reach it. Until the peer has joined, the
  page is on the machine's own NetBird address.
- **On the machine's NetBird address,** on a machine without podman,
  such as a server's VM: `ws1.corp.example:1984`.
- **`<peer>.<domain>`,** on https, when the machine has a domain
  ([`hi net domain`](/guide/workstation/netbird/)) and a peer carries the
  page: its own (`ws1-admin.<domain>`), or the server's
  (`ws1-server.<domain>`). The page has the same name on NetBird and in
  DNS, and machines that share the domain don't want the same name.
  Another name under the domain: `hi server address console.<domain>`, or
  **Admin page address** in the page's Network view; `default` goes back
  to the peer's name. hi keeps the name's record and certificate, and
  takes the old name out of the zone. hi refuses a name that another
  machine or your IT team has in the zone. No app can have the page's
  name, or `admin`. A page that was at `admin.<domain>` before v2.6.282
  stays there.
- **A name your IT team picks:** `hi server address admin.corp.example`,
  for an A record to the peer, or their proxy to its port 80;
  `--https` when their proxy ends TLS.
- **On the machine only:** `hi server init --local`, at
  `http://127.0.0.1:1984/`; from your computer, `ssh -L
  1984:127.0.0.1:1984 <machine>`. Every way, the page is also on the
  machine's 127.0.0.1:1984.

`hi net expose` refuses port 1984. Every port hi uses, and the NetBird
policies for each: [Networking](/guide/reference/network/).

## Safety

- **No secret comes out.** The page shows whether something is set,
  never its value; an app's addresses are shown without their keys.
- **No shell on the machine, no file browser.** The one terminal is in
  an app's boxes, for the machine's owner.
- **What can't be undone asks first**, and says what it does.
- **Only from the page itself:** every change is a POST from the page's
  own address, as JSON; another site's page can't make one.
- **What needs root or the IT team** is never done, but for the tools
  an app needs: those install with the sudo password typed on the page,
  used once and not kept. For the rest, the page says the command, or
  what to ask for.

## How it runs

`hi server __page`, in the user service `hi-admin.service`, beside the
server's `hi-server.service`, as the apps' services are. A long action runs the `hi` command itself in a user unit
of its own (`systemd-run --user`), so it outlives the page: **Update**
restarts the page, the job goes on, and the page comes back on the new
hi by itself. `hi update` on the command line restarts the page too.
Its files are in `~/.local/share/hi/admin/`: `admin.json` (how it's
reached, and the admins), `keys.json` (the links and sign-ins, as
hashes), `activity.jsonl`, and `jobs/`.

The command line keeps working: both change the same files, and the page
reads again every few seconds, so a change made with a command shows.

## Commands

```text
hi server status                 the server; on its machine, whether the page runs, its address, its admins
hi server init --owner <Slack ID> --email <address>
                                 the server and its admin page, kept up; the first time, your link
    [--netbird <setup key file>] the page's NetBird peer's setup key, the first time
    [--local]                    the page on this machine only, 127.0.0.1:1984
hi server link [<admin>]         a new sign-in link, for 14 days; the old one ends
hi server admins [add <Slack ID> --name <user> | remove <user>]
hi server owner [<Slack ID> --email <address>]
                                 the owner of the server and the machine, who opens terminals; or hand it on
hi server address [<host> [--https] | <name>.<domain> | default]
hi server mail …, hi server sites …
```

`hi admin`, its command before hi 2.6.149, is gone: it says where its
commands went, and runs nothing.

Later: a central server that runs the admin page for the machines that
join it as machines, and their apps; hi5.sh as a service, with an admin
page for each customer's apps; help on the page.
