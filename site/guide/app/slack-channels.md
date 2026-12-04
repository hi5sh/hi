---
title: Record Slack channels
description: "How a hi app records Slack channels it takes no part in: the owners add a channel, hi keeps its messages, threads, files and canvases, the app's memory takes them in, and the app's code reads and searches them through hi without a Slack token."
---

An app can record Slack channels other than its own: each product's
channel, say. The app takes no part there. hi reads the channel and
keeps what is said, and the app reads and searches it through hi.

- hi keeps each message, thread, shared file and canvas.
- The app's memory (Hindsight, a bank of its own) takes them in, so a
  search finds them.
- The app holds no Slack token. Its code reads at `$HI_SLACK_URL`.
- `@hi` posts a welcome in the channel, so everyone in it knows.

The app's own channel is not one of these: there the lead talks with
the people. A recorded channel is one `@hi` only listens in.

## Add a channel

Only the app's owners add and remove channels. An owner does it on the
dev page, in the **Slack** view. An admin of the machine can do it for
an owner:

```sh
hi app slack ingest payments                                   # the channels, and how far each is
hi app slack ingest payments add C0123ABCD --by U07OWNER1 --label lamp
hi app slack ingest payments add C0123ABCD --by U07OWNER1 --from 90d
hi app slack ingest payments remove C0123ABCD
```

Before a channel can be added:

- The app uses the server's Slack app, `@hi`: `hi app slack shared <app>`.
  An app with a Slack app of its own records no channels.
- `@hi` is in the channel: type `/invite @hi` there.
- The owner who adds it is in the channel.

The command takes:

| Option | What it is |
|---|---|
| `<channel>` | The channel's ID (`C0123ABCD`) or its link (in Slack: the channel's name, Copy link) |
| `--by <owner>` | The owner who adds it: a Slack member ID or an email address |
| `--label <name>` | A short name, such as the product's. A search can ask for a label |
| `--from now\|7d\|30d\|90d\|all\|<date>` | How much of the channel's history hi reads. `now` reads none |

With history (`--from` other than `now`), the command first says how
much there is to read. The same command with `--yes` adds the channel.

hi refuses the app's own channel, the server's ops channel, and another
app's own channel.

When a channel is removed, `@hi` says goodbye there. Its log stays.

## Is it done?

`hi app slack ingest <app>`, `hi dev slack` in the dev box, and the Slack
view show two lines for each channel:

- **Slack ✓**: hi has all the history the owners asked for, and read
  Slack in the last 40 minutes. New messages come in as they are written.
- **Memory ✓**: the memory has each conversation and file. A new
  message is in memory a few minutes after it is written.

## Read from the dev box

```sh
hi dev slack                                 # the channels, and whether each is done
hi dev slack recall "what was decided about the timer?" --channel prod-lamp
hi dev slack ask "list the open questions" --label lamp
hi dev slack messages prod-lamp --since 7d   # --json for what the app gets
hi dev slack file F0123ABCD ./spec.pdf       # a shared file or a canvas
```

The agents in the dev box have a skill for this, `hi-dev-slack`.

## Read from the app's code

Production, Stage and the dev box have `HI_SLACK_URL`. The calls are
plain HTTP, and reading changes nothing.

| Call | Gives |
|---|---|
| `GET /channels` | The app's channels, with their status |
| `GET /messages?channel=<id or name>&since=7d` | Messages, oldest first; `thread=<ts>` gives one thread whole |
| `GET /files/<file id>` | A shared file, or a canvas as HTML |
| `POST /recall` | What people said that answers a question, with where each came from |
| `POST /reflect` | An answer written from the memory. Slower, and one model call |

`recall` and `reflect` take a JSON body. `channel`, `channels` or
`labels` narrow the search:

```json
{"query": "what must the OCR read?", "channel": "dev-ocr"}
{"query": "dimming", "labels": ["lamp"]}
```

A search never reaches a channel the app no longer records, or another
app's.

`messages` goes no further back than the history the app's owners asked
for (`--from`), even when another app asked for more of the same channel.

## Private channels

When the app reads for a person (a search they typed, a page they see),
it sends the header `X-Hi-For` with that person's email address. The
app gets the address from hi's sign-in, in the request header
`X-Hi-Email` (see `hi app users` in the
[command reference](/guide/reference/commands/)). hi then leaves out a
private channel that person is not in.

Without the header the app reads all its channels: for its own work,
such as a nightly summary. Do not show such a summary of a private
channel to people outside it.
