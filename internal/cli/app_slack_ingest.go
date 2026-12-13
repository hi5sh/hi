package cli

// An app's ingestion channels (docs/specs/approved/hi_slack_ingest.md),
// as owners add and remove them, and as the app reads them: the dev page's
// Knowledge view, hi app knowledge (hi app slack ingest), $HI_KNOWLEDGE_URL
// ($HI_SLACK_URL) in the app's boxes, and hi dev knowledge (hi dev slack)
// in the dev box. The server records them (slack_ingest.go). They are the
// first of the app's knowledge's sources (hi_knowledge.md).

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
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
	"text/tabwriter"
	"time"
	"unicode/utf8"
)

const (
	// appSlackIngestPath is where the slot's socket, and the dev box's,
	// serve the app's ingestion channels; appKnowledgePath is its name
	// since the knowledge (hi_knowledge.md). Both serve the same.
	appSlackIngestPath = "/hi/slack"
	appKnowledgePath   = "/hi/knowledge"
	// appSlackIngestMaxRead is the most messages one read gives.
	appSlackIngestMaxRead = 5000
	// appSlackIngestDevFile is the largest file hi dev knowledge file fetches:
	// it comes as base64 in JSON.
	appSlackIngestDevFile = 100 << 20
)

// appSlackIngestURL is $HI_SLACK_URL in an app's box, and
// appKnowledgeURL $HI_KNOWLEDGE_URL: the same API.
var (
	appSlackIngestURL = fmt.Sprintf("http://127.0.0.1:%d%s", appBoxModelsPort, appSlackIngestPath)
	appKnowledgeURL   = fmt.Sprintf("http://127.0.0.1:%d%s", appBoxModelsPort, appKnowledgePath)
	// appModelsURL is $HI_MODELS_URL in the dev box: the org's own models.
	appModelsURL = fmt.Sprintf("http://127.0.0.1:%d/api/v1", appBoxModelsPort)
)

// appKnowledgeRest is a read's path without its prefix, either name.
func appKnowledgeRest(path string) string {
	if rest, ok := strings.CutPrefix(path, appKnowledgePath); ok {
		return rest
	}
	return strings.TrimPrefix(path, appSlackIngestPath)
}

// appSlackIngestRule is in the dev box's instructions: how the app's code
// reads its knowledge, today the Slack channels it records.
const appSlackIngestRule = "The app's knowledge is what it learns from its sources: the Slack channels it records (each product's, say; the owners add them in the dev page's Knowledge view) and the documents it uploads, in collections. " +
	"The app reads and writes it through hi at $HI_KNOWLEDGE_URL ($HI_SLACK_URL is the same), never with a Slack token or a vector store of the app's own: " +
	"GET /sources, /channels, /messages?channel=<id or name>, /files/<id>; documents: POST /documents (a form with file, collection, name, date; PDF, pictures, Office, CAD, text, HTML, zips; at most 100 MB), POST /estimate first for a large file, GET /documents?collection=<c>, GET /documents/<id>/pages, DELETE /documents/<id>; " +
	"a person's upload goes from the browser to the app's own server, which sends it on: the browser can't reach $HI_KNOWLEDGE_URL. " +
	"Searching: POST /search (exact words such as a part number, instant and free), /recall (what the memory has) and /ask (an answer; /reflect is the same), each result with its sources (file, page, collection, document, or Slack channel and link), " +
	`each with {"query": "...", "channels": [...], "labels": [...], "collections": [...], "source": "docs" or "slack", "since": "30d"} to narrow it, or none of them for all. ` +
	"A collection made with app_only is for the app's code only: the lead and the dev box don't see it. " +
	"The preview and the dev box write to the same knowledge as production, so delete test documents after a test. " +
	"When the app reads for a person, it adds the header X-Hi-For with their X-Hi-Email, so private channels they aren't in stay out. " +
	"hi dev knowledge shows the sources, searches them, and says whether each is done; the hi-dev-knowledge skill says how to build on them. " +
	"Before building a memory, a vector store, or a RAG of the app's own, use the knowledge. " +
	"To read a document (OCR of a PDF, a scan, a photo, a drawing, Office or CAD), use hi's reader: hi dev knowledge read <file>, or POST /read from the app's code (the hi-dev-read skill); never install an OCR or PDF-reading library or send pages to a vision model yourself."

// appSlackChannelInLink finds a channel's ID in what someone pasted: the
// ID, or a link to the channel (…/archives/C0123ABCD).
var appSlackChannelInLink = regexp.MustCompile(`(?:^|/archives/|/client/T[A-Z0-9]+/)([CG][A-Z0-9]{6,})(?:$|[/?#])`)

func appSlackIngestChannelID(text string) (string, error) {
	text = strings.TrimSpace(text)
	if match := appSlackChannelInLink.FindStringSubmatch(text); match != nil {
		return match[1], nil
	}
	return "", fmt.Errorf("%q isn't a Slack channel: paste its ID (C0123ABCD) or its link (in Slack: the channel's name → Copy link)", text)
}

// appSlackIngestMember says whether someone is in a channel, as the
// server's bot sees it; tests replace it.
var appSlackIngestMember = func(token, channel, user string) bool {
	return newLiveAppChannel(token).inChannel(channel, user)
}

