package cli

// An app's own address, <app>.chat-apps.<domain>: its page is a site of its
// own to the browser, so nothing in it can reach the chat. The chat's
// service answers there, lets in who the app belongs to and who has its link
// (chat_apps_share.go), and passes the rest to the app's socket. Signing in is the chat's: a ticket from the
// chat's page, good once and for a minute, leaves a cookie that counts
// while the chat's own session does.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"maps"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	chatAppTicketLasts = time.Minute
	// chatAppHiPath is hi's own part of an app's address.
	chatAppHiPath = "/__hi/"
	chatAppCookie = "hi_chatapp"
	// chatAppCookieSecure can only be set by this very address: an app
	// beside it can't leave one here.
	chatAppCookieSecure = "__Host-hi_chatapp"
)

// chatAppDoors are the tickets that nobody used yet, and the apps that wake
// up now.
type chatAppDoors struct {
	mu      sync.Mutex
	tickets map[string]chatAppTicket // by their hash
	waking  map[string]*chatAppWake
	guests  map[string]map[*context.CancelFunc]bool // their requests, by app
}

type chatAppTicket struct {
	app, person, session, to string
	ends                     time.Time
}

type chatAppWake struct {
	done chan struct{}
	up   *chatAppUp
	err  error
}

func (d *chatAppDoors) init() {
	d.tickets, d.waking, d.guests = map[string]chatAppTicket{}, map[string]*chatAppWake{}, map[string]map[*context.CancelFunc]bool{}
}

// ticket lets someone who is signed in to the chat into their app, once.
func (d *chatAppDoors) ticket(app chatApp, session chatSession, to string) string {
	token, now := randomToken(24), time.Now()
	d.mu.Lock()
	defer d.mu.Unlock()
	for hash, one := range d.tickets {
		if now.After(one.ends) {
			delete(d.tickets, hash)
		}
	}
	d.tickets[mailHash("chat app ticket", token)] = chatAppTicket{app: app.ID, person: app.Person, session: session.Token, to: to, ends: now.Add(chatAppTicketLasts)}
	return token
}

func (d *chatAppDoors) take(token, app string) (chatAppTicket, bool) {
	hash := mailHash("chat app ticket", token)
	d.mu.Lock()
	defer d.mu.Unlock()
	one, ok := d.tickets[hash]
	delete(d.tickets, hash)
	return one, ok && one.app == app && time.Now().Before(one.ends)
}

// chatAppDoorKey signs the apps' cookies.
func chatAppDoorKey() ([]byte, error) {
	file := filepath.Join(chatDir(), "apps.key")
	read := func() []byte {
		data, _ := os.ReadFile(file)
		key, _ := hex.DecodeString(strings.TrimSpace(string(data)))
		return key
	}
	if key := read(); len(key) >= 32 {
		return key, nil
	}
	unlock, err := lockFile(filepath.Join(chatDir(), ".lock"))
	if err != nil {
		return nil, err
	}
	defer unlock()
	if key := read(); len(key) >= 32 {
		return key, nil
	}
	if err := writeFileAtomic(file, []byte(randomHex(32)+"\n"), 0o600); err != nil {
		return nil, err
	}
	return read(), nil
}

