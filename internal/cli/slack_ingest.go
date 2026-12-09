package cli

// Ingestion channels (docs/specs/approved/hi_slack_ingest.md): Slack
// channels an app records without taking part, such as a product's
// channel that orders keeps the requirements of. An owner who is in the
// channel adds it on the dev page or with hi app slack ingest, after
// someone invited @hi there. The server, which holds the one Socket Mode
// connection, records each channel once, however many apps read it: the
// events as they come, a catch-up from the channel's history every 15
// minutes and when it connects again, and the history an owner asked for
// when adding it. The log is kept for good, in hi's data folder, a JSON
// line per message, a file per day, and every file shared. A message
// deleted in Slack is deleted from the log. The apps read it through hi
// ($HI_SLACK_URL, app_slack_ingest.go); @hi says nothing there but its
// welcome, its goodbye, and, once an hour, that it only listens.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/socketmode"
)

const (
	// slackIngestCatchEvery is how often each channel's history is read
	// for what the events missed; slackIngestCatchBack how far back.
	slackIngestCatchEvery = 15 * time.Minute
	slackIngestCatchBack  = 3 * 24 * time.Hour
	// slackIngestMentionEvery is how often a channel hears that @hi only
	// listens there.
	slackIngestMentionEvery = time.Hour
	slackIngestChannelFile  = "channel.json"
	slackIngestWatchFile    = ".watch.json"
)

// slackIngestPace is the wait between a backfill's calls to Slack: at most
// 20 a minute, so the apps' own channels keep most of the bot's share of
// Slack's limit (Tier 3, about 50 a minute). Tests shorten it.
var slackIngestPace = 3 * time.Second

// slackIngestRoot is where the logs are: hi's data folder, not the
// server's, which its backups copy whole each night. Tests move it.
var slackIngestRoot = func() string { return filepath.Join(hiShareDir(), "slack-ingest") }

func slackIngestDir(channel string) string { return filepath.Join(slackIngestRoot(), channel) }

// slackIngestRemovedFile marks an app hi app rm removed. Only such an
// app, or one here that dropped a channel, gets a goodbye: an app that
// is only away, not here yet after hi server restore --no-apps, or moved
// to another machine, keeps its place quietly, and gets no second
// welcome when it comes.
func slackIngestRemovedFile(app string) string {
	return filepath.Join(slackIngestRoot(), "removed", app)
}

func slackIngestMarkRemoved(app string) {
	path := slackIngestRemovedFile(app)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err == nil {
		_ = os.WriteFile(path, []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600)
	}
}

// slackIngestLeft says whether an app no longer recording a channel left
// it: it's here, or it was removed.
func slackIngestLeft(app string) bool {
	if _, err := loadApp(app); err == nil {
		return true
	}
	return fileExists(slackIngestRemovedFile(app))
}

// appSlackIngest is one of an app's ingestion channels, in app.json.
type appSlackIngest struct {
	Channel string `json:"channel"`
	// Name is the channel's name when it was added, for the list.
	Name  string `json:"name,omitempty"`
	Label string `json:"label,omitempty"`
	// From is how far back the app reads: now, 7d, 30d, 90d, all, or a
	// date (2026-01-02).
	From    string    `json:"from"`
	AddedBy string    `json:"added_by"` // the owner's Slack ID
	Added   time.Time `json:"added"`
}

var slackIngestDatePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// slackIngestFromTS is the oldest Slack timestamp a From reaches: "0" for
// all of the channel's history.
func slackIngestFromTS(from string, added time.Time) (string, error) {
	switch from {
	case "", "now":
		return appSlackTS(added), nil
	case "all":
		return "0", nil
	}
	if days, ok := strings.CutSuffix(from, "d"); ok {
		var n int
		if _, err := fmt.Sscanf(days, "%d", &n); err == nil && n > 0 && fmt.Sprint(n) == days {
			return appSlackTS(added.Add(-time.Duration(n) * 24 * time.Hour)), nil
		}
	}
	if slackIngestDatePattern.MatchString(from) {
		if day, err := time.ParseInLocation("2006-01-02", from, time.Local); err == nil {
			return appSlackTS(day), nil
		}
	}
	return "", fmt.Errorf("from is now, 7d, 30d, 90d, all, or a date such as 2026-01-02, not %q", from)
}

// slackIngestChannel is a channel's channel.json: what it is, which apps
// record it, and how far the log goes.
type slackIngestChannel struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	Private bool   `json:"private,omitempty"`
	// Apps record it; each got @hi's welcome there.
	Apps map[string]slackIngestListener `json:"apps,omitempty"`
	// From is the oldest timestamp an app asked for; "0" is all.
	From     string              `json:"from,omitempty"`
	Backfill slackIngestBackfill `json:"backfill"`
	Messages int                 `json:"messages"`
	Files    int                 `json:"files"`
	Newest   string              `json:"newest,omitempty"`
	Oldest   string              `json:"oldest,omitempty"`
	// Gone says why hi can't read the channel: @hi was removed from it,
	// or it was archived.
	Gone    string    `json:"gone,omitempty"`
	Checked time.Time `json:"checked,omitempty"` // the last catch-up
	// Synced is when hi last read the channel's history from Slack and
	// had all of it: everything said before then is in the log.
	Synced time.Time `json:"synced,omitempty"`
	// Canvases are the channel's canvases (its tabs), by file ID, each
	// kept as HTML in files/, its latest version.
	Canvases map[string]slackIngestCanvas `json:"canvases,omitempty"`
}

