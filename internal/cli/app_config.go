package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// An app's settings (app.json), its keys, and where hi keeps them.

var (
	appNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,19}$`)
	appRolePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,15}$`)
	slackIDPattern = regexp.MustCompile(`^[A-Z0-9]{6,20}$`)
)

// appConfig is app.json. It holds no secrets.
type appConfig struct {
	// read is the app.json this was read from; see saveApp.
	read *jsonRead

	Name    string `json:"name"`
	Purpose string `json:"purpose"`
	Channel string `json:"channel"`
	// OpsChannel is where incidents, warnings, security, keys, and access
	// go (app_ops.go); empty, they go to Channel.
	OpsChannel string `json:"ops_channel,omitempty"`
	// OpsOwn says OpsChannel is the app's own, its App Ops channel, set
	// with hi app ops <name> <channel ID>. Without it, an app on the
	// server's Slack app follows the server's ops channel (app_ops.go).
	OpsOwn bool `json:"ops_own,omitempty"`
	// Slack is "server" when the app's bot is the server's Slack app, `@hi`
	// (hi_slack_one_app.md): the server routes its channels' events to the
	// lead, hi posts with the server's token, and nobody DMs the lead.
	// Empty, the app has a Slack app of its own.
	Slack string `json:"slack,omitempty"`
	// SlackIngest are the Slack channels the app records without taking
	// part (slack_ingest.go): an owner adds them, the server records them.
	SlackIngest []appSlackIngest `json:"slack_ingest,omitempty"`
	// SlackMemory is what the memory of those channels keeps, in the
	// owners' words; hi's default when empty (slack_ingest_memory.go).
	SlackMemory string `json:"slack_memory,omitempty"`
	// HeartbeatURL is where the app's heartbeat goes, and HeartbeatEvery
	// how often, such as 5m; empty is every minute (app_heartbeat.go). The
	// URL only lets someone send a beat, and stays here, out of the vault,
	// so the heartbeat goes while the vault is locked.
	HeartbeatURL   string   `json:"heartbeat_url,omitempty"`
	HeartbeatEvery string   `json:"heartbeat_every,omitempty"`
	Owners         []string `json:"owners"`
	// Developers work in the dev box and on the dev page like the owners,
	// except what reaches production; Contributors report bugs as tasks.
	// Owners set both; being in the channel gives nobody a level
	// (app_access.go).
	Developers []string `json:"developers,omitempty"`
	// Vibe and Pro are the dev page's views, each person's own choice.
	Contributors []string             `json:"contributors,omitempty"`
	Members      map[string]appMember `json:"members"`
	Remote       string               `json:"remote,omitempty"` // where repo/ was cloned from
	Branch       string               `json:"branch"`           // the branch the lead merges into
	Memory       string               `json:"memory,omitempty"` // "off": Hermes' built-in memory only, no Hindsight
	// MemoryModel is the OpenRouter model Hindsight keeps the lead's memory
	// with; this machine's Hermes default unless set (app_memory.go).
	MemoryModel string `json:"memory_model,omitempty"`
	// MemoryThinking is how much that model thinks (reasoning_effort):
	// none, minimal, low, medium, high, or "" for its own.
	MemoryThinking string      `json:"memory_thinking,omitempty"`
	Backups        *appBackups `json:"backups,omitempty"`
	// Helper turns the helper, help and feedback in the app, off for an
	// address (preview, production); on unless set (app_helper.go).
	Helper map[string]bool `json:"helper,omitempty"`
	// Users is the app's own sign-in, who may sign in to production and
	// Stage besides the people with a level; nil is off (app_users.go).
	Users *appUsers `json:"users,omitempty"`
	// Public says which addresses (production, preview, dev) are public
	// too, through hi net expose; the rest are on the team's NetBird
	// network only. A team made before hi 2.5 has none: all public, until
	// an owner says otherwise (hi_app_internal.md).
	Public *appPublic `json:"public,omitempty"`
	// Domain puts the team's app on the machine's domain (hi app domain
	// <team> on): names that stay, rather than ones NetBird makes up.
	Domain bool `json:"domain,omitempty"`
	// Addresses is what the team's addresses on the NetBird network are
	// named (app_addresses.go): "" for the machine's domain, on https,
	// when it has one (hi net domain); "netbird" for the NetBird name; or
	// a host name an IT team keeps in its DNS by hand; or "names", each
	// address at a name of its own (Names).
	Addresses string `json:"addresses,omitempty"`
	// BoxMemory is the memory limit of the team's dev box ("dev") and of
	// its app's boxes, Stage's and production's ("app"), when it isn't
	// hi's (hi app limit <team> memory).
	BoxMemory map[string]string `json:"box_memory,omitempty"`
	// Names are each address's own name, which an IT team keeps
	// (docs/specs/approved/hi_app_addresses.md).
	Names *appNames `json:"names,omitempty"`
	// Entrances are the machine's entrances the app is on besides its
	// NetBird peer, by name (app_entrance.go).
	Entrances map[string]appEntranceUse `json:"entrances,omitempty"`
	// SitesCheck is hi's check of the sites the dev box asks for: "" for
	// the rules (the default), or "off" (hi_app_dev_sites.md).
	SitesCheck string `json:"sites_check,omitempty"`
	// DevMemory is the dev box's memory, what its agents learned about the
	// app: "" for on, or "off" (hi_app_dev_memory.md).
	DevMemory string `json:"dev_memory,omitempty"`
	// OnSettingsChange is what a change of settings does besides
	// rewriting the box's settings files: "" nothing, "restart" new
	// boxes, or "signal SIGHUP" (app_settings_live.go).
	OnSettingsChange string `json:"on_settings_change,omitempty"`
	// EnvFrom are settings whose value is a shared key's, by slot ("" is
	// the preview and production) and name: "shared/<name>", never the
	// value (vault_shared.go).
	EnvFrom map[string]map[string]string `json:"env_from,omitempty"`
	// EnvSources are a team store's paths whose names are settings, by
	// slot, first source first; EnvOverride the names a slot sets here
	// over a source's (hi app env --override). vault_connect.go.
	EnvSources map[string][]appEnvSource `json:"env_sources,omitempty"`
	// OpenRouterFrom is "shared/<name>" when the app's agents use a shared
	// key as their OpenRouter key, by reference (hi app key <app>
	// openrouter --from shared/<name>).
	OpenRouterFrom string `json:"openrouter_from,omitempty"`
	// ClaudeFrom is "shared/<name>" when the app's Claude members use a
	// shared key as their Claude token, by reference (hi app signin <app>
	// claude --from shared/<name>).
	ClaudeFrom string `json:"claude_from,omitempty"`
	// FirecrawlFrom is "shared/<name>" when the app reads web pages
	// through hi with a shared Firecrawl key (hi app key <app> firecrawl
	// --from shared/<name>; app_firecrawl.go), and Web its country and
	// monthly credits.
	FirecrawlFrom string        `json:"firecrawl_from,omitempty"`
	Web           *appWebConfig `json:"web,omitempty"`
	// ModelBudget is what the app's model calls may cost through hi, a
	// month and a day (model_budget.go).
	ModelBudget *appModelBudget     `json:"model_budget,omitempty"`
	EnvOverride map[string][]string `json:"env_override,omitempty"`
	// DevViewProductionOff, when set, says who turned the dev box's view
	// of production off, and when (hi_app_dev_view.md).
	DevViewProductionOff string `json:"dev_view_production_off,omitempty"`
	// AllowIPs are the only addresses the team's preview and production
	// let in (hi app allow-ip <team>; hi net expose --allow-ip).
	AllowIPs []string `json:"allow_ips,omitempty"`
	// PreviewData is "empty" for a team whose preview starts empty at every
	// release; otherwise it starts on a fork of production's data
	// (app_data_fork.go). PreviewModelUSD is what the preview's model
	// calls may cost a day: 0 for appPreviewModelUSD, below 0 for no
	// limit (app_keys.go).
	PreviewData     string  `json:"preview_data,omitempty"`
	PreviewModelUSD float64 `json:"preview_model_usd,omitempty"`
	// Template is the team template the project and the roles started
	// from, one that extends team-app, such as one from the org server's
	// sources; empty is team-app itself.
	Template string `json:"template,omitempty"`
	// Adopted is where a project someone else wrote came from (hi app
	// adopt); ProjectAgentSettings lets members load its own agent
	// settings (hooks, MCP servers), off by default (app_adopt.go).
	Adopted *appAdopted `json:"adopted,omitempty"`
	// FromChat is the app in the chat that this one was (app_from_chat.go).
	FromChat             *appFromChat `json:"from_chat,omitempty"`
	ProjectAgentSettings bool         `json:"project_agent_settings,omitempty"`
	// LockModels keeps the dev page's chat on the model and effort the
	// sessions start with: its developers don't pick them (hi app models).
	LockModels bool `json:"lock_models,omitempty"`
	// DevModels are the Claude models its developers may use in the dev
	// box, when the app has a list of its own; nil follows the server's
	// (app_devmodels.go).
	DevModels []string `json:"dev_models,omitzero"`
	// DevPicks are the families and efforts the dev page chat's picker
	// shows for each agent, where the app has its own; DevModels is
	// Claude's families as hi 2.6.336 kept them (app_devmodels.go).
	DevPicks map[string]appDevPicks `json:"dev_picks,omitempty"`
	// MadeAs is the name the team was made with, when hi app rename has
	// given it another since: its memory bank and its snapshots keep it.
	MadeAs  string    `json:"made_as,omitempty"`
	Created time.Time `json:"created"`
}

