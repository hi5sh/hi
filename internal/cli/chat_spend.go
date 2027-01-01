package cli

// What the chat costs, and its limits (hi_chat.md, Limits on spending).
// Each call is a line in usage/<month>.jsonl: who, which model, how many
// tokens, how many dollars. Never a word of it. A person has a warn limit
// and a stop limit a month, and the whole chat may have both.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// What a call was for.
const (
	chatForAnswer   = "chat"
	chatForJob      = "job"
	chatForSchedule = "schedule"
	chatForKey      = "key"
	chatForSearch   = "search"
	chatForBuild    = "build" // the coder of an app
	chatForApp      = "app"   // the AI in an app, while it is used
	chatForTalk     = "talk"  // the voice (talk.go)
)

// chatUse is one call.
type chatUse struct {
	At     time.Time `json:"at"`
	Person string    `json:"person"`
	For    string    `json:"for,omitempty"`
	Model  string    `json:"model"`
	In     int64     `json:"in,omitempty"`
	Out    int64     `json:"out,omitempty"`
	USD    float64   `json:"usd,omitempty"`
	// Own is a call to one of the org's own models, which costs nothing.
	Own bool `json:"own,omitempty"`
	// Key is the person's key it came with (chat_keys.go), by its ID.
	Key string `json:"key,omitempty"`
	// App is the app whose AI it was, by chatAppMark: no name of it.
	App string `json:"app,omitempty"`
	// Chat is where its person hears of a limit it passes. It isn't kept.
	Chat string `json:"-"`
	// Wait and First are how long it waited for its turn, and for the
	// first word, in milliseconds.
	Wait  int64 `json:"wait,omitempty"`
	First int64 `json:"first,omitempty"`
}

func chatUsagePath(month string) string {
	return filepath.Join(chatDir(), "usage", month+".jsonl")
}

func chatMonth(at time.Time) string { return at.UTC().Format("2006-01") }

// chatLedger is a month's uses as read so far: only what was added since
// is read again.
type chatLedger struct {
	mu     sync.Mutex
	path   string
	offset int64
	uses   []chatUse
	person map[string]float64
	keys   map[string]float64
	apps   map[string]float64
	all    float64
	day    string
	tokens map[string]int64 // on the org's own models, today, by person
}

var chatLedgerNow chatLedger

// readLocked reads what was added since; its caller holds the lock.
func (l *chatLedger) readLocked(now time.Time) {
	if path := chatUsagePath(chatMonth(now)); l.path != path {
		l.path, l.offset, l.uses, l.all, l.day = path, 0, nil, 0, ""
		l.person, l.keys, l.apps, l.tokens = map[string]float64{}, map[string]float64{}, map[string]float64{}, map[string]int64{}
	}
	day := now.UTC().Format(time.DateOnly)
	if l.day != day {
		l.day, l.tokens = day, map[string]int64{}
		for _, use := range l.uses {
			l.count(use)
		}
	}
	file, err := os.Open(l.path)
	if err != nil {
		return
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil || info.Size() == l.offset {
		return
	}
	file.Seek(l.offset, io.SeekStart)
	reader := bufio.NewReader(file)
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			return // a line half written is read next time
		}
		l.offset += int64(len(line))
		var use chatUse
		if json.Unmarshal(line, &use) != nil {
			continue
		}
		l.uses = append(l.uses, use)
		l.person[use.Person] += use.USD
		l.all += use.USD
		if use.Key != "" {
			l.keys[use.Key] += use.USD
		}
		if use.App != "" {
			l.apps[use.App] += use.USD
		}
		l.count(use)
	}
}

// count adds a use of today to the day's tokens on the org's own models.
func (l *chatLedger) count(use chatUse) {
	if use.Own && use.At.UTC().Format(time.DateOnly) == l.day {
		l.tokens[use.Person] += use.In + use.Out
	}
}

