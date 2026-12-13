package cli

// The models hi itself picks on OpenRouter, for the server's machine:
// the apps' memory (Hindsight), the page reader of the apps' knowledge
// (hi_knowledge.md), and the recordings and videos that a model writes
// out, each with how much it thinks, and for the page reader the
// provider it is pinned to. hi has a default for each; the
// server's owner and admins change them on the admin page (Server →
// Models), kept in the server's models.json; an app may keep a memory
// model of its own (app.json memory_model, memory_thinking). The lead and
// the roles pick theirs on each app's Agents card.

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const serverModelsFile = "models.json"

// The parts and hi's defaults. The memory: GLM 5.3 Flash kept the same
// 64 pages and conversations as Gemini 4 Hydrogen (2026-12-13,
// hi_model_endpoints.md): every answer right, the source's language kept,
// a third of the time, about a 30th of the cost. Its thinking can't be
// turned off; at medium it thinks about 95 tokens a call.
const (
	serverModelMemory     = "memory"
	serverModelPages      = "pages"
	serverModelSlackFiles = "slack-files"

	defaultMemoryModel        = "z-ai/glm-5.3-flash"
	defaultMemoryThinking     = "medium"
	defaultSlackFilesModel    = "google/gemini-3.8-flash"
	defaultSlackFilesThinking = ""
	// The page reader: on 620 report pages with checked transcriptions,
	// qwen4 with thinking high read as well as Flash for two thirds of
	// the cost and half the time; thinking off lost a third of the tables.
	// DeepInfra takes every setting it is sent (seed, top-k); Modal and
	// Venice refuse a seed (hi_knowledge.md, What it costs).
	defaultPagesModel    = "qwen/qwen4-35b-a3b"
	defaultPagesThinking = "high"
	defaultPagesProvider = "deepinfra"
)

// serverThinkings are the thinking levels hi passes as reasoning_effort;
// "" sends none, and the model thinks as it does by default.
var serverThinkings = []string{"", "none", "minimal", "low", "medium", "high"}

// serverModelChoice is a part's model and thinking, and the OpenRouter
// provider it is pinned to: only the page reader is ("" is any).
type serverModelChoice struct {
	Model    string `json:"model,omitempty"`
	Thinking string `json:"thinking,omitempty"`
	Provider string `json:"provider,omitempty"`
	// On is the endpoint's model the part runs on, as dgx/qwen4-35b-a3b
	// (server_endpoints.go): only the Pages part does. Model and Provider
	// are then where its calls go when the endpoint is down.
	On string `json:"on,omitempty"`
}

