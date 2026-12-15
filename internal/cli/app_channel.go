package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
)

// The lead answers only in threads someone @-mentioned it in, or that it
// started, but it should know
// everything said in its channel: a link someone found, a video, a wish
// in passing. Hermes drops the messages that don't mention it, so the
// broker keeps the channel's log itself, from the host with the bot's
// token, in channel/: a JSON line per message, a file per day, and the
// files people share. The lead reads it with hi app channel, and a
// Hermes cron job (channel-watch) has it read what's new and keep what
// matters in its memory.

const (
	appChannelEvery   = 2 * time.Minute
	appChannelBack    = 14 * 24 * time.Hour // how far back threads are followed, and the first log reaches
	appChannelMaxFile = 2 << 30             // a file shared in the channel; Hermes takes 20 MB

	appChannelJob    = "channel-watch"
	appChannelScript = "channel-watch.sh"
)

// appChannelInBox is the log in the lead's box; tests move it.
var appChannelInBox = "/team/channel"

// appChannelMessage is a line of channel/<day>.jsonl.
type appChannelMessage struct {
	TS     string `json:"ts"`
	Thread string `json:"thread,omitempty"` // the thread's first message, for a reply
	User   string `json:"user,omitempty"`
	Name   string `json:"name"`
	Bot    bool   `json:"bot,omitempty"` // a bot's, such as the lead's
	Text   string `json:"text"`
	// Edited is when the message was last edited, as Slack's ts.
	Edited string           `json:"edited,omitempty"`
	Files  []appChannelFile `json:"files,omitempty"`
	// Web is set on hi's copy of a message from the app's chat.
	Web *appChannelWeb `json:"web,omitempty"`
}

// appChannelWeb says which web chat a message was copied from.
type appChannelWeb struct {
	Conversation string `json:"conversation"`
	Person       string `json:"person,omitempty"`
	From         string `json:"from"` // person or lead; feedback for feedback
}

type appChannelFile struct {
	// ID is Slack's (F…), for an ingestion channel's read API
	// (slack_ingest.go).
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
	Type string `json:"type,omitempty"`
	Size int    `json:"size,omitempty"`
	Path string `json:"path,omitempty"` // under channel/, when it was downloaded
	Link string `json:"link,omitempty"` // Slack's page for it, for people
}

// appChannelState is channel/.watch.json: how far the log goes.
type appChannelState struct {
	Latest  string            `json:"latest,omitempty"`  // the newest message outside threads
	Threads map[string]string `json:"threads,omitempty"` // a thread's first message → its newest reply logged
}

// appChannelReader is what logging a message needs of Slack: who wrote
// it, and its files.
type appChannelReader interface {
	userName(id string) string
	download(url string, w io.Writer) error
}

// appChannelSource is Slack; tests replace it.
type appChannelSource interface {
	history(channel, oldest string) ([]slack.Message, error)
	replies(channel, thread, oldest string) ([]slack.Message, error)
	userName(id string) string
	download(url string, w io.Writer) error
	// post returns the message's timestamp, which update and permalink take.
	post(channel, text string) (string, error)
	// postIn replies in a thread.
	postIn(channel, thread, text string) (string, error)
	// upload shares a file in a thread, titled title.
	upload(channel, thread, path, title string) error
	update(channel, ts, text string) error
	// postButtons posts text with buttons under it, which the team's lead
	// hears clicked (hi's plugin for it, helper/hermes); settle puts text
	// in their place.
	postButtons(channel, text string, buttons []appSlackButton) (string, error)
	// redraw puts new text and buttons on a post postButtons made.
	redraw(channel, ts, text string, buttons []appSlackButton) error
	settle(channel, ts, text string) error
	permalink(channel, ts string) (string, error)
	// dm sends a person a direct message from the team's bot; update
	// changes it later, with the channel it returns.
	dm(user, text string) (channel, ts string, err error)
	// inChannel says whether someone is a member of the channel, and
	// members lists the people in it: not bots and apps, such as the
	// team's own lead.
	inChannel(channel, user string) bool
	members(channel string) ([]string, error)
}

