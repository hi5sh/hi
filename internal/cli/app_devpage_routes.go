package cli

import (
	"cmp"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The dev page's routes, in groups: each group is registered by
// devPageHandler, which holds the one gate in front of them all.

// devStateRoutes are the dev page's own state, and what its box may read on the web.
func (b *appBroker) devStateRoutes(mux *http.ServeMux, builder func(http.ResponseWriter, *http.Request) (appPersonKey, bool),
	reply func(http.ResponseWriter, int, any), failure func(http.ResponseWriter, int, error), decode func(http.ResponseWriter, *http.Request, any) bool) {
	mux.HandleFunc("POST "+appDevPagePrefix+"api/site", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			Host   string `json:"host"`
			Allow  bool   `json:"allow"`
			Remove bool   `json:"remove"`
			Keep   bool   `json:"keep"` // what hi's check allowed: keep it, or
			Undo   bool   `json:"undo"` // take it off and say no
		}
		if !decode(w, r, &request) {
			return
		}
		var err error
		switch {
		case request.Keep:
			err = b.devSiteKeep(person, request.Host)
		case request.Undo:
			err = b.devSiteUndo(person, request.Host)
		case request.Remove:
			err = b.devSiteRemove(request.Host)
		default:
			err = b.devSiteDecide(person, request.Host, request.Allow)
		}
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{})
	})
	// An owner's change to the app's web reads: its country, or reading a
	// site against its robots.txt (app_firecrawl.go).
	mux.HandleFunc("POST "+appDevPagePrefix+"api/web", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			Country string `json:"country"`
			Host    string `json:"host"`
			Why     string `json:"why"`
			Obey    bool   `json:"obey"`
		}
		if !decode(w, r, &request) {
			return
		}
		if err := b.devWebSet(person, request.Country, request.Host, request.Why, request.Obey); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{})
	})
	mux.HandleFunc("GET "+appDevPagePrefix+"api/state", func(w http.ResponseWriter, r *http.Request) {
		if person, level, err := b.devPagePerson(r); err != nil {
			failure(w, http.StatusUnauthorized, err)
		} else {
			reply(w, http.StatusOK, b.devPageView(person, level))
		}
	})
}

