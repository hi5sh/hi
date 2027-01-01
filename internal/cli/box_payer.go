package cli

// Who pays for what an agent in a box asks its models
// (docs/specs/approved/hi_app_subscriptions.md): a Claude or ChatGPT plan,
// with OpenRouter when the plan refuses, or OpenRouter for every call. An
// app's roles have a payer, and so has each build in Chat (hi agent
// --payer). The box's proxy holds what it takes; the box never does.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// appProviderClaude is a Claude plan, for Claude Code.
const appProviderClaude = "claude"

const (
	// boxPaidEnv is a file with the kinds of calls OpenRouter pays for,
	// claude and chatgpt, which would else go to a plan. It is read at each
	// call: an app's dev box goes on when an admin changes the payer.
	boxPaidEnv = "HI_BOX_PAID"
	// boxGateEnv is the socket OpenRouter's calls go through instead of to
	// OpenRouter: hi's own service, which counts and limits them.
	boxGateEnv = "HI_BOX_GATE"
	// boxGateDir is the gate's folder in the proxy: gate.sock, and the key
	// for it in openrouter.env.
	boxGateDir = "/gate"
	// boxMakePath is where the box's own programs reach OpenRouter's API,
	// through the gate: a coder makes speech or pictures for an app.
	boxMakePath = "/openrouter/api/v1"
	// The secrets of a proxy without a plan: OpenRouter pays.
	boxPaidClaude = "paid:claude"
	boxPaidCodex  = "paid:codex"
	// boxGateOnly is a proxy that passes on everything to its gate: a role's.
	boxGateOnly = "gate"
	// boxChatGPTOnly is a proxy that passes on calls to ChatGPT alone.
	boxChatGPTOnly = "chatgpt"
)

// boxPayer is who pays for one agent.
type boxPayer struct {
	// Provider is openrouter, claude or chatgpt.
	Provider string `json:"provider"`
	// Role is whose calls they are, in the events.
	Role string `json:"role,omitempty"`
	// Keys is a folder with keys of its own: claude-token, the ChatGPT
	// token, openrouter.env. What isn't there is this machine's.
	Keys string `json:"keys,omitempty"`
	// Events is the folder its proxy writes to: what a plan has left, what
	// calls cost, and when OpenRouter took over.
	Events string `json:"events,omitempty"`
	// Fallback is the model on OpenRouter when a plan refuses; "" is the
	// same model there.
	Fallback string `json:"fallback,omitempty"`
	// NoFallback leaves a plan's refusal to the agent.
	NoFallback bool `json:"no_fallback,omitempty"`
	// Gate is a folder with gate.sock and its key: OpenRouter's calls go
	// through it.
	Gate string `json:"gate,omitempty"`
	// Whose says whose sign-in is missing, and how to give it.
	Whose string `json:"whose,omitempty"`
}

// readBoxPayer is hi agent --payer <file>.
func readBoxPayer(path string) (*boxPayer, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	payer := &boxPayer{}
	if err := json.Unmarshal(data, payer); err != nil {
		return nil, fmt.Errorf("--payer: %s isn't a payer: %v", path, err)
	}
	return payer, payer.check()
}

func (p boxPayer) check() error {
	if !slices.Contains([]string{appProviderOpenRouter, appProviderClaude, appProviderChatGPT}, p.Provider) {
		return fmt.Errorf("a payer is openrouter, claude or chatgpt, not %q", p.Provider)
	}
	for _, dir := range []string{p.Keys, p.Events, p.Gate} {
		if dir != "" && (!filepath.IsAbs(dir) || strings.Contains(dir, ":")) {
			return fmt.Errorf("a payer's folder is a whole path without a colon, not %q", dir)
		}
	}
	return nil
}

// signsIn says the payer brings what an agent needs, so that this
// machine's own sign-in isn't asked for.
func (p boxPayer) signsIn(kind string) bool {
	switch {
	case p.Provider == appProviderOpenRouter:
		return true
	case p.Keys == "":
		return false
	case kind == "claude":
		return fileExists(filepath.Join(p.Keys, appClaudeKeyFile))
	}
	return kind == "codex" && fileExists(filepath.Join(p.Keys, appChatGPTKeyFile))
}

