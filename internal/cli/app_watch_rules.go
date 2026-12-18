package cli

// The team's watcher: its rules, run every minute in the team's broker on
// the heartbeat it makes (app_watch.go, app_watch_local.go): parts that
// are down, a team that restarts on its own, OOM kills, a disk filling up,
// snapshots that stopped, model spend that runs away or happens outside
// hi. Rules are plain code, no model; each opens one incident until it
// clears. Until hi 2.6.32 the org server ran them on heartbeats teams sent
// it.
//
// Spec: docs/specs/approved/hi_watch.md, and hi_app_ops.md (release 3).

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	watchNetworkLinesMax = 2000
	watchLineMax         = 1024
	watchKeep            = 7 * 24 * time.Hour
)

// apiHeartbeat is what a team sends every minute.
type apiHeartbeat struct {
	Team       string                  `json:"team"`
	At         time.Time               `json:"at"`
	Hi         string                  `json:"hi"`
	Production string                  `json:"production,omitempty"`
	Parts      map[string]apiWatchPart `json:"parts"`
	Restarts   int                     `json:"serve_restarts_24h"`
	Disk       apiWatchDisk            `json:"disk"`
	OOMKills   int                     `json:"oom_kills_24h"`
	Snapshot   apiWatchSnapshot        `json:"snapshot"`
	Incidents  int                     `json:"incidents_open"`
	Spend      float64                 `json:"spend_1h_usd"`
	// SpendBefore is the hour before the last's; SpendBy the last hour's
	// most costly sources, the most first.
	SpendBefore float64          `json:"spend_prev_1h_usd,omitempty"`
	SpendBy     []apiSpendSource `json:"spend_by,omitempty"`
	// Memory says what the app's memory has been given lately: Slack
	// channels added with their history, and what it has yet to read.
	Memory   string           `json:"memory_work,omitempty"`
	KeyUsage *float64         `json:"key_usage_1h_usd,omitempty"`
	Window   int              `json:"spend_window_minutes,omitempty"`
	Network  *apiWatchNetwork `json:"network,omitempty"`
	Stopping string           `json:"stopping,omitempty"` // "restart" or "down"
	// Stop is how the team is stopped (release 3), and Undeclared what
	// production's box has that its bill doesn't.
	Stop       apiWatchStop   `json:"stop"`
	Undeclared *apiUndeclared `json:"undeclared,omitempty"`
	// Bom is the digest of production's bill of materials, and BomVersion
	// the version it is of (app_bom.go); Ignored the advisories an owner
	// said don't apply.
	// Logs are the network logs besides the lead's: the app boxes'
	// lookups ("apps") and each member box's ("box:<name>"); Exempt the
	// hosts big uploads may go to, such as the snapshots' bucket.
	Logs       []apiWatchNetwork   `json:"logs,omitempty"`
	Exempt     []string            `json:"exempt,omitempty"`
	Bom        string              `json:"bom,omitempty"`
	BomVersion string              `json:"bom_version,omitempty"`
	Ignored    []appAdvisoryIgnore `json:"ignored,omitempty"`
	// Processes are the npm packages processes in production's box run
	// from: an advisory in a package only the build needs freezes the app
	// once one does (app_lockuse.go).
	Processes *apiWatchProcesses `json:"processes,omitempty"`
}

type apiWatchPart struct {
	State       string    `json:"state"` // "up", "down", "off"
	Detail      string    `json:"detail,omitempty"`
	LastEvent   time.Time `json:"last_event,omitzero"`
	Restarts1h  int       `json:"restarts_1h,omitempty"`
	Restarts24h int       `json:"restarts_24h,omitempty"`
}

type apiWatchDisk struct {
	Team       float64 `json:"team"`
	Containers float64 `json:"containers"`
	Inodes     float64 `json:"inodes"`
}

type apiWatchSnapshot struct {
	Last       time.Time `json:"last,omitzero"`
	Offsite    time.Time `json:"offsite,omitzero"`
	OffsiteSet bool      `json:"offsite_set,omitempty"`
}

