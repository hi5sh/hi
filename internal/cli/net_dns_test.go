package cli

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/caddyserver/certmagic"
	"golang.org/x/net/dns/dnsmessage"
)

// dnsTestMachine is an app on a machine with a domain, a NetBird peer at
// 100.100.14.131, an entrance lan at 10.0.0.10, and a NetBird zone kept
// by hand, which NetBird's resolver answers from.
type dnsTestMachine struct {
	b       *appTestBroker
	dns     *appTestDNS
	netbird map[string][]netip.Addr // the NetBird zone, as its resolver answers
	fail    bool                    // the resolver doesn't answer
	mu      sync.Mutex
}

func setupDNSTest(t *testing.T) *dnsTestMachine {
	t.Helper()
	b, _ := appTestDevPage(t)
	useTestEntranceMachine(t)
	m := &dnsTestMachine{b: b, dns: &appTestDNS{}, netbird: map[string][]netip.Addr{}}
	hiTestDNS = m.dns
	saveHiDomain(hiDomain{Domain: "dev.example.com", Zone: "example.com", Provider: "test", Set: time.Now()})
	os.MkdirAll(filepath.Join(appDevDir("payments"), "netbird"), 0o700)
	os.WriteFile(filepath.Join(appDevDir("payments"), "netbird", "default.json"), []byte("{}"), 0o600)
	savedIP, savedIssue, savedResolver, savedLookup := appPeerIP, appHTTPSIssue, netDNSNetBirdResolver, netDNSLookup
	appPeerIP = func(string) (netip.Addr, error) { return netip.MustParseAddr("100.100.14.131"), nil }
	appHTTPSIssue = func(context.Context, hiDomain, hiDNSProvider) (*certmagic.Config, error) {
		return certmagic.NewDefault(), nil
	}
	netDNSNetBirdResolver = func() (string, error) { return "100.100.255.254:53", nil }
	netDNSLookup = func(ctx context.Context, server, name string) ([]netip.Addr, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if server != "100.100.255.254:53" || m.fail {
			return nil, errors.New("no answer")
		}
		return m.netbird[name], nil
	}
	b.peerRestart = func() {}
	t.Cleanup(func() {
		hiTestDNS, hiTestDNSKinds = nil, nil
		appPeerIP, appHTTPSIssue, netDNSNetBirdResolver, netDNSLookup = savedIP, savedIssue, savedResolver, savedLookup
	})
	// The app's names on the domain, as before views.
	if err := b.applyHTTPS(); err != nil {
		t.Fatal(err)
	}
	return m
}

// public is where the machine domain's zone leads each name: "" for none.
func (m *dnsTestMachine) public() map[string]string {
	at := map[string]string{}
	for _, rr := range appTestDNSOf(m.dns, "A") {
		at[rr.Name] = rr.Data
	}
	return at
}

func (m *dnsTestMachine) inNetBird(names ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, name := range names {
		m.netbird[name+".dev.example.com"] = []netip.Addr{netip.MustParseAddr("100.100.14.131")}
	}
}

func dnsCommand(t *testing.T, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := runNetDNS(args, strings.NewReader(""), &out, &out); err != nil {
		t.Fatalf("hi net dns %s: %v\n%s", strings.Join(args, " "), err, out.String())
	}
	return out.String()
}

const dnsTestPeer, dnsTestLAN = "100.100.14.131", "10.0.0.10"

