package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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

// endpointTest is a server with the endpoint dgx (its key in the vault as
// shared/local-inference) at a fake gateway, and a fake OpenRouter.
type endpointTest struct {
	mu         sync.Mutex
	gateway    *httptest.Server
	openrouter *httptest.Server
	gotGate    []map[string]any
	gotKeys    []string
	gotOR      []map[string]any
	answer     func(w http.ResponseWriter, body map[string]any) // the gateway's
	told       []string
}

func newEndpointTest(t *testing.T) *endpointTest {
	t.Helper()
	setupServerModelsTest(t)
	vaultTest(t)
	initVault(vaultSlotFile)
	vaultSharedTestApp(t, "payments")
	if err := vaultSharedCommand([]string{"set", "local-inference"}, strings.NewReader("sk-farm-1\n"), io.Discard); err != nil {
		t.Fatal(err)
	}
	et := &endpointTest{}
	et.answer = func(w http.ResponseWriter, body map[string]any) {
		io.WriteString(w, `{"model":"qwen4-35b-a3b","choices":[{"message":{"content":"Read: the page"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1800,"completion_tokens":900,"total_tokens":2700}}`)
	}
	et.gateway = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		et.mu.Lock()
		et.gotGate = append(et.gotGate, body)
		et.gotKeys = append(et.gotKeys, r.Header.Get("Authorization"))
		answer := et.answer
		et.mu.Unlock()
		answer(w, body)
	}))
	t.Cleanup(et.gateway.Close)
	et.openrouter = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		et.mu.Lock()
		et.gotOR = append(et.gotOR, body)
		et.mu.Unlock()
		io.WriteString(w, `{"model":"qwen/qwen4-35b-a3b","provider":"DeepInfra","choices":[{"message":{"content":"Read on OpenRouter"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1800,"completion_tokens":900,"total_tokens":2700,"cost":0.0006}}`)
	}))
	t.Cleanup(et.openrouter.Close)
	// OpenRouter's list, for names and the model each one is.
	savedList := openRouterModelChoices
	openRouterModelChoices = func() ([]modelChoice, error) {
		return []modelChoice{{ID: "qwen/qwen4-35b-a3b"}, {ID: "z-ai/glm-5.3-flash"}, {ID: "openai/text-embedding-3"}}, nil
	}
	t.Cleanup(func() { openRouterModelChoices = savedList })
	root := t.TempDir()
	savedRoot, savedWaits, savedTell, savedPoll := endpointStateRoot, endpointRetryWaits, endpointTell, endpointPoll
	endpointStateRoot = func() string { return root }
	endpointRetryWaits = []time.Duration{time.Millisecond, time.Millisecond}
	endpointPoll = 5 * time.Millisecond
	endpointTell = func(text string) {
		et.mu.Lock()
		defer et.mu.Unlock()
		et.told = append(et.told, text)
	}
	t.Cleanup(func() {
		endpointStateRoot, endpointRetryWaits, endpointTell, endpointPoll = savedRoot, savedWaits, savedTell, savedPoll
	})
	models := loadServerModels()
	models.Endpoints = []serverEndpoint{{Name: "dgx", URL: et.gateway.URL + "/v1", Shared: "local-inference", AtOnce: 2,
		Models: []serverEndpointModel{{ID: "qwen4-35b-a3b", Is: "qwen/qwen4-35b-a3b", Pictures: true}}}}
	if err := saveServerModels(models); err != nil {
		t.Fatal(err)
	}
	return et
}

