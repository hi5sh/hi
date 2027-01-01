package cli

// The memory of the roles: one Hindsight for all agencies of the server. Its
// box has no network at all. Beside it, in the same closed network, a small
// door passes two things through sockets in a folder: what hi asks the memory,
// and what the memory asks a model. A role's run reaches it through its gate
// alone, which opens the banks of that run and no others.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	agencyMemoryBox  = "hi-agencies-memory"
	agencyMemoryDoor = "hi-agencies-memory-door"
)

type agencyMemory struct {
	hub *agencyHub

	mu       sync.Mutex
	up       bool
	why      string
	looked   time.Time
	starting bool
	last     string // the agency whose run kept something last
	server   *http.Server
}

func newAgencyMemory(h *agencyHub) *agencyMemory { return &agencyMemory{hub: h} }

func agencyMemoryDir() string { return filepath.Join(agenciesDir(), "memory") }

// agencyBanks are the banks of a run, the one it writes in first. What came
// from outside is in a bank of its own, which a run without the mark never
// reads.
func agencyBanks(agency string, role agencyRole, marked bool) []string {
	name := "ag-" + agency
	if role.Memory == "own" {
		name += "--" + role.Name
	}
	if marked {
		return []string{name + "-outside", name + "-ours"}
	}
	return []string{name + "-ours"}
}

// agencyMemoryOff turns the memory off; tests do.
var agencyMemoryOff = false

// ready says whether a run can have its memory now. The first one waits while
// it starts.
func (m *agencyMemory) ready(ctx context.Context, c agencyConfig) error {
	if agencyMemoryOff {
		return errors.New("the memory is off")
	}
	model := loadServerModels().Memory.Model
	if _, _, own := serverEndpointModelRef(loadServerModels(), model); c.OwnModelsOnly && !own {
		return errors.New("the memory's model is another company's")
	}
	deadline := time.Now().Add(appHindsightReady)
	for {
		m.look()
		m.mu.Lock()
		up, starting, why := m.up, m.starting, m.why
		m.mu.Unlock()
		switch {
		case up:
			return nil
		case !starting && why != "":
			return errors.New(why)
		case ctx.Err() != nil || time.Now().After(deadline):
			return errors.New("the memory is still starting")
		}
		time.Sleep(time.Second)
	}
}

// look sees whether the memory runs, and starts it when it doesn't: at most
// every minute.
func (m *agencyMemory) look() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.starting || time.Since(m.looked) < time.Minute {
		return
	}
	m.looked, m.starting = time.Now(), true
	go func() {
		err := m.keep()
		m.mu.Lock()
		defer m.mu.Unlock()
		if err != nil && err.Error() != m.why {
			m.hub.logf("the agencies' memory: %v", err)
		}
		m.up, m.why, m.starting, m.looked = err == nil, "", false, time.Now()
		if err != nil {
			m.why = err.Error()
		}
	}()
}

func (m *agencyMemory) client(timeout time.Duration) *http.Client {
	return unixHTTPCallClient(filepath.Join(agencyMemoryDir(), "door", "memory.sock"), timeout)
}

func (m *agencyMemory) answers() bool {
	response, err := m.client(5 * time.Second).Get("http://memory/health")
	if err != nil {
		return false
	}
	response.Body.Close()
	return response.StatusCode == http.StatusOK
}

