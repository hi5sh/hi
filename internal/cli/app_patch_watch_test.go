package cli

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testPatchWatcher is a watcher with production running react 19.0.0,
// which has an exploited advisory fixed in 19.0.1, and patches.json beside
// it.
func testPatchWatcher(t *testing.T) (*appWatcher, *watchApp, apiAdvisory) {
	t.Helper()
	react := apiAdvisory{ID: "GHSA-r3ac-t000-0001", Package: "react", Version: "19.0.0", Ecosystem: "npm", Part: "app", KEV: true, Fixed: []string{"19.0.1"}, Lock: "live"}
	w, team := testUseWatcher(t, []apiAdvisory{react}, []string{"react"})
	return w, team, react
}

func testSavePatches(t *testing.T, w *appWatcher, patches ...appPatch) {
	t.Helper()
	if err := writeJSONFile(filepath.Join(filepath.Dir(w.dir), "patches.json"), appPatchesFile{Patches: patches}, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Patch first: the freeze waits 60 minutes for the patch, and doesn't
// come once it is out.
func TestAdvisoryPatchFirst(t *testing.T) {
	w, team, react := testPatchWatcher(t)
	rule := advisoryRule(react.ID, react)
	start := time.Now()
	events := w.advisoryRulesLocked(team, start)
	if len(events) != 1 || team.Want != nil {
		t.Fatalf("froze at once: %+v %+v", events, team.Want)
	}
	incident := events[0].incident
	if !incident.Push || !strings.Contains(incident.Detail, "hi makes a security patch: react 19.0.0 → 19.0.1") ||
		!strings.Contains(incident.Detail, "The app freezes at "+start.Add(time.Hour).UTC().Format("15:04 MST")) || strings.Contains(incident.Detail, "The lead proposes") {
		t.Fatalf("%+v", incident)
	}
	if until := team.PatchFirst[rule]; !until.Equal(start.Add(time.Hour)) {
		t.Fatal(until)
	}
	// Within the window: no freeze; at its end: the freeze.
	w.advisoryRulesLocked(team, start.Add(59*time.Minute))
	if team.Want != nil {
		t.Fatal("froze within the window")
	}
	w.advisoryRulesLocked(team, start.Add(61*time.Minute))
	if team.Want == nil || team.Want.Action != "freeze" || !strings.Contains(team.Want.Because, "its security patch wasn't in production within") || team.AdvisoryFreeze == nil || team.AdvisoryFreeze.Rule != rule {
		t.Fatalf("%+v %+v", team.Want, team.AdvisoryFreeze)
	}

	// The patch out in time: the incident closes, and no freeze comes.
	w, team, react = testPatchWatcher(t)
	w.advisoryRulesLocked(team, start)
	testSavePatches(t, w, appPatch{ID: "p-1", Package: "react", From: "19.0.0", To: "19.0.1", Status: appPatchReleased, Release: 3})
	w.advisoryRulesLocked(team, start.Add(70*time.Minute))
	if team.Want != nil {
		t.Fatal("froze with the patch released")
	}
	team.Advisories = nil
	events = w.advisoryRulesLocked(team, start.Add(75*time.Minute))
	if len(events) != 1 || !events[0].closed || team.Want != nil || len(team.PatchFirst) != 0 {
		t.Fatalf("%+v %+v %+v", events, team.Want, team.PatchFirst)
	}

	// A patch that stopped: the freeze at once.
	w, team, _ = testPatchWatcher(t)
	w.advisoryRulesLocked(team, start)
	testSavePatches(t, w, appPatch{ID: "p-1", Package: "react", From: "19.0.0", To: "19.0.1", Status: appPatchFailed, Failed: "The app's tests pass: make test failed"})
	w.advisoryRulesLocked(team, start.Add(time.Minute))
	if team.Want == nil || !strings.Contains(team.Want.Because, "its security patch stopped: The app's tests pass") {
		t.Fatalf("%+v", team.Want)
	}

	// Freezes at once: Ask first, no window, no fixed version in the
	// major version, and an app frozen already.
	for name, setup := range map[string]func(*appWatcher, *watchApp){
		"ask first": func(w *appWatcher, _ *watchApp) { w.config.Patches = appPatchesAsk },
		"no window": func(w *appWatcher, _ *watchApp) { w.config.PatchFirst = "off" },
		"no fix in the major version": func(_ *appWatcher, team *watchApp) {
			team.Advisories[0].Fixed = []string{"20.0.0"}
		},
	} {
		w, team, _ := testPatchWatcher(t)
		setup(w, team)
		w.advisoryRulesLocked(team, start)
		if team.Want == nil || team.Want.Action != "freeze" || len(team.PatchFirst) != 0 {
			t.Errorf("%s: %+v", name, team.Want)
		}
	}
	// With Ask first, the incident says the patch waits for an admin's
	// unfreeze: the frozen dev box reaches no package registry.
	w, team, _ = testPatchWatcher(t)
	w.config.Patches = appPatchesAsk
	if events := w.advisoryRulesLocked(team, start); !strings.Contains(events[0].incident.Detail, "Once an admin unfreezes the app, hi makes a security patch") ||
		!strings.Contains(events[0].incident.Detail, "An owner releases it") {
		t.Fatal(events[0].incident.Detail)
	}
}

// hi ends its own freeze for an advisory once production has the fix: only
// that freeze, only after the fix, and not after another incident.
func TestAdvisoryUnfreezeAfterFix(t *testing.T) {
	start := time.Now()
	frozen := func(t *testing.T) (*appWatcher, *watchApp) {
		w, team, _ := testPatchWatcher(t)
		w.config.PatchFirst = "off"
		w.advisoryRulesLocked(team, start)
		if team.Want == nil || team.AdvisoryFreeze == nil {
			t.Fatal("didn't freeze")
		}
		// The app froze, as the watcher asked.
		team.WantDone = true
		team.Beat.Stop = apiWatchStop{Frozen: true, Done: team.Want.ID}
		return w, team
	}

	w, team := frozen(t)
	team.Advisories = nil // the release with the fix, matched
	events := w.advisoryRulesLocked(team, start.Add(time.Hour))
	if len(events) != 1 || !events[0].closed || !strings.Contains(events[0].incident.Cleared, "hi ended its own freeze for it") {
		t.Fatalf("%+v", events)
	}
	if team.Want == nil || team.Want.Action != "unfreeze" || team.Want.By != "watch" || !strings.Contains(team.Want.Because, "production no longer has the react package with GHSA-r3ac-t000-0001") || team.AdvisoryFreeze != nil {
		t.Fatalf("%+v", team.Want)
	}

	// An admin's freeze since: not hi's to end.
	w, team = frozen(t)
	team.Beat.Stop.Done = "s-99"
	team.Advisories = nil
	w.advisoryRulesLocked(team, start.Add(time.Hour))
	if team.Want.Action != "freeze" {
		t.Fatal("ended an admin's freeze")
	}

	// Another incident opened since the freeze.
	w, team = frozen(t)
	w.state.Incidents["w-9"] = &watchIncident{ID: "w-9", Team: "payments", Rule: "net:paste", Title: "a burst of sends to a paste site", Opened: start.Add(time.Minute)}
	team.Advisories = nil
	events = w.advisoryRulesLocked(team, start.Add(time.Hour))
	if team.Want.Action != "freeze" || !strings.Contains(events[0].incident.Cleared, "The app stays frozen: w-9 opened since") {
		t.Fatalf("%+v %+v", team.Want, events)
	}

	// An owner's ignore isn't a fix.
	w, team = frozen(t)
	team.Advisories[0].Ignored = "we never render untrusted HTML"
	events = w.advisoryRulesLocked(team, start.Add(time.Hour))
	if team.Want.Action != "freeze" || !strings.Contains(events[0].incident.Cleared, "which isn't a fix") {
		t.Fatalf("%+v %+v", team.Want, events)
	}
}

// The ops channels hear when hi ends its own freeze, the server's too.
func TestAppUnfreezeByWatchTold(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	channel := &fakeAppChannel{}
	b.channel = channel
	if err := b.carryOut(apiWatchDo{ID: "s-1", Action: "freeze", By: "watch", Because: "production runs react 19.0.0"}); err != nil {
		t.Fatal(err)
	}
	if err := b.carryOut(apiWatchDo{ID: "s-2", Action: "unfreeze", By: "watch", Because: "production no longer has the react package with GHSA-r3ac-t000-0001, which hi froze the app for"}); err != nil {
		t.Fatal(err)
	}
	if loadAppWatchStop("payments").Frozen {
		t.Fatal("still frozen")
	}
	calls := strings.Join(channel.calls, "\n")
	if !strings.Contains(calls, "hi ended its own freeze of the app") || !strings.Contains(calls, "hi app freeze payments --why") {
		t.Fatal(calls)
	}
}
