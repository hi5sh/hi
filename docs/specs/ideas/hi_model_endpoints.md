# The page reader for agents, and model endpoints in Server → Models

Status: Draft (2026-12-12). The owner's decisions are in
[Decisions](#decisions); release 1 (the reader skill) is built in
v2.6.450, release 2 in v2.6.452 (endpoints, the Pages part on them,
failover) and v2.6.453 (the apps' and agents' calls). Open questions at
the end.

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
   Models, an admin adds the org's endpoints and picks one for the Pages
   part: the DGX farm today. Documents then stay in the org, and a page
   costs nothing. Memory and Media stay on OpenRouter: an endpoint serves
   one model at a time, mostly.
3. **Agents may use the endpoint too**, through the app's models proxy,
   and know its limits: one model, text and pictures, shared, slower when
   busy.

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
- it is a LiteLLM gateway without rate limits, balancing the model over
  two Sparks; a call beyond the Sparks' slots waits in their queue, it
  doesn't fail;
- each Spark runs best at 24-32 requests at once (memory holds about 35);
  a production crawler keeps about 24-48 in flight over both, and the farm
  asks that everything together stays under about 60; a client retries a
  5xx at most twice, with backoff, and may wait up to 30 minutes;
- under load a call writes about 30 tokens a second: a page of about 770
  tokens (thinking high) took a median 26 seconds with the crawler busy;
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
- **At most at once**: how many calls this machine's hi sends it at a
  time, for all its apps together: 8 by default. Machines don't know of
  each other: two machines send up to 16, which the farm has room for;
  more wait in the farm's queue;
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
  **At most at once**. The reader's pages go first; the apps' own calls
  (below) after. The reader still reads 8 pages of a file at a time; the
  rest wait in the queue;
- the call is recorded in the app's spend as `Via: <endpoint>`, at $0,
  with its tokens and seconds, so the Cost view counts the pages;
- the timeout is 30 minutes.

An endpoint's model can say which OpenRouter model it is: `qwen4-35b-a3b`
on the DGX is `qwen/qwen4-35b-a3b`. The reader's identity then names the
model, not where it ran (`qwen/qwen4-35b-a3b thinking:high prompt:…`), so
moving the Pages part to the DGX, or a page read on OpenRouter during an
outage, doesn't offer Read again: the same model with the same settings
writes the same page (decision 4).

#### The apps' own calls

An app's code and its agents use the endpoint through
`$OPENROUTER_BASE_URL`, as any model, with the model `dgx/qwen4-35b-a3b`:

- no key and no address in the box; the dev box needs no `hi dev allow`;
- the same queue and limit as the reader, after it;
- the same failover to the OpenRouter model the endpoint's model names,
  which costs what it costs there;
- recorded in the app's spend, `Via: dgx`, at $0.

`GET $OPENROUTER_BASE_URL/models` lists the endpoint's models first, each
with its limits: what it reads (text, pictures; not sound or video), its
context, "shared with other apps and a crawler: slower when busy", and
its fallback. A dev box skill says when to pick it: bulk reading,
extracting fields, sorting and summing up text, at no cost; anything else
on OpenRouter. The shared key `shared/local-inference` is then not needed
in any box.

### 4. Failing over to OpenRouter

When the endpoint can't take a call, the call goes to the part's
OpenRouter model:

- **Down**: a refused connection, a name that doesn't resolve, a call
  with no answer in 10 minutes, or a 5xx after 2 retries with backoff (5
  and 20 seconds).
- **Busy is not down.** The farm queues calls beyond its slots; a call
  that waits is slower, not failed. Pages waiting in hi's own queue wait
  their turn.
- **Not down**: a 4xx. A 401 is a wrong key: the call fails, and the
  admin page says so on the endpoint; it doesn't quietly go to OpenRouter.
- After a failure, the endpoint is marked down for 2 minutes: calls go
  straight to OpenRouter, then hi tries the endpoint again. The
  Endpoints card shows when it was last down. The server's ops channel
  hears once when every try has failed for 10 minutes, and when it is
  back; an outage that ends sooner shows on the card only (v2.6.454:
  moments of failure posted "down" and "back" every few minutes). Built
  for the server's channel, not each app's: the endpoint is the
  machine's, and each app's channel hearing it would be a dozen messages
  for one outage.
- A connection lost before the answer (EOF, reset) is sent again at
  once, on a new connection: uvicorn, under a LiteLLM gateway and vLLM,
  closes an idle connection after 5 seconds, and a call that goes out on
  it as it closes is lost. hi closes its idle connections after 3.
- A page read on OpenRouter during an outage is the same model's page:
  `read.json` keeps where it ran, and Read again doesn't offer it.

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

## Decisions

The owner's, on 2026-12-12:

1. **The reader skill** for agents, so they don't build their own: built
   in v2.6.450.
2. **Endpoints added by an admin come first**; `hi serve llm` doesn't
   change for them. The DGX farm is the first and primary endpoint.
3. **Failover to OpenRouter** when the endpoint is down, not waiting.
4. **Only the Pages part** moves to an endpoint: an endpoint mostly
   serves one model. Memory and Media stay on OpenRouter.
5. **Thinking high** on the endpoint, as on OpenRouter.
6. **The apps' own calls go through the proxy**, not with the shared key.
7. **No reading again.** The pages read so far are the same model's
   (Qwen4-35B-A3B, thinking high, on DeepInfra); the DGX benchmark (below)
   checks the DGX's copy reads as well.
8. **Machines don't coordinate.** Each keeps its own limit; the farm
   queues the rest; only a real failure goes to OpenRouter.
9. `hi read`, for computers outside apps, is its own idea spec:
   [hi_read.md](hi_read.md).

On 2026-12-13:

10. **The Memory part on `z-ai/glm-5.3-flash`** on OpenRouter, medium
    thinking: hi's default from v2.6.451 (open question 4).
11. **The Pages part stays on Qwen4-35B-A3B**, on the DGX farm from
    release 2. On the 620-page benchmark GLM 5.3 Flash read worse: table
    cells 0.872 against 0.897, numbers 0.976 against 0.986, 7 signs
    flipped against none, and 781 tables found where there are 674.
12. **Build release 2.**

## Releases

1. **The reader for agents** (v2.6.450). The `hi-dev-read` skill, a line in
   the dev box's instructions and in the lead's.
2. **Endpoints an admin adds; the Pages part and the apps' calls on
   them.** In two parts:
   - v2.6.452: the Endpoints card (name, URL, shared key, at most at
     once, the OpenRouter model each model is, Test) and `hi server
     endpoint` for the same on the machine, Runs on for the Pages part,
     the proxy's queue for every app on the machine with pages first,
     failover, the reader's identity by model, an empty answer read
     again, the estimate. The DGX farm is the first.
   - v2.6.453: the apps' and agents' own calls through the proxy, the
     models list with limits, the `hi-dev-models` skill. The dev box
     reaches only the endpoints' models, at `$HI_MODELS_URL` through its
     relay (it has no app key for OpenRouter's). The list doesn't give a
     model's context: a LiteLLM gateway's `/models` doesn't say it.
3. **Models the org serves.** `local/<name>` from `hi serve llm --on local
   --org`, and a server started by hand on a machine (`hi serve llm --url
   http://127.0.0.1:<port>/v1 --org` runs only hi's front for it: its key,
   its NetBird address, its access log, the admin's approval).

## Verify before building

1. ~~**Same pages as DeepInfra's.**~~ Done: see [Tested](#tested-2026-12-12).
2. **Failover.** Point an endpoint at a closed port and read a 10-page
   PDF: the pages are read on OpenRouter, and `read.json` says so.
3. **Queue order.** An app's batch of 50 calls doesn't hold back a page
   someone uploads.

## Tested (2026-12-12)

### Pages on the DGX farm

The 620-page benchmark, thinking high, the reader's prompt and settings,
scored with the same code as DeepInfra's run:

| 620 pages | Character errors | Table cells (F1) | Numbers found | Tables found (of 674) | Median a page |
|---|---|---|---|---|---|
| DeepInfra (today's reader) | 0.046 | 0.897 | 0.986 | 614 | 6.6 s |
| The DGX farm | 0.048 | 0.905 | 0.981 | 626 | 24.9 s, with the crawler on |

The same quality: page by page, the farm was better on 191, worse on 173,
the same on 256. Two things the proxy and the reader must handle:

- **Empty answers.** 3 pages of 620 came back with no text, though the
  model wrote 900-3,000 tokens; read again, each came back whole. Today
  the reader keeps an empty answer as the page. It must treat an empty
  answer with tokens as a failure: try again, then fail over. (This holds
  for OpenRouter too.)
- **Not quite repeatable.** With seed 0 and temperature 0, the same page
  read twice differs a little (batching). The reader's identity is by
  model, so this doesn't offer Read again.
- Under load a call writes about 30 tokens a second; with the crawler off,
  8 at a time, a page took about 13 seconds.

### Memory (Hindsight) on Qwen4

Two fresh Hindsight 0.10.3 boxes, set up as hi sets up a knowledge bank
(missions, the `slack` and `docs` strategies), each stored the same 24
report pages (`docs`, verbose) and 40 conversations of a Swedish
development channel (`slack`, concise), then built their observations.
One box used today's model, `google/gemini-4-hydrogen` (thinking medium,
OpenRouter); the other `qwen4-35b-a3b` on the DGX farm. Search used 43
questions with known answers; answers (reflect) 19 of them.

| | Gemini 4 Hydrogen | Qwen4, thinking off | Qwen4, thinking on |
|---|---|---|---|
| Stored and summed up | 18.5 min, 0 failures | 21 min, 0 failures | 1 item in 15 min: stopped |
| Cost | $4.56 ($2.46 of it summing up) | $0 (on OpenRouter: about $0.06) | $0 |
| Output tokens a call (median) | 2,550 (1,700 thinking) | 880 | 9,200: calls of 3-8 min, timeouts |
| Facts / observations | 271 / 223 | 358 / 223 | - |
| Numbers in document facts found on the page | 99.3% | 97.5%: the rest are its own (right) sums and changes | - |
| Page numbers kept in some fact | 95.7% | 91.7% | - |
| Search: the answer in the first 5 | 23 of 40 | 34 of 40 | - |
| Search: the answer anywhere | 38 of 40 | 38 of 40 | - |
| Answers right | 17 of 17, median 19 s | 17 of 17, median 21 s | - |
| "Not in the data" questions | both said so, cleanly | both said so; one then guessed a figure per share | - |
| Language of facts from Swedish text | Swedish | about half in English; rarely Danish | Swedish |

What it shows:

- **Qwen4 with thinking off does the memory's work as well**, for free:
  the same answers, and better search. Its facts say the thing plainly
  ("revenues of $26.0 million for Q1 2016"); Gemini's fill the top
  results with page trivia (a cover's vessel and its IMO number). On the
  English reports alone the answer was in the first 5 for 18 of 19
  against 13 of 19.
- **Thinking on is no good for the memory**: it writes ten times the
  tokens, Hindsight's calls time out, and it keeps junk (a chart's axis
  steps).
- **Weaknesses**: it changes Swedish to English in about half the facts
  (the boxes' search model, `BAAI/bge-small-en-v1.5`, knows only
  English, so this even helps search); it adds its own comments and
  sums; one page's company became "the company (unnamed)".
- **Load**: storing the 64 items kept 3.6 calls in flight for 20 minutes;
  summing up sends about 13,000 tokens a call; an answer is 3.4 calls.
- **The gateway refuses `reasoning_effort`**, which Hindsight sends: the
  proxy drops it for the endpoint, and turns thinking off with
  `chat_template_kwargs.enable_thinking: false`.

Hindsight's own leaderboards (on Hindsight 1.2.0; hi runs 0.10.3) rank
`qwen4-35b-a3b` 3rd of 17 for storing, 4th of 25 for summing up and 7th
of 25 for answering; Gemini 4 Hydrogen isn't on them.

### Memory on GLM 5.3 Flash (2026-12-13)

The same test, two more boxes: `z-ai/glm-5.3-flash` on OpenRouter, which
45 providers serve. Its thinking can't be turned off ("reasoning is
mandatory"), so one box had hi's medium and one the lowest, `minimal`.
Both thought little: about 95 thinking tokens a summing-up call either
way, so the two boxes are one model run twice.

| | Gemini 4 Hydrogen | Qwen4 off (DGX) | GLM 5.3 Flash, medium | GLM 5.3 Flash, minimal |
|---|---|---|---|---|
| Stored and summed up | 18.5 min | 21 min | 6.0 min | 5.3 min |
| Failed calls | 0 | 0 | 0 of 220 | 0 of 225 |
| Cost, storing | $4.56 | $0 | $0.15 | $0.15 |
| Cost, test with answers | $5.92 | $0 | $0.23 | $0.23 |
| Facts / observations | 271 / 223 | 358 / 223 | 326 / 235 | 332 / 240 |
| Numbers found on the page | 99.3% | 97.5% | 98.7% | 98.5% |
| Page numbers kept | 95.7% | 91.7% | 94.6% | 95.6% |
| Search: first 5, English reports | 13 of 19 | 18 of 19 | 17 of 19 | 18 of 19 |
| Search: first 5, Swedish report | 3 of 7 | 6 of 7 | 6 of 7 | 1 of 7 |
| Search: first 5, Slack | 7 of 14 | 10 of 14 | 9 of 14 | 9 of 14 |
| Search: anywhere | 38 of 40 | 38 of 40 | 36 of 40 | 39 of 40 |
| Answers right | 17 of 17, 19 s | 17 of 17, 21 s | 17 of 17, 11 s | 17 of 17, 11.5 s |
| "Not in the data" questions | clean | one guess | clean | clean |
| Slack facts kept in Swedish | 67 of 78 | 49 of 100 | 68 of 92 | 67 of 91 |

What it shows:

- **GLM 5.3 Flash does the work as well as both**, at a 25th of
  Gemini's cost, three times as fast, and with no load on the DGX.
- **It keeps the source's language** almost as Gemini does, and it
  didn't guess on the "not in the data" questions.
- **The Swedish report's 6 against 1 is the search model, not GLM.** In
  the minimal box the facts that held the answers were in Swedish; the
  English questions ranked them 6th to 39th. In the medium box the same
  facts were in English, at 1st or 2nd. Which language a fact takes
  varies from run to run. Every model's search on Swedish text depends
  on open question 5.
- **Summing up stayed small**: 67 calls, median 3.8 s, about 11,000
  tokens in. The leaderboard has GLM alone last for summing up (13.8
  calls a case); that didn't show here, on 0.10.3.
- **OpenRouter spread the calls** over CoreWeave, Wafer, Particle AI,
  Fireworks, Cohere and others, at fp4 to fp8. Quality held across
  them; no call failed.

The leaderboards rank `glm-5.3-flash` 4th of 17 for storing, 1st of 25
for answering, last of 25 for summing up alone and 2nd with Hindsight's
decision model, `hs-decide-1-flash`. For all operations it is 16th
alone and 1st with the decision model.

## Search for Swedish, tested

On 2026-12-13, on two apps' real memories (about 4,000 facts each, in
Swedish and English) and a public set; questions in both languages.

**The search model**, share of questions with the fact in the top 5 by
the model alone (the other app, the public set):

| Model | Size | One app | Other app | Public |
|---|---|---|---|---|
| `bge-small-en-v1.5` (before) | 33M | 0.59 | 0.51 | 0.63 |
| **`hs-embed-1` (chosen)** | 112M | 0.94 | 0.84 | 0.83 |
| `granite-embedding-278m-multilingual` | 278M | 0.93 | 0.85 | 0.85 |
| `bge-m3` | 568M | 0.96 | 0.88 | 0.89 |
| `snowflake-arctic-embed-l-v2.0` | 568M | 0.95 | 0.90 | 0.91 |
| `embeddinggemma-2` | 308M | 0.93 | 0.84 | 0.91 |
| `Qwen3-Embedding-0.6B` | 600M | 0.90 | 0.81 | 0.86 |
| `multilingual-e5` small, base, large | 118–560M | 0.77–0.84 | 0.67–0.75 | 0.83–0.88 |

The larger models gain 1–6 points at five times the size and time, and
a change of search model embeds every fact again. With the questions'
and facts' languages crossed, the old model found 14–41%, `hs-embed-1`
76–95%.

**The reranker**, the whole recall on Hindsight 1.3.2, 120 questions
per app:

| Reranker reads | Top 5 | Top 10 | Median time |
|---|---|---|---|
| Nothing (no reranker) | 0.26–0.29 | 0.36–0.48 | 0.2 s |
| 100 candidates of 256 tokens (chosen) | 0.67–0.73 | 0.79–0.80 | 7.4 s |
| 100–150 candidates of 512–1,024 tokens | 0.66–0.73 | 0.78–0.83 | 11–15 s |
| Everything (Hindsight's default) | 0.63–0.70 | 0.74–0.76 | 50–59 s |

Times are with two tests sharing the machine; alone, a recall in the
large memories takes 4–5 s. Reading everything finds less: hundreds of
weak candidates, some of which outrank the right one.

## Open questions

1. ~~**Files never read.**~~ Done on 2026-12-13, once, on the DGX at no
   cost, in about four hours: the Slack files that came in before the
   reader, on one machine. 402 pictures (screenshots, mostly), 51 PDFs,
   33 HTML files, 5 slide decks, 3 sheets, 1 Word file and 1 text file.
   The old Media part had written the pictures out as text (the
   `<picture>.txt` files beside them); that text stays.
2. ~~**The Media part's pictures.**~~ Settled: pictures in Slack messages
   are read by the page reader, so they go to the Pages part on the DGX,
   with OpenRouter as failover (v2.6.444, v2.6.452). Nothing to build.
3. **The limit by default.** 8 a machine, with the farm's numbers today.
   If the crawler goes to 48, two machines at 8 bring the farm to 64,
   its top. Lower to 6?
4. ~~**The Memory part's model.**~~ Decided (decision 10): GLM 5.3 Flash
   on OpenRouter, v2.6.451.
5. ~~**Search for Swedish.**~~ Decided: `hindsight-ai/hs-embed-1` from
   v2.6.457, with `hs-rerank-1` capped at 100 candidates of 256 tokens
   (v2.6.458). See "Search for Swedish, tested".
6. ~~**Hindsight 1.2.0.**~~ Done: hi runs Hindsight 1.3.2 from v2.6.457
   and updates it as it updates the agents (`hi agent update hindsight`).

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
- **Apps calling the endpoint with the shared key.** No shared limit,
  no failover, no record, and the address in every app.
- **Reading every page again on the DGX.** The same model already read
  them; it would take hours of the farm's time for the same text.
- **Endpoints through `hi serve llm`.** `hi serve` runs servers on the
  org's machines; an endpoint someone else runs needs only its URL, key
  and limit.