// slackIngestCanvas is a channel's canvas, as hi last downloaded it.
type slackIngestCanvas struct {
	Title   string `json:"title"`
	Updated int64  `json:"updated"` // Slack's, in seconds
	Path    string `json:"path"`    // under the channel's folder
}

// slackCanvasFile is a canvas as Slack lists it.
type slackCanvasFile struct {
	ID, Title, URL string
	Updated        int64
}

type slackIngestListener struct {
	AddedBy string    `json:"added_by,omitempty"`
	Since   time.Time `json:"since"`
	Welcome string    `json:"welcome,omitempty"` // @hi's welcome post's ts
}

// slackIngestBackfill is the reading of a channel's history.
type slackIngestBackfill struct {
	// To is the oldest timestamp it reads back to; "0" is all.
	To string `json:"to,omitempty"`
	// Reached is how far back it has read; "" is not started.
	Reached  string    `json:"reached,omitempty"`
	Done     bool      `json:"done,omitempty"`
	Calls    int       `json:"calls,omitempty"`
	Started  time.Time `json:"started,omitempty"`
	Finished time.Time `json:"finished,omitempty"`
}

func loadSlackIngestChannel(channel string) slackIngestChannel {
	var state slackIngestChannel
	if data, err := os.ReadFile(filepath.Join(slackIngestDir(channel), slackIngestChannelFile)); err == nil {
		if json.Unmarshal(data, &state) != nil {
			// A record hi can't read says nothing of who may read the
			// channel: private, until the next look at Slack says.
			state = slackIngestChannel{Private: true}
		}
	}
	state.ID = channel
	if state.Apps == nil {
		state.Apps = map[string]slackIngestListener{}
	}
	return state
}

func saveSlackIngestChannel(state slackIngestChannel) error {
	dir := slackIngestDir(state.ID)
	if err := os.MkdirAll(filepath.Join(dir, "files"), 0o700); err != nil {
		return err
	}
	return writeJSONFile(filepath.Join(dir, slackIngestChannelFile), state, 0o600)
}

// ---------------------------------------------------------------------------
// the log: a message's line is put in place, edited, or taken out

// slackIngestDay is the file of the day a message was written.
func slackIngestDay(dir, ts string) string {
	return filepath.Join(dir, appTSTime(ts).Local().Format("2006-01-02")+".jsonl")
}

// slackIngestPut writes a message's line: in place of the one it had, or
// at the end of its day. new says it wasn't in the log.
func slackIngestPut(dir string, entry appChannelMessage) (new bool, err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	data, _ := json.Marshal(entry)
	line := string(data)
	path := slackIngestDay(dir, entry.TS)
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	lines := strings.Split(strings.TrimRight(string(old), "\n"), "\n")
	for i, each := range lines {
		if slackIngestLineTS(each) != entry.TS {
			continue
		}
		if each == line {
			return false, nil
		}
		lines[i] = line
		return false, writeFileAtomic(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return false, err
	}
	_, err = file.Write(append(data, '\n'))
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	return err == nil, err
}

// slackIngestDelete takes a message out of the log, with its files; the
// message it was, or false when it wasn't there.
func slackIngestDelete(dir, ts string) (appChannelMessage, bool, error) {
	var gone appChannelMessage
	path := slackIngestDay(dir, ts)
	old, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return gone, false, nil
	}
	if err != nil {
		return gone, false, err
	}
	var kept []string
	found := false
	for _, each := range strings.Split(strings.TrimRight(string(old), "\n"), "\n") {
		if !found && slackIngestLineTS(each) == ts {
			json.Unmarshal([]byte(each), &gone)
			found = true
			continue
		}
		kept = append(kept, each)
	}
	if !found {
		return gone, false, nil
	}
	text := strings.Join(kept, "\n")
	if text != "" {
		text += "\n"
	}
	if err := writeFileAtomic(path, []byte(text), 0o600); err != nil {
		return gone, false, err
	}
	for _, file := range gone.Files {
		if file.Path != "" && filepath.IsLocal(file.Path) {
			os.Remove(filepath.Join(dir, file.Path))
		}
	}
	return gone, true, nil
}

func slackIngestLineTS(line string) string {
	var message struct {
		TS string `json:"ts"`
	}
	if json.Unmarshal([]byte(line), &message) != nil {
		return ""
	}
	return message.TS
}

// slackIngestRead is the log's messages after Slack timestamp after and
// before before ("" for no end), oldest first, of one thread when thread
// is set, at most limit; more says there were more.
func slackIngestRead(dir, after, before, thread string, limit int) (messages []appChannelMessage, more bool, err error) {
	days, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil {
		return nil, false, err
	}
	sort.Strings(days)
	// A day's file holds its messages by the machine's time zone; a day
	// either side of the ends covers any zone.
	from := appTSTime(firstNonEmpty(after, "0")).Local().AddDate(0, 0, -1).Format("2006-01-02")
	to := ""
	if before != "" {
		to = appTSTime(before).Local().AddDate(0, 0, 1).Format("2006-01-02")
	}
	for _, path := range days {
		day := strings.TrimSuffix(filepath.Base(path), ".jsonl")
		if day < from || (to != "" && day > to) {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, false, err
		}
		var lines []appChannelMessage
		for _, line := range strings.Split(string(data), "\n") {
			var message appChannelMessage
			if json.Unmarshal([]byte(line), &message) != nil || message.TS == "" {
				continue
			}
			if after != "" && !appTSBefore(after, message.TS) || before != "" && !appTSBefore(message.TS, before) {
				continue
			}
			if thread != "" && message.TS != thread && message.Thread != thread {
				continue
			}
			lines = append(lines, message)
		}
		sort.SliceStable(lines, func(i, j int) bool { return appTSBefore(lines[i].TS, lines[j].TS) })
		for _, message := range lines {
			if limit > 0 && len(messages) == limit {
				return messages, true, nil
			}
			messages = append(messages, message)
		}
	}
	return messages, false, nil
}

