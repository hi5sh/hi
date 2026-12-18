package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAppPatchTarget(t *testing.T) {
	for _, c := range []struct {
		from  string
		fixed []string
		want  string
	}{
		{"8.3.4", []string{"7.3.8", "8.3.7", "9.0.1"}, "8.3.7"},
		{"8.3.4", []string{"8.4.0", "8.3.9", "8.3.7"}, "8.3.7"},
		{"8.3.4", []string{"9.0.1"}, ""},
		{"8.3.4", []string{"8.3.4", "8.3.2"}, ""},
		{"8.3.4", []string{"8.3.7-beta.1", "8.3.8"}, "8.3.8"},
		{"0.5.1", []string{"0.6.0", "0.5.3"}, "0.5.3"},
		{"0.5.1", []string{"0.6.0"}, ""},
		{"not-a-version", []string{"1.0.0"}, ""},
	} {
		if got := appPatchTarget(c.from, c.fixed); got != c.want {
			t.Errorf("%s %v: %q, want %q", c.from, c.fixed, got, c.want)
		}
	}
	if appSemverCompare("8.3.7", "8.3.10") >= 0 || appSemverCompare("8.3.7-beta", "8.3.7") >= 0 || appSemverCompare("v1.2.3", "1.2.3") != 0 {
		t.Fatal("compare")
	}
}

func TestAppPatchPlans(t *testing.T) {
	vite := apiAdvisory{ID: "GHSA-1", Package: "vite", Version: "8.3.4", Ecosystem: "npm", Part: "app", KEV: true, Fixed: []string{"8.3.6"}}
	second := vite
	second.ID, second.Fixed = "GHSA-2", []string{"8.3.7"}
	critical := apiAdvisory{ID: "GHSA-3", Package: "react", Version: "19.0.0", Ecosystem: "npm", Part: "app", Severity: "critical", Fixed: []string{"19.0.1"}}
	malware := apiAdvisory{ID: "MAL-1", Package: "evil", Version: "1.0.0", Ecosystem: "npm", Part: "app", Malicious: true}
	image := apiAdvisory{ID: "CVE-1", Package: "openssl", Version: "3.0", Ecosystem: "Ubuntu", Part: "image:base", KEV: true, Fixed: []string{"3.1"}}
	ignored := apiAdvisory{ID: "GHSA-4", Package: "lodash", Version: "4.0.0", Ecosystem: "npm", Part: "app", KEV: true, Fixed: []string{"4.0.1"}, Ignored: "not used"}
	noFix := apiAdvisory{ID: "GHSA-5", Package: "next", Version: "14.0.0", Ecosystem: "npm", Part: "app", KEV: true, Fixed: []string{"15.0.0"}}
	plans := appPatchPlans([]apiAdvisory{vite, second, critical, malware, image, ignored, noFix})
	if len(plans) != 2 {
		t.Fatalf("%+v", plans)
	}
	// Only what is known to be exploited, in the app's own npm packages;
	// the version that fixes both.
	if p := plans[1]; p.Package != "vite" || p.To != "8.3.7" || len(p.Advisories) != 2 || !p.KEV {
		t.Fatalf("%+v", p)
	}
	if p := plans[0]; p.Package != "next" || p.To != "" {
		t.Fatalf("no fixed version in the major version: %+v", p)
	}
	if appPatchBranch("@scope/pkg", "1.2.3", nil) != "patch/scope-pkg-1.2.3" ||
		appPatchBranch("vite", "8.3.7", []appPatch{{Branch: "patch/vite-8.3.7"}}) != "patch/vite-8.3.7-2" {
		t.Fatal("branch names")
	}
}

// appTestPackages is a package.json and a package-lock.json with vite at
// version and react.
func appTestPackages(vite, viteRange string, extra map[string]any) map[string]string {
	manifest := fmt.Sprintf(`{"name":"payments","scripts":{"build":"vite build"},"dependencies":{"react":"^19.0.0"},"devDependencies":{"vite":"%s"}%s}`, viteRange, appTestExtraJSON(extra))
	lock := fmt.Sprintf(`{"name":"payments","lockfileVersion":3,"packages":{"":{"name":"payments"},"node_modules/react":{"version":"19.0.0"},"node_modules/vite":{"version":"%s","dev":true}}}`, vite)
	return map[string]string{"package.json": manifest + "\n", "package-lock.json": lock + "\n"}
}

func appTestExtraJSON(extra map[string]any) string {
	var parts []string
	for _, key := range sortedKeys(extra) {
		parts = append(parts, fmt.Sprintf("%q:%v", key, extra[key]))
	}
	if len(parts) == 0 {
		return ""
	}
	return "," + strings.Join(parts, ",")
}

