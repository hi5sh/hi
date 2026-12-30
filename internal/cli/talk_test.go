package cli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// talkFakeModel is OpenRouter's live session, as a test drives it: one
// line for each connection.
type talkFakeModel struct {
	*httptest.Server
	lines  chan *talkFakeLine
	mu     sync.Mutex
	refuse int
}

type talkFakeLine struct {
	t    *testing.T
	conn *websocket.Conn
	got  chan map[string]any
	mu   sync.Mutex
}

func newTalkFakeModel(t *testing.T) *talkFakeModel {
	t.Helper()
	m := &talkFakeModel{lines: make(chan *talkFakeLine, 8)}
	up := websocket.Upgrader{}
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		refuse := m.refuse
		m.mu.Unlock()
		if refuse != 0 {
			w.WriteHeader(refuse)
			fmt.Fprint(w, `{"error":{"message":"no"}}`)
			return
		}
		if r.URL.Path != "/api/alpha/realtime" || r.URL.Query().Get("model") != talkModelDefault || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			t.Errorf("the model was called at %s, %s", r.URL, r.Header.Get("Authorization"))
		}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		line := &talkFakeLine{t: t, conn: conn, got: make(chan map[string]any, 4096)}
		m.lines <- line
		for {
			var event map[string]any
			if conn.ReadJSON(&event) != nil {
				close(line.got)
				return
			}
			line.got <- event
		}
	}))
	saved := appOpenRouterUpstream
	appOpenRouterUpstream = m.URL
	t.Cleanup(func() {
		m.CloseClientConnections()
		m.Close()
		talksOpen.all.Wait()
		appOpenRouterUpstream = saved
	})
	return m
}

func (m *talkFakeModel) next(t *testing.T) *talkFakeLine {
	t.Helper()
	select {
	case line := <-m.lines:
		return line
	case <-time.After(5 * time.Second):
		t.Fatal("the model wasn't called")
		return nil
	}
}

func (l *talkFakeLine) say(event map[string]any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.conn.WriteJSON(event)
}

// wait gives the next event of a kind, and skips the others.
func (l *talkFakeLine) wait(kind string) map[string]any {
	l.t.Helper()
	late := time.After(5 * time.Second)
	for {
		select {
		case event, ok := <-l.got:
			if !ok {
				l.t.Fatalf("the line ended before %s", kind)
			}
			if event["type"] == kind {
				return event
			}
		case <-late:
			l.t.Fatalf("no %s came", kind)
		}
	}
}

func (l *talkFakeLine) ended() bool {
	late := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-l.got:
			if !ok {
				return true
			}
		case <-late:
			return false
		}
	}
}

// talkFakePage is a person's page.
type talkFakePage struct {
	t     *testing.T
	conn  *websocket.Conn
	said  chan talkToPage
	sound chan []byte
}

func newTalkFakePage(t *testing.T, address string, header http.Header) *talkFakePage {
	t.Helper()
	conn, response, err := websocket.DefaultDialer.Dial(strings.Replace(address, "http", "ws", 1), header)
	if err != nil {
		status := 0
		if response != nil {
			status = response.StatusCode
		}
		t.Fatalf("the page: %v (%d)", err, status)
	}
	p := &talkFakePage{t: t, conn: conn, said: make(chan talkToPage, 256), sound: make(chan []byte, 256)}
	t.Cleanup(func() { conn.Close() })
	go func() {
		defer close(p.said)
		for {
			kind, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if kind == websocket.BinaryMessage {
				p.sound <- data
				continue
			}
			var message talkToPage
			json.Unmarshal(data, &message)
			p.said <- message
		}
	}()
	return p
}

func (p *talkFakePage) wait(what string, is func(talkToPage) bool) talkToPage {
	p.t.Helper()
	late := time.After(5 * time.Second)
	for {
		select {
		case message, ok := <-p.said:
			if !ok {
				p.t.Fatalf("the talk ended before: %s", what)
			}
			if is(message) {
				return message
			}
		case <-late:
			p.t.Fatalf("the page never heard: %s", what)
		}
	}
}

func (p *talkFakePage) state(state string) talkToPage {
	p.t.Helper()
	return p.wait("state "+state, func(m talkToPage) bool { return m.T == "state" && m.State == state })
}

func (p *talkFakePage) speak(loud int16, pieces int) {
	sound := []byte{talkSound}
	for range talkMicRate / 25 {
		sound = append(sound, byte(loud), byte(loud>>8))
		loud = -loud
	}
	for range pieces {
		p.conn.WriteMessage(websocket.BinaryMessage, sound)
	}
}