type liveAppChannel struct {
	api   *slack.Client
	token string
	// mu guards names and bots: the channel's watch and the broker's
	// handlers ask at once.
	mu    sync.Mutex
	names map[string]string
	bots  map[string]bool // bots, apps, and deactivated accounts
	// dmApp names the app at the top of each DM, when the bot is the
	// server's, whose DM with a person every app shares
	// (hi_slack_one_app.md).
	dmApp string
	// app is the app whose bot this is, when known: its ops channel's
	// notices are a short line and a thread, and in the server's ops feed
	// they name the app (app_ops_feed.go).
	app string
}

func newLiveAppChannel(botToken string) *liveAppChannel {
	return &liveAppChannel{api: newSlackClient(botToken), token: botToken, names: map[string]string{}, bots: map[string]bool{}}
}

// appLiveChannel is an app's Slack, as its bot.
func appLiveChannel(config appConfig, botToken string) *liveAppChannel {
	l := newLiveAppChannel(botToken)
	l.app = config.Name
	l.dmApp = config.Name
	return l
}

// opsOf says whether channel is the app's ops channel, and the server's
// ops feed; read at each post, as either can change while the broker
// runs.
func (l *liveAppChannel) opsOf(channel string) (ops, feed bool) {
	if l.app == "" {
		return false, false
	}
	config, err := loadApp(l.app)
	if err != nil {
		return false, false
	}
	// The server's ops feed, where an incident for the machine goes even
	// when the app has an ops channel of its own: a line that names the
	// app, its thread the app's.
	if feed := appServerOpsFeed(); feed != "" && channel == feed && channel != config.Channel && appUsesServerSlack(config) {
		return true, true
	}
	if config.OpsChannel == "" || config.OpsChannel == config.Channel || channel != config.OpsChannel {
		return false, false
	}
	return true, appOnOpsFeed(config)
}

func (l *liveAppChannel) history(channel, oldest string) ([]slack.Message, error) {
	var all []slack.Message
	cursor := ""
	for page := 0; page < 20; page++ {
		response, err := l.api.GetConversationHistory(&slack.GetConversationHistoryParameters{ChannelID: channel, Oldest: oldest, Limit: 200, Cursor: cursor})
		if err != nil {
			return all, err
		}
		all = append(all, response.Messages...)
		if !response.HasMore || response.ResponseMetaData.NextCursor == "" {
			break
		}
		cursor = response.ResponseMetaData.NextCursor
	}
	return all, nil
}

func (l *liveAppChannel) replies(channel, thread, oldest string) ([]slack.Message, error) {
	var all []slack.Message
	cursor := ""
	for page := 0; page < 20; page++ {
		messages, more, next, err := l.api.GetConversationReplies(&slack.GetConversationRepliesParameters{ChannelID: channel, Timestamp: thread, Oldest: oldest, Limit: 200, Cursor: cursor})
		if err != nil {
			return all, err
		}
		all = append(all, messages...)
		if !more || next == "" {
			break
		}
		cursor = next
	}
	return all, nil
}

func (l *liveAppChannel) userName(id string) string {
	l.mu.Lock()
	name, ok := l.names[id]
	l.mu.Unlock()
	if ok {
		return name
	}
	name = id
	user, err := l.api.GetUserInfo(id) // outside the lock: Slack can be slow
	l.mu.Lock()
	defer l.mu.Unlock()
	if err == nil {
		name = firstNonEmpty(user.Profile.DisplayName, user.RealName, user.Name, id)
		l.bots[id] = user.IsBot || user.IsAppUser || user.Deleted || id == "USLACKBOT"
	}
	l.names[id] = name
	return name
}

// isBot says whether an ID userName has looked up is a bot's.
func (l *liveAppChannel) isBot(id string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.bots[id]
}