// ---------------------------------------------------------------------------
// the recorder, in the server

// slackIngestSource is Slack, as the recorder uses it; tests replace it.
type slackIngestSource interface {
	appChannelReader
	// page is up to 200 messages between oldest and latest ("" for now),
	// newest first; more says there are older ones.
	page(channel, oldest, latest string) (messages []slack.Message, more bool, err error)
	replies(channel, thread, oldest string) ([]slack.Message, error)
	post(channel, text string) (string, error)
	postIn(channel, thread, text string) (string, error)
	info(channel string) (name string, private bool, err error)
	// canvases are the channel's canvases: its tabs, and its own.
	canvases(channel string) ([]slackCanvasFile, error)
}

func (l *liveAppChannel) page(channel, oldest, latest string) ([]slack.Message, bool, error) {
	response, err := l.api.GetConversationHistory(&slack.GetConversationHistoryParameters{ChannelID: channel, Oldest: oldest, Latest: latest, Limit: 200})
	if err != nil {
		return nil, false, err
	}
	return response.Messages, response.HasMore, nil
}

func (l *liveAppChannel) info(channel string) (string, bool, error) {
	info, err := l.api.GetConversationInfo(&slack.GetConversationInfoInput{ChannelID: channel})
	if err != nil {
		return "", false, err
	}
	return info.Name, info.IsPrivate, nil
}

// newSlackClient is the one place hi makes a Slack client: each call it
// makes ends within slackAPITimeout. slack-go's own client has no limit,
// and a call that hung held whatever made it: the server's one queue of
// approvals and warnings, the Socket Mode reader (every app's events), or
// a channel's ingest lock.
func newSlackClient(token string, options ...slack.Option) *slack.Client {
	return slack.New(token, append([]slack.Option{slack.OptionHTTPClient(&http.Client{Timeout: slackAPITimeout, Transport: slackPaced{}})}, options...)...)
}

// slackPaced sends a call again when Slack says it came too fast (429)
// and names a short wait: twice at most. Only the backfill waited; a
// catch-up of many threads, or a post, failed on the first 429. A long
// wait goes back to the caller as the error it is.
type slackPaced struct{}

// slackPacedWait is the longest wait slackPaced takes on itself, and
// slackPacedUnit Slack's unit for it; a test has its own.
var (
	slackPacedWait = 10 * time.Second
	slackPacedUnit = time.Second
)

func (slackPaced) RoundTrip(request *http.Request) (*http.Response, error) {
	for try := 0; ; try++ {
		response, err := http.DefaultTransport.RoundTrip(request)
		if err != nil || response.StatusCode != http.StatusTooManyRequests || try == 2 {
			return response, err
		}
		seconds, convErr := strconv.Atoi(response.Header.Get("Retry-After"))
		wait := time.Duration(seconds) * slackPacedUnit
		if convErr != nil || wait <= 0 || wait > slackPacedWait || (request.Body != nil && request.GetBody == nil) {
			return response, nil
		}
		if request.GetBody != nil {
			body, err := request.GetBody()
			if err != nil {
				return response, nil
			}
			request = request.Clone(request.Context())
			request.Body = body
		}
		io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		response.Body.Close()
		select {
		case <-request.Context().Done():
			return nil, request.Context().Err()
		case <-time.After(wait):
		}
	}
}

// newSlackFileClient is for a file's download or upload, which takes as
// long as the file is large.
func newSlackFileClient(token string) *slack.Client {
	return slack.New(token, slack.OptionHTTPClient(&http.Client{Timeout: slackFileTimeout}))
}

// slackAPIBase is Slack's Web API, and slackAPITimeout how long one call
// to it may take; a test has its own of both.
var (
	slackAPIBase    = "https://slack.com/api/"
	slackAPITimeout = 30 * time.Second
	// slackFileTimeout is for a whole file, up or down.
	slackFileTimeout = 10 * time.Minute
)

// slackAPICall is one Slack Web API call with the bot's token, for what
// slack-go doesn't read: a channel's tabs.
func (l *liveAppChannel) slackAPICall(method string, args url.Values, out any) error {
	// With an end: the one worker that records every channel waits here.
	ctx, cancel := context.WithTimeout(context.Background(), slackAPITimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, "POST", slackAPIBase+method, strings.NewReader(args.Encode()))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+l.token)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return err
	}
	var answer struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	json.Unmarshal(data, &answer)
	if !answer.OK {
		return fmt.Errorf("slack %s: %s", method, firstNonEmpty(answer.Error, response.Status))
	}
	return json.Unmarshal(data, out)
}

