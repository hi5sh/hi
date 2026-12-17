package cli

// hi watch, on the team's machine: every minute __serve makes a heartbeat,
// with each part's state, the disk, OOM kills, the last snapshot, what
// model calls cost through hi and what OpenRouter counts on the key, and
// the network logs from where the watcher left off, and its own watcher
// runs the rules on it (app_watch_local.go). Until hi 2.6.32 it went to
// the team's org server, which watched from outside.
//
// Spec: docs/specs/approved/hi_watch.md, and hi_app_ops.md (release 3).

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	appWatchEvery = time.Minute
	// appWatchCatchUp is how soon the next heartbeat goes while more of
	// the network log waits than one carries.
	appWatchCatchUp = 5 * time.Second
	appWatchWindow  = time.Hour
)

func appWatchStatePath(team string) string { return filepath.Join(appDir(team), "run", "watch.json") }
func appServeStartsPath(team string) string {
	return filepath.Join(appDir(team), "run", "serve-starts.log")
}
func appNetworkLogPath(team string) string {
	return filepath.Join(appDir(team), "run", "proxy", "network.log")
}

// appWatchState is run/watch.json.
type appWatchState struct {
	Server  string    `json:"server,omitempty"`
	Sent    time.Time `json:"sent,omitzero"`
	Error   string    `json:"error,omitempty"`
	ErrorAt time.Time `json:"error_at,omitzero"`
	Kept    int64     `json:"network_kept"`
	// Told maps the server's incidents to the ones opened here.
	Told map[string]string `json:"told,omitempty"`
	// KeyUsage is what OpenRouter counted on the key, sampled each
	// heartbeat, for the last two hours.
	KeyUsage []watchSample `json:"key_usage,omitempty"`
	// OOM is each box's oom_kill count when last read, and Kills the kills
	// of the last day.
	OOM   map[string]int `json:"oom,omitempty"`
	Kills []time.Time    `json:"kills,omitempty"`
	// Advisories are what the server last matched against production's
	// bill, and Reported the last weekly report posted.
	Advisories     []apiAdvisory      `json:"advisories,omitempty"`
	AdvisoryCounts []apiAdvisoryCount `json:"advisory_counts,omitempty"`
	AdvisoriesAt   time.Time          `json:"advisories_at,omitzero"`
	Reported       string             `json:"reported,omitempty"`
	// Undeclared is the weekly look at production's box against its bill.
	Undeclared *apiUndeclared `json:"undeclared,omitempty"`
	// LogsKept is how far the server has each log besides the lead's.
	LogsKept map[string]int64 `json:"logs_kept,omitempty"`
	// Processes is the last list of what production's box runs from,
	// and ProcessesTried when hi last looked (app_lockuse.go).
	Processes      *apiWatchProcesses `json:"processes,omitempty"`
	ProcessesTried time.Time          `json:"processes_tried,omitzero"`
}

var appWatchStateMu sync.Mutex

func loadAppWatchState(team string) appWatchState {
	var state appWatchState
	readJSONFile(appWatchStatePath(team), &state)
	return state
}

func saveAppWatchState(team string, state appWatchState) error {
	if err := os.MkdirAll(filepath.Dir(appWatchStatePath(team)), 0o700); err != nil {
		return err
	}
	return writeJSONFile(appWatchStatePath(team), state, 0o600)
}

// appServeStoppedPath marks a stop __serve was asked for: systemd's
// SIGTERM, for an update, hi app up, or hi app down.
func appServeStoppedPath(team string) string {
	return filepath.Join(appDir(team), "run", "serve-stopped")
}

// appNoteServeStop marks the stop as planned, for the next start.
func appNoteServeStop(team string) {
	writeFileAtomic(appServeStoppedPath(team), []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600)
}

