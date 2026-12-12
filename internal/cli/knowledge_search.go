package cli

// The knowledge's word search (hi_knowledge.md, release 5): exact words,
// such as a part number, in the documents' kept pages, the Slack log of
// the app's channels, and the pages of the files shared there. hi's own,
// in Go: instant and free.
//
// The index is kept in the broker's memory, a part for each document and
// each channel, and a part is made again from its kept pages or log when
// they change. Nothing is kept on disk: lost with the broker, it is made
// again at the first search.

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// knowledgeSource is where a result comes from: a document's page, or a
// Slack message or a file shared in one.
type knowledgeSource struct {
	File        string `json:"file,omitempty"`
	Page        int    `json:"page,omitempty"`
	Collection  string `json:"collection,omitempty"`
	Document    string `json:"document,omitempty"`
	Channel     string `json:"channel,omitempty"`
	ChannelName string `json:"channel_name,omitempty"`
	TS          string `json:"ts,omitempty"`
	Thread      string `json:"thread,omitempty"`
	Link        string `json:"link,omitempty"`
}

// knowledgeWord is a word: letters and digits, with the dashes, dots,
// slashes and underscores inside it, as a part number has.
var knowledgeWord = regexp.MustCompile(`[\p{L}\p{N}]+(?:[-_./][\p{L}\p{N}]+)*`)

var knowledgeWordSplit = regexp.MustCompile(`[-_./]`)

// knowledgeWords counts a text's words, in lower case: each whole, and a
// part number's pieces too ("px-2210" is also "px" and "2210").
func knowledgeWords(text string) map[string]int {
	words := map[string]int{}
	for _, word := range knowledgeWord.FindAllString(strings.ToLower(text), -1) {
		words[word]++
		if strings.ContainsAny(word, "-_./") {
			for _, piece := range knowledgeWordSplit.Split(word, -1) {
				if piece != "" {
					words[piece]++
				}
			}
		}
	}
	return words
}

type kwUnit struct {
	source      knowledgeSource
	collections []string // a document's
	appOnly     bool     // only in app_only collections
	when        time.Time
	text        string
}

type kwPosting struct {
	unit, count int32
}

// kwPart is the index of one document or one channel.
type kwPart struct {
	stamp string
	units []kwUnit
	words map[string][]kwPosting
}

func newKWPart(stamp string, units []kwUnit) *kwPart {
	part := &kwPart{stamp: stamp, units: units, words: map[string][]kwPosting{}}
	for i, unit := range units {
		for word, n := range knowledgeWords(unit.text) {
			part.words[word] = append(part.words[word], kwPosting{int32(i), int32(n)})
		}
	}
	return part
}

type kwIndex struct {
	mu    sync.Mutex
	parts map[string]*kwPart
}

var (
	knowledgeIndexesMu sync.Mutex
	knowledgeIndexes   = map[string]*kwIndex{}
)

func knowledgeWordIndex(app string) *kwIndex {
	knowledgeIndexesMu.Lock()
	defer knowledgeIndexesMu.Unlock()
	if knowledgeIndexes[app] == nil {
		knowledgeIndexes[app] = &kwIndex{parts: map[string]*kwPart{}}
	}
	return knowledgeIndexes[app]
}

// refresh makes again the parts whose source changed, and drops the
// parts of sources that are gone.
func (index *kwIndex) refresh(config appConfig) {
	index.mu.Lock()
	defer index.mu.Unlock()
	keep := map[string]bool{}
	docs := loadKnowledgeIndex(config.Name)
	for id, doc := range docs.Documents {
		if doc.Kind == "zip" || doc.Hindsight == "" || len(doc.Places) == 0 {
			continue
		}
		key := "doc:" + id
		keep[key] = true
		stamp := doc.Hash + "|" + fmt.Sprint(doc.Places) + "|" + fmt.Sprint(knowledgeAppOnlyDoc(docs, doc))
		if part := index.parts[key]; part != nil && part.stamp == stamp {
			continue
		}
		index.parts[key] = newKWPart(stamp, knowledgeDocUnits(config.Name, docs, doc))
	}
	for _, sub := range config.SlackIngest {
		key := "slack:" + sub.Channel
		keep[key] = true
		dir := slackIngestDir(sub.Channel)
		stamp := sub.From + "|" + knowledgeDirStamp(dir) + "|" + knowledgeDirStamp(filepath.Join(dir, "files"))
		if part := index.parts[key]; part != nil && part.stamp == stamp {
			continue
		}
		index.parts[key] = newKWPart(stamp, knowledgeSlackUnits(sub, dir))
	}
	for key := range index.parts {
		if !keep[key] {
			delete(index.parts, key)
		}
	}
}

