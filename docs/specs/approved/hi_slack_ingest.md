# Slack ingestion channels

Status: Approved (2026-12-01). Decisions 1-7 taken with the owner on
2026-12-01. Release 1 shipped in v2.6.322, release 2 in v2.6.323, release 3
in v2.6.324, release 4 in v2.6.326, release 5 in v2.6.327.

Dependencies: [hi_slack_one_app.md](hi_slack_one_app.md)
(the server's bot, its routing, the lead's proxy),
[hi_app_say.md](hi_app_say.md) (the relay in the app's box),
[hi_app_dev_view.md](hi_app_dev_view.md) (the dev page's
panels), [hi_app_roles.md](hi_app_roles.md) (owners),
[hi_people.md](hi_people.md) (Slack IDs per person), the
lead's memory (Hindsight, `app_memory.go`).

## Goal

An app can read Slack channels other than its own, without taking part
in them. Example: orders holds the requirements of many products. Each
product has a Slack channel. The developer of orders wants the app to
search, sum up and understand what people say about one product.

- **@hi listens and says nothing.** In an ingestion channel @hi answers
  no one. It records the channel.
- **Many apps can read the same channel.** One copy of the channel, read
  by every app that subscribed to it.
- **Everyone in the channel knows.** @hi says in the channel which app
  records it.
- **Raw logs are kept for good.** They are the source for memory today,
  for debugging, and for another memory system later.
- **The app's code reads it through hi.** Raw messages and files, and a
  search by meaning in Hindsight. No Slack token in the app.

## Decided

1. **An owner who is in the channel adds it.** hi checks once, when the
   channel is added for the app: the owner who adds it must be a member
   of the channel (public or private). hi does not check again later.
   Then @hi posts in that channel which app records it and who added it,
   so all members see that it records.
2. **Only owners add and remove channels.** Developers see the list.
3. **The owner picks how far back to read**, on each add: from now, 7
   days, 30 days, 90 days, a date, or all of the channel's history. For
   long backfills (more than 90 days, or all) the page warns that it
   takes time, because of Slack's rate limits, and that Hindsight's model
   costs money for each message and file. The page shows an estimate
   before the owner starts it.
4. **The dev box reads it too**, as production and the preview do. The
   developer builds the feature on real data.
5. **Raw logs and files are never removed.** Not when an app stops
   reading a channel, not when the last app stops, not when an app is
   removed. Attachments are downloaded and kept, and go into memory too
   when Hindsight can read them, converted first when it can't.
6. **A message deleted in Slack is deleted from the log**, with its
   files: the one thing that takes a line out.
7. **The workspace is on a paid Slack plan**, so "all" is all of the
   channel's history.

## What there is today

- The server's bot already gets every message in every channel it is in:
  the manifest has `message.channels` and `message.groups`, and the
  scopes `channels:history`, `groups:history`, `files:read`
  (`slack.go:30-48`). The router finds no app for a channel that isn't an
  app's, and the server drops the event (`slack_router.go:304`,
  `slack.go:909`). Nothing changes in Slack for this spec.
- A channel belongs to one app (`slack_router.go:107`).
- The broker logs an app's channels: messages, threads up to 14 days
  back, and files up to 50 MB, a JSON line per message, a file per day
  (`appPollChannel`, `appChannelEntry`, `app_channel.go:403, 512`).
- The lead's proxy lets the lead reach its app's channels only
  (`box_slack_shared.go:376`).
- The app's box has a relay at 127.0.0.1 with `$HI_SAY_URL` and
  `OPENROUTER_BASE_URL` (`app_keys.go:279`).
- Hindsight 0.10.3 has banks, tags (`tags_match: any_strict`),
  `document_id` with `update_mode: replace`, timestamps, per-bank retain
  instructions, and `retain_files` (PDF, DOCX, images by OCR, audio by
  transcription). hi reaches it today only with `exec` into its
  container (`appWaitMemory`).
- Slack's lower limits for `conversations.history` and
  `conversations.replies` (one call a minute) are for apps sold outside
  the Marketplace. The server's Slack app is an internal app, and keeps
  Tier 3 (about 50 calls a minute per method).

## The design

### Two kinds of channel

