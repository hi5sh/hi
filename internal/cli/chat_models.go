package cli

// The chat's model selector (hi_chat.md, The model selector). Each model
// says where a message goes: to OpenRouter and the company behind the
// model, to one of the org's own model servers, or to another supplier
// the org has a key with. A model of the org's own that is down is never
// swapped for one outside: the page offers that, and the person says.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A model's ID in the chat starts with where it is.
const (
	chatViaOpenRouter = "or"  // or:anthropic/claude-sonnet-5.6
	chatViaOwn        = "own" // own:<endpoint>/<model>
	chatViaSupplier   = "sup" // sup:<supplier>/<model>
)

// chatOpenRouterURL is OpenRouter's API; tests replace it.
var chatOpenRouterURL = func() string { return appOpenRouterUpstream + "/api/v1" }

// chatModel is one model as the page lists it.
type chatModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Group is openrouter, own, or the supplier's name, and To who gets
	// the text.
	Group string `json:"group"`
	To    string `json:"to"`
	Note  string `json:"note,omitempty"`
	// About is what a normal question costs, in dollars; 0 when it costs
	// nothing.
	About    float64 `json:"about,omitempty"`
	Pictures bool    `json:"pictures,omitempty"`
	Tools    bool    `json:"tools,omitempty"`
	Context  int     `json:"context,omitempty"`
	// Down says why one of the org's own isn't there now.
	Down string `json:"down,omitempty"`
	// Is is the OpenRouter model one of the org's own is, by its ID here
	// (or:…), which the page offers when it is down.
	Is string `json:"is,omitempty"`

	via      string
	model    string // its name where it is
	in, out  float64
	endpoint serverEndpoint
	supplier chatSupplier
}

func (m chatModel) own() bool { return m.via == chatViaOwn }

// ---------------------------------------------------------------------------
// OpenRouter's list

// chatCatalogModel is a model in OpenRouter's list, with what the chat
// asks of it.
type chatCatalogModel struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Created      int64  `json:"created"`
	Context      int    `json:"context_length"`
	Architecture struct {
		Input  []string `json:"input_modalities"`
		Output []string `json:"output_modalities"`
	} `json:"architecture"`
	Pricing struct {
		Prompt     string `json:"prompt"`
		Completion string `json:"completion"`
	} `json:"pricing"`
	Parameters []string `json:"supported_parameters"`
}

func (m chatCatalogModel) price() (in, out float64) {
	in, _ = strconv.ParseFloat(m.Pricing.Prompt, 64)
	out, _ = strconv.ParseFloat(m.Pricing.Completion, 64)
	return max(in, 0), max(out, 0)
}

var chatCatalogCache struct {
	sync.Mutex
	url  string
	list []chatCatalogModel
	at   time.Time
	// failed is the last try, and err why it failed.
	failed time.Time
	err    error
}

// chatCatalog is OpenRouter's list, read once an hour; a read that fails
// keeps the last one.
func chatCatalog(ctx context.Context) ([]chatCatalogModel, error) {
	c := &chatCatalogCache
	c.Lock()
	defer c.Unlock()
	link := chatOpenRouterURL() + "/models"
	if c.url != link {
		c.url, c.list, c.at, c.failed, c.err = link, nil, time.Time{}, time.Time{}, nil
	}
	switch {
	case c.list != nil && (time.Since(c.at) < modelListsFor || time.Since(c.failed) < chatCatalogAgain):
		return c.list, nil
	case c.list != nil:
		// The old list does while the new one is on its way.
		c.failed = time.Now()
		go func() {
			if list, err := chatReadCatalog(context.WithoutCancel(ctx), link); err == nil {
				c.Lock()
				defer c.Unlock()
				if c.url == link {
					c.list, c.at = list, time.Now()
				}
			}
		}()
		return c.list, nil
	case time.Since(c.failed) < chatCatalogAgain:
		// While OpenRouter is away, nobody waits for it at each question to
		// one of the org's own models.
		return nil, c.err
	}
	list, err := chatReadCatalog(ctx, link)
	if err != nil {
		if ctx.Err() == nil {
			c.failed, c.err = time.Now(), err
		}
		return nil, err
	}
	c.list, c.at = list, time.Now()
	return list, nil
}