// chatSpent is what a person, and everyone, spent this month, and the
// person's tokens on the org's own models today.
func chatSpent(person string, now time.Time) (mine, all float64, tokens int64) {
	l := &chatLedgerNow
	l.mu.Lock()
	defer l.mu.Unlock()
	l.readLocked(now)
	return l.person[person], l.all, l.tokens[person]
}

// chatKeySpent is what a key spent this month.
func chatKeySpent(key string, now time.Time) float64 {
	l := &chatLedgerNow
	l.mu.Lock()
	defer l.mu.Unlock()
	l.readLocked(now)
	return l.keys[key]
}

// chatAppMark is an app in the ledger.
func chatAppMark(id string) string { return mailHash("chat app", id)[:16] }

// chatAppSpent is what the AI in an app spent this month.
func chatAppSpent(id string, now time.Time) float64 {
	l := &chatLedgerNow
	l.mu.Lock()
	defer l.mu.Unlock()
	l.readLocked(now)
	return l.apps[chatAppMark(id)]
}

// chatUses are a month's calls.
func chatUses(at time.Time) []chatUse {
	if chatMonth(at) != chatMonth(time.Now()) {
		var l chatLedger
		l.readLocked(at)
		return l.uses
	}
	l := &chatLedgerNow
	l.mu.Lock()
	defer l.mu.Unlock()
	l.readLocked(at)
	return append([]chatUse(nil), l.uses...)
}

// chatOverError is a limit that was reached.
type chatOverError struct {
	text string
	// all says it is the whole chat's.
	all bool
}

func (e chatOverError) Error() string { return e.text }

// chatMayCall says whether a person may make one more call: to a model
// that costs money, or to one of the org's own.
func chatMayCall(config chatConfig, person string, own bool, now time.Time) error {
	chatHeld.Lock()
	defer chatHeld.Unlock()
	return chatMayCallHeld(config, person, own, now)
}

// chatHeld are the calls being answered now, whose cost isn't known yet.
// They count with about what they cost, or many at once would all pass a
// limit that each of them alone is under.
var chatHeld = struct {
	sync.Mutex
	usd   map[string]float64 // by person, by key, and "" for all
	calls map[string]int     // by person
}{usd: map[string]float64{}, calls: map[string]int{}}

// chatCallsMost is how many calls one person has answered at once: on the
// page, in jobs, and by their keys together.
const chatCallsMost = 12

var errChatBusy = errors.New("you have too many answers being written at once: wait for one")

// chatHold is a place for one call. Its release comes after the call's
// cost was noted.
func chatHold(config chatConfig, person string, key *chatKey, m chatModel, fields map[string]any, now time.Time) (func(), error) {
	about := 0.0
	if !m.own() {
		asked, _ := fields["messages"].([]map[string]any)
		data, _ := json.Marshal(fields["messages"])
		out := 4000.0
		for _, name := range []string{"max_tokens", "max_completion_tokens"} {
			if most, ok := fields[name].(float64); ok && most > 0 {
				out = min(most, 64000)
			}
		}
		about = float64(chatTextSize(asked, len(data)))/4*m.in + out*m.out
	}
	return chatHoldAbout(config, person, key, m.own(), about, now)
}

// chatHoldAbout is chatHold for a call that costs about so much.
func chatHoldAbout(config chatConfig, person string, key *chatKey, own bool, about float64, now time.Time) (func(), error) {
	return chatHoldIn(config, person, key, own, about, 1, now)
}