An app's **own channels** (main and ops) stay as they are: one app, its
lead answers there.

An **ingestion channel** is read-only, for any number of apps. It can't
be an app's own channel or the server's ops channel. hi refuses those:
"#payments is the payments app's channel."

In `app.json`:

```json
"slack_ingest": [
  {"channel": "C0123", "label": "lamp-x", "added_by": "anna", "added": "2026-12-01T10:00:00Z", "from": "all"}
]
```

`label` is a short name for the product or topic. It becomes a tag in
memory, and the app filters by it.

### The server records, once per channel

The server holds the one Socket Mode connection, so it records:

- **Events, as they come.** An event no app's lead takes goes to the
  recorder when its channel is an ingestion channel. An edit
  (`message_changed`) replaces the message's line; a delete
  (`message_deleted`) takes it out (decided, 6).
- **Catch-up from history** when the server connects again, and every 15
  minutes: the last three days, and new replies in their threads.
  Events can be lost while the server restarts; this fills the gap.
  Each message's line is put in place by its ts, so a message the
  events and the catch-up both bring is logged once.
- **Backfill** when an owner adds a channel with history (decided, 3).

The store is in hi's data folder on the server's machine, one folder
per channel. Not in the server's folder: its backups copy that whole
each night, and this store grows with every file.

```
~/.local/share/hi/slack-ingest/<channel ID>/
  channel.json          name, private or not, which apps record it, the
                        backfill, counts, why hi can't read it
  2026-12-01.jsonl      a line per message, as it is now
  files/F0456-spec.pdf
  .watch.json           the threads the catch-up follows
```

- **Nothing is removed** (decided, 5), but a message deleted in Slack,
  with its files (decided, 6).
- **All attachments are downloaded**, whatever their size. A file
  Slack doesn't give (a link to Google Drive, a file from a Slack
  Connect workspace that doesn't share it) is logged as a link.
- **The server keeps recording** while an app's lead or broker is
  stopped. When no app reads a channel any more, recording stops; the
  log stays.
