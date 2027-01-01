package cli

// The agencies' page and what it asks: who sees what, and who may change
// what. The commands on this machine ask the same.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	hi "github.com/hi5sh/hi"
)

// agencyPagePolicy is what the page may do: its own scripts and styles, and
// nothing of another address.
const agencyPagePolicy = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

const agencyShownClosed = 60 // closed items on the page

func (s *agencyServer) pageRoutes() {
	page := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Security-Policy", agencyPagePolicy)
		w.Header().Set("X-Frame-Options", "DENY")
		w.Write([]byte(strings.ReplaceAll(string(hi.AgencyPageHTML), "{{version}}", url.QueryEscape(version))))
	}
	s.mux.HandleFunc("GET /{$}", page)
	s.mux.HandleFunc("GET /{name}", page)
	asset := func(name, kind string, data []byte) {
		s.mux.HandleFunc("GET /assets/"+name, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", kind)
			w.Header().Set("Cache-Control", appAssetCache(kind))
			w.Write(data)
		})
	}
	asset("dev.css", "text/css; charset=utf-8", hi.AppDevPageStyle)
	asset("agency.css", "text/css; charset=utf-8", hi.AgencyPageStyle)
	asset("agency.js", "text/javascript; charset=utf-8", hi.AgencyPageScript)
	asset("theme.js", "text/javascript; charset=utf-8", hi.AppThemeScript)
	asset("geist.woff2", "font/woff2", hi.AppFontSans)
	asset("geist-mono.woff2", "font/woff2", hi.AppFontMono)
}

// ---------------------------------------------------------------------------
// what is asked

type agencyHandler func(w http.ResponseWriter, r *http.Request, who agencyPerson)

func (s *agencyServer) signedIn(handle agencyHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.fromHere(r) {
			replyError(w, http.StatusForbidden, errAgencyNotPage)
			return
		}
		who, ok := s.asker(r)
		if !ok {
			replyJSON(w, http.StatusUnauthorized, map[string]any{"error": "sign in first", "signin": true})
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		handle(w, r, who)
	}
}

type agencyOneHandler func(w http.ResponseWriter, r *http.Request, who agencyPerson, o *agencyOne)

// of is a question about one agency, for somebody of it. To anyone else the
// agency isn't there.
func (s *agencyServer) of(handle agencyOneHandler) http.HandlerFunc {
	return s.signedIn(func(w http.ResponseWriter, r *http.Request, who agencyPerson) {
		o, err := s.hub.get(r.PathValue("name"))
		if err != nil || o.now().part(who) == "" {
			replyError(w, http.StatusNotFound, errors.New("there is no such agency"))
			return
		}
		handle(w, r, who, o)
	})
}

func (s *agencyServer) apiRoutes() {
	s.mux.HandleFunc("GET /api/home", s.signedIn(s.home))
	s.mux.HandleFunc("POST /api/new", s.signedIn(s.create))
	s.mux.HandleFunc("POST /api/settings", s.signedIn(s.settings))
	s.mux.HandleFunc("GET /api/a/{name}", s.of(func(w http.ResponseWriter, r *http.Request, who agencyPerson, o *agencyOne) {
		replyJSON(w, http.StatusOK, o.view(who))
	}))
	s.mux.HandleFunc("GET /api/a/{name}/item/{n}", s.of(s.item))
	s.mux.HandleFunc("GET /api/a/{name}/file/{n}/{file}", s.of(s.file))
	s.mux.HandleFunc("GET /api/a/{name}/role/{role}", s.of(func(w http.ResponseWriter, r *http.Request, _ agencyPerson, o *agencyOne) {
		role, ok := o.now().role(r.PathValue("role"))
		if !ok {
			replyError(w, http.StatusNotFound, errors.New("there is no such role"))
			return
		}
		cases := slices.DeleteFunc(agencyCases(o.name), func(c agencyCase) bool { return c.Role != role.Name })
		replyJSON(w, http.StatusOK, map[string]any{"role": role, "instructions": agencyRoleText(o.name, role.Name),
			"procedures": nonNil(agencyProcedures(o.name, role.Name)), "cases": cases})
	}))
	s.mux.HandleFunc("GET /api/a/{name}/money", s.of(s.money))
	s.mux.HandleFunc("GET /api/a/{name}/costs", s.of(func(w http.ResponseWriter, r *http.Request, _ agencyPerson, o *agencyOne) {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		roles := o.now().Roles
		o.mu.Lock()
		if plan := o.build.Plan; plan != nil {
			roles = nil
			for _, role := range plan.Roles {
				roles = append(roles, role.agencyRole)
			}
		}
		o.mu.Unlock()
		replyJSON(w, http.StatusOK, map[string]any{"roles": o.estimate(ctx, roles), "models": agencyModels(ctx)})
	}))
	s.mux.HandleFunc("GET /api/a/{name}/history", s.of(func(w http.ResponseWriter, r *http.Request, _ agencyPerson, o *agencyOne) {
		replyJSON(w, http.StatusOK, map[string]any{"history": agencyHistory(r.Context(), o.name)})
	}))
	s.mux.HandleFunc("GET /api/a/{name}/memory", s.of(func(w http.ResponseWriter, r *http.Request, who agencyPerson, o *agencyOne) {
		query := strings.TrimSpace(r.URL.Query().Get("q"))
		role, _ := o.now().role(r.URL.Query().Get("role"))
		if o.now().part(who) == agencyViewer || query == "" {
			replyError(w, http.StatusBadRequest, errors.New("write what to look for"))
			return
		}
		found := map[string][]string{}
		for _, bank := range agencyBanks(o.name, role, true) {
			texts, err := s.hub.memory.recall(r.Context(), bank, clipRunes(query, 500))
			if err != nil {
				replyError(w, http.StatusBadGateway, err)
				return
			}
			found[bank[strings.LastIndex(bank, "-")+1:]] = texts
		}
		replyJSON(w, http.StatusOK, found)
	}))
	s.mux.HandleFunc("POST /api/a/{name}", s.of(s.do))
}

