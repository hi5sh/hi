package cli

import (
	"bytes"
	"context"
	"encoding/json"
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

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/socketmode"
)

// fakeIngestSource is Slack for the recorder.
type fakeIngestSource struct {
	mu       sync.Mutex
	history  []slack.Message // newest first, as Slack gives them
	threads  map[string][]slack.Message
	posts    []string
	calls    []string
	infoErr  error
	pageSize int
	// canvasList are the channel's canvases.
	canvasList []slackCanvasFile
}

func (f *fakeIngestSource) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeIngestSource) userName(id string) string {
	return map[string]string{"U1": "Anna", "U2": "Bo"}[id]
}

func (f *fakeIngestSource) download(url string, w io.Writer) error {
	_, err := io.WriteString(w, "bytes of "+url)
	return err
}

func (f *fakeIngestSource) page(channel, oldest, latest string) ([]slack.Message, bool, error) {
	f.record("page " + oldest + " " + latest)
	var out []slack.Message
	more := false
	for _, message := range f.history {
		if latest != "" && !appTSBefore(message.Timestamp, latest) || oldest != "" && !appTSBefore(oldest, message.Timestamp) {
			continue
		}
		if f.pageSize > 0 && len(out) == f.pageSize {
			more = true
			break
		}
		out = append(out, message)
	}
	return out, more, nil
}

func (f *fakeIngestSource) replies(channel, thread, oldest string) ([]slack.Message, error) {
	f.record("replies " + thread)
	return f.threads[thread], nil
}

func (f *fakeIngestSource) post(channel, text string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.posts = append(f.posts, channel+" "+text)
	return fmt.Sprintf("1800000000.%06d", len(f.posts)), nil
}

func (f *fakeIngestSource) postIn(channel, thread, text string) (string, error) {
	return f.post(channel, "(in "+thread+") "+text)
}

func (f *fakeIngestSource) info(channel string) (string, bool, error) {
	if f.infoErr != nil {
		return "", false, f.infoErr
	}
	return "prod-lamp", true, nil
}

func (f *fakeIngestSource) canvases(channel string) ([]slackCanvasFile, error) {
	f.record("canvases " + channel)
	return f.canvasList, nil
}

func (f *fakeIngestSource) postsSoFar() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.posts...)
}

func setupIngestTest(t *testing.T) {
	t.Helper()
	setupAppTest(t)
	root := t.TempDir()
	savedRoot := slackIngestRoot
	slackIngestRoot = func() string { return root }
	savedPace := slackIngestPace
	slackIngestPace = time.Millisecond
	t.Cleanup(func() { slackIngestRoot, slackIngestPace = savedRoot, savedPace })
}

func ingestMessage(ts, user, text string) slack.Message {
	var message slack.Message
	message.Timestamp, message.User, message.Text = ts, user, text
	return message
}

