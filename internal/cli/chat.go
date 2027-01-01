package cli

// The org's chat (docs/specs/approved/hi_chat.md): a page at
// chat.<domain> where everyone in the org talks to models, with chats of
// their own. This file is its settings and where its files are.
// chat_serve.go is its service, chat_people.go who a person is,
// chat_items.go what it keeps, chat_vault.go how that is encrypted,
// chat_run.go an answer being written, chat_spend.go what it costs, and
// chat_cmd.go hi server chat.

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	chatUnit = "hi-chat.service"
	// chatDefaultName is the page's name under the machine's domain, which
	// no app may take.
	chatDefaultName = "chat"
	// chatLocalPort is the page on this machine alone (--local), for
	// trying it and for an SSH tunnel.
	chatLocalPort = 1985
)

// Who may use the chat.
const (
	chatWhoAdmins    = "admins"    // the server's owner and admins, for trying it
	chatWhoTeam      = "team"      // everyone in hi people, and the admins
	chatWhoChannel   = "channel"   // the members of one Slack channel
	chatWhoWorkspace = "workspace" // the Slack workspace's members, not its guests
)

// The start values of the limits for each person, in dollars a month: the
// owner's decision of 2026-12-27.
const (
	chatWarnDefault = 20.0
	chatStopDefault = 40.0
)

// chatConfig is chat.json. No secret is in it.
type chatConfig struct {
	On bool `json:"on"`
	// Name is the page's name under the machine's domain; "" is chat.
	Name string `json:"name,omitempty"`
	// Host is a name the IT team keeps for the page, whose proxy ends TLS
	// and passes it to the admin page's port 1984.
	Host string `json:"host,omitempty"`
	// Entrance is the entrance the name leads to; "" is the peer that
	// carries the admin page.
	Entrance string `json:"entrance,omitempty"`
	// Local keeps the page on 127.0.0.1:1985 alone.
	Local   bool   `json:"local,omitempty"`
	Who     string `json:"who,omitempty"`
	Channel string `json:"channel,omitempty"` // the Slack channel's ID, for channel
	// Key is the shared key in the vault that OpenRouter's calls are made
	// with; "" is the server's own (hi server ai).
	Key string `json:"key,omitempty"`
	// Search is a shared Firecrawl key in the vault that the web is
	// searched with; "" searches through OpenRouter.
	Search string `json:"search,omitempty"`
	// Models are OpenRouter's models that people see; none is hi's pick.
	Models []string `json:"models,omitempty"`
	// Default is the model a new person starts with, as the page names it.
	Default string `json:"default,omitempty"`
	// Limits are everyone's, People's a person's own, by their ID, and All
	// the whole chat's together.
	Limits chatLimits            `json:"limits"`
	People map[string]chatLimits `json:"people,omitempty"`
	All    chatLimits            `json:"all"`
	// OwnTokens is the most tokens a day a person may use on the org's own
	// models; 0 is no limit.
	OwnTokens int64 `json:"own_tokens,omitempty"`
	// Rules are the org's own words and patterns (chat_filter.go).
	Rules []chatRule `json:"rules,omitempty"`
	// Suppliers are other OpenAI-compatible services (chat_models.go).
	Suppliers []chatSupplier `json:"suppliers,omitempty"`
	// NoCode turns off code that runs in a box.
	NoCode bool `json:"no_code,omitempty"`
	// Apps are the apps that a coder builds in the chat (chat_apps.go).
	Apps  chatAppsConfig `json:"apps,omitzero"`
	Since time.Time      `json:"since,omitzero"`
	By    string         `json:"by,omitempty"`
}

// chatLimits are dollars a month. nil is what everyone has, or hi's start
// value; 0 is no limit.
type chatLimits struct {
	Warn *float64 `json:"warn,omitempty"`
	Stop *float64 `json:"stop,omitempty"`
}

func (c chatConfig) name() string { return firstNonEmpty(c.Name, chatDefaultName) }
func (c chatConfig) who() string  { return firstNonEmpty(c.Who, chatWhoWorkspace) }

// limitsOf are a person's limits: their own, else everyone's, else the
// start values. 0 is none.
func (c chatConfig) limitsOf(person string) (warn, stop float64) {
	pick := func(start float64, values ...*float64) float64 {
		for _, value := range values {
			if value != nil {
				return *value
			}
		}
		return start
	}
	own := c.People[person]
	return pick(chatWarnDefault, own.Warn, c.Limits.Warn), pick(chatStopDefault, own.Stop, c.Limits.Stop)
}

// limitsOfAll are the whole chat's limits; none until an admin sets one.
func (c chatConfig) limitsOfAll() (warn, stop float64) {
	if c.All.Warn != nil {
		warn = *c.All.Warn
	}
	if c.All.Stop != nil {
		stop = *c.All.Stop
	}
	return warn, stop
}

