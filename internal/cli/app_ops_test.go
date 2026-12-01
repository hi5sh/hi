package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// With an ops channel, incidents, their threads, and the dev box's site
// asks go there; a work's own thread and the agents' posts stay in the
// main channel; an incident from before stays where it was posted.
func TestTeamOpsChannelRouting(t *testing.T) {
	setupTeamTest(t)
	b := newTeamTestBroker(t)
	config, _ := loadTeam("payments")
	config.OpsChannel = "C07PAYOPS"
	saveTeam(config)
	channel := &fakeTeamChannel{}
	b.channel = channel
	woken := appTestWakes(b.appBroker)

	// An incident from before the ops channel, posted in main.
	old := appIncident{ID: "i-1", Kind: "job", Title: "old", Thread: "1690000000.000001", Status: "open"}
	saveTeamIncident("payments", old)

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

	// Without one, everything goes to main, as before.
	config.OpsChannel = ""
	saveTeam(config)
	channel.calls = nil
	b.openIncident(appIncident{Kind: "job", Slot: appSlotProduction, Job: "import", Title: "import stopped"}, "import stopped.", "", nil)
	b.devSiteTell("api.example.com", "the quotes", "", "k1")
	for _, call := range channel.calls {
		if !strings.HasPrefix(call, "post C07PAYMENTS ") && !strings.HasPrefix(call, "postButtons C07PAYMENTS ") {
			t.Fatal(channel.calls)
		}
	}
}

// The lead talks in both channels, and its skill says which is which.
func TestTeamOpsLead(t *testing.T) {
	setupTeamTest(t)
	config := testTeamConfig()
	if strings.Contains(appSkill(config), "## Two channels") {
		t.Fatal("a team with one channel hears of two")
	}
	config.OpsChannel = "C07PAYOPS"
	os.MkdirAll(filepath.Join(appDir("payments"), "lead"), 0o700)
	if err := writeTeamLead(config, appSecrets{SlackBotToken: "xoxb-1", SlackAppToken: "xapp-1"}, "10.234.7.2", ""); err != nil {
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

// hi app ops sets the channel, checked in Slack, and takes it off.
func TestTeamOpsCommand(t *testing.T) {
	setupTeamTest(t)
	newTeamTestBroker(t)
	saveTeamSecrets("payments", appSecrets{SlackBotToken: "xoxb-1", SlackAppToken: "xapp-1"})
	var out bytes.Buffer
	if err := appOpsCommand([]string{"payments"}, &out); err != nil || !strings.Contains(out.String(), "everything in its channel") {
		t.Fatal(err, out.String())
	}
	for _, bad := range []string{"not-a-channel", "C07PAYMENTS"} {
		if err := appOpsCommand([]string{"payments", bad}, &out); err == nil {
			t.Errorf("%s was taken", bad)
		}
	}
	out.Reset()
	if err := appOpsCommand([]string{"payments", "C07PAYOPS"}, &out); err != nil || !strings.Contains(out.String(), "next start") {
		t.Fatal(err, out.String())
	}
	if config, _ := loadTeam("payments"); config.OpsChannel != "C07PAYOPS" {
		t.Fatal(config.OpsChannel)
	}
	out.Reset()
	if err := appOpsCommand([]string{"payments", "off"}, &out); err != nil || !strings.Contains(out.String(), "everything in C07PAYMENTS again") {
		t.Fatal(err, out.String())
	}
	if config, _ := loadTeam("payments"); config.OpsChannel != "" {
		t.Fatal(config.OpsChannel)
	}
}

// Permissions and the snapshots' warnings are said only in ops.
func TestTeamOpsPermissions(t *testing.T) {
	b, _ := appTestDevPage(t)
	config, _ := loadTeam("payments")
	config.OpsChannel = "C07PAYOPS"
	saveTeam(config)
	channel := &fakeTeamChannel{}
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
		":rotating_light: *Incident i-4 · SECURITY / CVE ALERT* :rotating_light:":                 {ID: "i-4", Kind: "alert", Title: "mech-portal's production runs cross-spawn 7.0.6, which has GHSA-ghv9-86vm-4v8m, critical"},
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
