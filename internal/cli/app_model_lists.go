package cli

// The models each agent can run: OpenRouter's list, a ChatGPT plan's, and
// Anthropic's for a Claude sign-in. The admin page searches them as a
// model is typed, and saving a role checks its model is on the list, so a
// typo stops there and not at the role's first call.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// modelChoice is one model in a list: its name for the agent, OpenRouter's
// or Anthropic's title, and a note (its price, or what an alias runs).
type modelChoice struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	Note string `json:"note,omitempty"`
	// In and Out are OpenRouter's price per token, for estimates.
	In  float64 `json:"-"`
	Out float64 `json:"-"`
}

// modelLists are the lists the admin page searches. Problems says why a
// list is short: no sign-in to read it with, or a service that didn't
// answer.
type modelLists struct {
	OpenRouter []modelChoice     `json:"openrouter"`
	ChatGPT    []modelChoice     `json:"chatgpt"`
	Claude     []modelChoice     `json:"claude"`
	Problems   map[string]string `json:"problems,omitempty"`
}

// modelListsFor is how long a list is kept before it's read again; a
// failed read keeps the last one.
const modelListsFor = time.Hour

// modelListCache keeps a list for modelListsFor.
type modelListCache struct {
	mu   sync.Mutex
	list []modelChoice
	at   time.Time
}

func (c *modelListCache) get(read func() ([]modelChoice, error)) ([]modelChoice, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.list != nil && time.Since(c.at) < modelListsFor {
		return c.list, nil
	}
	list, err := read()
	if err != nil {
		if c.list != nil {
			return c.list, nil
		}
		return nil, err
	}
	c.list, c.at = list, time.Now()
	return list, nil
}

var openRouterModelCache, claudeModelCache modelListCache

// openRouterModelChoices lists OpenRouter's models with their price;
// tests replace it.
var openRouterModelChoices = func() ([]modelChoice, error) {
	return openRouterModelCache.get(readOpenRouterModels)
}

