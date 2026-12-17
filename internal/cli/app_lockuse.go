package cli

// Which of an app's npm packages production uses, and which only build
// it. A package the lockfile reaches only from devDependencies is a tool
// (a bundler, a test runner, a linter): installed to build the app, not
// code production's pages run. An exploited advisory in one doesn't
// freeze the app (app_advisories.go), unless a process in production's
// box runs from it (appProcessPackages).
//
// hi follows the lockfile from the project's own package.json files: the
// dependencies production needs, and apart, the devDependencies. A
// package reached from the first is live, one reached only from the
// second is build, and one it can't place is neither: hi treats it as
// live. When hi can't follow a dependency production needs, it can't
// tell for the whole lockfile, and says nothing.
//
// Spec: docs/specs/approved/hi_app_security_patch.md (part 1).

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// appLockUse is "live" or "build" for each name@version an npm lockfile
// installs, by the lockfile's file name; nil when hi can't tell. files are
// the repository's files, and read reads one of them: a workspace's
// package.json, for yarn.lock, which lists a workspace's dependencies and
// devDependencies as one.
func appLockUse(file, data string, files []string, read func(file string) (string, bool)) map[[2]string]string {
	switch path.Base(file) {
	case "package-lock.json", "npm-shrinkwrap.json":
		return appNpmLockUse(data)
	case "bun.lock":
		return appBunLockUse(data)
	case "yarn.lock":
		dir := path.Dir(file)
		return appYarnLockUse(data, appPackageJSONsUnder(files, dir), func(name string) (string, bool) { return read(path.Join(dir, name)) })
	case "pnpm-lock.yaml":
		return appPnpmLockUse(data)
	}
	return nil
}

// appPackageJSONsUnder are the package.json files in a folder and below,
// by their path from it, but none in node_modules.
func appPackageJSONsUnder(files []string, dir string) []string {
	var found []string
	for _, file := range files {
		rel := file
		if dir != "." {
			var ok bool
			if rel, ok = strings.CutPrefix(file, dir+"/"); !ok {
				continue
			}
		}
		if path.Base(rel) == "package.json" && !strings.Contains("/"+rel, "/node_modules/") {
			found = append(found, rel)
		}
	}
	return found
}

// appLockUseRank orders what a package can be when two places in a
// lockfile, or two lockfiles, say different things: live over unknown
// (""), unknown over build.
var appLockUseRank = map[string]int{"build": 0, "": 1, "live": 2}

// appLockUseMerge is what two answers for one package come to.
func appLockUseMerge(a, b string) string {
	if appLockUseRank[b] > appLockUseRank[a] {
		return b
	}
	return a
}

// ---------------------------------------------------------------------------
// following a lockfile from the project's dependencies

// appLockGraph is a lockfile's packages, by their key in it, and the
// project's own dependencies they are reached from.
type appLockGraph struct {
	nodes map[string]appLockNode
	roots []appLockStep
	// find is the key a dependency of the package at from resolves to
	// ("" from the project itself), "" when the lockfile has none.
	find func(from string, dep appLockDep) string
}

type appLockNode struct {
	name, version string
	deps          []appLockDep
	// local is one of the project's own workspaces: its dependencies are
	// read from its own package.json, as roots.
	local bool
}

type appLockDep struct {
	name, spec string
	// optional is an optional or peer dependency, which the lockfile may
	// not have (another platform's binary): nothing is lost without it.
	optional bool
	dev      bool // a project's devDependency
}

type appLockStep struct {
	from string
	dep  appLockDep
}

// appLockRoots are a package.json's dependencies as roots, from a key in
// the lockfile; a dependency on one of the project's workspaces is left
// out: the workspace is a root of its own.
func appLockRoots(from string, deps, optional, peer, dev map[string]string, spec func(string) string) []appLockStep {
	var roots []appLockStep
	for _, group := range []struct {
		deps     map[string]string
		optional bool
		dev      bool
	}{{deps, false, false}, {optional, true, false}, {peer, true, false}, {dev, false, true}} {
		for _, name := range sortedKeys(group.deps) {
			if appYarnLocal(group.deps[name]) {
				continue
			}
			roots = append(roots, appLockStep{from, appLockDep{name: name, spec: spec(group.deps[name]), optional: group.optional, dev: group.dev}})
		}
	}
	return roots
}

