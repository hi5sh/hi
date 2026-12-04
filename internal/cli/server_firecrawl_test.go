package cli

import (
	"bytes"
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

// The machine's defaults: an app without its own country or credits
// takes them, and is given a key without --country.
func TestServerFirecrawlDefaults(t *testing.T) {
	_, relay := appWebTest(t)
	vaultSharedGive("firecrawl", []string{"payments"}, false, "ana")
	var out bytes.Buffer
	if err := serverFirecrawlCommand([]string{"--country", "se", "--monthly-credits", "2,000", "--app-warn", "150"}, &out); err == nil {
		t.Fatal("a warning above 100%")
	}
	if err := serverFirecrawlCommand([]string{"--country", "se", "--monthly-credits", "2,000", "--app-warn", "50%", "--warn-credits", "5000", "--warn-left", "1000"}, &out); err != nil {
		t.Fatal(err)
	}
	if err := appKey([]string{"payments", "firecrawl", "--from", "shared/firecrawl"}, nil, io.Discard); err != nil {
		t.Fatal("the machine's country didn't do:", err)
	}
	config := mustLoadTeam(t, "payments")
	if config.webCountry() != "SE" || config.webMonthlyCredits() != 2000 || (config.Web != nil && config.Web.Country != "") {
		t.Fatal("the app took the machine's as its own:", config.Web)
	}
	appWebCommand([]string{"payments", "--country", "GB", "--monthly-credits", "300"}, io.Discard)
	if config := mustLoadTeam(t, "payments"); config.webCountry() != "GB" || config.webMonthlyCredits() != 300 {
		t.Fatal(config.Web)
	}
	appWebCommand([]string{"payments", "--country", "default", "--monthly-credits", "default"}, io.Discard)
	if config := mustLoadTeam(t, "payments"); config.webCountry() != "SE" || config.webMonthlyCredits() != 2000 {
		t.Fatal(config.Web)
	}
	// The app asks Firecrawl's credit-usage: it hears its own month.
	appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/1"}`)
	recorder := httptest.NewRecorder()
	relay.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, appFirecrawlPath+"/v2/team/credit-usage", nil))
	var usage struct {
		Data struct {
			Remaining int `json:"remainingCredits"`
			Plan      int `json:"planCredits"`
		} `json:"data"`
	}
	json.Unmarshal(recorder.Body.Bytes(), &usage)
	if recorder.Code != 200 || usage.Data.Remaining != 1999 || usage.Data.Plan != 2000 {
		t.Fatal(recorder.Code, recorder.Body.String())
	}
	if err := serverFirecrawlCommand([]string{"--country", "off", "--monthly-credits", "off", "--app-warn", "off", "--warn-credits", "off", "--warn-left", "off"}, &out); err != nil {
		t.Fatal(err)
	}
	if loadTeamsSettings().Firecrawl != nil {
		t.Fatal("all off kept the settings")
	}
}

// The app's ops channel hears at the warning and at 100%, once a month.
func TestAppWebTell(t *testing.T) {
	_, relay := appWebTest(t)
	vaultSharedGive("firecrawl", []string{"payments"}, false, "ana")
	appKey([]string{"payments", "firecrawl", "--from", "shared/firecrawl", "--country", "GB"}, nil, io.Discard)
	appWebCommand([]string{"payments", "--monthly-credits", "5"}, io.Discard)
	var said []string
	saved := appOpsSay
	t.Cleanup(func() { appOpsSay = saved })
	appOpsSay = func(config appConfig, text string) { said = append(said, text) }
	now := time.Now()
	for i := 0; i < 4; i++ {
		appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/`+string(rune('a'+i))+`"}`)
	}
	appWebTell("payments", now)
	appWebTell("payments", now)
	if len(said) != 1 || !strings.Contains(said[0], "spent 4 of its 5 Firecrawl credits") {
		t.Fatal(said)
	}
	appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/z"}`)
	appWebTell("payments", now)
	appWebTell("payments", now)
	if len(said) != 2 || !strings.Contains(said[1], "stop until next month") {
		t.Fatal(said)
	}
}

