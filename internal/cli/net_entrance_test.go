package cli

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// setupEntranceTest is an app test with a machine whose address is
// 10.0.0.10 (and eth1's), on a domain, whose users may listen from port
// 443, and whose entrances' service isn't touched.
func setupEntranceTest(t *testing.T) {
	t.Helper()
	setupAppTest(t)
	saveHiDomain(hiDomain{Domain: "apps.example.com", Zone: "example.com", Provider: "test", Set: time.Now()})
	useTestEntranceMachine(t)
	writeTestApp(t, testAppConfig())
}

// useTestEntranceMachine is a machine whose address is 10.0.0.10 (and
// eth1's), whose users may listen from port 443, and whose entrances'
// service isn't touched.
func useTestEntranceMachine(t *testing.T) {
	t.Helper()
	savedIface, savedLocal, savedStart, savedApply, savedAnswers := netEntranceInterfaceAddr, netEntranceLocalAddrs, netEntranceUnprivilegedStart, netEntranceApplyUnit, netEntranceAnswers
	netEntranceInterfaceAddr = func(name string) (netip.Addr, error) {
		if name == "eth1" {
			return netip.MustParseAddr("10.0.0.10"), nil
		}
		return netip.Addr{}, fmt.Errorf("no interface %s", name)
	}
	netEntranceLocalAddrs = func() ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("10.0.0.10"), netip.MustParseAddr("100.92.14.2")}, nil
	}
	netEntranceUnprivilegedStart = func() int { return 443 }
	netEntranceApplyUnit = func(io.Writer) error { return nil }
	netEntranceAnswers = func(string) bool { return false }
	// An app that doesn't answer: not the 10 s a restart gets.
	savedWait := netExposeDialWait
	netExposeDialWait = 50 * time.Millisecond
	t.Cleanup(func() {
		netExposeDialWait = savedWait
		netEntranceInterfaceAddr, netEntranceLocalAddrs, netEntranceUnprivilegedStart, netEntranceApplyUnit, netEntranceAnswers = savedIface, savedLocal, savedStart, savedApply, savedAnswers
	})
}

func entranceCommand(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := runNetEntrance(args, &out, &out)
	return out.String(), err
}

