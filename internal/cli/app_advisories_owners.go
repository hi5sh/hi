package cli

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

// The owners' weekly notice: the advisories in the app's own packages
// that aren't urgent (not known to be exploited, nor an incident) and
// have a fix, in the app's ops channel on Monday morning, for an owner to
// start with Start work. hi makes no patch for them on its own: a fix
// waits a week before it's listed, so a package version published by
// someone who took over its maintainer's account is likely found first.

// appOwnerNoticeDay and appOwnerNoticeHour are when the notice goes out,
// in the machine's time.
const (
	appOwnerNoticeDay  = time.Monday
	appOwnerNoticeHour = 8
	// appOwnerNoticeWait is how long an advisory is known before it's
	// listed.
	appOwnerNoticeWait = 7 * 24 * time.Hour
)

// appOwnerNoticeSince is the last time the notice was due: this week's
// Monday at 8, or last week's before then.
func appOwnerNoticeSince(now time.Time) time.Time {
	now = now.Local()
	days := (int(now.Weekday()) - int(appOwnerNoticeDay) + 7) % 7
	at := time.Date(now.Year(), now.Month(), now.Day()-days, appOwnerNoticeHour, 0, 0, 0, now.Location())
	if at.After(now) {
		at = at.AddDate(0, 0, -7)
	}
	return at
}

// appAdvisoryKnown is when the advisory was published, as well as hi can
// tell: OSV's date, or the last change to it, which is no earlier.
func appAdvisoryKnown(advisory apiAdvisory) (time.Time, bool) {
	for _, value := range []string{advisory.Published, advisory.Modified} {
		if at, err := time.Parse(time.RFC3339, value); err == nil {
			return at, true
		}
	}
	return time.Time{}, false
}

// appOwnerNotice is the week's notice for the app's owners, when one is
// due and has something to say; it marks the team as told. The first
// time, it only starts counting: the notice comes the next Monday.
func appOwnerNotice(team *watchApp, app, link string, now time.Time) string {
	since := appOwnerNoticeSince(now)
	if team.OwnersNoticed.IsZero() {
		team.OwnersNoticed = now
		return ""
	}
	if !team.OwnersNoticed.Before(since) {
		return ""
	}
	team.OwnersNoticed = now
	type group struct {
		pkg, version string
		ids, fixed   []string
		severity     string
		live         bool
		// to is the version in the package's line that fixes them all;
		// none when one has no such version.
		to   string
		noTo bool
	}
	groups := map[string]*group{}
	incidents, waiting := 0, 0
	for _, advisory := range team.Advisories {
		if advisory.Part != "app" {
			continue
		}
		switch advisory.tier() {
		case "incident", "kev":
			incidents++
			continue
		case "report":
		default:
			continue // ignored
		}
		if len(advisory.Fixed) == 0 {
			continue
		}
		if known, ok := appAdvisoryKnown(advisory); ok && now.Sub(known) < appOwnerNoticeWait {
			waiting++
			continue
		}
		key := advisory.Package + "@" + advisory.Version
		g := groups[key]
		if g == nil {
			g = &group{pkg: advisory.Package, version: advisory.Version}
			groups[key] = g
		}
		if !slices.Contains(g.ids, advisory.ID) {
			g.ids = append(g.ids, advisory.ID)
		}
		if target := appPatchTarget(advisory.Version, advisory.Fixed); target == "" {
			g.noTo = true
		} else if g.to == "" || appSemverCompare(target, g.to) > 0 {
			g.to = target
		}
		for _, fixed := range advisory.Fixed {
			if !slices.Contains(g.fixed, fixed) {
				g.fixed = append(g.fixed, fixed)
			}
		}
		if appSeverityRank(advisory.Severity) > appSeverityRank(g.severity) {
			g.severity = advisory.Severity
		}
		g.live = g.live || advisory.Use != "build"
	}
	listed := team.OwnersListed
	team.OwnersListed = nil
	if len(groups) == 0 {
		return ""
	}
	var list []*group
	for key, g := range groups {
		list = append(list, g)
		team.OwnersListed = append(team.OwnersListed, key)
	}
	sort.Strings(team.OwnersListed)
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i], list[j]
		switch {
		case a.live != b.live:
			return a.live
		case appSeverityRank(a.severity) != appSeverityRank(b.severity):
			return appSeverityRank(a.severity) > appSeverityRank(b.severity)
		}
		return a.pkg+a.version < b.pkg+b.version
	})
	var text strings.Builder
	fmt.Fprintf(&text, ":calendar: *%s: this week's security updates* — %d %s in the app with a fixed version, none urgent. "+
		"Owners: start the ones you want with Start work, in Incidents → Advisories on the dev page", app, len(list), map[bool]string{true: "package", false: "packages"}[len(list) == 1])
	if link != "" {
		fmt.Fprintf(&text, " (<%s|open it>)", link)
	}
	text.WriteString(": it files a task and an agent updates the package in dev, to go out with Publish like other work.\n")
	shown := list
	if len(shown) > 15 {
		shown = shown[:15]
	}
	for _, g := range shown {
		fix := strings.Join(g.fixed, ", ")
		if g.to != "" && !g.noTo {
			fix = g.to
		}
		where := "production runs it"
		if !g.live {
			where = "only the build uses it"
		}
		line := fmt.Sprintf("• *%s %s* → %s", g.pkg, g.version, fix)
		if g.severity != "" {
			line += " (" + strings.ToLower(g.severity) + ")"
		}
		line += ", " + where + ": " + strings.Join(g.ids, ", ")
		if !slices.Contains(listed, g.pkg+"@"+g.version) {
			line += " _(new)_"
		}
		text.WriteString(line + "\n")
	}
	if more := len(list) - len(shown); more > 0 {
		fmt.Fprintf(&text, "…and %d more on the dev page.\n", more)
	}
	if waiting > 0 {
		fmt.Fprintf(&text, "%d more %s fixes out less than a week: listed once they are a week old.\n", waiting, map[bool]string{true: "has", false: "have"}[waiting == 1])
	}
	if incidents > 0 {
		fmt.Fprintf(&text, "Urgent ones aren't here: they are incidents (%d).\n", incidents)
	}
	return strings.TrimSpace(text.String())
}

// appSeverityRank orders OSV's severities, the worst highest.
func appSeverityRank(severity string) int {
	return map[string]int{"low": 1, "moderate": 2, "medium": 2, "high": 3, "critical": 4}[strings.ToLower(severity)]
}
