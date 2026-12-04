package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTeamRename(t *testing.T) {
	dir := setupTeamTest(t)
	var calls, removed []string
	savedSystemctl, savedContainers := appSystemctl, appRemoveContainers
	appSystemctl = func(args ...string) (string, error) { calls = append(calls, strings.Join(args, " ")); return "", nil }
	appRemoveContainers = func(name string, boxes []string) { removed = append(removed, name) }
	t.Cleanup(func() { appSystemctl, appRemoveContainers = savedSystemctl, savedContainers })

	folder := filepath.Join(dir, "team-payments")
	os.MkdirAll(folder, 0o700)
	if err := appRegister("payments", folder); err != nil {
		t.Fatal(err)
	}
	saveTeam(testTeamConfig())
	os.MkdirAll(filepath.Dir(appUnitPath("payments")), 0o755)
	os.WriteFile(appUnitPath("payments"), []byte("[Unit]\n"), 0o644)
	os.MkdirAll(appSnapshotsDir("payments"), 0o700)
	os.WriteFile(appSnapshotKey("payments"), []byte("key\n"), 0o600)
	if err := writeTeamHindsightConfig(filepath.Join(folder, "lead"), "payments", "payments", "10.0.0.2"); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(folder, "lead", "skills", appNotesSkill), 0o700)
	os.WriteFile(filepath.Join(folder, "lead", "skills", appNotesSkill, "SKILL.md"), []byte(appNotes(testTeamConfig())), 0o600)
	os.WriteFile(filepath.Join(folder, "slack-manifest.json"), []byte(appManifest(testTeamConfig())+"\n"), 0o600)
	os.WriteFile(filepath.Join(folder, "lead", "SOUL.md"), []byte(appSoul(testTeamConfig())+"\nThe payments team's people like short answers.\n"), 0o600)

	var out bytes.Buffer
	if err := appRename([]string{"payments", "Billing", "--yes"}, strings.NewReader(""), &out); err == nil {
		t.Fatal("renamed to a name that isn't one")
	}
	if err := appRename([]string{"payments", "billing"}, strings.NewReader("y\n"), &out); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatal("renamed without asking:", err)
	}
	if err := appRename([]string{"payments", "billing", "--yes"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}

	config, err := loadTeam("billing")
	if err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(dir, "app-billing")
	if config.Name != "billing" || config.MadeAs != "payments" || appDir("billing") != moved || fileExists(folder) {
		t.Fatal(config.Name, config.MadeAs, appDir("billing"))
	}
	if _, err := os.Lstat(filepath.Join(appsDir(), "payments")); err == nil || fileExists(appUnitPath("payments")) {
		t.Fatal("the old name is still on this machine")
	}
	if !secretFileExists(appSnapshotKeySecret("billing")) || fileExists(appSnapshotsDir("payments")) || appSnapshotHost("billing") != "hi-team-payments" {
		t.Fatal("the snapshots didn't carry over")
	}
	if len(removed) != 1 || removed[0] != "payments" || !strings.Contains(strings.Join(calls, "; "), "disable --now hi-app-payments.service") {
		t.Fatal(calls, removed)
	}
	if !strings.Contains(out.String(), "/hi-billing") || !strings.Contains(out.String(), "hi app manifest billing") {
		t.Fatal(out.String())
	}

	soul, _ := os.ReadFile(filepath.Join(moved, "lead", "SOUL.md"))
	if !strings.HasPrefix(string(soul), "# The billing app's lead\n\nYou are the billing app's lead") || !strings.Contains(string(soul), "The payments team's people") {
		t.Fatal(string(soul))
	}

	notes, _ := os.ReadFile(filepath.Join(moved, "lead", "skills", appNotesSkill, "SKILL.md"))
	manifest, _ := os.ReadFile(filepath.Join(moved, "slack-manifest.json"))
	if string(notes) != appNotes(config) || string(manifest) != appManifest(config)+"\n" || strings.Contains(string(manifest), "/hi-payments") {
		t.Fatal(string(notes), string(manifest))
	}

	// The memory bank stays the one it was made with; the context hi wrote
	// says the new name on the next start.
	lead := filepath.Join(moved, "lead")
	if err := writeTeamHindsightConfig(lead, config.Name, config.madeAs(), "10.0.0.2"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(lead, "hindsight", "config.json"))
	if !strings.Contains(string(data), `"bank_id": "team-payments"`) || !strings.Contains(string(data), "the billing app's") {
		t.Fatal(string(data))
	}

	// Back to the name it was made with: nothing to remember.
	if err := appRename([]string{"billing", "payments", "--yes"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if config, _ := loadTeam("payments"); config.MadeAs != "" {
		t.Fatal(config.MadeAs)
	}
}

func TestTeamRenameKeepsOthers(t *testing.T) {
	dir := setupTeamTest(t)
	savedSystemctl, savedContainers := appSystemctl, appRemoveContainers
	appSystemctl = func(args ...string) (string, error) { return "", nil }
	appRemoveContainers = func(name string, boxes []string) {}
	t.Cleanup(func() { appSystemctl, appRemoveContainers = savedSystemctl, savedContainers })
	for _, name := range []string{"payments", "billing"} {
		config := testTeamConfig()
		config.Name = name
		os.MkdirAll(filepath.Join(dir, "team-"+name), 0o700)
		appRegister(name, filepath.Join(dir, "team-"+name))
		saveTeam(config)
	}
	if err := appRename([]string{"payments", "billing", "--yes"}, strings.NewReader(""), &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "already an app") {
		t.Fatal(err)
	}
	os.MkdirAll(appTaskDir("payments"), 0o700)
	if err := saveTeamTask("payments", appTask{ID: "t-1", Status: "running"}); err != nil {
		t.Fatal(err)
	}
	if err := appRename([]string{"payments", "invoices", "--yes"}, strings.NewReader(""), &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "t-1") {
		t.Fatal(err)
	}
}

func TestTeamFreeMadeAsAfterRename(t *testing.T) {
	dir := setupTeamTest(t)
	savedSystemctl, savedContainers := appSystemctl, appRemoveContainers
	appSystemctl = func(args ...string) (string, error) { return "", nil }
	appRemoveContainers = func(name string, boxes []string) {}
	t.Cleanup(func() { appSystemctl, appRemoveContainers = savedSystemctl, savedContainers })
	if made := appFreeMadeAs("helpdesk"); made != "helpdesk" {
		t.Fatal(made)
	}
	config := testTeamConfig()
	config.Name = "helpdesk"
	os.MkdirAll(filepath.Join(dir, "team-helpdesk"), 0o700)
	appRegister("helpdesk", filepath.Join(dir, "team-helpdesk"))
	saveTeam(config)
	if err := appRename([]string{"helpdesk", "helpdesk-old", "--yes"}, strings.NewReader(""), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	// The renamed team keeps memory and snapshots under helpdesk; a new
	// helpdesk is made as helpdesk-2, and the one after that helpdesk-3.
	if made := appFreeMadeAs("helpdesk"); made != "helpdesk-2" {
		t.Fatal(made)
	}
	config = testTeamConfig()
	config.Name, config.MadeAs = "helpdesk", "helpdesk-2"
	os.MkdirAll(filepath.Join(dir, "team-helpdesk"), 0o700)
	appRegister("helpdesk", filepath.Join(dir, "team-helpdesk"))
	saveTeam(config)
	if err := appRename([]string{"helpdesk", "helpdesk-new", "--yes"}, strings.NewReader(""), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if made := appFreeMadeAs("helpdesk"); made != "helpdesk-3" {
		t.Fatal(made)
	}
}

// A rename that the vault refuses (it is sealed) leaves the app whole
// under its old name: its service's unit, its snapshots, its folder.
func TestTeamRenameThatTheVaultRefusesChangesNothing(t *testing.T) {
	dir := setupTeamTest(t)
	vaultTest(t)
	var calls []string
	savedSystemctl, savedContainers := appSystemctl, appRemoveContainers
	appSystemctl = func(args ...string) (string, error) { calls = append(calls, strings.Join(args, " ")); return "", nil }
	appRemoveContainers = func(name string, boxes []string) { t.Errorf("the boxes of %s were removed", name) }
	t.Cleanup(func() { appSystemctl, appRemoveContainers = savedSystemctl, savedContainers })
	folder := filepath.Join(dir, "app-payments")
	os.MkdirAll(folder, 0o700)
	if err := appRegister("payments", folder); err != nil {
		t.Fatal(err)
	}
	saveTeam(testTeamConfig())
	os.MkdirAll(filepath.Dir(appUnitPath("payments")), 0o755)
	os.WriteFile(appUnitPath("payments"), []byte("[Unit]\n"), 0o644)
	os.MkdirAll(appSnapshotsDir("payments"), 0o700)
	if _, err := initVault(vaultSlotFile); err != nil {
		t.Fatal(err)
	}
	// The vault can't open: its key file is gone.
	if err := os.RemoveAll(os.Getenv("HI_VAULT_KEY_DIR")); err != nil {
		t.Fatal(err)
	}
	vaultForget()

	var out bytes.Buffer
	err := appRename([]string{"payments", "billing", "--yes"}, strings.NewReader(""), &out)
	if err == nil || !strings.Contains(err.Error(), "Nothing was renamed: app payments is as it was") {
		t.Fatal(err, out.String())
	}
	if !fileExists(appUnitPath("payments")) || !fileExists(appSnapshotsDir("payments")) || fileExists(appSnapshotsDir("billing")) || !fileExists(folder) {
		t.Fatal("the app isn't whole under its old name")
	}
	if config, err := loadTeam("payments"); err != nil || config.Name != "payments" {
		t.Fatal(err, config.Name)
	}
	if _, err := loadTeam("billing"); err == nil {
		t.Fatal("there is an app named billing")
	}
}

// A new app can't take a name hi gives to a part of another app, or to a
// folder of its own in the apps' folder.
func TestAppNamesHiUsesItselfAreRefused(t *testing.T) {
	setupTeamTest(t)
	for _, name := range []string{"payments-dev", "payments-memory", "payments-host", "payments-resolver", "payments-app", "payments-t-12", "web"} {
		if err := appCheckNotPageName(name); err == nil {
			t.Errorf("%s was taken as an app's name", name)
		}
		if code, _, stderr := runHi("app", "new", name); code == 0 || !strings.Contains(stderr, "pick another") {
			t.Errorf("hi app new %s: %d %q", name, code, stderr)
		}
	}
	for _, name := range []string{"payments", "devops", "webshop", "host-list", "t-1", "memory", "app2"} {
		if err := appCheckNotReservedName(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Where the sign-in page sends a person next is a path on this site.
func TestAppUsersNextStaysOnTheSite(t *testing.T) {
	for _, next := range []string{"//evil.example", "/\\evil.example", "/\t/evil.example", "/\n/evil.example", "/a\\b", "https://evil.example/", "evil.example", "/\x7f/evil.example"} {
		if got := appUsersNext(next); got != "/" {
			t.Errorf("%q goes to %q", next, got)
		}
	}
	for _, next := range []string{"/", "/orders/12?tab=lines", "/a/b#c", "/search?q=a%09b"} {
		if got := appUsersNext(next); got != next {
			t.Errorf("%q goes to %q", next, got)
		}
	}
}

// hi app ls lists apps: not hi's own folder beside them.
func TestAppListLeavesOutHisOwnFolder(t *testing.T) {
	setupTeamTest(t)
	writeTeamForAdmin(t, testTeamConfig())
	os.MkdirAll(filepath.Join(appsDir(), "web"), 0o700)
	var out bytes.Buffer
	if err := appList(&out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "payments") || strings.Contains(out.String(), "web") {
		t.Fatal(out.String())
	}
}
