package cli

// Calls to an endpoint (hi_model_endpoints.md, release 2, sections 3 and
// 4). The app's models proxy sends a call whose model is
// "<endpoint>/<model>" to that endpoint, with its key, as OpenAI's chat
// API. A queue for each endpoint, shared by every app on the machine
// (a lock file for each of its at-once slots), keeps to its limit, and the
// page reader's pages take a free slot before the apps' own calls. When
// the endpoint is down, the call goes to the OpenRouter model it is: the
// Pages part's own, for a page.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

const (
	// endpointDownFor is how long calls go straight to OpenRouter after
	// the endpoint failed; then hi tries it again.
	endpointDownFor = 2 * time.Minute
	// endpointTellAfter is how long the endpoint fails every try, no call
	// going well between, before the server's ops channel hears of it;
	// endpointStillDown how close two failures are to count as one outage.
	endpointTellAfter = 10 * time.Minute
	endpointStillDown = 30 * time.Minute
	// endpointNoAnswer: a call with no answer this long counts as down.
	// The farm queues calls beyond its slots: a call that waits is
	// slower, not failed.
	endpointNoAnswer = 10 * time.Minute
	endpointTimeout  = 30 * time.Minute
	// endpointHeader says on the answer where the call ran: the
	// endpoint's name, or openrouter.
	endpointHeader = "X-Hi-Via"
)

// endpointRetryWaits are the waits before trying a 5xx again; tests
// shorten them.
var endpointRetryWaits = []time.Duration{5 * time.Second, 20 * time.Second}

// endpointPoll is how often a call waiting for a slot looks again.
var endpointPoll = 150 * time.Millisecond

// endpointHTTP sends the calls: straight to the endpoint (it is on the
// org's network, never through a proxy), and a call with no answer in 10
// minutes is down. Tests replace it.
var endpointHTTP = &http.Client{Timeout: endpointTimeout, Transport: &http.Transport{
	DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	ResponseHeaderTimeout: endpointNoAnswer,
	MaxIdleConnsPerHost:   endpointAtOnceMax,
	// Before the server closes it: uvicorn (a LiteLLM gateway, vLLM)
	// closes an idle connection after 5 seconds, and a call sent on it as
	// it closes is lost (EOF). endpointSend sends such a call again.
	IdleConnTimeout: 3 * time.Second,
}}

// endpointStateRoot is where this machine keeps each endpoint's slots and
// state; tests replace it.
var endpointStateRoot = func() string {
	base, err := xdgState()
	if err != nil {
		return filepath.Join(os.TempDir(), "hi-endpoints")
	}
	return filepath.Join(base, "hi", "endpoints")
}

func endpointStateDir(name string) string { return filepath.Join(endpointStateRoot(), name) }

// endpointState is how an endpoint is doing, as this machine saw it.
type endpointState struct {
	DownUntil time.Time `json:"down_until,omitzero"`
	// DownSince is the first failure of an outage: every try failed since.
	DownSince time.Time `json:"down_since,omitzero"`
	LastDown  time.Time `json:"last_down,omitzero"`
	Back      time.Time `json:"back,omitzero"`
	Error     string    `json:"error,omitempty"`
	// KeyRefused is when the endpoint last refused the key: a 401 or 403
	// fails the call, and the admin page says so.
	KeyRefused time.Time `json:"key_refused,omitzero"`
	// PageSeconds is how long a page took, on average over the last ones
	// read here; Pages how many were.
	PageSeconds float64 `json:"page_seconds,omitempty"`
	Pages       int     `json:"pages,omitempty"`
	// Told is what the server's ops channel heard last: down or up.
	Told string `json:"told,omitempty"`
}

func loadEndpointState(name string) endpointState {
	var state endpointState
	readJSONFile(filepath.Join(endpointStateDir(name), "state.json"), &state)
	return state
}

