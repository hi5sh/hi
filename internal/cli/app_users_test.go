package cli

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// usersTestChannel is the fake channel with Slack user groups.
type usersTestChannel struct {
	*fakeAppChannel
	groups   map[string][]string
	asked    atomic.Int32
	inactive map[string]bool // deactivated, still listed in the channel
	guests   map[string]bool
	listed   atomic.Int32
}

func (c *usersTestChannel) userGroups() (map[string][]string, error) {
	c.asked.Add(1)
	return c.groups, nil
}

func (c *usersTestChannel) memberIDs(channel string) ([]string, error) {
	c.listed.Add(1)
	return []string{"U1", "U2", "U07ANNA01", "U07GONE01"}, nil
}

func (c *usersTestChannel) userActive(user string) (bool, bool, error) {
	return !c.inactive[user], c.guests[user], nil
}

// relayWithUsers is a team's internal relay with the app's sign-in: on
// while *on, letting in the keys in who. The helper is on while the file
// it returns exists; it starts off.
func relayWithUsers(t *testing.T, on *atomic.Bool, who map[string]netExposeIdentity) (*httptest.Server, string) {
	t.Helper()
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "app "+r.URL.Path+" email="+r.Header.Get(netExposeEmailHeader)+" name="+r.Header.Get(netExposeNameHeader)+
			" groups="+r.Header.Get(netExposeGroupsHeader)+" level="+r.Header.Get(netExposeLevelHeader)+" cookie="+r.Header.Get("Cookie"))
	}))
	t.Cleanup(app.Close)
	socket := filepath.Join(shortTempDir(t), "web.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	helperServer := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "helper "+r.URL.Path+" email="+r.Header.Get(netExposeEmailHeader)+" user="+r.Header.Get(netExposeUserHeader))
	})}
	go helperServer.Serve(listener)
	t.Cleanup(func() { helperServer.Close() })
	helperOn := filepath.Join(t.TempDir(), "preview.helper") // missing: the helper is off
	helper := &netExposeHelper{
		Routes: []netExposeRoute{
			{Prefix: appHelperPrefix, Socket: socket},
			{Prefix: netExposeSignInPath, Socket: socket, Always: true},
			{Prefix: netExposeSignOutPath, Socket: socket, Always: true},
			{Prefix: appDocsPrefix, Socket: socket, Always: true},
			{Prefix: appHelperPrefix + "api/email", Socket: socket, Always: true},
			{Prefix: appHelperPrefix + "api/email/", Socket: socket, Always: true},
		},
		Inject: appHelperPrefix + "helper.js", InjectIf: helperOn, Plain: true,
		Users: on.Load,
		Who: func(key string) (netExposeIdentity, bool) {
			identity, ok := who[key]
			return identity, ok
		},
	}
	relay := httptest.NewServer(newNetExposeRelayTo(func() string { return app.URL }, "", time.Time{}, io.Discard, helper, nil))
	t.Cleanup(relay.Close)
	return relay, helperOn
}

