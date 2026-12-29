package cli

// App usage: how much people use an app, and which of its parts. The
// relay in front of the app (net_expose_relay.go) sees every request to
// it, whatever the app is written in, so it counts them: the time people
// spend with the app, by day, and each part of it, a page or a call, with
// how many people use it and when it was last used. The dev page's Usage
// shows it to the people who build the app, and hi app usage prints it.
//
// The time is what the requests say, not what a script in the page says:
// a visit starts with a person's request and goes on while they make more,
// with a pause of up to usagePause between them, and counts at least
// usageLeast. Requests a program makes in the page on a timer, the same
// one at the same interval, are not a person: they don't keep a visit
// going, so a tab left open all night counts its first minute, no more.
// Files (scripts, styles, pictures) are not parts of the app, and don't
// count. A program, such as a script that calls the app's API, counts in
// the parts it calls, apart from the people, and no time.
//
// The count is in a folder of the relay's, one file a month; several
// relays can count into one folder (a slot's address on the internet and
// its internal one), each adding to the file under a lock. People are
// kept as a salted hash of who they are: their email when the app's
// sign-in is on, else a random key in a cookie of hi's that the app never
// sees, else their address and browser.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
)

const (
	// usagePause is the longest pause between a person's requests that
	// keeps their visit going: they read the page, or think.
	usagePause = 10 * time.Minute
	// usageLeast is the least a visit counts: one page, read.
	usageLeast = time.Minute
	// usageSiblings is how many parts that differ only in one piece of
	// their path are one part with a name there: /users/ana, /users/bo,
	// and 28 more are /users/:name.
	usageSiblings = 30
	// usageMostParts is the most parts a month keeps; more go in one.
	usageMostParts = 1000
	// usageMostPeople is the most people a part keeps by day.
	usageMostPeople = 200
	// usageSeenCookie is the visitor's key, for a person not signed in.
	usageSeenCookie = "hi_seen"
	usageSeenLasts  = 365 * 24 * time.Hour
	// usageOther is where parts past usageMostParts go.
	usageOther = "(other parts)"
)

// usageFlushEvery is how often a counter writes what it counted.
var usageFlushEvery = time.Minute

// usageMonth is a month's file, YYYY-MM.json: each day, and each part.
type usageMonth struct {
	Days  map[string]*usageDay  `json:"days,omitempty"`  // "2026-12-05", UTC
	Parts map[string]*usagePart `json:"parts,omitempty"` // "GET /orders/:id"
}

// usageDay is one day of the app.
type usageDay struct {
	// Seconds is the time people spent with the app; Team the part of it
	// by its owners and developers, when the sign-in says who they are.
	Seconds int64 `json:"seconds,omitempty"`
	Team    int64 `json:"team_seconds,omitempty"`
	Visits  int   `json:"visits,omitempty"`
	// Pages are the pages people opened; Requests everything they and
	// programs asked of the app, files left out; Programs those of
	// programs; Errors the answers of 500 and up.
	Pages    int `json:"pages,omitempty"`
	Requests int `json:"requests,omitempty"`
	Programs int `json:"programs,omitempty"`
	Errors   int `json:"errors,omitempty"`
	// People are the people that day, each "team" or "".
	People map[string]string `json:"people,omitempty"`
}

// usagePart is one part of the app in a month: a page or a call.
type usagePart struct {
	Page bool                     `json:"page,omitempty"` // people open it as a page
	Last int64                    `json:"last,omitempty"` // when it was last used, Unix
	Days map[string]*usagePartDay `json:"days,omitempty"` // "05"
}

type usagePartDay struct {
	Requests int      `json:"requests,omitempty"`
	Programs int      `json:"programs,omitempty"`
	Errors   int      `json:"errors,omitempty"`
	People   []string `json:"people,omitempty"`
}

// usageEvent is one request to the app, as the relay saw it.
type usageEvent struct {
	At      time.Time
	Visitor string // who, before the hash
	Team    bool   // an owner or a developer, by the sign-in
	Browser bool   // a person's browser, not a program
	Page    bool   // a page, opened in a browser
	File    bool   // a script, a style, a picture: no part
	Method  string
	Path    string
	Query   string
	Status  int
}

