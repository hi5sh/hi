package cli

// The web reader, release 2: an app's boxes read web pages through
// Firecrawl, and hi holds the key and the rules. Every box gets
// FIRECRAWL_API_URL, its relay's /firecrawl, and a placeholder key, so
// Firecrawl's SDKs, its CLI, and its skills work unchanged; the broker
// checks each call against the app's sites and the site's robots.txt,
// paces it per site, stops it at the app's monthly credits, adds the key,
// the app's country, and a short cache for prices, and logs it.
//
// Spec: docs/specs/ideas/hi_web_reader.md.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// appFirecrawlPath is where a box's relay serves Firecrawl's API.
	appFirecrawlPath = "/firecrawl"
	// appWebDefaultCredits is what an app may spend a month unless its
	// people set another (hi app firecrawl).
	appWebDefaultCredits = 10000
	// appWebPriceMaxAge is the cache a price read gets when it asks for
	// none: Firecrawl's own is two days.
	appWebPriceMaxAge = int64(time.Hour / time.Millisecond)
	// appWebPace is the least time between two reads of one site, and
	// appWebWaitMost the longest a read waits for its turn before it is
	// told to come back.
	appWebPace     = 10 * time.Second
	appWebWaitMost = 60 * time.Second
	// appWebDailyPerSite is how many reads of one site an app makes a day.
	appWebDailyPerSite = 500
	appWebMaxBody      = 1 << 20
	appWebMaxAnswer    = 32 << 20
)

// appWebOwnersHint ends a robots.txt refusal, for the agent.
const appWebOwnersHint = "; the app's owners can decide it may, on the dev page (Keys, Sites)"

// appFirecrawlUpstream is Firecrawl's API; tests replace it.
var appFirecrawlUpstream = "https://api.firecrawl.dev"

// appFirecrawlURL is FIRECRAWL_API_URL in a box.
var appFirecrawlURL = fmt.Sprintf("http://127.0.0.1:%d%s", appBoxModelsPort, appFirecrawlPath)

// appFirecrawlEnv is what every app box and the dev box get.
func appFirecrawlEnv() map[string]string {
	return map[string]string{
		"FIRECRAWL_API_URL": appFirecrawlURL,
		// The relay puts the real key in; Firecrawl's CLI sends none
		// when FIRECRAWL_API_URL is set, its SDKs send this.
		"FIRECRAWL_API_KEY": boxClaudePlacehold,
		// The CLI's usage data, sent when it signs in.
		"FIRECRAWL_NO_TELEMETRY": "1",
	}
}

// appWebConfig is an app's settings for reading the web.
type appWebConfig struct {
	// Country is where the pages are read from (location.country), an
	// ISO code such as GB: Firecrawl reads from the US otherwise, and a
	// shop shows a US visitor other prices.
	Country string `json:"country,omitempty"`
	// MonthlyCredits is what the app may spend a month; 0 is the default.
	MonthlyCredits int `json:"monthly_credits,omitempty"`
	// IgnoreRobots are the sites whose robots.txt an owner decided the
	// app's reads don't follow, each with why: one site at a time, shown
	// in red on the dev page, said in the ops channel, and marked in every
	// read's log line. Nothing else is skipped.
	IgnoreRobots []appWebRobotsSkip `json:"ignore_robots,omitempty"`
}

// appWebRobotsSkip is an owner's decision to read a site against its
// robots.txt.
type appWebRobotsSkip struct {
	Host string    `json:"host"`
	Why  string    `json:"why"`
	By   string    `json:"by"`
	At   time.Time `json:"at"`
}

// robotsSkip is the owners' decision on host's robots.txt, if any.
func (c appConfig) robotsSkip(host string) *appWebRobotsSkip {
	if c.Web == nil {
		return nil
	}
	for i := range c.Web.IgnoreRobots {
		if c.Web.IgnoreRobots[i].Host == host {
			return &c.Web.IgnoreRobots[i]
		}
	}
	return nil
}

// setRobotsSkip records or (why "") removes the decision on host.
func appWebSetRobotsSkip(team, host, why, by string) (appConfig, error) {
	host = appDevSiteHost(host)
	why = strings.TrimSpace(why)
	config, err := loadTeam(team)
	if err != nil {
		return config, err
	}
	if config.Web == nil {
		config.Web = &appWebConfig{}
	}
	config.Web.IgnoreRobots = slices.DeleteFunc(config.Web.IgnoreRobots, func(skip appWebRobotsSkip) bool { return skip.Host == host })
	if why != "" {
		if !boxHostAllowed(appDevAllowHosts(team), host) || appFirecrawlHost(host) {
			return config, fmt.Errorf("%s isn't one of the app's sites; allow it first, then decide on its robots.txt", host)
		}
		config.Web.IgnoreRobots = append(config.Web.IgnoreRobots, appWebRobotsSkip{Host: host, Why: why, By: by, At: time.Now().UTC()})
	}
	return config, saveTeam(config)
}

