package cli

// The server's Slack app is the bot of every app on it that has
// "slack": "server" (hi_slack_one_app.md). Slack gives each event to only
// one Socket Mode connection, so the server holds the one connection and
// hands each app the events of its two channels, `/hi <app> …`, and the
// buttons in its channels. Each app's lead gets them through its proxy
// (box_slack_shared.go), from a socket the server keeps in the app's keys:
// one JSON frame a line, as Slack's websocket sends them, and the lead's
// acks back.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/socketmode"
)

// slackAckWait is how long the server waits for a lead's ack to a slash
// command or a button before it acks alone: Slack wants one in 3 seconds.
const slackAckWait = 2500 * time.Millisecond

// slackDownNoticeEvery is how often a channel hears that its lead isn't
// running.
const slackDownNoticeEvery = time.Hour

// slackRouter is the bridge's apps: their channels and their sockets.
type slackRouter struct {
	bridge *slackBridge

	mu       sync.Mutex
	hubs     map[string]*slackAppHub // by app
	channels map[string]string       // channel ID → app
	noticed  map[string]time.Time    // channel ID → when it last heard its lead is down
	// events are each app's events on their way to its lead, in the order
	// Slack sent them: a message comes before its edit (a link's preview),
	// which the lead takes for another message under the same ID if it
	// comes first.
	events map[string]chan func()
	// feed is the server's ops feed, every app's ops channel at once
	// (app_ops_feed.go): its events go by thread, to feedApps' leads.
	feed     string
	feedApps []string
}

// slackAppHub is one app's socket and the leads' connections to it.
type slackAppHub struct {
	app      string
	listener net.Listener

	mu    sync.Mutex
	conns []*slackAppConn
	acks  map[string]chan json.RawMessage // envelope ID → the lead's ack
}

type slackAppConn struct {
	conn net.Conn
	mu   sync.Mutex
}

func (c *slackAppConn) send(frame []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err := c.conn.Write(append(frame, '\n'))
	return err
}

func newSlackRouter(bridge *slackBridge) *slackRouter {
	return &slackRouter{bridge: bridge, hubs: map[string]*slackAppHub{}, channels: map[string]string{}, noticed: map[string]time.Time{}}
}

// slackSharedApps are the machine's apps on the server's Slack app, with
// their channels.
func slackSharedApps() map[string][]string {
	apps := map[string][]string{}
	for _, name := range adminAppNames() {
		if config, err := loadTeam(name); err == nil && appUsesServerSlack(config) {
			apps[name] = config.appChannels()
		}
	}
	return apps
}

// refresh opens a socket for each app that came onto the server's bot,
// closes those of apps that left it, and maps their channels.
func (r *slackRouter) refresh() {
	apps := slackSharedApps()
	feed := ""
	if r.bridge != nil {
		feed = r.bridge.opsFeed()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.channels = map[string]string{}
	r.feed, r.feedApps = feed, nil
	for app, channels := range apps {
		for _, channel := range channels {
			if channel == feed {
				r.feedApps = append(r.feedApps, app)
				continue
			}
			// The one channel only: with app itself changed, the app's
			// other channels went to the other app too, and it got no
			// socket of its own.
			owner := app
			if other, taken := r.channels[channel]; taken {
				owner = min(other, app)
				fmt.Fprintf(r.bridge.server.log, "slack: %s is the channel of %s and %s; it goes to %s\n", channel, other, app, owner)
			}
			r.channels[channel] = owner
		}
		if _, open := r.hubs[app]; !open {
			hub, err := openSlackAppHub(app, r.bridge.server.log)
			if err != nil {
				fmt.Fprintf(r.bridge.server.log, "slack: the socket for %s: %v\n", app, err)
				continue
			}
			r.hubs[app] = hub
		}
	}
	for app, hub := range r.hubs {
		if _, still := apps[app]; !still {
			hub.close()
			delete(r.hubs, app)
		}
	}
	// The channels apps record without taking part (slack_ingest.go).
	if r.bridge.ingest != nil {
		go r.bridge.ingest.sync(slackIngestSubs(feed))
	}
}

// close ends every app's socket.
func (r *slackRouter) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for app, hub := range r.hubs {
		hub.close()
		delete(r.hubs, app)
	}
	for app, queue := range r.events {
		close(queue)
		delete(r.events, app)
	}
}