func (l *liveAppChannel) download(url string, w io.Writer) error {
	return newSlackFileClient(l.token).GetFile(url, w)
}

func (l *liveAppChannel) post(channel, text string) (string, error) {
	if ops, feed := l.opsOf(channel); ops {
		return appPostOps(appOpsPoster{
			post: func(text string) (string, error) { return l.postRaw(channel, text) },
			postIn: func(thread, text string) error {
				_, err := l.postIn(channel, thread, text)
				return err
			},
		}, l.app, feed, text)
	}
	return l.postRaw(channel, text)
}

func (l *liveAppChannel) postRaw(channel, text string) (string, error) {
	_, ts, err := l.api.PostMessage(channel, slack.MsgOptionText(text, false), slack.MsgOptionDisableLinkUnfurl())
	return ts, err
}

func (l *liveAppChannel) postIn(channel, thread, text string) (string, error) {
	_, ts, err := l.api.PostMessage(channel, slack.MsgOptionText(text, false), slack.MsgOptionTS(thread), slack.MsgOptionDisableLinkUnfurl())
	return ts, err
}

// appUploadName is a file's name in Slack: its own, but for the helper's
// uploads, which are kept as <message>-<name> in a web …-files folder.
// An Antigravity run's hero-banner.png stays that.
func appUploadName(path string) string {
	name := filepath.Base(path)
	if strings.HasSuffix(filepath.Base(filepath.Dir(path)), "-files") {
		if number, rest, ok := strings.Cut(name, "-"); ok && rest != "" && strings.Trim(number, "0123456789") == "" {
			return rest
		}
	}
	return name
}

func (l *liveAppChannel) upload(channel, thread, path, title string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	_, err = newSlackFileClient(l.token).UploadFileV2(slack.UploadFileV2Parameters{Channel: channel, ThreadTimestamp: thread, File: path, FileSize: int(info.Size()),
		Filename: appUploadName(path), Title: title})
	return err
}

func (l *liveAppChannel) update(channel, ts, text string) error {
	_, _, _, err := l.api.UpdateMessage(channel, ts, slack.MsgOptionText(text, false))
	return err
}

// appSlackButton is a button on a message: what the lead's plugin hears
// (its action ID and value), and what it says.
type appSlackButton struct {
	Action, Value, Label string
	Primary              bool
	// Confirm, when set, is what Slack asks before the click counts.
	Confirm string
}

func (l *liveAppChannel) postButtons(channel, text string, buttons []appSlackButton) (string, error) {
	_, feed := l.opsOf(channel)
	if feed {
		text = appOpsHead(l.app, text)
	}
	_, ts, err := l.api.PostMessage(channel, slack.MsgOptionText(text, false), slack.MsgOptionDisableLinkUnfurl(), slackButtonBlocks(text, buttons))
	if err == nil && feed {
		appNoteOpsThread(l.app, ts)
	}
	return ts, err
}

func (l *liveAppChannel) redraw(channel, ts, text string, buttons []appSlackButton) error {
	if _, feed := l.opsOf(channel); feed {
		text = appOpsHead(l.app, text)
	}
	_, _, _, err := l.api.UpdateMessage(channel, ts, slack.MsgOptionText(text, false), slackButtonBlocks(text, buttons))
	return err
}

// slackButtonBlocks is text with buttons under it.
func slackButtonBlocks(text string, buttons []appSlackButton) slack.MsgOption {
	var elements []slack.BlockElement
	for _, b := range buttons {
		style := slack.Style("")
		if b.Primary {
			style = slack.StylePrimary
		}
		button := slackButton(b.Action, b.Value, b.Label, style)
		if b.Confirm != "" {
			button = button.WithConfirm(slack.NewConfirmationBlockObject(slackPlain("Sure?"), slackText(b.Confirm), slackPlain(b.Label), slackPlain("Not now")))
		}
		elements = append(elements, button)
	}
	return slack.MsgOptionBlocks(slack.NewSectionBlock(slackText(text), nil, nil), slack.NewActionBlock("", elements...))
}

