package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testUseWatcher is a watcher with one team and its advisories, and what
// production's box was seen running.
func testUseWatcher(t *testing.T, advisories []apiAdvisory, running []string) (*appWatcher, *watchApp) {
	t.Helper()
	w := openAppWatcher(t.TempDir())
	team := &watchApp{Team: "payments", Advisories: advisories}
	team.Beat.Processes = &apiWatchProcesses{Checked: time.Now().UTC(), Box: "box-prod", Packages: running}
	w.state.Teams["payments"] = team
	return w, team
}

// An exploited advisory in a package only the build uses opens an
// incident that says so, with no push and no freeze; once a process in
// production's box runs from the package, the app freezes.
func TestAdvisoryBuildOnlyDoesNotFreeze(t *testing.T) {
	vite := apiAdvisory{ID: "GHSA-v1te-0000-0001", Package: "vite", Version: "8.3.4", Ecosystem: "npm", Part: "app", KEV: true, Fixed: []string{"8.3.7"}, Lock: "build"}
	w, team := testUseWatcher(t, []apiAdvisory{vite}, nil)
	// Ask first: the freeze doesn't wait for a patch (app_patch_test.go).
	w.config.Patches = appPatchesAsk
	events := w.advisoryRulesLocked(team, time.Now())
	if len(events) != 1 || events[0].closed {
		t.Fatalf("%+v", events)
	}
	incident := events[0].incident
	if incident.Title != "payments's build uses vite 8.3.4, which has GHSA-v1te-0000-0001, known to be exploited (CISA KEV); production doesn't run it" || incident.Push || !incident.Tell {
		t.Fatalf("%+v", incident)
	}
	if !strings.Contains(incident.Detail, "Only the app's build uses it") || !strings.Contains(incident.Detail, "hi didn't freeze the app") {
		t.Fatal(incident.Detail)
	}
	if team.Want != nil || team.Advisories[0].Use != "build" {
		t.Fatalf("%+v %+v", team.Want, team.Advisories[0])
	}
	// What it decided is kept: a restart of the watcher doesn't forget a
	// package only built the app.
	var saved []apiAdvisory
	readJSONFile(w.advisoriesPath("payments"), &saved)
	if len(saved) != 1 || saved[0].Use != "build" {
		t.Fatalf("%+v", saved)
	}

	// Nothing changes while the box runs nothing from it.
	if events := w.advisoryRulesLocked(team, time.Now()); len(events) != 0 || team.Want != nil {
		t.Fatalf("%+v %+v", events, team.Want)
	}
	// A server from the package starts in production's box: frozen.
	team.Beat.Processes.Packages = []string{"vite"}
	w.advisoryRulesLocked(team, time.Now())
	if team.Want == nil || team.Want.Action != "freeze" || team.Want.By != "watch" ||
		team.Want.Because != "a process in production's box now runs from vite 8.3.4, which has GHSA-v1te-0000-0001, known to be exploited (CISA KEV); until now only the app's build used it" {
		t.Fatalf("%+v", team.Want)
	}
	if team.Advisories[0].Use != "live" {
		t.Fatalf("%+v", team.Advisories[0])
	}
	// Once: an admin's unfreeze isn't undone while it stays so.
	team.WantDone = true
	want := *team.Want
	w.advisoryRulesLocked(team, time.Now())
	if *team.Want != want {
		t.Fatalf("%+v", team.Want)
	}
}

