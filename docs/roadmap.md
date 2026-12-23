# Roadmap

Planned work for `hi`, as `[ ]` items. Detailed behavior and acceptance
criteria live in `docs/specs/`. What was released, version by version, is
in [changelog.md](changelog.md).

Cleanup, refactors and bug hunts are not here: they are in
[upkeep/](upkeep/README.md), the journal of the weekly cleanup sprint.

Only work with an accepted specification in `specs/approved/` is listed below.
Drafts in `specs/ideas/` remain outside the roadmap until approved.

## Planned

### Now — Canvas: draw the app as parts, and build them

Spec: [hi_app_dev_canvas.md](specs/approved/hi_app_dev_canvas.md). A third
mode of the dev page, beside Vibe and Pro, marked Experimental: a board
where people and an agent draw the app as parts, and build from it. Vibe
and Pro stay as they are.

- [x] Release 1 (v2.6.484): a board you draw and build from. Parts, lines, notes and
  pencil; one board for the app; Build, with the parts it uses first; the
  marks for what is an idea, being built, on Stage and live; the part's
  chat in the panel; what is not on the board.
- [x] Release 2 (v2.6.485): the agent draws. The Canvas workspace, `hi dev canvas`,
  the `hi-dev-canvas` skill, Draw this app.
- [x] Release 3 (v2.6.486): the app itself on the board. Pages as pictures and live,
  questions on the part, a job's last run.
- [x] Release 4 (v2.6.487): build the whole drawing. Build all with the page closed,
  the agent's marker at the part whose file it edits, the board as it was
  at each release.
- [x] Release 5 (v2.6.488): together. Others' pointers and what they hold,
  live; the board as a list, for phones, the keys and screen readers.
- [x] Release 6 (v2.6.490): pictures and files. Drop or paste one on the
  board, make it a page or another part, and its agent builds with it.
- [x] Release 7 (v2.6.491): links and texts. Paste an address, and the page
  is on the board, live when its site allows it. Paste a text as context.

### Now — 3D models in apps, with SolidCraft

Spec: [hi_3d.md](specs/approved/hi_3d.md). A capability any app can use,
on a machine where an admin turned it on: STEP and other CAD files in the
app's pages.

- [x] Release 1 (v2.6.493): read, show and measure. `hi server solidcraft on`,
  one pinned copy in every app's boxes, the `hi-dev-3d` skill with its
  code, the bill of materials, the guide.
- [x] A large assembly, for its time and memory, and a switch on the admin
  page, beside the command (v2.6.495).
- [x] Release 2 (v2.6.496): make and change parts. Parts in sizes people
  choose, changes to a model, and design by chat, each with checks.
- [x] Chat with an uploaded model (v2.6.498): click on a feature and say
  what to change, with what changed measured, and undo.
- [x] Pictures before and after each change, and any model that reads them
  (v2.6.500).
- [x] Release 3 (v2.6.497): edit by hand. SolidCraft's own editor in the
  app's page, one copy per machine.

### Now — knowledge: an app's Slack channels and documents in one memory

Spec: [hi_knowledge.md](specs/approved/hi_knowledge.md). What an app
learns from its sources, in its memory box's knowledge bank: hi reads
every page, the app uploads documents, answers name the file and page.

- [x] Release 1 (v2.6.443): Knowledge, the name. The dev page's Knowledge view with a
  brain icon, the bank's alias `<app>-knowledge`, `$HI_KNOWLEDGE_URL`
  beside `$HI_SLACK_URL`, `hi dev knowledge` and `hi app knowledge`, the
  `hi-dev-knowledge` skill. No new behaviour.
- [x] Release 2 (v2.6.444): the reader. The Pages model (`qwen/qwen4-35b-a3b`,
  thinking high, on a pinned provider); PDFs, pictures, HTML and text into
  pages, every page through the model; Slack files read by it, the old
  ones read again; "read again" when the reader changes; the `slack` and
  `docs` strategies; `hi dev knowledge read`.
- [x] Release 3 (v2.6.445): documents. Collections and uploads through
  `$HI_KNOWLEDGE_URL`, the estimate, the same file once, delete, files from
  the preview marked, the Cost view's rows.
- [ ] The paid checks put off from before release 3: the memory's cost on
  the 24 test files (less thinking, a cheaper model, no summaries), and
  qwen4 against Flash on 20 slide and drawing pages. They tune the `docs`
  strategy and the Pages model, not the API.
- [x] Release 4 (v2.6.446): Office files, CAD and zips. Slides, Word and
  sheets with their pictures and chart data; STEP and IGES names; zips
  into documents. Sound and video uploads still wait; zips shared in Slack
  aren't unpacked.
- [x] Release 5 (v2.6.447): answers with sources. The word search, recall
  and ask with file, page and link, since and until, the view's "Try it",
  `hi app knowledge search` for the lead, `app_only` collections.
