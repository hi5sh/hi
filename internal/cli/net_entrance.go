package cli

// hi net entrance: more than one way into the machine's apps
// (docs/specs/approved/hi_net_entrances.md). Each app is on its own
// NetBird peer, the entrance "peer", which is always there. An entrance is
// a listener on an address of the machine's own beside it: people on the
// office network reach the apps without the VPN. One user service,
// hi-entrance.service, answers for all of the machine's entrances
// (net_entrance_serve.go): it ends TLS with the domain's certificate,
// finds the app by the name asked for, and passes the request to a socket
// of the app's service that only it reaches (app_entrance.go). The app's
// service lets it in through the relays it already has, with the
// entrance's gate.

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
)

const (
	netEntranceUnit = "hi-entrance.service"
	// netEntrancePeer is each app's NetBird peer, as before entrances.
	netEntrancePeer = "peer"

	netEntranceTLSDomain = "domain" // the machine domain's certificate
	netEntranceTLSNone   = "none"   // plain http, behind a proxy that ends TLS

	netEntranceGateSignIn = "signin" // sign-in always, whatever the app's own setting
	netEntranceGateApp    = "app"    // the app's own setting, from named networks only
)

var netEntranceNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)

// netEntrance is one entrance, in the apps' settings.json.
type netEntrance struct {
	Name   string `json:"name"`
	Listen string `json:"listen"` // ip:port, or interface:port
	TLS    string `json:"tls,omitempty"`
	// HTTPS says a proxy in front ends TLS (--tls none), so links say https.
	HTTPS bool     `json:"https,omitempty"`
	Gate  string   `json:"gate,omitempty"`
	Allow []string `json:"allow,omitempty"` // blocks that may connect; none is any
	// TrustProxy are the addresses whose X-Forwarded-For and
	// X-Forwarded-Proto the entrance believes.
	TrustProxy []string `json:"trust_proxy,omitempty"`
}

func (e netEntrance) tls() string { return firstNonEmpty(e.TLS, netEntranceTLSDomain) }

// gate is the entrance's gate; one hi doesn't know asks for a sign-in.
func (e netEntrance) gate() string {
	if e.Gate == netEntranceGateApp {
		return netEntranceGateApp
	}
	return netEntranceGateSignIn
}

// port is the port it listens on.
func (e netEntrance) port() int {
	_, port, _ := net.SplitHostPort(e.Listen)
	n, _ := strconv.Atoi(port)
	return n
}

// netEntranceNamed is an entrance of the machine's, by name.
func netEntranceNamed(entrances []netEntrance, name string) (netEntrance, bool) {
	for _, entrance := range entrances {
		if entrance.Name == name {
			return entrance, true
		}
	}
	return netEntrance{}, false
}

// netEntrancesNow are the machine's entrances, read again only when
// settings.json changed: the apps' relays ask for each request.
func netEntrancesNow() []netEntrance {
	info, err := os.Stat(appsSettingsPath())
	netEntrancesCache.mu.Lock()
	defer netEntrancesCache.mu.Unlock()
	if err != nil {
		netEntrancesCache.entrances, netEntrancesCache.path = nil, ""
		return nil
	}
	path := appsSettingsPath()
	if path != netEntrancesCache.path || !info.ModTime().Equal(netEntrancesCache.modified) || info.Size() != netEntrancesCache.size {
		netEntrancesCache.entrances = loadAppsSettings().Entrances
		netEntrancesCache.path, netEntrancesCache.modified, netEntrancesCache.size = path, info.ModTime(), info.Size()
	}
	return netEntrancesCache.entrances
}

var netEntrancesCache struct {
	mu        sync.Mutex
	path      string
	modified  time.Time
	size      int64
	entrances []netEntrance
}

// ---------------------------------------------------------------------------
// where an entrance listens

// netEntranceInterfaceAddr is an interface's first IPv4 address; tests
// replace it.
var netEntranceInterfaceAddr = func(name string) (netip.Addr, error) {
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return netip.Addr{}, err
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return netip.Addr{}, err
	}
	for _, addr := range addrs {
		if prefix, err := netip.ParsePrefix(addr.String()); err == nil && prefix.Addr().Is4() && !prefix.Addr().IsLinkLocalUnicast() {
			return prefix.Addr(), nil
		}
	}
	return netip.Addr{}, fmt.Errorf("%s has no IPv4 address", name)
}

