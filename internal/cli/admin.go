package cli

// The admin page (hi server): one web page per machine for the people who run it, with
// every app on the machine, so they need the command line only for what
// a web page can't do (docs/specs/approved/hi_admin.md). This file is its
// state and its commands; admin_serve.go is the page's server,
// admin_reach.go how people reach it, admin_jobs.go the long actions.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	adminPort = 1984
	adminUnit = "hi-admin.service"
	// adminLinkLasts is how long an admin's link signs in, from when it
	// is made; adminSessionLasts how long a sign-in lasts from its last use.
	adminLinkLasts    = 14 * 24 * time.Hour
	adminSessionLasts = 14 * 24 * time.Hour
	adminCookie       = "hi_admin"
	adminWhoCookie    = "hi_admin_who" // the admin this browser last signed in as, for Send me a new link
	adminKeyParam     = "key"
)

// How people reach the admin page (admin_reach.go).
const (
	adminReachPeer    = "peer"    // a NetBird peer of its own
	adminReachNetBird = "netbird" // the machine's NetBird address
	adminReachLocal   = "local"   // 127.0.0.1 only
)

// adminDir holds the admin page's files: admin.json, keys.json,
// activity.jsonl, jobs/, and its peer's identity.
func adminDir() string {
	if dir := os.Getenv("HI_ADMIN_DIR"); dir != "" {
		return dir
	}
	base, _ := xdgData()
	return filepath.Join(base, "hi", "admin")
}

func adminConfigPath() string { return filepath.Join(adminDir(), "admin.json") }
func adminKeysPath() string   { return filepath.Join(adminDir(), "keys.json") }
func adminSocketDir() string  { return filepath.Join(adminDir(), "sockets") }
func adminHTTPSocket() string { return filepath.Join(adminSocketDir(), "http.sock") }

// adminConfig is admin.json: how the page is reached, and its admins.
type adminConfig struct {
	Reach string `json:"reach"`
	// Host is a name the IT team keeps for the page (hi server address),
	// and HTTPS says their proxy ends TLS for it.
	Host  string `json:"host,omitempty"`
	HTTPS bool   `json:"https,omitempty"`
	// DomainName is the page's name under the machine's domain (hi net
	// domain), which hi keeps: console for console.example.com. Empty is
	// admin.
	DomainName string        `json:"domain_name,omitempty"`
	Admins     []adminPerson `json:"admins"`
	// OrgApart kept the machine's admins apart from the server's, until
	// hi_server_apps.md release 3 made them one list: loadAdminConfig reads
	// it as false, and adminMergeLists moves the machine's admins into the
	// server's once and clears it.
	OrgApart bool `json:"org_apart,omitempty"`
	// MachineOwner is the machine's owner, by name, as hi server owner
	// sets it: the one admin who opens a terminal in an app's boxes.
	// Without it, the org's owner where the lists are one, else the first
	// admin.
	MachineOwner string `json:"machine_owner,omitempty"`
	// org is the org server's state, on its machine once it has an owner:
	// its owner and admins, kept in its people.json, sign in too.
	org string
}

// apart says the machine's admins and the org's are two lists.
func (c adminConfig) apart() bool { return c.org != "" && c.OrgApart }

// adminPerson is one of the machine's admins on the page.
type adminPerson struct {
	Name  string    `json:"name"`
	Slack string    `json:"slack,omitempty"` // their Slack member ID
	Added time.Time `json:"added"`
	By    string    `json:"by,omitempty"`
	// Email and Owner are the org's, on the org server's machine.
	Email string `json:"email,omitempty"`
	Owner bool   `json:"owner,omitempty"`
	// Machine and Org say what they run, as the page reads them: the
	// machine and its apps, the org, or both. Neither is kept.
	Machine bool `json:"machine,omitempty"`
	Org     bool `json:"org,omitempty"`
	// MachineOwner says they are the machine's owner, as the page reads
	// it; not kept.
	MachineOwner bool `json:"machine_owner,omitempty"`
	// OrgName is their hi user name in the org, which its audit records,
	// when the machine knows them by another name.
	OrgName string `json:"org_name,omitempty"`
}

// orgName is the name the org knows an admin by.
func (a adminPerson) orgName() string { return firstNonEmpty(a.OrgName, a.Name) }