// The server's ops channel: all the apps past the month's warning, and a
// key low at Firecrawl, once until it is above again.
func TestCheckFirecrawl(t *testing.T) {
	_, relay := appWebTest(t)
	vaultSharedGive("firecrawl", []string{"payments"}, false, "ana")
	appKey([]string{"payments", "firecrawl", "--from", "shared/firecrawl", "--country", "GB"}, nil, io.Discard)
	left := 500
	asked := 0
	saved := firecrawlCreditUsage
	t.Cleanup(func() { firecrawlCreditUsage = saved })
	firecrawlCreditUsage = func(key string) firecrawlAccount {
		asked++
		if key != "fc-shared-1" {
			t.Errorf("asked with %q", key)
		}
		n, plan := left, 3000
		return firecrawlAccount{Remaining: &n, Plan: &plan, At: time.Now()}
	}
	if texts := checkFirecrawl(time.Now()); texts != nil {
		t.Fatal("warnings that are off:", texts)
	}
	serverFirecrawlCommand([]string{"--warn-credits", "2", "--warn-left", "1000"}, io.Discard)
	appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/1"}`)
	appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/2"}`)
	texts := checkFirecrawl(time.Now())
	if len(texts) != 2 || !strings.Contains(strings.Join(texts, "\n"), "used 2 Firecrawl credits") || !strings.Contains(strings.Join(texts, "\n"), "500 credits left") {
		t.Fatal(texts)
	}
	if texts := checkFirecrawl(time.Now()); len(texts) != 0 {
		t.Fatal("said twice:", texts)
	}
	// Above again, then low again: heard again.
	left = 2000
	writeFileAtomic(firecrawlAccountsPath(), []byte("{}"), 0o600)
	checkFirecrawl(time.Now())
	left = 10
	writeFileAtomic(firecrawlAccountsPath(), []byte("{}"), 0o600)
	if texts := checkFirecrawl(time.Now()); len(texts) != 1 || !strings.Contains(texts[0], "10 credits left") {
		t.Fatal(texts)
	}
	view := firecrawlViewOf(time.Now())
	if len(view.Keys) != 1 || view.Keys[0].Name != "firecrawl" || len(view.Keys[0].Used) != 1 || view.Total != 2 || view.Keys[0].Account.Remaining == nil {
		t.Fatalf("%+v", view)
	}
	var out bytes.Buffer
	serverFirecrawlCommand(nil, &out)
	if !strings.Contains(out.String(), "10 credits left at Firecrawl of 3,000") || !strings.Contains(out.String(), "payments") {
		t.Fatal(out.String())
	}
	if strings.Contains(out.String(), "fc-shared") {
		t.Fatal("the key in the view")
	}
}