func (l *liveAppChannel) canvases(channel string) ([]slackCanvasFile, error) {
	var info struct {
		Channel struct {
			Properties struct {
				Canvas struct {
					FileID string `json:"file_id"`
				} `json:"canvas"`
				Tabs []struct {
					Type string `json:"type"`
					Data struct {
						FileID string `json:"file_id"`
					} `json:"data"`
				} `json:"tabs"`
			} `json:"properties"`
		} `json:"channel"`
	}
	if err := l.slackAPICall("conversations.info", url.Values{"channel": {channel}}, &info); err != nil {
		return nil, err
	}
	var ids []string
	if id := info.Channel.Properties.Canvas.FileID; id != "" {
		ids = append(ids, id)
	}
	for _, tab := range info.Channel.Properties.Tabs {
		if tab.Type == "canvas" && tab.Data.FileID != "" && !slices.Contains(ids, tab.Data.FileID) {
			ids = append(ids, tab.Data.FileID)
		}
	}
	var canvases []slackCanvasFile
	for _, id := range ids {
		var file struct {
			File struct {
				Title   string `json:"title"`
				Name    string `json:"name"`
				Updated int64  `json:"updated"`
				Created int64  `json:"created"`
				URL     string `json:"url_private_download"`
			} `json:"file"`
		}
		if err := l.slackAPICall("files.info", url.Values{"file": {id}}, &file); err != nil {
			return canvases, err
		}
		canvases = append(canvases, slackCanvasFile{ID: id, Title: firstNonEmpty(file.File.Title, file.File.Name, "canvas"), URL: file.File.URL,
			Updated: max(file.File.Updated, file.File.Created)})
	}
	return canvases, nil
}

// refreshCanvases downloads a channel's canvases that changed since hi
// last did, as HTML; the caller holds the channel's lock.
func (g *slackIngest) refreshCanvasesLocked(channel string, state *slackIngestChannel) error {
	canvases, err := g.source.canvases(channel)
	if err != nil {
		return err
	}
	if state.Canvases == nil {
		state.Canvases = map[string]slackIngestCanvas{}
	}
	dir := slackIngestDir(channel)
	for _, canvas := range canvases {
		kept, known := state.Canvases[canvas.ID]
		if known && kept.Updated == canvas.Updated && fileExists(filepath.Join(dir, kept.Path)) || canvas.URL == "" {
			continue
		}
		path := filepath.Join("files", canvas.ID+"-"+appSafeFileName(canvas.Title)+".html")
		os.Remove(filepath.Join(dir, path)) // a new version in its place
		if err := appDownload(g.source, canvas.URL, filepath.Join(dir, path)); err != nil {
			return err
		}
		if known && kept.Path != path {
			os.Remove(filepath.Join(dir, kept.Path))
		}
		state.Canvases[canvas.ID] = slackIngestCanvas{Title: canvas.Title, Updated: canvas.Updated, Path: path}
		fmt.Fprintf(g.log, "slack: kept the canvas %q of %s\n", canvas.Title, channel)
	}
	return nil
}

// refreshCanvases is refreshCanvasesLocked, when a canvas changed.
func (g *slackIngest) refreshCanvases(channel string) {
	defer g.lock(channel)()
	state := loadSlackIngestChannel(channel)
	if err := g.refreshCanvasesLocked(channel, &state); err != nil {
		fmt.Fprintf(g.log, "slack: the canvases of %s: %v\n", channel, err)
	}
	saveSlackIngestChannel(state)
}

// slackIngestSub is an app that records a channel.
type slackIngestSub struct {
	App        string
	AppChannel string // the app's own channel, where people talk to its lead
	appSlackIngest
}

// slackIngestSubs are the ingestion channels of the machine's apps on the
// server's bot, by channel. Another app's own channel or the server's ops
// channel never is one, whatever app.json says.
func slackIngestSubs(feed string) map[string][]slackIngestSub {
	own := map[string]bool{feed: true}
	configs := map[string]appConfig{}
	for _, name := range adminAppNames() {
		if config, err := loadApp(name); err == nil && appUsesServerSlack(config) {
			configs[name] = config
			for _, channel := range config.appChannels() {
				own[channel] = true
			}
		}
	}
	subs := map[string][]slackIngestSub{}
	for name, config := range configs {
		for _, each := range config.SlackIngest {
			if each.Channel != "" && !own[each.Channel] {
				subs[each.Channel] = append(subs[each.Channel], slackIngestSub{App: name, AppChannel: config.Channel, appSlackIngest: each})
			}
		}
	}
	for _, list := range subs {
		sort.Slice(list, func(i, j int) bool { return list[i].App < list[j].App })
	}
	return subs
}

// slackIngest records the ingestion channels.
type slackIngest struct {
	source slackIngestSource
	log    io.Writer

	mu    sync.Mutex
	subs  map[string][]slackIngestSub
	locks map[string]*sync.Mutex
	// mentioned is when each channel last heard that @hi only listens.
	mentioned map[string]time.Time
	syncing   sync.Mutex
	// queued is each channel's events still to apply, in the order they
	// came; working says a channel's worker runs.
	queued  map[string][]func()
	working map[string]bool

	catch    chan struct{} // a catch-up now: the server connected again
	backfill chan struct{} // an app asked for more history
}

func newSlackIngest(source slackIngestSource, log io.Writer) *slackIngest {
	return &slackIngest{source: source, log: log, subs: map[string][]slackIngestSub{}, locks: map[string]*sync.Mutex{},
		queued: map[string][]func(){}, working: map[string]bool{},
		mentioned: map[string]time.Time{}, catch: make(chan struct{}, 1), backfill: make(chan struct{}, 1)}
}