// uses follows the graph from its roots: live what production's
// dependencies reach, build what only the devDependencies do. nil when a
// dependency production needs isn't in the lockfile: what it would have
// reached is unknown, and might be anything.
func (g appLockGraph) uses() map[[2]string]string {
	reach := func(dev bool) (map[string]bool, bool) {
		seen := map[string]bool{}
		var queue []appLockStep
		for _, root := range g.roots {
			if root.dep.dev == dev {
				queue = append(queue, root)
			}
		}
		for len(queue) > 0 {
			step := queue[0]
			queue = queue[1:]
			key := g.find(step.from, step.dep)
			node, ok := g.nodes[key]
			if key == "" || !ok {
				if step.dep.optional || dev {
					continue
				}
				return nil, false
			}
			if seen[key] || node.local {
				continue
			}
			seen[key] = true
			for _, dep := range node.deps {
				queue = append(queue, appLockStep{key, dep})
			}
		}
		return seen, true
	}
	if len(g.roots) == 0 {
		return nil
	}
	live, ok := reach(false)
	if !ok {
		return nil
	}
	built, _ := reach(true)
	uses := map[[2]string]string{}
	for key, node := range g.nodes {
		if node.local || node.name == "" || node.version == "" {
			continue
		}
		use := ""
		switch {
		case live[key]:
			use = "live"
		case built[key]:
			use = "build"
		}
		id := [2]string{node.name, node.version}
		if old, seen := uses[id]; seen {
			use = appLockUseMerge(old, use)
		}
		uses[id] = use
	}
	for id, use := range uses {
		if use == "" {
			delete(uses, id)
		}
	}
	return uses
}

// ---------------------------------------------------------------------------
// each lockfile

// appNpmLockUse reads package-lock.json's own answer: npm marks a package
// only devDependencies reach "dev".
func appNpmLockUse(data string) map[[2]string]string {
	var lock struct {
		Packages map[string]struct {
			Name    string `json:"name"`
			Version string `json:"version"`
			Dev     bool   `json:"dev"`
			Link    bool   `json:"link"`
		} `json:"packages"`
	}
	if json.Unmarshal([]byte(data), &lock) != nil || len(lock.Packages) == 0 {
		return nil
	}
	uses := map[[2]string]string{}
	for key, entry := range lock.Packages {
		at := strings.LastIndex(key, "node_modules/")
		if at < 0 || entry.Link || entry.Version == "" {
			continue
		}
		id := [2]string{firstNonEmpty(entry.Name, key[at+len("node_modules/"):]), entry.Version}
		use := "live"
		if entry.Dev {
			use = "build"
		}
		if old, seen := uses[id]; seen {
			use = appLockUseMerge(old, use)
		}
		uses[id] = use
	}
	return uses
}

