package cli

// Changing the chat: what hi server chat and the admin page's Server →
// Chat both do, and what they show. There is no way here to read a chat.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// chatChange is one change; What says which.
type chatChange struct {
	What string `json:"what"`
	// on
	Name     string `json:"name,omitempty"`
	Host     string `json:"host,omitempty"`
	Entrance string `json:"entrance,omitempty"`
	Local    bool   `json:"local,omitempty"`
	Who      string `json:"who,omitempty"`
	Channel  string `json:"channel,omitempty"`
	// Told says the people were told what IT sees, asked the first time.
	Told bool `json:"told,omitempty"`
	// limit: whose, "" for everyone's and all for the whole chat's; a
	// limit is dollars, "off", or "default".
	Person string `json:"person,omitempty"`
	Warn   string `json:"warn,omitempty"`
	Stop   string `json:"stop,omitempty"`
	// models, key, search, default, tokens, code
	Models []string `json:"models,omitempty"`
	Value  string   `json:"value,omitempty"`
	// rule and supplier
	Rule     *chatRule     `json:"rule,omitempty"`
	Supplier *chatSupplier `json:"supplier,omitempty"`
	// Apps is for apps, apps-coder, apps-limits and apps-rm.
	Apps *chatAppsChange `json:"apps,omitempty"`
}

// chatUnitText is the service's unit.
func chatUnitText(executable string) string {
	env := ""
	for _, name := range []string{"HI_CHAT_DIR", "HI_ORG_DIR", "HI_APPS_DIR", "HI_ADMIN_DIR", "HI_VAULT_DIR", "HI_VAULT_KEY_DIR"} {
		if value := os.Getenv(name); value != "" {
			env += unitEnvironment(name, value)
		}
	}
	env += unitEnvironment("PATH", os.Getenv("PATH"))
	return fmt.Sprintf(`[Unit]
Description=hi chat (hi server chat)
After=network-online.target
Wants=network-online.target

[Service]
%sExecStart=%s server __chat
Restart=always
RestartSec=5
TimeoutStopSec=40
# One bad file ends this service at the most, and not the machine's others.
MemoryMax=50%%

[Install]
WantedBy=default.target
`, env, executable)
}

// chatStart installs and starts the service; tests replace it.
var chatStart = func() error {
	executable, err := adminExecutable()
	if err != nil {
		return err
	}
	path := userUnitPath(chatUnit)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(chatUnitText(executable)), 0o644); err != nil {
		return err
	}
	return startUserUnit(chatUnit)
}

var chatStop = func() error {
	out, err := appSystemctl("disable", "--now", chatUnit)
	if err != nil {
		return fmt.Errorf("systemctl --user disable --now %s: %s", chatUnit, qFirstLine(out, err.Error()))
	}
	return nil
}

// chatVersion is the hi the service runs, or why it doesn't answer.
func chatVersion() (string, error) {
	response, err := unixHTTPCallClient(chatPageSocket(), 3*time.Second).Get("http://localhost/healthz")
	if err != nil {
		return "", errors.New("the service doesn't answer: journalctl --user -u hi-chat")
	}
	defer response.Body.Close()
	var answer struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(response.Body).Decode(&answer); err != nil || response.StatusCode != http.StatusOK {
		return "", errors.New("the service answers " + response.Status)
	}
	return answer.Version, nil
}

