package cli

// The lead of an app on the server's Slack app (hi_slack_one_app.md).
// Every app on the server shares one bot, @hi, and Slack gives each event
// to only one of an app's Socket Mode connections, so the server holds the
// one connection and hands each app its channels' events. Hermes is not
// changed: its proxy, which already ends TLS for slack.com, answers
// apps.connections.open itself with a websocket of its own, served here
// from the server's socket for this app (slack.sock in the app's keys,
// which only this proxy mounts). Its Web API calls go on with the server's
// bot token, and only for the app's channels: one token reaches every
// app's channels, and a lead must reach its own alone.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	// In slack.env: the app is on the server's Slack app, and its channels.
	boxSlackSharedKey   = "HI_SLACK_SHARED"
	boxSlackChannelsKey = "HI_SLACK_CHANNELS"
	// boxSlackFeedKey is the one of them that is the server's ops feed.
	boxSlackFeedKey = "HI_SLACK_OPS_FEED"
	// boxSlackSocket is the server's socket for the app, in its keys.
	boxSlackSocket = "slack.sock"
	// boxSlackSocketPath is the websocket the proxy gives Hermes.
	boxSlackSocketPath = "/__hi/socket"
)

// boxSlackFileID finds a Slack file's ID: in a download's path
// (/files-pri/T0123-F0456/name), or in an event.
var (
	boxSlackFileInPath  = regexp.MustCompile(`^/files-(?:pri|tmb)/[A-Z0-9]+-(F[A-Z0-9]+)/`)
	boxSlackFileInEvent = regexp.MustCompile(`"(F[A-Z0-9]{6,})"`)
)

// boxSlackShared is what the proxy keeps for a lead on the server's bot:
// the files its events showed or it uploaded, which it may read.
type boxSlackShared struct {
	mu    sync.Mutex
	files map[string]time.Time
	// seen are the messages in the ops feed the lead was given or posted,
	// which it may react to, update, or delete.
	seen map[string]time.Time
}

// noteSeen keeps a message in the ops feed as the lead's to touch.
func (s *boxSlackSwap) noteSeen(stamps ...string) {
	s.files.mu.Lock()
	defer s.files.mu.Unlock()
	if s.files.seen == nil {
		s.files.seen = map[string]time.Time{}
	}
	for _, ts := range stamps {
		if ts != "" {
			s.files.seen[ts] = time.Now()
		}
	}
	for ts, at := range s.files.seen {
		if time.Since(at) > 7*24*time.Hour {
			delete(s.files.seen, ts)
		}
	}
}

func (s *boxSlackSwap) wasSeen(ts string) bool {
	s.files.mu.Lock()
	defer s.files.mu.Unlock()
	_, ok := s.files.seen[ts]
	return ok
}

// ownsThread says a thread in the ops feed is the app's: hi keeps them in
// the app's keys (app_ops_feed.go).
func (s *boxSlackSwap) ownsThread(ts string) bool {
	return ts != "" && readOpsThreads(filepath.Join(filepath.Dir(s.env), appOpsThreadsFile), time.Now())[ts]
}

// noteFeedFrame keeps the messages of an event in the ops feed.
func (s *boxSlackSwap) noteFeedFrame(frame []byte) {
	feed := s.feed()
	if feed == "" || !bytes.Contains(frame, []byte(feed)) {
		return
	}
	var envelope struct {
		Payload struct {
			Event struct {
				Channel string `json:"channel"`
				TS      string `json:"ts"`
			} `json:"event"`
		} `json:"payload"`
	}
	if json.Unmarshal(frame, &envelope) == nil && envelope.Payload.Event.Channel == feed {
		s.noteSeen(envelope.Payload.Event.TS)
	}
}

// noteFeedPost keeps what the lead posted in the ops feed.
func (s *boxSlackSwap) noteFeedPost(body []byte) {
	feed := s.feed()
	if feed == "" {
		return
	}
	var answer struct {
		OK      bool   `json:"ok"`
		Channel string `json:"channel"`
		TS      string `json:"ts"`
	}
	if json.Unmarshal(body, &answer) == nil && answer.OK && answer.Channel == feed {
		s.noteSeen(answer.TS)
	}
}

// boxSlackFeedFree are the calls a lead may make in the ops feed that
// name no message: what the channel is, and who is in it.
var boxSlackFeedFree = map[string]bool{"conversations.info": true, "conversations.members": true, "conversations.mark": true}

