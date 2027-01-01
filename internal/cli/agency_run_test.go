package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// agencyFakeBox is a role's run in a test: it has the key and the gate, as a
// real one, and calls hi through them.
type agencyFakeBox struct {
	t    *testing.T
	name string
	task string
	role boxRole
	key  string
	sock string
}

func (b *agencyFakeBox) send(method, path, body string) (int, string) {
	request, _ := http.NewRequest(method, "http://gate"+path, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+b.key)
	request.Header.Set("Content-Type", "application/json")
	response, err := unixHTTPCallClient(b.sock, 20*time.Second).Do(request)
	if err != nil {
		return 0, err.Error()
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(data)
}

// tool calls one of hi's tools; the error is what a role sees.
func (b *agencyFakeBox) tool(name string, args map[string]any) (string, error) {
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	status, text := b.send("POST", boxGateTools, string(body))
	var answer struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool `json:"isError"`
		}
		Error *struct{ Message string }
	}
	if err := json.Unmarshal([]byte(text), &answer); err != nil || status != http.StatusOK {
		return "", fmt.Errorf("%d %s", status, text)
	}
	if answer.Error != nil {
		return "", errors.New(answer.Error.Message)
	}
	said := ""
	for _, part := range answer.Result.Content {
		said += part.Text
	}
	if answer.Result.IsError {
		return "", errors.New(said)
	}
	return said, nil
}

func (b *agencyFakeBox) think() (int, string) {
	return b.send("POST", "/api/v1/chat/completions", `{"model":"someone/elses-model","messages":[{"role":"user","content":"hello"}]}`)
}

// agencyWorld is a service with boxes that a test plays.
type agencyWorld struct {
	t     *testing.T
	hub   *agencyHub
	mu    sync.Mutex
	runs  map[string]bool
	boxes []string
	play  func(b *agencyFakeBox)
	done  []agencyAct // what went outside
	asked []string    // the models that were asked
	keys  []string
	boxed sync.WaitGroup
}

