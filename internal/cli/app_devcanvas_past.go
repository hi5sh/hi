package cli

// The board as it was at each release (docs/specs/approved/
// hi_app_dev_canvas.md, release 4): a copy, dev-canvas-at/v5.json in the
// app's folder, to look back at. And whether the board is still true: the
// files its parts name that the app hasn't got any more.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// appCanvasKeep is how many copies hi keeps, the newest.
const appCanvasKeep = 100

func appCanvasPastPath(team string, version int) string {
	return filepath.Join(appDir(team), "dev-canvas-at", fmt.Sprintf("v%d.json", version))
}

// keepAppCanvasAt copies the board for a release. An empty board has no
// copy.
func keepAppCanvasAt(team string, version int) error {
	board, err := loadAppCanvas(team)
	if err != nil {
		return err
	}
	if len(board.Parts)+len(board.Notes)+len(board.Ink) == 0 {
		return nil
	}
	data, err := os.ReadFile(appCanvasPath(team))
	if err != nil {
		return err
	}
	path := appCanvasPastPath(team, version)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := writeFileAtomic(path, data, 0o600); err != nil {
		return err
	}
	if versions := appCanvasPast(team); len(versions) > appCanvasKeep {
		for _, old := range versions[appCanvasKeep:] {
			os.Remove(appCanvasPastPath(team, old))
		}
	}
	return nil
}

// appCanvasPast are the releases with a copy of the board, newest first.
func appCanvasPast(team string) []int {
	entries, _ := os.ReadDir(filepath.Dir(appCanvasPastPath(team, 1)))
	var versions []int
	for _, entry := range entries {
		name, isVersion := strings.CutPrefix(strings.TrimSuffix(entry.Name(), ".json"), "v")
		if n, err := strconv.Atoi(name); isVersion && err == nil && n > 0 {
			versions = append(versions, n)
		}
	}
	slices.Sort(versions)
	slices.Reverse(versions)
	return versions
}

// appCanvasAt is a copy, as the page gets it: with what was live then.
type appCanvasAt struct {
	Version int         `json:"version"`
	At      time.Time   `json:"at,omitzero"`
	Canvas  *appCanvas  `json:"canvas"`
	Live    map[int]int `json:"live"`
}

func loadAppCanvasAt(team string, version int) (*appCanvasAt, error) {
	board, err := readAppCanvas(appCanvasPastPath(team, version))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("hi has no board from v%d", version)
	}
	if err != nil {
		return nil, err
	}
	past := &appCanvasAt{Version: version, Canvas: board, Live: appCanvasLiveAt(team, version)}
	if versions, err := loadAppVersions(team); err == nil {
		for _, release := range versions.Releases {
			if release.Version == version {
				past.At = release.Released
			}
		}
	}
	return past, nil
}

// canvasGone says which files the parts name that dev hasn't got: hi can
// tell without an agent. It is for the agent that checks the board.
func (b *appBroker) canvasGone(board *appCanvas) string {
	config, err := loadApp(b.team)
	if err != nil {
		return ""
	}
	out, err := appGit(b.repo, "ls-tree", "-r", "--name-only", config.Branch)
	if err != nil || strings.TrimSpace(out) == "" {
		return ""
	}
	have, live := "\n"+strings.TrimSpace(out)+"\n", appCanvasLive(b.team)
	var gone []string
	for id, part := range board.Parts {
		// What isn't released yet can be in its workspace alone.
		if part.From != "code" && !slices.ContainsFunc(part.Tasks, func(n int) bool { return live[n] > 0 }) {
			continue
		}
		var files []string
		for _, file := range part.Files {
			// A folder is there when something in it is.
			if !strings.Contains(have, "\n"+file+"\n") && !strings.Contains(have, "\n"+strings.TrimSuffix(file, "/")+"/") {
				files = append(files, file)
			}
		}
		if len(files) > 0 {
			gone = append(gone, id+" ("+strings.Join(files, ", ")+")")
		}
	}
	slices.Sort(gone)
	if len(gone) > 20 {
		gone = append(gone[:20], fmt.Sprintf("and %d more parts", len(gone)-20))
	}
	if len(gone) == 0 {
		return ""
	}
	return " These parts name files that dev does not have: " + strings.Join(gone, "; ") + "."
}
