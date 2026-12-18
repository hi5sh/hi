package cli

import (
	"strings"
	"testing"
	"time"
)

func TestAppOwnerNoticeSince(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for now, want := range map[string]string{
		"2026-12-21 08:00": "2026-12-21 08:00", // Monday at 8
		"2026-12-21 07:59": "2026-12-14 08:00", // Monday before 8: last week's
		"2026-12-18 19:00": "2026-12-14 08:00", // Friday
		"2026-12-20 23:00": "2026-12-14 08:00", // Sunday
	} {
		if got := appOwnerNoticeSince(at(now)); !got.Equal(at(want)) {
			t.Errorf("%s: %s, want %s", now, got, want)
		}
	}
}

// Monday's notice lists the advisories with a fix, not urgent, a week
// old: production's packages first, new ones marked; nothing twice a
// week, nothing the first time, nothing when there is nothing.
func TestAppOwnerNotice(t *testing.T) {
	monday := appOwnerNoticeSince(time.Now()).Add(time.Hour)
	old := monday.Add(-30 * 24 * time.Hour).UTC().Format(time.RFC3339)
	fresh := monday.Add(-2 * 24 * time.Hour).UTC().Format(time.RFC3339)
	team := &watchApp{Advisories: []apiAdvisory{
		{ID: "GHSA-build", Package: "esbuild", Version: "0.25.0", Part: "app", Severity: "high", Fixed: []string{"0.25.1"}, Use: "build", Modified: old},
		{ID: "GHSA-live", Package: "express", Version: "5.1.0", Part: "app", Severity: "moderate", Fixed: []string{"5.1.1"}, Use: "live", Published: old, Modified: fresh},
		{ID: "GHSA-live2", Package: "express", Version: "5.1.0", Part: "app", Severity: "high", Fixed: []string{"5.1.2"}, Use: "live", Modified: old},
		{ID: "GHSA-fresh", Package: "qs", Version: "6.16.0", Part: "app", Severity: "moderate", Fixed: []string{"6.16.1"}, Modified: fresh},
		{ID: "GHSA-crit", Package: "axios", Version: "1.9.0", Part: "app", Severity: "critical", Fixed: []string{"1.9.1"}, Modified: old},
		{ID: "GHSA-kev", Package: "vite", Version: "8.3.4", Part: "app", KEV: true, Fixed: []string{"8.3.7"}, Modified: old},
		{ID: "GHSA-nofix", Package: "lodash", Version: "4.17.21", Part: "app", Modified: old},
		{ID: "GHSA-ign", Package: "semver", Version: "6.3.1", Part: "app", Fixed: []string{"6.3.2"}, Ignored: "only tests", Modified: old},
		{ID: "GHSA-img", Package: "openssl", Version: "3.0.1", Part: "image:base", Fixed: []string{"3.0.2"}, Modified: old},
	}}
	if text := appOwnerNotice(team, "payments", "https://dev.example/#advisories", monday); text != "" || team.OwnersNoticed.IsZero() {
		t.Fatalf("the first time: %q", text)
	}
	team.OwnersNoticed = monday.Add(-7 * 24 * time.Hour)
	text := appOwnerNotice(team, "payments", "https://dev.example/#advisories", monday)
	for _, want := range []string{
		"*payments: this week's security updates* — 2 packages",
		"Start work, in Incidents → Advisories on the dev page (<https://dev.example/#advisories|open it>)",
		"• *express 5.1.0* → 5.1.2 (high), production runs it: GHSA-live, GHSA-live2 _(new)_",
		"• *esbuild 0.25.0* → 0.25.1 (high), only the build uses it: GHSA-build _(new)_",
		"1 more has fixes out less than a week",
		"they are incidents (2)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	if strings.Index(text, "express") > strings.Index(text, "esbuild") {
		t.Errorf("production's first:\n%s", text)
	}
	for _, not := range []string{"lodash", "semver", "openssl", "qs 6.16.0", "axios", "vite"} {
		if strings.Contains(text, not) {
			t.Errorf("%s listed:\n%s", not, text)
		}
	}
	// Not twice in a week.
	if again := appOwnerNotice(team, "payments", "", monday.Add(time.Hour)); again != "" {
		t.Fatal(again)
	}
	// Next week: the same ones aren't new.
	next := appOwnerNotice(team, "payments", "", monday.Add(7*24*time.Hour))
	// …but qs, a week old now, is.
	if next == "" || strings.Contains(next, "GHSA-live2 _(new)_") || !strings.Contains(next, "GHSA-fresh _(new)_") {
		t.Fatal(next)
	}
	// Nothing to list: no notice.
	team.Advisories = team.Advisories[6:8] // no fix, and ignored
	if none := appOwnerNotice(team, "payments", "", monday.Add(14*24*time.Hour)); none != "" {
		t.Fatal(none)
	}
}

// The notice goes to the app's ops channel, and its record.
func TestAppOwnerNoticePosted(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	channel := &fakeAppChannel{}
	b.channel = channel
	state := appWatchState{}
	b.tellLocal(&state, []watchEvent{{ops: ":calendar: *payments: this week's security updates*"}})
	if calls := strings.Join(channel.calls, "\n"); !strings.Contains(calls, "this week's security updates") {
		t.Fatal(calls)
	}
}
