package cli

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The hi server commands: init, run, provider, user, requests, approve, ls, stop, audit.

func orgFlags(name string, stderr io.Writer) (*flagSet, *string) {
	flags := newComputeFlags("server "+name, stderr)
	dir := flags.String("dir", "", "state directory")
	return &flagSet{flags}, dir
}

func orgInitCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("init", stderr)
	listen := flags.String("listen", "", "address to listen on")
	ownerSlack := flags.String("owner", "", "the server owner's Slack member ID")
	ownerEmail := flags.String("email", "", "the server owner's email")
	ownerName := flags.String("owner-name", "", "the owner's hi user name (default: from their email)")
	noStart := flags.Bool("no-start", false, "don't install and start the server's user service")
	pageLocal := flags.Bool("local", false, "the admin page on this machine only, 127.0.0.1:1984")
	pageNetbird := flags.String("netbird", "", "the admin page's own NetBird peer: its setup key, in a file")
	peerKeyFile := flags.String("setup-key-file", "", "the server's own NetBird peer: its setup key, in a file")
	peerManagement := flags.String("management-url", "", "the peer's network's management server, when it isn't NetBird's own")
	peerName := flags.String("peer-name", "", "the peer's name on the network (default <machine>-server)")
	if _, err := flags.parse(args); err != nil {
		return err
	}
	dir, err := orgDirectory(*dirFlag)
	if err != nil {
		return err
	}
	// The server's NetBird peer of its own (org_peer.go), with a setup
	// key; or the machine's NetBird address, as before it had one.
	previous, previousErr := loadServerConfig(dir)
	hasPeer := previousErr == nil && previous.Peer != nil
	var peerKey []byte
	if !hasPeer && *listen == "" {
		if peerKey, err = orgInitPeerKey(*peerKeyFile, stdin, stdout); err != nil {
			return err
		}
		defer clear(peerKey)
	}
	switch {
	case peerKey != nil:
		if _, err := serverPeerEngine(); err != nil {
			return err
		}
	case hasPeer && *listen == "":
		*listen = previous.Listen
	case *listen == "":
		address, err := netbirdAddress()
		if err != nil {
			return fmt.Errorf("%v; or give the server a NetBird peer of its own: hi server init --setup-key-file <file>", err)
		}
		*listen = net.JoinHostPort(address, strconv.Itoa(serverDefaultPort))
	}
	if *listen != "" {
		if _, _, err := net.SplitHostPort(*listen); err != nil {
			return usageError{fmt.Sprintf("--listen %q is not host:port", *listen)}
		}
	}
	// A machine joined to another org stays there until it leaves: its
	// apps would ask that one for compute while the page showed this one.
	// An org in a folder of its own (--dir) isn't the machine's. The
	// machine's own hi reaches a server with a peer on 127.0.0.1.
	ownURL := "http://" + serverLocalListen
	if peerKey == nil && !hasPeer {
		ownURL, _ = normalizeServerURL(*listen)
	}
	ownURLs := map[string]bool{ownURL: true, "http://" + serverLocalListen: true}
	for _, address := range []string{*listen, previous.Listen} {
		if address != "" {
			if url, err := normalizeServerURL(address); err == nil {
				ownURLs[url] = true
			}
		}
	}
	var apps []string
	if *dirFlag == "" {
		if existing, err := loadServerConnection(); err != nil {
			return err
		} else if existing != nil && !ownURLs[existing.URL] {
			return fmt.Errorf("this machine is joined through the server at %s, and its apps get their compute there; to run a server of its own, leave that one first: hi server leave", existing.URL)
		}
		apps = orgMachineApps()
	}
	// Every org has an owner: asked at a terminal, or given as flags.
	owner := orgPeopleInput{As: currentUserName(), Action: "owner", Slack: *ownerSlack, Email: *ownerEmail, Name: *ownerName}
	hasOwner := loadOrgPeople(dir).Owner != nil
	if !hasOwner {
		if owner.Slack == "" && interactive(stdin, stdout) {
			fmt.Fprintln(stdout, "Every server has an owner: the first approver, and the first admin of its admin page.")
			owner.Slack = adminAsk(stdin, stdout, "The owner's Slack member ID (in Slack: their profile, ⋮, Copy member ID)", "")
			if owner.Email == "" {
				owner.Email = adminAsk(stdin, stdout, "The owner's email", "")
			}
		}
		if owner.Slack == "" || owner.Email == "" {
			return usageError{"a server has an owner: hi server init --owner <Slack member ID> --email <address>"}
		}
		if _, err := orgCheckPerson(owner, true); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if previousErr == nil {
		// Run again: the address changes, and what an admin set stays.
		if _, err := updateServerConfig(dir, func(c *serverConfig) error { c.Listen = *listen; return nil }); err != nil {
			return err
		}
	} else {
		if err := writeJSONFile(filepath.Join(dir, "config.json"), serverConfig{Listen: *listen}, 0o600); err != nil {
			return err
		}
	}
	_, err = os.Stat(filepath.Join(dir, "state.json"))
	fresh := errors.Is(err, os.ErrNotExist)
	if fresh {
		server, err := openServer(dir, io.Discard)
		if err != nil {
			return err
		}
		if err := server.saveLocked(); err != nil {
			return err
		}
	}
	if !hasOwner {
		result, err := orgChangePeople(dir, owner)
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, result.Text)
	}
	if len(apps) > 0 {
		if err := orgInitBesideApps(dir, ownURL, fresh, apps, stdout); err != nil {
			return err
		}
	}
	executable, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	fmt.Fprintf(stdout, "The server's state is in %s, readable only by you.\n", dir)
	joinWith := *listen
	if peerKey != nil {
		status, err := serverNetJoin(dir, serverNetJoinOptions{Key: peerKey, ManagementURL: *peerManagement, Name: *peerName}, currentUserName(), stdout)
		if err != nil {
			return fmt.Errorf("the server's NetBird peer: %w; hi server net join tries again", err)
		}
		joinWith = serverJoinAddress(status)
		fmt.Fprintf(stdout, "The server is on NetBird as %s, a peer of its own: it moves to another network without the machine (hi server net join).\n", joinWith)
	} else if hasPeer {
		if view, err := serverNetViewOf(dir); err == nil && view.Join != "" {
			joinWith = view.Join
		}
	}
	fmt.Fprintf(stdout, "Devices join with: hi server join %s\n\n", joinWith)
	started := false
	switch system := systemOrgUnit(); {
	case system != "":
		fmt.Fprintf(stdout, "%s runs it, as a system service; hi update moves it to a user service.\n", system)
		started = true
	case *noStart || *dirFlag != "":
		fmt.Fprintf(stdout, "Its user service, for %s:\n\n%s\n", orgUserUnitPath(), orgUserUnitText(executable, dir))
	default:
		if err := os.MkdirAll(filepath.Dir(orgUserUnitPath()), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(orgUserUnitPath(), []byte(orgUserUnitText(executable, dir)), 0o644); err != nil {
			return err
		}
		for _, step := range [][]string{{"daemon-reload"}, {"enable", orgUnit}, {"restart", orgUnit}} {
			if out, err := appSystemctl(step...); err != nil {
				return fmt.Errorf("systemctl --user %s: %s", strings.Join(step, " "), qFirstLine(out, err.Error()))
			}
		}
		fmt.Fprintf(stdout, "The server runs, as the user service %s (journalctl --user -u %s says how it goes).\n", orgUnit, orgUnit)
		started = true
		if !appLingers() {
			fmt.Fprintf(stdout, "It stops when you log out, and doesn't start at boot, until you run:\n  sudo loginctl enable-linger %s\n", currentUserName())
		}
	}
	// The admin page is the server's (hi_server_apps.md, release 3): it
	// starts with it, and its owner is the page's first admin.
	pageStarted := false
	if started {
		var pageArgs []string
		if *pageLocal {
			pageArgs = append(pageArgs, "--local")
		}
		if *pageNetbird != "" {
			pageArgs = append(pageArgs, "--netbird", *pageNetbird)
		}
		fmt.Fprintln(stdout)
		if err := adminStart(pageArgs, stdin, stdout); err != nil {
			fmt.Fprintf(stdout, "The admin page didn't start: %v\nhi server init --local starts it on this machine only; hi server init --netbird <setup key file> on a NetBird peer of its own.\n", err)
		} else {
			pageStarted = true
		}
	}
	fmt.Fprintln(stdout, "\nNext:")
	fmt.Fprintln(stdout, "  hi server provider add runpod    (or shadeform)")
	if !started {
		fmt.Fprintln(stdout, "  hi server run")
	}
	fmt.Fprintln(stdout, "  hi server slack setup            approvals in Slack")
	if pageStarted {
		fmt.Fprintln(stdout, "  hi server link                   a new sign-in link to the admin page")
	}
	if _, set := loadMachineHeartbeat(); !set {
		fmt.Fprintln(stdout, "  hi heartbeat <url>            so someone hears if this machine stops: a check at a service such as healthchecks.io")
	}
	return nil
}

