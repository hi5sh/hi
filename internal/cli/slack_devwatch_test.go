package cli

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/slack-go/slack"
)

// devWatchTest is the server's Slack bridge with the payments app, whose
// owner is U07OWNER1, and its service answering the window's requests
// with what the test sets; the requests are kept.
func devWatchTest(t *testing.T) (*testServer, *fakeSlack, func() []appDevWatchRequest, func(appDevWatchView)) {
	t.Helper()
	ts, fake, _ := appCreateTest(t)
	call, every, most := devWatchCall, devWatchEvery, devWatchMost
	t.Cleanup(func() {
		devWatching.mu.Lock()
		var open []string
		for id := range devWatching.open {
			open = append(open, id)
		}
		devWatching.mu.Unlock()
		for _, id := range open {
			devWatching.drop(id)
		}
		devWatchRunning.Wait()
		devWatchCall, devWatchEvery, devWatchMost = call, every, most
	})
	devWatchEvery = 10 * time.Millisecond
	var mu sync.Mutex
	var requests []appDevWatchRequest
	view := appDevWatchView{}
	devWatchCall = func(app string, request appDevWatchRequest) (appDevWatchView, bool, error) {
		mu.Lock()
		defer mu.Unlock()
		requests = append(requests, request)
		answer := view
		if request.Send != "" {
			answer.Done = "Sent."
		}
		if request.Workspace != "" {
			answer.Workspace = request.Workspace
		}
		return answer, true, nil
	}
	got := func() []appDevWatchRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]appDevWatchRequest{}, requests...)
	}
	set := func(v appDevWatchView) {
		mu.Lock()
		defer mu.Unlock()
		view = v
	}
	return ts, fake, got, set
}

func devWatchCommand(user, channel, text string) slack.SlashCommand {
	return slack.SlashCommand{Command: "/hi", Text: text, UserID: user, UserName: "olga", ChannelID: channel, TriggerID: "trigger"}
}

// redrawn is the window as last drawn, as JSON.
func (f *fakeSlack) redrawnView(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	view, ok := f.redrawn[id]
	if !ok {
		return ""
	}
	data, _ := json.Marshal(view)
	return string(data)
}

func TestSlackDevHereOpensTheWindowForDevelopersOnly(t *testing.T) {
	ts, fake, _, _ := devWatchTest(t)
	b := ts.server.bridge()
	if answer := b.slashResponse(devWatchCommand("UBOB", "C07PAYMENTS", "dev here")); answer == nil ||
		!strings.Contains(answer["text"].(string), "Only payments's owners and developers") {
		t.Fatalf("someone else got %v", answer)
	}
	if answer := b.slashResponse(devWatchCommand("U07OWNER1", "C9", "dev here")); answer == nil ||
		!strings.Contains(answer["text"].(string), "No app has this channel") {
		t.Fatalf("a channel without an app: %v", answer)
	}
	fake.mu.Lock()
	opened := len(fake.views)
	fake.mu.Unlock()
	if opened != 0 {
		t.Fatal("a window opened for someone who may not see it")
	}
	if answer := b.slashResponse(devWatchCommand("U07OWNER1", "C07PAYMENTS", "dev here")); answer != nil {
		t.Fatalf("the owner got %v", answer)
	}
	if answer := b.slashResponse(devWatchCommand("U07OWNER1", "C9", "payments dev here")); answer != nil {
		t.Fatalf("/hi payments dev here got %v", answer)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.views) != 2 || fake.views[0].CallbackID != devWatchCallback || !fake.views[0].NotifyOnClose || fake.views[0].PrivateMetadata != "payments" {
		t.Fatalf("windows: %+v", fake.views)
	}
}