// usageVisitor is a person's visit so far, in memory.
type usageVisitor struct {
	start, last time.Time
	team        bool
	// recent is each request's last two times, in ms: three at one
	// interval are a timer.
	recent map[string][2]int64
}

// usageCounter counts a relay's requests into a folder.
type usageCounter struct {
	dir      string
	mu       sync.Mutex
	salt     []byte
	pending  map[string]*usageMonth // by month, not written yet
	visitors map[string]*usageVisitor
}

func newUsageCounter(dir string) *usageCounter {
	return &usageCounter{dir: dir, pending: map[string]*usageMonth{}, visitors: map[string]*usageVisitor{}}
}

// hash is who someone is in the files: salted, so the files don't say,
// with one salt in the folder, so every relay counts them as one.
func (u *usageCounter) hash(who string) string {
	if u.salt == nil {
		u.salt = usageSalt(u.dir)
	}
	sum := sha256.Sum256(append(append([]byte{}, u.salt...), who...))
	return hex.EncodeToString(sum[:8])
}

func usageSalt(dir string) []byte {
	path := filepath.Join(dir, "salt")
	for range 2 {
		if data, err := os.ReadFile(path); err == nil && len(data) >= 16 {
			return data
		}
		os.MkdirAll(dir, 0o700)
		if file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil {
			salt := randomBytes(16)
			file.Write(salt)
			file.Close()
			return salt
		}
	}
	return []byte("hi usage")
}

// add counts a request.
func (u *usageCounter) add(e usageEvent) {
	if u == nil || e.Method == http.MethodOptions || e.File {
		return
	}
	at := e.At.UTC()
	u.mu.Lock()
	defer u.mu.Unlock()
	month := u.pending[at.Format("2006-01")]
	if month == nil {
		month = &usageMonth{Days: map[string]*usageDay{}, Parts: map[string]*usagePart{}}
		u.pending[at.Format("2006-01")] = month
	}
	day := month.Days[at.Format("2006-01-02")]
	if day == nil {
		day = &usageDay{People: map[string]string{}}
		month.Days[at.Format("2006-01-02")] = day
	}
	who := u.hash(e.Visitor)
	name := e.Method + " " + usagePattern(e.Path)
	part := month.Parts[name]
	if part == nil {
		part = &usagePart{Days: map[string]*usagePartDay{}}
		month.Parts[name] = part
	}
	part.Page = part.Page || e.Page
	part.Last = max(part.Last, at.Unix())
	partDay := part.Days[at.Format("02")]
	if partDay == nil {
		partDay = &usagePartDay{}
		part.Days[at.Format("02")] = partDay
	}
	day.Requests++
	partDay.Requests++
	if e.Status >= 500 {
		day.Errors++
		partDay.Errors++
	}
	if !e.Browser {
		day.Programs++
		partDay.Programs++
		return
	}
	if e.Page {
		day.Pages++
	}
	partDay.People = usageAddPerson(partDay.People, who)

	// The time: a person's request, not their page's timer, keeps their
	// visit going.
	visitor := u.visitors[who]
	if visitor == nil {
		visitor = &usageVisitor{recent: map[string][2]int64{}}
		u.visitors[who] = visitor
	}
	if usageTimer(visitor, e.Method+" "+e.Path+"?"+usageQuery(e.Query), at) {
		return
	}
	kind := ""
	if e.Team {
		kind = "team"
	}
	if _, ok := day.People[who]; !ok || kind != "" {
		day.People[who] = kind
	}
	counted := func(v *usageVisitor) time.Duration { return max(v.last.Sub(v.start), usageLeast) }
	var more time.Duration
	switch {
	case visitor.start.IsZero() || at.Sub(visitor.last) > usagePause:
		visitor.start, visitor.last = at, at
		day.Visits++
		more = usageLeast
	case at.After(visitor.last):
		before := counted(visitor)
		visitor.last = at
		more = counted(visitor) - before
	}
	visitor.team = visitor.team || e.Team
	day.Seconds += int64(more / time.Second)
	if visitor.team {
		day.Team += int64(more / time.Second)
	}
}