// knowledgeDirStamp is what a folder holds, by name, size and time: it
// changes when a file in it does.
func knowledgeDirStamp(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var b strings.Builder
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			continue
		}
		fmt.Fprintf(&b, "%s:%d:%d;", entry.Name(), info.Size(), info.ModTime().UnixNano())
	}
	return b.String()
}

// knowledgeAppOnlyDoc says whether a document is only in app_only
// collections: the lead and the dev box don't see it.
func knowledgeAppOnlyDoc(index knowledgeIndex, doc *knowledgeDoc) bool {
	if len(doc.Places) == 0 {
		return false
	}
	for _, place := range doc.Places {
		if collection := index.Collections[place.Collection]; collection == nil || !collection.AppOnly {
			return false
		}
	}
	return true
}

func knowledgeDocUnits(team string, index knowledgeIndex, doc *knowledgeDoc) []kwUnit {
	dir := knowledgePagesDir(knowledgeDocPath(team, doc))
	var read knowledgeRead
	if !readJSONFile(filepath.Join(dir, knowledgeReadName), &read) {
		return nil
	}
	first := doc.Places[0]
	when := doc.Added
	if day, err := time.Parse("2006-01-02", first.Date); err == nil {
		when = day
	}
	var collections []string
	for _, place := range doc.Places {
		if !slices.Contains(collections, place.Collection) {
			collections = append(collections, place.Collection)
		}
	}
	appOnly := knowledgeAppOnlyDoc(index, doc)
	var units []kwUnit
	for _, page := range read.Pages {
		text := knowledgePageText(dir, page.N)
		if strings.TrimSpace(text) == "" {
			continue
		}
		units = append(units, kwUnit{source: knowledgeSource{File: first.Name, Page: page.N, Collection: first.Collection, Document: doc.ID},
			collections: collections, appOnly: appOnly, when: when, text: text})
	}
	return units
}

func knowledgeSlackUnits(sub appSlackIngest, dir string) []kwUnit {
	from, err := slackIngestFromTS(sub.From, sub.Added)
	if err != nil || from == "0" {
		from = ""
	}
	messages, _, err := slackIngestRead(dir, from, "", "", 0)
	if err != nil {
		return nil
	}
	log := loadSlackIngestChannel(sub.Channel)
	name := firstNonEmpty(log.Name, sub.Name, sub.Channel)
	base := knowledgeSlackBase(messages)
	var units []kwUnit
	for _, message := range messages {
		text := message.Name + ": " + message.Text
		for _, file := range message.Files {
			text += "\n" + file.Name
		}
		units = append(units, kwUnit{source: knowledgeSource{Channel: sub.Channel, ChannelName: name, TS: message.TS, Thread: message.Thread,
			Link: knowledgeSlackLink(base, sub.Channel, message.TS, message.Thread)}, when: appTSTime(message.TS), text: text})
	}
	// The pages of the files shared there, as the reader kept them.
	for _, each := range appSlackFileCandidates(sub, dir, name, messages, log) {
		pages := knowledgePagesDir(each.path)
		var read knowledgeRead
		if !readJSONFile(filepath.Join(pages, knowledgeReadName), &read) {
			continue
		}
		link := knowledgeSlackLink(base, sub.Channel, each.message.TS, each.message.Thread)
		for _, file := range each.message.Files {
			if file.ID == strings.TrimPrefix(each.key, "canvas:") && file.Link != "" {
				link = file.Link
			}
		}
		for _, page := range read.Pages {
			text := knowledgePageText(pages, page.N)
			if strings.TrimSpace(text) == "" {
				continue
			}
			units = append(units, kwUnit{source: knowledgeSource{File: each.name, Page: page.N, Channel: sub.Channel, ChannelName: name, TS: each.message.TS,
				Thread: each.message.Thread, Link: link}, when: appTSTime(each.message.TS), text: text})
		}
	}
	return units
}

// knowledgeSlackBase is the workspace's address (https://example.slack.com),
// from a shared file's link: "" when the channel has none yet.
func knowledgeSlackBase(messages []appChannelMessage) string {
	for i := len(messages) - 1; i >= 0; i-- {
		for _, file := range messages[i].Files {
			if at := strings.Index(file.Link, ".slack.com/"); at > 0 && strings.HasPrefix(file.Link, "https://") {
				return file.Link[:at+len(".slack.com")]
			}
		}
	}
	return ""
}

// knowledgeSlackLink is a message's link in Slack, or the channel's when
// the workspace's address isn't known.
func knowledgeSlackLink(base, channel, ts, thread string) string {
	if base == "" {
		return "https://slack.com/app_redirect?channel=" + channel
	}
	link := base + "/archives/" + channel + "/p" + strings.ReplaceAll(ts, ".", "")
	if thread != "" && thread != ts {
		link += "?thread_ts=" + thread + "&cid=" + channel
	}
	return link
}

