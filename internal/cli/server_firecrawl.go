package cli

// The web reader's settings for the machine's apps (hi_web_reader.md):
// the defaults an app without its own takes, when the ops channels hear
// of credits, and Firecrawl's own count of what is left on each shared
// key. hi server firecrawl and the admin page's Firecrawl set them; they
// are in the apps' settings.json, which every app's service reads.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// appsFirecrawl is settings.json's firecrawl.
type appsFirecrawl struct {
	// Country and MonthlyCredits are an app's when it has none of its own.
	Country        string `json:"country,omitempty"`
	MonthlyCredits int    `json:"monthly_credits,omitempty"`
	// AppWarnPercent is when an app's ops channel hears of its month's
	// credits; 0 is 80.
	AppWarnPercent int `json:"app_warn_percent,omitempty"`
	// WarnCredits is the month's credits of all the machine's apps at
	// which the server's ops channel hears; 0 is never.
	WarnCredits int `json:"warn_credits,omitempty"`
	// WarnLeft is what Firecrawl says is left on a shared key below which
	// the server's ops channel hears; 0 is never.
	WarnLeft int `json:"warn_left,omitempty"`
	// Local runs Firecrawl Local in the machine's web box (hi-web), which
	// the apps' reads try first (app_web_local.go). LocalCountries are the
	// countries whose visitors' prices this machine sees: an app reading
	// as another country's visitor goes to the cloud.
	Local          bool     `json:"local,omitempty"`
	LocalCountries []string `json:"local_countries,omitempty"`
	// LocalVersion is the Firecrawl Local the web box was updated to;
	// "" is appWebLocalVersion, which it was first built with.
	LocalVersion string `json:"local_version,omitempty"`
}

func machineFirecrawl() appsFirecrawl {
	if settings := loadAppsSettings(); settings.Firecrawl != nil {
		return *settings.Firecrawl
	}
	return appsFirecrawl{}
}

func (f appsFirecrawl) appWarnPercent() int {
	if f.AppWarnPercent <= 0 || f.AppWarnPercent > 100 {
		return 80
	}
	return f.AppWarnPercent
}

func (f appsFirecrawl) monthlyCredits() int {
	if f.MonthlyCredits > 0 {
		return f.MonthlyCredits
	}
	return appWebDefaultCredits
}

// ---------------------------------------------------------------------------
// an app's warnings, each minute in its service

// appWebTold is run/web-told.json: the month each notice went out.
type appWebTold struct {
	Warn string `json:"warn,omitempty"`
	Stop string `json:"stop,omitempty"`
}

func appWebToldPath(team string) string { return filepath.Join(appDir(team), "run", "web-told.json") }

// appWebTell tells the app's ops channel when its month's Firecrawl
// credits reach the warning and when they run out.
func appWebTell(team string, now time.Time) {
	config, err := loadApp(team)
	if err != nil || config.FirecrawlFrom == "" {
		return
	}
	limit := config.webMonthlyCredits()
	spent, _ := appWebUsage(team, now)
	percent := machineFirecrawl().appWarnPercent()
	month := now.UTC().Format("2006-01")
	var told appWebTold
	readJSONFile(appWebToldPath(team), &told)
	before := told
	switch {
	case spent >= limit && told.Stop != month:
		told.Stop, told.Warn = month, month
		appOpsSay(config, fmt.Sprintf(":octagonal_sign: App %s has spent its %s Firecrawl credits for %s. Its reads of web pages stop until next month, or until an admin raises it (admin page, Firecrawl; or hi app firecrawl %s --monthly-credits <n>).",
			team, appCount(limit), now.UTC().Format("January"), team))
	case spent*100 >= percent*limit && spent < limit && told.Warn != month:
		told.Warn = month
		appOpsSay(config, fmt.Sprintf(":warning: App %s has spent %s of its %s Firecrawl credits for %s (%d%%). At %s its reads of web pages stop until next month, or until an admin raises it.",
			team, appCount(spent), appCount(limit), now.UTC().Format("January"), 100*spent/limit, appCount(limit)))
	}
	if told != before {
		data, _ := json.Marshal(told)
		writeFileAtomic(appWebToldPath(team), data, 0o600)
	}
}

