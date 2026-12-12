package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// knowledgeDocsCall asks the knowledge on a socket: production, preview,
// dev or lead.
func knowledgeDocsCall(t *testing.T, from, method, path string, body []byte, contentType string) (int, map[string]any) {
	t.Helper()
	b := &appBroker{team: "orders"}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(method, appKnowledgePath+path, bytes.NewReader(body))
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	request.Header.Set(knowledgeFromHeader, "production") // hi sets it over this
	b.slackIngestHandler(from).ServeHTTP(recorder, request)
	var answer map[string]any
	json.Unmarshal(recorder.Body.Bytes(), &answer)
	return recorder.Code, answer
}

func knowledgeUploadForm(t *testing.T, collection, name, date string, data []byte) ([]byte, string) {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	form.WriteField("collection", collection)
	if date != "" {
		form.WriteField("date", date)
	}
	part, _ := form.CreateFormFile("file", name)
	part.Write(data)
	form.Close()
	return body.Bytes(), form.FormDataContentType()
}

func knowledgeUpload(t *testing.T, from, collection, name string, data []byte) (int, map[string]any) {
	t.Helper()
	body, contentType := knowledgeUploadForm(t, collection, name, "2026-11-02", data)
	return knowledgeDocsCall(t, from, "POST", "/documents", body, contentType)
}

// hindsightDid lists the memory calls that change something, as
// "METHOD path" in the bank, with the tags a PATCH set.
func hindsightDid(calls []appHindsightRequest) []string {
	var did []string
	for _, call := range calls {
		if call.Method == "GET" {
			continue
		}
		path := strings.TrimPrefix(call.Path, "/v1/default/banks/orders-slack")
		if call.Method == "PATCH" && strings.HasPrefix(path, "/documents/") {
			data, _ := json.Marshal(call.JSON)
			var body struct{ Tags []string }
			json.Unmarshal(data, &body)
			sort.Strings(body.Tags)
			path += " " + strings.Join(body.Tags, ",")
		}
		if call.Method == "POST" && path == "/memories" {
			data, _ := json.Marshal(call.JSON)
			var body struct {
				Items []struct {
					Doc      string   `json:"document_id"`
					Tags     []string `json:"tags"`
					Strategy string   `json:"strategy"`
				} `json:"items"`
			}
			json.Unmarshal(data, &body)
			if len(body.Items) > 0 {
				tags := slices.Clone(body.Items[0].Tags)
				sort.Strings(tags)
				path += fmt.Sprintf(" %s x%d %s %s", body.Items[0].Doc, len(body.Items), body.Items[0].Strategy, strings.Join(tags, ","))
			}
		}
		did = append(did, call.Method+" "+path)
	}
	return did
}

func onlyDocs(did []string) []string {
	var kept []string
	for _, each := range did {
		if strings.Contains(each, "file:") {
			kept = append(kept, each)
		}
	}
	return kept
}

