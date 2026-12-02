package cli

// Which Codex models an app's developers may use in the dev box, as for
// Claude (app_devmodels.go): the server's list, or the app's own. Codex
// has no setting for a list of models, but in the dev box its calls go
// through the box's proxy, which reads each call's model: the proxy
// refuses a model of a family the admins turned off, and takes those out
// of the list Codex's /model offers (box_devmodels.go). The list is by
// family (gpt-6.2-astra is astra); a model of a family hi doesn't know,
// such as Codex's own codex-auto-review, goes through, so Codex's inner
// work goes on. agy calls Google at its own address, past the proxy, so
// it can't be held to a list.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// appDevCodexFamilies are the families of ChatGPT's Codex models, in the
// order the admin page shows them.
var appDevCodexFamilies = []string{"sol", "terra", "luna", "astra"}

// defaultDevCodexModels are the families developers may use when the
// server's admins haven't said: all but Astra, the dearest.
var defaultDevCodexModels = []string{"sol", "terra", "luna"}

// appDevModelsFile is the dev box proxy's copy of the families it refuses,
// in the app's keys folder (/secrets/team in the proxy); boxDevModelsEnv
// tells the proxy where it is.
const (
	appDevModelsFile = "dev-models.json"
	boxDevModelsEnv  = "HI_BOX_DEV_MODELS"
)

// appDevProxyModels is that file.
type appDevProxyModels struct {
	CodexBlocked []string `json:"codex_blocked"`
}

// serverDevCodexModels is the server's list for every app.
func serverDevCodexModels() []string {
	if models := loadServerModels().DevCodexModels; models != nil {
		return models
	}
	return defaultDevCodexModels
}

// appCodexFamilyName is an OpenAI model's family: astra for gpt-6.2-astra,
// openai/gpt-6.2-astra and gpt-astra-latest.
var appCodexFamilyName = regexp.MustCompile(`^(?:~?openai/)?gpt-(?:[0-9]+(?:\.[0-9]+)*-)?([a-z]+)`)

// appCodexFamily is a model's family, or "" for one that has none hi
// knows.
func appCodexFamily(model string) string {
	match := appCodexFamilyName.FindStringSubmatch(strings.ToLower(strings.TrimSpace(model)))
	if match == nil || !slices.Contains(appDevCodexFamilies, match[1]) {
		return ""
	}
	return match[1]
}

// appDevCodexMember is the role whose agent is Codex, whose model and
// effort a new Codex workspace starts with: the reviewer, else the first
// Codex member by name.
func appDevCodexMember(config appConfig) (appMember, bool) {
	if member, ok := config.Members["reviewer"]; ok && member.Agent == "codex" {
		return member, true
	}
	names := make([]string, 0, len(config.Members))
	for name := range config.Members {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if config.Members[name].Agent == "codex" {
			return config.Members[name], true
		}
	}
	return appMember{}, false
}

// appDevCodexStart is the model and effort a new Codex workspace starts
// with: the Codex role's, as the admins set them on Agents. Without a
// model, Codex's own first, of the families the proxy lets it list.
func appDevCodexStart(config appConfig) (model, effort string) {
	effort = "medium"
	if member, ok := appDevCodexMember(config); ok {
		model, effort = openAIOnChatGPT(member.Model), firstNonEmpty(member.Effort, effort)
	}
	return model, effort
}

// appDevAllowedCodex are the families the app's developers may use, in
// the page's order, and whether the list is the app's own. The Codex
// role's model is always one: the admins chose it.
func appDevAllowedCodex(config appConfig) (models []string, own bool) {
	list := serverDevCodexModels()
	if config.DevCodexModels != nil {
		list, own = config.DevCodexModels, true
	}
	start, _ := appDevCodexStart(config)
	for _, family := range appDevCodexFamilies {
		if slices.Contains(list, family) || appCodexFamily(start) == family {
			models = append(models, family)
		}
	}
	return models, own
}

// appDevCodexBlocked are the families the proxy refuses.
func appDevCodexBlocked(config appConfig) []string {
	allowed, _ := appDevAllowedCodex(config)
	blocked := []string{}
	for _, family := range appDevCodexFamilies {
		if !slices.Contains(allowed, family) {
			blocked = append(blocked, family)
		}
	}
	return blocked
}

// checkDevCodexModels refuses a family hi doesn't know.
func checkDevCodexModels(models []string) error {
	for _, model := range models {
		if !slices.Contains(appDevCodexFamilies, model) {
			return fmt.Errorf("the Codex models are %s, not %q", strings.Join(appDevCodexFamilies, ", "), model)
		}
	}
	return nil
}

// parseDevCodexModels reads a list such as "sol,luna"; "none" is none.
func parseDevCodexModels(text string) ([]string, error) {
	models := []string{}
	if strings.TrimSpace(text) == "none" {
		return models, nil
	}
	for _, model := range strings.Split(text, ",") {
		if model = strings.ToLower(strings.TrimSpace(model)); model != "" && !slices.Contains(models, model) {
			models = append(models, model)
		}
	}
	return models, checkDevCodexModels(models)
}

// inDevCodexOrder keeps a list in the page's order.
func inDevCodexOrder(models []string) []string {
	if models == nil {
		return nil
	}
	ordered := []string{}
	for _, family := range appDevCodexFamilies {
		if slices.Contains(models, family) {
			ordered = append(ordered, family)
		}
	}
	return ordered
}

// appDevCodexStartCommand starts Codex in a new workspace on the admins' model
// and effort, whatever was picked last in another.
func appDevCodexStartCommand(config appConfig, prompt string) string {
	model, effort := appDevCodexStart(config)
	command := "codex"
	if model != "" {
		command += " -m " + shellQuote(model)
	}
	return command + " -c " + shellQuote("model_reasoning_effort="+effort) + " " + shellQuote(prompt)
}

// appDevCodexForget takes the model and effort Codex's /model kept in the
// box's config.toml out of it, so a new workspace without a model of its
// role's starts on Codex's own first, not on the last pick.
func appDevCodexForget(team string) error {
	home := appDevHome(team)
	path := filepath.Join(home, ".codex", "config.toml")
	data, ok := boxedReadToUpdate(home, path)
	if !ok || len(data) == 0 {
		return nil
	}
	lines := strings.SplitAfter(string(data), "\n")
	kept := lines[:0]
	top, changed := true, false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			top = false
		}
		if top && (appCodexKey(trimmed, "model") || appCodexKey(trimmed, "model_reasoning_effort")) {
			changed = true
			continue
		}
		kept = append(kept, line)
	}
	if !changed {
		return nil
	}
	return boxedWriteFile(home, path, []byte(strings.Join(kept, "")), 0o600)
}

// appCodexKey says a TOML line sets key.
func appCodexKey(line, key string) bool {
	rest, ok := strings.CutPrefix(line, key)
	return ok && strings.HasPrefix(strings.TrimSpace(rest), "=")
}

// appDevWriteProxyModels writes the families the dev box's proxy refuses,
// which it reads again for each call.
func appDevWriteProxyModels(config appConfig) error {
	keys := appKeysDir(config.Name)
	if err := os.MkdirAll(keys, 0o700); err != nil {
		return err
	}
	data, _ := json.Marshal(appDevProxyModels{CodexBlocked: appDevCodexBlocked(config)})
	return writeFileAtomic(filepath.Join(keys, appDevModelsFile), append(data, '\n'), 0o600)
}
