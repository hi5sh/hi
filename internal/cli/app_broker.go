package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The broker is the team's service: hi team __serve listens on a socket in
// the team's run/ folder, which the lead's box gets at /team/run, where the
// lead files tickets, reads the versions, the app's chats, jobs, and
// incidents, and restarts the app once in an incident. The owners build in
// the dev box, on a socket of its own (app_devwork.go), and release from
// the dev page (app_devpage.go). The lead never holds the repository's
// credentials, and nothing it asks for moves production.

const (
	appSocketName = "broker.sock"
	appSocketEnv  = "HI_APP_SOCKET"
)

// appTask is tasks/<id>.json.
type appTask struct {
	ID     string `json:"id"`
	Role   string `json:"role"`
	Agent  string `json:"agent"`
	Model  string `json:"model,omitempty"`
	Kind   string `json:"kind"`             // task or review
	On     string `json:"on,omitempty"`     // a task this one continues, on its branch
	Review string `json:"review,omitempty"` // for a review: the task it reviews
	Commit string `json:"commit,omitempty"` // for a review: the commit it reviewed
	// Next is the review or fix the broker started when this one finished;
	// Round, the review round the two belong to.
	Next    string       `json:"next,omitempty"`
	Round   int          `json:"round,omitempty"`
	Title   string       `json:"title"`
	Box     string       `json:"box"`
	Branch  string       `json:"branch,omitempty"`
	Status  string       `json:"status"`            // starting, running, done, failed, stopped, merged, discarded
	Verdict string       `json:"verdict,omitempty"` // for a review: approve or changes
	Error   string       `json:"error,omitempty"`
	Report  *agentReport `json:"report,omitempty"`
	Merged  string       `json:"merged,omitempty"` // the merge commit
	// AddedBy is who added the work to dev on the dev page (Add to
	// Preview), for the record of who put what on the preview.
	AddedBy string `json:"added_by,omitempty"`
	// Tickets are the tasks a merged change finishes, from its commits'
	// Task: #N lines, or as Add to Preview set them
	// (hi_app_dev_lasting_work.md). None: its branch's task, if it has one.
	Tickets []int `json:"tickets,omitempty"`
	// SpecsKept are the lead's spec files the task changed; the merge left
	// those changes out.
	SpecsKept []string `json:"specs_kept,omitempty"`
	// Files is the folder of files the member gets at /box/files.
	Files string `json:"files,omitempty"`
	// Session is the folder that keeps the member's conversation for the
	// piece of work (hi agent --session), and Resumes says this step goes
	// on with it (app_threads.go).
	Session string `json:"session,omitempty"`
	Resumes bool   `json:"resumes,omitempty"`
	// Approval is the message the work started on; Small, a fix started
	// without one.
	Approval *appApproval `json:"approval,omitempty"`
	Small    bool         `json:"small,omitempty"`
	// Thread is a small fix's Slack thread: the one it was asked for in
	// (--in), else that of hi's message that it started.
	Thread string `json:"thread,omitempty"`
	// Packages is what a merged task changed in the project's packages, and
	// TrustApproval the owner's yes to new install scripts.
	Packages      string       `json:"packages,omitempty"`
	TrustApproval *appApproval `json:"trust_approval,omitempty"`
	// Hints are what the broker told the lead when the task started: the
	// work it continues instead, the ideas still open.
	Hints []string `json:"hints,omitempty"`
	// Findings are the deep review's findings the task sets out to fix
	// (--finding), so the next review can say they weren't seen since.
	Findings []appTaskFinding `json:"findings,omitempty"`
	// Survey is an adopted project's first task, which hi starts
	// (app_adopt.go). UpstreamLabel and UpstreamCommit are what a task
	// with --upstream brings in from it (app_upstream.go).
	Survey         bool   `json:"survey,omitempty"`
	UpstreamLabel  string `json:"upstream_label,omitempty"`
	UpstreamCommit string `json:"upstream_commit,omitempty"`
	// Proposed is the draft pull request that offered merged work back to
	// the adopted project, on ProposeApproval, an owner's yes
	// (app_propose.go).
	Proposed        string       `json:"proposed,omitempty"`
	ProposedAt      time.Time    `json:"proposed_at,omitempty"`
	ProposeApproval *appApproval `json:"propose_approval,omitempty"`
	// Incident is the incident its failure opened, or added to; ForIncident
	// the one the lead started it for (app_incidents.go).
	Incident    string    `json:"incident,omitempty"`
	ForIncident string    `json:"for_incident,omitempty"`
	Created     time.Time `json:"created"`
	Finished    time.Time `json:"finished,omitempty"`
}

