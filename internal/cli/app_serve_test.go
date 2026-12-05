package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// One of the app's sockets stops serving while the app runs: the app is
// told, once. Listeners that end as the app stops say nothing.
func TestAppIsToldWhenAListenerEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stop := make(chan struct{})
	told := make(chan error, 4)
	waits := func() error { <-ctx.Done(); return nil }
	breaks := func() error { <-stop; return errors.New("accept: too many open files") }
	failure := appWatchListeners(ctx, []func() error{waits, breaks, breaks}, func(err error) { told <- err })
	if failure() != nil {
		t.Fatal("a failure before any")
	}
	close(stop)
	select {
	case err := <-told:
		if !strings.Contains(err.Error(), "too many open files") {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the app wasn't told")
	}
	if failure() == nil {
		t.Fatal("no failure to give")
	}
	cancel()
	time.Sleep(20 * time.Millisecond)
	if len(told) != 0 {
		t.Fatal("told again")
	}

	// The app stops: nothing is told.
	stopping, stop2 := context.WithCancel(context.Background())
	failure = appWatchListeners(stopping, []func() error{func() error { <-stopping.Done(); return http.ErrServerClosed }}, func(err error) { told <- err })
	stop2()
	time.Sleep(20 * time.Millisecond)
	if len(told) != 0 || failure() != nil {
		t.Fatal("a stop was taken for a failure")
	}
}

// A dev box that doesn't answer: the request ends with an error, and the
// list of workspaces is not held for the next one.
func TestDevBoxCommandThatHangsEnds(t *testing.T) {
	if _, _, err := detectBoxEngine(); err != nil {
		t.Skip("no container engine here")
	}
	hang := make(chan struct{})
	previous, previousTimeout := boxCommand, appDevBoxExecTimeout
	left := make(chan struct{}, 8)
	var calls atomic.Int32
	boxCommand = func(io.Reader, io.Writer, io.Writer, string, ...string) error {
		calls.Add(1)
		<-hang
		left <- struct{}{}
		return nil
	}
	appDevBoxExecTimeout = 50 * time.Millisecond
	t.Cleanup(func() {
		close(hang)
		for range calls.Load() {
			<-left // the commands left behind end before the next test
		}
		boxCommand, appDevBoxExecTimeout = previous, previousTimeout
	})
	appDevSpacesForget()
	for range 2 {
		done := make(chan error, 1)
		go func() { _, err := appDevSpacesCached("payments"); done <- err }()
		select {
		case err := <-done:
			if err == nil || !strings.Contains(err.Error(), "didn't answer") {
				t.Fatalf("%v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the request still waits on the box")
		}
	}
}

// gh that never answers ends, with words that say so.
func TestForgeCallThatHangsEnds(t *testing.T) {
	saved := appForgeTimeout
	appForgeTimeout = 100 * time.Millisecond
	t.Cleanup(func() { appForgeTimeout = saved })
	started := time.Now()
	_, err := appForgeRun(nil, "sleep", "30")
	if err == nil || !strings.Contains(err.Error(), "no answer") || time.Since(started) > 10*time.Second {
		t.Fatalf("%v after %s", err, time.Since(started))
	}
	// One that answers gets its time: on a busy machine, starting echo
	// alone took longer than the 100 ms above.
	appForgeTimeout = time.Minute
	if out, err := appForgeRun(nil, "echo", "ok"); err != nil || strings.TrimSpace(out) != "ok" {
		t.Fatal(out, err)
	}
}

// A file of admin links and sessions that hi can't read is copied
// before a save writes over it.
func TestAdminKeysFileThatCantBeReadIsKept(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	os.MkdirAll(filepath.Dir(adminKeysPath()), 0o700)
	os.WriteFile(adminKeysPath(), []byte(`{"sessions":[{"hash":"abc"`), 0o600)
	keys := loadAdminKeys()
	if len(keys.Sessions) != 0 {
		t.Fatalf("%+v", keys)
	}
	if err := saveAdminKeys(keys); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(adminKeysPath() + ".broken"); !strings.Contains(string(data), `"hash":"abc"`) {
		t.Fatalf("no copy of the file: %q", data)
	}
}
