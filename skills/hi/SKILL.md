---
name: hi
description: Use the hi CLI to run work on rented remote machines (Google Colab, Hugging Face Jobs, RunPod, Shadeform): run a script or container on a GPU, start an SSH-able GPU box, forward ports, serve a GGUF model with an OpenAI-compatible API, check what is running, and stop it. Also covers your team's private Hugging Face datasets, models, and buckets through your hi server (hi data, and --data on runs and boxes), sharing a local service on a temporary public address (hi net expose), handing a task to another coding agent (hi agent), new projects from templates (hi init), workstation setup (hi install, hi verify strix), NetBird (hi net), and apps in Slack (hi app, hi dev). Use when the user wants to train, evaluate, or test on a GPU they do not have locally, try or serve an LLM remotely, see or stop remote compute, get your team's data or models, show a local web app or receive a webhook, get a second opinion from another agent, or set up a hi5 machine. Not for cloud infrastructure management.
---

# hi

`hi` is the hi5 command-line tool. Its `hi compute` commands rent remote
machines from Colab, Hugging Face, RunPod, or Shadeform with the same commands
on all of them, and give them back. `hi init` starts new projects from
templates. On a machine that joined your hi server (`hi server`), `hi data` gets the
team's private Hugging Face data without a token of your own. `hi net expose`
puts a service on this machine on a temporary public address. `hi agent`
hands a task to Claude Code, Codex, Hermes, or Antigravity in a box and returns its report. Run
`hi compute help`, `hi data help`, `hi net expose help`, or `hi agent help`
for the full reference; the user-facing guide is at https://hi5.sh/guide/
if the user needs step-by-step instructions.

## Rules

Remote compute costs money (US dollars on Hugging Face, prepaid compute units
on Colab). Follow these rules every time:

1. **Ask before spending.** Before any `hi compute run`, `up`, or `serve` on
   paid hardware, tell the user the provider, hardware, price per hour, and
   maximum lifetime, and get their explicit yes. Show them the plan with
   `--dry-run` first. Only then add `--yes`, which you need because you have no
   terminal for hi's own confirmation prompt. Never add `--yes` on your own
   judgement.
2. **Always set `--max`.** Choose the shortest lifetime that fits the task
   (for example `--max 30m` for a quick test; a bare number is hours). hi
   stops every machine at `--max` (on Colab, from a process on this
   computer, which must stay on); the defaults are 4h for instances and 1h
   for runs. Never use `--max none` (no limit) unless the user asks for it
   explicitly.
3. **Clean up.** When you are done with a machine you started, stop it with
   `hi compute stop <name>`, then check `hi compute ls` shows nothing left
   running that you started. Never stop machines you did not start without
   asking.
4. **Keep secrets secret.** Pass credentials with `--secret NAME` (Hugging Face
   encrypts them), never with `--env`, and never print tokens or put them in
   commands, files, or logs. **Never put any token, password, key, or
   sensitive data on a RunPod Community Cloud machine** (hardware ending in
   `@community`): it is a third-party host. Use Community only for public
   code and data, and only when the user chose it.
5. **Ask before system changes.** `hi install`, `hi adduser`, and `hi net` need
   sudo and change the machine. Only run them when the user asks. The same
   for adding or updating skills (`hi skill add`, `hi skill update`).
   (`hi net expose` needs no sudo but has its own rules below.)
6. **Managed compute waits for a person.** When `hi compute providers` says a
   provider is `managed by` a server, starting there sends a request that
   someone else approves. Rules 1 and 2 still apply. Never run
   `hi server approve` or `hi server deny`, and never retry a denied request
   with other hardware or another name to get around the decision.

## Choosing a provider and hardware

```sh
hi compute providers                 # which providers are signed in
hi compute hardware                  # names, memory, and prices for each provider
hi compute hardware --on hf
```

Hardware names are the provider's own: Colab uses `cpu`, `T4`, `L4`, `G4`
(96 GB), `A100`, `H100`; Hugging Face uses flavors such as `cpu-basic`,
`t4-small`, `a10g-small`, `l40sx1`, `a100-large`, `rtx-pro-6000` (96 GB);
RunPod uses short GPU names such as `rtx-4090` and `a100-pcie` (see
`hi compute hardware --on runpod`). RunPod supports `up`, `ssh`, `tunnel`,
and `stop`, but not `run`. Shadeform rents virtual machines from many clouds:
`h100` is the cheapest free H100 on any of them, `h100@lambdalabs` pins a
cloud, and like RunPod it supports `up`, `ssh`, `tunnel`, and `stop` but not
`run`. Its machines boot in 3-8 minutes.
When several providers are signed in, the hardware name picks the provider;
otherwise pass `--on colab`, `--on hf`, `--on runpod`, or `--on shadeform`.