// chatHoldIn is chatHoldAbout with the places it takes among the person's
// answers: 0 for the AI in an app, which has places of its own, so that an
// app, or its guests, can't keep its person from the chat.
func chatHoldIn(config chatConfig, person string, key *chatKey, own bool, about float64, places int, now time.Time) (func(), error) {
	chatHeld.Lock()
	defer chatHeld.Unlock()
	if places > 0 && chatHeld.calls[person] >= chatCallsMost {
		return nil, errChatBusy
	}
	if err := chatMayCallHeld(config, person, own, now); err != nil {
		return nil, err
	}
	names := []string{person, ""}
	if key != nil {
		if spent := chatKeyTotal(*key, now) + chatHeld.usd[key.ID]; !own && spent >= key.Most {
			return nil, chatOverError{text: fmt.Sprintf("this key has used its %s", formatDollars(key.Most))}
		}
		names = append(names, key.ID)
	}
	add := func(sign float64) {
		for _, name := range names {
			if chatHeld.usd[name] += sign * about; chatHeld.usd[name] < 1e-9 {
				delete(chatHeld.usd, name)
			}
		}
	}
	add(1)
	chatHeld.calls[person] += places
	return sync.OnceFunc(func() {
		chatHeld.Lock()
		defer chatHeld.Unlock()
		add(-1)
		if chatHeld.calls[person] -= places; chatHeld.calls[person] <= 0 {
			delete(chatHeld.calls, person)
		}
	}), nil
}

func chatMayCallHeld(config chatConfig, person string, own bool, now time.Time) error {
	mine, all, tokens := chatSpent(person, now)
	mine, all = mine+chatHeld.usd[person], all+chatHeld.usd[""]
	if own {
		if config.OwnTokens > 0 && tokens >= config.OwnTokens {
			return chatOverError{text: fmt.Sprintf("You have used your %s tokens on the org's own models today. They are there again tomorrow (UTC).", formatTokens(int(config.OwnTokens)))}
		}
		return nil
	}
	if _, stop := config.limitsOf(person); stop > 0 && mine >= stop {
		return chatOverError{text: fmt.Sprintf("You have used %s of your %s in Chat this month. The models that cost money are off for you until %s, or until an admin raises your limit.", formatDollars(mine), formatDollars(stop), chatNextMonth(now))}
	}
	if _, stop := config.limitsOfAll(); stop > 0 && all >= stop {
		return chatOverError{all: true, text: fmt.Sprintf("Everyone together has used the %s that Chat may cost this month. The models that cost money are off until %s, or until an admin raises the limit.", formatDollars(stop), chatNextMonth(now))}
	}
	return nil
}

func chatNextMonth(now time.Time) string {
	return monthStart(now).AddDate(0, 1, 0).Format("January 2")
}

// ---------------------------------------------------------------------------
// noting a use, and who hears of a limit

// chatTold is told.json: which limits were told of this month.
type chatTold struct {
	Month string          `json:"month"`
	Told  map[string]bool `json:"told"`
}

// chatNews is what a use brought: a limit that was passed.
type chatNews struct {
	Person string // "" is the whole chat's
	Stop   bool
	Text   string
	// Chat is where it happened, and Key names it there.
	Chat, Key string
}

