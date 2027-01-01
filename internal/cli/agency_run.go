package cli

// What runs day and night: plain code that looks what there is to do, starts a
// role's run, and moves the item on when the run has ended. Each step is
// written down before it is taken, so a service that is killed anywhere finds
// its way: a run is a box of its own and goes on without hi.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	agencyRunsOnMachine = 8
	agencyStepsMost     = 80
	// agencyFinishTime is how long a run has after it said that it ended.
	agencyFinishTime = 2 * time.Minute
	agencyRemindIn   = 24 * time.Hour
)

// Why hi stopped a run.
const (
	agencyStopRun   = "run"   // its own limit
	agencyStopItem  = "item"  // the item's
	agencyStopMoney = "money" // the day's or the month's: it goes on later
	agencyStopDown  = "down"  // its model isn't there
	agencyStopPause = "pause"
)

// agencyLook is how often hi looks; tests shorten it.
var agencyLook = 2 * time.Second

// agencyHub has all agencies of this server.
type agencyHub struct {
	log    io.Writer
	logMu  sync.Mutex
	wakeUp chan struct{}
	memory *agencyMemory
	ctx    context.Context // the service's
	began  time.Time
	jobs   sync.WaitGroup // what goes on beside the rounds

	mu  sync.Mutex
	all map[string]*agencyOne
}

func newAgencyHub(log io.Writer) *agencyHub {
	h := &agencyHub{log: log, wakeUp: make(chan struct{}, 1), began: time.Now(), all: map[string]*agencyOne{}}
	h.memory = newAgencyMemory(h)
	return h
}

func (h *agencyHub) logf(format string, args ...any) {
	h.logMu.Lock()
	defer h.logMu.Unlock()
	fmt.Fprintf(h.log, "hi: "+format+"\n", args...)
}

func (h *agencyHub) poke() {
	select {
	case h.wakeUp <- struct{}{}:
	default:
	}
}

// agencyOne is one agency, as the service has it.
type agencyOne struct {
	hub  *agencyHub
	name string

	mu      sync.Mutex
	config  agencyConfig
	items   map[int]*agencyItem
	acts    *agencyActs
	money   *agencyMoney
	gates   map[string]*agencyGate
	coders  map[string]*agencyJob
	busy    map[string]bool      // runs that are being started or ended, by ID
	gone    map[string]int       // how often a run's box wasn't seen
	wakes   map[string]time.Time // when each last went off
	told    map[string]string    // what its owners heard of already
	build   *agencyBuilding
	trouble string
}

// take opens an agency from its files.
func (h *agencyHub) take(name string) (*agencyOne, error) {
	config, ok := loadAgencyConfig(name)
	if !ok {
		return nil, fmt.Errorf("there is no agency named %q", name)
	}
	items, err := loadAgencyItems(name)
	o := &agencyOne{hub: h, name: name, config: config, items: items, gates: map[string]*agencyGate{}, coders: map[string]*agencyJob{},
		busy: map[string]bool{}, gone: map[string]int{}, wakes: map[string]time.Time{}, told: map[string]string{}}
	if err != nil {
		// What can be read goes on; the page says what can't.
		o.trouble = err.Error()
		if items == nil {
			return nil, err
		}
	}
	if o.acts, err = openAgencyActs(filepath.Join(agencyDir(name), "acts")); err != nil {
		return nil, err
	}
	o.money = &agencyMoney{dir: filepath.Join(agencyDir(name), "spend"), zone: config.zone()}
	readJSONFile(o.runPath("wakes.json"), &o.wakes)
	readJSONFile(o.runPath("told.json"), &o.told)
	o.build = loadAgencyBuilding(name)
	o.pickUp(time.Now())
	return o, nil
}

func (o *agencyOne) runPath(parts ...string) string {
	return filepath.Join(append([]string{agencyDir(o.name), "run"}, parts...)...)
}

// pickUp is what a service does first after one that was stopped somewhere.
func (o *agencyOne) pickUp(now time.Time) {
	// An action that was begun: nobody knows whether it went out.
	for _, act := range o.acts.all() {
		if act.State != agencyActBegun {
			continue
		}
		if _, err := o.acts.move(act.ID, agencyActBegun, agencyActUnsure, nil); err != nil {
			o.hub.logf("%s: %v", o.name, err)
			continue
		}
		if err := o.unsure(act, now); err != nil {
			o.hub.logf("%s: asking about an action: %v", o.name, err)
		}
	}
	o.heal(now)
	for _, n := range slices.Collect(maps.Keys(o.items)) {
		o.makeNext(n)
		item := o.items[n]
		if item.Run == nil {
			continue
		}
		if err := o.reopen(n, *item.Run); err != nil && item.Run.Outcome == nil {
			o.hub.logf("%s: item %d: %v", o.name, n, err)
		}
	}
}

