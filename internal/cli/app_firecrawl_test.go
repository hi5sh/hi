package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// robots.txt per RFC 9309: Firecrawl's own group if there is one, else
// everyone's; the longest rule wins, Allow on a tie; * and $.
func TestAppWebRobots(t *testing.T) {
	text := `User-agent: *
Disallow: /*search=*
Disallow: /search/
Allow: /search/ok
Disallow: /*.pdf$

User-agent: BadBot
User-agent: OtherBot
Disallow: /
`
	rules := appWebRobotsRules(text, appWebRobotsAgent)
	for path, want := range map[string]bool{
		"/p/serum-3ml/17377798/": true,
		"/x?search=uklash":       false,
		"/search/a":              false,
		"/search/ok":             true,
		"/file.pdf":              false,
		"/file.pdf?x=1":          true,
		"/":                      true,
	} {
		if got, rule := appWebRobotsAllows(rules, path); got != want {
			t.Errorf("%s: allowed %v (rule %q), want %v", path, got, rule, want)
		}
	}
	if got, _ := appWebRobotsAllows(appWebRobotsRules(text, "badbot"), "/p/1"); got {
		t.Error("a group naming two agents applies to both")
	}
	own := appWebRobotsRules("User-agent: *\nDisallow: /\n\nUser-agent: FirecrawlAgent\nAllow: /\n", appWebRobotsAgent)
	if got, _ := appWebRobotsAllows(own, "/p/1"); !got {
		t.Error("Firecrawl's own group is the one that counts")
	}
}

type appWebTestUpstream struct {
	requests []map[string]any
	auth     []string
	answer   func(body map[string]any) (int, string)
}

func appWebTest(t *testing.T) (*appWebTestUpstream, http.Handler) {
	t.Helper()
	setupTeamTest(t)
	vaultTest(t)
	initVault(vaultSlotFile)
	newTeamTestBroker(t)
	upstream := &appWebTestUpstream{answer: func(map[string]any) (int, string) {
		return 200, `{"success":true,"data":{"markdown":"# Serum","metadata":{"statusCode":200,"creditsUsed":1,"cacheState":"miss"}}}`
	}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := map[string]any{}
		json.NewDecoder(r.Body).Decode(&body)
		body["_path"] = r.URL.Path
		upstream.requests = append(upstream.requests, body)
		upstream.auth = append(upstream.auth, r.Header.Get("Authorization"))
		status, text := upstream.answer(body)
		w.WriteHeader(status)
		io.WriteString(w, text)
	}))
	t.Cleanup(server.Close)
	savedUpstream, savedRobots, savedPace, savedUsage := appFirecrawlUpstream, appWebRobotsFetch, appWebPaceNow, firecrawlCreditUsage
	firecrawlCreditUsage = func(string) firecrawlAccount { return firecrawlAccount{At: time.Now(), Error: "not asked in tests"} }
	t.Cleanup(func() {
		firecrawlCreditUsage = savedUsage
		appFirecrawlUpstream, appWebRobotsFetch, appWebPaceNow = savedUpstream, savedRobots, savedPace
		appWebPacers.by = map[string]*appWebPacer{}
		appWebRobotsCache.by = map[string]appWebRobotsEntry{}
	})
	appFirecrawlUpstream, appWebPaceNow = server.URL, 0
	appWebPacers.by = map[string]*appWebPacer{}
	appWebRobotsCache.by = map[string]appWebRobotsEntry{}
	appWebRobotsFetch = func(origin string) (int, string, error) {
		if strings.Contains(origin, "down.example.com") {
			return 503, "", nil
		}
		return 200, "User-agent: *\nDisallow: /search\n", nil
	}
	os.MkdirAll(appDevDir("payments"), 0o700)
	saveTeamDevAccess("payments", appDevAccess{Allowed: []appDevSite{
		{Host: "shop.example.com", At: time.Now()}, {Host: "down.example.com", At: time.Now()}, {Host: "api.firecrawl.dev", At: time.Now()},
	}})
	vaultSharedSet("firecrawl", "fc-shared-1", "ana")
	return upstream, newAppFirecrawlRelay("payments", appSlotProduction)
}