// What production runs, malware, and a package hi can't place freeze as
// before; an owner's choice of no automatic freeze holds.
func TestAdvisoryUseFreezes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		advisory apiAdvisory
		running  []string
		off      bool
		freeze   string
	}{
		{"live", apiAdvisory{ID: "GHSA-r3ac-t000-0001", Package: "react", Version: "19.3.0", Ecosystem: "npm", Part: "app", KEV: true, Lock: "live"}, nil, false,
			"production runs react 19.3.0, which has GHSA-r3ac-t000-0001, known to be exploited (CISA KEV)"},
		{"unknown", apiAdvisory{ID: "GHSA-r3ac-t000-0001", Package: "react", Version: "19.3.0", Ecosystem: "npm", Part: "app", KEV: true}, nil, false,
			"production runs react 19.3.0, which has GHSA-r3ac-t000-0001, known to be exploited (CISA KEV)"},
		{"build but running", apiAdvisory{ID: "GHSA-v1te-0000-0001", Package: "vite", Version: "8.3.4", Ecosystem: "npm", Part: "app", KEV: true, Lock: "build"}, []string{"vite"}, false,
			"production runs vite 8.3.4, which has GHSA-v1te-0000-0001, known to be exploited (CISA KEV)"},
		{"malware at build", apiAdvisory{ID: "MAL-2026-1234", Package: "evil-colors", Version: "1.0.1", Ecosystem: "npm", Part: "app", Malicious: true, Lock: "build"}, nil, false,
			"production runs evil-colors 1.0.1, which has MAL-2026-1234, known to be malicious (malware)"},
		{"off", apiAdvisory{ID: "GHSA-r3ac-t000-0001", Package: "react", Version: "19.3.0", Ecosystem: "npm", Part: "app", KEV: true, Lock: "live"}, nil, true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, team := testUseWatcher(t, []apiAdvisory{tc.advisory}, tc.running)
			if tc.off {
				w.config.AutoFreeze = "off"
			}
			events := w.advisoryRulesLocked(team, time.Now())
			if len(events) != 1 || !events[0].incident.Push || !strings.Contains(events[0].incident.Title, "'s production runs ") {
				t.Fatalf("%+v", events)
			}
			if tc.advisory.Malicious && !strings.Contains(events[0].incident.Detail, "is malware. Its code ran when it was installed") {
				t.Fatal(events[0].incident.Detail)
			}
			switch {
			case tc.freeze == "" && team.Want != nil:
				t.Fatalf("%+v", team.Want)
			case tc.freeze != "" && (team.Want == nil || team.Want.Because != tc.freeze):
				t.Fatalf("%+v", team.Want)
			}
		})
	}
}

// What production's box runs is only gone by while hi looked lately: a
// package known to build the app stays so without a look, a new one is
// unknown until hi looks.
func TestAdvisoryUseWithoutALook(t *testing.T) {
	now := time.Now()
	old := &apiWatchProcesses{Checked: now.Add(-time.Hour)}
	build := apiAdvisory{Package: "vite", Ecosystem: "npm", Part: "app", Lock: "build"}
	for _, tc := range []struct {
		prev      string
		processes *apiWatchProcesses
		want      string
	}{
		{"build", old, "build"},
		{"", old, ""},
		{"", nil, ""},
		{"", &apiWatchProcesses{Checked: now}, "build"},
		{"build", &apiWatchProcesses{Checked: now, Packages: []string{"vite"}}, "live"},
	} {
		if got := advisoryUse(build, tc.prev, tc.processes, now); got != tc.want {
			t.Errorf("prev %q, %+v: %q, want %q", tc.prev, tc.processes, got, tc.want)
		}
	}
	if got := advisoryUse(apiAdvisory{Package: "openssl", Part: "image:base", Lock: "build"}, "", &apiWatchProcesses{Checked: now}, now); got != "" {
		t.Fatal(got)
	}
}

// A process's package is read from its command line, a .bin link
// followed in the app's folder; one that just started (a build) isn't
// counted.
func TestAppProcessPackages(t *testing.T) {
	app := t.TempDir()
	os.MkdirAll(filepath.Join(app, "node_modules", ".bin"), 0o755)
	os.Symlink("../@remix-run/serve/dist/cli.js", filepath.Join(app, "node_modules", ".bin", "remix-serve"))
	processes := []appBoxProcess{
		{2 * time.Hour, "/bin/sh -c NODE_ENV=production bun src/server.ts"},
		{2 * time.Hour, "node /app/node_modules/.bin/remix-serve ./build/index.js"},
		{3 * time.Hour, "node --require=/app/node_modules/dotenv/config.js /app/node_modules/.pnpm/next@15.0.0/node_modules/next/dist/bin/next start"},
		{time.Hour, "node node_modules/.bin/vite preview --host"},
		{time.Hour, "node /app/node_modules/@scope/tool/bin.js"},
		{time.Minute, "node /app/node_modules/esbuild/bin/esbuild --bundle"},
		{time.Hour, "node /app/node_modules/.vite/deps/x.js"},
	}
	if got := strings.Join(appProcessPackages(processes, app), " "); got != "@remix-run/serve @scope/tool dotenv next vite" {
		t.Fatal(got)
	}
	// A path outside the app's folder isn't followed.
	if host := appBoxHostPath("../../etc/node_modules/.bin/x", app); host != "" {
		t.Fatal(host)
	}
}

