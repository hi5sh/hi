package cli

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
)

func TestClipRunesCountsCharactersAndKeepsThemWhole(t *testing.T) {
	for _, c := range []struct {
		text string
		max  int
		want string
	}{
		{"short", 10, "short"},
		{"exactly 10", 10, "exactly 10"},
		{"eleven long", 10, "eleven lo…"},
		{"räksmörgås", 10, "räksmörgås"}, // 10 characters, 13 bytes
		{"räksmörgåsar", 10, "räksmörgå…"},
		{"a word and more", 8, "a word…"}, // no space before the …
		{"anything", 0, ""},
	} {
		if got := clipRunes(c.text, c.max); got != c.want {
			t.Errorf("clipRunes(%q, %d) = %q, want %q", c.text, c.max, got, c.want)
		}
	}
}

// These cut at a byte: a purpose or a path with å, ö or an emoji came out
// with half a character, which JSON and Slack don't take.
func TestCutsThatWereAtAByteKeepCharactersWhole(t *testing.T) {
	purpose := strings.Repeat("å", 100) // 200 bytes
	description, _ := appManifestData(appConfig{Name: "payments", Purpose: purpose})["display_information"].(map[string]any)["description"].(string)
	if !utf8.ValidString(description) || utf8.RuneCountInString(description) != 100 {
		t.Errorf("a purpose of 100 characters: %d characters, valid %v", utf8.RuneCountInString(description), utf8.ValidString(description))
	}
	if got := clipPath(strings.Repeat("ö", 60)); !utf8.ValidString(got) || utf8.RuneCountInString(got) != 40 {
		t.Errorf("clipPath: %q", got)
	}
}

// The log of sign-ins starts again past its size, the one before stays
// beside it, and its end is read from a line's start.
func TestSSOLogStartsAgainPastItsSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sso.log")
	saved := netExposeSSOLogMax
	netExposeSSOLogMax = 600
	t.Cleanup(func() { netExposeSSOLogMax = saved })
	sso := &netExposeSSO{host: "app.example.com"}
	config := &netExposeSSOConfig{Log: path}
	for i := range 12 {
		sso.record(config, httptest.NewRequest("GET", "/", nil), "allowed", fmt.Sprintf("p%d@example.com", i), "")
	}
	old, _ := os.ReadFile(path + ".1")
	now, _ := os.ReadFile(path)
	if len(old) == 0 || len(now) == 0 || len(now) > 900 || len(old) > 900 || !strings.Contains(string(now), "p11@example.com") {
		t.Fatalf("before:\n%s\nnow:\n%s", old, now)
	}
	tail := fileTail(path, 200)
	if len(tail) == 0 || len(tail) > 200 || !strings.HasPrefix(string(tail), "{") || !strings.Contains(string(tail), "p11@example.com") {
		t.Fatalf("the end: %q", tail)
	}
	if whole := fileTail(path, 1<<20); string(whole) != string(now) {
		t.Fatal("a file smaller than the end asked for isn't whole")
	}
}

// A key file whose last line has no end: the new key starts a line of
// its own, where sshd reads both.
func TestMachineKeyStartsALineOfItsOwn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)
	os.WriteFile(appAuthorizedKeys(), []byte("ssh-ed25519 AAAAmine me@laptop"), 0o600) // no newline
	var out bytes.Buffer
	public, _, _ := ed25519.GenerateKey(rand.Reader)
	sshKey, _ := ssh.NewPublicKey(public)
	if err := appMachinesAdd("aiw-two", strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshKey)))+" hi@aiw-two", &out); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(appAuthorizedKeys())
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 || lines[0] != "ssh-ed25519 AAAAmine me@laptop" || !strings.HasPrefix(lines[1], "restrict,command=") {
		t.Fatalf("authorized_keys:\n%s", data)
	}
}

// An alert's title is its first line.
func TestAlertTitleIsOneLine(t *testing.T) {
	long := "The nightly import failed\n" + strings.Repeat("line of a stack trace\n", 40)
	if title := appAlertTitle(long); title != "The nightly import failed" {
		t.Fatalf("%q", title)
	}
	if title := appAlertTitle(strings.Repeat("é", 400)); strings.Contains(title, "\n") || len([]rune(title)) > 300 {
		t.Fatalf("%d characters", len([]rune(title)))
	}
}

// A machine that sends apps here can't have one put in a hidden folder
// of this account, where other programs run what they find.
func TestReceivedAppStaysOutOfHiddenFolders(t *testing.T) {
	setupAppTest(t)
	home, _ := os.UserHomeDir()
	var out bytes.Buffer
	for _, folder := range []string{filepath.Join(home, ".config", "systemd", "user", "x.service.d"), filepath.Join(home, "apps", ".hidden", "payments")} {
		err := appReceivePrepare("aiw-one", "payments", folder, &out)
		if err == nil || !strings.Contains(err.Error(), "hidden folder") {
			t.Errorf("%s: %v", folder, err)
		}
		if fileExists(folder) {
			t.Errorf("%s was made", folder)
		}
	}
	for _, folder := range []string{filepath.Join(appsDir(), "payments"), filepath.Join(t.TempDir(), "apps", "payments")} {
		if err := appReceiveFolderAllowed(folder); err != nil {
			t.Errorf("%s: %v", folder, err)
		}
	}
}

func TestUnitEnvironment(t *testing.T) {
	for value, want := range map[string]string{
		"/usr/bin:/home/ana/.local/bin": "Environment=PATH=/usr/bin:/home/ana/.local/bin\n",
		"/opt/my tools/bin:/usr/bin":    "Environment=\"PATH=/opt/my tools/bin:/usr/bin\"\n",
		`/a"b\c%d`:                      "Environment=\"PATH=/a\\\"b\\\\c%%d\"\n",
		"/usr/bin\nExecStartPre=/bin/x": "",
	} {
		if got := unitEnvironment("PATH", value); got != want {
			t.Errorf("%q: %q, want %q", value, got, want)
		}
	}
}
