package cli

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func appTestDrawing(t *testing.T, text string) appCanvasDraw {
	t.Helper()
	var d appCanvasDraw
	if err := json.Unmarshal([]byte(text), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// appTestNoOverlap says every part and note has its own paper.
func appTestNoOverlap(t *testing.T, name string, c *appCanvas) {
	t.Helper()
	boxes, names := []appCanvasBox{}, []string{}
	for _, id := range c.partIDs() {
		boxes, names = append(boxes, c.box(id)), append(names, id)
	}
	for id, note := range c.Notes {
		boxes, names = append(boxes, appCanvasBox{note.X, note.Y, appCanvasNoteW, appCanvasNoteHeight(note.Text)}), append(names, id)
	}
	for i := range boxes {
		for j := range i {
			if boxes[i].hits(boxes[j], 4) {
				t.Errorf("%s: %s lies over %s: %v %v", name, names[i], names[j], boxes[i], boxes[j])
			}
		}
	}
}

// An agent's first drawing: what is used is right of what uses it, nothing
// lies over anything, the note is beside its part, and one mark says all
// of it was one drawing.
func TestAppCanvasDraw(t *testing.T) {
	setupAppTest(t)
	os.MkdirAll(appDir("payments"), 0o700)
	draw := func(text string) (*appCanvas, string, error) {
		said := ""
		board, _, err := changeAppCanvas("payments", func(c *appCanvas) error {
			var err error
			said, err = c.draw(appTestDrawing(t, text), "Claude", true)
			return err
		})
		return board, said, err
	}
	board, said, err := draw(`{"parts": [
		{"id": "prices", "kind": "page", "name": "Prices", "path": "/prices", "brief": "All of them."},
		{"id": "supplier", "kind": "page", "name": "Supplier"},
		{"id": "lists", "kind": "data", "name": "Price lists"},
		{"id": "read", "kind": "job", "name": "Read the lists"},
		{"id": "folder", "kind": "outside", "name": "The shared folder"},
		{"id": "holidays", "kind": "page", "name": "Holidays"}],
		"lines": [["prices", "lists"], ["supplier", "lists"], ["read", "lists"], ["read", "folder"]],
		"notes": [{"at": "read", "text": "Which folder is it, and who puts the files there each morning?"}]}`)
	if err != nil || said != "On the board: 6 new parts, 4 new lines, 1 note." {
		t.Fatal(said, err)
	}
	for _, line := range board.Lines {
		if from, to := board.box(line.From), board.box(line.To); from.x+from.w+40 > to.x || line.Drawn != board.Rev {
			t.Errorf("%+v: %v is not left of %v", line, from, to)
		}
	}
	appTestNoOverlap(t, "the first drawing", board)
	if near, loose := board.beside(); len(near["read"]) != 1 || len(loose) != 0 {
		t.Fatalf("%v %v", near, loose)
	}
	if p := board.Parts["prices"]; p.By != "Claude" || p.Drawn != 1 || p.Path != "/prices" || p.Seed == 0 || p.From != "" {
		t.Fatalf("%+v", p)
	}

	// The second: a person moved one, and it stays; the new ones go beside
	// what they are joined to.
	changeAppCanvas("payments", func(c *appCanvas) error {
		return c.apply([]appCanvasOp{{Op: "set", On: "parts", ID: "lists", V: json.RawMessage(`{"x": 900, "y": 700, "name": "All lists"}`)}}, "Olga")
	})
	board, said, err = draw(`{"parts": [{"id": "lists", "brief": "One row for each part and date."}, {"id": "alert", "kind": "job", "name": "Price alert"}, {"id": "slack", "kind": "outside", "name": "Slack"}],
		"lines": [["alert", "lists"], ["alert", "slack"], ["prices", "lists"]]}`)
	if err != nil || said != "On the board: 2 new parts, 1 changed part, 2 new lines." {
		t.Fatal(said, err)
	}
	lists, alert := board.Parts["lists"], board.Parts["alert"]
	if lists.X != 900 || lists.Y != 700 || lists.Name != "All lists" || lists.Brief == "" || alert.X >= lists.X || lists.X-alert.X > 700 || board.Parts["slack"].X < alert.X {
		t.Fatalf("%+v %+v %+v", lists, alert, board.Parts["slack"])
	}
	appTestNoOverlap(t, "the second drawing", board)

	// What an agent gets wrong, it is told, and the board stays.
	for wrong, want := range map[string]string{
		`{"parts": [{"id": "Price Table", "name": "x"}]}`:           "small letters",
		`{"parts": [{"id": "x"}]}`:                                  "needs a name",
		`{"parts": [{"id": "x", "name": "X", "kind": "database"}]}`: "page, data, job, outside, or part",
		`{"lines": [["prices", "nothing"]]}`:                        "holidays",
		`{"lines": [["prices"]]}`:                                   "two ids",
		`{"lines": [["prices", "prices"]]}`:                         "twice",
		`{"notes": [{"at": "nothing", "text": "x"}]}`:               "isn't on the board",
		`{"lines": [["prices", "lists"]]}`:                          "has all of it",
	} {
		if _, _, err := draw(wrong); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", wrong, err)
		}
	}
	if after, _ := loadAppCanvas("payments"); after.Rev != board.Rev || len(after.Parts) != len(board.Parts) {
		t.Fatal("a drawing hi refused changed the board")
	}
}

// Whatever is drawn, and in however many steps, nothing lies over
// anything, and what was there stays where it was.
func TestAppCanvasPlaces(t *testing.T) {
	kinds := []string{"page", "data", "job", "outside", "part"}
	for seed := range int64(60) {
		r := rand.New(rand.NewSource(seed))
		c := &appCanvas{Parts: map[string]*appCanvasPart{}, Lines: map[string]*appCanvasLine{}, Notes: map[string]*appCanvasNote{}, Ink: map[string]*appCanvasInk{}}
		var ids []string
		for step := range 4 {
			before := map[string][2]float64{}
			for id, part := range c.Parts {
				before[id] = [2]float64{part.X, part.Y}
			}
			var d appCanvasDraw
			for i := range 1 + r.Intn(8) {
				id, name, kind := fmt.Sprintf("p%d-%d", step, i), "A part", kinds[r.Intn(len(kinds))]
				d.Parts = append(d.Parts, appCanvasDrawPart{ID: id, Name: &name, Kind: &kind})
				ids = append(ids, id)
				if r.Intn(3) == 0 {
					d.Notes = append(d.Notes, appCanvasDrawNote{At: id, Text: strings.Repeat("word ", 1+r.Intn(20))})
				}
			}
			for range r.Intn(10) { // circles too
				if a, b := ids[r.Intn(len(ids))], ids[r.Intn(len(ids))]; a != b {
					d.Lines = append(d.Lines, []string{a, b})
				}
			}
			if _, err := c.draw(d, "Claude", true); err != nil {
				t.Fatal(err)
			}
			for id, at := range before {
				if part := c.Parts[id]; part.X != at[0] || part.Y != at[1] {
					t.Fatalf("drawing %d moved %s", seed, id)
				}
			}
		}
		if err := c.tidy(); err != nil {
			t.Fatal(err)
		}
		boxes := []appCanvasBox{}
		for _, id := range c.partIDs() {
			boxes = append(boxes, c.box(id))
			for j := range len(boxes) - 1 {
				if boxes[len(boxes)-1].hits(boxes[j], 20) {
					t.Fatalf("drawing %d: %s lies over a part", seed, id)
				}
			}
		}
	}
}

// hi dev canvas, from the box to the board and back.
func TestAppDevCanvasClient(t *testing.T) {
	b, _ := appTestDevPage(t)
	box := b.devHandler()
	run := func(stdin string, args ...string) (string, error) {
		var out strings.Builder
		err := appDevCanvasClient(args, strings.NewReader(stdin), &out, func(method, path string, body, into any) error {
			data, _ := json.Marshal(body)
			recorder := httptest.NewRecorder()
			box.ServeHTTP(recorder, httptest.NewRequest(method, path, strings.NewReader(string(data))))
			if recorder.Code != http.StatusOK {
				var failure struct{ Error string }
				json.Unmarshal(recorder.Body.Bytes(), &failure)
				return fmt.Errorf("%s", failure.Error)
			}
			return json.Unmarshal(recorder.Body.Bytes(), into)
		})
		return out.String(), err
	}
	t.Setenv("HERDR_WORKSPACE_ID", "w2")
	must := func(stdin string, args ...string) string {
		t.Helper()
		out, err := run(stdin, args...)
		if err != nil {
			t.Fatal(args, err)
		}
		return out
	}
	if out := must(""); out != "The board is empty.\n" {
		t.Fatal(out)
	}
	must(`{"parts": [{"id": "prices", "kind": "page", "name": "Prices"}, {"id": "lists", "kind": "data", "name": "Price lists", "code": true}], "lines": [["prices", "lists"]]}`, "apply", "-")
	file := filepath.Join(t.TempDir(), "more.json")
	os.WriteFile(file, []byte(`{"parts": [{"id": "read", "kind": "job", "name": "Read the lists"}]}`), 0o600)
	must("", "apply", file)
	must("", "set", "prices", "--path", "/prices", "--files", "src/prices.ts, src/table.ts", "--brief", "All of them.")
	must("", "note", "prices", "Red over 5%")
	changeAppCanvas("payments", func(c *appCanvas) error { return c.apply([]appCanvasOp{{Op: "task", ID: "prices", N: 3}}, "Olga") })
	out := must("")
	for _, want := range []string{"3 parts, 1 line, 1 note", "prices  (page)  Prices: task #3, not on Stage yet", "uses: lists", "used by: prices", "files: src/prices.ts, src/table.ts", "address: /prices",
		"note beside it (n-2): Red over 5%", "lists  (data)  Price lists: in the app", "read  (job)  Read the lists: an idea, not built"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if one := must("", "show", "lists"); strings.Contains(one, "/prices") || !strings.Contains(one, "used by") {
		t.Error(one)
	}
	if asJSON := must("", "show", "--json"); !json.Valid([]byte(asJSON)) || !strings.Contains(asJSON, `"by": "Claude Code"`) {
		t.Error(asJSON)
	}
	must("", "line", "read", "lists", "prices")
	must(`{"parts": [{"id": "read", "brief": "At 06:00."}], "say": "Three parts. Which folder?"}`, "apply", "-")
	if notes := appDevNotes("payments"); notes["1-chart"].Text != "Three parts. Which folder?" {
		t.Errorf("%+v", notes)
	}
	must("", "rm", "read", "prices:lists")
	// A builder that says where its part lives makes no drawing to undo.
	board, _ := loadAppCanvas("payments")
	if len(board.Parts) != 2 || len(board.Lines) != 0 || board.Parts["prices"].Drawn != 1 || board.Notes["n-2"].Drawn == 0 {
		t.Fatalf("%+v", board.Parts["prices"])
	}
	for _, bad := range [][]string{{"rm", "prices"}, {"rm", "nothing"}, {"set", "prices"}, {"set", "prices", "--colour", "red"}, {"set", "nothing", "--path", "/x"}, {"paint"}, {"apply"}, {"show", "nothing"}} {
		if out, err := run("", bad...); err == nil {
			t.Errorf("%v: %s", bad, out)
		}
	}
	if _, err := run(`{"parts": [{"id": "x", "name": "X", "colour": "red"}]}`, "apply", "-"); err == nil || !strings.Contains(err.Error(), "colour") {
		t.Error(err)
	}
	if !strings.Contains(appDevInstructions, "hi dev canvas") || !strings.Contains(appDevUsage, "hi dev canvas apply") {
		t.Error("the agents aren't told of the board")
	}
	if skill, err := appDevSkills.ReadFile("skills/hi/app/hi-dev-canvas/SKILL.md"); err != nil || !strings.Contains(string(skill), "Draw this app") {
		t.Error(err)
	}
}

// What someone writes on the board opens Canvas, with an agent told to
// draw; tasks don't go there, and it ships nothing.
func TestAppDevCanvasSketch(t *testing.T) {
	b, ran := appTestDevPage(t)
	handler := b.devPageHandler()
	code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/canvas/sketch", map[string]any{"text": "An app that reads our price lists", "agent": "claude",
		"files": []map[string]string{{"name": "list.png", "data": "iVBORw0KGgo="}}})
	var result appDevSendResult
	if json.Unmarshal([]byte(body), &result); code != 200 || result.Branch != "canvas" || !result.Opened || !result.Started {
		t.Fatalf("%d %s", code, body)
	}
	all := strings.Join(*ran, "\n")
	for _, want := range []string{"worktree create --cwd /box/repo --branch canvas", "An app that reads our price lists", "hi-dev-canvas skill", "list.png", "the app is new"} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in what hi ran:\n%s", want, all)
		}
	}
	for _, bad := range []map[string]any{{}, {"text": "  "}, {"text": strings.Repeat("x", appDevChatTextMax+1)}, {"text": "x", "agent": "robot"}} {
		if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/canvas/sketch", bad); code == 200 {
			t.Errorf("%.60v: %s", bad, body)
		}
	}
	if code, _ := appTestDevPageCall(t, handler, appTestAskerKey, "POST", "api/canvas/sketch", map[string]any{"text": "x"}); code == 200 {
		t.Error("someone who only asks drew on the board")
	}
	if text, err := appCanvasSketchText(appCanvasSketchRequest{App: true}, false, ""); err != nil || !strings.Contains(text, "docs/map.md") {
		t.Error(text, err)
	}
	if appDevTakesTasks(appDevSpace{ID: "w4", Path: "/x", Branch: "canvas"}) || appDevSpaceName("canvas") != "Canvas" {
		t.Error("Canvas takes tasks")
	}
	if _, err := b.mergeDevBranch(appDevShipRequest{Branch: "canvas"}, "HEAD"); err == nil || !strings.Contains(err.Error(), "ships nothing") {
		t.Error(err)
	}
}