// knowledgeSlackBases are the workspace's address of each of the app's
// channels, for the links of recall's results.
func knowledgeSlackBases(config appConfig) map[string]string {
	index := knowledgeWordIndex(config.Name)
	index.refresh(config)
	index.mu.Lock()
	defer index.mu.Unlock()
	bases := map[string]string{}
	for key, part := range index.parts {
		channel, ok := strings.CutPrefix(key, "slack:")
		if !ok {
			continue
		}
		for _, unit := range part.units {
			if at := strings.Index(unit.source.Link, "/archives/"); at > 0 {
				bases[channel] = unit.source.Link[:at]
				break
			}
		}
	}
	return bases
}

// ---------------------------------------------------------------------------
// searching

// knowledgeHit is a search result: the words around the match, and where
// it is.
type knowledgeHit struct {
	Text   string          `json:"text"`
	Score  float64         `json:"score"`
	When   string          `json:"when,omitempty"`
	Source knowledgeSource `json:"source"`
}

var knowledgePhrase = regexp.MustCompile(`"([^"]+)"`)

// knowledgeScope is what a search, recall or ask may reach: the channels
// and the collections, from the request's filters, who asks, and the
// person it is for.
type knowledgeScope struct {
	channels    map[string]bool // channel IDs
	collections map[string]bool // collection names
	allDocs     bool            // every collection: no collection named
	since       time.Time
	until       time.Time
}

func knowledgeScopeOf(config appConfig, request appSlackSearchRequest, allowed func(string) bool, now time.Time) (knowledgeScope, error) {
	if request.Channel != "" {
		request.Channels = append(request.Channels, request.Channel)
	}
	if request.Collection != "" {
		request.Collections = append(request.Collections, request.Collection)
	}
	scope := knowledgeScope{channels: map[string]bool{}, collections: map[string]bool{}}
	for _, edge := range []struct {
		text string
		into *time.Time
	}{{request.Since, &scope.since}, {request.Until, &scope.until}} {
		if edge.text == "" {
			continue
		}
		ts, err := appSlackIngestWhen(edge.text, now)
		if err != nil {
			return scope, err
		}
		if ts != "" {
			*edge.into = appTSTime(ts)
		}
	}
	index := loadKnowledgeIndex(config.Name)
	hidden := request.from == knowledgeFromLead || request.from == knowledgeFromDev
	for _, name := range request.Collections {
		collection := index.Collections[name]
		if collection == nil || hidden && collection.AppOnly {
			return scope, fmt.Errorf("the app has no collection %s; GET collections lists them", name)
		}
		scope.collections[name] = true
	}
	channelsAsked := len(request.Channels) > 0 || len(request.Labels) > 0
	if request.Source != "docs" && (len(request.Collections) == 0 || channelsAsked) {
		for _, sub := range config.SlackIngest {
			if len(request.Channels) > 0 {
				named := false
				for _, want := range request.Channels {
					want = strings.TrimPrefix(want, "#")
					named = named || want == sub.Channel || want == sub.Name || want == loadSlackIngestChannel(sub.Channel).Name
				}
				if !named {
					continue
				}
			}
			if len(request.Labels) > 0 && !slices.Contains(request.Labels, sub.Label) {
				continue
			}
			if allowed != nil && !allowed(sub.Channel) {
				continue
			}
			scope.channels[sub.Channel] = true
		}
	}
	if request.Source != "slack" && len(request.Collections) == 0 && !channelsAsked {
		scope.allDocs = true
		for name, collection := range index.Collections {
			if !hidden || !collection.AppOnly {
				scope.collections[name] = true
			}
		}
	}
	if len(scope.channels) == 0 && len(scope.collections) == 0 {
		if len(config.SlackIngest) == 0 && len(index.Documents) == 0 {
			return scope, fmt.Errorf("the knowledge has no channels or documents yet")
		}
		return scope, fmt.Errorf("none of the app's channels or collections is like that; GET sources lists them")
	}
	return scope, nil
}

// in says whether a time is in the scope's since and until.
func (scope knowledgeScope) in(when time.Time) bool {
	if scope.since.IsZero() && scope.until.IsZero() {
		return true
	}
	if when.IsZero() {
		return false
	}
	return (scope.since.IsZero() || !when.Before(scope.since)) && (scope.until.IsZero() || when.Before(scope.until))
}

