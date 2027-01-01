package cli

// The gate: how a coder's calls to OpenRouter leave the machine. The proxy
// of its box has a key that is good for this one build and only here, on a
// socket. The gate looks at the person's limits and the build's own, puts
// the chat's key on the call, and counts what it cost. So neither the
// coder nor its proxy has OpenRouter's key, and the money is counted where
// it is spent: Claude Code's own figure has the runs before in it when it
// goes on with a conversation.

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// chatGate is the gate of one build.
type chatGate struct {
	a      *chatApps
	person string
	app    string
	build  int
	key    string // hashed
	model  string // the one that was chosen, as OpenRouter names it
	most   float64
	dir    string
	server *http.Server
	// over is told once when a limit is reached.
	over func(why string)
	// places are for what the coder makes with other models, for the app to
	// keep (chatMaker).
	places chan struct{}

	mu    sync.Mutex
	spent float64
	held  float64
	ended string
}

func chatGateHash(key string) string { return mailHash("chat build", key) }

// chatOpenGate listens for a build. key is new for a new build, and "" for
// one that goes on after the service was started again.
func (a *chatApps) openGate(app chatApp, b chatBuild, model, key string, most float64, over func(string)) (*chatGate, error) {
	gate := &chatGate{a: a, person: app.Person, app: app.ID, build: b.N, key: b.Key, model: model, most: most, spent: b.USD, over: over, places: make(chan struct{}, chatAIAtOnce),
		dir: filepath.Join(chatAppRunDir(app.ID), "g")}
	if err := os.MkdirAll(gate.dir, 0o700); err != nil {
		return nil, err
	}
	if key != "" {
		gate.key = chatGateHash(key)
		if err := os.WriteFile(filepath.Join(gate.dir, "openrouter.env"), []byte("OPENROUTER_API_KEY="+key+"\n"), 0o600); err != nil {
			return nil, err
		}
	}
	listener, err := listenUnix(filepath.Join(gate.dir, "gate.sock"))
	if err != nil {
		return nil, err
	}
	gate.serve(listener)
	return gate, nil
}

func (g *chatGate) serve(listener net.Listener) {
	g.server = &http.Server{Handler: g, ReadHeaderTimeout: 15 * time.Second}
	go g.server.Serve(listener)
}

// close ends the key: a call that comes later is refused.
func (g *chatGate) close() {
	g.mu.Lock()
	g.ended = firstNonEmpty(g.ended, "this build has ended")
	g.mu.Unlock()
	g.server.Close()
	os.Remove(filepath.Join(g.dir, "gate.sock"))
	os.Remove(filepath.Join(g.dir, "openrouter.env"))
}

// chatGatePaths are the calls that pass: a message to a model, in the two
// ways Claude Code and Codex speak.
var chatGatePaths = map[string]bool{"/api/v1/messages": true, "/api/v1/messages/count_tokens": true, "/api/v1/responses": true}

func (g *chatGate) refuse(w http.ResponseWriter, status int, text string) {
	kind := "permission_error"
	if status == http.StatusNotFound {
		kind = "not_found_error"
	}
	replyJSON(w, status, map[string]any{"type": "error", "error": map[string]any{"type": kind, "message": "hi: " + text}})
}

