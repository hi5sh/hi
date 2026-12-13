package cli

// The knowledge's pages into its bank (hi_knowledge.md, release 2): a
// file the reader reads is one Hindsight document, with one item per
// page, all in one synchronous call (an async call with two items of one
// document is refused). A file of more than knowledgeStorePart pages is
// stored in parts, each a document of its own (<doc>, <doc>:p2, ...), so
// no call outlasts the memory's time limit. Each source has its own
// retain strategy: Slack's threads "slack", documents "docs". Reading
// again, when the page reader changes or for the files stored whole
// before the reader, is started by an owner (decision 13).

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	// knowledgeStorePart is the most pages one call stores.
	knowledgeStorePart = 50
	// appKnowledgeAgainEach is how many files a pass reads again.
	appKnowledgeAgainEach = 6
	// The strategies.
	appKnowledgeSlack = "slack"
	appKnowledgeDocs  = "docs"
)

// appKnowledgeDocsMission follows the owners' "What the knowledge keeps"
// for documents.
const appKnowledgeDocsMission = "Keep each design variant's or version's name with its results. Keep every value with its unit, and what it measures. Keep part numbers, materials, suppliers, standards, decisions and dates."

// appKnowledgeStrategies are the bank's retain strategies: Slack's
// threads as before (concise), documents in full detail, with the
// owners' mission and the documents' own words after it.
func appKnowledgeStrategies(mission string) map[string]any {
	return map[string]any{
		appKnowledgeSlack: map[string]any{"retain_extraction_mode": "concise"},
		appKnowledgeDocs:  map[string]any{"retain_extraction_mode": "verbose", "retain_mission": strings.TrimSpace(mission) + "\n\n" + appKnowledgeDocsMission},
	}
}

