package cli

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
)

// minutes makes spans from [start, end] pairs in minutes.
func devTestSpans(pairs ...[2]int64) []devSpan {
	var spans []devSpan
	for _, p := range pairs {
		spans = append(spans, devSpan{p[0] * 60, p[1] * 60})
	}
	return spans
}

func devTestMinutes(sessions []devSpan) int64 {
	var total int64
	for _, s := range sessions {
		total += s.end - s.start
	}
	return total / 60
}

// The rules: a quick visit counts the least, a short pause joins the
// visits, a bumped mouse doesn't count, and rounding is up.
func TestDevCostSessions(t *testing.T) {
	rules := devCostDefaults // pause 30, least 30, round 15, shortest 1
	for _, c := range []struct {
		name  string
		spans []devSpan
		want  int64
	}{
		{"a visit of 5 minutes counts the least", devTestSpans([2]int64{0, 5}), 30},
		{"two visits 20 minutes apart are one session", devTestSpans([2]int64{0, 20}, [2]int64{40, 60}), 60},
		{"a session rounds up", devTestSpans([2]int64{0, 50}), 60},
		{"a longer pause makes two sessions", devTestSpans([2]int64{0, 5}, [2]int64{60, 65}), 60},
		{"a moment on the page doesn't count", []devSpan{{0, 20}}, 0},
		{"overlapping stretches count once", devTestSpans([2]int64{0, 40}, [2]int64{10, 50}), 60},
	} {
		if got := devTestMinutes(devCostSessions(c.spans, rules)); got != c.want {
			t.Errorf("%s: %d min, want %d", c.name, got, c.want)
		}
	}
	// With the least above the pause, a session's least may reach the
	// next: the time counts once.
	rules = devCostRules{Pause: 10, Minimum: 30}
	if got := devTestMinutes(devCostSessions(devTestSpans([2]int64{0, 5}, [2]int64{20, 25}), rules)); got != 50 {
		t.Errorf("overlapping sessions: %d min, want 50", got)
	}
	// Rounding to a full hour, as some teams bill.
	rules = devCostRules{Pause: 30, Round: 60, Shortest: 1}
	if got := devTestMinutes(devCostSessions(devTestSpans([2]int64{0, 5}), rules)); got != 60 {
		t.Errorf("a full hour: %d min", got)
	}
}

// A person's time counts once across the apps, and at most Daily hours a
// day; on the page is the time itself.
func TestDevCostCount(t *testing.T) {
	day := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC).Unix()
	at := func(minutes int64) int64 { return day + minutes*60 }
	plain := devCostRules{Shortest: 1}
	hours := devCostCount(map[string]map[string][]devSpan{
		"payments": {"ana": {{at(0), at(60)}}},
		"search":   {"ana": {{at(30), at(90)}}},
	}, plain)
	got := func(h devCostHours, app string) float64 { return h.Counted[app]["ana"]["2026-12-07"] / 60 }
	if got(hours, "payments") != 45 || got(hours, "search") != 45 {
		t.Fatalf("split: payments %v min, search %v min", got(hours, "payments"), got(hours, "search"))
	}
	if hours.Active["payments"]["ana"]["2026-12-07"] != 3600 {
		t.Fatalf("on the page: %v", hours.Active["payments"]["ana"])
	}
	// Ten hours on one app: eight count.
	hours = devCostCount(map[string]map[string][]devSpan{"payments": {"ana": {{at(0), at(600)}}}}, devCostRules{Shortest: 1, Daily: 8})
	if got(hours, "payments") != 480 {
		t.Fatalf("cap: %v min", got(hours, "payments"))
	}
	// A session past midnight counts on both days.
	late := time.Date(2026, 12, 7, 23, 30, 0, 0, time.UTC).Unix()
	hours = devCostCount(map[string]map[string][]devSpan{"payments": {"ana": {{late, late + 3600}}}}, plain)
	if hours.Counted["payments"]["ana"]["2026-12-07"] != 1800 || hours.Counted["payments"]["ana"]["2026-12-08"] != 1800 {
		t.Fatalf("midnight: %v", hours.Counted["payments"]["ana"])
	}
}