func TestNetEntranceAddAndRemove(t *testing.T) {
	setupEntranceTest(t)
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"add", "peer", "--listen", "10.0.0.10:443"}, "always there"},
		{[]string{"add", "LAN", "--listen", "10.0.0.10:443"}, "lowercase"},
		{[]string{"add", "lan"}, "--listen"},
		{[]string{"add", "lan", "--listen", "10.0.0.99:443"}, "isn't one of this machine's addresses (10.0.0.10, 100.92.14.2)"},
		{[]string{"add", "lan", "--listen", "wlan9:443"}, "neither an address nor one of this machine's network interfaces"},
		{[]string{"add", "lan", "--listen", "10.0.0.10:80"}, "echo 'net.ipv4.ip_unprivileged_port_start=80' | sudo tee"},
		{[]string{"add", "lan", "--listen", "10.0.0.10:443", "--gate", "app"}, "--allow"},
		{[]string{"add", "lan", "--listen", "10.0.0.10:443", "--gate", "open"}, "signin or app"},
		{[]string{"add", "lan", "--listen", "10.0.0.10:443", "--tls", "cert"}, "domain or none"},
		{[]string{"add", "lan", "--listen", "10.0.0.10:443", "--https"}, "--tls none"},
		{[]string{"add", "lan", "--listen", "10.0.0.10:443", "--allow", "10.0.0.0/8,office"}, `--allow "office"`},
	} {
		if out, err := entranceCommand(t, test.args...); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%v: %v %s", test.args, err, out)
		}
	}
	if entrances := loadAppsSettings().Entrances; len(entrances) != 0 {
		t.Fatalf("refused, and kept: %+v", entrances)
	}

	out, err := entranceCommand(t, "add", "lan", "--listen", "eth1:443", "--allow", "10.0.0.0/8, 192.168.1.7")
	if err != nil || !strings.Contains(out, "Entrance lan is at eth1:443 (10.0.0.10:443), https with the domain's certificate, sign-in always, only from 10.0.0.0/8, 192.168.1.7/32.") ||
		!strings.Contains(out, "hi app entrances <app> lan on") {
		t.Fatal(err, out)
	}
	// Plain http behind the IT team's proxy, with the app's own sign-in
	// for the office's networks.
	if out, err := entranceCommand(t, "add", "proxy", "--listen", "10.0.0.10:8080", "--tls", "none", "--https", "--gate", "app", "--allow", "10.0.0.5", "--trust-proxy", "10.0.0.5"); err != nil {
		t.Fatal(err, out)
	}
	if _, err := entranceCommand(t, "add", "other", "--listen", "10.0.0.10:8080", "--tls", "none"); err == nil || !strings.Contains(err.Error(), "proxy listens on 10.0.0.10:8080") {
		t.Fatal("two on one port:", err)
	}
	// Again with the same name changes it.
	if out, err := entranceCommand(t, "add", "lan", "--listen", "10.0.0.10:443"); err != nil || !strings.Contains(out, "Entrance lan now is at 10.0.0.10:443") ||
		!strings.Contains(out, "The apps on it stay on it") || strings.Contains(out, "No app is on it") {
		t.Fatal(err, out)
	}
	entrances := loadAppsSettings().Entrances
	if len(entrances) != 2 || entrances[1].Name != "lan" || entrances[1].Allow != nil || entrances[0].gate() != netEntranceGateApp || !entrances[0].HTTPS || entrances[0].TrustProxy[0] != "10.0.0.5/32" {
		t.Fatalf("%+v", entrances)
	}

	// The list, and an app on one.
	config, _ := loadApp("payments")
	config.Entrances = map[string]appEntranceUse{"lan": {}}
	saveApp(config)
	out, _ = entranceCommand(t)
	if !strings.Contains(out, "peer      each app's NetBird peer") || !strings.Contains(out, "lan       10.0.0.10:443, https with the domain's certificate, sign-in always") || !strings.HasSuffix(strings.TrimSpace(out), "no       payments") {
		t.Fatal(out)
	}
	if out, err := entranceCommand(t, "rm", "lan"); err != nil || !strings.Contains(out, "Names that point at it now lead nowhere: those of payments.") {
		t.Fatal(err, out)
	}
	if _, err := entranceCommand(t, "rm", "lan"); err == nil {
		t.Fatal("removed one that isn't there")
	}
}

// Without the machine's domain, the entrance has no certificate: plain
// http behind a proxy, or the domain first.
func TestNetEntranceNeedsTheDomainForTLS(t *testing.T) {
	setupEntranceTest(t)
	os.Remove(hiDomainPath())
	if _, ok := loadHiDomain(); ok {
		t.Skip("the domain is in the vault here")
	}
	if _, err := entranceCommand(t, "add", "lan", "--listen", "10.0.0.10:443"); err == nil || !strings.Contains(err.Error(), "hi net domain <domain> first") {
		t.Fatal(err)
	}
	if _, err := entranceCommand(t, "add", "lan", "--listen", "10.0.0.10:8080", "--tls", "none"); err != nil {
		t.Fatal(err)
	}
}

