package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Snapshots of a team: the lead's memory, the team's record, and the app's
// data, as they were. restic keeps them, encrypted and deduplicated, in a
// repository per team outside the team's folder, so they outlast it, and
// copies them to an S3-compatible bucket when the team has one. The team's
// service takes them without stopping: the broker's locks, then a pause of
// the boxes that write, for a pass that reads only what changed since a
// first pass taken while they ran. See
// docs/specs/approved/hi_app_snapshots.md.

const (
	appSnapshotDaily   = "daily"
	appSnapshotRelease = "release" // before a release; its label is the version
	appSnapshotManual  = "manual"
	appSnapshotRestore = "restore" // before a restore; its label is the snapshot restored
	// appSnapshotWarmup is the pass before the boxes pause, forgotten
	// once the snapshot is taken.
	appSnapshotWarmup = "warmup"

	appSnapshotTag = "hi-team"
	// appSnapshotKeepWithin keeps everything this recent, whatever the
	// daily, weekly, and monthly counts say.
	appSnapshotKeepWithin = "7d"
)

// appSnapshotKeep is the retention when app.json sets none.
var appSnapshotKeep = appBackups{Daily: 7, Weekly: 4, Monthly: 6}

// appBackups is app.json's "backups": how long snapshots are kept, and
// where they are copied. The bucket's keys are in secrets.json.
type appBackups struct {
	// Use is where the snapshots are copied: "server" (the server's
	// bucket), "own" (Offsite, with the app's own keys), or "off". Unset,
	// an app with an Offsite of its own uses it, and any other follows the
	// server (hi_server_backups.md).
	Use     string `json:"use,omitempty"`
	Offsite string `json:"offsite,omitempty"` // a restic repository, s3:https://<host>/<bucket>[/<path>]
	// Region is the bucket's; restic hangs looking it up from most
	// S3-compatible services, which take us-east-1.
	Region  string `json:"region,omitempty"`
	Daily   int    `json:"keep_daily,omitempty"`
	Weekly  int    `json:"keep_weekly,omitempty"`
	Monthly int    `json:"keep_monthly,omitempty"`
	// Server says Offsite is the app's folder in the server's bucket,
	// reached with the server's keys; backups() sets it, app.json never.
	Server bool `json:"-"`
}

func (config appConfig) backups() appBackups {
	return config.backupsWith(loadServerBackups())
}

// backupsWith is the app's backups as it keeps them, with the server's
// bucket and plan filling in what the app doesn't set.
func (config appConfig) backupsWith(server serverBackups) appBackups {
	backups := appSnapshotKeep
	if server.Daily+server.Weekly+server.Monthly > 0 {
		backups.Daily, backups.Weekly, backups.Monthly = server.Daily, server.Weekly, server.Monthly
	}
	own := appBackups{}
	if config.Backups != nil {
		own = *config.Backups
	}
	if own.Daily+own.Weekly+own.Monthly > 0 {
		backups.Daily, backups.Weekly, backups.Monthly = own.Daily, own.Weekly, own.Monthly
	}
	backups.Use = own.Use
	switch config.offsiteUse(server) {
	case appOffsiteOwn:
		backups.Offsite, backups.Region = own.Offsite, own.Region
	case appOffsiteServer:
		backups.Offsite, backups.Region, backups.Server = server.appAddress(config.Name), server.region(), true
	}
	return backups
}

// Where an app's snapshots are copied (offsiteUse).
const (
	appOffsiteServer = "server" // the server's bucket
	appOffsiteOwn    = "own"    // a bucket of its own
	appOffsiteOff    = "off"    // turned off
	appOffsiteNone   = "none"   // nowhere: the server has no bucket, or doesn't copy apps that haven't chosen
)

// offsiteUse says where the app's snapshots are copied. An own address
// with no bucket in it (hi before v2.6.267 saved one) counts as unset.
func (config appConfig) offsiteUse(server serverBackups) string {
	use, offsite := "", ""
	if config.Backups != nil {
		use, offsite = config.Backups.Use, config.Backups.Offsite
	}
	ownOK := strings.HasPrefix(offsite, "/") || offsite != "" && appCheckBucket(offsite) == nil
	switch use {
	case appOffsiteOff:
		return appOffsiteOff
	case appOffsiteOwn:
		if ownOK {
			return appOffsiteOwn
		}
	case appOffsiteServer:
		if server.on() {
			return appOffsiteServer
		}
		return appOffsiteNone
	case "":
		if ownOK {
			return appOffsiteOwn
		}
	}
	if server.on() && !server.AppsOff {
		return appOffsiteServer
	}
	return appOffsiteNone
}

