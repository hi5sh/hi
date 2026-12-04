package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func setupServerModelsTest(t *testing.T) string {
	t.Helper()
	setupTeamTest(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config.json"), []byte("{}"), 0o600)
	saved := adminOrgDir
	adminOrgDir = func() string { return dir }
	t.Cleanup(func() { adminOrgDir = saved })
	return dir
}

func TestServerModelsDefaultsAndChoices(t *testing.T) {
	setupServerModelsTest(t)
	models := loadServerModels()
	if models.Memory != (serverModelChoice{Model: "google/gemini-4-hydrogen", Thinking: "medium"}) || models.SlackFiles.Model != "google/gemini-3.8-flash" {
		t.Fatalf("defaults %+v", models)
	}
	config := testTeamConfig()
	writeTeamForAdmin(t, config)
	if label := appMemoryLabel(config); label != "google/gemini-4-hydrogen medium" {
		t.Fatalf("label %q", label)
	}
	// The server's choice, from the admin page.
	text, err := adminSetHiModel(adminOrgChange{What: "hi_models", Action: "part", Name: "memory", Model: "google/gemini-3.8-flash", Thinking: "low"}, "Olga")
	if err != nil || !strings.Contains(text, "starts again with it within a minute") {
		t.Fatal(text, err)
	}
	if appMemoryModel(config) != "google/gemini-3.8-flash" || appMemoryThinking(config) != "low" {
		t.Fatalf("server's: %s %s", appMemoryModel(config), appMemoryThinking(config))
	}
	if _, err := adminSetHiModel(adminOrgChange{Action: "part", Name: "memory", Model: "gpt-6", Thinking: "low"}, "Olga"); err == nil {
		t.Error("took a model without a provider")
	}
	if _, err := adminSetHiModel(adminOrgChange{Action: "part", Name: "memory", Model: "google/gemini-4-hydrogen", Thinking: "huge"}, "Olga"); err == nil {
		t.Error("took a thinking level hi doesn't pass on")
	}
	// An app's own, and back to the server's.
	if _, err := adminSetHiModel(adminOrgChange{Action: "app", Name: config.Name, Model: "qwen/qwen3.8-max", Thinking: ""}, "Olga"); err != nil {
		t.Fatal(err)
	}
	own := mustLoadTeam(t, config.Name)
	if appMemoryModel(own) != "qwen/qwen3.8-max" || appMemoryThinking(own) != "" || appMemoryLabel(own) != "qwen/qwen3.8-max -" {
		t.Fatalf("own: %s %q", appMemoryModel(own), appMemoryThinking(own))
	}
	view := adminHiModelsView()
	if len(view.Parts) != 2 || len(view.Apps) != 1 || !view.Apps[0].Own || view.Parts[0].Model != "google/gemini-3.8-flash" {
		t.Fatalf("view %+v", view)
	}
	if _, err := adminSetHiModel(adminOrgChange{Action: "default", Name: config.Name}, "Olga"); err != nil {
		t.Fatal(err)
	}
	if appMemoryModel(mustLoadTeam(t, config.Name)) != "google/gemini-3.8-flash" {
		t.Fatal("not back to the server's")
	}
	// Only the server's owner and admins change them.
	if _, err := adminOrgDo(adminPerson{Name: "Ann"}, adminOrgChange{What: "hi_models", Action: "part", Name: "memory", Model: "google/gemini-4-hydrogen"}); err == nil {
		t.Error("someone else changed it")
	}
}

func TestStartTeamMemoryThinking(t *testing.T) {
	setupServerModelsTest(t)
	var ran []string
	saved := boxCommand
	boxCommand = func(stdin io.Reader, stdout, stderr io.Writer, name string, args ...string) error {
		ran = append(ran, strings.Join(args, " "))
		return nil
	}
	t.Cleanup(func() { boxCommand = saved })
	config := testTeamConfig()
	writeTeamForAdmin(t, config)
	if err := startTeamMemory(boxEngine{name: "podman", bin: "podman"}, config, "10.9.0.2"); err != nil {
		t.Fatal(err)
	}
	run := strings.Join(ran, "\n")
	for _, want := range []string{"HINDSIGHT_API_LLM_MODEL=google/gemini-4-hydrogen", "HINDSIGHT_API_LLM_REASONING_EFFORT=medium", "hi.memory-model=google/gemini-4-hydrogen medium"} {
		if !strings.Contains(run, want) {
			t.Errorf("no %s in %s", want, run)
		}
	}
}

func TestAdminPageSetsHiModels(t *testing.T) {
	a, _ := orgAdminTest(t)
	olga := a.signIn(t, "olga")
	var settings adminOrgSettings
	if code := a.get(t, olga, "/api/org/settings", &settings); code != 200 || len(settings.HiModels.Parts) != 2 || settings.HiModels.Parts[0].Model != defaultMemoryModel {
		t.Fatalf("settings: %d %+v", code, settings.HiModels)
	}
	var answer map[string]any
	if code := a.post(t, olga, "/api/org", adminOrgChange{What: "hi_models", Action: "part", Name: "slack-files", Model: "google/gemini-4-hydrogen", Thinking: "low"}, &answer); code != 200 {
		t.Fatalf("set: %d %v", code, answer)
	}
	if loadServerModels().SlackFiles != (serverModelChoice{Model: "google/gemini-4-hydrogen", Thinking: "low"}) {
		t.Fatalf("saved %+v", loadServerModels())
	}
}

// A memory box that is gone (a crash, a start that failed) starts again;
// one that runs as it should is left alone, and so is everything while
// the engine doesn't answer.
func TestMemoryBoxStartsAgainWhenItIsGone(t *testing.T) {
	setupServerModelsTest(t)
	config := testTeamConfig()
	writeTeamForAdmin(t, config)
	want := appMemoryLabel(mustLoadTeam(t, config.Name))
	inspect := func(stdout, stderr io.Writer) error { return nil }
	var ran []string
	saved := boxCommand
	boxCommand = func(stdin io.Reader, stdout, stderr io.Writer, name string, args ...string) error {
		if len(args) > 1 && args[0] == "container" && args[1] == "inspect" {
			return inspect(stdout, stderr)
		}
		ran = append(ran, args[0])
		return nil
	}
	t.Cleanup(func() { boxCommand = saved })
	engine := boxEngine{name: "podman", bin: "podman"}
	var log strings.Builder

	inspect = func(stdout, _ io.Writer) error { fmt.Fprintln(stdout, want); return nil }
	appCheckMemory(engine, config.Name, "10.9.0.2", &log)
	if len(ran) != 0 {
		t.Fatalf("a box that runs as it should: %v", ran)
	}
	inspect = func(_, stderr io.Writer) error {
		fmt.Fprintln(stderr, "Error: cannot connect to Podman socket")
		return errors.New("exit status 125")
	}
	appCheckMemory(engine, config.Name, "10.9.0.2", &log)
	if len(ran) != 0 {
		t.Fatalf("while the engine doesn't answer: %v", ran)
	}
	inspect = func(_, stderr io.Writer) error {
		fmt.Fprintln(stderr, "Error: no such container hi-app-payments-memory")
		return errors.New("exit status 125")
	}
	appCheckMemory(engine, config.Name, "10.9.0.2", &log)
	if !slices.Contains(ran, "run") || slices.Contains(ran, "stop") || !strings.Contains(log.String(), "the memory box is gone; starting it again") {
		t.Fatalf("a box that is gone: %v\n%s", ran, log.String())
	}
}