// An entrance finds each app by its names: on the machine's domain, the
// IT team's, or its one host name; the dev page only when asked for. Two
// apps with one name: the first keeps it.
func TestNetEntranceRoutes(t *testing.T) {
	setupEntranceTest(t)
	onDomain := testAppConfig()
	onDomain.Entrances = map[string]appEntranceUse{"lan": {}}
	saveApp(onDomain)
	os.MkdirAll(appDevDir("payments"), 0o700)
	os.WriteFile(appHTTPSDomainFile("payments"), []byte("apps.example.com\n"), 0o600)

	named := testAppConfig()
	named.Name, named.Channel = "orders", "C07ORDERS1"
	named.Addresses, named.Names = appAddressesNames, &appNames{Production: "orders.example.com", Preview: "stage.orders.example.com", Dev: "dev.orders.example.com"}
	named.Entrances = map[string]appEntranceUse{"lan": {Dev: true}, "proxy": {}}
	writeTestApp(t, named)

	host := testAppConfig()
	host.Name, host.Channel, host.Addresses = "shop", "C07SHOP001", "shop.example.com"
	host.Entrances = map[string]appEntranceUse{"proxy": {}}
	writeTestApp(t, host)

	// A second app named the same as the first's production: the first,
	// by name, keeps it.
	same := testAppConfig()
	same.Name, same.Channel = "zebra", "C07ZEBRA01"
	same.Addresses, same.Names = appAddressesNames, &appNames{Production: "orders.example.com", Preview: "z1.example.com", Dev: "z2.example.com"}
	same.Entrances = map[string]appEntranceUse{"lan": {}}
	writeTestApp(t, same)

	table := netEntranceRoutes()
	want := map[string]map[string]netEntranceRoute{
		"lan": {
			"payments.apps.example.com":         {"payments", appSlotProduction},
			"payments-stage.apps.example.com":   {"payments", appSlotPreview},
			"payments-preview.apps.example.com": {"payments", appSlotPreview},
			"orders.example.com":                {"orders", appSlotProduction},
			"stage.orders.example.com":          {"orders", appSlotPreview},
			"dev.orders.example.com":            {"orders", appAddressDev},
			"z1.example.com":                    {"zebra", appSlotPreview},
		},
		"proxy": {
			"orders.example.com":       {"orders", appSlotProduction},
			"stage.orders.example.com": {"orders", appSlotPreview},
			"shop.example.com":         {"shop", appSlotProduction},
		},
	}
	for entrance, names := range want {
		if len(table[entrance]) != len(names) {
			t.Errorf("%s: %v", entrance, table[entrance])
		}
		for name, route := range names {
			if table[entrance][name] != route {
				t.Errorf("%s %s: %+v, want %+v", entrance, name, table[entrance][name], route)
			}
		}
	}
	if _, ok := table["lan"]["payments-dev.apps.example.com"]; ok {
		t.Error("the dev page without --dev")
	}
}

// writeTestApp is another app on the test machine, with its link.
func writeTestApp(t *testing.T, config appConfig) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "app-"+config.Name)
	os.MkdirAll(dir, 0o700)
	os.MkdirAll(appsDir(), 0o700)
	if err := os.Symlink(dir, filepath.Join(appsDir(), config.Name)); err != nil {
		t.Fatal(err)
	}
	if err := saveApp(config); err != nil {
		t.Fatal(err)
	}
}

// Behind a proxy the entrance trusts, the visitor is the last address
// before it in X-Forwarded-For, and https is what it says; from anyone
// else, the connection's address, and the headers count for nothing.
func TestNetEntranceClient(t *testing.T) {
	trusted := netExposePrefixes([]string{"10.0.0.5/32", "10.0.0.6/32"})
	for _, test := range []struct {
		remote, forwarded, proto string
		tls                      bool
		want                     string
		https                    bool
	}{
		{"10.0.0.77:5000", "203.0.113.9", "https", false, "10.0.0.77", false},
		{"10.0.0.77:5000", "", "", true, "10.0.0.77", true},
		{"10.0.0.5:5000", "203.0.113.9, 10.0.0.31", "https", false, "10.0.0.31", true},
		{"10.0.0.5:5000", "203.0.113.9, 10.0.0.31, 10.0.0.6", "http", false, "10.0.0.31", false},
		{"10.0.0.5:5000", "", "", false, "10.0.0.5", false},
		{"10.0.0.5:5000", "nonsense, 10.0.0.31", "", false, "10.0.0.31", false},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = test.remote
		if test.forwarded != "" {
			r.Header.Set("X-Forwarded-For", test.forwarded)
		}
		r.Header.Set("X-Forwarded-Proto", test.proto)
		if test.tls {
			r.TLS = &tls.ConnectionState{}
		}
		ip, https := netEntranceClient(r, trusted)
		if ip.String() != test.want || https != test.https {
			t.Errorf("%+v: %s %v", test, ip, https)
		}
	}
}

