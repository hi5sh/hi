package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slack-go/slack"
)

// fakeHindsight is the app's memory: the calls it got, and what it
// answers.
type fakeHindsight struct {
	mu       sync.Mutex
	calls    []appHindsightRequest
	answer   map[string]string // by "METHOD path suffix"
	failPath string
}

func (f *fakeHindsight) call(team string, request appHindsightRequest) (int, []byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, request)
	if f.failPath != "" && strings.HasSuffix(request.Path, f.failPath) {
		return 500, []byte(`{"detail":"broken"}`), nil
	}
	for key, body := range f.answer {
		method, suffix, _ := strings.Cut(key, " ")
		if request.Method == method && strings.HasSuffix(request.Path, suffix) {
			return 200, []byte(body), nil
		}
	}
	return 200, []byte(`{}`), nil
}

func (f *fakeHindsight) take() []appHindsightRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	calls := f.calls
	f.calls = nil
	return calls
}

func setupIngestMemory(t *testing.T) *fakeHindsight {
	t.Helper()
	setupIngestTest(t)
	slackIngestTestApps(t, "all")
	knowledgeIndexesMu.Lock()
	knowledgeIndexes = map[string]*kwIndex{} // each test's app is new
	knowledgeIndexesMu.Unlock()
	fake := &fakeHindsight{answer: map[string]string{}}
	savedCall, savedRunning, savedConvert := appHindsightCall, appHindsightRunning, appSlackConvert
	appHindsightCall = fake.call
	appHindsightRunning = func(string) bool { return true }
	appSlackConvert = func(team, path, ext string) (string, error) { return "A whiteboard: dimming curve, 1% to 100%.", nil }
	t.Cleanup(func() { appHindsightCall, appHindsightRunning, appSlackConvert = savedCall, savedRunning, savedConvert })
	fakeKnowledgeReader(t)
	return fake
}

