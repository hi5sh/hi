package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// hi's folders: the XDG variable when it is set, else the default under
// the home folder; and one place reads the variables.
func TestXDGFolders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, variable := range []string{"XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME"} {
		t.Setenv(variable, "")
	}
	for _, c := range []struct {
		get  func() (string, error)
		want string
	}{{xdgState, ".local/state"}, {xdgConfig, ".config"}, {xdgData, ".local/share"}} {
		if got, err := c.get(); err != nil || got != filepath.Join(home, c.want) {
			t.Errorf("%s: %q %v", c.want, got, err)
		}
	}
	t.Setenv("XDG_STATE_HOME", "/srv/state")
	if got, _ := xdgState(); got != "/srv/state" {
		t.Errorf("with the variable set: %q", got)
	}
	if got := netExposeDir(); got != "/srv/state/hi/net/expose" {
		t.Errorf("a folder made from it: %q", got)
	}
	files, _ := filepath.Glob("*.go")
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") || file == "util_paths.go" {
			continue
		}
		data, _ := os.ReadFile(file)
		for _, variable := range []string{`Getenv("XDG_STATE_HOME")`, `Getenv("XDG_CONFIG_HOME")`, `Getenv("XDG_DATA_HOME")`} {
			if strings.Contains(string(data), variable) {
				t.Errorf("%s reads %s itself: use xdgState, xdgConfig or xdgData", file, variable)
			}
		}
	}
}

// A JSON file is written whole, in hi's one form, and a lock on a file
// makes the second one wait for the first.
func TestWriteJSONFileAndLockFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := writeJSONFile(path, map[string]int{"a": 1}, 0o600); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "{\n  \"a\": 1\n}\n" {
		t.Fatalf("%q", data)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", info.Mode())
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".*")); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
	if err := writeJSONFile(path, make(chan int), 0o600); err == nil {
		t.Fatal("a value that isn't JSON was written")
	}
	unlock, err := lockFile(filepath.Join(dir, ".lock"))
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan struct{})
	go func() {
		second, err := lockFile(filepath.Join(dir, ".lock"))
		if err == nil {
			second()
		}
		close(got)
	}()
	select {
	case <-got:
		t.Fatal("the second lock didn't wait")
	case <-time.After(100 * time.Millisecond):
	}
	unlock()
	select {
	case <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("the second lock never came")
	}
}

func TestRandomValues(t *testing.T) {
	if a, b := randomHex(8), randomHex(8); len(a) != 16 || a == b {
		t.Fatal(a, b)
	}
	if token := randomToken(32); len(token) != 43 || strings.ContainsAny(token, "+/=") {
		t.Fatal(token)
	}
	if id := randomUUID(); len(id) != 36 || id[14] != '4' || !strings.ContainsRune("89ab", rune(id[19])) {
		t.Fatal(id)
	}
}
