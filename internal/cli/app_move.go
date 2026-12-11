package cli

// hi app move: an app from this machine to another with hi, with a stop of
// about a minute and the same addresses (docs/specs/ideas/hi_app_move.md,
// release 1).
//
// An app is a folder, and its addresses are its own NetBird peer's, whose
// identity is in the folder (dev/netbird). So moving the folder, secrets
// and identity with it, moves the app to the same addresses. What lives
// beside the folder goes too (its snapshots and their key) or is made
// again by hi app up on the other machine (its link, units, and boxes).
//
// The machines talk over SSH, with a key of hi's own. On the receiving
// machine that key runs only hi app __receive (a forced command), which
// checks, takes files into the folder being received, starts the app, and
// reports; it gives no shell.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	appMovedFile     = "moved.json"    // in a folder that moved away
	appReceivingFile = ".hi-receiving" // in a folder being received
	appMoveKeyMarker = "hi-move-from:" // the comment on a sending machine's key
)

// These are replaced in tests.
var (
	appMoveStartPatience = 10 * time.Minute
	appMovePoll          = 5 * time.Second
)

// appMoveDir holds this machine's key for moving apps, the hosts it has
// pinned, and the apps it is receiving.
func appMoveDir() string { return filepath.Join(filepath.Dir(appsDir()), "move") }

func appMoveKey() string        { return filepath.Join(appMoveDir(), "id_ed25519") }
func appMoveKnownHosts() string { return filepath.Join(appMoveDir(), "known_hosts") }
func appMoveIncoming(name string) string {
	return filepath.Join(appMoveDir(), "incoming", name+".json")
}

// appMoved is moved.json: where a folder's app went, and how the move
// went. The sending machine keeps a copy in move/moved/<app>.json, since
// the app's link here goes with the move.
type appMoved struct {
	App      string    `json:"app,omitempty"`
	To       string    `json:"to"`
	At       time.Time `json:"at"`
	By       string    `json:"by,omitempty"`
	Folder   string    `json:"folder,omitempty"`   // what it left here
	Size     int64     `json:"size,omitempty"`     // the folder and its snapshots, copied
	Took     int       `json:"took,omitempty"`     // seconds, the whole move
	Stopped  int       `json:"stopped,omitempty"`  // seconds the app was stopped
	Snapshot string    `json:"snapshot,omitempty"` // taken just before it
	Admin    string    `json:"admin,omitempty"`    // the other machine's admin page
}

func appMovedRecordPath(name string) string {
	return filepath.Join(appMoveDir(), "moved", name+".json")
}

// loadAppMovedRecord is this machine's record of an app it moved away.
func loadAppMovedRecord(name string) (appMoved, bool) {
	var moved appMoved
	if !appNamePattern.MatchString(name) {
		return moved, false
	}
	data, err := os.ReadFile(appMovedRecordPath(name))
	if err != nil || json.Unmarshal(data, &moved) != nil || moved.To == "" {
		return moved, false
	}
	moved.App = name
	return moved, true
}

// appsMovedAway are the apps this machine moved away and doesn't run
// again, newest first.
func appsMovedAway() []appMoved {
	entries, _ := os.ReadDir(filepath.Join(appMoveDir(), "moved"))
	list := []appMoved{}
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".json")
		if moved, ok := loadAppMovedRecord(name); ok && !fileExists(filepath.Join(appsDir(), name)) {
			list = append(list, moved)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].At.After(list[j].At) })
	return list
}

// appMovedAway says where the app in folder went, or "" when it didn't.
func appMovedAway(folder string) (appMoved, bool) {
	var moved appMoved
	data, err := os.ReadFile(filepath.Join(folder, appMovedFile))
	if err != nil {
		return moved, false
	}
	json.Unmarshal(data, &moved)
	return moved, true
}

// appMovedError refuses to start an app whose folder moved away, or is
// being received.
func appMovedError(name, folder string) error {
	if moved, ok := appMovedAway(folder); ok {
		return fmt.Errorf("app %s moved to %s on %s, and runs there; this folder is what it left. To bring it back, on %s: hi app move %s %s",
			name, moved.To, moved.At.Local().Format("Jan 2 15:04"), moved.To, name, appMoveThisMachine())
	}
	if fileExists(filepath.Join(folder, appReceivingFile)) {
		return fmt.Errorf("app %s is being moved here, and starts when the move is done", name)
	}
	return nil
}