// keep has the memory and its door run as they should.
func (m *agencyMemory) keep() error {
	door, data := filepath.Join(agencyMemoryDir(), "door"), filepath.Join(agencyMemoryDir(), "data")
	for _, dir := range []string{door, data} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	if m.server == nil {
		listener, err := listenUnix(filepath.Join(door, "models.sock"))
		if err != nil {
			return err
		}
		m.server = &http.Server{Handler: http.HandlerFunc(m.models), ReadHeaderTimeout: 15 * time.Second}
		go m.server.Serve(listener)
	}
	engine, _, err := detectBoxEngine()
	if err != nil {
		return err
	}
	// A backup may have frozen it: wait for that. Whoever holds no lock and
	// left it frozen is gone.
	unlock, err := lockFile(agencyMemoryCopying())
	if err != nil {
		return err
	}
	defer unlock()
	if agencyMemoryState(engine) == "paused" {
		engine.output("unpause", agencyMemoryBox)
	}
	choice := loadServerModels().Memory
	label := strings.Join([]string{choice.Model, choice.Thinking, appHindsightBoxLabel(), version}, "|")
	out, _ := engine.output("container", "inspect", "--format", `{{index .Config.Labels "hi.agencies"}}`, agencyMemoryDoor)
	if strings.TrimSpace(out) == label && m.answers() {
		return nil
	}
	engine.output("rm", "-f", agencyMemoryDoor)
	engine.output("stop", "-t", "20", agencyMemoryBox)
	engine.output("rm", "-f", agencyMemoryBox)
	image := appHindsightImage()
	if _, err := engine.output("image", "exists", image); err != nil {
		if out, err := engine.output("pull", "-q", image); err != nil {
			return fmt.Errorf("%s pull: %s", engine.name, qFirstLine(strings.TrimSpace(out), err.Error()))
		}
	}
	if err := appHindsightModels(engine, image); err != nil {
		return err
	}
	run := append([]string{"run", "-d", "--rm", "--init", "--name", agencyMemoryBox, "--network", "none"}, engine.userArgs()...)
	run = append(run, boxHardening("4g")...)
	run = append(run, "-v", data+":/home/hindsight/.pg0", "-e", "HINDSIGHT_ENABLE_CP=false", "-e", "HINDSIGHT_API_LLM_PROVIDER=openai",
		"-e", fmt.Sprintf("HINDSIGHT_API_LLM_BASE_URL=http://127.0.0.1:%d/api/v1", boxInjectPort), "-e", "HINDSIGHT_API_LLM_API_KEY="+boxClaudePlacehold,
		"-e", "HINDSIGHT_API_LLM_MODEL="+choice.Model)
	if choice.Thinking != "" {
		run = append(run, "-e", "HINDSIGHT_API_LLM_REASONING_EFFORT="+choice.Thinking)
	}
	run = append(append(run, appHindsightEnv()...), image)
	if out, err := engine.output(run...); err != nil {
		return fmt.Errorf("%s run: %s", engine.name, qFirstLine(strings.TrimSpace(out), err.Error()))
	}
	hi, err := adminExecutable()
	if err != nil {
		return err
	}
	run = []string{"run", "-d", "--rm", "--init", "--name", agencyMemoryDoor, "--network", "container:" + agencyMemoryBox, "--label", "hi.agencies=" + label}
	run = append(append(run, engine.userArgs()...), boxHardening("256m")...)
	run = append(run, "-v", hi+":/usr/local/bin/hi:ro", "-v", door+":/door", boxBaseImage(), "/usr/local/bin/hi", "box", "__memory-door", "/door")
	if out, err := engine.output(run...); err != nil {
		return fmt.Errorf("%s run: %s", engine.name, qFirstLine(strings.TrimSpace(out), err.Error()))
	}
	for deadline := time.Now().Add(appHindsightReady); !m.answers(); time.Sleep(2 * time.Second) {
		if time.Now().After(deadline) {
			return fmt.Errorf("Hindsight didn't answer within %s: %s", appHindsightReady, qFirstLine(engine.lastLines(agencyMemoryBox, 5), "it said nothing"))
		}
	}
	return nil
}

// pauseAgencyMemory freezes the memory while its folder is copied: a copy
// of a frozen database starts as after a power cut.
func pauseAgencyMemory() (goOn func()) {
	engine, _, err := detectBoxEngine()
	if err != nil {
		return func() {}
	}
	unlock, err := lockFile(agencyMemoryCopying())
	if err != nil {
		return func() {}
	}
	if agencyMemoryState(engine) != "running" {
		return unlock
	}
	engine.output("pause", agencyMemoryBox)
	return func() {
		engine.output("unpause", agencyMemoryBox)
		unlock()
	}
}