// updateEndpointState changes the state under its lock, for every app's
// process on the machine.
func updateEndpointState(name string, change func(*endpointState)) endpointState {
	dir := endpointStateDir(name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return endpointState{}
	}
	unlock, err := lockFile(filepath.Join(dir, "state.lock"))
	if err != nil {
		return endpointState{}
	}
	defer unlock()
	state := loadEndpointState(name)
	change(&state)
	writeJSONFile(filepath.Join(dir, "state.json"), state, 0o600)
	return state
}

// endpointMarkDown marks the endpoint down for endpointDownFor; calls
// go to OpenRouter meanwhile. The server's ops channel hears it once, when
// every try has failed for endpointTellAfter: an outage that ends sooner
// (a call that goes well) shows on the admin page only.
func endpointMarkDown(e serverEndpoint, reason string, now time.Time) {
	tell, since := false, time.Time{}
	updateEndpointState(e.Name, func(s *endpointState) {
		still := !s.LastDown.IsZero() && s.LastDown.After(s.Back) && now.Sub(s.LastDown) < endpointStillDown
		if !still || s.DownSince.IsZero() {
			s.DownSince = now
		}
		s.DownUntil, s.LastDown, s.Error = now.Add(endpointDownFor), now, clipRunes(reason, 300)
		if now.Sub(s.DownSince) >= endpointTellAfter && s.Told != "down" {
			s.Told, tell, since = "down", true, s.DownSince
		}
	})
	if tell {
		endpointTell(fmt.Sprintf("The endpoint %s has been down since %s UTC: %s. hi sends its calls to OpenRouter, and tries %s again every %d minutes.",
			e.Name, since.UTC().Format("15:04"), clipRunes(reason, 200), e.Name, int(endpointDownFor.Minutes())))
	}
}

// endpointMarkUp notes a call that went well: after an outage, the
// server's ops channel hears it is back, once.
func endpointMarkUp(e serverEndpoint, now time.Time) {
	if state := loadEndpointState(e.Name); state.Told != "down" && !state.LastDown.After(state.Back) {
		return
	}
	tell := false
	updateEndpointState(e.Name, func(s *endpointState) {
		if s.Told == "down" {
			s.Told, tell = "up", true
		}
		if s.LastDown.After(s.Back) {
			s.Back, s.DownUntil, s.DownSince, s.Error = now, time.Time{}, time.Time{}, ""
		}
	})
	if tell {
		endpointTell(fmt.Sprintf("The endpoint %s is back. hi sends its calls there again.", e.Name))
	}
}

// endpointNotePage keeps how long a page took, for the estimate.
func endpointNotePage(e serverEndpoint, seconds float64) {
	updateEndpointState(e.Name, func(s *endpointState) {
		if s.Pages == 0 || s.PageSeconds == 0 {
			s.PageSeconds = seconds
		} else {
			s.PageSeconds = s.PageSeconds*0.9 + seconds*0.1
		}
		s.Pages++
	})
}

// endpointTell posts in the server's ops channel, where its admins are;
// tests replace it.
var endpointTell = func(text string) {
	dir := adminOrgDir()
	if dir == "" {
		return
	}
	config, err := loadSlackConfig(dir)
	if err != nil || config == nil || config.Off || config.BotToken == "" || config.Channel == "" {
		return
	}
	if _, err := adminPostLine(config.BotToken, config.Channel, "", text); err != nil {
		fmt.Fprintf(os.Stderr, "hi: telling the ops channel about an endpoint: %v\n", err)
	}
}

// ---------------------------------------------------------------------------
// the queue

func endpointSlotsDir(e serverEndpoint) string {
	return filepath.Join(endpointStateDir(e.Name), "slots")
}

// endpointAcquire waits for one of the endpoint's slots on this machine,
// for a page or an app's call.
// A page holds the waiting lock, shared, while it waits; an app's call
// takes a slot only while no page waits.
func endpointAcquire(ctx context.Context, e serverEndpoint, page bool) (func(), error) {
	if page {
		return endpointAcquireFor(ctx, e, endpointForPage)
	}
	return endpointAcquireFor(ctx, e, endpointForApp)
}