// heal puts right what a stop left between an action and its item: an action is
// written first, and then that it was asked, or answered.
func (o *agencyOne) heal(now time.Time) {
	asked := map[string]bool{}
	for _, n := range slices.Collect(maps.Keys(o.items)) {
		for _, need := range o.items[n].Needs {
			asked[need.Act] = true
			act, ok := o.acts.get(need.Act)
			if !need.Open || need.Kind != agencyNeedAct || !ok || act.State == agencyActWaits || act.State == agencyActUnsure {
				continue
			}
			if _, err := o.change(n, func(item *agencyItem) error {
				return item.answered(need.ID, strings.TrimSpace(agencyActWords(act)+". "+act.Result), firstNonEmpty(act.By, "hi"), act.State == agencyActDone, now)
			}); err != nil {
				o.hub.logf("%s: item %d: %v", o.name, n, err)
			}
		}
	}
	for _, act := range o.acts.all() {
		if act.State == agencyActWaits && !asked[act.ID] {
			o.acts.move(act.ID, agencyActWaits, agencyActNo, func(a *agencyAct) { a.Result = "hi was stopped before it asked" })
		}
	}
}

// reopen opens the gate of a run that goes on.
func (o *agencyOne) reopen(n int, run agencyRun) error {
	task, _ := os.ReadFile(o.runPath(run.ID, "task.md"))
	gate := o.newGate(n, run, string(task))
	if err := gate.open(false); err != nil {
		return err
	}
	gate.spent = run.USD
	o.gates[run.ID] = gate
	return nil
}

// newGate is the gate of a run. The task says which pages of the web its role
// may open, beside those that it finds.
func (o *agencyOne) newGate(n int, run agencyRun, task string) *agencyGate {
	gate := &agencyGate{one: o, links: newChatLinks([]map[string]any{{"role": "user", "content": task}}), id: run.ID, item: n, role: run.Role, model: run.Model, marked: run.Marked, dir: o.runPath(run.ID, "gate")}
	gate.tools = o.tools(gate)
	return gate
}

// get is an agency by name.
func (h *agencyHub) get(name string) (*agencyOne, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if o := h.all[name]; o != nil {
		return o, nil
	}
	if agencyCheckName(name) != nil {
		return nil, errors.New("there is no such agency")
	}
	o, err := h.take(name)
	if err != nil {
		return nil, err
	}
	h.all[name] = o
	return o, nil
}

func (h *agencyHub) list() []*agencyOne {
	list := []*agencyOne{}
	for _, name := range agencyNames() {
		o, err := h.get(name)
		if err != nil {
			h.logf("the agency %s: %v", name, err)
			continue
		}
		list = append(list, o)
	}
	return list
}

// follow looks after them all until the service stops.
func (h *agencyHub) follow(ctx context.Context) {
	for {
		for _, o := range h.list() {
			h.tend(ctx, o)
		}
		select {
		case <-ctx.Done():
			return
		case <-h.wakeUp:
		case <-time.After(agencyLook):
		}
	}
}

// tend looks after one. What goes wrong in it stops no other.
func (h *agencyHub) tend(ctx context.Context, o *agencyOne) {
	defer func() {
		if r := recover(); r != nil {
			h.logf("%s: %v\n%s", o.name, r, debug.Stack())
		}
	}()
	settings, _ := loadAgencySettings()
	now := time.Now()
	if config := o.now(); config.State == agencyRunning {
		if end := config.ends(); !end.IsZero() && !now.Before(end) {
			if err := o.end("hi", "its last day was "+config.Goal.By); err != nil {
				h.logf("%s: ending it: %v", o.name, err)
			}
		} else if !settings.Paused {
			o.clock(now)
		}
	}
	o.dates(now)
	o.watch(ctx, now)
	if !settings.Paused {
		o.begin(ctx, settings, now)
	}
	o.remind(now)
}

func (o *agencyOne) now() agencyConfig {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.config
}

func (o *agencyOne) ownOnly() bool { return o.now().OwnModelsOnly }

// ---------------------------------------------------------------------------
// changing an item

