package cli

// The dev box's memory (docs/specs/approved/hi_app_dev_memory.md): what
// the agents that build the app learned and the code can't say, such as
// what someone decided and why, how a person wants things done, or a trap
// of the box. One for the app: Claude Code, Codex and agy share it, in
// every workspace.
//
// The notes are hi's, in dev-memory.json in the app's folder, word for
// word. The app's Hindsight has them in a bank of their own beside the
// lead's and the knowledge's, <bank>-dev, only to find them by meaning:
// each note whole ("chunks"), so no model reads or changes one, and
// keeping and finding cost nothing. The bank can be lost; the notes make
// it again.
//
// An agent keeps a note with hi dev memory keep. Notes come back by
// themselves: their titles at a session's start, and whole with a message
// or a task whose words they match, through the agents' hooks and hi dev
// task show. The titles are what finds a note when the words don't: an
// agent told "do what TODO.md says" never asked the memory in the spec's
// test, and with the titles before it, it read the right note each time.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	appDevMemoryFile = "dev-memory.json"
	// appDevMemoryMaxText is a note's length, in characters: one fact. One
	// taken over from Claude Code's own memory may be longer.
	appDevMemoryMaxText = 1000
	appDevMemoryMaxTook = 2500
	// appDevMemoryTop is the most notes that come at once, and
	// appDevMemoryClip what is shown of each with a message.
	appDevMemoryTop  = 5
	appDevMemoryClip = 700
	// appDevMemoryTitle is a title's length, and appDevMemoryTitles how
	// much of them a session's start gets: Claude Code takes 10,000
	// characters from a hook.
	appDevMemoryTitle  = 90
	appDevMemoryTitles = 9000
	// How alike in meaning (0 to 1) a note and the words must be: to come
	// by itself, when asked for, and for a note that may say the same. In
	// the spec's test, a note that mattered had 0.45 to 0.71 with its
	// task's words, and most that didn't less than 0.40.
	appDevMemoryLeast = 0.40
	appDevMemoryAsked = 0.30
	appDevMemoryNear  = 0.60
	// appDevMemoryQuery is how much of a message is looked up, in
	// characters.
	appDevMemoryQuery = 1500
	// appDevMemoryProfile goes up when the bank's settings change.
	appDevMemoryProfile = 1
	// appDevMemorySessions is how many sessions' given notes are kept.
	appDevMemorySessions = 200
)

// appDevMemoryNote is one note.
type appDevMemoryNote struct {
	ID      string    `json:"id"` // m-12
	Title   string    `json:"title"`
	Text    string    `json:"text"`
	Work    string    `json:"work,omitempty"` // the branch it was kept on
	Kept    time.Time `json:"kept"`
	Changed time.Time `json:"changed,omitzero"`
	// Always is a rule for all work, such as a freeze: no search finds it
	// by a message's words, so its title comes first, whatever its age.
	Always bool `json:"always,omitempty"`
	// Was are its words before each change, the newest last.
	Was []string `json:"was,omitempty"`
	// Stored is the hash of the content the bank has.
	Stored string `json:"stored,omitempty"`
}

// appDevMemoryState is dev-memory.json.
type appDevMemoryState struct {
	Next  int                `json:"next"`
	Notes []appDevMemoryNote `json:"notes"`
	// Gone are the notes the bank still has to lose.
	Gone []string `json:"gone,omitempty"`
	// Bank and Profile are the bank as hi set it up.
	Bank    string `json:"bank,omitempty"`
	Profile int    `json:"profile,omitempty"`
	// Took are the files of Claude Code's own memory hi took over, each
	// once: a note removed here stays removed.
	Took []string `json:"took,omitempty"`
	// ClaudeOff says hi turned Claude Code's own memory off in the box,
	// so hi turns it on again with this one off.
	ClaudeOff bool `json:"claude_off,omitempty"`
}

func (state *appDevMemoryState) find(id string) *appDevMemoryNote {
	for i := range state.Notes {
		if state.Notes[i].ID == id {
			return &state.Notes[i]
		}
	}
	return nil
}

// at is when a note was last right, as far as anyone said.
func (note appDevMemoryNote) at() time.Time {
	if !note.Changed.IsZero() {
		return note.Changed
	}
	return note.Kept
}

func (note appDevMemoryNote) day() string { return note.at().UTC().Format("2006-01-02") }

// content is what the bank has of a note.
func (note appDevMemoryNote) content() string { return note.Title + "\n" + note.Text }

// appDevMemoryOn says whether the dev box has the memory: unless it is
// off, or the app has no Hindsight ("memory": "off"). Then Claude Code
// keeps its own.
func appDevMemoryOn(config appConfig) bool {
	return config.DevMemory != "off" && appMemoryOn(config)
}

