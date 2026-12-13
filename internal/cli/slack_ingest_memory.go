package cli

// The memory of an app's ingestion channels (hi_slack_ingest.md, release
// 2): each app's broker takes in the channels it records, from the
// server's log, into a Hindsight bank of its own beside the lead's,
// <bank>-slack: the app's knowledge bank (hi_knowledge.md), shown as
// <app>-knowledge. A thread is one document, stored again when it changes and
// deleted when it is gone from the log; a file is one document, as
// Hindsight reads it (PDF, Office, HTML, text) or as a model wrote it out
// first (images, audio, video), and each canvas is one, as HTML. The app
// searches it at $HI_SLACK_URL/recall and /reflect, the lead with hi app
// slack recall, the dev box with hi dev slack recall: only the channels
// the app records now.

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	appSlackMemoryEvery = 2 * time.Minute
	// A pass stores at most this many threads, in calls of
	// appSlackMemoryBatch, and this many files, per channel: a long
	// history goes in over many passes, and the bank's model isn't
	// flooded.
	appSlackMemoryThreads = 40
	appSlackMemoryBatch   = 10
	appSlackMemoryFiles   = 6
	// appSlackMemoryMaxFile is the largest file Hindsight is given, and
	// appSlackMemoryMaxConvert the largest a model writes out.
	appSlackMemoryMaxFile    = 100 << 20
	appSlackMemoryMaxConvert = 20 << 20
	// appSlackMemoryMaxText is the largest text or data file the memory
	// reads (code, CSV, JSON, plain text): Hindsight reads text in chunks
	// of about 2,500 characters, each a model call: 400 calls a megabyte
	// (about $0.40 with glm-5.3-flash, $9 with gemini-4-hydrogen). A file
	// that big is data or a dump, not something people wrote.
	appSlackMemoryMaxText   = 512 << 10
	appSlackMemoryStateFile = "slack-memory.json"
	// appSlackMemoryVersion goes up when hi reads files differently: 2
	// reads HTML and text saved without an extension; 3 reads only the
	// kinds below (no CAD or firmware files, which looked like text), no
	// text over appSlackMemoryMaxText, and takes such files it took
	// before out of the bank.
	appSlackMemoryVersion = 3
)

// appSlackMemoryDefault is what the bank keeps when the owners said
// nothing.
const appSlackMemoryDefault = "Slack channels where people talk about development. Keep requirements, decisions, open questions, problems people report, ideas, and who asked for what for each product. Keep what shared files and canvases say."

// appSlackBank is the app's bank for its ingestion channels: its
// knowledge bank.
func appSlackBank(config appConfig) string { return config.madeAs() + "-slack" }

// appKnowledgeAlias is the knowledge bank's name as Hindsight shows it.
// The bank keeps its id, so nothing is read again (hi_knowledge.md,
// decision 2); hi's own calls use the id.
func appKnowledgeAlias(config appConfig) string { return config.Name + "-knowledge" }

// appKnowledgeSetAlias gives the bank its alias, shown in place of its
// id, and takes away one from the app's name before a rename.
func appKnowledgeSetAlias(team, bank, alias string) error {
	var now struct {
		Aliases []struct {
			Alias   string `json:"alias"`
			Primary bool   `json:"primary"`
		} `json:"aliases"`
	}
	if err := appHindsightDo(team, appHindsightRequest{Method: "GET", Path: appHindsightBankPath(bank, "/aliases")}, &now); err != nil {
		return err
	}
	have := false
	for _, each := range now.Aliases {
		switch {
		case each.Alias == alias:
			have = true
			if !each.Primary {
				if err := appHindsightDo(team, appHindsightRequest{Method: "PATCH", Path: appHindsightBankPath(bank, "/aliases/"+alias), JSON: map[string]bool{"primary": true}}, nil); err != nil {
					return err
				}
			}
		case strings.HasSuffix(each.Alias, "-knowledge"):
			if err := appHindsightDo(team, appHindsightRequest{Method: "DELETE", Path: appHindsightBankPath(bank, "/aliases/"+each.Alias)}, nil); err != nil {
				return err
			}
		}
	}
	if have {
		return nil
	}
	return appHindsightDo(team, appHindsightRequest{Method: "POST", Path: appHindsightBankPath(bank, "/aliases"), JSON: map[string]any{"alias": alias, "primary": true}}, nil)
}

// appSlackMemoryKinds are the files Hindsight reads itself, and those a
// model writes out first, by extension. Only these: a file of another
// kind is skipped even when it is text, such as a CAD model (.step) or
// firmware (.hex), whose "facts" are numbers no one asks about.
var (
	appSlackMemoryNative = map[string]bool{".pdf": true, ".docx": true, ".pptx": true, ".xlsx": true, ".xls": true, ".html": true, ".htm": true,
		".csv": true, ".json": true, ".xml": true, ".txt": true, ".md": true, ".markdown": true, ".ipynb": true}
	// appSlackMemoryData are the native kinds that are text: read only up
	// to appSlackMemoryMaxText.
	appSlackMemoryData = map[string]bool{".csv": true, ".json": true, ".xml": true, ".txt": true, ".md": true, ".markdown": true, ".ipynb": true}
	// appSlackMemoryText are code and text files, which go in as text.
	// Logs aren't: a machine wrote them.
	appSlackMemoryText = map[string]bool{".py": true, ".js": true, ".ts": true, ".go": true, ".java": true, ".c": true, ".cpp": true, ".h": true,
		".rs": true, ".rb": true, ".sql": true, ".yaml": true, ".yml": true, ".toml": true, ".ini": true, ".sh": true,
		".tsx": true, ".jsx": true, ".css": true, ".kt": true, ".swift": true, ".cs": true, ".php": true, ".r": true, ".m": true}
	appSlackMemoryImage = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}
	appSlackMemoryAudio = map[string]string{".mp3": "mp3", ".wav": "wav", ".m4a": "m4a", ".ogg": "ogg", ".flac": "flac", ".aac": "aac"}
	appSlackMemoryVideo = map[string]string{".mp4": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm"}
)

// ---------------------------------------------------------------------------
// Hindsight, in the app's memory box

