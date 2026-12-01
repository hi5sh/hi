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
	"strings"
	"time"

	"github.com/slack-go/slack"
)

const (
	// appSlackEstimatePages is how many pages of 200 the estimate reads.
	appSlackEstimatePages = 10
	// Tokens the memory spends for each conversation or file, when the
	// app has no measure of its own yet: what Hindsight spent on aiw9 on
	// 2026-12-01 for #dev-ocr's 97 conversations and 126 files, storing and
	// consolidating, with google/gemini-3.8-flash (its thinking is billed
	// as output): about 19,000 in and 13,000 out each.
	appSlackUnitIn  = 19000
	appSlackUnitOut = 13000
	// appSlackMeasureFrom is how many conversations and files an app's
	// memory takes in before its own spend is the estimate.
	appSlackMeasureFrom = 30
	// Calls a minute a backfill makes (slackIngestPace).
	appSlackBackfillPerMinute = 20
)

// appSlackEstimate is what a channel's history takes.
type appSlackEstimate struct {
	Messages      int     `json:"messages"`
	Conversations int     `json:"conversations"` // memory documents: threads, and days of lone messages
	Files         int     `json:"files"`
	Minutes       int     `json:"minutes"` // reading the history from Slack; 0 when hi has it
	USD           float64 `json:"usd"`     // the memory's model calls; -1 when the price is unknown
	Tokens        int64   `json:"tokens"`
	Model         string  `json:"model"`
	// Sampled says the counts are scaled from a part of the history.
	Sampled bool `json:"sampled,omitempty"`
	// Logged says hi has the history already.
	Logged bool `json:"logged,omitempty"`
	// PerUnit is what a conversation or file costs the memory; Measured
	// says it is this app's own, from what its memory spent.
	PerUnit  float64 `json:"per_unit,omitempty"`
	Measured bool    `json:"measured,omitempty"`
	Words    string  `json:"words"`
}

// appSlackEstimateHistory reads a channel's history for the estimate:
// pages newest first, and when it was made; tests replace it.
var appSlackEstimateHistory = func(token, channel, oldest string) (messages []slack.Message, more bool, created time.Time, err error) {
	live := newLiveTeamChannel(token)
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
	var chars int
	days := map[string]bool{}
	log := loadSlackIngestChannel(channel)
	if log.Backfill.Done && (log.From == "0" || log.From != "" && !appTSBefore(fromTS, log.From)) {
		// hi has this history already.
		messages, _, err := slackIngestRead(slackIngestDir(channel), oldest, "", "", 0)
		if err != nil {
			return estimate, err
		}
		threads := map[string]int{}
		for _, message := range messages {
			threads[firstNonEmpty(message.Thread, message.TS)]++
			chars += len(message.Text)
			estimate.Files += len(message.Files)
		}
		for root, n := range threads {
			if n > 1 {
				estimate.Conversations++
			} else {
				days[appSlackDayKey(root)] = true
			}
		}
		estimate.Messages, estimate.Logged = len(messages), true
		estimate.Conversations += len(days)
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
		for _, message := range messages {
			if message.ThreadTimestamp != "" && message.ThreadTimestamp != message.Timestamp {
				continue
			}
			chars += len(message.Text) * (1 + message.ReplyCount)
			replies += message.ReplyCount
			estimate.Files += len(message.Files)
			if message.ReplyCount > 0 {
				threads++
			} else {
				days[appSlackDayKey(message.Timestamp)] = true
			}
		}
		estimate.Messages = len(messages) + replies
		estimate.Conversations = threads + len(days)
		calls := float64(len(messages))/200 + float64(threads)
		if more && len(messages) > 0 {
			// Scale the part read to the days asked for.
			start := created
			if fromTS != "0" && appTSTime(fromTS).After(start) {
				start = appTSTime(fromTS)
			}
			read := now.Sub(appTSTime(messages[len(messages)-1].Timestamp))
			if whole := now.Sub(start); read > 0 && whole > read {
				scale := float64(whole) / float64(read)
				estimate.Messages = int(float64(estimate.Messages) * scale)
				estimate.Conversations = int(float64(estimate.Conversations) * scale)
				estimate.Files = int(float64(estimate.Files) * scale)
				chars = int(float64(chars) * scale)
				calls *= scale
			}
			estimate.Sampled = true
		}
		estimate.Minutes = int(math.Ceil(calls / appSlackBackfillPerMinute))
	}
	units := int64(estimate.Conversations + estimate.Files)
	textTokens := int64(chars / 4)
	in := units*appSlackUnitIn + textTokens
	out := units*appSlackUnitOut + textTokens/5
	estimate.Tokens = in + out
	estimate.Model = appMemoryModel(config)
	estimate.USD = -1
	if rate, ok := appSlackMeasuredRate(config.Name); ok {
		estimate.USD, estimate.PerUnit, estimate.Measured = float64(units)*rate, rate, true
	} else if priceIn, priceOut, ok := appSlackModelPrice(estimate.Model); ok {
		estimate.USD = float64(in)*priceIn + float64(out)*priceOut
		if units > 0 {
			estimate.PerUnit = estimate.USD / float64(units)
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
	if e.USD >= 0 {
		cost := fmt.Sprintf("$%.2f", e.USD)
		if e.USD < 0.01 {
			cost = "less than $0.01"
		}
		text += fmt.Sprintf(" The memory takes it in for about %s with %s", cost, e.Model)
		if e.PerUnit > 0 {
			how := "as it cost on another app"
			if e.Measured {
				how = "as it cost this app so far"
			}
			text += fmt.Sprintf(": $%.3f for each conversation or file, %s", e.PerUnit, how)
		}
		text += "."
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