// agencyCard is one agency on the first page.
type agencyCard struct {
	Name    string  `json:"name"`
	Title   string  `json:"title"`
	About   string  `json:"about,omitempty"`
	State   string  `json:"state"`
	Why     string  `json:"why,omitempty"`
	By      string  `json:"by,omitempty"` // its last day
	Roles   int     `json:"roles"`
	Running int     `json:"running"`
	Needs   int     `json:"needs"`
	USD     float64 `json:"usd"`
	Most    float64 `json:"most"`
}

func (s *agencyServer) home(w http.ResponseWriter, r *http.Request, who agencyPerson) {
	settings, _ := loadAgencySettings()
	cards, sum := []agencyCard{}, 0.0
	for _, o := range s.hub.list() {
		c := o.now()
		month := o.thisMonth(time.Now())
		sum += month
		if c.part(who) == "" {
			continue
		}
		needs := 0
		for _, need := range o.needs(who) {
			if need.Mine {
				needs++
			}
		}
		cards = append(cards, agencyCard{c.Name, c.label(), c.About, c.State, c.Why, c.Goal.By, len(c.Roles), o.running(), needs, month, c.Limits.full().MonthUSD})
	}
	answer := map[string]any{"me": who, "agencies": cards, "version": version, "paused": settings.Paused}
	if who.Admin {
		answer["settings"] = map[string]any{"most": settings.Most, "month_usd": settings.MonthUSD, "builder": firstNonEmpty(settings.Builder, agencyBuilderModel), "usd": sum}
	}
	replyJSON(w, http.StatusOK, answer)
}

func (s *agencyServer) settings(w http.ResponseWriter, r *http.Request, who agencyPerson) {
	var ask struct {
		Paused   *bool    `json:"paused"`
		Most     *float64 `json:"most"`
		MonthUSD *float64 `json:"month_usd"`
		Builder  *string  `json:"builder"`
	}
	if !chatRead(w, r, 8<<10, &ask) {
		return
	}
	if !who.Admin {
		replyError(w, http.StatusForbidden, errors.New("only the server's admins set this"))
		return
	}
	_, err := changeAgencySettings(func(settings *agencySettings) error {
		if ask.Paused != nil {
			settings.Paused = *ask.Paused
		}
		if ask.Most != nil {
			settings.Most = *ask.Most
		}
		if ask.MonthUSD != nil {
			settings.MonthUSD = *ask.MonthUSD
		}
		if ask.Builder != nil {
			settings.Builder = strings.TrimSpace(*ask.Builder)
		}
		return settings.check()
	})
	if err == nil && ask.Paused != nil && *ask.Paused {
		for _, o := range s.hub.list() {
			o.pauseRuns("an admin paused all agencies", func(agencyItem) bool { return true })
		}
	}
	s.hub.poke()
	agencyReply(w, err)
}

func (s agencySettings) check() error {
	if s.Most < 0 || s.MonthUSD < 0 || s.Most > 1e6 || s.MonthUSD > 1e6 {
		return errors.New("an amount is dollars, 0 or more")
	}
	if s.Builder != "" && !agentModelName.MatchString(s.Builder) {
		return fmt.Errorf("%q isn't a model", s.Builder)
	}
	return nil
}

