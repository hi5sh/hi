package cli

// The agents' versions on this machine (hi agent versions), their update
// (hi agent update), and the restart that moves the apps onto them (hi
// agent restart). A box mounts the machine's agents (box_engine.go), so
// what is installed here is what the apps run once their boxes start
// again: a running box keeps the version it started with. Nothing updates
// the agents by itself: hi turns Claude Code's own updater off in boxes,
// and a server account seldom runs one by hand.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// agentVersion is one agent on this machine: the version installed ("" when
// it isn't), the newest released, and whether it is older than that.
type agentVersion struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Installed string `json:"installed,omitempty"`
	Newest    string `json:"newest,omitempty"`
	Update    bool   `json:"update,omitempty"`
	// Problem says why the newest version isn't known.
	Problem string `json:"problem,omitempty"`
}

// agentTool is an agent hi keeps up to date: where its newest version is
// published, and its own update command.
type agentTool struct {
	id, name string
	newest   func() (string, error)
	update   []string
	// installed and apply are a tool without a command of its own
	// (Hindsight, an image): the version installed ("" when it isn't),
	// and moving to a newer one.
	installed func() string
	apply     func(version string, stdout io.Writer) error
}

var agentTools = []agentTool{
	{id: "claude", name: "Claude Code", newest: func() (string, error) { return npmLatest("@anthropic-ai/claude-code") }, update: []string{"update"}},
	{id: "codex", name: "Codex", newest: func() (string, error) { return npmLatest("@openai/codex") }, update: []string{"update"}},
	// Hermes' stable channel is its newest release on GitHub; --yes takes
	// its config prompts' defaults, as there is no one to ask. Without
	// --no-gateway-restart it stops every Hermes gateway it sees, and the
	// apps' leads, run by this user in rootless boxes, are among them: on
	// 2026-11-30 it killed seven. hi restarts the leads itself (hi agent
	// restart).
	{id: "hermes", name: "Hermes", newest: func() (string, error) { return githubLatest("NousResearch/hermes-agent") }, update: []string{"update", "--yes", "--no-gateway-restart"}},
	// The apps' memory: the image every memory box runs, the leads' client
	// library and the search models (app_memory_hindsight.go). A box moves
	// to a new version within a minute, with a copy of its data from
	// before; the leads take the client at their next start.
	{id: "hindsight", name: "Hindsight", newest: func() (string, error) { return githubLatest(appHindsightGitHub) },
		installed: func() string { return appHindsightInstalled() },
		apply:     func(version string, stdout io.Writer) error { return appHindsightUpdate(version, stdout) }},
}

// agentPath is where an agent's command is, "" when it isn't installed;
// tests replace it.
var agentPath = func(id string) string {
	if path, err := boxLookPath(id); err == nil {
		return path
	}
	if home, err := os.UserHomeDir(); err == nil && fileExists(filepath.Join(home, ".local", "bin", id)) {
		return filepath.Join(home, ".local", "bin", id)
	}
	if id == "hermes" && fileExists(hermesLauncher()) {
		return hermesLauncher()
	}
	return ""
}

// agentVersionPattern is the first version in what --version prints:
// "2.1.332 (Claude Code)", "codex-cli 0.171.0", "Hermes Agent v0.23.0".
var agentVersionPattern = regexp.MustCompile(`\bv?(\d+\.\d+\.\d+)\b`)

// agentInstalledVersion runs the agent's --version; tests replace it.
// Hermes' first run after an update fetches its release tags, which can
// take over half a minute.
var agentInstalledVersion = func(path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").CombinedOutput()
	if match := agentVersionPattern.FindStringSubmatch(string(out)); match != nil {
		return match[1], nil
	}
	if err == nil {
		err = errors.New("it printed no version")
	}
	return "", fmt.Errorf("%s --version: %w", filepath.Base(path), err)
}

// agentNewest is an agent's newest version; tests replace it.
var agentNewest = func(tool agentTool) (string, error) { return tool.newest() }

// npmLatest is a package's newest version on npm.
func npmLatest(name string) (string, error) {
	response, err := (&http.Client{Timeout: 20 * time.Second}).Get("https://registry.npmjs.org/" + name + "/latest")
	if err != nil {
		return "", fmt.Errorf("npm can't be reached: %w", err)
	}
	defer response.Body.Close()
	var latest struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&latest); err != nil || response.StatusCode != http.StatusOK || latest.Version == "" {
		return "", fmt.Errorf("npm didn't say %s's newest version (%s)", name, response.Status)
	}
	return strings.TrimPrefix(latest.Version, "v"), nil
}