// appMoveThisMachine is this machine's name as other machines reach it:
// its name on NetBird (ws1.corp.example), or its hostname without one.
// Tests replace it.
var appMoveThisMachine = func() string {
	appMoveNameOnce.Do(func() {
		appMoveName, _ = os.Hostname()
		if status, err := machineNetbirdStatus(); err == nil && status.named() {
			appMoveName = status.FQDN
		}
		if appMoveName == "" {
			appMoveName = "this machine"
		}
	})
	return appMoveName
}

var (
	appMoveNameOnce sync.Once
	appMoveName     string
)

// appEnsureMoveKey makes this machine's key for moving apps once, and
// returns its public half.
func appEnsureMoveKey() (string, error) {
	if !fileExists(appMoveKey()) {
		if err := os.MkdirAll(appMoveDir(), 0o700); err != nil {
			return "", err
		}
		out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "hi-move@"+appMoveThisMachine(), "-f", appMoveKey()).CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("ssh-keygen: %s", qFirstLine(string(out), err.Error()))
		}
	}
	data, err := os.ReadFile(appMoveKey() + ".pub")
	if err != nil {
		return "", err
	}
	fields := strings.Fields(string(data))
	if len(fields) < 2 {
		return "", fmt.Errorf("%s.pub isn't a public key", appMoveKey())
	}
	return fields[0] + " " + fields[1], nil
}

// ---------------------------------------------------------------------------
// hi app move <app> <machine>

type appMoveOptions struct {
	app, machine, dir string
	check, now, yes   bool
}

func appMoveCommand(args []string, stdin io.Reader, stdout io.Writer) error {
	usage := usageError{"usage: hi app move <app> <machine> [--check] [--now] [--yes] [--dir <folder there>]"}
	var options appMoveOptions
	var words []string
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case arg == "--check":
			options.check = true
		case arg == "--now":
			options.now = true
		case arg == "--yes" || arg == "-y":
			options.yes = true
		case arg == "--dir" && i+1 < len(args):
			i++
			options.dir = args[i]
		case strings.HasPrefix(arg, "--dir="):
			options.dir = strings.TrimPrefix(arg, "--dir=")
		case strings.HasPrefix(arg, "-"):
			return usageError{"unknown option " + arg}
		default:
			words = append(words, arg)
		}
	}
	if len(words) != 2 {
		return usage
	}
	options.app, options.machine = words[0], words[1]
	return appMove(options, stdin, stdout)
}

// appMoveTarget is the other machine, over SSH with this machine's key.
type appMoveTarget struct {
	machine string // as given
	dest    string // user@host
}

func newAppMoveTarget(machine string) (appMoveTarget, error) {
	user, host, ok := strings.Cut(machine, "@")
	if !ok {
		user, host = currentUserName(), machine
	}
	if !appMachineName.MatchString(host) || !regexp.MustCompile(`^[a-z_][a-z0-9_-]*$`).MatchString(user) {
		return appMoveTarget{}, fmt.Errorf("%q isn't a machine: give its name on the network, such as ws2 or ws2.corp.example", machine)
	}
	return appMoveTarget{machine: host, dest: user + "@" + host}, nil
}

