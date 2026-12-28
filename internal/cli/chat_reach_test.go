package cli

import (
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// The chat's name on the admin page's listener goes to the chat, and
// every other name to the page.
func TestChatFront(t *testing.T) {
	w := newChatWorld(t)
	w.set(func(c *chatConfig) { c.Host = "chat.corp.example" })
	if err := os.MkdirAll(chatSocketDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	listener, err := listenUnix(chatPageSocket())
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: w.s}
	go server.Serve(listener)
	defer server.Close()
	front := chatFront(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "the admin page") }))
	ask := func(host string, secure bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://"+host+"/", nil)
		if secure {
			r.TLS = &tls.ConnectionState{}
		}
		answer := httptest.NewRecorder()
		front.ServeHTTP(answer, r)
		return answer
	}
	answer := ask("chat.corp.example", true)
	if answer.Code != http.StatusOK || !strings.Contains(answer.Header().Get("Content-Security-Policy"), "script-src 'self'") || answer.Header().Get("Strict-Transport-Security") == "" {
		t.Errorf("%d %v", answer.Code, answer.Header())
	}
	if answer := ask("chat.corp.example", false); answer.Code != http.StatusMovedPermanently || answer.Header().Get("Location") != "https://chat.corp.example/" {
		t.Errorf("over http: %d %v", answer.Code, answer.Header())
	}
	for _, host := range []string{"admin.corp.example", "chat.other.example"} {
		if answer := ask(host, true); answer.Body.String() != "the admin page" {
			t.Errorf("%s: %s", host, answer.Body)
		}
	}
	w.set(func(c *chatConfig) { c.On = false })
	if answer := ask("chat.corp.example", true); answer.Body.String() != "the admin page" {
		t.Errorf("off: %s", answer.Body)
	}
}

// Slack's Home tab: a ticket for those who may, and no button for others.
func TestChatHomeButton(t *testing.T) {
	w := newChatWorld(t)
	chatHomeDoor.forget()
	w.set(func(c *chatConfig) { c.Host = "chat.corp.example" })
	link := chatHomeURL("U0ANNA0001", "anna@example.com")
	ticket, ok := strings.CutPrefix(link, "https://chat.corp.example/#ticket=")
	if !ok {
		t.Fatalf("%q", link)
	}
	if slackID, err := chatTakeTicket(ticket); err != nil || slackID != "U0ANNA0001" {
		t.Errorf("%q %v", slackID, err)
	}
	if link := chatHomeURL("U0GUEST001", "guest@example.net"); link != "" {
		t.Errorf("a guest has the button: %q", link)
	}
	blocks := renderHomeApps(nil, "", "https://chat.corp.example/", false)
	if len(blocks) == 0 {
		t.Error("no button")
	}
	w.set(func(c *chatConfig) { c.On = false })
	if chatHomeURL("U0ANNA0001", "anna@example.com") != "" {
		t.Error("the button is there while the chat is off")
	}
}

func TestChatNameIsReserved(t *testing.T) {
	for _, app := range []string{"chat"} {
		if chatNameProblem(app) == nil || adminNewNameProblem(app) == nil || appCheckNotPageName(app) == nil {
			t.Errorf("%s is free for an app", app)
		}
	}
	if err := chatNameProblem("chatter"); err != nil {
		t.Error(err)
	}
}

func TestChatAdminChanges(t *testing.T) {
	w := newChatWorld(t)
	c := w.login("U0ANNA0001")
	do := func(change chatChange) string {
		t.Helper()
		text, err := chatDo(change, "Olga")
		if err != nil {
			t.Fatalf("%+v: %v", change, err)
		}
		return text
	}
	if text := do(chatChange{What: "limit", Warn: "10", Stop: "30"}); text != "Everyone: warning at $10.00, stop at $30.00 a month." {
		t.Error(text)
	}
	if text := do(chatChange{What: "limit", Person: "anna@example.com", Stop: "off"}); text != "Anna: warning at $10.00, no stop a month." {
		t.Error(text)
	}
	if !strings.Contains(w.slack.told("U0ANNA0001"), "Your limits in Chat are changed") {
		t.Error("she wasn't told")
	}
	if text := do(chatChange{What: "limit", Person: "anna@example.com", Stop: "default"}); !strings.Contains(text, "stop at $30.00") {
		t.Error(text)
	}
	if _, err := chatDo(chatChange{What: "limit", Warn: "50"}, "Olga"); err == nil {
		t.Error("a warning after the stop")
	}
	for _, bad := range []chatChange{{What: "limit", Stop: "-3"}, {What: "limit", Stop: "12abc"}, {What: "limit"}, {What: "models", Models: []string{"nobody/nothing"}}, {What: "rule", Rule: &chatRule{Name: "x", Pattern: "("}}, {What: "rule", Rule: &chatRule{Name: "x", Pattern: "a*"}}, {What: "rm", Person: "nobody@example.com"}} {
		if _, err := chatDo(bad, "Olga"); err == nil {
			t.Errorf("%+v was taken", bad)
		}
	}
	do(chatChange{What: "models", Models: []string{"qwen/qwen4-small"}})
	view := chatViewOf(context.Background(), time.Now())
	if len(view.List) != 1 || view.List[0].ID != "or:qwen/qwen4-small" || len(view.People) != 1 || view.People[0].Name != "Anna" {
		t.Errorf("%+v", view)
	}
	do(chatChange{What: "rm", Person: "anna@example.com"})
	if _, err := os.Stat(chatPersonDir(c.person)); err == nil {
		t.Error("her folder is still there")
	}
	if me, err := c.me(t.Context()); err != nil || me.SignedIn {
		t.Error("her session goes on")
	}
}
