package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A person's requests make their time; their page's timer doesn't, nor a
// program, nor the page's files.
func TestUsageCountsPeopleNotTimers(t *testing.T) {
	dir := t.TempDir()
	u := newUsageCounter(dir)
	start := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Minute)
	at := func(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }
	ana := usageEvent{Visitor: "seen:ana", Browser: true}
	request := func(e usageEvent, seconds int, method, path string) {
		e.At, e.Method, e.Path, e.Status = at(seconds), method, path, 200
		e.Page = method == "GET" && !strings.HasPrefix(path, "/api/") && path != "/app.js"
		e.File = path == "/app.js"
		u.add(e)
	}
	request(ana, 0, "GET", "/orders")
	request(ana, 0, "GET", "/app.js")
	// The page asks for its status every 10 s for an hour, with a
	// cache-buster: the first two look like a person, the rest a timer.
	for s := 10; s <= 3600; s += 10 {
		e := ana
		e.Query = fmt.Sprintf("_=%d", 1700000000000+s)
		e.At, e.Method, e.Path = at(s), "GET", "/api/status"
		u.add(e)
	}
	request(ana, 120, "POST", "/api/orders/12")
	// Bo comes twice, 20 minutes apart: two visits, a minute each.
	bo := usageEvent{Visitor: "seen:bo", Browser: true, Team: true}
	request(bo, 0, "GET", "/orders/7")
	request(bo, 1200, "GET", "/orders/8")
	// A program calls the API.
	request(usageEvent{Visitor: "address:10.0.0.9 curl/8"}, 30, "GET", "/api/orders")
	request(ana, 60, "OPTIONS", "/api/orders")

	if err := u.flush(); err != nil {
		t.Fatal(err)
	}
	// A second relay into the same folder adds to the same file.
	other := newUsageCounter(dir)
	other.add(usageEvent{At: at(4000), Visitor: "seen:cy", Browser: true, Page: true, Method: "GET", Path: "/reports", Status: 500})
	if err := other.flush(); err != nil {
		t.Fatal(err)
	}
	view := usageViewOf(dir, appSlotProduction, "", time.Now())
	s := view.Sum
	// Ana 2 min (0 to 120 s), Bo 2 visits of 1 min, Cy 1 min.
	if s.Minutes != 5 || s.Visits != 4 || s.People != 3 || s.TeamPeople != 1 || s.TeamMinutes != 2 {
		t.Fatalf("%+v", s)
	}
	if s.Programs != 1 || s.Errors != 1 || s.Pages != 4 || s.Requests != 360+1+2+1+1+1 {
		t.Fatalf("%+v", s)
	}
	if view.Period != "30d" || len(view.Bars) != 30 || view.Last30.Minutes != 5 || view.Since == "" {
		t.Fatalf("%+v", view)
	}
	parts := map[string]usageRow{}
	for _, row := range view.Parts {
		parts[row.Name] = row
	}
	if parts["GET /api/status"].Requests != 360 || parts["GET /api/status"].People != 1 {
		t.Fatalf("%+v", parts)
	}
	if row := parts["GET /orders/:id"]; row.People != 1 || row.Requests != 2 || !row.Page {
		t.Fatalf("%+v", parts)
	}
	if row := parts["GET /api/orders"]; row.Programs != 1 || row.People != 0 {
		t.Fatalf("%+v", parts)
	}
	if _, ok := parts["GET /app.js"]; ok {
		t.Fatal("a file is a part")
	}
	if _, ok := parts["OPTIONS /api/orders"]; ok {
		t.Fatal("a preflight is a part")
	}
	if parts["GET /reports"].Errors != 1 {
		t.Fatalf("%+v", parts["GET /reports"])
	}
	// The files say who by a hash only.
	data, _ := os.ReadFile(filepath.Join(dir, start.Format("2006-01")+".json"))
	if strings.Contains(string(data), "ana") || strings.Contains(string(data), "curl") {
		t.Fatal(string(data))
	}
}