// githubLatest is a repository's newest release, from where GitHub's
// releases/latest page sends a browser: no API call, so no rate limit.
func githubLatest(repository string) (string, error) {
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Get("https://github.com/" + repository + "/releases/latest")
	if err != nil {
		return "", fmt.Errorf("GitHub can't be reached: %w", err)
	}
	response.Body.Close()
	_, tag, found := strings.Cut(response.Header.Get("Location"), "/releases/tag/")
	if !found || !agentVersionPattern.MatchString(tag) {
		return "", fmt.Errorf("GitHub didn't say %s's newest release (%s)", repository, response.Status)
	}
	return strings.TrimPrefix(tag, "v"), nil
}

// agentOlder says version a is older than b, both "1.2.3".
func agentOlder(a, b string) bool { return olderRelease("v"+a, "v"+b) }

// readAgentVersions reads each agent's version and its newest, at once.
func readAgentVersions() []agentVersion {
	versions := make([]agentVersion, len(agentTools))
	var wait sync.WaitGroup
	for i, tool := range agentTools {
		versions[i] = agentVersion{ID: tool.id, Name: tool.name}
		path := ""
		if tool.installed == nil {
			if path = agentPath(tool.id); path == "" {
				continue
			}
		}
		wait.Add(1)
		go func() {
			defer wait.Done()
			v := &versions[i]
			installed, err := "", error(nil)
			if tool.installed != nil {
				installed = tool.installed()
			} else {
				installed, err = agentInstalledVersion(path)
			}
			switch {
			case err != nil:
				v.Installed, v.Problem = "unknown", err.Error()
			case installed == "":
				return // a tool of its own that isn't on this machine
			default:
				v.Installed = installed
			}
			if newest, err := agentNewest(tool); err != nil {
				v.Problem = err.Error()
			} else {
				v.Newest = newest
				v.Update = installed != "" && agentOlder(installed, newest)
			}
		}()
	}
	wait.Wait()
	return versions
}

// agentVersionsRead reads the versions; tests replace it.
var agentVersionsRead = readAgentVersions

// agentsUpdatedFile is touched by every hi agent update that ran an
// updater: the server reads the versions again after one, also one run
// on the machine and not from the admin page, which kept showing the old
// versions for up to an hour (hi5plejd, 2026-12-09).
func agentsUpdatedFile() string { return filepath.Join(hiShareDir(), "agents-updated") }

// agentsUpdatedSince is whether an update ran after the time.
func agentsUpdatedSince(at time.Time) bool {
	info, err := os.Stat(agentsUpdatedFile())
	return err == nil && info.ModTime().After(at)
}

// agentVersionCache keeps the versions for an hour, for the admin page,
// which asks for them every few seconds.
var agentVersionCache struct {
	mu       sync.Mutex
	versions []agentVersion
	at       time.Time
	reading  bool
}

// cachedAgentVersions are the versions as last read, nil before the first
// read; a read an hour old, or older than the last hi agent update,
// starts a new one, in the background. fresh reads them now.
func cachedAgentVersions(fresh bool) []agentVersion {
	if fresh {
		versions := agentVersionsRead()
		agentVersionCache.mu.Lock()
		agentVersionCache.versions, agentVersionCache.at = versions, time.Now()
		agentVersionCache.mu.Unlock()
		return versions
	}
	agentVersionCache.mu.Lock()
	defer agentVersionCache.mu.Unlock()
	stale := time.Since(agentVersionCache.at) > time.Hour || agentsUpdatedSince(agentVersionCache.at)
	if stale && !agentVersionCache.reading {
		agentVersionCache.reading = true
		read := agentVersionsRead
		go func() {
			versions := read()
			agentVersionCache.mu.Lock()
			agentVersionCache.versions, agentVersionCache.at, agentVersionCache.reading = versions, time.Now(), false
			agentVersionCache.mu.Unlock()
		}()
	}
	return agentVersionCache.versions
}

// ---------------------------------------------------------------------------
// the commands

func agentVersionsCommand(args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("hi agent versions", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	asJSON := flags.Bool("json", false, "print JSON")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return usageError{"usage: hi agent versions [--json]"}
	}
	versions := readAgentVersions()
	if *asJSON {
		return json.NewEncoder(stdout).Encode(versions)
	}
	for _, v := range versions {
		fmt.Fprintln(stdout, agentVersionLine(v))
	}
	return nil
}

