package cli

// hi net domain: a domain of this machine's own for its teams' addresses
// on the NetBird network, such as dev.example.com, so they are served
// over https with a certificate browsers trust: quarry.dev.example.com for
// team quarry' production, quarry-preview and quarry-dev for its preview
// and dev page. hi keeps the names in the domain's DNS (pointing at
// each team's NetBird address, which only the network reaches) and gets
// one wildcard certificate, *.dev.example.com, from Let's Encrypt, proving
// the domain with a TXT record (DNS-01): nothing reaches the machine from
// outside. The DNS provider is a setting, through libdns, so the domain
// can move to another one with a command.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/libdns/cloudflare"
	"github.com/libdns/digitalocean"
	"github.com/libdns/gandi"
	"github.com/libdns/hetzner"
	"github.com/libdns/libdns"
	"github.com/libdns/rfc2136"
	"github.com/libdns/route53"
	"golang.org/x/net/publicsuffix"
)

// hiDomain is the machine's domain for its teams' addresses, in
// ~/.local/share/hi/domain.json, which only this user reads: it holds the
// DNS provider's token.
type hiDomain struct {
	Domain   string            `json:"domain"`             // dev.example.com
	Zone     string            `json:"zone"`               // example.com: the DNS zone it is in
	Provider string            `json:"provider"`           // gandi, cloudflare, ...
	Settings map[string]string `json:"settings,omitempty"` // the provider's, its token among them
	// Email is where Let's Encrypt writes about the certificate, such as a
	// renewal that keeps failing; optional.
	Email string    `json:"email,omitempty"`
	Set   time.Time `json:"set"`
}

// hiEmailPattern is an email address, roughly.
var hiEmailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

// hiDNSProvider is what hi does with a DNS provider: read a zone's
// records, set and remove some, and add the certificate's TXT record.
type hiDNSProvider interface {
	libdns.RecordGetter
	libdns.RecordSetter
	libdns.RecordAppender
	libdns.RecordDeleter
}

// hiDNSField is a setting a provider takes, as its libdns package names it.
type hiDNSField struct {
	Key      string // the JSON key in the provider's libdns settings
	Label    string
	Secret   bool
	Optional bool
	// File says the value is a file's contents: hi asks for its path, or
	// takes --key-file, and keeps what is in it.
	File bool
}

// hiDNSKind is a DNS provider hi works with.
type hiDNSKind struct {
	Name   string
	Fields []hiDNSField
	Help   string // where its token comes from
	New    func() hiDNSProvider
}

// hiDNSKinds are the providers hi can use; each is its libdns package.
var hiDNSKinds = map[string]hiDNSKind{
	"gandi": {Name: "Gandi", Fields: []hiDNSField{{Key: "bearer_token", Label: "Gandi personal access token", Secret: true}},
		Help: "a personal access token that may manage the domain's technical configuration (DNS), for that domain only",
		New:  func() hiDNSProvider { return &gandi.Provider{} }},
	"cloudflare": {Name: "Cloudflare", Fields: []hiDNSField{{Key: "api_token", Label: "Cloudflare API token", Secret: true}},
		Help: "an API token with Zone.DNS:Edit for the zone",
		New:  func() hiDNSProvider { return &cloudflare.Provider{} }},
	"route53": {Name: "Amazon Route 53", Fields: []hiDNSField{
		{Key: "access_key_id", Label: "AWS access key ID"}, {Key: "secret_access_key", Label: "AWS secret access key", Secret: true},
		{Key: "region", Label: "AWS region (Enter for us-east-1)", Optional: true}},
		Help: "an IAM user's keys that may change the zone's records (route53:ChangeResourceRecordSets, ListResourceRecordSets, ListHostedZonesByName)",
		New:  func() hiDNSProvider { return &route53.Provider{} }},
	"hetzner": {Name: "Hetzner DNS", Fields: []hiDNSField{{Key: "auth_api_token", Label: "Hetzner DNS API token", Secret: true}},
		Help: "an API token from Hetzner's DNS console",
		New:  func() hiDNSProvider { return &hetzner.Provider{} }},
	"digitalocean": {Name: "DigitalOcean", Fields: []hiDNSField{{Key: "auth_token", Label: "DigitalOcean API token", Secret: true}},
		Help: "a personal access token with the domain scope's read and write",
		New:  func() hiDNSProvider { return &digitalocean.Provider{} }},
	"rfc2136": {Name: "a DNS server of your own (RFC 2136)", Fields: []hiDNSField{
		{Key: "server", Label: "DNS server (host:port)"}, {Key: "key_name", Label: "TSIG key name"},
		{Key: "key_alg", Label: "TSIG algorithm (Enter for hmac-sha256)", Optional: true}, {Key: "key", Label: "TSIG secret (base64)", Secret: true}},
		Help: "a TSIG key the server takes dynamic updates of the zone with",
		New:  func() hiDNSProvider { return &rfc2136.Provider{} }},
	"googleclouddns": {Name: "Google Cloud DNS", Fields: []hiDNSField{{Key: hiGoogleDNSKeyField, Label: "Path to the service account's key file (JSON)", Secret: true, File: true}},
		Help: "a service account's key file (JSON) with a role that may change the zone's records, such as DNS Administrator (roles/dns.admin) on the zone",
		New:  func() hiDNSProvider { return &hiGoogleDNS{} }},
}