// appSlackSocketPath is the server's socket for an app, in its keys, which
// only its lead's proxy mounts.
func appSlackSocketPath(app string) string { return filepath.Join(appKeysDir(app), boxSlackSocket) }

func openSlackAppHub(app string, log interface{ Write([]byte) (int, error) }) (*slackAppHub, error) {
	path := appSlackSocketPath(app)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	os.Remove(path)
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	os.Chmod(path, 0o600)
	hub := &slackAppHub{app: app, listener: listener, acks: map[string]chan json.RawMessage{}}
	go hub.accept(log)
	return hub, nil
}

func (h *slackAppHub) accept(log interface{ Write([]byte) (int, error) }) {
	for {
		conn, err := h.listener.Accept()
		if err != nil {
			return
		}
		c := &slackAppConn{conn: conn}
		hello, _ := json.Marshal(map[string]any{"type": "hello", "num_connections": 1,
			"debug_info":      map[string]any{"host": "hi-server", "approximate_connection_time": 3600},
			"connection_info": map[string]any{"app_id": "hi"}})
		if c.send(hello) != nil {
			conn.Close()
			continue
		}
		h.mu.Lock()
		h.conns = append(h.conns, c)
		h.mu.Unlock()
		fmt.Fprintf(log, "slack: %s's lead connected\n", h.app)
		go h.read(c)
	}
}

