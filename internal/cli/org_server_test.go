package cli

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slack-go/slack"
)

// fakeManaged is a provider the test server manages in place of RunPod.
type fakeManaged struct {
	mu        sync.Mutex
	instances map[string]upRequest
	stopped   []string
	soldOut   map[string]bool
	// failAfterCreate makes the machine, then fails the start, as when it
	// ends in an error or isn't reachable in time; stopFails fails stops.
	failAfterCreate bool
	stopFails       bool
}

func newFakeManaged() *fakeManaged {
	return &fakeManaged{instances: map[string]upRequest{}, soldOut: map[string]bool{}}
}

var fakeHardware = []computeHardware{
	{name: "l4", kind: "GPU", memory: "24 GB", rate: "$0.49/h", paid: true},
	{name: "rtx-3090", kind: "GPU", memory: "24 GB", rate: "$0.50/h", paid: true},
	{name: "rtx-4090", kind: "GPU", memory: "24 GB", rate: "$0.74/h", paid: true},
	{name: "a100", kind: "GPU", memory: "80 GB", rate: "$1.99/h", paid: true},
}

func fakeHourly(hardware computeHardware) float64 {
	var hourly float64
	fmt.Sscanf(hardware.rate, "$%f/h", &hourly)
	return hourly
}

func (f *fakeManaged) alternatives(name string, ceiling float64) ([]computeHardware, error) {
	var result []computeHardware
	for _, hardware := range fakeHardware {
		if hardware.name != name && !f.soldOut[hardware.name] && fakeHourly(hardware) <= ceiling+1e-9 {
			result = append(result, hardware)
		}
	}
	return result, nil
}

func (*fakeManaged) name() string                  { return "runpod" }
func (*fakeManaged) check() providerStatus         { return providerStatus{installed: true, signedIn: true} }
func (*fakeManaged) maxLifetime() time.Duration    { return 0 }
func (*fakeManaged) enforcesLifetime() bool        { return false }
func (*fakeManaged) reservedPorts() map[int]string { return nil }
func (*fakeManaged) account() (string, error)      { return "", nil }
func (*fakeManaged) validateRun(runRequest) error  { return nil }
func (*fakeManaged) upCommand(upRequest) []string  { return nil }
func (*fakeManaged) runCommand(runRequest) []string {
	return nil
}
func (*fakeManaged) runJob(runRequest, io.Reader, io.Writer, io.Writer) (int, error) { return 0, nil }
func (*fakeManaged) wait(string, io.Writer, io.Writer) (int, error)                  { return 0, nil }
func (*fakeManaged) logs(string, bool, int, io.Reader, io.Writer, io.Writer) error   { return nil }

func (*fakeManaged) hardware() ([]computeHardware, error) { return fakeHardware, nil }

func (f *fakeManaged) create(request upRequest, stdout, _ io.Writer) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.soldOut[request.hardware.name] {
		return noCapacityError{fmt.Errorf("none of %s is free", request.hardware.name)}
	}
	f.instances[request.name] = request
	io.WriteString(stdout, "Created pod abc; waiting for it to start\n")
	if f.failAfterCreate {
		return errors.New("the machine ended while starting (error (no deployable capacity))")
	}
	return nil
}

func (f *fakeManaged) list() ([]computeInstance, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var instances []computeInstance
	for name, request := range f.instances {
		instances = append(instances, computeInstance{name: name, hardware: request.hardware.name, state: "running"})
	}
	return instances, nil
}

func (f *fakeManaged) stop(name string, _, _ io.Writer) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopFails {
		return errors.New("the provider didn't answer")
	}
	delete(f.instances, name)
	f.stopped = append(f.stopped, name)
	return nil
}

func (*fakeManaged) ssh(string) (sshTarget, error) {
	return sshTarget{options: []string{"-p", "2222"}, destination: "root@10.0.0.9"}, nil
}

func (f *fakeManaged) started(name string) (upRequest, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	request, ok := f.instances[name]
	return request, ok
}

type testServer struct {
	server *orgServer
	fake   *fakeManaged
	url    string
	dir    string
}

// newTestServer runs an org server over HTTP with a fake RunPod, and gives
// the test a device home that has never connected.
func newTestServer(t *testing.T) *testServer {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "server")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	server, err := openServer(dir, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	fake := newFakeManaged()
	server.providers["runpod"] = fake
	http := httptest.NewServer(server.clientHandler())
	t.Cleanup(http.Close)

	home := filepath.Join(root, "home")
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(home, ".ssh", "id_ed25519.pub"), "ssh-ed25519 AAAAtest alice@laptop\n", 0o600)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	// The Home tab reads the machine's apps and admin page: the test's own.
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "data"))
	t.Setenv("HI_APPS_DIR", filepath.Join(root, "apps"))
	t.Setenv("HI_ADMIN_DIR", filepath.Join(root, "admin"))
	t.Setenv("HI_COMPUTE_PROVIDER", "")
	t.Setenv("RUNPOD_API_KEY", "")
	t.Setenv("HF_TOKEN", "")
	t.Setenv("HF_HOME", filepath.Join(root, "hf"))
	t.Setenv("PATH", "/usr/bin:/bin")

	previousProviders := computeProviders
	computeProviders = []computeProvider{colabProvider{}, newHFProvider(), newRunpodProvider()}
	previousConnect, previousManaged := connectPollEvery, managedPollEvery
	connectPollEvery, managedPollEvery = 10*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() {
		computeProviders = previousProviders
		connectPollEvery, managedPollEvery = previousConnect, previousManaged
	})
	return &testServer{server: server, fake: fake, url: http.URL, dir: dir}
}