// The allowed networks: others are closed at once.
func TestNetEntranceAllowListener(t *testing.T) {
	raw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	for _, test := range []struct {
		allowed []string
		answers bool
	}{{nil, true}, {[]string{"127.0.0.0/8"}, true}, {[]string{"10.0.0.0/8"}, false}} {
		listener := netEntranceAllowListener{Listener: raw, allowed: netExposePrefixes(test.allowed)}
		accepted := make(chan net.Conn, 1)
		go func() {
			conn, err := listener.Accept()
			if err == nil {
				accepted <- conn
			}
		}()
		conn, err := net.Dial("tcp", raw.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		select {
		case c := <-accepted:
			if !test.answers {
				t.Errorf("%v let 127.0.0.1 in", test.allowed)
			}
			c.Close()
		case <-time.After(300 * time.Millisecond):
			if test.answers {
				t.Errorf("%v closed 127.0.0.1", test.allowed)
			}
			conn.SetReadDeadline(time.Now().Add(time.Second))
			if _, err := conn.Read(make([]byte, 1)); err == nil {
				t.Errorf("%v: the connection stayed open", test.allowed)
			}
			// The listener waits for the next; this one lets it go.
			raw.(*net.TCPListener).SetDeadline(time.Now())
			time.Sleep(50 * time.Millisecond)
			raw.(*net.TCPListener).SetDeadline(time.Time{})
		}
		conn.Close()
	}
}

// A request through an entrance: its name finds the app, and the app's
// service gets the entrance, its gate, the address, the visitor, and
// https, none of which the visitor can set; a name no app has, or one the
// connection wasn't made for, goes nowhere.
func TestNetEntranceHandler(t *testing.T) {
	setupEntranceTest(t)
	config := testAppConfig()
	config.Entrances = map[string]appEntranceUse{"lan": {}}
	saveApp(config)
	os.MkdirAll(appDevDir("payments"), 0o700)
	os.WriteFile(appHTTPSDomainFile("payments"), []byte("apps.example.com\n"), 0o600)

	os.MkdirAll(appEntranceDir("payments"), 0o700)
	listener, err := listenUnix(appEntranceSocket("payments"))
	if err != nil {
		t.Fatal(err)
	}
	service := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "host=%s path=%s entrance=%s address=%s gate=%s client=%s proto=%s xff=%q",
			r.Host, r.URL.Path, r.Header.Get(appEntranceHeader), r.Header.Get(appEntranceAddressHeader), r.Header.Get(appEntranceGateHeader),
			r.Header.Get(appEntranceClientHeader), r.Header.Get(appEntranceProtoHeader), r.Header.Get("X-Forwarded-For"))
	})}
	go service.Serve(listener)
	defer service.Close()

	server := &netEntranceServer{log: io.Discard}
	server.refresh()
	entrance := netEntrance{Name: "lan", Listen: "10.0.0.10:443"}
	handler := server.handler(entrance)
	request := func(host, serverName string, header ...string) (int, string) {
		r := httptest.NewRequest(http.MethodGet, "https://"+host+"/orders", nil)
		r.RemoteAddr = "10.0.0.77:5123"
		r.TLS = &tls.ConnectionState{ServerName: serverName}
		for i := 0; i+1 < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	code, body := request("Payments-Stage.apps.example.com", "payments-stage.apps.example.com",
		appEntranceGateHeader, netEntranceGateApp, appEntranceClientHeader, "1.2.3.4", "X-Forwarded-For", "1.2.3.4")
	if code != http.StatusOK || body != `host=Payments-Stage.apps.example.com path=/orders entrance=lan address=preview gate=signin client=10.0.0.77 proto=https xff=""` {
		t.Fatal(code, body)
	}
	if code, body := request("elsewhere.apps.example.com", "elsewhere.apps.example.com"); code != http.StatusMisdirectedRequest || !strings.Contains(body, "Nothing here") {
		t.Fatal(code, body)
	}
	if code, _ := request("payments.apps.example.com", "orders.apps.example.com"); code != http.StatusMisdirectedRequest {
		t.Fatal("a connection for another name:", code)
	}
	// Through another entrance, the app isn't there.
	if code, _ := (func() (int, string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "https://payments.apps.example.com/", nil)
		server.handler(netEntrance{Name: "proxy"}).ServeHTTP(w, r)
		return w.Code, w.Body.String()
	})(); code != http.StatusMisdirectedRequest {
		t.Fatal("through an entrance the app isn't on:", code)
	}
	// The app's service is down: a page that says so.
	service.Close()
	os.Remove(appEntranceSocket("payments"))
	if code, body := request("payments.apps.example.com", "payments.apps.example.com"); code != http.StatusBadGateway || !strings.Contains(body, "App payments isn't running") {
		t.Fatal(code, body)
	}
}

