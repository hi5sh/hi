package cli

// What is real of the parts on the board: when a job last ran and what
// stopped it, and the settings a part needs that the app doesn't have.
// Worked out each time the page asks, as the rest of what a part is.

import (
	"errors"
	"os"
	"slices"
	"strings"
	"time"
)

// appCanvasRun is what a job says of itself ($HI_JOBS_DIR, app_jobs.go):
// in production, or, when it has never run there, on the preview.
type appCanvasRun struct {
	Job   string    `json:"job"`
	Slot  string    `json:"slot"`
	State string    `json:"state"` // running, blocked, failed, done
	At    time.Time `json:"at"`
	Done  int64     `json:"done,omitempty"`
	Total int64     `json:"total,omitempty"`
	Unit  string    `json:"unit,omitempty"`
	Item  string    `json:"item,omitempty"`
	Error string    `json:"error,omitempty"`
	// Late says it runs, and hasn't written for longer than is normal for it.
	Late bool `json:"late,omitempty"`
}

// jobNames are the names a part's job can have: the one an agent gave it,
// else, for a job, its id or its name in small letters.
func (part *appCanvasPart) jobNames(id string) []string {
	if part.Job != "" {
		return []string{part.Job}
	}
	if part.Kind != "job" {
		return nil
	}
	slug := strings.Join(strings.FieldsFunc(strings.ToLower(part.Name), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	}), "-")
	return []string{id, slug}
}

// appCanvasRuns are the last runs of the parts' jobs, by part.
func appCanvasRuns(team string, board *appCanvas, now time.Time) map[string]appCanvasRun {
	runs := map[string]appCanvasRun{}
	jobs := map[string][]appJob{}
	for id, part := range board.Parts {
		names := part.jobNames(id)
		if len(names) == 0 {
			continue
		}
		for _, slot := range []string{appSlotPreview, appSlotProduction} { // production's, when it has one, is the last
			if _, read := jobs[slot]; !read {
				jobs[slot] = readAppJobs(team, slot)
			}
			for _, job := range jobs[slot] {
				if slices.Contains(names, job.Job) {
					runs[id] = appCanvasRun{Job: job.Job, Slot: slot, State: job.State, At: job.At, Done: job.Done, Total: job.Total,
						Unit: job.Unit, Item: job.Item, Error: job.Error, Late: job.State == "running" && now.Sub(job.At) > job.stall()}
				}
			}
		}
	}
	return runs
}

// appCanvasMissing are the settings a part needs that production doesn't
// have, by part.
func appCanvasMissing(team string, board *appCanvas) map[string][]string {
	missing := map[string][]string{}
	var has map[string]bool
	for id, part := range board.Parts {
		for _, key := range part.Keys {
			if has == nil {
				if has = appCanvasSettings(team); has == nil { // hi can't read them now, so it says nothing
					return missing
				}
			}
			if !has[key] {
				missing[id] = append(missing[id], key)
			}
		}
	}
	return missing
}

// appCanvasSettings are the names of what production's app gets.
func appCanvasSettings(team string) map[string]bool {
	has := map[string]bool{}
	secrets, err := loadAppSecrets(team)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil
	}
	has["SLACK_BOT_TOKEN"], has["SLACK_APP_TOKEN"] = secrets.SlackBotToken != "", secrets.SlackAppToken != ""
	for _, maps := range []appSettingMaps{appEnvMaps(&secrets), appFileMaps(&secrets)} {
		for _, set := range []*map[string]string{maps.both, maps.production} {
			for key := range *set {
				has[key] = true
			}
		}
	}
	config, _ := loadApp(team)
	for _, scope := range []string{"", appSlotProduction} {
		for key := range config.EnvFrom[scope] {
			has[key] = true
		}
	}
	for key := range appBoxEnvReserved { // hi's own, which every app gets
		has[key] = true
	}
	return has
}

// canvasView is the board as the page gets it now.
func (b *appBroker) canvasView(board *appCanvas) appCanvasView {
	return appCanvasView{Rev: board.Rev, Live: appCanvasLive(b.team), Runs: appCanvasRuns(b.team, board, time.Now()), Missing: appCanvasMissing(b.team, board),
		Waits: appCanvasWaits(b.team), Past: appCanvasPast(b.team)}
}
