package cli

// Apps in the chat (docs/specs/approved/hi_chat_apps.md): someone asks for
// an app, a coder (Claude Code or Codex, hi agent) builds it, and it runs
// beside the chat with its data kept. The chat's model is the lead: it
// writes the brief, and is then out of the way.
//
// This file is their settings and what is kept of each. The coder's run is
// chat_apps_build.go, what its models cost chat_apps_gate.go, the app's own
// box chat_apps_run.go, its address chat_apps_door.go, the lead's tools
// chat_apps_tools.go, the page's side chat_apps_page.go, and the admin's
// chat_apps_admin.go.

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// the settings

// chatAppsConfig is the apps' part of chat.json.
type chatAppsConfig struct {
	On bool `json:"on,omitempty"`
	// Who may have apps made: admins, or all who have the chat.
	Who string `json:"who,omitempty"`
	// Coders are the coders as an admin set them, by agent; one that isn't
	// here is as hi starts it (chatCoderStart). Default is who builds when
	// the person picks nobody.
	Coders  map[string]chatCoder `json:"coders,omitempty"`
	Default string               `json:"default,omitempty"`
	// ClaudeFrom is a shared Claude token in the vault for the builds on a
	// Claude plan; "" is this machine's sign-in.
	ClaudeFrom string `json:"claude_from,omitempty"`
	// NoAI turns AI models off for everyone's apps (chat_apps_ai.go).
	NoAI bool `json:"no_ai,omitempty"`
	// Limits are the admin's; 0 is hi's start value.
	Limits chatAppLimits `json:"limits,omitzero"`
}

const chatAppsAll = "all" // beside chatWhoAdmins

// chatCoder is one coder: the setting an app's role has, and what the
// person may choose from on the card.
type chatCoder struct {
	Member appMember `json:"member"`
	Off    bool      `json:"off,omitempty"`
	// NoFallback waits for the plan when it is used up, rather than going
	// on with OpenRouter.
	NoFallback bool     `json:"no_fallback,omitempty"`
	Models     []string `json:"models,omitempty"`
	Efforts    []string `json:"efforts,omitempty"`
}

// chatCoderKinds are the coders there are, in the order they are shown.
var chatCoderKinds = []string{"claude", "codex"}

// chatCoderStart is each coder until an admin changes it: the owner's
// choice of 2026-12-28.
func chatCoderStart(kind string) chatCoder {
	member := appMember{Agent: kind, Provider: appProviderOpenRouter, Model: "anthropic/claude-sonnet-5.6"}
	if kind == "codex" {
		member.Model = "openai/gpt-6.1-sol"
	}
	return chatCoder{Member: member}
}

func (c chatAppsConfig) coder(kind string) chatCoder {
	if coder, ok := c.Coders[kind]; ok && coder.Member.Agent == kind {
		return coder
	}
	return chatCoderStart(kind)
}

// chosen is the coder a build uses: the person's choice where an admin
// lets them, else the settings'.
func (c chatAppsConfig) chosen(kind, model, effort string) (chatCoder, error) {
	kind = firstNonEmpty(kind, c.first())
	coder := c.coder(kind)
	if !slices.Contains(chatCoderKinds, kind) || coder.Off {
		return coder, errors.New("this coder is off: choose another on the card")
	}
	if model != "" && model != coder.Member.Model {
		if !slices.Contains(coder.Models, model) {
			return coder, fmt.Errorf("%s can't be chosen for %s here", model, agentDisplayName(kind))
		}
		coder.Member.Model = model
	}
	if effort != "" && effort != coder.effort() {
		if !slices.Contains(coder.Efforts, effort) {
			return coder, fmt.Errorf("the effort %q can't be chosen here", effort)
		}
		coder.Member.Effort = effort
	}
	return coder, nil
}

func (c chatCoder) effort() string { return firstNonEmpty(c.Member.Effort, appDefaultEffort) }