func appKnowledgeStrategiesHash(strategies map[string]any) string {
	data, _ := json.Marshal(strategies)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

// appKnowledgeStored is a file as stored one item per page.
type appKnowledgeStored struct {
	Hash   string `json:"hash"`  // knowledgePagesHash of what was stored
	Pages  int    `json:"pages"` // pages stored (empty pages aren't)
	Parts  int    `json:"parts"` // its documents: <doc>, <doc>:p2, ...
	SHA256 string `json:"sha256,omitempty"`
	// Doc is the app's document this file is, when the app had it first
	// (file:<id>): tagged with the channel, not stored again.
	Doc string `json:"doc,omitempty"`
}

// appKnowledgeFile is a file to store, and where it came from.
type appKnowledgeFile struct {
	path, name, doc, context, where string
	tags                            []string
	metadata                        map[string]string
	when                            time.Time
}

// appKnowledgeReads says whether a file goes through the reader: a kind
// it reads, within the memory's limits.
func appKnowledgeReads(path, name string) bool {
	info, err := os.Stat(path)
	if err != nil || knowledgeKind(path) == "" && knowledgeKind(name) == "" {
		return false
	}
	if firstNonEmpty(knowledgeKind(path), knowledgeKind(name)) == "cad" {
		// CAD only in the reader: hi reads a STEP or IGES file's header
		// and parts as it streams, and names the others.
		return info.Size() <= knowledgeMaxCAD
	}
	kind, ext := appSlackMemoryKind(path)
	if kind == "" {
		kind, ext = appSlackMemoryKindOf(strings.ToLower(filepath.Ext(name))), strings.ToLower(filepath.Ext(name))
	}
	return kind != "" && appSlackMemorySkipWhy(kind, ext, info.Size()) == ""
}

// appKnowledgePartDoc is a part's document: the first is the file's own.
func appKnowledgePartDoc(doc string, part int) string {
	if part <= 1 {
		return doc
	}
	return fmt.Sprintf("%s:p%d", doc, part)
}

// appKnowledgeDelete takes a file's documents out of the bank.
func appKnowledgeDelete(team, bank, doc string, parts int) error {
	var failed error
	for part := 1; part <= max(1, parts); part++ {
		err := appHindsightDo(team, appHindsightRequest{Method: "DELETE", Path: appHindsightBankPath(bank, "/documents/"+appKnowledgePartDoc(doc, part))}, nil)
		if err != nil && !strings.Contains(err.Error(), "404") && failed == nil {
			failed = err
		}
	}
	return failed
}

// knowledgeSkipError is a file the reader can never read: skipped, not
// tried again.
type knowledgeSkipError struct{ why string }

func (e knowledgeSkipError) Error() string { return e.why }

var knowledgeNameDate = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})\b`)

// appKnowledgeFileDate is the date in a file's name (2026-12-02 ...),
// else when it was shared.
func appKnowledgeFileDate(name string, shared time.Time) time.Time {
	if match := knowledgeNameDate.FindStringSubmatch(name); match != nil {
		if day, err := time.Parse("2006-01-02", match[1]); err == nil {
			return day
		}
	}
	return shared
}

// appKnowledgeStoreFile reads a file into pages, when it isn't read yet,
// and stores them, one item per page, in place of what the bank had of
// it (again: an older version, or the file stored whole). It answers
// "skip: why" for a file with nothing to store.
func appKnowledgeStoreFile(team, bank string, file appKnowledgeFile, oldParts int, again bool) (appKnowledgeStored, string, error) {
	read, err := knowledgeReadPages(team, file.path, file.name, knowledgeReadOptions{})
	if skip := (knowledgeSkipError{}); errors.As(err, &skip) {
		return appKnowledgeStored{}, "skip: " + skip.why, nil
	}
	if err != nil {
		return appKnowledgeStored{}, "", err
	}
	return appKnowledgeStorePages(team, bank, file, read, oldParts, again)
}

// appKnowledgeStorePages stores a file's pages as read.
func appKnowledgeStorePages(team, bank string, file appKnowledgeFile, read knowledgeRead, oldParts int, again bool) (appKnowledgeStored, string, error) {
	dir := knowledgePagesDir(file.path)
	when := appKnowledgeFileDate(file.name, file.when).UTC().Format(time.RFC3339)
	var items []map[string]any
	total := len(read.Pages)
	for _, page := range read.Pages {
		text := strings.TrimSpace(knowledgePageText(dir, page.N))
		if text == "" {
			continue
		}
		head := fmt.Sprintf("Page %d of %d of `%s` (%s):", page.N, total, file.name, file.where)
		if total == 1 {
			head = fmt.Sprintf("`%s` (%s):", file.name, file.where)
		}
		metadata := map[string]string{}
		for key, value := range file.metadata {
			metadata[key] = value
		}
		metadata["file"], metadata["page"], metadata["pages"], metadata["sha256"] = file.name, fmt.Sprint(page.N), fmt.Sprint(total), read.SHA256
		items = append(items, map[string]any{"content": head + "\n\n" + text, "timestamp": when, "tags": file.tags, "context": file.context,
			"metadata": metadata, "strategy": appKnowledgeDocs})
	}
	if again || oldParts > 0 {
		if err := appKnowledgeDelete(team, bank, file.doc, oldParts); err != nil {
			return appKnowledgeStored{}, "", err
		}
	}
	if len(items) == 0 {
		return appKnowledgeStored{}, "skip: nothing to read in it", nil
	}
	parts := 0
	for start := 0; start < len(items); start += knowledgeStorePart {
		parts++
		batch := items[start:min(start+knowledgeStorePart, len(items))]
		for _, item := range batch {
			item["document_id"] = appKnowledgePartDoc(file.doc, parts)
		}
		if err := appHindsightDo(team, appHindsightRequest{Method: "POST", Path: appHindsightBankPath(bank, "/memories"),
			JSON: map[string]any{"items": batch, "async": false}}, nil); err != nil {
			// What was stored of it goes, so the next pass stores it whole.
			appKnowledgeDelete(team, bank, file.doc, parts)
			return appKnowledgeStored{}, "", err
		}
	}
	return appKnowledgeStored{Hash: knowledgePagesHash(dir, read), Pages: len(items), Parts: parts, SHA256: read.SHA256}, "", nil
}

// ---------------------------------------------------------------------------
// reading again

// appKnowledgeAgain is reading again, as an owner started it.
type appKnowledgeAgain struct {
	Started  time.Time `json:"started"`
	By       string    `json:"by"`
	Total    int       `json:"total"` // files to read again, when started
	Done     int       `json:"done"`
	Skipped  int       `json:"skipped,omitempty"`
	Finished time.Time `json:"finished,omitzero"`
	Error    string    `json:"error,omitempty"`
}

// appKnowledgeAgainFile is a file to read again, or to store again.
type appKnowledgeAgainFile struct {
	channel string
	sub     appSlackIngest
	name    string // the channel's
	file    appSlackFileCandidate
	// Whole: stored whole, before the reader. Older: pages an older
	// reader read, or none read. Changed: pages changed since stored.
	Whole, Older, Changed bool
	// doc is the app's document, by its id: not a Slack file.
	doc string
}

// appKnowledgeAgainList is every stored file that reading again would
// read, or store again: free, with nothing read. A file read since
// "since" (by reading again, which started then) isn't read again, even
// with pages it couldn't read.
func appKnowledgeAgainList(config appConfig, state appSlackMemoryState, since time.Time) []appKnowledgeAgainFile {
	now := knowledgeReaderNow()
	var list []appKnowledgeAgainFile
	for _, sub := range config.SlackIngest {
		channel := state.Channels[sub.Channel]
		if channel == nil {
			continue
		}
		dir := slackIngestDir(sub.Channel)
		from, err := slackIngestFromTS(sub.From, sub.Added)
		if err != nil || from == "0" {
			from = ""
		}
		messages, _, err := slackIngestRead(dir, from, "", "", 0)
		if err != nil {
			continue
		}
		log := loadSlackIngestChannel(sub.Channel)
		name := firstNonEmpty(log.Name, sub.Name, sub.Channel)
		for _, each := range appSlackFileCandidates(sub, dir, name, messages, log) {
			was := channel.Files[each.key]
			if was == "" || strings.HasPrefix(was, "skip") || was != each.version || !appKnowledgeReads(each.path, each.name) {
				continue
			}
			item := appKnowledgeAgainFile{channel: sub.Channel, sub: sub, name: name, file: each}
			stored, paged := channel.Paged[each.key]
			if stored.Doc != "" {
				continue // the app's document: read again as one
			}
			item.Whole = !paged
			var read knowledgeRead
			info, err := os.Stat(each.path)
			pagesDir := knowledgePagesDir(each.path)
			if err == nil && readJSONFile(filepath.Join(pagesDir, knowledgeReadName), &read) && read.Size == info.Size() && len(read.Pages) > 0 {
				item.Older = knowledgeOlder(read, now) > 0 && (since.IsZero() || read.Read.Before(since))
				item.Changed = paged && stored.Hash != knowledgePagesHash(pagesDir, read)
			} else {
				item.Older = true
			}
			if item.Whole || item.Older || item.Changed {
				list = append(list, item)
			}
		}
	}
	// The app's documents, stored from their own pages.
	index := loadKnowledgeIndex(config.Name)
	var ids []string
	for id := range index.Documents {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		doc := index.Documents[id]
		if doc.State != knowledgeDone || doc.Pending != "" || !strings.HasPrefix(doc.Hindsight, "file:") {
			continue
		}
		path := knowledgeDocPath(config.Name, doc)
		item := appKnowledgeAgainFile{doc: id, file: appSlackFileCandidate{key: id, doc: doc.Hindsight, path: path, name: doc.Name}}
		var read knowledgeRead
		pagesDir := knowledgePagesDir(path)
		if readJSONFile(filepath.Join(pagesDir, knowledgeReadName), &read) && len(read.Pages) > 0 {
			item.Older = knowledgeOlder(read, now) > 0 && (since.IsZero() || read.Read.Before(since))
			item.Changed = doc.Hash != knowledgePagesHash(pagesDir, read)
		}
		if item.Older || item.Changed {
			list = append(list, item)
		}
	}
	return list
}

// appKnowledgeAgainEstimate is what reading again costs: the pages the
// page model reads, and the files the memory stores again.
type appKnowledgeAgainEstimate struct {
	Files      int     `json:"files"`       // files read or stored again
	Pages      int     `json:"pages"`       // pages the page model reads
	ReadUSD    float64 `json:"read_usd"`    // -1: no price known
	Store      int     `json:"store"`       // files the memory stores again, at most
	StorePages int     `json:"store_pages"` // their pages
	MemoryUSD  float64 `json:"memory_usd"`  // at most; -1: no price known
	Reader     string  `json:"reader"`
	// On is the endpoint the page model reads on, at no cost, and
	// Minutes about how long the pages take there.
	On      string `json:"on,omitempty"`
	Minutes int    `json:"minutes,omitempty"`
	Memory  string `json:"memory"` // the memory's model
	Words   string `json:"words"`
	// Again is reading again, when it runs or ran.
	Again *appKnowledgeAgain `json:"again,omitempty"`
}

// appKnowledgeAgainFor counts the pages of every file reading again
// would read (free: a PDF's pages are counted in the memory box) and
// prices them. With count false it only lists them.
func appKnowledgeAgainFor(team string, config appConfig, count bool) (appKnowledgeAgainEstimate, error) {
	state := loadAppSlackMemory(team)
	reader := knowledgeReaderNow()
	estimate := appKnowledgeAgainEstimate{Reader: reader.Model, Memory: appMemoryModel(config), Again: state.Again, ReadUSD: -1, MemoryUSD: -1}
	var asked appKnowledgeAgainAsk
	if readJSONFile(appKnowledgeAgainAskPath(team), &asked) && (state.Again == nil || !state.Again.Finished.IsZero()) {
		// Started, and the next pass begins it.
		estimate.Again = &appKnowledgeAgain{Started: asked.At, By: asked.By, Total: asked.Files}
	}
	list := appKnowledgeAgainList(config, state, time.Time{})
	estimate.Files = len(list)
	chunks := 0
	for _, item := range list {
		estimate.Store++
		if !count {
			continue
		}
		read, err := knowledgeReadPages(team, item.file.path, item.file.name, knowledgeReadOptions{Count: true})
		if err != nil {
			continue
		}
		pages := knowledgeOlder(read, reader) + read.Unread
		if knowledgeOwnReaders[read.Kind] != "" && read.Unread == 0 {
			pages = 0 // hi reads them itself
		}
		if !item.Whole && !item.Changed && pages == 0 {
			estimate.Store-- // nothing changes
		}
		estimate.Pages += pages
		for _, page := range knowledgeCountedPages(read) {
			chars := page.Chars
			if page.How == knowledgeHowTodo {
				chars = max(page.Layer, appSlackMediaChars/2)
			}
			chunks += appSlackChunks(chars)
			estimate.StorePages++
		}
	}
	if !count {
		estimate.Words = fmt.Sprintf("%d files were read by an older reader, or stored whole before the reader.", estimate.Files)
		return estimate, nil
	}
	if endpoint, minutes, free := knowledgeOnEndpoint(reader, estimate.Pages); free {
		estimate.On, estimate.Minutes, estimate.ReadUSD = endpoint, minutes, 0
		estimate.Reader = strings.TrimPrefix(reader.On, endpoint+"/")
	} else if in, out, ok := appSlackModelPrice(reader.Model); ok {
		estimate.ReadUSD = float64(estimate.Pages) * (knowledgePageIn*in + knowledgePageOut*out)
	}
	if in, out, ok := appSlackModelPrice(estimate.Memory); ok {
		estimate.MemoryUSD = float64(chunks) * (appSlackChunkIn*in + appSlackChunkOut*out)
	}
	estimate.Words = appKnowledgeAgainWords(estimate)
	return estimate, nil
}

// appKnowledgeAgainWords says an estimate in a few short sentences.
func appKnowledgeAgainWords(e appKnowledgeAgainEstimate) string {
	if e.Files == 0 {
		return "Nothing to read again: today's reader read every file, and the memory has every page."
	}
	text := fmt.Sprintf("%d files to read again.", e.Files)
	if e.Files == 1 {
		text = "1 file to read again."
	}
	if e.Pages > 0 {
		text += fmt.Sprintf(" The page model (%s) reads %s pages", e.Reader, appGroupThousands(e.Pages))
		if e.On != "" {
			text += fmt.Sprintf(" on %s, at no cost, in %s", e.On, endpointMinutesWords(e.Minutes))
		} else if e.ReadUSD >= 0 {
			text += " for " + appAboutUSD(e.ReadUSD)
		}
		text += "."
	}
	if e.Store > 0 {
		text += fmt.Sprintf(" The memory stores at most %d files again, %s pages", e.Store, appGroupThousands(e.StorePages))
		if e.MemoryUSD >= 0.01 {
			text += ", for at most about " + appUSDWords(e.MemoryUSD)
		} else if e.MemoryUSD >= 0 {
			text += ", for less than $0.01"
		}
		text += ", only those whose pages changed."
	}
	return text
}

// appUSDWords is an amount for people.
func appUSDWords(usd float64) string {
	if usd < 0.01 {
		return "less than $0.01"
	}
	return fmt.Sprintf("$%.2f", math.Round(usd*100)/100)
}

// appAboutUSD is an estimate in words: "about $0.42", or "less than
// $0.01".
func appAboutUSD(usd float64) string {
	if usd < 0.01 {
		return "less than $0.01"
	}
	return "about " + appUSDWords(usd)
}

// appKnowledgeAgainAsk is an owner's start, kept until the next pass
// takes it: a pass can store a long file for minutes, and the start
// doesn't wait for it.
type appKnowledgeAgainAsk struct {
	By    string    `json:"by"`
	At    time.Time `json:"at"`
	Files int       `json:"files"`
}

func appKnowledgeAgainAskPath(team string) string {
	return filepath.Join(appDir(team), "knowledge-again.json")
}

// appKnowledgeAgainStart starts reading again, for an owner: the next
// pass, within two minutes, begins it.
func appKnowledgeAgainStart(team, by string, now time.Time) (appKnowledgeAgain, error) {
	config, err := loadApp(team)
	if err != nil {
		return appKnowledgeAgain{}, err
	}
	if !appMemoryOn(config) {
		return appKnowledgeAgain{}, errors.New("the app's memory is off")
	}
	state := loadAppSlackMemory(team)
	if state.Again != nil && state.Again.Finished.IsZero() {
		return *state.Again, errors.New("reading again runs already, since " + state.Again.Started.UTC().Format("2 Jan 15:04 UTC"))
	}
	var asked appKnowledgeAgainAsk
	if readJSONFile(appKnowledgeAgainAskPath(team), &asked) {
		return appKnowledgeAgain{}, errors.New("reading again starts within two minutes: " + asked.By + " started it")
	}
	list := appKnowledgeAgainList(config, state, time.Time{})
	if len(list) == 0 {
		return appKnowledgeAgain{}, errors.New("nothing to read again: today's reader read every file")
	}
	ask := appKnowledgeAgainAsk{By: by, At: now.UTC(), Files: len(list)}
	if err := writeJSONFile(appKnowledgeAgainAskPath(team), ask, 0o600); err != nil {
		return appKnowledgeAgain{}, err
	}
	return appKnowledgeAgain{Started: ask.At, By: by, Total: len(list)}, nil
}

// appKnowledgeAgainTake begins reading again when an owner asked: in the
// pass, which holds the memory's lock.
func appKnowledgeAgainTake(team string, config appConfig, state *appSlackMemoryState) {
	var asked appKnowledgeAgainAsk
	if !readJSONFile(appKnowledgeAgainAskPath(team), &asked) {
		return
	}
	os.Remove(appKnowledgeAgainAskPath(team))
	if state.Again != nil && state.Again.Finished.IsZero() {
		return
	}
	if list := appKnowledgeAgainList(config, *state, time.Time{}); len(list) > 0 {
		state.Again = &appKnowledgeAgain{Started: asked.At, By: asked.By, Total: len(list)}
	}
}

// appKnowledgeAgainPass reads again a few of the files, and stores again
// those whose pages changed.
func appKnowledgeAgainPass(team, bank string, config appConfig, state *appSlackMemoryState, now time.Time) error {
	again := state.Again
	list := appKnowledgeAgainList(config, *state, again.Started)
	again.Error = ""
	for i, item := range list {
		if i >= appKnowledgeAgainEach {
			return nil
		}
		if item.doc != "" {
			if err := appKnowledgeAgainDoc(team, bank, config, state, item.doc, now); err != nil {
				return fmt.Errorf("%s: %w", item.file.name, err)
			}
			again.Done++
			continue
		}
		channel := state.Channels[item.channel]
		read, err := knowledgeReadPages(team, item.file.path, item.file.name, knowledgeReadOptions{Again: true})
		if skip := (knowledgeSkipError{}); errors.As(err, &skip) {
			channel.Files[item.file.key] = "skip: " + skip.why
			appKnowledgeDelete(team, bank, item.file.doc, channel.Paged[item.file.key].Parts)
			delete(channel.Paged, item.file.key)
			again.Skipped++
			continue
		}
		if err != nil {
			return fmt.Errorf("%s: %w", item.file.name, err)
		}
		stored, paged := channel.Paged[item.file.key]
		if paged && stored.Hash == knowledgePagesHash(knowledgePagesDir(item.file.path), read) {
			again.Done++ // read again, and nothing changed: nothing to store
			continue
		}
		metadata := map[string]string{"channel": item.channel, "channel_name": item.name, "file": item.file.name}
		if item.file.message.TS != "" {
			metadata["thread"] = firstNonEmpty(item.file.message.Thread, item.file.message.TS)
		}
		file := appKnowledgeFile{path: item.file.path, name: item.file.name, doc: item.file.doc, context: item.file.context,
			where: "the Slack channel #" + item.name, tags: appSlackMemoryTags(item.sub), metadata: metadata, when: appSlackCandidateTime(item.file)}
		next, skip, err := appKnowledgeStorePages(team, bank, file, read, stored.Parts, true)
		if err != nil {
			return fmt.Errorf("%s: %w", item.file.name, err)
		}
		if skip != "" {
			channel.Files[item.file.key] = skip
			delete(channel.Paged, item.file.key)
			again.Skipped++
			continue
		}
		if channel.Paged == nil {
			channel.Paged = map[string]appKnowledgeStored{}
		}
		channel.Paged[item.file.key] = next
		again.Done++
		month := now.UTC().Format("2006-01")
		if state.Units == nil {
			state.Units = map[string]int{}
		}
		state.Units[month]++
	}
	again.Finished = now.UTC()
	return nil
}

// appKnowledgeAgainDoc reads one of the app's documents again, and
// stores it again when a page changed.
func appKnowledgeAgainDoc(team, bank string, config appConfig, state *appSlackMemoryState, id string, now time.Time) error {
	index := loadKnowledgeIndex(team)
	doc := index.Documents[id]
	if doc == nil || len(doc.Places) == 0 {
		return nil
	}
	path := knowledgeDocPath(team, doc)
	read, err := knowledgeReadPages(team, path, doc.Name, knowledgeReadOptions{Again: true})
	if err != nil {
		return err
	}
	hash := knowledgePagesHash(knowledgePagesDir(path), read)
	if hash == doc.Hash {
		return knowledgeUpdate(team, func(index *knowledgeIndex) error {
			if doc := index.Documents[id]; doc != nil {
				doc.Cost = read.Cost
			}
			return nil
		})
	}
	first := doc.Places[0]
	when := doc.Added
	if day, err := time.Parse("2006-01-02", first.Date); err == nil {
		when = day
	}
	file := appKnowledgeFile{path: path, name: first.Name, doc: doc.Hindsight,
		context: "A document uploaded to the app's knowledge, in the collection " + first.Collection,
		where:   "collection " + first.Collection, tags: appKnowledgeTags(config, state, index, doc.Hindsight),
		metadata: map[string]string{"collection": first.Collection, "document": doc.ID}, when: when}
	stored, skip, err := appKnowledgeStorePages(team, bank, file, read, doc.Parts, true)
	if err != nil {
		return err
	}
	return knowledgeUpdate(team, func(index *knowledgeIndex) error {
		if doc := index.Documents[id]; doc != nil {
			doc.Cost = read.Cost
			doc.Parts, doc.Stored, doc.Hash = stored.Parts, stored.Pages, stored.Hash
			if skip != "" {
				doc.State, doc.Error, doc.Hindsight = knowledgeFailed, strings.TrimPrefix(skip, "skip: "), ""
			}
		}
		return nil
	})
}

// ---------------------------------------------------------------------------
// the reader on one file: hi dev knowledge read

// appKnowledgeReadRequest is POST $HI_KNOWLEDGE_URL/read.
type appKnowledgeReadRequest struct {
	Name  string `json:"name"`
	Data  string `json:"data"` // base64
	First int    `json:"first,omitempty"`
	Last  int    `json:"last,omitempty"`
}

// appKnowledgeReadPage is one page of the answer.
type appKnowledgeReadPage struct {
	N     int     `json:"n"`
	How   string  `json:"how"`
	Text  string  `json:"text"`
	Layer string  `json:"layer,omitempty"`
	Cost  float64 `json:"cost,omitempty"`
	Error string  `json:"error,omitempty"`
}

// appKnowledgeMaxRead is the largest file POST /read takes.
const appKnowledgeMaxRead = 30 << 20

// appKnowledgeRead reads one file with today's reader and keeps nothing:
// its pages, and what they cost (the app's knowledge-pages spend).
func appKnowledgeRead(team string, request appKnowledgeReadRequest) (map[string]any, error) {
	data, err := base64.StdEncoding.DecodeString(request.Data)
	if err != nil {
		return nil, errors.New("data is the file in base64")
	}
	if len(data) > appKnowledgeMaxRead {
		return nil, fmt.Errorf("the file is larger than %s", formatAppSize(appKnowledgeMaxRead))
	}
	name := filepath.Base(strings.TrimSpace(request.Name))
	if name == "" || name == "." || name == "/" {
		return nil, errors.New("name the file, with its extension")
	}
	if knowledgeKind(name) == "" {
		return nil, fmt.Errorf("the reader doesn't read %s files yet: it reads PDF, pictures (PNG, JPEG, GIF, WebP), HTML, text, Word, PowerPoint, Excel and CAD", firstNonEmpty(filepath.Ext(name), "these"))
	}
	work, err := os.MkdirTemp(filepath.Join(appDir(team)), "knowledge-read-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	path := filepath.Join(work, "file"+strings.ToLower(filepath.Ext(name)))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return nil, err
	}
	dir := filepath.Join(work, "pages")
	read, err := knowledgeReadPages(team, path, name, knowledgeReadOptions{First: request.First, Last: request.Last, Dir: dir})
	if err != nil {
		return nil, err
	}
	pages := []appKnowledgeReadPage{}
	for _, page := range read.Pages {
		if request.First > 0 && (page.N < request.First || page.N > max(request.Last, request.First)) {
			continue
		}
		markdown, _ := os.ReadFile(knowledgePageFile(dir, page.N, ".md"))
		layer, _ := os.ReadFile(knowledgePageFile(dir, page.N, ".txt"))
		pages = append(pages, appKnowledgeReadPage{N: page.N, How: page.How, Text: string(markdown), Layer: string(layer), Cost: page.Cost, Error: page.Error})
	}
	sort.Slice(pages, func(i, j int) bool { return pages[i].N < pages[j].N })
	return map[string]any{"name": name, "kind": read.Kind, "pages": len(read.Pages), "read": pages, "cost": read.Cost, "reader": knowledgeReaderNow().ID()}, nil
}

// appKnowledgeServe answers the knowledge's own paths, beside the Slack
// ones: POST /read, GET /again. ok false: not one of them.
func appKnowledgeServe(app string, rest string, r *http.Request) (status int, value any, ok bool) {
	refuse := func(status int, format string, args ...any) (int, any, bool) {
		return status, map[string]string{"error": "hi: " + fmt.Sprintf(format, args...)}, true
	}
	switch rest {
	case "/read":
		if r.Method != http.MethodPost {
			return refuse(http.StatusMethodNotAllowed, `POST {"name": "drawing.pdf", "data": "<base64>", "first": 1, "last": 3} as JSON`)
		}
		var request appKnowledgeReadRequest
		if err := decodeBody(r, appKnowledgeMaxRead/3*4+4096, &request); err != nil {
			return refuse(http.StatusBadRequest, `the body isn't JSON like {"name": "drawing.pdf", "data": "<base64>"}: %v`, err)
		}
		answer, err := appKnowledgeRead(app, request)
		if err != nil {
			return refuse(http.StatusBadRequest, "%v", err)
		}
		return http.StatusOK, answer, true
	case "/again":
		if r.Method != http.MethodGet {
			return refuse(http.StatusMethodNotAllowed, "GET: what reading again would read and cost. An owner starts it in the Knowledge view.")
		}
		config, err := loadApp(app)
		if err != nil {
			return refuse(http.StatusInternalServerError, "%v", err)
		}
		estimate, err := appKnowledgeAgainFor(app, config, r.URL.Query().Get("count") != "no")
		if err != nil {
			return refuse(http.StatusInternalServerError, "%v", err)
		}
		return http.StatusOK, estimate, true
	}
	return 0, nil, false
}