// refuseInFeed says why a lead's call in the ops feed can't go on, or "":
// every app's operations are there, and a lead reaches its own threads
// alone. It answers in them, and starts none.
func (s *boxSlackSwap) refuseInFeed(method string, params url.Values) string {
	if boxSlackFeedFree[method] {
		return ""
	}
	if thread := params.Get("thread_ts"); thread != "" {
		if !s.ownsThread(thread) {
			return method + " in another app's thread of the ops feed"
		}
		return ""
	}
	named := false
	for _, key := range []string{"ts", "timestamp", "message_ts"} {
		ts := params.Get(key)
		if ts == "" {
			continue
		}
		named = true
		if !s.ownsThread(ts) && !s.wasSeen(ts) {
			return method + " of a message in the ops feed that isn't the app's"
		}
	}
	if !named || method == "conversations.history" || strings.HasPrefix(method, "pins.") {
		return method + " in the ops feed: the lead answers in its own threads there"
	}
	return ""
}

func (s *boxSlackSwap) shared() bool {
	value, _ := readDotEnvValue(s.env, boxSlackSharedKey)
	return value == "1"
}

// boxSlackSharedChannels are slack.env's lines for the app's channels.
func boxSlackSharedChannels(channels []string, feed string) string {
	lines := boxSlackChannelsKey + "=" + strings.Join(channels, ",") + "\n"
	if feed != "" && slices.Contains(channels, feed) {
		lines += boxSlackFeedKey + "=" + feed + "\n"
	}
	return lines
}

// boxSlackSetChannels puts the app's channels in its slack.env, which the
// proxy reads at each call: an app that moves to or from the ops feed
// takes it at once.
func boxSlackSetChannels(keysDir string, channels []string, feed string) error {
	path := filepath.Join(keysDir, boxSlackEnv)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var kept []string
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if strings.HasPrefix(line, boxSlackChannelsKey+"=") || strings.HasPrefix(line, boxSlackFeedKey+"=") {
			continue
		}
		kept = append(kept, line)
	}
	if !slices.Contains(kept, boxSlackSharedKey+"=1") {
		return nil // the lead has the app's own Slack app
	}
	return writeFileAtomic(path, []byte(strings.Join(kept, "\n")+"\n"+boxSlackSharedChannels(channels, feed)), 0o600)
}

// feed is the server's ops feed, when it is one of the app's channels.
func (s *boxSlackSwap) feed() string {
	value, _ := readDotEnvValue(s.env, boxSlackFeedKey)
	return strings.TrimSpace(value)
}

func (s *boxSlackSwap) channels() []string {
	value, _ := readDotEnvValue(s.env, boxSlackChannelsKey)
	var channels []string
	for _, channel := range strings.Split(value, ",") {
		if channel = strings.TrimSpace(channel); channel != "" {
			channels = append(channels, channel)
		}
	}
	return channels
}

// noteFiles keeps the file IDs in text the lead was given or made.
func (s *boxSlackSwap) noteFiles(text []byte) {
	matches := boxSlackFileInEvent.FindAllSubmatch(text, -1)
	if len(matches) == 0 {
		return
	}
	s.files.mu.Lock()
	defer s.files.mu.Unlock()
	if s.files.files == nil {
		s.files.files = map[string]time.Time{}
	}
	for _, match := range matches {
		s.files.files[string(match[1])] = time.Now()
	}
	// A week's files are plenty; the oldest go.
	for id, at := range s.files.files {
		if time.Since(at) > 7*24*time.Hour {
			delete(s.files.files, id)
		}
	}
}

func (s *boxSlackSwap) knowsFile(id string) bool {
	s.files.mu.Lock()
	defer s.files.mu.Unlock()
	_, ok := s.files.files[id]
	return ok
}

// sharedHandler is the handler for a lead on the server's bot: Socket
// Mode from the server, and every Web API call checked.
func (s *boxSlackSwap) sharedHandler(host string, proxy http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.shared() {
			proxy.ServeHTTP(w, r)
			return
		}
		if host == "slack.com" && r.URL.Path == "/api/apps.connections.open" {
			s.log.record("slack", "socket mode from the server")
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "url": "wss://slack.com" + boxSlackSocketPath})
			return
		}
		if host == "slack.com" && r.URL.Path == boxSlackSocketPath {
			s.socket(w, r)
			return
		}
		if why := s.refuse(host, r); why != "" {
			s.log.record("slack-refused", why)
			if host == "files.slack.com" {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			// As Slack answers a channel the bot can't see.
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "channel_not_found"})
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

