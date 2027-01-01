package cli

// The page's side of the apps: the cards, the list, and what is over an
// app.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// chatBuildView is a build as its person sees it.
type chatBuildView struct {
	N         int            `json:"n"`
	Ask       string         `json:"ask,omitempty"`
	State     string         `json:"state"`
	Why       string         `json:"why,omitempty"`
	Coder     string         `json:"coder,omitempty"`
	Model     string         `json:"model,omitempty"`
	Payer     string         `json:"payer,omitempty"`
	Asked     time.Time      `json:"asked"`
	Began     time.Time      `json:"began,omitzero"`
	Ended     time.Time      `json:"ended,omitzero"`
	Seconds   int            `json:"seconds,omitempty"`
	USD       float64        `json:"usd"`
	Made      float64        `json:"made,omitempty"`
	Text      string         `json:"text,omitempty"`
	Tests     string         `json:"tests,omitempty"`
	FollowUps []string       `json:"follow_ups,omitempty"`
	Question  string         `json:"question,omitempty"`
	Choices   []string       `json:"choices,omitempty"`
	Again     bool           `json:"again,omitempty"`
	Live      *chatBuildLive `json:"live,omitempty"`
}

// chatAppView is an app as its person sees it.
type chatAppView struct {
	ID       string           `json:"id"`
	Chat     string           `json:"chat"`
	Name     string           `json:"name"`
	About    string           `json:"about,omitempty"`
	URL      string           `json:"url"`
	Made     time.Time        `json:"made"`
	Visited  time.Time        `json:"visited,omitzero"`
	Up       bool             `json:"up,omitempty"`
	Going    bool             `json:"going,omitempty"`
	Now      int              `json:"now,omitempty"`
	Versions []chatAppVersion `json:"versions,omitempty"` // the newest first
	Build    *chatBuildView   `json:"build,omitempty"`
	Builds   []chatBuildView  `json:"builds,omitempty"`
	Next     []string         `json:"next,omitempty"`
	Full     bool             `json:"full,omitempty"`
	Coder    string           `json:"coder,omitempty"`
	Model    string           `json:"model,omitempty"`
	Effort   string           `json:"effort,omitempty"`
	Most     float64          `json:"most,omitempty"` // dollars, a build
	Minutes  int              `json:"minutes,omitempty"`
	Promote  *chatPromoteView `json:"promote,omitempty"`
	// Reach are the sites it may reach, Wants those it asks for, and
	// Missed those it tried to reach and couldn't.
	Reach  []string      `json:"reach,omitempty"`
	Wants  []chatAppWant `json:"wants,omitempty"`
	Missed []string      `json:"missed,omitempty"`
	// Tools are what the chat's model can do in it, unless Shut. Undo are
	// the answers whose changes can be undone.
	Tools   []chatAppTool `json:"tools,omitempty"`
	Shut    bool          `json:"shut,omitempty"`
	Undo    []chatAppUndo `json:"undo,omitempty"`
	Undone  []string      `json:"undone,omitempty"`
	Touched time.Time     `json:"touched,omitzero"`
	// AI is its AI while it is used: nil when nobody asked for it.
	AI *chatAIView `json:"ai,omitempty"`
	// Told is when its person was told of a limit last.
	Told time.Time `json:"told,omitzero"`
	// Share is the link that lets others in, while there is one.
	Share *chatShareView `json:"share,omitempty"`
}

// chatAIView is an app's AI as its person sees it: what for, and what it
// costs.
type chatAIView struct {
	On    bool      `json:"on,omitempty"`
	No    bool      `json:"no,omitempty"`
	Asked bool      `json:"asked,omitempty"` // it waits for an answer
	Why   string    `json:"why,omitempty"`
	Each  string    `json:"each,omitempty"`
	At    time.Time `json:"at,omitzero"`
	// USD is this month, and Most the limit.
	USD  float64 `json:"usd"`
	Most float64 `json:"most"`
	// Off is why it can't be had at all.
	Off    string         `json:"off,omitempty"`
	Models []chatModelUse `json:"models,omitempty"`
}

