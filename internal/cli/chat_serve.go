package cli

// The chat's service, hi server __chat, in hi-chat.service: apart from
// the server, so that an experiment here can't take Slack and approvals
// down. It listens on a socket that the admin page's listener and the
// entrances pass chat.<domain> to, and on 127.0.0.1:1985.
//
// What it logs never has a message's text, a title, or a key in it.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

type chatServer struct {
	log io.Writer
	// uploads are the places for large requests, by person.
	uploads sync.Map
	logMu   sync.Mutex
	door    chatDoor
	runs    chatRuns
	boxes   chatBoxes
	jobs    chatJobs
	apps    chatApps
	// desk is what other programs do here, and turns their locks, by what they
	// do and for whom (door_chat.go).
	desk  doorDesk
	turns sync.Map
	// devices are the terminals that wait to be let in.
	devices chatDevices
	mux     http.Handler
}

func newChatServer(log io.Writer) *chatServer {
	s := &chatServer{log: log}
	s.runs.init()
	s.jobs.init()
	s.apps.init(s)
	s.mux = s.routes()
	return s
}

func (s *chatServer) logf(format string, args ...any) {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	fmt.Fprintf(s.log, "hi: "+format+"\n", args...)
}

// chatServe is hi server __chat.
func chatServe(stderr io.Writer) error {
	config, ok := loadChatConfig()
	if !ok || !config.On {
		return errors.New("the chat is off on this machine; hi server chat on turns it on")
	}
	if err := os.MkdirAll(chatSocketDir(), 0o700); err != nil {
		return err
	}
	s := newChatServer(stderr)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if err := chatWaitForVault(ctx, s.logf); err != nil || ctx.Err() != nil {
		return err
	}
	page, err := listenUnix(chatPageSocket())
	if err != nil {
		return err
	}
	server := &http.Server{Handler: s, ReadHeaderTimeout: 15 * time.Second, IdleTimeout: serverIdleTimeout}
	go server.Serve(page)
	if port, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", chatLocalPort)); err != nil {
		s.logf("listening on 127.0.0.1:%d: %v", chatLocalPort, err)
	} else {
		go server.Serve(port)
	}
	s.logf("the chat runs hi %s, at %s", version, chatURL(config))
	go chatModels(ctx, config) // the list is there when the first person comes
	go s.boxes.tend(ctx, s.logf)
	go s.tendJobs(ctx)
	go s.apps.tend(ctx)
	go func() {
		for tick := time.NewTicker(time.Hour); ; {
			s.tendKeys(time.Now())
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	<-ctx.Done()
	talksEnd(3 * time.Second)
	// What is being written now is kept for its person.
	s.runs.end(20 * time.Second)
	s.boxes.sweep(true)
	return nil
}

// ---------------------------------------------------------------------------
// who is asking

// chatAsker is a request's person and session.
type chatAsker struct {
	person   chatPerson
	session  chatSession
	token    string
	byHeader bool
	config   chatConfig
}

// asker is who a request is from, when they may still use the chat: a
// person who lost access is out within minutes, whatever their session.
func (s *chatServer) asker(r *http.Request) (chatAsker, bool) {
	config, ok := loadChatConfig()
	if !ok || !config.On {
		return chatAsker{}, false
	}
	token, byHeader := chatToken(r)
	session, ok := chatFindSession(token)
	if id, own := r.Context().Value(chatAsks{}).(string); own { // hi itself, for them (page_tools_chat.go)
		session, ok = chatSession{Person: id}, true
	}
	if !ok {
		return chatAsker{}, false
	}
	person, ok := loadChatPerson(session.Person)
	if !ok || !s.door.may(config, chatKnown{Email: person.Email, Slack: person.slackID(), Name: person.Name}) {
		return chatAsker{}, false
	}
	return chatAsker{person: person, session: session, token: token, byHeader: byHeader, config: config}, true
}

type chatHandler func(http.ResponseWriter, *http.Request, chatAsker)

// fromPage says a request may be answered as the page's: a change comes
// from the page itself, and so does every read that a browser says where
// it came from.
func fromChatPage(r *http.Request) bool {
	if _, byHeader := chatToken(r); byHeader || r.Context().Value(chatAsks{}) != nil {
		return true
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		site := r.Header.Get("Sec-Fetch-Site")
		return site == "" || site == "same-origin" || site == "none"
	}
	return chatSameOrigin(r)
}

var errChatNotPage = errors.New("this comes from the chat's own page only")

// signedIn is a route for someone who signed in.
func (s *chatServer) signedIn(handle chatHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !fromChatPage(r) {
			replyError(w, http.StatusForbidden, errChatNotPage)
			return
		}
		who, ok := s.asker(r)
		if !ok {
			replyJSON(w, http.StatusUnauthorized, map[string]any{"error": "sign in first", "signin": true})
			return
		}
		// A page that is still open as someone else than who signed in here
		// meanwhile, in another tab, reads and writes nothing.
		if page := r.Header.Get("Hi-Chat-Person"); page != "" && page != who.person.ID {
			replyJSON(w, http.StatusUnauthorized, map[string]any{"error": "someone else is signed in here now", "signin": true})
			return
		}
		handle(w, r, who)
	}
}

// chatRead reads a request's JSON, and answers when it isn't.
func chatRead(w http.ResponseWriter, r *http.Request, most int64, into any) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		replyError(w, http.StatusUnsupportedMediaType, errors.New("the request is JSON"))
		return false
	}
	if err := decodeBody(r, most, into); err != nil {
		replyError(w, http.StatusBadRequest, errors.New("the request can't be read, or is too large"))
		return false
	}
	return true
}

// chatUploads are how many large requests one person sends at once.
const chatUploads = 4