func TestSlackDevWindowFollowsTheWork(t *testing.T) {
	ts, fake, requests, set := devWatchTest(t)
	b := ts.server.bridge()
	set(appDevWatchView{
		Spaces:    []appDevWatchSpace{{ID: "w1", Label: "12-chart · Chart misses the last day", Agent: "claude", Status: "working"}, {ID: "w2", Label: "main"}},
		Workspace: "w1",
		DevPage:   "https://payments-dev.example.com/",
		Chat: appDevChatView{
			Agent:    appDevChatAgent{Agent: "claude", Status: "working", Running: true},
			Activity: "Crafting… (7s)",
			Entries: []appDevChatEntry{
				{T: "user", Text: "fix the chart <today>"},
				{T: "thinking", Text: "secret thoughts"},
				{T: "text", Text: "I'll look at **how** the chart picks its days."},
				{T: "tool", ID: "t1", Name: "Bash", Summary: "npm test"},
				{T: "result", ID: "t1", Text: "12 passed"},
				{T: "tool", ID: "t2", Name: "Bash", Summary: "go vet ./..."},
				{T: "result", ID: "t2", Text: "exit status 1\nmore", Error: true},
				{T: "tool", ID: "t3", Name: "Edit", Summary: "web/src/chart.ts"},
			},
			Queue: []appDevQueued{{Text: "and the legend"}},
		},
	})
	b.slashResponse(devWatchCommand("U07OWNER1", "C07PAYMENTS", "dev here"))
	var drawn string
	eventually(t, ts, "the window drawn", func() bool {
		drawn = fake.redrawnView("V1")
		return strings.Contains(drawn, "web/src/chart.ts")
	})
	for _, want := range []string{
		"Claude Code", "Crafting… (7s)", `fix the chart \u0026lt;today\u0026gt;`, "*how*",
		":white_check_mark: *Bash*  npm test", ":x: *Bash*  go vet ./... · exit status 1", "… *Edit*",
		"1 message waits", "Chart misses the last day", "https://payments-dev.example.com/", `"block_id":"message-0"`,
	} {
		if !strings.Contains(drawn, want) {
			t.Errorf("the window lacks %q:\n%s", want, drawn)
		}
	}
	if strings.Contains(drawn, "secret thoughts") {
		t.Error("the window shows thinking")
	}
	if got := requests(); got[0].User != "U07OWNER1" || got[0].Workspace != "" {
		t.Fatalf("first request: %+v", got[0])
	}

	// Send: the window stays open, its box emptied, and the message goes.
	var submit slack.InteractionCallback
	submit.Type = slack.InteractionTypeViewSubmission
	submit.User.ID = "U07OWNER1"
	submit.View.ID, submit.View.CallbackID, submit.View.PrivateMetadata = "V1", devWatchCallback, "payments"
	submit.View.State = &slack.ViewState{Values: map[string]map[string]slack.BlockAction{"message-0": {devWatchMessage: {Value: " and the axis "}}}}
	response := b.devWatchSubmit(submit)
	data, _ := json.Marshal(response)
	if response["response_action"] != "update" || !strings.Contains(string(data), `"block_id":"message-1"`) || !strings.Contains(string(data), "Sending…") {
		t.Fatalf("Send answered %s", data)
	}
	eventually(t, ts, "the message sent", func() bool {
		for _, request := range requests() {
			if request.Send == "and the axis" && request.Name == "olga" {
				return true
			}
		}
		return false
	})
	eventually(t, ts, "Sent. said", func() bool { return strings.Contains(fake.redrawnView("V1"), "Sent.") })

	// The picker follows another work.
	pick := click(devWatchSpaceAction, "", "U07OWNER1")
	pick.View.ID, pick.View.CallbackID = "V1", devWatchCallback
	pick.ActionCallback.BlockActions[0].SelectedOption.Value = "w2"
	b.handleInteraction(pick)
	eventually(t, ts, "w2 followed", func() bool {
		got := requests()
		return got[len(got)-1].Workspace == "w2"
	})

	// Closed: no more redraws.
	var closed slack.InteractionCallback
	closed.Type = slack.InteractionTypeViewClosed
	closed.User.ID = "U07OWNER1"
	closed.View.ID, closed.View.CallbackID = "V1", devWatchCallback
	b.handleInteraction(closed)
	if devWatching.get("V1") != nil {
		t.Fatal("the closed window is still followed")
	}
	n := len(requests())
	time.Sleep(50 * time.Millisecond)
	if len(requests()) > n+1 {
		t.Fatal("the closed window is still redrawn")
	}
}