// appHindsightRequest is one call to the app's Hindsight: JSON, or a file
// to take in (base64).
type appHindsightRequest struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	JSON   any    `json:"json,omitempty"`
	File   *struct {
		Name    string `json:"name"`
		Data    string `json:"data"`
		Request any    `json:"request"`
	} `json:"file,omitempty"`
}

// appHindsightScript runs in the memory box: Hindsight answers there only,
// on its own network. It reads the request on stdin, and prints the
// status and the answer.
const appHindsightScript = `import json, sys, urllib.request, base64, uuid
req = json.load(sys.stdin)
headers, data = {}, None
if req.get("file"):
    f = req["file"]
    b = "----hi" + uuid.uuid4().hex
    data = ("--%s\r\nContent-Disposition: form-data; name=\"request\"\r\n\r\n%s\r\n" % (b, json.dumps(f["request"]))).encode()
    data += ("--%s\r\nContent-Disposition: form-data; name=\"files\"; filename=\"%s\"\r\nContent-Type: application/octet-stream\r\n\r\n" % (b, f["name"].replace('"', ""))).encode()
    data += base64.b64decode(f["data"]) + ("\r\n--%s--\r\n" % b).encode()
    headers["Content-Type"] = "multipart/form-data; boundary=" + b
elif req.get("json") is not None:
    data = json.dumps(req["json"]).encode()
    headers["Content-Type"] = "application/json"
r = urllib.request.Request("http://127.0.0.1:8888" + req["path"], data=data, method=req["method"], headers=headers)
try:
    with urllib.request.urlopen(r, timeout=600) as resp:
        status, body = resp.status, resp.read()
except urllib.error.HTTPError as e:
    status, body = e.code, e.read()
sys.stdout.write(str(status) + "\n")
sys.stdout.buffer.write(body)
`

// appHindsightCall makes one call to the app's Hindsight; tests replace
// it.
var appHindsightCall = func(team string, request appHindsightRequest) (int, []byte, error) {
	engine, _, err := detectBoxEngine()
	if err != nil {
		return 0, nil, err
	}
	data, err := json.Marshal(request)
	if err != nil {
		return 0, nil, err
	}
	args := []string{"exec", "-i", appMemoryContainer(team), "python", "-c", appHindsightScript}
	if engine.name == "podman" {
		args = append([]string{"--events-backend", "none"}, args...)
	}
	var stdout, stderr bytes.Buffer
	if err := boxCommand(bytes.NewReader(data), &stdout, &stderr, engine.bin, args...); err != nil {
		return 0, nil, fmt.Errorf("the app's memory: %s", qFirstLine(stderr.String(), err.Error()))
	}
	first, body, _ := strings.Cut(stdout.String(), "\n")
	var status int
	fmt.Sscanf(first, "%d", &status)
	return status, []byte(body), nil
}

// appHindsightRunning says whether the app's memory box runs; tests
// replace it.
var appHindsightRunning = func(team string) bool {
	engine, _, err := detectBoxEngine()
	return err == nil && engine.state(appMemoryContainer(team)) == "running"
}

// appHindsightDo makes a call and reads its answer into out; an answer
// that isn't 2xx is an error.
func appHindsightDo(team string, request appHindsightRequest, out any) error {
	status, body, err := appHindsightCall(team, request)
	if err != nil {
		return err
	}
	if status < 200 || status > 299 {
		var failure struct {
			Detail any `json:"detail"`
		}
		json.Unmarshal(body, &failure)
		detail := ""
		if failure.Detail != nil {
			detail = fmt.Sprint(failure.Detail)
		}
		return fmt.Errorf("the app's memory answered %d to %s %s: %s", status, request.Method, request.Path,
			clipRunes(qFirstLine(detail, firstNonEmpty(strings.TrimSpace(string(body)), http.StatusText(status))), 300))
	}
	if out != nil {
		return json.Unmarshal(body, out)
	}
	return nil
}

func appHindsightBankPath(bank, rest string) string {
	return "/v1/default/banks/" + bank + rest
}

// ---------------------------------------------------------------------------
// the state: what is in the bank

type appSlackMemoryState struct {
	Bank    string `json:"bank"`
	Alias   string `json:"alias,omitempty"`   // the bank's alias, as set
	Mission string `json:"mission,omitempty"` // the bank's retain mission, as set
	// Queue is the work Hindsight has yet to do in the bank (operations
	// pending or processing), as it said at Asked: what hi gave it is in
	// its memory once Queue is 0.
	Queue int       `json:"queue"`
	Asked time.Time `json:"asked,omitempty"`
	// Background is Hindsight's other work in the bank: consolidation,
	// which builds summaries (observations) from what it stored. What hi
	// gave it can be searched without it.
	Background int `json:"background"`
	// Units are the conversations and files given to the memory, by
	// month (YYYY-MM): with the month's "memory" spend, what one costs.
	Units map[string]int `json:"units,omitempty"`
	// Channels by ID: what of each is in the bank.
	Channels map[string]*appSlackMemoryChannel `json:"channels,omitempty"`
	// Strategies are the bank's retain strategies as set, and Profile its
	// missions: their hashes.
	Strategies string `json:"strategies,omitempty"`
	Profile    string `json:"profile,omitempty"`
	// Collections are the documents each collection gave the memory, by
	// month: its share of the memory's spend, as a channel's Units.
	Collections map[string]map[string]int `json:"collections,omitempty"`
	// Again is the reading again an owner started (hi_knowledge.md,
	// decision 13).
	Again *appKnowledgeAgain `json:"again,omitempty"`
}

