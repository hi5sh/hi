package cli

// Developer cost: the time people spend building an app, at an hourly
// cost the machine's admins set (the admin page's Server → Developer
// cost, or hi server devcost). The dev page's presence (presence.go)
// writes each person's stretches in use on the page as they happen, to
// run/dev-time/<YYYY-MM>.json of the app. The rules that make hours of
// them apply when the numbers are read, so a change to the rules applies
// to all the history:
//
//   - A pause of up to Pause between stretches still counts: the work
//     goes on away from the page, as people think, test, and talk about
//     the app.
//   - A session (stretches without a longer pause) counts at least
//     Minimum, and rounds up to Round: a few minutes of prompts stand for
//     more time on the app.
//   - A session with less than Shortest on the page doesn't count: a
//     mouse that moved, a laptop that woke up.
//   - A person counts at most Daily hours a day, every app together.
//   - A person's time counts once: on two apps at the same time, each
//     gets half.

import (
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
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

// ---------------------------------------------------------------------------
// the stretches on the page, as presence writes them

// appDevTimeMonth is run/dev-time/<YYYY-MM>.json: each person's stretches
// in use on the dev page that started that month, by the ID they signed
// in with (a Slack member ID or an email).
type appDevTimeMonth struct {
	People map[string]*appDevTimePerson `json:"people"`
}

type appDevTimePerson struct {
	Name  string     `json:"name,omitempty"`
	Spans [][2]int64 `json:"spans"` // Unix seconds: start, end
}

func appDevTimeDir(team string) string { return filepath.Join(appDir(team), "run", "dev-time") }

var appDevTimeMu sync.Mutex

// appDevTimeRecord says who was in use on the page from start to end. A
// stretch written before with the same start gets the new end, which may
// be earlier: the quiet at its end, given back.
func appDevTimeRecord(team, who, name string, start, end time.Time) {
	if who == "" {
		return
	}
	start, end = start.UTC(), end.UTC()
	if end.Before(start) {
		end = start
	}
	appDevTimeMu.Lock()
	defer appDevTimeMu.Unlock()
	file := filepath.Join(appDevTimeDir(team), start.Format("2006-01")+".json")
	var month appDevTimeMonth
	readJSONFile(file, &month)
	if month.People == nil {
		month.People = map[string]*appDevTimePerson{}
	}
	person := month.People[who]
	if person == nil {
		person = &appDevTimePerson{}
		month.People[who] = person
	}
	if name != "" {
		person.Name = name
	}
	s, e := start.Unix(), end.Unix()
	found := false
	for i := len(person.Spans) - 1; i >= 0 && person.Spans[i][0] >= s; i-- {
		if person.Spans[i][0] == s {
			person.Spans[i][1], found = e, true
			break
		}
	}
	if !found {
		person.Spans = append(person.Spans, [2]int64{s, e})
		sort.Slice(person.Spans, func(i, j int) bool { return person.Spans[i][0] < person.Spans[j][0] })
	}
	err := os.MkdirAll(filepath.Dir(file), 0o700)
	if err == nil {
		err = writeJSONFile(file, month, 0o600)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "hi: time on the dev page of %s: %v\n", team, err)
	}
}

// appDevTimeLoad is every stretch on an app's dev page, by who.
func appDevTimeLoad(team string) map[string]*appDevTimePerson {
	all := map[string]*appDevTimePerson{}
	dir := appDevTimeDir(team)
	entries, _ := os.ReadDir(dir) // by name: the months in order
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		var month appDevTimeMonth
		if !readJSONFile(filepath.Join(dir, entry.Name()), &month) {
			continue
		}
		for who, person := range month.People {
			if person == nil {
				continue
			}
			into := all[who]
			if into == nil {
				into = &appDevTimePerson{}
				all[who] = into
			}
			if person.Name != "" {
				into.Name = person.Name
			}
			into.Spans = append(into.Spans, person.Spans...)
		}
	}
	return all
}

// ---------------------------------------------------------------------------
// the rules

// appsDevCost is settings.json's dev_cost. A rule that isn't set is hi's
// default; one set to 0 is off.
type appsDevCost struct {
	Rate     float64  `json:"rate,omitempty"`
	Currency string   `json:"currency,omitempty"`
	Pause    *int     `json:"pause_minutes,omitempty"`
	Minimum  *int     `json:"minimum_minutes,omitempty"`
	Round    *int     `json:"round_minutes,omitempty"`
	Shortest *int     `json:"shortest_minutes,omitempty"`
	Daily    *float64 `json:"daily_hours,omitempty"`
}

