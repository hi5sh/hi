package cli

// The team's watcher matches production's bill of materials (app_bom.go)
// against advisories once a day and after a release. OSV says which advisories name a package at a
// version; CISA's KEV says which are known to be exploited; FIRST's EPSS
// how likely each is to be in the next 30 days. A match that is exploited,
// likely to be, or critical with a fix is an incident; the rest go in the
// team's weekly report.
//
// Spec: docs/specs/approved/hi_watch.md.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	osvAPI  = "https://api.osv.dev"
	kevURL  = "https://www.cisa.gov/sites/default/files/feeds/known_exploited_vulnerabilities.json"
	epssAPI = "https://api.first.org/data/v1/epss"
)

const (
	advisoryMatchEvery  = 24 * time.Hour
	advisoryReportEvery = 7 * 24 * time.Hour
	// advisoryEPSSIncident is the EPSS at which a fixable advisory is an
	// incident rather than a line in the weekly report.
	advisoryEPSSIncident = 0.1
	osvBatchMax          = 1000
)

// ---------------------------------------------------------------------------
// OSV, KEV, and EPSS

type osvQuery struct {
	Package struct {
		Name      string `json:"name"`
		Ecosystem string `json:"ecosystem"`
	} `json:"package"`
	Version   string `json:"version"`
	PageToken string `json:"page_token,omitempty"`
}

type osvRef struct {
	ID       string `json:"id"`
	Modified string `json:"modified"`
}

// osvRecord is the part of an OSV advisory hi reads.
type osvRecord struct {
	ID        string   `json:"id"`
	Summary   string   `json:"summary"`
	Details   string   `json:"details"`
	Aliases   []string `json:"aliases"`
	Upstream  []string `json:"upstream"`
	Modified  string   `json:"modified"`
	Published string   `json:"published,omitempty"`
	Severity  []struct {
		Type  string `json:"type"`
		Score string `json:"score"`
	} `json:"severity"`
	Affected []struct {
		Package struct {
			Name      string `json:"name"`
			Ecosystem string `json:"ecosystem"`
		} `json:"package"`
		Ranges []struct {
			Events []map[string]string `json:"events"`
		} `json:"ranges"`
	} `json:"affected"`
	DatabaseSpecific struct {
		Severity string `json:"severity"`
	} `json:"database_specific"`
}

func osvQueryFor(ecosystem, name, version string) osvQuery {
	var query osvQuery
	query.Package.Name, query.Package.Ecosystem, query.Version = name, ecosystem, version
	return query
}

func advisoryHTTP() *http.Client { return &http.Client{Timeout: 60 * time.Second} }

// osvQueryBatch asks OSV which advisories name each package at its
// version, following a result's further pages.
func osvQueryBatch(queries []osvQuery) ([][]osvRef, error) {
	results := make([][]osvRef, len(queries))
	for start := 0; start < len(queries); start += osvBatchMax {
		end := min(start+osvBatchMax, len(queries))
		pending := map[int]osvQuery{}
		for i := start; i < end; i++ {
			pending[i] = queries[i]
		}
		for round := 0; len(pending) > 0 && round < 10; round++ {
			indexes := sortedIntKeys(pending)
			batch := struct {
				Queries []osvQuery `json:"queries"`
			}{}
			for _, i := range indexes {
				batch.Queries = append(batch.Queries, pending[i])
			}
			var answer struct {
				Results []struct {
					Vulns []osvRef `json:"vulns"`
					Next  string   `json:"next_page_token"`
				} `json:"results"`
			}
			if err := advisoryPostJSON(osvAPI+"/v1/querybatch", batch, &answer); err != nil {
				return nil, err
			}
			if len(answer.Results) != len(indexes) {
				return nil, fmt.Errorf("OSV answered %d of %d queries", len(answer.Results), len(indexes))
			}
			next := map[int]osvQuery{}
			for n, i := range indexes {
				results[i] = append(results[i], answer.Results[n].Vulns...)
				if token := answer.Results[n].Next; token != "" {
					query := queries[i]
					query.PageToken = token
					next[i] = query
				}
			}
			pending = next
		}
	}
	return results, nil
}

func sortedIntKeys[V any](values map[int]V) []int {
	keys := make([]int, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Ints(keys)
	return keys
}

func advisoryPostJSON(target string, body, result any) error {
	data, _ := json.Marshal(body)
	response, err := advisoryHTTP().Post(target, "application/json", bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		text, _ := io.ReadAll(io.LimitReader(response.Body, 512))
		return fmt.Errorf("%s: %s %s", target, response.Status, strings.TrimSpace(string(text)))
	}
	return json.NewDecoder(io.LimitReader(response.Body, 64<<20)).Decode(result)
}

func advisoryGetJSON(target string, result any) error {
	response, err := advisoryHTTP().Get(target)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", target, response.Status)
	}
	return json.NewDecoder(io.LimitReader(response.Body, 64<<20)).Decode(result)
}

// osvVuln is an advisory, from the cache in dir while it hasn't changed.
func osvVuln(dir string, ref osvRef) (osvRecord, error) {
	path := filepath.Join(dir, strings.ReplaceAll(ref.ID, "/", "_")+".json")
	var record osvRecord
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &record) == nil && (ref.Modified == "" || record.Modified == ref.Modified) {
		return record, nil
	}
	if err := advisoryGetJSON(osvAPI+"/v1/vulns/"+url.PathEscape(ref.ID), &record); err != nil {
		return osvRecord{}, err
	}
	if dir != "" {
		os.MkdirAll(dir, 0o700)
		data, _ := json.Marshal(record)
		writeFileAtomic(path, data, 0o600)
	}
	return record, nil
}

