package cli

import (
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
