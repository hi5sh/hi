package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

// Two writers of app.json that each read it, change a setting of their
// own, and save: both changes are kept. The second save wrote the whole
// file, and took the first one's change away.
func TestSaveTeamKeepsAnotherWritersChange(t *testing.T) {
	setupTeamTest(t)
	writeTeamForAdmin(t, testTeamConfig())
	page, _ := loadTeam("payments")
	command, _ := loadTeam("payments")
	page.Developers = append(page.Developers, "U07DEV009")
	command.HeartbeatURL = "https://beat.example.com/abc"
	if err := saveTeam(page); err != nil {
		t.Fatal(err)
	}
	if err := saveTeam(command); err != nil {
		t.Fatal(err)
	}
	got, _ := loadTeam("payments")
	if !slices.Contains(got.Developers, "U07DEV009") || got.HeartbeatURL != "https://beat.example.com/abc" {
		t.Fatalf("developers %v, heartbeat %q", got.Developers, got.HeartbeatURL)
	}
	// A setting taken away is taken away, and the other writer's stays.
	first, _ := loadTeam("payments")
	second, _ := loadTeam("payments")
	first.HeartbeatURL = ""
	second.Purpose = "Take payments"
	saveTeam(first)
	saveTeam(second)
	if got, _ := loadTeam("payments"); got.HeartbeatURL != "" || got.Purpose != "Take payments" || !slices.Contains(got.Developers, "U07DEV009") {
		t.Fatalf("%+v", got)
	}
	// When both changed the same setting, the later save has it.
	first, _ = loadTeam("payments")
	second, _ = loadTeam("payments")
	first.Purpose, second.Purpose = "One", "Two"
	saveTeam(first)
	saveTeam(second)
	if got, _ := loadTeam("payments"); got.Purpose != "Two" {
		t.Fatal(got.Purpose)
	}
}

// One writer that saves twice from the config it holds: the second save
// is what it holds, also where it put a setting back as it was.
func TestSaveTeamTwiceFromOneConfig(t *testing.T) {
	setupTeamTest(t)
	writeTeamForAdmin(t, testTeamConfig())
	config, _ := loadTeam("payments")
	was := config.Purpose
	config.Purpose = "For now"
	if err := saveTeam(config); err != nil {
		t.Fatal(err)
	}
	other, _ := loadTeam("payments")
	other.HeartbeatURL = "https://beat.example.com/abc"
	saveTeam(other)
	config.Purpose = was
	if err := saveTeam(config); err != nil {
		t.Fatal(err)
	}
	if got, _ := loadTeam("payments"); got.Purpose != was || got.HeartbeatURL != "https://beat.example.com/abc" {
		t.Fatalf("purpose %q, heartbeat %q", got.Purpose, got.HeartbeatURL)
	}
	// A file hi can't read as it is now is replaced, not kept broken.
	os.WriteFile(filepath.Join(appDir("payments"), appConfigFile), []byte("{half"), 0o600)
	config.Purpose = "Whole again"
	if err := saveTeam(config); err != nil {
		t.Fatal(err)
	}
	if got, err := loadTeam("payments"); err != nil || got.Purpose != "Whole again" {
		t.Fatal(got.Purpose, err)
	}
}

// Many writers at once, each with a setting of its own: none is lost.
func TestSaveTeamWritersAtOnce(t *testing.T) {
	setupTeamTest(t)
	writeTeamForAdmin(t, testTeamConfig())
	var wait sync.WaitGroup
	for i := range 20 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			// Four settings, five writers of each.
			config, err := loadTeam("payments")
			if err != nil {
				t.Error(err)
				return
			}
			switch i % 4 {
			case 0:
				config.HeartbeatURL = fmt.Sprintf("https://beat.example.com/%d", i)
			case 1:
				config.Purpose = fmt.Sprintf("Purpose %d", i)
			case 2:
				config.OnSettingsChange = "restart"
			case 3:
				config.SitesCheck = "model"
			}
			if err := saveTeam(config); err != nil {
				t.Error(err)
			}
		}()
	}
	wait.Wait()
	got, err := loadTeam("payments")
	if err != nil || got.HeartbeatURL == "" || got.Purpose == testTeamConfig().Purpose || got.OnSettingsChange != "restart" || got.SitesCheck != "model" {
		t.Fatalf("%+v %v", got, err)
	}
}

// Two writers that each change one name in the same map: both are kept.
func TestSaveTeamKeepsBothNamesInAMap(t *testing.T) {
	setupTeamTest(t)
	writeTeamForAdmin(t, testTeamConfig())
	first, _ := loadTeam("payments")
	second, _ := loadTeam("payments")
	first.BoxMemory = map[string]string{"lead": "4g"}
	second.BoxMemory = map[string]string{"dev": "8g"}
	saveTeam(first)
	saveTeam(second)
	got, _ := loadTeam("payments")
	if got.BoxMemory["lead"] != "4g" || got.BoxMemory["dev"] != "8g" {
		t.Fatal(got.BoxMemory)
	}
	// One takes a name away while the other adds one.
	first, _ = loadTeam("payments")
	second, _ = loadTeam("payments")
	delete(first.BoxMemory, "lead")
	second.BoxMemory["coder"] = "2g"
	saveTeam(first)
	saveTeam(second)
	got, _ = loadTeam("payments")
	if _, ok := got.BoxMemory["lead"]; ok || got.BoxMemory["dev"] != "8g" || got.BoxMemory["coder"] != "2g" {
		t.Fatal(got.BoxMemory)
	}
}