// The setup of an office: the public zone leads to the office network,
// a NetBird zone to the peers. Each name moves only once the NetBird zone
// has it, and moves back at once.
func TestDNSViewsMoveInOrder(t *testing.T) {
	m := setupDNSTest(t)
	// Before any view: as before, every name at the peer.
	all := map[string]string{"payments.dev": dnsTestPeer, "payments-stage.dev": dnsTestPeer, "payments-preview.dev": dnsTestPeer, "payments-dev.dev": dnsTestPeer}
	if got := m.public(); !mapsEqual(got, all) {
		t.Fatal(got)
	}
	if out := squashSpaces(dnsCommand(t)); !strings.Contains(out, "public hi writes them: zone example.com at test (hi net domain) peer") {
		t.Fatal(out)
	}

	out := dnsCommand(t, "add", "vpn", "--by-hand", "--netbird", "--check-with", "netbird")
	if !strings.Contains(out, "View vpn is by hand, in NetBird's DNS zone example.com, leading to peer.") {
		t.Fatal(out)
	}
	if _, err := entranceCommand(t, "add", "lan", "--listen", "eth1:443"); err != nil {
		t.Fatal(err)
	}
	var said bytes.Buffer
	if err := appEntrancesCommand([]string{"payments", "lan", "on"}, &said); err != nil {
		t.Fatal(err)
	}
	if out := dnsCommand(t, "point", "public", "lan"); !strings.Contains(out, "the apps on entrance lan lead to it (payments)") || !strings.Contains(out, "once vpn has its record") {
		t.Fatal(out)
	}

	// The NetBird zone has none yet: everything stays at the peer, and
	// the app waits for vpn.
	if err := m.b.applyHTTPS(); err != nil {
		t.Fatal(err)
	}
	if got := m.public(); !mapsEqual(got, all) || !slices.Equal(appDNSWaiting("payments"), []string{"vpn"}) {
		t.Fatal(got, appDNSWaiting("payments"))
	}
	show := squashSpaces(dnsCommand(t, "show", "vpn"))
	for _, want := range []string{"DNS → Zones → example.com", "and to a group with this machine's own peer", "payments.dev A 100.100.14.131 300 missing", "payments waits for its records here"} {
		if !strings.Contains(show, want) {
			t.Fatalf("%q isn't in:\n%s", want, show)
		}
	}
	var entrances bytes.Buffer
	appEntrancesCommand([]string{"payments"}, &entrances)
	if !strings.Contains(entrances.String(), "wait for their records in vpn") {
		t.Fatal(entrances.String())
	}

	// Production's and Stage's names in the NetBird zone: they move to the
	// office network. The dev page, not on lan, stays at the peer.
	m.inNetBird("payments", "payments-stage")
	m.b.applyHTTPS()
	want := map[string]string{"payments.dev": dnsTestLAN, "payments-stage.dev": dnsTestLAN, "payments-preview.dev": dnsTestPeer, "payments-dev.dev": dnsTestPeer}
	if got := m.public(); !mapsEqual(got, want) || !slices.Equal(appDNSWaiting("payments"), []string{"vpn"}) {
		t.Fatal(got, appDNSWaiting("payments"))
	}
	m.inNetBird("payments-preview")
	if err := m.b.applyHTTPS(); err != nil {
		t.Fatal(err)
	}
	want["payments-preview.dev"] = dnsTestLAN
	if got := m.public(); !mapsEqual(got, want) || appDNSWaiting("payments") != nil {
		t.Fatal(got, appDNSWaiting("payments"))
	}
	if marks := appTestDNSOf(m.dns, "TXT"); len(marks) != 4 {
		t.Fatalf("%+v", marks)
	}
	// NetBird's resolver doesn't answer a minute: nothing moves back.
	m.fail = true
	sets := m.dns.sets
	if err := m.b.applyHTTPS(); err != nil || !mapsEqual(m.public(), want) || m.dns.sets != sets {
		t.Fatal(err, m.public(), m.dns.sets)
	}
	m.fail = false

	// Off lan: back at the peer at once, waiting for nobody.
	if err := appEntrancesCommand([]string{"payments", "lan", "off"}, &said); err != nil {
		t.Fatal(err)
	}
	m.b.applyHTTPS()
	if got := m.public(); !mapsEqual(got, all) || appDNSWaiting("payments") != nil {
		t.Fatal(got)
	}
	// An entrance a view leads to can't go.
	dnsCommand(t, "point", "public", "lan")
	if _, err := entranceCommand(t, "rm", "lan"); err == nil || !strings.Contains(err.Error(), "hi net dns point public peer first") {
		t.Fatal(err)
	}
}

