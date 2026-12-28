package cli

// A team member's calls to its subscription fall back to OpenRouter when
// the subscription refuses them (docs/specs/approved/hi_app_subscriptions.md).
// Claude Code has no fallback of its own, so the member's proxy resends the
// same call to OpenRouter's Anthropic-compatible endpoint, with the model's
// OpenRouter name and the team's OpenRouter key, and keeps to OpenRouter
// for a while before it tries the subscription again. Each fallback is
// written to the team's events file, from which the team's server tells
// the channel, once per role.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// boxFallbackEnv names the .env files with the OpenRouter key, the
	// first with a key winning; set, the proxy falls back.
	boxFallbackEnv = "HI_BOX_FALLBACK"
	// boxFallbackModelEnv is a member's own fallback model, for every
	// call; unset, each call's model gets its OpenRouter name.
	boxFallbackModelEnv = "HI_BOX_FALLBACK_MODEL"
	boxRoleEnv          = "HI_BOX_ROLE"
	// boxEventsEnv is the file the proxy writes fallbacks and their spend
	// to, in the team's run folder.
	boxEventsEnv = "HI_BOX_EVENTS"
	// boxFallbackFor is how long the proxy keeps to OpenRouter after the
	// subscription refused, before it tries the subscription again.
	boxFallbackFor = 15 * time.Minute
)

type boxFallback struct {
	// kind is the subscription: claude (Anthropic's Messages API) or
	// chatgpt (the Responses API).
	kind                                string
	keys, model, role, events, upstream string
	log                                 *boxNetworkLog
	// transport reaches upstream; nil is the network.
	transport http.RoundTripper
	// pays says there is no subscription: OpenRouter is asked first.
	pays bool

	mu    sync.Mutex
	until time.Time
	now   func() time.Time // tests set it
	// usage is the last usage line written, and when: a new one only when
	// it changes, or after boxUsageEvery (hi_app_signin_health.md).
	usage   string
	usageAt time.Time
}

// boxUsageEvery is how often the proxy writes the plan's usage again when
// it hasn't changed, so the app's service knows it's current.
const boxUsageEvery = 30 * time.Minute

// boxPlanUsage reads what a subscription's answer says of its plan's
// limits: Claude's anthropic-ratelimit-unified-* headers, ChatGPT's
// x-codex-primary-* and -secondary-*. status is allowed or rejected,
// weekly the share of the weekly limit used (-1 when unsaid), and reset
// when a rejected limit lifts. ok is false when it says nothing.
func boxPlanUsage(kind string, header http.Header) (status string, weekly float64, weeklyReset, reset int64, ok bool) {
	weekly = -1
	number := func(name string) (float64, bool) {
		value, err := strconv.ParseFloat(strings.TrimSpace(header.Get(name)), 64)
		return value, err == nil
	}
	if kind == appProviderChatGPT {
		for _, window := range []string{"primary", "secondary"} {
			used, okUsed := number("x-codex-" + window + "-used-percent")
			minutes, okMinutes := number("x-codex-" + window + "-window-minutes")
			if !okUsed {
				continue
			}
			ok = true
			at, _ := number("x-codex-" + window + "-reset-at")
			if used >= 100 {
				status, reset = "rejected", max(reset, int64(at))
			}
			// The weekly window: a week, or more.
			if okMinutes && minutes >= 6*24*60 {
				weekly, weeklyReset = used/100, int64(at)
			}
		}
		if ok && status == "" {
			status = "allowed"
		}
		return status, weekly, weeklyReset, reset, ok
	}
	status = strings.ToLower(strings.TrimSpace(header.Get("anthropic-ratelimit-unified-status")))
	if used, okUsed := number("anthropic-ratelimit-unified-7d-utilization"); okUsed {
		weekly = used
		at, _ := number("anthropic-ratelimit-unified-7d-reset")
		weeklyReset = int64(at)
	}
	if status == "" && weekly < 0 {
		return "", -1, 0, 0, false
	}
	if status != "rejected" {
		status = "allowed" // allowed_warning too
	} else if at, okAt := number("anthropic-ratelimit-unified-reset"); okAt {
		reset = int64(at)
	}
	return status, weekly, weeklyReset, reset, true
}

