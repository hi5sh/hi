package cli

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A security patch: the update of one of the app's npm packages to a
// fixed version, made from production's commit in a workspace of the dev
// box, checked by hi, and released as production plus the update when an
// owner says yes (docs/specs/approved/hi_app_security_patch.md, parts 2
// to 4).

const (
	appPatchStarted  = "started"  // the agent works on it
	appPatchChecking = "checking" // hi dev patch ship: hi's checks run
	appPatchFailed   = "failed"   // a check failed; a task is filed
	appPatchReady    = "ready"    // the checks passed: on Stage, waiting for a yes
	appPatchReleased = "released"
	// appPatchStale is one production moved away from before its release.
	appPatchStale = "stale"
	// appPatchFixed is one whose fix production got another way: a
	// release of dev with the same update, say.
	appPatchFixed = "fixed"
	// appPatchNone is an advisory with no fixed version in the package's
	// major version: no patch, said once in the incident.
	appPatchNone = "none"
)

// appPatch is one security patch, in patches.json in the app's folder.
type appPatch struct {
	ID      string `json:"id"` // p-1, p-2, ...
	Package string `json:"package"`
	From    string `json:"from"`         // the version production runs
	To      string `json:"to,omitempty"` // the version the patch brings
	// Advisories are the advisories the version fixes; a second one fixed
	// by the same version joins the patch.
	Advisories []string `json:"advisories"`
	KEV        bool     `json:"kev,omitempty"`
	// Severity is the worst of the advisories' for a daily patch, one
	// not known to be exploited.
	Severity string `json:"severity,omitempty"`
	// Incident is the app's incident for the first advisory, if open.
	Incident string `json:"incident,omitempty"`
	// Base is production's commit the patch starts from, and BaseVersion
	// the release it was.
	Base        string `json:"base"`
	BaseVersion int    `json:"base_version"`
	Branch      string `json:"branch,omitempty"`
	Workspace   string `json:"workspace,omitempty"`
	Agent       string `json:"agent,omitempty"`
	Status      string `json:"status"`
	// Head is the commit hi checked, the one a release puts in production.
	Head   string          `json:"head,omitempty"`
	Checks []appPatchCheck `json:"checks,omitempty"`
	// Failed says why the patch stopped, and Ticket is the task filed then.
	Failed     string    `json:"failed,omitempty"`
	Ticket     int       `json:"ticket,omitempty"`
	Started    time.Time `json:"started"`
	Shipped    time.Time `json:"shipped,omitzero"`
	Checked    time.Time `json:"checked,omitzero"`
	Release    int       `json:"release,omitempty"`
	ReleasedBy string    `json:"released_by,omitempty"`
	Released   time.Time `json:"released,omitzero"`
}

// appPatchCheck is one of hi's checks of a patch.
type appPatchCheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// title is the patch as the release lists it: "Security update: vite
// 8.3.4 → 8.3.7 (GHSA-…)".
func (p appPatch) title() string {
	return fmt.Sprintf("Security update: %s %s → %s (%s)", p.Package, p.From, p.To, strings.Join(p.Advisories, ", "))
}

// active says the patch still works its way: its agent, or hi's checks.
func (p appPatch) active() bool {
	return p.Status == appPatchStarted || p.Status == appPatchChecking
}

type appPatchesFile struct {
	Next    int        `json:"next"`
	Patches []appPatch `json:"patches"`
	// Daily is when the last daily patch, for an advisory that isn't
	// known to be exploited, started.
	Daily time.Time `json:"daily,omitzero"`
}

// appPatchDailyEvery is how often a patch for an advisory that isn't
// known to be exploited starts: one a day, each waiting for a yes.
const appPatchDailyEvery = 24 * time.Hour

var appPatchesMu sync.Mutex

func appPatchesPath(team string) string { return filepath.Join(appDir(team), "patches.json") }

func loadAppPatches(team string) appPatchesFile {
	var file appPatchesFile
	readJSONFile(appPatchesPath(team), &file)
	return file
}

func saveAppPatches(team string, file appPatchesFile) error {
	return writeJSONFile(appPatchesPath(team), file, 0o600)
}

// updateAppPatch changes one patch under the lock, and returns it.
func updateAppPatch(team, id string, change func(*appPatch)) (appPatch, bool) {
	appPatchesMu.Lock()
	defer appPatchesMu.Unlock()
	file := loadAppPatches(team)
	for i := range file.Patches {
		if file.Patches[i].ID == id {
			change(&file.Patches[i])
			saveAppPatches(team, file)
			return file.Patches[i], true
		}
	}
	return appPatch{}, false
}