// What is real of a part: its job's last run, and the settings it lacks.
func TestAppCanvasReal(t *testing.T) {
	appTestDevPage(t)
	dir := appSlotJobsDir("payments", appSlotProduction)
	os.MkdirAll(dir, 0o700)
	now := time.Now().UTC()
	write := func(name string, job appJob) {
		data, _ := json.Marshal(job)
		os.WriteFile(filepath.Join(dir, name+".json"), data, 0o600)
	}
	write("read-the-lists", appJob{State: "done", Done: 214, Total: 214, Unit: "lists", At: now.Add(-time.Hour)})
	write("nightly", appJob{State: "blocked", Error: "The folder is empty.", At: now})
	write("slow", appJob{State: "running", Done: 3, At: now.Add(-2 * time.Hour)})
	board := &appCanvas{Parts: map[string]*appCanvasPart{
		"read":  {Kind: "job", Name: "Read the lists"},
		"count": {Kind: "job", Name: "Count", Job: "nightly"},
		"slow":  {Kind: "job", Name: "Slow one"},
		"page":  {Kind: "page", Name: "Nightly"},
		"shop":  {Kind: "outside", Name: "The shop", Keys: []string{"SHOP_TOKEN", "OPENROUTER_API_KEY"}},
	}}
	runs := appCanvasRuns("payments", board, now)
	if len(runs) != 3 || runs["read"].Done != 214 || runs["count"].Error != "The folder is empty." || runs["count"].Late || !runs["slow"].Late || runs["read"].Slot != appSlotProduction {
		t.Fatalf("%+v", runs)
	}
	if missing := appCanvasMissing("payments", board); len(missing) != 1 || !slices.Equal(missing["shop"], []string{"SHOP_TOKEN"}) {
		t.Fatalf("%v", missing)
	}
	// A value where a name goes is refused, so no key is kept on the board.
	for _, part := range []appCanvasPart{{Kind: "outside", Keys: []string{"sk-live-1234"}}, {Kind: "job", Job: "Read the lists"}} {
		if err := (&appCanvas{Parts: map[string]*appCanvasPart{"x": &part}}).tidy(); err == nil {
			t.Errorf("%+v was kept", part)
		}
	}
}
