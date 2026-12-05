package cli

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The audit log is a year's: the first line of a new year sets the old
// year's file aside, where it stays, and a look back still finds it.
func TestAuditLogIsSetAsideByYear(t *testing.T) {
	dir := t.TempDir()
	december := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	january := time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)
	previous := computeNow
	computeNow = func() time.Time { return january.Add(time.Hour) }
	t.Cleanup(func() { computeNow = previous })
	auditAppend(dir, auditEntry{Time: december, Actor: "ana", Action: "approved", Subject: "r-1"})
	auditAppend(dir, auditEntry{Time: december.Add(time.Hour), Actor: "server", Action: "stopped", Subject: "job", Detail: "its limit"})
	auditAppend(dir, auditEntry{Time: january, Actor: "bob", Action: "asked", Subject: "r-2"})
	auditAppend(dir, auditEntry{Time: january.Add(time.Minute), Actor: "bob", Action: "cancelled", Subject: "r-2"})

	old, _ := os.ReadFile(filepath.Join(dir, "audit-2026.jsonl"))
	now, _ := os.ReadFile(filepath.Join(dir, "audit.jsonl"))
	if strings.Count(string(old), "\n") != 2 || strings.Count(string(now), "\n") != 2 || !strings.Contains(string(now), "r-2") {
		t.Fatalf("2026:\n%s\nnow:\n%s", old, now)
	}
	if all := auditRead(dir, time.Time{}); len(all) != 4 || all[0].Subject != "r-1" || all[3].Action != "cancelled" {
		t.Fatalf("this year and the one before: %+v", all)
	}
	if week := auditRead(dir, january.Add(-4*24*time.Hour)); len(week) != 4 {
		t.Fatalf("a week back, over the new year: %+v", week)
	}
	if recent := auditRead(dir, january); len(recent) != 2 {
		t.Fatalf("since the new year: %+v", recent)
	}
	if line := auditLine(auditEntry{Actor: "server", Action: "stopped", Subject: "job", Detail: "its limit"}); line != "server stopped job: its limit" {
		t.Fatal(line)
	}
	// No other place opens the file.
	files, _ := filepath.Glob("*.go")
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") || file == "audit_log.go" {
			continue
		}
		if data, _ := os.ReadFile(file); strings.Contains(string(data), `"audit.jsonl"`) {
			t.Errorf("%s names audit.jsonl itself: use auditAppend and auditRead", file)
		}
	}
}

// A command a device opened on an instance and never closed is shown
// for a day, and what was open on an instance that is gone is forgotten.
func TestLiveDoingGoesStale(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	previous := computeNow
	computeNow = func() time.Time { return now }
	t.Cleanup(func() { computeNow = previous })
	feed := &liveFeed{}
	feed.setDoing("job", "ssh", true)
	feed.setDoing("old", "ssh", true)
	if got := feed.doingFor("job"); len(got) != 1 || got[0] != "ssh" {
		t.Fatal(got)
	}
	feed.keepDoing(map[string]bool{"job": true})
	if len(feed.doing) != 1 || len(feed.doingFor("old")) != 0 {
		t.Fatalf("an instance that is gone: %v", feed.doing)
	}
	now = now.Add(25 * time.Hour)
	if got := feed.doingFor("job"); len(got) != 0 {
		t.Fatalf("after a day: %v", got)
	}
}

// The month's AI usage is read again only when its file changed.
func TestAIUsageOfTheMonthIsReadOnce(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	line := func(user string) string {
		return `{"time":"2026-12-04T09:00:00Z","user":"` + user + `","model":"m","prompt_tokens":1,"completion_tokens":1,"cost":0.5}` + "\n"
	}
	path := filepath.Join(dir, "ai_usage.jsonl")
	os.WriteFile(path, []byte(line("ana")), 0o600)
	if rows := readAIUsageThisMonth(dir, now); len(rows) != 1 || rows[0].Cost != 0.5 {
		t.Fatalf("%+v", rows)
	}
	file, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	file.WriteString(line("ana") + line("bob"))
	file.Close()
	if rows := readAIUsageThisMonth(dir, now); len(rows) != 2 || rows[0].User != "ana" || rows[0].Cost != 1 {
		t.Fatalf("after two more lines: %+v", rows)
	}
	if rows := readAIUsageThisMonth(dir, now.AddDate(0, 1, 0)); len(rows) != 0 {
		t.Fatalf("the next month: %+v", rows)
	}
}