// appMember is one role: an agent, its model, and what its box may use.
type appMember struct {
	Agent   string   `json:"agent"`
	Model   string   `json:"model,omitempty"`
	Bundle  string   `json:"bundle,omitempty"`
	Network string   `json:"network,omitempty"` // a member box's network preset; dev by default
	Allow   []string `json:"allow,omitempty"`
	// Provider is who pays for the member's model calls: openrouter
	// (empty) or chatgpt, the team's ChatGPT plan; Fallback is the same
	// model on OpenRouter, which takes over when the plan refuses
	// (app_subscriptions.go).
	Provider string `json:"provider,omitempty"`
	Fallback string `json:"fallback,omitempty"`
	// Effort is how hard the member thinks; medium unless set.
	Effort string `json:"effort,omitempty"`
	// Name is what the lead goes by in Slack, such as a person's name;
	// the team's name unless set (appLeadName).
	Name string `json:"name,omitempty"`
}

// appSecrets is secrets.json, readable only by its owner.
type appSecrets struct {
	// loaded is the file as loadAppSecrets read it, so saveAppSecrets
	// writes only what the caller changed; not kept.
	loaded *appSecrets

	SlackBotToken string `json:"slack_bot_token"`
	SlackAppToken string `json:"slack_app_token"`
	// OpenRouterAPIKey is the team's own; without it the team uses this
	// machine's, from Hermes' .env (app_keys.go).
	OpenRouterAPIKey string `json:"openrouter_api_key,omitempty"`
	// Env is the settings the team's app boxes get (hi app env).
	Env map[string]string `json:"env,omitempty"`
	// EnvProduction and EnvPreview are settings one slot gets alone:
	// production's only (hi app env --production), or a value of the
	// preview's own (--preview). A name is in Env or in these, never both.
	EnvProduction map[string]string `json:"env_production,omitempty"`
	EnvPreview    map[string]string `json:"env_preview,omitempty"`
	// Files are settings the app's boxes get as files (hi app env
	// --file), base64, by the name of the variable that holds the file's
	// path; FilesProduction and FilesPreview are one slot's alone, as with
	// Env. A name is a value or a file, never both.
	Files           map[string]string `json:"files,omitempty"`
	FilesProduction map[string]string `json:"files_production,omitempty"`
	FilesPreview    map[string]string `json:"files_preview,omitempty"`
	// EnvDev and FilesDev are the dev box's own (hi app env --dev), such
	// as a test database's: it gets no others, so production's keys stay
	// out of reach of its agents.
	EnvDev   map[string]string `json:"env_dev,omitempty"`
	FilesDev map[string]string `json:"files_dev,omitempty"`
	// LegacyHeartbeatURL is where hi before v2.6.154 kept the heartbeat's
	// URL; moveAppHeartbeat moves it to app.json.
	LegacyHeartbeatURL string `json:"heartbeat_url,omitempty"`
	// The bucket snapshots are copied to (hi app backups).
	BackupKeyID  string `json:"backup_access_key_id,omitempty"`
	BackupSecret string `json:"backup_secret_access_key,omitempty"`
	// LeadAPIKey opens Hermes' API server in the lead's box to the team's
	// service, for the helper; made on the first start.
	LeadAPIKey string `json:"lead_api_key,omitempty"`
	// ChatGPT is the team's own ChatGPT sign-in; without it, roles on
	// ChatGPT use this machine's, Codex's (app_subscriptions.go).
	ChatGPT *appChatGPTGrant `json:"chatgpt,omitempty"`
	// ClaudeToken is the team's own, from claude setup-token; without it,
	// Claude members use this machine's sign-in.
	ClaudeToken    string    `json:"claude_token,omitempty"`
	ClaudeSignedIn time.Time `json:"claude_signed_in,omitempty"`
	// Agy is the app's Antigravity sign-in, for agy in its dev box, which
	// holds it (app_devagy.go); without one, the dev box has no agy.
	Agy *appAgySignIn `json:"agy,omitempty"`
}

