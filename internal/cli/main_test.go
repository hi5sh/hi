package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// TestMain keeps the tests off this machine: its home, its settings and
// state, its runtime folder with the sockets of the server and the apps
// that run here, and its admin page's Activity. Each is a folder of the
// test run's own. A test that needs another sets it with t.Setenv.
func TestMain(m *testing.M) {
	// Short, for the sockets under it: a Unix socket's path has ~100 bytes.
	// A session a test just wrote is the newest at once.
	appDevLatestKept = 0
	// A slash command's answer is there when dispatch returns.
	slackOffReaderLive = slackOffReader
	slackOffReader = func(work func()) { work() }
	// Not under systemd, as in CI, even when the shell that runs the tests
	// is: hi starts its long-lived containers in scopes of their own there.
	os.Unsetenv("INVOCATION_ID")
	root, err := os.MkdirTemp("", "hi-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR"} {
		if value, ok := os.LookupEnv(name); ok {
			thisMachineEnv[name] = value
		}
	}
	for name, dir := range map[string]string{
		"HOME":            "home",
		"XDG_CONFIG_HOME": "home/.config",
		"XDG_DATA_HOME":   "home/.local/share",
		"XDG_STATE_HOME":  "home/.local/state",
		"XDG_CACHE_HOME":  "home/.cache",
		"XDG_RUNTIME_DIR": "run",
		"HI_ADMIN_DIR":    "admin",
		// The apps: appsDir would otherwise move this machine's links
		// and snapshots from before v2.6.67 (migrateAppsMachine).
		"HI_APPS_DIR": "apps",
		// The vault's key file (vault.go).
		"HI_VAULT_KEY_DIR": "home/.local/state/vault-key",
	} {
		path := filepath.Join(root, dir)
		if err := os.MkdirAll(path, 0o700); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Setenv(name, path)
	}
	// The server's and the vault's folders are under the state folder.
	for _, name := range []string{"HI_ORG_DIR", "HI_SERVER_DIR", "HI_VAULT_DIR"} {
		os.Unsetenv(name)
	}
	// git commits in tests need a name, and nothing from this machine's
	// own settings.
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for name, value := range map[string]string{"GIT_AUTHOR_NAME": "hi test", "GIT_AUTHOR_EMAIL": "test@hi.invalid", "GIT_COMMITTER_NAME": "hi test", "GIT_COMMITTER_EMAIL": "test@hi.invalid"} {
		os.Setenv(name, value)
	}
	code := m.Run()
	os.RemoveAll(root)
	os.Exit(code)
}

// thisMachineEnv is the home and the folders the tests were started with.
var thisMachineEnv = map[string]string{}

// useThisMachine gives a test this machine's own home and folders back.
// Only a test that needs what runs here, such as Podman, asks for it; it
// then writes only where it says.
func useThisMachine(t *testing.T) {
	t.Helper()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR"} {
		if value, ok := thisMachineEnv[name]; ok {
			t.Setenv(name, value)
		} else {
			t.Setenv(name, "")
			os.Unsetenv(name)
		}
	}
}

// captureAppRecords keeps what hi notes for the apps' Activity during a
// test, as "app: what".
func captureAppRecords(t *testing.T) func() []string {
	t.Helper()
	var mu sync.Mutex
	var got []string
	saved := appRecord
	appRecord = func(app, what string) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, app+": "+what)
	}
	t.Cleanup(func() { appRecord = saved })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), got...)
	}
}

// slackOffReaderLive is slackOffReader as the server runs it.
var slackOffReaderLive func(func())