func (t appMoveTarget) sshOptions() []string {
	return []string{"-i", appMoveKey(), "-o", "IdentitiesOnly=yes", "-o", "BatchMode=yes",
		"-o", "UserKnownHostsFile=" + appMoveKnownHosts(), "-o", "StrictHostKeyChecking=accept-new",
		"-o", "ConnectTimeout=20", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=4"}
}

// call runs one of hi app __receive's commands there.
var appMoveCall = func(t appMoveTarget, stdin io.Reader, stdout, stderr io.Writer, words ...string) error {
	args := append(t.sshOptions(), "--", t.dest)
	args = append(args, words...)
	command := exec.Command("ssh", args...)
	command.Stdin, command.Stdout, command.Stderr = stdin, stdout, stderr
	return command.Run()
}

// output runs a command there and returns what it printed, with its error
// line when it fails.
func (t appMoveTarget) output(stdin io.Reader, words ...string) (string, error) {
	var out, errOut strings.Builder
	err := appMoveCall(t, stdin, &out, &errOut, words...)
	if err != nil {
		text := strings.TrimSpace(errOut.String())
		if strings.Contains(text, "Permission denied") {
			return "", errAppMoveNoAccess
		}
		return out.String(), errors.New(qFirstLine(lastLines(text, 1), err.Error()))
	}
	return out.String(), nil
}

var errAppMoveNoAccess = errors.New("the machine doesn't take apps from this one yet")

// appMoveExcludes are what a move leaves out of the folder: what only
// means something on this machine while it runs. Stage's data overlay's
// work folder is the kernel's scratch, which the overlay's mount fills
// with a folder only the box's root may open: the folder goes, empty.
var appMoveExcludes = []string{"--exclude=*.sock", "--exclude=postmaster.pid", "--exclude=/" + appReceivingFile, "--exclude=/" + appMovedFile,
	"--exclude=/run/preview-work/**"}

// appMoveRsync copies from to there, exactly (--delete), leaving out
// appMoveExcludes.
var appMoveRsync = func(t appMoveTarget, from, to string, stdout io.Writer) error {
	ssh := "ssh " + strings.Join(t.sshOptions(), " ")
	// Owners and groups aren't kept: an account that isn't root can't set
	// them, and the boxes run as that account on both machines.
	args := append([]string{"-aH", "--no-owner", "--no-group", "--delete"}, appMoveExcludes...)
	args = append(args, "-e", ssh, strings.TrimSuffix(from, "/")+"/", t.dest+":"+strings.TrimSuffix(to, "/")+"/")
	var errOut strings.Builder
	command := exec.Command("rsync", args...)
	command.Stdout, command.Stderr = io.Discard, &errOut
	if err := command.Run(); err != nil {
		// 24: files vanished while they were copied, which a warm pass
		// expects of a running app.
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 24 {
			return nil
		}
		return fmt.Errorf("copying %s: %s", from, appRsyncErrors(errOut.String(), err))
	}
	return nil
}

// appRsyncErrors is what rsync said went wrong: its first few lines about
// files, not its summary or hi's own line from the other end.
func appRsyncErrors(text string, err error) string {
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "rsync:") || strings.HasPrefix(line, "rsync warning:") {
			lines = append(lines, line)
		}
	}
	if len(lines) > 3 {
		lines = append(lines[:3], fmt.Sprintf("and %d more", len(lines)-3))
	}
	if len(lines) == 0 {
		return qFirstLine(lastLines(text, 1), err.Error())
	}
	return strings.Join(lines, "; ")
}

func appMoveSize(dir string) int64 {
	var size int64
	filepath.WalkDir(dir, func(_ string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			if info, err := entry.Info(); err == nil {
				size += info.Size()
			}
		}
		return nil
	})
	return size
}

// appMoveNeedsOf is what the app needs on the other machine.
func appMoveNeedsOf(name, folder string) appMoveNeeds {
	config, _ := loadApp(name)
	secrets, _ := loadAppSecrets(name)
	needs := appMoveNeeds{App: name, Folder: folder, Size: appMoveSize(appDir(name)) + appMoveSize(appSnapshotsDir(name)), Version: version,
		MachineKey: secrets.OpenRouterAPIKey == "" && config.OpenRouterFrom == "", Domain: appHTTPSDomain(name)}
	// The broker pushes with gh to GitHub, and with glab to a GitLab.
	if host, _, ok := appGitLabAddress(config.Remote); ok {
		needs.GitLab = host
	} else {
		needs.GitHub = config.Remote != ""
	}
	if needs.Domain == "" {
		needs.Domain = appSlotDomainSetting(name)
	}
	if connection, err := loadServerConnection(); err == nil && connection != nil {
		needs.Org, needs.OrgKey = connection.URL, connection.ServerKey
	}
	needs.Shared = appSharedNamesOf(config)
	// Every app's dev box runs Claude Code, Claude members or not.
	needs.ClaudeMachine = secrets.ClaudeToken == "" && config.ClaudeFrom == ""
	for role, member := range config.Members {
		if role == "lead" {
			continue
		}
		switch member.Agent {
		case "codex":
			needs.CodexMachine = true
		}
	}
	return needs
}

// appSlotDomainSetting is the machine's domain when the app has its names
// on it (hi app domain on), else "".
func appSlotDomainSetting(name string) string {
	if production := appSlotDomain(name, appSlotProduction); production != "" {
		return strings.TrimPrefix(production, name+".")
	}
	return ""
}

