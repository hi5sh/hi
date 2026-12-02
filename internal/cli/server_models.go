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
	// DevPicks are the families and efforts the dev page chat's picker
	// shows for each agent; DevModels is Claude's families as hi 2.6.336
	// kept them (app_devmodels.go).
	DevPicks map[string]appDevPicks `json:"dev_picks,omitempty"`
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
	// Pickers are what the dev page chat's picker shows for each agent
	// (app_devmodels.go).
	Pickers []adminDevPicker `json:"pickers"`
}

// adminDevPicker is an agent's picker on the admin page: all it can show,
// what it shows, hi's defaults, and, for the server, the apps with lists
// of their own; for an app, whether its lists are its own.
type adminDevPicker struct {
	Agent          string            `json:"agent"`
	Name           string            `json:"name"`
	Models         []appDevPickModel `json:"models"`
	Efforts        []string          `json:"efforts"`
	ShowModels     []string          `json:"show_models"`
	ShowEfforts    []string          `json:"show_efforts"`
	DefaultModels  []string          `json:"default_models,omitempty"`
	DefaultEfforts []string          `json:"default_efforts,omitempty"`
	OwnModels      bool              `json:"own_models,omitempty"`
	OwnEfforts     bool              `json:"own_efforts,omitempty"`
	Apps           []string          `json:"apps,omitempty"`
}

// adminDevPickers are the server's pickers.
func adminDevPickers() []adminDevPicker {
	var pickers []adminDevPicker
	for _, agent := range appDevAgents {
		kind, picks := appDevPickerKinds[agent], serverDevPicks(agent)
		picker := adminDevPicker{Agent: agent, Name: kind.Name, Models: kind.Models, Efforts: kind.Efforts,
			ShowModels: picks.Models, ShowEfforts: picks.Efforts, DefaultEfforts: kind.Efforts, Apps: []string{}}
		for _, id := range appDevKindIDs(agent) {
			if !slices.Contains(kind.Off, id) {
				picker.DefaultModels = append(picker.DefaultModels, id)
			}
		}
		for _, name := range adminAppNames() {
			if config, err := loadTeam(name); err == nil {
				if _, ownModels, ownEfforts := appDevAllowed(config, agent); ownModels || ownEfforts {
					picker.Apps = append(picker.Apps, name)
				}
			}
		}
		pickers = append(pickers, picker)
	}
	return pickers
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
	view := adminHiModels{Thinkings: serverThinkings, Apps: []adminHiModelApp{}, Pickers: adminDevPickers(), Parts: []adminHiModelPart{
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
	}
	return view
}

// adminSetHiModel changes a part's model on the server ("part"), or an
// app's own memory model ("app"; "default" goes back to the server's).
func adminSetHiModel(change adminOrgChange, by string) (string, error) {
	choice := serverModelChoice{Model: strings.TrimSpace(change.Model), Thinking: strings.TrimSpace(change.Thinking)}
	switch change.Action {
	case "dev":
		return adminSetDevPicks(change.Agent, change.Kind, change.Models, by)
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

// adminSetDevPicks sets what the picker shows for an agent, its
// families or its efforts, for every app; nil goes back to hi's list. An
// app with a list of its own keeps it.
func adminSetDevPicks(agent, what string, list []string, by string) (string, error) {
	if err := checkDevPicks(agent, what, list); err != nil {
		return "", err
	}
	server := loadServerModels()
	server.DevPicks = setDevPicks(server.DevPicks, agent, what, list)
	if agent == "claude" && what == "models" {
		server.DevModels = nil
	}
	if err := saveServerModels(server); err != nil {
		return "", err
	}
	picks := serverDevPicks(agent)
	shown := picks.Models
	if what == "efforts" {
		shown = picks.Efforts
	}
	name := appDevPickerKinds[agent].Name
	adminRecord(by, "", fmt.Sprintf("set the %s %s the dev page chat shows: %s", name, what, devModelsWords(shown)))
	return fmt.Sprintf("The dev page chat shows these %s %s: %s, from the next look. Apps with a list of their own keep it.", name, what, devModelsWords(shown)), nil
}
