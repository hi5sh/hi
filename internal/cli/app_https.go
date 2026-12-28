package cli

// A team's addresses on https, when the machine has a domain (hi net
// domain): the team's service keeps their names in the domain's DNS,
// pointing at the team's NetBird address, has the domain's wildcard
// certificate (certmagic, from Let's Encrypt over DNS-01, renewed as it
// nears its end), and answers TLS on a socket the team's peer passes its
// port 443 to, passing each name to its address. Once the names and the
// certificate are there, the links are https://<team>.<domain>/ for
// production, <team>-stage for Stage (<team>-preview too, its old name), and <team>-dev for the dev
// page, which the owners get in their DMs.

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
	"strings"
	"sync"
	"time"

	"github.com/caddyserver/certmagic"
	"go.uber.org/zap"
)

const (
	appHTTPSAddress = "https" // its internal socket's name
	appHTTPSPort    = 443
	appHTTPSTTL     = 5 * time.Minute
)

// appHTTPSDomainFile holds the domain the addresses are on over https,
// once their records and the certificate are there; the peer passes 443
// on, and the links are https, while it does.
func appHTTPSDomainFile(team string) string { return filepath.Join(appDevDir(team), "https-domain") }

// appHTTPSDomain is the domain the team's addresses are on over https, or
// "" while they have none.
func appHTTPSDomain(team string) string {
	data, err := os.ReadFile(appHTTPSDomainFile(team))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// appHTTPSHost is an address's https name, or "" while it has none.
func appHTTPSHost(team, address string) string {
	domain := appHTTPSDomain(team)
	if domain == "" {
		return ""
	}
	return hiDomain{Domain: domain}.addressName(team, address)
}

// appHTTPSHosts are all of an address's https names, its old ones too.
func appHTTPSHosts(team, address string) []string {
	domain := appHTTPSDomain(team)
	if domain == "" {
		return nil
	}
	return hiDomain{Domain: domain}.addressNames(team, address)
}

// appHTTPSAddresses are the addresses on https, each at its own name.
var appHTTPSAddresses = []string{appSlotProduction, appSlotPreview, appAddressDev}

// appHTTPSRecord is the records hi last set, so it sets them only when
// the peer's address or the names change.
type appHTTPSRecord struct {
	Names []string `json:"names"`
	IP    string   `json:"ip"`
	// Marked says the names have this machine's mark beside them
	// (net_domain_owner.go); records from before marks get one once.
	Marked bool `json:"marked,omitempty"`
	// Records are where each name leads, when they don't all lead to IP
	// (DNS views, app_dns.go).
	Records map[string]string `json:"records,omitempty"`
	// Mark is the id of the machine whose marks are beside the names:
	// this machine's, or, in a record that moved here with the app, the
	// machine it came from, whose marks this machine takes over.
	Mark string `json:"mark,omitempty"`
	Set  time.Time
}

func appHTTPSRecordFile(team string) string {
	return filepath.Join(appDevDir(team), "https-record.json")
}

// appHTTPSTakenFile is why the app's names aren't in the zone: another
// machine, or the IT team, has one.
func appHTTPSTakenFile(team string) string {
	return filepath.Join(appDevDir(team), "https-taken")
}

// appPeerIP is the team's peer's NetBird address; tests replace it.
var appPeerIP = func(team string) (netip.Addr, error) {
	engine, _, err := detectBoxEngine()
	if err != nil {
		return netip.Addr{}, err
	}
	status, err := boxNetbirdStatus(engine, appDevNetContainer(team))
	if err != nil {
		return netip.Addr{}, err
	}
	if !status.addr().IsValid() {
		return netip.Addr{}, errors.New("the peer's NetBird has no address yet")
	}
	return status.addr(), nil
}

// appHTTPSCerts is the broker's certificates: certmagic's, for the
// domain it was made for.
type appHTTPSCerts struct {
	mu     sync.Mutex
	domain hiDomain
	config *certmagic.Config
	ready  bool
	// chatApps has the certificate of the addresses of the chat's apps,
	// where there are some (chat_apps_door.go).
	chatApps *appHTTPSCerts
	// failed is when getting the certificate last failed: Let's Encrypt
	// takes few failures an hour, so the next try waits.
	failed time.Time
}

// appHTTPSRetry is how long after a failure hi tries for the certificate
// again.
const appHTTPSRetry = 30 * time.Minute

// appHTTPSIssue has the certificate for a domain: certmagic's, on the
// machine's shared storage; tests replace it.
var appHTTPSIssue = func(ctx context.Context, domain hiDomain, dns hiDNSProvider) (*certmagic.Config, error) {
	return hiManageCert(ctx, "*."+domain.Domain, hiCertsDir(), func(config *certmagic.Config) certmagic.Issuer {
		logger := zap.NewNop()
		return certmagic.NewACMEIssuer(config, certmagic.ACMEIssuer{
			CA: certmagic.LetsEncryptProductionCA, Email: domain.Email, Agreed: true, DisableHTTPChallenge: true, DisableTLSALPNChallenge: true, Logger: logger,
			// No resolvers of hi's own: certmagic then asks the zone's own
			// servers whether the challenge is there. A public resolver may
			// remember the name was missing for the zone's negative TTL (three
			// hours at Gandi), longer than the wait (quarry, 2026-10-26).
			DNS01Solver: &certmagic.DNS01Solver{DNSManager: certmagic.DNSManager{DNSProvider: dns, PropagationTimeout: 10 * time.Minute, Logger: logger}},
		})
	})
}

// hiManageCert has a name's certificate, from the storage or its issuer,
// and keeps it renewed. A renewal that fails takes no address down: the
// certificate it was for goes on while it is valid.
func hiManageCert(ctx context.Context, name, storage string, issuer func(*certmagic.Config) certmagic.Issuer) (*certmagic.Config, error) {
	try := func(plain bool) (*certmagic.Config, func(), error) {
		logger := zap.NewNop()
		var config *certmagic.Config
		cache := certmagic.NewCache(certmagic.CacheOptions{
			GetConfigForCert: func(certmagic.Certificate) (*certmagic.Config, error) { return config, nil },
			Logger:           logger,
		})
		config = certmagic.New(cache, certmagic.Config{Storage: &certmagic.FileStorage{Path: storage}, Logger: logger, DisableARI: plain})
		config.Issuers = []certmagic.Issuer{issuer(config)}
		return config, cache.Stop, config.ManageSync(ctx, []string{name})
	}
	config, stop, err := try(false)
	if err == nil {
		return config, nil
	}
	stop()
	if !hiCertStored(ctx, config, name) {
		return nil, err // there was none to renew
	}
	// Let's Encrypt lets only the account that got a certificate say that
	// another one replaces it, and the account changes with hi net domain
	// --email: so once more as a new one.
	config, stop, err = try(true)
	if err == nil {
		return config, nil
	}
	if hiCertStored(ctx, config, name) {
		// certmagic goes on trying.
		fmt.Fprintf(os.Stderr, "hi: the certificate for %s isn't renewed yet, and the one it has goes on: %v\n", name, err)
		return config, nil
	}
	stop()
	return nil, err
}

// hiCertStored is whether the storage has a certificate for the name that
// is still valid.
func hiCertStored(ctx context.Context, config *certmagic.Config, name string) bool {
	cert, err := config.CacheManagedCertificate(ctx, name)
	return err == nil && !cert.Empty() && !cert.Expired()
}

// ensure has the domain's certificate, from the machine's storage or from
// Let's Encrypt, and says whether it has it: not yet while it waits after
// a failure. The entrances' service (net_entrance_serve.go) keeps its own
// the same way, on the same storage.
func (c *appHTTPSCerts) ensure(ctx context.Context, domain hiDomain, dns hiDNSProvider) (bool, error) {
	c.mu.Lock()
	config, failed := c.config, c.failed
	same := c.domain.Domain == domain.Domain && c.domain.Provider == domain.Provider && c.domain.Email == domain.Email
	c.mu.Unlock()
	if config != nil && same {
		return true, nil
	}
	if time.Since(failed) < appHTTPSRetry {
		return false, nil
	}
	config, err := appHTTPSIssue(ctx, domain, dns)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.failed = time.Now()
		return false, fmt.Errorf("the certificate for *.%s (hi tries again in %s): %w", domain.Domain, appHTTPSRetry, err)
	}
	c.config, c.domain, c.ready = config, domain, true
	return true, nil
}