// osvVulns fetches every advisory the results name, 16 at a time: an
// image's OS packages can match hundreds, and the cache keeps them until
// they change.
func osvVulns(dir string, results [][]osvRef) (map[string]osvRecord, error) {
	unique := map[string]osvRef{}
	for _, refs := range results {
		for _, ref := range refs {
			unique[ref.ID] = ref
		}
	}
	records := map[string]osvRecord{}
	var mu sync.Mutex
	var first error
	work := make(chan osvRef)
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ref := range work {
				record, err := osvVuln(dir, ref)
				mu.Lock()
				if err != nil && first == nil {
					first = err
				}
				records[ref.ID] = record
				mu.Unlock()
			}
		}()
	}
	for _, id := range sortedKeys(unique) {
		work <- unique[id]
	}
	close(work)
	wg.Wait()
	return records, first
}

// cves are the CVEs an advisory is about.
func (r osvRecord) cves() []string {
	seen := map[string]bool{}
	var cves []string
	for _, id := range append(append([]string{r.ID, strings.TrimPrefix(r.ID, "UBUNTU-"), strings.TrimPrefix(r.ID, "DEBIAN-")}, r.Aliases...), r.Upstream...) {
		if strings.HasPrefix(id, "CVE-") && !seen[id] {
			seen[id] = true
			cves = append(cves, id)
		}
	}
	return cves
}

// severity is the advisory's own word for it, lowercase: GitHub's, or
// Ubuntu's or Debian's priority.
func (r osvRecord) severity() string {
	if r.DatabaseSpecific.Severity != "" {
		return strings.ToLower(r.DatabaseSpecific.Severity)
	}
	for _, severity := range r.Severity {
		if !strings.HasPrefix(severity.Type, "CVSS") {
			return strings.ToLower(severity.Score)
		}
	}
	return ""
}

// fixed are the versions that fix the advisory for a package.
func (r osvRecord) fixed(ecosystem, name string) []string {
	seen := map[string]bool{}
	var fixed []string
	for _, affected := range r.Affected {
		if affected.Package.Name != name || affected.Package.Ecosystem != ecosystem {
			continue
		}
		for _, r := range affected.Ranges {
			for _, event := range r.Events {
				if version := event["fixed"]; version != "" && !seen[version] {
					seen[version] = true
					fixed = append(fixed, version)
				}
			}
		}
	}
	return fixed
}

// advisoryFeeds holds KEV and EPSS, refreshed once a day, kept in dir.
type advisoryFeeds struct {
	mu   sync.Mutex
	dir  string
	kev  map[string]bool
	at   time.Time
	epss map[string]advisoryEPSS
}

type advisoryEPSS struct {
	Score float64 `json:"score"`
	Day   string  `json:"day"`
}

func (f *advisoryFeeds) loadKEV(now time.Time) (map[string]bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.kev != nil && now.Sub(f.at) < advisoryMatchEvery {
		return f.kev, nil
	}
	path := filepath.Join(f.dir, "kev.json")
	var feed struct {
		Vulnerabilities []struct {
			CVE string `json:"cveID"`
		} `json:"vulnerabilities"`
	}
	info, statErr := os.Stat(path)
	if statErr != nil || now.Sub(info.ModTime()) >= advisoryMatchEvery {
		response, err := advisoryHTTP().Get(kevURL)
		if err == nil && response.StatusCode == http.StatusOK {
			data, _ := io.ReadAll(io.LimitReader(response.Body, 64<<20))
			response.Body.Close()
			if json.Unmarshal(data, &feed) == nil && len(feed.Vulnerabilities) > 0 {
				os.MkdirAll(f.dir, 0o700)
				writeFileAtomic(path, data, 0o600)
			}
		} else if response != nil {
			response.Body.Close()
		}
	}
	if len(feed.Vulnerabilities) == 0 {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("CISA's KEV can't be read: %w", err)
		}
		json.Unmarshal(data, &feed)
	}
	f.kev = map[string]bool{}
	for _, vulnerability := range feed.Vulnerabilities {
		f.kev[vulnerability.CVE] = true
	}
	f.at = now
	return f.kev, nil
}

// scores is EPSS for each CVE, asked of FIRST once a day.
func (f *advisoryFeeds) scores(cves []string, now time.Time) map[string]float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := filepath.Join(f.dir, "epss.json")
	if f.epss == nil {
		f.epss = map[string]advisoryEPSS{}
		readJSONFile(path, &f.epss)
	}
	today := now.UTC().Format("2006-01-02")
	var ask []string
	for _, cve := range cves {
		if f.epss[cve].Day != today {
			ask = append(ask, cve)
		}
	}
	for start := 0; start < len(ask); start += 100 {
		batch := ask[start:min(start+100, len(ask))]
		var answer struct {
			Data []struct {
				CVE  string `json:"cve"`
				EPSS string `json:"epss"`
			} `json:"data"`
		}
		if err := advisoryGetJSON(epssAPI+"?cve="+strings.Join(batch, ","), &answer); err != nil {
			break
		}
		for _, cve := range batch {
			f.epss[cve] = advisoryEPSS{Day: today}
		}
		for _, row := range answer.Data {
			score, _ := strconv.ParseFloat(row.EPSS, 64)
			f.epss[row.CVE] = advisoryEPSS{Score: score, Day: today}
		}
	}
	if len(ask) > 0 {
		os.MkdirAll(f.dir, 0o700)
		data, _ := json.Marshal(f.epss)
		writeFileAtomic(path, data, 0o600)
	}
	scores := map[string]float64{}
	for _, cve := range cves {
		scores[cve] = f.epss[cve].Score
	}
	return scores
}

// ---------------------------------------------------------------------------
// matching a bill