func runHi(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(args, strings.NewReader(""), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func (ts *testServer) pending(t *testing.T, kind string) string {
	t.Helper()
	ts.server.mu.Lock()
	defer ts.server.mu.Unlock()
	for id, request := range ts.server.state.Requests {
		if request.Kind == kind && request.State == "pending" {
			return id
		}
	}
	t.Fatalf("no pending %s request", kind)
	return ""
}

// connectAs enrolls this test device and has bob approve it.
func (ts *testServer) connectAs(t *testing.T, user, group string) {
	t.Helper()
	code, stdout, stderr := runHi("org", "join", ts.url, "--user", user, "--no-wait")
	if code != exitPending || !strings.Contains(stdout, "hi server approve e-") {
		t.Fatalf("connect: code %d\n%s%s", code, stdout, stderr)
	}
	if _, err := ts.server.decide(ts.pending(t, "enroll"), "bob", true, group, ""); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr = runHi("org", "status")
	if code != 0 || !strings.Contains(stdout, "as "+user+" ("+group+")") || !strings.Contains(stdout, "Managed by the server: runpod") {
		t.Fatalf("connect status: code %d\n%s%s", code, stdout, stderr)
	}
}

func TestManagedComputeGoesThroughApproval(t *testing.T) {
	ts := newTestServer(t)
	ts.connectAs(t, "alice", "students")

	code, stdout, _ := runHi("compute", "providers")
	if code != 0 || !strings.Contains(stdout, "runpod   managed by "+ts.url) || !strings.Contains(stdout, "colab") {
		t.Fatalf("providers did not label runpod as managed:\n%s", stdout)
	}

	code, _, stderr := runHi("compute", "up", "--on", "runpod", "--gpu", "rtx-4090", "--name", "job1", "--max", "1h", "--yes", "--no-wait")
	if code != 2 || !strings.Contains(stderr, "--reason") {
		t.Fatalf("a request without a reason: code %d, stderr %s", code, stderr)
	}
	code, _, stderr = runHi("compute", "up", "--on", "runpod", "--gpu", "rtx-4090", "--name", "job1",
		"--max", "none", "--reason", "thesis", "--yes", "--no-wait")
	if code == 0 || !strings.Contains(stderr, "time limit") {
		t.Fatalf("a request without a time limit: code %d, stderr %s", code, stderr)
	}

	code, stdout, stderr = runHi("compute", "up", "--on", "runpod", "--gpu", "rtx-4090", "--name", "job1",
		"--max", "1h", "--reason", "thesis LoRA sweep", "--yes", "--no-wait")
	if code != exitPending || !strings.Contains(stdout, "Sent request r-") || !strings.Contains(stderr, "--wait") {
		t.Fatalf("up --no-wait: code %d\n%s%s", code, stdout, stderr)
	}
	if _, ok := ts.fake.started("job1"); ok {
		t.Fatal("the instance started before anyone approved it")
	}
	id := ts.pending(t, "compute")

	if _, err := ts.server.decide(id, "alice", true, "", ""); err == nil || !strings.Contains(err.Error(), "own request") {
		t.Fatalf("alice approved her own request: %v", err)
	}
	if _, err := ts.server.decide(id, "bob", true, "", ""); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr = runHi("compute", "requests", id, "--wait", "--timeout", "5s")
	if code != 0 || !strings.Contains(stdout, "job1 is running") || !strings.Contains(stdout, "hi compute ssh job1") {
		t.Fatalf("requests --wait: code %d\n%s%s", code, stdout, stderr)
	}
	started, ok := ts.fake.started("job1")
	if !ok || !started.brokered || started.publicKey != "ssh-ed25519 AAAAtest alice@laptop" || started.max != time.Hour {
		t.Fatalf("the server started it wrongly: %+v", started)
	}

	code, stdout, _ = runHi("compute", "ls")
	if code != 0 || !strings.Contains(stdout, "job1") || !strings.Contains(stdout, "managed by") {
		t.Fatalf("ls: code %d\n%s", code, stdout)
	}

	code, stdout, stderr = runHi("compute", "stop", "job1")
	if code != 0 || !strings.Contains(stdout, "Stopped job1") {
		t.Fatalf("stop: code %d\n%s%s", code, stdout, stderr)
	}
	ts.server.mu.Lock()
	request := *ts.server.state.Requests[id]
	_, leased := ts.server.state.Leases["job1"]
	ts.server.mu.Unlock()
	if leased || request.State != "stopped" || request.StoppedBy != "alice" {
		t.Fatalf("after stop: leased %v, request %+v", leased, request)
	}
}

func TestManagedComputeDenialExitsWithStatus4(t *testing.T) {
	ts := newTestServer(t)
	ts.connectAs(t, "alice", "students")
	code, _, stderr := runHi("compute", "up", "--on", "runpod", "--gpu", "rtx-4090", "--name", "big",
		"--max", "8h", "--reason", "just because", "--yes", "--no-wait")
	if code != exitPending {
		t.Fatalf("up: code %d, stderr %s", code, stderr)
	}
	id := ts.pending(t, "compute")
	if _, err := ts.server.decide(id, "bob", false, "", "use a smaller GPU"); err != nil {
		t.Fatal(err)
	}
	code, _, stderr = runHi("compute", "requests", id, "--wait")
	if code != exitDenied || !strings.Contains(stderr, "denied by bob: use a smaller GPU") {
		t.Fatalf("requests --wait on a denial: code %d, stderr %s", code, stderr)
	}
	code, stdout, _ := runHi("compute", "requests", id, "--json")
	if code != exitDenied || !strings.Contains(stdout, `"deny_reason": "use a smaller GPU"`) || strings.Contains(stdout, "public_key") {
		t.Fatalf("requests --json: code %d\n%s", code, stdout)
	}
	if _, ok := ts.fake.started("big"); ok {
		t.Fatal("a denied request started")
	}
}

func TestManagedProviderFailsClosedWhenServerIsDown(t *testing.T) {
	ts := newTestServer(t)
	ts.connectAs(t, "alice", "staff")
	calls := 0
	runpod := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
	defer runpod.Close()
	previous := runpodAPIBase
	runpodAPIBase = runpod.URL
	defer func() { runpodAPIBase = previous }()
	t.Setenv("RUNPOD_API_KEY", "a-personal-key")

	connection, _ := loadServerConnection()
	connection.URL = "http://127.0.0.1:1"
	if err := saveServerConnection(*connection); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := runHi("compute", "up", "--on", "runpod", "--gpu", "rtx-4090", "--max", "1h", "--reason", "x", "--yes")
	if code == 0 || !strings.Contains(stderr, "can't reach the server") {
		t.Fatalf("up with the server down: code %d, stderr %s", code, stderr)
	}
	if calls != 0 {
		t.Fatalf("hi fell back to the personal RunPod key (%d calls)", calls)
	}
}

func TestNeverConnectedAndColabAreNotManaged(t *testing.T) {
	newTestServer(t)
	restore, err := withManagedProviders()
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range computeProviders {
		if isManaged(provider) {
			t.Fatalf("%s is managed on a device that never connected", provider.name())
		}
	}
	restore()
	code, _, stderr := runHi("compute", "up", "--on", "runpod", "--max", "1h", "--no-wait", "--yes")
	if code != 2 || !strings.Contains(stderr, "--no-wait applies only") {
		t.Fatalf("--no-wait without a server: code %d, stderr %s", code, stderr)
	}

	if err := saveServerConnection(serverConnection{URL: "http://127.0.0.1:1", User: "alice",
		Providers: []apiProvider{{Name: "colab"}, {Name: "runpod"}}}); err != nil {
		t.Fatal(err)
	}
	restore, err = withManagedProviders()
	if err != nil {
		t.Fatal(err)
	}
	defer restore()
	for _, provider := range computeProviders {
		if provider.name() == "colab" && isManaged(provider) {
			t.Fatal("colab became managed")
		}
		if provider.name() == "runpod" && !isManaged(provider) {
			t.Fatal("runpod is not managed")
		}
	}
}

func TestDisconnectRestoresOwnKeys(t *testing.T) {
	ts := newTestServer(t)
	ts.connectAs(t, "alice", "staff")
	code, stdout, _ := runHi("disconnect")
	if code != 0 || !strings.Contains(stdout, "own keys again") {
		t.Fatalf("disconnect: code %d\n%s", code, stdout)
	}
	for _, path := range []string{serverConnectionPath(), deviceKeyPath()} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s is still there", path)
		}
	}
	code, stdout, _ = runHi("compute", "providers")
	if code != 0 || strings.Contains(stdout, "managed") {
		t.Fatalf("providers after disconnect:\n%s", stdout)
	}
}

