package cli

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// A domain for the teams' apps on this machine: a team that has it on
// (hi app domain <team> on) has its production at <team>.<domain> and its
// preview at <team>-preview.<domain>, names that stay, so the people's cookies for an app (the helper's answers to their
// feedback, their sign-in) last. Without one, NetBird makes up an address
// each day.

// appsSettings is settings.json beside the teams' links.
type appsSettings struct {
	Domain string `json:"domain,omitempty"`
	// Sites are what every app's dev box reaches (app_devsites.go).
	Sites appsSites `json:"sites,omitzero"`
	// Firecrawl is the apps' web reads' defaults and warnings
	// (server_firecrawl.go).
	Firecrawl *appsFirecrawl `json:"firecrawl,omitempty"`
	// SolidCraft gives every app's boxes the machine's CAD program
	// (app_solidcraft.go).
	SolidCraft bool `json:"solidcraft,omitempty"`
	// DevCost is the hourly cost of the people who build the apps, and
	// the rules that count their time (app_devcost.go).
	DevCost *appsDevCost `json:"dev_cost,omitempty"`
	// Entrances are where the machine answers for its apps besides each
	// app's NetBird peer (net_entrance.go).
	Entrances []netEntrance `json:"entrances,omitempty"`
	// DNSViews are the machine's DNS views (net_dns.go).
	DNSViews []netDNSView `json:"dns_views,omitempty"`
}

func appsSettingsPath() string { return filepath.Join(appsDir(), "settings.json") }

func loadAppsSettings() appsSettings {
	var settings appsSettings
	readJSONFile(appsSettingsPath(), &settings)
	return settings
}

func saveAppsSettings(settings appsSettings) error {
	if err := os.MkdirAll(appsDir(), 0o700); err != nil {
		return err
	}
	return writeJSONFile(appsSettingsPath(), settings, 0o600)
}

// appSlotDomain is the name a team's preview or production is on, or ""
// for an address NetBird makes up.
func appSlotDomain(team, slot string) string {
	domain := loadAppsSettings().Domain
	if domain == "" {
		return ""
	}
	if config, err := loadApp(team); err != nil || !config.Domain {
		return ""
	}
	if slot == appSlotPreview {
		return team + "-preview." + domain
	}
	return team + "." + domain
}

// appDomainCommand is hi app domain [<domain>|off], and hi app domain
// <team> on|off.
func appDomainCommand(args []string, stdin io.Reader, stdout io.Writer) error {
	settings := loadAppsSettings()
	if len(args) == 0 {
		if settings.Domain == "" {
			fmt.Fprintln(stdout, "The apps get an address from NetBird that changes each day. hi app domain <domain> gives them names that stay.")
			return nil
		}
		var on []string
		for _, app := range adminAppNames() {
			if config, err := loadApp(app); err == nil && config.Domain {
				on = append(on, fmt.Sprintf("  %s: https://%s", config.Name, appSlotDomain(config.Name, appSlotProduction)))
			}
		}
		fmt.Fprintf(stdout, "The domain for the apps is %s.\n", settings.Domain)
		if len(on) == 0 {
			fmt.Fprintln(stdout, "No app has it on yet: hi app domain <name> on.")
		} else {
			fmt.Fprintln(stdout, "On for:\n"+strings.Join(on, "\n"))
		}
		return nil
	}
	if len(args) == 2 && (args[1] == "on" || args[1] == "off") {
		return appDomainSwitch(args[0], args[1] == "on", stdout)
	}
	newToken := false
	if len(args) == 2 && args[1] == "--new-token" {
		newToken, args = true, args[:1]
	}
	if len(args) != 1 {
		return usageError{"usage: hi app domain [<domain> [--new-token] | off]"}
	}
	if args[0] == "off" {
		settings.Domain = ""
		if err := saveAppsSettings(settings); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "The apps go back to addresses NetBird makes up: production's within a minute, a preview with the next one, for the apps that run this version of hi.")
		return nil
	}
	domain := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(args[0]), "."))
	if !netExposeDomainName.MatchString(domain) {
		return fmt.Errorf("%q isn't a domain such as apps.example.com", args[0])
	}
	// askToken asks at a terminal, or reads a pipe or file:
	// hi app domain app.example.com < token.txt
	asked := false
	askToken := func() (string, error) {
		file, isFile := stdin.(*os.File)
		var read []byte
		var err error
		switch {
		case asked:
			return "", errors.New("no other token")
		case isFile && interactive(stdin, stdout):
			fmt.Fprint(stdout, "A NetBird API token, from a service user with the Admin role (Team > Service Users): ")
			read, err = readSecret(file, stdout)
			fmt.Fprintln(stdout)
		case isFile && !appStdinTerminal(file):
			read, err = io.ReadAll(io.LimitReader(stdin, 4096))
		default:
			return "", errors.New("hi needs a NetBird API token, from a service user with the Admin role (NetBird: Team > Service Users): run hi app domain in a terminal, where it asks for it, or give it on standard input (hi app domain <domain> < token.txt)")
		}
		asked = true
		if err != nil {
			return "", err
		}
		token := strings.TrimSpace(string(read))
		if token == "" {
			return "", errors.New("no token")
		}
		os.Setenv("NETBIRD_API_TOKEN", token)
		return token, nil
	}
	token, err := netbirdAPIToken()
	if err != nil || newToken {
		if token, err = askToken(); err != nil {
			return err
		}
	}
	err = appCheckDomain(domain)
	if errors.Is(err, errNetbirdToken) && !asked {
		// The saved token stopped working: ask for another.
		fmt.Fprintln(stdout, "NetBird doesn't know the saved token anymore (deleted or expired?).")
		if token, err = askToken(); err != nil {
			return err
		}
		err = appCheckDomain(domain)
	}
	if err != nil {
		return err
	}
	// Saved, even from $NETBIRD_API_TOKEN: the teams run as services,
	// without it.
	if err := saveNetbirdAPIToken(token); err != nil {
		return err
	}
	settings.Domain = domain
	if err := saveAppsSettings(settings); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "The domain for the apps is %s. No app moves until you turn it on for it: hi app domain <name> on.\n", domain)
	return nil
}

