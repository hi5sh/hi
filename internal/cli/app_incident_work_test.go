package cli

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// An incident only the machine's admins can fix goes to the server's ops
// channel, with a line in the app's own, and doesn't wake the lead; the
// app's own advisory wakes it, as before.
func TestAppIncidentForTheMachine(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	config, _ := loadApp("payments")
	config.OpsChannel, config.OpsOwn = "C07PAYOPS", true
	saveApp(config)
	channel := &fakeAppChannel{}
	b.channel = channel
	woken := appTestWakes(b.appBroker)
	var watched appWatchState
	kernel := watchIncident{ID: "w-1", Team: "payments", Rule: "advisory:part:machine", Title: "payments's machine needs an update: its Linux kernel has 18 advisories"}
	b.tellLocal(&watched, []watchEvent{{incident: kernel}})
	incident, err := loadAppIncident("payments", "i-1")
	if err != nil || !incident.forMachine() || incident.channelIn(config) != testOpsFeed {
		t.Fatalf("%+v %v", incident, err)
	}
	if len(channel.calls) != 2 || !strings.HasPrefix(channel.calls[0], "post "+testOpsFeed+" ") || !strings.HasPrefix(channel.calls[1], "post C07PAYOPS :information_source: Incident i-1 is for the machine's admins") {
		t.Fatal(channel.calls)
	}
	if len(*woken) != 0 {
		t.Fatal("the lead was woken for the machine:", *woken)
	}
	// The machine's backups are its admins' too.
	b.tellLocal(&watched, []watchEvent{{incident: watchIncident{ID: "w-2", Team: "payments", Rule: "snapshot", Title: "payments has taken no snapshot in over 26 hours", Tell: true}}})
	if incident, _ := loadAppIncident("payments", "i-2"); !incident.forMachine() || len(*woken) != 0 {
		t.Fatalf("%+v %v", incident, *woken)
	}
	// The app's own package: the app's, in its own ops channel, and the
	// lead looks.
	channel.calls = nil
	own := watchIncident{ID: "w-3", Team: "payments", Rule: "advisory:GHSA-1111:left-pad", Title: "payments's production runs left-pad 1.0.0, which has GHSA-1111, critical", Tell: true}
	b.tellLocal(&watched, []watchEvent{{incident: own}})
	if incident, _ := loadAppIncident("payments", "i-3"); incident.forMachine() || incident.channelIn(config) != "C07PAYOPS" || len(*woken) != 1 {
		t.Fatalf("%+v %v %v", incident, channel.calls, *woken)
	}
	// An app on the server's ops channel has its machine incidents there,
	// as before, with no second line.
	config.OpsChannel, config.OpsOwn = testOpsFeed, false
	saveApp(config)
	channel.calls = nil
	b.tellLocal(&watched, []watchEvent{{incident: watchIncident{ID: "w-4", Team: "payments", Rule: "advisory:part:image:base", Title: "payments runs in hi's base image"}}})
	if len(channel.calls) != 1 || !strings.HasPrefix(channel.calls[0], "post "+testOpsFeed+" ") {
		t.Fatal(channel.calls)
	}
	var out strings.Builder
	printAppIncidents(appIncidentsReport("payments", time.Now()), &out)
	if !strings.Contains(out.String(), "i-1 · open · ") || !strings.Contains(out.String(), "hi's watcher · for the machine's admins") {
		t.Fatal(out.String())
	}
}

// An incident raised again closes into the open one, which keeps its
// events and tasks.
func TestAppIncidentSameAs(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	b.channel = &fakeAppChannel{}
	first, _ := b.openIncident(appIncident{Kind: "alert", Title: "live news stalled"}, "live news stalled", "", nil)
	again, _ := b.openIncident(appIncident{Kind: "alert", Title: "live news still stalled"}, "live news still stalled", "", nil)
	b.linkIncidentTask(again.ID, 4, "the lead", "filed")
	for _, bad := range []appIncidentRequest{{ID: again.ID, As: again.ID}, {ID: again.ID}, {ID: again.ID, As: "i-9"}} {
		if _, err := b.incidentAction("same", bad); err == nil {
			t.Errorf("%+v: no error", bad)
		}
	}
	target, err := b.incidentAction("same", appIncidentRequest{ID: again.ID, As: first.ID, owner: "Olga on the dev page"})
	if err != nil || target.ID != first.ID || len(target.Tasks) != 1 || target.Tasks[0].Number != 4 {
		t.Fatalf("%+v %v", target, err)
	}
	moved := false
	for _, event := range target.Events {
		moved = moved || event.Result == "(from "+again.ID+") live news still stalled"
	}
	if !moved {
		t.Fatalf("%+v", target.Events)
	}
	duplicate, _ := loadAppIncident("payments", again.ID)
	if duplicate.Status != "closed" || duplicate.SameAs != first.ID {
		t.Fatalf("%+v", duplicate)
	}
	if _, err := b.incidentAction("same", appIncidentRequest{ID: again.ID, As: first.ID}); err == nil {
		t.Fatal("closed a closed incident again")
	}
}