// Paths with a number, a key, or many names in one place are one part;
// a part not used for 30 days is quiet.
func TestUsagePartsAndQuiet(t *testing.T) {
	for path, want := range map[string]string{
		"/orders/123": "/orders/:id",
		"/orders/3f2a9c1e-1b2c-4d5e-8f90-1234567890ab": "/orders/:id",
		"/day/2026-12-05/sum":                          "/day/:date/sum",
		"/files/a1b2c3d4e5f6a7b8":                      "/files/:id",
		"/v2/users":                                    "/v2/users",
		"":                                             "/",
	} {
		if got := usagePattern(path); got != want {
			t.Errorf("%q: %q, want %q", path, got, want)
		}
	}
	var names []string
	for i := range usageSiblings {
		names = append(names, fmt.Sprintf("GET /users/person%c%c/edit", 'a'+i%26, 'a'+i/26))
	}
	names = append(names, "GET /users/new", "GET /settings")
	collapsed := usageCollapse(names)
	if collapsed[names[0]] != "GET /users/:name/edit" || collapsed["GET /users/new"] != "GET /users/new" || collapsed["GET /settings"] != "GET /settings" {
		t.Fatalf("%v", collapsed)
	}

	dir := t.TempDir()
	now := time.Now().UTC()
	old := now.AddDate(0, -2, 0)
	u := newUsageCounter(dir)
	u.add(usageEvent{At: old, Visitor: "seen:ana", Browser: true, Page: true, Method: "GET", Path: "/export"})
	u.add(usageEvent{At: old, Visitor: "seen:ana", Browser: true, Page: true, Method: "GET", Path: "/orders"})
	u.add(usageEvent{At: now, Visitor: "seen:ana", Browser: true, Page: true, Method: "GET", Path: "/orders"})
	u.flush()
	view := usageViewOf(dir, appSlotProduction, "year", now)
	if len(view.Quiet) != 1 || view.Quiet[0].Name != "GET /export" || view.Quiet[0].Requests != 1 {
		t.Fatalf("%+v", view.Quiet)
	}
	if len(view.Bars) != 12 || view.Year.Visits != 2 || len(view.Months) != 2 {
		t.Fatalf("%+v", view)
	}
	if m := usageViewOf(dir, appSlotProduction, old.Format("2006-01"), now); m.Sum.Visits != 1 || len(m.Parts) != 2 {
		t.Fatalf("%+v", m)
	}
}

// The relay counts the app's requests, not hi's own paths: a browser
// that opens a page gets hi's cookie, which the app never sees.
func TestRelayCountsUsage(t *testing.T) {
	cookies := make(chan string, 10)
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookies <- r.Header.Get("Cookie")
		io.WriteString(w, "app")
	}))
	defer app.Close()
	dir := t.TempDir()
	helper := &netExposeHelper{Routes: []netExposeRoute{{Prefix: appHelperPrefix, Socket: filepath.Join(dir, "none.sock"), Always: true}}, Plain: true, Usage: newUsageCounter(dir)}
	relay := httptest.NewServer(newNetExposeRelayTo(func() string { return app.URL }, "", time.Time{}, io.Discard, helper, nil))
	defer relay.Close()

	get := func(path, cookie, dest string) *http.Response {
		request, _ := http.NewRequest("GET", relay.URL+path, nil)
		request.Header.Set("User-Agent", "Mozilla/5.0")
		request.Header.Set("Sec-Fetch-Mode", "navigate")
		request.Header.Set("Sec-Fetch-Dest", dest)
		if cookie != "" {
			request.Header.Set("Cookie", cookie)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, response.Body)
		response.Body.Close()
		return response
	}
	response := get("/orders", "", "document")
	<-cookies
	var seen *http.Cookie
	for _, cookie := range response.Cookies() {
		if cookie.Name == usageSeenCookie {
			seen = cookie
		}
	}
	if seen == nil || !seen.HttpOnly || seen.Secure {
		t.Fatalf("%v", response.Header)
	}
	get("/api/orders", "theme=dark; "+usageSeenCookie+"="+seen.Value, "empty")
	if got := <-cookies; got != "theme=dark" {
		t.Fatalf("the app got %q", got)
	}
	get(appHelperPrefix+"api/status", usageSeenCookie+"="+seen.Value, "empty") // hi's: not the app's
	helper.Usage.flush()
	view := usageViewOf(dir, appSlotProduction, "", time.Now())
	if view.Sum.People != 1 || view.Sum.Requests != 2 || view.Sum.Pages != 1 || len(view.Parts) != 2 {
		t.Fatalf("%+v %+v", view.Sum, view.Parts)
	}
}