func agencyReply(w http.ResponseWriter, err error) {
	if err != nil {
		replyError(w, http.StatusBadRequest, err)
		return
	}
	replyJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *agencyServer) create(w http.ResponseWriter, r *http.Request, who agencyPerson) {
	var ask struct {
		Name  string `json:"name"`
		Title string `json:"title"`
		About string `json:"about"`
		Zone  string `json:"zone"`
		Owner string `json:"owner"`
	}
	if !chatRead(w, r, 64<<10, &ask) {
		return
	}
	if !who.Admin {
		replyError(w, http.StatusForbidden, errors.New("only the server's admins make an agency"))
		return
	}
	c := agencyConfig{Name: strings.TrimSpace(ask.Name), Title: strings.TrimSpace(ask.Title), State: agencyDraft, Zone: ask.Zone, Made: time.Now().UTC(), By: who.label(), Roles: []agencyRole{}}
	if owner := firstNonEmpty(strings.TrimSpace(ask.Owner), who.Email, who.Slack); owner != "" {
		c.Owners = []string{owner}
	}
	err := c.check()
	if err == nil && slices.Contains([]string{"assets", "api", "email"}, c.Name) {
		err = errors.New("the page needs this name itself: pick another")
	}
	if err == nil && fileExists(agencyDir(c.Name)) {
		err = fmt.Errorf("there is an agency named %s already", c.Name)
	}
	if err == nil {
		err = os.MkdirAll(agencyDir(c.Name), 0o700)
	}
	if err == nil {
		err = writeJSONFile(agencyConfigPath(c.Name), c, 0o600)
	}
	if err != nil {
		agencyReply(w, err)
		return
	}
	if err := agencyKeep(c.Name, who.label(), "A new agency"); err != nil {
		s.hub.logf("%s: keeping its history: %v", c.Name, err)
	}
	o, err := s.hub.get(c.Name)
	if about := strings.TrimSpace(ask.About); err == nil && about != "" {
		err = o.say(who.label(), about)
	}
	agencyReply(w, err)
}

// ---------------------------------------------------------------------------
// one agency

type agencyRoleView struct {
	agencyRole
	Label   string   `json:"label"`
	Now     string   `json:"now"` // works, waits, paused, down, or idle
	NowText string   `json:"now_text,omitempty"`
	Wakes   []string `json:"wake_words"`
	Next    string   `json:"next,omitempty"` // when it wakes next
	Items   int      `json:"items"`
	USD     float64  `json:"usd"` // this month
	Outside bool     `json:"outside,omitempty"`
	Own     bool     `json:"own,omitempty"`
}

type agencyItemView struct {
	N         int           `json:"n"`
	At        time.Time     `json:"at"`
	Title     string        `json:"title"`
	From      string        `json:"from"`
	Stands    string        `json:"stands"`
	Holder    *agencyHolder `json:"holder,omitempty"`
	Closed    string        `json:"closed,omitempty"`
	Ended     time.Time     `json:"ended,omitzero"`
	Changed   time.Time     `json:"changed,omitzero"`
	Marked    bool          `json:"marked,omitempty"`
	Rehearsal string        `json:"rehearsal,omitempty"`
	Case      string        `json:"case,omitempty"`
	Judged    *agencyJudged `json:"judged,omitempty"`
	Working   string        `json:"working,omitempty"` // the role
	Began     time.Time     `json:"began,omitzero"`
	Calls     int           `json:"calls,omitempty"`
	USD       float64       `json:"usd"`
	Files     int           `json:"files,omitempty"`
}

func (i agencyItem) view() agencyItemView {
	v := agencyItemView{N: i.N, At: i.At, Title: i.Title, From: i.From, Stands: i.stands(), Holder: i.Holder, Closed: i.Closed, Ended: i.Ended, Changed: i.Changed,
		Marked: i.Marked, Rehearsal: i.Rehearsal, Case: i.Case, Judged: i.Judged, USD: i.USD, Files: len(i.Files)}
	if i.Run != nil {
		v.Working, v.Began, v.Calls = i.Run.Role, i.Run.Began, i.Run.Calls
	}
	return v
}

// agencyNeedView is what waits for a person, with all that they need to
// decide.
type agencyNeedView struct {
	agencyNeed
	Item   int        `json:"item"`
	Title  string     `json:"title"`
	Marked bool       `json:"marked,omitempty"`
	Action *agencyAct `json:"action,omitempty"`
	Label  string     `json:"label,omitempty"`
	// Before is the text that a proposal takes the place of.
	Before string `json:"before,omitempty"`
	// Mine says that this person can answer it.
	Mine      bool   `json:"mine"`
	Rehearsal string `json:"rehearsal,omitempty"`
}