// appBunLockUse follows bun.lock: its workspaces' dependencies, and each
// package's. A package's dependency is the key under it ("vite/esbuild"),
// else under its parent, and so on up to the top ("esbuild"); a
// workspace's is under the workspace's name, else at the top.
func appBunLockUse(data string) map[[2]string]string {
	type deps struct {
		Name                 string            `json:"name"`
		Dependencies         map[string]string `json:"dependencies"`
		DevDependencies      map[string]string `json:"devDependencies"`
		OptionalDependencies map[string]string `json:"optionalDependencies"`
		PeerDependencies     map[string]string `json:"peerDependencies"`
	}
	var lock struct {
		Workspaces map[string]deps              `json:"workspaces"`
		Packages   map[string][]json.RawMessage `json:"packages"`
	}
	if json.Unmarshal(appStripTrailingCommas([]byte(data)), &lock) != nil {
		return nil
	}
	g := appLockGraph{nodes: map[string]appLockNode{}}
	for key, entry := range lock.Packages {
		var spec string
		if len(entry) == 0 || json.Unmarshal(entry[0], &spec) != nil {
			continue
		}
		at := strings.LastIndex(spec, "@")
		if at <= 0 {
			continue
		}
		node := appLockNode{name: spec[:at], version: spec[at+1:], local: appYarnLocal(spec[at+1:])}
		// The package's own fields are the first object after its name:
		// [name@version, registry, {…}, integrity], or [name@ref, {…}, …].
		for _, part := range entry[1:] {
			var info deps
			if len(part) > 0 && part[0] == '{' && json.Unmarshal(part, &info) == nil {
				node.deps = appLockDeps(info.Dependencies, info.OptionalDependencies, info.PeerDependencies)
				break
			}
		}
		g.nodes[key] = node
	}
	for _, dir := range sortedKeys(lock.Workspaces) {
		workspace := lock.Workspaces[dir]
		from := ""
		if dir != "" {
			from = workspace.Name
		}
		g.roots = append(g.roots, appLockRoots(from, workspace.Dependencies, workspace.OptionalDependencies, workspace.PeerDependencies, workspace.DevDependencies, func(spec string) string { return spec })...)
	}
	g.find = func(from string, dep appLockDep) string {
		parents := appBunKeyNames(from)
		for i := len(parents); i >= 0; i-- {
			key := strings.Join(append(slices.Clone(parents[:i]), dep.name), "/")
			if _, ok := g.nodes[key]; ok {
				return key
			}
		}
		return ""
	}
	return g.uses()
}

// appLockDeps are a package's dependencies, its optional and peer ones
// marked so; those on the project's own workspaces are left out.
func appLockDeps(deps, optional, peer map[string]string) []appLockDep {
	var list []appLockDep
	for _, group := range []struct {
		deps     map[string]string
		optional bool
	}{{deps, false}, {optional, true}, {peer, true}} {
		for _, name := range sortedKeys(group.deps) {
			if !appYarnLocal(group.deps[name]) {
				list = append(list, appLockDep{name: name, spec: group.deps[name], optional: group.optional})
			}
		}
	}
	return list
}

// appBunKeyNames splits a bun.lock key into the packages it goes through:
// "@babel/core/semver" is @babel/core, then semver.
func appBunKeyNames(key string) []string {
	if key == "" {
		return nil
	}
	var names []string
	parts := strings.Split(key, "/")
	for i := 0; i < len(parts); i++ {
		if strings.HasPrefix(parts[i], "@") && i+1 < len(parts) {
			names = append(names, parts[i]+"/"+parts[i+1])
			i++
			continue
		}
		names = append(names, parts[i])
	}
	return names
}