// The app's service takes a request from an entrance to the relay for its
// gate and address, as the app allows, with the visitor's address and
// https; never the dev page unless the app has it on the entrance.
func TestAppEntranceHandler(t *testing.T) {
	setupEntranceTest(t)
	b := newAppTestBroker(t)
	config, _ := loadApp("payments")
	config.Entrances = map[string]appEntranceUse{"lan": {}}
	saveApp(config)
	relays := map[string]map[string]http.Handler{}
	for _, gate := range []string{netEntranceGateSignIn, netEntranceGateApp} {
		relays[gate] = map[string]http.Handler{}
		for _, address := range []string{appSlotProduction, appSlotPreview, appAddressDev} {
			gate, address := gate, address
			relays[gate][address] = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				tlsOn := r.TLS != nil
				fmt.Fprintf(w, "%s %s remote=%s tls=%v leftover=%q%q", gate, address, r.RemoteAddr, tlsOn, r.Header.Get(appEntranceHeader), r.Header.Get("X-Forwarded-For"))
			})
		}
	}
	handler := b.entranceHandler(relays)
	send := func(header ...string) (int, string) {
		r := httptest.NewRequest(http.MethodGet, "http://payments.apps.example.com/", nil)
		r.RemoteAddr = "@"
		r.Header.Set("X-Forwarded-For", "6.6.6.6")
		for i := 0; i+1 < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	if _, body := send(appEntranceHeader, "lan", appEntranceAddressHeader, appSlotProduction, appEntranceGateHeader, "app",
		appEntranceClientHeader, "10.0.0.77", appEntranceProtoHeader, "https"); body != `app production remote=10.0.0.77:0 tls=true leftover=""""` {
		t.Fatal(body)
	}
	// A gate hi doesn't know asks for a sign-in; plain http is plain.
	if _, body := send(appEntranceHeader, "lan", appEntranceAddressHeader, appSlotPreview, appEntranceGateHeader, "open"); body != `signin preview remote=@ tls=false leftover=""""` {
		t.Fatal(body)
	}
	for _, header := range [][]string{
		{appEntranceHeader, "lan", appEntranceAddressHeader, appAddressDev},
		{appEntranceHeader, "proxy", appEntranceAddressHeader, appSlotProduction},
		{appEntranceHeader, "lan", appEntranceAddressHeader, "elsewhere"},
	} {
		if code, _ := send(header...); code != http.StatusNotFound {
			t.Errorf("%v: %d", header, code)
		}
	}
	config.Entrances = map[string]appEntranceUse{"lan": {Dev: true}}
	saveApp(config)
	if _, body := send(appEntranceHeader, "lan", appEntranceAddressHeader, appAddressDev); !strings.HasPrefix(body, "signin dev") {
		t.Fatal(body)
	}

	// The relay with the signin gate asks for a sign-in though the app has
	// none of its own; the app-gate one doesn't.
	// A counter of the test's own: none that writes after the test ends.
	b.usage = map[string]*usageCounter{appSlotProduction: newUsageCounter(t.TempDir())}
	for _, signIn := range []bool{true, false} {
		relay := httptest.NewServer(b.internalRelay(context.Background(), appSlotProduction, signIn))
		response, _ := fetchPage(t, relay.URL+"/orders", "document")
		relay.Close()
		if asked := response.StatusCode == http.StatusSeeOther && response.Header.Get("Location") == "/__hi/sign-in?next=%2Forders"; asked != signIn {
			t.Errorf("sign-in %v: %s %v", signIn, response.Status, response.Header)
		}
	}
}