type appSlackMemoryChannel struct {
	// Threads are each thread's text's hash, as stored, by its first
	// message's ts.
	Threads map[string]string `json:"threads,omitempty"`
	// Files are each file's or canvas's (canvas:<id>) state: stored, the
	// canvas's version, or skip: and why.
	Files map[string]string `json:"files,omitempty"`
	// Paged are the files and canvases stored one item per page, from
	// the reader's pages (hi_knowledge.md, release 2); a stored file
	// that isn't here was stored whole, before it.
	Paged map[string]appKnowledgeStored `json:"paged,omitempty"`
	// Read is the log's last change this state has taken in.
	Read time.Time `json:"read,omitempty"`
	// Version is appSlackMemoryVersion when the channel was last read
	// whole: a new hi that reads more (files it skipped) reads it again.
	Version int `json:"version,omitempty"`
	// Given counts what this pass gave the memory; the pass adds it to
	// the month's Units.
	Given int `json:"-"`
	// Units are the conversations and files of this channel given to the
	// memory, by month: its share of the month's memory spend.
	Units    map[string]int `json:"units,omitempty"`
	Total    int            `json:"total"`   // threads in the log
	Waiting  int            `json:"waiting"` // threads and files not stored yet
	Error    string         `json:"error,omitempty"`
	Checked  time.Time      `json:"checked,omitempty"`
	FilesIn  int            `json:"files_in"` // files and canvases in the bank
	Skipped  int            `json:"skipped"`  // files the memory can't read
	Canvases int            `json:"canvases"` // canvases in the bank
}

var appSlackMemoryMu sync.Mutex

func appSlackMemoryStatePath(team string) string {
	return filepath.Join(appDir(team), appSlackMemoryStateFile)
}

func loadAppSlackMemory(team string) appSlackMemoryState {
	var state appSlackMemoryState
	readJSONFile(appSlackMemoryStatePath(team), &state)
	if state.Channels == nil {
		state.Channels = map[string]*appSlackMemoryChannel{}
	}
	return state
}

func saveAppSlackMemory(team string, state appSlackMemoryState) error {
	return writeJSONFile(appSlackMemoryStatePath(team), state, 0o600)
}

// ---------------------------------------------------------------------------
// the passes

// keepSlackMemory takes the app's ingestion channels into its memory every
// two minutes, until done is closed.
func (b *appBroker) keepSlackMemory(done <-chan struct{}, stderr io.Writer) {
	last := ""
	for {
		select {
		case <-done:
			return
		case <-time.After(appSlackMemoryEvery):
		}
		err := appSlackMemoryPass(b.team, time.Now())
		if message := fmt.Sprint(err); err != nil && message != last {
			fmt.Fprintf(stderr, "hi: the Slack channels' memory: %v\n", err)
			last = message
		} else if err == nil {
			last = ""
		}
	}
}

// appSlackMemoryPass takes in what changed in each channel the app records.
func appSlackMemoryPass(team string, now time.Time) error {
	appSlackMemoryMu.Lock()
	defer appSlackMemoryMu.Unlock()
	config, err := loadApp(team)
	if err != nil || len(config.SlackIngest) == 0 || !appMemoryOn(config) || !appHindsightRunning(team) {
		return err
	}
	state := loadAppSlackMemory(team)
	bank := appSlackBank(config)
	if err := appKnowledgeBankReady(team, config, &state); err != nil {
		return err
	}
	var failed error
	for _, sub := range config.SlackIngest {
		channel := state.Channels[sub.Channel]
		if channel == nil {
			channel = &appSlackMemoryChannel{}
			state.Channels[sub.Channel] = channel
		}
		channel.Given = 0
		err := appSlackMemoryChannelPass(team, bank, config, &state, sub, channel, now)
		if channel.Given > 0 {
			month := now.UTC().Format("2006-01")
			if state.Units == nil {
				state.Units = map[string]int{}
			}
			if channel.Units == nil {
				channel.Units = map[string]int{}
			}
			state.Units[month] += channel.Given
			channel.Units[month] += channel.Given
		}
		channel.Checked = now
		channel.Error = ""
		if err != nil {
			channel.Error = err.Error()
			failed = err
		}
		if err := saveAppSlackMemory(team, state); err != nil {
			return err
		}
	}
	if queue, background, err := appHindsightQueue(team, bank); err == nil {
		state.Queue, state.Background, state.Asked = queue, background, now
		if err := saveAppSlackMemory(team, state); err != nil {
			return err
		}
	}
	return failed
}

// appHindsightStoring are the operations that store what hi gave the
// bank; the rest (consolidation, mental models) is work in the background.
var appHindsightStoring = map[string]bool{"retain": true, "batch_retain": true, "file_convert_retain": true}

// appHindsightQueue is how many operations the bank has pending or in
// progress: storing, and in the background.
func appHindsightQueue(team, bank string) (storing, background int, err error) {
	for _, status := range []string{"pending", "processing"} {
		var answer struct {
			Total      int `json:"total"`
			Operations []struct {
				Type string `json:"operation_type"`
			} `json:"operations"`
		}
		if err := appHindsightDo(team, appHindsightRequest{Method: "GET", Path: appHindsightBankPath(bank, "/operations?limit=100&status="+status)}, &answer); err != nil {
			return 0, 0, err
		}
		seen := 0
		for _, op := range answer.Operations {
			seen++
			if appHindsightStoring[op.Type] {
				storing++
			} else {
				background++
			}
		}
		// More than one page: the rest counts as storing, to be safe.
		storing += max(0, answer.Total-seen)
	}
	return storing, background, nil
}

// appSlackLogChanged is when the channel's log last changed: its day
// files and channel.json.
func appSlackLogChanged(dir string) time.Time {
	var newest time.Time
	paths, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	paths = append(paths, filepath.Join(dir, slackIngestChannelFile))
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
	}
	return newest
}

// appSlackThread is a thread's messages, its first one first.
type appSlackThread struct {
	Root     string
	Messages []appChannelMessage
}

// appSlackThreadText is a thread as the memory reads it.
func appSlackThreadText(name string, thread appSlackThread) string {
	var text strings.Builder
	first := thread.Messages[0]
	switch {
	case strings.HasPrefix(thread.Root, "day:"):
		fmt.Fprintf(&text, "Slack #%s, messages of %s", name, appTSTime(first.TS).UTC().Format("2 Jan 2006"))
	case len(thread.Messages) > 1:
		fmt.Fprintf(&text, "Slack #%s, %s, a thread of %d messages", name, appTSTime(first.TS).UTC().Format("2 Jan 2006 15:04 UTC"), len(thread.Messages))
	default:
		fmt.Fprintf(&text, "Slack #%s, %s", name, appTSTime(first.TS).UTC().Format("2 Jan 2006 15:04 UTC"))
	}
	text.WriteString(":\n")
	for _, message := range thread.Messages {
		fmt.Fprintf(&text, "[%s] %s: %s\n", appTSTime(message.TS).UTC().Format("2006-01-02 15:04"), message.Name, message.Text)
		for _, file := range message.Files {
			fmt.Fprintf(&text, "  (shared the file %s)\n", file.Name)
		}
	}
	return text.String()
}

func appSlackHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:8])
}

func appSlackMemoryTags(sub appSlackIngest) []string {
	tags := []string{"channel:" + sub.Channel}
	if sub.Label != "" {
		tags = append(tags, "label:"+sub.Label)
	}
	return tags
}

func appSlackMemoryChannelPass(team, bank string, config appConfig, whole *appSlackMemoryState, sub appSlackIngest, state *appSlackMemoryChannel, now time.Time) error {
	if state.Threads == nil {
		state.Threads = map[string]string{}
	}
	if state.Files == nil {
		state.Files = map[string]string{}
	}
	dir := slackIngestDir(sub.Channel)
	changed := appSlackLogChanged(dir)
	if state.Waiting == 0 && !changed.IsZero() && !changed.After(state.Read) && state.Version == appSlackMemoryVersion {
		return nil
	}
	from, err := slackIngestFromTS(sub.From, sub.Added)
	if err != nil || from == "0" {
		from = ""
	}
	messages, _, err := slackIngestRead(dir, from, "", "", 0)
	if err != nil {
		return err
	}
	log := loadSlackIngestChannel(sub.Channel)
	name := firstNonEmpty(log.Name, sub.Name, sub.Channel)
	threads := map[string]*appSlackThread{}
	for _, message := range messages {
		root := firstNonEmpty(message.Thread, message.TS)
		if threads[root] == nil {
			threads[root] = &appSlackThread{Root: root}
		}
		threads[root].Messages = append(threads[root].Messages, message)
	}
	// A thread is a document; a day's messages that no one answered in a
	// thread are one together: each document costs Hindsight's own prompt
	// (about 3,300 tokens), so a message alone would cost that each time.
	docs := map[string]*appSlackThread{}
	for root, thread := range threads {
		// A reply whose thread began before the app's "from" has no first
		// message here; it stands on its own.
		sort.SliceStable(thread.Messages, func(i, j int) bool {
			return thread.Messages[i].TS == root || thread.Messages[j].TS != root && appTSBefore(thread.Messages[i].TS, thread.Messages[j].TS)
		})
		key := root
		if len(thread.Messages) == 1 {
			key = appSlackDayKey(root)
		}
		if docs[key] == nil {
			docs[key] = &appSlackThread{Root: key}
		}
		docs[key].Messages = append(docs[key].Messages, thread.Messages...)
	}
	var roots []string
	for key, doc := range docs {
		if strings.HasPrefix(key, "day:") {
			sort.SliceStable(doc.Messages, func(i, j int) bool { return appTSBefore(doc.Messages[i].TS, doc.Messages[j].TS) })
		}
		roots = append(roots, key)
	}
	threads = docs
	sort.Slice(roots, func(i, j int) bool {
		return appTSBefore(appSlackDocTS(threads[roots[i]]), appSlackDocTS(threads[roots[j]]))
	})
	tags := appSlackMemoryTags(sub)

	// Threads gone from the log: deleted in Slack.
	for root := range state.Threads {
		if threads[root] == nil {
			if err := appHindsightDo(team, appHindsightRequest{Method: "DELETE", Path: appHindsightBankPath(bank, "/documents/"+appSlackThreadDoc(sub.Channel, root))}, nil); err != nil && !strings.Contains(err.Error(), "404") {
				return err
			}
			delete(state.Threads, root)
		}
	}
	// New and changed threads, oldest first.
	var items []map[string]any
	var hashes []string
	var itemRoots []string
	waiting := 0
	for _, root := range roots {
		text := appSlackThreadText(name, *threads[root])
		hash := appSlackHash(text)
		if state.Threads[root] == hash {
			continue
		}
		waiting++
		if len(items) >= appSlackMemoryThreads {
			continue
		}
		metadata := map[string]string{"channel": sub.Channel, "channel_name": name}
		context := "A conversation in the Slack channel #" + name
		if strings.HasPrefix(root, "day:") {
			metadata["day"] = strings.TrimPrefix(root, "day:")
			context = "A day's messages in the Slack channel #" + name
		} else {
			metadata["thread"] = root
		}
		items = append(items, map[string]any{"content": text, "timestamp": appTSTime(appSlackDocTS(threads[root])).UTC().Format(time.RFC3339),
			"document_id": appSlackThreadDoc(sub.Channel, root), "update_mode": "replace", "tags": tags, "context": context, "metadata": metadata,
			"strategy": appKnowledgeSlack})
		hashes, itemRoots = append(hashes, hash), append(itemRoots, root)
	}
	for start := 0; start < len(items); start += appSlackMemoryBatch {
		end := min(start+appSlackMemoryBatch, len(items))
		body := map[string]any{"items": items[start:end], "async": true}
		if err := appHindsightDo(team, appHindsightRequest{Method: "POST", Path: appHindsightBankPath(bank, "/memories"), JSON: body}, nil); err != nil {
			state.Total, state.Waiting = len(roots), waiting
			return err
		}
		for i := start; i < end; i++ {
			state.Threads[itemRoots[i]] = hashes[i]
			waiting--
		}
		state.Given += end - start
	}
	state.Total = len(roots)

	// Files, and the channel's canvases.
	candidates := appSlackFileCandidates(sub, dir, name, messages, log)
	present := map[string]bool{}
	for _, each := range candidates {
		present[each.key] = true
	}
	// Files whose message was deleted.
	for key, was := range state.Files {
		if present[key] {
			continue
		}
		stored := state.Paged[key]
		delete(state.Files, key)
		delete(state.Paged, key)
		if !strings.HasPrefix(was, "skip") {
			doc := "slack-file:" + key
			if id, ok := strings.CutPrefix(key, "canvas:"); ok {
				doc = "slack-canvas:" + id
			}
			parts := stored.Parts
			if stored.Doc != "" {
				doc = stored.Doc // the app's document: its other places stay
			}
			// Out of the bank, unless the app's documents have it too:
			// then its tags lose the channel.
			appKnowledgeRetag(team, bank, config, whole, loadKnowledgeIndex(team), doc, parts)
		}
	}
	// A file the memory took before that it doesn't read now (a CAD
	// model, firmware, a text dump): out of the bank, once, when hi reads
	// files differently.
	if state.Version != appSlackMemoryVersion {
		for _, each := range candidates {
			if each.version != "stored" || state.Files[each.key] != "stored" {
				continue
			}
			info, err := os.Stat(each.path)
			if err != nil {
				continue
			}
			kind, ext := appSlackMemoryKind(each.path)
			why := appSlackMemorySkipWhy(kind, ext, info.Size())
			if why == "" {
				continue
			}
			if err := appHindsightDo(team, appHindsightRequest{Method: "DELETE", Path: appHindsightBankPath(bank, "/documents/"+each.doc)}, nil); err != nil && !strings.Contains(err.Error(), "404") {
				return err
			}
			state.Files[each.key] = why
		}
	}
	done := 0
	for _, each := range candidates {
		if was := state.Files[each.key]; was == each.version || strings.HasPrefix(was, "skip") && !strings.HasPrefix(each.key, "canvas:") &&
			!(was == appSlackSkipKind && appSlackMemoryReads(each.path)) {
			continue
		}
		if done >= appSlackMemoryFiles {
			waiting++
			continue
		}
		done++
		metadata := map[string]string{"channel": sub.Channel, "channel_name": name, "file": each.name}
		if each.message.TS != "" {
			metadata["thread"] = firstNonEmpty(each.message.Thread, each.message.TS)
		}
		var result string
		var err error
		if appKnowledgeReads(each.path, each.name) {
			if state.Paged == nil {
				state.Paged = map[string]appKnowledgeStored{}
			}
			// A file the app's documents have: tagged with the channel,
			// not read or stored again.
			sum, _ := knowledgeFileSum(each.path)
			if doc := loadKnowledgeIndex(team).bySum(sum); sum != "" && doc != nil && doc.Hindsight != "" && !strings.HasPrefix(doc.Hindsight, "slack-") && state.Files[each.key] == "" {
				state.Paged[each.key] = appKnowledgeStored{Doc: doc.Hindsight, Parts: doc.Parts, Pages: doc.Stored, Hash: doc.Hash, SHA256: sum}
				state.Files[each.key] = each.version
				if _, err := appKnowledgeRetag(team, bank, config, whole, loadKnowledgeIndex(team), doc.Hindsight, doc.Parts); err != nil {
					waiting++
					state.Waiting = waiting
					return fmt.Errorf("%s: %w", each.name, err)
				}
				continue
			}
			// Through the reader: one item per page.
			var stored appKnowledgeStored
			old := state.Paged[each.key]
			stored, result, err = appKnowledgeStoreFile(team, bank, appKnowledgeFile{path: each.path, name: each.name, doc: each.doc, context: each.context,
				where: "the Slack channel #" + name, tags: tags, metadata: metadata, when: appSlackCandidateTime(each)}, old.Parts, state.Files[each.key] != "" && old.Doc == "")
			if err == nil && result == "" {
				state.Paged[each.key] = stored
				// The app's documents may have it too (a new canvas
				// version stored again): their tags with it.
				if index := loadKnowledgeIndex(team); appKnowledgeShared(index, each.doc) {
					appKnowledgeRetag(team, bank, config, whole, index, each.doc, stored.Parts)
				}
			}
		} else {
			delete(state.Paged, each.key)
			result, err = appSlackMemoryFile(team, bank, each.path, each.name, each.doc, each.context, tags, metadata, state.Files[each.key] != "")
		}
		if err != nil {
			waiting++
			state.Waiting = waiting
			return fmt.Errorf("%s: %w", each.name, err)
		}
		if result != "" {
			state.Files[each.key] = result
		} else {
			state.Files[each.key] = each.version
			state.Given++
		}
	}
	state.FilesIn, state.Skipped, state.Canvases = 0, 0, 0
	for key, was := range state.Files {
		switch {
		case strings.HasPrefix(was, "skip"):
			state.Skipped++
		case strings.HasPrefix(key, "canvas:"):
			state.Canvases++
		default:
			state.FilesIn++
		}
	}
	state.Waiting = waiting
	if waiting == 0 {
		state.Read, state.Version = changed, appSlackMemoryVersion
	}
	return nil
}

