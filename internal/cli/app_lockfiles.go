package cli

// What a project's lockfiles pin, read from git as text without running
// anything: for the bill of materials, the dependency review, and hi app
// adopt's summary.
//
// A bill that reads none of an app's lockfiles is blind to the app's own
// packages: no advisory is matched against them, and the weekly look at
// production's box would find every installed package missing from the
// bill. So hi reads every common lockfile, and says what it can't read
// (appLockCoverage) rather than leaving a gap nobody sees.
//
// Spec: docs/specs/approved/hi_watch.md (bills of materials).

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

// appLockReader reads one kind of lockfile: its packages, and the
// requirements it names without an exact version.
type appLockReader struct {
	ecosystem string // as OSV names it
	kind      string // the purl type
	read      func(data string) (packages [][2]string, loose []string)
}

func appLockPairs(read func(string) [][2]string) func(string) ([][2]string, []string) {
	return func(data string) ([][2]string, []string) { return read(data), nil }
}

// appLockfiles are the lockfiles hi reads, by file name, per ecosystem.
var appLockfiles = map[string]appLockReader{
	"bun.lock":            {"npm", "npm", appLockPairs(func(data string) [][2]string { return appLockMapPairs(appLockPackages("bun.lock", data)) })},
	"package-lock.json":   {"npm", "npm", appLockPairs(func(data string) [][2]string { return appLockMapPairs(appLockPackages("package-lock.json", data)) })},
	"npm-shrinkwrap.json": {"npm", "npm", appLockPairs(func(data string) [][2]string { return appLockMapPairs(appLockPackages("package-lock.json", data)) })},
	"yarn.lock":           {"npm", "npm", appLockPairs(appYarnLockPackages)},
	"pnpm-lock.yaml":      {"npm", "npm", appLockPairs(appPnpmLockPackages)},
	"uv.lock":             {"PyPI", "pypi", appLockPairs(appTOMLLockPackages)},
	"poetry.lock":         {"PyPI", "pypi", appLockPairs(appTOMLLockPackages)},
	"pdm.lock":            {"PyPI", "pypi", appLockPairs(appTOMLLockPackages)},
	"Pipfile.lock":        {"PyPI", "pypi", appLockPairs(appPipfileLockPackages)},
	"requirements.txt":    {"PyPI", "pypi", appRequirementsPackages}, // and requirements-*.txt, requirements/*.txt
	"go.mod":              {"Go", "golang", appLockPairs(appGoModRequires)},
	"Cargo.lock":          {"crates.io", "cargo", appLockPairs(appTOMLLockPackages)},
}

