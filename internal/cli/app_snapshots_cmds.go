package cli

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// hi app snapshot and snapshots, on the host.

// appSnapshotCommand is hi app snapshot <name> [--daily].
func appSnapshotCommand(args []string, stdout io.Writer) error {
	kind := appSnapshotManual
	var words []string
	for _, arg := range args {
		switch {
		case arg == "--daily":
			kind = appSnapshotDaily
		case strings.HasPrefix(arg, "-"):
			return usageError{"unknown option " + arg}
		default:
			words = append(words, arg)
		}
	}
	if len(words) != 1 {
		return usageError{"usage: hi app snapshot <name>"}
	}
	team := words[0]
	if _, err := loadTeam(team); err != nil {
		return err
	}
	var snapshot appSnapshot
	asked, err := appHostCall(team, "/snapshot", appSnapshotRequest{Kind: kind}, &snapshot)
	if !asked {
		// The team is down: nothing holds the locks, but production's box
		// may still run.
		if snapshot, err = appTakeSnapshot(team, kind, "", appPause); err == nil {
			if afterErr := appAfterSnapshot(team, kind); afterErr != nil {
				snapshot.Warning = strings.TrimSpace(snapshot.Warning + " " + appCapitalize(afterErr.Error()) + ".")
			}
		}
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Snapshot %s of app %s: %s, %s new.\n", snapshot.ID, team, qSize(snapshot.Size), qSize(snapshot.Added))
	if snapshot.Warning != "" {
		fmt.Fprintln(stdout, "Note: "+snapshot.Warning)
	}
	if asked {
		if config, err := loadTeam(team); err == nil && config.backups().Offsite != "" {
			fmt.Fprintln(stdout, "The app copies it offsite now; hi app snapshots shows when it's there.")
		}
	}
	return nil
}

// appSnapshotsCommand is hi app snapshots <name>.
func appSnapshotsCommand(name string, stdout io.Writer) error {
	config, err := loadTeam(name)
	if err != nil {
		return err
	}
	snapshots, err := appListSnapshots(name)
	if err != nil {
		return err
	}
	status := loadTeamSnapshotStatus(name)
	backups := config.backups()
	fmt.Fprintf(stdout, "Snapshots of app %s, in %s.\n", name, appSnapshotsDir(name))
	if backups.Offsite != "" {
		fmt.Fprintf(stdout, "Copied to %s.\n", backups.Offsite)
	}
	if status.Failed != "" {
		fmt.Fprintf(stdout, "The last one failed, %s: %s\n", status.FailedAt.Local().Format("Jan 2 15:04"), status.Failed)
	}
	if status.CopyFailed != "" {
		fmt.Fprintf(stdout, "The last copy offsite failed, %s: %s\n", status.CopyFailedAt.Local().Format("Jan 2 15:04"), status.CopyFailed)
	}
	if backups.Offsite != "" && status.KeySealFailed != "" {
		fmt.Fprintf(stdout, "The snapshot key isn't beside them, sealed to the recovery key: %s\n", status.KeySealFailed)
	} else if backups.Offsite != "" && status.KeySealed != "" {
		fmt.Fprintf(stdout, "Their key is beside them, sealed to the vault's recovery key: with it, hi app restore %s --from %s reads them on another machine.\n", name, backups.Offsite)
	}
	if len(snapshots) == 0 {
		fmt.Fprintf(stdout, "\nNone yet. hi app snapshot %s takes one; the app takes one daily while it is up.\n", name)
		return nil
	}
	fmt.Fprintln(stdout)
	table := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	header := "ID\tTAKEN\tWHY\tSIZE\tNEW"
	if backups.Offsite != "" {
		header += "\tOFFSITE"
	}
	fmt.Fprintln(table, header)
	for _, snapshot := range snapshots {
		line := fmt.Sprintf("%s\t%s\t%s\t%s\t%s", snapshot.ID, snapshot.Time.Local().Format("2006-01-02 15:04"), snapshot.why(), qSize(snapshot.Size), qSize(snapshot.Added))
		if backups.Offsite != "" {
			offsite := "not yet"
			if status.CopiedOffsite == backups.Offsite && !snapshot.Time.After(status.Copied) {
				offsite = "yes"
			}
			line += "\t" + offsite
		}
		fmt.Fprintln(table, line)
	}
	table.Flush()
	fmt.Fprintf(stdout, "\nhi app restore %s <ID> puts the app back as it was then.\n", name)
	return nil
}

// appSnapshotLine is hi app status's line about snapshots.
func appSnapshotLine(name string) string {
	config, err := loadTeam(name)
	if err != nil {
		return ""
	}
	status := loadTeamSnapshotStatus(name)
	var line string
	switch {
	case status.Failed != "":
		line = fmt.Sprintf("Snapshots: the last one failed, %s: %s", status.FailedAt.Local().Format("Jan 2 15:04"), status.Failed)
	case status.Last != nil:
		line = fmt.Sprintf("Snapshots: the last was %s, %s (%s).", status.Last.ID, status.Last.Time.Local().Format("Jan 2 15:04"), status.Last.why())
	default:
		line = "Snapshots: none yet."
	}
	if offsite := config.backups().Offsite; offsite == "" {
		line += " Not copied offsite (hi app backups)."
	} else if status.CopyFailed != "" {
		line += fmt.Sprintf(" The last copy to %s failed, %s: %s", offsite, status.CopyFailedAt.Local().Format("Jan 2 15:04"), status.CopyFailed)
	} else if status.CopiedOffsite == offsite {
		line += fmt.Sprintf(" Copied offsite %s.", status.Copied.Local().Format("Jan 2 15:04"))
	}
	return line
}