// apiAdvisory is an advisory that names a package production runs.
type apiAdvisory struct {
	ID        string `json:"id"`
	Package   string `json:"package"`
	Version   string `json:"version"`
	Ecosystem string `json:"ecosystem"`
	Part      string `json:"part"` // app, image:base, image:memory, machine, agent, hi
	// Kernel is the release the machine runs (uname -r), for part machine.
	Kernel   string   `json:"kernel,omitempty"`
	Summary  string   `json:"summary,omitempty"`
	CVEs     []string `json:"cves,omitempty"`
	Fixed    []string `json:"fixed,omitempty"`
	Severity string   `json:"severity,omitempty"`
	KEV      bool     `json:"kev,omitempty"`
	EPSS     float64  `json:"epss,omitempty"`
	Modified string   `json:"modified,omitempty"`
	// Published is when OSV first had it, for records fetched since
	// v2.6.476; Modified stands in, later or the same, for older ones.
	Published string `json:"published,omitempty"`
	Ignored   string `json:"ignored,omitempty"` // why an owner said it doesn't apply
	// Also are other advisories about the same CVEs in the same package,
	// such as Ubuntu's notice (USN) beside its record of the CVE.
	Also []string `json:"also,omitempty"`
	// Lock is what production's lockfile says of one of the app's npm
	// packages: "live" when its dependencies reach it, "build" when only
	// its devDependencies do, "" when hi can't tell (app_lockuse.go).
	// Use is what the watcher makes of that with what production's box
	// runs: "build" while no process there runs from the package, else
	// "live", or "" when hi can't tell, which counts as live.
	Lock string `json:"lock,omitempty"`
	Use  string `json:"use,omitempty"`
	// Malicious is a package that is malware (an OSV MAL- advisory): its
	// code ran as it was installed, so it matters at build time too.
	Malicious bool `json:"malicious,omitempty"`
}

// advisoryMalicious says an advisory, or one it merged, is OSV's record of
// malware.
func advisoryMalicious(id string, also []string) bool {
	return strings.HasPrefix(id, "MAL-") || slices.ContainsFunc(also, func(alias string) bool { return strings.HasPrefix(alias, "MAL-") })
}

// advisoryUse is what an advisory's package is to production now: Lock,
// unless a process in production's box runs from the package, which
// makes it live. When hi doesn't know what the box runs, a package it
// knew only builds the app (prev) stays so, and any other is unknown.
func advisoryUse(advisory apiAdvisory, prev string, processes *apiWatchProcesses, now time.Time) string {
	if advisory.Part != "app" || advisory.Ecosystem != "npm" {
		return ""
	}
	if processes.fresh(now) {
		if slices.Contains(processes.Packages, advisory.Package) {
			return "live"
		}
		return advisory.Lock
	}
	if advisory.Lock == "build" && prev != "build" {
		return ""
	}
	return advisory.Lock
}

// apiAdvisoryCount sums up an image's or the machine's kernel's
// advisories, which are too many to list and fixed all at once: by
// building the image again, or upgrading the machine and restarting it.
type apiAdvisoryCount struct {
	Part    string `json:"part"`
	Total   int    `json:"total"`
	Fixable int    `json:"fixable"`
}

// advisoriesPath keeps a team's matched advisories out of state.json,
// which is written at every heartbeat: an image's can be thousands.
func (w *appWatcher) advisoriesPath(team string) string {
	return filepath.Join(w.dir, "teams", team, "advisories.json")
}

// advisoryCounted says a part's advisories are counted, not listed: an
// image's OS packages, and the machine's kernel, have thousands.
func advisoryCounted(part string) bool {
	return strings.HasPrefix(part, "image:") || part == "machine"
}

// appFacingAdvisories are those the team's machine keeps: every one for
// the app, the agents, and hi, and of an image's or the kernel's, those
// loud enough for an incident or ignored; the rest of theirs as counts.
func appFacingAdvisories(advisories []apiAdvisory) ([]apiAdvisory, []apiAdvisoryCount) {
	var listed []apiAdvisory
	counts := map[string]*apiAdvisoryCount{}
	for _, advisory := range advisories {
		tier := advisory.tier()
		if !advisoryCounted(advisory.Part) || tier == "kev" || tier == "incident" || tier == "" {
			listed = append(listed, advisory)
			continue
		}
		count := counts[advisory.Part]
		if count == nil {
			count = &apiAdvisoryCount{Part: advisory.Part}
			counts[advisory.Part] = count
		}
		count.Total++
		if len(advisory.Fixed) > 0 {
			count.Fixable++
		}
	}
	var summary []apiAdvisoryCount
	for _, part := range sortedKeys(counts) {
		summary = append(summary, *counts[part])
	}
	return listed, summary
}

// tier is how loud an advisory is: "kev", "incident", or "report".
func (a apiAdvisory) tier() string {
	switch {
	case a.Ignored != "":
		return ""
	case a.KEV || a.Malicious:
		return "kev"
	case len(a.Fixed) > 0 && (a.EPSS >= advisoryEPSSIncident || a.Severity == "critical"):
		return "incident"
	}
	return "report"
}

