package cli

// The model and effort picker beside the dev page chat's message box, for
// Claude Code, Codex, and agy: which model families and effort levels it
// shows. The server's admins pick them for every app (Server → Models,
// models.json dev_picks); an app may have its own (Agents, app.json
// dev_picks), to let one app use a model the others don't. Unless they
// say otherwise, every family but the dearest (Claude's Fable, Codex's
// Astra) and every effort. The picker types the agent's own command
// (/model, /effort), as someone would in the Terminal; the Terminal
// itself isn't held to the list, on purpose: most developers use the
// picker, and there's less to break. Each new Claude workspace starts on
// the coder's model and effort, as the admins set them on Agents.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// appDevPickModel is a family the picker shows: its id, as the admin page
// keeps it, and its name for people.
type appDevPickModel struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// appDevPickerKind is what an agent's picker can show.
type appDevPickerKind struct {
	Name    string
	Models  []appDevPickModel
	Efforts []string
	Off     []string // families hidden unless the admins show them
}

// appDevAgents are the agents with a picker, in the admin page's order.
var appDevAgents = []string{"claude", "codex", "agy"}

var appDevPickerKinds = map[string]appDevPickerKind{
	"claude": {Name: "Claude Code", Models: []appDevPickModel{{"fable", "Fable"}, {"opus", "Opus"}, {"sonnet", "Sonnet"}, {"haiku", "Haiku"}},
		Efforts: []string{"low", "medium", "high", "xhigh", "max"}, Off: []string{"fable"}},
	"codex": {Name: "Codex", Models: []appDevPickModel{{"sol", "Sol"}, {"terra", "Terra"}, {"luna", "Luna"}, {"astra", "Astra"}},
		Efforts: []string{"low", "medium", "high", "xhigh", "max"}, Off: []string{"astra"}},
	"agy": {Name: "agy", Models: []appDevPickModel{{"neon", "Gemini Neon"}, {"carbon", "Gemini Carbon"}, {"hydrogen", "Gemini Hydrogen"},
		{"orchestrator", "Orchestrator"}, {"opus", "Claude Opus"}, {"sonnet", "Claude Sonnet"}},
		Efforts: []string{"low", "medium", "high", "xhigh"}},
}

// agyModelNames is what agy's /model takes for a family; its names carry
// the version, so a new one is a change here.
var agyModelNames = map[string]string{"neon": "gemini-4-neon", "carbon": "gemini-4-carbon", "hydrogen": "gemini-4-hydrogen",
	"orchestrator": "gemini-pro-orchestrator", "opus": "claude-opus-5-5", "sonnet": "claude-sonnet-5-5"}

// appDevPicks are the families and efforts a picker shows; nil follows
// the server's, or hi's defaults.
type appDevPicks struct {
	Models  []string `json:"models,omitzero"`
	Efforts []string `json:"efforts,omitzero"`
}

// appDevKindIDs are a kind's family ids.
func appDevKindIDs(agent string) []string {
	var ids []string
	for _, model := range appDevPickerKinds[agent].Models {
		ids = append(ids, model.ID)
	}
	return ids
}

// serverDevPicks is the server's families and efforts for an agent, hi's
// defaults where it set none.
func serverDevPicks(agent string) appDevPicks {
	server := loadServerModels()
	picks := server.DevPicks[agent]
	if agent == "claude" && picks.Models == nil {
		picks.Models = server.DevModels // as hi 2.6.336 kept them
	}
	kind := appDevPickerKinds[agent]
	if picks.Models == nil {
		for _, id := range appDevKindIDs(agent) {
			if !slices.Contains(kind.Off, id) {
				picks.Models = append(picks.Models, id)
			}
		}
	}
	if picks.Efforts == nil {
		picks.Efforts = kind.Efforts
	}
	return picks
}