// appSlackFileCandidate is a file shared in a channel, or one of its
// canvases: what the memory may store.
type appSlackFileCandidate struct {
	key, doc, path, name, context string
	message                       appChannelMessage
	version                       string
	canvas                        int64 // a canvas's version, in Unix seconds
}

// appSlackFileCandidates are a channel's files and canvases.
func appSlackFileCandidates(sub appSlackIngest, dir, name string, messages []appChannelMessage, log slackIngestChannel) []appSlackFileCandidate {
	var candidates []appSlackFileCandidate
	for _, message := range messages {
		for _, file := range message.Files {
			if file.ID == "" || file.Path == "" {
				continue
			}
			context := fmt.Sprintf("A file %s shared in the Slack channel #%s on %s", message.Name, name, appTSTime(message.TS).UTC().Format("2 Jan 2006"))
			if message.Text != "" {
				context += ", with the words: " + clipRunes(message.Text, 400)
			}
			candidates = append(candidates, appSlackFileCandidate{key: file.ID, doc: "slack-file:" + file.ID, path: filepath.Join(dir, file.Path), name: file.Name,
				context: context, message: message, version: "stored"})
		}
	}
	var canvasIDs []string
	for id := range log.Canvases {
		canvasIDs = append(canvasIDs, id)
	}
	sort.Strings(canvasIDs)
	for _, id := range canvasIDs {
		canvas := log.Canvases[id]
		candidates = append(candidates, appSlackFileCandidate{key: "canvas:" + id, doc: "slack-canvas:" + id, path: filepath.Join(dir, canvas.Path), name: canvas.Title + ".html",
			context: fmt.Sprintf("The canvas %q of the Slack channel #%s, its version of %s", canvas.Title, name, time.Unix(canvas.Updated, 0).UTC().Format("2 Jan 2006")),
			version: fmt.Sprint(canvas.Updated), canvas: canvas.Updated})
	}
	return candidates
}