// chatCatalogAgain is how long after a try that failed the next one is.
const chatCatalogAgain = time.Minute

func chatReadCatalog(ctx context.Context, link string) ([]chatCatalogModel, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	response, err := chatHTTP.Do(request)
	var list struct {
		Data []chatCatalogModel `json:"data"`
	}
	if err == nil {
		defer response.Body.Close()
		err = json.NewDecoder(io.LimitReader(response.Body, 32<<20)).Decode(&list)
		if err == nil && (response.StatusCode != http.StatusOK || len(list.Data) == 0) {
			err = errors.New("OpenRouter answered " + response.Status)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("OpenRouter's list of models: %w", err)
	}
	return list.Data, nil
}

// chatFamilies are the models hi picks when no admin did: the newest of
// each family, the first of them the default. An admin's own list goes
// before them.
var chatFamilies = []*regexp.Regexp{
	regexp.MustCompile(`^anthropic/claude-sonnet-[0-9.]+$`),
	regexp.MustCompile(`^anthropic/claude-opus-[0-9.]+$`),
	regexp.MustCompile(`^anthropic/claude-haiku-[0-9.]+$`),
	regexp.MustCompile(`^openai/gpt-[0-9.]+(-sol)?$`),
	regexp.MustCompile(`^openai/gpt-[0-9.]+-(luna|mini)$`),
	regexp.MustCompile(`^google/gemini-([0-9][a-z0-9.-]*|helium)$`),
	regexp.MustCompile(`^mistralai/mistral-(large|medium|[0-9]+-flash)[0-9.-]*$`),
	regexp.MustCompile(`^z-ai/glm-[0-9.]+$`),
}

// chatPicks are the OpenRouter models that people see: the admin's, or
// hi's.
func chatPicks(config chatConfig, catalog []chatCatalogModel) []chatCatalogModel {
	var picks []chatCatalogModel
	if len(config.Models) > 0 {
		for _, id := range config.Models {
			if i := slices.IndexFunc(catalog, func(m chatCatalogModel) bool { return m.ID == id }); i >= 0 {
				picks = append(picks, catalog[i])
			}
		}
		return picks
	}
	for _, family := range chatFamilies {
		best := -1
		for i, m := range catalog {
			if family.MatchString(m.ID) && slices.Contains(m.Parameters, "tools") && slices.Contains(m.Architecture.Output, "text") && (best < 0 || m.Created > catalog[best].Created) {
				best = i
			}
		}
		if best >= 0 {
			picks = append(picks, catalog[best])
		}
	}
	return picks
}

// A normal question, for the price beside a model: what is asked with
// what came before it, and an answer of a page.
const (
	chatNormalIn  = 2000
	chatNormalOut = 600
)

func chatFromCatalog(m chatCatalogModel) chatModel {
	to, name, named := strings.Cut(m.Name, ": ")
	if !named {
		vendor, _, _ := strings.Cut(m.ID, "/")
		to, name = vendor, firstNonEmpty(m.Name, m.ID)
	}
	in, out := m.price()
	return chatModel{ID: chatViaOpenRouter + ":" + m.ID, Name: name, Group: "openrouter", To: to,
		Note: openRouterPriceNote(m.Pricing.Prompt, m.Pricing.Completion, m.Context), About: in*chatNormalIn + out*chatNormalOut,
		Pictures: slices.Contains(m.Architecture.Input, "image"), Tools: slices.Contains(m.Parameters, "tools"), Context: m.Context,
		via: chatViaOpenRouter, model: m.ID, in: in, out: out}
}

// ---------------------------------------------------------------------------
// other suppliers

// chatSupplier is a service that speaks OpenAI's API, with the org's own
// key: Anthropic, OpenAI, Google, or any other.
type chatSupplier struct {
	Name string `json:"name"` // as people see it: Anthropic
	URL  string `json:"url"`  // its OpenAI base, as https://api.example.com/v1
	// Shared is the shared key in the vault its calls are made with.
	Shared string              `json:"shared"`
	Models []chatSupplierModel `json:"models,omitempty"`
	Hidden bool                `json:"hidden,omitempty"`
}

// chatSupplierModel is one of its models. A supplier doesn't say what a
// call cost, so the admin gives its prices, in dollars for a million
// tokens.
type chatSupplierModel struct {
	ID       string  `json:"id"`
	Name     string  `json:"name,omitempty"`
	In       float64 `json:"in"`
	Out      float64 `json:"out"`
	Pictures bool    `json:"pictures,omitempty"`
	NoTools  bool    `json:"no_tools,omitempty"`
	Context  int     `json:"context,omitempty"`
}

// chatKnownSuppliers are the bases of those people ask for.
var chatKnownSuppliers = []chatSupplier{
	{Name: "Anthropic", URL: "https://api.anthropic.com/v1"},
	{Name: "OpenAI", URL: "https://api.openai.com/v1"},
	{Name: "Google", URL: "https://generativelanguage.googleapis.com/v1beta/openai"},
	{Name: "Mistral", URL: "https://api.mistral.ai/v1"},
}

var chatSupplierName = regexp.MustCompile(`^[\pL\pN][\pL\pN ._-]{0,39}$`)

func (s chatSupplier) check() error {
	if !chatSupplierName.MatchString(s.Name) || strings.EqualFold(s.Name, "openrouter") || strings.EqualFold(s.Name, "own") {
		return fmt.Errorf("a supplier's name is what people see, as Anthropic, not %q", s.Name)
	}
	link, err := url.Parse(s.URL)
	if err != nil || link.Host == "" || link.User != nil || link.RawQuery != "" || link.Fragment != "" ||
		link.Scheme != "https" && !(link.Scheme == "http" && chatLoopback(link.Host)) {
		return fmt.Errorf("the URL is the supplier's OpenAI base over https, as https://api.example.com/v1, not %q", s.URL)
	}
	if loadVaultShared()[s.Shared] == nil {
		return fmt.Errorf("the vault has no shared key %q: add the supplier's key in Vault → Shared keys first", s.Shared)
	}
	for _, m := range s.Models {
		if strings.TrimSpace(m.ID) == "" || strings.ContainsAny(m.ID, " \n\t") {
			return fmt.Errorf("%q isn't a model's ID", m.ID)
		}
		if m.In < 0 || m.Out < 0 || m.In > 10000 || m.Out > 10000 {
			return fmt.Errorf("%s: its prices are dollars for a million tokens", m.ID)
		}
		if m.In == 0 && m.Out == 0 {
			return fmt.Errorf("%s has no prices: without them its calls count as free, and no limit stops them", m.ID)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// the list

// chatModels are the models the chat has now. The problem is why
// OpenRouter's aren't there.
func chatModels(ctx context.Context, config chatConfig) (list []chatModel, problem string) {
	var catalog []chatCatalogModel
	list = []chatModel{}
	if err := chatKeyWorks(ctx, config); err != nil {
		problem = err.Error()
		// The catalog is public: it still says what the org's own can do.
		catalog, _ = chatCatalog(ctx)
	} else if catalog, err = chatCatalog(ctx); err != nil {
		problem = err.Error()
	} else {
		for _, m := range chatPicks(config, catalog) {
			list = append(list, chatFromCatalog(m))
		}
	}
	models := loadServerModels()
	for _, e := range models.Endpoints {
		state := loadEndpointState(e.Name)
		for _, m := range e.Models {
			own := chatModel{ID: chatViaOwn + ":" + e.Name + "/" + m.ID, Name: m.ID, Group: "own", To: "the org's own server " + e.Name,
				Pictures: m.Pictures, via: chatViaOwn, model: m.ID, endpoint: e}
			if i := slices.IndexFunc(catalog, func(c chatCatalogModel) bool { return m.Is != "" && c.ID == m.Is }); i >= 0 {
				is := chatFromCatalog(catalog[i])
				own.Name, own.Tools = is.Name, is.Tools
				if problem == "" {
					own.Is = is.ID
				}
			}
			if state.DownUntil.After(time.Now()) {
				own.Down = firstNonEmpty(state.Error, "it doesn't answer")
			}
			list = append(list, own)
		}
	}
	for _, supplier := range config.Suppliers {
		if supplier.Hidden {
			continue
		}
		for _, m := range supplier.Models {
			in, out := m.In/1e6, m.Out/1e6
			list = append(list, chatModel{ID: chatViaSupplier + ":" + supplier.Name + "/" + m.ID, Name: firstNonEmpty(m.Name, m.ID), Group: supplier.Name, To: supplier.Name,
				Note: fmt.Sprintf("$%g in, $%g out per M tokens", m.In, m.Out), About: in*chatNormalIn + out*chatNormalOut,
				Pictures: m.Pictures, Tools: !m.NoTools, Context: m.Context,
				via: chatViaSupplier, model: m.ID, in: in, out: out, supplier: supplier})
		}
	}
	return list, problem
}

// chatFindModel is one of the listed models by its ID: a person asks for
// none beside them.
func chatFindModel(ctx context.Context, config chatConfig, id string) (chatModel, error) {
	list, problem := chatModels(ctx, config)
	for _, m := range list {
		if m.ID == id {
			return m, nil
		}
	}
	if strings.HasPrefix(id, chatViaOpenRouter+":") && problem != "" {
		return chatModel{}, errors.New(problem)
	}
	// What the page offers in place of one of the org's own that is down
	// may not be in the list.
	if slices.ContainsFunc(list, func(m chatModel) bool { return m.Is == id }) {
		if catalog, err := chatCatalog(ctx); err == nil {
			for _, m := range catalog {
				if chatViaOpenRouter+":"+m.ID == id {
					return chatFromCatalog(m), nil
				}
			}
		}
	}
	return chatModel{}, fmt.Errorf("the chat has no model %q now: pick another", id)
}

// chatDefaultModel is what a new person starts with: the admin's, else
// the first that is up. When the admin's is one of the org's own and is gone,
// it is another of those, or none: leaving the org is someone's choice.
func chatDefaultModel(config chatConfig, list []chatModel) string {
	for _, m := range list {
		if m.ID == config.Default {
			return m.ID
		}
	}
	for _, m := range list {
		if m.Down == "" && (m.own() || !strings.HasPrefix(config.Default, chatViaOwn+":")) {
			return m.ID
		}
	}
	return ""
}

// chatKeyChecks remembers whether OpenRouter takes a key, by its hash.
var chatKeyChecks = struct {
	sync.Mutex
	key string
	at  time.Time
	err error
}{}

const chatKeyCheckFor = 10 * time.Minute

// chatKeyWorks says why OpenRouter's models can't be used: there is no
// key, or OpenRouter refuses it. Else a new person's first question would
// be the one that finds out. Asking about a key costs nothing.
func chatKeyWorks(ctx context.Context, config chatConfig) error {
	key, err := chatOpenRouterKey(config)
	if err != nil {
		return err
	}
	c, link := &chatKeyChecks, chatOpenRouterURL()
	name := mailHash("openrouter", link, key)
	c.Lock()
	defer c.Unlock()
	switch {
	case c.key == name && (c.err == nil && time.Since(c.at) < chatKeyCheckFor || time.Since(c.at) < chatCatalogAgain):
	case c.key == name:
		// What is known does until OpenRouter has answered.
		c.at = time.Now()
		go func() {
			err := chatCheckKey(context.WithoutCancel(ctx), link, key)
			c.Lock()
			defer c.Unlock()
			if c.key == name {
				c.err = err
			}
		}()
	default:
		c.err = chatCheckKey(ctx, link, key)
		c.key, c.at = name, time.Now()
	}
	return c.err
}

func chatCheckKey(ctx context.Context, link, key string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, link+"/key", nil)
	if err != nil {
		return nil
	}
	request.Header.Set("Authorization", "Bearer "+key)
	response, err := chatHTTP.Do(request)
	if err != nil {
		return nil // OpenRouter is away, which says nothing of the key
	}
	response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized {
		return errors.New("OpenRouter refuses the key it is paid with: an admin gives Chat another (Server → Chat)")
	}
	return nil
}

// chatOpenRouterKey is the key for OpenRouter's calls: the chat's own
// shared key, or the server's (hi server ai) when it is OpenRouter's.
var chatOpenRouterKey = func(config chatConfig) (string, error) {
	if config.Key != "" {
		return vaultSharedValue(config.Key)
	}
	dir := adminOrgDir()
	if dir == "" {
		return "", errors.New("Chat has no OpenRouter key: an admin gives it one (Server → Chat)")
	}
	settings := readServerAISettings(dir)
	data, err := readSecretFile(serverKeysSecret(dir))
	keys := map[string]string{}
	if err == nil {
		err = json.Unmarshal(data, &keys)
	}
	if err != nil || keys[serverAIKeyName] == "" || qHost(settings.URL) != "openrouter.ai" {
		return "", errors.New("Chat has no OpenRouter key: an admin gives it one (Server → Chat)")
	}
	return keys[serverAIKeyName], nil
}

// ---------------------------------------------------------------------------
// calling one

// chatHTTP calls OpenRouter and the suppliers. An answer may take many
// minutes, so only its start has a limit.
var chatHTTP = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	TLSHandshakeTimeout:   15 * time.Second,
	ResponseHeaderTimeout: 5 * time.Minute,
	MaxIdleConnsPerHost:   32,
	IdleConnTimeout:       60 * time.Second,
	ForceAttemptHTTP2:     true,
}}

// chatDownError is one of the org's own models that isn't there.
type chatDownError struct {
	model chatModel
	why   string
}

func (e chatDownError) Error() string {
	return fmt.Sprintf("%s is down (%s). Nothing was sent anywhere else.", e.model.Name, e.why)
}

// chatCall is a call's answer as it comes, and what came with it.
type chatCall struct {
	body    io.ReadCloser
	waited  time.Duration
	release func()
}

func (c *chatCall) Close() {
	c.body.Close()
	c.release()
}

// chatSend sends a request to a model, streamed. fields is the request in
// OpenAI's shape, without its model.
func chatSend(ctx context.Context, config chatConfig, m chatModel, fields map[string]any, for_ string) (*chatCall, error) {
	body := maps.Clone(fields)
	body["model"], body["stream"] = m.model, true
	call := &chatCall{release: func() {}}
	var request *http.Request
	switch m.via {
	case chatViaOwn:
		response, waited, release, err := chatSendOwn(ctx, m, body, for_)
		if err != nil {
			return nil, err
		}
		call.body, call.waited, call.release = response.Body, waited, release
		if response.StatusCode != http.StatusOK {
			defer call.Close()
			return nil, chatRefused(m, response)
		}
		return call, nil
	case chatViaSupplier:
		key, err := vaultSharedValue(m.supplier.Shared)
		if err != nil {
			return nil, err
		}
		body["stream_options"] = map[string]any{"include_usage": true}
		data, _ := json.Marshal(body)
		if request, err = http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(m.supplier.URL, "/")+"/chat/completions", bytes.NewReader(data)); err != nil {
			return nil, err
		}
		request.Header.Set("Authorization", "Bearer "+key)
	default:
		key, err := chatOpenRouterKey(config)
		if err != nil {
			return nil, err
		}
		// Only to companies that say they don't keep or train on it.
		body["provider"] = map[string]any{"data_collection": "deny"}
		body["usage"] = map[string]any{"include": true}
		data, _ := json.Marshal(body)
		if request, err = http.NewRequestWithContext(ctx, http.MethodPost, chatOpenRouterURL()+"/chat/completions", bytes.NewReader(data)); err != nil {
			return nil, err
		}
		request.Header.Set("Authorization", "Bearer "+key)
		request.Header.Set("HTTP-Referer", "https://hi5.sh")
		request.Header.Set("X-Title", "hi chat")
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := chatHTTP.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%s can't be reached: %s", chatSupplierWords(m), endpointErrorWords(err))
	}
	call.body = response.Body
	if response.StatusCode != http.StatusOK {
		defer call.Close()
		return nil, chatRefused(m, response)
	}
	return call, nil
}

