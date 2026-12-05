package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The commands that set up and run the admin page.

const adminUsage = "usage: hi server init [--local | --netbird <setup key file>]: the admin page starts with the server"

// runAdminGone is hi admin after hi_server_apps.md release 3: the admin
// page is the server's, and its commands are hi server's. What older units,
// jobs, and sudo's askpass scripts run (serve, __job, __askpass) still
// works, as plumbing; anything a person types runs nothing.
func runAdminGone(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "serve":
			return exitCode(adminServe(stderr), stderr)
		case "__job":
			return adminJobMain(args[1:], stderr)
		case "__askpass":
			return adminAskpassMain(args[1:], stdout, stderr)
		}
	}
	fmt.Fprintln(stderr, "hi: hi admin is gone: the admin page is the server's (hi server status; hi server help)")
	return 2
}

// adminUnitPath is hi-admin.service, a user service as the apps' are.
func adminUnitPath() string {
	base, _ := xdgConfig()
	return filepath.Join(base, "systemd", "user", adminUnit)
}

func adminUnitText(executable string) string {
	env := ""
	for _, name := range []string{"HI_APPS_DIR", "HI_ADMIN_DIR"} {
		if value := os.Getenv(name); value != "" {
			env += unitEnvironment(name, value)
		}
	}
	// The commands it runs find podman, git, and the agents as the shell
	// that ran hi server init did.
	env += unitEnvironment("PATH", os.Getenv("PATH"))
	return fmt.Sprintf(`[Unit]
Description=hi admin page (hi server)
After=network-online.target
Wants=network-online.target

[Service]
%sExecStart=%s server __page
Restart=always
RestartSec=5

[Install]
WantedBy=default.target
`, env, executable)
}

// adminExecutable is this hi, as the unit and the jobs run it.
func adminExecutable() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	return executable, nil
}

// adminDetectReach is how this machine's admin page is reached when hi
// admin start doesn't say: on a peer of its own where podman (or docker)
// runs, as apps' addresses are, or on the machine's NetBird address.
var adminDetectReach = func() (string, error) {
	if _, _, err := detectBoxEngine(); err == nil {
		return adminReachPeer, nil
	}
	if _, err := netbirdAddress(); err == nil {
		return adminReachNetBird, nil
	}
	return "", errors.New("this machine has neither podman nor NetBird, so nobody else could reach the admin page; hi server init --local has it on this machine only, at http://127.0.0.1:1984/")
}

// adminAsk asks a question on a terminal, with a default.
func adminAsk(stdin io.Reader, stdout io.Writer, question, fallback string) string {
	if fallback != "" {
		fmt.Fprintf(stdout, "%s [%s]: ", question, fallback)
	} else {
		fmt.Fprintf(stdout, "%s: ", question)
	}
	answer, _ := readLine(stdin)
	return firstNonEmpty(strings.TrimSpace(answer), fallback)
}

