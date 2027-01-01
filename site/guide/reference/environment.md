---
title: Environment and files
description: The environment variables hi reads and the files it writes.
---

## Environment variables

| Variable                | Used for                                                          |
|-------------------------|-------------------------------------------------------------------|
| `HI_COMPUTE_PROVIDER`   | Default provider for `hi compute`: `colab`, `hf`, `runpod`, or `shadeform` |
| `HI_HF_NAMESPACE`       | Hugging Face account to bill; overrides `hi compute billing`      |
| `HF_TOKEN`              | Hugging Face token; otherwise read from the token file            |
| `HF_TOKEN_PATH`         | Where to find the Hugging Face token file                         |
| `HF_HOME`               | Hugging Face folder; the token is `$HF_HOME/token`                |
| `HF_ENDPOINT`           | Another Hugging Face API endpoint; `hi data run` and `env` set it to the server's proxy |
| `HI_DATA_ENDPOINT`, `HI_DATA_TOKEN` | In a `hi compute run --data` job: the server's public data proxy and the run token (an encrypted secret); the script gets them as `HF_ENDPOINT` and `HF_TOKEN` |
| `HI_BOX`                | Set inside a `hi box`; with `--data`, the box also has `HF_ENDPOINT` and a placeholder `HF_TOKEN` |
| `RUNPOD_API_KEY`        | RunPod API key; otherwise read from `~/.runpod/config.toml`       |
| `SHADEFORM_API_KEY`     | Shadeform API key; otherwise read from `~/.config/hi/shadeform_key` |
| `HI_NETBIRD_SETUP_KEY`  | Setup key for `hi net` in scripts                                 |
| `NETBIRD_API_TOKEN`     | NetBird Admin token for `hi net expose --domain` and `--allow-ip`, and `hi app domain` |
| `HI_Q_BASE_URL`, `HI_Q_MODEL`, `HI_Q_API_KEY` | `hi q`: an OpenAI-compatible endpoint, its model, and key |
| `OPENAI_API_KEY`, `OPENAI_BASE_URL` | `hi q`: OpenAI, or another endpoint with an OpenAI key |
| `OPENROUTER_API_KEY`    | `hi q`: OpenRouter                                                |
| `ANTHROPIC_API_KEY`, `ANTHROPIC_BASE_URL` | `hi q`: the Anthropic API, or another endpoint for it        |
| `SHELL`, `HISTFILE`     | `hi q`: the shell that runs commands, and its history file        |
| `ZDOTDIR`               | `hi q --setup`: where zsh's `.zshrc` is, if not your home folder  |
| `HI_Q_STATE`, `HI_Q_SHELL`, `HI_Q_PID` | Set by the shell integration; `hi q` trusts the state file only inside `~/.local/state/hi/q/` |
| `TMUX`, `TMUX_PANE`     | `hi q`: inside tmux, the pane's last 100 lines are context        |
| `VISUAL`, `EDITOR`      | `hi q`: the editor behind `e`                                     |
| `HI_TEMPLATES_DIR`      | `hi init`: a folder of extra template layers, for template authors |
| `HI_BUNDLES_DIR`        | `hi agent --bundle`: a folder of extra bundles                    |
| `HI_AGENT`              | `hi compute`: the name of the coding agent running hi, which approvers see; Claude Code is recognised without it |
| `CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `HERMES_HOME` | `hi agent`: where Claude Code, Codex, and Hermes keep their sign-in and settings; default `~/.claude`, `~/.codex`, `~/.hermes` |
| `HI_CHAT_DIR`           | Where the org's chat keeps its files; default `chat` in the server's folder |
| `HI_AGENCIES_DIR`       | Where the agencies keep their files; default `agencies` in the server's folder |
| `HI_ORG_DIR`            | Where `hi server` keeps its state                                 |
| `HI_APPS_DIR`          | Where `hi app` keeps apps; default `~/.local/share/hi/apps`      |
| `HI_ADMIN_DIR`          | Where the admin page keeps its files; default `~/.local/share/hi/admin` |
| `HI_VAULT_DIR`, `HI_VAULT_KEY_DIR` | Where the vault and its key file are; default `~/.local/state/hi/vault` and `~/.config/hi/vault-key` |
| `BAO_ADDR`, `VAULT_ADDR` | `hi server vault connect` and `move`: the store's address, without `--address` |
| `HI_APP_OPENROUTER_API_KEY` | `hi app new --from`: the app's own OpenRouter key, so the file holds no secrets |
| `HI_APP_CLAUDE_TOKEN`, `HI_APP_CHATGPT_AUTH` | `hi app new --from`: a member's Claude token, and a ChatGPT `auth.json` for members on ChatGPT |
| `HI_APP_S3_ACCESS_KEY_ID`, `HI_APP_S3_SECRET_ACCESS_KEY` | `hi app backups --offsite`: the bucket's keys, instead of asking |
| `HI_S3_ACCESS_KEY_ID`, `HI_S3_SECRET_ACCESS_KEY` | `hi server backups --bucket`: the bucket's keys, instead of asking |
| `HI_ACTOR`              | Who a change to the vault is recorded as, in place of `$USER`; the admin page sets it to the person signed in |
| `ANTHROPIC_MODEL`       | `hi agent claude`: the model, when Claude Code's settings name none |
| `DO_NOT_TRACK`, `DISABLE_TELEMETRY` | `hi skill`: no searches or audits from skills.sh |
| `HI_SKILLS_SH_URL`, `HI_SKILL_RAW_URL`, `HI_SKILL_GIT_BASE` | `hi skill`: other addresses for skills.sh, for raw files (default `https://raw.githubusercontent.com`), and for cloning `owner/repo` (default `https://github.com/`); for a mirror |
| `HI_INSTALL_DIR`        | Installer: where to put `hi`                                      |
| `HI_VERSION`            | Installer: which release to install                               |
| `HI_PROFILE`            | Installer: the file that gets the `PATH` line; default `~/.profile` |
| `XDG_CONFIG_HOME`       | Base of `hi`'s config folder; default `~/.config`                 |
| `XDG_STATE_HOME`        | Base of `hi`'s state folder; default `~/.local/state`             |
| `XDG_DATA_HOME`         | Base of `hi`'s data folder (apps, bundles, the machine's domain); default `~/.local/share` |
| `XDG_CACHE_HOME`        | Base of `hi`'s cache folder; default `~/.cache`                   |

