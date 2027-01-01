package cli

// The gate of a run: the one way out of a role's box. Its proxy passes the
// calls to the model, to hi's tools and to the memory here, with a key that
// is good for this one run. hi looks at the limits, puts the real key on a
// model's call, and counts what it cost. So the box has no key, no socket of
// hi's, and no address of anything.
//
// A coder's box has a gate too, with models and nothing else.

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type agencyGate struct {
	one   *agencyOne
	id    string // the run's, or the coder's
	item  int
	role  string
	coder bool
	// model is what is asked, whatever the box says, and ifDown what takes
	// over when the org's own is down.
	model, ifDown string
	most          float64
	key           string // hashed
	dir           string
	marked        bool
	banks         []string
	tools         []pageTool
	links         *chatLinks
	server        *http.Server

	mu    sync.Mutex
	spent float64
	held  float64
	ended string
}

// agencyGateKept is gate.json: what a gate needs to open again when the
// service was started again in the middle of a run.
type agencyGateKept struct {
	Key   string `json:"key"`
	Model string `json:"model"`
	// IfDown, Most and Banks are as in agencyGate.
	IfDown string   `json:"if_down,omitempty"`
	Most   float64  `json:"most"`
	Banks  []string `json:"banks,omitempty"`
}

func agencyGateHash(key string) string { return mailHash("agency run", key) }

// open listens. The key is new for a new run, and read back for one that
// goes on.
func (g *agencyGate) open(fresh bool) error {
	if err := os.MkdirAll(g.dir, 0o700); err != nil {
		return err
	}
	keptPath := filepath.Join(filepath.Dir(g.dir), filepath.Base(g.dir)+".json")
	if fresh {
		key := randomToken(32)
		g.key = agencyGateHash(key)
		if err := os.WriteFile(filepath.Join(g.dir, "openrouter.env"), []byte("OPENROUTER_API_KEY="+key+"\n"), 0o600); err != nil {
			return err
		}
		if err := writeJSONFile(keptPath, agencyGateKept{g.key, g.model, g.ifDown, g.most, g.banks}, 0o600); err != nil {
			return err
		}
	} else {
		var kept agencyGateKept
		if !readJSONFile(keptPath, &kept) || kept.Key == "" {
			return errors.New("the run's gate is gone")
		}
		g.key, g.model, g.ifDown, g.most, g.banks = kept.Key, kept.Model, kept.IfDown, kept.Most, kept.Banks
	}
	listener, err := listenUnix(filepath.Join(g.dir, "gate.sock"))
	if err != nil {
		return err
	}
	g.server = &http.Server{Handler: g, ReadHeaderTimeout: 15 * time.Second}
	go g.server.Serve(listener)
	return nil
}

// close ends the key for good.
func (g *agencyGate) close() {
	g.stop("this run has ended")
	if g.server != nil {
		g.server.Close()
	}
}

func (g *agencyGate) stop(why string) {
	g.mu.Lock()
	g.ended = firstNonEmpty(g.ended, why)
	g.mu.Unlock()
}

func (g *agencyGate) refuse(w http.ResponseWriter, status int, text string) {
	replyJSON(w, status, map[string]any{"type": "error", "error": map[string]any{"type": "permission_error", "message": "hi: " + text}})
}

func (g *agencyGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	g.mu.Lock()
	ended := g.ended
	g.mu.Unlock()
	switch {
	case g.key == "" || subtle.ConstantTimeCompare([]byte(agencyGateHash(key)), []byte(g.key)) != 1:
		g.refuse(w, http.StatusUnauthorized, "this key isn't a run's")
	case ended != "":
		g.refuse(w, http.StatusForbidden, ended)
	case !g.coder && r.URL.Path == boxGateTools:
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "send a POST", http.StatusMethodNotAllowed)
			return
		}
		mcpServer{name: "hi", about: "What you can do outside your box. hi checks each call.", tools: g.tools}.serve(w, r)
	case !g.coder && len(g.banks) > 0 && strings.HasPrefix(r.URL.Path, boxGateMemory+"/"):
		g.one.hub.memory.serve(w, r, g)
	case r.Method == http.MethodPost && (r.URL.Path == "/api/v1/chat/completions" || g.coder && chatGatePaths[r.URL.Path]):
		g.ask(w, r)
	default:
		g.refuse(w, http.StatusNotFound, "there is nothing at this address")
	}
}

