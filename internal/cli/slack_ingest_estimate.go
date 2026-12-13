package cli

// What adding an ingestion channel with history takes (hi_slack_ingest.md,
// release 3): how many messages, conversations and files, how long hi
// reads them under Slack's limit, and what the app's memory costs to take
// them in, by its model's price on OpenRouter. From the log when hi has
// the history already (another app records the channel); else from up to
// 10 pages of Slack's history, scaled to the days asked for.

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/slack-go/slack"
)

const (
	// appSlackEstimatePages is how many pages of 200 the estimate reads.
	appSlackEstimatePages = 10
	// What the memory spends on text, measured on an app's backfill on
	// 2026-12-11 (348 conversations and files, 2.6 million characters,
	// 1,505 calls, google/gemini-4-hydrogen): Hindsight reads a document
	// in chunks of about 2,500 characters, one call each with its own
	// prompt, and builds summaries from the facts it found. Each chunk
	// took about 7,800 tokens in and 2,900 out (its thinking counts as
	// output), summaries included. A short thread is one chunk; a
	// megabyte of text is 400. z-ai/glm-5.3-flash, hi's memory model
	// since 2.6.451, wrote 37% of Gemini's output for the same input
	// (2026-12-13, the same 64 documents): about 1,100 a chunk.
	appSlackChunkChars = 2500
	appSlackChunkIn    = 7800
	appSlackChunkOut   = 1100
	// A picture, recording or video: a model writes it out first (about
	// 1,300 tokens in and 1,100 out), into about one chunk of text.
	appSlackMediaIn    = 1300
	appSlackMediaOut   = 1100
	appSlackMediaChars = 2000
	// appSlackDocOverhead is a conversation's header and names.
	appSlackDocOverhead = 100
	// appSlackMeasureFrom is how many conversations and files an app's
	// memory takes in before the dev page says what one cost it.
	appSlackMeasureFrom = 30
	// Calls a minute a backfill makes (slackIngestPace).
	appSlackBackfillPerMinute = 20
)

// appSlackTextShare is how much text Hindsight finds in a document, by
// its size, as measured on the same backfill: PDFs are mostly pictures
// and fonts, slides and sheets almost all.
var appSlackTextShare = map[string]float64{".pdf": 0.03, ".docx": 0.2, ".pptx": 0.001, ".xlsx": 0.001, ".xls": 0.001, ".html": 0.25, ".htm": 0.25}

// appSlackEstimate is what a channel's history takes.
type appSlackEstimate struct {
	Messages      int `json:"messages"`
	Conversations int `json:"conversations"` // memory documents: threads, and days of lone messages
	Files         int `json:"files"`
	// Skipped are the files the memory doesn't read: other kinds, or
	// too large.
	Skipped int     `json:"files_skipped"`
	Minutes int     `json:"minutes"` // reading the history from Slack; 0 when hi has it
	USD     float64 `json:"usd"`     // the memory's model calls; -1 when the price is unknown
	Tokens  int64   `json:"tokens"`
	Chunks  int     `json:"chunks"` // pieces of text the memory reads, a model call each
	Model   string  `json:"model"`
	// Costly are the files that cost the most, the most first, when one
	// costs $0.50 or more.
	Costly []appSlackEstimateFile `json:"costly,omitempty"`
	// Sampled says the counts are scaled from a part of the history.
	Sampled bool `json:"sampled,omitempty"`
	// Logged says hi has the history already.
	Logged bool   `json:"logged,omitempty"`
	Words  string `json:"words"`
}

type appSlackEstimateFile struct {
	Name string  `json:"name"`
	USD  float64 `json:"usd"`
}

// appSlackFileText is how much text the memory reads in a file of this
// name and size, and whether a model writes it out first; skip says why
// it isn't read (appSlackMemorySkipWhy).
func appSlackFileText(name string, size int) (chars int, media bool, skip string) {
	ext := strings.ToLower(filepath.Ext(name))
	kind := appSlackMemoryKindOf(ext)
	if ext == "" {
		// Told by its first bytes when stored: mostly HTML, such as an
		// API document.
		kind, ext = "native", ".html"
	}
	if skip = appSlackMemorySkipWhy(kind, ext, int64(size)); skip != "" {
		return 0, false, skip
	}
	switch {
	case kind == "media":
		return appSlackMediaChars, true, ""
	case appSlackTextShare[ext] > 0:
		return int(float64(size) * appSlackTextShare[ext]), false, ""
	}
	return size, false, ""
}

// appSlackChunks is how many chunks Hindsight reads a document of this
// many characters in.
func appSlackChunks(chars int) int {
	return max(1, (chars+appSlackChunkChars-1)/appSlackChunkChars)
}

