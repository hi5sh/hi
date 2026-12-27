package cli

// Jobs and schedules (hi_chat.md, stage 3): a question that is worked on
// while its person isn't there, once or again and again. The server reads
// a job's text when it runs, so that is locked with the server's own key
// and not with the PIN; the page says so. Its results are locked for the
// person alone, and wait in their inbox.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	chatJobsMine    = 20 // jobs of one person
	chatJobsAtOnce  = 4  // on this machine
	chatJobsOfOne   = 2  // of one person at once
	chatJobRunsKept = 30
	chatJobFails    = 3 // then it is paused
	chatJobWaits    = 24 * time.Hour
	chatJobAgain    = 5 * time.Minute // while its model is down
	chatJobMost     = 1.0             // dollars a run, when nobody says
	chatJobMostMost = 20.0
	chatJobText     = 40_000
)

// chatWhen is when a job runs: at most once an hour.
type chatWhen struct {
	// Every is now, once, hour, day, weekday, week or month.
	Every string `json:"every"`
	At    string `json:"at,omitempty"`  // 15:04; an hour's is its minute
	Day   int    `json:"day,omitempty"` // a week's from Sunday 0, a month's from 1 to 28
	On    string `json:"on,omitempty"`  // once: 2006-01-02
}

func (w chatWhen) check() error {
	_, err := time.Parse("15:04", w.At)
	switch {
	case w.Every == "now":
		return nil
	case !slices.Contains([]string{"once", "hour", "day", "weekday", "week", "month"}, w.Every):
		return errors.New("say when: now, once, or every hour, day, working day, week or month")
	case err != nil:
		return fmt.Errorf("%q isn't a time", w.At)
	case w.Every == "week" && (w.Day < 0 || w.Day > 6), w.Every == "month" && (w.Day < 1 || w.Day > 28):
		return errors.New("choose a day; in a month, one from 1 to 28, which every month has")
	}
	if w.Every == "once" {
		if _, err := time.Parse("2006-01-02", w.On); err != nil {
			return errors.New("choose a day")
		}
	}
	return nil
}

// next is the first time after one; zero when there is none.
func (w chatWhen) next(after time.Time, where *time.Location) time.Time {
	at, err := time.Parse("15:04", w.At)
	if err != nil || w.Every == "now" {
		return time.Time{}
	}
	local := after.In(where)
	on := func(day time.Time) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), at.Hour(), at.Minute(), 0, 0, where)
	}
	switch w.Every {
	case "once":
		day, err := time.Parse("2006-01-02", w.On)
		if next := on(day); err == nil && next.After(after) {
			return next
		}
		return time.Time{}
	case "hour":
		next := local.Truncate(time.Hour).Add(time.Duration(at.Minute()) * time.Minute)
		// Some zones are off by half an hour; what counts is their clock.
		next = next.Add(-time.Duration(next.Minute()-at.Minute()) * time.Minute)
		for !next.After(after) {
			next = next.Add(time.Hour)
		}
		return next
	}
	for i := range 40 {
		day := local.AddDate(0, 0, i)
		switch {
		case w.Every == "weekday" && (day.Weekday() == time.Saturday || day.Weekday() == time.Sunday),
			w.Every == "week" && int(day.Weekday()) != w.Day, w.Every == "month" && day.Day() != w.Day:
			continue
		}
		if next := on(day); next.After(after) {
			return next
		}
	}
	return time.Time{}
}

