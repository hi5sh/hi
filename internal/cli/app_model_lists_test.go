package cli

import (
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeModelLists stands in for OpenRouter's and Anthropic's lists.
func fakeModelLists(t *testing.T, openRouter []modelChoice, claude []modelChoice) {
	t.Helper()
	savedOR, savedClaude := openRouterModelChoices, claudeModelChoices
	openRouterModelChoices = func() ([]modelChoice, error) { return openRouter, nil }
	claudeModelChoices = func(token string) ([]modelChoice, error) {
		if token == "" {
			return nil, errors.New("no token")
		}
		return claude, nil
	}
	t.Cleanup(func() { openRouterModelChoices, claudeModelChoices = savedOR, savedClaude })
}

var testClaudeModels = []modelChoice{{ID: "claude-opus-5-5", Name: "Claude Opus 5.5"}, {ID: "claude-sonnet-5-5", Name: "Claude Sonnet 5.5"}, {ID: "claude-opus-5", Name: "Claude Opus 5"}}

func TestModelChoices(t *testing.T) {
	choices := chatGPTChoices([]string{"gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.1-sol", "gpt-6-luna"})
	var ids []string
	for _, c := range choices {
		ids = append(ids, c.ID)
	}
	if strings.Join(ids, " ") != "gpt-sol-latest gpt-astra-latest gpt-luna-latest gpt-6.2-sol gpt-6.2-astra gpt-6.1-sol gpt-6-luna" || choices[0].Note != "the newest, now gpt-6.2-sol" {
		t.Fatalf("%v %+v", ids, choices[0])
	}
	claude := claudeChoices(testClaudeModels)
	if claude[0].ID != "opus" || claude[0].Note != "the newest, now Claude Opus 5.5" || claude[1].ID != "opus[1m]" || claude[2].ID != "sonnet" ||
		claude[len(claude)-1].ID != "claude-opus-5" {
		t.Fatalf("%+v", claude)
	}
	if bare := claudeChoices(nil); len(bare) != 3 || bare[0].ID != "opus" {
		t.Fatalf("without a list: %+v", bare)
	}
	for _, c := range []struct {
		prompt, completion, want string
		context                  int
	}{
		{"0.000003", "0.000015", "$3 in, $15 out per M tokens, 200k context", 200000},
		{"0.00000005", "0.0000002", "$0.05 in, $0.2 out per M tokens, 524k context", 524288},
		{"0", "0", "free, 131k context", 131072},
		{"", "", "", 0},
	} {
		if got := openRouterPriceNote(c.prompt, c.completion, c.context); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
}

// A list is read again after an hour; a failed read keeps the last.
func TestModelListCache(t *testing.T) {
	var cache modelListCache
	reads := 0
	read := func() ([]modelChoice, error) { reads++; return []modelChoice{{ID: "a"}}, nil }
	cache.get(read)
	cache.get(read)
	if reads != 1 {
		t.Fatal(reads)
	}
	cache.at = cache.at.Add(-2 * modelListsFor)
	if list, err := cache.get(func() ([]modelChoice, error) { return nil, errors.New("down") }); err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	var empty modelListCache
	if _, err := empty.get(func() ([]modelChoice, error) { return nil, errors.New("down") }); err == nil {
		t.Fatal("no list, no error")
	}
}

func TestAppCheckModelListed(t *testing.T) {
	setupTeamTest(t)
	fakeModelLists(t, []modelChoice{{ID: "qwen/qwen3.8-max"}, {ID: "~openai/gpt-sol-latest"}}, testClaudeModels)
	saved := appOpenRouterHasModel
	appOpenRouterHasModel = func(model string) (bool, error) {
		return model == "qwen/qwen3.8-max" || model == "~openai/gpt-sol-latest", nil
	}
	t.Cleanup(func() { appOpenRouterHasModel = saved })
	for _, ok := range []appMember{{Agent: "hermes", Model: "qwen/qwen3.8-max"}, {Agent: "hermes", Model: "gpt-sol-latest"}, {Agent: "hermes"},
		{Agent: "hermes", Provider: appProviderChatGPT, Model: "anything"}} {
		if err := appCheckModelListed(ok); err != nil {
			t.Errorf("%+v: %v", ok, err)
		}
	}
	if err := appCheckModelListed(appMember{Agent: "hermes", Model: "qwen/qwen3.8-mx"}); err == nil || !strings.Contains(err.Error(), "OpenRouter has no model qwen/qwen3.8-mx") {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(boxTokenPath()), 0o700)
	os.WriteFile(boxTokenPath(), []byte("sk-ant-oat-machine"), 0o600)
	for _, ok := range []string{"opus", "sonnet[1m]", "claude-opus-5-5", "claude-opus-5-5[1m]", "anthropic/claude-opus-5.5"} {
		if err := appCheckModelListed(appMember{Agent: "claude", Model: ok}); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	if err := appCheckModelListed(appMember{Agent: "claude", Model: "opux"}); err == nil || !strings.Contains(err.Error(), "Claude has no model opux") {
		t.Fatal(err)
	}
}

// The page's model search reads the three lists for a new app, and its
// Agents step refuses a model that isn't on its list.
func TestAdminModelsAndTheAgentsStep(t *testing.T) {
	a, olga := newAppTest(t)
	fakeChatGPTChoices(t, map[string]bool{"~openai/gpt-sol-latest": true, "openai/gpt-5.5": true, "anthropic/claude-opus-5.5": true, "qwen/qwen3.8-max": true, "openai/gpt-6-luna": true})
	fakeModelLists(t, []modelChoice{{ID: "qwen/qwen3.8-max", Name: "Qwen3.8 Max"}}, testClaudeModels)
	claims := base64.RawURLEncoding.EncodeToString([]byte(`{"https://api.openai.com/auth":{"chatgpt_account_id":"acct-1"}}`))
	writeSkillTestFile(t, codexAuthPath(), `{"auth_mode":"chatgpt","tokens":{"access_token":"h.`+claims+`.s","refresh_token":"rt"}}`, 0o600)
	var view adminDraftView
	if code := a.post(t, olga, "/api/new", map[string]any{"action": "start", "name": "orders"}, &view); code != http.StatusOK {
		t.Fatalf("start: %d %+v", code, view)
	}
	var lists modelLists
	if code := a.get(t, olga, "/api/models?draft=orders", &lists); code != http.StatusOK || len(lists.OpenRouter) != 1 ||
		len(lists.ChatGPT) == 0 || lists.ChatGPT[0].ID != "gpt-sol-latest" || len(lists.Claude) == 0 || lists.Claude[0].ID != "opus" {
		t.Fatalf("%d %+v", code, lists)
	}
	// No app named (Server → Models): OpenRouter's list.
	if code := a.get(t, olga, "/api/models", &lists); code != http.StatusOK || len(lists.OpenRouter) != 1 {
		t.Fatal(code, lists)
	}
	step := func(answers map[string]any) (int, string) {
		t.Helper()
		answers["action"], answers["name"] = "step", "orders"
		var out map[string]any
		code := a.post(t, olga, "/api/new", answers, &out)
		if code != http.StatusOK {
			return code, out["error"].(string)
		}
		return code, ""
	}
	for _, s := range []map[string]any{
		{"step": "lead", "lead_name": "Ada"},
		{"step": "slack", "bot_token": "xoxb-orders", "app_token": "xapp-orders"},
		{"step": "channel", "channel": "C07ORDERS", "ops_channel": "C07OPS"},
		{"step": "people", "owners": []string{"U07OWNER1"}},
	} {
		if code, err := step(s); code != http.StatusOK {
			t.Fatalf("%s: %s", s["step"], err)
		}
	}
	agents := func(lead, reviewer map[string]any) map[string]any {
		return map[string]any{"step": "members", "chatgpt_signin": "machine", "claude_token": "sk-ant-oat-orders", "members": map[string]any{
			"lead": lead, "coder": map[string]any{"agent": "claude", "model": "opus"}, "reviewer": reviewer}}
	}
	for want, answers := range map[string]map[string]any{
		"lead: OpenRouter has no model qwen/qwen3.8-mx":   agents(map[string]any{"agent": "hermes", "model": "qwen/qwen3.8-mx"}, map[string]any{"agent": "codex"}),
		"reviewer: the ChatGPT plan has no model gpt-7":   agents(map[string]any{"agent": "hermes", "model": "qwen/qwen3.8-max"}, map[string]any{"agent": "codex", "model": "gpt-7"}),
		"lead: the ChatGPT plan has no model gpt-6.9-sol": agents(map[string]any{"agent": "hermes", "provider": "chatgpt", "model": "gpt-6.9-sol"}, map[string]any{"agent": "codex"}),
	} {
		if code, err := step(answers); code == http.StatusOK || !strings.Contains(err, want) {
			t.Errorf("%s: %d %s", want, code, err)
		}
	}
	if code, err := step(agents(map[string]any{"agent": "hermes", "provider": "chatgpt", "model": "~openai/gpt-sol-latest"}, map[string]any{"agent": "codex", "model": "gpt-6-luna"})); code != http.StatusOK {
		t.Fatal(err)
	}
	if code := a.get(t, olga, "/api/new/draft?name=orders", &view); code != http.StatusOK || view.Config.Members["lead"].Model != "gpt-sol-latest" {
		t.Fatalf("the lead's model: %d %+v", code, view.Config.Members["lead"])
	}
}