func TestAppUsersRelayGate(t *testing.T) {
	key := "abcdefghijklmnopqrstuvwxyz0123456789_-ANNA1"
	ended := "abcdefghijklmnopqrstuvwxyz0123456789_-ENDED"
	var on atomic.Bool
	relay, helperOn := relayWithUsers(t, &on, map[string]netExposeIdentity{
		key: {Email: "anna@example.com", Name: "Anna Öberg", Groups: []string{"buyers", "quality"}, Level: appLevelUser},
	})

	// Off: everyone reaches the app, and nobody tells it who they are.
	if _, body := fetchPage(t, relay.URL+"/orders", "document", netExposeEmailHeader, "evil@example.com", netExposeLevelHeader, "owner"); body != "app /orders email= name= groups= level= cookie=" {
		t.Fatal("off:", body)
	}

	on.Store(true)
	// A page load with no sign-in goes to the sign-in page, keeping where
	// it was going; so does a page in the dev page's Preview.
	for _, dest := range []string{"document", "iframe"} {
		response, _ := fetchPage(t, relay.URL+"/orders?tab=2", dest)
		if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/__hi/sign-in?next=%2Forders%3Ftab%3D2" {
			t.Fatal(dest, response.Status, response.Header)
		}
	}
	// Anything else gets 401, and the header can't be faked past it.
	response, body := fetchPage(t, relay.URL+"/api/orders", "empty", netExposeEmailHeader, "evil@example.com")
	if response.StatusCode != http.StatusUnauthorized || response.Header.Get("X-Hi-Sign-In") != netExposeSignInPath || strings.Contains(body, "app ") {
		t.Fatal(response.Status, body)
	}
	// An ended key, or one hi never made, is no sign-in.
	if response, _ := fetchPage(t, relay.URL+"/orders", "document", "Cookie", netExposeAppCookie+"="+ended); response.StatusCode != http.StatusSeeOther {
		t.Fatal("an ended key got in:", response.Status)
	}
	// The sign-in page and its link by Slack or email answer without one,
	// with the helper off.
	if _, body := fetchPage(t, relay.URL+"/__hi/sign-in?next=%2F", "document"); body != "helper /__hi/sign-in email= user=" {
		t.Fatal("the sign-in page:", body)
	}
	if _, body := fetchPage(t, relay.URL+"/__hi/api/email/code", "empty"); body != "helper /__hi/api/email/code email= user=" {
		t.Fatal("the code:", body)
	}
	if _, body := fetchPage(t, relay.URL+"/__hi/sign-out", "document"); body != "helper /__hi/sign-out email= user=" {
		t.Fatal("signing out:", body)
	}
	// The rest of /__hi/ is the app's while the helper is off, so it signs
	// in; hi's own paths, the helper's and /docs/, sign in too.
	if response, _ := fetchPage(t, relay.URL+"/__hi/api/status", "empty"); response.StatusCode != http.StatusUnauthorized {
		t.Fatal("/__hi/api/status with the helper off:", response.Status)
	}
	writeTestFile(t, helperOn, "", 0o600)
	for _, path := range []string{"/__hi/api/status", "/__hi/api/help", "/docs/"} {
		if response, body := fetchPage(t, relay.URL+path, "empty"); response.StatusCode != http.StatusUnauthorized {
			t.Fatal(path, "without a sign-in:", response.Status, body)
		}
	}
	if response, _ := fetchPage(t, relay.URL+"/docs/", "document"); response.StatusCode != http.StatusSeeOther {
		t.Fatal("/docs/ page load without a sign-in:", response.Status)
	}
	// Signed in, they answer, and hi's routes know the person by the
	// app's cookie alone.
	if _, body := fetchPage(t, relay.URL+"/__hi/api/status", "empty", "Cookie", netExposeAppCookie+"="+key); body != "helper /__hi/api/status email=anna@example.com user="+key {
		t.Fatal("the helper, signed in:", body)
	}
	os.Remove(helperOn)

	// The link's key signs in: a cookie for the whole address, Lax, and
	// one for hi's routes, as before.
	response, _ = fetchPage(t, relay.URL+"/orders?hi_user="+key, "document")
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/orders" {
		t.Fatal(response.Status, response.Header)
	}
	var app *http.Cookie
	for _, cookie := range response.Cookies() {
		if cookie.Name == netExposeAppCookie {
			app = cookie
		}
	}
	if app == nil || app.Value != key || app.Path != "/" || !app.HttpOnly || app.Secure || app.SameSite != http.SameSiteLaxMode {
		t.Fatalf("%+v", response.Cookies())
	}
	// Signed in, the app hears who it is from the relay alone, and never
	// sees the key; its own cookies go on.
	_, body = fetchPage(t, relay.URL+"/orders", "document", "Cookie", "session=s; "+netExposeAppCookie+"="+key,
		netExposeEmailHeader, "evil@example.com", netExposeGroupsHeader, "admins")
	if body != "app /orders email=anna@example.com name=Anna%20%C3%96berg groups=buyers,quality level=user cookie=session=s" {
		t.Fatal(body)
	}
	if _, body := fetchPage(t, relay.URL+"/api/orders", "empty", "Cookie", netExposeAppCookie+"="+key); !strings.HasPrefix(body, "app /api/orders email=anna@example.com") {
		t.Fatal(body)
	}
	// hi's routes never get the person's identity headers from outside.
	if _, body := fetchPage(t, relay.URL+"/__hi/sign-in", "document", netExposeEmailHeader, "evil@example.com"); body != "helper /__hi/sign-in email= user=" {
		t.Fatal(body)
	}

	// Off again: the app's own way, and the cookie still never reaches it.
	on.Store(false)
	if _, body := fetchPage(t, relay.URL+"/orders", "document", "Cookie", netExposeAppCookie+"="+key); body != "app /orders email= name= groups= level= cookie=" {
		t.Fatal(body)
	}
}

// A public relay has no sign-in: it sets no app cookie, and still takes
// faked identity headers away.
func TestAppUsersPublicRelayUnchanged(t *testing.T) {
	relay, _ := relayWithHelper(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "app email="+r.Header.Get(netExposeEmailHeader)+" level="+r.Header.Get(netExposeLevelHeader))
	}))
	key := "abcdefghijklmnopqrstuvwxyz0123456789_-ANNA1"
	response, _ := fetchPage(t, relay.URL+"/?hi_user="+key, "document")
	for _, cookie := range response.Cookies() {
		if cookie.Name == netExposeAppCookie {
			t.Fatal("a public relay set the app's cookie")
		}
	}
	if _, body := fetchPage(t, relay.URL+"/x", "", netExposeEmailHeader, "evil@example.com", netExposeLevelHeader, "owner"); body != "app email= level=" {
		t.Fatal(body)
	}
}