// change changes an item, and has it on the disk before anyone sees it. An
// item that isn't whole afterwards stays as it was.
func (o *agencyOne) change(n int, edit func(*agencyItem) error) (agencyItem, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.changeLocked(n, edit)
}

func (o *agencyOne) changeLocked(n int, edit func(*agencyItem) error) (agencyItem, error) {
	item := o.items[n]
	if item == nil {
		return agencyItem{}, fmt.Errorf("there is no work item %d", n)
	}
	next := agencyItemCopy(item)
	if err := edit(next); err != nil {
		return *item, err
	}
	if err := saveAgencyItem(o.name, next, time.Now()); err != nil {
		return *item, err
	}
	o.items[n] = next
	return *next, nil
}

// agencyItemCopy shares nothing with the one it is of.
func agencyItemCopy(item *agencyItem) *agencyItem {
	next := &agencyItem{}
	data, _ := json.Marshal(item)
	json.Unmarshal(data, next)
	return next
}

// add writes a new item. It has a holder already.
func (o *agencyOne) add(item agencyItem) (agencyItem, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.addLocked(item)
}

func (o *agencyOne) addLocked(item agencyItem) (agencyItem, error) {
	now := time.Now()
	item.N = 1
	for n := range o.items {
		item.N = max(item.N, n+1)
	}
	item.At, item.Title = now.UTC(), clipRunes(strings.Join(strings.Fields(item.Title), " "), 200)
	item.say(now, item.From, "made", "")
	if err := saveAgencyItem(o.name, &item, now); err != nil {
		return item, err
	}
	o.items[item.N] = &item
	o.hub.poke()
	return item, nil
}

func (o *agencyOne) get(n int) (agencyItem, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	item := o.items[n]
	if item == nil {
		return agencyItem{}, false
	}
	return *agencyItemCopy(item), true
}

// runOf is the item that a run works on.
func (o *agencyOne) runOf(id string) (int, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for n, item := range o.items {
		if item.Run != nil && item.Run.ID == id {
			return n, true
		}
	}
	return 0, false
}

// ---------------------------------------------------------------------------
// waking

// clock makes an item for each wake that is due. One that wasn't begun yet
// does for the next time too.
func (o *agencyOne) clock(now time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	changed := false
	known := map[string]bool{}
	for _, role := range o.config.Roles {
		for _, wake := range role.Wakes {
			key := wake.key(role.Name)
			known[key] = true
			last, ok := o.wakes[key]
			if !ok {
				o.wakes[key], changed = now.UTC(), true
				continue
			}
			next := wake.next(last, o.config.zone())
			if next.IsZero() || next.After(now) {
				continue
			}
			o.wakes[key], changed = now.UTC(), true
			if role.Paused || o.openWake(key) {
				continue
			}
			item := agencyItem{Title: wake.Title, Text: wake.Text, From: "the clock", Wake: key}
			item.give(role.Name)
			if _, err := o.addLocked(item); err != nil {
				o.hub.logf("%s: waking %s: %v", o.name, role.Name, err)
			}
		}
	}
	for key := range o.wakes {
		if !known[key] {
			delete(o.wakes, key)
			changed = true
		}
	}
	if changed {
		o.keep("wakes.json", o.wakes)
	}
}

func (o *agencyOne) openWake(key string) bool {
	for _, item := range o.items {
		if item.Wake == key && item.Holder != nil && item.Holder.Kind == agencyHeldByRole {
			return true
		}
	}
	return false
}

func (o *agencyOne) keep(file string, value any) {
	if err := os.MkdirAll(o.runPath(), 0o700); err != nil {
		o.hub.logf("%s: %v", o.name, err)
		return
	}
	if err := writeJSONFile(o.runPath(file), value, 0o600); err != nil {
		o.hub.logf("%s: %v", o.name, err)
	}
}

// dates gives items back to their roles when the day they wait for is there.
func (o *agencyOne) dates(now time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for n, item := range o.items {
		if item.Holder == nil || item.Holder.Kind != agencyHeldByDate || item.Holder.Until.After(now) {
			continue
		}
		if _, err := o.changeLocked(n, func(item *agencyItem) error {
			item.say(now, "hi", "the time it waited for is there", "")
			item.News = true
			item.give(item.Holder.Role)
			return nil
		}); err != nil {
			o.hub.logf("%s: item %d: %v", o.name, n, err)
		}
	}
}

// ---------------------------------------------------------------------------
// beginning a run