// appYarnLockUse follows yarn.lock from the project's package.json files:
// in Yarn 2 and later, each workspace the lockfile names; in Yarn 1, the
// one beside the lockfile and the workspaces it names. A dependency is
// the entry with its descriptor: name@range in Yarn 1, name@npm:range
// after. packages are the package.json files in the lockfile's folder and
// below, and read reads one by its path from there.
func appYarnLockUse(data string, packages []string, read func(file string) (string, bool)) map[[2]string]string {
	g := appLockGraph{nodes: map[string]appLockNode{}}
	descriptors := map[string]string{}
	var workspaces []string
	berry := false
	key, block, meta := "", "", ""
	var node appLockNode
	var ref string
	optional := map[string]bool{}
	flush := func() {
		if key == "" {
			return
		}
		if node.name == "" {
			node.name, ref = appYarnSpec(key)
		}
		node.local = appYarnLocal(ref)
		if dir, ok := strings.CutPrefix(ref, "workspace:"); ok {
			workspaces = append(workspaces, dir)
		}
		for i := range node.deps {
			node.deps[i].optional = node.deps[i].optional || optional[node.deps[i].name]
		}
		g.nodes[key] = node
		key, node, ref, optional = "", appLockNode{}, "", map[string]bool{}
	}
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if line[0] != ' ' {
			flush()
			block = ""
			if strings.HasPrefix(line, "__metadata") {
				berry = true
				continue
			}
			if strings.HasSuffix(line, ":") {
				for i, descriptor := range strings.Split(strings.TrimSuffix(line, ":"), ", ") {
					descriptor = strings.Trim(strings.TrimSpace(descriptor), `"'`)
					if i == 0 {
						key = descriptor
					}
					descriptors[descriptor] = key
				}
			}
			continue
		}
		if key == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		field := strings.TrimSpace(line)
		switch indent {
		case 2:
			block = ""
			if value, ok := strings.CutPrefix(field, "version"); ok && (strings.HasPrefix(value, " ") || strings.HasPrefix(value, ":")) {
				node.version = strings.Trim(strings.TrimSpace(strings.TrimPrefix(value, ":")), `"'`)
			} else if value, ok := strings.CutPrefix(field, "resolution: "); ok {
				node.name, ref = appYarnSpec(value)
			} else if strings.HasSuffix(field, ":") {
				block = strings.TrimSuffix(field, ":")
			}
		case 4:
			name, spec := appYarnField(field)
			switch block {
			case "dependencies", "optionalDependencies", "peerDependencies":
				node.deps = append(node.deps, appLockDep{name: name, spec: spec, optional: block != "dependencies"})
			case "dependenciesMeta":
				meta = name
			}
		case 6:
			if block == "dependenciesMeta" && strings.ReplaceAll(field, " ", "") == "optional:true" {
				optional[meta] = true
			}
		}
	}
	flush()
	// Yarn installs a patched package (its builtin fixes, as for
	// typescript) in its base's place: reaching the base reaches the
	// patch, "name@patch:name@npm%3A^1#…".
	for descriptor, key := range descriptors {
		name, ref := appYarnSpec(descriptor)
		inner, ok := strings.CutPrefix(ref, "patch:")
		if !ok {
			continue
		}
		inner, _, _ = strings.Cut(inner, "#")
		base, err := url.PathUnescape(inner)
		if baseKey, found := descriptors[base]; err == nil && found && baseKey != key {
			node := g.nodes[baseKey]
			node.deps = append(node.deps, appLockDep{name: name, spec: ref, optional: true})
			g.nodes[baseKey] = node
		}
	}
	// The project's own package.json files, with their dependencies apart
	// from their devDependencies.
	var dirs []string
	if berry {
		dirs = workspaces
	} else {
		dirs = []string{"."}
		text, ok := read("package.json")
		if !ok {
			return nil
		}
		var root struct {
			Workspaces json.RawMessage `json:"workspaces"`
		}
		json.Unmarshal([]byte(text), &root)
		patterns := appYarnWorkspacePatterns(root.Workspaces)
		for _, pattern := range patterns {
			if strings.Contains(pattern, "**") {
				return nil // a pattern path.Match can't follow: some workspaces would be missed
			}
			for _, file := range packages {
				if dir := path.Dir(file); dir != "." && !slices.Contains(dirs, dir) {
					if matched, _ := path.Match(path.Clean(pattern), dir); matched {
						dirs = append(dirs, dir)
					}
				}
			}
		}
	}
	if len(dirs) == 0 {
		return nil
	}
	for _, dir := range dirs {
		text, ok := read(path.Join(dir, "package.json"))
		if !ok {
			return nil
		}
		var pkg struct {
			Dependencies         map[string]string `json:"dependencies"`
			DevDependencies      map[string]string `json:"devDependencies"`
			OptionalDependencies map[string]string `json:"optionalDependencies"`
			PeerDependencies     map[string]string `json:"peerDependencies"`
		}
		if json.Unmarshal([]byte(text), &pkg) != nil {
			return nil
		}
		g.roots = append(g.roots, appLockRoots("", pkg.Dependencies, pkg.OptionalDependencies, pkg.PeerDependencies, pkg.DevDependencies, func(spec string) string {
			// Yarn 2 and later name a package's range with its protocol.
			if berry && !strings.Contains(spec, ":") {
				return "npm:" + spec
			}
			return spec
		})...)
	}
	g.find = func(_ string, dep appLockDep) string { return descriptors[dep.name+"@"+dep.spec] }
	return g.uses()
}

