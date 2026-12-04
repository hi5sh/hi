package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
)

// An app as a service: up, down, rebuild, rm, ls, status, logs.

func appUnit(config appConfig, executable string) string {
	env := ""
	if dir := os.Getenv("HI_APPS_DIR"); dir != "" {
		env += "Environment=HI_APPS_DIR=" + dir + "\n"
	}
	// The agents, git, and podman are found as in the shell that ran hi app up.
	env += "Environment=PATH=" + os.Getenv("PATH") + "\n"
	return fmt.Sprintf(`[Unit]
Description=hi app %[1]s
After=network-online.target
Wants=network-online.target

[Service]
%[2]sExecStart=%[3]s app __serve %[1]s
Restart=always
RestartSec=10
TimeoutStopSec=60
# Only hi app __serve gets the stop signal; it stops the lead itself.
KillMode=mixed

[Install]
WantedBy=default.target
`, config.Name, env, executable)
}

// appSystemctl runs systemctl --user; tests replace it.
var appSystemctl = func(args ...string) (string, error) {
	out, err := exec.Command("systemctl", append([]string{"--user"}, args...)...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func appUnitPath(name string) string {
	base, _ := xdgConfig()
	return filepath.Join(base, "systemd", "user", appUnitName(name))
}

func appUp(name string, stdout io.Writer) error {
	config, err := loadTeam(name)
	if err != nil {
		return err
	}
	if err := appNeedsServer(name); err != nil {
		return err
	}
	if err := appMovedError(name, appDir(name)); err != nil {
		return err
	}
	if err := hermesInstalled(); err != nil {
		return err
	}
	if err := appHasOpenRouterKey(name); err != nil {
		return err
	}
	if err := appMigrate(name, stdout); err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	unit := appUnitPath(name)
	if err := os.MkdirAll(filepath.Dir(unit), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(unit, []byte(appUnit(config, executable)), 0o644); err != nil {
		return err
	}
	steps := [][]string{{"daemon-reload"}, {"enable", appUnitName(name)}, {"restart", appUnitName(name)}}
	if serverBackupsQueued() {
		// The server's queue takes the daily snapshot (hi-backups.timer).
		if fileExists(appSnapshotTimerPath(name)) {
			appRemoveSnapshotTimer(name)
		}
	} else {
		if err := appInstallSnapshotTimer(config, executable); err != nil {
			return err
		}
		steps = append(steps, []string{"enable", "--now", appSnapshotUnitName(name) + ".timer"})
	}
	for _, args := range steps {
		if out, err := appSystemctl(args...); err != nil {
			return fmt.Errorf("systemctl --user %s: %s", strings.Join(args, " "), qFirstLine(out, err.Error()))
		}
	}
	fmt.Fprintf(stdout, "App %s is starting. It answers in its Slack channel in a minute or so.\n", name)
	if secrets, err := loadTeamSecrets(name); err == nil && !appUsesServerSlack(config) {
		if missing := appMissingScopes(secrets.SlackBotToken); len(missing) > 0 {
			fmt.Fprintf(stdout, "\nWarning: %s. The bot token stays the same.\n\n", appScopesAdvice(missing))
		}
	}
	if appHeartbeatURL(config) == "" {
		fmt.Fprintf(stdout, "\nWarning: the app sends no heartbeat, so nobody would hear that it stopped: hi app heartbeat %s <url>.\n", name)
	}
	if warning := boxRootGroupsWarning(); warning != "" {
		fmt.Fprintf(stdout, "\nWarning: %s\n", warning)
	}
	if !appResticInstalled() {
		fmt.Fprintf(stdout, "\nWarning: restic isn't installed, so the app can't take its daily snapshots. hi install restic adds it.\n\n")
	}
	fmt.Fprintf(stdout, "  hi app status %s   whether it is up\n  hi app logs %s     the lead's log\n", name, name)
	if !appLingers() {
		fmt.Fprintf(stdout, "\nIt stops when you log out, and doesn't start at boot, until you run:\n  sudo loginctl enable-linger %s\n", currentUserName())
	}
	return nil
}

// appLingers reports whether this user's services run without a login.
var appLingers = func() bool {
	out, err := exec.Command("loginctl", "show-user", currentUserName(), "--property=Linger", "--value").Output()
	return err == nil && strings.TrimSpace(string(out)) == "yes"
}

// appAdopt registers the team in a folder under its name: a team that
// was moved, or copied from another machine.
func appAdopt(folder string, stdout io.Writer) (string, error) {
	dir, err := filepath.Abs(folder)
	if err != nil {
		return "", err
	}
	migrateAppConfig(dir)
	data, err := os.ReadFile(filepath.Join(dir, appConfigFile))
	if err != nil {
		return "", fmt.Errorf("%s isn't an app's folder: %w", dir, err)
	}
	var config appConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return "", fmt.Errorf("app.json: %w", err)
	}
	if !appNamePattern.MatchString(config.Name) {
		return "", fmt.Errorf("app.json has no valid name: %q", config.Name)
	}
	if err := appMovedError(config.Name, dir); err != nil {
		return "", err
	}
	if current := appDir(config.Name); current != dir && fileExists(filepath.Join(current, appConfigFile)) {
		return "", fmt.Errorf("another app named %s is in %s", config.Name, current)
	}
	if err := appRegister(config.Name, dir); err != nil {
		return "", err
	}
	fmt.Fprintf(stdout, "App %s is in %s.\n", config.Name, dir)
	if vaultRemovedApp(config.Name) {
		if err := vaultReviveApp(config.Name); err != nil {
			return "", fmt.Errorf("its settings kept in the server's vault: %w", err)
		}
		fmt.Fprintln(stdout, "Its settings, kept in the server's vault since it was removed, are back.")
	}
	return config.Name, nil
}

func appDown(name string, stdout io.Writer) error {
	if _, err := loadTeam(name); err != nil {
		return err
	}
	if appLegacy(name) {
		appStopLegacy(name)
	}
	if out, err := appSystemctl("disable", "--now", appUnitName(name)); err != nil && fileExists(appUnitPath(name)) {
		return fmt.Errorf("systemctl --user disable --now %s: %s", appUnitName(name), qFirstLine(out, err.Error()))
	}
	appSystemctl("disable", "--now", appSnapshotUnitName(name)+".timer")
	// The dev box keeps running when the service restarts, not when the
	// team stops.
	appStopDevBox(name)
	// The org server stops watching for its heartbeat until hi app up.
	(&appBroker{team: name}).sendHeartbeat("down")
	if config, err := loadTeam(name); err == nil {
		appHeartbeatDown(config, stdout)
	}
	fmt.Fprintf(stdout, "App %s is stopped. Its folder stays; hi app up %s starts it again.\n", name, name)
	return nil
}

// appRebuild builds hi's base image again, with Ubuntu's current
// packages, and restarts the team on it: the lead now, the preview and
// production within minutes, on the same addresses (keepLinks). The dev
// box keeps the owners' agents running until hi app dev restart. The
// image is the machine's, so it names the other teams still on the old
// one.
func appRebuild(name string, stdout, stderr io.Writer) error {
	if _, err := loadTeam(name); err != nil {
		return err
	}
	if err := appRebuildImage(stdout, stderr); err != nil {
		return err
	}
	if err := appUp(name, stdout); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "\nIts preview and production move to the new image in a few minutes, on the same addresses. The dev box moves when it restarts: hi app dev %s restart (agents working there stop; herdr brings their conversations back).\n", name)
	var others []string
	for _, other := range adminAppNames() {
		if other != name && appState(other) == "up" {
			others = append(others, other)
		}
	}
	if len(others) > 0 {
		fmt.Fprintf(stdout, "The image is this machine's, so %s move to it too, by themselves in a few minutes; their dev boxes move when they restart.\n", strings.Join(others, ", "))
	}
	return nil
}

// appRebuildImage builds hi's base image again; tests replace it.
var appRebuildImage = func(stdout, stderr io.Writer) error {
	engine, _, err := detectBoxEngine()
	if err != nil {
		return err
	}
	_, err = engine.rebuildBaseImage(stdout, stderr)
	return err
}

// appStopDevBox stops a team's dev box; tests replace it.
var appStopDevBox = func(name string) {
	if engine, _, err := detectBoxEngine(); err == nil {
		stopTeamDev(engine, name)
		stopTeamPeers(engine, name)
	}
}

// appRemoveContainers removes a team's containers and its members'
// boxes; tests replace it.
var appRemoveContainers = func(name string, boxes []string) {
	engine, _, err := detectBoxEngine()
	if err != nil {
		return
	}
	for _, slot := range []string{appSlotPreview, appSlotProduction} {
		if state, ok := loadTeamSlot(name, slot); ok && state.Expose != "" {
			netExposeStop([]string{state.Expose}, io.Discard)
		}
	}
	if out, err := engine.output("ps", "-a", "--format", "{{.Names}}"); err == nil {
		for _, container := range strings.Fields(out) {
			// An older hi's one app box was hi-box-app-<name>-app, which is
			// also the lead of an app called <name>-app.
			legacy := container == appPreviewContainer(name) && !fileExists(filepath.Join(appsDir(), name+"-app"))
			if appSlotContainer(name, container) || legacy {
				engine.output("rm", "-f", container)
			}
		}
	}
	engine.output("rm", "-f", appMemoryContainer(name))
	stopTeamResolver(name)
	teardownBox(engine, boxMeta{Name: "app-" + name})
	stopTeamDev(engine, name)
	stopTeamPeers(engine, name)
	for _, box := range boxes {
		if meta, err := loadBoxMeta(box); err == nil {
			removeBox(engine, meta, true, io.Discard)
		}
	}
}

// appRemove takes a team off this machine: what hi made for it outside
// its folder (the service, the link by name, the boxes) and, unless
// --keep-folder, the folder. The Slack app, the channel, and a GitHub
// repository are not hi's to remove.
func appRemove(args []string, stdin io.Reader, stdout io.Writer) error {
	var name string
	var keep, yes, purge bool
	for _, arg := range args {
		switch {
		case arg == "--keep-folder":
			keep = true
		case arg == "--purge":
			purge = true
		case arg == "--yes" || arg == "-y":
			yes = true
		case strings.HasPrefix(arg, "-"):
			return usageError{"unknown option " + arg}
		case name == "":
			name = arg
		default:
			return usageError{"usage: hi app rm [<name>] [--keep-folder] [--purge] [--yes]"}
		}
	}
	if strings.Contains(name, string(os.PathSeparator)) {
		// The folder of an app that's no longer one here.
		return appRemoveLeftFolder(name, purge, yes, stdin, stdout)
	}
	if name == "" {
		if !interactive(stdin, stdout) {
			return usageError{"usage: hi app rm <name> [--keep-folder] [--purge] [--yes]"}
		}
		picked, err := appPick(stdin, stdout, "Remove an app")
		if errors.Is(err, errMenuBack) {
			return nil
		}
		if err != nil {
			return err
		}
		name = picked
	}
	if !appNamePattern.MatchString(name) {
		return fmt.Errorf("no app named %q", name)
	}
	link := filepath.Join(appsDir(), name)
	_, linkErr := os.Lstat(link)
	folder := ""
	if config, err := loadTeam(name); err == nil {
		folder = appDir(config.Name)
	} else if linkErr != nil && !fileExists(appUnitPath(name)) {
		return err
	}
	var boxes []string
	for _, task := range loadTeamTasks(name) {
		if task.Box != "" && fileExists(boxStateFile(task.Box)) {
			boxes = append(boxes, task.Box)
		}
	}

	fmt.Fprintf(stdout, "Removing app %s stops it and deletes:\n", name)
	fmt.Fprintf(stdout, "  its service       %s\n", appUnitPath(name))
	fmt.Fprintf(stdout, "  its name          %s\n", link)
	if len(boxes) > 0 {
		fmt.Fprintf(stdout, "  its members' boxes  %s\n", strings.Join(boxes, ", "))
	}
	if folder != "" && !keep {
		fmt.Fprintf(stdout, "  its folder        %s  (the project, its tasks, the channel's log, the lead's memory)\n", folder)
	}
	snapshots := appSnapshotsDir(name)
	if purge {
		listed, _ := appListSnapshots(name)
		count := len(listed)
		fmt.Fprintf(stdout, "  its settings      in the server's vault, with their history's values\n")
		fmt.Fprintf(stdout, "  its snapshot key, and %d snapshots  %s\n", count, snapshots)
		if config, err := loadTeam(name); err == nil && config.backups().Offsite != "" {
			fmt.Fprintf(stdout, "  (its offsite copy in %s stays)\n", config.backups().Offsite)
		}
	}
	question := "Remove app " + name + "?"
	if purge {
		question = "Remove app " + name + " and delete its settings, snapshot key, and snapshots? They can't be brought back."
	}
	if err := confirm(stdin, stdout, yes, question); err != nil {
		return err
	}
	if appLegacy(name) {
		appStopLegacy(name)
	}

	if out, err := appSystemctl("disable", "--now", appUnitName(name)); err != nil && fileExists(appUnitPath(name)) {
		return fmt.Errorf("systemctl --user disable --now %s: %s", appUnitName(name), qFirstLine(out, err.Error()))
	}
	if err := os.Remove(appUnitPath(name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	appRemoveSnapshotTimer(name)
	appSystemctl("daemon-reload")
	appRemoveContainers(name, boxes)
	if err := os.Remove(link); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if folder != "" && !keep {
		if err := appRemoveAll(folder); err != nil {
			return fmt.Errorf("the app is off this machine, but not all of its folder is deleted: %w", err)
		}
	}
	removeAppSettings(name)
	kept := false
	if purge {
		if _, err := vaultPurgeApp(name); err != nil {
			return fmt.Errorf("the app is off this machine, but its settings stay in the server's vault: %w", err)
		}
		if err := os.RemoveAll(snapshots); err != nil {
			return fmt.Errorf("the app is off this machine, but its snapshots stay: %w", err)
		}
	} else {
		var err error
		if kept, err = vaultRemoveApp(name); err != nil {
			fmt.Fprintf(stdout, "Warning: its settings in the server's vault: %v\n", err)
		}
	}
	fmt.Fprintf(stdout, "App %s is removed.", name)
	if folder != "" && keep {
		fmt.Fprintf(stdout, " Its folder stays in %s; hi app up %s brings the app back.", folder, folder)
	}
	if kept {
		fmt.Fprintf(stdout, "\nIts settings stay in the server's vault; hi app rm --purge %s deletes them.", name)
	}
	if fileExists(snapshots) {
		fmt.Fprintf(stdout, "\nIts snapshots stay in %s, with the key to them; hi app rm --purge %s deletes them.", snapshots, name)
	}
	fmt.Fprintln(stdout, "\nIts Slack app and channel, and a GitHub repository if it had one, are still there; remove them in Slack and GitHub if you no longer want them.")
	return nil
}

// appRemoveLeftFolder deletes the folder of an app that is no longer one
// on this machine: removed with its folder kept, moved to another
// machine, or copied here. With purge, its settings in the vault and its
// snapshots go too, as for hi app rm --purge. Only such a folder: one
// with an app's app.json, whose name no app here has.
func appRemoveLeftFolder(path string, purge, yes bool, stdin io.Reader, stdout io.Writer) error {
	folder, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	back, ok := adminBackFolder(filepath.Clean(folder))
	if !ok {
		return fmt.Errorf("%s isn't the folder of an app that's no longer on this machine; an app here goes with hi app rm <name>", folder)
	}
	snapshots := appSnapshotsDir(back.Name)
	fmt.Fprintf(stdout, "Deleting the folder of app %s, which isn't an app here now, deletes:\n", back.Name)
	fmt.Fprintf(stdout, "  its folder        %s  (the project, its tasks, the channel's log, the lead's memory)\n", back.Folder)
	if purge {
		fmt.Fprintf(stdout, "  its settings      in the server's vault, with their history's values\n")
		if fileExists(snapshots) {
			fmt.Fprintf(stdout, "  its snapshot key, and its snapshots  %s  (an offsite copy stays)\n", snapshots)
		}
	}
	if err := confirm(stdin, stdout, yes, "Delete it for good? It can't be brought back."); err != nil {
		return err
	}
	if err := appRemoveAll(back.Folder); err != nil {
		return fmt.Errorf("not all of %s is deleted: %w", back.Folder, err)
	}
	if purge {
		if _, err := vaultPurgeApp(back.Name); err != nil {
			return fmt.Errorf("the folder is deleted, but its settings stay in the server's vault: %w", err)
		}
		if err := os.RemoveAll(snapshots); err != nil {
			return fmt.Errorf("the folder is deleted, but its snapshots stay: %w", err)
		}
	}
	fmt.Fprintf(stdout, "The folder of app %s is deleted.", back.Name)
	if !purge && fileExists(snapshots) {
		fmt.Fprintf(stdout, " Its snapshots stay in %s; hi app rm --purge %s deletes them, and its settings in the vault.", snapshots, back.Folder)
	}
	fmt.Fprintln(stdout)
	return nil
}

func appState(name string) string {
	unit := appUnitName(name)
	if appLegacy(name) && !fileExists(appUnitPath(name)) {
		unit = legacyAppUnit(name) // until hi app up moves it to the new names
	}
	out, _ := appSystemctl("is-active", unit)
	if out == "" {
		return "down"
	}
	if out == "active" {
		return "up"
	}
	if out == "inactive" {
		return "down"
	}
	return out
}

// appLeadBoxes describes the leads' boxes that are running, for hi box
// ls: hi app starts them, not hi box.
func appLeadBoxes() []string {
	entries, err := os.ReadDir(appsDir())
	if err != nil || len(entries) == 0 {
		return nil
	}
	engine, _, err := detectBoxEngine()
	if err != nil {
		return nil
	}
	var lines []string
	for _, entry := range entries {
		config, err := loadTeam(entry.Name())
		if err != nil {
			continue
		}
		container := "hi-box-app-" + config.Name
		if engine.state(container) != "running" {
			continue
		}
		lines = append(lines, fmt.Sprintf("%-22s app %s's lead (Hermes), channel %s, folder %s", container, config.Name, config.Channel, appDir(config.Name)))
	}
	return lines
}

// appPick lets you choose one of the teams on this machine from a list
// that shows whether each is up.
func appPick(stdin io.Reader, stdout io.Writer, title string) (string, error) {
	entries, err := os.ReadDir(appsDir())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	var names, options []string
	for _, entry := range entries {
		config, err := loadTeam(entry.Name())
		if err != nil {
			continue
		}
		names = append(names, config.Name)
		options = append(options, fmt.Sprintf("%-20s %-6s %s", config.Name, appState(config.Name), config.Channel))
	}
	if len(names) == 0 {
		return "", errors.New("no apps yet. hi app new <name> sets one up")
	}
	choice, err := runListSelect(stdin, stdout, title, "", options, false)
	if err != nil {
		return "", err
	}
	return names[choice], nil
}

func appList(stdout io.Writer) error {
	entries, err := os.ReadDir(appsDir())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	table := tabwriter.NewWriter(stdout, 0, 0, 3, ' ', 0)
	count := 0
	for _, entry := range entries {
		if !appNamePattern.MatchString(entry.Name()) || slices.Contains(appReservedNames, entry.Name()) {
			continue // settings.json, or hi's own folder (web): not an app
		}
		config, err := loadTeam(entry.Name())
		if err != nil {
			fmt.Fprintf(table, "%s\t%s\n", entry.Name(), err)
			continue
		}
		if count == 0 {
			fmt.Fprintln(table, "APP\tSTATE\tCHANNEL\tMEMBERS\tFOLDER")
		}
		count++
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", config.Name, appState(config.Name), config.Channel, strings.Join(appRoles(config), ", "), appDir(config.Name))
	}
	table.Flush()
	if count == 0 {
		fmt.Fprintln(stdout, "No apps yet. hi app new <name> sets one up.")
	}
	return nil
}

func appStatus(name string, stdout io.Writer) error {
	config, err := loadTeam(name)
	if err != nil {
		return err
	}
	channels := "Channel " + config.Channel
	if config.OpsChannel != "" {
		channels += ", ops " + config.OpsChannel
	}
	fmt.Fprintf(stdout, "App %s: %s. %s. %s\n%s\n\n", name, appState(name), channels, config.Purpose, appHeartbeatLine(config))
	for _, role := range appRoles(config) {
		fmt.Fprintf(stdout, "  %-10s %s\n", role, appMemberLabel(config.Members[role]))
	}
	if view, err := appVersionsReport(name); err == nil {
		fmt.Fprintln(stdout)
		printTeamVersions(view, stdout)
	}
	if line := appSnapshotLine(name); line != "" {
		fmt.Fprintln(stdout, "\n"+line)
	}
	fmt.Fprintln(stdout, appWatchLine(name))
	if line := appFallbackLine(name); line != "" {
		fmt.Fprintln(stdout, line)
	}
	fmt.Fprintln(stdout, "\n"+appHelperLine(config))
	return nil
}

func appLogs(args []string, stdout, stderr io.Writer) error {
	follow := false
	var words []string
	for _, arg := range args {
		if arg == "-f" || arg == "--follow" {
			follow = true
		} else {
			words = append(words, arg)
		}
	}
	if len(words) != 1 {
		return usageError{"usage: hi app logs <name> [-f]"}
	}
	if _, err := loadTeam(words[0]); err != nil {
		return err
	}
	// Only what hi app __serve and the lead print: not Podman's events, nor
	// the copy Podman's log driver keeps.
	journal := []string{"--user", "-u", appUnitName(words[0]), "-t", "hi", "-n", "200", "--no-pager", "-o", "cat"}
	if follow {
		journal = append(journal, "-f")
	}
	command := exec.Command("journalctl", journal...)
	command.Stdout, command.Stderr = stdout, stderr
	return command.Run()
}