// inOrder applies a channel's event after those that came before it.
// Each was a goroutine of its own, and whichever got the channel's lock
// first won: an edit a moment after its message could land first and be
// replaced by the older text, and a delete could come before its message,
// which then stayed in the log for good.
func (g *slackIngest) inOrder(channel string, work func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.queued[channel] = append(g.queued[channel], work)
	if g.working[channel] {
		return
	}
	g.working[channel] = true
	go func() {
		for {
			g.mu.Lock()
			queue := g.queued[channel]
			if len(queue) == 0 {
				delete(g.queued, channel)
				delete(g.working, channel)
				g.mu.Unlock()
				return
			}
			next := queue[0]
			g.queued[channel] = queue[1:]
			g.mu.Unlock()
			next()
		}
	}()
}

func (g *slackIngest) lock(channel string) func() {
	g.mu.Lock()
	lock := g.locks[channel]
	if lock == nil {
		lock = &sync.Mutex{}
		g.locks[channel] = lock
	}
	g.mu.Unlock()
	lock.Lock()
	return lock.Unlock
}

func (g *slackIngest) listeners(channel string) []slackIngestSub {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.subs[channel]
}

func (g *slackIngest) channels() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var channels []string
	for channel := range g.subs {
		channels = append(channels, channel)
	}
	sort.Strings(channels)
	return channels
}

func nudge(wake chan struct{}) {
	select {
	case wake <- struct{}{}:
	default:
	}
}

// catchUpNow has the recorder read every channel's history now.
func (g *slackIngest) catchUpNow() { nudge(g.catch) }

// slackIngestWelcome is @hi's first post in a channel an app records: so
// everyone there knows, in a friendly way.
func slackIngestWelcome(app, addedBy string) string {
	text := fmt.Sprintf(":wave: Hi there! I'm here to listen in and learn (I don't respond to messages here). I work for the *%s* app and take in what's said here, "+
		"so the app can help you with smart AI features: summaries, keeping track of things, search, and more.", app)
	if addedBy != "" {
		text += fmt.Sprintf("\n\n_%s added me for %s._", appMention(addedBy), app)
	}
	return text
}

func slackIngestGoodbye(app string) string {
	return fmt.Sprintf(":wave: The *%s* app doesn't listen here any more, so I stopped taking in this channel for it. Thanks for having me!", app)
}

// slackIngestOnlyListens is the answer to an @-mention in the channel.
func slackIngestOnlyListens(subs []slackIngestSub) string {
	var apps, where []string
	for _, sub := range subs {
		apps = append(apps, "*"+sub.App+"*")
		if sub.AppChannel != "" {
			where = append(where, "<#"+sub.AppChannel+">")
		}
	}
	text := ":zipper_mouth_face: I only listen in this channel, for " + strings.Join(apps, " and ") + "."
	if len(where) > 0 {
		text += " To talk to me, ask in " + strings.Join(where, " or ") + "."
	}
	return text
}

// sync takes the apps' ingestion channels as app.json has them now: @hi
// welcomes a new app in its channel and says goodbye for one that left,
// and a backfill starts when an app asks for older history.
func (g *slackIngest) sync(subs map[string][]slackIngestSub) {
	if !g.syncing.TryLock() {
		return
	}
	defer g.syncing.Unlock()
	g.mu.Lock()
	g.subs = subs
	g.mu.Unlock()
	channels := map[string]bool{}
	for channel := range subs {
		channels[channel] = true
	}
	// Channels an app recorded before, which no app records now.
	if entries, err := os.ReadDir(slackIngestRoot()); err == nil {
		for _, entry := range entries {
			if entry.IsDir() && slackChannelIDPattern.MatchString(entry.Name()) {
				channels[entry.Name()] = true
			}
		}
	}
	more, fresh := false, false
	for channel := range channels {
		known := len(loadSlackIngestChannel(channel).Apps)
		if g.syncChannel(channel, subs[channel], time.Now()) {
			more = true
		}
		fresh = fresh || len(loadSlackIngestChannel(channel).Apps) > known
	}
	// An app here again under a removed one's name is a new one.
	if entries, err := os.ReadDir(filepath.Join(slackIngestRoot(), "removed")); err == nil {
		for _, entry := range entries {
			if _, err := loadApp(entry.Name()); err == nil {
				os.Remove(slackIngestRemovedFile(entry.Name()))
			}
		}
	}
	if more {
		nudge(g.backfill)
	}
	// A channel just added is read from Slack now, not in 15 minutes.
	if fresh {
		g.catchUpNow()
	}
}