// Each address's rule: the people with a level always; the channel's
// members or the workspace's only as the owners chose, and
// only where they chose it.
func TestAppUsersWhoMay(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	channel := &usersTestChannel{fakeAppChannel: &fakeAppChannel{}, groups: map[string][]string{"buyers": {"U07GROUP1"}, "quality": {"U07GROUP1", "U07ANNA01"}}}
	b.channel = channel
	config, _ := loadApp("payments")
	config.Contributors = []string{"U07CONTRIB"}
	saveApp(config)
	both := func(rule *appUsersRule) {
		appSetUsersRule(&config, appSlotPreview, rule)
		appSetUsersRule(&config, appSlotProduction, rule)
	}

	if b.usersOn(appSlotPreview) || b.usersOn(appSlotProduction) {
		t.Fatal("on by default")
	}
	if level := b.usersLevel(config, appSlotProduction, "U07OWNER1"); level != appLevelOwner {
		t.Fatal(level)
	}
	if level := b.usersLevel(config, appSlotProduction, "U07ANNA01"); level != "" {
		t.Fatal("off, the channel let someone in:", level)
	}

	both(&appUsersRule{Who: appUsersApp})
	if level := b.usersLevel(config, appSlotProduction, "U07ANNA01"); level != "" {
		t.Fatal("team, the channel let someone in:", level)
	}
	if level := b.usersLevel(config, appSlotProduction, "U07CONTRIB"); level != appLevelContributor {
		t.Fatal(level)
	}
	both(&appUsersRule{Who: appUsersChannel})
	if level := b.usersLevel(config, appSlotProduction, "U07ANNA01"); level != appLevelUser {
		t.Fatal("the channel's member:", level)
	}
	// Someone deactivated in Slack is out, though the channel lists them.
	channel.inactive = map[string]bool{"U07GONE01": true}
	if level := b.usersLevel(config, appSlotProduction, "U07GONE01"); level != "" {
		t.Fatal("a deactivated member:", level)
	}
	if listed := channel.listed.Load(); listed != 1 {
		t.Fatal("the channel's members listed", listed, "times")
	}
	if level := b.usersLevel(config, appSlotProduction, "U07GROUP1"); level != "" {
		t.Fatal("not in the channel:", level)
	}
	// Anyone in the workspace, but its guests and the deactivated.
	both(&appUsersRule{Who: appUsersWorkspace})
	channel.guests = map[string]bool{"U07GUEST1": true}
	if level := b.usersLevel(config, appSlotProduction, "U07ELSE01"); level != appLevelUser {
		t.Fatal("the workspace's member:", level)
	}
	if level := b.usersLevel(config, appSlotProduction, "U07GUEST1"); level != "" {
		t.Fatal("a guest:", level)
	}
	if level := b.usersLevel(config, appSlotProduction, "U07GONE01"); level != "" {
		t.Fatal("deactivated:", level)
	}
	// People and groups chosen by name, and nobody beside them. A guest who
	// was chosen is in: someone meant them.
	both(&appUsersRule{Who: appUsersChosen, People: []appUsersPerson{{ID: "U07ELSE01"}, {ID: "U07GUEST1"}, {ID: "U07GONE01"}}, Groups: []string{"quality"}})
	for id, want := range map[string]string{"U07ELSE01": appLevelUser, "U07GUEST1": appLevelUser, "U07GROUP1": appLevelUser, "U07ANNA01": appLevelUser, "U07GONE01": "", "U07OTHER1": "", "U07CONTRIB": appLevelContributor, "U07OWNER1": appLevelOwner} {
		if level := b.usersLevel(config, appSlotProduction, id); level != want {
			t.Errorf("chosen, %s: %q, not %q", id, level, want)
		}
	}
	both(&appUsersRule{Who: appUsersChosen, Groups: []string{"buyers"}})
	if level := b.usersLevel(config, appSlotProduction, "U07ANNA01"); level != "" {
		t.Fatal("not in the group:", level)
	}
	both(&appUsersRule{Who: appUsersWorkspace})
	// Each address its own: Stage the team's, production the workspace's.
	appSetUsersRule(&config, appSlotPreview, &appUsersRule{Who: appUsersApp})
	if level := b.usersLevel(config, appSlotPreview, "U07ELSE01"); level != "" {
		t.Fatal("Stage let in someone with no level:", level)
	}
	if level := b.usersLevel(config, appSlotProduction, "U07ELSE01"); level != appLevelUser {
		t.Fatal("production:", level)
	}
	if !b.usersMayAny(config, "U07ELSE01") {
		t.Fatal("may use neither")
	}
	// No sign-in on both is no setting at all.
	both(nil)
	if config.Users != nil {
		t.Fatalf("%+v", config.Users)
	}
}