// wholeBody reads a large request to its end, in a place of its person's,
// and not for longer than a slow line needs. It answers itself when it
// can't.
func (s *chatServer) wholeBody(w http.ResponseWriter, r *http.Request, person string, most int64, tooLarge string) bool {
	places, _ := s.uploads.LoadOrStore(person, make(chan struct{}, chatUploads))
	select {
	case places.(chan struct{}) <- struct{}{}:
		defer func() { <-places.(chan struct{}) }()
	case <-r.Context().Done():
		return false
	case <-time.After(time.Minute):
		replyError(w, http.StatusTooManyRequests, errors.New("you send many files at once: try again when some are done"))
		return false
	}
	control := http.NewResponseController(w)
	control.SetReadDeadline(time.Now().Add(3 * time.Minute))
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, most))
	control.SetReadDeadline(time.Time{})
	var large *http.MaxBytesError
	switch {
	case errors.As(err, &large):
		replyError(w, http.StatusRequestEntityTooLarge, errors.New(tooLarge))
	case err != nil:
		replyError(w, http.StatusRequestTimeout, errors.New("the request didn't come whole: try again"))
	}
	r.Body = io.NopCloser(bytes.NewReader(data))
	return err == nil
}

// ---------------------------------------------------------------------------
// the routes

func (s *chatServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	config, _ := loadChatConfig()
	if app, is := chatAppHost(config, r.Host); is {
		s.apps.serve(w, r, config, app) // an app's address is not the chat's
		return
	}
	header := w.Header()
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Cross-Origin-Opener-Policy", "same-origin")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
	// The microphone and the screen are for Talk, on this page alone.
	header.Set("Permissions-Policy", "camera=(), microphone=(self), display-capture=(self), geolocation=()")
	if chatSecure(r) {
		header.Set("Strict-Transport-Security", "max-age=31536000")
	}
	if !chatHostKnown(r) {
		// Another name that points here could make a browser talk to it as
		// that name's page.
		http.Error(w, "this address isn't the chat's", http.StatusMisdirectedRequest)
		return
	}
	s.mux.ServeHTTP(w, r)
}

// chatHostKnown says the request names the chat's own address, or this
// machine.
func chatHostKnown(r *http.Request) bool {
	host := hostOnly(r.Host)
	config, _ := loadChatConfig()
	return chatLoopback(host) || strings.EqualFold(host, chatHost(config))
}

func (s *chatServer) routes() http.Handler {
	mux := http.NewServeMux()
	s.pageRoutes(mux)
	s.signinRoutes(mux)
	s.itemRoutes(mux)
	s.modelRoutes(mux)
	s.runRoutes(mux)
	s.talkRoutes(mux)
	s.frameRoutes(mux)
	s.readRoutes(mux)
	s.boxRoutes(mux)
	s.jobRoutes(mux)
	s.appRoutes(mux)
	s.keyRoutes(mux)
	s.doorRoutes(mux)
	s.deviceRoutes(mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		replyJSON(w, http.StatusOK, map[string]string{"version": version})
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		replyError(w, http.StatusNotFound, errors.New("the chat has nothing here: reload the page"))
	})
	return mux
}

// modelRoutes say what a person can choose, and what they used.
func (s *chatServer) modelRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/models", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		list, problem := chatModels(r.Context(), who.config)
		replyJSON(w, http.StatusOK, map[string]any{"models": list, "default": chatDefaultModel(who.config, list), "problem": problem})
	}))
	mux.HandleFunc("GET /api/use", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		replyJSON(w, http.StatusOK, chatOwnUse(who.config, who.person.ID, time.Now()))
	}))
	// The org's rules, and what they found of this person: all that IT sees
	// of it.
	mux.HandleFunc("GET /api/rules", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		type rule struct {
			Name string `json:"name"`
			Stop bool   `json:"stop"`
		}
		type seen struct {
			At   time.Time `json:"at"`
			What string    `json:"what"`
		}
		rules, found := []rule{}, []seen{}
		for _, one := range who.config.Rules {
			rules = append(rules, rule{one.Name, one.Stop})
		}
		for _, match := range chatMatchesFor(who.person.ID, time.Now()) {
			found = append(found, seen{match.At, match.Did + ": " + match.Rule})
		}
		replyJSON(w, http.StatusOK, map[string]any{"rules": rules, "seen": found})
	}))
}

// chatMyUse is what a person sees of their own use: the same as IT does.
type chatMyUse struct {
	USD    float64        `json:"usd"`
	Warn   float64        `json:"warn"`
	Stop   float64        `json:"stop"`
	Over   string         `json:"over,omitempty"`
	Calls  int            `json:"calls"`
	Tokens int64          `json:"tokens"`
	Models []chatModelUse `json:"models"`
	Days   []chatDayUse   `json:"days"`
	// Notices are what they were told of limits, each for its place in a chat.
	Notices []chatNotice `json:"notices"`
	// Built and InApps are the parts of USD for building apps, and for the AI
	// in them.
	Built  float64 `json:"built"`
	InApps float64 `json:"in_apps"`
}

func chatOwnUse(config chatConfig, person string, now time.Time) chatMyUse {
	var mine []chatUse
	for _, use := range chatUses(now) {
		if use.Person == person {
			mine = append(mine, use)
		}
	}
	use := chatMyUse{Notices: chatNoticesOf(person), Calls: len(mine), Models: chatModelUses(mine), Days: chatDayUses(mine)}
	for _, one := range mine {
		use.USD += one.USD
		use.Tokens += one.In + one.Out
		switch one.For {
		case chatForBuild:
			use.Built += one.USD
		case chatForApp:
			use.InApps += one.USD
		}
	}
	use.Warn, use.Stop = config.limitsOf(person)
	if err := chatMayCall(config, person, false, now); err != nil {
		use.Over = err.Error()
	}
	return use
}