func appsDir() string {
	if dir := os.Getenv("HI_APPS_DIR"); dir != "" {
		return dir
	}
	base, _ := xdgData()
	return filepath.Join(base, "hi", "apps")
}

// A team's folder is wherever it was made, ./team-<name> by default.
// appsDir holds a link to each, by name, so hi app <command> <name>
// finds it from anywhere.
func appDir(name string) string {
	link := filepath.Join(appsDir(), name)
	if target, err := filepath.EvalSymlinks(link); err == nil {
		return target
	}
	return link
}

// appRegister links a team's name to its folder.
func appRegister(name, folder string) error {
	if err := os.MkdirAll(appsDir(), 0o700); err != nil {
		return err
	}
	link := filepath.Join(appsDir(), name)
	if info, err := os.Lstat(link); err == nil {
		if info.Mode()&os.ModeSymlink == 0 {
			return fmt.Errorf("%s is in the way: it should be a link to app %s's folder", link, name)
		}
		os.Remove(link)
	}
	return os.Symlink(folder, link)
}

func appUnitName(name string) string { return "hi-app-" + name + ".service" }

// appConfigFile is an app's settings in its folder. Apps made before
// v2.6.67 kept them in team.json: a snapshot from then still holds one,
// and a restore leaves it out.
const (
	appConfigFile       = "app.json"
	legacyAppConfigFile = "team.json"
)

