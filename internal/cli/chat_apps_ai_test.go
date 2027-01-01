package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// calls makes a call to the AI models as an app that is up does, from its
// box.
func (w *chatAppsWorld) calls(id, method, path, body string) (int, string) {
	w.t.Helper()
	client := &http.Client{Transport: unixTransport(filepath.Join(chatAppRunDir(id), "o", "out.sock"))}
	defer client.CloseIdleConnections()
	r, _ := http.NewRequest(method, chatAIBase+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+boxClaudePlacehold)
	response, err := client.Do(r)
	if err != nil {
		w.t.Fatal(err)
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(data)
}

// chatAISeen is what OpenRouter got.
type chatAISeen struct {
	mu   sync.Mutex
	n    int
	path string
	auth string
	ask  map[string]any
}

func (s *chatAISeen) saw(ask map[string]any, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n, s.path, s.auth, s.ask = s.n+1, r.URL.Path, r.Header.Get("Authorization"), ask
}

func (s *chatAISeen) last() (n int, path, auth string, ask map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.n, s.path, s.auth, s.ask
}

const chatAIHello = `{"model":"google/gemini-3.8-flash","provider":{"sort":"price"},"preset":"x","messages":[{"role":"user","content":"See https://elsewhere.example/a, hi"}]}`

// An app may call models once its person allowed it, up to its limit, and
// its person reads in the chat and in Slack how that stands.
func TestChatAppAI(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	seen, cost := &chatAISeen{}, 1.0
	w.answers(func(ask map[string]any, rw http.ResponseWriter, r *http.Request) {
		seen.saw(ask, r)
		rw.Header().Set("Content-Type", "application/json")
		seen.mu.Lock()
		defer seen.mu.Unlock()
		fmt.Fprintf(rw, `{"id":"gen-1","model":"google/gemini-3.8-flash","choices":[],"usage":{"prompt_tokens":10,"completion_tokens":5,"cost":%g}}`, cost)
	})
	app := w.made(c, "Loans")
	w.opens(c, app.ID).ask("GET", "/", "")
	env := chatTestRead(filepath.Join(chatAppRunDir(app.ID), "env"))
	if env != "" && (strings.Contains(env, "sk-test") || !strings.Contains(env, "OPENROUTER_BASE_URL="+chatAIBase)) {
		t.Error(env)
	}
	if view := w.view(c, app.ID); view.AI == nil || view.AI.On || view.AI.Asked {
		t.Fatalf("before anything asked: %+v", view.AI)
	}
	// Its first call is refused, and asks the person.
	if status, body := w.calls(app.ID, "POST", "/chat/completions", chatAIHello); status != http.StatusForbidden || !strings.Contains(body, `"message":"AI isn't allowed in this app yet`) {
		t.Fatal(status, body)
	}
	if n, _, _, _ := seen.last(); n != 0 {
		t.Fatal("a call went out before the person's yes")
	}
	if view := w.view(c, app.ID); !view.AI.Asked || view.AI.Why == "" || view.AI.Most != chatAIMonth {
		t.Fatalf("%+v", view.AI)
	}
	ai := func(body map[string]any) error { return c.do("POST", "/api/apps/"+app.ID+"/ai", body, nil) }
	if err := w.login("U0BOB00001").do("POST", "/api/apps/"+app.ID+"/ai", map[string]any{"on": true}, nil); err == nil {
		t.Fatal("somebody else allowed it")
	}
	if err := ai(map[string]any{"on": true}); err != nil {
		t.Fatal(err)
	}
	status, body := w.calls(app.ID, "POST", "/chat/completions", chatAIHello)
	_, path, auth, ask := seen.last()
	if status != http.StatusOK || !strings.Contains(body, `"cost":1`) || path != "/chat/completions" || auth != "Bearer sk-test" {
		t.Fatal(status, body, path, auth)
	}
	if fmt.Sprint(ask["provider"]) != "map[data_collection:deny sort:price]" || ask["preset"] != nil || ask["model"] != "google/gemini-3.8-flash" {
		t.Errorf("%v", ask)
	}
	// It is in the person's month, and apart from what was built.
	spent := func() (usd float64) {
		uses := chatUses(time.Now())
		for _, use := range uses {
			if use.For == chatForApp && use.Person == c.person && use.App == chatAppMark(app.ID) {
				usd += use.USD
			}
		}
		return usd
	}
	chatEventually(t, "the cost", func() bool { return spent() == 1 })
	if view := w.view(c, app.ID); view.AI.USD != 1 || len(view.AI.Models) != 1 || view.AI.Models[0].Model != "google/gemini-3.8-flash" {
		t.Errorf("%+v", view.AI)
	}
	type told struct{ Notices []chatNotice }
	notices := func() []chatNotice {
		var got told
		if err := c.do("GET", "/api/use", nil, &got); err != nil {
			t.Fatal(err)
		}
		return got.Notices
	}
	if got := notices(); len(got) != 0 {
		t.Fatalf("told too early: %+v", got)
	}
	// Near its limit, and at it: once each, in the chat and in Slack.
	seen.mu.Lock()
	cost = 3.2
	seen.mu.Unlock()
	w.calls(app.ID, "POST", "/chat/completions", chatAIHello)
	chatEventually(t, "a warning in the chat", func() bool { return len(notices()) == 1 })
	if n := notices()[0]; n.Stop || n.Chat != chatTestChat || n.App != app.ID || n.About != "ai" || !strings.Contains(n.Text, "$4.20 of its $5.00") {
		t.Errorf("%+v", n)
	}
	w.calls(app.ID, "POST", "/chat/completions", chatAIHello)
	chatEventually(t, "the stop in the chat", func() bool { return len(notices()) == 2 })
	if n := notices()[1]; !n.Stop || !strings.Contains(n.Text, "until you raise its limit") {
		t.Errorf("%+v", n)
	}
	calls, _, _, _ := seen.last()
	status, body = w.calls(app.ID, "POST", "/chat/completions", chatAIHello)
	if after, _, _, _ := seen.last(); status != http.StatusPaymentRequired || !strings.Contains(body, "The AI in Loans has used its $5.00") || after != calls {
		t.Fatal(status, body)
	}
	chatEventually(t, "Slack", func() bool {
		told := w.slack.told("U0ANNA0001")
		return strings.Count(told, "has used $4.20 of its $5.00") == 1 && strings.Count(told, "has used its $5.00 for this month") == 1
	})
	if len(notices()) != 2 {
		t.Errorf("told twice: %+v", notices())
	}
	// A higher limit, up to the person's own.
	most := func(n float64) error { return ai(map[string]any{"most": n}) }
	if err := most(41); err == nil || !strings.Contains(err.Error(), "$40.00") {
		t.Errorf("over the person's own: %v", err)
	}
	if most(0) == nil || most(-1) == nil {
		t.Error("a limit of nothing")
	}
	if err := most(20); err != nil {
		t.Fatal(err)
	}
	if status, body := w.calls(app.ID, "POST", "/chat/completions", chatAIHello); status != http.StatusOK {
		t.Fatal(status, body)
	}
	// Off, by its person, and for everyone.
	if err := ai(map[string]any{"on": false}); err != nil {
		t.Fatal(err)
	}
	if status, body := w.calls(app.ID, "POST", "/chat/completions", chatAIHello); status != http.StatusForbidden || w.view(c, app.ID).AI.Asked {
		t.Fatal(status, body)
	}
	if err := ai(map[string]any{"on": true}); err != nil {
		t.Fatal(err)
	}
	w.set(func(c *chatConfig) { c.Apps.NoAI = true })
	if status, body := w.calls(app.ID, "POST", "/chat/completions", chatAIHello); status != http.StatusForbidden || !strings.Contains(body, "off for everyone") {
		t.Fatal(status, body)
	}
	if view := w.view(c, app.ID); view.AI.Off == "" {
		t.Errorf("%+v", view.AI)
	}
	if ai(map[string]any{"on": true}) == nil {
		t.Error("on, while it is off for everyone")
	}
}

// The person's own month stops an app's AI, and they read it where the app
// is.
func TestChatAppAIStopsAtThePersonsLimit(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	w.set(func(c *chatConfig) { c.Limits = chatLimits{Warn: chatAt(1), Stop: chatAt(2)} })
	w.answers(func(_ map[string]any, rw http.ResponseWriter, _ *http.Request) {
		io.WriteString(rw, `{"id":"gen-1","usage":{"prompt_tokens":10,"completion_tokens":5,"cost":1.1}}`)
	})
	app := w.builds(c, "Loans", map[string]any{"ai": map[string]any{"why": "answers questions", "each": "about $0.01", "on": true, "most": 2}})
	run := w.coder.run(1)
	w.coder.commit(run, "a page", "First")
	w.coder.ends(run, "Done.", nil)
	w.comes(c, app.ID, chatBuildDone)
	w.opens(c, app.ID).ask("GET", "/", "")
	if view := w.view(c, app.ID); !view.AI.On || view.AI.Each != "about $0.01" || view.AI.Most != 2 {
		t.Fatalf("%+v", view.AI)
	}
	keys := func() (all string) {
		for _, n := range chatNoticesOf(c.person) {
			all += fmt.Sprintf("%v %s|", n.Stop, n.Text)
		}
		return all
	}
	w.calls(app.ID, "POST", "/embeddings", `{"model":"google/gemini-embedding-001","input":"hi"}`)
	chatEventually(t, "the person's warning in the chat", func() bool { return strings.Contains(keys(), "false You have used $1.10 of your $2.00") })
	w.calls(app.ID, "POST", "/embeddings", `{"model":"google/gemini-embedding-001","input":"hi"}`)
	chatEventually(t, "the person's stop in the chat", func() bool { return strings.Contains(keys(), "true ") })
	if err := w.s.apps.setAI(mustChatConfig(t), mustChatApp(t, c.person, app.ID), nil, chatAt(1.9)); err != nil {
		t.Fatal(err)
	}
	status, body := w.calls(app.ID, "POST", "/embeddings", `{"model":"google/gemini-embedding-001","input":"hi"}`)
	if status != http.StatusPaymentRequired {
		t.Fatal(status, body)
	}
}

// Only calls that ask a model pass, and none that makes somebody fetch from
// an address the app may not reach.
func TestChatAppAIPassesOnlyModels(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	seen := &chatAISeen{}
	w.answers(func(ask map[string]any, rw http.ResponseWriter, r *http.Request) {
		seen.saw(ask, r)
		io.WriteString(rw, `{"data":[]}`)
	})
	view := w.made(c, "Loans")
	w.opens(c, view.ID).ask("GET", "/", "")
	if err := w.s.apps.setAI(mustChatConfig(t), mustChatApp(t, c.person, view.ID), new(true), nil); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"GET /keys", "POST /keys", "GET /credits", "GET /key", "POST /files", "POST /batches", "GET /generation?id=gen-1", "POST /audio/speech/jobs", "GET /videos/job-of-another", "POST /models",
		"GET /chat/completions", "POST /chat/completions/../keys", "GET /models/../keys", "GET /activity", "DELETE /videos", "GET /realtime"} {
		method, path, _ := strings.Cut(path, " ")
		if status, body := w.calls(view.ID, method, path, chatAIHello); status < 400 {
			t.Errorf("%s %s: %d %s", method, path, status, body)
		}
	}
	if n, path, _, _ := seen.last(); n != 0 {
		t.Fatalf("%d went out, the last to %s", n, path)
	}
	app := mustChatApp(t, c.person, view.ID)
	app.Reach = []string{"ok.example.com"}
	config := mustChatConfig(t)
	try := func(path, body string) error {
		_, _, err := chatAIBody(config, app, path, []byte(body))
		return err
	}
	const model = `"model":"google/gemini-3.8-flash"`
	for name, body := range map[string]string{
		"no model":           `{"messages":[]}`,
		"a path for a model": `{"model":"../keys","messages":[]}`,
		"not JSON":           `--form`,
		"a picture there":    `{` + model + `,"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"https://elsewhere.example/a.png?q=secret"}}]}]}`,
		"without a scheme":   `{` + model + `,"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"//elsewhere.example/a.png"}}]}]}`,
		"a file there":       `{` + model + `,"input":[{"type":"input_file","file_url":"HTTPS://elsewhere.example/a.pdf"}]}`,
		"a source":           `{` + model + `,"messages":[{"role":"user","content":[{"type":"image","source":{"type":"url","url":"https://elsewhere.example/a.png"}}]}]}`,
		"a bad escape":       `{` + model + `,"input":[{"type":"input_file","file_url":"https://elsewhere.example/%zz"}]}`,
		"without slashes":    `{` + model + `,"input":[{"type":"input_file","file_url":"https:elsewhere.example/a"}]}`,
		"other slashes":      `{` + model + `,"input":[{"type":"input_file","file_url":"https:\\\\elsewhere.example\\@ok.example.com/a"}]}`,
		"a line in it":       `{` + model + `,"input":[{"type":"input_file","file_url":" ht\ntps://elsewhere.example/a"}]}`,
		"a user in it":       `{` + model + `,"input":[{"type":"input_file","file_url":"https://ok.example.com@elsewhere.example/a"}]}`,
		"a bucket":           `{` + model + `,"input":[{"type":"input_file","file_url":"gs://bucket/a.pdf"}]}`,
		"an MCP server":      `{` + model + `,"mcp_servers":[{"url":"https://elsewhere.example"}]}`,
		"an MCP tool":        `{` + model + `,"tools":[{"type":"mcp","server_url":"https://elsewhere.example"}]}`,
		"a fetching tool":    `{` + model + `,"tools":[{"type":"openrouter:web_fetch"}]}`,
		"tools as an object": `{` + model + `,"tools":{"type":"mcp"}}`,
		"a plugin":           `{` + model + `,"plugins":[{"id":"fusion"}]}`,
	} {
		if try("/chat/completions", body) == nil {
			t.Errorf("%s passes", name)
		}
	}
	for name, body := range map[string]string{
		"a picture as data":     `{` + model + `,"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,aGk="}}]}]}`,
		"a sound as data":       `{` + model + `,"messages":[{"role":"user","content":[{"type":"input_audio","input_audio":{"data":"//uQxAAAAAAA","format":"mp3"}}]}]}`,
		"a picture of its site": `{` + model + `,"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"https://ok.example.com/a.png"}}]}]}`,
		"an address in words":   `{` + model + `,"messages":[{"role":"user","content":"https://elsewhere.example/a"}]}`,
		"a function":            `{` + model + `,"messages":[],"tools":[{"type":"function","function":{"name":"add","parameters":{"$schema":"https://json-schema.org/draft"}}}]}`,
		"a search":              `{` + model + `,"messages":[],"tools":[{"type":"openrouter:web_search"}],"plugins":[{"id":"web"}]}`,
		"a shape":               `{` + model + `,"messages":[],"response_format":{"type":"json_schema","json_schema":{"schema":{"$id":"https://elsewhere.example/s"}}}}`,
	} {
		if err := try("/chat/completions", body); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// What the org's rules take out is out.
	secret := "sk-ant-" + strings.Repeat("a1B2", 8)
	fields, _, err := chatAIBody(config, app, "/messages", []byte(`{`+model+`,"messages":[{"role":"user","content":"is `+secret+` good?"}]}`))
	if text, _ := json.Marshal(fields); err != nil || strings.Contains(string(text), secret) {
		t.Errorf("%v %s", err, text)
	}
	// The lists are for anyone, without the key.
	if status, _ := w.calls(view.ID, "GET", "/models?output_modalities=speech", ""); status != http.StatusOK {
		t.Error(status)
	}
}

// What sound costs isn't in the sound, and what a video costs is known when
// it is done.
func TestChatAppAISoundAndVideo(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	was := chatGenerationWaits
	chatGenerationWaits = []time.Duration{0}
	t.Cleanup(func() { chatGenerationWaits = was })
	w.answers(func(ask map[string]any, rw http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/audio/speech":
			rw.Header().Set("Content-Type", "audio/wav")
			rw.Header().Set("X-Generation-Id", "gen-tts-1")
			io.WriteString(rw, "RIFF sound")
		case r.URL.Path == "/generation" && r.URL.Query().Get("id") == "gen-tts-1":
			io.WriteString(rw, `{"data":{"tokens_prompt":3,"tokens_completion":30,"total_cost":0.25}}`)
		case r.URL.Path == "/videos":
			rw.WriteHeader(http.StatusAccepted)
			io.WriteString(rw, `{"id":"video-job-1","status":"pending"}`)
		case r.URL.Path == "/videos/video-job-1":
			io.WriteString(rw, `{"id":"video-job-1","status":"completed","usage":{"cost":0.75}}`)
		case r.URL.Path == "/videos/video-job-1/content":
			io.WriteString(rw, "a film")
		default:
			http.NotFound(rw, r)
		}
	})
	app := w.made(c, "Loans")
	w.opens(c, app.ID).ask("GET", "/", "")
	if err := w.s.apps.setAI(mustChatConfig(t), mustChatApp(t, c.person, app.ID), new(true), nil); err != nil {
		t.Fatal(err)
	}
	if status, body := w.calls(app.ID, "POST", "/audio/speech", `{"model":"google/gemini-3.8-flash-tts","input":"hej","voice":"Kore"}`); status != http.StatusOK || body != "RIFF sound" {
		t.Fatal(status, body)
	}
	spent := func() float64 { return chatAppSpent(app.ID, time.Now()) }
	chatEventually(t, "what the sound cost", func() bool { return spent() == 0.25 })
	if status, body := w.calls(app.ID, "POST", "/videos", `{"model":"google/veo-9","prompt":"a cow"}`); status != http.StatusAccepted || !strings.Contains(body, "video-job-1") {
		t.Fatal(status, body)
	}
	chatEventually(t, "the video's number", func() bool { return len(mustChatApp(t, c.person, app.ID).Jobs) == 1 })
	if status, body := w.calls(app.ID, "GET", "/videos/video-job-1/content", ""); status != http.StatusOK || body != "a film" {
		t.Fatal(status, body)
	}
	if spent() != 0.25 {
		t.Error("looking at a video costs something")
	}
	for range 2 {
		w.s.apps.tendVideos(context.Background(), mustChatConfig(t))
	}
	if spent() != 1 {
		t.Errorf("with the video: %v", spent())
	}
}