// hi 2.6.297's one rule reads as the same rule on both addresses.
func TestAppUsersOldSetting(t *testing.T) {
	for _, test := range []struct {
		users appUsers
		want  string
	}{
		{appUsers{}, "team"},
		{appUsers{Channel: true, Groups: []string{"buyers"}}, "channel"},
		{appUsers{Groups: []string{"buyers"}}, "team"},
	} {
		config := appConfig{Users: &test.users}
		for _, slot := range []string{appSlotPreview, appSlotProduction} {
			rule := appUsersRuleFor(config, slot)
			if got := rule.Who; got != test.want {
				t.Errorf("%+v %s: %s", test.users, slot, got)
			}
		}
	}
	// hi 2.6.300's groups rule is no more: it reads as the team's.
	var kept appConfig
	json.Unmarshal([]byte(`{"users":{"production":{"who":"groups","groups":["buyers"]},"preview":{"who":"channel"}}}`), &kept)
	if appUsersRuleFor(kept, appSlotProduction).Who != appUsersApp || appUsersRuleFor(kept, appSlotPreview).Who != appUsersChannel {
		t.Fatalf("%+v %+v", appUsersRuleFor(kept, appSlotProduction), appUsersRuleFor(kept, appSlotPreview))
	}
	// A new rule for one address keeps the other's.
	config := appConfig{Users: &appUsers{Channel: true}}
	appSetUsersRule(&config, appSlotProduction, &appUsersRule{Who: appUsersWorkspace})
	if config.Users.Channel || appUsersRuleFor(config, appSlotPreview).Who != appUsersChannel || appUsersRuleFor(config, appSlotProduction).Who != appUsersWorkspace {
		t.Fatalf("%+v", config.Users)
	}
}

// The relay's person: the key's, with their email, name, groups, and
// level, while the address's rule lets them in.
func TestAppUsersWho(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	b.channel = &usersTestChannel{fakeAppChannel: &fakeAppChannel{}, groups: map[string][]string{"buyers": {"U07ANNA01"}, "quality": {"U07ANNA01", "U07BO0001"}, "other": {"U07BO0001"}}}
	saved := appSlackUserEmail
	appSlackUserEmail = func(token, id string) (string, string) { return strings.ToLower(id) + "@example.com", "" }
	t.Cleanup(func() { appSlackUserEmail = saved })
	writeTestFile(t, filepath.Join(appDir("payments"), "secrets.json"), `{"slack_bot_token":"xoxb-test"}`, 0o600)
	key := "abcdefghijklmnopqrstuvwxyz0123456789_-ANNA1"
	now := time.Now().UTC()
	saveAppPeople("payments", appPeopleFile{Keys: []appPersonKey{
		{Key: key, User: "U07ANNA01", Name: "Anna", Made: now, Ends: now.Add(time.Hour)},
		{Key: key + "X", User: "U07ANNA01", Name: "Anna", Made: now.Add(-time.Hour), Ends: now.Add(-time.Minute)},
	}})

	if _, ok := b.usersWho(appSlotProduction, key); ok {
		t.Fatal("let in while the sign-in is off")
	}
	config, _ := loadApp("payments")
	appSetUsersRule(&config, appSlotProduction, &appUsersRule{Who: appUsersChannel})
	appSetUsersRule(&config, appSlotPreview, &appUsersRule{Who: appUsersApp})
	saveApp(config)
	if !b.usersOn(appSlotProduction) || !b.usersOn(appSlotPreview) {
		t.Fatal("not on")
	}
	who, ok := b.usersWho(appSlotProduction, key)
	if !ok || who.Email != "u07anna01@example.com" || who.Name != "Anna" || who.Level != appLevelUser || strings.Join(who.Groups, ",") != "buyers,quality" {
		t.Fatalf("%+v %v", who, ok)
	}
	if _, ok := b.usersWho(appSlotPreview, key); ok {
		t.Fatal("Stage, the team's alone, let in one of the app's users")
	}
	if _, ok := b.usersWho(appSlotProduction, key+"X"); ok {
		t.Fatal("an ended key let in")
	}
	if _, ok := b.usersWho(appSlotProduction, "nobody-made-this-key-0123456789"); ok {
		t.Fatal("an unknown key let in")
	}
	// Without an email the app can't know them: nobody.
	appSlackUserEmail = func(token, id string) (string, string) { return "", "" }
	b.users = appUsersState{}
	if who, ok := b.usersWho(appSlotProduction, key); ok {
		t.Fatalf("let in with no email: %+v", who)
	}
}