// observe writes the plan's usage from a subscription's answer to the
// team's events file: "<time> usage <role> <kind> status=… weekly=…
// weekly_reset=… reset=…", when it changed or boxUsageEvery passed.
func (f *boxFallback) observe(header http.Header) {
	status, weekly, weeklyReset, reset, ok := boxPlanUsage(firstNonEmpty(f.kind, "claude"), header)
	if !ok || f.events == "" {
		return
	}
	shown := "-"
	if weekly >= 0 {
		shown = strconv.FormatFloat(weekly, 'f', 4, 64)
	}
	line := fmt.Sprintf("status=%s weekly=%s weekly_reset=%d reset=%d", status, shown, weeklyReset, reset)
	// Changed means another percent used, or another state.
	same := fmt.Sprintf("%s %.0f %d %d", status, weekly*100, weeklyReset, reset)
	f.mu.Lock()
	now := f.clock()
	if same == f.usage && now.Sub(f.usageAt) < boxUsageEvery {
		f.mu.Unlock()
		return
	}
	f.usage, f.usageAt = same, now
	f.mu.Unlock()
	f.event("usage", firstNonEmpty(f.role, "member"), firstNonEmpty(f.kind, "claude"), line)
}

func (f *boxFallback) clock() time.Time {
	if f.now != nil {
		return f.now()
	}
	return time.Now()
}

func (f *boxFallback) active() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.clock().Before(f.until)
}

func (f *boxFallback) activate() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.until = f.clock().Add(boxFallbackFor)
}

// event appends a line to the team's events file: "<time> fallback <role>
// claude <reason> <model> [nokey]", or "<time> spend <usd>".
func (f *boxFallback) event(fields ...string) {
	if f.events == "" {
		return
	}
	file, err := os.OpenFile(f.events, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	fmt.Fprintf(file, "%s %s\n", f.clock().UTC().Format(time.RFC3339), strings.Join(fields, " "))
}

func (f *boxFallback) key() string {
	for _, file := range strings.Split(f.keys, ",") {
		if key, err := readDotEnvValue(file, "OPENROUTER_API_KEY"); err == nil && key != "" {
			return key
		}
	}
	return ""
}

var (
	claudeDateSuffix = regexp.MustCompile(`-\d{8}$`)
	claudeVersioned  = regexp.MustCompile(`^claude-([a-z]+)-(\d+)-(\d+)$`)
)

// claudeOpenRouterModel is a Claude model's name on OpenRouter:
// claude-opus-5-5 is anthropic/claude-opus-5.5, claude-haiku-4-5-20251001
// is anthropic/claude-haiku-4.5, and claude-opus-5 is anthropic/claude-opus-5.
func claudeOpenRouterModel(model string) string {
	if model == "" || strings.Contains(model, "/") {
		return model
	}
	if i := strings.Index(model, "["); i > 0 {
		model = model[:i]
	}
	model = claudeDateSuffix.ReplaceAllString(model, "")
	if parts := claudeVersioned.FindStringSubmatch(model); parts != nil {
		return "anthropic/claude-" + parts[1] + "-" + parts[2] + "." + parts[3]
	}
	return "anthropic/" + model
}

// claudeRefusal says what a refused call means for the role: "signin" when
// the sign-in doesn't work, "limit" when the plan's limit is reached
// (rejected for the plan's window, or a wait of more than a minute), and
// "" for anything Claude Code should see and retry itself.
func claudeRefusal(status int, header http.Header) string {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return "signin"
	case status == http.StatusTooManyRequests:
		if strings.EqualFold(header.Get("anthropic-ratelimit-unified-status"), "rejected") {
			return "limit"
		}
		if seconds, err := strconv.Atoi(header.Get("retry-after")); err == nil && seconds > 60 {
			return "limit"
		}
	}
	return ""
}

// chatGPTRefusal is claudeRefusal for ChatGPT, which says a plan's limit
// in the body of a 429.
func chatGPTRefusal(status int, header http.Header, body []byte) string {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return "signin"
	case status == http.StatusTooManyRequests && (bytes.Contains(body, []byte("usage_limit")) || bytes.Contains(body, []byte("usage_not_included"))):
		return "limit"
	}
	return ""
}