func hiDNSKindNames() []string {
	names := make([]string, 0, len(hiDNSKinds))
	for name := range hiDNSKinds {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// hiDomainPath is where the machine's domain is kept, beside the teams.
func hiDomainPath() string { return filepath.Join(filepath.Dir(appsDir()), "domain.json") }

// hiCertsDir holds the certificates, which every team on the machine
// shares.
func hiCertsDir() string { return filepath.Join(filepath.Dir(appsDir()), "certs") }

func loadHiDomain() (hiDomain, bool) {
	var domain hiDomain
	data, err := readSecretFile(hiDomainSecret())
	if err != nil || json.Unmarshal(data, &domain) != nil || domain.Domain == "" {
		return hiDomain{}, false
	}
	return domain, true
}

func saveHiDomain(domain hiDomain) error {
	if err := os.MkdirAll(filepath.Dir(hiDomainPath()), 0o700); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(domain, "", "  ")
	return writeSecretFile(hiDomainSecret(), append(data, '\n'), 0o600)
}

// provider is the domain's DNS provider, set up from its settings.
func (d hiDomain) provider() (hiDNSProvider, error) {
	kind, ok := hiDNSKinds[d.Provider]
	if !ok {
		if hiTestDNS != nil && d.Provider == "test" {
			return hiTestDNS, nil
		}
		if test, ok := hiTestDNSKinds[d.Provider]; ok {
			return test, nil
		}
		return nil, fmt.Errorf("hi doesn't know the DNS provider %q; it knows %s", d.Provider, strings.Join(hiDNSKindNames(), ", "))
	}
	provider := kind.New()
	data, _ := json.Marshal(d.Settings)
	if err := json.Unmarshal(data, provider); err != nil {
		return nil, err
	}
	return provider, nil
}

// hiTestDNS is the provider "test" gives; tests set it, and
// hiTestDNSKinds for more providers than one.
var (
	hiTestDNS      hiDNSProvider
	hiTestDNSKinds map[string]hiDNSProvider
)

// hiDomainZone is the zone a domain is in: the part a registrar sells,
// example.com for dev.example.com, unless --zone says.
func hiDomainZone(domain string) (string, error) {
	zone, err := publicsuffix.EffectiveTLDPlusOne(domain)
	if err != nil {
		return "", fmt.Errorf("%s isn't a domain on the internet: %w", domain, err)
	}
	return zone, nil
}

// addressName is a team's address's name in the domain, one label under
// it for the wildcard certificate: quarry.dev.example.com for production,
// quarry-stage for Stage, and quarry-dev for the dev page.
func (d hiDomain) addressName(team, address string) string {
	switch address {
	case appSlotPreview:
		return team + "-stage." + d.Domain
	case appAddressDev:
		return team + "-dev." + d.Domain
	}
	return team + "." + d.Domain
}

// addressNames are all of an address's names: its name, then the names it
// had before, which still lead to it. Stage was quarry-preview until
// v2.6.275; that name goes in a later release.
func (d hiDomain) addressNames(team, address string) []string {
	names := []string{d.addressName(team, address)}
	if address == appSlotPreview {
		names = append(names, team+"-preview."+d.Domain)
	}
	return names
}

// recordName is a name relative to the zone, as libdns takes it.
func (d hiDomain) recordName(fqdn string) string {
	return libdns.RelativeName(fqdn, d.Zone+".")
}

const hiDomainUsage = `usage: hi net domain                                  the domain this machine's apps' addresses use
       hi net domain <domain> --dns <provider> [--zone <zone>]
                                                     use it: hi asks for the provider's token
       hi net domain <domain> --dns googleclouddns --key-file <key.json> [--project <id>]
                                                     Google Cloud DNS, with a service account's key
       hi net domain --email <address>               where Let's Encrypt writes about the certificate
       hi net domain --unset                         back to plain http on the NetBird names
       hi net domain take <app>... | --admin-page    the apps' names (or the admin page's) become this
                                                     machine's, from the machine they moved from (it
                                                     runs them no more)
providers: ` + "gandi, cloudflare, route53, hetzner, digitalocean, rfc2136, googleclouddns"

// runNetDomain is hi net domain.
func runNetDomain(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) > 0 && args[0] == "take" {
		if len(args) == 1 {
			return usageError{"usage: hi net domain take <app>... | --admin-page"}
		}
		return netDomainTake(args[1:], stdout)
	}
	var domain, provider, zone, keyFile, project string
	email, emailGiven := "", false
	unset := false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--dns" && i+1 < len(args):
			i++
			provider = strings.ToLower(args[i])
		case args[i] == "--zone" && i+1 < len(args):
			i++
			zone = strings.ToLower(strings.TrimSuffix(args[i], "."))
		case args[i] == "--key-file" && i+1 < len(args):
			i++
			keyFile = args[i]
		case args[i] == "--project" && i+1 < len(args):
			i++
			project = strings.TrimSpace(args[i])
		case args[i] == "--unset":
			unset = true
		case args[i] == "--email" && i+1 < len(args):
			i++
			email, emailGiven = strings.TrimSpace(args[i]), true
			if email != "" && !hiEmailPattern.MatchString(email) {
				return fmt.Errorf("%q isn't an email address", email)
			}
		case args[i] == "-h" || args[i] == "--help":
			fmt.Fprintln(stdout, hiDomainUsage)
			return nil
		case strings.HasPrefix(args[i], "-") || domain != "":
			return usageError{hiDomainUsage}
		default:
			domain = strings.ToLower(strings.TrimSuffix(args[i], "."))
		}
	}
	switch {
	case unset:
		if err := removeSecretFile(hiDomainSecret()); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "The apps' addresses go back to plain http on their NetBird names within a minute; ask for the dev page's new link in Slack. The records hi made stay in the zone until you remove them.")
		return nil
	case domain == "" && emailGiven:
		current, ok := loadHiDomain()
		if !ok {
			return errors.New("set the domain first: hi net domain dev.example.com --dns gandi")
		}
		current.Email = email
		if err := saveHiDomain(current); err != nil {
			return err
		}
		if email == "" {
			fmt.Fprintln(stdout, "Let's Encrypt has no email for the certificate now.")
		} else {
			fmt.Fprintf(stdout, "Let's Encrypt writes to %s about the certificate, from its next one.\n", email)
		}
		return nil
	case domain == "":
		current, ok := loadHiDomain()
		if !ok {
			fmt.Fprintln(stdout, "The apps' addresses are on plain http, on their NetBird names. Give them a domain of your own for https: hi net domain dev.example.com --dns gandi")
			return nil
		}
		fmt.Fprintf(stdout, "The apps' addresses are on https at <app>.%[1]s (production), <app>-stage.%[1]s (Stage), and <app>-dev.%[1]s (the dev page), with the DNS at %[2]s (zone %[3]s), since %[4]s.\n", current.Domain, current.Provider, current.Zone, current.Set.Local().Format("Jan 2, 2006"))
		if current.Email != "" {
			fmt.Fprintf(stdout, "Let's Encrypt writes to %s about the certificate.\n", current.Email)
		} else {
			fmt.Fprintln(stdout, "Let's Encrypt has no email to write to about the certificate: hi net domain --email <address>")
		}
		return nil
	case provider == "":
		return usageError{hiDomainUsage}
	}
	if !boxDomainPattern.MatchString(domain) || strings.HasPrefix(domain, "*.") {
		return fmt.Errorf("%q isn't a domain such as dev.example.com", domain)
	}
	var err error
	if zone == "" {
		if zone, err = hiDomainZone(domain); err != nil {
			return err
		}
	}
	if domain != zone && !strings.HasSuffix(domain, "."+zone) {
		return fmt.Errorf("%s isn't in the zone %s", domain, zone)
	}
	next := hiDomain{Domain: domain, Zone: zone, Provider: provider, Settings: map[string]string{}, Email: email, Set: time.Now().UTC()}
	if provider != "test" {
		if (keyFile != "" || project != "") && provider != "googleclouddns" {
			return errors.New("--key-file and --project are for --dns googleclouddns")
		}
		if next.Settings, err = hiDNSAskSettings(provider, keyFile, project, stdin, stdout); err != nil {
			return err
		}
		if !emailGiven {
			fmt.Fprint(stdout, "Email for Let's Encrypt, which writes if the certificate's renewal keeps failing (optional; Enter to skip): ")
			value, err := readLine(stdin)
			if err != nil && !errors.Is(err, io.EOF) {
				return err
			}
			if value = strings.TrimSpace(value); value != "" && !hiEmailPattern.MatchString(value) {
				return fmt.Errorf("%q isn't an email address", value)
			}
			next.Email = value
		}
	}
	// The provider shows it may read the zone before hi keeps its token.
	dns, err := next.provider()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	records, err := dns.GetRecords(ctx, zone+".")
	if err != nil {
		return fmt.Errorf("%s didn't let hi read the zone %s: %w", provider, zone, err)
	}
	if err := saveHiDomain(next); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s answers for %s (%d records). hi keeps the token on this machine only.\n", provider, zone, len(records))
	if keyFile != "" {
		fmt.Fprintf(stdout, "hi keeps the key in the vault, so you may delete %s now.\n", keyFile)
	}
	fmt.Fprintf(stdout, "Within a few minutes each app's production is on https://<app>.%[1]s/, its Stage on https://<app>-stage.%[1]s/, and its dev page on https://<app>-dev.%[1]s/, with their names in the zone pointing at the app's NetBird address and a certificate for *.%[1]s from Let's Encrypt. Then ask for the dev page's new link in Slack (/hi-<app> dev).\n", domain)
	fmt.Fprintln(stdout, "In NetBird's Access Control, let the people and the owners reach the apps' peers on TCP 443 too. Each app's peer starts again once for it, which ends SSH sessions to the dev box; the agents and production keep running.")
	return nil
}

