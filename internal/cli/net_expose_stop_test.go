package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// hi net expose stop --all stops what a person started, and leaves an
// app's own address running: on a machine with apps it took production
// down.
func TestNetExposeStopAllLeavesAnAppsOwn(t *testing.T) {
	requireLinux(t)
	setupAppTest(t)
	writeAppForAdmin(t, testAppConfig())
	// The app's production is exposed under a name its state keeps.
	process := exec.Command("sleep", "60")
	if err := process.Start(); err != nil {
		t.Skip("no sleep to stand in for the exposure:", err)
	}
	t.Cleanup(func() { process.Process.Kill(); process.Wait() })
	// It stands in for hi's own process, and reads as one.
	savedArguments := processArguments
	processArguments = func(int) []string { return []string{"hi", "net", "expose", "4100"} }
	t.Cleanup(func() { processArguments = savedArguments })
	os.MkdirAll(filepath.Join(appDir("payments"), "run"), 0o700)
	if err := saveAppSlot("payments", appPreview{Slot: appSlotProduction, Expose: "hi-payments-4100"}); err != nil {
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

// An exposure's record whose process number is another program's now,
// after a restart of the machine, is no exposure: hi doesn't list it,
// and hi net expose stop sends that program no signal.
func TestNetExposeRecordOfAnotherProgramsProcess(t *testing.T) {
	requireLinux(t)
	setupAppTest(t)
	process := exec.Command("sleep", "60")
	if err := process.Start(); err != nil {
		t.Skip("no sleep to stand in for the other program:", err)
	}
	t.Cleanup(func() { process.Process.Kill(); process.Wait() })
	waitForArguments(t, process.Process.Pid)
	os.MkdirAll(netExposeDir(), 0o700)
	state, _ := json.Marshal(netExposeState{Name: "hi-old-8080", URL: "https://old.corp.example", Port: 8080, PID: process.Process.Pid})
	path := filepath.Join(netExposeDir(), "hi-old-8080.json")
	writeTestFile(t, path, string(state), 0o600)
	if err := netExposeStop([]string{"hi-old-8080"}, io.Discard); err == nil {
		t.Fatal("stopped another program as an exposure")
	}
	if err := process.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatal("the other program was stopped:", err)
	}
	if fileExists(path) {
		t.Fatal("the record of an exposure that is gone stayed")
	}
	// A review's or a best-of's process number that is another program's
	// now isn't that run's process, alive as it is.
	if processIsHi(process.Process.Pid) || !processIsHi(os.Getpid()) || processIsHi(0) {
		t.Fatal("processIsHi takes another program for hi, or not itself")
	}
	if bestOfDriverAlive(bestOfRun{Loop: &bestOfLoop{PID: process.Process.Pid}}) {
		t.Fatal("a best-of whose process number is another program's reads as running")
	}
	if !processRuns(process.Process.Pid, "sleep", "60") || processRuns(process.Process.Pid, "60", "sleep") || processRuns(0) {
		t.Fatal("processRuns reads the other program's arguments wrong")
	}
}

// waitForArguments waits until the system shows a process's arguments.
// For a moment after it starts it shows none, and hi then can't tell
// whose it is: a test that asks at once reads the program as hi's.
func waitForArguments(t *testing.T, pid int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); processArguments(pid) == nil; {
		if time.Now().After(deadline) {
			t.Skip("the system doesn't show the process's arguments")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
