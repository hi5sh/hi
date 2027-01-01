package cli

// The agencies' service, hi server __agencies, in hi-agencies.service: one for
// all of them, apart from the server and from the chat. It is the only one
// that changes their work. Its page is on a socket that the admin page's
// listener and the entrances pass the name to, and the commands on this
// machine speak to it on another.

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

func agencySocketDir() string     { return filepath.Join(agenciesDir(), "sockets") }
func agencyPageSocket() string    { return filepath.Join(agencySocketDir(), "page.sock") }
func agencyControlSocket() string { return filepath.Join(agencySocketDir(), "control.sock") }

// place is where the page is, as the functions that name a page take it: the
// chat's do for this one too.
func (s agencySettings) place() chatConfig {
	return chatConfig{On: s.On, Name: s.name(), Host: s.Host, Entrance: s.Entrance, Local: s.Local}
}

func agencyURL() string {
	settings, _ := loadAgencySettings()
	if host := chatHost(settings.place()); host != "" {
		return "https://" + host + "/"
	}
	return fmt.Sprintf("http://127.0.0.1:%d/", agencyLocalPort)
}

func agencyLink(name string) string { return agencyURL() + name }

// life is the service's own time: it ends when the service does.
func (h *agencyHub) life() context.Context {
	if h.ctx == nil {
		return context.Background()
	}
	return h.ctx
}

type agencyServer struct {
	hub *agencyHub
	mux *http.ServeMux
}

func newAgencyServer(log io.Writer) *agencyServer {
	s := &agencyServer{hub: newAgencyHub(log), mux: http.NewServeMux()}
	s.signinRoutes()
	s.pageRoutes()
	s.apiRoutes()
	return s
}

func agencyServe(stderr io.Writer) error {
	settings, ok := loadAgencySettings()
	if !ok || !settings.On {
		return errors.New("agencies are off on this machine; hi server agency on turns them on")
	}
	if err := os.MkdirAll(agencySocketDir(), 0o700); err != nil {
		return err
	}
	// Two services would each start the same work.
	unlock, err := lockFile(filepath.Join(agenciesDir(), ".service.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	s := newAgencyServer(stderr)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	s.hub.ctx = ctx
	// Without a key only the org's own models are asked: that is no reason not
	// to start.
	if waitForVault(ctx, "the agencies' service", s.hub.logf, func() error { _, err := chatOpenRouterKey(settings.calls()); return err }); ctx.Err() != nil {
		return nil
	}
	page, err := listenUnix(agencyPageSocket())
	if err != nil {
		return err
	}
	control, err := listenUnix(agencyControlSocket())
	if err != nil {
		return err
	}
	server := &http.Server{Handler: s, ReadHeaderTimeout: 15 * time.Second, IdleTimeout: serverIdleTimeout}
	go server.Serve(page)
	// Who can open this socket is this machine's own account.
	local := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who := agencyPerson{Name: firstNonEmpty(r.Header.Get("Hi-By"), "this machine"), Admin: true}
		s.mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), agencyLocal{}, who)))
	}), ReadHeaderTimeout: 15 * time.Second}
	go local.Serve(control)
	if port, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", agencyLocalPort)); err != nil {
		s.hub.logf("listening on 127.0.0.1:%d: %v", agencyLocalPort, err)
	} else {
		go server.Serve(port)
	}
	s.hub.logf("the agencies run hi %s, at %s", version, agencyURL())
	s.hub.follow(ctx)
	// Runs go on in their boxes, and the next service takes them up.
	return nil
}

// agencyLocal is a request of a command on this machine.
type agencyLocal struct{}

// ---------------------------------------------------------------------------
// who is asking

type agencySession struct {
	Token string    `json:"token"`
	Email string    `json:"email,omitempty"`
	Slack string    `json:"slack,omitempty"`
	Name  string    `json:"name,omitempty"`
	Ends  time.Time `json:"ends"`
	// Machine is somebody with this machine's account, who made the link with
	// hi agency open.
	Machine bool `json:"machine,omitempty"`
	// Once is a link's: it signs in one time.
	Once bool `json:"once,omitempty"`
}

const agencyCookie = "hi_agencies"

