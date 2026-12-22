package cli

// The agents' side of the board (docs/specs/approved/hi_app_dev_canvas.md,
// release 2): hi dev canvas in the dev box, which reads the board and
// draws on it, and Canvas, the workspace whose agent draws what people
// write on the board. An agent says what the parts are and what uses
// what; where they go is hi's (app_devcanvas_place.go), so it never moves
// what a person placed.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// appDevCanvasBranch is the branch of the workspace that draws. It stays,
// as Work does; it ships nothing, and tasks aren't sent there.
const appDevCanvasBranch = "canvas"

// appCanvasDraw is what hi dev canvas apply takes: parts to add or
// change, lines (the first uses the second), and notes beside parts.
type appCanvasDraw struct {
	Parts []appCanvasDrawPart `json:"parts,omitempty"`
	Lines [][]string          `json:"lines,omitempty"`
	Notes []appCanvasDrawNote `json:"notes,omitempty"`
	// Say is the agent's one line for the person, under the board: its
	// workspace's note (hi dev note), in the same command.
	Say string `json:"say,omitempty"`
}

// appCanvasDrawPart is a part an agent adds, or some fields of one that is
// there.
type appCanvasDrawPart struct {
	ID    string    `json:"id"`
	Kind  *string   `json:"kind,omitempty"`
	Name  *string   `json:"name,omitempty"`
	Brief *string   `json:"brief,omitempty"`
	Path  *string   `json:"path,omitempty"`
	Files *[]string `json:"files,omitempty"`
	Job   *string   `json:"job,omitempty"`
	Keys  *[]string `json:"keys,omitempty"`
	// Code says the app has it already: it is drawn solid, and has no task.
	Code *bool `json:"code,omitempty"`
}

type appCanvasDrawNote struct {
	At   string `json:"at,omitempty"` // the part it is beside
	Text string `json:"text"`
}

// appCanvasRequest is what the box asks of the board.
type appCanvasRequest struct {
	Workspace string        `json:"workspace,omitempty"` // herdr's, of the agent that asks
	Cwd       string        `json:"cwd,omitempty"`
	Draw      appCanvasDraw `json:"draw,omitzero"`
	Remove    []string      `json:"remove,omitempty"` // parts, notes, or a:b for a line
	// Mark says it is a drawing, which one undo on the page takes back;
	// a builder that notes its part's files isn't.
	Mark bool `json:"mark,omitempty"`
}