// devCostRules are the rules in force.
type devCostRules struct {
	Rate     float64 `json:"rate"`
	Currency string  `json:"currency"`
	Pause    int     `json:"pause_minutes"`
	Minimum  int     `json:"minimum_minutes"`
	Round    int     `json:"round_minutes"`
	Shortest int     `json:"shortest_minutes"`
	Daily    float64 `json:"daily_hours"` // 0: no cap
}

// devCostDefaults are fair for most teams: a quick visit counts half an
// hour, a pause of half an hour still counts, a day counts 8 hours at most.
var devCostDefaults = devCostRules{Rate: 50, Currency: "USD", Pause: 30, Minimum: 30, Round: 15, Shortest: 1, Daily: 8}

func (c *appsDevCost) rules() devCostRules {
	rules := devCostDefaults
	if c == nil {
		return rules
	}
	if c.Rate > 0 {
		rules.Rate = c.Rate
	}
	if c.Currency != "" {
		rules.Currency = c.Currency
	}
	for _, set := range []struct {
		from *int
		into *int
	}{{c.Pause, &rules.Pause}, {c.Minimum, &rules.Minimum}, {c.Round, &rules.Round}, {c.Shortest, &rules.Shortest}} {
		if set.from != nil {
			*set.into = *set.from
		}
	}
	if c.Daily != nil {
		rules.Daily = *c.Daily
	}
	return rules
}

// machineDevCost is the rules in force on this machine.
func machineDevCost() devCostRules { return loadAppsSettings().DevCost.rules() }

// ---------------------------------------------------------------------------
// the count

type devSpan struct{ start, end int64 }

// devCostSessions are one person's counted time on one app: the sessions,
// each at least Minimum and rounded up, as times; those that then
// overlap, joined.
func devCostSessions(spans []devSpan, rules devCostRules) []devSpan {
	if len(spans) == 0 {
		return nil
	}
	sorted := slices.Clone(spans)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].start < sorted[j].start })
	pause, minimum, round, shortest := int64(rules.Pause)*60, int64(rules.Minimum)*60, int64(rules.Round)*60, int64(rules.Shortest)*60
	var out []devSpan
	flush := func(session devSpan, on int64) {
		if on <= 0 || on < shortest {
			return
		}
		length := max(session.end-session.start, minimum)
		if round > 0 {
			length = (length + round - 1) / round * round
		}
		counted := devSpan{session.start, session.start + length}
		if n := len(out); n > 0 && counted.start <= out[n-1].end {
			out[n-1].end = max(out[n-1].end, counted.end)
			return
		}
		out = append(out, counted)
	}
	session := sorted[0]
	on := max(session.end-session.start, 0)
	for _, span := range sorted[1:] {
		if span.start-session.end <= pause {
			on += max(span.end-max(span.start, session.end), 0)
			session.end = max(session.end, span.end)
			continue
		}
		flush(session, on)
		session, on = span, max(span.end-span.start, 0)
	}
	flush(session, on)
	return out
}

// devCostHours is the machine's time by app, person and UTC day, in
// seconds: counted, and on the page.
type devCostHours struct {
	Counted map[string]map[string]map[string]float64
	Active  map[string]map[string]map[string]float64
	Names   map[string]string // the person's name
	Since   map[string]int64  // each app's first stretch
}

// devCostAdd adds the time from..to, split at UTC midnights, to each of
// apps' share of it.
func devCostAdd(into map[string]map[string]map[string]float64, apps []string, person string, from, to int64) {
	for t := from; t < to; {
		day := time.Unix(t, 0).UTC()
		next := time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, time.UTC).Unix()
		end := min(to, next)
		share := float64(end-t) / float64(len(apps))
		for _, app := range apps {
			if into[app] == nil {
				into[app] = map[string]map[string]float64{}
			}
			if into[app][person] == nil {
				into[app][person] = map[string]float64{}
			}
			into[app][person][day.Format(time.DateOnly)] += share
		}
		t = end
	}
}

