package cli

import (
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
	*fakeTeamChannel
	groups   map[string][]string
	asked    atomic.Int32
	inactive map[string]bool // deactivated, still listed in the channel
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

func (c *usersTestChannel) userActive(user string) (bool, error) {
	return !c.inactive[user], nil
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

// Who may sign in: the people with a level always; the channel's members
// and the groups' only as the owners chose.
func TestAppUsersWhoMay(t *testing.T) {
	setupTeamTest(t)
	b := newTeamTestBroker(t)
	channel := &usersTestChannel{fakeTeamChannel: &fakeTeamChannel{}, groups: map[string][]string{"buyers": {"U07GROUP1"}, "quality": {"U07GROUP1", "U07ANNA01"}}}
	b.channel = channel
	config, _ := loadTeam("payments")
	config.Contributors = []string{"U07CONTRIB"}
	saveTeam(config)

	if b.usersOn() {
		t.Fatal("on by default")
	}
	if level := b.usersLevel(config, "U07OWNER1"); level != appLevelOwner {
		t.Fatal(level)
	}
	if level := b.usersLevel(config, "U07ANNA01"); level != "" {
		t.Fatal("off, the channel let someone in:", level)
	}

	config.Users = &appUsers{Channel: true}
	if level := b.usersLevel(config, "U07ANNA01"); level != appLevelUser {
		t.Fatal("the channel's member:", level)
	}
	// Someone deactivated in Slack is out, though the channel lists them.
	channel.inactive = map[string]bool{"U07GONE01": true}
	if level := b.usersLevel(config, "U07GONE01"); level != "" {
		t.Fatal("a deactivated member:", level)
	}
	if listed := channel.listed.Load(); listed != 1 {
		t.Fatal("the channel's members listed", listed, "times")
	}
	if level := b.usersLevel(config, "U07GROUP1"); level != "" {
		t.Fatal("no groups chosen:", level)
	}
	config.Users = &appUsers{Groups: []string{"buyers"}}
	if level := b.usersLevel(config, "U07GROUP1"); level != appLevelUser {
		t.Fatal("the group's member:", level)
	}
	if level := b.usersLevel(config, "U07ANNA01"); level != "" {
		t.Fatal("not in the group:", level)
	}
	if level := b.usersLevel(config, "U07CONTRIB"); level != appLevelContributor {
		t.Fatal(level)
	}
	// Slack is asked once in a while, not on every request.
	for i := 0; i < 5; i++ {
		b.usersLevel(config, "U07GROUP1")
	}
	if asked := channel.asked.Load(); asked != 1 {
		t.Fatal("Slack's groups asked", asked, "times")
	}
}

// The relay's person: the key's, with their email, name, groups, and
// level, while the sign-in lets them in.
func TestAppUsersWho(t *testing.T) {
	setupTeamTest(t)
	b := newTeamTestBroker(t)
	b.channel = &usersTestChannel{fakeTeamChannel: &fakeTeamChannel{}, groups: map[string][]string{"buyers": {"U07ANNA01"}, "quality": {"U07ANNA01", "U07BO0001"}, "other": {"U07BO0001"}}}
	saved := appSlackUserEmail
	appSlackUserEmail = func(token, id string) (string, string) { return strings.ToLower(id) + "@example.com", "" }
	t.Cleanup(func() { appSlackUserEmail = saved })
	writeTestFile(t, filepath.Join(appDir("payments"), "secrets.json"), `{"slack_bot_token":"xoxb-test"}`, 0o600)
	key := "abcdefghijklmnopqrstuvwxyz0123456789_-ANNA1"
	now := time.Now().UTC()
	saveTeamPeople("payments", appPeopleFile{Keys: []appPersonKey{
		{Key: key, User: "U07ANNA01", Name: "Anna", Made: now, Ends: now.Add(time.Hour)},
		{Key: key + "X", User: "U07ANNA01", Name: "Anna", Made: now.Add(-time.Hour), Ends: now.Add(-time.Minute)},
	}})

	if _, ok := b.usersWho(key); ok {
		t.Fatal("let in while the sign-in is off")
	}
	config, _ := loadTeam("payments")
	config.Users = &appUsers{Groups: []string{"buyers"}}
	saveTeam(config)
	if !b.usersOn() {
		t.Fatal("not on")
	}
	who, ok := b.usersWho(key)
	if !ok || who.Email != "u07anna01@example.com" || who.Name != "Anna" || who.Level != appLevelUser || strings.Join(who.Groups, ",") != "buyers,quality" {
		t.Fatalf("%+v %v", who, ok)
	}
	if _, ok := b.usersWho(key + "X"); ok {
		t.Fatal("an ended key let in")
	}
	if _, ok := b.usersWho("nobody-made-this-key-0123456789"); ok {
		t.Fatal("an unknown key let in")
	}
	// Without an email the app can't know them: nobody.
	appSlackUserEmail = func(token, id string) (string, string) { return "", "" }
	b.users = appUsersState{}
	if who, ok := b.usersWho(key); ok {
		t.Fatalf("let in with no email: %+v", who)
	}
}

// /hi for someone the sign-in lets in: the app's links, which sign them
// in, and no Report or dev page; anyone else is told to ask the owners.
func TestAppUsersSlackLink(t *testing.T) {
	setupTeamTest(t)
	b := newTeamTestBroker(t)
	channel := &fakeTeamChannel{}
	b.channel = channel
	os.MkdirAll(appDir("payments")+"/run", 0o700)
	saveTeamSlot("payments", appPreview{Slot: appSlotPreview, Label: "dev", URL: "https://team-payments-ab12.example.net/?hi_key=K1", Expose: "team-payments"})
	b.exposed = func(name string) (netExposeState, bool) { return netExposeState{}, name == "team-payments" }
	config, _ := loadTeam("payments")
	config.Users = &appUsers{Groups: []string{"buyers"}}
	saveTeam(config)
	if line, err := b.webLink("U07ANNA01", false); err != nil || !strings.Contains(line, "Ask its owners") {
		t.Fatal("someone the sign-in doesn't let in:", line, err)
	}
	config.Users = &appUsers{Channel: true}
	saveTeam(config)
	line, err := b.webLink("U07ANNA01", false)
	if err != nil || !strings.Contains(line, "DM, Anna") {
		t.Fatal(line, err)
	}
	dm := channel.calls[len(channel.calls)-1]
	if !strings.Contains(dm, "They sign you in") || strings.Contains(dm, "Report") || strings.Contains(dm, "Dev page") || !strings.Contains(dm, "hi_user=") {
		t.Fatal(dm)
	}
}

func TestAppUsersCommand(t *testing.T) {
	setupTeamTest(t)
	newTeamTestBroker(t)
	var out strings.Builder
	if err := appUsersCommand([]string{"payments"}, &out); err != nil || !strings.Contains(out.String(), "is off") {
		t.Fatal(out.String(), err)
	}
	out.Reset()
	if err := appUsersCommand([]string{"payments", "on", "--channel", "--group", "@Buyers,quality"}, &out); err != nil {
		t.Fatal(err)
	}
	config, _ := loadTeam("payments")
	if config.Users == nil || !config.Users.Channel || strings.Join(config.Users.Groups, ",") != "buyers,quality" {
		t.Fatalf("%+v", config.Users)
	}
	if !strings.Contains(out.String(), "the members of the app's Slack channel, @buyers, @quality") || !strings.Contains(out.String(), "usergroups:read") {
		t.Fatal(out.String())
	}
	if err := appUsersCommand([]string{"payments", "on", "--group", "bad group"}, &out); err == nil {
		t.Fatal("a handle with a space")
	}
	if err := appUsersCommand([]string{"payments", "on", "--everyone"}, &out); err == nil {
		t.Fatal("an unknown flag")
	}
	out.Reset()
	if err := appUsersCommand([]string{"payments", "off"}, &out); err != nil || !strings.Contains(out.String(), "is off") {
		t.Fatal(out.String(), err)
	}
	if config, _ := loadTeam("payments"); config.Users != nil {
		t.Fatal("still on")
	}
}

// The sign-in page: only while the sign-in is on, and it goes back only to
// a page of this address.
func TestAppUsersSignInPage(t *testing.T) {
	setupTeamTest(t)
	b := newTeamTestBroker(t)
	page := b.usersSignInPage(appSlotProduction)
	get := func(target string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		page(recorder, httptest.NewRequest(http.MethodGet, target, nil))
		return recorder
	}
	if response := get("/__hi/sign-in?next=%2Forders"); response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/orders" {
		t.Fatal("off:", response.Code, response.Header())
	}
	config, _ := loadTeam("payments")
	config.Users = &appUsers{Channel: true}
	saveTeam(config)
	response := get("/__hi/sign-in?next=%2Forders%3Ftab%3D2")
	body := response.Body.String()
	if response.Code != http.StatusOK || !strings.Contains(body, "Sign in to payments (Production)") || !strings.Contains(body, "/hi-payments") ||
		!strings.Contains(body, `const next = "/orders?tab=2";`) || !strings.Contains(response.Header().Get("Content-Security-Policy"), "script-src 'nonce-") {
		t.Fatal(response.Code, body)
	}
	if !strings.Contains(body, `if (name !== "hi_user")`) {
		t.Fatal("a next with a key would replace the new one:", body)
	}
	os.MkdirAll(filepath.Dir(appDevPageStatePath("payments")), 0o700)
	writeTestFile(t, appDevPageStatePath("payments"), `{"url":"https://payments-dev.example.net/?hi_key=K"}`, 0o600)
	if policy := get("/__hi/sign-in").Header().Get("Content-Security-Policy"); !strings.Contains(policy, "frame-ancestors 'self' ") || !strings.Contains(policy, " https://payments-dev.example.net") {
		t.Fatal("the dev page's Preview can't show it:", policy)
	}
	// Someone signed in already goes on to the page.
	key := "abcdefghijklmnopqrstuvwxyz0123456789_-OWNER"
	now := time.Now().UTC()
	saveTeamPeople("payments", appPeopleFile{Keys: []appPersonKey{{Key: key, User: "U07OWNER1", Name: "Owner", Made: now, Ends: now.Add(time.Hour)}}})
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
	setupTeamTest(t)
	b := newTeamTestBroker(t)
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
	setupTeamTest(t)
	b := newTeamTestBroker(t)
	b.channel = &fakeTeamChannel{}
	writeTestFile(t, filepath.Join(appDir("payments"), "secrets.json"), `{"slack_bot_token":"xoxb-test"}`, 0o600)
	saved := appSlackUserByEmail
	appSlackUserByEmail = func(token, email string) (string, string) {
		if email == "anna@example.com" {
			return "U07ANNA01", "Anna"
		}
		return "", ""
	}
	t.Cleanup(func() { appSlackUserByEmail = saved })
	config, _ := loadTeam("payments")
	if who, _ := b.usersWhoByEmail(config, "anna@example.com"); who != "" {
		t.Fatal("off, someone without a level:", who)
	}
	config.Users = &appUsers{Channel: true}
	if who, name := b.usersWhoByEmail(config, "anna@example.com"); who != "U07ANNA01" || name != "Anna" {
		t.Fatal(who, name)
	}
	if who, _ := b.usersWhoByEmail(config, "bo@example.com"); who != "" {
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

// groupsTestChannel lists Slack's user groups for the dev page's Sign-in,
// or fails as Slack does without usergroups:read.
type groupsTestChannel struct {
	*fakeTeamChannel
	missing bool
}

func (c *groupsTestChannel) userGroupList() ([]appUsersGroup, error) {
	if c.missing {
		return nil, errors.New("missing_scope")
	}
	return []appUsersGroup{{Handle: "buyers", Name: "Buyers", Members: 15}, {Handle: "quality", Name: "Quality", Members: 7}}, nil
}

// The dev page's Sign-in: the owners', with Slack's groups to pick from;
// a change applies at once and the channel hears it.
func TestAppUsersDevPage(t *testing.T) {
	b := appTestDevPageWithDeveloper(t)
	b.running = func(string) bool { return true }
	channel := &groupsTestChannel{fakeTeamChannel: &fakeTeamChannel{}}
	b.channel = channel
	saveTeamSecrets("payments", appSecrets{})
	handler := b.devPageHandler()
	for _, route := range []string{"GET api/signin", "POST api/signin"} {
		method, path, _ := strings.Cut(route, " ")
		if appDevDeveloperRoutes[method+" "+appDevPagePrefix+path] {
			t.Errorf("%s is a developer's", route)
		}
		if code, _ := appTestDevPageCall(t, handler, appTestDeveloperKey, method, path, map[string]any{"on": true}); code != http.StatusForbidden {
			t.Errorf("%s for a developer: %d", route, code)
		}
	}
	code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "GET", "api/signin", nil)
	if code != 200 || !strings.Contains(body, `"on":false`) || !strings.Contains(body, `{"handle":"buyers","name":"Buyers","members":15}`) || !strings.Contains(body, `"command":"/hi-payments"`) {
		t.Fatal(code, body)
	}
	code, body = appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/signin", map[string]any{"on": true, "channel": true, "groups": []string{"@Buyers", "buyers", " quality "}})
	if code != 200 || !strings.Contains(body, "Sign-in is on") || !strings.Contains(body, `"groups":["buyers","quality"]`) {
		t.Fatal(code, body)
	}
	if config, _ := loadTeam("payments"); config.Users == nil || !config.Users.Channel || strings.Join(config.Users.Groups, ",") != "buyers,quality" {
		t.Fatalf("%+v", config.Users)
	}
	if !b.usersOn() {
		t.Fatal("the relay doesn't see it on")
	}
	if posted := channel.calls[len(channel.calls)-1]; !strings.Contains(posted, ":shield:") || !strings.Contains(posted, "@buyers, @quality") {
		t.Fatal(posted)
	}
	if code, _ := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/signin", map[string]any{"on": true, "groups": []string{"two words"}}); code != http.StatusBadRequest {
		t.Fatal("a handle with a space:", code)
	}
	calls := len(channel.calls)
	code, body = appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/signin", map[string]any{"on": false})
	if code != 200 || !strings.Contains(body, "Sign-in is off") || len(channel.calls) != calls+1 {
		t.Fatal(code, body)
	}
	if config, _ := loadTeam("payments"); config.Users != nil {
		t.Fatal("still on")
	}
	// Without usergroups:read, the page says what an admin does.
	channel.missing = true
	if _, body := appTestDevPageCall(t, handler, appTestOwnerKey, "GET", "api/signin", nil); !strings.Contains(body, "usergroups:read") {
		t.Fatal(body)
	}
}