func loadAdminConfig() (adminConfig, bool) {
	var config adminConfig
	data, err := os.ReadFile(adminConfigPath())
	ok := err == nil && json.Unmarshal(data, &config) == nil
	if !ok {
		config = adminConfig{}
	}
	// One list, and one owner: the server's (hi_server_apps.md, release 3).
	config.OrgApart, config.MachineOwner = false, ""
	for i := range config.Admins {
		config.Admins[i].Machine, config.Admins[i].Org, config.Admins[i].Owner, config.Admins[i].OrgName = true, false, false, ""
		config.Admins[i].MachineOwner = false
	}
	if dir := adminOrgDir(); dir != "" {
		if people := loadOrgPeople(dir); people.Owner != nil {
			config.org = dir
			org := adminOrgAdmins(people)
			if !config.OrgApart {
				// One list: the org's owner and admins run the machine too.
				for i := range org {
					org[i].Machine = true
				}
				config.Admins = org
			} else {
				// Two: someone in both is one admin, by their Slack member ID.
				for _, person := range org {
					i := slices.IndexFunc(config.Admins, func(a adminPerson) bool { return a.Slack != "" && a.Slack == person.Slack })
					if i < 0 {
						// Links and sign-ins name their admin: an org admin
						// with a machine admin's name, and another Slack ID,
						// is told apart, and keeps their name in the org.
						if name := adminFreeName(config.Admins, person.Name); name != person.Name {
							person.OrgName, person.Name = person.Name, name
						}
						config.Admins = append(config.Admins, person)
						continue
					}
					config.Admins[i].Org, config.Admins[i].Owner, config.Admins[i].Email = true, person.Owner, person.Email
					if !strings.EqualFold(config.Admins[i].Name, person.Name) {
						config.Admins[i].OrgName = person.Name
					}
				}
			}
		}
	}
	if owner := config.machineOwner(); owner != "" {
		for i := range config.Admins {
			config.Admins[i].MachineOwner = config.Admins[i].Name == owner
		}
	}
	return config, ok
}

// machineOwner is the name of the machine's owner: the one hi server owner
// named, while they are one of its admins; else the org's owner, where
// the org's admins are the machine's; else the first admin added.
func (c adminConfig) machineOwner() string {
	var first *adminPerson
	for i, admin := range c.Admins {
		if !admin.Machine {
			continue
		}
		if c.MachineOwner != "" && strings.EqualFold(admin.Name, c.MachineOwner) {
			return admin.Name
		}
		if first == nil || admin.Added.Before(first.Added) {
			first = &c.Admins[i]
		}
	}
	if c.org != "" && !c.OrgApart {
		for _, admin := range c.Admins {
			if admin.Owner {
				return admin.Name
			}
		}
	}
	if first == nil {
		return ""
	}
	return first.Name
}

// adminOrgDir is the org server's state on this machine, or "" without
// one; tests replace it.
var adminOrgDir = func() string {
	dir, err := orgDirectory("")
	if err != nil || !fileExists(filepath.Join(dir, "config.json")) {
		return ""
	}
	return dir
}

// adminOrgAdmins are the org's owner and admins, as the page's admins.
func adminOrgAdmins(people orgPeople) []adminPerson {
	admins := []adminPerson{}
	for _, person := range people.all() {
		admins = append(admins, adminPerson{Name: person.Name, Slack: person.Slack, Email: person.Email, Added: person.Added, By: person.By,
			Owner: people.isOwner(person.Slack), Org: true})
	}
	return admins
}

func saveAdminConfig(config adminConfig) error {
	if err := os.MkdirAll(adminDir(), 0o700); err != nil {
		return err
	}
	if config.org != "" && !config.OrgApart {
		// The org keeps its admins; admin.json keeps what it had.
		var own adminConfig
		if data, err := os.ReadFile(adminConfigPath()); err == nil {
			json.Unmarshal(data, &own)
		}
		config.Admins = own.Admins
	} else {
		// Only the machine's own: the org keeps its admins.
		var own []adminPerson
		for _, admin := range config.Admins {
			if config.org != "" && !admin.Machine && admin.Org {
				continue
			}
			if admin.Org {
				admin.Email = ""
			}
			admin.Machine, admin.Org, admin.Owner, admin.OrgName, admin.MachineOwner = false, false, false, "", false
			own = append(own, admin)
		}
		config.Admins = own
	}
	if config.Admins == nil {
		config.Admins = []adminPerson{}
	}
	return writeJSONFile(adminConfigPath(), config, 0o600)
}

// admin finds an admin by name, any case, or by Slack member ID.
// adminFreeName is name, or name (server), (server 2), and on, when an admin is
// called that already.
func adminFreeName(admins []adminPerson, name string) string {
	taken := func(candidate string) bool {
		return slices.ContainsFunc(admins, func(a adminPerson) bool { return strings.EqualFold(a.Name, candidate) })
	}
	if !taken(name) {
		return name
	}
	candidate := name + " (server)"
	for i := 2; taken(candidate); i++ {
		candidate = fmt.Sprintf("%s (server %d)", name, i)
	}
	return candidate
}

func (c adminConfig) admin(who string) (adminPerson, bool) {
	who = strings.TrimSpace(strings.Trim(strings.TrimSpace(who), "<@>"))
	for _, admin := range c.Admins {
		if strings.EqualFold(admin.Name, who) || admin.Slack != "" && admin.Slack == who {
			return admin, true
		}
	}
	return adminPerson{}, false
}

func adminNames(config adminConfig) string {
	var names []string
	for _, admin := range config.Admins {
		if config.OrgApart && !admin.Machine {
			continue
		}
		names = append(names, admin.Name)
	}
	return strings.Join(names, ", ")
}

// adminCheckName is an admin's name as people write it: a name, not a
// command.
func adminCheckName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || len(name) > 60 || strings.ContainsAny(name, "<>\"`\\") {
		return "", fmt.Errorf("an admin's name is a name, as people call them, up to 60 letters: %q", name)
	}
	return name, nil
}
