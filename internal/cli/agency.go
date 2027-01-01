package cli

// Agencies (docs/specs/approved/hi_agency.md): organisations of agents that
// do work day and night. hi is what runs all the time; an agent wakes for one
// piece of work in a box of its own, and is gone. This file is the settings,
// and how an organisation is written down. agency_items.go is the work,
// agency_rules.go what needs a person's yes, agency_run.go a run,
// agency_gate.go what a run can reach, agency_tools.go what a role can do,
// agency_serve.go the service and its page, agency_builder.go the Builder, and
// agency_cmd.go the commands.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	agencyUnit        = "hi-agencies.service"
	agencyDefaultName = "agencies"
	// agencyLocalPort is the page on this machine alone (--local).
	agencyLocalPort = 1986
	agencyRolesMost = 12
)

// agencySettings is agencies.json: the server's own, for all its agencies.
// No secret is in it.
type agencySettings struct {
	On bool `json:"on"`
	// Name, Host, Entrance and Local say where the page is, as the chat's do.
	Name     string `json:"name,omitempty"`
	Host     string `json:"host,omitempty"`
	Entrance string `json:"entrance,omitempty"`
	Local    bool   `json:"local,omitempty"`
	// Key is the shared key in the vault that OpenRouter is paid with, and
	// Search the one the web is searched with. "" is what the chat has; server
	// is the server's own key, and openrouter searches with OpenRouter.
	Key    string `json:"key,omitempty"`
	Search string `json:"search,omitempty"`
	// Most is the highest amount that a rule may let go without asking, each
	// time; 0 is no highest.
	Most float64 `json:"most,omitempty"`
	// MonthUSD is the stop for all agencies together; 0 is none.
	MonthUSD float64 `json:"month_usd,omitempty"`
	// Builder is the model of the Builder; "" is hi's pick.
	Builder string `json:"builder,omitempty"`
	// Paused stops them all.
	Paused bool      `json:"paused,omitempty"`
	Since  time.Time `json:"since,omitzero"`
	By     string    `json:"by,omitempty"`
}

func (s agencySettings) name() string { return firstNonEmpty(s.Name, agencyDefaultName) }

// calls are the settings as the functions that call models take them.
func (s agencySettings) calls() chatConfig {
	chat, _ := loadChatConfig()
	pick := func(own, theirs, none string) string {
		switch own {
		case "":
			return theirs
		case none:
			return ""
		}
		return own
	}
	return chatConfig{Key: pick(s.Key, chat.Key, "server"), Search: pick(s.Search, chat.Search, "openrouter")}
}

// agenciesDir holds them all, in the server's own folder, so its backup
// takes them along.
func agenciesDir() string {
	if dir := os.Getenv("HI_AGENCIES_DIR"); dir != "" {
		return dir
	}
	dir, err := orgDirectory("")
	if err != nil {
		return filepath.Join(os.TempDir(), "hi-agencies")
	}
	return filepath.Join(dir, "agencies")
}

func agencySettingsPath() string { return filepath.Join(agenciesDir(), "agencies.json") }
func agencyDir(name string) string {
	return filepath.Join(agenciesDir(), "a", name)
}
func agencyConfigPath(name string) string { return filepath.Join(agencyDir(name), "agency.json") }

func loadAgencySettings() (agencySettings, bool) {
	var settings agencySettings
	ok := readJSONFile(agencySettingsPath(), &settings)
	return settings, ok
}

func changeAgencySettings(change func(*agencySettings) error) (agencySettings, error) {
	if err := os.MkdirAll(agenciesDir(), 0o700); err != nil {
		return agencySettings{}, err
	}
	unlock, err := lockFile(filepath.Join(agenciesDir(), ".lock"))
	if err != nil {
		return agencySettings{}, err
	}
	defer unlock()
	settings, _ := loadAgencySettings()
	if err := change(&settings); err != nil {
		return settings, err
	}
	return settings, writeJSONFile(agencySettingsPath(), settings, 0o600)
}

