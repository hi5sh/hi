package cli

// Signing in to the chat, and the PIN's routes (hi_chat.md). The login
// says who someone is: hi's own, by email or Slack, or the ticket in the
// Slack button's link. The PIN then opens their chats.

import (
	"errors"
	"fmt"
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
	// A page that was open keeps the chat key by itself; for its inbox it
	// needs the other half of the person's pair, locked as it is.
	mux.HandleFunc("GET /api/pair", s.opened(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		replyJSON(w, http.StatusOK, map[string]any{"public": who.person.Lock.Public, "private": who.person.Lock.Private})
	}))
	mux.HandleFunc("POST /api/signout", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		chatSetCookie(w, r, "", 0)
		chatDone(w, chatEndSession(who.token))
	}))
	mux.HandleFunc("POST /api/signout/others", s.opened(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		chatDone(w, chatEndSessions(who.person.ID, who.token))
	}))
}

// chatMine is what the page needs to know of who it is with.
type chatMine struct {
	SignedIn bool      `json:"signed_in"`
	Version  string    `json:"version"`
	Person   string    `json:"person"`
	Name     string    `json:"name,omitempty"`
	Email    string    `json:"email,omitempty"`
	SetUp    bool      `json:"set_up"`
	Open     bool      `json:"open"`
	Until    time.Time `json:"until,omitzero"`
	// Secret opens the browser's own copy of the chat key while the
	// session is open.
	Secret []byte    `json:"secret,omitempty"`
	Salt   []byte    `json:"salt,omitempty"`
	KDF    *chatKDF  `json:"kdf,omitempty"`
	Wait   time.Time `json:"wait,omitzero"`
	// Recovery says there is a recovery key.
	Recovery bool `json:"recovery"`
	NoCode   bool `json:"no_code,omitempty"`
}

func chatMe(who chatAsker) chatMine {
	me := chatMine{SignedIn: true, Version: version, Person: who.person.ID, Name: who.person.Name, Email: who.person.Email, NoCode: who.config.NoCode}
	if lock := who.person.Lock; lock != nil {
		me.SetUp, me.Salt, me.KDF, me.Recovery = true, lock.Salt, &lock.KDF, len(lock.Recovery) > 0
		if time.Now().Before(who.person.Wait) {
			me.Wait = who.person.Wait
		}
		if who.session.open() {
			if secret := who.session.secret(); secret != nil {
				me.Open, me.Until, me.Secret = true, who.session.Open, secret
			}
		}
	}
	return me
}

func chatEndSession(token string) error {
	return changeChatSessions(func(file *chatSessionFile) error {
		if i := chatSessionIndex(file, token); i >= 0 {
			file.Sessions = append(file.Sessions[:i], file.Sessions[i+1:]...)
		}
		return nil
	})
}

// ---------------------------------------------------------------------------
// the PIN

// chatNewPIN is what the page sends when a PIN is chosen: nothing in it
// opens a chat, or is the PIN.
type chatNewPIN struct {
	// Auth proves the new PIN later, and Key is the chat key locked
	// under it.
	Auth []byte `json:"auth"`
	Key  []byte `json:"key"`
	// Old or RecoveryAuth prove who chooses it, when there was one.
	Old          []byte `json:"old,omitempty"`
	RecoveryAuth []byte `json:"recovery_auth,omitempty"`
	// The first time also: the recovery key's, and the key pair.
	KeyByRecovery []byte `json:"key_by_recovery,omitempty"`
	Public        []byte `json:"public,omitempty"`
	Private       []byte `json:"private,omitempty"`
}

const (
	chatSaltSize = 16
	// chatLockedKey is a locked chat key's size: version, nonce, key, tag.
	chatLockedKey = 1 + 12 + chatKeySize + 16
)

func (n chatNewPIN) check(first bool) error {
	bad := errors.New("the page sent a PIN's lock that isn't one; reload it")
	if len(n.Auth) != chatKeySize || len(n.Key) != chatLockedKey || n.Key[0] != chatBoxVersion {
		return bad
	}
	if !first {
		return nil
	}
	if len(n.RecoveryAuth) != chatKeySize || len(n.KeyByRecovery) != chatLockedKey || len(n.Private) < 60 || len(n.Private) > 1000 || n.Private[0] != chatBoxVersion {
		return bad
	}
	if _, err := chatSealTo(n.Public, []byte("a try"), nil); err != nil {
		return bad
	}
	return nil
}

