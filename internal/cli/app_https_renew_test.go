package cli

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/caddyserver/certmagic"
)

// certIssuer signs what it is asked for, or refuses.
type certIssuer struct {
	config *certmagic.Config
	sign   func(plain bool) (from, until time.Time, err error)
}

func (i certIssuer) IssuerKey() string { return "test" }

func (i certIssuer) Issue(_ context.Context, csr *x509.CertificateRequest) (*certmagic.IssuedCertificate, error) {
	from, until, err := i.sign(i.config.DisableARI)
	if err != nil {
		return nil, err
	}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	template := &x509.Certificate{SerialNumber: big.NewInt(until.Unix()), DNSNames: csr.DNSNames, NotBefore: from, NotAfter: until}
	der, err := x509.CreateCertificate(rand.Reader, template, template, csr.PublicKey, key)
	return &certmagic.IssuedCertificate{Certificate: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}, err
}

// A renewal that is refused takes no address down: it is asked for again
// as a new certificate, and else the old one goes on while it is valid.
func TestCertRenewalRefused(t *testing.T) {
	const day = 24 * time.Hour
	now := time.Now()
	refused := errors.New("requester account did not request the certificate being replaced by this order")
	good := func(from, until time.Duration) func(bool) (time.Time, time.Time, error) {
		return func(bool) (time.Time, time.Time, error) { return now.Add(from), now.Add(until), nil }
	}
	never := func(bool) (time.Time, time.Time, error) { return time.Time{}, time.Time{}, refused }
	for _, test := range []struct {
		name  string
		old   func(bool) (time.Time, time.Time, error)
		renew func(bool) (time.Time, time.Time, error)
		days  int // how long the served one is valid, 0 for none
	}{
		{"another account's", good(-80*day, 10*day), func(plain bool) (time.Time, time.Time, error) {
			if !plain {
				return never(plain)
			}
			return now, now.Add(90 * day), nil
		}, 90},
		{"always refused", good(-80*day, 10*day), never, 10},
		{"always refused, and expired", good(-91*day, -day), never, 0},
		{"none yet", nil, never, 0},
		{"not due", good(-day, 89*day), never, 89},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			with := func(sign func(bool) (time.Time, time.Time, error)) (*certmagic.Config, error) {
				return hiManageCert(t.Context(), "*.corp.example", dir, func(config *certmagic.Config) certmagic.Issuer { return certIssuer{config, sign} })
			}
			if test.old != nil {
				if _, err := with(test.old); err != nil {
					t.Fatal(err)
				}
			}
			config, err := with(test.renew)
			if test.days == 0 {
				if err == nil {
					t.Fatal("it says it has a certificate")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			cert, err := config.GetCertificate(&tls.ClientHelloInfo{ServerName: "app.corp.example"})
			if err != nil {
				t.Fatal(err)
			}
			if days := int(cert.Leaf.NotAfter.Sub(now).Round(day) / day); days != test.days {
				t.Errorf("the one it serves is valid for %d days, not %d", days, test.days)
			}
		})
	}
}
