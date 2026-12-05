package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func orgMigrateTest(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("HI_ORG_DIR", "")
	t.Setenv("HI_SERVER_DIR", "")
	return home
}

func TestQSavedServerProviderIsOrg(t *testing.T) {
	home := orgMigrateTest(t)
	os.MkdirAll(filepath.Join(home, ".config", "hi"), 0o700)
	os.WriteFile(filepath.Join(qConfigDirectory(), "q.json"), []byte(`{"provider": "server", "model": "m"}`), 0o600)
	if config, _, err := loadQConfig(); err != nil || config.Provider != "org" {
		t.Fatalf("%+v %v", config, err)
	}
}

// On a terminal, the old names say the new one; scripts see nothing new.
func TestOldNamesHintOnATerminal(t *testing.T) {
	orgMigrateTest(t)
	if _, _, stderr := runHi("disconnect"); strings.Contains(stderr, "is now") {
		t.Fatalf("hint without a terminal: %s", stderr)
	}
	previous := oldNameIsTerminal
	oldNameIsTerminal = func(io.Writer) bool { return true }
	t.Cleanup(func() { oldNameIsTerminal = previous })
	for args, want := range map[string]string{
		"disconnect":     "hi disconnect is now hi server leave",
		"connect status": "hi connect status is now hi server status",
	} {
		if _, _, stderr := runHi(strings.Fields(args)...); !strings.Contains(stderr, want) {
			t.Errorf("hi %s: %q", args, stderr)
		}
	}
	if got := orgFormOf([]string{"connect", "100.64.0.1:7373", "--user", "ana"}); got != "hi server join 100.64.0.1:7373 --user ana" {
		t.Errorf("connect: %s", got)
	}
	for _, name := range []string{"server", "org"} {
		if _, _, stderr := runHi(name, "status"); strings.Contains(stderr, "is now") {
			t.Errorf("hint on hi %s: %s", name, stderr)
		}
	}
}

// After an update on the org server's machine, hi update says what it
// still needs: an owner, and the old wall sessions removed.
func TestUpdateNotesOnTheOrgMachine(t *testing.T) {
	orgMigrateTest(t)
	dir := t.TempDir()
	t.Setenv("HI_ORG_DIR", dir)
	os.WriteFile(filepath.Join(dir, "config.json"), []byte("{}"), 0o600)
	systemdUnitDir = t.TempDir()
	t.Cleanup(func() { systemdUnitDir = "/etc/systemd/system" })
	os.WriteFile(filepath.Join(systemdUnitDir, "hi-wall-live.service"), []byte("[Service]\n"), 0o644)
	var out bytes.Buffer
	orgUpdateNotes(&out)
	for _, want := range []string{"The server has no owner yet", "sudo systemctl disable --now hi-wall-live.service", "sudo userdel -r hi-wall"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
	applyOrgPeople(dir, orgPeopleInput{As: "t", Action: "owner", Slack: "U07OWNER1", Email: "olga@example.com"})
	out.Reset()
	orgUpdateNotes(&out)
	if strings.Contains(out.String(), "no owner") {
		t.Errorf("an owner, and still: %s", out.String())
	}
	if _, stdout, _ := runHi("org", "status"); !strings.Contains(stdout, "owned by olga") {
		t.Errorf("status: %s", stdout)
	}
}

// A slip between hi serve and hi server says which was meant and runs
// nothing (hi_server_apps.md).
func TestServeAndServerSayWhichWasMeant(t *testing.T) {
	orgMigrateTest(t)
	for args, want := range map[string]string{
		"serve join 100.64.0.1:7373": "did you mean hi server join?",
		"serve approvers":            "did you mean hi server approvers?",
		"server llm qwen":            "did you mean hi serve llm?",
		"org recipes":                "did you mean hi serve recipes?",
	} {
		code, stdout, stderr := runHi(strings.Fields(args)...)
		if code != 2 || stdout != "" || !strings.Contains(stderr, want) {
			t.Errorf("hi %s: %d %q %q", args, code, stdout, stderr)
		}
	}
}
