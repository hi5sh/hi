package cli

// Who is asking (hi_chat.md, Signing in, and the PIN). A session is a
// browser, or a computer with hi chat, that signed in as someone. It is
// open for twelve hours after the PIN: until then the server gives it the
// secret that the chat key in the browser is locked with. After that, or
// after Lock now, the secret is gone, and with it the way to that key.

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	chatSigninLasts = 14 * 24 * time.Hour // as an app's sign-in
	chatDeviceLasts = 90 * 24 * time.Hour // a computer with hi chat
	chatOpenLasts   = 12 * time.Hour
	chatTicketLasts = 15 * time.Minute
	// chatSessionTouch is how often a session in use writes that it is.
	chatSessionTouch = time.Hour
	chatCookie       = "hi_chat"
	// chatCookieSecure is the cookie over https: a name with __Host- can
	// only be set by this very address, so no app beside it under the
	// domain can put a session of its own here.
	chatCookieSecure = "__Host-hi_chat"
)

// chatSession is one entry of sessions.json; its token is kept as a hash.
type chatSession struct {
	Token  string    `json:"token"`
	Person string    `json:"person"`
	Made   time.Time `json:"made"`
	Ends   time.Time `json:"ends"`
	Used   time.Time `json:"used,omitzero"`
	// Device is the computer's name, for hi chat; "" is a browser.
	Device string `json:"device,omitempty"`
	// Open is until when the PIN counts, and Secret what the browser's
	// copy of the chat key is locked with, under the server's key.
	Open   time.Time `json:"open,omitzero"`
	Secret []byte    `json:"secret,omitempty"`
	// Part is the server's part for a PIN being chosen the first time.
	Part []byte `json:"part,omitempty"`
}

// chatTicket is the Slack button's: it signs in once.
type chatTicket struct {
	Token string    `json:"token"`
	Slack string    `json:"slack"`
	Ends  time.Time `json:"ends"`
}

type chatSessionFile struct {
	Sessions []chatSession `json:"sessions"`
	Tickets  []chatTicket  `json:"tickets,omitempty"`
}

func chatSessionsPath() string { return filepath.Join(chatDir(), "sessions.json") }