// appTestPatchBranch commits files on a branch of the dev box's clone
// that starts at base, and takes it into the team's repository.
func appTestPatchBranch(t *testing.T, b *appTestBroker, branch, base string, files map[string]string) string {
	t.Helper()
	clone := filepath.Join(appDevDir("payments"), "repo")
	// The box's origin is the team's repository, mounted where tests have none.
	if out, err := appGit(clone, "fetch", "-q", b.repo, "+refs/heads/*:refs/remotes/team/*"); err != nil {
		t.Fatal(out, err)
	}
	if out, err := appGit(clone, "checkout", "-q", "-B", branch, base); err != nil {
		t.Fatal(out, err)
	}
	for name, text := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(clone, name)), 0o700)
		os.WriteFile(filepath.Join(clone, name), []byte(text), 0o600)
	}
	appGit(clone, "add", "-A")
	if out, err := appGit(clone, "commit", "-q", "-m", "Update vite"); err != nil {
		t.Fatal(out, err)
	}
	head, err := b.fetchDevBranch(branch)
	if err != nil {
		t.Fatal(err)
	}
	return head
}

// appTestPatchSeams stands in for the dev box, OSV, and npm.
func appTestPatchSeams(t *testing.T) (advisories *[]appDependencyAdvisory, scripts map[string]bool, tests *error, started *[]appPatch) {
	t.Helper()
	advisories, scripts, tests, started = &[]appDependencyAdvisory{}, map[string]bool{}, new(error), &[]appPatch{}
	saved := []any{appPatchAdvisories, appNpmInstallScript, appDevBoxExec, appDevBoxRun, appPatchStartSpace}
	t.Cleanup(func() {
		appPatchAdvisories = saved[0].(func([]appDependencyProject) ([]appDependencyAdvisory, error))
		appNpmInstallScript = saved[1].(func(string, string) (bool, error))
		appDevBoxExec = saved[2].(func(string, ...string) (string, error))
		appDevBoxRun = saved[3].(func(string, time.Duration, ...string) (string, error))
		appPatchStartSpace = saved[4].(func(appConfig, appPatch, string, string) (string, error))
	})
	appPatchAdvisories = func([]appDependencyProject) ([]appDependencyAdvisory, error) { return *advisories, nil }
	appNpmInstallScript = func(name, version string) (bool, error) { return scripts[name+"@"+version], nil }
	appDevBoxExec = func(team string, command ...string) (string, error) {
		clone := filepath.Join(appDevDir("payments"), "repo")
		// Each patch branch in a folder herdr names, as the box has it.
		if strings.Join(command, " ") == "git -C /box/repo worktree list --porcelain" {
			out := "worktree /box/repo\nbranch refs/heads/main\n"
			for _, branch := range strings.Fields(boxGit(clone, "for-each-ref", "--format=%(refname:short)", "refs/heads/patch/")) {
				out += "\nworktree /box/home/.herdr/worktrees/repo/" + appHerdrFolder(branch) + "\nbranch refs/heads/" + branch + "\n"
			}
			return out, nil
		}
		// The worktree is on the branch's commit, as the clone has it.
		if len(command) == 5 && command[0] == "git" && command[3] == "rev-parse" {
			folder := strings.TrimPrefix(command[2], "/box/home/.herdr/worktrees/repo/")
			for _, branch := range strings.Fields(boxGit(clone, "for-each-ref", "--format=%(refname:short)", "refs/heads/patch/")) {
				if appHerdrFolder(branch) == folder && !strings.Contains(folder, "/") {
					return boxGit(clone, "rev-parse", "refs/heads/"+branch), nil
				}
			}
			return "", errors.New("fatal: cannot change to " + command[2])
		}
		return "", errors.New("no dev box in tests")
	}
	appDevBoxRun = func(team string, timeout time.Duration, command ...string) (string, error) {
		if *tests != nil {
			return "1 test failed", *tests
		}
		return "ok", nil
	}
	appPatchStartSpace = func(config appConfig, patch appPatch, agent, prompt string) (string, error) {
		*started = append(*started, patch)
		return "w9", nil
	}
	return
}

