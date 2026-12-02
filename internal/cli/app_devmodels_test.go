package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestDevModelsAllowed: without a word from the admins, every model but
// Fable; the server's list for every app; an app's own; and the coder's
// model always, which a new workspace starts on.
func TestDevModelsAllowed(t *testing.T) {
	setupServerModelsTest(t)
	config := testTeamConfig()
	config.Members = map[string]appMember{"lead": {Agent: "hermes"}, "coder": {Agent: "claude", Model: "sonnet", Effort: "high"}}
	writeTeamForAdmin(t, config)
	if models, own := appDevAllowedModels(config); own || strings.Join(models, ",") != "opus,sonnet,haiku" {
		t.Fatalf("default %v %v", models, own)
	}
	if appDevModelAllowed(config, "fable") {
		t.Fatal("Fable without an admin's yes")
	}
	if model, effort := appDevStartChoice(config); model != "sonnet" || effort != "high" {
		t.Fatalf("start %s %s", model, effort)
	}
	if command := appDevClaudeCommand(config, "Work on task #1"); command != "claude --model sonnet --effort high 'Work on task #1'" {
		t.Fatalf("command %q", command)
	}
	// The server's list: Haiku only, and the coder's Sonnet.
	if _, err := adminSetHiModel(adminOrgChange{Action: "dev", Models: []string{"haiku"}}, "Olga"); err != nil {
		t.Fatal(err)
	}
	if models, _ := appDevAllowedModels(config); strings.Join(models, ",") != "sonnet,haiku" {
		t.Fatalf("server's %v", models)
	}
	if _, err := adminSetHiModel(adminOrgChange{Action: "dev", Models: []string{"gpt"}}, "Olga"); err == nil {
		t.Fatal("took a model that isn't Claude Code's")
	}
	// None at all is a list, not hi's default.
	adminSetHiModel(adminOrgChange{Action: "dev", Models: []string{}}, "Olga")
	if models := serverDevModels(); models == nil || len(models) != 0 {
		t.Fatalf("none: %v", models)
	}
	adminSetHiModel(adminOrgChange{Action: "dev"}, "Olga")
	if models := serverDevModels(); !slices.Equal(models, defaultDevModels) {
		t.Fatalf("hi's default again: %v", models)
	}
	// One app's own, with Fable, from hi app models.
	var out bytes.Buffer
	if err := appModelsCommand([]string{config.Name, "allow", "fable,opus"}, &out); err != nil {
		t.Fatal(err)
	}
	config, _ = loadTeam(config.Name)
	if models, own := appDevAllowedModels(config); !own || strings.Join(models, ",") != "fable,opus,sonnet" || !strings.Contains(out.String(), "its own list") {
		t.Fatalf("own %v %v\n%s", models, own, out.String())
	}
	if err := appModelsCommand([]string{config.Name, "allow", "gpt-6"}, &out); err == nil {
		t.Fatal("took a model that isn't Claude Code's")
	}
	appModelsCommand([]string{config.Name, "allow", "server"}, &out)
	if config, _ = loadTeam(config.Name); config.DevModels != nil {
		t.Fatalf("still its own: %v", config.DevModels)
	}
}

// TestDevModelsInClaudeSettings: the box's Claude Code offers only the
// app's models in /model too.
func TestDevModelsInClaudeSettings(t *testing.T) {
	setupServerModelsTest(t)
	config := testTeamConfig()
	writeTeamForAdmin(t, config)
	home := appDevHome(config.Name)
	path := filepath.Join(home, ".claude", "settings.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(`{"model": "fable", "awaySummaryEnabled": false}`), 0o600)
	if err := appDevSyncClaudeModels(config); err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	data, _ := os.ReadFile(path)
	json.Unmarshal(data, &settings)
	if got, _ := json.Marshal(settings["availableModels"]); string(got) != `["opus","sonnet","haiku"]` || settings["awaySummaryEnabled"] != false {
		t.Fatalf("settings %s", data)
	}
}

func TestClaudeFamily(t *testing.T) {
	for model, want := range map[string]string{"opus": "opus", "claude-opus-5-5": "opus", "claude-fable-5-2": "fable", "Haiku": "haiku", "gpt-6.2-astra": "", "": ""} {
		if got := appClaudeFamily(model); got != want {
			t.Errorf("%q: %q, not %q", model, got, want)
		}
	}
}