// agencyMemoryCopying is locked while the memory's folder is copied, and
// while its box is looked after.
func agencyMemoryCopying() string { return filepath.Join(agencyMemoryDir(), ".copying") }

func agencyMemoryState(engine boxEngine) string {
	state, _ := engine.output("container", "inspect", "--format", "{{.State.Status}}", agencyMemoryBox)
	return strings.TrimSpace(state)
}

// stopAgencyMemory ends both boxes. What is kept stays.
func stopAgencyMemory() {
	engine, _, err := detectBoxEngine()
	if err != nil {
		return
	}
	engine.output("rm", "-f", agencyMemoryDoor)
	engine.output("stop", "-t", "20", agencyMemoryBox)
}

// models passes on what the memory asks of its model, for the agency whose
// run kept something last: that is what it works on.
func (m *agencyMemory) models(w http.ResponseWriter, r *http.Request) {
	refuse := func(w http.ResponseWriter, status int, text string) {
		replyJSON(w, status, map[string]any{"error": map[string]any{"message": "hi: " + text}})
	}
	if r.Method != http.MethodPost || r.URL.Path != "/api/v1/chat/completions" {
		refuse(w, http.StatusNotFound, "the memory only asks its model")
		return
	}
	m.mu.Lock()
	last := m.last
	m.mu.Unlock()
	o, err := m.hub.get(last)
	if err != nil {
		refuse(w, http.StatusForbidden, "no agency keeps anything")
		return
	}
	models := loadServerModels()
	caller := agencyCaller{model: models.Memory.Model, ownOnly: o.ownOnly, down: func() {}, refuse: refuse,
		hold: func(float64) (func(), string) {
			if stop, why := o.mayRun(0, "", time.Now()); stop != "" {
				return nil, why
			}
			return func() {}, ""
		},
		count: func(model string, call modelCall, in, out float64, own bool) {
			if call.USD == 0 && !own {
				call.USD = float64(call.In)*in + float64(call.Out)*out
			}
			o.spend(agencyUsed{For: agencyForMemory, Model: model, In: call.In, Cached: call.Cached, Out: call.Out, USD: call.USD, Own: own})
		}}
	if _, one, ok := serverEndpointModelRef(models, models.Memory.Model); ok {
		caller.ifDown = one.Is
	}
	caller.ask(w, r)
}

// agencyMemoryCalls are the calls that Hermes' plugin makes, and no others:
// none lists banks, deletes, or changes how a bank works.
var agencyMemoryCalls = regexp.MustCompile(`^/v1/default/banks/([a-z0-9-]{1,90})(|/profile|/memories|/memories/recall|/reflect|/operations/[A-Za-z0-9-]{1,80})$`)

// agencyMemoryMay says whether a run with these banks may make a call.
func agencyMemoryMay(method, path string, banks []string) bool {
	if method == http.MethodGet && (path == "/version" || path == "/v1/version" || path == "/health") {
		return true
	}
	match := agencyMemoryCalls.FindStringSubmatch(path)
	if match == nil || !slices.Contains(banks, match[1]) {
		return false
	}
	switch match[2] {
	case "/memories/recall", "/reflect":
		return method == http.MethodPost
	case "/memories":
		return method == http.MethodPost && match[1] == banks[0]
	case "", "/profile":
		return method == http.MethodGet || match[2] == "" && method == http.MethodPut && match[1] == banks[0]
	}
	return method == http.MethodGet
}

