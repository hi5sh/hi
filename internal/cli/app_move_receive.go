package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// The receiving end of a move: hi app __receive <from>, run by sshd for
// the sending machine's key, with the asked command in
// SSH_ORIGINAL_COMMAND.

// appMoveNeeds is what the sending machine says the app needs here.
type appMoveNeeds struct {
	App        string `json:"app"`
	Folder     string `json:"folder"`
	Size       int64  `json:"size"`
	Version    string `json:"version"`
	MachineKey bool   `json:"machine_key,omitempty"` // the lead uses the machine's OpenRouter key
	Domain     string `json:"domain,omitempty"`      // its https names are on this domain
	GitHub     bool   `json:"github,omitempty"`      // the broker pushes with gh
	GitLab     string `json:"gitlab,omitempty"`      // the broker pushes to this GitLab with glab
	Org        string `json:"org,omitempty"`         // the org server it reports to
	// OrgKey is that server's key: the same server is at 127.0.0.1 on its
	// own machine, and at its NetBird name on the others.
	OrgKey        string `json:"org_key,omitempty"`
	ClaudeMachine bool   `json:"claude_machine,omitempty"` // a member uses the machine's Claude Code sign-in
	CodexMachine  bool   `json:"codex_machine,omitempty"`  // a member uses the machine's Codex sign-in
	// Shared are the vault's shared keys the app uses, by name: one the
	// other machine has of its own is the app's only once its admins give
	// it.
	Shared []string `json:"shared,omitempty"`
}

