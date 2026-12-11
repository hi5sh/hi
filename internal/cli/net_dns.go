package cli

// hi net dns: DNS views (docs/specs/approved/hi_net_entrances.md). The
// apps' names are the same everywhere; a view is one place their records
// are kept, and the entrance they lead to there. The machine's domain
// (hi net domain) is the view "public", pointing at each app's NetBird
// peer, until an admin says otherwise. A view hi writes (--domain,
// --provider) gets its records from each app's service (app_dns.go); a
// view kept by hand (--by-hand), such as a NetBird DNS zone, gets them
// from an admin: hi says which, and sees them with --check-with, or takes
// the admin's word (hi net dns done).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/netip"
	"os/exec"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

const (
	netDNSKeepDomain   = "domain"   // hi net domain's zone and provider
	netDNSKeepProvider = "provider" // another provider, with a key of its own
	netDNSKeepHand     = "hand"     // an admin adds the records

	// netDNSPublic is the view the machine's domain is, until an admin
	// adds one of their own with --domain.
	netDNSPublic = "public"
	// netDNSCheckNetBird is NetBird's resolver on this machine.
	netDNSCheckNetBird = "netbird"
)

// netDNSView is one DNS view, in the apps' settings.json. The provider's
// settings of a --provider view are in the vault (netDNSViewSecret).
type netDNSView struct {
	Name string `json:"name"`
	Keep string `json:"keep"`
	// Kind is the provider of a --provider view.
	Kind string `json:"kind,omitempty"`
	// Zone is the zone the records are in: the provider's, or the NetBird
	// zone an admin keeps; the machine domain's zone when "".
	Zone string `json:"zone,omitempty"`
	// NetBird says a view kept by hand is a NetBird DNS zone, so hi gives
	// the records in the words of NetBird's dashboard.
	NetBird bool `json:"netbird,omitempty"`
	// CheckWith is a DNS server that answers as the view does: "netbird",
	// or host[:port].
	CheckWith string `json:"check_with,omitempty"`
	// Points is the entrance the records lead to; "" is each app's peer.
	Points string `json:"points,omitempty"`
	// Done are the records of a view kept by hand that an admin said are
	// there (hi net dns done), each "name ip".
	Done []string `json:"done,omitempty"`
}

func (v netDNSView) points() string { return firstNonEmpty(v.Points, netEntrancePeer) }

func (v netDNSView) zone(domain hiDomain) string { return firstNonEmpty(v.Zone, domain.Zone) }

// kept says where the view's records are kept, for people.
func (v netDNSView) kept(domain hiDomain) string {
	switch {
	case v.Keep == netDNSKeepDomain:
		return fmt.Sprintf("hi writes them: zone %s at %s (hi net domain)", domain.Zone, domain.Provider)
	case v.Keep == netDNSKeepProvider:
		return fmt.Sprintf("hi writes them: zone %s at %s", v.zone(domain), v.Kind)
	case v.NetBird:
		return fmt.Sprintf("by hand, in NetBird's DNS zone %s", v.zone(domain))
	}
	return fmt.Sprintf("by hand, zone %s", v.zone(domain))
}

// netDNSViewsOf are the machine's views: the ones in settings, and
// "public" for the machine's domain while no view is.
func netDNSViewsOf(settings appsSettings, hasDomain bool) []netDNSView {
	views := slices.Clone(settings.DNSViews)
	if hasDomain && !slices.ContainsFunc(views, func(v netDNSView) bool { return v.Keep == netDNSKeepDomain }) {
		views = append([]netDNSView{{Name: netDNSPublic, Keep: netDNSKeepDomain}}, views...)
	}
	return views
}

func netDNSViewNamed(views []netDNSView, name string) (netDNSView, bool) {
	for _, view := range views {
		if view.Name == name {
			return view, true
		}
	}
	return netDNSView{}, false
}

// netDNSRecord is one name, at the address it leads to.
type netDNSRecord struct {
	Name    string
	Address string // the app's address: production, preview, or dev
	IP      netip.Addr
}

// netDNSEntranceIP is the address an entrance's records lead to.
func netDNSEntranceIP(entrance netEntrance) (netip.Addr, error) {
	if entrance.tls() == netEntranceTLSNone {
		return netip.Addr{}, fmt.Errorf("entrance %s is behind a proxy (--tls none): the names lead to the proxy, which your IT team's DNS keeps", entrance.Name)
	}
	address, err := netEntranceAddress(entrance.Listen)
	if err != nil {
		return netip.Addr{}, err
	}
	host, _, _ := net.SplitHostPort(address)
	ip, err := netip.ParseAddr(host)
	if err != nil || ip.IsUnspecified() {
		return netip.Addr{}, fmt.Errorf("entrance %s listens on %s, not on one address a record can lead to", entrance.Name, address)
	}
	return ip.Unmap(), nil
}