func (l *liveAppChannel) settle(channel, ts, text string) error {
	if _, feed := l.opsOf(channel); feed {
		text = appOpsHead(l.app, text)
	}
	_, _, _, err := l.api.UpdateMessage(channel, ts, slack.MsgOptionText(text, false), slack.MsgOptionBlocks(slack.NewSectionBlock(slackText(text), nil, nil)))
	return err
}

func (l *liveAppChannel) dm(user, text string) (string, string, error) {
	im, _, _, err := l.api.OpenConversation(&slack.OpenConversationParameters{Users: []string{user}, ReturnIM: true})
	if err != nil {
		return "", "", err
	}
	if l.dmApp != "" {
		text = "*" + l.dmApp + "* · " + text
	}
	_, ts, err := l.api.PostMessage(im.ID, slack.MsgOptionText(text, false), slack.MsgOptionDisableLinkUnfurl())
	return im.ID, ts, err
}

func (l *liveAppChannel) inChannel(channel, user string) bool {
	cursor := ""
	for page := 0; page < 50; page++ {
		members, next, err := l.api.GetUsersInConversation(&slack.GetUsersInConversationParameters{ChannelID: channel, Cursor: cursor, Limit: 1000})
		if err != nil {
			return false
		}
		if slices.Contains(members, user) {
			return true
		}
		if next == "" {
			return false
		}
		cursor = next
	}
	return false
}

func (l *liveAppChannel) members(channel string) ([]string, error) {
	var all []string
	cursor := ""
	for page := 0; page < 50; page++ {
		members, next, err := l.api.GetUsersInConversation(&slack.GetUsersInConversationParameters{ChannelID: channel, Cursor: cursor, Limit: 1000})
		if err != nil {
			return nil, err
		}
		for _, id := range members {
			if l.userName(id); !l.isBot(id) {
				all = append(all, id)
			}
		}
		if next == "" {
			break
		}
		cursor = next
	}
	return all, nil
}

func (l *liveAppChannel) permalink(channel, ts string) (string, error) {
	return l.api.GetPermalink(&slack.PermalinkParameters{Channel: channel, Ts: ts})
}

// appChannelMu keeps one poll at a time: the watch's and the broker's,
// when it checks an approval that may not be logged yet.
var appChannelMu sync.Mutex

func appChannelDir(team string) string { return filepath.Join(appDir(team), "channel") }

// appWatchChannel logs the channel until done is closed.
func appWatchChannel(done <-chan struct{}, team, channel string, source appChannelSource, stderr io.Writer) {
	last := ""
	for {
		err := appPollChannel(team, channel, source, time.Now())
		// Each new problem once in the journal, not every two minutes.
		if message := fmt.Sprint(err); err != nil && message != last {
			fmt.Fprintf(stderr, "hi: logging the channel: %v\n", err)
			last = message
		} else if err == nil {
			last = ""
		}
		select {
		case <-done:
			return
		case <-time.After(appChannelEvery):
		}
	}
}