- **Backups** (release 3): the server's daily backup takes the store
  too, into the server's repository in its bucket, straight from its
  folder (not copied to staging, as the state is), as a restic host of
  its own (`hi-server-<name>-slack`), so neither is taken for the other.
  Old snapshots go as the state's do; the newest has the whole log. `hi
  server restore` puts it back, unless the folder has files already.

### @hi in an ingestion channel

- When an owner adds a channel, @hi posts a welcome there, light and
  friendly, not a warning. One for each app that records it:

  > :wave: Hi there! I'm here to listen in and learn (I don't respond to
  > messages here). I work for the *orders* app and take in what's said
  > here, so the app can help you with smart AI features: summaries,
  > keeping track of things, search, and more.
  >
  > _@Anna added me for orders._

- When an app stops: ":wave: The *orders* app doesn't listen here any
  more, so I stopped taking in this channel for it. Thanks for having
  me!"
- The channel's topic is not changed.
- When someone @-mentions @hi there, @hi answers in the thread, once an
  hour per channel: "I only listen in this channel, for *orders*. To
  talk to me, ask in #orders."
- When @hi is removed from the channel, recording stops, and the dev
  page says "@hi was removed from #prod-hub. Invite it again to go on."

### Not through the lead

Ingested events never go down the app's socket to Hermes:

- Hermes would answer a mention there.
- The lead's proxy would have to allow those channels, and a lead would
  reach channels other apps share.
- A model would read every message.

The lead can still search the app's ingestion memory with a hi command
(release 2), as it uses `hi app channel` today.

### Memory: a bank of its own for each app

Each app with ingestion channels gets a second Hindsight bank,
`<bank>-slack`, in its own Hindsight. Not the lead's bank: product talk
would crowd the lead's recall, and the app's code must never read the
lead's bank (operations, keys, people).

- **One document per thread**: `document_id` `slack:<channel>:<thread
  ts>`, `update_mode: replace`. A new reply, an edit or a delete stores
  the thread again. The messages of a day that nobody answered in a
  thread are one document together, `slack:<channel>:day:<UTC date>`:
  each document costs Hindsight's own prompt (about 3,300 tokens), so a
  message alone would cost that each time (release 3).
- **Tags**: `channel:<ID>` and `label:<label>`. The app filters by
  either, with `any_strict`.
- **Metadata**: channel, thread, who wrote, the Slack link.
- **Files** go in with `retain_files`, tagged as their message, with
  their message's text as context (see "Files in memory").
- **The memory model** is the app's (`appMemoryModel`), a cheap one.
- **Retain instructions** (the bank's retain mission) are the owners',
  on the dev page ("What the memory keeps"). hi's default, since
  v2.6.325: "Slack channels where people talk about development. Keep
  requirements, decisions, open questions, problems people report,
  ideas, and who asked for what for each product. Keep what shared
  files and canvases say." An app that kept the default gets a new one
  on the next pass; it applies to what the memory takes in from then.
- Each app's broker reads the server's store for its channels, and keeps
  how far it has stored in memory. A new app on an old channel stores
  from where the owner says (decided, 3), from the raw log: no new calls
  to Slack.
- A new memory system later reads the raw logs again.

### Files in memory

Checked in the image hi runs (`hindsight:0.10.3`, 2026-12-01):
`retain_files` converts with markitdown, which has pdfminer, mammoth,
python-pptx, openpyxl, xlrd, pandas and BeautifulSoup. It has no
`markitdown-ocr`, and nothing for audio (no `speech_recognition`,
`pydub`).

| File | In Hindsight |
|---|---|
| PDF with text, DOCX, PPTX, XLSX, XLS, HTML, CSV, JSON, XML, text, markdown | as it is, `retain_files`; CSV, JSON, XML, text and markdown up to 512 KB (release 6) |
| Image (PNG, JPEG, a screenshot) | hi converts: a vision model describes it and reads its text, through the app's proxy; the text goes in |
| Scanned PDF (no text layer) | hi converts its pages as images, as above. Or turn on markitdown's OCR (`HINDSIGHT_API_FILE_PARSER_MARKITDOWN_OCR_*`), which needs `markitdown-ocr` in the image |
| Audio, video | hi converts: a transcript from a model that takes them (Gemini, one call per file, as Hermes does with video), and for video what it shows |
| Code and text (py, js, ts, go, sql, yaml…) | as text, up to 512 KB (release 6) |
| Slack canvas | hi downloads each canvas of the channel (its tabs, and its own canvas) as HTML when it changes, from `files.info`; then as it is, one document per canvas, its old version deleted first |
| A file saved without an extension (a canvas shared in a message before v2.6.323) | by its first bytes: HTML, PDF, PNG, JPEG, text (release 4); files skipped before for their kind are tried again once |
| A file saved without an extension (an API document) | as above, by its first bytes |
| Any other kind: archives (zip), CAD models (STEP, STL), firmware (HEX, BIN), logs, JSONL | the raw store only, even when it is text (release 6) |

Release 6 (2026-12-11): a 4 MB STEP model and three firmware HEX files
in one app's channels looked like text by their first bytes, so hi gave
the memory a megabyte of geometry: about $10 of its $42 backfill, and 780
"facts" no one would ask about. Now only the kinds above are read, the
first bytes only tell a file with no extension, and text over 512 KB (a
megabyte costs about $9 with gemini-4-hydrogen) is left out. Files of
other kinds that an older hi put in the bank are taken out of it once.

The text hi made is kept beside the file (`files/F0456-spec.pdf.txt`),
so a new memory system reads it again without a model.

To build: a way from the broker to Hindsight. Today only `exec` reaches
it. First choice: `exec` into the memory container, a request on stdin.
If that is too slow for search, a socket forwarded by the proxy.

An app with `"memory": "off"` gets the raw API only.

### For a person: private channels (release 3)

The app often reads for someone: a search they typed, a page they see.
It then adds the header `X-Hi-For` with their `X-Hi-Email` from hi's
sign-in (or `?for=`, or their Slack ID). A private channel they aren't in
is then left out of every call: the list, messages, files, recall and
reflect. hi asks Slack who they are and whether they are in it, and
keeps the answers for 5 minutes. Without `X-Hi-For`, the app's own work
(a summary job) reads them all.

The lead and the dev box add `--for <Slack ID or email>`; the lead is
told to, when it answers someone.

### The read API: `$HI_SLACK_URL`

In the app's box (production, the preview, and the dev box: decided, 4),
at the relay:

| Call | Answers |
|---|---|
| `GET /hi/slack/channels` | the app's ingestion channels: ID, name, label, how far the log goes |
| `GET /hi/slack/messages?channel=&since=&until=&thread=` | raw messages, as logged |
| `GET /hi/slack/files/<file ID>` | a file, if it is in one of the app's channels |
| `POST /hi/slack/recall` `{query, channels, labels}` | Hindsight's memories, with their Slack links (release 2) |
| `POST /hi/slack/reflect` `{query, channels, labels}` | an answer from Hindsight, with sources (release 2) |

`recall` and `reflect` narrow the search with `"channel": "<id or
name>"` (one), `"channels": [...]`, or `"labels": [...]`; with none,
every channel the app records. The dev box's agents learn this from the
hi-dev-slack skill (release 4), the lead from its instructions
(`--channel`, `--label`).

