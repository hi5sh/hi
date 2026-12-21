package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestAppChangeTickets(t *testing.T) {
	for _, c := range []struct {
		task appTask
		want []int
	}{
		{appTask{Branch: "box/12-chart"}, []int{12}},
		{appTask{Branch: "box/12"}, []int{12}},
		{appTask{Branch: "box/12-chart", Tickets: []int{3, 4}}, []int{3, 4}},
		{appTask{Branch: "box/work"}, nil},
		{appTask{Branch: "box/12x"}, nil},
		{appTask{Branch: "pushed/12-chart"}, nil},
	} {
		if got := appChangeTickets(c.task); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v", c.task, got)
		}
	}
}

// Publish closes the tasks of the changes it brings, by the change's own
// tasks or its branch's, and the tasks a combined task covers; the
// others stay open.
func TestAppCloseReleasedTasks(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	for _, title := range []string{"Chart", "Search", "Hide", "Later", "Combined", "Covered"} {
		appTicketDo("payments", appTicketRequest{Action: "add", Title: title, Author: "Olga"})
	}
	appTicketDo("payments", appTicketRequest{Action: "edit", Number: 5, Title: "Combined", Body: "Covers #6."})
	saveAppTask("payments", appTask{ID: "t-1", Kind: "task", Status: "merged", Branch: "box/1-chart", Title: "Chart"})
	saveAppTask("payments", appTask{ID: "t-2", Kind: "task", Status: "merged", Branch: "box/work", Title: "Search and hide", Tickets: []int{2, 3}})
	saveAppTask("payments", appTask{ID: "t-3", Kind: "task", Status: "merged", Branch: "box/5-combined", Title: "Combined"})
	saveAppTask("payments", appTask{ID: "t-4", Kind: "task", Status: "merged", Branch: "box/4-later", Title: "Later"})
	closed := b.closeReleasedTasks(appRelease{Version: 14, Changes: []string{"t-1 Chart", "t-2 Search and hide", "t-3 Combined", "t-9 Gone"}}, "Olga on the dev page")
	if !slices.Equal(closed, []int{1, 2, 3, 5, 6}) {
		t.Fatal(closed)
	}
	for n, want := range map[int]string{1: "closed", 2: "closed", 3: "closed", 4: "open", 5: "closed", 6: "closed"} {
		shown, _ := appTicketDo("payments", appTicketRequest{Action: "show", Number: n})
		if shown.Ticket.State != want {
			t.Errorf("#%d is %s", n, shown.Ticket.State)
		}
	}
	shown, _ := appTicketDo("payments", appTicketRequest{Action: "show", Number: 2})
	if note := shown.Ticket.Comments[len(shown.Ticket.Comments)-1].Body; !strings.Contains(note, "Released in v14, with t-2 (“Search and hide”). Closed by Olga on the dev page") {
		t.Fatal(note)
	}
	// Again: nothing more to close.
	if closed := b.closeReleasedTasks(appRelease{Version: 14, Changes: []string{"t-1 Chart"}}, "Olga"); len(closed) != 0 {
		t.Fatal(closed)
	}
}

// After a ship, a workspace as it shipped moves up to dev; one with more
// in it stays as it is.
func TestAppCatchUpDevBranch(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	var ran []string
	status, head := "", "abc"
	appDevBoxExec = func(team string, command ...string) (string, error) {
		line := strings.Join(command, " ")
		ran = append(ran, line)
		switch {
		case strings.HasSuffix(line, "worktree list --porcelain"):
			return "worktree /box/repo\nHEAD 111\nbranch refs/heads/main\n\nworktree /box/home/.herdr/worktrees/repo/work\nHEAD abc\nbranch refs/heads/work\n", nil
		case strings.HasSuffix(line, "status --porcelain"):
			return status, nil
		case strings.HasSuffix(line, "rev-parse HEAD"):
			return head + "\n", nil
		}
		return "", nil
	}
	if text := b.catchUpDevBranch("work", "abc", "main"); text != "work is up to date with dev, for the next work." {
		t.Fatal(text)
	}
	if last := ran[len(ran)-1]; last != "git -C /box/home/.herdr/worktrees/repo/work merge --ff-only -q origin/main" {
		t.Fatal(ran)
	}
	for _, c := range []struct{ status, head, branch string }{
		{" M app.ts\n", "abc", "work"}, // changes not committed
		{"", "def", "work"},            // commits since it shipped
		{"", "abc", "main"},            // the project's own clone
		{"", "abc", "gone"},            // no worktree
	} {
		status, head, ran = c.status, c.head, nil
		if text := b.catchUpDevBranch(c.branch, "abc", "main"); text != "" || strings.Contains(strings.Join(ran, "\n"), "merge") {
			t.Errorf("%+v: %q %v", c, text, ran)
		}
	}
}

