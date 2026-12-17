package cli

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// The watcher's side of security patches (the spec's part 5): the freeze
// for an exploited advisory waits for its patch, and hi ends a freeze of
// its own once production has the fix.

// watchAdvisoryFreeze is the freeze the watcher asked for an exploited
// advisory: the one hi may end itself.
type watchAdvisoryFreeze struct {
	Rule string    `json:"rule"`
	ID   string    `json:"id"` // the request's, which the app reports as done
	At   time.Time `json:"at"`
}

// appPatchFirstGrace is how long after the window a released patch may
// take to be matched before the freeze comes anyway.
const appPatchFirstGrace = 30 * time.Minute

// patchesLocked are the app's security patches, from patches.json beside
// the watcher's folder; none for a watcher kept in memory.
func (w *appWatcher) patchesLocked() []appPatch {
	if w.dir == "" {
		return nil
	}
	var file appPatchesFile
	readJSONFile(filepath.Join(filepath.Dir(w.dir), "patches.json"), &file)
	return file.Patches
}

// patchOf is the latest patch for the advisory's package and version.
func (w *appWatcher) patchOf(advisory apiAdvisory) (appPatch, bool) {
	patches := w.patchesLocked()
	for i := len(patches) - 1; i >= 0; i-- {
		if patches[i].Package == advisory.Package && patches[i].From == advisory.Version {
			return patches[i], true
		}
	}
	return appPatch{}, false
}

// patchable says hi makes a security patch for the advisory: one known to
// be exploited in the app's own npm packages, with a fixed version in its
// major version, while security patches are on.
func (w *appWatcher) patchable(advisory apiAdvisory) bool {
	return w.config.patching() != appPatchesOff && advisory.Part == "app" && advisory.Ecosystem == "npm" &&
		advisory.KEV && !advisory.Malicious && advisory.Ignored == "" && appPatchTarget(advisory.Version, advisory.Fixed) != ""
}

// patchFirstLocked says the freeze for the advisory may wait for its
// patch: security patches on their own, a window, a patch hi can make
// that hasn't stopped, and an app that isn't frozen already.
func (w *appWatcher) patchFirstLocked(team *watchApp, advisory apiAdvisory) bool {
	if !w.patchable(advisory) || w.config.patching() != appPatchesOn || w.config.patchFirst() == 0 || team.Beat.Stop.Frozen {
		return false
	}
	patch, ok := w.patchOf(advisory)
	return !ok || (patch.Status != appPatchFailed && patch.Status != appPatchNone)
}

// patchLine is what the incident says of the patch: what hi does, and when
// the app freezes if the patch isn't out. frozen is an app the advisory
// freezes at once, whose dev box reaches no package registry.
func (w *appWatcher) patchLine(advisory apiAdvisory, until time.Time, frozen bool) string {
	if !w.patchable(advisory) {
		return ""
	}
	text := fmt.Sprintf("hi makes a security patch: %s %s → %s, from production's code, not dev's, checked by hi.", advisory.Package, advisory.Version, appPatchTarget(advisory.Version, advisory.Fixed))
	if frozen {
		text = fmt.Sprintf("Once an admin unfreezes the app, hi makes a security patch: %s %s → %s, from production's code, not dev's, checked by hi.", advisory.Package, advisory.Version, appPatchTarget(advisory.Version, advisory.Fixed))
	}
	switch {
	case w.config.patching() == appPatchesAsk:
		return text + " An owner releases it: Release patch, in Incidents on the dev page."
	case !until.IsZero():
		return text + fmt.Sprintf(" hi releases it when its checks pass. The app freezes at %s unless the patch is in production by then.", until.UTC().Format("15:04 MST"))
	}
	return text + " hi releases it when its checks pass."
}

// patchFirstDueLocked says why a freeze that waits for its patch comes
// now, or "" while it still waits.
func (w *appWatcher) patchFirstDueLocked(team *watchApp, advisory apiAdvisory, until, now time.Time) string {
	if w.config.patching() != appPatchesOn || w.config.patchFirst() == 0 {
		return "security patches no longer release on their own"
	}
	patch, ok := w.patchOf(advisory)
	switch {
	case ok && (patch.Status == appPatchFailed || patch.Status == appPatchNone):
		return "its security patch stopped: " + firstNonEmpty(patch.Failed, "no fixed version in its major version")
	case ok && patch.Status == appPatchReleased:
		// Released: the watcher's next match closes the incident.
		if now.Before(until.Add(appPatchFirstGrace)) {
			return ""
		}
		return fmt.Sprintf("its security patch was released as v%d, but production still has %s %s", patch.Release, advisory.Package, advisory.Version)
	case !now.Before(until):
		return "its security patch wasn't in production within " + formatDuration(w.config.patchFirst())
	}
	return ""
}

// freezeForAdvisoryLocked asks the app to freeze for an advisory, and
// keeps which freeze it was, for hi to end itself.
func (w *appWatcher) freezeForAdvisoryLocked(team *watchApp, rule, reason string, now time.Time) {
	do := w.wantLocked(team, "freeze", "watch", reason, now)
	team.AdvisoryFreeze = &watchAdvisoryFreeze{Rule: rule, ID: do.ID, At: now.UTC()}
}

// unfreezeForFixLocked ends the watcher's own freeze for an advisory whose
// incident closed: when the freeze is still that one, production no
// longer has the advisory (it wasn't ignored), no other incident opened
// for the app since, and no other exploited advisory in production's
// packages is open. It returns what the incident's close says, or "".
func (w *appWatcher) unfreezeForFixLocked(team *watchApp, rule string, now time.Time) string {
	freeze := team.AdvisoryFreeze
	if freeze == nil || freeze.Rule != rule {
		return ""
	}
	team.AdvisoryFreeze = nil
	if !team.Beat.Stop.Frozen || team.Beat.Stop.Done != freeze.ID {
		return "" // not hi's freeze any more: an admin's, or none
	}
	for _, advisory := range team.Advisories {
		if advisoryRule(advisory.ID, advisory) == rule {
			return " The app stays frozen: an owner said the advisory doesn't apply, which isn't a fix. An admin unfreezes it."
		}
	}
	for _, incident := range w.state.Incidents {
		if incident.Team == team.Team && incident.Rule != rule && incident.Opened.After(freeze.At) {
			return fmt.Sprintf(" The app stays frozen: %s opened since hi froze it (%s). An admin unfreezes it.", incident.ID, incident.Title)
		}
	}
	for _, advisory := range team.Advisories {
		other := advisoryRule(advisory.ID, advisory)
		if _, open := team.Open[other]; open && other != rule && advisory.Part == "app" && advisory.tier() == "kev" && (advisory.Use != "build" || advisory.Malicious) {
			return fmt.Sprintf(" The app stays frozen for %s in %s %s.", advisory.ID, advisory.Package, advisory.Version)
		}
	}
	advisoryID, pkg, _ := strings.Cut(strings.TrimPrefix(rule, "advisory:"), ":")
	w.wantLocked(team, "unfreeze", "watch", fmt.Sprintf("production no longer has the %s package with %s, which hi froze the app for", pkg, advisoryID), now)
	return " hi ended its own freeze for it."
}
