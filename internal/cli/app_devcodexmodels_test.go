package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodexFamily(t *testing.T) {
	for model, want := range map[string]string{"gpt-6.2-astra": "astra", "openai/gpt-6.2-astra": "astra", "gpt-astra-latest": "astra", "~openai/gpt-sol-latest": "sol",
		"gpt-6-luna": "luna", "gpt-6.1-terra": "terra", "codex-auto-review": "", "gpt-reserve": "", "": "", "claude-opus-5-5": ""} {
		if got := appCodexFamily(model); got != want {
			t.Errorf("%q: %q, not %q", model, got, want)
		}
	}
}

// TestDevCodexModels: all but Astra unless the admins say; the server's
// list, an app's own, and the Codex role's model always; and a new Codex
// workspace on the role's model and effort, without the last pick.
func TestDevCodexModels(t *testing.T) {
	setupServerModelsTest(t)
	config := testTeamConfig()
	config.Members = map[string]appMember{"lead": {Agent: "hermes"}, "reviewer": {Agent: "codex", Model: "gpt-6-luna", Effort: "high"}}
	writeTeamForAdmin(t, config)
	if models, own := appDevAllowedCodex(config); own || strings.Join(models, ",") != "sol,terra,luna" {
		t.Fatalf("default %v", models)
	}
	if blocked := appDevCodexBlocked(config); strings.Join(blocked, ",") != "astra" {
		t.Fatalf("blocked %v", blocked)
	}
	if command := appDevCodexStartCommand(config, "Work on task #1"); command != "codex -m gpt-6-luna -c 'model_reasoning_effort=high' 'Work on task #1'" {
		t.Fatalf("command %q", command)
	}
	// The server's: Sol only, and the role's Luna.
	if _, err := adminSetHiModel(adminOrgChange{Action: "dev", Codex: true, Models: []string{"sol"}}, "Olga"); err != nil {
		t.Fatal(err)
	}
	if blocked := appDevCodexBlocked(config); strings.Join(blocked, ",") != "terra,astra" {
		t.Fatalf("server's blocked %v", blocked)
	}
	if _, err := adminSetHiModel(adminOrgChange{Action: "dev", Codex: true, Models: []string{"opus"}}, "Olga"); err == nil {
		t.Fatal("took a Claude model for Codex")
	}
	// Claude's list stays as it was.
	if models := serverDevModels(); strings.Join(models, ",") != "opus,sonnet,haiku" {
		t.Fatalf("Claude's %v", models)
	}
	// One app's own, with Astra; the proxy's file follows.
	var out bytes.Buffer
	if err := appModelsCommand([]string{config.Name, "allow-codex", "astra,sol"}, &out); err != nil {
		t.Fatal(err)
	}
	config, _ = loadTeam(config.Name)
	if strings.Join(config.DevCodexModels, ",") != "sol,astra" || !strings.Contains(out.String(), "Codex models: sol, luna, astra (its own list)") {
		t.Fatalf("own %v\n%s", config.DevCodexModels, out.String())
	}
	if blocked := boxDevCodexBlocked(filepath.Join(appKeysDir(config.Name), appDevModelsFile)); strings.Join(blocked, ",") != "terra" {
		t.Fatalf("the proxy's file: %v", blocked)
	}
	appModelsCommand([]string{config.Name, "allow-codex", "server"}, &out)
	if config, _ = loadTeam(config.Name); config.DevCodexModels != nil {
		t.Fatalf("still its own: %v", config.DevCodexModels)
	}
	// Without a role's model, Codex's own first, and /model's last pick
	// forgotten; the rest of config.toml stays.
	config.Members = map[string]appMember{"lead": {Agent: "hermes"}}
	if command := appDevCodexStartCommand(config, "x"); command != "codex -c 'model_reasoning_effort=medium' x" {
		t.Fatalf("command %q", command)
	}
	home := appDevHome(config.Name)
	path := filepath.Join(home, ".codex", "config.toml")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte("approval_policy = \"never\"\nmodel = \"gpt-6.2-astra\"\nmodel_reasoning_effort = \"xhigh\"\nmodel_provider = \"hi\"\n\n[model_providers.hi]\nname = \"hi\"\nmodel = \"kept\"\n"), 0o600)
	if err := appDevCodexForget(config.Name); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "approval_policy = \"never\"\nmodel_provider = \"hi\"\n\n[model_providers.hi]\nname = \"hi\"\nmodel = \"kept\"\n" {
		t.Fatalf("config.toml:\n%s", data)
	}
}

