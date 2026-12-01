# Slack ingestion channels

Status: Draft (2026-12-01). Decisions 1-5 taken with the owner on
2026-12-01.

Dependencies: [hi_slack_one_app.md](../approved/hi_slack_one_app.md)
(the server's bot, its routing, the lead's proxy),
[hi_app_say.md](../approved/hi_app_say.md) (the relay in the app's box),
[hi_app_dev_view.md](../approved/hi_app_dev_view.md) (the dev page's
panels), [hi_app_roles.md](../approved/hi_app_roles.md) (owners),
[hi_people.md](../approved/hi_people.md) (Slack IDs per person), the
lead's memory (Hindsight, `app_memory.go`).

## Goal

An app can read Slack channels other than its own, without taking part
in them. Example: mech-rms holds the requirements of many products. Each
product has a Slack channel. The developer of mech-rms wants the app to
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
   when Hindsight can read them.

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
"#patman is the patman app's channel."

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

- **Events, as they come.** For an ingestion channel, `route()` gives
  the event to the recorder, not to a lead. Edits (`message_changed`)
  and deletes (`message_deleted`) are logged too.
- **Catch-up from history** when the server connects again, and every 15
  minutes: what is new since the last message logged, and new replies in
  threads. Events can be lost while the server restarts; this fills the
  gap. It is the same code as the broker's log today, taking a folder in
  place of an app.
- **Backfill** when an owner adds a channel with history (decided, 3).

The store is the server's, one folder per channel:

```
<server>/slack-ingest/<channel ID>/
  channel.json          name, private or not, who added it for which app
  2026-12-01.jsonl      a line per message, edit, or delete
  files/F0456-spec.pdf
  .watch.json           how far the log goes
```

- **Nothing is removed** (decided, 5). A deleted message stays, with a
  line that says it was deleted, and when. Memory and the read API leave
  it out.
- **All attachments are downloaded**, whatever their size. A file
  Slack doesn't give (a link to Google Drive, a file from a Slack
  Connect workspace that doesn't share it) is logged as a link.
- **The server keeps recording** while an app's lead or broker is
  stopped. When no app reads a channel any more, recording stops; the
  log stays.
- The store goes into the server's backups.

### @hi in an ingestion channel

- When an owner adds a channel, @hi posts there: "*mech-rms* records
  this channel for its memory, added by Anna. Ask in #mech-rms to stop
  it." One post for each app that subscribes, and one when it stops.
- The channel's topic is not changed.
- When someone @-mentions @hi there, @hi answers in the thread, once an
  hour per channel: "I only record this channel, for mech-rms. Ask me in
  #mech-rms."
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
  the thread again. A message outside a thread is a document of its own.
- **Tags**: `channel:<ID>` and `label:<label>`. The app filters by
  either, with `any_strict`.
- **Metadata**: channel, thread, who wrote, the Slack link.
- **Files** go in with `retain_files`, tagged as their message, with
  their message's text as context. Files Hindsight can't read (it says
  so) stay in the raw store only.
- **The memory model** is the app's (`appMemoryModel`), a cheap one.
- **Retain instructions** are the owner's, on the dev page: "Keep
  requirements, decisions, open questions and who asked for what, for
  each product."
- Each app's broker reads the server's store for its channels, and keeps
  how far it has stored in memory. A new app on an old channel stores
  from where the owner says (decided, 3), from the raw log: no new calls
  to Slack.
- A new memory system later reads the raw logs again.

To build: a way from the broker to Hindsight. Today only `exec` reaches
it. First choice: `exec` into the memory container, a request on stdin.
If that is too slow for search, a socket forwarded by the proxy.

An app with `"memory": "off"` gets the raw API only.

### The read API: `$HI_SLACK_URL`

In the app's box (production, the preview, and the dev box: decided, 4),
at the relay:

| Call | Answers |
|---|---|
| `GET /hi/slack/channels` | the app's ingestion channels: ID, name, label, how far the log goes |
| `GET /hi/slack/messages?channel=&since=&until=&thread=` | raw messages, as logged |
| `GET /hi/slack/files/<file ID>` | a file, if it is in one of the app's channels |
| `POST /hi/slack/recall` `{query, channels, labels}` | Hindsight's memories, with their Slack links |
| `POST /hi/slack/reflect` `{query, channels, labels}` | an answer from Hindsight, with sources |

Only the app's channels. Read only. The app's code has
`OPENROUTER_BASE_URL` for its own AI on top.

### Adding a channel: the backfill

1. The owner gives a channel ID or link, or picks from the channels @hi
   is in (the list the new-app wizard already reads).
2. hi checks: @hi is in the channel; it is no app's own channel; the
   owner is a member (decided, 1).
3. hi counts the channel's history: messages, threads and files, with
   `conversations.history` at 1,000 a call. The messages it reads are
   kept: this is the start of the backfill.
4. The page asks how far back, and shows for each choice:
   - **Time:** about one call per thread for the replies, at most 20
     calls a minute for backfills, so apps' own channels keep their share
     of Slack's limit. 3,000 threads take about 2.5 hours.
   - **Cost:** the text and files to store in memory, by the memory
     model's price. hi measures the cost per 1,000 messages on each
     backfill, and uses that for the next estimate.
   - For more than 90 days, or all: "This takes time, because Slack
     limits how fast hi can read. Hindsight's model costs money for each
     message and file." The owner confirms.
5. The backfill runs in the background, and the view shows how far it
   is. New messages are recorded meanwhile.

When the channel is in the store already (another app reads it), only
the memory part costs: the raw log is there.

### The dev page's Slack view

A Slack icon in the left panel, in pro mode, after Keys
(`dev.js:2170`). Owners add and remove; developers see the list.

```
 [ Channel ID or link            ] [Add]
 • Invite @hi first: /invite @hi in the channel.
 • You must be in the channel.

 #prod-lamp-x  public   lamp-x  12,480 messages · last 3 min ago  [Remove]
 #prod-hub     private  hub     backfill 41% · about 1 h left
 #prod-dimmer  public   dimmer  ⚠ @hi was removed
```

Under the list: the retain instructions for the bank, and what memory
cost this month.

### Commands

```text
hi app slack ingest <app>                          list
hi app slack ingest <app> add <channel> [--label L] [--from all|90d|2026-01-01|now]
hi app slack ingest <app> remove <channel>
```

`add` on the command line names the owner who adds it, and checks they
are in the channel, as the page does.

## Releases

1. **Record and read.** The ingestion list, the server's recorder
   (events, catch-up, backfill, edits and deletes, all files), the post
   in the channel, the answer to a mention, the raw read API, the Slack
   view, `hi app slack ingest`.
2. **Memory.** The `<bank>-slack` bank, threads and files in Hindsight,
   recall and reflect, the cost estimate, the lead's search command.
3. **Later.** Private channels' results only for people in the channel,
   by the sign-in headers of the relay.

## To check before building

- Which file types the Hindsight image reads with `retain_files`, and
  whether OCR and transcription need more in the image or a model.
- Disk: all files of all channels, kept for good. The view shows the
  store's size; the admin page warns when the disk fills.
- Slack free workspaces show only 90 days of history; "all" is then 90
  days. The page says what Slack gave.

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