// socket is the lead's Socket Mode: frames from the server's socket for
// this app, as Slack's websocket would send them, and its acks back.
func (s *boxSlackSwap) socket(w http.ResponseWriter, r *http.Request) {
	server, err := net.DialTimeout("unix", filepath.Join(filepath.Dir(s.env), boxSlackSocket), 5*time.Second)
	if err != nil {
		// Hermes tries again; the server may be starting.
		s.log.record("slack-problem", "the server's Slack socket: "+err.Error())
		http.Error(w, "hi: the server's Slack app isn't reachable now", http.StatusServiceUnavailable)
		return
	}
	defer server.Close()
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	var write sync.Mutex
	done := make(chan struct{})
	go func() {
		defer close(done)
		lines := bufio.NewScanner(server)
		lines.Buffer(make([]byte, 64*1024), 8<<20)
		for lines.Scan() {
			frame := lines.Bytes()
			s.noteFiles(frame)
			s.noteFeedFrame(frame)
			write.Lock()
			err := ws.WriteMessage(websocket.TextMessage, frame)
			write.Unlock()
			if err != nil {
				return
			}
		}
		write.Lock()
		ws.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseGoingAway, "the server's Slack connection ended"))
		write.Unlock()
	}()
	go func() {
		for {
			_, message, err := ws.ReadMessage()
			if err != nil {
				server.Close()
				return
			}
			if _, err := server.Write(append(bytes.TrimSpace(message), '\n')); err != nil {
				ws.Close()
				return
			}
		}
	}()
	<-done
}

// boxSlackFreeMethods take no channel, and say nothing of another app's.
var boxSlackFreeMethods = map[string]bool{
	"auth.test": true, "users.info": true, "users.profile.get": true, "bots.info": true, "team.info": true,
	"files.getUploadURLExternal": true,
	// Answered with the app's own channels only (onlyAppChannels).
	"users.conversations": true,
}

// boxSlackReadAnswers are the calls whose answers the proxy reads.
var boxSlackReadAnswers = map[string]bool{"/api/files.completeUploadExternal": true, "/api/users.conversations": true,
	// What the lead posts in the ops feed, it may change (noteFeedPost).
	"/api/chat.postMessage": true, "/api/chat.startStream": true}

// onlyAppChannels keeps the app's channels in a users.conversations
// answer: @hi is in every app's, and a lead hears of its own alone.
func (s *boxSlackSwap) onlyAppChannels(body []byte) []byte {
	var answer map[string]json.RawMessage
	if json.Unmarshal(body, &answer) != nil {
		return []byte(`{"ok":false,"error":"internal_error"}`)
	}
	var channels []map[string]any
	if raw, ok := answer["channels"]; ok && json.Unmarshal(raw, &channels) != nil {
		return []byte(`{"ok":false,"error":"internal_error"}`)
	}
	mine := s.channels()
	kept := []map[string]any{}
	for _, channel := range channels {
		if id, _ := channel["id"].(string); slices.Contains(mine, id) {
			kept = append(kept, channel)
		}
	}
	answer["channels"], _ = json.Marshal(kept)
	filtered, _ := json.Marshal(answer)
	return filtered
}

// boxSlackChannelFamilies are methods the lead may call for its channels.
var boxSlackChannelFamilies = []string{"chat.", "reactions.", "pins.", "assistant.threads.", "agents.sessions."}

// boxSlackChannelMethods are the conversations methods it may call for
// its channels: reading them, not making, joining, or opening any.
var boxSlackChannelMethods = map[string]bool{
	"conversations.history": true, "conversations.replies": true, "conversations.info": true, "conversations.members": true,
	"conversations.mark": true, "files.completeUploadExternal": true, "files.upload": true,
}

