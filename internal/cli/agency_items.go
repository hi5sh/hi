package cli

// Work items: the only way that work moves in an agency. An item has exactly
// one holder at each moment, a role, a person or a date, or it is closed. So
// nothing is forgotten, and two roles never do the same thing. hi writes its
// history; a role can't.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Who may hold an item.
const (
	agencyHeldByRole   = "role"
	agencyHeldByPerson = "person"
	agencyHeldByDate   = "date"
)

// The ways an item is closed.
const (
	agencyItemDone    = "done"
	agencyItemDropped = "dropped" // by a person, or with its agency's end
)

type agencyHolder struct {
	Kind string `json:"kind"`
	// Role is the role that holds it, or that it goes back to.
	Role  string    `json:"role"`
	Until time.Time `json:"until,omitzero"`
}

type agencyEvent struct {
	At   time.Time `json:"at"`
	By   string    `json:"by"`
	What string    `json:"what"`
	Text string    `json:"text,omitempty"`
}

// The kinds of what waits for a person.
const (
	agencyNeedAct      = "act"      // an action of a role's
	agencyNeedQuestion = "question" // a role asks
	agencyNeedProposal = "proposal" // a procedure, a role or a site
	agencyNeedStuck    = "stuck"    // hi stopped the work
	agencyNeedUnsure   = "unsure"   // was it done?
)

// agencyNeed is one thing that waits for a person.
type agencyNeed struct {
	ID   string    `json:"id"`
	Kind string    `json:"kind"`
	At   time.Time `json:"at"`
	Role string    `json:"role,omitempty"`
	Text string    `json:"text"`
	Act  string    `json:"act,omitempty"`
	// Change is what a proposal would do.
	Change *agencyChange `json:"change,omitempty"`
	Who    []string      `json:"who,omitempty"`
	Both   bool          `json:"both,omitempty"`
	How    string        `json:"how,omitempty"`
	// Yes are those who said so, until there are enough.
	Yes    []string `json:"yes,omitempty"`
	Open   bool     `json:"open,omitempty"`
	Answer string   `json:"answer,omitempty"`
	By     string   `json:"by,omitempty"`
	// Fine says that it was done as the role asked.
	Fine     bool      `json:"fine,omitempty"`
	Answered time.Time `json:"answered,omitzero"`
	Told     time.Time `json:"told,omitzero"`
	Reminded time.Time `json:"reminded,omitzero"`
}

// agencyChange is what a role proposes: never done without a person.
type agencyChange struct {
	Kind string `json:"kind"` // procedure, instructions, site, or other
	Role string `json:"role,omitempty"`
	Name string `json:"name,omitempty"`
	Text string `json:"text,omitempty"`
}

type agencyItem struct {
	N     int       `json:"n"`
	At    time.Time `json:"at"`
	Title string    `json:"title"`
	Text  string    `json:"text,omitempty"`
	From  string    `json:"from"`
	// Parent is the item that it came from.
	Parent int `json:"parent,omitempty"`
	// Wake is the schedule it is from.
	Wake string `json:"wake,omitempty"`
	// Holder is who has it; nil when it is closed, and Closed says how.
	Holder  *agencyHolder `json:"holder,omitempty"`
	Closed  string        `json:"closed,omitempty"`
	Ended   time.Time     `json:"ended,omitzero"`
	Marked  bool          `json:"marked,omitempty"`
	MarkWhy string        `json:"mark_why,omitempty"`
	// Rehearsal is the one it belongs to; nothing of it leaves.
	Rehearsal string  `json:"rehearsal,omitempty"`
	Case      string  `json:"case,omitempty"`
	Hands     int     `json:"hands,omitempty"`
	USD       float64 `json:"usd,omitempty"`
	// More is money that people added to its limit.
	More float64 `json:"more,omitempty"`
	// Back counts how often a role got it back with nothing new in it.
	Back map[string]int `json:"back,omitempty"`
	// News says that something new came since the last hand-over.
	News bool `json:"news,omitempty"`
	// Judged is how a case came out.
	Judged  *agencyJudged `json:"judged,omitempty"`
	Result  string        `json:"result,omitempty"`
	Files   []string      `json:"files,omitempty"`
	Needs   []agencyNeed  `json:"needs,omitempty"`
	Run     *agencyRun    `json:"run,omitempty"` // that works on it now
	Runs    []agencyRun   `json:"runs,omitempty"`
	Events  []agencyEvent `json:"events,omitempty"`
	Changed time.Time     `json:"changed,omitzero"`
	// Next are items that come of this one and aren't made yet: written with
	// its end, so that a stop in between loses none. Born names one, so that
	// none is made twice.
	Next []agencyItem `json:"next,omitempty"`
	Born string       `json:"born,omitempty"`
}

