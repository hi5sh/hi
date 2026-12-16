package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slack-go/slack/socketmode"
)

func slackTestRequest(kind, envelope, payload string) socketmode.Request {
	return socketmode.Request{Type: kind, EnvelopeID: envelope, Payload: json.RawMessage(payload), AcceptsResponsePayload: kind != "events_api"}
}

// Each event goes to the app whose channel it is in; /hi to the app it
// names, or to the channel's app for an app's words; the rest is the
// server's.
func TestSlackRouterRoutes(t *testing.T) {
	r := &slackRouter{channels: map[string]string{"C1": "payments", "C2": "payments", "C3": "mech"}}
	for _, c := range []struct {
		name, kind, payload, app, has string
	}{
		{"a message", "events_api", `{"event":{"type":"message","channel":"C1","text":"hi"}}`, "payments", `"envelope_id":"e"`},
		{"a reaction", "events_api", `{"event":{"type":"reaction_added","item":{"channel":"C3"}}}`, "mech", ""},
		{"another channel", "events_api", `{"event":{"type":"message","channel":"C9"}}`, "", ""},
		{"the Home tab", "events_api", `{"event":{"type":"app_home_opened","channel":"C1"}}`, "", ""},
		{"/hi payments dev", "slash_commands", `{"command":"/hi","text":"payments dev","channel_id":"C9"}`, "payments", `"command":"/hi-payments","text":"dev"`},
		{"/hi dev in its channel", "slash_commands", `{"command":"/hi","text":"dev","channel_id":"C3"}`, "mech", `"command":"/hi-mech"`},
		{"/hi in its channel", "slash_commands", `{"command":"/hi","text":"","channel_id":"C1"}`, "payments", ""},
		{"/hi link alone", "slash_commands", `{"command":"/hi","text":"link","channel_id":"C1"}`, "payments", ""},
		{"/hi link <user>", "slash_commands", `{"command":"/hi","text":"link bob","channel_id":"C1"}`, "", ""},
		{"/hi status", "slash_commands", `{"command":"/hi","text":"status","channel_id":"C1"}`, "", ""},
		{"/hi dev here in its channel", "slash_commands", `{"command":"/hi","text":"dev here","channel_id":"C3"}`, "", ""},
		{"/hi payments dev here", "slash_commands", `{"command":"/hi","text":"payments dev here","channel_id":"C9"}`, "", ""},
		{"/hi dev elsewhere", "slash_commands", `{"command":"/hi","text":"dev","channel_id":"C9"}`, "", ""},
		{"a button in a channel", "interactive", `{"type":"block_actions","channel":{"id":"C2"}}`, "payments", ""},
		{"a button on the Home tab", "interactive", `{"type":"block_actions","container":{"type":"view"}}`, "", ""},
		{"a form", "interactive", `{"type":"view_submission","channel":{"id":"C1"}}`, "", ""},
	} {
		app, frame := r.route(slackTestRequest(c.kind, "e", c.payload))
		if app != c.app || !strings.Contains(string(frame), c.has) {
			t.Errorf("%s: %q %s", c.name, app, frame)
		}
	}
}