func chatAppSign(key []byte, app, session, ends string) string {
	mac := hmac.New(sha256.New, key)
	fmt.Fprintf(mac, "chat app\x00%s\x00%s\x00%s", app, session, ends)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// chatAppCookieOf is an app's sign-in: which session of the chat, until
// when, and that hi wrote it.
func chatAppCookieOf(key []byte, ticket chatAppTicket, ends time.Time) string {
	until := strconv.FormatInt(ends.Unix(), 10)
	return ticket.session + "." + until + "." + chatAppSign(key, ticket.app, ticket.session, until)
}

// chatSessionOf is the chat's session with this hash, while it lasts.
func chatSessionOf(hash string) (chatSession, bool) {
	var file chatSessionFile
	readJSONFile(chatSessionsPath(), &file)
	i := slices.IndexFunc(file.Sessions, func(s chatSession) bool { return subtle.ConstantTimeCompare([]byte(s.Token), []byte(hash)) == 1 })
	if hash == "" || i < 0 || time.Now().After(file.Sessions[i].Ends) {
		return chatSession{}, false
	}
	return file.Sessions[i], true
}

// visitor is who opens an app, when it is theirs and they may still use the
// chat.
func (a *chatApps) visitor(r *http.Request, config chatConfig, id string) (chatApp, chatPerson, bool) {
	name := chatAppCookie
	if chatSecure(r) {
		name = chatAppCookieSecure
	}
	cookie, err := r.Cookie(name)
	if err != nil {
		return chatApp{}, chatPerson{}, false
	}
	parts := strings.Split(cookie.Value, ".")
	key, err := chatAppDoorKey()
	if err != nil || len(parts) != 3 || subtle.ConstantTimeCompare([]byte(chatAppSign(key, id, parts[0], parts[1])), []byte(parts[2])) != 1 {
		return chatApp{}, chatPerson{}, false
	}
	if until, err := strconv.ParseInt(parts[1], 10, 64); err != nil || time.Now().Unix() > until {
		return chatApp{}, chatPerson{}, false
	}
	session, ok := chatSessionOf(parts[0])
	if !ok {
		return chatApp{}, chatPerson{}, false
	}
	app, ok := loadChatApp(session.Person, id)
	person, known := loadChatPerson(session.Person)
	if !ok || !known || !a.s.door.may(config, chatKnown{Email: person.Email, Slack: person.slackID(), Name: person.Name}) {
		return chatApp{}, chatPerson{}, false
	}
	return app, person, true
}

// chatLocalTarget is a path at the same address, and nothing else.
func chatLocalTarget(to string) string {
	parsed, err := url.Parse(to)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || !strings.HasPrefix(parsed.Path, "/") || strings.HasPrefix(to, "//") || strings.ContainsAny(to, "\\\r\n") || strings.HasPrefix(parsed.Path, chatAppHiPath) {
		return "/"
	}
	return parsed.RequestURI()
}

// serve answers at an app's address.
func (a *chatApps) serve(w http.ResponseWriter, r *http.Request, config chatConfig, id string) {
	header := w.Header()
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "same-origin")
	header.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	// On every answer, also hi's own: an app's page could load one of those
	// in a frame and act from there.
	header.Set("Content-Security-Policy", chatAppPolicy(config, r, nil))
	if chatSecure(r) {
		header.Set("Strict-Transport-Security", "max-age=31536000")
	}
	if !config.On || !config.Apps.On || !chatAppIDPattern.MatchString(id) {
		chatAppPage(w, config, http.StatusNotFound, "Nothing here", "No app has this address now.", false)
		return
	}
	// A worker of the app's page would see the addresses that let someone in.
	if r.Header.Get("Service-Worker") != "" {
		replyJSON(w, http.StatusForbidden, map[string]string{"error": "an app of the chat has no service worker"})
		return
	}
	if r.URL.Path == chatAppHiPath+"in" && r.Method == http.MethodGet {
		a.letIn(w, r, config, id)
		return
	}
	if strings.HasPrefix(r.URL.Path, chatSharePath) && r.Method == http.MethodGet {
		a.letGuestIn(w, r, config, id)
		return
	}
	// Another app's page is of the same site, so the browser sends this
	// one's cookie along: it may open a page here, and nothing more.
	if from := r.Header.Get("Sec-Fetch-Site"); from == "same-site" || from == "cross-site" {
		if r.Method != http.MethodGet || !netExposePageLoad(r) && !netExposeFrameLoad(r) {
			replyJSON(w, http.StatusForbidden, map[string]string{"error": "this came from another page than the app's own"})
			return
		}
	}
	app, person, ok := a.visitor(r, config, id)
	identity, guest := chatAppIdentity(person), false
	if !ok {
		var done func()
		browser := r.Context()
		if app, r, done, ok = a.guest(r, config, id); ok {
			defer done()
			identity, guest = chatGuestIdentity(), true
			// Cut off when the link was turned off: an empty answer would
			// look as if what they sent was taken.
			defer func() {
				if r.Context().Err() != nil && browser.Err() == nil {
					panic(http.ErrAbortHandler)
				}
			}()
		}
	}
	if !ok {
		header.Set("Cache-Control", "no-store")
		if netExposePageLoad(r) || netExposeFrameLoad(r) {
			back := url.Values{"app": {id}, "to": {chatLocalTarget(r.URL.RequestURI())}}
			if _, err := r.Cookie(chatShareCookieName(r)); err == nil {
				back.Set("link", "1") // it had one, which ended
				chatShareForget(w, r)
			}
			http.Redirect(w, r, chatBase(config, r)+"apps/open?"+back.Encode(), http.StatusSeeOther)
			return
		}
		replyJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in first: open the app again from Chat"})
		return
	}
	header.Set("Content-Security-Policy", chatAppPolicy(config, r, app.Reach))
	if strings.HasPrefix(r.URL.Path, chatAppHiPath) {
		chatHelperFile(w, r, config)
		return
	}
	if guest && !chatGuestMay(r.URL.Path) {
		replyJSON(w, http.StatusForbidden, map[string]string{"error": "this is for the app's own person"})
		return
	}
	if app.moved() {
		a.toMoved(w, r, config, app)
		return
	}
	page := netExposePageLoad(r) || netExposeFrameLoad(r)
	if app.leaving() {
		chatAppPage(w, config, http.StatusServiceUnavailable, "One moment", app.Name+" is being made a hi app.", true)
		return
	}
	up, err := a.wake(r.Context(), config, app, page)
	if errors.Is(err, errChatAppWaking) {
		chatAppPage(w, config, http.StatusServiceUnavailable, "One moment", app.Name+" is waking up.", true)
		return
	}
	if err != nil {
		if r.Context().Err() == nil {
			a.s.logf("an app of the chat doesn't start: %v", err)
			text := app.Name + " doesn't start: " + err.Error() + "."
			var start errChatAppStart
			if guest {
				text = app.Name + " doesn't start now. Tell the person who shared it."
			} else if errors.As(err, &start) {
				text += " Ask for a repair in its chat, or go back to an earlier version there."
			}
			chatAppPage(w, config, http.StatusServiceUnavailable, "It doesn't start", text, false)
		}
		return
	}
	defer up.visit()()
	a.pass(w, r, config, identity, up)
}

