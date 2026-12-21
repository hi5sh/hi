package cli

// Work on incidents and advisories from the dev page and the dev box
// (docs/specs/approved/hi_app_incidents_dev.md): a task started or filed
// for an incident is linked to it, hi follows the task's work into
// production and says so in the incident, and an alert, which nothing
// checks, wakes the lead once its work is released. A duplicate is closed
// into the incident it repeats.

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// appIncidentTask is a task started or filed for an incident.
type appIncidentTask struct {
	Number int       `json:"number"`
	By     string    `json:"by,omitempty"`
	At     time.Time `json:"at"`
	// Released is the production version that first held the task's
	// work, once one did.
	Released int `json:"released,omitempty"`
}

// sameIncident closes an incident raised again for one that is open, and
// moves its events and tasks there, so one incident holds the story.
func (b *appBroker) sameIncident(request appIncidentRequest) (appIncident, error) {
	who := firstNonEmpty(request.owner, "lead")
	id, as := strings.TrimSpace(request.ID), strings.TrimSpace(request.As)
	if id == "" || as == "" {
		return appIncident{}, errors.New("name both: the incident raised again, and the open one it is the same as (--as i-3)")
	}
	if id == as {
		return appIncident{}, fmt.Errorf("%s can't be the same as itself", id)
	}
	duplicate, err := loadAppIncident(b.team, id)
	if err != nil {
		return duplicate, err
	}
	target, err := loadAppIncident(b.team, as)
	if err != nil {
		return target, err
	}
	switch {
	case duplicate.Status == "closed":
		return duplicate, fmt.Errorf("%s is closed already", duplicate.ID)
	case target.Status == "closed":
		return target, fmt.Errorf("%s is closed: name an open incident", target.ID)
	case target.SameAs != "":
		return target, fmt.Errorf("%s is the same as %s: name that one", target.ID, target.SameAs)
	}
	now := time.Now().UTC()
	b.updateIncident(target.ID, func(i *appIncident) {
		for _, event := range duplicate.Events {
			event.Result = "(from " + duplicate.ID + ") " + event.Result
			i.Events = append(i.Events, event)
		}
		slices.SortStableFunc(i.Events, func(a, b appIncidentEvent) int { return a.At.Compare(b.At) })
		for _, task := range duplicate.Tasks {
			if !slices.ContainsFunc(i.Tasks, func(t appIncidentTask) bool { return t.Number == task.Number }) {
				i.Tasks = append(i.Tasks, task)
			}
		}
	})
	b.logIncidentAction(target, appIncidentEvent{At: now, Who: who, Action: "note", Result: fmt.Sprintf("%s was raised again for this; its events are here now", duplicate.ID)})
	b.updateIncident(duplicate.ID, func(i *appIncident) { i.Status, i.Closed, i.SameAs = "closed", now, target.ID })
	b.logIncidentAction(duplicate, appIncidentEvent{At: now, Who: who, Action: "close", Result: "the same as " + target.ID + ", which keeps its record", Because: request.Because})
	return loadAppIncident(b.team, target.ID)
}

// incidentForTask is the incident a task is filed for: open, and the
// app's to fix.
func (b *appBroker) incidentForTask(id string) (appIncident, error) {
	incident, err := loadAppIncident(b.team, id)
	if err != nil {
		return incident, err
	}
	switch {
	case incident.Status == "closed":
		return incident, fmt.Errorf("incident %s is closed", incident.ID)
	case incident.forMachine():
		return incident, fmt.Errorf("incident %s is for the machine's admins, not a task of the app", incident.ID)
	}
	return incident, nil
}

// linkIncidentTask links a task to an incident, and says so in its
// thread.
func (b *appBroker) linkIncidentTask(id string, number int, by, verb string) {
	incident, err := b.updateIncident(id, func(i *appIncident) {
		if !slices.ContainsFunc(i.Tasks, func(t appIncidentTask) bool { return t.Number == number }) {
			i.Tasks = append(i.Tasks, appIncidentTask{Number: number, By: by, At: time.Now().UTC()})
		}
	})
	if err != nil {
		return
	}
	b.logIncidentAction(incident, appIncidentEvent{Who: by, Action: "task", Result: fmt.Sprintf("%s task #%d for it; hi says here when its work is in production", verb, number)})
}