func adminStart(args []string, stdin io.Reader, stdout io.Writer) error {
	flags := flag.NewFlagSet("hi server init", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	keyFile := flags.String("netbird", "", "the peer's setup key, in a file")
	local := flags.Bool("local", false, "on this machine only")
	name := flags.String("name", "", "the first admin's name")
	slackID := flags.String("slack", "", "the first admin's Slack member ID")
	email := flags.String("email", "", "on the server's machine: the server owner's email, if it has no owner yet")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return usageError{adminUsage}
	}
	_, existed := loadAdminConfig()
	// On the org server's machine, the org's owner is the first admin:
	// an org made before owners gets one now.
	if dir := adminOrgDir(); dir != "" && loadOrgPeople(dir).Owner == nil {
		owner := orgPeopleInput{As: currentUserName(), Action: "owner", Slack: *slackID, Email: *email, Name: strings.ToLower(*name)}
		if owner.Slack == "" && interactive(stdin, stdout) {
			fmt.Fprintln(stdout, "This machine runs the server, and the server has no owner yet: the owner is the admin page's first admin here.")
			owner.Slack = adminAsk(stdin, stdout, "The owner's Slack member ID (in Slack: their profile, ⋮, Copy member ID)", "")
			owner.Email = adminAsk(stdin, stdout, "The owner's email", owner.Email)
		}
		if owner.Slack == "" || owner.Email == "" {
			return usageError{"this machine runs the server, and the server has no owner yet: hi server init --slack <the owner's member ID> --email <their address>, or hi server owner first"}
		}
		result, err := orgChangePeople(dir, owner)
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, result.Text)
	}
	config, _ := loadAdminConfig()
	if *local {
		config.Reach = adminReachLocal
	} else {
		reach, err := adminDetectReach()
		if err != nil {
			return err
		}
		config.Reach = reach
	}
	if *keyFile != "" {
		if config.Reach != adminReachPeer {
			return errors.New("--netbird is for a machine with podman, where the admin page has a NetBird peer of its own; this one is reached on the machine's own NetBird address")
		}
		if err := adminSaveSetupKey(*keyFile); err != nil {
			return err
		}
	}
	first := len(config.Admins) == 0
	var made adminPerson
	if config.org != "" && !existed {
		// The org's owner signs in with no other step.
		made = config.Admins[0]
	} else if first {
		who := *name
		if who == "" && interactive(stdin, stdout) {
			who = adminAsk(stdin, stdout, "Your name, as the admin page shows it", currentUserName())
		}
		who, err := adminCheckName(firstNonEmpty(who, currentUserName()))
		if err != nil {
			return err
		}
		id := strings.TrimSpace(*slackID)
		if id == "" && *name == "" && interactive(stdin, stdout) {
			id = adminAsk(stdin, stdout, "Your Slack member ID, for new links by DM (optional; in Slack: your profile, ⋮, Copy member ID)", "")
		}
		if id != "" && !slackIDPattern.MatchString(id) {
			return fmt.Errorf("%q isn't a Slack member ID, such as U012AB3CD", id)
		}
		made = adminPerson{Name: who, Slack: id, Added: time.Now().UTC(), By: adminActor()}
		config.Admins = append(config.Admins, made)
	}
	if err := saveAdminConfig(config); err != nil {
		return err
	}
	executable, err := adminExecutable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(adminUnitPath()), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(adminUnitPath(), []byte(adminUnitText(executable)), 0o644); err != nil {
		return err
	}
	for _, step := range [][]string{{"daemon-reload"}, {"enable", adminUnit}, {"restart", adminUnit}} {
		if out, err := appSystemctl(step...); err != nil {
			return fmt.Errorf("systemctl --user %s: %s", strings.Join(step, " "), qFirstLine(out, err.Error()))
		}
	}
	if made.Name != "" {
		adminRecord(made.Name, "", "set up the admin page, with "+made.Name+" its first admin")
	}
	answered := adminWaitUp(adminStartWait)
	config, _ = loadAdminConfig()
	if answered {
		fmt.Fprintf(stdout, "The admin page runs, at %s\n", adminURL(config))
	} else {
		fmt.Fprintf(stdout, "The admin page is starting, at %s (journalctl --user -u %s says how it goes).\n", adminURL(config), adminUnit)
	}
	fmt.Fprintln(stdout, adminReachLine(config))
	if made.Name != "" {
		key, err := adminMakeLink(made.Name, true)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "\nYour link, %s, for %d days. Keep it to yourself: whoever opens it can do what you can on this machine.\n  %s\n",
			made.Name, int(adminLinkLasts.Hours()/24), adminLinkURL(config, key))
	} else {
		fmt.Fprintf(stdout, "Admins: %s. hi server link <admin> makes a new sign-in link.\n", adminNames(config))
	}
	if config.apart() {
		fmt.Fprintln(stdout, "\nThis machine runs the server too: the server's owner and admins sign in for the server (hi server admins), the machine's admins for the machine (hi server admins).")
	} else if config.org != "" {
		fmt.Fprintln(stdout, "\nThis machine runs the server: the page's admins are the server's owner and admins (hi server admins), and it runs the server too.")
	}
	if config.Reach != adminReachLocal {
		fmt.Fprintf(stdout, "\nNetBird decides who reaches it. Ask your IT team for a policy from the admins' group to %s, TCP %d%s.\n",
			adminPolicyTarget(config), adminPort, map[bool]string{true: " and 443", false: ""}[adminHasDomain(config)])
	}
	if !appLingers() {
		fmt.Fprintf(stdout, "\nIt stops when you log out, and doesn't start at boot, until you run:\n  sudo loginctl enable-linger %s\n", currentUserName())
	}
	return nil
}

// adminStartWait is how long hi server init waits for the page to
// answer; tests shorten it.
var adminStartWait = 15 * time.Second

// adminWaitUp waits for the page to answer on its socket.
func adminWaitUp(wait time.Duration) bool {
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		if adminAnswers() {
			return true
		}
		time.Sleep(300 * time.Millisecond)
	}
	return false
}

// adminAnswers says whether the page answers on its socket.
func adminAnswers() bool {
	client := unixHTTPClient(adminHTTPSocket(), 2*time.Second)
	response, err := client.Get("http://admin/healthz")
	if err != nil {
		return false
	}
	response.Body.Close()
	return response.StatusCode == http.StatusOK
}

