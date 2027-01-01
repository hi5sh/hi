package cli

// AI in an app of the chat (hi_chat_apps.md, AI in an app): OpenRouter's
// models, for what the app does while it is used, and for what its coder
// makes with them once, while it builds. Neither has a key. Their calls come
// to the chat's service, which looks whether its person allowed it, at the
// limits of the app, the build and the person, puts the chat's key on the
// call, and counts what it cost.
//
// OpenRouter's key can do much more than ask a model, and a model can be told
// to fetch from an address. So only the calls that are listed here pass, and
// an address in one counts as a site the app reaches.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// chatAIMonth is what an app's AI may cost in a month, in dollars, until
	// its person or an admin says another sum.
	chatAIMonth = 5.0
	// chatAIWarnAt is the part of a limit at which its person hears of it.
	chatAIWarnAt = 0.8
	// chatAIAtOnce is how many calls an app, or a coder, has open. More wait
	// for chatAIWait.
	chatAIAtOnce = 8
	chatAIWait   = 30 * time.Second
	// chatAILasts is how long one call may take.
	chatAILasts = 15 * time.Minute
	// chatAIBodyMost is the largest call: a minute of sound, or pictures.
	chatAIBodyMost = 48 << 20
	// chatAIBase is where an app finds it: the port that leads out, which
	// every app's box has.
	chatAIBase = "http://127.0.0.1:3128/api/v1"
	// chatMakePath is the coder's door to it at its build's gate.
	chatMakePath = "/make/api/v1"
	// chatVideoAbout is what a video counts as until it is done.
	chatVideoAbout = 1.0
	// chatVideoLasts is how long hi asks what one cost.
	chatVideoLasts = 24 * time.Hour
)

// chatAppAI is an app's AI, as its person answered.
type chatAppAI struct {
	On bool `json:"on,omitempty"`
	// No is the person's answer: it isn't asked for again by itself.
	No bool `json:"no,omitempty"`
	// Why is what the app needs it for, Each what one use costs, in the words
	// of who asked: coder, app (it tried), or "" for the chat's model.
	Why  string    `json:"why,omitempty"`
	Each string    `json:"each,omitempty"`
	By   string    `json:"by,omitempty"`
	At   time.Time `json:"at,omitzero"`
	// Most is the person's own limit for a month; 0 is the settings'.
	Most float64 `json:"most,omitempty"`
}

// chatAIAsk is how a model asks for it.
type chatAIAsk struct {
	Why  string `json:"why"`
	Each string `json:"each"`
}

func (ask *chatAIAsk) clean() *chatAIAsk {
	if ask == nil || strings.TrimSpace(ask.Why) == "" {
		return nil
	}
	line := func(text string) string { return clipRunes(strings.Join(strings.Fields(text), " "), 300) }
	return &chatAIAsk{Why: line(ask.Why), Each: line(ask.Each)}
}

// chatAIJob is a video that is being made: what it costs is known when it is
// done, and the app may never ask.
type chatAIJob struct {
	ID    string    `json:"id"`
	Model string    `json:"model"`
	Build int       `json:"build,omitempty"` // whose coder asked for it, 0 for the app
	At    time.Time `json:"at"`
	Done  bool      `json:"done,omitempty"`
}

// chatAIProblem is why apps can't have AI here, or "".
func chatAIProblem(config chatConfig) string {
	if config.Apps.NoAI {
		return "AI in apps is off for everyone here: an admin turns it on (Server → Chat → Apps)"
	}
	if _, err := chatOpenRouterKey(config); err != nil {
		return "Chat has no OpenRouter key for the AI in apps: an admin gives it one (Server → Chat)"
	}
	return ""
}

// aiMost is what the app's AI may cost in a month.
func (app chatApp) aiMost(config chatConfig) float64 {
	if app.AI != nil && app.AI.Most > 0 {
		return app.AI.Most
	}
	return config.Apps.limits().AI
}