// first is the coder the card starts with; "" when all are off.
func (c chatAppsConfig) first() string {
	for _, kind := range append([]string{c.Default}, chatCoderKinds...) {
		if slices.Contains(chatCoderKinds, kind) && !c.coder(kind).Off {
			return kind
		}
	}
	return ""
}

// chatAppLimits are what one person, and the machine, may have.
type chatAppLimits struct {
	Apps      int     `json:"apps,omitempty"`       // a person has
	Awake     int     `json:"awake,omitempty"`      // at once, a person's
	AwakeAll  int     `json:"awake_all,omitempty"`  // and everyone's
	Builds    int     `json:"builds,omitempty"`     // at once, a person's
	BuildsAll int     `json:"builds_all,omitempty"` // and everyone's
	USD       float64 `json:"usd,omitempty"`        // a build, on OpenRouter
	AI        float64 `json:"ai,omitempty"`         // an app's AI a month, until its person says another sum
	Minutes   int     `json:"minutes,omitempty"`    // a build
	Plan      int     `json:"plan,omitempty"`       // percent of a plan's week that builds may use up
	MemoryMB  int     `json:"memory_mb,omitempty"`  // an app's box
	DataMB    int     `json:"data_mb,omitempty"`    // an app keeps
}

var chatAppLimitsStart = chatAppLimits{Apps: 20, Awake: 3, AwakeAll: 20, Builds: 2, BuildsAll: 4, USD: 5, AI: chatAIMonth, Minutes: 30, Plan: 80, MemoryMB: 1024, DataMB: 1024}

// limits are those that count: the admin's where one is set.
func (c chatAppsConfig) limits() chatAppLimits {
	l, start := c.Limits, chatAppLimitsStart
	for _, one := range []struct{ at, start *int }{{&l.Apps, &start.Apps}, {&l.Awake, &start.Awake}, {&l.AwakeAll, &start.AwakeAll}, {&l.Builds, &start.Builds},
		{&l.BuildsAll, &start.BuildsAll}, {&l.Minutes, &start.Minutes}, {&l.Plan, &start.Plan}, {&l.MemoryMB, &start.MemoryMB}, {&l.DataMB, &start.DataMB}} {
		if *one.at <= 0 {
			*one.at = *one.start
		}
	}
	if l.USD <= 0 {
		l.USD = start.USD
	}
	if l.AI <= 0 {
		l.AI = start.AI
	}
	return l
}

func (l chatAppLimits) check() error {
	for _, one := range []struct {
		name          string
		at, low, high int
	}{{"apps a person has", l.Apps, 0, 1000}, {"apps awake, a person's", l.Awake, 0, 100}, {"apps awake, all", l.AwakeAll, 0, 1000}, {"builds at once, a person's", l.Builds, 0, 20},
		{"builds at once, all", l.BuildsAll, 0, 100}, {"minutes of a build", l.Minutes, 0, 240}, {"percent of a plan's week", l.Plan, 0, 100},
		{"MB of memory", l.MemoryMB, 0, 1 << 16}, {"MB of data", l.DataMB, 0, 1 << 20}} {
		if one.at < one.low || one.at > one.high {
			return fmt.Errorf("%d isn't a limit for %s", one.at, one.name)
		}
	}
	if l.MemoryMB > 0 && l.MemoryMB < 256 {
		return errors.New("an app needs 256 MB of memory or more")
	}
	if l.USD < 0 || l.USD > 1000 {
		return fmt.Errorf("%s isn't a limit for a build", formatDollars(l.USD))
	}
	if l.AI < 0 || l.AI > 1000 {
		return fmt.Errorf("%s isn't a limit for an app's AI", formatDollars(l.AI))
	}
	return nil
}

// chatAppsProblem is why apps can't be had with these settings, or "".
func chatAppsProblem(config chatConfig) string {
	switch {
	case !config.Local && config.Host != "":
		return "Each app needs an address of its own beside the chat's. With an IT team's proxy in front (--host) that isn't possible yet."
	case config.Apps.first() == "":
		return "Every coder is off."
	}
	if err := chatAppBoxes.ready(); err != nil {
		return "Apps run in boxes, and this machine has no Podman: " + err.Error()
	}
	return ""
}