func newAgencyWorld(t *testing.T, c agencyConfig) *agencyWorld {
	w := &agencyWorld{t: t, runs: map[string]bool{}}
	agencyMemoryOff = true
	supplier := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			fmt.Fprint(rw, `{"data":[{"id":"anthropic/claude-haiku-5.5","context_length":200000,"pricing":{"prompt":"0.000001","completion":"0.000005"},"supported_parameters":["tools"],"architecture":{"input_modalities":["text"],"output_modalities":["text"]}}]}`)
			return
		}
		var ask struct{ Model string }
		json.NewDecoder(r.Body).Decode(&ask)
		w.mu.Lock()
		w.asked = append(w.asked, ask.Model)
		w.keys = append(w.keys, r.Header.Get("Authorization"))
		w.mu.Unlock()
		rw.Header().Set("Content-Type", "application/json")
		fmt.Fprint(rw, `{"choices":[{"message":{"role":"assistant","content":"hi"}}],"usage":{"prompt_tokens":100,"completion_tokens":10,"cost":0.25}}`)
	}))
	urlBefore, keyBefore := chatOpenRouterURL, chatOpenRouterKey
	chatOpenRouterURL, chatOpenRouterKey = func() string { return supplier.URL + "/api/v1" }, func(chatConfig) (string, error) { return "sk-real-key", nil }
	hiBefore, runsBefore, performBefore, lookBefore := chatHi, chatCoderRuns, agencyPerform, agencyLook
	t.Cleanup(func() {
		w.hub.jobs.Wait()
		w.boxed.Wait()
		chatOpenRouterURL, chatOpenRouterKey = urlBefore, keyBefore
		chatHi, chatCoderRuns, agencyPerform, agencyLook = hiBefore, runsBefore, performBefore, lookBefore
		agencyMemoryOff = false
		supplier.Close()
	})
	chatHi = w.hi
	chatCoderRuns = func(box string) bool { w.mu.Lock(); defer w.mu.Unlock(); return w.runs[box] }
	agencyPerform = func(_ context.Context, _ agencyConfig, act agencyAct) (string, error) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.done = append(w.done, act)
		return "posted", nil
	}
	if err := os.MkdirAll(agencyDir(c.Name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeJSONFile(agencyConfigPath(c.Name), c, 0o600); err != nil {
		t.Fatal(err)
	}
	changeAgencySettings(func(s *agencySettings) error { s.On = true; return nil })
	w.again()
	return w
}

// again is the service started again: only what is on the disk is left.
func (w *agencyWorld) again() {
	if w.hub != nil {
		w.hub.jobs.Wait()
		for _, o := range w.hub.all {
			for _, gate := range o.gates {
				if gate.server != nil {
					gate.server.Close()
				}
			}
		}
	}
	w.hub = newAgencyHub(io.Discard)
}

func (w *agencyWorld) hi(_ context.Context, _ string, args ...string) ([]byte, error) {
	flag := func(name string) string {
		if i := slices.Index(args, name); i >= 0 {
			return args[i+1]
		}
		return ""
	}
	switch {
	case args[0] == "agent":
		b := &agencyFakeBox{t: w.t, name: flag("--name")}
		task, _ := os.ReadFile(flag("--task-file"))
		b.task = string(task)
		readJSONFile(flag("--role"), &b.role)
		var payer boxPayer
		readJSONFile(flag("--payer"), &payer)
		env, _ := os.ReadFile(filepath.Join(payer.Gate, "openrouter.env"))
		b.key = strings.TrimSpace(strings.TrimPrefix(string(env), "OPENROUTER_API_KEY="))
		b.sock = filepath.Join(payer.Gate, "gate.sock")
		w.mu.Lock()
		w.runs[b.name], w.boxes = true, append(w.boxes, b.name)
		play := w.play
		w.mu.Unlock()
		w.boxed.Go(func() {
			if play != nil {
				play(b)
			}
			w.mu.Lock()
			delete(w.runs, b.name)
			w.mu.Unlock()
		})
	case args[0] == "box" && (args[1] == "stop" || args[1] == "rm"):
		w.mu.Lock()
		delete(w.runs, args[len(args)-1])
		w.mu.Unlock()
	}
	return []byte("{}"), nil
}

func (w *agencyWorld) one() *agencyOne {
	o, err := w.hub.get("demo-office")
	if err != nil {
		w.t.Fatal(err)
	}
	return o
}

// until runs the service's rounds until something is so.
func (w *agencyWorld) until(what string, so func() bool) {
	w.t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if so() {
			return
		}
		w.hub.tend(context.Background(), w.one())
	}
	for n, item := range w.one().items {
		data, _ := json.MarshalIndent(item, "", " ")
		w.t.Logf("item %d: %s", n, data)
	}
	w.t.Fatalf("it never came: %s", what)
}

func (w *agencyWorld) give(role, title string) int {
	w.t.Helper()
	item := agencyItem{Title: title, From: "Anna"}
	item.give(role)
	item, err := w.one().add(item)
	if err != nil {
		w.t.Fatal(err)
	}
	return item.N
}

func (w *agencyWorld) item(n int) agencyItem { item, _ := w.one().get(n); return item }

var agencyAnna = agencyPerson{Email: "anna@example.com", Name: "Anna"}