// Through an entrance that asks for a sign-in, an app with none of its own
// lets in the Slack workspace's members; its own rule stays its own, and
// its NetBird peer still asks only by it.
func TestAppUsersRuleThroughAnEntrance(t *testing.T) {
	setupEntranceTest(t)
	settings := loadAppsSettings()
	settings.Entrances = []netEntrance{{Name: "lan", Listen: "10.0.0.10:443"}, {Name: "office", Listen: "10.0.0.10:8443", Gate: netEntranceGateApp, Allow: []string{"10.0.0.0/8"}}}
	saveAppsSettings(settings)
	config := testAppConfig()
	if rule := appUsersRuleIn(config, appSlotProduction); rule != nil {
		t.Fatal("on no entrance:", rule)
	}
	config.Entrances = map[string]appEntranceUse{"office": {}}
	if rule := appUsersRuleIn(config, appSlotProduction); rule != nil {
		t.Fatal("an entrance with the app's own sign-in:", rule)
	}
	config.Entrances["lan"] = appEntranceUse{}
	if rule := appUsersRuleIn(config, appSlotProduction); rule == nil || rule.Who != appUsersWorkspace {
		t.Fatal(rule)
	}
	// The owners and hi app users hear that "no sign-in" isn't so there.
	if names := appSignInEntrances(config); !slices.Equal(names, []string{"lan"}) {
		t.Fatal(names)
	}
	if text := appUsersText(config); !strings.Contains(text, "Production: no sign-in") || !strings.Contains(text, "Through entrance lan, people sign in anyway") {
		t.Fatal(text)
	}
	if view := (&appBroker{team: "payments"}).usersView(config); !slices.Equal(view.Entrances, []string{"lan"}) {
		t.Fatalf("%+v", view)
	}
	config.Entrances = map[string]appEntranceUse{"office": {}}
	if view := (&appBroker{team: "payments"}).usersView(config); view.Entrances != nil || strings.Contains(appUsersText(config), "Through") {
		t.Fatalf("an entrance with the app's own sign-in: %+v", view)
	}
	config.Entrances["lan"] = appEntranceUse{}
	appSetUsersRule(&config, appSlotProduction, &appUsersRule{Who: appUsersChannel})
	if rule := appUsersRuleIn(config, appSlotProduction); rule.Who != appUsersChannel {
		t.Fatal(rule)
	}
	b := newAppTestBroker(t)
	saved, _ := loadApp("payments")
	saved.Entrances = map[string]appEntranceUse{"lan": {}}
	saveApp(saved)
	if b.usersOn(appSlotProduction) {
		t.Fatal("the peer asks for a sign-in")
	}
}