// openAnswer is what a right PIN brings: the server's part, and the
// locked keys.
func (s *chatServer) openAnswer(w http.ResponseWriter, who chatAsker, person chatPerson) {
	part, err := chatPart(person)
	if err != nil {
		replyError(w, http.StatusInternalServerError, err)
		return
	}
	secret, until, err := chatOpenSession(who.token)
	if err != nil {
		replyError(w, http.StatusInternalServerError, err)
		return
	}
	replyJSON(w, http.StatusOK, map[string]any{"part": part, "key": person.Lock.Key, "public": person.Lock.Public, "private": person.Lock.Private, "secret": secret, "until": until})
}

// pinFailed answers a wrong PIN, and tells the person when it began a
// wait: it may not have been them.
func (s *chatServer) pinFailed(w http.ResponseWriter, person chatPerson, waits bool, err error) {
	if waits {
		text := fmt.Sprintf("Someone typed %d wrong PINs for your chats in Chat. The next try is possible in %s. If it wasn't you, tell your IT team: someone is signed in as you.", chatPINTries, chatDuration(time.Until(person.Wait)))
		go func() {
			if err := chatTell(person.slackID(), text); err != nil {
				s.logf("telling someone about wrong PINs: %v", err)
			}
		}()
	}
	answer := map[string]any{"error": err.Error()}
	var wait chatWaitError
	var wrong chatWrongPINError
	switch {
	case errors.As(err, &wait):
		answer["wait"] = wait.until
		replyJSON(w, http.StatusTooManyRequests, answer)
	case errors.As(err, &wrong):
		answer["left"] = wrong.left
		replyJSON(w, http.StatusForbidden, answer)
	default:
		replyJSON(w, http.StatusBadRequest, answer)
	}
}