// devTicketRoutes are the tasks on the dev page: list, add, show, edit, note, delete.
func (b *appBroker) devTicketRoutes(mux *http.ServeMux, builder func(http.ResponseWriter, *http.Request) (appPersonKey, bool),
	reply func(http.ResponseWriter, int, any), failure func(http.ResponseWriter, int, error), decode func(http.ResponseWriter, *http.Request, any) bool) {
	mux.HandleFunc("GET "+appDevPagePrefix+"api/tickets", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		result, err := appDevPageTickets(b.team, r.URL.Query().Get("fresh") != "", r.URL.Query().Get("closed") != "")
		if err != nil {
			failure(w, http.StatusBadGateway, err)
			return
		}
		// Covers: the open combined tasks' tasks, which the list shows in
		// them; Sent: the workspace each open task went into, by its branch.
		reply(w, http.StatusOK, struct {
			appTicketResult
			Covers map[string][]int  `json:"covers,omitempty"`
			Sent   map[string]string `json:"sent,omitempty"`
		}{result, appDevOpenCovers(b.team, result.Tickets), appDevOpenSent(b.team, result.Tickets)})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/ticket", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			Title string          `json:"title"`
			Body  string          `json:"body"`
			Files []appAttachment `json:"files,omitempty"`
			// Given are files that are on the board (Canvas) already.
			Given []appCanvasFile `json:"given,omitempty"`
		}
		// The files come base64 in the JSON: a third more than they are.
		if err := decodeBody(r, appMaxAttachments/3*4+64<<10, &request); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		given, err := readAppCanvasFiles(b.team, request.Given)
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		ticket, err := appDevAddTicket(b.team, person.Name, request.Title, request.Body, append(given, request.Files...))
		if err != nil {
			failure(w, http.StatusBadGateway, err)
			return
		}
		reply(w, http.StatusOK, ticket)
	})
	mux.HandleFunc("GET "+appDevPagePrefix+"api/ticket", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		number, _ := strconv.Atoi(r.URL.Query().Get("number"))
		result, err := appTicketDo(b.team, appTicketRequest{Action: "show", Number: number})
		if err != nil || result.Ticket == nil {
			failure(w, http.StatusBadGateway, cmp.Or(err, fmt.Errorf("no task #%d", number)))
			return
		}
		reply(w, http.StatusOK, result.Ticket)
	})
	mux.HandleFunc("GET "+appDevPagePrefix+"api/ticket/file", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		number, _ := strconv.Atoi(r.URL.Query().Get("number"))
		name := r.URL.Query().Get("name")
		if !slices.Contains(appTicketFileNames(b.team, number), name) {
			failure(w, http.StatusNotFound, fmt.Errorf("task #%d has no file %q", number, name))
			return
		}
		appDevServeAttachment(w, r, filepath.Join(appTicketFilesDir(b.team, number), name))
	})
	// Deleting a comment (with the files it attached) or a file: an
	// owner's, logged with their name like the page's other actions.
	mux.HandleFunc("POST "+appDevPagePrefix+"api/ticket/delete", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		var request struct {
			Number  int    `json:"number"`
			Comment string `json:"comment,omitempty"`
			Name    string `json:"name,omitempty"`
		}
		if !decode(w, r, &request) {
			return
		}
		action := appTicketRequest{Action: "delete-comment", Number: request.Number, Comment: request.Comment}
		if request.Name != "" {
			action = appTicketRequest{Action: "delete-file", Number: request.Number, Name: request.Name}
		}
		if _, err := appTicketDo(b.team, action); err != nil {
			failure(w, http.StatusBadGateway, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{})
	})
	// Editing the ticket's title and text, or a comment, as on GitHub.
	mux.HandleFunc("POST "+appDevPagePrefix+"api/ticket/edit", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		var request struct {
			Number  int    `json:"number"`
			Comment string `json:"comment,omitempty"`
			Title   string `json:"title,omitempty"`
			Body    string `json:"body"`
		}
		if !decode(w, r, &request) {
			return
		}
		action := appTicketRequest{Action: "edit", Number: request.Number, Title: strings.TrimSpace(request.Title), Body: strings.TrimSpace(request.Body)}
		switch {
		case request.Comment != "":
			action.Action, action.Comment, action.Title = "edit-comment", request.Comment, ""
			if action.Body == "" {
				failure(w, http.StatusBadRequest, errors.New("a comment needs text; delete it instead"))
				return
			}
		case action.Title == "":
			failure(w, http.StatusBadRequest, errors.New("a task needs a title"))
			return
		}
		if _, err := appTicketDo(b.team, action); err != nil {
			failure(w, http.StatusBadGateway, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/ticket/note", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			Number int             `json:"number"`
			Body   string          `json:"body"`
			Files  []appAttachment `json:"files,omitempty"`
			Given  []appCanvasFile `json:"given,omitempty"` // as for api/ticket
		}
		if err := decodeBody(r, appMaxAttachments/3*4+64<<10, &request); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		given, err := readAppCanvasFiles(b.team, request.Given)
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		request.Files = append(given, request.Files...)
		body := strings.TrimSpace(request.Body)
		if body == "" && len(request.Files) == 0 {
			failure(w, http.StatusBadRequest, errors.New("the note is empty"))
			return
		}
		if body != "" {
			body += "\n\n"
		}
		body += "From " + person.Name + " on the dev page."
		if _, err := appTicketDo(b.team, appTicketRequest{Action: "comment", Number: request.Number, Body: body, Author: person.Name, Files: request.Files}); err != nil {
			failure(w, http.StatusBadGateway, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{})
	})
}