var (
	appTaskID     = regexp.MustCompile(`^t-[0-9]{1,6}$`)
	appVersionArg = regexp.MustCompile(`^v[1-9][0-9]{0,5}$`)
)

func appTaskDir(team string) string { return filepath.Join(appDir(team), "tasks") }

func loadAppTask(team, id string) (appTask, error) {
	var task appTask
	if !appTaskID.MatchString(id) {
		return task, fmt.Errorf("a shipped change is named like t-3, not %q", id)
	}
	data, err := os.ReadFile(filepath.Join(appTaskDir(team), id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return task, fmt.Errorf("no shipped change %s", id)
	}
	if err != nil {
		return task, err
	}
	return task, json.Unmarshal(data, &task)
}

func saveAppTask(team string, task appTask) error {
	data, _ := json.MarshalIndent(task, "", "  ")
	path := filepath.Join(appTaskDir(team), task.ID+".json")
	return writeFileAtomic(path, append(data, '\n'), 0o600)
}

// loadAppTasks lists a team's tasks, oldest first.
func loadAppTasks(team string) []appTask {
	entries, _ := os.ReadDir(appTaskDir(team))
	var tasks []appTask
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok {
			continue
		}
		if task, err := loadAppTask(team, id); err == nil {
			tasks = append(tasks, task)
		}
	}
	sort.Slice(tasks, func(i, j int) bool { return appTaskNumber(tasks[i].ID) < appTaskNumber(tasks[j].ID) })
	return tasks
}

func appTaskNumber(id string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(id, "t-"))
	return n
}

// ---------------------------------------------------------------------------
// the broker, on the host