// chatTurnOn turns the chat on, or changes how it is reached and who
// may use it.
func chatTurnOn(change chatChange, by string) (string, error) {
	who := firstNonEmpty(change.Who, chatWhoWorkspace)
	if err := checkChatWho(who, change.Channel); err != nil {
		return "", err
	}
	name := firstNonEmpty(strings.ToLower(change.Name), chatDefaultName)
	if err := chatCheckName(name); err != nil {
		return "", fmt.Errorf("%w; give the chat another name: --name <name>", err)
	}
	next := chatConfig{Name: change.Name, Host: strings.ToLower(change.Host), Local: change.Local, Entrance: change.Entrance}
	if !change.Local && change.Host == "" {
		if _, ok := loadHiDomain(); !ok {
			return "", errors.New("the chat needs https: without it, messages and sign-ins could be read on the network. Give this machine a domain (hi net domain), or name the address the IT team's proxy has with TLS (--host chat.corp.example), or try it on this machine alone (--local)")
		}
	}
	admin, hasPage := loadAdminConfig()
	if !change.Local && !hasPage {
		return "", errors.New("the admin page isn't set up on this machine, and the chat goes with it: hi server init")
	}
	if !change.Local && change.Host == "" {
		if _, err := chatTarget(next, admin); err != nil {
			return "", err
		}
	}
	if (who == chatWhoWorkspace || who == chatWhoChannel) && chatSlackNow() == nil {
		return "", fmt.Errorf("the server has no Slack app, so nobody is in a workspace: hi server slack, or --who %s", chatWhoTeam)
	}
	if err := chatMakeServerKey(); err != nil {
		return "", err
	}
	config, err := changeChatConfig(func(c *chatConfig) error {
		if !c.On {
			c.Since, c.By = time.Now().UTC(), by
		}
		c.On, c.Name, c.Host, c.Local, c.Entrance, c.Who, c.Channel = true, change.Name, next.Host, change.Local, change.Entrance, who, change.Channel
		return nil
	})
	if err != nil {
		return "", err
	}
	if err := chatStart(); err != nil {
		return "", err
	}
	adminRecord(by, "", "turned the chat on, for "+chatWhoWords(config))
	text := fmt.Sprintf("Chat is on, at %s for %s.", chatURL(config), chatWhoWords(config))
	if !change.Local && change.Host == "" {
		text += " Its name is in DNS within a minute."
	}
	if change.Host != "" {
		text += " The proxy passes it to this machine's admin page port, with X-Forwarded-Proto: https. The proxy sees the messages pass."
	}
	if err := chatKeyWorks(context.Background(), config); err != nil {
		text += " OpenRouter's models are off: " + err.Error() + "."
	}
	return text + " Tell people what IT sees of their use: who used which model, when, and what it cost; never a chat.", nil
}

