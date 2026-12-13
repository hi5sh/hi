package cli

// The knowledge's reader (hi_knowledge.md, release 2): every file into
// pages. A PDF page and a picture go through the page model (OCR every
// page, decision 4), with the PDF's text layer kept beside it; HTML and
// text are cut into parts of about 3,000 characters, and the pictures
// inside an HTML file go through the page model. The pages are kept
// beside the file, in <file>.pages/: 0001.md (what the memory gets),
// 0001.txt (a PDF page's text layer), and read.json, which keeps, for
// each page, the reader that wrote it. A Slack file is read once on the
// server: every app that records its channel stores the same pages.

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
)

const (
	knowledgeReadName = "read.json"
	// knowledgeAtOnce is how many pages of a file are read at a time.
	knowledgeAtOnce = 8
	// knowledgePartChars is the size of a text or HTML part.
	knowledgePartChars = 3000
	// knowledgeMaxTokens bounds a page's answer: a page that repeats
	// itself is cut there.
	knowledgeMaxTokens = 16384
	knowledgeDPI       = 150
	// knowledgeMaxPicture is the largest picture the page model is sent.
	knowledgeMaxPicture = 20 << 20
	// knowledgeMaxPDF is the largest PDF drawn.
	knowledgeMaxPDF = 200 << 20
	// The readers of the kinds hi reads itself; a new way of cutting
	// text goes up a number, and reads those files again.
	knowledgeTextReader = "text-1"
	knowledgeHTMLReader = "html-1"
	// knowledgeSlot is the reader's spend, in the app's spend log.
	knowledgeSlot = "knowledge-pages"
	// A page's tokens, for the estimate: measured on 620 report pages
	// with qwen4, thinking high ($0.00055 a page).
	knowledgePageIn  = 1800
	knowledgePageOut = 900
)

// How a page was read.
const (
	knowledgeHowRead  = "read"  // by the page model
	knowledgeHowCut   = "cut"   // by the page model, cut at the token limit twice
	knowledgeHowLayer = "layer" // not read: the model failed twice, so the text layer
	knowledgeHowText  = "text"  // as it is: text, or HTML without pictures
	knowledgeHowTodo  = "todo"  // counted, not read yet
)

// knowledgePagePrompt is the "literal" prompt of the benchmark
// (qwen-ocr-v2-literal), with one addition: a short list of what a
// drawing, a photo of a part, or a plot shows.
const knowledgePagePrompt = `Convert the complete document page to Markdown in natural reading order.

Transcribe only visible printed content. Preserve headings, paragraphs, lists, captions, footnotes,
labels, values, units, punctuation, and negative signs exactly. Do not paraphrase, summarize,
translate, infer, explain, or repeat content.

Read multi-column pages one complete column at a time. Ignore photographs, decorative artwork,
logos, and graphical shapes except for readable text that is part of the document content; but see the last rule.

Render genuine data grids as GitHub-Flavored Markdown tables. Keep labels and values in their
original rows and columns. For merged cells, place the text in the top-left corresponding cell and
leave the expanded cells blank. Do not turn tables of contents, calendars, signatures, or aligned
key-value lists into tables unless the source is a genuine data grid.

For charts, transcribe the title, axis titles, printed tick labels, legend labels, periods, units,
and explicitly printed data labels. If every plotted value is explicitly printed, represent those
values as a Markdown table. Never estimate unlabeled points or bars, infer ranges, describe trends,
or add chart commentary.

If the page shows a technical drawing, diagram, render, photograph of a product or part, or a plot,
add after the transcription a section headed "### What the picture shows" with up to eight short
lines: the parts and shapes shown and how they are arranged, materials and finishes named, every
printed dimension with its unit and what it measures, and what each axis or curve of a plot is.
Only state what is visible or printed; never guess a value.

Return Markdown only, without HTML, bounding boxes, or preambles.`

// knowledgePromptVersion is the prompt's hash: a new prompt is a new
// reader.
var knowledgePromptVersion = func() string {
	sum := sha256.Sum256([]byte(knowledgePagePrompt))
	return hex.EncodeToString(sum[:4])
}()

// knowledgeReader is the page model as the server set it, and the prompt.
// On is the endpoint's model the Pages part runs on (dgx/qwen4-35b-a3b),
// and Is the OpenRouter model it is; Model and Provider are then its
// fallback on OpenRouter.
type knowledgeReader struct {
	Model, Provider, Thinking string
	On, Is                    string
}

func knowledgeReaderNow() knowledgeReader {
	models := loadServerModels()
	choice := models.Pages
	reader := knowledgeReader{Model: choice.Model, Provider: choice.Provider, Thinking: choice.Thinking}
	if _, m, ok := serverEndpointModelRef(models, choice.On); ok {
		reader.On, reader.Is = choice.On, m.Is
	}
	return reader
}

// ID names the reader in read.json: a page whose reader isn't today's is
// read again when an owner says so. It names the model, not where it ran
// (decision 4 of hi_model_endpoints.md): an endpoint's model is the
// OpenRouter model it is, and the provider isn't part of it, so a page
// read on the endpoint, or on OpenRouter while it was down, is the same
// reader's.
func (r knowledgeReader) ID() string {
	model := r.Model
	if r.On != "" {
		model = firstNonEmpty(r.Is, r.On)
	}
	return model + " thinking:" + firstNonEmpty(r.Thinking, "default") + " prompt:" + knowledgePromptVersion
}