// defaultAppMembers is the roster the wizard offers: the reviewer is a
// different agent from the coder, so the code is checked by someone other
// than its author. Both get the web bundle, a browser: a team builds a web
// app, and the lead's specs ask for its pages to be looked at (on team
// orbit, 2026-10-23, a coder without one built Chromium by hand); and
// the data bundle, DuckDB and charts, for the files the app works with.
func defaultAppMembers() map[string]appMember {
	return map[string]appMember{
		"lead":     {Agent: "hermes", Model: appDefaultLeadModel},
		"coder":    {Agent: "claude", Model: "opus", Bundle: "web,data"},
		"reviewer": {Agent: "codex", Bundle: "web,data"},
	}
}

func validateApp(config appConfig) error {
	if !appNamePattern.MatchString(config.Name) {
		return fmt.Errorf("an app's name starts with a letter and has lowercase letters, digits, and dashes, up to 20: %q", config.Name)
	}
	if !slackIDPattern.MatchString(config.Channel) {
		return fmt.Errorf("the channel is a Slack channel ID, such as C07ABC123, not %q", config.Channel)
	}
	if config.OpsChannel != "" && !slackIDPattern.MatchString(config.OpsChannel) {
		return fmt.Errorf("the ops channel is a Slack channel ID, such as C07ABC123, not %q", config.OpsChannel)
	}
	if config.Slack != "" && config.Slack != appSlackServer {
		return fmt.Errorf("slack is %q or nothing, not %q", appSlackServer, config.Slack)
	}
	if appUsesServerSlack(config) && (config.OpsChannel == "" || config.OpsChannel == config.Channel) {
		return errors.New("an app on the server's Slack app has two channels: give an ops channel too")
	}
	if len(config.Owners) == 0 {
		return errors.New("an app needs at least one owner")
	}
	for _, id := range slices.Concat(config.Owners, config.Developers, config.Contributors) {
		if !slackIDPattern.MatchString(id) && !appIsEmail(id) {
			return fmt.Errorf("people are Slack member IDs, such as U07ABC123, or email addresses, not %q", id)
		}
	}
	if config.Members["lead"].Agent != "hermes" {
		return errors.New("the lead is Hermes")
	}
	if err := appCheckLeadName(config.Members["lead"].Name); err != nil {
		return err
	}
	for role, member := range config.Members {
		if member.Name != "" && role != "lead" {
			return fmt.Errorf("%s: only the lead has a name of its own", role)
		}
	}
	for role, member := range config.Members {
		if !appRolePattern.MatchString(role) {
			return fmt.Errorf("a role is a short lowercase name, such as coder, not %q", role)
		}
		if !agentKinds[member.Agent] {
			return fmt.Errorf("%s: the agent is claude, codex, or hermes, not %q", role, member.Agent)
		}
		if _, ok := boxPresets[member.Network]; member.Network != "" && !ok {
			return fmt.Errorf("%s: the network is locked, dev, or open, not %q", role, member.Network)
		}
		if err := member.checkPayer(); err != nil {
			return fmt.Errorf("%s: %w", role, err)
		}
	}
	if !slices.Contains(serverThinkings, config.MemoryThinking) {
		return fmt.Errorf("the memory's thinking is none, minimal, low, medium, high, or empty, not %q", config.MemoryThinking)
	}
	if config.MemoryModel != "" && (!agentModelName.MatchString(config.MemoryModel) || !strings.Contains(config.MemoryModel, "/")) {
		return fmt.Errorf("the memory model is an OpenRouter model, such as google/gemini-3.8-flash, not %q", config.MemoryModel)
	}
	coder, hasCoder := config.Members["coder"]
	reviewer, hasReviewer := config.Members["reviewer"]
	if hasCoder && hasReviewer && coder.Agent == reviewer.Agent && coder.Model == reviewer.Model {
		return errors.New("the reviewer must be a different agent or model from the coder")
	}
	return nil
}