// webCountry is the app's country, or the machine's (hi server firecrawl).
func (c appConfig) webCountry() string {
	if c.Web != nil && c.Web.Country != "" {
		return c.Web.Country
	}
	return machineFirecrawl().Country
}

// webMonthlyCredits is the app's, or the machine's, or 10,000.
func (c appConfig) webMonthlyCredits() int {
	if c.Web != nil && c.Web.MonthlyCredits > 0 {
		return c.Web.MonthlyCredits
	}
	return machineFirecrawl().monthlyCredits()
}

var appWebCountryPattern = regexp.MustCompile(`^[A-Z]{2}$`)

// appFirecrawlHosts are Firecrawl's own names, which a box never reaches
// itself: its keyless tier and an agent's own sign-up would skip hi.
func appFirecrawlHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	return host == "firecrawl.dev" || strings.HasSuffix(host, ".firecrawl.dev")
}

// appFirecrawlKey is the app's Firecrawl key: the shared key it was
// given, while it still may use it.
func appFirecrawlKey(config appConfig) (string, error) {
	if config.FirecrawlFrom == "" {
		return "", fmt.Errorf("app %s has no Firecrawl key; an admin gives it one: hi app key %s firecrawl --from shared/<name> --country <code>", config.Name, config.Name)
	}
	name, ok := appSharedName(config.FirecrawlFrom)
	if !ok {
		return "", fmt.Errorf("firecrawl_from is %q, not shared/<name>", config.FirecrawlFrom)
	}
	if grant := loadVaultShared()[name]; grant == nil || !slices.Contains(grant.Apps, config.Name) {
		return "", fmt.Errorf("shared/%s isn't given to app %s; an admin gives it: hi server vault shared give %s %s", name, config.Name, name, config.Name)
	}
	return vaultSharedValue(name)
}

// ---------------------------------------------------------------------------
// the relay

// appWebRead is one line of an app's web log: never the page.
type appWebRead struct {
	At      time.Time `json:"at"`
	Slot    string    `json:"slot"`
	Path    string    `json:"path"`
	URL     string    `json:"url,omitempty"`
	Host    string    `json:"host,omitempty"`
	Result  string    `json:"result"`           // ok, page-error, refused, failed
	Why     string    `json:"why,omitempty"`    // a refusal's or failure's reason
	Status  int       `json:"status,omitempty"` // Firecrawl's answer
	Page    int       `json:"page,omitempty"`   // the site's own status
	Credits int       `json:"credits,omitempty"`
	Cache   string    `json:"cache,omitempty"` // hit or miss, when Firecrawl says
	// RobotsIgnored is on a read of a site whose robots.txt the owners
	// decided the app doesn't follow.
	RobotsIgnored bool `json:"robots_ignored,omitempty"`
	// Source is where the page was read: local (the machine's Firecrawl
	// Local, no credits) or cloud; Fallback why Local didn't serve it.
	Source   string `json:"source,omitempty"`
	Fallback string `json:"fallback,omitempty"`
}

func appWebLogPath(team string) string { return filepath.Join(appDir(team), "run", "web.jsonl") }

var appWebLogMu sync.Mutex

func appWebLog(team string, read appWebRead) {
	appWebLogMu.Lock()
	defer appWebLogMu.Unlock()
	path := appWebLogPath(team)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	appWebLogRotate(path, read.At)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	data, _ := json.Marshal(read)
	file.Write(append(data, '\n'))
}

// appWebLogKept is how many months of the log stay.
const appWebLogKept = 12

// appWebLogMonthPath is where a month's log goes when the month is over:
// web-2026-11.jsonl beside web.jsonl.
func appWebLogMonthPath(path string, month time.Time) string {
	return strings.TrimSuffix(path, ".jsonl") + "-" + month.UTC().Format("2006-01") + ".jsonl"
}

// appWebLogRotate sets the log aside when its last line is of an earlier
// month than at. The log grew for ever, and each read through the relay
// reads it whole to count the month's credits and the day's reads.
func appWebLogRotate(path string, at time.Time) {
	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 || !info.ModTime().Before(appWebMonthStart(at)) {
		return
	}
	aside := appWebLogMonthPath(path, info.ModTime())
	if fileExists(aside) {
		return // never over a month that is there already
	}
	if os.Rename(path, aside) != nil {
		return
	}
	oldest := appWebLogMonthPath(path, appWebMonthStart(at).AddDate(0, -appWebLogKept, 0))
	old, _ := filepath.Glob(strings.TrimSuffix(path, ".jsonl") + "-????-??.jsonl")
	for _, file := range old {
		if file < oldest {
			os.Remove(file)
		}
	}
}

// appWebReads are the log's lines since a time, oldest first: the months
// set aside that since reaches into, then this month's.
func appWebReads(team string, since time.Time) []appWebRead {
	path := appWebLogPath(team)
	var reads []appWebRead
	first := appWebLogMonthPath(path, since)
	months, _ := filepath.Glob(strings.TrimSuffix(path, ".jsonl") + "-????-??.jsonl")
	sort.Strings(months)
	for _, file := range months {
		if file >= first {
			reads = append(reads, appWebReadsIn(file, since)...)
		}
	}
	return append(reads, appWebReadsIn(path, since)...)
}

