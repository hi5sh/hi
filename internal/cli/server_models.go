package cli

// The models hi itself picks on OpenRouter, for the server's machine:
// the apps' memory (Hindsight) and the Slack channels' files that a model
// writes out, each with how much it thinks. hi has a default for each; the
// server's owner and admins change them on the admin page (Server →
// Models), kept in the server's models.json; an app may keep a memory
// model of its own (app.json memory_model, memory_thinking). The lead and
// the roles pick theirs on each app's Agents card.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const serverModelsFile = "models.json"

// The parts and hi's defaults. Gemini 4 Hydrogen at medium thinks about a
// third of what it does with nothing said (measured 2026-12-01: 365
// thinking tokens against 1,177 on a short extraction), for about what
// Gemini 3.8 Flash cost with its own default.
const (
	serverModelMemory     = "memory"
	serverModelSlackFiles = "slack-files"

	defaultMemoryModel        = "google/gemini-4-hydrogen"
	defaultMemoryThinking     = "medium"
	defaultSlackFilesModel    = "google/gemini-3.8-flash"
	defaultSlackFilesThinking = ""
)

// serverThinkings are the thinking levels hi passes as reasoning_effort;
// "" sends none, and the model thinks as it does by default.
var serverThinkings = []string{"", "none", "minimal", "low", "medium", "high"}

// serverModelChoice is a part's model and thinking.
type serverModelChoice struct {
	Model    string `json:"model,omitempty"`
	Thinking string `json:"thinking,omitempty"`
}

// serverModels is the server's models.json.
type serverModels struct {
	Memory     serverModelChoice `json:"memory"`
	SlackFiles serverModelChoice `json:"slack_files"`
	// DevModels are the Claude models apps' developers may use in the dev
	// box; nil is defaultDevModels (app_devmodels.go).
	DevModels []string `json:"dev_models,omitzero"`
	// DevCodexModels are the Codex model families they may use; nil is
	// defaultDevCodexModels (app_devcodexmodels.go).
	DevCodexModels []string `json:"dev_codex_models,omitzero"`
}

// serverModelsPath is models.json in the server's folder; "" without a
// server on this machine.
func serverModelsPath() string {
	dir := adminOrgDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, serverModelsFile)
}

// loadServerModels is the server's choices, hi's defaults where it made
// none.
func loadServerModels() serverModels {
	var models serverModels
	if path := serverModelsPath(); path != "" {
		if data, err := os.ReadFile(path); err == nil {
			json.Unmarshal(data, &models)
		}
	}
	if models.Memory.Model == "" {
		models.Memory = serverModelChoice{Model: defaultMemoryModel, Thinking: firstNonEmpty(models.Memory.Thinking, defaultMemoryThinking)}
	}
	if models.SlackFiles.Model == "" {
		models.SlackFiles = serverModelChoice{Model: defaultSlackFilesModel, Thinking: firstNonEmpty(models.SlackFiles.Thinking, defaultSlackFilesThinking)}
	}
	return models
}

func saveServerModels(models serverModels) error {
	path := serverModelsPath()
	if path == "" {
		return fmt.Errorf("this machine has no server")
	}
	data, _ := json.MarshalIndent(models, "", "  ")
	return writeFileAtomic(path, append(data, '\n'), 0o600)
}

// checkServerModelChoice refuses a model that isn't OpenRouter's shape,
// or a thinking level hi doesn't pass on.
func checkServerModelChoice(choice serverModelChoice) error {
	if !agentModelName.MatchString(choice.Model) || !strings.Contains(choice.Model, "/") {
		return fmt.Errorf("the model is an OpenRouter model, such as %s, not %q", defaultMemoryModel, choice.Model)
	}
	if !slices.Contains(serverThinkings, choice.Thinking) {
		return fmt.Errorf("thinking is none, minimal, low, medium, high, or empty for the model's own, not %q", choice.Thinking)
	}
	return nil
}

// appMemoryThinking is how much the app's memory thinks: its own, else
// the server's.
func appMemoryThinking(config appConfig) string {
	if config.MemoryModel != "" {
		return config.MemoryThinking
	}
	return loadServerModels().Memory.Thinking
}

