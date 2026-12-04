package cli

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// hi net expose puts a service on this machine on a temporary public HTTPS
// address with `netbird expose`, adding what that lacks: a relay so
// services on localhost work, a time limit, protection by default, a
// request log, and background use for agents
// (docs/specs/approved/hi_net_expose.md).

const (
	netExposeDefaultMax = time.Hour
	netExposeMaxMax     = 24 * time.Hour
	netExposeReadyAfter = 60 * time.Second
)

// netExposeProbeHeader marks hi's own readiness check, which the request
// log leaves out.
const netExposeProbeHeader = "X-Hi-Expose-Probe"

// netExposeProbeValue is what hi's own check sends in that header: a
// value only this machine's hi knows, kept in a file of the user's own.
// Any value passed for hi's check before, so a visitor who sent the
// header was not in the log of requests.
func netExposeProbeValue() string {
	path := filepath.Join(netExposeDir(), "probe.key")
	if data, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(data))) >= 32 {
		return strings.TrimSpace(string(data))
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return ""
	}
	value := hex.EncodeToString(raw)
	os.MkdirAll(filepath.Dir(path), 0o700)
	// Two that start at one time: the one whose file is there first wins.
	if file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil {
		file.WriteString(value + "\n")
		file.Close()
		return value
	}
	if data, err := os.ReadFile(path); err == nil {
		return strings.TrimSpace(string(data))
	}
	return ""
}

// netExposeIsProbe says a request is hi's own check that an address
// works. The file is read only for a request that has the header.
func netExposeIsProbe(r *http.Request) bool {
	sent := r.Header.Get(netExposeProbeHeader)
	if sent == "" {
		return false
	}
	want := netExposeProbeValue()
	return want != "" && subtle.ConstantTimeCompare([]byte(sent), []byte(want)) == 1
}

// netExposeAddress finds the NetBird address; tests replace it.
var netExposeAddress = netbirdAddress

// netExposeOptions is everything one exposure needs; --detach passes it to
// the background process as JSON.
type netExposeOptions struct {
	Port       int           `json:"port"`
	Host       string        `json:"host"`
	Max        time.Duration `json:"max"`
	Protection string        `json:"protection"` // link, password, pin, groups, public, vpn
	Secret     string        `json:"secret,omitempty"`
	Groups     string        `json:"groups,omitempty"`
	Name       string        `json:"name"`
	JSON       bool          `json:"json,omitempty"`
	// Domain is a name that stays, under a domain verified in NetBird
	// (net_expose_domain.go); "" gets a new address from netbird expose.
	Domain string `json:"domain,omitempty"`
	// AllowIPs are the only addresses let in, and VPN is no public address,
	// only this machine's NetBird one (net_expose_allow.go).
	AllowIPs []string `json:"allow_ips,omitempty"`
	VPN      bool     `json:"vpn,omitempty"`
	// Follow is a file with the port to relay to, read again when it
	// changes, so the service can move without the address changing.
	Follow string `json:"follow,omitempty"`
	// Routes, Inject, and InjectIf add hi's own paths and a script to the
	// service's pages (net_expose_inject.go).
	Routes   []netExposeRoute `json:"routes,omitempty"`
	Inject   string           `json:"inject,omitempty"`
	InjectIf string           `json:"inject_if,omitempty"`
	// SSO is a file with an OIDC provider and rules: people sign in there
	// as another way in beside the key, on --domain (net_expose_sso.go).
	SSO string `json:"sso,omitempty"`
}

// netExposeState is a running exposure, in the state folder.
type netExposeState struct {
	Name       string   `json:"name"`
	URL        string   `json:"url"`
	Port       int      `json:"port"`
	Host       string   `json:"host"`
	Protection string   `json:"protection"`
	Password   string   `json:"password,omitempty"`
	PIN        string   `json:"pin,omitempty"`
	Groups     string   `json:"groups,omitempty"`
	AllowIPs   []string `json:"allow_ips,omitempty"`
	VPN        bool     `json:"vpn,omitempty"`
	// Link is the address with its key, for --link: the one thing to share.
	Link    string    `json:"link,omitempty"`
	PID     int       `json:"pid"`
	Started time.Time `json:"started"`
	Expires time.Time `json:"expires"`
}

func netExposeDir() string {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "hi", "net", "expose")
}

