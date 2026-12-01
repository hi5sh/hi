package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slack-go/slack"
)

type fakeTeamChannel struct {
	dms      map[string][]slack.Message // by person, oldest first
	messages []slack.Message
	threads  map[string][]slack.Message
	calls    []string
	// mu guards calls: the broker's goroutines, such as a sign-in's, write
	// them while a test reads.
	mu sync.Mutex
	// updateErr is what updateBlocks answers, such as message_not_found.
	updateErr string
}

func (f *fakeTeamChannel) history(channel, oldest string) ([]slack.Message, error) {
	f.record("history " + channel)
	var out []slack.Message
	for _, message := range f.messages {
		if appTSBefore(oldest, message.Timestamp) {
			out = append(out, message)
		}
	}
	return out, nil
}

func (f *fakeTeamChannel) replies(channel, thread, oldest string) ([]slack.Message, error) {
	f.record("replies " + thread + " " + oldest)
	return f.threads[thread], nil
}

func (f *fakeTeamChannel) userName(id string) string {
	return map[string]string{"U1": "Anna", "U2": "Bo", "U07ANNA01": "Anna"}[id]
}

func (f *fakeTeamChannel) post(channel, text string) (string, error) {
	f.record("post " + channel + " " + text)
	return fmt.Sprintf("1700000000.%06d", f.count()), nil
}

func (f *fakeTeamChannel) postIn(channel, thread, text string) (string, error) {
	f.record("postIn " + channel + " " + thread + " " + text)
	return fmt.Sprintf("1700000000.%06d", f.count()), nil
}

func (f *fakeTeamChannel) upload(channel, thread, path, title string) error {
	f.record("upload " + channel + " " + thread + " " + filepath.Base(path) + " " + title)
	return nil
}

func (f *fakeTeamChannel) update(channel, ts, text string) error {
	f.record("update " + channel + " " + ts + " " + text)
	return nil
}

func (f *fakeTeamChannel) postButtons(channel, text string, buttons []appSlackButton) (string, error) {
	var labels []string
	for _, b := range buttons {
		labels = append(labels, "["+b.Label+" "+b.Action+"="+b.Value+"]")
	}
	f.record("postButtons " + channel + " " + text + " " + strings.Join(labels, " "))
	return fmt.Sprintf("1700000000.%06d", f.count()), nil
}

func (f *fakeTeamChannel) redraw(channel, ts, text string, buttons []appSlackButton) error {
	var labels []string
	for _, b := range buttons {
		labels = append(labels, "["+b.Label+" "+b.Action+"="+b.Value+"]")
	}
	f.record("redraw " + channel + " " + ts + " " + text + " " + strings.Join(labels, " "))
	return nil
}

func (f *fakeTeamChannel) settle(channel, ts, text string) error {
	f.record("settle " + channel + " " + ts + " " + text)
	return nil
}

func (f *fakeTeamChannel) permalink(channel, ts string) (string, error) {
	return "https://slack.example.com/archives/" + channel + "/p" + strings.ReplaceAll(ts, ".", ""), nil
}

func (f *fakeTeamChannel) dm(user, text string) (string, string, error) {
	f.record("dm " + user + " " + text)
	return "D" + user, fmt.Sprintf("1700000000.%06d", f.count()), nil
}

func (f *fakeTeamChannel) inChannel(channel, user string) bool {
	return user == "U1" || user == "U2" || user == "U07ANNA01"
}

func (f *fakeTeamChannel) members(channel string) ([]string, error) {
	return []string{"U1", "U2", "U07ANNA01"}, nil
}

func (f *fakeTeamChannel) download(url string, w io.Writer) error {
	_, err := io.WriteString(w, "video bytes from "+url)
	return err
}

func appTestMessage(ts, user, text string) slack.Message {
	var message slack.Message
	message.Timestamp, message.User, message.Text = ts, user, text
	return message
}

