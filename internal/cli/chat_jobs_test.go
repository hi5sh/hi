package cli

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestChatWhen(t *testing.T) {
	stockholm, err := time.LoadLocation("Europe/Stockholm")
	if err != nil {
		t.Skip(err)
	}
	at := func(text string) time.Time {
		when, err := time.ParseInLocation("2006-01-02 15:04", text, stockholm)
		if err != nil {
			t.Fatal(err)
		}
		return when
	}
	kolkata, _ := time.LoadLocation("Asia/Kolkata")
	for _, one := range []struct {
		name  string
		when  chatWhen
		after time.Time
		want  time.Time
	}{
		{"later today", chatWhen{Every: "day", At: "08:00"}, at("2026-12-28 07:59"), at("2026-12-28 08:00")},
		{"now, once", chatWhen{Every: "now", At: "08:00"}, at("2026-12-28 07:00"), time.Time{}},
		{"not twice", chatWhen{Every: "day", At: "08:00"}, at("2026-12-28 08:00"), at("2026-12-29 08:00")},
		{"over the weekend", chatWhen{Every: "weekday", At: "08:00"}, at("2027-01-01 09:00"), at("2027-01-04 08:00")},
		{"sunday", chatWhen{Every: "week", Day: 0, At: "20:00"}, at("2026-12-28 07:00"), at("2027-01-03 20:00")},
		{"a month", chatWhen{Every: "month", Day: 28, At: "06:00"}, at("2027-01-28 07:00"), at("2027-02-28 06:00")},
		{"the same clock in summer", chatWhen{Every: "day", At: "08:00"}, at("2027-03-27 09:00"), at("2027-03-28 08:00")},
		{"an hour", chatWhen{Every: "hour", At: "00:20"}, at("2026-12-28 07:20"), at("2026-12-28 08:20")},
		{"an hour, half off", chatWhen{Every: "hour", At: "00:20"}, time.Date(2026, 12, 28, 7, 21, 0, 0, kolkata), time.Date(2026, 12, 28, 8, 20, 0, 0, kolkata)},
		{"once", chatWhen{Every: "once", On: "2026-12-30", At: "10:00"}, at("2026-12-28 07:00"), at("2026-12-30 10:00")},
		{"once, past", chatWhen{Every: "once", On: "2026-12-01", At: "10:00"}, at("2026-12-28 07:00"), time.Time{}},
	} {
		if err := one.when.check(); err != nil {
			t.Errorf("%s: %v", one.name, err)
		}
		if got := one.when.next(one.after, one.after.Location()); !got.Equal(one.want) {
			t.Errorf("%s: %s, not %s", one.name, got, one.want)
		}
	}
	for _, bad := range []chatWhen{{Every: "minute", At: "00:00"}, {Every: "day"}, {Every: "month", Day: 31, At: "08:00"}, {Every: "week", Day: 7, At: "08:00"}, {Every: "once", At: "08:00"}} {
		if bad.check() == nil {
			t.Errorf("%+v is allowed", bad)
		}
	}
}

func (w *chatWorld) job(c *chatTester, fields map[string]any) string {
	w.t.Helper()
	ask := map[string]any{"task": "Tell me about the XYLOPHONE", "model": chatTestModel, "when": map[string]any{"every": "now"}, "most": 1}
	for name, value := range fields {
		ask[name] = value
	}
	var made struct {
		ID string `json:"id"`
	}
	if err := c.call(context.Background(), http.MethodPost, "/api/jobs", ask, &made); err != nil {
		w.t.Fatal(err)
	}
	return made.ID
}

func (w *chatWorld) ended(c *chatTester, id string, runs int) chatJob {
	w.t.Helper()
	var job chatJob
	chatEventually(w.t, "the job's end", func() bool {
		for _, one := range w.s.jobs.list(c.person) {
			if one.ID == id {
				job = one
			}
		}
		w.s.jobs.mu.Lock()
		busy := w.s.jobs.stop[id] != nil
		w.s.jobs.mu.Unlock()
		return len(job.Runs) == runs && !job.running() && !busy
	})
	return job
}