// Firecrawl Local first: a read it serves costs nothing and is logged as
// local; a product comes from the page's structured data; a refusal, a
// page without a price, another country, or a format only the cloud
// makes goes to the cloud, as asked.
func TestAppFirecrawlLocalFirst(t *testing.T) {
	upstream, relay := appWebTest(t)
	vaultSharedGive("firecrawl", []string{"payments"}, false, "ana")
	appKey([]string{"payments", "firecrawl", "--from", "shared/firecrawl", "--country", "GB"}, nil, io.Discard)
	var asked []map[string]any
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := map[string]any{}
		json.NewDecoder(r.Body).Decode(&body)
		body["_auth"] = r.Header.Get("Authorization")
		asked = append(asked, body)
		url, _ := body["url"].(string)
		switch {
		case strings.Contains(url, "/refused"):
			io.WriteString(w, `{"success":true,"data":{"markdown":"Access denied","blocked":true,"metadata":{"statusCode":403}}}`)
		case strings.Contains(url, "/plain"):
			io.WriteString(w, `{"success":true,"data":{"markdown":"# No data","rawHtml":"<html></html>","metadata":{"statusCode":200}}}`)
		default:
			io.WriteString(w, `{"success":true,"data":{"markdown":"# Serum","rawHtml":"<script type=\"application/ld+json\">{\"@type\":\"Product\",\"name\":\"Serum\",\"offers\":{\"@type\":\"Offer\",\"price\":\"19.99\",\"priceCurrency\":\"GBP\"}}</script>","metadata":{"statusCode":200}}}`)
		}
	}))
	t.Cleanup(local.Close)
	savedURL := appWebLocalURL
	t.Cleanup(func() { appWebLocalURL = savedURL })
	appWebLocalURL = func() string { return local.URL }
	os.MkdirAll(filepath.Dir(appWebLocalTokenPath()), 0o700)
	writeFileAtomic(appWebLocalTokenPath(), []byte("local-token"), 0o600)
	// This machine reads as a visitor from SE only: GB goes to the cloud.
	serverFirecrawlCommand([]string{"--local-countries", "SE"}, io.Discard)
	appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/1","formats":["product"]}`)
	if len(asked) != 0 || len(upstream.requests) != 1 {
		t.Fatal("another country's read went local:", asked)
	}
	serverFirecrawlCommand([]string{"--local-countries", "SE,GB"}, io.Discard)
	code, answer := appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/2","formats":["product"]}`)
	data, _ := answer["data"].(map[string]any)
	product, _ := data["product"].(map[string]any)
	if code != 200 || product == nil || data["rawHtml"] != nil || len(upstream.requests) != 1 {
		t.Fatal(code, answer)
	}
	if variants, _ := product["variants"].([]any); len(variants) != 1 || variants[0].(map[string]any)["price"].(map[string]any)["amount"] != 19.99 {
		t.Fatal(product)
	}
	if asked[0]["_auth"] != "Bearer local-token" || asked[0]["location"] != nil || !strings.Contains(fmt.Sprint(asked[0]["formats"]), "rawHtml") {
		t.Fatal("what Local was asked:", asked[0])
	}
	// Refused locally, no price, or a format only the cloud makes: the cloud.
	appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/refused","formats":["markdown"]}`)
	appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/plain","formats":["product"]}`)
	appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/3","formats":[{"type":"json","schema":{}}]}`)
	if len(upstream.requests) != 4 {
		t.Fatal("cloud reads:", len(upstream.requests))
	}
	if location, _ := upstream.requests[1]["location"].(map[string]any); location["country"] != "GB" {
		t.Fatal("the cloud read lost the country:", upstream.requests[1])
	}
	// Markdown served locally; map too.
	appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/4"}`)
	appWebCall(t, relay, "/v2/map", `{"url":"https://shop.example.com/"}`)
	if len(upstream.requests) != 4 {
		t.Fatal("a local read went to the cloud")
	}
	reads := appWebReads("payments", time.Now().Add(-time.Hour))
	sources := map[string]int{}
	credits := 0
	for _, read := range reads {
		sources[read.Source]++
		if read.Source == "local" {
			credits += read.Credits
		}
	}
	if sources["local"] != 3 || sources["cloud"] != 4 || credits != 0 {
		t.Fatal(sources, credits)
	}
	var fallbacks []string
	for _, read := range reads {
		if read.Fallback != "" {
			fallbacks = append(fallbacks, read.Fallback)
		}
	}
	all := strings.Join(fallbacks, " | ")
	if !strings.Contains(all, "visitor from GB") || !strings.Contains(all, "refused this machine") || !strings.Contains(all, "no price") || !strings.Contains(all, "json format") {
		t.Fatal(all)
	}
	view := firecrawlViewOf(time.Now())
	if view.Apps[0].LocalReads != 3 {
		t.Fatalf("%+v", view.Apps)
	}
	// No list of formats is no formats, not a crash.
	if code, answer := appWebCall(t, relay, "/v2/scrape", `{"url":"https://shop.example.com/p/9","formats":null}`); code != 200 {
		t.Fatal("formats null:", code, answer)
	}
}
