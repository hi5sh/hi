# Changelog

Every release of `hi`, oldest first. A release adds its entry at the end,
under `### vX.Y.Z — Title`: the release workflow checks that the last
entry is the version it builds. Plans are in [roadmap.md](roadmap.md).

### v0.1.0 — Initial workstation support

- [x] Install the CLI from checksummed amd64 and arm64 release assets.
- [x] Configure and verify an Ubuntu Strix Halo workstation.
- [x] Create users with render and video access.

### v0.2.0 — General workstation installation

- [x] Install the non-hardware workstation software through `hi install`.

### v0.3.0 — NetBird enrollment

- [x] Connect a machine with `hi net <setup-key>`.

### v0.4.0 — NetBird device naming

- [x] Prompt for the NetBird device hostname and show the machine hostname as
  the default.

### v0.5.0 — NetBird security and lifecycle

- [x] Secure NetBird enrollment and add lifecycle commands.
  Approved spec: [hi_net.md](specs/approved/hi_net.md).

### v0.5.1 — AI coding tools

- [x] Install Claude Code, Codex CLI, and herdr, and verify their commands.

### v0.5.2 — Unattended installation

- [x] Install Codex without its interactive launch prompt.
- [x] Run `hi` straight from the installer with `sh -s -- <command>`.

### v0.6.0 — Colab compute

- [x] Start, list, inspect, reach, and stop Colab instances with `hi compute`:
  `up`, `ls`, `status`, `ssh`, `tunnel`, `logs`, `stop`, `hardware`, and
  `providers`, plus a guided menu for bare `hi compute`.
- [x] Enforce a maximum lifetime with a detached watcher and at every
  `hi compute ls`; confirm paid hardware; validate hardware names before
  calling Colab.
- [x] Run Python scripts to completion with `hi compute run`.
- [x] Serve a GGUF model with llama.cpp and tunnel its OpenAI-compatible API
  with `hi compute serve`, including the tested Qwen3.8-Flash-Next recipe.
- [x] Install the Colab CLI with `hi install`.
- [x] Verify against a live Colab account: CPU `up`, `ssh`, `tunnel`, `run`,
  and `stop`, and the Qwen3.8-Flash-Next recipe on a G4 (about 7 minutes to
  ready, ~84 tokens/s, 0.93 units for the whole test).
  Approved spec: [hi_compute.md](specs/approved/hi_compute.md).

Dependency: the Colab CLI (`google-colab-cli`) and a Colab Pro or Pro+ plan,
which SSH requires.

### v0.7.0 — Hugging Face compute

- [x] Install the `hf` CLI and add `hi login hf` (and `hi login colab`).
- [x] Run, list, follow, wait for, and stop Hugging Face Jobs with
  `hi compute run`, calling the Jobs REST API directly: Python scripts or
  container images, secrets, `--detach`, and `--namespace`.
- [x] Start and reach Hugging Face instances with `hi compute up`, `ssh`,
  `tunnel`, and `logs`; serve models with `hi compute serve`.
- [x] Infer the provider from the hardware name when both are signed in.
- [x] Verify against a live account (the `acme` organization): runs,
  detached runs, `up`/`stop`, and `serve` on a `t4-small` (ready in about a
  minute, ~220 tokens/s for Qwen3-0.6B), for under $0.05. SSH through the Jobs
  gateway still needs a registered key to test.
  Approved spec: [hi_compute.md](specs/approved/hi_compute.md).

Dependencies: the v0.6.0 driver interface, state, and SSH layer; the
token-read exception in [hi_login.md](specs/approved/hi_login.md).

### v0.7.1 — Agent skill, billing, guide, and self-update

- [x] Write a `hi` agent skill for Claude Code and Codex with `hi skill`,
  into the current folder or, with `--global`, the home folder; one copy in
  `.agents/skills`, linked from `.claude/skills`.
  Approved spec: [hi_skill.md](specs/approved/hi_skill.md).
- [x] Choose who pays for Hugging Face Jobs automatically, and show or save
  it with `hi compute billing`.
- [x] Close tunnels whose instance was stopped even when the SSH gateway
  stays up; verify Hugging Face SSH and tunnels live.
- [x] Publish a searchable, multi-page guide at https://hi5.sh/guide/ with
  step-by-step setup, examples, and a command reference.
- [x] Add atomic, checksummed self-updates with `hi update`.
  Approved spec: [hi_update.md](specs/approved/hi_update.md).
- [x] Accept bare hours for `--max`, and `--max none` for no limit after a
  confirmed warning.

### v0.7.2 — Styled compute menu

- [x] Give `hi compute`'s guided menu a styled terminal UI: arrow-key menus,
  filtering, validated inputs, a record of each answer, and a cost summary
  that defaults to No before anything starts.

### v0.7.3 — Update without the GitHub API

- [x] Find the latest release from GitHub's `/releases/latest` redirect, so
  `hi update` works when the API's hourly limit for the network is used up.

### v0.7.4 — Never downgrade

- [x] A bare `hi update` only installs a newer release, even while GitHub's
  latest-release redirect still points at the previous one.

### v0.8.0 — RunPod compute

- [x] Add a RunPod driver through its REST API v2 (v1 retires on
  2026-11-15): hardware with prices, `up`, `ls`, `status`, `ssh`, `tunnel`,
  `logs`, and `stop` (which terminates).
- [x] Enforce `--max` with a watchdog on the pod as well as the local watcher.
- [x] Add `hi login runpod`.
- [x] Ask for the API key in `hi login runpod` and in the menu, and save it
  in runpodctl's `~/.runpod/config.toml`.
- [x] Show which GPUs are free and suggest free alternatives when a start
  fails.
- [x] Verify against a live RunPod account: SSH, tunnel, and a pod that
  terminated itself at `--max` with no local watcher.
  Approved spec: [hi_compute.md](specs/approved/hi_compute.md).

Dependency: extends the v0.6.0 and v0.7.0 driver interface.

### v0.8.1 — Pick what to stop

- [x] A bare `hi compute stop` lists what is running and stops the chosen
  instance, or all of them, after confirming.

### v0.8.2 — Steady menus

- [x] Menu lists stay still while the cursor moves; long lists scroll only
  at the edge.

### v0.9.0 — Managed compute: server and brokered RunPod

- [x] Add `hi server` on a dedicated box in the VPN. It holds the provider
  keys, makes every provider call for connected devices, and keeps state in
  a JSON file with an audit log.
- [x] Add `hi connect` and `hi disconnect`, with an ed25519 device key that
  signs every request and is pre-approved by an admin.
- [x] Add a managed driver, so that connected devices start, list, reach,
  and stop RunPod through the server with the same `hi compute` commands.
- [x] Record a lease for every start. A reconciler stops instances at their
  `--max` and reports instances that have no lease.
- [x] Approve, deny, and stop from the server box with `hi server approve`,
  `deny`, and `stop`.
- [x] Make the request flow work for agents: `--reason`, `--no-wait`,
  `hi compute requests --wait`, exit statuses for pending and denied, and
  nobody approves their own request.
- [x] Keep a never-connected `hi` exactly as it is today. Colab is never
  managed.
- [x] Document it in the guide and teach it to agents in `hi skill`.
- [x] Verify with a live RunPod account over NetBird: enroll, approve, SSH,
  tunnel, stop, and a pod stopped by the server at `--max` (2026-09-29,
  gpu3 serving gpu1).
  Approved spec: [hi_server.md](specs/approved/hi_server.md).

### v0.9.1 — Visible key entry

- [x] Key and token prompts (`hi server provider add`, `hi login runpod`,
  `hi net`) show a `*` per character, so a paste is visibly received.
- [x] `hi server provider add` works before the server is started, and checks
  the provider name before asking for the key.

### v0.9.2 — Approvals survive sold-out hardware

- [x] When approved hardware is sold out, the server starts the cheapest free
  hardware with at least as much memory at up to twice the approved price
  (`fallback_price_factor` in the server's `config.json`), instead of failing
  and needing a second approval.
- [x] Audit entries stay on one line, and stops read `ran 2m, started by
  noor`.

### v0.10.0 — Managed compute: Slack

- [x] Add a Slack app over Socket Mode, with a manifest printed by
  `hi server slack manifest` and tokens stored by `hi server slack setup`.
  It posts enrollment and compute approval buttons, stop buttons, message
  states, and threaded alerts, and answers `/hi status` and `/hi stop`.
- [x] Add `hi server approvers`, which maps Slack members to `hi` users, so
  nobody approves their own request from Slack either.
- [x] Verify with a live Slack workspace (2026-09-29): approve from a
  button, a sold-out L4 replaced by an RTX A5000, and a Stop click.
  Approved spec: [hi_server.md](specs/approved/hi_server.md).

### v0.10.1 — Clearer Slack messages

- [x] A request that fails because hardware is sold out lists what is free
  now with as much memory, and its price.
- [x] Final Slack messages keep who approved them, and costs under a cent
  read "under $0.01".

### v0.10.2 — Friendlier /hi

- [x] `/hi stop @alice` and `/hi stop user @alice` accept Slack mentions, and
  `/hi stop <user>` stops that user's instances when no instance has the name.
- [x] After a stop from a private `/hi` answer, the answer says what was
  stopped instead of keeping a live button.
- [x] `/hi status` says "Nothing is waiting for a decision" instead of "0
  waiting".

### v0.10.3 — Slack shows user text as typed

- [x] Requesters' reasons, hostnames, and provider errors show in Slack
  exactly as typed: a reason can no longer mention people, ping `@channel`,
  or fake a link.
- [x] `/hi status` lists instances that are still starting, and `/hi stop`
  explains when the one you asked for hasn't finished starting.

### v0.10.4 — Say how long starting takes

- [x] After an approval, the message says starting takes 1–3 minutes and
  turns 🟢 when ready, shows the provider's progress, and the thread notes
  the approval at once.

### v0.10.5 — Running times that stay true

- [x] A running instance's Slack message shows "running since 12:56, stops
  at 13:06" instead of a running time that goes stale.

### v0.10.6 — More room to replace cheap hardware

- [x] A replacement for sold-out hardware may cost up to twice the approved
  price or the approved price plus $1.00/h, whichever is higher
  (`fallback_price_factor`, `fallback_price_extra`), so cheap GPUs find a
  replacement while expensive ones stay near 2×.

### v0.11.0 — Managed compute: policy, budgets, and reports

- [x] Add `policy.json` with `hi server policy show|edit|example|check`:
  per group `max_hours`, allowed `hardware`, `auto_approve`, and monthly
  budgets per user and per group. It applies on the next request.
- [x] Budgets warn and never block: over-budget requests show ⚠️ and the
  spend, always wait for a person, and the channel gets one alert a month;
  users see the spend in `hi connect status` and `hi compute ls`.
- [x] Add `hi compute extend`, approved like a start.
- [x] Answer `/hi spend`, `/hi users`, `/hi budget`, and `/hi audit`, add
  `hi server spend`, and post daily, weekly, and monthly reports.
- [x] Label requests from agents (`noor via Claude Code`), and add
  `hi connect --agent <name> --owner <user>` for agents that run on their
  own.
- [x] Verify live with a policy on gpu3 (2026-09-29): a staff start
  approved by policy, then stopped by the server at its limit.
  Approved spec: [hi_server.md](specs/approved/hi_server.md).

### v0.11.1 — Say who approved once

- [x] Waiting on a request prints "Approved by …" once, then the start's
  progress, instead of repeating the approver on every line.

### v0.12.0 — Shadeform

- [x] Add a Shadeform driver through its REST API (`X-API-KEY`): one
  integration reaches GPUs from many clouds (Hyperstack, Massed Compute,
  Lambda, Scaleway, Paperspace, Vultr, and more). Each GPU type is listed
  once at its cheapest free on-demand offer, with the cloud and region;
  `h100@lambdalabs` picks a cloud.
- [x] Register the user's SSH key with Shadeform once, set Shadeform's own
  `auto_delete` at `--max` so machines stop even with the laptop off, and
  delete on `stop`.
- [x] Add `hi login shadeform`, and let `hi server provider add shadeform`
  manage it, including replacements for sold-out offers from other clouds.
- [x] Record an instance's start when it is created, not when it is ready.
- [x] Verify live: an A4000 on Hyperstack in Oslo, booted in 3.5 minutes,
  SSH as `shadeform`.

### v0.12.1 — One row per managed instance

- [x] With two managed providers, `hi compute ls` listed each managed
  instance under both; each provider now lists only its own.
- [x] Verify managed Shadeform live: a staff start approved by policy on
  gpu3, SSH to the machine, and a stop.

### v0.12.2 — RunPod Community Cloud

- [x] Add RunPod Community Cloud as an opt-in: `--gpu rtx-4090@community`
  (25–54% cheaper than Secure Cloud, still on-demand), listed with
  `hi compute hardware --on runpod --community`.
- [x] Warn that no API tokens, passwords, SSH private keys, or sensitive data
  may ever be put on a Community machine: before every start (even with
  `--yes`), on every `ssh`, `tunnel`, `logs`, and `serve`, on the Slack
  request, and in the agent skill.
- [x] Never move an approved Secure Cloud start onto Community Cloud when
  hardware is sold out; Community starts are replaced only on Community.

### v0.13.0 — Managed compute: live dashboard

- [x] Add `hi server live` for admins on the server box: running machines
  with cost and a bar towards each limit, waiting requests, budgets, and
  activity, updated every second; `a`, `d`, and `s` approve, deny, and stop.
- [x] Add `--wall`: read-only, initials and no reasons by default, fills the
  screen and rotates what doesn't fit, dims while reconnecting.
- [x] Run the wall in a tmux session as a separate `hi-wall` account that
  screens attach to read-only over SSH, set up by `sudo hi server wall`.
- [x] Add viewer devices (`hi server viewer add`), which may only watch, and
  `hi compute live` for users' own machines.
- [x] Report client activity (`ssh`, `tunnel`, `logs`, `serve`) to the
  dashboard, with command and instance names only.
- [x] Verify the wall live on gpu3 (2026-09-29): a screen attached over
  SSH saw the dashboard; a shell command and a port forward were refused.
  Approved spec: [hi_server.md](specs/approved/hi_server.md).

### v0.13.1 — A cleaner wall

- [x] On a wall, only people's names become initials: "stopped at its time
  limit" no longer reads "time L.".
- [x] The wall's tmux session hides the status bar.

### v0.14.0 — Managed compute: Slack App Home

- [x] Add an App Home dashboard: approvers see Now (with Stop and Stop
  all), Waiting (with Approve and Deny), This month, and Devices with their
  `hi` version, flagged when outdated or silent.
- [x] Let people link their Slack account with `/hi link <user>` and
  `hi connect slack <code>` from their own device; linked users see their
  own machines in App Home and can stop them.
- [x] Send linked users direct messages when their requests are approved,
  denied (with the reason), started, near their limit, or stopped.
- [x] Verify live after updating the Slack app's manifest (2026-09-29):
  Home tab, `/hi link`, and messages about a request.
  Approved spec: [hi_server.md](specs/approved/hi_server.md).

### v0.14.1 — Home says starting

- [x] The Home tab shows an approved request that is still starting as
  "approved, starting", not as waiting.

### v0.15.0 — Guided installer

- [x] Replace the fixed `hi install` run with a menu of checkboxes, each with
  a short description, that selects which tools to install. Unchecking an
  installed tool uninstalls it, so the same menu serves as both installer and
  uninstaller.
- [x] Install and remove named tools without a terminal with
  `hi install <tool>...`, `hi install --all`, and `hi uninstall <tool>...`.

### v0.16.0 — Project bootstrap

- [x] Add built-in templates under `templates/`, embedded in `hi`: a hidden
  `base` layer (agent instructions, `make check`, CI, secret scanning), and
  the well-known `python` (uv, ruff, pyrefly, pytest) and `web` (React and
  TypeScript on Vite, npm, Biome, Vitest) templates.
- [x] Add `hi init`, guided and direct, with `--list`, `--dry-run`, `--yes`,
  `--no-setup`, and `--github`, recording what it generated in
  `.hifin/template.json`.
- [x] Read a local source from `HI_TEMPLATES_DIR` for template authors.
- [x] CI generates every built-in template, runs its `make check`, and
  rejects internal names under `templates/`.
  Approved spec: [hi_init.md](specs/approved/hi_init.md).

Dependency: `uv` for `python`, Node.js with npm for `web`. Nothing
private or quant-related goes in the built-in templates.

### v0.17.0 — Private templates through `hi server`

- [x] Give the server an ed25519 key, store it on devices at `hi connect`,
  and sign template bundles with it.
- [x] Add `hi server templates add|remove|list|sync`: mirror a private
  repository with a read-only token, check every commit, fetch every 15
  minutes, and log and alert on changes.
- [x] Serve the catalog and signed bundles to enrolled devices, limited per
  group by `template_sources` in policy.
- [x] List and generate server templates in `hi init`, cached per commit,
  with server layers extending built-in ones.
- [x] Move the quant work into the private `acme/templates`: the
  `research` template with its backtest guards, and the private skills
  `time-series-validity` and `backtest-evaluation`. Layers can `remove`
  files they inherit.
- [x] The `data-access` skill (2026-10-12), once `hi data` settled data
  access: the team's data is its Hugging Face organizations, through `hi data`.
- [x] Verify live on vmserver (2026-10-01): the server signed and served
  `acme/templates` at 7362a3e, a laptop stored its key, and
  `hi init research` passed `make check`. The server reads GitHub with a
  fine-grained, read-only token for that one repository (the `acme` org
  has deploy keys turned off), and a new commit reached the laptop after
  `hi server templates sync`.
  Approved spec: [hi_server.md](specs/approved/hi_server.md#template-sources);
  approved spec: [hi_init.md](specs/approved/hi_init.md).

Dependency: the v0.16.0 layers and metadata; the open decisions
(backtest engine, data access, scheduling) are tracked in
`acme/templates`.

### v0.17.1 — Template syncs that can't hang

- [x] Every git command for template sources gives up after 2 minutes, or
  after 30 seconds below 1 KB/s, so a stuck fetch no longer blocks
  `hi server templates` behind it.

### v0.17.2 — Call it the private repo

- [x] `hi init`'s menu marks server templates `(private repo)` instead of
  the source's name.
- [x] Add `hi server templates rename`, which keeps a source's token and
  history; the firm's source is now called `private`.
- [x] Docs speak of private templates and the team, and the planned
  `firm-data` skill is now `data-access`.
- [x] v0.17.3: `hi init` forgets cached sources the server no longer
  offers, so a renamed source isn't listed twice when the server is
  unreachable.

### v0.17.3 — Forget withdrawn template sources

- [x] A device forgets cached template sources the server no longer offers.

### v0.18.0 — Templates that keep up

- [x] Update a repository to the current templates with `hi init --update`:
  unedited owned files and managed blocks are replaced, hand edits are
  conflicts, and changes to the project's own files go to `docs/upgrades/`
  for an agent.
- [x] Check it in CI with `--check`, which skips private layers there unless
  `--strict`.
- [x] Bring existing repositories under a template with `hi init --adopt`.
- [x] Add the built-in `service`, `ml`, and `pipeline` templates. `ml`
  takes PyTorch from a `cpu`, `cuda`, or `rocm` dependency group; `rocm` is
  AMD's gfx1151 build for Strix Halo.
- [x] `hi init` says when a newer `hi` brings newer built-in templates.
- [x] Train with the `rocm` group on a Strix Halo machine (v0.18.2,
  2026-10-01): `hi init ml` installed AMD's PyTorch 2.11 for gfx1151
  through `make sync`, `make check` passed, and `make train` ran on the
  Radeon 8060S.
  Approved spec: [hi_init.md](specs/approved/hi_init.md).

The `mobile` and `cli` templates are built when the first real project of
each type starts.

### v0.18.1 — Follow renamed sources

- [x] `hi init --update` follows a private source renamed with
  `hi server templates rename`: when the recorded source is gone and one
  current source has the same layers, it uses that one and records the new
  name.

### v0.18.2 — ml picks the PyTorch build

- [x] The `ml` template's `Makefile` picks `rocm` on a Strix Halo, `cuda`
  with an NVIDIA GPU, and `cpu` otherwise, and runs everything with that
  build; before, any `uv run` swapped the ROCm build back to the CPU one.
  `hi init ml` sets it up with `make sync`.

### v0.19.0 — `hi q`: a command from plain words

- [x] `hi q <prompt>` sends the prompt with a small, redacted context (OS,
  shell, folder listing, git state, recent history, piped input) and shows
  one proposed command to run, copy, explain, or cancel.
- [x] hi classifies each command itself (read-only, changes files,
  dangerous) by parsing it; dangerous commands need `yes` typed, and globs
  in `mv`, `cp`, and `rm` show what they match first.
- [x] `--print` for scripts, `--explain '<command>'`, `--no-context`, and
  `hi q --context` to see exactly what is sent.
- [x] Providers: OpenAI-compatible endpoints, the Anthropic API, and a
  signed-in Claude Code, found from flags, saved config, or the
  environment; otherwise a first-run menu (`hi q --setup`). `hi q --status`
  names the one in use. Claude Code was tested live with Haiku (about 6
  seconds an answer); the OpenAI-compatible and Anthropic clients only
  against fake servers so far.
- [x] A local log of commands that ran.
  Approved spec: [hi_q.md](specs/approved/hi_q.md).

### v0.19.1 — Words are always the question

- [x] `hi q`'s own actions are options (`--setup`, `--status`,
  `--context`), so `hi q status of the log file` asks the model instead of
  showing the status. Everything from the first word that doesn't start with
  a dash is the question; `--` ends the options.

### v0.19.2 — OpenRouter for hi q

- [x] OpenRouter in `hi q --setup` and from `OPENROUTER_API_KEY`: only
  models that call tools are listed, all of them (the list was cut at 300),
  with fast, cheap ones first.
- [x] Models that reject tools are asked for JSON instead.

### v0.20.0 — `hi q`: shell integration, tools, and chat

- [x] `hi shell-init bash|zsh`, added to the rc file by `hi q --setup` after
  asking: the shell's current history and last exit status, `hi q …` and
  `q …` lines quoted on Enter so `( ) * ?` need no quotes, commands that ran
  in the shell's history, `cd` and `export` run in the shell itself, and in
  zsh `e` puts the command on the prompt. Tested in bash 5.3 and zsh 5.9.
- [x] The last 100 lines of the tmux pane as context.
- [x] Tools: list, read, help, which, and read-only runs, so the model looks
  before it proposes; a failed command goes back to the model for a fix,
  up to three times.
- [x] `hi q` with no question opens a chat; `hi q -c` continues the last
  conversation.
- [x] `e` edits a proposed command before it runs.

### v0.20.1 — Keep the saved key

- [x] `hi q --setup` for the same provider keeps the saved key when Enter
  is pressed at the key prompt, and lists the model in use first.

### v0.20.2 — Answers in terminal styles

- [x] `hi q` shows the Markdown in answers as terminal styles: bold,
  coloured inline code and code blocks without fences, headings, bullets,
  quotes, and links with their address dimmed. Piped output keeps the
  Markdown. No new dependency.

### v0.21.0 — A team model through `hi server`

- [x] `hi server ai set|off|remove` stores the team's OpenRouter key on the
  server, and connected devices and agents use it through a signed
  pass-through endpoint, with any model and the server's default first.
- [x] `hi q` uses the connected server without setup, lists it first in
  `hi q --setup`, and falls back to a personal provider when the server
  can't be used.
- [x] Usage per user, device, and model, without prompts, in `hi server ai`
  and `hi server spend`.
  Tested live against OpenRouter through a local server. The production
  server runs v0.21.0 and serves the team's OpenRouter key since 2026-10-02.
  Approved spec: [hi_server_ai.md](specs/approved/hi_server_ai.md).

### v0.22.0 — `hi q`: project notes, team spend, and a local model

- [x] AI spend from `hi server ai` in `hi server live` and the Slack App
  Home (release 2 of [hi_server_ai.md](specs/approved/hi_server_ai.md)).
- [x] Project notes in `.hifin/q.md`: how to test, where the logs are, what
  not to run. `hi q` uses them only after the user allows them once per
  file content. This repository has its own.
- [x] A local model as the team's default: `hi server ai set --url …
  --no-key` for upstreams without a key. Tested on 2026-10-02 with
  Qwen 3.8 Flash Next on a Strix Halo machine: correct tool calls
  and commands in 4–14 seconds, against about 2 seconds for Haiku through
  OpenRouter. The production server still uses OpenRouter.

### v0.22.1 — `hi update` restarts the server

- [x] `hi update` finds a `hi server run` still running the replaced binary,
  also when nothing new was downloaded, and asks to restart its systemd
  service (`sudo systemctl restart`, or `systemctl --user` for a user
  service). `--restart` and `--no-restart` for scripts.

### v0.22.2 — Podman in `hi install`

- [x] `hi install podman`: rootless Podman with `crun`, `uidmap`, and
  `passt`, and a subordinate ID range for users without one. Tested on a
  Strix Halo on 2026-10-02: a rootless container with `--group-add keep-groups` sees
  the gfx1151 GPU through ROCm, which needs `crun` rather than Docker's
  `runc`. The first step towards `hi box`.

### v0.23.0 — `hi box`: local agent boxes

- [x] `hi box claude|codex [prompt]`, `shell`, and `run -- <command>`
  start a rootless container with the project, or a new git worktree of it,
  and nothing else from the home folder; with a prompt the agent runs on its
  own, without permission prompts.
- [x] No route out but hi's proxy, with `locked`, `dev`, and `open`
  presets, domains from `customizations.hi` in `devcontainer.json` after
  asking once, and `hi box allow`.
- [x] Claude Code's token is added at the proxy; the box only holds a
  placeholder. Codex's sign-in goes in for now.
- [x] `ls`, `attach`, `diff` (flagging files that run on the host), `stop`,
  and `rm`; `--gpu` for the Strix Halo; read-only git hooks and config.
- [x] The safe parts of `devcontainer.json`: `image`, `build.dockerfile`,
  `containerEnv`, and `postCreateCommand`.
  Tested on 2026-10-03: Claude Code and Codex with Docker, and Claude Code
  with rootless Podman on gpu1; `--gpu` with Podman on a Strix Halo (gfx1151).
  Approved spec: [hi_box.md](specs/approved/hi_box.md).

Still open from the container ideas, for later releases: one image on the
workstation and every provider (`hi compute run --image`), prebuilt project
images, pinned serving images
([hi_compute_serve_pinning.md](specs/ideas/hi_compute_serve_pinning.md)),
and image policy on the server. Podman arrived in `hi install` in v0.22.2.

### v0.23.1 — Remove every box at once

- [x] `hi box rm --all` lists every box and asks once; boxes with
  uncommitted work are kept unless `--force`, branches with commits are
  kept, and without a terminal it needs `--yes`.

### v0.24.0 — `hi data`: the team's Hugging Face datasets and models

- [x] `hi server data add <org>...` stores a read token per organization
  after checking it with the Hub; `list`, `test`, `remove`, and a menu.
- [x] A proxy under `/hf` passes only a repository's read calls on with the
  organization's token, so devices run the official `hf` with
  `HF_ENDPOINT` pointing to the server and a hi data token that lasts an
  hour. The Hugging Face token never reaches a device; file bytes come from
  the CDN and Xet storage directly.
- [x] `hi data` (a picker), `ls`, `info`, and `get`; `data` patterns per
  group in policy, everything when unset; token grants in the audit log,
  downloads in `data_usage.jsonl`.
  Tested on 2026-10-03 with `hf` 1.32.0 against the real Hub.
  Spec: [hi_data.md](specs/approved/hi_data.md).

### v0.24.1 — Search in `hi data`

- [x] `hi data`'s list has a search field: typing filters at once, every
  word must match (`gemma 27b`), and at most 15 rows show, with a count.
  Without a terminal it asks for words first and numbers only the matches.

### v0.24.2 — Buckets in `hi data`

- [x] `hi data` lists the organizations' buckets with their size and file
  count; `hi data get` syncs one with `hf buckets sync`, and `info` lists
  its largest files. The proxy passes a bucket's reads and refuses uploads,
  deletes, and settings. Tested with a public bucket through the proxy,
  and with a private 36 GB bucket from the team's server on 2026-10-03.

### v0.24.3 — Day-long data tokens, and `hi data` in the docs

- [x] A hi data token lasts a day instead of an hour, so long downloads
  don't stop when `hf` asks for its next Xet token; it still works only
  from its device, while the device and user are enrolled.
- [x] Laptops older than v0.24.2 don't see buckets, which they would try
  to download as models; counts say "1 bucket".
- [x] The guide (Download the team's data), README, website, llms.txt, and
  the agent skill cover `hi data`.

### v0.25.0 — `hi data` in code, projects, and boxes

- [x] `hi data run -- <command>` and `eval "$(hi data env)"`: `load_dataset`,
  `from_pretrained`, `hf_hub_download`, and `hf://` paths in pandas read
  the team's repositories directly. Tested with datasets 5.0.1 and pandas.
- [x] `hi data get` pins a branch or tag to its commit and records the
  download in the project's `.hifin/data.json`; `hi data get` with no name
  fetches everything recorded, and warns when a bucket changed since.
- [x] `hi box --data`: the box gets a placeholder token and hi's proxy adds
  a hi data token on the way to the server, and allows Hugging Face's
  download hosts. Tested with rootless Podman and a 548 MB Xet file.
- [x] The spec is approved: [hi_data.md](specs/approved/hi_data.md).

### v0.25.1 — The team's data on rented GPUs

- [x] `hi compute run --data <org>/<name>[/<pattern>]` downloads the team's
  data into `data/<name>` on the instance before the script starts. The
  instance can't reach the hi server, so the server hands out a signed
  link per file (about an hour, no token) and `hi` ships them in a wrapper
  that then runs the script. Tested with real links and a 548 MB file,
  and on a real Hugging Face job with 150 private files from the team.

### v0.25.2 — A clear message from an older server

- [x] `hi compute run --data` against a server older than v0.25.1 says to
  update the server, instead of "404 page not found".

### v0.26.0 — The team's data in cloud jobs, through `netbird expose`

- [x] The server opens a second listener with only the `hi data` proxy and
  publishes it with `netbird expose` while cloud runs need it, closing it
  when no run token is valid and nothing has called for 10 minutes.
- [x] Run tokens: for the repositories named with `--data`, until the
  run's time limit, accepted only through the public address.
- [x] `hi compute run --data` on Hugging Face Jobs uses it: the token goes
  as an encrypted job secret, there is no size limit or one-hour expiry,
  and the script can call `load_dataset` itself. Signed links remain for
  Colab and when the server can't expose. `hi server expose [stop]`.
  Tested on a real Hugging Face job through a server on vmserver.
  Spec: [hi_server_expose.md](specs/approved/hi_server_expose.md).

### v0.27.0 — `hi net expose`: a local service on a temporary public address

- [x] `hi net expose <port>` publishes a service on this machine with
  NetBird's reverse proxy, through a relay on the NetBird address so
  services on `localhost` work, with a request log.
- [x] Protected by a generated password by default; `--pin`, `--groups`
  (NetBird SSO), or `--public` instead. Ends after `--max` (default 1h, at
  most 24h) or on Ctrl+C.
- [x] `--detach` and `--json` for agents; `ls` and `stop`; each exposure in
  a connected hi server's audit log and live feed; the agent skill asks the
  user first and never goes `--public` without a yes.
  Tested on gpu1 with NetBird 0.74.4.
  Spec: [hi_net_expose.md](specs/approved/hi_net_expose.md). Later: TCP
  services and a `net_expose` group policy (release 2 of the spec).

### v0.27.1 — The agent skill knows `hi data` and `hi net expose`

- [x] The skill's description, which decides when agents load it, now names
  the team's data (`hi data`, `--data`) and `hi net expose`, and its
  introduction points to `hi data help` and `hi net expose help`. Refresh
  installed skills with `hi skill --global`, and `hi skill` in projects.

### v0.27.2 — Quieter `hi install`

- [x] Quiet pipx and the PATH hint when `~/.local/bin` is already on PATH.
- [x] `hi install node` skips npm's recommended packages.

### v0.28.0 — `hi agent`: agents get their own command

- [x] `hi agent [claude|codex] "<task>"` runs the agent in a box on a new
  worktree and waits for one report, the same for every agent: status,
  exit status, final message, its own summary block, session ID, tokens
  where the agent gives them, and the changed files from git. Without a
  name, the first agent installed and signed in.
- [x] `--json`, `--detach`, and `hi agent wait <name>`; exit 1 when the
  agent failed. `hi agent claude|codex` without a task is an interactive
  session in a box.
- [x] `hi box` is now for any code: `hi box claude|codex` and `hi box token`
  moved to `hi agent`, and print a pointer. The `locked` preset allows
  nothing; an agent's own hosts come with the agent.
- [x] The guide's new page, the agent skill, the website, and `llms.txt`.
  Tested on 2026-10-07 on gpu1 with rootless Podman, Claude Code, and Codex.
  Spec: [hi_agent.md](specs/approved/hi_agent.md), release 1.

### v0.29.0 — The team's data on every cloud machine

- [x] `hi compute up --data <org>/<name>` for RunPod and Shadeform: the
  device gets a run token for the machine's lifetime before it is created,
  and once it is up writes `HF_ENDPOINT` and the token into
  `~/.hi/data.env` over SSH, which the machine's shells load; so
  `hf download` and `load_dataset` work there, and the token never shows
  in the provider's console. The same through a managed provider, after
  approval; `--no-wait` and Community Cloud refuse `--data`.
  Spec: [hi_server_expose.md, Cloud machines](specs/approved/hi_server_expose.md#cloud-machines) and
  [Releases](specs/approved/hi_server_expose.md#releases) (2).
  Tested on 2026-10-07 on RunPod (RTX 2000 Ada) through vmserver:
  `hf download` and `load_dataset` of acme/bars-1d, and a refusal for a
  repository not named.

### v0.29.1 — Tasks from markdown files

- [x] Task files: `hi agent brief.md`, `-` for stdin, and `--task-file`;
  the task goes to the agent on stdin, and the report has `task_file`.
  Tested on 2026-10-07 in rootless Podman: Claude Code from an uncommitted
  brief; Codex got its task on stdin, but its sign-in had been spent (below).
  Spec: [hi_agent_bundles.md, Task files](specs/approved/hi_agent_bundles.md#task-files-release-1).
- [x] A Codex sign-in refreshed in a box is copied back to
  `~/.codex/auth.json` when the run ends or the box is removed; before, the
  box spent the one-time refresh token and Codex on the machine stopped
  working.

### v0.29.2 — `hi agent` in folders without git

- [x] Folders without git: the agent works in place, and the report's
  changed files come from the folder's files before and after; not in the
  home folder or above it. Tested on 2026-10-07 with Claude Code and Codex.
  Spec: [hi_agent_bundles.md, Folders](specs/approved/hi_agent_bundles.md#folders-that-arent-git-repositories-release-1).

### v0.30.0 — `hi skill` with skills.sh

- [x] `hi skills` in a terminal: search skills.sh as you type, browse
  suggestions, see a skill's description, license, and audits, and pick
  several to install; `u` updates and `x` removes. Without a terminal,
  `hi skill` still writes the hi skill.
- [x] `hi skill find`, `add`, `ls`, `show`, `update` (`--check`), and `rm`:
  skills from GitHub, any git repository, or a folder, at a recorded commit,
  in `.agents/skills` linked from `.claude/skills`, and in the
  `skills-lock.json` that `npx skills` uses, with the commit added.
- [x] skills.sh's audits on find, add, show, and update; a `high` or
  `critical` rating needs a yes or `--accept-risk`; no install telemetry,
  and `DO_NOT_TRACK` turns off searches and audits.
  Tested on 2026-10-07 against skills.sh and GitHub, and the selector in a
  real terminal.
  Spec: [hi_skills_sh.md](specs/approved/hi_skills_sh.md), release 1.

### v0.30.1 — Bundles from skills.sh

- [x] `bundles/web.json`, `office.json`, and `data.json` list skills from
  skills.sh by source and commit, with the packages each needs:
  `agent-browser`; Anthropic's `docx`, `xlsx`, `pptx`, and `pdf`; DuckDB's
  `query`, `read-file`, and `convert-file`, and `data-visualization`.
- [x] `hi skill update --bundles` (`--check`, a bundle or skill name)
  shows each change, new mentions, and audits, asks, and rewrites the
  bundle files; bundle files with unknown keys or unpinned packages are
  refused.
- [x] The ten hand-written skills are removed, and what `hi-data` added is
  in the `hi` skill's "Team data".
- [x] `hi skills` highlights like the other menus.
  Pinned on 2026-10-08 against the real repositories and skills.sh.
  Spec: [hi_skills_sh.md](specs/approved/hi_skills_sh.md), release 2.

### v0.30.2 — Finish the team's data on every cloud machine

- [x] `hi server expose revoke <run>` ends one run's token now; the server
  keeps the run until its tokens would have expired and refuses it new
  ones. `hi server expose` lists the runs with run tokens.
  Spec: [hi_server_expose.md, Run tokens](specs/approved/hi_server_expose.md#run-tokens).
- [x] "1 file", not "1 files", in `hi compute run --data`'s output, on
  the instance, and in `hi data info`.
- [x] The `hi server data` menu, tried in a real terminal against a running
  server: add, test, and remove an organization. It now shows whose token
  each organization uses in `list`, names a `hf auth login` sign-in and
  warns about it, and doesn't print each result twice.
- [x] [hi_server_expose.md](specs/approved/hi_server_expose.md) approved.
  Tested on 2026-10-08.

### v0.31.0 — Bundles in `hi agent`

- [x] `hi agent --bundle web,office` (and `hi box --bundle`): the bundles'
  skills, pinned to their commits, go in the box's home with the `hi`
  skill, and the box runs on `hi-agent:<hash>`, built once from the
  skills' needs on the box's base image and reused.
- [x] The network the skills need is shown with each reason and asked
  about; without a terminal it needs `--network` or `--allow`. `--data`
  with an open network is refused.
- [x] Bundles from hi, the team's template sources (which may name their
  own `skills/`), and `~/.local/share/hi/bundles`; `hi bundle ls`, `show`,
  and `prune`.
- [x] Front matter in briefs: `agent`, `bundles`, `network`, `allow`,
  `data`, `gpu`; what widens the box is asked about, or left out without a
  terminal.
- [x] The report's `bundles`, `skills`, and `image`.
  Tested on 2026-10-08 with rootless Podman: the `web` image (2.8 GB)
  built once, then started from the cache in a second; Claude Code browsed
  with `agent-browser` in an empty folder from a brief with front matter;
  Codex found the `data` bundle's skills in `~/.agents/skills` and used
  DuckDB; every tool in the `office` image checked.
  Spec: [hi_agent_bundles.md](specs/approved/hi_agent_bundles.md), release 2.

### v0.31.1 — Bundles in devcontainer.json

- [x] `customizations.hi.bundles` in a project's `devcontainer.json` gives
  every box and agent there those bundles; `--bundle` adds more.
- [x] `hi skill update` asks "Use it anyway?" about a risky skill, not
  "Add it anyway?".

### v0.31.2 — Screenshots with every image

- [x] The `web` bundle's Chrome doesn't say it's headless: it gives a
  normal Chrome's user agent, not `HeadlessChrome`, and
  `navigator.webdriver` is false. Some CDNs refuse headless Chrome;
  a site's images behind such a CDN were broken in screenshots and now
  load.
- [x] The `hi` skill tells agents to scroll before a full-page screenshot,
  so lazy images load, and to open the PNG to check it.

### v0.31.3 — timg in the terminal tools

- [x] `hi install terminal` also installs
  [timg](https://github.com/hzeller/timg) from Ubuntu, which shows images
  and videos in the terminal; `hi uninstall terminal` removes it too.

### v0.31.4 — See that an agent is working

- [x] While `hi agent` and `hi agent wait` wait, one line shows a red
  scanner, the time so far, tokens in and out, the steps taken, and the
  latest step, read from the agent's session log in the box's home
  folder, for Claude Code and Codex alike. Ctrl+C clears it and says how
  to wait again.

### v0.31.5 — Stats for each agent run

- [x] The report ends with how long the run took, its steps, tokens in
  (and how many were cached) and out, the model, and for Claude Code its
  cost at API prices; `--json` gives `seconds`, `steps`, `model`,
  `tokens.cached`, and `cost_usd`. Codex's tokens come from its session
  log, so its runs have them too.

### v0.31.6 — The agent's model

- [x] `hi agent --model <model>` and `model:` in a brief's front matter.
  Without them, the box uses the model in your own Claude Code or Codex
  settings, else `opus` for Claude Code: with only a placeholder token in
  the box, Claude Code can't see the plan and chose Sonnet. The box's first
  line names the model.

### v0.32.0 — Hermes Agent

- [x] `hi install hermes` runs Nous Research's installer without its setup
  wizard; `hi uninstall hermes` removes the program and keeps `~/.hermes`.
- [x] `hi agent hermes`: Hermes in a box, from your install mounted
  read-only, on OpenRouter with your model. The key stays outside the box:
  Hermes gets a placeholder and the proxy as a custom endpoint, and the
  proxy reads only `OPENROUTER_API_KEY` from `~/.hermes/.env`. The live
  line, the report, and its stats come from Hermes' `state.db`.
  Tested on 2026-10-08 with Hermes Agent v0.21.2 and
  `google/gemini-3.8-flash`: tasks of one and four steps finished, and the
  key was in no file or variable of the box.

### v0.33.0 — `hi agent best-of`

- [x] `hi agent best-of <n> "<task>"` runs the same task in 2 to 8 boxes
  at once, with `--agents claude,codex` taken in turn. hi runs the check
  (`make check`, or `--check`) in each box after its agent ends, kills
  what the agent left running first, and keeps `--max` per agent. A table
  ranks the boxes by the check, flagged files, and diff size; `keep`
  keeps one and removes the others with their branches; `ls`, `show`,
  `rm`. No judge yet. Spec:
  [hi_agent_best_of.md](specs/approved/hi_agent_best_of.md) (release 1).
  Tested on 2026-10-08 with two Claude Code boxes.
- [x] Rounds, in the style of autoresearch: `--score "<cmd>" --lower|--higher`
  measures your last commit, then runs `--rounds n|forever` rounds, each
  from the best so far. hi scores each box itself and alone commits a result
  that beats the best, one commit per gain on `best-of/<run>/best`; agents
  see earlier attempts in the next round's task. `--edit` disqualifies
  results that touch other files; `--for`, `--budget`, `--patience`,
  `--min-gain`. The rounds run in their own process: `watch` (q leaves,
  the run goes on), `stop [--now]`, `resume`. With `--gpu`, boxes are scored
  one at a time. Spec: [hi_agent_best_of.md, Rounds](specs/approved/hi_agent_best_of.md#rounds) (release 2).

### v0.34.0 — Autoresearch templates

- [x] `hi init autoresearch-ml`, and a quant template now in the private
  repo: projects shaped for `hi agent best-of` rounds, with a fixed and tested evaluation,
  one file agents change, frozen data, a holdout outside the repository,
  and a box image built from `uv.lock` so boxes run offline. Tested from
  `hi init` to a score in a locked box, and through a real round. Spec: [hi_init.md](specs/approved/hi_init.md#built-in-template-types),
  [hi_agent_best_of.md](specs/approved/hi_agent_best_of.md#templates-and-the-guide-2026-10-08).
- [x] Project images rebuild when a file the Dockerfile copies, or a
  `build.args` value, changes.
- [x] The guide's Autoresearch section, with simple and advanced examples.

### v0.35.0 — Results of a run

- [x] `hi agent best-of --then "<command>"` runs a command on this machine,
  in the project, when the rounds end for any reason, with `HI_BEST_OF_RUN`
  set. hi keeps every attempt's files under `refs/best-of/<run>/`, and
  `ls --json` lists the runs.
- [x] The quant template's results: every attempt re-run into Parquet and
  an offline report (private repo since v0.36.3).

### v0.36.0 — A research suite for the quant template

- [x] Robustness checks, scores that must hold, regimes, capacity, a fuller
  backtester, and a report that records decisions, for the quant
  template. Tracked in the private repo with the template since v0.36.3.

### v0.36.1 — Report layout, excess returns, and Makefile notes

- [x] The quant template's report layout (private repo).
- [x] `hi init --update` notes template changes outside a managed file's hi
  block, such as a new Makefile target, in `docs/upgrades`.

### v0.36.2 — Live tokens, how agents are paid for, a model per agent

- [x] `hi agent best-of watch` and `show` read the running boxes' session
  logs: tokens in and out, steps and the latest step for each box, and the
  round's tokens so far.
- [x] The dollars are labelled as what they are: Claude Code's own cost at
  API prices, which on a subscription is usage, not a bill. hi reads each
  agent's sign-in (a Claude plan and tier, a ChatGPT plan or an OpenAI API
  key, OpenRouter for Hermes), shows it per box, and splits billed dollars
  from subscription usage.
- [x] `--agents` takes a model per agent, such as
  `hermes:qwen/qwen3.8-max-0902`, and refuses more agents than boxes.
- [x] The quant template's results print their progress (private repo).

### v0.36.3 — The quant template moves to the private repo

- [x] `autoresearch-quant` is no longer built into hi; it is in
  `acme/templates` and reaches connected devices through `hi server`,
  with its tutorial, run b-3 and its specification. The public guide and
  docs no longer describe it, and its tutorial's address redirects.
- [x] `hi init --update` follows a layer that left the built-ins to the
  one server source that has it, so projects made from the built-in
  template keep updating.

### v0.37.0 — `hi team`: a virtual team in a Slack channel

- [x] `hi team new`: a step-by-step setup that prints the team's Slack app
  manifest, checks both tokens and the channel, and makes the team's
  folder, a git repository (new or cloned), and the lead's `SOUL.md`;
  `--from <file.json>` without a terminal.
- [x] `hi team up` and `down`: a systemd user service runs the lead, Hermes'
  Slack gateway, in a box that reaches any site through the proxy, in one channel,
  without direct messages; `ls`, `status`, `logs`, `manifest`.
- [x] The broker: the lead's `hi team task`, `review`, `wait`, `merge`, and
  `stop` start members as `hi agent` on the host, and a merge needs a
  review that approved the task's latest commit.
- [x] `hi agent --from <commit>` starts a worktree from a branch.
- [x] Hermes in a box no longer installs its dependencies again for each
  home folder (`HERMES_DISABLE_LAZY_INSTALLS`).
  Tested on 2026-10-10 on gpu1: the lead's box with Hermes
  v0.21.6, a task by Claude Code, a review by Codex, and the merge.
- [x] A team's folder is `./team-<name>` where it was made (or `--dir`),
  found by name through a link; `hi team up <folder>` takes a moved or
  copied one. The bot is `team-<name>`.
- [x] Members reach any site by default (`--network open`); `network` in
  team.json narrows one.
  Approved spec: [hi_app.md](specs/approved/hi_app.md).

### v0.37.1 — `hi team new` checks each answer as it's given

- [x] Tokens, the channel, the owners, and the members are checked as they
  are given, and asked again in a terminal, so one wrong answer no longer
  ends the setup.
- [x] The marker a terminal sends after a paste no longer lands in the next
  answer (a pasted token with a line break left `\x1b[201~` in front of
  the channel ID).
- [x] A repository given as a folder on this machine is cloned, and the
  team doesn't push merges back into it; its owner pulls from the team.

### v0.37.2 — A team's log once, and followed

- [x] `hi team logs` shows each line once and only what the team prints,
  without Podman's events or its log driver's copy; `-f` follows it.
  Verified live on 2026-10-10 on gpu1: the lead answered in its Slack
  channel.

### v0.37.3 — Team leads in `hi box ls`

- [x] `hi box ls` lists the team leads' running boxes after your own, with
  their team, channel, and folder, and points to `hi team` for them.

### v0.38.0 — Previews of a team's work

- [x] The lead's `hi team preview [<task>]` runs the project in an app box
  on the host (`make run` or `npm start`, on `$PORT`, published to
  localhost only) and puts it on a temporary password-protected address
  with `hi net expose`; the lead posts it. `hi team preview stop` ends it.
  Verified on 2026-10-10 on gpu1 with team test's world clock.
- [x] New team repositories ask for a `make run` on `$PORT`, and the lead's
  instructions say to share a preview instead of telling people to run
  commands.
- [x] The lead's own edits to its hi-team skill survive restarts; a new hi
  replaces them only when its own text changed, and keeps them as
  `SKILL.md.lead`.

### v0.38.1 — No stray terminal replies; previews outlive restarts

- [x] hi no longer asks the terminal for its background colour at start,
  in every command. Terminals that answered late left the reply, such as
  `^[[34;1R`, in the shell. Bubble Tea v1 asks in its `init`, so hi builds
  with a copy without it (`third_party/bubbletea`, until v2) and assumes a
  dark background unless `COLORFGBG` says otherwise.
- [x] A team's previews and member boxes run in systemd scopes of their
  own, so restarting the team (`hi team up`) no longer stops them, and the
  service signals only `hi team __serve`, which stops the lead cleanly.

### v0.39.0 — A team's project on GitHub, with its specs

- [x] `hi team new` can put a new project on GitHub: give `owner/name`, and
  hi creates a private repository with the machine's `gh` sign-in.
  `hi team github <team> <owner/repo>` does the same for an existing team,
  or connects an empty repository. The broker pushes every merge from the
  host; no GitHub credential enters a box.
- [x] The lead's specs live in the project, `docs/specs`, writable at its
  /team/specs; the broker commits them when a task starts and before a
  merge, so members' branches start with them and they go to GitHub with
  the code. A team's earlier `specs/` moves in on its next start, its
  briefs to the lead's home folder.

### v0.40.0 — A team lead that answers when asked, and hears everything

- [x] The lead answers only when someone @-mentions it, even in its own
  threads, so people can talk among themselves in the channel.
- [x] hi keeps the channel's log in the team's `channel/` folder: every
  message, thread replies up to two weeks old, and shared files up to
  50 MB, read with the bot's token from the host every two minutes.
  `hi team channel <name> [--since 2h]` shows it; in its box the lead runs
  `hi team channel`.
- [x] The lead's `channel-watch` job reads what's new every 15 minutes and
  keeps what matters in its memory, without posting; with nothing new it
  makes no model call.
- [x] A merge keeps the lead's `docs/specs` as the lead left them: a
  member's changes to them are left out, and the lead is told. Briefs say
  the specs are the lead's. This ends Hermes' "File-mutation verifier"
  warnings in the channel after a merge changed a spec under the lead.
  Verified on 2026-10-11 on gpu1 with team test: 43 messages and an image
  logged, and the job saved a note to the lead's memory.

### v0.41.0 — A team lead with long-term memory, and no restart notices

- [x] The lead's long-term memory is Hindsight: a server in a container of
  its own on the team's network, its database in the team's `memory/`
  folder, its model calls through the team's proxy, and Hermes' hindsight
  plugin in the lead with a memory bank per team. The plugin is the one
  Hermes' catalog pins; its client library is installed once per machine
  and mounted read-only. `"memory": "off"` in `team.json` leaves it out.
  Verified on 2026-10-11 on gpu1 with team test: a turn of the lead was
  retained as facts and recalled by meaning.
- [x] The lead no longer posts "Hermes is shutting down" or "back online"
  in the channel when the team restarts.

### v0.42.0 — Preview links that open without a password

- [x] `hi net expose --link` puts the key in the link: hi's relay lets in a
  request with the key (from the link, its cookie, or a Bearer header) and
  answers anything else with a page asking for the link. The link's key
  becomes a cookie until the address ends, and the browser moves on to
  the address without it.
- [x] A team's previews use it: the lead posts one link, and the people
  open it, with no password to copy.
  Verified on 2026-10-11 on gpu1 through NetBird: 401 without the key, 303
  and the cookie with the link, then the app.

### v0.43.0 — A team that waits for your yes

- [x] New work starts only after one of the people says yes: the broker
  refuses a new task unless the lead names the approving message, a reply
  from an owner or asker after the lead's question in the same thread,
  checked against the channel's log. Continuing a task needs none; a
  small fix may start with `--small`, and the broker tells the channel.
  `hi team channel --ids` shows each message's id.
- [x] Hindsight's "recalled N memories" and "saving to memory" lines no
  longer appear in the channel.

### v0.44.0 — Pick the team to start from a list

- [x] `hi team up` without a name shows the teams on this machine, whether
  each is up, and its channel; the one you choose starts, or restarts.

### v0.45.0 — Dev and production for a team

- [x] Merges go to dev (`main`); production is a `production` branch that
  moves only on an owner's yes: `hi team release --approval <id> --notes
  <file>` makes dev's latest the next version (v1, v2, ..., tagged
  `release-<n>`), and `hi team release v2` puts production back on an
  earlier one. Each move is posted in the channel itself, with the notes.
- [x] `hi team discard <task>` drops an idea that isn't merged, with its
  follow-ups, reviews, boxes, and branches; `hi team discard dev` sets dev's
  code back to production's, as a commit that keeps the specs, and is
  posted in the channel.
- [x] At most five ideas wait unmerged; a sixth task is refused until one
  is merged or discarded.
- [x] `hi team versions`, `hi team status`, merges, and previews name the
  version: "production v3", "dev, v3 + 2 changes".

### v0.46.0 — Members get what the people gave

- [x] A team member's box gets the task's files at `/box/files`
  (read-only, `hi agent --files <folder>`): the files shared in the thread
  the work was approved in, and what the lead attaches with `hi team task
  --attach <file>`. The brief quotes that thread with its links and says
  what each file is. Follow-ups and reviews get the same files.
- [x] A lead's scheduled messages are posted as they are, without Hermes'
  "Cronjob Response" heading and job footer.

### v0.47.0 — Remove a team

- [x] `hi team rm [<name>]` stops a team and removes it from the machine:
  its systemd service, its name in the teams folder, its containers and
  members' boxes, and its folder. It asks first (`--yes` without a
  terminal); `--keep-folder` keeps the folder for `hi team up <folder>`.

### v0.48.0 — The lead is @<name>

- [x] A new team's Slack app is named after the team, so people write
  `@payments` instead of `@team-payments`.

### v0.49.0 — Reviews in the broker, and a lead's notes that last

- [x] The broker runs a task's review rounds: when a review asks for
  changes, the coder gets the notes on the same branch and is reviewed
  again, up to three reviews. The lead hears once: approved, or changes
  still needed.
- [x] A review reads the lead's current specs, and a follow-up merges the
  team's branch first when its specs moved.
- [x] The lead keeps what it learns in a `hi-team-notes` skill that hi never
  rewrites; paragraphs a lead added to a replaced `hi-team` skill move there.
- [x] `hi team up` brings an existing lead's SOUL.md up to date, keeping the
  lead's and the owners' edits.

### v0.50.0 — Links that keep working

- [x] A team has two addresses, each a `hi net expose --follow` on a port
  file: a preview keeps its link across merges, and production follows the
  production branch, renewed before its day ends.
- [x] One channel message keeps production's current link, and release
  announcements link to it.

### v0.51.0 — Check the Slack app's scopes

- [x] `hi team new` refuses a Slack token that lacks the scopes the lead
  needs, such as `files:read`, and `hi team up` warns, naming the scopes to
  add.

### v0.51.1 — Templates in `project_templates/`

- [x] A template source keeps its layers in `project_templates/<layer>/`,
  beside `skills/` and `docs/`; layers at the top still load. The private
  repo's `research` and `autoresearch-quant` moved there.
  Approved spec: [hi_init.md](specs/approved/hi_init.md#layout-of-a-source).

### v0.52.0 — Keep only gains that hold: `best-of --validate`

- [x] `hi agent best-of --validate "<command>" --validate-data <dir>
  --validate-slack <n>`: after each round, hi scores every good box's
  result on data agents never see, in a container of its own (the gains'
  tip plus only the box's `--edit` files, no network, no `.git`, the data
  read-only at `/box/data`), and keeps the winner only if its validation
  is no worse than the best's by more than the slack; otherwise the round
  is `rejected`. The baseline is validated first. Numbers stay out of
  tasks, commits, and attempt refs; `watch` and `show` have them.
- [x] `autoresearch-ml` splits its text four ways and gates every gain on
  `../<folder>-validation` with `make validate`.
- [x] The guide: [Keep only gains that hold](https://hi5.sh/guide/autoresearch/validation/).
  Approved spec: [hi_agent_best_of_validate.md](specs/approved/hi_agent_best_of_validate.md)
  (release 1; folds are release 2).

### v0.52.1 — The validation gate can't slide

- [x] `--validate` compares each winner with the highest validation number
  so far (the baseline's or any kept version's), not the latest kept one's,
  so validation never ends more than `--validate-slack` below its best
  point. In v0.52.0 every kept round could lose up to the slack, and the
  losses added up; run b-5 showed it. `run.json` keeps the mark as
  `peak_validation`; a run started on v0.52.0 and resumed starts the mark
  at its latest kept number.

### v0.52.2 — An app knows its own link; scheduled posts are the lead's

- [x] An app box gets its slot's current link in a read-only file,
  `$HI_PUBLIC_URL_FILE` (`/hi/address`), which hi rewrites when the link
  changes each day. A link written into the project went stale the next
  day.
- [x] The `hi-team` skill says the app box holds no credentials, keys and
  tokens never go in a brief or the code, and a scheduled channel post is
  a lead's `no_agent` cron script that builds the message from
  production's code. Team bulletin's app scheduled its own 06:00 Slack post,
  which could never be sent from a box without a token.

### v0.53.0 — A team's keys and settings

- [x] `hi team new` asks for an OpenRouter key of the team's own (Enter
  keeps this machine's); `hi team key <name> openrouter [--unset]` sets it
  later. The lead's proxy takes it first, and no box holds it.
- [x] An app box (preview, production) calls models at
  `$OPENROUTER_BASE_URL` with a placeholder key: hi relays the calls to
  the broker's models socket, which puts the team's key on them.
- [x] `hi team env <name> KEY=VALUE`: settings that app boxes get as
  environment variables, and nobody else; the lead lists their names.
  Production starts again on the same link when they change.
- [x] The `hi-team` skill: the app's models and settings, and a key offered
  in the channel is sent to `hi team env` instead of a brief. Team bulletin's
  OpenRouter key went from Slack into four briefs and the code.
  Approved spec: [hi_app_keys.md](specs/approved/hi_app_keys.md).

### v0.53.1 — The start-up summary shows `--min-gain`

- [x] `hi agent best-of`'s summary before it starts says that a result is
  kept only if it beats the best by more than `--min-gain`, when one is set.

### v0.54.0 — Folds: a validation window that stays fresh

- [x] `hi agent best-of --folds <n> --fold "<command>" [--fold-every <k>]`:
  the validation window walks forward through n folds. When a fold ends
  (after k rounds, or when `--patience` runs out), hi runs `--fold` in a
  worktree of the gains' tip with `HI_FOLD` set, commits what it changed
  as `best-of <run> fold <n>`, and scores and validates the tip again as
  the new baseline. A fold that touches `--edit` files stops the run.
  Agents see a `fold` row with the new score, never its validation.
- [x] `autoresearch-ml`: `make data FOLDS=3`, `make fold`, and
  `make loop FOLDS=3 FOLD_EVERY=10`; the last fold is the usual split.
- [x] The guide: [Folds](https://hi5.sh/guide/autoresearch/validation/#folds-a-window-that-stays-fresh).
  Approved spec: [hi_agent_best_of_validate.md](specs/approved/hi_agent_best_of_validate.md#expanding-window-release-2)
  (release 2).

### v0.54.1 — "fold 2's baseline" in the view

- [x] `hi agent best-of watch` says the best is "fold 2's baseline", not
  "the fold 2's baseline".

### v0.55.0 — Snapshots and restore for a team

- [x] `hi team snapshot`, `snapshots`, and `restore`: restic snapshots of
  a team's folder (the lead's memory, the tasks, the channel's log,
  `versions.json`, production's data, and the code), without
  `secrets.json` or `run/`. The team keeps running: the broker holds its
  locks and pauses the lead, Hindsight, and production for about a second.
  Taken daily by a systemd timer (7 daily, 4 weekly, 6 monthly kept, and
  every pre-release one), before every release, and by hand. A restore
  asks, stops the team, snapshots how things are first, and keeps the
  settings and, without `--code`, the code.
- [x] `hi team backups`: copy every snapshot to an S3-compatible bucket
  (`--offsite`, `--region`), change how many are kept (`--keep`), and print
  the key (`--show-key`). Failures reach the owners in the channel and
  `hi team status`.
- [x] An app box keeps its data in `$HI_DATA_DIR` (`/data`): production's
  is the team's `app/`, which outlives releases; a preview's is its own.
  Team bulletin's app lost what it wrote at every release.
- [x] `hi install restic`.
  Approved spec: [hi_app_snapshots.md](specs/approved/hi_app_snapshots.md).

### v0.56.0 — Roll production back with its data

- [x] `hi team rollback v2 --approval <id>` (the lead, with an owner's
  yes) and `hi team rollback <name> v2` (on the machine): production back
  on v2's code with its data as v2 left it, from the snapshot taken when
  production moved off v2. What was entered since is set aside in a
  snapshot, and rolling forward puts it back; `--code-only` keeps the data.
  The lead's memory, the tasks, and the channel's log stay.
- [x] Each move of production records the versions it went between and the
  snapshot taken just before.
- [x] The broker has a second socket for the machine, which no box mounts;
  `hi team snapshot` and `hi team rollback` use it.
  Approved spec: [hi_app_snapshots.md, Rollback](specs/approved/hi_app_snapshots.md#rollback-release-2).

### v0.57.0 — Talk to the lead from the app

- [x] Every page of a team's preview and production has the helper: a
  button that opens a chat with the lead beside the page. hi net expose
  adds its script to each page load (`--inject`, `--inject-if`) and serves
  `/__hi/` from the team's service (`--route`), so it works with any
  framework and the app holds none of it.
- [x] The lead answers through Hermes' API server in its box, a
  conversation per chat, streamed; `hi team __leadapi` relays it to the
  team's service. hi copies each chat into a thread in the channel, and
  the lead's channel-watch leaves those copies out.
- [x] A yes in the chat approves work (`--approval w-3.4`), and the brief
  gets the chat; releases, rollbacks, and production's helper still need
  an owner's yes in Slack.
- [x] `hi team helper`: on in preview and production by default; the lead
  turns the preview's off when asked, and production's with an owner's
  yes; `hi team helper <name> production off` on the machine.
  Approved spec: [hi_app_helper.md](specs/approved/hi_app_helper.md) (slice 1).

### v0.58.0 — Point at what you mean

- [x] Select mode in the helper: the target button (or `Alt+S`) outlines
  the element under the pointer, `Alt+↑` and `Alt+↓` widen and narrow it, a
  click adds it to the message as a chip, Shift-click adds more; the app
  sees none of those clicks. On touch screens, tap and "Use this".
- [x] Each element reaches the lead as a reference: a selector (finder,
  vendored, without Tailwind's utility classes), its text, attributes,
  HTML, ancestors, nearest heading and label, box and colors, and the
  source file when a Vue, Svelte, or React development build gives it
  away. The Slack thread lists them, and a task's brief gets them with the
  chat. Open shadow roots work; iframes don't.
- [x] The helper's script has a fixed URL with an ETag, so a new hi's
  helper reaches pages on their next load, without new links.
  Approved spec: [hi_app_helper.md](specs/approved/hi_app_helper.md#select-mode) (slice 2).

### v0.58.1 — Alt+S from anywhere on the page

- [x] `Alt+S` starts and stops select mode wherever the focus is, the
  panel open or not; it worked only while typing in the panel.

### v0.59.0 — Show it, and hear back

- [x] Files in the helper's chat: paste a screenshot, drop files on the
  panel, or use the paperclip, up to 6 a message. The lead's model sees
  the pictures; every file is in `/team/web` in its box, in the chat's
  Slack thread, and in the files of work approved in the chat.
- [x] A picture of each element pointed at in select mode (modern-screenshot,
  vendored, loaded the first time), a small one with what is around it.
- [x] `hi team web post <chat>`: the lead tells a chat something after its
  answer, such as that the work is ready to try. The panel shows it at
  once, or a dot and a preview on the button; `hi team web` and
  `hi team web show` list and read the chats.
  Approved spec: [hi_app_helper.md](specs/approved/hi_app_helper.md#files-and-pictures) (slice 3).

### v0.59.1 — The lead is working

- [x] The helper shows a spinner and how long the lead has been at it
  from the moment a message is sent; since v0.59.0 the "is answering" line
  disappeared until the first words came, so the chat looked stuck.

### v0.60.0 — Signed in with /hi

- [x] Anyone with the app's link gets help and feedback, not the lead.
  Ask: hi answers how the app works from its guide, HELP.md, through the
  lead's model with no tools, within daily limits. Feedback: posted in the
  channel as "Feedback f-12", with a picture of the page, what was
  pointed at, and files; the lead does it only when asked, with a yes.
- [x] `/hi` in the channel DMs the person their private links (a Hermes
  plugin in the lead's home), and with them the helper is their chat with
  the lead, checked through Slack. The relay keeps the key in a cookie
  only `/__hi/` gets; keys last 14 days, and the DM is updated when an
  address changes. The manifest gains `/hi`, `commands`, and `im:write`.
- [x] `hi team web questions` and `hi team web link`; feedback in
  `hi team web` and `hi team web show f-12`.
  Approved spec: [hi_app_helper_signin.md](specs/approved/hi_app_helper_signin.md).

### v0.61.0 — Bun, and a box that can build the web template

- [x] The base image has Node.js 24 LTS from nodejs.org, checked against
  pinned sums, in place of Ubuntu 24.04's Node.js 18, which Vite and
  Vitest refuse; the `web` template's `make check` couldn't pass in a box.
- [x] Bun in the base image and as `hi install bun`, the latest release,
  checked against its sums. `hi init` says which `hi install` a missing
  setup tool needs.
- [x] The `web` template installs with Bun (`bun.lock`, a 3-day
  `minimumReleaseAge`) and type-checks with `bun check`; Vite, Vitest, and
  Biome run as before. `make check` asks an older project to move from
  `package-lock.json`.
- [x] A team's preview starts a project with a `bun.lock` with `bun install
  --frozen-lockfile && bun run start`.
  Approved spec: [hi_bun.md](specs/approved/hi_bun.md) (slice 1).

### v0.61.1 — A command per team

- [x] Each team's command is `/hi-<team>` (`/hi-timmai`), in the manifest
  and the plugin: Slack gives a command two apps in a workspace share to
  the one installed last, so `/hi` reached whichever team was reinstalled
  last. Plain `/hi` still works for the team that gets it.
- [x] The helper's chat sends the last words of the lead's answer that
  were still on their way when it finished; they could be dropped.

### v0.61.2 — New Slack tokens

- [x] `hi team key <name> slack`: the Slack app's bot and app tokens
  again, after Slack gave new ones. Each is asked for and checked with
  Slack (the bot token also for its scopes and the channel); Enter keeps
  one, and a running team restarts with them.

### v0.61.3 — /hi-<team> in the bot's DM

- [x] The team's command works in the bot's DM as well as the channel:
  Hermes dropped it there, since the lead ignores DMs, before the plugin
  saw it. The plugin now answers its commands in the Slack adapter's
  listener, privately, with the member ID Slack sets.

### v0.62.0 — The lead in a DM

- [x] People who may ask for work talk to the lead in the bot's DM, one
  conversation per DM; anyone else's DM is dropped (the plugin asks
  `hi team web may`). A yes there approves work with `--approval dm`,
  which hi checks in the DM itself; releases still need an owner in the
  channel.
- [x] Work started from a DM is announced in the channel with who asked,
  and each release says who asked for what it holds.
- [x] The manifest gains `im:history` and `message.im`, and the Messages
  tab is writable.
  Approved spec: [hi_app_dm.md](specs/approved/hi_app_dm.md).

### v0.62.1 — im:read

- [x] The manifest asks for `im:read` too: Hermes looks a DM up with it.
  `hi team up`'s warning says what each missing scope stops, rather than
  blaming `/hi-<team>` for a missing `im:history`.

### v0.62.2 — The helper under a strict policy

- [x] The helper's styles go in as a constructed stylesheet, so an app
  whose Content-Security-Policy has `style-src 'self'` no longer leaves
  the button unstyled at the bottom of the page. The pictures of what is
  pointed at still need inline styles there, so such an app's helper
  sends words without them.

### v0.63.0 — A look at new packages

- [x] A task that changes a `package.json` or its lockfile gives its
  reviewer the packages it adds, removes, and updates, with what to check
  and the audit to run, all read from git without running the project.
- [x] `hi team merge` refuses a task that puts a package in
  `trustedDependencies`, so its install script would run, without an
  owner's yes of its own (`--approval <id>`), and prints what changed in
  the packages for the lead to tell the people.
- [x] The `web` template's `make check` runs `bun audit --audit-level=high`.
  Approved spec: [hi_bun.md](specs/approved/hi_bun.md#dependency-review) (slice 2).

### v0.64.0 — The `app` template

- [x] `hi init app`: a web app on Bun alone, with `Bun.serve`, React pages
  bundled from an HTML import, SQLite in `$HI_DATA_DIR` with numbered
  migrations, `bun test` for the database, the server, and the pages,
  `HELP.md` for the helper, and `bun run build` for one executable.
  Approved spec: [hi_bun.md](specs/approved/hi_bun.md#app-step-2-bun-as-the-whole-stack) (slice 3).

### v0.64.1 — hi5sh/hi and hi5.sh

- [x] The repository moved to `hi5sh/hi`, and the site
  from hifin.sh to https://hi5.sh. `hi update` and the installer download
  from `hi5sh/hi`; older versions still update through GitHub's redirect.

### v0.65.0 — The `.hi5` folder

- [x] A project's records for `hi` (`template.json`, `data.json`, and
  `q.md`) live in `.hi5/`. `hi` still reads `.hifin/` in older projects,
  and `hi init --update` renames it to `.hi5/`.
- [x] The site at hi5.sh: HI + AI = hi5 on the home page, and the hi5
  name in the guide, the skill, and `hi`'s help.

### v0.66.0 — A team's project starts as a web app

- [x] `hi team new` starts a new repository as a blank web app: the `app`
  template with an empty page and no tables yet, the team's rules in
  `AGENTS.md`, and its purpose in `README.md`. The helper's chat is on
  every page as before. The lead builds on it unless the people need
  another stack. `empty` in the wizard, or `"empty": true` with
  `--from`, starts with only a README, as before.
  Approved spec: [hi_bun.md](specs/approved/hi_bun.md#app-step-2-bun-as-the-whole-stack) (slice 4).

### v0.67.0 — The blank app's first preview

- [x] `hi team up` puts a new team's blank app on the preview, so the
  links people get from `/hi` work at once. Only while the project is as
  `hi team new` wrote it; once work is merged, or for a project cloned or
  started empty, the lead makes the previews as before.

### v0.68.0 — A welcome page that walks people to the helper

- [x] A new team's app starts with a welcome page instead of a blank one:
  an arrow points at the chat button, and once the chat is open the page
  says what it is for, beside the panel. The helper tells the page where
  its button is and whether it is open (`<hi-helper data-corner
  data-open data-hidden>` and a `hi-helper` event).
- [x] Tests for the helper: `bun test` in happy-dom on the script hi
  serves, run by `go test` where Bun is installed and in CI whenever the
  helper changes.
- [x] A new team's lead gets its long-term memory: the Hindsight plugin
  failed to install where the lead had no plugins folder yet.

### v0.68.1 — Releases say when production has no helper

- [x] A release's or rollback's announcement in the channel says when the
  helper is off in production, so people trying it don't look for the
  chat. While it is on, the default, nothing is added.

### v0.69.0 — Answers to feedback

- [x] A reply in feedback's thread that starts with `>` is shown to the
  sender in the app's Feedback tab, under what they sent; other replies
  stay in Slack. The button gets a dot and a note when the team answers.
  A `hi_visitor` cookie, which only `/__hi/` gets, says which browser sent
  what, without anyone knowing who it is.
- [x] Feedback asks for a name: the box flashes until it's filled.
  Approved spec: [hi_app_helper_signin.md](specs/approved/hi_app_helper_signin.md#feedback).

### v0.70.0 — Addresses that stay

- [x] `hi team domain <domain>`: every team's app on the machine at
  `<team>.<domain>`, and its preview at `<team>-preview.<domain>`, on a
  domain verified in NetBird, instead of an address NetBird makes up each
  day. Renewed every 30 days on the same name, without a gap. So people's
  cookies for an app last, and the answers to their feedback reach them
  days later. If the name doesn't work, hi uses a made-up address and
  tries again after half an hour.
- [x] `hi net expose --domain <name>`, for up to 30 days: a NetBird
  service made through NetBird's API, since `netbird expose
  --with-custom-domain` always adds a random label.
  Approved spec: [hi_net_expose.md, Releases](specs/approved/hi_net_expose.md#releases) (3).

### v0.70.1 — The NetBird token from anywhere

- [x] `hi team domain` reads the NetBird API token from standard input
  when that isn't a terminal (`hi team domain <domain> < token.txt`), and
  saves a token given in `$NETBIRD_API_TOKEN` too, since the teams run as
  services without it.

### v0.70.2 — A NetBird token that works

- [x] `hi team domain` asks for another token when NetBird no longer
  knows the saved one, and takes one on request with `--new-token`.
- [x] It checks that the token may make services, not only read them: a
  Network Admin service user may list the custom domains but gets
  "permission denied" making a service; the token must be an Admin's.

### v0.70.3 — A check NetBird can't wave through

- [x] `hi team domain`'s check of the token makes its test service with
  this machine as the target: NetBird turned one without a target away as
  invalid before looking at the token's rights, so a Network Admin's token
  passed.

### v0.71.0 — A domain per team

- [x] `hi team domain <team> on|off`: the machine's domain is for the
  teams it's turned on for, off by default, so test teams keep addresses
  NetBird makes up. `off` moves a team back within a minute.
- [x] `hi team ls` no longer lists `settings.json` as a team.

### v0.72.0 — Teams on the new hi

- [x] `hi update` offers to restart the teams still running the hi they
  started with, as it does `hi server`: a team doesn't take up new
  settings or fixes until it restarts. `--restart` restarts them without
  asking, `--no-restart` prints the commands.
- [x] `hi team domain <team> on|off` says when that team still runs an
  older hi, which may not know the setting yet, and how to restart it.

### v0.72.2 — The helper sends again

- [x] Since v0.69.0 the helper sent nothing in chat or Ask: the name box,
  marked required for feedback, sits in the same form, and the browser
  refused the form while it was hidden and empty. hi checks the name
  itself, and the form has `novalidate`.

### v0.72.3 — The link once every proxy has the name

- [x] `hi net expose --domain` hands out the address only once every proxy
  NetBird answers the name from serves it. A new name's certificate
  reaches them one by one, and for a few minutes a browser that picked one
  without it got no page.

### v0.73.0 — App boxes on the new hi

- [x] A team's app boxes run the hi they started with (the models' relay,
  `hi team __app`), so after `hi update` and the team's restart, the
  preview and production move to new boxes with the new hi, beside the old
  ones and on the same addresses, without a gap. hi's version is part of
  the stamp that already did this for new settings, and a running preview
  now follows it too, as production did.

### v0.74.0 — Production is for using the app

- [x] On production, the panel opens on Ask and Feedback for everyone; the
  chat with the lead is a Change tab for people signed in with `/hi`, which
  says a change goes into dev first, with a preview link to try it, and
  reaches production with a release. Their feedback carries their Slack
  name, checked. A chat from production tells the lead the same. A
  preview's panel stays the chat.
  Spec: [hi_app_helper_signin.md](specs/approved/hi_app_helper_signin.md).

### v0.75.0 — Continuing work without losing any

- [x] `--on` given any task of an idea continues its latest work and says
  so, instead of branching from an older step and leaving work out; it is
  refused while any of the idea's work runs, when the idea split in two,
  and for merged, discarded, or review tasks, each with what to do instead.
- [x] A new task whose yes came later in the thread of an unmerged idea is
  refused, as more of that work is `--on`; `--new` says it really is
  separate. One yes may still start several tasks. Every new task lists
  the ideas still open.
- [x] A continuation is announced in the thread its work was agreed in,
  and carries what the people said there; the reviewer sends back work
  outside what they approved.
- [x] A continuation is told when dev changed the same files since, and a
  merge that conflicts starts the member's "bring it up to date" work,
  reviewed as usual, instead of only failing.
- [x] `hi team tasks` and `hi team status` show the open ideas as lines of
  tasks (t-4 > t-6 > t-7).
- [x] A continuation that was discarded or failed before it had a branch
  no longer hides the work it continued from the five-idea count.
  Spec: [hi_app_roles.md](specs/approved/hi_app_roles.md), idea 6.

### v0.76.0 — Roles that remember, and a map of the project

- [x] Each member's role has a home in the team's folder, `roles/<role>/`:
  `ROLE.md`, how it works on this team, and `LEARNED.md`, what its earlier
  tasks taught it. hi writes them once, from defaults for the coder,
  reviewer, devops, and researcher, and gives both to every brief for the
  role, whichever agent does it. The lead has them at `/team/roles`.
- [x] Members propose lessons as follow-ups starting with `Learned:`; the
  lead sees them with the report and keeps what's true.
- [x] A map of the project for the agents, `docs/map.md`, in a new team's
  app: what it has and where. Every brief says to read it, extend what it
  lists rather than build beside it, and keep it and `docs/decisions/`
  current, and to write it when it's missing; the reviewer sends back
  duplicates.
- [x] The lead's SOUL.md and skill say what goes where: the people and the
  conversation in its long-term memory, facts about the code in the map,
  decisions, and specs.
  Spec: [hi_app_roles.md](specs/approved/hi_app_roles.md), ideas 1 to 4.

### v0.77.0 — Roles from the template

- [x] A team can start from a team template: one that extends team-app,
  built in, from `HI_TEMPLATES_DIR`, or from the hi server's sources. The
  setup offers them beside "new" and "empty"; team.json records it.
- [x] A layer's `team/` folder is the team's, never the project's:
  `team/roles/<role>/ROLE.md` gives a role its instructions, ahead of hi's
  defaults, which now live in team-app's own `team/` folder. A cloned or
  empty project still takes a template's roles.
  Spec: [hi_app_roles.md](specs/approved/hi_app_roles.md), idea 5.

### v0.77.1 — An idea ends at merged work

- [x] Two lines of work that went on from the same merged task are two
  ideas: continuing one is no longer refused as a split, `hi team tasks`
  shows each line from the merged task it went on from rather than the
  whole history, and discarding one no longer discards the other. Found
  on a team that forked work before v0.75.0.
  Spec: [hi_app_roles.md](specs/approved/hi_app_roles.md), idea 6.

### v0.78.0 — Rename a team

- [x] `hi team rename <name> <new>` follows a renamed Slack app: the
  bot's handle, `/hi-<new>`, the service and the snapshot timer, the boxes
  named after the team, the snapshots' folder, and the folder when it is
  still `team-<name>`. A team that was up starts again. The memory bank and
  the snapshots stay filed under the name the team was made with
  (team.json's `made_as`), so what the lead remembers and every snapshot
  carry over. Refused while a task is running.
  Spec: [hi_app.md](specs/approved/hi_app.md), Commands.

### v0.78.1 — A renamed lead knows its name

- [x] `hi team rename` puts the new name in the two lines of the lead's
  SOUL.md that hi wrote with the old one; the rest is the lead's and
  stays.

### v0.78.2 — The rest of a renamed team's name

- [x] `hi team rename` also writes the folder's `slack-manifest.json`
  again, so it no longer gives Slack the old name and command, and puts
  the new name in the description of the lead's notes skill.

### v0.79.0 — Hermes on its own Python

- [x] A Hermes that runs on its own Python (its launcher in
  `hermes-agent/.hermes/bin`, since September 2026) runs that way in a
  team's lead box and in `hi agent hermes`: the command its launcher
  prints, its Python, and the environment its `facts.json` names, mounted
  under the box's Hermes home where Hermes looks for it, with its leases
  writable so a Hermes update doesn't remove it under a running lead.
  Before, hi kept starting Hermes from the old `venv/`, which Hermes no
  longer updates: new code on old packages, and a crash on Python 3.11.
  Hindsight's client goes into the command, since that Python ignores
  `PYTHONPATH`. An older Hermes still runs from `venv/`.

### v0.80.0 — Progress in the thread

- [x] `hi team progress <name> on` keeps a live card in the thread the
  work was agreed in (Slack's `chat.startStream` in plan mode): a title
  that says what happens now, and a line per task, running (for how long,
  in how many steps) or how it ended. The broker updates it every 20
  seconds and ends it a few minutes after nothing runs, since Slack marks
  a task still running as failed when a card stops; a task's details go
  once, since Slack adds them to what it has. Off by default.

### v0.80.1 — No hi in the app's box

- [x] hi is in an app's box only to start the app and relay its model
  calls, now off the box's PATH, so an app that looks for `hi` doesn't
  find it and try `hi agent`, which can't run there (no podman, no agents,
  no logins). Found on a team whose app preferred `hi agent codex` over
  OpenRouter and failed in the preview. The lead and the project's map
  say it: an agent's model, such as Codex's, goes through OpenRouter.

### v0.80.2 — A small fix's progress in its thread

- [x] A small fix gets a progress card too. `hi team task --small --in
  <id>` names the message it was asked for in: hi says it started in that
  thread, and the card goes there. Without `--in`, the card goes in the
  thread of hi's message in the channel. Found when a small fix ran with
  no card, since it had no yes to tell its thread.

### v0.80.3 — What needs someone at the machine

- [x] The lead's hi-team skill has a section on what only someone who
  runs hi on the team's machine can do (a key or setting for the app, the
  team's OpenRouter key, the Slack app's settings, a domain, GitHub,
  progress cards), with the commands. Whenever a plan depends on one, the
  lead says so in the same reply, with the exact command, and that people
  who don't run hi themselves ask their IT team; when it first suggests
  the option, not when the coder runs into it. Found when the lead
  suggested a data source that needs a key without saying how to add it.

### v0.80.4 — A progress card that lasts

- [x] The progress card is an ordinary reply with a plan block that hi
  edits, no longer a live message: Slack ends a live message after about
  ten minutes, even one updated every 20 seconds, and marks a task still
  running then as failed, while a task can run for an hour. A running task
  says for how long, in how many steps, and what its agent does now; hi
  edits the card only when that changes. A card someone deletes isn't
  posted again for that work.

### v0.80.5 — The lead hears how work ended, after a restart

- [x] A restart of the team (hi update --restart, a reboot) ended the
  lead's background hi team wait without its answer, and the lead went on
  telling the people the coder was at it while nobody was. The broker
  notes whether a wait or hi team show handed the lead how each piece of
  work ended; when work settles and none did within a minute, hi wakes
  the lead once, with a one-time job in its Hermes whose answer goes to
  the thread the work was agreed in. Work that settled before hi kept
  track counts as heard, so no team hears about old work.

### v0.80.6 — The progress card stays at the end of the thread

- [x] While work runs, a progress card that someone wrote below (the lead,
  most often) is posted again at the end of the thread and the old one
  deleted, so the card is the last thing in the thread. Once the work has
  settled, the card stays where it is.

### v0.80.7 — Only the specs are the lead's to write

- [x] The lead's SOUL.md says that it writes only the specs, in
  /team/specs, and that the map and a decision go into the project through
  a task for the coder: /team/repo is read-only in its box. It said facts
  about the code belong in the map, docs/decisions/, and the specs, and a
  lead tried to write a decision itself and hit the read-only folder. An
  existing SOUL.md is updated on the next start.

### v0.80.8 — Notes for the members

- [x] What the lead learns that a member could use (research, how an
  outside service behaves, what the people shared) goes in
  docs/specs/notes/<topic>.md, committed with the specs, not only in the
  lead's memory, which no member reads. Every brief names the notes that
  matter for it, and every member's brief says to look there before
  researching something itself.

### v0.81.0 — The app's docs at /docs

- [x] Every team's app has its docs at `/docs` on its addresses: a page
  with two ways in, **User docs** and **Tech docs**
  ([hi_app_docs.md](specs/approved/hi_app_docs.md)). The user docs are
  `docs/user/`: why the app exists and who it's for (the owners' story),
  what's in it, how to do things. The tech docs are `docs/tech/` (the
  parts drawn with `boxes` diagrams, like the guide's, and Mermaid
  charts), the map, the decisions, the specs and notes, and a changelog
  hi writes from the releases. hi serves them from the version on the
  address, whatever the app is written in; `/docs/llms.txt` and
  `/docs/raw/` are for agents.
- [x] The helper's Ask answers from the user docs (HELP.md without them).
  The team-app template starts with both parts instead of HELP.md; the
  coder, the reviewer, and every brief keep them current.
- [x] The story is the team's north star: the lead asks an owner for it
  while it's missing, and reads it before planning. An existing SOUL.md
  gets the paragraph on the next start.
- [x] `hi net expose --route-always`: a route that stays when the helper
  is off, so the docs do.

### v0.81.1 — /docs on addresses that stay

- [x] An address on a name that stays kept its relay for 30 days, so a
  team with a domain wouldn't see `/docs` for weeks after the update.
  Each slot now remembers what its relay routes; when hi routes more, the
  address moves to a new relay on the same name with the same key
  (`hi net expose --key`), so people's links keep working and nobody gets
  new ones. Found updating a team whose addresses run until November.

### v0.81.2 — Releases post production's link

- [x] A release's message in the channel linked to hi's older message with
  production's link, so people jumped back through the channel to open
  it. It now posts production's link itself, and the lead does the same
  when people ask where production is.

### v0.81.3 — The docs' link in a release

- [x] A release's message has the docs' link on the line under
  production's link, on the same address with its key. An address on a
  relay from before `/docs` leaves it out until its next address.

### v0.82.0 — Charts drawn by pele

- [x] The docs' `mermaid` blocks are drawn by [pele](https://pele.run),
  which reads Mermaid's language and draws every chart type Mermaid has,
  in the page's colors, light or dark. hi serves it at `/docs/pele.js`
  instead of loading Mermaid from a CDN. Tried on 60 charts from real
  projects: the same ones drew as with Mermaid, clearer and faster.
- [x] Members know their charts: the lead's skill says which fits what,
  the map rule in every brief says mermaid blocks work in the docs, and
  the coder uses the `pele` package for charts in the app.
- [x] The hi guide draws `mermaid` blocks with pele too.

### v0.83.0 — A quieter channel, and hi team say

- [x] Work for dev no longer posts in the channel: work asked for in a
  DM, and small fixes started outside a thread, go to the owners in a DM
  (not to an owner who asked). The channel hears about dev once, before
  a release: `hi team release --ask` posts each change, who asked for
  it, and the preview's link, and an owner's yes in its thread releases.
- [x] `hi team say <name> <text>`: the machine's admin talks to the lead
  without Slack. hi posts it in the channel, the lead answers in its
  thread, and it is a go-ahead for the work it asks for, not a release.

### v0.83.1 — hi team say waits for a lead that is starting

- [x] A message sent while the lead's box was still starting, as right
  after `hi update --restart`, got "the lead isn't reachable yet" in its
  thread. It now waits up to five minutes for the lead.

### v0.83.2 — The release summary, complete

- [x] The summary before a release (`hi team release --ask`) has the
  preview's docs link beside its app link, as the release itself has
  production's.
- [x] Work shows as what was asked for: a fix after a review counted as
  "continuing earlier work" and left out the task it fixed, and who
  asked for it. Each piece of work is now its first task's title, with
  all its tasks (t-29, t-31) and who asked, in the summary and in the
  release's "Asked for by".
- [x] When an owner asks for the release ("push to prod"), the lead puts
  the summary in their thread (`--in <id>`), where their yes goes too.

### v0.84.0 — The relay waits for a restart

- [x] While a hi team's service restarted (`hi update --restart`), its
  addresses showed "hi net expose: nothing answers on
  /run/user/1000/hi-team-…/production.sock" for a few seconds, on /docs
  and the helper. The relay now waits up to ten seconds for the service,
  or the app, to answer again; a connection that never opened sent
  nothing, so this is safe for any request. If it still doesn't answer,
  a page load gets a page that says the app is restarting and tries
  again by itself, and anything else a short 503. hi's own readiness
  check doesn't wait.
- [x] Addresses on a team's domain move to a relay with this, on the same
  link and key, as they did for /docs in v0.81.1.

### v0.84.1 — Members draw boxes, not ASCII art

- [x] A team's tech docs had "the same thing as boxes" drawn in ASCII
  box-drawing characters, which /docs shows as text: the lead asked for
  "box diagrams" and the coder had never seen the boxes format, which
  lived only in hi's guide and the template's example page. Every brief
  now shows the boxes block's JSON with a working example and says never
  to draw in ASCII; the reviewer sends ASCII drawings back; and the
  lead's skill says to ask for boxes blocks by name.

### v0.85.0 — The docs from the helper

- [x] The helper has a **Docs** button between Ask and Feedback, which
  opens `/docs` in a new browser tab (in the same tab from a page of the
  docs), and "The app's docs" in its ⋯ menu for a preview's chat, which
  has no tabs. hi's status says where the docs are, only on an address
  whose relay sends `/docs/` to hi.

### v0.86.0 — The app's data across preview and production

Approved spec: [hi_app_data.md](specs/approved/hi_app_data.md).

- [x] Team orbit's first release started production on an empty data
  folder. Production then read 533k press releases again and called a
  model again for releases the preview had already scored, while the
  preview's workers kept running on the same keys. Every app box now gets
  `$HI_SLOT` (`preview` or `production`). The lead's skill, briefs, the
  project's `AGENTS.md`, and the templates say that background work that
  costs money, reads an outside service a lot, or acts outside the app
  runs only in production.
- [x] `hi team data <name>` lists both data folders. `hi team data <name>
  copy <from> <to>` makes one a copy of the other:
  - The source's box pauses while it is copied, so the copy is consistent.
  - The target's box restarts on the copy, on the same address.
  - Production's data is snapshotted first, and the copy is posted in the
    channel.
  - The preview's data from before is kept in `run/preview-data-before/`.
- [x] The lead runs `hi team data copy production preview` itself.
  `hi team data copy preview production` needs an owner's yes.
- [x] `hi team release --data preview` releases and starts production on a
  copy of the preview's data, under the same yes. `hi team release --ask`
  says when production has no data yet and the preview has some.

### v0.86.1 — The lead answers hi team say

- [x] A message from `hi team say` reached team orbit's lead, which
  searched the code for 13 minutes (200 model calls, repeating the same
  searches) and posted nothing; an owner asked in the thread, and a second
  conversation answered. hi now asks the lead to answer soon and leave the
  code to the member, posts "The lead is still working on this" in the
  thread after 2 minutes, and caps each turn of the lead's at 60 model
  calls (`agent.max_turns`), after which it answers with what it has.
  SOUL.md gains "Answer first."

### v0.86.2 — The lead starts the work, then answers

- [x] With v0.86.1's "answer soon", orbit's lead answered "I am on it"
  and ended its turn without starting the task: an answer ends the turn,
  and nothing happens until someone writes again. The lead now starts the
  work a message asks for (hi team task, with a short brief) in the same
  turn, then says what it started. SOUL.md's "Answer first." becomes
  "Be quick."

### v0.87.0 — A review of the whole repository

- [x] `hi agent review` has agents read a whole repository for problems
  ([hi_agent_review.md](specs/approved/hi_agent_review.md)): security
  and correctness by default, performance and maintainability on
  request. Each investigator works in a locked box on a snapshot of the
  working tree, on hi's own image, with Claude Code not loading the
  project's hooks, MCP servers, or permissions. hi checks every quoted
  line against the snapshot, and an agent that didn't raise a finding
  confirms or rejects it; findings two agents raised become one, and
  checks that disagree make it uncertain.
- [x] The report is advice: `report.md` opens with a note that the
  findings are recommendations to weigh, every finding says what it
  assumes, and each is a section that can go into a brief as it is.
  `--context` tells the reviewers what the code doesn't show. Reports
  are in `~/.local/state/hi/reviews/<id>/`, readable only by you.
- [x] `ls`, `show` (`--md`, `--json`, `--rejected`), `watch`, `stop`,
  and `rm`; `--budget`, `--max`, and `--parallel`. Nothing in the
  repository is changed, and no box, worktree, or branch is left.

### v0.88.0 — Reviews of repositories from elsewhere, and of what changed

- [x] `hi agent review github.com/owner/name` (or `owner/name`, `https://`,
  `git@`) clones the repository into the review's folder without running
  anything from it: no hooks, templates, or credential helpers from this
  machine, no LFS filters, submodules listed but not fetched, and only
  network transports. Private GitHub repositories come through `gh`; an
  address with a token in it is refused.
- [x] `--since <ref>` focuses the review on what changed, read with the
  whole repository around it. `--area` takes a brief of yours, or a name
  in the repository's `.hi5/review/` (not for a fetched repository, whose
  author wrote them).
- [x] `--compare <id|report.json>`: each earlier finding is still seen,
  not seen with its code changed, or not seen with its code unchanged,
  matched by fingerprint or by place; new findings are marked new.
- [x] `--sarif` writes `report.sarif`, `--out <dir>` a copy of the
  report, and `show --html` a page that loads nothing and runs nothing.

### v0.89.0 — A deep review before a release

- [x] A team's lead offers a deep review of the whole project before a
  risky release, with the most it may cost
  ([hi_agent_review.md](specs/approved/hi_agent_review.md#with-a-team)).
  Only an owner's yes in the channel, to a question of the lead's naming
  that figure, starts it: `hi team review --project --approval <id>
  --budget <usd>`. hi says so in the thread.
- [x] The reviewers get what the team knows: the purpose, whether
  production is on the internet and behind a password, who may use it,
  the decisions, and what the people told the lead. The coder's and
  reviewer's agents investigate, each checking the other's findings.
- [x] When it ends, the owner who said yes gets the report in a DM, the
  lead is woken in the thread to post a summary without exploit detail,
  say which findings it thinks matter here and which don't, and let the
  people choose. Fixes name the finding (`--finding r-4:F-1`), and the next
  review says what wasn't seen since which task.

### v0.89.1 — A deep review never gets production's key

- [x] The context a deep review's agents get named production's whole
  link, with the key that lets people in, and said anyone with the link
  could open it. It now gives the address without the key and says a key
  in the link guards it. Found in orbit's first deep review.

### v0.89.2 — A deep review's names, and the lead's words

- [x] A team's review boxes and report are named after the team, not its
  `repo/` folder: `hi agent review --name <name>`, which the broker passes.
- [x] The lead tells the people what a deep review found in their words:
  no file, function, or route names or jargon unless they ask, and each
  finding in a line of its own with its number. Both found in orbit's
  first deep review.

### v0.90.0 — A team on a project someone else wrote

- [x] `hi team adopt <name> <source>` makes a team whose project is one
  someone else wrote, such as one on GitHub
  ([hi_app_adopt.md](specs/approved/hi_app_adopt.md)): `hi team new` with
  the code step answered and the purpose offered from its description.
  In `hi team new`, a project's address in the code step adopts it too.
- [x] It's fetched without running anything from it, as `hi agent review`
  fetches (`fetchRepository`), and hi shows what it found before asking:
  the licence and what it means, size and history, languages, how it
  seems to run, its files for agents, and the packages with install
  scripts. Over 1 GB, hi asks before taking the whole history.
- [x] A repository this machine's `gh` can push to is the owner's choice,
  no by default; anything else is adopted. The source becomes `upstream`,
  with a push address git can't use, its tags under `upstream/`, and the
  team's branch tracks nothing. `--github` keeps a private copy, with
  the history.
- [x] One commit adds the team's rules in a hi block at the top of
  `AGENTS.md`, above the project's own notes, `docs/specs/`, and
  `.hi5/adopted.json`. It is v0 (`release-0`); `hi team discard dev`
  puts dev back to it before the first release, and releases start at v1.
- [x] The survey: on the first `hi team up`, hi has the coder make the
  project run on `$PORT` (`make hi-run` when its `run` means something
  else, which the preview now uses first), run its tests, map it, and
  say what's missing, up to $10 for Claude Code. When it ends, hi wakes
  the lead under its own message in the channel, to merge it and
  introduce the project in the people's words.
- [x] Members of an adopted team run Claude Code without the project's
  hooks, MCP servers, and permissions (`hi agent --no-project-settings`),
  unless `team.json` says `"project_agent_settings": true`. The lead's
  SOUL.md and hi-team skill say where the project came from and how to
  speak of it.

### v0.91.0 — Keeping up with the project a team adopted

- [x] The broker fetches upstream from the machine once a day, running
  nothing from it, through `gh`'s sign-in for a private repository, into
  `upstream/` branches and tags every member's worktree can read.
- [x] `hi team upstream <name>`, and `hi team upstream` in the lead's box:
  which of upstream's versions dev has, how many commits are the team's,
  what upstream has added since, its newer tags, and what the team has
  brought in.
- [x] A new upstream release (a tag such as `v2.4`) is posted in the
  channel at most once a week, and the lead is woken under it to say in
  the people's words what's new and ask whether they want it. The first
  check takes what's there as what the team started with.
- [x] `hi team task ... --upstream[=<tag>]` starts work, on a yes, by
  merging upstream's branch or a tag: the brief says how and what to
  report, the review checks the merge's own changes rather than the
  authors' commits, and `team.json` records each upstream merge.

### v0.92.0 — Contributing back to the project a team adopted

- [x] `hi team propose <task> --approval <id> --notes <file>` offers the
  adopted project a piece of the team's merged work, once an owner says
  yes: the change alone, without the team's specs, rules, and docs, on
  upstream's latest, pushed from the machine to a fork under its GitHub
  account, as a draft pull request with the lead's description and a
  line that agents made it. Work that doesn't apply waits for upstream to
  be brought in; work that brought upstream in, and work proposed
  already, are refused.
- [x] The lead's skill says when to offer it, to read the project's
  contributing guide first, and to ask an owner in plain words. The spec
  moves to approved with what was built.

### v0.93.0 — When something goes wrong

Approved spec: [hi_app_jobs.md](specs/approved/hi_app_jobs.md).

- [x] The app's long work reports as jobs: a file per job in
  `$HI_JOBS_DIR` (`/jobs` in the app's box, `run/<slot>-jobs/` on the
  machine), or `"$HI" team job <job> --done <n>`. Every brief says so, and
  that a job stops on an item it can't process unless its spec gives a
  rule: it never skips one on its own.
- [x] The broker reads production's and the preview's jobs every minute,
  without a model, and opens an incident when a job is blocked or failed,
  its count stops moving, or it stops writing; also when production's app
  stops on its own, a member's task fails, or a member's report has an
  `Alert:` follow-up. One thread and one record each
  (`incidents/i-<n>.json`); hi closes a job's incident when it moves again.
- [x] The lead is woken once per incident with the job's file, the app's
  last lines, and the people's rules for the job. It handles what can be
  undone on its own (retry, one restart, re-briefing, a rule's fix), asks
  about the rest, and logs each action with `--incident <id> --because`:
  hi posts it in the thread and keeps it in the record. hi reminds the
  owners once when a question waits a day.
- [x] `hi team jobs` gives each job's state, count, rate a day from hi's
  hourly counts, and last error; `hi team incidents` the incidents, their
  timelines, and the rules (`hi team incidents rule ... --approval <id>`);
  `hi team alert` raises one from the lead's box. A month of job history
  is kept.

### v0.94.0 — Starting with the lead

- [x] A new team's app starts with "What should your app do?" and a
  message box in the middle of the page, for someone signed in through
  Slack. Sent, the box moves over to the helper's side and fades, the
  panel opens there (production's Change tab), and the message goes to
  the lead. Anyone else still gets the arrow at the chat button. The
  helper says whether whoever is there can chat (`data-chat`) and takes a
  message from the page with a `hi-helper-send` event.
- [x] A chat in the app from someone signed in through Slack is copied
  into a thread in their DM with the bot, not the channel, where a copy of
  every chat was too much. Chats without a checked person, and threads
  already in the channel, stay there.

### v0.95.0 — The chat, beside the page

- [x] A new chat from the pen button in the helper's header, or `/clear`
  (or `/new`) typed as a message, so a new change doesn't carry the last
  one's talk; nothing goes to the lead.
- [x] The clock button lists the person's past chats on that address, the
  latest first; opening one makes it the chat again, and the lead still
  has all of it (`GET /__hi/api/conversations`, `POST
  /__hi/api/conversation/open`).
- [x] The button starts bottom left and the panel opens on the left. Its
  inner edge drags it wider or narrower (320 px to all but 240 px of the
  window), lights up while it does, and the browser keeps the width;
  `<hi-helper data-width>` tells the page.
- [x] Spec draft for `/` commands in the chat:
  [hi_app_commands.md](specs/ideas/hi_app_commands.md).
- [x] The compute guide lists Shadeform with the other providers.

### v0.95.1 — The lead follows its threads

- [x] Once someone @-mentions the lead, it answers every later reply in
  that thread without a fresh @, and so in the threads it started, such
  as "Ready for production": a plain "yes" there reaches it. A reply that
  opens by @-mentioning someone else stays between people. Hermes'
  `strict_mention` is off and `ignore_other_user_mentions` on.

### v0.95.2 — No "Interrupting current task"

- [x] When someone writes while the lead is working, it takes the message
  without posting Hermes' "Interrupting current task" and its `/busy`
  tip (`display.busy_ack_enabled: false`).

### v0.96.0 — The lead shows it is thinking

- [x] While the lead works, Slack shows that it is thinking: its own
  animated line in the thread, and "orbit is thinking…" under the reply
  box, naming what it does without paths or commands
  (`display.live_status: verb`).
- [x] The team's manifest turns on Slack's agent view (not the assistant
  view Slack retires in February 2027) and asks for `assistant:write`;
  `hi team up` warns until an app has it. Paste `hi team manifest
  <name>` into the app's App Manifest and reinstall.

### v0.96.1 — Long work hi couldn't see

- [x] A job that stops on its own (too many failures in a row, a limit)
  writes `failed` or `blocked` with why first, and long work a change
  touches is made to report: every brief says so, and the reviewer counts
  long work that would stop silently as a change needed.
- [x] Once per team whose dev has merged work and no job has reported,
  hi asks the lead in the channel to find the app's long work that hi
  can't see, and to start its fix as a small task.
  Approved spec: [hi_app_jobs.md](specs/approved/hi_app_jobs.md).

### v0.97.0 — One line per version

- [x] A new version gets one line in the channel, from the lead's bot:
  "New DEV version (v15 + 2 changes) :test_tube: -> App: link - Docs:
  link" when the preview shows a new dev, and "New PROD version (v16)
  :rocket: -> App: link - Docs: link" on a release. What it brings goes
  in the line's thread: the lead's notes (`hi team preview --notes`, or
  the merged work), and for production who approved and who asked.
- [x] An owner may release dev from their DM with the lead, `--approval
  dm`; a rollback and production's helper still need the channel.
  Approved spec: [hi_app.md](specs/approved/hi_app.md).

### v0.97.1 — A yes in a DM's thread

- [x] hi reads the replies in a DM's threads when it checks a yes given
  there: Slack's DM history leaves them out, so a yes in a thread went
  unseen and an older message at the top of the DM counted instead.
  Approved spec: [hi_app_dm.md](specs/approved/hi_app_dm.md).

### v0.98.0 — Asked where the owner is

- [x] `hi team release --ask` run from an owner's DM asks them in that
  DM, never the channel; their yes there releases dev, and the channel
  gets only the PROD line. The lead's notes saying otherwise are marked
  out of date.
- [x] In the channel, the ask is one line, with what production would
  get and the preview's links in its thread, where the owners say yes.
- [x] The lead's "is thinking…" line shows again: Hermes v0.22.2 sent its
  status to Slack's new Agent Sessions API, which takes only a lifecycle
  state and refused every call. hi hides that API from the lead's Hermes,
  which then uses `assistant.threads.setStatus`.
  Approved spec: [hi_app.md](specs/approved/hi_app.md).

### v0.98.1 — No alarm for hi's own restart

- [x] For 10 minutes after the team starts, hi holds job incidents: a
  restart cuts the app's model calls, and a job that trips on that and
  moves again raises nothing. One that doesn't recover opens its
  incident then, saying when hi started the team.
  Approved spec: [hi_app_jobs.md](specs/approved/hi_app_jobs.md).

### v0.98.2 — A sign of life in a DM

- [x] A new message at the top of a DM gets "Looking into it…" in its
  thread at once, from a Hermes hook hi writes, and the lead's status
  shows there while it works; hi deletes the line once the lead has
  answered. Slack shows a status only in a thread, and before this a DM
  had only the 👀 for minutes.
- [x] Before the lead says work is stuck or proposes a fix, it checks hi
  team jobs and hi team versions: orbit once proposed two fixes that
  production v11 already had, from memory.
  Approved spec: [hi_app_dm.md](specs/approved/hi_app_dm.md).

### v0.99.0 — Dev where it's asked for

- [x] A new dev version goes to the person working on it: hi posts the
  DEV line, its app and docs links, and the lead's notes in the thread
  or DM the lead is answering, not in the channel, where every iteration
  was noise for everyone else. `hi team preview --channel` posts it in
  the channel when the people ask for that. The lead's SOUL.md and the
  hi-team skill say so.
  Approved spec: [hi_app.md](specs/approved/hi_app.md).

### v1.0.0 — `hi agent brainstorm`, and the full version

hi is complete enough for 1.0: workstations, boxes, agents, servers and
teams all ship. This release adds brainstorms, since the best ideas
often come when several models trade ideas.

- [x] `hi agent brainstorm "<question>"` asks several agents (codex,
  claude, and gemini, which is Hermes with Google's Gemini, by default)
  the same question, each alone in a box on a snapshot of the project,
  with `--data` folders read-only or `--web` for looking at other
  services. Each must write its idea and may add artifacts; one more
  agent compiles them into one proposal, crediting each.
- [x] In a team, the lead offers a brainstorm on a really hard question,
  asking first and naming the agents; when the people ask for one, it
  starts it. On their yes, `hi team brainstorm` runs it on dev with the
  app's data, and when it ends hi posts every idea in full where it was
  asked and wakes the lead there to compile the proposal.
  Approved spec: [hi_agent_brainstorm.md](specs/approved/hi_agent_brainstorm.md).

### v1.0.1 — A long DM follows SOUL.md

- [x] A conversation already going follows the lead's SOUL.md as it is
  when the team starts. Hermes kept each session's instructions from its
  first message, so a DM with the lead, one long session, never saw a
  change: asked to brainstorm, it brainstormed alone instead of starting
  `hi team brainstorm`. hi now has each session whose instructions lack
  the current SOUL.md build them again on its next message, keeping the
  conversation.
  Approved spec: [hi_app.md](specs/approved/hi_app.md).

### v1.0.2 — A slow start is waited for

- [x] A new version gets up to 30 minutes to answer while its app still
  runs, not 3: migrations on a 4 GB database before the app listened
  took longer, and hi gave up halfway through them. An app that stops
  fails at once, with its last lines. The hi-team skill tells the lead to
  run hi team preview and hi team release in the background, since its
  terminal gives up on a command after 3 minutes.
  Approved spec: [hi_app.md](specs/approved/hi_app.md).

### v1.0.4 — The lead hands code on before its steps run out

- [x] The lead's reading of the code is scouting, for the member's head
  start: SOUL.md says it finds where the answer or the change lives,
  puts that in the brief under "Where to look", and stops, instead of
  "a few files at most". On team orbit 11 of 286 turns used all 60
  steps, mostly searching /team/repo/src to work out the fix itself,
  and the next turn read the same code again.
- [x] Past a dozen reads and searches in one turn, hi's plugin in the
  lead's Hermes adds a line to each result: you have enough pointers,
  put them in the brief and start the task, or note them on the
  incident, then answer.
- [x] At 45 of the 60 steps Hermes tells the lead once to keep what it
  found, and SOUL.md says where: the brief, the spec, or an incident
  note, which the next turn reads before the code. A check hi wakes the
  lead for hands the code to a member.
- [x] The budget, the warning, and the nudge say which model they were
  set for (gemini-3.8-flash) and are to be checked again on another.
  Approved spec: [hi_app_lead_steps.md](specs/approved/hi_app_lead_steps.md).

### v1.0.5 — The lead looks at dev before it proposes

- [x] Before proposing new work, the lead runs `hi team versions` and
  reads `docs/map.md`, says what dev already has, and proposes only
  what's missing: in SOUL.md, which every turn sees, and in the hi-team
  skill's go-ahead section. On team helpdesk the DM's top level ended at
  the lead's own Ask / Plan proposal, while the yes, t-87, and its merge
  were in a thread of the same DM, a Hermes session of its own; nine
  hours later it proposed the same four steps again.
  Approved spec: [hi_app.md](specs/approved/hi_app.md).

### v1.1.0 — A preview runs on a fork of production

Approved spec: [hi_app_data_fork.md](specs/approved/hi_app_data_fork.md).

- [x] Team orbit's preview held 47 GB to production's 157 GB and fell
  further behind each day: its workers run only in production, and
  catching up was a full copy. Now the preview runs on a fork of
  production: hi hardlinks production's files and copies in full only
  the databases and the files being written, and the preview's box mounts
  the fork read only with a folder of its own over it (a rootless Podman
  overlay). On orbit's data, 155 GB in 210k files linked in 4.6 s,
  with no disk.
- [x] The preview gets a new fork at every release, so the next
  migration runs on a copy of production's real data first.
  `hi team data <name> fork` (and `hi team data fork` in the lead's box)
  forks now; `copy production preview` is another name for it.
- [x] `hi team env <name> --production KEY` keeps a key out of the
  preview; `--preview KEY` gives it a value of its own.
- [x] Each slot has its own models socket. The preview's model calls stop
  for the day at $5 (`hi team limit <name> preview <usd|off>`), counted
  from OpenRouter's `usage.cost`.
- [x] `hi team data <name> preview empty` starts the preview empty at
  every release, for an app whose people's data previews shouldn't show.
- [x] With Docker, or where hardlinks don't work, the preview gets a
  whole copy, as before, and `hi team data` says why.

### v1.1.1 — A fork links what is new too

- [x] Orbit's first fork copied 102 GB in 124k files, with production
  paused for three minutes: a backfill had downloaded that many PDFs that
  day, and v1.1.0 copied every file changed in the last day. It copies
  what changed in the last ten minutes now, besides the databases, and
  links the rest however new.
  Approved spec: [hi_app_data_fork.md](specs/approved/hi_app_data_fork.md).

### v1.2.0 — An exposure only from some addresses, or only on the VPN

- [x] `hi net expose --allow-ip <ip,cidr>`: NetBird's proxy lets in only
  those addresses, set through NetBird's API as Reverse Proxy > Access
  Control does, since `netbird expose` has no flag for it. The address
  lets nobody in until NetBird has the rule, and hi puts it back if it
  goes.
- [x] `hi net expose --vpn`: no public address, only devices on the
  NetBird network, at `http://<NetBird name>:<port>`.
- [x] `hi team allow-ip <team> <ip,cidr>|off`: a team's preview and
  production let in only those addresses, moving to addresses with the
  rule within a minute, with the same key.
  Approved spec: [hi_net_expose.md](specs/approved/hi_net_expose.md).

### v1.3.0 — One box runs the app's workers, handed over at every deploy

Approved spec: [hi_app_workers_handover.md](specs/approved/hi_app_workers_handover.md).

- [x] Team orbit's production failed to start four times on 2026-10-21
  with "database is locked": at a deploy the new box starts beside the
  old one, and the old box's workers held the database. Now each slot has
  a workers' lock that the relay in each box holds for it, and
  `$HI_WORKERS_FILE` exists in the box that has it. At a release,
  rollback, or restart, hi tells the old box to let go, waits for its
  workers to stop (`$HI_WORKERS_FILE.stopped`, or 30 s, `HI_WORKERS_GRACE`
  up to 300), and only then starts the new box. A new box that fails
  gives the old one its workers back.
- [x] `hi team jobs` says which box runs the workers; a production box
  that waits five minutes for them is an incident.
- [x] Briefs, the reviewer's checklist, `AGENTS.md`, the lead's skill,
  and the team-app roles carry the rule; once per team, the lead checks
  an app that reports jobs and briefs the change.
- [x] Apps that ignore the rule, and boxes started by an older hi,
  overlap as before.

### v1.3.1 — A job's rate after its count starts over

- [x] `hi team jobs` showed orbit's volatility-backfill at "-73,826 a
  day": its count went from 112,221 to 0 with a new run, and the rate
  took the week's first sample. A count that goes down starts the rate
  over from there.

### v1.4.0 — A team watched from outside: the heartbeat

Approved spec: [hi_watch.md](specs/approved/hi_watch.md), release 1.

- [x] A team on a connected machine sends its hi server a signed
  heartbeat every minute: each part's state, disk, OOM kills, the last
  snapshot, open incidents, spend through hi and on the key, and the
  network log from the offset the server has.
- [x] The server opens an incident when a team goes quiet (3 minutes, 10
  after a restart it announced, none after `hi team down`) and pushes
  the owners through ntfy; it runs the health rules, keeps the network
  log, pings a dead-man's switch, and tells the team's channel what the
  lead can act on.
- [x] `hi server watch` (with `--deadman`, `--ntfy`, `--channel`,
  `subscribe`, `forget`), `/hi teams`, and a line in `hi team status`.

### v1.5.0 — Bills of materials and advisories (hi watch release 2)

Approved spec: [hi_watch.md](specs/approved/hi_watch.md), release 2.

- [x] Each release gets a CycloneDX 1.6 bill of what production runs
  (`hi team bom`): the app's lockfiles, the OS packages in hi's base
  image and the memory image, the runtimes, hi, the agents, the lead's
  skills, and the services. The heartbeat names it; the server asks for
  one it doesn't have.
- [x] The server matches every production bill against OSV each night,
  with CISA's KEV and FIRST's EPSS: an exploited advisory is an incident
  and a push, a likely or critical one with a fix an incident, the rest
  the weekly report. The app's own go to the team's channel.
- [x] `hi team advisories`, and `hi team advisory … ignore --because`,
  kept as VEX, until the advisory changes.
- [x] The dependency review lists what OSV knows for the versions a task
  adds; one known to be exploited needs an owner's yes to merge.

### v1.6.0 — Network rules and stopping a team (hi watch release 3)

Approved spec: [hi_watch.md](specs/approved/hi_watch.md), release 3.

- [x] The proxy logs a `closed` line with bytes up, bytes down, and
  seconds, and an `allowlist-added` line when a box may reach more.
- [x] The app's boxes look names up through a resolver of the team's,
  which logs each name: Podman's pasta carries the box's port 53 to it,
  with pasta's own as the second nameserver.
- [x] The heartbeat carries the lead's, the member boxes', and the app's
  logs; the server raises refused bursts, raw addresses, paste and
  tunnel hosts (`watch-hosts.txt`), uploads over 50 MB an hour, and new
  allowlist hosts, and a weekly line of hosts production hadn't looked
  up in 30 days.
- [x] `hi server watch freeze|unfreeze|pause|unpause` and `/hi team
  freeze …`: done by the team with its next heartbeat. A burst to paste
  or tunnel hosts, or an exploited advisory in the app's own packages,
  freezes on its own (`--auto-freeze off`).
- [x] Once a week the team compares production's box with its bill;
  what the bill doesn't list is an incident.

### v1.7.0 — Revoke and cut off (hi watch release 4)

Approved spec: [hi_watch.md](specs/approved/hi_watch.md), release 4.

- [x] With an OpenRouter provisioning key (`hi server watch --openrouter`)
  the server makes a team's key (`hi team key <name> openrouter
  --from-server`), and an admin can disable it (`revoke`) or replace it
  (`rekey`, delivered with the next heartbeat).
- [x] With a NetBird API token (`hi server watch --netbird`) an admin can
  take a team's machine off the network (`cutoff`): peer approval again
  where the account has it, else out of its groups, naming a policy
  that still lets All in; `reconnect` undoes it.
- [x] `/hi team revoke|rekey|cutoff|reconnect` in Slack; all four in the
  audit log, the watch channel, and pushed to the owners.

### v1.7.1 — Production must answer and its work must move

Found on team orbit: production stopped answering at boot because its
backfills held the app's only thread, and the fix switched them off by
default. After a release the history analysis then stood for 12 hours,
59,477 releases left: hi's incident opened, and the lead chose to wait for
a task without asking anyone.

- [x] Every brief, and the coder's and reviewer's roles: long work runs off
  the thread that answers requests, with short writes to the database;
  never make the app answer by switching its work off; work held back on
  purpose writes `blocked` with how to resume it.
- [x] The lead: waiting with production's work stopped is the owners'
  choice, asked with what it costs; a fix a member calls a workaround
  gets a task for the cause before the incident closes.
- [x] A production incident about a job, the app, or its workers that has
  stood 4 hours with nobody asked tells the owners in its thread, once.

### v1.7.2 — Plain /hi is the hi server's

- [x] The lead's plugin answers only the team's own `/hi-<team>`, not plain
  `/hi` as well: a team app whose manifest still had `/hi` would take it
  from the hi server's app when reinstalled.

### v1.8.0 — The lead on a ChatGPT plan

Approved spec: [hi_app_subscriptions.md](specs/approved/hi_app_subscriptions.md), release 1.

- [x] A member's `provider` (openrouter or chatgpt) and `fallback`; the
  wizard asks it for Hermes, signs the team in to ChatGPT with a device
  code, offers the plan's models, and checks the fallback on OpenRouter.
  `hi team signin <name> chatgpt [--machine]`, `hi team member`.
- [x] Only the team's service refreshes its ChatGPT sign-in, three days
  before the token runs out; the proxy puts the token and the account's
  headers on the lead's calls under `/backend-api/codex/`.
- [x] The lead on a named provider in the Responses API, with Hermes' own
  fallback to the same model on OpenRouter through the proxy; Hermes'
  notice on each switch is off, and the channel hears once per role, and
  again after a new sign-in.
- [x] Checked end to end on gpu1 with hi's proxy and Hermes: the lead
  answered on ChatGPT, and with the token gone fell back to OpenRouter.
  The fallback entry carries its own address and key: without them Hermes
  looked for an OpenRouter key of its own.

### v1.9.0 — The coder on the team's Claude plan, and each member's effort

Approved spec: [hi_app_subscriptions.md](specs/approved/hi_app_subscriptions.md), release 3.

- [x] The team's own Claude token (`hi team signin <name> claude`, the
  wizard, `HI_TEAM_CLAUDE_TOKEN`), which members' proxies read before this
  machine's sign-in.
- [x] A Claude member's proxy resends a call Claude refuses (sign-in, or
  the plan's limit) to OpenRouter's Anthropic endpoint, with each call's
  model by its OpenRouter name, and keeps to OpenRouter for 15 minutes;
  the channel hears once per role, and the fallback's spend counts with
  the team's.
- [x] Each member's effort, medium unless team.json says (`hi team member
  --effort`, the wizard): the machine's own settings never reached the
  boxes, and the reviewer ran `gpt-6.1-sol` at its default, low.
  `hi agent --effort` for any run.
- [x] Checked end to end on gpu1 with hi's proxy and Claude Code: Claude
  answered on the machine's sign-in, and with a token it refused, the
  proxy fell back to OpenRouter.

### v1.10.0 — The reviewer through the proxy

Approved spec: [hi_app_subscriptions.md](specs/approved/hi_app_subscriptions.md), release 2.

- [x] A team's Codex member calls ChatGPT through its proxy on a custom
  provider with a placeholder key: no `auth.json` in the box, and no box
  spending the team's single-use refresh token. The team's ChatGPT
  sign-in, else this machine's; a machine whose Codex is on an API key
  keeps it in the box, as before.
- [x] When ChatGPT refuses it, the proxy resends the call to OpenRouter's
  Responses API on the same model, without the reasoning ChatGPT
  encrypted for its own account; the channel hears once per role.
- [x] The wizard signs the team in to ChatGPT for a Codex member too, once
  for every role, and checks its fallback.
- [x] Checked end to end on gpu1 with hi's proxy and Codex: a tool call on
  ChatGPT, and with the token gone, the same on OpenRouter.

### v1.11.0 — Signing in again from Slack

Approved spec: [hi_app_subscriptions.md](specs/approved/hi_app_subscriptions.md), release 4.

- [x] `/hi-<team> signin chatgpt`, owners only: a device code in that
  owner's DM; the team's service waits for it, keeps the new sign-in, and
  says so in the DM. One at a time.
- [x] `/hi-<team> signin claude`, owners only: a one-time page on the
  team's app, for 15 minutes, where the owner pastes a token from claude
  setup-token, which never goes through Slack.
- [x] The channel's message when a role falls back names the Slack
  command for an owner.

### v1.11.1 — A new team's coder and reviewer have a browser

Found on team orbit: a dark-mode change took a second review because
the lead's spec asked for the pages to be looked at and the coder's box
had no browser; the fix built Chromium by hand from downloaded packages,
and every UI task would again.

- [x] A new team's coder and reviewer get the `web` bundle (a browser and
  agent-browser) by default. Orbit's got it by hand.

### v1.11.2 — And the data bundle

- [x] A new team's coder and reviewer get the `data` bundle too (DuckDB
  and charts), beside `web`. Orbit's got it by hand.

### v1.11.3 — The lead gives up on a silent call after 2 minutes

Found on team orbit: an owner's yes to a release went unanswered. A
ChatGPT call sent nothing back, and Hermes, taking the team's proxy for a
model on the machine because its address is private, would have waited
15 minutes before retrying or falling back.

- [x] The lead, and Hermes in a member's box, wait 2 minutes for a model
  call's first word (`agent.local_stream_stale_timeout`), then retry or
  fall back to OpenRouter.

### v1.11.4 — Claude Code edits with Edit

Found on team orbit: a coder's 24-minute task read files with sed and
cat 44 times and changed them with 31 Python scripts in the shell, never
with Edit; of its 101,000 tokens, about 11,000 were the code it wrote.

- [x] Claude Code's tasks say to read with Read and change files with Edit
  or Write, and to use the shell to run things.

### v1.11.5 — The lead's memory on a cheap model, and its cost counted

Found on team orbit: since v1.8.0 Hindsight kept the lead's memory with
the lead's fallback, openai/gpt-6.1-sol, about $2 in five hours, and hi
counted its calls as free because Hindsight never asks OpenRouter for the
cost.

- [x] Hindsight uses the team's `memory_model`, else this machine's Hermes
  model, never the lead's fallback by default.
- [x] The team's proxy and the app's models socket ask OpenRouter for each
  call's cost when the caller didn't, so every call counts in the team's
  spend and limits.

### v1.12.0 — Review rounds that end, and briefs that say what's new

Approved spec: [hi_app_rounds.md](specs/approved/hi_app_rounds.md). Found
on team orbit: downloading one index's prices took 7 tasks and 68
minutes, unfinished, with "ultrathink" in every coder brief.

- [x] A person's thinking keyword reaches the first task started on their
  message, once; hi replaces it in every other brief and tells the lead.
- [x] A continuation's brief no longer repeats the first brief and the
  thread: they are files, and the brief says where.
- [x] The lead hears when its brief is over 800 words; its skill and soul
  ask for a few hundred.
- [x] The reviewer lists what only the running app can show as "Verify on
  the preview:", and edge cases outside the acceptance list as "Later:";
  a second review checks the first one's changes.
- [x] An approval with preview checks tells the lead to check them on the
  preview before merging.
- [x] Two review rounds, then the people decide: going on needs their yes.
- [x] A small fix doesn't start while other work is under way, without a
  yes.

### v1.12.1 — Review notes for the lead stay the lead's

- [x] A fix round's brief lists only the coder's changes, not what the lead
  checks on the preview, what is for later, alerts, or lessons.
- [x] A review whose notes are all for the lead starts no fix round.
- [x] A check that fails without the work too, such as a new advisory, is
  an alert for the lead, not the work's change needed.

### v1.13.0 — An agent's conversation outlives its box

Approved spec: [hi_app_threads.md](specs/approved/hi_app_threads.md),
release 1.

- [x] `hi agent --session <folder>` keeps Claude Code's or Codex's session
  in a folder, and the next box given the folder resumes it.
- [x] A session isn't resumed for another agent or model, when its file is
  gone, or past three quarters of the model's window (half until v1.14.7).
- [x] A resumed run's report counts its own steps and tokens, and says
  which session it went on with.

### v1.14.1 — The coder and the reviewer keep their conversation

(v1.14.0 was tagged by mistake on v1.13.0's commit, and is the same as
v1.13.0.)

Approved spec: [hi_app_threads.md](specs/approved/hi_app_threads.md),
release 2.

- [x] Each piece of work keeps one session per role, in
  `tasks/<first task>-sessions/<role>`.
- [x] A fix round, or the lead's continuation, is the next turn in the
  coder's conversation: only what's new, without the rules, role, and
  how the work started again.
- [x] A second review is the next turn in the reviewer's: what changed
  since it last looked, and whether its changes were made.
- [x] A member whose conversation can't go on starts a new one with the
  whole brief and the last report; a resumed run that fails sets its
  session aside.
- [x] Sessions go a week after the work is merged or discarded.

### v1.14.2 — New work is tried on production's data of now

- [x] `hi team preview t-N` for new work gives the preview a fresh fork of
  production's data first, when its fork is over an hour old; a fix or
  follow-up of the work on the preview keeps its fork.

### v1.14.3 — Checks go to the people, and quick work doesn't wait on review

Found on team orbit: a chart was done and approved 15 minutes after it
was asked for; the next 22 went on three coder tasks, each reviewed, that
only checked it on the preview.

- [x] What a review lists to verify on the preview goes to the people with
  the preview, as what to try, not into a task.
- [x] A task that changes only docs/ since an approval gets no review, and
  merges on that approval.
- [x] Quick work (a small fix, or at most 100 changed lines outside docs/)
  merges while its review runs; a review that then asks for changes wakes
  the lead to fix them in dev.

### v1.14.4 — A snapshot pauses the team for seconds, not minutes

- [x] A snapshot reads what is new while everything runs, then pauses the
  lead, its memory, and production only for what changed since. On
  orbit, v21's release had paused them for about 4 minutes.

### v1.14.5 — One message for a new dev version

- [x] When hi posts the DEV line in the thread or DM, the lead doesn't post
  the same again in its own words, before or after it. On orbit it had
  posted three messages within 15 seconds.

### v1.14.6 — An owner who asks for a release isn't asked again

- [x] An owner's "push to prod" in a thread is the release's yes: the lead
  releases with it, rather than posting "Ready for production?" and
  waiting for another. On orbit an owner had to say it twice, for v21
  and v22.

### v1.14.7 and v1.14.8 — A member's conversation goes on to 75% of its window

- [x] A session is resumed until it holds 75% of the model's window, not
  half: on orbit a first build or an investigation passed half alone.
- [x] The window is the one Claude Code reports (1,000,000 tokens for
  Opus 5.5), not an assumed 200,000.

### v1.14.9 — A team restarts safely, and the lead's notices stay out of Slack

- [x] `hi update --restart` waits while a team releases or holds its boxes
  paused for a snapshot, says so, and restarts it once that is done (up to
  30 minutes; after that it prints the command). A restart in the middle
  left production paused, with nothing left to unpause it.
- [x] A team's service unpauses, as it starts, what the one before left
  paused: production, the preview, and what its pause note names. That
  covers a crash or a reboot in the pause.
- [x] No "💾 Self-improvement review: Skill … patched" in the threads after
  the lead's turns: hi sets Hermes' `display.memory_notifications: off`.
  The review still runs and saves what the lead learned. Found on team
  orbit (2026-10-24), twice in a morning.

### v2.0.0 — hi team dev: owners build in a dev box, not through Slack

Spec: [hi_app_dev.md](specs/approved/hi_app_dev.md). Co-developing
through the Slack lead didn't work out on orbit: nothing showed what
was going on, and the lead in front cost more than it hid. 2.0 is the
takeoff from 1.x: each team gets a dev box with herdr, where its owners
work with their agents, and the lead becomes a systems helper. The Slack
development loop is frozen and goes in release 4.

- [x] Spike: NetBird's userspace mode in a rootless box takes inbound
  SSH, and a box keeps its peer across restarts without a key; herdr runs
  headless with a worktree per ticket. NetBird's own SSH waits for SSH on
  the peer in the dashboard (spec, Spike).
- [x] Release 1 (v2.0.0): the dev box over SSH, with herdr, Claude Code
  and Codex, NetBird and sshd; `hi team owners` with SSH keys; `hi team
  dev <team> new-host-key`; `hi team new` asks for the NetBird key.
- [x] Release 2 (v2.1.0): `hi dev preview` and `hi dev ship` from the
  box; `hi team ticket` and `hi dev ticket` over gh, glab or local; the
  broker's `dev` socket; the first skills in `skills/hi/app`; the setup
  key goes once joined; a lock on starting the box.
- [x] Release 2b (v2.2.0): `hi dev review`, a second opinion from the
  other agent in a worktree of its own; `hi dev deep-review` (up to $50)
  and `hi dev brainstorm` through the broker, with their results in the
  box's home; `hi dev data [fork]`; `hi dev settings`, the preview's own
  values; `hi dev incidents`; five more skills.
- [x] Release 3 (v2.3.0): the dev page: `/hi-<team> dev` and owners'
  DMs link it; herdr in the browser (xterm.js over a WebSocket); tickets
  with Start, workspaces with their agents' state; the system panel,
  settings, and Release with the owner's click as the yes; `hi team dev
  <team> start <ticket>`.
- [x] Release 4 (v2.4.0): the lead's new role (help, tickets, status,
  the system's watch); every Slack yes on the dev page (rollback, dev
  back to production, data to production, the helper, incidents, jobs'
  rules); `hi dev upstream` and `hi dev propose`; the Slack development
  loop removed, about 9,400 lines.

### v2.1.1 — The dev box keeps up with hi update

- [x] The dev box runs hi from the team's folder (`dev/bin`), which the
  team's service brings up to date as it starts: before, the box mounted
  hi's file, and kept the old hi after `hi update` replaced it, while the
  service leaves the box running. A box from v2.1.0 needs one
  `hi team dev <team> restart`.
- [x] `hi dev status` leaves out "Jobs:" when the app reports none.

### v2.1.2 — Tests that start a server pass in a box, and the dev box can commit

- [x] Boxes reach their own addresses without the proxy: `::1` and
  `0.0.0.0` join `localhost` and `127.0.0.1` in `NO_PROXY`. A server that
  listens on every address (Bun.serve, for one) gives `0.0.0.0` as its URL,
  so a test that fetched it went to the proxy, which refused it, and a new
  team's own `make check` failed in the dev box.
- [x] The dev box has a git author: commits there failed with "Author
  identity unknown". It is the box, `<team> dev box`, at
  `dev-box@<team>.invalid`, since the owners share it; an owner's own
  `[user]` in the box's home stays.
- [x] A running box gets both at its next restart
  (`hi team dev <team> restart` for the dev box).

### v2.1.3 — The preview is called what dev is after a release

- [x] `hi dev status` named the preview by what dev was when it went on:
  after quarry's v1, the preview of that same dev still said "1 change,
  nothing released yet". A preview of dev's current commit now gets dev's
  label as it is now, "the same as production v1".

### v2.3.1 — The dev page's terminal opens through NetBird's proxy

- [x] The dev page's terminal closed at once on quarry: the WebSocket's
  Origin, the page's address, was checked against the host the request
  came for, which NetBird's proxy doesn't pass on as the browser gave it.
  The page's address as hi exposed it (run/dev-page.json) is now the one
  checked, and a refused terminal says why in the service's log.

### v2.4.1 — What people share goes with the ticket

- [x] Tickets take attachments: --attach <file> with add or comment, for
  the lead, the dev box, and hi team ticket on the machine. hi keeps them
  in tickets/files/<n>/ for every forge (gh can't attach a file to an
  issue), the ticket says what's attached, hi dev ticket files <n> puts
  them in ~/hi/tickets/<n>/ in the box, and Start on the dev page tells
  the agent to fetch them. On quarry, the lead could only put a path of
  its own box into the ticket, which the dev box couldn't read.

### v2.4.2 — The helper is help and feedback

- [x] The helper's Change tab, the chat with the lead in the app, is gone:
  Feedback reaches the lead, which files it as a ticket, and people talk
  with the lead in Slack. `/hi-<team>` sends only owners a link, to the dev
  page. A new app's welcome page points at Feedback.

### v2.4.3 — Keys for the dev page's terminal on a phone

- [x] On a touch screen, a bar under the dev page's terminal has the keys
  a phone's keyboard may lack: Paste, Esc, Tab, Shift+Tab, Enter, the
  arrows (in the app's cursor mode), Space, Backspace, Del, Ctrl+C,
  Ctrl+D, and a Ctrl for the next key. Its buttons keep the focus in the
  terminal, and the page keeps above the on-screen keyboard.

### v2.4.4 — Finish a piece of work

- [x] Each workspace on the dev page says how much of its work dev has
  (everything, or commits not shipped and changes not committed), and
  **Finish** ends a shipped one: its worktree, herdr workspace with the
  agent, and branch go, and the ticket its number names closes ("Shipped
  into dev as t-31"). Work dev hasn't is kept unless **Discard** drops it.
  `hi team dev <team> finish <branch> [--discard]` on the machine; `hi dev
  ship` and the ship skill point at it.

### v2.4.5 — The dev page asks in its own dialog

- [x] The dev page asked before Finish, Roll back, Restart, Close, and
  Remove with the browser's confirm() and prompt(), which Slack's in-app
  browser answers no without showing: on quarry, Finish did nothing. It
  asks in a dialog of its own now, and every owner's action is in the
  service's log with how it went.

### v2.5.0 — Internal by default

- [x] A team's addresses are on its NetBird network by default, at
  `<team>`, `<team>-preview`, and `<team>-dev`, three peers of its own
  passing port 80 to a relay in the team's service, the same as `hi net
  expose`'s without NetBird's public proxy or a link key
  (docs/specs/approved/hi_app_internal.md). An owner makes an address
  public on the dev page, under Addresses. New teams start internal;
  teams from before stay public until an owner says otherwise. One
  reusable setup key joins the three peers. On 2026-10-25 NetBird's
  maintenance took every public address down for an hour.
- [x] Certificates for the internal names (Let's Encrypt, DNS-01): the
  dev page in v2.5.46, production and the preview in v2.5.49.

### v2.5.1 — One internal name, a port per address

- [x] The team's addresses are on its one NetBird peer, by port:
  production on 80, the preview on 8080, the dev page on 8888, and SSH
  on 22, so a one-off key joins it, and people see one name. v2.5.0's
  three peers, names, and reusable key were messy. A new team's peer is
  named after the team; one that joined before keeps its name, and hi
  follows what NetBird calls it.

### v2.5.2 — Internal addresses follow the peer

- [x] An internal address whose name or port moved (a peer renamed in
  NetBird, or one from v2.5.0's three peers) gets its new link, and the
  owners' and people's links follow; before, it kept the old one, since
  an internal address doesn't expire.

### v2.5.3 — The team's peer outlives a restart

- [x] The team's NetBird peer kept running when the team's service
  restarted, but NetBird inside it stopped at its next log line, since
  its output went to the service that was gone: every internal address
  was down after `hi update --restart`. NetBird logs inside the
  container now, the container ends when NetBird does, and the service
  starts a stopped peer again within a minute.

### v2.5.4 — The helper on the internal addresses

- [x] The helper shows on a team's internal addresses. hi added it to
  page loads it knew by Sec-Fetch-Dest, which browsers send only to
  HTTPS addresses; on plain HTTP a page load is what asks for HTML
  first, without htmx's or Turbo's header.

### v2.5.5 — Release closes its dialog

- [x] Release on the dev page closes its dialog at once and says how it
  goes ("Releasing v3…", a snapshot first, then the new box), instead of
  a greyed-out button for the minute or two a release takes. When it
  fails, the dialog comes back with the error and the notes as they were.

### v2.5.6 — New ticket on the dev page

- [x] **+ New ticket** on the dev page files a ticket where the team's
  tickets are (GitHub, GitLab, or hi's own), with a title, what it's
  about, and files, picked or pasted as pictures; it says which owner
  filed it, and shows in the list at once. Enter in the title files it.

### v2.5.7 — A ticket, opened on the dev page

- [x] A ticket's title on the dev page opens it: its whole text with its
  links, its files (pictures shown; PDFs and text open; anything else
  downloads, never runs on the dev page's address), its comments, and a
  note to add, with files, which says which owner wrote it.

### v2.5.8 — What was shared goes with the ticket

- [x] When the lead files a ticket or comments on one from a thread in
  the channel, hi attaches every file people shared in that thread, once
  each, from the conversation Hermes tells the lead's commands; the lead
  no longer has to be asked. Before, a picture with the request stayed in
  Slack unless someone asked for it.
- [x] A ticket's body or comment given as a file's path is the file's
  text; before, ticket #3 on quarry had the path as its description.
- [x] A picture pasted into a ticket or a note on the dev page leaves a
  reference where it was pasted, `[image: image-3fa9c1.png]`, the name
  it has in the ticket's files.

### v2.5.9 — Delete a ticket's comment or file

- [x] On the dev page, each comment of an opened ticket has a ⋯ menu, as
  on GitHub: copy its text, quote it in a note, or delete it, with the
  files it attached; each file has a ✕. For the owners only, logged with
  their name; on GitHub through its API, on hi's own tickets in their
  file. GitLab's comments aren't shown yet, so they're deleted there.

### v2.5.10 — Claude Code reads ~/hi without asking

- [x] In the dev box, ~/hi (a ticket's files, reviews, brainstorms) is
  one of Claude Code's working directories, in its settings beside the
  owners' own, so a mode that asks, such as auto, doesn't ask to read a
  ticket's pictures. A running box gets it when the team's service
  starts.

### v2.5.11 — The ticket list follows Finish

- [x] The dev page's ticket list shows a change at once: Finish's closed
  ticket goes without a refresh. The page fetches the tickets after each
  owner's action, and hi's half-minute cache of the list empties on any
  change to a ticket, whoever made it (the lead, the dev box, the page).

### v2.5.12 — Edit a ticket

- [x] On the dev page, the ticket's own ⋯ and each comment's have Edit,
  as on GitHub: the title and text, or a comment's text, in place, with
  Save and Cancel; "edited" shows after. An edit keeps the line that says
  what a comment attached, so deleting it still takes its files.
- [x] hi team ticket edit <n> [--title ...] <text|file|-> (and hi dev
  ticket edit): the ticket's whole new text. The lead uses it when
  someone changes what they asked for ("make it the top 20"), so the
  ticket says what they want now, and comments on what changed; before,
  the change was only a comment under the old text.

### v2.5.13 — Tabs, and tasks as a table

- [x] The dev page has three tabs along the top, Tasks, Terminal, and
  System, on every screen; it remembers the last one. The page calls
  tickets tasks.
- [x] Tasks is a table, after Orca's: each one's number, title, who filed
  it and its labels, its status (open, in progress with its agent's
  state, or closed), and when it last changed; Open, Closed, and All, a
  search, + for a new one. Start → asks which agent (it remembers the
  last) and starts it; a task with a workspace has Open →. On a phone
  the rows fold into cards.
- [x] Terminal has the workspaces beside herdr; System has two columns.

### v2.5.14 — Tasks, everywhere

- [x] Tickets are tasks everywhere people see them: hi team task and hi
  dev task (ticket still works, for the lead's memory and scripts), the
  lead's SOUL.md and skill, the dev box's skills (hi-dev-tasks replaces
  hi-dev-tickets, which hi removes), its messages, and the guide. A
  task's files land in ~/hi/tasks/<n>/ in the box. Task, not issue (it
  sounds like something's broken) or GitLab's work item: one word for
  GitHub, GitLab, and hi's own. A shipped change (t-31) is a change.
  The team folder keeps tickets/, beside the changes' tasks/.

### v2.5.15 — Ship from the dev page

- [x] Beside a workspace with commits dev hasn't got, Preview and Ship
  do what hi dev preview and hi dev ship do in the box, by an owner's
  click: Ship asks for the change's title (the last commit's by
  default), merges into dev, and puts dev on the preview. Work with
  nothing committed says to commit first.
- [x] Enter in the page's question dialog answers OK; before, it was
  Cancel, the dialog's first button.

### v2.5.16 — Ship to Dev

- [x] The dev page's Ship button says Ship to Dev, beside Release, which
  puts dev in production.

### v2.5.17 — The task's ⋯ menu shows whole

- [x] A task row's ⋯ menu shows whole; the table's box cut it off below
  its last row.

### v2.5.18 — File view

- [x] The dev page's File view tab: the project in the dev box (dev's
  clone, or a piece of work's worktree), its folders to browse, and its
  files to preview (Markdown, with the project's pictures and links;
  text and code; pictures), download, and upload, picked or dropped,
  replacing a file only when asked. For the owners; every path goes
  through an os.Root at the worktree, so nothing outside it, through ..
  or a link, and an HTML file shows as text in a sandbox, never as a
  page.

### v2.5.19 — Files

- [x] The dev page's File view tab is called Files, a word like the
  other tabs'.

### v2.5.20 — Code

- [x] The dev page's Terminal tab is called Code.

### v2.5.21 — Chat

- [x] The Code tab's Chat shows a workspace's Claude Code session as a
  conversation, as Claude Code's web view does, beside the same session
  in the terminal. hi reads the transcript Claude Code writes as it goes
  (~/.claude/projects/<worktree>/<session>.jsonl; herdr's hook says
  which is the running agent's) and sends the page what's new; answers
  render as Markdown, tool calls fold into a line each run. A message
  goes to the agent through herdr (agent prompt), Stop presses Esc, and
  a question in the terminal, which isn't in the transcript until it's
  answered, shows with keys to answer it. A stopped agent's session
  resumes with claude --resume. For the owners; the default on a phone.

### v2.5.22 — The chat's working line

- [x] While Claude works, the chat's last line says so as its terminal
  does, "✻ Crafting… (7s · ↓ 556 tokens · thought for 4s)", read from
  the terminal, with the glyph turning; "Working… (12s)" when hi can't
  read it. It was a status in the chat's bar.

### v2.5.23 — The working line holds still

- [x] The chat's working line no longer wobbles: its glyphs come from
  fonts of different heights (on Windows, · from the monospace font and
  the stars from a symbol font), so the line changed height as it
  turned. The line and the glyph's box have a fixed height now.

### v2.5.24 — Chat first

- [x] The Code tab opens on Chat, on a computer too; Terminal is a click
  away, and the page remembers the choice.

### v2.5.25 — Show dev

- [x] The dev page says what the preview shows, at the top of the Code
  tab and in System: dev, dev as it was before what was shipped since,
  or a branch being tried. Show dev puts dev as it is back on it; before,
  only shipping something did, so a branch tried there stayed. In the
  box, hi dev preview --dev, and hi dev status says the same.
- [x] A workspace's Preview button says Try on preview: it borrows the
  preview for that branch, and changes nothing in dev.

### v2.5.26 — Done

- [x] Done ✓ beside each open task closes it when it's done: with its
  work all in dev it finishes the workspace too; with work dev hasn't
  got, that stays in the workspace and only the task closes. Reopen in a
  closed task's ⋯, and Close or Reopen in an opened task's. Both say who,
  in the task; the lead can't reopen (hi team task stays file and
  comment).
- [x] The task filter's Open, Closed, and All keep their highlight when
  the Code tab's Chat and Terminal are switched; switching them cleared
  it, and listed the closed tasks too.

### v2.5.27 — Done, beside the work too

- [x] A workspace's Finish says Done ✓, as its task's does; the dev
  box's agents and hi dev ship say so too.

### v2.5.28 — Start something new

- [x] Open beside a workspace works with herdr 0.9's names (wB, wC):
  hi took only w1, w2, ..., and said "wC isn't a workspace".
- [x] The Code tab lists pieces of work only, a task's worktree or an
  agent at work; herdr's home (~) and the project's clone stay in the
  terminal, and the chat no longer shows the clone's old session as if
  it were current.
- [x] With no work, or + New, the chat has Start something new: what to
  do, Claude Code or Codex; hi makes an adhoc-<words> branch and
  worktree from dev, never a task's number so Done closes none, and
  starts the agent with the words.

### v2.5.29 — The Release tab

- [x] The dev page has a Release tab, between Files and System: at the
  top, a diagram of how work moves and what's in use now, drawn by pele
  (the copy hi serves for the docs' charts) from the page's state: the
  pieces of work dev hasn't got, dev with its changes not released,
  production with its version and address, and the preview with its
  address and what it shows, by a dashed line; what's in use is
  outlined, production in green, the release waiting a bold arrow. Under
  it Release, Set dev back, the releases with Roll back, production's
  data, and the addresses, which were in System; Show dev under the
  diagram while a branch is tried. The tab counts the changes waiting.
- [x] On a phone the five tabs fit.

### v2.5.30 — Where things run

- [x] The Release tab opens on Where things run instead of a diagram:
  the addresses, each with what it shows now. Production in green, with
  its version and, when dev has changes waiting, what they are and
  Release; the preview in blue, with what it shows (dev, or ▸ the branch
  being tried, and Show dev), and the work dev hasn't got under it, the
  one on the preview marked "← on the preview now", the rest with Try on
  preview; this page. Make public and Internal only stay on each. The
  diagram (v2.5.29) said less, in more room.

### v2.5.31 — The lead shapes tasks

- [x] The lead shapes what people ask for before it files: it looks
  first (the open tasks, the app's docs and code, and, for something
  outside the app, the web and that thing's own docs), talks it through
  (what it found, the choices, an idea of its own, the questions that
  decide it), and files when they agree. The task is written for the
  owner's coding agent: why, what it should do, how it is now and where,
  what the lead found with links, and what's open. A typo or a clear bug
  it still files at once.
- [x] The lead's web tools search and read pages, from the providers that
  need no key (Exa, then Parallel, Firecrawl, Keenable). Hermes had
  picked DuckDuckGo, which can't read a page.
- [x] A SOUL.md from 2.4 on gets the two new paragraphs where it still
  has hi's old ones; what the owners wrote stays.

### v2.5.32 — Apps agents can use

- [x] hi serves `/llms.txt` and `/llms-full.txt` on every team's
  addresses, from the user docs, with the app's MCP server when
  `docs/user/mcp.md` tells of one. A relay route may be one path, such as
  `/llms.txt`. (docs/specs/approved/hi_app_agents.md)
- [x] The lead has the app's tools, from its `/mcp`: `app` on
  production, only those marked read-only, enforced by the team's service;
  `app_preview` on the preview, every one. `hi team mcp` in the lead's box
  bridges Hermes to the service, which keeps the app's session and tells
  the lead when the tools change.
- [x] The app and team-app templates serve `/mcp` (`src/mcp.ts`, the
  tools in `src/tools.ts`); the app template serves `/llms.txt`, the
  team-app has `docs/user/mcp.md`. AGENTS.md says a feature gets its tool
  in the same work, and the dev box has the `hi-dev-agents` skill.

### v2.5.33 — The lead starts a task

- [x] When an owner asks in Slack, the lead starts work on a task in the
  dev box (hi team task start), as Start does on the dev page, with
  Claude Code: only for an owner, and only while no other task is in
  progress there. It answers "Task #9 is now in progress! You should
  follow the progress in the developer view: <link>", and the task gets
  a comment saying who started it.
- [x] The dev page's link #task-9 opens that task's chat; the channel's
  link never has the address's key.
- [x] A SOUL.md from before gets the new sentence: the lead starts work
  only when an owner asks.

### v2.5.34 — The lead finds hi team task start

- [x] hi team --help in the lead's box lists the lead's commands, from
  the hi-team skill's table: it showed the machine's, without task start,
  so the lead told an owner to start #9 themselves (team quarry,
  2026-10-26).
- [x] SOUL.md names the command: when an owner asks, hi team task start
  <number>.

### v2.5.35 — Questions you tap in the chat

- [x] A question in the agent's terminal shows in the chat as a card at
  the end of the conversation, not a terminal with keys: the question,
  its options to tap (with their details), boxes to tick, Claude Code's
  tabs, and "Type something" as a box for your own words. hi reads it
  from the screen (neither agent writes a question to its transcript
  before it's answered) and presses the keys: the option's number, the
  arrows to one without, or the number (Claude Code) or Tab (Codex)
  before typing. It answers only the question the page shows; one that
  changed meanwhile is refused.
- [x] Claude Code's AskUserQuestion, permission prompts and dialogs, and
  Codex's approvals and request_user_input (Plan mode), as each draws
  them (Claude Code 2.1.308, Codex 0.164); the screen and its keys stay
  under the card for anything it can't read. A question before a
  session starts, or from Codex, shows too.

### v2.5.36 — The question you're on

- [x] The card outlines the question Claude Code is on in blue: hi reads
  the screen with its colors, where Claude Code marks the tab with a
  background (team quarry, 2026-10-26).
- [x] Submit shows as done only once every question is (Claude Code
  always draws it with a tick), and a long question loses the bar
  Claude Code draws down its left.

### v2.5.37 — A task's text as Markdown

- [x] The dev page shows a task's text and its comments as Markdown, as
  the chat does, not as plain text: bold, code, links, and lists in
  lists, keeping a paragraph's line breaks as GitHub does in issues
  (team quarry, 2026-10-26).
- [x] The Markdown view nests a list indented under an item, in Files'
  previews and the chat too.

### v2.5.38 — Agents ask for the sites they need

- [x] In the dev box, hi dev allow <site> --why "<what for>" asks the
  team's owners for a site its proxy refused, and --wait waits for their
  answer. The proxy's refusal says so, and the agents' instructions and
  hi-dev-ship tell them to ask at once rather than stop and hand an admin
  a command (team quarry, 2026-10-26: Yahoo for #9).
- [x] The ask shows at the top of the dev page on every tab, and in the
  channel with the page's link (#sites); Allow reaches the box at once
  and stays for its next start (the dev box's access.json). System lists
  what the owners allowed, to remove, and what the box was refused in
  the last week that nobody asked for, to allow or dismiss.
- [x] Never inside the network: a site under .local, .internal and the
  like, or one that resolves to a private, loopback, link-local,
  NetBird (100.64.0.0/10) or metadata address, can't be asked for or
  allowed, and the dev box's proxy connects only to the public addresses
  it checked, so an allowed name can't be pointed inside later. The
  proxy's check reaches a dev box that was running at its next start.

### v2.5.39 — Quiet refusals

- [x] The dev page's refusals leave out what the box is refused on
  purpose: Claude Code's and herdr's own calls and update checks
  (api.anthropic.com around the proxy's sign-in, downloads.claude.ai,
  herdr.dev), which quarry' box was refused over a thousand times.

### v2.5.40 — A Security tab, and asks in the chat

- [x] An agent's ask for a site is a card in the chat of the work that
  asked, as a question is, not a banner over every tab; work without a
  workspace shows its asks in every chat. The Security tab counts them
  (team quarry, 2026-10-26).
- [x] A Security tab next to System: the sites the dev box reaches, the
  app's settings (its API keys) moved from System, and the team's keys
  and sign-ins, whose they are (never their values) and the command an
  admin runs to change each.

### v2.5.41 — Pictures and long pastes in the chat

- [x] A chat message takes pictures and files: pasted (Ctrl+V), dropped
  on the box, or picked with the clip, each a small preview over the box
  with ✕ to leave it out. They go into the box's `~/hi/chat/<workspace>/`
  and the agent gets their paths with the message, up to 20 MB together
  (team quarry, 2026-10-26).
- [x] A long paste (more than 12 lines or 2,000 characters) folds into
  `[pasted text #1 +40 lines]` in the box and a preview with its first
  line, which opens when clicked; Send puts it back whole. One over 48 KB
  goes as a text file.
- [x] Checked in real Chromium: pasting a picture and a log, Enter to
  send, ✕, and a phone's width.

### v2.5.42 — A chat message survives a reload

- [x] A pasted picture's preview shows: the dev page's policy now lets
  it show the browser's own `blob:` pictures (team quarry, 2026-10-26).
- [x] The message being written in the chat, with its pictures, files
  and long pastes, is kept in the browser (IndexedDB) until it's sent,
  so a reload or a restart of the browser doesn't lose it.
- [x] Checked in real Chromium under the page's own policy.

### v2.5.43 — VS Code on the dev page

- [x] A third view beside Chat and Terminal, on a wide screen: VS Code
  in the browser (code-server 4.141.0, MIT) on the workspace's worktree,
  so an owner edits by hand or works beside the agent on the same files.
  hi fetches it into the dev box's home the first time and starts it on
  a socket in /box/run, so a running box gets it without a restart; the
  dev page passes code/ through to it for the owners only.
- [x] Set up for the box: its light or dark, no workspace trust, no
  telemetry or updates, no VS Code AI chat beside the agents, saving as
  you type; Claude Code's extension from Open VSX (allowed in the box),
  so /ide in the chat links Claude to it.
- [x] HTTPS for the dev page, so VS Code's previews and extensions'
  panels show (browsers keep service workers from plain http).

### v2.5.44 — VS Code connects behind NetBird's proxy

- [x] VS Code's connection to its server (a WebSocket) closed at once
  (1006) on quarry: NetBird's proxy doesn't pass on the host the browser
  asked for, and code-server refuses a WebSocket whose Origin isn't its
  Host. hi checks the Origin as it does for the terminal, and gives
  code-server the page's own host (team quarry, 2026-10-26).
- [x] Open VSX's files come from openvsx.eclipsecontent.org now; the box
  may reach it, so Claude Code's extension installs, and VS Code running
  from before gets the box's list and the extension when its view opens
  (v2.5.45).

### v2.5.46 — The dev page on https

- [x] hi net domain <domain> --dns <provider>: a domain of the machine's
  own for its teams' dev pages, such as dev.example.com, so they're on
  https with a certificate browsers trust and nothing installed on any
  device. VS Code's previews and panels and the clipboard need it (team
  quarry, 2026-10-26).
- [x] Each team's page is https://<team>.<domain>/: hi keeps the name in
  the zone, at the team's NetBird address, and gets one wildcard
  certificate from Let's Encrypt over DNS-01 (certmagic), shared by the
  machine's teams and renewed before it ends; a failure waits 30 minutes
  before the next try. The team's peer passes 443 to the service, which
  answers TLS and passes the page on, and the owners get the new link.
- [x] The DNS provider is a setting, through libdns: Gandi, Cloudflare,
  Route 53, Hetzner, DigitalOcean, or RFC 2136. hi checks the token reads
  the zone before keeping it, on the machine only.
- [x] The production and preview addresses on https too (v2.5.49).

### v2.5.47 — The certificate's challenge, asked of the zone

- [x] certmagic looked for the DNS-01 challenge on public resolvers, which
  remembered the name as missing for the zone's negative TTL (three hours
  at Gandi), so the certificate waited; it asks the zone's own servers
  again, as Let's Encrypt does (team quarry, 2026-10-26).

### v2.5.48 — An email for Let's Encrypt

- [x] hi net domain asks, after the provider's token, for an email
  Let's Encrypt writes to if the certificate's renewal keeps failing
  (optional); hi net domain --email <address> sets it alone. With one,
  certmagic doesn't ask for it in the service's log.

### v2.5.49 — Production and the preview on https

- [x] With a domain (hi net domain), production is on
  https://<team>.<domain>/, the preview on <team>-preview, and the dev
  page on <team>-dev, each name in the zone at the team's NetBird address
  under the same wildcard certificate. The service passes each name on
  the peer's 443 to its address's relay; the http addresses on the
  NetBird name keep working.
- [x] The links move in place: production and the preview keep running,
  with their new links on the dev page. A dev page on https from v2.5.46,
  at <team>.<domain>, moves to <team>-dev, and the owners get its new
  link.
- [x] In NetBird's Access Control, the people's policy needs TCP 443 too.
  The three names share that port, so the dev page's check of an owner's
  link is its gate there.

### v2.5.50 — Jobs in words on the dev page

- [x] The system panel's Jobs showed hi's own record of them, as JSON
  (team quarry, 2026-10-26). It lists production's and the preview's
  jobs, a line each: "prices in the preview: done, 5 of 5 tickers, 4 min
  ago", with where a blocked or failed one stopped and why, and its
  incident. hi dev status says the same.

### v2.5.51 — A Data tab

- [x] The dev page could copy the preview's data to production but not
  production's to the preview (team quarry, 2026-10-26). A Data tab has
  both folders side by side, what each holds and when it was written,
  and what the preview's is a copy of; **Copy production's data to the
  preview** and **Copy the preview's data to production**; **Take a
  snapshot now** and the newest snapshots, with the admin's command to
  restore one; and whether the preview starts empty at every release.
  The Release tab keeps releasing.

### v2.5.52 — The dev page in VS Code's dark

- [x] The dev page followed the system's light or dark, beside a VS Code
  that did the same on its own (2026-10-26). The page is dark always, in
  VS Code's Dark (Visual Studio) colors: the title bar, editor-like tabs,
  its buttons, inputs, lists, menus and scroll bars, Consolas-style code,
  and the terminal in VS Code's terminal colors. VS Code in the Code tab
  opens in the same theme; a box's settings from before move to it.

### v2.5.53 — An agent that starts isn't an error

- [x] Starting a task's agent on the dev page said "the workspace is
  there, but claude didn't start: ... no answer" while Claude ran fine in
  it (team quarry, 2026-10-26). herdr's pane run says nothing when it
  works, and hi read the silence as a failure. hi goes by how it ended,
  for a task, for words with no task, and for resuming a session.

### v2.5.54 — The dev page in VS Code's cards

- [x] The dev page and VS Code beside it didn't match (team quarry,
  2026-10-26): VS Code 1.141 draws its parts as rounded cards floating
  in a shell, 4px apart, in its 2026 Dark, and the page was flat, square,
  in Visual Studio Dark's colors. VS Code never had Visual Studio Dark
  either: hi moved a box's settings to it only when it started VS Code,
  not when VS Code was running already, so it kept following the
  browser's dark, which is 2026 Dark. The page is VS Code's shell now: its
  title bar's height and colors, the tabs quiet with the open one on a
  rounded wash, each tab a card, the workspaces a side bar card beside the
  chat's and the terminal's, and VS Code itself in the shell with the
  page's gap to it; buttons, inputs, lists, badges, menus, and dialogs
  rounded as VS Code's are, all in 2026 Dark. VS Code is set to 2026 Dark,
  and a box's settings move to it whenever the page starts VS Code or
  finds it running.

### v2.5.55 — The Code tab stacked again on a tablet

- [x] On an iPad held upright the Code tab's chat, terminal, and VS Code
  were strips at the top of the screen (team quarry, 2026-10-26). v2.5.54
  gave the tab's layout a stronger selector than the narrow screens'
  rule, so at 900px and less it kept two columns but took the narrow
  rule's rows, and everything sat in the first, sized to its content. The
  narrow rule has the same selector now: the workspaces above, the chat,
  the terminal, or VS Code filling the rest.

### v2.5.56 — Help where it's asked for

- [x] `hi init --help` printed "see `hi compute help`" and exited 2: init
  shares compute's flag parsing, which turned --help into that message
  before init could print its own usage. It prints init's usage now, and
  `hi server <command> --help` points at `hi server help`.
- [x] `hi compute serve` on Hugging Face said the model "runs after 30m at
  21:05"; it says "It stops after 30m at 21:05", or that it has no time
  limit.
- [x] `hi help` describes hi team as it is since 2.4 (owners build in the
  dev box; the lead helps the people) and lists `hi net domain`;
  `hi server` names Shadeform beside RunPod for provider keys; and
  `hi update --restart` and `--no-restart` say they restart teams too.

### v2.5.57 — No machine called --help

- [x] `hi compute ssh --help` (and `status` and `wait`) took `--help` for
  a machine's name and asked every signed-in provider for it, failing on
  one whose token had expired; `stop`, `logs`, `hardware`, and the rest
  said "see `hi compute help`" and exited 2. `hi compute <command>
  --help` prints compute's usage now; a run's own arguments after `--`
  still go to the script.

### v2.6.0 — Adopt a folder

Spec: [hi_app_adopt.md, A folder on this machine](specs/approved/hi_app_adopt.md#a-folder-on-this-machine).
Moving team helpdesk from hi 1.x showed the need: its code, in a clean
team, without the old history or release tags.

- [x] `hi team adopt <name> <folder>` copies a folder on this machine into
  the team's repository as one commit: what git would commit there, or
  every file but caches outside git, never `.git`. Files that look like
  secrets (`.env`, keys, `.npmrc`, `credentials*.json`) and links that
  point outside it stay behind, listed under "left out". The folder is
  only read, with git's fsmonitor and hooks off.
- [x] The rest is an adoption: the summary, the team's rules around the
  project's own, v0, `--github`, and the survey. `adopted.local` in
  team.json; `hi team upstream`, `hi dev upstream`, and `hi dev propose`
  say there's nothing to keep up with, and the daily fetch skips it.
- [x] `hi team new`'s code step still clones a folder, with its history.

### v2.6.1 — No private organization in hi

- [x] `hi skill`'s verified owners no longer list a team's own GitHub
  organization. The hi server sends the GitHub owner of each template
  source with its catalog (`owner`), devices cache it beside the
  templates, and skills from those owners are marked ✓; `hi disconnect`
  forgets them with the cache.
  Spec: [hi_skills_sh.md](specs/approved/hi_skills_sh.md).

### v2.6.2 — Viewers in VS Code

- [x] VS Code on the dev page gets viewers from Open VSX, each pinned to
  a version: PDFs (`mathematic.vscode-pdf`, pdf.js 6.2 under a strict
  CSP), CSV as a table and in colours (`janisdd.vscode-edit-csv`,
  `mechatroner.rainbow-csv`), Mermaid in Markdown's preview
  (`bierner.markdown-mermaid`), and notebooks' rich outputs
  (`ms-toolsai.jupyter-renderers`). They go in beside Claude Code's, once,
  and again when hi's list changes. They draw in webviews, so they need
  the team on https; on http the view says so. Checked in Chromium on
  team quarry.
- [x] Not taken: `tomoki1207.pdf` and `cweijan.vscode-office` (pdf.js
  older than 4.2.67 with eval allowed, CVE-2024-4367; vscode-office also
  takes over Markdown's editor), `battlecook.omni-viewer` (the default
  for some 70 formats, audio and video among them), and
  `qwtel.sqlite-viewer` (its own licence, with a paid tier).

### v2.6.3 — Updates see a new release

- [x] `hi update` said "up to date" a quarter of an hour after v2.6.2 was
  out: GitHub answers a `/releases/latest` request without an `Accept`
  header from a stale cache, and Go's client sends none. hi sends
  `Accept: */*` now, as browsers and curl do.

### v2.6.4 — A new team under a renamed team's name

- [x] A team renamed with `hi team rename` keeps its memory bank and its
  snapshots under the name it was made with, so `hi team new` with that
  name again shared them with it. The new team is made as `<name>-2`
  (then `-3`, and on) instead: its own memory bank and snapshots.

### v2.6.5 — A setup like hi install's, and a lead with a name

- [x] At a terminal, `hi team new` asks as `hi install` does: a field at a
  time, checked as you answer, with why under it when it isn't right; a
  list for the agents, providers, sign-ins, efforts, and the project; a
  hidden field for tokens. Without a terminal it asks a line each, as
  before. Without a name, it asks for the team's first.
- [x] The Slack manifest is YAML, 32 lines instead of 70, and the setup
  offers to copy it to the clipboard (OSC 52: over SSH, and through tmux
  with `set-clipboard on` or `allow-passthrough on`).
  `hi team manifest` prints YAML too; the folder keeps
  `slack-manifest.json`.
- [x] The lead can have a name of its own, such as a person's: the
  setup's first question. The Slack app has it, its handle is the name in
  the letters Slack allows (Maja Ström is `@maja-strom`), and its soul
  and the app's helper use it. team.json keeps it as the lead's `name`.

### v2.6.6 — The setup asks what the addresses are named

- [x] `hi team new` ends with a Network step: the NetBird setup key, then
  what the team's addresses are named. When the machine has a domain
  (`hi net domain`), it offers it, on https; or a host name the IT team
  keeps in its DNS by hand, pointing at the team's NetBird address, on
  plain http with the NetBird name's ports; or the NetBird name itself.
  Before, every team on a machine with a domain went on it, unasked.
- [x] `hi team addresses <team> [domain|netbird|<host>]` shows or changes
  it for a team made before, and restarts the team to move them.
  team.json keeps it as `addresses`.

### v2.6.8 — The Slack app without the agent experience

- [x] A team's Slack app has Slack's Agent experience off, and its MCP
  server: the manifest has no `agent_view`, no `assistant:write`, and no
  `app_context_changed`, and hi no longer asks an app for them. The lead
  shows it's working with a reaction on the message; Slack's "thinking…"
  line under the reply box needs the agent experience, which an owner
  can turn on in the app's settings. Apps made before keep theirs.

### v2.6.9 — An idle agent's calls aren't a box being steered

- [x] `hi server watch` counted every connection a box was refused, so
  Claude Code sitting idle in a dev box, calling api.anthropic.com around
  hi's proxy every few seconds, opened "refused 21 connections in 10
  minutes". The hosts hi refuses on purpose (the agents' and herdr's own
  calls, which the dev page already leaves out) don't count now.

### v2.6.10 — An image's advisory with a fix that works

- [x] `hi team rebuild <team>` builds hi's base image again from a fresh
  Ubuntu, with no cached layers and Ubuntu's packages upgraded, and
  restarts the team on it. Its preview and production move to the new
  image within minutes, on the same addresses, and production's bill is
  made again, so the server's next match closes what the rebuild fixed.
  It names the machine's other teams still on the old image. The base
  image upgrades Ubuntu's packages at every build now. The dev box's
  image follows the base image's ID, so `hi team dev <team> restart`
  moves it too.
- [x] An image advisory's incident said to `podman rmi` the image and
  `hi team up`. That fails while the team's boxes use the image, and
  `hi team up` doesn't build again anyway. It says `hi team rebuild` now,
  and its title says the package is in hi's base image, not the app.
- [x] One CVE was two incidents: Ubuntu's notice (USN) and its record of
  the CVE. Advisories about the same CVEs in the same package are one
  now, which names the others ("also USN-8956-1").
- [x] The weekly report said "0 with a fix" above "4 of them with a fix".
  It counts the open incidents now, says what its counts leave out, and
  how each image's count changed since the last report.
- [x] An advisory's summary is cut at 200 characters, not bytes, so the
  message never has half a character.

### v2.6.11 — A match a restart cut off is tried again

- [x] The hi server took a team's new bill and was restarted while matching
  it; having tried, it waited an hour to try again. A match that didn't
  end is tried again when the server starts.

### v2.6.12 — A box's user who is root by another name

- [x] Boxes run as the user who runs hi (`--userns=keep-id`), so an
  escape from one is that user. On gpu1 that user was in the docker and
  lxd groups, either of which is root without a password. `hi team up`
  now warns when the user is in docker, lxd, or incus-admin, and gives
  the `sudo gpasswd -d` an admin runs.

### v2.6.13 — Owners, developers, contributors, and viewers

Spec: [hi_app_dev_access.md](specs/approved/hi_app_dev_access.md).

- [x] **Developers**, whom owners set on the dev page's new People
  section (Security tab) or with `hi team access <team> <@user>
  developer`, work in the dev box and on the dev page as owners do, but
  don't release, roll back, or change production's data or settings, the
  team's keys, the sites the box reaches, the addresses, or who is a
  developer. One gate in front of the dev page lets a developer use only
  the routes named as theirs; every other route, and any added later,
  is the owners'. The page hides the owners' buttons and the Data tab.
- [x] Terminal, VS Code, agent chat, starting work, uploads, and SSH are
  one level: they all run in the same box. The page and `hi team access`
  say that a developer can read production's data through a preview,
  unless the preview starts empty.
- [x] Taking a level away counts at once: links and the SSH key end, the
  next click is refused, and an open terminal or VS Code closes within
  15 seconds, also when `hi team access` changed it. The channel hears
  each change made on the page.
- [x] Developers' SSH keys go into the dev box with the owners', set on
  the dev page (Your SSH key) or with `hi team access <team> key`; the
  lead starts work in the dev box for a developer too.
- [x] **Contributors**, everyone in the channel, get their own links from
  `/hi-<team>` (only owners did). Signed in, the helper's **Report** files
  what they send as a task at once, with their name, the page, the
  version, their browser, and what they pointed at and attached, and the
  channel hears ":lady_beetle: @Anna reported #31". An owner can stop
  someone's reports (`none`), which also ends their links.
- [x] **Viewers**' anonymous Feedback only reaches the channel, for
  people to handle: the lead no longer files it on its own.

### v2.6.14 — People are people

- [x] The dev page's People listed the team's own lead as someone
  in the channel an owner could make a developer. The channel's members
  are its people now: bots and apps, Slackbot, and deactivated accounts
  are left out, from the same users.info call that names them.

### v2.6.15 — Levels are given, on a table of everyone

- [x] Being in the team's channel gives nobody a level any more: owners
  tick Contributor for each person, as they do Developer. Without a
  level, someone can use the app and ask the lead questions, but the
  lead files no tasks for them (`hi team web may` tells it), doesn't
  answer their DMs, and `/hi-<team>` gives them no link. `team.json` has
  `contributors` in place of `no_reports`; a team's contributors start
  empty.
- [x] The dev page's People is a table: everyone with a level and
  everyone in the channel, owners first, then developers, contributors,
  and the rest, each by name, with a search box and a radio per level.
  Owner stays the machine admin's. Making a developer, taking a
  developer down, or taking a level away asks first; the channel hears
  every change.

### v2.6.16 — One sentence, then the next

- [x] Taking a developer's level read "…the lead doesn't take their
  requests: their SSH key is out of the dev box…". What ended is a
  sentence of its own now: "U07ANNA has no level in team demo; they
  don't report, and the lead doesn't take their requests. Their SSH key
  is out of the dev box, and their private links have ended."

### v2.6.17 — A name for each address, and Stage

Spec: [hi_app_addresses.md](specs/approved/hi_app_addresses.md).

- [x] `hi team addresses <team> names <production's name>` gives each
  address a name of its own, which the IT team keeps: production at the
  name, Stage at `stage.` and the dev page at `dev.` under it, or any
  three names (`production= stage= dev=`). For an IT team that won't put
  several ports on one name.
- [x] Both ways an IT team points them work at once: A records to the
  team's NetBird address, where port 80 now sends each name to its
  address, or their reverse proxy to the ports as before. `--https` is
  for TLS ended in front: the links say https. The setup asks it as a
  fourth choice, and `hi team addresses <team>` prints what to ask the IT
  team for.
- [x] **Stage** is what the preview is called where people read it: the
  dev page, the Slack links, the lead's words, and the help. Commands
  take `stage` and `--stage` as well as `preview`.

### v2.6.18 — A fresh start

- [x] hi's repository starts over from this version, with no history
  before it. The docs, specs, and tests name no real organisation, team,
  machine, or person: teams are demo, orbit, quarry, helpdesk, and
  bulletin, machines gpu1 to gpu3, and domains example.com and
  corp.example.

### v2.6.19 — Room for real loads

- [x] A team's dev box ran its app's tests on real data and had a
  process killed for memory three times in two minutes, at the dev box's
  8 GB. The dev box has 16 GB unless the team sets its own, and
  `hi team limit <team> memory dev|app <size>` sets the dev box's, or
  Stage's and production's boxes', for one team, up to three quarters
  of the machine. Running boxes get the new limit at once (`podman
  update`), so an agent at work isn't stopped.

### v2.6.20 — Pro Devs and Vibe Devs

- [x] A developer is a **Pro Dev** (the agents' Chat, the terminal, VS
  Code, and SSH into the dev box) or a **Vibe Dev** (the agents' Chat
  only), set on the dev page's People table or with `hi team access
  <team> <ID> pro|vibe`. A Vibe Dev's page has no terminal or VS Code and
  opens no terminal; the gate refuses them those routes and an SSH key,
  and a Pro Dev moved to Vibe Dev loses their open terminal and their
  key. The agents still run commands for a Vibe Dev: it's a simpler
  view, not a wall.

### v2.6.21 — Submit from the chat

- [x] Claude Code's review of a question's answers ("Ready to submit your
  answers?") has no "Esc to cancel" under it, so herdr didn't call the
  agent blocked and the chat showed nothing while it waited. The chat
  reads Claude's screen whatever herdr says, and shows its questions,
  the review too, whenever their tabs are on it.

### v2.6.22 — Background tasks as notes

- [x] When a command Claude Code left running finishes, Claude Code puts
  a `<task-notification>` in the person's turn, and the chat showed its
  raw tags as a message from them. It shows a note with its summary.

### v2.6.23 — Files as settings

- [x] `hi team env <team> --file KEY=<path>` gives the app a file, such
  as a MongoDB Atlas X.509 certificate with its private key: hi keeps it
  with the team's settings, the preview's and production's boxes get it
  read-only at `/hi-files/KEY`, and `$KEY` holds that path. `--preview`
  and `--production` work as for values; the dev box, the repository,
  and snapshots never get it. The dev page's settings form takes a file
  too.

### v2.6.24 — A database from the dev box

- [x] The dev box reaches a database on the internet that speaks TLS on
  MongoDB's port, such as MongoDB Atlas, once the owners allow its name
  (`hi dev allow`): its proxy answers the box's DNS for allowed names and
  their SRV records' shards, and joins the driver's TLS connection to the
  name it asks for, end to end, so an X.509 certificate signs in. Other
  names don't resolve.
- [x] `hi team env <team> --dev` gives the dev box settings and files of
  its own, such as a test database's user; it never gets the app's.
- [x] A dev box started before this version gets its DNS from its next
  start (`hi team dev <team> restart`).

### v2.6.25 — Allowing a site from the machine

- [x] `hi team dev <team> allow <site> [--why <what for>]` allows a site
  or a database's name for the dev box as the owners do on the dev page,
  `--remove` takes one off, and with no site it lists them and the asks
  waiting. The guide had pointed admins at `hi box allow
  team-<team>-dev`, which never named the dev box.

### v2.6.26 — Agents read .env.example

- [x] New projects' Claude Code settings denied reading `.env.*`, which
  took `.env.example` too, the file the rules tell agents to add a
  setting's name to. They deny `.env`, `.env.local`, `.env.*.local`, and
  the development, production, staging, and test variants instead;
  `hi init --update` brings a project's unedited settings up to them.

### v2.6.27 — Opus in the dev box

- [x] Claude Code in the dev box ran on Sonnet unless someone picked a
  model: it sees a placeholder for the team's sign-in, not its plan, so
  it took the API's default. hi sets Opus in the box's settings when
  nobody chose one, at each start of the team; an owner's `/model`
  choice stays.

### v2.6.28 — Pictures in the terminal

- [x] A picture pasted into the dev page's terminal went nowhere: Ctrl+V
  reached the box as `^V`, and Claude Code looked for a picture in the
  box's clipboard, which is empty. Ctrl+V is the browser's paste now; a
  picture goes into the box (`~/hi/chat/terminal/`) and its path is
  pasted, which Claude Code takes as the picture. Text pastes as before.

### v2.6.29 — An ops channel

- [x] A team can have a second Slack channel for operations and
  security (hi_app_ops.md, release 1): incidents and everything in their
  threads, jobs' and workers' notices, sign-ins that stopped, snapshots'
  warnings, access changes, and the dev box's site asks go there, and the
  main channel keeps releases, Stage, tasks, ideas, and the app. The
  wizard asks for it; `hi team ops <team> <ID>|off` sets it later. The
  lead talks in both, plainly in main and technically in ops.

### v2.6.30 — Permissions in ops only

- [x] Changes to permissions are said only in the ops channel: hi's posts
  about levels, access, addresses, sites, and keys go nowhere else, and
  the lead's skill says it discusses them only there or in a DM. The
  snapshots' warnings and production getting a copy of the preview's
  data move to ops too.

### v2.6.31 — Heartbeats

- [x] A team's heartbeat and the machine's (hi_app_ops.md, release 2):
  a GET to a service such as healthchecks.io, which alerts when they
  stop. The wizard's last step asks for both; `hi team heartbeat <team>
  <url> [--every 1m]` sends the team's from its service while it runs,
  and `hi heartbeat <url> [--every 5m]` the machine's from a systemd user
  timer. Only the URL's host is ever shown. `hi team status` says when a
  team has none.
- [x] An owner's answer to a dev box's site ask is said in the ask's
  thread.

### v2.6.32 — The team watches itself

- [x] The hi server's health, network, and advisory rules run in each
  team's broker, on its own machine (hi_app_ops.md, release 3), and
  every incident they open is the team's, in the ops channel. Teams send
  the server nothing; it answers an old team's heartbeat with 410 and
  closes what it had open for it. `hi team watch`, `hi team freeze`,
  `unfreeze`, `pause`, and `unpause` work from the machine.

### v2.6.33 — Only unplanned restarts

- [x] The watcher's restart rule counts only the starts nobody asked for
  (a crash, a kill, a lost machine): a stop systemd asks for, for an
  update, `hi team up`, or `hi team down`, marks the next start as
  planned. A day of releases no longer opens an incident.

### v2.6.34 — The server watches nothing

- [x] The hi server's watch is gone (hi_app_ops.md, release 4): its
  endpoints answer 410, and `hi server watch`, `/hi teams`, ntfy pushes,
  the dead-man's switch, and the OpenRouter keys it made, with revoke,
  rekey, and cut off, are removed. The rules live on as each team's
  watcher. `hi server init` suggests `hi heartbeat`, and `hi server run`
  says what replaced an old watch.

### v2.6.35 — One Release button, and buttons that spin

- [x] The dev page's Release tab has one Release button, in Production's
  row with Set dev back to production beside it, owners only; the card
  below lists the releases alone. Releasing shows "Releasing v5…" there
  with a spinner until production runs it.
- [x] A button that asks hi for something (Open, Done, Ship to Dev, Try
  on Stage, Show dev, roll back, Make public, an incident's Restart and
  Close) spins and waits until hi answers, even when the page refreshes
  meanwhile.

### v2.6.36 — Templates pass their own check again

- [x] The templates' `.claude/settings.json` lists what agents may not
  read one per line, as biome formats it: since v2.6.26, a new web, app,
  or team app project failed its own `make check` until `make fix`.

### v2.6.37 — The chat sees a question at once

- [x] Behind the chat, VS Code, or another tab, the dev page's terminal
  takes the size its panel would have, not xterm's 80×24: Claude Code
  drew a question into a pane too small to hold it, which the chat
  couldn't read until the Terminal view had been opened once.

### v2.6.38 — No session recap in the dev box

- [x] Claude Code in the dev box starts with its session recap off
  (`awaySummaryEnabled: false`), as it starts on Opus: the chat and the
  channel say what happened while you were away. An owner who turns it
  on in `/config` keeps it on.

### v2.6.39 — Room to write in Start something new

- [x] The dev page's Start something new box starts small, grows tall
  when you click into it, and grows with what you write, up to most of
  the window. The explainer is gone, and the agent choice and Start
  share a row.

### v2.6.40 — Start something new is a task, with pictures

- [x] Start something new files what you wrote as a task, its first line
  the title, and starts it like one: the task's branch (`12-…`, no more
  `adhoc-…`), its worktree, and the agent told to read it. Done ✓ closes
  it.
- [x] Pictures paste (or drop) into its box as **Image #1** pills, with
  previews along the box's bottom; ✕, Backspace, or Delete takes one
  out. They go with the task as its files, `[image: image-1.png]` in its
  text where each was.

### v2.6.41 — Who asked, and who started it

- [x] Tasks shows who asked for a task, from its "Asked by … in the
  channel" or "Filed by … on the dev page", not the forge's account the
  lead files it as; the task's page says both, and the search finds
  either. `hi team tickets <team> show` says it too.
- [x] hi keeps who started each task's work (the owner or developer on
  the dev page, the one who asked the lead, or the machine's admin), and
  the Code tab's workspace says "Started by …"; Tasks says so when it
  isn't who asked. A start on the dev page leaves a note on the task, as
  the lead's does.

### v2.6.42 — Names beside member IDs

- [x] `hi team access` and `hi team owners` say each member's name
  beside their Slack member ID: the name hi has from the links it sent
  them, else Slack's. An admin, or an agent, sees who is who without
  looking IDs up.
- [x] `hi team owners <team> add` makes someone an owner only: a Pro
  Dev, Vibe Dev, or contributor level they had goes, so they aren't
  listed twice.

### v2.6.43 — Pictures as pills in tasks too

- [x] New task and a task's notes take pictures as Start something new
  does: pasted, dropped, or picked, each is an **Image #1** pill where it
  went (**File #2** for another kind), with previews along the box's
  bottom; ✕, Backspace, or Delete takes one out. The text says
  `[image: image-1.png]` where each was, and the files go with it.

### v2.6.44 — Allow a site from Slack, and the agent hears it

- [x] The dev box's ask for a site has **Allow** and **Say no** buttons
  in the ops channel; an owner's click answers it as on the dev page.
  hi's plugin for the lead hears the click and asks hi, which checks the
  one who clicked is an owner, and that the button brings the ask's key,
  which only the buttons carry: the lead can't answer one by itself.
  Then the post says who answered, in place of the buttons.
- [x] An agent whose `hi dev allow --wait` stopped waiting hears the
  owners' answer in its session, as if typed in its chat; one that still
  waits hears it there, and nothing else.

### v2.6.45 — Rewind, as a timeline beside the chat

- [x] Beside a Claude Code conversation in the Chat view (on a wide
  screen), **Rewind** lists its messages as a vertical timeline: each
  with when, and what the code did after it, counted from Claude Code's
  checkpoints (`~/.claude/file-history`) as its `/rewind` counts them.
  A message opens to **Code and chat**, **Chat only**, or **Code only**;
  the confirmation says what the code goes back by.
- [x] hi drives `/rewind` in the terminal: Esc Esc opens it (clearing
  what's typed first), the message is as many up from "(current)", and
  hi checks the one chosen is the chat's, picks the option by its name,
  and clears the message Claude Code puts back in its prompt. It goes
  to the chat's box instead. Anything unexpected, and it backs out with
  Esc, having changed nothing.
- [x] The chat shows the conversation's branch: a transcript keeps what
  a rewind took out, and a message after it follows an earlier one. hi
  walks the newest record's parents (across compactions), and until the
  next message, remembers the rewind itself.
- [x] Codex 0.164 can edit a previous message (a fork of the
  conversation) but keeps no checkpoints of the code, so the timeline is
  Claude Code's only.

### v2.6.46 — A message sent while Claude works stays in the chat

- [x] A message sent from the chat while Claude is at work is in the
  transcript as a queued command (an attachment Claude reads with its
  next tool's result), not a message of its own, so the chat dropped it
  once its "sending" bubble went. The chat shows it where Claude read
  it, with its pictures' paths.

### v2.6.47 — No AutoFill bar over an iPad's keyboard

- [x] Safari on an iPad put its AutoFill bar (passwords, cards,
  addresses) over the keyboard while typing in Start something new, a
  box inside a form with the agent's radio buttons. The start card is no
  longer a form (Start and Ctrl+Enter still send), and the boxes for
  Start something new, New task, a task's notes, and the chat ask for no
  AutoFill.

### v2.6.48 — Vibe Devs and Pro Devs release

- [x] Release on the dev page is for every builder: owners, Pro Devs,
  and Vibe Devs. The click is their yes, logged with their name, as an
  owner's was. Starting production with Stage's data at the first
  release, rollbacks, and setting dev back to production stay the
  owners'; the server refuses them for a developer, and the page hides
  them.
- [x] The dev box's skills, `hi dev`, the lead, the guide, and the site
  say who releases now.

### v2.6.49 — hi agent agy: Antigravity, on a Google AI plan

- [x] `hi agent agy` runs Google's Antigravity CLI in a box, as the
  fourth agent after Claude Code, Codex, and Hermes, on the Google AI
  Pro or Ultra plan it's signed in with. `hi install agy` installs it;
  `agy` once signs in.
- [x] The box gets a copy of the Google sign-in
  (`~/.gemini/antigravity-cli/antigravity-oauth-token`), a trusted
  folder, and the hosts agy needs (`daily-cloudcode-pa.googleapis.com`
  and the token's refresh). Its telemetry (`play.googleapis.com`) is
  refused; measured on agy 1.4.11, 2026-10-30.
- [x] The task goes as `-p`'s value (agy can't read it from stdin), or as
  a file it reads past 100 KB. The JSON result is the report: the answer,
  the conversation, tokens, and an ERROR turn as a failure with why.
- [x] `--model` (such as `gemini-4-argon-high`) and `--effort` pass
  through; best-of, review, and brainstorm take `agy` in `--agents`.

### v2.6.50 — The terminal connects again by itself

- [x] When the dev page's terminal closes (the box restarted, the
  network dropped), it says why and connects again every second until a
  try works, then the notice goes. Connect again still tries at once. A
  locked page, or a Vibe Dev's, doesn't retry. The chat already polls
  every 1.5 seconds and carries on after a failed poll, so it needed
  nothing.

### v2.6.51 — gemini-api in Antigravity's boxes

- [x] An agy box gets Google's Gemini API CLI (`gemini-api`) when this
  machine has it (`hi install gemini-api`, the release checked against its
  sums) and a key (`hi agent token gemini`): video, speech, music,
  transcripts, analysis, and deep research, beside agy's own images and
  web search on the plan.
- [x] The key stays outside the box: the box's `gemini-api` is a wrapper
  with the proxy as its `--server-url` and a placeholder key, and the
  proxy puts the key on each call and sends an upload's session address
  back through itself. Webhooks, triggers, credentials, environments, and
  agent definitions are refused.
- [x] A `gemini-api` skill in the box (Google's agent instructions, what
  each command is for, and that calls are billed) tells agy when to use
  it, so a task only says what it wants.
- [x] agy's own Google sign-in doesn't reach the Gemini API: Google
  answers ACCESS_TOKEN_SCOPE_INSUFFICIENT to its token (tried
  2026-10-30). Tried end to end with a placeholder key: agy saw the skill,
  its call went through the proxy, and Google answered for the key the
  proxy put on.

### v2.6.52 — hi update sees a new release right away

- [x] `hi update` said v2.6.50 was up to date minutes after v2.6.51 was
  out: GitHub caches its latest-release redirect for each Accept header,
  and `*/*` was stale while `text/html` wasn't. It asks with three, takes
  the newest, and when that is no newer than itself, GitHub's API has the
  last word (one call, only then).

### v2.6.53 — The team's agents ask Antigravity for assets and research

- [x] `hi dev agy "<task>" [--file <path>]...` in the dev box: the
  broker runs `hi agent agy` on the machine, in a folder of its own with
  copies of the files (read through `os.Root`, so a link in the box can't
  reach the machine's files), waits, removes the box, and puts what it
  made in the box's `~/hi/agy/<id>/`. The command waits and prints what
  it made.
- [x] `hi team agy "<task>"` for the lead: for someone with a level in the
  team, with the thread's files; hi posts what it made in the thread and
  wakes the lead there. The lead reads it all in `/team/agy/`.
- [x] The `hi-dev-agy` skill for Claude Code and Codex, a section in the
  lead's skill, and one in the workstation `hi` skill: what it can make
  (game assets, logos, speech, music, video, PDFs, research), to ask the
  person first (it's the machine's Google plan and Gemini key), and that
  an app's own features call models at run time instead.
- [x] One run at a time per team; a run going when the team restarts is
  waited for again. Tried for real: a coin icon for a game, from a brief.

### v2.6.54 — The lead gets the app's tools while the app starts

- [x] On a team's restart, a lead whose app was still starting got the
  app's 503 for its tools three times in a few seconds; Hermes parked
  the server and tried again only five minutes later, so the lead was
  without the app's tools that long (team demo, 2026-10-30). The
  bridge now asks again every 2 seconds, for up to 45, while the app
  answers 503, inside Hermes' 60 seconds for a first connection. An app
  that doesn't come up is reported as before, after the wait.

### v2.6.55 — hi org: one name for the organization

- [x] `hi org` replaces `hi server`, `hi connect`, and `hi disconnect`:
  `hi org join`, `status`, `key`, `slack link`, and `leave` on any device,
  and every `hi server` subcommand, unchanged, on the server box. `hi
  help` lists one line instead of three, and `hi org help` groups the
  commands by where they run.
- [x] The old names still run the same code, with the same output, and
  print nothing extra: `hi server run` runs under systemd on every org
  server so far. They are gone from `hi help`, the usage, every error and
  hint, Slack's messages, and the `hi` skill; a test checks the sources'
  strings.
- [x] `hi org init` prints a unit that runs `… org run`, under the same
  name, `hi-server.service`; `hi update` restarts a stale server started
  either way. State, `HI_SERVER_DIR`, the device's connection, and the API
  are unchanged, so this release's clients and servers work with the
  last one's, both ways (checked with v2.6.54).
- [x] `hi org data add <hf-org>` says which org it means.
  Approved spec: [hi_org.md](specs/approved/hi_org.md), release 1.

### v2.6.56 — hi serve llm: serving a model has its own command

- [x] `hi serve llm <recipe | owner/repo-GGUF --quant Q>` serves a model,
  with every option `hi compute serve` had; `hi compute serve` is another
  name for it. `--on local` and `--on auto` say they aren't built yet.
- [x] `hi serve ls [--json]` lists the models you serve: the machine, the
  model's id, its API (an `hf.jobs` URL, or a tunnel and the command that
  opens it again), and when it stops. A model is recorded when it starts,
  so one that failed still has `hi serve logs`; machines that are gone
  are forgotten.
- [x] `hi serve logs` and `hi serve stop` take only a model hi serve
  started, so `stop` never takes another machine; the guide, the
  reference, and the `hi` skill use the new commands.
  Approved spec: [hi_org.md](specs/approved/hi_org.md), release 3.

### v2.6.57 — hi org: what was kept as hi server gets the new name

- [x] The org server's state moves from `~/.local/state/hi/server` to
  `~/.local/state/hi/org` when `hi org run` starts, with a link at the old
  path for older binaries and units; `HI_ORG_DIR` is read before
  `HI_SERVER_DIR`, and a folder of the admin's choosing stays put.
- [x] On a terminal, `hi update` on the server box offers to replace
  `hi-server.service` with `hi-org.service`, written from the old unit
  with anything the admin added, and starts the old unit again if the new
  one doesn't come up. `hi heartbeat`, `hi org wall`, and the Slack setup
  find either.
- [x] A device's `server.json` becomes `org.json` the first time it is
  read; `hi q` saves its provider as `org` and still takes `server`; the
  Slack app's manifest and Home tab say hi org.
- [x] `hi server`, `hi connect`, and `hi disconnect` name their `hi org`
  form on a terminal, and print nothing new for scripts and units. They
  are never removed.
- [x] The Go files and identifiers named for the org, in a rename-only
  commit.
  Approved spec: [hi_org.md](specs/approved/hi_org.md), release 5.

### v2.6.58 — a device's org.json stays the one in use

- [x] When an older `hi` saves `server.json` over the link to `org.json`,
  the next read moves the newer copy in and links it again.
- [x] Two tests no longer read the developer's own `~/.config/hi`.

### v2.6.59 — hi serve llm --on local

Spec: [hi_serve.md](specs/approved/hi_serve.md), release 1. Tried on a
Strix Halo that runs no teams (2026-11-02): qwen3.8-flash-next ready in
14 s with a warm page cache and 28 s after a reboot, 24 tokens/s.

- [x] Recipes are JSON files under `recipes/<kind>/`, with an entry per
  place they run: `qwen3.8-flash-next` moved out of Go, and rented
  serving passes llama-server the same arguments as before.
- [x] `hi serve llm <recipe> --on local` checks the machine from evidence
  (the kernel's GPU, `/dev/kfd` and `/dev/dri`, the render and video
  groups, Podman 5 with `crun`), then the memory, against the recipe's
  measured need, less what teams' boxes may still take and 8 GB, and the
  disk, before anything downloads. It names the `hi install` that adds
  what's missing.
- [x] It downloads the model on the host, at the recipe's commit,
  resumably, and checks every file against the Hub's SHA-256; a file in
  place is checked once.
- [x] The server runs in a box on an internal network with no way out, no
  capabilities, a read-only root, the model read-only, a host-side memory
  limit, and `oom_score_adj` 1000, behind a front (hi in a second
  container) that publishes it on `127.0.0.1`. Both are Quadlet user
  units; a box the kernel killed for memory stays stopped.
- [x] `hi serve ls` shows local and rented servers with their state;
  `status`, `logs`, `stop` (keeps it, and it doesn't start at boot),
  `start` (same port, memory checked again), `rm`, `detect`, `recipes`,
  `pull`, `models`, and `models rm` (refused while in use). `--max`
  stops a local server with a persistent timer.

### v2.6.60 — hi serve shares a local model, by hand or through the org

Spec: [hi_serve.md](specs/approved/hi_serve.md), releases 2 and 3, built
together since both change the front and its keys. Tried on a Strix Halo
that runs no teams (2026-11-02), from a second machine over NetBird and
through a scratch org server.

- [x] `--share` also publishes the front on the NetBird address, where it
  takes a key; on `127.0.0.1` it still takes none. The key is a file in
  `~/.config/hi/serve/<name>/` that only the front mounts, printed once to
  hand over; `hi serve key <name>` prints it again and `--new` replaces it,
  and the old one stops working within seconds, with no restart.
- [x] The front writes an access line per request: the key it came with,
  the path, the status, and how long, also when the client leaves halfway.
- [x] `--org` asks the org server to serve the model as `local/<name>`
  through `hi org ai`. An admin approves it in Slack or with
  `hi org approve`; devices then use it signed, the org server holds the
  key and names the user to the front, and use is recorded at no cost.
  `stop` and `start` mark it down and up, `rm` removes it, and
  `hi org ai remove local/<name>` drops it on the server's side. The server
  reaches NetBird addresses only.
- [x] Left from release 1: a model in the team's private organizations
  downloads through the org server's Hub proxy with a hi data token, and
  `hi update` offers to restart a front that runs an old hi.
- [x] At boot the front retries until the NetBird address is there.

### v2.6.64 — Boxes on Ubuntu 26.04

Spec: [hi_box.md](specs/approved/hi_box.md), Findings, "The image's
Ubuntu".

- [x] hi's base image and the autoresearch-ml and autoresearch-quant
  templates' images are Ubuntu 26.04 LTS (Python 3.14, gcc 15). Teams on
  the base image move when their boxes restart (`hi team rebuild`);
  teams from a template get the one-line change from `hi init --update`.
  Tried with a real box and both templates' images built.

### v2.6.65 — hi q falls back properly when the org server's key is refused

Spec: [hi_server_ai.md](specs/approved/hi_server_ai.md).

- [x] When the upstream refuses the org server's key (OpenRouter's "401
  User not found" for a deleted key), the server says so as its own error
  and names `hi org ai set`, so `hi q` falls back instead of blaming the
  device.
- [x] The fallback uses the personal provider's own model, not the
  server's saved OpenRouter name, which Claude Code turned down.
- [x] Haiku 5.5 is the default for the org server, OpenRouter, and
  Anthropic keys (`anthropic/claude-haiku-5.5`, `claude-haiku-5-5`). A
  server set up earlier keeps its model until `hi org ai set --model`.

### v2.6.66 — The repository in folders, and the website up to date

- [x] The Go code is in `internal/cli`, started by `cmd/hi`; the root's
  `embed.go` embeds the files the binary carries. The release sets the
  version at `github.com/hi5sh/hi/internal/cli.version` and builds
  `./cmd/hi`.
- [x] The website is in `site/`, deployed to hi5.sh by
  `.github/workflows/pages.yml`; its addresses are the same.
- [x] The website matches v2.6.65: Stage, not preview; Antigravity among
  the agents; ten setup questions; developers release; `hi serve` on NVIDIA
  and the CPU; the commands and settings that were missing.
- [x] `hi team access` says Pro Devs and Vibe Devs release, and the dev
  page's settings say "Stage and production".
- [x] The scene player keeps only the feature pages' screens.

### v2.6.67 — hi team is hi app

- [x] The product is an app: `hi app new|up|down|ls` and every other
  subcommand; the help, messages, Slack, the dev page, the helper, the
  lead's instructions, the skills, and the website say app, and team is
  the people around one. `hi team` is gone; old units and boxes still
  start `hi team __serve`, `__app`, `__resolver`, `__leadapi`, and
  `snapshot`, and only those answer to it.
- [x] The `app` template is `webapp` and the hidden `team-app` layer
  `hi-app`; repositories that recorded the old names follow the new ones.
  New apps' folders are `./app-<name>`; `HI_TEAM_*` settings are
  `HI_APP_*`.
- [x] On the machine: `~/.local/share/hi/apps`, `app-snapshots`,
  `app.json`, services `hi-app-<name>*`, boxes `app-<name>` and
  `app-<name>-dev`, addresses `app-<name>`, `-live`, and `-dev`. An app
  from before keeps running after the update; `hi app up <name>` moves it,
  and the machine's folders move with its last such app. The memory bank,
  the snapshots' host tag, and in-box paths keep their names.
- [x] The website's /team/ and /guide/team/ are /app/ and /guide/app/,
  with redirects; the code's team names are app names (`internal/cli/app_*.go`,
  `skills/hi/app`, `docs/specs/*/hi_app_*.md`).

### v2.6.68 — Moving an app keeps what its watcher has seen

- [x] `hi app up` on an app from before v2.6.67 gives the watcher's record
  of each box under its old name to its new name: how far it read the
  box's network log, and what it has seen there. Without it the watcher
  read the dev box's whole log again and took every site an owner ever
  allowed for new, as "may now reach" incidents.

### v2.6.69 — Projects hide every .env but .env.example from Claude

- [x] The templates' Claude Code settings deny `.env`, `.env.*`, and
  `secrets/` in any folder, with `!.env.example` carving the example back
  out (deny rules take gitignore negations). Since v2.6.26 they had listed
  `.env.local`, `.env.*.local`, and four named variants, so `.env.dev`,
  `.env.prod`, or `.env.preview` were readable again. Checked in Claude
  Code: `.env`, `.env.dev`, and `sub/.env.production` are refused,
  `.env.example` reads. A Claude Code without negations blocks
  `.env.example` too, rather than less.

### v2.6.70 — A message sent while Claude works waits as queued

- [x] The dev page's chat keeps each message sent while Claude works,
  marked queued, until the transcript has it, in order; Claude Code holds
  such a message until its current step ends, which can take minutes, and
  the chat used to drop its copy after 20 seconds. One that hasn't come 20
  seconds after Claude stopped working is dropped. Checked in headless
  Chromium with the page's own Content-Security-Policy.
- [x] Antigravity's skill and guide say how long a run takes, and the dev
  box's agents run a long one in the background.

### v2.6.71 — A panel beside the chat: Files, Source control, and Rewind

- [x] The dev page's chat has a panel on its right with three icon tabs,
  in place of the Files tab: Files, the chat's workspace as a tree with
  git's letters, previews, uploads, and the files the chat links to;
  Source control, the branch against dev, the staged and changed files
  with their diffs, stage, unstage, discard, commit (all, when nothing is
  staged), the recent commits, Try on Stage and Ship to Dev; and Rewind.
  The panel resizes, remembers its view, and slides over the chat on a
  narrow screen. Source control runs git in the dev box on the
  workspace's worktree (`api/git`), and refuses paths outside it or in
  `.git`. Checked in headless Chromium at 1600, 900, and 400 pixels.

### v2.6.72 — The panel beside the terminal too, Rewind first

- [x] The dev page's panel (Rewind, Files, Source control) is beside the
  terminal as well as the chat, on the workspace opened in the list; VS
  Code, which has its own, has none. Rewind is its first icon and its
  view until you pick another: the Files kept by default before is
  forgotten. Beside the terminal, Rewind asks for its messages itself.
  Checked in headless Chromium at 1600 and 900 pixels.

### v2.6.73 — Files open in tabs to edit and save, the tree in git's colours

- [x] On the dev page a file opens in a tab after Chat, Terminal, and VS
  Code, several at once, kept across reloads; text and code are edited
  there with line numbers and saved with Save or Ctrl+S
  (`api/files/save`), keeping line endings and a BOM. A save is against
  the SHA-256 the page read: a file changed since, by Claude or anyone,
  isn't overwritten unless you choose to, and a tab with nothing to save
  follows the disk. Nothing in `.git`, through a link, or new is written.
  Markdown has a preview.
- [x] The Files tree shows changed files in git's colours with their lines
  added and removed, and a dot on folders with changes; it asks git as
  soon as it shows. Checked in headless Chromium at 1600 and 400 pixels.

### v2.6.74 — Search, Checks, Logs, and Preview in the panel

- [x] The dev page's panel gains Search (`git grep` in the workspace,
  matches open the file at the line), Checks (the project's make or
  package scripts run in the dev box, streamed, with Fix with Claude),
  Logs (Stage or production output from the journal and the address's
  request log, errors only, sent to Claude), and Preview (Stage or
  production in a frame, reloaded when Stage changes).

### v2.6.75 — Tasks in the panel, the icons narrowed to fit

- [x] The dev page's panel gains Tasks: the chat's workspace's task, to
  read, add a note to, and close, and the open tasks, short, to search,
  open, or start, with the open count on its icon. The Tasks tab stays,
  to compare the two. The panel's icons narrow so eight fit at its
  narrowest.

### v2.6.76 — Two panels beside the work, the tabs gone

- [x] The dev page's tabs go: a panel on each side of the work, each
  dragged wider, hidden, and remembered. The left has what goes into
  the app (Tasks, Workspaces, Files, Search, Checks, Decisions,
  Security), the right what comes out of it (Rewind, Source control,
  Logs, Preview, Release, Data, System). The panel's Tasks replaces the
  table, with Open and Closed. Counts on Tasks, Workspaces, Release,
  and Security; a pulsing dot on Logs for new lines, red for an error.

### v2.6.77 — The admin page

Spec: [hi_admin.md](specs/approved/hi_admin.md), release 1.

- [x] `hi admin start` gives the machine one web page for its admins,
  in the dev page's design: Home with every app as a card; Apps, with
  the apps that are down or frozen counted; an app's Overview with
  **Restart**, **Stop**, **Rebuild**, **Snapshot now**, **Freeze…**,
  **Pause…**, and **Tell the lead**, each the `hi app` command run as a
  job of its own (`systemd-run --user`), said in the app's ops channel
  with the admin's name; **Open ▾** with production, Stage, and the dev
  page as the admin is in the app, or **Make me an owner**; Machine,
  with hi's version and **Update**, the page's address, and its admins;
  Activity, Jobs, Logs, and Incidents on the right.
- [x] Admins sign in with a link, for 14 days, kept as a hash; **Send me
  a new link** by Slack DM through an app's bot. `hi admin link`,
  `hi admin admins add|remove`, `hi admin address`, `hi admin stop`.
- [x] Port 1984, with no root: a NetBird peer of its own
  (`<machine>-admin`) where podman runs, with its setup key given once;
  the machine's NetBird address without podman, or until the peer has
  joined; `admin.<domain>` on https with the machine's domain; a name of
  the IT team's; `--local`. `hi net expose` refuses 1984, and no app
  may be called `admin`. `hi update` restarts the page.

### v2.6.78 — The org server on the admin page

Spec: [hi_admin.md](specs/approved/hi_admin.md), release 2.

- [x] Every org has an owner, with their Slack member ID and email:
  `hi org init --owner <Slack ID> --email <address>` makes no org without
  one, and `hi org owner` hands it on (the owner before stays an admin).
  `hi org admins add|remove`: the org's admins, who approve, in Slack and
  on the admin page, and are the admins of the admin page on the
  server's machine, one list. An org made before owners gets one with
  `hi org owner`, or at the first `hi admin start` there; `hi org status`
  and `hi update` say so.
- [x] The admin page on the org server's machine: Home has the org's
  day; Requests with **Approve** and **Deny…**, under the admin's own
  name; Running with **Stop** and **Stop all** of someone's; Spend over a
  week or a month; Org (the server and **Restart**, the owner, Slack, the
  policy as a form per group in the middle, checked before it's saved,
  templates, data, the models served on the team's machines, wall
  screens); People; Keys (provider keys and the OpenRouter key, set or
  not, never shown); the org's audit in Activity, its logs in Logs. New
  links come by DM from the org's Slack app.
- [x] Activity moved to the left panel; Logs and Incidents follow the app
  open in the middle.
- [x] Wall links: Running and Requests on a shared screen, in a browser,
  read-only, with initials and no reasons unless the link says
  otherwise, until an admin ends it.
- [x] `hi org live`, `hi org viewer`, and the terminal wall (`hi org wall`,
  `hi-wall-live`) are gone; `hi update` says how to remove a wall
  session. `hi compute live` stays.
- [x] The org server is a user service, `hi-org.service`, beside the
  admin page: `hi org init` starts it, the page restarts it, and on a
  terminal `hi update` moves a system one, with `sudo` once.

### v2.6.79 — Jobs follow the open app

- [x] The admin page's Jobs show the open app's jobs, as Logs and
  Incidents do; on Home, every job, the machine's too.

### v2.6.80 — The machine's health on the admin page

- [x] Home shows the machine's CPU, load, memory, swap, and disks, and
  each app's card its CPU, memory (its lead and boxes together, from
  their cgroups), and folder on disk; an app's Overview says the same.
  The page samples every five seconds while it's open.
- [x] A click on the machine's name leaves no focus ring on the bar.

### v2.6.81 — New apps on the admin page

Spec: [hi_admin.md](specs/approved/hi_admin.md), release 3.

- [x] **+ New app**: hi app new's ten steps as pages, each answer checked
  as the terminal checks it and kept in a draft (carry on or discard).
  **Create the Slack app** opens Slack with the manifest filled in; the
  channel and the owners are picked from Slack; a ChatGPT sign-in of the
  app's own shows its code on the page; a Claude token is pasted, or the
  machine's sign-in used; each role's fallback is checked.
- [x] Adopting from the Code step (the start page's field went in v2.6.229), with **Look at it**
  first; From a file, answers as `--from` takes them.
- [x] Create runs `hi app new --from` and `hi app up` as one job, with
  the tokens in a file only the job reads once; the app opens when it's
  up. `--from` takes `full` for a project over 1 GB.
- [x] **Bring one back**, and **Rename…** and **Remove…** in an app's
  Overview, each with the app's name typed.

### v2.6.82 — An app's project on GitLab

- [x] `hi app gitlab <name> <group/project | host/group/project>`: a new
  private project on gitlab.com or a GitLab of one's own, or an empty one,
  with the machine's `glab` sign-in, which the app's repository uses for
  that host only. `hi app new` asks GitHub or GitLab, `--from` takes
  `"gitlab"`, and the admin page's Code step offers both. `hi install
  glab`.

### v2.6.83 — Each app's settings on the admin page

Spec: [hi_admin.md](specs/approved/hi_admin.md), release 4.

- [x] An app's People, Agents, Slack, and Settings, in the bar after
  Overview: levels and SSH keys; each role's model, who pays, fallback,
  and effort, the app's own keys and sign-ins or the machine's, Stage's
  daily limit, the boxes' memory; the ops channel, the tokens, the
  manifest; settings by name, the helper, the watcher's freeze, the
  heartbeat, GitHub or GitLab, upstream. Each runs its hi app command,
  secrets on stdin, and is said in the app's ops channel.
- [x] People across apps, a column per app, and someone in several apps
  at once; Keys, the machine's and which apps use their own.
- [x] The dev page's notes that send people to an admin link to the
  admin page for its admins.

### v2.6.84 — Network, data, and advisories on the admin page

Spec: [hi_admin.md](specs/approved/hi_admin.md), release 5, the last.

- [x] An app's Network: its NetBird peer and joining it, how its
  addresses are named and moving them, its name on the domain, the
  addresses let in, the sign-in, and what to ask the IT team for it.
- [x] An app's Data: snapshots and **Restore…**, releases and **Roll
  back…** with each one's bill of materials, Stage's data (a fork, empty
  at every release, or copied to production), backups (how many kept,
  offsite), jobs. Restore, rollback, and a copy to production need the
  app's name typed.
- [x] The machine's Network: the apps' domain, the sign-in providers,
  each app's peer, the org server's public URL, and **What to ask your IT
  team** as text to send. Advisories: every app's, worst first, with
  **Ignore…** and a reason.

### v2.6.85 — A failed managed start leaves nothing behind

- [x] When a managed start fails after the provider made the machine (it
  ended in an error, or wasn't reachable in time), the org server stops
  it; when the stop fails too, a cleanup lease keeps it tracked and
  reconcile stops it once it can. A Shadeform start that ends in an error
  deletes its record. (Reported for an agent's start on Shadeform.)
- [x] The warning for an instance no request started skips one that
  failed to start, says its state when it isn't running, names the
  request and user that last used its name, and is said once, also
  across the server's restarts.

### v2.6.86 — A machine that runs both: the org as a card

- [x] The admin page has no modes: the left panel is the same on every
  machine (Home, People, Keys, Network, Machine, Activity), and the org
  is a card on Home, first in Home on the left, with its own sections on
  the bar as an app's: Overview, Users, Admins, Policy, Keys, Templates,
  Data, Models, Slack, Wall screens. The org's users leave People and its
  keys leave Keys.
- [x] The right panel is about what's open: Requests, Running, Spend,
  Logs, and Incidents with the org; Jobs, Logs, Incidents, and Advisories
  with an app; on Home, every app's, or the org's on a machine with only
  the org. The org's incidents are what its check warns of: an instance
  no request started, a failed start's machine not deleted yet.
- [x] On a machine with apps and an org server, the machine's admins and
  the org's are two lists: each sees everything and changes only their
  own, enforced by the page's server, and making someone an admin of the
  machine doesn't make them an approver. The org's owner adds and
  removes the org's admins in its Admins.
- [x] `hi org init` refuses on a machine joined to another org; beside
  apps, it joins the machine to the new org under the owner's name,
  keeps the admin page's admins with the owner added, and says what
  sharing the machine means.

### v2.6.87 — The chat's model and effort

- [x] The dev page's chat has the model and effort Claude answers with
  beside the message box (Opus 5.5, Med), read from the session's last
  answer; picking another sends Claude Code's own `/model` or `/effort`,
  from the next message, while Claude isn't busy.
- [x] Per app, the admin keeps them as they are: `hi app models <name>
  off`, or in the admin page's Agents; the picker is then gone and the
  dev page refuses a pick.

### v2.6.88 — Stage follows its internal or public setting

- [x] Stage moves to its internal or public address on its own when the
  app's setting changes outside the dev page, as production and the dev
  page already did; before, it waited for its next version.

### v2.6.89 — The dev page installs as an app

- [x] The dev page has a web app manifest, named for the app, with
  hi5's icons (192, 512, maskable, and Apple's): Chrome, Edge, and
  Safari install it on phones, tablets, and desktops, in its own window.

### v2.6.90 — A lead on ChatGPT takes the plan's first model

- [x] On the admin page's new-app steps, Hermes on a ChatGPT plan with
  no model takes the plan's first, as `hi app new` offers it; a plan
  that lists none is told at Members, not at Create.

### v2.6.91 — Create the Slack app glows

- [x] The new-app steps' Create the Slack app has a thin rainbow border
  that turns, with a short glow around it; it stays still for whoever
  asks for less motion.

### v2.6.92 — An app with its own OpenRouter key needs no machine key

- [x] `hi app new`, `hi app up`, and the app's server check the app's
  OpenRouter key, its own or else this machine's, instead of asking
  Hermes here for one; the lead's box mounts Hermes' .env only when
  there is one.

### v2.6.93 — Addresses wait for NetBird; the lead gets Slack from Hermes 0.23

- [x] An app's Overview says its addresses aren't reachable until it
  joins NetBird, with the way to its Network, and offers no Open for
  them until then; the new-app steps say so when the key is left out.
- [x] An app's lead on Hermes 0.23 or later, whose gateways' packages
  are extras installed on first use, gets Slack's: hi installs the
  extra once before the lead starts, and makes the leases folder of an
  environment Hermes hasn't run from yet, which the box can't.

### v2.6.94 — No group-DM warning at the lead's start

- [x] Hermes 0.23 warns at every start that group DMs won't work, since
  an app's Slack app has no group-DM scopes; it has none on purpose
  (people talk to the lead in the channel or one to one), so hi's plugin
  in the lead drops that one line.

### v2.6.95 — hi install asks for sudo only when it needs it

- [x] Installing or removing only tools that go in the home folder (uv,
  omp, claude, codex, agy, gemini-api, herdr) asks for no password, so
  `hi install herdr` works over SSH without a terminal.
- [x] Without herdr, an app's dev box and its NetBird peer say an admin
  runs `hi install herdr`, not to fetch it from herdr.dev.

### v2.6.96 — A terminal in an app's boxes

- [x] hi_admin.md release 7: an app's **Terminal** section on the admin
  page opens a shell in one of its running boxes (the lead's,
  production's, Stage's, the dev box, the memory's), as the box's user,
  for the machine's owner only; said in Activity and the ops channel,
  closed after 30 idle minutes or when the sign-in ends, and what it
  left running ends with it. `hi admin owner` names the machine's owner.

### v2.6.97 — What an app needs, installed from the page

- [x] hi_admin.md release 8: New app checks what every app needs on the
  machine before its steps (Podman, Hermes, herdr, restic, start at
  boot), and Create what the answers add (Claude Code, Codex, gh,
  glab); **Install** and **Install all** run `hi install` as a job, and
  the machine's view has the same list. What needs root takes the sudo
  password typed on the page, which the job's sudo asks the page for
  over its own socket: never on disk, in an argument, or in a log.
- [x] `hi install linger` lets the account's services run after logout
  and start at boot.

### v2.6.98 — Slack's manifest link reads cleanly

- [x] The admin page's **Create the Slack app** link carries the manifest
  as compact JSON: Slack's dialog turns a link's newlines into spaces
  and kept the indent, so the manifest read as scattered runs of spaces.

### v2.6.99 — The app token first, then the bot token

- [x] `hi app new`, `hi app key <app> slack`, `hi org slack setup`, and
  the admin page's New app and Slack section ask for the app token
  before the bot token: it's on the Basic Information page Slack opens
  after Create, and the bot token comes after Install to Workspace.

### v2.6.100 — The lead answers on Hermes 0.23

- [x] hi's guard on the lead's DMs passes on the thread Hermes 0.23's
  Slack adapter now gives its check; before, every message failed there
  and the lead never answered.

### v2.6.101 — Send me a new link, one button

- [x] The admin page's sign-in is one button, **Send me a new link**:
  the link goes by Slack DM to the admin the browser last signed in as,
  else to the machine's owner. Nothing to type.

### v2.6.102 — The dev box stays in its folders

From a review of the whole codebase on 2026-11-09.

- [x] hi reads and writes the dev box's home and clone only through an
  `os.Root` (`app_boxed.go`): a link the box made is never followed out
  of them, a read takes regular files up to 16 MB and never waits on a
  FIFO, and a write goes to a fresh name and is renamed into place. Until
  now, a link the box left at `~/.claude/CLAUDE.md.tmp`, `~/hi/agy/a-2`,
  or `~/hi/chat/w3` took hi's next write, as hi's user, wherever it
  pointed. That covers the box's start (its dotfiles, Claude Code's and
  Codex's settings, the skills, the instructions block), VS Code's
  install and settings, results copied back (reviews, brainstorms,
  Antigravity runs), a chat's and the terminal's files, the Files view's
  trees, the chat's transcripts and the timeline's files. A dotfile the
  owner linked elsewhere is left as it is.
- [x] The dev page refuses a change from another page: each POST's
  Sec-Fetch-Site and Origin must be the dev page's. The app's preview and
  production run code from the dev box on the same site, and the owner's
  cookie went with their requests.
- [x] A transcript line over 32 MB is passed over instead of read whole,
  and the timeline compares files up to 4 MB.
- [x] `hi dev agy --file` checks the count and the 200 MB total before
  reading, not after.
- [x] A decision is written through a root too, and so are AGENTS.md,
  the specs folder and `.hi5/adopted.json` in a project hi adopts: a link
  the repository committed in their place is replaced.
- [x] Pro Devs and Vibe Devs get source control, search, checks, logs,
  and saving in the editor, which the page showed them and the server
  refused.
- [x] Vibe Devs are on the People table when they aren't in the channel.
- [x] A malformed turn count from the page no longer panics the chat.
- [x] `writeFileAtomic` writes through a temporary file of its own, so two
  writers of one file don't write into each other's.

### v2.6.103 — hi q runs only what is read-only

- [x] `hi q`'s check reads words as the shell does, quotes and
  backslashes out, so `su\do`, `\rm`, and `~/.s"s"h` are what they are.
- [x] `env`, `command`, and `builtin` are judged by what they run, as
  `xargs` and `timeout` were; `env rm -rf ~` is dangerous, not read-only.
- [x] A program named by its path (`./ls`), settings before a command
  other than locale and display ones (`PATH=`, `LD_PRELOAD=`,
  `GIT_EXTERNAL_DIFF=`), and zsh's glob qualifiers aren't read-only.
- [x] `>&file` and `<>file` count as writes; `>&2` still doesn't.
- [x] Flags that write or run make a command change files: `sed -i` in
  any cluster (`-Ei`), sed's `w`, `W`, and `e` and `s///w`, `sed -f`,
  `sort -o` in a cluster, `gawk -i`, `fd -x`, `rg --pre`, `xxd in out`,
  `uniq in out`, `tree -o`, `man -P`, `date -s`, `git log --output`,
  `git stash`, and `git reflog expire` (dangerous).
- [x] `rm --recu` is `rm --recursive`.
- [x] The `help` tool takes a program's name and its subcommands only:
  it ran `<words> --help`, so `help sh cleanup.sh` ran the script.
- [x] The `run` tool runs under bash, never the user's zsh, refuses
  network lookups, `$…` and `$(…)`, and credential files, and asks first
  for a file outside the current folder, as `read` does; `read` follows a
  link to where it leads before deciding.
- [x] A saved OpenAI-compatible endpoint without a key is sent none:
  `OPENAI_API_KEY` went to it, over plain HTTP for a local one.
- [x] Redaction takes out `mysql -p…`, `sshpass -p`, `docker login -p`,
  `curl -u user:…`, and keys named like secrets in JSON, YAML, TOML, and
  INI.

### v2.6.104 — A paid machine always has its limit

- [x] `hi compute up` saves the machine's record, with its `--max`, and
  starts the watcher before the provider makes the machine. RunPod's
  create waits up to 15 minutes for SSH; a wait that failed, or Ctrl-C,
  left a pod billing with no record and no limit.
- [x] The watcher tries a failed stop again on its next tick instead of
  ending, so one network error at the deadline no longer leaves the
  machine running; it ends once the machine is stopped or gone. It stops
  with the device's own sign-in when an org server manages the provider,
  and `hi compute ls` no longer forgets a machine started before joining.
- [x] `--max 0.0001` rounded to no limit, and `inf` and `nan` passed: a
  machine's `--max` is a minute to a year.
- [x] A name hi makes from the hardware drops its `@region` and anything a
  name can't hold, so `rtx-4090@community` gives a name `hi compute ssh`
  and `stop` take.
- [x] A Hugging Face job's record keeps the account it bills, not the
  flag, so changing the default later doesn't lose the job.
- [x] `hi serve ls` keeps a rented server whose provider couldn't be
  listed, instead of forgetting a machine that still bills.
- [x] `hi data get` refuses a folder in `.hi5/data.json` outside the
  project, and the data proxy's wrapped script is held to Hugging Face
  Jobs' size limit too.

### v2.6.105 — The admin page and the org server, put right

- [x] Another admin's new link goes to their Slack DMs: any machine admin
  could have it shown and sign in as them, the owner included, or change
  their Slack member ID and have it sent there. Only the machine's owner
  sees it or sets the ID, and not for an admin who runs the org when the
  owner doesn't.
- [x] A machine admin and an org admin with one name are told apart
  (`Anna (org)`), so a link or a sign-in never lands on the other one.
- [x] **Slack tokens anew** on the page gives `hi app key slack` the
  App-Level Token first, as it has asked since v2.6.99; the page's action
  always failed.
- [x] A dev box's NetBird setup key from the page goes on the command's
  stdin; each one stayed on the disk in a file.
- [x] A failed form on the Org tab keeps what was typed, token included,
  and a malformed `#…` in the address no longer leaves the page blank.
- [x] The page's usage figures are never changed after they are handed
  out (a data race the race detector found).
- [x] `hi update --restart` without a terminal runs `sudo -n`, and one
  restart that fails no longer keeps the other services on the old hi.
- [x] The org's AI key is never sent to another host: a new endpoint gets
  the key given with it, and `--no-key` sends none, not the one kept.
- [x] The org server doesn't follow a redirect from a served model or the
  AI endpoint, which could send it, and the request, anywhere.
- [x] `/v1/me` for a user removed a moment before no longer panics with
  the server's lock held, which stopped it for good.
- [x] `hi org slack setup` keeps everyone's `/hi link`.
- [x] A member's activity on the dashboard is theirs, and what is done to
  their requests and machines; it was any event with their name in its
  text, so `al` saw `alice`'s.
- [x] `hi org provider remove` takes only a provider's key, and says when
  there is none; `remove ai` deleted the AI's key.
- [x] A run's data links stop fetching once the files kept in git pass
  the 32 MB limit, instead of holding them all first.
- [x] A lease extended while the server listed the providers isn't
  stopped at its old deadline.
- [x] The Slack connection's event reader ends with each connection; one
  more stayed on every reconnect.
- [x] Long lists in the Home tab, `/hi users`, and `/hi audit` are split
  under Slack's 3000-character limit, which stopped the Home tab updating
  past about fifty devices.

### v2.6.106 — An app's production, settings, and watch hold

- [x] The lead's production tools: a call is passed on as hi read it.
  `{"name":"pay_supplier","NAME":"list_suppliers"}` passed the read-only
  check as `list_suppliers`, and an app that reads keys exactly ran
  `pay_supplier` on production.
- [x] `app.json` is written whole or not at all, and a value JSON can't
  hold (`hi app limit <app> preview inf`) is refused instead of leaving it
  empty. Settings that can't be read leave an internal address internal:
  they made it public.
- [x] `secrets.json` is written under the lock the ChatGPT refresh takes,
  and only with what the command changed, so a `hi app key …` that waited
  at a prompt no longer puts back a spent refresh token.
- [x] The org server's freeze and pause hold across a restart of the
  app's service: the restart unpaused production and the preview and gave
  the lead its full allowlist back. Nothing new starts, and no box is
  replaced, while the app is frozen or paused.
- [x] An app's containers are told by their whole names: pausing `pay`
  paused `pay-ops`'s boxes too, and `pay-app`'s look like `pay`'s.
- [x] The burst rule counts a connection once: it froze an app at three
  connections, not five.
- [x] A job's incident that couldn't be opened is tried again the next
  minute; an incident's Slack post is tried again before giving up; a
  workers incident is closed when they run again, not forgotten during the
  deploy that fixes it; the one-time notices are said once.
- [x] `hi app restore` stops the dev box first, keeps the NetBird
  identities and the dev box's setup key (no snapshot holds them; they
  were deleted), and forgets incidents the restore took away.
- [x] `hi app rename` takes the watcher's state, its incidents and
  history, to the new name.
- [x] The ship gate reads a `package.json` under a path with a space or
  an accent: git's list was split on spaces.
- [x] A report's title is its start, not its end with "(earlier messages
  left out)"; its uploads aren't kept twice.
- [x] Files sent to Slack keep their names (`hero-banner.png` was
  `banner.png`).
- [x] hi's own tasks are added and changed one at a time, across the
  service and the commands: two adds took one number.
- [x] Two Antigravity runs asked for at once no longer share an ID.
- [x] `/docs/raw` serves only kinds that can't run (images, PDF, JSON,
  text); `.xml` and `.xhtml` ran as pages of the app's address.
- [x] The Claude sign-in link goes to an address whose helper is on.
- [x] Slack's answer without the token's scopes, such as a 429, is
  unknown, not every scope missing.
- [x] The helper's limits on an internal address are each person's or
  visitor's, not one for everyone.
- [x] The helper's routes share a connection pool per socket; each
  request left one open.
- [x] The Slack channel's name cache is safe from two goroutines at once.

### v2.6.107 — Boxes, addresses, agents, and skills, put right

- [x] `hi box rm` keeps a worktree when `git status` fails there, such as
  when the project moved: a failure read as nothing uncommitted, and the
  work was removed.
- [x] The `hooks` and `config` of every git folder in the project, a
  submodule's included, are read-only in a box, and a missing `hooks`
  folder is made first, so the box can't plant a hook git runs here.
- [x] A devcontainer's `build` from outside the project (`"context":
  "../.."`) is refused: the image would have held the home folder.
- [x] A repository's `"network": "open"` and `"data": true` ask once, as
  its extra domains do.
- [x] A box that failed to start takes its unused branch with it, so the
  next start isn't refused.
- [x] `hi box ls` no longer stops the proxy of a box still pulling its
  image; `hi box diff` marks a risky file under a path with a space or an
  accent.
- [x] A box's proxy shares one connection pool for `http://`; each request
  kept one open. A line the box sends can't be two in the network log,
  where a forged one could add a spend. Gemini paths with `..` are
  refused.
- [x] `hi net expose`: no open redirect through a path of `//host`; the
  app's own `Authorization` and cookies Go can't parse reach it; a
  person's key goes only to a route that answers; a block named twice in
  `--allow-ip` is one rule; one wait on `netbird expose`, not two.
- [x] `hi agent best-of resume` runs in the run's project from anywhere;
  it started the agents in the folder it was typed in.
- [x] Two best-ofs, reviews, or brainstorms started at once get their own
  numbers; they shared one run.
- [x] best-of reads a move as both its sides (a file moved out of
  `--edit` counts), and `café.py` as itself; a keep or rm in another
  terminal while it waits stays; a failed winner's commit isn't counted
  twice against `--budget`; an agent killed after its timeout ran out of
  time, not failed.
- [x] A brainstorm's idea that couldn't be written is failed, not done;
  a review's findings are read as the box's other files are.
- [x] `hi skill`: a lock file's URL, branch, or commit can't reach git as
  an option (`--upload-pack=`), nor its names or paths leave the skills'
  folders; `update` records the skills it updated before an error, and the
  lock and bundles are written whole.
- [x] `hi init --update` with a file named `docs` no longer hangs, and a
  `hi:end` before `hi:begin` no longer makes the whole file hi's.
- [x] `hi serve start` after the box was killed for memory: its front
  stops with it now, and a front left from before goes first.

### v2.6.108 — Tested before it ships, and race-free

- [x] A release runs `go vet` and `go test` before it builds, and a Test
  workflow runs them, with the race detector, on every push of Go code.
  The Helper and Templates workflows' paths name the files as they are
  since the rename to `app_*`; they no longer ran on helper or app changes.
- [x] `go test -race` is clean: the races it found in hi (the admin
  page's usage figures, two waits on one `netbird expose`, a relay's log
  and its address on one writer) are fixed, and the tests no longer leave
  goroutines that outlive them on the next test's fakes.
- [x] The helper's Markdown sets each link aside as it makes it, so the
  auto-link rule no longer runs over the link rule's markup, where a
  crafted link could end its `href` and add an attribute of its own; `'`
  is escaped too.
- [x] The dev page's Data view shows sizes as it was written to (two
  functions had one name, and the Files view's won), and a file that
  follows the disk keeps what was typed while it reloaded.
- [x] `serve-llama-cpp.sh` run a second time takes the model it already
  downloaded: its own earlier build, made without curl, was taken for a
  prebuilt server that downloads with `-hf`.
- [x] The lead's DM guard asks hi for at most five seconds, not thirty,
  since Hermes may run it on its event loop.

### v2.6.109 — The lead connects to an app that says it is starting

- [x] While an app answers its MCP path with "starting" (503), the lead's
  MCP bridge answers `initialize` and `tools/list` at once, with no tools
  yet, and says when they come; only a `tools/call` waits for the app.
  Hermes gave up on a server that took a minute to connect, so an app
  whose unknown paths kept answering 503 after it had started cost the
  lead its app tools every day.
- [x] hi's health check counts an answer of 5xx as no answer: an app that
  says "starting" for longer than five minutes serves nobody, and opens
  an incident as a silent one does.
- [x] The tests pass without herdr or NetBird on the machine, as on CI,
  and the helper's link test checks handlers and the link's attributes.

### v2.6.110 — Open, next to the app

- [x] The admin page's Open ▾ menu (production, Stage, the dev page) sits
  on the open app's row in the apps list, where the app was picked, not
  at the far right of the bar. With the list not shown (another view, the
  panel closed, or a search that leaves the app out) it is in the bar, as
  before. In the list it opens over the panel's edge, which would clip it.

### v2.6.111 — Moving an app to another machine

- [x] `hi app move <app> <machine>` moves an app to another machine with
  hi, at the same addresses: it checks the machine (hi's version, Podman,
  rsync, Hermes, room, the machine's keys and domain, the org) and says
  what's missing with the command for each, copies the folder while the
  app runs, takes a snapshot, says so in the app's channel, stops
  everything of the app here (its NetBird peer too), copies the last
  changes with the secrets, the peer's identity, and the snapshots, and
  starts it there. If it doesn't come up there within 10 minutes, it
  starts here again. The folder left here says where the app went, and
  `hi app up` refuses it. `--check`, `--now`, `--dir`, `--yes`.
- [x] `hi app machines` prints this machine's key for moving apps;
  `hi app machines add <machine> <key>` on the receiving machine lets it
  send apps there. The key runs only hi's receiving end (`hi app
  __receive`, a forced command), never a shell.
- [x] Live-tested: an app of 408 MB moved between two machines in 40
  seconds, stopped for 24, with the same NetBird address and name, Stage
  started again, and the lead back on Slack.
  Spec: [hi_app_move.md](specs/ideas/hi_app_move.md), release 1 (releases
  2 and 3, the standby, are still a draft).

### v2.6.112 — Moving an app from the admin page

- [x] **Move…** among an app's Actions on the admin page: the machines
  this one moves apps to, each with whether it takes apps from here and
  the hi it runs, a field for another one, and, for the one picked, what
  it lacks first and what works differently there (the same check as
  `hi app move --check`). **Move** runs `hi app move` as a job. A machine
  that doesn't take apps from here yet shows the line to paste on its
  admin page.
- [x] **Other machines** in the Machine view: the machines this one moves
  apps to (Add, Remove), this machine's key with Copy, and the machines it
  takes apps from (paste the other machine's line, Remove). `hi app
  machines` also lists the machines this one moves apps to.

### v2.6.113 — Machines by their names on NetBird

- [x] A machine names itself to others by its name on NetBird, not its
  hostname: in the line another machine pastes to take apps from it, and
  in the command a move prints to bring an app back. A machine's
  hostname and its NetBird name may differ.
- [x] A machine in Other machines that doesn't take apps from this one
  says what to do under it: the line to paste on that machine's admin
  page, with Copy and Check again; one that doesn't answer, to check its
  name. The fields to add one say to give its name on NetBird, with this
  machine's own as the example.

### v2.6.114 — Copy on an admin page over plain http

- [x] The admin page's Copy buttons (another machine's line, the Slack
  manifest, a new link) copy on a page over plain http too, such as one
  at its NetBird name and port 1984: browsers offer no clipboard API
  there, so the page copies from a text box it selects for a moment. Each
  button only said "Select it and copy it" before.

### v2.6.115 — A move into a folder a box wrote in

- [x] `hi app move` back to a machine that still has the app's old folder
  works when a box made something there under another of the account's
  ids (Podman's mapped users): the receiving machine makes it the
  account's again first (`podman unshare chown`), and rsync no longer
  copies owners and groups, which an account that isn't root can't set.
  It failed with rsync's exit 23 on `run/home/.hermes`.
- [x] A copy that fails says what rsync said about which files, not hi's
  own line from the other end.

### v2.6.116 — Where an app went

- [x] An app moved to another machine stays on the admin page it left,
  marked moved: in the apps list and on Home as "→ <machine>", and when
  opened, where it runs now, when and by whom it moved, what was copied,
  how long the move took and how long the app was stopped, the snapshot
  taken before, the folder left here, a link to the other machine's admin
  page, and how to bring it back. **Take it off this list** keeps the
  folder. It said "no app on this machine" before.
- [x] When Move… finishes, the page says whether the app moved and runs
  there, or didn't and runs here as before.
- [x] The machine an app arrives on says so in its Activity, with where it
  came from. `hi app move` prints how much it copied and how long it took,
  and the other machine's admin page; a warning from there keeps its
  command.

### v2.6.117 — Stage starts again when its box is gone

- [x] An app's service starts Stage again in a new box, at the same
  address, when its box is gone, as it already did for production: after
  `hi app move` brought the app from another machine (boxes don't move),
  or when the box stopped. Stage answered "Just a moment" after a move
  until something else, such as new settings, restarted it.

### v2.6.118 — The dev page's right panel stays beside Start something new

- [x] The dev page's right panel (Rewind, Source control, Logs, Stage,
  Release, Data, System) stays beside Start something new, with its
  button, as beside a conversation. It disappeared a second after
  opening Chat when there was no conversation yet, and its button went
  with it: a rule from when its only views were the workspace's.

### v2.6.119 — The admin page's New app button wears the rainbow ring

- [x] The + beside Find an app on the admin page's Apps panel has the
  same turning rainbow border and glow as Create the Slack app, so the
  way to make the first app stands out. The ring is now a `.rainbow`
  class any button or link can take.

### v2.6.120 — The admin page's New app button is blue

- [x] The + beside Find an app is a blue button with a white +, like
  Next, in place of v2.6.119's rainbow ring, which was too loud for a
  button always on screen. Create the Slack app keeps the ring.

### v2.6.121 — The New app button is as tall as Find an app

- [x] The blue + is a square exactly as tall as the search box beside
  it, top and bottom in line; it stood a pixel over it on each side.

### v2.6.122 — The New app button is smaller than Find an app

- [x] The blue + is a 24px square, centred beside the search box. A
  filled square as tall as the box still looked bigger than it.

### v2.6.123 — The New app button is as tall as Find an app again, with a bold +

- [x] Back to v2.6.121's square, as tall as the search box beside it;
  the 24px one was a step too far. The + on it is bold.

### v2.6.124 — The New app button has a blue outline

- [x] The + beside Find an app is outlined in the blue a field takes
  when it has focus, on the fields' own dark background, in place of
  v2.6.123's blue fill. Same size, same bold +.

### v2.6.125 — The Apps panel's New app button says + New app

- [x] The button beside Find an app is the home page's own + New app
  button, words and all, as tall as the search box, in place of a bare
  +. Its title still says what it does.

### v2.6.126 — An app's red count goes once its incidents are seen

- [x] The red count beside an app in Apps, and on the Incidents tab,
  is its open incidents not yet seen: once Incidents has shown them,
  the count goes, and comes back only for one that opens after. The
  page keeps, per app and for the org, when the newest one it showed
  opened, in this browser, as Jobs' dot does; the state now carries
  when each open incident opened (`incidents_opened`). The org's
  overview still counts every open incident.

### v2.6.127 — A seen red count narrows and fades away

- [x] When Incidents shows an app's incidents, its red count in Apps
  narrows to nothing and fades over 0.4 s before the list draws without
  it, in place of vanishing at once; quicker for whoever asks for less
  motion.
- [x] The admin page's check for a newer hi reads its hook before it
  starts the goroutine that asks GitHub: a test put the hook back while
  the goroutine still read it, which the race detector failed CI on.

### v2.6.128 — A kernel advisory says the machine needs an update

- [x] The bill lists the machine's running kernel as part `machine`: the
  package `uname -r` names (`linux-image-<release>`), as the kernel's
  source package (`linux-signed` is `linux`) and version, in the
  machine's Ubuntu. Every box runs on that kernel. An image's kernel
  packages (`linux-libc-dev`'s source, `linux`) are listed but no longer
  matched: they are headers, and building the image again changed them
  without changing the kernel the boxes run on.
- [x] Production's bill is made again when the machine runs another
  kernel (after an upgrade and a reboot), or when a bill from before
  lists none.
- [x] A kernel advisory's incident says the machine itself needs the
  update: someone with sudo on it (ask your IT team) runs `sudo apt
  update && sudo apt full-upgrade`, then `sudo reboot`, which stops
  every app on the machine for a few minutes; `hi app rebuild` doesn't
  change the kernel. It closes once the machine runs a fixed kernel.
  Its rule is the advisory's with `:machine`, so an incident that named
  the image's headers closes, saying it is in the machine's kernel, and
  a new one opens with the right fix.
- [x] The admin page's advisories show what fixes each one to act on;
  for the kernel, "The machine needs an update" and the steps.
  `hi app advisories` prints the steps too, and the weekly report counts
  the kernel's advisories as one line, as an image's.
- [x] The lead's table of machine commands names the upgrade and reboot
  for a kernel advisory.
- [x] `hi install upgrade` upgrades with `--with-new-pkgs`, so a new
  kernel isn't kept back, and says when the machine needs a reboot.

### v2.6.129 — Check now in the admin page's Advisories

- [x] Above the Advisories list, a line says when production's packages
  were last matched against the advisories ("Production v11 checked 3 h
  ago; again every day"), or, with no app open, the oldest and newest
  check of every app's.
- [x] **Check now** asks the open app's watcher, or every running app's
  with none open, to match at its next beat (within a minute) rather
  than a day after the last match: the admin page leaves
  `run/advisories-check.json` in the app's folder, the broker marks it
  started and removes it once the match is done, or keeps why it failed.
  The page shows it waiting, running, and failed, and reads the list
  again every 5 s until it ends; what matched shows at once, not at the
  next beat. An app that isn't running, or has nothing released, isn't
  asked, and says why. A check that ran over 20 minutes is said not to
  have finished. The ask is in the machine's activity.

### v2.6.130 — Budgets and approval, and why a request waits

- [x] The org's Policy is **Budgets and approval**. Each group shows its
  users and this month's spend, the group's and each user's, as bars
  against their budgets; its auto-approval first, in plain words ("A
  start at up to $0.80/h for up to 2 h starts without a person, while
  its user and group are under their monthly budgets"), with how many
  of the group's last 30 days' requests a person decided and how many
  the rule as drawn starts by itself, redrawn as it's typed; **Cover
  what it asked lately** sets it to the dearest rate and longest start
  the group asked for, rounded up; then its budgets and limits. Above
  the groups: how many requests a person decided that the rules still
  send to a person, and the users in a group the policy doesn't name.
  The org server's `GET /admin/policy` carries the spend and the last
  30 days' compute requests (at most 500) for it.
- [x] A request the policy leaves for a person says why
  (`waits`, with the user's `policy_group`): no auto-approval for the
  group, the group not in the policy, over a budget, or a rate or length
  over the group's auto-approval. Slack's approval message says it and
  where to change it; Requests on the admin page says it too.
- [x] **Approve, and the like by itself…** in Requests approves a
  compute request and widens its group's auto-approval to cover its rate
  and length (rounded up to the cent and half hour; a rule that allows
  more stays), after a confirmation that says what changes.

### v2.6.131 — A bill lists the image production runs

- [x] Production's bill lists the packages of the image its box runs,
  not of hi's base image as the machine has it now. After `hi app
  rebuild` production runs the old image for a few minutes, and the
  machine's other apps until `hi app up <name>`; their bills and
  advisories stay on the old image until the box moves, and are made
  again within a minute after. With no production box, the bill lists
  the base image as before.

### v2.6.132 — Rebuild says every app moves

- [x] `hi app rebuild`, the admin page's Rebuild dialog, the help, and
  an image advisory's text say what happens: every app on the machine
  moves its production and stage to the new image by itself within a
  few minutes, on the same addresses, and dev boxes move when they
  restart. Before, rebuild told owners to run `hi app up` for each
  other app, which their own services already do.

### v2.6.133 — People by email, and signing in by email

Spec: [hi_people.md](specs/approved/hi_people.md).

- [x] A person is an email: the machine keeps one list of people (name,
  email, Slack accounts, SSH key) in `people.json` beside the apps'
  links. Each app keeps its levels, and its lists take an email as well
  as a Slack member ID, for people outside its workspace.
- [x] The apps' Slack apps ask for `users:read.email`: hi finds each
  member's email, so someone in two workspaces is one person, and finds
  someone's Slack account in each app's workspace by their email. `hi
  app up` says when the scope is missing.
- [x] hi sends email over SMTP, the machine's one setting (`hi admin
  mail`, or Keys, Email on the admin page), with a test: sign-in links
  and codes, and invitations, nothing else.
- [x] Signing in by email on the dev page, in the helper (Feedback: "Sign
  in with your email"), and on the admin page: the same answer for
  anyone, a link and a six-digit code good once for 15 minutes, the link
  built from the address's own setting and opening a page with a button
  (mail scanners open links), the code typed in the tab that asked. It
  ends in the sign-in a Slack link gives. The first one is said in the
  app's ops channel.
- [x] The admin page's People is a list of people, with a filter by app
  and a Grid; a person opens in the middle with their level in each
  app, their email and Slack accounts, one SSH key for every dev box,
  their sign-ins, Email a sign-in link, and Remove from everything. Add
  someone by email, picked from the apps' workspaces or typed, with a
  level in each app and an invitation. The organisation's email domains
  keep out other addresses unless an admin says they're outside.
- [x] `hi people` (add, rm, key, link, domains) does the same on the
  command line; `hi app access` and `hi app owners` take an email.

### v2.6.134 — "Allow this address" only when there are domains

- [x] The admin page's box for an address outside the organisation's
  email domains shows only once domains are set, where it matters, and
  says what it does: "Allow this address: it isn't at corp.example".
  Before, it showed on every machine, also where any address goes.

### v2.6.135 — Old snapshots go again after a restic is cut short

- [x] restic never clears the lock of a restic that died, as one does when
  a restart cuts a backup or copy short. On dev1 one left on 2026-10-24
  made every forget fail since ("the `unlock` command can be used to
  remove stale locks"): no warmup or old snapshot was forgotten, and the
  owners heard of it daily. hi now runs `restic unlock` before each
  forget, which removes only a dead restic's locks, never a running
  one's.
- [x] The daily forget, here and in the bucket, waits up to 30 minutes
  for a running listing or copy (`--retry-lock`), and the local one
  waits for an offsite copy still running in this hi. The warmup's
  forget, with the broker's locks held, doesn't wait.

### v2.6.136 — The dev box's sites: fewer asks

Spec: [hi_app_dev_sites.md](specs/approved/hi_app_dev_sites.md), release
1. The owners had allowed every site the dev boxes asked for, 18 of 18.

- [x] The `dev` preset reaches Playwright's two CDNs, Astral's releases
  (uv), Debian's and Ubuntu's packages, jsDelivr, unpkg, and Hugging
  Face's file CDN (`cdn.hf.co`). Open VSX was the dev box's already.
- [x] An app's dev box reaches its own Stage and dev page, by the names
  people reach them at, when those are on the internet; not production,
  nor a name production shares on another port.
- [x] The organisation's domains (`hi people domains`) are on every dev
  box's list once set, with their subdomains, except the app's own
  production, which stays an ask: a list's `!name` line refuses a name a
  wider line allows, and an owner's allow of the name itself wins.
  `hi admin sites org off` takes them off.
- [x] `hi admin sites allow <site> [--why …]` and `remove`: sites for
  every app's dev box. `hi admin sites` lists them, and sites the owners
  of two apps or more allowed, to allow for all. The admin page's
  Network has the same, under **The dev boxes' sites**.
- [x] Asks from one piece of work within two minutes share one post in
  the ops channel (eight at most), with **Allow all** and an Allow and
  Say no for each; an answer redraws the post with what's still open,
  and the thread and the agent hear Allow all once.
- [x] hi marks its own lines on a box's list (`# hi`), and the proxy logs
  them as `allowlist-added-by-hi`, so the watcher opens no incident in
  every app when an admin allows a site for all or sets the
  organisation's domains. An owner's allow is still an incident.
- [x] An ask for a site the list has another way (the organisation's, the
  app's own) puts it on the box's live list at once.

### v2.6.137 — The dev box's sites: hi's own check

Spec: [hi_app_dev_sites.md](specs/approved/hi_app_dev_sites.md), release
2. Of 15 sites the dev boxes asked for before, the check allows 9 by
itself (yahoo's API, kenney.nl, itch.io, Sketchfab, three.js, Krea,
OpenGameArt, Patreon) and sends Google Drive, a `github.io` page, a
malware test name, and three smaller sites to the owners.

- [x] Before an ask reaches the owners, hi checks the site: its
  registrable name among Tranco's 100,000 most used (the list fetched
  weekly), registered over a year ago (RDAP through IANA's bootstrap;
  a name whose registry gives no date needs the top 10,000), named by no
  threat list (Quad9's 9.9.9.9 against 9.9.9.10, Cloudflare's 1.1.1.2),
  under no suffix anyone can claim names under (the Public Suffix List's
  private part), and on none of hi's list of file shares, pastes,
  tunnels, request catchers, short links, dynamic DNS, and hosted
  databases. What it finds is kept a week per name in `sites/facts.json`.
- [x] A site the check vouches for is the box's at once, for 7 days, and
  `hi dev allow` says so; the ops channel hears it in one post a day,
  redrawn with each site, with **Keep** (an owner's, for good) and
  **Undo** (off, and a no). Security on the dev page shows the days left,
  with Keep and Undo. The broker ends what nobody kept after 7 days.
- [x] Ten a day for each app at most; the check stands aside while the
  app is frozen or paused, or a watch incident about the dev box is open.
  A site a threat list names goes to the owners with a warning, its
  Allow asks again in Slack and isn't in Allow all, and the check stops
  until an owner runs `hi app dev <app> sites check rules`.
- [x] An ask the check doesn't vouch for goes to the owners with what hi
  found: "not allowed by itself, example.com was registered 30 days ago".
  A site an owner said no to is never checked.
- [x] `hi app dev <app> sites check [off|rules]`, rules by default; the
  admin page's app Network has **Turn off** and **Turn on again**. The
  network log says `checked` for each.

### v2.6.138 — The dev box's sites: a model watching

Spec: [hi_app_dev_sites.md](specs/approved/hi_app_dev_sites.md), release
3, watch only.

- [x] `hi app dev <app> sites check watch`: the rules, and Gemini
  Decision 1 on the app's OpenRouter key (or the machine's) judging each
  ask they send to the owners for its rank or age; never a site the rules
  keep for the owners. It runs beside the owners' post, never holding up
  the agent.
- [x] hi fetches the site's front page from the machine through the
  public-only dialer (no cookies, 10 seconds, 200 KB; title and text
  without scripts and tags), and the model reads the facts, the agent's
  reason and the task, and the page, the last three marked as written by
  others, their tags unable to close.
- [x] Five yes/no questions with a probability each; it would allow only
  within every bound, the site older than 90 days and among the million
  most used. Each judgement goes in the dev box's `sites-model.jsonl`,
  and `hi app dev <app> sites check` compares them with the owners'
  answers: how many agreed, and which it would have allowed that the
  owners said no to. It allows nothing.
- [x] Turning it on needs an OpenRouter key and says what goes to Google;
  the admin page's app Network says when it watches.
- [ ] Not yet tried with a live key: the call is Google's Decisions API's
  shape (model, input, questions) at OpenRouter's `/api/v1/decisions`,
  which OpenRouter doesn't document. A wrong guess records an error per
  ask and allows nothing.

### v2.6.139 — hi's own sites raise no incident

- [x] A dev box's list marks every line but an owner's allow as hi's
  (`# hi`), so its proxy logs them as `allowlist-added-by-hi` and the
  watcher opens no incident: what development needs, which a new hi adds
  to (v2.6.136's downloads, an incident for each in every app), and what
  hi's check allowed, which its daily post says already. An owner's
  allow is still an incident. Found while updating dev1 to v2.6.138.
- [x] hi's check no longer stands aside for the watcher's note that the
  dev box may reach a site an owner allowed: on dev1 an owner's allow at
  14:23 kept the check off for the next ask. Trouble with the dev box
  (big uploads, sends to paste or tunnel sites) still stops it.

### v2.6.140 — The dev box sees what Stage and production are doing

Spec: [hi_app_dev_view.md](specs/approved/hi_app_dev_view.md). An owner
asked a dev box's agent whether a job was working on production, and it
could only reach the app's sign-in page.

- [x] `hi dev logs [stage|production] [--lines N] [--since 30m] [--grep
  text]`: the slot's box's output from the engine, 200 lines by default,
  2,000 at most; each value of the slot's settings of 8 characters or
  more, and each line of a file setting of 16 or more, shows as its name,
  before `--grep` looks.
- [x] `hi dev jobs [stage|production]`: the workers and jobs, as `hi app
  jobs` shows them on the machine.
- [x] `hi dev tools stage|production [<tool> [<json>|-]]` and `hi dev mcp
  stage|production`: the app's MCP through the dev box's socket, with the
  lead's rule (production: tools marked `readOnlyHint` only).
- [x] `hi app dev <app> view production off|on`: production's view off for
  the dev box (Stage stays), saying who turned it off. Each read of
  production is a `view` line in the box's network log.
- [x] The agents' hi-dev-ship skill says to look with these rather than
  curl the app's addresses.

### v2.6.141 — No app "sites"

- [x] hi's site check keeps the list of most used sites and what it found
  in `hi/sites`, beside the apps folder. From v2.6.137 it kept them in
  `hi/apps/sites`, and every folder there is an app, so a broken app
  "sites" showed on the machine's page. The files move out by themselves;
  an app called sites (a link) and files hi didn't put there stay.

### v2.6.142 — Someone's project on GitLab, as on GitHub

- [x] A private GitLab project is adopted with this machine's GitLab
  sign-in (glab), for that host and that fetch only; before, only
  GitHub's private repositories could be fetched.
- [x] "Look at it" asks GitLab about the project (what it is, its size
  and branch, private or archived) and whether this machine may push
  there: Developer or above, counting access through parent groups, and
  never to an archived project.
- [x] When it may, the page offers "It's yours: this machine's GitLab
  sign-in (glab) can push there", and `hi app adopt` asks, as for GitHub.
  The app then works on the project itself: cloned with glab's sign-in,
  set in the app's repository only, and every merge, the branch
  production and the release tags pushed there.

### v2.6.143 — The NetBird name is NetBird's

- [x] Before an app's dev box joins NetBird, hi no longer shows a name it
  made up for it (the app's name on this machine's NetBird network): the
  setup key may be another NetBird network's, and an admin may rename
  the peer. A new app's Network step, the app's Network section, the
  machine's list of peers and `hi app setup` say "the name NetBird gives
  its dev box" until NetBird gave one, then show that one.
- [x] The app's page says its addresses come "once its dev box is on
  NetBird" instead of showing links on that guess, which it did until
  the app moved them, a minute after the peer joined.

### v2.6.144 — No VS Code on the dev page

- [x] The dev page's VS Code view (code-server in the dev box) is gone:
  nobody used it. The page is Chat or the terminal, with the files in
  tabs; a page that last showed VS Code opens on Chat. Its routes, the
  Open VSX hosts in the dev box's list, and the page's leave to frame
  itself go with it.
- [x] What it left in a dev box, a gigabyte or so (code-server, its
  settings and extensions, its log), goes when the app's service starts
  with this hi, and a code-server still running there is stopped.
- [x] Test on main passes with `-race` again: the admin page's log
  takes a lock (two email sign-ins logged at once), and a snapshot's
  after-work no longer outlives its test.

### v2.6.145 — An app's boxes on the admin page

- [x] An app's Overview lists its boxes: each container it has on the
  machine, running or not, from the lead's box, production's, and
  Stage's to the dev box, the memory, the proxies, the NetBird peer, and
  task boxes. Each says what it's for, its state and since when (or when
  it stopped, and how), its CPU and its memory against its limit,
  updated as the page samples, its image, processes, peak memory, and
  processes killed for want of memory; production's and Stage's say
  their version, commit, and command. A box near its memory limit turns
  amber, then red.
- [x] **Terminal** beside a running box opens the Terminal section with
  that box picked.

### v2.6.146 — Box names in one style

- [x] The admin page names an app's boxes one way, in lowercase and
  without "the": lead box, production box, stage box, dev box, memory
  box, lead proxy, dev proxy, netbird peer, task box.

### v2.6.147 — `hi server` again

Spec: [hi_server_apps.md](specs/approved/hi_server_apps.md), release 1.

- [x] `hi server` is the name again, in help, messages, Slack, the admin
  page (the server's card and section), the guide, and the hi skill.
  `hi org`, `hi connect`, and `hi disconnect` keep working; `hi org` is
  silent, and the other two say their new form on a terminal.
- [x] A slip between `hi serve` and `hi server` (`hi serve join`, `hi
  server llm`) says which was meant and runs nothing.
- [x] The site's page is `/server/`; `/org/` redirects to it.
- [x] Files, state, `HI_ORG_DIR`, and `hi-org.service` keep their names.

### v2.6.148 — Every app needs a server

Spec: [hi_server_apps.md](specs/approved/hi_server_apps.md), release 2.

- [x] `hi app new`, `hi app up`, an app's service, and `hi update` on a
  machine with apps stop on a machine that has joined no hi server and
  runs none, and say the two ways to get one (`hi server join <server>`,
  `hi server init`). A box already running isn't stopped; `hi update
  --check` still answers.
- [x] The admin page's New app says the same before its first step.
- [x] The guide's Set up an app starts with the server.

### v2.6.149 — A server on every machine with apps; `hi admin` goes

Spec: [hi_server_apps.md](specs/approved/hi_server_apps.md), release 3
([Revised](specs/approved/hi_server_apps.md#revised-a-server-on-every-machine-with-apps)).

- [x] A machine with apps runs its own server: `hi app new`, `hi app up`,
  an app's service, `hi update`, and New app stop on a machine that runs
  none, and on one joined to another server as a device say `hi server
  leave` first.
- [x] `hi server init` starts the admin page too (`--local`, `--netbird
  <setup key file>`), and says `hi server link` for a new link.
- [x] One list of admins: the server's owner owns the machine and its
  apps, and the server's admins run them. A page that kept its own list
  moves its admins with a Slack member ID into the server's, once, and
  names any without one.
- [x] `hi admin` is gone, with no alias: `hi server status` shows the
  page too, and `link`, `address`, `mail`, and `sites` are `hi server`'s.
  `hi-admin.service` runs `hi server __page` from its next start; what
  older units and jobs run still works.
- [x] The guide, the admin page's notes, and troubleshooting say the same.

### v2.6.150 — `hi-server.service`, and no more "hi org" in the docs

Spec: [hi_server_apps.md](specs/approved/hi_server_apps.md), release 1
(Files keep their names, amended).

- [x] The server's user service is `hi-server.service`. `hi update`
  renames `hi-org.service` as it restarts it, keeping anything an admin
  added, and starts the old one again if the new one doesn't come up. The
  admin page restarts and reads the logs of whichever the machine has.
- [x] `hi server help`, the guide, the server's page, the admin page, and
  the idea specs no longer say `hi org`; `hi org` still runs, silently.
- [x] Tests never read the real server of the machine they run on.

### v2.6.151 — The rename without a restart to wait for

Spec: [hi_server_apps.md](specs/approved/hi_server_apps.md), release 1.

- [x] `hi update` renames `hi-org.service` to `hi-server.service` when the
  server already runs the new hi too: at once with `--restart`, after
  asking on a terminal, and otherwise it says how. v2.6.150 renamed it
  only while restarting a server on an older hi, which is the old hi's
  code.

### v2.6.152 — Settings off podman's disk

Spec: [hi_server_vault.md](specs/approved/hi_server_vault.md), release 0.

- [x] An app's settings reach its boxes as files on tmpfs,
  `/run/hi/settings/<NAME>`, `/run/hi/settings.env`, and `/hi-files`,
  never through podman's `--env`, so podman's `config.json` and
  `podman inspect` hold none; file settings are no longer written to the
  app's folder on disk. Boxes started by an older hi move at their next
  start, which `hi update` brings, and the old files go once no box
  mounts them.
- [x] The app gets its settings as environment variables at its start
  (hi's `__app`), and `hi-env <command>` in a box runs a command with
  them as they are now. The dev box gets the same, its agents through
  `hi-env`, its shells from `/run/hi/settings.env`.
- [x] A change rewrites the files within a minute and restarts nothing,
  unless the app asks: `hi app env <name> --on-change restart` or a
  signal (`SIGHUP`, `SIGUSR1`, `SIGUSR2`), kept in app.json as
  `on_settings_change`.
- [x] File settings up to 1 MiB.
- [ ] Placeholders for API keys (`hi app env --for <host>`): the app's
  boxes have no proxy on their way out to put a real key in, so this
  needs one, in a release of its own.

### v2.6.153 — The server's vault

Spec: [hi_server_vault.md](specs/approved/hi_server_vault.md), release 1.

- [x] Every secret hi keeps on a machine with a server or apps is in one
  store, `~/.local/state/hi/vault/`, encrypted with XChaCha20-Poly1305,
  every version kept: the server's keys and Slack tokens, each app's
  settings, tokens, offsite keys, and snapshot key, the mail settings,
  NetBird's token, and the DNS settings. The server's first start on this
  hi makes it and moves each file in, read back before the file goes.
- [x] It opens by itself with the machine's TPM, through
  `systemd-creds --user` (no root, no PCRs), where systemd's TPM support
  is full; else with a key file outside hi's state. hi checks the sealed
  credential's ID, so systemd's quiet fallback to the host's key is never
  called a TPM. `hi server vault` says what it protects against and what
  to change (`sudo apt install libtss2-rc0t64`).
- [x] A 24-word recovery key waits in the store until the owner saves it
  (`hi server vault recovery`, on a terminal: shown once, two words back,
  then forgotten; `--new` makes another). `hi server vault unlock` opens
  it with the words where nothing else does, and seals a new slot.
- [x] `hi server vault ls`, `history`, `rollback`, `forget`, and
  `unlock-with add|remove tpm|file`; changes in the audit log; no command
  prints a value.
- [x] restic gets an app's snapshot key from hi through a command, never a
  file. `hi app rename` and `hi app move` carry an app's settings; `hi app
  rm` keeps them, read by nothing, until `hi app up` with the kept folder
  or `hi app rm --purge`, which deletes them with the snapshots.
- [x] The machine's heartbeat sends a failure with the reason when
  `hi-server.service` isn't running or the vault is locked, and
  `hi server status` says when no heartbeat is set.
- [ ] Moved to release 2: boxes that wait for a locked store, an app's
  heartbeat while it waits and the 24-hour notice, `hi-key.sealed`
  beside offsite copies, shared keys, and the page's Vault section.

### v2.6.154 — An app's heartbeat URL in app.json

Spec: [hi_server_vault.md](specs/approved/hi_server_vault.md).

- [x] An app's heartbeat URL is in its `app.json`, beside how often it
  goes, so `secrets.json` is gone once the vault holds the rest. The URL
  an older hi kept in `secrets.json` moves when the app's service starts
  or the vault's move runs, once no process runs that hi; until then it
  is read where it was.

### v2.6.155 — The server's vault, release 2

Spec: [hi_server_vault.md](specs/approved/hi_server_vault.md), release 2.

- [x] The server holds the vault's key; the apps, the page, and commands
  read and write through its socket, each reader's first read of a
  version in the audit log. Where no server runs, a command opens it
  itself with the TPM or the key file.
- [x] A passphrase (`hi server vault unlock-with add passphrase`),
  `hi server vault lock` and `unlock`, five wrong tries then one a
  minute; a moved machine's TPM or key file is replaced on unlock.
- [x] systemd keeps the key across the server's restarts, so `hi update`
  doesn't lock it; a reboot does.
- [x] A locked vault: the server starts, and its provider keys and Slack
  wait; an app waits, its heartbeat failing with the reason, and starts
  once unlocked.
- [x] The page's Vault, in Keys: Unlock, Lock now, the ways it opens,
  the recovery key for the owner, versions with Roll back and Forget,
  removed apps with Purge; a banner while locked.
- [x] An older hi's app resolver no longer keeps the secret files on
  disk through an update: it reads none.
- [x] The snapshot key beside each offsite copy as `hi-key.sealed`,
  sealed to the recovery key; `hi app restore <app> --from s3:...` brings
  the app back on another machine with the recovery key and the bucket's
  keys alone.
- [x] Shared keys: `hi server vault shared set|give|rm`, `hi app env <app>
  KEY --from shared/<name>`, and the page's Shared keys; a move takes them
  along.
- [x] While the server is down, an app's heartbeat says since when, and
  after a day its ops channel hears it; the owner's weekly Slack reminder
  of an unsaved recovery key; a vault on a key file moves to the TPM by
  itself once hi can use it.
- [x] `hi app rename` through a server that holds the key re-seals each
  version there.

### v2.6.156 — The vault in the middle

- [x] The admin page's Vault is a tab of the server's, beside Overview,
  in the middle; the banner's Unlock opens it, and the left panel's Keys
  says whether it's open, with the way there.
- [x] The running `hi update` no longer keeps the apps' secret files on
  disk while it restarts them.

### v2.6.157 — The vault's key kept across restarts, for real; the passphrase form

- [x] The server hands systemd the vault's key with a plain sendmsg: Go's
  net refused a message with a file on a connected datagram socket, and
  the error was dropped, so systemd kept nothing. A failure is logged now.
- [x] The secret files stay on disk only for a hi older than the vault
  (its binary lacks the vault's code), not for the server an update
  restarts last.
- [x] The vault's forms: a red border on a passphrase that doesn't match,
  wide fields, an eye that shows it, and Add greyed until both are right.

### v2.6.158 — The server's vault, release 3: a team's OpenBao or Vault

Spec: [hi_server_vault.md](specs/approved/hi_server_vault.md), release 3.

- [x] `hi server vault connect corp/ vault://kv/corp`: a team's OpenBao or
  Vault read beside the vault, logged in by a JWT hi signs (no secret
  handed over) or an AppRole; `login [--new-key]`; what to hand the
  store's owners, printed.
- [x] `hi app env <app> --from corp/payments/prod`: its names as
  settings, a new version reaching the boxes within a minute, the last
  read standing in while the store is away; `--skip`, `?version=`,
  `--override`, `--unset-from`; the ops channel hears changes, outages,
  refusals, and clashes.
- [x] `hi server vault move vault://kv`: hi's own paths in the team's
  store, with the vault's copy standing in until `--forget`.
- [x] The Vault tab's Team stores.

### v2.6.159 — Shared keys to several apps at once

- [x] The Vault tab's Give to apps…: every app, ticked where it has the
  key, with All apps; an app that uses it stays until it stops.

### v2.6.160 — The Vault tab redraws after a change

- [x] A change of the admin's own redraws the Vault tab at once, whatever
  has focus.

### v2.6.161 — Shared keys, one line each

- [x] Each shared key on one line with Shared to, Change value, and
  Remove; New Share at the top of the list.

### v2.6.162 — An app's OpenRouter key from a shared key

- [x] `hi app key <app> openrouter --from shared/<name>`: the app's agents
  use a shared key as their OpenRouter key, by reference, checked with
  OpenRouter first; the app's own key goes; a new value reaches the
  proxy within a minute. The page's Keys and the dev page say so; a move
  takes the key along; it can't be removed or taken back while used.
- [x] Making an app: `hi app new` and the page's New app offer the
  server's shared keys at the Models step; `openrouter_from` in an answers
  file; hi shares the key to the new app as it makes it.

### v2.6.163 — What each app spends on models

Spec: [hi_model_spend.md](specs/approved/hi_model_spend.md).

- [x] Release 1, the record: every proxy's `call` lines (model, tokens,
  dollars, key), monthly sums per app, `hi app budget <app>`, the page's
  Spend and the Overviews' month, the watcher on the call lines, and a
  shared key's check for spend outside hi.
- [x] Release 2, budgets: monthly and daily per app, every proxy refusing
  paid calls at 100%, notices at 80% and 100%.
- [x] Release 3, keys hi makes: an OpenRouter management key in the vault,
  a key per app with its budget as the limit, disabled, deleted, rotated. Removed in v2.6.228.

### v2.6.164 — Settings changed in the Vault tab; a setting from a shared key on the pages

- [x] The Vault tab lists a path's names now; an app's settings paths take
  a new name, a new value, or a removal there, through hi app env.
- [x] Other paths say where they're changed.
- [x] An app's Settings (admin page) and its dev page take a setting from
  a shared key given to the app.

### v2.6.165 — Room between the admin page's buttons

- [x] A measured review of every view at two widths: buttons apart from
  each other, from text, and from their boxes' edges.

### v2.6.166 — The dev page after a dev box restart

- [x] No error for a remembered workspace that's gone: the chat waits for
  the workspaces and asks only for one that's there.

### v2.6.167 — Who's here

- [x] A pill for each person on the admin page or a dev page, in a colour
  of their own, with their open windows counted, greyed when idle, gone
  when their windows close or their connection is cut.

### v2.6.168 — Your own editor on the dev box

- [x] **Editor ↗** beside each workspace on the dev page, and in the top
  bar for the chat's, opens it in the editor on your own computer, over
  SSH on the app's NetBird peer: VS Code, Cursor, Devin Desktop, and Zed by a
  link; JetBrains, Orca, and a terminal by the host, user, and folder to
  type, with Copy. After the first, the button names your editor and
  opens it straight away, with **▾** for the others. Owners and Pro
  Devs; a Vibe Dev has no SSH.
- [x] Its dialog has what to set up once: your key (**Add my key**), the
  NetBird group, an `~/.ssh/config` block, and the dev box's host key
  fingerprint for the editor's first-connect question; before the peer
  joined NetBird, the command an admin runs.
- [x] Snapshots leave out the servers editors put in the dev box's home
  (`.vscode-server`, `.cursor-server`, `.zed_server`,
  `.cache/JetBrains`, …), which come back on their next connect.

### v2.6.169 — Four editors, and plain SSH

- [x] **Editor ↗** lists the editors hi supports: VS Code, Cursor, and
  Zed by a link, Orca by its steps. Each brings its server to the dev
  box from the computer when the box can't download it, so the box's
  sites stay as they are. Devin Desktop and JetBrains left the list.
- [x] **Anything else over SSH**, in the same dialog: the workspace's
  `ssh` line, and the host, port, user, and folder, each with Copy, for
  a terminal, JetBrains Gateway, or any other editor.
- [x] The Security view's **Your SSH key** shows `ssh box@<peer>` with
  Copy, for owners and Pro Devs.

### v2.6.170 — The agents' state from their hooks

- [x] hi puts its own hooks in the dev box: Claude Code's settings get
  `hi dev __hook claude` for a session's start and end, a prompt, each
  tool before and after, a permission, a notification, a compaction, and
  a stop, beside the owners', herdr's, and Orca's; Codex's config gets it
  as its `notify`, for each turn done. The hook hands the event to the
  broker's socket, says nothing, and never fails the turn.
- [x] The page's dots come from the hooks, with herdr's where they say
  nothing: a question or a permission herdr's screen reading misses is
  **blocked** at once. A workspace says what its agent runs or waits for,
  and for how long ("Running Bash, for 3 min", "Waits for permission for
  Edit"); the chat's top bar says what it waits for, and its working line
  names the tool.
- [x] herdr's state wins where the hooks have been quiet 15 seconds and
  it sees otherwise (a turn stopped with Esc fires no hook), and its
  **done** stays.

### v2.6.171 — Your own editor before there's work

- [x] **Editor ↗** shows before anyone started work: Workspaces has the
  project's own clone (`/box/repo`) with it when no workspace there is
  that clone, and the top bar has it for the clone when the chat has no
  workspace. v2.6.168 showed it only beside a workspace with a worktree
  or an agent.

### v2.6.172 — Needs you

- [x] An inbox in the dev page's top bar, a bell with a count: the
  workspaces whose agent waits for someone (a question, a permission, a
  plan), with what for and how long, then those done since you last
  looked, with who started each. A click opens its chat.
- [x] The browser's notifications while the page is open, after **Notify
  me**: "2-news asks a question", "1-chart is done", each once, none for
  the chat in front of you. The installed app's badge counts what waits.
- [x] An agent that has waited ten minutes with nobody active on the dev
  page gets one DM: to whoever started its work, else to the owners,
  with a link that opens its chat.

### v2.6.173 — Notes on a diff, and the agents' own notes

- [x] In Source control's diff, the **+** beside a line adds a note on
  it for the agent; **Send to the agent** puts them all in the chat's
  box as one message, each with its file, line, and code, to add to and
  send. They wait in the browser until sent or cleared.
- [x] `hi dev note "<a line>"` in the dev box: the agent's line on where
  its work stands ("tests pass; waiting for the API key"), under its
  workspace and in Needs you, until the next. The agents' instructions
  say when to set it.

### v2.6.174 — Source control after Done ✓

- [x] Source control said "git in /box/home/.herdr/worktrees/…: can't
  cd" after a piece of work was finished: the page asked again at once,
  and the app's service answered from its listing of the workspaces,
  kept ten seconds, which still had the worktree. Finishing and starting
  work drop that listing now, and the page drops the error once no
  workspace is picked.

### v2.6.175 — The terminal

- [x] The dev page's terminal draws with WebGL, which keeps up with
  Claude Code's full-screen redraws, and with the DOM where there's none.
- [x] Find in the scrollback: Ctrl+Shift+F (⌘F on a Mac), or the ⌕ at
  its corner; Enter, Shift+Enter, Esc.
- [x] Unicode 11's widths for emoji and CJK; links that open in a tab;
  iTerm's inline pictures (`timg -p i`).

### v2.6.176 — Codex in Chat, and every session

- [x] Chat shows Codex's sessions as Claude Code's: the messages, its
  answers, its commands with their output, its reasoning's summary, the
  files it changed. hi's own Codex runs (reviews) stay out.
- [x] **Sessions** beside **+ New**: the workspace's sessions, both
  agents', newest first, each with **Resume** (`claude --resume`,
  `codex resume`).

### v2.6.177 — Antigravity in the dev box

- [x] `hi app signin <app> agy --file <token>`: the app's own Google
  account for agy, made for the app, since the dev box holds the sign-in
  (anyone with SSH into it can copy it); `--machine` uses this machine's
  after a warning, `--unset` none.
- [x] With it, the dev box has agy and reaches Google's agy sites, and
  Start and **+ New** offer **Antigravity**; without it, neither.
- [x] Needs you, in a browser that blocks the page's notifications (a
  private window, an earlier Block, Safari or Firefox not letting sites
  ask): its button said "Notifications blocked in the browser" and did
  nothing. It says how to allow them now, for each browser.

### v2.6.178 — agy in Chat, without its first-run questions

- [x] agy no longer stops at its color scheme and "trust this folder"
  on its first start in a workspace: hi marks its onboarding done and
  trusts each worktree before agy starts there.
- [x] Chat shows agy's session: the request, its thinking and answers,
  its commands and reads with their results, and its questions as cards
  to tap, the workspace waiting until they're answered.
- [x] Sessions lists agy's conversations, with Resume.
- [x] Tests never touch the machine's home: one wrote over the real agy
  sign-in there.

### v2.6.179 — Commits open

- [x] Source control's Commits list starts open; it closed by default.

### v2.6.180 — Sites in the bell, and agy's hooks

- [x] Needs you, for an owner: each site an agent asked the dev box to
  reach, first, with Allow and Say no in the bell, and a notification
  for each new one; the rest of its row opens its work's chat.
- [x] agy's state from its own hooks, as Claude Code's and Codex's:
  working, the tool it runs, waiting for a question, idle, and the
  conversation Chat shows.
- [x] Test passes again under the race detector.

### v2.6.181 — The chat's message box, redone

- [x] One rounded card: the message on top, attachments above it; below,
  attach, the model and effort with an icon each (or the agent's name),
  and a round Stop and Send at the end. Send lights up once there's
  something to send; the card lights up when files are dragged on it.

### v2.6.182 — The dev and admin pages in Paseo's look

- [x] Paseo's default dark theme (getpaseo/paseo, Apache-2.0): its faintly
  green-tinted grays, the left panel a step darker than the work, its
  green for the one action that matters, its status and dot colours
  (blue while an agent works), and its terminal colours.
- [x] Panes flush, a single line between them, instead of cards 4px
  apart; pill buttons, round icon buttons, a soft fill behind the open
  view's icon; section labels quiet and in sentence case, not capitals.
- [x] The chat at 15px, your messages soft filled bubbles, the agent's
  steps quiet one-line rows; dialogs, menus, and Needs you on Paseo's
  surfaces. The admin page shares all of it.

### v2.6.183 — Paseo's other themes

- [x] A theme picker in the top bar of the dev and admin pages: Paseo's,
  Zinc, Midnight, Claude, Ghostty, Pure black, Light, and Auto (Light or
  Paseo's, as the computer is), kept in the browser and applied before
  the page draws. A theme states Paseo's surfaces, words, lines, and
  accent; the rest is made from them, the terminals' colours too.

### v2.6.184 — Files in the editor's own row, Claude by default

- [x] Open files are tabs in the editor's own top row, where the file's
  name was, with the open one's folder, Download, and Save at its end;
  the bar has Files, with how many, to come back to them.
- [x] Claude's theme is the default; Paseo's is one to pick.
- [x] Buttons are rectangles with rounded corners, not pills.
- [x] A drop-down's list is drawn as the page's menus: rounded, room
  around its rows, a soft fill under the pointer, a check on the chosen
  one (Chromium's customizable select; other browsers keep their own).
- [x] Who's here: a quiet pill, a dot in the person's colour and a faint
  tint of it, not a pill filled with it.

### v2.6.185 — A long workspace name keeps the bar one line

- [x] A drop-down shows its choice on one line, cut off before its
  chevron when it's long, instead of wrapping and making the top bar
  taller; its open list has the whole name.

### v2.6.186 — The top bar stays one row on an iPad

- [x] Production and Stage are a globe menu in the top bar, each with
  its address, instead of two links; phones have it too.
- [x] The bar's buttons never wrap their words (+ New took two lines);
  the session's title gives way first, then the workspace's name.
- [x] On a tablet, who's here shows as their dots, each name on hover,
  so the bar keeps one row in portrait as in landscape.

### v2.6.187 — One menu for the workspaces and their sessions

- [x] The top bar's workspace drop-down, Sessions, and + New are one
  menu: each workspace with its status and agent, its sessions under
  it, newest first, then + New. A workspace, or the session running in
  it, opens its chat; another session resumes there.
- [x] Resuming where an agent runs asks, then stops it (Ctrl+C) before
  the resume, instead of saying to stop it in the terminal first.
- [x] Open, or a workspace picked, after + New leaves Start something
  new for its chat (it stayed when the workspace was the chat's own).

### v2.6.188 — A workspace's row is its running session

- [x] The workspace menu lists each chat once: a workspace's row is the
  session its agent runs now, with its title under the name; only the
  earlier sessions are under it, each to resume.
- [x] The workspace and globe menus are as wide as meant (the theme
  menu's width won over theirs).

### v2.6.189 — + New atop Workspaces, messages in the middle

- [x] Workspaces has + New at its top, as the workspace menu has, for
  Start something new; the Stage line there went (the globe and Release
  have Stage).
- [x] A message that pops up (a workspace finished, a session resuming)
  is in the middle of the screen, not at its bottom; clicks pass
  through it.

### v2.6.190 — No "Trust this folder?" on an agent's first start

- [x] hi trusts a new worktree for the agent before it starts or
  resumes there: Claude Code's ~/.claude.json, Codex's config.toml
  (with /box/repo, the root Codex trusts a worktree by), agy's
  settings. Codex stopped at its folder question in the terminal.
- [x] Start something new with Codex stays in Chat (it switched to the
  terminal, from before Chat showed Codex); Start on a task opens the
  new workspace's chat.

### v2.6.191 — The dev page says Preview and Publish

- [x] On the dev page, Stage is the preview and Release is Publish: a
  workspace's Try on Stage is Preview; Release v15 is Publish v15, and
  Releases is Published versions. Ship to Dev stays. A try of the words
  for the Vibe Devs; the commands, the admin page, and the guide's
  other pages keep Stage and Release for now.

### v2.6.192 — From your work to production: Add to Preview, then Publish

- [x] A piece of work goes to the Preview (the next version, dev) with
  **Add to Preview**, then to production with **Publish**: no "dev" on
  the page. Ship to Dev is Add to Preview, with no question (the task's
  title is the change's); Try on Stage is "Preview only this change", in
  the work's ⋯, for Pro Devs and owners.
- [x] Work is named by its task's title (its branch on hover), in
  Workspaces, the top bar, and its menu, with where it is: "Not on the
  preview yet", "On the preview ✓", "Published ✓".
- [x] The Publish panel is the way to production, top to bottom: the
  work not on the preview yet, the preview with its changes and Publish,
  and production. Addresses and Make public are below, the owners'.
- [x] Publish offers to close the work it took out (tasks and
  workspaces), checked by default; work an agent is still on stays.
- [x] Taking one change back out of the preview: the last one, when another needs its lines (v2.6.193).

### v2.6.193 — When two changes clash on the preview

- [x] Add to Preview's conflict is a dialog that stays: it names the
  change on the preview with the same lines and the files, and offers
  **Ask the agent to combine them** (a prompt to the work's agent, then
  its chat), **Take out "…" and add this one instead** (when the last
  change is the one in the way), **Ask a Pro Dev in Slack**, or Cancel;
  the details are folded under them, for a Pro Dev.
- [x] Taking the last change out and adding this one is one step on the
  machine: a revert of it, then the merge, and dev back as it was when
  the merge doesn't go either.
- [x] A change taken out (that way, or by Clear the preview) says "Taken
  out of the preview" in its workspace, with Add to Preview, which puts
  it back as a commit of its own; Publish doesn't close it.
- [x] Ask a Pro Dev posts in the app's channel to its Pro Devs, else its
  owners, with what went wrong and the branch (api/help).

### v2.6.194 — Add again, and no tabs from work that's gone

- [x] A change taken out of the preview has a plain **Add again**, not
  the orange Add to Preview, so it isn't pressed right after the swap
  (which swaps them back).
- [x] A file tab kept from a workspace that's gone (done or discarded)
  closes when it can't load, saying so, instead of showing the server's
  JSON; with no other tab, the page goes back to the chat.

### v2.6.195 — A question's previews in the chat

- [x] Claude Code's AskUserQuestion shows in the chat as Claude wrote
  it, from its transcript while it waits: the question unwrapped, each
  option's whole label and description, and its preview, monospace in a
  box, each hex colour in its colour. The screen still says which tab
  and option it's on, and an answer is checked against it. The preview
  box beside the options was read as their descriptions.
- [x] Without the transcript's question (another tab, other options),
  the screen's options leave the box drawn beside them out.

### v2.6.196 — Answering a question with previews

- [x] Beside a preview, Claude Code picks with the arrows and Enter, not
  an option's number: the chat answers so, and the question moves on
  (a number only moved the selection there).

### v2.6.197 — + New in the accent, agy's options all there

- [x] + New atop Workspaces is a button in the accent, as Add to Preview
  is, sized to its words.
- [x] agy's questions show all their options: one wrapped to the
  terminal's margin stopped the list at it. "Question 1/3: …" is where it
  is, beside who asks, and the question, under it; the card says
  Antigravity is asking, not Claude.

### v2.6.198 — Answering agy's questions

- [x] An option tapped in agy's question goes in: herdr says agy is idle
  while it asks, and the answer was refused ("the agent isn't asking
  anything now") though the chat showed the question.

### v2.6.199 — agy at work, in the chat; merge the changes into preview

- [x] **Merge N changes into preview**, under the work not on the
  preview yet (two or more): each added in turn, as Add to Preview does,
  stopping at one that clashes, with its dialog. Work taken out of the
  preview isn't in it. Each piece of work there has a bar beside it.
- [x] + New atop Workspaces is the size of Add to Preview.
- [x] Add to Preview gives the change its task's title, else its last
  commit's, not the branch's name.
- [x] The chat shows agy at work, with what it says it does ("Editing
  files…", its thoughts), from its spinner line on the screen: herdr
  can't tell agy thinking from idle, and once its hooks went quiet the
  chat had no working line.

### v2.6.200 — Merge doesn't stop at a clash

- [x] Merge N changes into preview takes the merge as wanted: a change
  that clashes doesn't open the dialog, its agent is asked to combine
  them (and adds it when it's done), and the rest go on. The dialog
  only when no agent can be asked. Add to Preview on one still asks.
- [x] The Publish panel's buttons (Add to Preview, Merge, Publish) are
  the size of a workspace's.

### v2.6.201 — Ghostty by default; the merge's chat

- [x] The dev pages and the admin page are Ghostty's colours by default,
  Auto's dark too; a theme picked in a browser stays picked.
- [x] Merge N changes into preview opens the chat of the agent combining
  a clash, to watch it work (the first, when there are more).

### v2.6.202 — Vibe mode and Pro mode

- [x] A button beside the theme switches the dev page between **Vibe
  mode** and **Pro mode**, kept in the browser. Everyone starts in Vibe:
  Tasks and Workspaces on the left, Chat or the terminal in the middle,
  Rewind, Preview, and Publish on the right. Pro shows everything.
- [x] **Customize Vibe mode…**: a box each for what Vibe shows (the
  panels' views, the terminal, Editor ↗), at once, kept in the browser.
- [x] A view Vibe hides that something opens on purpose (a site's ask
  opens Security) shows until another is picked; a panel with nothing to
  show closes.
- [x] One level for building: Vibe Devs are developers, with the
  terminal and SSH (app.json's vibe_developers are read so); the People
  tables have Owner, Developer, Contributor, None; `vibe` and `pro` still
  say developer. Ask for help in Slack goes to the other developers.

### v2.6.203 — The chat box's margin

- [x] The space below the chat box is the same as at its sides, 16px,
  or the home bar's room on an iPad or phone if that's more.

### v2.6.204 — A closer chat box

- [x] The chat box sits 10px from the sides and the bottom, or the home
  bar's room on an iPad or phone if that's more.

### v2.6.205 — Two panels

- [x] **Panels**, beside Vibe and Pro: three panels (the left panel, the
  chat, the right panel), or two (the chat on the left, one panel on the
  right with every view, the left panel's first), kept in the browser.
- [x] The Publish panel's line runs through its dots.
- [x] The Vibe and Pro button keeps its star in either mode.

### v2.6.206 — Two panels, either way

- [x] Panels has two kinds of two panels: **Chat left, panel right**,
  and **Panel left, chat right**, the one panel with every view.
- [x] The task view's ← is a grey button, the size of Done beside it.
- [x] The Publish panel's dots are centred on its line.

### v2.6.207 — Docs and help as hi is

- [x] The guide, the feature pages, README, llms.txt, and the skills
  match the code: the dev page's Publish and Preview, the admin page's
  Vault, Spend, People, and Other machines, keys in the vault, and the
  commands, flags, variables, and files the reference lacked.
- [x] A guide page for the machine's people and signing in by email.
- [x] The help texts list what the commands take: `hi app budget`,
  `--purge`, managed and shared keys, `restore --from`,
  `hi server openrouter`, `hi server vault move`, and more.
- [x] The `web` template's check passes again: the audit ignores
  picomatch's advisory, which no version fixes yet.

### v2.6.208 — Start something new in the chat's box

- [x] **Start something new** is the chat's own message box, where the
  chat's is, with the agent to pick (Claude Code, Codex, Antigravity) in
  place of the model, and the round send button; Enter sends.
- [x] Sent, the chat it starts takes its place, the box where it was.

### v2.6.209 — Merge and Publish beside the preview

- [x] The Preview view has one button beside its drop-down, on the same
  row: **Merge N changes into preview** while work waits, then
  **Publish vN** when it's all on the preview; nothing when there's
  nothing new.
- [x] It opens on the preview; after a publish it shows production.

### v2.6.210 — A sent message stays sent

- [x] A message sent from the chat is no longer kept as a draft: before,
  emptying the box didn't clear what the browser kept, and the message
  came back, pictures too, the next time the page opened.
- [x] Each workspace keeps its own draft, so a message written for one
  piece of work never shows in another's chat.

### v2.6.211 — Rewind where the code didn't change

- [x] **Code and chat** rewinds to a message the code hasn't changed
  since: Claude Code then offers the conversation alone, and hi chose
  nothing and said it couldn't. It takes the conversation, which is all
  there is to restore.
- [x] **Code only** there says the code is as it was already.
- [x] hi reads newer Claude Code's rewind screens, whose titles say "the
  conversation" alone when there's no code to restore.

### v2.6.212 — A sign-in link to your Slack

- [x] Beside **Email me a link**, the dev page's sign-in has **Send it
  to my Slack**, and the helper's **Or send it to my Slack**: the same
  link and code, in a DM from the app's Slack app to the account that
  email has in its workspace. It needs no email set up on the machine.
- [x] The answer is the same whether or not the email may sign in or has
  Slack, as for an email; only someone who may gets a DM.

### v2.6.213 — The preview at full width

- [x] **⤢** beside the preview, and beside a diff, gives the right panel
  the page's whole width, over the chat and the left panel, under the
  bar; **⤡** or Esc puts it back. Before, it only made the panel wider.

### v2.6.214 — The preview's full screen is the whole screen

- [x] At full screen the preview covers the page's bar and the panel's
  icons too, and keeps only its own row: the drop-down, the button
  beside it, **↻**, **↗**, and **✕**, which puts it back in its panel.

### v2.6.215 — The panels' shadow beside the chat

- [x] Beside the chat on a wide screen, both panels cast the shadow they
  have when they lie over it on a narrow one.

### v2.6.216 — The agents know the web around the app

- [x] `hi dev web`, in the dev box: where the people see the agent (the
  dev page, its Chat, and its Preview), the app's addresses and how
  they're reached, what each name points at and answers the machine
  (an IT team's proxy, a sign-in, what it says about frames), and what
  the dev page's Preview last couldn't show. The box can't open the
  addresses itself, so an agent asked about "the view window" didn't
  know what was meant.
- [x] The `hi-dev-web` skill, and a line in the box's instructions: the
  dev page's panels, the addresses, hi's relay and what may be in front
  of it, and why a page won't show in the Preview.
- [x] When an address sends the Preview's frame on to another name (a
  sign-in in front of the app, most often), the dev page says where it
  went and what to do, and tells `hi dev web`; a page opened before
  the address changed says to reload.

### v2.6.217 — The Preview behind an IT team's sign-in

- [x] An IT team's proxy in front of the app's names (NetBird's reverse
  proxy, say) signs people in by sending the browser to its sign-in on
  another site, which the Preview's frame can't follow, and keeps the
  session in a cookie of each name's own. When the frame is sent there,
  the Preview offers **Sign in and come back**: the tab goes through the
  app's addresses at the top, where the proxy signs it in, and comes
  back; the frame has the cookie after.
- [x] `/__hi/return/` on the app's addresses sends the browser back,
  only to the app's own addresses, with the helper on or off. Each
  address gets a new relay once, for the route.
- [x] Still sent on after signing in, the Preview says the browser keeps
  the sign-in from the frame, and ↗ opens it.

### v2.6.218 — Sign in and come back on internal addresses

- [x] `/__hi/return/` on the internal addresses too (the app's own
  NetBird peers, and names an IT team points at them), whose relays run
  in the app's service and kept their own list of hi's routes: v2.6.217
  had it only on addresses made public.

### v2.6.219 — The sign-in page covers the panels, and says why no link came

- [x] An ended link's sign-in page covers the whole dev page again. Since
  v2.6.215 the side panels sat above it, so the page's bar seemed to
  vanish a moment after loading, and the panels stayed on top of the
  sign-in.
- [x] Signing in by email or Slack says when the app's Slack app lacks
  `users:read.email`: then only people the machine knows by email can,
  and the page sent the rest nothing while it said a link was on its
  way. Every answer says it, whatever the email, and points at
  `/hi-<app> dev` in the channel; the log says why nothing was sent.

### v2.6.220 — The server's Slack app, set up from the admin page

- [x] The server's Slack page sets its Slack app up, as the New app's
  Slack step does for an app: **Create the Slack app** opens Slack with
  the server's manifest filled in, the app and bot tokens, **Check the
  tokens** reads the workspace and the channels the app is in, and the
  approvals channel is picked from them. **Connect** checks both tokens
  and posts in the channel, as `hi server slack setup` does, keeps them,
  and connects at once; the owner and admins approve. Only the server's
  owner sets it up.
- [x] Set up, **Change its tokens or channel…** keeps the tokens left
  empty, and restarts the server (a user service) to take new ones; a
  system service says the line to restart it.
- [x] `hi server slack setup` checks the app-level token too: Slack
  refusing it was found only when the server connected.

### v2.6.221 — The server's Slack app asks for the scopes it reads with

- [x] The server's manifest asks for `channels:read` and `groups:read`,
  to list the channels the app is in, and `users:read.email`, as an
  app's does: v2.6.220's **Check the tokens** failed with
  `missing_scope` on an app made from the old manifest. Not an app's
  message-reading scopes (history, files, reactions): only an app's lead
  holds conversations.
- [x] **Check the tokens** names the scopes the token lacks, and how to
  add them (OAuth & Permissions, then reinstall); until the app can list
  its channels, the page takes the approvals channel's ID.

### v2.6.222 — The server on a NetBird peer of its own

Approved spec: [hi_server_peer.md](specs/approved/hi_server_peer.md).

- [x] `hi server net join` gives the server a NetBird peer of its own, a
  rootless container named `<machine>-server`, with a setup key and,
  for a network of its own, `--management-url`. The server keeps running
  on the machine; the peer passes ports 7373 and 7374 to its sockets, and
  is its way into its network (served models, team stores) through
  NetBird's SOCKS5 proxy. `hi server init` asks for the key at a
  terminal. `hi server net` says where it is.
- [x] Moving to another network: `join` on a server with a peer. The old
  peer answers beside the new one, and tells each device the new address,
  signed with the server key; devices check it, and follow. It goes after
  a quiet day, 14 days, or `hi server net forget-old`. A server from
  before does the same from the machine's address. `hi server join <new
  address>` takes the same server back, as the same device.
- [x] `hi` on the server's machine reaches it at `127.0.0.1:7373`,
  whatever network the peer is on.
- [x] The admin page's Overview has a **Network** card: the peer, its old
  addresses and the devices still there, **Move to another network…** and
  **Forget the old address** for the owner. Off its network for two
  minutes, the peer is an incident, and the ops channel hears.

### v2.6.223 — The admin page on the server's peer

- [x] When the admin page has no NetBird peer of its own, the server's
  peer carries it too, on ports 1984 and 80: one name and one peer for
  the server and its page, moving together. Its links, `hi server net`,
  and the Network card say so, with the admins' policy on TCP 1984.
- [x] The peers' status checks every half minute leave no podman
  `exec_died` event in the services' logs.

### v2.6.224 — The admin page signs in as an app's dev page does

- [x] The sign-in page takes your email, and sends a link and six digits
  by Slack DM (**Send it to my Slack**) or by email: the Slack account
  is the one with that email in the server's Slack workspace or an
  app's, found as the dev page finds people. **Send me a new link**,
  which DMed the member ID kept for the admin and said it had sent when
  another workspace couldn't find it, is gone.

### v2.6.225 — The server's owner and admins in People

- [x] People's dropdown has **Server** above the apps: the server's owner
  and admins, with **New link**, **By Slack**, and for the owner **+**
  and **Remove**; a name with a person on the machine opens them. On a
  machine without a server it says **Admins**, the machine's own. The
  Machine tab no longer lists them.

### v2.6.226 — Copy for the vault's recovery key

- [x] The recovery key's dialog has **Copy**: its 24 words with a space
  between, as `hi server vault open` takes them, for a password manager.
  It says so when the browser wouldn't copy.

### v2.6.227 — The recovery key copies with its numbers

- [x] **Copy** gives `1. crater 2. express …`, one line, so each word
  keeps its place for the two words asked back; the vault takes the key
  with or without the numbers, on one line or several.

### v2.6.228 — Shared keys in the setup wizard, for Claude too; no OpenRouter management key

- [x] The setup wizard's **Models** always offers a shared key from the
  vault for the app's OpenRouter key, with **New shared key** to make one
  in place; before, the choice was hidden until the vault had one.
- [x] An app's Claude members can use a shared key as their token, by
  reference (`hi app signin <app> claude --from shared/<name>`): in the
  wizard's **Members**, and the app's **Keys and sign-ins**, which offer
  a shared key for OpenRouter too and share it to the app. A new value
  reaches the app within a minute; a move takes it along.
- [x] The OpenRouter management key, and the keys hi made with it, are
  gone: `hi server openrouter`, `hi app key … --managed | --rotate`, the
  Keys panel's line, and the wizard's choice. A key hi made stays the
  app's own key.

### v2.6.229 — The project to adopt is asked once, at the Code step

- [x] The admin page's **New app** start page no longer asks for a
  project to adopt: the Code step asks, with **Look at it**, as `hi app
  new` does. Looking at it there drafts the app's purpose from the
  project's GitHub description when the purpose is still empty.

### v2.6.230 — Orca's look on both pages, by default

- [x] The admin page and the dev page open in Orca's colours (measured
  from orca.dev's app): the work near-black, a lighter left panel, white
  for the one action, colour only for state. Auto's dark is Orca's; a
  theme someone picked stays picked. Spec:
  [hi_pages_design.md](specs/approved/hi_pages_design.md), release 1.
- [x] The chat: each group of steps under one fold with a hairline, each
  step its icon, its verb, and what it touched in monospace; a turning
  ring and a running light while the agent works. The message box: `+`
  to attach, the model and effort beside Stop and Send.
- [x] On both pages: working dots turn, chosen rows are outlined, cards
  lift, meters stay gray until they matter, warnings are a tinted
  callout; the admin page's cards, code, links, and weights are the dev
  page's, and both sign-ins are the same card.

### v2.6.231 — Geist, the helper in Orca's look, and Orca's terminal

- [x] The admin page, the dev page, and the helper on apps draw in Geist
  and Geist Mono (Orca's typeface, OFL, `third_party/geist`), served with
  them and kept a year by version; terminals keep the computer's
  monospace.
- [x] The helper on an app's pages has Orca's look: a near-black panel,
  your message a bubble and the answer plain words, a turning ring while
  it answers, the message box a card with Send round and near-white, `+`
  to attach on Feedback, a dark round button.
- [x] In the Orca theme the terminal is Ghostty's, as Orca has it:
  `#282c34`, white words, Ghostty's palette.

### v2.6.232 — The admin page's Overviews in cards; how long the steps took

- [x] An app's Overview and the server's are cards, as the dev page's
  Release view: where it is and what to do side by side, then what it
  is, its boxes, and its releases; one column on a phone. Spec:
  [hi_pages_design.md](specs/approved/hi_pages_design.md), release 2.
- [x] The admin page's list of apps reads as Orca's sidebar: each app's
  state at the row's end, what it's for under its name.
- [x] The chat's fold over the agent's steps says how long they took:
  "Worked for 2m 14s · Read a file, Edited 2 files".

### v2.6.233 — The app's docs in Orca's look; the pages in the site's demos

- [x] The app's docs page has Orca's look and Geist, as the helper does:
  near-black, light where the computer asks for light. Spec:
  [hi_pages_design.md](specs/approved/hi_pages_design.md), release 3.
- [x] hi5.sh/app/'s demo shows the admin page setting an app up and the
  dev page's chat, drawn by the pages' own stylesheets (the scene player's
  `page` screen, release 4); the site's build copies them from `helper/`.

### v2.6.234 — Point at the Preview's parts from the chat

- [x] The dev page's Preview has **⌖** beside ↻ (and Alt+S): hovering
  the page outlines a part, a click puts it in the chat's message as a
  pill where the cursor is, `[@1 button#pay "Pay now"]`, Shift-click for
  more. Sent, the agent gets for each its page, place, selector, HTML,
  picture, the source when the framework says, and the workspace's files
  `git grep` finds it in, best first (`api/pick/locate`). Pills go whole
  with Backspace, are kept with the draft, and outline their part again
  when hovered. Spec: [hi_app_helper.md](specs/approved/hi_app_helper.md#in-the-dev-pages-preview).
- [x] The relay puts the helper's script in pages loading in a frame
  whenever the script is served regardless of the helper, the helper on
  or off; there it shows no button and asks the app nothing. hi serves it
  with the dev page's origins, the only page it answers.

### v2.6.235 — ⌖ on a page the browser kept

- [x] ⌖ answered on production but not on the preview when the browser
  had kept the preview's page from before v2.6.234: the browser asked if
  it changed, the app said no (304), and the copy without the script
  stayed. A page the relay adds the script to is now always asked for
  whole, and goes without the app's ETag and Last-Modified.

### v2.6.236 — Sign-in health: the server's channel and the admin page

Spec: [hi_app_signin_health.md](specs/approved/hi_app_signin_health.md).

- [x] Each app's service keeps a record of each subscription its agents
  run on, Claude's, ChatGPT's, and agy's: whether it works, its plan, and
  how much of its weekly limit is left. From the proxies (the plan's
  usage on every answer, refusals; the dev box's now too) and from checks
  that spend nothing: Claude's `count_tokens` (or the machine's sign-in's
  usage), ChatGPT's `wham/usage`, and `agy models` in the dev box with
  Google's quota summary.
- [x] The admin page shows them: **!** on the app's row, a **Sign-ins**
  card on its Overview, a line under Claude and ChatGPT in Agents, and agy
  and a dot per sign-in in Keys.
- [x] The hi server's Slack channel hears when a sign-in stops working,
  reaches its limit, has under 10% of its weekly limit left, or is about
  to end: once per sign-in, naming the apps that share it, and "works
  again" after it stopped.
- [x] A running dev box's proxy gets the new hi after an update, once no
  agent in the box is at work.

### v2.6.237 — The dev box's proxy restarted outside the app's service

- [x] v2.6.236's restart of a dev box's proxy, for the new hi, ran podman
  from the app's service, which kept the proxy's monitor in the service's
  cgroup: on 4 of 9 dev boxes it failed and left the proxy stopped (and
  the box offline) until it was started by hand, and the rest would have
  stopped with the service's next restart. The restart now runs in a
  systemd scope of its own, as the app's other containers' starts do,
  and the service starts a stopped proxy again while its dev box runs.

### v2.6.238 — A move past Stage's data overlay; 443 in an app's ask on a domain

- [x] `hi app move` stopped on an app whose Stage runs on a fork of
  production's data: the overlay's work folder holds a folder only the
  box's root may open, and rsync couldn't read it. The move sends that
  folder empty, as the kernel wants it.
- [x] The admin page's **What to ask your IT team** asks for TCP 443 in
  both of an app's policies when its addresses are on the machine's
  domain, names the server's own peer when it has one, and asks for the
  group of the app's owners and developers.
- [x] The guide's Networking page is in three parts: the server and the
  admin page, each app (its ports by how its addresses are named), and
  your own machine.

### v2.6.239 — A move to a machine with a shared key of its own

- [x] `hi app move` of an app on a vault shared key (`shared/openrouter`)
  to a machine with a shared key of the same name failed at the start
  there ("the app has no OpenRouter key"): that machine keeps its own,
  given to its admins' choice of apps, and couldn't give it to an app not
  there yet. The move's check now stops on it with the command, and
  `hi server vault shared give <name> <app> --coming` gives it to an app
  about to move in (or one being received).

### v2.6.240 — Sign-ins and incidents after a move

- [x] An incident about the machine's kernel named the machine an app
  moved from: the watcher's state moves with the folder, and it kept the
  machine's name from when it first saw the app. It takes the name of
  the machine it runs on at every beat.

- [x] The server's channel says a Claude, ChatGPT, or agy sign-in works
  again also when its apps moved to another one (a moved app given a
  shared key), once the new one is known to work, and what they use now.
  It said "stopped working" and nothing after.
- [x] `hi app move`'s check warns when the app is on the machine's Claude
  sign-in and the other machine has none its proxies can use, with the
  shared key there to give it; it took `~/.claude.json`, which Claude
  Code writes signed out too, for a sign-in, and looked only at Claude
  members, not the dev box, which every app has.

### v2.6.241 — Side panels without shadows

- [x] The dev page's left and right panels cast no drop shadow, beside
  the chat or over it on a narrow screen: the panel's line is its edge.

### v2.6.242 — Earlier sessions, Publish, and messages Claude didn't take

- [x] A task finished and started again gets its branch's folder back,
  where the agents keep their sessions: its workspace's session menu and
  chat show only the sessions of its worktree as it is now (and one
  resumed there), not the earlier work's.
- [x] The session menu lists a workspace's earlier sessions under
  "Earlier sessions here", each with when it started and when it was last
  active, from its own records rather than its file's time.
- [x] Publish's "Then close …" takes only work that's in the version: a
  workspace with no commits of its own isn't closed and removed with it.
  It says "Nothing committed yet", not "Published ✓"; Discard is in its ⋯
  menu, and Done on its task closes the task and removes the workspace.
- [x] A dialog of Claude Code's own while herdr says it's idle, such as
  its offer of auto mode, shows in the chat as a question to answer. A
  message isn't sent into it, where it was lost: the page says to answer
  first, and the message stays in the box.
- [x] A message the agent didn't take stays in the chat, marked, with
  "Put it back in the box", instead of going after 20 seconds.
- [x] A new dev box's Terminal opens without herdr's welcome.

### v2.6.243 — A new NetBird setup key is used

- [x] A dev box peer whose first setup key NetBird refused (expired, or
  used up) joins with the next key given, from `hi app dev <app> netbird`
  or the admin page. NetBird writes its config on its first start, also
  when the key is refused; hi took that for joined, ran the peer without
  the new key (NetBird then asked for an SSO login in a browser), and
  deleted the key unused.
- [x] A key goes only once NetBird says the peer is on its network; a
  joined peer that's only stopped keeps its identity.
- [x] When NetBird refuses the key, the command and the admin page say
  NetBird's reason and to ask for a new key, instead of "joining".

### v2.6.244 — Sign in and come back through NetBird's sign-in

- [x] **Sign in and come back** on the dev page's Preview puts the next
  address in `/__hi/return/`'s path, not its query: NetBird's reverse
  proxy, after its sign-in, sends the browser back to the path without
  the query, so the tab stopped at "That isn't one of this app's
  addresses." on the first address that asked for a sign-in, and the
  frame there never got it. `/__hi/return/?to=` still works for dev
  pages already open.
- [x] When the frame is still sent on after signing in, the Preview no
  longer blames the browser alone: ↗ to sign in in a tab of its own,
  then ↻.

### v2.6.245 — The app sends to Slack through hi

Approved spec: [hi_app_say.md](specs/approved/hi_app_say.md).

- [x] An app's box has `$HI_SAY_URL`: the app POSTs `{"text", "to",
  "thread"}` and hi sends it from the app's Slack bot, in its channel, in a
  thread, or as a DM to someone in the channel or with a level in the app.
  No app needs a Slack token of its own.
- [x] Production sends; the preview answers what it would have sent and
  sends nothing.
- [x] 30,000 characters a message, 60 messages an hour per slot.
- [x] The dev box's instructions and the hi-dev-say skill say how app code
  sends to Slack, and that it records what it sent so a restart doesn't
  send it twice.

### v2.6.246 — GitLab tasks show their comments

- [x] A task on GitLab shows its comments on the dev page and in `hi app
  task show`, from GitLab's API (`glab issue view` leaves them out), without
  GitLab's own notes (status, title, commits). Before, a comment from `hi
  app task comment` or the page reached GitLab but never showed in hi.
- [x] An owner edits and deletes a GitLab task's comments from the dev page,
  as on GitHub.

### v2.6.247 — `hi dev <command> --help` posts nothing

- [x] `hi dev <command> --help` (or `-h`) shows that command's lines of
  `hi dev`'s usage. Before, `hi dev say --help` posted "--help" in the
  app's channel.
- [x] An option alone is never a message: `hi dev say`, `hi dev note`, and
  the task commands that take text refuse `--verbose` and the like instead
  of posting or saving it.

### v2.6.248 — A publish keeps what the preview gathered

- [x] A preview that gathered data production never got keeps it, after
  a publish and when new work goes on it. Before, the first publish
  without the preview's data forked production's empty database (the app
  makes one as it starts) over it, and copying the preview to production
  then copied that empty fork. On orders the 271 items were left only in
  `run/preview-data-before/`.
- [x] The release and copy events in versions.json say that production got
  the preview's data.
- [x] On the dev page, copying a preview that runs on a fork of production
  says it gives production back its own data from then.

### v2.6.249 — Model calls from apps that ask for gzip are counted

- [x] hi's model proxies (an app's models socket, the boxes' Claude,
  OpenRouter, and ChatGPT proxies, and the OpenRouter fallback) drop the
  caller's `Accept-Encoding`, so the answer reaches hi unpacked and its
  usage is read. An app whose fetch asks for gzip (Bun's, Node's) had none
  of its calls counted: not in its spend, its budget, the preview's daily
  limit, or the shared key's check, which then took its spend for someone
  else's.
- [x] The shared key's warning says what OpenRouter counted, in the last how
  many minutes, which apps on which machine use the key and what they
  counted, and what else the gap may be; no clock time in the server's zone.

### v2.6.250 — The dev page's Security is Users and Keys

- [x] The left panel's Security splits in two: **Users** (who may do
  what; owners only) and **Keys**. Keys shows one part at a time, picked
  with chips above it: SSH key, Settings, Keys and sign-ins (owners), and
  Sites, which counts the sites agents asked for. A site's ask opens Keys
  on Sites, and Editor's "Add my key" on SSH key. Vibe mode hides Users
  as it hid Security.

### v2.6.251 — Env variables for all three, in plain words

- [x] Keys' Settings is **Env variables**. Its default is new: the dev
  box, the preview, and production get the same variable (a value, a
  file, or a shared key), listed once as "the dev box too". Preview and
  production, each alone, and the dev box alone are still there.
- [x] Remove takes a shared key's variable from every place, the dev box
  too; before, it left the dev box's when both had one.
- [x] Users and each Keys part explain themselves in short, plain
  sentences under "How it works", below the controls.

### v2.6.252 — The dev and admin pages in plain words

- [x] The text on the dev page and the admin page (captions, tooltips,
  buttons, questions, toasts, empty lists) is in short, plain sentences,
  in the style of ASD-STE100 Simplified Technical English. Long
  explainers move below their controls as "How it works" lists
  (Decisions, Snapshots, the preview's data, the helper; on the admin
  page Budgets and approval, Env variables, People, Spend, Terminal,
  Email, the vault, the dev box's sites).
- [x] The dev page's Addresses drop their caption.
- [x] One word for one thing: Env variables, publish, dev box, preview.

### v2.6.253 — Rewind is in the chat

- [x] Rewind moves from the right panel into Chat, as in Orca: under each
  of your messages, Copy, the time it was sent, and ↶ "Rewind to here"
  (when the pointer is on the message; always on a touch screen). ↶ opens
  one dialog: the message, the files that go back, and Code and chat,
  Chat only, or Code only. It shows only while Claude Code runs and has
  a point for that message. The right panel opens on the preview.

### v2.6.254 — Copy in the chat

- [x] Each reply in Chat has Copy under it, as your messages do, and each
  code block has Copy in its corner (in tasks and decisions too). They
  show when the pointer is on them; always on a touch screen.

### v2.6.255 — Queued messages, and Steer

- [x] A message sent in Chat while the agent works (or with others
  queued) waits in **Queued**, above the box, as in Orca. hi sends the
  next one when the agent's turn ends, one turn at a time, from the
  broker: the page can be closed, and the queue (run/chat-queue.json)
  outlives a restart. **Steer** sends one now, into the turn that runs
  (what Send did before while the agent worked); ✕ takes one out. A
  question of the agent's own holds the queue until it's answered.

### v2.6.256 — Pictures in the chat

- [x] Chat shows the pictures a session names as thumbnails, as in Orca:
  one a tool read or wrote (under its steps), and one a message names,
  absolute, from ~/, or relative to the session's folder (under the
  message). A click shows it whole, with Open in a new tab. They come
  from the dev box's home or clone only, through api/chat/image, which
  serves pictures (png, jpg, gif, webp) and nothing else.

### v2.6.257 — Fork, ↑, and the time on responses; Ctrl+Enter steers

- [x] Under each of the agent's responses in Chat, as in Orca: Copy (the
  whole response), Fork, ↑ (to the start of the response), and the time.
  One row for each response, under its last reply.
- [x] Fork starts a new chat from a response: hi copies the conversation
  as it is now (not a branch a rewind left) up to the end of that
  response's turn into a new Claude Code session beside the old one,
  stops the agent, and resumes the new session in the workspace. The
  old chat stays in the session menu. Not while the agent works.
- [x] Ctrl+Enter (⌘Enter) in the chat's box steers: the message goes now,
  into the turn that runs, not into the queue.

### v2.6.258 — An eye on key fields

- [x] Every field that hides what's typed, on the dev page and the admin
  page (an env variable's value, a provider key, Slack's tokens, a
  NetBird setup key), has an eye: a click shows what you typed or
  pasted, a second hides it. Saving hides it again. One script for both
  pages (reveal.js), which also takes fields the pages add later.

### v2.6.259 — Changed files at the end of a response

- [x] A response that changed files ends with a card, as in Orca: "N
  changed files +A −R", and each file Added (a new file) or Edited, with
  its folder and its lines. A click on one opens its changes (a line
  diff of what the agent's Edit, Write, and MultiEdit calls took out and
  put in); Copy copies them. A call that failed doesn't count.

### v2.6.260 — Branches pushed from people's own machines

- [x] The broker looks at the app's GitHub or GitLab project every 2
  minutes, with the machine's `gh` or `glab` sign-in, running nothing
  from it. Each branch but dev's and `production` is kept in the app's
  repository as `pushed/<branch>`; the dev box reads it as
  `origin/pushed/<branch>`. One deleted there goes, unless it is on
  Stage.
- [x] The dev page's Publish lists them under **Not on the preview yet**:
  who pushed, the commits dev hasn't, the files, with **Try** (Stage
  alone, with a fork of production's data) and **Add to Preview** (into
  dev, with `hi dev ship`'s checks). A clash opens the Stuck dialog: an
  agent in the dev box combines them, or the change there last makes
  way. **Check now** looks at once.
- [x] The work is recorded as "pushed to GitLab by <author>", in the
  merge message, the versions, and the release.
- [x] A push straight to dev's branch is one more branch, added the same
  way; hi's push after is a fast-forward. A push to `production` isn't
  taken: the ops channel hears once.
- [x] `hi app branches <app> [--fetch]` on the machine; `hi dev branches
  [--fetch]`, `hi dev preview --pushed <branch>`, and `hi dev ship
  --pushed <branch>` in the box.
- [x] The daily fetch of a private upstream on GitLab signs in with
  `glab`, not only `gh`: it failed with "could not read Username".
  Approved spec: [hi_app_pushed_branches.md](specs/approved/hi_app_pushed_branches.md).

### v2.6.261 — Work from your own machine, in the guide

- [x] A guide page, **Work from your own machine**: the workflow for
  developers who clone the app's GitHub or GitLab project and push
  branches, step by step, with conflicts, checks, settings and data,
  the pushes hi doesn't take, and how to protect `main` and
  `production` (force push on for `production`: Publish force-pushes it).
- [x] A pushed branch on Stage that was pushed again since shows **Try
  again**, and says Stage has it as it was before the last push. Before,
  Try was hidden while the branch was on Stage.
- [x] `main` on the remote with only a merge commit dev hasn't (a merge
  request merged there after its branch was added) shows as waiting.
  Before, it was hidden, and hi's push of dev failed until it was added.

### v2.6.262 — Work on a pushed branch from Start something new

- [x] The chat's **Start something new** has a card, **Pushed to
  GitLab** (or GitHub): the 5 newest branches pushed from people's own
  machines that dev hasn't, with who and when, each with **Work on it**.
  It makes a workspace whose branch has the same name and starts where
  the pushed one is, with the agent picked below. The agent first says
  what the branch does and whether it looks ready, and changes nothing
  until told. A workspace on that branch already shows **Open**.
- [x] In Publish, a pushed branch's **Try** sits beside **Add to
  Preview**, not in the middle of a wide row.

### v2.6.263 — Work on a push straight to main

- [x] **Start something new**'s card lists a push straight to `main`
  too. **Work on it** makes a workspace `main-<commit>` from that push,
  since no workspace can have dev's own branch. Adding that workspace
  adds the push, and hi can push dev to GitLab again.

### v2.6.264 — Inspect a pushed branch

- [x] **Inspect**, beside **Work on it** in Start something new's card
  and beside **Try** in Publish: an agent in a workspace
  `inspect/<branch>-<commit>`, a checkout of the push, reads it and says
  what it changes and what it is for, whether it merges cleanly with dev,
  new dependencies, keys, database changes and the tests, and whether it
  looks ready. Then it offers `hi dev preview --pushed` to try it and
  `hi dev ship --pushed` to add it as its author's work, and takes one
  only when told. A second click opens the same inspection
  (**Inspection**); a new push gets a new one.
- [x] An inspection's workspace never offers **Add to Preview**, and
  `hi dev ship` refuses its branch.
- [x] In a narrow Publish panel, a pushed branch's buttons go under its
  name instead of over it.

### v2.6.265 — Agent buttons in Start something new, the rest in Publish

- [x] A pushed branch's buttons, by where they are: **Inspect** and
  **Change it** (was Work on it) start an agent, in Start something new;
  **Try on Stage** (was Try) and **Add to Preview** act at once with no
  agent, in Publish. Inspect is no longer in Publish; the row's hover
  says where it is. Each button's hover says whether it starts an agent.
- [x] The guide page moved to /guide/app/work-from-your-own-machine/
  (the old address forwards), with a table of the four buttons.

### v2.6.266 — Backblaze backups, with their region

- [x] **Copy offsite…** on the admin page asks for the bucket's region,
  between its address and its keys. It fills in the region when the host
  names it (`s3.<region>.backblazeb2.com`, Wasabi's, and AWS's); empty is
  us-east-1.
- [x] `hi app backups --offsite` and `hi app restore --from` take the
  region from such a host when `--region` isn't given: Backblaze refuses
  a request signed for us-east-1.
- [x] The admin page's dialogs of more than one step go on to the next
  step: the first step's close no longer cancels the second, so **Copy
  offsite…** never got past the key ID before.

### v2.6.267 — An offsite address needs its bucket

- [x] `hi app backups --offsite` and **Copy offsite…** refuse an address
  with no bucket after the host, before anything is saved: restic said
  only "bucket name not found", and hi had kept the address.
- [x] Keys piped into hi (as the admin page does) print no prompt, so
  the page's error is the error alone.

### v2.6.268 — One bucket for every app, set on the server

Approved spec: [hi_server_backups.md](specs/approved/hi_server_backups.md) (release 1).

- [x] `hi server backups --bucket s3:https://<host>/<bucket>`: one bucket
  for every app on the machine, its keys in the vault at
  `hi/server/backups`. Each server writes to a folder of its own
  (`<name>/`, the short hostname by default), claimed with
  `hi-server.json`, so several servers share a bucket.
- [x] Apps copy to `<name>/apps/<app>/` unless they have a bucket of
  their own or are turned off (`hi server backups on|off`,
  `hi app backups --offsite server|off`).
- [x] The plan: daily snapshot time and how many to keep, for every app;
  `hi server backups now` copies at once.
- [x] The admin page's server **Backups**: the bucket, the plan, and
  each app's last snapshot and copy, with **Back up now** and on/off for
  the apps picked.

### v2.6.269 — Backups shows a backup while it runs

- [x] The server's **Backups** shows each running **Back up now** job
  (started when, how many apps to go, **Show the output**), marks its
  apps **Copying…** until each is in the bucket, and refreshes every 5
  seconds while one runs. **Back up all now** waits until it ends.

### v2.6.270 — The server backs itself up, and one queue for every app

Approved spec: [hi_server_backups.md](specs/approved/hi_server_backups.md) (release 2).

- [x] `hi-backups.timer`, installed by the server as it starts, backs up
  each app in turn every day and waits for its copy, then the server's
  own state; each app's own snapshot timer goes once it runs.
- [x] The server's state (its folder, the vault as it is, the admin
  page's settings; never the vault's key file) goes to
  `<name>/server/`, its key in the vault and sealed beside it to the
  recovery key. `hi server backups now --server`.
- [x] Weekly `restic check` of each copy in the bucket, monthly with 1%
  of the data read; `--limit-upload`; Recent runs on the page.

### v2.6.271 — An Open menu on every app row

- [x] Each app in the admin page's apps list has its own **Open ▾**
  (Production, Stage, Dev page); no need to open the app first. The bar
  keeps the open app's button when the list is not shown.
- [x] The menu is drawn over both panels: the right panel's drag edge no
  longer catches the pointer over it. An address that waits for NetBird
  shows "(waits)" and does not open a blank tab.

### v2.6.272 — Try on Stage for your own work, and space between cards

- [x] Publish's "Not on the preview yet" rows have **Try on Stage** beside
  **Add to Preview** for a workspace's work too, as a pushed branch's
  row has; **Try on Stage again** once the work has commits since.
- [x] The admin page's cards listed one under another (the server's
  Backups) have the cards grid's gap between them.

### v2.6.273 — Publish's buttons side by side

- [x] In Publish's rows, **Try on Stage** and **Add to Preview** sit
  together at the row's end; the name takes the room before them.

### v2.6.274 — Restore, in place of Show the next version

- [x] With one piece of work alone on the preview, Publish says "Shows
  only …, to try it. It is not added." and its button is **Restore**,
  at the row's end as Add to Preview is.

### v2.6.275 — Google Cloud DNS for the machine's domain; Stage at `<app>-stage`

Approved spec: [hi_net_domain_googleclouddns.md](specs/approved/hi_net_domain_googleclouddns.md).

- [x] `hi net domain <domain> --dns googleclouddns --key-file <key.json>`:
  a service account's key, checked and kept in the vault; the library
  gets it as a file of its own, mode 0600, only for each call.
  `--project` when the key names none.
- [x] Stage's name on a machine's domain is `<app>-stage.<domain>`;
  `<app>-preview.<domain>` stays as a second name until a later release.

### v2.6.276 — Restore a whole server from the bucket, and test restores

Approved spec: [hi_server_backups.md](specs/approved/hi_server_backups.md) (release 3).

- [x] `hi server restore --from s3:https://<host>/<bucket>/<server>` on a
  new machine: the server's folder, vault (opened with the recovery key,
  sealed for this machine), admin page, and every app with its settings
  from that vault; the bucket's folder taken over.
- [x] `hi server backups test-restore [<app>... | --server]` and **Test**
  on the admin page's Backups: each newest copy restored to a folder of
  its own, read back, checked, and removed.

### v2.6.277 — Rehearse a server restore on a spare machine

- [x] `hi server restore --drill`: everything comes back as in a real
  restore, but nothing starts, the bucket's folder stays the old
  server's, and the restored copy has no bucket, so a rehearsal on a
  spare machine never touches the server that still runs.

### v2.6.278 — A restore asks for its keys before it starts

- [x] `hi server restore` refuses empty bucket keys or recovery words
  before reaching the bucket, instead of the bucket's 403.
- [x] Checked for real: `hi server restore --drill` of a test server onto
  a spare machine brought back its vault and six apps, each matching the
  live server (hi_server_backups.md, As built, release 3).

### v2.6.279 — The admin page's name under the machine's domain

- [x] `hi server address <name>.<domain>` (or **Admin page address** in
  the Network view) puts the admin page at that name under the machine's
  domain, in place of `admin.<domain>`: hi keeps the record and the
  certificate, and removes the old name.
- [x] It works when the server's peer carries the page: the record points
  at the server's peer, which passes 443 to the page.

### v2.6.280 — Workers in the chat

- [x] What Claude Code runs in the background (a command, an agent, a
  monitor) shows as a pill above the chat's box, **N workers**, as in
  Orca. A click opens a list of them: what each runs and when it
  started. Esc or a click outside closes it.
- [x] A worker starts with its tool's result (`backgroundTaskId`,
  `taskId`, or an async agent's id) and ends with Claude Code's task
  notification that has a status, or a monitor that expired. A
  notification read in the middle of a turn ends it without a note.
- [x] A long session's workers from before the steps shown come with the
  first read; none show while the agent is not running.

### v2.6.281 — Time on the dev pages

- [x] People on the admin page shows each person's time on the apps' dev
  pages ("3 h 20 min on dev pages"), and their page has **On dev
  pages**: the time a dev page was open, shown, and in use.
- [x] The dev page's presence socket counts it: a person is in use while
  one of their windows is, once however many windows they have. A
  window is idle after 3 minutes without a key, a click, or a scroll, or
  at once when it's hidden; the quiet minutes before are taken back.
- [x] Each app keeps the totals in `run/face-time.json`, written each
  minute while someone works; the People view adds them up by person.

### v2.6.282 — Machines that share a domain

- [x] With no name set, the admin page's name under the machine's domain
  is its NetBird peer's, `<machine>-server` or `<machine>-admin`, not
  `admin`, so machines that share the domain don't want the same name. A
  page that was at `admin.<domain>` keeps it. **Use admin** leaves the
  Network view; an empty name is the peer's.
- [x] Beside each name it keeps, hi puts a TXT record that names the
  machine. It refuses a name that another machine's mark has, or that a
  record hi didn't make points elsewhere, and says which on the Network
  view; `hi server address` refuses it up front. No app can have the
  page's name.

### v2.6.283 — Your apps in Slack's Home tab

Approved spec: [hi_slack_one_app.md](specs/approved/hi_slack_one_app.md),
release 1.

- [x] The server's Home tab in Slack starts with **Your apps**: each app
  on the machine the person is in (by member ID, or by email), their
  level, and links: **Dev page** for owners and developers, **Stage**,
  **Production**, and **Channel**; **Admin page** for the server's
  admins. Someone in no app is told to ask an owner.
- [x] The server's Slack app is `hi`, with the leads' channel scopes,
  their events, and `channels:manage`, `groups:write`. The admin page's
  Slack section names the scopes an older app lacks, with the manifest to
  paste.

### v2.6.284 — Apps on the server's Slack app

Approved spec: [hi_slack_one_app.md](specs/approved/hi_slack_one_app.md),
release 2, part 1.

- [x] `hi app slack shared <app> [--ops <channel> | --make-ops]` moves an
  app's bot to the server's Slack app, `@hi`: two channels with `@hi` in
  both, the app's own tokens dropped, the lead restarted.
- [x] The server routes each event by its channel to that app's lead,
  through a socket in the app's keys; `/hi <app> …`, or an app's words in
  its channel, become the lead's `/hi-<app>`. A command to a lead that
  isn't running hears so; a mention, once an hour.
- [x] The lead's proxy answers Socket Mode itself from that socket, puts
  the server's token in, and lets the lead reach its two channels, and
  the files it was given, only. The lead's box never holds the token.
- [x] On the server's bot: the lead takes no DMs, hi's DMs start with the
  app's name, `/hi <app>` in every hint, and the ops channel can't be
  turned off.

### v2.6.285 — New apps on the server's Slack app

Approved spec: [hi_slack_one_app.md](specs/approved/hi_slack_one_app.md),
release 2, part 2.

- [x] A new app is on the server's Slack app, `@hi`, when the server's
  app has the leads' scopes: the wizard (terminal and admin page) has no
  Slack app step, and its Channel step takes two channels after
  `/invite @hi`, or makes them: **Make them for me** on the page (with
  **Read again** as before), "Make #<app> and #<app>-ops?" in the
  terminal. The owners are invited to both.
- [x] An app's Slack section on the admin page has **Use the server's
  Slack app**, with an ops channel made or given; an app on it shows its
  two channels and nothing else to keep.
- [x] `hi app rename` of such an app has nothing to paste in Slack.

### v2.6.286 — The link DM on @hi

- [x] On the server's Slack app, the DM with an app's links says to talk
  with the lead in the app's channel, not in the DM, where nobody can
  write; and "These links have ended" names the app.

### v2.6.287 — The Home tab draws again

- [x] The Home tab is drawn again each time it is opened. slack-go's
  `PublishView` sent `"hash": ""`, so Slack refused to replace a tab
  drawn before (`hash_conflict`): a person saw their first Home tab for
  good, without **Your apps**. hi now sends no hash.

### v2.6.288 — The server's Slack app is "hi5 agent"

- [x] The server's Slack app's manifest describes it as "hi5 agent".

### v2.6.289 — A lead's channel list on @hi

- [x] On the server's Slack app, `users.conversations` from a lead goes on,
  and the proxy keeps only the app's two channels in Slack's answer:
  Hermes built its channel directory from it and logged a refusal at
  every start. The proxy asks Slack for plain answers to the calls it
  reads (that one, and an upload's, whose files the lead may read
  again): a gzip answer couldn't be read.

### v2.6.290 — Name the channels hi makes

- [x] The New app wizard's Channel step on the server's Slack app takes
  the names of the two channels hi makes: the app channel (the app's name
  by default) and the ops channel (empty: the app channel's with `-ops`),
  in the page's **Make new channels** and the terminal's questions. A
  taken name says to type another, or to invite `@hi` to it and pick it;
  when only the ops channel fails, the app channel stays made and picked,
  and isn't made again on the next try.

### v2.6.291 — The server's peer stops starting over

- [x] The server's NetBird peer, when it carries the admin page, passes
  443 whether or not the page has a name under the machine's domain yet:
  its script changed with the page's domain (v2.6.279), and each change
  made the peer again. On prod1 that was every 30 to 60 seconds for 18
  hours: the page, at `<peer>.<domain>`, and the server came and went.
- [x] A peer still joining its network, which says no name, leaves the
  name it had: the page took it for no peer, dropped its domain, and so
  changed the peer's script again.
- [x] The page takes the server's peer as carrying it from the server's
  settings, with the name NetBird said last, or the one the peer joined
  with.
- [x] The Network view no longer shows "null" under the page's name.

### v2.6.292 — No dead links before a network

- [x] Before an app's NetBird peer has joined any network, the DM with a
  person's links gave the NetBird name hi would ask for
  (`<app>.netbird.cloud`), which leads nowhere. It says the app isn't on
  a network yet, how an admin gives it one (a setup key in the app's
  Network on the admin page, or `hi app dev <app> netbird`), and to ask
  for the links again then.

### v2.6.293 — No links to ask for before a network

- [x] Asked for links (`/hi <app>`, or the lead running `hi app web
  link`) while no address of the app leads anywhere (its peer has joined
  no network, and none is public), hi makes no key and sends no DM: the
  answer says the app isn't on a network yet, that the lead still answers
  in the channel, and how an admin gives it one.

### v2.6.294 — The server's NetBird key for apps

- [x] The server keeps one reusable NetBird setup key for its machine's
  apps, in the vault with its other keys: Server → Keys → **NetBird for
  apps** on the admin page, or `hi server netbird set | unset`. hi never
  shows it again.
- [x] A new app joins with it by default: the New app wizard's Network
  step (page and terminal) offers the server's key, another key (for
  another NetBird network), or later; an answers file says
  `"netbird_from": "server"`, never the key.
- [x] An app not on a network yet joins with it: **Join with the
  server's key** in its Network on the admin page, or `hi app dev <app>
  netbird --server`.

### v2.6.295 — Delete a left-behind app for good

- [x] **Bring an app back** on the admin page has **Delete…** beside each
  folder: after the app's name is typed, hi deletes the folder, the app's
  settings in the vault, and its snapshots (an offsite copy stays).
  `hi app rm <folder> [--purge]` does it on the machine, for a folder of
  an app that isn't one here now, and nothing else.

### v2.6.296 — The list follows Delete and Bring back

- [x] Once Delete… or Bring back has run, the New app screen draws its
  list again, without a reload: a folder deleted or brought back leaves
  Bring an app back.

### v2.6.297 — The app knows who is signed in

Approved spec: [hi_app_users.md](specs/approved/hi_app_users.md).

- [x] `hi app users <app> on [--channel] [--group <handle>]`: production
  and Stage let in only people signed in with their own link from hi,
  by Slack or email; `off` lets everyone in again.
- [x] The relay tells the app who each person is, in `X-Hi-Email`,
  `X-Hi-Name`, `X-Hi-Groups` (Slack user groups), and `X-Hi-Level`, and
  removes those headers from what browsers send, on every relay.
- [x] Who may sign in: the people with a level, and the app's channel or
  Slack user groups as the owners chose, checked again within minutes.
- [x] A page load without a sign-in goes to **Sign in to <app>**, which
  sends a link and a code by Slack or email; anything else gets 401.
- [x] `/hi <app>` sends the app's users their links; `hi dev web` and the
  hi-dev-web skill tell the agents how the app reads the headers.

### v2.6.298 — Sign-in: hi's paths too, and signing out

- [x] With `hi app users` on, hi's own paths (the helper, `/docs/`,
  `/llms.txt`) need the sign-in too; only the sign-in's own answer
  without it.
- [x] `/__hi/sign-out` signs this browser out.
- [x] Someone let in by the channel or a group needs an active Slack
  account; the channel's members are listed without asking Slack about
  each one; Slack's last answer counts for an hour at most.
- [x] Nobody gets in without an email for the app; the sign-in page shows
  in the dev page's Preview, sends someone signed in on, and never takes
  a key from the page it goes back to.

### v2.6.299 — Sign-in on the dev page

- [x] **Sign-in**, a shield in the dev page's left panel, for the
  owners: turn sign-in on or off, and choose who may sign in: the app's
  channel, and Slack user groups picked from a list (or typed in).
- [x] Each change applies from the next request, and the app's channel
  hears it.

### v2.6.300 — Sign-in: a rule for each address

- [x] Stage and production each have their own rule, picked with radio
  buttons on the dev page's Sign-in panel or with `hi app users <app>
  stage|production|both <rule>`: no sign-in; owners, developers, and
  contributors; and the app's Slack channel, chosen Slack user groups,
  or anyone in the Slack workspace (not its guests).
- [x] `/hi` and the sign-in page send someone without a level the links
  of the addresses their rule lets them into.
- [x] Sign-in's shield is hidden in Vibe mode, also for people whose Vibe
  mode was kept before it came.

### v2.6.301 — Sign-in: no rule for Slack user groups

- [x] The dev page's Sign-in and `hi app users` offer four choices for
  each address: no sign-in; owners, developers, and contributors; the
  app's Slack channel; anyone in the Slack workspace. A groups rule kept
  from v2.6.300 reads as owners, developers, and contributors. The app
  still gets each person's Slack user groups in `X-Hi-Groups`.

### v2.6.302 — A leftover production box goes by itself

- [x] When production has waited 5 minutes for its workers, and the box
  that keeps them is one of the app's own production boxes, still
  running, but not the one production is on, hi removes it and says so
  in the ops channel. A service restarted in the middle of a deploy left
  one on prod1 (ledger): it kept the workers for 37 hours, ran old code
  against production's data, and the incident asked someone at the
  machine to remove it. Any other holder still opens the incident.

### v2.6.303 — A release is one line in the channel

- [x] A new release is one line: `New PROD version (v4) :rocket: -> App:
  link - Docs: link - Changelog: link`, with no thread under it; what it
  brings is on the docs' changelog page, which now also says who released
  it. A rollback, a release again, or one that moved data keeps its
  thread (the snapshot to go back with), as does an address without the
  docs.

### v2.6.304 — One ops feed for all apps

- [x] The server has one ops feed: Server → Slack on the admin page, or
  `hi server slack ops <channel ID>`. New apps take it as their ops
  channel; the wizard picks it, makes the app's channel alone, and lets
  a person pick or make another ops channel instead
  ([hi_slack_ops_feed.md](specs/approved/hi_slack_ops_feed.md)).
- [x] Each notice in an ops channel is one short line, and the detail is
  in its thread. In the feed, the line starts with the app's name.
- [x] A reply in a notice's thread, a reaction or a button on it, or a
  new message `@hi <app> …`, reaches that app's lead only. Other
  messages to `@hi` there hear how.
- [x] A lead answers in its own threads in the feed, and reads or
  touches nothing else there. Changing the feed moves the apps on it;
  `hi app ops <app> feed` moves one.

### v2.6.305 — Agents know hi's sign-in does logins

- [x] When a user asks for a login, accounts, roles, or permissions, the
  dev box's agents build on hi's sign-in and its headers, not a login of
  their own. They tell the user how an owner turns it on: the dev page's
  Sign-in panel, or `hi app users` on the machine
  ([hi_app_users.md](specs/approved/hi_app_users.md)). The instructions
  every agent reads say so, the hi-dev-web skill loads for it, and new
  web apps' `AGENTS.md` says it too.

### v2.6.306 — Slack user groups reach the app

- [x] Both Slack manifests ask for `usergroups:read`, which `X-Hi-Groups`
  needs: without it Slack refused the list and every app got no groups.
  A Slack app made before this lists the scope among those it lacks, and
  the advice says what it costs and to reinstall
  ([hi_app_users.md](specs/approved/hi_app_users.md)).

### v2.6.307 — Slack user groups really reach the app

- [x] hi counted every Slack user group as deleted: Slack says
  `date_delete: 0` for a live one, which the Slack library makes 1970,
  not the zero time. `X-Hi-Groups` now has the person's groups.

### v2.6.308 — A new machine sign-in is seen at once

- [x] After `codex login` or `claude login` on the machine, an app that
  stood signed out on the old sign-in waited up to 10 minutes for its
  next check. The sign-in's file is now newer than the last check, so
  the next minute checks it
  ([hi_app_signin_health.md](specs/approved/hi_app_signin_health.md)).

### v2.6.309 — hi renews the machine's ChatGPT sign-in

- [x] Apps on the machine's ChatGPT sign-in renew it three days before
  its access token runs out, as they do their own, and write it back into
  Codex's `auth.json`. Before, only Codex running on the machine renewed
  it, so on a server where nobody ran Codex it ran out after ten days
  ([hi_app_subscriptions.md](specs/approved/hi_app_subscriptions.md)).

### v2.6.310 — One ops channel per server

- [x] The approvals channel and the ops feed are one channel, the
  server's ops channel: approvals, the server's warnings, and every app's
  ops lines. Set on Server → Slack or with `hi server slack ops`; every
  app on `@hi` uses it, and moves with it. A server with both keeps the
  feed.
- [x] One breakage, one post: apps on the ops channel leave their sign-in
  fallback lines to the server's sign-in news.
- [x] The channel hears incidents, breakage, stuck work, and security
  that matters. Routine changes (settings, jobs that worked, terminals,
  sign-in rules, levels below owner) stay in Activity
  ([hi_slack_one_ops_channel.md](specs/approved/hi_slack_one_ops_channel.md)).

### v2.6.312 — A shorter new app wizard

- [x] No purpose step, on the page or in `hi app new`: an adopted
  project's GitHub description is the purpose, else none. No lead step
  for an app on `@hi`, where the lead is `@hi` in Slack.
- [x] Shared keys named `claude` and `openrouter` are picked by default
  in the Members and Models steps.
- [x] hi invites nobody to the server's ops channel: not a new app's
  owners, not an app's owners when it moves there. The server's admins
  add people themselves. The terminal's channel step on `@hi` no longer
  offers an ops channel of the app's own
  ([hi_admin.md](specs/approved/hi_admin.md),
  [hi_slack_one_ops_channel.md](specs/approved/hi_slack_one_ops_channel.md)).

### v2.6.313 — The bill of materials reads every common lockfile

- [x] The bill reads `yarn.lock` (Yarn 1 and 2+), `pnpm-lock.yaml`,
  `npm-shrinkwrap.json`, `poetry.lock`, `pdm.lock`, `Pipfile.lock`,
  pinned `requirements*.txt`, and `Cargo.lock`, beside `bun.lock`,
  `package-lock.json`, `uv.lock`, and `go.mod`. An adopted Yarn app's
  bill listed none of its packages, so advisories missed them and the
  weekly look reported every installed package as missing from the bill.
- [x] What a bill can't see (a manifest with no lockfile hi reads, a
  requirements line not pinned) is one incident per ecosystem, not a
  count of every package, and it says the fix is a lockfile in the
  project. Bills from an older hi are made again after an update; the
  weekly look runs again at once after a release.
- [x] `hi app adopt` says which lockfiles the bill will read, and what it
  can't list; the survey installs exactly from a lockfile, commits one
  the project lacks, and pins downloaded programs by checksum
  ([hi_watch.md](specs/approved/hi_watch.md)).

### v2.6.314 — The lead runs the newest GPT Sol

- [x] A new app's lead is `gpt-sol-latest`, the newest GPT Sol, on
  OpenRouter or a ChatGPT plan; it was this machine's Hermes model. An
  app with no lead model still runs the machine's.
- [x] On a ChatGPT plan the proxy runs `gpt-<family>-latest` on the
  plan's newest `gpt-<version>-<family>`, read from the plan each hour:
  the plan refuses the alias itself. The wizard, the admin page and
  `hi app member` accept it when the plan has that family; the terminal
  wizard offers `gpt-sol-latest` first.
- [x] Its fallback, and the lead on OpenRouter, is
  `~openai/gpt-sol-latest`: OpenRouter keeps its `-latest` aliases under
  `~`. The admin page said OpenRouter had no `openai/gpt-sol-latest`.
  A bare `gpt-…` name on OpenRouter gets `openai/`, and a model name may
  start with `~`.

### v2.6.315 — The model box searches the models

- [x] The new app wizard's Members step is **Agents**, on the admin page
  and in `hi app new`, as an app's settings already call it.
- [x] Each Model and Fallback box, in the wizard and an app's Agents,
  lists the models the role's agent can run as you type, nearest first:
  OpenRouter's (with price and context), the ChatGPT plan's (with each
  family's `-latest`), or Claude's (Claude Code's aliases, then
  Anthropic's list read with the Claude sign-in). Dots, dashes and
  spaces are the same, so `opus 5.5` finds `claude-opus-5-5`; a whole
  word ranks above the start of a longer one, so `sol` finds the Sol
  models before `solar`. The picked model's name, price and context
  show under the box (as in ocr_bench); one not on the list is marked.
- [x] Saving refuses a model not on its agent's list: Hermes on
  OpenRouter, Claude Code when its list can be read, and every role on
  ChatGPT, on the machine's sign-in too (before, only the app's own was
  checked, and Codex not at all). `hi app member` checks the same.
- [x] OpenRouter's list was read once per process, so the admin page
  never saw a new model, and a failed read stuck until a restart; the
  lists are now read again each hour, a failed read keeping the last.
- [x] The line under a model box changes only after a press ends: on
  blur it moved Next from under the pointer, and the click was lost.

### v2.6.316 — Update the agents from the admin page

- [x] The boxes mount the machine's Claude Code, Codex, and Hermes, and
  nothing updated them: Claude Code's own updater is off in boxes, and
  a server account seldom runs one by hand. `hi agent versions` shows
  each one's version and the newest (npm for Claude Code and Codex,
  Hermes' latest release on GitHub).
- [x] `hi agent update` runs each one's own updater (`claude update`,
  `codex update`, `hermes update --yes`) where it is behind, goes on past
  one that fails, then restarts the apps (`--restart`, with `--dev` the
  dev boxes) or asks. `hi agent restart [--dev]` restarts them later; a
  running box keeps the version it started with, and Hermes' code
  changes under a running lead, so the leads restart at once.
- [x] The admin page's Home lists the agents under the machine's health,
  each behind one with its newer version, and **Update agents**. When
  the update's job ends, the page asks to restart the apps, and the dev
  boxes too (ticked).

### v2.6.317 — The agents have a card of their own

- [x] On the admin page's Home, the agents are a card of their own under
  the machine's, not a row inside it: its head has **Update agents**, and
  each agent shows its version and the newer one, or "the newest". It
  shows before the machine's health is first measured, too.

### v2.6.318 — Hermes' update leaves the leads alone

- [x] `hermes update` stops every Hermes gateway it sees, and the apps'
  leads, run by the same user in rootless boxes, are among them: on
  prod1 it stopped all seven, and their services started them again.
  hi now runs it with `--no-gateway-restart`, and restarts the leads
  itself (`hi agent restart`).
- [x] Hermes' first `--version` after an update fetches its release tags,
  which took over 30 seconds, so hi gave up and called the update
  failed. hi now waits up to 3 minutes, and an update whose updater went
  well counts as done even when the version can't be read yet.
- [x] When Hermes changed, the restart question says the leads run its
  new code beside the old until they restart.

### v2.6.319 — The ops channel hears only what needs someone

Spec: [hi_slack_one_ops_channel.md](specs/approved/hi_slack_one_ops_channel.md)
(Quieter still).

- [x] The week's hosts production looked up that it hadn't in 30 days
  are a note in the admin page's Activity, not an ops line: one read as
  an alert, and nothing in it needed anyone. "1 hosts" is "1 host".
- [x] A host added to a box's allowlist is a note in Activity, not an
  incident: an owner allowed it.
- [x] The week's advisories for the app's packages, none urgent, are a
  note in Activity; the urgent ones are incidents, as before.
- [x] "hi removed a production box a stopped deploy left running" is a
  note in Activity: hi mended it.
- [x] hi's one-time asks to the lead about a new rule (long work,
  workers' handover) go in the app's own channel, where its owners are.
- [x] The server's daily, weekly, and monthly spend reports are off
  unless the policy turns them on, and an empty one isn't posted.
- [x] The tests write to an admin folder of their own, not this
  machine's Activity.

### v2.6.320 — Spend opens on the last 12 months

Spec: [hi_model_spend.md](specs/approved/hi_model_spend.md).

- [x] Picking another month in an app's Spend on the admin page showed
  the same month: the page doesn't draw a section again while its select
  has the focus, and after a pick it still had. A pick draws it now.
- [x] Spend opens on **Last 12 months**: the total, a bar for each month
  (empty ones too), and by who, by model, and the plans over the year.
  A month's bar, or the month in the list, opens it by day.

### v2.6.321 — A spend alert says whose calls, and waits for a second hour

Spec: [hi_watch.md](specs/approved/hi_watch.md).

- [x] An app's spend incident said only "$5.38 in the last hour, 58 times
  the week's hourly average": not whose calls, nor whether a plan paid.
  It now names the most costly source ("production, on OpenRouter,
  anthropic/claude-opus-5.5"), lists the hour's top three, and says calls
  on a Claude or ChatGPT plan aren't in it.
- [x] It opens only when two hours in a row are over $5 and three times
  the week's hourly average. A run someone started, such as 31 checks
  in 11 minutes, spends in one hour and ends on its own; a loop goes on.

### v2.6.322 — An app records the Slack channels it is given

Spec: [hi_slack_ingest.md](specs/approved/hi_slack_ingest.md), release 1.

- [x] An owner who is in a Slack channel adds it to the app in the dev
  page's new Slack view (pro mode), or with `hi app slack ingest <app>
  add <channel> --by <owner>`, after someone typed `/invite @hi` there.
  hi refuses an app's own channels and the server's ops channel.
- [x] @hi posts a friendly welcome there that says which app records
  it, and a goodbye when the app stops. It doesn't talk there; an
  @-mention gets "I only listen here", once an hour.
- [x] The server records each channel once, however many apps read it:
  its events as they come, a catch-up every 15 minutes and when it
  connects again, and as much history as the owner picked (none, 7, 30
  or 90 days, from a date, or all), at most 20 calls a minute, with a
  warning for a long one.
- [x] Every message and every file is kept for good, also after the
  app stops. An edit replaces the message; a message deleted in Slack
  is deleted, with its files.
- [x] The app reads its channels at `$HI_SLACK_URL` (channels,
  messages, files) in production and the preview; `hi dev slack` in the
  dev box.

### v2.6.323 — The app's memory takes in the Slack channels it records

Spec: [hi_slack_ingest.md](specs/approved/hi_slack_ingest.md), release 2.

- [x] Each app takes its ingestion channels into a Hindsight bank of its
  own beside the lead's, `<bank>-slack`: a thread is one document,
  stored again when it changes and deleted when it is deleted in Slack.
- [x] Files go in too: PDF, Office, HTML and text as they are; code as
  text; images, audio and video written out first by a model through
  the app's proxy (kept beside the file, so it is written once).
- [x] hi records each channel's canvases as HTML when they change, and
  the memory takes in their latest version.
- [x] The app searches it at `$HI_SLACK_URL/recall` and `/reflect`,
  only in the channels it records now; the lead with `hi app slack
  recall|ask`, the dev box with `hi dev slack recall|ask`.
- [x] The Slack view shows how far the memory is with each channel, and
  owners say what it keeps.

### v2.6.324 — What a channel's history costs, and who sees a private one

Spec: [hi_slack_ingest.md](specs/approved/hi_slack_ingest.md), release 3.

- [x] Adding a channel with history says first what it takes: the
  messages, conversations and files, how long reading takes under
  Slack's limit, and what the memory costs with the app's memory model.
  On the command line, `add` says it and adds with `--yes`.
- [x] A day's messages that nobody answered in a thread are one memory
  document: each document costs Hindsight's own prompt, about 3,300
  tokens.
- [x] A read for a person (`X-Hi-For` with their email, or `?for=`)
  leaves out the private channels they aren't in: the list, messages,
  files, recall and reflect. The lead and the dev box add `--for`.
- [x] The server's daily backup takes the Slack channels' log too, from
  its folder, and `hi server restore` puts it back.

### v2.6.325 — The Slack memory's default is about development

Spec: [hi_slack_ingest.md](specs/approved/hi_slack_ingest.md).

- [x] What the memory of an app's Slack channels keeps, unless its
  owners said otherwise: "Slack channels where people talk about
  development. Keep requirements, decisions, open questions, problems
  people report, ideas, and who asked for what for each product. Keep
  what shared files and canvases say."

### v2.6.326 — See when a Slack channel and its memory are done

Spec: [hi_slack_ingest.md](specs/approved/hi_slack_ingest.md), release 4.

- [x] Each channel in the Slack view says until when hi has read it
  from Slack, and whether its memory has all of it with nothing left
  for Hindsight to do, each with a dot that is green when done. The
  same in `$HI_SLACK_URL/channels`, `hi app slack ingest` and `hi dev
  slack`.
- [x] A channel just added is read from Slack at once, not within 15
  minutes.
- [x] A search can name one channel (`"channel"`), several, or labels,
  or none for all; the dev box's agents have a skill for it all,
  hi-dev-slack.
- [x] A canvas or another file saved without an extension is told by
  its first bytes and goes into memory; files skipped before for their
  kind are tried again.

### v2.6.327 — What the app's parts cost, and each Slack channel

Spec: [hi_model_spend.md](specs/approved/hi_model_spend.md),
[hi_slack_ingest.md](specs/approved/hi_slack_ingest.md), release 5.

- [x] The dev page has a Cost view in its right panel (`$`): the app's
  spend by month and day, by part in plain words (Lead, Memory, Slack
  files, Production, Stage, Dev box), by model, a plan's tokens, the
  budget, and each Slack channel's share of the memory. Read only;
  owners and developers.
- [x] Hindsight's model calls count as `memory`, not `lead`: they come
  through the lead's proxy from the memory box's address.
- [x] Each Slack channel in the Slack view says what it cost, about,
  this month and in all.
- [x] The memory's dot is green once everything is stored: Hindsight's
  summaries (consolidation) go on in the background, for hours on a
  long history, and no longer hold it amber.
- [x] The estimate before a history uses what the app's memory really
  cost per conversation or file once it has 30, and before that what
  #dev-ocr cost: its first estimate was more than ten times too low.

### v2.6.329 — Pick the models hi uses, and how much they think

(Tagged first as v2.6.328, whose release failed on a test; nothing was
published as v2.6.328.)

Spec: [hi_admin.md](specs/approved/hi_admin.md).

- [x] The admin page's Server → Models has **Models hi uses**: the
  memory (Hindsight) and the Slack files' model, each with its thinking,
  for every app on the machine, and each app's memory with Use the
  server's or a model of its own.
- [x] The memory's default is `google/gemini-4-hydrogen` at medium
  thinking on every machine (it was this machine's Hermes default, with
  the model's own thinking). Each app's memory starts again with a new
  model within a minute, not the app.
- [x] The model box on the admin page lists OpenRouter's models where no
  app is named, too.

### v2.6.330 — An incident says what kind of trouble it is

Spec: [hi_app_ops.md](specs/approved/hi_app_ops.md).

- [x] An incident's first line in the ops channel says what kind of
  trouble it is: "Incident i-9 · SECURITY / CVE ALERT", "DISK FULL",
  "PRODUCTION DOWN", "JOB FAILED · production's job import", not
  "alert". The watcher's come from its rule, hi's from what it saw, an
  alert from `hi app alert --type`, or from its words.

### v2.6.331 — Big uploads and new folders in Files

- [x] Files took one upload of up to 200 MB. A bigger one (a 460 MB zip)
  failed after it had been sent, with a short note that was easy to
  miss. Files now takes up to 2 GB in one upload. The page checks the
  size before it sends, says "x.zip is 2.2 GB. hi takes up to 2 GB in
  one upload.", and shows how far a big upload is, in percent.
- [x] A New folder button beside Upload makes an empty folder in the
  folder you are in (`api/files/folder`), then opens it, so the next
  upload goes into it. It takes one folder's name: no slashes, no
  `.git`, never over one that is there. Checked in headless Chromium.

### v2.6.332 — The lead finds big Slack files, and the dev box's files

- [x] A Slack file over 20 MB never reached the lead: Hermes skips it,
  and says so only in its own log. The lead then guessed that "Slack
  denied the download". The channel's log (`/team/channel/files`) now
  keeps files up to 2 GB, not 50 MB, and downloads the ones it skipped
  in the last 14 days. The lead is told that big files are there, under
  Slack's file ID, and to look before it says it can't open one.
- [x] The lead's box mounts the dev box's clone read-only at
  `/team/dev`: the owners' work not shipped yet, and files they put
  there for it, even ones git ignores. Before, the lead saw only
  `/team/repo`, dev as shipped.
- [x] Filing a task from a thread no longer reads a big shared file
  into memory to see that it is too big to attach.

### v2.6.333 — A file the channel's log fetched later gets its path

- [x] v2.6.332 downloaded the 480 MB zip it had skipped, but its line in
  the log kept no path: lines written before the log saved Slack's file
  ID have none, so the line wasn't found. It is now also found by the ID
  in its Slack link, and a file already on disk still gets its path.

### v2.6.334 — The admin page sits at the top of the Slack Home tab

- [x] The Admin page button came after the last app, where it looked
  like one of that app's buttons. It now sits first, under Your server.
- [x] Admins on the admin page's own list see it too, by Slack member ID
  or email, not only the server's Slack approvers.

### v2.6.335 — The dev page says who did what

- [x] Each change on the preview, in Publish, shows who added it, who
  started its work when someone else did, its number (t-11) and when.
  Add to Preview now records who pressed it; older changes show the
  person whose yes started them, else the one who started the work.
- [x] Who started a workspace is a pill with a dot in their colour, in
  Workspaces and beside the chat's title, as in the top bar's pills.

### v2.6.336 — Admins pick the models developers may use

- [x] The server's admins pick the Claude models apps' developers may
  use in the dev box (Server → Models): all but Fable unless they say
  otherwise. An app may have its own list (its Agents), to let one app
  use Fable (`hi app models <name> allow fable,opus`).
- [x] The chat's picker offers only those, the chat refuses another, and
  Claude Code's `/model` in the box offers only those too
  (`availableModels`).
- [x] Each new task's Claude Code starts on the coder's model and effort,
  as the admins set them on Agents, not on the last pick.
- [x] Vibe mode hides the Slack and Cost tabs again when they are off:
  they showed, but did nothing when pressed.
- [x] The admin page's Open menu opens the app's docs.

### v2.6.337 — The web templates pass their audit again

- [x] The web and webapp templates (and hi-app, built on webapp) lock
  ws 8.23.1, which happy-dom brings in for tests: 8.22.0 has a high
  advisory (GHSA-37g9-w4hg-h9qr), and `bun audit` in their `make check`
  failed on it from v2.6.331.
- [x] The helper's tests use happy-dom 21.0.4, past its own high
  advisory (GHSA-834v-8h66-3h79).

### v2.6.338 — A shorter welcome in a recorded channel

- [x] @hi's welcome in a channel an app records says in one line that it
  doesn't respond there, without the lurker paragraph.

### v2.6.339 — Admins pick the Codex models developers may use too

- [x] Beside Claude's, a list of the Codex model families apps'
  developers may use in the dev box (Server → Models, and each app's
  Agents): Sol, Terra and Luna, not Astra, unless the admins say
  otherwise (`hi app models <name> allow-codex sol,astra`).
- [x] The dev box's proxy refuses a call to a turned-off family before
  ChatGPT or the OpenRouter fallback sees it, and takes those models out
  of the list Codex's `/model` offers. Codex's own background models,
  of no family, go through.
- [x] A new Codex workspace starts on the Codex role's model and effort,
  and forgets the model `/model` kept in the box's config.toml.
- [x] The admin page says agy can't be held to a list: it calls Google
  directly, past the proxy.

### v2.6.340 — Running dev boxes hold Codex to the list too

- [x] A dev box's proxy made before v2.6.339 finds the Codex models the
  admins turned off in the app's keys: it only gets a new hi when it
  restarts, not the setting that names the file.

### v2.6.341 — The model lists are the chat's picker only

- [x] v2.6.339 and v2.6.340's Codex lists, held by the dev box's proxy,
  are gone: less that can break. The admins' list of Claude models holds
  the dev page chat's picker, which is what most developers use;
  `/model` in the Terminal isn't held to it, and hi takes the list it
  had put in Claude Code's settings in the box back out.
- [x] Each new task still starts on the coder's model and effort.

### v2.6.342 — The chat's picker for Codex and agy too, with efforts

- [x] The model and effort picker beside the dev page chat's message box
  works for Codex (`/model <model> --reasoning=<effort>`, the newest of
  the family Codex lists) and agy (`/model`, `/effort`) as for Claude
  Code, and says which agent it is for.
- [x] Admins show or hide each model family and each effort level, for
  each agent: for every app on Server → Models, or for one app on its
  Agents (`hi app models <name> show <agent> models|efforts <list>`).
  hi's default shows all but Claude's Fable and Codex's Astra.

### v2.6.343 — Create an app from Slack

Spec: [hi_app_from_slack.md](specs/approved/hi_app_from_slack.md), release 1.

- [x] **Create app** on `@hi`'s Home tab, under Your server, and `/hi app
  create` in any channel, open one form: the name, a web app or a server
  app with no web page, what it is for, a new channel or one `@hi` is
  in, the owners, and the lead's model. For the admin page's admins and
  the server's approvers; anyone else is told to ask their IT team.
- [x] What Slack allows while the form is open is checked there, under
  its field. hi answers the wizard's other steps as the admin page
  offers them (the server's shared keys or this machine's sign-ins, the
  server's NetBird key and the machine's domain, no heartbeat, no spend
  limit, no Git), and runs the admin page's Create job.
- [x] `@hi` says in the app's channel that it is being created, and when
  it is. Then the lead says hello in that thread. A failure is said
  there, or in a DM before there is a channel, and in the ops channel;
  the draft waits on the admin page.
- [x] `/hi app …` is the server's in every channel. A channel belongs to
  one app: the wizard's Channel step says whose it is. `app` is no
  longer a name for an app.

### v2.6.344 — An app's Cost leaves out plan calls

- [x] The dev page's Cost no longer has the "On a plan (tokens)" table,
  and its call count leaves those calls out. A Claude or ChatGPT plan
  pays for them, so they are not the app's cost. `hi app budget` and the
  admin page still show them.

### v2.6.345 — Two servers on one Slack app

- [x] Slack gives each event to one Socket Mode connection only. Two hi
  servers with the same Slack app each got about half the events: a
  reply in a thread without `@hi` is one event, so about half were lost
  on the server that has no app for the channel (an @-mention is two
  events and mostly got through). The server now reads Slack's hello
  and, when more than one program holds the app, logs it and warns in
  the ops channel once a day.
- [x] `hi server slack off` keeps the tokens and holds no connection;
  `hi server slack on` connects again. Both take effect when the server
  starts again. Off is refused while an app on the machine uses the
  server's Slack app.

### v2.6.346 — A stopped worker leaves the pill

- [x] The dev page chat's workers pill kept a background task the agent
  stopped with TaskStop: Claude Code sends no task notification for it,
  and the pill waited for one. A TaskStop result that says the task
  stopped, or that it was gone already, now ends that worker.

### v2.6.347 — The coder's work in a Slack window

Spec: [hi_slack_dev_window.md](specs/approved/hi_slack_dev_window.md).

- [x] `/hi dev here` in an app's channel (or `/hi <app> dev here`) opens
  a Slack window on the dev box's work, for the app's owners and
  developers: a picker for the work, the agent's state, the session's
  last steps (what people wrote, what the agent said, each tool call in
  a line with how it ended), its question with the options as buttons,
  and a box to write to the agent. The server redraws it every 2 seconds
  while it is open, less often with more windows open, and stops when it
  closes or after an hour.
- [x] Send keeps the window open: the message goes at once, or waits in
  the dev page's queue while the agent works.
- [x] The app's service answers the window on its host socket (`POST
  /devwatch`), reading only what is new in the session.

### v2.6.348 — The Slack dev window says when a message isn't sent

Spec: [hi_slack_dev_window.md](specs/approved/hi_slack_dev_window.md).

- [x] Send in the window stayed at "Sending…" when the dev box had no
  work open, or the app didn't answer. It now says "Not sent", and why.
- [x] A dev box with no work open says how to start some: ask `@hi` in
  the app's channel, or start work on the dev page.

### v2.6.349 — An app's lead gets Slack's events in order

- [x] The server handed each Slack event to the app's lead on its own,
  so a message's edit could come first: Slack edits a message to add a
  link's preview. Hermes then took the message for another one under
  the same ID and said "Hermes already received a different message".
  Each app's events now go to its lead in the order Slack sent them,
  and are still acked at once.

### v2.6.350 — The Vault page shows a path with no names left

- [x] A vault path whose names were all removed, such as an app's
  stage env after the last `--unset`, came to the page as `null`. The
  page stopped drawing and the Vault showed only "…". The path now
  comes as an empty list, the page shows "empty", and the page no
  longer stops on a missing list.
- [x] The page kept every connection it opened to the server's socket.
  After a day it held hundreds. Each call now closes its connection.

### v2.6.351 — Apps read web pages through Firecrawl

- [x] An app's boxes had no way to read a page that needs a browser,
  and agents set up Chromium by hand or asked for a scraping service of
  their own. Production, the preview, and the dev box now have
  `FIRECRAWL_API_URL`, hi's relay to Firecrawl with the app's key, which
  the box never sees. An admin gives it: `hi app key <app> firecrawl
  --from shared/<name> --country GB`.
- [x] The relay takes Firecrawl's scrape, map, and search. Before a
  credit is spent it checks the app's sites, the site's robots.txt, the
  month's credits (`hi app web <app>`), and one read of a site every
  10 seconds. It refuses clicks, kept sign-ins, and bypass proxies, adds
  the app's country, and logs each read without the page.
- [x] `hi dev allow` refuses Firecrawl's own sites, so an agent doesn't
  sign up around hi. The dev kit's `hi-dev-firecrawl` skill says how to
  read a page, a price, or a search. Spec:
  docs/specs/approved/hi_web_reader.md.

### v2.6.352 — `hi app firecrawl` shows an app's web reads

- [x] `hi app web <app>`, which v2.6.351 gave the key's country, the
  month's credits, and the failed reads, is the lead's own command, so
  on the machine it only said it was for the lead. It is now
  `hi app firecrawl <app>`, and `hi app help` lists it with
  `hi app key <app> firecrawl`.

### v2.6.353 — The dev page shows an app's web reads

- [x] Keys, Sites has **Web reads**: the app's Firecrawl key, the
  country it reads from (owners change it), the month's credits, each
  site it read, and the reads hi refused in the last 7 days, with why.
- [x] An owner can let the app read one site against its robots.txt:
  *Ignore robots.txt…* on a refused read, with a reason. Only robots.txt
  is skipped; the sites, pace, and budget stay. The site shows in red
  with *Follow robots.txt* to undo it, the ops channel hears of it, and
  the log marks each read. On the machine: `hi app firecrawl <app>
  --ignore-robots <site> --why "..."`, and `--obey-robots <site>`.

### v2.6.354 — The admin page's Firecrawl, and credit warnings

- [x] Nobody heard when the apps' Firecrawl credits ran low. An app's
  ops channel now hears at 80% of its month's credits (or the percent an
  admin sets) and when they run out. The server's ops channel hears
  when all apps together pass a monthly number, and when Firecrawl's own
  count of what is left on a key falls below one. Each comes once.
- [x] The admin page has **Firecrawl**, beside Backups: the key and
  what Firecrawl says is left, Replace the key, the warnings, a default
  country and monthly credits for apps, and each app with its country,
  credits, month so far, Turn on or off, and its robots.txt exceptions.
  On the machine: `hi server firecrawl`.
- [x] An app that asks Firecrawl's credit-usage hears its own month's
  credits from hi.

### v2.6.355 — `hi server firecrawl` reads well with warnings off

- [x] With the server's warnings off, `hi server firecrawl` said "all
  apps past off credits a month". It now says each warning's number, or
  off.

### v2.6.356 — Firecrawl Local reads first, at no credits

- [x] Every web read went to Firecrawl Cloud and cost a credit. A
  machine can now run Firecrawl Local in a web box of its own
  (`hi server firecrawl --local on --local-countries SE`, or the admin
  page's Firecrawl, Local). The apps' scrapes and maps try it first,
  with Chromium for pages that need JavaScript, and cost nothing.
- [x] A price from the web box comes from the page's own structured data,
  which hi reads into Firecrawl's product shape, with each size named.
- [x] A site that refuses the machine, a page without a price in its
  data, a read as a visitor from another country, and formats only the
  cloud makes go to Firecrawl Cloud as before. The log says where each
  read was made, and why a read went to the cloud.

### v2.6.357 — The web box's health check sends its token

- [x] `hi server firecrawl` and the admin page said the web box "answered
  401 Unauthorized" while it served reads: the health check didn't send
  the box's token, which every route of it wants. It does now.

### v2.6.358 — Start work from the Slack dev window

Spec: [hi_slack_dev_window.md](specs/approved/hi_slack_dev_window.md).

- [x] The window stayed at "Reading the dev box…" when a task's name
  was long: its line in the Work picker was over Slack's 75 characters,
  and Slack refused the whole window. Every text is now cut to Slack's
  length for it, and a window Slack refuses says why.
- [x] Work lists the pieces of work, as the dev page's Code tab does:
  herdr's home (`~`) and the project's clone are left out.
- [x] **＋ Start something new** in Work, and in a box with no work:
  what to do, the agent, and **Start** file a task and start it in a
  worktree of its own, as on the dev page. The window follows it.

### v2.6.359 — The Slack dev window shows the newest first

Spec: [hi_slack_dev_window.md](specs/approved/hi_slack_dev_window.md).

- [x] Slack scrolls a redrawn window to its top, so a new step sent you
  to the oldest. The question, the message box, then the steps, newest
  first.
- [x] A long message from the agent came cut, with Markdown left in it
  ("- **Doc..."). It comes whole now, in parts cut between lines, up to
  about 9,000 characters; lists show as • bullets.
- [x] An agent hi couldn't name was "** · idle"; it is "The agent".

### v2.6.360 — Unused code is gone

The first step of a clean-up of the code. Nothing a person sees changes.

- [x] Code that nothing ran is removed: what was left of the helper's
  old chat, of the old spend log, and of the server's watch of apps, and
  some 30 other unused names. About 360 lines less.
- [x] Helpers that only the tests use are in the tests now.
- [x] A server no longer answers the heartbeat of an app on hi from
  before v2.6.32, and no longer writes about an old `watch/` folder at
  its start. hi before v2.6.203 is not supported any more.
- [x] The admin page's **Make it for me** sends only what the server
  reads: the app's channel name and whether it is private.
- [x] Stray files are out of the repository: five screenshots and two
  Python cache files.

### v2.6.361 — Go and libraries updated for security fixes

- [x] hi is built with Go 1.27.4 (from 1.26.0), which fixes known
  problems in Go's HTTP, TLS, and certificate code. The Go libraries hi
  uses for networking, gRPC, and cryptography are at their newest.
- [x] A weekly check, and one at each change of the libraries, says
  when Go or a library hi calls has a known vulnerability.

### v2.6.362 — One way to ask if a list holds a value

A clean-up of the code. Nothing a person sees changes.

- [x] hi's own `containsString` is gone: its 79 uses are Go's
  `slices.Contains` now.

### v2.6.363 — hi update keeps the hi before it, and can go back

Spec: [hi_update.md](specs/approved/hi_update.md).

- [x] The downloaded hi runs once before it replaces the old one. One
  that does not run on the machine changes nothing.
- [x] It is on disk before the rename, so a power cut does not leave
  an empty hi.
- [x] hi keeps the hi it replaces, beside the binary.
  `hi update --back` puts it back, without the network, and offers the
  same restarts. A second `--back` undoes the first.
- [x] When a service does not come back after an update, hi names
  `hi update --back --restart`.

### v2.6.364 — Eight fixes for data safety

Found in the code review of 2026-12. Each has a test that failed before
the fix.

- [x] A file hi writes in one step is on disk before it takes the old
  one's place, so a power cut leaves the old file or the new one, never
  an empty one. The vault's key file and the server's key are written
  in one step too; 14 files that went through a fixed `.tmp` name use
  the same code now.
- [x] `hi app move`: when the other machine was asked to start the app
  and then does not answer, hi does not start the app here. It says
  what to look at on each machine. Before, the app could run on both.
- [x] `hi app propose` sends git's patch as it is. A change whose last
  line of context was empty did not apply.
- [x] The warning about a push to production is marked as told only
  after the post to the ops channel worked. A fetch from the dev page
  or `hi app branches --fetch` used it up before.
- [x] An app's memory box that is gone, after a crash or a failed
  start, starts again within a minute.
- [x] Stage's data: where a fork is a whole copy and the copy fails
  (no room on the disk), Stage keeps the fork it had and starts again
  on it. Before, it lost the fork's files, and a later copy of Stage to
  production could copy only a part.
- [x] Freeze: hi saves what the allowlists said before it empties the
  first one. A freeze that failed midway made the next try keep the
  empty lists, and unfreeze put those back. A box that does not pause
  is named in the ops channel.
- [x] The server's backup puts the sealed key of its snapshots in the
  bucket right after the backup, before the Slack log and the clean-up
  of old snapshots. When one of those kept failing, the bucket held
  snapshots that `hi server restore` could not open.

### v2.6.365 — Six more fixes for data safety

Found in the code review of 2026-12. Each has a test.

- [x] `hi server restore` that fails midway takes out what it put back
  (the server's folder, the vault, the admin page's settings, the Slack
  log), so it can run again. Before, the machine had half a server and
  refused the next restore.
- [x] `hi app rename` does the steps that can fail first: the
  snapshots' folder and the vault. When the vault refuses, nothing is
  renamed, and the app starts again if it was up. Before, its service
  and boxes were gone by then.
- [x] A release or a rollback moves production's branch first and its
  data second, and moves the branch back when the data step fails. So
  data is never put in place with no record of the snapshot before it.
- [x] Restore of production's data: when an earlier restore was cut
  off between its two steps, the data it had set aside goes back first.
  Before, the next restore removed it.
- [x] `hi app move`: the app's secrets leave the vault only for the
  last copy, when the app is stopped. A move given up before that
  leaves none on the other machine.
- [x] A move that goes back removes the secrets from the copy on the
  other machine. The copy stays for the next try.

### v2.6.366 — Four fixes for machines that bill

Found in the code review of 2026-12. Each has a test, but the message
of the third.

- [x] hi's list of rented machines (`instances.json`) and of served
  models (`serving.json`) change under a lock. Two hi commands at once
  could each write the list without the other's record, and a machine
  with no record has no watcher to stop it at its `--max`.
- [x] `hi compute up`: when the provider gives no answer to the
  create (a timeout, a dropped connection, a 5xx), hi keeps the record
  and its limit. The machine may be there, and the provider's list can
  be late. Before, hi dropped the record.
- [x] `hi serve` on a rented machine: a step that fails after the
  machine is there says that it still runs and bills, and how to stop
  it.
- [x] `hi serve` on this machine with `--max`: hi makes the timer
  before it starts the server. A server whose timer cannot be made
  does not start.

### v2.6.367 — hi q: commands that only looked read-only ask first

Spec: [hi_q.md](specs/approved/hi_q.md). Found in the code review of
2026-12; a table test holds each case.

- [x] A long option is read-only only when hi knows it, spelled in
  full. `sort --outp=f`, `sed --in-pl`, `man --pag=…` and
  `git ls-remote --upload-pack=…` passed as read-only before, and ran
  with no question.
- [x] `let`, `(( ))`, `printf -v`, and a `$(…)` kept as text in
  `test`, `[`, `[[ ]]` or `printf` are not read-only: bash runs it.
- [x] awk programs with `system` (also with a space before the
  bracket), `@name(…)` or `getline` are not read-only.
- [x] `git grep -O`, `nvidia-smi -f`, `ss -D`, `ss -K`,
  `ip netns exec`, `less -o` and `file -C` are not read-only.
- [x] `cat .en?` is refused as `cat .env` is: a pattern is checked as
  the files it matches.

### v2.6.368 — Six small security fixes

Found in the code review of 2026-12. Each has a test, but the clone.

- [x] `hi net expose stop --all` stops what a person started by hand.
  It leaves the addresses an app runs for its production, Stage and
  dev page, and names them. Before, it took an app's production down.
- [x] A new app, or a renamed one, can't take a name hi gives to a
  part of another app (`x-dev`, `x-memory`, `x-host`, `x-resolver`,
  `x-t-1`, …) or to a folder of its own (`web`). Starting app `x-dev`
  removed app `x`'s dev box. Apps that have such a name keep it.
- [x] The sign-in page sends a person on only to a path of the app.
  An address with a tab in it (`/%09/other.example`) went to another
  site in a browser.
- [x] `hi skill rm` takes a skill's name, not a path:
  `hi skill rm ../../x --force` removed a folder outside the skills
  folder.
- [x] `hi init --update` refuses a `.hi5/template.json` that names a
  file outside the repository. It deleted such a file as one the
  template had dropped.
- [x] `hi app new --clone` gives git the address after `--`, so one
  that starts with a dash is not read as an option.

### v2.6.369 — Seven fixes for the server, hi q and the dev page

Found in the code review of 2026-12. Each has a test, but the vault's.

- [x] The server reads its provider keys under its lock. They load
  again when the vault opens; a request at that moment could crash the
  server ("concurrent map writes").
- [x] A new request never takes the ID of another. IDs are short, for
  people to type; two the same wrote one request over the other.
- [x] A device passes on to ssh only a port and a few settings from
  its server. A server could name a program for ssh to run
  (`-o ProxyCommand=`).
- [x] A command `hi q` runs for the model stops with what it started
  when its time is up. `tail -f x | grep y` held `hi q` for ever.
- [x] Firecrawl Local answers a request with `"formats": null`. It
  crashed the request.
- [x] The dev page's upload and New folder don't write in `.git`, at
  any depth, as the editor doesn't.
- [x] What waits for the vault to open runs, also when the vault
  opens at the same moment.

### v2.6.370 — Six fixes for the dev page, levels and calls that wait

Found in the code review of 2026-12, and one on the dev machine.

- [x] A developer gets the list of chat sessions and New folder on
  the dev page. Both answered 403: the session menu was empty and New
  folder failed, without a word.
- [x] The task comment for a start with agy names agy. It read
  "…branch X, with."
- [x] A level goes to one person, kept as hi matches people. The dev
  page stored `Anna@X.com` as typed, an entry that matched no one.
- [x] `hi app ls` lists apps only. It showed a row for `web`, hi's
  own folder for Firecrawl Local, with "no app named web".
- [x] A call to Slack for a channel's tabs or a file ends after 30
  seconds. With no answer it held the one worker that records every
  channel.
- [x] The dev page's help answer ends after 3 minutes at the most.

### v2.6.371 — Five small fixes

Found in the code review of 2026-12.

- [x] An app with `on_settings_change: restart` starts its boxes again
  on a new shared value, or a team store's. Only the app's own values
  did it; a new shared value reached no box.
- [x] A record of a recorded Slack channel that hi can't read is a
  private channel's, not a public one's.
- [x] The box's Slack file is written in one step. The proxy, another
  process, could read half of it.
- [x] `hi init --update` finds hi's block only with its end after its
  begin. With the two the other way round, `--force` replaced the
  whole file.
- [x] The admin page's job log doesn't crash when the log can't be
  read.

### v2.6.372 — A save of an app's settings keeps another's change

Found in the code review of 2026-12.

- [x] Two changes to an app's settings at one time are both kept: a
  click on the dev page and a command, or two commands. Each wrote all
  of `app.json`, so the second took the first one's change away (a new
  developer, a heartbeat, a public address). Now a save puts only what
  it changed onto the file as it is. When both changed the same
  setting, the later one has it.
- [x] The writers wait for each other on `app.json.lock`, a new empty
  file in the app's folder. `app.json` itself is as before.

### v2.6.373 — The server's Slack settings keep another's change too

Found in the code review of 2026-12.

- [x] `slack.json` is saved as `app.json` is since v2.6.372: someone
  who links their account while an admin changes the approvers, or
  `hi server slack off` while the server saves, and both changes are
  kept. Each wrote the whole file before.
- [x] Two changes to different names in one map are both kept: two
  people's links, two boxes' memory limits in `app.json`.
- [x] A restore of an app's data leaves `app.json.lock` in place.

### v2.6.374 — Locks across processes, process numbers, budgets

Found in the code review of 2026-12.

- [x] The sites an app's dev box may reach (`access.json`): the app's
  service and `hi app dev <app> allow` wait for each other. The lock
  was for one process; an ask or a check could be lost.
- [x] An app's backup status (`status.json`): the app's service, a
  command and the server's backup queue wait for each other.
- [x] An app's pushed branches: the service's fetch and
  `hi app branches --fetch` wait for each other.
- [x] `hi net expose stop` and `hi compute stop` send a signal to a
  recorded process only when it is still hi's own. After a restart of
  the machine the number can be another program's, and hi stopped it.
  `hi net expose ls` drops such a record.
- [x] `hi dev deep-review` and `hi dev brainstorm` with `--budget`:
  the Claude runs that go at one time share what is left. Each got
  all of it, so three runs could spend the budget three times.

### v2.6.375 — Four fixes: runs that look alive, asks to join, jobs

Found in the code review of 2026-12.

- [x] A deep review, a brainstorm or a best-of whose process number is
  another program's now, after a restart of the machine, reads as
  ended. It looked alive: it could not be removed or started again.
- [x] At most 100 asks to join a server wait for an admin. Anyone who
  reaches the server can ask, with a key of their own; each ask was
  kept, with a Slack message and a write of the state.
- [x] A request larger than the server takes says so. It read as "bad
  signature".
- [x] An app's `run/jobs.json`: the app's service and a restore, a
  command, wait for each other.

### v2.6.376 — Three fixes for what a box can make hi do

Found in the code review of 2026-12. A box that ran text hi doesn't
trust (a review's, a brainstorm's) writes its own home folder.

- [x] A Codex sign-in refreshed in a box comes back to this machine
  only as a newer sign-in of the same account, not dated ahead. A
  file with another account's tokens and a time far ahead became the
  machine's sign-in, and no later one won over it.
- [x] hi reads an agent's result files (`result.json`, `last.txt`,
  `check.json`, the logs, `agent.json`) as it reads any file of a
  box: in the box's home, a regular file. A link there to a file of
  this machine's was read, and shown as the result.
- [x] The Slack proxy of a lead's box takes a Web API method's name
  and nothing else for one (`chat.x/../conversations.list` passed as
  a `chat.` method), and refuses a channel, file or message given
  twice with different values.

### v2.6.377 — Help and the command reference say what the code takes

Found in the docs review of 2026-12; each row checked against the code.

- [x] `hi help`: `hi heartbeat <url> --every`, `hi compute proxy`,
  `hi compute live --once`, `hi server firecrawl --local` and
  `--local-countries`, `hi app channel --ids` and `--new`.
- [x] The command reference: `hi server init --setup-key-file` and
  `--management-url`, `hi app channel` (the name is left out in the
  lead's box; `--new`, `--ids`), `hi heartbeat --every`,
  `hi app adopt --no-survey`, `hi compute live --once --width`.

### v2.6.378 — One list of the machine's apps

The first shared helper of the clean-up of 2026-12.

- [x] hi asks one function which names in the apps' folder are apps.
  Nine places walked the folder themselves, each with its own check.
- [x] hi's own folder there, `web` (Firecrawl Local), is no app for
  any of them: the admin page, the sign-in checks, the apps' domain,
  `hi update`'s restarts. v2.6.370 said so for `hi app ls` only.

### v2.6.379 — An old weekly number says it is old

Two apps on one Claude account showed 88% and 72% of the weekly limit
left on the admin page, both "seen" minutes ago.

- [x] A Claude token of the app's own can't read its usage. hi learns
  the number only from an answer to the app's agents, and showed it as
  new for days. The page now says when: "88% of the weekly limit left,
  measured 2 d ago".
- [x] A sign-in about to end reads as the date first: "the sign-in
  expires Thu 17 Dec 2026 (72% of the weekly limit left)". It read as
  a warning about the limit.

### v2.6.380 — `hi q` knows each command's short options

- [x] A short option is read-only only when hi knows it for that
  command, as long options are from v2.6.367. Before, hi had a list of
  the letters that write, and what it missed ran with no question:
  `lsof -D b`, `tldr -u`, `nvidia-smi -r`, `rocm-smi -r`,
  `amd-smi set`.
- [x] Each read-only command is in one of two lists: any short option
  only reads, or these do. A test fails when a new command is in
  neither.
- [x] `date -Iseconds` runs with no question. hi read the `s` in it
  as `date -s`.

### v2.6.381 — One reader of NetBird's status

- [x] Ten places ran `netbird status --json` and each parsed the
  answer its own way. Two functions run it now (this machine's, a
  peer's in a box), and one parses it.
- [x] The network's domain no longer keeps a last dot when NetBird
  gives the machine's name with one.

### v2.6.382 — Cut text keeps its characters whole

- [x] Eight places cut a text at a byte. A purpose, a path or a
  provider's error with å, ö or an emoji at the cut came out with
  half a character, which Slack and JSON don't take: the app's Slack
  manifest description, an exposure's path, a cloud provider's error,
  a NetBird refusal, a long line on the Slack home page.
- [x] One function cuts by characters now. Three copies of it are
  gone.

### v2.6.383 — Releases have a changelog of their own

- [x] `docs/roadmap.md` holds plans only. The 682 release entries
  moved to `docs/changelog.md`, in version order. 155 of them stood
  under "Deferred", and some older ones were out of order.
- [x] v2.7.0 (sign-in with the organisation's provider) is on main
  but was never tagged. It is in the roadmap as "Built, not tagged",
  not among the releases.
- [x] Open items in the roadmap name today's commands (`hi app`,
  `hi server`).
- [x] The release workflow builds a tag only when the changelog's last
  entry is that version. A test checks the order.
- [x] A test changed two timings while a connection of an earlier
  step still read them (`TestPresence`). The connection reads them
  once now.

### v2.6.384 — One table of hi's commands

- [x] hi's top-level commands are in one table. hi runs a command
  from it, and a test holds `hi help` and the guide's command reference
  to it: a command people type is in both, and neither names one that
  isn't there.
- [x] The test found two commands missing from `hi help`: `hi dev`
  and `hi shell-init`. They are there now.

### v2.6.385 — A freeze stops the dev box too, and old requests go

- [x] `hi app freeze` cuts the dev box off from the internet as well.
  Before, the developer's agent could still reach the sites allowed for
  it. A site allowed or taken away during the freeze counts from the
  unfreeze.
- [x] The server forgets a request 90 days after it ended. Nothing
  deleted them, and its state file is written whole on each change.
- [x] It keeps a request that waits, one a running machine or a served
  model belongs to, and each one that started a machine: the spend of
  past months is counted from those. The audit log is not touched.

### v2.6.386 — One table of hi app's commands

- [x] `hi app`'s 60 commands are in one table, as hi's own are from
  v2.6.384. A test holds `hi app help` and the command reference to it.
- [x] The test found `hi app job` in neither: the command an app's
  code runs to say how far a long job is. It is in both now.

### v2.6.387 — A Slack call that hangs ends, and unknown keys are capped

- [x] Each call hi makes to Slack ends within 30 seconds. The Slack
  library's own client waits for ever, and one call with no answer
  held the server's queue of approvals and warnings, or the reader of
  every app's Slack events. hi makes its Slack clients in one place
  now; a test fails when another place makes one.
- [x] A file's download or upload has 10 minutes.
- [x] The server remembers at most 5,000 recent requests signed by
  keys it doesn't know. Anyone who reaches its listener can sign with a
  key they just made, and each one stayed in memory for 20 minutes.
  A device the server knows is not held up.
- [x] Two devices that pick the same nonce no longer read as a replay.

### v2.6.388 — Tables for hi server and hi compute

- [x] `hi server`'s 38 commands and `hi compute`'s 19 are in tables,
  as `hi app`'s are, and one test holds each group's help and the
  command reference to its table. `hi server` had two lists, one after
  the other.
- [x] The test found `hi server net` missing from the command
  reference. It is there now, with `join` and `forget-old`.

### v2.6.389 — A lost watcher comes back, and the log of web reads is by month

- [x] A machine started with `--max` is stopped by a watcher on your
  device. A restart of the device ended the watcher, and only
  `hi compute ls` stopped an overdue machine after that. Each
  `hi compute` command now starts a missing watcher again.
- [x] Still true: when no `hi compute` command is typed after a
  restart, only the provider's own limit and the watchdog on the
  machine stop it.
- [x] An app's log of web reads (`run/web.jsonl`) is set aside when a
  month ends, as `web-2026-11.jsonl`, and 12 months stay. It grew for
  ever, and each read through the relay reads it whole.

### v2.6.390 — Spend that was missed or counted twice, and five checks made firm

- [x] The helper's answers ("Ask how") called OpenRouter around the
  app's own way to it. Those calls were not in the app's spend, and the
  budget did not stop them. They go the same way as a box's calls now.
- [x] `hi compute extend` on a server took any length of time. It now
  keeps to the provider's limit, and to 30 days at most in one ask.
- [x] A machine a device started before it joined a server could not
  be stopped by hand: hi asked the server, which does not know it. hi
  now uses the device's own sign-in for it.
- [x] An app's month of spend could count a call twice when hi stopped
  between two writes, and a budget then stopped the app early. The two
  writes are now one (`run/models/read.next.json` for a moment).
- [x] `run/models/read.json` no longer grows by each box that is gone.
- [x] `GET $HI_SLACK_URL/messages` goes no further back than the app's
  owners asked for. Another app's longer history of the same channel
  was readable.
- [x] The dev page's Slack view checks for an owner in its own code too.
- [x] The helper checks that it is on, and the size, before it reads a
  feedback with pictures. It reads 4 at one time.
- [x] `hi box` refuses `--data` with `--network open` without bundles
  too. The check was only made with a bundle.
- [x] `hi init --github` inside another git repository is refused. It
  added that repository's whole tree to the first commit.

### v2.6.391 — Slack edits in their order, and waits that end

- [x] A recorded Slack channel's events are applied in the order they
  came. An edit a moment after its message could be replaced by the
  older text, and a fast delete could leave its message in the log.
- [x] When one of an app's sockets stops serving, the app starts again.
  It ran on half-working until its lead ended.
- [x] A queued chat message on the dev page is not sent to other work.
  The dev box numbers its workspaces again when it restarts.
- [x] The queue of a workspace that is gone is dropped. hi asked the
  dev box about it every 2 seconds for ever.
- [x] A command in the dev box that does not answer ends after
  2 minutes. It held the dev page's list of workspaces for everyone.
- [x] An app's MCP server has 30 seconds to answer the first call.
- [x] Requests to an app with sign-in no longer wait while hi asks Slack
  who is in the channel.
- [x] A sign-in "at its limit" with no end time is taken to be over
  after 6 hours. It stayed limited for good.

### v2.6.392 — Slack that waits its turn, and logs with an end

- [x] A call to Slack that came too fast is sent again after the short
  wait Slack names, twice at most. Only the reading of history waited;
  a post or a catch-up failed.
- [x] A recorded channel is not said to be level with Slack when a
  catch-up read only the newest 20 pages.
- [x] Two apps that name one channel: the channel goes to one, and the
  other keeps its own channels. It lost them all, and its socket.
- [x] The audit log is a year's file. The old year's is kept beside it
  as `audit-2026.jsonl`. `hi server audit --since` reads across years.
- [x] An app's log of sign-ins (`sso.log`) starts again past 5 MB. The
  one before is kept as `sso.log.1`.
- [x] `hi app machines add` starts the key on a line of its own when
  the key file's last line has no end.
- [x] An alert's title is its first line. A long alert's title was its
  last lines.

### v2.6.393 — More waits that end, and a reused machine serves the new model

- [x] `hi compute serve --name <machine>` on a machine that already
  serves a model stops that model first. It said "ready" and went on
  serving the old one.
- [x] A model download that sends nothing for 2 minutes is tried again
  from where the file ends. It waited for ever.
- [x] A download the Hub refuses to resume starts the file again. It
  asked for the same part until the tries ran out.
- [x] Two downloads of one file wait for each other.
- [x] `gh`, `glab`, a fetch and a push for an app end after 5 minutes.
  They run with the app's lock held.
- [x] `hi app` and `hi dev` commands in a box wait 45 minutes at most
  for the app's service.
- [x] hi's servers close a connection that asks for nothing for
  2 minutes.
- [x] An admin page's file of links and sessions that can't be read is
  copied to `.broken` before the next save writes over it.
- [x] A snapshot status that can't be written is said in the log.

### v2.6.394 — Keys off the command line, and four checks made firm

- [x] A link's key, a password and a PIN of `hi net expose --detach`
  were on the command line of its background half, where every user
  of the machine can read them. They are in a file of your own now.
- [x] New: `hi net expose --link --key-file <file>`. An app's Preview
  and dev page use it.
- [x] Still on a command line: the password or PIN that hi gives to
  `netbird expose`, which is NetBird's own command.
- [x] A visitor who sent hi's own check header was not in the log of
  an address's requests. The header needs a value only your machine
  knows now.
- [x] A machine that sends apps here cannot have one put in a hidden
  folder of your account, such as `~/.config/...`.
- [x] `hi q` asks for a typed `yes` for `cd / && rm -rf home`,
  `rm -rf */` and `find . -delete`. They got a plain Enter.

### v2.6.395 — A link on the VPN works, and the dev page asks the box less

- [x] `hi net expose --vpn --link`: the link let nobody in. Its key
  becomes a cookie, and the cookie was marked for https only, on an
  http address.
- [x] The dev page's tabs share one list of workspaces for 4 seconds.
  Each tab ran three commands in the dev box every 5 seconds, one of
  them a fetch from GitHub.
- [x] The dev page's log of requests starts at a whole line when the
  log has more than it shows.
- [x] A model request too large for hi's proxy to change goes on as it
  came. Its end was cut off (past 64 MB).
- [x] The live view shows a command on an instance for a day after the
  last one opened there, and forgets instances that are gone.
- [x] The live view reads the month's AI usage only when it changed,
  not each second.
- [x] A bundle's variable with a line break in its name or value is
  refused. It became a line of the box's Dockerfile.

### v2.6.396 — One way to write a file, find a folder and make a key

- [x] No change in what hi does. Less code that says the same thing.
- [x] One function writes a JSON file (66 places), and nine more
  files are now written whole or not at all.
- [x] One function takes a lock on a file (9 places).
- [x] One place reads the XDG folders (15 places). A test refuses a
  new one.
- [x] One file makes random keys, IDs and UUIDs (22 places).

### v2.6.397 — Specs that say `hi app`, and links a test checks

- [x] No change in what hi does.
- [x] The specs say `hi app` where they said `hi team` (523 places in
  37 specs). The name changed in v2.6.67.
- [x] Three specs of things that are built moved from ideas to
  approved, each with what was built and when: agent bundles, the web
  reader, the server's backups.
- [x] The Slack one-app spec says release 3 is not built. The helper
  spec says which of its sections describe the chat that left in
  v2.4.2.
- [x] The data-fork spec says a file production writes in place, that
  is not a database, changes in the preview too.
- [x] `llms.txt` names the page "Work from your own machine". A test
  holds it to the guide's pages, and another checks each link between
  the repository's pages.
- [x] One function opens a socket and one calls it (15 places), and one
  makes the client for the server a device joined (6 places).

### v2.6.398 — Six large files, each split along its sections

- [x] No change in what hi does. The code moved, nothing else.
- [x] `app.go` was 3,308 lines and is 439: the command and its help.
  Settings, `hi app new`, the folder, the Slack checks, and up / down /
  rm / ls each have a file.
- [x] The server (`org_server.go`, 2,890 lines) is state and running.
  Signing, the devices' API, leases, the admin API and the commands
  each have a file.
- [x] `slack.go`, `compute.go`, `agent_review.go` and
  `app_snapshots.go` are split the same way.
- [x] Each move was checked: no line lost.

### v2.6.399 — The code says app where it said team

- [x] No change in what hi does, and no file on disk changes.
- [x] `hi team` became `hi app` in v2.6.67. The code's own names
  followed now: 492 names in 3,250 places (`loadTeam` is `loadApp`).
- [x] Kept on purpose: the field `team` in hi's files and answers, the
  paths `/team/run` and `/team/web`, `HI_TEAM`, and the plumbing
  commands `hi team __…`.

### v2.6.400 — A Slack connection set while it is read, and units with spaces

- [x] The server sets its Slack connection while requests read it (the
  vault opens late, or Slack is set up from the admin page). The
  connection is now whole before anything reads it.
- [x] `hi app up` wrote the watcher's record again each time, over what
  the app's service had just saved. It writes only when it renames an
  old box name.
- [x] A `PATH` or an apps folder with a space, a quote or a percent
  sign is quoted in the units hi writes (app, admin page, snapshots,
  backups). systemd read the part after a space as another variable.
- [x] Five more large files are split along their sections, with no
  line lost: `agent_best_of.go`, `serve_local.go`, `net_expose.go`,
  `agent_brainstorm.go`, `box.go`.

### v2.6.401 — The lead's texts in a file of their own

- [x] No change in what hi does. The code moved, nothing else.
- [x] What the lead is told (its SOUL.md, its skill, its notes) is in
  `app_lead_text.go`. It was 600 lines in the middle of the code that
  starts the app's service.
- [x] `app_move.go`, `admin.go` and `vault.go` are split along their
  sections, with no line lost.
- [x] A test of the spend reports failed when it ran in the six
  minutes after midnight. Its run now stays within the day.

### v2.6.402 — The admin page's script in 14 parts

- [x] No change in what the page does: it gets the same script, byte
  for byte.
- [x] The script was one file of 5,641 lines. It is 14 files in
  `helper/admin/js/`, one per part of the page, joined in the order of
  their names. A test holds them to that.

### v2.6.403 — A key the caller can't take out again

- [x] The proxies that put a key into a box's model calls (Claude,
  ChatGPT, OpenRouter, Gemini, an app's models) put it in last. A caller
  that named the key's header in `Connection` had it taken out again,
  and the call failed.
- [x] The model services are no longer told the box's address
  (`X-Forwarded-For`).
- [x] The five proxies are one function, on Go's `Rewrite`. The check
  for deprecated calls is on again, and finds none.

### v2.6.404 — Two more files of a box read without following its links

- [x] The dev page reads a session's model and effort from a file in
  the dev box's home. It opened the file plainly, so a link the box
  put there was followed to a file of the machine's. It opens it under
  the box's home now, as every other reader does.
- [x] `hi agent best-of` counts the lines of new files in a box's work
  folder. It no longer follows a link there.
- [x] `hi skill add` and the bundles copy a skill's files with one
  function.

### v2.6.405 — The dev page's and the admin page's routes, in groups

- [x] No change in what the pages do. The code moved, nothing else.
- [x] The dev page's routes were one function of 980 lines. They are
  five groups (state, tasks, starting work, ship and release, and what
  took an owner's yes), and the function that holds the gate in front
  of them is 158 lines.
- [x] The admin page's routes for the machine and for an app's spend
  are groups too, as its other parts already were.

### v2.6.406 — A frozen app's box takes no new host

- [x] `hi box allow <box> <domain>` is refused for a box of a frozen
  app. It added the host, and the box was out again until the app's
  service next started.
- [x] git on the machine reads the dev box's clone with the two
  settings that can run a command turned off. The box writes that
  clone's settings.
- [x] One function reads a JSON file (67 places) and one reads a
  request's JSON body up to a limit (61 places). No change in what
  they do.

### v2.6.407 — Five loose ends

- [x] `hi q` checks a command as bash and runs it in your shell. In
  fish, nu, csh, and in zsh for a pattern in brackets, the two read it
  differently. There a command is never "read-only", so `--yes` waits
  for Enter.
- [x] A whole-app restore that was cut off in its swap (a power cut)
  left the app's files set aside. The next restore removed them. Now it
  puts them back first.
- [x] The dev page's queue and Steer could give the agent the same
  message twice. Steer and Remove now leave the message hi is sending.
- [x] A slash command or a form that waits on Slack no longer holds
  back every app's events.
- [x] The server's AI usage log goes aside when its month is over
  (`ai_usage-2026-11.jsonl`), 12 months kept. The live view read the
  whole file.

### v2.6.408 — The dev page asks less of the machine

- [x] Each look of the dev page counted every file of the preview's
  data. It stops at the first file now.
- [x] The chat looked for a folder's newest session every second and
  a half, from every tab. One look is kept for five seconds.
- [x] One function answers a page's request with JSON, one with an
  error (15 copies), and one starts a user service (4 copies). No
  change in what they do.

### v2.6.409 — Old paths go

hi works with what hi v2.6.203 and later left on a machine. What only
an older hi left is no longer read:

- [x] A lead's SOUL.md from before hi 2.4, and one that says `hi team`.
- [x] The production and preview peers of hi 2.5.0, the dev page's
  https name file of hi 2.5.46, and code-server's files in a dev box.
- [x] `hi app key <name> --from-server`.
- [x] A Hermes that runs from its venv (before September 2026). Install
  it again with `hi install hermes`.
- [x] An app's `run/spend.log`, and the `vibe_developers` list in
  `app.json`. "vibe" still makes a developer.

### v2.6.410 — The server's old names go

hi no longer moves a server that a hi from before 2.6.203 set up.
Update such a machine to hi 2.6.408 first.

- [x] `hi update` no longer moves a system service to a user service,
  or renames `hi-org.service`.
- [x] `HI_SERVER_DIR`, the state folder `~/.local/state/hi/server` and
  a device's `server.json` are no longer read. `HI_ORG_DIR`, `org` and
  `org.json` are.
- [x] `hi team __…` and `hi admin serve`, which old units and boxes
  ran, are gone. `hi admin` still says where its commands went.
- [x] The admin page says "none" for a server that is not a user
  service of its account.

### v2.6.411 — The move from team to app goes

- [x] hi no longer moves an app from the names it had before hi
  2.6.67: `hi-team-<name>` services, `~/.local/share/hi/teams`,
  `team-snapshots`, `team.json`, the folder `team-<name>`, and its
  boxes and addresses. Update such a machine to hi 2.6.408 first, and
  run `hi app up <name>` there.
- [x] The watcher's record of a box under its old name still goes to
  the new name at `hi app up`.

### v2.6.413 — A lock a restart left behind

v2.6.412 was tagged and not published: one test gave `echo` 100 ms,
which a busy build machine didn't make.

- [x] A restart that stopped an app while restic removed old snapshots
  left the repository locked. After that, every snapshot, list and
  restore of the app failed, until someone ran `restic unlock` by hand.
  hi now clears the lock of a restic that died, and runs the command
  once more. A lock of a restic that still runs stays.

### v2.6.414 — A heartbeat argument that did nothing

- [x] `hi app down` called the app's heartbeat with "down", which sent
  nothing. The call and the argument are gone. No change in what hi
  does.

### v2.6.415 — Shared pieces for flags, prompts and git

- [x] One function says an argument is `--name` or `--name=value` (28
  places), one reads a flag's value, one reads a yes to a `[y/N]`
  question (10 places), and one builds a git command in a folder (13
  places). No change in what any command does.

### v2.6.416 — A new app is always on the server's Slack app

- [x] `hi app new` and the admin page's New app make every app on the
  server's Slack app, `@hi`. The steps Lead and Slack app are gone:
  seven steps, not ten. Set up the server's Slack app first.
- [x] `hi app new --from` no longer reads `HI_APP_SLACK_BOT_TOKEN` and
  `HI_APP_SLACK_APP_TOKEN`.
- [x] An app that has a Slack app of its own keeps working. Move it
  with `hi app slack shared <name>`; that code goes in a later release.
- [x] The admin page checks an app's name, a peer's name and the page's
  name as you type again. The browser dropped those three checks
  because of a `-` in the pattern. The machine still checked them.
- [x] The help and the guide no longer list `--ops` and `--make-ops`
  for `hi app slack shared`.

### v2.6.417 — An app with its own Slack app no longer starts

- [x] `hi app up` and an app's service refuse an app that has a Slack
  app of its own, and say how to move it: `hi app slack shared <name>`.
  Move such apps before you update.
- [x] `hi app ops <name>` says where the app's operations go: the
  server's ops channel. `hi app ops <name> feed` moves an older app
  there. An app can no longer pick another ops channel, or none.
- [x] The app's Slack command is always `/hi <name>`.
- [x] The lead's skill no longer has a part on DMs to an app's own bot.

### v2.6.418 — The code for an app's own Slack app goes

- [x] `hi app key <name> slack` and `hi app manifest <name>` are gone:
  an app has no Slack app, tokens or manifest of its own. A new app's
  folder gets no `slack-manifest.json`.
- [x] The admin page's Slack section for an app no longer has Tokens,
  Slack app manifest, or an ops channel to type. An app that still has
  its own Slack app has one button there: Use the server's Slack app.
- [x] `hi app rename` no longer says to paste a manifest in Slack.
- [x] The lead never takes DMs, and the links' DM says to write to
  `@hi` in the app's channel.
- [x] `hi app slack shared <name>` stays, to move an older app.
- [x] The guide says `/hi <app>` everywhere, not `/hi-<app>`.

### v2.6.419 — Publish is quiet in Slack; Merge waits for the agent

- [x] The dev page's Publish dialog has a box, Notify in Slack. It is
  not checked at the start. Check it to post the new version in the
  app's channel. Without it, hi posts nothing. `hi app release` and
  Roll back still post.
- [x] Merge into preview leaves out work whose agent is still working
  or waits for an answer. That work says so, and its Add to Preview
  is a plain button: press it only if what is committed is a change
  of its own.
- [x] Work added to the preview more than once shows as one change,
  with all its ids. The publish notes name it once.

### v2.6.420 — Developer cost: the time people spend on an app

- [x] The dev page has a new view on the right, Developer cost (a
  person with a dollar). At the top: the cost in all, and in the last
  12 months. Then the cost by month, and by day for a month. Then the
  hours of each person: an owner sees everyone, a developer sees their
  own.
- [x] hi counts the time a person uses an app's dev page: the page is
  open and shown, with a key, a click or a scroll in the last 3
  minutes. hi keeps each stretch, from now on.
- [x] The rules that make hours of the stretches, with fair defaults:
  a pause of up to 30 min still counts; a session counts at least
  30 min, rounded up to 15 min; a visit under 1 min does not count;
  a person counts at most 8 h a day. Time on two apps at the same time
  counts once: each app gets half.
- [x] The admin page has Server → Developer cost: the hourly cost
  (50 USD by default), the currency (pick one or type a code), and the
  rules, with examples that change as you type. A change applies to
  all the history. The same on the machine: `hi server devcost`.

### v2.6.421 — Usage: how much people use an app, and which parts

- [x] The dev page has a new view on the right, Usage (a pulse line).
  At the top: the time of use in the last 30 days and in the last 12
  months, with people and visits. Then the time by day, or by month.
  Production or the preview.
- [x] What people use: each part of the app, a page or a call, with
  how many people used it, the requests, failures, and when it was last
  used. Not used in 30 days: the parts used before but not lately,
  which may be parts no one needs.
- [x] hi's relay in front of the app counts it, so the app needs no
  code. A visit goes on while a person clicks, types or opens pages,
  with a pause of up to 10 min, and counts at least 1 min. Requests
  a page makes by itself on a timer are not a person, so a tab left
  open does not count. Files are not parts, and a program's requests
  count apart from the people, with no time.
- [x] A number or a key in an address is `:id`, and 30 or more names
  in one place are `:name`, so `/orders/12` and `/orders/13` are one
  part.
- [x] People are a salted code: by email when the app's sign-in is on,
  else by a cookie of hi's (`hi_seen`) that the app never sees.
- [x] `hi app usage <name>` prints the same; `hi net expose --usage
  <folder>` counts any exposure. Each app's relays restart once, to
  count.

### v2.6.422 — Podman's inotify limit; the move checks GitLab's sign-in

- [x] `hi install podman` raises the inotify limit to 1024. At
  Ubuntu's 128, a machine with a dozen apps runs out, and Podman logs
  "Failed to create inotify fd" every half minute. Below 1024, Podman
  counts as not installed, so the admin page offers to install it again.
- [x] `hi app move --check` checks the right sign-in for where the app
  pushes. An app on GitLab needs glab signed in to that GitLab on the
  other machine. Before, it checked gh for every app, so a GitLab app
  moved to a machine without glab, and its pushes failed there.

### v2.6.423 — The move checks for a vault

- [x] `hi app move --check` stops when the app uses shared keys from
  the vault (an OpenRouter or Claude sign-in for all apps) and the other
  machine has no vault. Before, the move went ahead, stopped the app,
  and failed at the end, when it put the keys in. It says what to do:
  move the server there first (`hi server restore --no-apps`), or make
  a vault there (`hi server vault init`).

### v2.6.424 — A job's output shows each line once

- [x] On the admin page, a job's output could show every line twice,
  such as Back up all's. The job ran once: the page asked for the same
  part of its output twice, when the jobs list refreshed while the job
  was open. Now an answer that doesn't follow on from what is shown is
  left out.

### v2.6.425 — The vault goes on the TPM from the start; no goodbye for an app on its way

- [x] `hi install` has TPM support (`hi install tpm`): the TPM's library,
  libtss2. Without it systemd can't seal to the TPM, and the server's
  vault opens with a key file, which a copied disk opens too. It is
  checked by default on a machine with a TPM, so a new server's vault is
  sealed to the machine from the start. Installed on a machine whose
  vault has a key file, it moves the vault to the TPM at once. `hi
  uninstall tpm` refuses: the vault needs the library.
- [x] After `hi server restore --no-apps`, the server said goodbye in
  the channels the apps recorded, and welcomed each app again when it
  moved in. Now @hi says goodbye only when an app stops recording a
  channel, or `hi app rm` removes it. An app that is only away keeps its
  place quietly.
- [x] `hi app move --check` no longer says the other machine has no
  domain when its domain is set with `hi net domain`.
- [x] `hi server restore --from` with the server's own folder
  (`…/<server>/server`) says to give the folder above.

### v2.6.426 — The dev page says when hi can't read GitHub or GitLab

- [x] When hi's look at the app's GitHub or GitLab project failed, the
  dev page said so only next to a pushed branch. With no branch listed,
  it said nothing, so a branch pushed there seemed lost: hi couldn't
  read the project (its sign-in had no access), and nobody saw why. Now
  "Not on the preview yet" shows the failure whenever the last check
  failed, and says to ask the IT team to check the machine's sign-in.

### v2.6.427 — Update the web box from the admin page

- [x] The web box's Firecrawl Local stayed at the version hi first built
  (0.1.1): nothing updated it. Now the admin page's Firecrawl > Local
  shows the version and the newest on crates.io, as the agents' card
  does, and has "Update to X" when a newer one is out. On the machine:
  `hi server firecrawl --local update`. The update builds the newest
  Firecrawl Local with Chromium's newest version (about ten minutes).
  Until the new box starts, the apps read through the old one.
- [x] Tests: one read a program's arguments in the moment just after it
  started, when Linux shows none, and failed now and then. One failed
  under `make check`, where its own make ran as a sub-make. The data
  wrapper's tests left a `/tmp/hi-run-*` folder each run.

### v2.6.428 — hi server firecrawl says when a newer Firecrawl Local is out

- [x] `hi server firecrawl` ended before it learned the newest Firecrawl
  Local, so it never said one was out. It asks crates.io now when the
  web box is on.

### v2.6.429 — The lead has no step limit

- [x] hi capped each turn of an app's lead at 60 model calls, and its
  SOUL.md said so. The limit came in when the lead also searched and
  worked on the code; today the owners' agents do that in the dev box.
  On one machine no lead's turn took more than 18 calls. The lead now has
  Hermes' default, no limit, as its subagents have from Hermes 1.0.0.
  A SOUL.md that still says "A turn of yours stops after 60 steps" loses
  that sentence at the app's next start; one an owner changed keeps it.

### v2.6.430 — A ChatGPT lead's context window comes from ChatGPT

- [x] Hermes doesn't know the context window of every ChatGPT model: for
  gpt-6.2-sol and gpt-sol-latest it assumed 256,000 tokens, half of what
  they hold, and condensed the lead's long conversations early (9 of
  one machine's 11 leads). hi now writes the window ChatGPT gives for the
  model the lead runs (`model.context_length`), as Codex reads it. When
  ChatGPT doesn't answer within 10 seconds, the lead starts with
  Hermes' guess, as before.

### v2.6.431 — Hermes keeps the ChatGPT lead's context window

- [x] v2.6.430 wrote the window, but Hermes 1.0.0 keeps
  `model.context_length` only for the route the model section names,
  and with the provider alone it took the window for another route's and
  dropped it: the lead stayed at 256,000. The lead's model section now
  names the provider's address too, and Hermes uses the window (500,000
  for GPT Sol).

### v2.6.432 — The admin page shows the agents an update installed

- [x] The admin page kept the agents' versions for an hour and read them
  again sooner only after its own Update agents button. After a
  `hi agent update` run on the machine it showed the old versions, with
  "is out", for up to an hour. Every `hi agent update` now leaves a mark
  that the server checks, and the server reads the versions again on its
  next request.

### v2.6.433 — The Publish dialog's checkboxes keep their size

- [x] When the "Then close the tasks of …" line in the Publish dialog
  named many tasks, its text wrapped and pushed the checkbox down to a
  few pixels wide, so it was hard to click. Checkboxes on the dev page
  now keep their size and stand at the first line of their text.

### v2.6.434 — A job's incident goes to the app's people

- [x] A job that failed, was blocked, or stopped moving was posted in
  the server's ops channel, among its admins, who had nothing to do with
  it; the app's developers aren't in that channel. A job's incident on
  the ops channel now goes to the app's own channel, and its post tags
  the app's owners and developers. The lead works in its thread there.
  An app with an ops channel of its own keeps its jobs' incidents there,
  tagged the same way. Production down and other incidents stay in the
  ops channel.

### v2.6.435 — A data copy is said to the app's owners

- [x] "Production now has a copy of the preview's data" was posted in
  the server's ops channel, though only the app's owners need it, and an
  owner did it. On the ops channel it now goes to the app's own channel,
  where its owners are, as a release does.

### v2.6.436 — Three Slack channels: App Dev, App Ops, and the server's

- [x] One ops channel for the server and all its apps proved too many:
  the admins saw every app's stuck jobs and data copies, and the apps'
  developers weren't in it. An app on `@hi` now has its own App Ops
  channel for its incidents, stuck jobs, data copies, warnings,
  security, keys, and access; hi invites its owners and developers, and
  anyone made one later, and a job's incident tags them. The app's
  channel is App Dev: people talk to `@hi` there, and hi posts new
  versions there when Publish's Notify in Slack is on. The server's ops
  channel keeps the approvals, the server's warnings, and sign-in news.
- [x] The app's Slack view on the admin page sets both: pick a channel
  `@hi` is in, or Make the channel (a private `#<app>-ops`); Use the
  server's ops channel gives App Ops back. On the machine: `hi app slack
  channel <app> <channel ID>` and `hi app ops <app> <channel ID> | new
  [<name>] | feed`. The lead restarts on the new channels.
- [x] Until an app has an App Ops channel, its operations go to the
  server's ops channel, as before, and move with it. This replaces
  v2.6.434 and v2.6.435, which put jobs' incidents and data copies in
  the app's channel.

### v2.6.437 — Spend warnings are tested to go to App Ops

- [x] A test now checks that the watcher's spend incident, its tag of
  the owners, and its close go to the app's App Ops channel, like a
  job's incident. Checked live on a test app: a failed job's incident
  went to its App Ops channel, and the lead answered and closed it
  there. Nothing else changes.

### v2.6.438 — Entrances and DNS views: the apps on the office network too

- [x] People at the office can reach the apps without the VPN. An
  entrance is a listener on an address of the machine's own, such as
  its address on the office network: `hi net entrance add lan --listen
  10.0.0.10:443` (or an interface, `--listen eth0:443`). One user
  service, `hi-entrance.service`, answers for all of them. It finds the
  app by the name asked for, and a name no app has goes nowhere.
- [x] `hi app entrances <app> lan on` puts an app's production and Stage
  on an entrance (`--dev` adds the dev page), and prints the DNS records
  to ask the IT team for. The names stay the app's own. Its NetBird peer
  and its addresses there don't change.
- [x] On an entrance, people always sign in by default (`--gate
  signin`). An app with no sign-in of its own then lets in the Slack
  workspace's members, not its guests. `--gate app` uses the app's own
  setting, and needs `--allow` with the networks that may connect.
- [x] TLS with the machine's domain certificate (`hi net domain`), or
  `--tls none --https` behind a proxy that ends it, with
  `--trust-proxy` for the visitor's address. The app sees the real
  visitor's address on an entrance.
- [x] Port 443 without root: `hi net entrance add` says which command an
  admin runs once, or to listen on a higher port.
- [x] DNS views: one name can lead to the office address at the office
  and to the app's NetBird peer on the VPN. `hi net dns add vpn
  --by-hand --netbird --check-with netbird` is a NetBird DNS zone an
  admin keeps: `hi net dns show vpn` lists its records in the words of
  NetBird's dashboard. `hi net dns point public lan` leads the public
  names of the apps on `lan` to the office address. hi writes views on
  a provider itself (`--domain`, `--provider <kind>`).
- [x] Nobody loses an app: a name moves away from the peer only once
  every view that still leads it there has its record, seen with
  `--check-with` or confirmed with `hi net dns done`. Until then it
  stays, and `hi app entrances <app>` says what it waits for.
- [x] Spec: [hi_net_entrances.md](specs/approved/hi_net_entrances.md).

### v2.6.439 — A DNS view's check takes only the zone's own answer

- [x] `--check-with netbird` counted an answer NetBird's resolver passed
  on from public DNS. On a machine whose peer doesn't get the NetBird
  zone, public DNS still had the app's peer address, so hi would have
  moved a public name before the zone had its record. hi now asks the
  server itself and takes only an answer from its own zone (the `aa`
  flag). `hi net dns show` says when the machine's peer doesn't get the
  zone.

### v2.6.440 — A moved app takes its names along; vouch for one app's DNS records

- [x] `hi net dns done <view> <app>...` says that a view kept by hand has
  these apps' records, and keeps what an admin said of the others. Use
  it when hi can't check the view, such as a NetBird zone this machine's
  own peer doesn't get. `hi net dns done <view>` alone still vouches for
  every record `hi net dns show` lists.
- [x] `hi net dns show <view>` gives the command for each app that waits
  for its records there.
- [x] An app moved with `hi app move` took its names on the domain along,
  but the zone's marks still named the old machine, so the new machine
  refused the names the first time one had to change. The app's record
  now says whose marks are beside its names, and the new machine
  replaces the old one's marks with its own. For apps moved before
  this, `hi net domain take <app>...` on the new machine does it, once
  the app no longer runs on the old one.

### v2.6.441 — The admin page's name goes along with a restored server

- [x] A server restored on another machine (`hi server restore`) kept
  its admin page's name on the domain marked as the old machine's, so
  the new machine would have refused it the first time the page's
  address changed. A backup now says whose mark is beside the name, and
  the restored page takes it over. For a server restored before this,
  `hi net domain take --admin-page` on the new machine does it.


### v2.6.442 — The memory reads only documents, pictures and code; a fair estimate

- [x] The memory of an app's Slack channels read any file whose first
  bytes looked like text. A CAD model (.step) and firmware (.hex) went
  in that way: one app paid about $10 for a megabyte of geometry and
  numbers. Now the memory reads only PDF, Word, PowerPoint, Excel, HTML,
  CSV, JSON, XML, text, markdown, code, pictures, recordings and video.
  Other kinds stay in hi's store of the channel only.
- [x] Text and data files over 512 KB are left out too. A megabyte of
  text costs the memory about $9.
- [x] Files of other kinds that an older hi gave the memory are taken
  out of it once, after the update.
- [x] Logs and JSONL files are no longer read: a machine wrote them.
- [x] The estimate before adding a channel with history counts by size.
  A long PDF costs more than a one-line thread now. It says how many
  files the memory leaves out, and names the files that cost the most.
  Checked on one app's backfill: it said $42.71, and the backfill cost
  $42.73.
- [x] A spend incident says what `memory` and `slack-memory` are. It
  also says which Slack channels were added with their history in the
  last day, and what the memory has yet to read. Before, the lead's
  agent took `memory` for the lead's own memory.

### v2.6.443 — Knowledge: what an app learns from its Slack channels, under its new name

- [x] The first release of the knowledge
  ([hi_knowledge.md](specs/approved/hi_knowledge.md)): what an app learns
  from its sources. Today its sources are the Slack channels it records;
  documents come in later releases. Nothing is read again and nothing
  costs more.
- [x] The dev page's Slack view is the Knowledge view, with a brain icon.
  "What the memory keeps" is "What the knowledge keeps".
- [x] The app reads its knowledge at `$HI_KNOWLEDGE_URL`. `$HI_SLACK_URL`
  is the same and keeps working. `POST /ask` is the same as `/reflect`.
- [x] `hi dev knowledge` in the dev box, and `hi app knowledge` for the
  lead, are the new names of `hi dev slack` and `hi app slack`. On the
  machine, `hi app knowledge <app>` is the new name of `hi app slack
  ingest <app>`. The old names keep working.
- [x] The dev box's skill `hi-dev-slack` is `hi-dev-knowledge`. It tells
  the agents to use the knowledge before they build a memory, a vector
  store or a RAG of the app's own. The old skill leaves the dev box at
  its next start.
- [x] The knowledge's bank in the app's memory keeps its id,
  `<app>-slack`, and gets the alias `<app>-knowledge`, shown in its
  place.
- [x] `hi dev slack recall` and `ask` in the dev box failed with "405
  Method Not Allowed", and so did the app's code there: the dev box let
  only GET through to the channels. Recall and ask are POSTs that change
  nothing, so they now work there too.

### v2.6.444 — Knowledge: the page reader

- [x] The second release of the knowledge
  ([hi_knowledge.md](specs/approved/hi_knowledge.md)): hi reads each file
  shared in the recorded Slack channels into pages, and the memory stores
  one item per page, so each fact knows its file and page.
- [x] Every PDF page and every picture goes through the page model, also
  a page with a text layer. The text layer is kept beside it, and used
  when the model fails twice. A page cut at the token limit twice is
  marked "cut", with its repeated lines taken out.
- [x] HTML and canvases go in parts of about 3,000 characters, with tables
  as Markdown tables. A picture inside the file goes through the page
  model; nothing is fetched. Text, Markdown, CSV, JSON and code go in
  parts too. Office files, sound and video go in as before.
- [x] The admin page's Server → Models has a Pages part:
  `qwen/qwen4-35b-a3b`, thinking high, pinned to DeepInfra with every
  setting required (temperature 0, top-k 1, seed 0). The provider can be
  changed or left empty. "Slack files" is now "Media": sound and video.
- [x] PDF pages are drawn at 150 DPI in the app's memory box, with its
  pypdfium2. The page model's calls go through the app's models proxy and
  count as `knowledge-pages` in its spend.
- [x] hi reads a file once on the server and keeps its pages beside it,
  with `read.json`, which names the reader of each page. Every app that
  records the channel stores the same pages.
- [x] A file's pages go in one call that waits, in parts of 50 pages, each
  a document of its own. Each item has the file, page, pages and sha256
  in its metadata, and the date in the file's name as its time.
- [x] The knowledge's bank has two retain strategies: `slack` for threads
  (concise, as before) and `docs` for files' pages (full detail, with the
  owners' "What the knowledge keeps" and words about variants, values
  with units, part numbers and dates).
- [x] Read again, in the Knowledge view: the files stored whole before
  this release, and pages an older reader read. "Count the cost" counts
  the pages for free; only owners start it. The memory stores a file
  again only when its pages changed. On the machine: `hi app knowledge
  <app> read --again [--yes]`.
- [x] `hi dev knowledge read <file> [--pages 1-3]`, and `POST
  $HI_KNOWLEDGE_URL/read`: the page reader on one file, its pages and
  cost, with nothing stored.
- [x] A recall result names the file's page (`page`).


### v2.6.445 — Knowledge: documents

- [x] The third release of the knowledge
  ([hi_knowledge.md](specs/approved/hi_knowledge.md)): the app's code
  uploads files into collections it names, and the knowledge reads every
  page and stores them beside the Slack channels.
- [x] `$HI_KNOWLEDGE_URL` takes writes: `POST /documents` (a form with
  `file`, `collection`, `name`, `date`; or JSON with the file in base64),
  `GET /documents`, `GET /documents/<id>`, `/pages[/<n>]`, `/file`,
  `DELETE /documents/<id>[?collection=]`, `GET|POST /collections`,
  `DELETE /collections/<name>`, `GET /sources` and `POST /estimate`
  (pages and cost, nothing read or kept). At most 100 MB a file.
- [x] Files are kept in the app's folder, `knowledge/files/<sha256>`,
  with their pages beside them, and `knowledge/index.json`. Each is the
  memory document `file:<first 16 hex of sha256>`, with one item per
  page, tagged `source:docs` and `collection:<name>`.
- [x] The same file once: uploaded again, to another collection, or
  shared in a recorded Slack channel, a file is read and stored once.
  Its one document gets every place's tags (Hindsight's document PATCH),
  and leaves the memory when no collection or channel has it.
- [x] A file with the same name in the same collection is a new version;
  the old one leaves that collection when the new one is stored.
- [x] Word, PowerPoint, Excel, CAD and zips are kept as `waiting`; the
  release that reads them reads them then.
- [x] Stage and the dev box upload to the same knowledge as production.
  Their files are trials: tagged `from:preview`, marked in the Knowledge
  view, and a developer may delete them. The lead's socket only reads.
- [x] A worker in the app's broker reads and stores uploads at once,
  under the memory's lock, a file at a time; the requests only change
  the index. Read again covers documents too.
- [x] An app with no Slack channels gets its knowledge bank with its
  first document. The bank's reflect mission names documents.
- [x] Recall and ask take `collections` (or `collection`) and `source`
  (`docs` or `slack`); with no filter they search every channel and
  every document. A result names its `collection` and `doc`.
- [x] The dev page's Knowledge view has a Documents section: each
  collection with its documents, state, pages and cost; a document's
  pages; owners upload; Delete. The Cost view has a row for each
  collection: reading, and its share of the memory.
- [x] `hi dev knowledge docs|add|rm|pages`, `--collection` and `--source`
  on recall and ask, and the collections in `hi dev knowledge`. The
  `hi-dev-knowledge` skill, the dev box's rule and the guide say how to
  upload, show the estimate, and delete test uploads.

### v2.6.446 — Knowledge: Office files, CAD and zips

- [x] The fourth release of the knowledge
  ([hi_knowledge.md](specs/approved/hi_knowledge.md)): the reader reads
  Office files and CAD, in Go, and uploaded zips become documents.
- [x] PowerPoint: a page each slide, with its title, its text in order
  (lists as lists), tables as Markdown, each chart's data as a table
  from the slide's own XML, and the speaker notes. Hidden slides are read
  and marked. Each picture goes through the page model; icons under 48
  pixels, and EMF, WMF and SVG pictures, don't.
- [x] Word: headings (by the style's name, in any language hi knows),
  lists, tables and pictures, in parts of about 3,000 characters split at
  headings. Deleted text in tracked changes stays out.
- [x] Excel: each sheet as a Markdown table, up to 2,000 rows a page with
  the header on each. Dates, times and percents as the sheet shows them,
  not as Excel's numbers.
- [x] CAD: a STEP file's header (description, author, organization,
  program, schema), the names of its parts and assemblies, and what each
  assembly holds; an IGES file's start and global sections; other CAD
  files (Rhino, Fusion 360, SolidWorks, STL, Inventor, …) by name, kind
  and size. Slack's CAD files, skipped until now, are read this way.
- [x] Pictures in HTML and Office files are read eight at a time, after
  the file's text; a picture the model fails on is tried again on the
  next reading.
- [x] A zip uploaded to the knowledge is unpacked: each file a document
  named by its path in the zip, a zip inside it unpacked too (two deep),
  at most 10,000 files and 2 GB unpacked. Deleting the zip deletes its
  files; a new version of it replaces them. `POST /estimate` says how many
  files a zip holds. A zip shared in Slack is not unpacked.
- [x] Documents a hi before this one kept as waiting (Office files, CAD,
  zips) are read or unpacked now. Office files shared in Slack before
  this release count for Read again, which an owner starts.
- [x] The estimate's words: "1 page", no "about less than $0.01", and
  what the page model reads (a file's pictures, or its pages).

### v2.6.447 — Knowledge: answers with sources

- [x] The fifth release of the knowledge
  ([hi_knowledge.md](specs/approved/hi_knowledge.md)): every result says
  where it is from, and a word search finds exact words.
- [x] `POST /search` (and `hi dev knowledge search`, `hi app knowledge
  search`): every word on the same page or in the same message, a quoted
  phrase as written, part numbers such as `PX-2210` as one word. It looks
  in the documents' pages, the channels' messages, and the pages of the
  files shared there. hi keeps the index in memory, a part for each
  document and channel, made again when its pages or log change: instant
  and free.
- [x] Recall and ask give sources: a document's file, page, collection
  and id, or a Slack channel, thread and link. A summary's sources are
  the facts it was made from (Hindsight's `source_facts`); an answer's are
  the facts it used. The commands print them under each result.
- [x] `since` and `until` on search, recall and ask (a date, a ts, or a
  time ago). Recall ranks by the window and leaves out the rest; ask is
  told the dates.
- [x] Collections with `app_only`: only the app's code reads them. The
  lead, the dev box and developers in the dev page don't see them, can't
  add to them or delete them; owners see them, marked "app only".
- [x] The dev page's Knowledge view has "Try it": search, recall or ask,
  with each result's file and page (open the page under it) or Slack
  link. It leaves out the private channels the person isn't in, and a
  developer doesn't reach `app_only` collections.
- [x] The lead's instructions name search, documents and sources.
- [x] A STEP model in Slack, read whole by an older hi, is read through
  the reader (since v2.6.446); its test now says so.

### v2.6.448 — Knowledge search: an empty list

- [x] `POST /search` with nothing found gives `{"results": []}`, not
  `null`, so the app's code can count the results. Found on a machine
  right after v2.6.447.

### v2.6.449 — Knowledge: uploads from the app's code, in the dev box too

- [x] The dev box has `HI_KNOWLEDGE_URL` (and `HI_SLACK_URL`), as
  production and the preview do, so the app's code can upload and search
  while an agent builds it there. What it uploads is marked as a trial.
  A dev box gets the variable when it next starts; the address,
  `http://127.0.0.1:3129/hi/knowledge`, works in it already.
- [x] The hi-dev-knowledge skill shows uploads in Python and JSON, the
  states a document goes through, and how to build a page where people
  upload files: the browser to the app's server, the server to hi, the
  app's own record of who uploaded what. Its description names the
  Office, CAD and zip files, and fits the 1,024-character limit again (a
  test now checks every dev box skill).
- [x] The dev box's instructions name `POST /search`, sources, `since`,
  `app_only`, and that a browser upload goes through the app's server.

### v2.6.450 — The page reader for agents

- [x] A dev box skill, `hi-dev-read`
  ([hi_model_endpoints.md](specs/approved/hi_model_endpoints.md), release 1):
  to read a document (OCR of a PDF or a scan, a photo, a drawing, a
  form, Office or CAD), agents use hi's page reader, `hi dev knowledge
  read <file>` or `POST $HI_KNOWLEDGE_URL/read`, and don't install an OCR
  or PDF library or send pages to a vision model themselves. It says when
  to read once and when to keep a document in the knowledge.
- [x] The dev box's instructions and the lead's say the same in a line;
  the lead reads a shared file with `hi app knowledge read <file>`.

### v2.6.451 — The memory on GLM 5.3 Flash

- [x] hi's default model for the memory (Hindsight) is
  `z-ai/glm-5.3-flash` at medium thinking, in place of
  `google/gemini-4-hydrogen`. On the same 64 report pages and Slack
  conversations ([hi_model_endpoints.md](specs/approved/hi_model_endpoints.md),
  Tested) it answered all 17 questions right, kept Swedish facts in
  Swedish, said so when the data had no answer, and stored them in a
  third of the time for about a 30th of the cost ($0.15 against $4.56).
  Each app's memory box starts again with it within a minute; what it
  stored stays. A server or an app that picked a model of its own in
  Server → Models keeps it.
- [x] The estimate for a channel's history counts the new model's
  output: about 1,100 tokens a chunk, not 2,900 (it writes 37% of
  Gemini's output for the same input).

### v2.6.452 — Endpoints: the Pages part on the org's own model server

([hi_model_endpoints.md](specs/approved/hi_model_endpoints.md), release 2, first part)

- [x] Server → Models has an Endpoints card: a model server the org
  runs (a DGX farm's gateway, vLLM, llama.cpp), with its URL, a shared
  key from the vault (never shown), and how many calls this machine
  sends it at once (8 unless set). hi reads its models; Test sends each
  a test page and says which read pictures, and in how many seconds.
  Each model names the OpenRouter model it is. `hi server endpoint`
  does the same on the machine.
- [x] The Pages part can run on an endpoint's model that reads
  pictures. Its OpenRouter model stays as the fallback.
- [x] The app's models proxy sends a call for `<endpoint>/<model>` to
  the endpoint, as OpenAI's chat API: its key, its own name for the
  model, thinking as `reasoning.effort` (a LiteLLM gateway refuses
  `reasoning_effort`), and for none `chat_template_kwargs`. A call
  costs nothing and is in the app's spend log as `via` the endpoint.
- [x] One queue for every app on the machine keeps to the limit; a page
  takes a free slot before an app's call.
- [x] When the endpoint is down (refused, no answer in 10 minutes, or a
  5xx three times), the call goes to OpenRouter: for a page, the Pages
  part's model and provider. hi tries the endpoint again after 2
  minutes. The server's ops channel hears once when it goes down and
  when it is back. A 401 isn't down: the card says the key was refused.
- [x] The reader's identity names the model, not where it ran: a page
  read on the endpoint, or on OpenRouter while it was down, is the same
  model's, and pages read before (`…@deepinfra`) aren't offered for
  reading again. `read.json` keeps where each page ran.
- [x] An empty answer from a model that wrote tokens is read again (the
  DGX farm gave 3 of 620 pages so), then on the fallback; empty every
  time is a blank page.
- [x] The estimate on an endpoint says "at no cost, in about N
  minutes", from the seconds a page took there.
- [x] Saving Server → Models keeps a part on hi's default as no choice,
  so a later hi's default reaches it. It used to write the defaults of
  the day into `models.json`.

### v2.6.453 — The org's own models for the apps and their agents

([hi_model_endpoints.md](specs/approved/hi_model_endpoints.md), release 2, second part)

- [x] `GET $OPENROUTER_BASE_URL/models` lists the endpoints' models
  first, those Test found answering, at no cost, each with its limits in
  its description: text and pictures or text only, how many calls at
  once, shared and slower when busy, and the OpenRouter model its calls
  go to when it is down.
- [x] The dev box reaches the endpoints' models at `$HI_MODELS_URL`,
  through its relay: only those, in the app's spend as the dev box's.
  No key and no address in the box.
- [x] A new dev box skill, `hi-dev-models`: which models the org runs,
  when to use one (bulk extracting, tagging, sorting, summing up) and
  when not, and how to call one.
- The Pages part runs on the DGX farm on the two servers that reach it,
  since v2.6.452; the files two apps had never read are being read there.

### v2.6.454 — An endpoint's moment of failure is quiet

([hi_model_endpoints.md](specs/approved/hi_model_endpoints.md))

- [x] The DGX farm's gateway (uvicorn) closes an idle connection after 5
  seconds. hi kept its own for 90, so now and then a page went out on a
  connection as it closed, came back `EOF`, and marked the endpoint down;
  the server's ops channel heard "down" and, seconds later, "back", every
  few minutes. hi now closes idle connections after 3 seconds, and sends
  a call whose connection was lost before the answer once more at once.
- [x] The server's ops channel hears an endpoint is down only when every
  try has failed for 10 minutes ("has been down since 10:14 UTC"), and
  then that it is back. A shorter outage still sends its calls to
  OpenRouter, and shows on the Endpoints card.

### v2.6.455 — The memory's error says what it answered

- [x] When the app's memory answered an error without a `detail`, hi
  wrote `<nil>` (as in "answered 500 to POST …/memories: <nil>", in
  `hi app knowledge <name> read --again`). It now writes the memory's
  own answer, or the status's name.

### v2.6.456 — A huge PDF page is drawn smaller

- [x] The reader draws a PDF page at 150 DPI, now at most 2,500 pixels on
  its longest side. A simulation sheet 112 by 95 inches was drawn at
  16,830 by 14,232 pixels (19.5 MB): the DGX farm refused it ("image
  decode error: Memory limit exceeded"), OpenRouter too, so the page kept
  only its text layer and was offered for reading again on every pass.
  A4 and A3 pages are drawn as before.
- [x] A page that fails on the endpoint and on its fallback keeps both
  errors, the endpoint's first. Only the fallback's ("Provider returned
  error") was kept.

### v2.6.457 — Hindsight 1.3.2, updated like the agents, with multilingual search

- [x] The apps' memory runs Hindsight 1.3.2 (from 0.10.3). `hi agent
  versions` and the admin page's Agents card list it beside the agents;
  `hi agent update` moves the machine to a newer one: the image, the
  leads' client library and the search models first, then each app's
  memory within a minute.
- [x] Before a newer Hindsight changes an app's memory for good, hi
  copies its folder to `memory.before-<version>` (the newest copy only).
  Data of a Hindsight newer than the machine runs is refused, not
  opened. A move that fails is tried again an hour later.
- [x] The memory searches with Hindsight's own multilingual models,
  hs-embed-1 and hs-rerank-1, in place of English-only ones. In a test on
  two apps' memories (600 questions each, Swedish and English), a
  Swedish question found its English fact in the first five 14 to 18
  times in 100 before, and 76 to 89 now; an English question its Swedish
  fact 29 to 41 times before, and 81 to 95 now. Every fact is embedded
  again once, before the memory starts.
- [x] The models are downloaded once a machine and mounted read-only in
  every memory box, which works offline. Hindsight's own knowledge banks
  stay off (they load a 1.5 GB model; hi's knowledge is its own).
- [x] The memory box has 1 GB of shared memory: a new bank's vector
  index failed in the engine's 64 MB ("could not resize shared memory
  segment").
- Google Drive folders as a knowledge source: a draft spec,
  `docs/specs/ideas/hi_knowledge_drive.md`, for the owner's decisions.

### v2.6.458 — The memory's reranker reads less, and recall is quick again

- [x] Hindsight 1.3.2's reranker read up to 300 candidates of up to
  8,192 tokens each: a recall in a memory of knowledge pages took 30
  seconds, before every answer of the lead. It now reads the first 100
  candidates, 256 tokens of each, with candidates of alike length
  batched together. In a test on two apps' memories (240 questions in
  Swedish and English), that found the fact as often as 150 candidates
  or 1,024 tokens did, in a quarter of the time. Without the reranker,
  Hindsight found it in the first five 26 to 29 times in 100; with it,
  67 to 73. A memory box starts again with the new limits; nothing is
  embedded again.
- [x] The apps installed Hindsight's client library at once after an
  update, in one shared folder: one app's install failed, and its memory
  stayed off until it started again. One app installs it now, under a
  lock, and the others find it there.


### v2.6.459 — The Sign-in panel says when an entrance asks anyway

([hi_net_entrances.md](specs/approved/hi_net_entrances.md))

- [x] An app with "No sign-in" asked people to sign in on the office
  network: its entrance had the default gate, `signin`, which asks
  whatever the app's own setting, and the dev page didn't say so. The
  Sign-in panel, `hi app users` and `hi dev web` now name the entrances
  that ask anyway, who gets in there (anyone in the app's Slack
  workspace), and what an admin runs to let the app's setting decide
  there (`--gate app` with `--allow`).
- [x] `hi net entrance add` with the name of an entrance there already
  changes it and says its apps stay on it, not "No app is on it".

### v2.6.460 — No email button where the machine sends no email

([hi_people.md](specs/approved/hi_people.md))

- [x] The sign-in pages offered "Send it by email" on a machine whose
  admins hadn't set up email, and it failed only once pressed. The
  app's sign-in page, the dev page's, the admin page's and the helper's
  now show the email button only when the machine sends email, and
  Slack's only with a Slack app. `GET api/email` says which, for the
  pages.

### v2.6.461 — NetBird connects without sudo after hi install

- [x] NetBird 0.85 and later give each profile an owner and refuse
  `netbird up` as a user until someone claims it, so after `hi install`
  NetBird asked for `sudo netbird profile claim default` first. The
  installer claims the default profile for the user who installs it,
  right after installing NetBird.

### v2.6.462 — Incidents and advisories on the dev page

([hi_app_incidents_dev.md](specs/approved/hi_app_incidents_dev.md))

- [x] The dev page has an Incidents pane, after Tasks, in Vibe mode
  too, with a count of the app's open incidents. It lists the open
  incidents, those for the machine's admins apart, and the last month's
  closed ones, each with what hi recorded and its timeline. Advisories
  lists the advisories in production's own packages. System no longer
  lists incidents, and points there.
- [x] On an incident: Start work makes a task for it and starts an agent
  on the task; Make a task files one for later; Note and Close (with
  what fixed it) go in its record and Slack thread, for developers too;
  "Same as" closes an incident raised again into the open one, which
  keeps its events. On an advisory: Start work, and Ignore with why
  (owners).
- [x] A task for an incident is linked to it. When a release holds the
  task's work, hi says so in the incident; for an alert, which nothing
  checks, hi wakes the lead once to check production and close it. On
  GitHub or GitLab, such a task says only the kind of incident and its
  number: the detail stays on the machine.
- [x] Incidents only an admin of the machine can fix (its kernel, hi's
  images, its backups) are marked so, go to the server's ops channel
  with one line in the app's, and no longer wake the lead, which could
  only ask the owners to ask someone else. The admin page marks them
  too.
- [x] Incidents that wait for the people, where the lead asked them, are
  in Needs you.
- [x] In the dev box: `hi dev incidents note|close|same`, in the name
  of whoever started the workspace, and `hi dev advisories`. The lead
  and the dev box file a task for an incident with `--incident i-3`,
  and the lead closes a repeat with `hi app incidents same`.

### v2.6.463 — Codex starts in the dev box again

- [x] Codex 0.177 and later stop before a session to ask, in the
  terminal, to trust each new or changed hook, so Start work with Codex
  waited on the dev page's Chat ("No Codex session here yet") for a
  question only the Terminal showed: herdr's hook that tells the page
  what the agent is doing. `codex` in the dev box is now hi's, before
  the machine's on its PATH: it passes `--dangerously-bypass-hook-trust`
  where the Codex there has it, to a new session, `resume`, `fork` and
  `exec`, and everything else on as it was. The box is already the
  limit of what Codex may do there.

### v2.6.464 — A Codex /goal isn't marked lost in the chat

- [x] Codex records `/goal` as an event, not as the person's message,
  so the dev page's Chat kept a `/goal` sent to Codex as not taken, and
  marked it "Codex did not get this message" when the goal paused for a
  moment, while Codex worked on it. A goal set now shows in the Chat as
  a note ("Goal: …"), and one complete as "Goal complete: …", as other
  slash commands come back.

### v2.6.465 — Codex's questions on the dev page, with its sessions list open

- [x] Codex 0.177 draws its Command Center, a list of its sessions, on
  the left of its terminal when ← opens it, and the dev page read the
  screen as one column: a question Codex asked took in the sessions'
  lines. The page now reads only the conversation, right of the
  sidebar's divider.
- [x] Codex's `request_user_input_async`, a question it asks while it
  goes on working, shows on its screen only as "? 1 question,
  shift+← to answer". The Chat now asks it with its own words and
  options, from Codex's session, and "Other" for the person's words;
  an answer opens it with shift+← and picks by number.

### v2.6.466 — No false warning that two programs share the Slack app

- [x] Slack ends a server's Socket Mode connection every few hours, and
  the hello of the next one may still count the one that ended: the
  server's own. hi then warned in the ops channel that 2 programs share
  the server's Slack app, with one server on it. A hello that counts
  more than one is now only logged, and the server connects again a
  minute later to count once more; the warning comes when two
  connections in a row count more than one, as another program holding
  the app does.

### v2.6.467 — No freeze for a package only the build uses

- [x] An advisory known to be exploited in one of the app's packages
  froze the app, even when production never ran the package: on one
  machine, two apps were down for about an hour and a half for a vite
  advisory about its development server, while both only built their
  pages with vite. hi now reads the lockfile (npm's, Bun's, Yarn's, and
  pnpm's) from the app's package.json files: a package only
  devDependencies reach is "build". It also looks every few minutes at
  what production's box runs. An exploited advisory in a package only
  the build uses opens its incident, which says so, with no push and no
  freeze. If a process in production's box runs from the package later,
  the app freezes then. A package hi can't place counts as live, as
  before.
- [x] Malware in the app's packages (OSV's `MAL-` advisories) was only
  in the weekly report. It is now an incident that freezes the app, as
  an exploited advisory does, with its own fix: remove the package and
  change the secrets the boxes could read.
- [x] The dev page's and the admin page's Advisories, and
  `hi app advisories`, say "only the build uses it" and "malware".
  Spec: docs/specs/approved/hi_app_security_patch.md (release 1).

### v2.6.468 — Security patches made from production, released with an owner's yes

- [x] An advisory known to be exploited in one of the app's packages
  waited for someone to start work on the upgrade, from dev, with dev's
  unreleased work in the same release. hi now starts a security patch
  itself when the advisory has a fixed version in the same major
  version: a workspace in the dev box, "Security patch: vite 8.3.4 →
  8.3.7", from production's commit, where the app's coder updates that
  one package and runs `hi dev patch ship`.
- [x] hi checks the patch on its own: only package.json and the lockfile
  changed, only that package's version, a fixed version in the same
  major version, the advisory gone with nothing new that is exploited,
  critical, or runs an install script, `make test`, and the app on
  Stage. A failed check stops it, says why in the incident, and files a
  task for people.
- [x] An owner releases a patch that passed with Release patch, in
  Incidents on the dev page: production as it was plus the update, as a
  release of its own. Dev's work stays in dev. A release of dev that
  would take the old version back is refused until dev has the update
  too, which the same agent ships.
- [x] The Security patches setting (Ask first or Off) is on the dev page
  for owners, on the admin page, and in `hi app watch <app> --patches`.
  Spec: docs/specs/approved/hi_app_security_patch.md (release 2).

### v2.6.469 — Security patches out on their own, before the freeze

- [x] A security patch for an exploited advisory waited for an owner's
  yes while the app stayed frozen. hi now releases it itself when its
  checks pass ("On their own", the new default; Ask first and Off stay).
- [x] The freeze for an exploited advisory that hi can patch waits 60
  minutes, and the incident says until when. If the patch is in
  production by then, the app never freezes; if a check fails or the
  time is up, it freezes as before. `hi app watch <app> --patch-first
  30m|off` changes the wait.
- [x] When hi froze an app for an advisory, it now ends that freeze
  itself once production no longer has it, unless another incident
  opened since. The app's ops channel and the server's say so, with the
  command to freeze it again. Every other freeze still waits for an
  admin.
- [x] With Ask first, the incident links to the patch on the dev page.
  Spec: docs/specs/approved/hi_app_security_patch.md (release 3).

### v2.6.470 — A stuck security patch stops, and people hear of it

- [x] A security patch whose agent got stuck, or waited for an answer
  in its workspace, stayed "started" for good: no task for people, and
  the app's next patch never started. A patch the agent hasn't handed to
  hi within 2 hours, or whose checks haven't ended within an hour, now
  stops as a failed check does: the incident says why, a task is filed,
  and the next patch may start.

### v2.6.471 — The web template passes its audit again

- [x] A project made from the web template failed its own make check on
  day one: its lockfile had vite 8.3.4, which has GHSA-p4f5-76q4-ffq7,
  known to be exploited since this morning. The template now has vite
  ^8.3.7 (8.4.4 in its lockfile), and the Templates workflow passes.
### v2.6.472 — One security patch a day for the other advisories

- [x] Advisories in the app's npm packages that aren't known to be
  exploited waited in the weekly report, or as an incident, for someone
  to start the upgrade. With security patches On their own or Ask
  first, hi now makes one patch a day for them, as it does for an
  exploited one: from production's code, checked by hi, the most urgent
  first. Each waits for an owner's Release patch; the incident, or the
  app's ops channel, says when it is ready.
  Spec: docs/specs/approved/hi_app_security_patch.md (release 4).

### v2.6.473 — A security patch's tests run in its own workspace

- [x] hi looked for a patch's workspace in a folder named after its
  branch (patch/react-router-7.18.5), but herdr names it
  patch-react-router-7-18-5: the check "The app's tests pass" failed
  every patch with "the workspace isn't on the commit hi checks". hi now
  asks git in the dev box where the branch is checked out. An agent's
  folder trust, given when it starts, used the same wrong folder for a
  branch with "/" or "." in its name.
- [x] A patch shipped again that stopped again filed another task and
  posted the same message again in the ops channel: three each for one
  patch on a real app. It now adds a comment to the patch's task, and
  says it in the app's record or incident only.
- [x] "stopped: The app's tests pass: …" read as if the check passed:
  now "stopped: hi's check "The app's tests pass" failed: …".

### v2.6.474 — A security patch stays out of the preview

- [x] A security patch's workspace showed under "Not on the preview yet"
  with Add to Preview, which failed ("no branch patch-source-map-js-1-2-2"):
  the dev page took herdr's folder name for the branch. It now asks git
  which branch each workspace is on, leaves a patch's workspace out of
  the preview's list, and hi dev ship refuses a patch's branch: it goes
  out with Release patch.
- [x] A patch stayed "ready" after a release of dev brought the same
  update. A patch production no longer needs is now "Production has the
  fix", and its open task closes with why.
- [x] A patch's make test runs again before it counts as failed: tests
  that only ran out of time on a busy machine stopped one.
- [x] hi commented on a patch's task that people had closed: a closed
  task gets no comment; a new one is filed.

### v2.6.475 — A finished security patch tidies up after itself

- [x] Stage kept showing a security patch after its release, or after
  production got the fix another way: it now goes back to dev.
- [x] A patch's agent never heard how its patch ended, and its last word
  in the chat said the patch was stuck. hi now tells it in its chat when
  the patch passes, is released, isn't needed any more, or stops, and
  not to ship again a patch that stopped.
- [x] A patch's workspace still had Add to Preview in the workspaces
  list and in Git: it says the patch's state, and where Release patch is.

### v2.6.476 — Owners hear of a week's fixes on Monday, instead of a patch a day

- [x] hi made one security patch a day for advisories not known to be
  exploited, each waiting for an owner's yes. Its first real runs showed
  the cost: agents at work daily, patches stuck on an app's own broken
  tests, and a fix that may come from a just-hacked package. These get
  no patch now. On Monday at 8, the app's ops channel lists the
  advisories in its packages that have a fixed version, once a week
  old, production's packages first and new ones marked; owners start
  the ones they want with Start work. Patches for advisories known to be
  exploited are as before.
  Spec: docs/specs/approved/hi_app_security_patch.md (decision 4).

### v2.6.477 — Bun 1.5, pinned

- [x] hi's boxes and `hi install bun` took the latest Bun when they were
  built, so machines ran different versions (aiw9's image had 1.4.4).
  Bun is now pinned, at 1.5.0, checked against pinned sums, and hi's CI
  tests on the same version. The new image moves an app's preview and
  production after `hi app rebuild <app>` on its machine. Every built-in
  template and the apps tested pass on 1.5 unchanged.
- [x] A security patch for a fix younger than three days stopped at
  `bun add`, which the templates' `minimumReleaseAge` refuses. The
  patch's brief now says to exempt that one package.
- [x] The `web` template runs its tests on `bun test` instead of Vitest,
  18 fewer packages. Older `web` projects pass their check too after
  `hi init --update`, Vitest tests included.
- [x] Bun 1.5 puts all of `bun` in an app's executable (160 MB). The
  `webapp` template's `bun run build` uses `--trim`: about 90 MB.
- [x] The `web` template's audit no longer ignores a picomatch advisory
  that `bun audit` doesn't report any more.
  Spec: docs/specs/approved/hi_bun.md.

### v2.6.478 — Solve many tasks in one

- [x] The dev page's Tasks list started one task at a time, so solving
  several meant starting each, or writing a task that said "solve the
  others". Under the open tasks, "Solve all 3 tasks in one task" now
  starts one task for the tasks shown that nobody started. It lists
  them, its agent reads each, and its text ends "Covers #11, #12 and
  #13." Each covered task gets a note and shows "In #14" in the list.
  When the combined task's work is in dev and you finish it, hi closes
  the covered tasks too. Search first to choose fewer.

### v2.6.479 — Publish closes tasks, not workspaces

- [x] Publish's "Then close the tasks of …, and remove their workspaces",
  checked by default, took each workspace's agent and session with it,
  so the next task started with an agent that knew nothing. It is now
  "Close the tasks in this version: #11 and #12", checked by default:
  the tasks of the changes the version brings close ("Released in
  v14"), and the workspaces stay.
- [x] Done ✓ on a task closes the task. It no longer removes its
  workspace.
- [x] After Add to Preview (or `hi dev ship`), hi brings the workspace's
  branch up to dev when nothing else is in it, so the next work there
  starts from what dev has.
- [x] A change in dev can name the tasks it finishes; Publish closes
  those. The next release reads them from the commits.
  Spec: docs/specs/approved/hi_app_dev_lasting_work.md (release 1).

### v2.6.480 — Tasks go into Work, a workspace that stays

- [x] Start on a task made a new branch, worktree, and agent each time,
  so every task began with an agent that knew nothing of the app, and
  the reset felt slow. Start now sends the task to **Work**, a workspace
  that stays (branch `work`), as a message to its agent: at once when it
  waits, after its turn when it's busy, or as the first message when it
  starts again on its last session. The first Start opens Work and asks
  for the agent. Tasks in it say **In Work**, then **On Preview**.
- [x] The agent ends each commit message with `Task: #13`. Add to
  Preview on Work asks which tasks the change finishes, with those
  ticked; `hi dev ship --task 13` says them from the box. Publish closes
  them.
- [x] "Solve all N tasks in one task" (v2.6.478) is now "Send all N tasks
  to Work": one message, no combined task. Combined tasks made before
  still close theirs.
- [x] Start something new sends its task to Work too. **In a new
  workspace** (there, and in a task's ⋯) gives work that must stay apart
  a workspace of its own, as before.
- [x] The lead's `hi app task start` sends to Work, so a second task asked
  for in Slack waits there instead of being refused. Incidents' and
  advisories' Start work, and the Slack window's Start something new, do
  the same.
- [x] Workspaces shows Work's tasks, and "Close workspace…" in its ⋯;
  closing it sends its open tasks back to Start.
  Spec: docs/specs/approved/hi_app_dev_lasting_work.md (release 2).

### v2.6.481 — a conversation that lasts

- [x] Chat shows how full the agent's conversation is: a ring and a
  percent beside the model, amber from 70% and red from 90%. It measures
  against where Claude Code compacted on its own before in the session,
  else the model's window: 1M tokens for Claude's models since Opus 4.6
  and Sonnet 4.6, and Codex's own. hi reads it from the session's file,
  only what was written since its last look.
- [x] A click on it has **Compact**, the agent's own `/compact`: now when
  it waits, or when its current step ends.
- [x] **New session** there, and **New session here** in the workspace
  menu, start the agent again with an empty conversation in the same
  workspace and branch. Its first message names the open tasks sent there
  and asks it to look at where the work stands. The old session stays in
  the menu, to resume.
- [x] The dev page guide says Work's flow in one place, and how to keep a
  long conversation healthy. `hi dev ship` says which tasks it finishes.
  Spec: docs/specs/approved/hi_app_dev_lasting_work.md (release 3).

### v2.6.482 — the gauge knows where Claude Code compacts

- [x] Chat's gauge measured a Claude Code session against the model's
  whole 1M window until the session had compacted once, so a session
  about to compact showed 37%. Claude Code's default (`/autocompact
  auto`) compacts a 1M model's conversation at about 367k of a 400k
  window. The gauge now measures against 400k from the start, and
  against the whole window once a conversation is past it (after
  `/autocompact 1M`).
- [x] The guide said Claude Code doesn't compact a conversation left
  idle. It does, by default, from 200k tokens. The guide and the gauge's
  text say so.

### v2.6.483 — dev boxes stay up after a restart from the admin page

- [x] The admin page's **Restart the apps and dev boxes on the new
  agents** left every dev box stopped about a second after it said Done.
  The job's systemd unit held the dev boxes' container monitors, and
  systemd stops what a unit leaves behind when it ends. The dev box, its
  proxy and its NetBird peer now start in a systemd scope of their own,
  as previews already did, so they outlive the job, `hi app dev
  restart` run from a job, and the app's service.

### v2.6.484 — Canvas: draw the app as parts, and build them

- [x] The dev page has a third mode, **Canvas**, marked Experimental: a
  board where people draw the app as parts and build from it. Double-click
  makes a part; a line says one part uses another; notes and pencil go
  along. On an empty board, what you write starts an agent at once.
- [x] **Build it** and **Build all** make a task of each part, what is used
  first. Joined parts go to one agent in Work; a part with no line gets a
  workspace of its own; three agents at most start at once. The task has
  the part's words, its lines, the notes beside it, and the drawing as a
  picture.
- [x] A part looks like what it is: blue pencil for an idea, ink while an
  agent builds it, a red ring when it asks, yellow on Stage, solid when
  live. hi works it out from the tasks, commits and releases each time; the
  board keeps none of it.
- [x] A picked part has its chat, its words and its tasks beside the board.
  **Add to Preview** and **Publish** are there too. **Not on the board**
  lists the open tasks that belong to no part.
- [x] One board for the app, in `dev-canvas.json` in its folder. The page
  sends what changed, so people who draw at the same time lose nothing.
- [x] Vibe and Pro are as they were, and load no new file.
  Spec: docs/specs/approved/hi_app_dev_canvas.md (release 1).

### v2.6.485 — Canvas: write what you want, and an agent draws it

- [x] On an empty board, what you write is drawn first: an agent cuts it
  into parts with lines between them, and puts its questions beside them as
  notes. The parts come one by one. Nothing is built until someone presses
  Build. **Build at once**, beside it, starts an agent without a drawing.
- [x] Say what to change in the same box, and the same agent changes the
  drawing. One Undo takes back a whole drawing.
- [x] The agent that draws has a workspace of its own, **Canvas**, which
  stays as Work does. It ships nothing, and no tasks are sent there.
- [x] **Draw this app** draws what the app has already, from its map and its
  code: pages, data, jobs, and the services outside it.
- [x] `hi dev canvas` in the dev box: the board as text, `apply` for many
  parts at once, `set`, `line`, `note` and `rm`. hi places the parts, so
  that no line runs through one, and never moves what is there.
- [x] The skill `hi-dev-canvas` says how to cut an app into parts. An agent
  that built a part writes on the board which files it is in.
- [x] A line between parts that lie over each other goes from side to side
  where there is room. A long description no longer runs into the drawing
  on a page part.
  Spec: docs/specs/approved/hi_app_dev_canvas.md (release 2).

### v2.6.486 — Canvas: the app itself on the board

- [x] A page that is on Stage or live shows a picture of itself on its part.
  The browser takes the pictures, one page at a time, in a frame that can
  only run its scripts. hi keeps none.
- [x] **Use it here** opens the page itself in its part, to click in. **⌖
  Point at something** puts what you click into what you write: into the
  part's chat, or into the task for a change, with its picture.
- [x] A job shows its last run or its error. A service outside the app says
  which setting production lacks. An open incident puts a red ring on the
  part that has its task or its job.
- [x] An agent's question stands at its part, with its answers as buttons.
- [x] `hi dev canvas set` takes `--job` and `--keys`: the name a job reports
  with, and the names of the settings a part needs, never their values.
- [x] On a phone, the board's box keeps its Send button in sight.
  Spec: docs/specs/approved/hi_app_dev_canvas.md (release 3).

### v2.6.487 — Canvas: build the whole drawing

- [x] **Build all** with the page closed. Three agents work at a time, and
  hi starts the next part when an agent is done. A part that waits says so,
  and can go first (**Build it now**) or not at all (**Don't build it**).
- [x] A part that hi couldn't start says so on the board, with the reason
  under About.
- [x] An agent's name moves to the part whose file it changes, with the
  file's name (Claude Code and Antigravity).
- [x] The clock at the bottom left has the board as it was at each release,
  from this version on.
- [x] **Is the board still true?** An agent compares the board with the app
  and puts it right. It takes no part off, and one Undo takes it all back.
- [x] A released part no longer looks like an idea for a moment.
  Spec: docs/specs/approved/hi_app_dev_canvas.md (release 4).

### v2.6.488 — Canvas: work on the board together, and the board as a list

- [x] Others who have the board open are on it, in their color: their
  pointer, the part they picked, and that they write in it. A part someone
  drags moves for all.
- [x] Others' changes and an agent's drawing are on the board at once, not
  after a few seconds.
- [x] The board as a list, with the button at the bottom left. What needs
  you is at the top. A phone starts with it, and it works with the keys
  alone and with a screen reader.
- [x] **Uses**, under About, joins two parts without drawing a line.
- [x] A screen reader is told when a part asks something, stops, is done,
  or is live.
  Spec: docs/specs/approved/hi_app_dev_canvas.md (release 5).

### v2.6.489 — New app opens again when another one is half done

- [x] **New app** on the admin page showed only "…" when an app that someone
  started there was not finished. It opens, and lists that app under In
  progress, to continue or discard.
- [x] A test finds names that a page's script uses and nothing defines.

### v2.6.490 — Canvas: start from a picture or a file

- [x] Paste a screenshot on the board, or drop pictures and files there.
  Each is an idea, where the pointer is.
- [x] **Make it a** page, data, a job, or an outside service, with one
  click. It can be built then, and its agent gets the file and looks at it
  first.
- [x] Dropped or pasted on a part, files are that part's. A part that has
  its task gets them on the task too.
- [x] What you pencil over a picture goes to the agent on the picture.
- [x] `hi dev canvas files <part>` gets a part's files in the dev box.
  Spec: docs/specs/approved/hi_app_dev_canvas.md (release 6).

### v2.6.491 — Canvas: paste a link or a text

- [x] Paste a link on the board: hi reads the page, its card shows a
  picture of it, and its agent gets the picture and the text.
- [x] **Use it here** opens the page itself in its card, live, when its
  site allows that. A page hi can't read shows itself on its card.
- [x] Paste a text: it is a card that shows how it begins, and context for
  the agent. Cells from a sheet are a table and a picture on one card.
- [x] Links and texts can be dragged onto the board too, and go on the
  part that is picked or under them.
- [x] Agents can't put links on the board.
  Spec: docs/specs/approved/hi_app_dev_canvas.md (release 7).

### v2.6.492 — Canvas: double-click a part to edit it

- [x] Double-click a part or a note on the board to edit it: its words are
  ready to write, and a part's panel opens at About. It made a new part
  on top of it before. On empty paper it still makes one.
- [x] The second click counts for what the first one hit, also when the
  board moves or the panel opens under the pointer. It presses nothing in
  the panel.
- [x] A double-click with the Part tool makes one part, not two.
  Spec: docs/specs/approved/hi_app_dev_canvas.md.

### v2.6.493 — 3D models in apps: show and measure CAD files

- [x] `hi server solidcraft on` gives every app on the machine SolidCraft,
  a CAD program that reads STEP, IGES, FreeCAD and Rhino files. hi
  downloads one copy, at the version it pins, and checks its SHA-256.
- [x] Running apps get it without a new release. A dev box gets it at its
  next restart; the command prints the line for each app.
- [x] A new skill for the dev box's agents, `hi-dev-3d`: show a part in
  the page, and read its size, volume and bodies. It brings the code for
  both.
- [x] SolidWorks and Fusion files can't be read. The app says so and asks
  for a STEP file.
- [x] An app's bill of materials lists SolidCraft while it is on.
- [x] A guide: Show 3D models.
  Spec: docs/specs/approved/hi_3d.md (release 1).

### v2.6.494 — Canvas: a page on the board loads again by itself

- [x] **Use it here** opened a grey page with a browser error when the app
  was restarting. The board says that the app does not answer, and loads
  the page as soon as it does.
- [x] **↻ Refresh** over the page loads it again.
- [x] A dev page open since before the app's first release can show the
  app: its address is allowed from the start. If the address is new in
  another way, the board says so, with a button.
- [x] A sign-in page in front of the app is named, with what to do.
- [x] The Preview's frame gets the page that tries again by itself too,
  while the app restarts.
- [x] The words on **Use it here** stay when you point at it.
  Spec: docs/specs/approved/hi_app_dev_canvas.md.

### v2.6.495 — 3D models: a switch on the admin page

- [x] **3D models** on the admin page's Machine turns SolidCraft on or off
  for the apps, and gets the version a new hi has.
- [x] The 3D skill's agents explode, pick and hide by part, not by each
  loose body: the pins of one connector stay together.
- [x] The skill's code says when SolidCraft left faces out of a model.
- [x] A large assembly was measured, and SolidCraft is hi's main way to
  read 3D files.
  Spec: docs/specs/approved/hi_3d.md.

### v2.6.496 — 3D models: make and change parts

- [x] An app makes parts in the sizes people choose, with STEP and STL files
  to download. Each part is checked: its size, its holes, its thinnest
  wall, and that it is closed.
- [x] An app changes a model, and says its size and volume before and after.
  A cut that misses the part is an error.
- [x] People design by chat in an app: a model makes the part with
  SolidCraft, and the page shows it. Each chat's files are apart.
- [x] SolidCraft gets none of the app's keys.
- [x] The code for all of it is in the dev box's 3D skill.
  Spec: docs/specs/approved/hi_3d.md (release 2).

### v2.6.497 — 3D models: edit a part by hand

- [x] People edit a part in the app's page, with SolidCraft's own editor. hi
  serves it at `/__hi/cad/` on each app's address while SolidCraft is on.
- [x] hi downloads the editor (120 MB) with SolidCraft. A machine where it is
  on already gets the editor when hi is updated.
- [x] Each save makes a new version with its STEP file, size and volume. A
  design that links other files on the server is refused.
- [x] A step of a design that doesn't work is named. SolidCraft said nothing
  of it, so `changeModel` could give a part without it.
- [x] The editor can only reach the app's own address.
  Spec: docs/specs/approved/hi_3d.md (release 3).

### v2.6.498 — 3D models: click on a part and say what to change

- [x] People click on a hole in an uploaded STEP file and say "remove this".
  hi finds the exact faces, so the model doesn't search for them.
- [x] Each answer says what really changed, measured: the size, the holes
  and the volume. A model said "done" once when it was wrong.
- [x] `undo` takes back an answer. When an answer fails, the part stays as
  it was; before, half a change could stay.
- [x] The viewer gives the place people click on.
  Spec: docs/specs/approved/hi_3d.md (Chatting with an uploaded model).

### v2.6.499 — 3D models: a change in an assembly is always told

- [x] What changed is measured part by part, and names the part. In an
  assembly with one open surface, an answer could say "Nothing changed"
  after a hole was removed.
- [x] The 3D skill says to match an assembly's parts again after a change.
  Spec: docs/specs/approved/hi_3d.md (Chatting with an uploaded model).

### v2.6.500 — 3D models: the AI looks before and after a change

- [x] The chat about a part sends the AI a picture from where the person
  looks, and one from the same view after a change. The AI compares the two
  with what was asked before it answers. Measuring stays beside it.
- [x] "Left", "behind" and "on top" mean what the person sees. Before, a
  request from the back of a part changed the slot on the other side.
- [x] The AI can list the slots, vents and windows of a part, with all walls
  of each. So "remove the vents" works without a click.
- [x] The 3D skill prefers no model. It asks for one that reads pictures and
  calls tools, and leaves the choice to the user.
- [x] A busy model service is asked again, so a long answer isn't lost.
  Repeated text is paid at the lower price where the service has one.
  Spec: docs/specs/approved/hi_3d.md (Pictures before and after).

### v2.6.501 — The docs, the help, and the skills say what hi does today

- [x] The agents' skills are corrected where they were behind hi. One told
  agents to close a task when it ships; the task closes when its version is
  published. New in them: `hi dev patch`, who sets production's settings,
  and the three modes of the dev page.
- [x] The 3D skill has a table of 21 AI models that made the same change to
  a part: cost, time, and what went wrong. It prefers none.
- [x] hi's help and messages are corrected: `/hi <app>` commands, who
  matches the advisories, `hi app limit`, and `hi dev knowledge`.
- [x] The dev page no longer shows "Slack tokens: Missing". An app has no
  Slack tokens of its own. It also no longer promises a message in the
  channel that hi doesn't send.
- [x] The app template's role files are gone. No agent read them.
- [x] The roadmap has only what is left to do.

### v2.6.502 — The dev box's agents remember, together

- [x] The agents in an app's dev box share one memory: what someone decided
  and why, how a person wants things done, a trap of the box. Claude Code
  and Codex have the same notes, in every workspace.
- [x] A session starts with the notes' titles. The notes that match a
  message or a task come whole with it.
- [x] `hi dev memory` lists, shows, finds, keeps, and replaces notes. No
  model is used for it, so it costs only what an agent reads.
- [x] A note kept with `--always` holds for all work, such as a freeze: its
  title comes first in every session. A rule about the app itself also goes
  in the project's docs.
- [x] Claude Code's own memory is off in the box while hi's is on, and hi
  takes over the notes it had.
- [x] Tested against it on a real app. On one branch both are right every
  time. Between workspaces side by side, hi's was right in 9 of 9 and Claude
  Code's own in 3 of 9. They cost about the same.
- [x] `hi app dev <app> memory` shows the notes on the machine, and turns
  the memory `off` and `on`.
- [x] Claude Code has it from its next session after the update, and Codex
  after the dev box's next restart.
  Spec: docs/specs/approved/hi_app_dev_memory.md.

### v2.6.503 — A chat of the org's own

- [x] `hi server chat on` gives the org a chat at `chat.<domain>`. People
  sign in with Slack, and a **Chat** button is in the Slack app's Home tab.
- [x] Each person's chats are encrypted under their own six-digit PIN. The
  org can't open them. A recovery key of 24 words opens them when the PIN is
  forgotten.
- [x] A model selector with OpenRouter's models, the org's own, and other
  suppliers. When an own model is down, hi asks before a chat goes elsewhere.
- [x] A warning at $20 and a stop at $40 a month for each person, set in
  Server → Chat on the admin page or with `hi server chat limit`.
- [x] hi finds keys, passwords, and the org's own words before a message
  leaves the org.
- [x] Projects, files, web search with sources, memory, saved prompts, and
  pages that a model makes. An answer finishes with the page closed.
- [x] Code runs in a closed box without a network. Jobs run now or on a
  schedule, and Slack says when one is done.
- [x] Keys for people's own scripts, which end after a week.
- [x] `hi chat` has the same chats in a terminal.
- [x] IT sees who used what and what it cost, and each person sees what IT
  sees of them. Guide: hi5.sh/guide/chat.
  Spec: docs/specs/approved/hi_chat.md.

### v2.6.504 — A refused renewal takes no address down

- [x] When Let's Encrypt refuses to renew the domain's certificate, hi's
  addresses stay up with the one they have while it is valid. Before, they
  were down after the next restart.
- [x] The renewal works after `hi net domain --email` too. The new address
  is another account at Let's Encrypt, which may not replace the old
  account's certificate, so hi asks for a new one.
- [x] The Chat workflow compares the chat's page and not how it is
  compressed.

### v2.6.505 — The chat without a PIN

- [x] Chat has no PIN and no recovery key any more. People sign in as in
  hi's apps, or straight in with the **Chat** button in Slack.
- [x] The server encrypts everyone's chats, files and jobs with a key in its
  vault. The vault opens when the server starts, and Chat with it. While the
  vault is locked, Chat waits, as the apps do.
- [x] So whoever runs the server's machine can read chats. Another person
  can't, the admin page shows none, and a copied disk or backup without the
  vault's key holds none in the clear. The page says this before someone
  starts.
- [x] **Delete everything**, in Chat's settings, deletes all that a person
  has there.
- [x] When someone else signs in to Chat in the same browser, the tabs that
  are open start over, and save nothing for the wrong person.
- [x] `hi chat lock` is gone, since there is no PIN to forget.
- [x] Chats made with v2.6.503 or v2.6.504 can't be opened by this version.
  `hi server chat rm <email>` deletes them, and the person starts again.

### v2.6.506 — Chat reads the site you name, and shows its pictures

- [x] A site that a person names without `https://`, as `corp.example`, may
  be read, with every page on it. Before, the model had to say that the
  address wasn't in the message.
- [x] The model can bring a picture or a file from the web into the chat. It
  gets a list of the pictures on each page it reads.
- [x] A page that a model makes can show the chat's pictures: those a person
  put in, those from the web, and those that code made. A downloaded page
  has them in it.
- [x] When OpenRouter's models are missing, the model selector says why. The
  admin page says it beside the list and beside the key, and saving a list
  that nobody can see says so.
- [x] Fixed: a web page that leads to an address inside the network could
  end the chat's service while a model read it. It started again by itself,
  but the answers being written were lost.
- [x] Spec: docs/specs/approved/hi_chat_apps.md, release 0.

### v2.6.507 — Apps in the chat

- [x] Ask for a small app in Chat: a list, a register, a tool. The model
  shows a card with what it would have built, and nothing starts before
  **Build**. A coder builds it in a closed box, usually in two to six
  minutes, and it runs beside the chat. It keeps what you put in.
- [x] The first part shows while the coder goes on. **Follow** shows what it
  does, **Stop** ends it, and Slack says when it is ready, if you closed the
  page.
- [x] Changes go the same way, in the chat or with a click on a suggestion.
  The version you use stays until the new one runs. **Version** brings back
  an earlier one, with today's data or as it was then.
- [x] Each app has an address of its own, `<app>.chat-apps.<domain>`, which
  opens for its maker alone. It sleeps when nobody uses it.
- [x] An admin turns it on under **Chat** on the admin page, or with
  `hi server chat apps on`: for the server's admins first, or for everyone
  who has Chat. There an admin also says who pays each coder (OpenRouter, or
  a Claude or ChatGPT plan), which models people may choose, and the limits:
  $5 and 30 minutes a build to begin with.
- [x] OpenRouter's key is in no box: a build has a key of its own, which
  counts what it costs and ends with it.
- [x] In hi apps, the coder and the reviewer can be paid by OpenRouter for
  each call, with no plan: `hi app member <name> coder --provider openrouter`,
  or **Who pays** on the app's **Agents**.
- [x] Fixed in `hi agent` and `hi box`: an agent in a worktree could have
  git run a command on this machine, outside its box, when hi looked at what
  had changed. And links in an agent's home folder could make hi read files
  outside it. Update if agents work on code or pages that you don't trust.
- [x] `hi box` and `hi agent` have `--no-devcontainer`, to leave a
  repository's dev container aside.
- [x] Spec: docs/specs/approved/hi_chat_apps.md, release 1.

### v2.6.508 — An app from the chat becomes a hi app

- [x] **Promote**, in the menu of an app in Chat, makes it a hi app: with an
  address for others too, a Slack channel with a lead, a dev page, Stage and
  Production, backups, and the network and keys that an app in the chat
  doesn't have.
- [x] Its code goes along with every version, and what is in it, unless its
  person says no. Their chat doesn't. The version they used is the new app's
  v1.
- [x] Until the new app answers, the one in the chat is only stopped. If
  anything goes wrong, the new one is removed and the old one is back, with
  the reason.
- [x] The server's admins create it at once. Anyone else asks with the same
  form, and an admin answers **Create** or **No** in the server's ops channel
  in Slack. Who asked becomes the app's owner.
- [x] The app's old address leads to the new one, and its card in the chat
  has links to the app, its dev page and its channel. Chat keeps a stopped
  copy for 14 days.
- [x] The coder of an app is told what the chat's model looked up already, so
  it no longer doubts links that it can't open itself. A suggestion under an
  app needs nothing more than the click. The browser's Back stays in the app,
  and versions have names in plain words. This holds for new apps.
- [x] Spec: docs/specs/approved/hi_chat_apps.md, release 3.

### v2.6.509 — The chat's model works in your app

- [x] In Chat, the model can use the apps it had built: "find three more and
  put them in", "which are late?". It uses the app's own tools, as the person
  who has the app, and the chat shows each step.
- [x] **Undo** under such an answer puts back what was in the app before it.
  hi keeps the copies of the last three answers for a week, or until the next
  version.
- [x] **Point**, over an app: click a part of it and say what you want. The
  coder gets a picture and which part it is.
- [x] What goes wrong on an app's page is counted over it. A click shows what,
  and **Have it repaired** sends it to the coder with the app's log.
- [x] An app can reach sites on the web, each allowed by its person first. The
  card says what the app wants there, how old the site's name is and how many
  people use it. **Allowed sites** in the menu has the list. Its box still has no
  network: everything goes through hi's proxy.
- [x] An app from an earlier release gets tools for the model with its next
  change. The menu can shut the model out of an app.
- [x] Fixed in the dev page's **Point** too: the picture of a part with space
  around it was cut off.
- [x] Spec: docs/specs/approved/hi_chat_apps.md, release 2.

### v2.6.510 — Share an app from the chat with a link

- [x] **Share**, over an app in Chat, makes a link. Anyone with it can open the
  app, without signing in: they see and change what is in it.
- [x] Its person says how long the link works: an hour, a day, a week, 30 days,
  or without an end. Another end keeps the same link.
- [x] When the link is turned off or ends, everyone who came by it is out at
  once. It also ends when its person may not use Chat any more.
- [x] An app knows a guest from its person, so "guests can only look" is a
  change to ask for.
- [x] `hi server chat apps` and the admin page say how many apps are shared.
- [x] **Open in a tab** is in the menu over the app now.
- [x] Spec: docs/specs/approved/hi_chat_apps.md, release 4.

Fixed, after an independent review of v2.6.484 to v2.6.509:

- [x] A chat whose model was taken away went on with the first model there was,
  which could be one at OpenRouter. Now it waits until its person chooses
  another, on the page and in `hi chat`. On the page a newer model of the same
  maker may still take its place.
- [x] A model chosen for a chat stays chosen, when the page is just reading what
  other devices changed, when another chat is opened while a message is on its
  way, and when the chat is open in a terminal too.
- [x] `hi chat` goes on with a chat's own model, and no longer with the one
  chosen last. `--model` is for this time; `/model` changes the chat's.
- [x] An admin's **Create** or **No** in Slack counts only for the request it was
  asked with.
- [x] Promote takes every version along, also one that the coder has written
  anew since: `git show refs/hi/chat/3` in the app's repository.
- [x] After Undo, the answer that was undone can't put more in the app, and what
  it was just doing is ended.
- [x] Undo in one app no longer tells the model that another app was undone too.
- [x] The last three answers can be undone in an app with up to 500 MB. In a
  larger one the older copies go first, and the chat says which answer can't be
  undone any more. When a new version comes in the middle of an answer, that
  answer can't be undone.
- [x] An answer in `hi chat` keeps what you pointed at on the page, and leaves out
  what you had taken out of the chat.
- [x] The 3D chat looks at a part again after each correction, three times at
  most. When it didn't see the last one in a picture, it says so. Apps that have
  the 3D chat already get this when they copy the skill's files again.

### v2.6.511 — Promote asks who needs access

- [x] **Promote** in Chat asks who needs access to the new app: only its owner
  to begin with, everyone in its Slack channel, people and Slack groups chosen
  by name, or everyone in Slack but its guests. It has no default.
- [x] The new app asks people to sign in from its first day. Stage, which gets a
  copy of the data, is open only to those who work on the app.
- [x] The request in the server's ops channel says who needs access. That channel
  now also hears when an admin promotes an app of their own.
- [x] Every hi app can be opened to chosen people and Slack user groups: on the
  dev page under **Sign-in**, or with `hi app users <app> production chosen
  @sales,ann@example.com`. Someone who leaves the group is out within minutes.
- [x] Spec: docs/specs/approved/hi_app_users.md and hi_chat_apps.md.

### v2.6.512 — The Preview stays on the page you are on

- [x] **↻** in the dev page's Preview loads the page you are on again, with its
  whole address. It went to the start page before. Shift-click goes to the start
  page. A new version on the preview also stays on the page.
- [x] **↗** opens the page you are on in a new tab, not the start page.
- [x] The Preview's bar shows how wide the page is, in pixels, also while you
  drag the panel.
- [x] In a narrow panel **Publish** and **Merge** keep their words: the tools
  beside them go to a second row.
- [x] The year on the **Usage** page has all twelve months also on the last days
  of a month. On December 29 it had no February.

### v2.6.513 — Talk with a chat, and with the coder

- [x] **Talk**: the microphone at the top of Chat's side panel, and beside the theme
  on an app's dev page. You speak, a voice answers, and what you ask for goes in
  as a message that starts with "By voice". The chat's model or the coder does
  the work, as when you type.
- [x] **Show my screen** lets the voice see a tab, a window or the whole screen,
  also of another program. It can put a picture of it in the message.
- [x] The voice tells you when an answer is there, when the coder is done or asks
  something, and when an app was built. It waits until nobody speaks, and does it
  also while the talk is paused. Your microphone is off then.
- [x] It can't build, publish, promote or approve. What the org's own models
  answer isn't given to it.
- [x] An admin turns it on under **Server → Chat → Talk** or with
  `hi server talk on`: for the admins first, or for everyone. The page says before
  the first time that voice and screen go to Google through OpenRouter. hi keeps
  no sound and no pictures.
- [x] It costs about a dollar an hour. In Chat it counts in the person's month. On
  a dev page the app's OpenRouter key pays, up to $40 a month for each person.
- [x] The chat with a job's result has the job's name again. Since v2.6.510 it had
  none.
- [x] Spec: docs/specs/approved/hi_live.md, with what comes next: one set of
  tools for the whole page, for the voice and for other programs with a key.

### v2.6.514 — the voice reaches the whole page

- [x] **Talk** works for the whole page, not only for what is open. In Chat: every
  chat, project, job and app. On a dev page: every workspace, task, file, check
  and log. "How is the login page going?" "Start on task twelve in a workspace of
  its own." "Every Monday at eight, check the building rules."
- [x] You can say a name as you remember it. When two fit, the voice asks which
  one. A chat is also found by what was said in it.
- [x] It opens things on your screen: a chat, a workspace, a task, a file, a panel.
  What it starts or changes shows on the page at once.
- [x] To publish, put work on the preview, discard, roll back, delete, share,
  promote, or allow a website, it opens the question on the page. Nothing
  happens until you press the button.
- [x] A talk can start on a dev page with no workspace open.
- [x] The voice knows the date and the time where you are.
- [x] What looks like a key is taken out of what the voice gets, and files that keys
  are kept in, such as `.env`, stay closed to it. The words of the org's own
  models stay in the org, as before.
- [x] The page says once more what goes to Google through OpenRouter: also what the
  voice looks up for you, such as chats, tasks, code and logs.
- [x] The nine tools behind it have the same names in Chat and on a dev page. They go
  through the page's own checks, as the person. Next, other programs get them,
  with a key: docs/specs/approved/hi_live.md.

### v2.6.515 — other programs, with a key

- [x] **Connect a program**: Claude Code, Codex, or another program on your own
  computer that speaks MCP can use Chat and an app's dev page for you, also when
  the page is closed. In Chat it is under **Settings → Programs**, on a dev page
  under **Keys → Programs**. The page shows the key once, with the line to paste.
- [x] It has the same nine tools as the voice: look, open, start, tell, news, answer,
  stop, change, ask_for. Each of its messages begins with its name: "From Claude
  Code:".
- [x] You choose if it works or only looks, if it reaches everything or one chat or
  workspace, and how long the key works: from an hour to until you end it.
- [x] It can't publish, delete, share, promote, discard or approve. It asks you: a
  card comes on the page, or a message in Slack when nobody looks. You press the
  button, and the program hears what came of it.
- [x] What it reads leaves hi, and the page says so. What only the org's own models
  read stays, keys are taken out, and what the org's rules want you to look at isn't
  sent.
- [x] A key ends with your own access. An admin sees whose programs have a key to
  Chat.
- [x] `hi chat` in a terminal: a chat in a project now gets the project's
  instructions and files, as on the page.
- [x] A sign-in link that you open in a tab with Chat works. Before, nothing happened
  when the tab was on the first page.

### v2.6.516 — Talk's first question, on a solid ground

- [x] On a dev page in the Orca theme, the text of the page showed through the
  question that Talk asks the first time, and through its bar. Both are solid now, in
  every theme. So is the copy button on a block of code.

### v2.6.517 — the voice comes back after a video

- [x] On an iPad or an iPhone, a video in another app takes the sound from Talk. The
  voice stayed silent, also when the video had stopped. Now the bar says that another
  app has the sound, and the voice comes back when the system says that it is free.
- [x] **Take it back** takes it at once, and stops the other app. Both at the same time
  can't be had there: the system gives the sound to one app. On a computer both
  play.
- [x] A microphone that was silenced with it is opened again.
- [x] On a dev page, your answer to a question that the voice had opened gave an error,
  and the voice didn't hear of it. That was new in v2.6.515.

### v2.6.518 — show the voice a window or the whole screen

- [x] **Show my screen** in Chrome on a computer offers every tab, every window and the
  whole screen, as a video call does. Before, Chrome offered only the tab with the
  page.

### v2.6.519 — the voice uses the app

- [x] **Talk clicks and types in the app itself**: the one beside the chat, and the
  preview on a dev page. It clicks, types, chooses, drags, scrolls and opens pages.
  "Add a drill for Bo, press Remind them, and tell me if it works." Before, it passed
  that on to a model that couldn't do it.
- [x] It tells you what came of each step: what is new on the page, that nothing
  changed, or which error came. Say yes, and the coder hears it too.
- [x] An arrow shows where it clicks. Your own click or key stops it.
- [x] It reaches the app and nothing around it. Allow, Publish, Delete, Share and
  Promote stay your press. Production is only read.
- [x] **Undo what the voice did**, in the menu of an app in Chat, puts the app's data
  back as it was before.
- [x] It asks first before it deletes, sends or pays for something in the app, if you
  didn't ask for just that. It types no passwords or card numbers, and can't choose a
  file on your computer.
- [x] The text in the app goes to Google when the voice reads it. Talk's first question
  says so, and comes once more. An app of a chat with the org's own model is only
  read while you show your screen.
- [x] When you say "stop", the voice stops the coder, and the steps it still had to
  take in the app. Before, it often only said so.
- [x] **Go on** was lost when news came in the same moment, and the talk stayed paused.

### v2.6.520 — what needs your answer comes up in front of you

- [x] **An app's request for a site comes up by itself**, in front of the page. So do a
  question of the coder, a new app to build, and what another program asks you for.
  Before, they were on the app's card or in a corner, and easy to miss.
- [x] The dev page does the same: a site that the dev box asks for (for owners), a
  question of the open workspace's coder, and what another program asks for.
- [x] **Later** puts it off. It stays on its card, and doesn't come up again. A key or
  a click that was meant for the page answers nothing.
- [x] **The voice presses when you say so**: Allow, Publish, Delete, Build, Later. It
  tells you what the page asks first. Before, only your own press did it.
- [x] hi lets the voice press only when you have spoken since the question came up. So
  "publish it" opens the question, and one more "yes" publishes. A text on a page or in
  an app can't make it press.
- [x] Other programs with a key still can't press. They ask you, as before.
- [x] Talk's first question says that the voice can press, and comes once more. The
  talk's own bar is in the question while one is open, so you can still pause or end it.
- [x] An app's request for a site was missing from the list of apps. So **Allowed
  sites**, opened by the voice or a program, said that nothing was asked for.
- [x] An app that answers `/mcp` with a web page has no tools. hi took it for a broken
  one, and tried again and again.

### v2.6.521 — the voice changes sign-in and users

- [x] **On a dev page, an owner can have the voice change who gets in**: "only the Slack
  channel on Stage", "let Anna Berg open production too". And who works on the app:
  "make Bo a developer". Before, it couldn't, and didn't say why.
- [x] **Each of these changes comes up in front of the page first**, with what it is now
  and what it becomes. Say yes, or press **Change it**. Nothing changes before that.
- [x] This question is only for what the voice changes. In the panels themselves your
  own clicks work as before.
- [x] A name that only sounds like somebody's isn't taken: the voice asks who you mean.
- [x] The voice tells who may open the app and who works on it, and opens the
  **Sign-in** and **Knowledge** panels. Those two were missing from its list.
- [x] When it can't do something, such as change a key or a limit, it says so and opens
  the place where you do it.
- [x] Other programs with a key neither see nor ask for who gets in.
- [x] Talk's first question on a page comes once more: it now says that these names go
  to the voice's maker when it looks them up.

### v2.6.522 — Chat's empty page

- [x] An empty chat greets with “Ask, and it shall be given you; seek, and ye shall
  find; knock, and it shall be opened unto you.” It was “What do you want to know”.
- [x] The line about models' mistakes under the input box is gone.

### v2.6.523 — the voice hears what a form still needs

- [x] **The voice said that it pressed Create, and nothing happened.** "Who needs
  access?" had no answer yet, and the browser says so only on the screen. Now the voice
  hears what is still needed, asks you, and presses again. It is so in every question
  that hi's pages ask.
- [x] The voice hears that a button is greyed out. Before, it heard that there was no
  such button.
- [x] **Make it a hi app**, opened while the coder still works on the app: it says so,
  and Create works when the coder is done. Before, you had to close it and open it again.
- [x] New apps from the web templates get ws 8.23.4, a part of their tests. The one
  before has four known ways to make it hang or run out of memory.

### v2.6.524 — another program can send a picture along

- [x] **A program with a key can send a picture with what it passes on**, such as the
  window you have in front of you. Before, only hi's own voice could, and a coder that
  heard "this button is too close to the edge" from another program had to guess which.
- [x] The coder on a dev page finds the picture with the message, as when you attach one
  yourself. In a chat its model sees it, and the chat keeps it.
- [x] When a chat's model reads no pictures, it gets the words, and the program hears that
  the picture isn't with them.
- [x] hi takes a JPEG or PNG of at most 700 KB. With another file, nothing is passed on,
  and the program hears why.
- [x] The program has to be made for it. For Claude Code, Codex and others that have a key
  now, nothing changes.

### v2.6.525 — AI in the chat's apps

- [x] **An app in the chat can use AI models**, every one that OpenRouter has: it reads
  words aloud, makes pictures, answers, translates, writes down a recording. Before,
  an app had no models.
- [x] **What is the same each time is made once, while the app is built**, and kept in the
  app. An app that reads its words aloud costs cents to build, and nothing when it
  is used. It works on every device, also where the device has no voice for the language.
- [x] **What costs money while you use the app needs your yes.** The card, or a question
  that comes up, says what for, about what each use costs, and where it stops: $5 a
  month for each app, until you say another sum. It is paid from your month in Chat.
- [x] **AI in this app**, in the app's menu: what it cost this month by model, its limit, and
  a way to turn it off. A build's card says what it made with AI, also on a plan.
- [x] **A box in the chat when a limit is near, and when it is reached**: an app's, a build's
  and your own. Slack tells you too. The rest of the app goes on working.
- [x] The apps have no key. A model can't be told to fetch from a site the app may not reach,
  and only companies that don't keep what they get are asked.
- [x] For admins: `hi server chat apps ai on|off`, and `limit ai <dollars>`; both are under
  Server → Chat → Apps too.

### v2.6.526 — agencies: an organisation of agents that works day and night

- [x] **`hi server agency on`** gives the server a page at `agencies.<domain>`, for as
  many agencies as you want. An agency is an organisation of AI agents with a job: watch
  the competitors, find a supplier before February, write a report each Friday. It can
  look after a hi app, but it doesn't need one. It is off until an admin turns it on.
- [x] **You say what it is for, and the Builder proposes the organisation**: the roles, what
  each may do, and about what a month costs. Nothing changes until you take it over.
- [x] **A rehearsal first.** The roles work as on a real day, and nothing leaves. An agency
  can't start before somebody has read the result of one.
- [x] **A role wakes at a time, or when there is work for it.** It works in a closed box, and
  then it is gone. It has Hermes, a memory (Hindsight), files of its own, and may write
  programs. If you allow it, it gives large pieces to Claude Code or Codex.
- [x] **On your own models or OpenRouter's**, for each role. An agency can be kept to your
  own models only.
- [x] **What others would notice needs your yes.** You see the exact text, and say yes, no,
  or change it. A Slack message tells you that something waits.
- [x] **You set the rules for approvals on the page**: who is asked for what, each time or
  only above a number of times or an amount, for how long, by one person or two, with a
  press or in writing. hi can't pay by itself yet, so a person still pays.
- [x] **Work with words from outside is marked**, such as from a web page. It always asks,
  until a rule says that it doesn't have to.
- [x] **Limits from the start:** $50 a month for an agency, $5 for an item, $2 and 30 minutes
  for a run. At a limit the work waits.
- [x] **Work that you corrected becomes a case.** After you change a role, run the cases
  again and compare.
- [x] `hi agency` on the server's machine lists them, shows one, and gives a role work. A yes
  and the rules are on the page only.
- [x] Not there yet: email, the phone, a computer with a browser, other services, payments.
- [x] The server's backup has the agencies and their memory in it.

### v2.6.527 — skills of your own in the dev box, for Claude Code and Codex

- [x] **Owners can ask for a skill in the Chat**: "add the skills frontend-design and
  ui-ux-pro-max". The agent shows what each one is, who made it and its license, and adds
  it after a yes. Before, the agents didn't know that they could, and sent people to
  Claude Code's own plugin command.
- [x] **Claude Code and Codex both get it**, also Anthropic's official skills and the skills
  in the official Claude plugins. It needs no admin and no restart, and it stays when the
  box restarts. The agents learn it from a new skill, `hi-dev-skills`.
- [x] Fixed: `hi skill add` with a link to a branch, such as `…/tree/main/…`, could take
  another branch whose name ends the same, such as `someone/main`. Now it takes the one
  with exactly that name.
- [x] Fixed: for a tag with a message, `hi skill` recorded the tag's ID. Now it records the
  commit.
- [x] Fixed: a skill with Python scripts counted as changed after its first use, and
  `hi skill update` skipped it.