func TestServerRejectsForgedReplayedAndStaleRequests(t *testing.T) {
	ts := newTestServer(t)
	ts.connectAs(t, "alice", "staff")
	key, err := loadDeviceKey(false)
	if err != nil {
		t.Fatal(err)
	}
	send := func(request *http.Request) (int, string) {
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, _ := io.ReadAll(response.Body)
		return response.StatusCode, string(data)
	}

	request, _ := http.NewRequest(http.MethodGet, ts.url+"/v1/me", nil)
	signRequest(request, key, nil)
	if status, body := send(request); status != http.StatusOK {
		t.Fatalf("a signed request failed: %d %s", status, body)
	}
	replay, _ := http.NewRequest(http.MethodGet, ts.url+"/v1/me", nil)
	replay.Header = request.Header.Clone()
	if status, body := send(replay); status != http.StatusUnauthorized || !strings.Contains(body, "replayed") {
		t.Fatalf("a replayed request was accepted: %d %s", status, body)
	}

	body := `{"provider":"runpod","hardware":"rtx-4090","name":"x","max_seconds":60,"public_key":"k","reason":"r"}`
	tampered, _ := http.NewRequest(http.MethodPost, ts.url+"/v1/requests", strings.NewReader(strings.Replace(body, "60", "86400", 1)))
	signRequest(tampered, key, []byte(body))
	if status, reply := send(tampered); status != http.StatusUnauthorized || !strings.Contains(reply, "bad signature") {
		t.Fatalf("a tampered request was accepted: %d %s", status, reply)
	}

	stale, _ := http.NewRequest(http.MethodGet, ts.url+"/v1/me", nil)
	signRequest(stale, key, nil)
	old := strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10)
	stale.Header.Set(headerTime, old)
	if status, reply := send(stale); status != http.StatusUnauthorized {
		t.Fatalf("a stale request was accepted: %d %s", status, reply)
	}

	_, stranger, _ := ed25519.GenerateKey(rand.Reader)
	unknown, _ := http.NewRequest(http.MethodGet, ts.url+"/v1/me", nil)
	signRequest(unknown, stranger, nil)
	if status, reply := send(unknown); status != http.StatusForbidden || !strings.Contains(reply, "not enrolled") {
		t.Fatalf("an unknown device was accepted: %d %s", status, reply)
	}
}