// ticketDo is a ticket command from the lead or the dev box: an add for
// an incident is linked to it.
func (b *appBroker) ticketDo(request appTicketRequest) (appTicketResult, error) {
	if request.Action != "add" || request.Incident == "" {
		request.Incident = ""
		return appTicketDo(b.team, request)
	}
	if _, err := b.incidentForTask(request.Incident); err != nil {
		return appTicketResult{}, err
	}
	if err := appTicketForIncident(b.team, &request); err != nil {
		return appTicketResult{}, err
	}
	result, err := appTicketDo(b.team, request)
	if err == nil && result.Ticket != nil {
		b.linkIncidentTask(request.Incident, result.Ticket.Number, request.Author, "filed")
	}
	return result, err
}

// appIncidentTaskText is a task's title and text for an incident. hi's
// own tasks stay on the machine and hold it all; GitHub's and GitLab's
// hold the kind and number only: an open advisory is a hole not yet
// fixed, and the detail holds production's logs.
func appIncidentTaskText(team string, incident appIncident) (string, string) {
	if appTicketForge(team).Kind == "hi" {
		body := strings.TrimSpace(incident.Detail)
		if body != "" {
			body += "\n\n"
		}
		return appDevNewTitle(incident.ID + ": " + incident.Title), body + "For incident " + incident.ID + ". hi dev incidents " + incident.ID + " has its record."
	}
	return appIncidentTypeText(incident) + ", incident " + incident.ID,
		"For incident " + incident.ID + ". Its record stays on the app's machine: Incidents on the dev page, or hi dev incidents " + incident.ID + " in the dev box."
}

// appIncidentTypeText is an incident's kind of trouble in a sentence's
// words: "Security / CVE alert", "Job failed".
func appIncidentTypeText(incident appIncident) string {
	return strings.ReplaceAll(appCapitalize(strings.ToLower(appIncidentType(incident))), "cve", "CVE")
}

