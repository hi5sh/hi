package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

func appTestBomTools() appBomMachine {
	return appBomMachine{
		image: func(image string) (appImageList, error) {
			if image == appHindsightImage() {
				return appImageList{ID: "sha256:hind", OS: "debian", Release: "12", Packages: [][4]string{{"glibc", "2.36-9", "libc6", "2.36-9"}}}, nil
			}
			return appImageList{ID: "sha256:abc", Digest: "sha256:def", OS: "ubuntu", Release: "24.04",
				Packages: [][4]string{{"openssl", "3.0.13-0ubuntu3.5", "libssl3t64", "3.0.13-0ubuntu3.5"}, {"curl", "8.5.0-2ubuntu10.6", "curl", "8.5.0-2ubuntu10.6"}},
				Runtimes: map[string]string{"bun": "1.4.3", "node": "24.21.0"}}, nil
		},
		tool: func(name string, args ...string) string {
			if name == "claude" {
				return "2.6.1"
			}
			return ""
		},
		baseImage: func() string { return "localhost/hi-box:9be3b547a8a7" },
	}
}

func TestAppBomListsWhatProductionRuns(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	os.WriteFile(filepath.Join(b.repo, "bun.lock"), []byte(`{"lockfileVersion": 1, "packages": {"react": ["react@19.3.0", "", {}, "sha512-a"], "@biomejs/biome": ["@biomejs/biome@2.5.15", "", {}, "sha512-b"],},}`), 0o644)
	os.MkdirAll(filepath.Join(b.repo, "tools"), 0o755)
	os.WriteFile(filepath.Join(b.repo, "tools", "uv.lock"), []byte("version = 1\n\n[[package]]\nname = \"httpx\"\nversion = \"0.28.1\"\n\n[package.dependencies]\nname = \"x\"\n"), 0o644)
	os.WriteFile(filepath.Join(b.repo, "go.mod"), []byte("module example.com/x\n\ngo 1.26\n\nrequire (\n\tgolang.org/x/net v0.40.0 // indirect\n)\n"), 0o644)
	exec.Command("git", "-C", b.repo, "add", "-A").Run()
	exec.Command("git", "-C", b.repo, "commit", "-q", "-m", "lockfiles").Run()
	commit := boxGit(b.repo, "rev-parse", "HEAD")
	saveAppVersions("payments", appVersions{Production: 4, Releases: []appRelease{{Version: 4, Commit: commit}}})

	path, version, err := appProductionBom("payments", appTestBomTools())
	if err != nil || version != "v4" || path != appBomPath("payments", "v4") {
		t.Fatal(path, version, err)
	}
	var bom cdxBom
	data, _ := os.ReadFile(path)
	if err := json.Unmarshal(data, &bom); err != nil || bom.Format != "CycloneDX" || bom.Spec != "1.6" || bom.Metadata.Component.Version != "v4" {
		t.Fatalf("%v %+v", err, bom.Metadata)
	}
	byPurl := map[string]cdxComponent{}
	for _, component := range bom.Components {
		byPurl[component.Purl] = component
	}
	for purl, want := range map[string][3]string{
		"pkg:npm/react@19.3.0":                                            {"app", "npm", "react"},
		"pkg:npm/%40biomejs/biome@2.5.15":                                 {"app", "npm", "@biomejs/biome"},
		"pkg:pypi/httpx@0.28.1":                                           {"app", "PyPI", "httpx"},
		"pkg:golang/golang.org/x/net@v0.40.0":                             {"app", "Go", "golang.org/x/net"},
		"pkg:deb/ubuntu/libssl3t64@3.0.13-0ubuntu3.5?distro=ubuntu-24.04": {"image:base", "Ubuntu:24.04:LTS", "openssl"},
		"pkg:npm/%40anthropic-ai/claude-code@2.6.1":                       {"agent", "npm", "@anthropic-ai/claude-code"},
	} {
		component, ok := byPurl[purl]
		if !ok || component.property(bomPart) != want[0] || component.property(bomOSVSystem) != want[1] || component.property(bomOSVName) != want[2] {
			t.Errorf("%s: %+v", purl, component)
		}
	}
	if !strings.Contains(string(data), `"name": "bun"`) || !strings.Contains(string(data), "OpenRouter") || !strings.Contains(string(data), `"hi:commit"`) {
		t.Fatal("no runtimes or services")
	}
	// Made once per release; the digest names it.
	again, _, _ := appProductionBom("payments", appTestBomTools())
	if appBomDigest(again) != appBomDigest(path) || !strings.HasPrefix(appBomDigest(path), "sha256:") {
		t.Fatal("made twice")
	}
	// hi app rebuild built the base image again: the bill is made again,
	// with the new image's packages.
	before := appBomDigest(path)
	tools := appTestBomTools()
	list := tools.image
	tools.image = func(image string) (appImageList, error) {
		got, err := list(image)
		if image == tools.baseImage() {
			got.ID, got.Packages = "sha256:rebuilt", [][4]string{{"openssl", "3.0.13-0ubuntu3.6", "libssl3t64", "3.0.13-0ubuntu3.6"}}
		}
		return got, err
	}
	rebuilt, _, _ := appProductionBom("payments", tools)
	data, _ = os.ReadFile(rebuilt)
	if appBomDigest(rebuilt) == before || !strings.Contains(string(data), "sha256:rebuilt") || !strings.Contains(string(data), "3.0.13-0ubuntu3.6") {
		t.Fatal("the bill names the old image")
	}
}