// orgMachineApps are the apps on this machine; tests replace it.
var orgMachineApps = func() []string {
	var names []string
	for _, app := range adminApps() {
		names = append(names, app.Name)
	}
	return names
}

// orgInitBesideApps is hi server init on a machine with apps: the machine
// joins its own org, under the owner's name, so its apps' compute goes
// through it; the admin page keeps the machine's admins, and the owner
// is one of them; and it says what sharing the machine means.
func orgInitBesideApps(dir, url string, fresh bool, apps []string, stdout io.Writer) error {
	owner := loadOrgPeople(dir).Owner
	if owner == nil {
		return nil
	}
	if connection, _ := loadServerConnection(); connection == nil && fresh {
		key, err := loadDeviceKey(true)
		if err != nil {
			return err
		}
		public := devicePublicKey(key)
		decoded, err := decodeDeviceKey(public)
		if err != nil {
			return err
		}
		server, err := openServer(dir, io.Discard)
		if err != nil {
			return err
		}
		hostname, _ := os.Hostname()
		fingerprint := keyFingerprint(decoded)
		server.mu.Lock()
		if server.state.Users[owner.Name] == nil {
			server.state.Users[owner.Name] = &serverUser{Name: owner.Name, Group: orgInitGroup, Added: computeNow()}
		}
		server.state.Devices[fingerprint] = &serverDevice{Fingerprint: fingerprint, PublicKey: public, User: owner.Name, Hostname: hostname, Added: computeNow()}
		err = server.saveLocked()
		server.mu.Unlock()
		if err != nil {
			return err
		}
		server.audit(currentUserName(), "added user", owner.Name, orgInitGroup+", with "+hostname+", at hi server init beside the machine's apps")
		if err := saveServerConnection(serverConnection{URL: url, User: owner.Name, Group: orgInitGroup}); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "This machine joined the server as %s (%s), so its apps get their compute through it.\n", owner.Name, orgInitGroup)
	} else if connection == nil {
		fmt.Fprintf(stdout, "So this machine's apps get their compute through the server: hi server join %s\n", url)
	}
	// One list of admins (hi_server_apps.md, release 3): the page's
	// admins with a Slack member ID become the server's.
	if data, err := os.ReadFile(adminConfigPath()); err == nil {
		var raw map[string]json.RawMessage
		if json.Unmarshal(data, &raw) == nil {
			raw["org_apart"] = json.RawMessage("true")
			if out, err := json.MarshalIndent(raw, "", "  "); err == nil {
				writeFileAtomic(adminConfigPath(), append(out, '\n'), 0o600)
			}
			for _, line := range adminMergeLists() {
				fmt.Fprintln(stdout, line)
			}
		}
	}
	fmt.Fprintf(stdout, "\nThis machine runs %d app%s too. The server's owner and admins run them, on the admin page, and approve; the server and the apps run as the same account, and hi update restarts them together.\n\n",
		len(apps), map[bool]string{true: "", false: "s"}[len(apps) == 1])
	return nil
}