// talkTestTell is a tool that the page does.
var talkTestTell = pageTool{Name: "tell", About: "Pass it on.", Args: chatObject([]string{"text"}, map[string]any{"text": chatText("The request")})}

func talkShort(t *testing.T) {
	t.Helper()
	quiet, working, lasts, to, check, counts, tick := talkQuiet, talkQuietWorking, talkLasts, talkLastsTo, talkCheck, talkCounts, talkTick
	talkTick, talkCheck = 10*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() {
		talksOpen.all.Wait()
		talkQuiet, talkQuietWorking, talkLasts, talkLastsTo, talkCheck, talkCounts, talkTick = quiet, working, lasts, to, check, counts, tick
	})
}

type talkTestWorld struct {
	model *talkFakeModel
	mu    sync.Mutex
	no    error
	uses  []talkUse
	log   []string
	page  *talkFakePage
	at    string
	open  func() *talkFakePage
}

func newTalkTestWorld(t *testing.T, tools ...pageTool) *talkTestWorld {
	t.Helper()
	talkShort(t)
	w := &talkTestWorld{model: newTalkFakeModel(t)}
	up := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		conn, err := up.Upgrade(rw, r, nil)
		if err != nil {
			return
		}
		talkServe(r.Context(), conn, talkConfig{Who: talkWhoAll}, talkPlace{
			name: "app:demo", person: "U0ANNA0001", label: "Anna", about: "Where you are: a test.", key: "sk-test", language: "sv-SE", zone: "Europe/Stockholm",
			tools: func(*talk) []pageTool { return tools },
			may:   func() error { w.mu.Lock(); defer w.mu.Unlock(); return w.no },
			note:  func(use talkUse) { w.mu.Lock(); defer w.mu.Unlock(); w.uses = append(w.uses, use) },
		}, func(format string, args ...any) {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.log = append(w.log, fmt.Sprintf(format, args...))
		})
	}))
	t.Cleanup(func() { server.CloseClientConnections(); server.Close() })
	w.at = strings.Replace(server.URL, "http", "ws", 1)
	w.open = func() *talkFakePage { return newTalkFakePage(t, server.URL, nil) }
	w.page = w.open()
	return w
}

func (w *talkTestWorld) spent() (usd float64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, use := range w.uses {
		usd += use.USD
	}
	return usd
}

func talkVoice(seconds float64) map[string]any {
	return map[string]any{"type": "response.output_audio.delta", "delta": base64.StdEncoding.EncodeToString(make([]byte, int(seconds*talkVoiceRate)*2))}
}