// netDNSTargets are the records a view wants for an app on the machine's
// domain: every name at the app's peer, for a view that points at peer;
// for one that points at an entrance, the names of the addresses the app
// has on that entrance, at the entrance's address. The rest have no record
// there, but in the machine domain's view, where they lead to the peer, as
// before views: people on the VPN whose devices don't ask NetBird's DNS
// still find them.
func netDNSTargets(view netDNSView, config appConfig, domain hiDomain, peer netip.Addr, entrances []netEntrance) ([]netDNSRecord, error) {
	at := map[string]netip.Addr{}
	if view.points() == netEntrancePeer || view.Keep == netDNSKeepDomain {
		if !peer.IsValid() {
			return nil, errors.New("the app's NetBird peer has no address yet")
		}
		for _, address := range appHTTPSAddresses {
			at[address] = peer
		}
	}
	if view.points() != netEntrancePeer {
		entrance, ok := netEntranceNamed(entrances, view.points())
		if !ok {
			return nil, fmt.Errorf("view %s points at entrance %s, which the machine no longer has", view.Name, view.points())
		}
		ip, err := netDNSEntranceIP(entrance)
		if err != nil {
			return nil, err
		}
		if use, on := config.Entrances[entrance.Name]; on {
			for _, address := range appEntranceAddresses(use) {
				at[address] = ip
			}
		}
	}
	var records []netDNSRecord
	for _, address := range appHTTPSAddresses {
		if ip, ok := at[address]; ok {
			for _, name := range domain.addressNames(config.Name, address) {
				records = append(records, netDNSRecord{Name: name, Address: address, IP: ip})
			}
		}
	}
	return records, nil
}

// netDNSViewProvider is where a view hi writes keeps its records: the
// zone, as a hiDomain with the machine's names, and its provider.
func netDNSViewProvider(view netDNSView, machine hiDomain) (hiDomain, hiDNSProvider, error) {
	if view.Keep == netDNSKeepDomain {
		dns, err := machine.provider()
		return machine, dns, err
	}
	var kept hiDomain
	data, err := readSecretFile(netDNSViewSecret(view.Name))
	if err != nil || json.Unmarshal(data, &kept) != nil {
		return hiDomain{}, nil, fmt.Errorf("view %s has no provider settings: hi net dns add %s --provider %s again", view.Name, view.Name, view.Kind)
	}
	kept.Domain = machine.Domain
	dns, err := kept.provider()
	return kept, dns, err
}

// ---------------------------------------------------------------------------
// asking a view

// netDNSNetBirdResolver is NetBird's resolver on this machine: the DNS
// server systemd-resolved has for NetBird's interface, or the interface's
// own address; tests replace it.
var netDNSNetBirdResolver = func() (string, error) {
	netbird := netip.MustParsePrefix("100.64.0.0/10")
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", err
	}
	for _, iface := range ifaces {
		addrs, _ := iface.Addrs()
		for _, addr := range addrs {
			prefix, err := netip.ParsePrefix(addr.String())
			if err != nil || !netbird.Contains(prefix.Addr()) {
				continue
			}
			if out, err := exec.Command("resolvectl", "dns", iface.Name).Output(); err == nil {
				for _, field := range strings.Fields(string(out)) {
					if ip, err := netip.ParseAddr(field); err == nil {
						return netip.AddrPortFrom(ip, 53).String(), nil
					}
				}
			}
			return netip.AddrPortFrom(prefix.Addr(), 53).String(), nil
		}
	}
	return "", errors.New("this machine isn't on NetBird itself: no interface has a NetBird address. Use hi net dns done <view> once the records are there")
}

// netDNSServer is the DNS server a view is checked with.
func netDNSServer(checkWith string) (string, error) {
	if checkWith == netDNSCheckNetBird {
		return netDNSNetBirdResolver()
	}
	if _, _, err := net.SplitHostPort(checkWith); err == nil {
		return checkWith, nil
	}
	return net.JoinHostPort(checkWith, "53"), nil
}

// errNetDNSNotOwn is an answer the server passed on from elsewhere, such
// as NetBird's resolver giving public DNS's answer for a name its zones
// don't have, or a zone this machine's peer doesn't get.
var errNetDNSNotOwn = errors.New("not the view's own answer: the server passed it on from elsewhere")

