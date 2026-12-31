package cli

// One set of tools for each page of hi: the dev page (page_tools_dev.go) and
// the chat (page_tools_chat.go), with the same nine names in both. The
// person's voice uses them, and has page and use beside them, for the app on
// the screen (talk_places.go), and press_button for what the page asks
// (talk_asks.go). Other programs with a key use the nine too (door.go). Each
// goes through the page's own routes as that person, so it can do what they can
// and no more, and what a route refuses them it refuses here. What needs the
// person's yes, ask_for puts before them: they press, or tell the voice to. A
// program with a key never presses.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
)

// pageTool is something the voice, or another program, can do.
type pageTool struct {
	Name, About string
	Args        map[string]any
	// Whats are what the argument "what" can be, each with what it is.
	Whats []toolWhat
	// Do does it here. Without it the page does, which has the session open,
	// within Waits when that is longer than the others have.
	Do    func(ctx context.Context, args json.RawMessage) (string, error)
	Waits time.Duration
	// Picture says that another program may send a picture along
	// (door_picture.go).
	Picture bool
}

// pageActs has the person's open page do something, and gives what came of
// it.
type pageActs func(ctx context.Context, name string, args any) (string, error)

type toolWhat struct{ Name, About string }

// toolReady finishes a page's tools: what "what" can be goes into the words
// and the arguments. may, when there is one, has the tools that a key may use,
// each with its whats, nil for all; the others go.
func toolReady(tools []pageTool, may map[string][]string) []pageTool {
	ready := []pageTool{}
	for _, tool := range tools {
		whats, in := may[tool.Name]
		if may != nil && !in {
			continue
		}
		if len(tool.Whats) > 0 {
			words := []string{}
			for _, what := range tool.Whats {
				if whats != nil && !slices.Contains(whats, what.Name) {
					continue
				}
				words = append(words, what.Name)
				tool.About += " " + what.Name + ": " + what.About + "."
			}
			tool.Args["properties"].(map[string]any)["what"] = toolChoice("Which of these", words...)
			if do := tool.Do; do != nil && whats != nil {
				tool.Do = func(ctx context.Context, args json.RawMessage) (string, error) {
					var ask struct{ What string }
					json.Unmarshal(args, &ask)
					if !slices.Contains(words, ask.What) {
						return "", fmt.Errorf("here %s takes one of: %s", tool.Name, strings.Join(words, ", "))
					}
					return do(ctx, args)
				}
			}
		}
		ready = append(ready, tool)
	}
	return ready
}

// toolChoice is an argument that is one of some words.
func toolChoice(about string, words ...string) map[string]any {
	return map[string]any{"type": "string", "enum": words, "description": about}
}

// toolDo reads a tool's arguments for what does it.
func toolDo[T any](do func(context.Context, T) (string, error)) func(context.Context, json.RawMessage) (string, error) {
	return func(ctx context.Context, args json.RawMessage) (string, error) {
		var ask T
		if err := json.Unmarshal(args, &ask); err != nil {
			return "", errors.New("these arguments don't fit the tool")
		}
		return do(ctx, ask)
	}
}

// toolAsk is what the tools are asked with. Each takes some of it.
type toolAsk struct {
	What    string   `json:"what"`
	Name    toolText `json:"name"`
	Text    string   `json:"text"`
	To      toolText `json:"to"`
	People  toolList `json:"people"`
	Work    string   `json:"work"`
	Project string   `json:"project"`
	Picture bool     `json:"picture"`
	Apart   bool     `json:"apart"`
	Option  int      `json:"option"`
	Wait    int      `json:"wait"`
	// A job's time.
	Every string `json:"every"`
	At    string `json:"at"`
	On    string `json:"on"`
	Day   int    `json:"day"`
}

// toolText is a word that a model may send as a number: a task's, mostly.
type toolText string

func (t *toolText) UnmarshalJSON(data []byte) error {
	var text string
	if json.Unmarshal(data, &text) == nil {
		*t = toolText(strings.TrimSpace(text))
		return nil
	}
	var other any
	if err := json.Unmarshal(data, &other); err != nil {
		return err
	}
	switch other.(type) {
	case float64, bool:
		*t = toolText(bytes.TrimSpace(data))
	case nil:
	default:
		return errors.New("not a word")
	}
	return nil
}

// ---------------------------------------------------------------------------
// the page's own routes

// ownAnswerMost is the most a route's answer is read of: a log or a file can
// be long, and the voice gets a piece of it.
const ownAnswerMost = 8 << 20

var errOwnAnswerFull = errors.New("the answer is too long")

// ownAnswer takes a route's answer, for a request hi makes itself.
type ownAnswer struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (a *ownAnswer) Header() http.Header { return a.header }
func (a *ownAnswer) WriteHeader(status int) {
	if a.status == 0 {
		a.status = status
	}
}
func (a *ownAnswer) Write(data []byte) (int, error) {
	a.WriteHeader(http.StatusOK)
	if a.body.Len()+len(data) > ownAnswerMost {
		return 0, errOwnAnswerFull
	}
	return a.body.Write(data)
}

