package cli

// Where a talk happens: the dev page, whose workspace has a coder, and the
// chat, whose model answers. In both, tell is a message as the person would
// have typed it, sent by their own page.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

// talkWatchEach is how often hi looks how the coder stands; tests shorten
// it.
var talkWatchEach = 3 * time.Second

// talkKnown is what a page shows of Talk: where the sound goes, and on what
// it costs. nil is no Talk for this person.
type talkKnown struct {
	Model string `json:"model"`
	To    string `json:"to"`
}

func talkKnownFor(slackID, email string) *talkKnown {
	config := loadTalkConfig()
	if !talkMay(config, slackID, email) {
		return nil
	}
	name, to := talkModelName(config.model())
	return &talkKnown{Model: name, To: to}
}

// talkPage is done by the page: the words that are on the screen.
func talkPage(about string) pageTool {
	return pageTool{Name: "page", Waits: 45 * time.Second, About: about + " Use it before you say a number, a name or an error that you saw in the picture.", Args: chatObject([]string{}, map[string]any{})}
}

// talkHand is done by the page too: the voice's hand in the app
// (helper/hands.js). A step waits for the ones before it, and one that opens
// another page for that page. talk.js begins none that could end later than
// Waits.
func talkHand(where string) pageTool {
	return pageTool{Name: "use", Waits: 70 * time.Second,
		About: "Use " + where + " yourself, with a mouse and a keyboard of your own: to try something, test it, fill it in, search, or show how it works. One step in each call. What comes back says what changed on the page and what went wrong. It reaches only the app, and nothing on the page around it.",
		Args: chatObject([]string{"do"}, map[string]any{
			"do": toolChoice("click, double_click, right_click, hover: on a part. type: words into a field, in place of what is there, or one of a list's choices. press: a key. drag: a part to another place. scroll: the page. go: to an address in the app. wait: until the words in text are on the page",
				"click", "double_click", "right_click", "hover", "type", "press", "drag", "scroll", "go", "wait"),
			"on":   chatText("Which part: its number, as p7, from page or from the last step, or else the words on it as they are written there. type and press without it go on where the cursor is"),
			"text": chatText("type: the words. press: a key, as Enter, Tab, Escape, ArrowDown or Control+A. go: an address, as /orders, or back, or reload. wait: the words to wait for. click: ok, to answer yes when the browser asked something in a box"),
			"to":   chatText("drag: the part to drop it on, or a way and how far, as right 120. scroll: up, down, top or bottom"),
			"at":   chatText("Only on a map, a drawing or a slider: where in the part, as 25%,60% from its left and its top"),
		})}
}

func talkOrigin(same func(*http.Request) bool) websocket.Upgrader {
	return websocket.Upgrader{CheckOrigin: same, ReadBufferSize: 32 << 10, WriteBufferSize: 32 << 10, HandshakeTimeout: 10 * time.Second}
}

// ---------------------------------------------------------------------------
// the dev page

// devTalkKey pays a talk on the dev page: the app's own key. Tests replace
// it.
var devTalkKey = appOpenRouterKey

const talkDevAbout = `Where you are: the dev page of the app %q. The person tries the app in its preview, and an agent, called the coder, changes the app's code in a workspace of its own. There can be several workspaces, each with its coder, and one of them is open on the screen. tell gives a coder a message. If the coder is at work, the message waits until its turn ends.
What is written down to do is a task. What the coders made goes on the preview, and from there it is published to production: for both, hi's page asks the person first.
hi tells you when the coder of the open workspace is done, and when it asks something. When it asks, tell the person the question and the choices, and give their answer with answer. news says how a coder stands now, and look shows everything else.
Who may open the app, and who works on it, look tells with sign_in and users, and ask_for changes: hi's page shows the person what changes, and asks them. Keys, limits and other settings of the page you can't change.
The app's preview you can read with page and use yourself with use. It shows one workspace's work, or dev, which is what everyone added: page says which. Before you try what a coder just made, see that the preview shows its workspace, and if not, switch it with change.
The picture you see is what the person shares of their screen.`

func (b *appBroker) devTalkRoutes(mux *http.ServeMux, builder func(http.ResponseWriter, *http.Request) (appPersonKey, bool), failure func(http.ResponseWriter, int, error), page func() http.Handler) {
	mux.HandleFunc("GET "+appDevPagePrefix+"api/talk", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		config := loadTalkConfig()
		if !talkMay(config, person.User, "") {
			failure(w, http.StatusConflict, errTalkOff)
			return
		}
		workspace := r.URL.Query().Get("workspace")
		if workspace != "" && !appDevWorkspaceID.MatchString(workspace) { // "" when no work is open
			failure(w, http.StatusBadRequest, fmt.Errorf("%q isn't a workspace", workspace))
			return
		}
		key, err := devTalkKey(b.team)
		if err != nil || key == "" {
			failure(w, http.StatusBadRequest, errors.New("the app has no OpenRouter key, which Talk is paid with: an owner or an admin gives it one"))
			return
		}
		up := talkOrigin(func(r *http.Request) bool { return appDevSameOrigin(b.team, r) })
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		b.devTalk(r.Context(), conn, config, person, key, page(), r.URL.Query())
	})
}