// A job runs without its person, its result waits for them, and
// neither the files, the log, nor Slack say a word of it.
func TestChatJobRuns(t *testing.T) {
	w := newChatWorld(t)
	w.answers(func(_ map[string]any, rw http.ResponseWriter, _ *http.Request) {
		chatStream(rw, 0.02, "XYLOPHONE facts")
	})
	c := w.login("U0ANNA0001")
	id := w.job(c, map[string]any{"name": "XYLOPHONE weekly"})
	w.s.startJobs(t.Context(), time.Now())
	job := w.ended(c, id, 1)
	if job.Runs[0].State != "done" || job.Runs[0].USD != 0.02 || !job.Next.IsZero() {
		t.Fatalf("%+v", job)
	}
	// The job has ended a moment before Slack hears of it.
	chatEventually(t, "word in Slack", func() bool {
		return strings.Contains(w.slack.told("U0ANNA0001"), "A job of yours in Chat is done")
	})
	if told := w.slack.told("U0ANNA0001"); strings.Contains(told, "XYLOPHONE") {
		t.Errorf("%q", told)
	}
	if _, err := os.Stat(chatItemPath(c.person, chatInbox, job.Runs[0].ID)); err != nil {
		t.Error(err)
	}
	filepath.Walk(chatDir(), func(path string, info os.FileInfo, err error) error {
		if data, _ := os.ReadFile(path); strings.Contains(string(data), "XYLOPHONE") {
			t.Errorf("%s has a word of the job", path)
		}
		return nil
	})
	if strings.Contains(w.log.String(), "XYLOPHONE") {
		t.Error("the log has a word of the job")
	}
	// Someone else has nothing to do with it.
	bob := w.login("U0BOB00001")
	if err := bob.call(t.Context(), http.MethodPost, "/api/jobs/"+id+"/run", map[string]any{}, nil); err == nil {
		t.Error("another person ran it")
	}
	var list struct {
		Jobs []chatJob `json:"jobs"`
	}
	if bob.call(t.Context(), http.MethodGet, "/api/jobs", nil, &list); len(list.Jobs) != 0 {
		t.Errorf("another person sees it: %+v", list)
	}
}

func TestChatJobPausesAfterThreeFailures(t *testing.T) {
	w := newChatWorld(t)
	w.answers(func(_ map[string]any, rw http.ResponseWriter, _ *http.Request) {
		rw.WriteHeader(http.StatusBadGateway)
		io.WriteString(rw, `{"error":{"message":"no"}}`)
	})
	c := w.login("U0ANNA0001")
	id := w.job(c, map[string]any{"when": map[string]any{"every": "day", "at": "08:00"}})
	for n := range 3 {
		w.s.startJobs(t.Context(), time.Now().AddDate(0, 0, 2*(n+1)))
		if job := w.ended(c, id, n+1); job.Runs[n].State != "failed" || job.Paused != (n == 2) {
			t.Fatalf("%d: %+v", n, job)
		}
	}
	chatEventually(t, "word in Slack", func() bool {
		return strings.Contains(w.slack.told("U0ANNA0001"), "is paused: it didn't work 3 times")
	})

	w.s.startJobs(t.Context(), time.Now().AddDate(0, 1, 0))
	if job := w.ended(c, id, 3); !job.Paused {
		t.Error("it runs on")
	}
	if err := c.call(t.Context(), http.MethodPost, "/api/jobs/"+id+"/resume", map[string]any{}, nil); err != nil {
		t.Fatal(err)
	}
	if job := w.ended(c, id, 3); job.Paused || job.Fails != 0 || job.Next.Before(time.Now()) {
		t.Errorf("%+v", job)
	}
}