func chatAIViewOf(config chatConfig, app chatApp, long bool) *chatAIView {
	if app.AI == nil && !long {
		return nil
	}
	view := &chatAIView{Most: app.aiMost(config), USD: chatAppSpent(app.ID, time.Now()), Off: chatAIProblem(config)}
	if app.AI != nil {
		view.On, view.No, view.Asked, view.Why, view.Each, view.At = app.AI.On, app.AI.No, app.aiAsked() && view.Off == "", app.AI.Why, app.AI.Each, app.AI.At
	}
	if long && view.USD > 0 {
		mark := chatAppMark(app.ID)
		view.Models = chatModelUses(slices.DeleteFunc(chatUses(time.Now()), func(use chatUse) bool { return use.App != mark }))
	}
	return view
}

func (a *chatApps) view(who chatAsker, r *http.Request, app chatApp, long bool) chatAppView {
	limits := who.config.Apps.limits()
	view := chatAppView{ID: app.ID, Chat: app.Chat, Name: app.Name, About: app.About, URL: chatAppURL(who.config, r.Host, app.ID), Made: app.Made, Visited: app.Visited,
		Up: a.isUp(app.ID) != nil, Now: app.Now, Full: app.Full, Coder: app.Coder, Model: app.Model, Effort: app.Effort, Most: limits.USD, Minutes: limits.Minutes, Promote: chatPromoteViewOf(app)}
	of := func(b chatBuild) chatBuildView {
		one := chatBuildView{N: b.N, Ask: b.Ask, State: b.State, Why: b.Why, Coder: b.Coder, Model: b.Model, Payer: b.Payer, Asked: b.Asked, Began: b.Began, Ended: b.Ended,
			USD: b.USD, Made: b.Made, Text: b.Text, Tests: b.Tests, FollowUps: b.FollowUps, Question: b.Question, Choices: b.Choices, Again: b.Again}
		if !b.Began.IsZero() {
			end := b.Ended
			if end.IsZero() {
				end = time.Now()
			}
			one.Seconds = int(end.Sub(b.Began).Seconds())
		}
		return one
	}
	if last := app.build(); last != nil {
		one := of(*last)
		view.Going = last.going()
		if b := a.builder(app.ID); b != nil && b.n == last.N && last.going() {
			b.mu.Lock()
			live := b.live
			if long {
				b.seen = time.Now()
			}
			b.mu.Unlock()
			one.Live = &live
		}
		view.Build = &one
	}
	view.AI = chatAIViewOf(who.config, app, long)
	for _, one := range chatNoticesOf(app.Person) {
		if one.App == app.ID {
			view.Told = one.At
		}
	}
	view.Wants = app.asks() // it waits for its person, also when they look at another app
	if long {
		view.Share = chatShareViewOf(who.config, r.Host, app)
		view.Reach, view.Tools, view.Shut, view.Undo, view.Undone, view.Touched = app.Reach, app.Tools, app.Shut, app.Undo, app.Undone, app.Touched
		if up := a.isUp(app.ID); up != nil {
			view.Missed = up.out.missed()
		}
		view.Next = app.Next
		view.Versions = slices.Clone(app.Versions[max(0, len(app.Versions)-40):])
		slices.Reverse(view.Versions)
		for _, b := range app.Builds {
			view.Builds = append(view.Builds, of(b))
		}
	}
	return view
}

// chatStepWords says what a coder does now to someone who doesn't write
// programs. turn: the last step is over, the model thinks or writes.
func chatStepWords(step string, turn bool) string {
	if step == "" {
		return ""
	}
	if turn {
		return "Thinks and writes"
	}
	tool, about, _ := strings.Cut(strings.Join(strings.Fields(step), " "), ": ")
	switch tool {
	case "Read", "NotebookRead":
		return "Reads " + clipRunes(about, 80)
	case "Write", "Edit", "MultiEdit", "NotebookEdit":
		return "Writes " + clipRunes(about, 80)
	case "apply_patch":
		return "Writes the code"
	case "Grep", "Glob", "LS":
		return "Looks for " + clipRunes(about, 80)
	case "WebFetch", "WebSearch", "web search":
		return "Looks up " + clipRunes(about, 80)
	case "Bash", "exec_command", "shell", "exec":
		switch {
		case strings.Contains(about, "git commit"):
			return "Keeps a version"
		case strings.Contains(about, "apply_patch"):
			return "Writes the code"
		case strings.Contains(about, "make check"), strings.Contains(about, "make test"), strings.Contains(about, "bun test"):
			return "Runs the checks"
		}
		return "Runs " + clipRunes(about, 120)
	}
	return "Thinks and writes"
}