// chatJob is one job, in a file of its own that only the server opens.
type chatJob struct {
	ID     string `json:"id"`
	Person string `json:"person"`
	Name   string `json:"name"`
	Task   string `json:"task"`
	// About is what the person says of themselves, as it was when they
	// saved the job.
	About string `json:"about,omitempty"`
	Model string `json:"model"`
	// Instead is the model that takes over when one of the org's own
	// doesn't answer: the person's choice, made beforehand. "" waits.
	Instead string    `json:"instead"`
	Tools   []string  `json:"tools"`
	Most    float64   `json:"most"`
	When    chatWhen  `json:"when"`
	Zone    string    `json:"zone,omitempty"`
	Made    time.Time `json:"made"`
	Next    time.Time `json:"next,omitzero"`
	// again is when a run that waits for its model tries next.
	again  time.Time
	Paused bool         `json:"paused,omitempty"`
	Why    string       `json:"why,omitempty"` // it was paused
	Fails  int          `json:"fails,omitempty"`
	Runs   []chatJobRun `json:"runs"`
	// Accept says the person saw the warnings of the org's rules.
	Accept bool `json:"accept,omitempty"`
}

type chatJobRun struct {
	ID    string    `json:"id"`
	At    time.Time `json:"at"`
	Ended time.Time `json:"ended,omitzero"`
	// State is running, waiting, done, failed, stopped or over.
	State string  `json:"state"`
	Model string  `json:"model"`
	USD   float64 `json:"usd,omitempty"`
	Why   string  `json:"why,omitempty"`
}

func (j *chatJob) running() bool {
	return len(j.Runs) > 0 && (j.Runs[len(j.Runs)-1].State == "running" || j.Runs[len(j.Runs)-1].State == "waiting")
}

func (j *chatJob) where() *time.Location {
	where, err := time.LoadLocation(j.Zone)
	if err != nil || j.Zone == "" {
		return time.Local
	}
	return where
}

// chatJobKept is how far a run came: after a restart it goes on there.
type chatJobKept struct {
	Run      string           `json:"run"`
	Messages []map[string]any `json:"messages"`
	Events   []chatEvent      `json:"events"`
	Spent    float64          `json:"spent"`
}

type chatJobs struct {
	mu   sync.Mutex
	of   map[string]*chatJob           // by ID
	stop map[string]context.CancelFunc // of those running
	wake chan struct{}
	all  sync.WaitGroup
}

func (a *chatJobs) init() {
	a.of, a.stop, a.wake = map[string]*chatJob{}, map[string]context.CancelFunc{}, make(chan struct{}, 1)
}

func chatJobDir(person string) string { return filepath.Join(chatPersonDir(person), "jobs") }

func (j *chatJob) path() string {
	return filepath.Join(chatJobDir(j.Person), j.ID+".job")
}

func (j *chatJob) keptPath() string {
	return filepath.Join(chatJobDir(j.Person), j.ID+".run")
}

func chatWriteLocked(path, about string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	box, err := chatServerLock("jobs", data, about)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writeFileAtomic(path, box, 0o600)
}

func chatReadLocked(path, about string, into any) error {
	box, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	data, err := chatServerOpen("jobs", box, about)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}

func (j *chatJob) save() error { return chatWriteLocked(j.path(), "job "+j.Person+" "+j.ID, j) }

// load reads every job, when the service starts.
func (a *chatJobs) load(logf func(string, ...any)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, person := range chatPeople() {
		paths, _ := filepath.Glob(filepath.Join(chatJobDir(person.ID), "*.job"))
		for _, path := range paths {
			id := strings.TrimSuffix(filepath.Base(path), ".job")
			var job chatJob
			if err := chatReadLocked(path, "job "+person.ID+" "+id, &job); err != nil {
				logf("reading a job: %v", err)
				continue
			}
			a.of[id] = &job
		}
	}
}

// change changes a job of a person, and saves it.
func (a *chatJobs) change(person, id string, change func(*chatJob) error) (chatJob, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	job := a.of[id]
	if job == nil || job.Person != person {
		return chatJob{}, errChatGone
	}
	next := *job
	next.Runs = slices.Clone(job.Runs)
	if err := change(&next); err != nil {
		return *job, err
	}
	if err := next.save(); err != nil {
		return *job, err
	}
	a.of[id] = &next
	return next, nil
}

func (a *chatJobs) list(person string) []chatJob {
	a.mu.Lock()
	defer a.mu.Unlock()
	jobs := []chatJob{}
	for _, job := range a.of {
		if job.Person == person {
			one := *job
			one.Runs = slices.Clone(job.Runs)
			jobs = append(jobs, one)
		}
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].Made.After(jobs[j].Made) })
	return jobs
}