// mayHaveApps says whether someone in the chat may have apps made.
func (c chatConfig) mayHaveApps(who chatPerson) bool {
	if !c.Apps.On || chatAppsProblem(c) != "" {
		return false
	}
	if c.Apps.Who == chatAppsAll {
		return true
	}
	admins, ok := loadAdminConfig()
	return ok && homeIsAdmin(admins, who.slackID(), who.Email)
}

// ---------------------------------------------------------------------------
// what is kept of an app

// chatApp is chatapp.json, in the app's folder.
type chatApp struct {
	// ID is the app's name in its address: demo-loans-7hq2mk.
	ID     string    `json:"id"`
	Person string    `json:"person"`
	Chat   string    `json:"chat"`
	Name   string    `json:"name"`
	About  string    `json:"about,omitempty"`
	Made   time.Time `json:"made"`
	// Coder, Model and Effort are the person's choice on the card; ""
	// follows the settings.
	Coder  string `json:"coder,omitempty"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	// Versions are the commits that ran, the oldest first, and Now the one
	// that is in use.
	Versions []chatAppVersion `json:"versions,omitempty"`
	Now      int              `json:"now,omitempty"`
	// Builds are the coder's runs, the newest last, and Next what is asked
	// for while one goes on.
	Builds []chatBuild `json:"builds,omitempty"`
	Next   []string    `json:"next,omitempty"`
	// Sites are those the person named, which the coder may reach.
	Sites []string `json:"sites,omitempty"`
	// Reach are those the running app may reach, as its person allowed
	// them, and Wants those that are asked for (chat_apps_sites.go).
	Reach []string      `json:"reach,omitempty"`
	Wants []chatAppWant `json:"wants,omitempty"`
	// AI is whether it may call AI models while it is used, and Jobs are its
	// videos, whose cost is known when they are done (chat_apps_ai.go).
	AI   *chatAppAI  `json:"ai,omitempty"`
	Jobs []chatAIJob `json:"jobs,omitempty"`
	// Share is the link that lets others in (chat_apps_share.go).
	Share *chatAppShare `json:"share,omitempty"`
	// Tools are what the chat's model can do in the app, unless its person
	// shut it out. Undo are copies of the data from before an answer
	// changed something, Undone the answers that were undone, and Touched when the
	// data was changed from outside the app's page (chat_apps_hands.go).
	Tools  []chatAppTool `json:"tools,omitempty"`
	Shut   bool          `json:"shut,omitempty"`
	Undo   []chatAppUndo `json:"undo,omitempty"`
	Undone []string      `json:"undone,omitempty"`
	// Cut are answers whose copy is gone: what they change from then on can't
	// be undone, since Undo would put back only half of it.
	Cut     []string  `json:"cut,omitempty"`
	Touched time.Time `json:"touched,omitzero"`
	Visited time.Time `json:"visited,omitzero"`
	// Full says the app keeps more than it may, and so doesn't run.
	Full bool `json:"full,omitempty"`
	// Promote is its way to a hi app (chat_apps_promote.go).
	Promote *chatPromote `json:"promote,omitempty"`
}

// chatAppVersion is a commit that ran.
type chatAppVersion struct {
	N      int       `json:"n"`
	Commit string    `json:"commit"`
	Title  string    `json:"title,omitempty"`
	At     time.Time `json:"at"`
	// Kept says the data is there as this version left it.
	Kept bool `json:"kept,omitempty"`
}

// The states of a build.
const (
	chatBuildWaits   = "waits"   // for a place, or for a plan
	chatBuildWorks   = "works"   // the coder does
	chatBuildStarts  = "starts"  // hi starts what it made
	chatBuildDone    = "done"    // and it runs
	chatBuildFailed  = "failed"  // the version before stays
	chatBuildStopped = "stopped" // by the person, or a limit
	chatBuildAsks    = "asks"    // the coder has a question
)

// chatBuild is one run of the coder.
type chatBuild struct {
	N     int    `json:"n"`
	Ask   string `json:"ask"` // the brief, or the change
	State string `json:"state"`
	Why   string `json:"why,omitempty"`
	// Coder, Model, Effort and Payer are what it ran with.
	Coder  string `json:"coder"`
	Model  string `json:"model"`
	Effort string `json:"effort,omitempty"`
	Payer  string `json:"payer,omitempty"`
	// Box is the coder's box, and Key the hash of what its proxy shows at
	// the gate.
	Box string `json:"box,omitempty"`
	Key string `json:"key,omitempty"`
	// Again says that the first try didn't start, and the coder had the
	// log.
	Again bool      `json:"again,omitempty"`
	Asked time.Time `json:"asked"`
	Began time.Time `json:"began,omitzero"`
	Ended time.Time `json:"ended,omitzero"`
	USD   float64   `json:"usd,omitempty"`
	// Made is the part of USD for what the coder made with other models for
	// the app to keep: speech, pictures.
	Made float64 `json:"made,omitempty"`
	// What the coder said at its end.
	Text      string   `json:"text,omitempty"`
	Tests     string   `json:"tests,omitempty"`
	FollowUps []string `json:"follow_ups,omitempty"`
	Question  string   `json:"question,omitempty"`
	Choices   []string `json:"choices,omitempty"`
	// Shown is the last commit of it that hi started.
	Shown string `json:"shown,omitempty"`
}

func (b chatBuild) going() bool {
	return b.State == chatBuildWaits || b.State == chatBuildWorks || b.State == chatBuildStarts
}

// chatBuildsKept is how many builds an app's record keeps.
const chatBuildsKept = 40

// build is the newest build, or nil.
func (a *chatApp) build() *chatBuild {
	if len(a.Builds) == 0 {
		return nil
	}
	return &a.Builds[len(a.Builds)-1]
}

func (a *chatApp) buildN(n int) *chatBuild {
	for i := range a.Builds {
		if a.Builds[i].N == n {
			return &a.Builds[i]
		}
	}
	return nil
}

func (a *chatApp) version(n int) *chatAppVersion {
	for i := range a.Versions {
		if a.Versions[i].N == n {
			return &a.Versions[i]
		}
	}
	return nil
}

func chatAppsDir() string                 { return filepath.Join(chatDir(), "apps") }
func chatAppDir(person, id string) string { return filepath.Join(chatAppsDir(), person, id) }
func chatAppFile(person, id string) string {
	return filepath.Join(chatAppDir(person, id), "chatapp.json")
}
func chatAppRepo(person, id string) string { return filepath.Join(chatAppDir(person, id), "repo") }
func chatAppData(person, id string) string { return filepath.Join(chatAppDir(person, id), "data") }
func chatAppCopy(person, id string, n int) string {
	return filepath.Join(chatAppDir(person, id), "copies", fmt.Sprint(n))
}
func chatAppBuildDir(person, id string, n int) string {
	return filepath.Join(chatAppDir(person, id), "builds", fmt.Sprint(n))
}

// chatAppRunDir is what an app needs to run and can be made again: its
// packages, its sockets. It is beside the boxes' folders and not in the
// server's, so no backup takes it along.
func chatAppRunDir(id string) string {
	return filepath.Join(filepath.Dir(boxStateFile()), "chat-apps", id)
}

var chatAppIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,24}-[a-z2-9]{6}$`)