// appDevAllowed is what an app's picker for an agent shows, in the kind's
// order, and whether its families and its efforts are the app's own. The
// coder's model and effort are always there: the admins chose them.
func appDevAllowed(config appConfig, agent string) (picks appDevPicks, ownModels, ownEfforts bool) {
	list := serverDevPicks(agent)
	own := config.DevPicks[agent]
	if agent == "claude" && own.Models == nil {
		own.Models = config.DevModels // as hi 2.6.336 kept them
	}
	if own.Models != nil {
		list.Models, ownModels = own.Models, true
	}
	if own.Efforts != nil {
		list.Efforts, ownEfforts = own.Efforts, true
	}
	startModel, startEffort := "", ""
	if agent == "claude" {
		startModel, startEffort = appDevStartChoice(config)
		startModel = appClaudeFamily(startModel)
	}
	picks = appDevPicks{Models: []string{}, Efforts: []string{}}
	for _, id := range appDevKindIDs(agent) {
		if slices.Contains(list.Models, id) || id == startModel {
			picks.Models = append(picks.Models, id)
		}
	}
	for _, effort := range appDevPickerKinds[agent].Efforts {
		if slices.Contains(list.Efforts, effort) || effort == startEffort {
			picks.Efforts = append(picks.Efforts, effort)
		}
	}
	return picks, ownModels, ownEfforts
}

// parseDevPicks reads a list of an agent's families or efforts, such as
// "opus,sonnet"; "none" is none.
func parseDevPicks(agent, what, text string) ([]string, error) {
	list := []string{}
	if strings.TrimSpace(text) != "none" {
		for _, item := range strings.Split(text, ",") {
			if item = strings.ToLower(strings.TrimSpace(item)); item != "" && !slices.Contains(list, item) {
				list = append(list, item)
			}
		}
	}
	return list, checkDevPicks(agent, what, list)
}

// checkDevPicks refuses an agent, a family, or an effort hi doesn't know.
func checkDevPicks(agent, what string, list []string) error {
	kind, ok := appDevPickerKinds[agent]
	if !ok {
		return fmt.Errorf("the agent is %s, not %q", strings.Join(appDevAgents, ", "), agent)
	}
	known := kind.Efforts
	if what == "models" {
		known = appDevKindIDs(agent)
	} else if what != "efforts" {
		return fmt.Errorf("models or efforts, not %q", what)
	}
	for _, item := range list {
		if !slices.Contains(known, item) {
			return fmt.Errorf("%s's %s are %s, not %q", kind.Name, what, strings.Join(known, ", "), item)
		}
	}
	return nil
}

// setDevPicks puts a list in picks; nil follows the next level up.
func setDevPicks(picks map[string]appDevPicks, agent, what string, list []string) map[string]appDevPicks {
	if picks == nil {
		picks = map[string]appDevPicks{}
	}
	entry := picks[agent]
	if what == "models" {
		entry.Models = list
	} else {
		entry.Efforts = list
	}
	if entry.Models == nil && entry.Efforts == nil {
		delete(picks, agent)
	} else {
		picks[agent] = entry
	}
	if len(picks) == 0 {
		return nil
	}
	return picks
}

// devModelsWords says a list for people.
func devModelsWords(models []string) string {
	if len(models) == 0 {
		return "none"
	}
	return strings.Join(models, ", ")
}

// appClaudeFamily is the kind of a Claude model as /model takes it (opus
// for claude-opus-5-5), or "" for a model that isn't one of them.
func appClaudeFamily(model string) string {
	model = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(model), "claude-"))
	for _, family := range appDevModels {
		if model == family || strings.HasPrefix(model, family+"-") {
			return family
		}
	}
	return ""
}

// appCodexFamilyName is an OpenAI model's family: sol for gpt-6.2-sol.
var appCodexFamilyName = regexp.MustCompile(`^(?:~?openai/)?gpt-(?:([0-9]+(?:\.[0-9]+)*)-)?([a-z]+)`)

// appCodexFamily is a Codex model's family and version, or "" for one
// the picker doesn't show.
func appCodexFamily(model string) (family, version string) {
	match := appCodexFamilyName.FindStringSubmatch(strings.ToLower(strings.TrimSpace(model)))
	if match == nil || !slices.Contains(appDevKindIDs("codex"), match[2]) {
		return "", ""
	}
	return match[2], match[1]
}