func (a *chatJobs) has(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.of[id] != nil
}

// dropAll ends and forgets a person's jobs.
func (a *chatJobs) dropAll(person string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, job := range a.of {
		if job.Person == person {
			if stop := a.stop[id]; stop != nil {
				stop()
			}
			delete(a.of, id)
		}
	}
	os.RemoveAll(chatJobDir(person))
}

func (a *chatJobs) nudge() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

// tend starts the jobs whose time has come.
func (s *chatServer) tendJobs(ctx context.Context) {
	s.jobs.load(s.logf)
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		s.startJobs(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.jobs.wake:
		}
	}
}

// startJobs starts what is due, as far as there is room, those that wait
// longest first. A run that a restart broke off is due at once.
func (s *chatServer) startJobs(ctx context.Context, now time.Time) {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	busy := map[string]int{}
	for id := range s.jobs.stop {
		if job := s.jobs.of[id]; job != nil {
			busy[job.Person]++
		}
	}
	var due []*chatJob
	for id, job := range s.jobs.of {
		if s.jobs.stop[id] != nil {
			continue
		}
		if _, ok := loadChatPerson(job.Person); !ok {
			delete(s.jobs.of, id) // they were removed, with their jobs
			continue
		}
		if job.running() && !job.again.After(now) || !job.running() && !job.Paused && !job.Next.IsZero() && !job.Next.After(now) {
			due = append(due, job)
		}
	}
	sort.Slice(due, func(i, j int) bool { return due[i].Next.Before(due[j].Next) })
	for _, job := range due {
		if len(s.jobs.stop) >= chatJobsAtOnce || busy[job.Person] >= chatJobsOfOne {
			continue
		}
		if !job.running() {
			job.Runs = append(job.Runs, chatJobRun{ID: newChatID(), At: now.UTC(), State: "running", Model: job.Model})
			job.Runs = job.Runs[max(0, len(job.Runs)-chatJobRunsKept):]
			job.Next = job.When.next(now, job.where())
			if err := job.save(); err != nil {
				s.logf("starting a job: %v", err)
				job.Runs = job.Runs[:len(job.Runs)-1]
				continue
			}
		}
		busy[job.Person]++
		jobCtx, cancel := context.WithCancel(ctx)
		s.jobs.stop[job.ID] = cancel
		s.jobs.all.Add(1)
		go func(job chatJob) {
			defer s.jobs.all.Done()
			defer cancel()
			run := job.Runs[len(job.Runs)-1]
			func() {
				defer func() {
					if err := recover(); err != nil {
						s.logf("a job failed: %T", err)
						run.State, run.Why = "failed", "something went wrong in Chat itself"
					}
				}()
				s.runJob(ctx, jobCtx, &job, &run)
			}()
			s.endJob(ctx, job, run)
		}(*job)
	}
}