func TestTeamChannelLog(t *testing.T) {
	setupTeamTest(t)
	os.MkdirAll(appDir("payments"), 0o700)
	if err := saveTeam(testTeamConfig()); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ts := func(ago time.Duration) string { return appSlackTS(now.Add(-ago)) }
	first, video, thread := ts(3*time.Hour), ts(2*time.Hour), ts(90*time.Minute)

	joined := appTestMessage(ts(4*time.Hour), "U2", "<@U2> has joined the channel")
	joined.SubType = "channel_join"
	shared := appTestMessage(video, "U2", "Look at this, <@U1>: <https://example.com/demo|the demo>")
	shared.Files = []slack.File{{ID: "F1", Name: "demo clip.mp4", Mimetype: "video/mp4", Size: 2048, URLPrivateDownload: "https://files.slack.com/F1"},
		{ID: "F2", Name: "huge.mov", Size: appChannelMaxFile + 1, URLPrivateDownload: "https://files.slack.com/F2", Permalink: "https://slack.com/F2"}}
	parent := appTestMessage(thread, "U1", "Should the export be daily?")
	parent.ReplyCount, parent.LatestReply = 1, ts(80*time.Minute)
	broadcast := appTestMessage(ts(80*time.Minute), "U2", "Daily, &amp; at 6.")
	broadcast.ThreadTimestamp, broadcast.SubType = thread, "thread_broadcast"
	source := &fakeTeamChannel{
		messages: []slack.Message{appTestMessage(first, "U1", "We want the totals in euros"), joined, shared, parent, broadcast},
		threads:  map[string][]slack.Message{thread: {parent, broadcast}},
	}
	if err := appPollChannel("payments", "C07PAYMENTS", source, now); err != nil {
		t.Fatal(err)
	}
	dir := appChannelDir("payments")
	messages, err := readTeamChannel(dir, "0")
	if err != nil {
		t.Fatal(err)
	}
	// The join is skipped, and the reply sent to the channel too is logged once, in its thread.
	if len(messages) != 4 || messages[0].Text != "We want the totals in euros" || messages[3].Thread != thread || messages[3].Text != "Daily, & at 6." {
		t.Fatalf("%+v", messages)
	}
	if messages[1].Text != "Look at this, @Anna: the demo (https://example.com/demo)" || messages[1].Name != "Bo" {
		t.Fatalf("%+v", messages[1])
	}
	files := messages[1].Files
	if len(files) != 2 || files[0].Path == "" || files[1].Path != "" || files[1].Link != "https://slack.com/F2" {
		t.Fatalf("%+v", files)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, files[0].Path)); string(data) != "video bytes from https://files.slack.com/F1" {
		t.Fatal(string(data))
	}

	// The next poll adds only what's new: a message, and a reply in the thread.
	later := appTestMessage(ts(time.Minute), "U1", "Thanks!")
	reply := appTestMessage(ts(30*time.Second), "U1", "Agreed")
	reply.ThreadTimestamp = thread
	parent.LatestReply = reply.Timestamp
	source.messages = []slack.Message{appTestMessage(first, "U1", "We want the totals in euros"), shared, parent, broadcast, later}
	source.threads[thread] = []slack.Message{parent, broadcast, reply}
	source.calls = nil
	if err := appPollChannel("payments", "C07PAYMENTS", source, now); err != nil {
		t.Fatal(err)
	}
	if messages, _ = readTeamChannel(dir, "0"); len(messages) != 6 || messages[5].Text != "Agreed" {
		t.Fatalf("%+v", messages)
	}
	// A third poll with nothing new asks for no thread's replies.
	source.calls = nil
	appPollChannel("payments", "C07PAYMENTS", source, now)
	if len(source.calls) != 1 {
		t.Fatal(source.calls)
	}

	// On the host, by name.
	var out bytes.Buffer
	if err := runTeamChannel([]string{"payments", "--since", "150m"}, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "euros") || !strings.Contains(out.String(), "Bo: Look at this") ||
		!strings.Contains(out.String(), "Bo, in Anna's thread from") || !strings.Contains(out.String(), "[file: huge.mov, unknown type, 2.0 GB: https://slack.com/F2]") {
		t.Fatal(out.String())
	}

	// In the lead's box: --new prints each message once.
	appChannelInBox = dir
	t.Cleanup(func() { appChannelInBox = "/team/channel" })
	t.Setenv("HOME", t.TempDir())
	out.Reset()
	if err := runTeamChannel([]string{"--new"}, &out); err != nil || !strings.Contains(out.String(), "euros") {
		t.Fatal(out.String(), err)
	}
	out.Reset()
	if err := runTeamChannel([]string{"--new"}, &out); err != nil || out.String() != "" {
		t.Fatalf("%q %v", out.String(), err)
	}
	// hi's copies of the app's chats aren't new to the lead: it was there.
	appAppendChannel(dir, []appChannelMessage{
		{TS: appSlackTS(time.Now()), Name: "team-payments", Bot: true, Text: "*Bo*, in the app: make it red", Web: &appChannelWeb{Conversation: "w-1", From: "person"}},
		{TS: appSlackTS(time.Now().Add(time.Second)), User: "U2", Name: "Bo", Text: "and bigger"},
	})
	out.Reset()
	if err := runTeamChannel([]string{"--new"}, &out); err != nil || strings.Contains(out.String(), "make it red") || !strings.Contains(out.String(), "and bigger") {
		t.Fatalf("%q %v", out.String(), err)
	}
}