// appKnowledgeSearch finds the pages and messages that have every word of
// the query, and each quoted phrase.
func appKnowledgeSearch(config appConfig, request appSlackSearchRequest, allowed func(string) bool, now time.Time) ([]knowledgeHit, error) {
	query := strings.TrimSpace(request.Query)
	if query == "" {
		return nil, fmt.Errorf("search for something: query is empty")
	}
	scope, err := knowledgeScopeOf(config, request, allowed, now)
	if err != nil {
		return nil, err
	}
	var phrases []string
	for _, match := range knowledgePhrase.FindAllStringSubmatch(query, -1) {
		phrases = append(phrases, strings.ToLower(strings.TrimSpace(match[1])))
	}
	var words []string
	for word := range knowledgeWords(strings.ReplaceAll(query, `"`, " ")) {
		words = append(words, word)
	}
	// Only the whole words: a part number's pieces match on their own.
	whole := map[string]bool{}
	for _, word := range knowledgeWord.FindAllString(strings.ToLower(query), -1) {
		whole[word] = true
	}
	words = slices.DeleteFunc(words, func(word string) bool { return !whole[word] })
	if len(words) == 0 {
		return nil, fmt.Errorf("search for words or numbers, not %q", query)
	}
	sort.Strings(words)
	limit := request.Limit
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	index := knowledgeWordIndex(config.Name)
	index.refresh(config)
	index.mu.Lock()
	defer index.mu.Unlock()
	hidden := request.from == knowledgeFromLead || request.from == knowledgeFromDev
	hits := []knowledgeHit{} // [] in the JSON, not null
	for key, part := range index.parts {
		if channel, ok := strings.CutPrefix(key, "slack:"); ok && !scope.channels[channel] {
			continue
		}
		// Each word's postings, the rarest first.
		lists := make([][]kwPosting, 0, len(words))
		for _, word := range words {
			lists = append(lists, part.words[word])
		}
		sort.Slice(lists, func(i, j int) bool { return len(lists[i]) < len(lists[j]) })
		if len(lists[0]) == 0 {
			continue
		}
		counts := map[int32]float64{}
		for _, posting := range lists[0] {
			counts[posting.unit] = math.Log1p(float64(posting.count))
		}
		for _, list := range lists[1:] {
			next := map[int32]float64{}
			for _, posting := range list {
				if score, ok := counts[posting.unit]; ok {
					next[posting.unit] = score + math.Log1p(float64(posting.count))
				}
			}
			counts = next
		}
		for i, score := range counts {
			unit := part.units[i]
			if strings.HasPrefix(key, "doc:") {
				if hidden && unit.appOnly || !slices.ContainsFunc(unit.collections, func(c string) bool { return scope.collections[c] }) {
					continue
				}
			}
			if !scope.in(unit.when) {
				continue
			}
			lower := strings.ToLower(unit.text)
			if slices.ContainsFunc(phrases, func(phrase string) bool { return !strings.Contains(lower, phrase) }) {
				continue
			}
			hit := knowledgeHit{Text: knowledgeSnippet(unit.text, append(phrases, words...)), Score: math.Round(score*1000) / 1000, Source: unit.source}
			if !unit.when.IsZero() {
				hit.When = unit.when.UTC().Format(time.RFC3339)
			}
			if strings.HasPrefix(key, "doc:") && len(unit.collections) > 0 && !scope.collections[unit.source.Collection] {
				for _, c := range unit.collections {
					if scope.collections[c] {
						hit.Source.Collection = c
						break
					}
				}
			}
			hits = append(hits, hit)
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].When > hits[j].When
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

// knowledgeSnippet is the words around the first match, on one line.
func knowledgeSnippet(text string, terms []string) string {
	lower := strings.ToLower(text)
	at := -1
	for _, term := range terms {
		if i := strings.Index(lower, term); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	if at < 0 {
		at = 0
	}
	start, end := at, at
	for n := 0; start > 0 && n < 120; n++ {
		_, size := utf8.DecodeLastRuneInString(text[:start])
		start -= size
	}
	for n := 0; end < len(text) && n < 200; n++ {
		_, size := utf8.DecodeRuneInString(text[end:])
		end += size
	}
	snippet := strings.Join(strings.Fields(text[start:end]), " ")
	if start > 0 {
		snippet = "…" + snippet
	}
	if end < len(text) {
		snippet += "…"
	}
	return snippet
}

// knowledgeSourceWords says a source in a line: "lamp-tests: report.pdf,
// page 3 (document 1a2b…)" or "#lamp, thread 1790000000.000100".
func knowledgeSourceWords(source knowledgeSource) string {
	var where string
	switch {
	case source.Collection != "":
		where = source.Collection + ": " + source.File
	case source.Channel != "":
		where = "#" + firstNonEmpty(source.ChannelName, source.Channel)
		if source.File != "" {
			where += ": " + source.File
		}
	default:
		where = source.File
	}
	if source.Page > 0 {
		where += fmt.Sprintf(", page %d", source.Page)
	}
	if source.Document != "" {
		where += " (document " + source.Document + ")"
	}
	if source.Channel != "" && source.TS != "" {
		if source.File == "" {
			where += ", " + appTSTime(source.TS).UTC().Format("2 Jan 2006 15:04") + " UTC"
		}
		if source.Link != "" && strings.Contains(source.Link, "/archives/") {
			where += " " + source.Link
		}
	}
	return where
}