// A view kept by hand with nothing to check it with: the admin's word.
func TestDNSViewsDone(t *testing.T) {
	m := setupDNSTest(t)
	dnsCommand(t, "add", "vpn", "--by-hand", "--zone", "dev.example.com")
	entranceCommand(t, "add", "lan", "--listen", "eth1:443")
	appEntrancesCommand([]string{"payments", "lan", "on", "--dev"}, &bytes.Buffer{})
	dnsCommand(t, "point", "public", "lan")
	m.b.applyHTTPS()
	if m.public()["payments.dev"] != dnsTestPeer {
		t.Fatal(m.public())
	}
	show := squashSpaces(dnsCommand(t, "show", "vpn"))
	if !strings.Contains(show, " payments.dev.example.com A 100.100.14.131 add it") || !strings.Contains(show, "Once they are there: hi net dns done vpn") {
		t.Fatal(show)
	}
	if out := dnsCommand(t, "done", "vpn"); !strings.Contains(out, "View vpn has its 4 records") {
		t.Fatal(out)
	}
	m.b.applyHTTPS()
	if got := m.public(); got["payments.dev"] != dnsTestLAN || got["payments-dev.dev"] != dnsTestLAN || appDNSWaiting("payments") != nil {
		t.Fatal(got)
	}
	if show := dnsCommand(t, "show", "vpn"); !strings.Contains(show, "there (hi net dns done)") {
		t.Fatal(show)
	}
	// done is for views kept by hand.
	var out bytes.Buffer
	if err := runNetDNS([]string{"done", "public"}, nil, &out, &out); err == nil {
		t.Fatal("done for a view hi writes")
	}
}

// An admin vouches for one app's records when hi can't check them, such
// as a machine whose own peer doesn't get the NetBird zone; the other
// records the admin vouched for stay.
func TestDNSViewsDoneForOneApp(t *testing.T) {
	m := setupDNSTest(t)
	m.fail = true
	dnsCommand(t, "add", "vpn", "--by-hand", "--netbird", "--zone", "dev.example.com", "--check-with", "netbird")
	entranceCommand(t, "add", "lan", "--listen", "eth1:443")
	appEntrancesCommand([]string{"payments", "lan", "on"}, &bytes.Buffer{})
	dnsCommand(t, "point", "public", "lan")
	m.b.applyHTTPS()
	if m.public()["payments.dev"] != dnsTestPeer {
		t.Fatal(m.public())
	}
	if show := dnsCommand(t, "show", "vpn"); !strings.Contains(show, "payments waits for its records here before its names move elsewhere. Once they are there: hi net dns done vpn payments") {
		t.Fatal(show)
	}
	settings := loadAppsSettings()
	settings.DNSViews[len(settings.DNSViews)-1].Done = []string{"payments.dev.example.com 100.100.9.9", "orders.dev.example.com 100.100.1.1"}
	saveAppsSettings(settings)
	if out := dnsCommand(t, "done", "vpn", "payments"); !strings.Contains(out, "View vpn has the 4 records of payments") {
		t.Fatal(out)
	}
	view, _ := netDNSViewNamed(loadAppsSettings().DNSViews, "vpn")
	if len(view.Done) != 5 || view.Done[0] != "orders.dev.example.com 100.100.1.1" || slices.Contains(view.Done, "payments.dev.example.com 100.100.9.9") {
		t.Fatal(view.Done)
	}
	m.b.applyHTTPS()
	if got := m.public(); got["payments.dev"] != dnsTestLAN || appDNSWaiting("payments") != nil {
		t.Fatal(got)
	}
	var out bytes.Buffer
	if err := runNetDNS([]string{"done", "vpn", "nobody"}, nil, &out, &out); err == nil {
		t.Fatal("done for an app the machine doesn't have")
	}
}