// appCheckDomain asks NetBird whether the domain is verified in its
// account, and says what to do if it isn't.
func appCheckDomain(domain string) error {
	api, err := newNetbirdAPI()
	if err != nil {
		return err
	}
	var domains []struct {
		Domain        string `json:"domain"`
		Validated     bool   `json:"validated"`
		TargetCluster string `json:"target_cluster"`
	}
	if err := api.call(http.MethodGet, "/api/reverse-proxies/domains", nil, &domains); err != nil {
		return err
	}
	setup := fmt.Sprintf("In NetBird, add %s under Reverse Proxy > Custom Domains; in its DNS, add a CNAME for *.%s to the proxy cluster NetBird names (such as eu.proxy.netbird.io); then verify it there", domain, domain)
	found := false
	for _, known := range domains {
		if known.Domain != domain {
			continue
		}
		if !known.Validated {
			return fmt.Errorf("%s isn't verified in NetBird yet. %s: the CNAME for *.%s goes to %s", domain, setup, domain, firstNonEmpty(known.TargetCluster, "the proxy cluster"))
		}
		found = true
	}
	if !found {
		return fmt.Errorf("NetBird doesn't have %s. %s", domain, setup)
	}
	// Reading isn't enough: a role such as Network Admin may list the
	// domains but not make services. A service that is off, made and
	// removed at once, says whether the token may.
	// It needs a target NetBird takes, or NetBird refuses it as invalid
	// before it looks at the token's rights: this machine.
	address, err := netExposeAddress()
	if err != nil {
		return errors.New("NetBird isn't connected on this machine; connect with hi net first")
	}
	var peers []struct {
		ID string `json:"id"`
	}
	if err := api.call(http.MethodGet, "/api/peers?ip="+url.QueryEscape(address), nil, &peers); err != nil {
		return err
	}
	if len(peers) != 1 {
		return fmt.Errorf("NetBird's API knows no peer at %s, this machine", address)
	}
	check := netbirdService{Name: "hi-check." + domain, Domain: "hi-check." + domain, Mode: "http", Enabled: false,
		Targets: []netbirdTarget{{TargetID: peers[0].ID, TargetType: "peer", Protocol: "http", Path: "/", Port: 9, Enabled: true}}}
	var made netbirdService
	if err := api.call(http.MethodPost, "/api/reverse-proxies/services", check, &made); err != nil {
		if strings.Contains(err.Error(), "permission denied") {
			return errors.New("the NetBird API token may read the reverse proxy but not make services: it must be a service user's with the Admin role (Team > Service Users); hi app domain <domain> --new-token takes another")
		}
		// Anything else, such as the check's service not suiting
		// NetBird, says nothing about the token.
		return nil
	}
	if made.ID != "" {
		api.call(http.MethodDelete, "/api/reverse-proxies/services/"+url.PathEscape(made.ID), nil, nil)
	}
	return nil
}