// proxyArgs are what the agent's proxy is started with: its mounts and
// variables, and the secret that says what it does with the calls. machine
// is this machine's Claude sign-in as the proxy sees it, or "".
func (p boxPayer) proxyArgs(meta boxMeta, args []string, machine string) ([]string, string, error) {
	for _, dir := range []string{p.Keys, p.Events} {
		if dir == "" {
			continue
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return args, "", err
		}
	}
	if p.Keys != "" {
		args = append(args, "-v", p.Keys+":/secrets/team:ro")
	}
	if p.Events != "" {
		args = append(args, "-v", p.Events+":/events", "-e", boxEventsEnv+"=/events/"+meta.Name+".log")
	}
	// Where OpenRouter's key is: the gate's, else the payer's own, else
	// this machine's.
	var keys []string
	if p.Gate != "" {
		args = append(args, "-v", p.Gate+":"+boxGateDir, "-e", boxGateEnv+"="+boxGateDir+"/gate.sock")
		keys = []string{boxGateDir + "/openrouter.env"}
	} else {
		if p.Keys != "" {
			keys = append(keys, "/secrets/team/openrouter.env")
		}
		if fileExists(hermesEnvPath()) {
			args = append(args, "-v", hermesEnvPath()+":/secrets/hermes.env:ro")
			keys = append(keys, "/secrets/hermes.env")
		}
	}
	openRouter := strings.Join(keys, ",")
	if !p.NoFallback || p.Provider == appProviderOpenRouter {
		args = append(args, "-e", boxFallbackEnv+"="+openRouter)
	}
	args = append(args, "-e", boxRoleEnv+"="+firstNonEmpty(p.Role, "member"))
	if p.Provider == appProviderOpenRouter {
		if meta.Agent == "codex" {
			return args, boxPaidCodex, nil
		}
		return args, boxPaidClaude, nil
	}
	if p.Fallback != "" {
		args = append(args, "-e", boxFallbackModelEnv+"="+p.Fallback)
	}
	own := func(file string) bool { return p.Keys != "" && fileExists(filepath.Join(p.Keys, file)) }
	if meta.Agent == "codex" {
		if !own(appChatGPTKeyFile) {
			return args, "", fmt.Errorf("there is no ChatGPT sign-in for Codex%s", p.Whose)
		}
		args = append(args, "-e", boxChatGPTEnv+"=/secrets/team/"+appChatGPTKeyFile)
		if p.Gate != "" || p.NoFallback {
			return args, boxChatGPTOnly, nil
		}
		return args, "openrouter:" + openRouter, nil
	}
	if machine == "" && !own(appClaudeKeyFile) {
		return args, "", fmt.Errorf("Claude Code isn't signed in%s", p.Whose)
	}
	// Read again for each call: a token given later is used at once.
	if p.Keys == "" {
		return args, machine, nil
	}
	return args, strings.TrimSuffix("/secrets/team/"+appClaudeKeyFile+","+machine, ","), nil
}

// boxPlan is a plan's calls in a box's proxy: with OpenRouter when the plan
// refuses, and through OpenRouter alone while it pays for them. kind is
// claude or chatgpt.
func boxPlan(kind string, plan http.Handler, log *boxNetworkLog) http.Handler {
	fallback := newBoxFallback(kind, log)
	if fallback == nil {
		return plan
	}
	failover, file := newBoxFailover(plan, fallback), os.Getenv(boxPaidEnv)
	if file == "" {
		return failover
	}
	paid := boxPaid(newBoxFallback(kind, log))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if data, err := os.ReadFile(file); err == nil && slices.Contains(strings.Fields(string(data)), kind) {
			paid.ServeHTTP(w, r)
			return
		}
		failover.ServeHTTP(w, r)
	})
}