func (b *appBroker) devTalk(ctx context.Context, conn *websocket.Conn, config talkConfig, person appPersonKey, key string, page http.Handler, asked url.Values) {
	var at atomic.Value // the workspace that is open now
	at.Store(asked.Get("workspace"))
	here := func() string { return at.Load().(string) }
	place := talkPlace{
		name: "app:" + b.team, person: person.User, label: person.Name, key: key,
		about: fmt.Sprintf(talkDevAbout, b.team), language: asked.Get("language"), zone: asked.Get("zone"),
		tools: func(t *talk) []pageTool {
			tools := &devTools{b: b, routes: page, person: person, by: "By voice: ", here: here, page: t.onPage, changed: t.changed}
			return append(tools.tools(), talkPage("The text of the app's preview, exactly: its address, the words in view, the parts that can be used with their numbers, and what the person points at."), talkHand("the app in its preview"), talkPressTool())
		},
		may: func() error {
			now := loadTalkConfig()
			if app, err := loadApp(b.team); err != nil || !appBuilds(app, person.User) || !talkMay(now, person.User, "") {
				return errTalkOff
			}
			return talkOver(now, person.User, time.Now())
		},
		clean: redactQText,
		note: func(use talkUse) {
			if err := talkNote(use); err != nil {
				fmt.Fprintf(os.Stderr, "hi: counting a talk: %v\n", err)
			}
			// It is one of the app's model calls too.
			appRecordModelCall(b.team, modelCall{Who: "talk", Via: "openrouter", Model: use.Model, USD: use.USD, Key: "app", KFP: callKeyFingerprint(key)})
		},
		told: func(t *talk, message talkFromPage) {
			if message.T == "at" && (message.Here == "" || appDevWorkspaceID.MatchString(message.Here)) {
				at.Store(message.Here)
			}
		},
		watch: func(ctx context.Context, t *talk) { b.talkWatch(ctx, t, here) },
	}
	talkServe(ctx, conn, config, place, func(format string, args ...any) { fmt.Fprintf(os.Stderr, "hi: "+format+"\n", args...) })
}

// talkWatch looks how the coder stands, and tells when it is done or asks.
func (b *appBroker) talkWatch(ctx context.Context, t *talk, here func() string) {
	of, worked, asked := "", false, ""
	for tick := time.NewTicker(talkWatchEach); ; {
		if workspace := here(); workspace != "" {
			view, err := b.devWatchChat(workspace)
			if err == nil {
				if workspace != of { // another workspace: what it did before is no news
					of, worked, asked = workspace, false, talkAskText(view.Ask)
				}
				works, ask := view.Agent.Running && view.Agent.Status == "working", talkAskText(view.Ask)
				switch {
				case ask != "" && ask != asked:
					t.later(func() { t.hear("The coder asks the person something. " + ask) })
				case worked && !works && ask == "" && !view.Agent.Running:
					t.later(func() { t.hear("The coder has ended: no agent runs in this work now.") })
				case worked && !works && ask == "":
					t.later(func() { t.hear("The coder is done with its turn. " + talkCoderSaid(view)) })
				}
				worked, asked = works, ask
				t.later(func() { t.working = works })
			}
		}
		select {
		case <-ctx.Done():
			tick.Stop()
			return
		case <-tick.C:
		}
	}
}

func talkAskText(ask *appDevAsk) string {
	if ask == nil || len(ask.Options) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Its question: «%s» The choices:", clipRunes(firstNonEmpty(ask.Question, strings.Join(ask.Text, " ")), 800))
	for i, option := range ask.Options {
		label, about := firstNonEmpty(option.Title, option.Label), firstNonEmpty(option.About, option.Detail)
		fmt.Fprintf(&b, " %d. «%s»", i+1, clipRunes(strings.TrimSpace(label+" "+about), 200))
	}
	return b.String()
}

// talkCoderSaid is the coder's last words.
func talkCoderSaid(view appDevChatView) string {
	for i := len(view.Entries) - 1; i >= 0; i-- {
		if entry := view.Entries[i]; entry.T == "text" && strings.TrimSpace(entry.Text) != "" {
			return "Its last words: «" + clipRunes(strings.TrimSpace(entry.Text), 1800) + "»"
		}
	}
	return "It said nothing."
}