// A patch starts from production's commit, not dev's, passes hi's checks,
// and goes out as production plus the update when an owner says yes; dev
// can't take the old version back.
func TestAppPatchFromProduction(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	appTestRunnable(b)
	_, _, _, started := appTestPatchSeams(t)
	files := appTestPackages("8.3.4", "^8.3.4", nil)
	files["Makefile"] = "run:\n\t./serve\ntest:\n\ttrue\n"
	appTestShip(t, b, "Build with vite", files)
	if _, err := b.release(appReleaseRequest{host: "Olga", Notes: "First"}); err != nil {
		t.Fatal(err)
	}
	production := boxGit(b.repo, "rev-parse", appProductionBranch)
	// Dev is ahead of production with unreleased work.
	appTestShip(t, b, "Unreleased work", map[string]string{"src/unreleased.ts": "x\n"})

	vite := apiAdvisory{ID: "GHSA-1", Package: "vite", Version: "8.3.4", Ecosystem: "npm", Part: "app", KEV: true, Fixed: []string{"7.3.8", "8.3.7", "9.0.1"}}
	now := time.Now()
	b.startPatches([]apiAdvisory{vite}, now)
	if len(*started) != 1 {
		t.Fatalf("started %d", len(*started))
	}
	patch := (*started)[0]
	if patch.Base != production || patch.Base == boxGit(b.repo, "rev-parse", "main") || patch.To != "8.3.7" || patch.Branch != "patch/vite-8.3.7" || patch.BaseVersion != 1 {
		t.Fatalf("%+v", patch)
	}
	// Once per package and version; a second advisory it fixes joins.
	second := vite
	second.ID, second.Fixed = "GHSA-2", []string{"8.3.5"}
	b.startPatches([]apiAdvisory{vite, second}, now)
	if len(*started) != 1 {
		t.Fatal("started again")
	}
	if p, _ := appFindPatch("payments", func(p appPatch) bool { return p.ID == patch.ID }); !slices.Equal(p.Advisories, []string{"GHSA-1", "GHSA-2"}) || p.Workspace != "w9" {
		t.Fatalf("%+v", p)
	}
	// Off: nothing starts.
	if err := appSetPatchSetting("payments", appPatchesOff); err != nil {
		t.Fatal(err)
	}
	other := apiAdvisory{ID: "GHSA-9", Package: "react", Version: "19.0.0", Ecosystem: "npm", Part: "app", KEV: true, Fixed: []string{"19.0.1"}}
	b.startPatches([]apiAdvisory{other}, now)
	if len(*started) != 1 {
		t.Fatal("started with patches off")
	}
	appSetPatchSetting("payments", appPatchesAsk)

	// The agent's update, and hi's checks.
	head := appTestPatchBranch(t, b, patch.Branch, patch.Base, appTestPackages("8.3.7", "^8.3.7", nil))
	if _, err := b.shipPatch("nope"); err == nil {
		t.Fatal("shipped a branch that isn't a patch's")
	}
	patch, _ = updateAppPatch("payments", patch.ID, func(p *appPatch) { p.Head = head })
	checks, failed := b.patchChecks(patch)
	if failed != "" || len(checks) != 6 {
		t.Fatalf("%s %+v", failed, checks)
	}
	if !strings.Contains(checks[4].Detail, "make test passed") {
		t.Fatalf("%+v", checks[4])
	}
	updateAppPatch("payments", patch.ID, func(p *appPatch) { p.Status, p.Checks = appPatchReady, checks })

	// Only an owner's yes releases it.
	if _, err := b.release(appReleaseRequest{patch: patch.ID}); err == nil {
		t.Fatal("released without a yes")
	}
	result, err := b.releasePatch(patch.ID, "Olga on the dev page")
	if err != nil {
		t.Fatal(err)
	}
	if result.Release.Version != 2 || result.Release.Commit != head || !strings.HasPrefix(result.Release.Notes, "Security update: vite 8.3.4 → 8.3.7 (GHSA-1, GHSA-2)") {
		t.Fatalf("%+v", result.Release)
	}
	if boxGit(b.repo, "rev-parse", appProductionBranch) != head {
		t.Fatal("production isn't the patch")
	}
	if _, ok := appGitShow(b.repo, appProductionBranch, "src/unreleased.ts"); ok {
		t.Fatal("dev's unreleased work went to production")
	}
	if p, _ := appFindPatch("payments", func(p appPatch) bool { return p.ID == patch.ID }); p.Status != appPatchReleased || p.Release != 2 || p.ReleasedBy != "Olga on the dev page" {
		t.Fatalf("%+v", p)
	}

	// Dev still has vite 8.3.4: its release would undo the patch.
	if _, err := b.release(appReleaseRequest{host: "Olga", Notes: "More"}); err == nil || !strings.Contains(err.Error(), "dev still has vite 8.3.4") {
		t.Fatal(err)
	}
	devHead := appTestPatchBranch(t, b, "vite-dev", "team/main", appTestPackages("8.3.7", "^8.3.7", nil))
	if _, err := b.mergeDevBranch(appDevShipRequest{Branch: "vite-dev", Title: "Update vite on dev"}, devHead); err != nil {
		t.Fatal(err)
	}
	if result, err := b.release(appReleaseRequest{host: "Olga", Notes: "More"}); err != nil || result.Release.Version != 3 {
		t.Fatal(result.Release, err)
	}
	if _, ok := appGitShow(b.repo, appProductionBranch, "src/unreleased.ts"); !ok {
		t.Fatal("dev's work isn't in its release")
	}

	// A patch production moved away from isn't released.
	file := loadAppPatches("payments")
	file.Next++
	file.Patches = append(file.Patches, appPatch{ID: "p-9", Package: "vite", From: "8.3.4", To: "8.3.7", Advisories: []string{"GHSA-1"}, Base: production, BaseVersion: 1, Head: head, Status: appPatchReady})
	saveAppPatches("payments", file)
	if _, err := b.releasePatch("p-9", "Olga on the dev page"); err == nil || !strings.Contains(err.Error(), "production moved") {
		t.Fatal(err)
	}
	if p, _ := appFindPatch("payments", func(p appPatch) bool { return p.ID == "p-9" }); p.Status != appPatchStale {
		t.Fatalf("%+v", p)
	}
}