// syncChannel brings one channel's apps up to date; true when it has
// history to read.
func (g *slackIngest) syncChannel(channel string, subs []slackIngestSub, now time.Time) bool {
	defer g.lock(channel)()
	state := loadSlackIngestChannel(channel)
	if len(subs) == 0 && len(state.Apps) == 0 {
		return false
	}
	changed := false
	if state.Name == "" && len(subs) > 0 {
		if name, private, err := g.source.info(channel); err == nil {
			state.Name, state.Private, changed = name, private, true
		} else {
			state.Gone, changed = slackIngestGoneWords(err), true
		}
	}
	wanted := map[string]slackIngestSub{}
	for _, sub := range subs {
		wanted[sub.App] = sub
	}
	for app := range state.Apps {
		if _, still := wanted[app]; still {
			continue
		}
		if !slackIngestLeft(app) {
			continue
		}
		if state.Gone == "" {
			if _, err := g.source.post(channel, slackIngestGoodbye(app)); err != nil {
				fmt.Fprintf(g.log, "slack: saying goodbye in %s for %s: %v\n", channel, app, err)
			}
		}
		delete(state.Apps, app)
		changed = true
		fmt.Fprintf(g.log, "slack: %s stopped recording %s; its log stays\n", app, channel)
	}
	oldest := ""
	for _, sub := range subs {
		from, err := slackIngestFromTS(sub.From, sub.Added)
		if err != nil {
			from = appSlackTS(sub.Added)
		}
		if oldest == "" || appTSBefore(from, oldest) {
			oldest = from
		}
		if _, known := state.Apps[sub.App]; known {
			continue
		}
		listener := slackIngestListener{AddedBy: sub.AddedBy, Since: now}
		if state.Gone == "" {
			ts, err := g.source.post(channel, slackIngestWelcome(sub.App, sub.AddedBy))
			if err != nil {
				fmt.Fprintf(g.log, "slack: welcoming %s in %s: %v\n", sub.App, channel, err)
				if gone := slackIngestGoneWords(err); gone != "" {
					state.Gone = gone
				}
			}
			listener.Welcome = ts
		}
		state.Apps[sub.App] = listener
		changed = true
		fmt.Fprintf(g.log, "slack: %s records %s from %s\n", sub.App, channel, firstNonEmpty(sub.From, "now"))
	}
	more := false
	if oldest != "" && (state.From == "" || appTSBefore(oldest, state.From)) {
		state.From, changed = oldest, true
	}
	// History older than the log reaches, which an app asked for: read
	// it, on from where an earlier backfill stopped.
	if oldest != "" && len(subs) > 0 && appTSBefore(oldest, appSlackTS(now.Add(-slackIngestCatchBack))) {
		if state.Backfill.To == "" || appTSBefore(oldest, state.Backfill.To) {
			state.Backfill.To, state.Backfill.Done, changed = oldest, false, true
		}
		more = !state.Backfill.Done
	}
	if changed {
		if err := saveSlackIngestChannel(state); err != nil {
			fmt.Fprintf(g.log, "slack: %s: %v\n", channel, err)
		}
	}
	return more && state.Gone == ""
}

// slackChannelIDPattern is a channel's ID.
var slackChannelIDPattern = regexp.MustCompile(`^[CG][A-Z0-9]{6,}$`)

// slackIngestGoneWords says why hi can't read a channel, or "" when the
// error is another.
func slackIngestGoneWords(err error) string {
	text := fmt.Sprint(err)
	switch {
	case strings.Contains(text, "not_in_channel"), strings.Contains(text, "channel_not_found"):
		return "@" + appServerBotHandle + " is not in the channel. Invite it again: /invite @" + appServerBotHandle + "."
	case strings.Contains(text, "is_archived"):
		return "The channel is archived."
	}
	return ""
}

// take records an event in an ingestion channel; false when the event
// isn't one. The caller acks it.
func (g *slackIngest) take(request socketmode.Request) bool {
	if request.Type != "events_api" {
		return false
	}
	var payload struct {
		Event json.RawMessage `json:"event"`
	}
	if json.Unmarshal(request.Payload, &payload) != nil {
		return false
	}
	var event struct {
		Type      string        `json:"type"`
		Subtype   string        `json:"subtype"`
		Channel   string        `json:"channel"`
		TS        string        `json:"ts"`
		ThreadTS  string        `json:"thread_ts"`
		BotID     string        `json:"bot_id"`
		DeletedTS string        `json:"deleted_ts"`
		Message   slack.Message `json:"message"`
		Item      struct {
			Channel string `json:"channel"`
		} `json:"item"`
	}
	if json.Unmarshal(payload.Event, &event) != nil {
		return false
	}
	channel := firstNonEmpty(event.Channel, event.Item.Channel)
	subs := g.listeners(channel)
	if len(subs) == 0 {
		return false
	}
	switch {
	case event.Type == "app_mention" && event.BotID == "":
		go g.onlyListens(channel, firstNonEmpty(event.ThreadTS, event.TS), subs)
	case event.Type == "message" && strings.Contains(event.Subtype, "canvas"):
		go g.refreshCanvases(channel)
	case event.Type != "message", event.Subtype == "message_replied":
	case event.Subtype == "message_deleted":
		g.inOrder(channel, func() { g.remove(channel, event.DeletedTS) })
	case event.Subtype == "message_changed":
		message := event.Message
		g.inOrder(channel, func() { g.put(channel, message) })
	default:
		var message slack.Message
		json.Unmarshal(payload.Event, &message)
		g.inOrder(channel, func() { g.put(channel, message) })
	}
	return true
}

// onlyListens answers an @-mention, once an hour in a channel.
func (g *slackIngest) onlyListens(channel, thread string, subs []slackIngestSub) {
	g.mu.Lock()
	if time.Since(g.mentioned[channel]) < slackIngestMentionEvery {
		g.mu.Unlock()
		return
	}
	g.mentioned[channel] = time.Now()
	g.mu.Unlock()
	if _, err := g.source.postIn(channel, thread, slackIngestOnlyListens(subs)); err != nil {
		fmt.Fprintf(g.log, "slack: answering a mention in %s: %v\n", channel, err)
	}
}