// appSlackIngestAdd adds a channel to an app's ingestion channels, after
// hi's checks: the one who adds it is an owner and in the channel
// (decided, 1 and 2), @hi is in it, and it is no app's own channel.
func appSlackIngestAdd(app, text, by, label, from string, now time.Time) (appSlackIngest, error) {
	var added appSlackIngest
	config, err := loadApp(app)
	if err != nil {
		return added, err
	}
	if !appUsesServerSlack(config) {
		return added, fmt.Errorf("app %s has a Slack app of its own; ingestion channels are @%s's: hi app slack shared %s first", app, appServerBotHandle, app)
	}
	if appLevel(config, by) != appLevelOwner {
		return added, errors.New("only the app's owners add Slack channels")
	}
	channel, err := appSlackIngestChannelID(text)
	if err != nil {
		return added, err
	}
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > 40 || strings.ContainsAny(label, "\n\r\t") {
		return added, errors.New("the label is a short name, up to 40 characters, such as the product's")
	}
	from = strings.TrimSpace(strings.ToLower(firstNonEmpty(from, "now")))
	if _, err := slackIngestFromTS(from, now); err != nil {
		return added, err
	}
	for _, each := range config.SlackIngest {
		if each.Channel == channel {
			return added, fmt.Errorf("app %s records %s already", app, firstNonEmpty("#"+each.Name, channel))
		}
	}
	if slices.Contains(config.appChannels(), channel) {
		return added, errors.New("that is the app's own channel, where its lead talks; an ingestion channel is another one")
	}
	if channel == appServerOpsFeed() {
		return added, errors.New("that is the server's ops channel, which no app records")
	}
	for _, other := range adminAppNames() {
		if other == app {
			continue
		}
		if otherConfig, err := loadApp(other); err == nil && slices.Contains(otherConfig.appChannels(), channel) {
			return added, fmt.Errorf("that is the %s app's own channel, which no other app records", other)
		}
	}
	token, err := appServerSlackToken()
	if err != nil {
		return added, err
	}
	channels, err := adminSlackChannels(token)
	if err != nil {
		return added, fmt.Errorf("Slack didn't list @%s's channels: %w", appServerBotHandle, err)
	}
	name := ""
	found := false
	for _, each := range channels {
		if each.ID == channel {
			name, found = each.Name, true
		}
	}
	if !found {
		return added, fmt.Errorf("@%s isn't in that channel. Type /invite @%s in the channel, then add it again", appServerBotHandle, appServerBotHandle)
	}
	if !appSlackIngestMember(token, channel, by) {
		return added, fmt.Errorf("you must be in #%s to add it: join the channel, then add it again", name)
	}
	added = appSlackIngest{Channel: channel, Name: name, Label: label, From: from, AddedBy: by, Added: now.UTC()}
	config.SlackIngest = append(config.SlackIngest, added)
	return added, saveApp(config)
}

// appSlackIngestRemove takes a channel off an app's list; its log stays
// (decided, 5).
func appSlackIngestRemove(app, text string) (appSlackIngest, error) {
	var removed appSlackIngest
	config, err := loadApp(app)
	if err != nil {
		return removed, err
	}
	channel := strings.TrimPrefix(strings.TrimSpace(text), "#")
	if id, err := appSlackIngestChannelID(text); err == nil {
		channel = id
	}
	kept := config.SlackIngest[:0]
	for _, each := range config.SlackIngest {
		if each.Channel == channel || each.Name != "" && each.Name == channel {
			removed = each
			continue
		}
		kept = append(kept, each)
	}
	if removed.Channel == "" {
		return removed, fmt.Errorf("app %s doesn't record %s", app, text)
	}
	config.SlackIngest = kept
	return removed, saveApp(config)
}

// appSlackIngestFromWords says how far back, for people.
func appSlackIngestFromWords(from string) string {
	switch from {
	case "", "now":
		return "from when it was added"
	case "all":
		return "all of its history"
	}
	if days, ok := strings.CutSuffix(from, "d"); ok {
		return "the last " + days + " days"
	}
	return "from " + from
}

// appSlackIngestView is one ingestion channel, as the app, the dev page,
// and hi app slack ingest show it.
type appSlackIngestView struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Private bool      `json:"private,omitempty"`
	Label   string    `json:"label,omitempty"`
	From    string    `json:"from"`
	AddedBy string    `json:"added_by,omitempty"`
	Added   time.Time `json:"added"`
	// Recording says the server took it up: @hi posted its welcome.
	Recording bool   `json:"recording"`
	Messages  int    `json:"messages"`
	Files     int    `json:"files"`
	Newest    string `json:"newest,omitempty"`
	Oldest    string `json:"oldest,omitempty"`
	// Backfill is how the reading of its history goes, in words; "" when
	// there is none to read.
	Backfill     string `json:"backfill,omitempty"`
	BackfillDone bool   `json:"backfill_done,omitempty"`
	Gone         string `json:"gone,omitempty"`
	// Canvases are the channel's canvases, which the app reads at
	// files/<id>.
	Canvases []appSlackCanvasView `json:"canvases,omitempty"`
	// Slack says how far hi has read the channel from Slack, in words;
	// SlackDone that it has all of it: the history asked for, and the
	// last check of Slack within the last 40 minutes. Synced is that
	// check: everything said before it is in the log, and new messages
	// come as they are written.
	Slack     string    `json:"slack"`
	SlackDone bool      `json:"slack_done"`
	Synced    time.Time `json:"synced,omitempty"`
	// Memory says how far the memory has taken it in, in words; MemoryDone
	// that it has all of it and Hindsight has nothing left to do;
	// MemoryError why it stopped.
	Memory      string `json:"memory,omitempty"`
	MemoryDone  bool   `json:"memory_done"`
	MemoryError string `json:"memory_error,omitempty"`
	// CostMonth and CostTotal are what the channel cost the memory this
	// month and since hi counted it: its share of the memory's spend.
	CostMonth float64 `json:"cost_month"`
	CostTotal float64 `json:"cost_total"`
	Counted   bool    `json:"counted"`
}

type appSlackCanvasView struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Updated time.Time `json:"updated"`
}

func appSlackIngestViews(config appConfig) []appSlackIngestView {
	views := []appSlackIngestView{}
	memory := loadAppSlackMemory(config.Name)
	costs := map[string]appSlackChannelCost{}
	for _, cost := range appSlackChannelCosts(config, time.Now()) {
		costs[cost.ID] = cost
	}
	for _, each := range config.SlackIngest {
		state := loadSlackIngestChannel(each.Channel)
		_, recording := state.Apps[config.Name]
		view := appSlackIngestView{ID: each.Channel, Name: firstNonEmpty(state.Name, each.Name, each.Channel), Private: state.Private,
			Label: each.Label, From: firstNonEmpty(each.From, "now"), AddedBy: each.AddedBy, Added: each.Added, Recording: recording,
			Messages: state.Messages, Files: state.Files, Newest: state.Newest, Oldest: state.Oldest, Gone: state.Gone}
		if state.Backfill.To != "" {
			view.Backfill, view.BackfillDone = appSlackIngestBackfillWords(state.Backfill), state.Backfill.Done
		}
		for id, canvas := range state.Canvases {
			view.Canvases = append(view.Canvases, appSlackCanvasView{ID: id, Title: canvas.Title, Updated: time.Unix(canvas.Updated, 0).UTC()})
		}
		sort.Slice(view.Canvases, func(i, j int) bool { return view.Canvases[i].Title < view.Canvases[j].Title })
		view.Memory, view.MemoryDone, view.MemoryError = appSlackMemoryWords(config, memory.Channels[each.Channel], memory)
		view.Slack, view.SlackDone, view.Synced = appSlackSyncWords(state, recording, time.Now())
		if cost := costs[each.Channel]; cost.Units > 0 {
			view.CostMonth, view.CostTotal, view.Counted = cost.Month, cost.Total, true
		}
		views = append(views, view)
	}
	return views
}

