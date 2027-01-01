package cli

// hi server agency turns the agencies of this server on and off, and hi
// agency speaks with its service.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

const serverAgencyUsage = `hi server agency hosts organisations of AI agents that do work day and night, on
one page at the org's own address. Each has roles, with limits and rules that people set.

  hi server agency                     On or off, its address, and the agencies
  hi server agency on [--name <name> | --host <host> | --local] [--entrance <name>]
                                       Turn it on at agencies.<domain>, or change it. --name is another name under the
                                       domain, --host one the IT team's proxy has with TLS, --local this machine alone
  hi server agency off                 Stop it, with what runs now; the agencies are kept
  hi server agency limit <dollars>|off Dollars a month for all agencies together
  hi server agency most <dollars>|off  The highest amount that a rule may let go without asking
  hi server agency builder <model>|default
                                       The model that makes organisations with people
  hi server agency key [shared/<name> | server | chat]
                                       The key OpenRouter is paid with: a shared key, the server's, or the one that the
                                       chat has, which it is until you say
  hi server agency search [shared/<name> | openrouter | chat]
                                       What searches the web: the org's Firecrawl key, OpenRouter, or as the chat

hi agency makes agencies and shows them (hi agency help).`

func agencyUnitText(executable string) string {
	env := ""
	for _, name := range []string{"HI_AGENCIES_DIR", "HI_CHAT_DIR", "HI_ORG_DIR", "HI_APPS_DIR", "HI_ADMIN_DIR", "HI_VAULT_DIR", "HI_VAULT_KEY_DIR"} {
		if value := os.Getenv(name); value != "" {
			env += unitEnvironment(name, value)
		}
	}
	env += unitEnvironment("PATH", os.Getenv("PATH"))
	return fmt.Sprintf(`[Unit]
Description=hi agencies (hi server agency)
After=network-online.target
Wants=network-online.target

[Service]
%sExecStart=%s server __agencies
Restart=always
RestartSec=5
TimeoutStopSec=30
# What a role does is in boxes of its own, which go on without this.
KillMode=process
MemoryMax=50%%

[Install]
WantedBy=default.target
`, env, executable)
}

// agencyStart installs and starts the service; tests replace it.
var agencyStart = func() error {
	executable, err := adminExecutable()
	if err != nil {
		return err
	}
	path := userUnitPath(agencyUnit)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(agencyUnitText(executable)), 0o644); err != nil {
		return err
	}
	return startUserUnit(agencyUnit)
}

var agencyStop = func() error {
	out, err := appSystemctl("disable", "--now", agencyUnit)
	if err != nil {
		return fmt.Errorf("systemctl --user disable --now %s: %s", agencyUnit, qFirstLine(out, err.Error()))
	}
	stopAgencyBoxes()
	stopAgencyMemory()
	return nil
}

// stopAgencyBoxes ends what the roles and their coders work in, when no
// service does. The next service gives each item to its role again.
func stopAgencyBoxes() {
	entries, _ := os.ReadDir(boxStateFile())
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "ag-") {
			chatHi(context.Background(), agenciesDir(), "box", "rm", "--force", entry.Name())
		}
	}
}