func appWebReadsIn(path string, since time.Time) []appWebRead {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	var reads []appWebRead
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	for scanner.Scan() {
		var read appWebRead
		if json.Unmarshal(scanner.Bytes(), &read) == nil && !read.At.Before(since) {
			reads = append(reads, read)
		}
	}
	return reads
}

// appWebMonthStart is the first moment of now's month, in UTC, as
// Firecrawl's own months aren't the app's to know.
func appWebMonthStart(now time.Time) time.Time {
	now = now.UTC()
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// appWebUsage is what an app spent this month, and read of each site
// today.
func appWebUsage(team string, now time.Time) (credits int, today map[string]int) {
	today = map[string]int{}
	day := now.Add(-24 * time.Hour)
	for _, read := range appWebReads(team, appWebMonthStart(now)) {
		credits += read.Credits
		if read.Host != "" && read.At.After(day) && read.Result != "refused" {
			today[read.Host]++
		}
	}
	return credits, today
}

// appWebPacer spaces an app's reads of each site.
type appWebPacer struct {
	mu   sync.Mutex
	next map[string]time.Time
}

var appWebPacers = struct {
	mu sync.Mutex
	by map[string]*appWebPacer
}{by: map[string]*appWebPacer{}}

func appWebPacerFor(team string) *appWebPacer {
	appWebPacers.mu.Lock()
	defer appWebPacers.mu.Unlock()
	if appWebPacers.by[team] == nil {
		appWebPacers.by[team] = &appWebPacer{next: map[string]time.Time{}}
	}
	return appWebPacers.by[team]
}

// turn is how long a read of host waits for its turn, and takes it; a
// read that would wait longer than most takes none.
func (p *appWebPacer) turn(host string, now time.Time, pace, most time.Duration) (time.Duration, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	at := p.next[host]
	if at.Before(now) {
		at = now
	}
	wait := at.Sub(now)
	if wait > most {
		return wait, false
	}
	p.next[host] = at.Add(pace)
	return wait, true
}

// appWebPace is the pace the relay keeps; tests shorten it.
var appWebPaceNow = appWebPace

// newAppFirecrawlRelay answers a slot's box at /firecrawl/: Firecrawl's
// v2 scrape, map, and search, under the app's rules.
func newAppFirecrawlRelay(team, slot string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, appFirecrawlPath)
		read := appWebRead{At: time.Now().UTC(), Slot: slot, Path: path}
		refuse := func(status int, why string) {
			read.Result, read.Why = "refused", why
			appWebLog(team, read)
			appWebAnswerError(w, status, "hi: "+why)
		}
		switch path {
		case "/v2/scrape", "/v2/map", "/v2/search":
		case "/v2/team/credit-usage":
			// The app's own month, as Firecrawl's answer has it: the key's
			// team is the organisation's, not the app's to see.
			config, err := loadTeam(team)
			if err != nil {
				refuse(http.StatusInternalServerError, err.Error())
				return
			}
			now := time.Now()
			spent, _ := appWebUsage(team, now)
			limit := config.webMonthlyCredits()
			start := appWebMonthStart(now)
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{
				"remainingCredits": max(0, limit-spent), "planCredits": limit,
				"billingPeriodStart": start.Format(time.RFC3339), "billingPeriodEnd": start.AddDate(0, 1, 0).Format(time.RFC3339),
				"note": "hi: the app's own monthly credits, not the Firecrawl account's",
			}})
			return
		default:
			refuse(http.StatusForbidden, "only Firecrawl's /v2/scrape, /v2/map, and /v2/search are here; "+path+" isn't, in this release of hi (crawl, batch scrape, interact, agent, and monitor aren't yet)")
			return
		}
		if r.Method != http.MethodPost {
			refuse(http.StatusMethodNotAllowed, path+" takes a POST")
			return
		}
		config, err := loadTeam(team)
		if err != nil {
			refuse(http.StatusInternalServerError, err.Error())
			return
		}
		key, err := appFirecrawlKey(config)
		if err != nil {
			refuse(http.StatusServiceUnavailable, err.Error())
			return
		}
		var body map[string]any
		if err := json.NewDecoder(io.LimitReader(r.Body, appWebMaxBody)).Decode(&body); err != nil {
			refuse(http.StatusBadRequest, "the request isn't JSON: "+err.Error())
			return
		}
		if path != "/v2/search" {
			target, _ := body["url"].(string)
			read.URL = target
			parsed, err := url.Parse(target)
			if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
				refuse(http.StatusBadRequest, "url is an http(s) address, not "+strconv.Quote(target))
				return
			}
			read.Host = strings.ToLower(parsed.Hostname())
			if why := appWebSiteRefusal(team, read.Host); why != "" {
				refuse(http.StatusForbidden, why)
				return
			}
			if config.robotsSkip(read.Host) != nil {
				read.RobotsIgnored = true
			} else if why := appWebRobotsRefusal(parsed); why != "" {
				refuse(http.StatusForbidden, why+appWebOwnersHint)
				return
			}
		}
		if why := appWebOptionRefusal(path, body); why != "" {
			refuse(http.StatusBadRequest, why)
			return
		}
		now := time.Now()
		spent, today := appWebUsage(team, now)
		if limit := config.webMonthlyCredits(); spent >= limit {
			refuse(http.StatusPaymentRequired, fmt.Sprintf("app %s has spent its %d Firecrawl credits this month (%d); its people can raise it: hi app firecrawl %s --monthly-credits <n>", team, limit, spent, team))
			return
		}
		if read.Host != "" {
			if today[read.Host] >= appWebDailyPerSite {
				refuse(http.StatusTooManyRequests, fmt.Sprintf("app %s read %s %d times in the last day, hi's most for one site", team, read.Host, appWebDailyPerSite))
				return
			}
			wait, ok := appWebPacerFor(team).turn(read.Host, now, appWebPaceNow, appWebWaitMost)
			if !ok {
				w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
				refuse(http.StatusTooManyRequests, fmt.Sprintf("hi reads %s at most once every %s, and the reads waiting for it fill the next minute; try again in %ds", read.Host, appWebPaceNow, int(wait.Seconds())+1))
				return
			}
			if wait > 0 {
				select {
				case <-time.After(wait):
				case <-r.Context().Done():
					return
				}
			}
		}
		// Firecrawl Local on this machine first, when it can serve the read
		// (app_web_local.go); the cloud when it can't.
		if answer, why := appWebTryLocal(r.Context(), path, body, config); answer != nil {
			read.Source, read.Status, read.Result = "local", http.StatusOK, "ok"
			if page := answer.page(); page >= 400 {
				read.Page, read.Result = page, "page-error"
			}
			appWebLog(team, read)
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(answer.body)
			return
		} else {
			read.Fallback = why
		}
		read.Source = "cloud"
		appWebDefaults(path, body, config.webCountry())
		request, _ := json.Marshal(body)
		outgoing, err := http.NewRequestWithContext(r.Context(), http.MethodPost, appFirecrawlUpstream+path, bytes.NewReader(request))
		if err != nil {
			refuse(http.StatusInternalServerError, err.Error())
			return
		}
		outgoing.Header.Set("Authorization", "Bearer "+key)
		outgoing.Header.Set("Content-Type", "application/json")
		response, err := appWebClient.Do(outgoing)
		if err != nil {
			read.Result, read.Why = "failed", "Firecrawl can't be reached: "+err.Error()
			appWebLog(team, read)
			appWebAnswerError(w, http.StatusBadGateway, "hi: "+read.Why)
			return
		}
		defer response.Body.Close()
		answer, err := io.ReadAll(io.LimitReader(response.Body, appWebMaxAnswer))
		if err != nil {
			read.Result, read.Why = "failed", "Firecrawl's answer broke off: "+err.Error()
			appWebLog(team, read)
			appWebAnswerError(w, http.StatusBadGateway, "hi: "+read.Why)
			return
		}
		read.Status = response.StatusCode
		appWebNote(&read, path, body, answer)
		appWebLog(team, read)
		w.Header().Set("Content-Type", firstNonEmpty(response.Header.Get("Content-Type"), "application/json"))
		if retry := response.Header.Get("Retry-After"); retry != "" {
			w.Header().Set("Retry-After", retry)
		}
		w.WriteHeader(response.StatusCode)
		w.Write(answer)
	})
}

