package cli

// The knowledge's documents (hi_knowledge.md, release 3): collections of
// files the app's code uploads, kept in the app's folder, knowledge/:
//
//	index.json              the collections, and every document: its places, state, cost
//	files/<sha256><ext>     the file as uploaded
//	files/<sha256><ext>.pages/   its pages, as the reader wrote them (knowledge_reader.go)
//
// A file is known by its sha256 in all of an app's sources: uploaded
// again, to another collection, or shared in a Slack channel the app
// records, it is read and stored once, and its places are the tags of its
// one document in the bank. The requests only change index.json; the
// app's knowledge worker (keepKnowledge) reads, stores, tags and deletes,
// under the memory's lock, a file at a time.

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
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
	"strings"
	"sync"
	"time"
)

const (
	knowledgeIndexName = "index.json"
	// appKnowledgeMaxUpload is the largest file an upload takes.
	appKnowledgeMaxUpload = 100 << 20
	// knowledgeFromHeader says which socket a request came on: hi sets it,
	// over whatever the caller sent.
	knowledgeFromHeader = "X-Hi-Knowledge-From"
)

// Where a request came from.
const (
	knowledgeFromProduction = "production"
	knowledgeFromPreview    = "preview"
	knowledgeFromDev        = "dev"
	knowledgeFromLead       = "lead"
)

// A document's state.
const (
	knowledgeReading   = "reading"
	knowledgeStoring   = "storing"
	knowledgeDone      = "done"
	knowledgeFailed    = "failed"
	knowledgeWaiting   = "waiting" // a kind a later hi reads
	knowledgeDeleting  = "deleting"
	knowledgeUnpacking = "unpacking" // a zip, into documents
)

// What the worker has to do for a document.
const (
	knowledgeDoStore  = "store"
	knowledgeDoRetag  = "retag"
	knowledgeDoDelete = "delete"
	knowledgeDoUnpack = "unpack"
)

var (
	knowledgeCollectionName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	knowledgeExt            = regexp.MustCompile(`^\.[a-z0-9]{1,10}$`)
)

// knowledgeIndex is index.json.
type knowledgeIndex struct {
	Collections map[string]*knowledgeCollection `json:"collections"`
	Documents   map[string]*knowledgeDoc        `json:"documents"`
}

// knowledgeHides says whether a reader doesn't see app_only collections:
// hi's lead and the dev box.
func knowledgeHides(from string) bool {
	return from == knowledgeFromLead || from == knowledgeFromDev
}

// appOnly says whether a place is in an app_only collection.
func (index knowledgeIndex) appOnly(place knowledgePlace) bool {
	collection := index.Collections[place.Collection]
	return collection != nil && collection.AppOnly
}

// knowledgeSeen is the index as a reader sees it: with hide, without the
// app_only collections and the documents only in them.
func knowledgeSeen(index knowledgeIndex, hide bool) knowledgeIndex {
	if !hide {
		return index
	}
	seen := knowledgeIndex{Collections: map[string]*knowledgeCollection{}, Documents: map[string]*knowledgeDoc{}}
	for name, collection := range index.Collections {
		if !collection.AppOnly {
			seen.Collections[name] = collection
		}
	}
	for id, doc := range index.Documents {
		shown := *doc
		shown.Places = slices.DeleteFunc(slices.Clone(doc.Places), index.appOnly)
		if len(doc.Places) > 0 && len(shown.Places) == 0 {
			continue
		}
		seen.Documents[id] = &shown
	}
	return seen
}

type knowledgeCollection struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// AppOnly is a collection only the app's code reads: hi's lead and
	// the dev box leave it out.
	AppOnly bool      `json:"app_only,omitempty"`
	By      string    `json:"by,omitempty"`
	Made    time.Time `json:"made"`
}

// knowledgePlace is where a document is: a collection, under the name it
// was uploaded with.
type knowledgePlace struct {
	Collection string    `json:"collection"`
	Name       string    `json:"name"`
	Date       string    `json:"date,omitempty"` // YYYY-MM-DD, as the uploader said
	By         string    `json:"by,omitempty"`   // production, preview, dev, or a person's Slack ID
	Preview    bool      `json:"preview,omitempty"`
	Added      time.Time `json:"added"`
	// Zip is the zip document this place came out of.
	Zip string `json:"zip,omitempty"`
}

// knowledgeDoc is a document: one file, in one or more places.
type knowledgeDoc struct {
	ID     string           `json:"id"` // the first 16 hex of its sha256
	SHA256 string           `json:"sha256"`
	Name   string           `json:"name"` // as first uploaded
	Ext    string           `json:"ext"`
	Kind   string           `json:"kind"`
	Size   int64            `json:"size"`
	Places []knowledgePlace `json:"places"`
	State  string           `json:"state"`
	Error  string           `json:"error,omitempty"`
	// Pending is what the worker has left to do: store, retag, delete.
	Pending string `json:"pending,omitempty"`
	// Hindsight is its document in the bank: file:<id>, or a Slack
	// file's own (slack-file:<id>) when Slack had it first; Parts its
	// parts there.
	Hindsight string  `json:"hindsight,omitempty"`
	Parts     int     `json:"parts,omitempty"`
	Pages     int     `json:"pages"`
	Inside    int     `json:"inside,omitempty"` // a zip's files
	Stored    int     `json:"stored,omitempty"` // pages in the memory
	Hash      string  `json:"hash,omitempty"`   // knowledgePagesHash, as stored
	Cost      float64 `json:"cost"`             // reading it, in USD
	// Replaces are the older versions (the same name in the same
	// collection) that leave when this one is stored.
	Replaces []string  `json:"replaces,omitempty"`
	Added    time.Time `json:"added"`
	Done     time.Time `json:"done,omitzero"`
}

func knowledgeRoot(team string) string { return filepath.Join(appDir(team), "knowledge") }

func knowledgeDocPath(team string, doc *knowledgeDoc) string {
	return filepath.Join(knowledgeRoot(team), "files", doc.SHA256+doc.Ext)
}

var knowledgeMu sync.Mutex

func loadKnowledgeIndex(team string) knowledgeIndex {
	var index knowledgeIndex
	readJSONFile(filepath.Join(knowledgeRoot(team), knowledgeIndexName), &index)
	if index.Collections == nil {
		index.Collections = map[string]*knowledgeCollection{}
	}
	if index.Documents == nil {
		index.Documents = map[string]*knowledgeDoc{}
	}
	return index
}

