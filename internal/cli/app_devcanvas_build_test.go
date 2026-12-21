package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// appTestSpaces is a dev box where herdr makes any workspace hi asks for,
// each with a pane where an agent runs once hi runs one.
type appTestSpaces struct {
	mu     sync.Mutex
	order  []string          // branches, w10 on
	agent  map[string]string // by branch
	status map[string]string
	fail   string // a branch herdr doesn't make
	ran    []string
}

func (s *appTestSpaces) set(branch, status string) {
	s.mu.Lock()
	s.status[branch] = status
	s.mu.Unlock()
}

func (s *appTestSpaces) branches() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.order)
}

func appTestSpacesPage(t *testing.T) (*appTestBroker, *appTestSpaces) {
	t.Helper()
	b, _ := appTestDevPage(t)
	saveAppSecrets("payments", appSecrets{})
	box := &appTestSpaces{agent: map[string]string{}, status: map[string]string{}}
	previous := appDevBoxExec
	appDevBoxExec = func(team string, command ...string) (string, error) {
		box.mu.Lock()
		defer box.mu.Unlock()
		line := strings.Join(command, " ")
		box.ran = append(box.ran, line)
		word := func(after string) string {
			_, rest, _ := strings.Cut(line, after)
			one, _, _ := strings.Cut(rest, " ")
			return one
		}
		at := func(id string) string { // w10 or w10:p1 to its branch
			var n int
			fmt.Sscanf(strings.TrimPrefix(id, "w"), "%d", &n)
			if n < 10 || n-10 >= len(box.order) {
				return ""
			}
			return box.order[n-10]
		}
		folder := func(branch string) string { return "/box/home/.herdr/worktrees/repo/" + branch }
		switch {
		case line == "herdr workspace list":
			list := []string{}
			for i, branch := range box.order {
				list = append(list, fmt.Sprintf(`{"workspace_id":"w%d","label":%q,"agent_status":"unknown","worktree":{"checkout_path":%q}}`, i+10, branch, folder(branch)))
			}
			return `{"result":{"workspaces":[` + strings.Join(list, ",") + `]}}`, nil
		case line == "herdr agent list":
			list := []string{}
			for i, branch := range box.order {
				if box.agent[branch] != "" {
					list = append(list, fmt.Sprintf(`{"agent":%q,"agent_status":%q,"workspace_id":"w%d"}`, box.agent[branch], box.status[branch], i+10))
				}
			}
			return `{"result":{"agents":[` + strings.Join(list, ",") + `]}}`, nil
		case strings.HasPrefix(line, "herdr worktree create"):
			branch := word("--branch ")
			if branch == box.fail {
				return "", fmt.Errorf("the disk is full")
			}
			box.order = append(box.order, branch)
			return fmt.Sprintf(`{"result":{"root_pane":{"pane_id":"w%d:p1"}}}`, len(box.order)+9), nil
		case strings.HasPrefix(line, "herdr pane run "):
			branch := at(word("herdr pane run "))
			box.agent[branch], box.status[branch] = command[4], "working"
			box.agent[branch], _, _ = strings.Cut(box.agent[branch], " ")
			return "", nil
		case strings.HasPrefix(line, "herdr pane list --workspace "):
			id := word("--workspace ")
			branch := at(id)
			return fmt.Sprintf(`{"result":{"panes":[{"pane_id":"%s:p1","agent":%q,"agent_status":%q,"cwd":%q}]}}`, id, box.agent[branch], box.status[branch], folder(branch)), nil
		case strings.HasPrefix(line, "herdr pane read"):
			return "❯ ", nil
		case strings.HasPrefix(line, "herdr "):
			return `{"result":{}}`, nil
		case strings.HasSuffix(line, "worktree list --porcelain"):
			out := "worktree /box/repo\nbranch refs/heads/main\n"
			for _, branch := range box.order {
				out += "\nworktree " + folder(branch) + "\nbranch refs/heads/" + branch + "\n"
			}
			return out, nil
		case strings.Contains(line, "rev-parse --verify -q refs/heads/"):
			return "", nil
		}
		box.mu.Unlock()
		defer box.mu.Lock()
		return previous(team, command...)
	}
	t.Cleanup(func() { appDevBoxExec = previous })
	return b, box
}