// appSlackEstimateHistory reads a channel's history for the estimate:
// pages newest first, and when it was made; tests replace it.
var appSlackEstimateHistory = func(token, channel, oldest string) (messages []slack.Message, more bool, created time.Time, err error) {
	live := newLiveAppChannel(token)
	info, err := live.api.GetConversationInfo(&slack.GetConversationInfoInput{ChannelID: channel})
	if err != nil {
		return nil, false, time.Time{}, err
	}
	created = time.Unix(int64(info.Created), 0)
	latest := ""
	for page := 0; page < appSlackEstimatePages; page++ {
		batch, hasMore, err := live.page(channel, oldest, latest)
		if err != nil {
			return messages, false, created, err
		}
		messages = append(messages, batch...)
		more = hasMore
		if !hasMore || len(batch) == 0 {
			break
		}
		latest = batch[len(batch)-1].Timestamp
	}
	return messages, more, created, nil
}

// appSlackModelPrice is a model's price per token on OpenRouter; tests
// replace it.
var appSlackModelPrice = func(model string) (in, out float64, ok bool) {
	choices, err := openRouterModelChoices()
	if err != nil {
		return 0, 0, false
	}
	model = strings.TrimPrefix(model, "openrouter/")
	for _, choice := range choices {
		if choice.ID == model {
			return choice.In, choice.Out, true
		}
	}
	return 0, 0, false
}

// appSlackIngestEstimateFor estimates adding a channel to an app with
// history from: how far back.
func appSlackIngestEstimateFor(config appConfig, text, from string, now time.Time) (appSlackEstimate, error) {
	var estimate appSlackEstimate
	channel, err := appSlackIngestChannelID(text)
	if err != nil {
		return estimate, err
	}
	fromTS, err := slackIngestFromTS(firstNonEmpty(from, "now"), now)
	if err != nil {
		return estimate, err
	}
	oldest := fromTS
	if oldest == "0" {
		oldest = ""
	}
	// What the memory reads: each conversation's characters, and each
	// file's.
	var conversations []int
	type file struct {
		name  string
		chars int
		media bool
	}
	var files []file
	addFile := func(name string, size int) {
		estimate.Files++
		chars, media, skip := appSlackFileText(name, size)
		if skip != "" {
			estimate.Skipped++
			return
		}
		files = append(files, file{name, chars, media})
	}
	scale := 1.0
	log := loadSlackIngestChannel(channel)
	if log.Backfill.Done && (log.From == "0" || log.From != "" && !appTSBefore(fromTS, log.From)) {
		// hi has this history already.
		messages, _, err := slackIngestRead(slackIngestDir(channel), oldest, "", "", 0)
		if err != nil {
			return estimate, err
		}
		threads := map[string][]appChannelMessage{}
		for _, message := range messages {
			root := firstNonEmpty(message.Thread, message.TS)
			threads[root] = append(threads[root], message)
			for _, each := range message.Files {
				addFile(each.Name, each.Size)
			}
		}
		days := map[string]int{}
		for root, thread := range threads {
			chars := 0
			for _, message := range thread {
				chars += len(message.Text) + len(message.Name) + 20
			}
			if len(thread) > 1 {
				conversations = append(conversations, chars+appSlackDocOverhead)
			} else {
				days[appSlackDayKey(root)] += chars
			}
		}
		for _, chars := range days {
			conversations = append(conversations, chars+appSlackDocOverhead)
		}
		estimate.Messages, estimate.Logged = len(messages), true
	} else {
		token, err := appServerSlackToken()
		if err != nil {
			return estimate, err
		}
		messages, more, created, err := appSlackEstimateHistory(token, channel, oldest)
		if err != nil {
			return estimate, fmt.Errorf("Slack didn't give the channel's history: %w", err)
		}
		replies, threads := 0, 0
		days := map[string]int{}
		for _, message := range messages {
			if message.ThreadTimestamp != "" && message.ThreadTimestamp != message.Timestamp {
				continue
			}
			replies += message.ReplyCount
			for _, each := range message.Files {
				addFile(each.Name, each.Size)
			}
			if message.ReplyCount > 0 {
				threads++
				conversations = append(conversations, (len(message.Text)+40)*(1+message.ReplyCount)+appSlackDocOverhead)
			} else {
				days[appSlackDayKey(message.Timestamp)] += len(message.Text) + 40
			}
		}
		for _, chars := range days {
			conversations = append(conversations, chars+appSlackDocOverhead)
		}
		estimate.Messages = len(messages) + replies
		calls := float64(len(messages))/200 + float64(threads)
		if more && len(messages) > 0 {
			// Scale the part read to the days asked for.
			start := created
			if fromTS != "0" && appTSTime(fromTS).After(start) {
				start = appTSTime(fromTS)
			}
			read := now.Sub(appTSTime(messages[len(messages)-1].Timestamp))
			if whole := now.Sub(start); read > 0 && whole > read {
				scale = float64(whole) / float64(read)
				estimate.Messages = int(float64(estimate.Messages) * scale)
				calls *= scale
			}
			estimate.Sampled = true
		}
		estimate.Minutes = int(math.Ceil(calls / appSlackBackfillPerMinute))
	}
	estimate.Conversations = len(conversations)

	// The memory's model calls: a chunk at a time, and a model writing out
	// each picture, recording and video first.
	estimate.Model = appMemoryModel(config)
	priceIn, priceOut, priced := appSlackModelPrice(estimate.Model)
	chunks, media := 0, 0
	for _, chars := range conversations {
		chunks += appSlackChunks(chars)
	}
	for _, each := range files {
		n := appSlackChunks(each.chars)
		chunks += n
		if each.media {
			media++
		}
		if usd := float64(n) * (appSlackChunkIn*priceIn + appSlackChunkOut*priceOut) * scale; priced && usd >= 0.5 {
			estimate.Costly = append(estimate.Costly, appSlackEstimateFile{Name: each.name, USD: usd})
		}
	}
	sort.SliceStable(estimate.Costly, func(i, j int) bool { return estimate.Costly[i].USD > estimate.Costly[j].USD })
	if len(estimate.Costly) > 3 {
		estimate.Costly = estimate.Costly[:3]
	}
	in := float64(chunks) * appSlackChunkIn * scale
	out := float64(chunks) * appSlackChunkOut * scale
	mediaIn, mediaOut := float64(media)*appSlackMediaIn*scale, float64(media)*appSlackMediaOut*scale
	estimate.Chunks = int(float64(chunks) * scale)
	estimate.Conversations = int(float64(estimate.Conversations) * scale)
	estimate.Files = int(float64(estimate.Files) * scale)
	estimate.Skipped = int(float64(estimate.Skipped) * scale)
	estimate.Tokens = int64(in + out + mediaIn + mediaOut)
	estimate.USD = -1
	if priced {
		estimate.USD = in*priceIn + out*priceOut
		if media > 0 {
			if mIn, mOut, ok := appSlackModelPrice(loadServerModels().SlackFiles.Model); ok {
				estimate.USD += mediaIn*mIn + mediaOut*mOut
			}
		}
	}
	estimate.Words = appSlackEstimateWords(config, estimate)
	return estimate, nil
}

