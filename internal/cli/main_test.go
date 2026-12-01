package cli

import (
	"fmt"
	"os"
	"sync"
	"testing"
)

// TestMain keeps the tests off this machine's admin page: what a test
// records goes to a folder of its own, not the real Activity, unless the
// test sets HI_ADMIN_DIR itself.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "hi-test-admin-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("HI_ADMIN_DIR", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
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