// orgInitGroup is the group the machine joins its own org in.
const orgInitGroup = "staff"

func orgRunCommand(args []string, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("run", stderr)
	if _, err := flags.parse(args); err != nil {
		return err
	}
	dir, err := orgDirectory(*dirFlag)
	if err != nil {
		return err
	}
	if *dirFlag == "" {
		if err := moveOrgDirectory(dir, stdout); err != nil {
			return err
		}
		// The machine's vault: this server holds its key (vault_server.go),
		// opened now if a slot or systemd's keeping opens it; made the
		// first time, and every secret file moved into it. A file it can't
		// take stays as it is.
		vaultServing = newVaultHold()
		vaultServing.start(stdout)
		vaultUpgradeServerUnit(stdout)
		if err := ensureVault(stdout); err != nil {
			fmt.Fprintf(stdout, "hi: %v\n", err)
		}
		go vaultFinishMove(stdout)
		// The daily backup queue, from the hi that runs now: installed
		// here, so an update's restart brings it (hi_server_backups.md).
		if orgUserUnitHere() {
			go func() {
				if err := serverBackupsEnsureTimer(stdout); err != nil {
					fmt.Fprintf(stdout, "hi: the backup queue's timer: %v; the apps keep their own\n", err)
				}
			}()
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return fmt.Errorf("no server in %s; run `hi server init` first", dir)
	}
	var config serverConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return err
	}
	server, err := openServer(dir, stdout)
	if err != nil {
		return err
	}
	if config.FallbackPriceFactor != 0 {
		server.fallback.factor = config.FallbackPriceFactor
	}
	if config.FallbackPriceExtra != nil {
		server.fallback.extra = *config.FallbackPriceExtra
	}
	if len(server.providers) == 0 {
		fmt.Fprintln(stderr, "hi: warning: no provider keys yet; add one with `hi server provider add runpod` or `shadeform`")
	}
	server.net.load(dir, config)
	server.exposure.listen = exposeListenAddress(config)
	if config.Peer != nil && config.ExposeListen != "off" {
		// Cloud runs reach the server through its peer, on its network.
		server.exposure.peer, server.exposure.listen = serverPeerContainer(config.Peer.ID), "unix:"+serverInstanceSocket(dir)
	}
	// The server's way out: through its peer to what's on the peer's
	// network (served models, team stores), direct to everything else.
	if transport, ok := http.DefaultTransport.(*http.Transport); ok {
		transport.DialContext = server.net.dialContext
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return server.serve(ctx, config.Listen)
}

// adminClient talks to the running server over its admin socket.
func adminClient(dir string) (*http.Client, error) {
	socket := filepath.Join(dir, "admin.sock")
	if _, err := os.Stat(socket); err != nil {
		return nil, fmt.Errorf("the server is not running in %s; start it with `hi server run`.\n"+
			"This runs on the server box. On a device, see `hi server status`; ask your IT team for the rest", dir)
	}
	return unixHTTPCallClient(socket, 2*time.Minute), nil
}

func adminCall(dirFlag, method, path string, body, result any) error {
	dir, err := orgDirectory(dirFlag)
	if err != nil {
		return err
	}
	client, err := adminClient(dir)
	if err != nil {
		return err
	}
	return doJSON(client, method, "http://hi-server"+path, body, result, nil)
}

// doJSON sends a JSON request, optionally signed, and decodes the reply or
// the server's error message.
func doJSON(client *http.Client, method, url string, body, result any, key ed25519.PrivateKey) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	request, err := http.NewRequest(method, url, strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", "hi/"+version)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if key != nil {
		signRequest(request, key, payload)
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return err
	}
	if response.StatusCode >= 300 {
		var problem apiError
		if json.Unmarshal(data, &problem) == nil && problem.Error != "" {
			return &serverReplyError{status: response.StatusCode, message: problem.Error, enroll: problem.Enroll}
		}
		return &serverReplyError{status: response.StatusCode, message: strings.TrimSpace(string(data))}
	}
	if result == nil {
		return nil
	}
	return json.Unmarshal(data, result)
}