// advisoryMatch finds the advisories that name the bill's packages.
func advisoryMatch(bom cdxBom, cacheDir string, feeds *advisoryFeeds, now time.Time) ([]apiAdvisory, error) {
	type target struct{ ecosystem, name, version, part, kernel, lock string }
	var targets []target
	seen := map[target]bool{}
	for _, component := range bom.Components {
		t := target{component.property(bomOSVSystem), component.property(bomOSVName), component.property(bomOSVVersion), component.property(bomPart), component.property("hi:kernel:release"), component.property(bomUse)}
		if t.ecosystem == "" || t.name == "" || t.version == "" || seen[t] {
			continue
		}
		seen[t] = true
		targets = append(targets, t)
	}
	queries := make([]osvQuery, len(targets))
	for i, t := range targets {
		queries[i] = osvQueryFor(t.ecosystem, t.name, t.version)
	}
	results, err := osvQueryBatch(queries)
	if err != nil {
		return nil, err
	}
	kev, err := feeds.loadKEV(now)
	if err != nil {
		return nil, err
	}
	records, err := osvVulns(filepath.Join(cacheDir, "osv"), results)
	if err != nil {
		return nil, err
	}
	var advisories []apiAdvisory
	var cves []string
	for i, refs := range results {
		t := targets[i]
		for _, ref := range refs {
			record := records[ref.ID]
			advisory := apiAdvisory{ID: record.ID, Package: t.name, Version: t.version, Ecosystem: t.ecosystem, Part: t.part, Kernel: t.kernel,
				Summary: firstNonEmpty(record.Summary, qFirstLine(record.Details, "")), CVEs: record.cves(), Fixed: record.fixed(t.ecosystem, t.name),
				Severity: record.severity(), Modified: record.Modified, Published: record.Published, Lock: t.lock, Malicious: advisoryMalicious(record.ID, record.Aliases)}
			if runes := []rune(advisory.Summary); len(runes) > 200 {
				advisory.Summary = string(runes[:200]) + "…"
			}
			for _, cve := range advisory.CVEs {
				advisory.KEV = advisory.KEV || kev[cve]
			}
			cves = append(cves, advisory.CVEs...)
			advisories = append(advisories, advisory)
		}
	}
	advisories = advisoryMerge(advisories)
	scores := feeds.scores(cves, now)
	for i := range advisories {
		for _, cve := range advisories[i].CVEs {
			advisories[i].EPSS = max(advisories[i].EPSS, scores[cve])
		}
	}
	sort.SliceStable(advisories, func(i, j int) bool {
		a, b := advisories[i], advisories[j]
		if a.KEV != b.KEV {
			return a.KEV
		}
		if a.EPSS != b.EPSS {
			return a.EPSS > b.EPSS
		}
		return a.ID+a.Package < b.ID+b.Package
	})
	return advisories, nil
}

// advisoryMerge keeps one advisory where several are about the same CVEs
// in a package at a version: Ubuntu's notice and its record of each CVE,
// or GitHub's and PyPI's. The one with fewest CVEs is kept, a CVE's own
// record rather than a notice of several, and the others are named in
// its Also; a notice with a CVE no other names stays.
func advisoryMerge(advisories []apiAdvisory) []apiAdvisory {
	order := make([]int, len(advisories))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := advisories[order[i]], advisories[order[j]]
		if len(a.CVEs) != len(b.CVEs) {
			return len(a.CVEs) < len(b.CVEs)
		}
		return a.ID < b.ID
	})
	type key struct{ part, pkg, version, cve string }
	covered := map[key]int{} // a CVE in a package → the advisory kept for it
	dropped := map[int]bool{}
	for _, i := range order {
		a := advisories[i]
		if len(a.CVEs) == 0 {
			continue
		}
		keeper := -1
		for _, cve := range a.CVEs {
			k, ok := covered[key{a.Part, a.Package, a.Version, cve}]
			if !ok {
				keeper = -1
				break
			}
			if keeper == -1 {
				keeper = k
			}
		}
		if keeper >= 0 {
			dropped[i] = true
			kept := &advisories[keeper]
			kept.Also = append(kept.Also, a.ID)
			for _, fixed := range a.Fixed {
				if !slices.Contains(kept.Fixed, fixed) {
					kept.Fixed = append(kept.Fixed, fixed)
				}
			}
			kept.KEV = kept.KEV || a.KEV
			kept.Malicious = kept.Malicious || a.Malicious
			kept.Severity = firstNonEmpty(kept.Severity, a.Severity)
			continue
		}
		for _, cve := range a.CVEs {
			if _, ok := covered[key{a.Part, a.Package, a.Version, cve}]; !ok {
				covered[key{a.Part, a.Package, a.Version, cve}] = i
			}
		}
	}
	kept := advisories[:0:0]
	for i, a := range advisories {
		if !dropped[i] {
			kept = append(kept, a)
		}
	}
	return kept
}

// advisoryAction is what fixes an advisory in a part, for the incident
// and the admin page; machine is the name of the machine the app runs on,
// or "".
// appLeadProposesUpgrade is the fix of an advisory in the app's own
// packages that hi doesn't patch itself.
const appLeadProposesUpgrade = "The lead proposes the upgrade and waits for a yes, as for any work, then asks for the release."

func advisoryAction(team, machine string, advisory apiAdvisory) string {
	fixed := "no fixed version yet"
	if len(advisory.Fixed) > 0 {
		fixed = "fixed in " + strings.Join(advisory.Fixed, ", ")
	}
	switch {
	case advisory.Part == "app" && advisory.Malicious:
		return fmt.Sprintf("The app's %s package %s %s is malware. Its code ran when it was installed: in the build, the preview, and the dev box. hi froze the app until an admin looks. Remove the package, or go back to a version without it, and change the secrets those boxes could read.", advisory.Ecosystem, advisory.Package, advisory.Version)
	case advisory.Part == "app" && advisory.Use == "build" && !advisory.Malicious:
		return fmt.Sprintf("The app's %s package %s %s (%s). Only the app's build uses it: it is in devDependencies, and no process in production's box runs from it, so production's pages don't expose it and hi didn't freeze the app. "+appLeadProposesUpgrade, advisory.Ecosystem, advisory.Package, advisory.Version, fixed)
	case advisory.Part == "app":
		return fmt.Sprintf("The app's %s package %s %s (%s). "+appLeadProposesUpgrade, advisory.Ecosystem, advisory.Package, advisory.Version, fixed)
	case advisory.Part == "machine":
		return advisoryMachineAction(machine, advisory, fixed)
	case strings.HasPrefix(advisory.Part, "image:base"):
		return fmt.Sprintf("In hi's base image, which the app and the lead run in: %s %s (%s). The lead can't change it: someone at the machine runs hi app rebuild %s, which builds the image again with Ubuntu's current packages and restarts the app on it. The image is the machine's, so its other apps have the same advisory, and move to the new image too.", advisory.Package, advisory.Version, fixed, team)
	case strings.HasPrefix(advisory.Part, "image:"):
		return fmt.Sprintf("In the image of the lead's memory (Hindsight): %s %s (%s). A fix comes with a hi that uses a newer image: hi update on the machine.", advisory.Package, advisory.Version, fixed)
	case advisory.Part == "agent":
		return fmt.Sprintf("In a coding agent on the machine: %s %s (%s). hi install upgrade on the machine updates it.", advisory.Package, advisory.Version, fixed)
	}
	return fmt.Sprintf("In %s %s (%s): hi update on the machine.", advisory.Package, advisory.Version, fixed)
}