// appNoteServeStart notes a start of __serve that nobody asked for: one
// after a crash, a kill, or a machine that lost its power, when the last
// stop left no mark. Only those count as restarts; a team's first start,
// and the starts of the days before hi 2.6.33, whose lines say neither,
// don't.
func appNoteServeStart(team string) {
	path := appServeStartsPath(team)
	planned := fileExists(appServeStoppedPath(team)) || !fileExists(path)
	os.Remove(appServeStoppedPath(team))
	var kept []string
	for _, line := range boxReadLines(path, 200) {
		_, at, _ := strings.Cut(line, " ")
		if when, err := time.Parse(time.RFC3339, at); err == nil && time.Since(when) < 7*24*time.Hour {
			kept = append(kept, line)
		}
	}
	kind := "unplanned"
	if planned {
		kind = "planned"
	}
	kept = append(kept, kind+" "+time.Now().UTC().Format(time.RFC3339))
	writeFileAtomic(path, []byte(strings.Join(kept, "\n")+"\n"), 0o600)
}

// appUnplannedStarts counts the starts nobody asked for since from.
func appUnplannedStarts(team string, from time.Time) int {
	count := 0
	for _, line := range boxReadLines(appServeStartsPath(team), 200) {
		at, ok := strings.CutPrefix(line, "unplanned ")
		if when, err := time.Parse(time.RFC3339, at); ok && err == nil && when.After(from) {
			count++
		}
	}
	return count
}

// apiSpendSource is who spent how much, on what: a call line's who, via,
// and model, or where an older spend line was written.
type apiSpendSource struct {
	Who   string  `json:"who"`
	Via   string  `json:"via,omitempty"`
	Model string  `json:"model,omitempty"`
	USD   float64 `json:"usd"`
}

// appSpendBetween adds up what model calls cost through hi from from to
// to, and by whom, the most first. Calls a Claude or ChatGPT plan paid
// cost nothing here.
func appSpendBetween(team string, from, to time.Time) (float64, []apiSpendSource) {
	total := 0.0
	by := map[apiSpendSource]float64{}
	// marker is the second field a line must have: the network log has
	// every decision, and its spend lines say "spend". who is a spend
	// line's: the file says whose it is.
	add := func(path, marker, who string) {
		file, err := os.Open(path)
		if err != nil {
			return
		}
		defer file.Close()
		// The network log only grows; its last few megabytes cover an hour.
		if info, err := file.Stat(); err == nil && info.Size() > 8<<20 {
			file.Seek(info.Size()-8<<20, io.SeekStart)
		}
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 64<<10), 1<<20)
		for scanner.Scan() {
			fields := strings.Fields(scanner.Text())
			if len(fields) < 3 || marker != "" && fields[1] != marker && fields[1] != "call" {
				continue
			}
			at, err := time.Parse(time.RFC3339, fields[0])
			if err != nil || at.Before(from) || !at.Before(to) {
				continue
			}
			if fields[1] == "call" {
				// A call line: what it cost is in its JSON (model_calls.go).
				if _, call, ok := parseCallLine(scanner.Text(), who); ok && call.USD > 0 {
					total += call.USD
					by[apiSpendSource{Who: firstNonEmpty(call.Who, who), Via: call.Via, Model: call.Model}] += call.USD
				}
				continue
			}
			if cost, err := strconv.ParseFloat(fields[2], 64); err == nil && cost > 0 {
				total += cost
				by[apiSpendSource{Who: who}] += cost
			}
		}
	}
	now := time.Now().UTC()
	add(appCallsLogPath(team, now), "call", "the app")
	if from.Month() != now.Month() {
		add(appCallsLogPath(team, from), "call", "the app")
	}
	add(appNetworkLogPath(team), "spend", "lead")
	// Members' calls that fell back to OpenRouter (box_fallback.go).
	if entries, err := os.ReadDir(appEventsDir(team)); err == nil {
		for _, entry := range entries {
			add(filepath.Join(appEventsDir(team), entry.Name()), "spend", strings.TrimSuffix(entry.Name(), ".log"))
		}
	}
	sources := make([]apiSpendSource, 0, len(by))
	for source, usd := range by {
		source.USD = usd
		sources = append(sources, source)
	}
	sort.Slice(sources, func(i, j int) bool {
		if sources[i].USD != sources[j].USD {
			return sources[i].USD > sources[j].USD
		}
		return sources[i].Who+sources[i].Via+sources[i].Model < sources[j].Who+sources[j].Via+sources[j].Model
	})
	return total, sources
}

