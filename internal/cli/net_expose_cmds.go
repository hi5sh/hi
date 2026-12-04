package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// hi net expose --detach, ls and stop.

func netExposeDetach(options netExposeOptions, stdout, stderr io.Writer) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(netExposeDir(), 0o700); err != nil {
		return err
	}
	before := netExposeStates()
	encoded, _ := json.Marshal(options)
	logPath := filepath.Join(netExposeDir(), fmt.Sprintf("%s-%d.log", options.Name, time.Now().Unix()))
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer logFile.Close()
	optionsPath := filepath.Join(netExposeDir(), fmt.Sprintf("%s-%d.options", options.Name, time.Now().UnixNano()))
	if err := os.WriteFile(optionsPath, encoded, 0o600); err != nil {
		return err
	}
	cmd := exec.Command(executable, "net", "expose", "__run", "@"+optionsPath)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		os.Remove(optionsPath)
		return err
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	ready := netExposeReadyAfter
	if options.Domain != "" {
		ready = netExposeDomainReady
	}
	deadline := time.After(netExposeReadyAfter + ready + 10*time.Second)
	for {
		for _, state := range netExposeStates() {
			if state.PID == cmd.Process.Pid && before[state.Name].PID != state.PID {
				cmd.Process.Release()
				printNetExposeState(state, options.JSON, stdout)
				if !options.JSON {
					fmt.Fprintf(stdout, "  until %s, in the background; stop it with: hi net expose stop %s\n  requests are logged in %s\n",
						netExposeUntil(state.Expires), state.Name, logPath)
				}
				return nil
			}
		}
		select {
		case <-exited:
			data, _ := os.ReadFile(logPath)
			return fmt.Errorf("the exposure didn't start: %s", strings.TrimSpace(strings.TrimPrefix(string(data), "hi: ")))
		case <-deadline:
			cmd.Process.Signal(syscall.SIGTERM)
			return errors.New("the exposure didn't start in time; see " + logPath)
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// netExposeStates reads the running exposures, dropping those whose
// process is gone.
func netExposeStates() map[string]netExposeState {
	states := map[string]netExposeState{}
	entries, _ := os.ReadDir(netExposeDir())
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(netExposeDir(), entry.Name())
		data, err := os.ReadFile(path)
		var state netExposeState
		if err != nil || json.Unmarshal(data, &state) != nil {
			continue
		}
		// Gone, or its number is another program's now (after a restart
		// of the machine): no exposure, and nothing to stop.
		if !processRuns(state.PID, "net", "expose") {
			os.Remove(path)
			continue
		}
		states[state.Name] = state
	}
	return states
}

func netExposeList(args []string, stdout io.Writer) error {
	asJSON := len(args) == 1 && args[0] == "--json"
	if len(args) > 0 && !asJSON {
		return usageError{"usage: hi net expose ls [--json]"}
	}
	states := netExposeStates()
	names := make([]string, 0, len(states))
	for name := range states {
		names = append(names, name)
	}
	sort.Strings(names)
	if asJSON {
		list := []netExposeState{}
		for _, name := range names {
			list = append(list, states[name])
		}
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(list)
	}
	if len(names) == 0 {
		fmt.Fprintln(stdout, "Nothing is exposed from this machine.")
		return nil
	}
	table := newTable(stdout)
	fmt.Fprintln(table, "NAME\tURL\tPORT\tPROTECTION\tUNTIL")
	for _, name := range names {
		state := states[name]
		protection := state.Protection
		switch {
		case state.Password != "":
			protection += " " + state.Password
		case state.PIN != "":
			protection += " " + state.PIN
		case state.Groups != "":
			protection += " " + state.Groups
		}
		if len(state.AllowIPs) > 0 {
			protection += " from " + strings.Join(state.AllowIPs, ",")
		}
		fmt.Fprintf(table, "%s\t%s\t%d\t%s\t%s\n", name, firstNonEmpty(state.Link, state.URL), state.Port, protection, netExposeUntil(state.Expires))
	}
	return table.Flush()
}

func netExposeStop(args []string, stdout io.Writer) error {
	if len(args) != 1 {
		return usageError{"usage: hi net expose stop <name> | --all"}
	}
	states := netExposeStates()
	// --all is what a person started by hand. An app's addresses are the
	// app's: its dev page, its Stage, its production. They stop with the
	// app, or by name.
	owned := map[string]string{}
	if args[0] == "--all" {
		owned = appOwnedExposures()
	}
	var targets []netExposeState
	var kept []string
	for name, state := range states {
		if what, ok := owned[name]; ok {
			kept = append(kept, fmt.Sprintf("%s (%s)", name, what))
			continue
		}
		if args[0] == "--all" || name == args[0] {
			targets = append(targets, state)
		}
	}
	if len(kept) > 0 {
		sort.Strings(kept)
		fmt.Fprintf(stdout, "Left running, as an app's own: %s. hi net expose stop <name> stops one; hi app down <app> stops an app.\n", strings.Join(kept, ", "))
	}
	if len(targets) == 0 {
		if args[0] == "--all" {
			if len(kept) == 0 {
				fmt.Fprintln(stdout, "Nothing is exposed from this machine.")
			}
			return nil
		}
		return fmt.Errorf("nothing named %q is exposed; hi net expose ls shows what is", args[0])
	}
	for _, state := range targets {
		if process, err := os.FindProcess(state.PID); err == nil {
			process.Signal(syscall.SIGTERM)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		for ctx.Err() == nil {
			if _, err := os.Stat(filepath.Join(netExposeDir(), state.Name+".json")); errors.Is(err, os.ErrNotExist) {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		cancel()
		fmt.Fprintf(stdout, "Stopped %s (%s).\n", state.Name, state.URL)
	}
	return nil
}

// appOwnedExposures are the exposures the apps on this machine started
// for themselves, by name, with whose each is. They are in each app's
// own state, so the exposure's own record needs no new field.
func appOwnedExposures() map[string]string {
	owned := map[string]string{}
	entries, err := os.ReadDir(appsDir())
	if err != nil {
		return owned
	}
	for _, entry := range entries {
		app := entry.Name()
		if !appNamePattern.MatchString(app) {
			continue
		}
		if _, err := loadApp(app); err != nil {
			continue
		}
		for _, slot := range []string{appSlotProduction, appSlotPreview} {
			if state, ok := loadAppSlot(app, slot); ok && state.Expose != "" && !appIsInternal(state.Expose) {
				owned[state.Expose] = "app " + app + "'s " + map[string]string{appSlotProduction: "production", appSlotPreview: "Stage"}[slot]
			}
		}
		if state, ok := loadAppDevPage(app); ok && state.Expose != "" && !appIsInternal(state.Expose) {
			owned[state.Expose] = "app " + app + "'s dev page"
		}
	}
	return owned
}

// netExposeUntil is when an exposure ends: the time today, with the day
// after.
func netExposeUntil(t time.Time) string {
	if time.Until(t) > 20*time.Hour {
		return t.Local().Format("Jan 2 15:04")
	}
	return t.Local().Format("15:04")
}

// syncWriter is a writer several goroutines write to, one at a time.
type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}