// ---------------------------------------------------------------------------
// an organisation

// The states of an agency.
const (
	agencyDraft   = "draft" // being made: only its rehearsals run
	agencyRunning = "running"
	agencyPaused  = "paused"
	agencyEnded   = "ended"
)

// agencyConfig is agency.json: the organisation. Only a person's press
// changes it, never a role.
type agencyConfig struct {
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
	// About is what it is for, in the words of who wanted it.
	About string     `json:"about,omitempty"`
	Goal  agencyGoal `json:"goal,omitzero"`
	State string     `json:"state"`
	Why   string     `json:"why,omitempty"` // it is paused, or ended
	// Zone is the time zone of its people.
	Zone string `json:"zone,omitempty"`
	// Owners change it, Members answer what needs a yes, and Viewers look: by
	// email or Slack member ID. The server's admins do all of it.
	Owners  []string `json:"owners,omitempty"`
	Members []string `json:"members,omitempty"`
	Viewers []string `json:"viewers,omitempty"`
	// Channel is its Slack channel's ID.
	Channel string `json:"channel,omitempty"`
	// Apps are the hi apps it may reach: none, often.
	Apps  []agencyApp  `json:"apps,omitempty"`
	Roles []agencyRole `json:"roles"`
	// Forms are hand-overs of choices, numbers and dates only, which carry
	// nobody's words.
	Forms []agencyForm `json:"forms,omitempty"`
	Rules []agencyRule `json:"rules,omitempty"`
	// OwnModelsOnly refuses every call to another company's model.
	OwnModelsOnly bool         `json:"own_models_only,omitempty"`
	Limits        agencyLimits `json:"limits,omitzero"`
	Made          time.Time    `json:"made,omitzero"`
	By            string       `json:"by,omitempty"`
	// Looked is when a person said that they looked at a rehearsal, which the
	// first start needs.
	Looked   time.Time `json:"looked,omitzero"`
	LookedBy string    `json:"looked_by,omitempty"`
	Started  time.Time `json:"started,omitzero"`
	Ended    time.Time `json:"ended,omitzero"`
}

type agencyGoal struct {
	Text string `json:"text,omitempty"`
	// By is the last day, as 2006-01-02, in Zone; "" is an agency that goes
	// on.
	By string `json:"by,omitempty"`
}

// agencyApp is a hi app the agency reaches.
type agencyApp struct {
	Name string `json:"name"`
	// Ours says that nobody outside the organisation writes in this app, so
	// that what it says carries no stranger's words.
	Ours bool `json:"ours,omitempty"`
}

type agencyRole struct {
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
	Does  string `json:"does"`
	// Why is the reason that it is a role of its own.
	Why string `json:"why,omitempty"`
	// Model is <endpoint>/<model> of the org's own, or a model of
	// OpenRouter's.
	Model  string `json:"model"`
	Effort string `json:"effort,omitempty"`
	// IfDown is the model of OpenRouter's that takes over while the org's own
	// is down; "" waits.
	IfDown  string       `json:"if_down,omitempty"`
	Wakes   []agencyWake `json:"wakes,omitempty"`
	HandsTo []string     `json:"hands_to,omitempty"`
	// May is what it can do, each with a level: do, ask or draft.
	May map[string]string `json:"may,omitempty"`
	// Sites are those its own programs may reach, beside the packages'.
	Sites  []string      `json:"sites,omitempty"`
	Coders []agencyCoder `json:"coders,omitempty"`
	// Memory is shared, own, or off.
	Memory string  `json:"memory,omitempty"`
	DayUSD float64 `json:"day_usd,omitempty"`
	Paused bool    `json:"paused,omitempty"`
}

// agencyWake starts a role by the clock.
type agencyWake struct {
	chatWhen
	Title string `json:"title"`
	Text  string `json:"text,omitempty"`
}

// key names a wake of a role by what it is, so that a changed one begins
// anew.
func (w agencyWake) key(role string) string {
	return mailHash("agency wake", role, w.Every, w.At, fmt.Sprint(w.Day), w.On, w.Title)[:16]
}

