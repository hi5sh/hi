package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
)

// hi's checks of a security patch (the spec's part 3). Every check must
// pass; none asks the agent. The first that fails stops the patch.

const (
	appPatchCheckFiles    = "Only package files changed"
	appPatchCheckManifest = "Only that package's version changed in package.json"
	appPatchCheckVersion  = "The same major version, to a fixed version"
	appPatchCheckGone     = "The advisory is gone, and nothing new came in"
	appPatchCheckTests    = "The app's tests pass"
	appPatchCheckStage    = "The app starts on Stage and answers"
)

// appDevPatchShip is hi dev patch ship's answer.
type appDevPatchShip struct {
	Patch appPatch `json:"patch"`
}

// shipPatch takes a patch's branch from the dev box and starts hi's
// checks of it, which take a few minutes: the build, the tests, Stage.
func (b *appBroker) shipPatch(branch string) (appPatch, error) {
	patch, ok := appFindPatch(b.team, func(p appPatch) bool { return p.Branch == branch })
	if !ok {
		return appPatch{}, fmt.Errorf("%s isn't a security patch's branch; hi dev ship adds other work to dev", branch)
	}
	switch patch.Status {
	case appPatchChecking:
		return patch, errors.New("hi checks this patch now; hi dev patch says how it goes")
	case appPatchReady:
		return patch, errors.New("this patch passed hi's checks and waits for an owner's yes; a change now is a new patch")
	case appPatchReleased, appPatchStale:
		return patch, fmt.Errorf("this patch is %s", patch.Status)
	}
	head, err := b.fetchDevBranch(branch)
	if err != nil {
		return patch, err
	}
	if head == patch.Base {
		return patch, fmt.Errorf("%s has no commit yet: commit the update first", branch)
	}
	patch, _ = updateAppPatch(b.team, patch.ID, func(p *appPatch) {
		p.Status, p.Head, p.Checks, p.Failed, p.Shipped = appPatchChecking, head, nil, "", time.Now().UTC()
	})
	go b.checkPatch(patch)
	return patch, nil
}

// checkPatch runs hi's checks of the patch's commit, and says how they
// went in the incident.
func (b *appBroker) checkPatch(patch appPatch) {
	checks, failed := b.patchChecks(patch)
	patch, _ = updateAppPatch(b.team, patch.ID, func(p *appPatch) {
		p.Checks, p.Checked = checks, time.Now().UTC()
		if failed != "" {
			p.Status, p.Failed = appPatchFailed, failed
		} else {
			p.Status = appPatchReady
		}
	})
	if failed != "" {
		b.patchFailed(patch)
		return
	}
	passed := fmt.Sprintf("The security patch %s %s → %s passed hi's checks.", patch.Package, patch.From, patch.To)
	// On their own: an exploited advisory's patch goes out now.
	why := ""
	if patch.KEV && appPatchSetting(b.team) == appPatchesOn {
		result, err := b.release(appReleaseRequest{patch: patch.ID, host: appPatchByHi})
		if err == nil {
			b.patchTell(patch, fmt.Sprintf("%s hi released it as production v%d: v%d plus %s %s, by the app's security patch setting. Dev's unreleased work stays in dev. "+
				"The watcher's next check closes this when production no longer has %s %s.",
				passed, result.Release.Version, patch.BaseVersion, patch.Package, patch.To, patch.Package, patch.From))
			b.patchReleased(patch, result.Release.Version, appPatchByHi)
			return
		}
		why = " hi couldn't release it on its own: " + err.Error() + "."
	}
	text := fmt.Sprintf("%s It is on Stage.%s An owner releases it as production v%d plus this update: Release patch, in Incidents on the dev page", passed, why, patch.BaseVersion)
	if link := appDevPageAt(b.team, "patches"); link != "" {
		text += fmt.Sprintf(" (<%s|open it>)", link)
	}
	b.patchTell(patch, text+". Dev's unreleased work stays in dev.")
	b.patchTellAgent(patch, "hi: your security patch passed hi's checks and is on Stage. It waits for an owner's Release patch; nothing more to do here. Do step 4, dev's own update, if you haven't.")
}

// appPatchByHi is the yes of a patch released on its own.
const appPatchByHi = "hi, by the app's security patch setting"