func readOpenRouterModels() ([]modelChoice, error) {
	response, err := (&http.Client{Timeout: 20 * time.Second}).Get(appOpenRouterUpstream + "/api/v1/models")
	if err != nil {
		return nil, fmt.Errorf("OpenRouter can't be reached to check the model: %w", err)
	}
	defer response.Body.Close()
	var list struct {
		Data []struct {
			ID            string `json:"id"`
			Name          string `json:"name"`
			ContextLength int    `json:"context_length"`
			Pricing       struct {
				Prompt     string `json:"prompt"`
				Completion string `json:"completion"`
			} `json:"pricing"`
		} `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&list); err != nil || response.StatusCode != http.StatusOK || len(list.Data) == 0 {
		return nil, fmt.Errorf("OpenRouter didn't list its models (%s)", response.Status)
	}
	choices := make([]modelChoice, 0, len(list.Data))
	for _, m := range list.Data {
		in, _ := strconv.ParseFloat(m.Pricing.Prompt, 64)
		out, _ := strconv.ParseFloat(m.Pricing.Completion, 64)
		choices = append(choices, modelChoice{ID: m.ID, Name: m.Name, Note: openRouterPriceNote(m.Pricing.Prompt, m.Pricing.Completion, m.ContextLength), In: in, Out: out})
	}
	return choices, nil
}

// openRouterPriceNote is "$3 in, $15 out per M tokens, 200k context".
func openRouterPriceNote(prompt, completion string, context int) string {
	perMillion := func(perToken string) string {
		value, err := strconv.ParseFloat(perToken, 64)
		if err != nil || value < 0 {
			return ""
		}
		return "$" + strconv.FormatFloat(math.Round(value*1e8)/100, 'f', -1, 64)
	}
	var parts []string
	if in, out := perMillion(prompt), perMillion(completion); in == "$0" && out == "$0" {
		parts = append(parts, "free")
	} else if in != "" && out != "" {
		parts = append(parts, in+" in, "+out+" out per M tokens")
	}
	if context > 0 {
		parts = append(parts, strconv.Itoa((context+500)/1000)+"k context")
	}
	return strings.Join(parts, ", ")
}

// chatGPTChoices is a plan's models, best first, each family's -latest
// alias before them (chatGPTRunModel).
func chatGPTChoices(models []string) []modelChoice {
	var aliases, plain []modelChoice
	family := regexp.MustCompile(`^gpt-[0-9]+(?:\.[0-9]+)*-([a-z]+)$`)
	seen := map[string]bool{}
	for _, model := range models {
		plain = append(plain, modelChoice{ID: model})
		match := family.FindStringSubmatch(model)
		if match == nil || seen[match[1]] {
			continue
		}
		seen[match[1]] = true
		alias := "gpt-" + match[1] + "-latest"
		run, _ := chatGPTRunModel(alias, models)
		aliases = append(aliases, modelChoice{ID: alias, Note: "the newest, now " + run})
	}
	return append(aliases, plain...)
}

// claudeModelChoices lists the models a Claude sign-in may use, from
// Anthropic; tests replace it.
var claudeModelChoices = func(token string) ([]modelChoice, error) {
	return claudeModelCache.get(func() ([]modelChoice, error) { return readClaudeModels(token) })
}

func readClaudeModels(token string) ([]modelChoice, error) {
	request, _ := http.NewRequest("GET", "https://api.anthropic.com/v1/models?limit=100", nil)
	request.Header.Set("anthropic-version", "2023-06-01")
	if strings.HasPrefix(token, "sk-ant-api") {
		request.Header.Set("x-api-key", token)
	} else {
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("anthropic-beta", "oauth-2025-04-20")
	}
	response, err := (&http.Client{Timeout: 20 * time.Second}).Do(request)
	if err != nil {
		return nil, fmt.Errorf("Anthropic can't be reached: %w", err)
	}
	defer response.Body.Close()
	var list struct {
		Data []struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
		} `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&list); err != nil || response.StatusCode != http.StatusOK || len(list.Data) == 0 {
		return nil, fmt.Errorf("Anthropic didn't list the Claude sign-in's models (%s)", response.Status)
	}
	var choices []modelChoice
	for _, m := range list.Data {
		choices = append(choices, modelChoice{ID: m.ID, Name: m.DisplayName})
	}
	return choices, nil
}

// claudeAliases are Claude Code's names for the newest of a family, as
// it takes them with --model.
var claudeAliases = []string{"opus", "sonnet", "haiku", "fable"}

// claudeChoices is Claude Code's aliases for the families the sign-in
// has, then its models, newest first as Anthropic lists them. Without a
// list, the aliases alone.
func claudeChoices(models []modelChoice) []modelChoice {
	var choices []modelChoice
	for _, alias := range claudeAliases {
		newest := ""
		for _, m := range models {
			if strings.HasPrefix(m.ID, "claude-"+alias+"-") {
				newest = firstNonEmpty(m.Name, m.ID)
				break
			}
		}
		switch {
		case newest != "":
			choices = append(choices, modelChoice{ID: alias, Note: "the newest, now " + newest})
			if alias == "opus" || alias == "sonnet" {
				choices = append(choices, modelChoice{ID: alias + "[1m]", Note: "the newest, with a 1M-token context"})
			}
		case len(models) == 0 && alias != "fable":
			choices = append(choices, modelChoice{ID: alias, Note: "the newest " + alias})
		}
	}
	return append(choices, models...)
}

// claudeListToken is a Claude token to read the model list with: the
// one given, else this machine's sign-in, else the vault's shared/claude.
func claudeListToken(token string) string {
	if token != "" {
		return token
	}
	if path, err := boxClaudeSecret(); err == nil {
		if token, err := readBoxClaudeToken(path); err == nil {
			return token
		}
	}
	if value, err := vaultSharedValue("claude"); err == nil {
		return value
	}
	return ""
}