var appWebClient = &http.Client{Timeout: 3 * time.Minute}

// appWebAnswerError answers as Firecrawl does, so an SDK shows the reason.
func appWebAnswerError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"success": false, "error": message})
}

// appWebSiteRefusal says why the app may not read host: the same sites
// its dev box may reach, which its owners allow (hi dev allow).
func appWebSiteRefusal(team, host string) string {
	if appFirecrawlHost(host) {
		return "Firecrawl's own site isn't read through Firecrawl"
	}
	if boxHostAllowed(appDevAllowHosts(team), host) {
		return ""
	}
	return fmt.Sprintf("app %s's owners haven't allowed %s; in the dev box, ask for it: hi dev allow %s --why \"<what for>\"", team, host, host)
}

// appWebOptionRefusal says why a request's options aren't taken: those
// that click and type, keep a browser's sign-ins, bypass a site's
// refusal, or read pages the site check didn't see.
func appWebOptionRefusal(path string, body map[string]any) string {
	options := body
	if path == "/v2/search" {
		if _, ok := body["scrapeOptions"]; ok {
			return "a search here gives results, not their pages: read each result with /v2/scrape, which checks its site"
		}
	}
	if _, ok := options["actions"]; ok {
		return "actions (clicks, typing, scripts) aren't taken through hi yet; read the page as it loads"
	}
	if _, ok := options["profile"]; ok {
		return "browser profiles (kept sign-ins) aren't taken through hi; pages behind a sign-in come later, in hi's own browser"
	}
	if proxy, ok := options["proxy"].(string); ok && (proxy == "stealth" || proxy == "enhanced") {
		return "hi doesn't ask for Firecrawl's " + proxy + " proxies; a site that refuses automated visitors is a gap, or has an API"
	}
	if _, ok := options["lockdown"]; ok && path != "/v2/scrape" {
		return "lockdown is for /v2/scrape"
	}
	return ""
}

