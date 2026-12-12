---
title: Record Slack channels
description: "How a hi app records Slack channels it takes no part in, as its knowledge: the owners add a channel, hi keeps its messages, threads, files and canvases, the app's memory takes them in, and the app's code reads and searches them through hi without a Slack token."
---

An app can record Slack channels other than its own: each product's
channel, say. The app takes no part there. hi reads the channel and
keeps what is said, and the app reads and searches it through hi.

These channels are the app's **knowledge**: what it learns from its
sources. Today the sources are Slack channels; documents that the app's
users upload come later.

- hi keeps each message, thread, shared file and canvas.
- The app's memory (Hindsight, a bank of its own) takes them in, so a
  search finds them.
- The app holds no Slack token. Its code reads at `$HI_KNOWLEDGE_URL`
  (`$HI_SLACK_URL` is the same).
- `@hi` posts a welcome in the channel, so everyone in it knows.

The app's own channel is not one of these: there the lead talks with
the people. A recorded channel is one `@hi` only listens in.

## Add a channel

Only the app's owners add and remove channels. An owner does it on the
dev page, in the **Knowledge** view (the brain icon). An admin of the
machine can do it for an owner:

```sh
hi app knowledge payments                                   # the channels, and how far each is
hi app knowledge payments add C0123ABCD --by U07OWNER1 --label lamp
hi app knowledge payments add C0123ABCD --by U07OWNER1 --from 90d
hi app knowledge payments remove C0123ABCD
```

`hi app slack ingest` is the same command, under its old name.

Before a channel can be added:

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

`hi app knowledge <app>`, `hi dev knowledge` in the dev box, and the
Knowledge view show two lines for each channel:

- **Slack ✓**: hi has all the history the owners asked for, and read
  Slack in the last 40 minutes. New messages come in as they are written.
- **Memory ✓**: the memory has each conversation and file. A new
  message is in memory a few minutes after it is written.

## How files are read

hi reads each shared file into pages, then the memory stores one page at a
time. Each fact then knows its file and page.

| Kind | How |
|---|---|
| PDF | Each page is drawn and written out by the page model, also when it has a text layer. The text layer is kept, and used when the model fails |
| Picture (PNG, JPEG, GIF, WebP) | The page model writes it out |
| HTML, canvases | Parts of about 3,000 characters, tables as Markdown. Pictures inside the file go through the page model. Nothing is fetched |
| Text, Markdown, CSV, JSON, code | Parts of about 3,000 characters, as they are |
| Office files | The memory reads them as they are, for now |
| Sound, video | The media model writes them out |

The page model is the admin page's Server → Models → Pages
(`qwen/qwen4-35b-a3b`, thinking high, on DeepInfra by default). It costs
about $0.001 a page, in the app's Spend as `knowledge-pages`. The memory
then costs more for each page it stores.

hi reads a file once on the server, and keeps its pages beside it. Each
app that records the channel stores the same pages.

To see what the reader makes of a file, before anything is stored:

```sh
hi dev knowledge read drawing.pdf --pages 1-3    # its pages and what they cost; nothing is stored
```

## Read again

Files shared before hi 2.6.444 went into the memory whole. A new page
model may read better. **Read again**, in the Knowledge view, reads these
files with today's reader:

- **Count the cost** counts the pages and says what reading and storing
  them costs. It reads nothing.
- Only owners start it. hi reads six files every two minutes.
- The memory stores a file again only when its pages changed.

On the machine, an admin does the same:

```sh
hi app knowledge payments read --again          # what it costs
hi app knowledge payments read --again --yes    # start it
```

## Read from the dev box

```sh
hi dev knowledge                                 # the channels, and whether each is done
hi dev knowledge recall "what was decided about the timer?" --channel prod-lamp
hi dev knowledge ask "list the open questions" --label lamp
hi dev knowledge messages prod-lamp --since 7d   # --json for what the app gets
hi dev knowledge file F0123ABCD ./spec.pdf       # a shared file or a canvas
```

`hi dev slack` is the same. The agents in the dev box have a skill for
this, `hi-dev-knowledge`. It tells them to use the knowledge before they
build a memory, a vector store or a RAG of the app's own.

## Read from the app's code

Production, Stage and the dev box have `HI_KNOWLEDGE_URL` (and
`HI_SLACK_URL`, the same). The calls are plain HTTP, and reading changes
nothing.

| Call | Gives |
|---|---|
| `GET /channels` | The app's channels, with their status |
| `GET /messages?channel=<id or name>&since=7d` | Messages, oldest first; `thread=<ts>` gives one thread whole |
| `GET /files/<file id>` | A shared file, or a canvas as HTML |
| `POST /recall` | What people said that answers a question, with where each came from |
| `POST /ask` | An answer written from the memory. Slower, and one model call. `/reflect` is the same |
| `POST /read` | The page reader on one file, `{"name": "drawing.pdf", "data": "<base64>", "first": 1, "last": 3}`: its pages and their cost. Nothing is stored. At most 30 MB |
| `GET /again` | What reading again would read, and cost |

`recall` and `ask` take a JSON body. `channel`, `channels` or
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