func printNetExposeUsage(w io.Writer) {
	fmt.Fprintln(w, `hi net expose puts a service on this machine on a temporary public HTTPS
address through NetBird, protected by a password unless you choose otherwise.

usage:
  hi net expose <port> [options]     expose localhost:<port> until --max or Ctrl+C
  hi net expose ls [--json]          what this machine is exposing
  hi net expose stop <name> | --all  stop it now; --all leaves an app's own running

options:
  --max <duration>     how long (default 1h, at most 24h; 30 days with --domain)
  --link               the key is in the link: whoever has the whole link gets in,
                       without a login page
  --password <text>    a password page in front (default: one is generated)
  --pin <6 digits>     a PIN page instead
  --groups <g1,g2>     NetBird SSO for users in these groups instead
  --public             no protection: anyone with the address (webhooks, API clients)
  --allow-ip <ip,cidr> only from these addresses, as NetBird's Access Control
                       sets them, with any of the above; needs a NetBird API
                       token, as --domain does
  --vpn                no public address: only devices on the NetBird network
                       that may reach this machine, at http://<its name>:<port>;
                       with --link, a key as well; --allow-ip takes NetBird
                       addresses then
  --name <prefix>      the start of the address (default hi-<host>-<port>)
  --domain <name>      an address that stays, such as app.example.com, under a
                       domain verified in NetBird (Reverse Proxy > Custom Domains);
                       needs a NetBird API token in $NETBIRD_API_TOKEN or saved
                       with hi app domain
  --host <addr>        where the service listens (default localhost)
  --follow <file>      relay to the port written in this file, read again when it
                       changes, so the service can move without a new address
  --route <prefix>=unix:<socket>  serve paths under /prefix/ (or the one path /file) from a socket instead
  --route-always <prefix>=unix:<socket>  the same, whatever --inject-if says
  --inject <url>       add <script src="<url>" defer> to each page the browser loads
  --inject-if <file>   inject and route only while this file exists
  --sso <file>         with --link and --domain, people may also sign in with the
                       OIDC provider and rules in this file (hi app sso writes
                       it), read again when it changes; no file, only the key
  --key <key>          with --link, this key instead of a new one, so the links
                       already given out keep working (a new relay on the same
                       --domain)
  --key-file <file>    the same, with the key in a file: other users of the
                       machine can read a command's options
  --detach             run in the background; print the address and return
  --json               print the result as JSON

Password, PIN, and SSO are login pages for browsers; scripts and webhook
senders need --public, or --link with the key in an Authorization: Bearer
header. Needs Peer Expose on in NetBird (Settings > Clients).`)
}

func runNetExpose(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		printNetExposeUsage(stdout)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "ls", "list":
		return exitCode(netExposeList(args[1:], stdout), stderr)
	case "stop":
		return exitCode(netExposeStop(args[1:], stdout), stderr)
	case "__run":
		// The background half of --detach.
		// Its options are in a file of the user's own, which it removes:
		// on the command line, the link's key or the password was there
		// for every user of the machine to read, as long as it ran.
		var options netExposeOptions
		if len(args) != 2 {
			return 2
		}
		encoded := []byte(args[1])
		if path, ok := strings.CutPrefix(args[1], "@"); ok {
			data, err := os.ReadFile(path)
			os.Remove(path)
			if err != nil {
				return 2
			}
			encoded = data
		}
		if json.Unmarshal(encoded, &options) != nil {
			return 2
		}
		return exitCode(netExposeRun(options, true, stdout, stderr), stderr)
	}
	options, detach, err := parseNetExpose(args)
	if err != nil {
		fmt.Fprintf(stderr, "hi: %v\n\n", err)
		printNetExposeUsage(stderr)
		return 2
	}
	if detach {
		return exitCode(netExposeDetach(options, stdout, stderr), stderr)
	}
	return exitCode(netExposeRun(options, false, stdout, stderr), stderr)
}

var netExposePrefix = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)