// The heartbeat says what production's box runs from, looks again every
// few minutes, and at once in a new box; it says nothing where hi can't
// look.
func TestAppHeartbeatProcesses(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	now := time.Now()
	os.MkdirAll(filepath.Join(appDir("payments"), "run"), 0o700)
	saveAppSlot("payments", appPreview{Slot: appSlotProduction, Container: "box-prod", App: t.TempDir()})
	probe := (&appTestProbe{states: map[string]string{"box-prod": "running"}}).probe()
	looks := 0
	probe.processes = func(container string) ([]appBoxProcess, error) {
		looks++
		return []appBoxProcess{{time.Hour, "node /app/node_modules/vite/bin/vite.js --host"}}, nil
	}
	var state appWatchState
	beat := b.heartbeat(&state, probe, now)
	if beat.Processes == nil || strings.Join(beat.Processes.Packages, " ") != "vite" || beat.Processes.Box != "box-prod" || looks != 1 {
		t.Fatalf("%+v %d", beat.Processes, looks)
	}
	b.heartbeat(&state, probe, now.Add(time.Minute))
	if looks != 1 {
		t.Fatal(looks)
	}
	saveAppSlot("payments", appPreview{Slot: appSlotProduction, Container: "box-prod-2", App: t.TempDir()})
	probe.state = func(string) string { return "running" }
	if beat := b.heartbeat(&state, probe, now.Add(2*time.Minute)); looks != 2 || beat.Processes.Box != "box-prod-2" {
		t.Fatalf("%+v %d", beat.Processes, looks)
	}
	probe.processes = nil
	if beat := b.heartbeat(&appWatchState{}, probe, now); beat.Processes != nil {
		t.Fatalf("%+v", beat.Processes)
	}
}

// From the lockfile to the incident: production's bill says vite only
// builds the app, so its exploited advisory opens an incident that says
// so, and the app isn't frozen.
func TestWatchBuildOnlyFromTheLockfile(t *testing.T) {
	fake := &fakeAdvisories{vulns: map[string]osvRecord{
		"npm vite 8.3.4": testOSVRecord("GHSA-v1te-0000-0001", "npm", "vite", "8.3.7", "CVE-2026-5555", "HIGH", "2026-12-17T00:00:00Z"),
	}, kev: []string{"CVE-2026-5555"}, epss: map[string]string{}}
	fake.start(t)
	setupAppTest(t)
	b := newAppTestBroker(t)
	appTestWakes(b.appBroker)
	channel := &fakeAppChannel{}
	b.channel = channel
	savedMachine, savedTools := appWatchMachine, appBomTools
	t.Cleanup(func() { appWatchMachine, appBomTools = savedMachine, savedTools })
	probe := (&appTestProbe{states: map[string]string{"box-prod": "running"}, disk: 0.3}).probe()
	probe.processes = func(string) ([]appBoxProcess, error) {
		return []appBoxProcess{{time.Hour, "node /app/server.js"}}, nil
	}
	appWatchMachine = probe
	appBomTools = appTestBomTools()
	os.MkdirAll(filepath.Join(appDir("payments"), "run"), 0o700)
	saveAppSlot("payments", appPreview{Slot: appSlotProduction, Container: "box-prod", App: t.TempDir()})
	os.WriteFile(filepath.Join(b.repo, "bun.lock"), []byte(`{"lockfileVersion": 1, "workspaces": {"": {"name": "payments", "dependencies": {"react": "^19"}, "devDependencies": {"vite": "^8"}}},
		"packages": {"react": ["react@19.3.0", "", {}, "sha512-a"], "vite": ["vite@8.3.4", "", {}, "sha512-b"]}}`), 0o644)
	exec.Command("git", "-C", b.repo, "add", "-A").Run()
	exec.Command("git", "-C", b.repo, "commit", "-q", "-m", "lockfile").Run()
	saveAppVersions("payments", appVersions{Production: 2, Releases: []appRelease{{Version: 2, Commit: boxGit(b.repo, "rev-parse", "HEAD")}}})

	if _, err := b.sendHeartbeat(); err != nil {
		t.Fatal(err)
	}
	w := appLocalWatcher("payments")
	appTestEventually(t, "never matched", func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		team := w.state.Teams["payments"]
		return team != nil && !team.Matched.IsZero() && !w.matching.Load()
	})
	b.sendHeartbeat()
	if stop := loadAppWatchStop("payments"); stop.Frozen {
		t.Fatalf("%+v", stop)
	}
	var vite *appIncident
	for _, incident := range loadAppIncidents("payments") {
		if strings.Contains(incident.Title, "vite") {
			vite = &incident
		}
	}
	if vite == nil || !strings.Contains(vite.Title, "payments's build uses vite 8.3.4, which has GHSA-v1te-0000-0001") {
		t.Fatalf("%+v", loadAppIncidents("payments"))
	}
	if strings.Contains(strings.Join(channel.calls, "\n"), "this one needs you") {
		t.Fatal(channel.calls)
	}
	var out strings.Builder
	appAdvisoriesCommand([]string{"payments"}, &out)
	if !strings.Contains(out.String(), "EXPLOITED GHSA-v1te-0000-0001 vite 8.3.4 (app, only the build uses it), fixed in 8.3.7") {
		t.Fatal(out.String())
	}
}