func appMove(options appMoveOptions, stdin io.Reader, stdout io.Writer) error {
	name := options.app
	config, err := loadApp(name)
	if err != nil {
		return err
	}
	folder := appDir(name)
	if err := appMovedError(name, folder); err != nil {
		return err
	}
	target, err := newAppMoveTarget(options.machine)
	if err != nil {
		return err
	}
	began := time.Now()
	destFolder := folder
	if options.dir != "" {
		if destFolder, err = filepath.Abs(options.dir); err != nil {
			return err
		}
	}

	// 1. What the machine has and lacks.
	fmt.Fprintf(stdout, "Checking %s for app %s...\n", target.machine, name)
	report, needs, err := appMoveCheck(name, target, destFolder)
	if err != nil {
		return err
	}
	appMovePrintReport(report, target, needs, stdout)
	if len(report.Problems) > 0 {
		return fmt.Errorf("app %s can't move to %s until the above is done", name, target.machine)
	}
	if options.check {
		fmt.Fprintf(stdout, "App %s can move to %s: hi app move %s %s\n", name, target.machine, name, target.machine)
		return nil
	}
	if err := confirm(stdin, stdout, options.yes, fmt.Sprintf("Move app %s to %s? The lead, production, Stage, and the dev page stop for about a minute.", name, target.machine)); err != nil {
		return err
	}

	// 2. A warm copy while the app runs.
	prepared, err := target.output(nil, "prepare", name, destFolder)
	if err != nil {
		return fmt.Errorf("getting %s ready: %v", target.machine, err)
	}
	// Where the app's snapshots go there, as that machine keeps them.
	snapshotsThere := strings.TrimSpace(prepared)
	if !filepath.IsAbs(snapshotsThere) {
		return fmt.Errorf("%s didn't say where the app's snapshots go (%s)", target.machine, qFirstLine(prepared, "nothing"))
	}
	// The warm passes, while the app runs, carry no secret out of the
	// vault: a move given up after them (work that doesn't end, a copy
	// that fails, Ctrl-C) leaves none on the other machine. They go with
	// the last pass, once the app is stopped here.
	copyAll := func(last bool) error {
		if last {
			// Its secrets go as the files they were, and only for the copy.
			done, err := vaultExportApp(name)
			if err != nil {
				return fmt.Errorf("the app's settings from the server's vault: %w", err)
			}
			defer done()
			// The shared keys it uses go with it, for a machine that lacks one.
			doneShared, err := vaultExportShared(name)
			defer doneShared()
			if err != nil {
				return fmt.Errorf("the shared keys the app uses: %w", err)
			}
		}
		if err := appMoveRsync(target, folder, destFolder, stdout); err != nil {
			return err
		}
		if fileExists(appSnapshotsDir(name)) {
			return appMoveRsync(target, appSnapshotsDir(name), snapshotsThere, stdout)
		}
		return nil
	}
	fmt.Fprintf(stdout, "Copying the app's folder (%s) to %s while it runs...\n", qSize(needs.Size), target.machine)
	started := time.Now()
	if err := copyAll(false); err != nil {
		return err
	}
	if time.Since(started) > time.Minute {
		fmt.Fprintln(stdout, "Copying what changed meanwhile...")
		if err := copyAll(false); err != nil {
			return err
		}
	}

	// 3. Wait for work that shouldn't be cut off.
	if !options.now {
		if err := appMoveWaitForWork(name, stdout); err != nil {
			return err
		}
	}

	// 4. A snapshot, to go back to.
	snapshotID := ""
	if appState(name) == "up" && appResticInstalled() {
		var snapshot appSnapshot
		if asked, err := appHostCall(name, "/snapshot", appSnapshotRequest{Kind: appSnapshotManual}, &snapshot); asked && err == nil {
			snapshotID = snapshot.ID
			fmt.Fprintf(stdout, "Snapshot %s taken first.\n", snapshot.ID)
		} else if err != nil {
			fmt.Fprintf(stdout, "Warning: no snapshot before the move: %v\n", err)
		}
	}

	// 5. The stop.
	secrets, _ := loadAppSecrets(name)
	appMovePost(config, secrets, "I'm moving to another machine: production, Stage, the dev page, and I are away for about a minute.")
	peerIP, peerErr := appPeerIP(name)
	fmt.Fprintf(stdout, "Stopping app %s here...\n", name)
	stopped := time.Now()
	appStopEverywhere(name)
	appMoveStampMarks(name)
	// startedThere is set once the other machine was asked to start it:
	// from then on it may run there, whatever is heard back.
	startedThere := false
	goBack := func(cause error) error {
		var abortErr error
		for try := 0; try < 3; try++ {
			if try > 0 {
				time.Sleep(appMovePoll)
			}
			if _, abortErr = target.output(nil, "abort", name); abortErr == nil {
				break
			}
		}
		if abortErr != nil && startedThere {
			// Never on both: two copies would share one NetBird identity and
			// one Slack token, and both would write data.
			return fmt.Errorf("%v\nhi couldn't reach %s to stop app %s there (%v), so it may run there, and it is NOT started here: it must never run on both machines.\n"+
				"On %s, look: hi app status %s\n  If it is up and you want it there: run this move again from here; it finishes it.\n  To have it here: stop it there (hi app down %s), then here: hi app up %s",
				cause, target.machine, name, abortErr, target.machine, name, name, name)
		}
		fmt.Fprintf(stdout, "The move didn't work, so app %s starts here again.\n", name)
		if err := appUp(name, io.Discard); err != nil {
			return fmt.Errorf("%v; and starting it here again failed too: %v (hi app up %s)", cause, err, name)
		}
		appMovePost(config, secrets, "I'm back, on the same machine: the move didn't happen.")
		return cause
	}
	fmt.Fprintln(stdout, "Copying the last changes...")
	if err := copyAll(true); err != nil {
		return goBack(err)
	}

	// 6. Start it there.
	fmt.Fprintf(stdout, "Starting app %s on %s...\n", name, target.machine)
	startedThere = true
	if out, err := target.output(nil, "start", name); err != nil {
		return goBack(fmt.Errorf("starting it on %s: %v", target.machine, err))
	} else {
		for _, warning := range appStartWarnings(out) {
			fmt.Fprintf(stdout, "  %s: %s\n", target.machine, warning)
		}
	}
	if err := appMoveWaitUp(target, name, stdout); err != nil {
		return goBack(err)
	}
	down := time.Since(stopped).Round(time.Second)

	// 7. It runs there: here, only the folder stays, which says where it went.
	var done struct {
		Admin string `json:"admin"`
	}
	if out, err := target.output(nil, "done", name); err == nil {
		json.Unmarshal([]byte(out), &done)
	}
	os.Remove(appUnitPath(name))
	appRemoveSnapshotTimer(name)
	appSystemctl("daemon-reload")
	if _, err := vaultPurgeApp(name); err != nil {
		fmt.Fprintf(stdout, "Warning: its settings stay in this machine's vault: %v\n", err)
	}
	record := appMoved{App: name, To: target.machine, At: time.Now().UTC(), By: firstNonEmpty(os.Getenv(adminByEnv), adminActor()), Folder: folder,
		Size: needs.Size, Took: int(time.Since(began).Seconds() + 0.5), Stopped: int(down.Seconds()), Snapshot: snapshotID, Admin: done.Admin}
	if err := writeJSONFile(filepath.Join(folder, appMovedFile), record, 0o600); err != nil {
		fmt.Fprintf(stdout, "Warning: %v\n", err)
	}
	os.MkdirAll(filepath.Dir(appMovedRecordPath(name)), 0o700)
	writeJSONFile(appMovedRecordPath(name), record, 0o600)
	os.Remove(filepath.Join(appsDir(), name))
	appMovePost(config, secrets, "I'm back, on another machine. Nothing changes for you: the same links and the same channel.")
	fmt.Fprintf(stdout, "\nApp %s runs on %s now, at the same addresses. The move copied %s and took %s; the app was stopped for %s.\n",
		name, target.machine, qSize(needs.Size), time.Since(began).Round(time.Second), down)
	if done.Admin != "" {
		fmt.Fprintf(stdout, "%s's admin page: %s\n", target.machine, done.Admin)
	}
	if peerErr == nil {
		if appMoveReachable(peerIP.String()) {
			fmt.Fprintf(stdout, "Its NetBird address, %s, answers from here: its dev page is at %s.\n", peerIP, appInternalURL(name, appAddressDev))
		} else {
			fmt.Fprintf(stdout, "Warning: its NetBird address, %s, doesn't answer from here yet (NetBird's policies may keep this machine off it).\n", peerIP)
		}
	}
	fmt.Fprintf(stdout, "Its folder here, %s, stays as it was at the move, with a note of where the app went; delete it when you no longer want it.\n", folder)
	fmt.Fprintf(stdout, "Manage it on %s now (its admin page, or hi app status %s there). To bring it back: hi app move %s %s, on %s.\n", target.machine, name, name, appMoveThisMachine(), target.machine)
	return nil
}