// chatNote keeps a use, and says which limits it passed, each once a
// month. A limit that an admin raised is told again when the new one is
// passed.
func chatNote(config chatConfig, use chatUse, now time.Time) ([]chatNews, error) {
	if use.At.IsZero() {
		use.At = now.UTC()
	}
	if err := chatAppendLine(chatUsagePath(chatMonth(use.At)), use); err != nil {
		return nil, err
	}
	if use.USD == 0 {
		return nil, nil
	}
	mine, all, _ := chatSpent(use.Person, now)
	type limit struct {
		person string
		at     float64
		spent  float64
		stop   bool
	}
	warn, stop := config.limitsOf(use.Person)
	warnAll, stopAll := config.limitsOfAll()
	var passed []limit
	for _, l := range []limit{{use.Person, warn, mine, false}, {use.Person, stop, mine, true}, {"", warnAll, all, false}, {"", stopAll, all, true}} {
		if l.at > 0 && l.spent >= l.at {
			passed = append(passed, l)
		}
	}
	if len(passed) == 0 {
		return nil, nil
	}
	unlock, err := lockFile(filepath.Join(chatDir(), "usage", ".told.lock"))
	if err != nil {
		return nil, err
	}
	defer unlock()
	path := filepath.Join(chatDir(), "usage", "told.json")
	var told chatTold
	readJSONFile(path, &told)
	if told.Month != chatMonth(now) || told.Told == nil {
		told = chatTold{Month: chatMonth(now), Told: map[string]bool{}}
	}
	var news []chatNews
	for _, l := range passed {
		key := fmt.Sprintf("%s %v %.2f", l.person, l.stop, l.at)
		if told.Told[key] {
			continue
		}
		told.Told[key] = true
		n := chatNews{Person: l.person, Stop: l.stop}
		if l.person != "" {
			n.Chat, n.Key = use.Chat, told.Month+" "+key
		}
		switch {
		case l.person != "" && l.stop:
			n.Text = fmt.Sprintf("You have used %s of your %s in Chat this month. The models that cost money are off for you until %s, or until an admin raises your limit.", formatDollars(l.spent), formatDollars(l.at), chatNextMonth(now))
		case l.person != "" && stop > 0:
			n.Text = fmt.Sprintf("You have used %s of your %s in Chat this month.", formatDollars(l.spent), formatDollars(stop))
		case l.person != "":
			n.Text = fmt.Sprintf("You have used %s in Chat this month.", formatDollars(l.spent))
		case l.stop:
			n.Text = fmt.Sprintf("Chat has used %s, its limit for everyone together this month. The models that cost money are off in Chat until %s, or until an admin raises the limit (Server → Chat).", formatDollars(l.spent), chatNextMonth(now))
		default:
			n.Text = fmt.Sprintf("Chat has used %s this month, for everyone together.", formatDollars(l.spent))
			if stopAll > 0 {
				n.Text += fmt.Sprintf(" It stops at %s.", formatDollars(stopAll))
			}
		}
		news = append(news, n)
	}
	if len(news) == 0 {
		return nil, nil
	}
	// A warning beside its own stop says nothing more.
	if len(news) > 1 {
		stopped := map[string]bool{}
		for _, n := range news {
			if n.Stop {
				stopped[n.Person] = true
			}
		}
		kept := news[:0]
		for _, n := range news {
			if n.Stop || !stopped[n.Person] {
				kept = append(kept, n)
			}
		}
		news = kept
	}
	return news, writeJSONFile(path, told, 0o600)
}

// chatTell is how the chat DMs a person, and the server's ops channel;
// tests replace it.
var chatTell = func(slackID, text string) error {
	if slackID == "" {
		return errors.New("they have no Slack account")
	}
	client := chatSlackNow()
	if client == nil {
		return errors.New("the server has no Slack app")
	}
	_, _, err := client.dm(slackID, text)
	return err
}