// agencyCoder is a coding agent that a role may give a piece of work.
type agencyCoder struct {
	Agent  string `json:"agent"` // claude or codex
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	// Plan has this machine's own sign-in pay, and not OpenRouter.
	Plan bool `json:"plan,omitempty"`
}

// agencyForm is a hand-over without words.
type agencyForm struct {
	Name   string            `json:"name"`
	Fields []agencyFormField `json:"fields"`
}

type agencyFormField struct {
	Name string `json:"name"`
	// Kind is number, date, yesno, or choice.
	Kind    string   `json:"kind"`
	Choices []string `json:"choices,omitempty"`
}

// agencyLimits are an agency's; 0 is hi's start value.
type agencyLimits struct {
	MonthUSD   float64 `json:"month_usd,omitempty"`
	ItemUSD    float64 `json:"item_usd,omitempty"`
	RunUSD     float64 `json:"run_usd,omitempty"`
	RunMinutes int     `json:"run_minutes,omitempty"`
	Runs       int     `json:"runs,omitempty"` // at once
	Hands      int     `json:"hands,omitempty"`
	Coders     int     `json:"coders,omitempty"`
	Posts      int     `json:"posts,omitempty"` // a day, in a channel
}

func (l agencyLimits) full() agencyLimits {
	set := func(value *float64, start float64) {
		if *value <= 0 {
			*value = start
		}
	}
	count := func(value *int, start int) {
		if *value <= 0 {
			*value = start
		}
	}
	set(&l.MonthUSD, 50)
	set(&l.ItemUSD, 5)
	set(&l.RunUSD, 2)
	count(&l.RunMinutes, 30)
	count(&l.Runs, 3)
	count(&l.Hands, 12)
	count(&l.Coders, 2)
	count(&l.Posts, 5)
	return l
}

func (c agencyConfig) label() string { return firstNonEmpty(c.Title, c.Name) }

func (c agencyConfig) role(name string) (agencyRole, bool) {
	i := slices.IndexFunc(c.Roles, func(r agencyRole) bool { return r.Name == name })
	if i < 0 {
		return agencyRole{}, false
	}
	return c.Roles[i], true
}

func (r agencyRole) label() string { return firstNonEmpty(r.Title, r.Name) }

func (c agencyConfig) zone() *time.Location {
	if where, err := time.LoadLocation(c.Zone); err == nil && c.Zone != "" {
		return where
	}
	return time.Local
}

// ends is the moment after its last day; zero when it goes on.
func (c agencyConfig) ends() time.Time {
	day, err := time.ParseInLocation("2006-01-02", c.Goal.By, c.zone())
	if err != nil {
		return time.Time{}
	}
	return day.AddDate(0, 0, 1)
}

// outside says that what a role reads may be strangers' words in every run:
// it reads the web, its programs reach sites, or an app has customers' text.
// Then its runs carry the mark from their start: nobody can say at which
// moment in a run something was read.
func (c agencyConfig) outside(role agencyRole) bool {
	if len(role.Sites) > 0 {
		return true
	}
	for action := range role.May {
		if action == agencyWebSearch || action == agencyWebRead {
			return true
		}
		if app, ok := agencyAppOf(action); ok {
			i := slices.IndexFunc(c.Apps, func(a agencyApp) bool { return a.Name == app })
			if i < 0 || !c.Apps[i].Ours {
				return true
			}
		}
	}
	return false
}

var (
	agencyNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,19}$`)
	agencyRolePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,23}$`)
	agencyFieldName   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,29}$`)
	agencySitePattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,24}$`)
)

func agencyCheckName(name string) error {
	if !agencyNamePattern.MatchString(name) || strings.HasSuffix(name, "-") {
		return fmt.Errorf("an agency's name has small letters, digits and dashes, 2 to 20 of them, and begins with a letter, not %q", name)
	}
	return nil
}