func talkCoderText(view appDevChatView) string {
	if !view.Agent.Running {
		return "No agent runs in this work. The person can start one on the page."
	}
	var parts []string
	switch ask := talkAskText(view.Ask); {
	case ask != "":
		parts = append(parts, "The coder waits for an answer. "+ask)
	case view.Agent.Status == "blocked":
		parts = append(parts, "The coder waits for the person: "+firstNonEmpty(view.Agent.Waiting, "the page shows for what")+".")
	case view.Agent.Status == "working":
		since := ""
		if !view.Agent.Since.IsZero() {
			since = ", since " + time.Since(view.Agent.Since).Round(time.Second).String()
		}
		parts = append(parts, "The coder is at work"+since+". "+view.Activity)
	default:
		parts = append(parts, "The coder waits for the next request.")
	}
	if n := len(view.Queue); n > 0 {
		parts = append(parts, map[bool]string{true: "One more message waits for it.", false: fmt.Sprintf("%d messages wait for it.", n)}[n == 1])
	}
	return strings.Join(append(parts, talkCoderSaid(view)), "\n")
}

// ---------------------------------------------------------------------------
// the chat

const talkChatAbout = `Where you are: Chat, where people of an organization talk to models. A chat is open on the person's screen, with a model of its own that is much more able than you. It searches the web, reads files, runs code, writes pages, and has apps built by a coder. tell writes the person's message in that chat, and the model answers there.
Give every real question and every task to the chat with tell, or to a new chat with start when it is about something else. Answer yourself only what is about the picture you see, what the chat has said already, what look brings, the app beside the chat, and small talk.
There are more chats, in projects or on their own, jobs that a model does by itself, and apps. look shows them, and open goes to one.
hi tells you when the chat has answered. The whole answer is on the person's screen: say what matters of it in one to three sentences, and don't read it out. news says how the open chat stands now.
The app beside the chat you can read with page and use yourself with use. The chat's model can't press or type anything in it.
An app can use AI models itself, all that OpenRouter has: read words aloud in any language, make pictures, answer. When the person wants that, it is about the app and not about you: pass it on with tell.
The picture you see is what the person shares of their screen. page also brings the text of the open chat, while they share it.`

func (s *chatServer) talkRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/talk", func(w http.ResponseWriter, r *http.Request) {
		// A page can't put a header on a WebSocket, so whose page it is
		// comes in the address.
		r.Header.Set("Hi-Chat-Person", r.URL.Query().Get("person"))
		s.signedIn(s.startTalk)(w, r)
	})
}

func (s *chatServer) startTalk(w http.ResponseWriter, r *http.Request, who chatAsker) {
	config := loadTalkConfig()
	if !talkMay(config, who.person.slackID(), who.person.Email) {
		replyError(w, http.StatusForbidden, errTalkOff)
		return
	}
	key, err := chatOpenRouterKey(who.config)
	if err != nil {
		replyError(w, http.StatusBadRequest, err)
		return
	}
	up := talkOrigin(chatSameOrigin)
	conn, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	// The access is looked at again while it lasts: someone who lost it is
	// out within the minute.
	var at atomic.Value // the chat that is open now
	at.Store(clipRunes(r.URL.Query().Get("chat"), 60))
	place := talkPlace{
		name: talkPlaceChat, person: who.person.ID, label: who.person.label(), key: key, about: talkChatAbout,
		language: r.URL.Query().Get("language"), zone: talkZone(r.URL.Query().Get("zone")).String(),
		tools: func(t *talk) []pageTool {
			tools := newChatTools(s, who.person.ID)
			tools.here, tools.page, tools.changed = func() string { return at.Load().(string) }, t.onPage, t.changed
			tools.zone = talkZone(r.URL.Query().Get("zone")).String()
			return append(tools.tools(), talkPage("The text of the app beside the chat, exactly: the words in view, and the parts that can be used with their numbers. And of the chat, while the person shows their screen."), talkHand("the app beside the chat"), talkPressTool())
		},
		told: func(t *talk, message talkFromPage) {
			if message.T == "at" {
				at.Store(clipRunes(message.Here, 60))
			}
		},
		may: func() error {
			now, ok := s.asker(r)
			if !ok || !talkMay(loadTalkConfig(), now.person.slackID(), now.person.Email) {
				return errTalkOff
			}
			return chatMayCall(now.config, now.person.ID, false, time.Now())
		},
		clean: func(text string) string {
			config, _ := loadChatConfig()
			return chatCleaned(config, text)
		},
		note: func(use talkUse) {
			if err := talkNote(use); err != nil {
				s.logf("counting a talk: %v", err)
			}
			config, _ := loadChatConfig()
			news, err := chatNote(config, chatUse{Person: use.Person, For: chatForTalk, Model: use.Model, USD: use.USD, Chat: at.Load().(string)}, time.Now())
			if err != nil {
				s.logf("counting a talk: %v", err)
			}
			talksOpen.all.Go(func() { s.tellNews(news) }) // Slack may be slow
		},
	}
	talkServe(r.Context(), conn, config, place, s.logf)
}
