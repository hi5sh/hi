package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeReader stands in for the memory box's PDF drawing and the page
// model. A test PDF is the text "%PDF-fake pages=N scanned=M": N pages,
// page M with no text layer. A drawn page is "png:<n>".
type fakeReader struct {
	mu     sync.Mutex
	draws  []string
	asks   []string
	answer func(image string) (knowledgeAnswer, error)
}

func fakeKnowledgeReader(t *testing.T) *fakeReader {
	t.Helper()
	fake := &fakeReader{}
	savedPDF, savedModel := knowledgePDFCall, knowledgePageModel
	knowledgePDFCall = func(team string, pdf []byte, args ...string) ([]byte, error) {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		pages, scanned := 1, 0
		if text := string(pdf); strings.HasPrefix(text, "%PDF-fake") {
			fmt.Sscanf(text, "%%PDF-fake pages=%d scanned=%d", &pages, &scanned)
		} else if !strings.HasPrefix(text, "%PDF") && text != "bytes" {
			return json.Marshal(map[string]string{"error": "Failed to load document (PDFium: Data format error)."})
		}
		if args[0] == "count" {
			var texts []string
			for n := 1; n <= pages; n++ {
				if n == scanned {
					texts = append(texts, "")
				} else {
					texts = append(texts, fmt.Sprintf("layer of page %d", n))
				}
			}
			return json.Marshal(map[string]any{"pages": pages, "texts": texts})
		}
		fake.draws = append(fake.draws, args[1]+"-"+args[2])
		var first, last int
		fmt.Sscan(args[1], &first)
		fmt.Sscan(args[2], &last)
		var out []string
		for n := first; n <= min(last, pages); n++ {
			out = append(out, base64.StdEncoding.EncodeToString(fmt.Appendf(nil, "png:%d", n)))
		}
		return json.Marshal(map[string]any{"png": out})
	}
	knowledgePageModel = func(team string, reader knowledgeReader, image []byte, mime string) (knowledgeAnswer, error) {
		fake.mu.Lock()
		fake.asks = append(fake.asks, string(image))
		answer := fake.answer
		fake.mu.Unlock()
		if answer != nil {
			return answer(string(image))
		}
		n := "1"
		if after, ok := strings.CutPrefix(string(image), "png:"); ok {
			n = after
		}
		return knowledgeAnswer{Text: "Read: page " + n, Cost: 0.0005, Tokens: 1000}, nil
	}
	t.Cleanup(func() { knowledgePDFCall, knowledgePageModel = savedPDF, savedModel })
	return fake
}

func (f *fakeReader) take() (draws, asks []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	draws, asks = f.draws, f.asks
	f.draws, f.asks = nil, nil
	return draws, asks
}