// A talk from its start: the model is told first what it is, then hears the
// person, asks for things, and what it costs is counted.
func TestTalk(t *testing.T) {
	w := newTalkTestWorld(t, talkTestTell, pageTool{Name: "news", About: "How it stands.", Args: chatObject([]string{}, map[string]any{}), Do: func(context.Context, json.RawMessage) (string, error) {
		return "", errors.New("nothing runs")
	}})
	w.page.state(talkCalling)
	w.page.speak(8000, 3) // before the model is there
	line := w.model.next(t)
	first := <-line.got
	session, _ := first["session"].(map[string]any)
	told, _ := session["instructions"].(string)
	if first["type"] != "session.update" || !strings.Contains(told, "Where you are: a test.") || !strings.Contains(told, `"sv-SE"`) || len(session["tools"].([]any)) != 2 {
		t.Fatalf("the first event: %v", first)
	}
	if on := w.page.state(talkOn); on.Model != "Gemini Live 1" || on.To != "Google" {
		t.Errorf("%+v", on)
	}
	line.wait("input_audio_buffer.append")
	w.page.conn.WriteMessage(websocket.BinaryMessage, []byte{talkPicture, 0xFF, 0xD8, 1, 2})
	if picture := line.wait("input_video_buffer.append"); picture["video"] != "/9gBAg==" {
		t.Errorf("the picture: %v", picture)
	}

	line.say(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "transcript": " Gör knappen grön "})
	if heard := w.page.wait("what it heard", func(m talkToPage) bool { return m.T == "heard" }); heard.Text != "Gör knappen grön" {
		t.Errorf("%+v", heard)
	}
	// tell is done by the page, and what came of it goes back.
	line.say(map[string]any{"type": "response.function_call_arguments.done", "name": "tell", "call_id": "c1", "arguments": `{"text":"Gör knappen grön"}`})
	call := w.page.wait("the call", func(m talkToPage) bool { return m.T == "call" })
	if call.Name != "tell" || !strings.Contains(string(call.Args), "grön") {
		t.Fatalf("%+v", call)
	}
	w.page.conn.WriteJSON(talkFromPage{T: "result", ID: call.ID, Text: "The coder has it."})
	item := line.wait("conversation.item.create")["item"].(map[string]any)
	if item["type"] != "function_call_output" || item["call_id"] != "c1" || item["output"] != `{"result":"The coder has it."}` {
		t.Errorf("%v", item)
	}
	// news is done here; and there are no other tools.
	for name, want := range map[string]string{"news": "nothing runs", "publish": "there is no publish here"} {
		line.say(map[string]any{"type": "response.function_call_arguments.done", "name": name, "call_id": "c2", "arguments": ``})
		item := line.wait("conversation.item.create")["item"].(map[string]any)
		if output := item["output"].(string); !strings.Contains(output, want) {
			t.Errorf("%s: %s", name, output)
		}
	}
	// The voice, which stops when the person speaks.
	line.say(map[string]any{"type": "response.output_audio_transcript.delta", "delta": "Jag har "})
	line.say(map[string]any{"type": "response.output_audio_transcript.delta", "delta": "sagt till."})
	w.page.wait("the voice's words", func(m talkToPage) bool { return m.T == "said" && m.Text == "Jag har sagt till." })
	line.say(talkVoice(2))
	if sound := <-w.page.sound; len(sound) != 2*talkVoiceRate*2 {
		t.Errorf("%d bytes of the voice", len(sound))
	}
	line.say(map[string]any{"type": "input_audio_buffer.speech_started"})
	w.page.wait("that the voice stops", func(m talkToPage) bool { return m.T == "hush" })
	line.say(map[string]any{"type": "openrouter.session.cost", "cost_dollars": 0.02})
	line.say(map[string]any{"type": "openrouter.session.cost", "cost_dollars": 0.05})
	w.page.wait("the cost", func(m talkToPage) bool { return m.T == "cost" && m.USD == 0.05 })

	w.page.conn.WriteJSON(talkFromPage{T: "pause"})
	w.page.state(talkPaused)
	if !line.ended() || w.spent() != 0.05 {
		t.Errorf("after the pause: %v", w.uses)
	}
	// It goes on where it was.
	w.page.conn.WriteJSON(talkFromPage{T: "go"})
	line = w.model.next(t)
	first = line.wait("session.update")
	if told := first["session"].(map[string]any)["instructions"].(string); !strings.Contains(told, "The person: Gör knappen grön") || !strings.Contains(told, "You passed on: Gör knappen grön") || !strings.Contains(told, "You: Jag har sagt till.") {
		t.Errorf("it forgot what was said: %s", told)
	}
	w.page.state(talkOn)
	w.page.conn.Close()
	if !line.ended() {
		t.Error("the model is still called after the page closed")
	}
	talksOpen.all.Wait()
	for _, text := range w.log {
		if strings.Contains(text, "grön") {
			t.Errorf("the log has a word of the talk: %s", text)
		}
	}
}

// News waits until nobody speaks, and wakes a talk that pauses, whose
// microphone stays off.
func TestTalkNews(t *testing.T) {
	w := newTalkTestWorld(t, talkTestTell)
	line := w.model.next(t)
	w.page.state(talkOn)
	line.say(map[string]any{"type": "response.created"})
	line.say(talkVoice(0.5))
	<-w.page.sound
	w.page.conn.WriteJSON(talkFromPage{T: "news", Text: "The coder is done."})
	time.Sleep(150 * time.Millisecond)
	line.say(map[string]any{"type": "response.done", "response": map[string]any{"status": "completed"}})
	began := time.Now()
	item := line.wait("conversation.item.create")["item"].(map[string]any)
	if text, _ := json.Marshal(item); !strings.Contains(string(text), "[hi] The coder is done.") || time.Since(began) < 200*time.Millisecond {
		t.Errorf("%s after %s", text, time.Since(began))
	}
	line.wait("response.create")

	w.page.conn.WriteJSON(talkFromPage{T: "pause"})
	w.page.state(talkPaused)
	w.page.conn.WriteJSON(talkFromPage{T: "news", Text: "The coder asks."})
	line = w.model.next(t)
	w.page.state(talkTelling)
	w.page.speak(8000, 2)
	line.wait("response.create")
	line.say(map[string]any{"type": "response.created"})
	line.say(talkVoice(0.1))
	line.say(map[string]any{"type": "response.done"})
	w.page.state(talkPaused)
	for event := range line.got {
		if event["type"] == "input_audio_buffer.append" {
			t.Error("the microphone was heard while it only told the news")
		}
	}

	// The person goes on just as news comes: it listens, and tells it too.
	w.page.conn.WriteJSON(talkFromPage{T: "news", Text: "The coder is done again."})
	w.page.conn.WriteJSON(talkFromPage{T: "go"})
	line = w.model.next(t)
	w.page.state(talkOn)
	line.wait("response.create")
}