// refuse says why a lead's call can't go on, or "": a method of another
// kind, a channel not the app's, a file it wasn't given, or the app token
// for anything but Socket Mode.
func (s *boxSlackSwap) refuse(host string, r *http.Request) string {
	if host == "files.slack.com" {
		if strings.HasPrefix(r.URL.Path, "/upload/") {
			return "" // to the address files.getUploadURLExternal gave
		}
		if match := boxSlackFileInPath.FindStringSubmatch(r.URL.Path); match != nil && s.knowsFile(match[1]) {
			return ""
		}
		return "a file the lead wasn't given: " + r.URL.Path
	}
	method, ok := strings.CutPrefix(r.URL.Path, "/api/")
	if !ok {
		return "not the Web API: " + r.URL.Path
	}
	// A method's name and no more: chat.x/../conversations.list starts
	// as a method of a family a lead may call, and is another one's path.
	if !boxSlackMethodName.MatchString(method) {
		return "not a Web API method: " + r.URL.Path
	}
	if strings.Contains(r.Header.Get("Authorization"), boxSlackAppPlacehold) {
		return method + " with the app token"
	}
	params, err := boxSlackParams(r)
	if err != nil {
		return method + ": " + err.Error()
	}
	if method == "files.info" {
		if s.knowsFile(params.Get("file")) {
			return ""
		}
		return "files.info of a file the lead wasn't given"
	}
	if boxSlackFreeMethods[method] {
		return ""
	}
	byChannel := boxSlackChannelMethods[method]
	for _, family := range boxSlackChannelFamilies {
		byChannel = byChannel || strings.HasPrefix(method, family)
	}
	if !byChannel {
		return method + " isn't for a lead"
	}
	var named []string
	for _, key := range []string{"channel", "channel_id", "channels"} {
		for _, value := range strings.Split(params.Get(key), ",") {
			if value = strings.TrimSpace(value); value != "" {
				named = append(named, value)
			}
		}
	}
	if len(named) == 0 {
		if method == "files.completeUploadExternal" {
			return "" // uploaded, and shared nowhere
		}
		return method + " without a channel"
	}
	mine := s.channels()
	for _, channel := range named {
		if !slices.Contains(mine, channel) {
			return method + " in " + channel + ", not the app's"
		}
	}
	if feed := s.feed(); feed != "" && slices.Contains(named, feed) {
		return s.refuseInFeed(method, params)
	}
	return ""
}

// boxSlackParams are a Web API call's arguments, from its query and its
// form or JSON body, which stays for the request to go on with.
func boxSlackParams(r *http.Request) (url.Values, error) {
	params := r.URL.Query()
	// Every value given for a name hi checks, wherever it was given: hi
	// checks one of them and Slack may read another.
	given := map[string]map[string]bool{}
	note := func(key string, values ...string) {
		if !boxSlackCheckedParams[key] {
			return
		}
		if given[key] == nil {
			given[key] = map[string]bool{}
		}
		for _, value := range values {
			given[key][value] = true
		}
	}
	for key, values := range params {
		note(key, values...)
	}
	once := func() error {
		for key, values := range given {
			if len(values) > 1 {
				return fmt.Errorf("%s is given more than once, with different values", key)
			}
		}
		return nil
	}
	if r.Body == nil {
		return params, once()
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	r.Body.Close()
	if err != nil {
		return nil, err
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	media, options, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch media {
	case "application/json":
		var fields map[string]any
		if len(bytes.TrimSpace(body)) > 0 {
			if err := json.Unmarshal(body, &fields); err != nil {
				return nil, err
			}
		}
		for key, value := range fields {
			if text, ok := value.(string); ok {
				note(key, text)
				params.Set(key, text)
			}
		}
	case "application/x-www-form-urlencoded":
		form, err := url.ParseQuery(string(body))
		if err != nil {
			return nil, err
		}
		for key, values := range form {
			note(key, values...)
			params[key] = values
		}
	case "multipart/form-data":
		reader := multipart.NewReader(bytes.NewReader(body), options["boundary"])
		for {
			part, err := reader.NextPart()
			if err != nil {
				break
			}
			if part.FileName() == "" {
				value, _ := io.ReadAll(io.LimitReader(part, 64*1024))
				note(part.FormName(), string(value))
				params.Set(part.FormName(), string(value))
			}
		}
	}
	return params, once()
}

// boxSlackMethodName is a Web API method's name: words with dots between.
var boxSlackMethodName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)

// boxSlackCheckedParams are the names hi reads to say whose a call is: a
// channel, a file, a message.
var boxSlackCheckedParams = map[string]bool{"channel": true, "channel_id": true, "channels": true, "file": true, "ts": true, "thread_ts": true, "timestamp": true}