// newChatAppID is an address's name for an app: its own, and six letters
// nobody guesses.
func newChatAppID(name string) string {
	const letters = "abcdefghjkmnpqrstuvwxyz23456789"
	var b strings.Builder
	for range 6 {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(letters))))
		if err != nil {
			panic(err)
		}
		b.WriteByte(letters[n.Int64()])
	}
	return chatAppSlug(name) + "-" + b.String()
}

// chatAppSlug is a name as a part of an address: demo-loans.
func chatAppSlug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.NewReplacer("å", "a", "ä", "a", "ö", "o", "ø", "o", "æ", "ae", "é", "e", "ü", "u", "ß", "ss").Replace(strings.ToLower(name))) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	slug := strings.TrimLeft(b.String(), "0123456789-")
	if len(slug) > 22 {
		slug = slug[:22]
		if cut := strings.LastIndexByte(slug, '-'); cut > 8 {
			slug = slug[:cut]
		}
	}
	return firstNonEmpty(strings.Trim(slug, "-"), "app")
}

func loadChatApp(person, id string) (chatApp, bool) {
	var app chatApp
	if !chatIDPattern.MatchString(person) || !chatAppIDPattern.MatchString(id) || !readJSONFile(chatAppFile(person, id), &app) || app.ID != id || app.Person != person {
		return chatApp{}, false
	}
	return app, true
}