// netEntranceLocalAddrs are the machine's own addresses; tests replace it.
var netEntranceLocalAddrs = func() ([]netip.Addr, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	var local []netip.Addr
	for _, addr := range addrs {
		if prefix, err := netip.ParsePrefix(addr.String()); err == nil {
			local = append(local, prefix.Addr().Unmap())
		}
	}
	return local, nil
}

// netEntranceUnprivilegedStart is the lowest port a user other than root
// may listen on; tests replace it.
var netEntranceUnprivilegedStart = func() int {
	data, err := os.ReadFile("/proc/sys/net/ipv4/ip_unprivileged_port_start")
	if err != nil {
		return 1024
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 1024
	}
	return n
}

// netEntranceAddress is where an entrance listens now: its address, or
// its interface's address.
func netEntranceAddress(listen string) (string, error) {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", fmt.Errorf("--listen takes an address and a port, such as 10.0.0.10:443 or eth0:443, not %q", listen)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("%q isn't a port", port)
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return net.JoinHostPort(ip.Unmap().String(), port), nil
	}
	ip, err := netEntranceInterfaceAddr(host)
	if err != nil {
		return "", fmt.Errorf("%q is neither an address nor one of this machine's network interfaces: %v", host, err)
	}
	return net.JoinHostPort(ip.String(), port), nil
}

// netEntranceCheckListen says what keeps an entrance from listening on
// this machine: an address that isn't the machine's, or a port its users
// may not take.
func netEntranceCheckListen(listen string) error {
	address, err := netEntranceAddress(listen)
	if err != nil {
		return err
	}
	host, port, _ := net.SplitHostPort(address)
	ip, _ := netip.ParseAddr(host)
	if !ip.IsUnspecified() {
		local, err := netEntranceLocalAddrs()
		if err == nil && !slices.Contains(local, ip) {
			var list []string
			for _, addr := range local {
				if addr.Is4() && !addr.IsLoopback() {
					list = append(list, addr.String())
				}
			}
			return fmt.Errorf("%s isn't one of this machine's addresses (%s)", ip, strings.Join(list, ", "))
		}
	}
	n, _ := strconv.Atoi(port)
	if start := netEntranceUnprivilegedStart(); n < start && os.Geteuid() != 0 {
		return fmt.Errorf(`hi can't listen on port %d: this machine lets users other than root listen only from port %d up.
An admin runs this once (if you don't run hi on the machine yourself, ask your IT team):
  echo 'net.ipv4.ip_unprivileged_port_start=%d' | sudo tee /etc/sysctl.d/60-hi-ports.conf
  sudo sysctl --system
It lets every user of the machine listen from port %d up. Or listen on a port from %d up, such as 8443,
and ask your IT team to forward port %d to it`, n, start, n, n, start, n)
	}
	return nil
}

// ---------------------------------------------------------------------------
// hi net entrance

func printNetEntranceUsage(w io.Writer) {
	fmt.Fprintln(w, `usage:
  hi net entrance                  the machine's entrances: where it answers for its apps
  hi net entrance add <name> --listen <address:port>
      [--tls domain|none]          the machine domain's certificate (hi net domain), or plain http
                                   behind a proxy that ends TLS
      [--https]                    with --tls none: the proxy ends TLS, so links say https
      [--gate signin|app]          signin: people always sign in; app: the app's own sign-in
                                   setting, only with --allow
      [--allow <ip,cidr>]          only these networks may connect
      [--trust-proxy <ip,…>]       believe X-Forwarded-For and -Proto from these addresses
  hi net entrance rm <name>
Then: hi app entrances <app> <name> on`)
}

func runNetEntrance(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return netEntranceList(stdout)
	}
	switch args[0] {
	case "add":
		return netEntranceAdd(args[1:], stdout)
	case "rm":
		if len(args) != 2 {
			return usageError{"usage: hi net entrance rm <name>"}
		}
		return netEntranceRemove(args[1], stdout)
	case "__serve":
		return netEntranceServe(stdout, stderr)
	case "help", "-h", "--help":
		printNetEntranceUsage(stdout)
		return nil
	}
	printNetEntranceUsage(stderr)
	return usageError{fmt.Sprintf("hi net entrance has no %q", args[0])}
}