// hiDNSAskSettings asks for a DNS provider's settings, its token among
// them, or reads its key file.
func hiDNSAskSettings(provider, keyFile, project string, stdin io.Reader, stdout io.Writer) (map[string]string, error) {
	kind, ok := hiDNSKinds[provider]
	if !ok {
		return nil, fmt.Errorf("hi doesn't know the DNS provider %q; it knows %s", provider, strings.Join(hiDNSKindNames(), ", "))
	}
	settings := map[string]string{}
	var err error
	fmt.Fprintf(stdout, "%s needs %s.\n", kind.Name, kind.Help)
	if (keyFile != "" || project != "") && provider != "googleclouddns" {
		return nil, errors.New("--key-file and --project are for googleclouddns")
	}
	if project != "" {
		settings["gcp_project"] = project
	}
	for _, field := range kind.Fields {
		var value string
		if field.File {
			path := keyFile
			if path == "" {
				fmt.Fprintf(stdout, "%s: ", field.Label)
				path, err = readLine(stdin)
				if errors.Is(err, io.EOF) {
					err = nil
				}
				if err != nil {
					return nil, err
				}
				path = strings.TrimSpace(path)
			}
			if path == "" {
				return nil, fmt.Errorf("no %s was entered", strings.ToLower(field.Label))
			}
			data, err := os.ReadFile(hiExpandHome(path))
			if err != nil {
				return nil, err
			}
			keyProject, err := hiGoogleDNSKey(data)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			if keyProject == "" && project == "" {
				return nil, fmt.Errorf("%s names no project (project_id); give it with --project <id>", path)
			}
			settings[field.Key] = string(data)
			continue
		}
		if field.Secret {
			value, err = appAskSecret(stdin, stdout, field.Label)
		} else {
			fmt.Fprintf(stdout, "%s: ", field.Label)
			value, err = readLine(stdin)
			value = strings.TrimSpace(value)
			if errors.Is(err, io.EOF) {
				err = nil
			}
		}
		if err != nil {
			return nil, err
		}
		if value == "" && !field.Optional {
			return nil, fmt.Errorf("no %s was entered", strings.ToLower(field.Label))
		}
		if value != "" {
			settings[field.Key] = value
		}
	}
	return settings, nil
}