// Build all: three agents at once, the rest in their turn, with nobody on
// the page; what someone took off the board, or did already, is left out.
func TestAppCanvasBuild(t *testing.T) {
	b, box := appTestSpacesPage(t)
	idle := appCanvasBuildIdle
	appCanvasBuildIdle = 0
	t.Cleanup(func() { appCanvasBuildIdle = idle })
	add := func(id string) appCanvasItem {
		result, err := appTicketDo("payments", appTicketRequest{Action: "add", Title: id, Author: "Olga"})
		if err != nil {
			t.Fatal(err)
		}
		v, _ := json.Marshal(map[string]any{"kind": "page", "name": id})
		if _, _, err := changeAppCanvas("payments", func(c *appCanvas) error {
			return c.apply([]appCanvasOp{{Op: "add", On: "parts", ID: id, V: v}, {Op: "task", ID: id, N: result.Ticket.Number}}, "Olga")
		}); err != nil {
			t.Fatal(err)
		}
		return appCanvasItem{Part: id, Task: result.Ticket.Number}
	}
	one, two, three, four, five, gone, done, six, seven := add("one"), add("two"), add("three"), add("four"), add("five"), add("gone"), add("done"), add("six"), add("seven")
	name := func(item appCanvasItem) string { return fmt.Sprintf("%d-%s", item.Task, item.Part) }
	queue := func(request appCanvasBuildRequest) {
		t.Helper()
		if err := b.queueBuild(request, "Olga", "U0OLGA0001", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	next := func(want ...string) {
		t.Helper()
		var stderr bytes.Buffer
		b.canvasBuildNext(&stderr)
		if got := box.branches(); !slices.Equal(got, want) || stderr.Len() > 0 {
			t.Fatalf("%v, want %v; %s\n%+v", got, want, stderr.String(), appCanvasWaits("payments"))
		}
	}
	queue(appCanvasBuildRequest{Groups: []appCanvasGroup{
		{Items: []appCanvasItem{one, two}, Joined: []string{"one", "two"}}, // Work
		{Items: []appCanvasItem{three}, Own: true, Agent: "codex"},
		{Items: []appCanvasItem{four}, Own: true},
		{Items: []appCanvasItem{gone}, Own: true},
		{Items: []appCanvasItem{done}, Own: true},
		{Items: []appCanvasItem{five}, Own: true},
	}})
	if waits := appCanvasWaits("payments"); waits["one"].Turn != 1 || waits["two"].After != "one" || waits["five"].Turn != 6 {
		t.Fatalf("%+v", waits)
	}
	next("work", name(three), name(four))
	board, _ := loadAppCanvas("payments")
	if board.Parts["one"].Branch != "work" || board.Parts["two"].Branch != "work" || board.Parts["three"].Branch != name(three) || board.Parts["five"].Branch != "" {
		t.Fatalf("%+v", board.Parts)
	}
	if ran := strings.Join(box.ran, "\n"); !strings.Contains(ran, "herdr pane run w11:p1 codex") || !strings.Contains(ran, "Next, tasks #1 and #2, one after another") {
		t.Fatal(ran)
	}
	next("work", name(three), name(four)) // three at work: nobody's turn

	// A part drawn to those that wait goes with them; one that isn't joined
	// gets its own workspace while Work is spoken for.
	queue(appCanvasBuildRequest{Groups: []appCanvasGroup{{Items: []appCanvasItem{six}, Joined: []string{"five", "six"}}}})
	if waits := appCanvasWaits("payments"); waits["six"].After != "five" || waits["six"].Turn != waits["five"].Turn {
		t.Fatalf("%+v", waits)
	}
	// One is taken off the board, one is done by hand, one is stopped.
	changeAppCanvas("payments", func(c *appCanvas) error { delete(c.Parts, "gone"); return nil })
	appTicketDo("payments", appTicketRequest{Action: "close", Number: done.Task, Author: "Olga"})
	box.set(name(four), "blocked") // a question keeps its turn
	box.set("work", "idle")
	next("work", name(three), name(four)) // idle for the first time: between two steps, maybe
	next("work", name(three), name(four), name(five))
	if queue := b.devQueue("w13"); len(queue) != 1 || !strings.Contains(queue[0].Text, "task #8: six") {
		t.Fatalf("six didn't follow five: %+v", queue)
	}
	if waits := appCanvasWaits("payments"); len(waits) != 0 {
		t.Fatalf("%+v", waits)
	}

	// Asked for by itself, it starts whatever runs. What can't start says so,
	// and Build tries it again.
	box.fail = name(seven)
	queue(appCanvasBuildRequest{Groups: []appCanvasGroup{{Items: []appCanvasItem{seven}, Own: true, Now: true}}})
	next("work", name(three), name(four), name(five))
	if waits := appCanvasWaits("payments"); !strings.Contains(waits["seven"].Error, "the disk is full") {
		t.Fatalf("%+v", waits)
	}
	next("work", name(three), name(four), name(five)) // not again by itself
	box.fail = ""
	queue(appCanvasBuildRequest{Groups: []appCanvasGroup{{Items: []appCanvasItem{seven}, Own: true, Now: true}}})
	next("work", name(three), name(four), name(five), name(seven))

	// One a restart cut off starts nothing twice; Don't build it takes one out.
	changeAppCanvasBuild("payments", func(groups []*appCanvasGroup) ([]*appCanvasGroup, error) {
		return append(groups, &appCanvasGroup{ID: "cut", Items: []appCanvasItem{three}, Own: true, Now: true, Agent: "claude", Starting: time.Now()}), nil
	})
	next("work", name(three), name(four), name(five), name(seven))
	eight := add("eight")
	queue(appCanvasBuildRequest{Groups: []appCanvasGroup{{Items: []appCanvasItem{eight}, Own: true}}})
	queue(appCanvasBuildRequest{Stop: []string{"eight"}})
	if waits := appCanvasWaits("payments"); len(waits) != 0 {
		t.Fatalf("%+v", waits)
	}
	for _, request := range []appCanvasBuildRequest{
		{Groups: []appCanvasGroup{{}}},
		{Groups: []appCanvasGroup{{Items: []appCanvasItem{{Part: "one"}}}}},
		{Groups: []appCanvasGroup{{Items: []appCanvasItem{one}, Agent: "rm -rf"}}},
	} {
		if err := b.queueBuild(request, "Olga", "", time.Now()); err == nil {
			t.Errorf("%+v was taken", request)
		}
	}
	// A dev box that doesn't answer starts nothing, and loses nothing.
	queue(appCanvasBuildRequest{Groups: []appCanvasGroup{{Items: []appCanvasItem{eight}, Own: true}}})
	previous := appDevBoxExec
	appDevBoxExec = func(string, ...string) (string, error) { return "", fmt.Errorf("no such container") }
	b.canvasBuildNext(io.Discard)
	appDevBoxExec = previous
	if waits := appCanvasWaits("payments"); waits["eight"].Turn != 1 || waits["eight"].Error != "" {
		t.Fatalf("%+v", waits)
	}
}

// The page and hi have the same limit.
func TestAppCanvasAgents(t *testing.T) {
	js, err := os.ReadFile("../../helper/dev/canvas.js")
	if err != nil {
		t.Fatal(err)
	}
	if found := regexp.MustCompile(`MOST_AGENTS = (\d+)`).FindSubmatch(js); found == nil || string(found[1]) != fmt.Sprint(appCanvasAgents) {
		t.Fatalf("canvas.js has %s, hi %d", found, appCanvasAgents)
	}
}

// Each release keeps the board as it was, with what was live then.
func TestAppCanvasPast(t *testing.T) {
	b, _ := appTestDevPage(t)
	if err := keepAppCanvasAt("payments", 1); err != nil || len(appCanvasPast("payments")) != 0 {
		t.Fatal("an empty board has a copy", err)
	}
	draw := func(id string, task int) {
		v, _ := json.Marshal(map[string]any{"kind": "page", "name": id, "files": []string{id + ".ts"}, "from": map[bool]string{true: "code"}[task == 0]})
		ops := []appCanvasOp{{Op: "add", On: "parts", ID: id, V: v}}
		if task > 0 {
			ops = append(ops, appCanvasOp{Op: "task", ID: id, N: task})
		}
		if _, _, err := changeAppCanvas("payments", func(c *appCanvas) error { return c.apply(ops, "Olga") }); err != nil {
			t.Fatal(err)
		}
	}
	saveAppTask("payments", appTask{ID: "t-1", Kind: "task", Status: "merged", Branch: "box/1-one", Title: "One"})
	saveAppTask("payments", appTask{ID: "t-2", Kind: "task", Status: "merged", Branch: "box/2-two", Title: "Two"})
	saveAppVersions("payments", appVersions{Production: 2, Releases: []appRelease{{Version: 1, Changes: []string{"t-1 One"}, Released: time.Now()}, {Version: 2, Changes: []string{"t-2 Two"}}}})
	draw("one", 1)
	draw("two", 2)
	if err := keepAppCanvasAt("payments", 1); err != nil {
		t.Fatal(err)
	}
	draw("three", 0)
	draw("four", 9)
	if err := keepAppCanvasAt("payments", 2); err != nil {
		t.Fatal(err)
	}
	if past := appCanvasPast("payments"); !slices.Equal(past, []int{2, 1}) {
		t.Fatal(past)
	}
	past, err := loadAppCanvasAt("payments", 1)
	if err != nil || len(past.Canvas.Parts) != 2 || past.At.IsZero() || past.Live[1] != 1 || past.Live[2] != 0 {
		t.Fatalf("%+v %v", past, err)
	}
	if _, err := loadAppCanvasAt("payments", 7); err == nil || !strings.Contains(err.Error(), "no board from v7") {
		t.Fatal(err)
	}
	board, _ := loadAppCanvas("payments")
	if gone := b.canvasGone(board); gone != " These parts name files that dev does not have: one (one.ts); three (three.ts); two (two.ts)." {
		t.Fatal(gone) // four isn't released: its file can be in its workspace
	}
	if text, err := appCanvasSketchText(appCanvasSketchRequest{Check: true}, false, b.canvasGone(board)); err != nil || !strings.Contains(text, "Is the board still true?") || !strings.Contains(text, "three (three.ts)") {
		t.Fatal(text, err)
	}

	// The page's routes: for those who build, with what a release keeps.
	handler := b.devPageHandler()
	if _, err := b.release(appReleaseRequest{host: "Olga", Notes: "News."}); err != nil {
		t.Fatal(err)
	}
	code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "GET", "api/canvas?since=-1", nil)
	var view appCanvasView
	if json.Unmarshal([]byte(body), &view); code != 200 || !slices.Equal(view.Past, []int{3, 2, 1}) {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "GET", "api/canvas/at?v=3", nil); code != 200 || !strings.Contains(body, `"three.ts"`) {
		t.Fatalf("%d %s", code, body)
	}
	for _, path := range []string{"api/canvas/at?v=9", "api/canvas/at?v=../../x", "api/canvas/at"} {
		if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "GET", path, nil); code == 200 {
			t.Errorf("%s: %s", path, body)
		}
	}
	for method, path := range map[string]string{"GET": "api/canvas/at?v=1", "POST": "api/canvas/build"} {
		if code, _ := appTestDevPageCall(t, handler, appTestAskerKey, method, path, map[string]any{"stop": []string{"one"}}); code == 200 {
			t.Errorf("someone who only asks may %s", path)
		}
	}
}