// knowledgeUpdate changes index.json: one change at a time.
func knowledgeUpdate(team string, change func(*knowledgeIndex) error) error {
	knowledgeMu.Lock()
	defer knowledgeMu.Unlock()
	root := knowledgeRoot(team)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	unlock, err := lockFile(filepath.Join(root, "index.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	index := loadKnowledgeIndex(team)
	if err := change(&index); err != nil {
		return err
	}
	return writeJSONFile(filepath.Join(root, knowledgeIndexName), index, 0o600)
}

// knowledgeBySum is the document of a file, by its sha256.
func (index knowledgeIndex) bySum(sum string) *knowledgeDoc {
	if doc := index.Documents[sum[:16]]; doc != nil && doc.SHA256 == sum {
		return doc
	}
	return nil
}

// knowledgeWake starts an app's worker at once, after an upload.
var (
	knowledgeWakeMu sync.Mutex
	knowledgeWakes  = map[string]chan struct{}{}
)

func knowledgeWakeChannel(team string) chan struct{} {
	knowledgeWakeMu.Lock()
	defer knowledgeWakeMu.Unlock()
	if knowledgeWakes[team] == nil {
		knowledgeWakes[team] = make(chan struct{}, 1)
	}
	return knowledgeWakes[team]
}

func appKnowledgeWake(team string) {
	select {
	case knowledgeWakeChannel(team) <- struct{}{}:
	default:
	}
}

// keepKnowledge stores the uploaded documents, and reads files again when
// an owner said so: at once after an upload, else every two minutes.
func (b *appBroker) keepKnowledge(done <-chan struct{}, stderr io.Writer) {
	wake := knowledgeWakeChannel(b.team)
	last := ""
	for {
		select {
		case <-done:
			return
		case <-wake:
		case <-time.After(appSlackMemoryEvery):
		}
		err := appKnowledgeWork(b.team, time.Now())
		if message := fmt.Sprint(err); err != nil && message != last {
			fmt.Fprintf(stderr, "hi: the knowledge's documents: %v\n", err)
			last = message
		} else if err == nil {
			last = ""
		}
	}
}

// ---------------------------------------------------------------------------
// the bank and its tags

// appKnowledgeBankReady makes the knowledge's bank, with its profile,
// alias and retain strategies, when they aren't as they should be.
func appKnowledgeBankReady(team string, config appConfig, state *appSlackMemoryState) error {
	bank := appSlackBank(config)
	mission := firstNonEmpty(strings.TrimSpace(config.SlackMemory), appSlackMemoryDefault)
	profile := map[string]any{"retain_mission": mission, "reflect_mission": appKnowledgeReflectMission}
	if hash := appKnowledgeStrategiesHash(profile); state.Bank != bank || state.Mission != mission || state.Profile != hash {
		if err := appHindsightDo(team, appHindsightRequest{Method: "PUT", Path: appHindsightBankPath(bank, ""), JSON: profile}, nil); err != nil {
			return err
		}
		state.Bank, state.Mission, state.Profile = bank, mission, hash
		saveAppSlackMemory(team, *state)
	}
	// Its name as the knowledge's bank; a memory that refuses it is tried
	// again next pass, and stores what it is given meanwhile.
	if alias := appKnowledgeAlias(config); state.Alias != alias {
		if err := appKnowledgeSetAlias(team, bank, alias); err == nil {
			state.Alias = alias
			saveAppSlackMemory(team, *state)
		}
	}
	// Each source's retain strategy: threads concise, documents in full.
	if strategies := appKnowledgeStrategies(mission); state.Strategies != appKnowledgeStrategiesHash(strategies) {
		if err := appHindsightDo(team, appHindsightRequest{Method: "PATCH", Path: appHindsightBankPath(bank, "/config"),
			JSON: map[string]any{"updates": map[string]any{"retain_strategies": strategies}}}, nil); err != nil {
			return err
		}
		state.Strategies = appKnowledgeStrategiesHash(strategies)
		saveAppSlackMemory(team, *state)
	}
	return nil
}

const appKnowledgeReflectMission = "Answer from what people said in the app's Slack channels, the files and canvases shared there, and the documents uploaded to the app. Say where each answer comes from: the channel, who said it and when, or the file and its page."

// appKnowledgeTags are the tags of a document in the bank: every place it
// is, in the app's collections and channels. None: it is nowhere.
func appKnowledgeTags(config appConfig, state *appSlackMemoryState, index knowledgeIndex, hindsight string) []string {
	var tags []string
	add := func(more ...string) {
		for _, tag := range more {
			if !slices.Contains(tags, tag) {
				tags = append(tags, tag)
			}
		}
	}
	preview, places := true, 0
	for _, doc := range index.Documents {
		if doc.Hindsight != hindsight || doc.Pending == knowledgeDoDelete {
			continue
		}
		for _, place := range doc.Places {
			add("source:docs", "collection:"+place.Collection)
			preview = preview && place.Preview
			places++
		}
	}
	slack := false
	for _, sub := range config.SlackIngest {
		channel := state.Channels[sub.Channel]
		if channel == nil {
			continue
		}
		own := ""
		if key, ok := strings.CutPrefix(hindsight, "slack-file:"); ok {
			own = key
		} else if id, ok := strings.CutPrefix(hindsight, "slack-canvas:"); ok {
			own = "canvas:" + id
		}
		if was := channel.Files[own]; own != "" && was != "" && !strings.HasPrefix(was, "skip") && channel.Paged[own].Doc == "" {
			add(appSlackMemoryTags(sub)...)
			slack = true
			continue
		}
		for _, stored := range channel.Paged {
			if stored.Doc == hindsight {
				add(appSlackMemoryTags(sub)...)
				slack = true
				break
			}
		}
	}
	// Only a trial upload: shared in a channel, it is real.
	if places > 0 && preview && !slack {
		add("from:preview")
	}
	return tags
}

// appKnowledgeRetag gives a document in the bank the tags of every place
// it is now, or deletes it when it is nowhere. It says whether it
// deleted it.
func appKnowledgeRetag(team, bank string, config appConfig, state *appSlackMemoryState, index knowledgeIndex, hindsight string, parts int) (bool, error) {
	tags := appKnowledgeTags(config, state, index, hindsight)
	if len(tags) == 0 {
		return true, appKnowledgeDelete(team, bank, hindsight, parts)
	}
	for part := 1; part <= max(1, parts); part++ {
		err := appHindsightDo(team, appHindsightRequest{Method: "PATCH", Path: appHindsightBankPath(bank, "/documents/"+appKnowledgePartDoc(hindsight, part)),
			JSON: map[string]any{"tags": tags}}, nil)
		if err != nil && !strings.Contains(err.Error(), "404") {
			return false, err
		}
	}
	return false, nil
}

// appKnowledgeShared says whether one of the app's documents is a
// Slack file's document too: then it stays when the file leaves Slack.
func appKnowledgeShared(index knowledgeIndex, hindsight string) bool {
	for _, doc := range index.Documents {
		if doc.Hindsight == hindsight && doc.Pending != knowledgeDoDelete && len(doc.Places) > 0 {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// the worker

// appKnowledgeWork does what the documents have left to do, and reads
// files again when an owner started it.
func appKnowledgeWork(team string, now time.Time) error {
	appSlackMemoryMu.Lock()
	defer appSlackMemoryMu.Unlock()
	config, err := loadApp(team)
	if err != nil || !appMemoryOn(config) || !appHindsightRunning(team) {
		return err
	}
	if err := knowledgeWaitingRead(team); err != nil {
		return err
	}
	index := loadKnowledgeIndex(team)
	state := loadAppSlackMemory(team)
	appKnowledgeAgainTake(team, config, &state)
	again := state.Again != nil && state.Again.Finished.IsZero()
	var ids []string
	for id, doc := range index.Documents {
		if doc.Pending != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 && !again {
		return nil
	}
	if err := appKnowledgeBankReady(team, config, &state); err != nil {
		return err
	}
	bank := appSlackBank(config)
	sort.Slice(ids, func(i, j int) bool { return index.Documents[ids[i]].Added.Before(index.Documents[ids[j]].Added) })
	var failed error
	for _, id := range ids {
		if err := appKnowledgeDocWork(team, bank, config, &state, id, now); err != nil {
			failed = err
			break // the memory may be down: the rest wait for the next pass
		}
	}
	if again {
		if err := appKnowledgeAgainPass(team, bank, config, &state, now); err != nil {
			state.Again.Error = err.Error()
			failed = err
		}
	}
	if err := saveAppSlackMemory(team, state); err != nil {
		return err
	}
	return failed
}

// appKnowledgeDocWork does what one document has left to do.
func appKnowledgeDocWork(team, bank string, config appConfig, state *appSlackMemoryState, id string, now time.Time) error {
	index := loadKnowledgeIndex(team)
	doc := index.Documents[id]
	if doc == nil {
		return nil
	}
	set := func(change func(doc *knowledgeDoc)) error {
		return knowledgeUpdate(team, func(index *knowledgeIndex) error {
			if each := index.Documents[id]; each != nil {
				change(each)
			}
			return nil
		})
	}
	switch doc.Pending {
	case knowledgeDoDelete:
		if doc.Hindsight != "" {
			// Others' tags only, when Slack has the file too.
			others := index
			others.Documents = map[string]*knowledgeDoc{}
			for key, each := range index.Documents {
				if key != id {
					others.Documents[key] = each
				}
			}
			if _, err := appKnowledgeRetag(team, bank, config, state, others, doc.Hindsight, doc.Parts); err != nil {
				return err
			}
		}
		path := knowledgeDocPath(team, doc)
		os.RemoveAll(knowledgePagesDir(path))
		os.Remove(knowledgePagesDir(path) + ".lock")
		os.Remove(path)
		return knowledgeUpdate(team, func(index *knowledgeIndex) error {
			delete(index.Documents, id)
			return nil
		})
	case knowledgeDoRetag:
		if doc.Hindsight == "" {
			return set(func(doc *knowledgeDoc) { doc.Pending = knowledgeDoStore })
		}
		deleted, err := appKnowledgeRetag(team, bank, config, state, index, doc.Hindsight, doc.Parts)
		if err != nil {
			return err
		}
		return set(func(doc *knowledgeDoc) {
			doc.Pending = ""
			if deleted {
				doc.Hindsight, doc.Parts, doc.Stored = "", 0, 0
			}
		})
	case knowledgeDoUnpack:
		return appKnowledgeUnpack(team, id, now)
	case knowledgeDoStore:
	default:
		return nil
	}
	if doc.Kind == "" {
		return set(func(doc *knowledgeDoc) { doc.Pending, doc.State = "", knowledgeWaiting })
	}
	// A file the app's Slack channels have stored already: tagged, not
	// stored again.
	for _, sub := range config.SlackIngest {
		channel := state.Channels[sub.Channel]
		if channel == nil {
			continue
		}
		for key, stored := range channel.Paged {
			if stored.SHA256 != doc.SHA256 || stored.Doc != "" {
				continue
			}
			hindsight := "slack-file:" + key
			if canvas, ok := strings.CutPrefix(key, "canvas:"); ok {
				hindsight = "slack-canvas:" + canvas
			}
			if err := set(func(doc *knowledgeDoc) {
				doc.Hindsight, doc.Parts, doc.Stored, doc.Hash = hindsight, stored.Parts, stored.Pages, stored.Hash
			}); err != nil {
				return err
			}
			if _, err := appKnowledgeRetag(team, bank, config, state, loadKnowledgeIndex(team), hindsight, stored.Parts); err != nil {
				return err
			}
			return set(func(doc *knowledgeDoc) {
				doc.Pending, doc.State, doc.Error, doc.Done = "", knowledgeDone, "", now.UTC()
			})
		}
	}
	set(func(doc *knowledgeDoc) { doc.State = knowledgeReading })
	path := knowledgeDocPath(team, doc)
	read, err := knowledgeReadPages(team, path, doc.Name, knowledgeReadOptions{})
	if skip := (knowledgeSkipError{}); errors.As(err, &skip) {
		return set(func(doc *knowledgeDoc) { doc.Pending, doc.State, doc.Error = "", knowledgeFailed, skip.why })
	}
	if err != nil {
		set(func(doc *knowledgeDoc) { doc.Error = err.Error() })
		return fmt.Errorf("%s: %w", doc.Name, err)
	}
	if err := set(func(doc *knowledgeDoc) {
		doc.State, doc.Pages, doc.Cost, doc.Error = knowledgeStoring, len(read.Pages), read.Cost, ""
	}); err != nil {
		return err
	}
	index = loadKnowledgeIndex(team)
	doc = index.Documents[id]
	hindsight := "file:" + doc.ID
	doc.Hindsight = hindsight // its tags are its places
	first := doc.Places[0]
	when := doc.Added
	if day, err := time.Parse("2006-01-02", first.Date); err == nil {
		when = day
	}
	file := appKnowledgeFile{path: path, name: first.Name, doc: hindsight,
		context: "A document uploaded to the app's knowledge, in the collection " + first.Collection,
		where:   "collection " + first.Collection, tags: appKnowledgeTags(config, state, index, hindsight),
		metadata: map[string]string{"collection": first.Collection, "document": doc.ID}, when: when}
	stored, skip, err := appKnowledgeStorePages(team, bank, file, read, 0, false)
	if err != nil {
		set(func(doc *knowledgeDoc) { doc.Error = err.Error() })
		return fmt.Errorf("%s: %w", doc.Name, err)
	}
	if skip != "" {
		return set(func(doc *knowledgeDoc) {
			doc.Pending, doc.State, doc.Error = "", knowledgeFailed, strings.TrimPrefix(skip, "skip: ")
		})
	}
	// Its share of the memory's spend, by collection.
	month := now.UTC().Format("2006-01")
	if state.Units == nil {
		state.Units = map[string]int{}
	}
	state.Units[month]++
	if state.Collections == nil {
		state.Collections = map[string]map[string]int{}
	}
	if state.Collections[first.Collection] == nil {
		state.Collections[first.Collection] = map[string]int{}
	}
	state.Collections[first.Collection][month]++
	var replaced []string
	if err := knowledgeUpdate(team, func(index *knowledgeIndex) error {
		doc := index.Documents[id]
		if doc == nil {
			return nil
		}
		doc.Hindsight, doc.Parts, doc.Stored, doc.Hash = hindsight, stored.Parts, stored.Pages, stored.Hash
		doc.Pending, doc.State, doc.Error, doc.Done = "", knowledgeDone, "", now.UTC()
		// The older versions leave their place to it.
		for _, old := range doc.Replaces {
			if was := index.Documents[old]; was != nil {
				was.Places = slices.DeleteFunc(was.Places, func(place knowledgePlace) bool {
					return slices.ContainsFunc(doc.Places, func(mine knowledgePlace) bool {
						return mine.Collection == place.Collection && mine.Name == place.Name
					})
				})
				was.Pending = knowledgeDoRetag
				if len(was.Places) == 0 {
					was.Pending, was.State = knowledgeDoDelete, knowledgeDeleting
				}
				replaced = append(replaced, old)
			}
		}
		doc.Replaces = nil
		return nil
	}); err != nil {
		return err
	}
	for _, old := range replaced {
		if err := appKnowledgeDocWork(team, bank, config, state, old, now); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// uploading, and what the requests change

// appKnowledgeUpload is a file to add: its bytes, and where.
type appKnowledgeUpload struct {
	Collection string `json:"collection"`
	Name       string `json:"name"`
	Date       string `json:"date,omitempty"`
	Data       string `json:"data,omitempty"` // base64, in a JSON upload
	data       []byte
}

// appKnowledgeAdd keeps an uploaded file and puts it in its collection:
// a new document for the worker, or a new place for one the app has.
func appKnowledgeAdd(team string, upload appKnowledgeUpload, from, by string, now time.Time) (knowledgeDocView, error) {
	config, err := loadApp(team)
	if err != nil {
		return knowledgeDocView{}, err
	}
	if !appMemoryOn(config) {
		return knowledgeDocView{}, errors.New("the app's memory is off, so its knowledge takes no documents")
	}
	if from == knowledgeFromLead {
		return knowledgeDocView{}, errors.New("the lead reads the knowledge; the app's code and the dev box add documents")
	}
	collection := strings.TrimSpace(upload.Collection)
	if !knowledgeCollectionName.MatchString(collection) {
		return knowledgeDocView{}, fmt.Errorf("a collection is up to 40 lowercase letters, digits and dashes, such as lamp-tests, not %q", collection)
	}
	name := strings.TrimSpace(filepath.Base(strings.ReplaceAll(upload.Name, "\\", "/")))
	if name == "" || name == "." || name == "/" || len(name) > 200 {
		return knowledgeDocView{}, errors.New("name the file, with its extension, in up to 200 characters")
	}
	if upload.Date != "" {
		if _, err := time.Parse("2006-01-02", upload.Date); err != nil {
			return knowledgeDocView{}, fmt.Errorf("date is YYYY-MM-DD, not %q", upload.Date)
		}
	}
	if len(upload.data) == 0 {
		return knowledgeDocView{}, errors.New("the file is empty")
	}
	if len(upload.data) > appKnowledgeMaxUpload {
		return knowledgeDocView{}, fmt.Errorf("the file is larger than %s", formatAppSize(appKnowledgeMaxUpload))
	}
	sum := appSHA256Hex(upload.data)
	id := sum[:16]
	ext := strings.ToLower(filepath.Ext(name))
	if !knowledgeExt.MatchString(ext) {
		ext = ""
	}
	root := knowledgeRoot(team)
	if err := os.MkdirAll(filepath.Join(root, "files"), 0o700); err != nil {
		return knowledgeDocView{}, err
	}
	place := knowledgePlace{Collection: collection, Name: name, Date: upload.Date, By: firstNonEmpty(by, from), Preview: from == knowledgeFromPreview || from == knowledgeFromDev, Added: now.UTC()}
	var view knowledgeDocView
	err = knowledgeUpdate(team, func(index *knowledgeIndex) error {
		if index.Collections[collection] == nil {
			index.Collections[collection] = &knowledgeCollection{Name: collection, By: place.By, Made: now.UTC()}
		}
		if knowledgeHides(from) && index.appOnly(place) {
			return fmt.Errorf("the collection %s is the app's own (app_only): only the app's code adds to it", collection)
		}
		if doc := index.bySum(sum); doc == nil {
			if index.Documents[id] != nil {
				return errors.New("another file has the same first 16 hex of its sha256: tell hi's makers")
			}
			if err := writeFileAtomic(filepath.Join(root, "files", sum+ext), upload.data, 0o600); err != nil {
				return err
			}
		}
		doc, err := knowledgeAddPlace(team, index, sum, ext, name, int64(len(upload.data)), place, now)
		if err != nil {
			return err
		}
		view = knowledgeView(doc)
		return nil
	})
	if err != nil {
		return knowledgeDocView{}, err
	}
	appKnowledgeWake(team)
	return view, nil
}

// knowledgeAddPlace puts a kept file (files/<sum><ext>) in a place: a new
// document for the worker, or a new place for one the app has. A file
// with the same name in the same collection is a new version: the old
// one leaves when this one is stored.
func knowledgeAddPlace(team string, index *knowledgeIndex, sum, ext, name string, size int64, place knowledgePlace, now time.Time) (*knowledgeDoc, error) {
	id := sum[:16]
	doc := index.bySum(sum)
	if doc == nil {
		if index.Documents[id] != nil {
			return nil, errors.New("another file has the same first 16 hex of its sha256: tell hi's makers")
		}
		path := filepath.Join(knowledgeRoot(team), "files", sum+ext)
		doc = &knowledgeDoc{ID: id, SHA256: sum, Name: name, Ext: ext, Kind: knowledgeKind(path), Size: size,
			State: knowledgeReading, Pending: knowledgeDoStore, Added: now.UTC()}
		switch {
		case ext == ".zip" && place.Zip == "":
			doc.Kind, doc.State, doc.Pending = "zip", knowledgeUnpacking, knowledgeDoUnpack
		case doc.Kind == "":
			doc.State, doc.Pending = knowledgeWaiting, ""
		}
		index.Documents[id] = doc
	}
	if slices.ContainsFunc(doc.Places, func(p knowledgePlace) bool { return p.Collection == place.Collection && p.Name == place.Name }) {
		return doc, nil
	}
	doc.Places = append(doc.Places, place)
	switch {
	case doc.Kind == "zip":
		if doc.State == knowledgeDeleting || doc.State == knowledgeDone {
			doc.State, doc.Pending = knowledgeUnpacking, knowledgeDoUnpack // its files into the new place too
		}
	case doc.State == knowledgeDeleting:
		doc.State, doc.Pending = knowledgeReading, knowledgeDoStore
		if doc.Hindsight != "" {
			doc.State, doc.Pending = knowledgeDone, knowledgeDoRetag
		}
	case doc.Hindsight != "" && doc.Pending == "":
		doc.Pending = knowledgeDoRetag // a new place: a new tag
	}
	for otherID, other := range index.Documents {
		if otherID != id && slices.ContainsFunc(other.Places, func(p knowledgePlace) bool { return p.Collection == place.Collection && p.Name == place.Name }) &&
			!slices.Contains(doc.Replaces, otherID) {
			doc.Replaces = append(doc.Replaces, otherID)
		}
	}
	if doc.Pending == "" && len(doc.Replaces) > 0 && doc.State == knowledgeDone {
		doc.Pending = knowledgeDoRetag
	}
	return doc, nil
}

// knowledgeLeave takes a document out of places: retagged, or deleted
// when it is nowhere. A zip's files leave with it.
func knowledgeLeave(index *knowledgeIndex, doc *knowledgeDoc, leaves func(knowledgePlace) bool) {
	kept := slices.DeleteFunc(slices.Clone(doc.Places), leaves)
	if len(kept) == len(doc.Places) {
		return
	}
	gone := slices.DeleteFunc(slices.Clone(doc.Places), func(p knowledgePlace) bool { return !leaves(p) })
	doc.Places = kept
	switch {
	case len(kept) == 0:
		doc.Pending, doc.State = knowledgeDoDelete, knowledgeDeleting
	case doc.Kind == "zip":
	case doc.Hindsight == "":
		if doc.State != knowledgeWaiting && doc.State != knowledgeFailed {
			doc.Pending = knowledgeDoStore
		}
	default:
		doc.Pending = knowledgeDoRetag
	}
	if doc.Kind != "zip" {
		return
	}
	for _, other := range index.Documents {
		if other == doc {
			continue
		}
		knowledgeLeave(index, other, func(p knowledgePlace) bool {
			return p.Zip == doc.ID && slices.ContainsFunc(gone, func(g knowledgePlace) bool { return g.Collection == p.Collection })
		})
	}
}

// appKnowledgeRemove takes a document out of a collection, or out of
// every collection: the worker deletes it from the memory when it is
// nowhere else.
func appKnowledgeRemove(team, id, collection, from string, previewOnly bool) (knowledgeDocView, error) {
	if from == knowledgeFromLead {
		return knowledgeDocView{}, errors.New("the lead reads the knowledge; the app's code and the dev box delete documents")
	}
	var view knowledgeDocView
	err := knowledgeUpdate(team, func(index *knowledgeIndex) error {
		doc := index.Documents[id]
		if doc == nil || len(doc.Places) == 0 {
			return fmt.Errorf("no document %s in the knowledge", id)
		}
		if previewOnly && slices.ContainsFunc(doc.Places, func(p knowledgePlace) bool { return !p.Preview }) {
			return errors.New("only the app's owners delete a document that didn't come from Stage or the dev box")
		}
		hide := knowledgeHides(from)
		if hide && !slices.ContainsFunc(doc.Places, func(p knowledgePlace) bool { return !index.appOnly(p) }) {
			return fmt.Errorf("no document %s in the knowledge", id)
		}
		before := len(doc.Places)
		knowledgeLeave(index, doc, func(p knowledgePlace) bool {
			return (collection == "" || p.Collection == collection) && !(hide && index.appOnly(p))
		})
		if len(doc.Places) == before {
			return fmt.Errorf("document %s isn't in the collection %s", id, collection)
		}
		view = knowledgeView(doc)
		return nil
	})
	if err == nil {
		appKnowledgeWake(team)
	}
	return view, err
}

// appKnowledgeCollectionAdd makes a collection, or changes its
// description.
// appOnly, when set, turns the switch on or off: the app's code only.
func appKnowledgeCollectionAdd(team, name, description, by string, appOnly *bool, now time.Time) (knowledgeCollection, error) {
	if !knowledgeCollectionName.MatchString(name) {
		return knowledgeCollection{}, fmt.Errorf("a collection is up to 40 lowercase letters, digits and dashes, such as lamp-tests, not %q", name)
	}
	if len([]rune(description)) > 500 {
		return knowledgeCollection{}, errors.New("say what the collection holds in up to 500 characters")
	}
	var made knowledgeCollection
	err := knowledgeUpdate(team, func(index *knowledgeIndex) error {
		collection := index.Collections[name]
		if collection != nil && collection.AppOnly && knowledgeHides(by) {
			return fmt.Errorf("the collection %s is the app's own (app_only): only the app's code changes it", name)
		}
		if appOnly != nil && knowledgeHides(by) {
			return errors.New("only the app's code makes a collection app_only")
		}
		if collection == nil {
			collection = &knowledgeCollection{Name: name, By: by, Made: now.UTC()}
			index.Collections[name] = collection
		}
		collection.Description = strings.TrimSpace(description)
		if appOnly != nil {
			collection.AppOnly = *appOnly
		}
		made = *collection
		return nil
	})
	return made, err
}

// appKnowledgeCollectionRemove deletes a collection: its documents leave
// the memory, unless they are somewhere else too.
func appKnowledgeCollectionRemove(team, name string) (int, error) {
	n := 0
	err := knowledgeUpdate(team, func(index *knowledgeIndex) error {
		if index.Collections[name] == nil {
			return fmt.Errorf("no collection %s", name)
		}
		delete(index.Collections, name)
		for _, doc := range index.Documents {
			before := len(doc.Places)
			knowledgeLeave(index, doc, func(p knowledgePlace) bool { return p.Collection == name })
			if len(doc.Places) != before {
				n++
			}
		}
		return nil
	})
	if err == nil {
		appKnowledgeWake(team)
	}
	return n, err
}

// ---------------------------------------------------------------------------
// what the API shows

// knowledgeDocView is a document as the API shows it.
type knowledgeDocView struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Kind        string           `json:"kind"`
	Size        int64            `json:"size"`
	Collections []string         `json:"collections"`
	Places      []knowledgePlace `json:"places"`
	State       string           `json:"state"`
	Error       string           `json:"error,omitempty"`
	Pages       int              `json:"pages"`
	Inside      int              `json:"inside,omitempty"` // a zip's files
	Stored      int              `json:"stored"`
	Cost        float64          `json:"cost"`
	Preview     bool             `json:"preview"` // every place came from Stage or the dev box
	Added       time.Time        `json:"added"`
	Done        time.Time        `json:"done,omitzero"`
}

func knowledgeView(doc *knowledgeDoc) knowledgeDocView {
	view := knowledgeDocView{ID: doc.ID, Name: doc.Name, Kind: firstNonEmpty(doc.Kind, "later"), Size: doc.Size, Collections: []string{}, Places: doc.Places,
		State: doc.State, Error: doc.Error, Pages: doc.Pages, Inside: doc.Inside, Stored: doc.Stored, Cost: doc.Cost, Added: doc.Added, Done: doc.Done, Preview: len(doc.Places) > 0}
	if doc.State == knowledgeWaiting {
		view.Error = firstNonEmpty(doc.Error, "hi doesn't read this kind of file in documents yet (sound and video among them). It is kept, and a later hi that reads it reads it then")
	}
	for _, place := range doc.Places {
		if !slices.Contains(view.Collections, place.Collection) {
			view.Collections = append(view.Collections, place.Collection)
		}
		view.Preview = view.Preview && place.Preview
	}
	if view.Places == nil {
		view.Places = []knowledgePlace{}
	}
	return view
}

// knowledgeCollectionView is a collection, with its documents.
type knowledgeCollectionView struct {
	knowledgeCollection
	Documents int     `json:"documents"`
	Pages     int     `json:"pages"`
	Done      bool    `json:"done"` // every document is in the memory
	Cost      float64 `json:"cost"` // reading them
}

func knowledgeCollectionViews(index knowledgeIndex) []knowledgeCollectionView {
	views := []knowledgeCollectionView{}
	for _, collection := range index.Collections {
		view := knowledgeCollectionView{knowledgeCollection: *collection, Done: true}
		for _, doc := range index.Documents {
			if !slices.ContainsFunc(doc.Places, func(p knowledgePlace) bool { return p.Collection == collection.Name }) {
				continue
			}
			view.Documents++
			view.Pages += doc.Pages
			view.Cost += doc.Cost
			view.Done = view.Done && (doc.State == knowledgeDone || doc.State == knowledgeFailed || doc.State == knowledgeWaiting) && doc.Pending == ""
		}
		views = append(views, view)
	}
	sort.Slice(views, func(i, j int) bool { return views[i].Name < views[j].Name })
	return views
}

// knowledgeDocViews are the documents, in a collection or all, whose name
// has q; newest first.
func knowledgeDocViews(index knowledgeIndex, collection, q string) []knowledgeDocView {
	views := []knowledgeDocView{}
	q = strings.ToLower(strings.TrimSpace(q))
	for _, doc := range index.Documents {
		if len(doc.Places) == 0 {
			continue
		}
		if collection != "" && !slices.ContainsFunc(doc.Places, func(p knowledgePlace) bool { return p.Collection == collection }) {
			continue
		}
		if q != "" && !slices.ContainsFunc(doc.Places, func(p knowledgePlace) bool { return strings.Contains(strings.ToLower(p.Name), q) }) {
			continue
		}
		views = append(views, knowledgeView(doc))
	}
	sort.Slice(views, func(i, j int) bool { return views[i].Added.After(views[j].Added) })
	return views
}

// ---------------------------------------------------------------------------
// the estimate

// appKnowledgeEstimate is what a file would cost, before it is uploaded.
type appKnowledgeEstimate struct {
	Name      string  `json:"name"`
	Kind      string  `json:"kind"`
	Pages     int     `json:"pages"`
	Read      int     `json:"read"` // pages the page model reads
	ReadUSD   float64 `json:"read_usd"`
	MemoryUSD float64 `json:"memory_usd"`
	USD       float64 `json:"usd"`
	Known     string  `json:"known,omitempty"` // the document it is already, at no cost
	Words     string  `json:"words"`
}

// appKnowledgeEstimateFor counts a file's pages and prices them: nothing
// is read or kept.
func appKnowledgeEstimateFor(team string, upload appKnowledgeUpload) (appKnowledgeEstimate, error) {
	config, err := loadApp(team)
	if err != nil {
		return appKnowledgeEstimate{}, err
	}
	name := filepath.Base(strings.TrimSpace(upload.Name))
	estimate := appKnowledgeEstimate{Name: name}
	if len(upload.data) == 0 || len(upload.data) > appKnowledgeMaxUpload {
		return estimate, fmt.Errorf("the file is empty or larger than %s", formatAppSize(appKnowledgeMaxUpload))
	}
	sum := appSHA256Hex(upload.data)
	if doc := loadKnowledgeIndex(team).bySum(sum); doc != nil && doc.Hindsight != "" {
		estimate.Known, estimate.Pages = doc.ID, doc.Pages
		estimate.Words = fmt.Sprintf("The knowledge has this file already (document %s): adding it costs nothing.", doc.ID)
		return estimate, nil
	}
	if strings.EqualFold(filepath.Ext(name), ".zip") {
		reader, err := zip.NewReader(bytes.NewReader(upload.data), int64(len(upload.data)))
		if err != nil {
			return estimate, fmt.Errorf("the zip can't be opened: %v", err)
		}
		files, size := 0, uint64(0)
		for _, entry := range reader.File {
			if !entry.FileInfo().IsDir() {
				files++
				size += entry.UncompressedSize64
			}
		}
		estimate.Kind = "zip"
		estimate.Words = fmt.Sprintf("%s holds %d files, %s unpacked. Each becomes a document of its own; POST /estimate a file for its cost.", name, files, formatAppSize(int(min(size, 1<<62))))
		return estimate, nil
	}
	work, err := os.MkdirTemp(appDir(team), "knowledge-estimate-")
	if err != nil {
		return estimate, err
	}
	defer os.RemoveAll(work)
	path := filepath.Join(work, "file"+strings.ToLower(filepath.Ext(name)))
	if err := os.WriteFile(path, upload.data, 0o600); err != nil {
		return estimate, err
	}
	if estimate.Kind = knowledgeKind(path); estimate.Kind == "" {
		estimate.Words = "hi doesn't read this kind of file in documents yet. It is kept, and costs nothing until a later hi reads it."
		return estimate, nil
	}
	read, err := knowledgeReadPages(team, path, name, knowledgeReadOptions{Count: true, Dir: filepath.Join(work, "pages")})
	if err != nil {
		return estimate, err
	}
	reader := knowledgeReaderNow()
	counted := knowledgeCountedPages(read)
	estimate.Pages = len(counted)
	estimate.Read = knowledgeOlder(read, reader) + read.Unread
	if knowledgeOwnReaders[read.Kind] != "" && read.Unread == 0 {
		estimate.Read = 0
	}
	chunks := 0
	for _, page := range counted {
		chars := page.Chars
		if page.How == knowledgeHowTodo {
			chars = max(page.Layer, appSlackMediaChars/2)
		}
		chunks += appSlackChunks(chars)
	}
	endpoint, minutes, free := knowledgeOnEndpoint(reader, estimate.Read)
	if in, out, ok := appSlackModelPrice(reader.Model); ok && !free {
		estimate.ReadUSD = float64(estimate.Read) * (knowledgePageIn*in + knowledgePageOut*out)
	}
	if in, out, ok := appSlackModelPrice(appMemoryModel(config)); ok {
		estimate.MemoryUSD = float64(chunks) * (appSlackChunkIn*in + appSlackChunkOut*out)
	}
	estimate.USD = estimate.ReadUSD + estimate.MemoryUSD
	pages := fmt.Sprintf("%d pages", estimate.Pages)
	if estimate.Pages == 1 {
		pages = "1 page"
	}
	reading := "hi reads them itself, at no cost"
	cost := "for " + appAboutUSD(estimate.ReadUSD)
	if free {
		cost = fmt.Sprintf("on %s, at no cost, in %s", endpoint, endpointMinutesWords(minutes))
	}
	switch {
	case estimate.Read > 0 && knowledgeOwnReaders[read.Kind] != "":
		reading = fmt.Sprintf("the page model reads its %d pictures %s", estimate.Read, cost)
	case estimate.Read > 0:
		reading = fmt.Sprintf("the page model reads %d of them %s", estimate.Read, cost)
	}
	estimate.Words = fmt.Sprintf("%s has %s: %s, and the memory takes them in for %s. In all: %s.",
		name, pages, reading, appAboutUSD(estimate.MemoryUSD), appAboutUSD(estimate.USD))
	return estimate, nil
}

// ---------------------------------------------------------------------------
// the API

// appKnowledgeReadUpload reads an upload: multipart (file, collection,
// name, date), or JSON with the file in base64.
func appKnowledgeReadUpload(r *http.Request) (appKnowledgeUpload, error) {
	var upload appKnowledgeUpload
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType == "multipart/form-data" {
		r.Body = http.MaxBytesReader(nil, r.Body, appKnowledgeMaxUpload+1<<20)
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			return upload, fmt.Errorf("the form: %v (at most %s)", err, formatAppSize(appKnowledgeMaxUpload))
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			return upload, errors.New(`the form has no "file"`)
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, appKnowledgeMaxUpload+1))
		if err != nil {
			return upload, err
		}
		upload = appKnowledgeUpload{Collection: r.FormValue("collection"), Name: firstNonEmpty(r.FormValue("name"), header.Filename), Date: r.FormValue("date"), data: data}
		return upload, nil
	}
	if err := decodeBody(r, appKnowledgeMaxUpload/3*4+1<<20, &upload); err != nil {
		return upload, fmt.Errorf(`the body is a form with "file", or JSON like {"collection": "lamp", "name": "report.pdf", "data": "<base64>"}: %v`, err)
	}
	data, err := base64.StdEncoding.DecodeString(upload.Data)
	if err != nil {
		return upload, errors.New("data is the file in base64")
	}
	upload.data, upload.Data = data, ""
	return upload, nil
}

// appKnowledgeDocsServe answers the documents' paths: ok false when the
// path isn't one of them.
func appKnowledgeDocsServe(app, rest string, w http.ResponseWriter, r *http.Request) (status int, value any, ok bool) {
	refuse := func(status int, format string, args ...any) (int, any, bool) {
		return status, map[string]string{"error": "hi: " + fmt.Sprintf(format, args...)}, true
	}
	from := firstNonEmpty(r.Header.Get(knowledgeFromHeader), knowledgeFromProduction)
	seen := func() knowledgeIndex { return knowledgeSeen(loadKnowledgeIndex(app), knowledgeHides(from)) }
	now := time.Now()
	switch {
	case rest == "/search":
		if r.Method != http.MethodPost {
			return refuse(http.StatusMethodNotAllowed, `POST {"query": "PX-2210", "collection": "...", "source": "docs|slack"} as JSON`)
		}
		config, err := loadApp(app)
		if err != nil {
			return refuse(http.StatusInternalServerError, "%v", err)
		}
		var request appSlackSearchRequest
		if err := decodeBody(r, 64<<10, &request); err != nil {
			return refuse(http.StatusBadRequest, `the body isn't JSON like {"query": "..."}: %v`, err)
		}
		request.from = from
		hits, err := appKnowledgeSearch(config, request, appSlackIngestAccess(config, r), now)
		if err != nil {
			return refuse(http.StatusBadRequest, "%v", err)
		}
		return http.StatusOK, map[string]any{"results": hits}, true
	case rest == "/sources":
		if r.Method != http.MethodGet {
			return refuse(http.StatusMethodNotAllowed, "GET")
		}
		config, err := loadApp(app)
		if err != nil {
			return refuse(http.StatusInternalServerError, "%v", err)
		}
		allowed := appSlackIngestAccess(config, r)
		channels := []appSlackIngestView{}
		for _, view := range appSlackIngestViews(config) {
			if allowed(view.ID) {
				channels = append(channels, view)
			}
		}
		return http.StatusOK, map[string]any{"channels": channels, "collections": knowledgeCollectionViews(seen())}, true
	case rest == "/collections":
		switch r.Method {
		case http.MethodGet:
			return http.StatusOK, map[string]any{"collections": knowledgeCollectionViews(seen())}, true
		case http.MethodPost:
			if from == knowledgeFromLead {
				return refuse(http.StatusForbidden, "the lead reads the knowledge; the app's code and the dev box change it")
			}
			var request struct {
				Name        string `json:"name"`
				Description string `json:"description"`
				AppOnly     *bool  `json:"app_only"`
			}
			if err := decodeBody(r, 8<<10, &request); err != nil {
				return refuse(http.StatusBadRequest, `the body isn't JSON like {"name": "lamp-tests", "description": "..."}: %v`, err)
			}
			made, err := appKnowledgeCollectionAdd(app, strings.TrimSpace(request.Name), request.Description, from, request.AppOnly, now)
			if err != nil {
				return refuse(http.StatusBadRequest, "%v", err)
			}
			return http.StatusOK, made, true
		}
		return refuse(http.StatusMethodNotAllowed, "GET, or POST {name, description, app_only}")
	case strings.HasPrefix(rest, "/collections/"):
		if r.Method != http.MethodDelete {
			return refuse(http.StatusMethodNotAllowed, "DELETE a collection; GET /documents?collection=<name> lists its documents")
		}
		if from == knowledgeFromLead {
			return refuse(http.StatusForbidden, "the lead reads the knowledge; the app's code and the dev box change it")
		}
		name, _ := url.PathUnescape(strings.TrimPrefix(rest, "/collections/"))
		if seen().Collections[name] == nil {
			return refuse(http.StatusNotFound, "no collection %s", name)
		}
		n, err := appKnowledgeCollectionRemove(app, name)
		if err != nil {
			return refuse(http.StatusNotFound, "%v", err)
		}
		return http.StatusOK, map[string]any{"deleted": name, "documents": n}, true
	case rest == "/estimate":
		if r.Method != http.MethodPost {
			return refuse(http.StatusMethodNotAllowed, `POST a form with "file", or JSON {"name", "data"}: nothing is read or kept`)
		}
		upload, err := appKnowledgeReadUpload(r)
		if err != nil {
			return refuse(http.StatusBadRequest, "%v", err)
		}
		estimate, err := appKnowledgeEstimateFor(app, upload)
		if err != nil {
			return refuse(http.StatusBadRequest, "%v", err)
		}
		return http.StatusOK, estimate, true
	case rest == "/documents":
		switch r.Method {
		case http.MethodGet:
			query := r.URL.Query()
			return http.StatusOK, map[string]any{"documents": knowledgeDocViews(seen(), query.Get("collection"), query.Get("q"))}, true
		case http.MethodPost:
			upload, err := appKnowledgeReadUpload(r)
			if err != nil {
				return refuse(http.StatusBadRequest, "%v", err)
			}
			view, err := appKnowledgeAdd(app, upload, from, "", now)
			if err != nil {
				return refuse(http.StatusBadRequest, "%v", err)
			}
			return http.StatusOK, view, true
		}
		return refuse(http.StatusMethodNotAllowed, "GET, or POST a form with file, collection, name and date")
	case strings.HasPrefix(rest, "/documents/"):
		parts := strings.Split(strings.TrimPrefix(rest, "/documents/"), "/")
		index := seen()
		doc := index.Documents[parts[0]]
		if doc == nil || len(doc.Places) == 0 && doc.State != knowledgeDeleting {
			return refuse(http.StatusNotFound, "no document %s; GET /documents lists them", parts[0])
		}
		switch {
		case len(parts) == 1 && r.Method == http.MethodDelete:
			view, err := appKnowledgeRemove(app, doc.ID, r.URL.Query().Get("collection"), from, false)
			if err != nil {
				return refuse(http.StatusBadRequest, "%v", err)
			}
			return http.StatusOK, view, true
		case len(parts) == 1 && r.Method == http.MethodGet:
			return http.StatusOK, knowledgeView(doc), true
		case r.Method != http.MethodGet:
			return refuse(http.StatusMethodNotAllowed, "GET")
		case parts[1] == "file" && len(parts) == 2:
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": doc.Name}))
			http.ServeFile(w, r, knowledgeDocPath(app, doc))
			return 0, nil, true
		case parts[1] == "pages" && len(parts) <= 3:
			pages, err := knowledgeDocPages(app, doc, parts[2:])
			if err != nil {
				return refuse(http.StatusNotFound, "%v", err)
			}
			return http.StatusOK, pages, true
		}
		return refuse(http.StatusNotFound, "a document has /file and /pages[/<n>]")
	}
	return 0, nil, false
}

// knowledgeDocPages is a document's pages, or one page ([]{"3"}): its
// text as the memory got it, and a PDF page's text layer.
func knowledgeDocPages(team string, doc *knowledgeDoc, which []string) (any, error) {
	dir := knowledgePagesDir(knowledgeDocPath(team, doc))
	var read knowledgeRead
	if !readJSONFile(filepath.Join(dir, knowledgeReadName), &read) {
		return nil, fmt.Errorf("document %s isn't read yet: it is %s", doc.ID, doc.State)
	}
	if len(which) == 1 {
		var n int
		if _, err := fmt.Sscan(which[0], &n); err != nil || n < 1 || n > len(read.Pages) {
			return nil, fmt.Errorf("document %s has pages 1 to %d", doc.ID, len(read.Pages))
		}
		page := read.Pages[n-1]
		markdown, _ := os.ReadFile(knowledgePageFile(dir, n, ".md"))
		layer, _ := os.ReadFile(knowledgePageFile(dir, n, ".txt"))
		return appKnowledgeReadPage{N: n, How: page.How, Text: string(markdown), Layer: string(layer), Cost: page.Cost, Error: page.Error}, nil
	}
	pages := []appKnowledgeReadPage{}
	for _, page := range read.Pages {
		pages = append(pages, appKnowledgeReadPage{N: page.N, How: page.How, Text: knowledgePageText(dir, page.N), Cost: page.Cost, Error: page.Error})
	}
	return map[string]any{"id": doc.ID, "name": doc.Name, "pages": pages}, nil
}

// appSHA256Hex is data's sha256 in hex.
func appSHA256Hex(data []byte) string {
	sum, _ := knowledgeFileSumReader(bytes.NewReader(data))
	return sum
}

// ---------------------------------------------------------------------------
// hi dev knowledge docs|add|rm|pages

func appKnowledgeDocsClient(command string, args []string, stdout io.Writer, call func(method, path string, body, out any) error) error {
	usage := usageError{appSlackClientUsage(command)}
	switch args[0] {
	case "docs":
		collection, asJSON := "", false
		for _, arg := range args[1:] {
			switch {
			case arg == "--json":
				asJSON = true
			case !strings.HasPrefix(arg, "-") && collection == "":
				collection = arg
			default:
				return usage
			}
		}
		var answer struct {
			Documents []knowledgeDocView `json:"documents"`
		}
		if err := call("GET", appKnowledgePath+"/documents?collection="+url.QueryEscape(collection), nil, &answer); err != nil {
			return err
		}
		if asJSON {
			encoder := json.NewEncoder(stdout)
			encoder.SetIndent("", "  ")
			return encoder.Encode(answer)
		}
		if len(answer.Documents) == 0 {
			fmt.Fprintf(stdout, "No documents yet. %s add <file> --collection <name> adds one.\n", command)
			return nil
		}
		for _, doc := range answer.Documents {
			trial := ""
			if doc.Preview {
				trial = ", a trial upload"
			}
			fmt.Fprintf(stdout, "%s %s  %s  in %s: %s, %d pages, %s%s\n", appDoneMark(doc.State == knowledgeDone), doc.ID, doc.Name, strings.Join(doc.Collections, ", "),
				doc.State, doc.Pages, appUSDWords(doc.Cost), trial)
			if doc.Error != "" {
				fmt.Fprintf(stdout, "  %s\n", doc.Error)
			}
		}
		return nil
	case "add":
		var upload appKnowledgeUpload
		var files []string
		rest := args[1:]
		for i := 0; i < len(rest); i++ {
			switch {
			case rest[i] == "--collection" && i+1 < len(rest):
				i++
				upload.Collection = rest[i]
			case rest[i] == "--date" && i+1 < len(rest):
				i++
				upload.Date = rest[i]
			case !strings.HasPrefix(rest[i], "-"):
				files = append(files, rest[i])
			default:
				return usage
			}
		}
		if len(files) == 0 || upload.Collection == "" {
			return usage
		}
		for _, path := range files {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			each := upload
			each.Name, each.Data = filepath.Base(path), base64.StdEncoding.EncodeToString(data)
			var view knowledgeDocView
			if err := call("POST", appKnowledgePath+"/documents", each, &view); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			fmt.Fprintf(stdout, "%s is document %s in %s: %s.\n", each.Name, view.ID, upload.Collection, view.State)
		}
		fmt.Fprintf(stdout, "hi reads them within a minute or two; %s docs %s shows how far it is.\n", command, upload.Collection)
		return nil
	case "rm":
		if len(args) != 2 && !(len(args) == 4 && args[2] == "--collection") {
			return usage
		}
		path := appKnowledgePath + "/documents/" + url.PathEscape(args[1])
		if len(args) == 4 {
			path += "?collection=" + url.QueryEscape(args[3])
		}
		var view knowledgeDocView
		if err := call("DELETE", path, nil, &view); err != nil {
			return err
		}
		if view.State == knowledgeDeleting {
			fmt.Fprintf(stdout, "%s leaves the knowledge within a minute or two.\n", view.Name)
		} else {
			fmt.Fprintf(stdout, "%s stays in %s.\n", view.Name, strings.Join(view.Collections, ", "))
		}
		return nil
	case "pages":
		if len(args) < 2 || len(args) > 3 {
			return usage
		}
		path := appKnowledgePath + "/documents/" + url.PathEscape(args[1]) + "/pages"
		if len(args) == 3 {
			var page appKnowledgeReadPage
			if err := call("GET", path+"/"+url.PathEscape(args[2]), nil, &page); err != nil {
				return err
			}
			fmt.Fprintln(stdout, strings.TrimSpace(page.Text))
			return nil
		}
		var answer struct {
			Name  string                 `json:"name"`
			Pages []appKnowledgeReadPage `json:"pages"`
		}
		if err := call("GET", path, nil, &answer); err != nil {
			return err
		}
		for _, page := range answer.Pages {
			fmt.Fprintf(stdout, "## Page %d of %s (%s)\n\n%s\n\n", page.N, answer.Name, page.How, strings.TrimSpace(page.Text))
		}
		return nil
	}
	return usage
}

// ---------------------------------------------------------------------------
// the dev page's Documents section

// appKnowledgeCollectionCost is what a collection cost: reading its
// documents, and its share of the memory's spend, as a channel's.
type appKnowledgeCollectionCost struct {
	Name       string  `json:"name"`
	Documents  int     `json:"documents"`
	ReadUSD    float64 `json:"read_usd"`
	Month      float64 `json:"month_usd"`
	Total      float64 `json:"total_usd"`
	UnitsMonth int     `json:"units_month"`
	Units      int     `json:"units"`
}

func appKnowledgeCollectionCosts(config appConfig, now time.Time) []appKnowledgeCollectionCost {
	state := loadAppSlackMemory(config.Name)
	index := loadKnowledgeIndex(config.Name)
	this := now.UTC().Format("2006-01")
	spent := map[string]float64{}
	costs := []appKnowledgeCollectionCost{}
	for _, view := range knowledgeCollectionViews(index) {
		cost := appKnowledgeCollectionCost{Name: view.Name, Documents: view.Documents, ReadUSD: view.Cost}
		for month, n := range state.Collections[view.Name] {
			all := state.Units[month]
			if all <= 0 || n <= 0 {
				continue
			}
			usd, ok := spent[month]
			if !ok {
				usd = appMemorySpend(config.Name, month)
				spent[month] = usd
			}
			share := usd * float64(n) / float64(all)
			cost.Total += share
			cost.Units += n
			if month == this {
				cost.Month, cost.UnitsMonth = share, n
			}
		}
		costs = append(costs, cost)
	}
	sort.SliceStable(costs, func(i, j int) bool { return costs[i].Total+costs[i].ReadUSD > costs[j].Total+costs[j].ReadUSD })
	return costs
}

// devKnowledgeRoutes are the Documents section: everyone who builds sees
// the documents and their pages; the owners upload; a developer deletes
// only what Stage or the dev box uploaded.
func (b *appBroker) devKnowledgeRoutes(mux *http.ServeMux, builder func(http.ResponseWriter, *http.Request) (appPersonKey, bool),
	reply func(http.ResponseWriter, int, any), failure func(http.ResponseWriter, int, error)) {
	mux.HandleFunc("GET "+appDevPagePrefix+"api/knowledge/documents", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		index := knowledgeSeen(loadKnowledgeIndex(b.team), !b.devOwner(person))
		reply(w, http.StatusOK, map[string]any{"collections": knowledgeCollectionViews(index), "documents": knowledgeDocViews(index, "", "")})
	})
	mux.HandleFunc("GET "+appDevPagePrefix+"api/knowledge/pages", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		doc := knowledgeSeen(loadKnowledgeIndex(b.team), !b.devOwner(person)).Documents[r.URL.Query().Get("id")]
		if doc == nil {
			failure(w, http.StatusNotFound, errors.New("no such document"))
			return
		}
		pages, err := knowledgeDocPages(b.team, doc, nil)
		if err != nil {
			failure(w, http.StatusNotFound, err)
			return
		}
		reply(w, http.StatusOK, pages)
	})
	// Try it: search, recall or ask, as the app would, without the
	// private channels the person isn't in; a developer without the
	// app_only collections.
	mux.HandleFunc("POST "+appDevPagePrefix+"api/knowledge/try", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			How string `json:"how"` // search, recall or ask
			appSlackSearchRequest
		}
		if err := decodeBody(r, 16<<10, &request); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		config, err := loadApp(b.team)
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		search := request.appSlackSearchRequest
		search.from = knowledgeFromProduction
		if appLevel(config, person.User) != appLevelOwner {
			search.from = knowledgeFromDev
		}
		allowed := appSlackAccessFor(person.User)
		var answer any
		switch request.How {
		case "search":
			var hits []knowledgeHit
			hits, err = appKnowledgeSearch(config, search, allowed, time.Now())
			answer = map[string]any{"results": hits}
		case "recall", "ask":
			answer, err = appSlackSearch(config, search, request.How == "ask", allowed)
		default:
			err = errors.New(`how is search, recall or ask`)
		}
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, answer)
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/knowledge/documents", func(w http.ResponseWriter, r *http.Request) {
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
			failure(w, http.StatusForbidden, errors.New("only the app's owners upload documents here; the app's code and hi dev knowledge add them too"))
			return
		}
		upload, err := appKnowledgeReadUpload(r)
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		view, err := appKnowledgeAdd(b.team, upload, knowledgeFromProduction, person.User, time.Now())
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, view)
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/knowledge/documents/delete", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			ID         string `json:"id"`
			Collection string `json:"collection"`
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
		owner := appLevel(config, person.User) == appLevelOwner
		from := knowledgeFromProduction
		if !owner {
			from = knowledgeFromDev // a developer: not the app_only collections
		}
		view, err := appKnowledgeRemove(b.team, request.ID, request.Collection, from, !owner)
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, view)
	})
}