// appMoveCheck asks the other machine what it has and lacks for the app,
// adding what this machine knows (a public address starts again there),
// and remembers the machine for the next move.
func appMoveCheck(name string, target appMoveTarget, destFolder string) (appMoveReport, appMoveNeeds, error) {
	var report appMoveReport
	key, err := appEnsureMoveKey()
	if err != nil {
		return report, appMoveNeeds{}, err
	}
	needs := appMoveNeedsOf(name, destFolder)
	data, _ := json.Marshal(needs)
	out, err := target.output(strings.NewReader(string(data)), "check")
	if errors.Is(err, errAppMoveNoAccess) {
		return report, needs, fmt.Errorf("%s doesn't take apps from this machine yet. On %s, as the account that runs hi, run:\n  hi app machines add %s %s\nor add it on %s's admin page (Machine, Other machines, Takes apps from); then move the app again", target.machine, target.machine, appMoveThisMachine(), key, target.machine)
	}
	if err != nil {
		return report, needs, fmt.Errorf("asking %s: %v", target.machine, err)
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		return report, needs, fmt.Errorf("%s answered something hi doesn't read (%s): is hi there older? hi update there", target.machine, qFirstLine(out, "nothing"))
	}
	var exposed []string
	for _, slot := range []string{appSlotProduction, appSlotPreview} {
		if state, ok := loadAppSlot(name, slot); ok && state.Expose != "" && !strings.HasPrefix(state.Expose, appInternalExpose) {
			exposed = append(exposed, map[string]string{appSlotProduction: "production", appSlotPreview: "Stage"}[slot])
		}
	}
	if len(exposed) > 0 {
		report.Warnings = append(report.Warnings, fmt.Sprintf("%s %s on a public address; it starts again from %s, and keeps its link only with a name that stays (hi app domain)", strings.Join(exposed, " and "), map[bool]string{true: "is", false: "are"}[len(exposed) == 1], target.machine))
	}
	appMoveRemember(target.machine)
	return report, needs, nil
}