func changeAgencySessions(change func([]agencySession) []agencySession) error {
	if err := os.MkdirAll(agenciesDir(), 0o700); err != nil {
		return err
	}
	unlock, err := lockFile(filepath.Join(agenciesDir(), ".sessions.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	path := filepath.Join(agenciesDir(), "sessions.json")
	var list []agencySession
	readJSONFile(path, &list)
	list = change(slices.DeleteFunc(list, func(s agencySession) bool { return time.Now().After(s.Ends) }))
	return writeJSONFile(path, list, 0o600)
}

func agencyNewSession(session agencySession, lasts time.Duration) (string, error) {
	token := randomToken(32)
	session.Token, session.Ends = mailHash("agency session", token), time.Now().Add(lasts).UTC()
	return token, changeAgencySessions(func(list []agencySession) []agencySession { return append(list, session) })
}

func agencyFindSession(token string, once bool) (agencySession, bool) {
	var list []agencySession
	readJSONFile(filepath.Join(agenciesDir(), "sessions.json"), &list)
	hash := []byte(mailHash("agency session", token))
	for _, session := range list {
		if token != "" && session.Once == once && time.Now().Before(session.Ends) && subtle.ConstantTimeCompare([]byte(session.Token), hash) == 1 {
			return session, true
		}
	}
	return agencySession{}, false
}

func agencyEndSession(token string) error {
	hash := mailHash("agency session", token)
	return changeAgencySessions(func(list []agencySession) []agencySession {
		return slices.DeleteFunc(list, func(s agencySession) bool { return s.Token == hash })
	})
}

func agencyCookieName(r *http.Request) string {
	if chatSecure(r) {
		return "__Host-" + agencyCookie
	}
	return agencyCookie
}

func agencySetCookie(w http.ResponseWriter, r *http.Request, token string) {
	cookie := &http.Cookie{Name: agencyCookieName(r), Value: token, Path: "/", MaxAge: int(chatSigninLasts / time.Second), HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: chatSecure(r)}
	if token == "" {
		cookie.MaxAge = -1
	}
	http.SetCookie(w, cookie)
}

// known says who somebody is here, and whether there is anything for them: an
// admin of the server, or a person of an agency. It is asked at each request,
// so who is taken off is out at once.
func (s *agencyServer) known(p agencyPerson) (agencyPerson, bool) {
	admins, _ := loadAdminConfig()
	p.Admin = p.Admin || homeIsAdmin(admins, p.Slack, p.Email)
	if p.Admin {
		return p, true
	}
	for _, o := range s.hub.list() {
		if o.now().part(p) != "" {
			return p, true
		}
	}
	return p, false
}

func (s *agencyServer) asker(r *http.Request) (agencyPerson, bool) {
	if who, ok := r.Context().Value(agencyLocal{}).(agencyPerson); ok {
		return who, true
	}
	cookie, err := r.Cookie(agencyCookieName(r))
	if err != nil {
		return agencyPerson{}, false
	}
	session, ok := agencyFindSession(cookie.Value, false)
	if !ok {
		return agencyPerson{}, false
	}
	return s.known(agencyPerson{Email: session.Email, Slack: session.Slack, Name: session.Name, Admin: session.Machine})
}

// fromHere says that a request is the page's own: no other page, and no app
// beside it under the domain, can make a browser ask.
func (s *agencyServer) fromHere(r *http.Request) bool {
	if r.Context().Value(agencyLocal{}) != nil {
		return true
	}
	if r.Method == http.MethodGet {
		site := r.Header.Get("Sec-Fetch-Site")
		return site == "" || site == "same-origin" || site == "none"
	}
	return chatSameOrigin(r)
}

func (s *agencyServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Cross-Origin-Opener-Policy", "same-origin")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
	header.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	if chatSecure(r) {
		header.Set("Strict-Transport-Security", "max-age=31536000")
	}
	settings, _ := loadAgencySettings()
	host := hostOnly(r.Host)
	if name := chatHost(settings.place()); (name == "" || !strings.EqualFold(host, name)) && host != "127.0.0.1" && host != "localhost" {
		http.Error(w, "this address isn't the agencies'", http.StatusMisdirectedRequest)
		return
	}
	s.mux.ServeHTTP(w, r)
}

// ---------------------------------------------------------------------------
// signing in

func (s *agencyServer) flow() mailSigninFlow {
	flow := mailSigninFlow{
		store: mailStoreAt(filepath.Join(agenciesDir(), "signins.json")),
		what:  func() string { return "Agencies" },
		link:  func(token string) string { return agencyURL() + "email?t=" + url.QueryEscape(token) },
		who: func(email string) (string, string) {
			known := chatKnownByEmail(email)
			if _, ok := s.known(agencyPerson{Email: known.Email, Slack: known.Slack}); !ok {
				return "", ""
			}
			return known.Email, firstNonEmpty(known.Name, known.Email)
		},
		done: func(w http.ResponseWriter, r *http.Request, entry mailSignin) (string, error) {
			known := chatKnownByEmail(entry.Email)
			person, ok := s.known(agencyPerson{Email: known.Email, Slack: known.Slack, Name: known.Name})
			if !ok {
				return "", errors.New("there is no agency here for you")
			}
			token, err := agencyNewSession(agencySession{Email: person.Email, Slack: person.Slack, Name: person.Name}, chatSigninLasts)
			if err != nil {
				return "", err
			}
			agencySetCookie(w, r, token)
			return "/", nil
		},
		slackTo: func(email, _ string) string { return chatKnownByEmail(email).Slack },
		log:     s.hub.logf,
	}
	if chatSlackNow() != nil {
		flow.slack = chatTell
	}
	return flow
}

func (s *agencyServer) signinRoutes() {
	fromHere := func(handle http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !s.fromHere(r) {
				replyError(w, http.StatusForbidden, errAgencyNotPage)
				return
			}
			handle(w, r)
		}
	}
	s.mux.HandleFunc("GET /api/email", func(w http.ResponseWriter, r *http.Request) { s.flow().ways(w, r) })
	s.mux.HandleFunc("POST /api/email", fromHere(func(w http.ResponseWriter, r *http.Request) { s.flow().start(w, r) }))
	s.mux.HandleFunc("POST /api/email/code", fromHere(func(w http.ResponseWriter, r *http.Request) { s.flow().code(w, r) }))
	s.mux.HandleFunc("GET /email", func(w http.ResponseWriter, r *http.Request) { s.flow().confirm(w, r) })
	s.mux.HandleFunc("POST /email", fromHere(func(w http.ResponseWriter, r *http.Request) { s.flow().confirm(w, r) }))
	// The link of hi agency open: its ticket is after the #, which no server
	// and no log sees, and it signs in once.
	s.mux.HandleFunc("POST /api/ticket", fromHere(func(w http.ResponseWriter, r *http.Request) {
		var ask struct {
			Ticket string `json:"ticket"`
		}
		if !chatRead(w, r, 4<<10, &ask) {
			return
		}
		session, ok := agencyFindSession(ask.Ticket, true)
		if !ok {
			replyError(w, http.StatusForbidden, errors.New("this link has ended: hi agency open makes another"))
			return
		}
		err := agencyEndSession(ask.Ticket)
		token := ""
		if err == nil {
			session.Once = false
			token, err = agencyNewSession(session, chatSigninLasts)
		}
		if err != nil {
			replyError(w, http.StatusInternalServerError, err)
			return
		}
		agencySetCookie(w, r, token)
		replyJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))
	s.mux.HandleFunc("POST /api/signout", fromHere(func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie(agencyCookieName(r)); err == nil {
			agencyEndSession(cookie.Value)
		}
		agencySetCookie(w, r, "")
		replyJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))
}

var errAgencyNotPage = errors.New("this comes from the agencies' own page only")

// ---------------------------------------------------------------------------
// its name

// agencyFront answers the agencies' name on the admin page's listeners.
func agencyFront(page http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		settings, ok := loadAgencySettings()
		host := hostOnly(r.Host)
		name := chatHost(settings.place())
		if !ok || !settings.On || name == "" || !strings.EqualFold(host, name) {
			page.ServeHTTP(w, r)
			return
		}
		proto, client := "http", r.RemoteAddr
		if h, _, err := net.SplitHostPort(client); err == nil {
			client = h
		}
		if r.TLS != nil || settings.Host != "" && r.Header.Get("X-Forwarded-Proto") == "https" {
			proto = "https"
		}
		if proto == "http" {
			http.Redirect(w, r, "https://"+host+r.URL.RequestURI(), http.StatusMovedPermanently)
			return
		}
		if settings.Host != "" {
			client = mailFrom(r)
		}
		pageProxy(agencyPageSocket(), "Agencies aren't up at this moment.", client, proto).ServeHTTP(w, r)
	})
}

// agencyEntranceName says that a name asked at an entrance is the agencies'.
func agencyEntranceName(entrance, host string) bool {
	settings, ok := loadAgencySettings()
	return ok && settings.On && !settings.Local && settings.Entrance == entrance && strings.EqualFold(host, chatHost(settings.place()))
}

// agencyKeepName keeps the name in the domain's zone, as the chat's is.
func agencyKeepName(logf func(string, ...any)) error {
	settings, ok := loadAgencySettings()
	place := settings.place()
	return keepPageName(filepath.Join(agenciesDir(), "https-record.json"), filepath.Join(agenciesDir(), "https-taken"), place,
		ok && settings.On && !settings.Local && settings.Host == "", []string{chatHost(place)}, logf)
}
