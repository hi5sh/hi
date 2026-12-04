package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// hi net expose stop --all stops what a person started, and leaves an
// app's own address running: on a machine with apps it took production
// down.
func TestNetExposeStopAllLeavesAnAppsOwn(t *testing.T) {
	requireLinux(t)
	setupTeamTest(t)
	writeTeamForAdmin(t, testTeamConfig())
	// The app's production is exposed under a name its state keeps.
	process := exec.Command("sleep", "60")
	if err := process.Start(); err != nil {
		t.Skip("no sleep to stand in for the exposure:", err)
	}
	t.Cleanup(func() { process.Process.Kill(); process.Wait() })
	os.MkdirAll(filepath.Join(appDir("payments"), "run"), 0o700)
	if err := saveTeamSlot("payments", appPreview{Slot: appSlotProduction, Expose: "hi-payments-4100"}); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(netExposeDir(), 0o700)
	state, _ := json.Marshal(netExposeState{Name: "hi-payments-4100", URL: "https://payments.corp.example", Port: 4100, PID: process.Process.Pid})
	writeTestFile(t, filepath.Join(netExposeDir(), "hi-payments-4100.json"), string(state), 0o600)

	var out bytes.Buffer
	if err := netExposeStop([]string{"--all"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Left running, as an app's own: hi-payments-4100 (app payments's production)") || strings.Contains(out.String(), "Stopped") {
		t.Fatal(out.String())
	}
	if err := process.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatal("the app's exposure was stopped:", err)
	}
}