func TestReconcileStopsAtTheLimitAndReportsUnleasedInstances(t *testing.T) {
	ts := newTestServer(t)
	now := time.Now()
	ts.fake.instances["late"] = upRequest{name: "late"}
	ts.fake.instances["fine"] = upRequest{name: "fine"}
	ts.fake.instances["rogue"] = upRequest{name: "rogue"}
	ts.server.state.Leases["late"] = &serverLease{Name: "late", Provider: "runpod", User: "alice",
		Started: now.Add(-2 * time.Hour), Deadline: now.Add(-time.Minute)}
	ts.server.state.Leases["fine"] = &serverLease{Name: "fine", Provider: "runpod", User: "alice",
		Started: now.Add(-time.Hour), Deadline: now.Add(time.Hour)}
	ts.server.state.Leases["gone"] = &serverLease{Name: "gone", Provider: "runpod", User: "alice",
		Started: now.Add(-time.Hour), Deadline: now.Add(time.Hour)}
	ts.server.state.Requests["r-old"] = &serverRequest{ID: "r-old", Kind: "compute", State: "pending",
		Created: now.Add(-time.Hour)}

	ts.server.reconcile()

	if len(ts.fake.stopped) != 1 || ts.fake.stopped[0] != "late" {
		t.Fatalf("stopped %v, want only late", ts.fake.stopped)
	}
	for name, want := range map[string]bool{"late": false, "gone": false, "fine": true} {
		if _, ok := ts.server.state.Leases[name]; ok != want {
			t.Fatalf("lease %s present = %v, want %v", name, ok, want)
		}
	}
	if state := ts.server.state.Requests["r-old"].State; state != "expired" {
		t.Fatalf("an old pending request is %s, want expired", state)
	}
	audit, _ := os.ReadFile(filepath.Join(ts.dir, "audit.jsonl"))
	if !strings.Contains(string(audit), `"unleased instance","subject":"runpod/rogue"`) ||
		!strings.Contains(string(audit), `"actor":"limit","action":"stopped","subject":"late"`) {
		t.Fatalf("audit log:\n%s", audit)
	}
	ts.server.reconcile()
	audit2, _ := os.ReadFile(filepath.Join(ts.dir, "audit.jsonl"))
	if strings.Count(string(audit2), "runpod/rogue") != 1 {
		t.Fatal("the same unleased instance was reported twice")
	}
	// Nor after a restart: what was said is kept.
	restarted, err := openServer(ts.dir, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	restarted.providers["runpod"] = ts.fake
	restarted.reconcile()
	audit3, _ := os.ReadFile(filepath.Join(ts.dir, "audit.jsonl"))
	if strings.Count(string(audit3), "runpod/rogue") != 1 {
		t.Fatal("the unleased instance was reported again after a restart")
	}
	// One a request named is traced to it.
	ts.server.state.Requests["r-traced"] = &serverRequest{ID: "r-traced", Kind: "compute", State: "failed", User: "sam", Provider: "runpod", Name: "orphan", Created: now}
	ts.fake.instances["orphan"] = upRequest{}
	ts.server.reconcile()
	audit4, _ := os.ReadFile(filepath.Join(ts.dir, "audit.jsonl"))
	if !strings.Contains(string(audit4), "named by r-traced of sam (failed)") {
		t.Fatalf("not traced:\n%s", audit4)
	}
}

func TestServerAdminCommandsUseTheSocket(t *testing.T) {
	ts := newTestServer(t)
	socket := filepath.Join(ts.dir, "admin.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Skipf("no Unix socket here: %v", err)
	}
	admin := &http.Server{Handler: ts.server.adminHandler()}
	go admin.Serve(listener)
	defer admin.Close()

	code, stdout, stderr := runHi("connect", ts.url, "--user", "carol", "--no-wait")
	if code != exitPending {
		t.Fatalf("connect: %d %s%s", code, stdout, stderr)
	}
	code, stdout, _ = runHi("server", "requests", "--dir", ts.dir)
	if code != 0 || !strings.Contains(stdout, "carol") || !strings.Contains(stdout, "join from") {
		t.Fatalf("server requests:\n%s", stdout)
	}
	id := ts.pending(t, "enroll")
	code, _, stderr = runHi("server", "approve", id, "--dir", ts.dir, "--as", "dana")
	if code == 0 || !strings.Contains(stderr, "--group") {
		t.Fatalf("approving a new user without a group: %d %s", code, stderr)
	}
	code, stdout, stderr = runHi("server", "approve", id, "--group", "staff", "--dir", ts.dir, "--as", "dana")
	if code != 0 || !strings.Contains(stdout, "Approved carol's device") {
		t.Fatalf("server approve: %d %s%s", code, stdout, stderr)
	}
	if code, stdout, _ = runHi("connect", "status"); code != 0 {
		t.Fatalf("connect status after approval: %d\n%s", code, stdout)
	}

	runHi("compute", "up", "--on", "runpod", "--gpu", "rtx-4090", "--name", "carol-job",
		"--max", "2h", "--reason", "eval", "--yes", "--no-wait")
	request := ts.pending(t, "compute")
	if code, stdout, stderr = runHi("server", "approve", request, "--dir", ts.dir, "--as", "dana"); code != 0 {
		t.Fatalf("approve compute: %d %s%s", code, stdout, stderr)
	}
	if code, stdout, stderr = runHi("compute", "requests", request, "--wait", "--timeout", "5s"); code != 0 {
		t.Fatalf("wait: %d %s%s", code, stdout, stderr)
	}
	code, stdout, _ = runHi("server", "ls", "--dir", ts.dir)
	if code != 0 || !strings.Contains(stdout, "carol-job") || !strings.Contains(stdout, "carol") {
		t.Fatalf("server ls:\n%s", stdout)
	}
	code, stdout, stderr = runHi("server", "stop", "--user", "carol", "--dir", ts.dir, "--as", "dana")
	if code != 0 || !strings.Contains(stdout, "Stopped carol-job") {
		t.Fatalf("server stop --user: %d %s%s", code, stdout, stderr)
	}
	_, stdout, _ = runHi("server", "audit", "--dir", ts.dir)
	for _, want := range []string{"dana approved enrollment", "dana approved " + request, "dana stopped carol-job"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("audit is missing %q:\n%s", want, stdout)
		}
	}
	code, stdout, _ = runHi("server", "user", "list", "--dir", ts.dir)
	if code != 0 || !strings.Contains(stdout, "carol") || !strings.Contains(stdout, "staff") {
		t.Fatalf("user list:\n%s", stdout)
	}
}