// Presence writes each stretch as it grows, and gives back the quiet at
// its end; the dev page shows the app's time, everyone's to an owner.
func TestDevCostRecordAndView(t *testing.T) {
	b, _ := appTestDevPage(t)
	start := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	appDevTimeRecord("payments", "U07OWNER1", "Olga", start, start.Add(10*time.Minute))
	appDevTimeRecord("payments", "U07OWNER1", "Olga", start, start.Add(20*time.Minute))
	appDevTimeRecord("payments", "U07OWNER1", "Olga", start, start.Add(15*time.Minute)) // the quiet, given back
	appDevTimeRecord("payments", "U07DEV001", "Dana", start, start.Add(5*time.Minute))
	spans := appDevTimeLoad("payments")
	if len(spans["U07OWNER1"].Spans) != 1 || spans["U07OWNER1"].Spans[0][1]-spans["U07OWNER1"].Spans[0][0] != 900 {
		t.Fatalf("%+v", spans["U07OWNER1"])
	}

	code, body := appTestDevPageCall(t, b.devPageHandler(), appTestOwnerKey, "GET", "api/devcost", nil)
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	var view appDevCostView
	json.Unmarshal([]byte(body), &view)
	// Olga: 15 min, at least 30. Dana: 5 min, at least 30. 1 h at $50.
	if math.Abs(view.Total.Hours-1) > 1e-9 || view.Total.Cost != 50 || view.Rules.Currency != "USD" || view.Set {
		t.Fatalf("%+v", view)
	}
	if len(view.People) != 2 || view.Own || len(view.ByMonth) != 12 {
		t.Fatalf("%+v", view)
	}
	// A developer sees their own row alone.
	own := appDevCostViewOf("payments", modelSpendYear, "U07DEV001", false, time.Now())
	if len(own.People) != 1 || own.People[0].Name != "Dana" || !own.Own || math.Abs(own.Total.Hours-view.Total.Hours) > 1e-9 {
		t.Fatalf("%+v", own.People)
	}
	// A month, by day.
	month := start.Format("2006-01")
	if m := appDevCostViewOf("payments", month, "U07OWNER1", true, time.Now()); len(m.ByDay) == 0 || math.Abs(m.Period.Hours-view.Total.Hours) > 1e-9 {
		t.Fatalf("%+v", m)
	}

	// The admins' rules apply to all of it.
	if err := serverDevCostCommand([]string{"--rate", "80", "--currency", "sek", "--minimum", "off", "--round", "off"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	view = appDevCostViewOf("payments", modelSpendYear, "U07OWNER1", true, time.Now())
	if math.Abs(view.Total.Hours-20.0/60) > 1e-9 || view.Rules.Currency != "SEK" || !view.Set || view.Rules.Pause != 30 {
		t.Fatalf("%+v", view)
	}
	if err := serverDevCostCommand([]string{"--currency", "kronor"}, io.Discard); err == nil || !strings.Contains(err.Error(), "three-letter") {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := serverDevCostCommand([]string{"--defaults"}, &out); err != nil || loadAppsSettings().DevCost != nil || !strings.Contains(out.String(), "50 USD an hour") {
		t.Fatal(err, out.String())
	}
}

// The admin page reads it; only the machine's admins change it.
func TestDevCostAdminRoute(t *testing.T) {
	setupAppTest(t)
	s := &adminServer{}
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, code int, v any) { w.WriteHeader(code); json.NewEncoder(w).Encode(v) }
	decode := func(w http.ResponseWriter, r *http.Request, v any) bool {
		return json.NewDecoder(r.Body).Decode(v) == nil
	}
	var who adminPerson
	signedIn := func(handle func(http.ResponseWriter, *http.Request, adminPerson)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { handle(w, r, who) }
	}
	s.devCostRoutes(mux, reply, decode, signedIn)
	var ran []string
	previous := adminRunHi
	adminRunHi = func(_, _ string, _ string, args ...string) (string, error) { ran = args; return "", nil }
	t.Cleanup(func() { adminRunHi = previous })
	call := func(body string) int {
		w := &responseRecorder{header: http.Header{}}
		request, _ := http.NewRequest("POST", "/api/devcost", strings.NewReader(body))
		mux.ServeHTTP(w, request)
		return w.code
	}
	who = adminPerson{Name: "ana", Org: true}
	if code := call(`{"rate":"60"}`); code != http.StatusForbidden {
		t.Fatal("an admin of the server alone changed the machine's developer cost", code)
	}
	who = adminPerson{Name: "ana", Machine: true}
	if code := call(`{"rate":"60","currency":"EUR","pause":"off"}`); code != 200 || strings.Join(ran, " ") != "server devcost --rate 60 --currency EUR --pause off" {
		t.Fatal(code, ran)
	}
}

// responseRecorder is the least of an http.ResponseWriter, for a status.
type responseRecorder struct {
	header http.Header
	code   int
}

func (r *responseRecorder) Header() http.Header         { return r.header }
func (r *responseRecorder) Write(b []byte) (int, error) { return len(b), nil }
func (r *responseRecorder) WriteHeader(code int)        { r.code = code }