// appYarnField splits a dependency's line: `name "^1"` in Yarn 1,
// `name: "npm:^1"` after, a scoped name in quotes.
func appYarnField(field string) (name, spec string) {
	rest := ""
	if strings.HasPrefix(field, `"`) {
		end := strings.Index(field[1:], `"`) + 1
		if end <= 0 {
			return field, ""
		}
		name, rest = field[1:end], field[end+1:]
	} else if at := strings.IndexAny(field, ": "); at > 0 {
		name, rest = field[:at], field[at:]
	} else {
		return strings.TrimSuffix(field, ":"), ""
	}
	rest = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), ":"))
	return name, strings.Trim(rest, `"'`)
}

// appYarnWorkspacePatterns are package.json's workspaces: a list, or
// {"packages": [...]}.
func appYarnWorkspacePatterns(raw json.RawMessage) []string {
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		return list
	}
	var object struct {
		Packages []string `json:"packages"`
	}
	json.Unmarshal(raw, &object)
	return object.Packages
}

// appPnpmLockUse reads pnpm-lock.yaml. Before version 9, pnpm marks each
// package dev: true when only devDependencies reach it, dev: false when
// only dependencies do, and leaves it out when both do. From version 9 hi
// follows it: each importer's dependencies, then the snapshots'.
func appPnpmLockUse(data string) map[[2]string]string {
	type entry struct {
		key   string
		dev   string
		deps  []appLockDep
		block string
	}
	var (
		version, section, importer, group, dep string
		entries                                []*entry
		current                                *entry
		roots                                  []appLockStep
	)
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") || strings.HasPrefix(strings.TrimSpace(line), "- ") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		key, value := appPnpmField(strings.TrimSpace(line))
		if indent == 0 {
			section, current = key, nil
			if key == "lockfileVersion" {
				version = value
			}
			continue
		}
		switch section {
		case "importers":
			switch indent {
			case 2:
				importer = key
			case 4:
				group = key
			case 6:
				dep = key
				if value != "" { // version 5's "name: 1.2.3"
					roots = appPnpmRoot(roots, importer, group, dep, value)
				}
			case 8:
				if key == "version" {
					roots = appPnpmRoot(roots, importer, group, dep, value)
				}
			}
		case "packages", "snapshots":
			switch indent {
			case 2:
				current = &entry{key: strings.TrimPrefix(key, "/")}
				if section == "snapshots" || !strings.HasPrefix(version, "9") {
					entries = append(entries, current)
				}
			case 4:
				if current == nil {
					continue
				}
				current.block = ""
				if key == "dev" {
					current.dev = value
				} else if value == "" {
					current.block = key
				}
			case 6:
				if current != nil && (current.block == "dependencies" || current.block == "optionalDependencies") {
					current.deps = append(current.deps, appLockDep{name: key, spec: value, optional: current.block == "optionalDependencies"})
				}
			}
		}
	}
	slashes := strings.HasPrefix(version, "5")
	if !strings.HasPrefix(version, "9") {
		uses := map[[2]string]string{}
		for _, entry := range entries {
			name, ver := appPnpmKey(entry.key, slashes)
			if name == "" {
				continue
			}
			use := "live"
			if entry.dev == "true" {
				use = "build"
			}
			id := [2]string{name, ver}
			if old, seen := uses[id]; seen {
				use = appLockUseMerge(old, use)
			}
			uses[id] = use
		}
		if len(uses) == 0 {
			return nil
		}
		return uses
	}
	g := appLockGraph{nodes: map[string]appLockNode{}, roots: roots}
	for _, entry := range entries {
		name, ver := appPnpmKey(entry.key, false)
		g.nodes[entry.key] = appLockNode{name: name, version: ver, deps: entry.deps}
	}
	g.find = func(_ string, dep appLockDep) string {
		if strings.HasPrefix(dep.spec, "link:") || strings.HasPrefix(dep.spec, "file:") {
			return ""
		}
		// An alias names its package: "real@1.2.3".
		if at := strings.LastIndex(strings.SplitN(dep.spec, "(", 2)[0], "@"); at > 0 {
			return dep.spec
		}
		return dep.name + "@" + dep.spec
	}
	return g.uses()
}