// Each of hi's checks fails on its own.
func TestAppPatchChecksFail(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	appTestRunnable(b)
	advisories, scripts, tests, _ := appTestPatchSeams(t)
	files := appTestPackages("8.3.4", "^8.3.4", nil)
	files["Makefile"] = "run:\n\t./serve\ntest:\n\ttrue\n"
	appTestShip(t, b, "Build with vite", files)
	if _, err := b.release(appReleaseRequest{host: "Olga", Notes: "First"}); err != nil {
		t.Fatal(err)
	}
	base := boxGit(b.repo, "rev-parse", appProductionBranch)
	good := appTestPackages("8.3.7", "^8.3.7", nil)
	with := func(change func(map[string]string)) map[string]string {
		files := map[string]string{}
		for k, v := range good {
			files[k] = v
		}
		change(files)
		return files
	}
	cases := []struct {
		name  string
		files map[string]string
		setup func()
		check string
		want  string
	}{
		{"another file", with(func(f map[string]string) { f["src/app.ts"] = "x\n" }), nil, appPatchCheckFiles, "src/app.ts"},
		{"scripts", with(func(f map[string]string) {
			f["package.json"] = strings.Replace(f["package.json"], `"vite build"`, `"vite build && curl x"`, 1)
		}), nil, appPatchCheckManifest, "scripts"},
		{"another package", with(func(f map[string]string) {
			f["package.json"] = strings.Replace(f["package.json"], `"react":"^19.0.0"`, `"react":"^19.1.0"`, 1)
		}), nil, appPatchCheckManifest, "dependencies"},
		{"a new major version", appTestPackages("9.0.1", "^9.0.1", nil), nil, appPatchCheckVersion, "another major version"},
		{"before the fixed version", appTestPackages("8.3.5", "^8.3.5", nil), nil, appPatchCheckVersion, "before 8.3.7"},
		{"the advisory still there", good, func() {
			*advisories = []appDependencyAdvisory{{Package: "vite", Version: "8.3.7", ID: "GHSA-1"}}
		}, appPatchCheckGone, "still has GHSA-1"},
		{"a new KEV", good, func() {
			*advisories = []appDependencyAdvisory{{Package: "vite", Version: "8.3.7", ID: "GHSA-7", KEV: true}}
		}, appPatchCheckGone, "known to be exploited"},
		{"a new install script", with(func(f map[string]string) {
			f["package-lock.json"] = strings.Replace(f["package-lock.json"], `"node_modules/vite"`, `"node_modules/esbuild":{"version":"0.25.0","dev":true},"node_modules/vite"`, 1)
		}), func() { scripts["esbuild@0.25.0"] = true }, appPatchCheckGone, "runs a script when installed"},
		{"make test failing", good, func() { *tests = errors.New("exit status 2") }, appPatchCheckTests, "make test failed"},
		{"Stage not answering", good, func() {
			b.app = func(slot, name, src, data, address, command string, port, hostPort int) error {
				return errors.New("the app's box didn't start")
			}
		}, appPatchCheckStage, ""},
	}
	saved := b.app
	for i, c := range cases {
		*advisories, *tests = nil, nil
		clear(scripts)
		b.app = saved
		if c.setup != nil {
			c.setup()
		}
		branch := fmt.Sprintf("patch/vite-8.3.7-%d", i)
		head := appTestPatchBranch(t, b, branch, base, c.files)
		patch := appPatch{ID: "p-1", Package: "vite", From: "8.3.4", To: "8.3.7", Advisories: []string{"GHSA-1"}, Base: base, BaseVersion: 1, Branch: branch, Head: head}
		checks, failed := b.patchChecks(patch)
		last := checks[len(checks)-1]
		if last.OK || last.Name != c.check || !strings.Contains(failed, c.want) {
			t.Errorf("%s: %s, %+v", c.name, failed, last)
		}
	}

	// An override of the package alone is the update too.
	b.app = saved
	*advisories, *tests = nil, nil
	clear(scripts)
	override := appTestPackages("8.3.7", "^8.3.4", map[string]any{"overrides": `{"vite":"8.3.7"}`})
	head := appTestPatchBranch(t, b, "patch/override", base, override)
	patch := appPatch{ID: "p-1", Package: "vite", From: "8.3.4", To: "8.3.7", Advisories: []string{"GHSA-1"}, Base: base, BaseVersion: 1, Branch: "patch/override", Head: head}
	if _, failed := b.patchChecks(patch); failed != "" {
		t.Fatal(failed)
	}
	if !appPatchOverrideOf("**/vite", "vite") || !appPatchOverrideOf("plugin>vite@8", "vite") || !appPatchOverrideOf("@scope/x", "@scope/x") || appPatchOverrideOf("vitest", "vite") {
		t.Fatal("overrides")
	}
}

// A failed check stops the patch, files a task linked to nothing when
// there's no incident, and says why in the app's record.
func TestAppPatchFailedFilesATask(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	file := appPatchesFile{Next: 1, Patches: []appPatch{{ID: "p-1", Package: "vite", From: "8.3.4", To: "8.3.7", Advisories: []string{"GHSA-1"}, BaseVersion: 1, Branch: "patch/vite-8.3.7", Status: appPatchFailed, Failed: "The app's tests pass: make test failed"}}}
	saveAppPatches("payments", file)
	b.patchFailed(file.Patches[0])
	patch, _ := appFindPatch("payments", func(p appPatch) bool { return p.ID == "p-1" })
	if patch.Ticket == 0 {
		t.Fatal("no task")
	}
	ticket, err := appTicketDo("payments", appTicketRequest{Action: "show", Number: patch.Ticket})
	if err != nil || ticket.Ticket == nil || !strings.Contains(ticket.Ticket.Title, "Update vite") {
		t.Fatal(ticket, err)
	}
}