// A 3-page PDF: a page of text, a drawing, and a scan with no text layer.
// Every page goes through the page model; the text layer is kept beside
// it; a second read reads nothing; a new reader reads it all again only
// when asked.
func TestKnowledgeReaderPDF(t *testing.T) {
	setupServerModelsTest(t)
	fake := fakeKnowledgeReader(t)
	fake.answer = func(image string) (knowledgeAnswer, error) {
		switch image {
		case "png:2":
			return knowledgeAnswer{Text: "## Housing\n\n### What the picture shows\n- A dome, 120 mm across", Cost: 0.0006, Tokens: 1200}, nil
		case "png:3":
			return knowledgeAnswer{Text: "| Test | Result |\n| --- | --- |\n| IP65 | pass |", Cost: 0.0004, Tokens: 900}, nil
		}
		return knowledgeAnswer{Text: "Housing test, 2 Dec 2026", Cost: 0.0005, Tokens: 1000}, nil
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "2026-12-02 housing test.pdf")
	os.WriteFile(path, []byte("%PDF-fake pages=3 scanned=3"), 0o600)

	read, err := knowledgeReadPages("orders", path, filepath.Base(path), knowledgeReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	draws, asks := fake.take()
	if strings.Join(draws, ",") != "1-3" || len(asks) != 3 {
		t.Fatalf("drawn %q, asked %q", draws, asks)
	}
	now := knowledgeReaderNow()
	if now.ID() != "qwen/qwen4-35b-a3b@deepinfra thinking:high prompt:"+knowledgePromptVersion || read.Kind != "pdf" || len(read.Pages) != 3 {
		t.Fatalf("read %+v by %s", read, now.ID())
	}
	pages := knowledgePagesDir(path)
	for _, page := range read.Pages {
		if page.How != knowledgeHowRead || page.Reader != now.ID() || page.Cost == 0 {
			t.Errorf("page %+v", page)
		}
	}
	if read.Cost < 0.00149 || read.Cost > 0.00151 {
		t.Errorf("cost %v", read.Cost)
	}
	if text := knowledgePageText(pages, 2); !strings.Contains(text, "### What the picture shows") {
		t.Errorf("the drawing: %q", text)
	}
	if !fileExists(knowledgePageFile(pages, 1, ".txt")) || !fileExists(knowledgePageFile(pages, 2, ".txt")) || fileExists(knowledgePageFile(pages, 3, ".txt")) {
		t.Error("the text layer: pages 1 and 2 have one, the scan none")
	}
	if read.Pages[2].Layer != 0 || read.Pages[0].Layer == 0 {
		t.Errorf("layers %+v", read.Pages)
	}

	// Read already: nothing is read again.
	if _, err := knowledgeReadPages("orders", path, filepath.Base(path), knowledgeReadOptions{}); err != nil {
		t.Fatal(err)
	}
	if draws, asks := fake.take(); len(draws)+len(asks) != 0 {
		t.Fatalf("read twice: %q %q", draws, asks)
	}

	// A new page model: older pages, read again only when asked.
	saveServerModels(serverModels{Pages: serverModelChoice{Model: "google/gemini-3.8-flash", Thinking: "high"}})
	if knowledgeOlder(read, knowledgeReaderNow()) != 3 {
		t.Fatalf("older: %d", knowledgeOlder(read, knowledgeReaderNow()))
	}
	if _, err := knowledgeReadPages("orders", path, filepath.Base(path), knowledgeReadOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, asks := fake.take(); len(asks) != 0 {
		t.Fatalf("read again unasked: %q", asks)
	}
	again, err := knowledgeReadPages("orders", path, filepath.Base(path), knowledgeReadOptions{Again: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, asks := fake.take(); len(asks) != 3 || knowledgeOlder(again, knowledgeReaderNow()) != 0 || again.Cost < 0.0029 {
		t.Fatalf("again: %q %+v", asks, again)
	}

	// A changed file is a new reading.
	os.WriteFile(path, []byte("%PDF-fake pages=1 scanned=0"), 0o600)
	changed, err := knowledgeReadPages("orders", path, filepath.Base(path), knowledgeReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(changed.Pages) != 1 || fileExists(knowledgePageFile(pages, 2, ".md")) {
		t.Fatalf("changed: %+v", changed)
	}

	// A PDF that can't be opened is skipped, never tried again.
	broken := filepath.Join(dir, "broken.pdf")
	os.WriteFile(broken, []byte("not a pdf"), 0o600)
	_, err = knowledgeReadPages("orders", broken, "broken.pdf", knowledgeReadOptions{})
	if skip := (knowledgeSkipError{}); !errors.As(err, &skip) || !strings.Contains(skip.why, "can't be opened") {
		t.Fatalf("broken: %v", err)
	}
}

// One retry: a page that fails twice keeps its text layer, marked "not
// read"; a page cut at the token limit twice is "cut", its repeats taken
// out; cut once, then read, is read.
func TestKnowledgeReaderRetries(t *testing.T) {
	setupAppTest(t)
	fake := fakeKnowledgeReader(t)
	tries := map[string]int{}
	var mu sync.Mutex
	fake.answer = func(image string) (knowledgeAnswer, error) {
		mu.Lock()
		tries[image]++
		try := tries[image]
		mu.Unlock()
		switch {
		case image == "png:1":
			return knowledgeAnswer{Cost: 0.0001}, errors.New("the page model: No endpoints found")
		case image == "png:2":
			return knowledgeAnswer{Text: "Title\n" + strings.Repeat("| 1 | 2 |\n", 50), Cut: true, Cost: 0.002}, nil
		case image == "png:3" && try == 1:
			return knowledgeAnswer{Text: strings.Repeat("x\n", 10), Cut: true, Cost: 0.002}, nil
		}
		return knowledgeAnswer{Text: "fine", Cost: 0.0005}, nil
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "r.pdf")
	os.WriteFile(path, []byte("%PDF-fake pages=3 scanned=0"), 0o600)
	read, err := knowledgeReadPages("orders", path, "r.pdf", knowledgeReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pages := knowledgePagesDir(path)
	if tries["png:1"] != 2 || tries["png:2"] != 2 || tries["png:3"] != 2 {
		t.Fatalf("tries %v", tries)
	}
	if read.Pages[0].How != knowledgeHowLayer || !strings.Contains(read.Pages[0].Error, "No endpoints") || knowledgePageText(pages, 1) != "layer of page 1\n" {
		t.Errorf("failed twice: %+v %q", read.Pages[0], knowledgePageText(pages, 1))
	}
	if text := knowledgePageText(pages, 2); read.Pages[1].How != knowledgeHowCut || strings.Count(text, "| 1 | 2 |") != 3 {
		t.Errorf("cut twice: %+v %q", read.Pages[1], text)
	}
	if read.Pages[2].How != knowledgeHowRead || knowledgePageText(pages, 3) != "fine\n" {
		t.Errorf("cut once: %+v", read.Pages[2])
	}
	// Reading again tries the page it couldn't read, even by today's
	// reader.
	if knowledgeOlder(read, knowledgeReaderNow()) != 1 {
		t.Errorf("older %d", knowledgeOlder(read, knowledgeReaderNow()))
	}
}

// HTML: headings, lists, tables as Markdown tables, a picture inside the
// file through the page model, one outside it by its alt text, scripts
// left out. Text: parts of about 3,000 characters, cut at headings and
// blank lines.
func TestKnowledgeReaderHTMLAndText(t *testing.T) {
	setupAppTest(t)
	fake := fakeKnowledgeReader(t)
	fake.answer = func(image string) (knowledgeAnswer, error) {
		return knowledgeAnswer{Text: "A dimming curve, 1% to 100%", Cost: 0.0005}, nil
	}
	dir := t.TempDir()
	page := `<html><head><title>x</title><style>p{}</style></head><body><h1>Lamp spec</h1><p>Dimming to <b>1%</b>.</p>
<ul><li>IP65</li><li>Housing: PC</li></ul><script>alert(1)</script>
<table><tr><th>Part</th><th>Qty</th></tr><tr><td>PX-2210</td><td>2</td></tr></table>
<p><img src="data:image/png;base64,` + base64.StdEncoding.EncodeToString([]byte("curve")) + `" alt="Curve"> <img src="https://example.com/x.png" alt="Logo"></p></body></html>`
	path := filepath.Join(dir, "spec.html")
	os.WriteFile(path, []byte(page), 0o600)
	read, err := knowledgeReadPages("orders", path, "spec.html", knowledgeReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	text := knowledgePageText(knowledgePagesDir(path), 1)
	for _, want := range []string{"# Lamp spec\n", "Dimming to 1%.", "- IP65\n- Housing: PC", "| Part | Qty |\n| --- | --- |\n| PX-2210 | 2 |", "[Picture: Curve]\n\nA dimming curve, 1% to 100%", "(Picture: Logo)"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %q", want, text)
		}
	}
	if strings.Contains(text, "alert") || strings.Contains(text, "p{}") {
		t.Errorf("script or style: %q", text)
	}
	if _, asks := fake.take(); len(asks) != 1 || read.Pages[0].Pictures != 1 || read.Pages[0].Reader != knowledgeReaderNow().ID() || read.Cost == 0 {
		t.Fatalf("asks %q read %+v", asks, read)
	}

	// Text: parts, and no model.
	var long strings.Builder
	for i := range 6 {
		fmt.Fprintf(&long, "## Section %d\n\n%s\n\n", i, strings.Repeat("word ", 220))
	}
	notes := filepath.Join(dir, "notes.md")
	os.WriteFile(notes, []byte(long.String()), 0o600)
	read, err = knowledgeReadPages("orders", notes, "notes.md", knowledgeReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, asks := fake.take(); len(asks) != 0 || len(read.Pages) < 2 || read.Pages[0].Reader != knowledgeTextReader {
		t.Fatalf("text: %q %+v", asks, read.Pages)
	}
	for _, page := range read.Pages {
		text := knowledgePageText(knowledgePagesDir(notes), page.N)
		if page.Chars > knowledgePartChars || !strings.HasPrefix(text, "## Section") {
			t.Errorf("part %d: %d characters, starts %q", page.N, page.Chars, clipRunes(text, 20))
		}
	}
	// A paragraph longer than a part is cut too.
	if parts := knowledgeSplit(strings.Repeat("a", 7000), knowledgePartChars); len(parts) != 3 {
		t.Errorf("one long paragraph: %d parts", len(parts))
	}
}

// A file of more than 50 pages goes in parts, each a document of its
// own, in calls that wait; its pages carry their page, the date from the
// file's name, and the docs strategy. When its message goes, every part
// goes.
func TestKnowledgeStoresPagesInParts(t *testing.T) {
	fake := setupIngestMemory(t)
	dir := slackIngestDir("C0PRODLAMP")
	os.MkdirAll(filepath.Join(dir, "files"), 0o700)
	slackIngestPut(dir, appChannelMessage{TS: "1790000000.000100", Name: "Anna", Text: "the report",
		Files: []appChannelFile{{ID: "F0REPORT1", Name: "2026-12-02 housing test.pdf", Path: "files/F0REPORT1-report.pdf"}}})
	os.WriteFile(filepath.Join(dir, "files", "F0REPORT1-report.pdf"), []byte("%PDF-fake pages=120 scanned=0"), 0o600)
	if err := appSlackMemoryPass("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	var docs []string
	var strategies map[string]any
	for _, call := range fake.take() {
		if strings.HasSuffix(call.Path, "/config") {
			data, _ := json.Marshal(call.JSON)
			var body struct {
				Updates struct {
					Strategies map[string]any `json:"retain_strategies"`
				} `json:"updates"`
			}
			json.Unmarshal(data, &body)
			strategies = body.Updates.Strategies
		}
		if !strings.HasSuffix(call.Path, "/memories") {
			continue
		}
		data, _ := json.Marshal(call.JSON)
		var body struct {
			Async bool `json:"async"`
			Items []struct {
				Doc       string            `json:"document_id"`
				Content   string            `json:"content"`
				Metadata  map[string]string `json:"metadata"`
				Timestamp string            `json:"timestamp"`
				Strategy  string            `json:"strategy"`
			} `json:"items"`
		}
		json.Unmarshal(data, &body)
		if len(body.Items) == 0 || !strings.HasPrefix(body.Items[0].Doc, "slack-file:") {
			continue
		}
		first := body.Items[0]
		if body.Async || first.Strategy != "docs" || first.Timestamp != "2026-12-02T00:00:00Z" || first.Metadata["pages"] != "120" || first.Metadata["channel"] != "C0PRODLAMP" ||
			first.Metadata["thread"] != "1790000000.000100" || len(first.Metadata["sha256"]) != 64 {
			t.Errorf("item %+v async %v", first, body.Async)
		}
		docs = append(docs, fmt.Sprintf("%s:%d:%s", first.Doc, len(body.Items), first.Metadata["page"]))
		if first.Metadata["page"] == "51" && !strings.HasPrefix(first.Content, "Page 51 of 120 of `2026-12-02 housing test.pdf` (the Slack channel #prod-lamp):\n\nRead: page 51") {
			t.Errorf("content %q", first.Content)
		}
	}
	if strings.Join(docs, ",") != "slack-file:F0REPORT1:50:1,slack-file:F0REPORT1:p2:50:51,slack-file:F0REPORT1:p3:20:101" {
		t.Fatalf("documents %q", docs)
	}
	docsStrategy, _ := strategies["docs"].(map[string]any)
	slackStrategy, _ := strategies["slack"].(map[string]any)
	if docsStrategy["retain_extraction_mode"] != "verbose" || !strings.HasPrefix(docsStrategy["retain_mission"].(string), appSlackMemoryDefault) ||
		!strings.HasSuffix(docsStrategy["retain_mission"].(string), appKnowledgeDocsMission) || slackStrategy["retain_extraction_mode"] != "concise" {
		t.Errorf("strategies %+v", strategies)
	}
	stored := loadAppSlackMemory("orders").Channels["C0PRODLAMP"].Paged["F0REPORT1"]
	if stored.Parts != 3 || stored.Pages != 120 || stored.Hash == "" {
		t.Fatalf("stored %+v", stored)
	}

	// The message deleted in Slack: every part goes.
	slackIngestDelete(dir, "1790000000.000100")
	if err := appSlackMemoryPass("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	var deleted []string
	for _, call := range fake.take() {
		if call.Method == "DELETE" && strings.Contains(call.Path, "slack-file:") {
			deleted = append(deleted, strings.TrimPrefix(call.Path, "/v1/default/banks/orders-slack/documents/"))
		}
	}
	if strings.Join(deleted, ",") != "slack-file:F0REPORT1,slack-file:F0REPORT1:p2,slack-file:F0REPORT1:p3" {
		t.Fatalf("deleted %q", deleted)
	}
}

// Reading again: a file stored whole before the reader, then a new page
// model. Counting is free; an owner starts it; the memory stores again
// only a file whose pages changed.
func TestKnowledgeReadAgain(t *testing.T) {
	fake := setupIngestMemory(t)
	serverDir := t.TempDir()
	savedDir := adminOrgDir
	adminOrgDir = func() string { return serverDir }
	t.Cleanup(func() { adminOrgDir = savedDir })
	reader := fakeKnowledgeReader(t)
	savedPrice := appSlackModelPrice
	appSlackModelPrice = func(model string) (float64, float64, bool) { return 0.1e-6, 0.4e-6, true }
	t.Cleanup(func() { appSlackModelPrice = savedPrice })
	dir := slackIngestDir("C0PRODLAMP")
	os.MkdirAll(filepath.Join(dir, "files"), 0o700)
	slackIngestPut(dir, appChannelMessage{TS: "1790000000.000100", Name: "Anna", Text: "the report",
		Files: []appChannelFile{{ID: "F0REPORT1", Name: "report.pdf", Path: "files/F0REPORT1-report.pdf"}}})
	os.WriteFile(filepath.Join(dir, "files", "F0REPORT1-report.pdf"), []byte("%PDF-fake pages=4 scanned=0"), 0o600)
	// Stored whole by hi 2.6.443.
	saveAppSlackMemory("orders", appSlackMemoryState{Bank: "orders-slack", Mission: appSlackMemoryDefault, Channels: map[string]*appSlackMemoryChannel{"C0PRODLAMP": {
		Threads: map[string]string{}, Files: map[string]string{"F0REPORT1": "stored"}, Read: time.Now().Add(time.Hour), Version: appSlackMemoryVersion}}})
	config := mustLoadApp(t, "orders")

	listed, err := appKnowledgeAgainFor("orders", config, false)
	if err != nil || listed.Files != 1 || listed.Pages != 0 {
		t.Fatalf("listed %+v %v", listed, err)
	}
	if _, asks := reader.take(); len(asks) != 0 {
		t.Fatal("listing read something")
	}
	counted, err := appKnowledgeAgainFor("orders", config, true)
	if err != nil || counted.Files != 1 || counted.Pages != 4 || counted.Store != 1 || counted.ReadUSD <= 0 || counted.MemoryUSD <= 0 ||
		!strings.Contains(counted.Words, "1 file to read again. The page model (qwen/qwen4-35b-a3b) reads 4 pages for less than $0.01.") {
		t.Fatalf("counted %+v %v", counted, err)
	}
	if _, asks := reader.take(); len(asks) != 0 {
		t.Fatal("counting read something")
	}
	// The normal pass leaves it alone.
	if err := appSlackMemoryPass("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, asks := reader.take(); len(asks) != 0 {
		t.Fatal("read again unasked")
	}
	fake.take()

	// An owner starts it on the dev page; a developer may only look.
	b := &appBroker{team: "orders"}
	mux := http.NewServeMux()
	b.devSlackRoutes(mux, func(w http.ResponseWriter, r *http.Request) (appPersonKey, bool) {
		return appPersonKey{User: r.Header.Get("X-User")}, true
	}, func(w http.ResponseWriter, status int, value any) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(value)
	}, func(w http.ResponseWriter, status int, err error) {
		http.Error(w, err.Error(), status)
	})
	start := func(user string) *httptest.ResponseRecorder {
		request := httptest.NewRequest("POST", appDevPagePrefix+"api/knowledge/again", strings.NewReader("{}"))
		request.Header.Set("X-User", user)
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, request)
		return recorder
	}
	if answer := start("U2"); answer.Code != http.StatusForbidden {
		t.Fatalf("a developer started it: %d %s", answer.Code, answer.Body)
	}
	look := httptest.NewRequest("GET", appDevPagePrefix+"api/knowledge/again", nil)
	look.Header.Set("X-User", "U2")
	looked := httptest.NewRecorder()
	mux.ServeHTTP(looked, look)
	if looked.Code != 200 || !strings.Contains(looked.Body.String(), `"files":1`) {
		t.Fatalf("look: %d %s", looked.Code, looked.Body)
	}
	if answer := start("U1"); answer.Code != 200 || !strings.Contains(answer.Body.String(), "Reading 1 files again") {
		t.Fatalf("the owner: %d %s", answer.Code, answer.Body)
	}
	if answer := start("U1"); answer.Code != http.StatusBadRequest || !strings.Contains(answer.Body.String(), "starts within two minutes") {
		t.Fatalf("twice: %d %s", answer.Code, answer.Body)
	}
	if err := appKnowledgeWork("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, asks := reader.take(); len(asks) != 4 {
		t.Fatalf("read %q", asks)
	}
	var did []string
	for _, call := range fake.take() {
		if call.Method != "GET" && strings.Contains(fmt.Sprint(call.Path, call.JSON), "slack-file:F0REPORT1") {
			did = append(did, call.Method+" "+strings.TrimPrefix(call.Path, "/v1/default/banks/orders-slack"))
		}
	}
	if strings.Join(did, ",") != "DELETE /documents/slack-file:F0REPORT1,POST /memories" {
		t.Fatalf("stored again: %q", did)
	}
	state := loadAppSlackMemory("orders")
	if state.Again == nil || state.Again.Finished.IsZero() || state.Again.Done != 1 || state.Again.By != "U1" || state.Channels["C0PRODLAMP"].Paged["F0REPORT1"].Pages != 4 {
		t.Fatalf("after: %+v", state.Again)
	}
	if words := appKnowledgeAgainProgress(state.Again); !strings.HasPrefix(words, "Read again on ") {
		t.Errorf("progress %q", words)
	}
	if after, _ := appKnowledgeAgainFor("orders", config, true); after.Files != 0 || !strings.HasPrefix(after.Words, "Nothing to read again") {
		t.Fatalf("after %+v", after)
	}

	// A new page model that reads the same: read again, nothing stored.
	saveServerModels(serverModels{Pages: serverModelChoice{Model: "google/gemini-3.8-flash", Thinking: "high"}})
	if _, err := appKnowledgeAgainStart("orders", "U1", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := appKnowledgeWork("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, asks := reader.take(); len(asks) != 4 {
		t.Fatalf("read again %q", asks)
	}
	for _, call := range fake.take() {
		if strings.Contains(fmt.Sprint(call.Path, call.JSON), "slack-file:F0REPORT1") {
			t.Errorf("stored though nothing changed: %s %s", call.Method, call.Path)
		}
	}
}

// POST /read: the reader on one file, its pages and cost, nothing kept
// or stored; hi dev knowledge read prints them.
func TestKnowledgeReadOneFile(t *testing.T) {
	fake := setupIngestMemory(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, value := appSlackIngestServe("orders", w, r)
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(value)
	}))
	defer server.Close()
	call := func(method, path string, body, out any) error {
		data, _ := json.Marshal(body)
		request, _ := http.NewRequest(method, server.URL+path, bytes.NewReader(data))
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			return err
		}
		defer response.Body.Close()
		answer, _ := io.ReadAll(response.Body)
		if response.StatusCode != 200 {
			return errors.New(string(answer))
		}
		return json.Unmarshal(answer, out)
	}
	file := filepath.Join(t.TempDir(), "drawing.pdf")
	os.WriteFile(file, []byte("%PDF-fake pages=5 scanned=0"), 0o600)
	var out bytes.Buffer
	if err := appSlackClient("hi dev knowledge", []string{"read", file, "--pages", "2-3"}, &out, call); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, "── Page 2 of 5 (read)\nRead: page 2") || !strings.Contains(text, "── Page 3 of 5") || strings.Contains(text, "Page 1 of") ||
		!strings.Contains(text, "drawing.pdf: pdf, 5 pages, read with qwen/qwen4-35b-a3b@deepinfra") || !strings.Contains(text, "Nothing was stored.") {
		t.Fatalf("out %q", text)
	}
	for _, call := range fake.take() {
		if call.Method != "GET" {
			t.Errorf("stored: %s %s", call.Method, call.Path)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(appDir("orders"), "knowledge-read-*")); len(left) != 0 {
		t.Errorf("kept %q", left)
	}
	// A kind the reader doesn't read yet.
	odd := filepath.Join(t.TempDir(), "model.step")
	os.WriteFile(odd, []byte("ISO-10303-21;"), 0o600)
	if err := appSlackClient("hi dev knowledge", []string{"read", odd}, &out, call); err == nil || !strings.Contains(err.Error(), "doesn't read .step files yet") {
		t.Fatalf("step: %v", err)
	}
	// read --again: what it would cost, and who starts it.
	out.Reset()
	if err := appSlackClient("hi dev knowledge", []string{"read", "--again"}, &out, call); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Nothing to read again") {
		t.Fatalf("again %q", out.String())
	}
}

// The page model's request: the benchmark's settings, pinned to the
// provider with every setting required, through the app's proxy as
// knowledge-pages.
func TestKnowledgePageModelRequest(t *testing.T) {
	setupAppTest(t)
	writeAppForAdmin(t, appConfig{Name: "orders", Channel: "C0MECHRMS1", Owners: []string{"U1"}, Members: defaultAppMembers(), Branch: "main"})
	var got map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"| a | b |"},"finish_reason":"length"}],"usage":{"cost":0.00061,"total_tokens":2100}}`)
	}))
	defer server.Close()
	saved := appOpenRouterUpstream
	appOpenRouterUpstream = server.URL
	t.Cleanup(func() { appOpenRouterUpstream = saved })
	answer, err := knowledgePageModel("orders", knowledgeReaderNow(), []byte("png"), "image/png")
	if err != nil || answer.Text != "| a | b |" || !answer.Cut || answer.Cost != 0.00061 || answer.Tokens != 2100 {
		t.Fatalf("answer %+v %v", answer, err)
	}
	data, _ := json.Marshal(got)
	for _, want := range []string{`"model":"qwen/qwen4-35b-a3b"`, `"provider":{"allow_fallbacks":false,"only":["deepinfra"],"require_parameters":true}`,
		`"reasoning":{"effort":"high"}`, `"temperature":0`, `"top_k":1`, `"seed":0`, `"max_tokens":16384`, `"url":"data:image/png;base64,cG5n"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("no %s in %s", want, data)
		}
	}
	content := got["messages"].([]any)[0].(map[string]any)["content"].([]any)
	if content[0].(map[string]any)["type"] != "image_url" || content[1].(map[string]any)["text"] != knowledgePagePrompt {
		t.Errorf("the page first, then the prompt: %v", content)
	}
	if log, _ := os.ReadFile(appCallsLogPath("orders", time.Now().UTC())); !strings.Contains(string(log), `"who":"knowledge-pages"`) {
		t.Errorf("the call log: %s", log)
	}
}

