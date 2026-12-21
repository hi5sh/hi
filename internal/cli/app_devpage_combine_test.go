package cli

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// Solve these tasks in one: one task covers the open ones, says so on
// each, and Finish closes them all once its work is in dev.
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
	for _, bad := range []struct {
		numbers []int
		want    string
	}{
		{[]int{2}, "two tasks or more"},
		{[]int{2, 2}, "two tasks or more"},
		{[]int{2, 4}, "#4 is closed"},
		{[]int{2, 9}, "9"},
	} {
		if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/ticket/combine", map[string]any{"numbers": bad.numbers}); code != 400 || !strings.Contains(body, bad.want) {
			t.Errorf("%v: %d %s", bad.numbers, code, body)
		}
	}
	code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/ticket/combine", map[string]any{"numbers": []int{3, 2}})
	if code != 200 {
		t.Fatal(code, body)
	}
	var combined appTicket
	json.Unmarshal([]byte(body), &combined)
	if combined.Number != 5 || combined.Title != "Solve tasks #2 and #3" || !slices.Equal(appDevCovered(combined.Body), []int{2, 3}) ||
		!strings.Contains(combined.Body, "- #2 Search by maker\n- #3 Hide the cell references") {
		t.Fatalf("%+v", combined)
	}
	if shown, _ := appTicketDo("payments", appTicketRequest{Action: "show", Number: 2}); len(shown.Ticket.Comments) != 1 || !strings.Contains(shown.Ticket.Comments[0].Body, "Covered by task #5") {
		t.Fatalf("%+v", shown.Ticket)
	}

	// The page's list says which tasks it covers, while it's open.
	if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "GET", "api/tickets?fresh=1", nil); code != 200 || !strings.Contains(body, `"covers":{"5":[2,3]}`) {
		t.Fatal(code, body)
	}
	if list := loadAppLocalTickets("payments"); len(list) != 5 {
		t.Fatalf("the covers' file is read as a task: %+v", list)
	}

	// Finish: the shipped task's covered tasks close with it.
	appTicketDo("payments", appTicketRequest{Action: "edit", Number: 1, Title: "Chart", Body: "Solve them.\n\nCovers #2, #3 and #4."})
	appDevSaveCovers("payments", 1, []int{2, 3, 4})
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
	if covers := appDevCovers("payments"); len(covers["1"]) != 0 || len(covers["5"]) != 2 {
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