func serverAgencyCommand(args []string, stdout io.Writer) error {
	if adminOrgDir() == "" {
		return errors.New("this machine has no server: agencies are the server's (hi server init)")
	}
	settings, _ := loadAgencySettings()
	if len(args) == 0 {
		return agencyStatus(settings, stdout)
	}
	by := adminActor()
	rest := args[1:]
	change := func(text string, edit func(*agencySettings) error) error {
		if _, err := changeAgencySettings(func(s *agencySettings) error {
			if err := edit(s); err != nil {
				return err
			}
			return s.check()
		}); err != nil {
			return err
		}
		adminRecord(by, "", "agencies: "+text)
		fmt.Fprintln(stdout, strings.ToUpper(text[:1])+text[1:]+".")
		return nil
	}
	one := func() (string, error) {
		if len(rest) != 1 {
			return "", usageError{serverAgencyUsage}
		}
		return rest[0], nil
	}
	switch args[0] {
	case "help", "--help", "-h":
		fmt.Fprintln(stdout, serverAgencyUsage)
		return nil
	case "on":
		for i := 0; i < len(rest); i++ {
			if rest[i] == "--local" {
				settings.Local, settings.Host = true, ""
				continue
			}
			if i+1 >= len(rest) {
				return usageError{serverAgencyUsage}
			}
			value := strings.ToLower(rest[i+1])
			switch rest[i] {
			case "--name":
				settings.Name, settings.Host, settings.Local = value, "", false
			case "--host":
				settings.Host, settings.Local = value, false
			case "--entrance":
				settings.Entrance, settings.Local = value, false
				if value == "none" {
					settings.Entrance = ""
				}
			default:
				return usageError{serverAgencyUsage}
			}
			i++
		}
		return agencyTurnOn(settings, by, stdout)
	case "off":
		if !settings.On {
			return errors.New("agencies are off already")
		}
		if err := change("turned off. What they were is kept", func(s *agencySettings) error { s.On = false; return nil }); err != nil {
			return err
		}
		return agencyStop()
	case "limit", "most":
		value, err := one()
		if err != nil {
			return err
		}
		amount, err := strconv.ParseFloat(strings.TrimPrefix(value, "$"), 64)
		if value == "off" {
			amount, err = 0, nil
		}
		if err != nil {
			return usageError{serverAgencyUsage}
		}
		if args[0] == "limit" {
			return change("limit for a month, for all together: "+firstNonEmpty(map[bool]string{true: "none"}[amount == 0], formatDollars(amount)), func(s *agencySettings) error { s.MonthUSD = amount; return nil })
		}
		return change("highest amount without asking: "+firstNonEmpty(map[bool]string{true: "none"}[amount == 0], formatDollars(amount)), func(s *agencySettings) error { s.Most = amount; return nil })
	case "builder", "key", "search":
		value, err := one()
		if err != nil {
			return err
		}
		if value == "default" || value == "chat" {
			value = ""
		}
		if args[0] != "builder" && value != "" && value != map[string]string{"key": "server", "search": "openrouter"}[args[0]] {
			name, shared := strings.CutPrefix(value, "shared/")
			if !shared {
				return usageError{serverAgencyUsage}
			}
			if _, err := vaultSharedValue(name); err != nil {
				return err
			}
			value = name
		}
		return change(args[0]+": "+firstNonEmpty(value, map[string]string{"builder": "hi's own choice"}[args[0]], "what the chat has"), func(s *agencySettings) error {
			switch args[0] {
			case "builder":
				s.Builder = value
			case "key":
				s.Key = value
			case "search":
				s.Search = value
			}
			return nil
		})
	}
	return usageError{serverAgencyUsage}
}

func agencyTurnOn(next agencySettings, by string, stdout io.Writer) error {
	if err := chatCheckName(next.name()); err != nil {
		return fmt.Errorf("%w; give it another: --name <name>", err)
	}
	if chat, ok := loadChatConfig(); ok && chat.name() == next.name() {
		return fmt.Errorf("%s is the chat's name; give this another: --name <name>", next.name())
	}
	if !next.Local {
		admin, ok := loadAdminConfig()
		if !ok {
			return errors.New("the admin page isn't set up on this machine, and this goes with it: hi server init")
		}
		if next.Host == "" {
			if _, ok := loadHiDomain(); !ok {
				return errors.New("this page needs https. Give this machine a domain (hi net domain), or name the address the IT team's proxy has with TLS (--host agencies.corp.example), or try it on this machine alone (--local)")
			}
			if _, err := chatTarget(next.place(), admin); err != nil {
				return err
			}
		}
	}
	settings, err := changeAgencySettings(func(s *agencySettings) error {
		if !s.On {
			s.Since, s.By = time.Now().UTC(), by
		}
		s.On, s.Name, s.Host, s.Entrance, s.Local = true, next.Name, next.Host, next.Entrance, next.Local
		return s.check()
	})
	if err != nil {
		return err
	}
	if err := agencyStart(); err != nil {
		return err
	}
	adminRecord(by, "", "turned the agencies on")
	fmt.Fprintf(stdout, "Agencies are on, at %s\n", agencyURL())
	if !next.Local && next.Host == "" {
		fmt.Fprintln(stdout, "Its name is in DNS within a minute.")
	}
	if _, err := chatOpenRouterKey(settings.calls()); err != nil {
		fmt.Fprintf(stdout, "OpenRouter's models are off: %v.\n", err)
	}
	fmt.Fprintln(stdout, "Make the first one on the page. The server's admins may, and hi agency open signs you in from here.")
	return nil
}