// appIncidentWork is what Start work and Make a task answer.
type appIncidentWork struct {
	Ticket    int    `json:"ticket"`
	Branch    string `json:"branch,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Warning   string `json:"warning,omitempty"`
}

// incidentWork files a task for an incident, links them, and with start
// sends it to Work in the dev box, which opens with agent if it isn't there.
func (b *appBroker) incidentWork(id, agent, by string, start bool) (appIncidentWork, error) {
	if _, err := loadApp(b.team); err != nil {
		return appIncidentWork{}, err
	}
	if start {
		if err := appDevAgentOK(b.team, agent, true); err != nil {
			return appIncidentWork{}, err
		}
	}
	incident, err := b.incidentForTask(id)
	if err != nil {
		return appIncidentWork{}, err
	}
	title, body := appIncidentTaskText(b.team, incident)
	ticket, err := appDevAddTicket(b.team, by, title, body, nil)
	if err != nil {
		return appIncidentWork{}, err
	}
	verb := "filed"
	if start {
		verb = "started"
	}
	b.linkIncidentTask(incident.ID, ticket.Number, by, verb)
	work := appIncidentWork{Ticket: ticket.Number}
	if !start {
		return work, nil
	}
	sent, err := b.sendTasks(appDevSendRequest{Numbers: []int{ticket.Number}, Agent: agent, By: by})
	work.Branch, work.Workspace = sent.Branch, sent.Workspace
	if err != nil && work.Branch == "" {
		return work, fmt.Errorf("task #%d is filed for %s, but it didn't start: %w", ticket.Number, incident.ID, err)
	}
	if err != nil {
		work.Warning = err.Error()
	}
	return work, nil
}

// ---------------------------------------------------------------------------
// advisories

// appAdvisoryTask is an advisory a task was started for, which has no
// incident: the task's text on GitHub doesn't name it, so hi tells the
// agent which.
type appAdvisoryTask struct {
	ID      string   `json:"id"`
	Package string   `json:"package"`
	Version string   `json:"version"`
	Fixed   []string `json:"fixed,omitempty"`
}

var appAdvisoryTasksMu sync.Mutex

func appAdvisoryTasksPath(team string) string {
	return filepath.Join(appIncidentsDir(team), "advisory-tasks.json")
}

func loadAppAdvisoryTasks(team string) map[string]appAdvisoryTask {
	tasks := map[string]appAdvisoryTask{}
	readJSONFile(appAdvisoryTasksPath(team), &tasks)
	return tasks
}

// advisoryWork files a task to fix one of production's advisories in the
// app's own packages, and sends it to Work, as incidentWork does.
func (b *appBroker) advisoryWork(id, pkg, agent, by string) (appIncidentWork, error) {
	if _, err := loadApp(b.team); err != nil {
		return appIncidentWork{}, err
	}
	if err := appDevAgentOK(b.team, agent, true); err != nil {
		return appIncidentWork{}, err
	}
	var match *apiAdvisory
	for _, advisory := range loadAppWatchState(b.team).Advisories {
		if advisory.ID == id && advisory.Part == "app" && (pkg == "" || advisory.Package == pkg) {
			match = &advisory
			break
		}
	}
	if match == nil {
		return appIncidentWork{}, fmt.Errorf("%s doesn't match the app's own packages in production now", id)
	}
	title, body := fmt.Sprintf("Update %s for %s", match.Package, match.ID), fmt.Sprintf("Production runs %s %s, which has %s.", match.Package, match.Version, match.ID)
	if len(match.Fixed) > 0 {
		body += " It is fixed in " + strings.Join(match.Fixed, ", ") + "."
	}
	if appTicketForge(b.team).Kind != "hi" {
		title, body = "Security update of a package", "For an advisory in production's packages. hi dev advisories in the dev box, or Incidents on the dev page, says which."
	}
	ticket, err := appDevAddTicket(b.team, by, title, body, nil)
	if err != nil {
		return appIncidentWork{}, err
	}
	appAdvisoryTasksMu.Lock()
	tasks := loadAppAdvisoryTasks(b.team)
	tasks[strconv.Itoa(ticket.Number)] = appAdvisoryTask{ID: match.ID, Package: match.Package, Version: match.Version, Fixed: match.Fixed}
	os.MkdirAll(appIncidentsDir(b.team), 0o700)
	writeJSONFile(appAdvisoryTasksPath(b.team), tasks, 0o600)
	appAdvisoryTasksMu.Unlock()
	work := appIncidentWork{Ticket: ticket.Number}
	sent, err := b.sendTasks(appDevSendRequest{Numbers: []int{ticket.Number}, Agent: agent, By: by})
	work.Branch, work.Workspace = sent.Branch, sent.Workspace
	if err != nil && work.Branch == "" {
		return work, fmt.Errorf("task #%d is filed, but it didn't start: %w", ticket.Number, err)
	}
	if err != nil {
		work.Warning = err.Error()
	}
	return work, nil
}

// appIgnoreAdvisory is an owner's word that a match doesn't apply, until
// the advisory changes.
func appIgnoreAdvisory(team, id, pkg, because, by string) (apiAdvisory, error) {
	if strings.TrimSpace(because) == "" {
		return apiAdvisory{}, errors.New(`say why it doesn't apply: --because "<why>"; it is kept with the app, and the server shows it`)
	}
	var matches []apiAdvisory
	for _, advisory := range loadAppWatchState(team).Advisories {
		if advisory.ID == id && (pkg == "" || advisory.Package == pkg) {
			matches = append(matches, advisory)
		}
	}
	switch len(matches) {
	case 0:
		return apiAdvisory{}, fmt.Errorf("%s doesn't match production now; hi app advisories %s lists what does", id, team)
	case 1:
	default:
		var names []string
		for _, match := range matches {
			names = append(names, match.Package)
		}
		return apiAdvisory{}, fmt.Errorf("%s matches %s: name one with --package", id, strings.Join(names, ", "))
	}
	match := matches[0]
	var kept []appAdvisoryIgnore
	for _, ignore := range loadAppAdvisoriesIgnored(team) {
		if ignore.ID != match.ID || ignore.Package != match.Package {
			kept = append(kept, ignore)
		}
	}
	kept = append(kept, appAdvisoryIgnore{ID: match.ID, Package: match.Package, Because: strings.TrimSpace(because), By: by, At: time.Now().UTC(), Modified: match.Modified})
	return match, saveAppAdvisoriesIgnored(team, kept)
}