// appPnpmRoot adds an importer's dependency as a root; one on another of
// the project's folders (link:) isn't a package.
func appPnpmRoot(roots []appLockStep, importer, group, name, version string) []appLockStep {
	if strings.HasPrefix(version, "link:") || strings.HasPrefix(version, "file:") {
		return roots
	}
	switch group {
	case "dependencies", "optionalDependencies", "devDependencies":
		return append(roots, appLockStep{"", appLockDep{name: name, spec: version, optional: group == "optionalDependencies", dev: group == "devDependencies"}})
	}
	return roots
}

// appPnpmField splits a line of pnpm-lock.yaml into its key and value,
// either maybe in quotes.
func appPnpmField(field string) (key, value string) {
	if strings.HasPrefix(field, "'") || strings.HasPrefix(field, `"`) {
		end := strings.Index(field[1:], field[:1]) + 1
		if end > 0 {
			key, value = field[1:end], strings.TrimPrefix(field[end+1:], ":")
			return key, strings.Trim(strings.TrimSpace(value), `'"`)
		}
	}
	key, value, _ = strings.Cut(field, ":")
	return key, strings.Trim(strings.TrimSpace(value), `'"`)
}

// appPnpmKey is a pnpm package key's name and version: /name/1.2.3_peers
// in version 5, /name@1.2.3(peers) in 6, name@1.2.3(peers) in 9; "" for
// a package from a folder or a tarball's address.
func appPnpmKey(key string, slashes bool) (name, version string) {
	key = strings.TrimPrefix(key, "/")
	if at := strings.Index(key, "("); at > 0 {
		key = key[:at]
	}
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
	if name == "" || version == "" || version[0] < '0' || version[0] > '9' {
		return "", ""
	}
	return name, version
}

// ---------------------------------------------------------------------------
// what production's box runs

const (
	// appProcessesEvery is how often hi lists production's processes.
	appProcessesEvery = 5 * time.Minute
	// appProcessLived is how long a process has run before it counts: a
	// server, not the build a box may run as it starts.
	appProcessLived = 10 * time.Minute
	// appProcessesFresh is how old a list the watcher still goes by.
	appProcessesFresh = 15 * time.Minute
)

// apiWatchProcesses are the npm packages processes in production's box
// run from, as hi saw them in Box at Checked.
type apiWatchProcesses struct {
	Checked  time.Time `json:"checked"`
	Box      string    `json:"box"`
	Packages []string  `json:"packages,omitempty"`
}

// fresh says the watcher can go by the list: an old one, or none, may
// miss a server that started since.
func (p *apiWatchProcesses) fresh(now time.Time) bool {
	return p != nil && !p.Checked.IsZero() && now.Sub(p.Checked) < appProcessesFresh
}

// appBoxProcess is a process in a box: how long it has run, and its
// command line.
type appBoxProcess struct {
	age  time.Duration
	args string
}

