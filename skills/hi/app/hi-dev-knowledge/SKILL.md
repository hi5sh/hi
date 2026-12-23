---
name: hi-dev-knowledge
description: The app's knowledge - what this hi app learns from its sources, the Slack channels it records (each product's, say) with their messages, threads, files, canvases, and the documents it uploads into collections (PDF, pictures, Word, PowerPoint, Excel, CAD, HTML, text, zips, read page by page), all in one memory (Hindsight) - read and written by the app's code at $HI_KNOWLEDGE_URL, and in the dev box with hi dev knowledge. Use when the user wants the app (or a page in it where people upload files) to upload, keep, search (exact words or by meaning), summarise, quote, track, or answer from documents or from what people said in Slack or shared there, cite a file and page, show an upload's cost first, build a product's requirements, decisions, or open questions from a channel, show a channel's files or canvas, narrow a search (RAG) to one channel or product, check whether hi has read a source and its memory is done - and before building a memory, a vector store, embeddings, or a RAG of the app's own.
---

# The app's knowledge

The app's knowledge is what it learns from its sources, in a memory
(Hindsight) of its own. It has two kinds of source:

- **Slack channels**: the owners pick them in the dev page's Knowledge
  view (the brain icon), each product's channel, say. hi reads every
  message, thread, shared file and canvas there, keeps them, and the
  knowledge takes them in.
- **Documents**: files the app's code uploads (or the owners, in the
  Knowledge view), each in a **collection** the app names, such as
  `lamp-tests`. hi keeps the file, reads every page, and the knowledge
  takes them in.

The app never holds a Slack token, and builds no memory of its own: it
reads the knowledge through hi, at `$HI_KNOWLEDGE_URL`. (`$HI_SLACK_URL`
is the same API, under its old name.)

Look first, from the dev box:

```bash
hi dev knowledge                                 # the sources, and whether each is done
hi dev knowledge search PX-2210                  # exact words, such as a part number: instant, free
hi dev knowledge recall "what was decided about the timer?" --channel prod-lamp
hi dev knowledge ask "list the open questions" --label lamp
hi dev knowledge messages prod-lamp --since 7d   # what the app gets, --json for the JSON
hi dev knowledge file F0123ABCD ./spec.pdf       # a shared file or a canvas
hi dev knowledge read drawing.pdf --pages 1-3    # what the page reader makes of a file; nothing is stored
hi dev knowledge add report.pdf --collection lamp-tests   # into the knowledge, marked as a trial
hi dev knowledge docs lamp-tests                 # the documents and their state
hi dev knowledge recall "max dimming?" --collection lamp-tests --since 90d   # or --source docs, --source slack
hi dev knowledge pages <document> 3              # a page as the memory got it
hi dev knowledge rm <document>                   # out of the knowledge
```

To read a file once without keeping it (OCR, a form, an invoice), use
the hi-dev-read skill.

Build and test on what these print. In tests, and anywhere without
`$HI_KNOWLEDGE_URL`, the code uses fixtures: save some with
`hi dev knowledge messages <channel> --json`.

## Before building a memory of the app's own

When the user wants the app to remember documents, search them by
meaning, or answer from them (a vector store, embeddings, a RAG, a
"memory"), don't build one in the app. Use the knowledge: upload the
files with `POST /documents`, and search with `search`, `recall` or `ask`. It
reads every page (each PDF page and picture written out by a vision
model), stores each file once however often it comes, and cites the file
and page. The app keeps only its own records (who uploaded what, for
which order) with the document `id` hi gives.

What hi reads, each into pages the memory stores one by one:

- PDF (each page) and pictures (PNG, JPEG, GIF, WebP): through the page
  model, a vision model.
- PowerPoint (a page a slide: its text, tables, the chart data, speaker
  notes, each picture through the page model), Word (headings, lists,
  tables, pictures), Excel (each sheet as a table, 2,000 rows a page,
  dates and percents as shown), HTML, text, Markdown, CSV, JSON and code.
- CAD: a STEP or IGES file's header and the names of its parts and
  assemblies; other CAD files (Rhino, Fusion, SolidWorks, STL, …) by name,
  kind and size only. Search finds a part by its name, not its shape.
- A zip: unpacked, each file a document named by its path in the zip
  (`tests.zip/specs/a.pdf`), a zip inside it too. Deleting the zip
  deletes them. At most 10,000 files and 2 GB unpacked.

Sound and video uploads are kept as `waiting`: a later hi reads them,
with nothing to do in the app.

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

A document's `state` is `reading` (the pages), `storing` (the memory),
`done`, `failed` (with `error`), `waiting` (a kind a later hi reads),
`unpacking` (a zip), or `deleting`. A zip's `inside` is how many files
came out of it. A collection is `done` when hi is finished with each of its
documents, also those that `failed` or are `waiting`: look at each
document's `state`.
`GET /sources` gives the channels and the collections together.

## The API