// apiWatchNetwork is the team's network log from byte From to To.
type apiWatchNetwork struct {
	Log     string   `json:"log,omitempty"` // "" for the lead's
	From    int64    `json:"from"`
	To      int64    `json:"to"`
	Lines   []string `json:"lines"`
	Rotated bool     `json:"rotated,omitempty"`
}

// apiHeartbeatReply says how far the server has kept the network log, and
// the server's open incidents the team's channel should hear of.
type apiHeartbeatReply struct {
	NetworkKept int64              `json:"network_kept"`
	Tell        []apiWatchIncident `json:"tell,omitempty"`
	// NeedBom asks for the bill the heartbeat named; Advisories are what
	// matches production's; Report is a weekly report for the team's
	// channel, posted once by its ID (server_advisories.go).
	LogsKept   map[string]int64   `json:"logs_kept,omitempty"`
	Do         *apiWatchDo        `json:"do,omitempty"`
	Advisories []apiAdvisory      `json:"advisories,omitempty"`
	Counts     []apiAdvisoryCount `json:"advisory_counts,omitempty"`
	Report     *apiWatchReport    `json:"report,omitempty"`
}

type apiWatchIncident struct {
	ID     string `json:"id"`
	Rule   string `json:"rule"`
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
}

// ---------------------------------------------------------------------------
// state, in watch/ beside state.json

type watchConfig struct {
	// AutoFreeze is "off" to have every freeze wait for an owner.
	AutoFreeze string `json:"auto_freeze,omitempty"`
	// Patches is the app's Security patches setting (app_patch.go): "" or
	// "on" to have hi make, check, and release a patch for an exploited
	// advisory; "ask" for an owner's yes first; "off" for none.
	// PatchFirst is how long the freeze for such an advisory waits for its
	// patch with "on": "" is 60 minutes, "off" freezes at once.
	Patches    string `json:"patches,omitempty"`
	PatchFirst string `json:"patch_first,omitempty"`
}

type watchState struct {
	Teams     map[string]*watchApp      `json:"teams"`
	Incidents map[string]*watchIncident `json:"incidents"`
	Next      int                       `json:"next"`
	StopNext  int                       `json:"stop_next,omitempty"`
}

type watchApp struct {
	Team        string            `json:"team"`
	Device      string            `json:"device"`
	User        string            `json:"user"`
	Hostname    string            `json:"hostname"`
	First       time.Time         `json:"first"`
	Last        time.Time         `json:"last"`
	Beat        apiHeartbeat      `json:"beat"`
	Stopping    string            `json:"stopping,omitempty"`
	StoppingAt  time.Time         `json:"stopping_at,omitzero"`
	NetworkKept int64             `json:"network_kept"`
	Down        map[string]int    `json:"down,omitempty"`  // heartbeats in a row each part wasn't up
	Spend       []watchSample     `json:"spend,omitempty"` // one an hour, for the week's average
	Disk        []watchSample     `json:"disk,omitempty"`  // one a day, for the week's rate
	Open        map[string]string `json:"open,omitempty"`  // rule → incident
	// Production's bill, what matched it and when, and the weekly report.
	Bom        string          `json:"bom,omitempty"`
	BomVersion string          `json:"bom_version,omitempty"`
	Matched    time.Time       `json:"matched,omitzero"`
	MatchTried time.Time       `json:"match_tried,omitzero"`
	Advisories []apiAdvisory   `json:"-"` // in teams/<team>/advisories.json
	Reported   time.Time       `json:"reported,omitzero"`
	NoFixTold  map[string]bool `json:"no_fix_told,omitempty"`
	// OwnersNoticed is the owners' last weekly notice in the app's ops
	// channel, and OwnersListed the packages it listed.
	OwnersNoticed time.Time `json:"owners_noticed,omitzero"`
	OwnersListed  []string  `json:"owners_listed,omitempty"`
	// ImageTotals are each image's advisories at the last report.
	ImageTotals map[string]int  `json:"image_totals,omitempty"`
	Report      *apiWatchReport `json:"report,omitempty"`
	// The network rules' state: how far each log besides the lead's is
	// kept, when each rule last fired, the hosts production looked up and
	// those new this week, and what the team was asked to do.
	LogsKept      map[string]int64     `json:"logs_kept,omitempty"`
	NetSeen       map[string]time.Time `json:"net_seen,omitempty"`
	AppHosts      map[string]time.Time `json:"app_hosts,omitempty"`
	AppHostsSince time.Time            `json:"app_hosts_since,omitzero"`
	NewHosts      []string             `json:"new_hosts,omitempty"`
	NetReported   time.Time            `json:"net_reported,omitzero"`
	Want          *apiWatchDo          `json:"want,omitempty"`
	WantDone      bool                 `json:"want_done,omitempty"`
	// PatchFirst are the exploited advisories whose freeze waits for their
	// security patch, by rule: when the app freezes if it isn't out. And
	// AdvisoryFreeze is the freeze the watcher asked for an advisory,
	// which hi ends itself once production has the fix (app_patch_watch.go).
	PatchFirst     map[string]time.Time `json:"patch_first,omitempty"`
	AdvisoryFreeze *watchAdvisoryFreeze `json:"advisory_freeze,omitempty"`
}