// vaultSharedValue is a shared key's value from the vault.
func vaultSharedValue(name string) (string, error) {
	store, err := openVault()
	if err != nil {
		return "", err
	}
	data, _, found, err := store.get(vaultSharedPath(name))
	if err != nil || !found || data.Values["value"] == "" {
		return "", fmt.Errorf("shared/%s has no value", name)
	}
	return data.Values["value"], nil
}

// appModelLists reads the three lists. chatgpt is a plan's models when
// known already; else grant is read for them, when there is one. The
// Claude list is read with claudeToken, or the machine's sign-in.
func appModelLists(chatgpt []string, grant *appChatGPTGrant, claudeToken string) modelLists {
	lists := modelLists{OpenRouter: []modelChoice{}, ChatGPT: []modelChoice{}, Claude: []modelChoice{}, Problems: map[string]string{}}
	var wait sync.WaitGroup
	wait.Add(3)
	var problems sync.Map
	go func() {
		defer wait.Done()
		list, err := openRouterModelChoices()
		if err != nil {
			problems.Store("openrouter", err.Error())
			return
		}
		lists.OpenRouter = list
	}()
	go func() {
		defer wait.Done()
		models := chatgpt
		if len(models) == 0 && grant != nil {
			var err error
			if models, err = chatGPTModels(*grant); err != nil {
				problems.Store("chatgpt", err.Error())
			}
		} else if len(models) == 0 {
			problems.Store("chatgpt", "no ChatGPT sign-in to list the plan's models with: sign in first")
		}
		lists.ChatGPT = append(lists.ChatGPT, chatGPTChoices(models)...)
	}()
	go func() {
		defer wait.Done()
		var models []modelChoice
		if token := claudeListToken(claudeToken); token == "" {
			problems.Store("claude", "no Claude sign-in to list the models with; Claude Code's aliases still work")
		} else if list, err := claudeModelChoices(token); err != nil {
			problems.Store("claude", err.Error())
		} else {
			models = list
		}
		lists.Claude = append(lists.Claude, claudeChoices(models)...)
	}()
	wait.Wait()
	problems.Range(func(key, value any) bool {
		lists.Problems[key.(string)] = value.(string)
		return true
	})
	return lists
}

// appCheckModelListed checks a role's model is one its agent can run: on
// OpenRouter's list for a role on OpenRouter, on Anthropic's (or an alias)
// for Claude Code on a Claude plan. ChatGPT's plan is checked where its models are
// read. A list that can't be read doesn't stop the role.
func appCheckModelListed(member appMember) error {
	if member.Model == "" {
		return nil
	}
	switch {
	case appProvider(member) == appProviderOpenRouter:
		model := openAIOnOpenRouter(member.Model)
		if base, _, _ := strings.Cut(model, "["); member.Agent == "claude" {
			if slices.Contains(claudeAliases, base) {
				return nil // Claude Code's own name for the newest
			}
			model = claudeOpenRouterModel(model)
		}
		has, err := appOpenRouterHasModel(model)
		if err != nil {
			return err
		}
		if !has {
			return fmt.Errorf("OpenRouter has no model %s; pick one from the list", model)
		}
	case member.Agent == "claude":
		token := claudeListToken("")
		if token == "" {
			return nil
		}
		models, err := claudeModelChoices(token)
		if err != nil {
			return nil
		}
		base, _, _ := strings.Cut(member.Model, "[")
		if slices.Contains(claudeAliases, base) || slices.ContainsFunc(models, func(m modelChoice) bool { return m.ID == base }) || strings.Contains(base, "/") {
			return nil
		}
		return fmt.Errorf("Claude has no model %s; pick one from the list, such as opus or %s", member.Model, models[0].ID)
	}
	return nil
}

// errNoChatGPTModel is a ChatGPT plan without a role's model.
func errNoChatGPTModel(model string, models []string) error {
	if len(models) == 0 {
		return errors.New("the ChatGPT plan lists no models")
	}
	return fmt.Errorf("the ChatGPT plan has no model %s; it has %s", model, strings.Join(models, ", "))
}