// forget drops the certificate: the machine has no domain any more.
func (c *appHTTPSCerts) forget() {
	c.mu.Lock()
	c.config, c.ready = nil, false
	c.mu.Unlock()
}

// getCertificate answers the TLS handshake with the domain's certificate.
func (c *appHTTPSCerts) getCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	c = c.forName(hello.ServerName)
	c.mu.Lock()
	config := c.config
	c.mu.Unlock()
	if config == nil {
		return nil, errors.New("no certificate yet")
	}
	return config.GetCertificate(hello)
}

// keepHTTPS has the team's addresses on https while the machine has a
// domain, and back on their NetBird name when it hasn't, every minute.
func (b *appBroker) keepHTTPS(done <-chan struct{}, stderr io.Writer) {
	for {
		if err := b.applyHTTPS(); err != nil {
			fmt.Fprintf(stderr, "hi: the app's addresses on https: %v\n", err)
		}
		select {
		case <-done:
			return
		case <-time.After(time.Minute):
		}
	}
}

// applyHTTPS does one round of keepHTTPS: the records, the certificate,
// then the peer and the links.
func (b *appBroker) applyHTTPS() error {
	domain, ok := loadHiDomain()
	current := appHTTPSDomain(b.team)
	// A team may keep its addresses off the machine's domain (hi app
	// addresses).
	if !ok || !appPeerJoined(b.team) || !appUsesMachineDomain(b.team) {
		if current != "" {
			// No domain any more: plain http on the NetBird name again.
			os.Remove(appHTTPSDomainFile(b.team))
			b.httpsCerts.forget()
			b.restartPeer()
		}
		return nil
	}
	dns, err := domain.provider()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	ip, err := appPeerIP(b.team)
	if err != nil {
		return fmt.Errorf("the app's NetBird address: %w", err)
	}
	// The addresses' names, in each DNS view (app_dns.go).
	domainErr, viewsErr := b.applyDNSViews(ctx, domain, dns, ip)
	if domainErr != nil {
		return domainErr
	}
	// The certificate, the domain's wildcard.
	if ready, err := b.httpsCerts.ensure(ctx, domain, dns); err != nil || !ready {
		return errors.Join(err, viewsErr)
	}
	// The peer passes 443 on, and the links are https.
	if current != domain.Domain {
		if err := writeFileAtomic(appHTTPSDomainFile(b.team), []byte(domain.Domain+"\n"), 0o600); err != nil {
			return err
		}
		b.restartPeer()
	}
	return viewsErr
}