// Documents: uploaded to collections, read and stored once, tagged with
// every place they are, replaced by a new version, deleted.
func TestKnowledgeDocuments(t *testing.T) {
	fake := setupIngestMemory(t)
	reader := fakeKnowledgeReader(t)
	report := []byte("%PDF-fake pages=3 scanned=0")
	id := appSHA256Hex(report)[:16]

	// The lead reads only.
	if status, answer := knowledgeUpload(t, knowledgeFromLead, "lamp-tests", "report.pdf", report); status != http.StatusBadRequest ||
		!strings.Contains(fmt.Sprint(answer["error"]), "the lead reads") {
		t.Fatalf("the lead uploaded: %d %v", status, answer)
	}
	if status, _ := knowledgeUpload(t, knowledgeFromProduction, "Lamp Tests", "report.pdf", report); status != http.StatusBadRequest {
		t.Fatal("a bad collection name")
	}
	status, answer := knowledgeUpload(t, knowledgeFromProduction, "lamp-tests", "report.pdf", report)
	if status != 200 || answer["id"] != id || answer["state"] != knowledgeReading {
		t.Fatalf("upload: %d %v", status, answer)
	}
	if _, err := os.Stat(filepath.Join(knowledgeRoot("orders"), "files", appSHA256Hex(report)+".pdf")); err != nil {
		t.Fatal("the file isn't kept")
	}
	fake.take()
	if err := appKnowledgeWork("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, asks := reader.take(); len(asks) != 3 {
		t.Fatalf("read %q", asks)
	}
	did := hindsightDid(fake.take())
	if got := strings.Join(onlyDocs(did), "|"); got != "POST /memories file:"+id+" x3 docs collection:lamp-tests,source:docs" {
		t.Fatalf("stored %q (all %q)", got, did)
	}
	_, answer = knowledgeDocsCall(t, knowledgeFromLead, "GET", "/documents/"+id, nil, "")
	if answer["state"] != knowledgeDone || answer["pages"] != 3.0 || answer["stored"] != 3.0 || answer["preview"] != false {
		t.Fatalf("after: %v", answer)
	}
	if _, answer := knowledgeDocsCall(t, knowledgeFromLead, "GET", "/documents/"+id+"/pages/2", nil, ""); answer["how"] != knowledgeHowRead || !strings.Contains(fmt.Sprint(answer["text"]), "page 2") {
		t.Fatalf("page 2: %v", answer)
	}
	if _, answer := knowledgeDocsCall(t, knowledgeFromLead, "GET", "/sources", nil, ""); len(answer["channels"].([]any)) != 1 || len(answer["collections"].([]any)) != 1 {
		t.Fatalf("sources: %v", answer)
	}

	// The same file from Stage, in another collection: a new place, not
	// read or stored again.
	if status, answer := knowledgeUpload(t, knowledgeFromPreview, "specs", "lamp report.pdf", report); status != 200 || answer["id"] != id {
		t.Fatalf("again: %d %v", status, answer)
	}
	appKnowledgeWork("orders", time.Now())
	if _, asks := reader.take(); len(asks) != 0 {
		t.Fatalf("read again %q", asks)
	}
	if got := onlyDocs(hindsightDid(fake.take())); strings.Join(got, "|") != "PATCH /documents/file:"+id+" collection:lamp-tests,collection:specs,source:docs" {
		t.Fatalf("retag %q", got)
	}

	// Recall: a collection alone, or everything.
	appSlackSearch(mustLoadApp(t, "orders"), appSlackSearchRequest{Query: "dimming", Collection: "specs"}, false, nil)
	appSlackSearch(mustLoadApp(t, "orders"), appSlackSearchRequest{Query: "dimming"}, false, nil)
	var asked [][]string
	for _, call := range fake.take() {
		if strings.HasSuffix(call.Path, "/memories/recall") {
			asked = append(asked, call.JSON.(map[string]any)["tags"].([]string))
		}
	}
	if fmt.Sprint(asked) != "[[collection:specs] [channel:C0PRODLAMP source:docs]]" {
		t.Fatalf("recall tags %q", asked)
	}
	if _, err := appSlackSearch(mustLoadApp(t, "orders"), appSlackSearchRequest{Query: "x", Collection: "nope"}, false, nil); err == nil {
		t.Fatal("an unknown collection")
	}

	// A kind hi doesn't read in documents waits, at no cost.
	if _, answer := knowledgeUpload(t, knowledgeFromProduction, "specs", "plan.mp3", []byte("ID3 not really")); answer["state"] != knowledgeWaiting || answer["kind"] != "later" {
		t.Fatalf("mp3: %v", answer)
	}

	// A new version of report.pdf in lamp-tests: the old one leaves
	// lamp-tests when the new one is stored, and keeps specs.
	newer := []byte("%PDF-fake pages=2 scanned=0")
	newID := appSHA256Hex(newer)[:16]
	knowledgeUpload(t, knowledgeFromProduction, "lamp-tests", "report.pdf", newer)
	if err := appKnowledgeWork("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	reader.take()
	if got := onlyDocs(hindsightDid(fake.take())); strings.Join(got, "|") != "POST /memories file:"+newID+" x2 docs collection:lamp-tests,source:docs|PATCH /documents/file:"+id+" collection:specs,from:preview,source:docs" {
		t.Fatalf("new version %q", got)
	}
	if _, answer := knowledgeDocsCall(t, knowledgeFromDev, "GET", "/documents?collection=lamp-tests", nil, ""); len(answer["documents"].([]any)) != 1 {
		t.Fatalf("lamp-tests %v", answer)
	}

	// Deleted: out of the memory, the file and its pages gone.
	if status, _ := knowledgeDocsCall(t, knowledgeFromLead, "DELETE", "/documents/"+newID, nil, ""); status != http.StatusBadRequest {
		t.Fatal("the lead deleted")
	}
	if status, answer := knowledgeDocsCall(t, knowledgeFromProduction, "DELETE", "/documents/"+newID, nil, ""); status != 200 || answer["state"] != knowledgeDeleting {
		t.Fatalf("delete %d %v", status, answer)
	}
	appKnowledgeWork("orders", time.Now())
	if got := onlyDocs(hindsightDid(fake.take())); strings.Join(got, "|") != "DELETE /documents/file:"+newID {
		t.Fatalf("delete %q", got)
	}
	if entries, _ := os.ReadDir(filepath.Join(knowledgeRoot("orders"), "files")); len(entries) != 4 { // report, its .pages and lock, plan.mp3
		var names []string
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Fatalf("files left %q", names)
	}

	// The collection specs deleted: its documents leave the memory.
	if status, answer := knowledgeDocsCall(t, knowledgeFromProduction, "DELETE", "/collections/specs", nil, ""); status != 200 || answer["documents"] != 2.0 {
		t.Fatalf("collection %d %v", status, answer)
	}
	appKnowledgeWork("orders", time.Now())
	if got := onlyDocs(hindsightDid(fake.take())); strings.Join(got, "|") != "DELETE /documents/file:"+id {
		t.Fatalf("collection delete %q", got)
	}
	if index := loadKnowledgeIndex("orders"); len(index.Documents) != 0 || len(index.Collections) != 1 {
		t.Fatalf("index %+v", index)
	}
}

// A file in both a Slack channel and a collection is stored once: its
// one document has both places' tags, and stays while either has it.
func TestKnowledgeSameFileOnce(t *testing.T) {
	fake := setupIngestMemory(t)
	reader := fakeKnowledgeReader(t)
	spec := []byte("%PDF-fake pages=2 scanned=0")
	id := appSHA256Hex(spec)[:16]
	knowledgeUpload(t, knowledgeFromPreview, "specs", "spec.pdf", spec)
	if err := appKnowledgeWork("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := onlyDocs(hindsightDid(fake.take())); len(got) != 1 || !strings.HasSuffix(got[0], "collection:specs,from:preview,source:docs") {
		t.Fatalf("stored %q", got)
	}
	reader.take()

	// Shared in the channel: tagged, not read or stored again.
	dir := slackIngestDir("C0PRODLAMP")
	os.MkdirAll(filepath.Join(dir, "files"), 0o700)
	slackIngestPut(dir, appChannelMessage{TS: "1790000000.000100", Name: "Anna", Text: "the spec",
		Files: []appChannelFile{{ID: "F0SPEC01", Name: "spec.pdf", Path: "files/F0SPEC01-spec.pdf"}}})
	os.WriteFile(filepath.Join(dir, "files", "F0SPEC01-spec.pdf"), spec, 0o600)
	if err := appSlackMemoryPass("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, asks := reader.take(); len(asks) != 0 {
		t.Fatalf("read again %q", asks)
	}
	did := hindsightDid(fake.take())
	for _, each := range did {
		if strings.Contains(each, "slack-file:F0SPEC01") {
			t.Errorf("stored from Slack too: %s", each)
		}
	}
	if got := onlyDocs(did); strings.Join(got, "|") != "PATCH /documents/file:"+id+" channel:C0PRODLAMP,collection:specs,label:lamp,source:docs" {
		t.Fatalf("tagged %q", got)
	}
	if stored := loadAppSlackMemory("orders").Channels["C0PRODLAMP"].Paged["F0SPEC01"]; stored.Doc != "file:"+id {
		t.Fatalf("paged %+v", stored)
	}

	// Out of the collection: the channel keeps it.
	knowledgeDocsCall(t, knowledgeFromProduction, "DELETE", "/documents/"+id, nil, "")
	appKnowledgeWork("orders", time.Now())
	if got := onlyDocs(hindsightDid(fake.take())); strings.Join(got, "|") != "PATCH /documents/file:"+id+" channel:C0PRODLAMP,label:lamp" {
		t.Fatalf("after delete %q", got)
	}
}

// Stage and the dev box mark what they upload; the estimate prices a
// file without keeping it.
func TestKnowledgePreviewAndEstimate(t *testing.T) {
	setupIngestMemory(t)
	reader := fakeKnowledgeReader(t)
	savedPrice := appSlackModelPrice
	appSlackModelPrice = func(model string) (float64, float64, bool) { return 0.1e-6, 0.4e-6, true }
	t.Cleanup(func() { appSlackModelPrice = savedPrice })
	data := []byte("%PDF-fake pages=5 scanned=2")
	body, contentType := knowledgeUploadForm(t, "", "big.pdf", "", data)
	status, answer := knowledgeDocsCall(t, knowledgeFromPreview, "POST", "/estimate", body, contentType)
	if status != 200 || answer["pages"] != 5.0 || answer["read"] != 5.0 || answer["usd"].(float64) <= 0 || !strings.Contains(fmt.Sprint(answer["words"]), "big.pdf has 5 pages: the page model reads 5 of them for less than $0.01, and the memory takes them in for less than $0.01. In all: about $0.01.") {
		t.Fatalf("estimate %d %v", status, answer)
	}
	if _, asks := reader.take(); len(asks) != 0 {
		t.Fatal("the estimate read pages")
	}
	if entries, _ := os.ReadDir(knowledgeRoot("orders")); len(entries) != 0 {
		t.Fatal("the estimate kept something")
	}
	_, answer = knowledgeUpload(t, knowledgeFromDev, "trial", "big.pdf", data)
	if answer["preview"] != true {
		t.Fatalf("dev upload %v", answer)
	}
	if _, err := appKnowledgeRemove("orders", answer["id"].(string), "", knowledgeFromProduction, true); err != nil {
		t.Fatalf("a developer deletes a preview document: %v", err)
	}
	_, answer = knowledgeUpload(t, knowledgeFromProduction, "real", "big.pdf", data)
	if _, err := appKnowledgeRemove("orders", answer["id"].(string), "", knowledgeFromProduction, true); err == nil {
		t.Fatal("a developer deleted a production document")
	}
}

// An app with no Slack channels gets its bank when its first document
// comes.
func TestKnowledgeBankWithoutChannels(t *testing.T) {
	fake := setupIngestMemory(t)
	config := mustLoadApp(t, "orders")
	config.SlackIngest = nil
	writeAppForAdmin(t, config)
	knowledgeUpload(t, knowledgeFromProduction, "manuals", "a.txt", []byte("Dimming goes to 1%."))
	if err := appKnowledgeWork("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	did := hindsightDid(fake.take())
	if len(did) < 3 || did[0] != "PUT " || !strings.HasPrefix(did[len(did)-1], "POST /memories file:") {
		t.Fatalf("calls %q", did)
	}
	if _, err := appSlackSearch(mustLoadApp(t, "orders"), appSlackSearchRequest{Query: "dimming"}, true, nil); err != nil {
		t.Fatalf("ask: %v", err)
	}
}

// hi dev knowledge add, docs, pages, rm, recall --collection.
func TestKnowledgeDocsCommands(t *testing.T) {
	fake := setupIngestMemory(t)
	b := &appBroker{team: "orders"}
	server := httptest.NewServer(b.slackIngestHandler(knowledgeFromDev))
	defer server.Close()
	call := func(method, path string, body, out any) error {
		var reader io.Reader
		if body != nil {
			data, _ := json.Marshal(body)
			reader = bytes.NewReader(data)
		}
		request, _ := http.NewRequest(method, server.URL+path, reader)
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
	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := appSlackClient("hi dev knowledge", args, &out, call); err != nil {
			t.Fatalf("%q: %v", args, err)
		}
		return out.String()
	}
	file := filepath.Join(t.TempDir(), "manual.pdf")
	os.WriteFile(file, []byte("%PDF-fake pages=2 scanned=0"), 0o600)
	id := appSHA256Hex([]byte("%PDF-fake pages=2 scanned=0"))[:16]
	if out := run("add", file, "--collection", "manuals"); !strings.Contains(out, "manual.pdf is document "+id+" in manuals: reading.") {
		t.Fatalf("add %q", out)
	}
	if err := appKnowledgeWork("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	if out := run("docs"); !strings.Contains(out, id+"  manual.pdf  in manuals: done, 2 pages") || !strings.Contains(out, "a trial upload") {
		t.Fatalf("docs %q", out)
	}
	if out := run(); !strings.Contains(out, "manuals: 1 documents, 2 pages") || !strings.Contains(out, "#prod-lamp") {
		t.Fatalf("sources %q", out)
	}
	if out := run("pages", id); !strings.Contains(out, "## Page 2 of manual.pdf (read)\n\nRead: page 2") {
		t.Fatalf("pages %q", out)
	}
	fake.answer["POST /memories/recall"] = `{"results":[{"text":"Dimming goes to 1%","document_id":"file:` + id + `:p1","metadata":{"collection":"manuals","document":"` + id + `","file":"manual.pdf","page":"2"}}]}`
	if out := run("recall", "dimming", "--collection", "manuals"); !strings.Contains(out, "(the collection manuals, document "+id+", the file manual.pdf, page 2)") {
		t.Fatalf("recall %q", out)
	}
	if out := run("rm", id); !strings.Contains(out, "manual.pdf leaves the knowledge") {
		t.Fatalf("rm %q", out)
	}
}

// Read again reads the documents too, with a new page reader; the
// memory stores one again only when a page changed.
func TestKnowledgeDocsReadAgain(t *testing.T) {
	fake := setupIngestMemory(t)
	serverDir := t.TempDir()
	savedDir := adminOrgDir
	adminOrgDir = func() string { return serverDir }
	t.Cleanup(func() { adminOrgDir = savedDir })
	reader := fakeKnowledgeReader(t)
	knowledgeUpload(t, knowledgeFromProduction, "manuals", "manual.pdf", []byte("%PDF-fake pages=3 scanned=0"))
	if err := appKnowledgeWork("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	reader.take()
	fake.take()
	config := mustLoadApp(t, "orders")
	if listed, _ := appKnowledgeAgainFor("orders", config, false); listed.Files != 0 {
		t.Fatalf("nothing to read again yet: %+v", listed)
	}
	saveServerModels(serverModels{Pages: serverModelChoice{Model: "google/gemini-3.8-flash", Thinking: "high"}})
	if listed, _ := appKnowledgeAgainFor("orders", config, false); listed.Files != 1 {
		t.Fatalf("a new reader: %+v", listed)
	}
	if _, err := appKnowledgeAgainStart("orders", "U1", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := appKnowledgeWork("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, asks := reader.take(); len(asks) != 3 {
		t.Fatalf("read again %q", asks)
	}
	if got := onlyDocs(hindsightDid(fake.take())); len(got) != 0 {
		t.Fatalf("stored though nothing changed: %q", got)
	}
	if state := loadAppSlackMemory("orders"); state.Again == nil || state.Again.Done != 1 || state.Again.Finished.IsZero() {
		t.Fatalf("again %+v", state.Again)
	}
}