// devStartRoutes start work on a task, and set what a piece of work shows.
func (b *appBroker) devStartRoutes(mux *http.ServeMux, builder func(http.ResponseWriter, *http.Request) (appPersonKey, bool),
	reply func(http.ResponseWriter, int, any), failure func(http.ResponseWriter, int, error), decode func(http.ResponseWriter, *http.Request, any) bool) {
	mux.HandleFunc("POST "+appDevPagePrefix+"api/start", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			Ticket int    `json:"ticket"`
			Agent  string `json:"agent,omitempty"`
		}
		if !decode(w, r, &request) {
			return
		}
		config, err := loadApp(b.team)
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		branch, workspace, err := appDevStartPage(config, request.Ticket, request.Agent, person.Name)
		appDevStartedUser(b.team, branch, person.User)
		if err != nil && branch == "" {
			failure(w, http.StatusBadRequest, err)
			return
		}
		answer := map[string]string{"branch": branch, "workspace": workspace}
		if err != nil {
			answer["warning"] = err.Error()
		}
		reply(w, http.StatusOK, answer)
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/start-new", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			Text  string          `json:"text"`
			Agent string          `json:"agent"`
			Files []appAttachment `json:"files,omitempty"`
			// Own starts it in a new workspace of its own; else it goes to
			// Workspace, the one open, or to Work.
			Own       bool   `json:"own,omitempty"`
			Workspace string `json:"workspace,omitempty"`
		}
		if err := decodeBody(r, appMaxAttachments/3*4+64<<10, &request); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		config, err := loadApp(b.team)
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		if !request.Own {
			ticket, sent, err := b.devStartNewInto(person.Name, request.Text, request.Agent, request.Files, request.Workspace, "on the dev page")
			if err != nil && ticket.Number == 0 {
				failure(w, http.StatusBadRequest, err)
				return
			}
			answer := map[string]any{"ticket": ticket.Number, "branch": sent.Branch, "workspace": sent.Workspace, "text": sent.Text}
			if err != nil {
				answer["warning"] = err.Error()
			}
			reply(w, http.StatusOK, answer)
			return
		}
		ticket, branch, workspace, err := appDevStartNew(config, person.Name, request.Text, request.Agent, request.Files)
		appDevStartedUser(b.team, branch, person.User)
		if err != nil && branch == "" {
			failure(w, http.StatusBadRequest, err)
			return
		}
		answer := map[string]any{"ticket": ticket.Number, "branch": branch, "workspace": workspace}
		if err != nil {
			answer["warning"] = err.Error()
		}
		reply(w, http.StatusOK, answer)
	})
	// Start on a task: it goes into the workspace open in Chat, or Work.
	mux.HandleFunc("POST "+appDevPagePrefix+"api/send", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			Numbers   []int  `json:"numbers"`
			Workspace string `json:"workspace,omitempty"`
			Agent     string `json:"agent,omitempty"`
		}
		if !decode(w, r, &request) {
			return
		}
		if request.Workspace != "" && !appDevWorkspaceID.MatchString(request.Workspace) {
			failure(w, http.StatusBadRequest, fmt.Errorf("%q isn't a workspace", request.Workspace))
			return
		}
		result, err := b.sendTasks(appDevSendRequest{Numbers: request.Numbers, Workspace: request.Workspace, Agent: request.Agent, By: person.Name})
		if result.Opened {
			appDevStartedUser(b.team, result.Branch, person.User)
		}
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, result)
	})
	// What Add to Preview ticks: the tasks the work's commits name, and
	// the others sent into its workspace, not ticked.
	mux.HandleFunc("GET "+appDevPagePrefix+"api/ship/tasks", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		space, err := appDevWorkspace(b.team, r.URL.Query().Get("workspace"))
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		named, sent := b.devShipCandidates(space.Branch)
		reply(w, http.StatusOK, map[string]any{"named": named, "sent": sent})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/focus", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		var request struct {
			Workspace string `json:"workspace"`
		}
		if !decode(w, r, &request) {
			return
		}
		// herdr names workspaces w1, w2, ..., and since 0.9 wB, wC, ...
		if !appDevWorkspaceID.MatchString(request.Workspace) {
			failure(w, http.StatusBadRequest, fmt.Errorf("%q isn't a workspace", request.Workspace))
			return
		}
		var focused any
		if err := appDevHerdr(b.team, &focused, "workspace", "focus", request.Workspace); err != nil {
			failure(w, http.StatusBadGateway, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/public", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			Address string `json:"address"`
			On      bool   `json:"on"`
		}
		if !decode(w, r, &request) {
			return
		}
		if err := b.devPagePublic(request.Address, request.On, person.Name+" on the dev page"); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{})
	})
	// Close or reopen a task from the page: Done on a task, or Reopen.
	mux.HandleFunc("POST "+appDevPagePrefix+"api/ticket/state", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			Number int    `json:"number"`
			Close  bool   `json:"close"`
			Note   string `json:"note,omitempty"`
		}
		if !decode(w, r, &request) {
			return
		}
		action, said := "reopen", "Reopened"
		if request.Close {
			action, said = "close", "Closed"
		}
		body := strings.TrimSpace(strings.TrimSpace(request.Note) + "\n\n" + said + " by " + person.Name + " on the dev page.")
		if _, err := appTicketDo(b.team, appTicketRequest{Action: action, Number: request.Number, Body: body, Author: person.Name}); err != nil {
			failure(w, http.StatusBadGateway, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{"text": fmt.Sprintf("Task #%d is %s.", request.Number, map[bool]string{true: "closed", false: "open again"}[request.Close])})
	})
	// Show dev: dev as it is on the preview again, after a branch was tried
	// there.
	mux.HandleFunc("POST "+appDevPagePrefix+"api/preview-dev", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		state, err := b.preview(appPreviewRequest{})
		if err != nil {
			failure(w, http.StatusBadGateway, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{"text": "Dev is on the preview again: " + firstNonEmpty(state.URL, "(no address yet)")})
	})
	// The Preview's frame was sent on to an origin the page doesn't frame
	// (a sign-in in front of the app, most likely): kept for hi dev web.
	mux.HandleFunc("POST "+appDevPagePrefix+"api/preview/blocked", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		var request struct {
			Slot string `json:"slot"`
			To   string `json:"to"`
		}
		if !decode(w, r, &request) {
			return
		}
		if err := b.devFrameBlocked(request.Slot, request.To); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{})
	})
}