// devOwner says whether someone on the dev page is an owner: the others
// don't see the app_only collections.
func (b *appBroker) devOwner(person appPersonKey) bool {
	config, err := loadApp(b.team)
	return err == nil && appLevel(config, person.User) == appLevelOwner
}

// ---------------------------------------------------------------------------
// zips

const (
	knowledgeZipFiles = 10000
	knowledgeZipBytes = 2 << 30
	knowledgeZipDeep  = 2
)

// knowledgeZipFile is a file out of a zip, kept in files/.
type knowledgeZipFile struct {
	path      string // in the zip, a zip inside it as a folder: a.zip/b/c.pdf
	sum, ext  string
	size      int64
	created   bool // kept by this unpacking: removed when it fails
	keptAsZip bool // a zip too deep to unpack
}

// knowledgeUnzip keeps the files of a zip in files/, a zip inside it
// unpacked too, two deep.
func knowledgeUnzip(team, path string) ([]knowledgeZipFile, int, error) {
	files := filepath.Join(knowledgeRoot(team), "files")
	var out []knowledgeZipFile
	var total int64
	skipped := 0
	var walk func(path, prefix string, depth int) error
	walk = func(path, prefix string, depth int) error {
		reader, err := zip.OpenReader(path)
		if err != nil {
			return knowledgeSkipError{"the zip can't be opened: " + err.Error()}
		}
		defer reader.Close()
		for _, entry := range reader.File {
			name := strings.TrimLeft(filepath.ToSlash(filepath.Clean("/"+entry.Name)), "/")
			base := pathBase(name)
			if entry.FileInfo().IsDir() || name == "" || strings.HasPrefix(name, "__MACOSX/") || strings.HasPrefix(base, ".") ||
				strings.EqualFold(base, "Thumbs.db") || strings.EqualFold(base, "desktop.ini") {
				continue
			}
			if len(out) >= knowledgeZipFiles {
				return knowledgeSkipError{fmt.Sprintf("the zip has more than %d files", knowledgeZipFiles)}
			}
			if total+int64(entry.UncompressedSize64) > knowledgeZipBytes {
				return knowledgeSkipError{"the zip is larger than 2 GB unpacked"}
			}
			r, err := entry.Open()
			if err != nil {
				skipped++ // encrypted, or a method zip doesn't know
				continue
			}
			temp, err := os.CreateTemp(files, ".unzip-*")
			if err != nil {
				r.Close()
				return err
			}
			hash := sha256.New()
			n, err := io.Copy(io.MultiWriter(temp, hash), io.LimitReader(r, knowledgeZipBytes-total+1))
			r.Close()
			temp.Close()
			if err != nil {
				os.Remove(temp.Name())
				skipped++
				continue
			}
			total += n
			if total > knowledgeZipBytes {
				os.Remove(temp.Name())
				return knowledgeSkipError{"the zip is larger than 2 GB unpacked"}
			}
			ext := strings.ToLower(filepath.Ext(base))
			if !knowledgeExt.MatchString(ext) {
				ext = ""
			}
			if ext == ".zip" && depth < knowledgeZipDeep {
				err := walk(temp.Name(), prefix+name+"/", depth+1)
				os.Remove(temp.Name())
				if err != nil {
					return err
				}
				continue
			}
			sum := hex.EncodeToString(hash.Sum(nil))
			kept := filepath.Join(files, sum+ext)
			file := knowledgeZipFile{path: prefix + name, sum: sum, ext: ext, size: n, keptAsZip: ext == ".zip"}
			if fileExists(kept) {
				os.Remove(temp.Name())
			} else if err := os.Rename(temp.Name(), kept); err != nil {
				os.Remove(temp.Name())
				return err
			} else {
				file.created = true
			}
			out = append(out, file)
		}
		return nil
	}
	err := walk(path, "", 1)
	if err != nil {
		for _, file := range out {
			if file.created {
				os.Remove(filepath.Join(files, file.sum+file.ext))
			}
		}
		return nil, skipped, err
	}
	return out, skipped, nil
}