## In an app's box

hi sets these for the app's code, in production and on Stage. An app
reads them; it does not set them, except `HI_WORKERS_GRACE`.

| Variable                | Holds                                                             |
|-------------------------|-------------------------------------------------------------------|
| `HI_SLOT`               | Which copy this is: `production`, or `preview` (Stage)            |
| `PORT`, `HOST`          | Where the app listens: the port, and `0.0.0.0`                    |
| `OPENROUTER_BASE_URL`, `OPENROUTER_API_KEY` | The [models](/guide/app/keys/): hi's address for OpenRouter, and a placeholder key |
| `FIRECRAWL_API_URL`, `FIRECRAWL_API_KEY` | [Web pages](/guide/app/web/): hi's relay to Firecrawl, and a placeholder key; the dev box has them too |
| `SOLIDCRAFT_CLI`        | The CAD program, when [3D models](/guide/app/3d/) are on; the dev box has it too |
| `HI`                    | hi in the box, for `"$HI" app job …`                             |
| `HI_DATA_DIR`           | The folder for the data the app keeps; see [data](/guide/app/data/) |
| `HI_PUBLIC_URL_FILE`    | A file that holds the app's own address                           |
| `HI_SETTINGS_DIR`, `HI_SETTINGS_FILE` | The app's [settings](/guide/app/keys/): one file per setting (`/run/hi/settings`), and all of them as `NAME='value'` lines (`/run/hi/settings.env`); the dev box has them too |
| `HI_JOBS_DIR`           | Where the app reports the progress of its long work, as `<job>.json` |
| `HI_WORKERS_FILE`       | Background workers run while this file exists                     |
| `HI_WORKERS_GRACE`      | A setting (`hi app env <name> HI_WORKERS_GRACE=120`): how long the workers get to stop at a release; default 30 seconds, at most 300 |
| `HI_SAY_URL`            | Where the app posts a message for hi to send to its Slack channel |
| `HI_KNOWLEDGE_URL`      | Where the app reads its [knowledge](/guide/app/slack-channels/): the Slack channels it records, and their memory |
| `HI_SLACK_URL`          | The same as `HI_KNOWLEDGE_URL`, under its old name                |
| `HI_MODELS_URL`         | In the dev box: the org's own [models](/guide/app/keys/) (an endpoint, as `dgx/<model>`), and only those |