// advisoryMachineAction says the machine itself needs the update: every
// box runs on its kernel, so building the image again, which the scanner
// once took the kernel's headers in for the kernel, changes nothing.
func advisoryMachineAction(machine string, advisory apiAdvisory, fixed string) string {
	short, _, _ := strings.Cut(machine, ".")
	where := firstNonEmpty(short, "the machine")
	running := "linux " + advisory.Version
	if advisory.Kernel != "" {
		running += ", running as " + advisory.Kernel
	}
	var text strings.Builder
	fmt.Fprintf(&text, "In the Linux kernel of the machine hi runs on, %s: %s (%s). Every app and box on %s runs on this kernel, so the machine itself needs the update: the lead can't do it, and hi app rebuild doesn't change the kernel.\n", where, running, fixed, where)
	if len(advisory.Fixed) == 0 {
		text.WriteString("Ubuntu has no fixed kernel yet. Once it has, ")
	} else {
		text.WriteString("To fix it, ")
	}
	fmt.Fprintf(&text, "someone with sudo on %s (ask your IT team) runs:\n"+
		"1. sudo apt update && sudo apt full-upgrade, which installs the fixed kernel;\n"+
		"2. sudo reboot, since the machine runs a new kernel only once it restarts. Every app on %s stops for a few minutes and starts again at boot (one that doesn't: hi app up <name>).\n"+
		"The machine's other apps have the same advisory. This closes once %s runs a fixed kernel.", where, where, where)
	return text.String()
}

// advisoryRule is the incident rule for an advisory, by its ID or one of
// its Also. The machine's kernel has rules of its own: those that named
// the image's kernel headers close, and these open with the right fix.
func advisoryRule(id string, advisory apiAdvisory) string {
	rule := "advisory:" + id + ":" + advisory.Package
	if advisory.Part == "machine" {
		rule += ":machine"
	}
	return rule
}

// ---------------------------------------------------------------------------
// the server's side

// apiWatchReport is the week's advisories for the app's packages, for
// the admin page's Activity.
type apiWatchReport struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// matchApp matches a team's bill and says what opened, closed, and the
// weekly report: the server's for every team, and a team's own watcher's.
func (w *appWatcher) matchApp(name string, now time.Time) ([]watchEvent, string, error) {
	w.matchMu.Lock()
	defer w.matchMu.Unlock()
	w.mu.Lock()
	team := w.state.Teams[name]
	if team == nil || team.Bom == "" {
		w.mu.Unlock()
		return nil, "", nil
	}
	team.MatchTried = now
	path := filepath.Join(w.dir, "teams", name, "boms", strings.TrimPrefix(team.Bom, "sha256:")+".cdx.json")
	w.mu.Unlock()
	var bom cdxBom
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &bom)
	}
	var advisories []apiAdvisory
	if err == nil {
		advisories, err = advisoryMatch(bom, w.dir, w.feeds, now)
	}
	if err != nil {
		return nil, "", err
	}
	w.mu.Lock()
	team = w.state.Teams[name]
	if team == nil {
		w.mu.Unlock()
		return nil, "", nil
	}
	for i := range advisories {
		for _, ignore := range team.Beat.Ignored {
			if (ignore.ID == advisories[i].ID && ignore.Modified == advisories[i].Modified || slices.Contains(advisories[i].Also, ignore.ID)) && ignore.Package == advisories[i].Package {
				advisories[i].Ignored = firstNonEmpty(ignore.Because, "ignored")
			}
		}
	}
	// What each package was to production carries over, so one that only
	// built the app and is live now freezes it (advisoryRulesLocked).
	used := map[string]string{}
	for _, advisory := range team.Advisories {
		used[advisory.Part+" "+advisory.Package+"@"+advisory.Version] = advisory.Use
	}
	for i := range advisories {
		advisories[i].Use = used[advisories[i].Part+" "+advisories[i].Package+"@"+advisories[i].Version]
	}
	team.Advisories, team.Matched = advisories, now
	w.saveAdvisoriesLocked(team)
	events := w.advisoryRulesLocked(team, now)
	report := w.reportLocked(team, now)
	w.saveLocked()
	w.mu.Unlock()
	return events, report, nil
}

// saveAdvisoriesLocked keeps a team's advisories in advisories.json.
func (w *appWatcher) saveAdvisoriesLocked(team *watchApp) {
	if w.dir == "" {
		return // a watcher kept only in memory
	}
	data, _ := json.Marshal(team.Advisories)
	os.MkdirAll(filepath.Dir(w.advisoriesPath(team.Team)), 0o700)
	writeFileAtomic(w.advisoriesPath(team.Team), data, 0o600)
}

// advisoryGrouped says whether a part's advisories share one fix and so
// one incident: the machine's kernel (upgrade and restart the machine) and
// an image (build it again, or update hi). A kernel can have twenty
// critical CVEs on one day; twenty incidents for one apt full-upgrade is
// noise. The app's own packages, the agents' and hi's keep one each: each
// has its own upgrade.
func advisoryGrouped(part string) bool {
	return part == "machine" || strings.HasPrefix(part, "image:")
}

// advisoryGroupRule is the one incident rule for a grouped part.
func advisoryGroupRule(part string) string { return "advisory:part:" + part }