// The server's socket for an app: its lead connects through its proxy,
// gets the envelopes, and answers commands; when it isn't there, people
// hear so.
func TestSlackRouterHandsLeadsTheirEvents(t *testing.T) {
	ts := newTestServer(t)
	fake := withSlack(t, ts)
	// The server's ops channel is a channel of its own, not an app's.
	ts.server.bridge().mu.Lock()
	ts.server.bridge().config.Channel = "C0OPS"
	ts.server.bridge().mu.Unlock()
	config := testAppConfig()
	config.Name, config.Channel, config.OpsChannel, config.Slack = "payments", "C1", "C2", appSlackServer
	os.MkdirAll(appDir("payments"), 0o700)
	if err := saveApp(config); err != nil {
		t.Fatal(err)
	}
	other := testOwnSlackConfig()
	other.Name, other.Channel = "ledger", "C7" // its own Slack app: not routed
	os.MkdirAll(appDir("ledger"), 0o700)
	saveApp(other)
	router := newSlackRouter(ts.server.bridge())
	ts.server.bridge().router = router
	router.refresh()
	t.Cleanup(router.close)
	if apps := router.apps(); strings.Join(apps, ",") != "payments" {
		t.Fatalf("apps: %v", apps)
	}
	var mu sync.Mutex
	var acks []string
	ack := func(request socketmode.Request, payload ...interface{}) {
		data, _ := json.Marshal(payload)
		mu.Lock()
		acks = append(acks, request.EnvelopeID+" "+string(data))
		mu.Unlock()
	}
	acked := func() string {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(acks, "\n")
	}

	// No lead yet: a command hears it isn't running; a mention, once.
	ts.server.bridge().dispatch(socketmode.Event{Type: socketmode.EventTypeSlashCommand,
		Request: ptr(slackTestRequest("slash_commands", "s0", `{"command":"/hi","text":"payments dev","channel_id":"C9"}`))}, ack)
	eventually(t, ts, "the command's answer", func() bool {
		return strings.Contains(acked(), "s0 [{\"response_type\":\"ephemeral\",\"text\":\"The payments app's lead isn't running")
	})
	mention := `{"event":{"type":"app_mention","channel":"C1","ts":"5.1","text":"<@UHI> help"}}`
	ts.server.bridge().dispatch(socketmode.Event{Type: socketmode.EventTypeEventsAPI, Request: ptr(slackTestRequest("events_api", "m0", mention))}, ack)
	ts.server.bridge().dispatch(socketmode.Event{Type: socketmode.EventTypeEventsAPI, Request: ptr(slackTestRequest("events_api", "m1", mention))}, ack)
	eventually(t, ts, "one notice in the thread", func() bool {
		_, _, threads, _ := fake.snapshot()
		return len(threads) == 1 && strings.Contains(threads[0], "5.1: The payments app's lead isn't running")
	})

	// The lead connects: hello, then its channels' events, and its answer
	// to a command is Slack's ack.
	conn, err := net.Dial("unix", appSlackSocketPath("payments"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	lines := bufio.NewReader(conn)
	next := func() string {
		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		line, err := lines.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		return line
	}
	if hello := next(); !strings.Contains(hello, `"type":"hello"`) {
		t.Fatal(hello)
	}
	ts.server.bridge().dispatch(socketmode.Event{Type: socketmode.EventTypeEventsAPI,
		Request: ptr(slackTestRequest("events_api", "e1", `{"event":{"type":"message","channel":"C2","text":"deploy?"}}`))}, ack)
	if frame := next(); !strings.Contains(frame, `"envelope_id":"e1"`) || !strings.Contains(frame, `"type":"events_api"`) {
		t.Fatal(frame)
	}
	eventually(t, ts, "the event acked at once", func() bool { return strings.Contains(acked(), "e1 null") })
	// A message and its edit (a link's preview) reach the lead in Slack's
	// order: it takes an edit that comes first for another message.
	for i := range 20 {
		ts.server.bridge().dispatch(socketmode.Event{Type: socketmode.EventTypeEventsAPI,
			Request: ptr(slackTestRequest("events_api", fmt.Sprintf("o%d", i), `{"event":{"type":"message","channel":"C1","text":"hi"}}`))}, ack)
	}
	for i := range 20 {
		if frame := next(); !strings.Contains(frame, fmt.Sprintf(`"envelope_id":"o%d"`, i)) {
			t.Fatalf("event %d: %s", i, frame)
		}
	}
	ts.server.bridge().dispatch(socketmode.Event{Type: socketmode.EventTypeSlashCommand,
		Request: ptr(slackTestRequest("slash_commands", "s1", `{"command":"/hi","text":"dev","channel_id":"C1"}`))}, ack)
	if frame := next(); !strings.Contains(frame, `"command":"/hi-payments"`) {
		t.Fatal(frame)
	}
	conn.Write([]byte(`{"envelope_id":"s1","payload":{"response_type":"ephemeral","text":"One moment…"}}` + "\n"))
	eventually(t, ts, "the lead's answer acked", func() bool {
		return strings.Contains(acked(), `s1 [{"response_type":"ephemeral","text":"One moment…"}]`)
	})

	// Another app's channel, and the server's own command, stay the
	// server's.
	ts.server.bridge().dispatch(socketmode.Event{Type: socketmode.EventTypeEventsAPI,
		Request: ptr(slackTestRequest("events_api", "e2", `{"event":{"type":"message","channel":"C7"}}`))}, ack)
	eventually(t, ts, "the server's own event acked", func() bool { return strings.Contains(acked(), "e2 null") })

	// The app leaves the server's bot: its socket goes.
	config.Slack = ""
	saveApp(config)
	router.refresh()
	if _, err := os.Stat(appSlackSocketPath("payments")); !os.IsNotExist(err) {
		t.Fatal("the socket stayed", err)
	}
}

func ptr[T any](value T) *T { return &value }

// Slack's hello says how many programs hold the server's Slack app: with
// two, each gets only some of the events, and the ops channel hears it
// once a day.
func TestSlackHelloWarnsOfASharedApp(t *testing.T) {
	ts := newTestServer(t)
	fake := withSlack(t, ts)
	ack := func(socketmode.Request, ...interface{}) {}
	hello := func(n int) {
		ts.server.bridge().dispatch(socketmode.Event{Type: socketmode.EventTypeHello,
			Request: &socketmode.Request{Type: socketmode.RequestTypeHello, NumConnections: n}}, ack)
	}
	posts := func() string {
		ts.server.bridge().flush()
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return strings.Join(fake.posts, "\n")
	}
	hello(1)
	if got := posts(); got != "" {
		t.Fatalf("one connection is no warning: %q", got)
	}
	// One hello that counts two may count this server's last connection:
	// it connects again a minute later, and one is no warning.
	reconnected := make(chan bool, 1)
	ts.server.bridge().mu.Lock()
	ts.server.bridge().reconnect = func() { reconnected <- true }
	ts.server.bridge().mu.Unlock()
	saved := slackSharedRecheck
	slackSharedRecheck = time.Millisecond
	t.Cleanup(func() { slackSharedRecheck = saved })
	hello(2)
	select {
	case <-reconnected:
	case <-time.After(5 * time.Second):
		t.Fatal("it didn't connect again to count again")
	}
	hello(1)
	hello(2)
	<-reconnected
	if got := posts(); got != "" {
		t.Fatalf("a hello now and then that counts two is no warning: %q", got)
	}
	// Two in a row are another program.
	hello(2)
	hello(2)
	got := posts()
	if strings.Count(got, "2 programs are connected") != 1 || !strings.Contains(got, "hi server slack manifest") {
		t.Fatalf("one warning a day: %q", got)
	}
	ts.server.bridge().noteConnections(3, time.Now().Add(slackSharedWarnEvery+time.Minute))
	if got := posts(); !strings.Contains(got, "3 programs are connected") {
		t.Fatalf("again a day later: %q", got)
	}
}

// hi server slack off keeps the tokens and holds no connection; on
// connects again. Off is refused while an app is on the server's bot.
func TestSlackOffKeepsTheTokens(t *testing.T) {
	ts := newTestServer(t)
	withSlack(t, ts)
	var out strings.Builder
	if err := orgSlackOnOff(ts.dir, false, &out); err != nil || !strings.Contains(out.String(), "is off; its tokens stay") {
		t.Fatalf("off: %v %q", err, out.String())
	}
	config, err := loadSlackConfig(ts.dir)
	if err != nil || config == nil || !config.Off || config.BotToken != "xoxb-test" {
		t.Fatalf("saved: %+v %v", config, err)
	}
	ts.server.setBridge(nil)
	if err := ts.server.startSlack(context.Background()); err != nil || ts.server.bridge() != nil {
		t.Fatalf("an off server connects: %v %v", err, ts.server.bridge())
	}
	out.Reset()
	if err := orgSlackOnOff(ts.dir, true, &out); err != nil || !strings.Contains(out.String(), "is on") {
		t.Fatalf("on: %v %q", err, out.String())
	}
	if config, _ := loadSlackConfig(ts.dir); config.Off {
		t.Fatal("still off")
	}

	app := testAppConfig()
	app.Name, app.Channel, app.Slack = "payments", "C1", appSlackServer
	os.MkdirAll(appDir("payments"), 0o700)
	if err := saveApp(app); err != nil {
		t.Fatal(err)
	}
	if err := orgSlackOnOff(ts.dir, false, &out); err == nil || !strings.Contains(err.Error(), "payments") {
		t.Fatalf("off with an app on it: %v", err)
	}
}

// Two apps name one channel (a hand-edited app.json). The channel goes
// to one of them; the other keeps its own channels and its socket.
func TestSlackRouterTwoAppsOnOneChannel(t *testing.T) {
	ts := newTestServer(t)
	withSlack(t, ts)
	ts.server.bridge().mu.Lock()
	ts.server.bridge().config.Channel = "C0OPS"
	ts.server.bridge().mu.Unlock()
	for _, each := range []struct{ name, channel, ops string }{{"payments", "C1", "C2"}, {"zeta", "C1", "C8"}} {
		config := testAppConfig()
		config.Name, config.Channel, config.OpsChannel, config.Slack = each.name, each.channel, each.ops, appSlackServer
		os.MkdirAll(appDir(each.name), 0o700)
		if err := saveApp(config); err != nil {
			t.Fatal(err)
		}
	}
	router := newSlackRouter(ts.server.bridge())
	t.Cleanup(router.close)
	for range 8 { // the apps come in any order
		router.refresh()
		router.mu.Lock()
		channels := maps.Clone(router.channels)
		router.mu.Unlock()
		if channels["C1"] != "payments" || channels["C2"] != "payments" || channels["C8"] != "zeta" {
			t.Fatalf("channels: %v", channels)
		}
		if apps := router.apps(); strings.Join(apps, ",") != "payments,zeta" {
			t.Fatalf("sockets: %v", apps)
		}
	}
}

// A slash command that waits on Slack doesn't hold the connection's
// reader: the next event is read while it waits.
func TestASlowSlashCommandLeavesTheReaderFree(t *testing.T) {
	release, done := make(chan struct{}), make(chan struct{})
	slackOffReaderLive(func() {
		<-release
		close(done)
	})
	// Back here while the work still waits: the reader is free.
	select {
	case <-done:
		t.Fatal("the work ran before it was let go")
	default:
	}
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the work never ran")
	}
}
