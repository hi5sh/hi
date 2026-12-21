package cli

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// presenceWindow is one browser window on a test board.
type presenceWindow struct {
	t    *testing.T
	conn *websocket.Conn
}

func openPresence(t *testing.T, url, who string) *presenceWindow {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(url, "http")+"?who="+who, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return &presenceWindow{t: t, conn: conn}
}

// until reads the pills until they're what's wanted.
func (w *presenceWindow) until(want func([]presencePerson) bool) []presencePerson {
	w.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		w.conn.SetReadDeadline(deadline)
		var message struct {
			People []presencePerson `json:"people"`
		}
		if err := w.conn.ReadJSON(&message); err != nil {
			w.t.Fatal(err)
		}
		if want(message.People) {
			return message.People
		}
	}
	w.t.Fatal("not as wanted")
	return nil
}

func pill(people []presencePerson, name string) presencePerson {
	for _, p := range people {
		if p.Name == name {
			return p
		}
	}
	return presencePerson{}
}

// Who's on a page: a pill a person, theirs first, a colour each, the
// windows counted, idle when every window is, and a closed or cut window
// gone.
func TestPresence(t *testing.T) {
	savedPing, savedWait := presencePing, presenceWait
	t.Cleanup(func() { presencePing, presenceWait = savedPing, savedWait })
	presencePing, presenceWait = 50*time.Millisecond, 300*time.Millisecond
	board := newPresenceBoard()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who := r.URL.Query().Get("who")
		board.serve(w, r, who, strings.ToUpper(who[:1])+who[1:], func(*http.Request) bool { return true })
	}))
	defer server.Close()

	olga := openPresence(t, server.URL, "olga")
	olga.until(func(p []presencePerson) bool { return len(p) == 1 && p[0].You && p[0].Tabs == 1 })
	olga2 := openPresence(t, server.URL, "olga")
	olga.until(func(p []presencePerson) bool { return len(p) == 1 && p[0].Tabs == 2 })
	sam := openPresence(t, server.URL, "sam")
	people := sam.until(func(p []presencePerson) bool { return len(p) == 2 })
	if !people[0].You || people[0].Name != "Sam" || pill(people, "Olga").Tabs != 2 || pill(people, "Olga").Color == pill(people, "Sam").Color {
		t.Fatalf("%+v", people)
	}
	// Idle: every window of a person's.
	olga.conn.WriteJSON(map[string]bool{"idle": true})
	if p := pill(sam.until(func(p []presencePerson) bool { return true }), "Olga"); p.Idle {
		t.Fatal("idle with a window still active")
	}
	olga2.conn.WriteJSON(map[string]bool{"idle": true})
	sam.until(func(p []presencePerson) bool { return pill(p, "Olga").Idle })
	olga.conn.WriteJSON(map[string]bool{"idle": false})
	sam.until(func(p []presencePerson) bool { return !pill(p, "Olga").Idle })
	// A window closed: the count goes down; the last one: the pill goes.
	olga2.conn.Close()
	sam.until(func(p []presencePerson) bool { return pill(p, "Olga").Tabs == 1 })
	olga.conn.Close()
	sam.until(func(p []presencePerson) bool { return len(p) == 1 })
	// A cut connection, one that stops answering pings: gone too.
	ken := openPresence(t, server.URL, "ken")
	sam.until(func(p []presencePerson) bool { return len(p) == 2 })
	ken.conn.SetPingHandler(func(string) error { return nil }) // no pong
	ken.conn.UnderlyingConn().(*net.TCPConn).CloseRead()
	sam.until(func(p []presencePerson) bool { return len(p) == 1 })
	// A colour is free again once its person has gone.
	board.mu.Lock()
	defer board.mu.Unlock()
	if len(board.colors) != 1 {
		t.Fatal(board.colors)
	}
}