// chatDo makes one change, and says what it did.
func chatDo(change chatChange, by string) (string, error) {
	config, ok := loadChatConfig()
	if change.What == "on" {
		return chatTurnOn(change, by)
	}
	if !ok {
		return "", errors.New("the chat was never turned on here: hi server chat on")
	}
	set := func(what string, edit func(*chatConfig) error) error {
		if _, err := changeChatConfig(edit); err != nil {
			return err
		}
		adminRecord(by, "", what)
		return nil
	}
	switch change.What {
	case "off":
		if err := set("turned the chat off", func(c *chatConfig) error { c.On = false; return nil }); err != nil {
			return "", err
		}
		if err := chatStop(); err != nil {
			return "", err
		}
		chatStopAllApps()
		return "Chat is off. Everyone's chats are kept.", nil
	case "apps", "apps-coder", "apps-limits", "apps-ai", "apps-rm":
		return chatAppsDo(change, by)
	case "who":
		if err := checkChatWho(change.Who, change.Channel); err != nil {
			return "", err
		}
		config.Who, config.Channel = change.Who, change.Channel
		err := set("gave the chat to "+chatWhoWords(config), func(c *chatConfig) error { c.Who, c.Channel = change.Who, change.Channel; return nil })
		return "Chat is for " + chatWhoWords(config) + ".", err
	case "limit":
		return chatSetLimit(change, by)
	case "models":
		models := []string{}
		if len(change.Models) > 0 {
			catalog, err := chatCatalog(context.Background())
			if err != nil {
				return "", err
			}
			for _, id := range change.Models {
				id = strings.TrimPrefix(strings.TrimSpace(id), chatViaOpenRouter+":")
				if !slices.ContainsFunc(catalog, func(m chatCatalogModel) bool { return m.ID == id }) {
					return "", fmt.Errorf("OpenRouter has no model %q", id)
				}
				if !slices.Contains(models, id) {
					models = append(models, id)
				}
			}
		}
		if err := set("changed the chat's models", func(c *chatConfig) error { c.Models = models; return nil }); err != nil {
			return "", err
		}
		text := "hi's own pick: the newest of each of the well-known families."
		if len(models) > 0 {
			text = strings.Join(models, ", ") + "."
		}
		if err := chatKeyWorks(context.Background(), config); err != nil {
			return "The list is saved, but people don't see these models yet. " + err.Error() + ". The list: " + text, nil
		}
		return "People see: " + text, nil
	case "default":
		if change.Value != "" {
			if _, err := chatFindModel(context.Background(), config, change.Value); err != nil {
				return "", err
			}
		}
		return "New people start with " + firstNonEmpty(change.Value, "the first model of the list") + ".",
			set("changed the chat's first model", func(c *chatConfig) error { c.Default = change.Value; return nil })
	case "key", "search":
		name := strings.TrimPrefix(strings.TrimSpace(change.Value), "shared/")
		if name != "" && loadVaultShared()[name] == nil {
			return "", fmt.Errorf("the vault has no shared key %q", name)
		}
		if change.What == "key" {
			if err := set("changed the chat's OpenRouter key", func(c *chatConfig) error { c.Key = name; return nil }); err != nil {
				return "", err
			}
			text := "Chat pays OpenRouter with the server's own key."
			if name != "" {
				text = "Chat pays OpenRouter with shared/" + name + "."
			}
			config.Key = name
			if err := chatKeyWorks(context.Background(), config); err != nil {
				text += " But people don't see OpenRouter's models yet. " + err.Error() + "."
			}
			return text, nil
		}
		err := set("changed how the chat searches the web", func(c *chatConfig) error { c.Search = name; return nil })
		if name == "" {
			return "Chat searches the web through OpenRouter.", err
		}
		return "Chat searches the web through Firecrawl, with shared/" + name + ".", err
	case "tokens":
		tokens, err := chatReadCount(change.Value)
		if err != nil {
			return "", err
		}
		err = set("changed the chat's tokens on the org's own models", func(c *chatConfig) error { c.OwnTokens = tokens; return nil })
		if tokens == 0 {
			return "The org's own models have no limit in Chat.", err
		}
		return fmt.Sprintf("Each person has %s tokens a day on the org's own models.", formatTokens(int(tokens))), err
	case "code":
		off := change.Value == "off"
		if !off && change.Value != "on" {
			return "", errors.New("code is on or off")
		}
		err := set("turned code in the chat "+change.Value, func(c *chatConfig) error { c.NoCode = off; return nil })
		return "Code in the chat is " + change.Value + ".", err
	case "rule":
		if change.Rule == nil {
			return "", errors.New("give a rule")
		}
		rule := *change.Rule
		rule.Name = strings.TrimSpace(rule.Name)
		rule.Words = slices.DeleteFunc(slices.Clone(rule.Words), func(word string) bool { return strings.TrimSpace(word) == "" })
		if err := rule.check(); err != nil {
			return "", err
		}
		return "The rule " + rule.Name + " counts from the next message.", set("set the chat's rule "+rule.Name, func(c *chatConfig) error {
			c.Rules = append(slices.DeleteFunc(c.Rules, func(r chatRule) bool { return r.Name == rule.Name }), rule)
			return nil
		})
	case "rule-remove":
		return "The rule " + change.Value + " is gone.", set("removed the chat's rule "+change.Value, func(c *chatConfig) error {
			before := len(c.Rules)
			c.Rules = slices.DeleteFunc(c.Rules, func(r chatRule) bool { return r.Name == change.Value })
			if len(c.Rules) == before {
				return fmt.Errorf("there is no rule %q", change.Value)
			}
			return nil
		})
	case "supplier":
		if change.Supplier == nil {
			return "", errors.New("give a supplier")
		}
		supplier := *change.Supplier
		supplier.Name, supplier.URL = strings.TrimSpace(supplier.Name), strings.TrimRight(strings.TrimSpace(supplier.URL), "/")
		supplier.Shared = strings.TrimPrefix(supplier.Shared, "shared/")
		if err := supplier.check(); err != nil {
			return "", err
		}
		return fmt.Sprintf("Chat has %s now, with %d models.", supplier.Name, len(supplier.Models)), set("set the chat's supplier "+supplier.Name, func(c *chatConfig) error {
			if i := slices.IndexFunc(c.Suppliers, func(s chatSupplier) bool { return s.Name == supplier.Name }); i >= 0 {
				c.Suppliers[i] = supplier
				return nil
			}
			c.Suppliers = append(c.Suppliers, supplier)
			return nil
		})
	case "supplier-remove":
		return "Chat sends nothing to " + change.Value + " from now on.", set("removed the chat's supplier "+change.Value, func(c *chatConfig) error {
			before := len(c.Suppliers)
			c.Suppliers = slices.DeleteFunc(c.Suppliers, func(s chatSupplier) bool { return s.Name == change.Value })
			if len(c.Suppliers) == before {
				return fmt.Errorf("there is no supplier %q", change.Value)
			}
			return nil
		})
	case "rm":
		person, err := chatFindPerson(change.Person)
		if err != nil {
			return "", err
		}
		if err := chatRemovePerson(person.ID); err != nil {
			return "", err
		}
		return fmt.Sprintf("%s's chats are deleted. What they used and cost stays in the numbers.", person.label()),
			set("deleted the chats of "+person.label(), func(c *chatConfig) error { delete(c.People, person.ID); return nil })
	}
	return "", fmt.Errorf("the chat has no change %q", change.What)
}

