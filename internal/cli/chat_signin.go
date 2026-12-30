package cli

// Signing in to the chat (hi_chat.md), as in hi's apps: a one-time code by
// Slack or email, or the ticket in the Slack button's link.

import (
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

func chatMailStore() *mailSigninStore {
	return mailStoreAt(filepath.Join(chatDir(), "signins.json"))
}

func (s *chatServer) mailFlow() mailSigninFlow {
	flow := mailSigninFlow{
		store: chatMailStore(),
		what:  func() string { return "Chat" },
		link: func(token string) string {
			config, ok := loadChatConfig()
			if !ok {
				return ""
			}
			return chatURL(config) + "email?t=" + url.QueryEscape(token)
		},
		who: func(email string) (string, string) {
			config, ok := loadChatConfig()
			if !ok || !config.On {
				return "", ""
			}
			known := chatKnownByEmail(email)
			if !s.door.may(config, known) {
				return "", ""
			}
			return known.Email, firstNonEmpty(known.Name, known.Email)
		},
		done: func(w http.ResponseWriter, r *http.Request, entry mailSignin) (string, error) {
			known := chatKnownByEmail(entry.Email)
			if err := s.signIn(w, r, known); err != nil {
				return "", err
			}
			return "/", nil
		},
		slackTo: func(email, _ string) string { return chatKnownByEmail(email).Slack },
		log:     s.logf,
	}
	if chatSlackNow() != nil {
		flow.slack = chatTell
	}
	return flow
}

// signIn gives a browser a session as someone hi knows.
func (s *chatServer) signIn(w http.ResponseWriter, r *http.Request, known chatKnown) error {
	config, ok := loadChatConfig()
	if !ok || !config.On || !s.door.may(config, known) {
		return errors.New("you may not use Chat here; ask the IT team")
	}
	person, err := chatPersonFor(known.Email, known.Slack, known.Name)
	if err != nil {
		return err
	}
	// A browser has one session: what it had ends.
	if old, byHeader := chatToken(r); old != "" && !byHeader {
		chatEndSession(old)
	}
	token, err := chatNewSession(person.ID, "")
	if err != nil {
		return err
	}
	chatSetCookie(w, r, token, chatSigninLasts)
	_, err = changeChatPerson(person.ID, func(p *chatPerson) error { p.Seen = time.Now().UTC(); return nil })
	return err
}

func (s *chatServer) signinRoutes(mux *http.ServeMux) {
	fromPage := func(handle http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !fromChatPage(r) {
				replyError(w, http.StatusForbidden, errChatNotPage)
				return
			}
			handle(w, r)
		}
	}
	mux.HandleFunc("GET /api/email", func(w http.ResponseWriter, r *http.Request) { s.mailFlow().ways(w, r) })
	mux.HandleFunc("POST /api/email", fromPage(func(w http.ResponseWriter, r *http.Request) { s.mailFlow().start(w, r) }))
	mux.HandleFunc("POST /api/email/code", fromPage(func(w http.ResponseWriter, r *http.Request) { s.mailFlow().code(w, r) }))
	// An email's link is opened from an email: it only shows a button, and
	// the button's request comes from the page.
	mux.HandleFunc("GET /email", func(w http.ResponseWriter, r *http.Request) { s.mailFlow().confirm(w, r) })
	mux.HandleFunc("POST /email", fromPage(func(w http.ResponseWriter, r *http.Request) { s.mailFlow().confirm(w, r) }))

	// The Slack button's ticket: in the link's fragment, which no server
	// and no log sees, and spent by the page. Something that only opens
	// the link doesn't use it up.
	mux.HandleFunc("POST /api/ticket", fromPage(func(w http.ResponseWriter, r *http.Request) {
		var ask struct {
			Ticket string `json:"ticket"`
			// Accept is yes, as someone else than who is signed in here.
			Accept bool `json:"accept"`
		}
		if !chatRead(w, r, 4<<10, &ask) {
			return
		}
		// A link that someone else sent would sign its reader in as them.
		if who, ok := s.asker(r); ok && !ask.Accept {
			if slackID := chatTicketOf(ask.Ticket); slackID != "" && who.person.slackID() != slackID {
				replyJSON(w, http.StatusConflict, map[string]any{"error": "this link signs in someone else", "name": chatKnownBySlack(slackID).Name, "now": who.person.label()})
				return
			}
		}
		slackID, err := chatTakeTicket(ask.Ticket)
		if err == nil {
			err = s.signIn(w, r, chatKnownBySlack(slackID))
		}
		if err != nil {
			replyError(w, http.StatusForbidden, err)
			return
		}
		chatDone(w, nil)
	}))
	mux.HandleFunc("GET /api/me", func(w http.ResponseWriter, r *http.Request) {
		if !fromChatPage(r) {
			replyError(w, http.StatusForbidden, errChatNotPage)
			return
		}
		who, ok := s.asker(r)
		if !ok {
			replyJSON(w, http.StatusOK, map[string]any{"signed_in": false, "version": version})
			return
		}
		replyJSON(w, http.StatusOK, chatMe(who))
	})
	mux.HandleFunc("POST /api/signout", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		chatSetCookie(w, r, "", 0)
		chatDone(w, chatEndSession(who.token))
	}))
	mux.HandleFunc("POST /api/signout/others", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		chatDone(w, chatEndSessions(who.person.ID, who.token))
	}))
	// Everything of a person's, by themselves.
	mux.HandleFunc("POST /api/delete-all", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		var ask struct {
			Sure string `json:"sure"`
		}
		if !chatRead(w, r, 4<<10, &ask) {
			return
		}
		if !strings.EqualFold(strings.TrimSpace(ask.Sure), "delete my chats") {
			replyError(w, http.StatusBadRequest, errors.New(`type "delete my chats" to go on`))
			return
		}
		s.jobs.dropAll(who.person.ID)
		s.runs.dropAll(who.person.ID)
		s.boxes.dropAll(who.person.ID)
		if err := errors.Join(s.apps.dropAll(who.person.ID), chatDropKeys(who.person.ID), chatDoors().drop(who.person.ID, ""), chatDeleteAll(who.person.ID)); err != nil {
			replyError(w, http.StatusInternalServerError, err)
			return
		}
		go func() {
			if err := chatTell(who.person.slackID(), "Everything you had in Chat was deleted. If it wasn't you, tell your IT team."); err != nil {
				s.logf("telling someone that their chats are deleted: %v", err)
			}
		}()
		chatDone(w, nil)
	}))
}