// ---------------------------------------------------------------------------
// what a task's agent is told

// appTaskBrief is what an agent starting a task is told about the
// incidents and the advisory it is for.
func appTaskBrief(team string, number int) string {
	var text strings.Builder
	for _, incident := range loadAppIncidents(team) {
		if incident.Status == "closed" || !slices.ContainsFunc(incident.Tasks, func(t appIncidentTask) bool { return t.Number == number }) {
			continue
		}
		fmt.Fprintf(&text, " It is for incident %s: read it first with hi dev incidents %s. When the work is in production, hi checks whether the cause is gone and closes it; add what you find with hi dev incidents note %s \"...\".", incident.ID, incident.ID, incident.ID)
	}
	if advisory, ok := loadAppAdvisoryTasks(team)[strconv.Itoa(number)]; ok {
		fmt.Fprintf(&text, " It is for advisory %s: production runs %s %s", advisory.ID, advisory.Package, advisory.Version)
		if len(advisory.Fixed) > 0 {
			fmt.Fprintf(&text, ", fixed in %s", strings.Join(advisory.Fixed, ", "))
		}
		text.WriteString(". Upgrade it in the project's lockfile, run the tests, and ship it; hi dev advisories shows the match until a release without it is checked.")
	}
	return text.String()
}

// ---------------------------------------------------------------------------
// after a release

// appTicketShipped is the commit a task's work last went into dev as, or
// "": the last change that finishes it (its Task: #N lines, or its
// branch, box/<n> or box/<n>-…), merged and not taken out since.
func appTicketShipped(tasks []appTask, number int) string {
	var last *appTask
	for i := range tasks {
		task := &tasks[i]
		if task.Kind == "task" && slices.Contains(appChangeTickets(*task), number) {
			last = task
		}
	}
	if last == nil || last.Status != "merged" {
		return ""
	}
	return last.Merged
}

// incidentsAfterRelease follows the incidents' tasks into production: it
// notes each task whose work the release holds, and wakes the lead for an
// alert, which nothing else checks.
func (b *appBroker) incidentsAfterRelease(release appRelease) {
	if release.Commit == "" {
		return
	}
	var tasks []appTask
	for _, incident := range loadAppIncidents(b.team) {
		if incident.Status == "closed" || len(incident.Tasks) == 0 {
			continue
		}
		if tasks == nil {
			tasks = loadAppTasks(b.team)
		}
		var released []int
		for _, task := range incident.Tasks {
			if task.Released > 0 {
				continue
			}
			merged := appTicketShipped(tasks, task.Number)
			if merged == "" {
				continue
			}
			if _, err := appGit(b.repo, "merge-base", "--is-ancestor", merged, release.Commit); err == nil {
				released = append(released, task.Number)
			}
		}
		if len(released) == 0 {
			continue
		}
		incident, err := b.updateIncident(incident.ID, func(i *appIncident) {
			for n := range i.Tasks {
				if slices.Contains(released, i.Tasks[n].Number) {
					i.Tasks[n].Released = release.Version
				}
			}
		})
		if err != nil {
			continue
		}
		var names []string
		for _, number := range released {
			names = append(names, fmt.Sprintf("task #%d", number))
		}
		b.logIncidentAction(incident, appIncidentEvent{Who: "hi", Action: "released", Result: fmt.Sprintf("the work for %s is in production v%d", strings.Join(names, " and "), release.Version)})
		if incident.Kind == "alert" && b.wakeLead != nil && incident.Thread != "" {
			config, err := loadApp(b.team)
			if err != nil {
				continue
			}
			if err := b.wakeLead(fmt.Sprintf("hi-incident-%s-v%d", incident.ID, release.Version), appIncidentReleasedPrompt(incident, names, release.Version), "slack:"+incident.channelIn(config)+":"+incident.Thread); err != nil {
				b.addIncidentEvent(incident.ID, appIncidentEvent{Who: "hi", Action: "note", Result: "couldn't wake the lead: " + err.Error()})
			}
		}
	}
}

