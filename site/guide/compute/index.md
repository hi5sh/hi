---
title: How hi compute works
description: The ideas behind hi compute - providers, runs and instances, hardware names, names, and the limits that keep costs in check.
---

`hi compute` rents a machine from a provider, lets you use it as if it were
local, and gives it back. It hides each provider's own tool behind one set of
commands, but it does not pretend they are the same: hardware names and
prices stay the provider's own.

[See it in action](/compute/): a short demo, then how it works.

{% include diagram.html name="compute" %}

## Runs and instances

`hi compute` handles two kinds of work with the same commands:

| Kind         | Started with       | Ends when                                 | Good for                                   |
|--------------|--------------------|-------------------------------------------|--------------------------------------------|
| **Run**      | `hi compute run`   | Its script or command finishes            | Training, evaluation, batch jobs, experiments |
| **Instance** | `hi compute up`    | You stop it, or it reaches `--max`        | Shells, notebooks, web apps, model servers |

[`hi serve llm`](/guide/compute/serve/) starts an instance that runs a model
server for you (`hi compute serve` is another name for it), or with
`--on local` serves the model on this machine. Runs and instances share `ls`, `status`, `logs`, `stop`, and the same limits.

## Providers

| Provider                                        | How hi talks to it           | Strengths                                                     |
|-------------------------------------------------|------------------------------|---------------------------------------------------------------|
| [Google Colab](/guide/compute/colab/)           | The Colab CLI                | Prepaid compute units on Pro+, 96 GB G4 GPUs, 176 GB RAM      |
| [Hugging Face Jobs](/guide/compute/hugging-face/) | The Jobs REST API          | Pay per minute, any container image, detached runs, secrets, HTTPS endpoints |
| [RunPod](/guide/compute/runpod/)                | The REST API v2              | A wide range of GPUs, SSH straight into the pod, any container image |
| [Shadeform](/guide/compute/shadeform/)          | The REST API                 | GPUs from many clouds on one bill, each type at its cheapest free offer, SSH into a whole VM |

```sh
hi compute providers    # which providers are signed in
hi compute hardware     # every provider's hardware, memory, and price
```

## Which provider is used

`hi` picks the provider in this order:

1. `--on colab`, `--on hf`, `--on runpod`, or `--on shadeform` on the command.
2. The `HI_COMPUTE_PROVIDER` environment variable.
3. The hardware name, when only one of the providers you are signed in to
   has it: `--gpu G4` only exists on Colab, `--gpu a10g-small` only on
   Hugging Face, `--gpu rtx-4090` only on RunPod.
4. The only provider you are signed in to.

If none of these decides, `hi` asks you to add `--on`.

## Hardware names

Use the names from `hi compute hardware`. `hi` checks the name before calling
the provider, because an unknown name can otherwise fall back to other
hardware: the Colab CLI once turned an unknown GPU into an A100.

| Memory you need | Colab   | Hugging Face                   |
|-----------------|---------|--------------------------------|
| 16 GB           | `T4`    | `t4-small`, `t4-medium`        |
| 24 GB           | `L4`    | `a10g-small`, `l4x1`           |
| 40–80 GB        | `A100`, `H100` | `l40sx1` (48 GB), `a100-large` (80 GB) |
| 96 GB           | `G4`    | `rtx-pro-6000`                 |
| More            |         | `h200` (141 GB) and multi-GPU flavors |

## Names

Every instance has a name. Choose one with `--name`, or `hi` makes one from
the hardware, such as `t4-3fa1`. A run has a name only when you give it
one; without it, use its job ID on Hugging Face. Names are up to 32
lowercase letters, digits, and hyphens, starting with a letter. Refer to an instance by its name or by `provider/name`, and to a
Hugging Face job also by its ID:

```sh
hi compute ssh box
hi compute ssh colab/box
hi compute logs hf/6ab97cba6b030d633f69a5ea
```

## Limits and confirmation

Every run and instance has a maximum lifetime, `--max`, in hours (`2`) or with
a unit (`30m`, `2d`). Instances default to 4 hours and runs to 1 hour; Colab
allows at most 24 hours. `--max none` means no limit, after a warning you must
confirm. Paid hardware asks
you to confirm before it starts. [Costs, limits, and billing](/guide/compute/billing/)
explains how each provider enforces the limit.

Add `--dry-run` to any `up`, `run`, or `serve` to see the exact provider
command or API request without starting anything.

## The guided menu

Run `hi compute` with no arguments in a terminal for a guided menu:

- A **Running** panel at the top shows your machines and how long each has
  left; `no time limit` is highlighted.
- Every provider is listed; choosing one you are not signed in to signs you
  in first (for RunPod and Shadeform, by asking for the API key).
- Choose with the arrow keys and Enter; the list stays put and only the
  marker moves. A long list, such as Hugging Face's hardware, has a search
  field: just type, for example `a10`. In a short list, press `/` to
  filter, or a number key to jump.
- Text answers are checked as you type them, so a lifetime like `soon` is
  flagged before anything happens.
- Each answer stays on screen as a `✔` line, so you can see the choices you
  made.
- Before anything costs money, a summary card shows the provider, hardware,
  price, who pays, the time limit, and the equivalent command. The default
  answer is **No**. Machines without a time limit get an amber warning.
- Esc goes back a step; Ctrl+C leaves the menu.

Every action prints the command it runs, so you learn the flags as you go.
When the output is not a terminal, the menu falls back to numbered questions;
when the input is not one, `hi compute` prints its usage instead.

## Commands at a glance

| Command                                   | Does                                           |
|-------------------------------------------|------------------------------------------------|
| `hi compute up`                           | Start an instance                              |
| `hi compute run <script.py>`              | Run a script to completion, streaming its logs |
| `hi compute run <image> -- <command>`     | Run a container command (Hugging Face)         |
| `hi serve llm <model>`                    | Serve a model with an OpenAI-compatible API, rented or `--on local` |
| `hi compute ssh <name>`                   | Open a shell or run one command                |
| `hi compute tunnel <name> <port>`         | Forward a port to localhost                    |
| `hi compute ls`, `status <name>`          | What is running, and details                   |
| `hi compute logs <name>`, `wait <name>`   | Output, and waiting for runs to finish         |
| `hi compute stop <name>`                  | Stop and release                               |
| `hi compute billing`                      | Who pays, and the Colab balance                |
| `hi compute providers`, `hardware`        | Which providers are ready, and their hardware  |
| `hi compute requests`, `extend`, `live`   | Requests, more time, and a live view when a [server manages compute](/guide/compute/managed/) |

The [command reference](/guide/reference/commands/) lists every option.