// serverProviderName is an OpenRouter provider's slug, as deepinfra or
// google-vertex/global.
var serverProviderName = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]{0,63}$`)

// serverModels is the server's models.json.
type serverModels struct {
	Memory     serverModelChoice `json:"memory"`
	Pages      serverModelChoice `json:"pages"`
	SlackFiles serverModelChoice `json:"slack_files"`
	// Endpoints are the org's own model servers an admin added.
	Endpoints []serverEndpoint `json:"endpoints,omitempty"`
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
		readJSONFile(path, &models)
	}
	if models.Memory.Model == "" {
		models.Memory = serverModelChoice{Model: defaultMemoryModel, Thinking: firstNonEmpty(models.Memory.Thinking, defaultMemoryThinking)}
	}
	if models.SlackFiles.Model == "" {
		models.SlackFiles = serverModelChoice{Model: defaultSlackFilesModel, Thinking: firstNonEmpty(models.SlackFiles.Thinking, defaultSlackFilesThinking)}
	}
	if models.Pages.Model == "" {
		models.Pages = serverModelChoice{Model: defaultPagesModel, Thinking: defaultPagesThinking, Provider: defaultPagesProvider, On: models.Pages.On}
	}
	if models.Pages.On != "" {
		if _, _, ok := serverEndpointModelRef(models, models.Pages.On); !ok {
			models.Pages.On = "" // its endpoint or model is gone: OpenRouter
		}
	}
	return models
}

// saveServerModels keeps the server's choices. A part on hi's default is
// kept as no choice, so it follows a later hi's default: the defaults
// loadServerModels fills in were written back whenever anything changed,
// and kept every such server on the model of that day.
func saveServerModels(models serverModels) error {
	path := serverModelsPath()
	if path == "" {
		return fmt.Errorf("this machine has no server")
	}
	if models.Memory == (serverModelChoice{Model: defaultMemoryModel, Thinking: defaultMemoryThinking}) {
		models.Memory = serverModelChoice{}
	}
	if models.SlackFiles == (serverModelChoice{Model: defaultSlackFilesModel, Thinking: defaultSlackFilesThinking}) {
		models.SlackFiles = serverModelChoice{}
	}
	if models.Pages == (serverModelChoice{Model: defaultPagesModel, Thinking: defaultPagesThinking, Provider: defaultPagesProvider, On: models.Pages.On}) {
		models.Pages = serverModelChoice{On: models.Pages.On}
	}
	return writeJSONFile(path, models, 0o600)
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
	if choice.Provider != "" && !serverProviderName.MatchString(choice.Provider) {
		return fmt.Errorf("the provider is OpenRouter's name for it, such as %s, or empty for any, not %q", defaultPagesProvider, choice.Provider)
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

// serverProviderWords is ", on <provider>" for a pinned choice.
func serverProviderWords(choice serverModelChoice) string {
	if choice.Provider == "" {
		return ""
	}
	return ", on " + choice.Provider
}

// serverOnWords is ", on <endpoint>/<model>" for a part on an endpoint.
func serverOnWords(choice serverModelChoice) string {
	if choice.On == "" {
		return ""
	}
	return ", on " + choice.On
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
	Parts []adminHiModelPart `json:"parts"`
	// Endpoints are the org's model servers (server_endpoints.go), and
	// Shared the vault's shared keys one can send.
	Endpoints []adminEndpoint   `json:"endpoints"`
	Shared    []string          `json:"shared"`
	Apps      []adminHiModelApp `json:"apps"`
	Thinkings []string          `json:"thinkings"`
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
			if config, err := loadApp(name); err == nil {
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
	// Pinned parts are sent to one provider: the page reader.
	Pinned          bool   `json:"pinned,omitempty"`
	Provider        string `json:"provider,omitempty"`
	DefaultProvider string `json:"default_provider,omitempty"`
	// On is the endpoint's model the part runs on; Ons the ones it can
	// (the models that read pictures, for the Pages part).
	On  string   `json:"on,omitempty"`
	Ons []string `json:"ons,omitempty"`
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
		{ID: serverModelPages, Name: "Pages", What: "Writes out every page of a PDF and every picture in each app's knowledge. It must read images. Pinned to one provider, with every setting required, so each page reads the same way.",
			Model: models.Pages.Model, Thinking: models.Pages.Thinking, Default: defaultPagesModel, DefaultThinking: defaultPagesThinking,
			Pinned: true, Provider: models.Pages.Provider, DefaultProvider: defaultPagesProvider, On: models.Pages.On, Ons: serverEndpointChoices(models)},
		{ID: serverModelSlackFiles, Name: "Media", What: "Writes out the sound and video shared in the Slack channels apps record. It must read audio and video.",
			Model: models.SlackFiles.Model, Thinking: models.SlackFiles.Thinking, Default: defaultSlackFilesModel, DefaultThinking: defaultSlackFilesThinking},
	}}
	view.Endpoints = adminEndpointsView(models, time.Now())
	view.Shared = []string{}
	for name := range loadVaultShared() {
		view.Shared = append(view.Shared, name)
	}
	slices.Sort(view.Shared)
	for _, name := range adminAppNames() {
		config, err := loadApp(name)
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
	if change.Action == "part" && change.Name == serverModelPages {
		choice.Provider = strings.ToLower(strings.TrimSpace(change.Provider))
		choice.On = strings.TrimSpace(change.On)
	}
	switch change.Action {
	case "endpoint", "endpoint-remove", "endpoint-model", "endpoint-test":
		return adminSetEndpoint(change, by)
	case "dev":
		return adminSetDevPicks(change.Agent, change.Kind, change.Models, by)
	case "part":
		if err := checkServerModelChoice(choice); err != nil {
			return "", err
		}
		models := loadServerModels()
		if choice.On != "" {
			e, m, ok := serverEndpointModelRef(models, choice.On)
			if !ok {
				return "", fmt.Errorf("no endpoint's model %q: add the endpoint first", choice.On)
			}
			if !m.Pictures {
				return "", fmt.Errorf("%s hasn't read the test page: Test %s first; the Pages part's model must read pictures", choice.On, e.Name)
			}
		}
		switch change.Name {
		case serverModelMemory:
			models.Memory = choice
		case serverModelPages:
			models.Pages = choice
		case serverModelSlackFiles:
			models.SlackFiles = choice
		default:
			return "", fmt.Errorf("no part %q", change.Name)
		}
		if err := saveServerModels(models); err != nil {
			return "", err
		}
		adminRecord(by, "", fmt.Sprintf("set the %s model to %s, thinking %s%s%s", change.Name, choice.Model, serverThinkingWords(choice.Thinking), serverProviderWords(choice), serverOnWords(choice)))
		if change.Name == serverModelPages && choice.On != "" {
			return fmt.Sprintf("Pages are read on %s, thinking %s, from the next page, at no cost. When it is down, on %s%s. Pages the same model read on OpenRouter aren't read again.",
				choice.On, serverThinkingWords(choice.Thinking), choice.Model, serverProviderWords(choice)), nil
		}
		if change.Name == serverModelPages {
			return fmt.Sprintf("Pages are read with %s, thinking %s%s, from the next file. Pages an older reader read stay as they are: each app's owners read them again from the Knowledge view.",
				choice.Model, serverThinkingWords(choice.Thinking), serverProviderWords(choice)), nil
		}
		if change.Name == serverModelMemory {
			return fmt.Sprintf("The memory uses %s, thinking %s. Each app's memory starts again with it within a minute, except apps with a model of their own.", choice.Model, serverThinkingWords(choice.Thinking)), nil
		}
		return fmt.Sprintf("Sound and video are written out with %s, thinking %s, from the next one.", choice.Model, serverThinkingWords(choice.Thinking)), nil
	case "app", "default":
		config, err := loadApp(change.Name)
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
		if err := validateApp(config); err != nil {
			return "", err
		}
		if err := saveApp(config); err != nil {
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