// After hi app rebuild production's box runs the old image for a few
// minutes, and another app's until hi app up: the bill lists what the box
// runs, and moves when the box does.
func TestAppBomFollowsTheImageProductionRuns(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	exec.Command("git", "-C", b.repo, "commit", "-q", "--allow-empty", "-m", "x").Run()
	saveAppVersions("payments", appVersions{Production: 4, Releases: []appRelease{{Version: 4, Commit: boxGit(b.repo, "rev-parse", "HEAD")}}})
	tools := appTestBomTools()
	list := tools.image
	tools.image = func(image string) (appImageList, error) {
		got, err := list(image)
		switch image {
		case tools.baseImage(), "sha256:rebuilt", "rebuilt":
			got.ID, got.Packages = "sha256:rebuilt", [][4]string{{"openssl", "3.0.13-0ubuntu3.6", "libssl3t64", "3.0.13-0ubuntu3.6"}}
		case "sha256:old":
			got.ID = "sha256:old"
		}
		return got, err
	}
	running := "sha256:old"
	tools.running = func(team string) string { return running }
	path, _, err := appProductionBom("payments", tools)
	data, _ := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "sha256:old") || strings.Contains(string(data), "3.0.13-0ubuntu3.6") || !strings.Contains(string(data), "localhost/hi-box") {
		t.Fatal("the bill lists the rebuilt image production doesn't run yet", err)
	}
	if appBomMoved("payments", path, tools) {
		t.Fatal("made again while production runs the same image")
	}
	// Production moved to the new image.
	running = "rebuilt"
	if !appBomMoved("payments", path, tools) {
		t.Fatal("the bill stays on the old image")
	}
	path, _, _ = appProductionBom("payments", tools)
	data, _ = os.ReadFile(path)
	if !strings.Contains(string(data), "3.0.13-0ubuntu3.6") {
		t.Fatal("the bill doesn't list the new image's packages")
	}
	running = "sha256:rebuilt"
	if appBomMoved("payments", path, tools) {
		t.Fatal("made again for the same image")
	}
}

func TestAppBomParsers(t *testing.T) {
	for in, want := range map[[2]string]string{{"ubuntu", "24.04"}: "Ubuntu:24.04:LTS", {"ubuntu", "26.04"}: "Ubuntu:26.04:LTS", {"ubuntu", "25.10"}: "Ubuntu:25.10", {"debian", "12.7"}: "Debian:12", {"alpine", "3.20.3"}: "Alpine:v3.20"} {
		if got := appOSVEcosystem(in[0], in[1]); got != want {
			t.Errorf("%v: %s", in, got)
		}
	}
	if got := appGoModRequires("module x\nrequire golang.org/x/text v0.20.0\nrequire (\n  a.b/c v1.0.0\n)\n"); len(got) != 2 || got[0][0] != "golang.org/x/text" || got[1][1] != "v1.0.0" {
		t.Fatal(got)
	}
}

// fakeAdvisories is OSV, CISA's KEV, and FIRST's EPSS for a test.
type fakeAdvisories struct {
	mu      sync.Mutex
	vulns   map[string]osvRecord // by "ecosystem name version" → its advisory
	kev     []string
	epss    map[string]string
	queries int
}

