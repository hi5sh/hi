package cli

// What a role may do, and what needs a person's yes. The rules are people's:
// they set them on the agency's page, and hi has only the parts
// (docs/specs/approved/hi_agency.md, "Approval rules, set by people").
// agencyDecide is the one place that says do, ask or no. Each action is
// written down as an agencyAct before it is done, so that the amounts hold
// over a restart and nothing is done twice.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// The levels of an action.
const (
	agencyDo        = "do"
	agencyAskFirst  = "ask"
	agencyDraftOnly = "draft"
)

// The actions that aren't an app's. person.do and person.pay are for every
// role: a person does those, so nothing happens by asking.
const (
	agencyWebSearch = "web.search"
	agencyWebRead   = "web.read"
	agencySlackPost = "slack.post"
	agencyPersonDo  = "person.do"
	agencyPersonPay = "person.pay"
)

// The kinds of actions, which a rule can be for as a whole.
const (
	agencyKindRead  = "read"
	agencyKindPosts = "posts"
	agencyKindWrite = "writing"
	agencyKindMoney = "money"
	agencyKindHand  = "byhand"
)

// agencyKindWords are the kinds a rule may name.
var agencyKindWords = map[string]string{
	agencyKindPosts: "posts", agencyKindWrite: "writing in an app",
	agencyKindMoney: "payments", agencyKindHand: "what a person does by hand",
}

type agencyAction struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Label string `json:"label"`
	// Notice says that others notice it.
	Notice bool `json:"notice,omitempty"`
	// ByPerson says that hi can't do it: a person does, each time.
	ByPerson bool `json:"by_person,omitempty"`
}

var agencyActions = []agencyAction{
	{Name: agencyWebSearch, Kind: agencyKindRead, Label: "search the web"},
	{Name: agencyWebRead, Kind: agencyKindRead, Label: "read web pages"},
	{Name: agencySlackPost, Kind: agencyKindPosts, Label: "post in the agency's Slack channel", Notice: true},
	{Name: agencyPersonDo, Kind: agencyKindHand, Label: "ask a person to do something", ByPerson: true},
	{Name: agencyPersonPay, Kind: agencyKindMoney, Label: "ask a person to pay", ByPerson: true, Notice: true},
}

var agencyAppAction = regexp.MustCompile(`^app\.([a-z][a-z0-9-]{0,19})\.(read|task|tool\.[A-Za-z0-9_.-]{1,64})$`)

func agencyAppNamed(name string) bool { return appNamePattern.MatchString(name) }

// agencyAppOf is the app an action is for.
func agencyAppOf(action string) (string, bool) {
	match := agencyAppAction.FindStringSubmatch(action)
	if match == nil {
		return "", false
	}
	return match[1], true
}

// action is what an action's name means in this agency.
func (c agencyConfig) action(name string) (agencyAction, bool) {
	if i := slices.IndexFunc(agencyActions, func(a agencyAction) bool { return a.Name == name }); i >= 0 {
		return agencyActions[i], true
	}
	match := agencyAppAction.FindStringSubmatch(name)
	if match == nil || !slices.ContainsFunc(c.Apps, func(a agencyApp) bool { return a.Name == match[1] }) {
		return agencyAction{}, false
	}
	switch match[2] {
	case "read":
		return agencyAction{Name: name, Kind: agencyKindRead, Label: "read in " + match[1]}, true
	case "task":
		return agencyAction{Name: name, Kind: agencyKindWrite, Label: "file tasks in " + match[1], Notice: true}, true
	}
	return agencyAction{Name: name, Kind: agencyKindRead, Label: "use " + strings.TrimPrefix(match[2], "tool.") + " of " + match[1]}, true
}

// ---------------------------------------------------------------------------
// a rule