func appWebCall(t *testing.T, relay http.Handler, path, body string) (int, map[string]any) {
	t.Helper()
	recorder := httptest.NewRecorder()
	relay.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, appFirecrawlPath+path, strings.NewReader(body)))
	var answer map[string]any
	json.Unmarshal(recorder.Body.Bytes(), &answer)
	return recorder.Code, answer
}

// The key: shared, given, and with a country; the box never holds it.
func TestAppKeyFirecrawl(t *testing.T) {
	upstream, relay := appWebTest(t)
	if code, answer := appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/1"}`); code != http.StatusServiceUnavailable || !strings.Contains(answer["error"].(string), "has no Firecrawl key") {
		t.Fatal(code, answer)
	}
	var out bytes.Buffer
	if err := appKey([]string{"payments", "firecrawl", "--from", "shared/firecrawl", "--country", "GB"}, nil, &out); err == nil || !strings.Contains(err.Error(), "isn't shared to app payments") {
		t.Fatal(err)
	}
	vaultSharedGive("firecrawl", []string{"payments"}, false, "ana")
	if err := appKey([]string{"payments", "firecrawl", "--from", "shared/firecrawl"}, nil, &out); err == nil || !strings.Contains(err.Error(), "--country GB") {
		t.Fatal("a key without a country reads from the US:", err)
	}
	if err := appKey([]string{"payments", "firecrawl", "--from", "shared/firecrawl", "--country", "gb"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	config, _ := loadTeam("payments")
	if config.FirecrawlFrom != "shared/firecrawl" || config.webCountry() != "GB" {
		t.Fatal(config.FirecrawlFrom, config.Web)
	}
	data, _ := os.ReadFile(filepath.Join(appDir("payments"), appConfigFile))
	if strings.Contains(string(data), "fc-shared-1") {
		t.Fatal("the key's value in app.json")
	}
	if users := appSharedUsers()["firecrawl"]; len(users) != 1 || users[0] != "payments" {
		t.Fatal("shared/firecrawl's users:", users)
	}
	if _, err := vaultSharedRemove("firecrawl", "ana"); err == nil {
		t.Fatal("removed a key an app reads with")
	}
	env := appBoxOwnEnv("payments", appSlotProduction, 8080)
	if env["FIRECRAWL_API_URL"] != "http://127.0.0.1:3129/firecrawl" || env["FIRECRAWL_API_KEY"] == "fc-shared-1" || env["FIRECRAWL_NO_TELEMETRY"] != "1" {
		t.Fatal(env)
	}
	if dev := appDevEnv("payments", "10.0.0.2"); dev["FIRECRAWL_API_URL"] != env["FIRECRAWL_API_URL"] {
		t.Fatal(dev)
	}
	if err := appSettingCheck(appSecrets{}, "FIRECRAWL_API_KEY", false); err == nil {
		t.Fatal("an app sets its own FIRECRAWL_API_KEY around hi")
	}
	if code, _ := appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/1"}`); code != http.StatusOK || upstream.auth[0] != "Bearer fc-shared-1" {
		t.Fatal(code, upstream.auth)
	}
	if err := appKey([]string{"payments", "firecrawl", "--unset"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	if code, _ := appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/1"}`); code != http.StatusServiceUnavailable {
		t.Fatal(code)
	}
}

// The relay: the app's sites and robots.txt before a credit is spent,
// the country and a price's short cache added, options that click, keep
// sign-ins, or bypass refused, and every read logged without the page.
func TestAppFirecrawlRelay(t *testing.T) {
	upstream, relay := appWebTest(t)
	vaultSharedGive("firecrawl", []string{"payments"}, false, "ana")
	if err := appKey([]string{"payments", "firecrawl", "--from", "shared/firecrawl", "--country", "GB"}, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	refused := []struct{ path, body, want string }{
		{"/v2/scrape", `{"url":"https://elsewhere.example.org/p/1"}`, "haven't allowed elsewhere.example.org"},
		{"/v2/scrape", `{"url":"https://shop.example.com/search?q=serum"}`, "robots.txt says no"},
		{"/v2/scrape", `{"url":"https://down.example.com/p/1"}`, "answers 503"},
		{"/v2/scrape", `{"url":"https://api.firecrawl.dev/v2/scrape"}`, "isn't read through Firecrawl"},
		{"/v2/scrape", `{"url":"file:///etc/passwd"}`, "http(s) address"},
		{"/v2/scrape", `{"url":"https://shop.example.com/p/1","actions":[{"type":"click","selector":"#buy"}]}`, "actions"},
		{"/v2/scrape", `{"url":"https://shop.example.com/p/1","profile":{"name":"x"}}`, "profiles"},
		{"/v2/scrape", `{"url":"https://shop.example.com/p/1","proxy":"enhanced"}`, "enhanced proxies"},
		{"/v2/search", `{"query":"serum","scrapeOptions":{"formats":["markdown"]}}`, "read each result with /v2/scrape"},
		{"/v2/crawl", `{"url":"https://shop.example.com/"}`, "crawl, batch scrape"},
		{"/v2/agent", `{"prompt":"x"}`, "aren't yet"},
	}
	for _, c := range refused {
		code, answer := appWebCall(t, relay, c.path, c.body)
		message, _ := answer["error"].(string)
		if code < 400 || !strings.Contains(message, c.want) || answer["success"] != false {
			t.Errorf("%s %s: %d %q, want %q", c.path, c.body, code, message, c.want)
		}
	}
	if len(upstream.requests) != 0 {
		t.Fatal("a refused request reached Firecrawl:", upstream.requests)
	}

	upstream.answer = func(map[string]any) (int, string) {
		return 200, `{"success":true,"data":{"product":{"title":"Serum"},"metadata":{"statusCode":200,"creditsUsed":1,"cacheState":"miss"}}}`
	}
	code, answer := appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/1","formats":["product"]}`)
	if code != 200 || answer["data"] == nil {
		t.Fatal(code, answer)
	}
	sent := upstream.requests[0]
	location, _ := sent["location"].(map[string]any)
	if sent["_path"] != "/v2/scrape" || location["country"] != "GB" || sent["maxAge"] != float64(3600000) {
		t.Fatal("the country and a price's cache:", sent)
	}
	// What the app asked for stays as asked.
	appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/2","formats":[{"type":"json","schema":{}}],"maxAge":0,"location":{"country":"SE"}}`)
	sent = upstream.requests[1]
	if location, _ := sent["location"].(map[string]any); location["country"] != "SE" || sent["maxAge"] != float64(0) {
		t.Fatal(sent)
	}
	// Markdown keeps Firecrawl's own cache.
	appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/3"}`)
	if _, ok := upstream.requests[2]["maxAge"]; ok {
		t.Fatal("a page's markdown got a price's cache")
	}
	// A 404 is a success to Firecrawl, and charged: the log says so.
	upstream.answer = func(map[string]any) (int, string) {
		return 200, `{"success":true,"data":{"metadata":{"statusCode":404,"creditsUsed":1}}}`
	}
	appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/gone"}`)
	// A search: no site to check; its credits are estimated when not said.
	upstream.answer = func(map[string]any) (int, string) { return 200, `{"success":true,"data":{"web":[]}}` }
	if code, _ := appWebCall(t, relay, "/v2/search", `{"query":"serum","limit":12}`); code != 200 {
		t.Fatal(code)
	}

	reads := appWebReads("payments", time.Now().Add(-time.Hour))
	results := map[string]int{}
	for _, read := range reads {
		results[read.Result]++
	}
	if results["refused"] != len(refused) || results["ok"] != 4 || results["page-error"] != 1 {
		t.Fatal(results)
	}
	last := reads[len(reads)-1]
	if last.Path != "/v2/search" || last.Credits != 4 {
		t.Fatal("a search of 12 results is 4 credits:", last)
	}
	data, _ := os.ReadFile(appWebLogPath("payments"))
	if strings.Contains(string(data), "Serum") || strings.Contains(string(data), "fc-shared") {
		t.Fatal("the log keeps a page or the key:", string(data))
	}

	// The month's credits stop it before Firecrawl is asked.
	spent, _ := appWebUsage("payments", time.Now())
	var out bytes.Buffer
	if err := appWebCommand([]string{"payments", "--monthly-credits", strconv.Itoa(spent)}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Reads from:     GB") || !strings.Contains(out.String(), "page-error") {
		t.Fatal(out.String())
	}
	before := len(upstream.requests)
	if code, answer := appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/4"}`); code != http.StatusPaymentRequired || !strings.Contains(answer["error"].(string), "--monthly-credits") {
		t.Fatal(code, answer)
	}
	if len(upstream.requests) != before {
		t.Fatal("a read past the budget reached Firecrawl")
	}
}

// Reads of one site take turns; one that would wait past the minute is
// told when to come back.
func TestAppWebPacer(t *testing.T) {
	pacer := &appWebPacer{next: map[string]time.Time{}}
	now := time.Now()
	if wait, ok := pacer.turn("shop.example.com", now, 10*time.Second, time.Minute); !ok || wait != 0 {
		t.Fatal(wait, ok)
	}
	if wait, ok := pacer.turn("shop.example.com", now, 10*time.Second, time.Minute); !ok || wait != 10*time.Second {
		t.Fatal(wait, ok)
	}
	if wait, ok := pacer.turn("other.example.com", now, 10*time.Second, time.Minute); !ok || wait != 0 {
		t.Fatal("another site waits for this one:", wait)
	}
	for i := 0; i < 5; i++ {
		pacer.turn("shop.example.com", now, 10*time.Second, time.Minute)
	}
	if wait, ok := pacer.turn("shop.example.com", now, 10*time.Second, time.Minute); ok || wait <= time.Minute {
		t.Fatal(wait, ok)
	}
}

// Firecrawl is reached through hi: hi dev allow refuses it, and one
// allowed before isn't in the dev box's list.
func TestAppDevAllowRefusesFirecrawl(t *testing.T) {
	setupTeamTest(t)
	for _, host := range []string{"firecrawl.dev", "api.firecrawl.dev", "www.firecrawl.dev"} {
		if err := appDevSiteRefusal(host); err == nil || !strings.Contains(err.Error(), "FIRECRAWL_API_URL") {
			t.Errorf("%s: %v", host, err)
		}
	}
	os.MkdirAll(appDevDir("payments"), 0o700)
	saveTeamDevAccess("payments", appDevAccess{Allowed: []appDevSite{{Host: "api.firecrawl.dev", At: time.Now()}, {Host: "shop.example.com", At: time.Now()}}})
	hosts := appDevAllowHosts("payments")
	if boxHostAllowed(hosts, "api.firecrawl.dev") || !boxHostAllowed(hosts, "shop.example.com") {
		t.Fatal(hosts)
	}
	if !strings.Contains(appDevStartCommand, "hi app __relay /box/run/dev.sock 3129") {
		t.Fatal(appDevStartCommand)
	}
}

// An owner lets the app read one site against its robots.txt: the relay
// skips only that check, for only that site, and marks the reads; the dev
// page shows it, and the refused reads that could have it.
func TestAppFirecrawlIgnoreRobots(t *testing.T) {
	upstream, relay := appWebTest(t)
	vaultSharedGive("firecrawl", []string{"payments"}, false, "ana")
	appKey([]string{"payments", "firecrawl", "--from", "shared/firecrawl", "--country", "GB"}, nil, io.Discard)
	search := `{"url":"https://shop.example.com/search?q=serum"}`
	if code, _ := appWebCall(t, relay, "/v2/scrape", search); code != http.StatusForbidden {
		t.Fatal(code)
	}
	view := appDevFirecrawl(mustLoadTeam(t, "payments"), time.Now())
	if len(view.Refused) != 1 || !strings.Contains(view.Refused[0].Why, "robots.txt says no") || view.Key != "shared/firecrawl" || view.Country != "GB" {
		t.Fatalf("%+v", view)
	}
	b := newTeamBroker("payments", "hi") // appWebTest made the app
	owner := appPersonKey{User: "U1", Name: "Ana"}
	if err := b.devWebSet(owner, "", "shop.example.com", " ", false); err == nil {
		t.Fatal("an exception without a reason")
	}
	if err := b.devWebSet(owner, "", "elsewhere.example.org", "we sell there", false); err == nil || !strings.Contains(err.Error(), "isn't one of the app's sites") {
		t.Fatal(err)
	}
	if err := b.devWebSet(owner, "", "shop.example.com", "we sell their products", false); err != nil {
		t.Fatal(err)
	}
	if code, _ := appWebCall(t, relay, "/v2/scrape", search); code != http.StatusOK || len(upstream.requests) != 1 {
		t.Fatal("the exception didn't let the read through:", code)
	}
	// The other rules stay.
	if code, _ := appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/1","actions":[{"type":"click"}]}`); code != http.StatusBadRequest {
		t.Fatal(code)
	}
	reads := appWebReads("payments", time.Now().Add(-time.Hour))
	if last := reads[len(reads)-2]; !last.RobotsIgnored || last.Result != "ok" {
		t.Fatalf("%+v", last)
	}
	view = appDevFirecrawl(mustLoadTeam(t, "payments"), time.Now())
	if len(view.Sites) != 1 || view.Sites[0].Robots == nil || view.Sites[0].Robots.By != "Ana" || view.Sites[0].Today != 1 {
		t.Fatalf("%+v", view.Sites)
	}
	var out bytes.Buffer
	appWebCommand([]string{"payments"}, &out)
	if !strings.Contains(out.String(), "Ignores robots.txt: shop.example.com, decided by Ana") {
		t.Fatal(out.String())
	}
	if err := b.devWebSet(owner, "", "shop.example.com", "", true); err != nil {
		t.Fatal(err)
	}
	if code, _ := appWebCall(t, relay, "/v2/scrape", search); code != http.StatusForbidden {
		t.Fatal("following robots.txt again didn't refuse:", code)
	}
	if err := b.devWebSet(owner, "se", "", "", false); err != nil || mustLoadTeam(t, "payments").webCountry() != "SE" {
		t.Fatal(err)
	}
	if err := appWebCommand([]string{"payments", "--ignore-robots", "shop.example.com"}, &out); err == nil {
		t.Fatal("the command took an exception without --why")
	}
}