// appBoxProcesses lists a box's processes, with Podman's top. Docker's
// takes ps's options instead, and fails here: hi then can't tell.
func appBoxProcesses(container string) ([]appBoxProcess, error) {
	out, err := appWatchEngine("top", container, "etime", "args")
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if !strings.HasPrefix(strings.TrimSpace(lines[0]), "ELAPSED") {
		return nil, fmt.Errorf("an unknown list of processes: %q", lines[0])
	}
	var processes []appBoxProcess
	for _, line := range lines[1:] {
		age, args, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok {
			continue
		}
		lived, err := time.ParseDuration(age)
		if err != nil {
			lived = 24 * time.Hour // counted: hi can't tell it just started
		}
		processes = append(processes, appBoxProcess{lived, strings.TrimSpace(args)})
	}
	return processes, nil
}

// appProcessPackages are the npm packages that processes run from, once
// they have run appProcessLived: a path in node_modules on the command
// line ("node /app/node_modules/vite/bin/vite.js"). A .bin link is
// followed in app, the folder the box has at /app.
func appProcessPackages(processes []appBoxProcess, app string) []string {
	var packages []string
	for _, process := range processes {
		if process.age < appProcessLived {
			continue
		}
		for _, token := range strings.FieldsFunc(process.args, func(r rune) bool { return r == ' ' || r == '=' || r == '\'' || r == '"' || r == ',' }) {
			if name := appProcessPackage(token, app); name != "" && !slices.Contains(packages, name) && len(packages) < 100 {
				packages = append(packages, name)
			}
		}
	}
	sort.Strings(packages)
	return packages
}

// appProcessPackage is the package a path in node_modules is in, "" for
// none.
func appProcessPackage(token, app string) string {
	at := strings.LastIndex(token, "node_modules/")
	if at < 0 {
		return ""
	}
	rest := token[at+len("node_modules/"):]
	if bin, ok := strings.CutPrefix(rest, ".bin/"); ok {
		bin, _, _ = strings.Cut(bin, "/")
		if bin == "" {
			return ""
		}
		if host := appBoxHostPath(token[:at+len("node_modules/.bin/")+len(bin)], app); host != "" {
			if target, err := os.Readlink(host); err == nil {
				if !filepath.IsAbs(target) {
					target = filepath.Join(filepath.Dir(host), target)
				}
				if name := appProcessPackage(filepath.ToSlash(target), ""); name != "" {
					return name
				}
			}
		}
		return bin // most tools' command is their package's name
	}
	parts := strings.Split(rest, "/")
	switch {
	case parts[0] == "" || strings.HasPrefix(parts[0], "."):
		return ""
	case strings.HasPrefix(parts[0], "@"):
		if len(parts) < 2 || parts[1] == "" {
			return ""
		}
		return parts[0] + "/" + parts[1]
	}
	return parts[0]
}

// appBoxHostPath is where a path in an app's box is on the machine: in
// app, which the box has at /app and starts in. "" for any other.
func appBoxHostPath(boxPath, app string) string {
	if app == "" {
		return ""
	}
	rel, ok := strings.CutPrefix(boxPath, "/app/")
	if !ok {
		if strings.HasPrefix(boxPath, "/") {
			return ""
		}
		rel = boxPath
	}
	host := filepath.Join(app, rel)
	if !strings.HasPrefix(host, filepath.Clean(app)+string(filepath.Separator)) {
		return ""
	}
	return host
}

// appProductionProcesses lists what production's box runs from, every
// appProcessesEvery, and at once in a new box; nil when hi can't look.
// state keeps the last list.
func appProductionProcesses(state *appWatchState, probe appWatchProbe, slot appPreview, now time.Time) *apiWatchProcesses {
	if probe.processes == nil || slot.Container == "" {
		return nil
	}
	sameBox := state.Processes == nil || state.Processes.Box == slot.Container
	if sameBox && now.Sub(state.ProcessesTried) < appProcessesEvery {
		return state.Processes
	}
	state.ProcessesTried = now.UTC()
	processes, err := probe.processes(slot.Container)
	if err != nil {
		state.Processes = nil
		return nil
	}
	state.Processes = &apiWatchProcesses{Checked: now.UTC(), Box: slot.Container, Packages: appProcessPackages(processes, slot.App)}
	return state.Processes
}