All calls are plain HTTP from the app's server code (production, the
preview, and the dev box alike): `$HI_KNOWLEDGE_URL` is
`http://127.0.0.1:3129/hi/knowledge` in each. (A dev box started before
hi v2.6.449 lacks the variable until it starts again; the address
works.) The lead's box only reads. The browser can't reach it: a page
calls the app's own server, which calls hi.

| Call | Gives |
|---|---|
| `GET /channels` | the app's channels: `id`, `name`, `label`, `private`, `messages`, `files`, `canvases` [{`id`, `title`}], and the status above |
| `GET /messages?channel=<id or name>&since=7d&until=&thread=<ts>&limit=1000` | messages, oldest first: `ts`, `thread` (its thread's first message), `name`, `text`, `edited`, `files` [{`id`, `name`, `type`, `size`}]; `more` and `next`: ask again with `since=next` |
| `GET /files/<file id>` | a shared file, or a canvas as HTML |
| `POST /search` | exact words, in the documents' pages and the channels' messages and files: `{"results": [{"text", "score", "when", "source"}]}`, the best first. `text` is the words around the match. Instant and free |
| `POST /recall` | what the memory has that answers a question: `{"memories": [{"text", "when", "score", "sources": [...]}]}`. A summary's `sources` are those of the facts it was made from |
| `POST /ask` | an answer written from the memory: `{"text": "...", "sources": [...]}`. Slower, and one model call. `/reflect` is the same |
| `GET /sources` | the channels and the collections, with their state |
| `GET /collections` | the collections: `name`, `description`, `documents`, `pages`, `done`, `cost` |
| `POST /collections` | `{"name": "lamp-tests", "description": "..."}`: makes one, or changes it. An upload makes its collection too. `app_only: true`: only the app's code reads it (below) |
| `DELETE /collections/<name>` | the collection, and its documents leave the memory (unless they are in another collection or a channel) |
| `POST /documents` | a form with `file`, `collection`, and optional `name` and `date` (YYYY-MM-DD, the document's own date): `{"id", "name", "state", ...}`. At most 100 MB |
| `POST /estimate` | a form with `file`: `{"pages", "read_usd", "memory_usd", "usd", "words"}`. Nothing is read or kept. For a zip only `words` is filled: estimate its files one by one |
| `GET /documents?collection=<c>&q=<name>` | the documents, newest first: `id`, `name`, `kind`, `collections`, `state`, `error`, `pages`, `cost`, `preview` |
| `GET /documents/<id>` | one document |
| `GET /documents/<id>/pages[/<n>]` | its pages as the memory got them (Markdown); one page (`/<n>`) also has a PDF page's text layer |
| `GET /documents/<id>/file` | the file as uploaded |
| `DELETE /documents/<id>[?collection=<c>]` | out of one collection, or out of all: then out of the memory |
| `POST /read` | the page reader on one file, `{"name": "drawing.pdf", "data": "<base64>", "first": 1, "last": 3}`: `{"pages", "read": [{"n", "how", "text", "layer"}], "cost"}`. Nothing is stored; it costs about $0.001 a page |

`since` and `until` take a ts, a date (`2026-01-02`), a time ago (`7d`,
`2h`), or `all`. A thread comes whole with `thread=<ts>`, however old.

A **source** says where a result comes from:

```json
{"file": "report.pdf", "page": 3, "collection": "lamp-tests", "document": "1a2b3c4d5e6f7a8b"}
{"channel": "C0123ABCD", "channel_name": "prod-lamp", "ts": "1790000000.000100", "thread": "1790000000.000100", "link": "https://….slack.com/archives/…"}
{"file": "spec.pdf", "page": 2, "channel": "C0123ABCD", "channel_name": "prod-lamp", "link": "…"}
```

Show each result with its source: the file and page (link to the page
with `GET /documents/<document>/pages/<page>`), or the Slack link. A
`link` that has no `/archives/` only opens the channel.

### Uploading

```js
const form = new FormData();
form.append("collection", "lamp-tests");
form.append("file", new Blob([bytes]), "report.pdf");
form.append("date", "2026-11-02"); // optional: the document's own date
const doc = await (await fetch(`${process.env.HI_KNOWLEDGE_URL}/documents`, { method: "POST", body: form })).json();
// doc.id: keep it beside the app's own record; GET /documents/<id> until doc.state is "done"
```

```python
with open(path, "rb") as f:
    r = requests.post(f"{os.environ['HI_KNOWLEDGE_URL']}/documents",
                      data={"collection": "lamp-tests"}, files={"file": (name, f)})
doc = r.json()  # {"error": "hi: ..."} with a 4xx when it is refused
```

JSON works too, for a file the code already holds:
`{"collection": "lamp-tests", "name": "report.pdf", "data": "<base64>"}`.

`state` goes `reading` → `storing` → `done` (or `failed`, with `error`;
`waiting` for sound and video, which a later hi reads; `unpacking` for a
zip, whose files become documents of their own). A text or Office file
is done in seconds; a PDF of 100 pages in a few minutes.

### A page where people upload

When people upload files in the app (a "Documents" page, an attachment
on an order), build it in three parts:

1. **The page** posts the file to the app's own server (a form or
   `fetch` with `FormData`). Show the 100 MB limit before sending.
2. **The app's server** checks who it is (`X-Hi-Email`, from hi's
   sign-in) and what they may upload, then sends the same form on to
   `$HI_KNOWLEDGE_URL/documents`. It keeps its own record: the document
   `id`, who uploaded it, and for what. For a large file, `POST
   /estimate` first and show `words`, so the person can choose.