func (f *fakeAdvisories) start(t *testing.T) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.URL.Path == "/v1/querybatch":
			f.queries++
			var batch struct {
				Queries []osvQuery `json:"queries"`
			}
			json.NewDecoder(r.Body).Decode(&batch)
			var results []map[string]any
			for _, query := range batch.Queries {
				record, ok := f.vulns[query.Package.Ecosystem+" "+query.Package.Name+" "+query.Version]
				result := map[string]any{}
				if ok {
					result["vulns"] = []osvRef{{ID: record.ID, Modified: record.Modified}}
				}
				results = append(results, result)
			}
			json.NewEncoder(w).Encode(map[string]any{"results": results})
		case strings.HasPrefix(r.URL.Path, "/v1/vulns/"):
			for _, record := range f.vulns {
				if record.ID == strings.TrimPrefix(r.URL.Path, "/v1/vulns/") {
					json.NewEncoder(w).Encode(record)
					return
				}
			}
			http.NotFound(w, r)
		case r.URL.Path == "/kev.json":
			var list []map[string]string
			for _, cve := range f.kev {
				list = append(list, map[string]string{"cveID": cve})
			}
			json.NewEncoder(w).Encode(map[string]any{"vulnerabilities": list})
		case r.URL.Path == "/epss":
			var data []map[string]string
			for _, cve := range strings.Split(r.URL.Query().Get("cve"), ",") {
				if score, ok := f.epss[cve]; ok {
					data = append(data, map[string]string{"cve": cve, "epss": score})
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"data": data})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	saved := [3]string{osvAPI, kevURL, epssAPI}
	osvAPI, kevURL, epssAPI = server.URL, server.URL+"/kev.json", server.URL+"/epss"
	t.Cleanup(func() { osvAPI, kevURL, epssAPI = saved[0], saved[1], saved[2] })
}

func testOSVRecord(id, ecosystem, name, fixed, cve, severity, modified string) osvRecord {
	var record osvRecord
	record.ID, record.Summary, record.Modified, record.Aliases = id, "A flaw in "+name, modified, []string{cve}
	record.DatabaseSpecific.Severity = severity
	record.Affected = append(record.Affected, record.Affected...)
	record.Affected = make([]struct {
		Package struct {
			Name      string `json:"name"`
			Ecosystem string `json:"ecosystem"`
		} `json:"package"`
		Ranges []struct {
			Events []map[string]string `json:"events"`
		} `json:"ranges"`
	}, 1)
	record.Affected[0].Package.Name, record.Affected[0].Package.Ecosystem = name, ecosystem
	record.Affected[0].Ranges = []struct {
		Events []map[string]string `json:"events"`
	}{{Events: []map[string]string{{"introduced": "0"}, {"fixed": fixed}}}}
	return record
}