func (g *agencyGate) ask(w http.ResponseWriter, r *http.Request) {
	agencyCaller{model: g.model, ifDown: g.ifDown, coder: g.coder, ownOnly: g.one.ownOnly, hold: g.hold, count: g.count,
		down: func() { g.one.runDown(g.id) }, refuse: g.refuse}.ask(w, r)
}

// agencyCaller passes calls to a model on: who asks is known, and who pays.
type agencyCaller struct {
	model, ifDown string
	coder         bool
	ownOnly       func() bool
	hold          func(about float64) (release func(), why string)
	count         func(model string, call modelCall, in, out float64, own bool)
	down          func()
	refuse        func(w http.ResponseWriter, status int, text string)
}

// ask passes a model's call on.
func (g agencyCaller) ask(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(body, &fields) != nil {
		g.refuse(w, http.StatusBadRequest, "the call can't be read")
		return
	}
	if fields["tools"] != nil {
		// What the model's company would run, such as its own search, goes
		// past hi.
		if fields["tools"], _ = chatOwnTools(fields["tools"]); fields["tools"] == nil {
			delete(fields, "tools")
		}
	}
	model := g.model
	if endpoint, m, ok := serverEndpointModelRef(loadServerModels(), model); ok {
		down := g.own(w, r, endpoint, m.ID, fields)
		if down == nil {
			return
		}
		if g.ifDown == "" || r.Context().Err() != nil {
			g.down()
			g.refuse(w, http.StatusServiceUnavailable, down.Error())
			return
		}
		model = g.ifDown
	}
	if g.ownOnly() {
		g.refuse(w, http.StatusForbidden, "this agency asks only the organisation's own models, and "+model+" isn't one")
		return
	}
	var asked string
	json.Unmarshal(fields["model"], &asked)
	if g.coder && chatSmallClaude.MatchString(asked) && strings.HasPrefix(model, "anthropic/") {
		model = asked // Claude Code's own small calls
	}
	counted := !strings.HasSuffix(r.URL.Path, "/count_tokens")
	fields["model"], _ = json.Marshal(model)
	for _, name := range []string{"models", "plugins", "route", "preset", "web_search_options", "usage"} {
		delete(fields, name)
	}
	fields["provider"] = json.RawMessage(`{"data_collection":"deny"}`)
	if counted {
		fields["usage"] = json.RawMessage(`{"include":true}`)
	}
	// A conversation is sent again with each call. Anthropic's models read
	// what they had before from their cache only when they are asked to; a
	// coder asks by itself, Hermes doesn't here.
	if strings.HasPrefix(model, "anthropic/") && strings.HasSuffix(r.URL.Path, "/chat/completions") && !bytes.Contains(body, []byte(`"cache_control"`)) {
		fields["cache_control"] = json.RawMessage(`{"type":"ephemeral"}`)
	}
	body, _ = json.Marshal(fields)
	in, out := chatModelPrice(r.Context(), model)
	about := 0.0
	if counted {
		about = float64(len(body))/4*in + 2000*out
	}
	release, why := g.hold(about)
	if why != "" {
		g.refuse(w, http.StatusForbidden, why)
		return
	}
	later := false
	defer func() {
		if !later {
			release()
		}
	}()
	settings, _ := loadAgencySettings()
	secret, err := chatOpenRouterKey(settings.calls())
	if err != nil {
		g.refuse(w, http.StatusServiceUnavailable, "the server has no key for OpenRouter")
		return
	}
	if err := passToOpenRouter(w, r, secret, model, body, func(call modelCall) {
		if call.USD == 0 && call.ID != "" {
			// Stopped in the middle: OpenRouter knows, a little later.
			later = true
			go func() {
				defer release()
				if in, out, usd, ok := chatGeneration(settings.calls(), call.ID); ok {
					call.In, call.Out, call.USD = in, out, usd
				}
				g.count(model, call, in, out, false)
			}()
			return
		}
		g.count(model, call, in, out, false)
	}); err != nil {
		g.refuse(w, http.StatusBadGateway, err.Error())
	}
}

