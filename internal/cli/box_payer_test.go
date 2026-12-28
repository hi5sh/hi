package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// An app that names no payer for Claude Code and Codex stays on its plans;
// one that names OpenRouter pays per call there.
func TestAppProviderSaysWhoPays(t *testing.T) {
	for _, c := range []struct {
		member appMember
		want   string
	}{
		{appMember{Agent: "claude"}, appProviderClaude},
		{appMember{Agent: "codex"}, appProviderChatGPT},
		{appMember{Agent: "hermes"}, appProviderOpenRouter},
		{appMember{Agent: "claude", Provider: appProviderOpenRouter}, appProviderOpenRouter},
		{appMember{Agent: "codex", Provider: appProviderOpenRouter}, appProviderOpenRouter},
	} {
		if got := appProvider(c.member); got != c.want {
			t.Errorf("%+v is paid by %s, not %s", c.member, got, c.want)
		}
	}
	config := testAppConfig()
	config.Members["coder"] = appMember{Agent: "claude", Provider: appProviderOpenRouter, Fallback: "anthropic/claude-opus-5"}
	if err := validateApp(config); err == nil || !strings.Contains(err.Error(), "on OpenRouter it has none") {
		t.Fatal(err)
	}
	config.Members["coder"] = appMember{Agent: "claude", Provider: appProviderOpenRouter, Model: "anthropic/claude-sonnet-5.6"}
	if err := validateApp(config); err != nil {
		t.Fatal(err)
	}
	if label := appMemberLabel(config.Members["coder"]); !strings.Contains(label, "on OpenRouter, per call") {
		t.Fatal(label)
	}
	if roles := appClaudeRoles(config); slices.Contains(roles, "coder") {
		t.Fatal(roles)
	}
	if model, _ := appDevStartChoice(config); model != "claude-sonnet-5-6" {
		t.Fatal(model)
	}
	for from, want := range map[string]string{"anthropic/claude-opus-5": "claude-opus-5", "sonnet": "sonnet", "qwen/qwen3.8-max": "qwen/qwen3.8-max"} {
		if got := claudeRunModel(from); got != want || claudeOpenRouterModel(got) != from && from != "sonnet" {
			t.Errorf("%s runs as %s", from, got)
		}
	}
}

// OpenRouter as the payer needs no plan's sign-in, and the plan's isn't
// given to the proxy.
func TestAppOnOpenRouterNeedsNoSignIn(t *testing.T) {
	setupAppTest(t)
	newAppTestBroker(t)
	config := testAppConfig()
	config.Members["coder"] = appMember{Agent: "claude"}
	config.Members["reviewer"] = appMember{Agent: "codex", Provider: appProviderOpenRouter}
	saveApp(config)
	var out bytes.Buffer
	if err := appMemberCommand([]string{"payments", "coder", "--provider", "openrouter", "--model", "anthropic/claude-opus-5.5"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	config, _ = loadApp("payments")
	if coder := config.Members["coder"]; coder.Provider != appProviderOpenRouter || coder.Model != "anthropic/claude-opus-5.5" {
		t.Fatalf("%+v", coder)
	}
	args, secret, err := appMemberProxyArgs(boxMeta{Name: "b", Agent: "claude", Team: "payments:coder"}, nil, "")
	if err != nil || secret != boxPaidClaude || strings.Contains(strings.Join(args, " "), boxFallbackModelEnv) {
		t.Fatal(args, secret, err)
	}
	if _, secret, err := appMemberProxyArgs(boxMeta{Name: "b", Agent: "codex", Team: "payments:reviewer"}, nil, ""); err != nil || secret != boxPaidCodex {
		t.Fatal(secret, err)
	}
	if !appMemberSignedIn("payments:coder", "claude") || !appMemberSignedIn("payments:reviewer", "codex") {
		t.Fatal("a role on OpenRouter asks for a sign-in")
	}
	// The dev box's proxy reads who pays at each call.
	if err := writeAppKeys("payments", appSecrets{}); err != nil {
		t.Fatal(err)
	}
	paid := filepath.Join(appKeysDir("payments"), appPaidFile)
	if text := readTestFile(t, paid); text != "chatgpt\nclaude\n" {
		t.Fatalf("%q", text)
	}
	if !appDevCodexProxied("payments") {
		t.Fatal("Codex in the dev box doesn't go through the proxy")
	}
	// Back on the plan, which is what saying nothing means.
	if err := appMemberCommand([]string{"payments", "coder", "--provider", "claude"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	config, _ = loadApp("payments")
	if coder := config.Members["coder"]; coder.Provider != "" || coder.Model != "" {
		t.Fatalf("%+v", coder)
	}
	writeAppKeys("payments", appSecrets{})
	if text := readTestFile(t, paid); text != "chatgpt\n" {
		t.Fatalf("%q", text)
	}
}

// Calls that OpenRouter pays for go through the gate when there is one,
// with its key, and with OpenRouter's name for the model.
func TestBoxPaidGoesThroughTheGate(t *testing.T) {
	dir := t.TempDir()
	type call struct{ path, key, model string }
	var calls []call
	listener, err := net.Listen("unix", filepath.Join(dir, "gate.sock"))
	if err != nil {
		t.Fatal(err)
	}
	gate := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ask struct {
			Model string `json:"model"`
		}
		json.NewDecoder(r.Body).Decode(&ask)
		calls = append(calls, call{r.URL.Path, r.Header.Get("Authorization"), ask.Model})
		io.WriteString(w, "{}")
	})}
	go gate.Serve(listener)
	defer gate.Close()
	keys := filepath.Join(dir, "openrouter.env")
	os.WriteFile(keys, []byte("OPENROUTER_API_KEY=for-this-build\n"), 0o600)
	t.Setenv(boxFallbackEnv, keys)
	t.Setenv(boxGateEnv, filepath.Join(dir, "gate.sock"))
	t.Setenv(boxFallbackModelEnv, "")
	for _, c := range []struct{ secret, path, model, wantPath, wantModel string }{
		{boxPaidClaude, "/v1/messages", "claude-sonnet-5-6", "/api/v1/messages", "anthropic/claude-sonnet-5.6"},
		{boxPaidCodex, chatGPTPath + "responses", "gpt-6.1-sol", "/api/v1/responses", "openai/gpt-6.1-sol"},
	} {
		proxy := httptest.NewServer(boxInjector(c.secret, &boxNetworkLog{file: io.Discard}))
		calls = nil
		response, err := http.Post(proxy.URL+c.path, "application/json", strings.NewReader(`{"model":"`+c.model+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		proxy.Close()
		if len(calls) != 1 || calls[0] != (call{c.wantPath, "Bearer for-this-build", c.wantModel}) {
			t.Fatalf("%s: %+v", c.secret, calls)
		}
	}
	// Codex's other calls don't reach OpenRouter.
	proxy := httptest.NewServer(boxInjector(boxPaidCodex, &boxNetworkLog{file: io.Discard}))
	defer proxy.Close()
	calls = nil
	if response, err := http.Get(proxy.URL + chatGPTPath + "models"); err != nil || response.StatusCode != http.StatusNotFound || len(calls) != 0 {
		t.Fatal(response.Status, err, calls)
	}
}
