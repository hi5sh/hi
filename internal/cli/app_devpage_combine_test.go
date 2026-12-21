package cli

import (
	"slices"
	"strings"
	"testing"
)

// A combined task made before v2.6.480 still closes its tasks: the page
// lists them in it while it's open, and Finish closes them once its work
// is in dev.
func TestAppDevCombineTasks(t *testing.T) {
	b, _ := appTestDevPage(t)
	saveAppSecrets("payments", appSecrets{})
	// #1 is the combined task's own number here: the test box's worktree is 1-chart.
	appTicketDo("payments", appTicketRequest{Action: "add", Title: "Chart", Author: "Olga"})
	for _, title := range []string{"Search by maker", "Hide the cell references", "Old"} {
		appTicketDo("payments", appTicketRequest{Action: "add", Title: title, Author: "Olga"})
	}
	appTicketDo("payments", appTicketRequest{Action: "close", Number: 4, Author: "Olga"})
	handler := b.devPageHandler()
	appDevSaveCovers("payments", 1, []int{2, 3})
	// The page's list says which tasks it covers, while it's open.
	if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "GET", "api/tickets?fresh=1", nil); code != 200 || !strings.Contains(body, `"covers":{"1":[2,3]}`) {
		t.Fatal(code, body)
	}
	if list := loadAppLocalTickets("payments"); len(list) != 4 {
		t.Fatalf("the covers' file is read as a task: %+v", list)
	}

	// Finish: the shipped task's covered tasks close with it.
	appTicketDo("payments", appTicketRequest{Action: "edit", Number: 1, Title: "Chart", Body: "Solve them.\n\nCovers #2, #3 and #4."})
	saveAppTask("payments", appTask{ID: "t-4", Kind: "task", Role: appDevRole, Status: "merged", Branch: "box/1-chart", Title: "Chart"})
	previous := appDevBoxExec
	appDevBoxExec = func(team string, command ...string) (string, error) {
		if command[0] == "sh" {
			return "/box/home/.herdr/worktrees/repo/1-chart\t0\t0\n", nil
		}
		return previous(team, command...)
	}
	t.Cleanup(func() { appDevBoxExec = previous })
	config, _ := loadApp("payments")
	text, err := appDevFinish(config, "1-chart", "Olga", false)
	if err != nil || !strings.Contains(text, "Task #1 is closed: shipped as t-4. Tasks #2 and #3 are closed too.") {
		t.Fatal(text, err)
	}
	if covers := appDevCovers("payments"); len(covers) != 0 {
		t.Fatalf("%v", covers)
	}
	for _, n := range []int{2, 3} {
		shown, _ := appTicketDo("payments", appTicketRequest{Action: "show", Number: n})
		if shown.Ticket.State != "closed" || !strings.Contains(shown.Ticket.Comments[len(shown.Ticket.Comments)-1].Body, "Shipped into dev with task #1 as t-4") {
			t.Fatalf("#%d: %+v", n, shown.Ticket)
		}
	}
}

func TestAppDevCovered(t *testing.T) {
	for body, want := range map[string][]int{
		"Covers #11, #12 and #13.":           {11, 12, 13},
		"text\n\nCovers #2 and #2.\n\nFiled": {2},
		"It covers #2 and #3.":               nil,
		"Covers #2 and some more.":           nil,
		"":                                   nil,
	} {
		if got := appDevCovered(body); !slices.Equal(got, want) {
			t.Errorf("%q: %v", body, got)
		}
	}
}