// own asks one of the org's own servers. An error is one that is down, and
// nothing was answered.
func (g agencyCaller) own(w http.ResponseWriter, r *http.Request, e serverEndpoint, id string, fields map[string]json.RawMessage) error {
	if r.URL.Path != "/api/v1/chat/completions" {
		return errors.New("the organisation's own models can't be a coder's yet")
	}
	if _, why := g.hold(0); why != "" {
		g.refuse(w, http.StatusForbidden, why)
		return nil
	}
	body := map[string]any{}
	for name, value := range maps.All(fields) {
		var one any
		json.Unmarshal(value, &one)
		body[name] = one
	}
	response, _, release, err := chatSendOwn(r.Context(), chatModel{Name: g.model, endpoint: e, model: id, via: chatViaOwn}, body, "")
	if err != nil {
		return err
	}
	defer release()
	passCounted(w, response, modelCall{Via: e.Name, Model: g.model}, func(call modelCall) { g.count(g.model, call, 0, 0, true) })
	return nil
}

// hold is a place for a call within every limit, or why there is none.
func (g *agencyGate) hold(about float64) (release func(), why string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ended != "" {
		return nil, g.ended
	}
	stop, why := g.one.mayRun(g.item, g.role, time.Now())
	if why == "" && g.spent+g.held >= g.most {
		stop, why = agencyStopRun, fmt.Sprintf("this run has used the %s it may cost", formatDollars(g.most))
	}
	if why != "" {
		g.ended = why
		go g.one.stopRun(g.id, stop, why)
		return nil, why
	}
	g.held += about
	return sync.OnceFunc(func() {
		g.mu.Lock()
		g.held -= about
		g.mu.Unlock()
	}), ""
}

func (g *agencyGate) count(model string, call modelCall, in, out float64, own bool) {
	if !call.used() {
		return
	}
	if call.USD == 0 && !own {
		call.USD = float64(call.In)*in + float64(call.Out)*out
	}
	g.mu.Lock()
	g.spent += call.USD
	g.mu.Unlock()
	what := agencyForRole
	if g.coder {
		what = agencyForCoder
	}
	g.one.spend(agencyUsed{Item: g.item, Run: g.id, Role: g.role, For: what, Model: model, In: call.In, Cached: call.Cached, Out: call.Out, USD: call.USD, Own: own})
}

// ---------------------------------------------------------------------------
// money

// What an agency's money goes to.
const (
	agencyForRole    = "role"
	agencyForCoder   = "coder"
	agencyForSearch  = "search"
	agencyForMemory  = "memory"
	agencyForBuilder = "builder"
	agencyForCases   = "cases"
)

// agencyUsed is one call that was paid for, or asked of the org's own.
type agencyUsed struct {
	At     time.Time `json:"at"`
	Item   int       `json:"item,omitempty"`
	Run    string    `json:"run,omitempty"`
	Role   string    `json:"role,omitempty"`
	For    string    `json:"for"`
	Model  string    `json:"model,omitempty"`
	In     int64     `json:"in,omitempty"`
	Cached int64     `json:"cached,omitempty"`
	Out    int64     `json:"out,omitempty"`
	USD    float64   `json:"usd,omitempty"`
	Own    bool      `json:"own,omitempty"`
}

// agencyMoney is what an agency used, with its sums for this month.
type agencyMoney struct {
	dir   string
	zone  *time.Location
	month string
	sum   float64
	days  map[string]float64 // role and day
}