// mayRun says why no more may be spent on an item now: the kind of stop, and
// words for it.
func (o *agencyOne) mayRun(n int, role string, now time.Time) (stop, why string) {
	settings, _ := loadAgencySettings()
	if settings.MonthUSD > 0 {
		sum := 0.0
		o.hub.mu.Lock()
		all := slices.Collect(maps.Values(o.hub.all))
		o.hub.mu.Unlock()
		for _, other := range all {
			sum += other.thisMonth(now)
		}
		if sum >= settings.MonthUSD {
			return agencyStopMoney, fmt.Sprintf("all agencies together have used the %s for this month", formatDollars(settings.MonthUSD))
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.mayRunLocked(n, role, now)
}

func (o *agencyOne) thisMonth(now time.Time) float64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.money.turn(now)
	return o.money.sum
}

func (o *agencyOne) mayRunLocked(n int, name string, now time.Time) (stop, why string) {
	limits := o.config.Limits.full()
	o.money.turn(now)
	role, _ := o.config.role(name)
	switch item := o.items[n]; {
	case o.money.sum >= limits.MonthUSD:
		return agencyStopMoney, fmt.Sprintf("this agency has used its %s for this month", formatDollars(limits.MonthUSD))
	case role.DayUSD > 0 && o.money.today(name, now) >= role.DayUSD:
		return agencyStopMoney, fmt.Sprintf("%s has used its %s for today", name, formatDollars(role.DayUSD))
	case item != nil && item.USD >= item.most(o.config.Limits):
		return agencyStopItem, fmt.Sprintf("this item has used its %s", formatDollars(item.most(o.config.Limits)))
	}
	return "", ""
}

// running counts the runs that there are now.
func (o *agencyOne) running() (n int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, item := range o.items {
		if item.Run != nil {
			n++
		}
	}
	return n
}

// begin starts what can be started, the oldest first.
func (o *agencyOne) begin(ctx context.Context, settings agencySettings, now time.Time) {
	all := 0
	for _, other := range o.hub.list() {
		all += other.running()
	}
	if settings.MonthUSD > 0 {
		if stop, _ := o.mayRun(0, "", now); stop == agencyStopMoney {
			return
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	config := o.config
	here := 0
	ready := []int{}
	for n, item := range o.items {
		switch {
		case item.Run != nil:
			here++
		case item.Holder == nil || item.Holder.Kind != agencyHeldByRole:
		case item.Rehearsal == "" && config.State != agencyRunning, config.State == agencyEnded:
		default:
			ready = append(ready, n)
		}
	}
	slices.Sort(ready)
	for _, n := range ready {
		if here >= config.Limits.full().Runs || all >= agencyRunsOnMachine {
			return
		}
		item := o.items[n]
		role, ok := config.role(item.Holder.Role)
		if !ok {
			o.stuck(n, agencyNeed{Text: fmt.Sprintf("The role %s, which had this, is gone. Give it to another role, or close it.", item.Holder.Role)}, now)
			continue
		}
		if role.Paused || agencyEndpointDown(role, now) != "" {
			continue
		}
		if stop, why := o.mayRunLocked(n, role.Name, now); stop == agencyStopItem {
			o.stuck(n, agencyNeed{Text: "hi stopped here: " + why + ". Say yes for as much again, or close it."}, now)
			continue
		} else if stop != "" {
			o.tell("money "+now.Format("2006-01-02"), why+". Its work waits until there is more.")
			continue
		}
		run := agencyRun{ID: "r-" + randomHex(6), Role: role.Name, Model: role.Model, Began: now.UTC(), Marked: item.Marked || config.outside(role),
			Box: fmt.Sprintf("ag-%s-%d-%d", o.name, n, len(item.Runs)+1), Asked: item.noEnd()}
		if _, err := o.changeLocked(n, func(item *agencyItem) error { item.Run = &run; return nil }); err != nil {
			o.hub.logf("%s: item %d: %v", o.name, n, err)
			continue
		}
		here++
		all++
		o.busy[run.ID] = true
		o.hub.jobs.Go(func() { o.launch(context.WithoutCancel(ctx), n, run) })
	}
}

// noEnd says that the last run ended without saying how, and wasn't asked
// yet.
func (i agencyItem) noEnd() bool {
	last := len(i.Runs) - 1
	return last >= 0 && i.Runs[last].Outcome == nil && i.Runs[last].Calls > 0 && i.Runs[last].Error == agencyNoEnd && !i.Runs[last].Asked
}

const agencyNoEnd = "it ended without calling finish"

func (o *agencyOne) stuck(n int, need agencyNeed, now time.Time) {
	need.Kind, need.Who = agencyNeedStuck, o.config.Owners
	if _, err := o.changeLocked(n, func(item *agencyItem) error { item.toPerson(need, now); return nil }); err != nil {
		o.hub.logf("%s: item %d: %v", o.name, n, err)
	}
}

// launch starts a run's box. Its item says already that it runs.
func (o *agencyOne) launch(ctx context.Context, n int, run agencyRun) {
	err := o.start(ctx, n, run)
	if err != nil {
		chatHi(ctx, agenciesDir(), "box", "rm", "--force", run.Box)
		o.change(n, func(item *agencyItem) error {
			if item.Run != nil && item.Run.ID == run.ID {
				item.Run.Error = clipRunes("it couldn't start: "+err.Error(), 1000)
			}
			return nil
		})
	}
	o.mu.Lock()
	delete(o.busy, run.ID)
	o.mu.Unlock()
	o.hub.poke()
}

func (o *agencyOne) start(ctx context.Context, n int, run agencyRun) error {
	item, _ := o.get(n)
	config := o.now()
	role, ok := config.role(run.Role)
	if !ok {
		return errors.New("its role is gone")
	}
	dir := o.runPath(run.ID)
	box := boxRole{Effort: role.Effort, Steps: agencyStepsMost, Context: agencyModelContext(ctx, role.Model), Tags: []string{"role:" + role.Name, fmt.Sprintf("item:%d", n)}}
	side := "ours"
	places := filepath.Join(agencyDir(o.name), "workspaces", role.Name)
	if run.Marked {
		side = "outside"
		box.Also = append(box.Also, filepath.Join(places, "ours")+":/ours")
	}
	box.Folder, box.History = filepath.Join(places, side), filepath.Join(places, "history-"+side)
	files := agencyItemFiles(o.name, n)
	for _, folder := range []string{filepath.Join(places, "ours"), box.Folder, box.History, files, dir} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return err
		}
	}
	box.Also = append(box.Also, files+":/item")
	if before := agencyBefore(o.name, n, role.Name); fileExists(before) {
		box.Before = before
	}
	task := o.task(config, role, item, run)
	gate := o.newGate(n, run, task)
	gate.ifDown, gate.most = role.IfDown, config.Limits.full().RunUSD
	if role.Memory != "off" && o.hub.memory.ready(ctx, config) == nil {
		gate.banks = agencyBanks(o.name, role, run.Marked)
		box.Memory = gate.banks
	}
	if err := gate.open(true); err != nil {
		return err
	}
	o.mu.Lock()
	o.gates[run.ID] = gate
	o.mu.Unlock()
	payer := boxPayer{Provider: appProviderOpenRouter, Gate: gate.dir}
	for path, value := range map[string]any{"role.json": box, "payer.json": payer} {
		if err := writeJSONFile(filepath.Join(dir, path), value, 0o600); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "task.md"), []byte(task), 0o600); err != nil {
		return err
	}
	args := []string{"agent", "hermes", "--detach", "--json", "--name", run.Box, "--role", filepath.Join(dir, "role.json"), "--payer", filepath.Join(dir, "payer.json"),
		"--task-file", filepath.Join(dir, "task.md"), "--model", role.Model, "--memory", "4g", "--max-time", (time.Duration(config.Limits.full().RunMinutes) * time.Minute).String()}
	for _, site := range role.Sites {
		args = append(args, "--allow", site, "--allow", "*."+site)
	}
	if out, err := chatHi(ctx, dir, args...); err != nil {
		return errors.New(chatLastLines(out, 3, err))
	}
	if at, ok := o.runOf(run.ID); !ok || at != n {
		o.clear(run) // its item was closed meanwhile
	}
	return nil
}