func parseNetExpose(args []string) (netExposeOptions, bool, error) {
	flags := &flagSet{newComputeFlags("net expose", io.Discard)}
	maxLifetime := &lifetimeFlag{value: netExposeDefaultMax}
	flags.Var(maxLifetime, "max", "how long")
	password := flags.String("password", "", "password")
	pin := flags.String("pin", "", "PIN")
	groups := flags.String("groups", "", "SSO groups")
	public := flags.Bool("public", false, "no protection")
	allowIP := flags.String("allow-ip", "", "only from these addresses")
	vpn := flags.Bool("vpn", false, "only on the NetBird network")
	link := flags.Bool("link", false, "the key in the link")
	key := flags.String("key", "", "with --link, this key instead of a new one")
	keyFile := flags.String("key-file", "", "with --link, a file with the key")
	name := flags.String("name", "", "address prefix")
	domain := flags.String("domain", "", "an address that stays")
	host := flags.String("host", "localhost", "where the service listens")
	follow := flags.String("follow", "", "a file with the port to relay to")
	var routes, always repeatedFlag
	flags.Var(&routes, "route", "a path prefix served from a socket")
	flags.Var(&always, "route-always", "a path prefix served from a socket, whatever --inject-if says")
	inject := flags.String("inject", "", "a script for each page")
	injectIf := flags.String("inject-if", "", "inject only while this file exists")
	sso := flags.String("sso", "", "a file with an OIDC provider and rules")
	detach := flags.Bool("detach", false, "run in the background")
	asJSON := flags.Bool("json", false, "JSON output")
	positional, err := flags.parse(args)
	if err != nil {
		return netExposeOptions{}, false, err
	}
	if len(positional) != 1 {
		return netExposeOptions{}, false, errors.New("name one port, as in hi net expose 3000")
	}
	port, err := parsePort(positional[0])
	if err != nil {
		return netExposeOptions{}, false, err
	}
	if port == adminPort && fileExists(adminConfigPath()) {
		return netExposeOptions{}, false, fmt.Errorf("port %d is the admin page's (hi server status), which can do anything this account can; it is never public", adminPort)
	}
	options := netExposeOptions{Port: port, Host: *host, Max: maxLifetime.value, JSON: *asJSON, Follow: *follow, Inject: *inject, InjectIf: *injectIf, SSO: *sso,
		Domain: strings.ToLower(strings.TrimSpace(*domain))}
	if options.Domain != "" && !netExposeDomainName.MatchString(options.Domain) {
		return options, false, fmt.Errorf("--domain %q isn't a name such as app.example.com", options.Domain)
	}
	longest := netExposeMaxMax
	if options.Domain != "" {
		longest = netExposeDomainMax
	}
	for _, text := range routes {
		route, err := parseNetExposeRoute(text)
		if err != nil {
			return options, false, err
		}
		options.Routes = append(options.Routes, route)
	}
	for _, text := range always {
		route, err := parseNetExposeRoute(text)
		if err != nil {
			return options, false, fmt.Errorf("--route-always%s", strings.TrimPrefix(err.Error(), "--route"))
		}
		route.Always = true
		options.Routes = append(options.Routes, route)
	}
	if options.InjectIf != "" && options.Inject == "" && len(options.Routes) == 0 {
		return options, false, errors.New("--inject-if goes with --inject or --route")
	}
	switch {
	case options.Max == noLimit || options.Max > longest:
		return options, false, fmt.Errorf("--max is at most %s; an exposure always ends", longest)
	case options.Max <= 0:
		options.Max = netExposeDefaultMax
	}
	chosen := 0
	for _, set := range []bool{*password != "", *pin != "", *groups != "", *public, *link} {
		if set {
			chosen++
		}
	}
	if chosen > 1 {
		return options, false, errors.New("choose one of --link, --password, --pin, --groups, and --public")
	}
	if *allowIP != "" {
		if options.AllowIPs, err = parseNetExposeAllow(*allowIP); err != nil {
			return options, false, err
		}
	}
	if *vpn {
		if *password != "" || *pin != "" || *groups != "" || *public || options.Domain != "" {
			return options, false, errors.New("--vpn has no login page or name of its own: it goes without --password, --pin, --groups, --public, and --domain")
		}
		options.VPN, options.Protection = true, "vpn"
	}
	if options.SSO != "" && !*link {
		return options, false, errors.New("--sso goes with --link: signing in is another way in beside the key")
	}
	if *keyFile != "" {
		// The key in a file, not on the command line, where every user
		// of the machine can read it.
		data, err := os.ReadFile(*keyFile)
		if err != nil {
			return options, false, fmt.Errorf("--key-file: %w", err)
		}
		*key = strings.TrimSpace(string(data))
		if *key == "" {
			return options, false, errors.New("--key-file has no key in it")
		}
	}
	if *key != "" && (!*link || !netExposeLinkKey.MatchString(*key)) {
		return options, false, errors.New("--key goes with --link, and is 16 to 100 letters, digits, - and _")
	}
	switch {
	case options.VPN && !*link:
	case *public:
		options.Protection = "public"
	case *link:
		options.Protection, options.Secret = "link", netExposeKey()
		if *key != "" {
			options.Secret = *key
		}
	case *pin != "":
		if !regexp.MustCompile(`^[0-9]{6}$`).MatchString(*pin) {
			return options, false, errors.New("--pin is 6 digits")
		}
		options.Protection, options.Secret = "pin", *pin
	case *groups != "":
		options.Protection, options.Groups = "groups", *groups
	default:
		options.Protection, options.Secret = "password", *password
		if options.Secret == "" {
			options.Secret = netExposePassword()
		}
	}
	options.Name = *name
	if options.Name == "" {
		hostname, _ := os.Hostname()
		options.Name = fmt.Sprintf("hi-%s-%d", strings.ToLower(regexp.MustCompile(`[^A-Za-z0-9]+`).ReplaceAllString(hostname, "-")), port)
		options.Name = strings.Trim(options.Name, "-")
		if len(options.Name) > 31 {
			options.Name = options.Name[:31]
		}
	}
	if !netExposePrefix.MatchString(options.Name) {
		return options, false, fmt.Errorf("--name %q: lowercase letters, digits, and dashes, up to 31", options.Name)
	}
	return options, *detach, nil
}

var netExposeWords = []string{"amber", "birch", "cedar", "delta", "ember", "fjord", "grove", "heron",
	"iris", "juniper", "kestrel", "lark", "maple", "nectar", "otter", "plum", "quartz", "raven",
	"sage", "tundra", "umber", "violet", "willow", "yarrow", "zephyr", "comet", "harbor", "meadow"}

// netExposePassword is three words and two digits, easy to pass on.
func netExposePassword() string {
	pick := func(n int) int {
		value, _ := rand.Int(rand.Reader, big.NewInt(int64(n)))
		return int(value.Int64())
	}
	words := make([]string, 3)
	for i := range words {
		words[i] = netExposeWords[pick(len(netExposeWords))]
	}
	return fmt.Sprintf("%s-%02d", strings.Join(words, "-"), pick(100))
}

// netExposeKey is a link's key: 128 random bits, URL-safe.
// netExposeLinkKey is a key --key takes: the kind netExposeKey makes.
var netExposeLinkKey = regexp.MustCompile(`^[A-Za-z0-9_-]{16,100}$`)

func netExposeKey() string {
	key := make([]byte, 16)
	rand.Read(key)
	return base64.RawURLEncoding.EncodeToString(key)
}

// netExposeArgs is the netbird expose command line for the relay's port.
func netExposeArgs(options netExposeOptions, relayPort int) []string {
	args := []string{"expose", fmt.Sprint(relayPort), "--with-name-prefix", options.Name}
	switch options.Protection {
	case "password":
		args = append(args, "--with-password", options.Secret)
	case "pin":
		args = append(args, "--with-pin", options.Secret)
	case "groups":
		args = append(args, "--with-user-groups", options.Groups)
	}
	return args
}

// ---------------------------------------------------------------------------
// netbird expose, shared with hi server expose

var exposeNameLine = regexp.MustCompile(`Name:\s*(\S+)`)