// put logs a message, new or edited, with its files.
func (g *slackIngest) put(channel string, message slack.Message) {
	defer g.lock(channel)()
	if err := g.putLocked(channel, message); err != nil {
		fmt.Fprintf(g.log, "slack: recording %s: %v\n", channel, err)
	}
}

func (g *slackIngest) putLocked(channel string, message slack.Message) error {
	if message.Timestamp == "" {
		return nil
	}
	dir := slackIngestDir(channel)
	thread := ""
	if message.ThreadTimestamp != "" && message.ThreadTimestamp != message.Timestamp {
		thread = message.ThreadTimestamp
	}
	// Every file, whatever its size (decided, 5).
	if err := os.MkdirAll(filepath.Join(dir, "files"), 0o700); err != nil {
		return err
	}
	entry, ok := appChannelEntryUpTo(dir, message, thread, g.source, 0)
	if !ok {
		return nil
	}
	new, err := slackIngestPut(dir, entry)
	if err != nil || !new {
		return err
	}
	state := loadSlackIngestChannel(channel)
	state.Messages++
	for _, file := range entry.Files {
		if file.Path != "" {
			state.Files++
		}
	}
	if state.Newest == "" || appTSBefore(state.Newest, entry.TS) {
		state.Newest = entry.TS
	}
	if state.Oldest == "" || appTSBefore(entry.TS, state.Oldest) {
		state.Oldest = entry.TS
	}
	return saveSlackIngestChannel(state)
}

// remove takes a message deleted in Slack out of the log.
func (g *slackIngest) remove(channel, ts string) {
	if ts == "" {
		return
	}
	defer g.lock(channel)()
	gone, found, err := slackIngestDelete(slackIngestDir(channel), ts)
	if err != nil {
		fmt.Fprintf(g.log, "slack: deleting a message in %s: %v\n", channel, err)
		return
	}
	if !found {
		return
	}
	state := loadSlackIngestChannel(channel)
	state.Messages = max(0, state.Messages-1)
	for _, file := range gone.Files {
		if file.Path != "" {
			state.Files = max(0, state.Files-1)
		}
	}
	saveSlackIngestChannel(state)
}

// run catches up every channel each 15 minutes and when the server
// connects again, and reads the history apps asked for, until ctx ends.
func (g *slackIngest) run(ctx context.Context) {
	go g.backfills(ctx)
	for {
		for _, channel := range g.channels() {
			if ctx.Err() != nil {
				return
			}
			g.catchUp(channel, time.Now())
		}
		select {
		case <-ctx.Done():
			return
		case <-g.catch:
		case <-time.After(slackIngestCatchEvery):
		}
	}
}

// catchUp reads a channel's last three days, and the new replies in its
// threads, for what the events missed.
func (g *slackIngest) catchUp(channel string, now time.Time) {
	defer g.lock(channel)()
	state := loadSlackIngestChannel(channel)
	if len(state.Apps) == 0 {
		return
	}
	err := g.catchUpLocked(channel, &state, now)
	state = g.noteGone(channel, err)
	state.Checked = now
	if err == nil {
		state.Synced = now
	}
	if state.Gone == "" {
		if err := g.refreshCanvasesLocked(channel, &state); err != nil {
			fmt.Fprintf(g.log, "slack: the canvases of %s: %v\n", channel, err)
		}
	}
	if name, private, err := g.source.info(channel); err == nil {
		state.Name, state.Private = name, private
	}
	saveSlackIngestChannel(state)
	if err != nil && slackIngestGoneWords(err) == "" {
		fmt.Fprintf(g.log, "slack: catching up %s: %v\n", channel, err)
	}
}

// noteGone keeps in channel.json whether hi can read the channel, and
// says when @hi is back. It reads the state again: the catch-up wrote it.
func (g *slackIngest) noteGone(channel string, err error) slackIngestChannel {
	state := loadSlackIngestChannel(channel)
	gone := ""
	if err != nil {
		gone = slackIngestGoneWords(err)
		if gone == "" {
			gone = state.Gone // another error: as it was
		}
	}
	if gone != state.Gone {
		if gone == "" {
			fmt.Fprintf(g.log, "slack: %s can be read again\n", channel)
		} else {
			fmt.Fprintf(g.log, "slack: %s: %s\n", channel, gone)
		}
	}
	state.Gone = gone
	return state
}