// Who takes a slot. Pages and apps leave the last ones, which are the
// chat's, alone: people wait for its answers (hi_chat.md). The chat takes
// its own first, and any other that is free.
const (
	endpointForApp = iota
	endpointForPage
	endpointForChat
)

// endpointChatSlots is how many of an endpoint's slots are kept for the
// chat: none while this machine has no chat, or the endpoint too few.
var endpointChatSlots = func(e serverEndpoint) int {
	if e.atOnce() < 4 || !chatOn() {
		return 0
	}
	return 2
}

func endpointAcquireFor(ctx context.Context, e serverEndpoint, who int) (func(), error) {
	page := who == endpointForPage
	dir := endpointSlotsDir(e)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	waiting := filepath.Join(dir, "pages-waiting.lock")
	if page {
		if file, err := os.OpenFile(waiting, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
			if syscall.Flock(int(file.Fd()), syscall.LOCK_SH) == nil {
				defer syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
			}
			defer file.Close()
		}
	}
	for {
		if who != endpointForApp || !endpointPagesWait(waiting) {
			slots := e.atOnce()
			if who != endpointForChat {
				slots -= endpointChatSlots(e)
			}
			for i := range slots {
				n := i
				if who == endpointForChat {
					n = slots - 1 - i
				}
				file, err := os.OpenFile(filepath.Join(dir, strconv.Itoa(n)+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
				if err != nil {
					continue
				}
				if syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
					return func() {
						syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
						file.Close()
					}, nil
				}
				file.Close()
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(endpointPoll + time.Duration(rand.Int64N(int64(endpointPoll)))):
		}
	}
}

// endpointPagesWait says whether a page waits for a slot: it holds the
// waiting lock, shared, so it can't be taken whole.
func endpointPagesWait(path string) bool {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return false
	}
	defer file.Close()
	if syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return true
	}
	syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	return false
}

// endpointInUse is how many of the endpoint's slots calls hold now.
func endpointInUse(e serverEndpoint) int {
	n := 0
	for i := range e.atOnce() {
		file, err := os.OpenFile(filepath.Join(endpointSlotsDir(e), strconv.Itoa(i)+".lock"), os.O_RDWR, 0o600)
		if err != nil {
			continue
		}
		if syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
			n++
		} else {
			syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		}
		file.Close()
	}
	return n
}

// ---------------------------------------------------------------------------
// the request

