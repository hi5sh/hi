package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// With an ops channel, incidents, their threads, and the dev box's site
// asks go there; a work's own thread and the agents' posts stay in the
// main channel; an incident from before stays where it was posted.
func TestAppOpsChannelRouting(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	config, _ := loadApp("payments")
	config.OpsChannel = "C07PAYOPS"
	saveApp(config)
	channel := &fakeAppChannel{}
	b.channel = channel
	woken := appTestWakes(b.appBroker)

	// An incident from before the ops channel, posted in main.
	old := appIncident{ID: "i-1", Kind: "job", Title: "old", Thread: "1690000000.000001", Status: "open"}
	saveAppIncident("payments", old)

	incident, err := b.openIncident(appIncident{Kind: "job", Slot: appSlotProduction, Job: "backfill", Title: "backfill stopped"}, "backfill stopped.", "", appIncidentPrompt)
	if err != nil {
		t.Fatal(err)
	}
	if incident.Channel != "C07PAYOPS" || !strings.HasPrefix(channel.calls[0], "post C07PAYOPS :rotating_light: *Incident i-2") {
		t.Fatal(incident, channel.calls)
	}
	if len(*woken) != 1 || !strings.HasPrefix((*woken)[0], "hi-incident-i-2 slack:C07PAYOPS:"+incident.Thread+" ") {
		t.Fatal(*woken)
	}
	b.recovered(incident.ID, "It runs again.")
	b.recovered("i-1", "It ran again.")
	if !strings.HasPrefix(channel.calls[1], "postIn C07PAYOPS "+incident.Thread+" :white_check_mark:") ||
		!strings.HasPrefix(channel.calls[2], "postIn C07PAYMENTS 1690000000.000001 :white_check_mark:") {
		t.Fatal(channel.calls)
	}

	// A task's incident in its work's thread stays there, in main.
	task, _ := b.openIncident(appIncident{Kind: "task", Task: "t-1", Title: "the task failed"}, "it failed.", "1700000009.000001", nil)
	if task.Channel != "" || !strings.HasPrefix(channel.calls[3], "postIn C07PAYMENTS 1700000009.000001 ") {
		t.Fatal(task, channel.calls)
	}

	// The box's site ask goes to ops; what an agent says, to main.
	channel.calls = nil
	b.devSiteTell("api.example.com", "the quotes", "4-quotes", "k1")
	b.devSay(appDevSayRequest{Text: "shipped 4-quotes"})
	if len(channel.calls) != 2 || !strings.HasPrefix(channel.calls[0], "postButtons C07PAYOPS :computer: The dev box asks to reach *api.example.com*") ||
		!strings.HasSuffix(channel.calls[0], "[Allow hi_site_allow=api.example.com k1] [Say no hi_site_deny=api.example.com k1]") ||
		!strings.HasPrefix(channel.calls[1], "post C07PAYMENTS :computer: shipped") {
		t.Fatal(channel.calls)
	}

}

// The lead talks in both channels, and its skill says which is which.
func TestAppOpsLead(t *testing.T) {
	setupAppTest(t)
	config := testAppConfig()
	config.OpsChannel = "C07PAYOPS"
	os.MkdirAll(filepath.Join(appDir("payments"), "lead"), 0o700)
	if err := writeAppLead(config, appSecrets{SlackBotToken: "xoxb-1", SlackAppToken: "xapp-1"}, "10.234.7.2", ""); err != nil {
		t.Fatal(err)
	}
	env, _ := os.ReadFile(filepath.Join(appDir("payments"), "lead", ".env"))
	if !strings.Contains(string(env), "SLACK_ALLOWED_CHANNELS=C07PAYMENTS,C07PAYOPS\n") || !strings.Contains(string(env), "SLACK_HOME_CHANNEL=C07PAYMENTS\n") {
		t.Fatal(string(env))
	}
	if skill := appSkill(config); !strings.Contains(skill, "## Two channels") || !strings.Contains(skill, "The ops channel** (C07PAYOPS)") {
		t.Fatal(skill)
	}
	if dir := appChannelLogDir("payments", config, "C07PAYOPS"); dir != filepath.Join(appChannelDir("payments"), "ops") {
		t.Fatal(dir)
	}
	if dir := appChannelLogDir("payments", config, "C07PAYMENTS"); dir != appChannelDir("payments") {
		t.Fatal(dir)
	}
}