`hi compute billing` shows which Hugging Face account pays (the user's own if
it can pay, otherwise their only organization that can) and the Colab
compute-unit balance. The start line of every paid command names the payer,
as in `($1.00/h, billed to acme)`; include it when you ask the user.
Changing the saved payer with `hi compute billing ACCOUNT` is the user's
decision.

If a provider is not ready, tell the user the fix rather than working around
it: `hi login hf`, `hi login colab`, or `hi install`.

## Run something to completion

Best for training, evaluation, batch jobs, and quick experiments. Logs stream
until the run ends, and `hi` exits with the run's own exit code.

```sh
# A uv script (PEP 723 inline dependencies are installed remotely)
hi compute run --gpu a10g-small --max 1h --dry-run train.py -- --epochs 3
hi compute run --gpu a10g-small --max 1h --yes train.py -- --epochs 3

# A container image and command (Hugging Face)
hi compute run --on hf --max 10m --yes python:3.12 -- python -c 'print(1)'

# Long runs: detach, then follow or wait (Hugging Face)
hi compute run --gpu a10g-small --max 4h --detach --name sweep --yes train.py
hi compute logs sweep --follow
hi compute wait sweep
```

Colab runs Python scripts only, cannot detach, and has no secret store.
Hugging Face scripts are limited to 96 KB; larger code belongs in an image or
a URL.

## Use an interactive machine

```sh
hi compute up --gpu T4 --name box --max 2h --yes
hi compute ssh box -- nvidia-smi           # run one command; omit it for a shell
hi compute tunnel box 8000                 # remote port 8000 on 127.0.0.1:8000
hi compute status box
hi compute stop box
```

`tunnel` runs in the foreground until interrupted, so start it in the
background if you need to keep working, and stop it when done. On Colab, port
8080 belongs to Colab and cannot be tunnelled. Hugging Face SSH needs the
user's public key registered at https://huggingface.co/settings/keys.

## Serve a model

`hi serve llm` runs llama.cpp with a GGUF model, on a rented machine or with
`--on local` on this machine's GPU (a Strix Halo), and waits until it
answers. `hi compute serve` is the same command under its old name.

```sh
hi serve llm --on colab --max 1h --yes qwen3.8-flash-next        # tested recipe, Colab G4
hi serve llm --on hf --gpu t4-small --quant Q4_K_M --max 30m --yes unsloth/Qwen3-0.6B-GGUF
hi serve llm --on local --yes qwen3.8-flash-next                # this machine: http://127.0.0.1:8080/v1
hi serve ls                                                      # what you serve, and each API
hi serve logs <name> --follow                                    # build, download, server
hi serve stop <name>
```

- On this machine, run `hi serve detect` first: it names what's missing
  and the `hi install` that adds it. The model must fit in the memory
  apps leave; hi refuses it otherwise, and `--yes` doesn't override that.
  The backend follows the GPU (ROCm on AMD, CUDA on NVIDIA); `--backend
  vulkan` or `--backend cpu` only when the user asks, and the CPU only
  for a recipe with a CPU profile.
  A local server keeps running until `hi serve stop`, which keeps it for
  `hi serve start`; `hi serve rm` forgets it. Don't stop or remove one you
  didn't start.
- `--share` also publishes a local server on the NetBird address with a
  key; `hi serve key <name>` prints it. It is a secret: never print it or
  put it in a file or message unless the user asks to hand it over.
  `--org` asks the server to serve it as `local/<name>` through
  `hi server ai` once an admin approves; `hi serve status <name>` says whether
  it is approved. Only share when the user asks to.

- On Colab, `serve` then tunnels the API to `http://127.0.0.1:8080/v1` and
  stays in the foreground.
- On Hugging Face, it prints an HTTPS URL such as
  `https://<job>--8000.hf.jobs/v1` and returns. Requests need the user's
  Hugging Face token as the API key; read it from `$HF_TOKEN` or the token
  file inside the program that calls the API, and never print it.

Use any OpenAI-compatible client with the printed base URL and model name.
Stop the machine when finished.

## Managed compute (your hi server)

