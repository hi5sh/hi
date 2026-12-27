package cli

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// What an outside look at the chat found (2026-12-27), each as its test.

func chatWorkbook(sheet string) []byte {
	var made bytes.Buffer
	z := zip.NewWriter(&made)
	for name, data := range map[string]string{
		"xl/workbook.xml":            `<workbook xmlns:r="r"><sheets><sheet name="S" r:id="a"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="a" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml":   `<worksheet><sheetData>` + sheet + `</sheetData></worksheet>`,
	} {
		part, _ := z.Create(name)
		io.WriteString(part, data)
	}
	z.Close()
	return made.Bytes()
}

func TestChatTinyFileFillsNoMemory(t *testing.T) {
	if text, err := chatOfficeText("xlsx", chatWorkbook(`<row><c r="A1"><v>7</v></c><c r="C1"><v>9</v></c></row>`)); err != nil || !strings.Contains(text, "9") {
		t.Fatalf("%q %v", text, err)
	}
	for name, sheet := range map[string]string{
		"one cell far to the right": `<row><c r="ZZZZZZZ1"><v>1</v></c></row>`,
		"many rows, each wide":      strings.Repeat(`<row><c r="XFD1"><v>1</v></c></row>`, 1000),
		"one wide row, many short":  `<row><c r="XFD1"><v>1</v></c></row>` + strings.Repeat(`<row><c r="A1"><v>1</v></c></row>`, 1000),
	} {
		start := time.Now()
		if _, err := chatOfficeText("xlsx", chatWorkbook(sheet)); err == nil {
			t.Errorf("%s is read", name)
		}
		if took := time.Since(start); took > 10*time.Second {
			t.Errorf("%s took %s", name, took)
		}
	}
}

// Many calls at once don't pass a limit that each alone is under, and one
// person's calls have an end.
func TestChatManyCallsAtOnce(t *testing.T) {
	w := newChatWorld(t)
	go_ := make(chan struct{})
	w.answers(func(_ map[string]any, rw http.ResponseWriter, _ *http.Request) {
		<-go_
		chatStream(rw, 5, "expensive")
	})
	c := w.opened("U0ANNA0001")
	var made struct {
		Key string `json:"key"`
	}
	if err := c.call(t.Context(), http.MethodPost, "/api/keys", map[string]any{"name": "x", "most": 0.1}, &made); err != nil {
		t.Fatal(err)
	}
	statuses := map[int]int{}
	var mu sync.Mutex
	var all sync.WaitGroup
	for range 30 {
		all.Go(func() {
			status, _ := w.api(made.Key, "/v1/chat/completions", map[string]any{"model": chatTestModel, "messages": []any{map[string]any{"role": "user", "content": "x"}}})
			mu.Lock()
			statuses[status]++
			mu.Unlock()
		})
	}
	chatEventually(t, "the others are refused", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return statuses[http.StatusPaymentRequired]+statuses[http.StatusTooManyRequests] >= 25
	})
	close(go_)
	all.Wait()
	if statuses[http.StatusOK] > 4 || statuses[http.StatusOK] == 0 {
		t.Errorf("%v", statuses)
	}
	chatHeld.Lock()
	defer chatHeld.Unlock()
	if len(chatHeld.usd) != 0 || len(chatHeld.calls) != 0 {
		t.Errorf("something is held yet: %v %v", chatHeld.usd, chatHeld.calls)
	}
	for range chatCallsMost {
		chatHeld.calls["busy"]++
	}
	chatHeld.Unlock()
	_, err := chatHold(chatConfig{}, "busy", nil, chatModel{via: chatViaOwn}, nil, time.Now())
	chatHeld.Lock()
	delete(chatHeld.calls, "busy")
	if err != errChatBusy {
		t.Error(err)
	}
}

func TestChatKeyFetchesNothing(t *testing.T) {
	part := func(part map[string]any) any {
		return []any{map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "x"}, part}}}
	}
	for _, bad := range []map[string]any{
		{"type": "image_url", "image_url": map[string]any{"url": "http://169.254.169.254/x"}},
		{"type": "image_url", "image_url": "http://169.254.169.254/x"},
		{"type": "video_url", "video_url": map[string]any{"url": "data:x"}},
		{"type": "file", "file": map[string]any{"file_data": "https://example.com/x.pdf"}},
	} {
		if chatPartsAreHere(part(bad)) {
			t.Errorf("%v is sent on", bad)
		}
	}
	if !chatPartsAreHere(part(map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64,AA=="}})) {
		t.Error("a picture in the request is refused")
	}
	texts := strings.Join(chatTextsIn([]any{map[string]any{"content": "data: secret"}, map[string]any{"image_url": map[string]any{"url": "data:image/png;base64,PICTURE"}}, map[string]any{"function": map[string]any{"description": "in a tool"}}}), "\n")
	if !strings.Contains(texts, "data: secret") || !strings.Contains(texts, "in a tool") || strings.Contains(texts, "PICTURE") {
		t.Errorf("%q", texts)
	}
}

func TestChatRoom(t *testing.T) {
	w := newChatWorld(t)
	anna := w.opened("U0ANNA0001").person
	chatRoom.Lock()
	chatRoom.of[chatPersonDir("full")] = chatRoomOf{chatQuota - 10, time.Now()}
	chatRoom.Unlock()
	if !chatHasRoom("full", 10) {
		t.Error("the last bytes are refused")
	}
	// Past it the files are counted, so what was deleted meanwhile helps.
	if !chatHasRoom("full", 1) {
		t.Error("nothing is there, and it is full")
	}
	box := append([]byte{chatBoxVersion}, make([]byte, 40)...)
	most := chatKinds["settings"].count
	for i := range most {
		if _, err := chatPutItem(anna, "settings", "settings"+strings.Repeat("x", i+1), box, ""); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := chatPutItem(anna, "settings", "onemore0001", box, ""); err != errChatFull {
		t.Error(err)
	}
}

// What an own model said goes to a company with no word that a rule stops.
func TestChatRuleCleansWhatNobodyWrote(t *testing.T) {
	config := chatConfig{Rules: []chatRule{{Name: "Projects", Words: []string{"Aurora"}, Stop: true}, {Name: "Asks", Words: []string{"Borealis"}}}}
	got := chatCleaned(config, "The aurora Aurora plan, Borealis, auroras")
	if strings.Count(got, "[removed by a rule]") != 2 || !strings.Contains(got, "Borealis, auroras") {
		t.Errorf("%q", got)
	}
}

// A link that someone else sent doesn't sign its reader in as them.
func TestChatTicketOfAnother(t *testing.T) {
	w := newChatWorld(t)
	c := w.opened("U0ANNA0001")
	ticket, err := chatNewTicket("U0BOB00001")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.call(t.Context(), http.MethodPost, "/api/ticket", map[string]any{"ticket": ticket}, nil); chatStatus(err) != http.StatusConflict {
		t.Fatal(err)
	}
	if got := chatTicketOf(ticket); got != "U0BOB00001" {
		t.Error("it is spent:", got)
	}
}

// A job that waits for its model leaves its place, and another one's runs.
func TestChatWaitingJobLeavesItsPlace(t *testing.T) {
	newEndpointTest(t)
	w := newChatWorld(t)
	models := loadServerModels()
	models.Endpoints[0].URL = "http://127.0.0.1:1/v1"
	if err := saveServerModels(models); err != nil {
		t.Fatal(err)
	}
	c := w.opened("U0ANNA0001")
	for range chatJobsOfOne {
		w.job(c, map[string]any{"model": "own:dgx/qwen4-35b-a3b"})
	}
	w.s.startJobs(t.Context(), time.Now())
	chatEventually(t, "they wait", func() bool {
		w.s.jobs.mu.Lock()
		defer w.s.jobs.mu.Unlock()
		return len(w.s.jobs.stop) == 0
	})
	id := w.job(c, nil)
	w.s.startJobs(t.Context(), time.Now())
	if job := w.ended(c, id, 1); job.Runs[0].State != "done" {
		t.Errorf("%+v", job.Runs)
	}
	for _, job := range w.s.jobs.list(c.person) {
		if job.ID != id && (len(job.Runs) != 1 || job.Runs[0].State != "waiting") {
			t.Errorf("%+v", job.Runs)
		}
	}
	// It tries again when it is time, and its person may lose access first.
	w.slack.mu.Lock()
	w.slack.gone["U0ANNA0001"] = true
	w.slack.mu.Unlock()
	w.s.door.forget()
	w.s.startJobs(context.Background(), time.Now().Add(chatJobAgain+time.Second))
	chatEventually(t, "they end", func() bool {
		for _, job := range w.s.jobs.list(c.person) {
			if job.ID != id && job.Runs[0].State != "failed" {
				return false
			}
		}
		return true
	})
	w.s.jobs.all.Wait() // the last words to Slack
	if data, _ := json.Marshal(w.models.asked); strings.Count(string(data), "XYLOPHONE") != 1 {
		t.Errorf("%s", data)
	}
}

// While OpenRouter is away the org's own models answer at once, and an old
// list of models does until the new one is here.
func TestChatCatalogOutage(t *testing.T) {
	w := newChatWorld(t)
	if list, err := chatCatalog(t.Context()); err != nil || len(list) != 2 {
		t.Fatal(list, err)
	}
	chatCatalogCache.Lock()
	chatCatalogCache.at = time.Now().Add(-2 * modelListsFor)
	chatCatalogCache.Unlock()
	w.models.Close()
	for range 2 {
		if list, err := chatCatalog(t.Context()); err != nil || len(list) != 2 {
			t.Error(list, err)
		}
	}
	saved := chatOpenRouterURL
	defer func() { chatOpenRouterURL = saved }()
	tries := 0
	away := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		tries++
		rw.WriteHeader(http.StatusBadGateway)
	}))
	defer away.Close()
	chatOpenRouterURL = func() string { return away.URL }
	for range 3 {
		if _, err := chatCatalog(t.Context()); err == nil {
			t.Error("a list from nowhere")
		}
	}
	if tries != 1 {
		t.Errorf("it was asked %d times in a minute", tries)
	}
}

// A key that OpenRouter refuses is found before someone's first question.
func TestChatRefusedKey(t *testing.T) {
	newChatWorld(t)
	saved := chatOpenRouterURL
	defer func() { chatOpenRouterURL = saved }()
	asked := 0
	refuses := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		asked++
		rw.WriteHeader(http.StatusUnauthorized)
	}))
	defer refuses.Close()
	chatOpenRouterURL = func() string { return refuses.URL }
	for range 2 {
		if err := chatKeyWorks(t.Context(), chatConfig{}); err == nil || !strings.Contains(err.Error(), "refuses the key") {
			t.Error(err)
		}
	}
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
}