// chatBase is the chat's own address as this browser reaches it.
func chatBase(config chatConfig, r *http.Request) string {
	if chatSecure(r) || chatHost(config) != "" && !strings.HasSuffix(hostOnly(r.Host), ".localhost") {
		return chatURL(config)
	}
	port := fmt.Sprint(chatLocalPort)
	if at := strings.LastIndexByte(r.Host, ':'); at >= 0 {
		port = r.Host[at+1:]
	}
	return "http://127.0.0.1:" + port + "/"
}

// letIn takes a ticket, and leaves the app's cookie.
func (a *chatApps) letIn(w http.ResponseWriter, r *http.Request, config chatConfig, id string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	ticket, ok := a.doors.take(r.URL.Query().Get("t"), id)
	// A ticket is used from the chat's page: a link to one on another site
	// would let its reader in as whoever made it.
	if ok && chatSecure(r) && r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		ok = false
	}
	if !ok {
		http.Redirect(w, r, chatBase(config, r)+"apps/open?"+url.Values{"app": {id}}.Encode(), http.StatusSeeOther)
		return
	}
	key, err := chatAppDoorKey()
	if err != nil {
		chatAppPage(w, config, http.StatusInternalServerError, "It doesn't open", "Something is wrong in Chat itself. Tell the IT team.", false)
		return
	}
	cookie := &http.Cookie{Name: chatAppCookie, Value: chatAppCookieOf(key, ticket, time.Now().Add(chatSigninLasts)), Path: "/", MaxAge: int(chatSigninLasts / time.Second), HttpOnly: true}
	if chatSecure(r) {
		cookie.Name, cookie.Secure, cookie.SameSite = chatAppCookieSecure, true, http.SameSiteStrictMode
	} else {
		// On this machine alone the chat is at 127.0.0.1 and the app at
		// *.localhost: two sites, so its frame needs this.
		cookie.Secure, cookie.SameSite, cookie.Partitioned = true, http.SameSiteNoneMode, true
	}
	http.SetCookie(w, cookie)
	chatShareForget(w, r) // they are its person, and no guest
	http.Redirect(w, r, chatLocalTarget(ticket.to), http.StatusSeeOther)
}