// runJob works on a job until it is done, or can't be.
func (s *chatServer) runJob(service, ctx context.Context, job *chatJob, run *chatJobRun) {
	person, ok := loadChatPerson(job.Person)
	config, on := loadChatConfig()
	fail := func(why string) { run.State, run.Why = "failed", why }
	if !ok || !on || person.Lock == nil || !s.door.may(config, chatKnown{Email: person.Email, Slack: person.slackID(), Name: person.Name}) {
		fail("you may not use Chat now")
		return
	}
	var kept chatJobKept
	if chatReadLocked(job.keptPath(), "run "+job.ID, &kept) != nil || kept.Run != run.ID {
		kept = chatJobKept{Run: run.ID, Messages: []map[string]any{{"role": "user", "content": job.Task}}}
	}
	modelID := firstNonEmpty(run.Model, job.Model)
	for {
		model, err := chatFindModel(ctx, config, modelID)
		if err != nil {
			fail(err.Error())
			return
		}
		if !model.own() {
			stops, warns := chatCheckText(config, []string{job.Task, job.About})
			if len(stops) > 0 || len(warns) > 0 && !job.Accept {
				found := append(stops, warns...)
				chatNoteMatches(person.ID, chatForJob, found)
				fail("its text has " + chatFoundWords(found) + " in it, which may not go to " + model.To)
				return
			}
		}
		for_ := chatForSchedule
		if job.When.Every == "now" || job.When.Every == "once" {
			for_ = chatForJob
		}
		limit, cancel := context.WithTimeout(ctx, chatTurnLasts)
		turn := &chatTurn{s: s, config: config, person: person, model: model, messages: kept.Messages, for_: for_, most: job.Most, spent: kept.Spent,
			emit: func(event chatEvent) { kept.Events = append(kept.Events, event) }}
		turn.kept = func(messages []map[string]any) {
			kept.Messages, kept.Spent = messages, turn.spent
			if err := chatWriteLocked(job.keptPath(), "run "+job.ID, kept); err != nil {
				s.logf("keeping how far a job is: %v", err)
			}
		}
		turn.tools = s.toolsFor(turn, chatAsk{Chat: run.ID, Tools: append([]string{chatToolPages}, job.Tools...)})
		turn.system = chatPrompt(person, job.Zone, job.About, turn.tools, time.Now()) + "\nThis is a job that you do while the person isn't there: they read your answer later. Don't ask them anything; decide, and say what you decided.\n"
		steps := len(kept.Events)
		err = turn.run(limit)
		cancel()
		run.USD = turn.spent
		var down chatDownError
		switch {
		case err == nil:
			run.State = "done"
		case ctx.Err() != nil:
			if service.Err() != nil {
				// The service stops: the run goes on after it starts again.
				return
			}
			run.State = "stopped"
		case errors.As(err, &down):
			// What the broken step said so far is said again.
			kept.Events = kept.Events[:min(steps, len(kept.Events))]
			if job.Instead != "" && modelID != job.Instead {
				modelID = job.Instead
				run.Model = modelID
				continue
			}
			if time.Since(run.At) > chatJobWaits {
				fail(down.model.Name + " didn't answer for a day")
				break
			}
			// It leaves its place to others meanwhile, and begins again as
			// after a restart: with the chat's settings as they are then.
			run.State, run.Why = "waiting", down.model.Name+" is down"
			return
		default:
			event := chatErrorEvent(err)
			kept.Events = append(kept.Events, event)
			fail(event.D)
			if event.Why == "over" {
				run.State = "over"
			}
		}
		break
	}
	if run.State == "stopped" && len(kept.Events) == 0 || !s.jobs.has(job.ID) {
		return
	}
	if run.State == "stopped" {
		kept.Events = append(kept.Events, chatEvent{T: chatEventError, Why: "stopped"})
	}
	quick, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	data, err := json.Marshal(map[string]any{"what": "job", "job": job.ID, "run": run.ID, "chat": run.ID, "title": job.Name, "task": job.Task, "model": run.Model, "at": time.Now().UTC(),
		"events": s.packFiles(quick, person.ID, run.ID, chatJoinEvents(kept.Events))})
	if err == nil {
		err = chatDeliver(person, run.ID, data)
	}
	if err != nil {
		s.logf("keeping a job's result: %v", err)
		fail("its result can't be kept: " + err.Error())
	}
	s.boxes.drop(person.ID, run.ID)
}