// read takes a lead's acks until it hangs up.
func (h *slackAppHub) read(c *slackAppConn) {
	defer h.drop(c)
	lines := bufio.NewScanner(c.conn)
	lines.Buffer(make([]byte, 64*1024), 4<<20)
	for lines.Scan() {
		var ack struct {
			EnvelopeID string          `json:"envelope_id"`
			Payload    json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(lines.Bytes(), &ack) != nil || ack.EnvelopeID == "" {
			continue
		}
		h.mu.Lock()
		waiting := h.acks[ack.EnvelopeID]
		delete(h.acks, ack.EnvelopeID)
		h.mu.Unlock()
		if waiting != nil {
			waiting <- ack.Payload
		}
	}
}

func (h *slackAppHub) drop(c *slackAppConn) {
	c.conn.Close()
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, each := range h.conns {
		if each == c {
			h.conns = append(h.conns[:i], h.conns[i+1:]...)
			break
		}
	}
}

func (h *slackAppHub) close() {
	h.listener.Close()
	h.mu.Lock()
	conns := h.conns
	h.conns = nil
	h.mu.Unlock()
	for _, c := range conns {
		c.conn.Close()
	}
	os.Remove(appSlackSocketPath(h.app))
}

// deliver gives the frame to the newest lead connection; false when no
// lead is connected. With wait, it returns the lead's ack payload, or nil
// when none came in time.
func (h *slackAppHub) deliver(envelope string, frame []byte, wait bool) (delivered bool, ack json.RawMessage) {
	var waiting chan json.RawMessage
	if wait {
		waiting = make(chan json.RawMessage, 1)
		h.mu.Lock()
		h.acks[envelope] = waiting
		h.mu.Unlock()
		defer func() {
			h.mu.Lock()
			delete(h.acks, envelope)
			h.mu.Unlock()
		}()
	}
	for {
		h.mu.Lock()
		var c *slackAppConn
		if len(h.conns) > 0 {
			c = h.conns[len(h.conns)-1]
		}
		h.mu.Unlock()
		if c == nil {
			return false, nil
		}
		if c.send(frame) == nil {
			break
		}
		h.drop(c)
	}
	if !wait {
		return true, nil
	}
	select {
	case payload := <-waiting:
		return true, payload
	case <-time.After(slackAckWait):
		return true, nil
	}
}

// slackFrame is a Socket Mode envelope, as Slack sends it.
type slackFrame struct {
	EnvelopeID             string          `json:"envelope_id"`
	Type                   string          `json:"type"`
	Payload                json.RawMessage `json:"payload"`
	AcceptsResponsePayload bool            `json:"accepts_response_payload"`
	RetryAttempt           int             `json:"retry_attempt"`
	RetryReason            string          `json:"retry_reason"`
}

// slackServerWords are /hi's own subcommands (slashResponse); in an app's
// channel, /hi with any other word is the app's. /hi app … is the
// server's in every channel (hi_app_from_slack.md).
var slackServerWords = map[string]bool{"status": true, "stop": true, "spend": true, "users": true, "audit": true,
	"budget": true, "unlink": true, "help": true, "app": true}

// slackAppWords are the words of an app's command (helper/hermes): dev,
// signin, and link alone.
func slackAppWords(text string) bool {
	words := strings.Fields(text)
	if len(words) == 0 {
		return true
	}
	switch words[0] {
	case "dev":
		// /hi dev here is the server's: its window (slack_devwatch.go).
		return !(len(words) == 2 && strings.ToLower(words[1]) == "here")
	case "signin":
		return true
	case "link":
		return len(words) == 1 // /hi link <user> links the server's compute
	}
	return !slackServerWords[words[0]]
}

// route says which app an envelope is for, and the frame to hand its lead;
// "" when it is the server's.
func (r *slackRouter) route(request socketmode.Request) (string, []byte) {
	r.mu.Lock()
	channels, feed := r.channels, r.feed
	r.mu.Unlock()
	if len(channels) == 0 && feed == "" {
		return "", nil
	}
	frame := slackFrame{EnvelopeID: request.EnvelopeID, Type: request.Type, Payload: request.Payload,
		AcceptsResponsePayload: request.AcceptsResponsePayload, RetryAttempt: request.RetryAttempt, RetryReason: request.RetryReason}
	app := ""
	switch request.Type {
	case "events_api":
		var payload struct {
			Event slackFeedEvent `json:"event"`
		}
		json.Unmarshal(request.Payload, &payload)
		event := payload.Event
		if event.Type == "app_home_opened" {
			return "", nil
		}
		channel := firstNonEmpty(event.Channel, event.Item.Channel)
		if feed != "" && channel == feed {
			app = r.feedEventApp(event)
		} else {
			app = channels[channel]
		}
	case "interactive":
		var payload struct {
			Type    string `json:"type"`
			Channel struct {
				ID string `json:"id"`
			} `json:"channel"`
			Container struct {
				ChannelID string `json:"channel_id"`
				MessageTS string `json:"message_ts"`
				ThreadTS  string `json:"thread_ts"`
			} `json:"container"`
			Message struct {
				TS       string `json:"ts"`
				ThreadTS string `json:"thread_ts"`
			} `json:"message"`
		}
		json.Unmarshal(request.Payload, &payload)
		if payload.Type == "block_actions" {
			channel := firstNonEmpty(payload.Channel.ID, payload.Container.ChannelID)
			if feed != "" && channel == feed {
				// A button in the feed is its thread's app's.
				app = r.feedThreadApp(payload.Container.ThreadTS, payload.Message.ThreadTS, payload.Container.MessageTS, payload.Message.TS)
			} else {
				app = channels[channel]
			}
		}
	case "slash_commands":
		var payload map[string]any
		if json.Unmarshal(request.Payload, &payload) != nil {
			return "", nil
		}
		command, _ := payload["command"].(string)
		text, _ := payload["text"].(string)
		channel, _ := payload["channel_id"].(string)
		if command != "/hi" {
			return "", nil
		}
		words := strings.Fields(text)
		named := false
		if len(words) > 0 {
			for _, each := range channels {
				if each == strings.ToLower(words[0]) {
					app, named = each, true
					break
				}
			}
		}
		if named {
			text = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), words[0]))
			if !slackAppWords(text) && len(words) == 3 && words[1] == "dev" {
				return "", nil // /hi <app> dev here: the server's
			}
		} else if app = channels[channel]; app == "" || !slackAppWords(text) {
			return "", nil
		}
		// The lead's plugin answers /hi-<app> (helper/hermes).
		payload["command"], payload["text"] = "/hi-"+app, text
		frame.Payload, _ = json.Marshal(payload)
	}
	if app == "" {
		return "", nil
	}
	data, _ := json.Marshal(frame)
	return app, data
}