// appWebDefaults puts the app's country and a price's short cache in a
// request that has none.
func appWebDefaults(path string, body map[string]any, country string) {
	if path != "/v2/scrape" {
		return
	}
	if _, ok := body["location"]; !ok && country != "" {
		body["location"] = map[string]any{"country": country}
	}
	if _, ok := body["maxAge"]; !ok && appWebWantsData(body) {
		body["maxAge"] = appWebPriceMaxAge
	}
}

// appWebWantsData is whether a scrape asks for structured data: a
// product, or JSON, which is how prices are read.
func appWebWantsData(body map[string]any) bool {
	formats, _ := body["formats"].([]any)
	for _, format := range formats {
		switch f := format.(type) {
		case string:
			if f == "product" || f == "json" {
				return true
			}
		case map[string]any:
			if kind, _ := f["type"].(string); kind == "product" || kind == "json" {
				return true
			}
		}
	}
	return false
}

// appWebNote reads what the log keeps from Firecrawl's answer: the
// credits, the site's own status, and whether the cache answered.
func appWebNote(read *appWebRead, path string, body map[string]any, answer []byte) {
	var parsed struct {
		Success     *bool  `json:"success"`
		Error       string `json:"error"`
		CreditsUsed *int   `json:"creditsUsed"`
		Data        struct {
			Metadata struct {
				StatusCode  int    `json:"statusCode"`
				CreditsUsed *int   `json:"creditsUsed"`
				CacheState  string `json:"cacheState"`
			} `json:"metadata"`
		} `json:"data"`
	}
	json.Unmarshal(answer, &parsed)
	meta := parsed.Data.Metadata
	read.Page, read.Cache = meta.StatusCode, meta.CacheState
	switch {
	case meta.CreditsUsed != nil:
		read.Credits = *meta.CreditsUsed
	case parsed.CreditsUsed != nil:
		read.Credits = *parsed.CreditsUsed
	case read.Status == http.StatusOK && path == "/v2/map":
		read.Credits = 1
	case read.Status == http.StatusOK && path == "/v2/search":
		limit := 5
		if n, ok := body["limit"].(float64); ok && n > 0 {
			limit = int(n)
		}
		read.Credits = 2 * ((limit + 9) / 10)
	case read.Status == http.StatusOK:
		read.Credits = 1
	}
	switch {
	case read.Status != http.StatusOK || (parsed.Success != nil && !*parsed.Success):
		read.Result, read.Why = "failed", parsed.Error
	case meta.StatusCode >= 400:
		// Firecrawl says success for a 404 or a refusal, and charges it.
		read.Result = "page-error"
	default:
		read.Result = "ok"
	}
}

// ---------------------------------------------------------------------------
// robots.txt (RFC 9309)

// appWebRobotsAgent is the token Firecrawl's own reads answer to.
const appWebRobotsAgent = "firecrawlagent"

type appWebRobotsRule struct {
	allow   bool
	pattern string
}

type appWebRobotsEntry struct {
	rules   []appWebRobotsRule
	refused string // a whole-site refusal: robots.txt answered 5xx
	at      time.Time
}

var appWebRobotsCache = struct {
	mu sync.Mutex
	by map[string]appWebRobotsEntry
}{by: map[string]appWebRobotsEntry{}}

// appWebRobotsFetch reads a site's robots.txt; tests replace it.
var appWebRobotsFetch = func(origin string) (int, string, error) {
	request, _ := http.NewRequest(http.MethodGet, origin+"/robots.txt", nil)
	// Some sites refuse a library's own user agent, robots.txt included.
	request.Header.Set("User-Agent", "Mozilla/5.0 (compatible; hi-web-reader; +https://hi5.sh)")
	response, err := (&http.Client{Timeout: 15 * time.Second}).Do(request)
	if err != nil {
		return 0, "", err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 512<<10))
	return response.StatusCode, string(data), err
}