type appBroker struct {
	// devNeeds is the dev box's waiting agents, for their DMs (app_devneeds.go).
	devNeeds appDevNeedsState
	// doorDesk is what other programs do at the dev page (door_dev.go).
	doorDesk doorDesk
	// devCanvasBuild is held while hi starts what waits on the board, one
	// group at a time (app_devcanvas_build.go).
	devCanvasBuild sync.Mutex
	// devQueued is the chat's queued messages (app_devqueue.go), and
	// devQueueStop ends the loop that sends them.
	devQueued    appDevQueueState
	devQueueStop <-chan struct{}
	team         string
	repo         string
	hi           string // this hi binary
	// httpsCerts is the machine's domain's certificate, for the dev page on
	// https (app_https.go); peerRestart replaces restartPeer in tests.
	httpsCerts  appHTTPSCerts
	peerRestart func()
	mu          sync.Mutex
	// previewMu keeps one preview start or stop at a time.
	previewMu sync.Mutex
	// app starts the project's box for a slot; tests replace it.
	app func(slot, name, src, data, address, command string, port, hostPort int) error
	// exposed finds a running hi net expose by name, and running says an
	// app's box runs; tests replace them.
	// devPageMu guards the dev page's address, and devPageFailed is when
	// putting it on one last failed.
	devPageMu     sync.Mutex
	devPageFailed time.Time
	// devChoices are the models and efforts picked in the dev page's chat,
	// by session, until its transcript catches up.
	devChoiceMu sync.Mutex
	devChoices  map[string]appDevChoice
	exposed     func(name string) (netExposeState, bool)
	running     func(container string) bool
	// oldImage says an app's box runs hi's base image as it was before
	// hi app rebuild built it again; tests replace it.
	oldImage func(container string) bool
	// answers says the app on a host port answers at all (app_health.go);
	// tests replace it.
	answers func(hostPort int) bool
	// removeApp removes an app's box; tests replace it.
	removeApp func(container string)
	// signalBox sends an app's box a signal, for new settings
	// (app_settings_live.go); tests replace it.
	signalBox func(container, signal string) error
	// wakeLead adds a job to the lead's Hermes that runs once, soon, with a
	// prompt, its answer delivered to a Slack thread (app_handoff.go);
	// nil in tests that don't set it.
	wakeLead func(name, prompt, deliver string) error
	// pollChannel logs what's new in the channel now; nil in tests.
	pollChannel func() error
	// channel is the team's Slack channel, to check approvals that aren't
	// logged yet and to say when a small fix starts; nil in tests.
	channel appChannelSource
	// run starts hi with arguments in repo/ and returns its stdout; tests
	// replace it.
	run func(args ...string) ([]byte, error)
	// agyRun starts hi with arguments in a folder, for Antigravity's runs
	// (app_agy.go); tests replace it.
	agyRun func(dir string, args ...string) ([]byte, error)
	// takeSnapshot backs up the team's folder, with the boxes paused; tests
	// replace it.
	takeSnapshot func(kind, label string) (appSnapshot, error)
	// restoreData puts app/ back from a snapshot; tests replace it.
	restoreData func(id string) error
	// lead answers a message from the app's chat as the lead, calling delta
	// with its text as it comes; tests replace it (app_helper.go).
	lead func(ctx context.Context, conversation, input string, pictures []appLeadPicture, delta func(string)) (string, error)
	// usage counts the use of each slot's internal relay (app_usage.go).
	usageMu sync.Mutex
	usage   map[string]*usageCounter
	// webMu guards the helper's feedback and its files (app_feedback.go).
	webMu sync.Mutex
	// sayMu guards run/say.json, the messages from hi app say.
	sayMu sync.Mutex
	// appSayMu guards appSaySent, each slot's messages to Slack in the
	// last hour (app_appsay.go).
	appSayMu   sync.Mutex
	appSaySent map[string][]time.Time
	// jobsMu guards run/jobs.json, and incidentMu the incidents
	// (app_jobs.go, app_incidents.go). started is when this broker
	// started: a box that stopped before it isn't an incident. slotLogs and
	// appExit read an app's box; tests replace them.
	jobsMu     sync.Mutex
	jobsFlock  func() // the lock on a file that goes with jobsMu (jobsLock)
	incidentMu sync.Mutex
	started    time.Time
	slotLogs   func(container string) string
	appExit    func(container string) (exit int, finished time.Time, ok bool)
	// signins are owners' sign-ins under way from Slack
	// (app_signin_slack.go).
	signins appSignins
	// peopleMu guards people.json, the keys of people signed in with /hi
	// (app_people.go).
	peopleMu sync.Mutex
	// help answers a question in the app from its guide, with no tools;
	// tests replace it. counts are the day's questions and feedback, for
	// the limits (app_feedback.go).
	help   func(ctx context.Context, team string, messages []appHelpTurn, delta func(string)) (string, error)
	counts appWebCounts
	// users is the app's sign-in's memory of team.json and Slack
	// (app_users.go).
	users appUsersState
	// mcp keeps the app's MCP sessions, for the lead (app_mcp.go).
	mcp appMCPApps
}

func newAppBroker(team, hi string) *appBroker {
	b := &appBroker{team: team, repo: filepath.Join(appDir(team), "repo"), hi: hi}
	b.help = appHelpModel
	b.started = time.Now()
	b.slotLogs = func(container string) string {
		return b.lastLines(container, appIncidentLogLines)
	}
	b.appExit = b.appExitState
	b.lead = func(context.Context, string, string, []appLeadPicture, func(string)) (string, error) {
		return "", errors.New("the lead's API server isn't set up")
	}
	b.app = b.startApp
	b.takeSnapshot = func(kind, label string) (appSnapshot, error) {
		return appTakeSnapshot(team, kind, label, appPause)
	}
	b.restoreData = func(id string) error { return appRestoreData(team, id) }
	// An internal address is always there: its peer and relay are the
	// team's own, not an exposure.
	b.exposed = func(name string) (netExposeState, bool) {
		if appIsInternal(name) {
			return netExposeState{Name: name}, true
		}
		return appExposed(name)
	}
	b.running = b.appRunning
	b.oldImage = b.appOnOldImage
	b.answers = appBoxAnswers
	b.removeApp = func(container string) { b.engineOutput("rm", "-f", container) }
	b.signalBox = func(container, signal string) error {
		_, err := b.engineOutput("kill", "--signal", signal, container)
		return err
	}
	b.agyRun = appAgyRunIn(hi)
	b.run = func(args ...string) ([]byte, error) {
		// What a member or a preview starts must outlive a restart of the
		// team; only the waiters belong to it, and resume starts them again.
		name, all := b.hi, args
		if !(len(args) > 1 && args[0] == "agent" && args[1] == "wait") {
			name, all = appOutsideService(b.hi, args)
		}
		command := exec.Command(name, all...)
		command.Dir = b.repo
		var stderr strings.Builder
		command.Stderr = &stderr
		out, err := command.Output()
		if err != nil {
			return out, fmt.Errorf("%w: %s", err, strings.ReplaceAll(lastLines(strings.TrimSpace(stderr.String()), 3), "\n", " "))
		}
		return out, nil
	}
	return b
}

