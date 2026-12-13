package cli

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeAgents is a machine with Claude Code and Hermes behind and Codex
// not installed; an update brings an agent to its newest, unless it fails.
func fakeAgents(t *testing.T, failing string) (*map[string]string, *[]string) {
	t.Helper()
	var mu sync.Mutex
	installed := map[string]string{"claude": "2.1.329", "hermes": "0.23.0", "hindsight": "1.3.2"}
	newest := map[string]string{"claude": "2.1.332", "codex": "0.172.0", "hermes": "0.23.5", "hindsight": "1.3.4"}
	var ran []string
	path, version, latest, run := agentPath, agentInstalledVersion, agentNewest, agentRunUpdate
	hindsightInstalled, hindsightUpdate := appHindsightInstalled, appHindsightUpdate
	appHindsightInstalled = func() string {
		mu.Lock()
		defer mu.Unlock()
		return installed["hindsight"]
	}
	appHindsightUpdate = func(version string, stdout io.Writer) error {
		mu.Lock()
		defer mu.Unlock()
		ran = append(ran, "hindsight "+version)
		if failing == "hindsight" {
			return errors.New("podman pull: no such image")
		}
		installed["hindsight"] = version
		return nil
	}
	agentPath = func(id string) string {
		mu.Lock()
		defer mu.Unlock()
		if installed[id] == "" {
			return ""
		}
		return "/home/hi/.local/bin/" + id
	}
	agentInstalledVersion = func(path string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		return installed[path[strings.LastIndex(path, "/")+1:]], nil
	}
	agentNewest = func(tool agentTool) (string, error) {
		if tool.id == "hermes" && failing == "github" {
			return "", errors.New("GitHub can't be reached")
		}
		return newest[tool.id], nil
	}
	agentRunUpdate = func(path string, args []string, stdout io.Writer) error {
		mu.Lock()
		defer mu.Unlock()
		id := path[strings.LastIndex(path, "/")+1:]
		ran = append(ran, id+" "+strings.Join(args, " "))
		if id == failing {
			return errors.New("exit status 1")
		}
		installed[id] = newest[id]
		return nil
	}
	t.Cleanup(func() {
		agentPath, agentInstalledVersion, agentNewest, agentRunUpdate = path, version, latest, run
		appHindsightInstalled, appHindsightUpdate = hindsightInstalled, hindsightUpdate
	})
	return &installed, &ran
}

func TestAgentVersions(t *testing.T) {
	fakeAgents(t, "")
	got := readAgentVersions()
	want := []agentVersion{
		{ID: "claude", Name: "Claude Code", Installed: "2.1.329", Newest: "2.1.332", Update: true},
		{ID: "codex", Name: "Codex"},
		{ID: "hermes", Name: "Hermes", Installed: "0.23.0", Newest: "0.23.5", Update: true},
		{ID: "hindsight", Name: "Hindsight", Installed: "1.3.2", Newest: "1.3.4", Update: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("versions = %+v\nwant %+v", got, want)
	}
	var out bytes.Buffer
	if err := agentVersionsCommand(nil, &out); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"Claude Code 2.1.329: 2.1.332 is out", "Codex: not installed (hi install codex)", "Hermes 0.23.0: 0.23.5 is out", "Hindsight 1.3.2: 1.3.4 is out"} {
		if !strings.Contains(out.String(), line) {
			t.Fatalf("hi agent versions = %q, want %q", out.String(), line)
		}
	}

	for text, want := range map[string]string{
		"2.1.332 (Claude Code)": "2.1.332",
		"codex-cli 0.171.0":     "0.171.0",
		"⚠ A previous `hermes update` pulled new code\nHermes Agent v0.23.0 (2026.9.24) · stable · local 2bd378ed1b8d": "0.23.0",
	} {
		if match := agentVersionPattern.FindStringSubmatch(text); match == nil || match[1] != want {
			t.Fatalf("version of %q = %v, want %s", text, match, want)
		}
	}
	if !agentOlder("0.9.0", "0.23.5") || agentOlder("2.1.332", "2.1.332") || agentOlder("1.10.0", "1.9.9") {
		t.Fatal("agentOlder compares the numbers, not the text")
	}
}