// appDoneMark is ✓ for done, … for not yet.
func appDoneMark(done bool) string {
	if done {
		return "✓"
	}
	return "…"
}

// appSlackSyncWords says how far hi has read a channel from Slack.
func appSlackSyncWords(state slackIngestChannel, recording bool, now time.Time) (string, bool, time.Time) {
	switch {
	case state.Gone != "":
		return state.Gone, false, state.Synced
	case !recording || state.Synced.IsZero():
		return "Starting: hi reads it from Slack within a minute", false, state.Synced
	case state.Backfill.To != "" && !state.Backfill.Done:
		return appSlackIngestBackfillWords(state.Backfill), false, state.Synced
	}
	at := state.Synced.Local().Format("2 Jan 15:04")
	if now.Sub(state.Synced) > 40*time.Minute {
		return "Last read " + at + ": hi hasn't reached Slack since", false, state.Synced
	}
	return "Up to date: read " + at + "; new messages come as they are written", true, state.Synced
}

// appSlackMemoryWords says how far the memory has taken in a channel.
func appSlackMemoryWords(config appConfig, state *appSlackMemoryChannel, bank appSlackMemoryState) (string, bool, string) {
	if !appMemoryOn(config) {
		return "off: the app has no long-term memory", false, ""
	}
	if state == nil || state.Checked.IsZero() {
		return "starts within two minutes", false, ""
	}
	count := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	stored := len(state.Threads)
	words := fmt.Sprintf("%d of %s", min(stored, state.Total), count(state.Total, "conversation", "conversations"))
	if state.FilesIn > 0 || state.Skipped > 0 {
		words += ", " + count(state.FilesIn, "file", "files")
	}
	if state.Canvases > 0 {
		words += ", " + count(state.Canvases, "canvas", "canvases")
	}
	if state.Skipped > 0 {
		words += " (" + count(state.Skipped, "file", "files") + " it can't read)"
	}
	done := state.Waiting == 0 && state.Error == "" && bank.Queue == 0
	switch {
	case state.Error != "":
	case state.Waiting > 0:
		words += ", taking in the rest"
	case bank.Queue > 0:
		words += fmt.Sprintf(", Hindsight is still storing (%s)", count(bank.Queue, "task", "tasks"))
	case bank.Background > 0:
		// Searchable now; summaries across it come later.
		words += ", all in memory; Hindsight builds its summaries in the background"
	default:
		words += ", all in memory"
	}
	return words, done, state.Error
}

func appSlackIngestBackfillWords(b slackIngestBackfill) string {
	if b.Done {
		return "History read"
	}
	if b.Reached == "" {
		return "Reading the history: starting"
	}
	return "Reading the history: back to " + appTSTime(b.Reached).Local().Format("2 Jan 2006")
}

// ---------------------------------------------------------------------------
// the read API: $HI_KNOWLEDGE_URL and $HI_SLACK_URL in the app's boxes,
// and the dev box's

// slackIngestHandler serves the app's ingestion channels: the same for
// production, the preview, and the dev box, as reading changes nothing.
// slackIngestHandler serves the knowledge on a socket: from is which
// (production, preview, dev, lead), set over whatever the caller sent.
func (b *appBroker) slackIngestHandler(from string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set(knowledgeFromHeader, from)
		status, value := appSlackIngestServe(b.team, w, r)
		if value != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(value)
		}
	})
}