func adminStatus(stdout io.Writer) error {
	config, ok := loadAdminConfig()
	if !ok {
		fmt.Fprintln(stdout, "The admin page isn't set up on this machine. hi server init starts it and prints your link.")
		return nil
	}
	state, _ := appSystemctl("is-active", adminUnit)
	switch {
	case state == "active" && adminAnswers():
		fmt.Fprintf(stdout, "The admin page runs, at %s\n", adminURL(config))
	case state == "active":
		fmt.Fprintf(stdout, "The admin page's service runs, but the page doesn't answer yet; journalctl --user -u %s says why.\n", adminUnit)
	default:
		fmt.Fprintf(stdout, "The admin page is stopped. hi server init starts it again, at %s\n", adminURL(config))
	}
	fmt.Fprintln(stdout, adminReachLine(config))
	fmt.Fprintln(stdout, "Admins:")
	for _, admin := range config.Admins {
		slack := "no Slack"
		if admin.Slack != "" {
			slack = "Slack " + admin.Slack
		}
		owner := ""
		switch {
		case admin.Owner:
			owner = ", the server's owner"
		case config.apart() && admin.Org:
			owner = ", the server's admin"
		}
		if config.apart() && !admin.Machine {
			owner += " (the server only)"
		}
		fmt.Fprintf(stdout, "  %-24s %s%s\n", admin.Name, slack, owner)
	}
	if config.apart() {
		fmt.Fprintln(stdout, "The machine's admins run its apps (hi server admins); the server's run the server (hi server admins).")
	} else if config.org != "" {
		fmt.Fprintln(stdout, "They are the server's owner and admins: hi server admins changes them.")
	} else if dir := adminOrgDir(); dir != "" {
		fmt.Fprintln(stdout, orgNoOwnerLine)
	}
	return nil
}

func adminLinkCommand(args []string, stdout io.Writer) error {
	config, ok := loadAdminConfig()
	if !ok {
		return errors.New("the admin page isn't set up on this machine; hi server init sets it up")
	}
	if len(args) > 1 {
		return usageError{"usage: hi server link [<admin>]"}
	}
	var admin adminPerson
	switch {
	case len(args) == 1:
		if admin, ok = config.admin(args[0]); !ok {
			return fmt.Errorf("%s isn't an admin; the admins are %s", args[0], adminNames(config))
		}
	case len(config.Admins) == 1:
		admin = config.Admins[0]
	default:
		if admin, ok = config.admin(currentUserName()); !ok {
			return fmt.Errorf("say whose: hi server link <admin>; the admins are %s", adminNames(config))
		}
	}
	key, err := adminMakeLink(admin.Name, true)
	if err != nil {
		return err
	}
	adminRecord(adminActor(), "", "made a new link for "+admin.Name)
	fmt.Fprintf(stdout, "%s's link, for %d days; their old one has ended. Whoever opens it can do what an admin of the machine does.\n  %s\n",
		admin.Name, int(adminLinkLasts.Hours()/24), adminLinkURL(config, key))
	return nil
}

// adminAdd adds an admin, as hi server admins add and the page's Machine
// view do.
func adminAdd(name, slackID, email, by string) (adminPerson, error) {
	if config, _ := loadAdminConfig(); config.org != "" && !config.OrgApart {
		if _, err := orgChangePeople(config.org, orgPeopleInput{As: by, Action: "add", Name: name, Slack: slackID, Email: email}); err != nil {
			return adminPerson{}, err
		}
		config, _ = loadAdminConfig()
		admin, _ := config.admin(slackID)
		adminRecord(by, "", "made "+admin.Name+" an admin of the server")
		return admin, nil
	}
	name, err := adminCheckName(name)
	if err != nil {
		return adminPerson{}, err
	}
	slackID = strings.TrimSpace(strings.Trim(strings.TrimSpace(slackID), "<@>"))
	if slackID != "" && !slackIDPattern.MatchString(slackID) {
		return adminPerson{}, fmt.Errorf("%q isn't a Slack member ID, such as U012AB3CD", slackID)
	}
	unlock := adminLock()
	config, ok := loadAdminConfig()
	if !ok {
		unlock()
		return adminPerson{}, errors.New("the admin page isn't set up on this machine; hi server init sets it up")
	}
	// One of the org's admins becomes the machine's too.
	if other, taken := config.admin(name); taken && other.Org && !other.Machine && (slackID == "" || slackID == other.Slack) {
		name, slackID = other.Name, other.Slack
	} else if taken {
		unlock()
		return adminPerson{}, fmt.Errorf("%s is an admin already", name)
	} else if slackID != "" {
		if other, taken := config.admin(slackID); taken && !(other.Org && !other.Machine) {
			unlock()
			return adminPerson{}, fmt.Errorf("%s is %s's Slack member ID", slackID, other.Name)
		}
	}
	config.Admins = slices.DeleteFunc(config.Admins, func(a adminPerson) bool { return !a.Machine && a.Slack != "" && a.Slack == slackID })
	admin := adminPerson{Name: name, Slack: slackID, Added: time.Now().UTC(), By: by}
	config.Admins = append(config.Admins, admin)
	err = saveAdminConfig(config)
	unlock()
	if err == nil {
		adminRecord(by, "", "made "+name+" an admin")
	}
	return admin, err
}