// The setting, as hi app watch sets it, and only an owner releases.
func TestAppPatchSetting(t *testing.T) {
	setupAppTest(t)
	newAppTestBroker(t)
	var out strings.Builder
	if err := appWatchCommand([]string{"payments", "--patches", "off"}, &out); err != nil || appPatchSetting("payments") != appPatchesOff || !strings.Contains(out.String(), "Security patches are off") {
		t.Fatal(out.String(), err)
	}
	if err := appWatchCommand([]string{"payments", "--auto-freeze", "off", "--patches", "ask"}, &out); err != nil || appPatchSetting("payments") != appPatchesAsk || adminAutoFreeze("payments") {
		t.Fatal(err)
	}
	if err := appWatchCommand([]string{"payments", "--patches", "always"}, &out); err == nil {
		t.Fatal("took always")
	}
	if appDevDeveloperRoutes["POST "+appDevPagePrefix+"api/patch/release"] || appDevDeveloperRoutes["POST "+appDevPagePrefix+"api/patch/setting"] {
		t.Fatal("a developer releases a patch")
	}
}

// On their own, the default: an exploited advisory's patch that passes is
// released by hi, with the setting as its yes. Ask first waits.
func TestAppPatchReleasesOnItsOwn(t *testing.T) {
	for _, mode := range []string{appPatchesOn, appPatchesAsk} {
		t.Run(mode, func(t *testing.T) {
			setupAppTest(t)
			b := newAppTestBroker(t)
			appTestRunnable(b)
			_, _, _, started := appTestPatchSeams(t)
			files := appTestPackages("8.3.4", "^8.3.4", nil)
			files["Makefile"] = "run:\n\t./serve\ntest:\n\ttrue\n"
			appTestShip(t, b, "Build with vite", files)
			if _, err := b.release(appReleaseRequest{host: "Olga", Notes: "First"}); err != nil {
				t.Fatal(err)
			}
			if mode == appPatchesAsk {
				appSetPatchSetting("payments", appPatchesAsk)
			}
			vite := apiAdvisory{ID: "GHSA-1", Package: "vite", Version: "8.3.4", Ecosystem: "npm", Part: "app", KEV: true, Fixed: []string{"8.3.7"}}
			b.startPatches([]apiAdvisory{vite}, time.Now())
			if len(*started) != 1 {
				t.Fatal("no patch")
			}
			patch := (*started)[0]
			head := appTestPatchBranch(t, b, patch.Branch, patch.Base, appTestPackages("8.3.7", "^8.3.7", nil))
			patch, _ = updateAppPatch("payments", patch.ID, func(p *appPatch) { p.Head, p.Status = head, appPatchChecking })
			b.checkPatch(patch)
			patch, _ = appFindPatch("payments", func(p appPatch) bool { return p.ID == patch.ID })
			production := boxGit(b.repo, "rev-parse", appProductionBranch)
			if mode == appPatchesAsk {
				if patch.Status != appPatchReady || production == head {
					t.Fatalf("released without a yes: %+v", patch)
				}
				return
			}
			if patch.Status != appPatchReleased || patch.ReleasedBy != appPatchByHi || patch.Release != 2 || production != head {
				t.Fatalf("%+v", patch)
			}
			versions, _ := loadAppVersions("payments")
			if release, _ := versions.release(2); release.Approval == nil || release.Approval.Name != appPatchByHi {
				t.Fatalf("%+v", release)
			}
			// Stage showed the patch for hi's check: dev is back on it.
			if shown, _ := loadAppSlot("payments", appSlotPreview); shown.Source == appDevBranchRef(patch.Branch) {
				t.Fatalf("Stage still shows the patch: %+v", shown)
			}
		})
	}
	// A frozen app starts no patch: its dev box reaches no registry.
	setupAppTest(t)
	b := newAppTestBroker(t)
	_, _, _, started := appTestPatchSeams(t)
	appTestShip(t, b, "Build with vite", appTestPackages("8.3.4", "^8.3.4", nil))
	appTestRunnable(b)
	if _, err := b.release(appReleaseRequest{host: "Olga", Notes: "First"}); err != nil {
		t.Fatal(err)
	}
	saveAppWatchStop("payments", appWatchStopState{Frozen: true})
	b.startPatches([]apiAdvisory{{ID: "GHSA-1", Package: "vite", Version: "8.3.4", Ecosystem: "npm", Part: "app", KEV: true, Fixed: []string{"8.3.7"}}}, time.Now())
	if len(*started) != 0 {
		t.Fatal("started while frozen")
	}
}