// endJob notes how a run ended, and says so in Slack: that it ended, not
// what it says, nor its name, which is the person's own words.
func (s *chatServer) endJob(service context.Context, job chatJob, run chatJobRun) {
	if run.State == "running" || run.State == "waiting" {
		if run.State == "waiting" {
			s.jobs.change(job.Person, job.ID, func(j *chatJob) error {
				j.Runs[len(j.Runs)-1] = run
				j.again = time.Now().Add(chatJobAgain)
				return nil
			})
		}
		s.jobs.mu.Lock()
		delete(s.jobs.stop, job.ID)
		s.jobs.mu.Unlock()
		return // the service stops, or it waits
	}
	run.Ended = time.Now().UTC()
	after, err := s.jobs.change(job.Person, job.ID, func(j *chatJob) error {
		for i := range j.Runs {
			if j.Runs[i].ID == run.ID {
				j.Runs[i] = run
			}
		}
		switch run.State {
		case "done":
			j.Fails = 0
		case "failed", "over":
			if j.Fails++; j.Fails >= chatJobFails && !j.Next.IsZero() {
				j.Paused, j.Why = true, fmt.Sprintf("it didn't work %d times in a row", j.Fails)
			}
		}
		return nil
	})
	os.Remove(job.keptPath())
	s.jobs.mu.Lock()
	delete(s.jobs.stop, job.ID)
	s.jobs.mu.Unlock()
	s.jobs.nudge()
	if errors.Is(err, errChatGone) {
		return // it was deleted meanwhile
	} else if err != nil {
		s.logf("noting how a job ended: %v", err)
	}
	if run.State == "stopped" {
		return
	}
	person, _ := loadChatPerson(job.Person)
	config, _ := loadChatConfig()
	text := "A job of yours in Chat is done: "
	switch {
	case after.Paused && after.Fails >= chatJobFails:
		text = fmt.Sprintf("A job of yours in Chat is paused: it didn't work %d times in a row. Look at it: ", after.Fails)
	case run.State == "over":
		text = "A job of yours in Chat stopped at its limit. What it has so far: "
	case run.State == "failed":
		text = "A job of yours in Chat didn't work this time: "
	}
	if err := chatTell(person.slackID(), text+chatURL(config)); err != nil {
		s.logf("telling someone about their job: %v", err)
	}
}

// ---------------------------------------------------------------------------
// the page's side

func (s *chatServer) jobRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/jobs", s.opened(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		type shown struct {
			chatJob
			Running bool `json:"running"`
		}
		jobs := []shown{}
		for _, job := range s.jobs.list(who.person.ID) {
			jobs = append(jobs, shown{job, job.running()})
		}
		replyJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
	}))
	mux.HandleFunc("POST /api/jobs", s.opened(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		var ask chatJob
		if !chatRead(w, r, 1<<20, &ask) {
			return
		}
		job, found, err := s.saveJob(r.Context(), who, ask)
		if len(found) > 0 {
			replyJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": err.Error(), "found": found, "stops": slices.ContainsFunc(found, func(f chatFound) bool { return f.Stop })})
			return
		}
		if err != nil {
			replyError(w, http.StatusBadRequest, err)
			return
		}
		s.jobs.nudge()
		replyJSON(w, http.StatusOK, map[string]string{"id": job.ID})
	}))
	mux.HandleFunc("POST /api/jobs/{id}/{what}", s.opened(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		id, what := r.PathValue("id"), r.PathValue("what")
		_, err := s.jobs.change(who.person.ID, id, func(job *chatJob) error {
			switch what {
			case "pause":
				job.Paused, job.Why = true, ""
			case "resume":
				job.Paused, job.Why, job.Fails, job.Next = false, "", 0, job.When.next(time.Now(), job.where())
			case "run":
				if job.running() {
					return errors.New("it is running already")
				}
				job.Runs = append(job.Runs, chatJobRun{ID: newChatID(), At: time.Now().UTC(), State: "running", Model: job.Model})
			case "stop":
				if stop := s.jobs.stop[id]; stop != nil {
					stop()
				} else if job.running() { // it waits, and nothing works on it
					last := &job.Runs[len(job.Runs)-1]
					last.State, last.Ended = "stopped", time.Now().UTC()
					os.Remove(job.keptPath())
				}
			default:
				return errChatGone
			}
			return nil
		})
		if err != nil {
			replyError(w, http.StatusConflict, err)
			return
		}
		s.jobs.nudge()
		chatDone(w, nil)
	}))
	mux.HandleFunc("DELETE /api/jobs/{id}", s.opened(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		s.jobs.mu.Lock()
		defer s.jobs.mu.Unlock()
		job := s.jobs.of[r.PathValue("id")]
		if job == nil || job.Person != who.person.ID {
			chatDone(w, nil)
			return
		}
		if stop := s.jobs.stop[job.ID]; stop != nil {
			stop()
		}
		delete(s.jobs.of, job.ID)
		os.Remove(job.keptPath())
		err := os.Remove(job.path())
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
		chatDone(w, err)
	}))
}

