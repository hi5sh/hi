package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// Codex's request_user_input_async: a question it asks and goes on
// working, with what it will do meanwhile in the question. The screen
// shows it only as "? 1 question", "shift+← to answer" under its work,
// the question itself scrolled away; its session has the words, with an
// answer that says only that it was asked. So the screen says one waits,
// the session says what it is, and the answer is shift+← and the option's
// number: Other, the last, then takes the person's words and Enter.

// appDevCodexAsyncMark is the line under Codex's work that says questions
// wait: "? 1 question", above "shift+← to answer".
var appDevCodexAsyncMark = regexp.MustCompile(`^\s*\? (\d+) questions?\s*$`)

// appDevCodexAsyncCount is how many of Codex's questions wait, from its
// screen: 0 when none.
func appDevCodexAsyncCount(screen string) int {
	lines := strings.Split(screen, "\n")
	for i, line := range lines {
		m := appDevCodexAsyncMark.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		for _, next := range lines[i+1 : min(len(lines), i+3)] {
			if strings.Contains(next, "to answer") {
				n, _ := strconv.Atoi(m[1])
				return n
			}
		}
	}
	return 0
}

// appDevCodexQuestion is one of request_user_input_async's questions.
type appDevCodexQuestion struct {
	Title   string   `json:"title"`
	Options []string `json:"options"`
}

// appDevCodexAsyncQuestions are the questions Codex asked with
// request_user_input_async, oldest first, from the end of its session.
func appDevCodexAsyncQuestions(home, host string) []appDevCodexQuestion {
	file, err := boxedOpenFile(home, host)
	if err != nil {
		return nil
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil
	}
	const tail = 4 << 20
	at := max(0, info.Size()-tail)
	data := make([]byte, info.Size()-at)
	if _, err := file.ReadAt(data, at); err != nil && !errors.Is(err, io.EOF) {
		return nil
	}
	var questions []appDevCodexQuestion
	for _, line := range bytes.Split(data, []byte("\n")) {
		if !bytes.Contains(line, []byte("request_user_input_async")) {
			continue
		}
		var record struct {
			Type    string `json:"type"`
			Payload struct {
				Type      string `json:"type"`
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			} `json:"payload"`
		}
		if json.Unmarshal(line, &record) != nil || record.Type != "response_item" || record.Payload.Type != "function_call" || record.Payload.Name != "request_user_input_async" {
			continue
		}
		var call struct {
			Questions []appDevCodexQuestion `json:"questions"`
		}
		if json.Unmarshal([]byte(record.Payload.Arguments), &call) == nil {
			for _, q := range call.Questions {
				if strings.TrimSpace(q.Title) != "" && len(q.Options) > 0 {
					questions = append(questions, q)
				}
			}
		}
	}
	return questions
}

// appDevCodexAsyncAsk is the first of the questions waiting, as the chat
// asks it: its options by number, and Other in the person's words.
func appDevCodexAsyncAsk(screen string, questions []appDevCodexQuestion) *appDevAsk {
	waiting := appDevCodexAsyncCount(screen)
	if waiting == 0 || len(questions) < waiting {
		return nil
	}
	q := questions[len(questions)-waiting]
	ask := &appDevAsk{Text: []string{strings.TrimSpace(q.Title)}, Async: true}
	for i, option := range q.Options {
		ask.Options = append(ask.Options, appDevAskOption{Key: strconv.Itoa(i + 1), Label: strings.TrimSpace(option)})
	}
	ask.Options = append(ask.Options, appDevAskOption{Key: strconv.Itoa(len(q.Options) + 1), Label: "Other", Typed: true})
	if waiting > 1 {
		ask.Progress = fmt.Sprintf("1 of %d questions", waiting)
	}
	return ask
}

// devCodexAsyncAsk is Codex's question that waits in a workspace whose
// session is session (a path in the box), or nil.
func (b *appBroker) devCodexAsyncAsk(screen, session string) *appDevAsk {
	if session == "" || appDevCodexAsyncCount(screen) == 0 {
		return nil
	}
	host, ok := appDevHostPath(b.team, session)
	if !ok {
		return nil
	}
	return appDevCodexAsyncAsk(screen, appDevCodexAsyncQuestions(appDevHome(b.team), host))
}