If the user's machine has joined a hi server (`hi server status` says so),
the providers it manages need an approval, a reason, and a time limit. Colab
and other providers still use the user's own sign-in.

```sh
hi compute up --on runpod --gpu rtx-4090 --max 1h --reason "eval of the new tokenizer" --yes --no-wait
# prints the request ID, such as r-9b41e0, and exits with status 3 (pending)
hi compute requests r-9b41e0 --wait --timeout 10m
```

1. Write `--reason` as one line the approvers will understand.
2. Use `--no-wait`, tell the user the request ID and that it waits for
   approval, then wait with `hi compute requests <id> --wait --timeout 10m`.
3. Exit status 0 means it is running; carry on as with any instance. Status 3
   means it is still pending: tell the user and check again later. Status 4
   means it was denied: tell the user the approver's reason and stop there.
4. `--json` on `hi compute requests` gives the request in a form you can
   read.
5. If a machine needs longer, ask with
   `hi compute extend <name> 1h --reason "..." --no-wait`; it needs approval
   like a start. Never start a second machine to get around a limit.
6. A `Warning: This month: … Over … budget` line means the user is over
   budget. Tell the user; the request still goes to a person.

Stopping never needs approval, and you can stop only the user's own
machines.

## Your team's data (hi data)

On a machine that joined your hi server, your team's private Hugging Face
datasets, models, and buckets come through `hi data`. Never look for, ask
for, or use a Hugging Face token for them: the server keeps it, and `hf`
runs without one.

```sh
hi data ls --json                    # what the user may download: kind, id, size, updated
hi data ls acme --kind dataset    # one organization, one kind
hi data info acme/bars-1d         # size, file count, and the largest files
hi data get acme/bars-1d          # into ./data/bars-1d with hf
hi data get acme/fdb --include 'runs/*' --to data/fdb-runs
```

1. Check the size with `hi data info` before a download, and tell the user
   before anything over a few GB. Use `--include` to fetch only what the
   task needs.
2. Put `dataset:`, `model:`, or `bucket:` in front when a name is more than
   one kind; the error says which.
3. A "may not read" error is your team's policy: tell the user, and don't
   try another way to reach the data.
4. If `hf` is missing, `pip install -U huggingface_hub` installs it.
5. In a project, `hi data get` records what it fetched, at which commit, in
   `.hi5/data.json`; keep that file in the commit that uses the data.
   `hi data get` with no name fetches everything recorded.
6. For code that reads the data itself (`load_dataset`, `from_pretrained`,
   `hf://` paths in pandas), run it with `hi data run -- <command>`
   instead of downloading first. Don't set `HF_TOKEN` yourself.
7. For a `hi compute run` script that needs your team's data, add
   `--data <org>/<name>[/<folder or pattern>]`; it lands in `data/<name>`
   on the instance. Never send a Hugging Face token with `--secret` for
   it. On Hugging Face Jobs the script can also read those repositories
   itself (`load_dataset`, `hf_hub_download`); hi sets `HF_ENDPOINT` and
   `HF_TOKEN` in the job. On Hugging Face Jobs, narrow large repositories with a pattern; if
   hi says files kept in git make the job too large, leave them out or
   use Colab.
8. For a RunPod or Shadeform machine from `hi compute up` that needs the
   team's data, add `--data <org>/<name>` (repeatable). Its shells then
   have `HF_ENDPOINT` and `HF_TOKEN` for those repositories until `--max`,
   so `hf download` and `load_dataset` work over `hi compute ssh` (on
   RunPod, install them in a venv first: `python3 -m venv ~/venv`). Never
   copy a token onto a machine yourself, and never use it on Community
   Cloud (hi refuses).
9. Inside a hi box (`$HI_BOX` is set), `HF_ENDPOINT` and a placeholder
   `HF_TOKEN` are already set when the box was started with `--data`; hi's
   proxy outside the box adds the real token. Use `hf` or Python directly:

   ```sh
   hf download --repo-type dataset acme/bars-1d --include "data/2025-*" --local-dir data/bars-1d
   python -c 'from datasets import load_dataset; print(load_dataset("acme/bars-1d", split="train"))'
   ```

   Without `HF_ENDPOINT`, the box was started without `--data`: stop and
   say so (in a `hi agent` task, in your report), so the user can run it
   again with `--data`; don't look for a token anywhere else. A 401 or 403
   means the user may not read that repository: name it rather than try
   other names. Keep downloads in the working folder's `data/`, out of
   git, and mention their size.

## Share a local service (hi net expose)