// A task filed for an incident is linked to it; when a release holds the
// task's work, hi says so in the incident, and wakes the lead, once, to
// check an alert.
func TestAppIncidentTaskReleased(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	b.channel = &fakeAppChannel{}
	woken := appTestWakes(b.appBroker)
	alert, _ := b.openIncident(appIncident{Kind: "alert", Title: "live news stalled"}, "live news stalled", "", nil)
	machine, _ := b.openIncident(appIncident{Kind: "watch", Title: "the kernel", Acts: appActsMachine}, "the kernel", "", nil)
	if _, err := b.ticketDo(appTicketRequest{Action: "add", Title: "Fix it", Incident: machine.ID, Author: "the lead"}); err == nil {
		t.Fatal("filed a task for the machine")
	}
	result, err := b.ticketDo(appTicketRequest{Action: "add", Title: "Fix the stall", Body: "The date order holds it back.", Incident: alert.ID, Author: "the lead"})
	if err != nil || result.Ticket == nil {
		t.Fatal(err)
	}
	number := result.Ticket.Number
	shown, _ := appTicketDo("payments", appTicketRequest{Action: "show", Number: number})
	if !strings.HasSuffix(shown.Ticket.Body, "For incident "+alert.ID+".") {
		t.Fatal(shown.Ticket.Body)
	}
	if brief := appTaskBrief("payments", number); !strings.Contains(brief, "hi dev incidents "+alert.ID) {
		t.Fatal(brief)
	}
	// Not shipped: nothing.
	b.incidentsAfterRelease(appRelease{Version: 2, Commit: boxGit(b.repo, "rev-parse", "main")})
	if incident, _ := loadAppIncident("payments", alert.ID); incident.Tasks[0].Released != 0 || len(*woken) != 0 {
		t.Fatalf("%+v", incident)
	}
	appTestDevBranch(t, "1-fix-the-stall", "src/news.ts", "export const order = 'date'\n", "Fix the stall")
	if _, err := b.shipDevBranch(appDevShipRequest{Branch: "1-fix-the-stall", By: "Ian"}); err != nil {
		t.Fatal(err)
	}
	// A release from before the ship doesn't hold it.
	before := boxGit(b.repo, "rev-parse", "main~1")
	b.incidentsAfterRelease(appRelease{Version: 2, Commit: before})
	if len(*woken) != 0 {
		t.Fatal(*woken)
	}
	b.incidentsAfterRelease(appRelease{Version: 3, Commit: boxGit(b.repo, "rev-parse", "main")})
	incident, _ := loadAppIncident("payments", alert.ID)
	if incident.Tasks[0].Released != 3 || incident.Status != "open" {
		t.Fatalf("%+v", incident)
	}
	if last := incident.Events[len(incident.Events)-1]; last.Action != "released" || !strings.Contains(last.Result, "task #1 is in production v3") {
		t.Fatalf("%+v", last)
	}
	if len(*woken) != 1 || !strings.HasPrefix((*woken)[0], "hi-incident-"+alert.ID+"-v3 ") || !strings.Contains((*woken)[0], "hi app incidents close "+alert.ID) {
		t.Fatal(*woken)
	}
	// A later release wakes nobody again.
	b.incidentsAfterRelease(appRelease{Version: 4, Commit: boxGit(b.repo, "rev-parse", "main")})
	if len(*woken) != 1 {
		t.Fatal(*woken)
	}
}

// On GitHub or GitLab, a task for an incident names its kind and number
// only: the detail, an advisory's name, stays on the machine.
func TestAppIncidentTaskTextOnAForge(t *testing.T) {
	setupAppTest(t)
	newAppTestBroker(t)
	incident := appIncident{ID: "i-7", Kind: "watch", Type: "security / CVE alert", Title: "payments's production runs left-pad 1.0.0, which has GHSA-1111", Detail: "production's logs"}
	title, body := appIncidentTaskText("payments", incident)
	if !strings.Contains(title, "GHSA-1111") || !strings.Contains(body, "production's logs") {
		t.Fatal(title, body)
	}
	config, _ := loadApp("payments")
	config.Remote = "git@github.com:corp/payments.git"
	saveApp(config)
	title, body = appIncidentTaskText("payments", incident)
	if title != "Security / CVE alert, incident i-7" || strings.Contains(body, "GHSA") || strings.Contains(body, "logs") {
		t.Fatal(title, body)
	}
}