// boxMakes is a proxy's injector with the door for what the box's programs
// make (boxMakePath), when there is a gate. keys has the gate's key.
func boxMakes(inject http.Handler, gate, keys string) http.Handler {
	if gate == "" || inject == nil {
		return inject
	}
	target, _ := url.Parse("http://openrouter" + chatMakePath)
	makes := newInjector(target, func(r *http.Request) {
		key, _ := readDotEnvValue(keys, "OPENROUTER_API_KEY")
		r.Header.Set("Authorization", "Bearer "+key)
	})
	makes.Transport = unixTransport(gate)
	door := http.StripPrefix(boxMakePath, makes)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, boxMakePath+"/") {
			door.ServeHTTP(w, r)
			return
		}
		inject.ServeHTTP(w, r)
	})
}

// newBoxGate passes everything to the gate, with the gate's key.
func newBoxGate(gate, keys string) http.Handler {
	target, _ := url.Parse("http://gate")
	proxy := newInjector(target, func(r *http.Request) {
		key, _ := readDotEnvValue(keys, "OPENROUTER_API_KEY")
		r.Header.Set("Authorization", "Bearer "+key)
	})
	proxy.Transport, proxy.FlushInterval = unixTransport(gate), -1
	return proxy
}

// newBoxFallback is OpenRouter beside a plan, as the proxy's variables say;
// nil when there is none.
func newBoxFallback(kind string, log *boxNetworkLog) *boxFallback {
	keys := os.Getenv(boxFallbackEnv)
	if keys == "" {
		return nil
	}
	fallback := &boxFallback{kind: kind, keys: keys, model: os.Getenv(boxFallbackModelEnv), role: os.Getenv(boxRoleEnv),
		events: os.Getenv(boxEventsEnv), upstream: "https://openrouter.ai", log: log}
	if gate := os.Getenv(boxGateEnv); gate != "" {
		fallback.upstream, fallback.transport = "http://openrouter", unixTransport(gate)
	}
	return fallback
}

// boxPaid sends every call to OpenRouter, which pays for them: no plan is
// asked first. Each call's own model is asked there.
func boxPaid(f *boxFallback) http.Handler {
	if f == nil {
		return http.NotFoundHandler()
	}
	f.model, f.pays = "", true
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 256<<20))
		r.Body.Close()
		if err != nil {
			http.Error(w, "hi: the call couldn't be read", http.StatusBadGateway)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		f.serve(w, r, body, nil)
	})
}

// ---------------------------------------------------------------------------
// an app's roles

// appPayer is who pays for an app's role, when agent plays it.
func appPayer(team, role, agent string) (boxPayer, error) {
	config, err := loadApp(team)
	if err != nil {
		return boxPayer{}, err
	}
	member := config.Members[role]
	provider := appProvider(member)
	if member.Agent != agent {
		provider = appProvider(appMember{Agent: agent})
	}
	payer := boxPayer{Provider: provider, Role: role, Keys: appKeysDir(team), Events: appEventsDir(team), Fallback: member.Fallback,
		Whose: fmt.Sprintf(": neither for app %s nor on this machine; hi app signin %s %s", team, team, map[bool]string{true: "chatgpt", false: "claude"}[agent == "codex"])}
	if provider == appProviderChatGPT {
		// Written by the app's service before the box starts; read again
		// for each call.
		if err := prepareAppChatGPT(team, time.Now()); err != nil && !fileExists(filepath.Join(payer.Keys, appChatGPTKeyFile)) {
			return payer, fmt.Errorf("the app's ChatGPT sign-in: %w", err)
		}
	}
	return payer, nil
}

// appPaidFile is the kinds of calls OpenRouter pays for in the app's dev
// box, in its keys folder.
const appPaidFile = "openrouter-pays"

// appDevPaid are the kinds of calls an app's dev box makes on OpenRouter,
// because its coder, or the first role with that agent, is set to it.
func appDevPaid(config appConfig) []string {
	paid := []string{}
	for agent, kind := range map[string]string{"claude": appProviderClaude, "codex": appProviderChatGPT} {
		if member, ok := appDevMember(config, agent); ok && appProvider(member) == appProviderOpenRouter {
			paid = append(paid, kind)
		}
	}
	slices.Sort(paid)
	return paid
}