3. **The page** shows `state` until it is `done` (ask the app's server,
   which asks `GET /documents/<id>`, every few seconds), then the pages
   (`GET /documents/<id>/pages`) or a search box.

```js
// The app's server (Express-like): the browser's form, sent on to hi.
app.post("/api/documents", upload.single("file"), async (req, res) => {
  const form = new FormData();
  form.append("collection", "orders");
  form.append("file", new Blob([req.file.buffer]), req.file.originalname);
  const answer = await fetch(`${process.env.HI_KNOWLEDGE_URL}/documents`, { method: "POST", body: form });
  const doc = await answer.json();
  if (!answer.ok) return res.status(answer.status).json(doc); // show doc.error to the person
  await db.documents.insert({ id: doc.id, by: req.headers["x-hi-email"], order: req.body.order });
  res.json(doc);
});
```

Use one collection per kind of document (`orders`, `supplier-specs`),
not one per person or record: the app's own records say whose a document
is, and a search narrows to a collection. When people may only see some
documents, make the collection `app_only` and filter by the app's
records before showing results.

- **The same file once.** The same bytes, uploaded again, to another
  collection, or shared in a recorded channel, are read and stored once.
  A second upload costs nothing, and gives the same `id`.
- **A new version.** The same `name` in the same collection with other
  bytes is a new version: the old one leaves that collection when the
  new one is stored.
- **The cost first.** Reading costs about $0.001 a page, and the memory
  about $0.002 a page with hi's own choice of model. Before a large upload, `POST /estimate` the file
  and show the user `words`, or `usd`, and let them choose. Nothing
  waits for hi to say yes.
- **Preview and dev box.** They write to the same knowledge as
  production. What they upload is marked `preview: true` (a trial), and
  developers can delete it in the Knowledge view. Tests delete what they
  upload: `DELETE /documents/<id>`.

### Narrowing a search to a channel, a product, a collection or a time

`search`, `recall` and `ask` take a JSON body:

```json
{"query": "what must the OCR read?", "channel": "dev-ocr"}
{"query": "open questions", "channels": ["C0123ABCD", "prod-hub"]}
{"query": "dimming", "labels": ["lamp"]}
{"query": "max dimming level?", "collections": ["lamp-tests"]}
{"query": "max dimming level?", "source": "docs"}
{"query": "what changed this week?", "since": "7d"}
{"query": "PX-2210 \"drop test\"", "source": "slack", "limit": 50}
```

- `channel` or `channels`: one or more channels, by ID or name. Only
  their memories come back.
- `labels`: the owners' label for each channel (often the product).
  Use it when a product has several channels.
- `collection` or `collections`: one or more document collections.
- `source`: `docs` (every collection, no channels) or `slack` (every
  channel, no documents).
- None of them: every channel and every document.
- `since` and `until`: when it was said, or the document's date. Recall
  leaves out the rest; ask is told the dates.
- `max_tokens` (default 4096) bounds what recall gives, or the answer.
- `limit` (search; default 20, at most 100): the most results.

`search` finds every word of the query on the same page or in the same
message, in any order. Put a phrase in quotes to find it as written. A
part number (`PX-2210`, `M8x20`) is a word; its pieces are words too,
but `PX-2211` doesn't find `PX-2210`.

A search never reaches a channel the app no longer records, nor another
app's.

### Collections only the app reads

A collection with `app_only: true` is for the app's code only. hi's
lead, `hi dev knowledge` in the dev box, and developers in the dev page
don't see it: use it when the app shows its documents only to some
people (by its own rules), so nobody gets round them. Owners still see
it in the dev page. The preview reads it, as it is the app's code.

In the dev box a call with `app_only` is refused, and such a collection
isn't seen, also by the app's code when you run it here. Try that part on
the preview.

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

- **search** for exact words: a part number, a name, an error code. It
  is instant and free: use it for a search box as you type.
- **recall** for search by meaning and RAG: memories with their sources;
  the app's own model (`$OPENROUTER_BASE_URL`) writes the answer, or the
  page lists them with links to the page or the thread.
- **ask** for a quick answer in a sentence or a list, when the app
  doesn't need its own prompt.
- **messages** for a timeline, counting, or a summary of a thread or a
  week: give them to the app's model yourself.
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
- Don't keep a second copy of uploaded files in the app to read them
  again: `GET /documents/<id>/file` and `/pages` give them back.
- Don't leave test uploads from the preview or the dev box behind.
- Don't post in those channels: @hi only listens there. The app writes
  to its own channel with `$HI_SAY_URL` (the hi-dev-say skill).