// agentVersionLine is "Codex 0.171.0: 0.172.0 is out".
func agentVersionLine(v agentVersion) string {
	switch {
	case v.Installed == "" && v.ID == "hindsight":
		return v.Name + ": not on this machine (an app with a memory brings it)"
	case v.Installed == "":
		return v.Name + ": not installed (hi install " + v.ID + ")"
	case v.Update:
		return v.Name + " " + v.Installed + ": " + v.Newest + " is out"
	case v.Newest != "":
		return v.Name + " " + v.Installed + ": the newest"
	}
	return v.Name + " " + v.Installed + ": the newest version is not known (" + v.Problem + ")"
}

// agentRunUpdate runs an agent's own update; tests replace it.
var agentRunUpdate = func(path string, args []string, stdout io.Writer) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, path, args...)
	command.Stdout, command.Stderr = stdout, stdout
	return command.Run()
}

// agentUpdateCommand is hi agent update: each agent with a newer version,
// updated by its own updater; then the apps and the dev boxes restart on
// them, when asked to.
func agentUpdateCommand(args []string, stdin io.Reader, stdout io.Writer) error {
	flags := flag.NewFlagSet("hi agent update", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	restart := flags.Bool("restart", false, "restart the apps afterwards, without asking")
	noRestart := flags.Bool("no-restart", false, "don't restart the apps; print the command instead")
	dev := flags.Bool("dev", false, "with --restart, restart the dev boxes too")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || *restart && *noRestart {
		return usageError{"usage: hi agent update [--restart [--dev] | --no-restart]"}
	}
	updated, err := agentUpdateAll(stdout)
	if len(updated) == 0 {
		return err
	}
	fmt.Fprintf(stdout, "Updated %s. A running box keeps the version it started with.\n", strings.Join(updated, ", "))
	switch {
	case *restart:
		if restartErr := agentRestartApps(*dev, stdout); err == nil {
			err = restartErr
		}
	case *noRestart || !updateIsTerminal(stdin):
		fmt.Fprintln(stdout, "The apps run the new versions when they restart; to restart them and their dev boxes now:\n  hi agent restart --dev")
	default:
		fmt.Fprint(stdout, "Restart the apps now, so their leads run the new versions? Each lead stops for about 30 seconds. [Y/n] ")
		if answer, _ := readLine(stdin); !agentYes(answer) {
			fmt.Fprintln(stdout, "Not restarted. When you are ready:\n  hi agent restart --dev")
			return err
		}
		fmt.Fprint(stdout, "Restart the dev boxes too? Agents working in them stop; herdr brings their conversations back. [Y/n] ")
		answer, _ := readLine(stdin)
		if restartErr := agentRestartApps(agentYes(answer), stdout); err == nil {
			err = restartErr
		}
	}
	return err
}

func agentYes(answer string) bool {
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "" || answer == "y" || answer == "yes"
}

// agentUpdateAll updates each installed agent that has a newer version, or
// whose newest isn't known: its updater finds out. It goes on past one
// that fails, and says which changed.
func agentUpdateAll(stdout io.Writer) ([]string, error) {
	var updated, failed []string
	for _, v := range readAgentVersions() {
		var tool agentTool
		for _, t := range agentTools {
			if t.id == v.ID {
				tool = t
			}
		}
		path := ""
		if tool.installed == nil {
			path = agentPath(v.ID)
		}
		switch {
		case v.Installed == "" || path == "" && tool.installed == nil:
			continue
		case !v.Update && v.Newest != "" && v.Installed != "unknown":
			fmt.Fprintf(stdout, "%s %s is the newest.\n", v.Name, v.Installed)
			continue
		case tool.apply != nil:
			// A tool of its own moves only to a version it knows.
			if v.Newest == "" {
				fmt.Fprintf(stdout, "%s %s: the newest version is not known (%s).\n", v.Name, v.Installed, v.Problem)
				continue
			}
			fmt.Fprintf(stdout, "Updating %s %s to %s:\n", v.Name, v.Installed, v.Newest)
			if err := tool.apply(v.Newest, stdout); err != nil {
				fmt.Fprintf(stdout, "%s didn't update: %v\n", v.Name, err)
				failed = append(failed, v.Name)
				continue
			}
			os.MkdirAll(hiShareDir(), 0o700)
			if f, err := os.Create(agentsUpdatedFile()); err == nil {
				f.Close()
			}
			fmt.Fprintf(stdout, "%s is now %s.\n", v.Name, v.Newest)
			updated = append(updated, v.Name+" "+v.Newest)
			continue
		}
		if v.Newest != "" {
			fmt.Fprintf(stdout, "Updating %s %s to %s:\n$ %s %s\n", v.Name, v.Installed, v.Newest, v.ID, strings.Join(tool.update, " "))
		} else {
			fmt.Fprintf(stdout, "Updating %s %s:\n$ %s %s\n", v.Name, v.Installed, v.ID, strings.Join(tool.update, " "))
		}
		err := agentRunUpdate(path, tool.update, stdout)
		// Even a failed updater may have changed what is installed.
		os.MkdirAll(hiShareDir(), 0o700)
		if f, err := os.Create(agentsUpdatedFile()); err == nil {
			f.Close()
		}
		if err != nil {
			fmt.Fprintf(stdout, "%s didn't update: %v\n", v.Name, err)
			failed = append(failed, v.Name)
			continue
		}
		now, err := agentInstalledVersion(agentPath(v.ID))
		switch {
		case err != nil:
			// Its updater said it went well: the new version is there.
			fmt.Fprintf(stdout, "%s updated, but its version can't be read now (%v); hi agent versions shows it.\n", v.Name, err)
			updated = append(updated, v.Name)
		case now == v.Installed:
			fmt.Fprintf(stdout, "%s is still %s.\n", v.Name, now)
			if v.Update {
				failed = append(failed, v.Name)
			}
		default:
			fmt.Fprintf(stdout, "%s is now %s.\n", v.Name, now)
			updated = append(updated, v.Name+" "+now)
		}
	}
	if len(updated) == 0 && len(failed) == 0 {
		fmt.Fprintln(stdout, "The agents are up to date.")
	}
	if len(failed) > 0 {
		return updated, fmt.Errorf("%s didn't update; see above", strings.Join(failed, " and "))
	}
	return updated, nil
}

// agentRestartCommand is hi agent restart: the apps' leads, and with --dev
// their dev boxes, start again on the agents installed now.
func agentRestartCommand(args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("hi agent restart", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dev := flags.Bool("dev", false, "restart the dev boxes too")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return usageError{"usage: hi agent restart [--dev]"}
	}
	return agentRestartApps(*dev, stdout)
}

// agentRestartApps restarts each running app, once it isn't releasing or
// taking a snapshot, and with dev each running dev box. One that fails
// doesn't stop the others.
func agentRestartApps(dev bool, stdout io.Writer) error {
	names := adminAppNames()
	var failed []string
	restarted := 0
	for _, name := range names {
		unit := appUnitName(name)
		if state, _ := appSystemctl("is-active", unit); strings.TrimSpace(state) != "active" {
			continue
		}
		pid := 0
		if out, err := appSystemctl("show", "-p", "MainPID", "--value", unit); err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(out))
		}
		if pid > 0 && !appWaitIdle(name, pid, stdout) {
			fmt.Fprintf(stdout, "App %s is still busy, so it isn't restarted. When it is done:\n  hi app up %s\n", name, name)
			failed = append(failed, name)
			continue
		}
		fmt.Fprintf(stdout, "Restarting app %s: its lead stops for about 30 seconds.\n", name)
		if out, err := appSystemctl("restart", unit); err != nil {
			fmt.Fprintf(stdout, "App %s didn't restart: %s\n", name, qFirstLine(strings.TrimSpace(out), err.Error()))
			failed = append(failed, name)
			continue
		}
		restarted++
	}
	if dev {
		if engine, _, err := detectBoxEngine(); err == nil {
			hi, err := appExecutable()
			if err != nil {
				return err
			}
			for _, name := range names {
				if engine.state(appDevContainer(name)) != "running" {
					continue
				}
				config, err := loadApp(name)
				if err != nil {
					continue
				}
				fmt.Fprintf(stdout, "Restarting the dev box of %s: agents working in it stop; herdr brings their conversations back.\n", name)
				stopAppDev(engine, name)
				if err := startAppDev(config, hi, stdout, stdout); err != nil {
					fmt.Fprintf(stdout, "The dev box of %s didn't start: %v\n", name, err)
					failed = append(failed, name+"'s dev box")
					continue
				}
				restarted++
			}
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("%s didn't restart; see above", strings.Join(failed, ", "))
	}
	if restarted == 0 {
		fmt.Fprintln(stdout, "No app runs, so none restarted.")
	} else {
		fmt.Fprintln(stdout, "Done: the apps run the agents installed now.")
	}
	return nil
}