// endpointThinking puts thinking in a request as an endpoint takes it:
// reasoning.effort (a LiteLLM gateway refuses reasoning_effort), and for
// none, chat_template_kwargs.enable_thinking false as well.
func endpointThinking(ask map[string]any, thinking string) {
	switch thinking {
	case "":
	case "none":
		ask["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
	default:
		ask["reasoning"] = map[string]string{"effort": thinking}
	}
}

// endpointOpenRouterOnly are the fields only OpenRouter takes.
var endpointOpenRouterOnly = []string{"provider", "usage", "transforms", "route", "models", "plugins"}

// endpointRequest is a call's body for the endpoint: its own name for the
// model, thinking as it takes it, and nothing only OpenRouter takes.
func endpointRequest(fields map[string]json.RawMessage, id string) []byte {
	out := maps.Clone(fields)
	out["model"], _ = json.Marshal(id)
	for _, field := range endpointOpenRouterOnly {
		delete(out, field)
	}
	effort := ""
	if raw, ok := out["reasoning_effort"]; ok {
		json.Unmarshal(raw, &effort)
		delete(out, "reasoning_effort")
	}
	if raw, ok := out["reasoning"]; ok {
		var asked struct {
			Effort  string `json:"effort"`
			Enabled *bool  `json:"enabled"`
		}
		json.Unmarshal(raw, &asked)
		effort = firstNonEmpty(asked.Effort, effort)
		if asked.Enabled != nil && !*asked.Enabled {
			effort = "none"
		}
		delete(out, "reasoning")
	}
	switch effort {
	case "":
	case "none":
		kwargs := map[string]any{}
		if raw, ok := out["chat_template_kwargs"]; ok {
			json.Unmarshal(raw, &kwargs)
		}
		kwargs["enable_thinking"] = false
		out["chat_template_kwargs"], _ = json.Marshal(kwargs)
	default:
		out["reasoning"], _ = json.Marshal(map[string]string{"effort": effort})
	}
	body, _ := json.Marshal(out)
	return body
}

// endpointFallback is the OpenRouter model a call goes to when the
// endpoint is down: the Pages part's model and provider for a page the
// part reads there, else the model the endpoint's model is.
func endpointFallback(models serverModels, ref string, m serverEndpointModel, page bool) (model, provider string) {
	if page && models.Pages.On == ref {
		return models.Pages.Model, models.Pages.Provider
	}
	return m.Is, ""
}

// endpointServe sends a call for "<endpoint>/<model>" to the endpoint,
// or, when it is down, through openRouter to its fallback. It says false,
// with the request as it came, for any other call.
func endpointServe(w http.ResponseWriter, r *http.Request, team, slot string, openRouter http.HandlerFunc) bool {
	if r.Method != http.MethodPost || r.URL.Path != "/api/v1/chat/completions" || r.Body == nil {
		return false
	}
	models := loadServerModels()
	if len(models.Endpoints) == 0 {
		return false
	}
	body, whole, err := boxReadBody(r, boxRewriteBodyMax)
	if !whole {
		return false // too large to read: not a call hi routes
	}
	restore := func(data []byte) {
		r.Body = io.NopCloser(bytes.NewReader(data))
		r.ContentLength = int64(len(data))
		r.Header.Set("Content-Length", strconv.Itoa(len(data)))
	}
	restore(body)
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(body, &fields) != nil {
		return false
	}
	var ref string
	json.Unmarshal(fields["model"], &ref)
	e, m, ok := serverEndpointModelRef(models, ref)
	if !ok {
		return false
	}
	page := slot == knowledgeSlot
	fallback := func(reason string) {
		model, provider := endpointFallback(models, ref, m, page)
		if model == "" {
			appModelsRefuseStatus(w, http.StatusBadGateway, fmt.Sprintf("hi: %s is down (%s), and %s names no OpenRouter model to use instead (Server → Models).", e.Name, reason, ref))
			return
		}
		out := maps.Clone(fields)
		out["model"], _ = json.Marshal(model)
		if provider != "" {
			out["provider"], _ = json.Marshal(map[string]any{"only": []string{provider}, "allow_fallbacks": false, "require_parameters": true})
		}
		data, _ := json.Marshal(out)
		restore(data)
		w.Header().Set(endpointHeader, "openrouter")
		openRouter(w, r)
	}
	now := time.Now()
	if state := loadEndpointState(e.Name); state.DownUntil.After(now) {
		fallback("down since " + state.LastDown.Local().Format("15:04"))
		return true
	}
	key, err := e.key()
	if err != nil {
		appModelsRefuseStatus(w, http.StatusBadGateway, fmt.Sprintf("hi: the endpoint %s has no key: %v (Vault → Shared keys).", e.Name, err))
		return true
	}
	release, err := endpointAcquire(r.Context(), e, page)
	if err != nil {
		return true // the caller left
	}
	start := time.Now()
	response, reason := endpointSend(r.Context(), e, key, endpointRequest(fields, m.ID))
	if response == nil {
		release()
		if r.Context().Err() != nil {
			return true
		}
		endpointMarkDown(e, reason, time.Now())
		fallback(reason)
		return true
	}
	defer release()
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		updateEndpointState(e.Name, func(s *endpointState) { s.KeyRefused = time.Now() })
	}
	for name, values := range response.Header {
		if name == "Content-Length" || name == "Connection" || name == "Transfer-Encoding" {
			continue
		}
		w.Header()[name] = values
	}
	w.Header().Set(endpointHeader, e.Name)
	w.WriteHeader(response.StatusCode)
	reader := &appCostReader{body: response.Body, seed: modelCall{Who: slot, Via: e.Name},
		call: func(call modelCall) {
			call.Model, call.USD = ref, 0
			appRecordModelCall(team, call)
		}}
	endpointCopy(w, reader)
	reader.Close()
	if response.StatusCode == http.StatusOK {
		endpointMarkUp(e, time.Now())
		if page {
			endpointNotePage(e, time.Since(start).Seconds())
		}
	}
	return true
}

