package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slack-go/slack"
)

func slashText(t *testing.T, ts *testServer, user, text string) string {
	t.Helper()
	data, _ := json.Marshal(ts.server.bridge().slashResponse(slack.SlashCommand{UserID: user, Text: text}))
	return string(data)
}

// link links a Slack member to the device's user through /hi link and
// hi server slack link, as a person would.
func link(t *testing.T, ts *testServer, slackUser, user string) {
	t.Helper()
	reply := slashText(t, ts, slackUser, "link "+user)
	start := strings.Index(reply, "hi server slack link ")
	if start < 0 {
		t.Fatalf("/hi link: %s", reply)
	}
	code := reply[start+len("hi server slack link ") : start+len("hi server slack link ")+6]
	if code, stdout, stderr := runHi("connect", "slack", code); code != 0 || !strings.Contains(stdout, "Linked") {
		t.Fatalf("hi connect slack: %d %s%s", code, stdout, stderr)
	}
}

func TestSlackLinkIsProvenFromTheUsersOwnDevice(t *testing.T) {
	ts := newTestServer(t)
	fake := withSlack(t, ts)
	ts.connectAs(t, "carol", "staff")

	reply := slashText(t, ts, "UCAROL", "link bob")
	code := reply[strings.Index(reply, "hi server slack link ")+len("hi server slack link "):][:6]
	if status, _, stderr := runHi("connect", "slack", code); status == 0 || !strings.Contains(stderr, "asked for bob, not carol") {
		t.Fatalf("carol's device linked someone as bob: %d %s", status, stderr)
	}
	if status, _, stderr := runHi("connect", "slack", "ZZZZZZ"); status == 0 || !strings.Contains(stderr, "unknown or expired") {
		t.Fatalf("an unknown code: %d %s", status, stderr)
	}
	link(t, ts, "UCAROL", "carol")
	config, _ := loadSlackConfig(ts.dir)
	if config == nil || config.Links["UCAROL"] != "carol" {
		t.Fatalf("links: %+v", config)
	}
	ts.server.bridge().flush()
	posts, _, _, _ := fake.snapshot()
	if !strings.Contains(strings.Join(posts, "\n"), "now linked to *carol*") {
		t.Fatalf("no welcome message: %v", posts)
	}
	if reply := slashText(t, ts, "UCAROL", "unlink"); !strings.Contains(reply, "Unlinked") {
		t.Fatalf("/hi unlink: %s", reply)
	}
}

func TestLinkedUsersGetMessagesAndCanStopTheirOwn(t *testing.T) {
	ts := newTestServer(t)
	fake := withSlack(t, ts)
	ts.connectAs(t, "carol", "staff")
	link(t, ts, "UCAROL", "carol")

	runHi("compute", "up", "--on", "runpod", "--gpu", "l4", "--name", "mine", "--max", "1h", "--reason", "x", "--yes", "--no-wait")
	ts.server.bridge().handleInteraction(click("approve", ts.pending(t, "compute"), "UBOB"))
	eventually(t, ts, "a message to carol that it started", func() bool {
		posts, _, _, _ := fake.snapshot()
		return strings.Contains(strings.Join(posts, "\n"), "`mine`: Started on l4")
	})

	now := time.Now()
	ts.server.state.Leases["theirs"] = &serverLease{Name: "theirs", Provider: "runpod", User: "alice",
		Started: now, Deadline: now.Add(time.Hour)}
	ts.fake.instances["theirs"] = upRequest{name: "theirs"}
	ts.server.bridge().handleInteraction(click("stop", "theirs", "UCAROL"))
	if _, running := ts.server.state.Leases["theirs"]; !running {
		t.Fatal("carol stopped alice's machine")
	}
	ts.server.bridge().handleInteraction(click("stop", "mine", "UCAROL"))
	if _, running := ts.server.state.Leases["mine"]; running {
		t.Fatal("carol could not stop her own machine")
	}

	runHi("compute", "up", "--on", "runpod", "--gpu", "l4", "--name", "nope", "--max", "1h", "--reason", "x", "--yes", "--no-wait")
	ts.server.decide(ts.pending(t, "compute"), "bob", false, "", "too long")
	ts.server.bridge().flush()
	posts, _, _, _ := fake.snapshot()
	if !strings.Contains(strings.Join(posts, "\n"), "was denied by bob. Reason: too long") {
		t.Fatalf("no denial message: %v", posts)
	}
}

func TestAppHomeShowsEachPersonTheirOwnView(t *testing.T) {
	ts := liveFixture(t)
	fake := withSlack(t, ts)
	ts.connectAs(t, "carol", "staff")
	link(t, ts, "UCAROL", "carol")
	now := time.Now()
	ts.server.state.Leases["carols"] = &serverLease{Name: "carols", Provider: "runpod", Hardware: "l4", Rate: "$0.49/h",
		User: "carol", Started: now.Add(-time.Minute), Deadline: now.Add(time.Hour)}

	ts.server.bridge().publishHome("UBOB")
	approver := fake.home("UBOB")
	for _, want := range []string{"Now", "Waiting", "This month", "Devices", "train", "carols", `"action_id":"approve"`,
		`"action_id":"stop"`, "Community Cloud", "carol"} {
		if !strings.Contains(approver, want) {
			t.Fatalf("the approver's home is missing %q:\n%s", want, approver)
		}
	}
	ts.server.bridge().publishHome("UCAROL")
	mine := fake.home("UCAROL")
	if !strings.Contains(mine, "Your machines") || !strings.Contains(mine, "carols") || strings.Contains(mine, "train") ||
		strings.Contains(mine, `"action_id":"approve"`) {
		t.Fatalf("carol's home:\n%s", mine)
	}
	ts.server.bridge().publishHome("USTRANGER")
	if stranger := fake.home("USTRANGER"); !strings.Contains(stranger, "/hi link") || strings.Contains(stranger, "train") {
		t.Fatalf("a stranger's home:\n%s", stranger)
	}
}