// appOffsiteBucket is the keys an app's copies are signed with: the
// server's, or its own.
func appOffsiteBucket(team string, backups appBackups) (appBucket, error) {
	if backups.Server {
		return loadServerBucket(loadServerBackups())
	}
	secrets, err := loadTeamSecrets(team)
	if err != nil {
		return appBucket{}, err
	}
	return appBucket{KeyID: secrets.BackupKeyID, Secret: secrets.BackupSecret, Region: backups.Region}, nil
}

// appSnapshot is one snapshot, as hi shows it.
type appSnapshot struct {
	ID      string    `json:"id"` // restic's short ID
	Time    time.Time `json:"time"`
	Kind    string    `json:"kind"`
	Label   string    `json:"label,omitempty"`
	Added   int64     `json:"added,omitempty"` // bytes this snapshot added
	Size    int64     `json:"size,omitempty"`  // bytes it holds
	Warning string    `json:"warning,omitempty"`
}

// why says why the snapshot was taken.
func (s appSnapshot) why() string {
	switch s.Kind {
	case appSnapshotDaily:
		return "daily"
	case appSnapshotRelease:
		return "before " + s.Label
	case appSnapshotRestore:
		return "before restoring " + s.Label
	case appSnapshotManual:
		return "by hand"
	}
	return s.Kind
}

// appSnapshotStatus is status.json beside the repository: what hi app
// status shows about snapshots.
type appSnapshotStatus struct {
	Last     *appSnapshot `json:"last,omitempty"`
	Failed   string       `json:"failed,omitempty"` // the last attempt's error, until one succeeds
	FailedAt time.Time    `json:"failed_at,omitzero"`
	// Copied is when the last copy offsite finished: every snapshot taken
	// before it is in the bucket.
	Copied        time.Time `json:"copied,omitzero"`
	CopyFailed    string    `json:"copy_failed,omitempty"`
	CopyFailedAt  time.Time `json:"copy_failed_at,omitzero"`
	CopiedOffsite string    `json:"copied_offsite,omitempty"` // the bucket Copied is about
	// KeySealed marks the hi-key.sealed in the bucket: for which snapshot
	// key, recovery key, and bucket (vault_offsite.go).
	KeySealed     string `json:"key_sealed,omitempty"`
	KeySealFailed string `json:"key_seal_failed,omitempty"`
	// Checked is when restic check last read the bucket's repository
	// through (hi server backups' queue, weekly); DataChecked when it also
	// read a part of the data (monthly). CheckFailed is the last one's
	// error, until one passes.
	Checked       time.Time `json:"checked,omitzero"`
	DataChecked   time.Time `json:"data_checked,omitzero"`
	CheckFailed   string    `json:"check_failed,omitempty"`
	CheckFailedAt time.Time `json:"check_failed_at,omitzero"`
	// RestoreTested is when a restore test last brought the bucket's
	// newest copy back whole (hi server backups test-restore).
	RestoreTested     time.Time `json:"restore_tested,omitzero"`
	RestoreTestFailed string    `json:"restore_test_failed,omitempty"`
}

var appSnapshotStatusMu sync.Mutex

// appSnapshotsDir holds a team's repository, its key, and status.json:
// beside the teams' links, outside the team's folder.
func appSnapshotsDir(team string) string {
	root := filepath.Join(filepath.Dir(appsDir()), "app-snapshots")
	if old := filepath.Join(filepath.Dir(root), "team-snapshots"); !fileExists(root) && fileExists(old) {
		root = old // until the machine's last app from before v2.6.67 moves (migrateAppsMachine)
	}
	return filepath.Join(root, team)
}

func appSnapshotKey(team string) string { return filepath.Join(appSnapshotsDir(team), "key") }

func loadTeamSnapshotStatus(team string) appSnapshotStatus {
	var status appSnapshotStatus
	if data, err := os.ReadFile(filepath.Join(appSnapshotsDir(team), "status.json")); err == nil {
		json.Unmarshal(data, &status)
	}
	return status
}