func (o *agencyOne) needs(who agencyPerson) []agencyNeedView {
	c := o.now()
	part := c.part(who)
	list := []agencyNeedView{}
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, n := range slices.Sorted(maps.Keys(o.items)) {
		item := o.items[n]
		if item.Holder == nil || item.Run != nil && item.Run.Outcome == nil {
			continue // a run may still ask for more
		}
		for _, need := range item.Needs {
			if !need.Open {
				continue
			}
			v := agencyNeedView{agencyNeed: need, Item: n, Title: item.Title, Marked: item.Marked, Rehearsal: item.Rehearsal}
			if act, ok := o.acts.get(need.Act); ok && need.Act != "" {
				v.Action, v.Label = &act, agencyActLabel(c, act)
			}
			if change := need.Change; change != nil {
				switch change.Kind {
				case "instructions":
					v.Before = agencyRoleText(o.name, change.Role)
				case "procedure":
					for _, p := range agencyProcedures(o.name, change.Role) {
						if p.Name == change.Name {
							v.Before = p.Text
						}
					}
				}
			}
			v.Mine = (part == agencyOwner || part == agencyMember && need.Kind != agencyNeedProposal) &&
				(len(need.Who) == 0 || who.in(need.Who) || who.Admin && need.Kind != agencyNeedAct) && !slices.Contains(need.Yes, who.key())
			list = append(list, v)
		}
	}
	return list
}

type agencyRuleView struct {
	agencyRule
	UsedDay   float64 `json:"used_day"`
	UsedWeek  float64 `json:"used_week"`
	UsedMonth float64 `json:"used_month"`
}

func (o *agencyOne) view(who agencyPerson) map[string]any {
	c := o.now()
	now := time.Now()
	settings, _ := loadAgencySettings()
	acts := o.acts.all()
	needs := o.needs(who)
	month := o.thisMonth(now)

	o.mu.Lock()
	defer o.mu.Unlock()
	perRole := map[string]float64{}
	for key, usd := range o.money.days {
		role, _, _ := strings.Cut(key, " ")
		perRole[role] += usd
	}
	items, closed := []agencyItemView{}, 0
	working, waiting := map[string]int{}, map[string]int{}
	for _, n := range slices.Backward(slices.Sorted(maps.Keys(o.items))) {
		item := o.items[n]
		switch {
		case item.Holder == nil:
			if closed++; closed > agencyShownClosed {
				continue
			}
		case item.Run != nil:
			working[item.Run.Role]++
		case item.Holder.Kind == agencyHeldByPerson:
			waiting[item.Holder.Role]++
		}
		items = append(items, item.view())
	}
	roles := []agencyRoleView{}
	for _, role := range c.Roles {
		v := agencyRoleView{agencyRole: role, Label: role.label(), Now: "idle", USD: perRole[role.Name], Items: working[role.Name] + waiting[role.Name], Outside: c.outside(role), Wakes: []string{}}
		_, _, v.Own = serverEndpointModelRef(loadServerModels(), role.Model)
		var next time.Time
		for _, wake := range role.Wakes {
			v.Wakes = append(v.Wakes, wake.words()+": "+wake.Title)
			if at := wake.next(now, c.zone()); !at.IsZero() && (next.IsZero() || at.Before(next)) {
				next = at
			}
		}
		down := agencyEndpointDown(role, now)
		switch {
		case role.Paused:
			v.Now = "paused"
		case working[role.Name] > 0:
			v.Now = "works"
		case down != "":
			v.Now, v.NowText = "down", down
		case waiting[role.Name] > 0:
			v.Now = "waits"
		}
		if c.State == agencyRunning && !role.Paused && !next.IsZero() {
			v.Next = next.In(c.zone()).Format("2 Jan 15:04")
		}
		roles = append(roles, v)
	}
	rules := []agencyRuleView{}
	for _, rule := range c.Rules {
		kind := rule.What
		if action, ok := c.action(rule.What); ok {
			kind = action.Kind
		}
		v := agencyRuleView{agencyRule: rule}
		v.UsedDay, v.UsedWeek, v.UsedMonth = agencyUse(rule.ID, kind, acts, now.In(c.zone()))
		rules = append(rules, v)
	}
	type suggested struct {
		Role   string `json:"role"`
		Action string `json:"action"`
		Label  string `json:"label"`
	}
	earned := []suggested{}
	for _, one := range agencyEarned(c, acts) {
		if slices.ContainsFunc(c.Rules, func(r agencyRule) bool { return r.Role == one.Role && r.What == one.Action }) {
			continue
		}
		role, _ := c.role(one.Role)
		action, _ := c.action(one.Action)
		earned = append(earned, suggested{one.Role, one.Action, role.label() + ": " + action.Label})
	}
	// Each action that there is here, for the rules and the roles.
	actions := slices.Clone(agencyActions)
	for _, app := range c.Apps {
		for _, what := range []string{"read", "task"} {
			if action, ok := c.action("app." + app.Name + "." + what); ok {
				actions = append(actions, action)
			}
		}
	}
	recent := slices.Clone(acts[max(0, len(acts)-40):])
	slices.Reverse(recent)
	build := map[string]any{"says": nonNil(o.build.Says), "busy": !o.build.Busy.IsZero(), "step": o.build.Step, "error": o.build.Error, "plan": o.build.Plan}
	trouble := o.trouble
	plan := o.build.Plan
	// diff reads the organisation by itself.
	o.mu.Unlock()
	if plan != nil {
		build["diff"] = o.diff(*plan)
	}
	cases := len(agencyCases(o.name))
	o.mu.Lock()
	return map[string]any{
		"me": who, "part": c.part(who), "config": c, "limits": c.Limits.full(), "label": c.label(), "roles": roles, "items": items, "needs": needs, "rules": rules,
		"earned": earned, "actions": actions, "kinds": agencyKindWords, "acts": recent, "usd": month, "paused": settings.Paused, "most": settings.Most,
		"build": build, "trouble": trouble, "cases": cases, "version": version, "now": now, "apps": agencyAppsFor(who),
	}
}