type watchSample struct {
	At    time.Time `json:"at"`
	Value float64   `json:"value"`
	// Sent marks a connection's close, with the bytes it sent: the burst
	// rule counts connections by their opening only.
	Sent bool `json:"sent,omitempty"`
}

type watchIncident struct {
	ID      string    `json:"id"`
	Team    string    `json:"team"`
	Rule    string    `json:"rule"`
	Title   string    `json:"title"`
	Detail  string    `json:"detail,omitempty"`
	Opened  time.Time `json:"opened"`
	Closed  time.Time `json:"closed,omitzero"`
	Cleared string    `json:"cleared,omitempty"`
	Tell    bool      `json:"tell,omitempty"`
	Push    bool      `json:"push,omitempty"`
	SlackTS string    `json:"slack_ts,omitempty"`
}

type appWatcher struct {
	mu     sync.Mutex
	dir    string
	config watchConfig
	state  watchState
	// matchMu keeps one advisory match at a time; matching says one runs
	// for the teams that are due.
	net      map[string]*watchNet
	hosts    []string
	hostsAt  time.Time
	matchMu  sync.Mutex
	matching atomic.Bool
	feeds    *advisoryFeeds
}

// openAppWatcher opens a team's watcher, in its folder's watch/.
func openAppWatcher(appFolder string) *appWatcher {
	w := &appWatcher{dir: filepath.Join(appFolder, "watch")}
	w.feeds = &advisoryFeeds{dir: filepath.Join(w.dir, "feeds")}
	readJSONFile(filepath.Join(w.dir, "config.json"), &w.config)
	readJSONFile(filepath.Join(w.dir, "state.json"), &w.state)
	if w.state.Teams == nil {
		w.state.Teams = map[string]*watchApp{}
	}
	if w.state.Incidents == nil {
		w.state.Incidents = map[string]*watchIncident{}
	}
	for name, team := range w.state.Teams {
		readJSONFile(w.advisoriesPath(name), &team.Advisories)
		// A match that didn't end, such as one the server was stopped in,
		// is tried again now rather than in an hour.
		if team.Bom != "" && team.MatchTried.After(team.Matched) {
			team.MatchTried = time.Time{}
		}
	}
	return w
}

func (w *appWatcher) saveLocked() error {
	if err := os.MkdirAll(w.dir, 0o700); err != nil {
		return err
	}
	return writeJSONFile(filepath.Join(w.dir, "state.json"), w.state, 0o600)
}