// The usage log is set aside when its month is over, and a report that
// reaches into earlier months reads them: the one file grew for ever, and
// the live view read all of it.
func TestAIUsageGoesAsideByMonth(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ai_usage.jsonl")
	line := func(day, user string) string {
		return `{"time":"` + day + `T09:00:00Z","user":"` + user + `","model":"m","prompt_tokens":1,"completion_tokens":1,"cost":0.5}` + "\n"
	}
	// A file from before: two months in one, last written in November.
	os.WriteFile(path, []byte(line("2026-10-20", "ana")+line("2026-11-20", "ana")), 0o600)
	november := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	os.Chtimes(path, november, november)
	december := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	appWebLogRotate(path, december)
	if !fileExists(filepath.Join(dir, "ai_usage-2026-11.jsonl")) || fileExists(path) {
		t.Fatal("November's file didn't go aside")
	}
	os.WriteFile(path, []byte(line("2026-12-04", "bob")), 0o600)
	if rows := readAIUsageThisMonth(dir, december); len(rows) != 1 || rows[0].User != "bob" {
		t.Fatalf("this month: %+v", rows)
	}
	all := readAIUsage(dir, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), december.AddDate(0, 1, 0))
	if len(all) != 2 || all[0].User != "ana" || all[0].Cost != 1 || all[1].User != "bob" {
		t.Fatalf("October to December: %+v", all)
	}
	if rows := readAIUsage(dir, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); len(rows) != 1 || rows[0].Cost != 0.5 {
		t.Fatalf("November: %+v", rows)
	}
}

// A request too large for the proxy to change goes on whole, as it came:
// its end was cut off.
func TestProxyPassesALargeBodyOnWhole(t *testing.T) {
	saved := boxRewriteBodyMax
	boxRewriteBodyMax = 1000
	t.Cleanup(func() { boxRewriteBodyMax = saved })
	large := `{"model":"m","messages":"` + strings.Repeat("x", 5000) + `"}`
	request := httptest.NewRequest(http.MethodPost, "http://hi/api/v1/chat/completions", strings.NewReader(large))
	openRouterAskCost(request)
	if got, _ := io.ReadAll(request.Body); string(got) != large || request.ContentLength != int64(len(large)) {
		t.Fatalf("%d bytes of %d went on (Content-Length %d)", len(got), len(large), request.ContentLength)
	}
	small := `{"model":"m"}`
	request = httptest.NewRequest(http.MethodPost, "http://hi/api/v1/chat/completions", strings.NewReader(small))
	openRouterAskCost(request)
	if got, _ := io.ReadAll(request.Body); !strings.Contains(string(got), `"usage":{"include":true}`) || request.ContentLength != int64(len(got)) {
		t.Fatalf("a small one: %s", got)
	}
}

// The server's Slack connection is set while handlers read it (the
// vault opening late, a setup from the admin page): under the race
// detector, a read during a set is no race.
func TestServerSlackBridgeIsSetWhileRead(t *testing.T) {
	server := &orgServer{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			server.setBridge(&slackBridge{})
		}
	}()
	for i := 0; i < 200; i++ {
		if bridge := server.bridge(); bridge != nil {
			_ = bridge.router
		}
	}
	<-done
	if server.bridge() == nil {
		t.Fatal("no bridge after it was set")
	}
}

// A caller in a box can't have the key the proxy puts in taken out
// again by naming its header in Connection, and the service isn't told
// the box's address.
func TestInjectedKeyStaysWhateverTheCallerSends(t *testing.T) {
	var key, forwarded, host string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, forwarded, host = r.Header.Get("X-Goog-Api-Key"), r.Header.Get("X-Forwarded-For"), r.Host
	}))
	defer upstream.Close()
	keyFile := filepath.Join(t.TempDir(), "key")
	os.WriteFile(keyFile, []byte("real-key\n"), 0o600)
	var logged bytes.Buffer
	injector := httptest.NewServer(newBoxGeminiInjector(keyFile, upstream.URL, &boxNetworkLog{file: &logged}))
	defer injector.Close()
	request, _ := http.NewRequest(http.MethodPost, injector.URL+"/v1beta/models/x:generateContent?alt=sse", strings.NewReader("{}"))
	request.Header.Set("Connection", "X-Goog-Api-Key")
	request.Header.Set("X-Goog-Api-Key", "the-box's-own")
	request.Header.Set("X-Forwarded-For", "10.9.9.9")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if key != "real-key" {
		t.Fatalf("the service got the key %q", key)
	}
	if forwarded != "" {
		t.Fatalf("the service was told the caller's address: %q", forwarded)
	}
	if host != strings.TrimPrefix(upstream.URL, "http://") {
		t.Fatalf("the service was asked as %q", host)
	}
}