func TestAgencyRunsAnItemToItsEnd(t *testing.T) {
	w := newAgencyWorld(t, testAgency(t))
	w.play = func(b *agencyFakeBox) {
		if strings.Contains(b.task, "You are clerk") {
			b.tool("finish", map[string]any{"how": "done", "text": "Booked."})
			return
		}
		if status, text := b.think(); status != 200 {
			t.Errorf("the model: %d %s", status, text)
		}
		if b.key == "" || strings.Contains(b.task, "sk-real") || !strings.Contains(b.task, "Find the hotel") {
			t.Errorf("what the role was told: %s", b.task)
		}
		if out, err := b.tool("finish", map[string]any{"how": "hand_over", "to": "boss", "text": "x"}); err == nil {
			t.Errorf("handed over to nobody: %s", out)
		}
		if _, err := b.tool("finish", map[string]any{"how": "hand_over", "to": "clerk", "text": "It is Hotel One."}); err != nil {
			t.Error(err)
		}
		if _, err := b.tool("finish", map[string]any{"how": "done", "text": "again"}); err == nil {
			t.Error("finished twice")
		}
	}
	n := w.give("scout", "Find the hotel")
	w.until("done", func() bool { return w.item(n).Closed != "" && w.item(n).Next == nil })
	item := w.item(n)
	if item.Closed != agencyItemDone || item.Result != "Booked." || len(item.Runs) != 2 || item.USD < 0.24 || !item.Marked {
		t.Errorf("the item: %+v", item)
	}
	if !slices.Equal(w.asked, []string{"anthropic/claude-haiku-5.5"}) || w.keys[0] != "Bearer sk-real-key" {
		t.Errorf("asked %v with %v", w.asked, w.keys)
	}
	if month := w.one().thisMonth(time.Now()); month < 0.24 {
		t.Errorf("the month: %v", month)
	}
}

// What strangers wrote goes on only as choices and numbers.
func TestAgencyFormTakesTheMarkOff(t *testing.T) {
	w := newAgencyWorld(t, testAgency(t))
	w.play = func(b *agencyFakeBox) {
		if strings.Contains(b.task, "You are clerk") {
			if strings.Contains(b.task, "evil") || !strings.Contains(b.task, "4711") {
				t.Errorf("the clerk read: %s", b.task)
			}
			b.tool("finish", map[string]any{"how": "done", "text": "ok"})
			return
		}
		if _, err := b.tool("finish", map[string]any{"how": "hand_over", "to": "clerk", "form": "refund", "values": map[string]any{"order": 4711, "why": "evil words"}}); err == nil {
			t.Error("a choice that isn't one went through")
		}
		if _, err := b.tool("finish", map[string]any{"how": "hand_over", "to": "clerk", "form": "refund", "text": "evil", "values": map[string]any{"order": 4711, "why": "late"}}); err != nil {
			t.Error(err)
		}
	}
	w.give("scout", "An evil email")
	w.until("the clerk's item is done", func() bool { return w.item(2).Closed != "" })
	if w.item(2).Marked || w.item(2).Parent != 1 {
		t.Errorf("the clerk's: %+v", w.item(2))
	}
}

func TestAgencyAsksThenDoesOnce(t *testing.T) {
	c := testAgency(t)
	c.Channel = "C0123ABCD"
	w := newAgencyWorld(t, c)
	w.play = func(b *agencyFakeBox) {
		for range 2 { // the second one is a lost answer's
			if out, err := b.tool("slack_post", map[string]any{"text": "Good morning", "why": "news"}); err != nil {
				t.Errorf("%v %s", err, out)
			}
		}
		b.tool("finish", map[string]any{"how": "done", "text": "Posted when you say so."})
	}
	n := w.give("scout", "Say good morning")
	w.until("it waits", func() bool { return w.item(n).Run == nil && w.item(n).waits() })
	if len(w.done) != 0 || len(w.item(n).Needs) != 1 {
		t.Fatalf("done %v, needs %+v", w.done, w.item(n).Needs)
	}
	// Also after the service was started again in between.
	w.again()
	need := w.item(n).Needs[0]
	o := w.one()
	if err := o.answer(agencyPerson{Email: "bo@example.com"}, n, agencyAnswer{Need: need.ID, Say: "yes"}); err == nil {
		t.Error("a stranger said yes")
	}
	if err := o.answer(agencyPerson{Email: "root@example.com", Admin: true}, n, agencyAnswer{Need: need.ID, Say: "yes"}); err == nil {
		t.Error("an admin said yes for the owner who is asked")
	}
	var wait sync.WaitGroup
	good := 0
	var mu sync.Mutex
	for range 8 {
		wait.Go(func() {
			if o.answer(agencyAnna, n, agencyAnswer{Need: need.ID, Say: "yes"}) == nil {
				mu.Lock()
				good++
				mu.Unlock()
			}
		})
	}
	wait.Wait()
	if good != 1 || len(w.done) != 1 || w.done[0].Text != "Good morning" || w.item(n).Closed != agencyItemDone {
		t.Errorf("%d yeses, done %v, item %+v", good, w.done, w.item(n))
	}
}

