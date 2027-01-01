package cli

// Endpoints (hi_model_endpoints.md, release 2): OpenAI-compatible servers
// the org runs, as a DGX farm's gateway, which the server's owner and
// admins add in Server → Models. Each has a URL, a shared key from the
// server's vault, how many calls this machine sends it at once, and its
// models, each with the OpenRouter model it is. The Pages part can run on
// one of them, with its OpenRouter model as the fallback; the calls go
// through the app's models proxy (endpoint_calls.go).

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// endpointAtOnceDefault is how many calls a machine sends an
	// endpoint at once, for all its apps: two machines at 8 leave a farm
	// that runs best at 24-32 a Spark room for its own crawler.
	endpointAtOnceDefault = 8
	endpointAtOnceMax     = 64
	// endpointTestMaxTokens bounds the test page's answer.
	endpointTestMaxTokens = 4096
)

// endpointTestPage is a delivery note with a table: Test sends it to
// each model, which reads pictures when its answer has the table's
// numbers.
//
//go:embed endpoint_page.png
var endpointTestPage []byte

// endpointNoPictures is a tested model's problem when it answered, but
// not with the test page's table: it reads text only.
const endpointNoPictures = "it didn't read the test page's table"

// endpointTestWords are what an answer to the test page must have.
var endpointTestWords = []string{"4711", "Bracket", "1200"}

var endpointNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,30}$`)

// endpointReserved are names an endpoint can't take: hi's own, and
// OpenRouter's vendors, whose models are "<vendor>/<model>" as an
// endpoint's are "<endpoint>/<model>".
var endpointReserved = []string{"openrouter", "local", "hi", "api", "openai", "anthropic", "google", "qwen", "z-ai", "meta-llama",
	"mistralai", "deepseek", "x-ai", "moonshotai", "minimax", "nvidia", "microsoft", "amazon", "cohere", "perplexity", "baidu", "ai21",
	"inflection", "nousresearch", "thudm", "tencent", "bytedance", "stepfun", "liquid", "ibm-granite", "inception", "arcee-ai"}

// serverEndpoint is an endpoint in the server's models.json.
type serverEndpoint struct {
	Name string `json:"name"`
	URL  string `json:"url"` // its OpenAI base, as http://inference.corp.example:4000/v1
	// Shared is the shared key in the server's vault the calls send:
	// shared/<Shared>.
	Shared string                `json:"shared"`
	AtOnce int                   `json:"at_once,omitempty"` // 0 is endpointAtOnceDefault
	Models []serverEndpointModel `json:"models,omitempty"`
	Added  time.Time             `json:"added,omitzero"`
	By     string                `json:"by,omitempty"`
}

// serverEndpointModel is one of an endpoint's models.
type serverEndpointModel struct {
	ID string `json:"id"`
	// Is is the OpenRouter model it is, as qwen/qwen4-35b-a3b: where its
	// calls go when the endpoint is down, and the page reader's identity,
	// so a page read on either is the same model's.
	Is string `json:"is,omitempty"`
	// Pictures says it read the test page; Seconds is how long that took.
	Pictures bool      `json:"pictures,omitempty"`
	Seconds  float64   `json:"seconds,omitempty"`
	Tested   time.Time `json:"tested,omitzero"`
	Problem  string    `json:"problem,omitempty"`
}

func (e serverEndpoint) atOnce() int {
	if e.AtOnce <= 0 {
		return endpointAtOnceDefault
	}
	return min(e.AtOnce, endpointAtOnceMax)
}

func (e serverEndpoint) model(id string) (serverEndpointModel, bool) {
	for _, m := range e.Models {
		if m.ID == id {
			return m, true
		}
	}
	return serverEndpointModel{}, false
}

// key is the endpoint's key, from the server's vault.
func (e serverEndpoint) key() (string, error) { return vaultSharedValue(e.Shared) }

// serverEndpointNamed is the server's endpoint by its name.
func serverEndpointNamed(models serverModels, name string) (serverEndpoint, bool) {
	for _, e := range models.Endpoints {
		if e.Name == name {
			return e, true
		}
	}
	return serverEndpoint{}, false
}

// serverEndpointModelRef is "<endpoint>/<model>" as the server's endpoint
// and one of its models.
func serverEndpointModelRef(models serverModels, ref string) (serverEndpoint, serverEndpointModel, bool) {
	name, id, ok := strings.Cut(ref, "/")
	if !ok {
		return serverEndpoint{}, serverEndpointModel{}, false
	}
	e, ok := serverEndpointNamed(models, name)
	if !ok {
		return serverEndpoint{}, serverEndpointModel{}, false
	}
	m, ok := e.model(id)
	return e, m, ok
}

// checkEndpointURL is an endpoint's URL as kept: http or https, a host,
// no trailing slash, no key or query in it.
func checkEndpointURL(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("the URL is the endpoint's OpenAI base, as http://inference.corp.example:4000/v1, not %q", raw)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("the URL has no name, password or query in it: the key is a shared key in the vault")
	}
	return raw, nil
}

// checkEndpointName refuses a name that isn't short and plain, or that an
// OpenRouter vendor has.
func checkEndpointName(name string) error {
	if !endpointNamePattern.MatchString(name) {
		return fmt.Errorf("an endpoint's name is 2-31 small letters, digits and dashes, as dgx, not %q", name)
	}
	if slices.Contains(endpointReserved, name) {
		return fmt.Errorf("%s is a name OpenRouter's models start with; pick another, as dgx", name)
	}
	if list, err := openRouterModelChoices(); err == nil {
		for _, m := range list {
			if vendor, _, _ := strings.Cut(m.ID, "/"); strings.TrimPrefix(vendor, "~") == name {
				return fmt.Errorf("%s is a name OpenRouter's models start with; pick another, as dgx", name)
			}
		}
	}
	return nil
}

// endpointClient is how hi talks to an endpoint for the admin page;
// tests replace it.
var endpointClient = &http.Client{Timeout: 3 * time.Minute}

// endpointListModels is the models the endpoint lists.
var endpointListModels = func(e serverEndpoint) ([]string, error) {
	key, err := e.key()
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequest("GET", e.URL+"/models", nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+key)
	response, err := (&http.Client{Timeout: 20 * time.Second}).Do(request)
	if err != nil {
		return nil, fmt.Errorf("%s doesn't answer: %v", e.Name, err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("%s refused the key in shared/%s", e.Name, e.Shared)
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %d to its list of models", e.Name, response.StatusCode)
	}
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("%s's list of models isn't OpenAI's: %v", e.Name, err)
	}
	var ids []string
	for _, m := range list.Data {
		if m.ID != "" && !slices.Contains(ids, m.ID) {
			ids = append(ids, m.ID)
		}
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("%s lists no models", e.Name)
	}
	return ids, nil
}

// endpointContext is how many tokens the endpoint says that one of its
// models takes in, as vLLM and LiteLLM say it; 0 when it doesn't say.
var endpointContext = func(ctx context.Context, e serverEndpoint, id string) int {
	key, err := e.key()
	if err != nil {
		return 0
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for _, address := range []string{e.URL + "/models", strings.TrimSuffix(e.URL, "/v1") + "/model/info"} {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return 0
		}
		request.Header.Set("Authorization", "Bearer "+key)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			return 0
		}
		body, _ := io.ReadAll(io.LimitReader(response.Body, 4<<20))
		response.Body.Close()
		var list struct {
			Data []struct {
				ID     string `json:"id"`
				Name   string `json:"model_name"`
				Length int    `json:"max_model_len"`
				Info   struct {
					Input int `json:"max_input_tokens"`
				} `json:"model_info"`
			} `json:"data"`
		}
		if json.Unmarshal(body, &list) != nil {
			continue
		}
		for _, m := range list.Data {
			if size := max(m.Length, m.Info.Input); size > 0 && (m.ID == id || m.Name == id) {
				return size
			}
		}
	}
	return 0
}

// endpointTestModel sends the test page to one model, with the page
// reader's prompt and thinking: what it wrote, and how long it took.
var endpointTestModel = func(e serverEndpoint, id, thinking string) (string, float64, error) {
	key, err := e.key()
	if err != nil {
		return "", 0, err
	}
	ask := map[string]any{"model": id, "max_tokens": endpointTestMaxTokens, "temperature": 0,
		"messages": []any{map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(endpointTestPage)}},
			map[string]string{"type": "text", "text": knowledgePagePrompt}}}}}
	endpointThinking(ask, thinking)
	body, _ := json.Marshal(ask)
	request, err := http.NewRequest("POST", e.URL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", 0, err
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Content-Type", "application/json")
	start := time.Now()
	response, err := endpointClient.Do(request)
	if err != nil {
		return "", 0, fmt.Errorf("%s doesn't answer: %v", e.Name, err)
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	seconds := time.Since(start).Seconds()
	var reply struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if response.StatusCode != http.StatusOK || json.Unmarshal(data, &reply) != nil || len(reply.Choices) == 0 {
		return "", seconds, fmt.Errorf("%s answered %d: %s", e.Name, response.StatusCode, clipRunes(qFirstLine(string(data), ""), 200))
	}
	return strings.TrimSpace(reply.Choices[0].Message.Content), seconds, nil
}

// endpointGuessIs is the OpenRouter model an endpoint's model likely is:
// the one whose name after its vendor is the same.
func endpointGuessIs(id string) string {
	list, err := openRouterModelChoices()
	if err != nil {
		return ""
	}
	plain := func(s string) string { return strings.NewReplacer("_", "-", ".", "-").Replace(strings.ToLower(s)) }
	for _, m := range list {
		if _, name, ok := strings.Cut(m.ID, "/"); ok && !strings.Contains(m.ID, ":") && plain(name) == plain(id) {
			return m.ID
		}
	}
	return ""
}

// endpointRefreshModels reads the endpoint's models again, keeping what
// the admin said each is.
func endpointRefreshModels(e serverEndpoint) (serverEndpoint, error) {
	ids, err := endpointListModels(e)
	if err != nil {
		return e, err
	}
	var models []serverEndpointModel
	for _, id := range ids {
		m, had := e.model(id)
		if !had {
			m = serverEndpointModel{ID: id, Is: endpointGuessIs(id)}
		}
		models = append(models, m)
	}
	e.Models = models
	return e, nil
}

// updateServerEndpoint changes one endpoint in models.json.
func updateServerEndpoint(name string, change func(*serverEndpoint) error) (serverEndpoint, error) {
	models := loadServerModels()
	for i := range models.Endpoints {
		if models.Endpoints[i].Name == name {
			if err := change(&models.Endpoints[i]); err != nil {
				return serverEndpoint{}, err
			}
			return models.Endpoints[i], saveServerModels(models)
		}
	}
	return serverEndpoint{}, fmt.Errorf("the server has no endpoint %q", name)
}

// adminSetEndpoint adds an endpoint or changes one, removes one, tests
// one, or says which OpenRouter model one of its models is.
func adminSetEndpoint(change adminOrgChange, by string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(change.Name))
	switch change.Action {
	case "endpoint":
		return adminAddEndpoint(change, name, by)
	case "endpoint-remove":
		models := loadServerModels()
		if _, ok := serverEndpointNamed(models, name); !ok {
			return "", fmt.Errorf("the server has no endpoint %q", name)
		}
		if on, _, _ := strings.Cut(models.Pages.On, "/"); on == name {
			return "", fmt.Errorf("the Pages part runs on %s: move it to OpenRouter first", name)
		}
		models.Endpoints = slices.DeleteFunc(models.Endpoints, func(e serverEndpoint) bool { return e.Name == name })
		if err := saveServerModels(models); err != nil {
			return "", err
		}
		adminRecord(by, "", "removed the endpoint "+name)
		return fmt.Sprintf("hi sends nothing to %s from now on.", name), nil
	case "endpoint-model":
		id, is := strings.TrimSpace(change.ID), strings.TrimSpace(change.Model)
		if is != "" && (!agentModelName.MatchString(is) || !strings.Contains(is, "/")) {
			return "", fmt.Errorf("it is an OpenRouter model, as qwen/qwen4-35b-a3b, not %q", is)
		}
		if _, err := updateServerEndpoint(name, func(e *serverEndpoint) error {
			for i := range e.Models {
				if e.Models[i].ID == id {
					e.Models[i].Is = is
					return nil
				}
			}
			return fmt.Errorf("%s lists no model %q", name, id)
		}); err != nil {
			return "", err
		}
		adminRecord(by, "", fmt.Sprintf("said %s/%s is %s", name, id, firstNonEmpty(is, "no OpenRouter model")))
		if is == "" {
			return fmt.Sprintf("%s/%s is no OpenRouter model: when %s is down, its calls fail.", name, id, name), nil
		}
		return fmt.Sprintf("%s/%s is %s: when %s is down, its calls go there.", name, id, is, name), nil
	case "endpoint-test":
		return adminTestEndpoint(name, by)
	}
	return "", errors.New("endpoint, endpoint-remove, endpoint-model, or endpoint-test")
}

func adminAddEndpoint(change adminOrgChange, name, by string) (string, error) {
	link, err := checkEndpointURL(change.URL)
	if err != nil {
		return "", err
	}
	shared := strings.TrimPrefix(strings.TrimSpace(change.Shared), "shared/")
	if loadVaultShared()[shared] == nil {
		return "", fmt.Errorf("the vault has no shared key %q: add the endpoint's key in Vault → Shared keys first", shared)
	}
	if change.AtOnce < 0 || change.AtOnce > endpointAtOnceMax {
		return "", fmt.Errorf("at most at once is 1-%d, or empty for %d", endpointAtOnceMax, endpointAtOnceDefault)
	}
	models := loadServerModels()
	e, had := serverEndpointNamed(models, name)
	if !had {
		if err := checkEndpointName(name); err != nil {
			return "", err
		}
		e = serverEndpoint{Name: name, Added: time.Now().UTC(), By: by}
	}
	e.URL, e.Shared, e.AtOnce = link, shared, change.AtOnce
	refreshed, listErr := endpointRefreshModels(e)
	if listErr == nil {
		e = refreshed
	}
	if had {
		for i := range models.Endpoints {
			if models.Endpoints[i].Name == name {
				models.Endpoints[i] = e
			}
		}
	} else {
		models.Endpoints = append(models.Endpoints, e)
	}
	if err := saveServerModels(models); err != nil {
		return "", err
	}
	verb := "added"
	if had {
		verb = "changed"
	}
	adminRecord(by, "", fmt.Sprintf("%s the endpoint %s at %s, key shared/%s, %d at once", verb, name, link, shared, e.atOnce()))
	if listErr != nil {
		return fmt.Sprintf("hi keeps %s, but couldn't read its models: %v. Test reads them again.", name, listErr), nil
	}
	ids := make([]string, 0, len(e.Models))
	for _, m := range e.Models {
		ids = append(ids, m.ID)
	}
	return fmt.Sprintf("hi keeps %s, with %s. Test checks which read pictures.", name, strings.Join(ids, ", ")), nil
}

// adminTestEndpoint reads the models again and sends each the test page.
func adminTestEndpoint(name, by string) (string, error) {
	e, ok := serverEndpointNamed(loadServerModels(), name)
	if !ok {
		return "", fmt.Errorf("the server has no endpoint %q", name)
	}
	e, err := endpointRefreshModels(e)
	if err != nil {
		return "", err
	}
	thinking := loadServerModels().Pages.Thinking
	var lines []string
	for i, m := range e.Models {
		text, seconds, err := endpointTestModel(e, m.ID, thinking)
		m.Tested, m.Seconds, m.Problem = time.Now().UTC(), seconds, ""
		m.Pictures = err == nil && endpointReadTestPage(text)
		switch {
		case err != nil:
			m.Problem = clipRunes(err.Error(), 300)
			lines = append(lines, fmt.Sprintf("%s: %s", m.ID, m.Problem))
		case m.Pictures:
			lines = append(lines, fmt.Sprintf("%s read the test page in %.1f seconds: %s", m.ID, seconds, clipRunes(strings.Join(strings.Fields(text), " "), 160)))
		default:
			m.Problem = endpointNoPictures
			lines = append(lines, fmt.Sprintf("%s answered in %.1f seconds, but not with the test page's table: it may not read pictures", m.ID, seconds))
		}
		e.Models[i] = m
	}
	if _, err := updateServerEndpoint(name, func(kept *serverEndpoint) error {
		kept.Models = e.Models
		return nil
	}); err != nil {
		return "", err
	}
	adminRecord(by, "", "tested the endpoint "+name)
	return strings.Join(lines, "\n"), nil
}

// endpointReadTestPage says whether an answer has the test page's table.
func endpointReadTestPage(text string) bool {
	for _, word := range endpointTestWords {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

// adminEndpoint is an endpoint on the admin page: its settings, never
// its key, and how it is doing on this machine.
type adminEndpoint struct {
	Name   string                `json:"name"`
	URL    string                `json:"url"`
	Shared string                `json:"shared"`
	AtOnce int                   `json:"at_once"`
	Models []serverEndpointModel `json:"models"`
	// NoKey says the shared key is gone from the vault.
	NoKey      bool      `json:"no_key,omitempty"`
	Down       bool      `json:"down,omitempty"`
	LastDown   time.Time `json:"last_down,omitzero"`
	Error      string    `json:"error,omitempty"`
	KeyRefused bool      `json:"key_refused,omitempty"`
	// PageSeconds is how long a page took on average, read here.
	PageSeconds float64 `json:"page_seconds,omitempty"`
	Pages       int     `json:"pages,omitempty"`
	InUse       int     `json:"in_use"`
}

func adminEndpointsView(models serverModels, now time.Time) []adminEndpoint {
	shared := loadVaultShared()
	view := []adminEndpoint{}
	for _, e := range models.Endpoints {
		state := loadEndpointState(e.Name)
		view = append(view, adminEndpoint{Name: e.Name, URL: e.URL, Shared: e.Shared, AtOnce: e.atOnce(), Models: append([]serverEndpointModel{}, e.Models...),
			NoKey: shared[e.Shared] == nil, Down: state.DownUntil.After(now), LastDown: state.LastDown, Error: state.Error,
			KeyRefused: !state.KeyRefused.IsZero() && state.KeyRefused.After(state.Back), PageSeconds: state.PageSeconds, Pages: state.Pages,
			InUse: endpointInUse(e)})
	}
	return view
}

// serverEndpointChoices are "<endpoint>/<model>" for each model that
// reads pictures, for the Pages part's Runs on.
func serverEndpointChoices(models serverModels) []string {
	choices := []string{}
	for _, e := range models.Endpoints {
		for _, m := range e.Models {
			if m.Pictures {
				choices = append(choices, e.Name+"/"+m.ID)
			}
		}
	}
	return choices
}

// serverEndpointCommand is hi server endpoint, on the server's machine:
// what the admin page's Endpoints card does.
func serverEndpointCommand(args []string, stdout io.Writer) error {
	usage := usageError{`usage: hi server endpoint                       the endpoints, and where the Pages part runs
       hi server endpoint add <name> --url <url> --key shared/<name> [--at-once N]
       hi server endpoint test <name>          read its models again; send each the test page
       hi server endpoint is <name>/<model> <openrouter model>
       hi server endpoint pages <name>/<model> | openrouter
       hi server endpoint remove <name>`}
	if adminOrgDir() == "" {
		return errors.New("this machine has no server: endpoints are the server's (hi server init)")
	}
	by := adminActor()
	say := func(text string, err error) error {
		if err == nil {
			fmt.Fprintln(stdout, text)
		}
		return err
	}
	if len(args) == 0 {
		models := loadServerModels()
		if len(models.Endpoints) == 0 {
			fmt.Fprintln(stdout, "No endpoints. hi server endpoint add <name> --url <url> --key shared/<name> adds one.")
		}
		for _, e := range adminEndpointsView(models, time.Now()) {
			state := "up"
			if e.Down {
				state = "down: " + e.Error
			}
			fmt.Fprintf(stdout, "%s  %s  key shared/%s  %d at once  %s\n", e.Name, e.URL, e.Shared, e.AtOnce, state)
			for _, m := range e.Models {
				tested := "not tested"
				if !m.Tested.IsZero() {
					tested = "doesn't read pictures"
					if m.Pictures {
						tested = fmt.Sprintf("reads pictures (%.1f s)", m.Seconds)
					}
				}
				fmt.Fprintf(stdout, "  %s/%s  is %s  %s\n", e.Name, m.ID, firstNonEmpty(m.Is, "no OpenRouter model"), tested)
			}
		}
		fmt.Fprintf(stdout, "The Pages part runs on %s.\n", firstNonEmpty(models.Pages.On, "OpenRouter, "+models.Pages.Model+serverProviderWords(models.Pages)))
		return nil
	}
	switch args[0] {
	case "add":
		change := adminOrgChange{Action: "endpoint"}
		for i := 1; i < len(args); i++ {
			switch {
			case args[i] == "--url" && i+1 < len(args):
				i++
				change.URL = args[i]
			case args[i] == "--key" && i+1 < len(args):
				i++
				change.Shared = args[i]
			case args[i] == "--at-once" && i+1 < len(args):
				i++
				n, err := strconv.Atoi(args[i])
				if err != nil {
					return usage
				}
				change.AtOnce = n
			case change.Name == "" && !strings.HasPrefix(args[i], "-"):
				change.Name = args[i]
			default:
				return usage
			}
		}
		if change.Name == "" || change.URL == "" || change.Shared == "" {
			return usage
		}
		return say(adminSetEndpoint(change, by))
	case "test", "remove":
		if len(args) != 2 {
			return usage
		}
		action := "endpoint-test"
		if args[0] == "remove" {
			action = "endpoint-remove"
		}
		return say(adminSetEndpoint(adminOrgChange{Action: action, Name: args[1]}, by))
	case "is":
		if len(args) != 3 {
			return usage
		}
		name, id, ok := strings.Cut(args[1], "/")
		if !ok {
			return usage
		}
		return say(adminSetEndpoint(adminOrgChange{Action: "endpoint-model", Name: name, ID: id, Model: args[2]}, by))
	case "pages":
		if len(args) != 2 {
			return usage
		}
		on := args[1]
		if on == "openrouter" {
			on = ""
		}
		pages := loadServerModels().Pages
		return say(adminSetHiModel(adminOrgChange{Action: "part", Name: serverModelPages, Model: pages.Model, Thinking: pages.Thinking, Provider: pages.Provider, On: on}, by))
	}
	return usage
}
