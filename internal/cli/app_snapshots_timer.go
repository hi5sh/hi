package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// The daily timer that takes an app's snapshot.

func appSnapshotUnitName(name string) string { return "hi-app-" + name + "-snapshot" }

func appSnapshotUnits(config appConfig, executable string) (service, timer string) {
	env := ""
	if dir := os.Getenv("HI_APPS_DIR"); dir != "" {
		env += "Environment=HI_APPS_DIR=" + dir + "\n"
	}
	env += "Environment=PATH=" + os.Getenv("PATH") + "\n"
	service = fmt.Sprintf(`[Unit]
Description=hi app %[1]s: the daily snapshot

[Service]
Type=oneshot
%[2]sExecStart=%[3]s app snapshot %[1]s --daily
`, config.Name, env, executable)
	timer = fmt.Sprintf(`[Unit]
Description=hi app %[1]s: a snapshot every day

[Timer]
OnCalendar=*-*-* %[2]s:00
RandomizedDelaySec=1h
Persistent=true

[Install]
WantedBy=timers.target
`, config.Name, loadServerBackups().at())
	return service, timer
}

// appInstallSnapshotTimer writes the timer and its service; the caller
// reloads systemd and enables the timer.
func appInstallSnapshotTimer(config appConfig, executable string) error {
	service, timer := appSnapshotUnits(config, executable)
	dir := filepath.Dir(appUnitPath(config.Name))
	if err := os.WriteFile(filepath.Join(dir, appSnapshotUnitName(config.Name)+".service"), []byte(service), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, appSnapshotUnitName(config.Name)+".timer"), []byte(timer), 0o644)
}

// appSnapshotTimerPath is the app's own daily timer, from before the
// server's queue.
func appSnapshotTimerPath(name string) string {
	return filepath.Join(filepath.Dir(appUnitPath(name)), appSnapshotUnitName(name)+".timer")
}

func appRemoveSnapshotTimer(name string) {
	appSystemctl("disable", "--now", appSnapshotUnitName(name)+".timer")
	dir := filepath.Dir(appUnitPath(name))
	os.Remove(filepath.Join(dir, appSnapshotUnitName(name)+".service"))
	os.Remove(filepath.Join(dir, appSnapshotUnitName(name)+".timer"))
}

// appResticInstalled says whether snapshots can be taken here.
var appResticInstalled = func() bool {
	_, err := exec.LookPath("restic")
	return err == nil
}
