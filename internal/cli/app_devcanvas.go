package cli

// Canvas, the dev page's third mode (docs/specs/approved/hi_app_dev_canvas.md):
// a board where people draw the app as parts and build from it. This is
// the board's file, one for the app, dev-canvas.json in its folder, and
// the two routes the page has for it. The page sends what changed, not
// the whole board: hi takes the changes one at a time and counts them, so
// two people who move two parts lose nothing.
//
// What a part is now (an idea, being built, on Stage, live) is not kept
// here. The page works it out from the tasks, the workspaces and the
// changes each time.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	appCanvasMaxParts = 500
	appCanvasMaxOther = 2000 // lines, notes, and pencil strokes together
	appCanvasMaxBytes = 2 << 20
	appCanvasMaxBrief = 20000 // characters, as the page's box
	appCanvasMaxOps   = 1000
	appCanvasFar      = 1e6 // how far from the middle anything may be
)

// appCanvasSizes are the parts' kinds, and how wide and high the page
// draws each (canvas.js has the same, and a test compares them).
var appCanvasSizes = map[string][2]float64{
	"page": {252, 184}, "data": {226, 142}, "job": {256, 118}, "outside": {256, 118}, "part": {230, 124},
}

// appCanvas is the board.
type appCanvas struct {
	V     int                       `json:"v"`
	Rev   int                       `json:"rev"`
	Parts map[string]*appCanvasPart `json:"parts"`
	Lines map[string]*appCanvasLine `json:"lines"`
	Notes map[string]*appCanvasNote `json:"notes"`
	Ink   map[string]*appCanvasInk  `json:"ink"`
}

// appCanvasPart is a part of the app: a page, its data, a job, a service
// outside, or a part whose kind isn't decided.
type appCanvasPart struct {
	Kind  string  `json:"kind"`
	Name  string  `json:"name"`
	Brief string  `json:"brief,omitempty"` // what it should do
	Path  string  `json:"path,omitempty"`  // a page's address in the app
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Seed  int     `json:"seed,omitempty"` // its pencil line, always the same
	// From is "code" for a part that was there before it was on the board:
	// it has no task, and it is real.
	From string `json:"from,omitempty"`
	// Tasks are the tasks made from it, oldest first; Branch, the work the
	// last one went to.
	Tasks  []int    `json:"tasks,omitempty"`
	Branch string   `json:"branch,omitempty"`
	Files  []string `json:"files,omitempty"`
	// Given are the pictures and files people put on it, for whoever builds
	// it (app_devcanvas_files.go).
	Given []appCanvasFile `json:"given,omitempty"`
	// Job is the name its job reports with ($HI_JOBS_DIR), and Keys are the
	// settings it needs, as the agent that built it says.
	Job  string    `json:"job,omitempty"`
	Keys []string  `json:"keys,omitempty"`
	By   string    `json:"by,omitempty"`
	At   time.Time `json:"at,omitzero"`
	// Drawn is the board's count when an agent drew it, or changed it in a
	// drawing: the page undoes a drawing in one step. The same on a line
	// and a note.
	Drawn int `json:"drawn,omitempty"`
}

// appCanvasLine says one part uses another.
type appCanvasLine struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Drawn int    `json:"drawn,omitempty"`
}

type appCanvasNote struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Text string  `json:"text"`
	By   string  `json:"by,omitempty"`

	Drawn int `json:"drawn,omitempty"`
}

// appCanvasInk is a pencil stroke: an SVG path from its own corner.
type appCanvasInk struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
	D string  `json:"d"`
}

// appCanvasOp is one change: add a thing, set some of its fields, or rm
// it; or task, which adds task N to a part and says which work has it.
type appCanvasOp struct {
	Op     string          `json:"op"`
	On     string          `json:"on,omitempty"` // parts, lines, notes, ink
	ID     string          `json:"id"`
	V      json.RawMessage `json:"v,omitempty"`
	N      int             `json:"n,omitempty"`
	Branch string          `json:"branch,omitempty"`
}

var (
	appCanvasID     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,59}$`)
	appCanvasKey    = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,99}$`)
	appCanvasStroke = regexp.MustCompile(`^M[-0-9. ]+(?:[QLC][-0-9. ]+)*$`)
)

func appCanvasPath(team string) string { return filepath.Join(appDir(team), "dev-canvas.json") }

// loadAppCanvas reads the board: an empty one before the first change. A
// file hi can't read is an error, so it is never written over.
func loadAppCanvas(team string) (*appCanvas, error) {
	board, err := readAppCanvas(appCanvasPath(team))
	if errors.Is(err, os.ErrNotExist) {
		return board, nil
	}
	return board, err
}