func agencyStatus(settings agencySettings, stdout io.Writer) error {
	if !settings.On {
		fmt.Fprintln(stdout, "Agencies are off on this machine. hi server agency on turns them on (hi server agency help).")
		return nil
	}
	fmt.Fprintf(stdout, "Agencies are on, at %s\n", agencyURL())
	limit := func(n float64) string {
		if n == 0 {
			return "none"
		}
		return formatDollars(n)
	}
	fmt.Fprintf(stdout, "Limit for a month, all together: %s. Highest amount without asking: %s. The Builder thinks with %s.\n",
		limit(settings.MonthUSD), limit(settings.Most), firstNonEmpty(settings.Builder, agencyBuilderModel))
	if settings.Paused {
		fmt.Fprintln(stdout, "An admin paused them all.")
	}
	return agencyList(stdout)
}

// ---------------------------------------------------------------------------
// hi agency

const agencyUsage = `hi agency makes and shows the agencies of this server: organisations of AI agents that
do work day and night. Run it on the server's machine.

  hi agency                            The agencies, with what waits for people
  hi agency open [<name>]              A link that signs you in on the page, once
  hi agency new <name> [--title <title>] [--owner <email>] [<what it is for>]
                                       A new agency; the Builder answers on its page
  hi agency show <name>                Its roles and its work
  hi agency tell <name> [--role <role>] <text>
                                       Give a role a piece of work (- reads the text from stdin)
  hi agency try <name> [--role <role>] <text>
                                       The same, as a rehearsal: nothing leaves
  hi agency pause <name> | resume <name> | end <name>
  hi agency rm <name>                  Delete an agency that has ended, with all that it made

What needs a yes, and the rules for that, are on the page only.`

func runAgency(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return exitCode(agencyCommand(args, stdin, stdout), stderr)
}

// agencyAsk asks the service on this machine.
func agencyAsk(method, path string, body, into any) error {
	settings, ok := loadAgencySettings()
	if !ok || !settings.On {
		return errors.New("agencies are off on this machine; hi server agency on turns them on")
	}
	data := []byte{}
	if body != nil {
		data, _ = json.Marshal(body)
	}
	request, err := http.NewRequest(method, "http://localhost"+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Hi-By", adminActor())
	response, err := unixHTTPCallClient(agencyControlSocket(), 2*time.Minute).Do(request)
	if err != nil {
		return errors.New("the agencies' service doesn't answer: journalctl --user -u hi-agencies")
	}
	defer response.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(response.Body, 32<<20))
	if err != nil {
		return err
	}
	if response.StatusCode != http.StatusOK {
		var said struct {
			Error string `json:"error"`
		}
		json.Unmarshal(answer, &said)
		return errors.New(firstNonEmpty(said.Error, response.Status))
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(answer, into)
}

func agencyList(stdout io.Writer) error {
	var home struct {
		Agencies []agencyCard `json:"agencies"`
	}
	if err := agencyAsk(http.MethodGet, "/api/home", nil, &home); err != nil {
		return err
	}
	if len(home.Agencies) == 0 {
		fmt.Fprintln(stdout, "There are no agencies yet: hi agency open, or hi agency new <name>.")
		return nil
	}
	table := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "NAME\tSTATE\tROLES\tWORKING\tNEEDS PEOPLE\tTHIS MONTH")
	for _, one := range home.Agencies {
		fmt.Fprintf(table, "%s\t%s\t%d\t%d\t%d\t%s of %s\n", one.Name, one.State, one.Roles, one.Running, one.Needs, formatDollars(one.USD), formatDollars(one.Most))
	}
	return table.Flush()
}