// agencyBefore is the folder with a role's conversation about an item.
func agencyBefore(name string, n int, role string) string {
	return filepath.Join(agencyItemDir(name, n), "before", role)
}

// ---------------------------------------------------------------------------
// while it runs, and its end

// stopRun has hi end a run. Its gate takes no more.
func (o *agencyOne) stopRun(id, kind, why string) {
	o.mu.Lock()
	gate := o.gates[id]
	job := o.coders[id]
	o.mu.Unlock()
	if gate != nil {
		gate.stop(why)
	}
	if job != nil {
		job.stop(why)
		return
	}
	n, ok := o.runOf(id)
	if !ok {
		return
	}
	item, err := o.change(n, func(item *agencyItem) error {
		if item.Run == nil || item.Run.ID != id || item.Run.Stop != "" {
			return errors.New("it was stopped already")
		}
		item.Run.Stop, item.Run.Error = kind, why
		return nil
	})
	if err != nil {
		return
	}
	if out, err := chatHi(context.Background(), agenciesDir(), "box", "stop", item.Run.Box); err != nil {
		o.hub.logf("%s: stopping a run: %s", o.name, chatLastLines(out, 1, err))
	}
	o.hub.poke()
}

// runDown notes that a run ended since its model isn't there, so that it
// isn't counted against the item.
func (o *agencyOne) runDown(id string) {
	if n, ok := o.runOf(id); ok {
		o.change(n, func(item *agencyItem) error {
			if item.Run != nil && item.Run.ID == id {
				item.Run.Down = true
			}
			return nil
		})
	}
}