func TestSlackIngestFromTS(t *testing.T) {
	added := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	cases := map[string]string{
		"now": appSlackTS(added), "": appSlackTS(added), "all": "0",
		"30d": appSlackTS(added.Add(-30 * 24 * time.Hour)),
	}
	for from, want := range cases {
		if got, err := slackIngestFromTS(from, added); err != nil || got != want {
			t.Errorf("%q: %q, %v; want %q", from, got, err, want)
		}
	}
	if got, err := slackIngestFromTS("2026-01-02", added); err != nil || !strings.HasPrefix(got, "17") {
		t.Errorf("a date: %q, %v", got, err)
	}
	for _, bad := range []string{"forever", "0d", "-3d", "2026-1-2", "7"} {
		if _, err := slackIngestFromTS(bad, added); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

func TestSlackIngestPutEditDeleteRead(t *testing.T) {
	dir := t.TempDir()
	put := func(entry appChannelMessage) bool {
		t.Helper()
		new, err := slackIngestPut(dir, entry)
		if err != nil {
			t.Fatal(err)
		}
		return new
	}
	if !put(appChannelMessage{TS: "1790000000.000100", Name: "Anna", Text: "the lamp should dim"}) {
		t.Fatal("a new message wasn't new")
	}
	put(appChannelMessage{TS: "1790000060.000100", Thread: "1790000000.000100", Name: "Bo", Text: "to 5%?"})
	put(appChannelMessage{TS: "1790000120.000100", Name: "Anna", Text: "and a timer", Files: []appChannelFile{{ID: "F1", Name: "spec.pdf", Path: "files/F1-spec.pdf"}}})
	os.MkdirAll(filepath.Join(dir, "files"), 0o700)
	os.WriteFile(filepath.Join(dir, "files", "F1-spec.pdf"), []byte("pdf"), 0o600)
	if put(appChannelMessage{TS: "1790000000.000100", Name: "Anna", Text: "the lamp should dim"}) {
		t.Fatal("the same message again was new")
	}
	if put(appChannelMessage{TS: "1790000000.000100", Name: "Anna", Text: "the lamp should dim to 1%", Edited: "1790000300.000000"}) {
		t.Fatal("an edit was new")
	}
	messages, more, err := slackIngestRead(dir, "", "", "", 0)
	if err != nil || more || len(messages) != 3 || messages[0].Text != "the lamp should dim to 1%" {
		t.Fatalf("read %+v, %v, %v", messages, more, err)
	}
	thread, _, _ := slackIngestRead(dir, "", "", "1790000000.000100", 0)
	if len(thread) != 2 {
		t.Fatalf("the thread: %+v", thread)
	}
	first, more, _ := slackIngestRead(dir, "", "", "", 2)
	if len(first) != 2 || !more {
		t.Fatalf("a limit: %d, more %v", len(first), more)
	}
	rest, more, _ := slackIngestRead(dir, first[1].TS, "", "", 2)
	if len(rest) != 1 || more || rest[0].TS != "1790000120.000100" {
		t.Fatalf("the next page: %+v, %v", rest, more)
	}
	gone, found, err := slackIngestDelete(dir, "1790000120.000100")
	if err != nil || !found || gone.Text != "and a timer" {
		t.Fatalf("delete: %+v, %v, %v", gone, found, err)
	}
	if fileExists(filepath.Join(dir, "files", "F1-spec.pdf")) {
		t.Error("a deleted message's file stayed")
	}
	if left, _, _ := slackIngestRead(dir, "", "", "", 0); len(left) != 2 {
		t.Errorf("after delete: %+v", left)
	}
	if _, found, _ := slackIngestDelete(dir, "1790000999.000100"); found {
		t.Error("deleted a message that wasn't there")
	}
}

// slackIngestTestApps makes orders and payments on the server's bot, with
// orders recording C0PRODLAMP.
func slackIngestTestApps(t *testing.T, from string) {
	t.Helper()
	rms := appConfig{Name: "orders", Channel: "C0MECHRMS1", OpsChannel: "C0OPSFEED1", Slack: appSlackServer, Owners: []string{"U1"}, Developers: []string{"U2"},
		Members: defaultAppMembers(), Branch: "main"}
	if from != "" {
		rms.SlackIngest = []appSlackIngest{{Channel: "C0PRODLAMP", Name: "prod-lamp", Label: "lamp", From: from, AddedBy: "U1", Added: time.Now().UTC()}}
	}
	writeAppForAdmin(t, rms)
	writeAppForAdmin(t, appConfig{Name: "payments", Channel: "C0PAYMENT1", OpsChannel: "C0OPSFEED1", Slack: appSlackServer, Owners: []string{"U2"},
		Members: defaultAppMembers(), Branch: "main"})
}

// An app that's only away, as after hi server restore --no-apps before
// it moves in, gets no goodbye and no second welcome; hi app rm's gets
// its goodbye.
func TestSlackIngestAwayAppKeepsItsPlace(t *testing.T) {
	setupIngestTest(t)
	slackIngestTestApps(t, "now")
	source := &fakeIngestSource{}
	g := newSlackIngest(source, &bytes.Buffer{})
	g.sync(slackIngestSubs(""))
	if len(source.postsSoFar()) != 1 {
		t.Fatalf("the welcome: %q", source.postsSoFar())
	}
	config, _ := loadApp("orders")
	appFile := filepath.Join(appDir("orders"), "app.json")
	data, err := os.ReadFile(appFile)
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(appFile)
	g.sync(slackIngestSubs(""))
	if len(source.postsSoFar()) != 1 || len(loadSlackIngestChannel("C0PRODLAMP").Apps) != 1 {
		t.Fatalf("an away app: %q %+v", source.postsSoFar(), loadSlackIngestChannel("C0PRODLAMP"))
	}
	os.WriteFile(appFile, data, 0o600)
	g.sync(slackIngestSubs(""))
	if len(source.postsSoFar()) != 1 {
		t.Fatalf("welcomed again: %q", source.postsSoFar())
	}
	slackIngestMarkRemoved(config.Name)
	os.Remove(appFile)
	g.sync(slackIngestSubs(""))
	posts := source.postsSoFar()
	if len(posts) != 2 || !strings.Contains(posts[1], "The *orders* app doesn't listen here any more") || len(loadSlackIngestChannel("C0PRODLAMP").Apps) != 0 {
		t.Fatalf("the removed app's goodbye: %q", posts)
	}
	// A new app under its name: welcomed, and its mark gone.
	os.WriteFile(appFile, data, 0o600)
	g.sync(slackIngestSubs(""))
	if len(source.postsSoFar()) != 3 || fileExists(slackIngestRemovedFile("orders")) {
		t.Fatalf("the new one: %q", source.postsSoFar())
	}
}

func TestSlackIngestSubsSkipAppChannels(t *testing.T) {
	setupIngestTest(t)
	slackIngestTestApps(t, "now")
	config, _ := loadApp("orders")
	config.SlackIngest = append(config.SlackIngest, appSlackIngest{Channel: "C0PAYMENT1", From: "now"}, appSlackIngest{Channel: "C0OPSFEED1", From: "now"})
	saveApp(config)
	subs := slackIngestSubs("C0OPSFEED1")
	if len(subs) != 1 || len(subs["C0PRODLAMP"]) != 1 || subs["C0PRODLAMP"][0].App != "orders" || subs["C0PRODLAMP"][0].AppChannel != "C0MECHRMS1" {
		t.Fatalf("subs %+v", subs)
	}
}

func TestSlackIngestWelcomeRecordsAndGoodbye(t *testing.T) {
	setupIngestTest(t)
	slackIngestTestApps(t, "now")
	source := &fakeIngestSource{}
	var log bytes.Buffer
	g := newSlackIngest(source, &log)
	g.sync(slackIngestSubs(""))
	posts := source.postsSoFar()
	if len(posts) != 1 || !strings.Contains(posts[0], "C0PRODLAMP :wave: Hi there!") || !strings.Contains(posts[0], "*orders* app") ||
		!strings.Contains(posts[0], "(I don't respond to messages here)") || strings.Contains(posts[0], "lurker") || !strings.Contains(posts[0], "<@U1> added me for orders") {
		t.Fatalf("the welcome: %q", posts)
	}
	state := loadSlackIngestChannel("C0PRODLAMP")
	if state.Name != "prod-lamp" || !state.Private || state.Apps["orders"].Welcome == "" || state.Backfill.To != "" {
		t.Fatalf("channel.json %+v", state)
	}
	// Again: no second welcome.
	g.sync(slackIngestSubs(""))
	if len(source.postsSoFar()) != 1 {
		t.Fatalf("welcomed twice: %q", source.postsSoFar())
	}

	// A message, a reply with a file, an edit, a delete, as events.
	event := func(event map[string]any) {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{"event": event})
		if !g.take(socketmode.Request{Type: "events_api", Payload: payload}) {
			t.Fatalf("not taken: %v", event)
		}
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for i := 0; i < 200 && !ok(); i++ {
			time.Sleep(5 * time.Millisecond)
		}
		if !ok() {
			t.Fatalf("waited for %s", what)
		}
	}
	read := func() []appChannelMessage {
		messages, _, _ := slackIngestRead(slackIngestDir("C0PRODLAMP"), "", "", "", 0)
		return messages
	}
	event(map[string]any{"type": "message", "channel": "C0PRODLAMP", "user": "U1", "text": "Dimming must go to 1%", "ts": "1790000000.000100"})
	waitFor("the message", func() bool { return len(read()) == 1 })
	event(map[string]any{"type": "message", "subtype": "file_share", "channel": "C0PRODLAMP", "user": "U2", "text": "here's the spec", "ts": "1790000060.000100",
		"thread_ts": "1790000000.000100", "files": []map[string]any{{"id": "F0SPEC01", "name": "spec.pdf", "mimetype": "application/pdf", "size": 3, "url_private_download": "https://files.slack.com/spec.pdf"}}})
	waitFor("the reply", func() bool { return len(read()) == 2 })
	reply := read()[1]
	if reply.Thread != "1790000000.000100" || len(reply.Files) != 1 || reply.Files[0].ID != "F0SPEC01" ||
		!fileExists(filepath.Join(slackIngestDir("C0PRODLAMP"), reply.Files[0].Path)) {
		t.Fatalf("the reply %+v", reply)
	}
	event(map[string]any{"type": "message", "subtype": "message_changed", "channel": "C0PRODLAMP",
		"message": map[string]any{"user": "U1", "text": "Dimming must go to 0.5%", "ts": "1790000000.000100", "edited": map[string]any{"user": "U1", "ts": "1790000100.000000"}}})
	waitFor("the edit", func() bool { return read()[0].Text == "Dimming must go to 0.5%" })
	if read()[0].Edited != "1790000100.000000" {
		t.Errorf("edited: %+v", read()[0])
	}
	event(map[string]any{"type": "message", "subtype": "message_deleted", "channel": "C0PRODLAMP", "deleted_ts": "1790000060.000100"})
	waitFor("the delete", func() bool { return len(read()) == 1 })
	waitFor("the counts", func() bool {
		state := loadSlackIngestChannel("C0PRODLAMP")
		return state.Messages == 1 && state.Files == 0
	})

	// Events one right after another are applied in the order they came:
	// a message, forty edits, and at last its delete leave nothing, and a
	// message with forty edits has the last one's text.
	for i := range 40 {
		kind := map[string]any{"type": "message", "channel": "C0PRODLAMP", "user": "U1", "text": "draft 0", "ts": "1790000300.000100"}
		kept := map[string]any{"type": "message", "channel": "C0PRODLAMP", "user": "U1", "text": "kept 0", "ts": "1790000400.000100"}
		if i > 0 {
			kind = map[string]any{"type": "message", "subtype": "message_changed", "channel": "C0PRODLAMP",
				"message": map[string]any{"user": "U1", "text": fmt.Sprint("draft ", i), "ts": "1790000300.000100"}}
			kept = map[string]any{"type": "message", "subtype": "message_changed", "channel": "C0PRODLAMP",
				"message": map[string]any{"user": "U1", "text": fmt.Sprint("kept ", i), "ts": "1790000400.000100"}}
		}
		event(kind)
		event(kept)
	}
	event(map[string]any{"type": "message", "subtype": "message_deleted", "channel": "C0PRODLAMP", "deleted_ts": "1790000300.000100"})
	waitFor("the events", func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		return !g.working["C0PRODLAMP"]
	})
	if all := read(); len(all) != 2 || all[1].Text != "kept 39" {
		t.Fatalf("after a burst of events: %+v", all)
	}
	event(map[string]any{"type": "message", "subtype": "message_deleted", "channel": "C0PRODLAMP", "deleted_ts": "1790000400.000100"})
	waitFor("the delete", func() bool { return len(read()) == 1 })

	// An @-mention: an answer once an hour, in its thread.
	mention := map[string]any{"type": "app_mention", "channel": "C0PRODLAMP", "user": "U2", "text": "<@UHI> what's the spec?", "ts": "1790000200.000100"}
	event(mention)
	waitFor("the answer", func() bool { return len(source.postsSoFar()) == 2 })
	event(mention)
	time.Sleep(20 * time.Millisecond)
	posts = source.postsSoFar()
	if len(posts) != 2 || !strings.Contains(posts[1], "(in 1790000200.000100) :zipper_mouth_face: I only listen in this channel, for *orders*. To talk to me, ask in <#C0MECHRMS1>.") {
		t.Fatalf("the answer to a mention: %q", posts)
	}

	// Another channel's events are not the recorder's.
	payload, _ := json.Marshal(map[string]any{"event": map[string]any{"type": "message", "channel": "C0OTHER001", "text": "hi", "ts": "1790000300.000100"}})
	if g.take(socketmode.Request{Type: "events_api", Payload: payload}) {
		t.Error("took another channel's event")
	}

	// The owner removes it: a goodbye, and the log stays.
	config, _ := loadApp("orders")
	config.SlackIngest = nil
	saveApp(config)
	g.sync(slackIngestSubs(""))
	posts = source.postsSoFar()
	if len(posts) != 3 || !strings.Contains(posts[2], "The *orders* app doesn't listen here any more") {
		t.Fatalf("the goodbye: %q", posts)
	}
	if len(read()) != 1 || len(loadSlackIngestChannel("C0PRODLAMP").Apps) != 0 {
		t.Error("the log went with the app")
	}
	if g.take(socketmode.Request{Type: "events_api", Payload: payload}) {
		t.Error("still recording")
	}
}