// chatAppByID finds an app by its address's name alone.
func chatAppByID(id string) (chatApp, bool) {
	if !chatAppIDPattern.MatchString(id) {
		return chatApp{}, false
	}
	people, _ := os.ReadDir(chatAppsDir())
	for _, person := range people {
		if app, ok := loadChatApp(person.Name(), id); ok {
			return app, true
		}
	}
	return chatApp{}, false
}

// chatAppsOf are a person's apps, the last visited first; everyone's for
// "".
func chatAppsOf(person string) []chatApp {
	apps := []chatApp{}
	people := []string{person}
	if person == "" {
		people = nil
		entries, _ := os.ReadDir(chatAppsDir())
		for _, entry := range entries {
			people = append(people, entry.Name())
		}
	}
	for _, one := range people {
		entries, _ := os.ReadDir(filepath.Join(chatAppsDir(), one))
		for _, entry := range entries {
			if app, ok := loadChatApp(one, entry.Name()); ok {
				apps = append(apps, app)
			}
		}
	}
	last := func(app chatApp) time.Time {
		at := app.Made
		for _, other := range []time.Time{app.Visited, func() time.Time {
			if b := app.build(); b != nil {
				return b.Asked
			}
			return time.Time{}
		}()} {
			if other.After(at) {
				at = other
			}
		}
		return at
	}
	sort.SliceStable(apps, func(i, j int) bool { return last(apps[i]).After(last(apps[j])) })
	return apps
}

var errChatAppGone = errors.New("this app isn't there any more")

// changeChatApp changes an app's record under its lock.
func changeChatApp(person, id string, change func(*chatApp) error) (chatApp, error) {
	if !fileExists(chatAppFile(person, id)) {
		return chatApp{}, errChatAppGone
	}
	unlock, err := lockFile(filepath.Join(chatAppDir(person, id), ".lock"))
	if err != nil {
		return chatApp{}, err
	}
	defer unlock()
	app, ok := loadChatApp(person, id)
	if !ok {
		return chatApp{}, errChatAppGone
	}
	if err := change(&app); err != nil {
		return app, err
	}
	if len(app.Builds) > chatBuildsKept {
		app.Builds = slices.Clone(app.Builds[len(app.Builds)-chatBuildsKept:])
	}
	return app, writeJSONFile(chatAppFile(person, id), app, 0o600)
}

// chatNewApp keeps a new app: its record, and its project with the brief.
func chatNewApp(app chatApp, brief string) (err error) {
	dir := chatAppDir(app.Person, app.ID)
	if fileExists(dir) {
		return errors.New("this app is being made already")
	}
	defer func() {
		if err != nil {
			os.RemoveAll(dir)
		}
	}()
	repo := chatAppRepo(app.Person, app.ID)
	for _, part := range []string{repo, chatAppData(app.Person, app.ID)} {
		if err := os.MkdirAll(part, 0o700); err != nil {
			return err
		}
	}
	entries, err := hiProjectEntries(appConfig{Name: chatAppSlug(app.Name), Purpose: app.About}, app.Name, chatAppRules, map[string]string{"docs/brief.md": chatBriefFile(app, brief)})
	if err != nil {
		return err
	}
	for _, args := range append([][]string{{"init", "-q", "-b", "main"}}, chatCoderName...) {
		if out, err := appGitCommand(repo, args...).CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %s", args[0], qFirstLine(string(out), err.Error()))
		}
	}
	if err := appStartRepo(app.ID, repo, entries, "Start "+app.Name+" from hi's template"); err != nil {
		return err
	}
	return writeJSONFile(chatAppFile(app.Person, app.ID), app, 0o600)
}