// What the page asks, the voice tells. It presses a button there only when the
// person has spoken since the question came up: nothing else can make it.
func TestTalkAsks(t *testing.T) {
	late, hears, breath := talkLate, talkHearsYes, talkBreath
	t.Cleanup(func() { talkLate, talkHearsYes, talkBreath = late, hears, breath })
	talkLate, talkHearsYes, talkBreath = 2*time.Second, 300*time.Millisecond, 100*time.Millisecond
	answered := make(chan string, 4)
	w := newTalkTestWorld(t, talkPressTool(), pageTool{Name: "answer", About: "Answer the coder.", Args: chatObject([]string{}, map[string]any{}), Do: func(_ context.Context, args json.RawMessage) (string, error) {
		answered <- string(args)
		return "The coder has it.", nil
	}})
	line := w.model.next(t)
	w.page.state(talkOn)
	n := 0
	asks := func(tool, args string) { // the voice asks for it
		n++
		line.say(map[string]any{"type": "response.function_call_arguments.done", "name": tool, "call_id": fmt.Sprint("c", n), "arguments": args})
	}
	came := func() string {
		for {
			if item := line.wait("conversation.item.create")["item"].(map[string]any); item["type"] == "function_call_output" {
				return item["output"].(string)
			}
		}
	}
	says := func(text string) { // the person, with their words some time after
		time.Sleep(150 * time.Millisecond)
		w.page.speak(8000, 3)
		time.Sleep(50 * time.Millisecond)
		line.say(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "transcript": text})
		w.page.wait("what it heard", func(m talkToPage) bool { return m.T == "heard" && m.Text == text })
	}
	presses := func(want string) {
		t.Helper()
		call := w.page.wait("the press", func(m talkToPage) bool { return m.T == "call" })
		if call.Name != talkPress || string(call.Args) != want {
			t.Fatalf("%s %s", call.Name, call.Args)
		}
		w.page.conn.WriteJSON(talkFromPage{T: "result", ID: call.ID, Text: "Pressed."})
		if got := came(); !strings.Contains(got, "Pressed.") {
			t.Errorf("%s", got)
		}
	}
	asks(talkPress, `{"on":"Allow"}`)
	if got := came(); !strings.Contains(got, "asks nothing now") {
		t.Errorf("with no question: %s", got)
	}

	says("Make it green")
	w.page.conn.WriteJSON(talkFromPage{T: "asks", ID: "q1", Text: "«It asks to reach maps.example» In it: button «Allow»; button «No»."})
	item, _ := json.Marshal(line.wait("conversation.item.create"))
	if !strings.Contains(string(item), "maps.example") || !strings.Contains(string(item), "Press nothing before") {
		t.Errorf("what the voice was told: %s", item)
	}
	asks(talkPress, `{"on":"Allow"}`)
	if got := came(); !strings.Contains(got, "nothing was pressed: the person has said nothing since") {
		t.Errorf("before the person spoke: %s", got)
	}
	asks("answer", `{"option":1}`)
	if got := came(); !strings.Contains(got, "nothing was pressed") || len(answered) != 0 {
		t.Errorf("a coder's question, before the person spoke: %s", got)
	}
	// The words may come after the call that needs them.
	asks(talkPress, `{"on":"Allow"}`)
	says("Yes, allow it")
	presses(`{"on":"Allow","question":"q1","text":""}`)
	asks("answer", `{"option":1}`)
	if got := came(); !strings.Contains(got, "The coder has it.") {
		t.Errorf("%s", got)
	}

	// Words from before the question that come after it are no answer to it.
	time.Sleep(150 * time.Millisecond)
	w.page.speak(8000, 3)
	time.Sleep(50 * time.Millisecond)
	w.page.conn.WriteJSON(talkFromPage{T: "asks", ID: "q2", Text: "«Delete this chat?» In it: button «Keep it»; button «Delete».", On: true})
	time.Sleep(50 * time.Millisecond)
	line.say(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "transcript": "Delete the chat"})
	asks(talkPress, `{"on":"Delete"}`)
	if got := came(); !strings.Contains(got, "nothing was pressed") {
		t.Errorf("with words from before: %s", got)
	}
	says("Yes")
	asks(talkPress, `{"on":"Delete"}`)
	presses(`{"on":"Delete","question":"q2","text":""}`)
	w.page.conn.WriteJSON(talkFromPage{T: "asks"})
	time.Sleep(50 * time.Millisecond)
	asks(talkPress, `{"on":"Delete"}`)
	if got := came(); !strings.Contains(got, "asks nothing now") {
		t.Errorf("after it: %s", got)
	}

	// One that the person answers themselves at once isn't told any more, and a
	// new line to the model knows of the one that is open.
	w.page.conn.WriteJSON(talkFromPage{T: "pause"})
	w.page.state(talkPaused)
	w.page.conn.WriteJSON(talkFromPage{T: "asks", ID: "q3", Text: "«Undo?»", On: true})
	w.page.conn.WriteJSON(talkFromPage{T: "go"})
	line = w.model.next(t)
	first, _ := json.Marshal(<-line.got)
	if !strings.Contains(string(first), "isn't answered yet: «Undo?»") {
		t.Errorf("a new line: %s", first)
	}
	loop := &talk{}
	loop.hear("Something else.")
	loop.asked("q1", "«Allow?»", false)
	loop.asked("", "", false)
	if len(loop.news) != 1 || !strings.Contains(loop.news[0], "Something else.") {
		t.Errorf("%q", loop.news)
	}
}