// appWebRobotsRefusal says why robots.txt refuses the page, if it does.
// A robots.txt that is missing or unreadable allows all; one that answers
// 5xx refuses all, for now (RFC 9309, 2.3.1.4).
func appWebRobotsRefusal(page *url.URL) string {
	origin := page.Scheme + "://" + page.Host
	appWebRobotsCache.mu.Lock()
	entry, ok := appWebRobotsCache.by[origin]
	appWebRobotsCache.mu.Unlock()
	if !ok || time.Since(entry.at) > time.Hour {
		entry = appWebRobotsEntry{at: time.Now()}
		status, text, err := appWebRobotsFetch(origin)
		switch {
		case err != nil:
		case status >= 500:
			entry.refused = fmt.Sprintf("%s's robots.txt answers %d, which means no automated reads for now", page.Host, status)
		case status == http.StatusOK:
			entry.rules = appWebRobotsRules(text, appWebRobotsAgent)
		}
		appWebRobotsCache.mu.Lock()
		appWebRobotsCache.by[origin] = entry
		appWebRobotsCache.mu.Unlock()
	}
	if entry.refused != "" {
		return entry.refused
	}
	path := page.EscapedPath()
	if path == "" {
		path = "/"
	}
	if page.RawQuery != "" {
		path += "?" + page.RawQuery
	}
	if allow, rule := appWebRobotsAllows(entry.rules, path); !allow {
		return fmt.Sprintf("%s's robots.txt says no automated reads of %s (Disallow: %s)", page.Host, path, rule)
	}
	return ""
}

// appWebRobotsRules are the rules robots.txt has for agent, or else for
// everyone: one group's, as a group names several agents at once.
func appWebRobotsRules(text, agent string) []appWebRobotsRule {
	groups := map[string][]appWebRobotsRule{}
	var agents []string
	inRules := false
	for _, line := range strings.Split(text, "\n") {
		line, _, _ = strings.Cut(line, "#")
		field, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		field, value = strings.ToLower(strings.TrimSpace(field)), strings.TrimSpace(value)
		switch field {
		case "user-agent":
			if inRules {
				agents, inRules = nil, false
			}
			name := strings.ToLower(value)
			agents = append(agents, name)
			if _, seen := groups[name]; !seen {
				groups[name] = nil
			}
		case "allow", "disallow":
			if len(agents) == 0 {
				continue
			}
			inRules = true
			if value == "" {
				continue
			}
			for _, name := range agents {
				groups[name] = append(groups[name], appWebRobotsRule{allow: field == "allow", pattern: value})
			}
		}
	}
	if rules, ok := groups[agent]; ok {
		return rules
	}
	return groups["*"]
}

// appWebRobotsAllows applies the longest matching rule; Allow wins a tie.
func appWebRobotsAllows(rules []appWebRobotsRule, path string) (bool, string) {
	best, found := appWebRobotsRule{allow: true}, false
	for _, rule := range rules {
		if !appWebRobotsMatch(rule.pattern, path) {
			continue
		}
		if !found || len(rule.pattern) > len(best.pattern) || (len(rule.pattern) == len(best.pattern) && rule.allow) {
			best, found = rule, true
		}
	}
	return best.allow, best.pattern
}

// appWebRobotsMatch matches a rule's path pattern: * is any run of
// characters, and a final $ ends the path.
func appWebRobotsMatch(pattern, path string) bool {
	anchored := strings.HasSuffix(pattern, "$")
	expr := "^" + strings.ReplaceAll(regexp.QuoteMeta(strings.TrimSuffix(pattern, "$")), `\*`, ".*")
	if anchored {
		expr += "$"
	}
	matched, err := regexp.MatchString(expr, path)
	return err == nil && matched
}

// ---------------------------------------------------------------------------
// the commands

// appKeyFirecrawl is hi app key <name> firecrawl --from shared/<name>
// --country <code>, or --unset.
func appKeyFirecrawl(config appConfig, from, country string, unset bool, stdout io.Writer) error {
	if unset {
		config.FirecrawlFrom = ""
		if err := saveTeam(config); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "App %s reads no web pages through hi now; FIRECRAWL_API_URL answers that it has no key.\n", config.Name)
		return nil
	}
	if from == "" {
		return errors.New("Firecrawl's key is a shared key: hi app key " + config.Name + " firecrawl --from shared/<name> --country <code> (hi server vault shared)")
	}
	name, ok := appSharedName(from)
	if !ok {
		return fmt.Errorf("--from takes a shared key, shared/<name>; %q isn't one", from)
	}
	if grant := loadVaultShared()[name]; grant == nil {
		return fmt.Errorf("the server has no shared key %s (hi server vault shared)", name)
	} else if !slices.Contains(grant.Apps, config.Name) {
		return fmt.Errorf("shared/%s isn't shared to app %s; an admin shares it: hi server vault shared give %s %s", name, config.Name, name, config.Name)
	}
	country = strings.ToUpper(strings.TrimSpace(country))
	if country != "" && !appWebCountryPattern.MatchString(country) {
		return fmt.Errorf("--country is a two-letter country code, such as GB, not %q", country)
	}
	if country == "" && config.webCountry() == "" {
		return errors.New("say where the app reads pages from, as a country code: --country GB (Firecrawl reads from the US otherwise, and shops show a US visitor other prices); hi server firecrawl --country sets one for every app")
	}
	if _, err := vaultSharedValue(name); err != nil {
		return err
	}
	config.FirecrawlFrom = "shared/" + name
	if country != "" {
		if config.Web == nil {
			config.Web = &appWebConfig{}
		}
		config.Web.Country = country
	}
	if err := saveTeam(config); err != nil {
		return err
	}
	vaultAudit(webActor(), "vault.shared-use", vaultSharedPath(name), config.Name+"'s Firecrawl key")
	fmt.Fprintf(stdout, "App %s reads web pages through hi with shared/%s now, from %s: its boxes have FIRECRAWL_API_URL. Up to %d credits a month (hi app firecrawl %s).\n",
		config.Name, name, config.webCountry(), config.webMonthlyCredits(), config.Name)
	return nil
}