// agencyRule is one rule of people's.
type agencyRule struct {
	ID string `json:"id"`
	// Role is whom it is for; "" is every role. What is an action or a kind.
	Role string `json:"role,omitempty"`
	What string `json:"what"`
	// When is each, first (for each receiver), above (the limits below), or
	// never.
	When string `json:"when"`
	// The limits under which it goes without asking: dollars for money, and
	// how many for anything else.
	Each  float64 `json:"each,omitempty"`
	Day   float64 `json:"day,omitempty"`
	Week  float64 `json:"week,omitempty"`
	Month float64 `json:"month,omitempty"`
	// To are the receivers it is for; none is anyone.
	To []agencyReceiver `json:"to,omitempty"`
	// Who is asked, by email or Slack member ID; none is the owners. Both
	// needs two of them.
	Who  []string `json:"who,omitempty"`
	Both bool     `json:"both,omitempty"`
	// How is written or press; "" is written for money, and a press else.
	How string `json:"how,omitempty"`
	// Until is its last day, as 2006-01-02.
	Until string `json:"until,omitempty"`
	// Outside has it hold also for work with words from outside.
	Outside bool `json:"outside,omitempty"`
	// First puts it before the more careful ones.
	First bool      `json:"first,omitempty"`
	By    string    `json:"by,omitempty"`
	At    time.Time `json:"at,omitzero"`
}

// agencyReceiver is a name and an account: the same name with another account
// is another receiver.
type agencyReceiver struct {
	Name    string `json:"name"`
	Account string `json:"account,omitempty"`
}

func (r agencyReceiver) key() string {
	account := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(r.Account))
	return strings.ToLower(strings.Join(strings.Fields(r.Name), " ")) + "\x00" + account
}

func (r agencyReceiver) String() string {
	if r.Account == "" {
		return r.Name
	}
	return r.Name + " (" + r.Account + ")"
}

func (c agencyConfig) checkRule(rule agencyRule) error {
	kind := rule.What
	if _, ok := agencyKindWords[kind]; !ok {
		action, ok := c.action(rule.What)
		if !ok {
			return fmt.Errorf("a rule is for an action or a kind of them, and %q is neither", rule.What)
		}
		kind = action.Kind
	}
	if kind == agencyKindRead {
		return errors.New("reading has no rule: what a role may read is set at the role")
	}
	if rule.Role != "" {
		if _, ok := c.role(rule.Role); !ok {
			return fmt.Errorf("a rule is for %q, which isn't a role here", rule.Role)
		}
	}
	limits := 0
	for _, limit := range []float64{rule.Each, rule.Day, rule.Week, rule.Month} {
		if limit < 0 || math.IsNaN(limit) || math.IsInf(limit, 0) {
			return errors.New("a rule's limit is a number above 0")
		}
		if limit > 0 {
			limits++
		}
	}
	switch rule.When {
	case "each":
	case "first", "never":
		if limits > 0 {
			return errors.New("a rule with limits asks above them")
		}
	case "above":
		if limits == 0 {
			return errors.New("say above what it asks: each time, a day, a week or a month")
		}
		if kind != agencyKindMoney && rule.Each > 0 {
			return errors.New("an amount for each time is for payments; for the rest, say how many a day, a week or a month")
		}
	default:
		return fmt.Errorf("a rule asks each time, the first time, above something, or never, not %q", rule.When)
	}
	if rule.When != "each" {
		switch {
		case kind == agencyKindHand || kind == agencyKindMoney && !agencyPays():
			return errors.New("hi can't pay or do this by itself yet: a person does it each time, so the rule can only say who is asked, and how")
		case kind == agencyKindMoney && rule.When != "above":
			return errors.New("a rule for payments says up to how much they go without asking")
		}
	}
	for _, to := range rule.To {
		if strings.TrimSpace(to.Name) == "" {
			return errors.New("a receiver has a name")
		}
		if kind == agencyKindMoney && rule.When != "each" && strings.TrimSpace(to.Account) == "" {
			return fmt.Errorf("say to which account %s is paid: the same name with another account asks", to.Name)
		}
	}
	if !slices.Contains([]string{"", "written", "press"}, rule.How) {
		return fmt.Errorf("a yes is written or a press, not %q", rule.How)
	}
	if rule.Both && len(rule.Who) < 2 {
		return errors.New("two together needs at least two people to ask")
	}
	if rule.Until != "" {
		if _, err := time.Parse("2006-01-02", rule.Until); err != nil {
			return fmt.Errorf("a rule's last day is a date, not %q", rule.Until)
		}
	}
	return nil
}