// wantAI asks the app's person for it, unless they answered.
func (app *chatApp) wantAI(ask *chatAIAsk, by string) (asked bool) {
	if ask = ask.clean(); ask == nil || app.AI != nil && (app.AI.On || app.AI.No) {
		return false
	}
	most := 0.0
	if app.AI != nil {
		if by == "app" {
			return false // somebody asked before, and said what for
		}
		most = app.AI.Most
	}
	app.AI = &chatAppAI{Why: ask.Why, Each: ask.Each, By: by, At: time.Now().UTC(), Most: most}
	return true
}

func (app chatApp) aiAsked() bool { return app.AI != nil && !app.AI.On && !app.AI.No }

// chatAIMostRefusal is why a sum can't be an app's limit, or nil.
func chatAIMostRefusal(config chatConfig, person string, most float64) error {
	_, stop := config.limitsOf(person)
	switch {
	case !(most >= 0.1 && most <= 1000):
		return errors.New("a limit is between $0.10 and $1,000 a month")
	case stop > 0 && most > stop:
		return fmt.Errorf("your own limit in Chat is %s a month, for everything together: an app's can't be higher", formatDollars(stop))
	}
	return nil
}

// setAI is the person's answer, or a new limit.
func (a *chatApps) setAI(config chatConfig, app chatApp, on *bool, most *float64) error {
	if on != nil && *on {
		if problem := chatAIProblem(config); problem != "" {
			return errors.New(problem)
		}
	}
	if most != nil {
		if err := chatAIMostRefusal(config, app.Person, *most); err != nil {
			return err
		}
	}
	_, err := changeChatApp(app.Person, app.ID, func(app *chatApp) error {
		if err := app.left(); err != nil {
			return err
		}
		if app.AI == nil {
			app.AI = &chatAppAI{At: time.Now().UTC()}
		}
		if on != nil {
			app.AI.On, app.AI.No = *on, !*on
		}
		if most != nil {
			app.AI.Most = *most
		}
		return nil
	})
	return err
}

// chatAIWords is how an app's AI stands, for the lead and the coder.
func chatAIWords(config chatConfig, app chatApp) string {
	if problem := chatAIProblem(config); problem != "" {
		return "AI models can't be used in apps here. " + problem + "."
	}
	most := formatDollars(app.aiMost(config))
	switch {
	case app.AI == nil:
		return "While it is used, it calls no AI model: nobody asked its person yet."
	case app.AI.On:
		return fmt.Sprintf("It may call AI models while it is used, for at most %s a month; it has used %s this month.", most, formatDollars(chatAppSpent(app.ID, time.Now())))
	case app.AI.No:
		return "Its person said no to AI while it is used. They can turn it on in the app's menu, under AI in this app."
	}
	return "Its person was asked whether it may call AI models while it is used, and didn't answer yet."
}

// ---------------------------------------------------------------------------
// what passes

// chatAIPaths are the calls that ask a model for something.
var chatAIPaths = map[string]bool{"/chat/completions": true, "/responses": true, "/messages": true, "/embeddings": true, "/rerank": true,
	"/audio/speech": true, "/audio/transcriptions": true, "/images": true, "/videos": true}

var (
	// chatAILists say which models there are: anyone may read them.
	chatAILists = regexp.MustCompile(`^/((embeddings/|rerank/|audio/speech/|audio/transcriptions/|images/|videos/)?models|(images/)?models/~?\w[\w.-]*/\w[\w.:-]*/endpoints|model/~?\w[\w.-]*/\w[\w.:-]*)$`)
	chatAIVideo = regexp.MustCompile(`^/videos/([\w-]{6,200})(/content)?$`)
	// chatAIFetched is how an address begins. data: is the thing itself.
	chatAIFetched = regexp.MustCompile(`(?i)^(https?:|[a-z][a-z0-9+.-]*:[/\\]|[/\\]{2})`)
	chatAIModel   = regexp.MustCompile(`^~?\w[\w.-]*/\w[\w.:-]*$`)
	// chatAITools are the tools beside the app's own that a model may have.
	// The others fetch from any address, or run somewhere else.
	chatAITools = regexp.MustCompile(`^((openrouter:)?web_search(_preview)?(_[0-9_]+)?)$`)
)

// chatAIPlugins are OpenRouter's own that may be on.
var chatAIPlugins = []string{"web", "file-parser", "response-healing"}