// checkPayer checks who pays for a member, and its models and effort.
func (m appMember) checkPayer() error {
	switch m.Provider {
	case "", appProviderOpenRouter, appProviderClaude:
		if m.Provider == appProviderClaude && m.Agent != "claude" {
			return fmt.Errorf("a Claude plan is for Claude Code, not %s", agentDisplayName(m.Agent))
		}
		if m.Fallback != "" && appProvider(m) == appProviderOpenRouter {
			return errors.New("a fallback is for a member on a subscription; on OpenRouter it has none")
		}
	case appProviderChatGPT:
		if m.Agent != "hermes" && m.Agent != "codex" {
			return fmt.Errorf("a ChatGPT plan is for Hermes or Codex, not %s", agentDisplayName(m.Agent))
		}
		if m.Model == "" && m.Agent == "hermes" {
			return errors.New("name the ChatGPT model, such as gpt-6.1-sol")
		}
	default:
		return fmt.Errorf("the provider is openrouter, chatgpt, or claude, not %q", m.Provider)
	}
	if m.Model != "" && !agentModelName.MatchString(m.Model) {
		return fmt.Errorf("%q isn't a model name", m.Model)
	}
	if m.Effort != "" && !slices.Contains(agentEfforts, m.Effort) {
		return fmt.Errorf("the effort is %s, not %q", strings.Join(agentEfforts, ", "), m.Effort)
	}
	if m.Fallback != "" && !agentModelName.MatchString(m.Fallback) {
		return fmt.Errorf("%q isn't a model name", m.Fallback)
	}
	return nil
}