// check says what is wrong with an organisation, so that nothing is saved
// that can't run.
func (c agencyConfig) check() error {
	if err := agencyCheckName(c.Name); err != nil {
		return err
	}
	if !slices.Contains([]string{agencyDraft, agencyRunning, agencyPaused, agencyEnded}, c.State) {
		return fmt.Errorf("an agency is a draft, running, paused or ended, not %q", c.State)
	}
	if c.Zone != "" {
		if _, err := time.LoadLocation(c.Zone); err != nil {
			return fmt.Errorf("%q isn't a time zone, as Europe/Stockholm", c.Zone)
		}
	}
	if c.Goal.By != "" {
		if _, err := time.Parse("2006-01-02", c.Goal.By); err != nil {
			return fmt.Errorf("the last day is a date, as 2027-02-15, not %q", c.Goal.By)
		}
	}
	if len(c.Roles) > agencyRolesMost {
		return fmt.Errorf("an agency has at most %d roles", agencyRolesMost)
	}
	for i, app := range c.Apps {
		if !agencyAppNamed(app.Name) || slices.ContainsFunc(c.Apps[:i], func(a agencyApp) bool { return a.Name == app.Name }) {
			return fmt.Errorf("%q isn't an app's name, or is there twice", app.Name)
		}
	}
	for i, form := range c.Forms {
		if err := form.check(); err != nil {
			return err
		}
		if slices.ContainsFunc(c.Forms[:i], func(f agencyForm) bool { return f.Name == form.Name }) {
			return fmt.Errorf("two forms are called %q", form.Name)
		}
	}
	for i, role := range c.Roles {
		if err := c.checkRole(role); err != nil {
			return fmt.Errorf("the role %s: %w", firstNonEmpty(role.Name, fmt.Sprint(i+1)), err)
		}
		if slices.ContainsFunc(c.Roles[:i], func(r agencyRole) bool { return r.Name == role.Name }) {
			return fmt.Errorf("two roles are called %q", role.Name)
		}
	}
	for _, rule := range c.Rules {
		if err := c.checkRule(rule); err != nil {
			return err
		}
	}
	for what, value := range map[string]float64{"a month": c.Limits.MonthUSD, "an item": c.Limits.ItemUSD, "a run": c.Limits.RunUSD} {
		if value < 0 || value > 100_000 {
			return fmt.Errorf("the limit for %s is dollars, up to 100,000", what)
		}
	}
	if l := c.Limits; l.Runs < 0 || l.Runs > 8 || l.RunMinutes < 0 || l.RunMinutes > 240 || l.Hands < 0 || l.Hands > 50 || l.Coders < 0 || l.Coders > 4 || l.Posts < 0 || l.Posts > 100 {
		return errors.New("a limit is out of its range: at most 8 runs at once, 240 minutes a run, 50 hand-overs, 4 coders, 100 posts a day")
	}
	return nil
}

