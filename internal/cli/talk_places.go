package cli

// Where a talk happens: the dev page, whose workspace has a coder, and the
// chat, whose model answers. In both, tell is a message as the person would
// have typed it, sent by their own page.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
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

// talkTell and talkPage are done by the page, which has the session open.
func talkTell(to string) talkTool {
	return talkTool{Name: "tell", About: "Pass the person's request or answer on to " + to + ". It returns at once. hi tells you later what came of it.",
		Args: chatObject([]string{"text"}, map[string]any{
			"text":    chatText("The whole request, in the person's language, as they would have typed it, with what you see that makes it clear"),
			"picture": map[string]any{"type": "boolean", "description": "true to send a picture of the shared screen along, as it is now: when the words alone don't show what is meant"},
		})}
}

func talkPage(about string) talkTool {
	return talkTool{Name: "page", About: about + " Use it before you say a number, a name or an error that you saw in the picture.", Args: chatObject([]string{}, map[string]any{})}
}

func talkOrigin(same func(*http.Request) bool) websocket.Upgrader {
	return websocket.Upgrader{CheckOrigin: same, ReadBufferSize: 32 << 10, WriteBufferSize: 32 << 10, HandshakeTimeout: 10 * time.Second}
}

// ---------------------------------------------------------------------------
// the dev page

// devTalkKey pays a talk on the dev page: the app's own key. Tests replace
// it.
var devTalkKey = appOpenRouterKey

const talkDevAbout = `Where you are: the dev page of the app %q. The person tries the app in its preview, and an agent, called the coder, changes the app's code in a box of its own. tell gives the coder a message. If the coder is at work, the message waits until its turn ends.
hi tells you when the coder is done, and when it asks something. When it asks, tell the person the question and the choices, and give their answer with answer. news says how the coder stands now.
The picture you see is what the person shares of their screen. page brings the text of the app's preview.`

func (b *appBroker) devTalkRoutes(mux *http.ServeMux, builder func(http.ResponseWriter, *http.Request) (appPersonKey, bool), failure func(http.ResponseWriter, int, error)) {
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
		if !appDevWorkspaceID.MatchString(workspace) {
			failure(w, http.StatusBadRequest, errors.New("open a workspace first: the voice talks with its coder"))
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
		b.devTalk(r.Context(), conn, config, person, key, workspace, r.URL.Query().Get("language"))
	})
}