// appSlackIngestServe answers one read; a nil value means it wrote the
// answer itself (a file).
func appSlackIngestServe(app string, w http.ResponseWriter, r *http.Request) (int, any) {
	refuse := func(status int, format string, args ...any) (int, any) {
		return status, map[string]string{"error": "hi: " + fmt.Sprintf(format, args...)}
	}
	config, err := loadApp(app)
	if err != nil {
		return refuse(http.StatusInternalServerError, "%v", err)
	}
	rest := appKnowledgeRest(r.URL.Path)
	if status, value, ok := appKnowledgeServe(app, rest, r); ok {
		return status, value
	}
	if status, value, ok := appKnowledgeDocsServe(app, rest, w, r); ok {
		return status, value
	}
	if rest == "/ask" {
		rest = "/reflect" // its name in the knowledge
	}
	if rest == "/recall" || rest == "/reflect" {
		if r.Method != http.MethodPost {
			return refuse(http.StatusMethodNotAllowed, `POST {"query": "...", "channels": [...], "labels": [...]} as JSON`)
		}
		var request appSlackSearchRequest
		if err := decodeBody(r, 64<<10, &request); err != nil {
			return refuse(http.StatusBadRequest, `the body isn't JSON like {"query": "..."}: %v`, err)
		}
		request.from = firstNonEmpty(r.Header.Get(knowledgeFromHeader), knowledgeFromProduction)
		answer, err := appSlackSearch(config, request, rest == "/reflect", appSlackIngestAccess(config, r))
		if err != nil {
			return refuse(http.StatusBadRequest, "%v", err)
		}
		return http.StatusOK, answer
	}
	if r.Method != http.MethodGet {
		return refuse(http.StatusMethodNotAllowed, "GET: the channels are read, never written; POST is for /recall, /ask and /read")
	}
	query := r.URL.Query()
	switch {
	case rest == "/channels" || rest == "" || rest == "/":
		allowed := appSlackIngestAccess(config, r)
		views := []appSlackIngestView{}
		for _, view := range appSlackIngestViews(config) {
			if allowed(view.ID) {
				views = append(views, view)
			}
		}
		return http.StatusOK, map[string]any{"channels": views}
	case rest == "/messages":
		channel, ok := appSlackIngestOwn(config, query.Get("channel"))
		if ok && !appSlackIngestAccess(config, r)(channel) {
			ok = false // a private channel the person isn't in: as if it weren't there
		}
		if !ok {
			return refuse(http.StatusNotFound, "the app doesn't record channel %q; GET $HI_KNOWLEDGE_URL/channels lists those it does", query.Get("channel"))
		}
		now := time.Now()
		since, err := appSlackIngestWhen(firstNonEmpty(query.Get("since"), "7d"), now)
		if err != nil {
			return refuse(http.StatusBadRequest, "since: %v", err)
		}
		until := ""
		if query.Get("until") != "" {
			if until, err = appSlackIngestWhen(query.Get("until"), now); err != nil {
				return refuse(http.StatusBadRequest, "until: %v", err)
			}
		}
		thread := query.Get("thread")
		if thread != "" && !appSlackTSPattern.MatchString(thread) {
			return refuse(http.StatusBadRequest, "thread is a message's ts, such as 1792845304.432739")
		}
		limit := 1000
		if text := query.Get("limit"); text != "" {
			if limit, err = strconv.Atoi(text); err != nil || limit < 1 || limit > appSlackIngestMaxRead {
				return refuse(http.StatusBadRequest, "limit is 1 to %d", appSlackIngestMaxRead)
			}
		}
		if thread != "" && since == appSlackTS(now.Add(-7*24*time.Hour)) && query.Get("since") == "" {
			since = "" // a thread whole, however old
		}
		// No further back than this app's owners asked for: the log is
		// one for all the apps that record the channel, and another's
		// owners may have asked for more of its history. The memory
		// keeps to this already.
		for _, each := range config.SlackIngest {
			if each.Channel != channel {
				continue
			}
			if from, err := slackIngestFromTS(each.From, each.Added); err == nil && from != "0" && appSlackTSBefore(since, from) {
				since = from
			}
		}
		messages, more, err := slackIngestRead(slackIngestDir(channel), since, until, thread, limit)
		if err != nil {
			return refuse(http.StatusInternalServerError, "%v", err)
		}
		if messages == nil {
			messages = []appChannelMessage{}
		}
		answer := map[string]any{"channel": channel, "messages": messages, "more": more}
		if more {
			answer["next"] = messages[len(messages)-1].TS
		}
		return http.StatusOK, answer
	case strings.HasPrefix(rest, "/files/"):
		path, name, ok := appSlackIngestFile(config, strings.TrimPrefix(rest, "/files/"), appSlackIngestAccess(config, r))
		if !ok {
			return refuse(http.StatusNotFound, "no such file in the app's channels")
		}
		file, err := os.Open(path)
		if err != nil {
			return refuse(http.StatusNotFound, "%v", err)
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			return refuse(http.StatusInternalServerError, "%v", err)
		}
		if kind := mime.TypeByExtension(filepath.Ext(name)); kind != "" {
			w.Header().Set("Content-Type", kind)
		}
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, name, info.ModTime(), file)
		return 0, nil
	}
	return refuse(http.StatusNotFound, "GET $HI_KNOWLEDGE_URL/sources, /channels, /messages?channel=<id>, /files/<file id>, /collections or /documents; POST /documents, /estimate, /recall or /ask")
}

// appSlackIngestAccess says which of the app's channels a read may see.
// A read for a person (the header X-Hi-For, or ?for=, with their email or
// Slack ID, as the app gets them from hi's sign-in) sees a private
// channel only when they are in it; a read for nobody named, the app's
// own, sees them all.
func appSlackIngestAccess(config appConfig, r *http.Request) func(channel string) bool {
	return appSlackAccessFor(strings.TrimSpace(firstNonEmpty(r.Header.Get("X-Hi-For"), r.URL.Query().Get("for"))))
}

// appSlackAccessFor says which channels someone (a Slack ID or an email)
// may read: every public one, and the private ones they are in. Everyone
// reads all of them when who is "".
func appSlackAccessFor(who string) func(channel string) bool {
	if who == "" {
		return func(string) bool { return true }
	}
	person := appSlackIngestPerson(who)
	return func(channel string) bool {
		if !loadSlackIngestChannel(channel).Private {
			return true
		}
		return person != "" && appSlackIngestMemberCached(channel, person)
	}
}

// appSlackIngestPerson is someone's Slack ID, from their ID or email; ""
// when Slack doesn't know them.
func appSlackIngestPerson(who string) string {
	if slackIDPattern.MatchString(who) {
		return who
	}
	if !strings.Contains(who, "@") {
		return ""
	}
	return appSlackIngestCached("email "+strings.ToLower(who), func() string {
		token, err := appServerSlackToken()
		if err != nil {
			return ""
		}
		id, _ := appSlackUserByEmail(token, strings.ToLower(who))
		return id
	})
}

func appSlackIngestMemberCached(channel, person string) bool {
	return appSlackIngestCached("member "+channel+" "+person, func() string {
		token, err := appServerSlackToken()
		if err != nil || !appSlackIngestMember(token, channel, person) {
			return "no"
		}
		return "yes"
	}) == "yes"
}

// appSlackIngestCache keeps Slack's answers about people for 5 minutes:
// a page of an app may read many times a minute.
var appSlackIngestCache = struct {
	sync.Mutex
	values map[string]appSlackCached
}{values: map[string]appSlackCached{}}

type appSlackCached struct {
	value string
	at    time.Time
}

func appSlackIngestCached(key string, look func() string) string {
	appSlackIngestCache.Lock()
	cached, ok := appSlackIngestCache.values[key]
	appSlackIngestCache.Unlock()
	if ok && time.Since(cached.at) < 5*time.Minute {
		return cached.value
	}
	value := look()
	appSlackIngestCache.Lock()
	appSlackIngestCache.values[key] = appSlackCached{value: value, at: time.Now()}
	appSlackIngestCache.Unlock()
	return value
}

// appSlackIngestOwn is the channel, by ID or name, when the app records it.
func appSlackIngestOwn(config appConfig, text string) (string, bool) {
	text = strings.TrimPrefix(strings.TrimSpace(text), "#")
	if text == "" {
		return "", false
	}
	for _, each := range config.SlackIngest {
		if each.Channel == text {
			return each.Channel, true
		}
	}
	for _, view := range appSlackIngestViews(config) {
		if view.Name == text {
			return view.ID, true
		}
	}
	return "", false
}

// appSlackTSBefore says a Slack ts is before another; none ("") is
// before all.
func appSlackTSBefore(a, b string) bool {
	if a == "" {
		return true
	}
	x, _ := strconv.ParseFloat(a, 64)
	y, _ := strconv.ParseFloat(b, 64)
	return x < y
}

var appSlackFileIDPattern = regexp.MustCompile(`^F[A-Z0-9]{6,}$`)