func loadApp(name string) (appConfig, error) {
	var config appConfig
	if !appNamePattern.MatchString(name) {
		return config, fmt.Errorf("no app named %q", name)
	}
	data, err := os.ReadFile(filepath.Join(appDir(name), appConfigFile))
	if errors.Is(err, os.ErrNotExist) {
		if target, linkErr := os.Readlink(filepath.Join(appsDir(), name)); linkErr == nil {
			return config, fmt.Errorf("app %s's folder %s is gone; if you moved it, run hi app up <its new folder>", name, target)
		}
		return config, fmt.Errorf("no app named %s; hi app ls lists them", name)
	}
	if err != nil {
		return config, err
	}
	config, err = parseApp(data)
	if err != nil {
		return config, err
	}
	config.read = &jsonRead{data: data}
	return config, nil
}

// parseApp reads an app.json's text.
func parseApp(data []byte) (appConfig, error) {
	var config appConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return config, fmt.Errorf("app.json: %w", err)
	}
	return config, nil
}

// appConfigMu is for the writers of app.json in this process; a lock on
// a file beside it is for the others (the CLI, each app's own service,
// the admin page).
var appConfigMu sync.Mutex

// saveApp writes app.json whole, or not at all: a reader never sees half
// of it, and one that can't be written as JSON (a dollar amount of inf)
// is refused, not written empty.
//
// Many places read app.json, change a setting, and save it; two of them
// at one time (a click on the dev page and a command, say) each wrote
// the whole file, and the second took the first one's change away. So a
// save keeps what another writer changed since this config was read:
// only the settings this writer changed go onto the file as it is now.
// A setting is one of app.json's names, or one name in a map under it (a
// box's memory, a slot's helper); when both changed the same one, the
// later save has it.
func saveApp(config appConfig) error {
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("the app's settings: %w", err)
	}
	data = append(data, '\n')
	path := filepath.Join(appDir(config.Name), appConfigFile)
	if config.read == nil {
		return writeFileAtomic(path, data, 0o600) // a new app's
	}
	appConfigMu.Lock()
	defer appConfigMu.Unlock()
	if unlock, err := lockFile(path + ".lock"); err == nil {
		defer unlock()
	}
	if current, err := os.ReadFile(path); err == nil && !bytes.Equal(current, config.read.data) {
		if merged, err := mergeApp(config.read.data, current, data); err == nil {
			data = merged
		}
	}
	if err := writeFileAtomic(path, data, 0o600); err != nil {
		return err
	}
	config.read.data = data
	return nil
}