// readAppCanvas reads a board's file, now's or a release's.
func readAppCanvas(path string) (*appCanvas, error) {
	board := &appCanvas{}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal(data, board); err != nil {
			return nil, fmt.Errorf("the board's file, %s, isn't one hi can read (a snapshot has an earlier one): %w", path, err)
		}
	}
	board.V = 1
	if board.Parts == nil {
		board.Parts = map[string]*appCanvasPart{}
	}
	if board.Lines == nil {
		board.Lines = map[string]*appCanvasLine{}
	}
	if board.Notes == nil {
		board.Notes = map[string]*appCanvasNote{}
	}
	if board.Ink == nil {
		board.Ink = map[string]*appCanvasInk{}
	}
	return board, err
}

// changeAppCanvas changes the board, one writer at a time, and returns it
// with the count it had before. An error leaves it as it was.
func changeAppCanvas(team string, change func(*appCanvas) error) (*appCanvas, int, error) {
	unlock, err := lockFile(appCanvasPath(team) + ".lock")
	if err != nil {
		return nil, 0, err
	}
	defer unlock()
	board, err := loadAppCanvas(team)
	if err != nil {
		return nil, 0, err
	}
	was := board.Rev
	if err := change(board); err != nil {
		return nil, was, err
	}
	if err := board.tidy(); err != nil {
		return nil, was, err
	}
	board.Rev++
	data, err := json.Marshal(board)
	if err != nil {
		return nil, was, err
	}
	if len(data) > appCanvasMaxBytes {
		return nil, was, fmt.Errorf("the board is full: it holds %s at most. Delete some drawings or parts", formatDataSize(appCanvasMaxBytes))
	}
	if err := writeFileAtomic(appCanvasPath(team), data, 0o600); err != nil {
		return board, was, err
	}
	devPresenceOf(team).changed(board.Rev)
	return board, was, nil
}