// /hi for someone a rule lets in: the links of the addresses that let them
// in, which sign them in, and no Report or dev page; anyone else is told
// to ask the owners.
func TestAppUsersSlackLink(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	channel := &fakeAppChannel{}
	b.channel = channel
	os.MkdirAll(appDir("payments")+"/run", 0o700)
	saveAppSlot("payments", appPreview{Slot: appSlotPreview, Label: "dev", URL: "https://team-payments-ab12.example.net/?hi_key=K1", Expose: "team-payments"})
	saveAppSlot("payments", appPreview{Slot: appSlotProduction, Label: "v3", URL: "https://team-payments-prod.example.net/?hi_key=K2", Expose: "team-payments-prod"})
	b.exposed = func(name string) (netExposeState, bool) {
		return netExposeState{}, name == "team-payments" || name == "team-payments-prod"
	}
	config, _ := loadApp("payments")
	appSetUsersRule(&config, appSlotProduction, &appUsersRule{Who: appUsersApp})
	saveApp(config)
	if line, err := b.webLink("U07ANNA01", false); err != nil || !strings.Contains(line, "Ask its owners") {
		t.Fatal("someone the sign-in doesn't let in:", line, err)
	}
	appSetUsersRule(&config, appSlotProduction, &appUsersRule{Who: appUsersChannel})
	appSetUsersRule(&config, appSlotPreview, &appUsersRule{Who: appUsersApp})
	saveApp(config)
	line, err := b.webLink("U07ANNA01", false)
	if err != nil || !strings.Contains(line, "DM, Anna") {
		t.Fatal(line, err)
	}
	dm := channel.calls[len(channel.calls)-1]
	if !strings.Contains(dm, "They sign you in") || strings.Contains(dm, "Report") || strings.Contains(dm, "Dev page") ||
		!strings.Contains(dm, "team-payments-prod.example.net") || strings.Contains(dm, "team-payments-ab12") {
		t.Fatal("production's link alone:", dm)
	}
}

func TestAppUsersCommand(t *testing.T) {
	setupAppTest(t)
	newAppTestBroker(t)
	var out strings.Builder
	if err := appUsersCommand([]string{"payments"}, &out); err != nil || !strings.Contains(out.String(), "Stage: no sign-in") || !strings.Contains(out.String(), "Production: no sign-in") {
		t.Fatal(out.String(), err)
	}
	out.Reset()
	if err := appUsersCommand([]string{"payments", "production", "channel"}, &out); err != nil {
		t.Fatal(err)
	}
	if err := appUsersCommand([]string{"payments", "stage", "team"}, &out); err != nil {
		t.Fatal(err)
	}
	config, _ := loadApp("payments")
	if rule := appUsersRuleFor(config, appSlotProduction); rule == nil || rule.Who != appUsersChannel {
		t.Fatalf("%+v", rule)
	}
	if rule := appUsersRuleFor(config, appSlotPreview); rule == nil || rule.Who != appUsersApp {
		t.Fatalf("%+v", rule)
	}
	if !strings.Contains(out.String(), "Production: sign-in, for owners, developers, and contributors, and the members of the app's Slack channel") {
		t.Fatal(out.String())
	}
	for _, bad := range [][]string{{"payments", "production", "groups"}, {"payments", "production", "groups", "buyers"}, {"payments", "production", "everyone"}, {"payments", "dev", "team"}, {"payments", "production"}, {"payments", "both", "team", "extra"}} {
		if err := appUsersCommand(bad, &out); err == nil {
			t.Error("took", bad)
		}
	}
	out.Reset()
	if err := appUsersCommand([]string{"payments", "both", "workspace"}, &out); err != nil || strings.Count(out.String(), "everyone in the app's Slack workspace") != 2 {
		t.Fatal(out.String(), err)
	}
	if err := appUsersCommand([]string{"payments", "both", "off"}, &out); err != nil {
		t.Fatal(err)
	}
	if config, _ := loadApp("payments"); config.Users != nil {
		t.Fatal("still on")
	}
}

// appTestBook is a workspace to choose from.
func appTestBook(t *testing.T) *appUsersBook {
	t.Helper()
	book := &appUsersBook{
		people: func() ([]adminSlackPerson, error) {
			return []adminSlackPerson{{ID: "U07ANNA01", Name: "anna", RealName: "Anna Berg", Email: "anna@example.com"}, {ID: "U07BO0001", RealName: "Bo Lind", Email: "bo@example.com"}, {ID: "U07LINDA1", RealName: "Linda Holm"}}, nil
		},
		groups: func() ([]appUsersGroup, error) {
			return []appUsersGroup{{Handle: "sales", Name: "Sales team", Members: 12}, {Handle: "lab", Name: "The lab", Members: 1}}, nil
		},
	}
	was := appUsersBookOf
	appUsersBookOf = func(string) *appUsersBook { return book }
	t.Cleanup(func() { appUsersBookOf = was })
	return book
}