// fallback is the reader on OpenRouter alone.
func (r knowledgeReader) fallback() knowledgeReader {
	return knowledgeReader{Model: r.Model, Provider: r.Provider, Thinking: r.Thinking}
}

// knowledgeSameReader says whether two readers' IDs are the same reader.
// Before 2.6.452 an ID named the provider (qwen/qwen4-35b-a3b@deepinfra):
// such a page is the same model's.
func knowledgeSameReader(a, b string) bool {
	plain := func(id string) string {
		model, rest, _ := strings.Cut(id, " ")
		model, _, _ = strings.Cut(model, "@")
		return model + " " + rest
	}
	return a == b || plain(a) == plain(b)
}

// knowledgeRead is read.json: what the reader made of a file.
type knowledgeRead struct {
	Kind   string          `json:"kind"` // pdf, picture, html, text
	Name   string          `json:"name"`
	Size   int64           `json:"size"`
	SHA256 string          `json:"sha256"`
	Pages  []knowledgePage `json:"pages"`
	// Cost is what reading it cost, every time it was read, in USD.
	Cost float64   `json:"cost"`
	Read time.Time `json:"read,omitzero"`
	// Pictures are the HTML file's pictures as the page model wrote
	// them out, by the picture's sha256: read once for each reader.
	Pictures map[string]knowledgePicture `json:"pictures,omitempty"`
	// Unread, when counted, are an HTML or Office file's pictures the
	// page model would read; Counted its pages' characters without them,
	// when it has some.
	Unread  int   `json:"-"`
	Counted []int `json:"-"`
}

// knowledgeCountedPages are a file's pages as counted: its pages, or,
// for a file whose pictures aren't read yet, its parts without them.
func knowledgeCountedPages(read knowledgeRead) []knowledgePage {
	if len(read.Pages) > 0 || len(read.Counted) == 0 {
		return read.Pages
	}
	var pages []knowledgePage
	for i, chars := range read.Counted {
		pages = append(pages, knowledgePage{N: i + 1, How: knowledgeHowTodo, Chars: chars, Layer: chars})
	}
	return pages
}

// knowledgePage is one page as read.
type knowledgePage struct {
	N      int     `json:"n"`
	How    string  `json:"how"`
	Reader string  `json:"reader,omitempty"`
	Chars  int     `json:"chars"`
	Layer  int     `json:"layer,omitempty"` // the text layer's characters
	Cost   float64 `json:"cost,omitempty"`
	Tokens int     `json:"tokens,omitempty"`
	Error  string  `json:"error,omitempty"`
	// Via is where the page model ran: an endpoint's name, or openrouter.
	Via string `json:"via,omitempty"`
	// Pictures is how many pictures of an HTML part the page model read.
	Pictures int `json:"pictures,omitempty"`
}

type knowledgePicture struct {
	Reader string `json:"reader"`
	Text   string `json:"text"`
}

// knowledgeReadOptions say what to read.
type knowledgeReadOptions struct {
	// Again reads the pages an older reader read, and the pages it
	// couldn't read.
	Again bool
	// Count only counts the pages (and keeps a PDF's text layer): free.
	Count bool
	// First and Last read only these pages (hi dev knowledge read
	// --pages); 0 is all.
	First, Last int
	// Dir keeps the pages somewhere else than beside the file.
	Dir string
}

// knowledgePagesDir is where a file's pages are kept.
func knowledgePagesDir(path string) string { return path + ".pages" }

// knowledgePageFile is a page's file: 0001.md, or 0001.txt for the text
// layer.
func knowledgePageFile(dir string, n int, ext string) string {
	return filepath.Join(dir, fmt.Sprintf("%04d%s", n, ext))
}

// knowledgeImages are the pictures the page model reads.
var knowledgeImages = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}

// knowledgeKind is how the reader reads a file: pdf, picture, html, text,
// or "" when it doesn't (Office files, sound and video, CAD: for now the
// memory's own ways). A file without an extension is told by its first
// bytes.
func knowledgeKind(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch {
	case ext == ".pdf":
		return "pdf"
	case knowledgeImages[ext] != "":
		return "picture"
	case ext == ".html" || ext == ".htm":
		return "html"
	case appSlackMemoryData[ext] || appSlackMemoryText[ext]:
		return "text"
	case knowledgeOfficeKinds[ext] != "":
		return knowledgeOfficeKinds[ext]
	case knowledgeCADKinds[ext] != "":
		return "cad"
	case ext != "":
		return ""
	}
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(file, head)
	sniffed := http.DetectContentType(head[:n])
	switch {
	case strings.HasPrefix(sniffed, "application/pdf"):
		return "pdf"
	case strings.HasPrefix(sniffed, "image/png"), strings.HasPrefix(sniffed, "image/jpeg"), strings.HasPrefix(sniffed, "image/gif"), strings.HasPrefix(sniffed, "image/webp"):
		return "picture"
	case strings.HasPrefix(sniffed, "text/html"):
		return "html"
	case strings.HasPrefix(sniffed, "text/plain"):
		return "text"
	}
	return ""
}