func TestConnectKeyPreApprovesADevice(t *testing.T) {
	ts := newTestServer(t)
	code, key, _ := runHi("connect", "key")
	if code != 0 {
		t.Fatal("connect key failed")
	}
	ts.server.state.Users["erin"] = &serverUser{Name: "erin", Group: "agents"}
	loaded, err := loadDeviceKey(false)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := keyFingerprint(loaded.Public().(ed25519.PublicKey))
	if devicePublicKey(loaded) != strings.TrimSpace(key) {
		t.Fatal("connect key printed another key")
	}
	ts.server.state.Devices[fingerprint] = &serverDevice{Fingerprint: fingerprint, User: "erin"}
	code, stdout, stderr := runHi("connect", ts.url, "--user", "erin")
	if code != 0 || !strings.Contains(stdout, "Connected to "+ts.url+" as erin (agents)") {
		t.Fatalf("a pre-approved device had to wait: %d\n%s%s", code, stdout, stderr)
	}
}

func TestRequestsCannotReuseANameOnTheProviderAccount(t *testing.T) {
	ts := newTestServer(t)
	ts.connectAs(t, "alice", "staff")
	ts.fake.instances["taken"] = upRequest{name: "taken"}
	code, _, stderr := runHi("compute", "up", "--on", "runpod", "--gpu", "rtx-4090", "--name", "taken",
		"--max", "1h", "--reason", "x", "--yes", "--no-wait")
	if code == 0 || code == exitPending || !strings.Contains(stderr, "already exists") {
		t.Fatalf("a request reused a pod's name: code %d, stderr %s", code, stderr)
	}
}

func TestAStartInterruptedByARestartFails(t *testing.T) {
	ts := newTestServer(t)
	ts.server.state.Requests["r-mid"] = &serverRequest{ID: "r-mid", Kind: "compute", State: "starting", Name: "mid"}
	ts.server.mu.Lock()
	ts.server.saveLocked()
	ts.server.mu.Unlock()
	reopened, err := openServer(ts.dir, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if request := reopened.state.Requests["r-mid"]; request.State != "failed" || !strings.Contains(request.Error, "restarted") {
		t.Fatalf("after a restart: %+v", request)
	}
}

func TestMaskedInputEchoesStarsAndHandlesEditing(t *testing.T) {
	var echo bytes.Buffer
	// Typed "abc", Backspace, an arrow key, a bracketed paste of "de", Enter.
	got, err := readMasked(strings.NewReader("abc\x7f\x1b[D\x1b[200~de\x1b[201~\rignored"), &echo)
	if err != nil || string(got) != "abde" {
		t.Fatalf("got %q, %v", got, err)
	}
	if echo.String() != "***\b \b**" {
		t.Fatalf("echo %q", echo.String())
	}
	if _, err := readMasked(strings.NewReader("ab\x03"), &echo); err == nil {
		t.Fatal("Ctrl-C did not cancel")
	}
}

func TestProviderAddWorksBeforeTheServerRuns(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "server")
	previous := serverKeyCheck
	serverKeyCheck = map[string]func(string) error{"runpod": func(key string) error { return nil }}
	defer func() { serverKeyCheck = previous }()
	t.Setenv("RUNPOD_API_KEY", "")

	if code, _, stderr := runHi("server", "init", "--listen", "127.0.0.1:7474", "--dir", dir, "--owner", "U07OWNER1", "--email", "olga@example.com"); code != 0 {
		t.Fatalf("init: %s", stderr)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"server", "provider", "add", "runpod", "--dir", dir}, strings.NewReader("rpa_secret\n"), &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "Saved the runpod key") || strings.Contains(stdout.String(), "rpa_secret") {
		t.Fatalf("provider add: %d\n%s%s", code, stdout.String(), stderr.String())
	}
	server, err := openServer(dir, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if server.keys["runpod"] != "rpa_secret" || server.providers["runpod"] == nil {
		t.Fatalf("the key was not stored: %v", server.keys)
	}
	info, _ := os.Stat(filepath.Join(dir, "keys.json"))
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("keys.json mode %v", info.Mode().Perm())
	}
	code = run([]string{"server", "provider", "add", "runpd", "--dir", dir}, strings.NewReader("x\n"), &stdout, &stderr)
	if code != 2 {
		t.Fatalf("a misspelled provider was accepted: %d", code)
	}
}

func TestSoldOutHardwareIsReplacedWithinTheApprovedPrice(t *testing.T) {
	ts := newTestServer(t)
	ts.connectAs(t, "alice", "staff")
	ts.fake.soldOut["l4"] = true
	runHi("compute", "up", "--on", "runpod", "--gpu", "l4", "--name", "swap", "--max", "1h", "--reason", "x", "--yes", "--no-wait")
	id := ts.pending(t, "compute")
	if _, err := ts.server.decide(id, "bob", true, "", ""); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runHi("compute", "requests", id, "--wait", "--timeout", "5s")
	if code != 0 || !strings.Contains(stdout, "swap is running on rtx-3090 ($0.50/h); the approved l4 ($0.49/h) was sold out") {
		t.Fatalf("replacement: code %d\n%s%s", code, stdout, stderr)
	}
	if started, ok := ts.fake.started("swap"); !ok || started.hardware.name != "rtx-3090" {
		t.Fatalf("started %+v", started)
	}
	if lease := ts.server.state.Leases["swap"]; lease.Hardware != "rtx-3090" || lease.Rate != "$0.50/h" {
		t.Fatalf("lease %+v", lease)
	}
}