// patchChecks runs the checks in order, until one fails, and returns them
// with what failed ("check: why").
func (b *appBroker) patchChecks(patch appPatch) ([]appPatchCheck, string) {
	var checks []appPatchCheck
	steps := []struct {
		name string
		run  func() (string, error)
	}{
		{appPatchCheckFiles, func() (string, error) { return appPatchFilesCheck(b.repo, patch) }},
		{appPatchCheckManifest, func() (string, error) { return appPatchManifestCheck(b.repo, patch) }},
		{appPatchCheckVersion, func() (string, error) { return appPatchVersionCheck(b.repo, patch) }},
		{appPatchCheckGone, func() (string, error) { return appPatchGoneCheck(b.repo, patch) }},
		{appPatchCheckTests, func() (string, error) { return appPatchTestsCheck(b.team, b.repo, patch) }},
		{appPatchCheckStage, func() (string, error) { return b.patchStageCheck(patch) }},
	}
	for _, step := range steps {
		detail, err := step.run()
		if err != nil {
			checks = append(checks, appPatchCheck{Name: step.name, Detail: err.Error()})
			return checks, fmt.Sprintf("hi's check %q failed: %s", step.name, err.Error())
		}
		checks = append(checks, appPatchCheck{Name: step.name, OK: true, Detail: detail})
	}
	return checks, ""
}

// appPatchChanged are the files the patch changes.
func appPatchChanged(repo string, patch appPatch) []string {
	var files []string
	for _, file := range strings.Split(boxGit(repo, "diff", "--name-only", "--no-renames", "-z", patch.Base, patch.Head), "\x00") {
		if file != "" {
			files = append(files, file)
		}
	}
	return files
}

// 1. Only package.json files and lockfiles.
func appPatchFilesCheck(repo string, patch appPatch) (string, error) {
	if !appIsAncestor(repo, patch.Base, patch.Head) {
		return "", errors.New("the branch doesn't start from production's commit")
	}
	files := appPatchChanged(repo, patch)
	if len(files) == 0 {
		return "", errors.New("it changes nothing")
	}
	var other []string
	for _, file := range files {
		if !appPatchFile(file) {
			other = append(other, file)
		}
	}
	if len(other) > 0 {
		return "", fmt.Errorf("it changes %s too", appClipList(other, 3))
	}
	return strings.Join(files, ", "), nil
}

// appPatchManifestSections are where package.json names a package's
// version, and appPatchOverrideSections where it forces one.
var (
	appPatchManifestSections = []string{"dependencies", "devDependencies", "optionalDependencies", "peerDependencies"}
	appPatchOverrideSections = []string{"overrides", "resolutions"}
)

// 2. In each package.json, nothing changed but the package's own entries:
// its range where it is a dependency, and an override of it alone.
func appPatchManifestCheck(repo string, patch appPatch) (string, error) {
	for _, file := range appPatchChanged(repo, patch) {
		if path.Base(file) != "package.json" {
			continue
		}
		before, _ := appGitShow(repo, patch.Base, file)
		after, ok := appGitShow(repo, patch.Head, file)
		if !ok {
			return "", fmt.Errorf("it removes %s", file)
		}
		var old, now map[string]any
		if before != "" && json.Unmarshal([]byte(before), &old) != nil {
			return "", fmt.Errorf("hi can't read %s at production's commit", file)
		}
		if json.Unmarshal([]byte(after), &now) != nil {
			return "", fmt.Errorf("%s isn't JSON", file)
		}
		appPatchManifestStrip(old, patch.Package)
		appPatchManifestStrip(now, patch.Package)
		if !reflect.DeepEqual(old, now) {
			return "", fmt.Errorf("%s changes more than %s's version: %s", file, patch.Package, appClipList(appManifestDiffKeys(old, now), 3))
		}
	}
	return "", nil
}

