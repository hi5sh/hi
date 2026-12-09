package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAppMachinesAddAndRemove(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	var out bytes.Buffer
	if err := appMachinesCommand([]string{"add", "ws1", "ssh-rsa", "AAAA"}, &out); err == nil {
		t.Fatal("took a key that isn't ed25519")
	}
	if err := appMachinesCommand([]string{"add", "ws1;rm", "ssh-ed25519", "AAAAC3NzaC1lZDI1NTE5AAAAIGk="}, &out); err == nil {
		t.Fatal("took a machine name that isn't one")
	}
	os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)
	os.WriteFile(filepath.Join(home, ".ssh", "authorized_keys"), []byte("ssh-ed25519 AAAAothers someone@laptop\n"), 0o600)
	if err := appMachinesCommand([]string{"add", "ws1", "ssh-ed25519", "AAAAC3NzaC1lZDI1NTE5AAAAIGk=", "hi-move@ws1"}, &out); err != nil {
		t.Fatal(err)
	}
	// Adding it again replaces the line.
	if err := appMachinesCommand([]string{"add", "ws1", "ssh-ed25519", "AAAAC3NzaC1lZDI1NTE5AAAAIGk="}, &out); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(home, ".ssh", "authorized_keys"))
	text := string(data)
	if strings.Count(text, appMoveKeyMarker+"ws1") != 1 || !strings.Contains(text, `restrict,command="`) || !strings.Contains(text, ` app __receive ws1" ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGk= hi-move-from:ws1`) ||
		!strings.Contains(text, "someone@laptop") {
		t.Fatalf("authorized_keys:\n%s", text)
	}
	if from := appMachinesFrom(); len(from) != 1 || from[0] != "ws1" {
		t.Fatal(from)
	}
	if err := appMachinesCommand([]string{"rm", "ws1"}, &out); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(filepath.Join(home, ".ssh", "authorized_keys"))
	if strings.Contains(string(data), "ws1") || !strings.Contains(string(data), "someone@laptop") {
		t.Fatalf("after rm:\n%s", data)
	}
	if err := appMachinesCommand([]string{"rm", "ws1"}, &out); err == nil {
		t.Fatal("removed a machine that wasn't there")
	}
}