func agencyCommand(args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 || args[0] == "ls" {
		return agencyList(stdout)
	}
	name, rest := "", []string{}
	if len(args) > 1 {
		name, rest = args[1], args[2:]
	}
	flags, words := map[string]string{}, []string{}
	for i := 0; i < len(rest); i++ {
		if slices.Contains([]string{"--role", "--title", "--owner"}, rest[i]) && i+1 < len(rest) && len(words) == 0 {
			flags[rest[i]] = rest[i+1]
			i++
			continue
		}
		words = append(words, rest[i])
	}
	text := strings.Join(words, " ")
	if text == "-" {
		data, err := io.ReadAll(io.LimitReader(stdin, agencyTextMost+1))
		if err != nil {
			return err
		}
		text = string(data)
	}
	if name != "" && agencyCheckName(name) != nil {
		return agencyCheckName(name)
	}
	do := func(ask agencyDoing, said string) error {
		var answer struct {
			Item int `json:"item"`
		}
		if name == "" {
			return usageError{agencyUsage}
		}
		if err := agencyAsk(http.MethodPost, "/api/a/"+name, ask, &answer); err != nil {
			return err
		}
		if answer.Item > 0 {
			said = fmt.Sprintf(said, answer.Item)
		}
		fmt.Fprintln(stdout, said)
		return nil
	}
	switch args[0] {
	case "help", "--help", "-h":
		fmt.Fprintln(stdout, agencyUsage)
		return nil
	case "open":
		if name != "" {
			if err := agencyAsk(http.MethodGet, "/api/a/"+name, nil, nil); err != nil {
				return err
			}
		}
		if settings, ok := loadAgencySettings(); !ok || !settings.On {
			return errors.New("agencies are off on this machine; hi server agency on turns them on")
		}
		token, err := agencyNewSession(agencySession{Name: adminActor(), Machine: true, Once: true}, chatTicketLasts)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s#ticket=%s\n", agencyLink(name), url.QueryEscape(token))
		fmt.Fprintln(stdout, "It signs in once, within 15 minutes, as an admin. Don't send it to anybody.")
		return nil
	case "new":
		if name == "" {
			return usageError{agencyUsage}
		}
		if err := agencyAsk(http.MethodPost, "/api/new", map[string]string{"name": name, "title": flags["--title"], "owner": flags["--owner"], "about": text}, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s is there, as a draft: %s\n", name, agencyLink(name))
		return nil
	case "show":
		return agencyShow(name, stdout)
	case "tell":
		return do(agencyDoing{Do: "tell", Role: flags["--role"], Text: text}, "It is item %d.")
	case "try":
		return do(agencyDoing{Do: "rehearse", Role: flags["--role"], Text: text}, "It is item %d, a rehearsal.")
	case "pause":
		return do(agencyDoing{Do: "pause", Why: text}, name+" is paused.")
	case "resume":
		return do(agencyDoing{Do: "resume"}, name+" works again.")
	case "end":
		return do(agencyDoing{Do: "end", Why: text}, name+" has ended. What it made is kept.")
	case "rm", "remove":
		if name == "" {
			return usageError{agencyUsage}
		}
		fmt.Fprintf(stdout, "Delete %s, with all its work and what it remembers? It can't be brought back. Type its name: ", name)
		sure, _ := readLine(stdin)
		return do(agencyDoing{Do: "remove", Name: strings.TrimSpace(sure)}, name+" is deleted.")
	}
	return usageError{agencyUsage}
}

func agencyShow(name string, stdout io.Writer) error {
	var v struct {
		Label  string           `json:"label"`
		Config agencyConfig     `json:"config"`
		Roles  []agencyRoleView `json:"roles"`
		Items  []agencyItemView `json:"items"`
		Needs  []agencyNeedView `json:"needs"`
		USD    float64          `json:"usd"`
		Limits agencyLimits     `json:"limits"`
	}
	if name == "" {
		return usageError{agencyUsage}
	}
	if err := agencyAsk(http.MethodGet, "/api/a/"+name, nil, &v); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s: %s. %s of %s this month. %d %s for people.\n%s\n\n", v.Label, v.Config.State, formatDollars(v.USD), formatDollars(v.Limits.MonthUSD),
		len(v.Needs), usagePlural(len(v.Needs), "thing waits", "things wait"), agencyLink(name))
	table := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "ROLE\tNOW\tNEXT\tMODEL\tTHIS MONTH")
	for _, role := range v.Roles {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", role.Name, role.Now, firstNonEmpty(role.Next, "-"), role.Model, formatDollars(role.USD))
	}
	fmt.Fprintln(table)
	fmt.Fprintln(table, "ITEM\tHOW IT STANDS\tCOST\tWORK")
	for _, item := range v.Items[:min(len(v.Items), 20)] {
		fmt.Fprintf(table, "%d\t%s\t%s\t%s\n", item.N, item.Stands, formatDollars(item.USD), clipRunes(item.Title, 80))
	}
	return table.Flush()
}