`messages` gives at most `limit` (1,000 by default, 5,000 at most),
oldest first, with `more` and `next`: ask again with `since=next`.
`since` is 7 days by default; a thread comes whole. In the dev box the
same API is on its socket, for `hi dev slack`.

Only the app's channels. Read only. The app's code has
`OPENROUTER_BASE_URL` for its own AI on top.

### Adding a channel: the backfill

1. The owner gives a channel ID or link, or picks from the channels @hi
   is in (the list the new-app wizard already reads).
2. hi checks: @hi is in the channel; it is no app's own channel; the
   owner is a member (decided, 1).
3. The owner picks how far back: none, 7, 30 (the default) or 90
   days, from a date, or all. For all, or a date more than 90 days ago,
   the page warns: "A long history takes time. Slack limits how fast hi
   can read, so a busy channel can take hours. Later, the app's memory
   takes in the channel. Its model costs money for each message and
   file." The owner confirms.
4. The backfill runs in the background on the server: a page of 200
   messages, then each thread's replies, at most 20 calls a minute, so
   apps' own channels keep their share of Slack's limit (about 3,000
   threads take 2.5 hours). It goes on after a restart from where it
   stopped. The view shows how far back it has read. New messages are
   recorded meanwhile.
5. Before the owner confirms, hi says what it takes (release 3): the
   messages, conversations (memory documents) and files; how long
   reading takes, at 20 calls a minute; and what the memory costs, by
   the app's memory model's price on OpenRouter (or its tokens, when the
   price is unknown). hi counts from the log when it has the history
   already (another app records the channel), else from up to 10 pages
   of the channel's history, scaled to the days asked for. A document
   costs about 3,300 tokens in and 200 out, measured on 2026-12-01; a
   file about 7,000 and 600. On the command line, `add` with history
   says this, and adds with `--yes`.

When the channel is in the store already (another app reads it), only
the memory part costs: the raw log is there.

### The dev page's Slack view

A Slack icon in the left panel, in pro mode, after Keys
(`dev.js:2170`). Owners add and remove; developers see the list.

```
 [ Channel ID or link (the channels @hi is in, to pick)      ]
 [ Label (optional)        ] [ History: the last 30 days  ▾ ]
 [ Add ]
 #prod-lamp-x · lamp-x · the last 30 days                [Remove]
   12,480 messages · 32 files · last 3 minutes ago
 #prod-hub · private · hub · all history                 [Remove]
   2,204 messages · 4 files · Reading the history: back to 3 Mar 2026
 #prod-dimmer · dimmer · from when it was added          [Remove]
   @hi is not in the channel. Invite it again: /invite @hi.
 How it works: short lines.
```

Each channel has two status lines with a dot (release 4), green when
done, amber while working, red when stopped:

- **Slack:** "Up to date: read 1 Dec 16:02; new messages come as they
  are written" when hi has the history the owners asked for and read
  the channel from Slack in the last 40 minutes (a catch-up every 15
  minutes, and at once for a channel just added); else how far the
  history is, or why hi can't read it.