// appTestWorkBox is the test dev box of appTestDevPage, with Work: herdr
// makes it on worktree create, and its agent runs once hi runs one in
// its pane, as status says.
type appTestWorkBox struct {
	mu      sync.Mutex
	made    bool   // Work is there
	agent   string // its agent, once one runs
	status  string // its agent's state
	ran     []string
	prompts []string
}

func (w *appTestWorkBox) commands() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Join(w.ran, "\n")
}

func appTestWorkDevPage(t *testing.T) (*appTestBroker, *appTestWorkBox) {
	t.Helper()
	b, _ := appTestDevPage(t)
	saveAppSecrets("payments", appSecrets{})
	box := &appTestWorkBox{status: "idle"}
	previous := appDevBoxExec
	appDevBoxExec = func(team string, command ...string) (string, error) {
		box.mu.Lock()
		defer box.mu.Unlock()
		line := strings.Join(command, " ")
		box.ran = append(box.ran, line)
		switch {
		case line == "herdr workspace list":
			list := `{"workspace_id":"w1","label":"repo","agent_status":"unknown","worktree":{"checkout_path":"/box/repo"}},` +
				`{"workspace_id":"w2","label":"1-chart","agent_status":"working","worktree":{"checkout_path":"/box/home/.herdr/worktrees/repo/1-chart"}}`
			if box.made {
				list += `,{"workspace_id":"w3","label":"work","agent_status":"` + box.status + `","worktree":{"checkout_path":"/box/home/.herdr/worktrees/repo/work"}}`
			}
			return `{"result":{"workspaces":[` + list + `]}}`, nil
		case line == "herdr agent list":
			agents := `{"agent":"claude","agent_status":"working","workspace_id":"w2"}`
			if box.agent != "" {
				agents += `,{"agent":"` + box.agent + `","agent_status":"` + box.status + `","workspace_id":"w3"}`
			}
			return `{"result":{"agents":[` + agents + `]}}`, nil
		case strings.HasPrefix(line, "herdr worktree create") && strings.Contains(line, "--branch work "):
			box.made = true
			return `{"result":{"root_pane":{"pane_id":"w3:p1"}}}`, nil
		case strings.HasPrefix(line, "herdr pane run w3:p1 "):
			box.agent = strings.Fields(strings.TrimPrefix(line, "herdr pane run w3:p1 "))[0]
			return "", nil
		case line == "herdr pane list --workspace w3":
			pane := `{"pane_id":"w3:p1","cwd":"/box/home/.herdr/worktrees/repo/work"}`
			if box.agent != "" {
				pane = `{"pane_id":"w3:p1","agent":"` + box.agent + `","agent_status":"` + box.status + `","cwd":"/box/home/.herdr/worktrees/repo/work"}`
			}
			return `{"result":{"panes":[` + pane + `]}}`, nil
		case strings.HasPrefix(line, "herdr pane read"):
			return "❯ ", nil
		case line == "herdr pane send-keys w3:p1 ctrl+c":
			box.agent = "" // Ctrl+C ends it
			return `{"result":{}}`, nil
		case strings.HasPrefix(line, "herdr agent prompt w3:p1 "):
			box.prompts = append(box.prompts, strings.TrimPrefix(line, "herdr agent prompt w3:p1 "))
			return `{"result":{}}`, nil
		case strings.HasSuffix(line, "worktree list --porcelain"):
			return "worktree /box/repo\nbranch refs/heads/main\n\nworktree /box/home/.herdr/worktrees/repo/work\nbranch refs/heads/work\n", nil
		case strings.Contains(line, "rev-parse --verify -q refs/heads/work"):
			return "", nil
		}
		box.mu.Unlock()
		defer box.mu.Lock()
		return previous(team, command...)
	}
	t.Cleanup(func() { appDevBoxExec = previous })
	return b, box
}