// chatAITexts are the fields whose words are for the model to read.
var chatAITexts = map[string]bool{"text": true, "content": true, "input": true, "prompt": true, "query": true, "instructions": true, "documents": true, "system": true,
	"description": true, "arguments": true, "output": true, "reasoning": true, "thinking": true, "negative_prompt": true}

// chatAISchemas are fields that say what an answer looks like: nobody fetches
// what stands there.
var chatAISchemas = map[string]bool{"tools": true, "response_format": true, "schema": true, "format": true}

// chatAIAddress says whether a field is an address that somebody could fetch
// from, also one written so that only some programs take it for one, and which
// site it is: "" when that isn't clear.
func chatAIAddress(text string) (site string, address bool) {
	if !strings.ContainsAny(text[:min(len(text), 2000)], ".:") {
		return "", false // a file, as base64: that of an MP3 begins with //
	}
	// A browser leaves these out of an address.
	text = strings.TrimFunc(strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(text), func(r rune) bool { return r <= ' ' })
	if !chatAIFetched.MatchString(text) {
		return "", false
	}
	at, err := url.Parse(text)
	if err != nil || at.Scheme != "https" && at.Scheme != "http" || strings.Contains(text, `\`) {
		return "", true
	}
	return strings.ToLower(at.Hostname()), true
}

// chatAIBody reads a call, and makes it one that may go: at companies that
// don't keep what they get, without what the org's rules take out, and
// without an address the app may not reach.
func chatAIBody(config chatConfig, app chatApp, path string, raw []byte) (fields map[string]any, model string, err error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&fields) != nil || fields == nil {
		return nil, "", errors.New("the call isn't JSON. A file goes in it as base64, also for /audio/transcriptions (input_audio)")
	}
	if model, _ = fields["model"].(string); !chatAIModel.MatchString(model) {
		return nil, "", errors.New("say which model, as in google/gemini-3.8-flash: GET /models lists them")
	}
	for _, name := range []string{"preset", "callback_url", "route"} {
		delete(fields, name)
	}
	provider, _ := fields["provider"].(map[string]any)
	if provider == nil {
		provider = map[string]any{}
	}
	provider["data_collection"] = "deny"
	fields["provider"] = provider
	if path == "/chat/completions" || path == "/responses" || path == "/messages" {
		fields["usage"] = map[string]any{"include": true}
	}
	kind := func(one any, name string) string {
		m, _ := one.(map[string]any)
		text, _ := m[name].(string)
		return text
	}
	if list, ok := fields["tools"].([]any); ok {
		for _, tool := range list {
			if of := kind(tool, "type"); !chatLocalTools.MatchString(of) && !chatAITools.MatchString(of) {
				return nil, "", fmt.Errorf("a model of an app can't have the tool %q: only the app's own functions, and web_search", clipRunes(of, 40))
			}
		}
	} else if fields["tools"] != nil {
		return nil, "", errors.New("tools is a list")
	}
	if list, ok := fields["plugins"].([]any); ok {
		for _, plugin := range list {
			if of := kind(plugin, "id"); !slices.Contains(chatAIPlugins, of) {
				return nil, "", fmt.Errorf("the plugin %q isn't here: only %s", clipRunes(of, 40), strings.Join(chatAIPlugins, ", "))
			}
		}
	} else if fields["plugins"] != nil {
		return nil, "", errors.New("plugins is a list")
	}
	if fields["mcp_servers"] != nil {
		return nil, "", errors.New("a model of an app can't have MCP servers")
	}
	var walk func(name string, value any) (any, error)
	walk = func(name string, value any) (any, error) {
		switch v := value.(type) {
		case string:
			if chatAITexts[name] {
				return chatCleaned(config, v), nil
			}
			if site, address := chatAIAddress(v); address && (site == "" || !boxHostAllowed(app.Reach, site)) {
				return nil, fmt.Errorf("the app may not have a model fetch from %s: that site isn't allowed. Send the file itself, as base64", firstNonEmpty(clipRunes(site, 100), "there"))
			}
		case []any:
			for i := range v {
				next, err := walk(name, v[i])
				if err != nil {
					return nil, err
				}
				v[i] = next
			}
		case map[string]any:
			for key := range maps.Clone(v) {
				if chatAISchemas[key] {
					if _, text := v[key].(string); !text {
						continue
					}
				}
				next, err := walk(key, v[key])
				if err != nil {
					return nil, err
				}
				v[key] = next
			}
		}
		return value, nil
	}
	if _, err := walk("", fields); err != nil {
		return nil, "", err
	}
	return fields, model, nil
}

// chatAIAbout is about what a call costs, for the limits while it is open,
// and for one whose cost nobody says.
func chatAIAbout(ctx context.Context, path, model string, fields map[string]any) float64 {
	switch path {
	case "/videos":
		return chatVideoAbout
	case "/images":
		return 0.05
	}
	letters := 0
	for _, text := range chatTextsIn(fields) {
		if len(text) < 200_000 { // longer is a file
			letters += len(text)
		}
	}
	in, out := chatModelPrice(ctx, model)
	about := float64(letters) / 4 * in
	if path == "/chat/completions" || path == "/responses" || path == "/messages" {
		about += 2000 * out
	}
	return max(about, 0.001)
}

// ---------------------------------------------------------------------------
// a call

// chatAIPayer is for whom a call is made, and who counts it.
type chatAIPayer interface {
	// now is the app as it is, or why it has no AI now.
	now(config chatConfig) (app chatApp, status int, err error)
	// hold keeps money for a call, or says why there is none.
	hold(config chatConfig, app chatApp, about float64) (release func(), status int, err error)
	// spent counts a call.
	spent(config chatConfig, use chatUse)
	// place is where its calls wait for one another.
	place() chan struct{}
	// build is the coder's, 0 for the app itself.
	build() int
}

func chatAIRefuse(w http.ResponseWriter, path string, status int, err error) {
	text := err.Error()
	if path == "/messages" {
		replyJSON(w, status, map[string]any{"type": "error", "error": map[string]any{"type": map[bool]string{true: "billing_error", false: "permission_error"}[status == http.StatusPaymentRequired], "message": text}})
		return
	}
	replyJSON(w, status, map[string]any{"error": map[string]any{"code": status, "message": text}})
}

// serveAI answers one call to OpenRouter's API. path is without /api/v1.
func (a *chatApps) serveAI(w http.ResponseWriter, r *http.Request, path string, pay chatAIPayer) {
	refuse := func(status int, err error) { chatAIRefuse(w, path, status, err) }
	config, ok := loadChatConfig()
	if !ok || !config.Apps.On {
		refuse(http.StatusForbidden, errors.New("apps in Chat are off"))
		return
	}
	if r.Method == http.MethodGet && chatAILists.MatchString(path) {
		a.passAI(w, r, path+"?"+r.URL.RawQuery, nil, "")
		return
	}
	video := chatAIVideo.FindStringSubmatch(path)
	if (r.Method != http.MethodPost || !chatAIPaths[path]) && (r.Method != http.MethodGet || video == nil) {
		refuse(http.StatusNotFound, fmt.Errorf("an app can't ask OpenRouter for %s %s. It can for %s, and the lists of models", r.Method, clipRunes(path, 100), strings.Join(slices.Sorted(maps.Keys(chatAIPaths)), ", ")))
		return
	}
	app, status, err := pay.now(config)
	if err != nil {
		refuse(status, err)
		return
	}
	secret, err := chatOpenRouterKey(config)
	if err != nil {
		refuse(http.StatusServiceUnavailable, errors.New("Chat has no OpenRouter key now: an admin gives it one"))
		return
	}
	if video != nil {
		if !slices.ContainsFunc(app.Jobs, func(job chatAIJob) bool { return job.ID == video[1] }) {
			refuse(http.StatusNotFound, errors.New("this app has no such video"))
			return
		}
		a.passAI(w, r, path, nil, secret)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, chatAIBodyMost))
	if err != nil {
		refuse(http.StatusRequestEntityTooLarge, fmt.Errorf("the call is too large: at most %d MB", chatAIBodyMost>>20))
		return
	}
	fields, model, err := chatAIBody(config, app, path, raw)
	if err != nil {
		refuse(http.StatusBadRequest, err)
		return
	}
	wait := time.NewTimer(chatAIWait)
	defer wait.Stop()
	place := pay.place()
	select {
	case place <- struct{}{}:
		defer func() { <-place }()
	case <-r.Context().Done():
		return
	case <-wait.C:
		w.Header().Set("Retry-After", "10")
		refuse(http.StatusTooManyRequests, fmt.Errorf("too many calls at once: send at most %d", chatAIAtOnce))
		return
	}
	about := chatAIAbout(r.Context(), path, model, fields)
	release, status, err := pay.hold(config, app, about)
	if err != nil {
		refuse(status, err)
		return
	}
	body, _ := json.Marshal(fields)
	stream, _ := fields["stream"].(bool)
	got := a.askAI(w, r, path, body, secret, stream)
	use := chatUse{Model: model, In: got.In, Out: got.Out, USD: got.USD}
	switch {
	case got.job != "":
		release()
		if _, err := changeChatApp(app.Person, app.ID, func(app *chatApp) error {
			app.Jobs = append(app.Jobs, chatAIJob{ID: got.job, Model: model, Build: pay.build(), At: time.Now().UTC()})
			app.Jobs = app.Jobs[max(0, len(app.Jobs)-100):]
			return nil
		}); err != nil {
			a.s.logf("keeping a video's number: %v", err)
		}
	case got.used():
		defer release()
		if use.USD == 0 {
			in, out := chatModelPrice(r.Context(), model)
			use.USD = float64(use.In)*in + float64(use.Out)*out
		}
		pay.spent(config, use)
	case got.ID != "":
		// Sound has no words to say its cost in, and a stream may have been
		// cut off: OpenRouter knows, a little later.
		a.all.Go(func() {
			defer release()
			if in, out, usd, ok := chatGeneration(config, got.ID); ok {
				use.In, use.Out, use.USD = in, out, usd
			} else {
				use.USD = about
			}
			pay.spent(config, use)
		})
	default:
		release()
	}
}

// chatAIGot is what a call brought: what it used, or the number of a video.
type chatAIGot struct {
	modelCall
	job string
}

// askAI makes a call that costs money, and passes the answer on.
func (a *chatApps) askAI(w http.ResponseWriter, r *http.Request, path string, body []byte, secret string, stream bool) (got chatAIGot) {
	// What isn't streamed is paid for when it is asked: hi hears it to its
	// end, also when nobody waits for it any more, and so knows the cost.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), chatAILasts)
	defer cancel()
	if stream {
		defer context.AfterFunc(r.Context(), cancel)()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, chatOpenRouterURL()+path, bytes.NewReader(body))
	if err != nil {
		chatAIRefuse(w, path, http.StatusBadGateway, errors.New("the call can't be made"))
		return got
	}
	request.Header.Set("Content-Type", "application/json")
	for _, name := range []string{"Accept", "Anthropic-Version", "Anthropic-Beta"} {
		if value := r.Header.Get(name); value != "" {
			request.Header.Set(name, value)
		}
	}
	request.Header.Set("Authorization", "Bearer "+secret)
	response, err := chatHTTP.Do(request)
	if err != nil {
		chatAIRefuse(w, path, http.StatusBadGateway, errors.New("OpenRouter can't be reached now"))
		return got
	}
	if response.StatusCode == http.StatusUnauthorized {
		response.Body.Close()
		chatAIRefuse(w, path, http.StatusServiceUnavailable, errors.New("OpenRouter refuses Chat's key: tell the IT team"))
		return got
	}
	chatAIHeads(w, response)
	var kept bytes.Buffer // a video's first answer is short
	reader := &appCostReader{body: response.Body, seed: modelCall{Via: "openrouter"}, call: func(call modelCall) { got.modelCall = call }}
	there, buffer, control := true, make([]byte, 32<<10), http.NewResponseController(w)
	for {
		n, err := reader.Read(buffer)
		if path == "/videos" && kept.Len() < 1<<20 {
			kept.Write(buffer[:n])
		}
		if n > 0 && there {
			if _, err := w.Write(buffer[:n]); err != nil {
				there = false
			} else {
				control.Flush()
			}
		}
		if err != nil || !there && stream {
			break
		}
	}
	reader.Close()
	if response.StatusCode >= 300 {
		return chatAIGot{}
	}
	if path == "/videos" {
		var job struct {
			ID string `json:"id"`
		}
		json.Unmarshal(kept.Bytes(), &job)
		return chatAIGot{job: job.ID}
	}
	if got.ID == "" {
		got.ID = firstNonEmpty(reader.got.ID, response.Header.Get("X-Generation-Id"))
	}
	return got
}

// passAI passes on what costs nothing: a list, or how a video stands.
func (a *chatApps) passAI(w http.ResponseWriter, r *http.Request, path string, body io.Reader, secret string) {
	request, err := http.NewRequestWithContext(r.Context(), http.MethodGet, chatOpenRouterURL()+strings.TrimSuffix(path, "?"), body)
	if err != nil {
		chatAIRefuse(w, path, http.StatusBadRequest, errors.New("the call can't be read"))
		return
	}
	if secret != "" {
		request.Header.Set("Authorization", "Bearer "+secret)
	}
	response, err := chatHTTP.Do(request)
	if err != nil {
		chatAIRefuse(w, path, http.StatusBadGateway, errors.New("OpenRouter can't be reached now"))
		return
	}
	defer response.Body.Close()
	chatAIHeads(w, response)
	io.Copy(w, response.Body)
}

func chatAIHeads(w http.ResponseWriter, response *http.Response) {
	for _, name := range []string{"Content-Type", "Retry-After"} {
		if value := response.Header.Get(name); value != "" {
			w.Header().Set(name, value)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(response.StatusCode)
}

// ---------------------------------------------------------------------------
// the app itself, while it is used

// chatAppAIDoor is the AI of one app that is up.
type chatAppAIDoor struct {
	a          *chatApps
	person, id string
	places     chan struct{}

	mu   sync.Mutex
	held float64
}

func (a *chatApps) aiDoor(app chatApp) *chatAppAIDoor {
	return &chatAppAIDoor{a: a, person: app.Person, id: app.ID, places: make(chan struct{}, chatAIAtOnce)}
}

func (d *chatAppAIDoor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.a.serveAI(w, r, strings.TrimPrefix(r.URL.Path, "/api/v1"), d)
}

func (d *chatAppAIDoor) place() chan struct{} { return d.places }
func (d *chatAppAIDoor) build() int           { return 0 }

func (d *chatAppAIDoor) now(config chatConfig) (chatApp, int, error) {
	app, ok := loadChatApp(d.person, d.id)
	if !ok {
		return app, http.StatusForbidden, errChatAppGone
	}
	if err := app.left(); err != nil {
		return app, http.StatusForbidden, err
	}
	if problem := chatAIProblem(config); problem != "" {
		return app, http.StatusForbidden, errors.New(problem)
	}
	switch {
	case app.AI != nil && app.AI.On:
		return app, 0, nil
	case app.AI != nil && app.AI.No:
		return app, http.StatusForbidden, errors.New("AI is off in this app. Whoever it belongs to can turn it on in Chat, in the app's menu")
	case app.AI == nil:
		changeChatApp(d.person, d.id, func(app *chatApp) error {
			app.wantAI(&chatAIAsk{Why: "it tried to use an AI model"}, "app")
			return nil
		})
	}
	return app, http.StatusForbidden, errors.New("AI isn't allowed in this app yet. Whoever it belongs to is asked in Chat")
}

func (d *chatAppAIDoor) hold(config chatConfig, app chatApp, about float64) (func(), int, error) {
	now, most := time.Now(), app.aiMost(config)
	spent := chatAppSpent(d.id, now)
	waits := 0.0
	for _, job := range app.Jobs {
		if !job.Done && job.Build == 0 {
			waits += chatVideoAbout
		}
	}
	d.mu.Lock()
	over := spent+d.held+waits >= most
	if !over {
		d.held += about
	}
	d.mu.Unlock()
	if over {
		if spent >= most {
			d.a.tellAI(config, app, spent, most, now)
			return nil, http.StatusPaymentRequired, fmt.Errorf("The AI in %s has used its %s for this month. It works again on %s, or when whoever the app belongs to raises its limit in Chat", app.Name, formatDollars(most), chatNextMonth(now))
		}
		return nil, http.StatusTooManyRequests, errors.New("what the AI of this app does now may use up its month: wait until it is done")
	}
	back := func() {
		d.mu.Lock()
		d.held -= about
		d.mu.Unlock()
	}
	free, err := chatHoldIn(config, d.person, nil, false, about, 0, now)
	if err != nil {
		back()
		d.a.tellAIOff(config, app, err, now)
		return nil, http.StatusPaymentRequired, fmt.Errorf("The AI in %s is off: the limit in Chat for this month is reached. It works again on %s, or when an admin raises the limit", app.Name, chatNextMonth(now))
	}
	return sync.OnceFunc(func() { back(); free() }), 0, nil
}

func (d *chatAppAIDoor) spent(config chatConfig, use chatUse) {
	if app, ok := loadChatApp(d.person, d.id); ok {
		d.a.countAI(config, app, use)
	}
}

// countAI counts what an app's AI used, and tells its person when the app, or
// they themselves, come near a limit.
func (a *chatApps) countAI(config chatConfig, app chatApp, use chatUse) {
	now := time.Now()
	use.Person, use.For, use.App, use.Chat = app.Person, chatForApp, chatAppMark(app.ID), app.Chat
	news, err := chatNote(config, use, now)
	if err != nil {
		a.s.logf("noting what an app's AI cost: %v", err)
	}
	a.tell(func() { a.s.tellNews(news) })
	a.tellAI(config, app, chatAppSpent(app.ID, now), app.aiMost(config), now)
}

// tell tells somebody in Slack, which may be slow.
func (a *chatApps) tell(work func()) { a.all.Go(work) }

// tellAI says that an app's AI is near its limit, or at it: in its chat and
// in Slack, each once for a limit in a month.
func (a *chatApps) tellAI(config chatConfig, app chatApp, spent, most float64, now time.Time) {
	stop := spent >= most
	if !stop && spent < chatAIWarnAt*most {
		return
	}
	text := fmt.Sprintf("The AI in %s has used %s of its %s this month. At %s it stops until %s.", app.Name, formatDollars(spent), formatDollars(most), formatDollars(most), chatNextMonth(now))
	if stop {
		text = fmt.Sprintf("The AI in %s has used its %s for this month, and is off until %s, or until you raise its limit. The rest of the app works.", app.Name, formatDollars(most), chatNextMonth(now))
	}
	a.notice(config, app, chatNotice{Key: fmt.Sprintf("%s ai %s %v %.2f", chatMonth(now), app.ID, stop, most), About: "ai", Stop: stop, Text: text}, true)
}

// tellAIOff says that an app's AI stands still for a limit that isn't its
// own. Their own one a person heard of in Slack already.
func (a *chatApps) tellAIOff(config chatConfig, app chatApp, err error, now time.Time) {
	var over chatOverError
	errors.As(err, &over)
	a.notice(config, app, chatNotice{Key: fmt.Sprintf("%s ai %s off", chatMonth(now), app.ID), Stop: true,
		Text: fmt.Sprintf("The AI in %s is off now. %s", app.Name, err)}, over.all)
}

// notice puts a box in an app's chat, and says the same in Slack.
func (a *chatApps) notice(config chatConfig, app chatApp, n chatNotice, slack bool) {
	n.Chat, n.App = app.Chat, app.ID
	fresh, err := chatAddNotice(app.Person, n)
	if err != nil {
		a.s.logf("telling someone in the chat of a limit: %v", err)
	}
	person, ok := loadChatPerson(app.Person)
	if !fresh || !slack || !ok || person.slackID() == "" {
		return
	}
	a.tell(func() {
		if err := chatTell(person.slackID(), n.Text+" "+chatURL(config)+"c/"+app.Chat); err != nil {
			a.s.logf("telling someone of a limit: %v", err)
		}
	})
}

// tendVideos asks what the videos cost that are being made.
func (a *chatApps) tendVideos(ctx context.Context, config chatConfig) {
	for _, app := range chatAppsOf("") {
		for _, job := range app.Jobs {
			if job.Done || ctx.Err() != nil {
				continue
			}
			usd, done := chatVideoCost(ctx, config, job.ID)
			if !done && time.Since(job.At) < chatVideoLasts {
				continue
			}
			first := false
			now, err := changeChatApp(app.Person, app.ID, func(app *chatApp) error {
				for i := range app.Jobs {
					if app.Jobs[i].ID == job.ID && !app.Jobs[i].Done {
						app.Jobs[i].Done, first = true, true
					}
				}
				return nil
			})
			if err != nil || !first {
				continue
			}
			if !done {
				usd = chatVideoAbout // nobody says it: about that
			}
			use := chatUse{Model: job.Model, USD: usd}
			if job.Build == 0 {
				a.countAI(config, now, use)
				continue
			}
			a.countMade(config, now, job.Build, use)
		}
	}
}

// chatVideoCost is what a video cost, when it is done or failed; tests
// replace it.
var chatVideoCost = func(ctx context.Context, config chatConfig, id string) (usd float64, done bool) {
	key, err := chatOpenRouterKey(config)
	if err != nil {
		return 0, false
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, chatOpenRouterURL()+"/videos/"+url.PathEscape(id), nil)
	if err != nil {
		return 0, false
	}
	request.Header.Set("Authorization", "Bearer "+key)
	response, err := chatHTTP.Do(request)
	if err != nil {
		return 0, false
	}
	defer response.Body.Close()
	var got struct {
		Status string `json:"status"`
		Usage  *struct {
			Cost float64 `json:"cost"`
		} `json:"usage"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&got) != nil || response.StatusCode != http.StatusOK {
		return 0, false
	}
	if got.Usage != nil && got.Usage.Cost > 0 {
		return got.Usage.Cost, true
	}
	return 0, slices.Contains([]string{"failed", "cancelled", "expired"}, got.Status)
}