// Silence pauses a talk, a line that breaks is opened again, a new talk
// ends the old one, and one who may not talk any more is out.
func TestTalkEnds(t *testing.T) {
	w := newTalkTestWorld(t)
	line := w.model.next(t)
	w.page.state(talkOn)
	line.conn.Close()
	line = w.model.next(t)
	w.page.state(talkOn)

	w.model.mu.Lock()
	w.model.refuse = http.StatusPaymentRequired
	w.model.mu.Unlock()
	line.conn.Close()
	if why := w.page.state(talkPaused).Why; !strings.Contains(why, "credit") {
		t.Errorf("why it stopped: %s", why)
	}
	w.model.mu.Lock()
	w.model.refuse = 0
	w.model.mu.Unlock()

	second := w.open()
	if why := w.page.state(talkEnded).Why; !strings.Contains(why, "another window") {
		t.Errorf("the first one: %s", why)
	}
	w.model.next(t)
	second.state(talkOn)
	w.mu.Lock()
	w.no = errTalkOff
	w.mu.Unlock()
	if why := second.state(talkEnded).Why; why != errTalkOff.Error() {
		t.Errorf("the one who may not: %s", why)
	}
}

// A connection that carries much is left for a new one when it is quiet.
func TestTalkRenews(t *testing.T) {
	saved := talkCalm
	talkCalm = 600 * time.Millisecond
	t.Cleanup(func() { talkCalm = saved })
	w := newTalkTestWorld(t)
	line := w.model.next(t)
	w.page.state(talkOn)
	line.say(map[string]any{"type": "response.done", "response": map[string]any{"status": "completed", "usage": map[string]any{"input_tokens": talkCarriesMost + 1}}})
	began := time.Now()
	if !line.ended() {
		t.Fatal("it went on with all it carries")
	}
	w.model.next(t).wait("session.update")
	w.page.state(talkOn)
	if since := time.Since(began); since < 400*time.Millisecond {
		t.Errorf("it didn't wait for a quiet moment: %s", since)
	}
}

func TestTalkPausesWhenQuiet(t *testing.T) {
	saved := talkQuiet
	talkQuiet = 300 * time.Millisecond
	t.Cleanup(func() { talkQuiet = saved })
	w := newTalkTestWorld(t)
	line := w.model.next(t)
	w.page.state(talkOn)
	// The coder works: it waits longer.
	w.page.conn.WriteJSON(talkFromPage{T: "working", On: true})
	time.Sleep(500 * time.Millisecond)
	w.page.conn.WriteJSON(talkFromPage{T: "working"})
	if why := w.page.state(talkPaused).Why; !strings.Contains(why, "quiet") || !line.ended() {
		t.Errorf("why: %s", why)
	}
}

// A page that doesn't answer any more is gone, and so is a person who left it
// open.
func TestTalkIsLeft(t *testing.T) {
	pings, gone := talkPings, talkGone
	t.Cleanup(func() { talksOpen.all.Wait(); talkPings, talkGone = pings, gone })
	talkPings, talkGone = 50*time.Millisecond, 600*time.Millisecond
	w := newTalkTestWorld(t)
	w.model.next(t)
	w.page.state(talkOn)
	w.page.conn.WriteJSON(talkFromPage{T: "pause"})
	w.page.state(talkPaused)
	if why := w.page.state(talkEnded).Why; !strings.Contains(why, "long time") {
		t.Errorf("a page that answers, and nobody who speaks: %s", why)
	}
	talksOpen.all.Wait()
	talkGone = gone
	silent, _, err := websocket.DefaultDialer.Dial(w.at, nil) // it reads nothing, so it answers nothing
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	line := w.model.next(t)
	if !line.ended() {
		t.Error("a page that is gone keeps its talk")
	}
}