func TestTeamTSBefore(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"", "1.0", true}, {"1.0", "", false}, {"", "", false}, {"999.5", "1000.1", true}, {"1000.000002", "1000.000010", true}, {"1000.1", "1000.1", false}} {
		if got := appTSBefore(c.a, c.b); got != c.want {
			t.Errorf("appTSBefore(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestTeamMemorySettings(t *testing.T) {
	setupTeamTest(t)
	if ip := appMemoryIP("10.234.76.2"); ip != "10.234.76.200" {
		t.Fatal(ip)
	}
	config := testTeamConfig()
	lead := filepath.Join(appDir("payments"), "lead")
	os.MkdirAll(filepath.Join(lead, "hindsight"), 0o700)
	// The lead's own tuning stays; the server and the bank are hi's.
	writeSkillTestFile(t, filepath.Join(lead, "hindsight", "config.json"), `{"recall_budget": "high", "api_url": "http://old", "bank_id_template": "x-{user}"}`, 0o600)
	if err := writeTeamLead(config, appSecrets{}, "10.234.76.2", "10.234.76.200"); err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	data, _ := os.ReadFile(filepath.Join(lead, "hindsight", "config.json"))
	json.Unmarshal(data, &settings)
	if settings["mode"] != "local_external" || settings["api_url"] != "http://10.234.76.200:8888" || settings["bank_id"] != "team-payments" ||
		settings["recall_budget"] != "high" || settings["bank_id_template"] != nil {
		t.Fatalf("%v", settings)
	}
	yaml, _ := os.ReadFile(filepath.Join(lead, "config.yaml"))
	for _, want := range []string{"memory:\n  provider: hindsight", "  enabled:\n    - hi-team\n    - hindsight", "gateway_restart_notification: false", "      dm_top_level_threads_as_sessions: false"} {
		if !strings.Contains(string(yaml), want) {
			t.Fatalf("config.yaml lacks %q:\n%s", want, yaml)
		}
	}
	// The plugin that gives the channel /hi is in the lead's home.
	if plugin, err := os.ReadFile(filepath.Join(lead, "plugins", "hi-team", "__init__.py")); err != nil || !strings.Contains(string(plugin), `"app", "web", "link", "--user", user`) ||
		!fileExists(filepath.Join(lead, "plugins", "hi-team", "plugin.yaml")) {
		t.Fatal("no /hi plugin:", err)
	}
	// Without the server, the lead keeps Hermes' built-in memory.
	writeTeamLead(config, appSecrets{}, "10.234.76.2", "")
	if yaml, _ = os.ReadFile(filepath.Join(lead, "config.yaml")); strings.Contains(string(yaml), "hindsight") {
		t.Fatal(string(yaml))
	}
	config.Memory = "off"
	if _, ok := appPrepareMemory(boxEngine{}, config, hermesRuntime{}, io.Discard); ok {
		t.Fatal("memory off still prepares Hindsight")
	}

	writeSkillTestFile(t, filepath.Join(hermesInstallDir(), "plugin-catalog", "hindsight.yaml"),
		"name: hindsight\nrepo: https://github.com/vectorize-io/hindsight\nsha: d56c4acdf59c41957613d399094cdf8c489b060c\nsubdir: hindsight-integrations/hermes\n", 0o644)
	catalog, err := readTeamHindsightCatalog()
	if err != nil || catalog.Subdir != "hindsight-integrations/hermes" || catalog.SHA != "d56c4acdf59c41957613d399094cdf8c489b060c" {
		t.Fatal(catalog, err)
	}
}

func (f *fakeTeamChannel) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeTeamChannel) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// callsNow is what the channel was asked so far, for a test that reads
// while the broker still works.
func (f *fakeTeamChannel) callsNow() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// A file the log went without, over the old 50 MB limit, is downloaded
// at a later poll, and its line gets its path.
func TestTeamChannelFetchesMissedFiles(t *testing.T) {
	setupTeamTest(t)
	os.MkdirAll(appDir("payments"), 0o700)
	if err := saveTeam(testTeamConfig()); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	shared := appTestMessage(appSlackTS(now.Add(-time.Hour)), "U2", "and this file for inputs")
	shared.Files = []slack.File{{ID: "F9", Name: "Auto Check.zip", Size: 480 << 20, URLPrivateDownload: "https://files.slack.com/F9"}}
	dir := appChannelDir("payments")
	os.MkdirAll(filepath.Join(dir, "files"), 0o700)
	other := appChannelMessage{TS: appSlackTS(now.Add(-2 * time.Hour)), Name: "Anna", Text: "hello"}
	old := appChannelMessage{TS: shared.Timestamp, Name: "Bo", Text: "and this file for inputs", Files: []appChannelFile{{Name: "Auto Check.zip", Size: 480 << 20, Link: "https://example.slack.com/files/U1/F9/auto_check.zip"}}}
	if err := appAppendChannel(dir, []appChannelMessage{other, old}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, ".watch.json"), []byte(`{"latest":"`+shared.Timestamp+`"}`), 0o600)
	source := &fakeTeamChannel{messages: []slack.Message{shared}}
	if err := appPollChannel("payments", "C07PAYMENTS", source, now); err != nil {
		t.Fatal(err)
	}
	messages, err := readTeamChannel(dir, "0")
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 || messages[0].Text != "hello" || len(messages[1].Files) != 1 || messages[1].Files[0].Path != "files/F9-Auto_Check.zip" {
		t.Fatalf("%+v", messages)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "files", "F9-Auto_Check.zip")); string(data) != "video bytes from https://files.slack.com/F9" {
		t.Fatal(string(data))
	}
	// Downloaded before its line was set (v2.6.332): the next poll sets it.
	if err := appAppendChannel(dir, nil); err != nil {
		t.Fatal(err)
	}
	day := filepath.Join(dir, appTSTime(shared.Timestamp).Local().Format("2006-01-02")+".jsonl")
	data, _ := os.ReadFile(day)
	os.WriteFile(day, []byte(strings.Replace(string(data), `"path":"files/F9-Auto_Check.zip",`, "", 1)), 0o600)
	if err := appPollChannel("payments", "C07PAYMENTS", source, now); err != nil {
		t.Fatal(err)
	}
	if messages, _ := readTeamChannel(dir, "0"); messages[1].Files[0].Path != "files/F9-Auto_Check.zip" || messages[1].Files[0].ID != "F9" {
		t.Fatalf("%+v", messages[1])
	}
}