// spend notes a call, on the agency and on its item.
func (o *agencyOne) spend(used agencyUsed) {
	used.At = time.Now().UTC()
	o.mu.Lock()
	defer o.mu.Unlock()
	if err := o.money.add(used); err != nil {
		o.hub.logf("%s: noting what a call cost: %v", o.name, err)
	}
	if limits := o.config.Limits.full(); o.money.sum >= 0.8*limits.MonthUSD {
		o.tell("80% "+o.money.month, fmt.Sprintf("this agency has used %s of its %s for this month. At the limit its work waits.", formatDollars(o.money.sum), formatDollars(limits.MonthUSD)))
	}
	if o.items[used.Item] == nil {
		return
	}
	if _, err := o.changeLocked(used.Item, func(item *agencyItem) error {
		item.USD += used.USD
		for _, run := range item.runs() {
			if run.ID == used.Run {
				run.USD += used.USD
				run.Calls++
				run.In, run.Cached, run.Out = run.In+used.In, run.Cached+used.Cached, run.Out+used.Out
			}
		}
		return nil
	}); err != nil {
		o.hub.logf("%s: item %d: %v", o.name, used.Item, err)
	}
}

// runs are all runs of an item, the one that works too.
func (i *agencyItem) runs() []*agencyRun {
	list := []*agencyRun{}
	for at := range i.Runs {
		list = append(list, &i.Runs[at])
	}
	if i.Run != nil {
		list = append(list, i.Run)
	}
	return list
}

// watch sees which runs have ended.
func (o *agencyOne) watch(ctx context.Context, now time.Time) {
	o.mu.Lock()
	type one struct {
		n   int
		run agencyRun
	}
	var all []one
	limits := o.config.Limits.full()
	for n, item := range o.items {
		if item.Run != nil && !o.busy[item.Run.ID] {
			all = append(all, one{n, *item.Run})
		}
	}
	o.mu.Unlock()
	for _, at := range all {
		late := now.Sub(at.run.Began) > time.Duration(limits.RunMinutes)*time.Minute+5*time.Minute ||
			at.run.Outcome != nil && now.Sub(at.run.Ended) > agencyFinishTime
		if chatCoderRuns(at.run.Box) {
			if late && at.run.Stop == "" {
				o.hub.jobs.Go(func() { o.stopRun(at.run.ID, agencyStopRun, "it took longer than it may") })
			}
			continue
		}
		// Seen twice, so that podman that doesn't answer once is no end.
		o.mu.Lock()
		o.gone[at.run.ID]++
		over := o.gone[at.run.ID] >= 2
		if over {
			delete(o.gone, at.run.ID)
			o.busy[at.run.ID] = true
		}
		o.mu.Unlock()
		if over {
			o.finish(ctx, at.n, at.run.ID)
		}
	}
}