func updateTeamSnapshotStatus(team string, change func(*appSnapshotStatus)) {
	appSnapshotStatusMu.Lock()
	defer appSnapshotStatusMu.Unlock()
	// And for the other processes that write it: the app's service, a
	// command, the server's backup queue.
	if unlock, err := lockFile(filepath.Join(appSnapshotsDir(team), "status.json.lock")); err == nil {
		defer unlock()
	}
	status := loadTeamSnapshotStatus(team)
	change(&status)
	if err := writeJSONFile(filepath.Join(appSnapshotsDir(team), "status.json"), status, 0o600); err != nil {
		// Said, not kept quiet: with the old file, hi says the last
		// snapshot is older than it is.
		fmt.Fprintf(os.Stderr, "hi: app %s: the snapshots' status isn't written: %v\n", team, err)
	}
}

// ---------------------------------------------------------------------------
// the broker's side

type appSnapshotRequest struct {
	Kind string `json:"kind"`
}

// snapshot takes one with both the broker's locks held, so no merge, task
// start, release, or preview is half done, then copies it offsite in the
// background. A failure is posted for the owners.
func (b *appBroker) snapshot(kind, label string) (appSnapshot, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.snapshotLocked(kind, label)
}

// snapshotLocked is snapshot for a caller that holds b.mu.
func (b *appBroker) snapshotLocked(kind, label string) (appSnapshot, error) {
	b.previewMu.Lock()
	snapshot, err := b.takeSnapshot(kind, label)
	b.previewMu.Unlock()
	config, _ := loadTeam(b.team)
	if err != nil {
		b.announceOps(config, fmt.Sprintf(":warning: %s hi couldn't take the app's snapshot (%s): %s", appPeople(config.Owners), appSnapshot{Kind: kind, Label: label}.why(), err))
		return snapshot, err
	}
	if snapshot.Warning != "" {
		b.announceOps(config, fmt.Sprintf(":warning: %s The app's snapshot %s (%s) has a problem: %s", appPeople(config.Owners), snapshot.ID, snapshot.why(), snapshot.Warning))
	}
	appAfterSnapshots.Add(1)
	go func() {
		defer appAfterSnapshots.Done()
		if err := appAfterSnapshot(b.team, kind); err != nil {
			b.announceOps(config, fmt.Sprintf(":warning: %s The app's snapshot %s is taken, but: %s", appPeople(config.Owners), snapshot.ID, err))
		}
	}()
	return snapshot, nil
}

// snapshotBefore takes the snapshot a move of production starts with, with
// b.mu held; a failure is a warning, not a reason to stop the release.
func (b *appBroker) snapshotBefore(version int, result *appReleaseResult) {
	snapshot, err := b.snapshotLocked(appSnapshotRelease, fmt.Sprintf("v%d", version))
	if err != nil {
		result.Warning = strings.TrimSpace(result.Warning + "\nNo snapshot was taken first: " + err.Error())
		return
	}
	result.Snapshot = snapshot.ID
}

// putBackData puts production's data (app/) back as it was in a snapshot,
// with production's box stopped; the caller holds b.mu and starts
// production again. Nothing changes if it fails.
func (b *appBroker) putBackData(id string) error {
	if state, ok := loadTeamSlot(b.team, appSlotProduction); ok && state.Container != "" {
		b.engineOutput("rm", "-f", state.Container)
	}
	return b.restoreData(id)
}

// appRestoreData restores app/ from a snapshot beside it, then swaps it
// in; a snapshot without app/ leaves it empty.
func appRestoreData(team, id string) error {
	dir := appDir(team)
	restored := filepath.Join(dir, ".restore-"+id)
	// A swap that was cut off between its two steps (a power cut) left
	// production's data set aside and nothing in its place: it goes back
	// first, whatever happens next, so it is never the copy the swap
	// removes.
	if app, aside := filepath.Join(dir, "app"), restored+"-old"; !fileExists(app) && fileExists(aside) {
		if err := os.Rename(aside, app); err != nil {
			return err
		}
	}
	os.RemoveAll(restored)
	defer os.RemoveAll(restored)
	if _, err := appRestic(appResticEnv(team), dir, "restore", id, "--quiet", "--target", restored, "--include", "/app"); err != nil {
		return fmt.Errorf("putting back production's data: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(restored, "app"), 0o700); err != nil {
		return err
	}
	app, old := filepath.Join(dir, "app"), restored+"-old"
	os.RemoveAll(old)
	if err := os.Rename(app, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(filepath.Join(restored, "app"), app); err != nil {
		os.Rename(old, app)
		return err
	}
	return os.RemoveAll(old)
}