`hi net expose <port>` puts a service on this machine on a temporary public
HTTPS address through NetBird. It puts the user's service on the internet,
so:

1. Ask the user first, and say what will be reachable and by whom.
2. Keep the default password unless the user agrees otherwise. Use
   `--public` (anyone with the address) only with the user's explicit yes,
   for example for a webhook sender that can't pass a login page.
3. Keep `--max` short (`--max 30m`); the default is 1 hour.
4. Use `--detach --json`, give the user the address (and the password),
   and `hi net expose stop <name>` when the task is done; check
   `hi net expose ls` shows nothing you started.
5. When only colleagues need it, prefer `--vpn` (no public address, only
   devices on the NetBird network) or `--allow-ip <their address>`.
   Stop what you started by its name. `hi net expose stop --all` also stops
   what the user or another agent put up; an app's own addresses keep
   running.

```sh
hi net expose 3000 --max 30m --detach --json
hi net expose ls
hi net expose stop <name>
```

If it says Peer Expose isn't enabled, a NetBird admin must turn it on in
the NetBird dashboard (Settings > Clients); tell the user.

## The org's chat (hi server chat, hi chat)

`hi server chat` is a chat for the whole org at `chat.<domain>`, with the
chats encrypted on the server. Turning it on, its limits
and its models are for the server's admins, so say which command they run
and don't run it yourself. `hi chat "<question>"` asks it in a terminal that
its person connected (`hi chat connect <address>`). It then has
all their chats: use it only when they ask, and not in scripts. A
script uses a key from the chat's Settings → Keys with
`https://chat.<domain>/v1`, an OpenAI-compatible API. Read more:
`hi server chat help`, `hi chat --help`. A message that starts with "By
voice:" was spoken (`hi server talk`): a word in it can be misheard, so ask
when it makes no sense. One that starts with "From <name>:" was sent by a
person's own program with a key (Settings → Programs in the chat, Keys →
Programs on a dev page), for that person.

## Agencies (hi server agency, hi agency)

`hi server agency` hosts organisations of AI agents that do work day and
night, at `agencies.<domain>`. Turning it on, and its limits, are for the
server's admins: say which command they run. On the server's machine,
`hi agency` lists them, `hi agency show <name>` says what a role does now and
what waits, and `hi agency try <name> --role <role> "<text>"` has a role work
with nothing leaving. Use `tell`, `pause`, `end` and `rm` only when the user
asks. A yes, and the rules for what needs one, are given on the page by a
person: never try to do that for them. Read more: `hi agency help`.

## Hand a task to another agent (hi agent)

`hi agent` runs Claude Code, Codex, Hermes, or Antigravity on a task in a box, without permission
prompts, on a new branch, and waits for one report with the same fields for
every agent. Use it when another agent adds something you can't: a second
opinion from another vendor (for example Codex reviewing your change), or a
long or risky task the user wants run in a box. Don't use it to split your
own task into pieces: your own subagents do that better, because they share
what you know. Each run costs the other agent's tokens, so ask the user
first unless they asked for it.

```sh
hi agent codex --json "review the diff between main and this branch; don't change files"
hi agent claude --json --detach "<task>"    # returns at once
hi agent wait <name> --json                 # the report when it's done
hi agent codex --json brief.md              # a long task: write it to a .md file
hi agent claude --model sonnet --json "<task>"   # another model; default: the user's own, else opus
hi agent hermes --json "<task>"             # Hermes Agent on the user's OpenRouter model
hi agent claude --json --bundle web --network open "<task>"   # skills and tools for browsing
```

`--bundle` (see `hi bundle ls`) gives the agent skills and the tools they
need, for work that isn't code: `web` (a browser, needs `--network open`),
`office` (Word, Excel, PowerPoint, PDF), and `data` (DuckDB and charts;
add `--allow extensions.duckdb.org`). Without a terminal, hi refuses a
bundle whose network the flags don't allow, and names the flag; ask the
user before adding `--network open`. A project's `devcontainer.json` can
list bundles under `customizations.hi.bundles`; `--bundle` adds to them.
In a `web` box, before a full-page screenshot scroll to the bottom and
back so lazy images load, then open the PNG to check it.

### Images, media, documents, and research (hi agent agy)