// refusal says what a held response means for the role, or "".
func (f *boxFallback) refusal(status int, header http.Header, body []byte) string {
	if f.kind == appProviderChatGPT {
		return chatGPTRefusal(status, header, body)
	}
	return claudeRefusal(status, header)
}

// boxHeldResponse lets a response through as it comes unless it may be a
// refusal that sends the role to its fallback (a 401, 403, or 429); that
// one is held back until it can be read.
type boxHeldResponse struct {
	w      http.ResponseWriter
	header http.Header
	status int
	hold   bool
	reason string
	held   bytes.Buffer
}

func (h *boxHeldResponse) Header() http.Header { return h.header }

func (h *boxHeldResponse) WriteHeader(status int) {
	if h.status != 0 {
		return
	}
	h.status = status
	if h.hold = status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusTooManyRequests; h.hold {
		return
	}
	for key, values := range h.header {
		h.w.Header()[key] = values
	}
	h.w.WriteHeader(status)
}

func (h *boxHeldResponse) Write(data []byte) (int, error) {
	if h.status == 0 {
		h.WriteHeader(http.StatusOK)
	}
	if h.hold {
		return h.held.Write(data)
	}
	return h.w.Write(data)
}

func (h *boxHeldResponse) Flush() {
	if flusher, ok := h.w.(http.Flusher); ok && !h.hold && h.status != 0 {
		flusher.Flush()
	}
}

// release passes a held refusal on as it was.
func (h *boxHeldResponse) release() {
	for key, values := range h.header {
		h.w.Header()[key] = values
	}
	h.w.WriteHeader(h.status)
	h.w.Write(h.held.Bytes())
}

// newBoxFailover tries primary, the subscription, and on a refusal sends
// the same call to OpenRouter.
func newBoxFailover(primary http.Handler, fallback *boxFallback) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 256<<20))
		r.Body.Close()
		if err != nil {
			http.Error(w, "hi: the call couldn't be read", http.StatusBadGateway)
			return
		}
		if fallback.active() {
			fallback.serve(w, r, body, nil)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
		held := &boxHeldResponse{w: w, header: http.Header{}}
		primary.ServeHTTP(held, r)
		fallback.observe(held.header)
		if !held.hold {
			return
		}
		if held.reason = fallback.refusal(held.status, held.header, held.held.Bytes()); held.reason == "" {
			held.release()
			return
		}
		if fallback.kind != appProviderChatGPT {
			// The ChatGPT injector logs its own refusals.
			fallback.log.record("claude-refused", fmt.Sprintf("%d:%s", held.status, held.reason))
		}
		fallback.activate()
		fallback.serve(w, r, body, held)
	})
}

// chatGPTForOpenRouter makes a Responses call ChatGPT's Codex endpoint
// took into one OpenRouter takes: the reasoning ChatGPT encrypted for its
// own account means nothing elsewhere, so earlier reasoning items and the
// request for them go; the model carries on from the conversation.
func chatGPTForOpenRouter(fields map[string]json.RawMessage) {
	var input []map[string]json.RawMessage
	if json.Unmarshal(fields["input"], &input) == nil {
		kept := input[:0]
		for _, item := range input {
			var kind string
			json.Unmarshal(item["type"], &kind)
			if kind != "reasoning" {
				kept = append(kept, item)
			}
		}
		fields["input"], _ = json.Marshal(kept)
	}
	var include []string
	if json.Unmarshal(fields["include"], &include) == nil {
		kept := include[:0]
		for _, what := range include {
			if what != "reasoning.encrypted_content" {
				kept = append(kept, what)
			}
		}
		if len(kept) == 0 {
			delete(fields, "include")
		} else {
			fields["include"], _ = json.Marshal(kept)
		}
	}
}