type serverReplyError struct {
	status  int
	message string
	enroll  string
}

func (e *serverReplyError) Error() string { return e.message }

func currentUserName() string {
	for _, name := range []string{os.Getenv("USER"), os.Getenv("LOGNAME")} {
		if name != "" {
			return name
		}
	}
	return "admin"
}

func orgProviderCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("provider", stderr)
	as := flags.String("as", currentUserName(), "who is acting")
	positional, err := flags.parse(args)
	if err != nil {
		return err
	}
	usage := usageError{"usage: hi server provider add|remove <provider> | list"}
	switch {
	case len(positional) == 1 && positional[0] == "list":
		var names []string
		if err := adminCall(*dirFlag, http.MethodGet, "/admin/providers", nil, &names); err != nil {
			return err
		}
		if len(names) == 0 {
			fmt.Fprintln(stdout, "No provider keys yet; add one with `hi server provider add runpod` or `shadeform`.")
		}
		for _, name := range names {
			fmt.Fprintln(stdout, name)
		}
		return nil
	case len(positional) == 2 && positional[0] == "add":
		name := positional[1]
		if _, ok := serverProviderFactories[name]; !ok {
			return usageError{fmt.Sprintf("%q can't be managed yet; managed providers: %s",
				name, strings.Join(managedProviderNames(), ", "))}
		}
		dir, err := orgDirectory(*dirFlag)
		if err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(dir, "config.json")); err != nil {
			return fmt.Errorf("no server in %s; run `hi server init` first", dir)
		}
		key, err := readProviderKey(name, stdin, stdout)
		if err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(dir, "admin.sock")); err == nil {
			body := map[string]string{"as": *as, "name": name, "key": key}
			if err := adminCall(*dirFlag, http.MethodPost, "/admin/providers", body, nil); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "Connected devices can now use %s through this server.\n", name)
			return nil
		}
		// The server isn't running: check the key and store it for its next start.
		if check := serverKeyCheck[name]; check != nil {
			if err := check(key); err != nil {
				return err
			}
		}
		server, err := openServer(dir, io.Discard)
		if err != nil {
			return err
		}
		server.keys[name] = key
		if err := server.saveKeysLocked(); err != nil {
			return err
		}
		server.audit(*as, "set provider key", name, "")
		fmt.Fprintf(stdout, "Saved the %s key. Start the server with `hi server run`.\n", name)
		return nil
	case len(positional) == 2 && positional[0] == "remove":
		path := "/admin/providers/" + positional[1] + "?as=" + *as
		if err := adminCall(*dirFlag, http.MethodDelete, path, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Removed the %s key. Running instances keep running; stop them first if needed.\n", positional[1])
		return nil
	}
	return usage
}