// A patch whose agent never ships it, or whose checks never end, stops:
// a task for people, and the next patch may start.
func TestAppPatchExpires(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	now := time.Now()
	saveAppPatches("payments", appPatchesFile{Next: 3, Patches: []appPatch{
		{ID: "p-1", Package: "vite", From: "8.3.4", To: "8.3.7", Advisories: []string{"GHSA-1"}, Branch: "patch/vite-8.3.7", Status: appPatchStarted, Started: now.Add(-3 * time.Hour)},
		{ID: "p-2", Package: "react", From: "19.0.0", To: "19.0.1", Advisories: []string{"GHSA-2"}, Branch: "patch/react-19.0.1", Status: appPatchChecking, Started: now.Add(-3 * time.Hour), Shipped: now.Add(-90 * time.Minute)},
		{ID: "p-3", Package: "lodash", From: "4.0.0", To: "4.0.1", Advisories: []string{"GHSA-3"}, Branch: "patch/lodash-4.0.1", Status: appPatchStarted, Started: now.Add(-time.Hour)},
	}})
	b.startPatches(nil, now)
	patches := loadAppPatches("payments").Patches
	if p := patches[0]; p.Status != appPatchFailed || !strings.Contains(p.Failed, "didn't hand it to hi") || p.Ticket == 0 {
		t.Fatalf("%+v", p)
	}
	if p := patches[1]; p.Status != appPatchFailed || !strings.Contains(p.Failed, "checks didn't end") || p.Ticket == 0 {
		t.Fatalf("%+v", p)
	}
	if p := patches[2]; p.Status != appPatchStarted {
		t.Fatalf("stopped a patch still in time: %+v", p)
	}
}

func TestAppPatchDailyPlans(t *testing.T) {
	low := apiAdvisory{ID: "GHSA-low", Package: "postcss", Version: "8.5.26", Ecosystem: "npm", Part: "app", Severity: "low", Fixed: []string{"8.5.31"}, Use: "live"}
	buildHigh := apiAdvisory{ID: "GHSA-bh", Package: "esbuild", Version: "0.25.0", Ecosystem: "npm", Part: "app", Severity: "high", Fixed: []string{"0.25.1"}, Use: "build"}
	liveHigh := apiAdvisory{ID: "GHSA-lh", Package: "express", Version: "5.1.0", Ecosystem: "npm", Part: "app", Severity: "high", Fixed: []string{"5.1.1"}, Use: "live"}
	critical := apiAdvisory{ID: "GHSA-c", Package: "axios", Version: "1.9.0", Ecosystem: "npm", Part: "app", Severity: "critical", Fixed: []string{"1.9.1"}, Use: "build"}
	major := apiAdvisory{ID: "GHSA-m", Package: "next", Version: "14.0.0", Ecosystem: "npm", Part: "app", Severity: "critical", Fixed: []string{"15.0.0"}}
	kev := apiAdvisory{ID: "GHSA-k", Package: "vite", Version: "8.3.4", Ecosystem: "npm", Part: "app", KEV: true, Fixed: []string{"8.3.7"}}
	plans := appPatchDailyPlans([]apiAdvisory{low, buildHigh, liveHigh, critical, major, kev})
	var order []string
	for _, plan := range plans {
		order = append(order, plan.Package)
	}
	// An incident's first (critical), then what production runs, then by
	// severity; none without a fix in the major version, none exploited.
	if strings.Join(order, " ") != "axios express postcss esbuild" {
		t.Fatal(order)
	}
	if plans[0].Severity != "critical" || plans[0].KEV {
		t.Fatalf("%+v", plans[0])
	}
}