// usageTimer says a request is a timer's: the same request a third time
// at the same interval, within a fifth of it or 2 seconds. A person who
// asks for one thing again doesn't wait to the second.
func usageTimer(v *usageVisitor, key string, at time.Time) bool {
	now := at.UnixMilli()
	seen := v.recent[key]
	timer := false
	if seen[0] > 0 && seen[1] > 0 {
		before, after := seen[1]-seen[0], now-seen[1]
		timer = before > 0 && after > 0 && abs64(before-after) <= max(2000, after/5)
	}
	if len(v.recent) >= 200 && seen == [2]int64{} {
		clear(v.recent)
	}
	v.recent[key] = [2]int64{seen[1], now}
	return timer
}

func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// usageQuery is a query as a timer's requests repeat it: without the
// values that change on each, such as the time to keep a cache away.
func usageQuery(query string) string {
	var kept []string
	for _, pair := range strings.Split(query, "&") {
		name, value, _ := strings.Cut(pair, "=")
		if pair == "" || name == "_" || len(value) >= 9 && strings.Trim(value, "0123456789.") == "" {
			continue
		}
		kept = append(kept, pair)
	}
	sort.Strings(kept)
	return strings.Join(kept, "&")
}

func usageAddPerson(people []string, who string) []string {
	if len(people) >= usageMostPeople {
		return people
	}
	i := sort.SearchStrings(people, who)
	if i < len(people) && people[i] == who {
		return people
	}
	return append(people[:i], append([]string{who}, people[i:]...)...)
}

var (
	usageUUID  = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	usageHex   = regexp.MustCompile(`^[0-9a-fA-F]{12,}$`)
	usageDate  = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)
	usageDigit = regexp.MustCompile(`[0-9]`)
	usageAlpha = regexp.MustCompile(`[A-Za-z]`)
)

// usagePattern is a path as a part of the app: a piece that is a number,
// a date, or a key, such as a UUID, is :id or :date, so /orders/12 and
// /orders/13 are one part.
func usagePattern(path string) string {
	if path == "" {
		return "/"
	}
	pieces := strings.Split(path, "/")
	if len(pieces) > 9 {
		pieces = append(pieces[:9], "…")
	}
	for i, piece := range pieces {
		switch {
		case piece == "":
		case strings.Trim(piece, "0123456789") == "":
			pieces[i] = ":id"
		case usageDate.MatchString(piece):
			pieces[i] = ":date"
		case usageUUID.MatchString(piece), usageHex.MatchString(piece) && usageDigit.MatchString(piece),
			len(piece) >= 20 && usageDigit.MatchString(piece) && usageAlpha.MatchString(piece), len(piece) > 40:
			pieces[i] = ":id"
		}
	}
	return clipRunes(strings.Join(pieces, "/"), 160)
}

// usageFileExtensions are files, not parts of the app.
var usageFileExtensions = map[string]bool{
	".js": true, ".mjs": true, ".css": true, ".map": true, ".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".svg": true,
	".webp": true, ".avif": true, ".ico": true, ".woff": true, ".woff2": true, ".ttf": true, ".otf": true, ".eot": true,
	".mp4": true, ".webm": true, ".mp3": true, ".wav": true, ".wasm": true, ".webmanifest": true,
}

// usageIsFile says a request is for a file the page uses: by what the
// browser says it is for, or by its name.
func usageIsFile(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Dest") {
	case "script", "style", "image", "font", "manifest", "audio", "video", "track", "worker", "sharedworker", "serviceworker", "audioworklet", "paintworklet", "object", "embed":
		return true
	}
	switch r.URL.Path {
	case "/favicon.ico", "/robots.txt", "/sitemap.xml":
		return true
	}
	return usageFileExtensions[strings.ToLower(filepath.Ext(r.URL.Path))]
}