func TestSoldOutHardwareFailsWhenNothingFitsThePriceBound(t *testing.T) {
	ts := newTestServer(t)
	ts.connectAs(t, "alice", "staff")
	ts.server.fallback = priceBound{factor: 1.01}
	ts.fake.soldOut["l4"] = true
	runHi("compute", "up", "--on", "runpod", "--gpu", "l4", "--name", "nope", "--max", "1h", "--reason", "x", "--yes", "--no-wait")
	id := ts.pending(t, "compute")
	if _, err := ts.server.decide(id, "bob", true, "", ""); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := runHi("compute", "requests", id, "--wait", "--timeout", "5s")
	if code != 1 || !strings.Contains(stderr, "costs at most $0.49/h") {
		t.Fatalf("code %d, stderr %s", code, stderr)
	}
	if _, ok := ts.fake.started("nope"); ok {
		t.Fatal("a replacement above the price bound started")
	}
}

func TestAuditEntriesStayOnOneLine(t *testing.T) {
	ts := newTestServer(t)
	ts.server.audit("server", "failed to start", "r-1", "first line\nsecond line")
	data, _ := os.ReadFile(filepath.Join(ts.dir, "audit.jsonl"))
	if !strings.Contains(string(data), `"detail":"first line · second line"`) {
		t.Fatalf("audit: %s", data)
	}
}

func TestPriceBoundGivesCheapHardwareMoreRoom(t *testing.T) {
	bound := priceBound{factor: 2, extra: 1}
	for price, want := range map[float64]float64{0.24: 1.24, 0.49: 1.49, 1.00: 2.00, 3.49: 6.98} {
		if got := bound.ceiling(price); got < want-1e-9 || got > want+1e-9 {
			t.Fatalf("ceiling(%.2f) = %.2f, want %.2f", price, got, want)
		}
	}
	if (priceBound{factor: 1, extra: 0}).enabled() {
		t.Fatal("factor 1 and extra 0 should turn replacements off")
	}
}

func TestCheapSoldOutHardwareCanJumpToAMuchPricierReplacement(t *testing.T) {
	ts := newTestServer(t)
	ts.connectAs(t, "alice", "staff")
	ts.fake.soldOut["l4"] = true
	ts.fake.soldOut["rtx-3090"] = true
	// Only rtx-4090 at $0.74 and a100 at $1.99 are free; the bound for $0.49 is $1.49.
	runHi("compute", "up", "--on", "runpod", "--gpu", "l4", "--name", "jump", "--max", "1h", "--reason", "x", "--yes", "--no-wait")
	id := ts.pending(t, "compute")
	ts.server.decide(id, "bob", true, "", "")
	if code, stdout, stderr := runHi("compute", "requests", id, "--wait", "--timeout", "5s"); code != 0 ||
		!strings.Contains(stdout, "running on rtx-4090") {
		t.Fatalf("code %d\n%s%s", code, stdout, stderr)
	}
}

func TestManagedListsKeepEachProvidersOwnInstances(t *testing.T) {
	ts := newTestServer(t)
	other := newFakeManaged()
	ts.server.providers["shadeform"] = &namedFake{fakeManaged: other, label: "shadeform"}
	ts.connectAs(t, "alice", "staff")
	now := time.Now()
	ts.server.state.Leases["only-sf"] = &serverLease{Name: "only-sf", Provider: "shadeform", User: "alice",
		Hardware: "a4000", Started: now, Deadline: now.Add(time.Hour)}
	code, stdout, _ := runHi("compute", "ls")
	if code != 0 || strings.Count(stdout, "only-sf") != 1 || !strings.Contains(stdout, "only-sf  shadeform") {
		t.Fatalf("ls:\n%s", stdout)
	}
}

// namedFake is a fake managed provider under another name.
type namedFake struct {
	*fakeManaged
	label string
}

func (n *namedFake) name() string { return n.label }

// A start that fails after the provider made the machine leaves nothing
// behind: hi stops it, or keeps it tracked and stops it once it can, and
// never says it runs without a request.
func TestFailedStartIsCleanedUp(t *testing.T) {
	ts := newTestServer(t)
	now := time.Now()
	ts.fake.failAfterCreate = true
	request := serverRequest{ID: "r-fail", Kind: "compute", State: "starting", User: "sam", Provider: "runpod", Hardware: "l4", Rate: "$0.49/h", Name: "orphan", MaxSeconds: 3600, Created: now}
	ts.server.state.Requests["r-fail"] = &request
	ts.server.start(request)
	if _, there := ts.fake.instances["orphan"]; there || ts.server.state.Requests["r-fail"].State != "failed" {
		t.Fatalf("left behind: %v %s", ts.fake.instances, ts.server.state.Requests["r-fail"].State)
	}
	// The stop fails too: a cleanup lease keeps it, and reconcile stops it.
	ts.fake.stopFails = true
	request2 := request
	request2.ID, request2.Name = "r-fail2", "orphan2"
	ts.server.state.Requests["r-fail2"] = &request2
	ts.server.start(request2)
	if lease := ts.server.state.Leases["orphan2"]; lease == nil || lease.State != "cleanup" {
		t.Fatalf("no cleanup lease: %+v", ts.server.state.Leases)
	}
	ts.server.reconcile()
	if _, there := ts.fake.instances["orphan2"]; !there {
		t.Fatal("gone while the provider refused")
	}
	ts.fake.stopFails = false
	ts.server.reconcile()
	if _, there := ts.fake.instances["orphan2"]; there || ts.server.state.Leases["orphan2"] != nil {
		t.Fatalf("not cleaned up: %v %v", ts.fake.instances, ts.server.state.Leases)
	}
	audit, _ := os.ReadFile(filepath.Join(ts.dir, "audit.jsonl"))
	if strings.Contains(string(audit), "unleased instance") || strings.Count(string(audit), `"cleaned up"`) != 2 {
		t.Fatalf("audit:\n%s", audit)
	}
}