// People and groups are found by a part of a name, and only those that are
// there can be chosen.
func TestAppUsersBook(t *testing.T) {
	book := appTestBook(t)
	names := func(text string) string {
		found, err := book.find(text)
		if err != nil {
			t.Fatal(err)
		}
		var all []string
		for _, one := range found {
			all = append(all, one.Pick)
		}
		return strings.Join(all, " ")
	}
	for text, want := range map[string]string{"lind": "U07BO0001 U07LINDA1", "BERG": "U07ANNA01", "@sal": "@sales", "team": "@sales", "bo@": "U07BO0001", "inda": "U07LINDA1", "la": "@lab", "zz": "", " ": ""} {
		if got := names(text); got != want {
			t.Errorf("%q finds %q, not %q", text, got, want)
		}
	}
	rule, err := book.rule([]string{"@Sales,anna@example.com", "U07BO0001", "@sales"})
	if err != nil || rule.Who != appUsersChosen || len(rule.Groups) != 1 || len(rule.People) != 2 || rule.chosenText() != "@sales, Anna Berg and Bo Lind" {
		t.Fatalf("%+v %v", rule, err)
	}
	for _, bad := range [][]string{nil, {""}, {"@nobody"}, {"eve@example.com"}, {"U07NOBODY"}, {"Anna Berg"}, {"sales"}} {
		if rule, err := book.rule(bad); err == nil {
			t.Errorf("took %q: %+v", bad, rule)
		}
	}
	// Slack is away: what it said last counts, and with nothing said, nobody
	// can be chosen.
	book.people = func() ([]adminSlackPerson, error) { return nil, errors.New("rate_limited") }
	book.at = time.Now().Add(-time.Hour)
	if got := names("berg"); got != "U07ANNA01" {
		t.Fatal(got)
	}
	if _, err := (&appUsersBook{people: book.people, groups: book.groups}).rule([]string{"@sales"}); err == nil || !strings.Contains(err.Error(), "rate_limited") {
		t.Fatal(err)
	}
}

func TestAppUsersCommandChosen(t *testing.T) {
	setupAppTest(t)
	newAppTestBroker(t)
	appTestBook(t)
	var out strings.Builder
	if err := appUsersCommand([]string{"payments", "production", "chosen", "@sales,bo@example.com"}, &out); err != nil || !strings.Contains(out.String(), "Production: sign-in, for owners, developers, and contributors, and @sales and Bo Lind.") {
		t.Fatal(out.String(), err)
	}
	config, _ := loadApp("payments")
	if rule := appUsersRuleFor(config, appSlotProduction); rule == nil || !rule.names("U07BO0001") || appUsersRuleFor(config, appSlotPreview) != nil {
		t.Fatalf("%+v", config.Users)
	}
	for _, bad := range [][]string{{"payments", "production", "chosen"}, {"payments", "production", "chosen", "@nobody"}} {
		if err := appUsersCommand(bad, &out); err == nil {
			t.Error("took", bad)
		}
	}
}