// appReadNetwork reads the network log's whole lines from offset from, at
// most max of them, and where they end. A log shorter than from was
// rotated, and starts again from 0.
func appReadNetwork(path string, from int64, max int) (apiWatchNetwork, bool) {
	network := apiWatchNetwork{From: from, To: from, Lines: []string{}}
	file, err := os.Open(path)
	if err != nil {
		return network, false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return network, false
	}
	if info.Size() < from {
		network.From, network.To, network.Rotated, from = 0, 0, true, 0
	}
	if _, err := file.Seek(from, io.SeekStart); err != nil {
		return network, false
	}
	reader := bufio.NewReaderSize(file, 64<<10)
	for len(network.Lines) < max {
		line, err := reader.ReadString('\n')
		if err != nil {
			break // a line not finished yet waits for the next heartbeat
		}
		network.To += int64(len(line))
		network.Lines = append(network.Lines, strings.TrimSuffix(line, "\n"))
	}
	more := network.To < info.Size()
	return network, more
}

// ---------------------------------------------------------------------------
// what the heartbeat says

// appWatchProbe reads the machine; tests replace it.
type appWatchProbe struct {
	state    func(container string) string // "running", "exited", or "" when there is none
	statfs   func(path string) (used, inodes float64, err error)
	graph    func() string
	oom      func(team string) map[string]int
	keyUsage func(team string) (float64, bool)
	// processes lists a box's processes; nil where hi can't.
	processes func(container string) ([]appBoxProcess, error)
}

var appWatchMachine = appWatchProbe{
	state: func(container string) string {
		out, err := (&appBroker{}).engineOutput("inspect", "-f", "{{.State.Status}}", container)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(out)
	},
	statfs: appStatfs,
	graph: func() string {
		out, _ := (&appBroker{}).engineOutput("info", "--format", "{{.Store.GraphRoot}}")
		return strings.TrimSpace(out)
	},
	oom:       appOOMCounts,
	keyUsage:  appKeyUsage,
	processes: appBoxProcesses,
}

func appStatfs(path string) (float64, float64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, 0, err
	}
	used, inodes := 0.0, 0.0
	if stat.Blocks > 0 {
		used = 1 - float64(stat.Bavail)/float64(stat.Blocks)
	}
	if stat.Files > 0 {
		inodes = 1 - float64(stat.Ffree)/float64(stat.Files)
	}
	return used, inodes, nil
}

// appOOMCounts is each of the team's running boxes' oom_kill count, from
// its cgroup's memory.events.
func appOOMCounts(team string) map[string]int {
	counts := map[string]int{}
	b := &appBroker{}
	out, err := b.engineOutput("ps", "--format", "{{.Names}}", "--filter", "name=hi-box-app-"+team)
	if err != nil {
		return counts
	}
	for _, name := range appContainers(team, strings.Fields(out), false) { // the filter is a substring
		path, err := b.engineOutput("inspect", "-f", "{{.State.CgroupPath}}", name)
		if err != nil || strings.TrimSpace(path) == "" {
			continue
		}
		data, err := os.ReadFile(filepath.Join("/sys/fs/cgroup", strings.TrimSpace(path), "memory.events"))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			if value, ok := strings.CutPrefix(line, "oom_kill "); ok {
				counts[name], _ = strconv.Atoi(value)
			}
		}
	}
	return counts
}