func (s *chatServer) pinRoutes(mux *http.ServeMux) {
	// A PIN is about to be chosen: a new salt, and a new server's part,
	// which count once the page sends the lock made with them.
	mux.HandleFunc("POST /api/pin/new", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		salt, part := randomBytes(chatSaltSize), randomBytes(chatKeySize)
		sealed, err := chatServerLock("part", append(append([]byte{}, salt...), part...), "new "+who.person.ID)
		if err == nil {
			err = changeChatSession(who.token, func(session *chatSession) { session.Part = sealed })
		}
		if err != nil {
			replyError(w, http.StatusInternalServerError, err)
			return
		}
		replyJSON(w, http.StatusOK, map[string]any{"salt": salt, "part": part, "kdf": chatKDFNow})
	}))
	mux.HandleFunc("POST /api/pin", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		var ask chatNewPIN
		if !chatRead(w, r, 16<<10, &ask) {
			return
		}
		first := who.person.Lock == nil
		if err := ask.check(first); err != nil {
			replyError(w, http.StatusBadRequest, err)
			return
		}
		started, err := chatServerOpen("part", who.session.Part, "new "+who.person.ID)
		if err != nil || len(started) != chatSaltSize+chatKeySize {
			replyError(w, http.StatusConflict, errors.New("this took too long; choose the PIN again"))
			return
		}
		if !first {
			if len(ask.RecoveryAuth) > 0 {
				if err := chatTryRecovery(who.person, ask.RecoveryAuth); err != nil {
					replyError(w, http.StatusForbidden, err)
					return
				}
			} else if person, waits, err := chatTryPIN(who.person.ID, ask.Old, time.Now()); err != nil {
				s.pinFailed(w, person, waits, err)
				return
			}
		}
		part, err := chatServerLock("part", started[chatSaltSize:], who.person.ID)
		if err != nil {
			replyError(w, http.StatusInternalServerError, err)
			return
		}
		verifier, err := chatVerifier(who.person.ID, "pin", ask.Auth)
		if err != nil {
			replyError(w, http.StatusInternalServerError, err)
			return
		}
		var recovery []byte
		if first {
			if recovery, err = chatVerifier(who.person.ID, "recovery", ask.RecoveryAuth); err != nil {
				replyError(w, http.StatusInternalServerError, err)
				return
			}
		}
		now := time.Now().UTC()
		person, err := changeChatPerson(who.person.ID, func(p *chatPerson) error {
			if first != (p.Lock == nil) {
				return errors.New("the PIN was chosen somewhere else meanwhile; reload the page")
			}
			lock := &chatPersonLock{Set: now, Recovery: recovery, RecoverySet: now, KeyByRecovery: ask.KeyByRecovery, Public: ask.Public, Private: ask.Private}
			if !first {
				kept := *p.Lock
				lock = &kept
			}
			lock.Salt, lock.KDF, lock.Part, lock.Verifier, lock.Key, lock.PINSet = started[:chatSaltSize], chatKDFNow, part, verifier, ask.Key, now
			p.Lock, p.Tries, p.Waits, p.Wait = lock, 0, 0, time.Time{}
			return nil
		})
		if err != nil {
			replyError(w, http.StatusConflict, err)
			return
		}
		if !first {
			// Whoever had the old PIN has no open session left.
			if err := chatEndSessions(person.ID, who.token); err != nil {
				s.logf("ending the other sessions after a new PIN: %v", err)
			}
			go func() {
				chatTell(person.slackID(), "The PIN of your chats in Chat was changed. If it wasn't you, tell your IT team. Your other browsers ask for the new one; keys you made for programs go on until you delete them.")
			}()
		}
		s.openAnswer(w, who, person)
	}))
	mux.HandleFunc("POST /api/open", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		var ask struct {
			Auth []byte `json:"auth"`
		}
		if !chatRead(w, r, 4<<10, &ask) {
			return
		}
		person, waits, err := chatTryPIN(who.person.ID, ask.Auth, time.Now())
		if err != nil {
			s.pinFailed(w, person, waits, err)
			return
		}
		s.openAnswer(w, who, person)
	}))
	// Lock now: the server forgets what the browser's copy of the key is
	// locked with.
	mux.HandleFunc("POST /api/lock", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		chatDone(w, changeChatSession(who.token, func(session *chatSession) { session.Open, session.Secret = time.Time{}, nil }))
	}))
	// The recovery key opens the chat key; a new PIN comes next, with the
	// same proof.
	mux.HandleFunc("POST /api/recover", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		var ask struct {
			Auth []byte `json:"auth"`
		}
		if !chatRead(w, r, 4<<10, &ask) {
			return
		}
		if err := chatTryRecovery(who.person, ask.Auth); err != nil {
			replyError(w, http.StatusForbidden, err)
			return
		}
		replyJSON(w, http.StatusOK, map[string]any{"key": who.person.Lock.KeyByRecovery})
	}))
	// A new recovery key, with the PIN typed again: an open page left on a
	// desk isn't enough.
	mux.HandleFunc("POST /api/recovery", s.opened(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		var ask struct {
			Auth          []byte `json:"auth"`
			RecoveryAuth  []byte `json:"recovery_auth"`
			KeyByRecovery []byte `json:"key_by_recovery"`
		}
		if !chatRead(w, r, 16<<10, &ask) {
			return
		}
		if len(ask.RecoveryAuth) != chatKeySize || len(ask.KeyByRecovery) != chatLockedKey || ask.KeyByRecovery[0] != chatBoxVersion {
			replyError(w, http.StatusBadRequest, errors.New("the page sent a recovery key that isn't one; reload it"))
			return
		}
		if person, waits, err := chatTryPIN(who.person.ID, ask.Auth, time.Now()); err != nil {
			s.pinFailed(w, person, waits, err)
			return
		}
		verifier, err := chatVerifier(who.person.ID, "recovery", ask.RecoveryAuth)
		if err != nil {
			replyError(w, http.StatusInternalServerError, err)
			return
		}
		_, err = changeChatPerson(who.person.ID, func(p *chatPerson) error {
			p.Lock.Recovery, p.Lock.KeyByRecovery, p.Lock.RecoverySet = verifier, ask.KeyByRecovery, time.Now().UTC()
			return nil
		})
		chatDone(w, err)
	}))
	// PIN and recovery key both lost: nobody can open these chats. The
	// person deletes them, and starts again.
	mux.HandleFunc("POST /api/start-over", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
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
		if err := chatStartOver(who.person.ID); err != nil {
			replyError(w, http.StatusInternalServerError, err)
			return
		}
		s.jobs.dropAll(who.person.ID)
		chatDropKeys(who.person.ID)
		chatEndSessions(who.person.ID, who.token)
		go chatTell(who.person.slackID(), "Your chats in Chat were deleted, to start again with a new PIN. If it wasn't you, tell your IT team.")
		chatDone(w, nil)
	}))
}