// agencyPays says whether hi has an action that pays by itself. There is none
// before a way to pay is connected (release 6).
func agencyPays() bool {
	return slices.ContainsFunc(agencyActions, func(a agencyAction) bool { return a.Kind == agencyKindMoney && !a.ByPerson })
}

// fits says whether a rule is for what is asked now.
func (rule agencyRule) fits(action agencyAction, ask agencyRequest, now time.Time) bool {
	if rule.What != action.Name && rule.What != action.Kind || rule.Role != "" && rule.Role != ask.Role {
		return false
	}
	if rule.Until != "" && now.Format("2006-01-02") > rule.Until {
		return false
	}
	return len(rule.To) == 0 || rule.names(ask.To)
}

func (rule agencyRule) names(to agencyReceiver) bool {
	return slices.ContainsFunc(rule.To, func(r agencyReceiver) bool { return r.key() == to.key() })
}

// ---------------------------------------------------------------------------
// the decision

// agencyRequest is what a role asks hi to do.
type agencyRequest struct {
	Role   string
	Action string
	To     agencyReceiver
	USD    float64
	// Marked says that the run may have read strangers' words.
	Marked bool
}

// agencyVerdict is what hi does about it.
type agencyVerdict struct {
	// Is is do, ask, draft, or no.
	Is   string
	Rule string // the rule's ID it goes by
	Why  string
	Who  []string
	Both bool
	How  string
}

// agencyDecide says what happens with an action. past are the actions so far,
// and most the server's highest amount (0 for none). Where nothing says that
// it may go, it asks; what the role doesn't have is refused.
func agencyDecide(c agencyConfig, ask agencyRequest, past []agencyAct, most float64, now time.Time) agencyVerdict {
	action, ok := c.action(ask.Action)
	if !ok {
		return agencyVerdict{Is: "no", Why: "there is no such action"}
	}
	now = now.In(c.zone())
	role, ok := c.role(ask.Role)
	level := role.May[ask.Action]
	if action.ByPerson {
		level = agencyAskFirst
	}
	if !ok || level == "" {
		return agencyVerdict{Is: "no", Why: "this role isn't allowed to " + action.Label}
	}
	money := action.Kind == agencyKindMoney
	if ask.USD < 0 || math.IsNaN(ask.USD) || math.IsInf(ask.USD, 0) || money && ask.USD == 0 {
		return agencyVerdict{Is: "no", Why: "say the amount in dollars"}
	}
	if level == agencyDraftOnly {
		return agencyVerdict{Is: agencyDraftOnly, Why: "the role prepares this, and a person does it"}
	}
	// A rule of a person's stands in the level's place.
	var fit []agencyRule
	for _, rule := range c.Rules {
		if rule.fits(action, ask, now) {
			fit = append(fit, rule)
		}
	}
	if first := slices.IndexFunc(fit, func(r agencyRule) bool { return r.First }); first >= 0 {
		fit = fit[first : first+1]
	}
	verdict := agencyVerdict{Is: agencyDo}
	asks := func(rule agencyRule, why string) {
		if verdict.Is != agencyAskFirst {
			verdict = agencyVerdict{Is: agencyAskFirst, Rule: rule.ID, Why: why, Who: rule.Who}
		} else if len(verdict.Who) == 0 || rule.Both && !verdict.Both {
			verdict.Who = rule.Who
		}
		verdict.Both = verdict.Both || rule.Both
		if rule.How == "written" || rule.How == "" && money {
			verdict.How = "written"
		}
	}
	open := false // for work with words from outside
	for _, rule := range fit {
		if why := rule.asks(action, ask, past, now); why != "" {
			asks(rule, why)
			continue
		}
		if verdict.Is == agencyDo {
			verdict.Rule = rule.ID
		}
		open = open || rule.Outside || rule.names(ask.To)
	}
	switch {
	case len(fit) == 0 && level == agencyAskFirst:
		asks(agencyRule{}, "nothing says that this may go without asking")
	case verdict.Is != agencyDo:
	case action.Kind == agencyKindRead:
	case action.ByPerson:
		asks(agencyRule{}, "a person does this")
	case money && len(fit) == 0:
		asks(agencyRule{}, "each payment needs a yes until a rule says otherwise")
	case money && most > 0 && ask.USD > most:
		asks(agencyRule{}, fmt.Sprintf("it is more than %s, the highest amount that goes without asking on this server", formatDollars(most)))
	case ask.Marked && action.Notice && !open:
		asks(agencyRule{}, "this work has words from outside")
	}
	if verdict.Is == agencyAskFirst {
		verdict.How = firstNonEmpty(verdict.How, "press")
		if len(verdict.Who) == 0 {
			verdict.Who = c.Owners
		}
	}
	return verdict
}