// restartPeer has the team's peer run as its script says now, and the
// links follow; tests replace it.
func (b *appBroker) restartPeer() {
	if b.peerRestart != nil {
		b.peerRestart()
		return
	}
	if engine, _, err := detectBoxEngine(); err == nil && engine.state(appDevContainer(b.team)) == "running" {
		if err := startAppDevNet(engine, b.team, b.hi, os.Stderr); err != nil {
			fmt.Fprintf(os.Stderr, "hi: the app's NetBird peer: %v\n", err)
		}
	}
	b.applyDevPage(true, os.Stderr)
	b.applyInternalLinks()
}

// applyInternalLinks moves production's and the preview's internal links
// to where they are now, https or the NetBird name, in place: the boxes
// keep running, as only the link changed.
func (b *appBroker) applyInternalLinks() {
	b.previewMu.Lock()
	defer b.previewMu.Unlock()
	for _, slot := range []string{appSlotProduction, appSlotPreview} {
		state, ok := loadAppSlot(b.team, slot)
		if !ok || !appInternalMoved(b.team, slot, state.Expose, state.URL) {
			continue
		}
		state.URL = appInternalURL(b.team, slot)
		saveAppSlot(b.team, state)
		writeAppSlotAddress(b.team, slot, state.URL)
	}
}

// appHTTPSHandler passes each https name to its address's relay.
func appHTTPSHandler(team string, relays map[string]http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		for address, relay := range relays {
			for _, name := range appHTTPSHosts(team, address) {
				if strings.EqualFold(host, name) {
					relay.ServeHTTP(w, r)
					return
				}
			}
		}
		http.Error(w, "hi: nothing of this app's is at "+host, http.StatusMisdirectedRequest)
	})
}

// serveHTTPS answers TLS on a listener, then the handler's http.
func serveHTTPS(listener net.Listener, certs *appHTTPSCerts) net.Listener {
	return tls.NewListener(listener, &tls.Config{GetCertificate: certs.getCertificate, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}})
}