// A second provider, such as the office's DNS server: hi writes it, before
// the public zone moves, and takes its records out with the view.
func TestDNSViewsSecondProvider(t *testing.T) {
	m := setupDNSTest(t)
	office := &appTestDNS{}
	hiTestDNSKinds = map[string]hiDNSProvider{"test-office": office}
	entranceCommand(t, "add", "lan", "--listen", "eth1:443")
	appEntrancesCommand([]string{"payments", "lan", "on"}, &bytes.Buffer{})
	out := dnsCommand(t, "add", "office", "--provider", "test-office", "--zone", "dev.example.com")
	if !strings.Contains(out, "View office is hi writes them: zone dev.example.com at test-office, leading to peer.") {
		t.Fatal(out)
	}
	dnsCommand(t, "point", "office", "lan")
	if err := m.b.applyHTTPS(); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, rr := range appTestDNSOf(office, "A") {
		got[rr.Name] = rr.Data
	}
	if !mapsEqual(got, map[string]string{"payments": dnsTestLAN, "payments-stage": dnsTestLAN, "payments-preview": dnsTestLAN}) {
		t.Fatal(got)
	}
	// The public zone stays at the peers: it points there.
	if m.public()["payments.dev"] != dnsTestPeer {
		t.Fatal(m.public())
	}
	if show := squashSpaces(dnsCommand(t, "show", "office")); !strings.Contains(show, "payments.dev.example.com A 10.0.0.10 there") {
		t.Fatal(show)
	}
	if out := dnsCommand(t, "rm", "office"); !strings.Contains(out, "with the records hi wrote there") || len(appTestDNSOf(office, "A")) != 0 || len(appTestDNSOf(office, "TXT")) != 0 {
		t.Fatal(out, appTestDNSOf(office, "A"))
	}
}

// What a view is, and isn't, said in words before anything is kept.
func TestDNSViewsAddRefuses(t *testing.T) {
	setupDNSTest(t)
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"add", "vpn"}, "one of --domain, --provider <kind>, or --by-hand"},
		{[]string{"add", "vpn", "--by-hand", "--domain"}, "one of --domain"},
		{[]string{"add", "vpn", "--domain", "--netbird"}, "for a view kept by hand"},
		{[]string{"add", "vpn", "--by-hand", "--zone", "other.org"}, "isn't in the zone other.org"},
		{[]string{"add", "vpn", "--by-hand", "--check-with", "resolver"}, "netbird or a DNS server's address"},
		{[]string{"add", "VPN", "--by-hand"}, "lowercase"},
		{[]string{"point", "vpn", "lan"}, "no view vpn"},
		{[]string{"point", "public", "lan"}, "no entrance lan"},
		{[]string{"rm", "public"}, "hi net domain --unset"},
	} {
		var out bytes.Buffer
		if err := runNetDNS(test.args, strings.NewReader(""), &out, &out); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%v: %v", test.args, err)
		}
	}
	// An entrance behind a proxy has no address of its own for records.
	entranceCommand(t, "add", "proxy", "--listen", "10.0.0.10:8080", "--tls", "none")
	var out bytes.Buffer
	if err := runNetDNS([]string{"point", "public", "proxy"}, nil, &out, &out); err == nil || !strings.Contains(err.Error(), "behind a proxy") {
		t.Fatal(err)
	}
	if views := loadAppsSettings().DNSViews; len(views) != 0 {
		t.Fatalf("%+v", views)
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if b[key] != value {
			return false
		}
	}
	return true
}

// squashSpaces is text with each run of spaces one space: tables' columns
// move with their widest cell.
func squashSpaces(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.Join(strings.Fields(line), " ")
		if strings.HasPrefix(line, " ") {
			lines[i] = " " + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

// A check takes only the server's own answer: NetBird's resolver passes a
// name its zones don't have, or a zone the machine doesn't get, on to
// public DNS, which says nothing of the view.
func TestNetDNSLookupTakesOnlyTheZonesOwnAnswer(t *testing.T) {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			var query dnsmessage.Message
			if query.Unpack(buf[:n]) != nil {
				continue
			}
			name := query.Questions[0].Name.String()
			reply := dnsmessage.Message{Header: dnsmessage.Header{ID: query.Header.ID, Response: true, Authoritative: name == "payments.dev.example.com."},
				Questions: query.Questions,
				Answers: []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: query.Questions[0].Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 300},
					Body: &dnsmessage.AResource{A: [4]byte{100, 100, 14, 131}}}}}
			packed, _ := reply.Pack()
			conn.WriteTo(packed, from)
		}
	}()
	ips, err := netDNSLookup(context.Background(), conn.LocalAddr().String(), "payments.dev.example.com")
	if err != nil || len(ips) != 1 || ips[0].String() != "100.100.14.131" {
		t.Fatal(ips, err)
	}
	if ips, err := netDNSLookup(context.Background(), conn.LocalAddr().String(), "orders.dev.example.com"); !errors.Is(err, errNetDNSNotOwn) {
		t.Fatal("a passed-on answer counted:", ips, err)
	}
}