// appSlackCandidateTime is when a file was shared, or a canvas changed.
func appSlackCandidateTime(each appSlackFileCandidate) time.Time {
	if each.message.TS != "" {
		return appTSTime(each.message.TS).UTC()
	}
	return time.Unix(each.canvas, 0).UTC()
}

func appSlackThreadDoc(channel, root string) string { return "slack:" + channel + ":" + root }

// appSlackDayKey is the document of a day's lone messages, by UTC day.
func appSlackDayKey(ts string) string { return "day:" + appTSTime(ts).UTC().Format("2006-01-02") }

// appSlackDocTS is when a document's first message was written.
func appSlackDocTS(doc *appSlackThread) string {
	if len(doc.Messages) == 0 {
		return ""
	}
	return doc.Messages[0].TS
}

// appSlackMemoryKind is how the memory reads a file: native (Hindsight
// reads it), text (as text), media (a model writes it out), or "" (it
// can't), and the extension it goes in with. Only a file saved without
// one (a canvas shared in a message before hi 2.6.323, an API document)
// is told by its first bytes.
func appSlackMemoryKind(path string) (kind, ext string) {
	ext = strings.ToLower(filepath.Ext(path))
	if ext != "" {
		// Its first bytes may look like text, as a CAD model's or
		// firmware's do, but only the kinds above are read.
		return appSlackMemoryKindOf(ext), ext
	}
	file, err := os.Open(path)
	if err != nil {
		return "", ext
	}
	defer file.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(file, head)
	sniffed := http.DetectContentType(head[:n])
	switch {
	case strings.HasPrefix(sniffed, "text/html"):
		return "native", ".html"
	case strings.HasPrefix(sniffed, "application/pdf"):
		return "native", ".pdf"
	case strings.HasPrefix(sniffed, "image/png"):
		return "media", ".png"
	case strings.HasPrefix(sniffed, "image/jpeg"):
		return "media", ".jpg"
	case strings.HasPrefix(sniffed, "text/plain"):
		return "text", ".txt"
	}
	return "", ext
}

// appSlackMemorySkipWhy says why the memory doesn't read a file of this
// kind (from appSlackMemoryKind) and size, or "" when it does.
func appSlackMemorySkipWhy(kind, ext string, size int64) string {
	switch {
	case kind == "":
		return appSlackSkipKind
	case (kind == "text" || appSlackMemoryData[ext]) && size > appSlackMemoryMaxText:
		return "skip: text larger than 512 KB"
	case kind == "native" && size > appSlackMemoryMaxFile:
		return "skip: larger than 100 MB"
	case kind == "media" && size > appSlackMemoryMaxConvert:
		return "skip: larger than 20 MB to write out"
	}
	return ""
}

// appSlackMemoryKindOf is how the memory reads a file by its extension.
func appSlackMemoryKindOf(ext string) string {
	switch {
	case appSlackMemoryNative[ext]:
		return "native"
	case appSlackMemoryText[ext]:
		return "text"
	case appSlackMemoryImage[ext] != "" || appSlackMemoryAudio[ext] != "" || appSlackMemoryVideo[ext] != "":
		return "media"
	}
	return ""
}

// appSlackMemoryFile gives the memory one file: as it is, when Hindsight
// reads it, or as a model wrote it out. It answers "skip: why" for a file
// the memory can't read, which it never tries again, or "" when stored.
func appSlackMemoryFile(team, bank, path, name, doc, context string, tags []string, metadata map[string]string, again bool) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "skip: not downloaded", nil
	}
	kind, ext := appSlackMemoryKind(path)
	if again {
		// A new version (a canvas): the old one goes first.
		appHindsightDo(team, appHindsightRequest{Method: "DELETE", Path: appHindsightBankPath(bank, "/documents/"+doc)}, nil)
	}
	if why := appSlackMemorySkipWhy(kind, ext, info.Size()); why != "" {
		return why, nil
	}
	switch kind {
	case "native":
		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		request := appHindsightRequest{Method: "POST", Path: appHindsightBankPath(bank, "/files/retain")}
		request.File = &struct {
			Name    string `json:"name"`
			Data    string `json:"data"`
			Request any    `json:"request"`
		}{Name: appSafeFileName(name) + appSlackExt(name, ext), Data: base64.StdEncoding.EncodeToString(data),
			Request: map[string]any{"files_metadata": []map[string]any{{"document_id": doc, "tags": tags, "context": context, "metadata": metadata}}}}
		return "", appHindsightDo(team, request, nil)
	case "text":
		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		item := map[string]any{"content": "The file " + name + ":\n" + string(data), "document_id": doc, "update_mode": "replace", "tags": tags,
			"context": context, "metadata": metadata}
		return "", appHindsightDo(team, appHindsightRequest{Method: "POST", Path: appHindsightBankPath(bank, "/memories"),
			JSON: map[string]any{"items": []any{item}, "async": true}}, nil)
	case "media":
		// What a model wrote out is kept beside the file, so it is written
		// once: a new memory system later reads it again for free.
		textPath := path + ".txt"
		text := ""
		if data, err := os.ReadFile(textPath); err == nil {
			text = string(data)
		} else {
			if text, err = appSlackConvert(team, path, ext); err != nil {
				return "", err
			}
			if err := writeFileAtomic(textPath, []byte(text), 0o600); err != nil {
				return "", err
			}
		}
		if strings.TrimSpace(text) == "" {
			return "skip: nothing to read in it", nil
		}
		item := map[string]any{"content": "The file " + name + ":\n" + text, "document_id": doc, "update_mode": "replace", "tags": tags,
			"context": context, "metadata": metadata}
		return "", appHindsightDo(team, appHindsightRequest{Method: "POST", Path: appHindsightBankPath(bank, "/memories"),
			JSON: map[string]any{"items": []any{item}, "async": true}}, nil)
	}
	return appSlackSkipKind, nil
}

// appSlackSkipKind is a file the memory can't read: tried again when a
// new hi reads it (appSlackMemoryReads).
const appSlackSkipKind = "skip: a kind of file the memory can't read"