// A run stops at the job's own limit, and a job with a secret in it is
// never made for a model outside.
func TestChatJobLimitAndSecrets(t *testing.T) {
	w := newChatWorld(t)
	w.answers(func(ask map[string]any, rw http.ResponseWriter, _ *http.Request) {
		args, _ := json.Marshal(map[string]any{"id": "p", "title": "P", "kind": "text", "content": "x"})
		chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "c1", "function": map[string]any{"name": "make_page", "arguments": string(args)}}}}, "finish_reason": "tool_calls"}}})
		io.WriteString(rw, "data: "+string(chunk)+"\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"cost\":0.3}}\n\ndata: [DONE]\n\n")
	})
	c := w.login("U0ANNA0001")
	id := w.job(c, map[string]any{"most": 0.5})
	w.s.startJobs(t.Context(), time.Now())
	if job := w.ended(c, id, 1); job.Runs[0].State != "over" || w.models.count() != 2 {
		t.Fatalf("%+v after %d calls", job.Runs, w.models.count())
	}
	err := c.call(t.Context(), http.MethodPost, "/api/jobs", map[string]any{"task": "use sk-or-" + "v1-" + strings.Repeat("0123456789abcdef", 4), "model": chatTestModel, "when": map[string]any{"every": "now"}}, nil)
	if chatStatus(err) != http.StatusUnprocessableEntity {
		t.Errorf("%v", err)
	}
}

// After a restart a run goes on from its last step, and isn't paid twice.
func TestChatJobGoesOnAfterARestart(t *testing.T) {
	w := newChatWorld(t)
	second := make(chan struct{})
	w.answers(func(ask map[string]any, rw http.ResponseWriter, r *http.Request) {
		if messages := ask["messages"].([]any); len(messages) > 2 {
			close(second)
			<-r.Context().Done()
			return
		}
		args, _ := json.Marshal(map[string]any{"id": "p", "title": "P", "kind": "text", "content": "x"})
		chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "c1", "function": map[string]any{"name": "make_page", "arguments": string(args)}}}}, "finish_reason": "tool_calls"}}})
		io.WriteString(rw, "data: "+string(chunk)+"\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"cost\":0.3}}\n\ndata: [DONE]\n\n")
	})
	c := w.login("U0ANNA0001")
	id := w.job(c, nil)
	service, stop := context.WithCancel(context.Background())
	w.s.startJobs(service, time.Now())
	<-second
	stop()
	w.s.jobs.all.Wait()
	var steps int
	w.answers(func(ask map[string]any, rw http.ResponseWriter, _ *http.Request) {
		steps = len(ask["messages"].([]any))
		chatStream(rw, 0.1, "done")
	})
	w.s = newChatServer(w.log)
	w.s.jobs.load(w.s.logf)
	w.s.startJobs(t.Context(), time.Now())
	job := w.ended(c, id, 1)
	if job.Runs[0].State != "done" || steps != 4 || job.Runs[0].USD < 0.39 || job.Runs[0].USD > 0.41 {
		t.Fatalf("%d messages, %+v", steps, job.Runs)
	}
	if _, err := os.Stat((&job).keptPath()); err == nil {
		t.Error("what it kept is still there")
	}
}

// While the org's own model is down a job waits, or goes to the model its
// person chose beforehand; never anywhere by itself.
func TestChatJobWithoutItsModel(t *testing.T) {
	newEndpointTest(t)
	w := newChatWorld(t)
	w.set(func(c *chatConfig) { c.Models = []string{"anthropic/claude-sonnet-9"} })
	models := loadServerModels()
	models.Endpoints[0].URL = "http://127.0.0.1:1/v1"
	if err := saveServerModels(models); err != nil {
		t.Fatal(err)
	}
	const own = "own:dgx/qwen4-35b-a3b"
	c := w.login("U0ANNA0001")
	waits := w.job(c, map[string]any{"model": own})
	w.s.startJobs(t.Context(), time.Now())
	chatEventually(t, "the job waits", func() bool {
		jobs := w.s.jobs.list(c.person)
		return len(jobs) == 1 && len(jobs[0].Runs) == 1 && jobs[0].Runs[0].State == "waiting"
	})
	if w.models.count() != 0 {
		t.Fatal("it went outside")
	}
	if err := c.call(t.Context(), http.MethodPost, "/api/jobs/"+waits+"/stop", map[string]any{}, nil); err != nil {
		t.Fatal(err)
	}
	if job := w.ended(c, waits, 1); job.Runs[0].State != "stopped" {
		t.Errorf("%+v", job.Runs)
	}
	id := w.job(c, map[string]any{"model": own, "instead": chatTestModel})
	w.s.startJobs(t.Context(), time.Now())
	if job := w.ended(c, id, 1); job.Runs[0].State != "done" || job.Runs[0].Model != chatTestModel || w.models.count() != 1 {
		t.Errorf("%+v", job.Runs)
	}
}
