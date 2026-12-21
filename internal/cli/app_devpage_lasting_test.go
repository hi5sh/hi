package cli

import (
	"slices"
	"strings"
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