// One patch a day for the other advisories, after any exploited one, and
// each waits for an owner's yes, even with security patches on their
// own; the ops channel hears it is ready.
func TestAppPatchDaily(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	appTestRunnable(b)
	channel := &fakeAppChannel{}
	b.channel = channel
	_, _, _, started := appTestPatchSeams(t)
	files := appTestPackages("8.3.4", "^8.3.4", nil)
	files["Makefile"] = "run:\n\t./serve\ntest:\n\ttrue\n"
	appTestShip(t, b, "Build with vite", files)
	if _, err := b.release(appReleaseRequest{host: "Olga", Notes: "First"}); err != nil {
		t.Fatal(err)
	}
	moderate := apiAdvisory{ID: "GHSA-m1", Package: "vite", Version: "8.3.4", Ecosystem: "npm", Part: "app", Severity: "moderate", Fixed: []string{"8.3.5"}}
	other := apiAdvisory{ID: "GHSA-m2", Package: "react", Version: "19.0.0", Ecosystem: "npm", Part: "app", Severity: "low", Fixed: []string{"19.0.1"}}
	now := time.Now()
	b.startPatches([]apiAdvisory{moderate, other}, now)
	if len(*started) != 1 || (*started)[0].Package != "vite" || (*started)[0].KEV || (*started)[0].Severity != "moderate" {
		t.Fatalf("%+v", *started)
	}
	patch := (*started)[0]
	// Not a second the same day, even once the first is done.
	updateAppPatch("payments", patch.ID, func(p *appPatch) { p.Status = appPatchFailed })
	b.startPatches([]apiAdvisory{moderate, other}, now.Add(time.Hour))
	if len(*started) != 1 {
		t.Fatal("two patches in a day")
	}
	// The next day: the next advisory, not the one made already.
	b.startPatches([]apiAdvisory{moderate, other}, now.Add(25*time.Hour))
	if len(*started) != 2 || (*started)[1].Package != "react" {
		t.Fatalf("%+v", *started)
	}

	// Its checks pass: it waits for a yes, on their own too.
	head := appTestPatchBranch(t, b, patch.Branch, patch.Base, appTestPackages("8.3.5", "^8.3.5", nil))
	patch, _ = updateAppPatch("payments", patch.ID, func(p *appPatch) { p.Head, p.Status, p.To = head, appPatchChecking, "8.3.5" })
	b.checkPatch(patch)
	patch, _ = appFindPatch("payments", func(p appPatch) bool { return p.ID == patch.ID })
	if patch.Status != appPatchReady || boxGit(b.repo, "rev-parse", appProductionBranch) == head {
		t.Fatalf("released without a yes: %+v", patch)
	}
	if calls := strings.Join(channel.calls, "\n"); !strings.Contains(calls, "The security patch vite 8.3.4 → 8.3.5 passed hi's checks") || !strings.Contains(calls, "Release patch") {
		t.Fatal(calls)
	}
	// An exploited one comes first, the same day.
	kev := apiAdvisory{ID: "GHSA-k", Package: "react", Version: "19.0.0", Ecosystem: "npm", Part: "app", KEV: true, Fixed: []string{"19.0.2"}}
	updateAppPatch("payments", (*started)[1].ID, func(p *appPatch) { p.Status = appPatchFailed })
	b.startPatches([]apiAdvisory{moderate, other, kev}, now.Add(26*time.Hour))
	if len(*started) != 3 || !(*started)[2].KEV {
		t.Fatalf("%+v", *started)
	}
}

// herdr names the folder patch-vite-8-3-7, not after the branch: hi asks
// git where the branch is checked out.
func TestAppWorktreeOfBranch(t *testing.T) {
	porcelain := "worktree /box/repo\nHEAD 9addb1c\nbranch refs/heads/main\n\n" +
		"worktree /box/home/.herdr/worktrees/repo/patch-react-router-7-18-5\nHEAD 48e62ec\nbranch refs/heads/patch/react-router-7.18.5\n"
	if got := appWorktreeOfBranch(porcelain, "patch/react-router-7.18.5"); got != "/box/home/.herdr/worktrees/repo/patch-react-router-7-18-5" {
		t.Fatal(got)
	}
	if got := appWorktreeOfBranch(porcelain, "patch/vite-8.3.7"); got != "" {
		t.Fatal(got)
	}
	if got := appHerdrFolder("patch/react-router-7.18.5"); got != "patch-react-router-7-18-5" {
		t.Fatal(got)
	}
}

// A patch shipped again that stops again adds to its task: no second
// task, no second post.
func TestAppPatchFailsAgain(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	channel := &fakeAppChannel{}
	b.channel = channel
	saveAppPatches("payments", appPatchesFile{Next: 1, Patches: []appPatch{
		{ID: "p-1", Package: "vite", From: "8.3.4", To: "8.3.5", Advisories: []string{"GHSA-1"}, Branch: "patch/vite-8.3.5", Status: appPatchFailed,
			Failed: `hi's check "The app's tests pass" failed: make test failed: 1 test failed`},
	}})
	patch := loadAppPatches("payments").Patches[0]
	b.patchFailed(patch)
	patch = loadAppPatches("payments").Patches[0]
	posts := len(channel.calls)
	if patch.Ticket == 0 || posts == 0 || !strings.Contains(strings.Join(channel.calls, "\n"), `stopped: hi's check "The app's tests pass" failed`) {
		t.Fatalf("%+v %v", patch, channel.calls)
	}
	b.patchFailed(patch)
	again := loadAppPatches("payments").Patches[0]
	if again.Ticket != patch.Ticket || len(channel.calls) != posts {
		t.Fatalf("a second task or post: #%d → #%d, %v", patch.Ticket, again.Ticket, channel.calls[posts:])
	}
	result, err := b.ticketDo(appTicketRequest{Action: "show", Number: patch.Ticket})
	if err != nil || result.Ticket == nil || !strings.Contains(fmt.Sprint(result.Ticket), "stopped again") {
		t.Fatalf("%v %+v", err, result.Ticket)
	}
}