// appLockfileNames are the lockfiles hi reads for an ecosystem, for
// people: "yarn.lock, pnpm-lock.yaml, …".
func appLockfileNames(ecosystem string) string {
	var names []string
	for name, reader := range appLockfiles {
		if reader.ecosystem == ecosystem {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// appLockfileFor is the reader for a file in the repository, by its path:
// a requirements file may be requirements-dev.txt or requirements/base.txt.
func appLockfileFor(file string) (appLockReader, bool) {
	if strings.Contains("/"+file, "/node_modules/") || strings.Contains("/"+file, "/.venv/") {
		return appLockReader{}, false
	}
	base := path.Base(file)
	if reader, ok := appLockfiles[base]; ok {
		return reader, true
	}
	if strings.HasSuffix(base, ".txt") && (strings.HasPrefix(base, "requirements") || path.Base(path.Dir(file)) == "requirements") {
		return appLockfiles["requirements.txt"], true
	}
	return appLockReader{}, false
}

// appManifestEcosystem is the ecosystem a file declares dependencies in
// without pinning them, when it does: what needs a lockfile beside it.
func appManifestEcosystem(file, data string) string {
	if strings.Contains("/"+file, "/node_modules/") || strings.Contains("/"+file, "/.venv/") {
		return ""
	}
	switch path.Base(file) {
	case "package.json":
		var pkg struct {
			Dependencies    map[string]string `json:"dependencies"`
			DevDependencies map[string]string `json:"devDependencies"`
		}
		if json.Unmarshal([]byte(data), &pkg) == nil && len(pkg.Dependencies)+len(pkg.DevDependencies) > 0 {
			return "npm"
		}
	case "pyproject.toml":
		// One that only configures tools (black, ruff) installs nothing.
		if strings.Contains(data, "dependencies") || strings.Contains(data, "[tool.poetry") {
			return "PyPI"
		}
	case "setup.py", "setup.cfg", "Pipfile":
		return "PyPI"
	case "Cargo.toml":
		return "crates.io"
	}
	return ""
}

// appLockCoverage reads every lockfile in a commit: the packages, as the
// bill lists them; the lockfiles it read, with how many packages each
// pins; and what it couldn't see, an ecosystem at a time ("npm:
// package.json, and no lockfile hi reads …").
func appLockCoverage(repo, commit string) (components []cdxComponent, read, uncovered []string) {
	seen := map[string]bool{}
	// uses is each npm package's use (app_lockuse.go), by its ref: "" when
	// a lockfile can't tell, which outranks build.
	uses := map[string]string{}
	pinned := map[string]int{}
	manifests := map[string][]string{}
	var loose []string
	files := strings.Split(boxGit(repo, "ls-tree", "-r", "--name-only", commit), "\n")
	for _, file := range files {
		if file == "" {
			continue
		}
		if reader, ok := appLockfileFor(file); ok {
			data, ok := appGitShow(repo, commit, file)
			if !ok {
				continue
			}
			packages, unpinned := reader.read(data)
			var lockUses map[[2]string]string
			if reader.ecosystem == "npm" {
				lockUses = appLockUse(file, data, files, func(name string) (string, bool) { return appGitShow(repo, commit, name) })
			}
			for _, pkg := range packages {
				component := appBomPackage("app", reader.ecosystem, reader.kind, pkg[0], pkg[1])
				if reader.ecosystem == "npm" {
					use := lockUses[pkg]
					if old, ok := uses[component.Ref]; ok {
						use = appLockUseMerge(old, use)
					}
					uses[component.Ref] = use
				}
				if !seen[component.Ref] {
					seen[component.Ref] = true
					components = append(components, component)
				}
			}
			pinned[reader.ecosystem] += len(packages)
			if len(packages) > 0 {
				read = append(read, fmt.Sprintf("%s (%s)", file, appPlural(len(packages), "package")))
			}
			if len(unpinned) > 0 {
				loose = append(loose, fmt.Sprintf("%s: %s doesn't pin %s; pin them (uv pip compile) or add uv.lock", reader.ecosystem, file, appShortList(unpinned, 5)))
			}
			continue
		}
		switch path.Base(file) {
		case "package.json", "pyproject.toml", "setup.py", "setup.cfg", "Pipfile", "Cargo.toml":
			data, _ := appGitShow(repo, commit, file)
			if ecosystem := appManifestEcosystem(file, data); ecosystem != "" {
				manifests[ecosystem] = append(manifests[ecosystem], file)
			}
		}
	}
	for i := range components {
		if use := uses[components[i].Ref]; use != "" {
			components[i].Properties = append(components[i].Properties, cdxProperty{bomUse, use})
		}
	}
	for _, ecosystem := range sortedKeys(manifests) {
		if pinned[ecosystem] == 0 {
			uncovered = append(uncovered, fmt.Sprintf("%s: %s, and no lockfile hi reads (%s)", ecosystem, appShortList(manifests[ecosystem], 3), appLockfileNames(ecosystem)))
		}
	}
	return components, read, append(uncovered, loose...)
}

// appLockMapPairs flattens name → versions to sorted pairs.
func appLockMapPairs(packages map[string][]string) [][2]string {
	var pairs [][2]string
	for _, name := range sortedKeys(packages) {
		for _, version := range packages[name] {
			pairs = append(pairs, [2]string{name, version})
		}
	}
	return pairs
}

// appYarnLockPackages reads yarn.lock, Yarn 1's format or the YAML of
// Yarn 2 and later. An entry's package is its resolution's (Yarn 2+),
// which names an alias's real package, else its key's; the project's own
// workspaces and folders aren't packages.
func appYarnLockPackages(data string) [][2]string {
	var packages [][2]string
	key, name, version, local := "", "", "", false
	flush := func() {
		if key != "" && version != "" && !local {
			if name == "" {
				var ref string
				name, ref = appYarnSpec(strings.Split(key, ",")[0])
				local = appYarnLocal(ref)
			}
			if name != "" && !local {
				packages = append(packages, [2]string{name, version})
			}
		}
		key, name, version, local = "", "", "", false
	}
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if line[0] != ' ' {
			flush()
			if strings.HasSuffix(line, ":") && !strings.HasPrefix(line, "__metadata") {
				key = strings.TrimSuffix(line, ":")
			}
			continue
		}
		// An entry's own fields are two spaces in; its dependencies four.
		if key == "" || strings.HasPrefix(line, "   ") {
			continue
		}
		field := strings.TrimSpace(line)
		if value, ok := strings.CutPrefix(field, "version"); ok && (strings.HasPrefix(value, " ") || strings.HasPrefix(value, ":")) {
			version = strings.Trim(strings.TrimSpace(strings.TrimPrefix(value, ":")), `"'`)
		} else if value, ok := strings.CutPrefix(field, "resolution: "); ok {
			var ref string
			name, ref = appYarnSpec(value)
			local = appYarnLocal(ref)
		}
	}
	flush()
	return packages
}

// appYarnSpec splits a descriptor (name@range, @scope/name@npm:1.2.3,
// alias@npm:real@^1) into its package's name and the rest.
func appYarnSpec(spec string) (name, ref string) {
	spec = strings.Trim(strings.TrimSpace(spec), `"'`)
	at := strings.Index(spec[min(1, len(spec)):], "@") + 1
	if at <= 0 {
		return spec, ""
	}
	name, ref = spec[:at], spec[at+1:]
	if rest, ok := strings.CutPrefix(ref, "npm:"); ok {
		if alias := strings.Index(rest[min(1, len(rest)):], "@") + 1; alias > 0 {
			return rest[:alias], "npm:" + rest[alias+1:]
		}
	}
	return name, ref
}

// appYarnLocal says a reference is the project's own code, not a package.
func appYarnLocal(ref string) bool {
	for _, protocol := range []string{"workspace:", "link:", "portal:", "file:", "exec:"} {
		if strings.HasPrefix(ref, protocol) {
			return true
		}
	}
	return false
}

// appPnpmLockPackages reads pnpm-lock.yaml's packages: keyed
// /name/1.2.3_peers in version 5, /name@1.2.3(peers) in 6, and
// name@1.2.3 in 9. A package from a folder or a tarball's address has no
// version an advisory could name, and is left out.
func appPnpmLockPackages(data string) [][2]string {
	var packages [][2]string
	slashes, in := false, false
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimRight(line, "\r")
		if version, ok := strings.CutPrefix(line, "lockfileVersion:"); ok {
			version = strings.Trim(strings.TrimSpace(version), `'"`)
			slashes = strings.HasPrefix(version, "5")
			continue
		}
		if line != "" && line[0] != ' ' {
			in = strings.TrimSpace(line) == "packages:"
			continue
		}
		if !in || !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "   ") || !strings.HasSuffix(line, ":") {
			continue
		}
		key := strings.TrimPrefix(strings.Trim(strings.TrimSuffix(strings.TrimSpace(line), ":"), `'"`), "/")
		if at := strings.Index(key, "("); at > 0 {
			key = key[:at]
		}
		var name, version string
		if slashes {
			if at := strings.LastIndex(key, "/"); at > 0 {
				name, version = key[:at], key[at+1:]
				if peers := strings.Index(version, "_"); peers > 0 {
					version = version[:peers]
				}
			}
		} else if at := strings.LastIndex(key, "@"); at > 0 {
			name, version = key[:at], key[at+1:]
		}
		if name != "" && version != "" && version[0] >= '0' && version[0] <= '9' {
			packages = append(packages, [2]string{name, version})
		}
	}
	return packages
}