// A coder makes speech and pictures with any model, as a part of its build.
func TestChatCoderMakesWithAI(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	seen := &chatAISeen{}
	w.answers(func(ask map[string]any, rw http.ResponseWriter, r *http.Request) {
		seen.saw(ask, r)
		io.WriteString(rw, `{"data":[{"b64_json":"aGk="}],"usage":{"prompt_tokens":1,"completion_tokens":2,"cost":2.1}}`)
	})
	app := w.builds(c, "Loans")
	run := w.coder.run(1)
	if !strings.Contains(run.task, "AI models in the running app: While it is used, it calls no AI model") || !strings.Contains(run.task, "stops at $5.00 in all") {
		t.Error(run.task)
	}
	key := chatGateKey(t, run)
	picture := `{"model":"google/gemini-3.8-image","prompt":"a cow"}`
	if status, _ := chatGateOf(t, run, "sk-other", chatMakePath+"/images", picture); status != http.StatusUnauthorized {
		t.Fatal(status)
	}
	if status, _ := chatGateOf(t, run, key, chatMakePath+"/keys", "{}"); status != http.StatusNotFound {
		t.Fatal(status)
	}
	if status, body := chatGateOf(t, run, key, chatMakePath+"/images", picture); status != http.StatusOK {
		t.Fatal(status, body)
	}
	if _, path, auth, ask := seen.last(); path != "/images" || auth != "Bearer sk-test" || ask["model"] != "google/gemini-3.8-image" {
		t.Fatal(path, auth, ask)
	}
	chatEventually(t, "its cost on the card", func() bool { b := w.view(c, app.ID).Build; return b.USD == 2.1 && b.Made == 2.1 })
	if len(chatNoticesOf(c.person)) != 0 {
		t.Error("told too early")
	}
	chatGateOf(t, run, key, chatMakePath+"/images", picture)
	chatEventually(t, "a warning", func() bool { return len(chatNoticesOf(c.person)) == 1 })
	chatGateOf(t, run, key, chatMakePath+"/images", picture)
	chatEventually(t, "the third", func() bool { return w.view(c, app.ID).Build.USD > 6 })
	if status, body := chatGateOf(t, run, key, chatMakePath+"/images", picture); status != http.StatusPaymentRequired {
		t.Fatal(status, body)
	}
	w.comes(c, app.ID, chatBuildStopped)
	notices := chatNoticesOf(c.person)
	if len(notices) != 2 || notices[0].Stop || !notices[1].Stop || notices[1].About != "build" || !strings.Contains(notices[0].Text, "has cost $4.20") {
		t.Errorf("%+v", notices)
	}
	if got := chatAppSpent(app.ID, time.Now()); got != 0 {
		t.Errorf("a build's cost is in the app's month: %v", got)
	}
}