// startNetbirdExpose runs `netbird expose` and returns once it prints the
// URL. The process keeps the service until it is stopped.
func startNetbirdExpose(args []string, timeout time.Duration) (cmd *exec.Cmd, url, name string, err error) {
	return startNetbirdExposeWith(exposeCommand, args, timeout)
}

// startNetbirdExposeWith runs netbird expose through command: NetBird's
// CLI, or podman exec in a peer's container.
func startNetbirdExposeWith(command string, args []string, timeout time.Duration) (cmd *exec.Cmd, url, name string, err error) {
	cmd = exec.Command(command, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, "", "", err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return nil, "", "", fmt.Errorf("netbird expose: %w; is NetBird installed (hi install netbird)?", err)
	}
	type found struct{ url, name string }
	result := make(chan found, 1)
	var mu sync.Mutex
	var output strings.Builder
	go func() {
		buffer := make([]byte, 4096)
		var seen found
		var text strings.Builder
		sent := false
		for {
			n, readErr := stdout.Read(buffer)
			if n > 0 && !sent {
				text.Write(buffer[:n])
				mu.Lock()
				output.Write(buffer[:n])
				mu.Unlock()
				if match := exposeNameLine.FindStringSubmatch(text.String()); match != nil {
					seen.name = match[1]
				}
				if match := exposeURLLine.FindStringSubmatch(text.String()); match != nil {
					seen.url = match[1]
					result <- seen
					sent = true
				}
			}
			if readErr != nil {
				if !sent {
					close(result)
				}
				return
			}
		}
	}()
	select {
	case got, ok := <-result:
		if !ok {
			cmd.Wait()
			mu.Lock()
			text := strings.TrimSpace(output.String())
			mu.Unlock()
			if strings.Contains(text, "not enabled") {
				text += "; a NetBird admin turns on Peer Expose in Settings > Clients"
			}
			return nil, "", "", fmt.Errorf("netbird expose: %s", text)
		}
		return cmd, got.url, got.name, nil
	case <-time.After(timeout):
		cmd.Process.Kill()
		cmd.Wait()
		return nil, "", "", errors.New("netbird expose gave no address in time")
	}
}

// ---------------------------------------------------------------------------
// the relay

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// Unwrap lets http.ResponseController reach the hijacker for WebSockets.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// netExposePlainCookies takes Secure off the cookies a handler sets, for
// an address that is plain http.
func netExposePlainCookies(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&plainCookieWriter{ResponseWriter: w}, r)
	})
}

type plainCookieWriter struct {
	http.ResponseWriter
	done bool
}

func (w *plainCookieWriter) plain() {
	if w.done {
		return
	}
	w.done = true
	cookies := w.Header()["Set-Cookie"]
	for i, cookie := range cookies {
		parts := strings.Split(cookie, ";")
		kept := parts[:0]
		for _, part := range parts {
			if !strings.EqualFold(strings.TrimSpace(part), "Secure") {
				kept = append(kept, part)
			}
		}
		cookies[i] = strings.Join(kept, ";")
	}
}

func (w *plainCookieWriter) WriteHeader(status int) {
	w.plain()
	w.ResponseWriter.WriteHeader(status)
}

func (w *plainCookieWriter) Write(data []byte) (int, error) {
	w.plain()
	return w.ResponseWriter.Write(data)
}

