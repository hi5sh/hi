package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// Backups: where they go and how long they are kept.

// appBackupsCommand is hi app backups <name> [--offsite <url>|off]
// [--keep d,w,m] [--show-key].
func appBackupsCommand(args []string, stdin io.Reader, stdout io.Writer) error {
	var name, offsite, keep, region string
	var showKey bool
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case (arg == "--offsite" || arg == "--keep" || arg == "--region") && i+1 < len(args):
			switch arg {
			case "--offsite":
				offsite = args[i+1]
			case "--keep":
				keep = args[i+1]
			default:
				region = args[i+1]
			}
			i++
		case arg == "--show-key":
			showKey = true
		case strings.HasPrefix(arg, "-"):
			return usageError{"usage: hi app backups <name> [--offsite s3:https://<host>/<bucket>[/<path>] [--region <region>] | --offsite server | --offsite off] [--keep <daily>,<weekly>,<monthly> | --keep default] [--show-key]"}
		case name == "":
			name = arg
		default:
			return usageError{"usage: hi app backups <name> [--offsite ...] [--keep ...] [--show-key]"}
		}
	}
	if name == "" {
		return usageError{"name the app: hi app backups <name>"}
	}
	config, err := loadTeam(name)
	if err != nil {
		return err
	}
	if showKey {
		key, err := readSecretFile(appSnapshotKeySecret(name))
		if err != nil {
			return errors.New("the app has no snapshots yet, so no key; hi app snapshot takes the first")
		}
		fmt.Fprintln(stdout, strings.TrimSpace(string(key)))
		return nil
	}
	own := appBackups{}
	if config.Backups != nil {
		own = *config.Backups
	}
	changed := false
	if keep == "default" {
		own.Daily, own.Weekly, own.Monthly, changed = 0, 0, 0, true
	} else if keep != "" {
		counts, err := appParseKeep(keep)
		if err != nil {
			return err
		}
		own.Daily, own.Weekly, own.Monthly, changed = counts[0], counts[1], counts[2], true
	}
	bucketWord := offsite == appOffsiteOff || offsite == appOffsiteServer
	if region == "" && offsite != "" && !bucketWord {
		region = appBucketRegion(offsite)
	}
	if region != "" {
		if bucketWord || offsite == "" && own.Offsite == "" {
			return usageError{"--region is the app's own bucket's: give it with --offsite s3:https://<host>/<bucket>"}
		}
		own.Region, changed = region, true
	}
	switch {
	case offsite == "":
	case bucketWord:
		if offsite == appOffsiteServer && !loadServerBackups().on() {
			return errors.New("the server has no bucket yet: an admin sets it on the admin page's Backups, or with hi server backups --bucket s3:https://<host>/<bucket>")
		}
		own.Use, own.Offsite, own.Region, changed = offsite, "", "", true
		if secrets, err := loadTeamSecrets(name); err == nil && (secrets.BackupKeyID != "" || secrets.BackupSecret != "") {
			secrets.BackupKeyID, secrets.BackupSecret = "", ""
			if err := saveTeamSecrets(name, secrets); err != nil {
				return err
			}
		}
	default:
		if !strings.HasPrefix(offsite, "s3:https://") && !strings.HasPrefix(offsite, "s3:http://") {
			return usageError{"--offsite takes an S3-compatible bucket as restic names it: s3:https://<host>/<bucket>[/<path>], or server, or off"}
		}
		if err := appCheckBucket(offsite); err != nil {
			return usageError{err.Error()}
		}
		secrets, err := loadTeamSecrets(name)
		if err != nil {
			return err
		}
		id, secret, err := appAskBucketKeys(stdin, stdout, "HI_APP_S3_ACCESS_KEY_ID", "HI_APP_S3_SECRET_ACCESS_KEY")
		if err != nil {
			return err
		}
		secrets.BackupKeyID, secrets.BackupSecret = id, secret
		if err := saveTeamSecrets(name, secrets); err != nil {
			return err
		}
		own.Use, own.Offsite, changed = appOffsiteOwn, offsite, true
	}
	if changed {
		config.Backups = &own
		if err := saveTeam(config); err != nil {
			return err
		}
	}
	server := loadServerBackups()
	backups := config.backupsWith(server)
	if offsite == appOffsiteServer {
		fmt.Fprintf(stdout, "App %s uses the server's bucket: hi copies it after its next snapshot, or now with hi server backups now %s.\n", name, name)
	} else if backups.Offsite != "" && (offsite != "" && offsite != appOffsiteOff || region != "") {
		if err := appSnapshotRepo(name); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Copying the app's snapshots to %s…\n", backups.Offsite)
		if err := appCopyOffsite(name, false); err != nil {
			return fmt.Errorf("the bucket is saved, but the copy failed: %w", err)
		}
	}
	fmt.Fprintf(stdout, "App %s's snapshots are in %s.\n", name, appSnapshotsDir(name))
	fmt.Fprintf(stdout, "hi keeps the last %d days, %d weeks, and %d months, everything from the last week, and every snapshot taken before a release.\n", backups.Daily, backups.Weekly, backups.Monthly)
	switch use := config.offsiteUse(server); {
	case backups.Offsite != "":
		which := "the app's own bucket"
		if use == appOffsiteServer {
			which = "the server's bucket"
		}
		fmt.Fprintf(stdout, "Each one is copied to %s, %s.\n", which, backups.Offsite)
		where := appSnapshotKey(name)
		if appSnapshotKeySecret(name).inVault() {
			where = "the server's vault"
		}
		fmt.Fprintf(stdout, "They are encrypted with the key in %s; keep a copy somewhere other than this machine (hi app backups %s --show-key), or the bucket can't be read if the machine is lost.\n", where, name)
	case use == appOffsiteOff && server.on():
		fmt.Fprintf(stdout, "They are only on this machine: copies to the server's bucket are off for this app (hi app backups %s --offsite server turns them on).\n", name)
	default:
		fmt.Fprintf(stdout, "They are only on this machine: an admin sets the server's bucket (Backups, on the admin page), or hi app backups %s --offsite s3:https://<host>/<bucket> copies this app's to a bucket of its own.\n", name)
	}
	return nil
}

// appParseKeep is --keep's daily, weekly, and monthly counts.
func appParseKeep(keep string) ([3]int, error) {
	var counts [3]int
	bad := usageError{"--keep takes three counts, daily, weekly, and monthly: --keep 7,4,6"}
	parts := strings.Split(keep, ",")
	if len(parts) != 3 {
		return counts, bad
	}
	for i, part := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 0 || n > 1000 {
			return counts, bad
		}
		counts[i] = n
	}
	if counts[0]+counts[1]+counts[2] == 0 {
		return counts, bad
	}
	return counts, nil
}

// appAskBucketKeys is a bucket's key ID and secret, from the environment
// or asked without echo.
func appAskBucketKeys(stdin io.Reader, stdout io.Writer, idEnv, secretEnv string) (id, secret string, err error) {
	id, secret = os.Getenv(idEnv), os.Getenv(secretEnv)
	if id == "" {
		if id, err = appAskSecret(stdin, stdout, "The bucket's access key ID"); err != nil {
			return "", "", err
		}
	}
	if secret == "" {
		if secret, err = appAskSecret(stdin, stdout, "Its secret access key"); err != nil {
			return "", "", err
		}
	}
	return id, secret, nil
}