// devShipRoutes are Ship, Preview, pushed branches, help, finish, settings and Release.
func (b *appBroker) devShipRoutes(mux *http.ServeMux, builder func(http.ResponseWriter, *http.Request) (appPersonKey, bool),
	reply func(http.ResponseWriter, int, any), failure func(http.ResponseWriter, int, error), decode func(http.ResponseWriter, *http.Request, any) bool) {
	// Ship and Preview, beside a piece of work: what hi dev ship and hi dev
	// preview do in the box, by an owner's click.
	mux.HandleFunc("POST "+appDevPagePrefix+"api/ship", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			Workspace string `json:"workspace"`
			Title     string `json:"title,omitempty"`
			Preview   bool   `json:"preview,omitempty"` // only the preview
			// TakeOut is the change dev had last, taken out for this one, in
			// one step: undone if this one doesn't go in either.
			TakeOut string `json:"take_out,omitempty"`
			// Tickets are the tasks it finishes, as ticked, when TicketsSet.
			Tickets    []int `json:"tickets,omitempty"`
			TicketsSet bool  `json:"tickets_set,omitempty"`
		}
		if !decode(w, r, &request) {
			return
		}
		space, err := appDevWorkspace(b.team, request.Workspace)
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		if space.Ahead == 0 && (request.Preview || appDevTakenOut(loadAppTasks(b.team), space.Branch) == nil) {
			why := "it has no commits that dev hasn't"
			if space.Dirty {
				why += "; its changes aren't committed yet: commit them in the terminal, or ask its agent to"
			}
			failure(w, http.StatusBadRequest, fmt.Errorf("%s has nothing to ship: %s", space.Branch, why))
			return
		}
		left := ""
		if space.Dirty {
			left = " Its changes not committed stay in the worktree."
		}
		if request.Preview {
			state, err := b.previewDevBranch(space.Branch)
			if err != nil {
				failure(w, http.StatusBadGateway, err)
				return
			}
			reply(w, http.StatusOK, map[string]string{"text": fmt.Sprintf("%s is on the preview: %s%s", space.Branch, state.URL, left)})
			return
		}
		result, err := b.shipDevBranch(appDevShipRequest{Branch: space.Branch, Title: request.Title, TakeOut: request.TakeOut, By: person.Name, Tickets: request.Tickets, TicketsSet: request.TicketsSet})
		if answer, ok := b.devConflictAnswer(err); ok {
			reply(w, http.StatusConflict, answer)
			return
		}
		if err != nil {
			failure(w, http.StatusBadGateway, err)
			return
		}
		// In the page's words: the preview is the next version, dev.
		text := fmt.Sprintf("“%s” is in the next version (%s).", result.Task.Title, result.Task.ID)
		if result.Preview.URL != "" {
			text = fmt.Sprintf("“%s” is on the preview, in the next version (%s).", result.Task.Title, result.Task.ID)
		}
		if request.TakeOut != "" {
			text += " The change before it is out of the preview; its workspace keeps it, to add again."
		}
		for _, line := range []string{result.CaughtUp, result.Warning, result.Task.Error} {
			if line != "" {
				text += " " + line
			}
		}
		reply(w, http.StatusOK, map[string]string{"text": text + left})
	})
	// Try on Preview and Add to Preview, beside a branch pushed to the app's
	// GitHub or GitLab project: as for a workspace's.
	mux.HandleFunc("POST "+appDevPagePrefix+"api/pushed", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			Branch  string `json:"branch"`
			Title   string `json:"title,omitempty"`
			Preview bool   `json:"preview,omitempty"`
			TakeOut string `json:"take_out,omitempty"`
			Fetch   bool   `json:"fetch,omitempty"` // only fetch again
			// Start: work on it in the dev box, in a workspace of its own,
			// with Agent.
			Start bool   `json:"start,omitempty"`
			Agent string `json:"agent,omitempty"`
			// Inspect, with Start: a workspace for the agent to read it
			// and explain it, not to change it.
			Inspect bool `json:"inspect,omitempty"`
		}
		if !decode(w, r, &request) {
			return
		}
		config, err := loadApp(b.team)
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		if request.Fetch {
			if _, _, err := fetchAppPushed(config, true); err != nil {
				failure(w, http.StatusBadGateway, err)
				return
			}
			reply(w, http.StatusOK, map[string]string{"text": "Fetched from " + appForgeName(config.Remote) + "."})
			return
		}
		branch, err := appPushedFind(config, request.Branch)
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		if request.Start {
			name, workspace, err := appDevStartPushed(config, branch, request.Agent, person.Name, request.Inspect)
			appDevStartedUser(b.team, name, person.User)
			if err != nil && name == "" {
				failure(w, http.StatusBadRequest, err)
				return
			}
			answer := map[string]string{"branch": name, "workspace": workspace}
			if err != nil {
				answer["warning"] = err.Error()
			}
			reply(w, http.StatusOK, answer)
			return
		}
		if branch.Ahead == 0 && (request.Preview || !branch.Out) {
			failure(w, http.StatusBadRequest, fmt.Errorf("dev has everything on %s already", branch.Name))
			return
		}
		if request.Preview {
			state, err := b.previewPushedBranch(branch.Name)
			if err != nil {
				failure(w, http.StatusBadGateway, err)
				return
			}
			reply(w, http.StatusOK, map[string]string{"text": fmt.Sprintf("%s is on the preview: %s", branch.Name, state.URL)})
			return
		}
		result, err := b.shipPushedBranch(appDevShipRequest{Branch: branch.Name, Title: request.Title, TakeOut: request.TakeOut, By: person.Name})
		if answer, ok := b.devConflictAnswer(err); ok {
			reply(w, http.StatusConflict, answer)
			return
		}
		if err != nil {
			failure(w, http.StatusBadGateway, err)
			return
		}
		text := fmt.Sprintf("“%s” is in the next version (%s).", result.Task.Title, result.Task.ID)
		if result.Preview.URL != "" {
			text = fmt.Sprintf("“%s” is on the preview, in the next version (%s).", result.Task.Title, result.Task.ID)
		}
		for _, line := range []string{result.Warning, result.Task.Error} {
			if line != "" {
				text += " " + line
			}
		}
		reply(w, http.StatusOK, map[string]string{"text": text})
	})
	// Help: someone stuck on the dev page asks the app's developers (else its
	// owners) in the app's channel, with what went wrong.
	mux.HandleFunc("POST "+appDevPagePrefix+"api/help", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			Workspace string `json:"workspace"`
			What      string `json:"what"`  // what they tried, in the page's words
			Error     string `json:"error"` // what hi said
		}
		if !decode(w, r, &request) {
			return
		}
		config, err := loadApp(b.team)
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		if b.channel == nil || config.Channel == "" {
			failure(w, http.StatusConflict, errors.New("hi isn't connected to the app's channel in Slack: ask the app's developers another way, with the details below"))
			return
		}
		// The other developers, not who asks; the owners when there's none.
		who := slices.DeleteFunc(slices.Clone(config.Developers), func(id string) bool { return id == person.User })
		if len(who) == 0 {
			who = config.Owners
		}
		text := fmt.Sprintf(":sos: %s, %s needs a hand on the dev page: %s", appPeople(who), person.Name, appClipStart(strings.TrimSpace(request.What), 300))
		if spaces, err := appDevSpaces(b.team); err == nil {
			for _, space := range spaces {
				if space.ID == request.Workspace && space.Branch != "" {
					text += fmt.Sprintf(" (branch `%s`)", space.Branch)
				}
			}
		}
		if detail := appClipStart(strings.TrimSpace(request.Error), 1500); detail != "" {
			text += "\n> " + strings.ReplaceAll(detail, "\n", "\n> ")
		}
		if _, err := b.channel.post(config.Channel, text); err != nil {
			failure(w, http.StatusBadGateway, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/finish", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			Workspace string `json:"workspace"`
			Discard   bool   `json:"discard,omitempty"`
		}
		if !decode(w, r, &request) {
			return
		}
		config, err := loadApp(b.team)
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		text, err := appDevFinish(config, request.Workspace, person.Name+" on the dev page", request.Discard)
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{"text": text})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/settings", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		var request appDevPageSetting
		// A file setting is up to appFileSettingMax, as base64.
		if err := decodeBody(r, appFileSettingMax/3*4+64<<10, &request); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		if err := b.devPageSetting(request); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/release", func(w http.ResponseWriter, r *http.Request) {
		person, level, err := b.devPagePerson(r)
		if err != nil {
			failure(w, http.StatusUnauthorized, err)
			return
		}
		var request struct {
			Notes string `json:"notes"`
			// PreviewData starts production with a copy of the preview's
			// data, at the first release.
			PreviewData bool `json:"preview_data,omitempty"`
			// Notify posts the new version in the app's channel. Off
			// unless the builder checks it: a post for each version is
			// noise that hides the channel's talk.
			Notify bool `json:"notify,omitempty"`
			// CloseTasks closes the tasks of the version's changes.
			CloseTasks bool `json:"close_tasks,omitempty"`
		}
		if !decode(w, r, &request) {
			return
		}
		// Production's data is the owners': a developer releases the code.
		if request.PreviewData && level != appLevelOwner {
			failure(w, http.StatusForbidden, errors.New("only the app's owners start production with the preview's data; publish without it, or ask an owner to publish"))
			return
		}
		// The builder's click is the yes, logged with their name.
		release := appReleaseRequest{Notes: request.Notes, Quiet: !request.Notify, CloseTasks: request.CloseTasks, host: person.Name + " on the dev page"}
		if request.PreviewData {
			release.DataFrom = appSlotPreview
		}
		result, err := b.release(release)
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, result)
	})
}

