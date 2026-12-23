---
title: Download your team's data
description: Download your team's private Hugging Face datasets, models, and buckets with hi data, through the server, without a Hugging Face token on your machine.
---

`hi data` downloads the private Hugging Face datasets, models, and buckets
of your team's organizations. The server keeps the Hugging Face tokens;
your machine never gets one. It runs the official `hf` tool, pointed at
the server.

```sh
hi data                          # search, pick one, download it
hi data ls                       # everything you may download
hi data get acme/bars-1d      # straight to ./data/bars-1d
```

You need a machine connected to your team's server (`hi server join`) and `hf`:

```sh
pip install -U huggingface_hub   # or: uv tool install huggingface_hub
```

[See it in action](/data/): a short demo, then how it works.

{% include diagram.html name="data" %}

## Find what you need

`hi data` in a terminal shows a list with a search field. Type words in any
order, such as `gemma 27b` or `dataset fin`. Every word must match. Arrows
move, Enter picks one, and Esc clears the search, then leaves. hi then asks
for the folder and shows the size before it downloads.

```sh
hi data ls                       # kind, name, size, and last update
hi data ls acme --kind bucket # one organization, one kind
hi data ls --json                # for scripts and agents
hi data info acme/finset2     # size, file count, and the largest files
```

When a dataset, a model, or a bucket share a name, put `dataset:`,
`model:`, or `bucket:` in front, as in `hi data get bucket:acme/fdb`.

## Download

```sh
hi data get acme/finset2                          # into ./data/finset2
hi data get acme/ranker --to models/ranker        # another folder
hi data get acme/bars-1d --revision v2            # a branch, tag, or commit
hi data get acme/fdb --include 'runs/2026-09/*'   # only some files; repeat for more
hi data get acme/fdb --exclude '*.tmp'
```

Datasets and models download with `hf download`, buckets with
`hf buckets sync`. Buckets have no revisions. Running `hi data get` again
fetches only what is missing or changed, so an interrupted download
continues where it stopped.

## Keep track in a project

In a project made with `hi init` (any folder with a `.hi5` folder), `hi
data get` records what it downloaded in `.hi5/data.json`: the repository,
the exact commit, the folder, and the filters. Commit the file, and a
teammate gets the same files with:

```sh
hi data get        # no name: everything .hi5/data.json records, at the recorded commits
```

A branch or tag is pinned to the commit it pointed to at the time, so a
backtest can always be traced to its data. Buckets keep no history; their
entry records the file list, and `hi data get` warns when the bucket has
changed since. `--no-record` downloads without recording.

## Use the data in code

`hi data run` runs a command that reads your team's data directly, without
a download step first:

```sh
hi data run -- python backtest.py
hi data run -- jupyter lab
```

In it, the usual Hugging Face code works with private repositories:

```python
from datasets import load_dataset
bars = load_dataset("acme/bars-1d", split="train")

import pandas as pd
fills = pd.read_parquet("hf://datasets/acme/fills/2026-09.parquet")

from transformers import AutoModel
model = AutoModel.from_pretrained("acme/ranker")
```

For a whole shell session:

```sh
eval "$(hi data env)"   # sets HF_ENDPOINT and HF_TOKEN; the token lasts a day
```

## In a box

Boxes from [`hi box`](/guide/box/) and [`hi agent`](/guide/agent/) hold no
credentials. With `--data`, the box's own `hf` and Python code can still
read your team's data:

```sh
hi box run --data -- python train.py
hi agent claude --data "train the ranker on acme/bars-1d"
```

The box gets a placeholder token; hi's proxy outside the box adds the real
one on the way to the server, and allows Hugging Face's download hosts.

`--data` doesn't go with `--network open`: a page the agent reads could
tell it to send the data out. Use a separate box for the data work.

## On a rented GPU

`hi compute run --data` downloads your team's data into `data/<name>` on
the instance before the script starts. Add a folder or pattern after the
name to fetch only part of it:

