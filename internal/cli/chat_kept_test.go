package cli

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// chatTestTerminal is hi chat, for someone who is connected.
func chatTestTerminal(t *testing.T, c *chatTester, first string, models ...chatModel) (*chatTerminal, *lockedBuffer) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	said := &lockedBuffer{}
	return &chatTerminal{client: c.chatClient, errOut: said, out: &lockedBuffer{}, in: strings.NewReader(""), models: models, defaultID: first}, said
}

// A chat whose model is gone waits for its person to choose another: the
// next may send it out of the org.
func TestChatTerminalKeepsAChatsModel(t *testing.T) {
	w := newChatWorld(t)
	w.answers(func(_ map[string]any, rw http.ResponseWriter, _ *http.Request) { chatStream(rw, 0.01, "Hello.") })
	c := w.login("U0ANNA0001")
	ctx, id := t.Context(), newChatID()
	const own = "own:office/demo"
	question := &chatMessage{ID: "first", Role: "user", Parts: []chatMessagePart{{T: "text", Text: "for the org only"}}}
	if _, err := c.save(ctx, "meta", id, "", chatMeta{Model: own, Title: "Test", Made: time.Now(), Changed: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.save(ctx, "chat", id, "", chatDocument{V: 1, Head: "first", Messages: map[string]*chatMessage{"first": question}}); err != nil {
		t.Fatal(err)
	}
	outside := chatModel{ID: chatTestModel, Name: "Sonnet", To: "OpenRouter", Group: "openrouter"}
	near := chatModel{ID: own + "-2", Name: "demo 2", Group: "own"}
	var gone errChatModelGone

	term, _ := chatTestTerminal(t, c, chatTestModel, outside, near)
	term.home.Model = chatTestModel // chosen once, for other chats
	if err := term.goOn(ctx, id, ""); !errors.As(err, &gone) || term.model != "" || !strings.Contains(err.Error(), "office/demo isn't") {
		t.Fatalf("%q %v", term.model, err)
	}
	if err := term.question(ctx, "Go on", nil); !errors.As(err, &gone) || w.models.count() != 0 {
		t.Fatalf("%v, %d calls", err, w.models.count())
	}
	// Opened from the list, it is shown, and says so.
	if _, err := term.slash(ctx, "/open 1"); !errors.As(err, &gone) || !strings.Contains(term.out.(*lockedBuffer).String(), "for the org only") {
		t.Errorf("%v", err)
	}
	if _, err := term.slash(ctx, "/new"); err != nil || term.model != chatTestModel {
		t.Errorf("a new chat: %q %v", term.model, err)
	}
	// A choice is one, and says where the chat goes.
	term, said := chatTestTerminal(t, c, chatTestModel, outside)
	term.goOn(ctx, id, "")
	if _, err := term.slash(ctx, "/model sonnet"); err != nil || term.model != chatTestModel || !strings.Contains(said.String(), "sends this whole chat so far to OpenRouter") {
		t.Errorf("%q %v %s", term.model, err, said)
	}
	if err := term.question(ctx, "Go on", nil); err != nil || w.models.count() == 0 {
		t.Errorf("%v", err)
	}
	if _, err := c.save(ctx, "meta", id, term.mrev, chatMeta{Model: own, Title: "Test", Made: time.Now(), Changed: time.Now()}); err != nil {
		t.Fatal(err)
	}
	term, said = chatTestTerminal(t, c, near.ID, outside, near)
	if err := term.goOn(ctx, id, chatTestModel); err != nil || term.model != chatTestModel || !strings.Contains(said.String(), "whole chat so far") {
		t.Errorf("--model: %q %v %s", term.model, err, said)
	}
	// One that is down is still the chat's.
	term, _ = chatTestTerminal(t, c, chatTestModel, outside, chatModel{ID: own, Group: "own", Down: "away"})
	term.home.Model = chatTestModel
	if err := term.goOn(ctx, id, ""); err != nil || term.model != own {
		t.Errorf("down: %q %v", term.model, err)
	}
}

// When the admin's first choice was one of the org's own and is gone, new
// chats don't begin outside.
func TestChatFirstModelStaysInTheOrg(t *testing.T) {
	outside, own, down := chatModel{ID: "or:lab/one", via: chatViaOpenRouter}, chatModel{ID: "own:office/b", via: chatViaOwn}, chatModel{ID: "own:office/c", via: chatViaOwn, Down: "away"}
	for _, one := range []struct {
		first string
		list  []chatModel
		want  string
	}{
		{"own:office/a", []chatModel{outside, own}, own.ID},
		{"own:office/a", []chatModel{outside}, ""},
		{"own:office/c", []chatModel{outside, down}, down.ID},
		{"", []chatModel{outside, own}, outside.ID},
		{"or:lab/gone", []chatModel{down, own, outside}, own.ID},
	} {
		if got := chatDefaultModel(chatConfig{Default: one.first}, one.list); got != one.want {
			t.Errorf("%q of %d: %q", one.first, len(one.list), got)
		}
	}
}

// What only the page knows is there after the terminal saved the chat, and
// what was taken out stays out.
func TestChatTerminalKeepsWhatThePageKnows(t *testing.T) {
	w := newChatWorld(t)
	w.answers(func(_ map[string]any, rw http.ResponseWriter, _ *http.Request) { chatStream(rw, 0.01, "Hello.") })
	c := w.login("U0ANNA0001")
	ctx, id := t.Context(), newChatID()
	if _, err := c.save(ctx, "meta", id, "", chatMeta{Model: chatTestModel, Title: "Test", Made: time.Now(), Changed: time.Now()}); err != nil {
		t.Fatal(err)
	}
	page := `{"v":1,"head":"first","later":{"a":[1]},"removed":["the code word"],"messages":{"first":{"id":"first","role":"user","at":"2026-12-28T11:00:00Z","mark":"x","parts":[
		{"t":"point","name":"Button","point":{"app":"loans-abc123","name":"Loans","new":true,"label":"Button \"Remind\"","page":"/","ref":{"tag":"button","n":1}}},
		{"t":"image","name":"pointed.png","file":"exampleimage","mime":"image/png","point":{"app":"stock-abc123","label":"Item","page":"/items","ref":{"tag":"li"}}},
		{"t":"text","text":"It says the code word","fresh":true},
		{"t":"file","name":"empty.txt","text":""}]}}}`
	if _, err := c.save(ctx, "chat", id, "", json.RawMessage(page)); err != nil {
		t.Fatal(err)
	}
	term, _ := chatTestTerminal(t, c, chatTestModel, chatModel{ID: chatTestModel})
	if err := term.goOn(ctx, id, ""); err != nil {
		t.Fatal(err)
	}
	if err := term.question(ctx, "Go on", nil); err != nil {
		t.Fatal(err)
	}
	var was, is map[string]any
	json.Unmarshal([]byte(page), &was)
	if _, err := c.load(ctx, "chat", id, &is); err != nil {
		t.Fatal(err)
	}
	first := func(doc map[string]any) any { return doc["messages"].(map[string]any)["first"] }
	if len(is["messages"].(map[string]any)) != 3 || !reflect.DeepEqual(first(was), first(is)) || !reflect.DeepEqual(was["later"], is["later"]) || !reflect.DeepEqual(was["removed"], is["removed"]) {
		t.Errorf("%v\nis now\n%v", was, is)
	}
	sent := w.models.all()
	if strings.Contains(sent, "the code word") || !strings.Contains(sent, "[removed]") || !strings.Contains(sent, "what I point at in the app loans-abc123") || !strings.Contains(sent, "Remind") {
		t.Error(sent)
	}
}

// The terminal goes on with the model that the page chose meanwhile, saves
// only what was chosen in it for good, and leaves the rest of the chat's
// record as it is.
func TestChatTerminalFollowsThePage(t *testing.T) {
	w := newChatWorld(t)
	var asked []any
	w.answers(func(body map[string]any, rw http.ResponseWriter, _ *http.Request) {
		asked = append(asked, body["model"])
		chatStream(rw, 0.01, "Hello.")
	})
	w.set(func(c *chatConfig) { c.Models = []string{"anthropic/claude-sonnet-9", "qwen/qwen4-small"} })
	c := w.login("U0ANNA0001")
	ctx, id := t.Context(), newChatID()
	const other = "or:qwen/qwen4-small"
	models := []chatModel{{ID: chatTestModel, Group: "openrouter"}, {ID: other, Group: "openrouter"}}
	mrev, err := c.save(ctx, "meta", id, "", json.RawMessage(`{"title":"Test","model":"`+other+`","made":"2026-12-28T11:00:00Z","changed":"2026-12-28T11:00:00Z","later":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.save(ctx, "chat", id, "", chatDocument{V: 1}); err != nil {
		t.Fatal(err)
	}
	now := func() (meta map[string]any) {
		if mrev, err = c.load(ctx, "meta", id, &meta); err != nil {
			t.Fatal(err)
		}
		return meta
	}
	asks := func(term *chatTerminal, want string) {
		t.Helper()
		if err := term.question(ctx, "Go on", nil); err != nil || asked[len(asked)-1] != strings.TrimPrefix(want, "or:") {
			t.Errorf("%v %v", asked, err)
		}
	}
	// --model is for this time.
	term, _ := chatTestTerminal(t, c, other, models...)
	if err := term.goOn(ctx, id, chatTestModel); err != nil {
		t.Fatal(err)
	}
	asks(term, chatTestModel)
	if meta := now(); meta["model"] != other || meta["later"] != 1.0 {
		t.Errorf("%v", meta)
	}
	// The page changes it, while the terminal has the chat open.
	term, said := chatTestTerminal(t, c, other, models...)
	if err := term.goOn(ctx, id, ""); err != nil {
		t.Fatal(err)
	}
	asks(term, other)
	meta := now()
	meta["model"] = chatTestModel
	if _, err := c.save(ctx, "meta", id, mrev, meta); err != nil {
		t.Fatal(err)
	}
	asks(term, chatTestModel)
	if !strings.Contains(said.String(), "changed on the page") || now()["model"] != chatTestModel {
		t.Errorf("%s %v", said, now())
	}
	// /model is for good.
	if _, err := term.slash(ctx, "/model qwen4-small"); err != nil {
		t.Fatal(err)
	}
	asks(term, other)
	if now()["model"] != other {
		t.Errorf("%v", now())
	}
}