// A service that stops anywhere loses nothing and does nothing twice.
func TestAgencyGoesOnAfterAStop(t *testing.T) {
	w := newAgencyWorld(t, testAgency(t))
	gone := make(chan bool)
	w.play = func(b *agencyFakeBox) {
		if strings.Contains(b.task, "You are clerk") {
			b.tool("finish", map[string]any{"how": "done", "text": "Booked."})
			return
		}
		<-gone
		for try := 0; ; try++ { // its gate is gone for a moment
			_, err := b.tool("finish", map[string]any{"how": "hand_over", "to": "clerk", "form": "refund", "values": map[string]any{"order": 1, "why": "late"}})
			if err == nil {
				return
			}
			if try > 200 {
				t.Errorf("never again: %v", err)
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	n := w.give("scout", "Look")
	w.until("it runs", func() bool { w.mu.Lock(); defer w.mu.Unlock(); return len(w.runs) == 1 })
	w.again()
	w.one()
	close(gone)
	w.until("the clerk is done", func() bool { return w.item(2).Closed != "" })
	if len(w.boxes) != 2 {
		t.Errorf("boxes: %v", w.boxes)
	}

	// Stopped after the first was written and before the second was: it is made
	// at the next start, and not again at the one after.
	o := w.one()
	o.change(n, func(item *agencyItem) error {
		child := agencyItem{Title: "lost", From: "scout", Born: "r-x-0"}
		child.give("clerk")
		item.Next = []agencyItem{child}
		return nil
	})
	w.again()
	w.one()
	o = w.one()
	o.change(n, func(item *agencyItem) error {
		child := agencyItem{Title: "lost", From: "scout", Born: "r-x-0"}
		child.give("clerk")
		item.Next = []agencyItem{child}
		return nil
	})
	w.again()
	if o = w.one(); len(o.items) != 3 || o.items[1].Next != nil {
		t.Errorf("items: %d", len(o.items))
	}

	// Stopped while it posted: a person is asked, and it isn't done again.
	act, _, err := o.acts.decide(o.now(), agencyAct{Item: 3, Role: "clerk", Action: agencySlackPost, Text: "Hello", At: time.Now()}, 0, time.Now())
	if err != nil || act.State != agencyActBegun {
		t.Fatalf("%+v %v", act, err)
	}
	w.again()
	o = w.one()
	got, _ := o.acts.get(act.ID)
	if got.State != agencyActUnsure || !o.items[3].waits() || len(w.done) != 0 {
		t.Errorf("act %+v, item %+v", got, o.items[3])
	}
	// Done, and stopped before its item heard of it.
	o.change(3, func(item *agencyItem) error {
		item.Needs[0].Open = false
		item.toPerson(agencyNeed{Kind: agencyNeedAct, Act: act.ID, Text: "Hello"}, time.Now())
		return nil
	})
	o.acts.move(act.ID, agencyActUnsure, agencyActDone, func(a *agencyAct) { a.By = "Anna" })
	w.again()
	if w.item(3).waits() {
		t.Errorf("it waits for good: %+v", w.item(3))
	}
}

// A start that was cut off since hi was replaced isn't the role's failure,
// however often it happens.
func TestAgencyStartCutOffByHi(t *testing.T) {
	w := newAgencyWorld(t, testAgency(t))
	w.play = func(b *agencyFakeBox) { b.tool("finish", map[string]any{"how": "done", "text": "Looked."}) }
	o := w.one()
	n := w.give("scout", "Look")
	w.until("it is done", func() bool { return w.item(n).Closed != "" })
	for _, id := range []string{"r-cut1", "r-cut2"} {
		if _, err := o.change(n, func(item *agencyItem) error {
			item.Closed = ""
			item.give("scout")
			item.Run = &agencyRun{ID: id, Role: "scout", Box: "never-there", Began: o.hub.began.Add(-time.Minute)}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		w.until("it is done again", func() bool { return w.item(n).Closed != "" })
	}
	item := w.item(n)
	cut := 0
	for _, run := range item.Runs {
		if run.Down {
			cut++
		}
	}
	if len(item.Runs) != 5 || cut != 2 || item.failed() != 0 || len(item.Needs) != 0 {
		t.Errorf("%+v", item)
	}
}

func TestAgencyStopsAtItsLimits(t *testing.T) {
	c := testAgency(t)
	c.Limits = agencyLimits{RunUSD: 1, ItemUSD: 1}
	w := newAgencyWorld(t, c)
	w.play = func(b *agencyFakeBox) {
		for range 20 {
			b.think()
		}
	}
	n := w.give("scout", "Think for ever")
	w.until("hi stops it", func() bool { return w.item(n).Run == nil && w.item(n).waits() })
	if w.item(n).USD > 1.3 || w.item(n).Needs[0].Kind != agencyNeedStuck {
		t.Errorf("%v dollars, %+v", w.item(n).USD, w.item(n).Needs)
	}

	// Paused: what runs is stopped, nothing starts, and it goes on later.
	w.play = func(b *agencyFakeBox) { time.Sleep(200 * time.Millisecond) }
	n = w.give("clerk", "Wait")
	w.until("it runs", func() bool { return w.item(n).Run != nil })
	o := w.one()
	if err := o.press(agencyAnna, o.now(), agencyDoing{Do: "pause"}); err != nil {
		t.Fatal(err)
	}
	w.until("it stopped", func() bool { return w.item(n).Run == nil })
	boxes := len(w.boxes)
	for range 20 {
		w.hub.tend(context.Background(), o)
	}
	if len(w.boxes) != boxes || w.item(n).Holder.Kind != agencyHeldByRole {
		t.Errorf("paused, and it runs: %v %+v", w.boxes, w.item(n).Holder)
	}
	w.play = func(b *agencyFakeBox) { b.tool("finish", map[string]any{"how": "done", "text": "ok"}) }
	o.press(agencyAnna, o.now(), agencyDoing{Do: "resume"})
	w.until("done", func() bool { return w.item(n).Closed == agencyItemDone })
}

// A run that says nothing is asked once how it ended, and then a person is.
func TestAgencyRunWithoutAnEnd(t *testing.T) {
	w := newAgencyWorld(t, testAgency(t))
	asked := 0
	w.play = func(b *agencyFakeBox) {
		b.think()
		if strings.Contains(b.task, "you didn't call finish") {
			w.mu.Lock()
			asked++
			w.mu.Unlock()
		}
	}
	n := w.give("scout", "Forget")
	w.until("a person is asked", func() bool { return w.item(n).waits() })
	if asked != 1 || len(w.item(n).Runs) != 2 {
		t.Errorf("asked %d times in %d runs", asked, len(w.item(n).Runs))
	}
}

func TestAgencyGateKeepsOut(t *testing.T) {
	w := newAgencyWorld(t, testAgency(t))
	hold := make(chan bool)
	seen := make(chan *agencyFakeBox, 1)
	w.play = func(b *agencyFakeBox) { seen <- b; <-hold }
	n := w.give("clerk", "Hold")
	w.until("it runs", func() bool { return len(seen) == 1 })
	b := <-seen
	defer close(hold)
	for _, test := range []struct{ method, path, key string }{
		{"POST", "/api/v1/chat/completions", "wrong"}, {"GET", "/api/v1/models", b.key}, {"GET", "/api/v1/credits", b.key},
		{"GET", "/memory/v1/default/banks", b.key}, {"POST", "/api/v1/keys", b.key}, {"GET", "/", b.key},
	} {
		own := *b
		own.key = test.key
		if status, text := own.send(test.method, test.path, "{}"); status < 400 {
			t.Errorf("%s %s with %q: %d %s", test.method, test.path, test.key, status, text)
		}
	}
	// A clerk can't read the web, and can't name another role's item.
	if out, err := b.tool("read_page", map[string]any{"url": "https://example.com"}); err == nil {
		t.Errorf("it read: %s", out)
	}
	if _, err := b.tool("ask_person", map[string]any{"text": "May I?", "item": 99}); err != nil && !strings.Contains(err.Error(), "argument") {
		t.Logf("ask_person: %v", err)
	}
	w.one().drop(n, "Anna", "no")
	w.until("its key is over", func() bool { status, _ := b.think(); return status != 200 })
}

func TestAgencyMemoryGuard(t *testing.T) {
	ours, both := []string{"ag-x-ours"}, []string{"ag-x-outside", "ag-x-ours"}
	for _, test := range []struct {
		method, path string
		banks        []string
		may          bool
	}{
		{"GET", "/version", ours, true}, {"POST", "/v1/default/banks/ag-x-ours/memories/recall", ours, true},
		{"POST", "/v1/default/banks/ag-x-ours/memories", ours, true}, {"POST", "/v1/default/banks/ag-x-ours/memories", both, false},
		{"POST", "/v1/default/banks/ag-x-outside/memories", both, true}, {"POST", "/v1/default/banks/ag-x-outside/memories/recall", ours, false},
		{"POST", "/v1/default/banks/ag-y-ours/memories/recall", both, false}, {"GET", "/v1/default/banks", both, false},
		{"DELETE", "/v1/default/banks/ag-x-ours", ours, false}, {"PUT", "/v1/default/banks/ag-x-ours", both, false},
		{"POST", "/v1/default/banks/ag-x-ours/../ag-y-ours/memories", ours, false}, {"GET", "/v1/default/banks/ag-x-ours/documents", ours, false},
	} {
		if agencyMemoryMay(test.method, test.path, test.banks) != test.may {
			t.Errorf("%s %s with %v", test.method, test.path, test.banks)
		}
	}
}

// ---------------------------------------------------------------------------
// the page's API

func TestAgencyPageWhoMayWhat(t *testing.T) {
	c := testAgency(t)
	c.Viewers, c.Members = []string{"vera@example.com"}, []string{"mia@example.com"}
	w := newAgencyWorld(t, c)
	s := newAgencyServer(io.Discard)
	w.hub = s.hub
	cookie := func(email string) string {
		token, err := agencyNewSession(agencySession{Email: email, Name: email}, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	tokens := map[string]string{}
	for _, name := range []string{"anna", "mia", "vera", "eve"} {
		tokens[name] = cookie(name + "@example.com")
	}
	call := func(who, method, path string, body any, headers ...string) (int, string) {
		data, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, bytes.NewReader(data))
		r.Host = "127.0.0.1:1986"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.Header.Set("Origin", "http://127.0.0.1:1986")
		for i := 0; i+1 < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		if tokens[who] != "" {
			r.AddCookie(&http.Cookie{Name: agencyCookie, Value: tokens[who]})
		}
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, r)
		return rec.Code, rec.Body.String()
	}
	const path = "/api/a/demo-office"
	for _, test := range []struct {
		who    string
		ask    agencyDoing
		status int
	}{
		{"", agencyDoing{Do: "pause"}, 401}, {"eve", agencyDoing{Do: "pause"}, 401}, {"vera", agencyDoing{Do: "tell", Role: "clerk", Text: "x"}, 403},
		{"mia", agencyDoing{Do: "rule", Rule: agencyRule{What: agencySlackPost, When: "never"}}, 403}, {"mia", agencyDoing{Do: "take"}, 403},
		{"mia", agencyDoing{Do: "tell", Role: "clerk", Text: "Book it"}, 200}, {"anna", agencyDoing{Do: "rule", Rule: agencyRule{What: agencySlackPost, When: "above", Day: 2}}, 200},
		{"anna", agencyDoing{Do: "set", Set: &agencyChangeSet{Owners: &[]string{}}}, 400}, {"anna", agencyDoing{Do: "remove", Name: "demo-office"}, 400},
		{"anna", agencyDoing{Do: "nonsense"}, 400},
	} {
		if status, text := call(test.who, "POST", path, test.ask); status != test.status {
			t.Errorf("%s does %s: %d %s", test.who, test.ask.Do, status, text)
		}
	}
	if status, _ := call("vera", "GET", path, nil); status != 200 {
		t.Errorf("a viewer can't look: %d", status)
	}
	if status, _ := call("anna", "POST", path, agencyDoing{Do: "pause"}, "Sec-Fetch-Site", "same-site", "Origin", "https://app.example.com"); status != 403 {
		t.Errorf("another page paused it: %d", status)
	}
	if status, _ := call("anna", "POST", "/api/new", map[string]string{"name": "mine"}); status != 403 {
		t.Errorf("an owner made an agency: %d", status)
	}
	if status, _ := call("anna", "GET", path+"/file/1/..%2F..%2Fagency.json", nil); status != 404 {
		t.Errorf("a file that isn't the item's: %d", status)
	}
	// Taken off, they are out at once.
	o := w.one()
	o.save("Anna", "x", func(c *agencyConfig) error { c.Viewers = nil; return nil })
	if status, _ := call("vera", "GET", path, nil); status != 401 {
		t.Errorf("out, and in: %d", status)
	}
	// A command on the machine gives no yes.
	r := httptest.NewRequest("POST", path, strings.NewReader(`{"do":"rule","rule":{"what":"slack.post","when":"above","day":9}}`))
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), agencyLocal{}, agencyPerson{Name: "root", Admin: true})))
	if rec.Code != 403 {
		t.Errorf("a command changed a rule: %d", rec.Code)
	}
}

func TestAgencyPlanIsOnlyProposed(t *testing.T) {
	c := testAgency(t)
	c.Rules = []agencyRule{{ID: "r-1", What: agencySlackPost, When: "above", Day: 2, Role: "scout"}}
	w := newAgencyWorld(t, c)
	o := w.one()
	tools := o.builderTools()
	propose := func(text string) error {
		_, _, err := tools[0].Do(context.Background(), json.RawMessage(text))
		return err
	}
	if propose(`{"title":"T","about":"A","roles":[{"name":"scout","does":"x","model":"a/b","instructions":""}]}`) == nil {
		t.Error("a role without instructions")
	}
	if err := propose(`{"title":"T","about":"A","month_usd":500,"roles":[{"name":"clerk","does":"Books","model":"anthropic/claude-haiku-5.5","instructions":"Book.","may":{"slack.post":"do","web.search":"do"},"sites":["example.com"],"procedures":[{"name":"weekly","text":"1. Look"}]}],"rules":[{"what":"test.pay","when":"above","each":1000}],"owners":["eve@example.com"]}`); err != nil {
		t.Fatal(err)
	}
	if o.now().Title != "" || len(o.now().Roles) != 2 {
		t.Error("the Builder changed the organisation by itself")
	}
	diff := strings.Join(o.diff(*o.build.Plan).More, "\n")
	for _, want := range []string{"search the web", "example.com", "$500"} {
		if !strings.Contains(diff, want) {
			t.Errorf("the person isn't told of %s: %s", want, diff)
		}
	}
	if err := o.takePlan("Anna"); err != nil {
		t.Fatal(err)
	}
	after := o.now()
	if len(after.Roles) != 1 || len(after.Rules) != 0 || after.Owners[0] != "anna@example.com" || after.Title != "T" || agencyRoleText("demo-office", "clerk") == "" {
		t.Errorf("after: %+v", after)
	}
	if history := agencyHistory(context.Background(), "demo-office"); len(history) == 0 || history[0].By != "Anna" {
		t.Errorf("history: %+v", history)
	}
}