// listen opens the lead's socket, then serves it until ctx ends.
func (b *appBroker) listen(ctx context.Context, socket string) (func() error, error) {
	return b.listenWith(ctx, socket, b.handler())
}

// listenHost opens the host's socket, which no box sees.
func (b *appBroker) listenHost(ctx context.Context, socket string) (func() error, error) {
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return nil, err
	}
	return b.listenWith(ctx, socket, b.hostHandler())
}

func (b *appBroker) listenWith(ctx context.Context, socket string, handler http.Handler) (func() error, error) {
	listener, err := listenUnix(socket)
	if err != nil {
		return nil, err
	}
	return func() error { return b.serve(ctx, listener, handler) }, nil
}

func (b *appBroker) serve(ctx context.Context, listener net.Listener, handler http.Handler) error {
	server := &http.Server{Handler: handler}
	go func() {
		<-ctx.Done()
		server.Close()
	}()
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// resume picks up tasks that were running when the broker last stopped.
func (b *appBroker) resume() {
	for _, task := range loadAppTasks(b.team) {
		if task.Status != "running" && task.Status != "starting" {
			continue
		}
		// From hi 2.4 the lead hands out no work: what ran is let go.
		task.Status, task.Error, task.Finished = "stopped", "hi 2.4 builds in the dev box; the lead no longer hands out tasks", time.Now().UTC()
		saveAppTask(b.team, task)
	}
	b.resumeDeepReviews()
	b.resumeBrainstorms()
	for _, record := range loadAppAgys(b.team) {
		if record.Status == "running" {
			go b.watchAgy(record.ID)
		}
	}
}

func (b *appBroker) handler() http.Handler {
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, value any, err error) {
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		json.NewEncoder(w).Encode(value)
	}
	mux.HandleFunc("GET /env", func(w http.ResponseWriter, r *http.Request) {
		secrets, err := loadAppSecrets(b.team)
		reply(w, appEnvNames(secrets), err)
	})
	// The lead files what the people ask for; it doesn't close tickets.
	mux.HandleFunc("POST /ticket", func(w http.ResponseWriter, r *http.Request) {
		var request appTicketRequest
		if err := decodeBody(r, appMaxAttachments*4/3+1<<20, &request); err != nil {
			reply(w, nil, err)
			return
		}
		if request.Action == "close" || appTicketOwnerActions[request.Action] {
			reply(w, nil, errors.New("the owners close tasks, once the work is shipped, and keep them tidy on the dev page; add what you know with hi app task comment"))
			return
		}
		request.Author = "the lead"
		if request.Action == "add" || request.Action == "comment" {
			request.Files = append(request.Files, b.threadFiles(request)...)
		}
		result, err := b.ticketDo(request)
		reply(w, result, err)
	})
	// The app's knowledge: the Slack channels it records, and their memory
	// (app_slack_ingest.go).
	mux.Handle(appSlackIngestPath+"/", b.slackIngestHandler(knowledgeFromLead))
	mux.Handle(appKnowledgePath+"/", b.slackIngestHandler(knowledgeFromLead))
	mux.HandleFunc("GET /slack/file", func(w http.ResponseWriter, r *http.Request) {
		file, err := b.devSlackFile(r)
		reply(w, file, err)
	})
	mux.HandleFunc("GET /data", func(w http.ResponseWriter, r *http.Request) {
		reply(w, appDataFolders(b.team, b.running), nil)
	})
	// Antigravity, for someone in a thread who may ask the team for work.
	mux.HandleFunc("GET /agy", func(w http.ResponseWriter, r *http.Request) {
		text, err := b.showAgy(r.URL.Query().Get("id"), false)
		reply(w, map[string]string{"text": text}, err)
	})
	mux.HandleFunc("POST /agy", func(w http.ResponseWriter, r *http.Request) {
		var request appAgyRequest
		if err := decodeBody(r, 1<<20, &request); err != nil {
			reply(w, nil, err)
			return
		}
		record, err := b.leadAgy(request)
		reply(w, record, err)
	})
	mux.HandleFunc("GET /helper", func(w http.ResponseWriter, r *http.Request) {
		config, err := loadApp(b.team)
		reply(w, appHelperLine(config), err)
	})
	mux.HandleFunc("GET /web", func(w http.ResponseWriter, r *http.Request) {
		reply(w, appWebList(b.team, time.Now()), nil)
	})
	mux.HandleFunc("GET /web/show", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if strings.HasPrefix(id, "f-") {
			text, err := appFeedbackShow(b.team, id)
			reply(w, text, err)
			return
		}
		text, err := appWebShow(b.team, id)
		reply(w, text, err)
	})
	mux.HandleFunc("GET /web/questions", func(w http.ResponseWriter, r *http.Request) {
		reply(w, appWebQuestionsText(b.team, time.Now()), nil)
	})
	mux.HandleFunc("GET /web/may", func(w http.ResponseWriter, r *http.Request) {
		config, err := loadApp(b.team)
		user := r.URL.Query().Get("user")
		if err == nil && (!slackIDPattern.MatchString(user) || !b.appMayAsk(config, user)) {
			err = fmt.Errorf("%s may not ask the team for work", user)
		}
		reply(w, "yes", err)
	})
	mux.HandleFunc("POST /web/link", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			User string `json:"user"`
			Dev  bool   `json:"dev,omitempty"`
		}
		if err := decodeBody(r, 4096, &request); err != nil {
			reply(w, nil, err)
			return
		}
		line, err := b.webLink(request.User, request.Dev)
		reply(w, line, err)
	})
	mux.HandleFunc("POST /web/signin", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			User     string `json:"user"`
			Provider string `json:"provider"`
		}
		if err := decodeBody(r, 4096, &request); err != nil {
			reply(w, nil, err)
			return
		}
		line, err := b.webSignin(request.User, request.Provider)
		reply(w, line, err)
	})
	// An owner's Allow or Say no on a site the dev box asked for, in Slack.
	mux.HandleFunc("POST /web/site", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			User   string `json:"user"`
			Value  string `json:"value"`
			Allow  bool   `json:"allow"`
			Action string `json:"action"` // keep or undo, on what hi's check allowed
		}
		if err := decodeBody(r, 4096, &request); err != nil {
			reply(w, nil, err)
			return
		}
		var line string
		var err error
		switch request.Action {
		case "keep", "undo":
			line, err = b.webSiteCheck(request.User, request.Value, request.Action == "keep")
		default:
			line, err = b.webSite(request.User, request.Value, request.Allow)
		}
		reply(w, line, err)
	})
	b.incidentRoutes(mux, reply)
	mux.HandleFunc("GET /upstream", func(w http.ResponseWriter, r *http.Request) {
		view, err := b.upstream()
		reply(w, view, err)
	})
	mux.HandleFunc("GET /versions", func(w http.ResponseWriter, r *http.Request) {
		view, err := appVersionsReport(b.team)
		reply(w, view, err)
	})
	mux.HandleFunc("POST /mcp/{slot}", b.leadMCPRoute)
	// An owner asked the lead to start a task in the dev box.
	mux.HandleFunc("POST /start", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Number int    `json:"number"`
			User   string `json:"user"`
		}
		if err := decodeBody(r, 4096, &request); err != nil {
			reply(w, nil, err)
			return
		}
		line, err := b.leadStart(request.Number, request.User)
		reply(w, line, err)
	})
	return mux
}