// tellNews sends what a use brought to who should hear of it: in Slack, and
// in the chat where it happened.
func (s *chatServer) tellNews(news []chatNews) {
	for _, n := range news {
		if n.Chat != "" {
			if _, err := chatAddNotice(n.Person, chatNotice{Key: n.Key, Chat: n.Chat, Stop: n.Stop, Text: n.Text}); err != nil {
				s.logf("telling someone in the chat about their limit: %v", err)
			}
		}
		if n.Person == "" {
			endpointTell(n.Text)
			continue
		}
		if person, ok := loadChatPerson(n.Person); ok {
			if err := chatTell(person.slackID(), n.Text); err != nil {
				s.logf("telling someone about their limit: %v", err)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// what IT sees

// chatPersonUse is a person's month, in numbers.
type chatPersonUse struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Email  string    `json:"email,omitempty"`
	Calls  int       `json:"calls"`
	Tokens int64     `json:"tokens"`
	USD    float64   `json:"usd"`
	Last   time.Time `json:"last,omitzero"`
	// Warn and Stop are their limits, 0 for none, and Own says they are
	// their own and not everyone's.
	Warn float64 `json:"warn"`
	Stop float64 `json:"stop"`
	Own  bool    `json:"own,omitempty"`
	// Models are what they used, most first.
	Models []chatModelUse `json:"models,omitempty"`
}

type chatModelUse struct {
	Model  string  `json:"model"`
	Calls  int     `json:"calls"`
	In     int64   `json:"in"`
	Out    int64   `json:"out"`
	USD    float64 `json:"usd"`
	Own    bool    `json:"own,omitempty"`
	People int     `json:"people,omitempty"`
	// Wait and First are medians, in milliseconds.
	Wait  int64 `json:"wait,omitempty"`
	First int64 `json:"first,omitempty"`
}

type chatDayUse struct {
	Day    string  `json:"day"`
	Calls  int     `json:"calls"`
	Tokens int64   `json:"tokens"`
	USD    float64 `json:"usd"`
	People int     `json:"people"`
}

func chatMedian(values []int64) int64 {
	if len(values) == 0 {
		return 0
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	return values[len(values)/2]
}

// chatModelUses sums uses by model, the costliest first.
func chatModelUses(uses []chatUse) []chatModelUse {
	type sum struct {
		chatModelUse
		people      map[string]bool
		wait, first []int64
	}
	by := map[string]*sum{}
	for _, use := range uses {
		m := by[use.Model]
		if m == nil {
			m = &sum{chatModelUse: chatModelUse{Model: use.Model, Own: use.Own}, people: map[string]bool{}}
			by[use.Model] = m
		}
		m.Calls++
		m.In += use.In
		m.Out += use.Out
		m.USD += use.USD
		m.people[use.Person] = true
		if use.Own {
			m.wait = append(m.wait, use.Wait)
		}
		if use.First > 0 {
			m.first = append(m.first, use.First)
		}
	}
	list := []chatModelUse{}
	for _, m := range by {
		m.People, m.Wait, m.First = len(m.people), chatMedian(m.wait), chatMedian(m.first)
		list = append(list, m.chatModelUse)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].USD != list[j].USD {
			return list[i].USD > list[j].USD
		}
		if list[i].Calls != list[j].Calls {
			return list[i].Calls > list[j].Calls
		}
		return list[i].Model < list[j].Model
	})
	return list
}

// chatDayUses sums uses by day, in order.
func chatDayUses(uses []chatUse) []chatDayUse {
	days, people := map[string]*chatDayUse{}, map[string]map[string]bool{}
	for _, use := range uses {
		day := use.At.UTC().Format(time.DateOnly)
		if days[day] == nil {
			days[day], people[day] = &chatDayUse{Day: day}, map[string]bool{}
		}
		days[day].Calls++
		days[day].Tokens += use.In + use.Out
		days[day].USD += use.USD
		people[day][use.Person] = true
	}
	list := []chatDayUse{}
	for day, sum := range days {
		sum.People = len(people[day])
		list = append(list, *sum)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Day < list[j].Day })
	return list
}

// chatPeopleUse is everyone's month, the costliest first.
func chatPeopleUse(config chatConfig, uses []chatUse) []chatPersonUse {
	by := map[string][]chatUse{}
	for _, use := range uses {
		by[use.Person] = append(by[use.Person], use)
	}
	list := []chatPersonUse{}
	add := func(id string, person chatPerson, known bool) {
		row := chatPersonUse{ID: id, Name: person.label(), Email: person.Email}
		if !known {
			row.Name = "someone removed"
		}
		for _, use := range by[id] {
			row.Calls++
			row.Tokens += use.In + use.Out
			row.USD += use.USD
			if use.At.After(row.Last) {
				row.Last = use.At
			}
		}
		row.Warn, row.Stop = config.limitsOf(id)
		_, row.Own = config.People[id]
		row.Models = chatModelUses(by[id])
		list = append(list, row)
	}
	seen := map[string]bool{}
	for _, person := range chatPeople() {
		seen[person.ID] = true
		add(person.ID, person, true)
	}
	for id := range by {
		if !seen[id] {
			add(id, chatPerson{ID: id}, false)
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].USD != list[j].USD {
			return list[i].USD > list[j].USD
		}
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
	return list
}