// netDNSLookup asks one DNS server for a name's IPv4 addresses, never the
// machine's own resolver, and takes only an answer the server gives from
// its own zone (authoritative): one it passed on from public DNS says
// nothing of the view. Tests replace it.
var netDNSLookup = func(ctx context.Context, server, name string) ([]netip.Addr, error) {
	question, err := dnsmessage.NewName(strings.TrimSuffix(name, ".") + ".")
	if err != nil {
		return nil, err
	}
	id := uint16(rand.Uint32())
	query := dnsmessage.Message{Header: dnsmessage.Header{ID: id, RecursionDesired: true},
		Questions: []dnsmessage.Question{{Name: question, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}}}
	packed, err := query.Pack()
	if err != nil {
		return nil, err
	}
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "udp", server)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write(packed); err != nil {
		return nil, err
	}
	buf := make([]byte, 4096)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			return nil, err
		}
		var reply dnsmessage.Message
		if reply.Unpack(buf[:n]) != nil || reply.Header.ID != id {
			continue
		}
		if !reply.Header.Authoritative {
			return nil, errNetDNSNotOwn
		}
		var ips []netip.Addr
		for _, answer := range reply.Answers {
			if a, ok := answer.Body.(*dnsmessage.AResource); ok {
				ips = append(ips, netip.AddrFrom4(a.A))
			}
		}
		return ips, nil
	}
}

// netDNSChecker answers whether a view kept by hand has a record: an
// admin said so, or its --check-with server answers with it.
type netDNSChecker struct {
	ctx     context.Context
	servers map[string]string
	errs    map[string]error
}

func newNetDNSChecker(ctx context.Context) *netDNSChecker {
	return &netDNSChecker{ctx: ctx, servers: map[string]string{}, errs: map[string]error{}}
}

func (c *netDNSChecker) server(view netDNSView) (string, error) {
	if server, ok := c.servers[view.CheckWith]; ok {
		return server, c.errs[view.CheckWith]
	}
	server, err := netDNSServer(view.CheckWith)
	c.servers[view.CheckWith], c.errs[view.CheckWith] = server, err
	return server, err
}

// answers is what the view's server gives for a name now.
func (c *netDNSChecker) answers(view netDNSView, name string) ([]netip.Addr, error) {
	server, err := c.server(view)
	if err != nil {
		return nil, err
	}
	return netDNSLookup(c.ctx, server, name)
}

func (c *netDNSChecker) has(view netDNSView, record netDNSRecord) bool {
	if slices.Contains(view.Done, record.Name+" "+record.IP.String()) {
		return true
	}
	if view.CheckWith == "" {
		return false
	}
	ips, err := c.answers(view, record.Name)
	return err == nil && slices.Contains(ips, record.IP)
}

// ---------------------------------------------------------------------------
// hi net dns

func printNetDNSUsage(w io.Writer) {
	fmt.Fprint(w, `usage:
  hi net dns                       the machine's DNS views: where the apps' names are kept, and
                                   where they lead there
  hi net dns add <view> --domain   the zone of hi net domain, at its provider
  hi net dns add <view> --provider <kind> [--zone <zone>] [--key-file <file>] [--project <id>]
                                   another DNS server hi writes to, such as the office's;
                                   hi asks for its token
  hi net dns add <view> --by-hand [--netbird] [--zone <zone>] [--check-with netbird|<server>]
                                   records an admin adds: hi says which. --netbird: in a NetBird
                                   DNS zone. --check-with: a DNS server that answers as the view
                                   does, so hi sees them (netbird: NetBird's resolver here)
  hi net dns point <view> <entrance>   where its records lead: peer (each app's NetBird address)
                                   or one of the machine's entrances (hi net entrance)
  hi net dns show <view>           its records, and whether each is there
  hi net dns done <view> [<app>...]
                                   a view kept by hand has its records now: all of them, or
                                   only these apps' records
  hi net dns rm <view>
Before a name moves away from an app's peer in one view, hi waits until every view that still
leads it to the peer has its record.
`)
}