// asks is why a rule asks about this one; "" lets it go.
func (rule agencyRule) asks(action agencyAction, ask agencyRequest, past []agencyAct, now time.Time) string {
	switch rule.When {
	case "never":
		return ""
	case "first":
		if ask.To.Name == "" {
			return "it has no receiver"
		}
		for _, act := range past {
			if act.Action == ask.Action && act.To.key() == ask.To.key() && act.State == agencyActDone && act.By != "" {
				return ""
			}
		}
		return "it is the first time for " + ask.To.String()
	case "above":
		size := 1.0
		if action.Kind == agencyKindMoney {
			size = ask.USD
		}
		if rule.Each > 0 && size > rule.Each+1e-9 {
			return "it is above " + rule.amount(action.Kind, rule.Each) + " each time"
		}
		day, week, month := agencyUse(rule.ID, action.Kind, past, now)
		for _, limit := range []struct {
			most, used float64
			span       string
		}{{rule.Day, day, "day"}, {rule.Week, week, "week"}, {rule.Month, month, "month"}} {
			if limit.most > 0 && limit.used+size > limit.most+1e-9 {
				return fmt.Sprintf("with it, this %s would be above %s", limit.span, rule.amount(action.Kind, limit.most))
			}
		}
		return ""
	}
	return "the rule asks each time"
}

func (agencyRule) amount(kind string, n float64) string {
	if kind == agencyKindMoney {
		return formatDollars(n)
	}
	return fmt.Sprintf("%g", n)
}

// agencyUse is what went by a rule without asking today, this week (from
// Monday) and this month. What was begun counts, whether or not it came
// through: it may have.
func agencyUse(rule, kind string, past []agencyAct, now time.Time) (day, week, month float64) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	monday := today.AddDate(0, 0, -(int(now.Weekday())+6)%7)
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	for _, act := range past {
		if act.Rule != rule || rule == "" || act.By != "" || act.Rehearsal || act.State != agencyActBegun && act.State != agencyActDone && act.State != agencyActUnsure {
			continue
		}
		size := 1.0
		if kind == agencyKindMoney {
			size = act.USD
		}
		if !act.At.Before(today) {
			day += size
		}
		if !act.At.Before(monday) {
			week += size
		}
		if !act.At.Before(first) {
			month += size
		}
	}
	return day, week, month
}

// agencyPreview is what rules would have meant for the last 30 days: how many
// of the actions they are for would have gone without asking.
type agencyPreview struct {
	All  int     `json:"all"`
	Free int     `json:"free"`
	USD  float64 `json:"usd"`
}

