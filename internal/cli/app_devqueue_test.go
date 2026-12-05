package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A message sent while the agent works waits in the queue; hi sends it
// when the agent's turn ends, one at a time. Steer sends one at once, and
// remove takes one out unsent. The queue is in a file, for a restart.
func TestAppDevChatQueue(t *testing.T) {
	b, ran := appTestDevPage(t)
	handler := b.devPageHandler()
	status := "working"
	previous := appDevBoxExec
	appDevBoxExec = func(team string, command ...string) (string, error) {
		switch strings.Join(command[:min(3, len(command))], " ") {
		case "herdr pane list":
			return `{"result":{"panes":[{"pane_id":"w2:p1","agent":"claude","agent_status":"` + status + `","cwd":"/box/home/.herdr/worktrees/repo/1-chart"}]}}`, nil
		case "herdr pane read":
			return "> \n", nil
		}
		return previous(team, command...)
	}
	t.Cleanup(func() { appDevBoxExec = previous })
	prompts := func() []string {
		var sent []string
		for _, line := range *ran {
			if strings.HasPrefix(line, "herdr agent prompt") {
				sent = append(sent, line)
			}
		}
		return sent
	}
	for _, text := range []string{"Add a legend", "Make it green", "Then the tests"} {
		if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/chat/queue", map[string]any{"workspace": "w2", "text": text, "shown": text}); code != 200 {
			t.Fatal(code, body)
		}
	}
	queue := b.devQueue("w2")
	if len(queue) != 3 || queue[0].Shown != "Add a legend" || queue[0].By == "" || len(prompts()) != 0 {
		t.Fatalf("%+v %q", queue, prompts())
	}
	// It's in the file: a restart keeps it.
	b.devQueued = appDevQueueState{}
	if len(b.devQueue("w2")) != 3 {
		t.Fatal("the queue didn't come back from its file")
	}
	// Remove: out, unsent.
	if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/chat/queue/remove", map[string]any{"workspace": "w2", "id": queue[1].ID}); code != 200 {
		t.Fatal(code, body)
	}
	// Steer: now, into the turn that runs, though Claude works.
	if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/chat/queue/steer", map[string]any{"workspace": "w2", "id": queue[2].ID}); code != 200 || len(prompts()) != 1 || !strings.Contains(prompts()[0], "Then the tests") {
		t.Fatal(code, body, prompts())
	}
	if code, _ := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/chat/queue/steer", map[string]any{"workspace": "w2", "id": queue[2].ID}); code == 200 {
		t.Fatal("steered one twice")
	}
	// While Claude works, the queue waits; when its turn ends, the next goes.
	now := time.Now()
	b.sendDevQueue(now)
	if len(prompts()) != 1 {
		t.Fatal(prompts())
	}
	status = "idle"
	if !b.sendDevQueue(now) || len(prompts()) != 2 || !strings.Contains(prompts()[1], "Add a legend") || len(b.devQueue("w2")) != 0 {
		t.Fatal(prompts(), b.devQueue("w2"))
	}
	// Nothing waits: the loop stops, and the file goes.
	if b.sendDevQueue(now.Add(time.Minute)) {
		t.Fatal("the loop goes on with nothing queued")
	}
	if _, err := os.Stat(appDevQueueFile(b.team)); !os.IsNotExist(err) {
		t.Fatal("the queue's file stays", err)
	}
}

// One sent, the next waits a while: the agent has started on it.
func TestAppDevChatQueueOneAtATime(t *testing.T) {
	b, ran := appTestDevPage(t)
	previous := appDevBoxExec
	appDevBoxExec = func(team string, command ...string) (string, error) {
		switch strings.Join(command[:min(3, len(command))], " ") {
		case "herdr pane list":
			return `{"result":{"panes":[{"pane_id":"w2:p1","agent":"claude","agent_status":"idle","cwd":"/box/home/.herdr/worktrees/repo/1-chart"}]}}`, nil
		case "herdr pane read":
			return "> \n", nil
		}
		return previous(team, command...)
	}
	t.Cleanup(func() { appDevBoxExec = previous })
	b.devQueueAdd("w2", appDevQueued{Text: "one", Shown: "one"})
	b.devQueueAdd("w2", appDevQueued{Text: "two", Shown: "two"})
	now := time.Now()
	b.sendDevQueue(now)
	b.sendDevQueue(now.Add(time.Second))
	count := strings.Count(strings.Join(*ran, "\n"), "herdr agent prompt")
	if count != 1 || len(b.devQueue("w2")) != 1 {
		t.Fatal(count, *ran)
	}
	b.sendDevQueue(now.Add(appDevQueueGap))
	if strings.Count(strings.Join(*ran, "\n"), "herdr agent prompt") != 2 || len(b.devQueue("w2")) != 0 {
		t.Fatal(*ran)
	}
}