func (c agencyConfig) checkRole(role agencyRole) error {
	if !agencyRolePattern.MatchString(role.Name) {
		return errors.New("its name has small letters, digits and dashes, at most 24, and begins with a letter")
	}
	if strings.TrimSpace(role.Does) == "" {
		return errors.New("say what it does")
	}
	if !agentModelName.MatchString(role.Model) {
		return fmt.Errorf("%q isn't a model", role.Model)
	}
	if role.IfDown != "" && !agentModelName.MatchString(role.IfDown) {
		return fmt.Errorf("%q isn't a model", role.IfDown)
	}
	if role.Effort != "" && !slices.Contains([]string{"none", "low", "medium", "high", "xhigh"}, role.Effort) {
		return fmt.Errorf("how hard it thinks is none, low, medium, high or xhigh, not %q", role.Effort)
	}
	if !slices.Contains([]string{"", "shared", "own", "off"}, role.Memory) {
		return fmt.Errorf("its memory is shared, own or off, not %q", role.Memory)
	}
	for _, wake := range role.Wakes {
		if err := wake.check(); err != nil {
			return err
		}
		if wake.Every == "now" {
			return errors.New("a role wakes at a time: once, or every hour, day, working day, week or month")
		}
		if strings.TrimSpace(wake.Title) == "" {
			return errors.New("each time it wakes has a title: what the work is")
		}
	}
	for _, to := range role.HandsTo {
		if _, ok := c.role(to); !ok || to == role.Name {
			return fmt.Errorf("it hands work to %q, which isn't another role", to)
		}
	}
	for action, level := range role.May {
		if !slices.Contains([]string{agencyDo, agencyAskFirst, agencyDraftOnly}, level) {
			return fmt.Errorf("%s is at do, ask or draft, not %q", action, level)
		}
		if _, ok := c.action(action); !ok {
			return fmt.Errorf("there is no action %q", action)
		}
	}
	for _, site := range role.Sites {
		if !agencySitePattern.MatchString(site) {
			return fmt.Errorf("%q isn't a site, as example.com", site)
		}
	}
	for _, coder := range role.Coders {
		if coder.Agent != "claude" && coder.Agent != "codex" {
			return fmt.Errorf("a coder is claude or codex, not %q", coder.Agent)
		}
		if coder.Model != "" && !agentModelName.MatchString(coder.Model) {
			return fmt.Errorf("%q isn't a model", coder.Model)
		}
	}
	if role.DayUSD < 0 {
		return errors.New("its limit for a day is dollars")
	}
	return nil
}

func (f agencyForm) check() error {
	if !agencyRolePattern.MatchString(f.Name) || len(f.Fields) == 0 || len(f.Fields) > 20 {
		return fmt.Errorf("a form has a short name, and 1 to 20 fields (%q)", f.Name)
	}
	for _, field := range f.Fields {
		if !agencyFieldName.MatchString(field.Name) || !slices.Contains([]string{"number", "date", "yesno", "choice"}, field.Kind) || (field.Kind == "choice") != (len(field.Choices) > 0) {
			return fmt.Errorf("the form %s: a field is a number, a date, yesno, or a choice with its choices (%q)", f.Name, field.Name)
		}
	}
	return nil
}

// fill checks a form's values, and gives them as lines. Nothing in them is
// anyone's words.
func (f agencyForm) fill(values map[string]any) (string, error) {
	var lines []string
	for name := range values {
		if !slices.ContainsFunc(f.Fields, func(field agencyFormField) bool { return field.Name == name }) {
			return "", fmt.Errorf("the form %s has no field %q", f.Name, clipRunes(name, 40))
		}
	}
	for _, field := range f.Fields {
		value, there := values[field.Name]
		if !there {
			return "", fmt.Errorf("the form %s needs %s (%s)", f.Name, field.Name, field.Kind)
		}
		said, ok := "", false
		switch field.Kind {
		case "number":
			var number float64
			if number, ok = value.(float64); ok {
				said = strings.TrimSuffix(fmt.Sprintf("%.2f", number), ".00")
			}
		case "yesno":
			var yes bool
			if yes, ok = value.(bool); ok {
				said = map[bool]string{true: "yes", false: "no"}[yes]
			}
		case "date":
			said, _ = value.(string)
			_, err := time.Parse("2006-01-02", said)
			ok = err == nil
		case "choice":
			said, _ = value.(string)
			ok = slices.Contains(field.Choices, said)
		}
		if !ok {
			return "", fmt.Errorf("the form %s: %s isn't a %s", f.Name, field.Name, map[string]string{"number": "number", "yesno": "true or false", "date": "date as 2027-02-15", "choice": "choice of " + strings.Join(field.Choices, ", ")}[field.Kind])
		}
		lines = append(lines, field.Name+": "+said)
	}
	return strings.Join(lines, "\n"), nil
}

// ---------------------------------------------------------------------------
// its files

func loadAgencyConfig(name string) (agencyConfig, bool) {
	var config agencyConfig
	if agencyCheckName(name) != nil || !readJSONFile(agencyConfigPath(name), &config) || config.Name != name {
		return agencyConfig{}, false
	}
	return config, true
}