// The server asks for the bill a heartbeat names, matches it, and the team
// hears of what the lead can act on; an owner's ignore closes it until the
// advisory changes.
func TestWatchMatchesProductionsBill(t *testing.T) {
	fake := &fakeAdvisories{vulns: map[string]osvRecord{
		"npm react 19.3.0":                           testOSVRecord("GHSA-r3ac-t000-0001", "npm", "react", "19.3.1", "CVE-2026-2222", "HIGH", "2026-10-01T00:00:00Z"),
		"Ubuntu:24.04:LTS openssl 3.0.13-0ubuntu3.5": testOSVRecord("UBUNTU-CVE-2026-3333", "Ubuntu:24.04:LTS", "openssl", "3.0.13-0ubuntu3.6", "CVE-2026-3333", "", "2026-10-02T00:00:00Z"),
		"npm @biomejs/biome 2.5.15":                  testOSVRecord("GHSA-b10m-e000-0001", "npm", "@biomejs/biome", "2.5.16", "CVE-2026-4444", "LOW", "2026-10-03T00:00:00Z"),
	}, kev: []string{"CVE-2026-2222"}, epss: map[string]string{"CVE-2026-3333": "0.42", "CVE-2026-4444": "0.001"}}
	fake.start(t)

	setupAppTest(t)
	b := newAppTestBroker(t)
	appTestWakes(b.appBroker)
	channel := &fakeAppChannel{}
	b.channel = channel
	records := captureAppRecords(t)
	savedMachine, savedTools := appWatchMachine, appBomTools
	t.Cleanup(func() { appWatchMachine, appBomTools = savedMachine, savedTools })
	appWatchMachine = (&appTestProbe{states: map[string]string{}, disk: 0.3}).probe()
	appBomTools = appTestBomTools()
	os.WriteFile(filepath.Join(b.repo, "bun.lock"), []byte(`{"packages": {"react": ["react@19.3.0", "", {}, "sha512-a"], "@biomejs/biome": ["@biomejs/biome@2.5.15", "", {}, "sha512-b"],},}`), 0o644)
	exec.Command("git", "-C", b.repo, "add", "-A").Run()
	exec.Command("git", "-C", b.repo, "commit", "-q", "-m", "lockfile").Run()
	saveAppVersions("payments", appVersions{Production: 2, Releases: []appRelease{{Version: 2, Commit: boxGit(b.repo, "rev-parse", "HEAD")}}})
	// Ask first: the freeze doesn't wait for a patch (app_patch_test.go).
	appSetPatchSetting("payments", appPatchesAsk)

	// The first check hands the watcher production's bill, and it is
	// matched apart; every advisory loud enough is an incident here, in
	// ops, the owners named for the exploited one.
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
	w.mu.Lock()
	var rules []string
	for rule := range w.state.Teams["payments"].Open {
		rules = append(rules, rule)
	}
	w.mu.Unlock()
	sort.Strings(rules)
	if strings.Join(rules, " ") != "advisory:GHSA-r3ac-t000-0001:react advisory:part:image:base" {
		t.Fatal(rules)
	}
	incidents := loadAppIncidents("payments")
	sort.Slice(incidents, func(i, j int) bool { return strings.Contains(incidents[i].Title, "react") })
	if len(incidents) != 2 || !strings.Contains(incidents[0].Title, "react 19.3.0, which has GHSA-r3ac-t000-0001, known to be exploited") || !strings.Contains(incidents[0].Detail, "Once an admin unfreezes the app, hi makes a security patch: react 19.3.0 → 19.3.1") || strings.Contains(incidents[0].Detail, "The lead proposes") {
		t.Fatalf("%+v", incidents)
	}
	if !strings.Contains(strings.Join(channel.calls, "\n"), "<@U07OWNER1>, this one needs you.") {
		t.Fatal(channel.calls)
	}

	// The next check: an exploited one in the app's own packages freezes
	// the team.
	b.sendHeartbeat()
	if stop := loadAppWatchStop("payments"); !stop.Frozen || stop.By != "watch" || !strings.Contains(stop.Because, "react 19.3.0") {
		t.Fatalf("%+v", stop)
	}
	var out strings.Builder
	appAdvisoriesCommand([]string{"payments"}, &out)
	if !strings.Contains(out.String(), "2 advisories to act on, 1 for the weekly report") || !strings.Contains(out.String(), "EXPLOITED GHSA-r3ac-t000-0001 react 19.3.0 (app), fixed in 19.3.1") {
		t.Fatal(out.String())
	}
	// The weekly report, none of it urgent, went to Activity once, and
	// not to Slack.
	b.sendHeartbeat()
	reports := 0
	for _, record := range records() {
		if strings.Contains(record, "payments: this week's advisories for the app's packages, none urgent") && strings.Contains(record, "@biomejs/biome 2.5.15") {
			reports++
		}
	}
	if reports != 1 || strings.Contains(strings.Join(channel.calls, "\n"), "advisories for the app's packages") {
		t.Fatal(records(), channel.calls)
	}

	// An owner says the react one doesn't apply: closed here and there.
	out.Reset()
	if err := appAdvisoryCommand([]string{"payments", "ignore", "GHSA-r3ac-t000-0001", "--because", "we never render untrusted HTML"}, &out); err != nil {
		t.Fatal(err)
	}
	b.sendHeartbeat()
	b.sendHeartbeat()
	if incident, _ := loadAppIncident("payments", incidents[0].ID); incident.Status != "closed" {
		t.Fatalf("%+v", incident)
	}
	vex, _ := os.ReadFile(filepath.Join(appBomDir("payments"), "vex.cdx.json"))
	if !strings.Contains(string(vex), `"not_affected"`) || !strings.Contains(string(vex), "untrusted HTML") {
		t.Fatal(string(vex))
	}
	// The advisory changes: raised again.
	fake.mu.Lock()
	record := fake.vulns["npm react 19.3.0"]
	record.Modified = "2026-10-20T00:00:00Z"
	fake.vulns["npm react 19.3.0"] = record
	fake.mu.Unlock()
	if _, _, err := w.matchApp("payments", time.Now()); err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	_, open := w.state.Teams["payments"].Open["advisory:GHSA-r3ac-t000-0001:react"]
	w.mu.Unlock()
	if !open {
		t.Fatal("a changed advisory stayed ignored")
	}
	_ = io.Discard
}

