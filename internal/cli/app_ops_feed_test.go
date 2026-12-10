package cli

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A notice in the ops channel is its first line, cut at its first sentence
// when long, and the rest for its thread.
func TestAppOpsSplit(t *testing.T) {
	long := ":warning: The coder's ChatGPT sign-in expired, so it uses OpenRouter (openai/gpt-5) now, billed per token. It goes back to ChatGPT when the plan's limit resets, e.g. tomorrow."
	for _, c := range []struct{ text, head, rest string }{
		{"short", "short", ""},
		{":rotating_light: *Incident i-2 · production's app*\nbackfill stopped.", ":rotating_light: *Incident i-2 · production's app*", "backfill stopped."},
		{long, ":warning: The coder's ChatGPT sign-in expired, so it uses OpenRouter (openai/gpt-5) now, billed per token.", "It goes back to ChatGPT when the plan's limit resets, e.g. tomorrow."},
		{"A line that is long enough to cut, but its full stops are in <https://x.example.com/a. b|a link. here> and `code. here` and v2.6.3 and so on without an end",
			"A line that is long enough to cut, but its full stops are in <https://x.example.com/a. b|a link. here> and `code. here` and v2.6.3 and so on without an end", ""},
	} {
		head, rest := appOpsSplit(c.text)
		if head != c.head || rest != c.rest {
			t.Errorf("%q:\n head %q\n rest %q", c.text, head, rest)
		}
	}
}

// In the server's ops feed, a notice names its app, its line's thread is
// the app's, and the detail goes in that thread.
func TestAppPostOpsInTheFeed(t *testing.T) {
	setupAppTest(t)
	ts1, ts2 := appFeedTestTS(100), appFeedTestTS(200)
	var calls []string
	poster := appOpsPoster{
		post: func(text string) (string, error) {
			calls = append(calls, "post "+text)
			return ts1, nil
		},
		postIn: func(thread, text string) error {
			calls = append(calls, "postIn "+thread+" "+text)
			return nil
		},
	}
	ts, err := appPostOps(poster, "payments", true, ":broom: hi removed a box.\nIt kept the workers.")
	if err != nil || ts != ts1 {
		t.Fatal(ts, err)
	}
	if strings.Join(calls, "|") != "post *payments* · :broom: hi removed a box.|postIn "+ts1+" It kept the workers." {
		t.Fatal(calls)
	}
	if !appOwnsOpsThread("payments", ts) || appOwnsOpsThread("mech", ts) || appOwnsOpsThread("payments", ts2) {
		t.Fatal("the thread isn't payments's alone")
	}
	// In an app's own ops channel: no name, and no thread kept.
	calls = nil
	appPostOps(poster, "mech", false, "one line")
	if strings.Join(calls, "|") != "post one line" || appOwnsOpsThread("mech", ts) {
		t.Fatal(calls)
	}
	// Threads older than 90 days are no one's.
	old := appSlackTS(time.Now().Add(-100 * 24 * time.Hour))
	appNoteOpsThread("payments", old)
	if appOwnsOpsThread("payments", old) {
		t.Fatal("an old thread stays the app's")
	}
}

// In the ops feed, events go by thread: to the app whose thread it is, or
// whose name a new message to @hi starts with; the rest is the server's.
func TestSlackRouterOpsFeed(t *testing.T) {
	setupAppTest(t)
	ts1, ts2 := appFeedTestTS(100), appFeedTestTS(200)
	appNoteOpsThread("payments", ts1)
	appNoteOpsThread("mech", ts2)
	r := &slackRouter{channels: map[string]string{"C1": "payments", "C3": "mech"}, feed: "CF", feedApps: []string{"mech", "payments"}}
	for _, c := range []struct{ name, kind, payload, app string }{
		{"a reply in payments's thread", "events_api", `{"event":{"type":"message","channel":"CF","ts":"1764500001.000001","thread_ts":"` + ts1 + `","text":"why?"}}`, "payments"},
		{"a mention in mech's thread", "events_api", `{"event":{"type":"app_mention","channel":"CF","ts":"1764500001.000002","thread_ts":"` + ts2 + `","text":"<@U0HI> why?"}}`, "mech"},
		{"a reaction on payments's line", "events_api", `{"event":{"type":"reaction_added","item":{"channel":"CF","ts":"` + ts1 + `"}}}`, "payments"},
		{"a thread of no app", "events_api", `{"event":{"type":"app_mention","channel":"CF","ts":"1764500001.000003","thread_ts":"1764500000.000900","text":"<@U0HI> hi"}}`, ""},
		{"a new message to no app", "events_api", `{"event":{"type":"app_mention","channel":"CF","ts":"1764500001.000004","text":"<@U0HI> what is this?"}}`, ""},
		{"hi's own line", "events_api", `{"event":{"type":"message","channel":"CF","ts":"1764500001.000005","bot_id":"B1","text":"*payments* · ok"}}`, ""},
		{"a button on mech's line", "interactive", `{"type":"block_actions","channel":{"id":"CF"},"container":{"channel_id":"CF","message_ts":"` + ts2 + `"}}`, "mech"},
		{"a button elsewhere in the feed", "interactive", `{"type":"block_actions","channel":{"id":"CF"},"container":{"channel_id":"CF","message_ts":"1764500000.000900"}}`, ""},
		{"payments's own channel still", "events_api", `{"event":{"type":"message","channel":"C1","text":"hi"}}`, "payments"},
	} {
		if app, _ := r.route(slackTestRequest(c.kind, "e", c.payload)); app != c.app {
			t.Errorf("%s: %q", c.name, app)
		}
	}
	// "@hi mech: …" is mech's, and its thread is mech's from then on.
	new := `{"event":{"type":"app_mention","channel":"CF","ts":"` + appFeedTestTS(300) + `","text":"<@U0HI> mech: why is it slow?"}}`
	if app, _ := r.route(slackTestRequest("events_api", "e", new)); app != "mech" || !appOwnsOpsThread("mech", appFeedTestTS(300)) {
		t.Fatal(app)
	}
	reply := `{"event":{"type":"message","channel":"CF","ts":"1764500002.000002","thread_ts":"` + appFeedTestTS(300) + `","text":"and?"}}`
	if app, _ := r.route(slackTestRequest("events_api", "e", reply)); app != "mech" {
		t.Fatal(app)
	}
}