- **Memory:** done when every conversation and file of the channel is
  in the bank and Hindsight has stored it all: no `retain`,
  `batch_retain` or `file_convert_retain` operation pending or
  processing (`GET /operations?status=pending|processing`, asked each
  pass). Consolidation (Hindsight's summaries across what it stored, its
  "observations") runs after, in the background, for hours on a big
  history: it doesn't keep the dot amber, and the status says "Hindsight
  builds its summaries in the background" (release 5). What is stored is
  searched without it.

`GET $HI_SLACK_URL/channels`, `hi app slack ingest` and `hi dev slack`
say the same: `slack_done`, `synced`, `memory_done`.

The view updates every 30 seconds while it shows. The app's channel
gets a line for each add and remove. Release 2 adds the retain
instructions for the bank, and what memory cost this month.

### Commands

```text
hi app slack ingest <app>                          list
hi app slack ingest <app> add <channel> --by <owner> [--label L] [--from now|7d|30d|90d|all|<date>]
hi app slack ingest <app> remove <channel>
```

In the dev box: `hi dev slack` lists the channels, `hi dev slack
messages <channel> [--since 7d] [--thread <ts>] [--json]` shows what the
app gets, `hi dev slack file <file ID>` saves a file.

`add` on the command line names the owner who adds it, and checks they
are in the channel, as the page does.

## Releases

1. **Record and read.** The ingestion list, the server's recorder
   (events, catch-up, backfill, edits and deletes, all files), the post
   in the channel, the answer to a mention, the raw read API, the Slack
   view, `hi app slack ingest`.
2. **Memory.** The `<bank>-slack` bank, threads, files and canvases in
   Hindsight (images, audio and video written out by
   `google/gemini-3.8-flash` through the app's models proxy, as
   `slack-memory` in its spend), recall and reflect at `$HI_SLACK_URL`,
   `hi app slack recall|ask` for the lead, `hi dev slack recall|ask` in
   the dev box, and the memory's progress and "What the memory keeps"
   (the bank's retain mission) in the Slack view. A pass every 2
   minutes, at most 40 threads and 6 files a channel each pass.
3. **Cost, people, backups.** The estimate before a history (page and
   command line), a day's lone messages as one document, `X-Hi-For`
   for private channels, and the store in the server's backups.
4. **Is it done?** The Slack and Memory status with a dot, Hindsight's
   queue, `"channel"` in searches, files told by their first bytes, and
   the hi-dev-slack skill for the dev box's agents.
5. **What it costs.** Hindsight's calls count as `memory`, not `lead`
   (hi_model_spend.md). Each channel's cost is its share of the month's
   memory spend (`memory` and `slack-memory`), by the conversations and
   files it gave the memory that month beside the app's other channels;
   the lead's own memory is in that spend, so the page says "about". The
   Slack view shows it on each channel, and the dev page's Cost view
   (right panel, `$`) has a table of the channels.
6. **An estimate by size, and what the memory reads** (2026-12-11).
   The estimate counted every conversation and file the same, so a PDF
   of 100 pages cost what a one-line thread did. It now counts the text
   the memory reads: Hindsight reads a document in chunks of about 2,500
   characters, each about 7,800 tokens in and 2,900 out with the
   summaries built from them (measured on a backfill of 348
   conversations and files, 2.6 million characters, 1,505 calls; the
   model said $42.71 against $42.73 spent). A file's text is guessed from
   its kind and size (a PDF 3% of its bytes, a DOCX 20%, a picture one
   chunk written out first); files the memory doesn't read cost nothing
   and are counted apart. The words name the files that cost $0.50 or
   more. A spend incident says what `memory` and `slack-memory` are, and
   which channels were added with history in the last day.

## To check before building

- Disk: all files of all channels, kept for good. The admin page warns
  when the disk fills.

## Considered and rejected

- **Ingested events to the lead's Hermes** (through the app's socket).
  See "Not through the lead".
- **Each broker polls its own copy.** One copy per app per channel, and
  each poll from the same bot's share of Slack's limit. The server sees
  all events already.
- **The lead's own Hindsight bank.** It crowds the lead's recall, and
  the app's code can't be given the lead's bank.
- **A raw memory system of its own.** Hindsight already has banks, tags,
  documents and files. The raw log is the store for anything else later.