// usageSee is a request to the app, before the app answers it: who sent
// it, and what it is. It takes hi's cookie out of the request, and gives
// a browser that opens a page without it a new one. plain is a relay on
// plain HTTP, whose cookies can't be Secure.
func usageSee(w http.ResponseWriter, r *http.Request, plain bool) usageEvent {
	e := usageEvent{At: time.Now(), Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, File: usageIsFile(r),
		Page:    netExposePageLoad(r) || netExposeFrameLoad(r),
		Browser: r.Header.Get("Sec-Fetch-Mode") != "" || strings.Contains(r.Header.Get("User-Agent"), "Mozilla/")}
	switch r.Header.Get(netExposeLevelHeader) {
	case appLevelOwner, appLevelDeveloper:
		e.Team = true
	}
	seen := ""
	if cookie, err := r.Cookie(usageSeenCookie); err == nil && netExposeUserKey.MatchString(cookie.Value) {
		seen = cookie.Value
	}
	if r.Header.Get("Cookie") != "" {
		netExposeDropCookie(r, usageSeenCookie)
	}
	if seen == "" && e.Browser && e.Page {
		seen = randomToken(18)
		http.SetCookie(w, &http.Cookie{Name: usageSeenCookie, Value: seen, Path: "/", MaxAge: int(usageSeenLasts / time.Second),
			Secure: !plain, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	}
	switch email := strings.ToLower(strings.TrimSpace(r.Header.Get(netExposeEmailHeader))); {
	case email != "":
		e.Visitor = "email:" + email
	case seen != "":
		e.Visitor = "seen:" + seen
	default:
		address, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			address = r.RemoteAddr
		}
		if forwarded, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ","); strings.TrimSpace(forwarded) != "" {
			address = strings.TrimSpace(forwarded)
		}
		e.Visitor = "address:" + address + " " + r.Header.Get("User-Agent")
	}
	return e
}

// loop writes what u counts every usageFlushEvery, and once more when
// stop closes.
func (u *usageCounter) loop(stop <-chan struct{}) {
	tick := time.NewTicker(usageFlushEvery)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			u.flush()
			return
		case <-tick.C:
			u.flush()
		}
	}
}

// flush adds what u counted to the folder's files, and forgets visits
// that ended.
func (u *usageCounter) flush() error {
	if u == nil {
		return nil
	}
	u.mu.Lock()
	pending := u.pending
	u.pending = map[string]*usageMonth{}
	for who, visitor := range u.visitors {
		if time.Since(visitor.last) > usagePause && time.Since(visitor.start) > usagePause {
			delete(u.visitors, who)
		}
	}
	u.mu.Unlock()
	if len(pending) == 0 {
		return nil
	}
	if err := os.MkdirAll(u.dir, 0o700); err != nil {
		return err
	}
	unlock, err := lockFile(filepath.Join(u.dir, ".lock"))
	if err != nil {
		return err
	}
	defer unlock()
	var failed error
	for name, delta := range pending {
		path := filepath.Join(u.dir, name+".json")
		var month usageMonth
		readJSONFile(path, &month)
		usageMerge(&month, delta)
		if err := writeJSONFile(path, month, 0o600); err != nil {
			failed = err
		}
	}
	return failed
}