// serve sends the call to OpenRouter. refused is the subscription's
// refusal, when this call had one: it goes back as it was if there is no
// OpenRouter key to fall back on.
func (f *boxFallback) serve(w http.ResponseWriter, r *http.Request, body []byte, refused *boxHeldResponse) {
	// OpenRouter costs money: not past the app's budget (model_budget.go).
	if message := appBudgetStop(boxBudgetPath(f.keys), time.Now()); message != "" {
		f.log.record("budget-refused", r.URL.Path)
		appBudgetRefuse(w, r, message)
		return
	}
	var fields map[string]json.RawMessage
	model := ""
	if json.Unmarshal(body, &fields) == nil {
		json.Unmarshal(fields["model"], &model)
	}
	path := "/api" + r.URL.Path
	target := firstNonEmpty(f.model, claudeOpenRouterModel(model))
	if f.kind == appProviderChatGPT {
		if !strings.HasSuffix(r.URL.Path, "/responses") {
			// Only model calls go to OpenRouter; Codex can do without the rest.
			http.NotFound(w, r)
			return
		}
		path, target = "/api/v1/responses", firstNonEmpty(f.model, appFallbackModel(appMember{Provider: appProviderChatGPT, Model: model}))
		if fields != nil {
			chatGPTForOpenRouter(fields)
		}
	}
	key := f.key()
	if refused != nil {
		event := []string{"fallback", firstNonEmpty(f.role, "member"), firstNonEmpty(f.kind, "claude"), refused.reason, firstNonEmpty(target, "-")}
		if key == "" {
			event = append(event, "nokey")
		}
		f.event(event...)
	}
	if key == "" {
		f.log.record("openrouter-key-problem", "no key to fall back on")
		switch {
		case refused != nil:
			refused.release()
		case f.pays:
			http.Error(w, "hi: there is no OpenRouter key to pay this call with", http.StatusServiceUnavailable)
		default:
			http.Error(w, "hi: the subscription refused, and the app has no OpenRouter key to fall back on", http.StatusServiceUnavailable)
		}
		return
	}
	if fields != nil && target != "" {
		fields["model"], _ = json.Marshal(target)
		body, _ = json.Marshal(fields)
	}
	request, _ := http.NewRequestWithContext(r.Context(), r.Method, f.upstream+path, bytes.NewReader(body))
	request.URL.RawQuery = r.URL.RawQuery
	for name, values := range r.Header {
		switch strings.ToLower(name) {
		case "authorization", "x-api-key", "host", "content-length", "accept-encoding", "connection",
			// ChatGPT's own account and identity headers.
			"chatgpt-account-id", "originator", "x-openai-internal-codex-residency":
		case "anthropic-beta":
			// The subscription's own beta flag means nothing to OpenRouter.
			var kept []string
			for _, value := range values {
				for _, flag := range strings.Split(value, ",") {
					if flag = strings.TrimSpace(flag); flag != "" && !strings.HasPrefix(flag, "oauth-") {
						kept = append(kept, flag)
					}
				}
			}
			if len(kept) > 0 {
				request.Header.Set(name, strings.Join(kept, ","))
			}
		default:
			request.Header[name] = values
		}
	}
	request.Header.Set("Authorization", "Bearer "+key)
	appPlainAnswers(request.Header)
	f.log.record("openrouter", request.URL.Path)
	transport := f.transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	response, err := transport.RoundTrip(request)
	if err != nil {
		http.Error(w, "hi: OpenRouter can't be reached: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer response.Body.Close()
	for name, values := range response.Header {
		w.Header()[name] = values
	}
	w.WriteHeader(response.StatusCode)
	// What the call used and cost, in the box's events, which the app's
	// service sums (model_calls.go).
	who := firstNonEmpty(os.Getenv(boxWhoEnv), f.role, "box")
	reader := &appCostReader{body: response.Body, call: func(call modelCall) { boxRecordCall(f.log, f.events, call) },
		seed: modelCall{Who: who, Via: "openrouter", Key: boxKeyLabel(f.keys, key), KFP: callKeyFingerprint(key)}}
	defer reader.Close()
	buffer := make([]byte, 32<<10)
	flusher, _ := w.(http.Flusher)
	for {
		n, err := reader.Read(buffer)
		if n > 0 {
			w.Write(buffer[:n])
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}