func agencyMoneyFile(dir, month string) string { return filepath.Join(dir, month+".jsonl") }

func readAgencyMoney(dir, month string) []agencyUsed {
	var list []agencyUsed
	readJSONLines(agencyMoneyFile(dir, month), func(line []byte) {
		var used agencyUsed
		if json.Unmarshal(line, &used) == nil && !used.At.IsZero() {
			list = append(list, used)
		}
	})
	return list
}

// turn has the sums be of the month that it is.
func (m *agencyMoney) turn(now time.Time) {
	month := now.In(m.zone).Format("2006-01")
	if month == m.month {
		return
	}
	m.month, m.sum, m.days = month, 0, map[string]float64{}
	for _, used := range readAgencyMoney(m.dir, month) {
		m.sum += used.USD
		m.days[used.Role+used.At.In(m.zone).Format(" 2006-01-02")] += used.USD
	}
}

func (m *agencyMoney) add(used agencyUsed) error {
	m.turn(used.At)
	m.sum += used.USD
	m.days[used.Role+used.At.In(m.zone).Format(" 2006-01-02")] += used.USD
	return appendJSONLine(agencyMoneyFile(m.dir, m.month), used)
}

func (m *agencyMoney) today(role string, now time.Time) float64 {
	m.turn(now)
	return m.days[role+now.In(m.zone).Format(" 2006-01-02")]
}

// agencyMoneyRow is a sum for the page.
type agencyMoneyRow struct {
	Name   string  `json:"name"`
	Calls  int     `json:"calls"`
	In     int64   `json:"in"`
	Cached int64   `json:"cached"`
	Out    int64   `json:"out"`
	USD    float64 `json:"usd"`
}

func agencyMoneyRows(list []agencyUsed, name func(agencyUsed) string) []agencyMoneyRow {
	rows := []agencyMoneyRow{}
	for _, used := range list {
		key := name(used)
		i := slices.IndexFunc(rows, func(r agencyMoneyRow) bool { return r.Name == key })
		if i < 0 {
			i, rows = len(rows), append(rows, agencyMoneyRow{Name: key})
		}
		row := &rows[i]
		row.Calls++
		row.In, row.Cached, row.Out, row.USD = row.In+used.In, row.Cached+used.Cached, row.Out+used.Out, row.USD+used.USD
	}
	slices.SortStableFunc(rows, func(a, b agencyMoneyRow) int {
		switch {
		case a.USD > b.USD:
			return -1
		case a.USD < b.USD:
			return 1
		}
		return int(b.In - a.In)
	})
	return rows
}

// agencyEndpointDown says why the org's own model of a role isn't there now,
// for a role that waits for it.
func agencyEndpointDown(role agencyRole, now time.Time) string {
	endpoint, _, ok := serverEndpointModelRef(loadServerModels(), role.Model)
	if !ok || role.IfDown != "" {
		return ""
	}
	if state := loadEndpointState(endpoint.Name); state.DownUntil.After(now) {
		return firstNonEmpty(state.Error, "it doesn't answer")
	}
	return ""
}

const (
	// agencyContextMost is what a role's conversation may grow to before
	// Hermes sums it up: every call sends all of it again.
	agencyContextMost = 256_000
	// agencyContextUnknown is for an endpoint that doesn't say what it takes.
	agencyContextUnknown = 128_000
)

// agencyModelContext is how much a model takes in, where that is known.
func agencyModelContext(ctx context.Context, model string) int {
	most := agencyContextMost
	if e, m, ok := serverEndpointModelRef(loadServerModels(), model); ok {
		if size := endpointContext(ctx, e, m.ID); size > 0 {
			return min(size, most)
		}
		// The model's own size isn't what its server gives it.
		model, most = m.Is, agencyContextUnknown
	}
	catalog, _ := chatCatalog(ctx)
	for _, one := range catalog {
		if one.ID == model && one.Context > 0 {
			return min(one.Context, most)
		}
	}
	return most
}
