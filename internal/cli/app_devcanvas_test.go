package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	hi "github.com/hi5sh/hi"
)

func appTestCanvas(t *testing.T, handler http.Handler, since int, ops ...map[string]any) appCanvasView {
	t.Helper()
	code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/canvas", map[string]any{"since": since, "ops": ops})
	var view appCanvasView
	if err := json.Unmarshal([]byte(body), &view); err != nil || code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	return view
}

// The board: what two people draw at once is all kept, a page gets the
// board only when it has an older one, and what isn't a board is refused
// and changes nothing.
func TestAppDevCanvas(t *testing.T) {
	b, _ := appTestDevPage(t)
	handler := b.devPageHandler()
	get := func(since string) appCanvasView {
		code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "GET", "api/canvas?since="+since, nil)
		var view appCanvasView
		if json.Unmarshal([]byte(body), &view); code != 200 {
			t.Fatalf("%d %s", code, body)
		}
		return view
	}
	if view := get("-1"); view.Rev != 0 || view.Canvas == nil || len(view.Canvas.Parts) != 0 {
		t.Fatalf("an empty board: %+v", view)
	}
	view := appTestCanvas(t, handler, 0,
		map[string]any{"op": "add", "on": "parts", "id": "p-lists", "v": map[string]any{"kind": "data", "name": "  Price\nlists ", "x": 10, "y": 20, "seed": 7}},
		map[string]any{"op": "add", "on": "parts", "id": "p-table", "v": map[string]any{"kind": "page", "name": "Price table", "x": 400, "y": 20}},
		map[string]any{"op": "add", "on": "lines", "id": "l-1", "v": map[string]any{"from": "p-table", "to": "p-lists"}},
		map[string]any{"op": "add", "on": "lines", "id": "l-2", "v": map[string]any{"from": "p-table", "to": "p-lists"}},
		map[string]any{"op": "add", "on": "ink", "id": "k-1", "v": map[string]any{"x": 1, "y": 2, "w": 30, "h": 40, "d": "M0.0 1.0Q2.0 3.0 4.0 5.0L6.0 -7.0"}},
		map[string]any{"op": "task", "id": "p-table", "n": 4, "branch": "work"},
		map[string]any{"op": "task", "id": "p-table", "n": 4},
		map[string]any{"op": "task", "id": "p-gone", "n": 5})
	if view.Rev != 1 || view.Canvas != nil {
		t.Fatalf("the page has this board already: %+v", view)
	}
	board := get("0").Canvas
	table := board.Parts["p-table"]
	if board.Parts["p-lists"].Name != "Price lists" || table.By != "Olga" || table.At.IsZero() || len(table.Tasks) != 1 || table.Branch != "work" || len(board.Lines) != 1 || len(board.Ink) != 1 {
		t.Fatalf("%+v %+v", table, board)
	}
	if get("1").Canvas != nil {
		t.Fatal("the same board was sent again")
	}

	// Two people at once, each from an old board: both parts moved, and the
	// one who was behind gets the board.
	var both sync.WaitGroup
	for i, id := range []string{"p-lists", "p-table"} {
		both.Add(1)
		go func() {
			defer both.Done()
			for n := 0; n < 20; n++ {
				if err := func() error {
					_, _, err := changeAppCanvas("payments", func(c *appCanvas) error {
						return c.apply([]appCanvasOp{{Op: "set", On: "parts", ID: id, V: json.RawMessage(fmt.Sprintf(`{"x":%d}`, 100*(i+1)+n))}}, "Olga")
					})
					return err
				}(); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	both.Wait()
	view = appTestCanvas(t, handler, 1, map[string]any{"op": "set", "on": "parts", "id": "p-table", "v": map[string]any{"brief": "All prices"}},
		map[string]any{"op": "set", "on": "parts", "id": "p-gone", "v": map[string]any{"x": 1}})
	if view.Canvas == nil || view.Canvas.Parts["p-lists"].X != 119 || view.Canvas.Parts["p-table"].X != 219 || view.Canvas.Parts["p-table"].Y != 20 || view.Canvas.Parts["p-gone"] != nil {
		t.Fatalf("%+v", view)
	}

	rev := view.Rev
	for name, op := range map[string]map[string]any{
		"an unknown change":   {"op": "eval", "id": "p-table"},
		"an unknown kind":     {"op": "add", "on": "parts", "id": "p-x", "v": map[string]any{"kind": "robot"}},
		"an unknown list":     {"op": "add", "on": "people", "id": "p-x", "v": map[string]any{}},
		"a bad name":          {"op": "add", "on": "parts", "id": "../x", "v": map[string]any{"kind": "page"}},
		"a page that isn't":   {"op": "set", "on": "parts", "id": "p-table", "v": "text"},
		"too far away":        {"op": "set", "on": "parts", "id": "p-table", "v": map[string]any{"x": 1e9}},
		"too many words":      {"op": "set", "on": "parts", "id": "p-table", "v": map[string]any{"brief": strings.Repeat("x", appCanvasMaxBrief+1)}},
		"a stroke that isn't": {"op": "add", "on": "ink", "id": "k-2", "v": map[string]any{"d": `M0 0"/><script>`}},
	} {
		if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/canvas", map[string]any{"since": rev, "ops": []any{op}}); code != http.StatusBadRequest || !strings.Contains(body, "error") {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	if get("0").Rev != rev {
		t.Fatal("a change hi refused changed the board")
	}

	// A part that goes takes its lines with it.
	appTestCanvas(t, handler, rev, map[string]any{"op": "rm", "on": "parts", "id": "p-lists"})
	if board = get("0").Canvas; len(board.Parts) != 1 || len(board.Lines) != 0 {
		t.Fatalf("%+v", board)
	}

	// Developers use it; someone who only asks doesn't.
	for _, method := range []string{"GET", "POST"} {
		if code, _ := appTestDevPageCall(t, handler, appTestAskerKey, method, "api/canvas", map[string]any{}); code == 200 {
			t.Errorf("an asker: %s %d", method, code)
		}
		if !appDevDeveloperRoutes[method+" "+appDevPagePrefix+"api/canvas"] {
			t.Errorf("a developer can't %s the board", method)
		}
	}

	// A damaged file is said, and never written over.
	os.WriteFile(appCanvasPath("payments"), []byte(`{"parts":`), 0o600)
	if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/canvas", map[string]any{"ops": []any{map[string]any{"op": "rm", "on": "parts", "id": "p-table"}}}); code == 200 || !strings.Contains(body, "snapshot") {
		t.Fatalf("%d %s", code, body)
	}
	if data, _ := os.ReadFile(appCanvasPath("payments")); string(data) != `{"parts":` {
		t.Fatalf("%s", data)
	}
}

// A board holds only so much.
func TestAppDevCanvasFull(t *testing.T) {
	setupAppTest(t)
	many := func(on, v string, n int) (ops []appCanvasOp) {
		for i := range n {
			ops = append(ops, appCanvasOp{Op: "add", On: on, ID: fmt.Sprintf("x-%d", i), V: json.RawMessage(v)})
		}
		return ops
	}
	os.MkdirAll(appDir("payments"), 0o700)
	for name, ops := range map[string][]appCanvasOp{
		"parts":   many("parts", `{"kind":"page"}`, appCanvasMaxParts+1),
		"at once": many("notes", `{}`, appCanvasMaxOps+1),
		"bytes":   many("ink", `{"d":"M0 0L`+strings.Repeat("1 ", 9<<10)+`"}`, 200),
	} {
		if _, _, err := changeAppCanvas("payments", func(c *appCanvas) error { return c.apply(ops, "Olga") }); err == nil {
			t.Errorf("%s: the board took them", name)
		}
	}
	if fileExists(appCanvasPath("payments")) {
		t.Fatal("a refused change was kept")
	}
}

// A task is live when a release that production has, or had before it,
// brought its change; a release rolled back doesn't count.
func TestAppDevCanvasLive(t *testing.T) {
	setupAppTest(t)
	os.MkdirAll(appTaskDir("payments"), 0o700)
	for _, task := range []appTask{
		{ID: "t-1", Branch: appDevBranchRef("4-price-table")},
		{ID: "t-2", Branch: appDevBranchRef("work"), Tickets: []int{5, 6}},
		{ID: "t-3", Branch: appDevBranchRef("work"), Tickets: []int{7}},
		{ID: "t-4", Branch: appDevBranchRef("work"), Tickets: []int{8}},
	} {
		if err := saveAppTask("payments", task); err != nil {
			t.Fatal(err)
		}
	}
	saveAppVersions("payments", appVersions{Production: 2, Releases: []appRelease{
		{Version: 1, Changes: []string{"t-1 Price table"}, Released: time.Now()},
		{Version: 2, Changes: []string{"t-2 The rest"}},
		{Version: 3, Changes: []string{"t-3 Rolled back"}},
	}})
	if live := appCanvasLive("payments"); len(live) != 3 || live[4] != 1 || live[5] != 2 || live[6] != 2 {
		t.Fatalf("%v", live)
	}
}

// The page and hi know the same kinds of part, of the same size.
func TestAppDevCanvasSizes(t *testing.T) {
	line := regexp.MustCompile(`(?m)^  var KINDS = .*$`).FindString(string(hi.AppCanvasScript))
	found := regexp.MustCompile(`(\w+): \["[^"]+", (\d+), (\d+)\]`).FindAllStringSubmatch(line, -1)
	if len(found) != len(appCanvasSizes) {
		t.Fatalf("%q", line)
	}
	for _, kind := range found {
		w, _ := strconv.ParseFloat(kind[2], 64)
		h, _ := strconv.ParseFloat(kind[3], 64)
		if appCanvasSizes[kind[1]] != [2]float64{w, h} {
			t.Errorf("%s is %v by %v on the page, and %v in hi", kind[1], w, h, appCanvasSizes[kind[1]])
		}
	}
}

// Canvas uses of the dev page only what window.hiDev gives, so a change
// to dev.js can't break it unseen; and hiDev gives nothing it doesn't use.
func TestAppDevCanvasDoor(t *testing.T) {
	_, door, found := strings.Cut(string(hi.AppDevPageScript), "window.hiDev = {")
	door, _, closed := strings.Cut(door, "\n  };")
	if !found || !closed {
		t.Fatal("dev.js has no window.hiDev")
	}
	given := map[string]bool{}
	for _, name := range regexp.MustCompile(`(?m)(?:^\s+|, )(\w+): `).FindAllStringSubmatch(door, -1) {
		given[name[1]] = true
	}
	used := map[string]bool{}
	for _, name := range regexp.MustCompile(`\bhi\.(\w+)`).FindAllStringSubmatch(string(hi.AppCanvasScript), -1) {
		used[name[1]] = true
		if !given[name[1]] {
			t.Errorf("canvas.js uses hiDev.%s, which dev.js doesn't give", name[1])
		}
	}
	for name := range given {
		if !used[name] {
			t.Errorf("dev.js gives hiDev.%s, and canvas.js doesn't use it", name)
		}
	}
	if len(used) < 10 {
		t.Fatalf("only %d found", len(used))
	}
}

// What decides whether Canvas stays: who used the board on which day, and
// how many parts they built from it.
func TestAppDevCanvasUse(t *testing.T) {
	setupAppTest(t)
	os.MkdirAll(appDir("payments"), 0o700)
	day := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	draw, build := []appCanvasOp{{Op: "add"}}, []appCanvasOp{{Op: "task", N: 4}, {Op: "task", N: 5}, {Op: "task", Branch: "work"}}
	for _, use := range []struct {
		who string
		ops []appCanvasOp
		at  time.Time
	}{{"Olga", build, day.AddDate(0, -5, 0)}, {"Olga", draw, day}, {"Olga", build, day}, {"Olga", draw, day}, {"Dana", draw, day}} {
		if err := noteAppCanvasUse("payments", use.who, use.ops, use.at); err != nil {
			t.Fatal(err)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(appDir("payments"), "dev-canvas-use.json")); string(data) != `{"2026-12-21":{"Dana":0,"Olga":2}}` {
		t.Fatalf("%s", data)
	}
}
