package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func (w *chatWorld) api(key, path string, ask map[string]any) (int, string) {
	w.t.Helper()
	var body io.Reader
	method := http.MethodGet
	if ask != nil {
		data, _ := json.Marshal(ask)
		body, method = bytes.NewReader(data), http.MethodPost
	}
	request, _ := http.NewRequest(method, w.page.URL+path, body)
	request.Header.Set("Authorization", "Bearer "+key)
	response, err := w.page.Client().Do(request)
	if err != nil {
		w.t.Fatal(err)
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(data)
}

func TestChatKeys(t *testing.T) {
	w := newChatWorld(t)
	w.set(func(c *chatConfig) { c.Models = []string{"anthropic/claude-sonnet-9", "qwen/qwen4-small"} })
	c := w.login("U0ANNA0001")
	var made struct {
		Key string `json:"key"`
	}
	if err := c.call(t.Context(), http.MethodPost, "/api/keys", map[string]any{"name": "script", "days": 31}, nil); err == nil {
		t.Error("a key for 31 days")
	}
	if err := c.call(t.Context(), http.MethodPost, "/api/keys", map[string]any{"name": "script", "most": 0.03, "models": []string{chatTestModel}}, &made); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(chatKeysPath()); bytes.Contains(data, []byte(made.Key)) {
		t.Error("the key itself is kept")
	}
	question := func(model, text string) map[string]any {
		return map[string]any{"model": model, "messages": []any{map[string]any{"role": "user", "content": text}}, "webhook": "x"}
	}
	if status, body := w.api("hi_wrong", "/v1/models", nil); status != http.StatusUnauthorized {
		t.Error(status, body)
	}
	// The key opens the API alone, never the chats.
	if status, body := w.api(made.Key, "/api/items/meta", nil); status != http.StatusUnauthorized {
		t.Error(status, body)
	}
	if status, body := w.api(made.Key, "/v1/models", nil); status != http.StatusOK || !strings.Contains(body, chatTestModel) || strings.Contains(body, "qwen4-small") {
		t.Error(status, body)
	}
	status, body := w.api(made.Key, "/v1/chat/completions", question(chatTestModel, "hello"))
	var answer struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			Total int `json:"total_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal([]byte(body), &answer); status != http.StatusOK || answer.Choices[0].Message.Content != "Hello there." || answer.Usage.Total != 120 {
		t.Fatal(status, body)
	}
	if strings.Contains(w.models.all(), "webhook") {
		t.Error("a field nobody knows went on")
	}
	streamed := question(chatTestModel, "hello")
	streamed["stream"] = true
	if status, body := w.api(made.Key, "/v1/chat/completions", streamed); status != http.StatusOK || !strings.Contains(body, `"content":"there."`) || !strings.Contains(body, "[DONE]") {
		t.Error(status, body)
	}
	if status, _ := w.api(made.Key, "/v1/chat/completions", question("or:qwen/qwen4-small", "hello")); status != http.StatusForbidden {
		t.Error("another model:", status)
	}
	if status, body := w.api(made.Key, "/v1/chat/completions", question(chatTestModel, "-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n-----END OPENSSH PRIVATE KEY-----")); status != http.StatusUnprocessableEntity {
		t.Error("a secret:", status, body)
	}
	// Near its limit its person hears of it, once; at the limit it stops.
	w.s.tendKeys(time.Now())
	if told := w.slack.told("U0ANNA0001"); told != "" {
		t.Errorf("too early: %q", told)
	}
	w.api(made.Key, "/v1/chat/completions", question(chatTestModel, "hello"))
	w.s.tendKeys(time.Now())
	w.s.tendKeys(time.Now())
	if told := w.slack.told("U0ANNA0001"); strings.Count(told, `Your key "script"`) != 1 {
		t.Errorf("%q", told)
	}
	if status, body := w.api(made.Key, "/v1/chat/completions", question(chatTestModel, "hello")); status != http.StatusPaymentRequired {
		t.Error(status, body)
	}
	// It counts as its person's.
	if use := chatOwnUse(chatConfig{}, c.person, time.Now()); use.USD < 0.029 || use.Calls != 3 {
		t.Errorf("%+v", use)
	}
	w.s.tendKeys(time.Now().AddDate(0, 0, 6).Add(time.Hour))
	if told := w.slack.told("U0ANNA0001"); !strings.Contains(told, "ends within a day") {
		t.Errorf("%q", told)
	}
	// Someone who may no longer use the chat has no key either.
	w.slack.mu.Lock()
	w.slack.gone["U0ANNA0001"] = true
	w.slack.mu.Unlock()
	w.s.door.forget()
	if status, _ := w.api(made.Key, "/v1/models", nil); status != http.StatusUnauthorized {
		t.Error("someone who left:", status)
	}
}

// hi chat connects with a code that its person types on the page, asks,
// and has the same chats as the page.
func TestChatTerminal(t *testing.T) {
	w := newChatWorld(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	saved := chatConnectWait
	chatConnectWait = 5 * time.Millisecond
	defer func() { chatConnectWait = saved }()
	c := w.login("U0ANNA0001")
	out := &lockedBuffer{}
	done := make(chan int, 1)
	go func() { done <- runChat([]string{"connect", w.page.URL}, strings.NewReader(""), out, out) }()
	var code string
	chatEventually(t, "the code", func() bool {
		for _, line := range strings.Split(out.String(), "\n") {
			if line = strings.TrimSpace(line); len(line) == 9 && line[4] == '-' {
				code = line
			}
		}
		return code != ""
	})
	if err := c.call(t.Context(), http.MethodPost, "/api/device/allow", map[string]any{"code": "AAAA-AAAA"}, nil); chatStatus(err) != http.StatusNotFound {
		t.Error(err)
	}
	if err := c.call(t.Context(), http.MethodPost, "/api/device/allow", map[string]any{"code": strings.ToLower(code)}, nil); err != nil {
		t.Fatal(err)
	}
	if status := <-done; status != 0 {
		t.Fatal(out.String())
	}
	run := func(want int, args ...string) string {
		t.Helper()
		out := &lockedBuffer{}
		if status := runChat(args, strings.NewReader(""), out, io.Discard); status != want {
			t.Fatalf("%v: %d: %s", args, status, out)
		}
		return out.String()
	}
	if got := run(0, "What", "is", "this?"); got != "Hello there.\n" {
		t.Errorf("%q", got)
	}
	run(0, "-c", "And then?")
	if asked := w.models.all(); !strings.Contains(asked, "What is this?") || strings.Count(asked, "What is this?") < 2 {
		t.Errorf("-c doesn't go on: %s", asked)
	}
	chats, err := c.chats(context.Background())
	if err != nil || len(chats) != 1 || chats[0].Title == "" {
		t.Fatalf("%v %+v", err, chats)
	}
	var doc chatDocument
	if _, err := c.load(t.Context(), "chat", chats[0].ID, &doc); err != nil || len(doc.branch()) != 4 {
		t.Fatalf("%v %+v", err, doc)
	}
	run(0, "--no-history", "Forget this")
	if chats, _ = c.chats(context.Background()); len(chats) != 1 {
		t.Errorf("%+v", chats)
	}
	if got := run(0, "ls"); !strings.Contains(got, chats[0].Title) {
		t.Errorf("%q", got)
	}
	if got := run(0, "models"); !strings.Contains(got, chatTestModel) {
		t.Errorf("%q", got)
	}
	// "Sign out everywhere else" on the page is for terminals too.
	if err := c.call(t.Context(), http.MethodPost, "/api/signout/others", map[string]any{}, nil); err != nil {
		t.Fatal(err)
	}
	run(1, "Still in?")
	run(0, "disconnect")
	run(1, "Gone?")
	for _, typed := range []string{"http://chat.example.com", "ftp://x"} {
		if _, err := chatAddress(typed); err == nil {
			t.Errorf("%s is allowed", typed)
		}
	}
}
