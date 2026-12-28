package cli

// Sharing an app: a link that lets in whoever has it, without a sign-in,
// for as long as its person said. The apps are on the org's network only, so
// the link is all there is to it. Each app has one link at a time. Its token
// is computed from hi's own key, so the page can show the link again and no
// file holds it. A browser that opened it keeps the token in a cookie, and
// each request is checked against the app as it is now: turned off is out at
// once.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	chatSharePath         = chatAppHiPath + "share/"
	chatShareCookie       = "hi_chatapp_share"
	chatShareCookieSecure = "__Host-hi_chatapp_share"
	// chatShareMost is the longest a link lasts that ends at all, and as
	// long as a browser keeps a cookie.
	chatShareMost = 400 * 24 * time.Hour
	// chatLevelGuest is X-Hi-Level for who came by the link.
	chatLevelGuest = "guest"
)

// chatAppShare is an app's link.
type chatAppShare struct {
	ID   string    `json:"id"` // another link has another
	Made time.Time `json:"made"`
	Ends time.Time `json:"ends,omitzero"` // zero: never
}

func (s *chatAppShare) on() bool {
	return s != nil && s.ID != "" && (s.Ends.IsZero() || time.Now().Before(s.Ends))
}

func (s *chatAppShare) token(key []byte, app string) string {
	mac := hmac.New(sha256.New, key)
	fmt.Fprintf(mac, "chat app share\x00%s\x00%s", app, s.ID)
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

// chatShareView is the link as the app's person sees it.
type chatShareView struct {
	URL  string    `json:"url"`
	Ends time.Time `json:"ends,omitzero"`
}

func chatShareViewOf(config chatConfig, host string, app chatApp) *chatShareView {
	key, err := chatAppDoorKey()
	if !app.Share.on() || err != nil {
		return nil
	}
	if chatAppsDomain(config) != "" {
		host = chatHost(config) // also when the chat is open on the machine itself
	}
	return &chatShareView{URL: strings.TrimSuffix(chatAppURL(config, host, app.ID), "/") + chatSharePath + app.Share.token(key, app.ID), Ends: app.Share.Ends}
}

// share makes the link, or lets the one there is last for as long from now
// on; 0 is without an end.
func (a *chatApps) share(app chatApp, lasts time.Duration) error {
	if lasts < 0 || lasts > chatShareMost {
		return errors.New("a link works for an hour to 400 days, or never expires")
	}
	_, err := changeChatApp(app.Person, app.ID, func(app *chatApp) error {
		if app.Now == 0 {
			return errors.New("nothing of it runs yet")
		}
		if err := app.left(); err != nil {
			return err
		}
		now, link := time.Now().UTC(), app.Share
		if !link.on() { // what ended stays ended
			link = &chatAppShare{ID: randomHex(8), Made: now}
		}
		next := *link
		if next.Ends = (time.Time{}); lasts > 0 {
			next.Ends = now.Add(lasts)
		}
		app.Share = &next
		return nil
	})
	return err
}

func (a *chatApps) unshare(app chatApp) error {
	_, err := changeChatApp(app.Person, app.ID, func(app *chatApp) error { app.Share = nil; return nil })
	a.doors.guestsOut(app.ID)
	return err
}

// guestTime is a guest's request, which guestsOut ends: one that stays open,
// such as a stream, would go on after the link was turned off.
func (d *chatAppDoors) guestTime(ctx context.Context, app string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.guests[app] == nil {
		d.guests[app] = map[*context.CancelFunc]bool{}
	}
	d.guests[app][&cancel] = true
	return ctx, sync.OnceFunc(func() {
		cancel()
		d.mu.Lock()
		defer d.mu.Unlock()
		delete(d.guests[app], &cancel)
		if len(d.guests[app]) == 0 {
			delete(d.guests, app)
		}
	})
}

func (d *chatAppDoors) guestsOut(app string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for cancel := range d.guests[app] {
		(*cancel)()
	}
}

// tendGuests ends what is still open for guests when their link has ended
// meanwhile. A new request finds that out itself.
func (a *chatApps) tendGuests(config chatConfig) {
	a.doors.mu.Lock()
	ids := slices.Collect(maps.Keys(a.doors.guests))
	a.doors.mu.Unlock()
	for _, id := range ids {
		if app, ok := chatAppByID(id); !ok || !a.sharedNow(config, app) {
			a.doors.guestsOut(id)
		}
	}
}

func chatShareCookieName(r *http.Request) string {
	if chatSecure(r) {
		return chatShareCookieSecure
	}
	return chatShareCookie
}

// chatShareForget drops a cookie that opens nothing any more, or that its
// own person doesn't need.
func chatShareForget(w http.ResponseWriter, r *http.Request) {
	if _, err := r.Cookie(chatShareCookieName(r)); err == nil {
		http.SetCookie(w, chatShareCookieOf(r, "", -1))
	}
}

// Lax: a link in Slack comes from another site.
func chatShareCookieOf(r *http.Request, token string, age int) *http.Cookie {
	return &http.Cookie{Name: chatShareCookieName(r), Value: token, Path: "/", MaxAge: age, HttpOnly: true, Secure: chatSecure(r), SameSite: http.SameSiteLaxMode}
}

// sharedNow says whether the app's link works. It ends with its person's own
// use of the chat: who left the org leaves no way in.
func (a *chatApps) sharedNow(config chatConfig, app chatApp) bool {
	if !app.Share.on() {
		return false
	}
	person, known := loadChatPerson(app.Person)
	return known && a.s.door.may(config, chatKnown{Email: person.Email, Slack: person.slackID(), Name: person.Name})
}

// shared is the app that this token opens now.
func (a *chatApps) shared(config chatConfig, id, token string) (chatApp, bool) {
	app, ok := chatAppByID(id)
	key, err := chatAppDoorKey()
	if !ok || err != nil || !app.Share.on() || subtle.ConstantTimeCompare([]byte(app.Share.token(key, id)), []byte(token)) != 1 {
		return chatApp{}, false
	}
	return app, a.sharedNow(config, app)
}

// guest is the app for someone who came by its link, with their request,
// which ends when the link does.
func (a *chatApps) guest(r *http.Request, config chatConfig, id string) (app chatApp, _ *http.Request, done func(), ok bool) {
	cookie, err := r.Cookie(chatShareCookieName(r))
	if err != nil {
		return chatApp{}, r, nil, false
	}
	// Before the look at the link: one turned off in between ends it.
	ctx, done := a.doors.guestTime(r.Context(), id)
	if app, ok = a.shared(config, id, cookie.Value); !ok {
		done()
		return chatApp{}, r, nil, false
	}
	return app, r.WithContext(ctx), done, true
}

// letGuestIn is GET /__hi/share/<token> at the app's address: the link.
func (a *chatApps) letGuestIn(w http.ResponseWriter, r *http.Request, config chatConfig, id string) {
	header := w.Header()
	header.Set("Cache-Control", "no-store")
	header.Set("Referrer-Policy", "no-referrer")
	token := strings.TrimPrefix(r.URL.Path, chatSharePath)
	if _, ok := a.shared(config, id, token); !ok {
		chatShareForget(w, r)
		chatShareEnded(w, r, config)
		return
	}
	// The cookie outlives the link's end, which can be moved.
	http.SetCookie(w, chatShareCookieOf(r, token, int(chatShareMost/time.Second)))
	// By way of the chat: if it is the app's own person, they come in as
	// themselves.
	http.Redirect(w, r, chatBase(config, r)+"apps/open?"+url.Values{"app": {id}, "guest": {"1"}}.Encode(), http.StatusSeeOther)
}

func chatShareEnded(w http.ResponseWriter, r *http.Request, config chatConfig) {
	chatAppPage(w, config, http.StatusGone, "This link has ended", "The app isn't shared with it any more. Ask the person who sent it for a new one. If the app is yours, open it from Chat: "+chatBase(config, r), false)
}

// chatGuestIdentity is what an app is told of who came by the link: hi
// doesn't know them.
func chatGuestIdentity() http.Header {
	header := http.Header{}
	header.Set(netExposeNameHeader, url.PathEscape("Guest"))
	header.Set(netExposeLevelHeader, chatLevelGuest)
	return header
}

// chatGuestMay says whether a guest may ask for this path: the tools at
// /mcp are for the chat's model, as the app's person.
func chatGuestMay(at string) bool {
	at = strings.ToLower(path.Clean("/" + at))
	return at != appMCPPath && !strings.HasPrefix(at, appMCPPath+"/")
}