func chatSupplierWords(m chatModel) string {
	if m.via == chatViaOpenRouter {
		return "OpenRouter"
	}
	return m.To
}

// chatSendOwn sends a call to one of the org's own servers, when it has a
// slot for it. A server that is down is said to be, and nothing more is
// done: no call of the chat goes outside by itself.
func chatSendOwn(ctx context.Context, m chatModel, body map[string]any, for_ string) (*http.Response, time.Duration, func(), error) {
	e := m.endpoint
	if state := loadEndpointState(e.Name); state.DownUntil.After(time.Now()) {
		return nil, 0, nil, chatDownError{m, firstNonEmpty(state.Error, "it doesn't answer")}
	}
	key, err := e.key()
	if err != nil {
		return nil, 0, nil, fmt.Errorf("the server %s has no key: %w", e.Name, err)
	}
	fields := map[string]json.RawMessage{}
	if stream, _ := body["stream"].(bool); stream {
		body["stream_options"] = map[string]any{"include_usage": true}
	}
	for name, value := range body {
		fields[name], _ = json.Marshal(value)
	}
	start := time.Now()
	// The places kept for people are for those who wait at the page.
	who := endpointForChat
	if for_ != chatForAnswer {
		who = endpointForApp
	}
	release, err := endpointAcquireFor(ctx, e, who)
	if err != nil {
		return nil, 0, nil, err
	}
	waited := time.Since(start)
	response, why := endpointSend(ctx, e, key, endpointRequest(fields, m.model))
	if response == nil {
		release()
		if ctx.Err() != nil {
			return nil, 0, nil, ctx.Err()
		}
		if words, _, said := strings.Cut(why, ": "); said && strings.HasPrefix(why, "it answered") {
			// Some servers say the question again in their error, and
			// this is written down and shown to others.
			why = words
		}
		if for_ != chatForKey { // a program's odd request says nothing of the server
			endpointMarkDown(e, why, time.Now())
		}
		return nil, 0, nil, chatDownError{m, why}
	}
	if response.StatusCode == http.StatusOK {
		endpointMarkUp(e, time.Now())
	} else if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		updateEndpointState(e.Name, func(s *endpointState) { s.KeyRefused = time.Now() })
	}
	return response, waited, release, nil
}

// chatRefusedError is a model's own no.
type chatRefusedError struct {
	status int
	text   string
}

func (e chatRefusedError) Error() string { return e.text }

func chatRefused(m chatModel, response *http.Response) error {
	data, _ := io.ReadAll(io.LimitReader(response.Body, 16<<10))
	said := clipRunes(firstNonEmpty(qErrorMessage(data), response.Status), 300)
	who := chatSupplierWords(m)
	switch response.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		if m.via == chatViaOpenRouter && strings.Contains(strings.ToLower(said), "limit") {
			return chatRefusedError{response.StatusCode, "The key that Chat pays OpenRouter with has reached its own limit there. An admin raises it at OpenRouter."}
		}
		return chatRefusedError{response.StatusCode, who + " refused the org's key: " + said}
	case http.StatusPaymentRequired:
		return chatRefusedError{response.StatusCode, "The org's account at " + who + " has no money left. An admin adds some there."}
	case http.StatusTooManyRequests:
		return chatRefusedError{response.StatusCode, who + " has too many requests now: try again in a minute."}
	}
	return chatRefusedError{response.StatusCode, who + " said: " + said}
}