// finish moves an item on after its run.
func (o *agencyOne) finish(ctx context.Context, n int, id string) {
	now := time.Now()
	o.mu.Lock()
	gate := o.gates[id]
	delete(o.gates, id)
	o.mu.Unlock()
	if gate != nil {
		gate.close()
	}
	item, ok := o.get(n)
	if !ok || item.Run == nil || item.Run.ID != id {
		return
	}
	agencyKeepTalk(item.Run.Box, agencyBefore(o.name, n, item.Run.Role))
	said, _ := boxedResult(boxMeta{Name: item.Run.Box}, "last.txt")
	o.endCoders(id)
	_, err := o.change(n, func(item *agencyItem) error {
		run := *item.Run
		if run.Ended.IsZero() {
			run.Ended = now.UTC()
		}
		item.Run = nil
		if run.Marked {
			item.mark(run.Role + " works with words from outside")
		}
		if run.Outcome != nil {
			run.Error = ""
			item.Runs = append(item.Runs, run)
			children, err := item.ended(o.config, *run.Outcome, run, now)
			for i := range children {
				children[i].Born = fmt.Sprintf("%s-%d", run.ID, i)
			}
			item.Next = append(item.Next, children...)
			return err
		}
		switch {
		case run.Calls == 0 && run.Error == "" && run.Stop == "" && run.Began.Before(o.hub.began):
			// hi itself was replaced while the box was being started.
			run.Down, run.Error = true, "hi was started anew before it began"
			item.say(now, "hi", "starts the run again", run.Error)
		case run.Stop == agencyStopPause || run.Stop == agencyStopMoney || run.Down:
			// It goes on later, from where it was.
			item.say(now, "hi", "stopped the run", firstNonEmpty(run.Error, "its model doesn't answer"))
		case run.Stop == agencyStopRun || run.Stop == agencyStopItem:
			item.Runs = append(item.Runs, run)
			item.say(now, "hi", "stopped the run", run.Error)
			item.toPerson(agencyNeed{Kind: agencyNeedStuck, Role: run.Role, Who: o.config.Owners, Text: "hi stopped here: " + run.Error + ". Say yes for as much again, or close it."}, now)
			return nil
		default:
			run.Error = firstNonEmpty(run.Error, agencyNoEnd)
			if run.Calls == 0 && run.Error == agencyNoEnd {
				run.Error = "it stopped before it began: " + firstNonEmpty(clipRunes(strings.TrimSpace(string(said)), 300), "no reason was given")
			}
			item.say(now, "hi", "the run failed", run.Error)
		}
		item.Runs = append(item.Runs, run)
		if tries := item.failed(); tries >= 2 {
			item.toPerson(agencyNeed{Kind: agencyNeedStuck, Role: run.Role, Who: o.config.Owners, Text: fmt.Sprintf("This failed %d times: %s", tries, run.Error)}, now)
		} else if item.Holder == nil || item.Holder.Kind != agencyHeldByRole {
			item.give(run.Role)
		}
		return nil
	})
	if err != nil {
		// Never leave an item with a run that isn't there.
		o.hub.logf("%s: item %d: %v", o.name, n, err)
		o.change(n, func(item *agencyItem) error {
			run := *item.Run
			item.Run = nil
			item.Runs = append(item.Runs, run)
			item.toPerson(agencyNeed{Kind: agencyNeedStuck, Role: run.Role, Who: o.config.Owners, Text: "hi couldn't go on with this: " + err.Error()}, now)
			return nil
		})
	}
	o.makeNext(n)
	chatHi(ctx, agenciesDir(), "box", "rm", "--force", item.Run.Box)
	appRemoveAll(o.runPath(id))
	if after, _ := o.get(n); after.Case != "" && after.Closed == agencyItemDone {
		o.hub.jobs.Go(func() { o.judge(n) })
	}
	o.mu.Lock()
	delete(o.busy, id)
	o.mu.Unlock()
	o.hub.poke()
}

// makeNext makes the items that come of one, each once.
func (o *agencyOne) makeNext(n int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	item := o.items[n]
	if item == nil || len(item.Next) == 0 {
		return
	}
	for _, child := range item.Next {
		made := false
		for _, other := range o.items {
			made = made || other.Born == child.Born
		}
		if made {
			continue
		}
		if _, err := o.addLocked(child); err != nil {
			o.hub.logf("%s: the item after %d: %v", o.name, n, err)
			return // the next start tries again
		}
	}
	if _, err := o.changeLocked(n, func(item *agencyItem) error { item.Next = nil; return nil }); err != nil {
		o.hub.logf("%s: item %d: %v", o.name, n, err)
	}
}

// failed is how many runs failed one after the other, up to now.
func (i agencyItem) failed() (n int) {
	for _, run := range slices.Backward(i.Runs) {
		if run.Outcome != nil || run.Error == "" {
			return n
		}
		if run.Stop == "" && !run.Down {
			n++
		}
	}
	return n
}