// commitSpecs commits the lead's changes to the project's specs folder to
// the team's branch, and pushes them when the team has a remote. They are
// the only commits that skip review: documentation, not code.
func (b *appBroker) commitSpecs() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	config, err := loadApp(b.team)
	if err != nil {
		return err
	}
	return b.commitSpecsLocked(config)
}

func (b *appBroker) commitSpecsLocked(config appConfig) error {
	if boxGit(b.repo, "status", "--porcelain", "--", appSpecsPath) == "" {
		return nil
	}
	if current := boxGit(b.repo, "branch", "--show-current"); current != config.Branch {
		return fmt.Errorf("repo/ is on %s, not %s", current, config.Branch)
	}
	if out, err := appGit(b.repo, "add", "-A", "--", appSpecsPath); err != nil {
		return fmt.Errorf("git add: %s", out)
	}
	if out, err := appGit(b.repo, "commit", "-q", "-m", "Update the specs", "--", appSpecsPath); err != nil {
		return fmt.Errorf("git commit: %s", out)
	}
	if config.Remote != "" {
		if out, err := appGit(b.repo, "push", "-q", "origin", config.Branch); err != nil {
			return fmt.Errorf("committed, but git push failed: %s", qFirstLine(out, err.Error()))
		}
	}
	return nil
}