// devOpsRoutes are what took an owner's yes in Slack: rollback, reset, data, the helper, incidents, rules.
func (b *appBroker) devOpsRoutes(mux *http.ServeMux, builder func(http.ResponseWriter, *http.Request) (appPersonKey, bool),
	reply func(http.ResponseWriter, int, any), failure func(http.ResponseWriter, int, error), decode func(http.ResponseWriter, *http.Request, any) bool) {
	// What took an owner's yes in Slack: the click is the yes, with the
	// owner's name in the record.
	byOwner := func(person appPersonKey) string { return person.Name + " on the dev page" }
	mux.HandleFunc("POST "+appDevPagePrefix+"api/rollback", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			Version int  `json:"version"`
			Data    bool `json:"data,omitempty"`
		}
		if !decode(w, r, &request) {
			return
		}
		if request.Version <= 0 {
			failure(w, http.StatusBadRequest, errors.New("name the release to go back to"))
			return
		}
		result, err := b.release(appReleaseRequest{Version: request.Version, Data: request.Data, host: byOwner(person)})
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, result)
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/dev/reset", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		dropped, err := b.resetDev(byOwner(person))
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, map[string]int{"dropped": len(dropped)})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/data/copy", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		// To production by default; {"to": "preview"} gives the preview a
		// fresh copy of production's.
		var request struct {
			To string `json:"to"`
		}
		if r.ContentLength != 0 && !decode(w, r, &request) {
			return
		}
		copy := appDataCopyRequest{From: appSlotPreview, To: appSlotProduction, owner: byOwner(person)}
		if request.To == appSlotPreview {
			copy.From, copy.To = appSlotProduction, appSlotPreview
		}
		result, err := b.copyData(copy)
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		result.Kept = ""
		reply(w, http.StatusOK, result)
	})
	mux.HandleFunc("GET "+appDevPagePrefix+"api/data", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); ok {
			reply(w, http.StatusOK, b.devPageData())
		}
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/data/snapshot", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		snapshot, err := b.snapshot(appSnapshotManual, "")
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, snapshot)
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/data/preview", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		var request struct {
			Empty bool `json:"empty"`
		}
		if !decode(w, r, &request) {
			return
		}
		mode := "fork"
		if request.Empty {
			mode = "empty"
		}
		if err := appPreviewDataMode(b.team, mode, io.Discard); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/helper", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request appHelperRequest
		if !decode(w, r, &request) {
			return
		}
		request.owner = byOwner(person)
		if _, err := b.setHelper(request); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/incident", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			ID      string `json:"id"`
			Action  string `json:"action"` // restart or close
			Preview bool   `json:"preview,omitempty"`
			Because string `json:"because,omitempty"`
		}
		if !decode(w, r, &request) {
			return
		}
		because := firstNonEmpty(strings.TrimSpace(request.Because), person.Name+" did it on the dev page")
		var err error
		switch request.Action {
		case "restart":
			_, err = b.restartApp(appJobsRequest{Incident: request.ID, Preview: request.Preview, Because: because, owner: byOwner(person)})
		case "close":
			_, err = b.incidentAction("close", appIncidentRequest{ID: request.ID, Because: because, owner: byOwner(person)})
		default:
			err = fmt.Errorf("no incident action %q", request.Action)
		}
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/rule", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			Job      string `json:"job"`
			Rule     string `json:"rule"`
			Incident string `json:"incident,omitempty"`
			Remove   bool   `json:"remove,omitempty"`
		}
		if !decode(w, r, &request) {
			return
		}
		var err error
		if request.Remove {
			err = b.removeRule(request.Job, request.Rule)
		} else {
			_, err = b.addRule(appIncidentRequest{Job: request.Job, Text: request.Rule, ID: request.Incident, owner: byOwner(person)})
		}
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{})
	})
	mux.HandleFunc("GET "+appDevPagePrefix+"api/presence", func(w http.ResponseWriter, r *http.Request) {
		person, _, err := b.devPagePerson(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		devPresenceOf(b.team).serve(w, r, firstNonEmpty(person.User, person.Key), firstNonEmpty(person.Name, person.User), func(r *http.Request) bool { return appDevSameOrigin(b.team, r) })
	})
	mux.HandleFunc("GET "+appDevPagePrefix+"api/term", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); ok {
			b.devTerminal(w, r)
		}
	})
}