// netDomainTake makes an app's names this machine's when another
// machine's marks are beside them: the app moved here from it, with an
// hi that didn't hand them over. The next time the app's records are
// kept, within a minute, this machine's marks take the old ones' place.
func netDomainTake(args []string, stdout io.Writer) error {
	domain, ok := loadHiDomain()
	if !ok {
		return errors.New("the machine has no domain (hi net domain)")
	}
	// What takes its names: an app, or the admin page.
	type taker struct{ label, file, takenFile string }
	var takers []taker
	for _, arg := range args {
		switch {
		case arg == "--admin-page":
			if !fileExists(adminHTTPSRecordFile()) {
				return errors.New("the admin page has no name on the domain on this machine")
			}
			takers = append(takers, taker{"the admin page", adminHTTPSRecordFile(), adminHTTPSTakenFile()})
		case strings.HasPrefix(arg, "-"):
			return usageError{"usage: hi net domain take <app>... | --admin-page"}
		case !slices.Contains(machineAppNames(), arg):
			return fmt.Errorf("the machine has no app %s", arg)
		default:
			takers = append(takers, taker{arg, appHTTPSRecordFile(arg), appHTTPSTakenFile(arg)})
		}
	}
	dns, err := domain.provider()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	zone, err := hiDomainZoneNames(ctx, dns, domain)
	if err != nil {
		return err
	}
	me := hiMachineID()
	for _, t := range takers {
		app, file := t.label, t.file
		var record appHTTPSRecord
		if !readJSONFile(file, &record) || len(record.records()) == 0 {
			fmt.Fprintf(stdout, "%s: hi keeps no names of it in %s yet.\n", app, domain.Zone)
			continue
		}
		// The machines whose marks are beside its names.
		others := map[string]string{}
		for _, name := range sortedKeys(record.records()) {
			for _, rr := range zone[strings.ToLower(domain.recordName(name))] {
				if machine, id, ok := hiDomainMarkOf(rr.Data); rr.Type == "TXT" && ok && id != me {
					others[id] = machine
				}
			}
		}
		switch len(others) {
		case 0:
			fmt.Fprintf(stdout, "%s: its names are this machine's already.\n", app)
			continue
		case 1:
		default:
			var machines []string
			for _, machine := range others {
				machines = append(machines, machine)
			}
			slices.Sort(machines)
			return fmt.Errorf("%s: its names have the marks of several machines (%s); hi takes them from one only", app, strings.Join(machines, ", "))
		}
		for id, machine := range others {
			record.Mark = id
			if err := writeJSONFile(file, record, 0o600); err != nil {
				return err
			}
			os.Remove(t.takenFile)
			fmt.Fprintf(stdout, "%s: its names move from the machine %s to this one within a minute.\n", app, machine)
		}
	}
	return nil
}