// appSlackIngestFile is a downloaded file of the app's channels, by its
// Slack ID, and its name.
func appSlackIngestFile(config appConfig, id string, allowed func(string) bool) (path, name string, ok bool) {
	if !appSlackFileIDPattern.MatchString(id) {
		return "", "", false
	}
	for _, each := range config.SlackIngest {
		if allowed != nil && !allowed(each.Channel) {
			continue
		}
		matches, _ := filepath.Glob(filepath.Join(slackIngestDir(each.Channel), "files", id+"-*"))
		for _, match := range matches {
			// Not a download in progress, nor what hi keeps beside a
			// file: its pages, their lock, a written-out text.
			if strings.HasSuffix(match, ".part") || strings.HasSuffix(match, ".pages") || strings.HasSuffix(match, ".pages.lock") {
				continue
			}
			if info, err := os.Stat(match); err != nil || info.IsDir() {
				continue
			}
			return match, strings.TrimPrefix(filepath.Base(match), id+"-"), true
		}
	}
	return "", "", false
}

// appSlackIngestWhen is a time a read starts or ends at, as a Slack
// timestamp: a timestamp, a date, or a time ago (30m, 2h, 7d).
func appSlackIngestWhen(text string, now time.Time) (string, error) {
	text = strings.TrimSpace(text)
	switch {
	case text == "all" || text == "0":
		return "", nil
	case appSlackTSPattern.MatchString(text):
		return text, nil
	case slackIngestDatePattern.MatchString(text):
		day, err := time.ParseInLocation("2006-01-02", text, time.Local)
		if err != nil {
			return "", err
		}
		return appSlackTS(day), nil
	}
	ago, err := parseAppSince(text)
	if err != nil {
		return "", fmt.Errorf("a ts (1792845304.432739), a date (2026-01-02), a time ago (7d), or all, not %q", text)
	}
	return appSlackTS(now.Add(-ago)), nil
}

// ---------------------------------------------------------------------------
// hi app knowledge (hi app slack ingest), on the machine

const appSlackIngestUsage = "usage: hi app knowledge <name>                     the app's knowledge: the Slack channels it records\n" +
	"       hi app knowledge <name> add <channel ID or link> --by <owner> [--label <label>] [--from now|7d|30d|90d|all|<date>] [--yes]\n" +
	"                                                 with history, it says what it takes first; --yes adds it\n" +
	"       hi app knowledge <name> remove <channel>   its log stays\n" +
	"       hi app knowledge <name> read --again [--yes]   what reading the files again costs; --yes starts it\n" +
	"  hi app slack ingest is the same"

func appSlackIngestCommand(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return usageError{appSlackIngestUsage}
	}
	name := args[0]
	config, err := loadApp(name)
	if err != nil {
		return err
	}
	if len(args) == 1 {
		views := appSlackIngestViews(config)
		if len(views) == 0 {
			fmt.Fprintf(stdout, "App %s records no Slack channel. An owner adds one in the dev page's Knowledge view, or: hi app knowledge %s add <channel> --by <owner>\n", name, name)
			return nil
		}
		table := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(table, "CHANNEL\tLABEL\tFROM\tMESSAGES\tFILES")
		for _, view := range views {
			fmt.Fprintf(table, "#%s (%s)\t%s\t%s\t%d\t%d\n", view.Name, view.ID, firstNonEmpty(view.Label, "-"), view.From, view.Messages, view.Files)
		}
		if err := table.Flush(); err != nil {
			return err
		}
		for _, view := range views {
			fmt.Fprintf(stdout, "#%s\n  %s Slack: %s\n", view.Name, appDoneMark(view.SlackDone), view.Slack)
			if view.Memory != "" {
				fmt.Fprintf(stdout, "  %s Memory: %s\n", appDoneMark(view.MemoryDone), firstNonEmpty(view.MemoryError, view.Memory))
			}
		}
		return nil
	}
	switch args[1] {
	case "add":
		channel, by, label, from := "", "", "", "now"
		yes := false
		rest := args[2:]
		for i := 0; i < len(rest); i++ {
			switch {
			case rest[i] == "--yes":
				yes = true
			case rest[i] == "--by" && i+1 < len(rest):
				i++
				by = rest[i]
			case rest[i] == "--label" && i+1 < len(rest):
				i++
				label = rest[i]
			case rest[i] == "--from" && i+1 < len(rest):
				i++
				from = rest[i]
			case !strings.HasPrefix(rest[i], "-") && channel == "":
				channel = rest[i]
			default:
				return usageError{appSlackIngestUsage}
			}
		}
		if channel == "" || by == "" {
			return usageError{appSlackIngestUsage}
		}
		owner, err := appSlackIngestOwner(config, by)
		if err != nil {
			return err
		}
		if from != "now" && !yes {
			estimate, err := appSlackIngestEstimateFor(config, channel, from, time.Now())
			if err != nil {
				return err
			}
			fmt.Fprintln(stdout, estimate.Words)
			fmt.Fprintln(stdout, "To add it with this history: the same command with --yes.")
			return nil
		}
		added, err := appSlackIngestAdd(name, channel, owner, label, from, time.Now())
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "App %s records #%s now, %s. Within a minute @%s posts a welcome there, so everyone in it knows.\n", name, added.Name, appSlackIngestFromWords(added.From), appServerBotHandle)
		if added.From != "now" {
			fmt.Fprintln(stdout, "hi reads the history in the background; hi app knowledge "+name+" shows how far it is.")
		}
		return nil
	case "read":
		if len(args) < 3 || args[2] != "--again" || len(args) > 4 || len(args) == 4 && args[3] != "--yes" {
			return usageError{appSlackIngestUsage}
		}
		if len(args) == 3 {
			estimate, err := appKnowledgeAgainFor(name, config, true)
			if err != nil {
				return err
			}
			if progress := appKnowledgeAgainProgress(estimate.Again); progress != "" {
				fmt.Fprintln(stdout, progress)
			}
			fmt.Fprintln(stdout, estimate.Words)
			if estimate.Files > 0 {
				fmt.Fprintln(stdout, "To start it: the same command with --yes.")
			}
			return nil
		}
		again, err := appKnowledgeAgainStart(name, "the machine", time.Now())
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "App %s reads %d files again, %d at a time every two minutes. hi app knowledge %s read --again shows how far it is.\n", name, again.Total, appKnowledgeAgainEach, name)
		return nil
	case "remove":
		if len(args) != 3 {
			return usageError{appSlackIngestUsage}
		}
		removed, err := appSlackIngestRemove(name, args[2])
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "App %s doesn't record #%s any more; @%s says goodbye there. Its log stays.\n", name, firstNonEmpty(removed.Name, removed.Channel), appServerBotHandle)
		return nil
	}
	return usageError{appSlackIngestUsage}
}