func appIsAncestor(repo, branch, of string) bool {
	if branch == "" {
		return false
	}
	return appGitCommand(repo, "merge-base", "--is-ancestor", branch, of).Run() == nil
}

// appGit runs git in the repository as the team's lead.
func appGit(repo string, args ...string) (string, error) {
	name := firstNonEmpty(boxGit(repo, "config", "user.name"), "hi app")
	email := firstNonEmpty(boxGit(repo, "config", "user.email"), "team@hi.invalid")
	out, err := appGitCommand(repo, append([]string{"-c", "user.name=" + name, "-c", "user.email=" + email}, args...)...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// ---------------------------------------------------------------------------
// the lead's commands, in its box

// appLeadUsage is hi app --help in the lead's box: the commands from
// the hi-team skill's table, so the two never differ.
func appLeadUsage() string {
	var text strings.Builder
	text.WriteString("The app's commands, for its lead (the hi-team skill says when to use each):\n\n")
	for _, line := range strings.Split(appSkill(appConfig{Name: "<name>"}), "\n") {
		if !strings.HasPrefix(line, "| hi app ") {
			continue
		}
		cells := strings.Split(strings.ReplaceAll(strings.Trim(line, "| "), `\|`, "\x00"), " | ")
		if len(cells) != 2 {
			continue
		}
		fmt.Fprintf(&text, "  %s\n      %s\n", strings.ReplaceAll(cells[0], "\x00", "|"), strings.ReplaceAll(cells[1], "\x00", "|"))
	}
	return text.String()
}

var appLeadCommands = map[string]bool{"versions": true, "web": true, "alert": true, "mcp": true, "agy": true}

// appLeadOrHost are commands both the lead and the people on the machine
// have; in the lead's box they go to its socket.
var appLeadOrHost = map[string]bool{"slack": true, "knowledge": true, "env": true, "helper": true, "data": true, "upstream": true, "jobs": true, "incidents": true, "advisories": true,
	"task": true, "tasks": true, "ticket": true, "tickets": true}

func runAppLeadCommand(command string, args []string, stdin io.Reader, stdout io.Writer) error {
	socket := os.Getenv(appSocketEnv)
	if socket == "" {
		return errors.New("hi app " + command + " is for an app's lead, in its box; on this machine, hi app status <name> shows an app")
	}
	client := appSocketClient(socket)
	call := func(method, path string, body any, out any) error {
		var reader io.Reader
		if body != nil {
			data, _ := json.Marshal(body)
			reader = strings.NewReader(string(data))
		}
		request, _ := http.NewRequest(method, "http://team"+path, reader)
		response, err := client.Do(request)
		if err != nil {
			return fmt.Errorf("the app's broker isn't answering: %w", err)
		}
		defer response.Body.Close()
		data, _ := io.ReadAll(response.Body)
		if response.StatusCode != http.StatusOK {
			var failure struct{ Error string }
			json.Unmarshal(data, &failure)
			return errors.New(firstNonEmpty(failure.Error, response.Status))
		}
		return json.Unmarshal(data, out)
	}
	switch command {
	case "slack", "knowledge":
		return appSlackClient("hi app "+command, args, stdout, call)
	case "mcp":
		return runAppMCPBridge(args, stdin, stdout, client)
	case "task", "tasks", "ticket", "tickets":
		if len(args) > 0 && args[0] == "start" {
			// Hermes tells its commands who wrote: only an owner starts work.
			number, err := strconv.Atoi(strings.TrimPrefix(strings.Join(args[1:], ""), "#"))
			if len(args) != 2 || err != nil {
				return usageError{"usage: hi app task start <n>  (when an owner asks: work on it starts in the dev box)"}
			}
			var line string
			if err := call("POST", "/start", map[string]any{"number": number, "user": os.Getenv("HERMES_SESSION_USER_ID")}, &line); err != nil {
				return err
			}
			fmt.Fprintln(stdout, line)
			return nil
		}
		request, err := parseAppTicketArgs(args, stdin)
		if err != nil {
			return err
		}
		// Hermes tells its commands the conversation they're in: the files
		// shared there go with the ticket.
		if request.Action == "add" || request.Action == "comment" {
			request.Chat = os.Getenv("HERMES_SESSION_CHAT_ID")
			request.Thread = firstNonEmpty(os.Getenv("HERMES_SESSION_THREAD_ID"), os.Getenv("HERMES_SESSION_MESSAGE_ID"))
		}
		var result appTicketResult
		if err := call("POST", "/ticket", request, &result); err != nil {
			return err
		}
		if request.Action == "files" {
			return appSaveFetchedTicketFiles(request.Number, result, stdout)
		}
		printAppTicketResult(request, result, stdout)
		return nil
	case "env":
		if len(args) != 0 {
			return usageError{"usage: hi app env (the names of the settings the app gets; the people add them on the machine)"}
		}
		var names []string
		if err := call("GET", "/env", nil, &names); err != nil {
			return err
		}
		if len(names) == 0 {
			fmt.Fprintln(stdout, "The app gets no settings. The people add them on the machine: hi app env <name> KEY=VALUE")
		} else {
			fmt.Fprintf(stdout, "The app gets these settings as environment variables: %s\n", strings.Join(names, ", "))
		}
		fmt.Fprintf(stdout, "A setting marked production only isn't in the preview: there the app must do without it. The people set those on the machine with hi app env <name> --production KEY, for a key that sends, posts, orders, or pays per call.\n")
		fmt.Fprintf(stdout, "Models: $OPENROUTER_BASE_URL with $OPENROUTER_API_KEY, in previews and production; the preview's calls stop for the day at a limit ($5 unless the people set another), and production's have none. $HI_SLOT says which one the app is (preview or production), and $HI_DATA_DIR is its data folder.\n")
	case "agy":
		// Hermes tells its commands who wrote, and where: the thread's
		// files go with the run, and what it makes comes back there.
		return appAgyClient(args, stdin, stdout, call, false, appAgyRequest{User: os.Getenv("HERMES_SESSION_USER_ID"),
			Chat: os.Getenv("HERMES_SESSION_CHAT_ID"), Thread: firstNonEmpty(os.Getenv("HERMES_SESSION_THREAD_ID"), os.Getenv("HERMES_SESSION_MESSAGE_ID"))})
	case "versions":
		if len(args) != 0 {
			return usageError{"usage: hi app versions"}
		}
		var view appVersionsView
		if err := call("GET", "/versions", nil, &view); err != nil {
			return err
		}
		printAppVersions(view, stdout)
	case "data":
		if len(args) != 0 {
			return usageError{"usage: hi app data  (the data folders; the owners fork and copy them on the dev page)"}
		}
		var folders []appDataFolder
		if err := call("GET", "/data", nil, &folders); err != nil {
			return err
		}
		printAppDataFolders(stdout, folders)
		fmt.Fprintln(stdout, "The app sees its own as $HI_DATA_DIR, and $HI_SLOT says which it is. Production owns the data; the preview runs on a fork of it, and what it writes stays its own. The owners give the preview a new fork, or production the preview's data, from the dev box and the dev page.")
	case "helper":
		if len(args) != 0 {
			return usageError{"usage: hi app helper  (whether the app has the helper; the owners turn it on or off on the dev page)"}
		}
		var line string
		if err := call("GET", "/helper", nil, &line); err != nil {
			return err
		}
		fmt.Fprintln(stdout, line)
	case "web":
		usage := usageError{"usage: hi app web  (the feedback in the app, last week)\n       hi app web show <feedback>\n       hi app web questions  (what people asked the app's help)\n       hi app web link --user <Slack member ID>  (DM someone their own links: the app's, and the dev page for owners and developers)\n       hi app web signin chatgpt|claude --user <Slack member ID>  (an owner signs the app in again, in a DM)"}
		var line string
		switch {
		case len(args) == 0:
			if err := call("GET", "/web", nil, &line); err != nil {
				return err
			}
		case len(args) == 1 && args[0] == "questions":
			if err := call("GET", "/web/questions", nil, &line); err != nil {
				return err
			}
		case len(args) == 3 && args[0] == "may" && args[1] == "--user":
			// For the plugin: whether someone's DM is the lead's to answer.
			if err := call("GET", "/web/may?user="+url.QueryEscape(args[2]), nil, &line); err != nil {
				return err
			}
		case len(args) == 3 && args[0] == "link" && args[1] == "--user":
			if err := call("POST", "/web/link", map[string]string{"user": args[2]}, &line); err != nil {
				return err
			}
		case len(args) == 4 && args[0] == "link" && args[1] == "--user" && args[3] == "--dev":
			// For the plugin: /hi-<team> dev, owners only.
			if err := call("POST", "/web/link", map[string]any{"user": args[2], "dev": true}, &line); err != nil {
				return err
			}
		case len(args) == 4 && args[0] == "signin" && args[2] == "--user":
			// For the plugin: /hi-<team> signin chatgpt|claude, owners only.
			if err := call("POST", "/web/signin", map[string]string{"provider": args[1], "user": args[3]}, &line); err != nil {
				return err
			}
		case len(args) == 5 && args[0] == "site" && (args[2] == "allow" || args[2] == "no") && args[3] == "--user":
			// For the plugin: an owner's Allow or Say no in the channel,
			// with the button's value (the site and the ask's key).
			if err := call("POST", "/web/site", map[string]any{"user": args[4], "value": args[1], "allow": args[2] == "allow"}, &line); err != nil {
				return err
			}
		case len(args) == 5 && args[0] == "site" && (args[2] == "keep" || args[2] == "undo") && args[3] == "--user":
			// For the plugin: Keep or Undo on what hi's check allowed.
			if err := call("POST", "/web/site", map[string]any{"user": args[4], "value": args[1], "action": args[2]}, &line); err != nil {
				return err
			}
		case len(args) == 2 && args[0] == "show":
			if err := call("GET", "/web/show?id="+url.QueryEscape(args[1]), nil, &line); err != nil {
				return err
			}
		default:
			return usage
		}
		fmt.Fprintln(stdout, strings.TrimRight(line, "\n"))
	case "jobs", "incidents", "alert":
		return runAppIncidentLeadCommand(command, args, stdout, call)
	case "advisories":
		var view appAdvisoriesView
		if err := call("GET", "/advisories", nil, &view); err != nil {
			return err
		}
		printAppAdvisories(view, stdout)
		return nil
	case "upstream":
		if len(args) != 0 {
			return usageError{"usage: hi app upstream"}
		}
		var view appUpstreamView
		if err := call("GET", "/upstream", nil, &view); err != nil {
			return err
		}
		printAppUpstream(view, stdout)
	}
	return nil
}

// appReadAttachment reads a file to send with a message.
func appReadAttachment(path string) (appAttachment, error) {
	info, err := os.Stat(path)
	if err != nil {
		return appAttachment{}, err
	}
	if !info.Mode().IsRegular() {
		return appAttachment{}, fmt.Errorf("%s isn't a file; attach files one by one", path)
	}
	if info.Size() > appMaxAttachment {
		return appAttachment{}, fmt.Errorf("%s is larger than %d MB", path, appMaxAttachment>>20)
	}
	data, err := os.ReadFile(path)
	return appAttachment{Name: filepath.Base(path), Data: data}, err
}

// appSocketCallTimeout is how long a command waits on the app's service
// for its answer: longer than the longest work the service does in one
// call (a Preview that waits for its app, 30 minutes). A service that
// took the call and never answered held the command, and the agent that
// ran it, for ever.
const appSocketCallTimeout = 45 * time.Minute

// appSocketClient calls the app's service on one of its sockets.
func appSocketClient(socket string) *http.Client {
	return unixHTTPClient(socket, appSocketCallTimeout)
}