func TestAgentUpdate(t *testing.T) {
	installed, ran := fakeAgents(t, "")
	var out bytes.Buffer
	if err := agentUpdateCommand([]string{"--no-restart"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if want := []string{"claude update", "hermes update --yes --no-gateway-restart", "hindsight 1.3.4"}; !reflect.DeepEqual(*ran, want) {
		t.Fatalf("ran %q, want %q", *ran, want)
	}
	for _, line := range []string{"Updating Claude Code 2.1.329 to 2.1.332:", "Claude Code is now 2.1.332.", "Hermes is now 0.23.5.",
		"Hindsight is now 1.3.4.", "Updated Claude Code 2.1.332, Hermes 0.23.5, Hindsight 1.3.4.", "hi agent restart --dev"} {
		if !strings.Contains(out.String(), line) {
			t.Fatalf("output = %q, want %q", out.String(), line)
		}
	}
	if (*installed)["claude"] != "2.1.332" {
		t.Fatal("not updated")
	}
	if !fileExists(agentsUpdatedFile()) {
		t.Fatal("the server isn't told of the update")
	}

	// Up to date: nothing runs.
	*ran = nil
	out.Reset()
	if err := agentUpdateCommand([]string{"--no-restart"}, strings.NewReader(""), &out); err != nil || len(*ran) != 0 || !strings.Contains(out.String(), "Claude Code 2.1.332 is the newest.") || strings.Contains(out.String(), "Updated") {
		t.Fatalf("up to date: %v, ran %q, %q", err, *ran, out.String())
	}

	if err := agentUpdateCommand([]string{"--restart", "--no-restart"}, nil, io.Discard); err == nil {
		t.Fatal("--restart with --no-restart is refused")
	}
}

func TestAgentUpdateGoesOnPastOneThatFails(t *testing.T) {
	_, ran := fakeAgents(t, "claude")
	var out bytes.Buffer
	err := agentUpdateCommand([]string{"--no-restart"}, strings.NewReader(""), &out)
	if err == nil || !strings.Contains(err.Error(), "Claude Code didn't update") {
		t.Fatalf("err = %v", err)
	}
	if len(*ran) != 3 || !strings.Contains(out.String(), "Hermes is now 0.23.5.") || !strings.Contains(out.String(), "Updated Hermes 0.23.5, Hindsight 1.3.4.") {
		t.Fatalf("ran %q, output %q", *ran, out.String())
	}
}

func TestAgentUpdateWhenTheNewVersionCantBeRead(t *testing.T) {
	// Hermes' first --version after an update can be slow: the update
	// went well all the same.
	fakeAgents(t, "")
	read := agentInstalledVersion
	var hermesReads atomic.Int32
	agentInstalledVersion = func(path string) (string, error) {
		if strings.HasSuffix(path, "/hermes") && hermesReads.Add(1) > 1 {
			return "", errors.New("hermes --version: signal: killed")
		}
		return read(path)
	}
	var out bytes.Buffer
	if err := agentUpdateCommand([]string{"--no-restart"}, strings.NewReader(""), &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "Hermes updated, but its version can't be read now") || !strings.Contains(out.String(), ", Hermes, Hindsight 1.3.4. A running box") {
		t.Fatalf("output = %q", out.String())
	}
}

func TestAgentUpdateWithoutTheNewest(t *testing.T) {
	// GitHub didn't answer: Hermes' own updater finds out.
	_, ran := fakeAgents(t, "github")
	var out bytes.Buffer
	if err := agentUpdateCommand([]string{"--no-restart"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(*ran, "hermes update --yes --no-gateway-restart") || !strings.Contains(out.String(), "Updating Hermes 0.23.0:\n") {
		t.Fatalf("ran %q, output %q", *ran, out.String())
	}
}

func TestAgentRestartApps(t *testing.T) {
	setupAppTest(t)
	writeAppForAdmin(t, testAppConfig())
	stopped := testAppConfig()
	stopped.Name = "stopped"
	writeAppForAdmin(t, stopped)
	var calls []string
	systemctl := appSystemctl
	appSystemctl = func(args ...string) (string, error) {
		calls = append(calls, strings.Join(args, " "))
		switch {
		case args[0] == "is-active" && args[1] == appUnitName("payments"):
			return "active", nil
		case args[0] == "is-active":
			return "inactive", nil
		case args[0] == "show":
			return "4242", nil
		}
		return "", nil
	}
	t.Cleanup(func() { appSystemctl = systemctl })
	var out bytes.Buffer
	if err := agentRestartCommand(nil, &out); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(calls, "restart "+appUnitName("payments")) || slices.Contains(calls, "restart "+appUnitName("stopped")) {
		t.Fatalf("systemctl %q: only the running app restarts", calls)
	}
	if !strings.Contains(out.String(), "Restarting app payments") || !strings.Contains(out.String(), "Done:") {
		t.Fatalf("output = %q", out.String())
	}
	if err := agentRestartCommand([]string{"now"}, io.Discard); err == nil {
		t.Fatal("an argument is refused")
	}
}

func TestAdminAgents(t *testing.T) {
	a := setupAdminTest(t)
	cookie := a.signIn(t, "Olga")
	var versions []agentVersion
	if code := a.get(t, cookie, "/api/agents?fresh=1", &versions); code != http.StatusOK || len(versions) != 2 || !versions[0].Update {
		t.Fatalf("GET /api/agents: %d %+v", code, versions)
	}
	var state adminStateView
	if code := a.get(t, cookie, "/api/state", &state); code != http.StatusOK || len(state.Agents) != 2 {
		t.Fatalf("the state's agents: %d %+v", code, state.Agents)
	}
	// An update run on the machine, not from this page: the server's next
	// ask reads the versions again, not an hour later.
	agentVersionCache.mu.Lock()
	agentVersionsRead = func() []agentVersion {
		return []agentVersion{{ID: "claude", Name: "Claude Code", Installed: "2.1.332", Newest: "2.1.332"}, {ID: "codex", Name: "Codex"}}
	}
	agentVersionCache.mu.Unlock()
	if a.get(t, cookie, "/api/state", &state); state.Agents[0].Installed != "2.1.329" {
		t.Fatal("read again without an update:", state.Agents[0])
	}
	os.MkdirAll(hiShareDir(), 0o700)
	os.WriteFile(agentsUpdatedFile(), nil, 0o600)
	later := time.Now().Add(time.Second)
	os.Chtimes(agentsUpdatedFile(), later, later)
	for i := 0; ; i++ {
		if a.get(t, cookie, "/api/state", &state); state.Agents[0].Installed == "2.1.332" {
			break
		}
		if i == 200 {
			t.Fatal("still the versions before the update:", state.Agents[0])
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, c := range []struct {
		body map[string]any
		args []string
	}{
		{map[string]any{"action": "update"}, []string{"agent", "update", "--no-restart"}},
		{map[string]any{"action": "restart"}, []string{"agent", "restart"}},
		{map[string]any{"action": "restart", "dev": true}, []string{"agent", "restart", "--dev"}},
	} {
		var job adminJob
		if code := a.post(t, cookie, "/api/agents", c.body, &job); code != http.StatusOK || !reflect.DeepEqual(job.Args, c.args) || job.By != "Olga" {
			t.Fatalf("POST %v: %d %+v", c.body, code, job)
		}
	}
	if code := a.post(t, cookie, "/api/agents", map[string]any{"action": "remove"}, nil); code != http.StatusBadRequest {
		t.Fatalf("an unknown action: %d", code)
	}
}

func TestAgentUpdateHindsight(t *testing.T) {
	// Hindsight failing doesn't stop the others; without its newest
	// version known, it isn't moved.
	installed, _ := fakeAgents(t, "hindsight")
	var out bytes.Buffer
	err := agentUpdateCommand([]string{"--no-restart"}, strings.NewReader(""), &out)
	if err == nil || !strings.Contains(err.Error(), "Hindsight didn't update") || (*installed)["hindsight"] != "1.3.2" || (*installed)["hermes"] != "0.23.5" {
		t.Fatalf("err = %v, installed %v, output %q", err, *installed, out.String())
	}

	// A machine without the image: not listed as to update.
	fakeAgents(t, "")
	appHindsightInstalled = func() string { return "" }
	for _, v := range readAgentVersions() {
		if v.ID == "hindsight" && (v.Installed != "" || v.Update) {
			t.Fatalf("hindsight = %+v", v)
		}
	}
	out.Reset()
	agentVersionsCommand(nil, &out)
	if !strings.Contains(out.String(), "Hindsight: not on this machine") {
		t.Fatalf("versions = %q", out.String())
	}
}