// appMoveTo is a machine this one moves apps to, as move/to.json keeps it.
type appMoveTo struct {
	Name  string    `json:"name"`
	Added time.Time `json:"added"`
}

func appMoveToPath() string { return filepath.Join(appMoveDir(), "to.json") }

func loadAppMoveTo() []appMoveTo {
	var machines []appMoveTo
	readJSONFile(appMoveToPath(), &machines)
	return machines
}

func saveAppMoveTo(machines []appMoveTo) error {
	if err := os.MkdirAll(appMoveDir(), 0o700); err != nil {
		return err
	}
	return writeJSONFile(appMoveToPath(), machines, 0o600)
}

// appMoveRemember adds a machine to the ones this one moves apps to.
func appMoveRemember(machine string) {
	machines := loadAppMoveTo()
	for _, known := range machines {
		if known.Name == machine {
			return
		}
	}
	saveAppMoveTo(append(machines, appMoveTo{Name: machine, Added: time.Now().UTC()}))
}

// appMoveForget takes a machine off them.
func appMoveForget(machine string) bool {
	machines := loadAppMoveTo()
	for i, known := range machines {
		if known.Name == machine {
			saveAppMoveTo(append(machines[:i], machines[i+1:]...))
			return true
		}
	}
	return false
}

// appMoveProbe says whether a machine takes apps from this one, and the
// hi it runs; it gives up after a few seconds.
var appMoveProbe = func(machine string) (takes bool, version string, problem string) {
	target, err := newAppMoveTarget(machine)
	if err != nil {
		return false, "", err.Error()
	}
	if _, err := appEnsureMoveKey(); err != nil {
		return false, "", err.Error()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	args := append(target.sshOptions(), "-o", "ConnectTimeout=6", "--", target.dest, "version")
	var out, errOut strings.Builder
	command := exec.CommandContext(ctx, "ssh", args...)
	command.Stdout, command.Stderr = &out, &errOut
	if err := command.Run(); err != nil {
		text := strings.TrimSpace(errOut.String())
		switch {
		case strings.Contains(text, "Permission denied"):
			return false, "", "doesn't take apps from this machine yet"
		case ctx.Err() != nil || strings.Contains(text, "timed out") || strings.Contains(text, "No route") || strings.Contains(text, "Could not resolve"):
			return false, "", "doesn't answer"
		}
		return false, "", qFirstLine(lastLines(text, 1), err.Error())
	}
	return true, strings.TrimSpace(out.String()), ""
}

// appStartWarnings are the warnings hi app up printed on the other
// machine, each with the lines that go with it (a command to run), up to
// the next blank line.
func appStartWarnings(out string) []string {
	var warnings []string
	current := ""
	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "Warning"):
			if current != "" {
				warnings = append(warnings, current)
			}
			current = trimmed
		case current != "" && trimmed != "":
			current += " " + trimmed
		default:
			if current != "" {
				warnings = append(warnings, current)
			}
			current = ""
		}
	}
	if current != "" {
		warnings = append(warnings, current)
	}
	return warnings
}