// ---------------------------------------------------------------------------
// the coder, while it builds

// chatMaker is the AI a coder makes something with, once, for the app to
// keep. It is a part of the build: its limit counts, and its card shows it.
type chatMaker struct{ g *chatGate }

func (m chatMaker) place() chan struct{} { return m.g.places }
func (m chatMaker) build() int           { return m.g.build }

func (m chatMaker) now(config chatConfig) (chatApp, int, error) {
	app, ok := loadChatApp(m.g.person, m.g.app)
	if !ok {
		return app, http.StatusForbidden, errChatAppGone
	}
	if problem := chatAIProblem(config); problem != "" {
		return app, http.StatusForbidden, errors.New(problem)
	}
	return app, 0, nil
}

func (m chatMaker) hold(config chatConfig, _ chatApp, about float64) (func(), int, error) {
	// The person's month: the coder goes on without it when a plan pays for
	// the coder itself.
	if err := chatMayCall(config, m.g.person, false, time.Now()); err != nil {
		return nil, http.StatusPaymentRequired, err
	}
	release, why := m.g.hold(config, about)
	if why != "" {
		return nil, map[bool]int{true: http.StatusTooManyRequests, false: http.StatusPaymentRequired}[why == errChatBusy.Error()], errors.New(why)
	}
	return release, 0, nil
}

func (m chatMaker) spent(config chatConfig, use chatUse) {
	m.g.add(config, use, true)
}

// countMade counts a video of a build that may have ended since.
func (a *chatApps) countMade(config chatConfig, app chatApp, n int, use chatUse) {
	use.Person, use.For, use.Chat = app.Person, chatForBuild, app.Chat
	news, err := chatNote(config, use, time.Now())
	if err != nil {
		a.s.logf("noting what a build's video cost: %v", err)
	}
	a.tell(func() { a.s.tellNews(news) })
	if b := a.builder(app.ID); b != nil && b.n == n && b.gate != nil {
		b.gate.mu.Lock()
		b.gate.spent += use.USD
		b.gate.mu.Unlock()
	}
	changeChatApp(app.Person, app.ID, func(app *chatApp) error {
		if b := app.buildN(n); b != nil {
			b.USD += use.USD
			b.Made += use.USD
		}
		return nil
	})
}