// agencyNames are the agencies on this machine, by name.
func agencyNames() []string {
	entries, _ := os.ReadDir(filepath.Join(agenciesDir(), "a"))
	names := []string{}
	for _, entry := range entries {
		if _, ok := loadAgencyConfig(entry.Name()); ok {
			names = append(names, entry.Name())
		}
	}
	return names
}

func agencyRoleFile(name, role string) string {
	return filepath.Join(agencyDir(name), "roles", role, "ROLE.md")
}
func agencyProceduresDir(name, role string) string {
	return filepath.Join(agencyDir(name), "roles", role, "procedures")
}

// agencyProcedure is a checklist of a role's.
type agencyProcedure struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

var agencyProcedureName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

const agencyTextMost = 60_000 // letters of an instruction

func agencyRoleText(name, role string) string {
	data, _ := os.ReadFile(agencyRoleFile(name, role))
	return string(data)
}

func agencyProcedures(name, role string) []agencyProcedure {
	entries, _ := os.ReadDir(agencyProceduresDir(name, role))
	list := []agencyProcedure{}
	for _, entry := range entries {
		if short, ok := strings.CutSuffix(entry.Name(), ".md"); ok {
			data, _ := os.ReadFile(filepath.Join(agencyProceduresDir(name, role), entry.Name()))
			list = append(list, agencyProcedure{short, string(data)})
		}
	}
	return list
}

func writeAgencyRoleText(name, role, text string) error {
	if len(text) > agencyTextMost {
		return fmt.Errorf("a role's instructions are at most %d letters", agencyTextMost)
	}
	path := agencyRoleFile(name, role)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writeFileAtomic(path, []byte(strings.TrimSpace(text)+"\n"), 0o600)
}

// writeAgencyProcedure writes a checklist, or removes it when it has no
// text.
func writeAgencyProcedure(name, role string, p agencyProcedure) error {
	if !agencyProcedureName.MatchString(p.Name) || len(p.Text) > agencyTextMost {
		return fmt.Errorf("a procedure has a short name of small letters, digits and dashes, and at most %d letters of text (%q)", agencyTextMost, clipRunes(p.Name, 60))
	}
	dir := agencyProceduresDir(name, role)
	path := filepath.Join(dir, p.Name+".md")
	if strings.TrimSpace(p.Text) == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return writeFileAtomic(path, []byte(strings.TrimSpace(p.Text)+"\n"), 0o600)
}

// agencyKeep commits the organisation as it is now: who changed what, and
// what it was before. No box can write in this folder. Failing to is told, and
// stops nothing.
func agencyKeep(name, by, what string) error {
	dir := agencyDir(name)
	git := func(args ...string) error {
		command := exec.Command("git", append([]string{"-C", dir, "-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false"}, args...)...)
		// Whoever runs the service isn't who changed it.
		command.Env = append(os.Environ(), "GIT_AUTHOR_NAME="+firstNonEmpty(by, "hi"), "GIT_AUTHOR_EMAIL=agency@hi.invalid", "GIT_COMMITTER_NAME=hi", "GIT_COMMITTER_EMAIL=agency@hi.invalid")
		if out, err := command.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %s", args[0], qFirstLine(string(out), err.Error()))
		}
		return nil
	}
	if !fileExists(filepath.Join(dir, ".git")) {
		if err := git("init", "-q"); err != nil {
			return err
		}
	}
	paths := []string{"agency.json"}
	for _, more := range []string{"roles", "cases"} {
		if fileExists(filepath.Join(dir, more)) || exec.Command("git", "-C", dir, "ls-files", "--error-unmatch", more).Run() == nil {
			paths = append(paths, more)
		}
	}
	if err := git(append([]string{"add", "-A", "--"}, paths...)...); err != nil {
		return err
	}
	if exec.Command("git", "-C", dir, "diff", "--cached", "--quiet").Run() == nil {
		return nil
	}
	return git("commit", "-q", "--no-verify", "-m", clipRunes(strings.TrimSpace(what), 200))
}