// endpointSend sends the call, with its 5xx tried again twice: the
// answer, or nil and why the endpoint is down.
func endpointSend(ctx context.Context, e serverEndpoint, key string, body []byte) (*http.Response, string) {
	reason, lostOnce := "", false
	for attempt := 0; ; attempt++ {
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, e.URL+"/chat/completions", bytes.NewReader(body))
		if err != nil {
			return nil, err.Error()
		}
		request.Header.Set("Authorization", "Bearer "+key)
		request.Header.Set("Content-Type", "application/json")
		response, err := endpointHTTP.Do(request)
		switch {
		case err != nil:
			var timeout interface{ Timeout() bool }
			if errors.As(err, &timeout) && timeout.Timeout() {
				return nil, "no answer in " + endpointNoAnswer.String()
			}
			words := endpointErrorWords(err)
			// A connection lost before the answer (EOF, reset), as when
			// the server closed it idle as the call went out: once more at
			// once, on a new one. Refused or unknown isn't sent again.
			if !lostOnce && !endpointUnreachable(err) && ctx.Err() == nil {
				lostOnce, attempt = true, attempt-1
				continue
			}
			return nil, words
		case response.StatusCode >= 500:
			data, _ := io.ReadAll(io.LimitReader(response.Body, 2048))
			response.Body.Close()
			reason = fmt.Sprintf("it answered %d: %s", response.StatusCode, clipRunes(qFirstLine(string(data), ""), 120))
		default:
			return response, ""
		}
		if attempt >= len(endpointRetryWaits) {
			return nil, reason
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err().Error()
		case <-time.After(endpointRetryWaits[attempt]):
		}
	}
}

// endpointUnreachable says the call never reached the server: its name
// doesn't resolve, or it refuses connections.
func endpointUnreachable(err error) bool {
	var dns *net.DNSError
	var op *net.OpError
	return errors.As(err, &dns) || errors.As(err, &op) && op.Op == "dial"
}

// endpointErrorWords says a connection's failure in a few words.
func endpointErrorWords(err error) string {
	var dns *net.DNSError
	var op *net.OpError
	switch {
	case errors.As(err, &dns):
		return "its name doesn't resolve"
	case errors.As(err, &op) && op.Op == "dial":
		return "it refuses connections"
	}
	return clipRunes(err.Error(), 160)
}

