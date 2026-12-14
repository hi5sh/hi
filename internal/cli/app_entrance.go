package cli

// An app on the machine's entrances (docs/specs/approved/hi_net_entrances.md,
// net_entrance.go): which ones it is on, the names they find it by, and
// the socket of the app's service they pass requests to. Only the
// entrances' service reaches that socket: it is in a folder of its own,
// which no box and no peer mounts, so the service believes the headers
// that say which entrance a request came through, with what gate, and
// from which address.

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// appEntranceUse is how an app is on an entrance: production and Stage,
// and the dev page with Dev.
type appEntranceUse struct {
	Dev bool `json:"dev,omitempty"`
}

// The headers the entrances' service sets, and the app's service reads
// and removes.
const (
	appEntranceHeader        = "X-Hi-Entrance"         // the entrance's name
	appEntranceAddressHeader = "X-Hi-Entrance-Address" // production, preview, or dev
	appEntranceGateHeader    = "X-Hi-Entrance-Gate"    // signin or app
	appEntranceClientHeader  = "X-Hi-Entrance-Client"  // the visitor's address
	appEntranceProtoHeader   = "X-Hi-Entrance-Proto"   // https or http, as the visitor sees it
)

var appEntranceHeaders = []string{appEntranceHeader, appEntranceAddressHeader, appEntranceGateHeader, appEntranceClientHeader, appEntranceProtoHeader}

func appEntranceDir(team string) string    { return appBrokerDir(team) + "-entrance" }
func appEntranceSocket(team string) string { return filepath.Join(appEntranceDir(team), "http.sock") }

// appEntranceAddresses are the addresses an app has on an entrance.
func appEntranceAddresses(use appEntranceUse) []string {
	if use.Dev {
		return []string{appSlotProduction, appSlotPreview, appAddressDev}
	}
	return []string{appSlotProduction, appSlotPreview}
}

// appEntranceNames are the names an entrance finds an address by: its own
// name from the IT team, the one host name for production, or its names
// on the machine's domain.
func appEntranceNames(config appConfig, address string) []string {
	if name := appAddressName(config, address); name != "" {
		return []string{name}
	}
	if host := appAddressesHost(config); host != "" {
		if address == appSlotProduction {
			return []string{host}
		}
		return nil
	}
	if config.Addresses == "" {
		return appHTTPSHosts(config.Name, address)
	}
	return nil
}

// appUsersRuleIn is who may sign in at an address: the app's own rule, or,
// for an app with none that is on an entrance whose gate asks for a
// sign-in, the members of the Slack workspace (not its guests), closest
// to who reached the app on the network before. The app's NetBird peer
// still asks only by the app's own rule (usersOn).
func appUsersRuleIn(config appConfig, slot string) *appUsersRule {
	if rule := appUsersRuleFor(config, slot); rule != nil {
		return rule
	}
	if len(appSignInEntrances(config)) > 0 {
		return &appUsersRule{Who: appUsersWorkspace}
	}
	return nil
}