func runNetDNS(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "list" || args[0] == "ls" {
		return netDNSList(stdout)
	}
	switch args[0] {
	case "help", "-h", "--help":
		printNetDNSUsage(stdout)
		return nil
	case "add":
		return netDNSAdd(args[1:], stdin, stdout)
	case "point":
		if len(args) != 3 {
			return usageError{"usage: hi net dns point <view> <entrance>"}
		}
		return netDNSPoint(args[1], args[2], stdout)
	case "show":
		if len(args) != 2 {
			return usageError{"usage: hi net dns show <view>"}
		}
		return netDNSShow(args[1], stdout)
	case "done":
		if len(args) < 2 {
			return usageError{"usage: hi net dns done <view> [<app>...]"}
		}
		return netDNSDone(args[1], args[2:], stdout)
	case "rm", "remove":
		if len(args) != 2 {
			return usageError{"usage: hi net dns rm <view>"}
		}
		return netDNSRemove(args[1], stdout)
	}
	printNetDNSUsage(stderr)
	return usageError{"hi net dns: unknown command " + args[0]}
}

// netDNSNeedsDomain is the machine's domain: views are about its names.
func netDNSNeedsDomain() (hiDomain, error) {
	domain, ok := loadHiDomain()
	if !ok {
		return hiDomain{}, errors.New("DNS views keep the names of the machine's domain: hi net domain <domain> --dns <provider> first")
	}
	return domain, nil
}

func netDNSList(stdout io.Writer) error {
	domain, ok := loadHiDomain()
	if !ok {
		fmt.Fprintln(stdout, "The machine has no domain (hi net domain), so hi keeps no DNS records. The apps are on their NetBird names.")
		return nil
	}
	views := netDNSViewsOf(loadAppsSettings(), true)
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "VIEW\tRECORDS\tLEAD TO\tCHECKED")
	for _, view := range views {
		checked := "-"
		switch {
		case view.Keep != netDNSKeepHand:
			checked = "hi reads them back"
		case view.CheckWith == netDNSCheckNetBird:
			checked = "with NetBird's resolver"
		case view.CheckWith != "":
			checked = "with " + view.CheckWith
		default:
			checked = "hi net dns done"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", view.Name, view.kept(domain), view.points(), checked)
	}
	tw.Flush()
	for _, app := range machineAppNames() {
		if waits := appDNSWaiting(app); len(waits) > 0 {
			fmt.Fprintf(stdout, "%s waits for its records in %s (hi net dns show %s).\n", app, strings.Join(waits, ", "), waits[0])
		}
	}
	fmt.Fprintln(stdout, "Add a view: hi net dns add <view> --by-hand --netbird --check-with netbird (hi net dns help)")
	return nil
}