func appSlackMemoryReads(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	if knowledgeKind(path) == "cad" {
		return appKnowledgeReads(path, path) // the reader's, since hi 2.6.446
	}
	kind, ext := appSlackMemoryKind(path)
	return appSlackMemorySkipWhy(kind, ext, info.Size()) == ""
}

// appSlackExt keeps a file's extension on the name Hindsight gets, which
// picks its reader by it.
func appSlackExt(name, ext string) string {
	if strings.HasSuffix(strings.ToLower(appSafeFileName(name)), ext) {
		return ""
	}
	return ext
}

// appSlackConvert has a model write out an image, a recording, or a
// video, through the app's models proxy, so its spend is the app's, as
// "slack-memory"; tests replace it.
var appSlackConvert = func(team, path, ext string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	encoded := base64.StdEncoding.EncodeToString(data)
	var part map[string]any
	ask := "This file was shared in a Slack channel. Write out what it holds, as plain text, for a memory that is searched later. "
	switch {
	case appSlackMemoryImage[ext] != "":
		part = map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:" + appSlackMemoryImage[ext] + ";base64," + encoded}}
		ask += "Write all the text it shows, word for word, then what it shows: a screenshot's screen, a diagram's parts and arrows, a photo's subject."
	case appSlackMemoryAudio[ext] != "":
		part = map[string]any{"type": "input_audio", "input_audio": map[string]string{"data": encoded, "format": appSlackMemoryAudio[ext]}}
		ask += "Write a transcript, with who speaks when that is clear."
	default:
		part = map[string]any{"type": "video_url", "video_url": map[string]string{"url": "data:" + appSlackMemoryVideo[ext] + ";base64," + encoded}}
		ask += "Write a transcript of what is said, then what it shows, step by step: a screen recording's screens and clicks."
	}
	ask += " No preamble."
	choice := loadServerModels().SlackFiles
	ask_ := map[string]any{"model": choice.Model,
		"messages": []any{map[string]any{"role": "user", "content": []any{map[string]string{"type": "text", "text": ask}, part}}}}
	if choice.Thinking != "" {
		ask_["reasoning_effort"] = choice.Thinking
	}
	body, _ := json.Marshal(ask_)
	request, err := http.NewRequest("POST", "http://hi/api/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	answer := &appMemoryWriter{header: http.Header{}}
	newAppModelsProxy(team, appOpenRouterUpstream, "slack-memory").ServeHTTP(answer, request)
	var reply struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	json.Unmarshal(answer.body.Bytes(), &reply)
	switch {
	case reply.Error != nil:
		return "", errors.New("the model: " + reply.Error.Message)
	case answer.status >= 300:
		return "", fmt.Errorf("the model answered %d: %s", answer.status, qFirstLine(answer.body.String(), ""))
	case len(reply.Choices) == 0:
		return "", errors.New("the model answered nothing")
	}
	return reply.Choices[0].Message.Content, nil
}

// appMemoryWriter keeps an answer in memory.
type appMemoryWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *appMemoryWriter) Header() http.Header { return w.header }
func (w *appMemoryWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}
func (w *appMemoryWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(data)
}

// ---------------------------------------------------------------------------
// searching it

// appSlackSearchRequest is a search of the app's channels' memory.
type appSlackSearchRequest struct {
	Query    string   `json:"query"`
	Channels []string `json:"channels,omitempty"` // IDs or names; all the app records by default
	Labels   []string `json:"labels,omitempty"`
	// MaxTokens bounds the memories recall gives, or reflect's answer.
	MaxTokens int `json:"max_tokens,omitempty"`
	// Channel is one channel, as Channels.
	Channel string `json:"channel,omitempty"`
	// Collections narrow it to the app's document collections; Collection
	// is one. With neither channels nor collections, it is every channel
	// and every collection.
	Collections []string `json:"collections,omitempty"`
	Collection  string   `json:"collection,omitempty"`
	// Source is docs (the documents only) or slack (the channels only).
	Source string `json:"source,omitempty"`
	// Since and Until bound when it was said or dated: a ts, a date, a
	// time ago (7d).
	Since string `json:"since,omitempty"`
	Until string `json:"until,omitempty"`
	// Limit is the most results a search gives (20, at most 100).
	Limit int `json:"limit,omitempty"`
	// from is the socket it came on: the lead and the dev box don't read
	// app_only collections.
	from string
}

// appSlackMemoryHit is one memory, as the app gets it.
type appSlackMemoryHit struct {
	Text    string `json:"text"`
	When    string `json:"when,omitempty"`
	Channel string `json:"channel,omitempty"`
	Name    string `json:"channel_name,omitempty"`
	Thread  string `json:"thread,omitempty"`
	File    string `json:"file,omitempty"`
	Page    string `json:"page,omitempty"` // the file's page, for a file read into pages
	// Collection and Doc say which of the app's documents it is from:
	// GET /documents/<doc>.
	Collection string   `json:"collection,omitempty"`
	Doc        string   `json:"doc,omitempty"`
	Document   string   `json:"document,omitempty"`
	Entities   []string `json:"entities,omitempty"`
	Score      float64  `json:"score,omitempty"`
	// Sources are where it comes from: its own page or thread, or, for a
	// summary, those of the facts it was made from.
	Sources []knowledgeSource `json:"sources"`
}