// apply makes the changes, by whom. A change to something that is gone is
// left out: someone else deleted it a moment ago.
func (c *appCanvas) apply(ops []appCanvasOp, by string) error {
	if len(ops) > appCanvasMaxOps {
		return fmt.Errorf("send %d changes at most at once", appCanvasMaxOps)
	}
	for _, op := range ops {
		if !appCanvasID.MatchString(op.ID) {
			return fmt.Errorf("%q isn't a name for something on the board", op.ID)
		}
		var err error
		switch op.Op {
		case "add", "set":
			err = c.put(op, by)
		case "rm":
			switch op.On {
			case "parts":
				delete(c.Parts, op.ID)
			case "lines":
				delete(c.Lines, op.ID)
			case "notes":
				delete(c.Notes, op.ID)
			case "ink":
				delete(c.Ink, op.ID)
			default:
				err = fmt.Errorf("the board has no %q", op.On)
			}
		case "task":
			part := c.Parts[op.ID]
			if part == nil {
				continue
			}
			known := false
			for _, n := range part.Tasks {
				known = known || n == op.N
			}
			if op.N > 0 && !known {
				part.Tasks = append(part.Tasks, op.N)
			}
			if op.Branch != "" {
				part.Branch = op.Branch
			}
		default:
			err = fmt.Errorf("%q isn't a change hi makes to the board", op.Op)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// put adds a thing, or sets the fields a change names.
func (c *appCanvas) put(op appCanvasOp, by string) error {
	add := op.Op == "add"
	into := func(thing any) error {
		if err := json.Unmarshal(op.V, thing); err != nil {
			return fmt.Errorf("%s %s: %w", op.On, op.ID, err)
		}
		return nil
	}
	switch op.On {
	case "parts":
		part := c.Parts[op.ID]
		if part == nil {
			if !add {
				return nil
			}
			part = &appCanvasPart{Kind: "part"}
		}
		if err := into(part); err != nil {
			return err
		}
		if add {
			part.By, part.At = by, time.Now().UTC()
		}
		c.Parts[op.ID] = part
	case "lines":
		line := c.Lines[op.ID]
		if line == nil {
			if !add {
				return nil
			}
			line = &appCanvasLine{}
		}
		if err := into(line); err != nil {
			return err
		}
		c.Lines[op.ID] = line
	case "notes":
		note := c.Notes[op.ID]
		if note == nil {
			if !add {
				return nil
			}
			note = &appCanvasNote{By: by}
		}
		if err := into(note); err != nil {
			return err
		}
		c.Notes[op.ID] = note
	case "ink":
		ink := c.Ink[op.ID]
		if ink == nil {
			if !add {
				return nil
			}
			ink = &appCanvasInk{}
		}
		if err := into(ink); err != nil {
			return err
		}
		c.Ink[op.ID] = ink
	default:
		return fmt.Errorf("the board has no %q", op.On)
	}
	return nil
}

// tidy checks the board, and takes off the lines whose part is gone.
func (c *appCanvas) tidy() error {
	if len(c.Parts) > appCanvasMaxParts {
		return fmt.Errorf("the board holds %d parts at most", appCanvasMaxParts)
	}
	if len(c.Lines)+len(c.Notes)+len(c.Ink) > appCanvasMaxOther {
		return fmt.Errorf("the board holds %d lines, notes and drawings at most", appCanvasMaxOther)
	}
	place := func(numbers ...float64) error {
		for _, n := range numbers {
			if math.IsNaN(n) || math.Abs(n) > appCanvasFar {
				return errors.New("that is too far from the middle of the board")
			}
		}
		return nil
	}
	for id, part := range c.Parts {
		if part == nil {
			delete(c.Parts, id)
			continue
		}
		if _, ok := appCanvasSizes[part.Kind]; !ok {
			return fmt.Errorf("%q isn't a kind of part: page, data, job, outside, or part", part.Kind)
		}
		if part.From != "" && part.From != "code" {
			return fmt.Errorf("a part comes from %q, or from the board", "code")
		}
		if err := place(part.X, part.Y); err != nil {
			return err
		}
		if err := part.tidyGiven(); err != nil {
			return err
		}
		if part.Job != "" && !appJobName.MatchString(part.Job) {
			return fmt.Errorf("%q isn't a job's name: it is what the job reports with, such as read-lists", part.Job)
		}
		for _, key := range part.Keys {
			if !appCanvasKey.MatchString(key) {
				return fmt.Errorf("%q isn't a setting's name, such as SHOP_TOKEN; never put its value on the board", key)
			}
		}
		part.Name = strings.Join(strings.Fields(part.Name), " ")
		if utf8.RuneCountInString(part.Name) > 120 {
			part.Name = string([]rune(part.Name)[:119]) + "…"
		}
		switch {
		case utf8.RuneCountInString(part.Brief) > appCanvasMaxBrief:
			return fmt.Errorf("what %q should do is longer than %d characters", part.Name, appCanvasMaxBrief)
		case len(part.Path) > 300 || len(part.Branch) > 200 || len(part.Files) > 100 || len(part.Keys) > 30 || len(part.Tasks) > 500:
			return fmt.Errorf("%q has more in it than a part holds", part.Name)
		}
	}
	joined := map[[2]string]bool{}
	for id, line := range c.Lines {
		if line == nil || c.Parts[line.From] == nil || c.Parts[line.To] == nil || line.From == line.To || joined[[2]string{line.From, line.To}] {
			delete(c.Lines, id)
			continue
		}
		joined[[2]string{line.From, line.To}] = true
	}
	for id, note := range c.Notes {
		if note == nil {
			delete(c.Notes, id)
			continue
		}
		if utf8.RuneCountInString(note.Text) > 4000 {
			return errors.New("a note holds 4,000 characters at most; a part's own words can be longer")
		}
		if err := place(note.X, note.Y); err != nil {
			return err
		}
	}
	for id, ink := range c.Ink {
		if ink == nil {
			delete(c.Ink, id)
			continue
		}
		if len(ink.D) > 20<<10 || !appCanvasStroke.MatchString(ink.D) {
			return errors.New("that isn't a pencil stroke hi can keep")
		}
		if err := place(ink.X, ink.Y, ink.W, ink.H); err != nil {
			return err
		}
	}
	return nil
}

// noteAppCanvasUse counts, by day and person, the parts a person built
// from the board, 0 on a day they only drew: whether Canvas is worth
// keeping is decided on it (the spec, "Is it worth keeping"). Four months
// are kept, in dev-canvas-use.json beside the board.
func noteAppCanvasUse(team, person string, ops []appCanvasOp, now time.Time) error {
	path := filepath.Join(appDir(team), "dev-canvas-use.json")
	unlock, err := lockFile(appCanvasPath(team) + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	days := map[string]map[string]int{}
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &days) != nil {
		days = map[string]map[string]int{}
	}
	day, built := now.Format(time.DateOnly), 0
	for _, op := range ops {
		if op.Op == "task" && op.N > 0 {
			built++
		}
	}
	if _, known := days[day][person]; known && built == 0 {
		return nil
	}
	if days[day] == nil {
		days[day] = map[string]int{}
	}
	days[day][person] += built
	for old := range days {
		if old < now.AddDate(0, -4, 0).Format(time.DateOnly) {
			delete(days, old)
		}
	}
	data, err := json.Marshal(days)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data, 0o600)
}

// appCanvasView is the board as the page gets it.
type appCanvasView struct {
	Rev int `json:"rev"`
	// Canvas is the board, when the page has an older one.
	Canvas *appCanvas `json:"canvas,omitempty"`
	// Live is the version each task was released in, by its number: a part
	// is live when a release has a change that names its task. A task that
	// was only closed makes no part live.
	Live map[int]int `json:"live"`
	// Runs are the jobs' last runs, and Missing the settings production
	// lacks, by part (app_devcanvas_real.go).
	Runs    map[string]appCanvasRun `json:"runs,omitempty"`
	Missing map[string][]string     `json:"missing,omitempty"`
	// Waits are the parts whose turn to be built comes later
	// (app_devcanvas_build.go), and Past the releases with a copy of the
	// board, newest first (app_devcanvas_past.go).
	Waits map[string]appCanvasWait `json:"waits,omitempty"`
	Past  []int                    `json:"past,omitempty"`
}

// appCanvasLive is the version production has of each task's change.
func appCanvasLive(team string) map[int]int {
	versions, err := loadAppVersions(team)
	if err != nil {
		return map[int]int{}
	}
	return appCanvasLiveAt(team, versions.Production)
}

// appCanvasLiveAt is the same when production was at version.
func appCanvasLiveAt(team string, version int) map[int]int {
	live := map[int]int{}
	versions, err := loadAppVersions(team)
	if err != nil || version == 0 {
		return live
	}
	byID := map[string]appTask{}
	for _, task := range loadAppTasks(team) {
		byID[task.ID] = task
	}
	for _, release := range versions.Releases {
		if release.Version > version { // rolled back, or later
			continue
		}
		for _, change := range release.Changes {
			id, _, _ := strings.Cut(change, " ")
			if task, ok := byID[id]; ok {
				for _, n := range appChangeTickets(task) {
					live[n] = release.Version
				}
			}
		}
	}
	return live
}

// devCanvasRoutes are the board on the dev page: read it, change it.
func (b *appBroker) devCanvasRoutes(mux *http.ServeMux, builder func(http.ResponseWriter, *http.Request) (appPersonKey, bool),
	reply func(http.ResponseWriter, int, any), failure func(http.ResponseWriter, int, error)) {
	mux.HandleFunc("GET "+appDevPagePrefix+"api/canvas", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		board, err := loadAppCanvas(b.team)
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		view := b.canvasView(board)
		if r.URL.Query().Get("since") != fmt.Sprint(board.Rev) {
			view.Canvas = board
		}
		reply(w, http.StatusOK, view)
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/canvas", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			Since int           `json:"since"`
			Ops   []appCanvasOp `json:"ops"`
		}
		if err := decodeBody(r, appCanvasMaxBytes, &request); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		board, was, err := changeAppCanvas(b.team, func(c *appCanvas) error { return c.apply(request.Ops, person.Name) })
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		if err := noteAppCanvasUse(b.team, person.Name, request.Ops, time.Now()); err != nil {
			fmt.Fprintf(os.Stderr, "hi: the board's count: %v\n", err)
		}
		view := b.canvasView(board)
		if was != request.Since { // someone else changed it too
			view.Canvas = board
		}
		reply(w, http.StatusOK, view)
	})
	// Build: hi starts the agents, some now and the rest in their turn
	// (app_devcanvas_build.go). It answers before they are started.
	mux.HandleFunc("POST "+appDevPagePrefix+"api/canvas/build", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request appCanvasBuildRequest
		if err := decodeBody(r, 1<<20, &request); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		if err := b.queueBuild(request, person.Name, person.User, time.Now()); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		go b.canvasBuildNext(os.Stderr)
		reply(w, http.StatusOK, map[string]any{"waits": appCanvasWaits(b.team)})
	})
	mux.HandleFunc("GET "+appDevPagePrefix+"api/canvas/at", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		version, err := strconv.Atoi(r.URL.Query().Get("v"))
		if err != nil || version < 1 {
			failure(w, http.StatusBadRequest, errors.New("say which release: ?v=3"))
			return
		}
		past, err := loadAppCanvasAt(b.team, version)
		if err != nil {
			failure(w, http.StatusNotFound, err)
			return
		}
		reply(w, http.StatusOK, past)
	})
	b.devCanvasAnswersRoute(mux, builder, reply, failure)
	b.devCanvasFileRoutes(mux, builder, reply, failure)
	b.devCanvasLinkRoutes(mux, builder, reply, failure)
	// What someone wrote with nothing picked: the agent of the workspace
	// Canvas draws it (app_devcanvas_box.go).
	mux.HandleFunc("POST "+appDevPagePrefix+"api/canvas/sketch", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		body := map[string]any{}
		if err := decodeBody(r, appMaxAttachments*4/3+1<<20, &body); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		request := appCanvasSketchRequest{}
		request.Text, _ = body["text"].(string)
		request.Agent, _ = body["agent"].(string)
		request.App, _ = body["app"].(bool)
		request.Check, _ = body["check"].(bool)
		result, err := b.sketch(request, body, person.Name)
		if result.Opened {
			appDevStartedUser(b.team, result.Branch, person.User)
		}
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, result)
	})
}