func appDevMemoryBank(config appConfig) string { return config.madeAs() + "-dev" }

func appDevMemoryPath(team string) string { return filepath.Join(appDir(team), appDevMemoryFile) }

func loadAppDevMemory(team string) appDevMemoryState {
	var state appDevMemoryState
	readJSONFile(appDevMemoryPath(team), &state)
	return state
}

// appDevMemoryChange changes the notes, one change at a time: the app's
// service, and hi app dev on the machine.
func appDevMemoryChange(team string, change func(*appDevMemoryState) error) error {
	unlock, err := lockFile(appDevMemoryPath(team) + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	state := loadAppDevMemory(team)
	if err := change(&state); err != nil {
		return err
	}
	return writeJSONFile(appDevMemoryPath(team), state, 0o600)
}

// ---------------------------------------------------------------------------
// the bank

// appDevMemorySync gives the bank what it lacks, and takes out what is
// gone. What fails is tried again at the next look.
func appDevMemorySync(config appConfig) error {
	state := loadAppDevMemory(config.Name)
	bank := appDevMemoryBank(config)
	waiting := len(state.Gone) > 0 || len(state.Notes) > 0 && (state.Bank != bank || state.Profile != appDevMemoryProfile)
	for _, note := range state.Notes {
		waiting = waiting || note.Stored != appSlackHash(note.content())
	}
	if !waiting {
		return nil
	}
	if !appHindsightRunning(config.Name) {
		return errAppDevMemoryDown
	}
	return appDevMemoryChange(config.Name, func(state *appDevMemoryState) error {
		return appDevMemoryStore(config, state)
	})
}

var errAppDevMemoryDown = errors.New("the app's memory isn't running: it runs while the app's service does, and takes a minute to start")

func appDevMemoryStore(config appConfig, state *appDevMemoryState) error {
	bank := appDevMemoryBank(config)
	if state.Bank != bank || state.Profile != appDevMemoryProfile {
		// Whole notes, no model, no summaries. The reranker is off: it
		// found the right note less often than the meaning alone, and
		// takes most of a search's time.
		if err := appHindsightDo(config.Name, appHindsightRequest{Method: "PUT", Path: appHindsightBankPath(bank, ""),
			JSON: map[string]any{"retain_extraction_mode": "chunks", "enable_observations": false}}, nil); err != nil {
			return err
		}
		if err := appHindsightDo(config.Name, appHindsightRequest{Method: "PATCH", Path: appHindsightBankPath(bank, "/config"),
			JSON: map[string]any{"updates": map[string]any{"enable_reranking": false}}}, nil); err != nil {
			return err
		}
		state.Bank, state.Profile = bank, appDevMemoryProfile
	}
	for len(state.Gone) > 0 {
		err := appHindsightDo(config.Name, appHindsightRequest{Method: "DELETE", Path: appHindsightBankPath(bank, "/documents/"+state.Gone[0])}, nil)
		if err != nil && !strings.Contains(err.Error(), "answered 404") {
			return err
		}
		state.Gone = state.Gone[1:]
	}
	var items []map[string]any
	var stored []*appDevMemoryNote
	flush := func() error {
		if len(items) == 0 {
			return nil
		}
		if err := appHindsightDo(config.Name, appHindsightRequest{Method: "POST", Path: appHindsightBankPath(bank, "/memories"),
			JSON: map[string]any{"items": items, "async": false}}, nil); err != nil {
			return err
		}
		for _, note := range stored {
			note.Stored = appSlackHash(note.content())
		}
		items, stored = nil, nil
		return nil
	}
	for i := range state.Notes {
		note := &state.Notes[i]
		if note.Stored == appSlackHash(note.content()) {
			continue
		}
		items = append(items, map[string]any{"content": note.content(), "document_id": note.ID, "update_mode": "replace", "timestamp": note.day() + "T12:00:00Z"})
		if stored = append(stored, note); len(items) == 25 {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	return flush()
}

// appDevMemoryFind is the notes nearest in meaning to the words, the
// nearest first: at most top, and none less alike than least.
func appDevMemoryFind(config appConfig, words string, top int, least float64) ([]appDevMemoryNote, error) {
	words = strings.TrimSpace(clipRunes(words, appDevMemoryQuery))
	if words == "" || len(loadAppDevMemory(config.Name).Notes) == 0 {
		return nil, nil
	}
	if err := appDevMemorySync(config); err != nil {
		return nil, err
	}
	type hit struct {
		Document string `json:"document_id"`
		Scores   struct {
			Semantic float64 `json:"semantic"`
		} `json:"scores"`
	}
	var answer struct{ Results []hit }
	ask := func() error {
		return appHindsightDo(config.Name, appHindsightRequest{Method: "POST", Path: appHindsightBankPath(appDevMemoryBank(config), "/memories/recall"),
			JSON: map[string]any{"query": words, "budget": "low", "max_tokens": 16000}}, &answer)
	}
	if !appHindsightRunning(config.Name) {
		return nil, errAppDevMemoryDown
	}
	err := ask()
	if err != nil && strings.Contains(err.Error(), "answered 404") {
		// The bank is lost, such as with a memory folder restored from
		// before it: made again from the notes.
		if err = appDevMemoryChange(config.Name, func(state *appDevMemoryState) error {
			state.Bank, state.Gone = "", nil
			for i := range state.Notes {
				state.Notes[i].Stored = ""
			}
			return appDevMemoryStore(config, state)
		}); err == nil {
			err = ask()
		}
	}
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(answer.Results, func(a, b hit) int { return cmp.Compare(b.Scores.Semantic, a.Scores.Semantic) })
	state := loadAppDevMemory(config.Name)
	var found []appDevMemoryNote
	for _, result := range answer.Results {
		if note := state.find(result.Document); note != nil && result.Scores.Semantic >= least && len(found) < top {
			found = append(found, *note)
		}
	}
	return found, nil
}

// ---------------------------------------------------------------------------
// keeping and removing

// appDevMemoryTexts are a note's title and words as kept, or why they
// aren't. Without a title it is the words' first sentence.
func appDevMemoryTexts(team, title, text string, most int) (string, string, error) {
	title, text = strings.Join(strings.Fields(title), " "), strings.TrimSpace(text)
	if title == "" {
		title, _, _ = strings.Cut(strings.Join(strings.Fields(text), " "), ". ")
		title = clipRunes(strings.TrimSuffix(title, "."), appDevMemoryTitle)
	}
	switch {
	case text == "":
		return "", "", errors.New("say what to keep: " + appDevMemoryKeepUsage)
	case !utf8.ValidString(title + text):
		return "", "", errors.New("the note isn't text")
	case utf8.RuneCountInString(title) > appDevMemoryTitle:
		return "", "", fmt.Errorf("the title is what an agent sees first, at most %d characters; this is %d", appDevMemoryTitle, utf8.RuneCountInString(title))
	case utf8.RuneCountInString(text) > most:
		return "", "", fmt.Errorf("a note is one fact, at most %d characters; this is %d. Split it, or put the long version in docs/ and keep where it is", most, utf8.RuneCountInString(text))
	}
	for _, slot := range []string{appSlotProduction, appSlotPreview} {
		for _, mask := range appDevViewMasks(team, slot) {
			if strings.Contains(title+"\n"+text, mask[0]) {
				return "", "", fmt.Errorf("the note has the value of %s in it: name the setting, not its value", strings.Trim(mask[1], "‹›"))
			}
		}
	}
	return title, text, nil
}

const appDevMemoryKeepUsage = `hi dev memory keep "<title: the rule in a few words>" "<one fact, its reason, who said it>" [--always] [--replace <id>]`

// appDevMemoryKeep keeps a note, or with replace puts it in place of one,
// and gives the others that may say the same.
func appDevMemoryKeep(config appConfig, title, text, replace, work string, always bool, now time.Time) (appDevMemoryNote, []appDevMemoryNote, error) {
	var kept appDevMemoryNote
	title, text, err := appDevMemoryTexts(config.Name, title, text, appDevMemoryMaxText)
	if err != nil {
		return kept, nil, err
	}
	err = appDevMemoryChange(config.Name, func(state *appDevMemoryState) error {
		if replace == "" {
			for i := range state.Notes {
				if note := &state.Notes[i]; note.Text == text {
					note.Always = note.Always || always
					kept = *note // said again: nothing to add
					return nil
				}
			}
			kept = state.add(appDevMemoryNote{Title: title, Text: text, Work: work, Always: always, Kept: now.UTC()})
			return nil
		}
		note := state.find(replace)
		if note == nil {
			return fmt.Errorf("there is no note %s; hi dev memory lists them", replace)
		}
		if note.Text != text {
			note.Was = append(note.Was, note.Text)
		}
		note.Title, note.Text, note.Work, note.Changed = title, text, firstNonEmpty(work, note.Work), now.UTC()
		note.Always = note.Always || always
		kept = *note
		return nil
	})
	if err != nil {
		return kept, nil, err
	}
	// It is kept; what may say the same is help, and can fail.
	near, _ := appDevMemoryFind(config, kept.content(), appDevMemoryTop, appDevMemoryNear)
	near = slices.DeleteFunc(near, func(note appDevMemoryNote) bool { return note.ID == kept.ID })
	return kept, near, nil
}

func (state *appDevMemoryState) add(note appDevMemoryNote) appDevMemoryNote {
	state.Next++
	note.ID = "m-" + strconv.Itoa(state.Next)
	state.Notes = append(state.Notes, note)
	return note
}

var errAppDevMemoryOff = errors.New("the dev box's memory is off for this app; an admin turns it on: hi app dev <app> memory on")

func appDevMemoryRemove(config appConfig, id string) error {
	err := appDevMemoryChange(config.Name, func(state *appDevMemoryState) error {
		if state.find(id) == nil {
			return fmt.Errorf("there is no note %s", id)
		}
		state.Notes = slices.DeleteFunc(state.Notes, func(note appDevMemoryNote) bool { return note.ID == id })
		state.Gone = append(state.Gone, id)
		return nil
	})
	if err == nil {
		appDevMemorySync(config) // else at the next look
	}
	return err
}

// ---------------------------------------------------------------------------
// Claude Code's own memory

// appDevClaudeMemoryDir is where Claude Code keeps its own notes on the
// app in the box: one folder for the clone and all its worktrees.
func appDevClaudeMemoryDir(home string) string {
	return filepath.Join(home, ".claude", "projects", "-box-repo", "memory")
}

var appDevMemoryFront = regexp.MustCompile(`(?s)\A---\n(.*?)\n---\n`)

// appDevMemoryTake takes over the notes Claude Code kept by itself, each
// once: with this memory on, its own is off. Its files stay.
func appDevMemoryTake(config appConfig, home string, now time.Time) error {
	dir := appDevClaudeMemoryDir(home)
	root, rel, err := boxedOpen(home, dir)
	if err != nil {
		return nil // it has none
	}
	defer root.Close()
	folder, err := root.Open(rel)
	if err != nil {
		return nil
	}
	defer folder.Close()
	names, err := folder.Readdirnames(-1)
	if err != nil {
		return nil
	}
	slices.Sort(names)
	had := loadAppDevMemory(config.Name).Took
	took := map[string]appDevMemoryNote{}
	for _, name := range names {
		if slices.Contains(had, name) || name == "MEMORY.md" || !strings.HasSuffix(name, ".md") {
			continue
		}
		data, err := boxedReadFile(home, filepath.Join(dir, name))
		if err != nil {
			continue
		}
		body, title, at, always := string(data), "", now, false
		if front := appDevMemoryFront.FindStringSubmatch(body); front != nil {
			body = body[len(front[0]):]
			for _, line := range strings.Split(front[1], "\n") {
				key, value, _ := strings.Cut(strings.TrimSpace(line), ":")
				switch value = strings.Trim(strings.TrimSpace(value), `"'`); key {
				case "description":
					title = clipRunes(strings.Join(strings.Fields(value), " "), appDevMemoryTitle)
				case "type":
					// What it knows of the person, and how they want things done.
					always = value == "user" || value == "feedback"
				case "modified":
					if when, err := time.Parse(time.RFC3339, value); err == nil {
						at = when
					}
				}
			}
		}
		title, body, err = appDevMemoryTexts(config.Name, title, clipRunes(strings.TrimSpace(body), appDevMemoryMaxTook), appDevMemoryMaxTook)
		if err == nil {
			took[name] = appDevMemoryNote{Title: title, Text: body, Always: always, Kept: at.UTC()}
		}
	}
	if len(took) == 0 {
		return nil
	}
	return appDevMemoryChange(config.Name, func(state *appDevMemoryState) error {
		for _, name := range sortedKeys(took) {
			if !slices.Contains(state.Took, name) {
				state.add(took[name])
				state.Took = append(state.Took, name)
			}
		}
		return nil
	})
}

// appDevMemoryClaude turns Claude Code's own memory off in the box's
// settings while the app's is on, so an agent has one place to keep a
// note, and on again after. An owner's own choice stays.
func appDevMemoryClaude(config appConfig, home string) error {
	on := appDevMemoryOn(config)
	state := loadAppDevMemory(config.Name)
	path := filepath.Join(home, ".claude", "settings.json")
	data, ok := boxedReadToUpdate(home, path)
	if !ok {
		return nil
	}
	settings := map[string]any{}
	if len(data) > 0 && json.Unmarshal(data, &settings) != nil {
		return nil
	}
	_, set := settings["autoMemoryEnabled"]
	switch {
	case on && !set:
		settings["autoMemoryEnabled"] = false
	case !on && state.ClaudeOff:
		if settings["autoMemoryEnabled"] == false {
			delete(settings, "autoMemoryEnabled")
		}
	default:
		return nil
	}
	data, _ = json.MarshalIndent(settings, "", "  ")
	if err := boxedWriteFile(home, path, data, 0o600); err != nil {
		return err
	}
	return appDevMemoryChange(config.Name, func(state *appDevMemoryState) error {
		state.ClaudeOff = on
		return nil
	})
}

// ---------------------------------------------------------------------------
// notes that come by themselves

// appDevMemoryIntro is above notes that come by themselves: they are from
// agents before, and may be old.
const appDevMemoryIntro = "From the app's memory (hi dev memory): what agents before you noted, true on the day it says, for you to weigh. It may not matter here."

// appDevMemoryLines is notes as an agent reads them.
func appDevMemoryLines(notes []appDevMemoryNote, clip int) string {
	var text strings.Builder
	for _, note := range notes {
		words := note.Text
		if clip > 0 && utf8.RuneCountInString(words) > clip {
			words = clipRunes(words, clip) + " (more: hi dev memory show " + note.ID + ")"
		}
		if !strings.HasPrefix(words, note.Title) {
			words = note.Title + ". " + words
		}
		fmt.Fprintf(&text, "- %s (%s): %s\n", note.ID, note.day(), words)
	}
	return text.String()
}

func appDevMemoryBrief(notes []appDevMemoryNote) string {
	if len(notes) == 0 {
		return ""
	}
	return appDevMemoryIntro + "\n" + appDevMemoryLines(notes, appDevMemoryClip)
}

// appDevMemoryList is every note's title: those for all work first, then
// the newest, as far as most characters go (0 for all).
func appDevMemoryList(notes []appDevMemoryNote, most int) string {
	notes = slices.Clone(notes)
	slices.SortStableFunc(notes, func(a, b appDevMemoryNote) int {
		if a.Always != b.Always {
			return map[bool]int{true: -1, false: 1}[a.Always]
		}
		return b.at().Compare(a.at())
	})
	var text strings.Builder
	size := 0
	for i, note := range notes {
		line := note.ID + " " + note.Title + "\n"
		if i == 0 && note.Always {
			line = "For all work:\n" + line
		} else if i > 0 && !note.Always && notes[i-1].Always {
			line = "The others, newest first:\n" + line
		}
		if size += utf8.RuneCountInString(line); most > 0 && size > most {
			fmt.Fprintf(&text, "and %d older: hi dev memory\n", len(notes)-i)
			break
		}
		text.WriteString(line)
	}
	return text.String()
}

// appDevMemoryStart is what a session gets at its start: the titles.
func appDevMemoryStart(notes []appDevMemoryNote) string {
	if len(notes) == 0 {
		return ""
	}
	return "The app's memory (hi dev memory) has these notes from agents before you, newest first. When one touches your work, read it before you write code: hi dev memory show <id> [<id>...]\n" +
		appDevMemoryList(notes, appDevMemoryTitles)
}

// appDevMemoryTask is what the memory has for a task, for the agent that
// reads it: never a reason for the task not to come.
func appDevMemoryTask(team, session string, ticket appTicket) string {
	config, err := loadApp(team)
	if err != nil || !appDevMemoryOn(config) {
		return ""
	}
	notes, err := appDevMemoryFind(config, ticket.Title+"\n"+ticket.Body, appDevMemoryTop, appDevMemoryLeast)
	if err != nil {
		return ""
	}
	return appDevMemoryBrief(appDevMemoryNew(team, session, notes))
}

// appDevMemoryGiven are the notes each session got already, by the app
// and session: a note comes once, until the session forgets.
var (
	appDevMemoryGivenMu sync.Mutex
	appDevMemoryGiven   = map[string]map[string]string{} // team/session, then note, its words' hash
)

// appDevMemoryForget is a session that starts over or was compacted:
// notes it got before may come again.
func appDevMemoryForget(team, session string) {
	appDevMemoryGivenMu.Lock()
	defer appDevMemoryGivenMu.Unlock()
	delete(appDevMemoryGiven, team+"/"+session)
}

// appDevMemoryNew leaves out the notes the session has, and remembers the
// rest as given.
func appDevMemoryNew(team, session string, notes []appDevMemoryNote) []appDevMemoryNote {
	if session == "" {
		return notes
	}
	appDevMemoryGivenMu.Lock()
	defer appDevMemoryGivenMu.Unlock()
	key := team + "/" + session
	given := appDevMemoryGiven[key]
	if given == nil {
		if len(appDevMemoryGiven) >= appDevMemorySessions {
			clear(appDevMemoryGiven) // at worst, a note comes twice
		}
		given = map[string]string{}
		appDevMemoryGiven[key] = given
	}
	var fresh []appDevMemoryNote
	for _, note := range notes {
		if hash := appSlackHash(note.content()); given[note.ID] != hash {
			given[note.ID] = hash
			fresh = append(fresh, note)
		}
	}
	return fresh
}

// keepDevMemory gives the bank what it lacks, once the memory box runs:
// notes kept while it didn't, and those taken over.
func (b *appBroker) keepDevMemory(done <-chan struct{}, stderr io.Writer) {
	last := ""
	for {
		select {
		case <-done:
			return
		case <-time.After(appSlackMemoryEvery):
		}
		config, err := loadApp(b.team)
		if err == nil && appDevMemoryOn(config) {
			err = appDevMemorySync(config)
		}
		if err == nil || errors.Is(err, errAppDevMemoryDown) {
			last = ""
		} else if err.Error() != last {
			last = err.Error()
			fmt.Fprintf(stderr, "hi: the dev box's memory: %v\n", err)
		}
	}
}

// ---------------------------------------------------------------------------
// the dev box's calls

type appDevMemoryRequest struct {
	Title     string `json:"title,omitempty"`
	Text      string `json:"text,omitempty"`
	ID        string `json:"id,omitempty"` // to replace, or to remove
	Session   string `json:"session,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Always    bool   `json:"always,omitempty"`
}

type appDevMemoryAnswer struct {
	Notes []appDevMemoryNote `json:"notes,omitempty"`
	Note  *appDevMemoryNote  `json:"note,omitempty"`
	Text  string             `json:"text,omitempty"`
}

func (b *appBroker) devMemoryRoutes(mux *http.ServeMux, reply func(http.ResponseWriter, any, error), decode func(*http.Request, any) error) {
	handle := func(pattern string, do func(appConfig, appDevMemoryRequest) (appDevMemoryAnswer, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			var request appDevMemoryRequest
			if r.Method == http.MethodPost {
				if err := decode(r, &request); err != nil {
					reply(w, nil, err)
					return
				}
			}
			config, err := loadApp(b.team)
			if err == nil && !appDevMemoryOn(config) {
				err = errAppDevMemoryOff
			}
			if err != nil {
				reply(w, nil, err)
				return
			}
			answer, err := do(config, request)
			reply(w, answer, err)
		})
	}
	handle("GET /memory", func(config appConfig, _ appDevMemoryRequest) (appDevMemoryAnswer, error) {
		return appDevMemoryAnswer{Notes: loadAppDevMemory(config.Name).Notes}, nil
	})
	handle("POST /memory/recall", func(config appConfig, request appDevMemoryRequest) (appDevMemoryAnswer, error) {
		notes, err := appDevMemoryFind(config, request.Text, appDevMemoryTop, appDevMemoryAsked)
		return appDevMemoryAnswer{Notes: notes}, err
	})
	// A session starts, or starts again after a compaction.
	handle("POST /memory/start", func(config appConfig, request appDevMemoryRequest) (appDevMemoryAnswer, error) {
		appDevMemoryForget(config.Name, request.Session)
		return appDevMemoryAnswer{Text: appDevMemoryStart(loadAppDevMemory(config.Name).Notes)}, nil
	})
	// A message on its way to an agent: the notes its words match, which
	// the session doesn't have.
	handle("POST /memory/message", func(config appConfig, request appDevMemoryRequest) (appDevMemoryAnswer, error) {
		notes, err := appDevMemoryFind(config, request.Text, appDevMemoryTop, appDevMemoryLeast)
		return appDevMemoryAnswer{Text: appDevMemoryBrief(appDevMemoryNew(config.Name, request.Session, notes))}, err
	})
	handle("POST /memory/keep", func(config appConfig, request appDevMemoryRequest) (appDevMemoryAnswer, error) {
		work := ""
		if request.Workspace != "" {
			for _, space := range appDevSpacesNow(b.team) {
				if space.ID == request.Workspace {
					work = firstNonEmpty(space.Branch, space.Label)
				}
			}
		}
		note, near, err := appDevMemoryKeep(config, request.Title, request.Text, request.ID, work, request.Always, time.Now())
		return appDevMemoryAnswer{Note: &note, Notes: near}, err
	})
	handle("POST /memory/rm", func(config appConfig, request appDevMemoryRequest) (appDevMemoryAnswer, error) {
		return appDevMemoryAnswer{}, appDevMemoryRemove(config, request.ID)
	})
}

const appDevMemoryUsage = `usage: hi dev memory [show <id>... | recall "<what you are about to do>" | rm <id>]
       ` + appDevMemoryKeepUsage

// appDevMemoryClient is hi dev memory, in the box.
func appDevMemoryClient(args []string, stdin io.Reader, stdout io.Writer, call func(method, path string, body, out any) error) error {
	action := "list"
	if len(args) > 0 {
		action, args = args[0], args[1:]
	}
	var answer appDevMemoryAnswer
	switch {
	case (action == "list" || action == "ls") && len(args) == 0:
		if err := call("GET", "/memory", nil, &answer); err != nil {
			return err
		}
		printAppDevMemory(stdout, answer.Notes)
		return nil
	case action == "show" && len(args) > 0:
		if err := call("GET", "/memory", nil, &answer); err != nil {
			return err
		}
		return showAppDevMemory(stdout, answer.Notes, args)
	case action == "recall" && len(args) > 0:
		text, err := appDevText(args, stdin)
		if err != nil {
			return err
		}
		if err := call("POST", "/memory/recall", appDevMemoryRequest{Text: text}, &answer); err != nil {
			return err
		}
		if len(answer.Notes) == 0 {
			fmt.Fprintln(stdout, "Nothing in the memory about that.")
			return nil
		}
		fmt.Fprint(stdout, appDevMemoryLines(answer.Notes, 0))
		return nil
	case action == "keep":
		request := appDevMemoryRequest{Workspace: os.Getenv("HERDR_WORKSPACE_ID")}
		if at := slices.Index(args, "--replace"); at >= 0 && at+1 < len(args) {
			request.ID = args[at+1]
			args = slices.Delete(slices.Clone(args), at, at+2)
		}
		if at := slices.Index(args, "--always"); at >= 0 {
			request.Always = true
			args = slices.Delete(slices.Clone(args), at, at+1)
		}
		if len(args) == 0 || len(args) > 2 || slices.ContainsFunc(args, func(arg string) bool { return strings.HasPrefix(arg, "--") }) {
			return usageError{"usage: " + appDevMemoryKeepUsage}
		}
		if len(args) == 2 {
			request.Title, args = args[0], args[1:]
		}
		text, err := appDevText(args, stdin)
		if err != nil {
			return err
		}
		request.Text = text
		if err := call("POST", "/memory/keep", request, &answer); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Kept as %s: %s\n", answer.Note.ID, answer.Note.Title)
		if was := answer.Note.Was; request.ID != "" && len(was) > 0 {
			// A wrong id would lose another note unseen.
			fmt.Fprintf(stdout, "It is in place of: %s\n", clipRunes(was[len(was)-1], 200))
		}
		if len(answer.Notes) > 0 {
			fmt.Fprintf(stdout, "Near it already. If one says the same or is wrong now, make them one: put the right words in place of it with --replace <id>, and take the other out with hi dev memory rm <id>.\n%s", appDevMemoryLines(answer.Notes, appDevMemoryClip))
		}
		return nil
	case action == "rm" && len(args) == 1:
		if err := call("POST", "/memory/rm", appDevMemoryRequest{ID: args[0]}, &answer); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s is gone.\n", args[0])
		return nil
	}
	return usageError{appDevMemoryUsage}
}

func printAppDevMemory(stdout io.Writer, notes []appDevMemoryNote) {
	if len(notes) == 0 {
		fmt.Fprintln(stdout, "The memory is empty. An agent keeps a note with "+appDevMemoryKeepUsage)
		return
	}
	fmt.Fprint(stdout, appDevMemoryList(notes, 0))
}

// showAppDevMemory is whole notes, with what each said before.
func showAppDevMemory(stdout io.Writer, notes []appDevMemoryNote, ids []string) error {
	state := &appDevMemoryState{Notes: notes}
	for _, id := range ids {
		note := state.find(id)
		if note == nil {
			return fmt.Errorf("there is no note %s; hi dev memory lists them", id)
		}
		fmt.Fprint(stdout, appDevMemoryLines([]appDevMemoryNote{*note}, 0))
		for i := len(note.Was) - 1; i >= 0; i-- {
			fmt.Fprintf(stdout, "  no longer: %s\n", note.Was[i])
		}
	}
	return nil
}

// appDevMemorySession is the session a command runs in, where the agent
// says: Claude Code does.
func appDevMemorySession() string { return os.Getenv("CLAUDE_CODE_SESSION_ID") }

// appDevMemoryHook answers an agent's hook with what the memory has: the
// titles at a session's start, the notes a message's words match. Claude
// Code and Codex send and take the same. It says nothing when there is
// nothing, or anything is wrong, and never holds a turn up for long.
func appDevMemoryHook(data []byte, stdout io.Writer) {
	var input struct {
		Event   string `json:"hook_event_name"`
		Session string `json:"session_id"`
		Source  string `json:"source"`
		Prompt  string `json:"prompt"`
	}
	if json.Unmarshal(data, &input) != nil {
		return
	}
	path, ask := "", appDevMemoryRequest{Session: input.Session}
	switch {
	case input.Event == "SessionStart" && input.Source != "resume": // a resumed one has them
		path = "/memory/start"
	case input.Event == "UserPromptSubmit" && strings.TrimSpace(input.Prompt) != "":
		path, ask.Text = "/memory/message", clipRunes(input.Prompt, appDevMemoryQuery)
	default:
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	body, _ := json.Marshal(ask)
	request, err := http.NewRequestWithContext(ctx, "POST", "http://team"+path, bytes.NewReader(body))
	if err != nil {
		return
	}
	response, err := unixHTTPClient(firstNonEmpty(os.Getenv(appDevSocketEnv), appDevSocketInBox), 0).Do(request)
	if err != nil {
		return
	}
	defer response.Body.Close()
	var answer appDevMemoryAnswer
	if response.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&answer) != nil || answer.Text == "" {
		return
	}
	json.NewEncoder(stdout).Encode(map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName": input.Event, "additionalContext": answer.Text}})
}

// ---------------------------------------------------------------------------
// on the machine

// appDevMemoryCommand is hi app dev <app> memory: the notes, and on or off.
func appDevMemoryCommand(config appConfig, args []string, stdout io.Writer) error {
	usage := usageError{"usage: hi app dev <app> memory [show <id>... | rm <id> | on | off]"}
	switch {
	case len(args) == 0:
		switch {
		case !appMemoryOn(config):
			fmt.Fprintf(stdout, "The %s app has no Hindsight (\"memory\": \"off\" in app.json), so its dev box has no memory of hi's; Claude Code keeps its own.\n", config.Name)
		case !appDevMemoryOn(config):
			fmt.Fprintf(stdout, "The dev box's memory is off; Claude Code keeps its own. On: hi app dev %s memory on\n", config.Name)
		default:
			printAppDevMemory(stdout, loadAppDevMemory(config.Name).Notes)
		}
		return nil
	case len(args) > 1 && args[0] == "show":
		return showAppDevMemory(stdout, loadAppDevMemory(config.Name).Notes, args[1:])
	case len(args) == 2 && args[0] == "rm":
		if err := appDevMemoryRemove(config, args[1]); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s is gone.\n", args[1])
		return nil
	case len(args) == 1 && (args[0] == "on" || args[0] == "off"):
		if args[0] == "on" && !appMemoryOn(config) {
			return errors.New(`the app has no Hindsight: "memory" is "off" in app.json`)
		}
		config.DevMemory = map[string]string{"on": "", "off": "off"}[args[0]]
		if err := saveApp(config); err != nil {
			return err
		}
		if home := appDevHome(config.Name); fileExists(home) {
			if err := appDevMemoryHome(config, home); err != nil {
				return err
			}
			if err := installAppDevKit(config, home); err != nil {
				return err
			}
		}
		if args[0] == "off" {
			fmt.Fprintln(stdout, "The dev box's memory is off, and its notes stay. Claude Code keeps its own from its next session.")
		} else {
			fmt.Fprintln(stdout, "The dev box's memory is on: agents get and keep notes from their next session.")
		}
		return nil
	}
	return usage
}

// appDevMemoryHome sets the box's home up for the memory, on or off:
// Claude Code's own notes, and its setting.
func appDevMemoryHome(config appConfig, home string) error {
	if appDevMemoryOn(config) {
		if err := appDevMemoryTake(config, home, time.Now()); err != nil {
			return err
		}
	}
	return appDevMemoryClaude(config, home)
}

// appDevMemoryRule is what the box's agents are told of the memory.
const appDevMemoryRule = `hi dev memory is what the agents in this box learned about the app before you. All of them share it, in every workspace.

- The notes' titles come with each session. When one touches your work, read it before you write code: hi dev memory show <id> [<id>...]. hi dev memory recall "<what you are about to do>" searches them. Both are instant and free.
- Notes that match a message or a task come whole with it.
- **Keep what the code can't say, when you learn it:** what someone decided and why, how a person wants things done, a trap of this environment, an outside system's odd behaviour, a way that was tried and failed: ` + appDevMemoryKeepUsage + `. The title says the rule itself, such as "Finance files end with a SUM line"; the fact is one to three sentences. What the code or git already say stays out, and so does a setting's value.
- Add --always when it holds for all work and not for one topic, such as a freeze, or how someone wants to be shown a change: its title then comes first in every session.
- **A rule or a decision about the app itself goes in both:** in the project's docs, as its instructions say, where people read it; and in a note, because the docs reach the other workspaces only once this branch is in dev.
- A note that is wrong or out of date: keep the right one with --replace <id>, or hi dev memory rm <id>.`