`hi agent agy` is Google's Antigravity, on the user's Google AI plan. Use it
when the work needs something you can't make yourself, such as images and
game assets, a logo or icons, speech, music, or a short video, what a PDF,
recording, or video says, a transcript, or a question researched on the
web. It makes the files in the folder it runs in; you put them into the
project. Images and web search are on the plan; speech, music, video,
transcripts, and deep research use `gemini-api` in its box, billed per call
to the user's Gemini API key when they stored one (`hi agent token
gemini`). Ask the user before each run, with what it may cost: video,
music, and deep research cost the most.

```sh
mkdir -p /tmp/assets && cd /tmp/assets     # outside git it works in place
hi agent agy --json "12 card images, 512x512, transparent PNG, named <suit>-<rank>.png"
```

Say exactly what you want (how many, sizes, formats, style, names), and
copy in the files it needs. It's for building: when the app itself should
read PDFs or make pictures for its users, the app calls a model at run time.
If agy isn't installed or signed in, tell the user: `hi install agy`, then
`agy` once to sign in.

For a task where attempts vary and a check can tell them apart, `hi agent
best-of` runs it in several boxes at once and ranks them. It costs n times
the tokens, so start with 3 and only after the user agreed to the cost:

```sh
hi agent best-of 3 --agents claude,codex --check "pytest -q" --yes --json "<task>"
hi agent best-of show <run> --json     # the table again; --detach returns at once
```

For a number to improve over many tries (a benchmark, a loss), rounds keep
only gains: `--score "<command>" --lower` (or `--higher`) with
`--rounds 10` and `--edit <files>`. hi commits each gain to
`best-of/<run>/best`; the run goes on in the background, so use
`hi agent best-of show <run> --json` to follow it and
`hi agent best-of stop <run>` to end it. Rounds multiply the cost: agree on
`--rounds` or `--budget` with the user first. `--then "<command>"` runs a
command on this machine when the rounds end, for any reason.
`--validate "<command>" --validate-data <dir outside the project>` (needs
`--edit`) keeps a gain only if it also holds on data agents never see: hi
runs the command after each round in a container without network or
`.git`, and a winner whose number is lower than the highest so far by more than
`--validate-slack` (default 0) is `rejected`. The templates' `make loop`
passes these. `--folds <n> --fold "<command>"` (with `--fold-every <k>` or
`--patience`) walks that window forward: between folds hi runs the command on
this machine, commits the new data to the gains' branch, and measures the
best again on it; a fold's shorter window needs a larger `--validate-slack`.
Inside a run's box, never look for that data or its numbers.

hi runs the check in each box after its agent ends; `best` is the first
box that passed, changed something, and whose agent finished. Read its
diff (`hi box diff <box>`) and let the user choose before
`hi agent best-of keep <run> <box> --yes`, which removes the other boxes.

`hi agent review` has agents read a whole repository and checks each
finding; it changes nothing. `hi agent brainstorm "<question>"` asks
several agents the same question and compiles one proposal. Both run
several agents, so agree on the cost (`--budget`) with the user first.

The report's `status` is `done` or `failed` (exit 1), `text` is the agent's
final message, `report` its own summary (`complete`, `partial`, or
`blocked`, with `follow_ups`), and `changed_files` comes from git, or,
in a folder without git where the agent works in place, from the folder. The work
is on `branch` in this repository: read it with `hi box diff <name>` before
merging, and tell the user. Remove boxes you started with
`hi box rm <name>` once the user has what they need. Inside a box
(`$HI_BOX` is set), `hi agent` isn't available.

## Check and clean up

```sh
hi compute ls           # everything running, when it stops, and the Colab balance
hi compute stop <name>
```

Always pass the name to `stop`: without one it opens an interactive picker,
which needs a terminal. `ls` also stops instances past their limit. Names can be given as `name` or
`provider/name`, such as `hf/6ab97c...`.

## Troubleshooting

| Message                                       | Meaning and fix                                                    |
|-----------------------------------------------|--------------------------------------------------------------------|
| `confirmation needed; rerun with --yes`       | Paid hardware: get the user's yes, then add `--yes`.               |
| `Hugging Face Jobs need pre-paid credits`     | Tell the user; `hi compute billing` shows which account can pay.   |
| `several providers are ready`                 | Add `--on colab` or `--on hf`, or a provider-specific `--gpu`.     |
| `Permission denied (publickey)` on Hugging Face | The SSH key is not registered on the Hub account.                |
| `unknown ... hardware`                        | Use a name from `hi compute hardware`.                             |
| A `serve` step failed                         | `hi serve logs <name>` shows the build, download, and server logs. |
| `approvers need a reason`                     | Managed provider: add `--reason "..."`.                            |
| `... is waiting for approval` (exit 3)        | Tell the user; check with `hi compute requests <id> --wait`.       |
| `... was denied by ...` (exit 4)              | Tell the user the reason; do not retry around it.                  |
| `can't reach the server` (older hi: `the org server`) | Managed providers are unavailable; tell the user. Do not use another key. |