// devCostCount counts each app's time from its people's stretches:
// spans[app][person], a person as one key across the apps.
func devCostCount(spans map[string]map[string][]devSpan, rules devCostRules) devCostHours {
	hours := devCostHours{Counted: map[string]map[string]map[string]float64{}, Active: map[string]map[string]map[string]float64{}, Names: map[string]string{}, Since: map[string]int64{}}
	type edge struct {
		at    int64
		app   string
		delta int
	}
	byPerson := map[string][]edge{}
	for app, people := range spans {
		for person, list := range people {
			for _, span := range list {
				if first, ok := hours.Since[app]; !ok || span.start < first {
					hours.Since[app] = span.start
				}
			}
			// On the page: the stretches themselves, overlaps once.
			for _, span := range devCostSessions(list, devCostRules{Shortest: 0}) {
				devCostAdd(hours.Active, []string{app}, person, span.start, span.end)
			}
			for _, session := range devCostSessions(list, rules) {
				byPerson[person] = append(byPerson[person], edge{session.start, app, 1}, edge{session.end, app, -1})
			}
		}
	}
	// A person's time counts once: what overlaps, split between the apps.
	for person, edges := range byPerson {
		sort.Slice(edges, func(i, j int) bool { return edges[i].at < edges[j].at })
		active := map[string]int{}
		prev := edges[0].at
		for _, e := range edges {
			if e.at > prev && len(active) > 0 {
				apps := make([]string, 0, len(active))
				for app := range active {
					apps = append(apps, app)
				}
				sort.Strings(apps)
				devCostAdd(hours.Counted, apps, person, prev, e.at)
			}
			if active[e.app] += e.delta; active[e.app] <= 0 {
				delete(active, e.app)
			}
			prev = e.at
		}
	}
	// At most Daily hours a person a day, every app together.
	if rules.Daily > 0 {
		cap := rules.Daily * 3600
		days := map[string]map[string]float64{}
		for _, people := range hours.Counted {
			for person, byDay := range people {
				if days[person] == nil {
					days[person] = map[string]float64{}
				}
				for day, seconds := range byDay {
					days[person][day] += seconds
				}
			}
		}
		for _, people := range hours.Counted {
			for person, byDay := range people {
				for day := range byDay {
					if total := days[person][day]; total > cap {
						byDay[day] *= cap / total
					}
				}
			}
		}
	}
	return hours
}

// devCostPersonKey is one key for a person across the apps, which may
// know them by a Slack member ID or by an email: the machine's people
// list ties them; and their name there.
func devCostPersonKey(people machinePeople, who string) (string, string) {
	if person, ok := people.person(who); ok && person.Email != "" {
		return "person:" + strings.ToLower(person.Email), person.Name
	}
	return who, ""
}

// devCostMachine counts every app on the machine, as the rules say;
// team is counted too when it isn't one of them yet.
func devCostMachine(team string, rules devCostRules) devCostHours {
	people := loadMachinePeople()
	apps := machineAppNames()
	if team != "" && !slices.Contains(apps, team) {
		apps = append(apps, team)
	}
	spans := map[string]map[string][]devSpan{}
	names := map[string]string{}
	for _, app := range apps {
		for who, person := range appDevTimeLoad(app) {
			key, name := devCostPersonKey(people, who)
			names[key] = firstNonEmpty(name, names[key], person.Name, who)
			if spans[app] == nil {
				spans[app] = map[string][]devSpan{}
			}
			for _, s := range person.Spans {
				spans[app][key] = append(spans[app][key], devSpan{s[0], s[1]})
			}
		}
	}
	hours := devCostCount(spans, rules)
	hours.Names = names
	return hours
}

// ---------------------------------------------------------------------------
// what the pages show

type devCostSum struct {
	Hours  float64 `json:"hours"`
	Active float64 `json:"active_hours"`
	Cost   float64 `json:"cost"`
}

func (s *devCostSum) add(counted, active float64, rules devCostRules) {
	s.Hours += counted / 3600
	s.Active += active / 3600
	s.Cost = math.Round(s.Hours*rules.Rate*100) / 100
}

type devCostRow struct {
	Name string `json:"name"`
	devCostSum
}

type devCostPersonRow struct {
	Name string `json:"name"`
	You  bool   `json:"you,omitempty"`
	devCostSum
}

// sum adds an app's time on the days in, which says whether a day
// (YYYY-MM-DD) counts; by person when people is set.
func (h devCostHours) sum(app string, rules devCostRules, in func(string) bool, people map[string]*devCostSum) devCostSum {
	var total devCostSum
	for _, which := range []bool{true, false} {
		from := h.Counted[app]
		if !which {
			from = h.Active[app]
		}
		for person, byDay := range from {
			for day, seconds := range byDay {
				if !in(day) {
					continue
				}
				counted, active := seconds, 0.0
				if !which {
					counted, active = 0, seconds
				}
				total.add(counted, active, rules)
				if people != nil {
					if people[person] == nil {
						people[person] = &devCostSum{}
					}
					people[person].add(counted, active, rules)
				}
			}
		}
	}
	return total
}