// chatCoderView is a coder as the card offers it.
type chatCoderView struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Model   string   `json:"model"`
	Models  []string `json:"models"`
	Effort  string   `json:"effort"`
	Efforts []string `json:"efforts"`
	Payer   string   `json:"payer"`
	// Low and High are the minutes a new app usually takes, and USD what it
	// costs at most, but for a few.
	Low  int     `json:"low"`
	High int     `json:"high"`
	USD  float64 `json:"usd"`
}

// chatCoderViews are the coders that are on, with what their builds took.
func chatCoderViews(config chatConfig) []chatCoderView {
	list := []chatCoderView{}
	apps := chatAppsOf("")
	for _, kind := range chatCoderKinds {
		coder := config.Apps.coder(kind)
		if coder.Off {
			continue
		}
		view := chatCoderView{ID: kind, Name: agentDisplayName(kind), Model: coder.Member.Model, Models: append([]string{}, coder.Models...), Effort: coder.effort(),
			Efforts: append([]string{}, coder.Efforts...), Payer: appProvider(coder.Member), Low: 2, High: 6, USD: 1}
		if !slices.Contains(view.Models, view.Model) {
			view.Models = append([]string{view.Model}, view.Models...)
		}
		if !slices.Contains(view.Efforts, view.Effort) {
			view.Efforts = append([]string{view.Effort}, view.Efforts...)
		}
		var minutes, dollars []float64
		for _, app := range apps {
			for _, b := range app.Builds {
				if b.Coder == kind && b.State == chatBuildDone && b.N == 1 {
					minutes, dollars = append(minutes, b.Ended.Sub(b.Began).Minutes()), append(dollars, b.USD)
				}
			}
		}
		if len(minutes) >= 5 {
			sort.Float64s(minutes)
			sort.Float64s(dollars)
			at := func(list []float64, part float64) float64 { return list[int(part*float64(len(list)-1))] }
			view.Low, view.High = max(1, int(at(minutes, 0.2))), max(2, int(at(minutes, 0.8)+0.99))
			view.USD = max(0.5, float64(int(at(dollars, 0.9)*2+0.99))/2)
		}
		list = append(list, view)
	}
	return list
}