func TestSlackDevWindowAnswersAndStops(t *testing.T) {
	ts, fake, requests, set := devWatchTest(t)
	b := ts.server.bridge()
	set(appDevWatchView{
		Spaces:    []appDevWatchSpace{{ID: "w1", Label: "main", Agent: "codex", Status: "blocked"}},
		Workspace: "w1",
		Chat: appDevChatView{
			Agent: appDevChatAgent{Agent: "codex", Status: "blocked", Running: true},
			Ask:   &appDevAsk{Text: []string{"Run the migration?"}, Options: []appDevAskOption{{Label: "Yes"}, {Label: "No"}}},
		},
	})
	b.slashResponse(devWatchCommand("U07OWNER1", "C07PAYMENTS", "dev here"))
	eventually(t, ts, "the question drawn", func() bool { return strings.Contains(fake.redrawnView("V1"), "Run the migration?") })
	if drawn := fake.redrawnView("V1"); !strings.Contains(drawn, `"value":"2|No"`) || !strings.Contains(drawn, `"initial_option":{"text":{"type":"plain_text","text":"main · blocked"`) {
		t.Fatalf("the question's buttons: %s", drawn)
	}
	answer := click(devWatchAnswerAction+"2", "2|No", "U07OWNER1")
	answer.View.ID, answer.View.CallbackID = "V1", devWatchCallback
	b.handleInteraction(answer)
	found := false
	for _, request := range requests() {
		found = found || request.Answer == 2 && request.Label == "No"
	}
	if !found {
		t.Fatalf("the answer wasn't asked for: %+v", requests())
	}
	// Closed without telling: the next redraw fails, and it stops.
	set(appDevWatchView{Workspace: "w1", Chat: appDevChatView{Note: "changed"}})
	fake.mu.Lock()
	fake.gone = true
	fake.mu.Unlock()
	eventually(t, ts, "the window dropped", func() bool { return devWatching.get("V1") == nil })
}

func TestSlackDevWindowStopsAfterItsTime(t *testing.T) {
	ts, fake, _, _ := devWatchTest(t)
	devWatchMost = 30 * time.Millisecond
	ts.server.bridge().slashResponse(devWatchCommand("U07OWNER1", "C07PAYMENTS", "dev here"))
	eventually(t, ts, "stopped following", func() bool { return strings.Contains(fake.redrawnView("V1"), "Stopped following") })
	eventually(t, ts, "the window dropped", func() bool { return devWatching.get("V1") == nil })
}

func TestSlackDevWindowKeepsToSlacksLimits(t *testing.T) {
	var entries []appDevChatEntry
	for i := 0; i < 300; i++ {
		entries = append(entries, appDevChatEntry{T: "text", Text: strings.Repeat("word ", 1000)},
			appDevChatEntry{T: "tool", ID: "x", Name: "Read", Summary: "a.go"})
	}
	w := &devWatch{app: "a-very-long-app-name-x"}
	modal := devWatchModal(w, &appDevWatchView{Chat: appDevChatView{Agent: appDevChatAgent{Running: true}, Entries: entries}, DevPage: "https://x/"}, "")
	data, _ := json.Marshal(modal)
	if n := len(modal.Blocks.BlockSet); n > 100 || len(data) > 250<<10 {
		t.Fatalf("%d blocks, %d bytes", n, len(data))
	}
	if !strings.Contains(string(data), "Earlier steps are on the dev page") || utf8.RuneCountInString(modal.Title.Text) > 24 {
		t.Fatalf("the window: %.300s", data)
	}
}

func TestSlackDevWindowClipsToSlacksLengths(t *testing.T) {
	// A task's long branch and title in the picker: Slack refuses an
	// option over 75 characters, and with it the whole window.
	long := strings.Repeat("there-are-a-lot-of-listings-", 4) + " · Task #4 duplicate vendor listings"
	w := &devWatch{app: "uklash"}
	view := appDevWatchView{Spaces: []appDevWatchSpace{{ID: "w6", Label: long, Agent: "claude", Status: "done"}}, Workspace: "w6",
		Chat: appDevChatView{Agent: appDevChatAgent{Running: true}, Ask: &appDevAsk{Text: []string{"Which?"}, Options: []appDevAskOption{{Label: long}}}}}
	modal := devWatchModal(w, &view, "")
	data, _ := json.Marshal(modal)
	var check func(any)
	check = func(node any) {
		switch node := node.(type) {
		case map[string]any:
			if options, ok := node["options"].([]any); ok {
				for _, option := range options {
					if text := option.(map[string]any)["text"].(map[string]any)["text"].(string); utf8.RuneCountInString(text) > 75 {
						t.Fatalf("an option of %d characters: %s", utf8.RuneCountInString(text), text)
					}
				}
			}
			if node["type"] == "button" {
				if text := node["text"].(map[string]any)["text"].(string); utf8.RuneCountInString(text) > 75 {
					t.Fatalf("a button of %d characters", utf8.RuneCountInString(text))
				}
			}
			for _, each := range node {
				check(each)
			}
		case []any:
			for _, each := range node {
				check(each)
			}
		}
	}
	var tree any
	json.Unmarshal(data, &tree)
	check(tree)
	if got := clipRunes("abcdef", 4); got != "abc…" {
		t.Fatalf("slackClip: %q", got)
	}
}