func chatBriefFile(app chatApp, brief string) string {
	return "# " + app.Name + ": what was asked for\n\nKeep this file true: what was asked for, in the order it came, and what was decided.\n\n## " + app.Made.Format("2006-01-02") + "\n\n" + strings.TrimSpace(brief) + "\n"
}

// chatDropApp deletes an app and everything of it. The service, when it
// runs, sees that the record is gone and lets go of it.
func chatDropApp(app chatApp) error {
	if !chatIDPattern.MatchString(app.Person) || !chatAppIDPattern.MatchString(app.ID) {
		return errChatAppGone
	}
	// First the record: nothing starts it again after this.
	if err := os.Remove(chatAppFile(app.Person, app.ID)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	chatStopBoxes(app)
	if err := appRemoveAll(chatAppRunDir(app.ID)); err != nil {
		return err
	}
	return appRemoveAll(chatAppDir(app.Person, app.ID))
}

// chatDropApps deletes all apps of a person.
func chatDropApps(person string) error {
	for _, app := range chatAppsOf(person) {
		if err := chatDropApp(app); err != nil {
			return err
		}
	}
	if !chatIDPattern.MatchString(person) {
		return nil
	}
	return os.RemoveAll(filepath.Join(chatAppsDir(), person))
}

// chatFolderSize is how much is in a folder, in bytes.
func chatFolderSize(dir string) int64 {
	var total int64
	filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if info, err := entry.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// chatAppsUsed is what a person's apps keep: the data, its copies, and the
// projects.
func chatAppsUsed(person string) int64 {
	return chatFolderSize(filepath.Join(chatAppsDir(), person))
}

// ---------------------------------------------------------------------------
// their addresses

// chatAppsLabel is the name all apps' addresses are under, beside the
// chat's: chat-apps.
func chatAppsLabel(config chatConfig) string { return config.name() + "-apps" }

// chatAppsDomain is chat-apps.<domain>, or "" while apps have no address
// on the network.
func chatAppsDomain(config chatConfig) string {
	domain, ok := loadHiDomain()
	if config.Local || config.Host != "" || !ok {
		return ""
	}
	return chatAppsLabel(config) + "." + domain.Domain
}

// chatAppHost says which app a request's host is, and whether it is an
// app's address at all: <id>.chat-apps.<domain>, or on this machine
// <id>.localhost.
func chatAppHost(config chatConfig, host string) (id string, is bool) {
	host = strings.ToLower(strings.TrimSuffix(hostOnly(host), "."))
	if id, ok := strings.CutSuffix(host, ".localhost"); ok {
		return id, true
	}
	if domain := chatAppsDomain(config); domain != "" {
		return strings.CutSuffix(host, "."+domain)
	}
	return "", false
}

// chatAppURL is an app's address for someone who has the chat open at
// host: on this machine it is this machine's too.
func chatAppURL(config chatConfig, host, id string) string {
	if chatLoopback(host) || strings.HasSuffix(hostOnly(host), ".localhost") || chatAppsDomain(config) == "" {
		port := fmt.Sprint(chatLocalPort)
		if at := strings.LastIndexByte(host, ':'); at >= 0 && !strings.HasSuffix(host, "]") {
			port = host[at+1:]
		}
		return "http://" + id + ".localhost:" + port + "/"
	}
	return "https://" + id + "." + chatAppsDomain(config) + "/"
}

// chatAppSettings are the settings with a change made to them, checked.
func (c chatAppsConfig) with(kind string, coder chatCoder) map[string]chatCoder {
	coders := maps.Clone(c.Coders)
	if coders == nil {
		coders = map[string]chatCoder{}
	}
	coders[kind] = coder
	return coders
}