// appDevCostView is the dev page's Developer cost.
type appDevCostView struct {
	Rules   devCostRules       `json:"rules"`
	Set     bool               `json:"set"` // an admin set the rules
	Month   string             `json:"month"`
	Months  []string           `json:"months"` // the months with time, newest first
	Total   devCostSum         `json:"total"`
	Year    devCostSum         `json:"year"`
	Period  devCostSum         `json:"period"`
	ByMonth []devCostRow       `json:"by_month"`
	ByDay   []devCostRow       `json:"by_day"`
	People  []devCostPersonRow `json:"people"`
	// Own says People has the asker's row alone: a developer sees their
	// own time, the owners everyone's.
	Own   bool      `json:"own,omitempty"`
	Since time.Time `json:"since,omitzero"`
}

// appDevCostViewOf is an app's developer cost in month (YYYY-MM, or
// modelSpendYear for the last 12), as asker (the ID they signed in with)
// sees it: everyone's, or with all false their own.
func appDevCostViewOf(team, month, asker string, all bool, now time.Time) appDevCostView {
	settings := loadAppsSettings()
	rules := settings.DevCost.rules()
	hours := devCostMachine(team, rules)
	year := appSpendYearMonths(now.UTC())
	view := appDevCostView{Rules: rules, Set: settings.DevCost != nil, Month: month, Months: []string{}, ByMonth: []devCostRow{}, ByDay: []devCostRow{}, People: []devCostPersonRow{}}
	if since, ok := hours.Since[team]; ok {
		view.Since = time.Unix(since, 0).UTC()
	}
	view.Total = hours.sum(team, rules, func(string) bool { return true }, nil)
	view.Year = hours.sum(team, rules, func(day string) bool { return day[:7] >= year[0] }, nil)
	with := map[string]bool{}
	for _, byPerson := range []map[string]map[string]float64{hours.Counted[team], hours.Active[team]} {
		for _, byDay := range byPerson {
			for day := range byDay {
				with[day[:7]] = true
			}
		}
	}
	for m := range with {
		view.Months = append(view.Months, m)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(view.Months)))
	in := func(day string) bool { return day[:7] >= year[0] }
	if month == modelSpendYear {
		for _, m := range year {
			view.ByMonth = append(view.ByMonth, devCostRow{Name: m, devCostSum: hours.sum(team, rules, func(day string) bool { return day[:7] == m }, nil)})
		}
	} else {
		in = func(day string) bool { return day[:7] == month }
		first, _ := time.Parse("2006-01", month)
		for d := first; d.Month() == first.Month() && !d.After(now.UTC()); d = d.AddDate(0, 0, 1) {
			day := d.Format(time.DateOnly)
			view.ByDay = append(view.ByDay, devCostRow{Name: day, devCostSum: hours.sum(team, rules, func(x string) bool { return x == day }, nil)})
		}
	}
	people := map[string]*devCostSum{}
	view.Period = hours.sum(team, rules, in, people)
	you, _ := devCostPersonKey(loadMachinePeople(), asker)
	for person, sum := range people {
		if !all && person != you {
			continue
		}
		view.People = append(view.People, devCostPersonRow{Name: firstNonEmpty(hours.Names[person], person), You: person == you, devCostSum: *sum})
	}
	view.Own = !all
	sort.Slice(view.People, func(i, j int) bool {
		if view.People[i].Hours != view.People[j].Hours {
			return view.People[i].Hours > view.People[j].Hours
		}
		return view.People[i].Name < view.People[j].Name
	})
	return view
}

// devCostRoutes is the dev page's Developer cost: everyone who builds
// sees the app's; an owner sees each person's time, a developer their own.
func (b *appBroker) devCostRoutes(mux *http.ServeMux, reply func(http.ResponseWriter, int, any), failure func(http.ResponseWriter, int, error)) {
	mux.HandleFunc("GET "+appDevPagePrefix+"api/devcost", func(w http.ResponseWriter, r *http.Request) {
		person, level, err := b.devPagePerson(r)
		if err != nil {
			failure(w, http.StatusUnauthorized, err)
			return
		}
		month := r.URL.Query().Get("month")
		if _, err := time.Parse("2006-01", month); err != nil {
			month = modelSpendYear
		}
		reply(w, http.StatusOK, appDevCostViewOf(b.team, month, firstNonEmpty(person.User, person.Key), level == appLevelOwner, time.Now()))
	})
}