type agencyJudged struct {
	Good bool   `json:"good"`
	Text string `json:"text"`
}

// agencyRun is one run of a role on an item.
type agencyRun struct {
	ID      string     `json:"id"`
	Role    string     `json:"role"`
	Box     string     `json:"box"`
	Began   time.Time  `json:"began"`
	Ended   time.Time  `json:"ended,omitzero"`
	Marked  bool       `json:"marked,omitempty"`
	Model   string     `json:"model"`
	USD     float64    `json:"usd,omitempty"`
	Calls   int        `json:"calls,omitempty"`
	In      int64      `json:"in,omitempty"`
	Cached  int64      `json:"cached,omitempty"`
	Out     int64      `json:"out,omitempty"`
	Outcome *agencyEnd `json:"outcome,omitempty"`
	// Stop is why hi stopped it, and Down that its model wasn't there.
	Stop string `json:"stop,omitempty"`
	Down bool   `json:"down,omitempty"`
	// Asked says that this run is the one that only asks how it ended.
	Asked bool   `json:"asked,omitempty"`
	Error string `json:"error,omitempty"`
}

// agencyEnd is how a run says that it ended, with the tool finish.
type agencyEnd struct {
	How string `json:"how"` // done, hand_over, wait_person, wait_until, failed
	// To is the role that gets it.
	To    string    `json:"to,omitempty"`
	Text  string    `json:"text,omitempty"`
	Until time.Time `json:"until,omitzero"`
	// Form and Values hand over without words.
	Form   string `json:"form,omitempty"`
	Values string `json:"values,omitempty"`
}

// whole says whether an item is as an item has to be: one holder, or closed
// with nothing left open. It is asked before each write.
func (i agencyItem) whole() error {
	if i.N < 1 || i.Title == "" {
		return errors.New("a work item has a number and a title")
	}
	if i.Holder == nil {
		switch {
		case i.Closed != agencyItemDone && i.Closed != agencyItemDropped:
			return fmt.Errorf("work item %d has no holder", i.N)
		case i.Run != nil:
			return fmt.Errorf("work item %d is closed, and a run works on it", i.N)
		case i.waits():
			return fmt.Errorf("work item %d is closed, and something waits for a person", i.N)
		}
		return nil
	}
	if i.Closed != "" {
		return fmt.Errorf("work item %d is closed and has a holder", i.N)
	}
	switch i.Holder.Kind {
	case agencyHeldByRole:
		if i.Holder.Role == "" {
			return fmt.Errorf("work item %d is held by no role", i.N)
		}
	case agencyHeldByPerson:
		if !i.waits() {
			return fmt.Errorf("work item %d waits for a person, and nothing is asked", i.N)
		}
	case agencyHeldByDate:
		if i.Holder.Until.IsZero() {
			return fmt.Errorf("work item %d waits for no date", i.N)
		}
	default:
		return fmt.Errorf("work item %d is held by %q", i.N, i.Holder.Kind)
	}
	if i.Run != nil && i.Holder.Kind != agencyHeldByRole {
		return fmt.Errorf("work item %d has a run, and no role holds it", i.N)
	}
	return nil
}

func (i agencyItem) waits() bool {
	return slices.ContainsFunc(i.Needs, func(n agencyNeed) bool { return n.Open })
}

func (i *agencyItem) say(now time.Time, by, what, text string) {
	i.Events = append(i.Events, agencyEvent{now.UTC(), by, what, clipRunes(text, 20_000)})
}