// advisoryWhy says why an advisory is loud enough for an incident.
func advisoryWhy(advisory apiAdvisory) string {
	switch {
	case advisory.Malicious:
		return "known to be malicious (malware)"
	case advisory.tier() == "kev":
		return "known to be exploited (CISA KEV)"
	case advisory.Severity == "critical":
		return "critical"
	}
	return fmt.Sprintf("EPSS %.2f", advisory.EPSS)
}

// advisoryRulesLocked opens an incident for each advisory loud enough,
// one for all of a grouped part's, and closes those no longer matched or
// now ignored.
func (w *appWatcher) advisoryRulesLocked(team *watchApp, now time.Time) []watchEvent {
	var events []watchEvent
	// What each of the app's packages is to production now, and those
	// that only built it until now (turned): an open incident for one
	// freezes the app now, as it would have when it opened.
	turned := map[string]bool{}
	changed := false
	for i := range team.Advisories {
		advisory := &team.Advisories[i]
		use := advisoryUse(*advisory, advisory.Use, team.Beat.Processes, now)
		if advisory.Use == "build" && use != "build" {
			turned[advisoryRule(advisory.ID, *advisory)] = true
		}
		changed = changed || use != advisory.Use
		advisory.Use = use
	}
	if changed {
		w.saveAdvisoriesLocked(team)
	}
	current := map[string]bool{}
	groups := map[string][]apiAdvisory{}
	var groupOrder []string
	for _, advisory := range team.Advisories {
		tier := advisory.tier()
		if tier != "kev" && tier != "incident" {
			continue
		}
		if advisoryGrouped(advisory.Part) {
			if groups[advisory.Part] == nil {
				groupOrder = append(groupOrder, advisory.Part)
			}
			groups[advisory.Part] = append(groups[advisory.Part], advisory)
			continue
		}
		rule := advisoryRule(advisory.ID, advisory)
		current[rule] = true
		_, wasOpen := team.Open[rule]
		// One only the build uses can't be exploited through production's
		// pages: no push, and no freeze (malware ran when it was installed).
		live := advisory.Use != "build" || advisory.Malicious
		freezes := tier == "kev" && advisory.Part == "app" && w.config.AutoFreeze != "off" && live
		// With security patches on their own, the freeze waits for the
		// patch: the incident says until when.
		var until time.Time
		if freezes && !wasOpen && w.patchFirstLocked(team, advisory) {
			until = now.Add(w.config.patchFirst())
		}
		opened := w.ruleLocked(team, rule, true, now, func() watchIncident {
			action := advisoryAction(team.Team, team.Hostname, advisory)
			line := w.patchLine(advisory, until, freezes && until.IsZero())
			if line != "" {
				// hi makes the update: the lead doesn't propose one too.
				action = strings.Replace(action, " "+appLeadProposesUpgrade, "", 1) + "\n" + line
			}
			detail := advisory.Summary + "\n" + action
			return watchIncident{Title: advisoryTitle(team.Team, advisory, advisoryWhy(advisory)),
				Detail: strings.TrimSpace(detail + "\nhttps://osv.dev/vulnerability/" + advisory.ID),
				Tell:   advisory.Part == "app", Push: tier == "kev" && live}
		}, "")
		events = append(events, opened...)
		// Production's own code exploited in the wild, or malware: the
		// team freezes until an admin looks (an image's, the agents', and
		// hi's wait for one: the app may never touch that package). So
		// it does once a package only the build used is live.
		if !freezes {
			delete(team.PatchFirst, rule)
			continue
		}
		reason := ""
		switch {
		case len(opened) > 0:
			reason = fmt.Sprintf("production runs %s %s, which has %s, %s", advisory.Package, advisory.Version, advisory.ID, advisoryWhy(advisory))
		case wasOpen && turned[rule]:
			why := fmt.Sprintf("production now runs %s %s", advisory.Package, advisory.Version)
			if team.Beat.Processes.fresh(now) && slices.Contains(team.Beat.Processes.Packages, advisory.Package) {
				why = fmt.Sprintf("a process in production's box now runs from %s %s", advisory.Package, advisory.Version)
			}
			reason = fmt.Sprintf("%s, which has %s, %s; until now only the app's build used it", why, advisory.ID, advisoryWhy(advisory))
			if w.patchFirstLocked(team, advisory) {
				until = now.Add(w.config.patchFirst())
			}
		}
		if !until.IsZero() {
			// Patch first: the freeze comes later, if at all.
			if team.PatchFirst == nil {
				team.PatchFirst = map[string]time.Time{}
			}
			team.PatchFirst[rule] = until
			continue
		}
		if reason != "" {
			w.freezeForAdvisoryLocked(team, rule, reason, now)
			continue
		}
		if waits, ok := team.PatchFirst[rule]; ok {
			if why := w.patchFirstDueLocked(team, advisory, waits, now); why != "" {
				delete(team.PatchFirst, rule)
				w.freezeForAdvisoryLocked(team, rule, fmt.Sprintf("production runs %s %s, which has %s, %s, and %s", advisory.Package, advisory.Version, advisory.ID, advisoryWhy(advisory), why), now)
			}
		}
	}
	for _, part := range groupOrder {
		group := groups[part]
		rule := advisoryGroupRule(part)
		current[rule] = true
		events = append(events, w.ruleLocked(team, rule, true, now, func() watchIncident {
			return advisoryGroupIncident(team.Team, team.Hostname, group)
		}, "")...)
	}
	for rule := range team.Open {
		if strings.HasPrefix(rule, "advisory:") && !current[rule] {
			delete(team.PatchFirst, rule)
			cleared := advisoryCleared(team, rule, groups)
			cleared += w.unfreezeForFixLocked(team, rule, now)
			events = append(events, w.ruleLocked(team, rule, false, now, nil, cleared)...)
		}
	}
	return events
}