// agencyAppsFor are the server's apps, for those who may choose among them.
func agencyAppsFor(who agencyPerson) []string {
	if !who.Admin {
		return []string{}
	}
	return nonNil(adminAppNames())
}

func (s *agencyServer) item(w http.ResponseWriter, r *http.Request, who agencyPerson, o *agencyOne) {
	n, _ := strconv.Atoi(r.PathValue("n"))
	item, ok := o.get(n)
	if !ok {
		replyError(w, http.StatusNotFound, errors.New("there is no such item"))
		return
	}
	acts := slices.DeleteFunc(slices.Clone(o.acts.all()), func(a agencyAct) bool { return a.Item != n })
	type act struct {
		agencyAct
		Label string `json:"label"`
		Words string `json:"words"`
	}
	list := []act{}
	for _, one := range acts {
		list = append(list, act{one, agencyActLabel(o.now(), one), agencyActWords(one)})
	}
	children := []agencyItemView{}
	o.mu.Lock()
	for _, other := range o.items {
		if other.Parent == n {
			children = append(children, other.view())
		}
	}
	o.mu.Unlock()
	slices.SortFunc(children, func(a, b agencyItemView) int { return a.N - b.N })
	answer := map[string]any{"item": item, "stands": item.stands(), "acts": list, "children": children, "most": item.most(o.now().Limits)}
	if item.Case != "" {
		for _, one := range agencyCases(o.name) {
			if one.ID == item.Case {
				answer["case"] = one
			}
		}
	}
	replyJSON(w, http.StatusOK, answer)
}

// file gives a file of an item, to keep and never to show as a page: a role
// wrote it, and maybe with a stranger's words.
func (s *agencyServer) file(w http.ResponseWriter, r *http.Request, _ agencyPerson, o *agencyOne) {
	n, _ := strconv.Atoi(r.PathValue("n"))
	item, ok := o.get(n)
	name := r.PathValue("file")
	if !ok || !slices.Contains(item.Files, name) {
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(filepath.Join(agencyItemFiles(o.name, n), filepath.Base(name)))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	http.ServeContent(w, r, "", info.ModTime(), file)
}

var agencyMonth = regexp.MustCompile(`^20[0-9]{2}-[01][0-9]$`)

func (s *agencyServer) money(w http.ResponseWriter, r *http.Request, _ agencyPerson, o *agencyOne) {
	zone := o.now().zone()
	month := firstNonEmpty(r.URL.Query().Get("month"), time.Now().In(zone).Format("2006-01"))
	if !agencyMonth.MatchString(month) {
		replyError(w, http.StatusBadRequest, errors.New("a month is as 2027-02"))
		return
	}
	dir := filepath.Join(agencyDir(o.name), "spend")
	list := readAgencyMoney(dir, month)
	by := func(name func(agencyUsed) string) []agencyMoneyRow { return agencyMoneyRows(list, name) }
	months := []string{}
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	for _, file := range files {
		months = append(months, strings.TrimSuffix(filepath.Base(file), ".jsonl"))
	}
	days := map[string]float64{}
	sum := 0.0
	for _, used := range list {
		days[used.At.In(zone).Format("2006-01-02")] += used.USD
		sum += used.USD
	}
	replyJSON(w, http.StatusOK, map[string]any{"month": month, "months": months, "usd": sum, "days": days,
		"roles":  by(func(u agencyUsed) string { return firstNonEmpty(u.Role, u.For) }),
		"models": by(func(u agencyUsed) string { return firstNonEmpty(u.Model, u.For) }),
		"uses":   by(func(u agencyUsed) string { return u.For })})
}

type agencyPast struct {
	At   string `json:"at"`
	By   string `json:"by"`
	What string `json:"what"`
}

func agencyHistory(ctx context.Context, name string) []agencyPast {
	list := []agencyPast{}
	out, _ := exec.CommandContext(ctx, "git", "-C", agencyDir(name), "log", "-100", "--format=%aI%x09%an%x09%s").Output()
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if parts := strings.SplitN(line, "\t", 3); len(parts) == 3 {
			list = append(list, agencyPast{parts[0], parts[1], parts[2]})
		}
	}
	return list
}

