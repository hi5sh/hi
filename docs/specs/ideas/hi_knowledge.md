# Knowledge: what an app learns from its Slack channels and documents

Status: Draft (2026-12-11). Decisions 1-10 taken with the owner on
2026-12-11. The open questions at the end are left.

Dependencies: [hi_slack_ingest.md](../approved/hi_slack_ingest.md) (the
recorded channels, the `-slack` bank, `$HI_SLACK_URL`, the estimate),
[hi_app_dev_view.md](../approved/hi_app_dev_view.md) (the dev page's side
views), [hi_model_spend.md](../approved/hi_model_spend.md) (the models
proxy and what each call counts as), [hi_serve.md](../approved/hi_serve.md)
(models served by hi, for later), the lead's memory (Hindsight,
`app_memory.go`), the server's models (`server_models.go`).

## Goal

An app learns from its sources: the Slack channels it records, and the
documents its users upload. Example: lamp-dev keeps a product team's
reports, slides, drawings and CAD files, and the team's Slack channel
prod-lamp. A developer wants the app to answer "which variant of the
housing ran coolest, and where is that measured?" with the value, the file
and the page.

- **One knowledge per app.** Slack threads, shared files and uploaded
  documents go into the same memory, so a fact links to the talk around
  it.
- **Every page is read.** Text, tables, drawings and scans, page by page,
  with the page number kept.
- **An answer says where it comes from.** The file and page, or the Slack
  message.
- **No app builds this again.** The app's code uploads, searches and
  reads through hi, at `$HI_KNOWLEDGE_URL`. The agents in the dev box
  learn it from one skill.
- **The cost is known before it is spent.** An estimate for each upload;
  large ones wait for a go.

## Why

An app's developer asked its dev box for "the documents of a product
processed the same way as Slack, in a Hindsight database, with an
estimate of what the memory costs". hi's memory took only Slack, so the
agent built a document memory inside the app: its own fact extraction,
embeddings, entity graph and search, in SQLite, about 800 lines. In two
weeks it read 400 files (1,655 pages, slides and pictures) for $15 and
built 12,800 facts for $30. It works, and it showed what hi lacks
(measured 2026-12-11):

- **Hindsight's own file reader (`files/retain`) keeps no pages and drops
  pictures.** An 8-page slide PDF of test results gave 1,117
  characters. The app's reader, with a vision model, gave 13,500. Scans and
  drawings give nothing.
- **The Slack bank is set to "concise".** It kept 4-13 facts a file, where
  the app kept 13-71.
- **The same file was paid for twice.** 24 files were both shared in
  Slack and uploaded to the app.
- **The app's search lost names.** Its facts kept a measured value but
  dropped the name of the variant it was measured on, so 2 of 11 test
  questions found nothing. Hindsight found all 11 (10 in its first 3),
  but never with a page, and in about 13 s a search.
- **The app had to guard its documents itself.** Its tools answer only its
  owner; hi's lead is refused.

## Decided

1. **The name is Knowledge.** What an app learns from its sources. The
   dev page's Slack view becomes the Knowledge view, with a brain icon.
   "Memory" stays the name of the engine (Hindsight), and "the lead's
   memory" is the lead's own bank. Not "app memory": that is the lead's
   memory too, which the app's code must never read.
2. **The same memory box and the same bank.** Each app keeps one memory
   box with two banks: the lead's, and the knowledge bank. The knowledge
   bank is today's `<app>-slack` bank, with a new alias; nothing is read
   again.
3. **hi reads files itself, page by page.** Every page of a PDF or a
   picture goes through a vision model (OCR), which writes it out as
   Markdown. The text layer is kept too. The pages are kept beside the
   file, so they are read once.
4. **The page model is cheap, with thinking off.** The default is
   `qwen/qwen3.8-flash`, qualified on the benchmark below, until
   `qwen/qwen4-35b-a3b` has been through all of it. qwen4 did better in
   the tests so far (see "What it costs"), costs less, and runs fast on
   the org's own machines. The server's admins can pick another model on
   the admin page.