func netDNSAdd(args []string, stdin io.Reader, stdout io.Writer) error {
	const usage = "usage: hi net dns add <view> --domain | --provider <kind> [--zone <zone>] [--key-file <file>] | --by-hand [--netbird] [--zone <zone>] [--check-with netbird|<server>]"
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return usageError{usage}
	}
	view := netDNSView{Name: args[0]}
	if !netEntranceNamePattern.MatchString(view.Name) {
		return fmt.Errorf("a view's name is lowercase letters, digits, and dashes, such as vpn or office, not %q", view.Name)
	}
	var keyFile, project string
	keeps := 0
	keep := func(how string) {
		view.Keep = how
		keeps++
	}
	for i := 1; i < len(args); i++ {
		value := func() (string, error) {
			if i+1 >= len(args) {
				return "", usageError{usage}
			}
			i++
			return strings.TrimSpace(args[i]), nil
		}
		var err error
		switch args[i] {
		case "--domain":
			keep(netDNSKeepDomain)
		case "--provider":
			keep(netDNSKeepProvider)
			view.Kind, err = value()
			view.Kind = strings.ToLower(view.Kind)
		case "--by-hand":
			keep(netDNSKeepHand)
		case "--netbird":
			view.NetBird = true
		case "--zone":
			view.Zone, err = value()
			view.Zone = strings.ToLower(strings.TrimSuffix(view.Zone, "."))
		case "--check-with":
			view.CheckWith, err = value()
		case "--key-file":
			keyFile, err = value()
		case "--project":
			project, err = value()
		default:
			return usageError{usage}
		}
		if err != nil {
			return err
		}
	}
	switch {
	case keeps != 1:
		return errors.New("say where the view's records are kept: one of --domain, --provider <kind>, or --by-hand")
	case (view.NetBird || view.CheckWith != "") && view.Keep != netDNSKeepHand:
		return errors.New("--netbird and --check-with are for a view kept by hand (--by-hand)")
	case view.Keep == netDNSKeepDomain && view.Zone != "":
		return errors.New("--domain is hi net domain's zone; --zone is for --provider and --by-hand")
	case (keyFile != "" || project != "") && view.Keep != netDNSKeepProvider:
		return errors.New("--key-file and --project are for --provider")
	}
	domain, err := netDNSNeedsDomain()
	if err != nil {
		return err
	}
	if view.Zone != "" && domain.Domain != view.Zone && !strings.HasSuffix(domain.Domain, "."+view.Zone) {
		return fmt.Errorf("the apps' names are under %s, which isn't in the zone %s", domain.Domain, view.Zone)
	}
	if view.CheckWith != "" && view.CheckWith != netDNSCheckNetBird {
		host := view.CheckWith
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if _, err := netip.ParseAddr(host); err != nil {
			return fmt.Errorf("--check-with is netbird or a DNS server's address, such as 10.0.0.2, not %q", view.CheckWith)
		}
	}
	settings := loadAppsSettings()
	views := netDNSViewsOf(settings, true)
	if old, ok := netDNSViewNamed(views, view.Name); ok {
		view.Points = old.Points
		if old.Keep == view.Keep && old.Zone == view.Zone {
			view.Done = old.Done
		}
	}
	if view.Keep == netDNSKeepDomain {
		for _, other := range settings.DNSViews {
			if other.Keep == netDNSKeepDomain && other.Name != view.Name {
				return fmt.Errorf("view %s is the machine domain's already", other.Name)
			}
		}
	}
	if view.Keep == netDNSKeepProvider {
		kept := hiDomain{Domain: domain.Domain, Zone: view.zone(domain), Provider: view.Kind, Set: time.Now().UTC()}
		if _, test := hiTestDNSKinds[view.Kind]; !test {
			if kept.Settings, err = hiDNSAskSettings(view.Kind, keyFile, project, stdin, stdout); err != nil {
				return err
			}
		}
		dns, err := kept.provider()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := dns.GetRecords(ctx, kept.Zone+"."); err != nil {
			return fmt.Errorf("%s didn't let hi read the zone %s: %w", view.Kind, kept.Zone, err)
		}
		data, _ := json.MarshalIndent(kept, "", "  ")
		if err := writeSecretFile(netDNSViewSecret(view.Name), append(data, '\n'), 0o600); err != nil {
			return err
		}
	}
	// The implicit public view is no more once another is the domain's.
	var kept []netDNSView
	replaced := false
	for _, other := range settings.DNSViews {
		if other.Name == view.Name {
			kept, replaced = append(kept, view), true
			continue
		}
		kept = append(kept, other)
	}
	if !replaced {
		kept = append(kept, view)
	}
	settings.DNSViews = kept
	if err := saveAppsSettings(settings); err != nil {
		return err
	}
	verb := "is"
	if replaced {
		verb = "now is"
	}
	fmt.Fprintf(stdout, "View %s %s %s, leading to %s.\n", view.Name, verb, view.kept(domain), view.points())
	switch view.Keep {
	case netDNSKeepHand:
		fmt.Fprintf(stdout, "Its records: hi net dns show %s. ", view.Name)
		if view.CheckWith == "" {
			fmt.Fprintf(stdout, "Once they are there, run hi net dns done %s.\n", view.Name)
		} else {
			fmt.Fprintln(stdout, "hi sees them once they are there.")
		}
	default:
		fmt.Fprintln(stdout, "Each app's service writes its records within a minute.")
	}
	fmt.Fprintf(stdout, "Lead it to an entrance: hi net dns point %s <entrance>\n", view.Name)
	return nil
}