// changeChatSessions changes the sessions under their lock, without those
// that have ended.
func changeChatSessions(change func(*chatSessionFile) error) error {
	if err := os.MkdirAll(chatDir(), 0o700); err != nil {
		return err
	}
	unlock, err := lockFile(filepath.Join(chatDir(), ".sessions.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	var file chatSessionFile
	readJSONFile(chatSessionsPath(), &file)
	now := time.Now()
	file.Sessions = slices.DeleteFunc(file.Sessions, func(s chatSession) bool { return now.After(s.Ends) })
	file.Tickets = slices.DeleteFunc(file.Tickets, func(t chatTicket) bool { return now.After(t.Ends) })
	for i := range file.Sessions {
		if !file.Sessions[i].Open.IsZero() && now.After(file.Sessions[i].Open) {
			file.Sessions[i].Open, file.Sessions[i].Secret = time.Time{}, nil
		}
	}
	if err := change(&file); err != nil {
		return err
	}
	return writeJSONFile(chatSessionsPath(), file, 0o600)
}

func chatSessionIndex(file *chatSessionFile, token string) int {
	hash := []byte(mailHash("chat session", token))
	return slices.IndexFunc(file.Sessions, func(s chatSession) bool { return subtle.ConstantTimeCompare([]byte(s.Token), hash) == 1 })
}

// chatNewSession signs someone in, for a browser or a computer.
func chatNewSession(person, device string) (token string, err error) {
	token = randomToken(32)
	lasts := chatSigninLasts
	if device != "" {
		lasts = chatDeviceLasts
	}
	now := time.Now().UTC()
	return token, changeChatSessions(func(file *chatSessionFile) error {
		file.Sessions = append(file.Sessions, chatSession{Token: mailHash("chat session", token), Person: person, Made: now, Used: now, Ends: now.Add(lasts), Device: clipRunes(device, 60)})
		return nil
	})
}

// chatFindSession is the session a token belongs to. A session in use
// goes on: its end moves, once an hour at most.
func chatFindSession(token string) (chatSession, bool) {
	if token == "" {
		return chatSession{}, false
	}
	var file chatSessionFile
	readJSONFile(chatSessionsPath(), &file)
	i := chatSessionIndex(&file, token)
	now := time.Now().UTC()
	if i < 0 || now.After(file.Sessions[i].Ends) {
		return chatSession{}, false
	}
	session := file.Sessions[i]
	if !session.Open.IsZero() && now.After(session.Open) {
		session.Open, session.Secret = time.Time{}, nil
	}
	if now.Sub(session.Used) > chatSessionTouch {
		changeChatSession(token, func(s *chatSession) {
			lasts := chatSigninLasts
			if s.Device != "" {
				lasts = chatDeviceLasts
			}
			s.Used, s.Ends = now, now.Add(lasts)
		})
	}
	return session, true
}

func changeChatSession(token string, change func(*chatSession)) error {
	return changeChatSessions(func(file *chatSessionFile) error {
		i := chatSessionIndex(file, token)
		if i < 0 {
			return errors.New("this sign-in has ended")
		}
		change(&file.Sessions[i])
		return nil
	})
}

// chatOpenSession counts the PIN for twelve hours, and gives the secret
// that the browser locks its copy of the chat key with.
func chatOpenSession(token string) ([]byte, time.Time, error) {
	secret := randomBytes(chatKeySize)
	sealed, err := chatServerLock("session", secret, "open session")
	if err != nil {
		return nil, time.Time{}, err
	}
	until := time.Now().Add(chatOpenLasts).UTC()
	return secret, until, changeChatSession(token, func(s *chatSession) { s.Open, s.Secret, s.Part = until, sealed, nil })
}

// secret is the open session's, for the page that loads again.
func (s chatSession) secret() []byte {
	if s.Open.IsZero() || len(s.Secret) == 0 {
		return nil
	}
	secret, err := chatServerOpen("session", s.Secret, "open session")
	if err != nil {
		return nil
	}
	return secret
}

func (s chatSession) open() bool { return !s.Open.IsZero() }

// chatEndSessions signs a person out everywhere, but for the session with
// keep's token.
func chatEndSessions(person, keep string) error {
	return changeChatSessions(func(file *chatSessionFile) error {
		kept := chatSessionIndex(file, keep)
		var token string
		if keep != "" && kept >= 0 {
			token = file.Sessions[kept].Token
		}
		file.Sessions = slices.DeleteFunc(file.Sessions, func(s chatSession) bool { return s.Person == person && s.Token != token })
		return nil
	})
}

// chatNewTicket is a ticket for the Slack button: it says who opens the
// link, once, and asks the PIN still. A new one ends the person's others.
func chatNewTicket(slackID string) (string, error) {
	token := randomToken(24)
	return token, changeChatSessions(func(file *chatSessionFile) error {
		file.Tickets = slices.DeleteFunc(file.Tickets, func(t chatTicket) bool { return t.Slack == slackID })
		file.Tickets = append(file.Tickets, chatTicket{Token: mailHash("chat ticket", token), Slack: slackID, Ends: time.Now().Add(chatTicketLasts).UTC()})
		return nil
	})
}

// chatTicketOf is whose ticket it is, and doesn't spend it.
func chatTicketOf(token string) (slackID string) {
	hash := []byte(mailHash("chat ticket", token))
	changeChatSessions(func(file *chatSessionFile) error {
		for _, ticket := range file.Tickets {
			if token != "" && subtle.ConstantTimeCompare([]byte(ticket.Token), hash) == 1 {
				slackID = ticket.Slack
			}
		}
		return errChatGone // nothing to keep
	})
	return slackID
}

// chatTakeTicket spends a ticket: whose it was.
func chatTakeTicket(token string) (slackID string, err error) {
	hash := []byte(mailHash("chat ticket", token))
	err = changeChatSessions(func(file *chatSessionFile) error {
		i := slices.IndexFunc(file.Tickets, func(t chatTicket) bool { return subtle.ConstantTimeCompare([]byte(t.Token), hash) == 1 })
		if token == "" || i < 0 {
			return errors.New("this link from Slack has ended")
		}
		slackID = file.Tickets[i].Slack
		file.Tickets = slices.Delete(file.Tickets, i, i+1)
		return nil
	})
	return slackID, err
}

// ---------------------------------------------------------------------------
// the request's

// chatSecure says the browser came over https.
func chatSecure(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

func chatSetCookie(w http.ResponseWriter, r *http.Request, token string, lasts time.Duration) {
	cookie := &http.Cookie{Name: chatCookie, Value: token, Path: "/", MaxAge: int(lasts / time.Second), HttpOnly: true, SameSite: http.SameSiteStrictMode}
	if chatSecure(r) {
		cookie.Name, cookie.Secure = chatCookieSecure, true
	}
	if token == "" {
		cookie.MaxAge = -1
	}
	http.SetCookie(w, cookie)
}

// chatToken is the request's session: hi chat's in Authorization, a
// browser's in its cookie. byHeader says which: no other page can make a
// browser send the header.
func chatToken(r *http.Request) (token string, byHeader bool) {
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return strings.TrimSpace(token), true
	}
	name := chatCookie
	if chatSecure(r) {
		name = chatCookieSecure
	}
	cookie, err := r.Cookie(name)
	if err != nil {
		return "", false
	}
	return cookie.Value, false
}

// chatSameOrigin says a change comes from the chat's own page. An app
// beside it under the domain is the same site to a browser, so the cookie
// alone doesn't say it.
func chatSameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return r.Header.Get("Sec-Fetch-Site") == "same-origin"
	}
	parsed, err := url.Parse(origin)
	return err == nil && parsed.Host != "" && strings.EqualFold(parsed.Host, r.Host)
}