// appSlackIngestOwner is the owner --by names: a Slack ID, or an email.
func appSlackIngestOwner(config appConfig, by string) (string, error) {
	if appLevel(config, by) == appLevelOwner && !strings.Contains(by, "@") {
		return by, nil
	}
	if strings.Contains(by, "@") {
		if token, err := appServerSlackToken(); err == nil {
			if id, _ := appSlackUserByEmail(token, strings.ToLower(by)); id != "" && appLevel(config, id) == appLevelOwner {
				return id, nil
			}
		}
	}
	return "", fmt.Errorf("%s isn't an owner of %s; --by is an owner's Slack ID or email", by, config.Name)
}

// ---------------------------------------------------------------------------
// hi dev knowledge (hi dev slack), in the dev box

// appSlackClientUsage is the usage of hi dev knowledge, or of hi app
// knowledge in the lead's box; hi dev slack and hi app slack are the same.
func appSlackClientUsage(command string) string {
	return "usage: " + command + "                                  the app's knowledge: its Slack channels and document collections\n" +
		"       " + command + " search <words> [--channel <c>] [--label <l>] [--collection <c>] [--source docs|slack] [--since 30d|<date>] [--until <date>]   exact words, such as a part number: instant, free\n" +
		"       " + command + " recall \"<question>\" [same]            what the memory has on it, with the pages and threads it is from\n" +
		"       " + command + " ask \"<question>\" [same]               an answer from the memory, with its sources\n" +
		"       " + command + " docs [<collection>] [--json]     the documents and their state\n" +
		"       " + command + " add <file>... --collection <c> [--date YYYY-MM-DD]   into the app's knowledge (from the dev box: marked as a trial)\n" +
		"       " + command + " rm <document> [--collection <c>]   out of a collection, or out of all\n" +
		"       " + command + " pages <document> [<n>]           a document's pages as the memory got them\n" +
		"       " + command + " messages <channel> [--since 7d|<date>|<ts>|all] [--until …] [--thread <ts>] [--limit N] [--json]\n" +
		"       " + command + " file <file ID> [<path>]          save a file shared in one\n" +
		"       " + command + " read <file> [--pages 1-3] [--json]   the page reader on one file: its pages and cost, nothing stored\n" +
		"       " + command + " read --again                     what reading again would read and cost; an owner starts it in the Knowledge view\n" +
		"  --for <Slack ID or email> with any of them leaves out the private channels that person isn't in"
}