// appCount writes n with thousands separated: 10,000.
func appCount(n int) string {
	text := strconv.Itoa(n)
	for i := len(text) - 3; i > 0 && text[i-1] != '-'; i -= 3 {
		text = text[:i] + "," + text[i:]
	}
	return text
}

// ---------------------------------------------------------------------------
// Firecrawl's own count, and the server's warnings

// firecrawlAccount is what Firecrawl says of a key's team.
type firecrawlAccount struct {
	Remaining *int      `json:"remaining,omitempty"`
	Plan      *int      `json:"plan,omitempty"`
	PeriodEnd string    `json:"period_end,omitempty"`
	At        time.Time `json:"at"`
	Error     string    `json:"error,omitempty"`
}

// firecrawlCreditUsage asks Firecrawl what is left on key; tests replace it.
var firecrawlCreditUsage = func(key string) firecrawlAccount {
	account := firecrawlAccount{At: time.Now().UTC()}
	request, _ := http.NewRequest(http.MethodGet, appFirecrawlUpstream+"/v2/team/credit-usage", nil)
	request.Header.Set("Authorization", "Bearer "+key)
	response, err := (&http.Client{Timeout: 20 * time.Second}).Do(request)
	if err != nil {
		account.Error = err.Error()
		return account
	}
	defer response.Body.Close()
	var answer struct {
		Error string `json:"error"`
		Data  struct {
			Remaining   *int   `json:"remainingCredits"`
			RemainingSn *int   `json:"remaining_credits"`
			Plan        *int   `json:"planCredits"`
			PlanSn      *int   `json:"plan_credits"`
			PeriodEnd   string `json:"billingPeriodEnd"`
			PeriodEndSn string `json:"billing_period_end"`
		} `json:"data"`
	}
	json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&answer)
	if response.StatusCode != http.StatusOK {
		account.Error = fmt.Sprintf("Firecrawl answered %d: %s", response.StatusCode, answer.Error)
		return account
	}
	account.Remaining = firstInt(answer.Data.Remaining, answer.Data.RemainingSn)
	account.Plan = firstInt(answer.Data.Plan, answer.Data.PlanSn)
	account.PeriodEnd = firstNonEmpty(answer.Data.PeriodEnd, answer.Data.PeriodEndSn)
	if account.Remaining == nil {
		account.Error = "Firecrawl's answer has no credits left"
	}
	return account
}

func firstInt(values ...*int) *int {
	for _, v := range values {
		if v != nil {
			return v
		}
	}
	return nil
}

func firecrawlAccountsPath() string { return filepath.Join(appsDir(), "firecrawl-accounts.json") }

var firecrawlAccountsMu sync.Mutex

// firecrawlAccounts is Firecrawl's count for each shared key the apps
// use, asked again when older than fresh.
func firecrawlAccounts(fresh time.Duration) map[string]firecrawlAccount {
	firecrawlAccountsMu.Lock()
	defer firecrawlAccountsMu.Unlock()
	accounts := map[string]firecrawlAccount{}
	readJSONFile(firecrawlAccountsPath(), &accounts)
	changed := false
	names := firecrawlKeyNames()
	for name := range accounts {
		if !slices.Contains(names, name) {
			delete(accounts, name)
			changed = true
		}
	}
	for _, name := range names {
		if account, ok := accounts[name]; ok && time.Since(account.At) < fresh {
			continue
		}
		key, err := vaultSharedValue(name)
		if err != nil {
			accounts[name] = firecrawlAccount{At: time.Now().UTC(), Error: err.Error()}
		} else {
			accounts[name] = firecrawlCreditUsage(key)
		}
		changed = true
	}
	if changed {
		data, _ := json.Marshal(accounts)
		writeFileAtomic(firecrawlAccountsPath(), data, 0o600)
	}
	return accounts
}