func appFindPatch(team string, match func(appPatch) bool) (appPatch, bool) {
	file := loadAppPatches(team)
	for i := len(file.Patches) - 1; i >= 0; i-- {
		if match(file.Patches[i]) {
			return file.Patches[i], true
		}
	}
	return appPatch{}, false
}

// ---------------------------------------------------------------------------
// the setting

const (
	// appPatchesOn, the default: a patch for an exploited advisory is
	// released when it passes hi's checks, and the freeze waits for it.
	appPatchesOn  = "on"
	appPatchesAsk = "ask" // a patch is made and checked; an owner releases it
	appPatchesOff = "off" // no patch: a task for people, as before
)

// appPatchFirstDefault is how long the freeze for an exploited advisory
// waits for its patch, with security patches on their own.
const appPatchFirstDefault = 60 * time.Minute

// patching is the app's Security patches setting: on, ask, or off.
func (c watchConfig) patching() string {
	switch c.Patches {
	case appPatchesAsk, appPatchesOff:
		return c.Patches
	}
	return appPatchesOn
}

// patchFirst is how long the freeze waits for a patch; 0 is not at all.
func (c watchConfig) patchFirst() time.Duration {
	switch c.PatchFirst {
	case "":
		return appPatchFirstDefault
	case "off":
		return 0
	}
	window, err := time.ParseDuration(c.PatchFirst)
	if err != nil || window <= 0 {
		return appPatchFirstDefault
	}
	return window
}

// appParsePatchFirst checks hi app watch --patch-first's value: off, or
// a duration from 5 minutes to 4 hours.
func appParsePatchFirst(value string) (string, error) {
	if value == "off" {
		return value, nil
	}
	window, err := time.ParseDuration(value)
	if err != nil || window < 5*time.Minute || window > 4*time.Hour {
		return "", fmt.Errorf("--patch-first is off, or a time from 5m to 4h, such as 60m; not %q", value)
	}
	if window == appPatchFirstDefault {
		return "", nil
	}
	return value, nil
}

func appWatchConfigOf(team string) watchConfig {
	var config watchConfig
	readJSONFile(filepath.Join(appDir(team), "watch", "config.json"), &config)
	return config
}

// appPatchSetting is the app's Security patches setting, in the watcher's
// config.json beside auto-freeze: on (the default), ask, or off.
func appPatchSetting(team string) string { return appWatchConfigOf(team).patching() }

// ---------------------------------------------------------------------------
// versions

var appSemverPattern = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)

type appSemver struct {
	n   [3]int
	pre string
}

func appParseSemver(v string) (appSemver, bool) {
	m := appSemverPattern.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return appSemver{}, false
	}
	var s appSemver
	for i := range 3 {
		s.n[i], _ = strconv.Atoi(m[i+1])
	}
	s.pre = m[4]
	return s, true
}