// appAgyFamily is the family of the model agy names on its screen, such
// as Gemini 4 Hydrogen or Claude Opus 5.5.
func appAgyFamily(name string) string {
	name = strings.ToLower(name)
	for _, id := range appDevKindIDs("agy") {
		if strings.Contains(name, id) {
			return id
		}
	}
	return ""
}

// appDevMember is the role whose agent is agent in the dev box, and so
// who pays for it there, and for Claude Code whose model and effort each
// new workspace starts with: the coder, else the first such member by name.
func appDevMember(config appConfig, agent string) (appMember, bool) {
	if member, ok := config.Members["coder"]; ok && member.Agent == agent {
		return member, true
	}
	names := make([]string, 0, len(config.Members))
	for name := range config.Members {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if config.Members[name].Agent == agent {
			return config.Members[name], true
		}
	}
	return appMember{}, false
}

// appDevStartChoice is the model and effort a new workspace's Claude Code
// starts with: the coder's, else Opus at medium.
func appDevStartChoice(config appConfig) (model, effort string) {
	model, effort = "opus", "medium"
	if member, ok := appDevMember(config, "claude"); ok {
		model, effort = firstNonEmpty(appRunModel(member), model), firstNonEmpty(member.Effort, effort)
	}
	return model, effort
}

// appDevClaudeCommand starts Claude Code in a new workspace on the
// admins' model and effort, whatever was picked last in another.
func appDevClaudeCommand(config appConfig, prompt string) string {
	model, effort := appDevStartChoice(config)
	return "claude --model " + shellQuote(model) + " --effort " + shellQuote(effort) + " " + shellQuote(prompt)
}

// appDevPickView is the picker as the chat shows it: what it offers, and
// what the agent answers with now.
type appDevPickView struct {
	Models  []appDevPickModel `json:"models"`
	Efforts []string          `json:"efforts"`
	Model   string            `json:"model,omitempty"` // the family now
	Label   string            `json:"label,omitempty"` // its name with the version, such as Opus 5.5
	Effort  string            `json:"effort,omitempty"`
}

// appDevPickFor is an app's picker for an agent, with what it answers
// with now; the one it answers with shows even when it's hidden.
func appDevPickFor(config appConfig, agent, model, label, effort string) *appDevPickView {
	picks, _, _ := appDevAllowed(config, agent)
	view := &appDevPickView{Models: []appDevPickModel{}, Efforts: []string{}, Model: model, Label: label, Effort: effort}
	for _, m := range appDevPickerKinds[agent].Models {
		if slices.Contains(picks.Models, m.ID) || m.ID == model {
			view.Models = append(view.Models, m)
		}
	}
	for _, e := range appDevPickerKinds[agent].Efforts {
		if slices.Contains(picks.Efforts, e) || e == effort {
			view.Efforts = append(view.Efforts, e)
		}
	}
	return view
}

// appClaudeLabel is a Claude model's name with its version: Opus 5.5 for
// claude-opus-5-5, Sonnet for claude-sonnet.
func appClaudeLabel(model string) string {
	family := appClaudeFamily(model)
	if family == "" {
		return ""
	}
	label := strings.ToUpper(family[:1]) + family[1:]
	rest := strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(model), "claude-"), family)
	parts := strings.Split(strings.TrimPrefix(rest, "-"), "-")
	if len(parts) >= 2 && parts[0] != "" && len(parts[1]) >= 1 && len(parts[1]) <= 2 {
		return label + " " + parts[0] + "." + parts[1]
	}
	if len(parts) >= 1 && parts[0] != "" && len(parts[0]) <= 2 {
		return label + " " + parts[0]
	}
	return label
}