// Start: a task goes into Work, which opens with its agent the first
// time; a busy agent gets the next after its turn, a waiting one at
// once; a workspace that isn't a worktree takes none.
func TestAppDevSendTasks(t *testing.T) {
	b, box := appTestWorkDevPage(t)
	for _, title := range []string{"Chart", "Add part search", "Hide cell references", "Require columns", "Old"} {
		appTicketDo("payments", appTicketRequest{Action: "add", Title: title, Author: "Olga"})
	}
	appTicketDo("payments", appTicketRequest{Action: "close", Number: 5, Author: "Olga"})

	result, err := b.sendTasks(appDevSendRequest{Numbers: []int{2}, By: "Olga"})
	if err != nil || !result.Opened || !result.Started || result.Branch != "work" || result.Workspace != "w3" ||
		result.Text != "Task #2 went to Work, a new workspace that stays, with Claude Code." {
		t.Fatalf("%+v %v", result, err)
	}
	all := box.commands()
	for _, want := range []string{"herdr worktree create --cwd /box/repo --branch work --base origin/main", "herdr pane run w3:p1 claude --model opus --effort medium 'Next, task #2: Add part search.", "Task: #2, so hi knows", "git fetch origin && git merge origin/main"} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in\n%s", want, all)
		}
	}
	if sent := appDevSentTasks("payments"); sent["2"].Branch != "work" || sent["2"].By != "Olga" {
		t.Fatalf("%+v", sent)
	}
	shown, _ := appTicketDo("payments", appTicketRequest{Action: "show", Number: 2})
	if note := shown.Ticket.Comments[len(shown.Ticket.Comments)-1].Body; note != "Sent to Work (branch work) in the dev box by Olga on the dev page." {
		t.Fatal(note)
	}

	// Busy: it waits in Work's queue, two tasks in one message.
	box.mu.Lock()
	box.status = "working"
	box.mu.Unlock()
	appDevSpacesForget()
	result, err = b.sendTasks(appDevSendRequest{Numbers: []int{4, 3, 3}, Workspace: "w3", By: "Ari"})
	if err != nil || !result.Queued || result.Text != "Tasks #3 and #4 went to Work, and waits for the agent's current step." {
		t.Fatalf("%+v %v", result, err)
	}
	queue := b.devQueue("w3")
	if len(queue) != 1 || !strings.HasPrefix(queue[0].Text, "Next, tasks #3 and #4, one after another: #3 Hide cell references; #4 Require columns.") || queue[0].Shown != "Task #3 Hide cell references; #4 Require columns" || queue[0].By != "Ari" {
		t.Fatalf("%+v", queue)
	}

	// Waiting: at once.
	box.mu.Lock()
	box.status = "idle"
	box.mu.Unlock()
	appTicketDo("payments", appTicketRequest{Action: "reopen", Number: 5, Author: "Olga"})
	if result, err = b.sendTasks(appDevSendRequest{Numbers: []int{5}, Workspace: "w3", By: "Olga"}); err != nil || result.Queued || result.Started || result.Text != "Task #5 went to Work." {
		t.Fatalf("%+v %v", result, err)
	}
	if len(box.prompts) != 1 || !strings.Contains(box.prompts[0], "Next, task #5: Old.") {
		t.Fatal(box.prompts)
	}

	// What doesn't go.
	appTicketDo("payments", appTicketRequest{Action: "close", Number: 5, Author: "Olga"})
	for _, c := range []struct {
		request appDevSendRequest
		want    string
	}{
		{appDevSendRequest{Numbers: []int{5}}, "task #5 is closed"},
		{appDevSendRequest{Numbers: []int{9}}, "9"},
		{appDevSendRequest{}, "name a task"},
		{appDevSendRequest{Numbers: []int{2}, Workspace: "w1"}, "repo doesn't take tasks"},
		{appDevSendRequest{Numbers: []int{2}, Workspace: "w9"}, "that workspace is gone"},
	} {
		if _, err := b.sendTasks(c.request); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c.request, err)
		}
	}

	// Closing Work sends its open tasks back to Start.
	appDevForgetSent("payments", "work")
	if sent := appDevSentTasks("payments"); len(sent) != 0 {
		t.Fatalf("%+v", sent)
	}
}