## Start a project

`hi init` creates a repository from a template: `make check`, `AGENTS.md`
rules, Claude Code settings, this skill, and CI.

```sh
hi init --list                               # templates and where they come from
hi init python pricing-tools --dry-run       # every file and command, nothing written
hi init python pricing-tools --yes           # after the user agreed to the plan
```

Other templates: `web`, `webapp`, `service`, `pipeline`, `ml`, and your team's private
ones on a connected device. `autoresearch-ml`, and private research
templates built on `autoresearch-base`, are for `hi agent best-of` rounds:
after `hi init`, `make data`, `make score`, and a commit, `make loop` starts
them (ask about the cost first). A private template's own README says what
else it has. `hi init --update --dry-run` shows how a project
differs from the current templates, and `hi init --update` applies it; if it
writes `docs/upgrades/<version>.md`, apply what fits from it, run
`make check`, and delete the file. `hi init --adopt <template>` brings an
existing repository under a template without touching its code.

Only create, update, or adopt a project when the user asks for it, and show
them the `--dry-run` plan first. Never use `--force` unless they ask: it
overwrites their hand edits. `hi init` never overwrites a file with other content;
if it lists conflicts, tell the user instead of moving their files. In a
project made by `hi init`, run `make check` before saying a change is done,
and follow its `AGENTS.md`.

## Add skills (hi skill)

`hi skill` installs skills like this one from skills.sh and git
repositories, at a recorded commit, into `.agents/skills` (linked from
`.claude/skills`) and `skills-lock.json`.

```sh
hi skill find pdf                         # skills.sh: installs, ✓ for the tool's maker, audits
hi skill show anthropics/skills/pdf       # description, license, scripts, audits; installs nothing
hi skill add anthropics/skills/pdf --yes  # after the user agreed
hi skill ls                               # installed skills and their commits
hi skill update --check                   # newer commits; exits 1 if there are any
```

Only add, update, or remove skills when the user asks, and show them
`hi skill show` first: a skill is instructions from someone else that
agents follow, often with scripts. Never pass `--accept-risk` or `--force`
on your own; if an audit rates a skill `high` or `critical`, tell the user.
New sessions list a new skill by themselves. This one may not: load it by
its name, or read its `SKILL.md`.

## Apps (hi app)

`hi app` runs one app for the people in one Slack channel: a Hermes lead
in the channel helps them and files what they ask for as tasks, and the
app's owners build it with coding agents in the app's dev box.
On the app's machine, `hi app ls`, `status`, `logs`, `channel`, `jobs`,
`incidents`, `snapshots`, and `task list` are read-only. Everything else
there (`new`, `up`, `down`, `rm`, `owners`, `key`, `env`, `restore`,
`rollback`, `data copy`) changes a running app and its production: run
it only when the user asks, and say what it changes first.

Inside an app's dev box, use `hi dev` instead (`hi dev help`), and the
box's own `hi-dev-*` skills: `hi dev preview`, `hi dev ship`, `hi dev
task`, and `hi dev allow <site> --why "<what for>"` for a site the proxy
refuses. Production moves when an owner or a developer clicks Publish on
the dev page. The one exception is a security patch: hi may release it
itself when attackers already use the flaw, or an owner clicks Release
patch. Tell them that, rather than looking for another way.

## Workstation and network

These change the machine and need sudo; run them only when asked.

- `hi install`: a checkbox menu of the hi5 workstation software (and AMD
  ROCm for Strix Halo); unchecking an installed tool removes it. Without a
  terminal, use `hi install <tool>...` or `hi install --all`, and
  `hi uninstall <tool>...`; `hi install --list` is read-only and safe to run.
  `hi verify strix` checks a Strix Halo machine afterwards.
- `hi net`: enroll the machine in NetBird (it prompts for the setup key).
  `hi net status` is read-only and safe to run. `hi net domain` (read-only
  without arguments) puts the machine's apps' addresses on https with a
  domain of the user's; setting it needs their DNS provider's token.
- `hi version`: the installed version. `hi update --check` says whether a
  newer release exists; `hi update` installs it (ask first).