// readProviderKey asks for a key without echo, or reads it from stdin in
// scripts. It never appears in arguments or output.
func readProviderKey(provider string, stdin io.Reader, stdout io.Writer) (string, error) {
	if file, ok := stdin.(*os.File); ok && isTerminal(stdin) {
		fmt.Fprintf(stdout, "%s API key (paste it; it shows as *): ", provider)
		key, err := readSecret(file, stdout)
		fmt.Fprintln(stdout)
		if err != nil {
			return "", err
		}
		if len(strings.TrimSpace(string(key))) == 0 {
			return "", errors.New("no key was entered")
		}
		fmt.Fprintf(stdout, "Got %d characters; checking the key with %s...\n", len(strings.TrimSpace(string(key))), provider)
		return strings.TrimSpace(string(key)), nil
	}
	line, err := readLine(stdin)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if strings.TrimSpace(line) == "" {
		return "", errors.New("no key given; run this in a terminal, or pipe the key on stdin")
	}
	return strings.TrimSpace(line), nil
}

func orgUserCommand(args []string, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("user", stderr)
	as := flags.String("as", currentUserName(), "who is acting")
	group := flags.String("group", "", "group")
	key := flags.String("key", "", "device key from `hi server key`")
	positional, err := flags.parse(args)
	if err != nil {
		return err
	}
	switch {
	case len(positional) == 1 && positional[0] == "list":
		var rows []struct {
			Name    string         `json:"name"`
			Group   string         `json:"group"`
			Devices []serverDevice `json:"devices"`
		}
		if err := adminCall(*dirFlag, http.MethodGet, "/admin/users", nil, &rows); err != nil {
			return err
		}
		if len(rows) == 0 {
			fmt.Fprintln(stdout, "No users yet.")
			return nil
		}
		table := newTable(stdout)
		fmt.Fprintln(table, "USER\tGROUP\tDEVICE\tLAST SEEN")
		for _, row := range rows {
			if len(row.Devices) == 0 {
				fmt.Fprintf(table, "%s\t%s\t-\t-\n", row.Name, row.Group)
			}
			for _, device := range row.Devices {
				seen := "never"
				if !device.LastSeen.IsZero() {
					seen = formatDuration(computeNow().Sub(device.LastSeen)) + " ago"
				}
				fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", row.Name, row.Group, device.Hostname, seen)
			}
		}
		return table.Flush()
	case len(positional) == 2 && positional[0] == "add":
		if *group == "" {
			return usageError{"usage: hi server user add <user> --group <group> [--key <device key>]"}
		}
		body := map[string]string{"as": *as, "name": positional[1], "group": *group, "key": *key}
		if err := adminCall(*dirFlag, http.MethodPost, "/admin/users", body, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Added %s to %s.\n", positional[1], *group)
		if *key != "" {
			fmt.Fprintln(stdout, "That device can connect without waiting for approval.")
		}
		return nil
	case len(positional) == 2 && positional[0] == "remove":
		if err := adminCall(*dirFlag, http.MethodDelete, "/admin/users/"+positional[1]+"?as="+*as, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Removed %s and their devices. Stop their instances with `hi server stop --user %s`.\n",
			positional[1], positional[1])
		return nil
	}
	return usageError{"usage: hi server user add <u> --group G [--key K] | remove <u> | list"}
}

func orgRequestsCommand(args []string, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("requests", stderr)
	all := flags.Bool("all", false, "every request")
	positional, err := flags.parse(args)
	if err != nil {
		return err
	}
	if len(positional) != 0 {
		return usageError{"usage: hi server requests [--all]"}
	}
	path := "/admin/requests"
	if *all {
		path += "?all=1"
	}
	var requests []serverRequest
	if err := adminCall(*dirFlag, http.MethodGet, path, nil, &requests); err != nil {
		return err
	}
	if len(requests) == 0 {
		fmt.Fprintln(stdout, "Nothing is waiting for a decision.")
		return nil
	}
	table := newTable(stdout)
	fmt.Fprintln(table, "ID\tSTATE\tUSER\tWAITING\tWHAT")
	for _, request := range requests {
		what := fmt.Sprintf("join from %s", request.Hostname)
		switch request.Kind {
		case "compute":
			what = describeServerRequest(&request)
		case "serve":
			what = fmt.Sprintf("serve %s (%s) from %s to hi server ai: %s", orgModelID(request.Name), request.Model, request.Hostname, request.Reason)
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", request.ID, request.State, request.User,
			formatDuration(computeNow().Sub(request.Created)), what)
	}
	return table.Flush()
}

func orgDecideCommand(decision string, args []string, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags(decision, stderr)
	as := flags.String("as", currentUserName(), "who is deciding")
	group := flags.String("group", "", "group for a new user")
	reason := flags.String("reason", "", "why it is denied")
	positional, err := flags.parse(args)
	if err != nil {
		return err
	}
	if len(positional) != 1 {
		return usageError{fmt.Sprintf("usage: hi server %s <request id>", decision)}
	}
	body := map[string]string{"as": *as, "group": *group, "reason": *reason}
	var request serverRequest
	if err := adminCall(*dirFlag, http.MethodPost, "/admin/requests/"+positional[0]+"/"+decision, body, &request); err != nil {
		return err
	}
	switch {
	case decision == "deny":
		fmt.Fprintf(stdout, "Denied %s for %s.\n", request.ID, request.User)
	case request.Kind == "enroll":
		fmt.Fprintf(stdout, "Approved %s's device %s (%s).\n", request.User, request.Hostname, request.Group)
	case request.Kind == "serve":
		fmt.Fprintf(stdout, "Approved %s; devices reach %s's model through hi server ai as %s.\n", request.ID, request.User, orgModelID(request.Name))
	default:
		fmt.Fprintf(stdout, "Approved %s; starting %s/%s for %s.\n", request.ID, request.Provider, request.Name, request.User)
	}
	return nil
}

func orgListCommand(args []string, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("ls", stderr)
	positional, err := flags.parse(args)
	if err != nil {
		return err
	}
	if len(positional) != 0 {
		return usageError{"usage: hi server ls"}
	}
	var leases []serverLease
	if err := adminCall(*dirFlag, http.MethodGet, "/admin/instances", nil, &leases); err != nil {
		return err
	}
	if len(leases) == 0 {
		fmt.Fprintln(stdout, "Nothing is running.")
		return nil
	}
	now := computeNow()
	table := newTable(stdout)
	fmt.Fprintln(table, "NAME\tUSER\tPROVIDER\tHARDWARE\tRATE\tUP\tSTOPS IN")
	for _, lease := range leases {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", lease.Name, lease.User, lease.Provider, lease.Hardware,
			lease.Rate, formatDuration(now.Sub(lease.Started)), formatDuration(lease.Deadline.Sub(now)))
	}
	return table.Flush()
}