// usageMerge adds a month's count to another's.
func usageMerge(into, from *usageMonth) {
	if into.Days == nil {
		into.Days = map[string]*usageDay{}
	}
	if into.Parts == nil {
		into.Parts = map[string]*usagePart{}
	}
	for name, day := range from.Days {
		to := into.Days[name]
		if to == nil {
			to = &usageDay{}
			into.Days[name] = to
		}
		to.Seconds += day.Seconds
		to.Team += day.Team
		to.Visits += day.Visits
		to.Pages += day.Pages
		to.Requests += day.Requests
		to.Programs += day.Programs
		to.Errors += day.Errors
		for who, kind := range day.People {
			if to.People == nil {
				to.People = map[string]string{}
			}
			if old, ok := to.People[who]; !ok || old == "" {
				to.People[who] = kind
			}
		}
	}
	for name, part := range from.Parts {
		to := into.Parts[name]
		if to == nil {
			if len(into.Parts) >= usageMostParts {
				name = usageOther
				to = into.Parts[name]
			}
			if to == nil {
				to = &usagePart{}
				into.Parts[name] = to
			}
		}
		to.Page = to.Page || part.Page
		to.Last = max(to.Last, part.Last)
		for key, day := range part.Days {
			if to.Days == nil {
				to.Days = map[string]*usagePartDay{}
			}
			d := to.Days[key]
			if d == nil {
				d = &usagePartDay{}
				to.Days[key] = d
			}
			d.Requests += day.Requests
			d.Programs += day.Programs
			d.Errors += day.Errors
			for _, who := range day.People {
				d.People = usageAddPerson(d.People, who)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// reading it

// appUsageDir is a slot's count; its relays write it.
func appUsageDir(team, slot string) string { return filepath.Join(appDir(team), "run", "usage", slot) }

// usageLoad reads a folder's months, by name.
func usageLoad(dir string) map[string]*usageMonth {
	months := map[string]*usageMonth{}
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), ".json")
		if _, err := time.Parse("2006-01", name); !ok || err != nil {
			continue
		}
		var month usageMonth
		if readJSONFile(filepath.Join(dir, entry.Name()), &month) {
			months[name] = &month
		}
	}
	return months
}

// usageCollapse names each part as the view shows it: parts that differ
// in one piece of their path only, usageSiblings or more of them, are one,
// with :name there.
func usageCollapse(names []string) map[string]string {
	split := map[string][]string{}
	depth := 0
	for _, name := range names {
		method, path, _ := strings.Cut(name, " ")
		pieces := append([]string{method}, strings.Split(path, "/")...)
		split[name] = pieces
		depth = max(depth, len(pieces))
	}
	for i := depth - 1; i >= 2; i-- {
		groups := map[string]map[string]bool{}
		key := func(pieces []string) string {
			return strconv.Itoa(len(pieces)) + "\x00" + strings.Join(pieces[:i], "\x00") + "\x00\x00" + strings.Join(pieces[i+1:], "\x00")
		}
		for _, pieces := range split {
			if len(pieces) > i && pieces[i] != "" && !strings.HasPrefix(pieces[i], ":") {
				k := key(pieces)
				if groups[k] == nil {
					groups[k] = map[string]bool{}
				}
				groups[k][pieces[i]] = true
			}
		}
		for _, pieces := range split {
			if len(pieces) > i && len(groups[key(pieces)]) >= usageSiblings {
				pieces[i] = ":name"
			}
		}
	}
	collapsed := map[string]string{}
	for name, pieces := range split {
		if name == usageOther {
			collapsed[name] = name
			continue
		}
		collapsed[name] = pieces[0] + " " + strings.Join(pieces[1:], "/")
	}
	return collapsed
}

// usageSum is the use in a stretch of days.
type usageSum struct {
	Minutes     float64 `json:"minutes"`
	TeamMinutes float64 `json:"team_minutes,omitempty"`
	People      int     `json:"people"`
	TeamPeople  int     `json:"team_people,omitempty"`
	Visits      int     `json:"visits"`
	Pages       int     `json:"pages"`
	Requests    int     `json:"requests"`
	Programs    int     `json:"programs,omitempty"`
	Errors      int     `json:"errors,omitempty"`
}

// usageBar is a day or a month of the chart.
type usageBar struct {
	Name string `json:"name"`
	usageSum
}

// usageRow is a part of the app in the view.
type usageRow struct {
	Name     string    `json:"name"`
	Page     bool      `json:"page,omitempty"`
	Requests int       `json:"requests"`
	People   int       `json:"people"`
	Programs int       `json:"programs,omitempty"`
	Errors   int       `json:"errors,omitempty"`
	Last     time.Time `json:"last"`
}

// usageView is the Usage view of a slot, for a period: the last 30 days
// (30d), the last 12 months (year), or a month (YYYY-MM).
type usageView struct {
	Slot     string     `json:"slot"`
	Period   string     `json:"period"`
	Months   []string   `json:"months"` // with use, newest first
	Since    string     `json:"since,omitempty"`
	Last30   usageSum   `json:"last30"`
	Year     usageSum   `json:"year"`
	Sum      usageSum   `json:"sum"`
	Bars     []usageBar `json:"bars"`
	Parts    []usageRow `json:"parts"`
	More     int        `json:"more,omitempty"` // parts used, not listed
	Quiet    []usageRow `json:"quiet"`
	QuietFor int        `json:"quiet_days"`
	Rules    struct {
		PauseMinutes int `json:"pause_minutes"`
		LeastMinutes int `json:"least_minutes"`
	} `json:"rules"`
}

// usageMostRows is the most parts the view lists.
const usageMostRows = 300

// usageViewOf reads a folder for the view.
func usageViewOf(dir, slot, period string, now time.Time) usageView {
	now = now.UTC()
	months := usageLoad(dir)
	view := usageView{Slot: slot, Period: period, Months: []string{}, Bars: []usageBar{}, Parts: []usageRow{}, Quiet: []usageRow{}, QuietFor: 30}
	view.Rules.PauseMinutes, view.Rules.LeastMinutes = int(usagePause/time.Minute), int(usageLeast/time.Minute)
	for name, month := range months {
		if len(month.Days) > 0 || len(month.Parts) > 0 {
			view.Months = append(view.Months, name)
		}
		for day := range month.Days {
			if view.Since == "" || day < view.Since {
				view.Since = day
			}
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(view.Months)))

	today := now.Format("2006-01-02")
	monthAgo := now.AddDate(0, 0, -29).Format("2006-01-02")
	// From the month's first day: 11 months before December 29 is January
	// 29, and a month on from there is March 1.
	firstMonth := appWebMonthStart(now).AddDate(0, -11, 0)
	yearStart := firstMonth.Format(time.DateOnly)
	view.Last30 = usageSumOf(months, monthAgo, today)
	view.Year = usageSumOf(months, yearStart, today)
	from, to := monthAgo, today
	switch {
	case period == "year":
		from = yearStart
		for m := firstMonth; m.Format("2006-01") <= now.Format("2006-01"); m = m.AddDate(0, 1, 0) {
			name := m.Format("2006-01")
			view.Bars = append(view.Bars, usageBar{Name: name, usageSum: usageSumOf(months, name+"-01", name+"-31")})
		}
	case usageIsMonth(period):
		start, _ := time.Parse("2006-01", period)
		from, to = period+"-01", start.AddDate(0, 1, -1).Format("2006-01-02")
		for d := start; d.Format("2006-01") == period && d.Format("2006-01-02") <= today; d = d.AddDate(0, 0, 1) {
			name := d.Format("2006-01-02")
			view.Bars = append(view.Bars, usageBar{Name: name, usageSum: usageSumOf(months, name, name)})
		}
	default:
		view.Period = "30d"
		for d := now.AddDate(0, 0, -29); d.Format("2006-01-02") <= today; d = d.AddDate(0, 0, 1) {
			name := d.Format("2006-01-02")
			view.Bars = append(view.Bars, usageBar{Name: name, usageSum: usageSumOf(months, name, name)})
		}
	}
	view.Sum = usageSumOf(months, from, to)

	// The parts: those used in the period, most people first; and those
	// used before that aren't now.
	var names []string
	for _, month := range months {
		for name := range month.Parts {
			names = append(names, name)
		}
	}
	collapse := usageCollapse(names)
	type tally struct {
		row    usageRow
		people map[string]bool
		ever   int
	}
	parts := map[string]*tally{}
	for monthName, month := range months {
		for name, part := range month.Parts {
			shown := collapse[name]
			t := parts[shown]
			if t == nil {
				t = &tally{row: usageRow{Name: shown}, people: map[string]bool{}}
				parts[shown] = t
			}
			t.row.Page = t.row.Page || part.Page
			if last := time.Unix(part.Last, 0).UTC(); last.After(t.row.Last) {
				t.row.Last = last
			}
			for key, day := range part.Days {
				t.ever += day.Requests
				if date := monthName + "-" + key; date < from || date > to {
					continue
				}
				t.row.Requests += day.Requests
				t.row.Programs += day.Programs
				t.row.Errors += day.Errors
				for _, who := range day.People {
					t.people[who] = true
				}
			}
		}
	}
	quietSince := now.AddDate(0, 0, -view.QuietFor)
	for _, t := range parts {
		t.row.People = len(t.people)
		if t.row.Requests > 0 {
			view.Parts = append(view.Parts, t.row)
		}
		if t.row.Last.Before(quietSince) && t.row.Name != usageOther {
			quiet := t.row
			quiet.Requests, quiet.People, quiet.Programs, quiet.Errors = t.ever, 0, 0, 0
			view.Quiet = append(view.Quiet, quiet)
		}
	}
	sort.Slice(view.Parts, func(i, j int) bool {
		a, b := view.Parts[i], view.Parts[j]
		if a.People != b.People {
			return a.People > b.People
		}
		if a.Requests != b.Requests {
			return a.Requests > b.Requests
		}
		return a.Name < b.Name
	})
	if len(view.Parts) > usageMostRows {
		view.More = len(view.Parts) - usageMostRows
		view.Parts = view.Parts[:usageMostRows]
	}
	sort.Slice(view.Quiet, func(i, j int) bool { return view.Quiet[i].Last.After(view.Quiet[j].Last) })
	if len(view.Quiet) > usageMostRows {
		view.Quiet = view.Quiet[:usageMostRows]
	}
	return view
}

func usageIsMonth(text string) bool {
	_, err := time.Parse("2006-01", text)
	return err == nil
}

// usageSumOf is the use from one day to another, both in.
func usageSumOf(months map[string]*usageMonth, from, to string) usageSum {
	var sum usageSum
	var seconds, team int64
	people := map[string]string{}
	for name, month := range months {
		if name < from[:7] || name > to[:7] {
			continue
		}
		for date, day := range month.Days {
			if date < from || date > to {
				continue
			}
			seconds += day.Seconds
			team += day.Team
			sum.Visits += day.Visits
			sum.Pages += day.Pages
			sum.Requests += day.Requests
			sum.Programs += day.Programs
			sum.Errors += day.Errors
			for who, kind := range day.People {
				if old, ok := people[who]; !ok || old == "" {
					people[who] = kind
				}
			}
		}
	}
	sum.Minutes, sum.TeamMinutes = float64(seconds)/60, float64(team)/60
	sum.People = len(people)
	for _, kind := range people {
		if kind == "team" {
			sum.TeamPeople++
		}
	}
	return sum
}

// ---------------------------------------------------------------------------
// the dev page, and hi app usage

// devUsageRoutes is the Usage view: everyone who builds sees it.
func (b *appBroker) devUsageRoutes(mux *http.ServeMux, builder func(http.ResponseWriter, *http.Request) (appPersonKey, bool),
	reply func(http.ResponseWriter, int, any), failure func(http.ResponseWriter, int, error)) {
	mux.HandleFunc("GET "+appDevPagePrefix+"api/usage", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		slot := r.URL.Query().Get("slot")
		if slot != appSlotPreview {
			slot = appSlotProduction
		}
		// Written each minute: what came in since is written now.
		b.usageMu.Lock()
		counter := b.usage[slot]
		b.usageMu.Unlock()
		counter.flush()
		reply(w, http.StatusOK, usageViewOf(appUsageDir(b.team, slot), slot, r.URL.Query().Get("period"), time.Now()))
	})
}