// chatReadCount reads a count: 200000, 200k, 2M, or off.
func chatReadCount(text string) (int64, error) {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" || text == "off" {
		return 0, nil
	}
	times := int64(1)
	if short, ok := strings.CutSuffix(text, "k"); ok {
		text, times = short, 1000
	} else if short, ok := strings.CutSuffix(text, "m"); ok {
		text, times = short, 1000000
	}
	var n int64
	if _, err := fmt.Sscanf(text, "%d", &n); err != nil || n < 0 || fmt.Sprint(n) != text || n > 1<<40 {
		return 0, fmt.Errorf("%q isn't a count, as 200k", text)
	}
	return n * times, nil
}

// chatReadLimit reads a limit: dollars, off for none, or default for
// everyone's. set is false for "", no change.
func chatReadLimit(text string) (value *float64, set bool, err error) {
	switch text = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(text)), "$"); text {
	case "":
		return nil, false, nil
	case "default":
		return nil, true, nil
	case "off", "none", "no limit":
		zero := 0.0
		return &zero, true, nil
	}
	var dollars float64
	var rest string
	if n, _ := fmt.Sscanf(text+" ", "%f%s", &dollars, &rest); n != 1 || dollars <= 0 || dollars > 1e6 {
		return nil, false, fmt.Errorf("a limit is dollars a month, off, or default, not %q", text)
	}
	return &dollars, true, nil
}

func chatLimitWords(warn, stop float64) string {
	one := func(what string, at float64) string {
		if at == 0 {
			return "no " + what
		}
		return what + " at " + formatDollars(at)
	}
	return one("warning", warn) + ", " + one("stop", stop)
}