// A long list goes in sections Slack takes, under 3000 characters each,
// with what doesn't fit counted.
func TestSlackLineSections(t *testing.T) {
	var lines []string
	for i := range 1000 {
		lines = append(lines, fmt.Sprintf("*user%03d* · laptop-%03d · seen 2h ago · hi v2.6.104", i, i))
	}
	blocks := slackLineSections(lines, 10)
	if len(blocks) != 10 {
		t.Fatalf("%d blocks", len(blocks))
	}
	total := 0
	for _, block := range blocks {
		text := block.(*slack.SectionBlock).Text.Text
		if len(text) >= slackSectionMax {
			t.Fatalf("a section of %d characters", len(text))
		}
		total += strings.Count(text, "\n") + 1
	}
	if last := blocks[9].(*slack.SectionBlock).Text.Text; !strings.HasPrefix(last, "…and ") {
		t.Fatalf("the last block: %q", last)
	}
	if got := slackLineSections(lines[:3], 10); len(got) != 1 {
		t.Fatalf("three lines in %d blocks", len(got))
	}
}

// Removing a provider removes its key, and only a provider's: the AI's
// key is in the same file, and a name that isn't there says so.
func TestServerProviderRemoveTakesOnlyProviders(t *testing.T) {
	ts := newTestServer(t)
	ts.server.mu.Lock()
	ts.server.keys[serverAIKeyName] = "sk-or-team"
	ts.server.keys["runpod"] = "rpa_team"
	ts.server.mu.Unlock()
	handler := ts.server.adminHandler()
	remove := func(name string) int {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodDelete, "/admin/providers/"+name+"?as=olga", nil))
		return recorder.Code
	}
	if code := remove(serverAIKeyName); code != http.StatusBadRequest {
		t.Fatalf("removing the AI's key as a provider: %d", code)
	}
	if code := remove("runpdo"); code != http.StatusBadRequest {
		t.Fatalf("a misspelt provider: %d", code)
	}
	if code := remove("shadeform"); code != http.StatusNotFound {
		t.Fatalf("a provider with no key: %d", code)
	}
	if code := remove("runpod"); code != http.StatusOK {
		t.Fatalf("runpod: %d", code)
	}
	ts.server.mu.Lock()
	defer ts.server.mu.Unlock()
	if ts.server.keys[serverAIKeyName] != "sk-or-team" || ts.server.keys["runpod"] != "" {
		t.Fatalf("keys: %v", ts.server.keys)
	}
}

// A member's activity is theirs and what is done to theirs: not another
// user's because a name has theirs in it.
func TestServerLiveActivityIsTheMembers(t *testing.T) {
	ts := newTestServer(t)
	ts.server.mu.Lock()
	ts.server.state.Leases["al-run"] = &serverLease{Name: "al-run", User: "al", Provider: "runpod"}
	ts.server.mu.Unlock()
	ts.server.feed.add(liveEvent{Time: computeNow(), Text: "alice requested runpod/rtx-4090", User: "alice", Subject: "r-9"})
	ts.server.feed.add(liveEvent{Time: computeNow(), Text: "olga stopped al-run", User: "olga", Subject: "al-run"})
	ts.server.feed.add(liveEvent{Time: computeNow(), Text: "al opened ssh", User: "al"})
	snapshot := ts.server.liveSnapshot("al")
	var texts []string
	for _, event := range snapshot.Activity {
		texts = append(texts, event.Text)
	}
	if strings.Join(texts, "|") != "al opened ssh|olga stopped al-run" {
		t.Fatalf("al's activity: %q", texts)
	}
}

