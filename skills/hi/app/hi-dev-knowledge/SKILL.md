---
name: hi-dev-knowledge
description: The app's knowledge - what this hi app learns from its sources, today the Slack channels it records (each product's channel, say) with their messages, threads, shared files, canvases, and their memory (Hindsight) - read from the app's code at $HI_KNOWLEDGE_URL, and from the dev box with hi dev knowledge. Use when the user wants the app to search, summarise, quote, track, or answer from what people said in Slack or shared there, build a product's requirements, decisions, or open questions from a channel, show a channel's files or canvas, narrow a search (RAG) to one channel or product, check whether hi has read a source and its memory is done - and before building a memory, a vector store, embeddings, or a RAG of the app's own.
---

# The app's knowledge

The app's knowledge is what it learns from its sources, in a memory
(Hindsight) of its own. Today its sources are Slack channels: the owners
pick them in the dev page's Knowledge view (the brain icon), each
product's channel, say. hi reads every message, thread, shared file and
canvas there, keeps them, and the knowledge takes them in. Documents that
the app's users upload come in a later hi.

The app never holds a Slack token, and builds no memory of its own: it
reads the knowledge through hi, at `$HI_KNOWLEDGE_URL`. (`$HI_SLACK_URL`
is the same API, under its old name.)

Look first, from the dev box:

```bash
hi dev knowledge                                 # the sources, and whether each is done
hi dev knowledge recall "what was decided about the timer?" --channel prod-lamp
hi dev knowledge ask "list the open questions" --label lamp
hi dev knowledge messages prod-lamp --since 7d   # what the app gets, --json for the JSON
hi dev knowledge file F0123ABCD ./spec.pdf       # a shared file or a canvas
hi dev knowledge read drawing.pdf --pages 1-3    # what the page reader makes of a file; nothing is stored
```

Build and test on what these print. In tests, and anywhere without
`$HI_KNOWLEDGE_URL`, the code uses fixtures: save some with
`hi dev knowledge messages <channel> --json`.

## Before building a memory of the app's own

When the user wants the app to remember documents, search them by
meaning, or answer from them (a vector store, embeddings, a RAG, a
"memory"), don't build one in the app. Use the knowledge: it already
reads the Slack channels and their files page by page (each PDF page
and picture written out by a vision model), and a later hi takes
uploaded documents into the same memory. If the user needs documents in it before then,
tell them so and ask whether to wait; don't build a copy that would be
paid for twice.

## Is it done?

`hi dev knowledge` shows two lines for each channel, as the Knowledge
view does with a dot: green is done.

- **Slack ✓**: hi has all of the channel's history the owners asked for,
  and read Slack within the last 40 minutes. New messages come in as
  they are written.
- **Memory ✓**: the memory has stored every conversation and file, so a
  search finds them. Hindsight may still build its summaries across
  them in the background, for hours on a long history; that doesn't
  hold anything back. A new message is in memory a few minutes after it
  is written.

In the API, `GET $HI_KNOWLEDGE_URL/channels` gives `slack_done`,
`synced` (the last read from Slack), `memory_done`, and the same words in
`slack` and `memory`.

## The API

All calls are plain HTTP from the app's server code (production, the
preview, and the dev box alike). Reading changes nothing.

| Call | Gives |
|---|---|
| `GET /channels` | the app's channels: `id`, `name`, `label`, `private`, `messages`, `files`, `canvases` [{`id`, `title`}], and the status above |
| `GET /messages?channel=<id or name>&since=7d&until=&thread=<ts>&limit=1000` | messages, oldest first: `ts`, `thread` (its thread's first message), `name`, `text`, `edited`, `files` [{`id`, `name`, `type`, `size`}]; `more` and `next`: ask again with `since=next` |
| `GET /files/<file id>` | a shared file, or a canvas as HTML |
| `POST /recall` | what people said that answers a question: `{"memories": [{"text", "when", "channel", "channel_name", "thread", "file", "page", "score"}]}`; `page` is the file's page |
| `POST /ask` | an answer written from the memory: `{"text": "..."}`. Slower, and one model call. `/reflect` is the same |

| `POST /read` | the page reader on one file, `{"name": "drawing.pdf", "data": "<base64>", "first": 1, "last": 3}`: `{"pages", "read": [{"n", "how", "text", "layer"}], "cost"}`. Nothing is stored; it costs about $0.001 a page |

`since` and `until` take a ts, a date (`2026-01-02`), a time ago (`7d`,
`2h`), or `all`. A thread comes whole with `thread=<ts>`, however old.

### Narrowing a search to a channel or a product

`recall` and `ask` take a JSON body:

```json
{"query": "what must the OCR read?", "channel": "dev-ocr"}
{"query": "open questions", "channels": ["C0123ABCD", "prod-hub"]}
{"query": "dimming", "labels": ["lamp"]}
{"query": "what changed this week?"}
```

- `channel` or `channels`: one or more channels, by ID or name. Only
  their memories come back.
- `labels`: the owners' label for each channel (often the product).
  Use it when a product has several channels.
- Neither: every channel the app records.
- `max_tokens` (default 4096) bounds what recall gives, or the answer.

A search never reaches a channel the app no longer records, nor another
app's.

### For a person: private channels

When the app reads for someone (a search they typed, a page they see),
add the header `X-Hi-For` with their `X-Hi-Email` from hi's sign-in (the
hi-dev-web skill says how the app gets it). A private channel they
aren't in is then left out of every call. Without it, the app's own
work (a nightly summary) reads them all. Don't show a nightly summary of
a private channel to people outside it.

```js
const res = await fetch(`${process.env.HI_KNOWLEDGE_URL}/recall`, {
  method: "POST",
  headers: { "Content-Type": "application/json", "X-Hi-For": req.headers["x-hi-email"] },
  body: JSON.stringify({ query, channel: "dev-ocr" }),
});
const { memories } = await res.json();
```

```python
r = requests.post(f"{os.environ['HI_KNOWLEDGE_URL']}/ask",
                  json={"query": q, "labels": ["lamp"]},
                  headers={"X-Hi-For": request.headers.get("X-Hi-Email", "")})
answer = r.json()["text"]
```

## Choosing

- **recall** for search and RAG: memories with where they came from;
  the app's own model (`$OPENROUTER_BASE_URL`) writes the answer, or the
  page lists them with links to the thread.
- **ask** for a quick answer in a sentence or a list, when the app
  doesn't need its own prompt.
- **messages** for exact words, a timeline, counting, or a summary of a
  thread or a week: give them to the app's model yourself.
- **files** to show or parse a document; the memory has read it already
  for search, page by page. Cite a file's memory by its `file` and
  `page`.

Errors come as `{"error": "hi: ..."}` with a 4xx: the memory is off,
isn't running, hasn't taken the channels in yet, or a channel isn't the
app's. Show the words; don't retry in a loop.

## What not to do

- Don't ask for a Slack token or call slack.com: hi records the
  channels; the owners add and remove them in the dev page's Knowledge
  view.
- Don't copy the messages into the app's own database to search them:
  read them when needed, or keep only what the app makes from them (a
  requirement, with its thread's ts as the source).
- Don't build embeddings, a vector store, or a memory of the app's own
  for what the knowledge has (see above).
- Don't post in those channels: @hi only listens there. The app writes
  to its own channel with `$HI_SAY_URL` (the hi-dev-say skill).