func pathBase(name string) string {
	if at := strings.LastIndex(name, "/"); at >= 0 {
		return name[at+1:]
	}
	return name
}

// appKnowledgeUnpack puts a zip's files in each of its places: each file
// a document, named by its path in the zip. A new version of the zip
// takes the old one's files out of the collection.
func appKnowledgeUnpack(team, id string, now time.Time) error {
	doc := loadKnowledgeIndex(team).Documents[id]
	if doc == nil {
		return nil
	}
	files, skipped, err := knowledgeUnzip(team, knowledgeDocPath(team, doc))
	if skip := (knowledgeSkipError{}); errors.As(err, &skip) {
		return knowledgeUpdate(team, func(index *knowledgeIndex) error {
			if doc := index.Documents[id]; doc != nil {
				doc.Pending, doc.State, doc.Error = "", knowledgeFailed, skip.why
			}
			return nil
		})
	}
	if err != nil {
		return err
	}
	err = knowledgeUpdate(team, func(index *knowledgeIndex) error {
		doc := index.Documents[id]
		if doc == nil {
			return nil
		}
		// The older versions of the zip leave its places, and their files
		// with them.
		for _, old := range doc.Replaces {
			if was := index.Documents[old]; was != nil {
				knowledgeLeave(index, was, func(p knowledgePlace) bool {
					return slices.ContainsFunc(doc.Places, func(mine knowledgePlace) bool { return mine.Collection == p.Collection && mine.Name == p.Name })
				})
			}
		}
		doc.Replaces = nil
		for _, place := range doc.Places {
			for _, file := range files {
				inner := place
				inner.Name, inner.Zip, inner.Added = place.Name+"/"+file.path, id, now.UTC()
				added, err := knowledgeAddPlace(team, index, file.sum, file.ext, pathBase(file.path), file.size, inner, now)
				if err != nil {
					return err
				}
				if file.keptAsZip && added.State == knowledgeWaiting {
					added.Error = "a zip more than two deep: not unpacked"
				}
			}
		}
		doc.Pending, doc.State, doc.Inside, doc.Done = "", knowledgeDone, len(files), now.UTC()
		doc.Error = ""
		if skipped > 0 {
			doc.Error = fmt.Sprintf("%d files in it can't be read (encrypted, or packed in a way hi doesn't know)", skipped)
		}
		return nil
	})
	if err == nil {
		appKnowledgeWake(team)
	}
	return err
}

// knowledgeWaitingRead turns the documents a hi before this one kept as
// waiting into documents to read, when this hi reads their kind.
func knowledgeWaitingRead(team string) error {
	index := loadKnowledgeIndex(team)
	any := false
	for _, doc := range index.Documents {
		if doc.State == knowledgeWaiting && doc.Pending == "" && (knowledgeKind(knowledgeDocPath(team, doc)) != "" || doc.Ext == ".zip") {
			any = true
		}
	}
	if !any {
		return nil
	}
	return knowledgeUpdate(team, func(index *knowledgeIndex) error {
		for _, doc := range index.Documents {
			if doc.State != knowledgeWaiting || doc.Pending != "" {
				continue
			}
			fromZip := slices.ContainsFunc(doc.Places, func(p knowledgePlace) bool { return p.Zip != "" })
			if kind := knowledgeKind(knowledgeDocPath(team, doc)); kind != "" {
				doc.Kind, doc.State, doc.Pending, doc.Error = kind, knowledgeReading, knowledgeDoStore, ""
			} else if doc.Ext == ".zip" && !fromZip {
				doc.Kind, doc.State, doc.Pending, doc.Error = "zip", knowledgeUnpacking, knowledgeDoUnpack, ""
			}
		}
		return nil
	})
}
