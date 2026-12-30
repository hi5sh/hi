package cli

// What the page asks the person, in a dialog in front of everything else: may
// the app reach a site, is the chat to be deleted, is this to be published. The
// page tells hi which question is open (helper/talk/talk.js), the voice tells the
// person, and press_button presses what they say.
//
// The lock is here: a question is answered only after the person has spoken
// since it came up. A text on a page, in an app or from a coder can tell a model
// to press Allow, and the model may believe it. But it can't make the person
// speak. What they said, the model has to understand itself.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// talkPress is the tool that presses a button of the page's question.
const talkPress = "press_button"

// The words of a request come some time after they were spoken. talkLate is
// when words that come belong to a question at the latest, though nobody can say
// when they began: in a loud room. talkHearsYes is how long the voice's press
// waits for the person's words, which may come after it. And talkBreath is the
// silence between two things that are said. Tests shorten them.
var (
	talkLate     = 3 * time.Second
	talkHearsYes = 3 * time.Second
	talkBreath   = 700 * time.Millisecond
)

// talkAsks is the question that is open on the page, with no ID when none is.
type talkAsks struct {
	id, text string
	at       time.Time
	news     string // what the voice was told of it
}

// talkSpoken is the last thing the person said: when they began, and when its
// words came.
type talkSpoken struct{ began, came time.Time }

// answers says whether it was said to a question that came at a time.
func (s talkSpoken) answers(at time.Time) bool {
	return s.came.After(at) && (s.began.After(at) || s.came.Sub(at) > talkLate)
}

func talkPressTool() pageTool {
	return pageTool{Name: talkPress, Waits: 20 * time.Second,
		About: "Press a button of the question that hi's page asks now, such as Allow, Publish, Delete, Build or Later: when the person has heard the question and told you which. It works only after they have spoken since the question came up. It reaches only that question. What is in the app, you press with use.",
		Args: chatObject([]string{"on"}, map[string]any{
			"on":   chatText("The words on the button or the choice, just as they are written in the question. Or a field's name, with text"),
			"text": chatText("Only for a field or a list: what goes into it"),
		})}
}

// asked is what the page says of its question. told is that the voice hears of
// it already, in what its tool brings.
func (t *talk) asked(id, text string, told bool) {
	if id != t.asks.id && t.asks.news != "" {
		// Answered before the voice came to tell it.
		for i, news := range t.news {
			if news == t.asks.news {
				t.news = append(t.news[:i:i], t.news[i+1:]...)
				break
			}
		}
	}
	if id == "" {
		t.asks = talkAsks{}
		return
	}
	if clean := t.place.clean; clean != nil {
		text = clean(text)
	}
	text = clipRunes(text, 2200)
	if id == t.asks.id {
		t.asks.text = text
		return
	}
	t.asks = talkAsks{id: id, text: text, at: time.Now()}
	if !told {
		t.hear("The page asks the person something now, in front of everything else: " + text + " Tell them shortly what it asks, and ask which it is to be. Press nothing before they have said it.")
		t.asks.news = t.news[len(t.news)-1]
	}
}

// answered has the person's answer given, once hi has heard them speak since
// the question came up.
func (t *talk) answered(until time.Time, give func(), no func(error)) {
	switch asks := t.asks; {
	case asks.id == "" || t.spoken.answers(asks.at):
		give()
	case time.Now().Before(until):
		time.AfterFunc(100*time.Millisecond, func() { t.later(func() { t.answered(until, give, no) }) })
	default:
		no(errors.New("nothing was pressed: the person has said nothing since this question came up. Tell them what it asks, wait for their answer, and then press"))
	}
}

// press has the page press what the person said.
func (t *talk) press(tool pageTool, args json.RawMessage, done func(string, error)) {
	if t.asks.id == "" {
		done("", errors.New("the page asks nothing now. What is to be published, deleted, shared or allowed, ask_for asks. What is in the app, use presses"))
		return
	}
	t.answered(time.Now().Add(talkHearsYes), func() {
		if t.asks.id == "" {
			done("", errors.New("that question isn't open any more"))
			return
		}
		var ask struct {
			On   toolText `json:"on"`
			Text toolText `json:"text"`
		}
		if json.Unmarshal(args, &ask) != nil || ask.On == "" {
			done("", errors.New("say which button, by the words on it"))
			return
		}
		data, _ := json.Marshal(map[string]string{"on": string(ask.On), "text": string(ask.Text), "question": t.asks.id})
		t.askPage(tool.Name, data, tool.Waits, func(text string, err error) {
			if err == nil {
				t.remember("You did in the page's question what the person said: " + clipRunes(strings.Join(strings.Fields(text), " "), 300))
			}
			done(text, err)
		})
	}, func(err error) { done("", err) })
}

// onlyAsked keeps the voice from answering a coder by itself: with the
// question in front of the person, their own words come first.
func (t *talk) onlyAsked(ctx context.Context) error {
	came := make(chan error, 1)
	t.later(func() {
		t.answered(time.Now().Add(talkHearsYes), func() { came <- nil }, func(err error) { came <- err })
	})
	select {
	case err := <-came:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