// serverThinkingWords is a thinking level for people.
func serverThinkingWords(thinking string) string {
	if thinking == "" {
		return "the model's own"
	}
	return thinking
}

// adminHiModels is Server → Models' part about the models hi uses.
type adminHiModels struct {
	Parts     []adminHiModelPart `json:"parts"`
	Apps      []adminHiModelApp  `json:"apps"`
	Thinkings []string           `json:"thinkings"`
	// DevModels are the Claude models apps' developers may use, of
	// DevModelsAll; DevModelsDefault is hi's list (app_devmodels.go), and
	// DevModelsApps the apps with a list of their own.
	DevModels        []string            `json:"dev_models"`
	DevModelsAll     []string            `json:"dev_models_all"`
	DevModelsDefault []string            `json:"dev_models_default"`
	DevModelsApps    []adminDevModelsApp `json:"dev_models_apps"`
	// The same for Codex, by family (app_devcodexmodels.go).
	DevCodex        []string            `json:"dev_codex"`
	DevCodexAll     []string            `json:"dev_codex_all"`
	DevCodexDefault []string            `json:"dev_codex_default"`
	DevCodexApps    []adminDevModelsApp `json:"dev_codex_apps"`
}

// adminDevModelsApp is an app with its own list of models.
type adminDevModelsApp struct {
	Name   string   `json:"name"`
	Models []string `json:"models"`
}

type adminHiModelPart struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	What            string `json:"what"`
	Model           string `json:"model"`
	Thinking        string `json:"thinking"`
	Default         string `json:"default"`
	DefaultThinking string `json:"default_thinking"`
}

// adminHiModelApp is an app's memory: the server's model, or its own.
type adminHiModelApp struct {
	Name     string `json:"name"`
	Own      bool   `json:"own"`
	Model    string `json:"model"`
	Thinking string `json:"thinking"`
	Memory   bool   `json:"memory"` // false: "memory": "off"
}

func adminHiModelsView() adminHiModels {
	models := loadServerModels()
	view := adminHiModels{Thinkings: serverThinkings, Apps: []adminHiModelApp{}, DevModels: serverDevModels(), DevModelsAll: appDevModels,
		DevModelsDefault: defaultDevModels, DevModelsApps: []adminDevModelsApp{},
		DevCodex: serverDevCodexModels(), DevCodexAll: appDevCodexFamilies, DevCodexDefault: defaultDevCodexModels, DevCodexApps: []adminDevModelsApp{}, Parts: []adminHiModelPart{
			{ID: serverModelMemory, Name: "Memory", What: "Hindsight: each app's long-term memory, and the Slack channels it records. It stores, sums up, and answers /reflect.",
				Model: models.Memory.Model, Thinking: models.Memory.Thinking, Default: defaultMemoryModel, DefaultThinking: defaultMemoryThinking},
			{ID: serverModelSlackFiles, Name: "Slack files", What: "Writes out the pictures, sound, and video shared in the Slack channels apps record. It must read images, audio, and video.",
				Model: models.SlackFiles.Model, Thinking: models.SlackFiles.Thinking, Default: defaultSlackFilesModel, DefaultThinking: defaultSlackFilesThinking},
		}}
	for _, name := range adminAppNames() {
		config, err := loadTeam(name)
		if err != nil {
			continue
		}
		view.Apps = append(view.Apps, adminHiModelApp{Name: name, Own: config.MemoryModel != "", Model: appMemoryModel(config),
			Thinking: appMemoryThinking(config), Memory: appMemoryOn(config)})
		if models, own := appDevAllowedModels(config); own {
			view.DevModelsApps = append(view.DevModelsApps, adminDevModelsApp{Name: name, Models: models})
		}
		if models, own := appDevAllowedCodex(config); own {
			view.DevCodexApps = append(view.DevCodexApps, adminDevModelsApp{Name: name, Models: models})
		}
	}
	return view
}