func (g *chatGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	g.mu.Lock()
	ended := g.ended
	g.mu.Unlock()
	switch {
	case subtle.ConstantTimeCompare([]byte(chatGateHash(key)), []byte(g.key)) != 1:
		g.refuse(w, http.StatusUnauthorized, "this key isn't a running build's")
		return
	case ended != "":
		g.refuse(w, http.StatusForbidden, ended)
		return
	case strings.HasPrefix(r.URL.Path, chatMakePath+"/"):
		// What the coder makes for the app, such as speech and pictures, and
		// how it tries the app's own AI: with any model.
		g.a.serveAI(w, r, strings.TrimPrefix(r.URL.Path, chatMakePath), chatMaker{g})
		return
	case r.Method != http.MethodPost || !chatGatePaths[r.URL.Path]:
		g.refuse(w, http.StatusNotFound, "a build only asks its model")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128<<20))
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(body, &fields) != nil {
		g.refuse(w, http.StatusBadRequest, "the call can't be read")
		return
	}
	var asked string
	json.Unmarshal(fields["model"], &asked)
	model := g.model
	if chatSmallClaude.MatchString(asked) && strings.HasPrefix(g.model, "anthropic/") {
		model = asked // Claude Code's own small calls
	}
	fields["model"], _ = json.Marshal(model)
	fields["usage"] = json.RawMessage(`{"include":true}`)
	// Only the model that was chosen, at companies that don't keep or train
	// on it, and nothing else that costs money.
	for _, name := range []string{"models", "plugins", "route", "preset", "web_search_options"} {
		delete(fields, name)
	}
	fields["provider"] = json.RawMessage(`{"data_collection":"deny"}`)
	if fields["tools"] != nil {
		// A list that can't be read becomes none.
		fields["tools"], _ = chatOwnTools(fields["tools"])
		if fields["tools"] == nil {
			delete(fields, "tools")
		}
	}
	if strings.HasSuffix(r.URL.Path, "/count_tokens") {
		delete(fields, "usage")
	}
	body, _ = json.Marshal(fields)
	in, out := chatModelPrice(r.Context(), model)
	about := float64(len(body))/4*in + 4000*out
	if strings.HasSuffix(r.URL.Path, "/count_tokens") {
		about = 0
	}
	config, _ := loadChatConfig()
	release, why := g.hold(config, about)
	if why != "" {
		g.refuse(w, http.StatusForbidden, why)
		return
	}
	// One that is counted later keeps its place until then.
	later := false
	defer func() {
		if !later {
			release()
		}
	}()
	secret, err := chatOpenRouterKey(config)
	if err != nil {
		g.refuse(w, http.StatusServiceUnavailable, "Chat has no key for OpenRouter")
		g.stop("OpenRouter can't be paid: " + err.Error())
		return
	}
	if err := passToOpenRouter(w, r, secret, model, body, func(call modelCall) { later = g.count(config, model, call, int64(len(body))/4, in, out, release) }); err != nil {
		g.refuse(w, http.StatusBadGateway, err.Error())
	}
}

// passToOpenRouter sends a box's call on with the org's key, and the answer
// back as it comes. count is told what it used when it ends, also when the box
// was stopped in the middle. An error is one that nothing was answered for.
func passToOpenRouter(w http.ResponseWriter, r *http.Request, secret, model string, body []byte, count func(modelCall)) error {
	request, err := http.NewRequestWithContext(r.Context(), http.MethodPost, chatOpenRouterURL()+strings.TrimPrefix(r.URL.Path, "/api/v1"), bytes.NewReader(body))
	if err != nil {
		return errors.New("the call can't be made")
	}
	for _, name := range []string{"Content-Type", "Accept", "Anthropic-Version", "Anthropic-Beta"} {
		if value := r.Header.Get(name); value != "" {
			request.Header.Set(name, value)
		}
	}
	request.Header.Set("Authorization", "Bearer "+secret)
	appPlainAnswers(request.Header)
	response, err := chatHTTP.Do(request)
	if err != nil {
		return errors.New("OpenRouter can't be reached")
	}
	passCounted(w, response, modelCall{Via: "openrouter", Model: model}, count)
	return nil
}

// passCounted gives a model's answer on as it comes, and tells count what it
// used.
func passCounted(w http.ResponseWriter, response *http.Response, seed modelCall, count func(modelCall)) {
	for _, name := range []string{"Content-Type", "Retry-After", "Request-Id", "X-Request-Id"} {
		if value := response.Header.Get(name); value != "" {
			w.Header().Set(name, value)
		}
	}
	w.WriteHeader(response.StatusCode)
	reader := &appCostReader{body: response.Body, seed: seed, call: count}
	defer reader.Close()
	control := http.NewResponseController(w)
	buffer := make([]byte, 32<<10)
	for {
		n, err := reader.Read(buffer)
		if n > 0 {
			if _, err := w.Write(buffer[:n]); err != nil {
				return
			}
			control.Flush()
		}
		if err != nil {
			return
		}
	}
}

// hold is a place for one call within the build's limit and the person's,
// or why there is none.
func (g *chatGate) hold(config chatConfig, about float64) (release func(), why string) {
	g.mu.Lock()
	spent := g.spent + g.held
	g.mu.Unlock()
	if spent >= g.most {
		why = fmt.Sprintf("It has used its %s.", formatDollars(g.most))
		g.tell(config, spent, true)
		g.stop(why)
		return nil, why
	}
	free, err := chatHoldAbout(config, g.person, nil, false, about, time.Now())
	if err == errChatBusy {
		return nil, err.Error()
	}
	if err != nil {
		g.stop(err.Error())
		return nil, err.Error()
	}
	g.mu.Lock()
	g.held += about
	g.mu.Unlock()
	return sync.OnceFunc(func() {
		g.mu.Lock()
		g.held -= about
		g.mu.Unlock()
		free()
	}), ""
}

func (g *chatGate) stop(why string) {
	g.mu.Lock()
	first := g.ended == ""
	g.ended = firstNonEmpty(g.ended, why)
	g.mu.Unlock()
	if first {
		g.over(why)
	}
}