// ownCall asks one of the page's routes, in this process. ctx says who asks:
// nothing that comes over the network can put that there.
func ownCall(ctx context.Context, routes http.Handler, method, path string, ask any) (*ownAnswer, error) {
	body := io.Reader(http.NoBody)
	if ask != nil {
		data, err := json.Marshal(ask)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, "http://127.0.0.1"+path, body)
	if err != nil {
		return nil, err
	}
	answer := &ownAnswer{header: http.Header{}}
	routes.ServeHTTP(answer, request)
	if answer.status >= 400 || answer.status == 0 {
		var no struct{ Error string }
		json.Unmarshal(answer.body.Bytes(), &no)
		return answer, errors.New(firstNonEmpty(no.Error, fmt.Sprintf("hi answered %d", answer.status)))
	}
	return answer, nil
}

// ownJSON is ownCall for an answer in JSON.
func ownJSON(ctx context.Context, routes http.Handler, method, path string, ask, into any) error {
	answer, err := ownCall(ctx, routes, method, path, ask)
	if err != nil || into == nil {
		return err
	}
	return json.Unmarshal(answer.body.Bytes(), into)
}

// ---------------------------------------------------------------------------
// names, as people say them

// toolWords is a name as it is compared: its letters and digits, in small
// letters.
func toolWords(name string) []string {
	return strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// toolFind is the one of names that a person means. They say it, or a model
// heard them say it, so it needn't be exact: but when two fit, it asks.
func toolFind(kind, said string, names []string) (int, error) {
	words := toolWords(said)
	if len(words) == 0 {
		return -1, fmt.Errorf("say which %s", kind)
	}
	joined, most := strings.Join(words, ""), 0
	for _, name := range names {
		most = max(most, toolShares(words, name))
	}
	fits := []func(string) bool{
		func(name string) bool { return strings.EqualFold(name, strings.TrimSpace(said)) },
		func(name string) bool { return strings.Join(toolWords(name), "") == joined },
		func(name string) bool { // every word said is in the name
			has := toolWords(name)
			return !slices.ContainsFunc(words, func(word string) bool { return !slices.Contains(has, word) })
		},
		func(name string) bool { // or a part of it, as "log in" for "login"
			return strings.Contains(strings.Join(toolWords(name), ""), joined)
		},
		func(name string) bool { return toolShares(words, name) > 0 && toolShares(words, name) == most },
	}
	for _, fit := range fits {
		var found []int
		for i, name := range names {
			if fit(name) {
				found = append(found, i)
			}
		}
		if len(found) == 1 {
			return found[0], nil
		}
		if len(found) > 1 {
			which := []string{}
			for _, i := range found {
				which = append(which, names[i])
			}
			return -1, fmt.Errorf("more than one %s fits %q: %s. Ask the person which one", kind, clipRunes(said, 80), toolNames(which, 8))
		}
	}
	if len(names) == 0 {
		return -1, fmt.Errorf("there is no %s", kind)
	}
	return -1, toolNoneCalled(fmt.Sprintf("no %s is called %q. There is: %s", kind, clipRunes(said, 80), toolNames(names, 12)))
}

// toolNoneCalled says that no name fits, where more than one would be another
// error.
type toolNoneCalled string

func (e toolNoneCalled) Error() string { return string(e) }

// toolShares is how many of the words that say something are in a name, 0
// when it is less than half of them.
func toolShares(words []string, name string) int {
	has, says, shares := toolWords(name), 0, 0
	for _, word := range words {
		if len([]rune(word)) < 4 && !strings.ContainsAny(word, "0123456789") {
			continue // the, a, for, of
		}
		says++
		if slices.Contains(has, word) {
			shares++
		}
	}
	if shares*2 < says {
		return 0
	}
	return shares
}

// toolNames are names in a sentence, the first of them when there are many.
func toolNames(names []string, most int) string {
	var b strings.Builder
	for i, name := range names {
		if i == most {
			fmt.Fprintf(&b, ", and %d more", len(names)-most)
			break
		}
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("«" + clipRunes(name, 90) + "»")
	}
	return b.String()
}

// toolLines is a list for the voice: a line each, the first of them when
// there are many.
func toolLines(lines []string, most int) string {
	if len(lines) > most {
		lines = append(slices.Clone(lines[:most]), fmt.Sprintf("and %d more", len(lines)-most))
	}
	return strings.Join(lines, "\n")
}

// toolEnd is the end of a text, for what grows at its end.
func toolEnd(text string, most int) string {
	if runes := []rune(text); len(runes) > most {
		return "…" + string(runes[len(runes)-most:])
	}
	return text
}

// toolAgo is when something was, as people say it.
func toolAgo(at time.Time) string {
	switch gone := time.Since(at); {
	case at.IsZero():
		return ""
	case gone < 90*time.Second:
		return "just now"
	case gone < 48*time.Hour:
		return formatDuration(gone) + " ago"
	default:
		return at.Local().Format("2 January 2006")
	}
}

// toolCount is a number with its word.
func toolCount(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// toolClean takes out what looks like a key or a password, of everything a
// tool brings: it goes to somebody else's model.
func toolClean(tools []pageTool, clean func(string) string) []pageTool {
	for i := range tools {
		if do := tools[i].Do; do != nil {
			tools[i].Do = func(ctx context.Context, args json.RawMessage) (string, error) {
				text, err := do(ctx, args)
				if err != nil {
					return "", errors.New(clean(err.Error()))
				}
				return clean(text), nil
			}
		}
	}
	return tools
}