// The sign-in page: only while the sign-in is on, and it goes back only to
// a page of this address.
func TestAppUsersSignInPage(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	page := b.usersSignInPage(appSlotProduction)
	get := func(target string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		page(recorder, httptest.NewRequest(http.MethodGet, target, nil))
		return recorder
	}
	if response := get("/__hi/sign-in?next=%2Forders"); response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/orders" {
		t.Fatal("off:", response.Code, response.Header())
	}
	config, _ := loadApp("payments")
	appSetUsersRule(&config, appSlotProduction, &appUsersRule{Who: appUsersChannel})
	saveApp(config)
	response := get("/__hi/sign-in?next=%2Forders%3Ftab%3D2")
	body := response.Body.String()
	if response.Code != http.StatusOK || !strings.Contains(body, "Sign in to payments (Production)") || !strings.Contains(body, "/hi payments") ||
		!strings.Contains(body, `const next = "/orders?tab=2";`) || !strings.Contains(response.Header().Get("Content-Security-Policy"), "script-src 'nonce-") {
		t.Fatal(response.Code, body)
	}
	if !strings.Contains(body, `if (name !== "hi_user")`) {
		t.Fatal("a next with a key would replace the new one:", body)
	}
	// "Send it by email" only once the machine's admins set up email; the
	// page says how a link may go (GET api/email).
	ways := func(flow mailSigninFlow) string {
		recorder := httptest.NewRecorder()
		flow.ways(recorder, httptest.NewRequest(http.MethodGet, "/__hi/api/email", nil))
		return strings.TrimSpace(recorder.Body.String())
	}
	if strings.Contains(body, "Send it by email") || !strings.Contains(body, "Send a link to my Slack") {
		t.Fatal("no email set up, and offered:", body)
	}
	if got := ways(b.slotMailFlow(appSlotProduction)); got != `{"email":false,"slack":false}` {
		t.Fatal(got)
	}
	if err := saveMailSettings(mailSettings{Host: "smtp.corp.example", Port: 587, Security: mailSecuritySTARTTLS, From: "hi@corp.example"}); err != nil {
		t.Fatal(err)
	}
	if body := get("/__hi/sign-in").Body.String(); !strings.Contains(body, `<button type="submit" data-via="email">Send it by email`) || strings.Contains(body, "Send a link to my Slack") {
		t.Fatal("email set up and no Slack: the email's button alone, as the first:", body)
	}
	if got := ways(mailSigninFlow{}); got != `{"email":true,"slack":false}` {
		t.Fatal(got)
	}
	os.MkdirAll(filepath.Dir(appDevPageStatePath("payments")), 0o700)
	writeTestFile(t, appDevPageStatePath("payments"), `{"url":"https://payments-dev.example.net/?hi_key=K"}`, 0o600)
	if policy := get("/__hi/sign-in").Header().Get("Content-Security-Policy"); !strings.Contains(policy, "frame-ancestors 'self' ") || !strings.Contains(policy, " https://payments-dev.example.net") {
		t.Fatal("the dev page's Preview can't show it:", policy)
	}
	// Someone signed in already goes on to the page.
	key := "abcdefghijklmnopqrstuvwxyz0123456789_-OWNER"
	now := time.Now().UTC()
	saveAppPeople("payments", appPeopleFile{Keys: []appPersonKey{{Key: key, User: "U07OWNER1", Name: "Owner", Made: now, Ends: now.Add(time.Hour)}}})
	request := httptest.NewRequest(http.MethodGet, "/__hi/sign-in?next=%2Forders", nil)
	request.Header.Set(netExposeUserHeader, key)
	signedIn := httptest.NewRecorder()
	page(signedIn, request)
	if signedIn.Code != http.StatusSeeOther || signedIn.Header().Get("Location") != "/orders" {
		t.Fatal("signed in:", signedIn.Code, signedIn.Header())
	}
	for _, next := range []string{"https://evil.example/", "//evil.example/", "/\\evil.example", "/__hi/sign-in?next=/x", "/__hi/sign-out"} {
		if body := get("/__hi/sign-in?next=" + url.QueryEscape(next)).Body.String(); !strings.Contains(body, `const next = "/";`) {
			t.Fatal(next, body)
		}
	}
}

// Signing out forgets the key in this browser, the app's cookie and hi's
// routes', and a page on another site can't do it.
func TestAppUsersSignOut(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	out := b.usersSignOut(appSlotProduction)
	request := httptest.NewRequest(http.MethodPost, "/__hi/sign-out", nil)
	request.Header.Set("Sec-Fetch-Site", "same-origin")
	request.Header.Set(netExposePlainHeader, "1")
	response := httptest.NewRecorder()
	out(response, request)
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/__hi/sign-in?out=1" {
		t.Fatal(response.Code, response.Header())
	}
	forgot := map[string]bool{}
	for _, cookie := range response.Result().Cookies() {
		if cookie.MaxAge < 0 && !cookie.Secure {
			forgot[cookie.Name+" "+cookie.Path] = true
		}
	}
	if !forgot["hi_app /"] || !forgot["hi_user /__hi/"] || !forgot["hi_user /__hi/sign-in"] {
		t.Fatal(forgot)
	}
	request.Header.Set("Sec-Fetch-Site", "cross-site")
	response = httptest.NewRecorder()
	out(response, request)
	if response.Code != http.StatusForbidden || len(response.Result().Cookies()) != 0 {
		t.Fatal("a page on another site signed someone out:", response.Code)
	}
}