func orgStopCommand(args []string, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("stop", stderr)
	as := flags.String("as", currentUserName(), "who is acting")
	user := flags.String("user", "", "stop everything this user runs")
	all := flags.Bool("all", false, "stop everything")
	positional, err := flags.parse(args)
	if err != nil {
		return err
	}
	chosen := 0
	for _, set := range []bool{len(positional) == 1, *user != "", *all} {
		if set {
			chosen++
		}
	}
	if chosen != 1 || len(positional) > 1 {
		return usageError{"usage: hi server stop <name> | --user <user> | --all"}
	}
	body := map[string]any{"as": *as, "user": *user, "all": *all}
	if len(positional) == 1 {
		body["name"] = positional[0]
	}
	var result map[string][]string
	if err := adminCall(*dirFlag, http.MethodPost, "/admin/stop", body, &result); err != nil {
		return err
	}
	for _, name := range result["stopped"] {
		fmt.Fprintf(stdout, "Stopped %s.\n", name)
	}
	if failed := result["failed"]; len(failed) > 0 {
		return errors.New(strings.Join(failed, "; "))
	}
	return nil
}

func orgAuditCommand(args []string, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("audit", stderr)
	since := flags.String("since", "7d", "how far back")
	positional, err := flags.parse(args)
	if err != nil {
		return err
	}
	if len(positional) != 0 {
		return usageError{"usage: hi server audit [--since 7d]"}
	}
	window, err := parseLifetime(*since)
	if err != nil || window == noLimit {
		return usageError{fmt.Sprintf("invalid --since %q; use e.g. 24h or 7d", *since)}
	}
	dir, err := orgDirectory(*dirFlag)
	if err != nil {
		return err
	}
	if !fileExists(filepath.Join(dir, auditLogFile)) {
		fmt.Fprintln(stdout, "Nothing has happened yet.")
		return nil
	}
	for _, entry := range auditRead(dir, computeNow().Add(-window)) {
		fmt.Fprintf(stdout, "%s  %s\n", entry.Time.Local().Format("2006-01-02 15:04"), auditLine(entry))
	}
	return nil
}

// tellSharedKeys posts what checkSharedKeys found in the server's Slack
// channel; the audit log and the Vault tab have it too.
func (s *orgServer) tellSharedKeys() {
	for _, text := range checkSharedKeys(time.Now()) {
		fmt.Fprintln(s.log, "hi server: "+text)
		s.notifyChannel(":warning: " + text)
	}
}