// appTOMLLockPackages reads the [[package]] tables' names and versions:
// uv.lock, poetry.lock, pdm.lock, and Cargo.lock all keep them so.
func appTOMLLockPackages(data string) [][2]string {
	var packages [][2]string
	name, version, inPackage := "", "", false
	flush := func() {
		if inPackage && name != "" && version != "" {
			packages = append(packages, [2]string{name, version})
		}
		name, version = "", ""
	}
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "["):
			flush()
			inPackage = line == "[[package]]"
		case inPackage && strings.HasPrefix(line, "name = "):
			name = strings.Trim(strings.TrimPrefix(line, "name = "), `"`)
		case inPackage && strings.HasPrefix(line, "version = "):
			version = strings.Trim(strings.TrimPrefix(line, "version = "), `"`)
		}
	}
	flush()
	return packages
}

// appPipfileLockPackages reads Pipfile.lock's default and develop
// packages, pinned "==1.2.3".
func appPipfileLockPackages(data string) [][2]string {
	var lock map[string]json.RawMessage
	if json.Unmarshal([]byte(data), &lock) != nil {
		return nil
	}
	var packages [][2]string
	for _, group := range []string{"default", "develop"} {
		var entries map[string]struct {
			Version string `json:"version"`
		}
		json.Unmarshal(lock[group], &entries)
		for _, name := range sortedKeys(entries) {
			if version, ok := strings.CutPrefix(entries[name].Version, "=="); ok && version != "" {
				packages = append(packages, [2]string{name, version})
			}
		}
	}
	return packages
}

var appRequirementName = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*)\s*(\[[^\]]*\])?\s*(.*)$`)

// appRequirementsPackages reads a requirements file's pinned packages
// (name==1.2.3, as pip freeze and uv pip compile write them), and the
// names it requires without an exact version. Options, includes (-r),
// and addresses are skipped.
func appRequirementsPackages(data string) (packages [][2]string, loose []string) {
	for _, line := range strings.Split(strings.ReplaceAll(data, "\\\n", " "), "\n") {
		if at := strings.Index(line, " #"); at >= 0 {
			line = line[:at]
		}
		line, _, _ = strings.Cut(line, ";")   // environment markers
		line, _, _ = strings.Cut(line, " --") // --hash=…
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-") || strings.Contains(line, "://") || strings.Contains(line, "/") {
			continue
		}
		match := appRequirementName.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		name, spec := match[1], strings.TrimSpace(match[3])
		if version, ok := strings.CutPrefix(spec, "=="); ok && !strings.ContainsAny(version, ",*<>!~ ") {
			packages = append(packages, [2]string{name, strings.TrimPrefix(version, "=")})
		} else {
			loose = append(loose, name)
		}
	}
	return packages, loose
}