// appIncidentReleasedPrompt wakes the lead to check an alert whose work
// is in production.
func appIncidentReleasedPrompt(incident appIncident, tasks []string, version int) string {
	return fmt.Sprintf(`This is hi, not a person. The work for incident %[1]s (%[2]s) is in production v%[3]d now. The incident: %[4]s.

Check production, reading only (the logs, hi app jobs, the app's own answers), whether what the incident says is fixed. Nothing in production changes while you look.
- If it is fixed, run hi app incidents close %[1]s --because "<what you checked>".
- If something is left, say what with hi app incidents note %[1]s "...", and keep it open.

What you write at the end is posted in the incident's thread. Keep it short.`, incident.ID, strings.Join(tasks, " and "), version, incident.Title)
}

// ---------------------------------------------------------------------------
// the dev box

// devBoxWho is the person a dev box's command is for: who started the
// workspace it runs in, as the record says it.
func (b *appBroker) devBoxWho(workspace, cwd string) string {
	spaces, _ := appDevSpaces(b.team)
	branch := ""
	for _, space := range spaces {
		if (workspace != "" && space.ID == workspace) || (cwd != "" && space.Path != "" && (cwd == space.Path || strings.HasPrefix(cwd, space.Path+"/"))) {
			branch = space.Branch
			break
		}
	}
	if by := appDevStarters(b.team)[branch]; branch != "" && by != "" {
		return "the dev box, for " + by
	}
	return "the dev box"
}

// ---------------------------------------------------------------------------
// the dev page

// appDevIncidentsView is the dev page's Incidents pane: the incidents,
// open first, then the last month's; and the advisories in production's
// own packages.
type appDevIncidentsView struct {
	Incidents  []appIncident `json:"incidents"`
	Advisories []apiAdvisory `json:"advisories"`
	// Checked is when production's packages were last matched, and Bom
	// the version they are of.
	Checked time.Time `json:"checked,omitzero"`
	Bom     string    `json:"bom,omitempty"`
	// Machine is the machine's other advisories, counted: its admins see
	// them on the admin page.
	Machine []apiAdvisoryCount `json:"machine,omitempty"`
	// Patches are hi's security patches, the latest first, and Patching
	// the app's Security patches setting (app_patch.go).
	Patches  []appPatch `json:"patches"`
	Patching string     `json:"patching"`
}

func appDevIncidents(team string, now time.Time) appDevIncidentsView {
	view := appDevIncidentsView{Incidents: []appIncident{}, Advisories: []apiAdvisory{}, Patches: appPatchesView(team), Patching: appPatchSetting(team)}
	if view.Patches == nil {
		view.Patches = []appPatch{}
	}
	for _, incident := range appIncidentsReport(team, now) {
		incident.Detail = appClipText(incident.Detail, 4000)
		incident.Type = appIncidentTypeText(incident)
		for n := range incident.Events {
			incident.Events[n].Result = appClipText(incident.Events[n].Result, 2000)
		}
		view.Incidents = append(view.Incidents, incident)
	}
	report := appAdvisoriesReport(team)
	view.Checked, view.Bom, view.Machine = report.At, report.Bom, report.Counts
	for _, advisory := range report.Advisories {
		if advisory.Part == "app" {
			view.Advisories = append(view.Advisories, advisory)
		}
	}
	return view
}