// usageOf is a slot's counter for the broker's internal relay, which
// writes until ctx ends.
func (b *appBroker) usageOf(ctx context.Context, slot string) *usageCounter {
	b.usageMu.Lock()
	defer b.usageMu.Unlock()
	if b.usage == nil {
		b.usage = map[string]*usageCounter{}
	}
	if b.usage[slot] == nil {
		counter := newUsageCounter(appUsageDir(b.team, slot))
		b.usage[slot] = counter
		go counter.loop(ctx.Done())
	}
	return b.usage[slot]
}

// appUsageCommand is hi app usage <name> [--preview] [--month YYYY-MM] [--json].
func appUsageCommand(args []string, stdout io.Writer) error {
	const usage = "usage: hi app usage <name> [--preview] [--month YYYY-MM] [--json]"
	var words []string
	slot, month, asJSON := appSlotProduction, "", false
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case arg == "--preview":
			slot = appSlotPreview
		case arg == "--json":
			asJSON = true
		case arg == "--month" && i+1 < len(args):
			i++
			month = args[i]
		case strings.HasPrefix(arg, "--month="):
			month = strings.TrimPrefix(arg, "--month=")
		case strings.HasPrefix(arg, "-"):
			return usageError{"unknown option " + arg + "\n" + usage}
		default:
			words = append(words, arg)
		}
	}
	if len(words) != 1 {
		return usageError{usage}
	}
	if _, err := loadApp(words[0]); err != nil {
		return err
	}
	if month != "" && !usageIsMonth(month) {
		return fmt.Errorf("--month takes a month such as %s", time.Now().Format("2006-01"))
	}
	view := usageViewOf(appUsageDir(words[0], slot), slot, month, time.Now())
	if asJSON {
		data, _ := json.MarshalIndent(view, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return nil
	}
	printAppUsageView(stdout, words[0], view)
	return nil
}