// The dev page's Incidents: a developer notes and closes; Ignore is an
// owner's; the view has the advisories of the app's own packages only.
func TestAppDevPageIncidents(t *testing.T) {
	b := appTestDevPageWithDeveloper(t)
	b.channel = &fakeAppChannel{}
	incident, _ := b.openIncident(appIncident{Kind: "alert", Title: "slow pages"}, "slow pages", "", nil)
	appWatchStateMu.Lock()
	state := loadAppWatchState("payments")
	state.Advisories = []apiAdvisory{{ID: "GHSA-1111", Package: "left-pad", Version: "1.0.0", Part: "app", Fixed: []string{"1.0.1"}, Severity: "critical"},
		{ID: "UBUNTU-1", Package: "linux", Version: "7.0", Part: "machine", Severity: "critical"}}
	state.AdvisoriesAt = time.Now()
	saveAppWatchState("payments", state)
	appWatchStateMu.Unlock()
	handler := b.devPageHandler()
	call := func(key, method, path, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, appDevPagePrefix+path, strings.NewReader(body))
		request.Header.Set(netExposeUserHeader, key)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}
	if r := call(appTestDeveloperKey, "GET", "api/incidents", ""); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"GHSA-1111"`) || strings.Contains(r.Body.String(), "UBUNTU-1") || !strings.Contains(r.Body.String(), `"type":"Slow"`) {
		t.Fatal(r.Code, r.Body.String())
	}
	if r := call(appTestDeveloperKey, "POST", "api/incident/act", `{"id":"`+incident.ID+`","action":"note","text":"the cache is cold"}`); r.Code != http.StatusOK {
		t.Fatal(r.Code, r.Body.String())
	}
	if r := call(appTestDeveloperKey, "POST", "api/incident/act", `{"id":"`+incident.ID+`","action":"close"}`); r.Code != http.StatusBadRequest {
		t.Fatal("closed without saying why:", r.Code)
	}
	if r := call(appTestDeveloperKey, "POST", "api/incident/act", `{"id":"`+incident.ID+`","action":"close","because":"warmed the cache"}`); r.Code != http.StatusOK {
		t.Fatal(r.Code, r.Body.String())
	}
	closed, _ := loadAppIncident("payments", incident.ID)
	last := closed.Events[len(closed.Events)-1]
	if closed.Status != "closed" || last.Because != "warmed the cache" || !strings.HasSuffix(last.Who, " on the dev page") || closed.Events[len(closed.Events)-2].Result != "the cache is cold" {
		t.Fatalf("%+v", closed)
	}
	// Make a task: filed and linked, in the developer's name.
	second, _ := b.openIncident(appIncident{Kind: "alert", Title: "the export fails"}, "the export fails", "", nil)
	if r := call(appTestDeveloperKey, "POST", "api/incident/act", `{"id":"`+second.ID+`","action":"task"}`); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"ticket":1`) {
		t.Fatal(r.Code, r.Body.String())
	}
	if linked, _ := loadAppIncident("payments", second.ID); len(linked.Tasks) != 1 || linked.Tasks[0].Number != 1 {
		t.Fatalf("%+v", linked)
	}
	if r := call(appTestDeveloperKey, "POST", "api/advisory/ignore", `{"id":"GHSA-1111","because":"never called"}`); r.Code != http.StatusForbidden {
		t.Fatal("a developer ignored an advisory:", r.Code)
	}
	if r := call(appTestOwnerKey, "POST", "api/advisory/ignore", `{"id":"GHSA-1111","because":"never called"}`); r.Code != http.StatusOK {
		t.Fatal(r.Code, r.Body.String())
	}
	if ignored := loadAppAdvisoriesIgnored("payments"); len(ignored) != 1 || ignored[0].Package != "left-pad" || ignored[0].Because != "never called" {
		t.Fatalf("%+v", ignored)
	}
}

// hi dev incidents note, close, and same: from the dev box, in the name
// of whoever started the workspace; a close says why.
func TestAppDevBoxIncidents(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	b.channel = &fakeAppChannel{}
	incident, _ := b.openIncident(appIncident{Kind: "alert", Title: "slow pages"}, "slow pages", "", nil)
	handler := b.devHandler()
	post := func(path, body string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		return recorder
	}
	if r := post("/incidents/close", `{"id":"`+incident.ID+`"}`); r.Code != http.StatusBadRequest {
		t.Fatal(r.Code)
	}
	if r := post("/incidents/ask", `{"id":"`+incident.ID+`","text":"?"}`); r.Code != http.StatusBadRequest {
		t.Fatal(r.Code)
	}
	if r := post("/incidents/close", `{"id":"`+incident.ID+`","because":"checked production"}`); r.Code != http.StatusOK {
		t.Fatal(r.Code, r.Body.String())
	}
	closed, _ := loadAppIncident("payments", incident.ID)
	if last := closed.Events[len(closed.Events)-1]; closed.Status != "closed" || last.Who != "the dev box" {
		t.Fatalf("%+v", closed)
	}
	// The client: what it asks, and its usage.
	var asked []string
	call := func(method, path string, body, out any) error {
		asked = append(asked, method+" "+path)
		return nil
	}
	var out strings.Builder
	if _, err := appDevKitClient("incidents", []string{"close", "i-1"}, nil, &out, call); err == nil {
		t.Fatal("closed without --because")
	}
	if _, err := appDevKitClient("incidents", []string{"same", "i-2", "--as", "i-1"}, nil, &out, call); err != nil || asked[len(asked)-1] != "POST /incidents/same" {
		t.Fatal(err, asked)
	}
	if _, err := appDevKitClient("advisories", nil, nil, &out, call); err != nil || asked[len(asked)-1] != "GET /advisories" {
		t.Fatal(err, asked)
	}
}