// hi app entrances: on and off, with the records to ask for.
func TestAppEntrancesCommand(t *testing.T) {
	setupEntranceTest(t)
	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := appEntrancesCommand(args, &out)
		return out.String(), err
	}
	if _, err := run("payments", "lan", "on"); err == nil || !strings.Contains(err.Error(), "no entrance lan") {
		t.Fatal(err)
	}
	if _, err := entranceCommand(t, "add", "lan", "--listen", "eth1:443"); err != nil {
		t.Fatal(err)
	}
	if _, err := run("payments", "lan", "on"); err == nil || !strings.Contains(err.Error(), "has none yet") {
		t.Fatal("no names yet:", err)
	}
	os.MkdirAll(appDevDir("payments"), 0o700)
	os.WriteFile(appHTTPSDomainFile("payments"), []byte("apps.example.com\n"), 0o600)
	out, err := run("payments", "lan", "on")
	if err != nil || !strings.Contains(out, "payments's production and Stage are on entrance lan within a minute.") ||
		!strings.Contains(out, "  payments.apps.example.com          A  10.0.0.10\n") ||
		!strings.Contains(out, "  payments-preview.apps.example.com  A  10.0.0.10\n") ||
		!strings.Contains(out, "the members of the Slack workspace sign in") {
		t.Fatal(err, out)
	}
	if config, _ := loadApp("payments"); config.Entrances["lan"].Dev {
		t.Fatal("the dev page without --dev")
	}
	if out, _ := run("payments", "lan", "on", "--dev"); !strings.Contains(out, "payments-dev.apps.example.com") {
		t.Fatal(out)
	}
	if out, _ := run("payments"); !strings.Contains(out, "lan  eth1:443 (10.0.0.10:443), https") || !strings.Contains(out, "Dev page    payments-dev.apps.example.com") {
		t.Fatal(out)
	}
	if out, err := run("payments", "lan", "off"); err != nil || !strings.Contains(out, "off entrance lan") {
		t.Fatal(err, out)
	}
	if config, _ := loadApp("payments"); config.Entrances != nil {
		t.Fatalf("%+v", config.Entrances)
	}
	if _, err := run("payments", "peer", "on"); err == nil {
		t.Fatal("on the peer, which it always is")
	}
}

// An entrance that ends TLS, end to end: a real listener with a
// certificate, the name, and the app's socket.
func TestNetEntranceServesTLS(t *testing.T) {
	setupEntranceTest(t)
	config := testAppConfig()
	config.Entrances = map[string]appEntranceUse{"lan": {}}
	saveApp(config)
	os.MkdirAll(appDevDir("payments"), 0o700)
	os.WriteFile(appHTTPSDomainFile("payments"), []byte("apps.example.com\n"), 0o600)
	os.MkdirAll(appEntranceDir("payments"), 0o700)
	socket, err := listenUnix(appEntranceSocket("payments"))
	if err != nil {
		t.Fatal(err)
	}
	app := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s via %s from %s", r.Host, r.Header.Get(appEntranceProtoHeader), r.Header.Get(appEntranceClientHeader))
	})}
	go app.Serve(socket)
	defer app.Close()

	cert := appTestCert(t, "*.apps.example.com")
	server := &netEntranceServer{log: io.Discard, certificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return &cert, nil }}
	server.refresh()
	free, _ := net.Listen("tcp", "127.0.0.1:0")
	port := free.Addr().(*net.TCPAddr).Port
	free.Close()
	entrance := netEntrance{Name: "lan", Listen: fmt.Sprintf("127.0.0.1:%d", port)}
	listeners, err := server.listen(entrance, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: listeners[0].handler}
	go srv.Serve(listeners[0].listener)
	defer srv.Close()
	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true, ServerName: "payments.apps.example.com"},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, listeners[0].listener.Addr().String())
		},
	}}
	response, err := client.Get("https://payments.apps.example.com/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if string(body) != "payments.apps.example.com via https from 127.0.0.1" {
		t.Fatal(string(body))
	}
}
