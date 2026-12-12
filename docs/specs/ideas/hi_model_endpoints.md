# The page reader for agents, and model endpoints in Server → Models

Status: Draft (2026-12-12). The owner decided: the reader skill
(release 1, built in v2.6.450), endpoints first as proposed, failing over
to OpenRouter when an endpoint is down. Open questions at the end.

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

The org also runs a DGX farm with a gateway for the same model, Qwen4-35B-A3B,
reachable only on the VPN, with a key. Checked on 2026-12-12 from the
machine that runs the apps:

- it answers in about 0.1 seconds, and lists `qwen4-35b-a3b`;
- it reads pictures: a test page with a table, sent with the reader's
  prompt and settings as they are (`reasoning.effort`, `seed`, `top_k`,
  temperature 0), came back right, table and all, in 9.4 seconds with
  thinking high (185 thinking tokens) and 3.7 seconds with thinking off;
- it is shared with a production crawler that keeps about 25 requests in
  flight: a client keeps 4 or fewer at once, waits up to 30 minutes, and
  retries a 5xx at most twice, with backoff;
- with thinking on, the thinking comes back in `message.reasoning`, the
  answer in `message.content`.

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
| OpenRouter | built in | the machine's or the app's, as today |
| `<name>`, added by an admin | an OpenAI-compatible URL the org runs: the DGX farm's gateway, a vLLM or llama.cpp server | typed once, kept in the server's vault |
| `local/<name>` | a model served with `hi serve llm --on local --org` and approved (release 3) | the org server's |

An added endpoint has:

- a name (`dgx`), the URL (`http://<host>:4000/v1`), and the key: a
  shared key from the server's vault (`shared/local-inference`, set in
  Shared keys), so it has versions and one place to change it;
- **At most at once**: how many calls hi sends it at a time, for all apps
  together (4 by default: the DGX farm asks for 4);
- its models, from `GET /v1/models`, and for each whether it reads
  pictures (hi sends a small test page);
- **Test**: reads a sample page, and shows the text and the seconds.

Each part (Memory, Pages, Media) gets **Runs on**: OpenRouter, with a model
and a provider as today, or an endpoint and one of its models. A part on
an endpoint keeps its OpenRouter model too: it is the **fallback**
(section 4).

Simple words under the card:

- A page read on an endpoint costs nothing. The document goes only to
  that endpoint, unless it is down.
- When the endpoint is down, hi uses the OpenRouter model below it.
- hi sends an endpoint at most the calls it allows at once, for all apps.

`hi serve llm` doesn't change for this. It starts and runs servers on
the org's own machines; an endpoint is a server someone else runs, and
hi only sends it calls.

### 3. How a call reaches an endpoint

The app's models proxy (`newAppModelsProxy`) gains the endpoints. A
call whose model is `<endpoint>/<model>` goes to that endpoint with its
key:

- the request is sent as OpenAI's chat API, without OpenRouter's
  `provider`; thinking is sent as `reasoning.effort` and, for an endpoint
  that wants it, as `chat_template_kwargs.enable_thinking`;
- the answer is `message.content`; `message.reasoning` is not part of a
  page;
- a queue per endpoint, shared by every app on the machine, keeps to
  **At most at once**. The reader still reads 8 pages of a file at a
  time; the rest wait in the queue;
- the call is recorded in the app's spend as `Via: <endpoint>`, at $0,
  with its tokens and seconds, so the Cost view counts the pages;
- the timeout is 30 minutes.

The reader's identity becomes `dgx/qwen4-35b-a3b thinking:high prompt:…`,
so moving the Pages part to an endpoint offers Read again, as a new
model does today. Nothing is read again until an owner says so.

### 4. Failing over to OpenRouter

When the endpoint can't take a call, the call goes to the part's
OpenRouter model:

- **Down**: a refused connection, a name that doesn't resolve, a timeout,
  or a 5xx after 2 retries with backoff (5 and 20 seconds).
- **Not down**: a 4xx. A 401 is a wrong key: the call fails, and the
  admin page says so on the endpoint; it doesn't quietly go to OpenRouter.
