package cli

import (
	"fmt"
	"io"
	"strconv"
	"strings"
)

// hi app rollback, on the host.

// appRollbackCommand is hi app rollback <name> v2 [--code-only] [--yes]:
// production back on an earlier release, with its data as that release
// left it. An owner on the machine needs no yes in the channel; the team's
// service does it, so the team must be up.
func appRollbackCommand(args []string, stdin io.Reader, stdout io.Writer) error {
	var codeOnly, yes bool
	var words []string
	for _, arg := range args {
		switch {
		case arg == "--code-only":
			codeOnly = true
		case arg == "--yes" || arg == "-y":
			yes = true
		case strings.HasPrefix(arg, "-"):
			return usageError{"unknown option " + arg}
		default:
			words = append(words, arg)
		}
	}
	if len(words) != 2 || !appVersionArg.MatchString(words[1]) {
		return usageError{"usage: hi app rollback <name> v2 [--code-only] [--yes]"}
	}
	team := words[0]
	if _, err := loadTeam(team); err != nil {
		return err
	}
	version, _ := strconv.Atoi(strings.TrimPrefix(words[1], "v"))
	versions, err := loadTeamVersions(team)
	if err != nil {
		return err
	}
	if _, ok := versions.release(version); !ok {
		return fmt.Errorf("app %s has no v%d; hi app status %s shows its versions", team, version, team)
	}
	if version == versions.Production {
		return fmt.Errorf("production is on v%d already", version)
	}
	if codeOnly {
		fmt.Fprintf(stdout, "This puts app %s's production back on v%d's code (it is on v%d). Production's data stays as it is.\n", team, version, versions.Production)
	} else {
		left, ok := versions.leftSnapshot(version)
		if !ok {
			return fmt.Errorf("hi has no snapshot of production's data as v%d left it (hi snapshots it when production moves, since v0.55.0); --code-only puts back its code alone", version)
		}
		fmt.Fprintf(stdout, "This puts app %s's production back on v%d (it is on v%d), with production's data as v%d left it, %s (snapshot %s).\n",
			team, version, versions.Production, version, left.At.Local().Format("Mon Jan 2 at 15:04"), left.Snapshot)
		fmt.Fprintf(stdout, "What was entered in production since is set aside in a snapshot hi takes first; hi app rollback %s v%d puts it back.\n", team, versions.Production)
	}
	fmt.Fprintln(stdout, "The lead's memory, the tasks, and the channel's log stay as they are. hi posts it in the channel.")
	if err := confirm(stdin, stdout, yes, fmt.Sprintf("Roll production back to v%d?", version)); err != nil {
		return err
	}
	var result appReleaseResult
	asked, err := appHostCall(team, "/rollback", appHostRollback{Version: version, CodeOnly: codeOnly, Who: currentUserName()}, &result)
	if !asked {
		return fmt.Errorf("app %s isn't up, or runs a hi from before rollback; hi app up %s, then try again", team, team)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Production is on v%d now (it was on v%d).", result.Release.Version, result.Previous)
	if result.DataFrom != "" {
		fmt.Fprintf(stdout, " Its data is from snapshot %s; what was entered since is in snapshot %s.", result.DataFrom, result.Snapshot)
	}
	fmt.Fprintln(stdout)
	if result.Warning != "" {
		fmt.Fprintln(stdout, result.Warning)
	}
	return nil
}

// appForgetRestoredIncidents takes out of run/ the incidents a restore
// took away: run/ stays across a restore, and a job, a silent app, or the
// workers whose incident is gone would never have one opened again.
func appForgetRestoredIncidents(team string) error {
	there := func(id string) bool {
		_, err := loadTeamIncident(team, id)
		return err == nil
	}
	// With the lock the app's service takes for this file (jobsLock).
	if unlock, err := lockFile(appJobsStatePath(team) + ".lock"); err == nil {
		defer unlock()
	}
	state := loadTeamJobsState(team)
	for _, watch := range state.Jobs {
		if watch.Open != "" && !there(watch.Open) {
			watch.Open, watch.Alerted = "", ""
		}
	}
	if state.SilentIncident != "" && !there(state.SilentIncident) {
		state.SilentIncident = ""
	}
	if state.WorkersIncident != "" && !there(state.WorkersIncident) {
		state.WorkersIncident = ""
	}
	return saveTeamJobsState(team, state)
}