func TestSlackDevWindowStartsSomethingNew(t *testing.T) {
	ts, fake, requests, set := devWatchTest(t)
	b := ts.server.bridge()
	// No work in the box: the window offers to start some.
	set(appDevWatchView{Agents: []string{"claude", "codex"}, Chat: appDevChatView{Note: appDevWatchNoWork}})
	b.slashResponse(devWatchCommand("U07OWNER1", "C07PAYMENTS", "dev here"))
	eventually(t, ts, "the start form", func() bool {
		drawn := fake.redrawnView("V1")
		return strings.Contains(drawn, "What to do") && strings.Contains(drawn, `"text":"Start"`) && strings.Contains(drawn, "Codex")
	})
	submit := func(text, agent string) map[string]any {
		var callback slack.InteractionCallback
		callback.Type = slack.InteractionTypeViewSubmission
		callback.User.ID, callback.User.Name = "U07OWNER1", "owner"
		callback.View.ID, callback.View.CallbackID, callback.View.PrivateMetadata = "V1", devWatchCallback, "payments"
		callback.View.State = &slack.ViewState{Values: map[string]map[string]slack.BlockAction{
			"message-0":        {devWatchMessage: {Value: text}},
			devWatchAgentBlock: {devWatchAgentAction: {SelectedOption: slack.OptionBlockObject{Value: agent}}},
		}}
		return b.devWatchSubmit(callback)
	}
	if answer := submit("", "codex"); answer["response_action"] != "errors" {
		t.Fatalf("an empty start: %v", answer)
	}
	set(appDevWatchView{Spaces: []appDevWatchSpace{{ID: "w2", Label: "5-dark-mode", Agent: "codex", Status: "working"}}, Workspace: "w2",
		Agents: []string{"claude", "codex"}, Done: "Started task #5 with Codex, on branch 5-dark-mode.",
		Chat: appDevChatView{Agent: appDevChatAgent{Agent: "codex", Status: "working", Running: true}}})
	if answer := submit("Add dark mode", "codex"); answer["response_action"] != "update" {
		t.Fatalf("the start: %v", answer)
	}
	eventually(t, ts, "the new work followed", func() bool {
		drawn := fake.redrawnView("V1")
		return strings.Contains(drawn, "Started task #5") && strings.Contains(drawn, "Message the agent")
	})
	found := false
	for _, request := range requests() {
		found = found || request.Start == "Add dark mode" && request.Agent == "codex"
	}
	if !found {
		t.Fatalf("the start wasn't asked for: %+v", requests())
	}
	// Picking Start something new while work is open.
	pick := click(devWatchSpaceAction, "", "U07OWNER1")
	pick.View.ID, pick.View.CallbackID = "V1", devWatchCallback
	pick.ActionCallback.BlockActions[0].SelectedOption.Value = devWatchNew
	b.handleInteraction(pick)
	eventually(t, ts, "the start form again", func() bool { return strings.Contains(fake.redrawnView("V1"), "What to do") })
}

func TestSlackDevWindowNewestFirst(t *testing.T) {
	// Slack scrolls a redrawn window to its top: the newest step goes there,
	// under the box, and a long message comes whole, in parts.
	long := strings.Repeat("- **Point:** a line of the answer that goes on\n", 150)
	chat := appDevChatView{Agent: appDevChatAgent{Running: true}, Entries: []appDevChatEntry{
		{T: "text", Text: "first"}, {T: "tool", ID: "a", Name: "Read"}, {T: "tool", ID: "b", Name: "Edit"}, {T: "text", Text: long}}}
	w := &devWatch{app: "payments"}
	modal := devWatchModal(w, &appDevWatchView{Spaces: []appDevWatchSpace{{ID: "w1", Label: "x"}}, Workspace: "w1", Chat: chat}, "")
	data, _ := json.Marshal(modal)
	text := string(data)
	box, point, edit, read, first := strings.Index(text, "Message the agent"), strings.Index(text, "• *Point:*"),
		strings.Index(text, "*Edit*"), strings.Index(text, "*Read*"), strings.Index(text, `"first"`)
	if box < 0 || !(box < point && point < edit && edit < read && read < first) {
		t.Fatalf("order: box %d, newest %d, edit %d, read %d, first %d", box, point, edit, read, first)
	}
	if strings.Contains(text, "**") {
		i := strings.Index(text, "**")
		t.Fatalf("Markdown left: %q", text[max(0, i-80):i+40])
	}
	parts := devWatchParts(long, 2400, 4)
	if len(parts) != 3 {
		t.Fatalf("%d parts", len(parts))
	}
	for _, part := range parts {
		if n := utf8.RuneCountInString(part); n > 2400 || strings.HasPrefix(part, "Point") {
			t.Fatalf("a part of %d characters, cut mid-line: %.40q", n, part)
		}
	}
	if parts := devWatchParts(strings.Repeat("word ", 5000), 2400, 4); len(parts) != 4 || !strings.Contains(parts[3], "the rest is on the dev page") {
		t.Fatalf("the most parts: %d", len(parts))
	}
}