// beatLocked keeps a heartbeat's logs, runs the rules on it, and answers:
// the server's for every team, and a team's own watcher for itself
// (app_watch_local.go).
func (w *appWatcher) beatLocked(team *watchApp, beat apiHeartbeat, now time.Time) (apiHeartbeatReply, []watchEvent, string, string) {
	network, logs := beat.Network, beat.Logs
	beat.Network, beat.Logs = nil, nil
	if beat.Stopping != "" {
		// A last word before a stop: kept, but the parts it describes are
		// the ones that are stopping.
		team.Stopping, team.StoppingAt, team.Last = beat.Stopping, now, now
	} else {
		team.Stopping, team.StoppingAt = "", time.Time{}
		team.Beat, team.Last = beat, now
	}
	var events []watchEvent
	if network != nil {
		events = append(events, w.keepLogLocked(team, *network, beat.Exempt, now)...)
	}
	for _, log := range logs {
		if log.Log != "" {
			events = append(events, w.keepLogLocked(team, log, beat.Exempt, now)...)
		}
	}
	reply := apiHeartbeatReply{NetworkKept: team.NetworkKept, LogsKept: team.LogsKept}
	confirmed, weekly := "", ""
	if beat.Stopping == "" {
		events = append(events, w.rulesLocked(team, now)...)
		quiet, text := w.networkQuietLocked(team, now)
		events, weekly = append(events, quiet...), text
		confirmed = w.stopConfirmedLocked(team, beat.Stop)
		// Production's bill, once the broker handed it over.
		if beat.Bom != "" && beat.Bom != team.Bom && fileExists(filepath.Join(w.dir, "teams", team.Team, "boms", strings.TrimPrefix(beat.Bom, "sha256:")+".cdx.json")) {
			team.Bom, team.BomVersion, team.Matched = beat.Bom, beat.BomVersion, time.Time{}
		}
		// What owners said doesn't apply takes effect at once.
		events = append(events, w.applyIgnoresLocked(team, now)...)
		reply.Advisories, reply.Counts = appFacingAdvisories(team.Advisories)
		reply.Report = team.Report
	}
	for _, id := range team.Open {
		if incident := w.state.Incidents[id]; incident != nil && incident.Tell {
			reply.Tell = append(reply.Tell, apiWatchIncident{ID: id, Rule: incident.Rule, Title: incident.Title, Detail: incident.Detail})
		}
	}
	sort.Slice(reply.Tell, func(i, j int) bool { return reply.Tell[i].ID < reply.Tell[j].ID })
	if team.Want != nil && !team.WantDone {
		do := *team.Want
		reply.Do = &do
	}
	return reply, events, confirmed, weekly
}

// applyIgnoresLocked marks the advisories an owner said don't apply, as
// long as the advisory hasn't changed since, and opens or closes their
// incidents.
func (w *appWatcher) applyIgnoresLocked(team *watchApp, now time.Time) []watchEvent {
	if len(team.Advisories) == 0 {
		return nil
	}
	for i := range team.Advisories {
		team.Advisories[i].Ignored = ""
		for _, ignore := range team.Beat.Ignored {
			if ignore.ID == team.Advisories[i].ID && ignore.Package == team.Advisories[i].Package && ignore.Modified == team.Advisories[i].Modified {
				team.Advisories[i].Ignored = firstNonEmpty(ignore.Because, "ignored")
			}
		}
	}
	return w.advisoryRulesLocked(team, now)
}

// ---------------------------------------------------------------------------
// rules

// watchEvent is an incident opened or closed, told outside the lock, or
// a note: news for the admin page's Activity, not the ops channel.
type watchEvent struct {
	incident watchIncident
	closed   bool
	note     string
	ops      string // for the app's ops channel, and its record
}