func (g *slackIngest) catchUpLocked(channel string, state *slackIngestChannel, now time.Time) error {
	oldest := appSlackTS(now.Add(-slackIngestCatchBack))
	if state.From != "" && appTSBefore(oldest, state.From) {
		oldest = state.From
	}
	var watch appChannelState
	watchPath := filepath.Join(slackIngestDir(channel), slackIngestWatchFile)
	readJSONFile(watchPath, &watch)
	if watch.Threads == nil {
		watch.Threads = map[string]string{}
	}
	latest := ""
	var failed error
	for calls := 0; ; calls++ {
		if calls == slackIngestCatchPages {
			// Not all of it was read: the channel isn't said to be level
			// with Slack (Synced), as it was.
			failed = fmt.Errorf("more than %d pages are new; hi read the newest", slackIngestCatchPages)
			break
		}
		messages, more, err := g.source.page(channel, oldest, latest)
		if err != nil {
			return err
		}
		for _, message := range messages {
			if message.ThreadTimestamp != "" && message.ThreadTimestamp != message.Timestamp {
				continue // a reply also sent to the channel comes with its thread
			}
			if err := g.putLocked(channel, message); err != nil {
				failed = err
			}
			if latest == "" || appTSBefore(message.Timestamp, latest) {
				latest = message.Timestamp
			}
			if message.ReplyCount == 0 {
				continue
			}
			seen := watch.Threads[message.Timestamp]
			if seen != "" && !appTSBefore(seen, message.LatestReply) {
				continue
			}
			replies, err := g.source.replies(channel, message.Timestamp, seen)
			if err != nil {
				failed = err
				continue
			}
			for _, reply := range replies {
				if reply.Timestamp == message.Timestamp {
					continue
				}
				if err := g.putLocked(channel, reply); err != nil {
					failed = err
				}
			}
			watch.Threads[message.Timestamp] = message.LatestReply
		}
		if !more || len(messages) == 0 {
			break
		}
	}
	for thread := range watch.Threads {
		if appTSBefore(thread, oldest) {
			delete(watch.Threads, thread)
		}
	}
	if err := writeJSONFile(watchPath, watch, 0o600); err != nil {
		return err
	}
	return failed
}

// slackIngestCatchPages is the most pages one catch-up reads.
var slackIngestCatchPages = 20

// backfills reads the history apps asked for, one channel at a time.
func (g *slackIngest) backfills(ctx context.Context) {
	for {
		for _, channel := range g.channels() {
			g.backfillChannel(ctx, channel)
		}
		select {
		case <-ctx.Done():
			return
		case <-g.backfill:
		case <-time.After(slackIngestCatchEvery):
		}
	}
}

// backfillChannel reads a channel's history back to what an app asked
// for, a page at a time, newest first; it goes on from where it stopped
// after a restart.
func (g *slackIngest) backfillChannel(ctx context.Context, channel string) {
	for ctx.Err() == nil {
		unlock := g.lock(channel)
		state := loadSlackIngestChannel(channel)
		backfill := state.Backfill
		unlock()
		if backfill.To == "" || backfill.Done || state.Gone != "" || len(state.Apps) == 0 {
			return
		}
		oldest := backfill.To
		if oldest == "0" {
			oldest = ""
		}
		messages, more, err := g.source.page(channel, oldest, backfill.Reached)
		if wait, limited := slackRetryAfter(err); limited {
			if !slackIngestSleep(ctx, wait) {
				return
			}
			continue
		}
		if err != nil {
			unlock := g.lock(channel)
			saveSlackIngestChannel(g.noteGone(channel, err))
			unlock()
			fmt.Fprintf(g.log, "slack: reading the history of %s: %v\n", channel, err)
			return
		}
		calls := 1
		reached := backfill.Reached
		for _, message := range messages {
			if ctx.Err() != nil {
				return
			}
			if message.ThreadTimestamp != "" && message.ThreadTimestamp != message.Timestamp {
				continue
			}
			unlock := g.lock(channel)
			err := g.putLocked(channel, message)
			unlock()
			if err != nil {
				fmt.Fprintf(g.log, "slack: recording %s: %v\n", channel, err)
			}
			if reached == "" || appTSBefore(message.Timestamp, reached) {
				reached = message.Timestamp
			}
			if message.ReplyCount == 0 {
				continue
			}
			if !slackIngestSleep(ctx, slackIngestPace) {
				return
			}
			replies, err := g.source.replies(channel, message.Timestamp, "")
			calls++
			if wait, limited := slackRetryAfter(err); limited {
				if !slackIngestSleep(ctx, wait) {
					return
				}
				replies, err = g.source.replies(channel, message.Timestamp, "")
				calls++
			}
			if err != nil {
				fmt.Fprintf(g.log, "slack: reading a thread in %s: %v\n", channel, err)
				continue
			}
			unlock = g.lock(channel)
			for _, reply := range replies {
				if reply.Timestamp != message.Timestamp {
					if err := g.putLocked(channel, reply); err != nil {
						fmt.Fprintf(g.log, "slack: recording %s: %v\n", channel, err)
					}
				}
			}
			unlock()
		}
		unlock = g.lock(channel)
		state = loadSlackIngestChannel(channel)
		if state.Backfill.To == backfill.To {
			if state.Backfill.Started.IsZero() {
				state.Backfill.Started = time.Now()
			}
			state.Backfill.Reached = reached
			state.Backfill.Calls += calls
			if !more || len(messages) == 0 {
				state.Backfill.Done, state.Backfill.Finished = true, time.Now()
				fmt.Fprintf(g.log, "slack: read the history of %s: %d messages in the log\n", channel, state.Messages)
			}
			saveSlackIngestChannel(state)
		}
		done := state.Backfill.Done
		unlock()
		if done || !slackIngestSleep(ctx, slackIngestPace) {
			return
		}
	}
}

// slackRetryAfter says how long Slack asked to wait, when it refused a
// call for its rate limit.
func slackRetryAfter(err error) (time.Duration, bool) {
	var limited *slack.RateLimitedError
	if errors.As(err, &limited) {
		return max(limited.RetryAfter, time.Second), true
	}
	return 0, false
}

func slackIngestSleep(ctx context.Context, wait time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(wait):
		return true
	}
}