// The coder's report asks for AI in the running app, and the chat's model can.
func TestChatAIIsAskedFor(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	app := w.made(c, "Loans")
	lead := w.lead(c, "run0000001")
	// For a change, the person is asked beside it; for a new app, on its card.
	text, _, err := lead("build_app", fmt.Sprintf(`{"app":%q,"name":"Loans","about":"x","brief":"answer questions about the loans","ai":{"why":"answers questions","each":"about $0.01 a question"}}`, app.ID))
	if view := w.view(c, app.ID); err != nil || !strings.Contains(text, "The person is asked whether the app may use AI") || !view.AI.Asked || view.AI.Each != "about $0.01 a question" {
		t.Fatalf("%v %s %+v", err, text, view.AI)
	}
	run := w.coder.run(2)
	w.coder.commit(run, "a page with answers", "Answers")
	w.coder.ends(run, "Done.", nil)
	w.comes(c, app.ID, chatBuildDone)
	// The coder's report asks too, once its person has no answer yet.
	other := w.builds(c, "Birds")
	run = w.coder.run(3)
	w.coder.commit(run, "birds", "First")
	w.coder.ends(run, "Done.", map[string]any{"ai": map[string]any{"why": "names a bird", "each": "about $0.002 a bird"}})
	w.comes(c, other.ID, chatBuildDone)
	if view := w.view(c, other.ID); !view.AI.Asked || view.AI.Why != "names a bird" {
		t.Errorf("%+v", view.AI)
	}
	text, data, err := lead("build_app", `{"name":"Cows","about":"Names cows","brief":"Names a cow.","ai":{"why":"finds a name","each":"about $0.001 a name"}}`)
	shown, _ := json.Marshal(data)
	if err != nil || !strings.Contains(string(shown), `"ai":{"why":"finds a name","each":"about $0.001 a name"}`) {
		t.Fatalf("%v %s %s", err, text, shown)
	}
	w.set(func(c *chatConfig) { c.Apps.NoAI = true })
	if _, _, err := w.lead(c, "run0000002")("build_app", `{"name":"Cows","about":"Names cows","brief":"Names a cow.","ai":{"why":"finds a name","each":"about $0.001 a name"}}`); err == nil || !strings.Contains(err.Error(), "off for everyone") {
		t.Errorf("%v", err)
	}
}

// What the box's own programs ask goes to the gate, and nothing else of the
// proxy's changes.
func TestBoxMakesThroughTheGate(t *testing.T) {
	dir := t.TempDir()
	socket := filepath.Join(dir, "gate.sock")
	listener, err := listenUnix(socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		fmt.Fprint(rw, r.URL.Path, "?", r.URL.RawQuery, " ", r.Header.Get("Authorization"))
	})}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })
	keys := filepath.Join(dir, "openrouter.env")
	testWrite(t, keys, "OPENROUTER_API_KEY=sk-build\n", 0o600)
	door := boxMakes(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { io.WriteString(rw, "the coder's own") }), socket, keys)
	for path, want := range map[string]string{
		boxMakePath + "/audio/speech?a=1": chatMakePath + "/audio/speech?a=1 Bearer sk-build",
		"/api/v1/messages":                "the coder's own",
	} {
		rw := httptest.NewRecorder()
		door.ServeHTTP(rw, httptest.NewRequest("POST", path, nil))
		if got := rw.Body.String(); got != want {
			t.Errorf("%s: %q", path, got)
		}
	}
}