func (i *agencyItem) mark(why string) {
	if !i.Marked {
		i.Marked, i.MarkWhy = true, why
	}
}

func (i *agencyItem) close(now time.Time, how string) {
	i.Holder, i.Closed, i.Ended = nil, how, now.UTC()
}

func (i *agencyItem) give(role string) {
	i.Holder = &agencyHolder{Kind: agencyHeldByRole, Role: role}
}

// toPerson has the item wait for a person, and then go back to the role that
// has it.
func (i *agencyItem) toPerson(need agencyNeed, now time.Time) {
	role := need.Role
	if i.Holder != nil {
		role = firstNonEmpty(role, i.Holder.Role)
	}
	need.ID, need.At, need.Open, need.Role = "n-"+randomHex(5), now.UTC(), true, role
	i.Needs = append(i.Needs, need)
	i.Holder = &agencyHolder{Kind: agencyHeldByPerson, Role: role}
}

// most is the item's limit in dollars.
func (i agencyItem) most(l agencyLimits) float64 { return l.full().ItemUSD + i.More }

// ended moves the item on, as its run said. What the run asked people for is
// in Needs already. children are new items that come of it.
func (i *agencyItem) ended(c agencyConfig, end agencyEnd, run agencyRun, now time.Time) (children []agencyItem, err error) {
	role, _ := c.role(run.Role)
	limits := c.Limits.full()
	if run.Marked {
		i.mark(run.Role + " works with words from outside")
	}
	switch end.How {
	case "done":
		i.Result = firstNonEmpty(end.Text, i.Result)
		i.say(now, run.Role, "done", end.Text)
		if i.waits() {
			// What it asked for is done on a yes, and that closes the item.
			i.Holder = &agencyHolder{Kind: agencyHeldByPerson, Role: run.Role}
			return nil, nil
		}
		i.close(now, agencyItemDone)
	case "hand_over":
		if !slices.Contains(role.HandsTo, end.To) {
			return nil, fmt.Errorf("%s doesn't hand work to %q", run.Role, end.To)
		}
		if i.waits() {
			return nil, errors.New("something of this item waits for a person, so it can't be handed over")
		}
		if end.Form != "" {
			// Only choices, numbers and dates go on, in an item that has
			// nothing else of this one: also its title is hi's.
			child := agencyItem{Title: fmt.Sprintf("%s, from %s's item %d", end.Form, run.Role, i.N), Text: end.Values,
				From: run.Role, Parent: i.N, Hands: i.Hands + 1, Rehearsal: i.Rehearsal}
			child.give(end.To)
			i.say(now, run.Role, "handed over as the form "+end.Form+" to "+end.To, end.Values)
			i.Result = firstNonEmpty(i.Result, "Handed over to "+end.To+" as the form "+end.Form)
			i.close(now, agencyItemDone)
			return []agencyItem{child}, nil
		}
		i.Hands++
		i.say(now, run.Role, "handed over to "+end.To, end.Text)
		if i.Back == nil {
			i.Back = map[string]int{}
		}
		if i.News {
			clear(i.Back)
		}
		if slices.ContainsFunc(i.Runs, func(r agencyRun) bool { return r.Role == end.To }) {
			i.Back[end.To]++
		}
		i.News = false
		i.give(end.To)
		switch {
		case i.Hands >= limits.Hands:
			i.toPerson(agencyNeed{Kind: agencyNeedStuck, Who: c.Owners, Text: fmt.Sprintf("This was handed over %d times. Write what should happen now.", i.Hands)}, now)
		case i.Back[end.To] >= 2:
			i.toPerson(agencyNeed{Kind: agencyNeedStuck, Who: c.Owners, Text: fmt.Sprintf("%s got this back twice with nothing new in it. Write what should happen now.", end.To)}, now)
		}
	case "wait_person":
		i.say(now, run.Role, "waits for a person", end.Text)
		if !i.waits() {
			i.toPerson(agencyNeed{Kind: agencyNeedQuestion, Role: run.Role, Who: c.Owners, Text: end.Text}, now)
		} else {
			i.Holder = &agencyHolder{Kind: agencyHeldByPerson, Role: run.Role}
		}
	case "wait_until":
		if !end.Until.After(now) || end.Until.After(now.AddDate(1, 0, 0)) {
			return nil, errors.New("the date it waits for is later than now, and within a year")
		}
		if i.waits() {
			return nil, errors.New("something of this item waits for a person; finish with wait_person")
		}
		i.say(now, run.Role, "waits until "+end.Until.In(c.zone()).Format("2 January 15:04"), end.Text)
		i.Holder = &agencyHolder{Kind: agencyHeldByDate, Role: run.Role, Until: end.Until.UTC()}
	case "failed":
		i.say(now, run.Role, "couldn't do it", end.Text)
		i.Holder = &agencyHolder{Kind: agencyHeldByRole, Role: run.Role}
		i.toPerson(agencyNeed{Kind: agencyNeedStuck, Role: run.Role, Who: c.Owners, Text: firstNonEmpty(end.Text, "It couldn't do this, and didn't say why.")}, now)
	default:
		return nil, fmt.Errorf("a run ends as done, hand_over, wait_person, wait_until or failed, not %q", end.How)
	}
	return nil, nil
}