// chatDir holds the chat: chat.json, people/, usage/, and its sockets. It
// is in the server's own folder, so the server's backup takes it along,
// encrypted as it is.
func chatDir() string {
	if dir := os.Getenv("HI_CHAT_DIR"); dir != "" {
		return dir
	}
	dir, err := orgDirectory("")
	if err != nil {
		return filepath.Join(os.TempDir(), "hi-chat")
	}
	return filepath.Join(dir, "chat")
}

func chatConfigPath() string { return filepath.Join(chatDir(), "chat.json") }
func chatSocketDir() string  { return filepath.Join(chatDir(), "sockets") }
func chatPageSocket() string { return filepath.Join(chatSocketDir(), "page.sock") }

func loadChatConfig() (chatConfig, bool) {
	var config chatConfig
	ok := readJSONFile(chatConfigPath(), &config)
	return config, ok
}

// changeChatConfig changes chat.json under its lock: the admin page, the
// command line and the service each may.
func changeChatConfig(change func(*chatConfig) error) (chatConfig, error) {
	if err := os.MkdirAll(chatDir(), 0o700); err != nil {
		return chatConfig{}, err
	}
	unlock, err := lockFile(filepath.Join(chatDir(), ".lock"))
	if err != nil {
		return chatConfig{}, err
	}
	defer unlock()
	config, _ := loadChatConfig()
	if err := change(&config); err != nil {
		return config, err
	}
	return config, writeJSONFile(chatConfigPath(), config, 0o600)
}

// chatOn is whether this machine has the chat, turned on.
func chatOn() bool {
	config, ok := loadChatConfig()
	return ok && config.On
}

// chatHost is the page's name on the machine's domain, or "" while it has
// none: no domain, or this machine only.
func chatHost(config chatConfig) string {
	if config.Local {
		return ""
	}
	if config.Host != "" {
		return config.Host
	}
	domain, ok := loadHiDomain()
	if !ok {
		return ""
	}
	return config.name() + "." + domain.Domain
}

// chatURL is where the page is, as links say.
func chatURL(config chatConfig) string {
	if host := chatHost(config); host != "" {
		return "https://" + host + "/"
	}
	return fmt.Sprintf("http://127.0.0.1:%d/", chatLocalPort)
}

var chatIDPattern = regexp.MustCompile(`^[a-z0-9]{8,40}$`)

// chatCheckName checks a name for the page under the domain: one label,
// and neither an app's nor the admin page's.
func chatCheckName(name string) error {
	if err := adminCheckDomainLabel(name); err != nil {
		return err
	}
	if config, ok := loadAdminConfig(); ok && (name == "admin" || name == adminDomainLabel(config)) {
		return fmt.Errorf("%s is the admin page's name", name)
	}
	return nil
}

// chatReservedNames are the names under the domain that no app may take:
// chat, whether or not the chat is on, and the name it has here.
func chatReservedNames() []string {
	names := []string{chatDefaultName}
	if config, ok := loadChatConfig(); ok && config.name() != chatDefaultName {
		names = append(names, config.name())
	}
	names = append(names, agencyDefaultName)
	if settings, ok := loadAgencySettings(); ok && settings.name() != agencyDefaultName {
		names = append(names, settings.name())
	}
	return names
}

// chatNameProblem refuses an app's name whose name under the domain, for
// any of its addresses, is the chat's.
func chatNameProblem(app string) error {
	domain := hiDomain{Domain: "x"}
	for _, address := range appHTTPSAddresses {
		for _, name := range domain.addressNames(app, address) {
			label, _ := strings.CutSuffix(name, ".x")
			if slices.Contains(chatReservedNames(), label) {
				return fmt.Errorf("%s is the name of the org's chat (%s.<domain>); pick another for the app", label, label)
			}
		}
	}
	return nil
}

// checkChatWho reads who may use the chat.
func checkChatWho(who, channel string) error {
	switch who {
	case chatWhoAdmins, chatWhoTeam, chatWhoWorkspace:
		return nil
	case chatWhoChannel:
		if channel == "" {
			return errors.New("channel needs the Slack channel's ID: --channel C0123ABCD")
		}
		return nil
	}
	return fmt.Errorf("who may use the chat is %s, %s, %s or %s, not %q", chatWhoAdmins, chatWhoTeam, chatWhoChannel, chatWhoWorkspace, who)
}

// chatWhoWords says it in a sentence.
func chatWhoWords(config chatConfig) string {
	switch config.who() {
	case chatWhoAdmins:
		return "the server's owner and admins"
	case chatWhoTeam:
		return "the people in hi people, and the server's admins"
	case chatWhoChannel:
		return "the members of the Slack channel " + config.Channel
	}
	return "everyone in the Slack workspace but its guests"
}

// chatLoopback says a host is this machine, where nothing goes over the
// network, so https isn't needed.
func chatLoopback(host string) bool {
	host = hostOnly(host)
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// hostOnly is a host without its port.
func hostOnly(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}