// appStdinTerminal says standard input is a terminal, where hi asks
// rather than reads.
func appStdinTerminal(file *os.File) bool {
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// appDomainSwitch turns the machine's domain on or off for one team.
func appDomainSwitch(name string, on bool, stdout io.Writer) error {
	config, err := loadApp(name)
	if err != nil {
		return err
	}
	domain := loadAppsSettings().Domain
	if on && domain == "" {
		return errors.New("this machine has no domain for the apps yet: hi app domain <domain> first")
	}
	config.Domain = on
	if err := saveApp(config); err != nil {
		return err
	}
	if !on {
		fmt.Fprintf(stdout, "%s goes back to addresses NetBird makes up: production's within a minute, the preview with the next one.\n", name)
	} else {
		fmt.Fprintf(stdout, "%s moves to https://%s within a minute, and its preview to https://%s with the next one. The first visit waits for the certificate.\n",
			name, appSlotDomain(name, appSlotProduction), appSlotDomain(name, appSlotPreview))
	}
	appWarnOldHi(name, stdout)
	return nil
}

// appWarnOldHi says when a team still runs a hi from before an update,
// which doesn't know newer settings, and how to restart it.
func appWarnOldHi(name string, stdout io.Writer) {
	path, err := updateExecutable()
	if err != nil {
		return
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	for _, process := range staleServers(path) {
		if process.team != name {
			continue
		}
		restart := "hi app down " + name + " && hi app up " + name
		if process.unit != "" {
			restart = "systemctl restart " + process.unit
			if process.user {
				restart = "systemctl --user restart " + process.unit
			}
		}
		fmt.Fprintf(stdout, "Note: %s still runs the hi it started with, from before an update. If that hi is older than this setting, nothing changes until the app restarts (hi update offers to):\n  %s\n", name, restart)
	}
}

// appAllowIPs is the team's --allow-ip, or "" for any address.
func appAllowIPs(team string) string {
	config, err := loadApp(team)
	if err != nil {
		return ""
	}
	return strings.Join(config.AllowIPs, ",")
}

// appAccessOutdated says a slot's address lets in other addresses than
// the team's setting says: it moves to a new one, with the same key.
func appAccessOutdated(team string, state appPreview) bool {
	if appIsInternal(state.Expose) {
		return false // NetBird's Access Control is the gate
	}
	return state.AllowIPs != appAllowIPs(team)
}

// appAllowIPCommand is hi app allow-ip <team> [<ip,cidr>|off].
func appAllowIPCommand(args []string, stdout io.Writer) error {
	if len(args) != 1 && len(args) != 2 {
		return usageError{"usage: hi app allow-ip <name> [<ip,cidr> | off]"}
	}
	config, err := loadApp(args[0])
	if err != nil {
		return err
	}
	if len(args) == 2 {
		allowed := []string(nil)
		if args[1] != "off" {
			if allowed, err = parseNetExposeAllow(args[1]); err != nil {
				return err
			}
			if _, err := netbirdAPIToken(); err != nil {
				return errors.New("hi sets the rule through NetBird's API, with the token hi app domain <domain> saves; this machine has none yet")
			}
		}
		config.AllowIPs = allowed
		if err := saveApp(config); err != nil {
			return err
		}
	}
	switch {
	case len(config.AllowIPs) == 0:
		fmt.Fprintf(stdout, "App %s lets in any address that has its link.\n", config.Name)
	case len(args) == 2:
		fmt.Fprintf(stdout, "App %s lets in only %s: production within a minute, the preview with it. Links on a name that stays keep working; others change.\n",
			config.Name, strings.Join(config.AllowIPs, ", "))
	default:
		fmt.Fprintf(stdout, "App %s lets in only %s.\n", config.Name, strings.Join(config.AllowIPs, ", "))
	}
	if len(args) == 2 {
		appWarnOldHi(config.Name, stdout)
	}
	return nil
}
