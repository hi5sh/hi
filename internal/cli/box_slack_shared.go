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
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	// In slack.env: the app is on the server's Slack app, and its channels.
	boxSlackSharedKey   = "HI_SLACK_SHARED"
	boxSlackChannelsKey = "HI_SLACK_CHANNELS"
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
}

func (s *boxSlackSwap) shared() bool {
	value, _ := readDotEnvValue(s.env, boxSlackSharedKey)
	return value == "1"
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
var boxSlackReadAnswers = map[string]bool{"/api/files.completeUploadExternal": true, "/api/users.conversations": true}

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
		if id, _ := channel["id"].(string); containsString(mine, id) {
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
		if !containsString(mine, channel) {
			return method + " in " + channel + ", not the app's"
		}
	}
	return ""
}

// boxSlackParams are a Web API call's arguments, from its query and its
// form or JSON body, which stays for the request to go on with.
func boxSlackParams(r *http.Request) (url.Values, error) {
	params := r.URL.Query()
	if r.Body == nil {
		return params, nil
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
				params.Set(key, text)
			}
		}
	case "application/x-www-form-urlencoded":
		form, err := url.ParseQuery(string(body))
		if err != nil {
			return nil, err
		}
		for key, values := range form {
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
				params.Set(part.FormName(), string(value))
			}
		}
	}
	return params, nil
}