// draw adds and changes what an agent says, and says what it did.
func (c *appCanvas) draw(d appCanvasDraw, by string, mark bool) (string, error) {
	rev := 0
	if mark {
		rev = c.Rev + 1
	}
	var fresh, changed []string
	for _, p := range d.Parts {
		if !appCanvasID.MatchString(p.ID) {
			return "", fmt.Errorf("%q can't be a part's id: small letters, digits and -, such as price-table", p.ID)
		}
		part := c.Parts[p.ID]
		if part == nil {
			if p.Name == nil || strings.TrimSpace(*p.Name) == "" {
				return "", fmt.Errorf("%s isn't on the board yet, and a new part needs a name", p.ID)
			}
			part = &appCanvasPart{Kind: "part", Seed: appCanvasSeed(p.ID), By: by, At: time.Now().UTC()}
			c.Parts[p.ID] = part
			fresh = append(fresh, p.ID)
		} else if !slices.Contains(fresh, p.ID) {
			changed = append(changed, p.ID)
		}
		for _, field := range []struct {
			to   *string
			from *string
		}{{&part.Kind, p.Kind}, {&part.Name, p.Name}, {&part.Brief, p.Brief}, {&part.Path, p.Path}, {&part.Job, p.Job}} {
			if field.from != nil {
				*field.to = strings.TrimSpace(*field.from)
			}
		}
		if p.Files != nil {
			part.Files = *p.Files
		}
		if p.Keys != nil {
			part.Keys = *p.Keys
		}
		if p.Code != nil {
			part.From = ""
			if *p.Code {
				part.From = "code"
			}
		}
		if rev > 0 {
			part.Drawn = rev
		}
	}
	lines := 0
	for _, line := range d.Lines {
		if len(line) != 2 {
			return "", errors.New(`a line is two ids: ["price-table", "price-lists"] says the price table uses the price lists`)
		}
		for _, end := range line {
			if c.Parts[end] == nil {
				return "", fmt.Errorf("a line goes to %q, which isn't on the board; the parts are %s", end, strings.Join(c.partIDs(), ", "))
			}
		}
		if line[0] == line[1] {
			return "", fmt.Errorf("a line joins two parts, and this one has %s twice", line[0])
		}
		known := false
		for _, l := range c.Lines {
			known = known || l.From == line[0] && l.To == line[1]
		}
		if !known {
			c.Lines[c.freshID("l")] = &appCanvasLine{From: line[0], To: line[1], Drawn: rev}
			lines++
		}
	}
	for _, note := range d.Notes {
		if note.At != "" && c.Parts[note.At] == nil {
			return "", fmt.Errorf("a note is beside %q, which isn't on the board; the parts are %s", note.At, strings.Join(c.partIDs(), ", "))
		}
		if strings.TrimSpace(note.Text) == "" {
			return "", errors.New("a note needs its text")
		}
	}
	sides := c.placeParts(fresh, d.Notes)
	for _, note := range d.Notes {
		text := strings.TrimSpace(note.Text)
		at := c.placeNote(note.At, text, sides[note.At])
		c.Notes[c.freshID("n")] = &appCanvasNote{X: at.x, Y: at.y, Text: text, By: by, Drawn: rev}
	}
	var did []string
	for _, what := range []struct {
		n    int
		word string
	}{{len(fresh), "new part"}, {len(changed), "changed part"}, {lines, "new line"}, {len(d.Notes), "note"}} {
		if what.n > 0 {
			did = append(did, appPlural(what.n, what.word))
		}
	}
	if len(did) == 0 {
		return "", errors.New("nothing to draw: the board has all of it")
	}
	return "On the board: " + strings.Join(did, ", ") + ".", nil
}

// erase takes things off the board. A part that has a task is a person's
// to take off: its work is somewhere.
func (c *appCanvas) erase(ids []string) error {
	for _, id := range ids {
		from, to, line := strings.Cut(id, ":")
		switch {
		case line:
			found := false
			for key, l := range c.Lines {
				if l.From == from && l.To == to {
					delete(c.Lines, key)
					found = true
				}
			}
			if !found {
				return fmt.Errorf("there is no line from %s to %s", from, to)
			}
		case c.Parts[id] != nil:
			if len(c.Parts[id].Tasks) > 0 {
				return fmt.Errorf("%s has a task (#%d), so only a person takes it off the board", id, c.Parts[id].Tasks[len(c.Parts[id].Tasks)-1])
			}
			delete(c.Parts, id)
		case c.Notes[id] != nil:
			delete(c.Notes, id)
		default:
			return fmt.Errorf("%q isn't on the board; the parts are %s", id, strings.Join(c.partIDs(), ", "))
		}
	}
	return nil
}

// partIDs are the parts, as people read a board: from the left, then down.
func (c *appCanvas) partIDs() []string {
	ids := make([]string, 0, len(c.Parts))
	for id := range c.Parts {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := c.Parts[ids[i]], c.Parts[ids[j]]
		if a.X != b.X {
			return a.X < b.X
		}
		if a.Y != b.Y {
			return a.Y < b.Y
		}
		return ids[i] < ids[j]
	})
	return ids
}

func (c *appCanvas) freshID(kind string) string {
	for n := len(c.Lines) + len(c.Notes) + 1; ; n++ {
		id := fmt.Sprintf("%s-%d", kind, n)
		if c.Lines[id] == nil && c.Notes[id] == nil {
			return id
		}
	}
}

// appCanvasSeed is a part's pencil line, from its id.
func appCanvasSeed(id string) int {
	seed := 7
	for _, r := range id {
		seed = (seed*31 + int(r)) % 100000
	}
	return seed + 1
}