func TestSlackMemoryThreadsFilesCanvases(t *testing.T) {
	fake := setupIngestMemory(t)
	dir := slackIngestDir("C0PRODLAMP")
	os.MkdirAll(filepath.Join(dir, "files"), 0o700)
	put := func(entry appChannelMessage) {
		t.Helper()
		if _, err := slackIngestPut(dir, entry); err != nil {
			t.Fatal(err)
		}
	}
	put(appChannelMessage{TS: "1790000000.000100", Name: "Anna", Text: "Dimming must go to 1%"})
	put(appChannelMessage{TS: "1790000060.000100", Thread: "1790000000.000100", Name: "Bo", Text: "spec attached",
		Files: []appChannelFile{{ID: "F0SPEC01", Name: "spec.pdf", Path: "files/F0SPEC01-spec.pdf"}, {ID: "F0BOARD1", Name: "board.png", Path: "files/F0BOARD1-board.png"},
			{ID: "F0ZIP001", Name: "all.zip", Path: "files/F0ZIP001-all.zip"}}})
	put(appChannelMessage{TS: "1790000500.000100", Name: "Bo", Text: "A timer too"})
	for _, name := range []string{"F0SPEC01-spec.pdf", "F0BOARD1-board.png"} {
		os.WriteFile(filepath.Join(dir, "files", name), []byte("bytes"), 0o600)
	}
	os.WriteFile(filepath.Join(dir, "files", "F0ZIP001-all.zip"), []byte("PK\x03\x04\x14\x00\x00\x00\x08\x00"), 0o600)
	state := loadSlackIngestChannel("C0PRODLAMP")
	state.Name = "prod-lamp"
	state.Canvases = map[string]slackIngestCanvas{"F0CANVAS1": {Title: "Lamp spec", Updated: 1790000000, Path: "files/F0CANVAS1-Lamp_spec.html"}}
	saveSlackIngestChannel(state)
	os.WriteFile(filepath.Join(dir, "files", "F0CANVAS1-Lamp_spec.html"), []byte("<h1>Lamp</h1>"), 0o600)

	if err := appSlackMemoryPass("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	calls := fake.take()
	if len(calls) == 0 || calls[0].Method != "PUT" || calls[0].Path != "/v1/default/banks/orders-slack" {
		t.Fatalf("no bank first: %+v", calls)
	}
	var threads []map[string]any
	var files, texts []string
	for _, call := range calls[1:] {
		switch {
		case strings.HasSuffix(call.Path, "/memories"):
			data, _ := json.Marshal(call.JSON)
			var body struct {
				Items []map[string]any `json:"items"`
				Async bool             `json:"async"`
			}
			json.Unmarshal(data, &body)
			for _, item := range body.Items {
				if doc := item["document_id"].(string); strings.HasPrefix(doc, "slack-file:") || strings.HasPrefix(doc, "slack-canvas:") {
					if body.Async || item["strategy"] != "docs" {
						t.Errorf("a file's pages go in one call, as documents: %+v", item)
					}
					texts = append(texts, doc+" "+item["content"].(string))
				} else {
					if item["strategy"] != "slack" {
						t.Errorf("a thread's strategy: %+v", item)
					}
					threads = append(threads, item)
				}
			}
		case strings.HasSuffix(call.Path, "/files/retain"):
			meta := call.File.Request.(map[string]any)["files_metadata"].([]map[string]any)[0]
			files = append(files, call.File.Name+" "+meta["document_id"].(string))
		}
	}
	if len(threads) != 2 || threads[0]["document_id"] != "slack:C0PRODLAMP:1790000000.000100" ||
		!strings.Contains(threads[0]["content"].(string), "Anna: Dimming must go to 1%") || !strings.Contains(threads[0]["content"].(string), "Bo: spec attached") ||
		!strings.Contains(threads[0]["content"].(string), "#prod-lamp") {
		t.Fatalf("threads %+v", threads)
	}
	tags, _ := json.Marshal(threads[0]["tags"])
	if string(tags) != `["channel:C0PRODLAMP","label:lamp"]` {
		t.Errorf("tags %s", tags)
	}
	// The PDF, the picture and the canvas through the reader, a page an
	// item; nothing whole.
	sort.Strings(texts)
	if len(files) != 0 || len(texts) != 3 ||
		!strings.HasPrefix(texts[0], "slack-canvas:F0CANVAS1 `Lamp spec.html` (the Slack channel #prod-lamp):\n\n# Lamp") ||
		!strings.HasPrefix(texts[1], "slack-file:F0BOARD1 `board.png` (the Slack channel #prod-lamp):\n\nRead: page 1") ||
		!strings.HasPrefix(texts[2], "slack-file:F0SPEC01 `spec.pdf` (the Slack channel #prod-lamp):\n\nRead: page 1") {
		t.Errorf("files %q, pages %q", files, texts)
	}
	if !fileExists(filepath.Join(dir, "files", "F0BOARD1-board.png.pages", "0001.md")) || !fileExists(filepath.Join(dir, "files", "F0SPEC01-spec.pdf.pages", knowledgeReadName)) {
		t.Error("the pages aren't kept beside the file")
	}
	memory := loadAppSlackMemory("orders").Channels["C0PRODLAMP"]
	if memory.Total != 2 || memory.Waiting != 0 || memory.FilesIn != 2 || memory.Canvases != 1 || memory.Skipped != 1 {
		t.Fatalf("state %+v", memory)
	}
	words, done, _ := appSlackMemoryWords(mustLoadApp(t, "orders"), memory, appSlackMemoryState{})
	if !done || words != "2 of 2 conversations, 2 files, 1 canvas (1 file it can't read), all in memory" {
		t.Errorf("words %q %v", words, done)
	}

	// Nothing changed: nothing goes.
	if err := appSlackMemoryPass("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, call := range fake.take() {
		if call.Method != "GET" {
			t.Fatalf("again: %+v", call)
		}
	}

	// An edit, a deleted thread, and a new canvas version.
	time.Sleep(10 * time.Millisecond)
	put(appChannelMessage{TS: "1790000000.000100", Name: "Anna", Text: "Dimming must go to 0.5%", Edited: "1790000900.000000"})
	slackIngestDelete(dir, "1790000500.000100")
	state = loadSlackIngestChannel("C0PRODLAMP")
	state.Canvases["F0CANVAS1"] = slackIngestCanvas{Title: "Lamp spec", Updated: 1790001000, Path: "files/F0CANVAS1-Lamp_spec.html"}
	saveSlackIngestChannel(state)
	if err := appSlackMemoryPass("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	var did []string
	for _, call := range fake.take() {
		if call.Method != "GET" {
			did = append(did, call.Method+" "+strings.TrimPrefix(call.Path, "/v1/default/banks/orders-slack"))
		}
	}
	want := []string{"DELETE /documents/slack:C0PRODLAMP:day:" + appTSTime("1790000500.000100").UTC().Format("2006-01-02"), "POST /memories", "DELETE /documents/slack-canvas:F0CANVAS1", "POST /memories"}
	if strings.Join(did, ",") != strings.Join(want, ",") {
		t.Fatalf("after changes: %q", did)
	}
}

func TestSlackMemoryOffOrDown(t *testing.T) {
	fake := setupIngestMemory(t)
	appHindsightRunning = func(string) bool { return false }
	if err := appSlackMemoryPass("orders", time.Now()); err != nil || len(fake.take()) != 0 {
		t.Fatalf("down: %v", err)
	}
	config := mustLoadApp(t, "orders")
	config.Memory = "off"
	saveApp(config)
	appHindsightRunning = func(string) bool { return true }
	if err := appSlackMemoryPass("orders", time.Now()); err != nil || len(fake.take()) != 0 {
		t.Fatalf("off: %v", err)
	}
	if words, _, _ := appSlackMemoryWords(config, nil, appSlackMemoryState{}); !strings.Contains(words, "off") {
		t.Errorf("words %q", words)
	}
	if _, err := appSlackSearch(config, appSlackSearchRequest{Query: "x"}, false, nil); err == nil || !strings.Contains(err.Error(), "memory is off") {
		t.Errorf("search with memory off: %v", err)
	}
}

func TestSlackMemorySearch(t *testing.T) {
	fake := setupIngestMemory(t)
	config := mustLoadApp(t, "orders")
	config.SlackIngest = append(config.SlackIngest, appSlackIngest{Channel: "C0PRODHUB1", Name: "prod-hub", Label: "hub", From: "now", AddedBy: "U1", Added: time.Now()})
	saveApp(config)
	fake.answer["POST /memories/recall"] = `{"results":[{"text":"Dimming goes to 0.5%","mentioned_at":"2026-03-02T10:00:00Z","document_id":"slack:C0PRODLAMP:1.1",
		"metadata":{"channel":"C0PRODLAMP","channel_name":"prod-lamp","thread":"1790000000.000100"},"scores":{"final":0.9}}]}`
	fake.answer["POST /reflect"] = `{"text":"To 0.5%, said Anna in #prod-lamp."}`
	b := &appBroker{team: "orders"}
	post := func(path, body string) (int, string) {
		recorder := httptest.NewRecorder()
		b.slackIngestHandler(knowledgeFromProduction).ServeHTTP(recorder, httptest.NewRequest("POST", path, strings.NewReader(body)))
		return recorder.Code, recorder.Body.String()
	}
	code, body := post("/hi/slack/recall", `{"query":"how far does it dim?","labels":["lamp"]}`)
	if code != 200 || !strings.Contains(body, `"text":"Dimming goes to 0.5%"`) || !strings.Contains(body, `"channel_name":"prod-lamp"`) {
		t.Fatalf("recall: %d %s", code, body)
	}
	calls := fake.take()
	data, _ := json.Marshal(calls[0].JSON)
	if !strings.Contains(string(data), `"tags":["channel:C0PRODLAMP"]`) || !strings.Contains(string(data), `"tags_match":"any_strict"`) {
		t.Errorf("only the lamp channel: %s", data)
	}
	if code, body := post("/hi/slack/reflect", `{"query":"how far does it dim?"}`); code != 200 || !strings.Contains(body, "said Anna") {
		t.Fatalf("reflect: %d %s", code, body)
	}
	data, _ = json.Marshal(fake.take()[0].JSON)
	if !strings.Contains(string(data), `"tags":["channel:C0PRODHUB1","channel:C0PRODLAMP"]`) {
		t.Errorf("all the app's channels: %s", data)
	}
	if code, body := post("/hi/slack/recall", `{"query":"x","channels":["C0SECRET01"]}`); code != 400 || !strings.Contains(body, "none of the app's channels") {
		t.Errorf("another channel: %d %s", code, body)
	}
	// The lead's and the dev box's client.
	var out bytes.Buffer
	call := func(method, path string, body, out any) error {
		data, _ := json.Marshal(body)
		recorder := httptest.NewRecorder()
		b.slackIngestHandler(knowledgeFromProduction).ServeHTTP(recorder, httptest.NewRequest(method, path, bytes.NewReader(data)))
		return json.Unmarshal(recorder.Body.Bytes(), out)
	}
	if err := appSlackClient("hi app slack", []string{"recall", "how", "far?", "--channel", "prod-lamp"}, &out, call); err != nil ||
		!strings.Contains(out.String(), "- Dimming goes to 0.5%\n  (#prod-lamp, "+appTSTime("1790000000.000100").UTC().Format("2 Jan 2006 15:04")+" UTC)") {
		t.Fatalf("hi app slack recall: %v\n%s", err, out.String())
	}
	out.Reset()
	if err := appSlackClient("hi app slack", []string{"ask", "how far?"}, &out, call); err != nil || !strings.Contains(out.String(), "said Anna") {
		t.Fatalf("hi app slack ask: %v\n%s", err, out.String())
	}
}

func TestSlackIngestCanvases(t *testing.T) {
	setupIngestTest(t)
	slackIngestTestApps(t, "now")
	source := &fakeIngestSource{canvasList: []slackCanvasFile{{ID: "F0CANVAS1", Title: "OCR spec", URL: "https://files.slack.com/canvas", Updated: 1790000000}}}
	g := newSlackIngest(source, &bytes.Buffer{})
	g.sync(slackIngestSubs(""))
	g.catchUp("C0PRODLAMP", time.Now())
	state := loadSlackIngestChannel("C0PRODLAMP")
	canvas := state.Canvases["F0CANVAS1"]
	if canvas.Path != "files/F0CANVAS1-OCR_spec.html" || !fileExists(filepath.Join(slackIngestDir("C0PRODLAMP"), canvas.Path)) {
		t.Fatalf("canvas %+v", state.Canvases)
	}
	// A new version replaces the file.
	source.canvasList[0].Updated = 1790000100
	g.refreshCanvases("C0PRODLAMP")
	if loadSlackIngestChannel("C0PRODLAMP").Canvases["F0CANVAS1"].Updated != 1790000100 {
		t.Fatal("not refreshed")
	}
	views := appSlackIngestViews(mustLoadApp(t, "orders"))
	if len(views[0].Canvases) != 1 || views[0].Canvases[0].Title != "OCR spec" {
		t.Fatalf("views %+v", views[0].Canvases)
	}
	config := mustLoadApp(t, "orders")
	if path, name, ok := appSlackIngestFile(config, "F0CANVAS1", nil); !ok || name != "OCR_spec.html" || !fileExists(path) {
		t.Errorf("the app reads it: %q %q %v", path, name, ok)
	}
}

func TestSlackIngestEstimate(t *testing.T) {
	setupIngestAdd(t)
	savedHistory, savedPrice := appSlackEstimateHistory, appSlackModelPrice
	t.Cleanup(func() { appSlackEstimateHistory, appSlackModelPrice = savedHistory, savedPrice })
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	// 2,000 messages in the last 10 days, more before: a channel a year old.
	appSlackEstimateHistory = func(token, channel, oldest string) ([]slack.Message, bool, time.Time, error) {
		var messages []slack.Message
		for i := 0; i < 2000; i++ {
			message := ingestMessage(appSlackTS(now.Add(-time.Duration(i)*7*time.Minute)), "U1", strings.Repeat("x", 100))
			if i%10 == 0 {
				message.ReplyCount = 3
			}
			if i%50 == 0 {
				message.Files = []slack.File{{ID: "F1"}}
			}
			messages = append(messages, message)
		}
		return messages, true, now.Add(-365 * 24 * time.Hour), nil
	}
	appSlackModelPrice = func(model string) (float64, float64, bool) { return 0.3e-6, 2.5e-6, true }
	config := mustLoadApp(t, "orders")
	config.MemoryModel = "google/gemini-3.8-flash"
	saveApp(config)
	estimate, err := appSlackIngestEstimateFor(config, "C0PRODLAMP", "all", now)
	if err != nil {
		t.Fatal(err)
	}
	if !estimate.Sampled || estimate.Messages < 50000 || estimate.Minutes < 60 || estimate.USD <= 0 || estimate.Model != "google/gemini-3.8-flash" {
		t.Fatalf("%+v", estimate)
	}
	if !strings.Contains(estimate.Words, "The history has about ") || !strings.Contains(estimate.Words, "because Slack limits how fast hi can read") ||
		!strings.Contains(estimate.Words, "with google/gemini-3.8-flash") {
		t.Fatalf("words %q", estimate.Words)
	}
	// From the log, when hi has the history: no reading.
	dir := slackIngestDir("C0PRODLAMP")
	slackIngestPut(dir, appChannelMessage{TS: "1790000000.000100", Name: "Anna", Text: "one"})
	slackIngestPut(dir, appChannelMessage{TS: "1790000060.000100", Thread: "1790000000.000100", Name: "Bo", Text: "two"})
	slackIngestPut(dir, appChannelMessage{TS: "1790000100.000100", Name: "Bo", Text: "three"})
	slackIngestPut(dir, appChannelMessage{TS: "1790000200.000100", Name: "Bo", Text: "four"})
	state := loadSlackIngestChannel("C0PRODLAMP")
	state.From, state.Backfill = "0", slackIngestBackfill{To: "0", Done: true}
	saveSlackIngestChannel(state)
	estimate, err = appSlackIngestEstimateFor(config, "C0PRODLAMP", "all", now)
	if err != nil || !estimate.Logged || estimate.Messages != 4 || estimate.Conversations != 2 || estimate.Minutes != 0 ||
		!strings.Contains(estimate.Words, "hi has it already") {
		t.Fatalf("from the log: %+v %v", estimate, err)
	}
	// The command line says it first; --yes adds.
	var out bytes.Buffer
	if err := appSlackIngestCommand([]string{"orders", "add", "C0PRODLAMP", "--by", "U1", "--from", "all"}, &out); err != nil ||
		!strings.Contains(out.String(), "--yes") || len(mustLoadApp(t, "orders").SlackIngest) != 0 {
		t.Fatalf("without --yes: %v\n%s", err, out.String())
	}
	out.Reset()
	if err := appSlackIngestCommand([]string{"orders", "add", "C0PRODLAMP", "--by", "U1", "--from", "all", "--yes"}, &out); err != nil ||
		len(mustLoadApp(t, "orders").SlackIngest) != 1 {
		t.Fatalf("with --yes: %v\n%s", err, out.String())
	}
}

func TestSlackIngestPrivateForAPerson(t *testing.T) {
	fake := setupIngestMemory(t)
	config := mustLoadApp(t, "orders")
	config.SlackIngest = append(config.SlackIngest, appSlackIngest{Channel: "C0PRODHUB1", Name: "prod-hub", From: "now", AddedBy: "U1", Added: time.Now()})
	saveApp(config)
	for channel, private := range map[string]bool{"C0PRODLAMP": false, "C0PRODHUB1": true} {
		state := loadSlackIngestChannel(channel)
		state.Private = private
		saveSlackIngestChannel(state)
		dir := slackIngestDir(channel)
		os.MkdirAll(filepath.Join(dir, "files"), 0o700)
		slackIngestPut(dir, appChannelMessage{TS: appSlackTS(time.Now().Add(-time.Hour)), Name: "Anna", Text: "in " + channel,
			Files: []appChannelFile{{ID: "F0" + channel[2:], Name: "a.txt", Path: "files/F0" + channel[2:] + "-a.txt"}}})
		os.WriteFile(filepath.Join(dir, "files", "F0"+channel[2:]+"-a.txt"), []byte("x"), 0o600)
	}
	savedToken, savedMember, savedEmail := appServerSlackToken, appSlackIngestMember, appSlackUserByEmail
	appServerSlackToken = func() (string, error) { return "xoxb-server", nil }
	appSlackIngestMember = func(token, channel, user string) bool { return user == "U07INHUB01" && channel == "C0PRODHUB1" }
	appSlackUserByEmail = func(token, email string) (string, string) {
		return map[string]string{"in@example.com": "U07INHUB01", "out@example.com": "U07OUTSID1"}[email], ""
	}
	t.Cleanup(func() {
		appServerSlackToken, appSlackIngestMember, appSlackUserByEmail = savedToken, savedMember, savedEmail
	})
	b := &appBroker{team: "orders"}
	get := func(path, who string) (int, string) {
		request := httptest.NewRequest("GET", path, nil)
		if who != "" {
			request.Header.Set("X-Hi-For", who)
		}
		recorder := httptest.NewRecorder()
		b.slackIngestHandler(knowledgeFromProduction).ServeHTTP(recorder, request)
		return recorder.Code, recorder.Body.String()
	}
	if _, body := get("/hi/slack/channels", ""); !strings.Contains(body, "C0PRODHUB1") {
		t.Error("the app's own read lacks the private channel")
	}
	if _, body := get("/hi/slack/channels", "out@example.com"); strings.Contains(body, "C0PRODHUB1") || !strings.Contains(body, "C0PRODLAMP") {
		t.Errorf("someone not in it: %s", body)
	}
	if _, body := get("/hi/slack/channels", "in@example.com"); !strings.Contains(body, "C0PRODHUB1") {
		t.Errorf("someone in it: %s", body)
	}
	if code, _ := get("/hi/slack/messages?channel=C0PRODHUB1", "out@example.com"); code != 404 {
		t.Errorf("messages for someone not in it: %d", code)
	}
	if code, _ := get("/hi/slack/messages?channel=C0PRODHUB1&for=U07INHUB01", ""); code != 200 {
		t.Errorf("messages for someone in it, by ?for=: %d", code)
	}
	if code, _ := get("/hi/slack/files/F0PRODHUB1", "nobody@example.com"); code != 404 {
		t.Errorf("a file for someone Slack doesn't know: %d", code)
	}
	fake.answer["POST /memories/recall"] = `{"results":[]}`
	request := httptest.NewRequest("POST", "/hi/slack/recall", strings.NewReader(`{"query":"x"}`))
	request.Header.Set("X-Hi-For", "out@example.com")
	b.slackIngestHandler(knowledgeFromProduction).ServeHTTP(httptest.NewRecorder(), request)
	data, _ := json.Marshal(fake.take()[0].JSON)
	if !strings.Contains(string(data), `"tags":["channel:C0PRODLAMP"]`) {
		t.Errorf("recall for someone not in it: %s", data)
	}
}

func TestSlackMemoryLoneMessagesByDay(t *testing.T) {
	fake := setupIngestMemory(t)
	dir := slackIngestDir("C0PRODLAMP")
	day := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		slackIngestPut(dir, appChannelMessage{TS: appSlackTS(day.Add(time.Duration(i) * time.Hour)), Name: "Anna", Text: fmt.Sprintf("note %d", i)})
	}
	if err := appSlackMemoryPass("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	var docs []string
	for _, call := range fake.take() {
		if strings.HasSuffix(call.Path, "/memories") {
			data, _ := json.Marshal(call.JSON)
			var body struct{ Items []map[string]any }
			json.Unmarshal(data, &body)
			for _, item := range body.Items {
				docs = append(docs, item["document_id"].(string))
				if !strings.Contains(item["content"].(string), "note 0") || !strings.Contains(item["content"].(string), "note 4") {
					t.Errorf("one day's text: %q", item["content"])
				}
			}
		}
	}
	if strings.Join(docs, ",") != "slack:C0PRODLAMP:day:2026-03-02" {
		t.Fatalf("five lone messages of a day: %q", docs)
	}
}

func TestSlackStatusWords(t *testing.T) {
	now := time.Date(2026, 12, 1, 16, 0, 0, 0, time.Local)
	state := slackIngestChannel{Synced: now.Add(-5 * time.Minute)}
	if words, done, _ := appSlackSyncWords(state, true, now); !done || !strings.HasPrefix(words, "Up to date: read 1 Dec 15:55") {
		t.Errorf("synced: %q %v", words, done)
	}
	state.Backfill = slackIngestBackfill{To: "0", Reached: appSlackTS(now.AddDate(0, -2, 0))}
	if words, done, _ := appSlackSyncWords(state, true, now); done || !strings.Contains(words, "Reading the history") {
		t.Errorf("reading: %q %v", words, done)
	}
	state.Backfill.Done = true
	state.Synced = now.Add(-2 * time.Hour)
	if _, done, _ := appSlackSyncWords(state, true, now); done {
		t.Error("done two hours after the last read")
	}
	if words, done, _ := appSlackSyncWords(slackIngestChannel{}, true, now); done || !strings.HasPrefix(words, "Starting") {
		t.Errorf("new: %q", words)
	}
	if words, _, _ := appSlackSyncWords(slackIngestChannel{Gone: "@hi is not in the channel."}, true, now); words != "@hi is not in the channel." {
		t.Errorf("gone: %q", words)
	}
	config := appConfig{Name: "x"}
	memory := &appSlackMemoryChannel{Checked: now, Total: 3, Threads: map[string]string{"a": "", "b": "", "c": ""}}
	if words, done, _ := appSlackMemoryWords(config, memory, appSlackMemoryState{Queue: 4}); done || !strings.Contains(words, "Hindsight is still storing (4 tasks)") {
		t.Errorf("queue: %q %v", words, done)
	}
}

func TestSlackMemoryReadsHTMLWithoutExtension(t *testing.T) {
	fake := setupIngestMemory(t)
	dir := slackIngestDir("C0PRODLAMP")
	os.MkdirAll(filepath.Join(dir, "files"), 0o700)
	slackIngestPut(dir, appChannelMessage{TS: "1790000000.000100", Name: "Anna", Text: "the canvas",
		Files: []appChannelFile{{ID: "F0CANVAS2", Name: "OCR - Errors", Path: "files/F0CANVAS2-OCR_-_Errors"}}})
	os.WriteFile(filepath.Join(dir, "files", "F0CANVAS2-OCR_-_Errors"), []byte(`<div class="quip-canvas-content"><h1>OCR</h1><p>errors</p></div>`), 0o600)
	// Skipped by an older hi, read whole then.
	state := appSlackMemoryState{Bank: "orders-slack", Mission: appSlackMemoryDefault, Channels: map[string]*appSlackMemoryChannel{"C0PRODLAMP": {
		Threads: map[string]string{}, Files: map[string]string{"F0CANVAS2": appSlackSkipKind}, Read: time.Now().Add(time.Hour), Version: 1}}}
	saveAppSlackMemory("orders", state)
	fake.answer["GET /operations?limit=100&status=pending"] = `{"total":2,"operations":[{"operation_type":"batch_retain"},{"operation_type":"retain"}]}`
	if err := appSlackMemoryPass("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, call := range fake.take() {
		if call.File != nil {
			names = append(names, call.File.Name)
		}
		if data, _ := json.Marshal(call.JSON); strings.Contains(string(data), "slack-file:F0CANVAS2") {
			names = append(names, string(data))
		}
	}
	if len(names) != 1 || !strings.Contains(names[0], "`OCR - Errors` (the Slack channel #prod-lamp):\\n\\n# OCR\\n\\nerrors") {
		t.Fatalf("files %q", names)
	}
	after := loadAppSlackMemory("orders")
	if after.Channels["C0PRODLAMP"].Files["F0CANVAS2"] != "stored" || after.Channels["C0PRODLAMP"].Version != appSlackMemoryVersion || after.Queue != 2 {
		t.Fatalf("state %+v queue %d", after.Channels["C0PRODLAMP"], after.Queue)
	}
	// One channel by "channel".
	config := mustLoadApp(t, "orders")
	config.SlackIngest = append(config.SlackIngest, appSlackIngest{Channel: "C0PRODHUB1", Name: "prod-hub", From: "now", Added: time.Now()})
	saveApp(config)
	fake.answer["POST /memories/recall"] = `{"results":[]}`
	if _, err := appSlackSearch(config, appSlackSearchRequest{Query: "x", Channel: "prod-hub"}, false, nil); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(fake.take()[0].JSON)
	if !strings.Contains(string(data), `"tags":["channel:C0PRODHUB1"]`) {
		t.Errorf("one channel: %s", data)
	}
}

func TestSlackMemoryCostLabelsAndQueue(t *testing.T) {
	// Hindsight's calls, from the memory box at .200, are "memory".
	t.Setenv(boxWhoEnv, "lead")
	if who := boxCallWhoFrom("10.89.4.200:51234"); who != "memory" {
		t.Errorf("from the memory box: %q", who)
	}
	if who := boxCallWhoFrom("10.89.4.2:51234"); who != "lead" {
		t.Errorf("from the lead: %q", who)
	}
	// Consolidation is background: the memory is done without it.
	fake := setupIngestMemory(t)
	fake.answer["GET /operations?limit=100&status=processing"] = `{"total":2,"operations":[{"operation_type":"consolidation"},{"operation_type":"batch_retain"}]}`
	fake.answer["GET /operations?limit=100&status=pending"] = `{"total":0,"operations":[]}`
	storing, background, err := appHindsightQueue("orders", "orders-slack")
	if err != nil || storing != 1 || background != 1 {
		t.Fatalf("queue %d %d %v", storing, background, err)
	}
	memory := &appSlackMemoryChannel{Checked: time.Now(), Total: 1, Threads: map[string]string{"a": ""}}
	words, done, _ := appSlackMemoryWords(appConfig{Name: "x"}, memory, appSlackMemoryState{Background: 1})
	if !done || !strings.Contains(words, "builds its summaries in the background") {
		t.Errorf("background: %q %v", words, done)
	}
	// What the app's memory cost so far is the estimate's rate.
	month := time.Now().UTC().Format("2006-01")
	saveAppSlackMemory("orders", appSlackMemoryState{Units: map[string]int{month: 100}})
	m := modelMonth{Month: month, Rows: []modelRow{{Who: "memory", Model: "google/gemini-3.8-flash", Calls: 50, USD: 3}, {Who: "slack-memory", Calls: 10, USD: 1}, {Who: "lead", Calls: 5, USD: 9}}}
	data, _ := json.Marshal(m)
	os.MkdirAll(filepath.Dir(appSpendMonthPath("orders", month)), 0o700)
	if err := os.WriteFile(appSpendMonthPath("orders", month), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if rate, ok := appSlackMeasuredRate("orders"); !ok || rate != 0.04 {
		t.Fatalf("rate %v %v", rate, ok)
	}
}

func TestSlackChannelCosts(t *testing.T) {
	setupIngestMemory(t)
	config := mustLoadApp(t, "orders")
	config.SlackIngest = append(config.SlackIngest, appSlackIngest{Channel: "C0PRODHUB1", Name: "prod-hub", From: "now", Added: time.Now()})
	saveApp(config)
	now := time.Now().UTC()
	month, last := now.Format("2006-01"), appWebMonthStart(now).AddDate(0, -1, 0).Format("2006-01") // from the 1st: a month before the 31st can be the same month
	saveAppSlackMemory("orders", appSlackMemoryState{Units: map[string]int{month: 40, last: 10},
		Channels: map[string]*appSlackMemoryChannel{
			"C0PRODLAMP": {Units: map[string]int{month: 30, last: 10}},
			"C0PRODHUB1": {Units: map[string]int{month: 10}},
		}})
	for m, usd := range map[string]float64{month: 4, last: 1} {
		data, _ := json.Marshal(modelMonth{Month: m, Rows: []modelRow{{Who: "memory", Calls: 9, USD: usd}, {Who: "lead", Calls: 1, USD: 50}}})
		os.MkdirAll(filepath.Dir(appSpendMonthPath("orders", m)), 0o700)
		os.WriteFile(appSpendMonthPath("orders", m), data, 0o600)
	}
	costs := appSlackChannelCosts(config, now)
	if len(costs) != 2 || costs[0].ID != "C0PRODLAMP" || costs[0].Month != 3 || costs[0].Total != 4 || costs[0].Units != 40 ||
		costs[1].Month != 1 || costs[1].Total != 1 {
		t.Fatalf("costs %+v", costs)
	}
	views := appSlackIngestViews(config)
	if !views[0].Counted || views[0].CostMonth != 3 {
		t.Fatalf("view %+v", views[0])
	}
}

// A CAD model or firmware looks like text by its first bytes but isn't
// read; a text file over 512 KB isn't either. Such a file an older hi put
// in the bank comes out of it, once.
// Since hi 2.6.446 the reader reads a STEP model (its header and parts);
// firmware, logs and dumps stay out.
func TestSlackMemoryReadsCADLeavesOutFirmwareAndDumps(t *testing.T) {
	fake := setupIngestMemory(t)
	dir := slackIngestDir("C0PRODLAMP")
	os.MkdirAll(filepath.Join(dir, "files"), 0o700)
	files := []appChannelFile{
		{ID: "F0STEP001", Name: "Bracket.step", Path: "files/F0STEP001-Bracket.step"},
		{ID: "F0HEX0001", Name: "fw.hex", Path: "files/F0HEX0001-fw.hex"},
		{ID: "F0BIGCSV1", Name: "dump.csv", Path: "files/F0BIGCSV1-dump.csv"},
		{ID: "F0LOG0001", Name: "run.log", Path: "files/F0LOG0001-run.log"},
		{ID: "F0NOTES01", Name: "notes.md", Path: "files/F0NOTES01-notes.md"},
	}
	slackIngestPut(dir, appChannelMessage{TS: "1790000000.000100", Name: "Anna", Text: "files", Files: files})
	write := func(path, text string) { os.WriteFile(filepath.Join(dir, path), []byte(text), 0o600) }
	write(files[0].Path, "ISO-10303-21;\nHEADER;\nFILE_DESCRIPTION(('bracket'),'2;1');\n")
	write(files[1].Path, ":10010000214601360121470136007EFE09D2190140\n")
	write(files[2].Path, strings.Repeat("a,b,c\n", 100_000))
	write(files[3].Path, "started\n")
	write(files[4].Path, "# Notes\nDimming to 1%.\n")
	// The CAD model and the firmware went in with an older hi.
	saveAppSlackMemory("orders", appSlackMemoryState{Bank: "orders-slack", Mission: appSlackMemoryDefault, Channels: map[string]*appSlackMemoryChannel{"C0PRODLAMP": {
		Threads: map[string]string{}, Files: map[string]string{"F0STEP001": "stored", "F0HEX0001": "stored"}, Read: time.Now().Add(time.Hour), Version: 2}}})
	if err := appSlackMemoryPass("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	var deleted, given []string
	for _, call := range fake.take() {
		switch {
		case call.Method == "DELETE":
			deleted = append(deleted, strings.TrimPrefix(call.Path, "/v1/default/banks/orders-slack/documents/"))
		case call.File != nil:
			given = append(given, call.File.Name)
		case strings.HasSuffix(call.Path, "/memories"):
			data, _ := json.Marshal(call.JSON)
			var body struct {
				Items []struct {
					Doc string `json:"document_id"`
				} `json:"items"`
			}
			json.Unmarshal(data, &body)
			for _, item := range body.Items {
				if strings.HasPrefix(item.Doc, "slack-file:") {
					given = append(given, item.Doc)
				}
			}
		}
	}
	sort.Strings(deleted)
	// The STEP model as an older hi stored it goes, and the reader's
	// pages come in its place.
	if strings.Join(deleted, ",") != "slack-file:F0HEX0001,slack-file:F0STEP001,slack-file:F0STEP001" {
		t.Errorf("taken out %q", deleted)
	}
	sort.Strings(given)
	if strings.Join(given, ",") != "slack-file:F0NOTES01,slack-file:F0STEP001" {
		t.Errorf("given %q", given)
	}
	after := loadAppSlackMemory("orders").Channels["C0PRODLAMP"]
	if after.Files["F0STEP001"] != "stored" || after.Paged["F0STEP001"].Pages != 1 || after.Files["F0HEX0001"] != appSlackSkipKind || after.Files["F0LOG0001"] != appSlackSkipKind ||
		after.Files["F0BIGCSV1"] != "skip: text larger than 512 KB" || after.Files["F0NOTES01"] != "stored" || after.Version != appSlackMemoryVersion {
		t.Fatalf("state %+v", after)
	}
	// Once: the next pass takes nothing out.
	slackIngestPut(dir, appChannelMessage{TS: "1790000100.000100", Name: "Bo", Text: "more"})
	if err := appSlackMemoryPass("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, call := range fake.take() {
		if call.Method == "DELETE" {
			t.Errorf("again: %s", call.Path)
		}
	}
}

// The estimate counts a file by its kind and size: a CAD model not at
// all, a big PDF by the text in it, and names the files that cost most.
func TestSlackIngestEstimateBySize(t *testing.T) {
	setupIngestMemory(t)
	saved := appSlackModelPrice
	t.Cleanup(func() { appSlackModelPrice = saved })
	appSlackModelPrice = func(model string) (float64, float64, bool) { return 1.5e-6, 7.5e-6, true }
	dir := slackIngestDir("C0PRODLAMP")
	slackIngestPut(dir, appChannelMessage{TS: "1790000000.000100", Name: "Anna", Text: "the report", Files: []appChannelFile{
		{ID: "F1", Name: "Bracket.step", Size: 4 << 20}, {ID: "F2", Name: "IEC report.pdf", Size: 10 << 20}, {ID: "F3", Name: "board.png", Size: 300 << 10}}})
	slackIngestPut(dir, appChannelMessage{TS: "1790000060.000100", Thread: "1790000000.000100", Name: "Bo", Text: "thanks"})
	state := loadSlackIngestChannel("C0PRODLAMP")
	state.From, state.Backfill = "0", slackIngestBackfill{To: "0", Done: true}
	saveSlackIngestChannel(state)
	estimate, err := appSlackIngestEstimateFor(mustLoadApp(t, "orders"), "C0PRODLAMP", "all", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	// The PDF: 3% of 10 MB is about 315,000 characters, 126 chunks.
	if estimate.Files != 3 || estimate.Skipped != 1 || estimate.Chunks != 1+126+1 || len(estimate.Costly) != 1 || estimate.Costly[0].Name != "IEC report.pdf" {
		t.Fatalf("%+v", estimate)
	}
	if estimate.USD < 2 || estimate.USD > 3 {
		t.Errorf("usd %v", estimate.USD)
	}
	for _, want := range []string{"leaves out 1 of the files", "such as CAD models", "IEC report.pdf (about $2.5", "in about 153 model calls"} {
		if !strings.Contains(estimate.Words, want) {
			t.Errorf("no %q in %q", want, estimate.Words)
		}
	}
}

// A spend incident says what "memory" and "slack-memory" are, and what
// the memory was given lately, so no one reads "memory" as the lead's.
func TestSpendIncidentSaysWhatTheMemoryReads(t *testing.T) {
	setupIngestMemory(t)
	slackIngestTestApps(t, "90d")
	if got := watchSpendSource(apiSpendSource{Who: "memory", Via: "openrouter", Model: "google/gemini-4-hydrogen"}); got !=
		"memory (the app's Hindsight: what it reads from the Slack channels the app records, and the lead's own memory), on OpenRouter, google/gemini-4-hydrogen" {
		t.Errorf("source %q", got)
	}
	now := time.Now()
	saveAppSlackMemory("orders", appSlackMemoryState{Channels: map[string]*appSlackMemoryChannel{"C0PRODLAMP": {Waiting: 12}}})
	words := appMemoryWorkWords("orders", now)
	if !strings.Contains(words, "#prod-lamp was added at "+now.UTC().Format("2006-01-02")) || !strings.Contains(words, "with the last 90 days, which it reads once") ||
		!strings.Contains(words, "12 conversations and files from Slack wait for it") || !strings.HasSuffix(words, "hi app knowledge orders shows each channel.") {
		t.Errorf("words %q", words)
	}
	if words := appMemoryWorkWords("orders", now.Add(25*time.Hour)); strings.Contains(words, "added") {
		t.Errorf("a day later %q", words)
	}
	if words := appMemoryWorkWords("payments", now); words != "" {
		t.Errorf("nothing given %q", words)
	}
}

// A memory error without detail says what the box answered, not <nil>.
func TestAppHindsightErrorWords(t *testing.T) {
	saved := appHindsightCall
	t.Cleanup(func() { appHindsightCall = saved })
	for body, want := range map[string]string{
		"Internal Server Error":         "memories: Internal Server Error",
		`{"detail":"Embedding failed"}`: "memories: Embedding failed",
		"":                              "memories: Internal Server Error",
	} {
		appHindsightCall = func(string, appHindsightRequest) (int, []byte, error) { return 500, []byte(body), nil }
		err := appHindsightDo("payments", appHindsightRequest{Method: "POST", Path: "/v1/default/banks/x/memories"}, nil)
		if err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%q: %v", body, err)
		}
	}
}
