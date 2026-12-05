package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// hi app restore: an app back from a snapshot.

// appRestoreHooks are what a restore does outside the folder; tests
// replace them.
var (
	// appStopProduction removes production's box, which runs outside the
	// team's service; the team starts it again on its link.
	appStopProduction = func(team string) {
		state, ok := loadAppSlot(team, appSlotProduction)
		if !ok || state.Container == "" {
			return
		}
		if engine, _, err := detectBoxEngine(); err == nil {
			engine.output("rm", "-f", state.Container)
		}
	}
	appRestorePost = func(config appConfig, text string) error {
		secrets, err := loadAppSecrets(config.Name)
		if err != nil {
			return err
		}
		_, err = appLiveChannel(config, secrets.SlackBotToken).post(config.opsChannel(), text)
		return err
	}
)

// appRestoreCommand is hi app restore <name> <snapshot> [--code] [--yes].
func appRestoreCommand(args []string, stdin io.Reader, stdout io.Writer) error {
	var code, yes bool
	var words []string
	var from, region, folder string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		value := func() string {
			if _, after, ok := strings.Cut(arg, "="); ok {
				return after
			}
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch {
		case arg == "--code":
			code = true
		case arg == "--yes" || arg == "-y":
			yes = true
		case arg == "--from" || strings.HasPrefix(arg, "--from="):
			from = value()
		case arg == "--region" || strings.HasPrefix(arg, "--region="):
			region = value()
		case arg == "--folder" || strings.HasPrefix(arg, "--folder="):
			folder = value()
		case strings.HasPrefix(arg, "-"):
			return usageError{"unknown option " + arg}
		default:
			words = append(words, arg)
		}
	}
	if from != "" {
		if len(words) < 1 || len(words) > 2 {
			return usageError{"usage: hi app restore <name> [<snapshot ID | latest>] --from s3:https://<host>/<bucket>[/<path>] [--region <region>] [--folder <folder>]"}
		}
		which := ""
		if len(words) == 2 {
			which = words[1]
		}
		return appRestoreFrom(words[0], from, firstNonEmpty(region, appBucketRegion(from)), folder, which, stdin, stdout)
	}
	if len(words) != 2 {
		return usageError{"usage: hi app restore <name> <snapshot ID | latest | v3 | 2026-10-12> [--code] [--yes]"}
	}
	team := words[0]
	config, err := loadApp(team)
	if err != nil {
		return err
	}
	snapshots, err := appListSnapshots(team)
	if err != nil {
		return err
	}
	snapshot, err := appFindSnapshot(snapshots, words[1])
	if err != nil {
		return err
	}
	dir := appDir(team)
	code = code || !fileExists(filepath.Join(dir, "repo"))
	fmt.Fprintf(stdout, "This puts app %s back as it was %s, in snapshot %s (%s):\n", team, snapshot.Time.Local().Format("Mon Jan 2 at 15:04"), snapshot.ID, snapshot.why())
	fmt.Fprintln(stdout, "  the lead's memory     lead/, memory/")
	fmt.Fprintln(stdout, "  the app's record     versions.json, tasks/, incidents/, channel/, logs/")
	fmt.Fprintln(stdout, "  the app's data        app/")
	if code {
		fmt.Fprintln(stdout, "  the code              repo/")
	} else {
		fmt.Fprintln(stdout, "The code (repo/) stays as it is; --code puts it back too.")
	}
	fmt.Fprintln(stdout, "The app's settings (app.json, secrets.json) and its NetBird identities stay. The app and its dev box stop while it's done, and hi takes a snapshot of how it is now first, so this can be undone.")
	if err := confirm(stdin, stdout, yes, "Restore app "+team+"?"); err != nil {
		return err
	}

	wasUp := appState(team) == "up"
	if wasUp {
		fmt.Fprintf(stdout, "Stopping app %s…\n", team)
		if out, err := appSystemctl("stop", appUnitName(team)); err != nil {
			return fmt.Errorf("systemctl --user stop %s: %s", appUnitName(team), qFirstLine(out, err.Error()))
		}
	}
	start := func() {
		if wasUp {
			if out, err := appSystemctl("start", appUnitName(team)); err != nil {
				fmt.Fprintf(stdout, "The app didn't start again: %s. hi app up %s starts it.\n", qFirstLine(out, err.Error()), team)
			}
		}
	}
	appStopProduction(team)
	// The dev box runs on dev/'s folders, which the restore swaps: it
	// stops, and the app's start brings it back on the restored ones.
	appStopDevBox(team)
	// A restore that was cut off in its swap (a power cut) left part of
	// the app set aside: it goes back first, so the snapshot of how
	// things are has it, and this restore doesn't remove it.
	if err := appSwapRecover(dir); err != nil {
		start()
		return fmt.Errorf("nothing was restored: an earlier restore was cut off, and what it set aside didn't go back: %w", err)
	}
	before, err := appTakeSnapshot(team, appSnapshotRestore, snapshot.ID, appNoPause)
	if err != nil {
		start()
		return fmt.Errorf("nothing was restored: the snapshot of how things are now failed: %w", err)
	}
	fmt.Fprintf(stdout, "Snapshot %s has how things were.\n", before.ID)

	restored := filepath.Join(dir, ".restore-"+snapshot.ID)
	os.RemoveAll(restored)
	restoreArgs := []string{"restore", snapshot.ID, "--quiet", "--target", restored, "--exclude", "/run", "--exclude", "/secrets.json", "--exclude", "/" + appConfigFile, "--exclude", "/" + legacyAppConfigFile}
	if !code {
		restoreArgs = append(restoreArgs, "--exclude", "/repo")
	}
	if _, err := appRestic(appResticEnv(team), dir, restoreArgs...); err != nil {
		os.RemoveAll(restored)
		start()
		return fmt.Errorf("nothing was restored: %w", err)
	}
	if err := appSwapRestored(dir, restored, code); err != nil {
		start()
		return err
	}
	if err := appForgetRestoredIncidents(team); err != nil {
		fmt.Fprintf(stdout, "hi: the app's watch on its jobs: %v\n", err)
	}
	if wasUp {
		fmt.Fprintf(stdout, "Starting app %s…\n", team)
	}
	start()

	what := "the lead's memory, the tasks, the channel's log, and the app's data"
	if code {
		what += ", and the code"
	}
	text := fmt.Sprintf(":rewind: *The app is back as it was %s* (snapshot %s, %s): %s. What changed since is in snapshot %s; hi app restore %s %s on the machine puts it back.",
		snapshot.Time.Local().Format("Mon Jan 2 at 15:04"), snapshot.ID, snapshot.why(), what, before.ID, team, before.ID)
	if err := appRestorePost(config, text); err != nil {
		fmt.Fprintf(stdout, "The channel wasn't told: %v\n", err)
	}
	fmt.Fprintf(stdout, "App %s is back as it was in snapshot %s. Snapshot %s undoes it: hi app restore %s %s\n", team, snapshot.ID, before.ID, team, before.ID)
	return nil
}