// adminSetHiModel changes a part's model on the server ("part"), or an
// app's own memory model ("app"; "default" goes back to the server's).
func adminSetHiModel(change adminOrgChange, by string) (string, error) {
	choice := serverModelChoice{Model: strings.TrimSpace(change.Model), Thinking: strings.TrimSpace(change.Thinking)}
	switch change.Action {
	case "dev":
		if change.Codex {
			return adminSetDevCodexModels(change.Models, by)
		}
		return adminSetDevModels(change.Models, by)
	case "part":
		if err := checkServerModelChoice(choice); err != nil {
			return "", err
		}
		models := loadServerModels()
		switch change.Name {
		case serverModelMemory:
			models.Memory = choice
		case serverModelSlackFiles:
			models.SlackFiles = choice
		default:
			return "", fmt.Errorf("no part %q", change.Name)
		}
		if err := saveServerModels(models); err != nil {
			return "", err
		}
		adminRecord(by, "", fmt.Sprintf("set the %s model to %s, thinking %s", change.Name, choice.Model, serverThinkingWords(choice.Thinking)))
		if change.Name == serverModelMemory {
			return fmt.Sprintf("The memory uses %s, thinking %s. Each app's memory starts again with it within a minute, except apps with a model of their own.", choice.Model, serverThinkingWords(choice.Thinking)), nil
		}
		return fmt.Sprintf("Slack files are written out with %s, thinking %s, from the next one.", choice.Model, serverThinkingWords(choice.Thinking)), nil
	case "app", "default":
		config, err := loadTeam(change.Name)
		if err != nil {
			return "", err
		}
		if change.Action == "default" {
			config.MemoryModel, config.MemoryThinking = "", ""
		} else {
			if err := checkServerModelChoice(choice); err != nil {
				return "", err
			}
			config.MemoryModel, config.MemoryThinking = choice.Model, choice.Thinking
		}
		if err := validateTeam(config); err != nil {
			return "", err
		}
		if err := saveTeam(config); err != nil {
			return "", err
		}
		adminRecord(by, change.Name, "set the memory model to "+firstNonEmpty(config.MemoryModel, "the server's"))
		return fmt.Sprintf("App %s's memory uses %s, thinking %s. It starts again with it within a minute.", change.Name, appMemoryModel(config), serverThinkingWords(appMemoryThinking(config))), nil
	}
	return "", errors.New("part, app, or default")
}

// adminSetDevModels sets the Claude models apps' developers may use; nil
// goes back to hi's list. Each app's box gets them at once, but an app
// with a list of its own keeps it.
func adminSetDevModels(models []string, by string) (string, error) {
	if err := checkDevModels(models); err != nil {
		return "", err
	}
	server := loadServerModels()
	server.DevModels = models
	if models != nil {
		// In the chat's order.
		server.DevModels = []string{}
		for _, family := range appDevModels {
			if slices.Contains(models, family) {
				server.DevModels = append(server.DevModels, family)
			}
		}
	}
	if err := saveServerModels(server); err != nil {
		return "", err
	}
	for _, name := range adminAppNames() {
		if config, err := loadTeam(name); err == nil && config.DevModels == nil {
			appDevSyncModels(config)
		}
	}
	adminRecord(by, "", "let apps' developers use "+devModelsWords(serverDevModels()))
	return fmt.Sprintf("Apps' developers may use %s, from the next pick. Apps with a list of their own keep it.", devModelsWords(serverDevModels())), nil
}

// adminSetDevCodexModels sets the Codex families apps' developers may
// use; nil goes back to hi's list. Each dev box's proxy holds to it from
// the next call, but an app with a list of its own keeps it.
func adminSetDevCodexModels(models []string, by string) (string, error) {
	if err := checkDevCodexModels(models); err != nil {
		return "", err
	}
	server := loadServerModels()
	server.DevCodexModels = inDevCodexOrder(models)
	if err := saveServerModels(server); err != nil {
		return "", err
	}
	for _, name := range adminAppNames() {
		if config, err := loadTeam(name); err == nil && config.DevCodexModels == nil {
			appDevSyncModels(config)
		}
	}
	adminRecord(by, "", "let apps' developers use the Codex models "+devModelsWords(serverDevCodexModels()))
	return fmt.Sprintf("Apps' developers may use the Codex models %s, from the next call. Apps with a list of their own keep it.", devModelsWords(serverDevCodexModels())), nil
}
