# Roadmap

Planned work for `hi`, as `[ ]` items, and only what is still to do: an
item goes when it is built. Detailed behavior and acceptance criteria live
in `docs/specs/`. What was released, version by version, is in
[changelog.md](changelog.md).

Cleanup, refactors and bug hunts are not here: they are in
[upkeep/](upkeep/README.md), the journal of the weekly cleanup sprint.

Work has an accepted specification in `specs/approved/`. Where a line
points to a draft in `specs/ideas/`, the draft is approved first.

## Planned

### Now — a chat of the org's own

Spec: [hi_chat.md](specs/approved/hi_chat.md). Stages 0 to 5 are built
(v2.6.503, and v2.6.505 without the PIN); each decision on the way is in
[hi_chat_decisions.md](specs/approved/hi_chat_decisions.md).

- [ ] Go through the rest of the decisions with the owner, and change what
  they want changed.
- [ ] A look at the sign-in and at what keeps people's chats apart, by
  someone who does this for a living, before many people use it.
- [ ] Apps in the chat: the chat's model leads, Claude Code or Codex builds.
  Spec: [hi_chat_apps.md](specs/approved/hi_chat_apps.md). Releases 0
  (v2.6.506), 1 (v2.6.507: build it and use it), 2 (v2.6.509: the chat's model
  uses an app, sites, pointing), 3 (v2.6.508: promoting one to a hi app) and 4
  (v2.6.510: sharing one with a link) are there. Left: the org's own models as
  the coder (5).
- [ ] `hi live`: talk to the chat or to a dev session, and show it your
  screen. Spec: [hi_live.md](specs/approved/hi_live.md). Releases 1 (v2.6.513:
  Talk, in the chat and on the dev page), 2 (v2.6.514: it reaches the whole
  page), 3 (v2.6.515: the same tools for other programs, with a key) and 4
  (v2.6.519: the voice clicks and types in the app) are there. Left: a small
  program for macOS, Windows and Linux (5).
- [ ] Later, each with a spec of its own: Drive and connectors, the person's
  own computer, pictures and 3D, computer use, ArtCraft.

### Now — agencies: an organisation of agents that runs day and night

Spec: [hi_agency.md](specs/approved/hi_agency.md): roles with instructions,
work that goes between them, and what needs a person's yes, in any
structure, several on one server, with an end or without. An app is one thing
an agency may look after, not something it must have.

Release 1 is there (v2.6.526): roles, work, the rules, the Builder and the page.

- [ ] Two roles for two weeks on something real, before more is built on it.
- [ ] Release 2: email.
- [ ] Release 3: a computer of its own, for programs without an API.
- [ ] Releases 4 to 7: goals, the phone, other services and small payments,
  building its own improvements.

### Now — knowledge: an app's Slack channels and documents in one memory

Spec: [hi_knowledge.md](specs/approved/hi_knowledge.md). What an app
learns from its sources, in its memory box's knowledge bank: hi reads
every page, the app uploads documents, answers name the file and page. Its
five releases are built (v2.6.443 to v2.6.447).

- [ ] The paid checks put off since before release 3: the memory's cost on
  the 24 test files (less thinking, a cheaper model, no summaries), and
  qwen4 against Flash on 20 slide and drawing pages. They tune the `docs`
  strategy and the Pages model, not the API.
- [ ] Later: Google Drive folders as a source (draft spec, for the
  owner's decisions: [hi_knowledge_drive.md](specs/ideas/hi_knowledge_drive.md));
  models served by hi; shared collections; zips shared in Slack; sound
  and video uploads.

### Now — entrances: the apps on the machine's own address

Spec: [hi_net_entrances.md](specs/approved/hi_net_entrances.md). People on
the office network reach the apps without the VPN; VPN users keep their
path. Entrances and DNS views are built (v2.6.438), by command only.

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

### Next — one admin page for several machines

Spec: [hi_server_apps.md](specs/approved/hi_server_apps.md). Every machine
with apps has a server and an admin page of its own (v2.6.149). Next, one
central server for them.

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
Vault in its place or beside it. Releases 0 to 3 are built (v2.6.152 to
v2.6.158).

- [ ] `--for` placeholders for API keys: the hosts named go through a
  proxy that puts the real key in (a release of their own).
- [ ] File settings from a team's OpenBao or Vault, with `--file` and
  `--base64`: left out of release 3.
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

Spec: [hi_serve.md](specs/approved/hi_serve.md). `--on local` is built for
ROCm, Vulkan, CUDA and CPU, with `--share` and `--org` (v2.6.59 to
v2.6.63).

- [ ] hi's own model calls on a model that hi serves (asked for on
  2026-12-11). The Pages part and the apps' calls can already go to an
  endpoint of the organisation's own (v2.6.452, v2.6.453,
  [hi_model_endpoints.md](specs/approved/hi_model_endpoints.md)). Left:
  a model served with `hi serve llm` as such an endpoint, found by its
  name; and a recipe with a vision part (llama.cpp `--mmproj`), which
  reading pages needs. `qwen4-35b-a3b` is the one to try.
- [ ] Later: web servers, file shares, and databases as recipes
  ([hi_serve_recipes.md](specs/ideas/hi_serve_recipes.md), draft).