// A test that only ran out of time passes the second time; one that fails
// twice stops the patch.
func TestAppPatchTestsOnceMore(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	appTestRunnable(b)
	appTestPatchSeams(t)
	files := appTestPackages("8.3.4", "^8.3.4", nil)
	files["Makefile"] = "run:\n\t./serve\ntest:\n\ttrue\n"
	appTestShip(t, b, "Build with vite", files)
	base := boxGit(b.repo, "rev-parse", "main")
	head := appTestPatchBranch(t, b, "patch/vite-8.3.7", base, appTestPackages("8.3.7", "^8.3.7", nil))
	patch := appPatch{Package: "vite", From: "8.3.4", To: "8.3.7", Branch: "patch/vite-8.3.7", Base: base, Head: head}
	runs := 0
	appDevBoxRun = func(team string, timeout time.Duration, command ...string) (string, error) {
		runs++
		if runs == 1 {
			return "Test timed out in 5000ms", errors.New("exit status 2")
		}
		return "ok", nil
	}
	detail, err := appPatchTestsCheck("payments", b.repo, patch)
	if err != nil || runs != 2 || !strings.Contains(detail, "second time") || !strings.Contains(detail, "timed out") {
		t.Fatalf("%d %q %v", runs, detail, err)
	}
	appDevBoxRun = func(team string, timeout time.Duration, command ...string) (string, error) {
		return "1 test failed", errors.New("exit status 2")
	}
	if _, err := appPatchTestsCheck("payments", b.repo, patch); err == nil || !strings.Contains(err.Error(), "failed twice") {
		t.Fatal(err)
	}
}

// Production that got the update from dev's release: the patch is done,
// its task closed, and Add to Preview won't take its branch.
func TestAppPatchFixedByDev(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	appTestRunnable(b)
	appTestPatchSeams(t)
	files := appTestPackages("8.3.4", "^8.3.4", nil)
	files["Makefile"] = "run:\n\t./serve\ntest:\n\ttrue\n"
	appTestShip(t, b, "Build with vite", files)
	if _, err := b.release(appReleaseRequest{host: "Olga", Notes: "First"}); err != nil {
		t.Fatal(err)
	}
	base := boxGit(b.repo, "rev-parse", appProductionBranch)
	ticket, err := b.ticketDo(appTicketRequest{Action: "add", Title: "Update vite", Author: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	saveAppPatches("payments", appPatchesFile{Next: 2, Patches: []appPatch{
		{ID: "p-1", Package: "vite", From: "8.3.4", To: "8.3.7", Branch: "patch/vite-8.3.7", Base: base, BaseVersion: 1, Status: appPatchFailed, Ticket: ticket.Ticket.Number},
		{ID: "p-2", Package: "react", From: "19.0.0", To: "19.0.1", Branch: "patch/react-19.0.1", Base: base, BaseVersion: 1, Status: appPatchReady},
	}})
	if _, err := b.shipDevBranch(appDevShipRequest{Branch: "patch/vite-8.3.7"}); err == nil || !strings.Contains(err.Error(), "Release patch") {
		t.Fatal(err)
	}
	// Not while production is the one they were made from.
	b.settleFixedPatches()
	if p := loadAppPatches("payments").Patches[0]; p.Status != appPatchFailed {
		t.Fatalf("%+v", p)
	}
	devHead := appTestPatchBranch(t, b, "vite-dev", "team/main", appTestPackages("8.3.7", "^8.3.7", nil))
	if _, err := b.mergeDevBranch(appDevShipRequest{Branch: "vite-dev", Title: "Update vite on dev"}, devHead); err != nil {
		t.Fatal(err)
	}
	if _, err := b.release(appReleaseRequest{host: "Olga", Notes: "Update vite"}); err != nil {
		t.Fatal(err)
	}
	b.settleFixedPatches()
	patches := loadAppPatches("payments").Patches
	if p := patches[0]; p.Status != appPatchFixed || p.Release != 2 {
		t.Fatalf("%+v", p)
	}
	if p := patches[1]; p.Status != appPatchReady {
		t.Fatalf("a patch production still needs: %+v", p)
	}
	if b.ticketOpen(ticket.Ticket.Number) {
		t.Fatal("its task stays open")
	}
}

// The agent hears how its patch ended, in its workspace's queue, only
// while that workspace is still the patch's.
func TestAppPatchTellsTheAgent(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	saved := appDevBoxExec
	t.Cleanup(func() { appDevBoxExec = saved })
	branch := "patch/vite-8.3.7"
	appDevBoxExec = func(team string, command ...string) (string, error) {
		switch command[0] {
		case "herdr":
			if command[1] == "workspace" {
				return `{"result": {"workspaces": [{"workspace_id": "w5", "label": "Security patch", "worktree": {"checkout_path": "/box/home/.herdr/worktrees/repo/patch-vite-8-3-7"}}]}}`, nil
			}
			return `{"result": {"agents": [{"agent": "claude", "agent_status": "idle", "workspace_id": "w5"}]}}`, nil
		case "sh":
			return "/box/home/.herdr/worktrees/repo/patch-vite-8-3-7\t1\t0\tabc\t" + branch + "\n", nil
		}
		return "", errors.New("no dev box in tests")
	}
	b.patchTellAgent(appPatch{Branch: branch, Workspace: "w5"}, "hi: done")
	if queued := b.devQueue("w5"); len(queued) != 1 || queued[0].Text != "hi: done" || queued[0].By != "hi" {
		t.Fatalf("%+v", queued)
	}
	// Another workspace w5 now (the box restarted): not told.
	branch = "4-other-work"
	b.patchTellAgent(appPatch{Branch: "patch/vite-8.3.7", Workspace: "w5"}, "hi: again")
	if queued := b.devQueue("w5"); len(queued) != 1 {
		t.Fatalf("told another workspace: %+v", queued)
	}
}