// devIncidentRoutes are the Incidents pane's: a developer's, but for
// Ignore, which is an owner's word.
func (b *appBroker) devIncidentRoutes(mux *http.ServeMux, builder func(http.ResponseWriter, *http.Request) (appPersonKey, bool),
	reply func(http.ResponseWriter, int, any), failure func(http.ResponseWriter, int, error), decode func(http.ResponseWriter, *http.Request, any) bool) {
	by := func(person appPersonKey) string { return person.Name + " on the dev page" }
	mux.HandleFunc("GET "+appDevPagePrefix+"api/incidents", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); ok {
			reply(w, http.StatusOK, appDevIncidents(b.team, time.Now()))
		}
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/incident/act", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			ID      string `json:"id"`
			Action  string `json:"action"` // note, close, same, start, or task
			Text    string `json:"text,omitempty"`
			Because string `json:"because,omitempty"`
			As      string `json:"as,omitempty"`
			Agent   string `json:"agent,omitempty"`
		}
		if !decode(w, r, &request) {
			return
		}
		var answer any = map[string]string{}
		var err error
		switch request.Action {
		case "note", "close", "same":
			_, err = b.incidentAction(request.Action, appIncidentRequest{ID: request.ID, Text: request.Text, Because: request.Because, As: request.As, owner: by(person)})
		case "start", "task":
			var work appIncidentWork
			work, err = b.incidentWork(request.ID, request.Agent, person.Name, request.Action == "start")
			if request.Action == "start" && work.Branch != "" {
				appDevStartedUser(b.team, work.Branch, person.User)
			}
			answer = work
			if err != nil && work.Ticket > 0 {
				work.Warning, err = err.Error(), nil
				answer = work
			}
		default:
			err = fmt.Errorf("no incident action %q", request.Action)
		}
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, answer)
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/advisory/start", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct{ ID, Package, Agent string }
		if !decode(w, r, &request) {
			return
		}
		work, err := b.advisoryWork(request.ID, request.Package, request.Agent, person.Name)
		if work.Branch != "" {
			appDevStartedUser(b.team, work.Branch, person.User)
		}
		if err != nil && work.Ticket == 0 {
			failure(w, http.StatusBadRequest, err)
			return
		}
		if err != nil {
			work.Warning = err.Error()
		}
		reply(w, http.StatusOK, work)
	})
	// Release patch: an owner's yes for a security patch that passed hi's
	// checks, production plus its update (app_patch.go). Owners only, as
	// every route that isn't a developer's.
	mux.HandleFunc("POST "+appDevPagePrefix+"api/patch/release", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct{ ID string }
		if !decode(w, r, &request) {
			return
		}
		result, err := b.releasePatch(request.ID, by(person))
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, result)
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/patch/setting", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		var request struct{ Mode string }
		if !decode(w, r, &request) {
			return
		}
		if err := appSetPatchSetting(b.team, request.Mode); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{"patching": appPatchSetting(b.team)})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/advisory/ignore", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct{ ID, Package, Because string }
		if !decode(w, r, &request) {
			return
		}
		if _, err := appIgnoreAdvisory(b.team, request.ID, request.Package, request.Because, person.Name); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{})
	})
}

// ---------------------------------------------------------------------------
// the dev box's socket

// devBoxIncidentRoutes are hi dev incidents note|close|same and hi dev
// advisories: a record and nothing in production.
func (b *appBroker) devBoxIncidentRoutes(mux *http.ServeMux, reply func(http.ResponseWriter, any, error), decode func(*http.Request, any) error) {
	mux.HandleFunc("POST /incidents/{action}", func(w http.ResponseWriter, r *http.Request) {
		var request appIncidentRequest
		if err := decode(r, &request); err != nil {
			reply(w, nil, err)
			return
		}
		action := r.PathValue("action")
		if action != "note" && action != "close" && action != "same" {
			reply(w, nil, fmt.Errorf("the dev box notes, closes, and joins incidents, not %q", action))
			return
		}
		if action == "close" && strings.TrimSpace(request.Because) == "" {
			reply(w, nil, errors.New(`say what resolved it: --because "<what you checked>"`))
			return
		}
		request.owner = b.devBoxWho(request.Workspace, request.Cwd)
		incident, err := b.incidentAction(action, request)
		reply(w, incident, err)
	})
	mux.HandleFunc("GET /advisories", func(w http.ResponseWriter, r *http.Request) {
		reply(w, appAdvisoriesReport(b.team), nil)
	})
}
