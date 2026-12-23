package cli

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"time"
)

// The admin page's routes for the machine and its apps, in groups:
// routes() registers each, and holds the sign-in in front of them all.

// machineRoutes are the machine's own: its state, an app's actions, machines, agents, admins, jobs and logs.
func (s *adminServer) machineRoutes(mux *http.ServeMux, reply func(http.ResponseWriter, int, any),
	decode func(http.ResponseWriter, *http.Request, any) bool,
	signedIn func(func(http.ResponseWriter, *http.Request, adminPerson)) http.HandlerFunc) {
	failure := replyError
	mux.HandleFunc("POST /api/signout", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		if cookie, err := r.Cookie(adminCookie); err == nil {
			adminEndSession(cookie.Value)
		}
		http.SetCookie(w, &http.Cookie{Name: adminCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: adminSecure(r)})
		reply(w, http.StatusOK, map[string]bool{"ok": true})
	}))
	mux.HandleFunc("GET /api/state", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		reply(w, http.StatusOK, s.state(admin))
	}))
	mux.HandleFunc("GET /api/app", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		detail, err := adminAppDetailOf(r.URL.Query().Get("name"), admin)
		if err != nil {
			// An app moved to another machine: where, and how it went.
			if moved, ok := loadAppMovedRecord(r.URL.Query().Get("name")); ok && !fileExists(filepath.Join(appsDir(), moved.App)) {
				reply(w, http.StatusOK, map[string]any{"name": moved.App, "moved": moved})
				return
			}
			failure(w, http.StatusNotFound, err)
			return
		}
		reply(w, http.StatusOK, detail)
	}))
	mux.HandleFunc("GET /api/needs", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		reply(w, http.StatusOK, adminNeedsOf(r.URL.Query().Get("name")))
	}))
	mux.HandleFunc("POST /api/needs", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		var request struct {
			IDs      []string `json:"ids"`
			Password string   `json:"password"`
		}
		if !decode(w, r, &request) {
			return
		}
		job, err := s.installJob(request.IDs, request.Password, admin)
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, job)
	}))
	mux.HandleFunc("GET /api/app/terminal", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		view, err := adminTermViewOf(r.URL.Query().Get("name"), admin)
		if err != nil {
			failure(w, http.StatusNotFound, err)
			return
		}
		reply(w, http.StatusOK, view)
	}))
	mux.HandleFunc("GET /api/app/term", signedIn(s.terminal))
	mux.HandleFunc("GET /api/presence", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		adminPresence.serve(w, r, admin.Name, admin.Name, adminSameOrigin)
	}))
	mux.HandleFunc("POST /api/action", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		var request struct {
			App    string `json:"app"`
			Action string `json:"action"`
			Why    string `json:"why"`
			Text   string `json:"text"`
			// Machine is where Move… moves the app.
			Machine string `json:"machine"`
		}
		if !decode(w, r, &request) {
			return
		}
		if request.Action == "move" {
			request.Text = request.Machine
		}
		job, err := adminActionJob(request.App, request.Action, request.Why, request.Text, admin)
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		if job, err = s.startJob(job); err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, http.StatusOK, job)
	}))
	mux.HandleFunc("POST /api/devpage", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		var request struct {
			App string `json:"app"`
		}
		if !decode(w, r, &request) {
			return
		}
		answer, err := adminOpenDevPage(request.App, admin)
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, answer)
	}))
	mux.HandleFunc("POST /api/owner", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		var request struct {
			App string `json:"app"`
		}
		if !decode(w, r, &request) {
			return
		}
		if _, err := loadApp(request.App); err != nil || !appNamePattern.MatchString(request.App) {
			failure(w, http.StatusNotFound, fmt.Errorf("no app %q on this machine", request.App))
			return
		}
		if admin.Slack == "" {
			failure(w, http.StatusBadRequest, errors.New("the admin page has no Slack member ID of yours, so the app couldn't tell it's you; add yours in People, Server, then try again"))
			return
		}
		job, err := s.startJob(adminJob{Title: "Make " + admin.Name + " an owner of " + request.App, App: request.App, By: admin.Name, Main: true,
			Args: []string{"app", "owners", request.App, "add", admin.Slack}, Said: "made themselves an owner of the app", Tried: "become an owner of the app"})
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, http.StatusOK, job)
	}))
	mux.HandleFunc("GET /api/machines", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		view, err := adminMachines()
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, http.StatusOK, view)
	}))
	mux.HandleFunc("POST /api/machines", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		var request struct {
			Action string `json:"action"` // to, forget, take, or untake
			Name   string `json:"name"`
			Key    string `json:"key"`
		}
		if !decode(w, r, &request) {
			return
		}
		answer, err := adminChangeMachines(admin, request.Action, request.Name, request.Key)
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, answer)
	}))
	mux.HandleFunc("POST /api/move/check", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		var request struct {
			App     string `json:"app"`
			Machine string `json:"machine"`
		}
		if !decode(w, r, &request) {
			return
		}
		view, err := adminMoveCheck(request.App, request.Machine)
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, view)
	}))
	mux.HandleFunc("POST /api/update", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		job, err := s.startJob(adminJob{Title: "Update hi", By: admin.Name, Args: []string{"update", "--restart"}})
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, http.StatusOK, job)
	}))
	mux.HandleFunc("GET /api/agents", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		reply(w, http.StatusOK, cachedAgentVersions(r.URL.Query().Get("fresh") != ""))
	}))
	mux.HandleFunc("POST /api/agents", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		var request struct {
			Action string `json:"action"` // update or restart
			Dev    bool   `json:"dev"`
		}
		if !decode(w, r, &request) {
			return
		}
		job := adminJob{By: admin.Name}
		switch request.Action {
		case "update":
			job.Title, job.Args = "Update the agents", []string{"agent", "update", "--no-restart"}
		case "restart":
			job.Title, job.Args = "Restart the apps on the new agents", []string{"agent", "restart"}
			if request.Dev {
				job.Title, job.Args = "Restart the apps and dev boxes on the new agents", append(job.Args, "--dev")
			}
		default:
			failure(w, http.StatusBadRequest, fmt.Errorf("no agents action %q", request.Action))
			return
		}
		job, err := s.startJob(job)
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, http.StatusOK, job)
	}))
	// The CAD program in the apps' boxes (app_solidcraft.go). Turning it on
	// downloads it, so it is a job.
	mux.HandleFunc("POST /api/solidcraft", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		var request struct {
			On bool `json:"on"`
		}
		if !decode(w, r, &request) {
			return
		}
		job := adminJob{By: admin.Name, Title: "Turn off SolidCraft", Args: []string{"server", "solidcraft", "off"}}
		if request.On {
			job.Title, job.Args[2] = "Turn on SolidCraft", "on"
		}
		job, err := s.startJob(job)
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, http.StatusOK, job)
	}))
	mux.HandleFunc("POST /api/admins", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		var request struct {
			Action string `json:"action"` // add, remove, link, or slack
			Name   string `json:"name"`
			Slack  string `json:"slack"`
			Email  string `json:"email"`
			Send   bool   `json:"send"` // the link by Slack DM, not shown
		}
		if !decode(w, r, &request) {
			return
		}
		answer, err := s.changeAdmins(admin, request.Action, request.Name, request.Slack, request.Email, request.Send)
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, answer)
	}))
	mux.HandleFunc("POST /api/netbird", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		var request struct {
			Key string `json:"key"`
		}
		if !decode(w, r, &request) {
			return
		}
		config, _ := loadAdminConfig()
		if config.Reach != adminReachPeer {
			failure(w, http.StatusBadRequest, errors.New("this machine has no podman, so the admin page has no peer of its own; it is on the machine's NetBird address"))
			return
		}
		if adminPeerJoined() {
			failure(w, http.StatusBadRequest, errors.New("the admin page's peer has joined NetBird already"))
			return
		}
		if err := adminSaveSetupKeyText(request.Key); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		adminRecord(admin.Name, "", "gave the admin page's NetBird peer its setup key")
		s.wakeReach()
		reply(w, http.StatusOK, map[string]string{"text": "The peer " + adminPeerHostname() + " joins NetBird in a minute. The page then moves to " + adminPeerHostname() + ": open it from your link again, or make a new one in People, Server."})
	}))
	mux.HandleFunc("GET /api/jobs", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		reply(w, http.StatusOK, adminJobs())
	}))
	mux.HandleFunc("GET /api/job", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		id := r.URL.Query().Get("id")
		job, err := loadAdminJob(id)
		if err != nil {
			failure(w, http.StatusNotFound, err)
			return
		}
		from, _ := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
		text, next := adminJobOutput(id, from)
		reply(w, http.StatusOK, map[string]any{"job": job, "text": text, "next": next})
	}))
	mux.HandleFunc("GET /api/logs", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		lines, cursor, err := adminLogs(r.URL.Query().Get("app"), r.URL.Query().Get("cursor"))
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, map[string]any{"lines": lines, "cursor": cursor})
	}))
	mux.HandleFunc("GET /api/activity", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		reply(w, http.StatusOK, adminActivitiesWithOrg(300))
	}))
	mux.HandleFunc("GET /api/incidents", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		reply(w, http.StatusOK, adminIncidents())
	}))
}