// devCostAdminView is the admin page's Developer cost: the rules, and
// each app's time.
type devCostAdminView struct {
	Settings appsDevCost     `json:"settings"`
	Rules    devCostRules    `json:"rules"`
	Defaults devCostRules    `json:"defaults"`
	Apps     []devCostAppRow `json:"apps"`
	All      devCostAppRow   `json:"all"`
}

type devCostAppRow struct {
	Name  string     `json:"name"`
	Month devCostSum `json:"month"`
	Year  devCostSum `json:"year"`
	Total devCostSum `json:"total"`
}

func devCostAdminViewOf(now time.Time) devCostAdminView {
	settings := loadAppsSettings()
	view := devCostAdminView{Rules: settings.DevCost.rules(), Defaults: devCostDefaults, Apps: []devCostAppRow{}, All: devCostAppRow{Name: "All"}}
	if settings.DevCost != nil {
		view.Settings = *settings.DevCost
	}
	hours := devCostMachine("", view.Rules)
	this, year := now.UTC().Format("2006-01"), appSpendYearMonths(now.UTC())[0]
	for _, app := range machineAppNames() {
		row := devCostAppRow{Name: app,
			Month: hours.sum(app, view.Rules, func(day string) bool { return day[:7] == this }, nil),
			Year:  hours.sum(app, view.Rules, func(day string) bool { return day[:7] >= year }, nil),
			Total: hours.sum(app, view.Rules, func(string) bool { return true }, nil)}
		view.Apps = append(view.Apps, row)
		for _, pair := range [][2]*devCostSum{{&view.All.Month, &row.Month}, {&view.All.Year, &row.Year}, {&view.All.Total, &row.Total}} {
			pair[0].add(pair[1].Hours*3600, pair[1].Active*3600, view.Rules)
		}
	}
	sort.SliceStable(view.Apps, func(i, j int) bool { return view.Apps[i].Total.Hours > view.Apps[j].Total.Hours })
	return view
}

// ---------------------------------------------------------------------------
// hi server devcost

var devCostCurrencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

// serverDevCostCommand is hi server devcost: the hourly cost of the
// people who build the apps, and the rules that count their time.
func serverDevCostCommand(args []string, stdout io.Writer) error {
	usage := usageError{"usage: hi server devcost [--rate <amount>] [--currency <code>] [--pause <minutes>] [--minimum <minutes>] [--round <minutes>] [--shortest <minutes>] [--daily <hours>|off]\n       hi server devcost --defaults"}
	settings := loadAppsSettings()
	c := appsDevCost{}
	if settings.DevCost != nil {
		c = *settings.DevCost
	}
	if len(args) == 1 && args[0] == "--defaults" {
		settings.DevCost = nil
		if err := saveAppsSettings(settings); err != nil {
			return err
		}
		printDevCost(devCostAdminViewOf(time.Now()), stdout)
		return nil
	}
	if len(args)%2 != 0 {
		return usage
	}
	minutes := func(flag, value string, most int) (*int, error) {
		if value == "off" {
			value = "0"
		}
		n, err := strconv.Atoi(strings.TrimSuffix(value, "min"))
		if err != nil || n < 0 || n > most {
			return nil, fmt.Errorf("%s is minutes from 0 to %d, or off; not %q", flag, most, value)
		}
		return &n, nil
	}
	for i := 0; i < len(args); i += 2 {
		value := strings.TrimSpace(args[i+1])
		var err error
		switch args[i] {
		case "--rate":
			rate, parseErr := strconv.ParseFloat(strings.ReplaceAll(value, ",", "."), 64)
			if parseErr != nil || rate <= 0 || rate > 100000 {
				return fmt.Errorf("--rate is the cost of an hour, a number above 0, such as 50; not %q", value)
			}
			c.Rate = rate
		case "--currency":
			code := strings.ToUpper(value)
			if !devCostCurrencyPattern.MatchString(code) {
				return fmt.Errorf("--currency is a three-letter code, such as USD, EUR or SEK; not %q", value)
			}
			c.Currency = code
		case "--pause":
			c.Pause, err = minutes(args[i], value, 240)
		case "--minimum":
			c.Minimum, err = minutes(args[i], value, 480)
		case "--round":
			c.Round, err = minutes(args[i], value, 120)
		case "--shortest":
			c.Shortest, err = minutes(args[i], value, 60)
		case "--daily":
			if value == "off" {
				value = "0"
			}
			daily, parseErr := strconv.ParseFloat(strings.TrimSuffix(strings.ReplaceAll(value, ",", "."), "h"), 64)
			if parseErr != nil || daily < 0 || daily > 24 {
				return fmt.Errorf("--daily is the most hours a person counts in a day, from 1 to 24, or off; not %q", value)
			}
			c.Daily = &daily
		default:
			return usage
		}
		if err != nil {
			return err
		}
	}
	if len(args) > 0 {
		settings.DevCost = &c
		if err := saveAppsSettings(settings); err != nil {
			return err
		}
	}
	printDevCost(devCostAdminViewOf(time.Now()), stdout)
	return nil
}