// On the board, windows hear where the others are and what they hold, and
// that it changed; a window that doesn't show it hears nothing of it.
func TestPresenceOnBoard(t *testing.T) {
	board := newPresenceBoard()
	board.shows = true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who := r.URL.Query().Get("who")
		board.serve(w, r, who, strings.ToUpper(who[:1])+who[1:], func(*http.Request) bool { return true })
	}))
	defer server.Close()
	type news struct {
		Rev int            `json:"rev"`
		At  []presenceNews `json:"at"`
	}
	// next reads a window's messages until one is about the board.
	next := func(w *presenceWindow) news {
		t.Helper()
		for {
			w.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			var message struct {
				Board *news `json:"board"`
			}
			if err := w.conn.ReadJSON(&message); err != nil {
				t.Fatal(err)
			}
			if message.Board != nil {
				return *message.Board
			}
		}
	}
	say := func(w *presenceWindow, at any) { w.conn.WriteJSON(map[string]any{"at": at}) }
	olga, olga2, bo, idle := openPresence(t, server.URL, "olga"), openPresence(t, server.URL, "olga"), openPresence(t, server.URL, "bo"), openPresence(t, server.URL, "idle")
	say(olga, map[string]any{"x": 10, "y": 20, "picks": []string{"prices"}})
	say(olga2, map[string]any{"out": true})
	for { // both are there before Bo comes
		board.mu.Lock()
		n := 0
		for _, tab := range board.tabs {
			if tab.at != nil {
				n++
			}
		}
		board.mu.Unlock()
		if n == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Who comes hears where the others are.
	say(bo, map[string]any{"x": 1, "y": 2})
	got := next(bo)
	if len(got.At) != 2 || got.At[0].Name != "Olga" || got.At[0].At.X != 10 || got.At[0].At.Picks[0] != "prices" || got.At[0].Color == "" || !got.At[1].At.Out {
		t.Fatalf("%+v", got)
	}
	// The others hear of them, and a person's own other window doesn't.
	if got := next(olga); len(got.At) != 1 || got.At[0].Name != "Bo" || got.At[0].At.Y != 2 {
		t.Fatalf("%+v", got)
	}
	// What isn't a place on the board is left out: the next one is heard.
	for _, bad := range []any{map[string]any{"x": 1e9}, map[string]any{"picks": []string{"<b>"}}, map[string]any{"holds": map[string]any{"../x": []int{1, 2}}}, map[string]any{"types": "A B"}, "here"} {
		say(bo, bad)
	}
	say(bo, map[string]any{"x": 5, "y": 6, "types": "prices", "holds": map[string]any{"prices": []int{7, 8}}})
	if got := next(olga); len(got.At) != 1 || got.At[0].At.X != 5 || got.At[0].At.Types != "prices" || got.At[0].At.Holds["prices"] != [2]float64{7, 8} {
		t.Fatalf("%+v", got)
	}
	board.changed(12)
	if got := next(olga); got.Rev != 12 {
		t.Fatalf("%+v", got)
	}
	// One that leaves the board, and one whose window closes, are gone.
	say(bo, nil)
	if got := next(olga); len(got.At) != 1 || got.At[0].At != nil || got.At[0].Tab == 0 {
		t.Fatalf("%+v", got)
	}
	say(bo, map[string]any{"x": 1, "y": 1})
	next(olga)
	bo.conn.Close()
	if got := next(olga); len(got.At) != 1 || got.At[0].At != nil {
		t.Fatalf("%+v", got)
	}
	// A window that never showed the board heard only the pills.
	board.mu.Lock()
	defer board.mu.Unlock()
	for _, tab := range board.tabs {
		if tab.who == "idle" && (len(tab.news) > 0 || tab.rev > 0) {
			t.Fatalf("%+v", tab)
		}
	}
	_ = idle
}

// Only the page's own people: an admin signed in, or an app's owner or
// developer on its dev page.
func TestPresenceSignedIn(t *testing.T) {
	a := setupAdminTest(t)
	request, _ := http.NewRequest("GET", a.server.URL+"/api/presence", nil)
	if response, err := http.DefaultClient.Do(request); err != nil || response.StatusCode == http.StatusSwitchingProtocols || response.StatusCode == http.StatusOK {
		t.Fatal("the admin page's presence without signing in:", err)
	}
	b, _ := appTestDevPage(t)
	if code, _ := appTestDevPageCall(t, b.devPageHandler(), appTestAskerKey, "GET", "api/presence", nil); code == http.StatusOK || code == http.StatusSwitchingProtocols {
		t.Fatal("someone who isn't a developer sees who's on the dev page:", code)
	}
}
