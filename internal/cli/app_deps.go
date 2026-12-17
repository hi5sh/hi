package cli

import (
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// A task that changes a JavaScript project's packages gets a dependency
// review (docs/specs/approved/hi_bun.md): the reviewer's brief says what
// the task adds, removes, and updates, and a package newly allowed to run
// its install script needs an owner's yes before the merge. Everything is
// read from git on the host: no project code runs to find it.
//
// Bun runs a package's install script only when the package is in
// package.json's trustedDependencies or on Bun's own list of vetted
// packages, so a new name in trustedDependencies is the change that lets
// new code run on every machine that installs the project.

// appDependencyProject is what changed in one package.json and its
// lockfile; Dir is the folder, "" for the project's root.
type appDependencyProject struct {
	Dir     string   `json:"dir,omitempty"`
	Added   []string `json:"added,omitempty"`   // "name range", "(dev)" for a dev dependency
	Removed []string `json:"removed,omitempty"` // names
	Changed []string `json:"changed,omitempty"` // "name a → b"
	// Lockfile is one of appNpmLockfiles; the Lock lists are every
	// package it installs, including what the direct ones need.
	Lockfile    string   `json:"lockfile,omitempty"`
	LockAdded   []string `json:"lock_added,omitempty"` // name@version
	LockRemoved []string `json:"lock_removed,omitempty"`
	LockChanged []string `json:"lock_changed,omitempty"` // "name a → b"
	// Trusted are names newly in trustedDependencies.
	Trusted []string `json:"trusted,omitempty"`
	// Stale says package.json's dependencies changed but its lockfile
	// didn't, so a frozen install fails.
	Stale bool `json:"stale,omitempty"`
}

func (p appDependencyProject) empty() bool {
	return len(p.Added)+len(p.Removed)+len(p.Changed)+len(p.LockAdded)+len(p.LockRemoved)+len(p.LockChanged)+len(p.Trusted) == 0 && !p.Stale
}

// appDependencyChanges compares the package.json files and lockfiles that
// changed between two commits.
func appDependencyChanges(repo, from, to string) []appDependencyProject {
	dirs := map[string]bool{}
	// -z: a path with a space, or one git would quote, is one name.
	for _, file := range strings.Split(boxGit(repo, "diff", "--name-only", "--no-renames", "-z", from, to), "\x00") {
		if file == "" {
			continue
		}
		name := path.Base(file)
		if strings.Contains("/"+file, "/node_modules/") || (name != "package.json" && !slices.Contains(appNpmLockfiles, name)) {
			continue
		}
		dirs[path.Dir(file)] = true
	}
	var projects []appDependencyProject
	for _, dir := range sortedKeys(dirs) {
		project := appDependencyProjectChange(repo, from, to, dir)
		if !project.empty() {
			projects = append(projects, project)
		}
	}
	return projects
}

func appDependencyProjectChange(repo, from, to, dir string) appDependencyProject {
	file := func(name string) string {
		if dir == "." {
			return name
		}
		return dir + "/" + name
	}
	project := appDependencyProject{Dir: strings.TrimPrefix(dir, ".")}
	before, after := appReadPackageJSON(repo, from, file("package.json")), appReadPackageJSON(repo, to, file("package.json"))
	for name, version := range after.deps {
		if old, ok := before.deps[name]; !ok {
			project.Added = append(project.Added, name+" "+version)
		} else if old != version {
			project.Changed = append(project.Changed, name+" "+old+" → "+version)
		}
	}
	for name := range before.deps {
		if _, ok := after.deps[name]; !ok {
			project.Removed = append(project.Removed, name)
		}
	}
	for _, name := range after.trusted {
		if !slices.Contains(before.trusted, name) {
			project.Trusted = append(project.Trusted, name)
		}
	}
	for _, lockfile := range appNpmLockfiles {
		head, ok := appGitShow(repo, to, file(lockfile))
		if !ok {
			continue
		}
		project.Lockfile = lockfile
		base, _ := appGitShow(repo, from, file(lockfile))
		if base == head {
			project.Stale = len(project.Added)+len(project.Removed)+len(project.Changed) > 0
			break
		}
		project.LockAdded, project.LockRemoved, project.LockChanged = appLockDiff(appLockPackages(lockfile, base), appLockPackages(lockfile, head))
		break
	}
	sort.Strings(project.Added)
	sort.Strings(project.Removed)
	sort.Strings(project.Changed)
	sort.Strings(project.Trusted)
	return project
}

type appPackageJSON struct {
	deps    map[string]string
	trusted []string
}

func appReadPackageJSON(repo, rev, file string) appPackageJSON {
	result := appPackageJSON{deps: map[string]string{}}
	data, ok := appGitShow(repo, rev, file)
	if !ok {
		return result
	}
	var pkg struct {
		Dependencies         map[string]string `json:"dependencies"`
		DevDependencies      map[string]string `json:"devDependencies"`
		OptionalDependencies map[string]string `json:"optionalDependencies"`
		PeerDependencies     map[string]string `json:"peerDependencies"`
		TrustedDependencies  []string          `json:"trustedDependencies"`
	}
	if json.Unmarshal([]byte(data), &pkg) != nil {
		return result
	}
	for _, group := range []struct {
		deps map[string]string
		mark string
	}{{pkg.PeerDependencies, " (peer)"}, {pkg.OptionalDependencies, " (optional)"}, {pkg.DevDependencies, " (dev)"}, {pkg.Dependencies, ""}} {
		for name, version := range group.deps {
			result.deps[name] = version + group.mark
		}
	}
	result.trusted = pkg.TrustedDependencies
	return result
}

// appNpmLockfiles are the JavaScript lockfiles hi reads, the one a
// project uses first.
var appNpmLockfiles = []string{"bun.lock", "package-lock.json", "yarn.lock", "pnpm-lock.yaml"}

// appLockPackages is every package a JavaScript lockfile installs, as
// name → versions.

func appLockPackages(lockfile, data string) map[string][]string {
	packages := map[string][]string{}
	add := func(name, version string) {
		if name != "" && version != "" && !slices.Contains(packages[name], version) {
			packages[name] = append(packages[name], version)
		}
	}
	switch lockfile {
	case "yarn.lock", "pnpm-lock.yaml":
		read := appYarnLockPackages
		if lockfile == "pnpm-lock.yaml" {
			read = appPnpmLockPackages
		}
		for _, pkg := range read(data) {
			add(pkg[0], pkg[1])
		}
	case "bun.lock":
		// bun.lock is JSON with trailing commas. Each package is
		// ["name@version", registry, details, integrity].
		var lock struct {
			Packages map[string][]json.RawMessage `json:"packages"`
		}
		if json.Unmarshal(appStripTrailingCommas([]byte(data)), &lock) != nil {
			return packages
		}
		for _, entry := range lock.Packages {
			var spec string
			if len(entry) == 0 || json.Unmarshal(entry[0], &spec) != nil {
				continue
			}
			if at := strings.LastIndex(spec, "@"); at > 0 {
				add(spec[:at], spec[at+1:])
			}
		}
	case "package-lock.json":
		var lock struct {
			Packages map[string]struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"packages"`
		}
		if json.Unmarshal([]byte(data), &lock) != nil {
			return packages
		}
		for key, entry := range lock.Packages {
			at := strings.LastIndex(key, "node_modules/")
			if at < 0 {
				continue // the project itself
			}
			add(firstNonEmpty(entry.Name, key[at+len("node_modules/"):]), entry.Version)
		}
	}
	return packages
}

// appLockDiff says which packages a lockfile added, removed, and moved to
// another version.
func appLockDiff(before, after map[string][]string) (added, removed, changed []string) {
	for name, versions := range after {
		old := before[name]
		var gone, fresh []string
		for _, version := range versions {
			if !slices.Contains(old, version) {
				fresh = append(fresh, version)
			}
		}
		for _, version := range old {
			if !slices.Contains(versions, version) {
				gone = append(gone, version)
			}
		}
		switch {
		case len(old) == 0:
			for _, version := range versions {
				added = append(added, name+"@"+version)
			}
		case len(fresh) == 1 && len(gone) == 1:
			changed = append(changed, name+" "+gone[0]+" → "+fresh[0])
		default:
			for _, version := range fresh {
				added = append(added, name+"@"+version)
			}
			for _, version := range gone {
				removed = append(removed, name+"@"+version)
			}
		}
	}
	for name, versions := range before {
		if len(after[name]) == 0 {
			for _, version := range versions {
				removed = append(removed, name+"@"+version)
			}
		}
	}
	sort.Strings(added)
	sort.Strings(removed)
	sort.Strings(changed)
	return added, removed, changed
}

// appStripTrailingCommas drops the commas before a closing bracket that
// bun.lock writes and JSON doesn't allow.
func appStripTrailingCommas(data []byte) []byte {
	out := make([]byte, 0, len(data))
	inString, escaped := false, false
	for i := 0; i < len(data); i++ {
		c := data[i]
		switch {
		case inString:
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
		case c == '"':
			inString = true
		case c == ',':
			j := i + 1
			for j < len(data) && strings.IndexByte(" \t\r\n", data[j]) >= 0 {
				j++
			}
			if j < len(data) && (data[j] == '}' || data[j] == ']') {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

func appGitShow(repo, rev, file string) (string, bool) {
	out, err := appGitCommand(repo, "show", rev+":"+file).Output()
	return string(out), err == nil
}

// appDependencyTrusted is every name the changes newly trust.
func appDependencyTrusted(projects []appDependencyProject) []string {
	var names []string
	for _, project := range projects {
		names = append(names, project.Trusted...)
	}
	return names
}

// appDependencyText says what changed, for the reviewer and the lead.
func appDependencyText(projects []appDependencyProject) string {
	var text strings.Builder
	for _, project := range projects {
		where := "The project"
		if project.Dir != "" {
			where = project.Dir + "/"
		}
		fmt.Fprintf(&text, "%s:\n", where)
		list := func(label string, items []string) {
			if len(items) > 0 {
				fmt.Fprintf(&text, "- %s: %s\n", label, appClipList(items, 20))
			}
		}
		list("Adds", project.Added)
		list("Removes", project.Removed)
		list("Updates", project.Changed)
		if project.Lockfile != "" && len(project.LockAdded)+len(project.LockRemoved)+len(project.LockChanged) > 0 {
			fmt.Fprintf(&text, "- %s: %d packages added, %d removed, %d updated, counting what the direct ones need\n",
				project.Lockfile, len(project.LockAdded), len(project.LockRemoved), len(project.LockChanged))
			list("  added", project.LockAdded)
			list("  updated", project.LockChanged)
		}
		if len(project.Trusted) > 0 {
			fmt.Fprintf(&text, "- Newly in trustedDependencies, so their install scripts run on every machine that installs the project: %s\n", strings.Join(project.Trusted, ", "))
		}
		if project.Stale {
			fmt.Fprintf(&text, "- package.json changed but %s didn't: the install that previews and checks run would fail\n", project.Lockfile)
		}
	}
	return strings.TrimSpace(text.String())
}

func appClipList(items []string, limit int) string {
	if len(items) <= limit {
		return strings.Join(items, ", ")
	}
	return strings.Join(items[:limit], ", ") + fmt.Sprintf(", and %d more", len(items)-limit)
}

// appDependencyAdvisory is a known advisory for a package a task adds or
// moves to a new version (hi watch, release 2).
type appDependencyAdvisory struct {
	Package string   `json:"package"`
	Version string   `json:"version"`
	ID      string   `json:"id"`
	Summary string   `json:"summary,omitempty"`
	Fixed   []string `json:"fixed,omitempty"`
	KEV     bool     `json:"kev,omitempty"`
	// Severity is OSV's, such as critical, when the advisory has one.
	Severity string `json:"severity,omitempty"`
}

var (
	appAdvisoryFeedsOnce sync.Once
	appAdvisoryFeeds     *advisoryFeeds
)

// appAdvisoryCache is where this machine keeps OSV's advisories and
// CISA's KEV, beside the teams.
func appAdvisoryCache() *advisoryFeeds {
	appAdvisoryFeedsOnce.Do(func() {
		appAdvisoryFeeds = &advisoryFeeds{dir: filepath.Join(filepath.Dir(appsDir()), "advisories")}
	})
	return appAdvisoryFeeds
}

// appDependencyAdvisories asks OSV about every package version the
// changes add, and KEV which of the advisories are known to be exploited.
// Tests replace it.
var appDependencyAdvisories = appLookupDependencyAdvisories

func appLookupDependencyAdvisories(projects []appDependencyProject) ([]appDependencyAdvisory, error) {
	type target struct{ name, version string }
	var targets []target
	seen := map[target]bool{}
	add := func(name, version string) {
		t := target{name, version}
		if name != "" && version != "" && !seen[t] {
			seen[t] = true
			targets = append(targets, t)
		}
	}
	for _, project := range projects {
		for _, entry := range project.LockAdded {
			if at := strings.LastIndex(entry, "@"); at > 0 {
				add(entry[:at], entry[at+1:])
			}
		}
		for _, entry := range project.LockChanged {
			if name, versions, ok := strings.Cut(entry, " "); ok {
				if _, after, ok := strings.Cut(versions, " → "); ok {
					add(name, after)
				}
			}
		}
	}
	if len(targets) == 0 {
		return nil, nil
	}
	queries := make([]osvQuery, len(targets))
	for i, t := range targets {
		queries[i] = osvQueryFor("npm", t.name, t.version)
	}
	results, err := osvQueryBatch(queries)
	if err != nil {
		return nil, err
	}
	feeds := appAdvisoryCache()
	kev, err := feeds.loadKEV(time.Now())
	if err != nil {
		return nil, err
	}
	records, err := osvVulns(filepath.Join(feeds.dir, "osv"), results)
	if err != nil {
		return nil, err
	}
	var advisories []appDependencyAdvisory
	for i, refs := range results {
		for _, ref := range refs {
			record := records[ref.ID]
			advisory := appDependencyAdvisory{Package: targets[i].name, Version: targets[i].version, ID: record.ID,
				Summary: record.Summary, Fixed: record.fixed("npm", targets[i].name), Severity: record.severity()}
			for _, cve := range record.cves() {
				advisory.KEV = advisory.KEV || kev[cve]
			}
			advisories = append(advisories, advisory)
		}
	}
	return advisories, nil
}

// appDependencyExploited is the packages with an advisory known to be
// exploited.
func appDependencyExploited(advisories []appDependencyAdvisory) []string {
	var names []string
	for _, advisory := range advisories {
		if advisory.KEV {
			names = append(names, fmt.Sprintf("%s %s (%s)", advisory.Package, advisory.Version, advisory.ID))
		}
	}
	return names
}