// chatLocalTools are the kinds of tools that the coder runs itself, in its
// box. The others are run by OpenRouter or by a model's company, at a price:
// a search of the web, pictures, code, other servers.
var chatLocalTools = regexp.MustCompile(`^(|function|custom|local_shell|shell|apply_patch|namespace|tool_search|(bash|text_editor|memory)_[0-9]+|tool_search_tool_[a-z0-9_]+)$`)

// chatOwnTools are a call's tools without those that the coder doesn't run
// itself. Each is written anew, so that it says its kind once.
func chatOwnTools(raw json.RawMessage) (own json.RawMessage, dropped []string) {
	var tools []map[string]json.RawMessage
	if json.Unmarshal(raw, &tools) != nil {
		return nil, nil
	}
	kept := []map[string]json.RawMessage{}
	for _, tool := range tools {
		kind := ""
		if err := json.Unmarshal(tool["type"], &kind); err != nil && tool["type"] != nil || !chatLocalTools.MatchString(kind) {
			dropped = append(dropped, clipRunes(kind, 40))
			continue
		}
		kept = append(kept, tool)
	}
	own, _ = json.Marshal(kept)
	return own, dropped
}

// count notes what a call cost, for the person and for the build. sent is
// about how many tokens it had, for one that nobody says the cost of. later
// says that the cost isn't known yet; release is called when it is.
func (g *chatGate) count(config chatConfig, model string, call modelCall, sent int64, in, out float64, release func()) (later bool) {
	if !call.used() && call.ID == "" {
		return false
	}
	add := func(use chatUse) {
		if use.USD == 0 {
			use.USD = float64(use.In)*in + float64(use.Out)*out
		}
		g.add(config, use, false)
	}
	use := chatUse{Model: model, In: call.In, Out: call.Out, USD: call.USD}
	if call.USD == 0 && call.ID != "" {
		// Stopped in the middle: OpenRouter knows, a little later.
		go func() {
			defer release()
			if in, out, usd, ok := chatGeneration(config, call.ID); ok {
				use.In, use.Out, use.USD = in, out, usd
			} else if use.In == 0 {
				use.In = sent
			}
			add(use)
		}()
		return true
	}
	add(use)
	return false
}

// add counts a call of the build, for the person and on its card. made says
// that it made something for the app.
func (g *chatGate) add(config chatConfig, use chatUse, made bool) {
	use.Person, use.For = g.person, chatForBuild
	if app, ok := loadChatApp(g.person, g.app); ok {
		use.Chat = app.Chat
	}
	news, err := chatNote(config, use, time.Now())
	if err != nil {
		g.a.s.logf("noting what a build's call cost: %v", err)
	}
	g.a.s.tellNews(news)
	g.mu.Lock()
	g.spent += use.USD
	spent := g.spent
	g.mu.Unlock()
	changeChatApp(g.person, g.app, func(app *chatApp) error {
		if b := app.buildN(g.build); b != nil {
			b.USD = spent
			if made {
				b.Made += use.USD
			}
		}
		return nil
	})
	if spent >= chatAIWarnAt*g.most && spent < g.most {
		g.tell(config, spent, false)
	}
}

// tell says in the chat that a build is near what it may cost, or at it. In
// Slack its person hears of the end (chatBuilder.end).
func (g *chatGate) tell(config chatConfig, spent float64, stop bool) {
	app, ok := loadChatApp(g.person, g.app)
	if !ok {
		return
	}
	text := fmt.Sprintf("This work on %s has cost %s. At %s it stops, and what is made by then stays.", app.Name, formatDollars(spent), formatDollars(g.most))
	if stop {
		text = fmt.Sprintf("The work on %s has used the %s it may cost, and was stopped. What was made so far stays. Say “go on” to have it continued, with %s more.", app.Name, formatDollars(g.most), formatDollars(g.most))
	}
	g.a.notice(config, app, chatNotice{Key: fmt.Sprintf("build %s %d %v", app.ID, g.build, stop), About: "build", Stop: stop, Text: text}, false)
}

// chatSmallClaude is the model of Claude Code's own small calls.
var chatSmallClaude = regexp.MustCompile(`^anthropic/claude-haiku-[0-9][0-9.-]*$`)

// chatModelPrice is a model's price for a token in and out, 0 when it
// isn't known.
func chatModelPrice(ctx context.Context, id string) (in, out float64) {
	catalog, err := chatCatalog(ctx)
	if err != nil {
		return 0, 0
	}
	for _, m := range catalog {
		if m.ID == strings.TrimPrefix(id, "~") {
			return m.price()
		}
	}
	return 0, 0
}
