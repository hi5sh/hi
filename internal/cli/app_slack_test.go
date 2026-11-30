package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// hi app slack shared: the app's bot becomes the server's, @hi, with two
// channels; its own tokens go, and the server's never land in its secrets.
func TestAppSlackShared(t *testing.T) {
	setupTeamTest(t)
	config := testTeamConfig()
	config.Owners = []string{"U07OWNER1", "owner@corp.example"}
	os.MkdirAll(filepath.Join(appDir("payments"), "lead"), 0o700)
	if err := saveTeam(config); err != nil {
		t.Fatal(err)
	}
	if err := saveTeamSecrets("payments", appSecrets{SlackBotToken: "xoxb-own", SlackAppToken: "xapp-own", OpenRouterAPIKey: "sk-or-1"}); err != nil {
		t.Fatal(err)
	}
	previousToken, previousSlack, previousMake := appServerSlackToken, appSlack, appSlackMakeChannel
	t.Cleanup(func() {
		appServerSlackToken, appSlack, appSlackMakeChannel = previousToken, previousSlack, previousMake
	})
	appServerSlackToken = func() (string, error) { return "xoxb-server", nil }
	appSlack = fakeTeamSlack{}
	var made []string
	appSlackMakeChannel = func(token, name string, private bool, invite []string) (string, error) {
		made = append(made, token+" "+name+" "+strings.Join(invite, ",")+map[bool]string{true: " private"}[private])
		return "C0PAYOPS", nil
	}

	var out bytes.Buffer
	if err := appSlackCommand([]string{"payments"}, &out); err != nil || !strings.Contains(out.String(), "a Slack app of its own") {
		t.Fatal(err, out.String())
	}
	// Two channels: one isn't enough.
	if err := appSlackCommand([]string{"shared", "payments"}, io.Discard); err == nil || !strings.Contains(err.Error(), "--make-ops") {
		t.Fatal(err)
	}
	// @hi must be in both.
	appSlack = fakeTeamSlack{notMember: true}
	if err := appSlackCommand([]string{"shared", "payments", "--ops", "C0OTHER"}, io.Discard); err == nil || !strings.Contains(err.Error(), "/invite @hi") {
		t.Fatal(err)
	}
	// An older server's Slack app, without the leads' scopes.
	appSlack = fakeTeamSlack{fewScopes: true}
	if err := appSlackCommand([]string{"shared", "payments", "--make-ops"}, io.Discard); err == nil || !strings.Contains(err.Error(), "new manifest") {
		t.Fatal(err)
	}
	appSlack = fakeTeamSlack{}
	out.Reset()
	if err := appSlackCommand([]string{"shared", "payments", "--make-ops"}, &out); err != nil {
		t.Fatal(err, out.String())
	}
	if strings.Join(made, ";") != "xoxb-server payments-ops U07OWNER1 private" || !strings.Contains(out.String(), "@hi") {
		t.Fatal(made, out.String())
	}
	config, _ = loadTeam("payments")
	if !appUsesServerSlack(config) || config.OpsChannel != "C0PAYOPS" {
		t.Fatalf("%+v", config)
	}

	// The server's token speaks for the app; the file has neither.
	secrets, err := loadTeamSecrets("payments")
	if err != nil || secrets.SlackBotToken != "xoxb-server" || secrets.SlackAppToken != "" || secrets.OpenRouterAPIKey != "sk-or-1" {
		t.Fatalf("%+v %v", secrets, err)
	}
	raw := func() appSecrets {
		data, _ := readSecretFile(appSecretsSecret("payments"))
		var file appSecrets
		json.Unmarshal(data, &file)
		return file
	}
	if file := raw(); file.SlackBotToken != "" || file.SlackAppToken != "" {
		t.Fatalf("the app's own tokens stayed: %+v", file)
	}
	// A save, and an update, keep the server's token out of the file.
	secrets.OpenRouterAPIKey = "sk-or-2"
	if err := saveTeamSecrets("payments", secrets); err != nil {
		t.Fatal(err)
	}
	updateTeamSecrets("payments", func(s *appSecrets) error { s.LeadAPIKey = "k"; return nil })
	if file := raw(); file.SlackBotToken != "" || file.OpenRouterAPIKey != "sk-or-2" || file.LeadAPIKey != "k" {
		t.Fatalf("the file: %+v", file)
	}

	// People type /hi payments, invite @hi; the ops channel stays, and the
	// app's own tokens can't come back.
	if appSlashCommand("payments") != "/hi payments" || appBotHandle(config) != "hi" {
		t.Fatal(appSlashCommand("payments"), appBotHandle(config))
	}
	if err := appOpsCommand([]string{"payments", "off"}, io.Discard); err == nil {
		t.Fatal("turned the ops channel off")
	}
	if err := appKeySlack("payments", strings.NewReader("\n\n"), io.Discard); err == nil || !strings.Contains(err.Error(), "server's Slack app") {
		t.Fatal(err)
	}

	// The lead: no DMs, an app placeholder for Socket Mode, and channels
	// only in its skill.
	if err := writeTeamLead(config, appSecrets{SlackBotToken: boxSlackBotPlacehold}, "10.234.7.2", ""); err != nil {
		t.Fatal(err)
	}
	env, _ := os.ReadFile(filepath.Join(appDir("payments"), "lead", ".env"))
	for _, want := range []string{"SLACK_DISABLE_DMS=true\n", "SLACK_APP_TOKEN=" + boxSlackAppPlacehold + "\n", "SLACK_ALLOWED_CHANNELS=C07PAYMENTS,C0PAYOPS\n"} {
		if !strings.Contains(string(env), want) {
			t.Fatalf("missing %q:\n%s", want, env)
		}
	}
	if skill := appSkill(config); !strings.Contains(skill, "## Channels only") || strings.Contains(skill, "## DMs") {
		t.Fatal(skill)
	}
	if skill := appSkill(testTeamConfig()); !strings.Contains(skill, "## DMs") {
		t.Fatal("an app with its own Slack app lost its DMs")
	}

	// The proxy's keys: the server's token, the channels, and no box ever
	// holds the token.
	keys, trust := filepath.Join(t.TempDir(), "keys"), filepath.Join(t.TempDir(), "trust")
	ok, err := prepareTeamSlackSwap(keys, trust, appSecrets{SlackBotToken: "xoxb-server"}, config.appChannels(), "")
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	slackEnv, _ := os.ReadFile(filepath.Join(keys, boxSlackEnv))
	if string(slackEnv) != "SLACK_BOT_TOKEN=xoxb-server\nHI_SLACK_SHARED=1\nHI_SLACK_CHANNELS=C07PAYMENTS,C0PAYOPS\n" {
		t.Fatal(string(slackEnv))
	}

	// Without the server's token, the rest of the secrets still load.
	appServerSlackToken = func() (string, error) { return "", os.ErrNotExist }
	if secrets, err := loadTeamSecrets("payments"); err != nil || secrets.SlackBotToken != "" || secrets.OpenRouterAPIKey != "sk-or-2" {
		t.Fatalf("%+v %v", secrets, err)
	}
}