func TestDevWatchMrkdwn(t *testing.T) {
	got := devWatchMrkdwn("## Done\n**Tests** pass: see [the PR](https://x.test/1?a=b) & <this>")
	want := "*Done*\n*Tests* pass: see <https://x.test/1?a=b|the PR> &amp; &lt;this&gt;"
	if got != want {
		t.Fatalf("got %q", got)
	}
}

func TestAppDevWatch(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	spaces := appDevWatchSpacesOf
	t.Cleanup(func() { appDevWatchSpacesOf = spaces })
	appDevWatchSpacesOf = func(string) ([]appDevSpace, error) { return nil, nil }
	if _, err := b.devWatch(appDevWatchRequest{User: "U07NOBODY"}); err == nil || !strings.Contains(err.Error(), "owners and developers") {
		t.Fatalf("someone else: %v", err)
	}
	view, err := b.devWatch(appDevWatchRequest{User: "U07OWNER1"})
	if err != nil || view.Chat.Note != appDevWatchNoWork || view.Done != "" {
		t.Fatalf("%+v %v", view, err)
	}
	// A message with no work to take it is said not sent, not left at Sending….
	if view, err := b.devWatch(appDevWatchRequest{User: "U07OWNER1", Send: "hello"}); err != nil || !strings.HasPrefix(view.Done, "Not sent:") {
		t.Fatalf("%+v %v", view, err)
	}
	pick := []appDevSpace{{ID: "w1"}, {ID: "w2", Agent: "claude", Status: "idle"}, {ID: "w3", Agent: "codex", Status: "blocked"}, {ID: "w4", Agent: "claude", Status: "working"}}
	for asked, want := range map[string]string{"": "w4", "w2": "w2", "w9": "w4"} {
		if got := appDevWatchPick(pick, asked); got != want {
			t.Errorf("asked %q: %s", asked, got)
		}
	}
	if got := appDevWatchPick(pick[:3], ""); got != "w3" {
		t.Errorf("without work running: %s", got)
	}
	// herdr's home and the project's clone aren't work to follow.
	work := appDevWatchWork([]appDevSpace{{ID: "w1", Label: "~"}, {ID: "w2", Label: "repo"}, {ID: "w3", Path: "/box/work/4-x"}, {ID: "w6", Agent: "claude"}})
	if len(work) != 2 || work[0].ID != "w3" || work[1].ID != "w6" {
		t.Errorf("work: %+v", work)
	}
	if view.Agents[0] != "claude" || view.Agents[1] != "codex" {
		t.Errorf("agents: %v", view.Agents)
	}
	if got := appDevPageAddress("https://d.example/?key=abc#chat"); got != "https://d.example/" {
		t.Errorf("address %s", got)
	}
}

func TestSlackDevWindowSaysWhenNotSent(t *testing.T) {
	ts, fake, _, _ := devWatchTest(t)
	b := ts.server.bridge()
	devWatchCall = func(string, appDevWatchRequest) (appDevWatchView, bool, error) {
		return appDevWatchView{}, false, nil // the app stopped
	}
	b.slashResponse(devWatchCommand("U07OWNER1", "C07PAYMENTS", "dev here"))
	eventually(t, ts, "the window drawn", func() bool { return strings.Contains(fake.redrawnView("V1"), "isn't running") })
	var submit slack.InteractionCallback
	submit.Type = slack.InteractionTypeViewSubmission
	submit.User.ID = "U07OWNER1"
	submit.View.ID, submit.View.CallbackID, submit.View.PrivateMetadata = "V1", devWatchCallback, "payments"
	submit.View.State = &slack.ViewState{Values: map[string]map[string]slack.BlockAction{"message-0": {devWatchMessage: {Value: "hello"}}}}
	b.devWatchSubmit(submit)
	eventually(t, ts, "Not sent. said", func() bool {
		drawn := fake.redrawnView("V1")
		return strings.Contains(drawn, "Not sent.") && !strings.Contains(drawn, "Sending")
	})
}