// firecrawlKeyNames are the shared keys the machine's apps read with, and
// "firecrawl" when the vault has it, so a new key shows before an app
// uses it.
func firecrawlKeyNames() []string {
	var names []string
	for _, app := range machineAppNames() {
		if config, err := loadApp(app); err == nil {
			if name, ok := appSharedName(config.FirecrawlFrom); ok && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	if vaultExists() && loadVaultShared()["firecrawl"] != nil && !slices.Contains(names, "firecrawl") {
		names = append(names, "firecrawl")
	}
	slices.Sort(names)
	return names
}

// firecrawlTold is firecrawl-told.json: what the server's ops channel heard.
type firecrawlTold struct {
	Total string          `json:"total,omitempty"` // the month
	Low   map[string]bool `json:"low,omitempty"`   // the keys said to be low
}

func firecrawlToldPath() string { return filepath.Join(appsDir(), "firecrawl-told.json") }

// checkFirecrawl is what the server's ops channel hears: all the apps'
// credits past the month's warning, and a shared key low at Firecrawl
// (once, until it is above again).
func checkFirecrawl(now time.Time) []string {
	settings := machineFirecrawl()
	if settings.WarnCredits <= 0 && settings.WarnLeft <= 0 {
		return nil
	}
	var told firecrawlTold
	readJSONFile(firecrawlToldPath(), &told)
	if told.Low == nil {
		told.Low = map[string]bool{}
	}
	before, _ := json.Marshal(told)
	var texts []string
	month := now.UTC().Format("2006-01")
	if settings.WarnCredits > 0 && told.Total != month {
		total := 0
		var apps []string
		for _, app := range machineAppNames() {
			if spent, _ := appWebUsage(app, now); spent > 0 {
				total += spent
				apps = append(apps, fmt.Sprintf("%s %s", app, appCount(spent)))
			}
		}
		if total >= settings.WarnCredits {
			told.Total = month
			texts = append(texts, fmt.Sprintf("The apps on this machine have used %s Firecrawl credits in %s, past the warning at %s (%s). The admin page's Firecrawl shows each app's and changes the limits.",
				appCount(total), now.UTC().Format("January"), appCount(settings.WarnCredits), strings.Join(apps, ", ")))
		}
	}
	if settings.WarnLeft > 0 {
		for name, account := range firecrawlAccounts(10 * time.Minute) {
			if account.Remaining == nil {
				continue
			}
			low := *account.Remaining < settings.WarnLeft
			if low && !told.Low[name] {
				text := fmt.Sprintf("Firecrawl says shared/%s has %s credits left, below the warning at %s.", name, appCount(*account.Remaining), appCount(settings.WarnLeft))
				if account.PeriodEnd != "" {
					text += " Its plan's month ends " + account.PeriodEnd + "."
				}
				texts = append(texts, text+" When none are left, the apps' reads of web pages fail. Buy more at firecrawl.dev, or put another key in the admin page's Firecrawl.")
			}
			if low {
				told.Low[name] = true
			} else {
				delete(told.Low, name)
			}
		}
	}
	if after, _ := json.Marshal(told); string(after) != string(before) {
		writeFileAtomic(firecrawlToldPath(), after, 0o600)
	}
	return texts
}

func (s *orgServer) tellFirecrawl() {
	for _, text := range checkFirecrawl(time.Now()) {
		fmt.Fprintln(s.log, "hi server: "+text)
		s.notifyChannel(":warning: " + text)
	}
}

// ---------------------------------------------------------------------------
// the view, for hi server firecrawl and the admin page

type firecrawlView struct {
	Settings appsFirecrawl `json:"settings"`
	// The defaults in effect.
	AppWarnPercent int                `json:"app_warn_percent"`
	MonthlyCredits int                `json:"monthly_credits"`
	Keys           []firecrawlKeyView `json:"keys"`
	Apps           []firecrawlAppView `json:"apps"`
	Total          int                `json:"total"`
	// Local is the web box: whether it runs and answers.
	Local *firecrawlLocalView `json:"local,omitempty"`
}

type firecrawlLocalView struct {
	On      bool   `json:"on"`
	Answers bool   `json:"answers"`
	Problem string `json:"problem,omitempty"`
	Version string `json:"version,omitempty"`
	// Newest is the newest Firecrawl Local on crates.io; Update says the
	// web box runs an older one (hi server firecrawl --local update).
	Newest        string   `json:"newest,omitempty"`
	NewestProblem string   `json:"newest_problem,omitempty"`
	Update        bool     `json:"update,omitempty"`
	Countries     []string `json:"countries,omitempty"`
	Reads         int      `json:"reads"` // this month, all apps
}

type firecrawlKeyView struct {
	Name    string           `json:"name"`
	Given   []string         `json:"given"`
	Used    []string         `json:"used"`
	Account firecrawlAccount `json:"account"`
}

type firecrawlAppView struct {
	Name       string             `json:"name"`
	Key        string             `json:"key,omitempty"`
	KeyProblem string             `json:"key_problem,omitempty"`
	Given      []string           `json:"given,omitempty"` // Firecrawl keys given to it
	Country    string             `json:"country,omitempty"`
	OwnCountry string             `json:"own_country,omitempty"`
	Limit      int                `json:"limit"`
	OwnLimit   int                `json:"own_limit,omitempty"`
	Spent      int                `json:"spent"`
	LocalReads int                `json:"local_reads"`
	CloudReads int                `json:"cloud_reads"`
	Robots     []appWebRobotsSkip `json:"ignore_robots,omitempty"`
}

func firecrawlViewOf(now time.Time) firecrawlView {
	settings := machineFirecrawl()
	view := firecrawlView{Settings: settings, AppWarnPercent: settings.appWarnPercent(), MonthlyCredits: settings.monthlyCredits(), Keys: []firecrawlKeyView{}, Apps: []firecrawlAppView{}}
	shared := map[string]*vaultSharedGrant{}
	if vaultExists() {
		shared = loadVaultShared()
	}
	accounts := firecrawlAccounts(5 * time.Minute)
	for _, name := range firecrawlKeyNames() {
		key := firecrawlKeyView{Name: name, Given: []string{}, Used: []string{}, Account: accounts[name]}
		if grant := shared[name]; grant != nil {
			key.Given = slices.Clone(grant.Apps)
		}
		view.Keys = append(view.Keys, key)
	}
	for _, app := range machineAppNames() {
		config, err := loadApp(app)
		if err != nil {
			continue
		}
		row := firecrawlAppView{Name: app, Key: config.FirecrawlFrom, Country: config.webCountry(), Limit: config.webMonthlyCredits()}
		if config.Web != nil {
			row.OwnCountry, row.OwnLimit, row.Robots = config.Web.Country, config.Web.MonthlyCredits, config.Web.IgnoreRobots
		}
		if config.FirecrawlFrom != "" {
			if _, err := appFirecrawlKey(config); err != nil {
				row.KeyProblem = err.Error()
			}
		}
		for i := range view.Keys {
			if slices.Contains(view.Keys[i].Given, app) {
				row.Given = append(row.Given, view.Keys[i].Name)
			}
			if name, ok := appSharedName(config.FirecrawlFrom); ok && name == view.Keys[i].Name {
				view.Keys[i].Used = append(view.Keys[i].Used, app)
			}
		}
		row.Spent, _ = appWebUsage(app, now)
		for _, read := range appWebReads(app, appWebMonthStart(now)) {
			switch {
			case read.Source == "local":
				row.LocalReads++
			case read.Result != "refused":
				row.CloudReads++
			}
		}
		view.Total += row.Spent
		view.Apps = append(view.Apps, row)
	}
	if settings.Local || len(settings.LocalCountries) > 0 {
		view.Local = &firecrawlLocalView{On: settings.Local, Countries: settings.LocalCountries}
		for _, app := range view.Apps {
			view.Local.Reads += app.LocalReads
		}
		if settings.Local {
			view.Local.Version, view.Local.Problem = appWebLocalHealth()
			view.Local.Answers = view.Local.Problem == ""
			view.Local.Newest, view.Local.NewestProblem = cachedWebLocalNewest(false)
			view.Local.Update = view.Local.Newest != "" && agentOlder(settings.localVersion(), view.Local.Newest)
		}
	}
	return view
}

// appWebLocalHealth asks the web box's /health; tests replace it.
var appWebLocalHealth = func() (version, problem string) {
	client := &http.Client{Timeout: 3 * time.Second}
	request, _ := http.NewRequest(http.MethodGet, appWebLocalURL()+"/health", nil)
	// Every route of the web box wants its token, /health too.
	if token, err := os.ReadFile(appWebLocalTokenPath()); err == nil {
		request.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	}
	response, err := client.Do(request)
	if err != nil {
		return "", "the web box doesn't answer: " + err.Error() + " (systemctl --user status " + appWebBoxUnit + ")"
	}
	defer response.Body.Close()
	var health struct {
		Status  string `json:"status"`
		Version string `json:"version"`
	}
	json.NewDecoder(io.LimitReader(response.Body, 1<<16)).Decode(&health)
	if health.Status != "ok" {
		return "", "the web box answered " + response.Status
	}
	return health.Version, ""
}

// serverFirecrawlCommand is hi server firecrawl [--country <code>|off]
// [--monthly-credits <n>|off] [--app-warn <percent>] [--warn-credits <n>|off]
// [--warn-left <n>|off].
func serverFirecrawlCommand(args []string, stdout io.Writer) error {
	usage := usageError{"usage: hi server firecrawl [--country <code>|off] [--monthly-credits <n>|off] [--app-warn <percent>] [--warn-credits <n>|off] [--warn-left <n>|off]\n       hi server firecrawl [--local on|off] [--local-countries <code>,...]\n       hi server firecrawl --local update"}
	settings := loadAppsSettings()
	f := appsFirecrawl{}
	if settings.Firecrawl != nil {
		f = *settings.Firecrawl
	}
	number := func(flag, value string, most int) (int, error) {
		if value == "off" {
			return 0, nil
		}
		n, err := strconv.Atoi(strings.ReplaceAll(value, ",", ""))
		if err != nil || n <= 0 || (most > 0 && n > most) {
			return 0, fmt.Errorf("%s is a number above 0%s, or off; not %q", flag, map[bool]string{true: fmt.Sprintf(" up to %d", most), false: ""}[most > 0], value)
		}
		return n, nil
	}
	if len(args)%2 != 0 {
		return usage
	}
	local := ""
	for i := 0; i < len(args); i += 2 {
		value := strings.TrimSpace(args[i+1])
		var err error
		switch args[i] {
		case "--country":
			if value == "off" {
				f.Country = ""
			} else if country := strings.ToUpper(value); appWebCountryPattern.MatchString(country) {
				f.Country = country
			} else {
				return fmt.Errorf("--country is a two-letter country code, such as GB, or off; not %q", value)
			}
		case "--monthly-credits":
			f.MonthlyCredits, err = number(args[i], value, 0)
		case "--app-warn":
			f.AppWarnPercent, err = number(args[i], strings.TrimSuffix(value, "%"), 100)
		case "--warn-credits":
			f.WarnCredits, err = number(args[i], value, 0)
		case "--warn-left":
			f.WarnLeft, err = number(args[i], value, 0)
		case "--local":
			if value != "on" && value != "off" && value != "update" {
				return errors.New("--local is on, off, or update")
			}
			local = value
		case "--local-countries":
			f.LocalCountries = nil
			for _, code := range strings.Split(value, ",") {
				code = strings.ToUpper(strings.TrimSpace(code))
				if code == "" || code == "OFF" {
					continue
				}
				if !appWebCountryPattern.MatchString(code) {
					return fmt.Errorf("--local-countries are two-letter country codes, such as SE,GB; not %q", code)
				}
				f.LocalCountries = append(f.LocalCountries, code)
			}
		default:
			return usage
		}
		if err != nil {
			return err
		}
	}
	switch local {
	case "update":
		if len(args) != 2 {
			return errors.New("--local update goes alone")
		}
		if !f.Local {
			return errors.New("the web box is off; hi server firecrawl --local on --local-countries <code> turns it on")
		}
		version, err := appWebBoxUpdate(f.localVersion(), stdout, stdout)
		if err != nil {
			return err
		}
		// The build took minutes: keep what changed in the meantime.
		settings = loadAppsSettings()
		if settings.Firecrawl == nil {
			return errors.New("the web box was turned off during the update")
		}
		f = *settings.Firecrawl
		f.LocalVersion = version
	case "on":
		if len(f.LocalCountries) == 0 {
			return errors.New("say which countries' prices this machine sees, such as --local-countries SE: shops show prices by the visitor's country, and Firecrawl Local reads from this machine's address")
		}
		if err := appWebBoxOn(f.localVersion(), false, stdout, stdout); err != nil {
			return err
		}
		f.Local = true
	case "off":
		appWebBoxOff()
		f.Local = false
	}
	if len(args) > 0 {
		if reflect.DeepEqual(f, appsFirecrawl{}) {
			settings.Firecrawl = nil
		} else {
			settings.Firecrawl = &f
		}
		if err := saveAppsSettings(settings); err != nil {
			return err
		}
	}
	// The command ends before a read in the background would: it asks
	// crates.io now, so it can say a newer Firecrawl Local is out.
	if machineFirecrawl().Local {
		cachedWebLocalNewest(true)
	}
	printFirecrawlView(firecrawlViewOf(time.Now()), stdout)
	return nil
}

func printFirecrawlView(v firecrawlView, stdout io.Writer) {
	off := func(n int, text string) string {
		if n <= 0 {
			return "off"
		}
		return text
	}
	fmt.Fprintf(stdout, "Country for apps:      %s\n", firstNonEmpty(v.Settings.Country, "none (each app sets its own)"))
	fmt.Fprintf(stdout, "Credits for each app:  %s a month\n", appCount(v.MonthlyCredits))
	fmt.Fprintf(stdout, "An app's ops channel:  at %d%% of its credits, and at 100%%\n", v.AppWarnPercent)
	fmt.Fprintf(stdout, "Server's ops channel:  all apps past a month's credits: %s; a key with few left at Firecrawl: %s\n",
		off(v.Settings.WarnCredits, appCount(v.Settings.WarnCredits)), off(v.Settings.WarnLeft, "below "+appCount(v.Settings.WarnLeft)))
	if len(v.Keys) == 0 {
		fmt.Fprintln(stdout, "Keys:                  none (hi server vault shared set firecrawl)")
	}
	for _, key := range v.Keys {
		left := "Firecrawl's count unknown"
		switch {
		case key.Account.Error != "":
			left = key.Account.Error
		case key.Account.Remaining != nil:
			left = appCount(*key.Account.Remaining) + " credits left at Firecrawl"
			if key.Account.Plan != nil {
				left += " of " + appCount(*key.Account.Plan)
			}
		}
		fmt.Fprintf(stdout, "Key shared/%s:  %s; used by %s\n", key.Name, left, firstNonEmpty(strings.Join(key.Used, ", "), "no app"))
	}
	if v.Local != nil {
		state := "off"
		if v.Local.On {
			state = "on, Firecrawl Local " + v.Local.Version
			if v.Local.Update {
				state += " (" + v.Local.Newest + " is out: hi server firecrawl --local update)"
			}
			if v.Local.Problem != "" {
				state = "on, but " + v.Local.Problem
			}
		}
		fmt.Fprintf(stdout, "Web box (local):       %s; for apps reading from %s; %s reads this month at no credits\n",
			state, firstNonEmpty(strings.Join(v.Local.Countries, ", "), "no country"), appCount(v.Local.Reads))
	}
	fmt.Fprintf(stdout, "This month:            %s credits\n", appCount(v.Total))
	for _, app := range v.Apps {
		if app.Key == "" {
			continue
		}
		fmt.Fprintf(stdout, "  %-20s %s of %s, from %s; %d reads local, %d cloud\n", app.Name, appCount(app.Spent), appCount(app.Limit), firstNonEmpty(app.Country, "the US"), app.LocalReads, app.CloudReads)
	}
}

// firecrawlRoutes are the admin page's Firecrawl: the view, and changes
// made with the same hi commands an admin types.
func (s *adminServer) firecrawlRoutes(mux *http.ServeMux, reply func(http.ResponseWriter, int, any),
	decode func(http.ResponseWriter, *http.Request, any) bool,
	signedIn func(func(http.ResponseWriter, *http.Request, adminPerson)) http.HandlerFunc) {
	failure := replyError
	mux.HandleFunc("GET /api/firecrawl", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		reply(w, http.StatusOK, firecrawlViewOf(time.Now()))
	}))
	mux.HandleFunc("POST /api/firecrawl", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		var change struct {
			What           string `json:"what"` // settings, app, on, off, obey
			App            string `json:"app"`
			Key            string `json:"key"`
			Host           string `json:"host"`
			Country        string `json:"country"`
			MonthlyCredits string `json:"monthly_credits"`
			AppWarn        string `json:"app_warn"`
			WarnCredits    string `json:"warn_credits"`
			WarnLeft       string `json:"warn_left"`
			Local          string `json:"local"`
			LocalCountries string `json:"local_countries"`
		}
		if !decode(w, r, &change) {
			return
		}
		if change.App != "" && !appNamePattern.MatchString(change.App) {
			failure(w, http.StatusNotFound, errors.New("no such app"))
			return
		}
		flag := func(args []string, name, value string) []string {
			if value = strings.TrimSpace(value); value != "" {
				args = append(args, name, value)
			}
			return args
		}
		var args []string
		var said string
		switch change.What {
		case "settings":
			args = []string{"server", "firecrawl"}
			args = flag(args, "--country", change.Country)
			args = flag(args, "--monthly-credits", change.MonthlyCredits)
			args = flag(args, "--app-warn", change.AppWarn)
			args = flag(args, "--warn-credits", change.WarnCredits)
			args = flag(args, "--warn-left", change.WarnLeft)
			args = flag(args, "--local-countries", change.LocalCountries)
			said = "changed the apps' Firecrawl settings"
		case "local":
			// Building the web box takes minutes: a job, as a backup is.
			if change.Local != "on" && change.Local != "off" && change.Local != "update" {
				failure(w, http.StatusBadRequest, errors.New("local is on, off, or update"))
				return
			}
			args = flag([]string{"server", "firecrawl", "--local", change.Local}, "--local-countries", change.LocalCountries)
			if change.Local == "update" {
				args = []string{"server", "firecrawl", "--local", "update"}
			}
			if change.Local != "off" {
				title, did := "Turn on the web box (Firecrawl Local)", "turned on the web box"
				if change.Local == "update" {
					title, did = "Update the web box (Firecrawl Local)", "updated the web box"
				}
				job, err := s.startJob(adminJob{Title: title, By: admin.Name, Args: args})
				if err != nil {
					failure(w, http.StatusInternalServerError, err)
					return
				}
				adminRecord(admin.Name, "", did)
				reply(w, http.StatusOK, map[string]any{"job": job})
				return
			}
			said = "turned off the web box"
		case "app":
			args = []string{"app", "firecrawl", change.App}
			args = flag(args, "--country", change.Country)
			args = flag(args, "--monthly-credits", change.MonthlyCredits)
			said = "changed the app's Firecrawl settings"
		case "on":
			name, ok := appSharedName("shared/" + strings.TrimPrefix(change.Key, "shared/"))
			if !ok {
				failure(w, http.StatusBadRequest, errors.New("which shared key?"))
				return
			}
			if grant := loadVaultShared()[name]; grant == nil || !slices.Contains(grant.Apps, change.App) {
				if !admin.Org {
					failure(w, http.StatusForbidden, errors.New("the server's admins share its keys with apps"))
					return
				}
				if _, err := vaultSharedGive(name, []string{change.App}, false, admin.orgName()); err != nil {
					failure(w, http.StatusBadRequest, err)
					return
				}
			}
			args = []string{"app", "key", change.App, "firecrawl", "--from", "shared/" + name}
			args = flag(args, "--country", change.Country)
			said = "gave the app Firecrawl with shared/" + name
		case "off":
			args = []string{"app", "key", change.App, "firecrawl", "--unset"}
			said = "stopped the app's Firecrawl reads"
		case "obey":
			args = []string{"app", "firecrawl", change.App, "--obey-robots", change.Host}
			said = "made the app follow " + change.Host + "'s robots.txt again"
		default:
			failure(w, http.StatusBadRequest, errors.New("settings, local, app, on, off, or obey"))
			return
		}
		if change.What != "settings" && change.What != "local" && change.App == "" {
			failure(w, http.StatusBadRequest, errors.New("which app?"))
			return
		}
		text, err := adminRunHi(s.hi, admin.Name, "", args...)
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		adminRecord(admin.Name, change.App, said)
		reply(w, http.StatusOK, map[string]any{"text": text, "view": firecrawlViewOf(time.Now())})
	}))
}

// webActor is who changed an app's web settings: the admin page's
// admin, or the machine's user.
func webActor() string {
	return firstNonEmpty(os.Getenv(adminByEnv), vaultActor())
}