func agencyPreviewRule(c agencyConfig, rule agencyRule, past []agencyAct, most float64, now time.Time) agencyPreview {
	c.Rules = slices.DeleteFunc(slices.Clone(c.Rules), func(r agencyRule) bool { return r.ID == rule.ID })
	c.Rules = append(c.Rules, rule)
	var preview agencyPreview
	var then []agencyAct
	for _, act := range past {
		action, ok := c.action(act.Action)
		ask := agencyRequest{act.Role, act.Action, act.To, act.USD, act.Marked}
		if !ok || act.Rehearsal || act.At.Before(now.AddDate(0, 0, -30)) || !rule.fits(action, ask, act.At.In(c.zone())) {
			continue
		}
		preview.All++
		verdict := agencyDecide(c, ask, then, most, act.At)
		act.Rule, act.By, act.State = verdict.Rule, "", agencyActDone
		if verdict.Is == agencyDo {
			preview.Free++
			preview.USD += act.USD
		} else {
			act.By = "a person"
		}
		then = append(then, act)
	}
	return preview
}

// agencyEarned are the actions with 20 yeses in a row and nothing changed,
// which hi suggests a freer rule for.
const agencyEarnedAfter = 20

func agencyEarned(c agencyConfig, past []agencyAct) []agencyRequest {
	var earned []agencyRequest
	for _, role := range c.Roles {
		for name := range role.May {
			action, _ := c.action(name)
			if action.Kind == agencyKindRead || action.ByPerson || action.Kind == agencyKindMoney {
				continue
			}
			row := 0
			for _, act := range slices.Backward(past) {
				if act.Role != role.Name || act.Action != name || act.Rehearsal || act.State == agencyActWaits {
					continue
				}
				if act.By == "" || act.State != agencyActDone || act.Changed {
					break
				}
				if row++; row == agencyEarnedAfter {
					earned = append(earned, agencyRequest{Role: role.Name, Action: name})
					break
				}
			}
		}
	}
	slices.SortFunc(earned, func(a, b agencyRequest) int { return strings.Compare(a.Role+a.Action, b.Role+b.Action) })
	return earned
}

// ---------------------------------------------------------------------------
// what was done

// The states of an act. What is begun when hi stops is unsure: a person says
// whether it went out, and hi never does it again by itself.
const (
	agencyActWaits  = "waits" // for a person's yes
	agencyActBegun  = "begun"
	agencyActDone   = "done"
	agencyActFailed = "failed" // surely not done
	agencyActUnsure = "unsure"
	agencyActNo     = "no"
	agencyActShown  = "shown" // only prepared: a draft, or a rehearsal
)

// agencyAct is one action of a role's, toward something outside its box.
type agencyAct struct {
	ID     string         `json:"id"`
	At     time.Time      `json:"at"`
	Item   int            `json:"item"`
	Run    string         `json:"run,omitempty"`
	Role   string         `json:"role"`
	Action string         `json:"action"`
	To     agencyReceiver `json:"to,omitzero"`
	USD    float64        `json:"usd,omitempty"`
	// Title and Text are what is done, word for word.
	Title     string `json:"title,omitempty"`
	Text      string `json:"text,omitempty"`
	Why       string `json:"why,omitempty"`
	Marked    bool   `json:"marked,omitempty"`
	Rehearsal bool   `json:"rehearsal,omitempty"`
	State     string `json:"state"`
	Rule      string `json:"rule,omitempty"`
	// By are who said yes, or no; "" went by a rule or the role's level.
	By string `json:"by,omitempty"`
	// Said is the approval as it was written.
	Said    string `json:"said,omitempty"`
	Changed bool   `json:"changed,omitempty"` // by who said yes
	Result  string `json:"result,omitempty"`
}

// agencyActs are an agency's, in files of a month each: every line is an act
// as it was from then on, and the last one counts. Nothing is taken out.
type agencyActs struct {
	mu   sync.Mutex
	dir  string
	list []agencyAct
}