// appPatchManifestStrip takes the package's own entries out of a parsed
// package.json, and the sections left empty, so what remains compares.
func appPatchManifestStrip(manifest map[string]any, pkg string) {
	if manifest == nil {
		return
	}
	strip := func(holder map[string]any, key string, match func(string) bool) {
		section, ok := holder[key].(map[string]any)
		if !ok {
			return
		}
		for name := range section {
			if match(name) {
				delete(section, name)
			}
		}
		if len(section) == 0 {
			delete(holder, key)
		}
	}
	exact := func(name string) bool { return name == pkg }
	for _, key := range appPatchManifestSections {
		strip(manifest, key, exact)
	}
	for _, key := range appPatchOverrideSections {
		strip(manifest, key, func(name string) bool { return appPatchOverrideOf(name, pkg) })
	}
	if pnpm, ok := manifest["pnpm"].(map[string]any); ok {
		strip(pnpm, "overrides", func(name string) bool { return appPatchOverrideOf(name, pkg) })
		if len(pnpm) == 0 {
			delete(manifest, "pnpm")
		}
	}
}

// appPatchOverrideOf says an override's key forces pkg: "vite",
// "vite@8", "**/vite", or "some-plugin>vite".
func appPatchOverrideOf(key, pkg string) bool {
	last := key
	if i := strings.LastIndexAny(key, ">"); i >= 0 {
		last = key[i+1:]
	}
	last = strings.TrimPrefix(last, "**/")
	if i := strings.LastIndex(last, "/"); i >= 0 && !strings.HasPrefix(last, "@") {
		last = last[i+1:]
	}
	name := last
	if at := strings.LastIndex(last, "@"); at > 0 {
		name = last[:at]
	}
	return name == pkg
}

// appManifestDiffKeys are the top-level keys two package.json differ in.
func appManifestDiffKeys(a, b map[string]any) []string {
	keys := map[string]bool{}
	for key, value := range a {
		if !reflect.DeepEqual(value, b[key]) {
			keys[key] = true
		}
	}
	for key, value := range b {
		if !reflect.DeepEqual(value, a[key]) {
			keys[key] = true
		}
	}
	return sortedKeys(keys)
}

// appPatchLockfiles are the lockfiles in the project at commit, with
// what each installs.
func appPatchLockfiles(repo, commit string) map[string]map[string][]string {
	locks := map[string]map[string][]string{}
	for _, file := range strings.Split(boxGit(repo, "ls-tree", "-r", "-z", "--name-only", commit), "\x00") {
		name := path.Base(file)
		if file == "" || strings.Contains("/"+file, "/node_modules/") || !slices.Contains(appNpmLockfiles, name) {
			continue
		}
		if data, ok := appGitShow(repo, commit, file); ok {
			locks[file] = appLockPackages(name, data)
		}
	}
	return locks
}

// 3. Each version of the package the patch brings is in the same major
// version, and the fixed one or later.
func appPatchVersionCheck(repo string, patch appPatch) (string, error) {
	before := appPatchLockfiles(repo, patch.Base)
	after := appPatchLockfiles(repo, patch.Head)
	var brought []string
	for _, file := range sortedKeys(after) {
		for _, version := range after[file][patch.Package] {
			if slices.Contains(before[file][patch.Package], version) {
				continue
			}
			if !appSameLine(patch.From, version) {
				return "", fmt.Errorf("%s has %s %s, another major version than %s", file, patch.Package, version, patch.From)
			}
			if appSemverCompare(version, patch.To) < 0 {
				return "", fmt.Errorf("%s has %s %s, before %s, the fixed version", file, patch.Package, version, patch.To)
			}
			brought = append(brought, file+": "+version)
		}
	}
	if len(brought) == 0 {
		return "", fmt.Errorf("no lockfile has a new version of %s", patch.Package)
	}
	return strings.Join(brought, ", "), nil
}

// appPatchAdvisories looks up the advisories of what a change brings;
// tests replace it.
var appPatchAdvisories = appLookupDependencyAdvisories