// appPollChannel adds what's new in the channel to its log: messages, the
// replies in threads up to two weeks old, and the files shared in them.
func appPollChannel(team, channel string, source appChannelSource, now time.Time) error {
	appChannelMu.Lock()
	defer appChannelMu.Unlock()
	config, _ := loadApp(team)
	dir := appChannelLogDir(team, config, channel)
	if err := os.MkdirAll(filepath.Join(dir, "files"), 0o700); err != nil {
		return err
	}
	var state appChannelState
	readJSONFile(filepath.Join(dir, ".watch.json"), &state)
	if state.Threads == nil {
		state.Threads = map[string]string{}
	}
	oldest := appSlackTS(now.Add(-appChannelBack))
	messages, err := source.history(channel, oldest)
	if err != nil {
		return err
	}
	if channel == config.OpsChannel && appOnOpsFeed(config) {
		// The server's ops feed: the app's own threads, not other apps'.
		own := readOpsThreads(appOpsThreadsPath(team), now)
		kept := messages[:0]
		for _, message := range messages {
			if own[message.Timestamp] || own[message.ThreadTimestamp] {
				kept = append(kept, message)
			}
		}
		messages = kept
	}
	sort.Slice(messages, func(i, j int) bool { return appTSBefore(messages[i].Timestamp, messages[j].Timestamp) })
	var logged []appChannelMessage
	for _, message := range messages {
		// A reply also sent to the channel comes with its thread.
		if message.ThreadTimestamp != "" && message.ThreadTimestamp != message.Timestamp {
			continue
		}
		if appTSBefore(state.Latest, message.Timestamp) {
			if entry, ok := appChannelEntry(dir, message, "", source); ok {
				logged = append(logged, entry)
			}
			state.Latest = message.Timestamp
		} else {
			appChannelFetchMissed(dir, message, source) // what fails, the next poll tries again
		}
	}
	var failed error
	for _, message := range messages {
		if message.ReplyCount == 0 {
			continue
		}
		thread := message.Timestamp
		seen := firstNonEmpty(state.Threads[thread], thread)
		if !appTSBefore(seen, message.LatestReply) {
			continue
		}
		replies, err := source.replies(channel, thread, seen)
		if err != nil {
			failed = err
			continue
		}
		sort.Slice(replies, func(i, j int) bool { return appTSBefore(replies[i].Timestamp, replies[j].Timestamp) })
		for _, reply := range replies {
			if reply.Timestamp == thread || !appTSBefore(seen, reply.Timestamp) {
				continue
			}
			if entry, ok := appChannelEntry(dir, reply, thread, source); ok {
				logged = append(logged, entry)
			}
			seen = reply.Timestamp
		}
		state.Threads[thread] = seen
	}
	for thread := range state.Threads {
		if appTSBefore(thread, oldest) {
			delete(state.Threads, thread)
		}
	}
	if len(logged) > 0 {
		mirrored := appWebMirrored(team)
		for i := range logged {
			if web, ok := mirrored[logged[i].TS]; ok {
				logged[i].Web = &web
			}
		}
	}
	if err := appAppendChannel(dir, logged); err != nil {
		return err
	}
	if err := appTakeFeedbackAnswers(team, logged); err != nil {
		failed = err
	}
	if err := writeJSONFile(filepath.Join(dir, ".watch.json"), state, 0o600); err != nil {
		return err
	}
	return failed
}

// appChannelSkip are the messages that say nothing: joins, leaves, topic
// changes, and the like.
var appChannelSkip = map[string]bool{
	"channel_join": true, "channel_leave": true, "channel_topic": true, "channel_purpose": true,
	"channel_name": true, "group_join": true, "group_leave": true, "bot_add": true, "bot_remove": true,
	"pinned_item": true, "unpinned_item": true, "message_deleted": true,
}

func appChannelEntry(dir string, message slack.Message, thread string, source appChannelReader) (appChannelMessage, bool) {
	return appChannelEntryUpTo(dir, message, thread, source, appChannelMaxFile)
}