// appSlackMeasuredRate is what a conversation or file cost this app's
// memory: its "memory" (Hindsight) and "slack-memory" (written-out files)
// spend over the months it counted them, by what it gave the memory then.
// The lead's own memory is in "memory" too; it is small beside a channel.
func appSlackMeasuredRate(team string) (float64, bool) {
	state := loadAppSlackMemory(team)
	units, usd := 0, 0.0
	for month, n := range state.Units {
		units += n
		usd += appMemorySpend(team, month)
	}
	if units < appSlackMeasureFrom || usd <= 0 {
		return 0, false
	}
	return usd / float64(units), true
}

// appSlackEstimateWords says an estimate in a few short sentences.
func appSlackEstimateWords(config appConfig, e appSlackEstimate) string {
	about := ""
	if e.Sampled {
		about = "about "
	}
	text := fmt.Sprintf("The history has %s%s messages, in %s conversations, and %s files.", about, appGroupThousands(e.Messages),
		appGroupThousands(e.Conversations), appGroupThousands(e.Files))
	switch {
	case e.Logged:
		text += " hi has it already, from another app."
	case e.Minutes > 0:
		text += " Reading it takes about " + appMinutesWords(e.Minutes) + ", because Slack limits how fast hi can read."
	}
	if !appMemoryOn(config) {
		return text + " The app's memory is off, so it costs nothing more."
	}
	if e.Skipped > 0 {
		text += fmt.Sprintf(" The memory leaves out %s of the files: kinds it doesn't read, such as CAD models and firmware, and text over 512 KB.",
			appGroupThousands(e.Skipped))
	}
	if e.USD >= 0 {
		cost := fmt.Sprintf("$%.2f", e.USD)
		if e.USD < 0.01 {
			cost = "less than $0.01"
		}
		text += fmt.Sprintf(" The memory takes it in for about %s with %s, in about %s model calls.", cost, e.Model, appGroupThousands(e.Chunks*6/5))
		if len(e.Costly) > 0 {
			var parts []string
			for _, file := range e.Costly {
				parts = append(parts, fmt.Sprintf("%s (about $%.2f)", file.Name, file.USD))
			}
			text += " The files that cost the most: " + strings.Join(parts, ", ") + "."
		}
	} else {
		text += fmt.Sprintf(" The memory takes it in with about %s tokens of %s.", appGroupThousands(int(e.Tokens)), e.Model)
	}
	return text
}

func appMinutesWords(minutes int) string {
	switch {
	case minutes < 2:
		return "a minute"
	case minutes < 90:
		return fmt.Sprintf("%d minutes", minutes)
	case minutes < 48*60:
		return fmt.Sprintf("%d hours", (minutes+30)/60)
	}
	return fmt.Sprintf("%d days", (minutes+12*60)/(24*60))
}

// appGroupThousands writes 12345 as 12,345.
func appGroupThousands(n int) string {
	text := fmt.Sprint(n)
	if n < 0 {
		return text
	}
	for i := len(text) - 3; i > 0; i -= 3 {
		text = text[:i] + "," + text[i:]
	}
	return text
}