func printAppUsageView(w io.Writer, app string, view usageView) {
	period := "the last 30 days"
	if view.Period != "30d" {
		start, _ := time.Parse("2006-01", view.Period)
		period = start.Format("January 2006")
	}
	s := view.Sum
	fmt.Fprintf(w, "%s, %s, in %s: %s of use by %d %s, in %d %s.\n", app, view.Slot, period, usageDuration(s.Minutes), s.People, usagePlural(s.People, "person", "people"), s.Visits, usagePlural(s.Visits, "visit", "visits"))
	fmt.Fprintf(w, "%d pages opened, %d requests", s.Pages, s.Requests)
	if s.Programs > 0 {
		fmt.Fprintf(w, " (%d from programs)", s.Programs)
	}
	if s.Errors > 0 {
		fmt.Fprintf(w, ", %d failed", s.Errors)
	}
	fmt.Fprintln(w, ".")
	if s.TeamMinutes > 0 {
		fmt.Fprintf(w, "Of the time, %s is the app's owners and developers.\n", usageDuration(s.TeamMinutes))
	}
	if view.Since == "" {
		fmt.Fprintln(w, "\nNo use yet: hi counts from hi 2.6.421.")
		return
	}
	if len(view.Parts) > 0 {
		fmt.Fprintln(w, "\nThe parts people use, most people first:")
		table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		fmt.Fprintln(table, "  PEOPLE\tREQUESTS\tLAST USED\tPART")
		for _, row := range view.Parts {
			name := row.Name
			if row.Page {
				name += "  (page)"
			}
			if row.Errors > 0 {
				name += fmt.Sprintf("  (%d failed)", row.Errors)
			}
			fmt.Fprintf(table, "  %d\t%d\t%s\t%s\n", row.People, row.Requests, row.Last.Local().Format("2006-01-02"), name)
		}
		table.Flush()
		if view.More > 0 {
			fmt.Fprintf(w, "  …and %d more.\n", view.More)
		}
	}
	if len(view.Quiet) > 0 {
		fmt.Fprintf(w, "\nNot used in %d days:\n", view.QuietFor)
		table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		fmt.Fprintln(table, "  LAST USED\tREQUESTS BEFORE\tPART")
		for _, row := range view.Quiet {
			fmt.Fprintf(table, "  %s\t%d\t%s\n", row.Last.Local().Format("2006-01-02"), row.Requests, row.Name)
		}
		table.Flush()
	}
}

// usageDuration is minutes as "3 h 5 min".
func usageDuration(minutes float64) string {
	m := int64(minutes + 0.5)
	if m < 60 {
		return fmt.Sprintf("%d min", m)
	}
	if m%60 == 0 {
		return fmt.Sprintf("%d h", m/60)
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}

func usagePlural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