5. **Models that hi serves come later** (`hi serve llm`, on the machine
   or the org's). On the roadmap, under `hi serve llm --on local`.
6. **A Slack channel is shared.** The server records it once and reads its
   files once, for all apps (as today). Each app pays its own memory.
7. **Document collections belong to one app.** Each app makes its own.
   Collections shared between apps come later, if they are needed.
8. **Who adds sources:** owners who are in a Slack channel add it (as
   today). The app's code makes collections and uploads to them. The
   owners can upload and delete on the dev page.
9. **Anyone who can use the app can read its knowledge.** The app's
   developers add any limits in the app. Private Slack channels stay
   filtered per person (`X-Hi-For`), as today.
10. **A deleted file leaves the memory at once.** A Slack channel or a
    collection taken away leaves this app's memory. What was spent is
    spent. Google Drive folders come later, as another source.

## Words

| Word | Meaning |
|---|---|
| Knowledge | What one app learns from its sources: the knowledge bank and what hi keeps for it. |
| Source | Where knowledge comes from: a Slack channel, a document collection, later a Drive folder. |
| Collection | A named set of documents, made by the app (one per product, say). |
| Document | One file in a collection: its bytes, its pages, its versions. |
| Page | A PDF page, a slide, a sheet, a picture, or a part of a long text. The unit hi reads and cites. |
| Reader | hi's code that turns a file into pages. |

## The design

### One memory box, two banks

| Bank | Holds | Read by |
|---|---|---|
| The lead's (`team-<app>`) | What the lead learns in its conversations | The lead only |
| Knowledge (`<app>-slack`, alias `<app>-knowledge`) | Slack threads, shared files, uploaded documents | The app's code, the dev box, the lead |

hi keeps the old bank id, so nothing is read again (for the busiest app,
reading its channels again costs about $57). The alias is added once. hi
uses it in what it shows, and the old id in its own calls.

Each source keeps its own settings in the bank, as Hindsight retain
strategies (`retain_strategies`, picked on each item with `strategy`):

- `slack`: today's settings (concise).
- `docs`: full detail, with this text after the owner's: "Keep each
  design variant's or version's name with its results. Keep every value
  with its unit, and what it measures. Keep part numbers, materials,
  suppliers, standards, decisions and dates."

The owners edit one text, "What the knowledge keeps" (the bank's
`retain_mission`, today's "What the memory keeps"). It applies to every
source.

### Sources

**Slack channels** stay as hi_slack_ingest.md has them. The server records
each channel once. Each app that subscribes retains its threads. New:
shared files go through the reader (below), once per server, and each app
retains their pages.

**Document collections** are the app's own. The app's code makes them
(`POST /collections`) and uploads to them. A collection has a name, a
description, and one switch, `app_only`: when it is on, only the app's
own code reads it. hi's lead and the dev box's `hi dev knowledge` leave it
out, so they can't go around limits the app keeps.

hi keeps them in the app's folder, `~/app-<app>/knowledge/`, which the
app's snapshots and backups already cover:

```text
knowledge/
  collections.json        names, descriptions, app_only, who made them
  index.json              every document: collection, path, name, versions, state, cost
  files/<sha256>          the file as uploaded
  files/<sha256>.pages/   0001.md ... (the page model's Markdown), 0001.txt (the text layer),
                          read.json (kind, pages, model, prompt version, cost, how each page was read)
```

A Slack file's pages are kept beside the server's copy of the file
(`slack-ingest/<channel>/files/<id>.pages/`), so every app uses the same
reading.

### The reader: every file into pages

| Kind | Pages | How |
|---|---|---|
| PDF | Each page | Drawn at 150 DPI, through the page model. The text layer is kept beside it. |
| Picture (JPEG, PNG, WebP, GIF, HEIC) | One | Through the page model. |
| Slides (PPTX) | Each slide | Text frames in order, tables as Markdown, chart data from the slide's own XML as tables, speaker notes, each picture through the page model. |
| Word (DOCX) | Parts of about 3,000 characters, split at headings | Paragraphs, headings, tables, each picture through the page model. |
| Sheets (XLSX, CSV) | Each sheet, in parts of up to 2,000 rows | Markdown tables. |
| HTML | Parts of about 3,000 characters | Text and tables. Inline pictures through the page model. Nothing is fetched. |
| Text, Markdown, JSON, XML, code | Parts of about 3,000 characters | As they are. |
| CAD: STEP, STP, IGES | One | Header (description, file name, the program that wrote it) and the names of the parts and assemblies. |
| CAD: 3DM, F3D, SLDPRT, STL, other | One | The file's name, kind and size. Nothing else is read from binary CAD for now. |
| Zip | None | Each file inside becomes a document, with its path in the zip. At most 10,000 files, 2 GB unpacked, two zips deep. |
| Audio, video | One | The Slack media model, as today. |

In one real app's 400 files, these kinds were HTML 87, PDF 72, STEP and STP
59, 3DM 50, PPTX 39 (477 slides and the 417 pictures in them, more than
half of what was read), DOCX 25, zip 23, XLSX 15, XML 9, pictures 8, F3D 6.

**OCR every page.** Each PDF page and picture goes through the page model,
even when it has a text layer. It costs under $0.001 a page, about 2% of
what the memory then costs, and it keeps tables, reading order, and text
in drawings that a text layer loses. The text layer is kept and used when
the model fails, and by the word search.

The request, from a benchmark of 620 report pages with checked
transcriptions (2026-09), where Qwen3.8 Flash was picked for quality,
tables, cost and speed:

- one 150 DPI lossless PNG page a request, at most 8 pages at a time an
  app;
- the "literal" prompt (versioned, its hash kept in `read.json`): write
  out only what is printed, tables as Markdown tables, charts by their
  printed labels, never guessed values. One addition: a page with a
  drawing, a photo of a part, or a plot gets a short "What the picture
  shows" list (parts, shapes, printed dimensions, what each axis is);
- temperature 0, top-k 1, seed 0, the provider pinned with no fallbacks,
  at most 16,384 tokens out, **thinking off**;
- one retry. A page that fails twice keeps its text layer and is marked
  "not read". A page cut at the token limit is marked "cut".

Thinking off matters. With Qwen's default thinking, the same 8 pages cost
2.7 times as much, one page ran to the 16,384-token limit repeating
itself, and 2 of the 16 answers were empty (measured 2026-12-11).

**Where it runs.** hi draws PDF pages in the app's memory box, with
`pypdfium2`, which the Hindsight image (0.10.3) already has: 8 pages in
1.2 s. hi sends the file on stdin and gets the PNGs back. It then asks
the model from Go, through the app's models proxy, as
`appSlackConvert` does. The calls count as `knowledge-pages` in the app's
spend. Office files, HTML, CAD and zips are read in Go.

### Into memory: one item per page

Each document is one Hindsight document, `file:<first 16 hex of sha256>`,
with one item per page:

- **content:** "Page 3 of 8 of `2026-12-02 housing test.pdf` (collection
  lamp):" and the page's Markdown;
- **metadata:** `file`, `page`, `pages`, `collection` or `channel`,
  `sha256`;
- **tags:** `source:docs` and `collection:<name>`, or `source:slack`,
  `channel:<id>` and `label:<label>`;
- **timestamp:** the date in the file's name (`2026-12-02 …`), else when
  it was uploaded or shared;
- **strategy:** `docs`, or `slack` for Slack's threads.

All of a file's pages go in one synchronous call. Hindsight puts items
with the same `document_id` into one document only then; an async call
with two of them is refused (seen 2026-12-11). A new version of a file is
a new document; the old version's document is deleted when the new one is
stored.

**The same file twice.** hi knows a file by its sha256, in all of an
app's sources. A file that is already in the knowledge is not read or
stored again. hi adds the new place to the document's tags and to its
own index. Hindsight changes a document's tags without reading it again;
it only rebuilds the summaries made from it, a small cost. A file in both
Slack and a collection is cited in both.

**Old Slack files** stay as they were stored (`slack-file:<id>`, through
`files/retain`). The owners can read a channel's files again with the
reader, after an estimate (open question 4).

### Asking: search, recall, ask, with sources

| | What | Speed | Cost |
|---|---|---|---|
| `search` | Words, in the pages and the Slack log; hi's own | Instant | Free |
| `recall` | Meaning, in the knowledge bank (Hindsight recall) | About 13 s on CPU | Under a cent |
| `ask` | An answer written from recall (Hindsight reflect) | 20-60 s | A few cents |

Every result carries its sources: `[{file, page, collection, document}]`
or `[{channel, ts, link}]`. Hindsight's summaries (observations) don't
name a page themselves, so hi asks recall for the facts behind each
summary (`include.source_facts`) and takes the pages from their metadata.

Filters on all three: `source`, `collection`, `channel`, `label`,
`since`, `until`.

The word search is a scan of the kept page text. For one app's 1,655 pages
(about 2 MB of text) that takes milliseconds. An index comes only if it
gets slow.

### The API: `$HI_KNOWLEDGE_URL`

The broker's API (today `$HI_SLACK_URL`, which only reads) under a new
name, and now with writes. `$HI_SLACK_URL` and its paths keep working.

```text
GET    /sources                         channels and collections, each with its state
GET    /collections                     POST /collections {name, description, app_only}
DELETE /collections/<name>              its documents leave the memory
GET    /documents?collection=&q=        POST /documents (multipart: file, collection, name, date)
GET    /documents/<id>                  state, versions, estimate, cost
GET    /documents/<id>/pages[/<n>]      the page text (Markdown, and the text layer)
GET    /documents/<id>/file             the file
POST   /documents/<id>/go               start an upload that waits for a go
DELETE /documents/<id>
POST   /search  /recall  /ask           {query, filters} -> results with sources
GET    /channels  /messages  /files/<id>   Slack, as today
```

A document's state is one of: `reading`, `waiting` (for a go), `storing`,
`done`, or `failed` (with why). `GET /sources` gives the same for each
source, as the Slack view's dots do today.

### Preview and production

Production's code reads and writes the app's knowledge. The preview reads
it too, and writes to a knowledge of its own (`knowledge-preview/`, bank
`<app>-knowledge-preview`). A developer tests uploads without changing what
production knows. `hi dev knowledge clear` and the dev page empty the
preview's knowledge (open question 2).

### Cost: the estimate and the go

1. **Reading** costs about $0.001 a page. hi counts the pages first, for
   free. An upload whose reading would cost more than $5 waits for a go.
2. **Memory** is estimated from the characters read, as the Slack estimate
   does (hi_slack_ingest.md, release 6). An upload whose memory estimate is
   over the app's limit (default $2, set in the Knowledge view) waits for
   a go: from the app's code (`POST /documents/<id>/go`), or from an owner
   on the dev page.

The app's code shows the estimate to its user, as the developer in "Why"
asked for.

A go tells the spend watch: the hour's spend may exceed its usual rate by
the amount approved. Approved spend raises no incident.

The Cost view gets a row for each collection, next to each channel's row:
`knowledge-pages` and its share of `memory`.

### The dev page's Knowledge view

The side button with a brain icon, where the Slack button is today.

- **At the top:** whether the knowledge is done (a dot), this month's
  cost, "What the knowledge keeps" (owners edit it).
- **Slack channels:** as today.
- **Documents:** each collection, with its documents, pages, state and
  cost. A document opens to its pages. The owners upload and delete; the
  limit for a go is set here.
- **Try it:** a question box, with search, recall and ask, and the sources
  of each result.

Short STE-style bullets under the controls, as the other views have.

### The agents' skill

`hi-dev-knowledge` replaces `hi-dev-slack`. It says:

- what the app's knowledge holds, and how to tell that it is done;
- **before building a memory, a vector store or a RAG of the app's own,
  use the knowledge;**
- how to upload, search, recall and ask, and cite the file and page;
- how to show the estimate to the user and send a go;
- fixtures for tests (`hi dev knowledge … --json`).

### The lead

`hi app knowledge search|recall|ask`, on production, read-only, replace
`hi app slack recall|ask`. The lead leaves out `app_only` collections.

### Commands

```text
hi dev knowledge                               the sources, and whether each is done
hi dev knowledge search|recall|ask "<question>" [--collection c] [--channel ch] [--source docs|slack]
hi dev knowledge docs [<collection>]           the documents and their state
hi dev knowledge add <file>... --collection c  into the preview's knowledge
hi dev knowledge read <file> [--pages 1-3]     the reader on one file: pages and cost, nothing stored
hi dev knowledge rm <document>
hi dev knowledge clear                         empty the preview's knowledge
hi app knowledge …                             the same reads, on production, for the lead and admins
```

`hi dev slack` and `hi app slack recall|ask` stay as other names.

### The models

The admin page's Server → Models gets a part:

| Part | Default | Does |
|---|---|---|
| Pages (`pages`) | `qwen/qwen3.8-flash`, thinking off | Writes out every page of a PDF and every picture. It must read images. |
| Media (`slack-files`, today "Slack files") | `google/gemini-3.8-flash` | Writes out audio and video. |

Later (on the roadmap): a part may name a model that hi serves, on the
machine or the org's (`hi serve llm`). The proxy then sends those calls to
the served model, not to OpenRouter. Reading pages that way needs a recipe
with a vision part (llama.cpp's `--mmproj`). Today's
`qwen3.8-flash-next` recipe has none.

## What it costs (measured 2026-12-11)

| | Per page |
|---|---|
| Reading, `qwen/qwen3.8-flash`, thinking off | $0.0009-0.0011 (8 slide pages, 12-25 s median a page) |
| Reading, the same, with its default thinking | $0.0024, and 2 of 16 answers empty |
| Reading, `qwen/qwen4-35b-a3b` on Modal (fp8), thinking off | $0.0008 (the same 8 pages, 12 s median a page) |
| Reading, a frontier vision model in the app's own reader | about $0.027 a picture (417 pictures in 39 slide decks, $11.41) |
| The app's own memory (its model's fact extraction) | about $0.018 (1,655 pages, slides and pictures; $30) |
| Hindsight, one item per page: storing | $0.031 (116 pages, 129,000 characters: $3.64) |
| Hindsight: its summaries, built after storing | about as much again: $1.80 when 39% was built |
| Hindsight in all | about $0.07, today's model (`google/gemini-4-hydrogen`, medium thinking) |

**The page models.** On the 8 slide pages, qwen4-35b-a3b wrote out 248
numbers that Qwen3.8 Flash missed, and Flash wrote out 135 that qwen4
missed. A third reading, by the app's frontier model, has 45 of qwen4's
and 21 of Flash's. qwen4's "What the picture shows" came on 7 of 8 pages.
The same model through Alibaba found fewer numbers than through Modal, so
the provider is pinned. On the benchmark (620 report pages with checked
transcriptions), Flash has $0.00086 a page, 12.5 s median, a character
error rate of 0.074 and table-cell F1 0.89. qwen4, on the first 49 pages
of a run still going: on those same pages, error rate 0.036 against
Flash's 0.046, table-cell F1 0.953 against 0.963, half the cost, 8 s
against 12 s.

**The memory.** A test bank of 24 files (116 pages, the ones that were in
both Slack and the app) with one item per page: all 11 test questions
found, all in the first 3 results. Every result named a file that holds
the answer, with its page where the file has pages; for 3 of the 11 it
was another file than the one the question was written from. Without the
reranker a search takes 0.1 s, but then only 2 of the 11 are in the first
3.

Hindsight costs about 4 times the app's own memory a page, at today's
settings. See open question 6.

## Releases

1. **Knowledge, the name.** The brain icon and the view's words; the
   bank's alias; `$HI_KNOWLEDGE_URL` beside `$HI_SLACK_URL`; `hi dev
   knowledge` and `hi app knowledge` as new names of the Slack commands;
   the `hi-dev-knowledge` skill, about Slack for now. No new behaviour, no
   cost.
2. **The reader.** The Pages model on the admin page; PDFs, pictures,
   HTML and text kinds into pages (OCR every page, the text layer kept);
   pages kept beside the file; Slack files shared from then on read by
   it and stored one item per page; the `slack` and `docs` strategies;
   `hi dev knowledge read`. Tests on a 3-page PDF with a drawing page and
   a scanned page, the model replaced.
3. **Documents.** Collections and uploads: the API, the commands, the
   Documents section of the view; the knowledge folder; the estimate and
   the go, and the spend watch told; the same file once; delete; the
   preview's own knowledge; the Cost view's rows; the skill about
   documents.
4. **Answers with sources.** `search`; recall and ask with sources (file,
   page, link) and filters; the view's "Try it"; the lead's `hi app
   knowledge`; `app_only` collections.
5. **Office, CAD and zips.** Slides, Word and sheets with their pictures
   and chart data; CAD names; zips into documents. An app with a document
   memory of its own can then move its files to its knowledge.

Later: Google Drive folders as a source; models served by hi; shared
collections; old Slack files read again.

## To check before building

1. **Hindsight, one call a file.** A 300-page file in one synchronous
   call: within the proxy's and the box's time limits? Else pages in parts
   of 50, all sent at once with `update_mode: append`, and what that costs
   (append reads the whole document again).
2. **Strategies.** Which bank settings a retain strategy may set
   (extraction mode, mission, chunk size).
3. **Sources from recall.** Do `source_facts` bring back each page's
   metadata for both facts and summaries? Yes for the 11 test questions
   (2026-12-11): facts carry their own, and summaries name the facts
   they were built from. Check it on a bank with many sources.
4. **Recall time.** About 13 s on CPU, nearly all of it the reranker:
   0.1 s without it, but then only 2 of 11 answers in the first 3
   (2026-12-11). Try reranking fewer results, or a reranker on a GPU.
5. **Thinking off.** The test turned it off with `reasoning.enabled:
   false`. Check that hi's thinking setting "none" (sent as
   `reasoning_effort`) does the same for Qwen through OpenRouter.
6. **The picture list.** The "What the picture shows" addition appeared on
   6 of 8 slide pages with Flash and 7 of 8 with qwen4, with no test of
   its quality. Check it on 20 drawing pages against what a person reads
   in them.
7. **pypdfium2.** A test that fails when the pinned Hindsight image lacks
   it. Fallback: go-pdfium's WebAssembly build, in Go with no cgo.
8. **The page model.** qwen4-35b-a3b through all 620 benchmark pages,
   with thinking off and with it on, on a pinned provider that keeps the
   request's settings (Modal takes no `seed`). Then the default.
9. **A vision recipe** for a model hi serves (later): qwen4-35b-a3b with
   its vision part, on the org's own machines.

## Considered and rejected

- **Hindsight's `files/retain` for documents.** No pages, no pictures, no
  scans.
- **A bank or a box of its own for documents.** Facts in Slack and in
  documents would not link. A file in both would be paid for twice, and
  the page would have two views.
- **Drawing Office files with LibreOffice.** A big image to build and
  keep. The text, the pictures and the chart data cover most slides.
  Again later, if slides whose meaning is their layout read badly.
- **A vector store of hi's own.** Hindsight has banks, tags, documents and
  recall. The word search is hi's own only because it is instant and free.
- **"App memory" as the name.** See decision 1.
- **Collections shared between apps, and limits per person in hi.** Not
  needed now (decisions 7 and 9).

## Open questions

1. **Order:** Office, CAD and zips (release 5) before answers with sources
   (release 4)? More than half of what one app read was slides and the
   pictures in them.
2. **The preview's own knowledge,** or does the preview only read
   production's?
3. **The limit for a go:** $2 an upload for the memory, $5 for reading?
4. **Old Slack files:** offer to read them again with the reader, a
   channel at a time, with an estimate?
5. **The word search:** is a scan enough for the app's search box, or does
   it need an index from the start?
6. **The memory's cost.** About $0.07 a page at today's settings, 4 times
   the app's own memory. Before release 3, test on the same 24 files:
   less thinking for documents, a cheaper model for the `docs` strategy,
   and documents without summaries. Keep the one that still finds all 11
   answers in the first 3.