func openAgencyActs(dir string) (*agencyActs, error) {
	acts := &agencyActs{dir: dir}
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	slices.Sort(files)
	at := map[string]int{}
	for _, path := range files {
		err := readJSONLines(path, func(line []byte) {
			var act agencyAct
			if json.Unmarshal(line, &act) != nil || act.ID == "" {
				return
			}
			if i, ok := at[act.ID]; ok {
				acts.list[i] = act
				return
			}
			at[act.ID] = len(acts.list)
			acts.list = append(acts.list, act)
		})
		if err != nil {
			return nil, err
		}
	}
	return acts, nil
}

// all is a copy, oldest first.
func (a *agencyActs) all() []agencyAct {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.list)
}

func (a *agencyActs) get(id string) (agencyAct, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.find(id)
}

func (a *agencyActs) find(id string) (agencyAct, bool) {
	i := slices.IndexFunc(a.list, func(act agencyAct) bool { return act.ID == id })
	if i < 0 {
		return agencyAct{}, false
	}
	return a.list[i], true
}

// decide takes the decision and writes the act down in one step: ten runs
// that ask at once share the same amounts. An act that may go is begun when
// this returns.
func (a *agencyActs) decide(c agencyConfig, act agencyAct, most float64, now time.Time) (agencyAct, agencyVerdict, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	verdict := agencyDecide(c, agencyRequest{act.Role, act.Action, act.To, act.USD, act.Marked}, a.list, most, now)
	act.ID, act.At, act.Rule, act.Why = "a-"+randomHex(5), now.UTC(), verdict.Rule, firstNonEmpty(act.Why, verdict.Why)
	switch {
	case verdict.Is == "no":
		act.State, act.Result = agencyActNo, verdict.Why
	case act.Rehearsal, verdict.Is == agencyDraftOnly:
		act.State, act.Result = agencyActShown, verdict.Why
	case verdict.Is == agencyAskFirst:
		act.State = agencyActWaits
	default:
		act.State = agencyActBegun
	}
	return act, verdict, a.write(act)
}

// move takes an act from one state to the next, once: two presses of Yes do
// one thing.
func (a *agencyActs) move(id, from, to string, change func(*agencyAct)) (agencyAct, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	act, ok := a.find(id)
	if !ok {
		return act, errors.New("there is no such action")
	}
	if act.State != from {
		return act, fmt.Errorf("this was answered already (%s)", agencyActWords(act))
	}
	act.State = to
	if change != nil {
		change(&act)
	}
	return act, a.write(act)
}

// write puts the act on the disk, and then in the list.
func (a *agencyActs) write(act agencyAct) error {
	if err := appendJSONLine(filepath.Join(a.dir, act.At.UTC().Format("2006-01")+".jsonl"), act); err != nil {
		return err
	}
	if i := slices.IndexFunc(a.list, func(old agencyAct) bool { return old.ID == act.ID }); i >= 0 {
		a.list[i] = act
	} else {
		a.list = append(a.list, act)
	}
	return nil
}

func agencyActWords(act agencyAct) string {
	words := map[string]string{agencyActWaits: "waits for a yes", agencyActBegun: "is being done", agencyActDone: "done",
		agencyActFailed: "not done", agencyActUnsure: "hi doesn't know if it was done", agencyActNo: "no", agencyActShown: "only shown"}[act.State]
	if act.By != "" {
		words += ", by " + act.By
	}
	return words
}

// ---------------------------------------------------------------------------
// files of lines

// appendJSONLine adds a line, and returns when it is on the disk.
func appendJSONLine(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	// A machine that stopped in the middle left half a line: the next begins
	// on its own.
	if info, err := file.Stat(); err == nil && info.Size() > 0 {
		last := []byte{0}
		if _, err := file.ReadAt(last, info.Size()-1); err == nil && last[0] != '\n' {
			data = append([]byte{'\n'}, data...)
		}
	}
	if _, err := file.Write(append(data, '\n')); err != nil {
		return err
	}
	return file.Sync()
}

// readJSONLines gives each line of a file that may not be there.
func readJSONLines(path string, each func([]byte)) error {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	reader := bufio.NewReader(file)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 1 {
			each(line)
		}
		if err != nil {
			return nil
		}
	}
}