func TestSlackIngestCatchUpAndBackfill(t *testing.T) {
	setupIngestTest(t)
	slackIngestTestApps(t, "all")
	now := time.Now()
	ts := func(ago time.Duration, n int) string {
		return appSlackTS(now.Add(-ago).Add(time.Duration(n) * time.Microsecond))
	}
	parent := ingestMessage(ts(2*time.Hour, 0), "U1", "new idea: a sunrise mode")
	parent.ReplyCount, parent.LatestReply = 1, ts(time.Hour, 0)
	old := ingestMessage(ts(400*24*time.Hour, 0), "U2", "the first requirement")
	oldThread := ingestMessage(ts(200*24*time.Hour, 0), "U1", "an old thread")
	oldThread.ReplyCount, oldThread.LatestReply = 1, ts(199*24*time.Hour, 0)
	source := &fakeIngestSource{pageSize: 2, history: []slack.Message{parent, ingestMessage(ts(3*time.Hour, 0), "U2", "sounds good"), oldThread, old},
		threads: map[string][]slack.Message{
			parent.Timestamp:    {parent, ingestMessage(ts(time.Hour, 0), "U2", "yes please")},
			oldThread.Timestamp: {oldThread, ingestMessage(ts(199*24*time.Hour, 0), "U2", "an old reply")},
		}}
	var log bytes.Buffer
	g := newSlackIngest(source, &log)
	g.sync(slackIngestSubs(""))
	state := loadSlackIngestChannel("C0PRODLAMP")
	if state.Backfill.To != "0" || state.Backfill.Done {
		t.Fatalf("no backfill for all: %+v", state.Backfill)
	}
	// More is new than one catch-up reads: the channel isn't said to be
	// level with Slack.
	slackIngestCatchPages, source.pageSize = 1, 1
	g.catchUp("C0PRODLAMP", now)
	slackIngestCatchPages, source.pageSize = 20, 2
	if state := loadSlackIngestChannel("C0PRODLAMP"); !state.Synced.IsZero() || state.Checked.IsZero() {
		t.Fatalf("a catch-up that was cut short: %+v", state)
	}
	g.catchUp("C0PRODLAMP", now)
	if state := loadSlackIngestChannel("C0PRODLAMP"); state.Synced.IsZero() {
		t.Fatalf("a whole catch-up: %+v", state)
	}
	messages, _, _ := slackIngestRead(slackIngestDir("C0PRODLAMP"), "", "", "", 0)
	if len(messages) != 3 {
		t.Fatalf("the catch-up logged %+v", messages)
	}
	g.backfillChannel(context.Background(), "C0PRODLAMP")
	messages, _, _ = slackIngestRead(slackIngestDir("C0PRODLAMP"), "", "", "", 0)
	if len(messages) != 6 || messages[0].Text != "the first requirement" {
		t.Fatalf("after the backfill: %+v\n%s", messages, log.String())
	}
	state = loadSlackIngestChannel("C0PRODLAMP")
	if !state.Backfill.Done || state.Messages != 6 || state.Backfill.Calls < 3 {
		t.Fatalf("the backfill's state: %+v", state)
	}
	views := appSlackIngestViews(mustLoadApp(t, "orders"))
	if len(views) != 1 || views[0].Messages != 6 || views[0].Backfill != "History read" || !views[0].Recording || views[0].Name != "prod-lamp" {
		t.Fatalf("views %+v", views)
	}
}