```sh
hi compute run --gpu a10g-small --data acme/bars-1d train.py
hi compute run --gpu a10g-small --data 'acme/fdb/runs/2026-09/*' train.py
```

On Hugging Face Jobs, the server opens a narrow public address with
NetBird for the run and gives the job a token that reads only the
repositories you named, so the script can also call `load_dataset` for
them. On Colab, or if the server can't open one (hi says so), hi sends
signed links that need no token. See [Run a script](/guide/compute/run/#your-teams-data).

## On a machine you SSH into

`hi compute up --data` gives a RunPod or Shadeform machine the repositories
you name, through the same public address, until its `--max`:

```sh
hi compute up --on runpod --gpu rtx-4090 --name train --max 4h --data acme/bars-1d --data acme/ranker
hi compute ssh train -- hf download --repo-type dataset acme/bars-1d --local-dir data/bars-1d
```

Before the machine starts, hi asks the server for a token that reads only
those repositories, so a refusal costs nothing. Once the machine is up, hi
writes `HF_ENDPOINT` and the token as `HF_TOKEN` into `~/.hi/data.env` on
it (readable only by you), over SSH, and its shells load that file. The token
never appears in the provider's console. `hf download`, `load_dataset`,
and `from_pretrained` then work there for those repositories. RunPod's
images don't come with `hf`, and their Python refuses a plain `pip install`;
install it in a virtual environment:

```sh
hi compute ssh train -- 'python3 -m venv ~/venv && ~/venv/bin/pip install -q huggingface_hub datasets'
hi compute ssh train -- ~/venv/bin/hf download --repo-type dataset acme/bars-1d --local-dir data/bars-1d
```

A repository you didn't name answers with an error about the token's
permissions.

- Name whole repositories; download parts of them on the machine with
  `hf download --include`.
- Not on RunPod's Community Cloud: those are third-party hosts, so hi
  refuses.
- `--no-wait` can't be used: hi hands the machine its token once it is up.
  Through a team server that manages the provider, the start still needs
  its approval.
- With `--max none`, the token lasts 24 hours. No token lasts longer than
  7 days. `hi compute extend` gives the machine more time, but not its
  token: the data stops at the first `--max`.

## What the server does

```text
your machine                       server                        Hugging Face
hi data get ──── asks for a ─────▶ checks your group
                 hi data token     
hf download ──── with the token ─▶ swaps in your team's token ──────▶ the Hub's API
            ◀──────────────────── answers and redirects
            ◀──────────────────────── large files, straight from the CDN
```

- The server passes on only calls that read one repository or bucket:
  nothing that uploads, deletes, or changes settings.
- The hi data token works only against your server, for a day. It is not
  tied to your machine: whoever has it and reaches the server can use it,
  so don't share it. `hi data get` asks for one limited to a single
  repository. Removing your machine or user ends it at once.
- Large files come straight from Hugging Face's storage, so big downloads
  don't go through the server. Small files that a repository keeps in git,
  such as a `config.json`, pass through it, and it doesn't keep them.
- The server records who downloaded what.

## For admins

On the server box, connect an organization with a token that can read it.
A fine-grained, read-only token limited to the organization is best:

```sh
hi server data add acme           # asks for the token; it shows as *
hi server data add acme name2     # one token for several organizations
hi server data                       # a menu: add, test, remove
hi server data list                  # organizations and what they hold
hi server data test                  # check every token now
hi server data add acme --token-file token.txt   # without a terminal
hi server data remove name2
```

Every group can read everything by default. To limit a group, list
patterns in `policy.json` (`hi server policy edit`); an empty list allows
nothing:

```json
"students": { "data": ["acme/bars-1d", "acme/public-*"] }
```

Token grants are in the audit log (`hi server audit`), and every download
is in `data_usage.jsonl` in the server's state folder.