func netDNSPoint(name, to string, stdout io.Writer) error {
	if _, err := netDNSNeedsDomain(); err != nil {
		return err
	}
	settings := loadAppsSettings()
	views := netDNSViewsOf(settings, true)
	view, ok := netDNSViewNamed(views, name)
	if !ok {
		return fmt.Errorf("the machine has no view %s (hi net dns lists them)", name)
	}
	if to != netEntrancePeer {
		entrance, ok := netEntranceNamed(settings.Entrances, to)
		if !ok {
			return fmt.Errorf("the machine has no entrance %s (hi net entrance lists them)", to)
		}
		if _, err := netDNSEntranceIP(entrance); err != nil {
			return err
		}
		view.Points = to
	} else {
		view.Points = ""
	}
	// The implicit view becomes a setting of its own.
	if !slices.ContainsFunc(settings.DNSViews, func(v netDNSView) bool { return v.Name == name }) {
		settings.DNSViews = append([]netDNSView{view}, settings.DNSViews...)
	} else {
		for i := range settings.DNSViews {
			if settings.DNSViews[i].Name == name {
				settings.DNSViews[i] = view
			}
		}
	}
	if err := saveAppsSettings(settings); err != nil {
		return err
	}
	if to == netEntrancePeer {
		fmt.Fprintf(stdout, "In view %s, every app's names lead to its NetBird peer within a minute.\n", name)
		if view.Keep == netDNSKeepHand {
			fmt.Fprintf(stdout, "Change the records: hi net dns show %s\n", name)
		}
		return nil
	}
	var on []string
	for _, app := range machineAppNames() {
		if config, err := loadApp(app); err == nil && config.Addresses == "" {
			if _, yes := config.Entrances[to]; yes {
				on = append(on, app)
			}
		}
	}
	others := "The other apps have no record in " + name + "."
	if view.Keep == netDNSKeepDomain {
		others = "The other apps' names, and the dev pages not on " + to + ", still lead to their NetBird peers."
	}
	fmt.Fprintf(stdout, "In view %s, the names of the apps on entrance %s lead to it (%s). %s\n", name, to, firstNonEmpty(strings.Join(on, ", "), "none yet: hi app entrances <app> "+to+" on"), others)
	var toPeer []string
	for _, other := range views {
		if other.Name != name && other.points() == netEntrancePeer {
			toPeer = append(toPeer, other.Name)
		}
	}
	if len(toPeer) == 0 {
		fmt.Fprintf(stdout, "No other view leads to the apps' NetBird peers, so people on the VPN who ask %s's DNS go to %s too, which they may not reach from elsewhere. Add one first: hi net dns add vpn --by-hand --netbird --check-with netbird\n", name, to)
	} else {
		fmt.Fprintf(stdout, "Each name moves once %s has its record at the app's peer: hi net dns show %s\n", strings.Join(toPeer, " and "), toPeer[0])
	}
	if view.Keep == netDNSKeepHand {
		fmt.Fprintf(stdout, "Change the records: hi net dns show %s\n", name)
	}
	return nil
}

// netDNSWant is a view's records for each of the machine's apps, with
// what keeps an app out.
type netDNSWant struct {
	App string
	netDNSRecord
}

func netDNSWanted(view netDNSView, domain hiDomain, entrances []netEntrance) ([]netDNSWant, []string) {
	var wants []netDNSWant
	var problems []string
	for _, app := range machineAppNames() {
		config, err := loadApp(app)
		if err != nil || config.Addresses != "" {
			continue
		}
		if !appPeerJoined(app) {
			problems = append(problems, app+": its NetBird peer hasn't joined yet")
			continue
		}
		var peer netip.Addr
		if view.points() == netEntrancePeer || view.Keep == netDNSKeepDomain {
			if peer, err = appPeerIP(app); err != nil {
				problems = append(problems, app+": "+err.Error())
				continue
			}
		}
		records, err := netDNSTargets(view, config, domain, peer, entrances)
		if err != nil {
			problems = append(problems, app+": "+err.Error())
			continue
		}
		for _, record := range records {
			wants = append(wants, netDNSWant{App: app, netDNSRecord: record})
		}
	}
	return wants, problems
}