// appWebCommand is hi app firecrawl <name> [--country <code>] [--monthly-credits <n>].
func appWebCommand(args []string, stdout io.Writer) error {
	usage := usageError{"usage: hi app firecrawl <name> [--country <code>|default] [--monthly-credits <n>|default]\n       hi app firecrawl <name> --ignore-robots <site> --why \"<reason>\"\n       hi app firecrawl <name> --obey-robots <site>"}
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return usage
	}
	config, err := loadTeam(args[0])
	if err != nil {
		return err
	}
	if len(args) >= 3 && (args[1] == "--ignore-robots" || args[1] == "--obey-robots") {
		why := ""
		if args[1] == "--ignore-robots" {
			if len(args) != 5 || args[3] != "--why" || strings.TrimSpace(args[4]) == "" {
				return errors.New("say why the app reads " + args[2] + " against its robots.txt: --why \"<reason>\"")
			}
			why = args[4]
		} else if len(args) != 3 {
			return usage
		}
		if config, err = appWebSetRobotsSkip(config.Name, args[2], why, webActor()); err != nil {
			return err
		}
		printAppWeb(config, time.Now(), stdout)
		return nil
	}
	changed := false
	for i := 1; i < len(args); i++ {
		if i+1 >= len(args) {
			return usage
		}
		if config.Web == nil {
			config.Web = &appWebConfig{}
		}
		switch args[i] {
		case "--country":
			country := strings.ToUpper(args[i+1])
			switch {
			case country == "DEFAULT":
				country = ""
			case !appWebCountryPattern.MatchString(country):
				return fmt.Errorf("--country is a two-letter country code, such as GB, or default (the machine's); not %q", args[i+1])
			}
			config.Web.Country = country
		case "--monthly-credits":
			n := 0
			if args[i+1] != "default" {
				var err error
				n, err = strconv.Atoi(strings.ReplaceAll(args[i+1], ",", ""))
				if err != nil || n <= 0 {
					return fmt.Errorf("--monthly-credits is a number above 0, or default (the machine's); not %q", args[i+1])
				}
			}
			config.Web.MonthlyCredits = n
		default:
			return usage
		}
		i++
		changed = true
	}
	if changed {
		if err := saveTeam(config); err != nil {
			return err
		}
	}
	printAppWeb(config, time.Now(), stdout)
	return nil
}

func printAppWeb(config appConfig, now time.Time, stdout io.Writer) {
	key := "none (hi app key " + config.Name + " firecrawl --from shared/<name> --country <code>)"
	if config.FirecrawlFrom != "" {
		key = config.FirecrawlFrom
		if _, err := appFirecrawlKey(config); err != nil {
			key += ", which gives nothing: " + err.Error()
		}
	}
	fmt.Fprintf(stdout, "Firecrawl key:  %s\n", key)
	fmt.Fprintf(stdout, "Reads from:     %s\n", firstNonEmpty(config.webCountry(), "not set (Firecrawl reads from the US)"))
	spent, _ := appWebUsage(config.Name, now)
	fmt.Fprintf(stdout, "This month:     %d of %d credits\n", spent, config.webMonthlyCredits())
	if config.Web != nil {
		for _, skip := range config.Web.IgnoreRobots {
			fmt.Fprintf(stdout, "Ignores robots.txt: %s, decided by %s on %s: %s\n", skip.Host, skip.By, skip.At.Local().Format("Jan 2"), skip.Why)
		}
	}
	reads := appWebReads(config.Name, now.Add(-7*24*time.Hour))
	if len(reads) == 0 {
		fmt.Fprintln(stdout, "Last 7 days:    no reads")
		return
	}
	counts := map[string]int{}
	for _, read := range reads {
		counts[read.Result]++
	}
	var parts []string
	for _, result := range []string{"ok", "page-error", "refused", "failed"} {
		if counts[result] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[result], result))
		}
	}
	fmt.Fprintf(stdout, "Last 7 days:    %d reads: %s\n", len(reads), strings.Join(parts, ", "))
	shown := 0
	for i := len(reads) - 1; i >= 0 && shown < 5; i-- {
		read := reads[i]
		if read.Result == "ok" {
			continue
		}
		fmt.Fprintf(stdout, "  %s  %-10s %s %s\n", read.At.Local().Format("Jan 2 15:04"), read.Result, firstNonEmpty(read.URL, read.Path), appDevParen(read.Why))
		shown++
	}
}

// ---------------------------------------------------------------------------
// the dev page (Keys, Sites)