func devCostMinutes(n int) string {
	if n <= 0 {
		return "off"
	}
	return fmt.Sprintf("%d min", n)
}

func devCostMoney(amount float64, currency string) string {
	return strconv.FormatFloat(math.Round(amount), 'f', -1, 64) + " " + currency
}

func printDevCost(v devCostAdminView, stdout io.Writer) {
	r := v.Rules
	daily := "no cap"
	if r.Daily > 0 {
		daily = strconv.FormatFloat(r.Daily, 'f', -1, 64) + " h"
	}
	fmt.Fprintf(stdout, "Hourly cost:          %s %s an hour\n", strconv.FormatFloat(r.Rate, 'f', -1, 64), r.Currency)
	fmt.Fprintf(stdout, "A pause that counts:  %s\n", devCostMinutes(r.Pause))
	fmt.Fprintf(stdout, "A session at least:   %s, rounded up to %s\n", devCostMinutes(r.Minimum), devCostMinutes(r.Round))
	fmt.Fprintf(stdout, "Shortest visit:       %s\n", devCostMinutes(r.Shortest))
	fmt.Fprintf(stdout, "Most in a day:        %s a person, every app together\n", daily)
	if len(v.Apps) == 0 {
		return
	}
	fmt.Fprintf(stdout, "\n  %-20s %18s %18s %18s\n", "App", "This month", "Last 12 months", "In all")
	line := func(row devCostAppRow) {
		cell := func(s devCostSum) string {
			return fmt.Sprintf("%.1f h, %s", s.Hours, devCostMoney(s.Cost, r.Currency))
		}
		fmt.Fprintf(stdout, "  %-20s %18s %18s %18s\n", row.Name, cell(row.Month), cell(row.Year), cell(row.Total))
	}
	for _, row := range v.Apps {
		line(row)
	}
	line(v.All)
}

// devCostRoutes are the admin page's Developer cost: anyone signed in
// reads it; the machine's admins change it, with hi server devcost.
func (s *adminServer) devCostRoutes(mux *http.ServeMux, reply func(http.ResponseWriter, int, any),
	decode func(http.ResponseWriter, *http.Request, any) bool,
	signedIn func(func(http.ResponseWriter, *http.Request, adminPerson)) http.HandlerFunc) {
	mux.HandleFunc("GET /api/devcost", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		reply(w, http.StatusOK, devCostAdminViewOf(time.Now()))
	}))
	mux.HandleFunc("POST /api/devcost", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		if !admin.Machine {
			replyError(w, http.StatusForbidden, errors.New("the machine's admins set the developer cost"))
			return
		}
		var change struct {
			Defaults bool   `json:"defaults,omitempty"`
			Rate     string `json:"rate"`
			Currency string `json:"currency"`
			Pause    string `json:"pause"`
			Minimum  string `json:"minimum"`
			Round    string `json:"round"`
			Shortest string `json:"shortest"`
			Daily    string `json:"daily"`
		}
		if !decode(w, r, &change) {
			return
		}
		args := []string{"server", "devcost"}
		if change.Defaults {
			args = append(args, "--defaults")
		} else {
			for _, flag := range [][2]string{{"--rate", change.Rate}, {"--currency", change.Currency}, {"--pause", change.Pause}, {"--minimum", change.Minimum},
				{"--round", change.Round}, {"--shortest", change.Shortest}, {"--daily", change.Daily}} {
				if value := strings.TrimSpace(flag[1]); value != "" {
					args = append(args, flag[0], value)
				}
			}
		}
		text, err := adminRunHi(s.hi, admin.Name, "", args...)
		if err != nil {
			replyError(w, http.StatusBadRequest, err)
			return
		}
		adminRecord(admin.Name, "", "changed the developer cost")
		reply(w, http.StatusOK, map[string]any{"text": text, "view": devCostAdminViewOf(time.Now())})
	}))
}