func netDNSShow(name string, stdout io.Writer) error {
	domain, err := netDNSNeedsDomain()
	if err != nil {
		return err
	}
	settings := loadAppsSettings()
	view, ok := netDNSViewNamed(netDNSViewsOf(settings, true), name)
	if !ok {
		return fmt.Errorf("the machine has no view %s (hi net dns lists them)", name)
	}
	wants, problems := netDNSWanted(view, domain, settings.Entrances)
	fmt.Fprintf(stdout, "View %s: %s, leading to %s.\n", view.Name, view.kept(domain), view.points())
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// What each name has now.
	var now func(record netDNSRecord) string
	switch view.Keep {
	case netDNSKeepHand:
		checker := newNetDNSChecker(ctx)
		if view.CheckWith != "" {
			server, err := checker.server(view)
			if err != nil {
				fmt.Fprintf(stdout, "hi can't check it: %v\n", err)
			} else {
				fmt.Fprintf(stdout, "hi checks it with the DNS server at %s.\n", server)
			}
		}
		now = func(record netDNSRecord) string {
			if slices.Contains(view.Done, record.Name+" "+record.IP.String()) {
				return "there (hi net dns done)"
			}
			if view.CheckWith == "" {
				return "add it"
			}
			ips, err := checker.answers(view, record.Name)
			switch {
			case errors.Is(err, errNetDNSNotOwn) && view.CheckWith == netDNSCheckNetBird:
				return "missing, or this machine's peer doesn't get the zone"
			case errors.Is(err, errNetDNSNotOwn):
				return "missing: the server passes the name on"
			case err != nil || len(ips) == 0:
				return "missing"
			case slices.Contains(ips, record.IP):
				return "there"
			}
			return "leads to " + joinAddrs(ips)
		}
	default:
		kept, dns, err := netDNSViewProvider(view, domain)
		var zone map[string][]string
		if err == nil {
			var names map[string][]netip.Addr
			names, err = netDNSZoneAddresses(ctx, dns, kept)
			zone = map[string][]string{}
			for name, ips := range names {
				zone[name] = []string{joinAddrs(ips)}
			}
		}
		if err != nil {
			fmt.Fprintf(stdout, "hi can't read the zone: %v\n", err)
		}
		now = func(record netDNSRecord) string {
			has, ok := zone[strings.ToLower(kept.recordName(record.Name))]
			switch {
			case zone == nil:
				return "?"
			case !ok:
				return "not yet"
			case has[0] == record.IP.String():
				return "there"
			}
			return "leads to " + has[0]
		}
	}
	if len(wants) == 0 {
		fmt.Fprintln(stdout, "No app has a record in it.")
	} else if view.NetBird {
		fmt.Fprintf(stdout, "In NetBird's dashboard, DNS → Zones → %s (make the zone if there's none), add each record. Send the zone to the groups of the people who use the apps", view.zone(domain))
		if view.CheckWith == netDNSCheckNetBird {
			fmt.Fprint(stdout, ", and to a group with this machine's own peer, so hi sees them")
		}
		fmt.Fprintln(stdout, ".")
		tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "  NAME\tTYPE\tCONTENT\tTTL\tNOW")
		zone := hiDomain{Zone: view.zone(domain)}
		for _, want := range wants {
			fmt.Fprintf(tw, "  %s\tA\t%s\t300\t%s\n", zone.recordName(want.Name), want.IP, now(want.netDNSRecord))
		}
		tw.Flush()
	} else {
		tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "  NAME\tTYPE\tADDRESS\tNOW")
		for _, want := range wants {
			fmt.Fprintf(tw, "  %s\tA\t%s\t%s\n", want.Name, want.IP, now(want.netDNSRecord))
		}
		tw.Flush()
	}
	// Records an admin added that no app wants now.
	var stale []string
	for _, done := range view.Done {
		if !slices.ContainsFunc(wants, func(w netDNSWant) bool { return w.Name+" "+w.IP.String() == done }) {
			stale = append(stale, done)
		}
	}
	if len(stale) > 0 {
		fmt.Fprintf(stdout, "No app needs these any more; remove them: %s\n", strings.Join(stale, ", "))
	}
	for _, problem := range problems {
		fmt.Fprintln(stdout, "Not in it: "+problem)
	}
	for _, app := range machineAppNames() {
		if waits := appDNSWaiting(app); slices.Contains(waits, view.Name) {
			fmt.Fprintf(stdout, "%s waits for its records here before its names move elsewhere.", app)
			if view.Keep == netDNSKeepHand {
				fmt.Fprintf(stdout, " Once they are there: hi net dns done %s %s", view.Name, app)
			}
			fmt.Fprintln(stdout)
		}
	}
	if view.Keep == netDNSKeepHand && view.CheckWith == "" && len(wants) > 0 {
		fmt.Fprintf(stdout, "Once they are there: hi net dns done %s\n", view.Name)
	}
	return nil
}

func joinAddrs(ips []netip.Addr) string {
	var texts []string
	for _, ip := range ips {
		texts = append(texts, ip.String())
	}
	return strings.Join(texts, ", ")
}

// netDNSZoneAddresses are the A records of a zone, by name relative to it.
func netDNSZoneAddresses(ctx context.Context, dns hiDNSProvider, domain hiDomain) (map[string][]netip.Addr, error) {
	zone, err := hiDomainZoneNames(ctx, dns, domain)
	if err != nil {
		return nil, err
	}
	at := map[string][]netip.Addr{}
	for name, rrs := range zone {
		for _, rr := range rrs {
			if ip, err := netip.ParseAddr(rr.Data); rr.Type == "A" && err == nil {
				at[name] = append(at[name], ip)
			}
		}
	}
	return at, nil
}