// knowledgeMime is a picture's type: by its extension, else its first
// bytes.
func knowledgeMime(path, name string, data []byte) string {
	for _, each := range []string{path, name} {
		if mime := knowledgeImages[strings.ToLower(filepath.Ext(each))]; mime != "" {
			return mime
		}
	}
	return http.DetectContentType(data[:min(len(data), 512)])
}

// knowledgeWantReader is the reader today's hi reads a page with.
func knowledgeWantReader(kind string, page knowledgePage, now knowledgeReader) string {
	own := knowledgeOwnReaders[kind]
	switch {
	case own == "":
	case kind == "text" || kind == "sheet" || kind == "cad":
		return own
	case page.Pictures == 0:
		return own
	}
	return now.ID()
}

// knowledgeOlder says how many of a file's pages today's reader would
// read again: never read, by an older reader, or not read at all.
func knowledgeOlder(read knowledgeRead, now knowledgeReader) int {
	n := 0
	for _, page := range read.Pages {
		if !knowledgeSameReader(page.Reader, knowledgeWantReader(read.Kind, page, now)) || page.How == knowledgeHowLayer || page.How == knowledgeHowTodo {
			n++
		}
	}
	return n
}

// knowledgeLoadRead is a file's read.json, when its pages are of this
// file as it is now.
func knowledgeLoadRead(dir, sum string) (knowledgeRead, bool) {
	var read knowledgeRead
	if !readJSONFile(filepath.Join(dir, knowledgeReadName), &read) || read.SHA256 != sum {
		return knowledgeRead{}, false
	}
	return read, true
}

// knowledgeFileSum is a file's sha256, in hex.
func knowledgeFileSum(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	return knowledgeFileSumReader(file)
}