func (s *chatServer) appRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/apps", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		apps := []chatAppView{}
		for _, app := range chatAppsOf(who.person.ID) {
			apps = append(apps, s.apps.view(who, r, app, false))
		}
		replyJSON(w, http.StatusOK, map[string]any{"may": who.config.mayHaveApps(who.person), "apps": apps, "coders": chatCoderViews(who.config), "first": who.config.Apps.first(),
			"most": who.config.Apps.limits().USD, "minutes": who.config.Apps.limits().Minutes, "ai": who.config.Apps.limits().AI})
	}))
	// The Build button.
	mux.HandleFunc("POST /api/apps", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		var ask struct {
			chatAppAsk
			Accept bool `json:"accept"`
		}
		if !chatRead(w, r, 256<<10, &ask) || !s.mayLeave(w, who, ask.Accept, ask.Name, ask.About, ask.Brief) {
			return
		}
		given, err := s.givenFiles(r.Context(), who.person.ID, ask.Chat, ask.Files)
		if err != nil {
			replyError(w, http.StatusBadRequest, err)
			return
		}
		app, err := s.apps.newApp(who.config, who.person, ask.chatAppAsk, given)
		if err != nil {
			replyError(w, http.StatusBadRequest, err)
			return
		}
		replyJSON(w, http.StatusOK, s.apps.view(who, r, app, true))
	}))
	of := func(handle func(http.ResponseWriter, *http.Request, chatAsker, chatApp)) http.HandlerFunc {
		return s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
			app, ok := loadChatApp(who.person.ID, r.PathValue("id"))
			if !ok {
				replyJSON(w, http.StatusNotFound, map[string]any{"error": errChatAppGone.Error(), "gone": true})
				return
			}
			handle(w, r, who, app)
		})
	}
	again := func(w http.ResponseWriter, r *http.Request, who chatAsker, id string, err error) {
		if err != nil {
			replyError(w, http.StatusBadRequest, err)
			return
		}
		app, _ := loadChatApp(who.person.ID, id)
		replyJSON(w, http.StatusOK, s.apps.view(who, r, app, true))
	}
	mux.HandleFunc("GET /api/apps/{id}", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		replyJSON(w, http.StatusOK, s.apps.view(who, r, app, true))
	}))
	mux.HandleFunc("DELETE /api/apps/{id}", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		if app.promoteIn(chatPromoteApproved, chatPromoteMoving) {
			replyError(w, http.StatusBadRequest, app.left())
			return
		}
		chatDone(w, s.apps.drop(app))
	}))
	mux.HandleFunc("POST /api/apps/{id}/open", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		var ask struct {
			To string `json:"to"`
		}
		if !chatRead(w, r, 8<<10, &ask) {
			return
		}
		replyJSON(w, http.StatusOK, map[string]string{"url": s.apps.entry(who, r, app, ask.To)})
	}))
	mux.HandleFunc("POST /api/apps/{id}/ask", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		var ask struct {
			Text   string     `json:"text"`
			Accept bool       `json:"accept"`
			Seen   []chatSeen `json:"seen"`
		}
		if !chatRead(w, r, 512<<10, &ask) || !s.mayLeave(w, who, ask.Accept, ask.Text) {
			return
		}
		_, _, err := s.apps.changeApp(who.config, who.person, app.ID, ask.Text, s.seenFor(r.Context(), who.config, app, ask.Seen), nil)
		again(w, r, who, app.ID, err)
	}))
	// The person's answer about a site that the app asks for, or another.
	mux.HandleFunc("POST /api/apps/{id}/site", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		var ask struct {
			Site  string `json:"site"`
			Allow bool   `json:"allow"`
		}
		if !chatRead(w, r, 4<<10, &ask) {
			return
		}
		again(w, r, who, app.ID, s.apps.allowSite(app, ask.Site, ask.Allow))
	}))
	// The person's answer about AI while the app is used, and its limit.
	mux.HandleFunc("POST /api/apps/{id}/ai", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		var ask struct {
			On   *bool    `json:"on"`
			Most *float64 `json:"most"`
		}
		if !chatRead(w, r, 4<<10, &ask) {
			return
		}
		again(w, r, who, app.ID, s.apps.setAI(who.config, app, ask.On, ask.Most))
	}))
	// The link for others: made, or with another end from now on.
	mux.HandleFunc("POST /api/apps/{id}/share", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		var ask struct {
			Hours int  `json:"hours"`
			Never bool `json:"never"` // it never expires
		}
		if !chatRead(w, r, 4<<10, &ask) {
			return
		}
		if ask.Never == (ask.Hours > 0) || ask.Hours < 0 || ask.Hours > int(chatShareMost/time.Hour) {
			replyError(w, http.StatusBadRequest, errors.New("say for how many hours the link works, or that it never expires"))
			return
		}
		again(w, r, who, app.ID, s.apps.share(app, time.Duration(ask.Hours)*time.Hour))
	}))
	mux.HandleFunc("DELETE /api/apps/{id}/share", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		again(w, r, who, app.ID, s.apps.unshare(app))
	}))
	// Whether the chat's model may use the app.
	mux.HandleFunc("POST /api/apps/{id}/hands", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		var ask struct {
			On bool `json:"on"`
		}
		if !chatRead(w, r, 4<<10, &ask) {
			return
		}
		_, err := changeChatApp(app.Person, app.ID, func(app *chatApp) error { app.Shut = !ask.On; return nil })
		again(w, r, who, app.ID, err)
	}))
	// The voice of Talk is about to use the app's page for the first time in a
	// talk: the app's data is copied, as before an answer that changes it.
	mux.HandleFunc("POST /api/apps/{id}/keep", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		var ask struct {
			Run string `json:"run"`
		}
		if !chatRead(w, r, 4<<10, &ask) {
			return
		}
		if !chatVoiceRun.MatchString(ask.Run) {
			replyError(w, http.StatusBadRequest, errors.New("this isn't a talk"))
			return
		}
		up, err := s.apps.wake(r.Context(), who.config, app, false)
		if err == nil {
			defer up.visit()()
			err = s.apps.keepBefore(app, up, chatVoicePrefix+ask.Run, "voice")
		}
		again(w, r, who, app.ID, err)
	}))
	mux.HandleFunc("POST /api/apps/{id}/undo", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		var ask struct {
			Run string `json:"run"`
		}
		if !chatRead(w, r, 4<<10, &ask) {
			return
		}
		again(w, r, who, app.ID, s.apps.undo(context.WithoutCancel(r.Context()), who.config, app, ask.Run))
	}))
	// Who works on it from the next build on.
	mux.HandleFunc("POST /api/apps/{id}/coder", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		var ask struct{ Coder, Model, Effort string }
		if !chatRead(w, r, 8<<10, &ask) {
			return
		}
		_, err := who.config.Apps.chosen(ask.Coder, ask.Model, ask.Effort)
		if err == nil {
			_, err = changeChatApp(app.Person, app.ID, func(app *chatApp) error {
				app.Coder, app.Model, app.Effort = ask.Coder, ask.Model, ask.Effort
				return nil
			})
		}
		again(w, r, who, app.ID, err)
	}))
	mux.HandleFunc("GET /api/apps/{id}/promote", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		replyJSON(w, http.StatusOK, s.apps.promoteForm(who, app))
	}))
	// Who can be given it, by a part of a name.
	mux.HandleFunc("GET /api/apps/{id}/promote/find", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		found, err := s.apps.promoteFind(who.person, r.URL.Query().Get("q"))
		if err != nil {
			replyError(w, http.StatusBadGateway, err)
			return
		}
		replyJSON(w, http.StatusOK, map[string]any{"found": found})
	}))
	mux.HandleFunc("POST /api/apps/{id}/promote", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		var ask chatPromoteAsk
		if !chatRead(w, r, 16<<10, &ask) {
			return
		}
		again(w, r, who, app.ID, s.apps.promote(who, app, ask))
	}))
	mux.HandleFunc("DELETE /api/apps/{id}/promote", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		again(w, r, who, app.ID, s.apps.takeBack(app))
	}))
	mux.HandleFunc("POST /api/apps/{id}/stop", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		s.apps.stopBuild(app)
		again(w, r, who, app.ID, nil)
	}))
	mux.HandleFunc("POST /api/apps/{id}/restart", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		if err := app.left(); err != nil {
			replyError(w, http.StatusBadRequest, err)
			return
		}
		unlock := s.apps.only(app.ID)
		s.apps.sleep(app)
		unlock()
		_, err := s.apps.wake(r.Context(), who.config, app, false)
		again(w, r, who, app.ID, err)
	}))
	mux.HandleFunc("POST /api/apps/{id}/back", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		var ask struct {
			Version int  `json:"version"`
			Then    bool `json:"then"`
		}
		if !chatRead(w, r, 4<<10, &ask) {
			return
		}
		again(w, r, who, app.ID, s.apps.goBack(r.Context(), app.Person, app.ID, ask.Version, ask.Then))
	}))
	mux.HandleFunc("GET /api/apps/{id}/log", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		text := ""
		if s.apps.isUp(app.ID) != nil {
			text = chatAppLog(app, 300)
		}
		replyJSON(w, http.StatusOK, map[string]string{"log": text})
	}))
	mux.HandleFunc("GET /api/apps/{id}/coder", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		from, _ := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
		replyJSON(w, http.StatusOK, chatCoderTalk(app, r.URL.Query().Get("of"), from))
	}))
	mux.HandleFunc("GET /api/apps/{id}/code.zip", of(func(w http.ResponseWriter, r *http.Request, who chatAsker, app chatApp) {
		command := appGitCommand(chatAppRepo(app.Person, app.ID), "archive", "--format=zip", "--prefix="+chatAppSlug(app.Name)+"/", "main")
		data, err := command.Output()
		if err != nil {
			replyError(w, http.StatusInternalServerError, errors.New("the code can't be packed"))
			return
		}
		header := w.Header()
		header.Set("Content-Type", "application/zip")
		header.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", chatAppSlug(app.Name)+".zip"))
		header.Set("Cache-Control", "no-store")
		w.Write(data)
	}))
}