// netDNSDone takes an admin's word that a view kept by hand has its
// records: all the records hi net dns show lists, or only some apps'.
func netDNSDone(name string, apps []string, stdout io.Writer) error {
	domain, err := netDNSNeedsDomain()
	if err != nil {
		return err
	}
	settings := loadAppsSettings()
	view, ok := netDNSViewNamed(settings.DNSViews, name)
	if !ok || view.Keep != netDNSKeepHand {
		return fmt.Errorf("hi net dns done is for a view kept by hand; %s isn't one (hi net dns lists them)", name)
	}
	wants, problems := netDNSWanted(view, domain, settings.Entrances)
	if len(apps) == 0 {
		view.Done = nil
	} else {
		for _, app := range apps {
			if !slices.Contains(machineAppNames(), app) {
				return fmt.Errorf("the machine has no app %s", app)
			}
			for _, problem := range problems {
				if strings.HasPrefix(problem, app+": ") {
					return errors.New(problem)
				}
			}
		}
		// The apps' names leave the list, whatever they led to, and
		// come back with what they lead to now.
		var names []string
		for _, want := range wants {
			if slices.Contains(apps, want.App) {
				names = append(names, want.Name)
			}
		}
		view.Done = slices.DeleteFunc(view.Done, func(done string) bool {
			name, _, _ := strings.Cut(done, " ")
			return slices.Contains(names, name)
		})
		wants = slices.DeleteFunc(wants, func(want netDNSWant) bool { return !slices.Contains(apps, want.App) })
		problems = nil
	}
	for _, want := range wants {
		view.Done = append(view.Done, want.Name+" "+want.IP.String())
	}
	for i := range settings.DNSViews {
		if settings.DNSViews[i].Name == name {
			settings.DNSViews[i] = view
		}
	}
	if err := saveAppsSettings(settings); err != nil {
		return err
	}
	if len(apps) == 0 {
		fmt.Fprintf(stdout, "View %s has its %d records, as hi net dns show %s listed them. Names waiting for them move within a minute.\n", name, len(view.Done), name)
	} else {
		fmt.Fprintf(stdout, "View %s has the %d records of %s, as hi net dns show %s listed them. Names waiting for them move within a minute.\n", name, len(wants), strings.Join(apps, ", "), name)
	}
	for _, problem := range problems {
		fmt.Fprintln(stdout, "Not in it yet: "+problem)
	}
	return nil
}

func netDNSRemove(name string, stdout io.Writer) error {
	settings := loadAppsSettings()
	view, ok := netDNSViewNamed(settings.DNSViews, name)
	if !ok {
		if name == netDNSPublic {
			return errors.New("public is the machine's domain; hi net domain --unset ends it")
		}
		return fmt.Errorf("the machine has no view %s (hi net dns lists them)", name)
	}
	if view.Keep == netDNSKeepProvider {
		// The records this machine wrote there go with it.
		if domain, ok := loadHiDomain(); ok {
			if kept, dns, err := netDNSViewProvider(view, domain); err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				defer cancel()
				for _, app := range machineAppNames() {
					var record appHTTPSRecord
					file := appDNSRecordFile(app, view)
					if !readJSONFile(file, &record) {
						continue
					}
					records := record.records()
					for _, name := range sortedKeys(records) {
						ip, _ := netip.ParseAddr(records[name])
						if err := hiDomainDrop(ctx, dns, kept, []string{name}, ip, appHTTPSTTL); err != nil {
							fmt.Fprintf(stdout, "hi couldn't remove %s from %s: %v\n", name, kept.Zone, err)
						}
					}
				}
			}
		}
		removeSecretFile(netDNSViewSecret(name))
	}
	settings.DNSViews = slices.DeleteFunc(settings.DNSViews, func(v netDNSView) bool { return v.Name == name })
	if err := saveAppsSettings(settings); err != nil {
		return err
	}
	switch view.Keep {
	case netDNSKeepHand:
		fmt.Fprintf(stdout, "View %s is gone from hi. Its records stay where an admin added them, until they remove them.\n", name)
	case netDNSKeepDomain:
		fmt.Fprintf(stdout, "View %s is gone; the machine's domain is the view public again, leading to each app's peer within a minute.\n", name)
	default:
		fmt.Fprintf(stdout, "View %s is gone, with the records hi wrote there.\n", name)
	}
	return nil
}

// netDNSPointsAt are the views that lead to an entrance.
func netDNSPointsAt(entrance string) []string {
	var views []string
	for _, view := range loadAppsSettings().DNSViews {
		if view.Points == entrance {
			views = append(views, view.Name)
		}
	}
	return views
}