- After a failure, the endpoint is marked down for 2 minutes: calls go
  straight to OpenRouter, then hi tries the endpoint again. The
  Endpoints card shows when it was last down, and the app's ops channel
  hears once when it goes down and when it is back.
- A page read on OpenRouter keeps OpenRouter's reader in `read.json`. Read
  again then offers those pages, to read them on the endpoint at no cost,
  when an owner wants it.

A page the model can't read (it fails on the endpoint and on OpenRouter)
keeps its PDF text layer, as today.

### 5. The estimate

On an endpoint the estimate says "hi reads its N pages on dgx, at no
cost, in about M minutes", from the endpoint's measured seconds per page
and its **At most at once**; if the endpoint is down, it gives
OpenRouter's cost.

### 6. Security

- Only the server's owner and admins add, change or remove an endpoint.
  The change is logged with who made it.
- An endpoint's key is kept in the server's vault and given to the proxy.
  The page shows only that it is set; a log never has it.
- The page says, beside each endpoint, that documents are sent to its
  address.
- No real address goes in hi's repository, docs or tests:
  `http://inference.corp.example:4000/v1` stands for one.

## Releases

1. **The reader for agents** (v2.6.450). The `hi-dev-read` skill, a line in
   the dev box's instructions and in the lead's.
2. **Endpoints an admin adds, and the Pages part on one.** The Endpoints
   card (name, URL, key, at most at once, Test), Runs on for the Pages
   part, the proxy's queue, failover, the reader's identity, the
   estimate. The DGX farm's gateway is the first.
3. **Models the org serves, and the other parts.** `local/<name>` from
   `hi serve llm --on local --org`, and a server started by hand on a
   machine (`hi serve llm --url http://127.0.0.1:<port>/v1 --org` runs
   only hi's front for it: its key, its NetBird address, its access log,
   the admin's approval). Runs on for Memory and Media.

## Verify before building

1. **Same pages as OpenRouter's.** Read 50 pages of the 620-page benchmark
   on the DGX farm and compare them with DeepInfra's at full precision:
   numbers found, tables, cut pages, thinking high and off.
2. **Speed with neighbours.** Seconds per page with 4 at a time while the
   crawler runs.
3. **Failover.** Point an endpoint at a closed port and read a 10-page
   PDF: the pages are read on OpenRouter, marked so, and Read again
   offers them.
4. **The thinking setting.** That `reasoning.effort` reaches the model
   (the test page had 185 thinking tokens with it), and what `low` and
   `none` do.

## Open questions

1. **Which parts may run on an endpoint, and when.** Pages first. Memory
   (Hindsight's own model, which stores and sums up every app's memory,
   with structured answers) is a bigger change and much more traffic;
   Media needs sound and video, which the DGX model doesn't take.
2. **Thinking on the endpoint.** Thinking high is what the benchmark
   chose, on OpenRouter. On the DGX it takes 9.4 seconds a page, against
   3.7 with it off. Keep high, or measure off on the benchmark first?
3. **Sharing the endpoint with apps' own code.** May an app's code and its
   agents use the endpoint through `$OPENROUTER_BASE_URL` too, at no cost?
   Then **At most at once** is shared with them, and a big job of one app
   slows every app's pages. Proposed: hi's parts only, at first. Today an
   app's production box reaches the endpoint's address directly (its
   egress isn't limited), and the dev box only after `hi dev allow`: an
   app given the shared key could call it without hi's limit or spend
   log. Through the proxy instead, it keeps to both.
4. **Read again after moving.** Moving Pages to the DGX makes every page
   read before "another reader". Read them all again on the DGX (free,
   slow at 4 at a time), or only new ones?
5. **Outside apps.** Do people on their devices need `hi read <file>`?
6. **Several machines.** Each machine that runs apps has its own hi
   server, Models view and queue; two machines would each send the DGX
   up to 4. Is the limit per machine, or should the org server hand out
   the endpoint's slots?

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
- **Endpoints through `hi serve llm`.** `hi serve` runs servers on the
  org's machines; an endpoint someone else runs needs only its URL, key
  and limit.