// chatMine is what the page needs to know of who it is with.
type chatMine struct {
	SignedIn bool   `json:"signed_in"`
	Version  string `json:"version"`
	Person   string `json:"person"`
	Name     string `json:"name,omitempty"`
	Email    string `json:"email,omitempty"`
	NoCode   bool   `json:"no_code,omitempty"`
	// Apps says that they may have apps built.
	Apps bool `json:"apps,omitempty"`
	// Doors says that other programs have a key of theirs (door_chat.go).
	Doors bool `json:"doors,omitempty"`
	// Talk is the voice, when they may use it.
	Talk *talkKnown `json:"talk,omitempty"`
}

func chatMe(who chatAsker) chatMine {
	return chatMine{SignedIn: true, Version: version, Person: who.person.ID, Name: who.person.Name, Email: who.person.Email, NoCode: who.config.NoCode, Apps: who.config.mayHaveApps(who.person), Doors: len(chatDoors().of(who.person.ID)) > 0,
		Talk: talkKnownFor(who.person.slackID(), who.person.Email)}
}

func chatEndSession(token string) error {
	return changeChatSessions(func(file *chatSessionFile) error {
		if i := chatSessionIndex(file, token); i >= 0 {
			file.Sessions = append(file.Sessions[:i], file.Sessions[i+1:]...)
		}
		return nil
	})
}