// openApp is GET /apps/open at the chat's address: where an app sends a
// browser that isn't signed in to it.
func (s *chatServer) openApp(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	config, _ := loadChatConfig()
	query := r.URL.Query()
	// Someone with an app's link, who may be its person.
	guest := query.Get("guest") != "" && config.Apps.On && chatAppIDPattern.MatchString(query.Get("app"))
	who, ok := s.asker(r)
	if !ok {
		// From a link on another site, such as Slack's, the browser leaves
		// the chat's cookie out: once more, from here.
		if query.Get("again") == "" {
			query.Set("again", "1")
			target := "/apps/open?" + query.Encode()
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
			fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>Chat</title><meta http-equiv="refresh" content="0;url=%s">`, html.EscapeString(target))
			return
		}
		if guest {
			http.Redirect(w, r, chatAppURL(config, r.Host, query.Get("app")), http.StatusSeeOther)
			return
		}
		if query.Get("link") != "" {
			chatShareEnded(w, r, config)
			return
		}
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	app, ok := loadChatApp(who.person.ID, query.Get("app"))
	if !ok && guest {
		http.Redirect(w, r, chatAppURL(config, r.Host, query.Get("app")), http.StatusSeeOther)
		return
	}
	if !ok || !config.Apps.On {
		chatAppPage(w, config, http.StatusNotFound, "Not here", "You have no app with this address. When someone shares theirs, it opens with the link they send you, until that ends.", false)
		return
	}
	http.Redirect(w, r, s.apps.entry(who, r, app, query.Get("to")), http.StatusSeeOther)
}

// entry is an app's address with a ticket for who asks.
func (a *chatApps) entry(who chatAsker, r *http.Request, app chatApp, to string) string {
	return chatAppURL(who.config, r.Host, app.ID) + strings.TrimPrefix(chatAppHiPath, "/") + "in?t=" + url.QueryEscape(a.doors.ticket(app, who.session, chatLocalTarget(to)))
}

var errChatAppWaking = errors.New("it is waking up")

// chatAppWakeSoon is how long a page waits for its app before it says so.
var chatAppWakeSoon = 3 * time.Second

// wake is the app, up. Everyone who asks meanwhile waits for the same
// start, which goes on when they leave.
func (a *chatApps) wake(ctx context.Context, config chatConfig, app chatApp, page bool) (*chatAppUp, error) {
	if up := a.isUp(app.ID); up != nil {
		return up, nil
	}
	a.doors.mu.Lock()
	wake := a.doors.waking[app.ID]
	if wake == nil {
		wake = &chatAppWake{done: make(chan struct{})}
		a.doors.waking[app.ID] = wake
		go func() {
			defer func() {
				if err := recover(); err != nil {
					wake.err = fmt.Errorf("something is wrong in Chat itself: %v", err)
				}
				a.doors.mu.Lock()
				delete(a.doors.waking, app.ID)
				a.doors.mu.Unlock()
				close(wake.done)
			}()
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
			defer cancel()
			wake.up, wake.err = a.awake(ctx, config, app)
		}()
	}
	a.doors.mu.Unlock()
	wait := time.Minute
	if page {
		wait = chatAppWakeSoon
	}
	select {
	case <-wake.done:
		return wake.up, wake.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(wait):
		return nil, errChatAppWaking
	}
}

// chatAppPolicy is what an app's page may do: load and send at its own
// address and the sites its person allowed, and be shown in the chat. Two
// ways out are left that no browser has a rule for: WebRTC, and an address
// that the page opens.
func chatAppPolicy(config chatConfig, r *http.Request, sites []string) string {
	ws := "ws://" + r.Host
	if chatSecure(r) {
		ws = "wss://" + r.Host
	}
	pages, sockets := chatSitePolicy(sites)
	return "default-src 'self' 'unsafe-inline' 'unsafe-eval' data: blob:" + pages + "; connect-src 'self' " + ws + " data: blob:" + pages + sockets + "; frame-ancestors 'self' " + strings.TrimSuffix(chatBase(config, r), "/") +
		"; form-action 'self'; object-src 'none'; base-uri 'self'"
}

// chatOwnPolicy is the app's own policy, without what says who may show it.
func chatOwnPolicy(policy string) string {
	var kept []string
	for _, part := range strings.Split(policy, ";") {
		words := strings.Fields(part)
		if len(words) == 0 {
			continue
		}
		if name := words[0]; !strings.EqualFold(name, "frame-ancestors") && !strings.EqualFold(name, "report-uri") && !strings.EqualFold(name, "report-to") {
			kept = append(kept, strings.Join(words, " "))
		}
	}
	return strings.Join(kept, "; ")
}

// chatNoHints passes over what an app sends before its answer (103, early
// hints): the browser would load what they name before it has hi's headers.
type chatNoHints struct{ http.ResponseWriter }

func (w chatNoHints) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w chatNoHints) WriteHeader(status int) {
	if status >= 200 || status == http.StatusSwitchingProtocols {
		w.ResponseWriter.WriteHeader(status)
	}
}

// pass hands a request to the app, with who asks in its headers.
func (a *chatApps) pass(w http.ResponseWriter, r *http.Request, config chatConfig, identity http.Header, up *chatAppUp) {
	// hi's own headers go on the app's answer in the end (ModifyResponse):
	// Go's proxy clears what is set here when an app sends a 1xx first.
	ours := w.Header().Clone()
	clear(w.Header())
	proto := "http"
	if chatSecure(r) {
		proto = "https"
	}
	framed := netExposeFrameLoad(r)
	(&httputil.ReverseProxy{
		FlushInterval: -1,
		Transport:     up.http,
		Rewrite: func(out *httputil.ProxyRequest) {
			out.SetURL(&url.URL{Scheme: "http", Host: "app"})
			out.Out.Host = out.In.Host
			for name := range out.Out.Header {
				if strings.HasPrefix(name, "X-Hi-") {
					out.Out.Header.Del(name)
				}
			}
			maps.Copy(out.Out.Header, identity)
			out.Out.Header.Set("X-Forwarded-Host", out.In.Host)
			out.Out.Header.Set("X-Forwarded-Proto", proto)
			chatDropCookies(out.Out)
			if framed {
				chatAppHelper.prepare(out.Out)
			}
		},
		ModifyResponse: func(response *http.Response) error {
			header := response.Header
			policies := header.Values("Content-Security-Policy")
			for _, name := range []string{"Content-Security-Policy-Report-Only", "X-Frame-Options", "Report-To", "Reporting-Endpoints", "Nel", "Strict-Transport-Security", "Referrer-Policy", "X-Content-Type-Options", "Permissions-Policy", "Clear-Site-Data"} {
				header.Del(name)
			}
			for name, values := range ours {
				header[name] = slices.Clone(values)
			}
			if framed { // beside the chat: with what answers its page
				chatAppHelper.modify(response, true)
			}
			for _, one := range policies {
				if one = chatOwnPolicy(one); one != "" && framed {
					one, _ = netExposeCSP(one)
				}
				if one != "" {
					header.Add("Content-Security-Policy", one)
				}
			}
			// A cookie is for the app's own address alone.
			cookies := header.Values("Set-Cookie")
			header.Del("Set-Cookie")
			for _, cookie := range cookies {
				if cookie = chatOwnCookie(cookie); cookie != "" {
					header.Add("Set-Cookie", cookie)
				}
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() != nil {
				return
			}
			maps.Copy(w.Header(), ours)
			// It stopped by itself: the next visit starts it again.
			if !chatAppBoxes.running(chatAppBoxName(chatAppOfHost(config, r.Host))) {
				a.letGo(chatAppOfHost(config, r.Host), up)
			}
			chatAppPage(w, config, http.StatusBadGateway, "One moment", "The app doesn't answer.", netExposePageLoad(r) || netExposeFrameLoad(r))
		},
	}).ServeHTTP(chatNoHints{w}, r)
}

func chatAppOfHost(config chatConfig, host string) string {
	id, _ := chatAppHost(config, host)
	return id
}

// chatDropCookies takes hi's own cookies out of what the app gets.
func chatDropCookies(r *http.Request) {
	cookies := r.Cookies()
	r.Header.Del("Cookie")
	for _, cookie := range cookies {
		if cookie.Name != chatAppCookie && cookie.Name != chatAppCookieSecure && cookie.Name != chatCookie && cookie.Name != chatCookieSecure && cookie.Name != chatShareCookie && cookie.Name != chatShareCookieSecure {
			r.AddCookie(cookie)
		}
	}
}

// chatOwnCookie is a cookie the app sets, for its own address only; "" for
// one with a name of hi's.
func chatOwnCookie(cookie string) string {
	parts := strings.Split(cookie, ";")
	name, _, _ := strings.Cut(strings.TrimSpace(parts[0]), "=")
	if strings.HasPrefix(strings.TrimPrefix(name, "__Host-"), "hi_") {
		return ""
	}
	return strings.Join(slices.DeleteFunc(parts, func(part string) bool {
		key, _, _ := strings.Cut(strings.TrimSpace(part), "=")
		return strings.EqualFold(key, "domain")
	}), ";")
}

// chatAppPage is a page of hi's at an app's address.
func chatAppPage(w http.ResponseWriter, config chatConfig, status int, title, text string, again bool) {
	header := w.Header()
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	origin := strings.TrimSuffix(chatURL(config), "/")
	header.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors "+origin+" http://127.0.0.1:* http://localhost:*; base-uri 'none'")
	header.Del("X-Frame-Options")
	w.WriteHeader(status)
	refresh := ""
	if again {
		refresh = `<meta http-equiv="refresh" content="2">`
	}
	fmt.Fprintf(w, `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><meta name="color-scheme" content="light dark">%s<title>%s</title><body style="font-family:system-ui,sans-serif;max-width:32rem;margin:22vh auto 0;padding:0 1.25rem;line-height:1.5"><h1 style="font-size:1.25rem">%s</h1><p>%s</p></body></html>`,
		refresh, html.EscapeString(title), html.EscapeString(title), html.EscapeString(text))
}

// ---------------------------------------------------------------------------
// the names and their certificate

// chatAppsServed says a name asked for at a listener in front is an app's
// of the chat.
func chatAppsServed(config chatConfig, host string) bool {
	if !config.Apps.On {
		return false
	}
	domain := chatAppsDomain(config)
	id, ok := strings.CutSuffix(strings.ToLower(host), "."+domain)
	return domain != "" && ok && chatAppIDPattern.MatchString(id)
}

// keepChatApps has the certificate for the apps' addresses, which the
// domain's own doesn't cover: *.chat-apps.<domain>.
func (c *appHTTPSCerts) keepChatApps(ctx context.Context, logf func(string, ...any)) {
	for {
		config, ok := loadChatConfig()
		name := chatAppsDomain(config)
		if domain, has := loadHiDomain(); ok && has && config.On && config.Apps.On && name != "" {
			dns, err := domain.provider()
			if err == nil {
				domain.Domain = name
				_, err = c.apps().ensure(ctx, domain, dns)
			}
			if err != nil {
				logf("the addresses of the chat's apps: %v", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}

// apps are the certificates beside the domain's, for the chat's apps.
func (c *appHTTPSCerts) apps() *appHTTPSCerts {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.chatApps == nil {
		c.chatApps = &appHTTPSCerts{}
	}
	return c.chatApps
}

// forName is what has a name's certificate.
func (c *appHTTPSCerts) forName(name string) *appHTTPSCerts {
	c.mu.Lock()
	apps := c.chatApps
	c.mu.Unlock()
	if apps == nil {
		return c
	}
	apps.mu.Lock()
	defer apps.mu.Unlock()
	if apps.config != nil && strings.HasSuffix(strings.ToLower(name), "."+apps.domain.Domain) {
		return apps
	}
	return c
}

// chatAppFrames is where the chat's page may show an app from, beside its
// own frames.
func chatAppFrames(r *http.Request) string {
	config, _ := loadChatConfig()
	if !config.Apps.On {
		return ""
	}
	address := chatAppURL(config, r.Host, "*")
	return " " + strings.TrimSuffix(address, "/")
}