func (b *appBroker) devTalk(ctx context.Context, conn *websocket.Conn, config talkConfig, person appPersonKey, key, workspace, language string) {
	var at atomic.Value // the workspace that is open now
	at.Store(workspace)
	here := func() string { return at.Load().(string) }
	place := talkPlace{
		name: "app:" + b.team, person: person.User, label: person.Name, key: key,
		about: fmt.Sprintf(talkDevAbout, b.team),
		tools: []talkTool{
			talkTell("the coder"),
			{Name: "news", About: "How the coder stands now: whether it works, what it asks, and what it said last.", Args: chatObject([]string{}, map[string]any{}),
				Do: func(context.Context, json.RawMessage) (string, error) {
					view, err := b.devWatchChat(here())
					if err != nil {
						return "", err
					}
					return talkCoderText(view), nil
				}},
			{Name: "answer", About: "Answer the question the coder waits with. Only with the person's own answer.",
				Args: chatObject([]string{"option"}, map[string]any{"option": map[string]any{"type": "integer", "description": "The number of the choice, from 1"}}),
				Do: func(_ context.Context, args json.RawMessage) (string, error) {
					var ask struct{ Option int }
					if json.Unmarshal(args, &ask) != nil || ask.Option < 1 {
						return "", errors.New("give the number of the choice")
					}
					view, err := b.devWatchChat(here())
					if err != nil {
						return "", err
					}
					if view.Ask == nil {
						return "", errors.New("the coder asks nothing now")
					}
					if view.Ask.Multi {
						return "", errors.New("this question takes several choices: the person ticks them on the page")
					}
					if ask.Option > len(view.Ask.Options) {
						return "", fmt.Errorf("there are %d choices", len(view.Ask.Options))
					}
					return b.devWatchAnswer(here(), appDevWatchRequest{User: person.User, Name: person.Name, Answer: ask.Option, Label: view.Ask.Options[ask.Option-1].Label})
				}},
			{Name: "stop", About: "Stop what the coder does now. Only when the person asks for it.", Args: chatObject([]string{}, map[string]any{}),
				Do: func(context.Context, json.RawMessage) (string, error) {
					agent, _, err := devChatAgent(b.team, here())
					if err != nil {
						return "", err
					}
					if !agent.Running || agent.Status != "working" {
						return "", errors.New("the coder doesn't work now")
					}
					return "Stopped.", appDevHerdrDo(b.team, "agent", "send-keys", agent.Pane, "esc")
				}},
			talkPage("The text of the app's preview, exactly: its address, the words in view, what the person points at, and errors."),
		},
		may: func() error {
			now := loadTalkConfig()
			if app, err := loadApp(b.team); err != nil || !appBuilds(app, person.User) || !talkMay(now, person.User, "") {
				return errTalkOff
			}
			return talkOver(now, person.User, time.Now())
		},
		note: func(use talkUse) {
			if err := talkNote(use); err != nil {
				fmt.Fprintf(os.Stderr, "hi: counting a talk: %v\n", err)
			}
			// It is one of the app's model calls too.
			appRecordModelCall(b.team, modelCall{Who: "talk", Via: "openrouter", Model: use.Model, USD: use.USD, Key: "app", KFP: callKeyFingerprint(key)})
		},
		told: func(t *talk, message talkFromPage) {
			if message.T == "at" && appDevWorkspaceID.MatchString(message.Workspace) {
				at.Store(message.Workspace)
			}
		},
		watch: func(ctx context.Context, t *talk) { b.talkWatch(ctx, t, here) },
	}
	talkServe(ctx, conn, config, place, language, func(format string, args ...any) { fmt.Fprintf(os.Stderr, "hi: "+format+"\n", args...) })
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
		parts = append(parts, fmt.Sprintf("%d messages wait for it.", n))
	}
	return strings.Join(append(parts, talkCoderSaid(view)), "\n")
}

// ---------------------------------------------------------------------------
// the chat

const talkChatAbout = `Where you are: Chat, where people of an organization talk to models. A chat is open on the person's screen, with a model of its own that is much more able than you. It searches the web, reads files, runs code, writes pages, and has apps built. tell writes the person's message in that chat, and the model answers there.
Give every real question and every task to the chat with tell. Answer yourself only what is about the picture you see, what the chat has said already, and small talk.
hi tells you when the chat has answered. The whole answer is on the person's screen: say what matters of it in one to three sentences, and don't read it out. news says how the chat stands now.
The picture you see is what the person shares of their screen. page brings the text of the chat that is open, and of the app beside it.`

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
	place := talkPlace{
		name: talkPlaceChat, person: who.person.ID, label: who.person.label(), key: key, about: talkChatAbout,
		tools: []talkTool{
			talkTell("the chat"),
			{Name: "news", About: "How the chat stands now: whether it is answering, and its last answer.", Args: chatObject([]string{}, map[string]any{})},
			{Name: "stop", About: "Stop the answer that is being written. Only when the person asks for it.", Args: chatObject([]string{}, map[string]any{})},
			talkPage("The text of the chat and of the app beside it, exactly."),
		},
		may: func() error {
			now, ok := s.asker(r)
			if !ok || !talkMay(loadTalkConfig(), now.person.slackID(), now.person.Email) {
				return errTalkOff
			}
			return chatMayCall(now.config, now.person.ID, false, time.Now())
		},
		note: func(use talkUse) {
			if err := talkNote(use); err != nil {
				s.logf("counting a talk: %v", err)
			}
			config, _ := loadChatConfig()
			news, err := chatNote(config, chatUse{Person: use.Person, For: chatForTalk, Model: use.Model, USD: use.USD}, time.Now())
			if err != nil {
				s.logf("counting a talk: %v", err)
			}
			talksOpen.all.Go(func() { s.tellNews(news) }) // Slack may be slow
		},
	}
	talkServe(r.Context(), conn, config, place, r.URL.Query().Get("language"), s.logf)
}