## In a best-of run

`hi agent best-of` sets these for the commands you give it; see
[validation](/guide/autoresearch/validation/).

| Variable                | Holds                                                             |
|-------------------------|-------------------------------------------------------------------|
| `HI_BEST_OF_RUN`        | The run's name                                                    |
| `HI_PROJECT`            | Your checkout                                                     |
| `HI_VALIDATE`           | `1` while `--validate` runs                                       |
| `HI_VALIDATE_DATA`      | The validation folder                                             |
| `HI_FOLD`, `HI_FOLDS`   | For `--fold`: the new fold's number, and how many folds there are |

## Files hi writes

| Path                                        | Contents                                             |
|---------------------------------------------|------------------------------------------------------|
| `~/.local/bin/hi`                           | The `hi` binary                                      |
| `~/.local/bin/.hi.previous`                 | The `hi` from before the last update, for `hi update --back` |
| `~/.config/hi/compute.json`                 | The account chosen with `hi compute billing`         |
| `~/.runpod/config.toml`                     | The RunPod API key from `hi login runpod` (`apiKey`, mode 0600), shared with runpodctl |
| `~/.local/state/hi/compute/instances.json`  | Instances `hi` started: name, provider, start, limit |
| `~/.local/state/hi/compute/<name>.watch.log` | Log of the Colab lifetime watcher                   |
| `.agents/skills/<name>/`, `.claude/skills/<name>` | Agent skills, from `hi skill`                  |
| `skills-lock.json`                                | Each skill's source and commit (shared with `npx skills`) |
| `~/.config/hi/skills.json`                        | The same for skills added with `--global`      |
| `~/.config/hi/shadeform_key`                | The Shadeform API key from `hi login shadeform` (mode 0600) |
| `~/.config/hi/org.json`, `~/.config/hi/device_key`    | The server this device joined, its stored key, and this device's private key (`hi server join`) |
| `~/.config/hi/q.json`, `~/.config/hi/q-key` | The model chosen with `hi q --setup`, and its key (mode 0600) |
| `~/.local/state/hi/q/log.jsonl`             | Commands `hi q` ran: time, folder, prompt, class, exit status; no output |
| `~/.local/state/hi/q/server.json`           | Whether the connected server serves a model, checked at most hourly, and a failure for five minutes |
| `~/.local/state/hi/q/notes.json`            | For each `.hi5/q.md`, the content you allowed or refused |
| `.hi5/q.md` (in a project)                | Notes for `hi q`, used after you allow them             |
| `~/.local/state/hi/box/<name>/`             | A box: `box.json`, its worktree (`work/`), home folder (an agent's result in `home/.hi-agent/`), allowlist (`allow`), and `network.log` |
| `~/.local/state/hi/box/domains.json`        | Projects' extra domains you allowed or refused          |
| `~/.config/hi/box-claude-token`             | The token from `hi agent token claude` (mode 0600); only the box proxy reads it |
| `~/.config/hi/gemini-api-key`               | The key from `hi agent token gemini` (mode 0600); it never enters a box |
| `~/.config/hi/heartbeat.json`               | This machine's heartbeat from `hi heartbeat`: the URL, the interval, and the last one (mode 0600) |
| `~/.local/share/hi/models/`                 | Models `hi serve` downloaded; `hi serve models` lists them |
| `~/.local/state/hi/reviews/<id>/`, `~/.local/state/hi/brainstorms/<id>/` | Reports from `hi agent review` and `hi agent brainstorm` |
| `~/.config/hi/serve/<name>/`                | A local server's keys, from `hi serve llm --share` or `--org`; `hi serve key` shows the shared one |
| `~/.local/state/hi/q/last.json`             | The last conversation, for `hi q -c`; mode 0600       |
| `~/.local/state/hi/q/shell-<pid>`           | With shell integration: that shell's last 30 commands and exit status, and commands handed between it and `hi q`; removed after the shell exits |
| `~/.bashrc`, `~/.zshrc`                     | Two lines for the shell integration, added by `hi q --setup` after asking |
| `~/.cache/hi/templates/<source>/<commit>/`  | Server templates, cached after their signature was checked; deleted by `hi server leave` |
| `.hi5/template.json` (in a project)       | What `hi init` generated: template, versions or commits, and file hashes; no paths or names |
| `docs/upgrades/<version>.md` (in a project) | From `hi init --update`: template changes to the project's own files, for an agent to apply; delete it afterward |
| `~/.local/share/hi/domain.json`             | The machine's domain from `hi net domain`: the domain, zone, DNS provider and its token, and the Let's Encrypt email (mode 0600); in the [vault](/guide/reference/vault/) at `hi/machine/dns` on a machine with one |
| `~/.local/state/hi/vault/`                  | The [vault](/guide/reference/vault/): every secret hi keeps on a machine with a server or apps, encrypted |
| `~/.config/hi/vault-key/key`                | The vault's key file, where it opens with one (mode 0400) |
| `~/.local/share/hi/certs/`                  | The domain's wildcard certificate, shared by the machine's apps |

In a project, `hi data get` records its downloads in `.hi5/data.json`:
each repository, the commit, the folder, and the filters. Commit it with
the code that uses the data.

`hi net expose` keeps each running exposure in
`~/.local/state/hi/net/expose/<name>.json` (mode 0600: the address, port,
lock, password or PIN, process, and end time), removed when it stops, and
a background exposure's request log next to it.

## Files hi reads from other tools

| Path                                        | Owner                                                |
|---------------------------------------------|------------------------------------------------------|
| `~/.cache/huggingface/token`                | The `hf` CLI's sign-in                               |
| `~/.config/colab-cli/token.json`            | The Colab CLI's sign-in; `hi` only checks it exists  |
| `~/.runpod/config.toml`                     | runpodctl's `apiKey`                                 |
| `~/.ssh/id_ed25519`, `~/.ssh/id_ecdsa`      | Your SSH key, for shells and tunnels                 |

`hi` never prints provider tokens. It stores them only for providers without
a sign-in tool of their own: RunPod, in RunPod's standard file,
Shadeform, in `~/.config/hi/shadeform_key`, and the `hi q` model's key, in
`~/.config/hi/q-key`.

## On a server

The server keeps everything in its state folder (`hi server --dir`, default
`~/.local/state/hi/org`), readable only by its account:

| File                       | Contents                                                       |
|----------------------------|----------------------------------------------------------------|
| `config.json`              | The listen address and server settings, such as `expose_listen` |
| `state.json`               | Users, devices, requests, leases, and template sources         |
| `keys.json`                | Provider keys, the model key (`ai`), template source tokens, and Hugging Face tokens (`data:<org>`); in the [vault](/guide/reference/vault/) at `hi/server/keys` once the machine has one, like `slack.json` |
| `data_usage.jsonl`         | One line per `hi data` download or Xet grant: user, device, repository, file, size |
| `ai.json`                  | `hi server ai`: the upstream URL, default model, keyless or not, and on or off |
| `ai_usage.jsonl`           | One line per model request: user, device, model, tokens, cost, status; no messages |
| `server_key`               | The key the server signs template bundles with                 |
| `policy.json`              | Groups, limits, budgets, template access, and data patterns    |
| `audit.jsonl`              | Every request, decision, start, stop, template change, data token, and exposure |
| `templates/<source>.git`   | Mirrors of the template sources                                |

## On remote machines

`hi compute serve` keeps its state on the machine in `~/.hi/state` and its
logs in `~/.hi/logs/`, which `hi compute logs` shows. On Colab, the model and
the llama.cpp build live in `/content/hi/`.
