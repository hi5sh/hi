package cli

// Which Claude models an app's developers may use in the dev box, so they
// don't spend the plan's limits on the dearest ones. The server's admins
// pick the list for every app (Server → Models, models.json dev_models);
// an app may have its own (Agents, app.json dev_models), to let one app
// use a model the others don't. Without a list, every model but Fable.
// Each new workspace starts on the coder's model and effort, as the
// admins set them on the Agents card, not on the last pick in the chat.

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// defaultDevModels are the models developers may pick when the server's
// admins haven't said: all but Fable, the dearest.
var defaultDevModels = []string{"opus", "sonnet", "haiku"}

// serverDevModels is the server's list for every app.
func serverDevModels() []string {
	if models := loadServerModels().DevModels; models != nil {
		return models
	}
	return defaultDevModels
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

// appDevCoder is the role whose agent is Claude Code in the dev box, and
// so whose model and effort each new workspace starts with: the coder,
// else the first Claude member by name.
func appDevCoder(config appConfig) (appMember, bool) {
	if member, ok := config.Members["coder"]; ok && member.Agent == "claude" {
		return member, true
	}
	names := make([]string, 0, len(config.Members))
	for name := range config.Members {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if config.Members[name].Agent == "claude" {
			return config.Members[name], true
		}
	}
	return appMember{}, false
}

// appDevStartChoice is the model and effort a new workspace's Claude Code
// starts with: the coder's, else Opus at medium.
func appDevStartChoice(config appConfig) (model, effort string) {
	model, effort = "opus", "medium"
	if member, ok := appDevCoder(config); ok {
		model, effort = firstNonEmpty(member.Model, model), firstNonEmpty(member.Effort, effort)
	}
	return model, effort
}

// appDevAllowedModels are the models the app's developers may pick, in
// the chat's order, and whether the list is the app's own. The model a
// workspace starts with is always one: the admins chose it.
func appDevAllowedModels(config appConfig) (models []string, own bool) {
	list := serverDevModels()
	if config.DevModels != nil {
		list, own = config.DevModels, true
	}
	start, _ := appDevStartChoice(config)
	for _, family := range appDevModels {
		if slices.Contains(list, family) || appClaudeFamily(start) == family {
			models = append(models, family)
		}
	}
	return models, own
}

// appDevModelAllowed says the app's developers may pick a model.
func appDevModelAllowed(config appConfig, model string) bool {
	models, _ := appDevAllowedModels(config)
	return slices.Contains(models, model)
}

// checkDevModels refuses a model that isn't one of Claude Code's kinds.
func checkDevModels(models []string) error {
	for _, model := range models {
		if !slices.Contains(appDevModels, model) {
			return fmt.Errorf("the models are %s, not %q", strings.Join(appDevModels, ", "), model)
		}
	}
	return nil
}

// parseDevModels reads a list such as "opus,sonnet"; "none" is no model.
func parseDevModels(text string) ([]string, error) {
	models := []string{}
	if strings.TrimSpace(text) == "none" {
		return models, nil
	}
	for _, model := range strings.Split(text, ",") {
		if model = strings.ToLower(strings.TrimSpace(model)); model != "" && !slices.Contains(models, model) {
			models = append(models, model)
		}
	}
	return models, checkDevModels(models)
}

// devModelsWords says a list for people.
func devModelsWords(models []string) string {
	if len(models) == 0 {
		return "none"
	}
	return strings.Join(models, ", ")
}

// appDevClaudeCommand starts Claude Code in a new workspace on the
// admins' model and effort, whatever was picked last in another.
func appDevClaudeCommand(config appConfig, prompt string) string {
	model, effort := appDevStartChoice(config)
	return "claude --model " + shellQuote(model) + " --effort " + shellQuote(effort) + " " + shellQuote(prompt)
}

// appDevClaudeModels puts the app's list in Claude Code's settings in the
// box (availableModels), so /model typed in the Terminal offers only
// those too; it says whether it changed them.
func appDevClaudeModels(config appConfig, settings map[string]any) bool {
	models, _ := appDevAllowedModels(config)
	want := make([]any, len(models))
	for i, model := range models {
		want[i] = model
	}
	if have, ok := settings["availableModels"].([]any); ok && slices.Equal(have, want) {
		return false
	}
	settings["availableModels"] = want
	return true
}

// appDevSyncModels writes the app's lists where the box reads them now,
// as when a list changes: Codex's for the box's proxy, Claude's in Claude
// Code's settings.
func appDevSyncModels(config appConfig) error {
	if err := appDevWriteProxyModels(config); err != nil {
		return err
	}
	home := appDevHome(config.Name)
	path := filepath.Join(home, ".claude", "settings.json")
	data, ok := boxedReadToUpdate(home, path)
	if !ok || len(data) == 0 {
		return nil // no box yet: its first start writes them
	}
	settings := map[string]any{}
	if json.Unmarshal(data, &settings) != nil || !appDevClaudeModels(config, settings) {
		return nil
	}
	out, _ := json.MarshalIndent(settings, "", "  ")
	return boxedWriteFile(home, path, out, 0o600)
}