// hi app ops: an app on @hi has the server's ops channel until it gets
// an App Ops channel of its own, picked or made by hi, with its owners
// and developers invited; its incidents go there, the server's channel
// moving leaves it, and feed gives it back.
func TestAppOpsCommand(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	config, _ := loadApp("payments")
	config.Owners = []string{"U07OWNER1", "owner@corp.example"}
	config.Developers = []string{"U07DEV1", "U07OWNER1"}
	saveApp(config)
	var invited, made []string
	appSlackInvite = func(token, channel string, people []string) error {
		invited = append(invited, token+" "+channel+" "+strings.Join(people, ","))
		return nil
	}
	savedMake := appSlackMakeChannel
	t.Cleanup(func() { appSlackMakeChannel = savedMake })
	appSlackMakeChannel = func(token, name string, private bool, invite []string) (string, error) {
		made = append(made, fmt.Sprintf("%s %s %v %s", token, name, private, strings.Join(invite, ",")))
		return "C07MADEOPS", nil
	}
	var out bytes.Buffer
	if err := appOpsCommand([]string{"payments"}, &out); err != nil || !strings.Contains(out.String(), "no App Ops channel") || !strings.Contains(out.String(), testOpsFeed) {
		t.Fatal(err, out.String())
	}
	// Not a channel, the app's own App Dev, or another app's.
	other := testAppConfig()
	other.Name, other.Channel = "mech", "C07MECH"
	os.MkdirAll(appDir("mech"), 0o700)
	if err := saveApp(other); err != nil {
		t.Fatal(err)
	}
	for want, id := range map[string]string{"looks like": "not-a-channel", "App Dev": "C07PAYMENTS", "app mech": "C07MECH"} {
		if err := appOpsCommand([]string{"payments", id}, &out); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", id, err)
		}
	}
	appSlack = fakeAppSlack{notMember: true}
	if err := appOpsCommand([]string{"payments", "C07PAYOPS"}, &out); err == nil || !strings.Contains(err.Error(), "/invite @hi") {
		t.Fatal(err)
	}
	appSlack = fakeAppSlack{}

	// Picked: its own, with the owners and developers invited.
	out.Reset()
	if err := appOpsCommand([]string{"payments", "C07PAYOPS"}, &out); err != nil || !strings.Contains(out.String(), "its App Ops channel") {
		t.Fatal(err, out.String())
	}
	if config, _ = loadApp("payments"); config.OpsChannel != "C07PAYOPS" || !config.OpsOwn || appOnOpsFeed(config) {
		t.Fatalf("%+v", config)
	}
	if strings.Join(invited, "|") != "xoxb-server C07PAYOPS U07OWNER1,U07DEV1" {
		t.Fatal(invited)
	}
	// Its job incidents go there, tagged; the server's sign-in news stays
	// the server's.
	channel := &fakeAppChannel{}
	b.channel = channel
	if _, err := b.openIncident(appIncident{Kind: "job", Slot: appSlotProduction, Job: "news-poll", Title: "news-poll stopped"}, "news-poll stopped.", "", nil); err != nil {
		t.Fatal(err)
	}
	if len(channel.calls) != 1 || !strings.HasPrefix(channel.calls[0], "post C07PAYOPS :rotating_light:") || !strings.HasSuffix(channel.calls[0], "<@U07OWNER1>, <@U07DEV1>: the app's job needs you.") {
		t.Fatal(channel.calls)
	}
	// So do the watcher's: model spend that runs away, and its close.
	channel.calls = nil
	spend := watchIncident{ID: "w-1", Team: "payments", Rule: "spend", Title: "payments's model calls cost $40.00 in the last hour", Push: true}
	var watched appWatchState
	b.tellLocal(&watched, []watchEvent{{incident: spend}})
	if len(channel.calls) != 2 || !strings.HasPrefix(channel.calls[0], "post C07PAYOPS :rotating_light:") || !strings.Contains(channel.calls[0], "SPEND ALERT") ||
		!strings.HasPrefix(channel.calls[1], "postIn C07PAYOPS ") || !strings.Contains(channel.calls[1], "<@U07OWNER1>") {
		t.Fatal(channel.calls)
	}
	b.tellLocal(&watched, []watchEvent{{incident: spend, closed: true}})
	if len(channel.calls) != 3 || !strings.HasPrefix(channel.calls[2], "postIn C07PAYOPS ") {
		t.Fatal(channel.calls)
	}
	// Someone made a developer later is invited too.
	invited = nil
	if _, err := appSetLevel(&config, "U07DEV2", "developer"); err != nil || strings.Join(invited, "|") != "xoxb-server C07PAYOPS U07DEV2" {
		t.Fatal(err, invited)
	}
	if skill := appSkill(config); !strings.Contains(skill, "The ops channel** (C07PAYOPS)") || strings.Contains(skill, "answer the person in a DM") || !strings.Contains(skill, "point the person to an owner") {
		t.Fatal(skill)
	}

	// Made by hi: private, #payments-ops unless named.
	out.Reset()
	if err := appOpsCommand([]string{"payments", "new"}, &out); err != nil || !strings.Contains(out.String(), "made #payments-ops") {
		t.Fatal(err, out.String())
	}
	if len(made) != 1 || made[0] != "xoxb-server payments-ops true U07OWNER1,U07DEV1,U07DEV2" {
		t.Fatal(made)
	}
	if config, _ = loadApp("payments"); config.OpsChannel != "C07MADEOPS" || !config.OpsOwn {
		t.Fatalf("%+v", config)
	}
	if err := appOpsCommand([]string{"payments", "new", "Not A Name!"}, &out); err == nil {
		t.Fatal("made a channel with a bad name")
	}

	// Back to the server's.
	out.Reset()
	if err := appOpsCommand([]string{"payments", "feed"}, &out); err != nil || !strings.Contains(out.String(), "server's ops channel, "+testOpsFeed+", now") {
		t.Fatal(err, out.String())
	}
	if config, _ = loadApp("payments"); config.OpsChannel != testOpsFeed || config.OpsOwn || !appOnOpsFeed(config) {
		t.Fatalf("%+v", config)
	}
	out.Reset()
	if err := appOpsCommand([]string{"payments", testOpsFeed}, &out); err != nil || !strings.Contains(out.String(), "posts its operations in the server's ops channel") {
		t.Fatal(err, out.String())
	}
}