### Next — sign-in with a real provider

Spec: [hi_app_sso.md](specs/approved/hi_app_sso.md). `hi app sso` is built
and in every release, but its tests use a fake provider that signs real
tokens and checks PKCE. Try it with a real one:

- [ ] Keycloak on a test machine: a realm, a confidential client with both
  return addresses, and one app on a name that stays (`hi app domain <app>
  on`). `hi app sso provider add`, then `on --anyone`: a page load with
  no key goes to Keycloak and back to the page asked for, signed in; a
  fetch with no key still gets 401; the app sees neither cookie.
- [ ] The rules against real tokens: `--group` with a Group Membership
  mapper, and `--domain` with a verified and an unverified email; each
  refusal shows in `hi app sso <app>`.
- [ ] New rules and `off` sign people out with the next request, and the
  link's key works throughout, also for someone Keycloak doesn't know.
- [ ] Stage signs in on its own, at its own return address.
- [ ] If there's time, one hosted provider as well (Google Workspace or
  Entra ID), for its own checks: Google's `hd`, Entra's tenant issuer.

### Next — the dev box's sites: a model that checks them

Spec: [hi_app_dev_sites.md](specs/approved/hi_app_dev_sites.md). The
owners allowed every site the dev boxes asked for (18 of 18), so most
asks are posts to skim past. Fewer asks (v2.6.136) and hi's own rules
(v2.6.137) are built.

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
- [ ] `hi app addresses <app>` checks each name resolves, to the app's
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
- [ ] A warning when someone is added by email as a contributor while the
  helper is off where they can go: it is their only way to report.

### Later — the dev box's memory

Approved spec: [hi_app_dev_memory.md](specs/approved/hi_app_dev_memory.md).

- [ ] The notes on the dev page, for the owners to read, correct, and
  remove.
- [ ] Notes for agy too, which gets none by itself.
- [ ] What agents don't keep, above all a command that can't work in the
  box: look again when real apps have some months of notes.
- [ ] Start an app's Hindsight again when it stops by itself.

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
- [ ] Nice to have: the lead could tell for itself when a message is meant
  for it, without an @-mention, using a small classifier trained on this
  one question, such as [Jev](https://docs.pipecat.ai/api-reference/server/classifiers/jev),
  TypeSafe's classification model, asked "is this message for the
  lead?". Until then it answers @-mentions only, which works well.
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

### Later — what an app's watcher sees

Specs: [hi_app_ops.md](specs/approved/hi_app_ops.md), and
[hi_watch.md](specs/approved/hi_watch.md) for the rules. Each app watches
itself, on its own machine (`hi app watch`); the server watches nothing
since v2.6.34.

- [ ] The logging resolver for Docker app boxes; only Podman's pasta has
  it, so a Docker app's production lookups go unlogged.
- [ ] Skills in the bill of materials with their source and commit; hi
  keeps neither for them yet.
- [ ] Stage's bill matched too (made on `hi app bom <app> preview`, not
  matched), so a release's advisories show before it goes out.
- [ ] Watching what runs no app: `hi compute` machines and workstations.
  Spec: [hi_log.md](specs/ideas/hi_log.md) (draft).

An optional add-on, if advisories without a severity turn out to matter:

- [ ] NVD's scores for advisories OSV has none for. For each matched
  advisory with a CVE ID and no severity from GitHub, Ubuntu, or Debian,
  hi asks NVD's CVE API for its CVSS score, cached like the OSV records. A
  score of 9.0 or more counts as critical. Off unless hi has a key. Only
  as an add-on: NVD names products by CPE, not by ecosystem and package,
  and doesn't know a distro's backported fixes, so OSV stays what
  matches.

### Later — Bun

- [ ] A check of Stage's pages before anyone is told it is ready. The
  draft [hi_web.md](specs/ideas/hi_web.md) (`hi web check`) may cover it.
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
- [ ] Agents' sign-ins kept on the server, with spend limits, audit, and
  the live view. Spec: [hi_agent.md](specs/approved/hi_agent.md#sign-ins-on-the-server-release-3) (3).
- [ ] `--on <machine>` and `--remote`.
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

### Later — people's own agents

- [ ] A sign-in for people's own agents on `/mcp` (OAuth), so they can use
  an app from Claude or ChatGPT.

### Later — More in the chat

- [ ] Following a session by herdr's event stream rather than asking
  every second and a half.

### Later — More in the dev page's Files

- [ ] More formats, as people need them: most are in VS Code's view now
  (v2.6.2). Left: SQLite tables, xlsx, and docx in VS Code, once an
  extension for them is free of the problems v2.6.2 lists.
- [ ] A file's changes against dev, as a diff (Source control has them
  against the last commit).
- [ ] The app's data folder (production's and Stage's), read-only.

Looked at for this and not taken, on 2026-10-27: copyparty, FileBrowser
Quantum (HTML inline under only `script-src 'none'`, 512 MB per app),
filebrowser/filebrowser (archived), dufs and miniserve (no previews),
SFTPGo and Filestash (AGPL, their own accounts), Cloudreve, Nextcloud, and
Seafile.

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