// ---------------------------------------------------------------------------
// the board as words, for an agent

// appCanvasFacts are what hi knows of the tasks the parts have.
type appCanvasFacts struct {
	Live   map[int]int  // the version each came out in
	Staged map[int]bool // on dev, not published
	// Missing are the settings production lacks, by part.
	Missing map[string][]string
}

func (b *appBroker) canvasFacts() appCanvasFacts {
	facts := appCanvasFacts{Live: appCanvasLive(b.team), Staged: map[int]bool{}}
	for _, change := range appDevChanges(b.repo, loadAppTasks(b.team)) {
		for _, n := range appChangeTickets(change) {
			facts.Staged[n] = true
		}
	}
	return facts
}

// says is what a part is now, in a few words.
func (f appCanvasFacts) says(part *appCanvasPart) string {
	version, staged, waits := 0, 0, 0
	for _, n := range part.Tasks {
		switch {
		case f.Live[n] > 0:
			version = max(version, f.Live[n])
		case f.Staged[n]:
			staged = n
		default:
			waits = n
		}
	}
	var says []string
	switch {
	case version > 0:
		says = append(says, fmt.Sprintf("live in v%d", version))
	case part.From == "code":
		says = append(says, "in the app")
	}
	if staged > 0 {
		says = append(says, fmt.Sprintf("on Stage (task #%d)", staged))
	}
	if waits > 0 {
		says = append(says, fmt.Sprintf("task #%d, not on Stage yet", waits))
	}
	if len(says) == 0 {
		return "an idea, not built"
	}
	return strings.Join(says, "; ")
}

// text is the board, or one part of it, for an agent to read.
func (c *appCanvas) text(facts appCanvasFacts, only string) (string, error) {
	if only != "" && c.Parts[only] == nil {
		return "", fmt.Errorf("%q isn't on the board; the parts are %s", only, strings.Join(c.partIDs(), ", "))
	}
	var out strings.Builder
	if only == "" {
		if len(c.Parts) == 0 && len(c.Notes) == 0 {
			return "The board is empty.\n", nil
		}
		fmt.Fprintf(&out, "The board: %s, %s, %s. A line says the first uses the second.\n", appPlural(len(c.Parts), "part"), appPlural(len(c.Lines), "line"), appPlural(len(c.Notes), "note"))
	}
	near, loose := c.beside()
	for _, id := range c.partIDs() {
		if only != "" && id != only {
			continue
		}
		part := c.Parts[id]
		fmt.Fprintf(&out, "\n%s  (%s)  %s: %s\n", id, part.Kind, firstNonEmpty(part.Name, "no name yet"), facts.says(part))
		line := func(label string, words ...string) {
			if len(words) > 0 {
				fmt.Fprintf(&out, "  %s: %s\n", label, strings.Join(words, ", "))
			}
		}
		if part.Brief != "" {
			fmt.Fprintf(&out, "  %s\n", strings.ReplaceAll(part.Brief, "\n", "\n  "))
		}
		if part.Path != "" {
			line("address", part.Path)
		}
		var uses, used []string
		for _, l := range c.Lines {
			if l.From == id {
				uses = append(uses, l.To)
			}
			if l.To == id {
				used = append(used, l.From)
			}
		}
		slices.Sort(uses)
		slices.Sort(used)
		line("uses", uses...)
		line("used by", used...)
		line("files", part.Files...)
		if len(part.Given) > 0 {
			var names []string
			for _, file := range part.Given {
				if file.URL != "" {
					file.Name += " (from " + file.URL + ")"
				}
				names = append(names, file.Name)
			}
			line("pictures and files people put on it", names...)
			fmt.Fprintf(&out, "    (hi dev canvas files %s saves them here, to look at)\n", id)
		}
		line("job", strings.Fields(part.Job)...)
		line("settings it needs", part.Keys...)
		line("production lacks", facts.Missing[id]...)
		for _, n := range near[id] {
			fmt.Fprintf(&out, "  note beside it (%s): %s\n", n, strings.ReplaceAll(c.Notes[n].Text, "\n", " / "))
		}
	}
	if only == "" && len(loose) > 0 {
		fmt.Fprintln(&out, "\nNotes beside no part:")
		for _, n := range loose {
			fmt.Fprintf(&out, "  %s: %s\n", n, strings.ReplaceAll(c.Notes[n].Text, "\n", " / "))
		}
	}
	return out.String(), nil
}