// appChannelEntryUpTo is a message's line, with its files downloaded up
// to maxFile bytes each; 0 downloads every file, whatever its size.
func appChannelEntryUpTo(dir string, message slack.Message, thread string, source appChannelReader, maxFile int) (appChannelMessage, bool) {
	if appChannelSkip[message.SubType] {
		return appChannelMessage{}, false
	}
	entry := appChannelMessage{TS: message.Timestamp, Thread: thread, User: message.User,
		Bot: message.BotID != "" || message.SubType == "bot_message"}
	switch {
	case message.User != "":
		entry.Name = source.userName(message.User)
	default:
		entry.Name = message.Username
		if entry.Name == "" && message.BotProfile != nil {
			entry.Name = message.BotProfile.Name
		}
		entry.Name = firstNonEmpty(entry.Name, "a bot")
	}
	entry.Text = appSlackText(message.Text, source)
	if message.Edited != nil {
		entry.Edited = message.Edited.Timestamp
	}
	for _, file := range message.Files {
		shared := appChannelFile{ID: file.ID, Name: firstNonEmpty(file.Name, file.Title, file.ID), Type: file.Mimetype, Size: file.Size, Link: file.Permalink}
		if url := firstNonEmpty(file.URLPrivateDownload, file.URLPrivate); url != "" && (maxFile <= 0 || file.Size <= maxFile) {
			path := appChannelFilePath(file)
			if appDownload(source, url, filepath.Join(dir, path)) == nil {
				shared.Path = path
			}
		}
		entry.Files = append(entry.Files, shared)
	}
	if entry.Text == "" && len(entry.Files) == 0 {
		return entry, false
	}
	return entry, true
}

// appChannelFilePath is where a shared file goes, under channel/.
func appChannelFilePath(file slack.File) string {
	path := filepath.Join("files", file.ID+"-"+appSafeFileName(firstNonEmpty(file.Name, file.Title, file.ID)))
	// A canvas shared in a message downloads as HTML.
	if file.Filetype == "quip" && filepath.Ext(path) == "" {
		path += ".html"
	}
	return path
}

// appChannelFetchMissed downloads the files of a message already logged
// that its line went without: one over the limit before hi 2.6.332 (50
// MB), or a download that failed. Its line then gets their paths.
func appChannelFetchMissed(dir string, message slack.Message, source appChannelReader) error {
	got := map[string]string{}
	for _, file := range message.Files {
		url := firstNonEmpty(file.URLPrivateDownload, file.URLPrivate)
		if url == "" || file.Size > appChannelMaxFile {
			continue
		}
		// Downloaded already, its line may still lack the path: set it.
		path := appChannelFilePath(file)
		if err := appDownload(source, url, filepath.Join(dir, path)); err != nil {
			return err
		}
		got[file.ID] = path
	}
	if len(got) == 0 {
		return nil
	}
	return appChannelSetPaths(dir, message.Timestamp, got)
}