// Signing in by email or a Slack DM from the sign-in page: someone the
// sign-in lets in without a level is found by their Slack account.
func TestAppUsersByEmail(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	b.channel = &fakeAppChannel{}
	writeTestFile(t, filepath.Join(appDir("payments"), "secrets.json"), `{"slack_bot_token":"xoxb-test"}`, 0o600)
	saved := appSlackUserByEmail
	appSlackUserByEmail = func(token, email string) (string, string) {
		if email == "anna@example.com" {
			return "U07ANNA01", "Anna"
		}
		return "", ""
	}
	t.Cleanup(func() { appSlackUserByEmail = saved })
	config, _ := loadApp("payments")
	if who, _ := b.usersWhoByEmail(config, appSlotProduction, "anna@example.com"); who != "" {
		t.Fatal("off, someone without a level:", who)
	}
	appSetUsersRule(&config, appSlotProduction, &appUsersRule{Who: appUsersChannel})
	if who, name := b.usersWhoByEmail(config, appSlotProduction, "anna@example.com"); who != "U07ANNA01" || name != "Anna" {
		t.Fatal(who, name)
	}
	if who, _ := b.usersWhoByEmail(config, appSlotPreview, "anna@example.com"); who != "" {
		t.Fatal("Stage has no sign-in, so no link for someone without a level:", who)
	}
	if who, _ := b.usersWhoByEmail(config, appSlotProduction, "bo@example.com"); who != "" {
		t.Fatal("someone Slack doesn't know:", who)
	}
	// The machine's people stay the ones with a level.
	key, err := b.mailSignedIn(config, mailSignin{Email: "anna@example.com", Who: "U07ANNA01", Name: "Anna"}, "Production")
	if err != nil || key.User != "U07ANNA01" {
		t.Fatal(key, err)
	}
	if _, known := loadMachinePeople().person("anna@example.com"); known {
		t.Fatal("one of the app's users joined the machine's people")
	}
}

// The dev page's Sign-in: the owners', a rule for each address; a change
// applies at once and the channel hears it.
func TestAppUsersDevPage(t *testing.T) {
	b := appTestDevPageWithDeveloper(t)
	b.running = func(string) bool { return true }
	channel := &fakeAppChannel{}
	b.channel = channel
	saveAppSecrets("payments", appSecrets{})
	handler := b.devPageHandler()
	appTestBook(t)
	for _, route := range []string{"GET api/signin", "GET api/signin/find", "POST api/signin"} {
		method, path, _ := strings.Cut(route, " ")
		if appDevDeveloperRoutes[method+" "+appDevPagePrefix+path] {
			t.Errorf("%s is a developer's", route)
		}
		if code, _ := appTestDevPageCall(t, handler, appTestDeveloperKey, method, path, map[string]any{"on": true}); code != http.StatusForbidden {
			t.Errorf("%s for a developer: %d", route, code)
		}
	}
	code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "GET", "api/signin", nil)
	if code != 200 || !strings.Contains(body, `"preview":{"who":"off"}`) || !strings.Contains(body, `"command":"/hi payments"`) {
		t.Fatal(code, body)
	}
	code, body = appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/signin", map[string]any{"slot": "production", "who": "workspace"})
	if code != 200 || !strings.Contains(body, "Production: sign-in") || !strings.Contains(body, `"production":{"who":"workspace"}`) || !strings.Contains(body, `"preview":{"who":"off"`) {
		t.Fatal(code, body)
	}
	if !b.usersOn(appSlotProduction) || b.usersOn(appSlotPreview) {
		t.Fatal("the relay doesn't see production's alone on")
	}
	// A sign-in rule is routine: the ops channel hears only of one
	// turned off.
	if len(channel.calls) != 0 {
		t.Fatal(channel.calls)
	}
	for _, bad := range []map[string]any{{"slot": "production", "who": "groups"}, {"slot": "dev", "who": "team"}, {"slot": "production", "who": "everyone"}} {
		if code, _ := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/signin", bad); code != http.StatusBadRequest {
			t.Error(bad, code)
		}
	}
	code, body = appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/signin", map[string]any{"slot": "preview", "who": "team"})
	if code != 200 || !strings.Contains(body, "Stage: sign-in, for owners, developers, and contributors.") {
		t.Fatal(code, body)
	}
	if code, body = appTestDevPageCall(t, handler, appTestOwnerKey, "GET", "api/signin/find?q=sal", nil); code != 200 || !strings.Contains(body, `{"pick":"@sales","name":"@sales","note":"group, 12 people"}`) {
		t.Fatal(code, body)
	}
	code, body = appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/signin", map[string]any{"slot": "production", "who": "chosen", "chosen": []string{"@sales", "U07BO0001"}})
	if code != 200 || !strings.Contains(body, `"production":{"who":"chosen","people":[{"id":"U07BO0001","name":"Bo Lind"}],"groups":["sales"]}`) {
		t.Fatal(code, body)
	}
	if code, _ := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/signin", map[string]any{"slot": "production", "who": "chosen"}); code != http.StatusBadRequest {
		t.Fatal("nobody chosen:", code)
	}
	calls := len(channel.calls)
	code, body = appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/signin", map[string]any{"slot": "production", "who": "off"})
	if code != 200 || !strings.Contains(body, "Production: no sign-in") || len(channel.calls) != calls+1 || !strings.Contains(channel.calls[calls], "turned the") {
		t.Fatal(code, body, channel.calls)
	}
	if config, _ := loadApp("payments"); appUsersRuleFor(config, appSlotProduction) != nil || appUsersRuleFor(config, appSlotPreview) == nil {
		t.Fatalf("%+v", config.Users)
	}
}