// appSemverCompare orders two versions; a prerelease comes before its
// release. Versions hi can't read are equal.
func appSemverCompare(a, b string) int {
	x, okA := appParseSemver(a)
	y, okB := appParseSemver(b)
	if !okA || !okB {
		return 0
	}
	for i := range 3 {
		if x.n[i] != y.n[i] {
			if x.n[i] < y.n[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case x.pre == y.pre:
		return 0
	case x.pre == "":
		return 1
	case y.pre == "":
		return -1
	case x.pre < y.pre:
		return -1
	}
	return 1
}

// appSameLine says two versions are in the same line of compatible
// versions: the same major version, and for 0.x the same minor too,
// whose minor versions break as major ones do.
func appSameLine(a, b string) bool {
	x, okA := appParseSemver(a)
	y, okB := appParseSemver(b)
	if !okA || !okB || x.n[0] != y.n[0] {
		return false
	}
	return x.n[0] != 0 || x.n[1] == y.n[1]
}

// appPatchTarget is the lowest fixed version in from's line, later than
// from, or "" when there is none. A prerelease is only taken from one.
func appPatchTarget(from string, fixed []string) string {
	current, ok := appParseSemver(from)
	if !ok {
		return ""
	}
	best := ""
	for _, version := range fixed {
		parsed, ok := appParseSemver(version)
		if !ok || !appSameLine(from, version) || appSemverCompare(version, from) <= 0 || (parsed.pre != "" && current.pre == "") {
			continue
		}
		if best == "" || appSemverCompare(version, best) < 0 {
			best = version
		}
	}
	return best
}

// ---------------------------------------------------------------------------
// what to patch

// appPatchPlan is a patch the advisories call for: one per package and
// version production runs.
type appPatchPlan struct {
	Package, From, To string
	Advisories        []apiAdvisory
	KEV               bool
	Severity          string
}

// appPatchPlans are the patches production's advisories call for: those
// known to be exploited (CISA KEV) in the app's own npm packages, not
// malware (no version of it is fixed) and not one an owner said doesn't
// apply. To is the version that fixes them all, "" when one has no fixed
// version in the package's line.
func appPatchPlans(advisories []apiAdvisory) []appPatchPlan { return appPatchGroups(advisories, true) }

// appPatchGroups groups the app's own npm advisories, those known to be
// exploited or the others, by package and version, with the version that
// fixes them all.
func appPatchGroups(advisories []apiAdvisory, kev bool) []appPatchPlan {
	plans := map[string]*appPatchPlan{}
	for _, advisory := range advisories {
		if advisory.Part != "app" || advisory.Ecosystem != "npm" || advisory.Ignored != "" || advisory.KEV != kev || advisory.Malicious {
			continue
		}
		key := advisory.Package + "@" + advisory.Version
		plan := plans[key]
		if plan == nil {
			plan = &appPatchPlan{Package: advisory.Package, From: advisory.Version}
			plans[key] = plan
		}
		if slices.ContainsFunc(plan.Advisories, func(a apiAdvisory) bool { return a.ID == advisory.ID }) {
			continue
		}
		plan.Advisories = append(plan.Advisories, advisory)
		plan.KEV = plan.KEV || advisory.KEV
	}
	var result []appPatchPlan
	for _, key := range sortedKeys(plans) {
		plan := plans[key]
		for i, advisory := range plan.Advisories {
			target := appPatchTarget(plan.From, advisory.Fixed)
			if target == "" {
				plan.To = ""
				break
			}
			if i == 0 || appSemverCompare(target, plan.To) > 0 {
				plan.To = target
			}
		}
		result = append(result, *plan)
	}
	return result
}

// appPatchDailyPlans are the patches the other advisories in the app's
// own npm packages call for, those not known to be exploited, the first
// to make first: an incident's before the weekly report's, a package
// production runs before one only the build uses, then by severity and
// the chance of an exploit. Only those with a fixed version in the
// package's line.
func appPatchDailyPlans(advisories []apiAdvisory) []appPatchPlan {
	var plans []appPatchPlan
	for _, plan := range appPatchGroups(advisories, false) {
		if plan.To == "" {
			continue
		}
		for i := range plan.Advisories {
			if appSeverityRank(plan.Advisories[i].Severity) > appSeverityRank(plan.Severity) {
				plan.Severity = plan.Advisories[i].Severity
			}
		}
		plans = append(plans, plan)
	}
	score := func(plan appPatchPlan) (incident, live bool, severity int, epss float64) {
		for _, advisory := range plan.Advisories {
			incident = incident || advisory.tier() == "incident"
			live = live || advisory.Use != "build"
			severity = max(severity, appSeverityRank(advisory.Severity))
			epss = max(epss, advisory.EPSS)
		}
		return
	}
	sort.SliceStable(plans, func(i, j int) bool {
		ai, al, as, ae := score(plans[i])
		bi, bl, bs, be := score(plans[j])
		switch {
		case ai != bi:
			return ai
		case al != bl:
			return al
		case as != bs:
			return as > bs
		}
		return ae > be
	})
	return plans
}

// appSeverityRank orders OSV's severities, the worst highest.
func appSeverityRank(severity string) int {
	return map[string]int{"low": 1, "moderate": 2, "medium": 2, "high": 3, "critical": 4}[strings.ToLower(severity)]
}

func appPatchIDs(advisories []apiAdvisory) []string {
	ids := make([]string, 0, len(advisories))
	for _, advisory := range advisories {
		ids = append(ids, advisory.ID)
	}
	return ids
}

var appPatchBranchPart = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// appPatchBranch is a patch's branch: patch/<package>-<version>, with a
// number after it when an earlier patch had that name.
func appPatchBranch(pkg, to string, taken []appPatch) string {
	name := strings.Trim(appPatchBranchPart.ReplaceAllString(strings.TrimPrefix(pkg, "@"), "-"), "-.")
	branch := "patch/" + name + "-" + to
	for n := 2; slices.ContainsFunc(taken, func(p appPatch) bool { return p.Branch == branch }); n++ {
		branch = fmt.Sprintf("patch/%s-%s-%d", name, to, n)
	}
	return branch
}

// ---------------------------------------------------------------------------
// starting one

// appPatchBusy keeps one start of patches at a time for each app.
var appPatchBusy sync.Map

// appPatchStartSpace makes the patch's workspace and starts its agent;
// tests replace it.
var appPatchStartSpace = appDevStartPatchSpace

// startPatches starts what production's advisories call for, after a
// heartbeat brought them: one patch at a time for each app, the others
// at a later heartbeat. Nobody has to press anything.
func (b *appBroker) startPatches(advisories []apiAdvisory, now time.Time) {
	b.expirePatches(now)
	b.settleFixedPatches()
	plans, daily := appPatchPlans(advisories), appPatchDailyPlans(advisories)
	if len(plans)+len(daily) == 0 || appPatchSetting(b.team) == appPatchesOff {
		return
	}
	// A frozen app's dev box reaches nothing, the package registry too:
	// the patch starts once an admin unfreezes it.
	if loadAppWatchStop(b.team).Frozen {
		return
	}
	if _, busy := appPatchBusy.LoadOrStore(b.team, true); busy {
		return
	}
	defer appPatchBusy.Delete(b.team)
	versions, err := loadAppVersions(b.team)
	if err != nil || versions.Production == 0 {
		return
	}
	release, _ := versions.release(versions.Production)
	base := boxGit(b.repo, "rev-parse", "--verify", "-q", "refs/heads/"+appProductionBranch)
	if base == "" {
		return
	}
	var start *appPatch
	var notes []appPatch
	appPatchesMu.Lock()
	file := loadAppPatches(b.team)
	changed := false
	for _, plan := range plans {
		index := slices.IndexFunc(file.Patches, func(p appPatch) bool {
			return p.Package == plan.Package && p.From == plan.From && p.To == plan.To && p.Base == base
		})
		if index >= 0 {
			// A second advisory fixed by the same version joins it.
			for _, id := range appPatchIDs(plan.Advisories) {
				if !slices.Contains(file.Patches[index].Advisories, id) {
					file.Patches[index].Advisories = append(file.Patches[index].Advisories, id)
					changed = true
				}
			}
			continue
		}
		if plan.To != "" && (start != nil || slices.ContainsFunc(file.Patches, appPatch.active)) {
			continue // after the one that runs
		}
		file.Next++
		patch := appPatch{ID: fmt.Sprintf("p-%d", file.Next), Package: plan.Package, From: plan.From, To: plan.To,
			Advisories: appPatchIDs(plan.Advisories), KEV: plan.KEV, Base: base, BaseVersion: release.Version, Started: now.UTC()}
		patch.Incident = b.advisoryIncident(plan.Advisories[0])
		if plan.To == "" {
			patch.Status = appPatchNone
			notes = append(notes, patch)
		} else {
			patch.Status = appPatchStarted
			patch.Branch = appPatchBranch(plan.Package, plan.To, file.Patches)
			start = &patch
		}
		file.Patches = append(file.Patches, patch)
		changed = true
	}
	// Then one patch a day for another advisory, which waits for a yes.
	if start == nil && !slices.ContainsFunc(file.Patches, appPatch.active) && now.Sub(file.Daily) >= appPatchDailyEvery {
		for _, plan := range daily {
			if slices.ContainsFunc(file.Patches, func(p appPatch) bool {
				return p.Package == plan.Package && p.From == plan.From && p.To == plan.To && p.Base == base
			}) {
				continue // made already from this production
			}
			file.Next++
			patch := appPatch{ID: fmt.Sprintf("p-%d", file.Next), Package: plan.Package, From: plan.From, To: plan.To,
				Advisories: appPatchIDs(plan.Advisories), Severity: plan.Severity, Base: base, BaseVersion: release.Version, Started: now.UTC(), Status: appPatchStarted}
			patch.Incident = b.advisoryIncident(plan.Advisories[0])
			patch.Branch = appPatchBranch(plan.Package, plan.To, file.Patches)
			file.Patches = append(file.Patches, patch)
			file.Daily, start, changed = now.UTC(), &patch, true
			break
		}
	}
	if changed {
		saveAppPatches(b.team, file)
	}
	appPatchesMu.Unlock()
	for _, patch := range notes {
		b.patchNote(patch, fmt.Sprintf("hi can't patch %s %s on its own: no version that fixes %s is in its major version. A person updates it, as a task.",
			patch.Package, patch.From, strings.Join(patch.Advisories, ", ")))
	}
	if start != nil {
		b.startPatch(*start)
	}
}

// settleFixedPatches marks done the patches production no longer needs:
// a release since the one they were made from has none of the package's
// old version (dev's own update, released with Publish). Their task, if
// people still have it open, closes with a word on why.
func (b *appBroker) settleFixedPatches() {
	versions, err := loadAppVersions(b.team)
	if err != nil || versions.Production == 0 {
		return
	}
	production := boxGit(b.repo, "rev-parse", "--verify", "-q", "refs/heads/"+appProductionBranch)
	if production == "" {
		return
	}
	var lockfiles map[string]map[string][]string
	var fixed []appPatch
	appPatchesMu.Lock()
	file := loadAppPatches(b.team)
	for i := range file.Patches {
		patch := &file.Patches[i]
		switch patch.Status {
		case appPatchStarted, appPatchFailed, appPatchReady:
		default:
			continue
		}
		if patch.Base == "" || patch.Base == production || patch.From == "" || patch.To == "" {
			continue
		}
		if lockfiles == nil {
			lockfiles = appPatchLockfiles(b.repo, production)
		}
		if len(lockfiles) == 0 {
			break // no lockfile to tell by
		}
		still := false
		for _, packages := range lockfiles {
			still = still || slices.Contains(packages[patch.Package], patch.From)
		}
		if still {
			continue
		}
		patch.Status, patch.Release = appPatchFixed, versions.Production
		fixed = append(fixed, *patch)
	}
	if len(fixed) > 0 {
		saveAppPatches(b.team, file)
	}
	appPatchesMu.Unlock()
	for _, patch := range fixed {
		text := fmt.Sprintf("Production v%d no longer has %s %s: the security patch to %s isn't needed any more.", patch.Release, patch.Package, patch.From, patch.To)
		if patch.Ticket > 0 && b.ticketOpen(patch.Ticket) {
			b.ticketDo(appTicketRequest{Action: "close", Number: patch.Ticket, Body: text, Author: "hi"})
		}
		b.patchNote(patch, text)
		b.patchEnded(patch, fmt.Sprintf("hi: production v%d already has %s %s, from another release: your security patch isn't needed any more. This workspace is done: an owner closes it with Discard. Nothing more to do here.",
			patch.Release, patch.Package, patch.To))
	}
}

// patchReleased tells the patch's workspace its patch is out.
func (b *appBroker) patchReleased(patch appPatch, version int, by string) {
	b.patchEnded(patch, fmt.Sprintf("hi: production v%d has your security patch (%s %s), released by %s. This workspace is done: an owner closes it with Discard. Nothing more to do here.",
		version, patch.Package, patch.To, by))
}

// patchEnded is a patch released, or not needed any more: Stage, if it
// still shows the patch from hi's check, goes back to dev, and the agent
// that made it hears it is done.
func (b *appBroker) patchEnded(patch appPatch, text string) {
	if shown, ok := loadAppSlot(b.team, appSlotPreview); ok && patch.Branch != "" && shown.Source == appDevBranchRef(patch.Branch) {
		if _, err := b.preview(appPreviewRequest{}); err != nil {
			appRecord(b.team, "Stage still shows the security patch "+patch.Branch+": putting dev back on it failed: "+err.Error())
		}
	}
	b.patchTellAgent(patch, text)
}

// patchTellAgent puts a word for the patch's agent in its chat's queue,
// which it reads once it's idle: only while its workspace is still that
// patch's (herdr numbers workspaces again when the box restarts).
func (b *appBroker) patchTellAgent(patch appPatch, text string) {
	if patch.Workspace == "" || patch.Branch == "" {
		return
	}
	for _, space := range appDevSpacesNow(b.team) {
		if space.ID == patch.Workspace && space.Branch == patch.Branch && space.Agent != "" {
			b.devQueueAdd(space.ID, appDevQueued{Text: text, Shown: text, By: "hi"})
			return
		}
	}
}

// A patch's agent that doesn't ship it in appPatchShipWithin, or hi's
// checks that don't end in appPatchCheckWithin (the app's service
// restarted during them), stop the patch: people get a task, and the
// app's next patch can start.
const (
	appPatchShipWithin  = 2 * time.Hour
	appPatchCheckWithin = time.Hour
)

// expirePatches stops the patches that waited too long: an agent stuck,
// or one that asked a question nobody in its workspace answered.
func (b *appBroker) expirePatches(now time.Time) {
	var stopped []appPatch
	appPatchesMu.Lock()
	file := loadAppPatches(b.team)
	for i := range file.Patches {
		patch := &file.Patches[i]
		switch {
		case patch.Status == appPatchStarted && now.Sub(patch.Started) > appPatchShipWithin:
			patch.Failed = fmt.Sprintf("its agent didn't hand it to hi (hi dev patch ship) within %s: it may be stuck, or waiting for an answer in its workspace", formatDuration(appPatchShipWithin))
		case patch.Status == appPatchChecking && now.Sub(patch.Shipped) > appPatchCheckWithin:
			patch.Failed = fmt.Sprintf("hi's checks didn't end within %s: the app's service may have restarted during them", formatDuration(appPatchCheckWithin))
		default:
			continue
		}
		patch.Status = appPatchFailed
		stopped = append(stopped, *patch)
	}
	if len(stopped) > 0 {
		saveAppPatches(b.team, file)
	}
	appPatchesMu.Unlock()
	for _, patch := range stopped {
		b.patchFailed(patch)
	}
}

// startPatch makes the patch's workspace from production's commit, with
// the app's coder in it.
func (b *appBroker) startPatch(patch appPatch) {
	config, err := loadApp(b.team)
	if err != nil {
		return
	}
	agent := "claude"
	if coder, ok := config.Members["coder"]; ok && appDevAgentOK(b.team, coder.Agent, false) == nil {
		agent = coder.Agent
	}
	lockfile := appPatchLockfile(b.repo, patch.Base)
	workspace, err := appPatchStartSpace(config, patch, agent, appPatchBrief(config, patch, lockfile))
	if err != nil {
		patch, _ = updateAppPatch(b.team, patch.ID, func(p *appPatch) {
			p.Status, p.Failed, p.Agent, p.Workspace = appPatchFailed, "its workspace didn't start: "+err.Error(), agent, workspace
		})
		b.patchFailed(patch)
		return
	}
	patch, _ = updateAppPatch(b.team, patch.ID, func(p *appPatch) { p.Agent, p.Workspace = agent, workspace })
	b.patchNote(patch, fmt.Sprintf("hi started a security patch: %s %s → %s, from production v%d (not dev), on branch %s in the dev box, with %s. "+
		"hi checks it when the agent is done, puts it on Stage, and an owner releases it: Release patch, in Incidents on the dev page.",
		patch.Package, patch.From, patch.To, patch.BaseVersion, patch.Branch, firstNonEmpty(devWatchAgentNames[agent], agent)))
}

// appDevStartPatchSpace makes a workspace whose branch starts at the
// patch's commit of production, and starts agent in it with prompt.
func appDevStartPatchSpace(config appConfig, patch appPatch, agent, prompt string) (string, error) {
	appDevBoxExec(config.Name, "git", "-C", "/box/repo", "fetch", "-q", "origin")
	var created struct {
		Pane struct {
			ID string `json:"pane_id"`
		} `json:"root_pane"`
	}
	if err := appDevHerdr(config.Name, &created, "worktree", "create", "--cwd", "/box/repo", "--branch", patch.Branch, "--base", patch.Base,
		"--label", fmt.Sprintf("Security patch: %s %s → %s", patch.Package, patch.From, patch.To), "--no-focus"); err != nil {
		return "", err
	}
	appDevStarted(config.Name, patch.Branch, "hi (security patch)")
	appDevSpacesForget()
	workspace, _, _ := strings.Cut(created.Pane.ID, ":")
	return workspace, appDevStartAgent(config, patch.Branch, created.Pane.ID, agent, prompt)
}

// appPatchLockfile is the lockfile at the root of the project at commit,
// the one that says its package manager.
func appPatchLockfile(repo, commit string) string {
	for _, name := range appNpmLockfiles {
		if _, ok := appGitShow(repo, commit, name); ok {
			return name
		}
	}
	return ""
}

var appPatchManagers = map[string]string{"bun.lock": "bun", "package-lock.json": "npm", "yarn.lock": "yarn", "pnpm-lock.yaml": "pnpm"}

// appPatchBrief is the coder's first message: the one update, nothing
// else, then hi dev patch ship, then the same update on dev.
func appPatchBrief(config appConfig, patch appPatch, lockfile string) string {
	manager := "the project's package manager"
	if name := appPatchManagers[lockfile]; name != "" {
		manager = name + " (" + lockfile + ")"
	}
	exploited := ""
	if patch.KEV {
		exploited = ", known to be exploited (CISA KEV)"
	}
	say := "hi dev say \"<why>\""
	if patch.Incident != "" {
		say = fmt.Sprintf("hi dev incidents note %s \"<why>\" (or hi dev say)", patch.Incident)
	}
	return fmt.Sprintf("Security patch for production. Production (v%d) runs %s %s, which has %s%s. "+
		"This workspace's branch, %s, starts from production's commit, not dev's: dev's unreleased work isn't in it, and must not come in. "+
		"1. Update only %s, to %s (the lowest fixed version in its major version), with %s. "+
		"If %s only comes in through another package, add an override for %s alone (overrides; resolutions for yarn; pnpm.overrides for pnpm). "+
		"Change no code, no scripts, no other package, and no file but package.json and the lockfile. "+
		"2. Install, run the build, and make test. If they fail because of the update, stop, and say why with %s: people take it from there. "+
		"3. Commit, then run hi dev patch ship, within 2 hours of now, or the patch stops. hi checks the patch itself (only package files changed, the version, the advisory gone, the tests, Stage), then releases it or waits for an owner's yes, as the app's setting says; hi dev patch says how its checks went. "+
		"4. Then dev, which needs the same update: git fetch origin && git switch -c %s-dev origin/%s. If dev already has %s %s or later in that major version, stop there. "+
		"Otherwise make the same update, run make test, commit, and hi dev ship. Don't release anything yourself.",
		patch.BaseVersion, patch.Package, patch.From, strings.Join(patch.Advisories, ", "), exploited,
		patch.Branch, patch.Package, patch.To, manager, patch.Package, patch.Package, say,
		patch.Branch, config.Branch, patch.Package, patch.To)
}

// ---------------------------------------------------------------------------
// the incident

// advisoryIncident is the app's open incident for an advisory: the
// watcher's incident for its rule, as told here.
func (b *appBroker) advisoryIncident(advisory apiAdvisory) string {
	var watch watchState
	readJSONFile(filepath.Join(appDir(b.team), "watch", "state.json"), &watch)
	team := watch.Teams[b.team]
	if team == nil {
		return ""
	}
	id := team.Open[advisoryRule(advisory.ID, advisory)]
	if id == "" {
		return ""
	}
	appWatchStateMu.Lock()
	local := loadAppWatchState(b.team).Told[id]
	appWatchStateMu.Unlock()
	return local
}

// patchNote says something of a patch in its incident's record and
// thread, or in the app's record when it has none.
func (b *appBroker) patchNote(patch appPatch, text string) bool {
	if patch.Incident != "" {
		if incident, err := loadAppIncident(b.team, patch.Incident); err == nil && incident.Status != "closed" {
			b.logIncidentAction(incident, appIncidentEvent{Who: "hi", Action: "note", Result: text})
			return true
		}
	}
	appRecord(b.team, text)
	return false
}

// patchTell is patchNote for what people act on, a patch ready, released,
// or stopped: without an incident, the app's ops channel hears it too.
func (b *appBroker) patchTell(patch appPatch, text string) {
	if b.patchNote(patch, text) || b.channel == nil {
		return
	}
	if config, err := loadApp(b.team); err == nil {
		b.channel.post(config.opsChannel(), ":adhesive_bandage: "+text)
	}
}

// patchFailed files a task for people, linked to the incident, and says
// which check failed. The workspace stays for a person to look at.
func (b *appBroker) patchFailed(patch appPatch) {
	// Shipped again and stopped again: its task hears it, not a new task,
	// and the channel isn't told the same thing twice. A task people
	// closed is done with: a new one, then.
	if patch.Ticket > 0 && b.ticketOpen(patch.Ticket) {
		body := fmt.Sprintf("hi's security patch stopped again: %s.", patch.Failed)
		if appTicketForge(b.team).Kind != "hi" {
			body = "hi's security patch stopped again. Incidents on the dev page says why."
		}
		if _, err := b.ticketDo(appTicketRequest{Action: "comment", Number: patch.Ticket, Body: body, Author: "hi"}); err == nil {
			b.patchTellAgent(patch, "hi: your security patch stopped again: "+patch.Failed+". Don't ship it again unless you changed what failed: task #"+strconv.Itoa(patch.Ticket)+" has it for people.")
			b.patchNote(patch, fmt.Sprintf("The security patch %s %s → %s stopped again: %s. Task #%d has it.", patch.Package, patch.From, patch.To, patch.Failed, patch.Ticket))
			return
		}
	}
	title := fmt.Sprintf("Update %s for %s", patch.Package, strings.Join(patch.Advisories, ", "))
	body := fmt.Sprintf("hi's security patch (%s %s → %s, from production v%d) stopped: %s.", patch.Package, patch.From, patch.To, patch.BaseVersion, patch.Failed)
	if patch.Branch != "" {
		body += fmt.Sprintf(" Its branch %s is in the dev box.", patch.Branch)
	}
	request := appTicketRequest{Action: "add", Title: title, Body: body, Author: "hi", Incident: patch.Incident}
	if patch.Incident != "" {
		if _, err := b.incidentForTask(patch.Incident); err != nil {
			request.Incident = ""
		}
	}
	if appTicketForge(b.team).Kind != "hi" {
		// A task on GitHub or GitLab doesn't name an open hole.
		request.Title, request.Body = "Security update of a package", "hi's security patch for an advisory in production's packages stopped. Incidents on the dev page says which, and why."
	}
	text := fmt.Sprintf("The security patch %s %s → %s stopped: %s.", patch.Package, patch.From, patch.To, patch.Failed)
	if result, err := b.ticketDo(request); err == nil && result.Ticket != nil {
		updateAppPatch(b.team, patch.ID, func(p *appPatch) { p.Ticket = result.Ticket.Number })
		text += fmt.Sprintf(" Task #%d is filed for people.", result.Ticket.Number)
	}
	if patch.Branch != "" {
		text += " Its workspace stays in the dev box, to look at."
	}
	b.patchTell(patch, text)
	b.patchTellAgent(patch, "hi: your security patch stopped: "+patch.Failed+". Don't ship it again unless you changed what failed: people have it now, in a task. Say what you know with hi dev note.")
}

// ticketOpen says the app's task number is there and open.
func (b *appBroker) ticketOpen(number int) bool {
	result, err := b.ticketDo(appTicketRequest{Action: "show", Number: number})
	return err == nil && result.Ticket != nil && result.Ticket.State != "closed"
}

// appPatchFile is a file a patch may change: a package.json or a
// lockfile, outside node_modules.
func appPatchFile(file string) bool {
	name := path.Base(file)
	return !strings.Contains("/"+file, "/node_modules/") && (name == "package.json" || slices.Contains(appNpmLockfiles, name))
}

// appPatchesView is the patches the dev page lists, the latest first.
func appPatchesView(team string) []appPatch {
	file := loadAppPatches(team)
	patches := slices.Clone(file.Patches)
	sort.SliceStable(patches, func(i, j int) bool { return patches[i].Started.After(patches[j].Started) })
	if len(patches) > 10 {
		patches = patches[:10]
	}
	return patches
}

// appPatchUndone refuses a release of dev that would take a security
// patch's vulnerable version back to production: dev still has it.
func appPatchUndone(repo, team, head string) error {
	var released []appPatch
	for _, patch := range loadAppPatches(team).Patches {
		if patch.Status == appPatchReleased {
			released = append(released, patch)
		}
	}
	if len(released) == 0 {
		return nil
	}
	locks := appPatchLockfiles(repo, head)
	for _, patch := range released {
		for _, file := range sortedKeys(locks) {
			if slices.Contains(locks[file][patch.Package], patch.From) {
				return fmt.Errorf("dev still has %s %s in %s, which security patch %s (v%d) updated to %s for %s: releasing dev would take it back to production. "+
					"Ship the same update into dev first (a workspace's agent: update %s to %s, then hi dev ship)",
					patch.Package, patch.From, file, patch.ID, patch.Release, patch.To, strings.Join(patch.Advisories, ", "), patch.Package, patch.To)
			}
		}
	}
	return nil
}

// appSetPatchSetting sets the app's Security patches setting: ask or off.
func appSetPatchSetting(team, mode string) error {
	if mode != appPatchesOn && mode != appPatchesAsk && mode != appPatchesOff {
		return fmt.Errorf("security patches are on, ask, or off, not %q", mode)
	}
	dir := filepath.Join(appDir(team), "watch")
	var config watchConfig
	readJSONFile(filepath.Join(dir, "config.json"), &config)
	config.Patches = mode
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return writeJSONFile(filepath.Join(dir, "config.json"), config, 0o600)
}

// releasePatch is an owner's yes for a patch: production plus its update,
// as a release of its own, said in the incident.
func (b *appBroker) releasePatch(id, by string) (appReleaseResult, error) {
	result, err := b.release(appReleaseRequest{patch: id, host: by})
	if err != nil {
		return result, err
	}
	if patch, ok := appFindPatch(b.team, func(p appPatch) bool { return p.ID == id }); ok {
		b.patchNote(patch, fmt.Sprintf("%s released the security patch as production v%d: v%d plus %s %s. The watcher's next check closes this when production no longer has %s %s.",
			by, result.Release.Version, patch.BaseVersion, patch.Package, patch.To, patch.Package, patch.From))
		b.patchReleased(patch, result.Release.Version, by)
	}
	return result, nil
}