// serve is a run's way to the memory, from its gate.
func (m *agencyMemory) serve(w http.ResponseWriter, r *http.Request, g *agencyGate) {
	path := strings.TrimPrefix(r.URL.Path, boxGateMemory)
	// What is asked is what was looked at: no address that reads in two ways.
	if r.URL.RawPath != "" || !agencyMemoryMay(r.Method, path, g.banks) {
		g.refuse(w, http.StatusForbidden, "this memory isn't this run's")
		return
	}
	if strings.HasSuffix(path, "/memories") {
		m.mu.Lock()
		m.last = g.one.name
		m.mu.Unlock()
	}
	proxy := &httputil.ReverseProxy{Transport: m.client(0).Transport, Rewrite: func(out *httputil.ProxyRequest) {
		out.Out.URL.Scheme, out.Out.URL.Host, out.Out.URL.Path, out.Out.Host = "http", "memory", path, "memory"
		out.Out.Header.Del("Authorization")
	}, ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
		g.refuse(w, http.StatusBadGateway, "the memory doesn't answer now")
	}}
	proxy.ServeHTTP(w, r)
}

// forget deletes an agency's banks, for one that is removed.
func (m *agencyMemory) forget(agency string, roles []agencyRole) error {
	if !m.answers() {
		if fileExists(filepath.Join(agencyMemoryDir(), "data")) {
			return errors.New("the memory doesn't answer, so what it knows of this agency is still there")
		}
		return nil
	}
	banks := append(agencyBanks(agency, agencyRole{}, true), []string{}...)
	for _, role := range roles {
		role.Memory = "own"
		banks = append(banks, agencyBanks(agency, role, true)...)
	}
	for _, bank := range banks {
		request, _ := http.NewRequest(http.MethodDelete, "http://memory/v1/default/banks/"+bank, nil)
		response, err := m.client(time.Minute).Do(request)
		if err != nil {
			return err
		}
		response.Body.Close()
		if response.StatusCode >= 300 && response.StatusCode != http.StatusNotFound {
			return fmt.Errorf("the memory said %s", response.Status)
		}
	}
	return nil
}

// recall finds what an agency remembers, for the page.
func (m *agencyMemory) recall(ctx context.Context, bank, query string) ([]string, error) {
	body, _ := json.Marshal(map[string]any{"query": query})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://memory/v1/default/banks/"+bank+"/memories/recall", strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := m.client(time.Minute).Do(request)
	if err != nil {
		return nil, errors.New("the memory doesn't answer now")
	}
	defer response.Body.Close()
	var got struct {
		Results []struct {
			Text string `json:"text"`
		} `json:"results"`
	}
	if response.StatusCode == http.StatusNotFound {
		return []string{}, nil
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(&got); err != nil || response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the memory said %s", response.Status)
	}
	texts := []string{}
	for _, one := range got.Results[:min(len(got.Results), 50)] {
		texts = append(texts, one.Text)
	}
	return texts, nil
}

// runMemoryDoor is hi box __memory-door, in the closed network of the memory:
// a socket in the folder for the memory, and one address here for its model.
func runMemoryDoor(args []string, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: hi box __memory-door <folder>")
		return 2
	}
	memory, err := listenUnix(filepath.Join(args[0], "memory.sock"))
	if err != nil {
		return exitCode(err, stderr)
	}
	models, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", boxInjectPort))
	if err != nil {
		return exitCode(err, stderr)
	}
	go passConnections(models, "unix", filepath.Join(args[0], "models.sock"))
	passConnections(memory, "tcp", fmt.Sprintf("127.0.0.1:%d", appHindsightPort))
	return 0
}

// passConnections joins each connection to one at another address.
func passConnections(listener net.Listener, network, address string) {
	for {
		from, err := listener.Accept()
		if err != nil {
			return
		}
		go func() {
			defer from.Close()
			to, err := net.DialTimeout(network, address, 10*time.Second)
			if err != nil {
				return
			}
			defer to.Close()
			var both sync.WaitGroup
			join := func(a, b net.Conn) {
				io.Copy(a, b)
				if half, ok := a.(interface{ CloseWrite() error }); ok {
					half.CloseWrite()
				}
			}
			both.Go(func() { join(to, from) })
			both.Go(func() { join(from, to) })
			both.Wait()
		}()
	}
}