// A lead in the ops feed answers in its own threads, and reaches nothing
// else there: not the channel's history, not another app's threads, not a
// new post.
func TestBoxSlackOpsFeedRefusals(t *testing.T) {
	dir := t.TempDir()
	env := filepath.Join(dir, boxSlackEnv)
	os.WriteFile(env, []byte("SLACK_BOT_TOKEN=xoxb-server\n"+boxSlackSharedKey+"=1\n"+boxSlackSharedChannels([]string{"C1", "CF"}, "CF")), 0o600)
	mine := appFeedTestTS(100)
	os.WriteFile(filepath.Join(dir, appOpsThreadsFile), []byte(mine+"\n1764500000.000100\n"), 0o600)
	s := &boxSlackSwap{env: env}
	// What the server gave it: a person's message in its thread.
	s.noteFeedFrame([]byte(`{"envelope_id":"e","payload":{"event":{"type":"message","channel":"CF","ts":"1764500003.000001","thread_ts":"` + mine + `"}}}`))
	// What it posted in its thread.
	s.noteFeedPost([]byte(`{"ok":true,"channel":"CF","ts":"1764500004.000001"}`))
	call := func(method string, params url.Values) string {
		r, _ := http.NewRequest(http.MethodPost, "https://slack.com/api/"+method, strings.NewReader(params.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Authorization", "Bearer "+boxSlackBotPlacehold)
		return s.refuse("slack.com", r)
	}
	for _, c := range []struct {
		method string
		params url.Values
		ok     bool
	}{
		{"chat.postMessage", url.Values{"channel": {"CF"}, "thread_ts": {mine}, "text": {"on it"}}, true},
		{"chat.postMessage", url.Values{"channel": {"CF"}, "text": {"a new post"}}, false},
		{"chat.postMessage", url.Values{"channel": {"CF"}, "thread_ts": {"1764500000.000999"}, "text": {"another app's"}}, false},
		{"chat.postMessage", url.Values{"channel": {"C1"}, "text": {"its own channel"}}, true},
		{"conversations.replies", url.Values{"channel": {"CF"}, "ts": {mine}}, true},
		{"conversations.replies", url.Values{"channel": {"CF"}, "ts": {"1764500000.000999"}}, false},
		{"conversations.history", url.Values{"channel": {"CF"}}, false},
		{"conversations.info", url.Values{"channel": {"CF"}}, true},
		{"reactions.add", url.Values{"channel": {"CF"}, "timestamp": {"1764500003.000001"}, "name": {"eyes"}}, true},
		{"reactions.add", url.Values{"channel": {"CF"}, "timestamp": {"1764500009.000001"}, "name": {"eyes"}}, false},
		{"chat.update", url.Values{"channel": {"CF"}, "ts": {"1764500004.000001"}, "text": {"edited"}}, true},
		{"chat.delete", url.Values{"channel": {"CF"}, "ts": {"1764500009.000001"}}, false},
		{"assistant.threads.setStatus", url.Values{"channel_id": {"CF"}, "thread_ts": {mine}, "status": {"thinking"}}, true},
		{"pins.add", url.Values{"channel": {"CF"}, "timestamp": {mine}}, false},
	} {
		why := call(c.method, c.params)
		if (why == "") != c.ok {
			t.Errorf("%s %v: %q", c.method, c.params, why)
		}
	}
	// A thread from a year ago is no one's.
	if s.ownsThread("1764500000.000100") {
		t.Fatal("the file's old thread")
	}
}

// slack.env takes the app's channels anew, and which is the feed.
func TestBoxSlackSetChannels(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, boxSlackEnv), []byte("SLACK_BOT_TOKEN=xoxb-server\n"+boxSlackSharedKey+"=1\n"+boxSlackSharedChannels([]string{"C1", "C2"}, "")), 0o600)
	if err := boxSlackSetChannels(dir, []string{"C1", "CF"}, "CF"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, boxSlackEnv))
	if string(data) != "SLACK_BOT_TOKEN=xoxb-server\n"+boxSlackSharedKey+"=1\n"+boxSlackChannelsKey+"=C1,CF\n"+boxSlackFeedKey+"=CF\n" {
		t.Fatalf("%s", data)
	}
}