// appSlackClient is hi dev knowledge in the dev box, and hi app knowledge
// in the lead's: the same reads as the app's, through the broker's socket.
func appSlackClient(command string, args []string, stdout io.Writer, call func(method, path string, body, out any) error) error {
	usage := usageError{appSlackClientUsage(command)}
	// --for <someone>: leave out the private channels they aren't in.
	for i := 0; i < len(args); i++ {
		if args[i] == "--for" && i+1 < len(args) {
			who := args[i+1]
			args = append(append([]string(nil), args[:i]...), args[i+2:]...)
			inner := call
			call = func(method, path string, body, out any) error {
				join := "?"
				if strings.Contains(path, "?") {
					join = "&"
				}
				return inner(method, path+join+"for="+url.QueryEscape(who), body, out)
			}
			break
		}
	}
	if len(args) > 0 && (args[0] == "recall" || args[0] == "ask" || args[0] == "search") {
		if len(args) < 2 {
			return usage
		}
		asJSON := false
		var request appSlackSearchRequest
		var words []string
		for i := 1; i < len(args); i++ {
			switch {
			case args[i] == "--channel" && i+1 < len(args):
				i++
				request.Channels = append(request.Channels, args[i])
			case args[i] == "--label" && i+1 < len(args):
				i++
				request.Labels = append(request.Labels, args[i])
			case args[i] == "--collection" && i+1 < len(args):
				i++
				request.Collections = append(request.Collections, args[i])
			case args[i] == "--source" && i+1 < len(args) && (args[i+1] == "docs" || args[i+1] == "slack"):
				i++
				request.Source = args[i]
			case args[i] == "--since" && i+1 < len(args):
				i++
				request.Since = args[i]
			case args[i] == "--until" && i+1 < len(args):
				i++
				request.Until = args[i]
			case args[i] == "--limit" && i+1 < len(args) && args[0] == "search":
				i++
				fmt.Sscan(args[i], &request.Limit)
			case args[i] == "--json":
				asJSON = true
			case strings.HasPrefix(args[i], "--"):
				return usage
			default:
				words = append(words, args[i])
			}
		}
		request.Query = strings.Join(words, " ")
		show := func(answer any) error {
			encoder := json.NewEncoder(stdout)
			encoder.SetIndent("", "  ")
			return encoder.Encode(answer)
		}
		switch args[0] {
		case "search":
			var answer struct {
				Results []knowledgeHit `json:"results"`
			}
			if err := call("POST", appKnowledgePath+"/search", request, &answer); err != nil {
				return err
			}
			if asJSON {
				return show(answer)
			}
			if len(answer.Results) == 0 {
				fmt.Fprintf(stdout, "No page or message has those words. For what they mean: %s recall \"<question>\".\n", command)
				return nil
			}
			for _, hit := range answer.Results {
				fmt.Fprintf(stdout, "- %s\n  (%s)\n", hit.Text, knowledgeSourceWords(hit.Source))
			}
			return nil
		case "ask":
			var answer struct {
				Text    string            `json:"text"`
				Sources []knowledgeSource `json:"sources"`
			}
			if err := call("POST", appSlackIngestPath+"/reflect", request, &answer); err != nil {
				return err
			}
			if asJSON {
				return show(answer)
			}
			fmt.Fprintln(stdout, strings.TrimSpace(answer.Text))
			if len(answer.Sources) > 0 {
				fmt.Fprintln(stdout, "\nFrom:")
				for _, source := range answer.Sources {
					fmt.Fprintf(stdout, "- %s\n", knowledgeSourceWords(source))
				}
			}
			return nil
		}
		var answer struct {
			Memories []appSlackMemoryHit `json:"memories"`
		}
		if err := call("POST", appSlackIngestPath+"/recall", request, &answer); err != nil {
			return err
		}
		if asJSON {
			return show(answer)
		}
		if len(answer.Memories) == 0 {
			fmt.Fprintln(stdout, "The memory has nothing on that.")
			return nil
		}
		for _, hit := range answer.Memories {
			var wheres []string
			for _, source := range hit.Sources {
				wheres = append(wheres, knowledgeSourceWords(source))
			}
			if len(wheres) > 3 {
				wheres = append(wheres[:3], fmt.Sprintf("%d more", len(wheres)-3))
			}
			if len(wheres) == 0 {
				wheres = []string{"#" + firstNonEmpty(hit.Name, hit.Channel, "the knowledge")}
			}
			fmt.Fprintf(stdout, "- %s\n  (%s)\n", hit.Text, strings.Join(wheres, "; "))
		}
		fmt.Fprintf(stdout, "A thread's messages: %s messages <channel> --thread <ts>; a document's page: %s pages <document> <n>\n", command, command)
		return nil
	}
	if len(args) == 0 || args[0] == "channels" {
		var answer struct {
			Channels    []appSlackIngestView      `json:"channels"`
			Collections []knowledgeCollectionView `json:"collections"`
		}
		if err := call("GET", appKnowledgePath+"/sources", nil, &answer); err != nil {
			return err
		}
		if len(answer.Collections) > 0 {
			for _, collection := range answer.Collections {
				fmt.Fprintf(stdout, "%s %s: %d documents, %d pages%s\n", appDoneMark(collection.Done), collection.Name, collection.Documents, collection.Pages,
					map[bool]string{true: "", false: ", still reading"}[collection.Done])
			}
			fmt.Fprintf(stdout, "Their documents: %s docs <collection>.\n", command)
		}
		if len(answer.Channels) == 0 {
			fmt.Fprintln(stdout, "The app records no Slack channel yet. An owner adds one in the dev page's Knowledge view.")
			return nil
		}
		for _, view := range answer.Channels {
			fmt.Fprintf(stdout, "#%s  %s  %s, %d messages, %d files\n", view.Name, view.ID, firstNonEmpty(view.Label, "no label"), view.Messages, view.Files)
			fmt.Fprintf(stdout, "  %s Slack: %s\n", appDoneMark(view.SlackDone), view.Slack)
			if view.Memory != "" {
				fmt.Fprintf(stdout, "  %s Memory: %s\n", appDoneMark(view.MemoryDone), firstNonEmpty(view.MemoryError, view.Memory))
			}
		}
		fmt.Fprintf(stdout, "Search them: %s recall \"<question>\". The app reads them at $HI_KNOWLEDGE_URL.\n", command)
		return nil
	}
	switch args[0] {
	case "read":
		return appKnowledgeReadClient(command, args[1:], stdout, call)
	case "docs", "add", "rm", "pages":
		return appKnowledgeDocsClient(command, args, stdout, call)
	case "messages":
		if len(args) < 2 {
			return usage
		}
		query := "channel=" + url.QueryEscape(args[1])
		asJSON := false
		rest := args[2:]
		for i := 0; i < len(rest); i++ {
			switch {
			case rest[i] == "--json":
				asJSON = true
			case (rest[i] == "--since" || rest[i] == "--until" || rest[i] == "--thread" || rest[i] == "--limit") && i+1 < len(rest):
				query += "&" + strings.TrimPrefix(rest[i], "--") + "=" + url.QueryEscape(rest[i+1])
				i++
			default:
				return usage
			}
		}
		var answer struct {
			Messages []appChannelMessage `json:"messages"`
			More     bool                `json:"more"`
			Next     string              `json:"next"`
		}
		if err := call("GET", appSlackIngestPath+"/messages?"+query, nil, &answer); err != nil {
			return err
		}
		if asJSON {
			encoder := json.NewEncoder(stdout)
			encoder.SetIndent("", "  ")
			return encoder.Encode(answer)
		}
		if len(answer.Messages) == 0 {
			fmt.Fprintln(stdout, "Nothing was said in that time.")
			return nil
		}
		printAppChannel(answer.Messages, "", true, stdout)
		if answer.More {
			fmt.Fprintf(stdout, "… more: --since %s\n", answer.Next)
		}
		return nil
	case "file":
		if len(args) < 2 || len(args) > 3 {
			return usage
		}
		var answer struct {
			Name string `json:"name"`
			Data string `json:"data"`
		}
		if err := call("GET", "/slack/file?id="+url.QueryEscape(args[1]), nil, &answer); err != nil {
			return err
		}
		data, err := base64.StdEncoding.DecodeString(answer.Data)
		if err != nil {
			return err
		}
		path := answer.Name
		if len(args) == 3 {
			path = args[2]
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Saved %s (%s).\n", path, formatAppSize(len(data)))
		return nil
	}
	return usage
}

// devSlackFile is hi dev knowledge file's answer: the file, in JSON.
func (b *appBroker) devSlackFile(r *http.Request) (map[string]string, error) {
	id := r.URL.Query().Get("id")
	config, err := loadApp(b.team)
	if err != nil {
		return nil, err
	}
	path, name, ok := appSlackIngestFile(config, id, appSlackIngestAccess(config, r))
	if !ok {
		return nil, errors.New("no such file in the app's channels")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > appSlackIngestDevFile {
		return nil, fmt.Errorf("%s is %s; hi dev knowledge file fetches up to %s. The app reads it at $HI_KNOWLEDGE_URL/files/%s", name, formatAppSize(int(info.Size())), formatAppSize(appSlackIngestDevFile), id)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return map[string]string{"name": name, "data": base64.StdEncoding.EncodeToString(data)}, nil
}

// ---------------------------------------------------------------------------
// the dev page's Slack view

// appDevSlackView is the Slack view: the channels, and for owners, those
// @hi is in that could be added.
type appDevSlackView struct {
	Channels []appSlackIngestView `json:"channels"`
	// Offer are channels @hi is in that the app could record, for owners.
	Offer []adminSlackChannel `json:"offer,omitempty"`
	Note  string              `json:"note,omitempty"`
	Bot   string              `json:"bot"`
	// Shared is false when the app has a Slack app of its own.
	Shared bool `json:"shared"`
	// Memory is what the channels' memory keeps, in the owners' words.
	Memory   string `json:"memory"`
	MemoryOn bool   `json:"memory_on"`
}

func (b *appBroker) devSlackView(owner bool) (appDevSlackView, error) {
	config, err := loadApp(b.team)
	if err != nil {
		return appDevSlackView{}, err
	}
	view := appDevSlackView{Channels: appSlackIngestViews(config), Bot: appServerBotHandle, Shared: appUsesServerSlack(config),
		Memory: firstNonEmpty(config.SlackMemory, appSlackMemoryDefault), MemoryOn: appMemoryOn(config)}
	if !owner || !view.Shared {
		return view, nil
	}
	token, err := appServerSlackToken()
	if err != nil {
		view.Note = err.Error()
		return view, nil
	}
	channels, err := adminSlackChannels(token)
	if err != nil {
		view.Note = "Slack didn't list @" + appServerBotHandle + "'s channels: " + err.Error()
		return view, nil
	}
	taken := map[string]bool{appServerOpsFeed(): true}
	for _, each := range config.SlackIngest {
		taken[each.Channel] = true
	}
	for _, name := range adminAppNames() {
		if other, err := loadApp(name); err == nil {
			for _, channel := range other.appChannels() {
				taken[channel] = true
			}
		}
	}
	view.Offer = []adminSlackChannel{}
	for _, channel := range channels {
		if !taken[channel.ID] {
			view.Offer = append(view.Offer, channel)
		}
	}
	return view, nil
}

// devSlackRoutes are the Slack view's: everyone who builds sees the list;
// owners add and remove (decided, 2).
func (b *appBroker) devSlackRoutes(mux *http.ServeMux, builder func(http.ResponseWriter, *http.Request) (appPersonKey, bool),
	reply func(http.ResponseWriter, int, any), failure func(http.ResponseWriter, int, error)) {
	mux.HandleFunc("GET "+appDevPagePrefix+"api/slack", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		config, err := loadApp(b.team)
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		view, err := b.devSlackView(appLevel(config, person.User) == appLevelOwner)
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, http.StatusOK, view)
	})
	// What adding a channel with history takes: owners only, as adding.
	mux.HandleFunc("GET "+appDevPagePrefix+"api/slack/estimate", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		config, err := loadApp(b.team)
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		estimate, err := appSlackIngestEstimateFor(config, r.URL.Query().Get("channel"), r.URL.Query().Get("from"), time.Now())
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, estimate)
	})
	// Reading again (hi_knowledge.md, decision 13): everyone who builds
	// sees what it would read and cost; owners start it.
	mux.HandleFunc("GET "+appDevPagePrefix+"api/knowledge/again", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		config, err := loadApp(b.team)
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		estimate, err := appKnowledgeAgainFor(b.team, config, r.URL.Query().Get("count") == "yes")
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, http.StatusOK, map[string]any{"estimate": estimate, "progress": appKnowledgeAgainProgress(estimate.Again),
			"running": estimate.Again != nil && estimate.Again.Finished.IsZero()})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/knowledge/again", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		config, err := loadApp(b.team)
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		if appLevel(config, person.User) != appLevelOwner {
			failure(w, http.StatusForbidden, errors.New("only the app's owners start reading again"))
			return
		}
		again, err := appKnowledgeAgainStart(b.team, person.User, time.Now())
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		if b.channel != nil {
			b.channel.post(config.Channel, fmt.Sprintf(":brain: %s started reading %d files of the knowledge again, with today's page reader.", appMention(person.User), again.Total))
		}
		reply(w, http.StatusOK, map[string]any{"message": fmt.Sprintf("Reading %d files again, %d every two minutes. The memory stores again only the files whose pages changed.", again.Total, appKnowledgeAgainEach),
			"progress": appKnowledgeAgainProgress(&again), "running": true})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/slack", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			Add    string  `json:"add"`
			Label  string  `json:"label"`
			From   string  `json:"from"`
			Remove string  `json:"remove"`
			Memory *string `json:"memory"`
		}
		if err := decodeBody(r, 4096, &request); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		config, err := loadApp(b.team)
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		// Owners only, said here too: the list of what a developer may
		// call (appDevDeveloperRoutes) is not this change's only guard.
		if appLevel(config, person.User) != appLevelOwner {
			failure(w, http.StatusForbidden, errors.New("only the app's owners change the Slack channels the app records"))
			return
		}
		message := ""
		switch {
		case request.Memory != nil:
			text := strings.TrimSpace(*request.Memory)
			if utf8.RuneCountInString(text) > 2000 {
				failure(w, http.StatusBadRequest, errors.New("say what the knowledge keeps in up to 2,000 characters"))
				return
			}
			if text == appSlackMemoryDefault {
				text = ""
			}
			config.SlackMemory = text
			if err := saveApp(config); err != nil {
				failure(w, http.StatusInternalServerError, err)
				return
			}
			message = "Saved. The memory keeps this from the next message it takes in."
		case request.Add != "":
			added, err := appSlackIngestAdd(b.team, request.Add, person.User, request.Label, request.From, time.Now())
			if err != nil {
				failure(w, http.StatusBadRequest, err)
				return
			}
			message = fmt.Sprintf("The app records #%s now, %s. @%s posts a welcome there within a minute.", added.Name, appSlackIngestFromWords(added.From), appServerBotHandle)
			if b.channel != nil {
				b.channel.post(config.Channel, fmt.Sprintf(":ear: %s made the app record <#%s> (%s).", appMention(person.User), added.Channel, appSlackIngestFromWords(added.From)))
			}
		case request.Remove != "":
			removed, err := appSlackIngestRemove(b.team, request.Remove)
			if err != nil {
				failure(w, http.StatusBadRequest, err)
				return
			}
			message = fmt.Sprintf("The app doesn't record #%s any more. @%s says goodbye there. Its log stays.", firstNonEmpty(removed.Name, removed.Channel), appServerBotHandle)
			if b.channel != nil {
				b.channel.post(config.Channel, fmt.Sprintf(":ear: %s stopped the app recording <#%s>.", appMention(person.User), removed.Channel))
			}
		default:
			failure(w, http.StatusBadRequest, errors.New("add or remove a channel"))
			return
		}
		view, _ := b.devSlackView(true)
		reply(w, http.StatusOK, map[string]any{"message": message, "view": view})
	})
}
