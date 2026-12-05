package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDevPicks: without a word from the admins, every family but Fable
// and Astra, and every effort; the server's lists for every app; an
// app's own; and the coder's model and effort always.
func TestDevPicks(t *testing.T) {
	setupServerModelsTest(t)
	config := testAppConfig()
	config.Members = map[string]appMember{"lead": {Agent: "hermes"}, "coder": {Agent: "claude", Model: "sonnet", Effort: "high"}}
	writeAppForAdmin(t, config)
	want := func(agent, models, efforts string) {
		t.Helper()
		picks, _, _ := appDevAllowed(config, agent)
		if strings.Join(picks.Models, ",") != models || strings.Join(picks.Efforts, ",") != efforts {
			t.Fatalf("%s: %v %v, not %s %s", agent, picks.Models, picks.Efforts, models, efforts)
		}
	}
	want("claude", "opus,sonnet,haiku", "low,medium,high,xhigh,max")
	want("codex", "sol,terra,luna", "low,medium,high,xhigh,max")
	want("agy", "neon,carbon,hydrogen,orchestrator,opus,sonnet", "low,medium,high,xhigh")
	if command := appDevClaudeCommand(config, "Work on task #1"); command != "claude --model sonnet --effort high 'Work on task #1'" {
		t.Fatalf("command %q", command)
	}
	// The server's: Haiku only, and the coder's Sonnet; low and medium,
	// and the coder's high.
	if _, err := adminSetHiModel(adminOrgChange{Action: "dev", Agent: "claude", Kind: "models", Models: []string{"haiku"}}, "Olga"); err != nil {
		t.Fatal(err)
	}
	if _, err := adminSetHiModel(adminOrgChange{Action: "dev", Agent: "claude", Kind: "efforts", Models: []string{"low", "medium"}}, "Olga"); err != nil {
		t.Fatal(err)
	}
	want("claude", "sonnet,haiku", "low,medium,high")
	for _, bad := range []adminOrgChange{{Agent: "claude", Kind: "models", Models: []string{"sol"}}, {Agent: "gemini", Kind: "models"}, {Agent: "agy", Kind: "efforts", Models: []string{"max"}}, {Agent: "codex", Kind: "speed"}} {
		bad.Action = "dev"
		if _, err := adminSetHiModel(bad, "Olga"); err == nil {
			t.Fatalf("took %+v", bad)
		}
	}
	// None at all is a list, not hi's default; nil is hi's default again.
	adminSetHiModel(adminOrgChange{Action: "dev", Agent: "codex", Kind: "models", Models: []string{}}, "Olga")
	want("codex", "", "low,medium,high,xhigh,max")
	adminSetHiModel(adminOrgChange{Action: "dev", Agent: "codex", Kind: "models"}, "Olga")
	want("codex", "sol,terra,luna", "low,medium,high,xhigh,max")
	// hi 2.6.336's Claude list still counts.
	server := loadServerModels()
	server.DevPicks, server.DevModels = nil, []string{"opus"}
	saveServerModels(server)
	want("claude", "opus,sonnet", "low,medium,high,xhigh,max")
	// One app's own, with Astra and no max, from hi app models.
	var out bytes.Buffer
	if err := appModelsCommand([]string{config.Name, "show", "codex", "models", "astra,sol"}, &out); err != nil {
		t.Fatal(err)
	}
	appModelsCommand([]string{config.Name, "show", "codex", "efforts", "low,medium,high"}, &out)
	config, _ = loadApp(config.Name)
	want("codex", "sol,astra", "low,medium,high")
	if !strings.Contains(out.String(), "Codex: models sol, astra (its own), efforts low, medium, high (its own).") {
		t.Fatal(out.String())
	}
	for _, bad := range [][]string{{"show", "codex", "models", "opus"}, {"show", "claude", "efforts", "turbo"}, {"show", "gemini", "models", "x"}, {"allow", "opus"}} {
		if err := appModelsCommand(append([]string{config.Name}, bad...), &out); err == nil {
			t.Fatalf("took %v", bad)
		}
	}
	appModelsCommand([]string{config.Name, "show", "codex", "models", "server"}, &out)
	appModelsCommand([]string{config.Name, "show", "codex", "efforts", "server"}, &out)
	if config, _ = loadApp(config.Name); config.DevPicks != nil {
		t.Fatalf("still its own: %v", config.DevPicks)
	}
}