// appFeedTestTS is a Slack timestamp of today, n microseconds into it.
func appFeedTestTS(n int) string {
	return fmt.Sprintf("%d.%06d", time.Now().Truncate(24*time.Hour).Unix(), n)
}

// The ops channel is set on the server: every app on its Slack app moves
// with it, the router takes it at once, and it can't go off.
func TestSetOpsChannel(t *testing.T) {
	ts := newTestServer(t)
	withSlack(t, ts)
	previousSlack, previousInvite := appSlack, appSlackInvite
	t.Cleanup(func() { appSlack, appSlackInvite = previousSlack, previousInvite })
	appSlack = fakeAppSlack{}
	appSlackInvite = func(token, channel string, people []string) error { return nil }
	for _, app := range []struct {
		name, channel, ops string
		own                bool
	}{{"payments", "C0PAT", "C0FEED", false}, {"mech", "C0MECH", "C0MECHOPS", false}, {"orders", "C0ORD", "C0ORDOPS", true}} {
		config := testAppConfig()
		config.Name, config.Channel, config.OpsChannel, config.OpsOwn, config.Slack = app.name, app.channel, app.ops, app.own, appSlackServer
		os.MkdirAll(appKeysDir(app.name), 0o700)
		os.WriteFile(filepath.Join(appKeysDir(app.name), boxSlackEnv), []byte("SLACK_BOT_TOKEN=x\n"+boxSlackSharedKey+"=1\n"+boxSlackSharedChannels([]string{app.channel, app.ops}, "")), 0o600)
		if err := saveApp(config); err != nil {
			t.Fatal(err)
		}
	}
	router := newSlackRouter(ts.server.bridge())
	ts.server.bridge().router = router
	t.Cleanup(router.close)
	if _, err := ts.server.setOpsChannel("C0MECH"); err == nil || !strings.Contains(err.Error(), "app channel of mech") {
		t.Fatal(err)
	}
	if _, err := ts.server.setOpsChannel("C0ORDOPS"); err == nil || !strings.Contains(err.Error(), "App Ops channel of orders") {
		t.Fatal(err)
	}
	if _, err := ts.server.setOpsChannel("off"); err == nil {
		t.Fatal("the ops channel went off")
	}
	// Every app on @hi moves to it, mech from its own ops channel too.
	text, err := ts.server.setOpsChannel("C0FEED")
	if err != nil || !strings.Contains(text, "mech moved") {
		t.Fatal(text, err)
	}
	env, _ := os.ReadFile(filepath.Join(appKeysDir("mech"), boxSlackEnv))
	if router.feed != "C0FEED" || strings.Join(slices.Sorted(slices.Values(router.feedApps)), ",") != "mech,payments" || !strings.Contains(string(env), boxSlackFeedKey+"=C0FEED") {
		t.Fatalf("router %q %v, env %s", router.feed, router.feedApps, env)
	}
	if config, _ := loadSlackConfig(ts.dir); config.Channel != "C0FEED" || config.OpsChannel != "" || ts.server.bridge().channel() != "C0FEED" {
		t.Fatal(config, ts.server.bridge().channel())
	}
	text, err = ts.server.setOpsChannel("C0NEWOPS")
	if err != nil || !strings.Contains(text, "mech, payments moved") {
		t.Fatal(text, err)
	}
	payments, _ := loadApp("payments")
	mech, _ := loadApp("mech")
	orders, _ := loadApp("orders")
	if payments.OpsChannel != "C0NEWOPS" || mech.OpsChannel != "C0NEWOPS" || router.feed != "C0NEWOPS" {
		t.Fatal(payments.OpsChannel, mech.OpsChannel, router.feed)
	}
	// An app with an App Ops channel of its own keeps it, and the router
	// gives it that channel.
	if orders.OpsChannel != "C0ORDOPS" || router.channels["C0ORDOPS"] != "orders" || slices.Contains(router.feedApps, "orders") {
		t.Fatal(orders.OpsChannel, router.channels, router.feedApps)
	}
}

// A server with the two channels of before, approvals and the ops feed,
// keeps the feed alone.
func TestSlackConfigOneChannel(t *testing.T) {
	ts := newTestServer(t)
	if err := saveSlackConfig(ts.dir, slackConfig{BotToken: "xoxb", AppToken: "xapp", Channel: "C0ADMIN", OpsChannel: "C0OPS"}); err != nil {
		t.Fatal(err)
	}
	config, err := loadSlackConfig(ts.dir)
	if err != nil || config.Channel != "C0OPS" || config.OpsChannel != "" {
		t.Fatal(config, err)
	}
	if appServerOpsFeed := config.Channel; appServerOpsFeed != "C0OPS" {
		t.Fatal(appServerOpsFeed)
	}
}