// saveJob checks a job from the page, and makes or changes it.
func (s *chatServer) saveJob(ctx context.Context, who chatAsker, ask chatJob) (chatJob, []chatFound, error) {
	ask.Name, ask.Task = clipRunes(strings.TrimSpace(ask.Name), 80), strings.TrimSpace(ask.Task)
	if ask.Most == 0 {
		ask.Most = chatJobMost
	}
	switch {
	case ask.Task == "":
		return ask, nil, errors.New("say what to do")
	case len(ask.Task) > chatJobText || len(ask.About) > chatJobText:
		return ask, nil, errors.New("the text is too long")
	case ask.Most < 0.01 || ask.Most > chatJobMostMost:
		return ask, nil, fmt.Errorf("a job stops at %s at most each time", formatDollars(chatJobMostMost))
	}
	if err := ask.When.check(); err != nil {
		return ask, nil, err
	}
	if _, err := time.LoadLocation(ask.Zone); err != nil {
		return ask, nil, errors.New("this server doesn't know your time zone")
	}
	ask.Tools = slices.DeleteFunc(ask.Tools, func(tool string) bool { return tool != chatToolWeb && tool != chatToolCode })
	model, err := chatFindModel(ctx, who.config, ask.Model)
	if err != nil {
		return ask, nil, err
	}
	outside := !model.own()
	if !model.own() {
		ask.Instead = ""
	}
	if ask.Instead != "" {
		other, err := chatFindModel(ctx, who.config, ask.Instead)
		if err != nil {
			return ask, nil, err
		}
		outside = outside || !other.own()
	}
	if outside {
		stops, warns := chatCheckText(who.config, []string{ask.Task, ask.About})
		if found := append(stops, warns...); len(stops) > 0 || len(warns) > 0 && !ask.Accept {
			chatNoteMatches(who.person.ID, chatForJob, found)
			return ask, found, errors.New("the job has " + chatFoundWords(found) + " in it")
		}
	}
	now := time.Now()
	next := now.Add(-time.Second)
	if ask.When.Every != "now" {
		if next = ask.When.next(now, ask.where()); next.IsZero() {
			return ask, nil, errors.New("that time has passed")
		}
	}
	if ask.ID != "" {
		job, err := s.jobs.change(who.person.ID, ask.ID, func(job *chatJob) error {
			job.Name, job.Task, job.About, job.Model, job.Instead, job.Tools, job.Most, job.When, job.Zone, job.Accept = ask.Name, ask.Task, ask.About, ask.Model, ask.Instead, ask.Tools, ask.Most, ask.When, ask.Zone, ask.Accept
			job.Next, job.Fails = next, 0
			return nil
		})
		return job, nil, err
	}
	if len(s.jobs.list(who.person.ID)) >= chatJobsMine {
		return ask, nil, fmt.Errorf("you have %d jobs: delete one first", chatJobsMine)
	}
	job := chatJob{ID: newChatID(), Person: who.person.ID, Name: ask.Name, Task: ask.Task, About: ask.About, Model: ask.Model, Instead: ask.Instead, Tools: ask.Tools, Most: ask.Most, When: ask.When, Zone: ask.Zone, Accept: ask.Accept, Made: now.UTC(), Next: next, Runs: []chatJobRun{}}
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	if err := job.save(); err != nil {
		return job, nil, err
	}
	s.jobs.of[job.ID] = &job
	return job, nil, nil
}