func TestSlackIngestGoneWhenHiWasRemoved(t *testing.T) {
	setupIngestTest(t)
	slackIngestTestApps(t, "now")
	source := &fakeIngestSource{infoErr: fmt.Errorf("not_in_channel")}
	g := newSlackIngest(source, io.Discard)
	g.sync(slackIngestSubs(""))
	if state := loadSlackIngestChannel("C0PRODLAMP"); !strings.Contains(state.Gone, "/invite @hi") || len(source.postsSoFar()) != 0 {
		t.Fatalf("gone: %+v, posts %q", state, source.postsSoFar())
	}
}

func mustLoadApp(t *testing.T, name string) appConfig {
	t.Helper()
	config, err := loadApp(name)
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func setupIngestAdd(t *testing.T) {
	t.Helper()
	setupIngestTest(t)
	slackIngestTestApps(t, "")
	savedToken, savedChannels, savedMember := appServerSlackToken, adminSlackChannels, appSlackIngestMember
	appServerSlackToken = func() (string, error) { return "xoxb-server", nil }
	adminSlackChannels = func(string) ([]adminSlackChannel, error) {
		return []adminSlackChannel{{ID: "C0PRODLAMP", Name: "prod-lamp", Private: true}, {ID: "C0MECHRMS1", Name: "orders"}, {ID: "C0PRODHUB1", Name: "prod-hub"}}, nil
	}
	appSlackIngestMember = func(token, channel, user string) bool { return user == "U1" && channel == "C0PRODLAMP" }
	t.Cleanup(func() {
		appServerSlackToken, adminSlackChannels, appSlackIngestMember = savedToken, savedChannels, savedMember
	})
}

func TestSlackIngestAddChecks(t *testing.T) {
	setupIngestAdd(t)
	now := time.Now()
	refusals := map[string]struct{ channel, by, from string }{
		"only the app's owners":     {"C0PRODLAMP", "U2", "now"},
		"isn't a Slack channel":     {"#prod-lamp", "U1", "now"},
		"the app's own channel":     {"C0MECHRMS1", "U1", "now"},
		"the payments app's own":    {"C0PAYMENT1", "U1", "now"},
		"/invite @hi":               {"C0NOTHERE1", "U1", "now"},
		"you must be in #prod-hub":  {"C0PRODHUB1", "U1", "now"},
		"from is now, 7d, 30d, 90d": {"C0PRODLAMP", "U1", "forever"},
	}
	for want, c := range refusals {
		if _, err := appSlackIngestAdd("orders", c.channel, c.by, "", c.from, now); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	added, err := appSlackIngestAdd("orders", "https://example.slack.com/archives/C0PRODLAMP", "U1", "lamp", "90d", now)
	if err != nil || added.Name != "prod-lamp" || added.From != "90d" || added.AddedBy != "U1" {
		t.Fatalf("add: %+v, %v", added, err)
	}
	if config := mustLoadApp(t, "orders"); len(config.SlackIngest) != 1 || config.SlackIngest[0].Label != "lamp" {
		t.Fatalf("app.json %+v", config.SlackIngest)
	}
	if _, err := appSlackIngestAdd("orders", "C0PRODLAMP", "U1", "", "now", now); err == nil || !strings.Contains(err.Error(), "already") {
		t.Errorf("twice: %v", err)
	}
	var out bytes.Buffer
	if err := appSlackIngestCommand([]string{"orders"}, &out); err != nil || !strings.Contains(out.String(), "#prod-lamp (C0PRODLAMP)") {
		t.Fatalf("list: %v\n%s", err, out.String())
	}
	out.Reset()
	if err := appSlackIngestCommand([]string{"orders", "remove", "prod-lamp"}, &out); err != nil || !strings.Contains(out.String(), "Its log stays") {
		t.Fatalf("remove: %v\n%s", err, out.String())
	}
	if config := mustLoadApp(t, "orders"); len(config.SlackIngest) != 0 {
		t.Fatal("still listed")
	}
	out.Reset()
	err = appSlackIngestCommand([]string{"orders", "add", "C0PRODLAMP", "--by", "U1", "--from", "all", "--yes"}, &out)
	if err != nil || !strings.Contains(out.String(), "posts a welcome there") || !strings.Contains(out.String(), "reads the history in the background") {
		t.Fatalf("add on the command line: %v\n%s", err, out.String())
	}
	if err := appSlackIngestCommand([]string{"orders", "add", "C0PRODHUB1", "--by", "U2"}, &out); err == nil || !strings.Contains(err.Error(), "isn't an owner") {
		t.Errorf("a developer's --by: %v", err)
	}
}

func TestSlackIngestReadAPI(t *testing.T) {
	setupIngestTest(t)
	slackIngestTestApps(t, "all")
	dir := slackIngestDir("C0PRODLAMP")
	os.MkdirAll(filepath.Join(dir, "files"), 0o700)
	now := time.Now()
	slackIngestPut(dir, appChannelMessage{TS: appSlackTS(now.Add(-40 * 24 * time.Hour)), Name: "Anna", Text: "old"})
	slackIngestPut(dir, appChannelMessage{TS: appSlackTS(now.Add(-time.Hour)), Name: "Bo", Text: "new", Files: []appChannelFile{{ID: "F0SPEC01", Name: "spec.pdf", Path: "files/F0SPEC01-spec.pdf"}}})
	os.WriteFile(filepath.Join(dir, "files", "F0SPEC01-spec.pdf"), []byte("%PDF"), 0o600)
	os.MkdirAll(filepath.Join(slackIngestDir("C0SECRET01"), "files"), 0o700)
	os.WriteFile(filepath.Join(slackIngestDir("C0SECRET01"), "files", "F0SECRET1-x.txt"), []byte("no"), 0o600)
	b := &appBroker{team: "orders"}
	handler := b.slackIngestHandler(knowledgeFromProduction)
	get := func(path string) (int, map[string]any, string) {
		t.Helper()
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest("GET", path, nil))
		var answer map[string]any
		json.Unmarshal(recorder.Body.Bytes(), &answer)
		return recorder.Code, answer, recorder.Body.String()
	}
	if code, answer, body := get("/hi/slack/channels"); code != 200 || !strings.Contains(body, `"id":"C0PRODLAMP"`) || answer["channels"] == nil {
		t.Fatalf("channels: %d %s", code, body)
	}
	if code, _, body := get("/hi/slack/messages?channel=C0PRODLAMP"); code != 200 || !strings.Contains(body, `"text":"new"`) || strings.Contains(body, `"old"`) {
		t.Fatalf("the last 7 days: %d %s", code, body)
	}
	if code, answer, body := get("/hi/slack/messages?channel=prod-lamp&since=all&limit=1"); code != 200 || !strings.Contains(body, `"text":"old"`) || answer["more"] != true {
		t.Fatalf("all, a page: %d %s", code, body)
	}
	if code, _, _ := get("/hi/slack/messages?channel=C0SECRET01&since=all"); code != http.StatusNotFound {
		t.Errorf("another channel: %d", code)
	}
	// No further back than this app's owners asked for, though the log,
	// which is one for every app that records the channel, has more.
	config := mustLoadApp(t, "orders")
	for i := range config.SlackIngest {
		config.SlackIngest[i].From = "7d"
	}
	saveApp(config)
	if code, _, body := get("/hi/slack/messages?channel=C0PRODLAMP&since=all"); code != 200 || !strings.Contains(body, `"text":"new"`) || strings.Contains(body, `"old"`) {
		t.Fatalf("further back than the app asked for: %d %s", code, body)
	}
	for i := range config.SlackIngest {
		config.SlackIngest[i].From = "all"
	}
	saveApp(config)
	if code, _, body := get("/hi/slack/files/F0SPEC01"); code != 200 || body != "%PDF" {
		t.Errorf("a file: %d %q", code, body)
	}
	if code, _, _ := get("/hi/slack/files/F0SECRET1"); code != http.StatusNotFound {
		t.Errorf("another channel's file: %d", code)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("POST", "/hi/slack/messages", nil))
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Errorf("a POST: %d", recorder.Code)
	}
	if env := appBoxOwnEnv("orders", appSlotProduction, 3000); env["HI_SLACK_URL"] != "http://127.0.0.1:3129/hi/slack" {
		t.Errorf("HI_SLACK_URL %q", env["HI_SLACK_URL"])
	}
	if _, err := os.Stat(slackIngestDir("C0PRODLAMP")); err != nil {
		t.Fatal(err)
	}
}

// A channel's record that can't be read is a private channel's, not a
// public one's: who may read it isn't known.
func TestSlackIngestBrokenRecordIsPrivate(t *testing.T) {
	setupAppTest(t)
	dir := slackIngestDir("C0BROKEN")
	os.MkdirAll(dir, 0o700)
	writeTestFile(t, filepath.Join(dir, slackIngestChannelFile), `{"name": "plans", "private": tr`, 0o600)
	if state := loadSlackIngestChannel("C0BROKEN"); !state.Private || state.ID != "C0BROKEN" || state.Apps == nil {
		t.Fatalf("%+v", state)
	}
	if state := loadSlackIngestChannel("C0NEVERSEEN"); state.Private {
		t.Fatal("a channel with no record yet reads as private")
	}
}