// slackEventsQueued is how many of an app's events wait for its lead
// before more go out of order rather than hold up the others.
const slackEventsQueued = 512

// forward hands an envelope to its app's lead, and acks it to Slack: at
// once for an event, with the lead's answer for a command or a button.
// Events go one after another, in order; the rest each on their own.
func (r *slackRouter) forward(app string, request socketmode.Request, frame []byte, ack func(socketmode.Request, ...any)) {
	if request.Type != "events_api" {
		go r.send(app, request, frame, ack)
		return
	}
	ack(request) // at once: Slack wants it in 3 seconds, whatever the lead does
	r.mu.Lock()
	queue := r.events[app]
	if queue == nil {
		if r.events == nil {
			r.events = map[string]chan func(){}
		}
		queue = make(chan func(), slackEventsQueued)
		r.events[app] = queue
		go func() {
			for work := range queue {
				work()
			}
		}()
	}
	work := func() { r.send(app, request, frame, ack) }
	select {
	case queue <- work: // under r.mu, so close can't close it meanwhile
	default:
		go work()
	}
	r.mu.Unlock()
}

// send gives an envelope to its app's lead.
func (r *slackRouter) send(app string, request socketmode.Request, frame []byte, ack func(socketmode.Request, ...any)) {
	r.mu.Lock()
	hub := r.hubs[app]
	r.mu.Unlock()
	wait := request.Type != "events_api" // forward acked an event
	delivered, answer := false, json.RawMessage(nil)
	if hub != nil {
		delivered, answer = hub.deliver(request.EnvelopeID, frame, wait)
	}
	switch {
	case wait && len(answer) > 0 && string(answer) != "null":
		ack(request, answer)
	case wait && !delivered && request.Type == "slash_commands":
		ack(request, map[string]any{"response_type": "ephemeral", "text": slackLeadDown(app)})
	case wait:
		ack(request)
	}
	if !delivered && request.Type == "events_api" {
		r.noticeDown(app, request.Payload)
	}
}

func slackLeadDown(app string) string {
	return fmt.Sprintf("The %s app's lead isn't running, so it can't answer now. An admin starts it on the admin page.", app)
}

// noticeDown tells a channel, once an hour, that its lead isn't running:
// when someone writes to it, not on every reaction.
func (r *slackRouter) noticeDown(app string, raw json.RawMessage) {
	var payload struct {
		Event struct {
			Type     string `json:"type"`
			Subtype  string `json:"subtype"`
			BotID    string `json:"bot_id"`
			Channel  string `json:"channel"`
			TS       string `json:"ts"`
			ThreadTS string `json:"thread_ts"`
		} `json:"event"`
	}
	if json.Unmarshal(raw, &payload) != nil || payload.Event.Type != "app_mention" || payload.Event.BotID != "" {
		return
	}
	// In the ops feed, each app's lead is down on its own.
	key := payload.Event.Channel + " " + app
	r.mu.Lock()
	if time.Since(r.noticed[key]) < slackDownNoticeEvery {
		r.mu.Unlock()
		return
	}
	r.noticed[key] = time.Now()
	r.mu.Unlock()
	thread := firstNonEmpty(payload.Event.ThreadTS, payload.Event.TS)
	r.bridge.enqueue(func() {
		if _, _, err := r.bridge.api.PostMessage(payload.Event.Channel, slack.MsgOptionText(slackLeadDown(app), false), slack.MsgOptionTS(thread)); err != nil {
			fmt.Fprintf(r.bridge.server.log, "slack: telling %s its lead is down: %v\n", app, err)
		}
	})
}