// An image's advisories are thousands: the team keeps its own and the
// loud ones, the rest as counts, and the weekly report says one line per
// image.
func TestWatchSumsUpAnImagesAdvisories(t *testing.T) {
	var advisories []apiAdvisory
	for i := range 3000 {
		advisory := apiAdvisory{ID: fmt.Sprintf("UBUNTU-CVE-2026-%d", i), Package: "pkg", Part: "image:base"}
		if i%3 == 0 {
			advisory.Fixed = []string{"2"}
		}
		advisories = append(advisories, advisory)
	}
	advisories = append(advisories,
		apiAdvisory{ID: "UBUNTU-CVE-2026-9999", Package: "openssl", Part: "image:base", KEV: true},
		apiAdvisory{ID: "GHSA-1", Package: "react", Part: "app", Fixed: []string{"19.3.1"}})
	listed, counts := appFacingAdvisories(advisories)
	if len(listed) != 2 || len(counts) != 1 || counts[0].Total != 3000 || counts[0].Fixable != 1000 {
		t.Fatalf("%d listed, %+v", len(listed), counts)
	}
	w := &appWatcher{state: watchState{Teams: map[string]*watchApp{}, Incidents: map[string]*watchIncident{}}}
	team := &watchApp{Team: "payments", BomVersion: "v4", Advisories: advisories}
	report := w.reportLocked(team, time.Now())
	if strings.Count(report, "\n") > 5 || !strings.Contains(report, "1 open as incidents; besides those, 1 with a fix") ||
		!strings.Contains(report, "hi's base image: 1 open as incidents, and 3000 advisories for its OS packages, 1000 of them with a fix") ||
		!strings.Contains(report, "hi app rebuild payments") || !strings.Contains(report, "GHSA-1, fixed in 19.3.1") {
		t.Fatal(report)
	}
	if team.Report == nil || !strings.Contains(team.Report.Text, "GHSA-1") || strings.Contains(team.Report.Text, "UBUNTU") {
		t.Fatalf("%+v", team.Report)
	}
}

// Ubuntu's notice and its record of the CVE are one advisory, which says
// it is both; a notice with a CVE of its own stays.
func TestAdvisoryMerge(t *testing.T) {
	merged := advisoryMerge([]apiAdvisory{
		{ID: "USN-8956-1", Package: "brotli", Version: "1.1.0-2build2", Part: "image:base", CVEs: []string{"CVE-2026-111497"}, Fixed: []string{"1.1.0-2ubuntu0.1"}},
		{ID: "UBUNTU-CVE-2026-111497", Package: "brotli", Version: "1.1.0-2build2", Part: "image:base", CVEs: []string{"CVE-2026-111497"}, Fixed: []string{"1.1.0-2ubuntu0.1"}},
		{ID: "USN-9000-1", Package: "curl", Version: "8.5.0", Part: "image:base", CVEs: []string{"CVE-2026-1", "CVE-2026-2"}},
		{ID: "UBUNTU-CVE-2026-1", Package: "curl", Version: "8.5.0", Part: "image:base", CVEs: []string{"CVE-2026-1"}},
		{ID: "GHSA-1", Package: "react", Version: "19.3.0", Part: "app", CVEs: []string{"CVE-2026-111497"}},
		{ID: "GHSA-2", Package: "react", Version: "19.3.0", Part: "app"},
	})
	var ids []string
	for _, a := range merged {
		ids = append(ids, a.ID+"+"+strings.Join(a.Also, ","))
	}
	if strings.Join(ids, " ") != "UBUNTU-CVE-2026-111497+USN-8956-1 USN-9000-1+ UBUNTU-CVE-2026-1+ GHSA-1+ GHSA-2+" {
		t.Fatal(ids)
	}
	title := advisoryTitle("demo", merged[0], "EPSS 0.36")
	if title != "demo runs in hi's base image, whose brotli 1.1.0-2build2 has UBUNTU-CVE-2026-111497 (also USN-8956-1), EPSS 0.36" {
		t.Fatal(title)
	}
	if action := advisoryAction("demo", "", merged[0]); !strings.Contains(action, "hi app rebuild demo") || strings.Contains(action, "podman") {
		t.Fatal(action)
	}
}

// A bill whose match the server was stopped in is matched again when it
// starts, not an hour later.
func TestWatchRetriesAnUnfinishedMatch(t *testing.T) {
	dir := t.TempDir()
	tried := time.Now().Add(-time.Minute)
	w := &appWatcher{dir: filepath.Join(dir, "watch"), state: watchState{Teams: map[string]*watchApp{
		"demo":    {Team: "demo", Bom: "sha256:new", MatchTried: tried},
		"billing": {Team: "billing", Bom: "sha256:a", Matched: tried, MatchTried: tried},
	}}}
	if err := w.saveLocked(); err != nil {
		t.Fatal(err)
	}
	opened := openAppWatcher(dir)
	if !opened.state.Teams["demo"].MatchTried.IsZero() || !opened.state.Teams["billing"].MatchTried.Equal(tried) {
		t.Fatalf("%+v %+v", opened.state.Teams["demo"], opened.state.Teams["billing"])
	}
}
