---
title: Record Slack channels
description: "How a hi app records Slack channels it takes no part in, as its knowledge: the owners add a channel, hi keeps its messages, threads, files and canvases, the app's memory takes them in, and the app's code reads and searches them through hi without a Slack token."
---

An app can record Slack channels other than its own: each product's
channel, say. The app takes no part there. hi reads the channel and
keeps what is said, and the app reads and searches it through hi.

These channels are the app's **knowledge**: what it learns from its
sources. The sources are Slack channels, and documents that the app
uploads into collections (see [Documents](#documents)).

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
| PowerPoint | A page each slide: its text in order, tables as Markdown, the chart data as tables, speaker notes. Each picture goes through the page model |
| Word | Parts of about 3,000 characters, split at headings: headings, lists, tables. Each picture goes through the page model |
| Excel | Each sheet as a Markdown table, up to 2,000 rows a page. Dates and percents as the sheet shows them |
| CAD | A STEP or IGES file's header (description, author, program) and the names of its parts and assemblies. Other CAD files by name, kind and size |
| Sound, video | The media model writes them out |

The memory leaves out text and data files over 512 KB, pictures, sound and
video over 20 MB, other files over 100 MB (CAD: 2 GB), logs, and kinds not
in the table. hi still keeps them with the channel.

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

Files shared before hi 2.6.444 went into the memory whole, and Office
files before hi 2.6.446. A new page model may read better. **Read
again**, in the Knowledge view, reads these files with today's reader,
and the uploaded documents too:

- **Count the cost** counts the pages and says what reading and storing
  them costs. It reads nothing.
- Only owners start it. hi reads six files every two minutes.
- The memory stores a file again only when its pages changed.

On the machine, an admin does the same:

```sh
hi app knowledge payments read --again          # what it costs
hi app knowledge payments read --again --yes    # start it
```

## Documents

The app's code uploads files into **collections** that it names, such
as `lamp-tests`. The owners can upload in the Knowledge view too. hi
keeps each file, reads every page as it reads a Slack file, and the
memory takes the pages in. A search finds them beside the channels.

- hi reads them as it reads a Slack file (see [How files are read](#how-files-are-read)).
  Sound and video are kept as "waiting", and a later hi reads them.
- A zip becomes a document for each file in it, named by its path in
  the zip; a zip inside it too. At most 10,000 files and 2 GB unpacked.
  Deleting the zip deletes them. A zip shared in Slack is not unpacked.
- The same file is read and stored once: uploaded again, to another
  collection, or shared in a recorded channel.
- The same name in the same collection, with other bytes, is a new
  version. The old version leaves when the new one is stored.
- `POST /estimate` gives a file's pages and cost before it is uploaded.
  Nothing waits for a yes.
- Stage and the dev box write to the same knowledge as production. What
  they upload is marked "trial", and developers can delete it.
- Only owners upload in the Knowledge view, and delete other files.
- A collection the app makes with `app_only` is for the app's code
  only. The lead, the dev box and developers don't see it; owners do.

The Cost view has a row for each collection: what reading its pages
cost, and its share of the memory.

## Try it

The Knowledge view's **Try it** box searches the knowledge as the app
would:

- **Search words** finds exact words, such as a part number, in the
  pages and the messages. It is instant and free.
- **Recall** finds what the memory has on a question, in about 15
  seconds. It costs less than a cent.
- **Ask** writes an answer from the memory, in 20 to 60 seconds. It
  costs a few cents.
- Each result names its file and page (open the page under it), or its
  Slack thread, with a link.
- It leaves out the private channels you aren't in.

## Read from the dev box

```sh
hi dev knowledge                                 # the channels, and whether each is done
hi dev knowledge search PX-2210                  # exact words: instant and free
hi dev knowledge recall "what was decided about the timer?" --channel prod-lamp
hi dev knowledge ask "list the open questions" --label lamp
hi dev knowledge messages prod-lamp --since 7d   # --json for what the app gets
hi dev knowledge file F0123ABCD ./spec.pdf       # a shared file or a canvas
hi dev knowledge add report.pdf --collection lamp-tests   # a document, marked as a trial
hi dev knowledge docs lamp-tests                 # the documents and their state
hi dev knowledge recall "max dimming?" --collection lamp-tests --since 90d
hi dev knowledge rm <document>
```

The lead reads the same way, on production: `hi app knowledge search`,
`recall`, `ask`, `messages` and `pages`. It can't change anything.

`hi dev slack` is the same. The agents in the dev box have a skill for
this, `hi-dev-knowledge`. It tells them to use the knowledge before they
build a memory, a vector store or a RAG of the app's own.

## Read from the app's code

Production, Stage and the dev box have `HI_KNOWLEDGE_URL` (and
`HI_SLACK_URL`, the same). The calls are plain HTTP from the app's
server. The lead's box only reads. A page where people upload files
sends them to the app's server, which sends them on to hi: the browser
can't reach `HI_KNOWLEDGE_URL`.

| Call | Gives |
|---|---|
| `GET /channels` | The app's channels, with their status |
| `GET /messages?channel=<id or name>&since=7d` | Messages, oldest first; `thread=<ts>` gives one thread whole |
| `GET /files/<file id>` | A shared file, or a canvas as HTML |
| `POST /search` | Exact words in the pages and the messages, the best first, each with its source. Instant and free |
| `POST /recall` | What the memory has that answers a question, each with its sources |
| `POST /ask` | An answer written from the memory, with its sources. Slower, and one model call. `/reflect` is the same |
| `POST /read` | The page reader on one file, `{"name": "drawing.pdf", "data": "<base64>", "first": 1, "last": 3}`: its pages and their cost. Nothing is stored. At most 30 MB |
| `GET /again` | What reading again would read, and cost |
| `GET /sources` | The channels and the collections, with their state |
| `GET /collections`, `POST /collections` | The collections; `{"name", "description", "app_only"}` makes one |
| `DELETE /collections/<name>` | The collection; its documents leave the memory, unless they are somewhere else too |
| `POST /documents` | A form with `file`, `collection`, and optional `name` and `date`. At most 100 MB |
| `POST /estimate` | A form with `file`: its pages and cost. Nothing is read or kept |
| `GET /documents?collection=<c>` | The documents, with their state and cost |
| `GET /documents/<id>`, `/pages[/<n>]`, `/file` | One document, its pages as the memory got them, the file |
| `DELETE /documents/<id>` | Out of the knowledge; `?collection=<c>` takes it out of one collection only |

`search`, `recall` and `ask` take a JSON body. `channel`, `channels`,
`labels`, `collections` or `source` (`docs` or `slack`) narrow the
search; with none of them it is every channel and every document.
`since` and `until` (a date, or a time ago such as `30d`) narrow it in
time:

```json
{"query": "what must the OCR read?", "channel": "dev-ocr"}
{"query": "dimming", "labels": ["lamp"], "since": "30d"}
{"query": "max dimming level?", "collections": ["lamp-tests"]}
{"query": "PX-2210 \"drop test\""}
```

Each result has its **sources**: a document's `file`, `page`,
`collection` and `document`, or a Slack `channel`, `ts` and `link`. A
summary's sources are the facts it was made from.

`search` finds every word on the same page or in the same message. A
phrase in quotes is found as written. A part number such as `PX-2210` is
one word.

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