// answered closes one thing that waited for a person. fine says that the role
// needs to hear nothing of it: it was done as it asked. When nothing else of
// the item waits, the item goes on: closed, when the role was done and all of
// it was fine, and else back to the role with the answers.
func (i *agencyItem) answered(id, answer, by string, fine bool, now time.Time) error {
	at := slices.IndexFunc(i.Needs, func(n agencyNeed) bool { return n.ID == id && n.Open })
	if at < 0 {
		return errors.New("this was answered already")
	}
	need := &i.Needs[at]
	need.Open, need.Answer, need.By, need.Answered, need.Fine = false, answer, by, now.UTC(), fine
	i.News = true
	if i.Holder == nil || i.Holder.Kind != agencyHeldByPerson || i.waits() {
		return nil
	}
	if last := len(i.Runs) - 1; last >= 0 && i.Runs[last].Outcome != nil && i.Runs[last].Outcome.How == "done" {
		since := i.Runs[last].Began
		if !slices.ContainsFunc(i.Needs, func(n agencyNeed) bool { return !n.At.Before(since) && !n.Fine }) {
			i.close(now, agencyItemDone)
			return nil
		}
	}
	i.give(firstNonEmpty(i.Holder.Role, need.Role))
	return nil
}

// ---------------------------------------------------------------------------
// their files

func agencyWorkDir(name string) string { return filepath.Join(agencyDir(name), "work") }
func agencyItemDir(name string, n int) string {
	return filepath.Join(agencyWorkDir(name), strconv.Itoa(n))
}
func agencyItemFiles(name string, n int) string {
	return filepath.Join(agencyItemDir(name, n), "files")
}

// saveAgencyItem writes an item that is whole, and no other.
func saveAgencyItem(name string, item *agencyItem, now time.Time) error {
	if err := item.whole(); err != nil {
		return err
	}
	item.Changed = now.UTC()
	dir := agencyItemDir(name, item.N)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return writeJSONFile(filepath.Join(dir, "item.json"), item, 0o600)
}

// loadAgencyItems are all items by number, and what couldn't be read.
func loadAgencyItems(name string) (map[int]*agencyItem, error) {
	entries, err := os.ReadDir(agencyWorkDir(name))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	items := map[int]*agencyItem{}
	var broken []string
	for _, entry := range entries {
		n, err := strconv.Atoi(entry.Name())
		if err != nil || !entry.IsDir() {
			continue
		}
		item := &agencyItem{}
		if !readJSONFile(filepath.Join(agencyItemDir(name, n), "item.json"), item) || item.N != n {
			broken = append(broken, entry.Name())
			continue
		}
		items[n] = item
	}
	if len(broken) > 0 {
		return items, fmt.Errorf("work items that can't be read: %s", strings.Join(broken, ", "))
	}
	return items, nil
}