// chatSetLimit sets everyone's limits, a person's own, or the whole
// chat's.
func chatSetLimit(change chatChange, by string) (string, error) {
	warn, setWarn, err := chatReadLimit(change.Warn)
	if err != nil {
		return "", err
	}
	stop, setStop, err := chatReadLimit(change.Stop)
	if err != nil {
		return "", err
	}
	if !setWarn && !setStop {
		return "", errors.New("give a warning, a stop, or both, in dollars a month")
	}
	var person chatPerson
	whose := "Everyone"
	if change.Person == "all" {
		whose = "The whole chat"
	} else if change.Person != "" {
		if person, err = chatFindPerson(change.Person); err != nil {
			return "", err
		}
		whose = person.label()
	}
	var warnNow, stopNow float64
	_, err = changeChatConfig(func(c *chatConfig) error {
		limits := c.Limits
		if change.Person == "all" {
			limits = c.All
		} else if person.ID != "" {
			limits = c.People[person.ID]
		}
		if setWarn {
			limits.Warn = warn
		}
		if setStop {
			limits.Stop = stop
		}
		switch {
		case change.Person == "all":
			c.All = limits
			warnNow, stopNow = c.limitsOfAll()
		case person.ID != "":
			if c.People == nil {
				c.People = map[string]chatLimits{}
			}
			c.People[person.ID] = limits
			if limits.Warn == nil && limits.Stop == nil {
				delete(c.People, person.ID)
			}
			warnNow, stopNow = c.limitsOf(person.ID)
		default:
			c.Limits = limits
			warnNow, stopNow = c.limitsOf("")
		}
		if warnNow > 0 && stopNow > 0 && warnNow > stopNow {
			return fmt.Errorf("the warning (%s) comes before the stop (%s)", formatDollars(warnNow), formatDollars(stopNow))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	text := fmt.Sprintf("%s: %s a month.", whose, chatLimitWords(warnNow, stopNow))
	adminRecord(by, "", "set the chat's limits. "+text)
	if person.ID != "" {
		chatTell(person.slackID(), fmt.Sprintf("Your limits in Chat are changed: %s a month.", chatLimitWords(warnNow, stopNow)))
	}
	return text, nil
}

// ---------------------------------------------------------------------------
// what is shown

// chatView is the chat as its admins see it, in numbers.
type chatView struct {
	Has     bool   `json:"has"`
	On      bool   `json:"on"`
	URL     string `json:"url,omitempty"`
	Version string `json:"version,omitempty"`
	Problem string `json:"problem,omitempty"`
	Who     string `json:"who"`
	WhoText string `json:"who_text"`
	Channel string `json:"channel,omitempty"`
	Name    string `json:"name"`
	Local   bool   `json:"local,omitempty"`
	Domain  string `json:"domain,omitempty"`
	Month   string `json:"month"`
	// Warn and Stop are everyone's, and those of the whole chat.
	Warn    float64 `json:"warn"`
	Stop    float64 `json:"stop"`
	WarnAll float64 `json:"warn_all"`
	StopAll float64 `json:"stop_all"`
	USD     float64 `json:"usd"`
	Calls   int     `json:"calls"`
	Used    int     `json:"used"` // how many people

	People []chatPersonUse `json:"people"`
	Models []chatModelUse  `json:"models"`
	Days   []chatDayUse    `json:"days"`

	// What people can choose, and where it goes.
	List      []chatModel     `json:"list"`
	Picked    []string        `json:"picked"` // the admin's own; none is hi's
	Default   string          `json:"default,omitempty"`
	Key       string          `json:"key,omitempty"`
	KeyText   string          `json:"key_problem,omitempty"`
	Search    string          `json:"search,omitempty"`
	Shared    []string        `json:"shared"` // the vault's shared keys, by name
	OwnTokens int64           `json:"own_tokens,omitempty"`
	NoCode    bool            `json:"no_code,omitempty"`
	Rules     []chatRule      `json:"rules"`
	Suppliers []chatSupplier  `json:"suppliers"`
	Known     []chatSupplier  `json:"known_suppliers"`
	Matches   []chatMatchView `json:"matches"`
	// Keys are the people's own, without their names, which are theirs.
	Keys []chatKeyView `json:"keys"`
	// Programs are those that have a key to somebody's chats (door_chat.go).
	Programs []chatProgramView   `json:"programs"`
	Apps     chatAppsView        `json:"apps"`
	Catalog  []map[string]string `json:"catalog"`
}

type chatKeyView struct {
	Name string    `json:"name"` // of its person
	Made time.Time `json:"made"`
	Ends time.Time `json:"ends"`
	Used time.Time `json:"used,omitzero"`
	USD  float64   `json:"usd"`
	Most float64   `json:"most"`
}

type chatProgramView struct {
	Name  string    `json:"name"` // of its person
	Looks bool      `json:"looks,omitempty"`
	One   bool      `json:"one,omitempty"` // it reaches one chat
	Made  time.Time `json:"made"`
	Ends  time.Time `json:"ends,omitzero"`
	Used  time.Time `json:"used,omitzero"`
}

type chatMatchView struct {
	At   time.Time `json:"at"`
	Name string    `json:"name"`
	Rule string    `json:"rule"`
	Did  string    `json:"did"`
}

// chatViewOf is a month of the chat.
func chatViewOf(ctx context.Context, month time.Time) chatView {
	config, ok := loadChatConfig()
	uses := chatUses(month)
	view := chatView{Has: ok, On: config.On, Who: config.who(), WhoText: chatWhoWords(config), Channel: config.Channel, Name: config.name(), Local: config.Local,
		Month: chatMonth(month), Calls: len(uses), People: chatPeopleUse(config, uses), Models: chatModelUses(uses), Days: chatDayUses(uses),
		Picked: append([]string{}, config.Models...), Default: config.Default, Key: config.Key, Search: config.Search, OwnTokens: config.OwnTokens, NoCode: config.NoCode,
		Rules: append([]chatRule{}, config.Rules...), Suppliers: append([]chatSupplier{}, config.Suppliers...), Known: chatKnownSuppliers,
		Shared: []string{}, Matches: []chatMatchView{}, Catalog: []map[string]string{}}
	if domain, ok := loadHiDomain(); ok {
		view.Domain = domain.Domain
	}
	view.Warn, view.Stop = config.limitsOf("")
	view.WarnAll, view.StopAll = config.limitsOfAll()
	for _, person := range view.People {
		view.USD += person.USD
		if person.Calls > 0 {
			view.Used++
		}
	}
	for name := range loadVaultShared() {
		view.Shared = append(view.Shared, name)
	}
	sort.Strings(view.Shared)
	if config.On {
		view.URL = chatURL(config)
		var err error
		if view.Version, err = chatVersion(); err != nil {
			view.Problem = err.Error()
		}
	}
	view.List, view.KeyText = chatModels(ctx, config)
	if catalog, err := chatCatalog(ctx); err == nil {
		for _, m := range catalog {
			if slices.Contains(m.Architecture.Output, "text") && !strings.Contains(m.ID, ":") {
				view.Catalog = append(view.Catalog, map[string]string{"id": m.ID, "name": m.Name, "note": openRouterPriceNote(m.Pricing.Prompt, m.Pricing.Completion, m.Context)})
			}
		}
	}
	view.Matches = chatMatchesOf(month)
	view.Apps = chatAppsViewOf(config, uses, month)
	view.Keys = []chatKeyView{}
	for _, key := range loadChatKeys() {
		person, _ := loadChatPerson(key.Person)
		view.Keys = append(view.Keys, chatKeyView{Name: person.label(), Made: key.Made, Ends: key.Ends, Used: key.Used, USD: chatKeyTotal(key, time.Now()), Most: key.Most})
	}
	view.Programs = []chatProgramView{}
	for _, key := range chatDoors().load() {
		person, _ := loadChatPerson(key.Person)
		view.Programs = append(view.Programs, chatProgramView{Name: person.label(), Looks: key.Looks, One: key.Of != "", Made: key.Made, Ends: key.Ends, Used: key.Used})
	}
	return view
}

// chatMatchesOf are the month's matches of the check for secrets and the
// org's rules, the newest first.
func chatMatchesOf(month time.Time) []chatMatchView {
	list := []chatMatchView{}
	names := map[string]string{}
	for _, match := range chatMatchesFor("", month) {
		if names[match.Person] == "" {
			person, _ := loadChatPerson(match.Person)
			names[match.Person] = firstNonEmpty(person.Name, person.Email, "someone removed")
		}
		list = append(list, chatMatchView{At: match.At, Name: names[match.Person], Rule: match.Rule, Did: match.Did})
	}
	return list[:min(len(list), 200)]
}

// chatAdminRoutes are the admin page's Server → Chat.
func (s *adminServer) chatAdminRoutes(mux *http.ServeMux, signedIn func(func(http.ResponseWriter, *http.Request, adminPerson)) http.HandlerFunc) {
	mux.HandleFunc("GET /api/chat", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		month := time.Now()
		if asked, err := time.Parse("2006-01", r.URL.Query().Get("month")); err == nil {
			month = asked
		}
		replyJSON(w, http.StatusOK, chatViewOf(r.Context(), month))
	}))
	mux.HandleFunc("POST /api/chat", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		var change chatChange
		if err := decodeBody(r, 256<<10, &change); err != nil {
			replyError(w, http.StatusBadRequest, err)
			return
		}
		if !admin.Org && !admin.Owner {
			replyError(w, http.StatusForbidden, errors.New("the server's owner and admins change the chat"))
			return
		}
		text, err := chatDo(change, admin.Name)
		if err != nil {
			replyError(w, http.StatusBadRequest, err)
			return
		}
		if change.What == "on" || change.What == "apps" {
			s.wakeReach() // its name goes in DNS now
		}
		replyJSON(w, http.StatusOK, map[string]any{"text": text, "view": chatViewOf(r.Context(), time.Now())})
	}))
}