// appKnowledgeAgainProgress says how far reading again is, or "".
func appKnowledgeAgainProgress(again *appKnowledgeAgain) string {
	switch {
	case again == nil:
		return ""
	case again.Finished.IsZero():
		text := fmt.Sprintf("Reading again since %s: %d of %d files done.", again.Started.UTC().Format("2 Jan 15:04 UTC"), again.Done+again.Skipped, again.Total)
		if again.Error != "" {
			text += " The last pass stopped: " + again.Error
		}
		return text
	}
	text := fmt.Sprintf("Read again on %s: %d files", again.Finished.UTC().Format("2 Jan 15:04 UTC"), again.Done)
	if again.Skipped > 0 {
		text += fmt.Sprintf(", %d skipped", again.Skipped)
	}
	return text + "."
}

// appKnowledgeReadClient is hi dev knowledge read: the reader on one
// file, or what reading again would cost.
func appKnowledgeReadClient(command string, args []string, stdout io.Writer, call func(method, path string, body, out any) error) error {
	usage := usageError{"usage: " + command + " read <file> [--pages 1-3] [--json]\n       " + command + " read --again"}
	var path string
	asJSON, again := false, false
	request := appKnowledgeReadRequest{}
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--json":
			asJSON = true
		case args[i] == "--again":
			again = true
		case args[i] == "--estimate":
			// reading again is only estimated here: an owner starts it
		case args[i] == "--pages" && i+1 < len(args):
			i++
			first, last, ok := strings.Cut(args[i], "-")
			if _, err := fmt.Sscan(first, &request.First); err != nil || request.First < 1 {
				return usage
			}
			request.Last = request.First
			if ok {
				if _, err := fmt.Sscan(last, &request.Last); err != nil || request.Last < request.First {
					return usage
				}
			}
		case !strings.HasPrefix(args[i], "-") && path == "":
			path = args[i]
		default:
			return usage
		}
	}
	if again {
		if path != "" {
			return usage
		}
		var estimate appKnowledgeAgainEstimate
		if err := call("GET", appKnowledgePath+"/again", nil, &estimate); err != nil {
			return err
		}
		if asJSON {
			encoder := json.NewEncoder(stdout)
			encoder.SetIndent("", "  ")
			return encoder.Encode(estimate)
		}
		if progress := appKnowledgeAgainProgress(estimate.Again); progress != "" {
			fmt.Fprintln(stdout, progress)
		}
		fmt.Fprintln(stdout, estimate.Words)
		if estimate.Files > 0 {
			fmt.Fprintln(stdout, "An owner starts it in the dev page's Knowledge view, under Read again.")
		}
		return nil
	}
	if path == "" {
		return usage
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(data) > appKnowledgeMaxRead {
		return fmt.Errorf("%s is %s; the reader takes up to %s here", path, formatAppSize(len(data)), formatAppSize(appKnowledgeMaxRead))
	}
	request.Name, request.Data = filepath.Base(path), base64.StdEncoding.EncodeToString(data)
	var answer struct {
		Name   string                 `json:"name"`
		Kind   string                 `json:"kind"`
		Pages  int                    `json:"pages"`
		Read   []appKnowledgeReadPage `json:"read"`
		Cost   float64                `json:"cost"`
		Reader string                 `json:"reader"`
	}
	if err := call("POST", appKnowledgePath+"/read", request, &answer); err != nil {
		return err
	}
	if asJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(answer)
	}
	for _, page := range answer.Read {
		how := page.How
		switch page.How {
		case knowledgeHowCut:
			how = "cut at the token limit"
		case knowledgeHowLayer:
			how = "not read, its text layer: " + page.Error
		case knowledgeHowText:
			how = "as it is"
		}
		fmt.Fprintf(stdout, "── Page %d of %d (%s)\n%s\n", page.N, answer.Pages, how, strings.TrimSpace(firstNonEmpty(page.Text, page.Layer)))
	}
	fmt.Fprintf(stdout, "%s: %s, %d pages, read with %s, for %s. Nothing was stored.\n", answer.Name, answer.Kind, answer.Pages, answer.Reader, appUSDWords(answer.Cost))
	return nil
}