// endpointCopy passes an answer on as it comes, a streamed one included.
func endpointCopy(w http.ResponseWriter, body io.Reader) {
	flusher, _ := w.(http.Flusher)
	buffer := make([]byte, 32<<10)
	for {
		n, err := body.Read(buffer)
		if n > 0 {
			if _, werr := w.Write(buffer[:n]); werr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

// ---------------------------------------------------------------------------
// the estimate

// endpointPageGuess is a page's seconds before any was read here: about
// what the farm took with its crawler busy (hi_model_endpoints.md).
const endpointPageGuess = 25.0

// knowledgeOnEndpoint says whether the page reader reads on an endpoint
// now (it is the Pages part's, and not down), and about how many minutes
// pages take there, at its measured seconds a page and its at-once.
func knowledgeOnEndpoint(reader knowledgeReader, pages int) (string, int, bool) {
	if reader.On == "" {
		return "", 0, false
	}
	e, m, ok := serverEndpointModelRef(loadServerModels(), reader.On)
	if !ok {
		return "", 0, false
	}
	state := loadEndpointState(e.Name)
	if state.DownUntil.After(time.Now()) {
		return "", 0, false
	}
	seconds := state.PageSeconds
	if seconds <= 0 {
		seconds = max(m.Seconds, endpointPageGuess)
	}
	minutes := int(float64(pages)*seconds/float64(e.atOnce())/60 + 0.999)
	return e.Name, max(minutes, 1), true
}

// endpointMinutesWords is "about N minutes", or hours past two.
func endpointMinutesWords(minutes int) string {
	switch {
	case minutes <= 1:
		return "about a minute"
	case minutes < 120:
		return fmt.Sprintf("about %d minutes", minutes)
	}
	return fmt.Sprintf("about %d hours", (minutes+30)/60)
}

// ---------------------------------------------------------------------------
// the models list

// endpointModelEntries are the endpoints' models that answered Test, as
// OpenRouter lists models, each with its limits in its description, for
// GET $OPENROUTER_BASE_URL/models.
func endpointModelEntries(models serverModels) []any {
	entries := []any{}
	for _, e := range models.Endpoints {
		for _, m := range e.Models {
			if !m.Pictures && m.Problem != endpointNoPictures {
				continue // not tested, or it failed
			}
			reads, inputs := "text and pictures", []string{"text", "image"}
			if !m.Pictures {
				reads, inputs = "text only", []string{"text"}
			}
			fallback := fmt.Sprintf("When %s is down, calls go to %s on OpenRouter, at its price.", e.Name, m.Is)
			if m.Is == "" {
				fallback = fmt.Sprintf("When %s is down, calls fail.", e.Name)
			}
			entries = append(entries, map[string]any{
				"id":   e.Name + "/" + m.ID,
				"name": m.ID + " on " + e.Name + ", the org's own",
				"description": fmt.Sprintf("The org's own model server %s, at no cost. It reads %s; not sound or video. Other apps and a crawler share it, so it is slower when busy. "+
					"This machine sends it at most %d calls at once, and the pages hi reads go first. %s Good for bulk work: extracting fields, sorting and summing up text.",
					e.Name, reads, e.atOnce(), fallback),
				"pricing":      map[string]string{"prompt": "0", "completion": "0"},
				"architecture": map[string]any{"input_modalities": inputs, "output_modalities": []string{"text"}},
				"hi_endpoint":  map[string]any{"endpoint": e.Name, "at_once": e.atOnce(), "fallback": m.Is, "shared": true},
			})
		}
	}
	return entries
}

// endpointServeModels answers GET /api/v1/models with the endpoints'
// models first, then OpenRouter's (none for a box that reaches only the
// endpoints). It says false when there is nothing of the endpoints'.
func endpointServeModels(w http.ResponseWriter, r *http.Request, openRouter http.HandlerFunc, only bool) bool {
	if r.Method != http.MethodGet || r.URL.Path != "/api/v1/models" {
		return false
	}
	entries := endpointModelEntries(loadServerModels())
	if len(entries) == 0 && !only {
		return false
	}
	list := struct {
		Data []any `json:"data"`
	}{Data: entries}
	if !only {
		answer := &appMemoryWriter{header: http.Header{}}
		openRouter(answer, r)
		var theirs struct {
			Data []any `json:"data"`
		}
		if answer.status != http.StatusOK || json.Unmarshal(answer.body.Bytes(), &theirs) != nil {
			maps.Copy(w.Header(), answer.header)
			w.WriteHeader(max(answer.status, http.StatusOK))
			w.Write(answer.body.Bytes())
			return true
		}
		list.Data = append(list.Data, theirs.Data...)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(list)
	return true
}