// ---------------------------------------------------------------------------
// what is done

// agencyDoing is a press on the page, or a command.
type agencyDoing struct {
	Do    string       `json:"do"`
	Why   string       `json:"why,omitempty"`
	Item  int          `json:"item,omitempty"`
	Role  string       `json:"role,omitempty"`
	Title string       `json:"title,omitempty"`
	Text  string       `json:"text,omitempty"`
	ID    string       `json:"id,omitempty"`
	Yes   bool         `json:"yes,omitempty"`
	Name  string       `json:"name,omitempty"`
	A     agencyAnswer `json:"answer,omitzero"`
	Rule  agencyRule   `json:"rule,omitzero"`
	// Set is what changes of the organisation.
	Set *agencyChangeSet `json:"set,omitempty"`
}

// agencyChangeSet is a part of the organisation that an owner changes by hand.
type agencyChangeSet struct {
	Title    *string       `json:"title"`
	About    *string       `json:"about"`
	Goal     *agencyGoal   `json:"goal"`
	Zone     *string       `json:"zone"`
	Owners   *[]string     `json:"owners"`
	Members  *[]string     `json:"members"`
	Viewers  *[]string     `json:"viewers"`
	Channel  *string       `json:"channel"`
	OwnOnly  *bool         `json:"own_models_only"`
	Limits   *agencyLimits `json:"limits"`
	RoleInfo *agencyRole   `json:"role"`
}

var (
	agencySlackChannel = regexp.MustCompile(`^[CG][A-Z0-9]{6,20}$`)
	agencySlackPerson  = regexp.MustCompile(`^[UW][A-Z0-9]{6,20}$`)
)

func (s *agencyServer) do(w http.ResponseWriter, r *http.Request, who agencyPerson, o *agencyOne) {
	var ask agencyDoing
	if !chatRead(w, r, 1<<20, &ask) {
		return
	}
	c := o.now()
	part, by := c.part(who), who.label()
	members := []string{"tell", "answer", "note", "pause", "drop", "rehearse", "case"}
	if part == agencyViewer || part != agencyOwner && !slices.Contains(members, ask.Do) {
		replyError(w, http.StatusForbidden, errors.New("only an owner of this agency does this"))
		return
	}
	// A yes is given where the whole text is seen: on the page.
	if r.Context().Value(agencyLocal{}) != nil && slices.Contains([]string{"answer", "rule", "looked"}, ask.Do) {
		replyError(w, http.StatusForbidden, errors.New("answers and rules are given on the page: hi agency open "+o.name))
		return
	}
	switch ask.Do {
	case "preview":
		rule := ask.Rule
		rule.ID = firstNonEmpty(rule.ID, "r-new")
		c.Rules = slices.DeleteFunc(slices.Clone(c.Rules), func(r agencyRule) bool { return r.ID == rule.ID })
		if err := c.checkRule(rule); err != nil {
			agencyReply(w, err)
			return
		}
		settings, _ := loadAgencySettings()
		replyJSON(w, http.StatusOK, agencyPreviewRule(c, rule, o.acts.all(), settings.Most, time.Now()))
		return
	case "tell", "rehearse":
		item, err := s.tell(o, by, ask)
		if err != nil {
			agencyReply(w, err)
			return
		}
		replyJSON(w, http.StatusOK, map[string]any{"ok": true, "item": item.N})
		return
	case "cases":
		n, err := o.runCases(ask.Role)
		if err != nil {
			agencyReply(w, err)
			return
		}
		replyJSON(w, http.StatusOK, map[string]any{"ok": true, "count": n})
		return
	case "remove":
		agencyReply(w, s.hub.remove(o, ask.Name))
		return
	}
	agencyReply(w, o.press(who, c, ask))
}

// tell gives a role work from a person, real or only tried.
func (s *agencyServer) tell(o *agencyOne, by string, ask agencyDoing) (agencyItem, error) {
	c := o.now()
	title := strings.TrimSpace(ask.Title)
	if title == "" {
		title, _, _ = strings.Cut(strings.TrimSpace(ask.Text), "\n")
		title = clipRunes(title, 100)
	}
	role := ask.Role
	if role == "" && len(c.Roles) == 1 {
		role = c.Roles[0].Name
	}
	if ask.Do == "rehearse" {
		return o.tryItem("t-"+randomHex(4), by, role, title, ask.Text)
	}
	if c.State != agencyRunning && c.State != agencyPaused {
		return agencyItem{}, errors.New("this agency isn't started. Try the work in a rehearsal")
	}
	if _, ok := c.role(role); !ok {
		return agencyItem{}, errors.New("say which role gets this")
	}
	if title == "" || len(ask.Text) > agencyTextMost {
		return agencyItem{}, errors.New("write what the work is, and not a whole book")
	}
	item := agencyItem{Title: title, Text: strings.TrimSpace(ask.Text), From: by}
	item.give(role)
	item, err := o.add(item)
	s.hub.poke()
	return item, err
}