// appSwapRestored moves what a snapshot holds out of the team's folder and
// the restored copy in, then deletes the old. The settings (app.json,
// secrets.json) and run/ stay, and repo/ unless code. On failure it moves
// the old back.
func appSwapRestored(dir, restored string, code bool) error {
	// What no snapshot holds stays: the settings, run/, the peers'
	// NetBird identities (net/, and the dev box's in dev/), and the dev
	// box's setup key. dev/ is swapped one level down, around those.
	stays := func(rel string) bool {
		switch rel {
		case "secrets.json", appConfigFile, appConfigFile + ".lock", legacyAppConfigFile, "run", "net", "dev",
			filepath.Join("dev", "netbird"), filepath.Join("dev", appDevSetupKey):
			return true
		}
		return strings.HasPrefix(rel, ".restore-") || rel == "repo" && !code
	}
	old := restored + "-old"
	os.RemoveAll(old)
	if err := os.MkdirAll(filepath.Join(old, "dev"), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(old, appSwapMark), nil, 0o600); err != nil {
		return err
	}
	var movedOut, movedIn []string
	undo := func(cause error) error {
		for _, rel := range movedIn {
			os.RemoveAll(filepath.Join(dir, rel))
		}
		for _, rel := range movedOut {
			os.Rename(filepath.Join(old, rel), filepath.Join(dir, rel))
		}
		os.RemoveAll(old)
		os.RemoveAll(restored)
		return fmt.Errorf("nothing was restored: %w", cause)
	}
	for _, level := range []string{"", "dev"} {
		current, err := os.ReadDir(filepath.Join(dir, level))
		if err != nil && !(level == "dev" && errors.Is(err, fs.ErrNotExist)) {
			return undo(err)
		}
		for _, entry := range current {
			rel := filepath.Join(level, entry.Name())
			if stays(rel) {
				continue
			}
			if err := os.Rename(filepath.Join(dir, rel), filepath.Join(old, rel)); err != nil {
				return undo(err)
			}
			movedOut = append(movedOut, rel)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "dev"), 0o700); err != nil {
		return undo(err)
	}
	for _, level := range []string{"", "dev"} {
		incoming, err := os.ReadDir(filepath.Join(restored, level))
		if err != nil && !(level == "dev" && errors.Is(err, fs.ErrNotExist)) {
			return undo(err)
		}
		for _, entry := range incoming {
			rel := filepath.Join(level, entry.Name())
			if stays(rel) {
				continue
			}
			if err := os.Rename(filepath.Join(restored, rel), filepath.Join(dir, rel)); err != nil {
				return undo(err)
			}
			movedIn = append(movedIn, rel)
		}
	}
	os.RemoveAll(old)
	os.RemoveAll(restored)
	return nil
}

// appSwapMark is the file that says a folder set aside is a whole-app
// swap's (the app's entries, each under its own name), not a data
// restore's, which is production's data folder itself.
const appSwapMark = ".hi-swap"

// appSwapRecover puts back what a whole-app restore set aside and never
// finished with: each entry returns to its place, over what the restore
// had put there. The next restore began by removing that folder, and
// the app's own files with it.
func appSwapRecover(dir string) error {
	asides, _ := filepath.Glob(filepath.Join(dir, ".restore-*-old"))
	for _, old := range asides {
		if !fileExists(filepath.Join(old, appSwapMark)) {
			continue
		}
		for _, level := range []string{"dev", ""} {
			entries, _ := os.ReadDir(filepath.Join(old, level))
			for _, entry := range entries {
				rel := filepath.Join(level, entry.Name())
				if rel == "dev" || rel == appSwapMark {
					continue
				}
				if err := os.RemoveAll(filepath.Join(dir, rel)); err != nil {
					return err
				}
				if err := os.MkdirAll(filepath.Join(dir, level), 0o700); err != nil {
					return err
				}
				if err := os.Rename(filepath.Join(old, rel), filepath.Join(dir, rel)); err != nil {
					return err
				}
			}
		}
		if err := os.RemoveAll(old); err != nil {
			return err
		}
	}
	return nil
}