// mayLeave checks what goes to a coder as a message to a model outside,
// and answers when it may not.
func (s *chatServer) mayLeave(w http.ResponseWriter, who chatAsker, accept bool, texts ...string) bool {
	stops, warns := chatCheckText(who.config, texts)
	if len(stops) == 0 && (len(warns) == 0 || accept) {
		return true
	}
	found := append(stops, warns...)
	chatNoteMatches(who.person.ID, chatForBuild, found)
	replyJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "this has " + chatFoundWords(found) + " in it", "found": found, "stops": len(stops) > 0})
	return false
}

// drop deletes an app while the service runs.
func (a *chatApps) drop(app chatApp) error {
	if b := a.builder(app.ID); b != nil {
		b.stop("The app was deleted.")
		b.over()
	}
	defer a.only(app.ID)()
	a.letGo(app.ID, nil)
	return chatDropApp(app)
}

// dropAll deletes all apps of a person.
func (a *chatApps) dropAll(person string) error {
	for _, app := range chatAppsOf(person) {
		if err := a.drop(app); err != nil {
			return err
		}
	}
	return chatDropApps(person)
}

// ---------------------------------------------------------------------------
// Follow: the coder's own conversation

// chatTalk is a piece of the coder's conversation.
type chatTalk struct {
	Of string `json:"of"` // its file: another one starts from its beginning
	To int64  `json:"to"`
	// Entries are what was said and done, in the page's own few kinds.
	Entries []chatTalkEntry `json:"entries"`
}