// appDevFirecrawlView is the dev page's view of the app's web reads.
type appDevFirecrawlView struct {
	Key        string                   `json:"key,omitempty"` // shared/<name>
	KeyProblem string                   `json:"key_problem,omitempty"`
	Country    string                   `json:"country,omitempty"`
	Credits    int                      `json:"credits"`
	LocalReads int                      `json:"local_reads"`
	Limit      int                      `json:"limit"`
	Sites      []appDevFirecrawlSite    `json:"sites,omitempty"`
	Refused    []appDevFirecrawlRefused `json:"refused,omitempty"`
}

// appDevFirecrawlSite is one site's reads and robots.txt decision.
type appDevFirecrawlSite struct {
	Host   string            `json:"host"`
	Today  int               `json:"today"`
	Last   string            `json:"last,omitempty"`
	Robots *appWebRobotsSkip `json:"ignore_robots,omitempty"`
}

// appDevFirecrawlRefused is a read hi refused lately, with why.
type appDevFirecrawlRefused struct {
	URL   string    `json:"url"`
	Why   string    `json:"why"`
	Times int       `json:"times"`
	Last  time.Time `json:"last"`
}

func appDevFirecrawl(config appConfig, now time.Time) *appDevFirecrawlView {
	view := &appDevFirecrawlView{Key: config.FirecrawlFrom, Country: config.webCountry(), Limit: config.webMonthlyCredits()}
	if config.FirecrawlFrom != "" {
		if _, err := appFirecrawlKey(config); err != nil {
			view.KeyProblem = err.Error()
		}
	}
	spent, today := appWebUsage(config.Name, now)
	view.Credits = spent
	last := map[string]string{}
	refused := map[string]*appDevFirecrawlRefused{}
	var order []string
	for _, read := range appWebReads(config.Name, appWebMonthStart(now)) {
		if read.Source == "local" {
			view.LocalReads++
		}
	}
	for _, read := range appWebReads(config.Name, now.Add(-7*24*time.Hour)) {
		if read.Host != "" {
			last[read.Host] = read.Result
			if read.Source == "local" && read.Result == "ok" {
				last[read.Host] = "ok, on this machine"
			}
		}
		if read.Result == "refused" && read.URL != "" {
			key := read.URL + "\x00" + read.Why
			if refused[key] == nil {
				// The hint to the agent is the owners' own button here.
				why, _, _ := strings.Cut(read.Why, appWebOwnersHint)
				refused[key] = &appDevFirecrawlRefused{URL: read.URL, Why: why}
				order = append(order, key)
			}
			refused[key].Times++
			refused[key].Last = read.At
		}
	}
	hosts := []string{}
	for host := range last {
		hosts = append(hosts, host)
	}
	if config.Web != nil {
		for _, skip := range config.Web.IgnoreRobots {
			if !slices.Contains(hosts, skip.Host) {
				hosts = append(hosts, skip.Host)
			}
		}
	}
	slices.Sort(hosts)
	for _, host := range hosts {
		view.Sites = append(view.Sites, appDevFirecrawlSite{Host: host, Today: today[host], Last: last[host], Robots: config.robotsSkip(host)})
	}
	slices.SortFunc(order, func(a, b string) int { return refused[b].Last.Compare(refused[a].Last) })
	for i, key := range order {
		if i == 10 {
			break
		}
		view.Refused = append(view.Refused, *refused[key])
	}
	return view
}

// devWebSet is an owner's change on the dev page: the country, or a
// site's robots.txt decision, which the ops channel hears.
func (b *appBroker) devWebSet(person appPersonKey, country, host, why string, obey bool) error {
	if country != "" {
		country = strings.ToUpper(strings.TrimSpace(country))
		if !appWebCountryPattern.MatchString(country) {
			return fmt.Errorf("the country is a two-letter code, such as GB, not %q", country)
		}
		config, err := loadTeam(b.team)
		if err != nil {
			return err
		}
		if config.Web == nil {
			config.Web = &appWebConfig{}
		}
		config.Web.Country = country
		return saveTeam(config)
	}
	if host == "" {
		return errors.New("say which site")
	}
	if !obey && strings.TrimSpace(why) == "" {
		return errors.New("say why the app reads " + host + " against its robots.txt")
	}
	if obey {
		why = ""
	}
	config, err := appWebSetRobotsSkip(b.team, host, why, firstNonEmpty(person.Name, person.User))
	if err != nil {
		return err
	}
	if b.channel != nil {
		text := fmt.Sprintf(":spider_web: %s decided the app reads *%s* against its robots.txt: %s. The app's reads of it are marked; the dev page (Keys, Sites) undoes it.", appMention(person.User), appDevSiteHost(host), appSlackEscape(strings.TrimSpace(why)))
		if obey {
			text = fmt.Sprintf(":spider_web: %s decided the app follows *%s*'s robots.txt again.", appMention(person.User), appDevSiteHost(host))
		}
		b.channel.post(config.opsChannel(), text)
	}
	return nil
}