// Build on the page answers at once, and starts behind it.
func TestAppCanvasBuildRoute(t *testing.T) {
	b, box := appTestSpacesPage(t)
	handler := b.devPageHandler()
	appTicketDo("payments", appTicketRequest{Action: "add", Title: "Prices", Author: "Olga"})
	appTestCanvas(t, handler, 0, map[string]any{"op": "add", "on": "parts", "id": "prices", "v": map[string]any{"kind": "page", "name": "Prices"}}, map[string]any{"op": "task", "id": "prices", "n": 1})
	code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/canvas/build", map[string]any{"groups": []any{map[string]any{"items": []any{map[string]any{"part": "prices", "task": 1}}, "own": true, "agent": "claude", "by": "Mallory"}}})
	if code != 200 || !strings.Contains(body, `"prices":{`) {
		t.Fatalf("%d %s", code, body)
	}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && len(appCanvasWaits("payments")) > 0; time.Sleep(20 * time.Millisecond) {
	}
	board, _ := loadAppCanvas("payments")
	if !slices.Equal(box.branches(), []string{"1-prices"}) || board.Parts["prices"].Branch != "1-prices" {
		t.Fatalf("%v %+v", box.branches(), board.Parts["prices"])
	}
	shown, _ := appTicketDo("payments", appTicketRequest{Action: "show", Number: 1})
	if note := shown.Ticket.Comments[len(shown.Ticket.Comments)-1].Body; !strings.Contains(note, "by Olga") {
		t.Fatal(note) // who is signed in, not who the request says
	}
}