// appCodexLabel is a Codex model's name with its version: Sol 6.2.
func appCodexLabel(model string) string {
	family, version := appCodexFamily(model)
	if family == "" {
		return model
	}
	return strings.TrimSpace(strings.ToUpper(family[:1]) + family[1:] + " " + version)
}

// appDevCodexNow reads a Codex session's last turn for its model and
// effort, and when.
//
// The file is in the dev box's home, which the box writes: it is opened
// under home, so a link the box put there isn't followed out of it.
func appDevCodexNow(home, host string) (model, effort string, at time.Time) {
	file, err := boxedOpenFile(home, host)
	if err != nil {
		return "", "", at
	}
	defer file.Close()
	const tail = 512 << 10
	if info, err := file.Stat(); err == nil && info.Size() > tail {
		file.Seek(info.Size()-tail, io.SeekStart)
	}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for scanner.Scan() {
		line := scanner.Bytes()
		if !strings.Contains(string(line), `"turn_context"`) {
			continue
		}
		var entry struct {
			Timestamp time.Time `json:"timestamp"`
			Type      string    `json:"type"`
			Payload   struct {
				Model  string `json:"model"`
				Effort string `json:"effort"`
			} `json:"payload"`
		}
		if json.Unmarshal(line, &entry) == nil && entry.Type == "turn_context" && entry.Payload.Model != "" {
			model, effort, at = entry.Payload.Model, entry.Payload.Effort, entry.Timestamp
		}
	}
	return model, effort, at
}

// appDevAgyFooter is agy's line under its box: the model, and the effort
// ("Gemini 4 Neon · high").
var appDevAgyFooter = regexp.MustCompile(`(?m)\s{2,}((?:Gemini|Claude|Orchestrator)[^·\n]*?)\s+·\s+(low|medium|high|xhigh|max)\s*$`)

// appDevAgyNow is the model and effort agy's screen says it answers with.
func appDevAgyNow(screen string) (name, effort string) {
	matches := appDevAgyFooter.FindAllStringSubmatch(screen, -1)
	if len(matches) == 0 {
		return "", ""
	}
	last := matches[len(matches)-1]
	return strings.TrimSpace(last[1]), last[2]
}

// appDevCodexModel is the model Codex's /model takes for a family: the
// newest of it that Codex lists in the box (its models_cache.json).
func appDevCodexModel(team, family string) (string, error) {
	home := appDevHome(team)
	data, err := boxedReadFile(home, filepath.Join(home, ".codex", "models_cache.json"))
	if err != nil {
		return "", errors.New("Codex hasn't listed its models in the dev box yet: pick with /model in the Terminal")
	}
	var cache struct {
		Models []struct {
			Slug       string `json:"slug"`
			Visibility string `json:"visibility"`
		} `json:"models"`
	}
	json.Unmarshal(data, &cache)
	var slugs []string
	for _, model := range cache.Models {
		if f, _ := appCodexFamily(model.Slug); f == family && model.Visibility != "hide" {
			slugs = append(slugs, model.Slug)
		}
	}
	if best, ok := chatGPTRunModel("gpt-"+family+"-latest", slugs); ok {
		return best, nil
	}
	return "", fmt.Errorf("Codex lists no %s model in the dev box", family)
}

// appDevPickCommands are what the picker types in the agent's terminal
// for a model, an effort, or both.
func appDevPickCommands(team, agent, model, effort string) ([]string, error) {
	var commands []string
	switch agent {
	case "claude":
		if model != "" {
			commands = append(commands, "/model "+model)
		}
		if effort != "" {
			commands = append(commands, "/effort "+effort)
		}
	case "codex":
		command := "/model"
		if model != "" {
			slug, err := appDevCodexModel(team, model)
			if err != nil {
				return nil, err
			}
			command += " " + slug
		}
		if effort != "" {
			command += " --reasoning=" + effort
		}
		commands = append(commands, command)
	case "agy":
		if model != "" {
			commands = append(commands, "/model "+agyModelNames[model])
		}
		if effort != "" {
			commands = append(commands, "/effort "+effort)
		}
	}
	return commands, nil
}