// watchSpendSource says who spent, how, and on which model: "production,
// on OpenRouter, anthropic/claude-opus-5.5".
func watchSpendSource(source apiSpendSource) string {
	who := source.Who
	if what := watchSpendWho[who]; what != "" {
		who += " (" + what + ")"
	}
	parts := []string{who}
	if via := map[string]string{"openrouter": "OpenRouter", "anthropic": "the Anthropic API", "openai": "the OpenAI API"}[source.Via]; via != "" {
		parts = append(parts, "on "+via)
	} else if source.Via != "" {
		parts = append(parts, "on "+source.Via)
	}
	if source.Model != "" {
		parts = append(parts, source.Model)
	}
	return strings.Join(parts, ", ")
}

// watchSpendWho says what the spenders whose names mislead are: the
// lead's agent read "memory" as the lead's own memory, when it is
// mostly the Slack channels the app records.
var watchSpendWho = map[string]string{
	"memory":       "the app's Hindsight: what it reads from the Slack channels the app records, and the lead's own memory",
	"slack-memory": "pictures, recordings and videos from the recorded Slack channels, written out for the memory",
	knowledgeSlot:  "the knowledge's page reader: each page of a PDF and each picture, written out before the memory stores it",
}

// ruleLocked opens the rule's incident when on and none is open, and
// closes it when off.
func (w *appWatcher) ruleLocked(team *watchApp, rule string, on bool, now time.Time, open func() watchIncident, cleared string) []watchEvent {
	if team.Open == nil {
		team.Open = map[string]string{}
	}
	id := team.Open[rule]
	switch {
	case on && id == "":
		incident := open()
		w.state.Next++
		incident.ID, incident.Team, incident.Rule, incident.Opened = fmt.Sprintf("w-%d", w.state.Next), team.Team, rule, now.UTC()
		w.state.Incidents[incident.ID] = &incident
		team.Open[rule] = incident.ID
		return []watchEvent{{incident: incident}}
	case !on && id != "":
		delete(team.Open, rule)
		incident := w.state.Incidents[id]
		if incident == nil {
			return nil
		}
		incident.Closed, incident.Cleared = now.UTC(), cleared
		return []watchEvent{{incident: *incident, closed: true}}
	}
	return nil
}