func (w *plainCookieWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// Unwrap lets http.ResponseController reach the hijacker for WebSockets.
func (w *plainCookieWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

const (
	netExposeKeyParam  = "hi_key"
	netExposeKeyCookie = "hi_expose_key"
)

// newNetExposeRelayTo passes requests to the local service, which may
// move, keeping the Host header the browser sent, and logs one line per
// request. With a key, as for --link, a request gets through with the key
// from the link, a cookie, or a Bearer header: the link's key becomes a
// cookie that lasts until the exposure ends, and the browser is sent on to
// the address without it. helper adds hi's paths and script, when there is
// one, and sso a sign-in beside the key.
func newNetExposeRelayTo(target func() string, key string, expires time.Time, log io.Writer, helper *netExposeHelper, sso *netExposeSSO) http.Handler {
	var mu sync.Mutex
	matches := func(given string) bool {
		return given != "" && subtle.ConstantTimeCompare([]byte(given), []byte(key)) == 1
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		if key != "" && sso.callback(w, r) {
			return
		}
		if key != "" {
			query := r.URL.Query()
			fromLink := query.Get(netExposeKeyParam)
			cookie, _ := r.Cookie(netExposeKeyCookie)
			bearer, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			switch {
			case matches(fromLink):
				http.SetCookie(w, &http.Cookie{Name: netExposeKeyCookie, Value: key, Path: "/", Expires: expires,
					Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
				query.Del(netExposeKeyParam)
				clean := *r.URL
				clean.RawQuery = query.Encode()
				if r.Method == http.MethodGet || r.Method == http.MethodHead {
					w.Header().Set("Referrer-Policy", "no-referrer")
					http.Redirect(w, r, netExposeLocalTarget(clean), http.StatusSeeOther)
					return
				}
				r.URL = &clean
			case cookie != nil && matches(cookie.Value), matches(bearer):
			case sso.signedIn(r):
			default:
				if sso.start(w, r) {
					return
				}
				if !netExposeIsProbe(r) {
					mu.Lock()
					fmt.Fprintf(log, "%-6s %-40s %d  no key\n", r.Method, clipPath(r.URL.Path), http.StatusUnauthorized)
					mu.Unlock()
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusUnauthorized)
				io.WriteString(w, netExposeNoKeyPage)
				return
			}
			// The service sees neither the key nor its cookie; the app's own
			// Authorization, a bearer token or Basic, goes on.
			if matches(bearer) {
				r.Header.Del("Authorization")
			}
			netExposeDropCookie(r, netExposeKeyCookie)
			sso.drop(r)
		}
		if helper.signIn(recorder, r) {
			return
		}
		if netExposeIsProbe(r) {
			r = netExposeNoWait(r)
		}
		var handler http.Handler
		inject, framed := false, false
		if helper != nil {
			on := helper.on()
			if route := helper.route(r.URL.Path, on); route != nil {
				handler = route
			} else if helper.Inject != "" && (on && netExposePageLoad(r) || netExposeFrameLoad(r) && helper.framed()) {
				// A page in a frame gets the script whenever its route is
				// always served, the helper on or not: the dev page's
				// Preview points at its parts through it (hi_app_helper.md).
				inject, framed = true, netExposeFrameLoad(r)
				helper.prepare(r)
			}
		}
		upstream, _ := url.Parse(target())
		proxy := &httputil.ReverseProxy{
			Rewrite: func(out *httputil.ProxyRequest) {
				out.SetURL(upstream)
				out.Out.Host = out.In.Host
				out.SetXForwarded()
			},
			Transport: netExposeTransport,
			ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
				netExposeDown(w, r, upstream.Host+" on the exposing machine")
			},
			FlushInterval: -1,
		}
		if handler == nil {
			handler = proxy
			if inject {
				proxy.ModifyResponse = func(response *http.Response) error { return helper.modify(response, framed) }
			}
		}
		handler.ServeHTTP(recorder, r)
		if netExposeIsProbe(r) {
			return // hi's own check that the address works
		}
		mu.Lock()
		fmt.Fprintf(log, "%-6s %-40s %d  %d ms\n", r.Method, clipPath(r.URL.Path), recorder.status, time.Since(started).Milliseconds())
		mu.Unlock()
	})
}

const netExposeNoKeyPage = `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<title>Link needed</title><body style="font-family:system-ui,sans-serif;max-width:32rem;margin:4rem auto;padding:0 1rem">
<h1>This page needs its link</h1><p>Open it with the whole link you were sent; the key is part of it.</p></body>`

// netExposeFollow is the target in a --follow file: the port written in
// it, read again whenever the file changes, or port until it has one.
func netExposeFollow(file, host string, port int) func() string {
	var mu sync.Mutex
	var seen os.FileInfo
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		if info, err := os.Stat(file); err == nil && (seen == nil || !info.ModTime().Equal(seen.ModTime()) || !os.SameFile(info, seen)) {
			if data, err := os.ReadFile(file); err == nil {
				if read, err := parsePort(strings.TrimSpace(string(data))); err == nil {
					port, seen = read, info
				}
			}
		}
		return "http://" + net.JoinHostPort(host, fmt.Sprint(port))
	}
}

// netExposeLocalTarget is where a redirect to the same page goes: its path
// and query on this address. A path of //evil.example/ is a redirect to
// evil.example for a browser, so the path starts with one slash.
func netExposeLocalTarget(u url.URL) string {
	target := "/" + strings.TrimLeft(u.EscapedPath(), "/\\")
	if u.RawQuery != "" {
		target += "?" + u.RawQuery
	}
	return target
}

// netExposeDropCookie removes one cookie from a request's Cookie header.
//
// The header is cut by hand, the rest kept byte for byte: Go's parser
// drops a cookie it doesn't read, such as prefs={"theme":"dark"}, and the
// app would never get it.
func netExposeDropCookie(r *http.Request, name string) {
	var kept []string
	for _, header := range r.Header.Values("Cookie") {
		for _, part := range strings.Split(header, ";") {
			key, _, _ := strings.Cut(strings.TrimSpace(part), "=")
			if strings.TrimSpace(part) != "" && strings.TrimSpace(key) != name {
				kept = append(kept, strings.TrimSpace(part))
			}
		}
	}
	r.Header.Del("Cookie")
	if len(kept) > 0 {
		r.Header.Set("Cookie", strings.Join(kept, "; "))
	}
}

func clipPath(path string) string {
	return clipRunes(path, 40)
}

// ---------------------------------------------------------------------------
// running an exposure

func netExposeRun(options netExposeOptions, background bool, stdout, stderr io.Writer) error {
	// The relay logs each request to stdout from its own goroutines while
	// this says the address there: one lock for both.
	stdout = &syncWriter{w: stdout}
	address, err := netExposeAddress()
	if err != nil {
		return errors.New("NetBird isn't connected on this machine; connect with `hi net` first")
	}
	target := "http://" + net.JoinHostPort(options.Host, fmt.Sprint(options.Port))
	if conn, err := net.DialTimeout("tcp", net.JoinHostPort(options.Host, fmt.Sprint(options.Port)), 2*time.Second); err != nil {
		fmt.Fprintf(stderr, "hi: warning: nothing answers on %s:%d yet; visitors get an error page until it does\n", options.Host, options.Port)
	} else {
		conn.Close()
	}
	var listener net.Listener
	if options.VPN {
		listener, err = netExposeVPNListen(address, options.Port)
	} else {
		listener, err = net.Listen("tcp", net.JoinHostPort(address, "0"))
	}
	if err != nil {
		return fmt.Errorf("can't open the relay on the NetBird address: %w", err)
	}
	key := ""
	if options.Protection == "link" {
		key = options.Secret
	}
	current := func() string { return target }
	if options.Follow != "" {
		current = netExposeFollow(options.Follow, options.Host, options.Port)
	}
	var logMu sync.Mutex
	helper := newNetExposeHelper(options, func(format string, args ...any) {
		logMu.Lock()
		defer logMu.Unlock()
		fmt.Fprintf(stdout, format+"\n", args...)
	})
	// Behind NetBird's proxy, --allow-ip waits for NetBird to have the rule;
	// on the VPN the relay keeps it itself.
	var open atomic.Bool
	open.Store(len(options.AllowIPs) == 0 || options.VPN)
	var vpnAllowed []netip.Prefix
	if options.VPN {
		vpnAllowed = netExposePrefixes(options.AllowIPs)
	}
	sso := newNetExposeSSO(options.SSO, options.Domain, func(format string, args ...any) {
		logMu.Lock()
		defer logMu.Unlock()
		fmt.Fprintf(stderr, format+"\n", args...)
	})
	handler := netExposeGuard(newNetExposeRelayTo(current, key, time.Now().Add(options.Max), stdout, helper, sso), open.Load, vpnAllowed)
	if options.VPN {
		// A --vpn address is http: a browser never sends back a cookie
		// marked Secure there, so the link's key, which becomes a cookie,
		// let nobody in.
		handler = netExposePlainCookies(handler)
	}
	relay := &http.Server{Handler: handler, ReadHeaderTimeout: 30 * time.Second, IdleTimeout: serverIdleTimeout}
	go relay.Serve(listener)
	defer relay.Close()
	relayPort := listener.Addr().(*net.TCPAddr).Port

	var cmd *exec.Cmd
	// waited closes once netbird expose has ended: one Wait, which the stop
	// and the loop both read (two raced, and one of them failed).
	var waited chan struct{}
	var waitErr error
	var publicURL, name string
	var stop func()
	var ensure func() (bool, error)
	ready := netExposeReadyAfter
	switch {
	case options.VPN:
		publicURL = "http://" + net.JoinHostPort(netExposeVPNName(address), fmt.Sprint(relayPort))
		stop = func() {}
	case options.Domain != "":
		// A name that stays: a NetBird service, pointed at this relay.
		if stop, ensure, err = netExposePublish(options.Domain, address, relayPort, options.AllowIPs); err != nil {
			return err
		}
		publicURL, ready = "https://"+options.Domain, netExposeDomainReady
		// Unique, so a renewal on the same name keeps its own state file.
		name = fmt.Sprintf("%s-%s", options.Name, netExposeKey()[:6])
	default:
		if cmd, publicURL, name, err = startNetbirdExpose(netExposeArgs(options, relayPort), netExposeReadyAfter); err != nil {
			return err
		}
		waited = make(chan struct{})
		go func() { waitErr = cmd.Wait(); close(waited) }()
		stop = func() {
			cmd.Process.Signal(os.Interrupt)
			select {
			case <-waited:
			case <-time.After(5 * time.Second):
				cmd.Process.Kill()
			}
		}
	}
	defer stop()
	if name == "" {
		name = options.Name
	}
	var keep func() error
	if len(options.AllowIPs) > 0 && !options.VPN {
		if keep, err = netExposeRestrict(publicURL, relayPort, options); err != nil {
			return err
		}
		open.Store(true)
	}
	if options.VPN {
		// Nothing in between to wait for.
	} else if err := waitForNetExpose(publicURL, ready); err != nil {
		return err
	}
	if options.Domain != "" {
		// Every proxy, not only the first: the link goes out next.
		if err := waitForEveryProxy(options.Domain, "443", ready); err != nil {
			fmt.Fprintf(stderr, "hi: warning: %v\n", err)
		}
	}
	started := time.Now()
	state := netExposeState{Name: name, URL: publicURL, Port: options.Port, Host: options.Host, Protection: options.Protection,
		Groups: options.Groups, AllowIPs: options.AllowIPs, VPN: options.VPN, PID: os.Getpid(), Started: started, Expires: started.Add(options.Max)}
	switch options.Protection {
	case "password":
		state.Password = options.Secret
	case "pin":
		state.PIN = options.Secret
	case "link":
		state.Link = netExposeLink(publicURL, options.Secret)
	}
	if err := os.MkdirAll(netExposeDir(), 0o700); err != nil {
		return err
	}
	statePath := filepath.Join(netExposeDir(), name+".json")
	data, _ := json.MarshalIndent(state, "", "  ")
	if err := os.WriteFile(statePath, data, 0o600); err != nil {
		return err
	}
	defer os.Remove(statePath)
	reportNetExpose(state, true)
	defer reportNetExpose(state, false)

	if !background {
		printNetExposeState(state, options.JSON, stdout)
		if !options.JSON {
			fmt.Fprintf(stdout, "  until %s; Ctrl+C stops it sooner\n", netExposeUntil(state.Expires))
		}
	}

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	exited := make(chan error, 1)
	if cmd != nil {
		go func() { <-waited; exited <- waitErr }()
	}
	timer := time.NewTimer(options.Max)
	defer timer.Stop()
	var recheck <-chan time.Time
	if keep != nil || ensure != nil {
		ticker := time.NewTicker(netExposeAllowCheck)
		defer ticker.Stop()
		recheck = ticker.C
	}
	for {
		select {
		case <-signals:
			fmt.Fprintf(stderr, "Stopped exposing %s.\n", publicURL)
		case <-timer.C:
			fmt.Fprintf(stderr, "Stopped exposing %s: its --max of %s is up.\n", publicURL, options.Max)
		case err := <-exited:
			return fmt.Errorf("netbird expose stopped on its own (%v); the address is gone", err)
		case <-recheck:
			// A service deleted in NetBird's dashboard is made again, with
			// its --allow-ip rule, before the rule is checked.
			if ensure != nil {
				if made, err := ensure(); err != nil {
					fmt.Fprintf(stderr, "hi: NetBird's service for %s: %v\n", options.Domain, err)
				} else if made {
					fmt.Fprintf(stderr, "hi: NetBird's service for %s was gone; it's back\n", options.Domain)
				}
			}
			if keep == nil {
				continue
			}
			// Without the rule, nobody gets in until it is back.
			if err := keep(); err != nil {
				if open.Swap(false) {
					fmt.Fprintf(stderr, "hi: %v; letting nobody in until NetBird has the --allow-ip rule again\n", err)
				}
			} else if !open.Swap(true) {
				fmt.Fprintln(stderr, "hi: NetBird has the --allow-ip rule again")
			}
			continue
		}
		return nil
	}
}

// netExposeLink is the address with its key.
func netExposeLink(address, key string) string {
	return strings.TrimRight(address, "/") + "/?" + netExposeKeyParam + "=" + key
}

// waitForNetExpose waits until the address reaches the relay: anything but
// NetBird's own "can't reach the service" page.
func waitForNetExpose(address string, timeout time.Duration) error {
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	deadline := time.Now().Add(timeout)
	for {
		request, _ := http.NewRequest(http.MethodGet, address, nil)
		request.Header.Set(netExposeProbeHeader, netExposeProbeValue())
		response, err := client.Do(request)
		if err == nil {
			response.Body.Close()
			if response.StatusCode != http.StatusBadGateway && response.StatusCode != http.StatusNotFound {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s doesn't answer yet; NetBird may be slow, so try again", address)
		}
		time.Sleep(time.Second)
	}
}

func printNetExposeState(state netExposeState, asJSON bool, stdout io.Writer) {
	if asJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		encoder.Encode(state)
		return
	}
	fmt.Fprintf(stdout, "Exposing %s:%d at %s\n", state.Host, state.Port, state.URL)
	switch state.Protection {
	case "link":
		fmt.Fprintf(stdout, "  share this link; its key lets you in: %s\n", state.Link)
	case "password":
		fmt.Fprintf(stdout, "  password: %s (a login page asks for it)\n", state.Password)
	case "pin":
		fmt.Fprintf(stdout, "  PIN: %s (a login page asks for it)\n", state.PIN)
	case "groups":
		fmt.Fprintf(stdout, "  for NetBird users in %s, through SSO\n", state.Groups)
	case "public":
		fmt.Fprintln(stdout, "  public: anyone with the address can use it")
	}
	if state.VPN {
		fmt.Fprintln(stdout, "  only on the NetBird network, for devices NetBird lets reach this machine")
	}
	if len(state.AllowIPs) > 0 {
		fmt.Fprintf(stdout, "  only from %s\n", strings.Join(state.AllowIPs, ", "))
	}
}

// reportNetExpose tells a connected org server, for its audit log and live
// feed. It never fails the exposure.
func reportNetExpose(state netExposeState, open bool) {
	connection, err := loadServerConnection()
	if err != nil || connection == nil {
		return
	}
	key, err := loadDeviceKey(false)
	if err != nil {
		return
	}
	client := newServerClient(connection.URL, key)
	client.http.Timeout = 5 * time.Second
	detail := fmt.Sprintf("port %d, %s, until %s", state.Port, state.Protection, state.Expires.UTC().Format(time.RFC3339))
	client.call(http.MethodPost, "/v1/activity", apiActivity{Instance: state.URL, Command: "expose", Open: open, Detail: detail}, nil)
}

// ---------------------------------------------------------------------------
// --detach, ls, and stop

func netExposeDetach(options netExposeOptions, stdout, stderr io.Writer) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(netExposeDir(), 0o700); err != nil {
		return err
	}
	before := netExposeStates()
	encoded, _ := json.Marshal(options)
	logPath := filepath.Join(netExposeDir(), fmt.Sprintf("%s-%d.log", options.Name, time.Now().Unix()))
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer logFile.Close()
	optionsPath := filepath.Join(netExposeDir(), fmt.Sprintf("%s-%d.options", options.Name, time.Now().UnixNano()))
	if err := os.WriteFile(optionsPath, encoded, 0o600); err != nil {
		return err
	}
	cmd := exec.Command(executable, "net", "expose", "__run", "@"+optionsPath)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		os.Remove(optionsPath)
		return err
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	ready := netExposeReadyAfter
	if options.Domain != "" {
		ready = netExposeDomainReady
	}
	deadline := time.After(netExposeReadyAfter + ready + 10*time.Second)
	for {
		for _, state := range netExposeStates() {
			if state.PID == cmd.Process.Pid && before[state.Name].PID != state.PID {
				cmd.Process.Release()
				printNetExposeState(state, options.JSON, stdout)
				if !options.JSON {
					fmt.Fprintf(stdout, "  until %s, in the background; stop it with: hi net expose stop %s\n  requests are logged in %s\n",
						netExposeUntil(state.Expires), state.Name, logPath)
				}
				return nil
			}
		}
		select {
		case <-exited:
			data, _ := os.ReadFile(logPath)
			return fmt.Errorf("the exposure didn't start: %s", strings.TrimSpace(strings.TrimPrefix(string(data), "hi: ")))
		case <-deadline:
			cmd.Process.Signal(syscall.SIGTERM)
			return errors.New("the exposure didn't start in time; see " + logPath)
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// netExposeStates reads the running exposures, dropping those whose
// process is gone.
func netExposeStates() map[string]netExposeState {
	states := map[string]netExposeState{}
	entries, _ := os.ReadDir(netExposeDir())
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(netExposeDir(), entry.Name())
		data, err := os.ReadFile(path)
		var state netExposeState
		if err != nil || json.Unmarshal(data, &state) != nil {
			continue
		}
		// Gone, or its number is another program's now (after a restart
		// of the machine): no exposure, and nothing to stop.
		if !processRuns(state.PID, "net", "expose") {
			os.Remove(path)
			continue
		}
		states[state.Name] = state
	}
	return states
}

func netExposeList(args []string, stdout io.Writer) error {
	asJSON := len(args) == 1 && args[0] == "--json"
	if len(args) > 0 && !asJSON {
		return usageError{"usage: hi net expose ls [--json]"}
	}
	states := netExposeStates()
	names := make([]string, 0, len(states))
	for name := range states {
		names = append(names, name)
	}
	sort.Strings(names)
	if asJSON {
		list := []netExposeState{}
		for _, name := range names {
			list = append(list, states[name])
		}
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(list)
	}
	if len(names) == 0 {
		fmt.Fprintln(stdout, "Nothing is exposed from this machine.")
		return nil
	}
	table := newTable(stdout)
	fmt.Fprintln(table, "NAME\tURL\tPORT\tPROTECTION\tUNTIL")
	for _, name := range names {
		state := states[name]
		protection := state.Protection
		switch {
		case state.Password != "":
			protection += " " + state.Password
		case state.PIN != "":
			protection += " " + state.PIN
		case state.Groups != "":
			protection += " " + state.Groups
		}
		if len(state.AllowIPs) > 0 {
			protection += " from " + strings.Join(state.AllowIPs, ",")
		}
		fmt.Fprintf(table, "%s\t%s\t%d\t%s\t%s\n", name, firstNonEmpty(state.Link, state.URL), state.Port, protection, netExposeUntil(state.Expires))
	}
	return table.Flush()
}

func netExposeStop(args []string, stdout io.Writer) error {
	if len(args) != 1 {
		return usageError{"usage: hi net expose stop <name> | --all"}
	}
	states := netExposeStates()
	// --all is what a person started by hand. An app's addresses are the
	// app's: its dev page, its Stage, its production. They stop with the
	// app, or by name.
	owned := map[string]string{}
	if args[0] == "--all" {
		owned = appOwnedExposures()
	}
	var targets []netExposeState
	var kept []string
	for name, state := range states {
		if what, ok := owned[name]; ok {
			kept = append(kept, fmt.Sprintf("%s (%s)", name, what))
			continue
		}
		if args[0] == "--all" || name == args[0] {
			targets = append(targets, state)
		}
	}
	if len(kept) > 0 {
		sort.Strings(kept)
		fmt.Fprintf(stdout, "Left running, as an app's own: %s. hi net expose stop <name> stops one; hi app down <app> stops an app.\n", strings.Join(kept, ", "))
	}
	if len(targets) == 0 {
		if args[0] == "--all" {
			if len(kept) == 0 {
				fmt.Fprintln(stdout, "Nothing is exposed from this machine.")
			}
			return nil
		}
		return fmt.Errorf("nothing named %q is exposed; hi net expose ls shows what is", args[0])
	}
	for _, state := range targets {
		if process, err := os.FindProcess(state.PID); err == nil {
			process.Signal(syscall.SIGTERM)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		for ctx.Err() == nil {
			if _, err := os.Stat(filepath.Join(netExposeDir(), state.Name+".json")); errors.Is(err, os.ErrNotExist) {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		cancel()
		fmt.Fprintf(stdout, "Stopped %s (%s).\n", state.Name, state.URL)
	}
	return nil
}

// appOwnedExposures are the exposures the apps on this machine started
// for themselves, by name, with whose each is. They are in each app's
// own state, so the exposure's own record needs no new field.
func appOwnedExposures() map[string]string {
	owned := map[string]string{}
	entries, err := os.ReadDir(appsDir())
	if err != nil {
		return owned
	}
	for _, entry := range entries {
		app := entry.Name()
		if !appNamePattern.MatchString(app) {
			continue
		}
		if _, err := loadTeam(app); err != nil {
			continue
		}
		for _, slot := range []string{appSlotProduction, appSlotPreview} {
			if state, ok := loadTeamSlot(app, slot); ok && state.Expose != "" && !appIsInternal(state.Expose) {
				owned[state.Expose] = "app " + app + "'s " + map[string]string{appSlotProduction: "production", appSlotPreview: "Stage"}[slot]
			}
		}
		if state, ok := loadTeamDevPage(app); ok && state.Expose != "" && !appIsInternal(state.Expose) {
			owned[state.Expose] = "app " + app + "'s dev page"
		}
	}
	return owned
}

// netExposeUntil is when an exposure ends: the time today, with the day
// after.
func netExposeUntil(t time.Time) string {
	if time.Until(t) > 20*time.Hour {
		return t.Local().Format("Jan 2 15:04")
	}
	return t.Local().Format("15:04")
}

// syncWriter is a writer several goroutines write to, one at a time.
type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}