func netEntranceAdd(args []string, stdout io.Writer) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return usageError{"usage: hi net entrance add <name> --listen <address:port> [--tls domain|none] [--https] [--gate signin|app] [--allow <ip,cidr>] [--trust-proxy <ip,…>]"}
	}
	entrance := netEntrance{Name: args[0]}
	if entrance.Name == netEntrancePeer {
		return errors.New("peer is each app's NetBird peer, which is always there; give the entrance another name")
	}
	if !netEntranceNamePattern.MatchString(entrance.Name) {
		return fmt.Errorf("an entrance's name is lowercase letters, digits and -, such as lan, not %q", entrance.Name)
	}
	for i := 1; i < len(args); i++ {
		arg := args[i]
		value := func() (string, error) {
			if i+1 >= len(args) {
				return "", usageError{arg + " needs a value"}
			}
			i++
			return args[i], nil
		}
		var err error
		switch arg {
		case "--listen":
			entrance.Listen, err = value()
		case "--tls":
			entrance.TLS, err = value()
		case "--https":
			entrance.HTTPS = true
		case "--gate":
			entrance.Gate, err = value()
		case "--allow", "--trust-proxy":
			var text string
			if text, err = value(); err == nil {
				var blocks []string
				if blocks, err = netEntranceBlocks(arg, text); arg == "--allow" {
					entrance.Allow = blocks
				} else {
					entrance.TrustProxy = blocks
				}
			}
		default:
			err = usageError{fmt.Sprintf("hi net entrance add has no %s", arg)}
		}
		if err != nil {
			return err
		}
	}
	if entrance.Listen == "" {
		return usageError{"name where it listens: --listen 10.0.0.10:443 (an address of this machine's) or --listen eth0:443 (an interface's)"}
	}
	switch entrance.TLS {
	case "", netEntranceTLSDomain:
		entrance.TLS = ""
		if _, ok := loadHiDomain(); !ok {
			return errors.New("--tls domain needs the machine's domain, for its certificate: hi net domain <domain> first, or --tls none behind a proxy that ends TLS")
		}
		if entrance.HTTPS {
			return errors.New("--https is for --tls none: with --tls domain the entrance ends TLS itself")
		}
	case netEntranceTLSNone:
	default:
		return fmt.Errorf("--tls is domain or none, not %q", entrance.TLS)
	}
	switch entrance.Gate {
	case "", netEntranceGateSignIn:
		entrance.Gate = ""
	case netEntranceGateApp:
		if len(entrance.Allow) == 0 {
			return errors.New("--gate app lets in anyone who reaches the entrance where an app has no sign-in: name the networks with --allow")
		}
	default:
		return fmt.Errorf("--gate is signin or app, not %q", entrance.Gate)
	}
	if err := netEntranceCheckListen(entrance.Listen); err != nil {
		return err
	}
	settings := loadAppsSettings()
	for _, other := range settings.Entrances {
		if other.Name != entrance.Name && other.Listen == entrance.Listen {
			return fmt.Errorf("entrance %s listens on %s already", other.Name, other.Listen)
		}
	}
	_, had := netEntranceNamed(settings.Entrances, entrance.Name)
	settings.Entrances = slices.DeleteFunc(settings.Entrances, func(e netEntrance) bool { return e.Name == entrance.Name })
	settings.Entrances = append(settings.Entrances, entrance)
	if err := saveAppsSettings(settings); err != nil {
		return err
	}
	verb := "is"
	if had {
		verb = "now is"
	}
	fmt.Fprintf(stdout, "Entrance %s %s at %s.\n", entrance.Name, verb, netEntranceWhere(entrance))
	if err := netEntranceApplyUnit(stdout); err != nil {
		return err
	}
	if had {
		fmt.Fprintf(stdout, "The apps on it stay on it; hi net entrance lists them.\n")
		return nil
	}
	fmt.Fprintf(stdout, "No app is on it until you say so: hi app entrances <app> %s on\n", entrance.Name)
	return nil
}

// netEntranceBlocks reads --allow and --trust-proxy: addresses and blocks.
func netEntranceBlocks(flag, text string) ([]string, error) {
	blocks, err := parseNetExposeAllow(text)
	if err != nil {
		return nil, errors.New(strings.Replace(err.Error(), "--allow-ip", flag, 1))
	}
	return blocks, nil
}