// hi app slack channel moves App Dev: open incidents there keep their
// thread, and the people are invited.
func TestAppSlackSetChannel(t *testing.T) {
	setupAppTest(t)
	newAppTestBroker(t)
	var invited []string
	appSlackInvite = func(token, channel string, people []string) error {
		invited = append(invited, channel+" "+strings.Join(people, ","))
		return nil
	}
	saveAppIncident("payments", appIncident{ID: "i-1", Kind: "task", Thread: "1700000000.000001", Status: "open"})
	saveAppIncident("payments", appIncident{ID: "i-2", Kind: "job", Thread: "1700000000.000002", Status: "open", Channel: testOpsFeed})
	var out bytes.Buffer
	for want, id := range map[string]string{"server's ops channel": testOpsFeed, "looks like": "nope"} {
		if err := appSlackCommand([]string{"channel", "payments", id}, &out); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", id, err)
		}
	}
	if err := appSlackCommand([]string{"channel", "payments", "C07PAYDEV"}, &out); err != nil || !strings.Contains(out.String(), "App Dev, is #payments now") {
		t.Fatal(err, out.String())
	}
	config, _ := loadApp("payments")
	one, _ := loadAppIncident("payments", "i-1")
	two, _ := loadAppIncident("payments", "i-2")
	if config.Channel != "C07PAYDEV" || one.Channel != "C07PAYMENTS" || two.Channel != testOpsFeed || strings.Join(invited, "|") != "C07PAYDEV U07OWNER1" {
		t.Fatal(config.Channel, one.Channel, two.Channel, invited)
	}
}

// Permissions and the snapshots' warnings are said only in ops.
func TestAppOpsPermissions(t *testing.T) {
	b, _ := appTestDevPage(t)
	config, _ := loadApp("payments")
	config.OpsChannel = "C07PAYOPS"
	saveApp(config)
	channel := &fakeAppChannel{}
	b.channel = channel
	handler := b.devPageHandler()
	if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/people", map[string]string{"user": "U07ASKER1", "level": "contributor"}); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	// A contributor made is routine, and not said (hi_slack_one_ops_channel.md).
	b.announceOps(config, ":warning: a snapshot's problem")
	if len(channel.calls) != 1 {
		t.Fatal(channel.calls)
	}
	for _, call := range channel.calls {
		if !strings.HasPrefix(call, "post C07PAYOPS ") {
			t.Fatal(channel.calls)
		}
	}
	if !strings.Contains(appSkill(config), "Changes to permissions are said only in the ops channel") {
		t.Fatal("the lead isn't told")
	}
}

func TestIncidentHeadSaysWhatKind(t *testing.T) {
	cases := map[string]appIncident{
		":rotating_light: *Incident i-9 · SECURITY / CVE ALERT* :rotating_light:":                 {ID: "i-9", Kind: "watch", Type: appWatchRuleType("advisory:GHSA-ghv9-86vm-4v8m:cross-spawn")},
		":rotating_light: *Incident i-4 · SECURITY / CVE ALERT* :rotating_light:":                 {ID: "i-4", Kind: "alert", Title: "portal's production runs cross-spawn 7.0.6, which has GHSA-ghv9-86vm-4v8m, critical"},
		":rotating_light: *Incident i-5 · OUTAGE* :rotating_light:":                               {ID: "i-5", Kind: "alert", Title: "production's export returns 500"},
		":rotating_light: *Incident i-6 · DATA LOSS* :rotating_light:":                            {ID: "i-6", Kind: "alert", Type: "data loss", Title: "rows vanished"},
		":rotating_light: *Incident i-7 · ALERT* :rotating_light:":                                {ID: "i-7", Kind: "alert", Title: "something looks odd"},
		":rotating_light: *Incident i-8 · DISK FULL* :rotating_light:":                            {ID: "i-8", Kind: "watch", Type: appWatchRuleType("disk")},
		":rotating_light: *Incident i-2 · PRODUCTION DOWN* :rotating_light:":                      {ID: "i-2", Kind: "app", Slot: appSlotProduction},
		":rotating_light: *Incident i-3 · JOB FAILED · production's job import* :rotating_light:": {ID: "i-3", Kind: "job", Type: appJobConditionType("failed"), Slot: appSlotProduction, Job: "import"},
	}
	for want, incident := range cases {
		if got := appIncidentHead(incident); got != want {
			t.Errorf("%s:\n got %s\nwant %s", incident.ID, got, want)
		}
	}
}
