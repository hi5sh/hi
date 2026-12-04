package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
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