// ---------------------------------------------------------------------------
// the box's routes, and hi dev canvas

func (b *appBroker) devBoxCanvasRoutes(mux *http.ServeMux, reply func(http.ResponseWriter, any, error), decode func(*http.Request, any) error) {
	mux.HandleFunc("GET /canvas", func(w http.ResponseWriter, r *http.Request) {
		board, err := loadAppCanvas(b.team)
		if err != nil {
			reply(w, nil, err)
			return
		}
		facts := b.canvasFacts()
		facts.Missing = appCanvasMissing(b.team, board)
		text, err := board.text(facts, r.URL.Query().Get("part"))
		reply(w, map[string]any{"text": text, "canvas": board}, err)
	})
	mux.HandleFunc("GET /canvas/files", func(w http.ResponseWriter, r *http.Request) {
		files, err := b.canvasGiven(r.URL.Query().Get("part"))
		reply(w, map[string]any{"files": files}, err)
	})
	mux.HandleFunc("POST /canvas", func(w http.ResponseWriter, r *http.Request) {
		var request appCanvasRequest
		if err := decode(r, &request); err != nil {
			reply(w, nil, err)
			return
		}
		text, err := b.canvasFromBox(request)
		reply(w, map[string]string{"text": text}, err)
	})
}

// canvasFromBox is an agent's change to the board.
func (b *appBroker) canvasFromBox(request appCanvasRequest) (string, error) {
	by := "an agent"
	for _, space := range appDevSpacesNow(b.team) {
		if request.Workspace != "" && space.ID == request.Workspace || space.Path != "" && (request.Cwd == space.Path || strings.HasPrefix(request.Cwd, space.Path+"/")) {
			by = firstNonEmpty(devWatchAgentNames[space.Agent], space.Agent, by)
			break
		}
	}
	text := ""
	_, _, err := changeAppCanvas(b.team, func(c *appCanvas) error {
		if len(request.Remove) > 0 {
			if err := c.erase(request.Remove); err != nil {
				return err
			}
			text = "Off the board: " + strings.Join(request.Remove, ", ") + "."
		}
		if d := request.Draw; len(d.Parts)+len(d.Lines)+len(d.Notes) > 0 || text == "" {
			did, err := c.draw(d, by, request.Mark)
			if err != nil {
				return err
			}
			text = strings.TrimSpace(text + " " + did)
		}
		return nil
	})
	if err == nil && request.Draw.Say != "" {
		if _, err := b.devNote(request.Workspace, request.Cwd, request.Draw.Say); err != nil {
			text += " Your line for the person wasn't kept: " + err.Error()
		}
	}
	return text, err
}

