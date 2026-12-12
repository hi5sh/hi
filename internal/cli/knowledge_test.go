package cli

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The knowledge (hi_knowledge.md, release 1) is the Slack channels' API
// and commands under a new name: $HI_KNOWLEDGE_URL beside $HI_SLACK_URL,
// /ask beside /reflect, hi dev knowledge and hi app knowledge.
func TestKnowledgeNames(t *testing.T) {
	fake := setupIngestMemory(t)
	fake.answer["POST /memories/recall"] = `{"results":[{"text":"Dimming goes to 0.5%","mentioned_at":"2026-03-02T10:00:00Z","document_id":"slack:C0PRODLAMP:1.1",
		"metadata":{"channel":"C0PRODLAMP","channel_name":"prod-lamp","thread":"1790000000.000100"},"scores":{"final":0.9}}]}`
	fake.answer["POST /reflect"] = `{"text":"To 0.5%, said Anna in #prod-lamp."}`

	env := appBoxOwnEnv("orders", appSlotProduction, 3000)
	if env["HI_KNOWLEDGE_URL"] != "http://127.0.0.1:3129/hi/knowledge" || env["HI_SLACK_URL"] != "http://127.0.0.1:3129/hi/slack" {
		t.Errorf("HI_KNOWLEDGE_URL %q, HI_SLACK_URL %q", env["HI_KNOWLEDGE_URL"], env["HI_SLACK_URL"])
	}
	if !appBoxEnvReserved["HI_KNOWLEDGE_URL"] {
		t.Error("an owner's setting could hide HI_KNOWLEDGE_URL")
	}

	b := &appBroker{team: "orders"}
	do := func(method, path, body string) (int, string) {
		recorder := httptest.NewRecorder()
		b.slackIngestHandler(knowledgeFromProduction).ServeHTTP(recorder, httptest.NewRequest(method, path, strings.NewReader(body)))
		return recorder.Code, recorder.Body.String()
	}
	if code, body := do("GET", "/hi/knowledge/channels", ""); code != 200 || !strings.Contains(body, `"name":"prod-lamp"`) {
		t.Errorf("channels: %d %s", code, body)
	}
	if code, body := do("POST", "/hi/knowledge/recall", `{"query":"how far does it dim?"}`); code != 200 || !strings.Contains(body, "Dimming goes to 0.5%") {
		t.Errorf("recall: %d %s", code, body)
	}
	for _, path := range []string{"/hi/knowledge/ask", "/hi/slack/ask", "/hi/knowledge/reflect"} {
		if code, body := do("POST", path, `{"query":"how far does it dim?"}`); code != 200 || !strings.Contains(body, "said Anna") {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}
	if code, body := do("GET", "/hi/knowledge/nothing", ""); code != 404 || !strings.Contains(body, "$HI_KNOWLEDGE_URL/sources") {
		t.Errorf("an unknown path: %d %s", code, body)
	}

	// The dev box reads it as the app does, recall and ask included: they
	// are POSTs, but change nothing.
	dev := (&appBroker{team: "orders"}).devHandler()
	for _, path := range []string{"/hi/knowledge/recall", "/hi/slack/recall", "/hi/knowledge/ask"} {
		recorder := httptest.NewRecorder()
		dev.ServeHTTP(recorder, httptest.NewRequest("POST", path, strings.NewReader(`{"query":"how far?"}`)))
		if recorder.Code != 200 {
			t.Errorf("the dev box's %s: %d %s", path, recorder.Code, recorder.Body.String())
		}
	}
	recorder := httptest.NewRecorder()
	dev.ServeHTTP(recorder, httptest.NewRequest("GET", "/hi/knowledge/channels", nil))
	if recorder.Code != 200 {
		t.Errorf("the dev box's channels: %d", recorder.Code)
	}

	// hi dev knowledge and hi app knowledge, the client.
	call := func(method, path string, body, out any) error {
		data, _ := json.Marshal(body)
		recorder := httptest.NewRecorder()
		b.slackIngestHandler(knowledgeFromProduction).ServeHTTP(recorder, httptest.NewRequest(method, path, bytes.NewReader(data)))
		return json.Unmarshal(recorder.Body.Bytes(), out)
	}
	var out bytes.Buffer
	if err := appSlackClient("hi dev knowledge", nil, &out, call); err != nil ||
		!strings.Contains(out.String(), "#prod-lamp") || !strings.Contains(out.String(), "hi dev knowledge recall") || !strings.Contains(out.String(), "$HI_KNOWLEDGE_URL") {
		t.Fatalf("hi dev knowledge: %v\n%s", err, out.String())
	}
	out.Reset()
	if err := appSlackClient("hi app knowledge", []string{"ask", "how far?"}, &out, call); err != nil || !strings.Contains(out.String(), "said Anna") {
		t.Fatalf("hi app knowledge ask: %v\n%s", err, out.String())
	}
	if err := appSlackClient("hi dev knowledge", []string{"nonsense"}, &out, call); err == nil || !strings.Contains(err.Error(), "usage: hi dev knowledge") {
		t.Errorf("usage: %v", err)
	}

	// On the machine, hi app knowledge is hi app slack ingest.
	var stdout, stderr bytes.Buffer
	if code := runApp([]string{"knowledge", "orders"}, nil, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "#prod-lamp") {
		t.Fatalf("hi app knowledge orders: %d %s %s", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	if code := runApp([]string{"knowledge"}, nil, &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), "usage: hi app knowledge") {
		t.Errorf("hi app knowledge: %d %s", code, stderr.String())
	}
}

// The knowledge bank keeps its id, <made as>-slack, and gets the alias
// <app>-knowledge once; an alias from the app's name before a rename goes.
func TestKnowledgeBankAlias(t *testing.T) {
	fake := setupIngestMemory(t)
	aliasCalls := func() []string {
		var calls []string
		for _, call := range fake.take() {
			if strings.Contains(call.Path, "/aliases") {
				data, _ := json.Marshal(call.JSON)
				calls = append(calls, call.Method+" "+strings.TrimPrefix(call.Path, "/v1/default/banks/")+" "+string(data))
			}
		}
		return calls
	}
	if err := appSlackMemoryPass("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(aliasCalls(), "\n"); got != "GET orders-slack/aliases null\nPOST orders-slack/aliases {\"alias\":\"orders-knowledge\",\"primary\":true}" {
		t.Fatalf("the first pass:\n%s", got)
	}
	if state := loadAppSlackMemory("orders"); state.Alias != "orders-knowledge" || state.Bank != "orders-slack" {
		t.Fatalf("state %+v", state)
	}
	if err := appSlackMemoryPass("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := aliasCalls(); len(got) != 0 {
		t.Fatalf("the alias again: %q", got)
	}

	// A bank that has it, not shown, and an old one: shown, and the old one
	// goes.
	state := loadAppSlackMemory("orders")
	state.Alias = ""
	saveAppSlackMemory("orders", state)
	fake.answer["GET /aliases"] = `{"bank_id":"orders-slack","aliases":[{"alias":"shop-knowledge","primary":true},{"alias":"orders-knowledge","primary":false}]}`
	if err := appSlackMemoryPass("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(aliasCalls(), "\n"); got != "GET orders-slack/aliases null\nDELETE orders-slack/aliases/shop-knowledge null\nPATCH orders-slack/aliases/orders-knowledge {\"primary\":true}" {
		t.Fatalf("again:\n%s", got)
	}

	// A memory that refuses it stores all the same, and is asked again.
	state = loadAppSlackMemory("orders")
	state.Alias = ""
	saveAppSlackMemory("orders", state)
	delete(fake.answer, "GET /aliases")
	fake.failPath = "/aliases"
	if err := appSlackMemoryPass("orders", time.Now()); err != nil {
		t.Fatalf("a refused alias stopped the pass: %v", err)
	}
	if loadAppSlackMemory("orders").Alias != "" {
		t.Error("an alias the memory refused is kept as set")
	}
}