func knowledgeFileSumReader(r io.Reader) (string, error) {
	hash := sha256.New()
	if _, err := io.Copy(hash, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// knowledgePageText is a page's text as the memory gets it: what the
// model wrote, else its text layer.
func knowledgePageText(dir string, n int) string {
	if data, err := os.ReadFile(knowledgePageFile(dir, n, ".md")); err == nil && strings.TrimSpace(string(data)) != "" {
		return string(data)
	}
	data, _ := os.ReadFile(knowledgePageFile(dir, n, ".txt"))
	return string(data)
}

// knowledgePagesHash is the hash of all of a file's pages as the memory
// gets them: a page that changed is a document to store again.
func knowledgePagesHash(dir string, read knowledgeRead) string {
	hash := sha256.New()
	for _, page := range read.Pages {
		fmt.Fprintf(hash, "%d\x00%s\x00", page.N, knowledgePageText(dir, page.N))
	}
	return hex.EncodeToString(hash.Sum(nil))[:16]
}

// knowledgeReadPages reads a file into pages, or counts them (opts.Count).
// Pages today's reader read already are kept; a lock on the file keeps
// two apps from reading it at once.
func knowledgeReadPages(team, path, name string, opts knowledgeReadOptions) (knowledgeRead, error) {
	info, err := os.Stat(path)
	if err != nil {
		return knowledgeRead{}, err
	}
	kind := knowledgeKind(path)
	if kind == "" {
		kind = knowledgeKind(name)
	}
	if kind == "" {
		return knowledgeRead{}, knowledgeSkipError{"the reader doesn't read this kind of file yet"}
	}
	dir := firstNonEmpty(opts.Dir, knowledgePagesDir(path))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return knowledgeRead{}, err
	}
	unlock, err := lockFile(dir + ".lock")
	if err != nil {
		return knowledgeRead{}, err
	}
	defer unlock()
	sum, err := knowledgeFileSum(path)
	if err != nil {
		return knowledgeRead{}, err
	}
	read, ok := knowledgeLoadRead(dir, sum)
	if !ok {
		// A new file, or a changed one: its old pages go.
		if old, err := filepath.Glob(filepath.Join(dir, "[0-9][0-9][0-9][0-9].*")); err == nil {
			for _, each := range old {
				os.Remove(each)
			}
		}
		read = knowledgeRead{Kind: kind, Name: name, Size: info.Size(), SHA256: sum}
	}
	read.Kind, read.Name, read.Size = kind, name, info.Size()
	now := knowledgeReaderNow()
	switch kind {
	case "text", "html", "slides", "word", "sheet", "cad":
		err = knowledgeReadText(team, path, dir, &read, now, opts)
	case "picture":
		if len(read.Pages) == 0 {
			read.Pages = []knowledgePage{{N: 1, How: knowledgeHowTodo}}
		}
		if !opts.Count {
			err = knowledgeReadModelPages(team, dir, &read, now, opts, func(first, last int) ([][]byte, string, error) {
				if info.Size() > knowledgeMaxPicture {
					return nil, "", knowledgeSkipError{"the picture is larger than 20 MB"}
				}
				data, err := os.ReadFile(path)
				return [][]byte{data}, knowledgeMime(path, name, data), err
			})
		}
	case "pdf":
		err = knowledgeReadPDF(team, path, dir, &read, now, opts)
	}
	if read.Read.IsZero() || !opts.Count {
		read.Read = time.Now().UTC()
	}
	if saveErr := writeJSONFile(filepath.Join(dir, knowledgeReadName), read, 0o600); saveErr != nil && err == nil {
		err = saveErr
	}
	return read, err
}

// knowledgeReadPDF counts a PDF's pages, keeps their text layer, and
// reads them with the page model.
func knowledgeReadPDF(team, path, dir string, read *knowledgeRead, now knowledgeReader, opts knowledgeReadOptions) error {
	if read.Size > knowledgeMaxPDF {
		return knowledgeSkipError{"the PDF is larger than 200 MB"}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(read.Pages) == 0 {
		answer, err := knowledgePDFCall(team, data, "count")
		if err != nil {
			return err
		}
		var counted struct {
			Pages int      `json:"pages"`
			Texts []string `json:"texts"`
			Error string   `json:"error"`
		}
		if err := json.Unmarshal(answer, &counted); err != nil {
			return fmt.Errorf("drawing the PDF: %v", err)
		}
		if counted.Error != "" {
			return knowledgeSkipError{"the PDF can't be opened: " + clipRunes(counted.Error, 200)}
		}
		for n := 1; n <= counted.Pages; n++ {
			page := knowledgePage{N: n, How: knowledgeHowTodo}
			if n <= len(counted.Texts) {
				text := strings.TrimSpace(counted.Texts[n-1])
				page.Layer = utf8.RuneCountInString(text)
				if text != "" {
					if err := writeFileAtomic(knowledgePageFile(dir, n, ".txt"), []byte(text+"\n"), 0o600); err != nil {
						return err
					}
				}
			}
			read.Pages = append(read.Pages, page)
		}
	}
	if opts.Count {
		return nil
	}
	return knowledgeReadModelPages(team, dir, read, now, opts, func(first, last int) ([][]byte, string, error) {
		answer, err := knowledgePDFCall(team, data, "draw", fmt.Sprint(first), fmt.Sprint(last))
		if err != nil {
			return nil, "", err
		}
		var drawn struct {
			PNG   []string `json:"png"`
			Error string   `json:"error"`
		}
		if err := json.Unmarshal(answer, &drawn); err != nil {
			return nil, "", fmt.Errorf("drawing the PDF: %v", err)
		}
		if drawn.Error != "" {
			return nil, "", errors.New("drawing the PDF: " + drawn.Error)
		}
		var images [][]byte
		for _, each := range drawn.PNG {
			image, err := base64.StdEncoding.DecodeString(each)
			if err != nil {
				return nil, "", err
			}
			images = append(images, image)
		}
		return images, "image/png", nil
	})
}

// knowledgeReadModelPages reads the pages that need it with the page
// model, knowledgeAtOnce at a time; draw gives the pictures of pages
// first to last.
func knowledgeReadModelPages(team, dir string, read *knowledgeRead, now knowledgeReader, opts knowledgeReadOptions, draw func(first, last int) ([][]byte, string, error)) error {
	var todo []int
	for i, page := range read.Pages {
		if opts.First > 0 && (page.N < opts.First || page.N > max(opts.Last, opts.First)) {
			continue
		}
		if page.How == knowledgeHowTodo || page.Reader == "" || opts.Again && (!knowledgeSameReader(page.Reader, now.ID()) || page.How == knowledgeHowLayer) {
			todo = append(todo, i)
		}
	}
	for start := 0; start < len(todo); start += knowledgeAtOnce {
		batch := todo[start:min(start+knowledgeAtOnce, len(todo))]
		first, last := read.Pages[batch[0]].N, read.Pages[batch[len(batch)-1]].N
		images, mime, err := draw(first, last)
		if err != nil {
			return err
		}
		var wg sync.WaitGroup
		var mu sync.Mutex
		var failed error
		for _, i := range batch {
			index := read.Pages[i].N - first
			if index < 0 || index >= len(images) {
				continue
			}
			wg.Add(1)
			go func(i int, image []byte) {
				defer wg.Done()
				page, text := knowledgeReadPage(team, now, image, mime, read.Pages[i])
				mu.Lock()
				defer mu.Unlock()
				if err := writeFileAtomic(knowledgePageFile(dir, page.N, ".md"), []byte(text), 0o600); err != nil && failed == nil {
					failed = err
				}
				read.Pages[i] = page
				read.Cost += page.Cost
			}(i, images[index])
		}
		wg.Wait()
		if failed != nil {
			return failed
		}
	}
	return nil
}

// knowledgeReadPage reads one page with the page model: once more when
// it fails, answers with no text, or is cut at the token limit; on an
// endpoint, a third time on its OpenRouter fallback. A page that fails
// every time keeps its text layer.
func knowledgeReadPage(team string, now knowledgeReader, image []byte, mime string, was knowledgePage) (knowledgePage, string) {
	page := knowledgePage{N: was.N, Layer: was.Layer, Reader: now.ID()}
	readers := []knowledgeReader{now, now}
	if now.On != "" {
		readers = append(readers, now.fallback())
	}
	var text string
	var lastErr error
	var errs []string
	for try, reader := range readers {
		answer, err := knowledgePageModel(team, reader, image, mime)
		page.Cost += answer.Cost
		page.Tokens += answer.Tokens
		if err == nil && strings.TrimSpace(answer.Text) == "" && answer.Tokens > 0 && try < len(readers)-1 {
			// No text from a model that wrote tokens: the DGX farm gave 3
			// pages of 620 so, and each came back whole when read again. An
			// empty answer the last time is a blank page.
			err = errors.New("the page model answered with no text")
		}
		if err != nil {
			lastErr = err
			// Each reader's own words: the endpoint's are kept when the
			// fallback fails as well.
			if words := firstNonEmpty(reader.On, reader.Model) + ": " + err.Error(); !slices.Contains(errs, words) {
				errs = append(errs, words)
			}
			continue
		}
		text = answer.Text
		page.How, page.Error, page.Via, page.Reader = knowledgeHowRead, "", answer.Via, reader.ID()
		if reader.On != "" && answer.Via == "openrouter" {
			page.Reader = reader.fallback().ID() // the endpoint was down
		}
		if !answer.Cut || try >= 1 {
			if answer.Cut {
				page.How, text = knowledgeHowCut, knowledgeTrimRepeats(text)
			}
			break
		}
		page.How = knowledgeHowCut
		text = knowledgeTrimRepeats(text)
	}
	if page.How == "" {
		page.How, page.Error, text = knowledgeHowLayer, clipRunes(lastErr.Error(), 300), ""
		if len(errs) > 1 {
			page.Error = clipRunes(strings.Join(errs, "; "), 300)
		}
	}
	text = strings.TrimSpace(text)
	if text != "" {
		text += "\n"
	}
	page.Chars = utf8.RuneCountInString(text)
	return page, text
}

// knowledgeTrimRepeats takes out a line said over and over, as a page
// cut at the token limit has: its first three times stay.
func knowledgeTrimRepeats(text string) string {
	lines := strings.Split(text, "\n")
	var kept []string
	run := 0
	for i, line := range lines {
		if i > 0 && strings.TrimSpace(line) != "" && line == lines[i-1] {
			run++
		} else {
			run = 0
		}
		if run < 3 {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

// knowledgeAnswer is the page model's answer, and where it ran.
type knowledgeAnswer struct {
	Text   string
	Cut    bool
	Cost   float64
	Tokens int
	Via    string
}

// knowledgePageModel has the page model write out one page, through the
// app's models proxy, so its spend is the app's, as knowledge-pages: the
// benchmark's request, pinned to the provider with every setting
// required, or sent to the endpoint the part runs on, which the proxy
// sends to the fallback when it is down. Tests replace it.
var knowledgePageModel = func(team string, reader knowledgeReader, image []byte, mime string) (knowledgeAnswer, error) {
	ask := map[string]any{"model": firstNonEmpty(reader.On, reader.Model), "max_tokens": knowledgeMaxTokens, "temperature": 0, "top_k": 1, "seed": 0,
		"messages": []any{map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(image)}},
			map[string]string{"type": "text", "text": knowledgePagePrompt}}}}}
	if reader.Thinking != "" {
		// As the benchmark sent it: reasoning.effort.
		ask["reasoning"] = map[string]string{"effort": reader.Thinking}
	}
	if reader.Provider != "" && reader.On == "" {
		ask["provider"] = map[string]any{"only": []string{reader.Provider}, "allow_fallbacks": false, "require_parameters": true}
	}
	body, _ := json.Marshal(ask)
	request, err := http.NewRequest("POST", "http://hi/api/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return knowledgeAnswer{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	answer := &appMemoryWriter{header: http.Header{}}
	newAppModelsProxy(team, appOpenRouterUpstream, knowledgeSlot).ServeHTTP(answer, request)
	var reply struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			Cost        float64 `json:"cost"`
			TotalTokens int     `json:"total_tokens"`
		} `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	json.Unmarshal(answer.body.Bytes(), &reply)
	result := knowledgeAnswer{Cost: reply.Usage.Cost, Tokens: reply.Usage.TotalTokens, Via: firstNonEmpty(answer.header.Get(endpointHeader), "openrouter")}
	switch {
	case reply.Error != nil:
		return result, errors.New("the page model: " + reply.Error.Message)
	case answer.status >= 300:
		return result, fmt.Errorf("the page model answered %d: %s", answer.status, qFirstLine(answer.body.String(), ""))
	case len(reply.Choices) == 0:
		return result, errors.New("the page model answered nothing")
	}
	result.Text = reply.Choices[0].Message.Content
	result.Cut = reply.Choices[0].FinishReason == "length"
	return result, nil
}

// knowledgePDFScript runs in the app's memory box, whose Hindsight image
// has pypdfium2: "count" gives the pages and each page's text layer,
// "draw <first> <last>" those pages as 150 DPI PNGs, at most
// knowledgeDrawMaxPy pixels on the longest side. The PDF comes on stdin.
//
// A poster or a simulation sheet can be a hundred inches wide: drawn at
// 150 DPI it was 16,830 by 14,232 pixels, 19.5 MB, and both the DGX farm
// ("image decode error: Memory limit exceeded") and OpenRouter refused
// it. A4 and A3 pages are drawn as they were.
const knowledgePDFScript = `import base64, io, json, sys
import pypdfium2 as pdfium
try:
    pdf = pdfium.PdfDocument(sys.stdin.buffer.read())
except Exception as e:
    json.dump({"error": str(e)}, sys.stdout)
    sys.exit(0)
if sys.argv[1] == "count":
    texts = []
    for i in range(len(pdf)):
        try:
            texts.append(pdf[i].get_textpage().get_text_bounded())
        except Exception:
            texts.append("")
    json.dump({"pages": len(pdf), "texts": texts}, sys.stdout)
else:
    first, last = int(sys.argv[2]), int(sys.argv[3])
    out = []
    for i in range(first - 1, min(last, len(pdf))):
        b = io.BytesIO()
        w, h = pdf[i].get_size()
        scale = min(150 / 72, ` + knowledgeDrawMaxPy + ` / max(w, h, 1))
        pdf[i].render(scale=scale).to_pil().save(b, "PNG")
        out.append(base64.b64encode(b.getvalue()).decode())
    json.dump({"png": out}, sys.stdout)
`

// knowledgeDrawMaxPy is the most pixels a drawn PDF page has on its
// longest side (knowledgePDFScript): an A3 page at 150 DPI is 2,480.
const knowledgeDrawMaxPy = "2500"

// knowledgePDFCall runs knowledgePDFScript in the app's memory box;
// tests replace it.
var knowledgePDFCall = func(team string, pdf []byte, args ...string) ([]byte, error) {
	engine, _, err := detectBoxEngine()
	if err != nil {
		return nil, err
	}
	if engine.state(appMemoryContainer(team)) != "running" {
		return nil, errors.New("the app's memory box draws PDF pages, and it isn't running")
	}
	command := append([]string{"exec", "-i", appMemoryContainer(team), "python", "-c", knowledgePDFScript}, args...)
	if engine.name == "podman" {
		command = append([]string{"--events-backend", "none"}, command...)
	}
	var stdout, stderr bytes.Buffer
	if err := boxCommand(bytes.NewReader(pdf), &stdout, &stderr, engine.bin, command...); err != nil {
		return nil, fmt.Errorf("drawing the PDF: %s", qFirstLine(stderr.String(), err.Error()))
	}
	return stdout.Bytes(), nil
}

// ---------------------------------------------------------------------------
// text and HTML: parts of about 3,000 characters

// knowledgeReadText cuts a text or HTML file into parts. An HTML file's
// pictures (data: URLs only: nothing is fetched) go through the page
// model, once for each reader.
func knowledgeReadText(team, path, dir string, read *knowledgeRead, now knowledgeReader, opts knowledgeReadOptions) error {
	// Read already: again only when an owner says so, and only when an
	// older reader read it.
	if len(read.Pages) > 0 && (!opts.Again || knowledgeOlder(*read, now) == 0) {
		return nil
	}
	// First the file's parts with the pictures read before; the pictures
	// not read yet are collected, read eight at a time, and the parts made
	// again with them.
	type picture struct {
		data []byte
		mime string
	}
	need := map[string]picture{}
	cached := func(image []byte, mime string) (string, string, bool) {
		sum := sha256.Sum256(image)
		key := hex.EncodeToString(sum[:])
		if was, ok := read.Pictures[key]; ok && (knowledgeSameReader(was.Reader, now.ID()) || !opts.Again) {
			return key, was.Text, true
		}
		return key, "", false
	}
	collect := func(image []byte, mime, alt string) string {
		key, text, ok := cached(image, mime)
		if !ok {
			need[key] = picture{image, mime}
		}
		return text
	}
	parts, err := knowledgeFileParts(path, read.Name, read.Kind, collect)
	if err != nil {
		return err
	}
	if len(need) > 0 && opts.Count {
		// Counted: its pictures aren't read, so its parts aren't kept.
		read.Unread = len(need)
		for _, part := range parts {
			read.Counted = append(read.Counted, utf8.RuneCountInString(part))
		}
		return nil
	}
	if len(need) > 0 {
		knowledgeReadPictures(team, read, now, func(each func(key string, image []byte, mime string)) {
			for key, p := range need {
				each(key, p.data, p.mime)
			}
		})
		parts, err = knowledgeFileParts(path, read.Name, read.Kind, func(image []byte, mime, alt string) string {
			_, text, _ := cached(image, mime)
			return text
		})
		if err != nil {
			return err
		}
	}
	pictures := map[int]int{}
	for i, part := range parts {
		pictures[i+1] = strings.Count(part, knowledgePictureMark)
	}
	return knowledgeKeepParts(dir, read, parts, pictures, now)
}

// knowledgeFileParts are a file's parts: a text, HTML or Word file cut at
// about 3,000 characters, a deck's slides, a workbook's sheets, a CAD
// file's header and parts. Pictures go through readPicture.
func knowledgeFileParts(path, name, kind string, readPicture knowledgePictureFunc) ([]string, error) {
	switch kind {
	case "slides":
		return knowledgePPTXPages(path, readPicture)
	case "sheet":
		return knowledgeXLSXPages(path)
	case "word":
		text, err := knowledgeDOCXText(path, readPicture)
		if err != nil {
			return nil, err
		}
		return knowledgeSplit(text, knowledgePartChars), nil
	case "cad":
		text, err := knowledgeCADText(path, name)
		if err != nil {
			return nil, err
		}
		return knowledgeSplit(text, knowledgePartChars), nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if kind == "text" {
		if !utf8.Valid(data) {
			data = []byte(strings.ToValidUTF8(string(data), "\uFFFD"))
		}
		return knowledgeSplit(string(data), knowledgePartChars), nil
	}
	text := knowledgeHTMLText(data, func(image []byte, mime string) string { return readPicture(image, mime, "") })
	return knowledgeSplit(text, knowledgePartChars), nil
}

// knowledgeReadPictures reads pictures with the page model, eight at a
// time, into the file's read pictures. A picture the model fails on twice
// isn't kept: the next reading tries it again.
func knowledgeReadPictures(team string, read *knowledgeRead, now knowledgeReader, pictures func(each func(key string, image []byte, mime string))) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	slots := make(chan struct{}, knowledgeAtOnce)
	if read.Pictures == nil {
		read.Pictures = map[string]knowledgePicture{}
	}
	pictures(func(key string, image []byte, mime string) {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			page, text := knowledgeReadPage(team, now, image, mime, knowledgePage{})
			mu.Lock()
			defer mu.Unlock()
			read.Cost += page.Cost
			if page.How != knowledgeHowLayer {
				read.Pictures[key] = knowledgePicture{Reader: page.Reader, Text: strings.TrimSpace(text)}
			}
		}()
	})
	wg.Wait()
}

// knowledgeKeepParts writes the parts as pages.
func knowledgeKeepParts(dir string, read *knowledgeRead, parts []string, pictures map[int]int, now knowledgeReader) error {
	if old, err := filepath.Glob(filepath.Join(dir, "[0-9][0-9][0-9][0-9].md")); err == nil {
		for _, each := range old {
			os.Remove(each)
		}
	}
	read.Pages = nil
	for i, part := range parts {
		page := knowledgePage{N: i + 1, How: knowledgeHowText, Chars: utf8.RuneCountInString(part), Pictures: pictures[i+1]}
		page.Reader = knowledgeWantReader(read.Kind, page, now)
		if page.Pictures > 0 {
			page.How = knowledgeHowRead
		}
		if err := writeFileAtomic(knowledgePageFile(dir, page.N, ".md"), []byte(part), 0o600); err != nil {
			return err
		}
		read.Pages = append(read.Pages, page)
	}
	return nil
}

var knowledgeHeading = regexp.MustCompile(`^#{1,6} `)

// knowledgeSplit cuts text into parts of about size characters: at a
// heading or a blank line when it can, else at a line's end, else
// anywhere.
func knowledgeSplit(text string, size int) []string {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if text == "" {
		return nil
	}
	// Blocks: paragraphs, each with the blank line after it.
	var blocks []string
	for _, block := range strings.SplitAfter(text, "\n\n") {
		for utf8.RuneCountInString(block) > size {
			cut := knowledgeCut(block, size)
			blocks = append(blocks, block[:cut])
			block = block[cut:]
		}
		if block != "" {
			blocks = append(blocks, block)
		}
	}
	var parts []string
	var part strings.Builder
	chars := 0
	for _, block := range blocks {
		n := utf8.RuneCountInString(block)
		// A heading starts a new part when this one is half full.
		heading := knowledgeHeading.MatchString(block) && chars > size/2
		if chars > 0 && (chars+n > size || heading) {
			parts = append(parts, strings.TrimSpace(part.String())+"\n")
			part.Reset()
			chars = 0
		}
		part.WriteString(block)
		chars += n
	}
	if strings.TrimSpace(part.String()) != "" {
		parts = append(parts, strings.TrimSpace(part.String())+"\n")
	}
	return parts
}

// knowledgeCut is where to cut a block longer than size characters: the
// last line's end before it, else at size.
func knowledgeCut(block string, size int) int {
	end := len(block)
	count := 0
	for i := range block {
		if count == size {
			end = i
			break
		}
		count++
	}
	if at := strings.LastIndex(block[:end], "\n"); at > end/2 {
		return at + 1
	}
	return end
}

// knowledgePictureMark starts a picture's text in an HTML part.
const knowledgePictureMark = "[Picture"

var knowledgeSpaces = regexp.MustCompile(`\s+`)

var knowledgeDataImage = regexp.MustCompile(`^data:(image/(?:png|jpeg|gif|webp));base64,`)

// knowledgeHTMLText writes an HTML file out as text: headings, paragraphs,
// lists, and tables as Markdown tables; links as their words. A picture
// in a data: URL is written out by readPicture; another picture is its
// alt text.
func knowledgeHTMLText(data []byte, readPicture func(image []byte, mime string) string) string {
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return string(data)
	}
	var out strings.Builder
	block := func() {
		text := out.String()
		if text != "" && !strings.HasSuffix(text, "\n\n") {
			if strings.HasSuffix(text, "\n") {
				out.WriteString("\n")
			} else {
				out.WriteString("\n\n")
			}
		}
	}
	var walk func(node *html.Node)
	inline := func(node *html.Node) string {
		var text strings.Builder
		var each func(*html.Node)
		each = func(n *html.Node) {
			switch {
			case n.Type == html.TextNode:
				text.WriteString(n.Data)
			case n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style"):
				return
			case n.Type == html.ElementNode && n.Data == "br":
				text.WriteString(" ")
			case n.Type == html.ElementNode && n.Data == "img":
				text.WriteString(" " + knowledgeHTMLPicture(n, readPicture) + " ")
			default:
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					each(c)
				}
			}
		}
		each(node)
		return strings.Join(strings.Fields(text.String()), " ")
	}
	walk = func(node *html.Node) {
		if node.Type == html.TextNode {
			// Its spaces as one, kept at its ends: "to <b>1%</b>." stays
			// "to 1%.".
			text := knowledgeSpaces.ReplaceAllString(node.Data, " ")
			if s := out.String(); s == "" || strings.HasSuffix(s, "\n") || strings.HasSuffix(s, " ") {
				text = strings.TrimLeft(text, " ")
			}
			out.WriteString(text)
			return
		}
		if node.Type != html.ElementNode && node.Type != html.DocumentNode {
			return
		}
		switch node.Data {
		case "script", "style", "head", "noscript", "template", "svg":
			return
		case "h1", "h2", "h3", "h4", "h5", "h6":
			block()
			if text := inline(node); text != "" {
				out.WriteString(strings.Repeat("#", int(node.Data[1]-'0')) + " " + text + "\n\n")
			}
			return
		case "li":
			if s := out.String(); s != "" && !strings.HasSuffix(s, "\n") {
				out.WriteString("\n")
			}
			out.WriteString("- " + inline(node) + "\n")
			return
		case "table":
			block()
			out.WriteString(knowledgeHTMLTable(node, inline))
			block()
			return
		case "img":
			out.WriteString(" " + knowledgeHTMLPicture(node, readPicture) + " ")
			return
		case "br":
			out.WriteString("\n")
			return
		case "p", "div", "section", "article", "header", "footer", "ul", "ol", "blockquote", "pre", "figure", "figcaption", "main", "nav", "aside", "dl", "dt", "dd", "hr":
			block()
			for c := node.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
			block()
			return
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	var lines []string
	for _, line := range strings.Split(out.String(), "\n") {
		lines = append(lines, strings.TrimRight(line, " "))
	}
	text := strings.Join(lines, "\n")
	for strings.Contains(text, "\n\n\n") {
		text = strings.ReplaceAll(text, "\n\n\n", "\n\n")
	}
	return strings.TrimSpace(text) + "\n"
}

// knowledgeHTMLPicture is a picture's text: what the page model wrote,
// for a picture inside the file, else its alt text.
func knowledgeHTMLPicture(node *html.Node, readPicture func(image []byte, mime string) string) string {
	var src, alt string
	for _, attr := range node.Attr {
		switch attr.Key {
		case "src":
			src = attr.Val
		case "alt":
			alt = strings.TrimSpace(attr.Val)
		}
	}
	if match := knowledgeDataImage.FindStringSubmatch(src); match != nil && readPicture != nil {
		if image, err := base64.StdEncoding.DecodeString(strings.TrimSpace(src[len(match[0]):])); err == nil && len(image) <= knowledgeMaxPicture {
			if text := readPicture(image, match[1]); text != "" {
				label := knowledgePictureMark + "]"
				if alt != "" {
					label = knowledgePictureMark + ": " + alt + "]"
				}
				return "\n\n" + label + "\n\n" + text + "\n\n"
			}
		}
	}
	if alt != "" {
		return "(Picture: " + alt + ")"
	}
	return ""
}

// knowledgeHTMLTable writes a table as a Markdown table.
func knowledgeHTMLTable(table *html.Node, inline func(*html.Node) string) string {
	var rows [][]string
	var each func(*html.Node)
	each = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "tr" {
			var row []string
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.ElementNode && (c.Data == "td" || c.Data == "th") {
					row = append(row, strings.ReplaceAll(inline(c), "|", `\|`))
				}
			}
			if len(row) > 0 {
				rows = append(rows, row)
			}
			return
		}
		if n.Type == html.ElementNode && n.Data == "table" && n != table {
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			each(c)
		}
	}
	each(table)
	if len(rows) == 0 {
		return ""
	}
	width := 0
	for _, row := range rows {
		width = max(width, len(row))
	}
	var out strings.Builder
	for i, row := range rows {
		for len(row) < width {
			row = append(row, "")
		}
		out.WriteString("| " + strings.Join(row, " | ") + " |\n")
		if i == 0 {
			out.WriteString("|" + strings.Repeat(" --- |", width) + "\n")
		}
	}
	return out.String()
}