// adminRemove takes an admin off the list, and ends their links and
// sign-ins. The last admin stays: the page would have nobody.
func adminRemove(name, by string) (adminPerson, error) {
	if config, _ := loadAdminConfig(); config.org != "" && !config.OrgApart {
		admin, ok := config.admin(name)
		if !ok {
			return adminPerson{}, fmt.Errorf("%s isn't an admin; the admins are %s", name, adminNames(config))
		}
		if _, err := orgChangePeople(config.org, orgPeopleInput{As: by, Action: "remove", Slack: admin.Slack}); err != nil {
			return admin, err
		}
		adminEndAll(admin.Name)
		adminRecord(by, "", "took "+admin.Name+" off the server's admins")
		return admin, nil
	}
	unlock := adminLock()
	config, ok := loadAdminConfig()
	if !ok {
		unlock()
		return adminPerson{}, errors.New("the admin page isn't set up on this machine")
	}
	admin, found := config.admin(name)
	if !found || !admin.Machine {
		unlock()
		return adminPerson{}, fmt.Errorf("%s isn't an admin of the machine; they are %s", name, adminNames(config))
	}
	if machine := slices.DeleteFunc(slices.Clone(config.Admins), func(a adminPerson) bool { return !a.Machine }); len(machine) == 1 {
		unlock()
		return adminPerson{}, fmt.Errorf("%s is the only admin; add another first", admin.Name)
	}
	config.Admins = slices.DeleteFunc(config.Admins, func(a adminPerson) bool { return a.Name == admin.Name })
	err := saveAdminConfig(config)
	unlock()
	if err != nil {
		return admin, err
	}
	// One of the org's admins still signs in, for the org.
	if !admin.Org {
		adminEndAll(admin.Name)
	}
	adminRecord(by, "", "took "+admin.Name+" off the admins")
	return admin, nil
}

func adminAddressCommand(args []string, stdout io.Writer) error {
	config, ok := loadAdminConfig()
	if !ok {
		return errors.New("the admin page isn't set up on this machine; hi server init sets it up")
	}
	usage := usageError{"usage: hi server address [<host> [--https] | <name>.<this machine's domain> | default]"}
	domain, hasDomain := loadHiDomain()
	if len(args) == 0 {
		fmt.Fprintf(stdout, "The admin page is at %s\n", adminURL(config))
		if config.Host == "" {
			if hasDomain {
				fmt.Fprintf(stdout, "hi server address <name>.%s has it at another name under this machine's domain, which hi keeps.\n", domain.Domain)
			}
			fmt.Fprintln(stdout, "hi server address <host> has it at a name your IT team keeps, an A record to its peer or their proxy.")
		}
		return nil
	}
	https := false
	var words []string
	for _, arg := range args {
		switch arg {
		case "--https":
			https = true
		default:
			if strings.HasPrefix(arg, "-") {
				return usage
			}
			words = append(words, arg)
		}
	}
	if len(words) != 1 {
		return usage
	}
	host := strings.ToLower(strings.TrimSuffix(words[0], "."))
	switch {
	case host == "default":
		config.Host, config.HTTPS, config.DomainName = "", false, ""
	case hasDomain && strings.HasSuffix(host, "."+domain.Domain):
		// A name under the machine's domain: hi keeps its record and
		// certificate, as for the peer's name.
		label := strings.TrimSuffix(host, "."+domain.Domain)
		if err := adminCheckDomainLabel(label); err != nil {
			return err
		}
		if https {
			return errors.New("--https is for a name your IT team keeps; hi has a certificate for " + host)
		}
		config.Host, config.HTTPS, config.DomainName = "", false, label
	default:
		if err := appCheckHost(host); err != nil {
			return err
		}
		config.Host, config.HTTPS = host, https
	}
	// Another machine on the domain, or the IT team, may have the name:
	// refused now, not found later in the page's log.
	if config.Host == "" && hasDomain {
		if err := adminCheckNameFree(config, domain); err != nil {
			return err
		}
	}
	unlock := adminLock()
	err := saveAdminConfig(config)
	unlock()
	if err != nil {
		return err
	}
	// A name refused before is looked at again now.
	os.Remove(adminHTTPSTakenFile())
	adminRecord(adminActor(), "", "moved the admin page to "+adminURL(config))
	fmt.Fprintf(stdout, "The admin page is at %s\n", adminURL(config))
	if config.Host != "" {
		fmt.Fprintf(stdout, "Ask your IT team for %s: an A record to %s, or their proxy to it on port 80. The admin page answers there in a minute.\n", config.Host, adminPolicyTarget(config))
	} else if hasDomain && adminHasDomain(config) {
		fmt.Fprintf(stdout, "hi puts %s.%s in the zone, at %s, with the certificate for *.%s, in a minute. NetBird's policy to it needs TCP 443.\n", adminDomainLabel(config), domain.Domain, adminPolicyTarget(config), domain.Domain)
	}
	return nil
}