// appKeyUsage is what OpenRouter has counted on the team's own key, in
// dollars, all time. A team on this machine's key shares it with whatever
// else uses that key, so it has none of its own to compare.
func appKeyUsage(team string) (float64, bool) {
	secrets, err := loadAppSecrets(team)
	if config, _ := loadApp(team); err != nil || secrets.OpenRouterAPIKey == "" || config.OpenRouterFrom != "" {
		return 0, false
	}
	request, _ := http.NewRequest("GET", appOpenRouterUpstream+"/api/v1/key", nil)
	request.Header.Set("Authorization", "Bearer "+secrets.OpenRouterAPIKey)
	response, err := (&http.Client{Timeout: 20 * time.Second}).Do(request)
	if err != nil {
		return 0, false
	}
	defer response.Body.Close()
	var answer struct {
		Data struct {
			Usage *float64 `json:"usage"`
		} `json:"data"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&answer) != nil || answer.Data.Usage == nil {
		return 0, false
	}
	return *answer.Data.Usage, true
}

// heartbeat is what the team says now. It updates the watch state's
// samples (key usage, OOM kills), which the caller saves.
func (b *appBroker) heartbeat(state *appWatchState, probe appWatchProbe, now time.Time) apiHeartbeat {
	beat := apiHeartbeat{Team: b.team, At: now.UTC(), Hi: version, Parts: map[string]apiWatchPart{}}
	if versions, err := loadAppVersions(b.team); err == nil && versions.Production > 0 {
		beat.Production = fmt.Sprintf("v%d", versions.Production)
	}
	part := func(container string) apiWatchPart {
		switch probe.state(container) {
		case "running":
			return apiWatchPart{State: "up"}
		case "":
			return apiWatchPart{State: "down", Detail: "no box"}
		default:
			return apiWatchPart{State: "down", Detail: "its box isn't running"}
		}
	}
	beat.Parts["broker"] = apiWatchPart{State: "up"}
	beat.Parts["lead"] = part("hi-box-app-" + b.team)
	beat.Parts["proxy"] = part("hi-box-app-" + b.team + "-proxy")
	beat.Parts["gateway"] = appGatewayPart(b.team, now)
	if memory := probe.state(appMemoryContainer(b.team)); memory == "" {
		beat.Parts["memory"] = apiWatchPart{State: "off"}
	} else {
		beat.Parts["memory"] = part(appMemoryContainer(b.team))
	}
	if slot, ok := loadAppSlot(b.team, appSlotProduction); ok {
		production := part(slot.Container)
		if production.State == "up" {
			jobs := loadAppJobsState(b.team)
			if !jobs.Silent.IsZero() && now.Sub(jobs.Silent) >= appBoxSilentAfter {
				production = apiWatchPart{State: "down", Detail: "its box runs but hasn't answered since " + jobs.Silent.UTC().Format("15:04 UTC")}
			}
		}
		for _, incident := range loadAppIncidents(b.team) {
			if incident.Kind == "app" && strings.HasPrefix(incident.Title, "Production's app stopped") {
				if now.Sub(incident.Opened) < time.Hour {
					production.Restarts1h++
				}
				if now.Sub(incident.Opened) < 24*time.Hour {
					production.Restarts24h++
				}
			}
		}
		beat.Parts["production"] = production
		if production.State == "up" {
			beat.Processes = appProductionProcesses(state, probe, slot, now)
		}
	}
	// Only the starts nobody asked for: updates and hi app up restart on
	// purpose.
	beat.Restarts = appUnplannedStarts(b.team, now.Add(-24*time.Hour))
	if used, inodes, err := probe.statfs(appDir(b.team)); err == nil {
		beat.Disk.Team, beat.Disk.Inodes = used, inodes
	}
	if graph := probe.graph(); graph != "" {
		if used, _, err := probe.statfs(graph); err == nil {
			beat.Disk.Containers = used
		}
	}
	// OOM kills: what each box's count went up by since the last look.
	counts := probe.oom(b.team)
	if state.OOM == nil {
		state.OOM = map[string]int{}
	}
	for name, count := range counts {
		if seen, ok := state.OOM[name]; ok && count > seen {
			for range count - seen {
				state.Kills = append(state.Kills, now.UTC())
			}
		}
	}
	state.OOM = map[string]int{}
	for name, count := range counts {
		state.OOM[name] = count
	}
	var kills []time.Time
	for _, at := range state.Kills {
		if now.Sub(at) < 24*time.Hour {
			kills = append(kills, at)
		}
	}
	state.Kills, beat.OOMKills = kills, len(kills)
	snapshots := loadAppSnapshotStatus(b.team)
	if snapshots.Last != nil {
		beat.Snapshot.Last = snapshots.Last.Time
	}
	if config, err := loadApp(b.team); err == nil && config.backups().Offsite != "" {
		beat.Snapshot.OffsiteSet, beat.Snapshot.Offsite = true, snapshots.Copied
	}
	for _, incident := range loadAppIncidents(b.team) {
		if incident.Status != "closed" {
			beat.Incidents++
		}
	}
	// Spend through hi, and on the key, over the same window: up to an
	// hour, from the oldest sample of the key's usage within it.
	from := now.Add(-appWatchWindow)
	if usage, ok := probe.keyUsage(b.team); ok {
		state.KeyUsage = append(state.KeyUsage, watchSample{At: now.UTC(), Value: usage})
		var kept []watchSample
		for _, sample := range state.KeyUsage {
			if now.Sub(sample.At) <= 2*appWatchWindow {
				kept = append(kept, sample)
			}
		}
		state.KeyUsage = kept
		first := kept[len(kept)-1]
		for _, sample := range kept {
			if now.Sub(sample.At) <= appWatchWindow {
				first = sample
				break
			}
		}
		if first.At.Before(now) {
			from = first.At
			spent := usage - first.Value
			beat.KeyUsage = &spent
		}
	} else {
		state.KeyUsage = nil
	}
	beat.Spend, beat.SpendBy = appSpendBetween(b.team, from, now.Add(time.Minute))
	if len(beat.SpendBy) > 3 {
		beat.SpendBy = beat.SpendBy[:3]
	}
	beat.Window = int(now.Sub(from).Round(time.Minute) / time.Minute)
	// The hour before: a run that ends on its own spends in one hour, a
	// loop in both.
	beat.SpendBefore, _ = appSpendBetween(b.team, now.Add(-2*appWatchWindow), now.Add(-appWatchWindow))
	beat.Memory = appMemoryWorkWords(b.team, now)
	return beat
}

// appMemoryWorkWords says what the app's memory has been given in the
// last day, for a spend incident: the Slack channels added with their
// history, and what it has yet to read. "" when nothing.
func appMemoryWorkWords(team string, now time.Time) string {
	config, err := loadApp(team)
	if err != nil || !appMemoryOn(config) {
		return ""
	}
	var parts []string
	for _, sub := range config.SlackIngest {
		if sub.From != "" && sub.From != "now" && now.Sub(sub.Added) < 24*time.Hour {
			parts = append(parts, fmt.Sprintf("#%s was added at %s UTC with %s, which it reads once", firstNonEmpty(sub.Name, sub.Channel),
				sub.Added.UTC().Format("2006-01-02 15:04"), appSlackIngestFromWords(sub.From)))
		}
	}
	state := loadAppSlackMemory(team)
	waiting := 0
	for _, channel := range state.Channels {
		waiting += channel.Waiting
	}
	switch {
	case waiting > 0:
		parts = append(parts, fmt.Sprintf("%d conversations and files from Slack wait for it", waiting))
	case state.Queue > 0:
		parts = append(parts, fmt.Sprintf("it is still reading %d batches from Slack", state.Queue))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "; ") + ". hi app knowledge " + team + " shows each channel."
}

// appGatewayPart is the lead's gateway, from the state Hermes writes every
// few seconds: running, connected to Slack, and recent.
func appGatewayPart(team string, now time.Time) apiWatchPart {
	var state struct {
		Gateway   string    `json:"gateway_state"`
		Updated   time.Time `json:"updated_at"`
		Platforms map[string]struct {
			State   string    `json:"state"`
			Error   string    `json:"error_message"`
			Updated time.Time `json:"updated_at"`
		} `json:"platforms"`
	}
	data, err := os.ReadFile(filepath.Join(appDir(team), "lead", "gateway_state.json"))
	if err != nil || json.Unmarshal(data, &state) != nil {
		return apiWatchPart{State: "down", Detail: "no gateway state"}
	}
	part := apiWatchPart{State: "up", LastEvent: state.Updated}
	slackState := state.Platforms["slack"]
	switch {
	case state.Gateway != "running":
		part.State, part.Detail = "down", "the gateway is "+firstNonEmpty(state.Gateway, "not running")
	case now.Sub(state.Updated) > 2*time.Minute:
		part.State, part.Detail = "down", "the gateway hasn't written its state since "+state.Updated.UTC().Format("15:04 UTC")
	case slackState.State != "connected":
		part.State, part.Detail = "down", "Slack is "+firstNonEmpty(slackState.State, "not connected")
		if slackState.Error != "" {
			part.Detail += ": " + slackState.Error
		}
	}
	return part
}

// ---------------------------------------------------------------------------
// sending

// sendHeartbeat sends one heartbeat, with the network log from where the
// server has it, and opens or closes the incidents its answer tells of.
// It says whether more of the network log waits.
func (b *appBroker) sendHeartbeat() (bool, error) {
	appWatchStateMu.Lock()
	state := loadAppWatchState(b.team)
	now := time.Now()
	beat := b.heartbeat(&state, appWatchMachine, now)
	bomPath := ""
	// Production's bill, made the first time after a release.
	if path, version, err := appProductionBom(b.team, appBomTools); err == nil {
		bomPath, beat.Bom, beat.BomVersion = path, appBomDigest(path), version
	}
	beat.Ignored = loadAppAdvisoriesIgnored(b.team)
	beat.Undeclared = state.Undeclared
	stop := loadAppWatchStop(b.team)
	beat.Stop = apiWatchStop{Frozen: stop.Frozen, Paused: stop.Paused, Done: stop.Done}
	network, more := appReadNetwork(appNetworkLogPath(b.team), state.Kept, watchNetworkLinesMax)
	beat.Network = &network
	budget := watchNetworkLinesMax - len(network.Lines)
	for _, log := range appWatchLogs(b.team) {
		if budget <= 0 {
			more = true
			break
		}
		lines, rest := appReadNetwork(log[1], state.LogsKept[log[0]], budget)
		lines.Log = log[0]
		if len(lines.Lines) > 0 || lines.Rotated {
			beat.Logs = append(beat.Logs, lines)
			budget -= len(lines.Lines)
		}
		more = more || rest
	}
	beat.Exempt = appWatchExempt(b.team)
	saveAppWatchState(b.team, state)
	appWatchStateMu.Unlock()

	reply, events := b.localBeat(beat, bomPath, now)

	appWatchStateMu.Lock()
	defer appWatchStateMu.Unlock()
	state = loadAppWatchState(b.team)
	if state.Server != "" {
		// The first check here after the org server watched: what it told is
		// checked here now, and opens again if it still holds.
		for _, local := range state.Told {
			if b.incidentOpen(local) {
				b.recovered(local, "The app watches itself now, on its own machine; this opens again here if it still holds.")
			}
		}
		state.Told = nil
	}
	state.Server = ""
	state.Sent, state.Error, state.ErrorAt, state.Kept = now.UTC(), "", time.Time{}, reply.NetworkKept
	if state.LogsKept == nil {
		state.LogsKept = map[string]int64{}
	}
	for name, kept := range reply.LogsKept {
		state.LogsKept[name] = kept
	}
	b.tellLocal(&state, events)
	state.Advisories, state.AdvisoryCounts, state.AdvisoriesAt = reply.Advisories, reply.Counts, now.UTC()
	// The week's advisories for the app's packages are none urgent
	// (the urgent ones are incidents): Activity keeps them, and the
	// admin page's Advisories and hi app advisories list them.
	if reply.Report != nil && reply.Report.ID != state.Reported {
		appRecord(b.team, reply.Report.Text)
		state.Reported = reply.Report.ID
	}
	saveAppWatchState(b.team, state)
	// A patch for what production's advisories call for, made in the dev
	// box while this goes on (app_patch.go).
	go b.startPatches(reply.Advisories, now)
	if reply.Do != nil {
		// Confirmed in the next heartbeat.
		if err := b.carryOut(*reply.Do); err != nil {
			return false, fmt.Errorf("doing what was asked (%s): %w", reply.Do.Action, err)
		}
		more = true
	}
	return more && reply.NetworkKept == network.To, nil
}

// appWatchLogs are the logs a heartbeat carries besides the lead's: the
// app boxes' lookups, and the dev box's network log.
func appWatchLogs(team string) [][2]string {
	logs := [][2]string{}
	if fileExists(appResolveLogPath(team)) {
		logs = append(logs, [2]string{"apps", appResolveLogPath(team)})
	}
	if path := filepath.Join(appDevDir(team), "net", "network.log"); fileExists(path) {
		logs = append(logs, [2]string{"box:" + appDevBox(team), path})
	}
	return logs
}

// appWatchExempt are the hosts big uploads may go to besides the model
// providers and GitHub: the snapshots' offsite bucket.
func appWatchExempt(team string) []string {
	config, err := loadApp(team)
	if err != nil {
		return nil
	}
	offsite := config.backups().Offsite
	if offsite == "" {
		return nil
	}
	if parsed, err := url.Parse(strings.TrimPrefix(offsite, "s3:")); err == nil && parsed.Hostname() != "" {
		return []string{parsed.Hostname()}
	}
	return nil
}

// lookAtProduction compares production's box with its bill once a week,
// and at once when production runs another version or hi makes its
// bills another way.
func (b *appBroker) lookAtProduction() {
	appWatchStateMu.Lock()
	state := loadAppWatchState(b.team)
	appWatchStateMu.Unlock()
	bill := ""
	if versions, err := loadAppVersions(b.team); err == nil && versions.Production > 0 {
		bill = appUndeclaredBill(fmt.Sprintf("v%d", versions.Production))
	}
	if state.Undeclared != nil && time.Since(state.Undeclared.Checked) < 7*24*time.Hour && state.Undeclared.Bill == bill {
		return
	}
	undeclared, err := appUndeclared(b.team)
	if err != nil {
		return
	}
	appWatchStateMu.Lock()
	defer appWatchStateMu.Unlock()
	state = loadAppWatchState(b.team)
	state.Undeclared = undeclared
	saveAppWatchState(b.team, state)
}

// keepWatched runs the team's watcher every minute until done, sooner
// while the network logs have more than one check reads.
func (b *appBroker) keepWatched(done <-chan struct{}, stderr io.Writer) {
	failing := false
	for {
		more, err := b.sendHeartbeat()
		switch {
		case err != nil && !failing:
			fmt.Fprintf(stderr, "hi: the app's watcher: %v\n", err)
			failing = true
		case err == nil && failing:
			fmt.Fprintln(stderr, "hi: the app's watcher runs again")
			failing = false
		}
		b.lookAtProduction()
		wait := appWatchEvery
		if more {
			wait = appWatchCatchUp
		}
		select {
		case <-done:
			return
		case <-time.After(wait):
		}
	}
}

// appWatchLine is what hi app status says about the watcher.
func appWatchLine(team string) string {
	state := loadAppWatchState(team)
	if state.Sent.IsZero() {
		return "Watcher: on this machine, from the app's next start; it checks every minute."
	}
	return fmt.Sprintf("Watcher: on this machine, last checked %s ago.", appAgo(time.Since(state.Sent)))
}