// appDevCanvasClient is hi dev canvas, in the box.
func appDevCanvasClient(args []string, stdin io.Reader, stdout io.Writer, call appDevCall) error {
	usage := usageError{strings.TrimRight(appDevCommandUsage("canvas"), "\n")}
	if len(args) == 0 {
		args = []string{"show"}
	}
	request := appCanvasRequest{Workspace: os.Getenv("HERDR_WORKSPACE_ID")}
	request.Cwd, _ = os.Getwd()
	send := func() error {
		var answer struct{ Text string }
		if err := call("POST", "/canvas", request, &answer); err != nil {
			return err
		}
		fmt.Fprintln(stdout, answer.Text)
		return nil
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "show":
		part, asJSON := "", false
		for _, arg := range rest {
			switch {
			case arg == "--json":
				asJSON = true
			case part == "" && !strings.HasPrefix(arg, "-"):
				part = arg
			default:
				return usage
			}
		}
		var answer struct {
			Text   string
			Canvas json.RawMessage
		}
		if err := call("GET", "/canvas?part="+part, nil, &answer); err != nil {
			return err
		}
		if asJSON {
			var pretty bytes.Buffer
			if err := json.Indent(&pretty, answer.Canvas, "", "  "); err != nil {
				return err
			}
			fmt.Fprintln(stdout, pretty.String())
			return nil
		}
		fmt.Fprint(stdout, answer.Text)
		return nil
	case "files":
		if len(rest) != 1 || !appCanvasID.MatchString(rest[0]) {
			return usage
		}
		var answer struct{ Files []appAttachment }
		if err := call("GET", "/canvas/files?part="+rest[0], nil, &answer); err != nil {
			return err
		}
		return appSaveCanvasFiles(rest[0], answer.Files, stdout)
	case "apply":
		if len(rest) != 1 {
			return usage
		}
		in := stdin
		if rest[0] != "-" {
			file, err := os.Open(rest[0])
			if err != nil {
				return err
			}
			defer file.Close()
			in = file
		}
		read := json.NewDecoder(in)
		read.DisallowUnknownFields() // a field misspelled is said, not lost
		if err := read.Decode(&request.Draw); err != nil {
			return fmt.Errorf(`that isn't a drawing hi can read (%v): {"parts": [{"id": "prices", "kind": "page", "name": "Prices", "brief": "…"}], "lines": [["prices", "price-lists"]], "notes": [{"at": "prices", "text": "…"}], "say": "…"}`, err)
		}
		request.Mark = true
		return send()
	case "set":
		if len(rest) < 2 {
			return usage
		}
		part := appCanvasDrawPart{ID: rest[0]}
		for i := 1; i < len(rest); i++ {
			if rest[i] == "--code" {
				yes := true
				part.Code = &yes
				continue
			}
			if i+1 >= len(rest) {
				return usage
			}
			value := rest[i+1]
			switch rest[i] {
			case "--name":
				part.Name = &value
			case "--brief":
				if value == "-" {
					data, err := io.ReadAll(stdin)
					if err != nil {
						return err
					}
					value = string(data)
				}
				part.Brief = &value
			case "--kind":
				part.Kind = &value
			case "--path":
				part.Path = &value
			case "--job":
				part.Job = &value
			case "--files", "--keys":
				names := []string{}
				for _, name := range strings.Split(value, ",") {
					if name = strings.TrimSpace(name); name != "" {
						names = append(names, name)
					}
				}
				if rest[i] == "--files" {
					part.Files = &names
				} else {
					part.Keys = &names
				}
			default:
				return usage
			}
			i++
		}
		request.Draw.Parts = []appCanvasDrawPart{part}
		return send()
	case "note":
		if len(rest) != 2 {
			return usage
		}
		request.Draw.Notes = []appCanvasDrawNote{{At: rest[0], Text: rest[1]}}
		request.Mark = true
		return send()
	case "line":
		if len(rest) < 2 {
			return usage
		}
		for _, used := range rest[1:] {
			request.Draw.Lines = append(request.Draw.Lines, []string{rest[0], used})
		}
		request.Mark = true
		return send()
	case "rm":
		if len(rest) == 0 {
			return usage
		}
		request.Remove = rest
		return send()
	}
	return usage
}

// ---------------------------------------------------------------------------
// Canvas, the workspace that draws

// appCanvasSketchRequest is what someone writes on the board with nothing
// picked: an agent draws it.
type appCanvasSketchRequest struct {
	Text  string `json:"text"`
	Agent string `json:"agent,omitempty"` // for a workspace that opens
	// App asks for the app as it is, from its map and its code.
	App bool `json:"app,omitempty"`
	// Check asks whether the board is still true, and to put it right.
	Check bool `json:"check,omitempty"`
}