// The slots' relays count into the app's folder; the dev page and hi app
// usage show it.
func TestUsageDevPageAndCommand(t *testing.T) {
	b, _ := appTestDevPage(t)
	if args := strings.Join(appExposeHelperArgs("payments", appSlotPreview), " "); !strings.Contains(args, "--usage "+appUsageDir("payments", appSlotPreview)) {
		t.Fatal(args)
	}
	options, _, err := parseNetExpose(append([]string{"8080", "--link"}, appExposeHelperArgs("payments", appSlotProduction)...))
	if err != nil || options.Usage != appUsageDir("payments", appSlotProduction) {
		t.Fatal(err, options.Usage)
	}
	u := newUsageCounter(appUsageDir("payments", appSlotProduction))
	u.add(usageEvent{At: time.Now(), Visitor: "seen:ana", Browser: true, Page: true, Method: "GET", Path: "/orders"})
	u.flush()

	code, body := appTestDevPageCall(t, b.devPageHandler(), appTestOwnerKey, "GET", "api/usage", nil)
	var view usageView
	if code != 200 || json.Unmarshal([]byte(body), &view) != nil || view.Slot != appSlotProduction || view.Sum.People != 1 || view.Parts[0].Name != "GET /orders" {
		t.Fatalf("%d %s", code, body)
	}
	if !appDevDeveloperRoutes["GET "+appDevPagePrefix+"api/usage"] {
		t.Fatal("a developer can't see the usage")
	}
	code, body = appTestDevPageCall(t, b.devPageHandler(), appTestOwnerKey, "GET", "api/usage?slot=preview&period=year", nil)
	if code != 200 || json.Unmarshal([]byte(body), &view) != nil || view.Slot != appSlotPreview || view.Sum.People != 0 || len(view.Bars) != 12 {
		t.Fatalf("%d %s", code, body)
	}

	var out strings.Builder
	if err := appUsageCommand([]string{"payments"}, &out); err != nil || !strings.Contains(out.String(), "1 min of use by 1 person") || !strings.Contains(out.String(), "GET /orders  (page)") {
		t.Fatal(err, out.String())
	}
	out.Reset()
	if err := appUsageCommand([]string{"payments", "--preview", "--json"}, &out); err != nil || !strings.Contains(out.String(), `"slot": "preview"`) {
		t.Fatal(err, out.String())
	}
	if err := appUsageCommand([]string{"payments", "--month", "May"}, io.Discard); err == nil {
		t.Fatal("a month that isn't one")
	}
}

// The year has each of its months once, on a month's last days too:
// 11 months before December 29 is January 29, and February has no 29th.
func TestUsageYearHasEachMonth(t *testing.T) {
	dir := t.TempDir()
	for day := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC); day.Year() < 2029; day = day.AddDate(0, 0, 1) {
		bars := usageViewOf(dir, appSlotProduction, "year", day).Bars
		if len(bars) != 12 || bars[11].Name != day.Format("2006-01") {
			t.Fatalf("%s: %+v", day.Format(time.DateOnly), bars)
		}
		for i := 1; i < len(bars); i++ {
			before, _ := time.Parse("2006-01", bars[i-1].Name)
			if before.AddDate(0, 1, 0).Format("2006-01") != bars[i].Name {
				t.Fatalf("%s: %s, then %s", day.Format(time.DateOnly), bars[i-1].Name, bars[i].Name)
			}
		}
	}
}