// TestBoxDevModelsGate: the dev box's proxy refuses a turned-off family
// before ChatGPT sees it, lets the rest and Codex's own models through,
// and takes the turned-off ones out of Codex's list.
func TestBoxDevModelsGate(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, appDevModelsFile)
	var log bytes.Buffer
	var seen []string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = append(seen, r.Method+" "+r.URL.Path+" "+string(body)+" "+r.Header.Get("Accept-Encoding"))
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Header().Set("ETag", `"abc"`)
			w.Write([]byte(`{"models":[{"slug":"gpt-6.2-sol","priority":1},{"slug":"gpt-6.2-astra","priority":2},{"slug":"codex-auto-review"}],"etag":"x"}`))
			return
		}
		w.Write([]byte("ok"))
	})
	gate := newBoxDevModelsGate(file, next, &boxNetworkLog{file: &log})
	call := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		gate.ServeHTTP(w, r)
		return w
	}
	// Without the file, all goes through.
	if w := call("POST", chatGPTPath+"responses", `{"model":"gpt-6.2-astra"}`); w.Body.String() != "ok" {
		t.Fatalf("without a list: %d %s", w.Code, w.Body)
	}
	os.WriteFile(file, []byte(`{"codex_blocked":["astra"]}`), 0o600)
	seen = nil
	if w := call("POST", chatGPTPath+"responses", `{"model":"gpt-6.2-astra","input":[]}`); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "don't let this app's developers use gpt-6.2-astra") {
		t.Fatalf("astra: %d %s", w.Code, w.Body)
	}
	if len(seen) != 0 || !strings.Contains(log.String(), "model-refused gpt-6.2-astra") {
		t.Fatalf("ChatGPT saw it: %v\n%s", seen, log.String())
	}
	for _, model := range []string{"gpt-6.2-sol", "codex-auto-review", "gpt-sol-latest"} {
		if w := call("POST", chatGPTPath+"responses", `{"model":"`+model+`"}`); w.Body.String() != "ok" {
			t.Fatalf("%s: %d %s", model, w.Code, w.Body)
		}
	}
	if !strings.Contains(seen[0], `{"model":"gpt-6.2-sol"}`) {
		t.Fatalf("the body didn't go on: %v", seen)
	}
	w := call("GET", chatGPTPath+"models?client_version=0.172.0", "")
	var list struct {
		Models []struct{ Slug string }
		Etag   string
	}
	json.Unmarshal(w.Body.Bytes(), &list)
	if len(list.Models) != 2 || list.Models[0].Slug != "gpt-6.2-sol" || list.Models[1].Slug != "codex-auto-review" || list.Etag != "x" || w.Header().Get("ETag") != "" {
		t.Fatalf("the list: %s %v", w.Body, w.Header())
	}
	if last := seen[len(seen)-1]; strings.HasSuffix(last, "gzip") {
		t.Fatalf("asked for a compressed list: %q", last)
	}
}

// TestBoxDevModelsFile: a dev box's proxy made before hi named the file
// finds it in the app's keys; other boxes' proxies have none.
func TestBoxDevModelsFile(t *testing.T) {
	t.Setenv(boxDevModelsEnv, "")
	t.Setenv(boxPublicOnlyEnv, "")
	t.Setenv(boxRoleEnv, "")
	if file := boxDevModelsFile(); file != "" {
		t.Fatalf("a box's: %q", file)
	}
	t.Setenv(boxPublicOnlyEnv, "1")
	t.Setenv(boxRoleEnv, "dev")
	if file := boxDevModelsFile(); file != "/secrets/team/dev-models.json" {
		t.Fatalf("an older dev box's: %q", file)
	}
	t.Setenv(boxDevModelsEnv, "/elsewhere.json")
	if file := boxDevModelsFile(); file != "/elsewhere.json" {
		t.Fatalf("named: %q", file)
	}
}