// TestDevPickCommands: what the picker types for each agent.
func TestDevPickCommands(t *testing.T) {
	setupServerModelsTest(t)
	config := testAppConfig()
	writeAppForAdmin(t, config)
	home := appDevHome(config.Name)
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"), []byte(`{"models":[{"slug":"gpt-6.1-sol","visibility":"list"},{"slug":"gpt-6.2-sol","visibility":"list"},{"slug":"gpt-6-luna","visibility":"list"},{"slug":"gpt-7-sol","visibility":"hide"}]}`), 0o600)
	for _, c := range []struct{ agent, model, effort, want string }{
		{"claude", "opus", "high", "/model opus|/effort high"},
		{"claude", "", "low", "/effort low"},
		{"codex", "sol", "xhigh", "/model gpt-6.2-sol --reasoning=xhigh"},
		{"codex", "luna", "", "/model gpt-6-luna"},
		{"codex", "", "max", "/model --reasoning=max"},
		{"agy", "hydrogen", "xhigh", "/model gemini-4-hydrogen|/effort xhigh"},
		{"agy", "opus", "", "/model claude-opus-5-5"},
	} {
		commands, err := appDevPickCommands(config.Name, c.agent, c.model, c.effort)
		if err != nil || strings.Join(commands, "|") != c.want {
			t.Errorf("%s %s %s: %v %v", c.agent, c.model, c.effort, commands, err)
		}
	}
	if _, err := appDevPickCommands(config.Name, "codex", "astra", ""); err == nil {
		t.Error("a family Codex doesn't list")
	}
}

// TestDevPickReading: what each agent answers with now, for the picker.
func TestDevPickReading(t *testing.T) {
	for model, want := range map[string]string{"claude-opus-5-5": "Opus 5.5", "claude-sonnet": "Sonnet", "claude-haiku-5-5-20261001": "Haiku 5.5", "claude-fable-6": "Fable 6"} {
		if got := appClaudeLabel(model); got != want {
			t.Errorf("%s: %q", model, got)
		}
	}
	for model, want := range map[string]string{"gpt-6.2-sol": "Sol 6.2", "gpt-6-luna": "Luna 6", "codex-auto-review": "codex-auto-review"} {
		if got := appCodexLabel(model); got != want {
			t.Errorf("%s: %q", model, got)
		}
	}
	screen := "> \n────────────\n? for shortcuts                                       Gemini 4 Hydrogen · xhigh\n"
	if name, effort := appDevAgyNow(screen); name != "Gemini 4 Hydrogen" || effort != "xhigh" || appAgyFamily(name) != "hydrogen" {
		t.Fatalf("agy: %q %q", name, effort)
	}
	if name, _ := appDevAgyNow("esc to cancel                                Claude Opus 5.5 · medium"); appAgyFamily(name) != "opus" {
		t.Fatalf("agy's Claude: %q", name)
	}
	dir := t.TempDir()
	host := filepath.Join(dir, "rollout.jsonl")
	os.WriteFile(host, []byte(`{"timestamp":"2026-12-02T10:00:00Z","type":"turn_context","payload":{"model":"gpt-6.1-sol","effort":"medium"}}
{"timestamp":"2026-12-02T10:01:00Z","type":"response_item","payload":{}}
{"timestamp":"2026-12-02T10:02:00Z","type":"turn_context","payload":{"model":"gpt-6-luna","effort":"high"}}
`), 0o600)
	if model, effort, at := appDevCodexNow(dir, host); model != "gpt-6-luna" || effort != "high" || at.IsZero() {
		t.Fatalf("codex: %s %s %v", model, effort, at)
	}
	// A link the box put in its home, to a file outside it, isn't read.
	outside := filepath.Join(t.TempDir(), "outside.jsonl")
	os.WriteFile(outside, []byte(`{"timestamp":"2026-12-02T10:02:00Z","type":"turn_context","payload":{"model":"secret","effort":"high"}}
{"type":"assistant","timestamp":"2026-12-02T10:02:00Z","message":{"model":"secret"}}
`), 0o600)
	link := filepath.Join(dir, "link.jsonl")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if model, _, _ := appDevCodexNow(dir, link); model != "" {
		t.Fatalf("Codex's reader followed a link out of the box's home: %q", model)
	}
	if model, _, _ := appDevChatModel(dir, link); model != "" {
		t.Fatalf("Claude's reader followed a link out of the box's home: %q", model)
	}
}

func TestClaudeFamily(t *testing.T) {
	for model, want := range map[string]string{"opus": "opus", "claude-opus-5-5": "opus", "claude-fable-5-2": "fable", "Haiku": "haiku", "gpt-6.2-astra": "", "": ""} {
		if got := appClaudeFamily(model); got != want {
			t.Errorf("%q: %q, not %q", model, got, want)
		}
	}
}

// TestDevClaudeSettingsDropTheModelList: the list hi 2.6.336 to 2.6.340
// put in the box's Claude Code settings goes; the rest stays.
func TestDevClaudeSettingsDropTheModelList(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".claude", "settings.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(`{"availableModels": ["opus"], "model": "sonnet"}`), 0o600)
	if err := appDevClaudeSettings(home); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "availableModels") || !strings.Contains(string(data), `"model": "sonnet"`) {
		t.Fatalf("settings: %s", data)
	}
}
