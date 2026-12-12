# The page reader for agents, and model endpoints in Server → Models

Status: Draft (2026-12-12), for the owner's decisions at the end.

Dependencies: [hi_knowledge.md](../approved/hi_knowledge.md) (the page
reader, the Pages part, Read again), [hi_serve.md](../approved/hi_serve.md)
(`hi serve llm --on local --org`, "The org knows"),
[hi_llm.md](hi_llm.md) (named upstreams), [hi_server_ai.md](../approved/hi_server_ai.md)
(the org's model pass-through), [hi_model_spend.md](../approved/hi_model_spend.md).

## Goal

1. **Agents read documents with hi's reader.** An agent that must read a
   scanned PDF, a drawing, a photo of a label or a slide deck uses the
   reader the knowledge uses. It doesn't install an OCR library or call a
   vision model of its own.
2. **The page model can run on the org's own machines.** In Server →
   Models, an admin picks where each part runs: OpenRouter, as today, or a
   model the org serves (a Strix Halo with `hi serve llm`, or another
   OpenAI-compatible server). Documents then never leave the org, and a
   page costs nothing.

## What hi has already

Nothing here is a new service. Each piece exists; this joins them.

| Piece | Where | What it does today |
|---|---|---|
| The page reader | `knowledge_reader.go` | Every file into Markdown pages: PDF pages drawn at 150 DPI and read by the Pages model, pictures, Office, CAD, HTML, text; retries, the text layer when the model fails, a cache by reader |
| The reader as an API | `POST $HI_KNOWLEDGE_URL/read` | One file in, its pages out, nothing stored (30 MB, `first`, `last`) |
| The reader as a command | `hi dev knowledge read <file>`, `hi app knowledge read` | The same, for the dev box's agents and the lead |
| Where the Pages part runs | Server → Models | A model on OpenRouter, its thinking, the provider it is pinned to |
| The reader's identity | `read.json` | `model@provider thinking prompt`; another identity is "Read again" |
| Models the org serves | `hi serve llm … --on local --org` | Approved by an admin, named `local/<name>`, kept by the org server with its NetBird address and key, up or stopped, passed through `hi server ai` at no cost |
| Upstreams by name | hi_llm.md (draft) | An OpenAI-compatible server the org names, beside OpenRouter |

Found on 2026-12-12: one of the org's Strix Halo machines already serves
the Pages model, Qwen4-35B-A3B, with a server started by hand, not with
`hi serve` (so `hi serve ls` doesn't show it). It listens on `127.0.0.1`
only, speaks OpenAI's API, has 16 slots and 262k context, and:

- takes the reader's request as it is: `reasoning.effort`, `seed`,
  `top_k`, and temperature 0 decodes greedy; OpenRouter's `provider` is
  ignored;
- wrote 114 tokens in 0.9 seconds (with its MTP drafter), so a page of
  about 900 tokens takes seconds, 16 at a time;
- has vision off: it was started without its vision tower. It takes
  pictures as data URLs once it is started with one.

What is missing:

- Agents find the reader only through the knowledge skill, so an agent
  asked to "read this scan" doesn't think of it.
- The app's models proxy, which every page call goes through, knows only
  OpenRouter.
- Server → Models can't name anything but an OpenRouter model.

## The design

### 1. The reader for agents: a skill, not a service

A new dev box skill, `hi-dev-read`, for every task that reads a document:
OCR, a scan, a photo, a drawing, a form, a table in a PDF, a slide deck.

- From the dev box: `hi dev knowledge read <file> [--pages 1-3] [--json]`.
- From the app's code: `POST $HI_KNOWLEDGE_URL/read`, for a file the app
  reads once and doesn't keep (a form to fill in, an invoice to check).
- A document the app searches again later goes into the knowledge
  (`POST /documents`) instead: it is read once and kept.
- Don't install tesseract, pdfplumber, an OCR model, or call a vision
  model to read pages: they read worse, and send the document to wherever
  they run.

The skill doesn't choose where pages are read. hi does, from Server →
Models (below), for every reader call at once.

The lead's instructions gain one line: `hi app knowledge read <file>`
reads a file someone shares.

### 2. Endpoints in Server → Models

Server → Models gets a card, **Endpoints**: where hi's parts can send
their calls.

| Endpoint | Comes from | Key |
|---|---|---|
| OpenRouter | built in, the default | the machine's or the app's, as today |
| `local/<name>` | each model served with `hi serve llm --on local --org` and approved | the org server's, never shown |
| `local/<name>`, adopted | a server already running on a machine, started by hand: `hi serve llm --url http://127.0.0.1:<port>/v1 --org` runs only hi's front for it, so it is named to the org as a served model is | the org server's, never shown |
| `<name>`, added by an admin | an OpenAI-compatible URL on another network: a vendor's private endpoint | typed once, kept in the server's vault, never shown |

Each endpoint shows:

- whether it is up, and its models (from `GET /v1/models`);
- whether it reads pictures: hi sends a small test page and checks the
  answer;
- **Test**: reads a sample page and shows the text and the seconds it
  took.

Each part (Memory, Pages, Media) gets **Runs on**: OpenRouter, with a model
and a provider as today, or an endpoint and one of its models.

Simple words under the card:

- A page read on an endpoint costs nothing on OpenRouter. The document
  goes only to that endpoint.
- A model the org serves is slower than OpenRouter. A large upload takes
  longer.
- When the endpoint is down, the pages wait. They are read when it is
  up again.

### 3. How a call reaches an endpoint

The app's models proxy (`newAppModelsProxy`) gains the endpoints. A
call whose model is `local/<name>` or `<endpoint>/<model>` goes to that
endpoint with its key, not to OpenRouter:

- the request is sent as OpenAI's chat API: `provider` is left out, and
  OpenRouter's `reasoning.effort` becomes what the endpoint takes
  (`reasoning_effort`, or llama.cpp's `chat_template_kwargs`), as the
  verification below finds;
- the call is recorded in the app's spend as `Via: local`, at $0, with
  its tokens and time, so the Cost view counts the pages;
- the timeout is 10 minutes, as for `hi server ai`'s local models.

The reader's identity becomes `local/<name>@org thinking:high prompt:…`,
so moving the Pages part to an endpoint shows Read again, as a new
model does today. Nothing is read again until an owner says so.

### 4. Waiting, not falling back

Today a page the model fails on twice keeps its PDF text layer. That is
right for a page the model can't read. It is wrong when the endpoint is
down: every page would quietly lose its pictures and tables.

When the Pages part runs on an endpoint and the endpoint is down, or
answers 502, 503 or 504:

- the page is not marked read; the document waits, with the words "The
  page model, local/<name>, is stopped. hi reads the pages when it is up
  again.";
- the worker tries again every 5 minutes, and the Knowledge view and
  `GET /documents` show the wait;
- `POST /read` answers 503 with the same words, so an agent tells the
  person and doesn't retry in a loop.

### 5. The estimate

On an endpoint the estimate says "hi reads its N pages on local/<name>,
at no cost, in about M minutes", from the endpoint's measured seconds per
page (Test, and each page read since).

### 6. Security

- Only the server's owner and admins add, change or remove an endpoint.
  The change is logged with who made it.
- An added endpoint's key is write-only: kept in the server's vault,
  given to the proxy, never in the page, a log or `models.json`.
- The page says, beside an added endpoint, that documents are sent to
  its address.
- A served model is reached only on a NetBird address, as `hi server ai`
  does today (`100.64.0.0/10`).

## Releases

1. **The reader for agents.** The `hi-dev-read` skill and the lead's line.
   No new code beyond the skill and its test.
2. **The Pages part on a model the org serves.** `local/<name>` in the
   app's models proxy, Runs on for the Pages part, waiting, the estimate,
   the identity. `hi serve llm --url … --org`: hi's front for a server
   started by hand (its key, its NetBird address, its access log, the
   admin's approval), so the server already running on the Strix Halo is
   the first endpoint. A vision recipe for `hi serve` comes after, for
   machines without such a server.
3. **Endpoints an admin adds.** The Endpoints card, Test, the vault key,
   Runs on for the other parts.

Later: the Memory part on an endpoint (Hindsight's own model setting);
an app's own code using the org's endpoints through `OPENROUTER_BASE_URL`;
`hi read <file>` on a device, outside apps.

## Verify before building

1. **Vision on the server already running.** Started with its vision
   tower, it reads a page as a data URL. Its owner restarts it so. For
   other machines: Unsloth publishes Qwen4-35B-A3B as GGUF and says it
   reads images in llama.cpp with its vision projector; check that the
   repository has the `mmproj` file, and that the pinned llama.cpp image
   serves it with `--mmproj`.
2. **Same pages as today.** Read 50 pages of the 620-page benchmark
   locally (Q8 and a 4-bit quant) and compare them with DeepInfra's at full
   precision: numbers found, tables, cut pages.
3. **Speed.** Seconds per page with thinking high, one page and 16 at a
   time, with a team running beside it. A page today is about 1,800
   tokens in and 900 out; the server already running writes about 125
   tokens a second on a short answer.
4. **The request.** Which of `seed`, `top_k`, `temperature` and thinking
   the endpoint honours, and how thinking is turned up.
5. **Down and up.** Stop the served model halfway through a 30-page PDF:
   the pages wait, and they are read when it starts again.

## Decisions for the owner

1. **When the endpoint is down:** the pages wait (proposed: documents
   never leave the org), or they go to OpenRouter's model.
2. **Release 2's endpoints:** models served or adopted with `hi serve
   --org` (proposed: approved, keyed, NetBird only, and it covers the
   server already running), with endpoints added by URL in release 3; or
   both in release 2.
3. **The apps' own code:** may an app's code and its agents use the org's
   served models through their models proxy? A Strix Halo serves a few
   calls at a time, for every app. Proposed: hi's parts only, at first.
4. **Outside apps:** do people on their devices need `hi read <file>` now,
   or later?

## Considered and rejected

- **A separate OCR service.** The reader needs the PDF drawing in the
  app's memory box, the cache beside each file, the reader's identity
  and Read again, and the app's spend log. A second service would copy
  all of them, and drift.
- **A skill that picks the endpoint.** Each agent would decide where a
  document goes, and two agents could read the same file two ways. Where
  documents are read is an admin's choice, made once, for every reader
  call.
- **OCR libraries in the boxes** (tesseract, PaddleOCR). They miss tables,
  drawings and handwriting that the page model reads, and they would be
  one more thing in every box to keep up to date.