// appCanvasSketchText is what the agent that draws is told, at length the
// first time. The person's words come first, as Chat shows them.
func appCanvasSketchText(request appCanvasSketchRequest, first bool, known string) (string, error) {
	text := strings.TrimSpace(request.Text)
	if request.App {
		return strings.TrimSpace("Draw this app on its board, as it is now: its pages, what it keeps, its jobs, and the services outside it. "+text) +
			"\n\n(The board is Canvas, on the dev page. Read docs/map.md and the code, then draw with hi dev canvas, as the hi-dev-canvas skill says under \"Draw this app\". Change no code, and make no tasks.)", nil
	}
	if request.Check {
		return "Is the board still true? Compare it with the app, put right what differs, and tell me what it was." +
			"\n\n(The board is Canvas, on the dev page. Do it as the hi-dev-canvas skill says under \"Is the board still true?\". Change no code, and make no tasks." + known + ")", nil
	}
	switch {
	case text == "":
		return "", errors.New("say what to draw")
	case len(text) > appDevChatTextMax:
		return "", fmt.Errorf("that's longer than %s", formatDataSize(appDevChatTextMax))
	}
	if !first {
		return text + "\n\n(For the board, with hi dev canvas. No code, and no tasks." + known + ")", nil
	}
	return text + "\n\n(This is for the app's board: Canvas, on the dev page. Draw it as parts with hi dev canvas, as the hi-dev-canvas skill says. Change no code, and make no tasks: people press Build on the board when they like what you drew." + known + ")", nil
}

// canvasKnown saves the agent a look: that there is nothing to look at.
func (b *appBroker) canvasKnown() string {
	board, err := loadAppCanvas(b.team)
	if err != nil || len(board.Parts)+len(board.Notes) > 0 {
		return ""
	}
	known := " The board is empty"
	if versions, err := loadAppVersions(b.team); err == nil && versions.Production == 0 && len(appDevChanges(b.repo, loadAppTasks(b.team))) == 0 {
		known += ", and the app is new: there is nothing to read first"
	}
	return known + "."
}

// sketch gives the words to the agent of the workspace Canvas: it opens
// for them the first time, and later the same agent goes on, so it knows
// what was said.
func (b *appBroker) sketch(request appCanvasSketchRequest, body map[string]any, by string) (appDevSendResult, error) {
	config, err := loadApp(b.team)
	if err != nil {
		return appDevSendResult{}, err
	}
	if _, err := appCanvasSketchText(request, true, ""); err != nil {
		return appDevSendResult{}, err // before a workspace opens for it
	}
	agent := firstNonEmpty(request.Agent, "claude")
	if err := appDevAgentOK(b.team, agent, false); err != nil {
		return appDevSendResult{}, err
	}
	space, pane, made, err := appDevOpenLasting(config, appDevCanvasBranch, by)
	if err != nil {
		return appDevSendResult{}, err
	}
	known := ""
	if !request.Check {
		known = b.canvasKnown()
	} else if board, err := loadAppCanvas(b.team); err == nil {
		known = b.canvasGone(board)
	}
	text, _ := appCanvasSketchText(request, made, known)
	message, err := appDevChatMessage(b.team, space.ID, map[string]any{"text": text, "files": body["files"]})
	if err != nil {
		return appDevSendResult{}, err
	}
	result := appDevSendResult{Workspace: space.ID, Branch: space.Branch, Opened: made}
	if made {
		result.Started = true
		return result, appDevStartAgent(config, space.Branch, pane, agent, message)
	}
	return result, b.giveAgent(config, space, agent, appDevQueued{Text: message, Shown: firstNonEmpty(strings.TrimSpace(request.Text), map[bool]string{true: "Is the board still true?", false: "Draw this app"}[request.Check]), By: by}, &result)
}

// appCanvasNoteHeight is about how high the page draws a note of text.
func appCanvasNoteHeight(text string) float64 {
	rows := 0
	for _, line := range strings.Split(text, "\n") {
		rows += 1 + utf8.RuneCountInString(line)/18
	}
	return max(84, float64(24+rows*21))
}