func appMovePrintReport(report appMoveReport, target appMoveTarget, needs appMoveNeeds, stdout io.Writer) {
	fmt.Fprintf(stdout, "  %s runs hi %s; the folder goes to %s there.\n", target.machine, report.Version, needs.Folder)
	for _, problem := range report.Problems {
		fmt.Fprintf(stdout, "  Missing: %s\n", problem)
	}
	for _, warning := range report.Warnings {
		fmt.Fprintf(stdout, "  Note: %s\n", warning)
	}
}

// appMoveWaitForWork waits for a release, a snapshot, and running tasks to
// end, up to appRestartPatient.
func appMoveWaitForWork(name string, stdout io.Writer) error {
	pid := 0
	if out, err := appSystemctl("show", "-p", "MainPID", "--value", appUnitName(name)); err == nil {
		pid, _ = strconv.Atoi(strings.TrimSpace(out))
	}
	if pid > 0 && !appWaitIdle(name, pid, stdout) {
		return fmt.Errorf("app %s is still busy; move it when that's done, or with --now", name)
	}
	deadline := time.Now().Add(appRestartPatient)
	said := false
	for {
		var running []string
		for _, task := range loadAppTasks(name) {
			if task.Status == "running" || task.Status == "starting" {
				running = append(running, task.ID)
			}
		}
		if len(running) == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("tasks %s still run; move it when they're done, or with --now (their committed work stays on their branches)", strings.Join(running, ", "))
		}
		if !said {
			fmt.Fprintf(stdout, "Waiting for %s to finish (--now doesn't wait)...\n", strings.Join(running, ", "))
			said = true
		}
		time.Sleep(appRestartPoll)
	}
}

// appMoveWaitUp waits until the app's service, lead, and NetBird peer run
// there.
func appMoveWaitUp(target appMoveTarget, name string, stdout io.Writer) error {
	deadline := time.Now().Add(appMoveStartPatience)
	var status appReceivedStatus
	for time.Now().Before(deadline) {
		out, err := target.output(nil, "status", name)
		if err == nil && json.Unmarshal([]byte(out), &status) == nil && status.State == "up" && status.Lead && status.Peer {
			return nil
		}
		time.Sleep(appMovePoll)
	}
	return fmt.Errorf("app %s didn't come up on %s within %s (service %s, lead running %t, peer running %t)", name, target.machine, appMoveStartPatience, status.State, status.Lead, status.Peer)
}

// appMoveReachable says whether the app's dev page answers at its
// NetBird address from here within two minutes.
var appMoveReachable = func(ip string) bool {
	address := net.JoinHostPort(ip, "8888")
	for deadline := time.Now().Add(2 * time.Minute); time.Now().Before(deadline); time.Sleep(3 * time.Second) {
		if conn, err := net.DialTimeout("tcp", address, 3*time.Second); err == nil {
			conn.Close()
			return true
		}
	}
	return false
}

// appMovePost says something in the app's channel, as the app's bot.
var appMovePost = func(config appConfig, secrets appSecrets, text string) {
	if secrets.SlackBotToken == "" || config.Channel == "" {
		return
	}
	newLiveAppChannel(secrets.SlackBotToken).post(config.Channel, text)
}