// The provider keys load again when the vault opens, while the server
// answers: the two don't write and read the providers at once (the race
// detector fails this test if they do).
func TestServerKeysLoadWhileTheServerAnswers(t *testing.T) {
	ts := newTestServer(t)
	if err := writeSecretFile(serverKeysSecret(ts.dir), []byte(`{"runpod": "rp-test"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 200 {
			ts.server.providerSnapshot()
			ts.server.provider("runpod")
		}
	}()
	for range 200 {
		if err := ts.server.loadKeys(); err != nil {
			t.Fatal(err)
		}
	}
	<-done
	if _, err := ts.server.provider("runpod"); err != nil {
		t.Fatal(err)
	}
}

// A new request whose short ID is taken gets another: it doesn't write
// over the request that has it.
func TestServerRequestIDTakenIsMadeAgain(t *testing.T) {
	ts := newTestServer(t)
	s := ts.server
	s.mu.Lock()
	defer s.mu.Unlock()
	first := &serverRequest{ID: "r-0a0b0c", Kind: "compute", State: "pending", User: "alice"}
	second := &serverRequest{ID: "r-0a0b0c", Kind: "compute", State: "pending", User: "bob"}
	s.keepRequestLocked(first)
	s.keepRequestLocked(second)
	if s.state.Requests["r-0a0b0c"] != first || second.ID == first.ID || !strings.HasPrefix(second.ID, "r-") || s.state.Requests[second.ID] != second {
		t.Fatal(first.ID, second.ID)
	}
}

// What a server says to give ssh is a port and a few settings: nothing
// that runs a program on this device.
func TestManagedSSHOptionsFromTheServer(t *testing.T) {
	good := []string{"-p", "2222", "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "LogLevel=ERROR", "-o", "ServerAliveInterval=30"}
	if err := managedSSHOptionsKnown(good, "root@10.0.0.9"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]string{
		{"-o", "ProxyCommand=touch x"},
		{"-o", "LocalCommand=touch x"},
		{"-o", "proxycommand=touch x"},
		{"-oProxyCommand=touch x", "x"},
		{"-F", "/tmp/config"},
		{"-p", "22;x"},
		{"-p"},
	} {
		if err := managedSSHOptionsKnown(bad, "root@10.0.0.9"); err == nil {
			t.Errorf("%q was passed on", bad)
		}
	}
	if err := managedSSHOptionsKnown(nil, "-oProxyCommand=x"); err == nil {
		t.Error("a destination that is an option was passed on")
	}
}

// Only so many asks to join wait for an admin: more are refused, not
// kept, until an admin answers some.
func TestEnrollAsksWaitingAreCapped(t *testing.T) {
	ts := newTestServer(t)
	saved := serverMaxPendingEnrolls
	serverMaxPendingEnrolls = 3
	defer func() { serverMaxPendingEnrolls = saved }()
	ask := func(user string) int {
		_, key, _ := ed25519.GenerateKey(nil)
		body, _ := json.Marshal(apiEnroll{User: user, Hostname: "laptop"})
		request, _ := http.NewRequest(http.MethodPost, ts.url+"/v1/enroll", bytes.NewReader(body))
		signRequest(request, key, body)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response.StatusCode
	}
	for i := range 3 {
		if code := ask(fmt.Sprintf("user%d", i)); code != http.StatusAccepted {
			t.Fatalf("ask %d: %d", i, code)
		}
	}
	if code := ask("user9"); code != http.StatusTooManyRequests {
		t.Fatalf("the ask past the cap: %d", code)
	}
	ts.server.mu.Lock()
	kept := len(ts.server.state.Requests)
	ts.server.mu.Unlock()
	if kept != 3 {
		t.Fatalf("%d requests kept", kept)
	}
	// A request larger than the server takes says so, not "bad signature".
	_, key, _ := ed25519.GenerateKey(nil)
	big := bytes.Repeat([]byte("x"), int(serverMaxBody)+10)
	request, _ := http.NewRequest(http.MethodPost, ts.url+"/v1/enroll", bytes.NewReader(big))
	signRequest(request, key, big)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	answer, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized || !strings.Contains(string(answer), "larger than the server takes") {
		t.Fatalf("%d %s", response.StatusCode, answer)
	}
	// An answer makes room.
	if _, err := ts.server.decide(ts.pending(t, "enroll"), "bob", false, "", ""); err != nil {
		t.Fatal(err)
	}
	if code := ask("user9"); code != http.StatusAccepted {
		t.Fatalf("after an answer: %d", code)
	}
}

// Ended requests leave the server's state after 90 days. What waits, what
// a lease or a served model names, and what started a machine (the
// spend of past months) stays.
func TestReconcileForgetsRequestsThatEndedLongAgo(t *testing.T) {
	ts := newTestServer(t)
	now := time.Now()
	old := now.Add(-100 * 24 * time.Hour)
	add := func(request serverRequest) {
		ts.server.state.Requests[request.ID] = &request
	}
	add(serverRequest{ID: "e-denied", Kind: "enroll", State: "denied", Created: old, DecidedAt: old})
	add(serverRequest{ID: "e-expired", Kind: "enroll", State: "expired", Created: old})
	add(serverRequest{ID: "e-approved", Kind: "enroll", State: "approved", Created: old, DecidedAt: old})
	add(serverRequest{ID: "e-recent", Kind: "enroll", State: "denied", Created: old, DecidedAt: now.Add(-24 * time.Hour)})
	add(serverRequest{ID: "c-ran", Kind: "compute", State: "stopped", Created: old, Started: old, Ended: old.Add(time.Hour)})
	add(serverRequest{ID: "c-failed", Kind: "compute", State: "failed", Created: old, DecidedAt: old})
	add(serverRequest{ID: "c-leased", Kind: "compute", State: "approved", Created: old, DecidedAt: old})
	ts.fake.instances["long"] = upRequest{name: "long"}
	ts.server.state.Leases["long"] = &serverLease{Name: "long", Provider: "runpod", User: "alice", Request: "c-leased",
		Started: now.Add(-time.Hour), Deadline: now.Add(time.Hour)}

	ts.server.reconcile()

	ts.server.mu.Lock()
	defer ts.server.mu.Unlock()
	var kept []string
	for id := range ts.server.state.Requests {
		kept = append(kept, id)
	}
	slices.Sort(kept)
	if want := []string{"c-leased", "c-ran", "e-recent"}; !slices.Equal(kept, want) {
		t.Fatalf("kept %v, want %v", kept, want)
	}
}

// Anyone who reaches the listener can sign a request with a key they just
// made. The server remembers only so many of those at once, and a device
// it knows is not held up by them.
func TestServerCapsRequestsFromUnknownKeys(t *testing.T) {
	ts := newTestServer(t)
	ts.connectAs(t, "alice", "staff")
	known, err := loadDeviceKey(false)
	if err != nil {
		t.Fatal(err)
	}
	saved := serverMaxStrangerNonces
	// alice's device was unknown when it asked to join: that one counts.
	ts.server.mu.Lock()
	before := len(ts.server.nonces)
	serverMaxStrangerNonces = ts.server.strangers + 3
	ts.server.mu.Unlock()
	t.Cleanup(func() { serverMaxStrangerNonces = saved })
	verify := func(key ed25519.PrivateKey) error {
		request := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
		signRequest(request, key, nil)
		_, _, err := ts.server.verifyRequest(request, 1<<20)
		return err
	}
	_, stranger, _ := ed25519.GenerateKey(nil)
	for i := 0; i < 3; i++ {
		if err := verify(stranger); err != nil {
			t.Fatal(err)
		}
	}
	if err := verify(stranger); err == nil || !strings.Contains(err.Error(), "machines it doesn't know") {
		t.Fatalf("the fourth from an unknown key: %v", err)
	}
	if err := verify(known); err != nil {
		t.Fatalf("a known device was held up: %v", err)
	}
	ts.server.mu.Lock()
	size := len(ts.server.nonces)
	ts.server.mu.Unlock()
	if size != before+3+1 { // the three, and the known device's one
		t.Fatalf("%d nonces kept, %d before", size, before)
	}
}