// mergeApp puts the settings that differ between was and now, a
// writer's own changes, onto current, the file as another writer left it.
func mergeApp(was, current, now []byte) ([]byte, error) {
	plain := func(data []byte) ([]byte, error) {
		// Through the config, so the three are written alike.
		config, err := parseApp(data)
		if err != nil {
			return nil, err
		}
		return json.Marshal(config)
	}
	before, err := plain(was)
	if err != nil {
		return nil, err
	}
	onDisk, err := plain(current)
	if err != nil {
		return nil, err
	}
	after, err := plain(now)
	if err != nil {
		return nil, err
	}
	merged, err := parseApp(jsonMergeChanges(before, onDisk, after, 2))
	if err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func loadAppSecrets(name string) (appSecrets, error) {
	secrets, err := loadAppSecretsFile(name)
	if err != nil {
		return secrets, err
	}
	if config, err := loadApp(name); err == nil && appUsesServerSlack(config) {
		// The server's bot speaks for the app; its own tokens, if any are
		// left, are never used. Both copies get it, so a save doesn't
		// write it into the app's secrets. Without the server's token the
		// app has no Slack, and the rest of its secrets still load.
		token, _ := appServerSlackToken()
		secrets.SlackBotToken, secrets.SlackAppToken = token, ""
		secrets.loaded.SlackBotToken, secrets.loaded.SlackAppToken = token, ""
	}
	return secrets, nil
}

// loadAppSecretsFile is secrets.json as it is, for changing it.
func loadAppSecretsFile(name string) (appSecrets, error) {
	var secrets appSecrets
	data, err := readSecretFile(appSecretsSecret(name))
	if err != nil {
		return secrets, err
	}
	if err := json.Unmarshal(data, &secrets); err != nil {
		return secrets, err
	}
	var loaded appSecrets
	json.Unmarshal(data, &loaded)
	secrets.loaded = &loaded
	return secrets, nil
}

// appUsesServerSlack says the app's bot is the server's Slack app.
func appUsesServerSlack(config appConfig) bool { return config.Slack == appSlackServer }

// appNeedsServerSlack refuses to start an app that has a Slack app of
// its own: since v2.6.417 an app's bot is the server's Slack app
// (hi_slack_one_app.md), and hi app slack shared moves it there.
func appNeedsServerSlack(config appConfig) error {
	if appUsesServerSlack(config) {
		return nil
	}
	return fmt.Errorf("app %s has a Slack app of its own, which hi no longer runs: move it to the server's Slack app, @%s, with hi app slack shared %s", config.Name, appServerBotHandle, config.Name)
}

const appSlackServer = "server"

// appServerSlackToken is the bot token of this machine's server's Slack
// app; tests replace it.
var appServerSlackToken = func() (string, error) {
	dir := adminOrgDir()
	if dir == "" {
		return "", errors.New("the app uses the server's Slack app, and this machine has no server")
	}
	config, err := loadSlackConfig(dir)
	if err != nil {
		return "", fmt.Errorf("the server's Slack app: %w", err)
	}
	if config == nil || config.BotToken == "" {
		return "", errors.New("the app uses the server's Slack app, which isn't set up: Server → Slack on the admin page")
	}
	return config.BotToken, nil
}

// saveAppSecrets writes secrets.json whole, under the lock the service's
// sign-in refreshes take (updateAppSecrets). For secrets that came from
// loadAppSecrets, only what the caller changed is written, over the file
// as it is now: a command that waited at a prompt doesn't put back a
// ChatGPT grant the service refreshed meanwhile.
func saveAppSecrets(name string, secrets appSecrets) error {
	if secrets.loaded == nil {
		return updateAppSecretsFile(name, func(current *appSecrets) error {
			*current = secrets
			return nil
		}, true)
	}
	return updateAppSecretsFile(name, func(current *appSecrets) error {
		now, before, after := reflect.ValueOf(current).Elem(), reflect.ValueOf(secrets.loaded).Elem(), reflect.ValueOf(&secrets).Elem()
		for i := range after.NumField() {
			if !after.Type().Field(i).IsExported() {
				continue
			}
			if !reflect.DeepEqual(before.Field(i).Interface(), after.Field(i).Interface()) {
				now.Field(i).Set(after.Field(i))
			}
		}
		return nil
	}, false)
}