// spendRoutes are an app's Spend: what its model calls cost, and its limits.
func (s *adminServer) spendRoutes(mux *http.ServeMux, reply func(http.ResponseWriter, int, any),
	decode func(http.ResponseWriter, *http.Request, any) bool,
	signedIn func(func(http.ResponseWriter, *http.Request, adminPerson)) http.HandlerFunc) {
	mux.HandleFunc("GET /api/app/spend", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		name := r.URL.Query().Get("name")
		if !appNamePattern.MatchString(name) {
			reply(w, http.StatusNotFound, map[string]string{"error": "no such app"})
			return
		}
		if _, err := loadApp(name); err != nil {
			reply(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		// The last 12 months, unless a month is asked for.
		month := r.URL.Query().Get("month")
		if _, err := time.Parse("2006-01", month); err != nil {
			month = modelSpendYear
		}
		appSumModelCalls(name)
		spend := appModelSpend(name, month)
		config, _ := loadApp(name)
		answer := map[string]any{"name": name, "spend": spend, "budget": appBudgetStateOf(config, time.Now()), "may_change": admin.Machine}
		reply(w, http.StatusOK, answer)
	}))
	mux.HandleFunc("POST /api/app/spend", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		var request struct {
			Name    string   `json:"name"`
			Monthly *float64 `json:"monthly"`
			Daily   *float64 `json:"daily"`
		}
		if !decode(w, r, &request) {
			return
		}
		if !admin.Machine {
			reply(w, http.StatusForbidden, map[string]string{"error": "the machine's admins set an app's budget"})
			return
		}
		if !appNamePattern.MatchString(request.Name) {
			reply(w, http.StatusNotFound, map[string]string{"error": "no such app"})
			return
		}
		appSumModelCalls(request.Name)
		said, err := appSetBudget(request.Name, request.Monthly, request.Daily, admin.Name)
		if err != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		reply(w, http.StatusOK, map[string]string{"text": said})
	}))
}