func TestDevicesRecordTheirHiVersion(t *testing.T) {
	ts := newTestServer(t)
	ts.connectAs(t, "carol", "staff")
	rows := ts.server.deviceRows()
	if len(rows) != 1 || rows[0].Version != version || rows[0].LastSeen.IsZero() {
		t.Fatalf("devices: %+v", rows)
	}
}

func TestHomeSaysStartingForApprovedRequests(t *testing.T) {
	now := time.Now()
	snapshot := liveSnapshot{Now: now, Waiting: []liveRequest{{ID: "r-1", State: "starting", User: "noor", Hardware: "a4000",
		Rate: "$0.80/h", Seconds: 600, Created: now.Add(-15 * time.Second)}}}
	data, _ := json.Marshal(renderApproverHome(snapshot, nil, now))
	if !strings.Contains(string(data), "approved, starting") || strings.Contains(string(data), "waiting 15s") ||
		strings.Contains(string(data), `"action_id":"approve"`) {
		t.Fatalf("home: %s", data)
	}
}

// Your apps: each app the person is in, by member ID or email, with the
// pages their level opens; the admin page for the server's admins.
func TestHomeShowsYourApps(t *testing.T) {
	ts := liveFixture(t)
	fake := withSlack(t, ts)
	payments := testAppConfig()
	payments.Owners, payments.Developers, payments.Contributors = []string{"UBOB"}, []string{"cleo@corp.example"}, []string{"UDANA"}
	os.MkdirAll(appDevDir("payments"), 0o700)
	os.MkdirAll(filepath.Dir(appSlotPath("payments", appSlotProduction)), 0o700)
	os.MkdirAll(appDir("ledger"), 0o700)
	if err := saveApp(payments); err != nil {
		t.Fatal(err)
	}
	for _, slot := range []string{appSlotProduction, appSlotPreview} {
		if err := saveAppSlot("payments", appPreview{Slot: slot, URL: "https://payments-" + slot + ".corp.example/"}); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(appDevDir("payments"), "netbird-fqdn"), []byte("payments.netbird.cloud\n"), 0o600)
	other := testAppConfig()
	other.Name, other.Owners = "ledger", []string{"UOTHER"}
	saveApp(other)
	saveAdminConfig(adminConfig{Reach: adminReachNetBird})
	previous := homeSlackEmail
	homeSlackEmail = func(_ *slackBridge, user string) string { return map[string]string{"UCLEO": "Cleo@corp.example"}[user] }
	t.Cleanup(func() { homeSlackEmail = previous })

	// Drawn twice, as Slack sends app_home_opened on every visit: the
	// second replaces the first.
	ts.server.bridge().publishHome("UBOB")
	ts.server.bridge().publishHome("UBOB")
	bob := fake.home("UBOB")
	for _, want := range []string{"Your apps", "*payments* · owner", "Dev page", "https://payments-production.corp.example/",
		"https://payments-preview.corp.example/", "app_redirect?channel=C07PAYMENTS", "Admin page", "Waiting"} {
		if !strings.Contains(bob, want) {
			t.Fatalf("bob's home is missing %q:\n%s", want, bob)
		}
	}
	if strings.Contains(bob, "ledger") {
		t.Fatalf("bob sees an app he isn't in:\n%s", bob)
	}
	// A developer by email: the dev page too; no admin page.
	ts.server.bridge().publishHome("UCLEO")
	if cleo := fake.home("UCLEO"); !strings.Contains(cleo, "*payments* · developer") || !strings.Contains(cleo, "Dev page") || strings.Contains(cleo, "Admin page") {
		t.Fatalf("cleo's home:\n%s", cleo)
	}
	// A contributor: Stage and Production, not the dev page.
	ts.server.bridge().publishHome("UDANA")
	if dana := fake.home("UDANA"); !strings.Contains(dana, "contributor") || strings.Contains(dana, "Dev page") || !strings.Contains(dana, "Production") {
		t.Fatalf("dana's home:\n%s", dana)
	}
	// An admin on the page's own list, by email, who isn't a Slack
	// approver: the admin page, above the apps.
	saveAdminConfig(adminConfig{Reach: adminReachNetBird, Admins: []adminPerson{{Name: "cleo", Email: "cleo@corp.example"}}})
	ts.server.bridge().publishHome("UCLEO")
	if cleo := fake.home("UCLEO"); !strings.Contains(cleo, "Admin page") || strings.Index(cleo, "Admin page") > strings.Index(cleo, "Your apps") {
		t.Fatalf("cleo's home as an admin:\n%s", cleo)
	}
	ts.server.bridge().publishHome("USTRANGER")
	if stranger := fake.home("USTRANGER"); strings.Contains(stranger, "Admin page") || !strings.Contains(stranger, "in no app on this server") {
		t.Fatalf("a stranger's home:\n%s", stranger)
	}
	// A click on a link is Slack opening the page: nothing to answer.
	fake.mu.Lock()
	before := len(fake.ephemerals)
	fake.mu.Unlock()
	ts.server.bridge().handleInteraction(slack.InteractionCallback{Type: slack.InteractionTypeBlockActions, User: slack.User{ID: "UDANA"},
		ActionCallback: slack.ActionCallbacks{BlockActions: []*slack.BlockAction{{ActionID: homeLinkAction + "_production"}}}})
	fake.mu.Lock()
	after := len(fake.ephemerals)
	fake.mu.Unlock()
	if after != before {
		t.Fatal("a link's click got an answer")
	}
}