// The page's Start and Start something new go to Work; developers may use
// them; the tasks list says where each open task went.
func TestAppDevPageSend(t *testing.T) {
	b, box := appTestWorkDevPage(t)
	handler := b.devPageHandler()
	appTicketDo("payments", appTicketRequest{Action: "add", Title: "Add part search", Author: "Olga"})
	if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/send", map[string]any{"numbers": []int{1}, "agent": "claude"}); code != 200 || !strings.Contains(body, `"branch":"work"`) {
		t.Fatal(code, body)
	}
	if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "GET", "api/tickets?fresh=1", nil); code != 200 || !strings.Contains(body, `"sent":{"1":"work"}`) {
		t.Fatal(code, body)
	}
	if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/send", map[string]any{"numbers": []int{1}, "workspace": "../w1"}); code != 400 || !strings.Contains(body, "isn't a workspace") {
		t.Fatal(code, body)
	}
	// Start something new: filed, and into the workspace open.
	code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/start-new", map[string]any{"text": "Make the header blue", "workspace": "w3"})
	if code != 200 || !strings.Contains(body, `"ticket":2`) || !strings.Contains(body, `"workspace":"w3"`) {
		t.Fatal(code, body)
	}
	if !strings.Contains(strings.Join(box.prompts, "\n"), "Next, task #2: Make the header blue.") {
		t.Fatal(box.prompts)
	}
	if !appDevDeveloperRoutes["POST "+appDevPagePrefix+"api/send"] || !appDevDeveloperRoutes["GET "+appDevPagePrefix+"api/ship/tasks"] {
		t.Fatal("a developer can't send a task, or see what a ship finishes")
	}
}

func TestAppDevCommitTickets(t *testing.T) {
	setupAppTest(t)
	repo := t.TempDir()
	appGit(repo, "init", "-q", "-b", "main")
	commit := func(message string) string {
		appGit(repo, "commit", "-q", "--allow-empty", "-m", message)
		return boxGit(repo, "rev-parse", "HEAD")
	}
	base := commit("Start\n\nTask: #1")
	commit("Add part search\n\nTask: #11")
	commit("Hide the cells\n\nIt hides them.\ntask: #12, #11")
	commit("A note\n\nSee task: #99 in the text, not a line of its own.")
	head := commit("Columns\n\nTask: #13 and #14.")
	if got := appDevCommitTickets(repo, base, head); !slices.Equal(got, []int{11, 12, 13, 14}) {
		t.Fatal(got)
	}
	if got := appDevCommitTickets(repo, "", base); !slices.Equal(got, []int{1}) {
		t.Fatal(got)
	}
}

// A ship finishes the tasks its commits name, or those given, with its
// title from theirs; each is told. A task's own branch with none names
// its task.
func TestAppDevShipTickets(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	for _, title := range []string{"Add part search", "Hide cell references"} {
		appTicketDo("payments", appTicketRequest{Action: "add", Title: title, Author: "Olga"})
	}
	ship := func(branch, message string, request appDevShipRequest) appTask {
		t.Helper()
		clone := filepath.Join(appDevDir("payments"), "repo")
		if !fileExists(filepath.Join(clone, ".git")) {
			if err := prepareAppDevRepo("payments"); err != nil {
				t.Fatal(err)
			}
		}
		appGit(clone, "fetch", "-q", "origin")
		appGit(clone, "checkout", "-q", "-B", branch, "origin/main")
		os.WriteFile(filepath.Join(clone, branch+".txt"), []byte(message), 0o600)
		appGit(clone, "add", "-A")
		appGit(clone, "commit", "-q", "-m", message)
		request.Branch = branch
		result, err := b.shipDevBranch(request)
		if err != nil {
			t.Fatal(err)
		}
		return result.Task
	}
	task := ship("work", "Search and hide\n\nTask: #1, #2", appDevShipRequest{By: "Olga"})
	if !slices.Equal(task.Tickets, []int{1, 2}) || task.Title != "Add part search; Hide cell references" {
		t.Fatalf("%+v", task)
	}
	shown, _ := appTicketDo("payments", appTicketRequest{Action: "show", Number: 2})
	if note := shown.Ticket.Comments[len(shown.Ticket.Comments)-1].Body; !strings.Contains(note, "In dev as "+task.ID+" (“Add part search; Hide cell references”), on the preview") {
		t.Fatal(note)
	}
	if task := ship("work-2", "More\n\nTask: #1", appDevShipRequest{By: "Olga", Title: "More", Tickets: []int{2}, TicketsSet: true}); !slices.Equal(task.Tickets, []int{2}) || task.Title != "More" {
		t.Fatalf("%+v", task)
	}
	if task := ship("1-add-part-search", "Search", appDevShipRequest{By: "Olga"}); len(task.Tickets) != 0 || !slices.Equal(appChangeTickets(task), []int{1}) {
		t.Fatalf("%+v", task)
	}
	// Incidents find a task shipped from Work by the change's tasks.
	if appTicketShipped(loadAppTasks("payments"), 2) == "" {
		t.Fatal("task #2's change isn't found")
	}
}