func (o *agencyOne) press(who agencyPerson, c agencyConfig, ask agencyDoing) error {
	by := who.label()
	switch ask.Do {
	case "start":
		return o.begins(by)
	case "looked":
		if !o.rehearsed() {
			return errors.New("no rehearsal is done yet: try some work first")
		}
		return o.save(by, "Looked at a rehearsal", func(c *agencyConfig) error {
			c.Looked, c.LookedBy = time.Now().UTC(), by
			return nil
		})
	case "pause":
		if c.State != agencyRunning {
			return errors.New("it doesn't run now")
		}
		if err := o.save(by, "Pause", func(c *agencyConfig) error {
			c.State, c.Why = agencyPaused, strings.TrimSpace(by+" paused it. "+ask.Why)
			return nil
		}); err != nil {
			return err
		}
		o.pauseRuns("a person paused the agency", func(item agencyItem) bool { return item.Rehearsal == "" })
		return nil
	case "resume":
		if c.State != agencyPaused {
			return errors.New("it isn't paused")
		}
		return o.save(by, "Resume", func(c *agencyConfig) error { c.State, c.Why = agencyRunning, ""; return nil })
	case "end":
		if c.State == agencyEnded {
			return errors.New("it has ended already")
		}
		return o.end(by, firstNonEmpty(strings.TrimSpace(ask.Why), by+" ended it"))
	case "answer":
		return o.answer(who, ask.Item, ask.A)
	case "note":
		text := strings.TrimSpace(ask.Text)
		if text == "" || len(text) > agencyTextMost {
			return errors.New("write something")
		}
		_, err := o.change(ask.Item, func(item *agencyItem) error {
			if item.Holder == nil {
				return errors.New("this is closed. Give the role new work")
			}
			item.say(time.Now(), by, "wrote", text)
			item.News = true
			return nil
		})
		return err
	case "drop":
		return o.drop(ask.Item, by, firstNonEmpty(strings.TrimSpace(ask.Why), "not needed any more"))
	case "case":
		return o.keepCase(by, ask.Item, ask.Text)
	case "case-drop":
		return o.dropCase(by, ask.ID)
	case "role-pause":
		if _, ok := c.role(ask.Role); !ok {
			return errors.New("there is no such role")
		}
		if err := o.save(by, map[bool]string{true: "Pause ", false: "Resume "}[ask.Yes]+ask.Role, func(c *agencyConfig) error {
			for i := range c.Roles {
				if c.Roles[i].Name == ask.Role {
					c.Roles[i].Paused = ask.Yes
				}
			}
			return nil
		}); err != nil {
			return err
		}
		if ask.Yes {
			o.pauseRuns("a person paused this role", func(item agencyItem) bool { return item.Run.Role == ask.Role && item.Rehearsal == "" })
		}
		return nil
	case "instructions":
		if _, ok := c.role(ask.Role); !ok {
			return errors.New("there is no such role")
		}
		if err := writeAgencyRoleText(o.name, ask.Role, ask.Text); err != nil {
			return err
		}
		return agencyKeep(o.name, by, "Instructions of "+ask.Role)
	case "procedure":
		if _, ok := c.role(ask.Role); !ok {
			return errors.New("there is no such role")
		}
		if err := writeAgencyProcedure(o.name, ask.Role, agencyProcedure{ask.Name, ask.Text}); err != nil {
			return err
		}
		return agencyKeep(o.name, by, "Procedure "+ask.Name+" of "+ask.Role)
	case "rule":
		rule := ask.Rule
		rule.By, rule.At = by, time.Now().UTC()
		return o.save(by, "A rule for approvals", func(c *agencyConfig) error {
			i := slices.IndexFunc(c.Rules, func(r agencyRule) bool { return r.ID == rule.ID })
			if rule.ID == "" || i < 0 {
				rule.ID = "r-" + randomHex(4)
				c.Rules = append(c.Rules, rule)
				return nil
			}
			c.Rules[i] = rule
			return nil
		})
	case "rule-drop":
		return o.save(by, "A rule less for approvals", func(c *agencyConfig) error {
			before := len(c.Rules)
			c.Rules = slices.DeleteFunc(c.Rules, func(r agencyRule) bool { return r.ID == ask.ID })
			if len(c.Rules) == before {
				return errors.New("this rule is gone already")
			}
			return nil
		})
	case "say":
		return o.say(by, ask.Text)
	case "take":
		return o.takePlan(by)
	case "leave":
		return o.building(func(b *agencyBuilding) { b.Plan = nil })
	case "set":
		if ask.Set == nil {
			return errors.New("nothing changes")
		}
		return o.set(who, *ask.Set)
	}
	return fmt.Errorf("an agency doesn't know %q", ask.Do)
}