// advisoryCleared says why an advisory incident closed.
func advisoryCleared(team *watchApp, rule string, groups map[string][]apiAdvisory) string {
	if part, ok := strings.CutPrefix(rule, "advisory:part:"); ok {
		if part == "machine" {
			return "The machine now runs a fixed kernel."
		}
		return "The image no longer has those packages at those versions."
	}
	cleared := "Production no longer runs the package at that version."
	if strings.HasSuffix(rule, ":machine") {
		cleared = "The machine now runs a kernel without it."
	}
	for _, advisory := range team.Advisories {
		if advisoryRule(advisory.ID, advisory) == rule && advisory.Ignored != "" {
			cleared = "An owner said it doesn't apply: " + advisory.Ignored
		}
		for _, also := range advisory.Also {
			if advisoryRule(also, advisory) == rule {
				cleared = "It is about the same as " + advisory.ID + ", which is kept instead."
			}
		}
	}
	// One incident per advisory from before hi kept one for all of a
	// part's: still there, now in the part's one incident.
	for part, group := range groups {
		for _, advisory := range group {
			if advisoryRule(advisory.ID, advisory) == rule || slices.ContainsFunc(advisory.Also, func(also string) bool { return advisoryRule(also, advisory) == rule }) {
				return "Still open, now in one incident for all of " + advisoryPartName(part) + "'s advisories: they have one fix."
			}
		}
	}
	// One that named the Linux kernel's headers in an image, which
	// no box runs: hi matches the machine's own kernel instead.
	if id, pkg, _ := strings.Cut(strings.TrimPrefix(rule, "advisory:"), ":"); appKernelSource(pkg) && !strings.HasSuffix(rule, ":machine") {
		cleared = "It named the Linux kernel's headers in an image, which no box runs: the boxes run on the machine's kernel, which doesn't have it."
		for _, advisory := range team.Advisories {
			if advisory.Part == "machine" && (advisory.ID == id || slices.Contains(advisory.Also, id)) {
				cleared = "It is in the machine's Linux kernel, not in hi's base image: every box runs on the machine's kernel, so hi app rebuild doesn't fix it. One incident says what does: updating the machine and restarting it."
			}
		}
	}
	return cleared
}

// advisoryGroupIncident is the one incident for a grouped part's loud
// advisories. One alone reads as it always did.
func advisoryGroupIncident(team, machine string, group []apiAdvisory) watchIncident {
	push := slices.ContainsFunc(group, func(a apiAdvisory) bool { return a.tier() == "kev" })
	if len(group) == 1 {
		advisory := group[0]
		return watchIncident{Title: advisoryTitle(team, advisory, advisoryWhy(advisory)),
			Detail: strings.TrimSpace(advisory.Summary + "\n" + advisoryAction(team, machine, advisory) + "\nhttps://osv.dev/vulnerability/" + advisory.ID),
			Push:   push}
	}
	part := group[0].Part
	kev, critical := 0, 0
	var fixed, packages, lines []string
	for _, advisory := range group {
		switch {
		case advisory.tier() == "kev":
			kev++
		case advisory.Severity == "critical":
			critical++
		}
		for _, version := range advisory.Fixed {
			if !slices.Contains(fixed, version) {
				fixed = append(fixed, version)
			}
		}
		if !slices.Contains(packages, advisory.Package) {
			packages = append(packages, advisory.Package)
		}
		has := advisory.ID
		if len(advisory.Also) > 0 {
			has += " (also " + strings.Join(advisory.Also, ", ") + ")"
		}
		line := fmt.Sprintf("- %s: %s %s, %s", has, advisory.Package, advisory.Version, advisoryWhy(advisory))
		if len(advisory.Fixed) > 0 {
			line += ", fixed in " + strings.Join(advisory.Fixed, ", ")
		}
		lines = append(lines, line+" https://osv.dev/vulnerability/"+advisory.ID)
	}
	var why []string
	if kev > 0 {
		why = append(why, fmt.Sprintf("%d known to be exploited (CISA KEV)", kev))
	}
	if critical > 0 {
		why = append(why, fmt.Sprintf("%d critical", critical))
	}
	if rest := len(group) - kev - critical; rest > 0 {
		why = append(why, fmt.Sprintf("%d likely to be exploited (EPSS)", rest))
	}
	count := fmt.Sprintf("%d advisories (%s)", len(group), strings.Join(why, ", "))
	var title, action string
	switch {
	case part == "machine":
		title = fmt.Sprintf("%s's machine needs an update: its Linux kernel, %s %s, has %s", team, group[0].Package, group[0].Version, count)
		rep := group[0]
		rep.Fixed = fixed
		action = advisoryMachineAction(machine, rep, "fixed in "+strings.Join(fixed, ", "))
		if len(fixed) == 0 {
			action = advisoryMachineAction(machine, rep, "no fixed version yet")
		}
	case part == "image:base":
		title = fmt.Sprintf("%s runs in hi's base image, whose packages (%s) have %s", team, strings.Join(packages, ", "), count)
		action = fmt.Sprintf("All are in hi's base image, which the app and the lead run in. The lead can't change it: someone at the machine runs hi app rebuild %s, which builds the image again with Ubuntu's current packages and restarts the app on it. The image is the machine's, so its other apps have the same advisories, and move to the new image too.", team)
	default:
		title = fmt.Sprintf("%s's memory image (Hindsight) has %s", team, count)
		action = "All are in the image of the lead's memory (Hindsight). A fix comes with a hi that uses a newer image: hi update on the machine."
	}
	return watchIncident{Title: title, Detail: strings.Join(appClipLines(lines, 30), "\n") + "\n" + action, Push: push}
}