// The log of reads is set aside when a month ends: it grew for ever, and
// each read through the relay reads it whole. A question that reaches
// into last month still gets its lines, in order.
func TestWebLogIsSetAsideByMonth(t *testing.T) {
	setupTeamTest(t)
	path := appWebLogPath("payments")
	november := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	december := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	appWebLog("payments", appWebRead{At: november, Host: "old.example.com", Result: "ok", Credits: 1})
	appWebLog("payments", appWebRead{At: november.Add(time.Hour), Host: "old.example.com", Result: "ok", Credits: 1})
	os.Chtimes(path, november.Add(time.Hour), november.Add(time.Hour))
	// A month from more than a year ago, which goes.
	ancient := appWebLogMonthPath(path, time.Date(2025, 10, 1, 0, 0, 0, 0, time.UTC))
	os.WriteFile(ancient, []byte("{}\n"), 0o600)

	appWebLog("payments", appWebRead{At: december, Host: "new.example.com", Result: "ok", Credits: 1})

	aside := appWebLogMonthPath(path, november)
	if filepath.Base(aside) != "web-2026-11.jsonl" || !fileExists(aside) {
		t.Fatalf("November isn't set aside as %s", aside)
	}
	if data, _ := os.ReadFile(path); strings.Count(string(data), "\n") != 1 || !strings.Contains(string(data), "new.example.com") {
		t.Fatalf("this month's log:\n%s", data)
	}
	if fileExists(ancient) {
		t.Fatal("a month from over a year ago stayed")
	}
	if month := appWebReads("payments", appWebMonthStart(december)); len(month) != 1 || month[0].Host != "new.example.com" {
		t.Fatalf("the month: %+v", month)
	}
	week := appWebReads("payments", december.Add(-7*24*time.Hour))
	if len(week) != 3 || week[0].Host != "old.example.com" || week[2].Host != "new.example.com" {
		t.Fatalf("the last 7 days: %+v", week)
	}
	// A second line in the month sets nothing aside.
	appWebLog("payments", appWebRead{At: december.Add(time.Hour), Host: "new.example.com", Result: "ok"})
	if data, _ := os.ReadFile(path); strings.Count(string(data), "\n") != 2 {
		t.Fatalf("this month's log:\n%s", data)
	}
}
