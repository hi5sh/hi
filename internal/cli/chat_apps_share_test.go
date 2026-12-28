package cli

import (
	"bufio"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// link shares an app, and is its path at the app's address.
func (w *chatAppsWorld) link(c *chatTester, id string, how map[string]any) (string, chatAppView) {
	w.t.Helper()
	var view chatAppView
	if err := c.do("POST", "/api/apps/"+id+"/share", how, &view); err != nil {
		w.t.Fatal(err)
	}
	if view.Share == nil {
		w.t.Fatal("no link")
	}
	return mustURL(w.t, view.Share.URL).RequestURI(), view
}

var chatPageLoad = []string{"Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "document", "Accept", "text/html"}

// follows opens a link in a browser that knows nothing of the chat; nil
// when it lets nobody in.
func (w *chatAppsWorld) follows(id, link string) *chatVisitor {
	w.t.Helper()
	response, body := (&chatVisitor{w: w, id: id}).ask("GET", link, "", append([]string{"Sec-Fetch-Site", "cross-site"}, chatPageLoad...)...)
	for _, cookie := range response.Cookies() {
		if cookie.Name == chatShareCookie && cookie.Value != "" {
			if to := response.Header.Get("Location"); to != w.page.URL+"/apps/open?app="+id+"&guest=1" {
				w.t.Errorf("the link leads to %q", to)
			}
			if !cookie.HttpOnly || cookie.MaxAge != int(chatShareMost/time.Second) || cookie.SameSite != http.SameSiteLaxMode || strings.Contains(body, cookie.Value) || response.Header.Get("Referrer-Policy") != "no-referrer" {
				w.t.Errorf("%+v %v", cookie, response.Header)
			}
			return &chatVisitor{w: w, id: id, cookie: "-; " + chatShareCookie + "=" + cookie.Value}
		}
	}
	if response.StatusCode != http.StatusGone || !strings.Contains(body, "This link has ended") {
		w.t.Errorf("a link that doesn't work: %s %s", response.Status, body)
	}
	return nil
}

// A link lets someone in without a sign-in, as a guest, who works on the
// same data and gets no further.
func TestChatAppSharedByALink(t *testing.T) {
	w := newChatAppsWorld(t)
	anna, bob := w.login("U0ANNA0001"), w.login("U0BOB00001")
	app, other := w.made(anna, "Loans"), w.made(anna, "Rooms")
	link, view := w.link(anna, app.ID, map[string]any{"hours": 168})
	if left := time.Until(view.Share.Ends); left < 167*time.Hour || left > 169*time.Hour {
		t.Errorf("it ends in %v", left)
	}
	guest := w.follows(app.ID, link)
	if guest == nil {
		t.Fatal("not in")
	}
	if response, body := guest.ask("POST", "/notes", "from a guest.", "X-Hi-Email", "anna@example.com", "X-Hi-Level", "owner"); response.StatusCode != 200 || body != "from a guest." {
		t.Fatalf("%s %s", response.Status, body)
	}
	w.boxes.mu.Lock()
	h := w.boxes.heads
	w.boxes.mu.Unlock()
	if h.Get("X-Hi-Email") != "" || h.Get("X-Hi-Name") != "Guest" || h.Get("X-Hi-Level") != "guest" || strings.Contains(h.Get("Cookie"), "hi_") {
		t.Errorf("the app is told %v", h)
	}
	if _, body := w.opens(anna, app.ID).ask("GET", "/notes", ""); body != "from a guest." {
		t.Errorf("its person sees %q", body)
	}
	// Its person is themself with both cookies.
	mine := w.opens(anna, app.ID)
	mine.cookie += guest.cookie[1:]
	mine.ask("GET", "/notes", "")
	w.boxes.mu.Lock()
	level := w.boxes.heads.Get("X-Hi-Level")
	w.boxes.mu.Unlock()
	if level != "owner" {
		t.Errorf("its person is %q", level)
	}
	// Not the tools of the chat's model, however written.
	for _, at := range []string{"/mcp", "/mcp/", "//mcp", "/x/../mcp", "/%6dcp", "/MCP"} {
		if response, _ := guest.ask("POST", at, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); response.StatusCode != http.StatusForbidden {
			t.Errorf("%s: %s", at, response.Status)
		}
	}
	// Not another app, not the chat, and not for another page's calls.
	if response, _ := (&chatVisitor{w: w, id: other.ID, cookie: guest.cookie}).ask("GET", "/notes", ""); response.StatusCode != http.StatusUnauthorized {
		t.Errorf("another app: %s", response.Status)
	}
	if w.follows(other.ID, link) != nil {
		t.Error("the link opens another app")
	}
	if response, _ := guest.ask("POST", "/notes", "x", "Sec-Fetch-Site", "same-site"); response.StatusCode != http.StatusForbidden {
		t.Errorf("from another page: %s", response.Status)
	}
	if err := bob.do("POST", "/api/apps/"+app.ID+"/share", map[string]any{"never": true}, nil); chatStatus(err) != http.StatusNotFound {
		t.Errorf("someone else shares it: %v", err)
	}
	if err := bob.do("DELETE", "/api/apps/"+app.ID+"/share", nil, nil); chatStatus(err) != http.StatusNotFound {
		t.Errorf("someone else turns it off: %v", err)
	}
	// The model knows that it is shared, and not the link.
	if words := chatAppWords(mustChatApp(t, anna.person, app.ID), true); !strings.Contains(words, "Others can open it with a link now, until") || strings.Contains(words, filepath.Base(link)) {
		t.Error(words)
	}
	if text := chatTestRead(filepath.Join(chatAppDir(anna.person, app.ID), "chatapp.json")); text == "" || strings.Contains(text, filepath.Base(link)) {
		t.Error("the token is in the app's record, or there is none")
	}
}

// The link ends when it is said to, when it is turned off, and with its
// person's own use of the chat.
func TestChatAppLinkEnds(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	app := w.made(c, "Loans")
	in := func(v *chatVisitor) bool {
		t.Helper()
		response, _ := v.ask("GET", "/notes", "")
		if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s", response.Status)
		}
		return response.StatusCode == http.StatusOK
	}
	for _, how := range []map[string]any{{}, {"hours": 0}, {"hours": -1}, {"hours": 100000}, {"hours": 1 << 40}, {"hours": 5, "never": true}} {
		if err := c.do("POST", "/api/apps/"+app.ID+"/share", how, nil); chatStatus(err) != http.StatusBadRequest {
			t.Errorf("%v: %v", how, err)
		}
	}
	link, view := w.link(c, app.ID, map[string]any{"never": true})
	if !view.Share.Ends.IsZero() {
		t.Errorf("it ends %v", view.Share.Ends)
	}
	guest := w.follows(app.ID, link)
	// Another end is the same link.
	if again, _ := w.link(c, app.ID, map[string]any{"hours": 1}); again != link || !in(guest) {
		t.Errorf("%s, then %s", link, again)
	}
	// Its time is over.
	ends := func(at time.Time) {
		if _, err := changeChatApp(c.person, app.ID, func(app *chatApp) error { app.Share.Ends = at; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	ends(time.Now().Add(-time.Second))
	if in(guest) || w.follows(app.ID, link) != nil || w.view(c, app.ID).Share != nil {
		t.Error("it works after its end")
	}
	response, _ := guest.ask("GET", "/", "", chatPageLoad...)
	at := mustURL(t, response.Header.Get("Location"))
	if at.Path != "/apps/open" || at.Query().Get("link") != "1" || !chatDropsShare(response) {
		t.Fatalf("%s %v", response.Status, at)
	}
	answer, err := http.Get(at.String() + "&again=1")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(answer.Body)
	answer.Body.Close()
	if answer.StatusCode != http.StatusGone || !strings.Contains(string(body), "This link has ended") {
		t.Errorf("%s %s", answer.Status, body)
	}
	// What ended doesn't come back with a new link.
	next, _ := w.link(c, app.ID, map[string]any{"hours": 24})
	if next == link || in(guest) {
		t.Error("the old link works again")
	}
	guest = w.follows(app.ID, next)
	if err := c.do("DELETE", "/api/apps/"+app.ID+"/share", nil, nil); err != nil {
		t.Fatal(err)
	}
	if in(guest) || w.follows(app.ID, next) != nil {
		t.Error("it works after it was turned off")
	}
	// Signing out ends nothing for the others; losing the chat does.
	last, _ := w.link(c, app.ID, map[string]any{"never": true})
	guest = w.follows(app.ID, last)
	if err := c.do("POST", "/api/signout", map[string]any{}, nil); err != nil {
		t.Fatal(err)
	}
	if !in(guest) {
		t.Error("out when its person signed out")
	}
	w.slack.gone["U0ANNA0001"] = true
	w.s.door.forget()
	if in(guest) || w.follows(app.ID, last) != nil {
		t.Error("in after its person left")
	}
}

// What a guest has open ends with the link too, and their person's goes on.
func TestChatAppLinkEndsWhatIsOpen(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	app := w.made(c, "Loans")
	link, _ := w.link(c, app.ID, map[string]any{"never": true})
	guest, owner := w.follows(app.ID, link), w.opens(c, app.ID)
	open := func(v *chatVisitor) *bufio.Reader {
		t.Helper()
		r, _ := http.NewRequestWithContext(t.Context(), "GET", w.page.URL+"/stream", nil)
		r.Host = v.id + ".localhost:" + w.port()
		r.Header.Set("Cookie", chatAppCookie+"="+v.cookie)
		response, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { response.Body.Close() })
		lines := bufio.NewReader(response.Body)
		if line, err := lines.ReadString('\n'); err != nil || line != "tick\n" {
			t.Fatalf("%q %v", line, err)
		}
		return lines
	}
	ends := func(lines *bufio.Reader) bool {
		over := make(chan bool, 1)
		go func() {
			for range 40 {
				if _, err := lines.ReadString('\n'); err != nil {
					over <- true
					return
				}
			}
			over <- false
		}()
		return <-over
	}
	config, _ := loadChatConfig()
	theirs, mine := open(guest), open(owner)
	w.link(c, app.ID, map[string]any{"hours": 48})
	if w.s.apps.tendGuests(config); ends(theirs) {
		t.Error("another end cut them off")
	}
	if _, err := changeChatApp(c.person, app.ID, func(app *chatApp) error { app.Share.Ends = time.Now().Add(-time.Second); return nil }); err != nil {
		t.Fatal(err)
	}
	if w.s.apps.tendGuests(config); !ends(theirs) {
		t.Error("it goes on after the link's end")
	}
	link, _ = w.link(c, app.ID, map[string]any{"hours": 72})
	guest = w.follows(app.ID, link)
	theirs = open(guest)
	w.slack.gone["U0ANNA0001"] = true
	w.s.door.forget()
	if w.s.apps.tendGuests(config); !ends(theirs) {
		t.Error("it goes on after its person left")
	}
	delete(w.slack.gone, "U0ANNA0001")
	w.s.door.forget()
	theirs = open(guest)
	// What they send when it is turned off isn't answered as if it was taken.
	saved := make(chan error, 1)
	go func() {
		r, _ := http.NewRequest("POST", w.page.URL+"/slow", strings.NewReader("x"))
		r.Host = guest.id + ".localhost:" + w.port()
		r.Header.Set("Cookie", chatAppCookie+"="+guest.cookie)
		response, err := http.DefaultTransport.RoundTrip(r)
		if err == nil {
			response.Body.Close()
		}
		saved <- err
	}()
	time.Sleep(200 * time.Millisecond)
	if err := c.do("DELETE", "/api/apps/"+app.ID+"/share", nil, nil); err != nil {
		t.Fatal(err)
	}
	if !ends(theirs) {
		t.Error("a guest's stream goes on after the link was turned off")
	}
	if err := <-saved; err == nil {
		t.Error("a request that was cut off got an answer")
	}
	if ends(mine) {
		t.Error("its person's stream ended")
	}
	chatEventually(t, "no guests", func() bool {
		w.s.apps.doors.mu.Lock()
		defer w.s.apps.doors.mu.Unlock()
		return len(w.s.apps.doors.guests) == 0
	})
}

func chatDropsShare(response *http.Response) bool {
	return slices.ContainsFunc(response.Cookies(), func(cookie *http.Cookie) bool { return cookie.Name == chatShareCookie && cookie.MaxAge < 0 })
}

// An app's own person who opens its link comes in as themself, and doesn't
// stay behind as a guest.
func TestChatAppLinkOpenedByItsPerson(t *testing.T) {
	w := newChatAppsWorld(t)
	anna, bob := w.login("U0ANNA0001"), w.login("U0BOB00001")
	app := w.made(anna, "Loans")
	link, _ := w.link(anna, app.ID, map[string]any{"never": true})
	guest := w.follows(app.ID, link)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	through := func(c *chatTester) string {
		t.Helper()
		r, _ := http.NewRequest("GET", w.page.URL+"/apps/open?guest=1&again=1&app="+app.ID, nil)
		if c != nil {
			r.Header.Set("Authorization", "Bearer "+c.token)
		}
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response.Header.Get("Location")
	}
	own := "http://" + app.ID + ".localhost:" + w.port() + "/"
	for name, c := range map[string]*chatTester{"nobody": nil, "bob": bob} {
		if to := through(c); to != own {
			t.Errorf("%s goes to %q", name, to)
		}
	}
	to := through(anna)
	if !strings.HasPrefix(to, own+"__hi/in?t=") {
		t.Fatalf("its person goes to %q", to)
	}
	response, _ := guest.ask("GET", mustURL(t, to).RequestURI(), "")
	if !chatDropsShare(response) {
		t.Errorf("they stay a guest: %v", response.Header)
	}
	// The app's page gets no worker, which would see such addresses.
	if response, _ := guest.ask("GET", "/worker.js", "", "Service-Worker", "script"); response.StatusCode != http.StatusForbidden {
		t.Errorf("a service worker: %s", response.Status)
	}
}