// slack.json the same: someone links their account while an admin
// changes the approvers, and both are kept.
func TestSaveSlackConfigKeepsAnotherWritersChange(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HI_VAULT_KEEP_FILES", "1")
	if err := saveSlackConfig(dir, slackConfig{BotToken: "xoxb-1", AppToken: "xapp-1", Channel: "C0OPS", Approvers: map[string]string{"U1": "ana"}}); err != nil {
		t.Fatal(err)
	}
	link, _ := loadSlackConfig(dir)
	approvers, _ := loadSlackConfig(dir)
	other, _ := loadSlackConfig(dir)
	link.Links = map[string]string{"U7": "olga"}
	approvers.Approvers["U2"] = "bo"
	other.Links = map[string]string{"U8": "per"}
	for _, config := range []*slackConfig{link, approvers, other} {
		if err := saveSlackConfig(dir, *config); err != nil {
			t.Fatal(err)
		}
	}
	got, err := loadSlackConfig(dir)
	if err != nil || got.Links["U7"] != "olga" || got.Links["U8"] != "per" || got.Approvers["U1"] != "ana" || got.Approvers["U2"] != "bo" || got.BotToken != "xoxb-1" {
		t.Fatalf("%+v %v", got, err)
	}
	// Off, from a command, while the server saves a link.
	off, _ := loadSlackConfig(dir)
	link, _ = loadSlackConfig(dir)
	off.Off = true
	delete(link.Links, "U7")
	saveSlackConfig(dir, *off)
	saveSlackConfig(dir, *link)
	if got, _ := loadSlackConfig(dir); !got.Off || got.Links["U7"] != "" || got.Links["U8"] != "per" {
		t.Fatalf("%+v", got)
	}
}

// The lock for access.json holds for another process too: a second lock
// on its file waits until the first lets go.
func TestDevAccessLockHoldsAcrossProcesses(t *testing.T) {
	requireLinux(t)
	setupTeamTest(t)
	os.MkdirAll(appsDir(), 0o700)
	appDevAccessMu.Lock()
	got := make(chan func(), 1)
	go func() {
		unlock, err := lockFile(filepath.Join(appsDir(), ".dev-access.lock"))
		if err != nil {
			t.Error(err)
		}
		got <- unlock
	}()
	select {
	case <-got:
		t.Fatal("another holder got the lock while it was held")
	case <-time.After(150 * time.Millisecond):
	}
	appDevAccessMu.Unlock()
	select {
	case unlock := <-got:
		unlock()
	case <-time.After(5 * time.Second):
		t.Fatal("the lock was never let go")
	}
}

// The lock for an app's pushed branches holds for another process too:
// the broker's fetch and hi app branches --fetch, a command.
func TestPushedLockHoldsAcrossProcesses(t *testing.T) {
	requireLinux(t)
	setupTeamTest(t)
	writeTeamForAdmin(t, testTeamConfig())
	os.MkdirAll(filepath.Dir(appPushedStatePath("payments")), 0o700)
	unlock := appPushedLock("payments")
	got := make(chan func(), 1)
	go func() {
		other, err := lockFile(appPushedStatePath("payments") + ".lock")
		if err != nil {
			t.Error(err)
		}
		got <- other
	}()
	select {
	case <-got:
		t.Fatal("another holder got the lock while it was held")
	case <-time.After(150 * time.Millisecond):
	}
	unlock()
	select {
	case other := <-got:
		other()
	case <-time.After(5 * time.Second):
		t.Fatal("the lock was never let go")
	}
}

// Runs that go at one time share what is left of a budget: each got all
// of it, so three runs could spend it three times.
func TestBudgetShare(t *testing.T) {
	for _, c := range []struct {
		budget, spent float64
		atOnce        int
		want          float64
	}{
		{30, 0, 3, 10},
		{30, 12, 2, 9},
		{30, 0, 1, 30},
		{30, 0, 0, 30},
		{30, 30, 2, 0.01},
		{30, 45, 2, 0.01},
	} {
		if got := budgetShare(c.budget, c.spent, c.atOnce); got != c.want {
			t.Errorf("budgetShare(%v, %v, %d) = %v, want %v", c.budget, c.spent, c.atOnce, got, c.want)
		}
	}
}

// A file an agent left in its results folder is read only if it is a
// file in the box's home: a link there to a file of this machine's
// isn't read as the agent's result.
func TestBoxedResultReadsNoLinkOut(t *testing.T) {
	setupTeamTest(t)
	meta := boxMeta{Name: "r1"}
	results := boxStateFile("r1", "home", agentResultDir)
	if err := os.MkdirAll(results, 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(results, "last.txt"), "Looks fine.", 0o600)
	if data, err := boxedResult(meta, "last.txt"); err != nil || string(data) != "Looks fine." {
		t.Fatal(string(data), err)
	}
	secret := filepath.Join(t.TempDir(), "id_ed25519")
	writeTestFile(t, secret, "a key of this machine's", 0o600)
	os.Remove(filepath.Join(results, "last.txt"))
	if err := os.Symlink(secret, filepath.Join(results, "last.txt")); err != nil {
		t.Fatal(err)
	}
	if data, err := boxedResult(meta, "last.txt"); err == nil {
		t.Fatalf("read a link out of the box: %q", data)
	}
	// The results folder itself as a link out.
	os.RemoveAll(results)
	os.Symlink(filepath.Dir(secret), results)
	if data, err := boxedResult(meta, "id_ed25519"); err == nil {
		t.Fatalf("read through a results folder that is a link: %q", data)
	}
}
