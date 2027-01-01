---
title: All commands
description: Every hi command and option in one place.
---

## Overview

| Command                          | Does                                                   |
|----------------------------------|--------------------------------------------------------|
| `hi compute …`                   | Rent and use remote machines; see below                |
| `hi login <hf|colab|runpod|shadeform>` | Sign in to a compute provider               |
| `hi data …`                      | Download your team's Hugging Face datasets, models, and buckets; see below |
| `hi serve …`                     | Serve a model with an OpenAI-compatible API (not `hi server`); see below |
| `hi server …`                    | The hi server your machines and people join: approvals and spend, shared keys, templates and data; see below |
| `hi init [<template> <dir>]`     | Start a project from a template; `--update`, `--adopt` |
| `hi q [<what you want>]`         | Ask for a shell command, or chat; see below            |
| `hi shell-init bash|zsh`        | Shell integration for `hi q`                           |
| `hi agent …`                     | Hand a task to Claude Code, Codex, Hermes, or Antigravity in a box; see below |
| `hi app …`                       | An app in a Slack channel, built by its owners in a dev box; see below |
| `hi dev …`                       | In an app's dev box: how it works with the rest of the app; see `hi app` below |
| `hi agency …`                    | This server's organisations of AI agents, which work day and night; see below |
| `hi box …`                       | Run a shell or a command in a rootless box; see below  |
| `hi bundle …`                    | Bundles of skills for `hi agent --bundle`; see below   |
| `hi skill …`                     | Find, install, and update agent skills; see below      |
| `hi install`                     | Choose workstation software from a menu                |
| `hi uninstall <tool>…`           | Remove workstation software                            |
| `hi verify strix`                | Check a Strix Halo workstation                         |
| `hi net`                         | Enroll in NetBird; `status`, `down`, `reconnect`       |
| `hi net expose <port>`           | A local service on a temporary public address; see below |
| `hi net domain [<domain> --dns <provider> [--zone <zone>] [--key-file <key.json>] \| --email <address> \| --unset \| take <app>... \| take --admin-page]` | https for the apps' addresses, under a domain of yours; see [The addresses on https](/guide/app/dev/#the-addresses-on-https) |
| `hi net entrance [add <name> --listen <address:port> [--tls domain\|none] [--https] [--gate signin\|app] [--allow <ip,cidr>] [--trust-proxy <ip,…>] \| rm <name>]` | Where the machine answers for its apps besides NetBird, such as the office network; see [On the office network, without the VPN](/guide/app/dev/#on-the-office-network-without-the-vpn) |
| `hi net dns [add <view> --domain\|--provider <kind>\|--by-hand [--netbird] [--check-with netbird\|<server>] \| point <view> <entrance> \| show <view> \| done <view> [<app>...] \| rm <view>]` | Where the apps' names are kept (DNS views), and where they lead in each; see [Two answers for one name](/guide/app/dev/#two-answers-for-one-name-dns-views) |
| `hi people …`                    | Everyone on this machine, by email: their level in each app, their SSH key; see below |
| `hi adduser <name>`              | Create a user with GPU access                          |
| `hi update [--check] [--version <tag>] [--restart|--no-restart]` | Update `hi`; offer to restart `hi server` and app services still on the old version |
| `hi update --back [--restart|--no-restart]` | Put back the `hi` from before the last update, which hi keeps beside the binary; a second `--back` undoes the first |
| `hi heartbeat [<url> [--every 5m] \| off \| test]` | This machine's heartbeat to a service such as healthchecks.io; see `hi app` below |
| `hi version`, `hi help`          | Version and help                                       |

## hi compute

| Command                                              | Does                                                  |
|------------------------------------------------------|-------------------------------------------------------|
| `hi compute`                                         | Guided menu in a terminal; help otherwise             |
| `hi compute providers`                               | Which providers are signed in, and what is missing     |
| `hi compute hardware [--on <provider>] [--community]` | Hardware, memory, and prices; `--community` lists RunPod Community Cloud |
| `hi compute billing [<account> | --clear]`          | Who pays on Hugging Face, and the Colab balance       |
| `hi compute up [options]`                            | Start an instance                                      |
| `hi compute run [options] <script.py> [-- args]`     | Run a Python script to completion                      |
| `hi compute run [options] <image> -- <command>`      | Run a container command to completion (Hugging Face)   |
| `hi compute serve [options] <recipe | owner/repo-GGUF>` | Serve a GGUF model with an OpenAI-compatible API; also `hi serve llm` |
| `hi compute ls`                                      | Everything running, with limits                        |
| `hi compute status <name>`                           | One run or instance in detail                          |
| `hi compute ssh <name> [-- <command>]`               | Shell, or one command                                  |
| `hi compute tunnel <name> <port>[:<local>]`          | Forward a remote port to `127.0.0.1`                   |
| `hi compute logs <name> [--follow] [-n <lines>]`     | Output and setup logs                                  |
| `hi compute wait <name>…`                            | Wait for runs to end; exits with their status          |
| `hi compute stop [<name> | --all] [--yes]`          | Stop and release; without a name, pick from a list    |
| `hi compute proxy <name>`                            | The SSH transport, for `ProxyCommand` (Colab)          |
| `hi compute requests [<id> [--wait] [--timeout <d>]] [--json]` | Your requests to the server; exit 3 pending, 4 denied |
| `hi compute extend <name> <duration> [--reason <r>] [--no-wait]` | Ask the server for more time |
| `hi compute live [--once [--width <columns>]]`        | Live view of your managed machines; `--once` prints one frame and ends, `--width` columns wide (100) |

### Options for up, run, and serve

| Option              | up | run | serve | Meaning                                              |
|---------------------|----|-----|-------|------------------------------------------------------|
| `--on <provider>`   | ✓  | ✓   | ✓     | `colab`, `hf`, `runpod`, or `shadeform`              |
| `--gpu <hardware>`  | ✓  | ✓   | ✓     | Hardware name from `hi compute hardware`             |
| `--name <name>`     | ✓  | ✓   | ✓     | Name for later commands                              |
| `--max <duration>`  | ✓  | ✓   | ✓     | Maximum lifetime: hours (`2`, `1.5`), `30m`, `2d`, or `none` (asks first) |
| `--yes`             | ✓  | ✓   | ✓     | Skip the cost confirmation                           |
| `--dry-run`         | ✓  | ✓   | ✓     | Show the request; start nothing                      |
| `--reason <text>`   | ✓  |     | ✓     | Why you need it; approvers see it (managed providers) |
| `--no-wait`         | ✓  |     |       | Return while approval is pending; exit 3 (managed providers) |
| `--namespace <ns>`  | ✓  | ✓   | ✓     | Hugging Face account to bill this once               |
| `--high-mem`        | ✓  | ✓   |       | High-RAM machine (Colab)                             |
| `--image <image>`   | ✓  |     |       | Container image (Hugging Face, RunPod)               |
| `--env KEY=VALUE`   |    | ✓   |       | Environment variable; repeatable                     |
| `--secret KEY`      |    | ✓   |       | Encrypted secret from your shell (Hugging Face)      |
| `--data <org>/<name>[/<pattern>]` | ✓ | ✓ | | run: your team's data into `data/<name>` first. up (RunPod, Shadeform; whole repositories): `HF_ENDPOINT` and `HF_TOKEN` in the machine's shells (`hi data`) |
| `--detach`          |    | ✓   |       | Return after starting (Hugging Face)                 |
| `--quant <quant>`   |    |     | ✓     | GGUF quantization, such as `Q4_K_M`                  |
| `--ctx <tokens>`    |    |     | ✓     | Context length                                       |
| `--alias <id>`      |    |     | ✓     | Model name in the API                                |
| `--args "<args>"`   |    |     | ✓     | Extra `llama-server` arguments                       |
| `--port <port>`     |    |     | ✓     | Local port for the API's tunnel; default 8080        |

Defaults: `--gpu` is the provider's cheapest CPU; `--max` is `4h` for `up` and
`serve` and `1h` for `run`, at most `24h` on Colab. Flags may come before or
after names for `logs`, `serve`, `stop`, and `billing`.

## hi serve

See [Serve a model](/guide/compute/serve/).

| Command                           | Does                                                                                   |
|-----------------------------------|----------------------------------------------------------------------------------------|
| `hi serve llm [options] <recipe>` | Serve a GGUF model with llama.cpp: a recipe, or `owner/repo-GGUF --quant Q`, on rented hardware (the options are `hi compute serve`'s) or with `--on local` on this machine; there, `--share` adds the NetBird address with a key, and `--org` serves it to the server through `hi server ai` |
| `hi serve llm … --on local [--memory <size>] [--backend rocm\|vulkan\|cuda\|cpu]` | On this machine: the box's memory limit (default: the recipe's), and the backend (default: `rocm` on an AMD GPU, `cuda` on an NVIDIA one; `cpu` only for a recipe with a CPU profile) |
| `hi serve llm`                    | The llm recipes                                                                        |
| `hi serve ls [--json]`            | What you serve, here and rented: where, its API, its state, and until when             |
| `hi serve status <name>`          | Its address, state, memory, and image                                                  |
| `hi serve logs <name> [--follow] [-n <lines>]` | The server's setup and logs                                                            |
| `hi serve stop <name>`            | Rented: stop it and its machine. Local: stop it, and keep it to start again            |
| `hi serve start <name> [--max <duration>]` | Start a stopped local server again, on the same port, after the memory check  |
| `hi serve rm <name>`              | Stop a local server and forget it; its model stays                                     |
| `hi serve key <name> [--new]`     | A shared local server's key, to hand to a teammate; `--new` replaces it                |
| `hi serve detect [--backend B]`   | What this machine can serve on: GPU, driver, devices, Podman, lingering, memory, disk  |
| `hi serve recipes [llm] [--backend B]` | The recipes, where each runs, and whether it fits here                                 |
| `hi serve pull llm <recipe> [--quant Q] [--backend B] [--yes]` | Download a model and its image now, and serve nothing                                  |
| `hi serve models [--json]`        | Models downloaded here, their size, and what uses them                                 |
| `hi serve models rm <owner/repo> [--yes]` | Delete a downloaded model that nothing serves                                          |

## hi server

See [Managed compute for your team](/guide/compute/managed/).

| Command                                                           | Does                                                                                   |
|-------------------------------------------------------------------|----------------------------------------------------------------------------------------|
| `hi server join <server> [--user <name>] [--no-wait]`                | Enroll this device and wait for approval                                               |
| `hi server join <server> --agent <name> --owner <user>`              | Enroll an agent that runs on its own                                                   |
| `hi server key`                                                      | This device's public key, for an admin to pre-approve                                  |
| `hi server slack link <code>`                                        | Link your Slack account, with the code from `/hi link`                                 |
| `hi server leave`                                                    | Forget the server and delete the device key                                            |
| `hi server init --owner <Slack ID> --email <addr> [--setup-key-file <file> [--management-url <url>]] [--listen <addr>] [--local \| --netbird <file>]` | Create the server and its owner, and start it and the admin page as user services; beside apps, join the machine to it. `--local`: the page on 127.0.0.1 only; `--netbird`: the page on a NetBird peer of its own. `--setup-key-file` gives the server a NetBird peer of its own, from a setup key in a file; `--management-url` is for a network whose management server isn't NetBird's own |
| `hi server run`                                                      | Serve clients                                                                          |
| `hi server provider add|remove|list [<provider>]`                    | Provider keys (RunPod, Shadeform)                                                      |
| `hi server user add <u> --group <g> [--key <k>]`                     | Add a user; `--key` pre-approves a device                                              |
| `hi server user remove <u>`, `user list`                             | Remove a user and their devices; list users                                            |
| `hi server requests [--all]`                                         | What is waiting for a decision                                                         |
| `hi server approve <id> [--group <g>]`                               | Approve an enrollment or compute request                                               |
| `hi server deny <id> [--reason <r>]`                                 | Deny a request                                                                         |
| `hi server ls`                                                       | Everything running, for every user                                                     |
| `hi server stop <name> \| --user <u> \| --all`                         | Stop instances                                                                         |
| `hi server audit [--since <d>]`                                      | The audit log                                                                          |
| `hi server slack setup`, `slack manifest`                            | Connect a Slack app; print its manifest                                                |
| `hi server slack off \| on`                                          | Disconnect from Slack and keep the tokens; connect again                               |
| `hi server netbird [set \| unset]`                                   | The reusable NetBird setup key the machine's apps join with, kept in the vault         |
| `hi server net` | The server's own NetBird peer: its name, address, network, and old addresses |
| `hi server net join [--setup-key-file <file>] [--management-url <url>] [--name <name>]` | Give the server a NetBird peer of its own, or move it to another network; devices follow from the old address |
| `hi server net forget-old` | Stop answering at the old addresses now, once devices have followed |
| `hi server approvers add <id> --name <user>`                         | Let a Slack member approve and stop; `remove`, `list`                                  |
| `hi server owner [<Slack ID> --email <addr> [--name <user>]]`        | The server's owner, who owns the machine and its apps too (the one who opens a terminal in an app's boxes); or hand it on |
| `hi server admins [add <Slack ID> --name <user> [--email <addr>] \| remove <user>]` | The server's admins: they approve, and run the machine's apps on the admin page |
| `hi server status`                                                   | The server this device uses, its user, group, and managed providers; on the server's machine, also the admin page's address, whether it answers, and its admins |
| `hi server link [<admin>]`                                           | A new sign-in link to the admin page, for 14 days; the old one ends |
| `hi server address [<host> [--https] \| <name>.<domain> \| default]` | The admin page's name: one under the machine's domain, which hi keeps (the peer's name by default, `ws1-server.<domain>`), or one the IT team keeps |
| `hi server mail …`                                                   | How the machine sends email: sign-in links and invitations; see below |
| `hi server sites …`                                                  | What every app's dev box reaches beyond its own list; see below |
| `hi server policy show|edit|example|check`                           | Group limits, auto-approve, and budgets                                                |
| `hi server spend [--since <d>]`                                      | Spend per user and group, compute and models                                           |
| `hi server ai [set [--url <u>] [--model <m>] [--no-key]|off|remove]` | Pass `hi q`'s requests to OpenRouter with your team's key, and to models served with `hi serve --org` |
| `hi server ai remove local/<name>` | Stop passing requests to a model served on an app's machine                              |
| `hi server templates add <name> <git-url> [--ref <r>]`               | Serve a private repository's templates and skills                                      |
| `hi server templates list|sync|remove [<name>]`                      | Show, fetch now, or stop serving template sources                                      |
| `hi server templates rename <name> <new-name>`                       | Rename a source; keeps its token and history                                           |
| `hi server data`                                                     | Menu: Hugging Face organizations for `hi data`                                         |
| `hi server data add <hf-org>... [--token-file <f>]`                  | Serve organizations' datasets, models, and buckets; asks for a read token              |
| `hi server data list|test|remove [<hf-org>]`                         | Show, check, or stop serving organizations                                             |
| `hi server expose [stop]`                                            | The public address cloud runs reach `hi data` through, and the runs using it; close it |
| `hi server expose revoke <run>`                                      | End one cloud run's token now                                                          |

Commands on the server's machine take `--dir <dir>` for the state directory
(default: `$HI_ORG_DIR` or `~/.local/state/hi/org`). Decisions are recorded
under your login name; `--as <name>` changes it.

## hi data

Needs a connected server with organizations added, and `hf`
(`pip install -U huggingface_hub`). The Hugging Face token stays on the
server; `hf` runs with `HF_ENDPOINT` pointing to it.

| Command                                             | Does                                                 |
|-----------------------------------------------------|------------------------------------------------------|
| `hi data`                                           | Search by words, pick a dataset or model, and download it |
| `hi data ls [<org>] [--kind dataset|model|bucket] [--json]` | What you may download                   |
| `hi data info <org>/<name>`                         | Size, largest files, and last update                 |
| `hi data get <org>/<name> [--to <dir>]`             | Download it with `hf` (buckets with `hf buckets sync`); default folder `./data/<name>` |
| ↳ `--revision <rev>`, `--include <glob>`, `--exclude <glob>` | A branch, tag, or commit; filters, repeatable |
| ↳ `--no-record`                                     | Don't record it in the project's `.hi5/data.json`  |
| `hi data get`                                       | In a project: everything `.hi5/data.json` records, at the recorded commits |
| `hi data run -- <command>`                          | Run a command that reads your team's data directly    |
| `hi data env`                                       | `HF_ENDPOINT` and `HF_TOKEN` for `eval` in a shell    |

Put `dataset:`, `model:`, or `bucket:` in front when several share a name.
Buckets have no revisions. A group's
`data` patterns in policy (`["acme/*"]`) limit what it sees; without
them it sees everything.

## hi login

```sh
hi login hf       # hf auth login, then hf auth whoami
hi login colab    # the Colab CLI's browser sign-in, then the balance
hi login runpod   # asks for the API key, checks it, saves it in ~/.runpod/config.toml
hi login shadeform # asks for the API key, checks it, saves it in ~/.config/hi/shadeform_key
```

## hi init

```sh
hi init                          # choose a template, name, and directory
hi init python pricing-tools     # create ./pricing-tools from the python template
hi init web . --name dashboard   # apply the web template to this directory
hi init --list                   # the templates
hi init --update                 # bring this repository up to the current templates
hi init --update --check         # change nothing; fail when it is behind (for CI)
hi init --adopt python           # bring this existing repository under a template
```

| Option                  | Meaning                                              |
|-------------------------|------------------------------------------------------|
| `--name <name>`         | Project name; by default the directory's name        |
| `--dry-run`             | Print the plan; write nothing                        |
| `--yes`                 | Do not ask for confirmation                          |
| `--no-setup`            | Write the files; run no setup command                |
| `--github <owner/repo>` | Also create a private GitHub repository and push     |
| `--force`               | With `--update` or `--adopt`: overwrite files hi owns even when edited by hand |
| `--strict`              | With `--check`: fail when private layers can't be checked |

Templates: `python`, `web`, `webapp`, `service`, `pipeline`, `ml`,
`autoresearch-ml`, and on a connected
device your team's private ones.

## hi q

| Command                          | Does                                                         |
|----------------------------------|--------------------------------------------------------------|
| `hi q`                           | Chat: ask, run, and follow up; `/clear`, `/context`, `/model`, `/exit` or Ctrl-D |
| `hi q <what you want>`           | Propose one command; Enter runs it, e edits, c copies, ? explains, Esc cancels |
| `hi q -c [question]`             | Continue the last conversation                               |
| `<cmd> | hi q <question>`       | Ask about piped output, up to 32 KB                          |
| `hi q --explain '<command>'`     | Explain a command without running it                         |
| `hi q --print <question>`        | Print only the command, for scripts                          |
| `hi q --setup`                   | Choose the model (Claude Code, OpenRouter, an OpenAI-compatible endpoint, or an Anthropic key), and set up the shell |
| `hi q --status`                  | The model in use, where it came from, and the shell integration |
| `hi q --context`                 | What is sent with each question                              |
| `hi shell-init bash|zsh`        | The shell integration script, for `eval` in an rc file       |

Everything from the first word that doesn't start with `-` is the
question, so `hi q status of the log file` asks the model. hi's own options
go before it; put `--` before a question that starts with a dash.

Options: `--provider org|openai|openrouter|anthropic|claude` and `--model <name>`
for one question or chat, `--no-context` to leave out where you are, and
`--yes` to run read-only commands without asking. Dangerous commands always
need `yes` typed. See [Ask for a command](/guide/q/).

## hi chat

The org's chat in a terminal, with the same chats as the page.

| Command | What it does |
|---|---|
| `hi chat connect <address>` | Let this computer in: it shows a code, which you type on the chat's page |
| `hi chat` | Chat here; `/help` shows what you can type |
| `hi chat "<question>"` | One question, and its answer |
| `… \| hi chat "<question>"` | The same, with a program's output as a file |
| `hi chat ls`, `hi chat models` | Your chats; the models you can use |
| `hi chat disconnect` | Sign this computer out |

| Option | What it does |
|---|---|
| `-c` | Go on with the last chat |
| `--model <name>` | A model by its name or ID |
| `--web` | The model may search the web |
| `--no-history` | Keep nothing of it |

## hi agent

| Command                                  | Does                                                     |
|------------------------------------------|----------------------------------------------------------|
| `hi agent [claude|codex|hermes|agy] "<task>"` | Run a task in a box on a new worktree (outside git, in the folder itself) and wait for the report; without a name, the first agent installed and signed in |
| `hi agent [claude|codex|hermes|agy] <brief.md>` | The task is the file's contents; `-` reads it from stdin |
| `hi agent claude|codex|hermes|agy`        | An interactive session in a box, without permission prompts |
| `hi agent token gemini` | Store a Gemini API key for `gemini-api` in Antigravity's boxes; it never enters a box |
| `hi agent wait <name> [--json]`          | Wait for a run and print its report                      |
| `hi agent best-of <n> "<task>"`          | The same task in n boxes (2 to 8) at once; hi checks each and ranks them |
| `hi agent best-of ls [--json]`           | Best-of runs and their state                             |
| `hi agent best-of show <run> [--full]`   | The table again; `--full` adds each box's diff           |
| `hi agent best-of keep <run> <box>`      | Keep one box and its branch, remove the others           |
| `hi agent best-of rm <run>`              | Remove every box of a run and its branches               |
| `hi agent best-of <n> --score "<cmd>" --lower|--higher --rounds <n>|forever "<task>"` | Rounds: each starts from the best so far, and hi commits a result only when its score beats it |
| `hi agent best-of watch <run>`           | Follow a run with rounds; q leaves the view, the run goes on |
| `hi agent best-of stop <run> [--now]`    | Stop after the current round; `--now` removes its boxes too |
| `hi agent best-of resume <run>`          | Go on from the best so far; `--rounds`, `--for`, `--budget` give more |
| `hi agent review [<folder>|<url>]`      | Agents review a whole repository, here or fetched from a URL, each in a locked box on a snapshot; hi checks every quoted line and another agent confirms or rejects each finding |
| `hi agent review ls`                     | Reviews, their state, cost, and counts                   |
| `hi agent review show <id> [--md|--html|--sarif|--json|--rejected]` | The findings; `--md` the whole report, `--html` a page to read in a browser, `--sarif` SARIF, `--json` the record |
| `hi agent review watch <id>`             | Follow a review; Ctrl+C stops following, not the review  |
| `hi agent review stop <id>`              | Stop it, keep what's done, and write the report          |
| `hi agent review rm <id>`                | Remove a review, its report, and its snapshot            |
| `hi agent token claude`                  | Store a long-lived token from `claude setup-token`       |
| `hi agent brainstorm "<question>"`       | Several agents each give an idea, alone, in a box of its own on a snapshot of the project; one more compiles them into a proposal; nothing in the project changes. `--question <file.md\|->` takes the question from a file |
| `hi agent brainstorm ls`                 | Brainstorms, their state, and cost                       |
| `hi agent brainstorm show <id> [--md\|--json]` | The proposal and each idea; `--md` the whole report, `--json` the record |
| `hi agent brainstorm watch <id>`         | Follow one; Ctrl+C stops following, not the brainstorm   |
| `hi agent brainstorm stop <id>`          | Stop it, keeping what's done                             |
| `hi agent brainstorm rm <id>`            | Remove one and its report                                |
| `hi agent versions [--json]`             | Claude Code, Codex, Hermes, and Hindsight (the apps' memory) on this machine, and which have a newer version |
| `hi agent update [--restart [--dev] \| --no-restart]` | Update each one that is behind, with its own updater; then restart the apps, and with `--dev` their dev boxes, so they run the new versions. Without a flag it asks; without a terminal it prints the command |
| `hi agent restart [--dev]`               | Restart the running apps, and with `--dev` their dev boxes, on the agents installed now; an app that is releasing or taking a snapshot restarts when that is done |

Options: `--detach` to start and return, `--json` for the report as JSON on
stdout, `--task-file <path>` for a task file whose name doesn't end in
`.md`, `--model <model>` for the agent's model (without it, the one in your
own Claude Code, Codex, or Hermes settings, else `opus` for Claude Code),
`--effort low|medium|high|xhigh|max` for how hard the agent thinks (without it, the
agent's own default for the model),
`--from <commit>` to start the worktree from a commit or branch instead of
`HEAD`, `--files <folder>` for files the agent may read at `/box/files`,
`--session <folder>` to keep Claude Code's or Codex's conversation in a
folder and go on with it in the next box given the same folder,
`--bundle a,b` for bundles of skills and the tools they need,
`--no-project-settings` for Claude Code without the project's own hooks,
MCP servers, and permissions, `--max-budget-usd <n>` for the most Claude
Code may spend, and the box options below. A brief's front matter can set `agent`, `model`, `bundles`,
`network`, `allow`, `data`, and `gpu`. Exits with 0 when the agent is done and
1 when it failed. See [Hand tasks to agents](/guide/agent/).

`review` takes `--area security,correctness,performance,maintainability`,
`all`, a brief (`.md`) of yours, or a name in the repository's
`.hi5/review/` (default: `security,correctness`), `--agents claude,codex`
(in turn), `--judge <agent>`, `--passes <n>` (1 to 3), `--ref <ref>` to
review a commit instead of the working tree, `--since <ref>` to focus on
what changed since, `--path <dir>` to narrow it, `--context <file.md>` for
what the code doesn't show, `--compare <id|report.json>` against an
earlier review, `--sarif`, `--out <dir>` for a copy of the report, `--name <name>` for what box names and the report call the project, `--budget <dollars>`,
`--max <duration>` per run (default 30m), `--parallel <k>` (default 3),
`--detach`, `--json`, and `--yes`. Reports are in
`~/.local/state/hi/reviews/<id>/`. See [Review a whole repository](/guide/agent/review/).

`brainstorm` takes `--agents a,b,c` (each with `:model` if you like; `gemini`
is Hermes with Google's Gemini; default: `codex`, `claude`, and `gemini`, those
ready here), `--lead <agent>` for who compiles the proposal (default: the first
that took part), `--no-proposal` for the ideas only, `--context <file.md>`,
`--data <dir>` for a read-only folder at `/data/<name>` (repeatable), `--web` to
let the agents reach the internet (not with `--data`), `--ref <ref>`,
`--name <name>`, `--budget <dollars>`, `--max <duration>` per run (default
20m), `--detach`, `--json`, and `--yes`. Reports are in
`~/.local/state/hi/brainstorms/<id>/`.

`best-of` also takes `--agents claude,codex` (taken in turn), `--check
"<command>"` (default: `make check`), `--max <duration>` per agent, and
`--yes` to start without asking; it exits with 1 when no box passed. With
rounds: `--for <duration>`, `--budget <dollars>`, `--patience <n>`,
`--min-gain <number>`, `--edit a,b` for the files an agent may change, and
`--then "<command>"`, run on this machine when the rounds end. To keep a
gain only if it also holds on data agents never see: `--validate
"<command>"` (run by hi after each round in a container without network or
`.git`, with only the `--edit` files from the box; needs `--edit`),
`--validate-data <dir>` (a folder outside the project, read-only at
`/box/data` there), and `--validate-slack <number>` (how much worse than the
highest validation so far the number may be; default 0); a winner that fails is
`rejected`. `--folds <n> --fold "<command>"` walks the validation window
forward through n folds, after `--fold-every <k>` rounds or when
`--patience` runs out; each fold starts from a new baseline. See [Keep only gains that hold](/guide/autoresearch/validation/).
See [Autoresearch](/guide/autoresearch/).

## hi app

See [Apps](/guide/app/): [set up an app](/guide/app/setup/) and [how the app works](/guide/app/how-it-works/).

| Command | What it does |
|---|---|
| `hi app new <name> [--dir <folder>] [--from <file.json>]` | Set up an app on the server's Slack app: its channel, owners, members, and code, and a NetBird key for its dev box |
| `hi app adopt <name> <source> [--ref <branch\|tag\|commit>] [--github <owner/name>] [--shallow\|--full] [--dir <folder>] [--from <file.json>] [--no-survey] [--yes]` | The same setup for a project someone else wrote (`github.com/owner/name`, `owner/name`, or a URL), fetched without running anything from it: the app keeps its own copy, with the project as `upstream` that never takes a push, and an owner's agent surveys it in the dev box; see [Start from someone else's project](/guide/app/adopt/); `--no-survey` starts no survey |
| `hi app adopt <name> <folder> [--github <owner/name>] [--full] [--dir <folder>] [--from <file.json>] [--no-survey] [--yes]` | The same for a folder on this machine, copied without its history: what git would commit, leaving `.git`, files that look like secrets, and links outside it behind; the folder doesn't change, and there's no upstream; `--no-survey` starts no survey |
| `hi app up [<name>]`                     | Start or restart it as a systemd user service, also at boot; without a name, pick it from a list |
| `hi app up <folder>`                     | The same for an app whose folder moved or was copied here |
| `hi app down <name>`                     | Stop it; its folder stays |
| `hi app move <name> <machine> [--check] [--now] [--dir <folder>] [--yes]` | Move it to another machine with hi: a stop of about a minute, the same addresses, its snapshots with it; `--check` only says what the machine has and lacks for it; `--now` doesn't wait for running tasks; `--dir` is its folder there (the same path by default) |
| `hi app machines [add <machine> <key> \| rm <machine>]` | This machine's key for moving apps, and the machines it takes them from; take apps from a machine (its key runs only hi's receiving end), or no longer |
| `hi app rebuild <name>`                  | Build hi's base image again with Ubuntu's current packages; every app on the machine moves to it within a few minutes (dev boxes at their next restart); what fixes the image's advisories |
| `hi app rename <name> <new> [--yes]`     | Another name for the app: in `/hi <name>`, its addresses, and its service; memory and snapshots stay |
| `hi app rm [<name>] [--keep-folder] [--purge] [--yes]` | Stop it and remove it from this machine: its service, its boxes, and its folder; `--keep-folder` keeps the folder. Its settings stay in the server's vault, and its snapshots stay; `--purge` deletes them too; `--yes` doesn't ask first |
| `hi app ls`                              | Apps on this machine |
| `hi app status <name>`                   | Up or down, its members, production's version and what dev has on top of it, backups, and the helper |
| `hi app logs <name> [-f]`                | The lead's log; `-f` follows it |
| `hi app usage <name> [--preview] [--month YYYY-MM] [--json]` | How much people use the app: the time, people and visits in the last 30 days or a month, each part (a page or a call) by how many people use it, and the parts not used in 30 days; the dev page's Usage shows the same |
| `hi app channel [<name>] [--since 2h \| --new] [--ids]` | What was said in the app's channel, threads and shared files included; `--ids` adds each message's Slack timestamp. In the lead's box the name is left out, and `--new` shows what the lead has not read yet |
| `hi app key <name> openrouter [--unset]` | Give the app an OpenRouter key of its own (asked for, never an argument), or go back to this machine's; no box holds it |
| `hi app key <name> openrouter --from shared/<name>` | The app's agents use a shared key as their OpenRouter key, by reference, in place of its own: a new value reaches them within a minute. It must be shared to the app first |
| `hi app signin <name> chatgpt [--machine]` | Sign the app in to ChatGPT, for its roles on a ChatGPT plan: a code to type on any device; only the app's service refreshes it, and no box holds it. `--machine` uses this machine's sign-in (Codex's) |
| `hi app signin <name> claude [--machine]` | The app's own Claude token, from `claude setup-token` (asked for): Claude Code in the dev box, and the app's Claude members, use it before this machine's sign-in, and fall back to OpenRouter when Claude refuses |
| `hi app signin <name> claude --from shared/<name>` | The app's Claude members use a shared key from the vault as their token, by reference: a new value there reaches them within a minute |
| `hi app signin <name> agy --file <token> \| --machine \| --unset` | Antigravity (agy) in the dev box, as the app's own Google account: its `~/.gemini/antigravity-cli/antigravity-oauth-token`. The box holds it, so anyone with SSH into the box can copy it; `--machine` uses this machine's agy sign-in, `--unset` none |
| `hi app member <name> <role> [--provider openrouter\|chatgpt\|claude] [--model M] [--fallback M] [--effort L]` | Who pays for a member, its models, and effort (low, medium, high, xhigh, max; medium unless set). On a plan the fallback, the same model on OpenRouter unless given, takes over when the plan refuses; a running app restarts |
| `hi app knowledge <name>` | The app's knowledge: the Slack channels it records without taking part, and how far each is; see [Record Slack channels](/guide/app/slack-channels/). `hi app slack ingest` is the same |
| `hi app knowledge <name> add <channel> --by <owner> [--label <name>] [--from now\|7d\|30d\|90d\|all\|<date>] [--yes]` | Record a channel, for an owner of the app who is in it: `@hi` posts a welcome there. With history, it first says how much there is; `--yes` adds it |
| `hi app knowledge <name> remove <channel>` | Stop recording it; `@hi` says goodbye there, and the log stays |
| `hi app knowledge <name> read --again [--yes]` | What reading the knowledge's files again with today's page reader costs; `--yes` starts it |
| `hi app key <name> firecrawl --from shared/<name> [--country <code>]` | The app reads web pages at `$FIRECRAWL_API_URL` through hi, with a shared Firecrawl key and as a visitor from that country; `--unset` stops it. No box holds the key; see [Read web pages](/guide/app/web/) |
| `hi app firecrawl <name> [--country <code>\|default] [--monthly-credits <n>\|default]` | The app's Firecrawl key, country, the month's credits, and the reads that failed; or set its country or credits |
| `hi app firecrawl <name> --ignore-robots <site> --why "<reason>"` | Let the app read one site against its robots.txt; `--obey-robots <site>` undoes it |
| `hi app env <name> [KEY=VALUE | KEY | --file KEY=<path> | --unset KEY]...` | The settings the app's boxes get, as files in memory at `/run/hi/settings` and as environment variables from the box's start: list their names, add or change them (`KEY` alone asks for the value), give a file such as a certificate (read-only in the boxes at `$KEY`), or remove one; `--production` for a key only production gets (one that sends, posts, orders, or pays per call), `--stage` for a value of Stage's own, such as a test key, and `--dev` for the dev box's own, which gets no others |
| `hi app env <name> [--production\|--stage\|--dev] --from <prefix>/<path>[?version=<n>] [--skip NAME]...` | Take a connected team store's path: each of its names is a setting, read every minute; `--skip` leaves a name out, `?version=` pins one; refused when it gives a name the app has from elsewhere. `--unset-from <path>` drops it; `KEY=VALUE --override` sets a name a path gives, for that slot |
| `hi app env <name> KEY --from shared/<name>` | Give the app a shared key as `KEY`, by reference: the app keeps "from shared/openrouter", never the value, and gets each new value within a minute. An admin gives the key to the app first (`hi server vault shared give`); `--unset KEY` drops it |
| `hi app env <name> --on-change files\|restart\|SIGHUP\|SIGUSR1\|SIGUSR2` | What a change of the app's settings does besides rewriting its boxes' settings files within a minute: nothing (`files`, the default), new boxes on the same links (`restart`), or that signal to the app |
| `hi app entrances <name> [<entrance> on [--dev]\|<entrance> off]` | Where the app is reachable: its NetBird peer, and the machine's other entrances it is on; on one prints the DNS records to ask for |
| `hi app addresses <name> [domain\|netbird\|<host>]` | What the app's addresses are named: the machine's domain on https, the NetBird name, or one name the IT team keeps, with ports |
| `hi app addresses <name> names <production's name>\|production=… stage=… dev=… [--https]` | A name for each address, which the IT team keeps; `--https` when their proxy ends TLS in front |
| `hi app domain [<domain> [--new-token]|off]` | A domain verified in NetBird for the apps on this machine, with a NetBird Admin service user's token |
| `hi app allow-ip <name> [<ip,cidr>|off]` | The only addresses the app's Stage and production let in, through NetBird's Access Control; hi puts back exactly this list every minute, so set it here rather than in NetBird's dashboard |
| `hi app domain <name> on|off` | The app at `<name>.<domain>` and Stage at `<name>-preview.<domain>`, names that stay; off by default |
| `hi app sso provider add <name> <issuer> [--client-id <id>] [--groups-claim <claim>]` | An OpenID Connect provider for signing in to the apps (Google Workspace, Entra ID, Keycloak, Auth0, Okta…); checks the issuer and asks for the client secret |
| `hi app sso <name> on <provider> [--domain <d>] [--group <g>] [--anyone]` | People without the link sign in to the app and Stage, if the rules let them in; needs `hi app domain <name> on`; prints the return addresses to register |
| `hi app sso [<name> [off]]` | The providers and the apps using them; an app's rules and last sign-ins; `off` signs everyone out |
| `hi app sso provider rm <name>` | Forget a provider no app uses |
| `hi app models <name> [on|off]` | Whether the developers pick the dev page chat's model and effort; off, the picker isn't there and sessions keep what they start with |
| `hi app models <name> show <agent> models\|efforts <list>\|none\|server` | What the dev page chat's picker shows for claude, codex, or agy: its model families (such as sol,luna) or efforts (such as low,medium,high), or the server's lists; all but Fable and Astra unless the admins say otherwise |
| `hi app helper <name> [stage|production on|off]` | Whether the app's pages have the helper, help and feedback beside the page, or turn it on or off for an address from the next page load |
| `hi app users <name> [stage\|production\|both off\|team\|channel\|chosen <whom>\|workspace]` | Who may open each address: no sign-in (`off`), or sign-in with their own link from hi (Slack or email) for owners, developers, and contributors (`team`), and the app's Slack channel, or people and Slack user groups by name (`chosen @sales,ann@example.com`), or anyone in the Slack workspace but its guests. The app gets `X-Hi-Email`, `X-Hi-Name`, `X-Hi-Groups` (their Slack user groups), and `X-Hi-Level`; `/__hi/sign-out` signs out. The dev page's Sign-in panel sets the same |
| `hi app snapshot <name>`                 | Take a snapshot now of the lead's memory, the app's record, and production's data; the app keeps running. It takes one daily and before every release too |
| `hi app snapshots <name>`                | List the snapshots: when, why, their size, and whether they are offsite |
| `hi app budget <name> --monthly <usd>\|off [--daily <usd>\|off]` | The app's model budget: at it, hi stops its calls that cost money (a plan's go on); its ops channel hears at 80% and 100% |
| `hi app budget <name> [--month YYYY-MM]` | What the app's model calls cost through hi this month (or another): by who made them and by model, with tokens; a Claude or ChatGPT plan's calls in tokens ([What an app spends](/guide/app/spend/)) |
| `hi app restore <name> <snapshot> [--code] [--yes]` | Put the app back as it was in a snapshot (its ID, `latest`, `v3` for the one before v3, or a day); asks first, and takes a snapshot of now so it can be undone; `--code` puts `repo/` back too |
| `hi app restore <name> [<snapshot>] --from s3:https://<host>/<bucket>[/<path>] [--region <region>] [--folder <folder>]` | After losing the machine: bring the app back on this one from its offsite copy, with the bucket's keys and the old machine's recovery key, which open the snapshot key hi keeps sealed beside the copy. Its snapshots come into a repository here, the latest (or the one named) into a new folder; its settings and tokens are set again |
| `hi app jobs <name> [--stage] [--json]` | The app's long work in production (or Stage): each job's state, how far it is, how many a day, where it is, and its last error; see [When something goes wrong](/guide/app/incidents/) |
| `hi app job <job> [--running\|--blocked\|--failed\|--finished] [--done <n>] [--total <n>] [--unit <word>] [--item <id>] [--error <text>] [--note <text>] [--stall-after <duration>]` | In the app's box, from its code: say how far a long job is. `hi app jobs` and the dev page show it |
| `hi app incidents <name> [<id>] [--rules] [--json]` | The open incidents, then the last month's; one incident's timeline of what hi saw, what the lead did and why, and what the people decided; `--rules`, the people's decisions about the app's jobs |
| `"$HI" app job <job> [--running\|--blocked\|--failed\|--finished] [--done <n>] [--total <n>] [--unit <word>] [--item <id>] [--error <text>] [--note <text>] [--stall-after <duration>]` | In the app's box: report a job's progress in `$HI_JOBS_DIR`, for hi to watch |
| `hi app dev <name> [start <task> [--agent claude\|codex]\|finish <branch> [--discard]\|restart\|netbird [<key file>]\|new-host-key]` | The app's dev box, where its owners build with agents over SSH or from the dev page: whether it runs, its NetBird name, and how to get in; `start` gives a task its branch, worktree, and herdr workspace; `finish` ends a shipped one |
| `hi app heartbeat <name> [<url> [--every 1m] \| off \| test]` | The app's heartbeat: a GET to a service such as healthchecks.io at the interval (30s to 1h) while the app runs, so the service alerts when it stops. Without arguments, where it goes and the last one |
| `hi heartbeat [<url> [--every 5m] \| off \| test]` | This machine's heartbeat, from a systemd user timer (1m to 1h), for a machine that runs apps or a server |
| `hi app watch <name> [--auto-freeze on\|off]` | The app's own watcher, on its machine: health, network, and advisory rules each minute, and what it has open; whether it freezes the app on its own for an exploited advisory in the app or a burst to a watched host |
| `hi app freeze\|unfreeze\|pause\|unpause <name> --why "…"` | Cut the app's boxes off from the internet and pause it, or pause every box, within a minute; and undo it. Said in the ops channel |
| `hi app slack <name>`, `hi app slack shared <name>` | Which Slack app the app's bot is; move it to the server's, `@hi`, with no DMs to the lead |
| `hi app slack channel <name> <channel ID>` | Move the app's channel (App Dev), where people talk to `@hi` |
| `hi app ops <name> [<channel ID> \| new [<channel name>] \| feed]` | App Ops: where the app's incidents, warnings, security, keys, access, and the dev box's site asks go. A channel of the app's own (`new` makes a private one), with its owners and developers invited; or, with `feed` and unless you choose, the server's ops channel |
| `hi app dev <name> allow [<site> [--why <what for>] \| --remove <site>]` | The sites the dev box reaches, a database's name too, as the owners allow them on the dev page; with no site, the list and the asks waiting |
| `hi app dev <name> view [production on\|off]` | Whether the dev box sees production's logs, jobs, and the app's tools that read (`hi dev logs`, `jobs`, `tools`); on by default. Stage stays |
| `hi app dev <name> memory [show <id>… \| rm <id> \| on \| off]` | [What the dev box's agents remember](/guide/app/dev/#what-the-agents-remember): the notes' titles, whole notes, and the memory on or off; on by default. Off, Claude Code keeps its own |
| `hi app dev <name> sites check [off\|rules\|watch]` | hi's check of the sites the dev box asks for: `rules` (the default) allows a site it vouches for by itself, for 7 days; `off` sends every ask to the owners; `watch` is the rules, with Gemini Decision 1 judging what they send to the owners and hi recording how it compares, allowing nothing. `rules` also turns it on again after a pause |
| `hi app owners <name> [add\|remove <member ID>\|<email>]` | The app's owners, who build in the dev box; removing one ends their SSH key and links. Someone outside the app's Slack workspace is their email |
| `hi app owners <name> key <member ID>\|<email> <public key>\|--remove` | An owner's SSH key for the dev box; a new one replaces the old |
| `hi app access <name>` | Who reaches what: owners, developers, and contributors; anyone else has no level |
| `hi app access <name> <member ID>\|<email> developer\|contributor\|none` | An owner's change, also on the dev page's Users view: a developer builds with Chat, terminal, and SSH, and publishes (`pro` and `vibe` say developer too); a contributor reports bugs as tasks; none takes the level away |
| `hi app access <name> key <member ID>\|<email> <public key>\|--remove` | A developer's or owner's SSH key for the dev box |
| `hi app task <name> [list [--closed]\|show <n>\|add <title> [<body\|->]\|comment <n> <text\|->\|edit <n> [--title <t>] <body\|->\|close <n> [<comment>]\|files <n>]` | The app's tasks: GitHub Issues (`gh`), GitLab issues (`glab`), where its repository is, or hi's own; `--attach <file>` with `add` or `comment` |
| `hi dev preview\|ship\|branches\|status\|say\|task\|allow` | In an app's dev box: put a branch on the preview, ship it into dev, list the branches pushed from people's own machines, see what runs where, post in the channel, the tasks, and ask the owners for a site the proxy refused; see [Build in the dev box](/guide/app/dev/) |
| `hi dev canvas [show [<part>] [--json] \| files <part> \| apply <file\|-> \| set <part> … \| line <part> <used>… \| note <part> "<text>" \| rm <part>…]` | In an app's dev box: the app's board in Canvas: its parts, what uses what, what is built, and the files people put on a part; and drawing on it |
| `hi dev web` | In an app's dev box: the dev page the people see the agent on, the app's addresses, what is in front of each, as the machine sees it, and what the dev page's Preview couldn't show |
| `hi dev review\|deep-review\|brainstorm` | In an app's dev box: a second opinion from the other agent (`review [--with claude\|codex] [--base <ref>]`), a multi-agent review of the project, or several agents' ideas |
| `hi dev data\|settings` | In an app's dev box: the app's data and a new fork for the preview, the settings' names and the preview's own values |
| `hi dev incidents [<id> \| note <id> "<text>" \| close <id> --because "<why>" \| same <id> --as <id>]` | In an app's dev box: the incidents hi recorded, a note in one, closing one that is fixed, and closing one raised again into the open one |
| `hi dev advisories`, `hi dev patch [ship [<branch>]]` | In an app's dev box: the advisories that match production's packages; hi's security patches and how their checks went, and handing a patch's branch to hi, which puts it on Stage for an owner to release |
| `hi dev note "<a line>" \| --clear` | In an app's dev box: where this workspace's work stands, on the dev page and in Needs you, until the next |
| `hi dev memory [show <id>… \| recall "<what you are about to do>" \| keep "<title>" "<one fact>" [--always] [--replace <id>] \| rm <id>]` | In an app's dev box: what its agents learned about the app and the code doesn't say, shared by them all; alone, every note's title |
| `hi dev logs\|jobs\|tools\|mcp` | In an app's dev box: the app's own output (`logs [stage\|production] [--lines N] [--since 30m] [--grep text]`, production by default, its settings masked), its jobs and workers, its MCP tools (`tools stage\|production [<tool> [<json>\|-]]`; on production, those that only read), and the same as an MCP server over stdio (`mcp stage\|production`) |
| `hi dev knowledge [search <words> \| recall "<question>" \| ask "<question>" \| messages <channel> [--since 7d] [--json] \| file <id> <path>]` | In an app's dev box: the app's knowledge, its Slack channels and collections; exact words (`search`, instant and free), a search of the memory, an answer, each with its sources (`--channel`, `--label`, `--collection`, `--source docs\|slack`, `--since`, `--until`, `--json`); the messages, and a shared file or canvas. `hi app knowledge` is the same for the lead, on production, read-only. `hi dev slack` is the same |
| `hi dev knowledge read <file> [--pages 1-3] [--json]` | In an app's dev box: the page reader on one file, its pages and what they cost. Nothing is stored |
| `hi dev knowledge read --again` | In an app's dev box: what reading the knowledge's files again would cost. An owner starts it in the Knowledge view |
| `hi dev knowledge docs [<collection>] [--json]` | In an app's dev box: the app's documents, with their state, pages and cost |
| `hi dev knowledge add <file>... --collection <c> [--date YYYY-MM-DD]` | In an app's dev box: files into the app's knowledge, marked as a trial |
| `hi dev knowledge rm <document> [--collection <c>]` | In an app's dev box: a document out of one collection, or out of the knowledge |
| `hi dev knowledge pages <document> [<n>]` | In an app's dev box: a document's pages as the memory got them |
| `hi dev agy "<task>" [--file <path>]…` | In an app's dev box: Google's Antigravity makes images, media, or research on the machine, into `~/hi/agy/<id>/`; ask the user first; `show [<id>]` |
| `hi dev upstream\|propose` | In an app's dev box, for an adopted project: where dev stands against the original and its refs into the box's clone; offer shipped work back as a draft pull request; see [Start from someone else's project](/guide/app/adopt/) |
| `hi app say <name> <text\|-> [--wait]` | Tell the lead something from this machine: hi posts it in the channel and the lead answers in its thread (`--wait` prints the answer); a change it asks for, the lead files as a task |
| `hi app data <name> [fork \| copy stage production [--yes] \| stage empty \| stage fork]` | The app's data folders, production's and Stage's fork of it; a new fork now; production from Stage, snapshotted first; or a Stage that starts empty at every release (`stage fork` undoes it) |
| `hi app limit <name> [stage <usd> \| stage off]` | What Stage's model calls may cost a day ($5 unless set), and spent today |
| `hi app limit <name> memory [dev\|app <size>\|default]` | The boxes' memory: the dev box 16g and Stage's and production's boxes 4g, unless the app has its own; running boxes get a new limit at once, without a restart |
| `hi app rollback <name> v3 [--code-only] [--yes]` | Put production back on v3 with its data as v3 left it (or `--code-only`); what was entered since is kept in a snapshot. Owners do the same with Roll back on the dev page |
| `hi app backups <name> [--offsite server \| off \| s3:https://<host>/<bucket> [--region <r>]] [--keep d,w,m \| default] [--show-key]` | Where snapshots are kept and for how long. `server` (the default for an app that hasn't chosen) copies them to the server's bucket (`hi server backups`); an `s3:` address is a bucket of this app's own (for Backblaze, `s3:https://s3.<region>.backblazeb2.com/<bucket>/<app>`: hi reads the region from the host); `--show-key` prints the key they are encrypted with |
| `hi app bom <name> [v<n>|stage]`         | Production's bill of materials (CycloneDX), or a release's, or Stage's |
| `hi app advisories <name>`               | Known advisories for what production runs, as the app's own watcher last matched them (every night); the lead has it too |
| `hi app advisory <name> ignore <id> --because "<why>" [--package <p>]` | An owner's word that an advisory doesn't apply, until the advisory changes; `unignore <id>` takes it back |
| `hi app github <name> <owner/repo>`      | Put the project on GitHub (a new private repository, or an empty one); the app pushes every merge there |
| `hi app gitlab <name> <group/project>`   | The same on GitLab, gitlab.com or `host/group/project` on your own, with `glab` |
| `hi app upstream <name>`                 | For an adopted project: fetch the project it came from, and say which of its versions dev has, how many commits are the app's own, and what it has added since, with its new tags |
| `hi app branches <name> [--fetch]`       | The branches people pushed to the app's GitHub or GitLab project from their own machines, with who pushed and what dev hasn't; `--fetch` looks at once. See [Work from your own machine](/guide/app/work-from-your-own-machine/) |

In its box, the lead runs `task [list|show|add|comment|edit]` (it files what
people ask for; the owners close tasks), `versions` (production's
version and what dev has on top of it), `channel [--since 2h | --new]`,
`task start <n>` (when an owner asks: start work on it in the dev box),
`web` (the feedback from the app), `web show <feedback>`, `web questions`
(what people asked the app's help), `web link --user <member ID>` (DM an
owner their link to the dev page, as `/hi <name> dev` does), `env`, `data`, and `helper`
(read only), `upstream`, `advisories`, `jobs [restart --incident <id>
--because <why>]` (one restart per incident), `incidents [note|ask|close]`,
`agy` (Antigravity on the machine, for images, media, and research), and `alert`. It has no command that changes the code, dev, or production:
the owners build in the dev box and release from the dev page.

## hi box

| Command                              | Does                                                     |
|--------------------------------------|----------------------------------------------------------|
| `hi box shell`                       | A shell in a box for this project                        |
| `hi box run -- <command>`            | One command; exits with its status                       |
| `hi box ls`                          | Boxes, state, branch, and changes                        |
| `hi box attach <name>`               | Follow an agent, or take over a box's terminal           |
| `hi box diff <name> [--full]`        | Commits and files, flagging files that run on the host   |
| `hi box allow <name> [<domain>]`     | Allow a domain, or list what was refused                 |
| `hi box stop|rm <name> [--force]`   | Stop, or remove the box and its worktree                 |
| `hi box rm --all [--force] [--yes]`  | Remove every box after one question                      |

Options when starting: `--name`, `--network locked|dev|open`,
`--allow <domain>`, `--gpu`, `--data` (your team's data through the server),
`--worktree`, `--here`, `--image`, `--memory`, `--no-devcontainer`, and
`--bundle a,b`. A project's `devcontainer.json` can set `network`, `domains`, `gpu`, `data`,
and `bundles` under `customizations.hi`. See
[Run code in a box](/guide/box/).

## hi bundle

| Command                              | Does                                                     |
|--------------------------------------|----------------------------------------------------------|
| `hi bundle ls [--json]`              | Bundles for `--bundle`, and where each comes from        |
| `hi bundle show <name>`              | Its skills, at which commit, what each needs, and its network |
| `hi bundle prune [--all]`            | Remove bundle images unused for 30 days (`--all`: every unused one) |

Bundles come from hi itself, your team's template sources on a server,
and `~/.local/share/hi/bundles` (or `HI_BUNDLES_DIR`); a later one wins on
a name. See [Bundles](/guide/agent/#bundles-skills-and-the-tools-they-need).

## hi skill

| Command                              | Does                                                     |
|--------------------------------------|----------------------------------------------------------|
| `hi skills`                          | In a terminal: search skills.sh, browse, and pick        |
| `hi skill find <query>`              | Search skills.sh: installs, makers, and audits           |
| `hi skill add <source>`              | Install from `owner/repo`, `owner/repo/skill`, a git URL, or a folder |
| `hi skill add hi`                    | Write the `hi` skill (plain `hi skill` does too, without a terminal) |
| `hi skill ls`                        | Installed skills, their source, commit, and state        |
| `hi skill show <name|source>`       | Description, license, files, and audits                  |
| `hi skill update [name…] [--check]`  | Move skills to their source's newest commit              |
| `hi skill update --bundles`          | Move the skills in `bundles/<name>.json` to newer commits |
| `hi skill rm <name>…`                | Remove skills                                            |
| `hi skill --print`                   | Print the `hi` skill; write nothing                      |

Options: `--global` (your home folder), `--skill a,b`, `--yes`,
`--accept-risk`, `--ref`, `--force`, and `--json`. `hi skills` is the same
command. See [Skills](/guide/reference/skill/).

## hi install and hi verify

```sh
hi install                     # menu: check to install, uncheck to remove
hi install --list              # tool names, and which are installed
hi install claude gh           # install or reinstall the named tools
hi install --all [strix]       # every tool; Strix Halo support only when named
hi install strix               # the menu with Strix Halo support checked
hi uninstall docker            # remove the named tools
hi verify strix                # the Strix report again, after a reboot
```

## hi net

```sh
hi net                                   # enroll; prompts for the key
hi net --setup-key-file <file>           # enroll from a file only you can read
HI_NETBIRD_SETUP_KEY=… hi net            # enroll from the environment
hi net status | down | reconnect
```

| Command                                             | Does                                                 |
|-----------------------------------------------------|------------------------------------------------------|
| `hi net expose <port>`                              | Expose `localhost:<port>` until `--max` or Ctrl+C    |
| ↳ `--max <duration>`                                | How long; default `1h`, at most `24h` (30 days with `--domain`) |
| ↳ `--domain <name>`                                 | An address that stays, under a domain verified in NetBird; needs a NetBird API token |
| ↳ `--link`, `--password <text>`, `--pin <6 digits>`, `--groups <g1,g2>`, `--public` | The lock: a generated password by default; `--link` puts a key in the link instead |
| ↳ `--allow-ip <ip,cidr>`                            | Only from these addresses, through NetBird's Access Control; needs a NetBird API token |
| ↳ `--sso <file>`                                    | With `--link` and `--domain`, people may also sign in with the OIDC provider and rules in the file (`hi app sso` writes it) |
| ↳ `--vpn`                                           | No public address: only devices on the NetBird network, at `http://<name>:<port>` |
| ↳ `--name <prefix>`, `--host <addr>`                | The start of the address; where the service listens  |
| ↳ `--follow <file>`                                 | Relay to the port written in this file, read again when it changes |
| ↳ `--route <prefix>=unix:<socket>`, `--route-always …` | Serve paths under `/prefix/` from a socket instead; `--route-always` whatever `--inject-if` says |
| ↳ `--inject <url>`, `--inject-if <file>`            | Add a `<script src>` to each page the browser loads; inject and route only while the file exists |
| ↳ `--usage <folder>`                                | Count the service's use in the folder: the time people spend with it, and each page and call, with a cookie of hi's the service never sees (`hi app usage` reads it) |
| ↳ `--key <key>`                                     | With `--link`, this key instead of a new one, so links already given out keep working |
| ↳ `--key-file <file>`                               | The same, with the key in a file: other users of the machine can read a command's options |
| ↳ `--detach`, `--json`                              | Run in the background; print JSON                    |
| `hi net expose ls [--json]`                         | What this machine is exposing                        |
| `hi net expose stop <name> | --all`                | Stop it now; `--all` stops every exposure you started by hand, and leaves the ones an app runs for itself |

See [Share a local service](/guide/workstation/expose/).

## hi people

See [hi_people.md](https://github.com/hi5sh/hi/blob/main/docs/specs/approved/hi_people.md). A person is an email: their Slack accounts in the apps' workspaces are found by it (the apps' Slack apps need `users:read.email`), so someone in two workspaces is one person. Each app keeps its own levels; the admin page's People shows them all.

| Command | What it does |
|---|---|
| `hi people` | Everyone, with their email, Slack accounts, SSH key, last sign-in by email, and level in each app |
| `hi people add <email> [--name <name>] [--slack <member ID>] [--outside] [--app <app>=owner\|developer\|contributor ...] [--invite]` | Add someone, with or without Slack; `--app` gives them a level (as their Slack account where the app's workspace has one); `--invite` emails them a sign-in link to each app |
| `hi people rm <email>` | Remove them from everything: every app's level, their SSH keys, their sign-ins, and the list |
| `hi people key <email> <public key>\|--remove` | Their SSH key, put into the dev box of every app where they're an owner or a developer |
| `hi people link <email> <member ID>` | Their Slack account, where Slack has another email for them |
| `hi people domains [<domain>[,<domain>]\|--none]` | The organisation's email domains: someone else is added with `--outside` |

## hi server mail

| Command | What it does |
|---|---|
| `hi server mail` | How the machine sends email, or that it sends none |
| `hi server mail set --host <host> --from <address> [--port <port>] [--security starttls\|tls\|none] [--user <name>] [--name <from name>]` | Send through an SMTP server: the organisation's relay, Google Workspace's, Microsoft 365's, Postmark, SES, Resend; the password on standard input. hi sends sign-in links and codes, and invitations, nothing else |
| `hi server mail test <address>` | Send a test email |
| `hi server mail off` | Send none: people sign in with Slack links |

With email set up, the dev page, the helper, and the admin page each take an email to sign in with: a link and a six-digit code, each good once, for 15 minutes.

## hi server chat

The org's chat: one address where people talk to models, with their chats
encrypted on the server. See the [guide](/guide/chat/).

| Command | What it does |
|---|---|
| `hi server chat` | On or off, its address, and this month in numbers |
| `hi server chat on [--who workspace\|channel\|team\|admins] [--channel <Slack ID>]` | Turn it on at `chat.<domain>`, and say for whom |
| `hi server chat on [--name <name> \| --host <host> \| --local] [--entrance <name>]` | Another name under the domain; an address that the IT team's proxy has with TLS; this machine alone; or on one of hi's entrances |
| `hi server chat off` | Stop it; the chats are kept |
| `hi server chat limit [<email>\|all] [--warn <dollars>\|off\|default] [--stop <dollars>\|off\|default]` | Dollars a month for each person, for one, or for the whole chat. hi's start is a warning at $20 and a stop at $40 |
| `hi server chat tokens <count>\|off` | Tokens a day for each person on the org's own models |
| `hi server chat models [<model>... \| default]` | Which of OpenRouter's models people see; `default` is hi's own pick |
| `hi server chat key [shared/<name> \| server]` | The key OpenRouter is paid with |
| `hi server chat search [shared/<name> \| openrouter]` | What searches the web: the org's Firecrawl key, or OpenRouter |
| `hi server chat code on\|off` | Whether models may run code, in a closed box |
| `hi server chat apps [on\|off] [--who admins\|all]` | Apps that people have built in the chat: whether, for whom, how many, and what they cost this month. Off keeps them |
| `hi server chat apps coder [claude\|codex] [on\|off] [--default] [--provider openrouter\|claude\|chatgpt] [--model M] [--fallback M\|off] [--effort L]` | The coders, and who pays each, as in `hi app member`. `--fallback off` waits for the plan. `--models` and `--efforts` are what people may choose, and `--from shared/<name>` is a shared Claude token for the plan |
| `hi server chat apps ai on\|off` | Whether apps may use AI models. Each asks its person first, and stops at its limit for the month |
| `hi server chat apps limit <which> <number>\|default` | `apps`, `awake`, `builds` for each person, `awake-all` and `builds-all`, `dollars` and `minutes` for a build, `ai` in dollars for an app's AI models a month, `plan` in percent of its week, `memory` and `data` in MB |
| `hi server chat apps rm <email> [<app>]` | Delete someone's apps, or one, with their data |
| `hi server chat people` | Who used it this month, and what it cost |
| `hi server chat rm <email>` | Delete the chats of someone who left |

Suppliers, the org's own rules, and what was used by day are on the admin
page, in Server → Chat.

## hi server agency

Organisations of AI agents that do work day and night, on one page. See the
[guide](/guide/agency/).

| Command | What it does |
|---|---|
| `hi server agency` | On or off, its address, and the agencies |
| `hi server agency on [--name <name> \| --host <host> \| --local] [--entrance <name>]` | Turn it on at `agencies.<domain>`, or change it; the choices are the chat's |
| `hi server agency off` | Stop it, with what runs now; the agencies are kept |
| `hi server agency limit <dollars>\|off` | Dollars a month for all agencies together |
| `hi server agency most <dollars>\|off` | The highest amount that a rule may let go without asking |
| `hi server agency builder <model>\|default` | The model that makes organisations with people |
| `hi server agency key [shared/<name> \| server \| chat]` | The key OpenRouter is paid with; the chat's until you say |
| `hi server agency search [shared/<name> \| openrouter \| chat]` | What searches the web; as the chat until you say |

## hi agency

On the server's machine. What needs a yes, and the rules for that, are on the
page only.

| Command | What it does |
|---|---|
| `hi agency` | The agencies, with what waits for people |
| `hi agency open [<name>]` | A link that signs you in on the page, once |
| `hi agency new <name> [--title <title>] [--owner <email>] [<what it is for>]` | A new agency; the Builder answers on its page |
| `hi agency show <name>` | Its roles and its work |
| `hi agency tell <name> [--role <role>] <text>` | Give a role a piece of work; `-` reads the text from stdin |
| `hi agency try <name> [--role <role>] <text>` | The same, as a rehearsal: nothing leaves |
| `hi agency pause <name>`, `resume <name>`, `end <name>` | Stop it for now, let it go on, or close it |
| `hi agency rm <name>` | Delete an agency that has ended, with all that it made |

## hi server talk

The voice: people talk with a chat, or with the coder on an app's dev page,
and can show it their screen. See [Talk](/guide/chat/#talk).

| Command | What it does |
|---|---|
| `hi server talk` | On or off, the model, and this month in minutes and dollars |
| `hi server talk on [--who admins\|all]` | Turn it on: for the server's owner and admins, to try it, or for everyone who has the chat or a dev page |
| `hi server talk off` | Turn it off. Talks that run end within a minute |
| `hi server talk model [<model> \| default]` | The live model, through OpenRouter. Without a name: the models it works with |
| `hi server talk limit <dollars>\|off\|default` | Dollars a month for each person on the dev pages; hi's start is 40. In the chat, the chat's limits count |

## hi server backups

One S3-compatible bucket for every app's snapshots, set once on the server. Each server has a folder of its own in the bucket, so several servers can share one. The admin page has the same, in the server's Backups tab.

| Command | What it does |
|---|---|
| `hi server firecrawl` | The apps' web reads: the keys and what Firecrawl says is left, the warnings, each app's month, and the web box |
| `hi server firecrawl [--country <code>\|off] [--monthly-credits <n>\|off] [--app-warn <percent>] [--warn-credits <n>\|off] [--warn-left <n>\|off]` | A country and a month's credits for every app; when an app's ops channel hears (a percent of its credits), and when the server's does (all apps past a number, a key with few credits left) |
| `hi server firecrawl [--local on\|off] [--local-countries <code>,...]` | Firecrawl Local in a web box on this machine reads first, at no credits, as a visitor from these countries |
| `hi server solidcraft [on\|off]` | SolidCraft, which reads STEP and other CAD files, in every app's boxes on this machine, and its editor for the apps' pages; `on` downloads it once. See [Show and edit 3D models](/guide/app/3d/) |
| `hi server endpoint` | The org's own model servers (a DGX farm's gateway, vLLM, llama.cpp): their models, which read pictures, the OpenRouter model each is, how many calls this machine sends at once, and where the Pages part reads |
| `hi server endpoint add <name> --url <url> --key shared/<name> [--at-once N]` | Add an endpoint, or change one; its key is a shared key in the vault |
| `hi server endpoint test\|remove <name>` | Read its models again and send each a test page; or send it nothing more |
| `hi server endpoint is <name>/<model> <openrouter model>` | The OpenRouter model it is: where its calls go when the endpoint is down |
| `hi server endpoint pages <name>/<model>\|openrouter` | Where the Pages part reads, at no cost on an endpoint |
| `hi server devcost` | The hourly cost of the people who build the apps, the rules that count their time on the dev pages, and each app's hours and cost this month, in the last 12 months, and in all |
| `hi server devcost [--rate <amount>] [--currency <code>] [--pause <minutes>] [--minimum <minutes>] [--round <minutes>] [--shortest <minutes>] [--daily <hours>\|off]` | Set the hourly cost and its currency (a three-letter code), and the rules: a pause that still counts, the least a session counts, what it rounds up to, the shortest visit that counts, and the most a person counts in a day (`off` turns a rule off). A change applies to all the history |
| `hi server devcost --defaults` | Back to hi's: 50 USD an hour, a pause of 30 min, at least 30 min rounded up to 15 min, visits from 1 min, at most 8 h a day |
| `hi server backups` | The bucket, the plan, and each app: where it copies, its last snapshot, its last copy, how many it keeps |
| `hi server backups --bucket s3:https://<host>/<bucket> [--region <r>] [--name <server>] [--take-over]` | Set the bucket; the keys are asked without echo (or `HI_S3_ACCESS_KEY_ID`, `HI_S3_SECRET_ACCESS_KEY`) and kept in the vault at `hi/server/backups`. hi writes `<name>/hi-server.json` there first, which checks the keys; `<name>` is the machine's short hostname by default. A folder another server wrote is refused, unless `--take-over` (this machine takes that server's place) |
| `hi server backups --bucket off` | Stop copying to it; what is in it stays |
| `hi server backups --at HH:MM --keep d,w,m --apps-default on\|off --limit-upload <KiB/s>\|off` | The plan: when the daily backup runs, how many daily, weekly, and monthly snapshots every app and the server keep (an app's own `--keep` wins), whether apps that haven't chosen are copied (on by default), and how fast uploads to the bucket may go |
| `hi server backups on\|off <app>... \| --all` | Copy these apps to the server's bucket, or not; snapshots on the machine go on either way |
| `hi server backups now [<app>... \| --server]` | Back up now and wait until it is in the bucket: every app that is copied and the server's state, the apps named, or (`--server`) the server's state alone |
| `hi server backups test-restore [<app>... \| --server]` | Restore the newest copy of each app that is copied, and the server's state (or those named), into a folder of its own; restic reads every file back; check it is the app's (or the server's, with its vault) and that its key opens with this vault's recovery key; then remove the folder. Nothing else changes |
| `hi server restore --from s3:https://<host>/<bucket>/<server> [--region <r>] [--apps-folder <dir>] [--no-apps] [--no-start] [--drill]` | On a new machine, after losing one: the server's folder, vault, and admin page's settings from the bucket, the vault opened with the recovery key and sealed for this machine, the bucket's folder taken over, and every app restored with its settings from that vault (left down: `hi app up` each, with a new NetBird setup key). Asks for the bucket's keys and the recovery key's words. `--drill` rehearses it while the old server still runs: all comes back, nothing starts, the folder stays the old server's, and the copy here has no bucket |
| `hi server backups run --daily` | The daily queue, which `hi-backups.timer` runs: each app that is up in turn (its snapshot, its copy, and once a week a check of the copy), then the server's state |

Every day `hi-backups.timer` (installed by the server as it starts; it replaces each app's own timer) backs the apps up one after another, then the server's own state: its folder, the vault as it is (encrypted), and the admin page's settings, never the vault's key file, to `<bucket>/<name>/server/`. Once a week `restic check` reads each copy in the bucket back, and once a month 1% of its data too. Each step is in the page's Recent runs.

Each app's copy is a restic repository at `<bucket>/<name>/apps/<app>/`, encrypted with the app's own key, with that key beside it sealed to the vault's recovery key. For Backblaze, a key per server limited to its folder (**File name prefix** `<name>/`) keeps one machine from deleting another's copies, and the bucket's lifecycle should keep prior versions for 30 days, or snapshots hi deletes keep costing space.

## hi server vault

Every secret hi keeps on the machine, encrypted on disk ([The server's vault](/guide/reference/vault/)). No command prints a value. The admin page has the same, in the server's Vault tab.

| Command | What it does |
|---|---|
| `hi server vault` | Open or locked, how it opens, what that protects against, and what to change |
| `hi server vault init [--unlock tpm\|file\|passphrase]` | Make it now, and move every secret file into it (`hi update` does) |
| `hi server vault recovery [--new]` | The owner, on a terminal on the machine: the recovery key, shown once, then forgotten; `--new` makes another and the old one stops working |
| `hi server vault unlock` | Open it with the passphrase or the recovery key, asked without echo; the server holds it open. With the recovery key on a moved machine, it opens by itself again after |
| `hi server vault lock` | The server forgets the key now; running boxes keep running, and one that starts waits for an unlock |
| `hi server vault unlock-with add\|remove tpm\|file\|passphrase [--yes]` | Add or remove a way it opens; removing the last way it opens by itself asks first |
| `hi server vault ls [<prefix>]` | Paths, versions, when, and names |
| `hi server vault history <path>` | Who changed which names, when |
| `hi server vault rollback <path> <version>` | An old version's values back, as a new version |
| `hi server vault forget <path> --version <n>` | Destroy one version's value, such as one that leaked; its entry stays |
| `hi server vault shared` | Each shared key, the apps given it, and the apps that use it |
| `hi server vault shared set <name>` | A key several apps use, such as one OpenRouter key, asked without echo; a new value reaches every app that uses it within a minute |
| `hi server vault shared give <name> <app>... [--take] [--coming]` | Let these apps use it, or take it back; `--coming` for an app about to move here with `hi app move` |
| `hi server vault shared rm <name>` | Remove it; refused while an app uses it |
| `hi server vault connect <prefix>/ vault://<mount>[/<path>] --address https://… [--login jwt\|approle] [--role <name>] [--auth-mount <path>] [--namespace <ns>] [--ca <file>] [--secret-id-ttl 30d]` | Read a team's OpenBao or Vault there, read only; prints what its owners run once |
| `hi server vault disconnect <prefix>` | Stop reading it, and forget the login; refused while an app takes from it |
| `hi server vault login [<prefix>] [--new-key]` | Whether hi logs in to each team store, and what to hand its owners; `--new-key` makes a new key pair, the old one working until they swap it |
| `hi server vault move vault://<mount> --address https://… [--login jwt\|approle] [--role <name>] [--auth-mount <path>] [--namespace <ns>] [--ca <file>]` | Keep hi's own paths in a team's store instead: copied, read back, and switched; the vault's copy stands in while it's away |
| `hi server vault move --forget [--yes]` | Forget the vault's copy of hi's moved paths |

## hi server sites

| Command | What it does |
|---|---|
| `hi server sites` | The sites every app's dev box reaches, whether the organisation's domains are on, and sites the owners of several apps allowed |
| `hi server sites allow <site> [--why <what for>]` | A site, and its subdomains, for every app's dev box, at once |
| `hi server sites remove <site>` | Off every app's list, unless an app's owners allowed it themselves |
| `hi server sites org on\|off` | The organisation's domains (`hi people domains`) on every dev box's list: on by default. An app's own production stays an ask |

The admin page's Network has the same, under **The dev boxes' sites**.

## hi adduser

```sh
hi adduser <name>    # Ubuntu adduser, plus the render and video groups
```