func TestAppReceiveTakesOnlyWhatAMoveSends(t *testing.T) {
	dir := setupAppTest(t)
	folder := filepath.Join(dir, "incoming", "app-payments")
	var out bytes.Buffer
	if err := appReceive("ws1", []string{"prepare", "payments", folder}, nil, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != appSnapshotsDir("payments") || !fileExists(filepath.Join(folder, appReceivingFile)) {
		t.Fatalf("prepare said %q", out.String())
	}
	for _, words := range [][]string{
		{"rsync", "--server", "-logDtpre.iLsfxCIvu", "--delete", ".", filepath.Join(dir, "elsewhere")},
		{"rsync", "--server", "--sender", "-logDtpre.iLsfxCIvu", ".", folder},
		{"rsync", "--server", "--log-file=/tmp/x", ".", folder},
		{"rsync", "--server", "-logDtpre.iLsfxCIvu", ".", "relative/path"},
		{"rsync", "--daemon", ".", folder},
		{"sh", "-c", "id"},
	} {
		if err := appReceive("ws1", words, nil, io.Discard, io.Discard); err == nil {
			t.Errorf("ran %v", words)
		}
	}
	// A folder that is someone else's isn't received into.
	other := filepath.Join(dir, "other")
	os.MkdirAll(other, 0o700)
	os.WriteFile(filepath.Join(other, "notes.txt"), []byte("mine"), 0o600)
	if err := appReceive("ws1", []string{"prepare", "billing", other}, nil, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "in the way") {
		t.Fatal(err)
	}
}

// moveTestMachines sets up two machines in one process: ws1, this one, and
// ws2, whose apps, units, and snapshots are elsewhere. The SSH connection
// runs hi app __receive with ws2's settings, and rsync copies locally.
type moveTestMachines struct {
	ws1Apps, ws1Config, ws2Apps, ws2Config string
	posts                                  []string
	running                                bool
}

func (m *moveTestMachines) on(apps, config string, action func()) {
	savedApps, savedConfig := os.Getenv("HI_APPS_DIR"), os.Getenv("XDG_CONFIG_HOME")
	os.Setenv("HI_APPS_DIR", apps)
	os.Setenv("XDG_CONFIG_HOME", config)
	defer func() {
		os.Setenv("HI_APPS_DIR", savedApps)
		os.Setenv("XDG_CONFIG_HOME", savedConfig)
	}()
	action()
}

func setupMoveTest(t *testing.T) (*moveTestMachines, string) {
	dir := setupAppTest(t)
	if _, err := exec.LookPath("rsync"); err != nil {
		t.Skip("rsync isn't installed")
	}
	t.Setenv("HOME", filepath.Join(dir, "home"))
	t.Setenv("HI_ADMIN_DIR", filepath.Join(dir, "admin"))
	name := appMoveThisMachine
	appMoveThisMachine = func() string { return "ws1.corp.example" }
	t.Cleanup(func() { appMoveThisMachine = name })
	m := &moveTestMachines{ws1Apps: os.Getenv("HI_APPS_DIR"), ws1Config: os.Getenv("XDG_CONFIG_HOME"),
		ws2Apps: filepath.Join(dir, "ws2", "apps"), ws2Config: filepath.Join(dir, "ws2", "config"), running: true}
	saved := []any{appSystemctl, appRemoveContainers, appLingers, appMoveCall, appMoveRsync, appMovePost, appMoveReachable, appPeerIP, appMoveContainerRunning, appMoveStartPatience, appMovePoll}
	t.Cleanup(func() {
		appSystemctl = saved[0].(func(...string) (string, error))
		appRemoveContainers = saved[1].(func(string, []string))
		appLingers = saved[2].(func() bool)
		appMoveCall = saved[3].(func(appMoveTarget, io.Reader, io.Writer, io.Writer, ...string) error)
		appMoveRsync = saved[4].(func(appMoveTarget, string, string, io.Writer) error)
		appMovePost = saved[5].(func(appConfig, appSecrets, string))
		appMoveReachable = saved[6].(func(string) bool)
		appPeerIP = saved[7].(func(string) (netip.Addr, error))
		appMoveContainerRunning = saved[8].(func(string) bool)
		appMoveStartPatience, appMovePoll = saved[9].(time.Duration), saved[10].(time.Duration)
	})
	appSystemctl = func(args ...string) (string, error) {
		if args[0] == "is-active" {
			return "active", nil
		}
		return "", nil
	}
	appRemoveContainers = func(string, []string) {}
	appLingers = func() bool { return true }
	appMoveCall = func(target appMoveTarget, stdin io.Reader, stdout, stderr io.Writer, words ...string) error {
		var err error
		m.on(m.ws2Apps, m.ws2Config, func() { err = appReceive("ws1", words, stdin, stdout, stderr) })
		return err
	}
	appMoveRsync = func(target appMoveTarget, from, to string, stdout io.Writer) error {
		out, err := exec.Command("rsync", append(append([]string{"-aH", "--delete"}, appMoveExcludes...), from+"/", to+"/")...).CombinedOutput()
		if err != nil {
			t.Fatalf("rsync: %s", out)
		}
		return nil
	}
	appMovePost = func(config appConfig, secrets appSecrets, text string) { m.posts = append(m.posts, text) }
	appMoveReachable = func(string) bool { return true }
	appPeerIP = func(string) (netip.Addr, error) { return netip.MustParseAddr("100.64.0.9"), nil }
	appMoveContainerRunning = func(string) bool { return m.running }
	appMoveStartPatience, appMovePoll = 50*time.Millisecond, 10*time.Millisecond

	folder := filepath.Join(dir, "app-payments")
	os.MkdirAll(filepath.Join(folder, "dev", "netbird"), 0o700)
	if err := appRegister("payments", folder); err != nil {
		t.Fatal(err)
	}
	saveApp(testAppConfig())
	saveAppSecrets("payments", appSecrets{SlackBotToken: "xoxb-1", SlackAppToken: "xapp-1", OpenRouterAPIKey: "sk-or-app"})
	os.WriteFile(filepath.Join(folder, "dev", "netbird", "default.json"), []byte(`{"PrivateKey":"peer"}`), 0o600)
	os.MkdirAll(filepath.Join(folder, "app"), 0o700)
	os.WriteFile(filepath.Join(folder, "app", "data.db"), []byte("the people's work"), 0o600)
	os.MkdirAll(filepath.Dir(appUnitPath("payments")), 0o755)
	os.WriteFile(appUnitPath("payments"), []byte("[Unit]\n"), 0o644)
	os.MkdirAll(appSnapshotsDir("payments"), 0o700)
	os.WriteFile(appSnapshotKey("payments"), []byte("key\n"), 0o600)
	return m, folder
}

func TestAppMove(t *testing.T) {
	m, folder := setupMoveTest(t)
	there := filepath.Join(filepath.Dir(folder), "ws2-home", "app-payments")
	var out bytes.Buffer
	if err := appMoveCommand([]string{"payments", "ws2", "--dir", there, "--check"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err, out.String())
	}
	if !strings.Contains(out.String(), "can move to ws2") || fileExists(there) {
		t.Fatalf("--check moved something:\n%s", out.String())
	}
	out.Reset()
	if err := appMoveCommand([]string{"payments", "ws2", "--dir", there, "--yes"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err, out.String())
	}
	if !strings.Contains(out.String(), "runs on ws2 now, at the same addresses") {
		t.Fatal(out.String())
	}
	// ws2 has the folder, its secrets and the peer's identity, its
	// snapshots and their key, its link, and its service.
	for _, path := range []string{"dev/netbird/default.json", "app/data.db"} {
		if !fileExists(filepath.Join(there, path)) {
			t.Errorf("%s didn't move", path)
		}
	}
	if fileExists(filepath.Join(there, appReceivingFile)) {
		t.Error("the folder there still says it is being received")
	}
	m.on(m.ws2Apps, m.ws2Config, func() {
		if secrets, _ := loadAppSecrets("payments"); secrets.SlackBotToken != "xoxb-server" {
			t.Error("its secrets didn't move")
		}
		if appDir("payments") != there || !fileExists(appUnitPath("payments")) || !secretFileExists(appSnapshotKeySecret("payments")) {
			t.Errorf("ws2: folder %s, unit %t, snapshot key %t", appDir("payments"), fileExists(appUnitPath("payments")), secretFileExists(appSnapshotKeySecret("payments")))
		}
		if _, ok := loadAppIncoming("payments"); ok {
			t.Error("ws2 still receives the app")
		}
	})
	// ws1 keeps the folder, which says where the app went, and nothing else.
	if fileExists(filepath.Join(m.ws1Apps, "payments")) || fileExists(appUnitPath("payments")) {
		t.Error("ws1 still has the app's link or service")
	}
	moved, ok := appMovedAway(folder)
	if !ok || moved.To != "ws2" {
		t.Fatal("no moved.json", moved)
	}
	if _, err := appAdopt(folder, io.Discard); err == nil || !strings.Contains(err.Error(), "moved to ws2") {
		t.Fatal("ws1 would start the app again:", err)
	}
	if len(m.posts) != 2 || !strings.Contains(m.posts[1], "another machine") {
		t.Fatal(m.posts)
	}
	// ws1 keeps a record of how it went, for its admin page.
	record, ok := loadAppMovedRecord("payments")
	if !ok || record.To != "ws2" || record.Folder != folder || record.Size == 0 || record.By == "" {
		t.Fatalf("%+v", record)
	}
	if list := appsMovedAway(); len(list) != 1 || list[0].App != "payments" {
		t.Fatalf("%+v", list)
	}
	if !strings.Contains(out.String(), "The move copied") {
		t.Fatal(out.String())
	}
	// ws2's Activity says the app came, from where.
	m.on(m.ws2Apps, m.ws2Config, func() {
		if list := adminActivities(5); len(list) == 0 || !strings.Contains(list[0].What, "moved the app here from ws1") || list[0].App != "payments" {
			t.Errorf("%+v", list)
		}
	})
}

func TestAppStartWarningsKeepTheirCommands(t *testing.T) {
	out := "App demo is starting.\n\nWarning: the app sends no heartbeat: hi app heartbeat demo <url>.\n\nWarning: hi is in the docker group. An admin runs:\n  sudo gpasswd -d hi docker\n\n  hi app status demo\n"
	got := appStartWarnings(out)
	if len(got) != 2 || !strings.HasSuffix(got[1], "An admin runs: sudo gpasswd -d hi docker") {
		t.Fatalf("%q", got)
	}
}

func TestAppMoveGoesBackWhenItDoesntStartThere(t *testing.T) {
	m, folder := setupMoveTest(t)
	m.running = false // the lead never runs on ws2
	there := filepath.Join(filepath.Dir(folder), "ws2-home", "app-payments")
	var out bytes.Buffer
	err := appMoveCommand([]string{"payments", "ws2", "--dir", there, "--yes"}, strings.NewReader(""), &out)
	if err == nil || !strings.Contains(err.Error(), "didn't come up on ws2") {
		t.Fatal(err, out.String())
	}
	// ws1 runs it again; ws2 keeps a copy for the next try, and no app.
	if appDir("payments") != folder || !fileExists(appUnitPath("payments")) {
		t.Error("the app isn't back on ws1")
	}
	if _, moved := appMovedAway(folder); moved {
		t.Error("ws1's folder says the app moved")
	}
	m.on(m.ws2Apps, m.ws2Config, func() {
		if fileExists(filepath.Join(appsDir(), "payments")) || fileExists(appUnitPath("payments")) {
			t.Error("ws2 still has the app")
		}
		if !fileExists(filepath.Join(there, appReceivingFile)) {
			t.Error("ws2's copy doesn't say it's a copy being received")
		}
		// The copy stays for the next try; its secrets don't.
		if fileExists(filepath.Join(there, "secrets.json")) || fileExists(appSnapshotKey("payments")) {
			t.Error("ws2 keeps the app's secrets after a move that didn't happen")
		}
		if !fileExists(filepath.Join(there, "app", "data.db")) {
			t.Error("ws2's copy is gone")
		}
	})
	if last := m.posts[len(m.posts)-1]; !strings.Contains(last, "same machine") {
		t.Fatal(m.posts)
	}
}

// The network drops after ws2 was asked to start the app: ws1 can't know
// whether it runs there, so it doesn't start it here.
func TestAppMoveNeverRunsOnBoth(t *testing.T) {
	m, folder := setupMoveTest(t)
	there := filepath.Join(filepath.Dir(folder), "ws2-home", "app-payments")
	call, started := appMoveCall, false
	appMoveCall = func(target appMoveTarget, stdin io.Reader, stdout, stderr io.Writer, words ...string) error {
		if started {
			fmt.Fprintln(stderr, "ssh: connect to host ws2 port 22: Connection timed out")
			return errors.New("exit status 255")
		}
		started = len(words) > 0 && words[0] == "start"
		return call(target, stdin, stdout, stderr, words...)
	}
	var out bytes.Buffer
	err := appMoveCommand([]string{"payments", "ws2", "--dir", there, "--yes"}, strings.NewReader(""), &out)
	if err == nil || !strings.Contains(err.Error(), "NOT started here") || !strings.Contains(err.Error(), "hi app status payments") ||
		!strings.Contains(err.Error(), "Connection timed out") {
		t.Fatal(err, out.String())
	}
	if strings.Contains(out.String(), "starts here again") {
		t.Fatalf("it started on ws1 while it may run on ws2:\n%s", out.String())
	}
	for _, post := range m.posts {
		if strings.Contains(post, "same machine") {
			t.Fatal("the channel heard it is back here:", m.posts)
		}
	}
	// ws1 still has all of it, for either way out.
	if appDir("payments") != folder || !fileExists(appUnitPath("payments")) {
		t.Error("ws1 lost the app")
	}
}

func TestAppMoveCheckSaysWhatsMissing(t *testing.T) {
	m, _ := setupMoveTest(t)
	needs := appMoveNeedsOf("payments", "/srv/apps/app-payments")
	needs.Size = 1 << 62 // more than any disk
	needs.GitHub = false
	data, _ := json.Marshal(needs)
	var report appMoveReport
	var out bytes.Buffer
	var err error
	m.on(m.ws2Apps, m.ws2Config, func() { err = appReceive("ws1", []string{"check"}, bytes.NewReader(data), &out, io.Discard) })
	if err != nil {
		t.Fatal(err)
	}
	json.Unmarshal(out.Bytes(), &report)
	if !strings.Contains(strings.Join(report.Problems, "\n"), "free for the app's folder") {
		t.Fatal(report)
	}
	needs.Size, needs.Domain = 1, "hi.example"
	data, _ = json.Marshal(needs)
	out.Reset()
	m.on(m.ws2Apps, m.ws2Config, func() { appReceive("ws1", []string{"check"}, bytes.NewReader(data), &out, io.Discard) })
	report = appMoveReport{}
	json.Unmarshal(out.Bytes(), &report)
	if len(report.Problems) != 0 || !strings.Contains(strings.Join(report.Warnings, "\n"), "https names under hi.example stop working there") {
		t.Fatal(report)
	}
	// The other machine's https names come from hi net domain: with the
	// same domain there, the app keeps its names, hi app domain or not.
	m.on(m.ws2Apps, m.ws2Config, func() {
		saveHiDomain(hiDomain{Domain: "hi.example", Zone: "hi.example", Provider: "test", Set: time.Now()})
	})
	out.Reset()
	m.on(m.ws2Apps, m.ws2Config, func() { appReceive("ws1", []string{"check"}, bytes.NewReader(data), &out, io.Discard) })
	report = appMoveReport{}
	json.Unmarshal(out.Bytes(), &report)
	if len(report.Problems) != 0 || strings.Contains(strings.Join(report.Warnings, "\n"), "https names") {
		t.Fatal(report)
	}
}

func TestAppRsyncErrorsSayWhichFiles(t *testing.T) {
	text := `rsync: [generator] chgrp "/srv/app-demo/run/home/.hermes" failed: Operation not permitted (1)
hi on ws2: exit status 23
rsync error: some files/attrs were not transferred (see previous errors) (code 23) at main.c(1338) [sender=3.4.1]
`
	got := appRsyncErrors(text, errors.New("exit status 23"))
	if !strings.Contains(got, `chgrp "/srv/app-demo/run/home/.hermes" failed`) || strings.Contains(got, "hi on ws2") || strings.Contains(got, "code 23") {
		t.Fatal(got)
	}
	if got := appRsyncErrors("", errors.New("exit status 12")); got != "exit status 12" {
		t.Fatal(got)
	}
}

// TestAppMoveLeavesOverlayWorkOut: Stage's data overlay's work folder holds
// a folder only the box's root may open; the move sends the folder empty,
// as the kernel wants it, and doesn't fail on what's in it.
func TestAppMoveLeavesOverlayWorkOut(t *testing.T) {
	if _, err := exec.LookPath("rsync"); err != nil {
		t.Skip("no rsync")
	}
	from, to := t.TempDir(), t.TempDir()
	work := filepath.Join(from, "run", "preview-work", "work")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(from, "run", "preview-work", "scratch"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(from, "run", "keep.json"), []byte("{}"), 0o600)
	os.Chmod(work, 0)
	t.Cleanup(func() { os.Chmod(work, 0o700) })
	out, err := exec.Command("rsync", append(append([]string{"-aH", "--delete"}, appMoveExcludes...), from+"/", to+"/")...).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	entries, err := os.ReadDir(filepath.Join(to, "run", "preview-work"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("the work folder: %v %v", entries, err)
	}
	if !fileExists(filepath.Join(to, "run", "keep.json")) {
		t.Fatal("the rest didn't go")
	}
}

// TestAppMoveCheckGitLabNeedsGlab: an app that pushes to GitLab needs
// glab signed in to that GitLab on the other machine; gh's sign-in is no
// help, and a GitHub app is never asked for glab.
func TestAppMoveCheckGitLabNeedsGlab(t *testing.T) {
	m, _ := setupMoveTest(t)
	savedGh, savedGlab, savedLook := appMoveGhStatus, appGlab, appGlabLookPath
	t.Cleanup(func() { appMoveGhStatus, appGlab, appGlabLookPath = savedGh, savedGlab, savedLook })
	appMoveGhStatus = func() (string, error) { return "Logged in to github.com", nil }
	appGlabLookPath = func() (string, error) { return "/usr/bin/glab", nil }
	signedIn := false
	appGlab = func(host, dir string, args ...string) (string, error) {
		if host != "gitlab.example.com" || strings.Join(args, " ") != "auth status --hostname gitlab.example.com" {
			t.Errorf("glab %s for %s", strings.Join(args, " "), host)
		}
		if signedIn {
			return "Logged in", nil
		}
		return "401 Unauthorized", errors.New("exit status 1")
	}
	config, _ := loadApp("payments")
	config.Remote = "https://gitlab.example.com/team/sub/payments.git"
	if err := saveApp(config); err != nil {
		t.Fatal(err)
	}
	check := func() appMoveReport {
		needs := appMoveNeedsOf("payments", "/srv/apps/app-payments")
		needs.Size = 1
		if needs.GitHub || needs.GitLab != "gitlab.example.com" {
			t.Fatalf("needs %+v", needs)
		}
		data, _ := json.Marshal(needs)
		var out bytes.Buffer
		m.on(m.ws2Apps, m.ws2Config, func() { appReceive("ws1", []string{"check"}, bytes.NewReader(data), &out, io.Discard) })
		var report appMoveReport
		json.Unmarshal(out.Bytes(), &report)
		return report
	}
	report := check()
	if problems := strings.Join(report.Problems, "\n"); !strings.Contains(problems, "glab isn't signed in to it") || !strings.Contains(problems, "glab auth login --hostname gitlab.example.com") {
		t.Fatal(report)
	}
	signedIn = true
	if report := check(); len(report.Problems) != 0 {
		t.Fatal(report)
	}

	config.Remote = "https://github.com/acme/payments.git"
	saveApp(config)
	if needs := appMoveNeedsOf("payments", "/srv/apps/app-payments"); !needs.GitHub || needs.GitLab != "" {
		t.Fatalf("needs %+v", needs)
	}
}

// TestAppMoveCheckSharedKeysNeedAVault: an app that uses the vault's
// shared keys can't move to a machine without a vault, since the move
// puts them there only at its end, with the app already stopped here.
func TestAppMoveCheckSharedKeysNeedAVault(t *testing.T) {
	if os.Getenv("HI_TEST_VAULT") == "1" {
		t.Skip("HI_TEST_VAULT=1 gives every machine a vault")
	}
	m, dir := setupMoveTest(t)
	t.Setenv("HI_VAULT_DIR", filepath.Join(dir, "ws2", "vault"))
	needs := appMoveNeedsOf("payments", "/srv/apps/app-payments")
	needs.Size, needs.GitHub, needs.Shared = 1, false, []string{"openrouter", "claude"}
	data, _ := json.Marshal(needs)
	check := func() appMoveReport {
		var out bytes.Buffer
		m.on(m.ws2Apps, m.ws2Config, func() { appReceive("ws1", []string{"check"}, bytes.NewReader(data), &out, io.Discard) })
		var report appMoveReport
		json.Unmarshal(out.Bytes(), &report)
		return report
	}
	problems := strings.Join(check().Problems, "\n")
	if !strings.Contains(problems, "uses shared/openrouter and shared/claude from the vault") || !strings.Contains(problems, "has no vault") ||
		!strings.Contains(problems, "hi server restore") || !strings.Contains(problems, "hi server vault init") {
		t.Fatal(problems)
	}
	if _, err := initVault(vaultSlotFile); err != nil {
		t.Fatal(err)
	}
	if report := check(); len(report.Problems) != 0 {
		t.Fatal(report)
	}
}