func TestTalkSpeaking(t *testing.T) {
	piece := func(loud int16) []byte {
		var sound []byte
		for range 640 {
			sound = append(sound, byte(loud), byte(loud>>8))
			loud = -loud
		}
		return sound
	}
	s := &talk{floor: 0.003}
	if s.speaking(piece(0)) || !s.speaking(piece(3000)) || s.speaking(piece(20)) {
		t.Error("silence and speech are mixed up")
	}
	for range 1500 { // a machine that hums isn't somebody who speaks
		s.speaking(piece(900))
	}
	if s.speaking(piece(900)) || !s.speaking(piece(9000)) {
		t.Error("a loud room is taken for speech")
	}
}

func talkTestSettings(t *testing.T) {
	t.Helper()
	t.Setenv("HI_ORG_DIR", t.TempDir())
	t.Setenv("HI_ADMIN_DIR", t.TempDir())
}

func TestTalkSettings(t *testing.T) {
	talkTestSettings(t)
	do := func(change talkChange) string {
		t.Helper()
		text, err := talkDo(change, "Olga")
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	word := func(s string) *string { return &s }
	if talkMay(loadTalkConfig(), "U07OWNER1", "") {
		t.Error("Talk is on before an admin turned it on")
	}
	do(talkChange{Who: word("all")})
	if !talkMay(loadTalkConfig(), "U0ANNA0001", "") {
		t.Error("on for all, and Anna may not")
	}
	do(talkChange{Who: word("admins")})
	if talkMay(loadTalkConfig(), "U0ANNA0001", "anna@example.com") {
		t.Error("on for admins, and Anna may")
	}
	if text := do(talkChange{Most: word("5"), Model: word("google/gemini-3.8-live")}); !strings.Contains(text, "$5.00") || !strings.Contains(text, "3.8 Live") {
		t.Error(text)
	}
	for _, bad := range []talkChange{{}, {Who: word("everyone")}, {Model: word("openai/gpt-live-1.2")}, {Most: word("lots")}} {
		if text, err := talkDo(bad, "Olga"); err == nil {
			t.Errorf("%+v was taken: %s", bad, text)
		}
	}
	now := time.Now()
	for _, use := range []talkUse{{Place: "app:demo", USD: 3, Seconds: 100}, {Place: talkPlaceChat, USD: 9, Seconds: 30}} {
		use.At, use.Person, use.Name = now, "U0ANNA0001", "Anna"
		if err := talkNote(use); err != nil {
			t.Fatal(err)
		}
	}
	if err := talkOver(loadTalkConfig(), "U0ANNA0001", now); err != nil {
		t.Errorf("the chat's dollars count on the dev pages: %v", err)
	}
	do(talkChange{Most: word("3")})
	if err := talkOver(loadTalkConfig(), "U0ANNA0001", now); err == nil || talkOver(loadTalkConfig(), "U0BOB00001", now) != nil {
		t.Errorf("over: %v", err)
	}
	view := talkViewOf(now)
	if len(view.People) != 2 || view.People[0].Place != talkPlaceChat || view.People[1].Minutes != 2 || view.Who != "admins" {
		t.Errorf("%+v", view)
	}
	do(talkChange{Who: word("off"), Most: word("default"), Model: word("default")})
	if config := loadTalkConfig(); config.Who != "" || config.most() != talkMostDefault || config.model() != talkModelDefault {
		t.Errorf("%+v", config)
	}
}

// In the chat, Talk is for whom an admin says, asks the chat's own access,
// and counts in the person's month.
func TestTalkInTheChat(t *testing.T) {
	talkShort(t)
	talkTestSettings(t)
	w := newChatWorld(t)
	model := newTalkFakeModel(t)
	anna := w.login("U0ANNA0001")
	header := http.Header{"Cookie": {chatCookie + "=" + anna.token}, "Origin": {w.page.URL}}
	refused := func(what string, header http.Header, person string, want int) {
		t.Helper()
		_, response, err := websocket.DefaultDialer.Dial(strings.Replace(w.page.URL, "http", "ws", 1)+"/api/talk?person="+person, header)
		if err == nil || response == nil || response.StatusCode != want {
			t.Errorf("%s: %v %v", what, response, err)
		}
	}
	refused("while it is off", header, anna.person, http.StatusForbidden)
	all := talkWhoAll
	if _, err := talkDo(talkChange{Who: &all}, "Olga"); err != nil {
		t.Fatal(err)
	}
	refused("someone who isn't signed in", http.Header{"Origin": {w.page.URL}}, anna.person, http.StatusUnauthorized)
	refused("a page of someone else", header, "another", http.StatusUnauthorized)
	other := header.Clone()
	other.Set("Origin", "https://elsewhere.example")
	refused("another site's page", other, anna.person, http.StatusForbidden)

	page := newTalkFakePage(t, w.page.URL+"/api/talk?person="+anna.person, header)
	line := model.next(t)
	page.state(talkOn)
	line.say(map[string]any{"type": "openrouter.session.cost", "cost_dollars": 0.5})
	page.wait("the cost", func(m talkToPage) bool { return m.T == "cost" })
	// The limit of the chat stops a talk too.
	w.set(func(c *chatConfig) { stop := 0.4; c.Limits.Stop = &stop })
	page.conn.WriteJSON(talkFromPage{T: "pause"})
	page.state(talkPaused)
	if why := page.state(talkEnded).Why; !strings.Contains(why, "$0.50") {
		t.Errorf("why it ended: %s", why)
	}
	talksOpen.all.Wait()
	if uses := talkUses(time.Now()); len(uses) != 1 || uses[0].Place != talkPlaceChat || uses[0].USD != 0.5 || uses[0].Name == "" {
		t.Errorf("%+v", uses)
	}
}

// On the dev page it is for the app's builders, and hears how the coder
// stands.
func TestTalkOnTheDevPage(t *testing.T) {
	b, _ := appTestDevPage(t)
	talkShort(t)
	talkTestSettings(t)
	model := newTalkFakeModel(t)
	b.running = func(string) bool { return true }
	handler := b.devPageHandler()
	call := func(key, workspace string) (int, string) {
		return appTestDevPageCall(t, handler, key, "GET", "api/talk?workspace="+workspace, nil)
	}
	if code, body := call(appTestOwnerKey, "w2"); code != http.StatusConflict {
		t.Errorf("while it is off: %d %s", code, body)
	}
	all := talkWhoAll
	talkDo(talkChange{Who: &all}, "Olga")
	if code, _ := call(appTestAskerKey, "w2"); code == 200 {
		t.Error("someone who isn't a builder")
	}
	if code, _ := call(appTestOwnerKey, "../x"); code != http.StatusBadRequest {
		t.Errorf("no workspace: %d", code)
	}
	saved, each := devTalkKey, talkWatchEach
	t.Cleanup(func() { talksOpen.all.Wait(); devTalkKey, talkWatchEach = saved, each })
	devTalkKey = func(string) (string, error) { return "", nil }
	if code, body := call(appTestOwnerKey, "w2"); code != http.StatusBadRequest || !strings.Contains(body, "OpenRouter") {
		t.Errorf("no key: %d %s", code, body)
	}
	devTalkKey, talkWatchEach = func(string) (string, error) { return "sk-test", nil }, 20*time.Millisecond
	server := httptest.NewServer(handler)
	t.Cleanup(func() { server.CloseClientConnections(); server.Close() })
	page := newTalkFakePage(t, server.URL+appDevPagePrefix+"api/talk?workspace=w2", http.Header{netExposeUserHeader: {appTestOwnerKey}, "Origin": {server.URL}})
	line := model.next(t)
	first := line.wait("session.update")
	if told := first["session"].(map[string]any)["instructions"].(string); !strings.Contains(told, `the app "payments"`) {
		t.Errorf("%s", told)
	}
	page.state(talkOn)
	line.say(map[string]any{"type": "response.function_call_arguments.done", "name": "news", "call_id": "c1", "arguments": "{}"})
	if item := line.wait("conversation.item.create")["item"].(map[string]any); !strings.Contains(item["output"].(string), "result") {
		t.Errorf("%v", item)
	}
	// hi finds which one is meant, and the page goes there.
	line.say(map[string]any{"type": "response.function_call_arguments.done", "name": "open", "call_id": "c2", "arguments": `{"what":"work","name":"the chart"}`})
	call2 := page.wait("the call", func(m talkToPage) bool { return m.T == "call" })
	if call2.Name != "open" || !strings.Contains(string(call2.Args), `"id":"w2"`) {
		t.Errorf("%+v", call2)
	}
	page.conn.WriteJSON(talkFromPage{T: "at", Here: "w1"})
	page.conn.WriteJSON(talkFromPage{T: "result", ID: call2.ID, Text: "The page shows it."})
	if item := line.wait("conversation.item.create")["item"].(map[string]any); !strings.Contains(item["output"].(string), "The page shows it.") {
		t.Errorf("%v", item)
	}
	// The app in the preview it uses itself, through the page. What looks like
	// a key there stays here.
	key := "sk-or-" + "v1-" + strings.Repeat("0a1b2c3d", 8)
	line.say(map[string]any{"type": "response.function_call_arguments.done", "name": "use", "call_id": "c4", "arguments": `{"do":"click","on":"Save"}`})
	click := page.wait("the hand", func(m talkToPage) bool { return m.T == "call" && m.Name == "use" })
	if !strings.Contains(string(click.Args), `"on":"Save"`) {
		t.Errorf("%+v", click)
	}
	page.conn.WriteJSON(talkFromPage{T: "result", ID: click.ID, Text: "Clicked button «Save». New on the page: Saved with " + key})
	if item := line.wait("conversation.item.create")["item"].(map[string]any); !strings.Contains(item["output"].(string), "Saved with") || strings.Contains(item["output"].(string), key) {
		t.Errorf("%v", item)
	}
	// Stop also stops the steps that it still has to take there.
	line.say(map[string]any{"type": "response.function_call_arguments.done", "name": "stop", "call_id": "c5", "arguments": `{}`})
	page.wait("stop, for its hand", func(m talkToPage) bool { return m.T == "halt" })
	line.wait("conversation.item.create")
	// What hi does itself, the page then looks at.
	line.say(map[string]any{"type": "response.function_call_arguments.done", "name": "start", "call_id": "c3", "arguments": `{"what":"task","text":"A darker green"}`})
	page.wait("that something changed", func(m talkToPage) bool { return m.T == "changed" })
	if item := line.wait("conversation.item.create")["item"].(map[string]any); !strings.Contains(item["output"].(string), "«A darker green»") {
		t.Errorf("%v", item)
	}
	line.say(map[string]any{"type": "openrouter.session.cost", "cost_dollars": 0.25})
	page.wait("the cost", func(m talkToPage) bool { return m.T == "cost" })
	page.conn.Close()
	talksOpen.all.Wait()
	if uses := talkUses(time.Now()); len(uses) != 1 || uses[0].Place != "app:payments" || uses[0].Person != "U07OWNER1" || uses[0].USD != 0.25 {
		t.Errorf("%+v", uses)
	}
}

func TestTalkCoderText(t *testing.T) {
	ask := &appDevAsk{Question: "Which colour?", Options: []appDevAskOption{{Label: "Green"}, {Label: "Blue", Detail: "as the logo"}}}
	view := appDevChatView{Agent: appDevChatAgent{Running: true, Status: "blocked"}, Ask: ask, Entries: []appDevChatEntry{{T: "text", Text: "I looked at it."}, {T: "tool", Text: "ls"}}}
	text := talkCoderText(view)
	for _, want := range []string{"waits for an answer", "«Which colour?»", "1. «Green»", "2. «Blue as the logo»", "«I looked at it.»"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q isn't in %s", want, text)
		}
	}
	if text := talkCoderText(appDevChatView{}); !strings.Contains(text, "No agent runs") {
		t.Error(text)
	}
}