// rulesLocked runs the health rules on a team's last heartbeat.
func (w *appWatcher) rulesLocked(team *watchApp, now time.Time) []watchEvent {
	beat := team.Beat
	var events []watchEvent
	add := func(rule string, on bool, cleared string, open func() watchIncident) {
		events = append(events, w.ruleLocked(team, rule, on, now, open, cleared)...)
	}
	// Heartbeats came again.
	add("heartbeat", false, fmt.Sprintf("Heartbeats came again (serve_restarts_24h: %d).", beat.Restarts), nil)

	// Parts: down for 3 heartbeats in a row; the gateway for 10, since
	// Slack's own reconnects take minutes.
	if team.Down == nil {
		team.Down = map[string]int{}
	}
	names := make([]string, 0, len(beat.Parts))
	for name := range beat.Parts {
		names = append(names, name)
	}
	sort.Strings(names)
	for name := range team.Down {
		if _, ok := beat.Parts[name]; !ok {
			delete(team.Down, name)
		}
	}
	for _, name := range names {
		part := beat.Parts[name]
		// A frozen or paused team's parts are down on purpose.
		if part.State == "up" || part.State == "off" || beat.Stop.Frozen || beat.Stop.Paused {
			team.Down[name] = 0
		} else {
			team.Down[name]++
		}
		limit := 3
		if name == "gateway" {
			limit = 10
		}
		add("part:"+name, team.Down[name] >= limit, fmt.Sprintf("%s is up again.", name), func() watchIncident {
			return watchIncident{Title: fmt.Sprintf("%s's %s has been %s for %d minutes", team.Team, name, firstNonEmpty(part.State, "down"), team.Down[name]),
				Detail: part.Detail, Tell: name == "production" || name == "memory"}
		})
	}
	if production, ok := beat.Parts["production"]; ok {
		add("production-restarts", production.Restarts1h > 3, "Production has stopped restarting.", func() watchIncident {
			return watchIncident{Title: fmt.Sprintf("%s's production stopped %d times in the last hour", team.Team, production.Restarts1h), Tell: true}
		})
	}
	add("serve-restarts", beat.Restarts > 3, "The app has stopped restarting on its own.", func() watchIncident {
		return watchIncident{Title: fmt.Sprintf("%s restarted on its own %d times in a day", team.Team, beat.Restarts),
			Detail: "systemd starts hi app __serve again when it stops without being asked (a crash, a kill); updates and hi app up don't count. This many means it keeps stopping: journalctl --user -u hi-app-" + team.Team + " on the app's machine says why."}
	})
	add("oom", beat.OOMKills > 0, "No box was killed for memory in the last day.", func() watchIncident {
		return watchIncident{Title: fmt.Sprintf("A box of %s was killed for memory (%d in a day)", team.Team, beat.OOMKills), Tell: true}
	})

	// Disk: over 85%, or full within 3 days at the week's rate.
	if n := len(team.Disk); n == 0 || now.Sub(team.Disk[n-1].At) >= 24*time.Hour {
		team.Disk = append(team.Disk, watchSample{At: now, Value: beat.Disk.Team})
	}
	team.Disk = watchTrim(team.Disk, now)
	fullest := max(beat.Disk.Team, beat.Disk.Containers, beat.Disk.Inodes)
	days := watchDaysLeft(team.Disk, beat.Disk.Team, now)
	add("disk", fullest > 0.85 || days < 3, "The disk has room again.", func() watchIncident {
		title := fmt.Sprintf("%s's disk is %.0f%% full", team.Team, fullest*100)
		if days < 3 {
			title = fmt.Sprintf("%s's disk fills up in about %.1f days at this week's rate (%.0f%% now)", team.Team, days, beat.Disk.Team*100)
		}
		return watchIncident{Title: title, Detail: fmt.Sprintf("App folder %.0f%%, containers %.0f%%, inodes %.0f%%.", beat.Disk.Team*100, beat.Disk.Containers*100, beat.Disk.Inodes*100), Tell: true}
	})

	// Snapshots: one a day, and its copy offsite when set. A new team has a
	// day to take its first.
	old := func(at time.Time) bool { return now.Sub(firstNonZeroTime(at, team.First)) > 26*time.Hour }
	add("snapshot", old(beat.Snapshot.Last), "A snapshot was taken.", func() watchIncident {
		return watchIncident{Title: fmt.Sprintf("%s has taken no snapshot in over 26 hours", team.Team), Tell: true}
	})
	add("offsite", beat.Snapshot.OffsiteSet && old(beat.Snapshot.Offsite), "The snapshots were copied offsite.", func() watchIncident {
		return watchIncident{Title: fmt.Sprintf("%s's snapshots haven't been copied offsite in over 26 hours", team.Team), Tell: true}
	})

	// Spend: a loop shows as two hours in a row, each over $5 and three
	// times the week's hourly average, once there is a day of hours to
	// average. A run someone started, such as a batch of checks, spends
	// in one hour and ends on its own: no incident.
	if n := len(team.Spend); n == 0 || now.Sub(team.Spend[n-1].At) >= time.Hour {
		team.Spend = append(team.Spend, watchSample{At: now, Value: beat.Spend})
	}
	team.Spend = watchTrim(team.Spend, now)
	average, hours := watchAverage(team.Spend)
	high := func(spent float64) bool { return spent > 5 && spent > 3*average }
	add("spend", hours >= 24 && high(beat.Spend) && high(beat.SpendBefore), "Model spend is back to normal.", func() watchIncident {
		title := fmt.Sprintf("%s's model calls cost $%.2f in the last hour and $%.2f in the hour before, %.0f times the week's hourly average", team.Team, beat.Spend, beat.SpendBefore, beat.Spend/max(average, 0.01))
		if len(beat.SpendBy) > 0 {
			title += ": " + watchSpendSource(beat.SpendBy[0])
		}
		var lines []string
		for _, source := range beat.SpendBy {
			lines = append(lines, fmt.Sprintf("%s: $%.2f", watchSpendSource(source), source.USD))
		}
		detail := "Paid calls only: calls on a Claude or ChatGPT plan cost nothing here."
		if len(lines) > 0 {
			detail = "The last hour, the most first: " + strings.Join(lines, "; ") + ". " + detail
		}
		if beat.Memory != "" {
			detail += " The memory: " + beat.Memory
		}
		return watchIncident{Title: title, Detail: detail, Tell: true}
	})
	// The key spending more than hi's proxies counted: someone uses it
	// outside hi. Not told to the team: its lead may be what uses it.
	outside := 0.0
	if beat.KeyUsage != nil {
		outside = *beat.KeyUsage - beat.Spend
	}
	add("key", outside > 1, "The key spends no more than hi counts again.", func() watchIncident {
		return watchIncident{Title: fmt.Sprintf("%s's OpenRouter key spent $%.2f outside hi in the last %d minutes", team.Team, outside, beat.Window),
			Detail: fmt.Sprintf("OpenRouter counts $%.2f on the key; hi's proxies counted $%.2f. The key never enters a box, so spend hi didn't see was made elsewhere with it: rotate it at openrouter.ai and set the new one with hi app key %s openrouter.", *beat.KeyUsage, beat.Spend, team.Team)}
	})
	// What production's box has that its bill doesn't: the bill missed
	// it, or something installed it (the team looks once a week).
	undeclared := beat.Undeclared
	add("undeclared", undeclared != nil && undeclared.Count > 0, "Production's box has only what its bill says again.", func() watchIncident {
		return watchIncident{Title: fmt.Sprintf("%s's production box has %d packages its bill of materials doesn't list", team.Team, undeclared.Count),
			Detail: "Either the bill missed them or something installed them at run time: " + strings.Join(undeclared.Items, ", "), Tell: true}
	})
	// An ecosystem the bill can't see at all (no lockfile hi reads): one
	// finding, and no advisory is matched against those packages.
	add("uncovered", undeclared != nil && len(undeclared.Uncovered) > 0, "The bill of materials lists production's packages again.", func() watchIncident {
		var ecosystems []string
		for _, gap := range undeclared.Uncovered {
			ecosystems = append(ecosystems, strings.SplitN(gap, ":", 2)[0])
		}
		return watchIncident{Title: fmt.Sprintf("%s's bill of materials can't see its %s packages, so no advisory is checked against them", team.Team, strings.Join(ecosystems, " and ")),
			Detail: strings.Join(undeclared.Uncovered, "\n") + "\nThe fix is in the project: commit a lockfile hi reads, and install from it as it is (yarn install --immutable, npm ci, uv sync --frozen). Restarting production changes nothing.", Tell: true}
	})
	return events
}

func firstNonZeroTime(times ...time.Time) time.Time {
	for _, t := range times {
		if !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}

func watchTrim(samples []watchSample, now time.Time) []watchSample {
	for len(samples) > 0 && now.Sub(samples[0].At) > watchKeep {
		samples = samples[1:]
	}
	return samples
}

// watchAverage is the samples' average, but the last, and how many.
func watchAverage(samples []watchSample) (float64, int) {
	if len(samples) < 2 {
		return 0, 0
	}
	sum := 0.0
	for _, sample := range samples[:len(samples)-1] {
		sum += sample.Value
	}
	return sum / float64(len(samples)-1), len(samples) - 1
}

// watchDaysLeft is how many days until the disk is full at the rate since
// the oldest daily sample, or a large number when it isn't filling.
func watchDaysLeft(samples []watchSample, now float64, at time.Time) float64 {
	if len(samples) < 2 {
		return 1e9
	}
	days := at.Sub(samples[0].At).Hours() / 24
	rate := (now - samples[0].Value) / days
	if days < 1 || rate <= 0 {
		return 1e9
	}
	return (1 - now) / rate
}

// ---------------------------------------------------------------------------
// what the admins see