type chatTalkEntry struct {
	T    string `json:"t"` // text, thinking, tool or result
	Text string `json:"text"`
	Bad  bool   `json:"bad,omitempty"`
}

const chatTalkMost = 2 << 20

// chatCoderTalk reads what the coder said and did since the page last
// asked: its own log, in the box's home folder.
func chatCoderTalk(app chatApp, of string, from int64) chatTalk {
	talk := chatTalk{Entries: []chatTalkEntry{}}
	b := app.build()
	if b == nil || b.Box == "" {
		return talk
	}
	reader := newAgentProgressReader(b.Coder, boxStateFile(b.Box, "home"))
	reader.poll()
	if reader.path == "" {
		return talk
	}
	talk.Of = mailHash("talk", reader.path)[:16]
	if of != talk.Of || from < 0 {
		from = 0
		// A conversation that goes on: only what is new in this run.
		if resumed, ok := loadAgentResumed(reader.home); ok && strings.HasSuffix(reader.path, resumed.File) {
			from = resumed.Offset
		}
	}
	talk.To = from
	file, err := boxedOpenFile(reader.home, reader.path)
	if err != nil {
		return talk
	}
	defer file.Close()
	if _, err := file.Seek(from, io.SeekStart); err != nil {
		return talk
	}
	lines := bufio.NewReaderSize(io.LimitReader(file, chatTalkMost), 64<<10)
	for {
		line, err := lines.ReadBytes('\n')
		if err != nil {
			if len(line) >= chatTalkMost/2 {
				talk.To += int64(len(line)) // one line larger than the page takes
			}
			return talk
		}
		talk.To += int64(len(line))
		talk.Entries = append(talk.Entries, chatTalkEntries(b.Coder, line)...)
	}
}

func chatTalkEntries(kind string, line []byte) []chatTalkEntry {
	var entries []chatTalkEntry
	add := func(t, text string, bad bool) {
		if text = strings.TrimSpace(text); text != "" {
			entries = append(entries, chatTalkEntry{T: t, Text: clipRunes(text, 4000), Bad: bad})
		}
	}
	if kind == "claude" {
		for _, entry := range appDevChatEntries(line) {
			switch entry.T {
			case "text", "thinking":
				add(entry.T, entry.Text, false)
			case "tool":
				add("tool", strings.TrimSpace(entry.Name+" "+entry.Summary), false)
			case "result":
				add("result", clipRunes(entry.Text, 1500), entry.Error)
			}
		}
		return entries
	}
	var record struct {
		Type    string          `json:"type"`
		Payload json.RawMessage `json:"payload"`
	}
	var item struct {
		Type    string `json:"type"`
		Role    string `json:"role"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		Summary []struct {
			Text string `json:"text"`
		} `json:"summary"`
		Output json.RawMessage `json:"output"`
	}
	if json.Unmarshal(line, &record) != nil || record.Type != "response_item" || json.Unmarshal(record.Payload, &item) != nil {
		return nil
	}
	switch {
	case item.Type == "message" && item.Role == "assistant":
		for _, part := range item.Content {
			add("text", part.Text, false)
		}
	case item.Type == "reasoning":
		for _, part := range item.Summary {
			add("thinking", part.Text, false)
		}
	case strings.HasSuffix(item.Type, "_call_output"):
		var text string
		if json.Unmarshal(item.Output, &text) != nil {
			text = string(item.Output)
		}
		add("result", clipRunes(text, 1500), false)
	case strings.HasSuffix(item.Type, "_call"):
		reader := newAgentProgressReader(kind, "")
		reader.codexLine(line)
		add("tool", reader.step, false)
	}
	return entries
}
