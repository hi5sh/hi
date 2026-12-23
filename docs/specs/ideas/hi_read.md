# `hi read` specification

Status: Idea (2026-12-12), for study and discussion. Nothing is built.

Dependencies: [hi_knowledge.md](../approved/hi_knowledge.md) (the page
reader: its prompt, its settings, `read.json`, Office and CAD in Go),
[hi_model_endpoints.md](../approved/hi_model_endpoints.md) (endpoints, failover, the
`hi-dev-read` skill), [hi_server_ai.md](../approved/hi_server_ai.md) (a
connected device's model calls through the org server), `hi connect`
(device keys), `hi q` (how a command picks its model).

## Goal

One command that writes out what a document says, page by page, on any
computer with hi: a person's laptop, a CI runner, a Claude Code session
outside an app, a box.

```text
$ hi read supplier-quote.pdf
hi: 4 pages, read on dgx (the org's endpoint), 31 s, no cost
<!-- page 1 -->
# Quotation Q-2291
| Item | Qty | Unit price |
...
```

Today hi's reader works only inside an app: the app's agents
(`hi dev knowledge read`), its code (`POST $HI_KNOWLEDGE_URL/read`) and its
lead (`hi app knowledge read`). It needs the app's memory box to draw PDF
pages and the app's models proxy to reach the page model. Outside an app
there is nothing, so a person or an agent reaches for whatever is at
hand: a PDF-to-text tool that loses tables and scans, tesseract, or a
chat window, where a confidential document goes to any model.

What `hi read` gives:

- **The same text as the knowledge.** The same prompt, model and settings
  as the org's Pages part, so a page reads the same everywhere and a
  result can be compared.
- **The org's own model first.** On a connected device, pages are read on
  the org's endpoint (the DGX farm) through the org server, at no cost;
  the document doesn't leave the org unless the endpoint is down and
  failover is allowed.
- **Nothing to install.** No OCR library, no Python, no key on the laptop.
- **Agents stop building readers.** The main hi skill says: to read a
  PDF, a scan or a picture, run `hi read`.

## Who uses it

- **A person**: a supplier's scanned quote, a datasheet, a photo of a
  label or a whiteboard, a drawing; to search it, paste it, or check it.
- **An agent outside an app**, like Claude Code on a laptop: it reads a
  PDF the person points at, instead of installing pdfplumber.
- **A script or CI job**: turn a folder of PDFs into Markdown before
  indexing them elsewhere.
- **An agent in a box**: the same command as everywhere; in an app box
  it is `hi dev knowledge read` under another name.

## Commands

```text
hi read <file>... [--pages 3-7] [--out DIR] [--json] [--text-layer]
                  [--estimate] [--yes] [--local-only] [--again]
hi read -                     the file on stdin (--name sets its name and kind)
```

- `<file>`: a PDF, a picture (PNG, JPEG, WebP, GIF, TIFF, HEIC), an
  Office file (docx, xlsx, pptx), CAD (STEP, DXF), HTML, or text. Several
  files are read one after another; a folder is not walked (release 3).
- `--pages 3-7`: only these pages of a PDF (`3`, `3-7`, `1,4,9-`).
- `--out DIR`: one file a page, `DIR/<name>/0001.md`..., and `read.json`,
  as the knowledge keeps them. Without it, the pages go to stdout.
- `--json`: the reader's answer, as `POST /read` gives it:
  `{name, kind, pages, cost, reader, read:[{n, how, text, layer, error}]}`.
- `--text-layer`: a PDF's own text only, without the page model: instant,
  free, and empty for a scan.
- `--estimate`: the pages, the cost and the time, without reading.
- `--yes`: no question before a large read (below).
- `--local-only`: read only on the org's endpoint; when it is down, fail
  instead of going to OpenRouter. For documents that must not leave the
  org.
- `--again`: read pages again that are in the cache.

### Output

stdout has the text only: each page is Markdown, after a
`<!-- page N -->` line, so a script can split it and a person can read
it. stderr has one line before (`hi: 4 pages, reading on dgx...`) and one
after (the seconds, the cost, pages that failed). A page the model can't
read gives its PDF text layer, marked `(text layer)`, as in the knowledge.

Exit statuses: 0 all pages read; 1 an error before reading (no file, no
route to a model); 3 some pages failed (their text layer is given); 4 the
person said no to a large read.

### Large reads

Before reading more than 50 pages, or more than $0.50 on OpenRouter, an
interactive `hi read` asks:

```text
hi: 340 pages, about 9 minutes on dgx, no cost. Read them? [y/N]
```

Without a terminal it reads without asking up to those limits, and
otherwise needs `--yes`.

## Where pages are read

`hi read` picks a route the way `hi q` does, first match wins:

1. **In an app box**: `$HI_KNOWLEDGE_URL/read`, the app's reader, on the
   app's Pages part, counted in the app's spend.
2. **A connected device** (`hi connect`): the org server's model
   pass-through (`hi server ai`), on the org server's Pages setting: its
   endpoint (the DGX farm) with failover to OpenRouter, or OpenRouter.
   The server records the pages under the user or agent, as `hi q`'s
   calls are recorded.
3. **`OPENROUTER_API_KEY`** in the environment: OpenRouter directly, with
   the reader's model and provider pinned. Costs the key's owner.
4. Otherwise it fails: "hi read needs a model: connect this device to
   your org (hi connect), or set OPENROUTER_API_KEY".

The first stderr line names the route: `on dgx (the org's endpoint)`,
`on OpenRouter (the org's key)`, `on OpenRouter (your key)`.

The org server gains a small route for this, `POST /hi/read/page`: one
page picture in, the page's text out, with the server's reader settings.
The device never learns the endpoint's address or key, and the server's
queue keeps to the endpoint's **At most at once**.

## Drawing PDF pages outside an app

The reader draws a PDF page as a 150 DPI PNG with pdfium, in the app's
memory box. A laptop has no box, and hi is built without cgo for Linux
and macOS, so hi can't link pdfium. Three ways:

| Way | For | Against |
|---|---|---|
| **A. pdfium as WebAssembly inside hi** (go-pdfium's WebAssembly mode on wazero, pure Go) | The same drawing as the knowledge; works offline; nothing to install; every platform hi builds for | hi grows by about 5-10 MB; slower than native pdfium; a new dependency to keep up to date |
| **B. A tool already on the machine** (`pdftoppm`, `mutool`) | No change to hi's size | Not on most laptops; pages drawn a little differently from the knowledge's |
| **C. The org server draws them** (the PDF goes to the server, which draws it in a box) | hi stays small | Only for connected devices; the whole PDF goes to the server; the server needs a box engine |

Proposed: **A**, after a measurement (below): hi's size, and seconds a
page against the box. B when A isn't built for the platform.

Pictures are sent as they are; one larger than the model takes is made
smaller in Go first. Office and CAD files are read in Go already
(`knowledge_office.go`): their text and tables without the model, their
pictures through it. HTML and text are cut into parts of about 3,000
characters, as in the knowledge, without the model.

## The cache

Pages read are kept in `~/.cache/hi/read/<sha256 of the file>/`, as the
knowledge keeps them beside a file: `0001.md`, `0001.txt` (the text
layer), `read.json` with the reader of each page. Reading the same file
again is instant and free; a page read by an older reader is read again
only with `--again`. `hi read --clear-cache` empties it. The cache holds
document text: it is the user's, mode 0700, never sent anywhere.

## Agents

- The main hi skill (outside apps) gains a line: to read a PDF, a scan, a
  photo or an Office file, run `hi read <file>`; don't install OCR or
  PDF libraries.
- In an app box, `hi read` is `hi dev knowledge read`; the `hi-dev-read`
  skill names both.
- An agent passes `--json` for the pages as data, and `--estimate` before
  a large file.

## Security and privacy

- The document goes only where the route says: the app's reader, the org
  server and its endpoint, or OpenRouter. With failover, a document can
  reach OpenRouter when the endpoint is down; stderr then says so, and
  `--local-only` stops it.
- A device needs no key: the org server holds the endpoint's and
  OpenRouter's. Removing the user or the device ends its access.
- The org server records who read how many pages, on which route, at what
  cost; never the text.
- The cache is local and private to the user.

## Releases

1. **`hi read` on a connected device and with `OPENROUTER_API_KEY`.** PDFs
   drawn with pdfium in WebAssembly, pictures, Office and CAD, text and
   HTML; stdout, `--out`, `--json`, `--pages`, `--estimate`, the cache;
   the org server's `POST /hi/read/page` on its Pages setting.
2. **Everywhere the same.** `hi read` in app boxes through
   `$HI_KNOWLEDGE_URL/read`; the main hi skill's line; `--local-only`.
3. **More at once.** Folders (`hi read docs/ --out md/`), URLs
   (`hi read https://.../x.pdf`), and `--keep <app> [--collection C]` to
   add the file to an app's knowledge as an upload.

## Verify before building

1. **pdfium in WebAssembly.** hi's size with it, and seconds to draw a
   page against the memory box's pypdfium2, on 50 benchmark pages; that
   the PNGs read the same (same text from the model).
2. **The server route's load.** A device reading 300 pages through the
   org server: the server's memory and its queue to the endpoint.
3. **macOS.** The WebAssembly drawing and the cache on a Mac.

## Risks

- **A second door to the endpoint.** Many people reading large PDFs from
  laptops share the endpoint with the apps and the crawler. The org
  server's queue and **At most at once** bound it; the Endpoints card
  shows the use by route.
- **A bigger hi.** The WebAssembly pdfium adds megabytes for everyone,
  also those who never read a PDF.
- **Surprise cost.** A device that is not connected reads on the
  person's own OpenRouter key; the estimate and the question before a
  large read are the guard.

## Open questions

1. **Who may use the org's endpoint from a device**: every connected user
   and agent, or only those an admin allows?
2. **Pages read on a device and the org's spend**: count them under the
   user (as `hi q`), and show them in the Cost view?
3. **Drawing**: pdfium in WebAssembly in every hi, or a separate download
   the first time `hi read` meets a PDF?
4. **Should `--local-only` be the default** for devices, so a document
   never reaches OpenRouter unless the person asks?
5. **`--keep`**: may a person add a file to an app's knowledge from a
   laptop, and with which right (the app's users, or its owners)?
6. **Other outputs**: plain text without Markdown, or one JSON line a
   page, for pipelines?

## Considered and rejected

- **A web page to drop a file on.** The knowledge's upload page does that
  for an app; `hi read` is for the command line and agents.
- **Sending the PDF itself to the model.** Models read PDFs differently
  and drop scanned pages; the reader's page pictures and prompt are what
  the benchmark checked.
- **The endpoint's key on devices.** Every laptop would hold it, and its
  calls would bypass the queue and the record. The org server holds it.
