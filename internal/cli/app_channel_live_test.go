package cli

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slack-go/slack"
)

// The channel's members are its people: the team's own lead, other apps,
// and deactivated accounts are left out, so the dev page's People can't
// make a bot a developer.
func TestLiveTeamChannelMembersArePeople(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/conversations.members":
			w.Write([]byte(`{"ok":true,"members":["U07ANNA01","U07LEADBOT","U07GONE001","U07BO00001"],"response_metadata":{"next_cursor":""}}`))
		case "/users.info":
			user := r.FormValue("user")
			bot, deleted := user == "U07LEADBOT", user == "U07GONE001"
			body, _ := json.Marshal(map[string]any{"ok": true, "user": map[string]any{"id": user, "name": user, "is_bot": bot, "deleted": deleted, "profile": map[string]any{"display_name": user + " name"}}})
			w.Write(body)
		default:
			w.Write([]byte(`{"ok":false,"error":"unknown_method"}`))
		}
	}))
	defer server.Close()
	channel := &liveTeamChannel{api: slack.New("xoxb-test", slack.OptionAPIURL(server.URL+"/")), names: map[string]string{}, bots: map[string]bool{}}
	members, err := channel.members("C07PAYMENTS")
	if err != nil || !slices.Equal(members, []string{"U07ANNA01", "U07BO00001"}) {
		t.Fatal(members, err)
	}
	if channel.userName("U07ANNA01") != "U07ANNA01 name" {
		t.Fatal(channel.names)
	}
}

// Slack's usergroups.list says date_delete 0 for a group that isn't
// deleted: those count, a deleted one doesn't, and handles are lowercase.
func TestLiveTeamChannelUserGroups(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/usergroups.list" {
			w.Write([]byte(`{"ok":false,"error":"unknown_method"}`))
			return
		}
		w.Write([]byte(`{"ok":true,"usergroups":[
			{"id":"S1","handle":"Buyers","date_delete":0,"users":["U07ANNA01","U07BO00001"]},
			{"id":"S2","handle":"quality","date_delete":0,"users":["U07BO00001"]},
			{"id":"S3","handle":"gone","date_delete":1764000000,"users":["U07ANNA01"]}]}`))
	}))
	defer server.Close()
	channel := &liveTeamChannel{api: slack.New("xoxb-test", slack.OptionAPIURL(server.URL+"/"))}
	groups, err := channel.userGroups()
	if err != nil || len(groups) != 2 || !slices.Equal(groups["buyers"], []string{"U07ANNA01", "U07BO00001"}) || !slices.Equal(groups["quality"], []string{"U07BO00001"}) {
		t.Fatal(groups, err)
	}
}

// A call to Slack that gets no answer ends: the worker that records the
// channels waited on it for ever.
func TestSlackAPICallEnds(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	defer server.Close()
	defer close(release)
	savedBase, savedTimeout := slackAPIBase, slackAPITimeout
	slackAPIBase, slackAPITimeout = server.URL+"/", 200*time.Millisecond
	defer func() { slackAPIBase, slackAPITimeout = savedBase, savedTimeout }()
	channel := &liveTeamChannel{token: "xoxb-test"}
	done := make(chan error, 1)
	go func() { done <- channel.slackAPICall("conversations.info", url.Values{"channel": {"C1"}}, &struct{}{}) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("no error from a call with no answer")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the call didn't end")
	}
}

// The same for every call made through slack-go's client: hi makes its
// clients in one place, with a limit on each call. One that hung held the
// server's queue of approvals, or the reader of every app's events.
func TestEverySlackClientCallEnds(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	defer server.Close()
	defer close(release)
	savedTimeout := slackAPITimeout
	slackAPITimeout = 200 * time.Millisecond
	defer func() { slackAPITimeout = savedTimeout }()
	done := make(chan error, 1)
	go func() {
		_, err := newSlackClient("xoxb-test", slack.OptionAPIURL(server.URL+"/")).AuthTest()
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("no error from a call with no answer")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the call didn't end")
	}
	// No other place makes one.
	files, _ := filepath.Glob("*.go")
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		data, _ := os.ReadFile(file)
		if n := strings.Count(string(data), "slack.New("); n > 0 && file != "slack_ingest.go" {
			t.Errorf("%s makes a Slack client itself (%d): use newSlackClient", file, n)
		}
	}
}

// Slack says a call came too fast and names a short wait: the call is
// sent again, and its caller sees no error. A long wait is the caller's.
func TestSlackClientWaitsOutAShortRateLimit(t *testing.T) {
	var calls atomic.Int32
	wait := "2"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", wait)
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if r.Form.Get("token") == "" {
			t.Error("the second try has no body")
		}
		io.WriteString(w, `{"ok":true,"user_id":"U1"}`)
	}))
	defer server.Close()
	savedUnit := slackPacedUnit
	slackPacedUnit = time.Millisecond
	defer func() { slackPacedUnit = savedUnit }()
	if answer, err := newSlackClient("xoxb-test", slack.OptionAPIURL(server.URL+"/")).AuthTest(); err != nil || answer.UserID != "U1" || calls.Load() != 2 {
		t.Fatalf("%+v %v after %d calls", answer, err, calls.Load())
	}
	calls.Store(0)
	wait = "600000" // 10 minutes in the test's unit
	_, err := newSlackClient("xoxb-test", slack.OptionAPIURL(server.URL+"/")).AuthTest()
	var limited *slack.RateLimitedError
	if !errors.As(err, &limited) || calls.Load() != 1 {
		t.Fatalf("a long wait: %v after %d calls", err, calls.Load())
	}
}
