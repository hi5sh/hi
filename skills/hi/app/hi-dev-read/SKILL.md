---
name: hi-dev-read
description: Read any document into Markdown with hi's page reader - OCR of PDFs and scans, photos of labels or whiteboards, screenshots, technical drawings, forms, invoices, tables in a PDF, slide decks, Word, Excel and CAD files - from the dev box (hi dev knowledge read) or from the app's code (POST $HI_KNOWLEDGE_URL/read). Use whenever the user or the app needs the text, numbers or tables in a file, needs a file transcribed, extracted, parsed or OCR'd, or the code would otherwise read PDFs or pictures itself - and before installing an OCR or PDF library (tesseract, pdfplumber, PyMuPDF, PaddleOCR, docTR, unstructured) or calling a vision model to read pages.
---

# Reading documents with hi's reader

hi has one page reader, the same the app's knowledge uses. It turns a
file into Markdown pages:

- **PDF**: each page drawn and written out by the page model, a vision
  model, with the PDF's own text layer beside it. Scans, handwriting,
  stamps, tables, charts and drawings are read, not only text.
- **Pictures** (PNG, JPEG, GIF, WebP): through the page model.
- **Word, PowerPoint, Excel**: read by hi itself (headings, lists, tables,
  slides with notes and chart data, sheets as tables), and each picture
  in them through the page model.
- **CAD**: a STEP or IGES file's header, parts and assemblies; other CAD
  by name. To show, measure or change the model itself, use `hi-dev-3d`.
- **HTML and text**: as they are, in parts.

Where the pages are read (on OpenRouter, or on a model the org serves
itself) is set by the server's admins in Server → Models. Don't choose a
model or an endpoint for reading in the app.

## Don't build a reader

Don't install tesseract, pdfplumber, PyMuPDF, pdf2image, PaddleOCR,
docTR, unstructured or a similar library to read documents, and don't
send page images to a model yourself (`$OPENROUTER_BASE_URL` included):

- they miss tables, drawings, scans and handwriting the page model reads;
- they may send the document where the org's admins didn't choose;
- they add one more thing to the app to keep up to date.

A library that only *writes* PDFs or spreadsheets (a report the app makes)
is fine.

## From the dev box

```bash
hi dev knowledge read invoice.pdf                 # every page, as Markdown, and the cost
hi dev knowledge read drawing.pdf --pages 2-3     # some pages
hi dev knowledge read label.jpg --json            # {"pages", "read": [{"n", "how", "text", "layer"}], "cost", "reader"}
hi dev knowledge file F0123ABCD ./spec.pdf        # first fetch a file shared in a recorded Slack channel
```

Nothing is stored. Use it to see what a document holds before writing
code for it, or to answer the user about a file they gave you.

## From the app's code

`POST $HI_KNOWLEDGE_URL/read`, JSON, the file in base64, at most 30 MB:

```json
{"name": "invoice.pdf", "data": "<base64>", "first": 1, "last": 3}
```

`first` and `last` are optional (all pages without them). The answer:

```json
{"name": "invoice.pdf", "kind": "pdf", "pages": 3, "cost": 0.0017, "reader": "…",
 "read": [{"n": 1, "how": "read", "text": "# Invoice 4711\n\n| Item | Qty | … |", "layer": "…"}]}
```

- `text` is the page in Markdown: use it. `layer` is a PDF page's own
  text layer, for checking a number.
- `how`: `read` (the page model), `cut` (cut at the token limit: very
  long), `layer` (the model failed: only the text layer, with `error`),
  `text` (as it is).

```js
const data = fs.readFileSync(path).toString("base64");
const res = await fetch(`${process.env.HI_KNOWLEDGE_URL}/read`, {
  method: "POST", headers: { "Content-Type": "application/json" },
  body: JSON.stringify({ name: "invoice.pdf", data }),
});
const { read } = await res.json();          // {"error": "hi: ..."} with a 4xx when refused
const markdown = read.map((p) => p.text).join("\n\n");
```

```python
data = base64.b64encode(open(path, "rb").read()).decode()
r = requests.post(f"{os.environ['HI_KNOWLEDGE_URL']}/read",
                  json={"name": "invoice.pdf", "data": data}, timeout=900)
pages = r.json()["read"]
```

To pull fields out of the pages (an invoice's total, a form's answers),
give the Markdown to the app's model (`$OPENROUTER_BASE_URL`) with a JSON
schema: reading and extracting are two steps.

## Read once, or keep?

- **Read once** with `/read`: a file the app handles and lets go (a form
  to fill in, an invoice to check, a photo to tag). The app keeps what it
  makes from it.
- **Keep** with `POST /documents` (the hi-dev-knowledge skill): a document
  people search or ask about later. It is read once, kept with its pages,
  and found by search, recall and ask with its file and page. Don't read
  it with `/read` and store the Markdown in the app's own database.

## Time and cost

- A page takes a few seconds to half a minute. A large PDF takes
  minutes: call `/read` from the app's background work (reported as a job
  in `$HI_JOBS_DIR`, as this box's instructions say), with a long timeout,
  not inside a web request.
- A page through the page model costs about $0.001 on OpenRouter, and
  nothing on a model the org serves. It goes in the app's spend, as
  `knowledge-pages`. Text, Office and CAD files without pictures cost
  nothing.
- For a page of a large file, send `first` and `last`.

## Errors

`{"error": "hi: ..."}` with a 4xx or 5xx: a kind the reader doesn't read
yet (sound and video), a file over 30 MB, or the app's memory isn't
running (the reader draws PDFs in it). Show the words; don't retry in a
loop.