// advisoryTitle says where the package is: the app's own, or hi's base
// image, which every team on the machine runs in.
func advisoryTitle(team string, advisory apiAdvisory, why string) string {
	has := advisory.ID
	if len(advisory.Also) > 0 {
		has += " (also " + strings.Join(advisory.Also, ", ") + ")"
	}
	switch {
	case advisory.Part == "app" && advisory.Use == "build" && !advisory.Malicious:
		return fmt.Sprintf("%s's build uses %s %s, which has %s, %s; production doesn't run it", team, advisory.Package, advisory.Version, has, why)
	case advisory.Part == "app":
		return fmt.Sprintf("%s's production runs %s %s, which has %s, %s", team, advisory.Package, advisory.Version, has, why)
	case advisory.Part == "image:base":
		return fmt.Sprintf("%s runs in hi's base image, whose %s %s has %s, %s", team, advisory.Package, advisory.Version, has, why)
	case advisory.Part == "machine":
		return fmt.Sprintf("%s's machine needs an update: its Linux kernel, %s %s, has %s, %s", team, advisory.Package, advisory.Version, has, why)
	case strings.HasPrefix(advisory.Part, "image:"):
		return fmt.Sprintf("%s's memory image (Hindsight) has %s %s, which has %s, %s", team, advisory.Package, advisory.Version, has, why)
	}
	return fmt.Sprintf("%s's machine runs %s %s, which has %s, %s", team, advisory.Package, advisory.Version, has, why)
}

// reportLocked writes the team's weekly report when one is due: the
// advisories not loud enough for an incident that have a fix, and once,
// the ones without. Its app's go in the admin page's Activity, not
// Slack: none of them is urgent.
func (w *appWatcher) reportLocked(team *watchApp, now time.Time) string {
	if now.Sub(team.Reported) < advisoryReportEvery {
		return ""
	}
	if team.NoFixTold == nil {
		team.NoFixTold = map[string]bool{}
	}
	var fixable, noFix, appLines []string
	listed, counts := appFacingAdvisories(team.Advisories)
	loud := map[string]int{} // a part → its advisories open as incidents
	for _, advisory := range listed {
		if tier := advisory.tier(); tier == "kev" || tier == "incident" {
			loud[advisory.Part]++
		}
		if advisory.tier() != "report" {
			continue
		}
		line := fmt.Sprintf("%s %s: %s", advisory.Package, advisory.Version, advisory.ID)
		if advisory.Severity != "" {
			line += " (" + advisory.Severity + ")"
		}
		key := advisory.ID + ":" + advisory.Package
		switch {
		case len(advisory.Fixed) > 0:
			line += ", fixed in " + strings.Join(advisory.Fixed, ", ")
			fixable = append(fixable, line)
		case !team.NoFixTold[key]:
			team.NoFixTold[key] = true
			noFix = append(noFix, line)
		default:
			continue
		}
		if advisory.Part == "app" {
			appLines = append(appLines, line)
		}
	}
	team.Reported = now
	if len(fixable)+len(noFix)+len(counts) == 0 {
		return ""
	}
	open := 0
	for _, n := range loud {
		open += n
	}
	var text strings.Builder
	fmt.Fprintf(&text, ":page_facing_up: *%s's weekly advisories* (production %s): ", team.Team, firstNonEmpty(team.BomVersion, "?"))
	if open > 0 {
		fmt.Fprintf(&text, "%d open as incidents; besides those, ", open)
	}
	fmt.Fprintf(&text, "%d with a fix, %d new without one, in the app, the agents, and hi.\n", len(fixable), len(noFix))
	for _, line := range appClipLines(append(fixable, noFix...), 15) {
		text.WriteString("• " + line + "\n")
	}
	previous := team.ImageTotals
	team.ImageTotals = map[string]int{}
	for _, count := range counts {
		team.ImageTotals[count.Part] = count.Total
		other := ""
		if loud[count.Part] > 0 {
			other = fmt.Sprintf("%d open as incidents, and ", loud[count.Part])
		}
		if count.Part == "machine" {
			fmt.Fprintf(&text, "• %s: %s%d advisories, %d of them fixed in a newer kernel", advisoryPartName(count.Part), other, count.Total, count.Fixable)
		} else {
			fmt.Fprintf(&text, "• %s: %s%d advisories for its OS packages, %d of them with a fix in a newer package", advisoryPartName(count.Part), other, count.Total, count.Fixable)
		}
		if last, ok := previous[count.Part]; ok && last != count.Total {
			fmt.Fprintf(&text, " (%+d since last week)", count.Total-last)
		}
		if count.Fixable+loud[count.Part] > 0 && count.Part == "image:base" {
			fmt.Fprintf(&text, ": hi app rebuild %s on the machine builds the image again with them", team.Team)
		}
		if count.Fixable+loud[count.Part] > 0 && count.Part == "machine" {
			text.WriteString(": the machine itself needs updating, sudo apt full-upgrade and a reboot (ask your IT team); hi app rebuild doesn't change the kernel")
		}
		text.WriteString("\n")
	}
	if len(appLines) > 0 {
		// A line in Activity: none is urgent, as those are incidents.
		team.Report = &apiWatchReport{ID: "r-" + now.UTC().Format("2006-01-02"),
			Text: "this week's advisories for the app's packages, none urgent: " + strings.Join(appClipLines(appLines, 15), "; ") + ". The lead can bring them up to date in one small task when it suits; hi app advisories lists them."}
	}
	return strings.TrimSpace(text.String())
}

// advisoryPartName says which part of the team a bill's part is.
func advisoryPartName(part string) string {
	switch part {
	case "image:base":
		return "hi's base image"
	case "image:memory":
		return "the memory image (Hindsight)"
	case "machine":
		return "the machine's Linux kernel"
	}
	return part
}

func appClipLines(lines []string, limit int) []string {
	if len(lines) <= limit {
		return lines
	}
	return append(lines[:limit:limit], fmt.Sprintf("and %d more", len(lines)-limit))
}