// appSlackSearch is recall (reflect false) or reflect over the channels
// and collections the request reaches, and only those. Each result
// carries its sources.
func appSlackSearch(config appConfig, request appSlackSearchRequest, reflect bool, allowed func(string) bool) (any, error) {
	query := strings.TrimSpace(request.Query)
	if query == "" {
		return nil, errors.New("ask something: query is empty")
	}
	if !appMemoryOn(config) {
		return nil, errors.New("the app's memory is off (\"memory\": \"off\"); its channels are read at /messages only")
	}
	if !appHindsightRunning(config.Name) {
		return nil, errors.New("the app's memory isn't running: it runs while the app's service does")
	}
	scope, err := knowledgeScopeOf(config, request, allowed, time.Now())
	if err != nil {
		return nil, err
	}
	var tags []string
	for channel := range scope.channels {
		tags = append(tags, "channel:"+channel)
	}
	index := loadKnowledgeIndex(config.Name)
	hidden := false
	if request.from == knowledgeFromLead || request.from == knowledgeFromDev {
		for _, collection := range index.Collections {
			hidden = hidden || collection.AppOnly
		}
	}
	if scope.allDocs && len(index.Documents) > 0 && !hidden {
		tags = append(tags, "source:docs") // every document
	} else {
		for name := range scope.collections {
			tags = append(tags, "collection:"+name)
		}
	}
	sort.Strings(tags)
	maxTokens := request.MaxTokens
	if maxTokens <= 0 || maxTokens > 16000 {
		maxTokens = 4096
	}
	bank := appSlackBank(config)
	body := map[string]any{"query": query, "tags": tags, "tags_match": "any_strict", "max_tokens": maxTokens}
	bases := knowledgeSlackBases(config)
	dated := !scope.since.IsZero() || !scope.until.IsZero()
	if reflect {
		if dated {
			body["query"] = query + "\n\n(Only what was said or dated " + knowledgeScopeWords(scope) + ".)"
		}
		body["include"] = map[string]any{"facts": map[string]any{}}
		var answer struct {
			Text    string `json:"text"`
			BasedOn struct {
				Memories []knowledgeFact `json:"memories"`
			} `json:"based_on"`
		}
		if err := appHindsightDo(config.Name, appHindsightRequest{Method: "POST", Path: appHindsightBankPath(bank, "/reflect"), JSON: body}, &answer); err != nil {
			return nil, appSlackNoBank(err)
		}
		sources := []knowledgeSource{}
		for _, fact := range answer.BasedOn.Memories {
			sources = knowledgeAddSource(sources, fact.source(bases))
		}
		return map[string]any{"text": answer.Text, "sources": sources}, nil
	}
	body["include"] = map[string]any{"source_facts": map[string]any{}}
	if dated {
		window := map[string]string{}
		if !scope.since.IsZero() {
			window["start"] = scope.since.UTC().Format(time.RFC3339)
		}
		if !scope.until.IsZero() {
			window["end"] = scope.until.UTC().Format(time.RFC3339)
		}
		body["temporal_window"] = window
	}
	var answer struct {
		Results []struct {
			knowledgeFact
			Entities    []string `json:"entities"`
			SourceFacts []string `json:"source_fact_ids"`
			Scores      struct {
				Final float64 `json:"final"`
			} `json:"scores"`
		} `json:"results"`
		SourceFacts map[string]knowledgeFact `json:"source_facts"`
	}
	if err := appHindsightDo(config.Name, appHindsightRequest{Method: "POST", Path: appHindsightBankPath(bank, "/memories/recall"), JSON: body}, &answer); err != nil {
		return nil, appSlackNoBank(err)
	}
	hits := []appSlackMemoryHit{}
	for _, result := range answer.Results {
		when := firstNonEmpty(result.OccurredFrom, result.MentionedAt)
		if dated {
			at, err := time.Parse(time.RFC3339Nano, when)
			if err != nil || !scope.in(at) {
				continue
			}
		}
		m := result.Metadata
		hit := appSlackMemoryHit{Text: result.Text, When: when, Channel: m["channel"], Name: m["channel_name"], Thread: m["thread"], File: m["file"], Page: m["page"],
			Collection: m["collection"], Doc: m["document"], Document: result.Document, Entities: result.Entities, Score: result.Scores.Final, Sources: []knowledgeSource{}}
		hit.Sources = knowledgeAddSource(hit.Sources, result.source(bases))
		for _, id := range result.SourceFacts {
			if fact, ok := answer.SourceFacts[id]; ok {
				hit.Sources = knowledgeAddSource(hit.Sources, fact.source(bases))
			}
		}
		hits = append(hits, hit)
	}
	return map[string]any{"memories": hits}, nil
}

// knowledgeFact is a memory as Hindsight gives it, in recall and in an
// answer's evidence.
type knowledgeFact struct {
	Text         string            `json:"text"`
	OccurredFrom string            `json:"occurred_start"`
	MentionedAt  string            `json:"mentioned_at"`
	Document     string            `json:"document_id"`
	Metadata     map[string]string `json:"metadata"`
}

// source is where a memory comes from, by its metadata: a document's
// page, a file shared in Slack, a thread or a day of a channel. Empty for
// a summary: its sources are the facts it was made from.
func (fact knowledgeFact) source(bases map[string]string) knowledgeSource {
	m := fact.Metadata
	if len(m) == 0 {
		return knowledgeSource{}
	}
	var page int
	fmt.Sscan(m["page"], &page)
	source := knowledgeSource{File: m["file"], Page: page, Collection: m["collection"], Document: m["document"], Channel: m["channel"], ChannelName: m["channel_name"]}
	if source.Channel != "" {
		source.Thread, source.TS = m["thread"], m["thread"]
		source.Link = knowledgeSlackLink(bases[source.Channel], source.Channel, source.TS, "")
		if source.TS == "" {
			source.Link = knowledgeSlackLink("", source.Channel, "", "")
		}
	}
	return source
}

// knowledgeAddSource adds a source, once.
func knowledgeAddSource(sources []knowledgeSource, source knowledgeSource) []knowledgeSource {
	if source == (knowledgeSource{}) || slices.Contains(sources, source) {
		return sources
	}
	return append(sources, source)
}

// knowledgeScopeWords says a scope's since and until, for the answer's
// model.
func knowledgeScopeWords(scope knowledgeScope) string {
	switch {
	case !scope.since.IsZero() && !scope.until.IsZero():
		return "from " + scope.since.UTC().Format("2006-01-02") + " to " + scope.until.UTC().Format("2006-01-02")
	case !scope.since.IsZero():
		return "from " + scope.since.UTC().Format("2006-01-02") + " on"
	}
	return "before " + scope.until.UTC().Format("2006-01-02")
}

// appSlackNoBank says the bank isn't there yet in words.
func appSlackNoBank(err error) error {
	if strings.Contains(err.Error(), "answered 404") {
		return errors.New("the app's memory hasn't taken in its channels or documents yet: it starts within two minutes of the first one")
	}
	return err
}