- [ ] Later: Google Drive folders as a source (draft spec, for the
  owner's decisions: [hi_knowledge_drive.md](specs/ideas/hi_knowledge_drive.md));
  models served by hi; shared collections; zips shared in Slack; sound
  and video uploads.

### Now — entrances: the apps on the machine's own address

Spec: [hi_net_entrances.md](specs/approved/hi_net_entrances.md). People on
the office network reach the apps without the VPN; VPN users keep their
path. Settings, not one organisation's setup.

- [x] Release 1: entrances. `hi net entrance add|list|rm`, a listener of
  its own (`hi-entrance.service`) that sends each name to the app's relay
  socket, gates (`signin`, `app` with `--allow`), `--trust-proxy`, the
  check for port 443. `hi app entrances <app> <entrance> on|off`, which
  prints the DNS records to ask for.
- [x] Release 2: DNS views. `hi net dns` with `--domain`, `--provider`,
  and `--by-hand` (`--netbird`, `--check-with`); the order of a change,
  waiting for records kept by hand.
- [ ] Release 3: the admin page's Entrances and DNS views, switches per
  app, **Fix**, and the records to add by hand.

### Next up — build once per release

Spec: [hi_app_build.md](specs/approved/hi_app_build.md). Then programs
an app downloads, still a draft:
[hi_app_downloads.md](specs/ideas/hi_app_downloads.md).

- [ ] Release 1: build and start apart. `make hi-build` (and defaults for
  Bun and npm projects), run once per version in a box with no data and
  no settings, with a package cache of the app's own. Builds kept by
  commit and runtime: production's, the two releases before it, and the
  preview's. Every start copies a kept build and only starts it, with 5
  minutes to answer. A release or rollback builds first, and a failed
  build moves nothing. The `webapp` template, the survey, and the app's
  rules split installing from starting; leads of apps that install at
  every start hear once.
- [ ] Release 2: what the build installed, against the bill; the hosts
  it fetched from; the weekly look against the build; the build log on
  the dev page.
- [ ] Decide the spec's open questions: settings at build time, how many
  releases to keep, the build box's memory.

### Next — one Slack app for the server and all its apps

Spec: [hi_slack_one_app.md](specs/approved/hi_slack_one_app.md).

- [x] Release 1 (v2.6.283): the Home tab's **Your apps** (each app's Dev page,
  Stage, Production and channel, by the person's level; Admin page for
  the server's admins), and the server's bigger manifest, named `hi`.
- [x] Check before release 2: the lead's "thinking…" status
  (`assistant.threads.setStatus`) in a channel thread. It works: payments's
  lead showed "hi is working" on prod1 (2026-11-28).
- [x] Release 2, part 1 (v2.6.284): apps on the server's bot, from the
  machine. Routing by channel, a Socket Mode of its own for each lead
  from its proxy, the proxy's checks, `/hi <app>`, hi's posts with the
  server's token, DMs from hi named for their app, the lead in channels
  only, and `hi app slack shared`.
- [x] Try release 2 on a real app (payments on prod1, 2026-11-28): a new
  server Slack app `hi` from the manifest, payments moved, an `@hi` mention
  answered in its thread, `/hi payments dev` and `/hi dev` DM'd the links,
  `/hi status` stayed the server's.
- [ ] Still to try: a reply in a thread without `@hi`, a file, a site's
  Allow button.
- [x] Release 2, part 2 (v2.6.285): the admin page and the wizard. The
  app's Slack section's **Use the server's Slack app**; a new app on the
  server's Slack app when it can be, with no Slack app step, its Channel
  step with **Make them for me**, both channels needed, the owners
  invited.
- [ ] Release 3: all apps moved; each app's own Slack app goes.

### Next — the pages' design, from Orca

Spec: [hi_pages_design.md](specs/approved/hi_pages_design.md).

- [x] Release 1 (v2.6.230): Orca's look on the admin page
  and the dev page alike. Orca's colours by default (Auto's dark too; a
  picked theme stays picked); the chat's steps as rows of an icon, a
  verb, and what they touched, under a line that folds them; a turning
  ring and a running light while the agent works; the message box's `+`,
  with the model and effort beside Send; working dots that turn, chosen
  rows outlined, quiet meters, tinted warnings; the admin page's cards,
  code, links, weights, and sign-in card as the dev page's.