// The Pages part on the admin page: its default, a provider, and a
// provider that isn't one.
func TestServerModelsPagesPart(t *testing.T) {
	setupServerModelsTest(t)
	if pages := loadServerModels().Pages; pages != (serverModelChoice{Model: defaultPagesModel, Thinking: "high", Provider: "deepinfra"}) {
		t.Fatalf("default %+v", pages)
	}
	message, err := adminSetHiModel(adminOrgChange{Action: "part", Name: serverModelPages, Model: "google/gemini-3.8-flash", Thinking: "high", Provider: " Google-Vertex "}, "Olga")
	if err != nil || !strings.Contains(message, "Pages are read with google/gemini-3.8-flash, thinking high, on google-vertex") || !strings.Contains(message, "Read again") && !strings.Contains(message, "read them again") {
		t.Fatalf("%q %v", message, err)
	}
	if loadServerModels().Pages.Provider != "google-vertex" {
		t.Fatalf("saved %+v", loadServerModels().Pages)
	}
	if _, err := adminSetHiModel(adminOrgChange{Action: "part", Name: serverModelPages, Model: "qwen/qwen4-35b-a3b", Thinking: "high", Provider: "deep infra!"}, "Olga"); err == nil {
		t.Fatal("a provider with a space")
	}
	// Only the page reader is pinned.
	if _, err := adminSetHiModel(adminOrgChange{Action: "part", Name: serverModelSlackFiles, Model: "google/gemini-3.8-flash", Provider: "deepinfra"}, "Olga"); err != nil {
		t.Fatal(err)
	}
	if loadServerModels().SlackFiles.Provider != "" {
		t.Fatalf("media pinned: %+v", loadServerModels().SlackFiles)
	}
}