// rehearsed says that a rehearsal has come to an end somewhere.
func (o *agencyOne) rehearsed() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, item := range o.items {
		if item.Rehearsal != "" && len(item.Runs) > 0 {
			return true
		}
	}
	return false
}

// begins starts an agency, for the first time or again.
func (o *agencyOne) begins(by string) error {
	c := o.now()
	switch {
	case c.State != agencyDraft:
		return errors.New("only an agency that isn't started yet starts")
	case len(c.Roles) == 0:
		return errors.New("it has no roles yet: tell the Builder what it is for")
	case c.Looked.IsZero():
		return errors.New("try it first: have a role do some work in a rehearsal, look at the result, and say that you did")
	case len(c.Owners) == 0:
		return errors.New("it has no owner who can be asked: add one under People")
	}
	if end := c.ends(); !end.IsZero() && !end.After(time.Now()) {
		return errors.New("its last day is over: change it first")
	}
	o.mu.Lock()
	clear(o.wakes) // no time of before is made up for
	o.keep("wakes.json", o.wakes)
	o.mu.Unlock()
	return o.save(by, "Start", func(c *agencyConfig) error {
		c.State, c.Why, c.Started = agencyRunning, "", time.Now().UTC()
		return nil
	})
}

func (o *agencyOne) set(who agencyPerson, set agencyChangeSet) error {
	people := func(list []string) ([]string, error) {
		clean := []string{}
		for _, entry := range list {
			entry = strings.Trim(strings.TrimSpace(entry), "<@>")
			switch {
			case entry == "":
				continue
			case strings.Contains(entry, "@"):
				entry = strings.ToLower(entry)
			case !agencySlackPerson.MatchString(entry):
				return nil, fmt.Errorf("%q isn't an email address or a Slack member ID", entry)
			}
			if !slices.Contains(clean, entry) {
				clean = append(clean, entry)
			}
		}
		return clean, nil
	}
	return o.save(who.label(), "Settings", func(c *agencyConfig) error {
		var err error
		text := func(to *string, from *string) {
			if from != nil {
				*to = strings.TrimSpace(*from)
			}
		}
		text(&c.Title, set.Title)
		text(&c.About, set.About)
		text(&c.Zone, set.Zone)
		text(&c.Channel, set.Channel)
		if c.Channel != "" && !agencySlackChannel.MatchString(c.Channel) {
			return errors.New("the channel is its Slack ID, as C0123ABCD: it is at the end of the channel's details")
		}
		if set.Goal != nil {
			c.Goal = *set.Goal
		}
		if set.Owners != nil {
			if c.Owners, err = people(*set.Owners); err != nil {
				return err
			}
			if len(c.Owners) == 0 {
				return errors.New("an agency has at least one owner")
			}
		}
		if set.Members != nil {
			if c.Members, err = people(*set.Members); err != nil {
				return err
			}
		}
		if set.Viewers != nil {
			if c.Viewers, err = people(*set.Viewers); err != nil {
				return err
			}
		}
		if set.OwnOnly != nil {
			c.OwnModelsOnly = *set.OwnOnly
		}
		if set.Limits != nil {
			c.Limits = *set.Limits
		}
		if role := set.RoleInfo; role != nil {
			i := slices.IndexFunc(c.Roles, func(r agencyRole) bool { return r.Name == role.Name })
			if i < 0 {
				return errors.New("there is no such role")
			}
			// What an agent's life is, and not whom it hands work to or when it
			// wakes: that is the Builder's, whose picture shows it.
			was := &c.Roles[i]
			was.Model, was.Effort, was.IfDown, was.DayUSD, was.Memory, was.May, was.Sites, was.Coders = role.Model, role.Effort, role.IfDown, role.DayUSD, role.Memory, role.May, role.Sites, role.Coders
		}
		return nil
	})
}

// remove deletes an agency with all that it made.
func (h *agencyHub) remove(o *agencyOne, sure string) error {
	c := o.now()
	if sure != c.Name {
		return fmt.Errorf("write its name, %s, to remove it and all that it made", c.Name)
	}
	if c.State == agencyRunning || c.State == agencyPaused {
		return errors.New("end it first")
	}
	o.pauseRuns("the agency is removed", func(agencyItem) bool { return true })
	o.mu.Lock()
	for _, item := range o.items {
		if item.Run != nil {
			o.mu.Unlock()
			return errors.New("a run still ends: try again in a minute")
		}
	}
	o.mu.Unlock()
	if err := h.memory.forget(c.Name, c.Roles); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.all, c.Name)
	// First under another name, so that half of it is never taken for an
	// agency.
	gone := filepath.Join(agenciesDir(), ".gone-"+randomHex(6))
	if err := os.Rename(agencyDir(c.Name), gone); err != nil {
		return err
	}
	return appRemoveAll(gone)
}

func nonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}