// appNpmInstallScript says whether a package's version runs a script when
// it is installed, as the npm registry says; tests replace it.
var appNpmInstallScript = func(name, version string) (bool, error) {
	client := &http.Client{Timeout: 20 * time.Second}
	response, err := client.Get("https://registry.npmjs.org/" + strings.Replace(url.PathEscape(name), "%40", "@", 1) + "/" + url.PathEscape(version))
	if err != nil {
		return false, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return false, fmt.Errorf("the npm registry answered %s", response.Status)
	}
	var manifest struct {
		Scripts          map[string]string `json:"scripts"`
		HasInstallScript bool              `json:"hasInstallScript"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(&manifest); err != nil {
		return false, err
	}
	return manifest.HasInstallScript || manifest.Scripts["preinstall"] != "" || manifest.Scripts["install"] != "" || manifest.Scripts["postinstall"] != "", nil
}

// 4. The package's vulnerable version is gone from every lockfile, what
// the patch brings has no advisory known to be exploited or critical, or
// one it was to fix, and nothing it adds runs a script when installed.
func appPatchGoneCheck(repo string, patch appPatch) (string, error) {
	after := appPatchLockfiles(repo, patch.Head)
	for _, file := range sortedKeys(after) {
		if slices.Contains(after[file][patch.Package], patch.From) {
			return "", fmt.Errorf("%s still has %s %s", file, patch.Package, patch.From)
		}
	}
	projects := appDependencyChanges(repo, patch.Base, patch.Head)
	if trusted := appDependencyTrusted(projects); len(trusted) > 0 {
		return "", fmt.Errorf("it adds %s to trustedDependencies", strings.Join(trusted, ", "))
	}
	advisories, err := appPatchAdvisories(projects)
	if err != nil {
		return "", fmt.Errorf("hi couldn't look up the new versions' advisories: %w", err)
	}
	for _, advisory := range advisories {
		switch {
		case slices.Contains(patch.Advisories, advisory.ID):
			return "", fmt.Errorf("%s %s still has %s", advisory.Package, advisory.Version, advisory.ID)
		case advisory.KEV:
			return "", fmt.Errorf("%s %s has %s, known to be exploited", advisory.Package, advisory.Version, advisory.ID)
		case advisory.Severity == "critical":
			return "", fmt.Errorf("%s %s has %s, critical", advisory.Package, advisory.Version, advisory.ID)
		}
	}
	added := 0
	for _, project := range projects {
		for _, entry := range project.LockAdded {
			at := strings.LastIndex(entry, "@")
			if at <= 0 {
				continue
			}
			added++
			scripts, err := appNpmInstallScript(entry[:at], entry[at+1:])
			if err != nil {
				return "", fmt.Errorf("hi couldn't ask the npm registry whether %s runs a script when installed: %w", entry, err)
			}
			if scripts {
				return "", fmt.Errorf("it adds %s, which runs a script when installed", entry)
			}
		}
	}
	detail := fmt.Sprintf("%s %s is gone", patch.Package, patch.From)
	if added > 0 {
		detail += fmt.Sprintf("; %s new, none with an install script", appPlural(added, "package"))
	}
	return detail, nil
}

// appDevBoxRun runs a command in the dev box for up to timeout; tests
// replace it.
var appDevBoxRun = func(team string, timeout time.Duration, command ...string) (string, error) {
	engine, _, err := detectBoxEngine()
	if err != nil {
		return "", err
	}
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		text, err := engine.output(append([]string{"exec", appDevContainer(team)}, command...)...)
		done <- result{text, err}
	}()
	select {
	case r := <-done:
		return r.text, r.err
	case <-time.After(timeout):
		return "", fmt.Errorf("it took more than %s", formatDuration(timeout))
	}
}

var appMakeTestTarget = regexp.MustCompile(`(?m)^test\s*:`)

// appPatchTestsTimeout is how long make test may take.
const appPatchTestsTimeout = 15 * time.Minute

// 5. make test, in the patch's worktree, when the Makefile has it.
func appPatchTestsCheck(team, repo string, patch appPatch) (string, error) {
	makefile, ok := appGitShow(repo, patch.Head, "Makefile")
	if !ok || !appMakeTestTarget.MatchString(makefile) {
		return "the Makefile has no test target", nil
	}
	dir := appDevWorktreeOf(team, patch.Branch)
	// The worktree is the commit hi checked, as the agent left it.
	if head, _ := appDevBoxExec(team, "git", "-C", dir, "rev-parse", "HEAD"); strings.TrimSpace(head) != patch.Head {
		return "", errors.New("the workspace isn't on the commit hi checks; ship the patch again from its branch")
	}
	run := func() (string, error) {
		return appDevBoxRun(team, appPatchTestsTimeout, "sh", "-c", `cd "$1" && make test 2>&1`, "sh", dir)
	}
	out, err := run()
	if err == nil {
		return "make test passed", nil
	}
	// Once more: a test that only ran out of time, with the whole suite
	// at once on a busy machine, doesn't stop the patch. One the update
	// breaks fails again.
	first := qFirstLine(appLastLine(out), err.Error())
	if out, err = run(); err != nil {
		return "", fmt.Errorf("make test failed twice: %s", qFirstLine(appLastLine(out), err.Error()))
	}
	return "make test passed the second time (the first: " + first + ")", nil
}

// appLastLine is a command's last line of output.
func appLastLine(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// 6. The patch on Stage, with the preview's own data, until it answers.
func (b *appBroker) patchStageCheck(patch appPatch) (string, error) {
	shown, err := b.previewDevBranch(patch.Branch)
	if err != nil {
		return "", err
	}
	if head := boxGit(b.repo, "rev-parse", "refs/heads/"+appDevBranchRef(patch.Branch)); head != patch.Head {
		return "", errors.New("the branch changed while hi checked it; ship the patch again")
	}
	return firstNonEmpty(shown.URL, "on Stage"), nil
}

// ---------------------------------------------------------------------------
// the dev box

// devBoxPatchRoutes are hi dev patch and hi dev patch ship.
func (b *appBroker) devBoxPatchRoutes(mux *http.ServeMux, reply func(http.ResponseWriter, any, error), decode func(*http.Request, any) error) {
	mux.HandleFunc("GET /patches", func(w http.ResponseWriter, r *http.Request) {
		reply(w, appPatchesView(b.team), nil)
	})
	mux.HandleFunc("POST /patch/ship", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Branch string `json:"branch"`
		}
		if err := decode(r, &request); err != nil {
			reply(w, nil, err)
			return
		}
		patch, err := b.shipPatch(request.Branch)
		reply(w, appDevPatchShip{Patch: patch}, err)
	})
}

// appDevPatchClient is hi dev patch [ship [<branch>]] in the dev box.
func appDevPatchClient(args []string, stdout io.Writer, call func(method, path string, body, out any) error, currentBranch func() (string, error)) error {
	switch {
	case len(args) == 0 || args[0] == "list":
		var patches []appPatch
		if err := call("GET", "/patches", nil, &patches); err != nil {
			return err
		}
		if len(patches) == 0 {
			fmt.Fprintln(stdout, "No security patches yet.")
			return nil
		}
		for _, patch := range patches {
			printAppPatch(stdout, patch)
		}
		return nil
	case args[0] == "ship" && len(args) <= 2:
		branch := ""
		if len(args) == 2 {
			branch = args[1]
		} else {
			var err error
			if branch, err = currentBranch(); err != nil {
				return err
			}
		}
		var answer appDevPatchShip
		if err := call("POST", "/patch/ship", map[string]string{"branch": branch}, &answer); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "hi checks %s now: only package files changed, the version, the advisory gone, make test, and Stage. It takes a few minutes; hi dev patch says how it went, and hi says so in the incident.\n", answer.Patch.title())
		fmt.Fprintln(stdout, "hi releases it when its checks pass, or an owner does, as the app's setting says. Next: the same update on dev, in its own branch, with hi dev ship.")
		return nil
	}
	return usageError{"usage: hi dev patch [ship [<branch>]]"}
}

// printAppPatch is a patch in a few lines.
func printAppPatch(w io.Writer, patch appPatch) {
	fmt.Fprintf(w, "%s  %s  %s", patch.ID, patch.title(), patch.Status)
	if patch.Release > 0 {
		fmt.Fprintf(w, " as v%d", patch.Release)
	}
	fmt.Fprintln(w)
	if patch.Branch != "" {
		fmt.Fprintf(w, "    branch %s, from production v%d\n", patch.Branch, patch.BaseVersion)
	}
	for _, check := range patch.Checks {
		mark := "✓"
		if !check.OK {
			mark = "✗"
		}
		line := "    " + mark + " " + check.Name
		if check.Detail != "" {
			line += ": " + check.Detail
		}
		fmt.Fprintln(w, line)
	}
	if patch.Failed != "" && len(patch.Checks) == 0 {
		fmt.Fprintf(w, "    stopped: %s\n", patch.Failed)
	}
}