// appMoveReport is the receiving machine's answer to a check: what stops
// the move, and what works differently there.
type appMoveReport struct {
	Machine  string   `json:"machine"`
	Version  string   `json:"version"`
	Problems []string `json:"problems,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// appIncoming is an app this machine is receiving.
type appIncoming struct {
	App    string    `json:"app"`
	Folder string    `json:"folder"`
	From   string    `json:"from"`
	Since  time.Time `json:"since"`
}

func loadAppIncoming(name string) (appIncoming, bool) {
	var incoming appIncoming
	data, err := os.ReadFile(appMoveIncoming(name))
	if err != nil || json.Unmarshal(data, &incoming) != nil || incoming.Folder == "" {
		return incoming, false
	}
	return incoming, true
}

func runAppReceive(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	from := "another machine"
	if len(args) == 1 {
		from = args[0]
	}
	words := strings.Fields(os.Getenv("SSH_ORIGINAL_COMMAND"))
	if len(words) == 0 {
		fmt.Fprintln(stderr, "hi app __receive takes apps from "+from+"; it runs only what hi app move asks")
		return 2
	}
	if err := appReceive(from, words, stdin, stdout, stderr); err != nil {
		var exit appReceiveExit
		if errors.As(err, &exit) {
			return int(exit)
		}
		fmt.Fprintf(stderr, "hi on %s: %v\n", appMoveThisMachine(), err)
		return 1
	}
	return 0
}

func appReceive(from string, words []string, stdin io.Reader, stdout, stderr io.Writer) error {
	command, rest := words[0], words[1:]
	appArg := func() (string, error) {
		if len(rest) < 1 || !appNamePattern.MatchString(rest[0]) {
			return "", errors.New("no app named")
		}
		return rest[0], nil
	}
	switch command {
	case "version":
		fmt.Fprintln(stdout, version)
		return nil
	case "check":
		var needs appMoveNeeds
		if err := json.NewDecoder(io.LimitReader(stdin, 1<<20)).Decode(&needs); err != nil {
			return fmt.Errorf("the check: %w", err)
		}
		return json.NewEncoder(stdout).Encode(appReceiveCheck(needs))
	case "prepare":
		name, err := appArg()
		if err != nil || len(rest) != 2 {
			return errors.New("usage: prepare <app> <folder>")
		}
		return appReceivePrepare(from, name, rest[1], stdout)
	case "rsync":
		return appReceiveRsync(words, stdin, stdout, stderr)
	case "start":
		name, err := appArg()
		if err != nil {
			return err
		}
		return appReceiveStart(name, stdout)
	case "status":
		name, err := appArg()
		if err != nil {
			return err
		}
		return json.NewEncoder(stdout).Encode(appReceiveStatus(name))
	case "abort":
		name, err := appArg()
		if err != nil {
			return err
		}
		return appReceiveAbort(name, stdout)
	case "done":
		name, err := appArg()
		if err != nil {
			return err
		}
		os.Remove(appMoveIncoming(name))
		// Where this machine's admin page is, for the other's to link to.
		answer := map[string]string{}
		if config, ok := loadAdminConfig(); ok && config.Reach != adminReachLocal {
			answer["admin"] = adminURL(config)
		}
		return json.NewEncoder(stdout).Encode(answer)
	}
	return fmt.Errorf("hi app __receive doesn't do %q", command)
}

// appMoveClaudeHere says whether this machine has a Claude sign-in its
// proxies can use, as they read it: a token from hi agent token claude, or
// Claude Code's own sign-in. Tests replace it.
var appMoveClaudeHere = func() error {
	path, err := boxClaudeSecret()
	if err != nil {
		return err
	}
	// A sign-in whose access token ran out is still one: Claude Code
	// refreshes it.
	if token, err := readBoxClaudeToken(path); token == "" {
		return err
	}
	return nil
}

// appMoveGhStatus asks gh whether it is signed in; tests replace it.
var appMoveGhStatus = func() (string, error) {
	out, err := exec.Command("gh", "auth", "status").CombinedOutput()
	return string(out), err
}

// appReceiveCheck is what this machine has and lacks for an app.
func appReceiveCheck(needs appMoveNeeds) appMoveReport {
	here := appMoveThisMachine()
	report := appMoveReport{Machine: here, Version: version}
	problem := func(format string, args ...any) {
		report.Problems = append(report.Problems, fmt.Sprintf(format, args...))
	}
	warn := func(format string, args ...any) {
		report.Warnings = append(report.Warnings, fmt.Sprintf(format, args...))
	}
	if !appNamePattern.MatchString(needs.App) {
		problem("%q isn't an app's name", needs.App)
		return report
	}
	if version != "dev" && needs.Version != "dev" && compareVersions(strings.TrimPrefix(version, "v"), strings.TrimPrefix(needs.Version, "v")) < 0 {
		problem("hi on %s is %s, older than the app's %s: hi update on %s", here, version, needs.Version, here)
	}
	if !filepath.IsAbs(needs.Folder) || strings.ContainsAny(needs.Folder, " \t\n\"'\\") {
		problem("%q can't be the app's folder on "+here+": give a plain absolute path with --dir", needs.Folder)
	} else if err := appReceiveFolderFree(needs.App, needs.Folder); err != nil {
		problem("%v", err)
	}
	if current := appDir(needs.App); fileExists(filepath.Join(current, appConfigFile)) && filepath.Clean(current) != filepath.Clean(needs.Folder) {
		if _, moved := appMovedAway(current); !moved {
			problem("an app named %s is on %s already, in %s", needs.App, here, current)
		}
	}
	for _, tool := range []string{"podman", "rsync"} {
		if _, err := exec.LookPath(tool); err != nil {
			problem("%s isn't installed on %s: hi install there", tool, here)
		}
	}
	if err := hermesInstalled(); err != nil {
		problem("%v", err)
	}
	if !appResticInstalled() {
		warn("restic isn't installed on %s, so the app takes no snapshots there until it is: hi install restic there", here)
	}
	if !appLingers() {
		warn("on %s the app stops when its account logs out, and doesn't start at boot, until someone with sudo runs there: sudo loginctl enable-linger %s", here, currentUserName())
	}
	if free, ok := appFreeSpace(needs.Folder); ok && free < needs.Size+needs.Size/10+1<<30 {
		problem("there's %s free for the app's folder on %s, and it needs %s and some room", qSize(free), here, qSize(needs.Size))
	}
	if needs.MachineKey && hermesReady() != nil {
		problem("the app's lead uses the machine's OpenRouter key, and Hermes on %s has none: hermes setup there, or give the app a key of its own before moving it (hi app key %s)", here, needs.App)
	}
	if needs.Domain != "" {
		if domain := appMoveDomainHere(); domain != needs.Domain {
			if domain == "" {
				warn("%s has no domain, so the app's https names under %s stop working there; it keeps its NetBird name, on http. To keep them: hi net domain %s on %s", here, needs.Domain, needs.Domain, here)
			} else {
				warn("%s's domain is %s, not %s: the app's https names change to %s ones", here, domain, needs.Domain, domain)
			}
		}
	}
	if needs.GitHub {
		if out, err := appMoveGhStatus(); err != nil {
			problem("the app pushes to GitHub, and gh isn't signed in on %s (%s): gh auth login there", here, qFirstLine(out, err.Error()))
		}
	}
	if host := needs.GitLab; host != "" {
		if _, err := appGlabLookPath(); err != nil {
			problem("the app pushes to GitLab, and glab isn't installed on %s: hi install glab there, then glab auth login --hostname %s", here, host)
		} else if out, err := appGlab(host, "", "auth", "status", "--hostname", host); err != nil {
			problem("the app pushes to %s, and glab isn't signed in to it on %s (%s): glab auth login --hostname %s there", host, here, qFirstLine(out, err.Error()), host)
		}
	}
	org, orgKey := "", ""
	if connection, err := loadServerConnection(); err == nil && connection != nil {
		org, orgKey = connection.URL, connection.ServerKey
	}
	if needs.Org != org && (orgKey == "" || needs.OrgKey != orgKey) {
		switch {
		case org == "":
			warn("%s isn't joined to a server, so the app's heartbeats to %s stop there", here, needs.Org)
		case needs.Org == "":
			warn("%s is joined to a server (%s), and the app will report to it", here, org)
		default:
			warn("%s is joined to another server (%s): the app reports there, not to %s", here, org, needs.Org)
		}
	}
	if len(needs.Shared) > 0 && !vaultExists() {
		// The move puts the app's shared keys in this machine's vault, at
		// its very end, after the app has stopped on the other machine.
		names := make([]string, len(needs.Shared))
		for i, shared := range needs.Shared {
			names[i] = "shared/" + shared
		}
		problem("app %s uses %s from the vault, and %s has no vault to keep %s in: move the server here first (hi server restore --from <its folder in the bucket> --no-apps), or make a vault here (hi server vault init)",
			needs.App, adminAnd(names), here, map[bool]string{true: "it", false: "them"}[len(names) == 1])
	} else if len(needs.Shared) > 0 {
		grants := loadVaultShared()
		for _, shared := range needs.Shared {
			if grant := grants[shared]; grant != nil && !slices.Contains(grant.Apps, needs.App) {
				problem("app %s uses shared/%s, and %s has a shared/%s of its own, which it hasn't given the app: an admin here gives it, hi server vault shared give %s %s --coming (or removes this machine's, and the app's is copied in)",
					needs.App, shared, here, shared, shared, needs.App)
			}
		}
	}
	home, _ := os.UserHomeDir()
	if needs.ClaudeMachine && appMoveClaudeHere() != nil {
		shared := ""
		for name := range loadVaultShared() {
			if strings.Contains(name, "claude") {
				shared = name
				break
			}
		}
		if shared != "" {
			warn("app %s uses the machine's Claude sign-in, and %s has none it can use, so its dev box and Claude members stop until it has one: after the move, hi server vault shared give %s %s and hi app signin %s claude --from shared/%s here", needs.App, here, shared, needs.App, needs.App, shared)
		} else {
			warn("app %s uses the machine's Claude sign-in, and %s has none it can use, so its dev box and Claude members stop until it has one: claude there, then /login, or hi agent token claude there", needs.App, here)
		}
	}

	if needs.CodexMachine && !fileExists(filepath.Join(home, ".codex", "auth.json")) {
		warn("a member uses the machine's Codex sign-in, and Codex isn't signed in on %s: codex login there", here)
	}
	return report
}

// appMoveDomainHere is the domain this machine's apps get https names
// under: hi net domain's, or else the older hi app domain's.
func appMoveDomainHere() string {
	if domain, ok := loadHiDomain(); ok {
		return domain.Domain
	}
	return loadAppsSettings().Domain
}

// appReceiveFolderFree says whether the app may be received into folder:
// it isn't there, or it is a copy hi left (one being received, or one
// the app moved away from).
func appReceiveFolderFree(name, folder string) error {
	if !fileExists(folder) {
		return nil
	}
	if fileExists(filepath.Join(folder, appReceivingFile)) {
		return nil
	}
	if _, moved := appMovedAway(folder); moved {
		data, err := os.ReadFile(filepath.Join(folder, appConfigFile))
		var config appConfig
		if err == nil && json.Unmarshal(data, &config) == nil && config.Name == name {
			return nil
		}
	}
	entries, err := os.ReadDir(folder)
	if err == nil && len(entries) == 0 {
		return nil
	}
	return fmt.Errorf("%s is in the way here: move it, or give the app another folder with --dir", folder)
}

// appReceiveFolderAllowed keeps the sender's choice of folder out of
// this account's hidden folders, but for hi's own folder of apps. The
// key of a machine that sends apps "gives no shell" (hi app machines),
// yet it could have an app's files put in a new folder under ~/.config,
// where systemd, a shell or an editor runs what it finds.
func appReceiveFolderAllowed(folder string) error {
	apps := appsDir()
	if strings.HasPrefix(folder+"/", filepath.Clean(apps)+"/") {
		return nil
	}
	for _, part := range strings.Split(folder, "/") {
		if strings.HasPrefix(part, ".") {
			return fmt.Errorf("%s is in a hidden folder (%s): an app is received into %s, or a folder with no hidden part", folder, part, apps)
		}
	}
	return nil
}

// appFreeSpace is the room on the disk that would hold path.
func appFreeSpace(path string) (int64, bool) {
	for dir := path; ; dir = filepath.Dir(dir) {
		var stat syscall.Statfs_t
		if syscall.Statfs(dir, &stat) == nil {
			return int64(stat.Bavail) * int64(stat.Bsize), true
		}
		if dir == filepath.Dir(dir) {
			return 0, false
		}
	}
}

func appReceivePrepare(from, name, folder string, stdout io.Writer) error {
	if !filepath.IsAbs(folder) || strings.ContainsAny(folder, " \t\n\"'\\") {
		return fmt.Errorf("%q isn't a plain absolute path", folder)
	}
	folder = filepath.Clean(folder)
	if err := appReceiveFolderAllowed(folder); err != nil {
		return err
	}
	if err := appReceiveFolderFree(name, folder); err != nil {
		return err
	}
	if incoming, ok := loadAppIncoming(name); ok && incoming.Folder != folder {
		return fmt.Errorf("app %s is being received into %s already", name, incoming.Folder)
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	// A copy the app left here may hold what a box made under another of
	// this account's ids, which rsync can't change or delete.
	for _, dir := range []string{folder, appSnapshotsDir(name)} {
		if err := appOwnAll(dir); err != nil {
			return err
		}
	}
	marker := fmt.Sprintf("from %s, %s\n", from, time.Now().UTC().Format(time.RFC3339))
	if err := os.WriteFile(filepath.Join(folder, appReceivingFile), []byte(marker), 0o600); err != nil {
		return err
	}
	if err := os.MkdirAll(appSnapshotsDir(name), 0o700); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(appIncoming{App: name, Folder: folder, From: from, Since: time.Now().UTC()}, "", "  ")
	if err := os.MkdirAll(filepath.Dir(appMoveIncoming(name)), 0o700); err != nil {
		return err
	}
	if err := writeFileAtomic(appMoveIncoming(name), append(data, '\n'), 0o600); err != nil {
		return err
	}
	fmt.Fprintln(stdout, appSnapshotsDir(name))
	return nil
}

// appOwnAll gives this account back what in dir a box made under another
// of its ids (a container's root is this account; its other users are the
// account's subordinate ids), so rsync can update and delete it.
var appOwnAll = func(dir string) error {
	uid := os.Getuid()
	others := false
	filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || others {
			return filepath.SkipDir
		}
		if info, err := entry.Info(); err == nil {
			if stat, ok := info.Sys().(*syscall.Stat_t); ok && int(stat.Uid) != uid {
				others = true
				return filepath.SkipAll
			}
		}
		return nil
	})
	if !others {
		return nil
	}
	if out, err := exec.Command("podman", "unshare", "chown", "-R", "0:0", dir).CombinedOutput(); err != nil {
		return fmt.Errorf("%s holds files of a box's, under another id, which hi couldn't make this account's (podman unshare chown): %s", dir, qFirstLine(string(out), err.Error()))
	}
	return nil
}

// appRsyncLongOptions are the long options hi app move's rsync sends.
var appRsyncLongOptions = map[string]bool{
	"--server": true, "--delete": true, "--delete-during": true, "--delete-delay": true, "--delete-after": true, "--partial": true, "--inplace": true, "--numeric-ids": true,
}

var appRsyncShortOptions = regexp.MustCompile(`^-[A-Za-z.]+$`)

// appReceiveRsync runs rsync's receiving end for a folder being received,
// or its snapshots, and nothing else.
func appReceiveRsync(words []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(words) < 5 || words[1] != "--server" || words[len(words)-2] != "." {
		return errors.New("only rsync's receiving end runs here")
	}
	for _, word := range words[1 : len(words)-2] {
		if word == "--sender" || (strings.HasPrefix(word, "--") && !appRsyncLongOptions[word]) || (!strings.HasPrefix(word, "--") && !appRsyncShortOptions.MatchString(word)) {
			return fmt.Errorf("rsync's %s isn't taken here", word)
		}
	}
	target := words[len(words)-1]
	if !filepath.IsAbs(target) {
		return errors.New("rsync's target must be an absolute path")
	}
	target = filepath.Clean(target)
	allowed := false
	entries, _ := os.ReadDir(filepath.Dir(appMoveIncoming("x")))
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".json")
		incoming, ok := loadAppIncoming(name)
		if !ok {
			continue
		}
		if target == incoming.Folder || target == filepath.Clean(appSnapshotsDir(name)) {
			allowed = true
		}
	}
	if !allowed {
		return fmt.Errorf("%s isn't an app being received here", target)
	}
	command := exec.Command("rsync", words[1:]...)
	command.Stdin, command.Stdout, command.Stderr = stdin, stdout, stderr
	if err := command.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return appReceiveExit(exit.ExitCode())
		}
		return err
	}
	return nil
}

// appReceiveExit is rsync's exit code, passed on as it is: rsync on the
// other end has said what went wrong.
type appReceiveExit int

func (e appReceiveExit) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

func appReceiveStart(name string, stdout io.Writer) error {
	incoming, ok := loadAppIncoming(name)
	if !ok {
		return fmt.Errorf("app %s isn't being received here", name)
	}
	os.Remove(filepath.Join(incoming.Folder, appMovedFile))
	os.Remove(filepath.Join(incoming.Folder, appReceivingFile))
	if vaultRemovedApp(name) {
		// A removed app's settings by this name give way to the app's own.
		if _, err := vaultPurgeApp(name); err != nil {
			return err
		}
	}
	adopted, err := appAdopt(incoming.Folder, stdout)
	if err == nil && adopted != name {
		err = fmt.Errorf("the folder holds app %s, not %s", adopted, name)
	}
	if err == nil {
		// Its secrets came as files, over the move's connection.
		err = vaultImportApp(name)
	}
	if err == nil {
		err = vaultImportShared(name, stdout)
	}
	if err == nil {
		vaultImportSources(name, stdout)
	}
	if err == nil {
		err = appUp(name, stdout)
	}
	if err != nil {
		os.WriteFile(filepath.Join(incoming.Folder, appReceivingFile), []byte("start failed\n"), 0o600)
		return err
	}
	// It runs here again, if it had moved away from here before.
	os.Remove(appMovedRecordPath(name))
	adminRecord("hi app move", name, "moved the app here from "+incoming.From)
	return nil
}

// appReceivedStatus is how a received app is doing.
type appReceivedStatus struct {
	State string `json:"state"`
	Lead  bool   `json:"lead"`
	Peer  bool   `json:"peer"`
}

func appReceiveStatus(name string) appReceivedStatus {
	return appReceivedStatus{State: appState(name), Lead: appMoveContainerRunning("hi-box-app-" + name), Peer: appMoveContainerRunning(appDevNetContainer(name))}
}

// appMoveContainerRunning says whether a container runs; tests replace it.
var appMoveContainerRunning = func(container string) bool {
	engine, _, err := detectBoxEngine()
	if err != nil {
		return false
	}
	out, err := engine.output("inspect", "-f", "{{.State.Running}}", container)
	return err == nil && strings.TrimSpace(out) == "true"
}

// appReceiveAbort takes back a start that didn't work: the app's service,
// boxes, and link go, and its folder stays, as a copy being received.
func appReceiveAbort(name string, stdout io.Writer) error {
	incoming, ok := loadAppIncoming(name)
	if !ok {
		return fmt.Errorf("app %s isn't being received here", name)
	}
	appStopEverywhere(name)
	os.Remove(appUnitPath(name))
	appRemoveSnapshotTimer(name)
	appSystemctl("daemon-reload")
	if target, err := filepath.EvalSymlinks(filepath.Join(appsDir(), name)); err == nil && filepath.Clean(target) == incoming.Folder {
		os.Remove(filepath.Join(appsDir(), name))
	}
	os.WriteFile(filepath.Join(incoming.Folder, appReceivingFile), []byte("aborted\n"), 0o600)
	// The copy stays; the secrets that came with it don't. The next try
	// sends them again.
	for _, secret := range []string{filepath.Join(incoming.Folder, "secrets.json"), filepath.Join(incoming.Folder, filepath.Base(appSharedExportFile(name))), appSnapshotKey(name)} {
		os.Remove(secret)
	}
	fmt.Fprintf(stdout, "App %s is stopped here; its copy stays in %s for the next try, without its secrets.\n", name, incoming.Folder)
	return nil
}

// appStopEverywhere stops an app's service, timer, and every box of its,
// the NetBird peer too, so nothing of it runs on this machine.
func appStopEverywhere(name string) {
	appSystemctl("disable", "--now", appUnitName(name))
	appSystemctl("disable", "--now", appSnapshotUnitName(name)+".timer")
	var boxes []string
	for _, task := range loadAppTasks(name) {
		if task.Box != "" && fileExists(boxStateFile(task.Box)) {
			boxes = append(boxes, task.Box)
		}
	}
	appRemoveContainers(name, boxes)
}