// agencyKeepTalk takes a role's conversation out of its box, so that the next
// run on the same item goes on with it. Nothing else of Hermes' folder
// comes along: what it wrote there for itself isn't an instruction.
func agencyKeepTalk(box, to string) {
	home := boxStateFile(box, "home")
	kept := false
	for _, name := range []string{"state.db", "state.db-wal"} {
		from := filepath.Join(home, ".hermes", name)
		if !boxedExists(home, from) {
			continue
		}
		if !kept {
			os.RemoveAll(to)
			if os.MkdirAll(to, 0o700) != nil {
				return
			}
		}
		if err := boxedCopyOut(home, from, filepath.Join(to, name), 256<<20); err != nil {
			os.RemoveAll(to) // half a conversation is none
			return
		}
		kept = true
	}
}

// pause stops an agency's runs; their items stay with their roles.
func (o *agencyOne) pauseRuns(why string, which func(agencyItem) bool) {
	o.mu.Lock()
	ids := []string{}
	for _, item := range o.items {
		if item.Run != nil && item.Run.Outcome == nil && which(*item) {
			ids = append(ids, item.Run.ID)
		}
	}
	o.mu.Unlock()
	for _, id := range ids {
		o.stopRun(id, agencyStopPause, why)
	}
}

// end closes an agency: nothing of it runs or waits any more. What it made
// stays.
func (o *agencyOne) end(by, why string) error {
	if err := o.save(by, "End: "+why, func(c *agencyConfig) error {
		c.State, c.Why, c.Ended = agencyEnded, why, time.Now().UTC()
		return nil
	}); err != nil {
		return err
	}
	o.pauseRuns("the agency has ended", func(agencyItem) bool { return true })
	o.mu.Lock()
	open := []int{}
	for n, item := range o.items {
		if item.Holder != nil {
			open = append(open, n)
		}
	}
	o.mu.Unlock()
	for _, n := range open {
		if err := o.drop(n, by, "the agency has ended"); err != nil {
			o.hub.logf("%s: item %d: %v", o.name, n, err)
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.tell("ended", "this agency has ended: "+why+". What it made is on its page.")
	return nil
}

// drop closes an item that nobody goes on with.
func (o *agencyOne) drop(n int, by, why string) error {
	item, ok := o.get(n)
	if !ok {
		return fmt.Errorf("there is no work item %d", n)
	}
	if item.Run != nil {
		o.stopRun(item.Run.ID, agencyStopPause, "a person closed this")
	}
	now := time.Now()
	for _, need := range item.Needs {
		if need.Open && need.Act != "" {
			o.acts.move(need.Act, agencyActWaits, agencyActNo, func(act *agencyAct) { act.By, act.Result = by, why })
		}
	}
	_, err := o.change(n, func(item *agencyItem) error {
		if item.Holder == nil {
			return errors.New("it is closed already")
		}
		if item.Run != nil {
			run := *item.Run
			run.Ended = now.UTC()
			item.Runs, item.Run = append(item.Runs, run), nil
			o.hub.jobs.Go(func() { o.clear(run) })
		}
		for i := range item.Needs {
			if item.Needs[i].Open {
				item.Needs[i].Open, item.Needs[i].Answer, item.Needs[i].By, item.Needs[i].Answered = false, why, by, now.UTC()
			}
		}
		item.say(now, by, "closed it", why)
		item.close(now, agencyItemDropped)
		return nil
	})
	return err
}

// clear takes away what a run left that nobody waits for.
func (o *agencyOne) clear(run agencyRun) {
	o.mu.Lock()
	gate := o.gates[run.ID]
	delete(o.gates, run.ID)
	o.mu.Unlock()
	if gate != nil {
		gate.close()
	}
	o.endCoders(run.ID)
	chatHi(context.Background(), agenciesDir(), "box", "rm", "--force", run.Box)
	appRemoveAll(o.runPath(run.ID))
}

// save changes the organisation, for a person. It is checked before it is
// written, and kept in its history.
func (o *agencyOne) save(by, what string, edit func(*agencyConfig) error) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	next := agencyConfig{}
	data, _ := json.Marshal(o.config)
	json.Unmarshal(data, &next)
	if err := edit(&next); err != nil {
		return err
	}
	if err := next.check(); err != nil {
		return err
	}
	if err := writeJSONFile(agencyConfigPath(o.name), next, 0o600); err != nil {
		return err
	}
	o.config = next
	o.money.zone = next.zone()
	if err := agencyKeep(o.name, by, what); err != nil {
		o.hub.logf("%s: keeping its history: %v", o.name, err)
	}
	o.hub.poke()
	return nil
}