// writeAppPaid keeps the dev box's file as the settings say.
func writeAppPaid(config appConfig) error {
	path := filepath.Join(appKeysDir(config.Name), appPaidFile)
	text := strings.Join(appDevPaid(config), "\n") + "\n"
	if old, err := os.ReadFile(path); err == nil && string(old) == text || errors.Is(err, os.ErrNotExist) && text == "\n" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writeFileAtomic(path, []byte(text), 0o600)
}

// appRunModel is a role's model as its agent takes it: Claude Code and
// Codex know their own names for it, and not OpenRouter's. The proxy gives
// it OpenRouter's name again.
func appRunModel(member appMember) string {
	switch member.Agent {
	case "claude":
		return claudeRunModel(member.Model)
	case "codex":
		return openAIOnChatGPT(member.Model)
	}
	return member.Model
}

var claudeOnOpenRouter = regexp.MustCompile(`^anthropic/claude-([a-z]+)-(\d+)(?:\.(\d+))?$`)

// claudeRunModel is the other way of claudeOpenRouterModel:
// anthropic/claude-sonnet-5.6 is claude-sonnet-5-6.
func claudeRunModel(model string) string {
	parts := claudeOnOpenRouter.FindStringSubmatch(model)
	if parts == nil {
		return model
	}
	name := "claude-" + parts[1] + "-" + parts[2]
	if parts[3] != "" {
		name += "-" + parts[3]
	}
	return name
}

// ---------------------------------------------------------------------------
// changing it

// memberChange is what hi app member and the admin page's Agents change of
// one agent; "" leaves a field as it is.
type memberChange struct {
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
	Fallback string `json:"fallback,omitempty"`
	Effort   string `json:"effort,omitempty"`
}

// apply changes a member, and checks its models where they run. grant is
// the ChatGPT sign-in its plan's models are read with.
func (c memberChange) apply(member *appMember, grant func() (appChatGPTGrant, error)) error {
	plan := appProvider(appMember{Agent: member.Agent})
	if c.Provider != "" {
		provider := c.Provider
		if provider == plan {
			provider = "" // what it is when nothing is said
		}
		if provider != member.Provider {
			// Another provider's model names differ.
			member.Model, member.Fallback = "", ""
		}
		member.Provider = provider
	}
	if c.Model != "" {
		member.Model = c.Model
		if c.Fallback == "" {
			member.Fallback = ""
		}
	}
	if c.Fallback != "" {
		member.Fallback = c.Fallback
	}
	if c.Effort != "" {
		if member.Effort = c.Effort; c.Effort == appDefaultEffort {
			member.Effort = ""
		}
	}
	if appProvider(*member) == appProviderChatGPT && (c.Provider != "" || c.Model != "" || c.Fallback != "") {
		signIn, err := grant()
		if err != nil {
			return err
		}
		models, err := chatGPTModels(signIn)
		if err != nil {
			return err
		}
		if member.Model == "" && len(models) > 0 && member.Agent == "hermes" {
			member.Model = models[0]
		}
		if member.Model = openAIOnChatGPT(member.Model); member.Model != "" && len(models) > 0 && !chatGPTOffers(models, member.Model) {
			return fmt.Errorf("the account's ChatGPT plan doesn't offer %q; it offers %s", member.Model, strings.Join(models, ", "))
		}
		if fallback := firstNonEmpty(member.Fallback, appFallbackModel(*member)); fallback != "" {
			if has, err := appOpenRouterHasModel(fallback); err != nil {
				return err
			} else if !has {
				return fmt.Errorf("OpenRouter has no %s to fall back on; give one with --fallback <model on OpenRouter>", fallback)
			}
			if member.Agent == "hermes" {
				member.Fallback = fallback
			}
		}
	}
	if c.Model != "" || c.Provider != "" {
		return appCheckModelListed(*member)
	}
	return nil
}