// appSignInEntrances are the app's entrances whose gate asks for a
// sign-in whatever the app's own rule, sorted: the owners see them on the
// dev page, where "no sign-in" isn't so through them.
func appSignInEntrances(config appConfig) []string {
	if len(config.Entrances) == 0 {
		return nil
	}
	var names []string
	entrances := netEntrancesNow()
	for name := range config.Entrances {
		if entrance, ok := netEntranceNamed(entrances, name); ok && entrance.gate() == netEntranceGateSignIn {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// listenEntrance opens the socket the entrances pass requests to: the
// same relays as the peer's, two of each, for the two gates.
func (b *appBroker) listenEntrance(ctx context.Context) (func() error, error) {
	if err := os.MkdirAll(appEntranceDir(b.team), 0o700); err != nil {
		return nil, err
	}
	relays := map[string]map[string]http.Handler{}
	for _, gate := range []string{netEntranceGateSignIn, netEntranceGateApp} {
		relays[gate] = map[string]http.Handler{}
		for _, address := range []string{appSlotProduction, appSlotPreview, appAddressDev} {
			relays[gate][address] = b.internalRelay(ctx, address, gate == netEntranceGateSignIn)
		}
	}
	return b.listenWith(ctx, appEntranceSocket(b.team), b.entranceHandler(relays))
}

// entranceHandler passes a request from an entrance to its address's
// relay, with the visitor's address and https as the visitor has them.
func (b *appBroker) entranceHandler(relays map[string]map[string]http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, address := r.Header.Get(appEntranceHeader), r.Header.Get(appEntranceAddressHeader)
		gate, client, proto := r.Header.Get(appEntranceGateHeader), r.Header.Get(appEntranceClientHeader), r.Header.Get(appEntranceProtoHeader)
		for _, header := range appEntranceHeaders {
			r.Header.Del(header)
		}
		r.Header.Del("X-Forwarded-For")
		r.Header.Del("X-Forwarded-Proto")
		r.Header.Del("X-Forwarded-Host")
		r.Header.Del("Forwarded")
		if gate != netEntranceGateApp {
			gate = netEntranceGateSignIn
		}
		// The app's own say: on this entrance, at this address.
		config, ok := b.usersConfig()
		use, on := config.Entrances[name]
		if !ok || !on || !slices.Contains(appEntranceAddresses(use), address) {
			http.Error(w, "hi: the app isn't at this address through this entrance", http.StatusNotFound)
			return
		}
		if ip, err := netip.ParseAddr(client); err == nil {
			// The relay and hi's routes take the visitor from here
			// (X-Forwarded-For, which they set).
			r.RemoteAddr = net.JoinHostPort(ip.Unmap().String(), "0")
		}
		if proto == "https" {
			host, _, err := net.SplitHostPort(r.Host)
			if err != nil {
				host = r.Host
			}
			r.TLS = &tls.ConnectionState{HandshakeComplete: true, ServerName: host}
		}
		relays[gate][address].ServeHTTP(w, r)
	})
}

// ---------------------------------------------------------------------------
// hi app entrances

func appEntrancesCommand(args []string, stdout io.Writer) error {
	const usage = "usage: hi app entrances <name> [<entrance> on [--dev] | <entrance> off]"
	if len(args) == 0 {
		return usageError{usage}
	}
	config, err := loadApp(args[0])
	if err != nil {
		return err
	}
	switch {
	case len(args) == 1:
		return appEntrancesShow(config, stdout)
	case len(args) >= 3 && args[2] == "on" && (len(args) == 3 || len(args) == 4 && args[3] == "--dev"):
		return appEntranceOn(config, args[1], len(args) == 4, stdout)
	case len(args) == 3 && args[2] == "off":
		return appEntranceOff(config, args[1], stdout)
	}
	return usageError{usage}
}

func appEntrancesShow(config appConfig, stdout io.Writer) error {
	fmt.Fprintf(stdout, "%s  each address on the app's NetBird peer: %s\n", netEntrancePeer, appInternalURL(config.Name, appSlotProduction))
	entrances := loadAppsSettings().Entrances
	var names []string
	for name := range config.Entrances {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		entrance, ok := netEntranceNamed(entrances, name)
		if !ok {
			fmt.Fprintf(stdout, "%s  is gone from the machine (hi app entrances %s %s off)\n", name, config.Name, name)
			continue
		}
		fmt.Fprintf(stdout, "%s  %s\n", name, netEntranceWhere(entrance))
		for _, address := range appEntranceAddresses(config.Entrances[name]) {
			if list := appEntranceNames(config, address); len(list) > 0 {
				fmt.Fprintf(stdout, "      %-11s %s\n", appAddressLabel(address), strings.Join(list, ", "))
			}
		}
	}
	if waits := appDNSWaiting(config.Name); len(waits) > 0 {
		fmt.Fprintf(stdout, "\nIts names wait for their records in %s before they move: hi net dns show %s\n", strings.Join(waits, ", "), waits[0])
	}
	if len(entrances) > len(names) {
		fmt.Fprintf(stdout, "\nThe machine's other entrances: hi net entrance. Put the app on one: hi app entrances %s <entrance> on\n", config.Name)
	}
	return nil
}

func appEntranceOn(config appConfig, name string, dev bool, stdout io.Writer) error {
	if name == netEntrancePeer {
		return errors.New("every app is on its NetBird peer always")
	}
	entrance, ok := netEntranceNamed(loadAppsSettings().Entrances, name)
	if !ok {
		return fmt.Errorf("this machine has no entrance %s (hi net entrance lists them; hi net entrance add makes one)", name)
	}
	use := appEntranceUse{Dev: dev}
	var records []string
	for _, address := range appEntranceAddresses(use) {
		records = append(records, appEntranceNames(config, address)...)
	}
	if len(records) == 0 {
		return fmt.Errorf("an entrance finds an app by its names, and %s has none yet: the machine's domain (hi net domain, then hi app addresses %s domain), or names the IT team keeps (hi app addresses %s names …)", config.Name, config.Name, config.Name)
	}
	if config.Entrances == nil {
		config.Entrances = map[string]appEntranceUse{}
	}
	config.Entrances[name] = use
	if err := saveApp(config); err != nil {
		return err
	}
	what := "production and Stage"
	if dev {
		what = "production, Stage, and the dev page"
	}
	fmt.Fprintf(stdout, "%s's %s are on entrance %s within a minute.\n", config.Name, what, name)
	if entrance.tls() == netEntranceTLSDomain {
		if domain, ok := loadHiDomain(); ok {
			for _, record := range records {
				if !strings.HasSuffix(record, "."+domain.Domain) {
					fmt.Fprintf(stdout, "The entrance's certificate is for *.%s; %s isn't under it, so browsers refuse it there.\n", domain.Domain, record)
				}
			}
		}
	}
	appEntranceRecords(entrance, records, stdout)
	if entrance.gate() == netEntranceGateSignIn && appUsersRuleFor(config, appSlotProduction) == nil {
		fmt.Fprintf(stdout, "The app has no sign-in of its own (hi app users), so through %s the members of the Slack workspace sign in.\n", name)
	}
	return nil
}

// appEntranceRecords says what the names must lead to, for the devices
// that are to use the entrance.
func appEntranceRecords(entrance netEntrance, names []string, stdout io.Writer) {
	// DNS views that lead to the entrance keep the names (net_dns.go).
	if _, ok := loadHiDomain(); ok && entrance.tls() == netEntranceTLSDomain {
		said := false
		for _, view := range netDNSViewsOf(loadAppsSettings(), true) {
			if view.Points != entrance.Name {
				continue
			}
			who := "hi writes the names there"
			if view.Keep == netDNSKeepHand {
				who = "an admin adds the names there"
			}
			fmt.Fprintf(stdout, "View %s leads to the entrance: %s (hi net dns show %s).\n", view.Name, who, view.Name)
			said = true
		}
		if said {
			return
		}
	}
	target := "this machine's address on that network"
	if address, err := netEntranceAddress(entrance.Listen); err == nil {
		if host, _, err := net.SplitHostPort(address); err == nil {
			if ip, err := netip.ParseAddr(host); err == nil && !ip.IsUnspecified() {
				target = ip.String()
			}
		}
	}
	if entrance.tls() == netEntranceTLSNone {
		fmt.Fprintf(stdout, "Your proxy sends these names to %s:%d, plain http, and the names lead to the proxy:\n", target, entrance.port())
	} else {
		fmt.Fprintln(stdout, "The devices that use the entrance must find these names at it, in the DNS they ask:")
	}
	width := 0
	for _, name := range names {
		width = max(width, len(name))
	}
	for _, name := range names {
		if entrance.tls() == netEntranceTLSNone {
			fmt.Fprintf(stdout, "  %s\n", name)
		} else {
			fmt.Fprintf(stdout, "  %-*s  A  %s\n", width, name, target)
		}
	}
	if entrance.tls() == netEntranceTLSNone {
		fmt.Fprintln(stdout, "Ask your IT team to set up the proxy.")
		return
	}
	fmt.Fprintln(stdout, "Put these in the DNS the office's devices ask (ask your IT team), or let hi keep them in a DNS view: hi net dns help")
}

func appEntranceOff(config appConfig, name string, stdout io.Writer) error {
	if _, on := config.Entrances[name]; !on {
		fmt.Fprintf(stdout, "%s isn't on entrance %s.\n", config.Name, name)
		return nil
	}
	delete(config.Entrances, name)
	if len(config.Entrances) == 0 {
		config.Entrances = nil
	}
	if err := saveApp(config); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s is off entrance %s within a minute; it stays on its NetBird peer. Take its names off the DNS that led there.\n", config.Name, name)
	return nil
}