// appChannelSetPaths gives a logged message's files the paths they were
// downloaded to, by their IDs, in its day's file.
func appChannelSetPaths(dir, ts string, paths map[string]string) error {
	day := filepath.Join(dir, appTSTime(ts).Local().Format("2006-01-02")+".jsonl")
	data, err := os.ReadFile(day)
	if err != nil {
		return err
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	changed := false
	for i, line := range lines {
		var entry appChannelMessage
		if json.Unmarshal([]byte(line), &entry) != nil || entry.TS != ts || entry.Thread != "" {
			continue
		}
		for j, file := range entry.Files {
			for id, path := range paths {
				// Older lines have no ID; their link has it.
				if file.Path == "" && (file.ID == id || file.ID == "" && strings.Contains(file.Link, "/"+id+"/")) {
					entry.Files[j].ID, entry.Files[j].Path = id, path
					changed = true
				}
			}
		}
		out, _ := json.Marshal(entry)
		lines[i] = string(out)
	}
	if !changed {
		return nil
	}
	return writeFileAtomic(day, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
}

func appDownload(source appChannelReader, url, path string) error {
	if fileExists(path) {
		return nil
	}
	file, err := os.OpenFile(path+".part", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	err = source.download(url, file)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path + ".part")
		return err
	}
	return os.Rename(path+".part", path)
}

var appUnsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func appSafeFileName(name string) string {
	name = strings.Trim(appUnsafeName.ReplaceAllString(name, "_"), "._")
	if len(name) > 80 {
		name = name[len(name)-80:]
	}
	return firstNonEmpty(name, "file")
}

func appAppendChannel(dir string, messages []appChannelMessage) error {
	files := map[string]*os.File{}
	defer func() {
		for _, file := range files {
			file.Close()
		}
	}()
	for _, message := range messages {
		day := appTSTime(message.TS).Local().Format("2006-01-02")
		file := files[day]
		if file == nil {
			var err error
			if file, err = os.OpenFile(filepath.Join(dir, day+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err != nil {
				return err
			}
			files[day] = file
		}
		data, _ := json.Marshal(message)
		if _, err := file.Write(append(data, '\n')); err != nil {
			return err
		}
	}
	return nil
}

var appSlackMarkup = regexp.MustCompile(`<([^<>|]+)(?:\|([^<>]*))?>`)

// appSlackText turns Slack's markup into plain text: <@U1> is @Name,
// <#C1|name> is #name, and <url|label> is label (url).
func appSlackText(text string, source appChannelReader) string {
	text = appSlackMarkup.ReplaceAllStringFunc(text, func(markup string) string {
		parts := appSlackMarkup.FindStringSubmatch(markup)
		target, label := parts[1], parts[2]
		switch {
		case strings.HasPrefix(target, "@"):
			return "@" + firstNonEmpty(label, source.userName(target[1:]))
		case strings.HasPrefix(target, "#"):
			return "#" + firstNonEmpty(label, target[1:])
		case strings.HasPrefix(target, "!"):
			return "@" + strings.TrimPrefix(firstNonEmpty(label, target[1:]), "@")
		case label != "" && label != target:
			return label + " (" + target + ")"
		}
		return target
	})
	return strings.TrimSpace(strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&").Replace(text))
}

func appSlackTS(t time.Time) string {
	return fmt.Sprintf("%d.%06d", t.Unix(), t.Nanosecond()/1000)
}

func appTSTime(ts string) time.Time {
	seconds, _ := strconv.ParseFloat(ts, 64)
	return time.Unix(int64(seconds), int64((seconds-float64(int64(seconds)))*1e9))
}

// appTSBefore says whether Slack timestamp a comes before b; "" is before
// everything.
func appTSBefore(a, b string) bool {
	if a == "" || b == "" {
		return a == "" && b != ""
	}
	secondsA, fractionA, _ := strings.Cut(a, ".")
	secondsB, fractionB, _ := strings.Cut(b, ".")
	if len(secondsA) != len(secondsB) {
		return len(secondsA) < len(secondsB)
	}
	if secondsA != secondsB {
		return secondsA < secondsB
	}
	return fractionA < fractionB
}

// ---------------------------------------------------------------------------
// hi app channel: reading the log

// runAppChannel prints the log: in the lead's box from /team/channel, on
// the host for a team by name.
func runAppChannel(args []string, stdout io.Writer) error {
	dir, seenPath := "", ""
	var since time.Duration = 24 * time.Hour
	newOnly, ids := false, false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--new":
			newOnly = true
		case args[i] == "--ids":
			ids = true
		case args[i] == "--since" && i+1 < len(args):
			duration, err := parseAppSince(args[i+1])
			if err != nil {
				return err
			}
			since = duration
			i++
		case !strings.HasPrefix(args[i], "-") && dir == "":
			if _, err := loadApp(args[i]); err != nil {
				return err
			}
			dir = appChannelDir(args[i])
		default:
			return usageError{"usage: hi app channel [<name>] [--since 2h | --new] [--ids]"}
		}
	}
	if dir == "" {
		if !fileExists(appChannelInBox) {
			return usageError{"usage: hi app channel <name> [--since 2h]"}
		}
		dir = appChannelInBox
		home, _ := os.UserHomeDir()
		seenPath = filepath.Join(firstNonEmpty(home, "/box/home"), ".hi-team-channel-seen")
	} else if newOnly {
		return errors.New("--new is the lead's: it remembers what the lead has read")
	}
	after := appSlackTS(time.Now().Add(-since))
	if newOnly {
		after = "0"
		if data, err := os.ReadFile(seenPath); err == nil {
			after = strings.TrimSpace(string(data))
		}
	}
	messages, err := readAppChannel(dir, after)
	if err != nil {
		return err
	}
	shown := messages
	if newOnly {
		// The lead was in the app's chats it copied here.
		shown = nil
		for _, message := range messages {
			if message.Web == nil {
				shown = append(shown, message)
			}
		}
	}
	printAppChannel(shown, dir, ids, stdout)
	if newOnly && len(messages) > 0 {
		latest := after
		for _, message := range messages {
			if appTSBefore(latest, message.TS) {
				latest = message.TS
			}
		}
		return os.WriteFile(seenPath, []byte(latest+"\n"), 0o600)
	}
	if !newOnly && len(messages) == 0 {
		fmt.Fprintln(stdout, "Nothing was said in that time.")
	}
	return nil
}

func parseAppSince(text string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(text, "d"); ok {
		if n, err := strconv.Atoi(days); err == nil && n > 0 {
			return time.Duration(n) * 24 * time.Hour, nil
		}
	}
	duration, err := time.ParseDuration(text)
	if err != nil || duration <= 0 {
		return 0, fmt.Errorf("--since takes a time such as 30m, 2h, or 3d, not %q", text)
	}
	return duration, nil
}

// readAppChannel reads the messages logged after Slack timestamp after.
func readAppChannel(dir, after string) ([]appChannelMessage, error) {
	days, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil {
		return nil, err
	}
	sort.Strings(days)
	from := appTSTime(after).Local().AddDate(0, 0, -1).Format("2006-01-02")
	var messages []appChannelMessage
	for _, day := range days {
		if strings.TrimSuffix(filepath.Base(day), ".jsonl") < from {
			continue
		}
		data, err := os.ReadFile(day)
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(string(data), "\n") {
			var message appChannelMessage
			if json.Unmarshal([]byte(line), &message) == nil && message.TS != "" && appTSBefore(after, message.TS) {
				messages = append(messages, message)
			}
		}
	}
	sort.SliceStable(messages, func(i, j int) bool { return appTSBefore(messages[i].TS, messages[j].TS) })
	return messages, nil
}

func printAppChannel(messages []appChannelMessage, dir string, ids bool, w io.Writer) {
	names := map[string]string{}
	for _, message := range messages {
		names[message.TS] = message.Name
	}
	lastDay := ""
	for _, message := range messages {
		at := appTSTime(message.TS).Local()
		if day := at.Format("Mon 2 Jan 2006"); day != lastDay {
			fmt.Fprintf(w, "— %s —\n", day)
			lastDay = day
		}
		who := message.Name
		if message.Thread != "" {
			started := appTSTime(message.Thread).Local().Format("Jan 2 15:04")
			if name := names[message.Thread]; name != "" {
				who += fmt.Sprintf(", in %s's thread from %s", name, started)
			} else {
				who += ", in a thread from " + started
			}
		}
		if ids {
			who += " [" + message.TS + "]"
		}
		fmt.Fprintf(w, "%s  %s: %s\n", at.Format("15:04"), who, strings.ReplaceAll(message.Text, "\n", "\n       "))
		for _, file := range message.Files {
			where := firstNonEmpty(file.Link, "not downloaded")
			if file.Path != "" {
				where = filepath.Join(dir, file.Path)
			}
			fmt.Fprintf(w, "       [file: %s, %s, %s: %s]\n", file.Name, firstNonEmpty(file.Type, "unknown type"), formatAppSize(file.Size), where)
		}
	}
}

func formatAppSize(size int) string {
	switch {
	case size >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(size)/(1<<30))
	case size >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(size)/(1<<20))
	case size >= 1<<10:
		return fmt.Sprintf("%d KB", size>>10)
	}
	return fmt.Sprintf("%d bytes", size)
}