func netEntranceRemove(name string, stdout io.Writer) error {
	settings := loadAppsSettings()
	if _, ok := netEntranceNamed(settings.Entrances, name); !ok {
		return fmt.Errorf("this machine has no entrance %s (hi net entrance lists them)", name)
	}
	if views := netDNSPointsAt(name); len(views) > 0 {
		return fmt.Errorf("view %s leads to entrance %s: hi net dns point %s peer first", views[0], name, views[0])
	}
	settings.Entrances = slices.DeleteFunc(settings.Entrances, func(e netEntrance) bool { return e.Name == name })
	if err := saveAppsSettings(settings); err != nil {
		return err
	}
	var apps []string
	for _, app := range machineAppNames() {
		if config, err := loadApp(app); err == nil {
			if _, on := config.Entrances[name]; on {
				apps = append(apps, app)
			}
		}
	}
	fmt.Fprintf(stdout, "Entrance %s is gone; the apps are still on their NetBird peers.\n", name)
	if len(apps) > 0 {
		fmt.Fprintf(stdout, "Names that point at it now lead nowhere: those of %s.\n", strings.Join(apps, ", "))
	}
	return netEntranceApplyUnit(stdout)
}

// netEntranceWhere says where an entrance answers, in a few words.
func netEntranceWhere(e netEntrance) string {
	where := e.Listen
	if address, err := netEntranceAddress(e.Listen); err == nil && address != e.Listen {
		where += " (" + address + ")"
	}
	switch {
	case e.tls() == netEntranceTLSNone && e.HTTPS:
		where += ", plain http behind a proxy that ends TLS"
	case e.tls() == netEntranceTLSNone:
		where += ", plain http"
	default:
		where += ", https with the domain's certificate"
	}
	if e.gate() == netEntranceGateApp {
		where += ", the app's own sign-in"
	} else {
		where += ", sign-in always"
	}
	if len(e.Allow) > 0 {
		where += ", only from " + strings.Join(e.Allow, ", ")
	}
	return where
}

func netEntranceList(stdout io.Writer) error {
	entrances := loadAppsSettings().Entrances
	apps := map[string][]string{}
	for _, app := range machineAppNames() {
		config, err := loadApp(app)
		if err != nil {
			continue
		}
		for name := range config.Entrances {
			apps[name] = append(apps[name], app)
		}
	}
	table := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "ENTRANCE\tWHERE\tANSWERS\tAPPS")
	fmt.Fprintf(table, "%s\teach app's NetBird peer\t-\tall\n", netEntrancePeer)
	for _, e := range entrances {
		answers := "no"
		if address, err := netEntranceAddress(e.Listen); err == nil && netEntranceAnswers(address) {
			answers = "yes"
		}
		list := apps[e.Name]
		slices.Sort(list)
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", e.Name, netEntranceWhere(e), answers, firstNonEmpty(strings.Join(list, ", "), "none yet"))
	}
	table.Flush()
	if len(entrances) == 0 {
		fmt.Fprintln(stdout, "\nAdd one: hi net entrance add lan --listen <this machine's LAN address>:443")
	}
	return nil
}

// netEntranceAnswers says something listens at an address; tests replace
// it.
var netEntranceAnswers = func(address string) bool {
	conn, err := net.DialTimeout("tcp", address, 2*time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// ---------------------------------------------------------------------------
// its service

// netEntranceUnitText is hi-entrance.service.
func netEntranceUnitText(executable string) string {
	env := ""
	if dir := os.Getenv("HI_APPS_DIR"); dir != "" {
		env += unitEnvironment("HI_APPS_DIR", dir)
	}
	return fmt.Sprintf(`[Unit]
Description=hi entrances: the apps on this machine's own addresses
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=0

[Service]
%sExecStart=%s net entrance __serve
Restart=always
RestartSec=5

[Install]
WantedBy=default.target
`, env, executable)
}

// netEntranceApplyUnit has the service run while the machine has an
// entrance, with the entrances as they are now, and stops it when it has
// none; tests replace it.
var netEntranceApplyUnit = func(stdout io.Writer) error {
	path := userUnitPath(netEntranceUnit)
	if len(loadAppsSettings().Entrances) == 0 {
		if fileExists(path) {
			appSystemctl("disable", "--now", netEntranceUnit)
			os.Remove(path)
			appSystemctl("daemon-reload")
		}
		return nil
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(netEntranceUnitText(executable)), 0o644); err != nil {
		return err
	}
	if err := startUserUnit(netEntranceUnit); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "The entrances run as the user service %s (journalctl --user -u %s logs each request).\n", netEntranceUnit, netEntranceUnit)
	if !appLingers() {
		fmt.Fprintf(stdout, "It stops when you log out, and doesn't start at boot, until you run:\n  sudo loginctl enable-linger %s\n", currentUserName())
	}
	return nil
}