- [x] Release 2 (v2.6.232): the admin page's Overview and
  the server's in cards, its left list as Orca's sidebar (the state at
  the row's end, what the app is for under it), and "Worked for 2m 14s"
  in the chat's fold.
- [x] Release 1's questions (v2.6.231): Geist served with the pages and
  the helper; the helper on apps in Orca's look; Orca's terminal in
  Ghostty's colours; the theme stays Orca.
- [x] Release 3 (v2.6.233): the docs page on the same tokens and Geist.
- [x] Release 4 (the site): demos of the admin page and the dev page on
  hi5.sh/app/, drawn by their own stylesheets.

### Next — the dev page takes from Orca

Spec: [hi_app_dev_orca.md](specs/approved/hi_app_dev_orca.md).

- [x] Release 1 (v2.6.168, v2.6.169): your own editor. **Editor ↗**
  beside each workspace and in the top bar: VS Code, Cursor, and Zed by
  a link; Orca by what to type; anything else over SSH by its `ssh` line,
  host, port, user, and folder, each with Copy; the SSH config and the
  host key's fingerprint; snapshots leave the editors' servers out.
- [ ] Try each editor on a team's dev box by hand.
- [x] Release 2 (v2.6.170): the agents' state from hi's own hooks
  (Claude Code's hooks, Codex's notify), through the broker; Orca's
  hooks in the box are left alone.
- [ ] Try release 2 on a team's dev box by hand: a turn, a permission in
  auto mode, a question, Esc, and Codex's turn.
- [x] Release 3 (v2.6.172): an inbox of what waits for someone,
  notifications, and a DM when nobody's on the page.
- [x] Release 4 (v2.6.175): the terminal's WebGL drawing, search,
  Unicode 11, links, and iTerm's pictures.
- [x] Release 5 (v2.6.173): notes on a diff's lines, sent to the agent.
- [x] Release 6 (v2.6.176): Codex's sessions in Chat; every session, with Resume.
- [x] Release 7 (v2.6.173): `hi dev note`, the agent's line on its workspace.
- [x] v2.6.234: ⌖ in the Preview points at the page's parts for the chat,
  as pills in the message ([hi_app_helper.md](specs/approved/hi_app_helper.md#in-the-dev-pages-preview)).

### Next — `hi server` again, a server for every app, one admin page

Spec: [hi_server_apps.md](specs/approved/hi_server_apps.md).

- [x] Release 1 (v2.6.147): `hi server` is the name again in help, messages, the
  admin page, and the guide (`site/guide/server/`, the old address
  redirects); `hi server`, `hi connect`, and `hi disconnect` stay, silent;
  `hi serve join` and `hi server llm` say what was meant.
- [x] Release 2 (v2.6.148): every app needs a server. `hi app new`, `hi app up`, the
  broker, and `hi update` stop on a machine with apps and no server. Our
  machines with apps join one before it ships.
- [x] Release 3 (v2.6.149): a server on every machine with apps, and `hi admin`
  goes ([Revised](specs/approved/hi_server_apps.md#revised-a-server-on-every-machine-with-apps)):
  the check asks for a server on this machine; `hi server init` starts
  the admin page; one list of admins; `hi admin`'s commands under `hi
  server`; `hi-admin.service` runs `hi server __page`. Our machine with
  apps gets its own server first.
- [ ] Release 4: managed mode, read only
  ([Managed mode](specs/approved/hi_server_apps.md#managed-mode-a-central-server-controls-machines)):
  `hi server join --machine`, the machine's connection, the central
  page with each managed machine and its apps.
- [ ] Release 5: managed mode, acting: actions down the connection, the
  terminal, New app on a chosen machine.
- [ ] Later: the central server's Vault
  ([hi_server_vault.md](specs/approved/hi_server_vault.md), release 4),
  and moves between managed machines ([hi_app_move.md](specs/ideas/hi_app_move.md)).

### Next — the server's vault

Spec: [hi_server_vault.md](specs/approved/hi_server_vault.md): one
encrypted store on the server for every secret hi keeps, unlocked by
slots (TPM, key file, passphrase, recovery key), with a team's OpenBao or
Vault in its place or beside it.

- [x] Release 0 (v2.6.152): settings off podman's disk, as files in
  memory kept current; no restart on a change unless the app asks.
- [ ] `--for` placeholders for API keys: the hosts named go through a
  proxy that puts the real key in (a release of their own).
- [x] Release 1 (v2.6.153): the built-in store, unlocked by the TPM where
  hi can use it or a key file, and the recovery key, waiting for the
  owner; every secret file moved in, each read back before its file
  goes; every version kept, `forget`, `hi app rm --purge`; the machine's
  heartbeat that tells a locked or stopped server; `hi server vault`,
  `ls`, `history`, `rollback`.
- [x] Release 2 (v2.6.155): the passphrase slot; the data key kept by systemd across
  restarts; the page's Vault section, Unlock, and the locked banner;
  reads through the server's socket. From release 1's list: boxes that
  wait for a locked store, an app's heartbeat while it waits and the
  24-hour notice, snapshot keys sealed to the recovery key beside each
  offsite copy (`hi app restore --from s3:...`), and shared keys.
- [ ] Release 3: a team's OpenBao or Vault: `move`, `connect`, `--from`,
  `--override` and `--skip`, the jwt or AppRole login, file settings from
  it with `--file` and `--base64`.
- [ ] Release 4, later: the key split between several admins, and the
  central server's store in managed mode.

### Next — production on a machine of your own (`hi app target`)

Spec: [hi_app_targets.md](specs/ideas/hi_app_targets.md), a draft: any
Linux machine hi can SSH into runs an app's production, while the lead,
the dev box, the dev page, the keys, and the snapshots stay on the app's
machine.

- [ ] First, review the draft and move it to `specs/approved/`. Its
  [open questions](specs/ideas/hi_app_targets.md#open-questions):
  - [ ] Data that must stay on the target: may a target keep its
    snapshots on its own side, with no mirror at home, so Stage forks and
    rollbacks happen only there?
  - [ ] How fresh the mirror is: daily and before each release, as
    snapshots are now, or more often for a slot on a target?
  - [ ] Model calls while the app's machine is down: is it acceptable
    that the app's AI stops then, or does release 1 need a key of the
    target's own as an option?
  - [ ] Who may move production: an admin only, or also an owner from
    the dev page once a target is set up?
  - [ ] Docker targets: accept rootful Docker with a warning, or refuse
    it and ask for Podman?
  - [ ] And the seven [proposed decisions](specs/ideas/hi_app_targets.md#decisions-proposed):
    home keeps the control, raw SSH first, model keys stay home, a
    public front on the target, only an admin sets a target, one app
    with `https` per target, the dev box stays home.
- [ ] Release 1: production on an SSH target. `hi app target`, the
  runner on the target, the one SSH connection, `https` and
  `behind-proxy` fronts, the mirror at home, releases, rollbacks,
  snapshots, and incidents.
- [ ] Release 2: Stage on a target, forking production's data there.
- [ ] Release 3: recipes for providers (`cloud-init`, then VMs made with
  `aws`, `gcloud`, `az`, `doctl`, `hcloud`), and a front targets share.
- [ ] Later: internal-only addresses on a target, the dev box on a
  target, a target from `hi server machines`.

### Next — `hi serve llm --on local`

Spec: [hi_serve.md](specs/approved/hi_serve.md), which took in hi_model.md:
`hi model` is `hi serve`.

- [x] First, the spec's "Verify before building" on a Strix Halo machine
  that runs no production teams (2026-11-02): all five pass. The model's
  GPU memory isn't charged to the box's cgroup, so recipes give a measured
  need for the check; a box killed for memory stays stopped; and access
  lines name the key, since rootless Podman hides the client's address.
  qwen3.8-flash-next: ready in 29 s, 24 tokens/s.
- [x] Release 1 (v2.6.59): `--on local` with ROCm on the frame every kind
  will use (recipes as JSON files, the served box and its front, Quadlet
  units), with `detect`, `recipes`, `pull`, `models`, `status`, `start`,
  and `rm`.
- [x] Left from release 1, done in v2.6.60: a model in the team's private
  organizations through the org server, and `hi update` offering to
  restart a front that runs an old hi.
- [x] Release 2 (v2.6.60): `--share`, with the key checked at the front.
- [x] Release 3 (v2.6.60): `--org`, a shared model served through `hi server ai`.
- [x] Release 4 (v2.6.61): `--backend vulkan`, `cuda`, and `cpu`, each from
  the recipe's one llama.cpp build. qwen3.8-flash-next has Vulkan (28
  tokens/s) and CPU (13) profiles, tested on a Strix Halo. NVIDIA goes
  through Podman's CDI devices, with the driver checked against the
  image's CUDA before anything is downloaded.
- [x] NVIDIA on a real machine (v2.6.63): qwen3.8-flash-next on a rented RTX
  PRO 6000, 44 tokens/s, now a tested `cuda` profile. The CUDA box's root
  is writable for NVIDIA's CDI hooks, Ubuntu 24.04's Podman 4.9 works, and
  `hi serve rm` lets a name be served again.
- [ ] hi's own model calls on a model that hi serves (asked for on
  2026-12-11). A part of the server's models (memory, pages, media) or an
  app's models proxy may name a model served with `hi serve llm`, on the
  machine or the org's, in place of OpenRouter; its calls cost no money,
  and the Cost view says so. Reading pages needs a recipe with a vision
  part (llama.cpp `--mmproj`): `qwen3.8-flash-next` has none yet;
  `qwen4-35b-a3b`, the page model's proposed default, is the one to try. First a
  section in hi_serve.md; the page reader is in the draft
  [hi_knowledge.md](specs/approved/hi_knowledge.md).
- [ ] Later: web servers, file shares, and databases as recipes
  ([hi_serve_recipes.md](specs/ideas/hi_serve_recipes.md), draft).

### Next — sign-in with a real provider, before v2.7.0 is tagged

v2.7.0 (`hi app sso`) is on main but untagged: its tests use a fake
provider that signs real tokens and checks PKCE, and no real provider
has signed anyone in yet. Spec: [hi_app_sso.md](specs/approved/hi_app_sso.md).

- [ ] Keycloak on a test machine: a realm, a confidential client with both return
  addresses, and one team on a name that stays (`hi app domain <team>
  on`). `hi app sso provider add`, then `on --anyone`: a page load with
  no key goes to Keycloak and back to the page asked for, signed in; a
  fetch with no key still gets 401; the app sees neither cookie.
- [ ] The rules against real tokens: `--group` with a Group Membership
  mapper, and `--domain` with a verified and an unverified email; each
  refusal shows in `hi app sso <team>`.
- [ ] New rules and `off` sign people out with the next request, and the
  link's key works throughout, also for someone Keycloak doesn't know.
- [ ] A team that ran a relay from before v2.7.0 gets a new one on the
  same name with the same key (the relay's stamp), and the links people
  have keep working.
- [ ] The preview signs in on its own, at its own return address.
- [ ] If there's time, one hosted provider as well (Google Workspace or
  Entra ID), for its own checks: Google's `hd`, Entra's tenant issuer.
- [ ] Then tag v2.7.0, with what was fixed.

### Next — people outside Slack, by email, with sign-in

From [hi_app_dev_access.md](specs/approved/hi_app_dev_access.md)'s
"Later, with sign-in", once the app's address has `hi app sso`.

- [ ] The relay hands the verified email and name to hi's routes as
  `X-Hi-SSO`, stripped from incoming requests; the app never sees it.
- [ ] Owners add people by email as contributors (Report in the helper)
  or viewers (let in past the sign-in's rules), on People or with
  `hi app access <team> anna@example.com contributor|viewer`; anyone
  else signed in is a viewer.
- [ ] Adding a contributor by email while the helper is off where they
  can go warns: the helper is their only way to report.

### Next — the dev box's sites: fewer asks, and hi's own check

Spec: [hi_app_dev_sites.md](specs/approved/hi_app_dev_sites.md). The
owners allowed every site the dev boxes asked for (18 of 18), so most
asks are posts to skim past.

- [x] Release 1, fewer asks: v2.6.136, in the changelog. The `dev` preset gets the dev-tool downloads
  (Playwright's two CDNs, Astral's releases, Debian's and Ubuntu's
  packages, Open VSX, jsDelivr, unpkg, `cdn.hf.co`); the app's public
  Stage and dev page are on the list, production stays an ask; the
  organisation's domains are on the list once set (`hi admin sites org
  off`); a task's asks within two minutes make one post with Allow all;
  the admin page's Sites shows sites allowed in several apps, and
  `hi admin sites allow <site>` allows one for every app.
- [x] Release 2, the rules: v2.6.137, in the changelog. `hi app dev <app> sites check
  [off|rules|model]`, `rules` by default; the Public Suffix List, RDAP
  age, Tranco rank, Quad9 and 1.1.1.2, and hi's list of file drops,
  pastes, request catchers, tunnels and hosted databases, kept a week in
  `sites.json`. hi's own allows last 7 days, ten a day for each app, said
  in one daily thread with Keep and Undo, marked on the dev page, paused
  by an incident; `hi dev allow` answers at once; the owners' post says
  what hi found.
- [ ] Release 3, the model (watch only built in v2.6.138, see the changelog; allowing waits for its record and a live call): Gemini Decision 1 on the app's OpenRouter
  key, the broker fetching the front page through the public-only
  dialer, the five questions and their thresholds. First watch only (it
  records what it would have done beside the owners' answers), then on
  once it agrees with them; turning it on says where the page and the
  why go (question 3).

### Next — the rest of a name for each address

- [ ] `--cert <fullchain.pem> --key <key.pem>`: TLS ended by hi on the
  peer's 443 with a certificate the IT team gives, each name to its
  address; an incident 30 days before it ends.
- [ ] `hi app addresses <team>` checks each name resolves, to the team's
  NetBird address or to a proxy.
- [ ] Stage in the guides' older pages and in the commands' own messages.

### Next — a conversation hears what other threads finished

Found on team helpdesk (v1.0.5 in the changelog). Each thread, and a DM's top level,
is a Hermes session of its own, and Hindsight's recall by meaning didn't
bring back a merge from another thread. The lead now looks at dev before
a plan; this makes the fact reach it without looking.

- [ ] When a session's next turn comes after work merged, released, or
  rolled back since that session's last turn, hi adds a short line to
  the turn, from its own record: "Since this conversation last spoke:
  t-87 Ask / Plan switcher merged into dev (approved in another thread
  of this DM); preview dev, v3 + 2 changes." Only what changed the
  project, newest first, a few lines at most, with where each was agreed.
- [ ] The line goes in with the turn's message, from hi's plugin in the
  lead's Hermes (which hook carries it is to find out), not in the
  system prompt, so its prompt cache stays as it is.
- [ ] Goes with carrying a turn's findings over
  ([hi_app_lead_steps.md](specs/approved/hi_app_lead_steps.md)): both
  are what the next turn needs that its conversation doesn't hold.

### Guide — a diagram for every tool

Convention: [guide-diagrams.md](guide-diagrams.md).

- [x] A structure diagram on every tool's main page: box, agent, team,
  how `hi compute` works, managed compute and the `hi server` for admins,
  `hi net expose`, `hi init`, `hi q`, `hi data`, and autoresearch.
  `guideDiagramPages` in `guide_diagrams_test.go` keeps them there.

### Later — brainstorm rounds

Spec: [hi_agent_brainstorm.md, Later](specs/approved/hi_agent_brainstorm.md#later).
Once a single round has been tried on real questions:

- [ ] Rounds: agents see each other's ideas and answer them, building on
  or challenging them, as `best-of` rounds do. Decide how many rounds,
  and whether the lead or the agents say when it's done.

### Next — the helper

- [ ] A daily digest in the channel of what was discussed in DMs.
- [ ] Pictures of what is pointed at under a `style-src 'self'` policy,
  which blocks the inline styles modern-screenshot needs.

### Later — `hi app`

Approved spec: [hi_app.md](specs/approved/hi_app.md).

- [ ] A team without NetBird: its peer gets an address on the machine's
  LAN instead, by DHCP or a fixed IP the setup asks for, and its addresses
  are named in the LAN's DNS (or the IT team's, as `hi app addresses
  <host>` does now). Owners reach the dev box over SSH on the LAN, and
  hi's own access checks stand in for NetBird's Access Control.
- [ ] https on a host name the IT team keeps (`hi app addresses <host>`),
  which is plain http now: a certificate the IT team gives hi, or one hi
  gets from an ACME server they run, since hi has no token for their DNS.

- [ ] A security advisor that reviews the proxy's log, the members'
  commands, and merged changes, and tells the owners about anything risky
  rather than blocking the team; Hermes' `approvals.mode: smart` is one
  starting point.
- [ ] Restore a team whose folder is gone, or on another machine, from its
  bucket: with export and import.
- [ ] Nice to have: the lead could tell for itself when a message is meant
  for it, without an @-mention, using a small classifier trained on this
  one question, such as [Jev](https://docs.pipecat.ai/api-reference/server/classifiers/jev),
  TypeSafe's classification model, asked "is this message for the
  lead?". Until then it answers @-mentions only, which works well.
- [x] Adopt a project someone else wrote, such as one found on GitHub:
  `hi app adopt <name> <source>`, a copy that never pushes to the source,
  a survey that makes it run and maps it, keeping up with upstream, and
  contributing back (v0.90.0 to v0.92.0). Spec:
  [hi_app_adopt.md](specs/approved/hi_app_adopt.md).
- [ ] Explore a playground team for trying projects out: one team whose
  adopted project can be swapped (`hi app adopt playground <url>
  --replace`), keeping the old one as a branch, so trying something
  doesn't cost a new Slack app and channel. Decide whether it's worth
  bending "a new project is a new team". See
  [hi_app_adopt.md](specs/approved/hi_app_adopt.md#decisions).
- [ ] Adopt from the chat, into a team that already exists: while the
  project is still the blank app `hi app new` wrote, someone in Slack or
  the helper's chat gives the lead a repository's link ("adopt <link>",
  "let's try this <link>"), and the lead runs the adopt workflow on the
  team's own project, after an owner's yes: copy, survey, run, map, as
  `hi app adopt` does today. Once the project has work in it, the lead
  says so and offers a new team instead.
- [ ] Adopt a service or website, not only code: the people give the
  lead a link to something they like (example.com), and the lead walks
  them through it, step by step in the chat, to a foundational spec for
  itself and the owners' agents:
  - what about the service they like and want;
  - what the spec can and should leave out;
  - who the users are, and their kinds (people using it, admins, ...);
  - a color theme and design concept, in words for now (web design
    themes come later).
  The lead can research the market around it, comparing similar
  services, or, when the people ask, keep to that one service only. The
  result is the spec and the user docs' story (docs/user/index.md), with
  the people's choices, before the owners' agents build anything.

### Later — `hi watch`

Approved spec: [hi_watch.md](specs/approved/hi_watch.md). The hi server
watches each team from outside its machine: what the broker can't see
from inside (a machine that died, its own compromise, advisories for code
already merged). Goes with the security advisor under `hi app` above,
which would read the incidents this raises.

- [x] Release 1, heartbeat (v1.4.0): `__serve` sends a signed heartbeat every
  minute with each part's state, disk, OOM kills, snapshot age, spend
  through the proxy and the key's own usage, and the network log from the
  offset the server has; the server opens an incident and pushes owners
  when one stops (not after a restart it was told of), pings an outside
  dead-man's switch, and runs the health rules.
- [x] Release 2, bills and advisories (v1.5.0): a CycloneDX bill of materials per
  release (`hi app bom`), a nightly match against OSV with KEV and EPSS
  for ranking, advisory incidents, `hi app advisory … ignore`, and the
  same match in the dependency review.
- [x] Release 3, network rules and stopping (v1.6.0): the proxy's `closed` lines
  with sizes, the network rules, freeze (which takes the app boxes off
  the network and their addresses down) and pause from the server, a
  logging resolver for app boxes, and the weekly comparison of what
  production runs with its bill.
- [x] Release 4, revoke and cut off (v1.7.0): once the server makes the teams'
  OpenRouter keys and holds a NetBird API token.

What is built, in one place (details: the v1.4.0–v1.7.0 entries in the changelog,
and the spec's As-built sections):

- **Heartbeat** (team → server, every minute, signed with the device
  key): each part's state, disk, OOM kills, snapshot age, spend through
  hi and on the key, open incidents, the network log and the other logs
  from where the server's copy ends. The first device to send owns the
  team (`hi server watch forget <team>` to move it).
- **Server incidents** `w-N` in `watch/state.json`: a team gone quiet (3
  min, 10 after an announced restart), parts down, restarts, OOM, disk,
  snapshots, spend spikes, spend outside hi. Posted in the watch channel
  (`--channel`), the audit log, pushed to owners via ntfy for the urgent
  ones; those the lead can act on go back in the heartbeat's reply as
  `tell` and open a local `watch` incident.
- **Bills and advisories**: a CycloneDX bill per release (`hi app bom`),
  matched nightly against OSV, ranked with CISA KEV and FIRST EPSS into
  kev / incident / report tiers; images' advisories counted, not listed;
  `hi app advisories`, `hi app advisory <id> ignore` (kept as VEX until
  the advisory changes); the dependency review warns, and a KEV match
  needs an owner's yes to merge.
- **Network**: the proxy's `closed` lines with sizes, a logging resolver
  for app boxes (Podman, unit `hi-team-<name>-resolver`), network rules
  (denies, raw IPs, `watch-hosts.txt`, uploads, new allowlist hosts,
  bursts), and a weekly check of what production runs against its bill.
- **Stopping a team**: freeze, unfreeze, pause, unpause from `hi server
  watch` or `/hi app …`, delivered in the reply as `do` and confirmed by
  `stop.done`; auto-freeze on a burst to a watch host or a KEV in the
  app's own packages (`--auto-freeze off` to stop it).
- **Revoke and cut off**: with `--openrouter`, the server makes teams'
  keys (`hi app key <team> openrouter --from-server`), revokes and
  rekeys them; with `--netbird`, `cutoff` and `reconnect` the team's peer
  (peer approval, else its groups).
- **Running**: vmserver runs v1.7.0 since 2026-10-22 (backup in
  `~/hi-server-backup-20261022-202124`); orbit runs v1.7.1 and sends
  heartbeats since 2026-10-23, with its production lookups logged.

Dropped on 2026-11-02: switching on the dead-man's switch, ntfy pushes,
OpenRouter rekeying, and the NetBird cut-off through `hi server watch`
(`--deadman`, `--ntfy`, `--openrouter`, `--netbird`), a command that went
when hi server became hi server.

- [ ] After a few weeks of orbit's heartbeats: look at what the network
  rules, the spend rule, and auto-freeze raised, and tune the thresholds
  and `watch-hosts.txt` on what was noise.

What release 1–4 left out:

- [ ] The server reads each team key's usage at OpenRouter itself, so the
  "spent outside hi" rule holds on a compromised machine too; today it
  compares what the team reports.
- [ ] The logging resolver for Docker app boxes; only Podman's pasta has
  it, so a Docker team's production lookups go unlogged.
- [ ] Skills in the bill with their source and commit; hi keeps neither
  for them yet.
- [ ] A preview's bill matched too (made on `hi app bom <team> preview`,
  not matched), so a release's advisories show before it goes out.

An optional add-on, if advisories without a severity turn out to matter:

- [ ] NVD's scores for advisories OSV has none for. For each matched
  advisory with a CVE ID and no severity from GitHub, Ubuntu, or Debian,
  the server asks NVD's CVE API (`services.nvd.nist.gov/rest/json/cves/2.0`,
  with an API key: about 5 requests per 30 seconds without one, 50 with)
  for its CVSS score, including CISA's added scores, cached like the OSV
  records. A score of 9.0 or more counts as critical for the incident
  tier. Off unless the server has a key (`hi server watch --nvd`).

  Why only as an add-on: NVD names products by CPE
  (`cpe:2.3:a:vendor:product:version`), not by ecosystem and package, so
  matching an npm package or a Debian source package against it is
  guesswork, and it doesn't know a distro's backported fixes, so every
  patched Ubuntu package would match. NVD has also fallen behind adding
  CPEs and scores since 2024, and its API is slow. OSV stays what
  matches; NVD would only fill in a score, keyed by CVE ID as KEV and
  EPSS already are, so a CVE whose only severity is NVD's can still
  reach the incident tier.

The spec's open questions, to decide once it has run a while:

- [ ] Teams on a machine with no org server: a watcher in a separate user
  on the same machine (advisories and network rules, not a dead machine),
  or a team needs a server.
- [ ] Auto-freeze: keep it on, or have every freeze wait for an admin
  (`--auto-freeze off`), from what owners say after the first freezes.
- [ ] One watch channel per server, or per group of teams.
- [ ] OWASP Dependency-Track beside the server instead of OSV's API, once
  there are many teams.
- [ ] Watching what runs no team: `hi compute` instances and workstations
  (left out of the spec).

### Later — Bun

- [ ] A preview check before the lead says a preview is ready, unless
  `hi web check` covers it.
  Approved spec: [hi_bun.md](specs/approved/hi_bun.md).

### Later — More for the autoresearch templates

- [ ] Cross-validation and several seeds for `autoresearch-ml`, and its
  loss curves in a report.
- [ ] Data for `autoresearch-ml` beyond one text file.
- [ ] A record of every holdout look in `autoresearch-base`, so a holdout
  spent is visible.
- [ ] An interactive menu for autoresearch (asked for on 2026-10-17): one
  command that walks through a run's choices, such as the template and
  project, the data and folds, the agents, boxes, rounds, patience, and
  budget, with what each costs and trades off; starts the run; and then
  follows it: watch, stop, results, and the quality checks.

Finance work (`autoresearch-quant`'s data sources, fitted regime models)
moved on 2026-10-12 to the roadmap in the private templates repository,
`docs/roadmap.md`. Fitted models there need the boxes to allow more
libraries.

### Later — `hi compute`

- [ ] A `--max` watcher comes back at boot. Today it comes back the
  next time someone runs a `hi compute` command, so a machine that
  restarts with nobody at it can run past its `--max`. A systemd user
  unit, written when `--max` is first used, runs the same check once at
  boot.
- [ ] Runs to completion on RunPod, Shadeform, and managed providers:
  `hi compute run` there refuses today. Spec:
  [hi_compute_ssh_run.md](specs/ideas/hi_compute_ssh_run.md) (draft).
- [ ] An idle GPU flag from the providers' GPU metrics, on the dashboard
  and in `hi compute ls`. Spec:
  [hi_compute_idle.md](specs/ideas/hi_compute_idle.md) (draft).

### Later — Learn from agent-machine services

[boxd](https://docs.boxd.sh/) and similar services (Fly's Sprites, E2B,
Daytona, Modal Sandboxes) were studied for ideas that fit `hi compute` and
`hi server`. Candidates from boxd:

- Checkpoints before risky changes, and forking a running machine into an
  identical copy.
- Suspending idle machines and resuming them quickly, which pairs with the
  idle GPU flag (Later — `hi compute`).
- An HTTPS URL for every machine or `serve`, instead of an SSH tunnel.
- Environment variables and secrets set once and injected into every
  machine the user owns, never on Community Cloud (v0.12.2).
- Sharing a running machine with a teammate, recorded in the audit log.
- A live desktop view that a person can watch and take over from an agent.
  Spec: [hi_box_desktop.md](specs/ideas/hi_box_desktop.md) (draft).

- [ ] Turn the ideas worth building into draft specs in `specs/ideas/`.
  Started: [hi_compute_idle.md](specs/ideas/hi_compute_idle.md) has the
  idle GPU flag and why suspend and resume doesn't fit the current
  providers; [hi_compute_ssh_run.md](specs/ideas/hi_compute_ssh_run.md)
  covers runs on RunPod, Shadeform, and managed providers. The services
  were compared on 2026-10-01 in [hi_box.md](specs/approved/hi_box.md#services).

### Later — `hi agent`

- [ ] Tiers (`--tier read|edit|full`), `--max`, `resume`, a configured
  agent order that moves on when one is out of quota, version checks, and
  nested calls through the box socket with depth, concurrency, and time
  limits. Spec: [hi_agent.md, Releases](specs/approved/hi_agent.md#releases) (2).
- [ ] Agents' sign-ins kept on the org server, with spend limits, audit, and
  the live view. Spec: [hi_agent.md](specs/approved/hi_agent.md#sign-ins-on-the-server-release-3) (3).
- [ ] `--on <machine>` and `--remote`, and Antigravity CLI.
  Spec: [hi_agent.md, Releases](specs/approved/hi_agent.md#releases) (4).
- [ ] A planner that picks bundles for a task; bundles themselves shipped
  in v0.31.0. Spec: [hi_agent_bundles.md](specs/approved/hi_agent_bundles.md),
  release 3 (draft).
- [ ] `--desktop`: a Linux desktop in the box that the agent drives with
  `hi-desktop` and a person watches and takes over in the browser; a `cad`
  bundle with Blender, FreeCAD, CadQuery, and KiCad, scripted first.
  First test and explore everything in the spec's "Verify before
  building" on a Strix Halo machine and record it; only then approve and build.
  Spec: [hi_box_desktop.md](specs/ideas/hi_box_desktop.md) (draft).
- [ ] Explore [cloudflare/security-audit-skill](https://github.com/cloudflare/security-audit-skill)
  for `hi agent review` and the deep review before a release: a
  coverage ledger of what was checked, so later runs target the gaps and
  changed code; a fresh verifier that tries to disprove each candidate;
  `confirmed` / `needs_validation` / `rejected` findings checked against
  a JSON schema; and its attack-class prompts (AI and LLM, supply chain,
  data isolation, and more). Decide what to take before any spec.

### Later — `hi data` and `hi server expose`

Follow-ups to v0.24–v0.28, not scheduled yet.

- [ ] On hold (decided 2026-10-03): a line per organization in the weekly
  Slack report, from `data_usage.jsonl`.
  Spec: [hi_data.md, Records](specs/approved/hi_data.md#records).
- [ ] On hold (decided 2026-10-03): `hi data upload`, with its limits
  (which repositories or buckets, approval, review) to be decided then.
  Spec: [hi_data.md, Later: uploads](specs/approved/hi_data.md#later-uploads).
- [ ] A name that stays for `hi server expose`, as `hi net expose
  --domain` has (v0.70.0), so a restart of the exposure doesn't cut off
  runs already going.
  Spec: [hi_server_expose.md, Open questions](specs/approved/hi_server_expose.md#open-questions) (2) and
  [The exposure's lifetime](specs/approved/hi_server_expose.md#the-exposures-lifetime).
- [ ] `hi server expose on|off`, in place of `"expose_listen": "off"`.
  Spec: [hi_server_expose.md, Commands](specs/approved/hi_server_expose.md#commands).
- [ ] Colab through the proxy: a way to hand Colab the run token, so its
  runs get no one-hour links and can call `load_dataset`.
  Spec: [hi_data.md, Known limits](specs/approved/hi_data.md#known-limits) and
  [hi_server_expose.md, Cloud machines](specs/approved/hi_server_expose.md#cloud-machines).
- [ ] `--data` for container runs (`hi compute run <image> -- <command>`),
  with a shell-only downloader.
  Spec: [hi_data.md, Known limits](specs/approved/hi_data.md#known-limits).
- [ ] Boxes running longer than a day: the box proxy asks for a fresh hi
  data token before the old one expires.
  Spec: [hi_data.md, Known limits](specs/approved/hi_data.md#known-limits) and
  [`hi box --data`](specs/approved/hi_data.md#hi-box---data).
- [ ] More routes on the instance listener, each its own scope on the run
  token: the team model for `hi q` on cloud machines, and an idle signal so
  a machine can stop itself (with [hi_compute_idle.md](specs/ideas/hi_compute_idle.md)).
  Spec: [hi_server_expose.md, Releases](specs/approved/hi_server_expose.md#releases) (3).
- [ ] Decide one exposure for all runs or one per run, and whether to add
  NetBird's dashboard-only header check as a second lock.
  Spec: [hi_server_expose.md, Open questions](specs/approved/hi_server_expose.md#open-questions) (1, 3).
- [ ] The S3-compatible gateway for buckets (`s3.hf.co`), for tools that
  only speak S3.
  Spec: [hi_data.md, Open questions](specs/approved/hi_data.md#open-questions).

### Built, not tagged: v2.7.0 — Sign in with the organisation's provider

Spec: [hi_app_sso.md](specs/approved/hi_app_sso.md).

- [x] `hi app sso provider add <name> <issuer>` keeps an OpenID Connect
  provider on the machine (Google Workspace, Entra ID, Keycloak, Auth0,
  Okta, and others), after checking its discovery document: the issuer to
  the character (Auth0's ends in `/`), the code flow and S256 PKCE, and
  not Entra's shared `common`. It asks for the client ID and secret, or
  takes `--client-id` and the secret on standard input.
- [x] `hi app sso <team> on <provider>` lets people without the link sign
  in to the team's production and preview, on a name that stays, with
  `--domain` (Google's `hd`, or a verified email's domain), `--group`
  (the groups claim, or `--groups-claim`), or `--anyone`. It refuses
  Google without a domain and Entra by domain, and prints the two return
  addresses to register. Key links keep working.
- [x] The relay (`hi net expose --sso <file>`) sends a page load with no
  key and no session to the provider with state, PKCE, and a nonce,
  checks the ID token (`go-oidc`, `x/oauth2`) and the rules, and keeps a
  signed 14-day session; the app never sees its cookies. New rules or
  `off` end the sessions at once. `hi app sso <team>` shows the last
  sign-ins and refusals.

### Later: agents beyond the team

- [ ] A sign-in for people's own agents on `/mcp` (OAuth), so they can use
  an app from Claude or ChatGPT.
- [ ] A browser for the lead (Playwright MCP) for apps without tools.

### Later — The way work moves, designed

- [ ] Preview, dev, and production on the dev page need a design of
  their own: what each is, what's on which address now, and where a
  piece of work is on its way (tried, in dev, released), drawn rather
  than told in buttons and lines of text. Try on preview, Show dev, Ship
  to Dev, and Release work (v2.5.25), but the flow is still confusing to
  owners; the layout and the way it's shown should make it obvious
  without the guide.

### Later — More in the chat

- [ ] Codex's sessions (~/.codex/sessions), in the same view.
- [ ] Pictures in a message, pasted or picked, as in the task view.
- [ ] Questions (AskUserQuestion) answered with their own buttons, not
  the terminal's keys.
- [ ] Following a session by herdr's event stream rather than asking
  every second and a half.

### Later — More in the Files view

The Files tab moved beside the chat (2026-11-04), as one of the panel's
views with Source control and Rewind: the chat's workspace's tree,
folders opening in place. Source control has each change's diff against
the last commit, staging, discarding, and a commit.

- [ ] More formats, as teams need them: most are in VS Code's view now
  (v2.6.2). Left: SQLite tables, xlsx, and docx in VS Code, once an
  extension for them is free of the problems v2.6.2 lists; SVG drawn
  safely in the tab.
- [ ] A file's changes against dev, as a diff (Source control has them
  against the last commit).
- [ ] The app's data folder (production's and the preview's), read-only.
- [x] Decided 2026-10-27: viewers go in VS Code (v2.6.2), and VS Code
  does new folder, rename, delete, and editing; the tab stays for
  browsing, uploads and downloads, and the diff. Looked at and not
  taken: copyparty, FileBrowser Quantum (HTML inline under only
  `script-src 'none'`, 512 MB per team), filebrowser/filebrowser
  (archived), dufs and miniserve (no previews), SFTPGo and Filestash
  (AGPL, their own accounts), Cloudreve, Nextcloud, and Seafile.
- [x] Two panels, no tabs (2026-11-06): the page's tabs go. A panel
  on each side of the work, as VS Code's side bars, each dragged
  wider, hidden, and remembered: on the left what goes into the app
  (Tasks, Workspaces, Files, Search, Checks, Decisions, Security), on
  the right what comes out of it (Rewind, Source control, Logs,
  Preview, Release, Data, System). The Tasks table goes for the
  panel's Tasks, with Open and Closed. Tasks, Workspaces, Release, and
  Security have counts on their icons; Logs pulses a dot for new lines
  behind another view, red for an error.
- [x] Tasks in the panel too (2026-11-05): the chat's workspace's
  task, to read, add a note to, and close, and the open tasks, short,
  with the count on its icon. The Tasks tab stays while the two are
  compared; one of them may go. The panel's icons narrow to fit, so
  eight fit in its narrowest width.
- [x] Search, Checks, Logs, and Preview in the panel (2026-11-05):
  `git grep` in the workspace, its make checks or package scripts run
  in the dev box with Stop and Fix with Claude, production's and
  Stage's output from the journal and requests from the relay's log, and
  their addresses in an iframe (the page's `frame-src`).
- [x] Changed 2026-11-05: a file opens in a tab beside Chat, Terminal,
  and VS Code, and a text file is edited and saved there, against the
  file as it was read; new folder, rename, and delete stay in VS Code.

## Deferred until everything else is done

More providers come last, after every planned release above, and only if
they are needed. RunPod, Shadeform, Hugging Face Jobs, and Colab already
cover most needs.

### Deferred — More compute providers

On-demand providers to add to `hi compute`, in priority order. Ranked
2026-09-29 on three criteria in order: an easy API, a low on-demand price,
and coverage across many countries. Prices are USD per GPU-hour for a single
GPU, checked 2026-09-28. Spot pricing played no part in the ranking. Specs
not yet written.

- [ ] Vast.ai. The cheapest option (H100 $1.87–2.66, A100 $0.74, RTX 4090
  $0.48) and the widest coverage, with hosts in 64 countries on six
  continents. REST with an API key, and search needs no account. Restrict it
  to verified datacenter hosts with high reliability scores, because a host
  going offline interrupts a job as surely as an eviction does. SSH goes
  through a mapped port, not port 22.
- [ ] Latitude.sh. REST with a Bearer key. Its plans endpoint returns price
  and stock per location. It has 25 locations across North America, Latin
  America, Europe, and Asia-Pacific. H100 is about $1.66 and L40S about $0.74
  (both unverified). First confirm which locations actually have GPUs.
- [ ] Prime Intellect. An aggregator with a REST API and a stock endpoint
  that includes country. H100 costs $2.43.
- [ ] TensorDock. REST v2, H100 from $2.25, and a claimed 100+ locations in
  20+ countries. Its API docs were partly unreachable.
- [ ] Novita AI. REST, with container pods reached over SSH like RunPod's.
  About 12 countries on five continents, and its on-demand prices are
  unverified.
- [ ] Verda. Finland only, but the only self-serve single B200 in the EU
  ($6.85). H100 $3.56. It has well-documented price and stock endpoints and
  is also reachable through Shadeform.
- [ ] Lambda. The simplest REST API, with 12 regions in the US, Japan, India,
  Germany, and Israel. H100 costs $3.29 PCIe or $4.29 SXM, and single H100s
  often sell out. It is also reachable through Shadeform.
- [ ] Hyperstack. REST with an API key and a Go SDK, in Canada, Norway, and
  the US. H100 PCIe is about $2.50, worked back from its spot price. It is
  also reachable through Shadeform.
- [ ] Scaleway. REST with a Go SDK and a catalog that needs no login, but EU
  only. H100 costs €2.87 and L4 €0.79. It is also reachable through
  Shadeform.

Build a direct driver for any provider reachable through Shadeform only if
going direct is clearly cheaper or more reliable. Left out:
- Nebius. H100 rises to $4.50 on 2026-10-01, and its API is gRPC.
- Spheron. Its on-demand price is high: H100 SXM costs $4.43.
- AWS, Azure, and Google Cloud. They cost 2–5 times as much on demand, and
  new accounts start with zero GPU quota.
- DigitalOcean. H100 costs $4.41, and new accounts start with zero GPU quota.
- Sales-led clouds: CoreWeave, Fluidstack, Nscale, TensorWave, and Cirrascale.
- CUDO Compute, which closed its self-serve platform on 2026-03-31.
- Container platforms without SSH: Salad, Koyeb, and Northflank.
- Model-inference APIs, which don't rent general compute: Together,
  Fireworks, Groq, and Replicate.

Dependency: each driver implements the existing `computeProvider` interface.
Supporting a host and port pair for SSH (Vast.ai, Novita) generalizes the
RunPod code.

### Deferred — More `hi q` backends

- [ ] Codex and opencode as `hi q` backends. Deferred on 2026-10-02: with the
  team model through `hi server` and OpenRouter, they add a second, slow
  path that mainly helps people without a team server.

### Deferred — Spot instances

- [ ] Add `--spot` to `hi compute up` and `hi compute run` to rent
  interruptible machines at a discount, keeping on-demand as the default.
  Show how much notice the provider gives before eviction when confirming,
  and show evicted instances as evicted, not stopped, in `hi compute ls` and
  `status`. Spec not yet written.

Dependency: needs a provider that sells spot. Colab, Hugging Face Jobs, and
RunPod do not (RunPod stopped selling spot pods in September 2026), so this
waits for a spot-capable driver such as Vast.ai, Verda, or Novita AI. Not
scheduled to a version yet.

### Deferred — Modal compute

- [ ] Add a Modal driver through Modal's official Go SDK.
  Approved spec: [hi_compute.md](specs/approved/hi_compute.md).

Waiting until Modal's Go SDK leaves beta and its package path settles. Not
scheduled to a version yet.

### Deferred — a box's escape reaches only its own team

Found when colleagues pentested a team (v2.6.10 to v2.6.12 in the changelog). Boxes
run as the account that runs hi: Podman's `--userns=keep-id` maps the
box's `box` to that account on purpose, so the files an agent writes are
the account's. An escape from any box is therefore that account, which
holds every team's folder (the real Slack tokens, the OpenRouter keys),
hi's config and device key, the machine's sign-ins, every team's
containers, and whatever else the admin keeps there. v2.6.12 took away
the root-equivalent groups on gpu1; this takes away the rest.

How: each team runs as a Linux account of its own, `hi-demo`, which owns
the team's folder. keep-id stays and maps the box to that account, so
nothing about mounts changes, and an escape holds what that team holds
and nothing else. Draft spec: [hi_app_accounts.md](specs/ideas/hi_app_accounts.md).

Giving each box a user of its own while the service stays hi's was tried
first, on gpu1 on 2026-10-28, and doesn't work rootless:
`--userns=auto` finds no free sub-ids, rootless Podman may not make
`:idmap` mounts, and without them hi can't read a file the box made 0600
(ACLs don't help: a 0600 file's mask shuts them out).

- [ ] Approve the spec; settle its questions first: whether a read-only
  shared image store saves building the base image per account, and how
  the machine's sign-ins reach a team without being in its folder.
- [ ] `hi app new` makes the account (no login, no groups, sub-ids of
  its own, lingering), its folder in `/var/lib/hi/teams/<team>`, and runs
  the team's service and boxes as it. hi moves to `/usr/local/bin`.
- [ ] The team's keys in its folder; the machine's sign-ins served from
  the admin's side; a device key per team for the org server.
- [ ] The admin's `hi app` commands run as the team's account
  (`sudo -u`), from the admin's account, as now.
- [ ] `hi app up` moves an existing team, behind a snapshot, keeping its
  addresses, links, data, memory, and dev box; teams not moved keep
  working, with a warning.
- [ ] A test that plays the escape: as the team's account on the host, no
  other team's folder, broker, or containers, no admin home, no hi
  config, and the org server refuses the team's key for another team.

Deferred on 2026-10-30: the per-account design touches most of `hi app`
(sudo for the admin's commands, a broker for the machine's sign-ins, a
Podman store per team, moving live teams) for an attack that already needs
a way into the VPN or past sign-in, and then a box escape. To pick up
again before hi runs teams for people outside the VPN. Also unsolved:
separate accounts still share the host's loopback, where each team's
preview and production listen, so the spec needs a network answer too.