// The admin page's Talk card: only the server's owner and admins change it.
func TestTalkAdmin(t *testing.T) {
	a, ts := orgAdminTest(t)
	t.Setenv("HI_ORG_DIR", ts.dir)
	cookie := a.signIn(t, "olga")
	var answer struct {
		Text, Error string
		View        talkView
	}
	if code := a.post(t, cookie, "/api/talk", map[string]string{"who": "admins", "most": "12"}, &answer); code != http.StatusOK || answer.View.Who != "admins" || answer.View.Most != 12 {
		t.Fatalf("%d %+v", code, answer)
	}
	if config := loadTalkConfig(); config.By != "olga" || !talkMay(config, "U07OWNER1", "") || talkMay(config, "U0ANNA0001", "") {
		t.Errorf("%+v", config)
	}
	if code := a.post(t, cookie, "/api/talk", map[string]string{"who": "nobody"}, &answer); code != http.StatusBadRequest {
		t.Errorf("a wrong word: %d", code)
	}
	var view talkView
	if code := a.get(t, cookie, "/api/talk", &view); code != http.StatusOK || view.ModelName != "Gemini Live 1" || len(view.Models) != len(talkModels) {
		t.Errorf("%d %+v", code, view)
	}
	var out strings.Builder
	if err := serverTalkCommand([]string{"on", "--who", "all"}, &out); err != nil || !strings.Contains(out.String(), "everyone") {
		t.Errorf("%s %v", out.String(), err)
	}
	out.Reset()
	if err := serverTalkCommand(nil, &out); err != nil || !strings.Contains(out.String(), "$12.00 a month") {
		t.Errorf("%s %v", out.String(), err)
	}
}