// adminCheckNameFree refuses the page's name under the domain when the
// zone shows another machine's, or a record hi didn't make, has it. A zone
// hi can't read now doesn't stop the move: the page tries again.
func adminCheckNameFree(config adminConfig, domain hiDomain) error {
	if !adminHasDomain(config) {
		return nil
	}
	dns, err := domain.provider()
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	zone, err := hiDomainZoneNames(ctx, dns, domain)
	if err != nil {
		return nil
	}
	ip, _ := adminDomainTarget(config)
	var record appHTTPSRecord
	if data, err := os.ReadFile(adminHTTPSRecordFile()); err == nil {
		json.Unmarshal(data, &record)
	}
	var mine []string
	if !record.Marked {
		mine = record.Names
	}
	if err := hiDomainCheck(zone, domain, []string{adminDomainLabel(config) + "." + domain.Domain}, ip, mine); err != nil {
		return fmt.Errorf("%w; pick another name", err)
	}
	return nil
}

// adminMergeLists makes the machine's admins and the server's one list
// (hi_server_apps.md, release 3), on a machine that kept them apart: each
// machine admin with a Slack member ID becomes an admin of the server,
// once, and admin.json forgets the flag. It says what it did; an admin
// with no Slack member ID can't be one of the server's, and is named.
func adminMergeLists() []string {
	dir := adminOrgDir()
	if dir == "" || loadOrgPeople(dir).Owner == nil {
		return nil
	}
	unlock := adminLock()
	defer unlock()
	data, err := os.ReadFile(adminConfigPath())
	if err != nil {
		return nil
	}
	var raw map[string]json.RawMessage
	var own adminConfig
	if json.Unmarshal(data, &raw) != nil || json.Unmarshal(data, &own) != nil || !own.OrgApart {
		return nil
	}
	var said []string
	people := loadOrgPeople(dir)
	for _, admin := range own.Admins {
		if admin.Slack == "" {
			said = append(said, fmt.Sprintf("%s was an admin of the machine only, with no Slack member ID: add them with hi server admins add <Slack ID> --name <user>", admin.Name))
			continue
		}
		if _, known := people.find(admin.Slack); known {
			continue
		}
		name := adminServerName(admin.Name)
		if _, taken := people.find(name); taken {
			name = adminServerName(admin.Name + "-" + admin.Slack)
		}
		result, err := orgChangePeople(dir, orgPeopleInput{As: currentUserName(), Action: "add", Name: name, Slack: admin.Slack})
		if err != nil {
			said = append(said, fmt.Sprintf("%s stays out of the server's admins: %v", admin.Name, err))
			continue
		}
		said = append(said, result.Text)
	}
	delete(raw, "org_apart")
	if out, err := json.MarshalIndent(raw, "", "  "); err == nil {
		writeFileAtomic(adminConfigPath(), append(out, '\n'), 0o600)
	}
	return said
}

// adminServerName is a hi user name from an admin's name: lowercase, and
// a dash for what a name can't hold.
func adminServerName(name string) string {
	var out strings.Builder
	for _, char := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case char >= 'a' && char <= 'z', char >= '0' && char <= '9', char == '-', char == '_', char == '.':
			out.WriteRune(char)
		default:
			out.WriteRune('-')
		}
	}
	return strings.Trim(out.String(), "-")
}