// apps are the apps on the server's bot, for /hi's help.
func (r *slackRouter) apps() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var names []string
	for app := range r.hubs {
		names = append(names, app)
	}
	sort.Strings(names)
	return names
}

// slackFeedEvent is what routing reads of an event.
type slackFeedEvent struct {
	Type     string `json:"type"`
	Subtype  string `json:"subtype"`
	Channel  string `json:"channel"`
	TS       string `json:"ts"`
	ThreadTS string `json:"thread_ts"`
	Text     string `json:"text"`
	BotID    string `json:"bot_id"`
	Item     struct {
		Channel string `json:"channel"`
		TS      string `json:"ts"`
	} `json:"item"`
}

// feedThreadApp is the app whose thread in the ops feed one of these
// timestamps is, or "".
func (r *slackRouter) feedThreadApp(stamps ...string) string {
	r.mu.Lock()
	apps := r.feedApps
	r.mu.Unlock()
	for _, ts := range stamps {
		if ts == "" {
			continue
		}
		for _, app := range apps {
			if appOwnsOpsThread(app, ts) {
				return app
			}
		}
	}
	return ""
}

// feedEventApp is the app an event in the ops feed is for: the app whose
// thread it is in, or, for a new message to @hi that starts with an
// app's name ("@hi patman why is it slow?"), that app, whose thread it
// becomes.
func (r *slackRouter) feedEventApp(event slackFeedEvent) string {
	if app := r.feedThreadApp(event.ThreadTS, event.Item.TS); app != "" {
		return app
	}
	if event.ThreadTS != "" || event.BotID != "" || (event.Type != "message" && event.Type != "app_mention") {
		return ""
	}
	app := r.feedNamedApp(event.Text)
	if app != "" && event.Type == "app_mention" {
		appNoteOpsThread(app, event.TS)
	}
	return app
}

// feedNamedApp is the app a message to @hi names first, after the
// mention: "<@U0HI> patman: …" is patman's.
func (r *slackRouter) feedNamedApp(text string) string {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "<@") {
		return ""
	}
	end := strings.Index(text, ">")
	if end < 0 {
		return ""
	}
	words := strings.Fields(text[end+1:])
	if len(words) == 0 {
		return ""
	}
	name := strings.ToLower(strings.TrimRight(words[0], ":,.!?"))
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, app := range r.feedApps {
		if app == name {
			return app
		}
	}
	return ""
}

// feedHelp answers a message to @hi in the ops feed that no app took: in
// its thread, how to reach an app's lead there.
func (r *slackRouter) feedHelp(request socketmode.Request) {
	if request.Type != "events_api" || r.bridge == nil {
		return
	}
	var payload struct {
		Event slackFeedEvent `json:"event"`
	}
	if json.Unmarshal(request.Payload, &payload) != nil {
		return
	}
	event := payload.Event
	r.mu.Lock()
	feed, apps := r.feed, append([]string(nil), r.feedApps...)
	r.mu.Unlock()
	if feed == "" || event.Channel != feed || event.Type != "app_mention" || event.BotID != "" {
		return
	}
	sort.Strings(apps)
	example := "patman"
	if len(apps) > 0 {
		example = apps[0]
	}
	text := fmt.Sprintf("This channel is the ops feed of every app on this server. To reach an app's lead, answer in the thread of that app's post, or start a new message with the app's name: @%s %s why is it slow?", appServerBotHandle, example)
	if len(apps) > 0 {
		text += " Apps here: " + strings.Join(apps, ", ") + "."
	}
	thread := firstNonEmpty(event.ThreadTS, event.TS)
	r.bridge.enqueue(func() {
		if _, _, err := r.bridge.api.PostMessage(event.Channel, slack.MsgOptionText(text, false), slack.MsgOptionTS(thread)); err != nil {
			fmt.Fprintf(r.bridge.server.log, "slack: answering in the ops feed: %v\n", err)
		}
	})
}