// While the loop gives the agent a message, Steer can't take the same
// one: the agent got it twice.
func TestAppDevChatQueueSendsAMessageOnce(t *testing.T) {
	b, _ := appTestDevPage(t)
	previous := appDevBoxExec
	appDevBoxExec = func(team string, command ...string) (string, error) {
		switch strings.Join(command[:min(3, len(command))], " ") {
		case "herdr pane list":
			return `{"result":{"panes":[{"pane_id":"w2:p1","agent":"claude","agent_status":"idle","cwd":"/box/home/.herdr/worktrees/repo/1-chart"}]}}`, nil
		case "herdr pane read":
			return "> \n", nil
		}
		return previous(team, command...)
	}
	t.Cleanup(func() { appDevBoxExec = previous })
	b.devQueueAdd("w2", appDevQueued{Text: "one", Shown: "one"})
	id := b.devQueue("w2")[0].ID
	send := appDevChatSend
	t.Cleanup(func() { appDevChatSend = send })
	var steer error
	sends := 0
	appDevChatSend = func(string, appDevChatAgent, string) error {
		sends++
		// Steer, in the middle of the loop's send.
		_, steer = b.devQueueTake("w2", id)
		return nil
	}
	b.sendDevQueue(time.Now())
	if steer == nil || !strings.Contains(steer.Error(), "sending") {
		t.Fatalf("Steer took the message the loop was sending: %v", steer)
	}
	if sends != 1 || len(b.devQueue("w2")) != 0 {
		t.Fatal(sends, b.devQueue("w2"))
	}
}

// herdr numbers the workspaces again when the dev box restarts: a
// queued message isn't sent to other work that got its number, and a
// queue whose workspace is gone goes, so the loop stops.
func TestAppDevChatQueueKeepsToItsWork(t *testing.T) {
	b, ran := appTestDevPage(t)
	previous := appDevBoxExec
	label, gone := "1-chart", false
	appDevBoxExec = func(team string, command ...string) (string, error) {
		switch strings.Join(command[:min(3, len(command))], " ") {
		case "herdr workspace list":
			return `{"result":{"workspaces":[{"workspace_id":"w2","label":"` + label + `","agent_status":"idle","worktree":{"checkout_path":"/box/home/.herdr/worktrees/repo/` + label + `"}}]}}`, nil
		case "herdr pane list":
			if gone {
				return `{"error":{"code":"workspace_not_found"}}`, errors.New("exit status 1")
			}
			return `{"result":{"panes":[{"pane_id":"w2:p1","agent":"claude","agent_status":"idle","cwd":"/box/home/.herdr/worktrees/repo/` + label + `"}]}}`, nil
		case "herdr pane read":
			return "> \n", nil
		}
		return previous(team, command...)
	}
	t.Cleanup(func() { appDevBoxExec = previous; appDevSpacesForget() })
	prompts := func() int { return strings.Count(strings.Join(*ran, "\n"), "herdr agent prompt") }
	appDevSpacesForget()
	b.devQueueAdd("w2", appDevQueued{Text: "for the chart", Shown: "for the chart"})
	if queue := b.devQueue("w2"); len(queue) != 1 || queue[0].Branch == "" {
		t.Fatalf("the message doesn't say what work it is for: %+v", queue)
	}
	// The box restarted: w2 is other work now.
	label = "7-login"
	appDevSpacesForget()
	b.sendDevQueue(time.Now())
	if prompts() != 0 || len(b.devQueue("w2")) != 0 {
		t.Fatalf("%d sent to other work; left %+v", prompts(), b.devQueue("w2"))
	}
	// A workspace that is gone: its queue goes, and nothing waits.
	b.devQueueAdd("w2", appDevQueued{Text: "for the login", Shown: "for the login"})
	gone = true
	b.sendDevQueue(time.Now().Add(appDevQueueGap))
	if prompts() != 0 || len(b.devQueue("w2")) != 0 || b.sendDevQueue(time.Now().Add(2*appDevQueueGap)) {
		t.Fatalf("a gone workspace's queue stayed: %+v", b.devQueue("w2"))
	}
}

// A folder's newest session is looked up once in a while, not on each
// of the chat's looks.
func TestAppDevLatestSessionIsKept(t *testing.T) {
	setupAppTest(t)
	saved := appDevLatestKept
	appDevLatestKept = time.Hour
	t.Cleanup(func() { appDevLatestKept = saved; delete(appDevLatest.found, "payments\x00/box/repo\x00claude") })
	host, _ := appDevHostPath("payments", appDevClaudeDir("/box/repo"))
	os.MkdirAll(host, 0o700)
	os.WriteFile(filepath.Join(host, "one.jsonl"), nil, 0o600)
	first := appDevLatestOf("payments", "/box/repo", "claude")
	if !strings.HasSuffix(first, "/one.jsonl") {
		t.Fatal(first)
	}
	later := time.Now().Add(time.Minute)
	os.WriteFile(filepath.Join(host, "two.jsonl"), nil, 0o600)
	os.Chtimes(filepath.Join(host, "two.jsonl"), later, later)
	if got := appDevLatestOf("payments", "/box/repo", "claude"); got != first {
		t.Fatalf("looked again within the time kept: %s", got)
	}
	appDevLatestKept = 0
	if got := appDevLatestOf("payments", "/box/repo", "claude"); !strings.HasSuffix(got, "/two.jsonl") {
		t.Fatalf("after the time kept: %s", got)
	}
}