func (et *endpointTest) call(t *testing.T, slot string, body string) (int, string, string) {
	t.Helper()
	proxy := newAppModelsProxy("payments", et.openrouter.URL, slot)
	request := httptest.NewRequest("POST", "http://hi/api/v1/chat/completions", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	answer := httptest.NewRecorder()
	proxy.ServeHTTP(answer, request)
	return answer.Code, answer.Header().Get(endpointHeader), answer.Body.String()
}

func appCallsLog(t *testing.T) string {
	t.Helper()
	data, _ := os.ReadFile(appCallsLogPath("payments", time.Now()))
	return string(data)
}

// A call for dgx/<model> goes to the endpoint, with its key and its own
// name for the model, thinking as reasoning.effort, nothing only
// OpenRouter takes; it costs nothing, and the spend log says where it ran.
func TestEndpointCallGoesToTheEndpoint(t *testing.T) {
	et := newEndpointTest(t)
	code, via, body := et.call(t, appSlotProduction, `{"model":"dgx/qwen4-35b-a3b","reasoning_effort":"high","provider":{"only":["deepinfra"]},"usage":{"include":true},"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || via != "dgx" || !strings.Contains(body, "Read: the page") {
		t.Fatalf("%d %q %s", code, via, body)
	}
	got := et.gotGate[0]
	if got["model"] != "qwen4-35b-a3b" || got["provider"] != nil || got["usage"] != nil || got["reasoning_effort"] != nil ||
		got["reasoning"].(map[string]any)["effort"] != "high" || et.gotKeys[0] != "Bearer sk-farm-1" || len(et.gotOR) != 0 {
		t.Fatalf("sent %v with %q; OpenRouter got %v", got, et.gotKeys, et.gotOR)
	}
	log := appCallsLog(t)
	if !strings.Contains(log, `"via":"dgx"`) || !strings.Contains(log, `"model":"dgx/qwen4-35b-a3b"`) || strings.Contains(log, `"usd"`) || strings.Contains(log, "sk-farm") {
		t.Fatal(log)
	}
	// Another model goes to OpenRouter as it came.
	if code, via, _ := et.call(t, appSlotProduction, `{"model":"qwen/qwen4-35b-a3b","messages":[]}`); code != 200 || via != "" || len(et.gotOR) != 1 || len(et.gotGate) != 1 {
		t.Fatalf("%d %q %v", code, via, et.gotOR)
	}
	// Thinking off, for an endpoint: chat_template_kwargs as well.
	et.call(t, appSlotProduction, `{"model":"dgx/qwen4-35b-a3b","reasoning":{"effort":"none"},"messages":[]}`)
	if got := et.gotGate[1]; got["reasoning"] != nil || got["chat_template_kwargs"].(map[string]any)["enable_thinking"] != false {
		t.Fatalf("%v", got)
	}
}

// Down: a refused connection, or a 5xx three times, sends the call to the
// OpenRouter model it is; the endpoint is skipped for two minutes; the
// ops channel hears it once, and once when it's back. A 4xx is the
// caller's: no failover; a 401 is marked on the admin page.
func TestEndpointFailsOverWhenDown(t *testing.T) {
	et := newEndpointTest(t)
	et.answer = func(w http.ResponseWriter, body map[string]any) {
		http.Error(w, "upstream overloaded", http.StatusServiceUnavailable)
	}
	code, via, body := et.call(t, appSlotProduction, `{"model":"dgx/qwen4-35b-a3b","messages":[]}`)
	if code != 200 || via != "openrouter" || !strings.Contains(body, "Read on OpenRouter") || len(et.gotGate) != 3 {
		t.Fatalf("%d %q %s after %d tries", code, via, body, len(et.gotGate))
	}
	if et.gotOR[0]["model"] != "qwen/qwen4-35b-a3b" || et.gotOR[0]["provider"] != nil {
		t.Fatalf("%v", et.gotOR[0])
	}
	// Down, but the ops channel doesn't hear a moment's outage.
	state := loadEndpointState("dgx")
	if !state.DownUntil.After(time.Now().Add(time.Minute)) || !strings.Contains(state.Error, "503") || len(et.told) != 0 {
		t.Fatalf("%+v %q", state, et.told)
	}
	// Marked down: straight to OpenRouter, the gateway not asked.
	et.call(t, appSlotProduction, `{"model":"dgx/qwen4-35b-a3b","messages":[]}`)
	if len(et.gotGate) != 3 || len(et.gotOR) != 2 || len(et.told) != 0 {
		t.Fatalf("gateway %d, OpenRouter %d, told %q", len(et.gotGate), len(et.gotOR), et.told)
	}
	// Still down when tried again: not yet ten minutes, still quiet.
	again := func() {
		updateEndpointState("dgx", func(s *endpointState) { s.DownUntil = time.Now().Add(-time.Second) })
		et.call(t, appSlotProduction, `{"model":"dgx/qwen4-35b-a3b","messages":[]}`)
	}
	again()
	if len(et.told) != 0 || len(et.gotGate) != 6 {
		t.Fatalf("told %q after %d tries", et.told, len(et.gotGate))
	}
	// Every try failing for ten minutes: told once.
	updateEndpointState("dgx", func(s *endpointState) { s.DownSince = time.Now().Add(-11 * time.Minute) })
	again()
	again()
	if len(et.told) != 1 || !strings.Contains(et.told[0], "dgx has been down since") || !strings.Contains(et.told[0], "503") {
		t.Fatalf("%q", et.told)
	}
	// Two minutes on, it is tried again, and it's back.
	updateEndpointState("dgx", func(s *endpointState) { s.DownUntil = time.Now().Add(-time.Second) })
	et.answer = func(w http.ResponseWriter, body map[string]any) {
		io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
	}
	if _, via, _ := et.call(t, appSlotProduction, `{"model":"dgx/qwen4-35b-a3b","messages":[]}`); via != "dgx" || len(et.told) != 2 || !strings.Contains(et.told[1], "dgx is back") {
		t.Fatalf("%q %q", via, et.told)
	}
	// A wrong key isn't down: the call fails, and the state says so.
	et.answer = func(w http.ResponseWriter, body map[string]any) {
		http.Error(w, `{"error":"bad key"}`, http.StatusUnauthorized)
	}
	if code, via, _ := et.call(t, appSlotProduction, `{"model":"dgx/qwen4-35b-a3b","messages":[]}`); code != 401 || via != "dgx" || len(et.gotOR) != 5 {
		t.Fatalf("%d %q", code, via)
	}
	view := adminEndpointsView(loadServerModels(), time.Now())
	if len(view) != 1 || !view[0].KeyRefused || view[0].Down || view[0].NoKey {
		t.Fatalf("%+v", view)
	}
	// Closed: refused connections.
	et.gateway.Close()
	if code, via, _ := et.call(t, appSlotProduction, `{"model":"dgx/qwen4-35b-a3b","messages":[]}`); code != 200 || via != "openrouter" {
		t.Fatalf("%d %q", code, via)
	}
	if state := loadEndpointState("dgx"); state.Error != "it refuses connections" {
		t.Fatalf("%+v", state)
	}
}

// A page the Pages part reads on the endpoint fails over to the part's
// own OpenRouter model and provider.
func TestEndpointPageFailsOverToThePagesModel(t *testing.T) {
	et := newEndpointTest(t)
	models := loadServerModels()
	models.Pages = serverModelChoice{Model: "qwen/qwen4-35b-a3b", Thinking: "high", Provider: "deepinfra", On: "dgx/qwen4-35b-a3b"}
	saveServerModels(models)
	et.gateway.Close()
	code, via, _ := et.call(t, knowledgeSlot, `{"model":"dgx/qwen4-35b-a3b","messages":[]}`)
	provider, _ := et.gotOR[0]["provider"].(map[string]any)
	if code != 200 || via != "openrouter" || et.gotOR[0]["model"] != "qwen/qwen4-35b-a3b" || provider == nil || provider["only"].([]any)[0] != "deepinfra" {
		t.Fatalf("%d %q %v", code, via, et.gotOR)
	}
}

// The machine's queue: at most at once for every app, and a page takes
// a free slot before an app's call that waits.
func TestEndpointQueue(t *testing.T) {
	newEndpointTest(t)
	e, _ := serverEndpointNamed(loadServerModels(), "dgx")
	ctx := context.Background()
	first, _ := endpointAcquire(ctx, e, false)
	second, _ := endpointAcquire(ctx, e, false)
	if endpointInUse(e) != 2 {
		t.Fatal(endpointInUse(e))
	}
	order := make(chan string, 2)
	go func() {
		release, _ := endpointAcquire(ctx, e, false)
		order <- "app"
		release()
	}()
	time.Sleep(30 * time.Millisecond)
	go func() {
		release, _ := endpointAcquire(ctx, e, true)
		order <- "page"
		time.Sleep(30 * time.Millisecond)
		release()
	}()
	time.Sleep(30 * time.Millisecond)
	first()
	if got := <-order; got != "page" {
		t.Fatalf("%s took the slot first", got)
	}
	if got := <-order; got != "app" {
		t.Fatal(got)
	}
	second()
	waiting, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	a, _ := endpointAcquire(ctx, e, false)
	b, _ := endpointAcquire(ctx, e, false)
	if _, err := endpointAcquire(waiting, e, true); err == nil {
		t.Fatal("a third slot")
	}
	a()
	b()
}

// The reader on the endpoint: its pages are the OpenRouter model's (no
// Read again for pages read before, the provider in their reader's name);
// an empty answer is read again; a page that fails twice there is read on
// the fallback; where each ran is kept.
func TestKnowledgeReaderOnEndpoint(t *testing.T) {
	newEndpointTest(t)
	models := loadServerModels()
	models.Pages.On = "dgx/qwen4-35b-a3b"
	saveServerModels(models)
	now := knowledgeReaderNow()
	if now.On != "dgx/qwen4-35b-a3b" || now.ID() != "qwen/qwen4-35b-a3b thinking:high prompt:"+knowledgePromptVersion {
		t.Fatalf("%+v %s", now, now.ID())
	}
	before := knowledgeRead{Kind: "pdf", Pages: []knowledgePage{{N: 1, How: knowledgeHowRead, Reader: "qwen/qwen4-35b-a3b@deepinfra thinking:high prompt:" + knowledgePromptVersion}}}
	if knowledgeOlder(before, now) != 0 {
		t.Fatal("a page the same model read on DeepInfra is read again")
	}
	var asked []string
	answers := []knowledgeAnswer{{Text: "", Tokens: 3000, Via: "dgx"}, {Text: "page one", Tokens: 900, Via: "dgx"}}
	saved := knowledgePageModel
	knowledgePageModel = func(team string, reader knowledgeReader, image []byte, mime string) (knowledgeAnswer, error) {
		asked = append(asked, firstNonEmpty(reader.On, reader.Model+"@"+reader.Provider))
		answer := answers[0]
		answers = answers[1:]
		return answer, nil
	}
	t.Cleanup(func() { knowledgePageModel = saved })
	page, text := knowledgeReadPage("payments", now, []byte("png"), "image/png", knowledgePage{N: 1})
	if text != "page one\n" || page.How != knowledgeHowRead || page.Via != "dgx" || page.Reader != now.ID() || strings.Join(asked, ",") != "dgx/qwen4-35b-a3b,dgx/qwen4-35b-a3b" {
		t.Fatalf("%+v %q %q", page, text, asked)
	}
	// Two empty answers on the endpoint, then the fallback reads it.
	asked = nil
	answers = []knowledgeAnswer{{Tokens: 3000, Via: "dgx"}, {Tokens: 2000, Via: "dgx"}, {Text: "page two", Tokens: 900, Via: "openrouter"}}
	page, text = knowledgeReadPage("payments", now, []byte("png"), "image/png", knowledgePage{N: 2})
	if text != "page two\n" || page.Via != "openrouter" || page.Reader != now.ID() || strings.Join(asked, ",") != "dgx/qwen4-35b-a3b,dgx/qwen4-35b-a3b,qwen/qwen4-35b-a3b@deepinfra" {
		t.Fatalf("%+v %q %q", page, text, asked)
	}
	// Empty every time: a blank page, read.
	answers = []knowledgeAnswer{{Tokens: 3000}, {Tokens: 3000}, {Tokens: 200}}
	if page, text = knowledgeReadPage("payments", now, []byte("png"), "image/png", knowledgePage{N: 3}); page.How != knowledgeHowRead || text != "" {
		t.Fatalf("%+v %q", page, text)
	}
	// Refused everywhere: the text layer, with the endpoint's words as
	// well as the fallback's.
	knowledgePageModel = func(team string, reader knowledgeReader, image []byte, mime string) (knowledgeAnswer, error) {
		if reader.On != "" {
			return knowledgeAnswer{}, errors.New("the page model answered 400: image decode error: Memory limit exceeded")
		}
		return knowledgeAnswer{}, errors.New("the page model: Provider returned error")
	}
	page, _ = knowledgeReadPage("payments", now, []byte("png"), "image/png", knowledgePage{N: 4})
	if page.How != knowledgeHowLayer || page.Error != "dgx/qwen4-35b-a3b: the page model answered 400: image decode error: Memory limit exceeded; qwen/qwen4-35b-a3b: the page model: Provider returned error" {
		t.Fatalf("%+v", page)
	}
}

// A huge PDF page (a poster, a simulation sheet) is drawn at most 2,500
// pixels on its longest side: a page model refuses a picture of 16,830.
func TestKnowledgePDFDrawCap(t *testing.T) {
	if !strings.Contains(knowledgePDFScript, "scale = min(150 / 72, 2500 / max(w, h, 1))") {
		t.Fatal(knowledgePDFScript)
	}
}

// The estimate on the endpoint: no cost, and about how long; while it is
// down, OpenRouter's price.
func TestKnowledgeEstimateOnEndpoint(t *testing.T) {
	newEndpointTest(t)
	models := loadServerModels()
	models.Pages.On = "dgx/qwen4-35b-a3b"
	saveServerModels(models)
	updateEndpointState("dgx", func(s *endpointState) { s.PageSeconds, s.Pages = 24, 10 })
	name, minutes, free := knowledgeOnEndpoint(knowledgeReaderNow(), 100)
	if !free || name != "dgx" || minutes != 20 {
		t.Fatalf("%s %d %v", name, minutes, free)
	}
	if words := appKnowledgeAgainWords(appKnowledgeAgainEstimate{Files: 3, Pages: 100, Reader: "qwen4-35b-a3b", On: "dgx", Minutes: 20}); !strings.Contains(words, "reads 100 pages on dgx, at no cost, in about 20 minutes") {
		t.Fatal(words)
	}
	updateEndpointState("dgx", func(s *endpointState) { s.DownUntil = time.Now().Add(time.Minute) })
	if _, _, free := knowledgeOnEndpoint(knowledgeReaderNow(), 100); free {
		t.Fatal("free while down")
	}
}

// The admin page adds an endpoint with a shared key, reads its models,
// tests which read pictures, and puts the Pages part on one; the key
// never shows; it can't be removed while the Pages part runs on it.
func TestAdminEndpoints(t *testing.T) {
	et := newEndpointTest(t)
	saveServerModels(serverModels{})
	savedList, savedTest := endpointListModels, endpointTestModel
	endpointListModels = func(e serverEndpoint) ([]string, error) { return []string{"qwen4-35b-a3b", "embedder"}, nil }
	endpointTestModel = func(e serverEndpoint, id, thinking string) (string, float64, error) {
		if id == "embedder" {
			return "I can't see pictures.", 0.4, nil
		}
		return "| Bracket M6 | 4711 | 12.50 |\n| Gasket 40 mm | 1200 | 0.90 |", 9.4, nil
	}
	t.Cleanup(func() { endpointListModels, endpointTestModel = savedList, savedTest })
	do := func(change adminOrgChange) (string, error) {
		change.What = "hi_models"
		answer, err := adminOrgDo(adminPerson{Name: "Olga", Org: true}, change)
		if err != nil {
			return "", err
		}
		return answer.(map[string]string)["text"], nil
	}
	if _, err := do(adminOrgChange{Action: "endpoint", Name: "qwen", URL: et.gateway.URL + "/v1", Shared: "local-inference"}); err == nil {
		t.Fatal("an OpenRouter vendor's name")
	}
	if _, err := do(adminOrgChange{Action: "endpoint", Name: "dgx", URL: et.gateway.URL + "/v1", Shared: "nothing"}); err == nil {
		t.Fatal("a shared key the vault hasn't")
	}
	if _, err := do(adminOrgChange{Action: "endpoint", Name: "dgx", URL: "http://user:pw@farm/v1", Shared: "local-inference"}); err == nil {
		t.Fatal("a password in the URL")
	}
	text, err := do(adminOrgChange{Action: "endpoint", Name: "dgx", URL: et.gateway.URL + "/v1/", Shared: "shared/local-inference"})
	if err != nil || !strings.Contains(text, "qwen4-35b-a3b, embedder") {
		t.Fatal(text, err)
	}
	if e, m, _ := serverEndpointModelRef(loadServerModels(), "dgx/qwen4-35b-a3b"); m.Is != "qwen/qwen4-35b-a3b" || e.URL != et.gateway.URL+"/v1" {
		t.Fatalf("%+v %+v", e, m)
	}
	if _, err := do(adminOrgChange{Action: "endpoint", Name: "z-ai", URL: et.gateway.URL + "/v1", Shared: "local-inference"}); err == nil {
		t.Fatal("a vendor on OpenRouter's list")
	}
	if _, err := do(adminOrgChange{Action: "part", Name: "pages", Model: "qwen/qwen4-35b-a3b", Thinking: "high", Provider: "deepinfra", On: "dgx/qwen4-35b-a3b"}); err == nil {
		t.Fatal("on a model not tested")
	}
	if text, err = do(adminOrgChange{Action: "endpoint-test", Name: "dgx"}); err != nil || !strings.Contains(text, "qwen4-35b-a3b read the test page in 9.4 seconds") || !strings.Contains(text, "embedder answered") {
		t.Fatal(text, err)
	}
	view := adminHiModelsView()
	if len(view.Endpoints) != 1 || view.Endpoints[0].URL != et.gateway.URL+"/v1" || view.Endpoints[0].AtOnce != 8 || len(view.Parts[1].Ons) != 1 || view.Parts[1].Ons[0] != "dgx/qwen4-35b-a3b" {
		t.Fatalf("%+v %+v", view.Endpoints, view.Parts[1])
	}
	if data, _ := json.Marshal(view); bytes.Contains(data, []byte("sk-farm")) {
		t.Fatal("the key on the page")
	}
	if text, err = do(adminOrgChange{Action: "part", Name: "pages", Model: "qwen/qwen4-35b-a3b", Thinking: "high", Provider: "deepinfra", On: "dgx/qwen4-35b-a3b"}); err != nil || !strings.Contains(text, "read on dgx/qwen4-35b-a3b") {
		t.Fatal(text, err)
	}
	if _, err := do(adminOrgChange{Action: "endpoint-remove", Name: "dgx"}); err == nil || !strings.Contains(err.Error(), "move it to OpenRouter first") {
		t.Fatal(err)
	}
	if text, err = do(adminOrgChange{Action: "endpoint-model", Name: "dgx", ID: "embedder", Model: "openai/text-embedding-3"}); err != nil || !strings.Contains(text, "its calls go there") {
		t.Fatal(text, err)
	}
	// The Pages part on hi's defaults is kept as no choice, with its
	// endpoint: a later hi's default reaches it.
	data, _ := os.ReadFile(filepath.Join(adminOrgDir(), serverModelsFile))
	if strings.Contains(string(data), "deepinfra") || strings.Contains(string(data), "glm") || !strings.Contains(string(data), `"on": "dgx/qwen4-35b-a3b"`) {
		t.Fatal(string(data))
	}
	do(adminOrgChange{Action: "part", Name: "pages", Model: "qwen/qwen4-35b-a3b", Thinking: "high", Provider: "deepinfra"})
	if text, err = do(adminOrgChange{Action: "endpoint-remove", Name: "dgx"}); err != nil || len(loadServerModels().Endpoints) != 0 {
		t.Fatal(text, err)
	}
}

// hi server endpoint does on the machine what the Endpoints card does.
func TestServerEndpointCommand(t *testing.T) {
	et := newEndpointTest(t)
	saveServerModels(serverModels{})
	savedList, savedTest := endpointListModels, endpointTestModel
	endpointListModels = func(e serverEndpoint) ([]string, error) { return []string{"qwen4-35b-a3b"}, nil }
	endpointTestModel = func(e serverEndpoint, id, thinking string) (string, float64, error) {
		return "Bracket M6 4711 Gasket 1200", 3.7, nil
	}
	t.Cleanup(func() { endpointListModels, endpointTestModel = savedList, savedTest })
	var out bytes.Buffer
	for _, args := range [][]string{
		{"add", "dgx", "--url", et.gateway.URL + "/v1", "--key", "shared/local-inference", "--at-once", "6"},
		{"test", "dgx"}, {"pages", "dgx/qwen4-35b-a3b"}, {},
	} {
		if err := serverEndpointCommand(args, &out); err != nil {
			t.Fatal(args, err)
		}
	}
	text := out.String()
	for _, want := range []string{"hi keeps dgx, with qwen4-35b-a3b", "read the test page in 3.7 seconds", "Pages are read on dgx/qwen4-35b-a3b",
		"6 at once", "dgx/qwen4-35b-a3b  is qwen/qwen4-35b-a3b  reads pictures", "The Pages part runs on dgx/qwen4-35b-a3b."} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %s", want, text)
		}
	}
	if err := serverEndpointCommand([]string{"pages", "openrouter"}, io.Discard); err != nil || loadServerModels().Pages.On != "" {
		t.Fatal(err, loadServerModels().Pages)
	}
	if err := serverEndpointCommand([]string{"add", "dgx"}, io.Discard); err == nil {
		t.Fatal("add without a URL")
	}
}

// GET /models lists the endpoints' tested models first, at no cost and
// with their limits, then OpenRouter's.
func TestEndpointModelsList(t *testing.T) {
	newEndpointTest(t)
	models := loadServerModels()
	models.Endpoints[0].Models = append(models.Endpoints[0].Models,
		serverEndpointModel{ID: "qwen3.8-flash-next", Tested: time.Now(), Problem: endpointNoPictures},
		serverEndpointModel{ID: "broken", Tested: time.Now(), Problem: "dgx answered 500"})
	saveServerModels(models)
	openrouter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/models" {
			t.Errorf("OpenRouter got %s", r.URL.Path)
		}
		io.WriteString(w, `{"data":[{"id":"z-ai/glm-5.3-flash"}]}`)
	}))
	defer openrouter.Close()
	list := func(only bool) []map[string]any {
		answer := httptest.NewRecorder()
		newAppModelsProxyFor("payments", openrouter.URL, appSlotDev, only).ServeHTTP(answer, httptest.NewRequest("GET", "http://hi/api/v1/models", nil))
		var got struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(answer.Body.Bytes(), &got); answer.Code != 200 || err != nil {
			t.Fatal(answer.Code, answer.Body.String())
		}
		return got.Data
	}
	all := list(false)
	ids := []string{}
	for _, m := range all {
		ids = append(ids, m["id"].(string))
	}
	if strings.Join(ids, " ") != "dgx/qwen4-35b-a3b dgx/qwen3.8-flash-next z-ai/glm-5.3-flash" {
		t.Fatal(ids)
	}
	description := all[0]["description"].(string)
	for _, want := range []string{"at no cost", "text and pictures", "at most 2 calls at once", "qwen/qwen4-35b-a3b on OpenRouter"} {
		if !strings.Contains(description, want) {
			t.Errorf("no %q in %s", want, description)
		}
	}
	if !strings.Contains(all[1]["description"].(string), "text only") || !strings.Contains(all[1]["description"].(string), "calls fail") {
		t.Error(all[1]["description"])
	}
	if only := list(true); len(only) != 2 {
		t.Fatal(only)
	}
}

// The dev box reaches only the endpoints' models: anything else is
// refused, and a call for one goes there in the dev box's spend.
func TestEndpointDevBoxOnly(t *testing.T) {
	et := newEndpointTest(t)
	call := func(body string) *httptest.ResponseRecorder {
		answer := httptest.NewRecorder()
		request := httptest.NewRequest("POST", "http://hi/api/v1/chat/completions", strings.NewReader(body))
		newAppModelsProxyFor("payments", et.openrouter.URL, appSlotDev, true).ServeHTTP(answer, request)
		return answer
	}
	if answer := call(`{"model":"z-ai/glm-5.3-flash","messages":[]}`); answer.Code != http.StatusForbidden || !strings.Contains(answer.Body.String(), "org's own models") || len(et.gotOR) != 0 {
		t.Fatal(answer.Code, answer.Body.String())
	}
	if answer := call(`{"model":"dgx/qwen4-35b-a3b","messages":[]}`); answer.Code != 200 || answer.Header().Get(endpointHeader) != "dgx" || len(et.gotGate) != 1 {
		t.Fatal(answer.Code, answer.Body.String())
	}
	if log := appCallsLog(t); !strings.Contains(log, `"via":"dgx"`) {
		t.Fatal(log)
	}
}

// The server closing a connection as a call goes out on it (uvicorn closes
// an idle one after 5 seconds) isn't down: the call goes once more, on a
// new connection. An outage that ends with a call going well is quiet.
func TestEndpointLostConnectionIsSentAgain(t *testing.T) {
	et := newEndpointTest(t)
	var mu sync.Mutex
	lose := 1
	et.answer = func(w http.ResponseWriter, body map[string]any) {
		mu.Lock()
		drop := lose > 0
		lose--
		mu.Unlock()
		if drop {
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
	}
	if code, via, _ := et.call(t, appSlotProduction, `{"model":"dgx/qwen4-35b-a3b","messages":[]}`); code != 200 || via != "dgx" || len(et.gotGate) != 2 || len(et.gotOR) != 0 {
		t.Fatalf("%d %q after %d tries", code, via, len(et.gotGate))
	}
	if state := loadEndpointState("dgx"); !state.LastDown.IsZero() || len(et.told) != 0 {
		t.Fatalf("%+v %q", state, et.told)
	}
	// Lost twice: down, to OpenRouter; the next call that goes well ends
	// it, and the channel heard nothing.
	mu.Lock()
	lose = 2
	mu.Unlock()
	if _, via, _ := et.call(t, appSlotProduction, `{"model":"dgx/qwen4-35b-a3b","messages":[]}`); via != "openrouter" {
		t.Fatalf("%q", via)
	}
	updateEndpointState("dgx", func(s *endpointState) { s.DownUntil = time.Now().Add(-time.Second) })
	if _, via, _ := et.call(t, appSlotProduction, `{"model":"dgx/qwen4-35b-a3b","messages":[]}`); via != "dgx" {
		t.Fatalf("%q", via)
	}
	if state := loadEndpointState("dgx"); !state.DownSince.IsZero() || state.Back.IsZero() || len(et.told) != 0 {
		t.Fatalf("%+v %q", state, et.told)
	}
}
