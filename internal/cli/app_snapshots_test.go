package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeAppRestic records restic's calls and answers backup with a summary.
type fakeAppRestic struct {
	mu    sync.Mutex // a snapshot's after runs beside the next command
	calls [][]string
	envs  [][]string
	fail  string // a subcommand that fails
	// restore, when set, makes restore's target from it.
	restore func(target string)
	list    string
}

func (f *fakeAppRestic) install(t *testing.T) {
	// A test before this one may have left a snapshot's after step
	// running, which reads appRestic: let it end first (CI saw the race).
	appAfterSnapshots.Wait()
	saved := appRestic
	appRestic = func(env []string, dir string, args ...string) (string, error) {
		f.mu.Lock()
		f.calls = append(f.calls, args)
		f.envs = append(f.envs, env)
		n := len(f.calls) // read under the lock: a snapshot's after runs beside
		f.mu.Unlock()
		if args[0] == f.fail {
			return "", appResticError{code: 1, text: args[0] + " broke"}
		}
		switch args[0] {
		case "init":
			os.MkdirAll(filepath.Join(appSnapshotsDir("payments"), "repo"), 0o700)
			os.WriteFile(filepath.Join(appSnapshotsDir("payments"), "repo", "config"), []byte("x"), 0o600)
		case "backup":
			return fmt.Sprintf("{\"message_type\":\"summary\",\"data_added\":2048,\"total_bytes_processed\":4096,\"snapshot_id\":\"%08dabcdef\"}\n", n), nil
		case "snapshots":
			return f.list, nil
		case "restore":
			if f.restore != nil {
				f.restore(args[slices.Index(args, "--target")+1])
			}
		}
		return "", nil
	}
	t.Cleanup(func() {
		appAfterSnapshots.Wait()
		appRestic = saved
	})
}

// snapshotBackup is the backup that took the snapshot: not the first
// pass before the boxes pause.
func (f *fakeAppRestic) snapshotBackup() []string {
	for _, call := range f.calls {
		if call[0] == "backup" && !slices.Contains(call, appSnapshotTag+",kind:"+appSnapshotWarmup) {
			return call
		}
	}
	return nil
}

func (f *fakeAppRestic) find(command string) []string {
	for _, call := range f.calls {
		if call[0] == command {
			return call
		}
	}
	return nil
}

func writeAppFolderForSnapshots(t *testing.T) string {
	t.Helper()
	dir := appDir("payments")
	for path, content := range map[string]string{
		"lead/SOUL.md": "soul", "memory/pg": "rows", "tasks/t-1.json": "{}", "app/entries.json": "[1]",
		"secrets.json": "{}", "run/home/x": "x", "run/proxy/network.log": "log", ".restore-old/x": "x",
		"versions.json": "{}",
	} {
		writeSkillTestFile(t, filepath.Join(dir, path), content, 0o600)
	}
	saveApp(testAppConfig())
	return dir
}

func TestAppSnapshotPaths(t *testing.T) {
	setupAppTest(t)
	dir := writeAppFolderForSnapshots(t)
	paths, err := appSnapshotPaths(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"app", "app.json", "lead", "memory", "tasks", "versions.json", "run/proxy/network.log"}
	if strings.Join(paths, " ") != strings.Join(want, " ") {
		t.Fatal(paths)
	}
}

func TestAppTakeSnapshot(t *testing.T) {
	setupAppTest(t)
	writeAppFolderForSnapshots(t)
	restic := &fakeAppRestic{}
	restic.install(t)
	var paused, thawed int
	pause := func(team string) (func(), string) {
		paused++
		return func() { thawed++ }, "Taken while x ran: they didn't pause."
	}

	snapshot, err := appTakeSnapshot("payments", appSnapshotRelease, "v3", pause)
	if err != nil {
		t.Fatal(err)
	}
	// The first snapshot makes the repository and its key, outside the folder.
	key, _ := readSecretFile(appSnapshotKeySecret("payments"))
	if restic.calls[0][0] != "init" || len(strings.TrimSpace(string(key))) < 40 || strings.HasPrefix(appSnapshotsDir("payments"), appDir("payments")) {
		t.Fatal(restic.calls, string(key))
	}
	// A first pass while the boxes run, then the snapshot while they're
	// paused; the first pass's snapshot is forgotten, after a dead
	// restic's lock is cleared, without waiting for a running one's: the
	// broker's locks are held.
	if warm := strings.Join(restic.calls[1], " "); !strings.HasPrefix(warm, "backup") || !strings.Contains(warm, "--tag hi-team,kind:warmup") {
		t.Fatal(restic.calls)
	}
	if unlock, forget := strings.Join(restic.calls[3], " "), strings.Join(restic.calls[4], " "); unlock != "unlock --quiet" || forget != "forget --retry-lock 0s --quiet 00000002abcdef" {
		t.Fatal(restic.calls)
	}
	backup := strings.Join(restic.calls[2], " ")
	if !strings.Contains(backup, "--tag hi-team,kind:release,label:v3") || !strings.Contains(backup, "--host hi-team-payments") ||
		!strings.Contains(backup, "--exclude *.sock") || !strings.Contains(backup, "--exclude postmaster.pid") || strings.Contains(backup, "secrets.json") || !strings.HasSuffix(backup, " run/proxy/network.log") {
		t.Fatal(backup)
	}
	if paused != 1 || thawed != 1 || snapshot.ID != "00000003" || snapshot.Added != 2048 || snapshot.why() != "before v3" || !strings.Contains(snapshot.Warning, "didn't pause") {
		t.Fatal(paused, thawed, snapshot)
	}
	for _, call := range restic.calls {
		if call[0] == "forget" && slices.Contains(call, "--prune") {
			t.Fatal("only a daily snapshot forgets old ones")
		}
	}
	if status := loadAppSnapshotStatus("payments"); status.Last == nil || status.Last.ID != snapshot.ID {
		t.Fatal(status)
	}

	// A daily one forgets by the team's policy, and keeps every release's,
	// after the snapshot rather than while the boxes wait.
	config := testAppConfig()
	config.Backups = &appBackups{Daily: 3, Weekly: 2, Monthly: 1}
	saveApp(config)
	restic.calls = nil
	if _, err := appTakeSnapshot("payments", appSnapshotDaily, "", appNoPause); err != nil {
		t.Fatal(err, restic.calls)
	}
	restic.calls = nil
	if err := appAfterSnapshot("payments", appSnapshotDaily); err != nil {
		t.Fatal(err)
	}
	// A lock a dead restic left (a restart mid-copy) doesn't stop it, and
	// it waits for a running one's.
	forget := strings.Join(restic.find("forget"), " ")
	if !strings.Contains(forget, "--keep-daily 3 --keep-weekly 2 --keep-monthly 1") || !strings.Contains(forget, "--keep-tag kind:release") || !strings.Contains(forget, "--prune") ||
		!strings.Contains(forget, "--retry-lock 30m") || restic.calls[0][0] != "unlock" {
		t.Fatal(restic.calls)
	}

	// A failure thaws the boxes and is shown until a snapshot works.
	restic.fail = "backup"
	if _, err := appTakeSnapshot("payments", appSnapshotManual, "", pause); err == nil || thawed != 2 {
		t.Fatal(err, thawed)
	}
	if line := appSnapshotLine("payments"); !strings.Contains(line, "failed") || !strings.Contains(line, "backup broke") {
		t.Fatal(line)
	}
	restic.fail = ""
	if _, err := appTakeSnapshot("payments", appSnapshotManual, "", appNoPause); err != nil {
		t.Fatal(err)
	}
	if line := appSnapshotLine("payments"); strings.Contains(line, "failed") || !strings.Contains(line, "by hand") || !strings.Contains(line, "Not copied offsite") {
		t.Fatal(line)
	}
}

func TestAppCopyOffsite(t *testing.T) {
	setupAppTest(t)
	writeAppFolderForSnapshots(t)
	restic := &fakeAppRestic{}
	restic.install(t)
	if err := appCopyOffsite("payments", true); err != nil || len(restic.calls) != 0 {
		t.Fatal("no bucket, no copy:", err, restic.calls)
	}
	config := testAppConfig()
	config.Backups = &appBackups{Offsite: "s3:https://s3.example.com/backups/payments"}
	saveApp(config)
	saveAppSecrets("payments", appSecrets{BackupKeyID: "AKID", BackupSecret: "SECRET"})

	// A bucket without a repository gets one, with the local chunker.
	saved := appRestic
	appRestic = func(env []string, dir string, args ...string) (string, error) {
		if args[0] == "cat" {
			restic.calls = append(restic.calls, args)
			return "", appResticError{code: appResticMissingRepo, text: "no repository"}
		}
		return saved(env, dir, args...)
	}
	if err := appCopyOffsite("payments", true); err != nil {
		t.Fatal(err)
	}
	var commands []string
	for _, call := range restic.calls {
		commands = append(commands, call[0])
	}
	if strings.Join(commands, " ") != "cat init copy unlock forget" || !slices.Contains(restic.find("init"), "--copy-chunker-params") {
		t.Fatal(restic.calls)
	}
	env := strings.Join(restic.envs[len(restic.envs)-1], " ")
	if !strings.Contains(env, "RESTIC_REPOSITORY=s3:https://s3.example.com/backups/payments") || !strings.Contains(env, "AWS_SECRET_ACCESS_KEY=SECRET") || !strings.Contains(env, "AWS_DEFAULT_REGION=us-east-1") ||
		!strings.Contains(env, "RESTIC_FROM_REPOSITORY="+filepath.Join(appSnapshotsDir("payments"), "repo")) {
		t.Fatal(env)
	}
	if line := appSnapshotLine("payments"); !strings.Contains(line, "Copied offsite") {
		t.Fatal(line)
	}

	// A bucket that can't be reached isn't initialized over.
	appRestic = func(env []string, dir string, args ...string) (string, error) {
		return "", appResticError{code: 1, text: "connection refused"}
	}
	if err := appCopyOffsite("payments", false); err == nil || !strings.Contains(err.Error(), "reaching") {
		t.Fatal(err)
	}
	if line := appSnapshotLine("payments"); !strings.Contains(line, "failed") {
		t.Fatal(line)
	}
}

func TestAppBrokerSnapshot(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	channel := &fakeAppChannel{}
	b.channel = channel
	var taken []string
	b.takeSnapshot = func(kind, label string) (appSnapshot, error) {
		// Nothing else may change the team while it is copied.
		if b.appBroker.mu.TryLock() || b.previewMu.TryLock() {
			t.Error("a snapshot was taken without the broker's locks")
		}
		taken = append(taken, kind+" "+label)
		if label == "v2" {
			return appSnapshot{}, errors.New("restic isn't installed on this machine")
		}
		return appSnapshot{ID: fmt.Sprintf("snap%04d", len(taken)), Kind: kind, Label: label}, nil
	}

	// A release takes one first, labelled with its version.
	appTestMerge(t, b, "Add a supplier list")
	result, err := b.release(appReleaseRequest{host: "Olga", Notes: "Suppliers."})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(taken, "; ") != "release v1" || result.Snapshot != "snap0001" || strings.Contains(result.Warning, "snapshot") {
		t.Fatal(taken, result)
	}
	// A failed one doesn't stop the release; the owners hear of it.
	appTestMerge(t, b, "Add a search box")
	result, err = b.release(appReleaseRequest{host: "Olga", Notes: "Search."})
	if err != nil || result.Release.Version != 2 || !strings.Contains(result.Warning, "No snapshot was taken first") {
		t.Fatal(err, result)
	}
	if !slices.ContainsFunc(channel.calls, func(call string) bool {
		return strings.Contains(call, "<@U07OWNER1>") && strings.Contains(call, "couldn't take the app's snapshot (before v2)")
	}) {
		t.Fatal(channel.calls)
	}
	// Going back to an earlier release takes one too; a refused move doesn't.
	if _, err := b.release(appReleaseRequest{Version: 2, host: "Olga"}); err == nil {
		t.Fatal("production is on v2 already")
	}
	if _, err := b.release(appReleaseRequest{Version: 1, host: "Olga"}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(taken, "; ") != "release v1; release v2; release v1" {
		t.Fatal(taken)
	}

	// The host asks for one on its own socket.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serve, err := b.listenHost(ctx, appHostSocket("payments"))
	if err != nil {
		t.Fatal(err)
	}
	go serve()
	var out bytes.Buffer
	if err := appSnapshotCommand([]string{"payments", "--daily"}, &out); err != nil {
		t.Fatal(err)
	}
	if taken[len(taken)-1] != "daily " || !strings.Contains(out.String(), "Snapshot snap0004 of app payments") {
		t.Fatal(taken, out.String())
	}
}

func TestAppSnapshotWithAppDown(t *testing.T) {
	setupAppTest(t)
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	writeAppFolderForSnapshots(t)
	restic := &fakeAppRestic{}
	restic.install(t)
	saved := appPause
	paused := 0
	appPause = func(string) (func(), string) { paused++; return func() {}, "" }
	t.Cleanup(func() { appPause = saved })
	var out bytes.Buffer
	if err := appSnapshotCommand([]string{"payments"}, &out); err != nil {
		t.Fatal(err)
	}
	appAfterSnapshots.Wait()
	// Production's box may still run while the team is down.
	// Found by its kind, not its place: an earlier test's clean-up in the
	// background can reach this fake first.
	manual := false
	for _, call := range restic.calls {
		manual = manual || (call[0] == "backup" && strings.Contains(strings.Join(call, " "), "kind:manual"))
	}
	if paused != 1 || !manual || !strings.Contains(out.String(), "4.0 KB, 2.0 KB new") {
		t.Fatal(paused, restic.calls, out.String())
	}
}

func TestAppFindSnapshot(t *testing.T) {
	day := func(d, h int) time.Time { return time.Date(2026, 10, d, h, 0, 0, 0, time.Local) }
	snapshots := []appSnapshot{
		{ID: "aaaa1111", Time: day(11, 3), Kind: appSnapshotDaily},
		{ID: "bbbb2222", Time: day(12, 3), Kind: appSnapshotDaily},
		{ID: "cccc3333", Time: day(12, 15), Kind: appSnapshotRelease, Label: "v3"},
		{ID: "abcd4444", Time: day(13, 3), Kind: appSnapshotManual},
	}
	for which, want := range map[string]string{"latest": "abcd4444", "v3": "cccc3333", "2026-10-12": "cccc3333", "2026-10-11": "aaaa1111", "bbbb": "bbbb2222", "cccc3333": "cccc3333"} {
		if got, err := appFindSnapshot(snapshots, which); err != nil || got.ID != want {
			t.Errorf("%s: %s %v", which, got.ID, err)
		}
	}
	for which, want := range map[string]string{"v4": "before v4", "2026-10-01": "on 2026-10-01", "zzzz": "no snapshot zzzz", "abc": "no snapshot abc"} {
		if _, err := appFindSnapshot(snapshots, which); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", which, err)
		}
	}
	snapshots = append(snapshots, appSnapshot{ID: "aaaa5555", Time: day(14, 3)})
	if _, err := appFindSnapshot(snapshots, "aaaa"); err == nil || !strings.Contains(err.Error(), "more than one") {
		t.Fatal(err)
	}
	if _, err := appFindSnapshot(nil, "latest"); err == nil || !strings.Contains(err.Error(), "no snapshots yet") {
		t.Fatal(err)
	}
}

func TestAppRestore(t *testing.T) {
	setupAppTest(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := writeAppFolderForSnapshots(t)
	writeSkillTestFile(t, filepath.Join(dir, "repo", "README.md"), "today's code", 0o644)
	writeSkillTestFile(t, filepath.Join(dir, "channel", "log.jsonl"), "newer than the snapshot", 0o600)
	os.MkdirAll(filepath.Join(appSnapshotsDir("payments"), "repo"), 0o700)
	os.WriteFile(filepath.Join(appSnapshotsDir("payments"), "repo", "config"), []byte("x"), 0o600)
	os.WriteFile(appSnapshotKey("payments"), []byte("key\n"), 0o600)
	restic := &fakeAppRestic{list: `[{"short_id":"1a2b3c4d","time":"2026-10-12T03:00:00Z","tags":["hi-team","kind:daily"],"summary":{"data_added":10,"total_bytes_processed":100}}]`}
	restic.install(t)
	restic.restore = func(target string) {
		for path, content := range map[string]string{"lead/SOUL.md": "the old soul", "app/entries.json": "[]", "app.json": `{"name":"payments","channel":"C07OLD"}`, "repo/README.md": "old code"} {
			writeSkillTestFile(t, filepath.Join(target, path), content, 0o600)
		}
	}
	var calls []string
	var posted string
	var stopped bool
	savedSystemctl, savedStop, savedPost := appSystemctl, appStopProduction, appRestorePost
	appSystemctl = func(args ...string) (string, error) {
		calls = append(calls, strings.Join(args, " "))
		if args[0] == "is-active" {
			return "active", nil
		}
		return "", nil
	}
	appStopProduction = func(string) { stopped = true }
	appRestorePost = func(config appConfig, text string) error { posted = text; return nil }
	t.Cleanup(func() { appSystemctl, appStopProduction, appRestorePost = savedSystemctl, savedStop, savedPost })

	var out bytes.Buffer
	if err := appRestoreCommand([]string{"payments", "1a2b"}, strings.NewReader(""), &out); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatal("restored without asking:", err)
	}
	if err := appRestoreCommand([]string{"payments", "1a2b", "--yes"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err, out.String())
	}
	read := func(path string) string { data, _ := os.ReadFile(filepath.Join(dir, path)); return string(data) }
	// What the snapshot holds is back, and what is newer is gone; the
	// settings, run/, and the code stay.
	if config, _ := loadApp("payments"); config.Channel != "C07PAYMENTS" {
		t.Fatal("team.json is the app's settings, and stays:", config)
	}
	if read("lead/SOUL.md") != "the old soul" || read("app/entries.json") != "[]" || fileExists(filepath.Join(dir, "channel")) ||
		fileExists(filepath.Join(dir, "memory")) || read("secrets.json") != "{}" || read("run/proxy/network.log") != "log" || read("repo/README.md") != "today's code" {
		t.Fatal("the folder isn't as the snapshot had it")
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, ".restore-1a2b3c4d*")); len(matches) != 0 {
		t.Fatal(matches)
	}
	// A snapshot of how things were comes first, with the team stopped.
	backup := strings.Join(restic.snapshotBackup(), " ")
	restore := strings.Join(restic.find("restore"), " ")
	if !strings.Contains(backup, "kind:restore,label:1a2b3c4d") || !strings.Contains(restore, "--exclude /repo") || !strings.Contains(restore, "--exclude /run") || !strings.Contains(restore, "--exclude /team.json") {
		t.Fatal(backup, restore)
	}
	if strings.Join(calls, "; ") != "is-active hi-app-payments.service; stop hi-app-payments.service; start hi-app-payments.service" || !stopped {
		t.Fatal(calls, stopped)
	}
	if !strings.Contains(posted, "back as it was") || !strings.Contains(posted, "hi app restore payments 0000000") || !strings.Contains(out.String(), "undoes it: hi app restore payments 0000000") {
		t.Fatal(posted, out.String())
	}

	// --code puts the code back too.
	writeSkillTestFile(t, filepath.Join(dir, "lead", "SOUL.md"), "x", 0o600)
	if err := appRestoreCommand([]string{"payments", "latest", "--code", "--yes"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if read("repo/README.md") != "old code" || slices.Contains(restic.calls[len(restic.calls)-1], "/repo") {
		t.Fatal(read("repo/README.md"), restic.calls[len(restic.calls)-1])
	}

	// When the snapshot of how things are fails, nothing is restored and
	// the team starts again.
	calls = nil
	writeSkillTestFile(t, filepath.Join(dir, "lead", "SOUL.md"), "today", 0o600)
	restic.fail = "backup"
	if err := appRestoreCommand([]string{"payments", "latest", "--yes"}, strings.NewReader(""), &out); err == nil || !strings.Contains(err.Error(), "nothing was restored") {
		t.Fatal(err)
	}
	if read("lead/SOUL.md") != "today" || calls[len(calls)-1] != "start hi-app-payments.service" {
		t.Fatal(read("lead/SOUL.md"), calls)
	}
}

func TestAppBackupsCommand(t *testing.T) {
	setupAppTest(t)
	writeAppFolderForSnapshots(t)
	restic := &fakeAppRestic{}
	restic.install(t)
	var out bytes.Buffer
	if err := appBackupsCommand([]string{"payments", "--keep", "7,4"}, strings.NewReader(""), &out); err == nil {
		t.Fatal("--keep takes three counts")
	}
	if err := appBackupsCommand([]string{"payments", "--offsite", "s3.example.com/bucket"}, strings.NewReader(""), &out); err == nil {
		t.Fatal("an offsite URL is restic's s3:https://...")
	}
	if err := appBackupsCommand([]string{"payments", "--offsite", "s3:https://s3.eu-central-003.backblazeb2.com"}, strings.NewReader("AKID\nSECRET\n"), &out); err == nil || !strings.Contains(err.Error(), "no bucket") {
		t.Fatal("an address without a bucket isn't saved:", err)
	}
	if config, _ := loadApp("payments"); config.backups().Offsite != "" {
		t.Fatal(config.backups())
	}
	t.Setenv("HI_APP_S3_ACCESS_KEY_ID", "AKID")
	t.Setenv("HI_APP_S3_SECRET_ACCESS_KEY", "SECRET")
	if err := appBackupsCommand([]string{"payments", "--offsite", "s3:https://s3.example.com/bucket", "--keep", "14,8,12"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	config, _ := loadApp("payments")
	secrets, _ := loadAppSecrets("payments")
	if config.backups() != (appBackups{Use: "own", Offsite: "s3:https://s3.example.com/bucket", Daily: 14, Weekly: 8, Monthly: 12}) || secrets.BackupSecret != "SECRET" {
		t.Fatal(config.backups(), secrets)
	}
	// The keys stay out of team.json, which snapshots hold.
	if data, _ := os.ReadFile(filepath.Join(appDir("payments"), "app.json")); strings.Contains(string(data), "SECRET") {
		t.Fatal(string(data))
	}
	if restic.find("copy") == nil || !strings.Contains(out.String(), "--show-key") {
		t.Fatal(restic.calls, out.String())
	}
	out.Reset()
	if err := appBackupsCommand([]string{"payments", "--show-key"}, strings.NewReader(""), &out); err != nil || len(strings.TrimSpace(out.String())) < 40 {
		t.Fatal(err, out.String())
	}
	// Backblaze's host names its region, which the bucket signs with.
	if err := appBackupsCommand([]string{"payments", "--offsite", "s3:https://s3.eu-central-003.backblazeb2.com/bucket/payments"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if config, _ = loadApp("payments"); config.backups().Region != "eu-central-003" {
		t.Fatal(config.backups())
	}
	if err := appBackupsCommand([]string{"payments", "--offsite", "off"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	config, _ = loadApp("payments")
	secrets, _ = loadAppSecrets("payments")
	if config.backups().Offsite != "" || secrets.BackupSecret != "" || config.backups().Daily != 14 {
		t.Fatal(config.backups(), secrets)
	}
}

func TestAppBucketRegion(t *testing.T) {
	for address, want := range map[string]string{
		"s3:https://s3.eu-central-003.backblazeb2.com/b/app": "eu-central-003",
		"s3:s3.us-west-004.backblazeb2.com/b":                "us-west-004",
		"s3:https://s3.eu-west-1.amazonaws.com/b":            "eu-west-1",
		"s3:https://s3.example.com/b":                        "",
		"s3:https://minio.corp.example:9000/b":               "",
	} {
		if got := appBucketRegion(address); got != want {
			t.Errorf("%s: %q, want %q", address, got, want)
		}
	}
}

func TestAppDataFolders(t *testing.T) {
	setupAppTest(t)
	if appSlotDataDir("payments", appSlotProduction) != filepath.Join(appDir("payments"), "app") ||
		appSlotDataDir("payments", appSlotPreview) != filepath.Join(appDir("payments"), "run", "preview-data") {
		t.Fatal(appSlotDataDir("payments", appSlotProduction), appSlotDataDir("payments", appSlotPreview))
	}
	if env := appBoxEnv("payments", appSlotProduction, 8080); env["HI_DATA_DIR"] != "/data" || env["HI_SLOT"] != "production" {
		t.Fatal(env)
	}
	if env := appBoxEnv("payments", appSlotPreview, 8080); env["HI_SLOT"] != "preview" {
		t.Fatal(env)
	}
	if !appBoxEnvReserved["HI_DATA_DIR"] || !appBoxEnvReserved["HI_SLOT"] {
		t.Fatal("HI_DATA_DIR and HI_SLOT are hi's")
	}
}

// TestAppSnapshotRestic takes a real snapshot and restores it, with
// restic from PATH.
func TestAppSnapshotRestic(t *testing.T) {
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("restic isn't installed")
	}
	setupAppTest(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := writeAppFolderForSnapshots(t)
	saved := appSystemctl
	appSystemctl = func(args ...string) (string, error) { return "inactive", nil }
	t.Cleanup(func() { appSystemctl = saved })
	savedPost, savedStop := appRestorePost, appStopProduction
	appRestorePost = func(appConfig, string) error { return nil }
	appStopProduction = func(string) {}
	t.Cleanup(func() { appRestorePost, appStopProduction = savedPost, savedStop })

	first, err := appTakeSnapshot("payments", appSnapshotDaily, "", appNoPause)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "app", "entries.json"), []byte("[1,2]"), 0o600)
	os.WriteFile(filepath.Join(dir, "app", "new.json"), []byte("new"), 0o600)
	if _, err := appTakeSnapshot("payments", appSnapshotRelease, "v1", appNoPause); err != nil {
		t.Fatal(err)
	}
	snapshots, err := appListSnapshots("payments")
	if err != nil || len(snapshots) != 2 || snapshots[0].ID != first.ID || snapshots[1].why() != "before v1" {
		t.Fatal(err, snapshots)
	}
	var out bytes.Buffer
	if err := appRestoreCommand([]string{"payments", first.ID, "--yes"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err, out.String())
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "app", "entries.json")); string(data) != "[1]" || fileExists(filepath.Join(dir, "app", "new.json")) {
		t.Fatal(string(data))
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "secrets.json")); string(data) != "{}" {
		t.Fatal(string(data))
	}
	out.Reset()
	if err := appSnapshotsCommand("payments", &out); err != nil || !strings.Contains(out.String(), "before restoring "+first.ID) {
		t.Fatal(err, out.String())
	}

	// A rollback puts back app/ alone.
	os.WriteFile(filepath.Join(dir, "app", "entries.json"), []byte("[9]"), 0o600)
	os.WriteFile(filepath.Join(dir, "lead", "SOUL.md"), []byte("today"), 0o600)
	snapshots, _ = appListSnapshots("payments")
	if err := appRestoreData("payments", snapshots[1].ID); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "app", "entries.json")); string(data) != "[1,2]" || !fileExists(filepath.Join(dir, "app", "new.json")) {
		t.Fatal(string(data))
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "lead", "SOUL.md")); string(data) != "today" {
		t.Fatal(string(data))
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, ".restore-"+snapshots[1].ID+"*")); len(matches) != 0 {
		t.Fatal(matches)
	}
}

func TestAppRollback(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	channel := &fakeAppChannel{}
	b.channel = channel
	taken, failSnapshot := 0, false
	b.takeSnapshot = func(kind, label string) (appSnapshot, error) {
		if failSnapshot {
			return appSnapshot{}, errors.New("the disk is full")
		}
		taken++
		return appSnapshot{ID: fmt.Sprintf("snap%04d", taken), Kind: kind, Label: label}, nil
	}
	var putBack []string
	b.restoreData = func(id string) error { putBack = append(putBack, id); return nil }
	posted := func() string { return channel.calls[len(channel.calls)-1] }

	appTestMerge(t, b, "Add a supplier list")
	if _, err := b.release(appReleaseRequest{host: "Olga", Notes: "Suppliers."}); err != nil {
		t.Fatal(err)
	}
	appTestMerge(t, b, "Add a search box")
	if _, err := b.release(appReleaseRequest{host: "Olga", Notes: "Search."}); err != nil {
		t.Fatal(err)
	}
	// Each move records the snapshot taken as production left a version.
	versions, _ := loadAppVersions("payments")
	if left, ok := versions.leftSnapshot(1); !ok || left.Snapshot != "snap0002" || left.To != 2 {
		t.Fatal(versions.History)
	}

	// Only an owner rolls back.
	if _, err := b.release(appReleaseRequest{Version: 1, Data: true}); err == nil || !strings.Contains(err.Error(), "dev page") {
		t.Fatal(err)
	}
	// Without a snapshot of now, nothing moves.
	failSnapshot = true
	if _, err := b.release(appReleaseRequest{Version: 1, Data: true, host: "Olga"}); err == nil || !strings.Contains(err.Error(), "nothing was rolled back") {
		t.Fatal(err)
	}
	if versions, _ = loadAppVersions("payments"); versions.Production != 2 || len(putBack) != 0 {
		t.Fatal(versions.Production, putBack)
	}
	failSnapshot = false

	// Back to v1, with production's data as v1 left it.
	result, err := b.release(appReleaseRequest{Version: 1, Data: true, host: "Olga"})
	if err != nil {
		t.Fatal(err)
	}
	if result.DataFrom != "snap0002" || result.Snapshot != "snap0003" || strings.Join(putBack, " ") != "snap0002" || boxGit(b.repo, "rev-parse", appProductionBranch) != result.Release.Commit {
		t.Fatal(result, putBack)
	}
	if !strings.Contains(posted(), "Production is back on v1, with its data as of") || !strings.Contains(posted(), "kept in snapshot snap0003") {
		t.Fatal(posted())
	}
	// Forward to v2 again puts back what was entered under v2.
	if _, err := b.release(appReleaseRequest{Version: 2, Data: true, host: "Olga"}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(putBack, " ") != "snap0002 snap0003" || !strings.Contains(posted(), "Production is on v2 again, with its data") {
		t.Fatal(putBack, posted())
	}
	// A plain move back keeps the data, and is still snapshotted.
	if _, err := b.release(appReleaseRequest{Version: 1, host: "Olga"}); err != nil {
		t.Fatal(err)
	}
	if len(putBack) != 2 || taken != 5 {
		t.Fatal(putBack, taken)
	}

	// The host's socket needs no yes; the lead has no rollback.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out bytes.Buffer
	t.Setenv(appSocketEnv, "")
	serveHost, err := b.listenHost(ctx, appHostSocket("payments"))
	if err != nil {
		t.Fatal(err)
	}
	go serveHost()
	out.Reset()
	if err := appRollbackCommand([]string{"payments", "v2"}, strings.NewReader(""), &out); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatal("rolled back without asking:", err)
	}
	if err := appRollbackCommand([]string{"payments", "v2", "--yes"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err, out.String())
	}
	// v2 was last left by the plain move back, snapshot snap0005.
	if putBack[len(putBack)-1] != "snap0005" || !strings.Contains(out.String(), "Production is on v2 now (it was on v1). Its data is from snapshot snap0005") ||
		!strings.Contains(posted(), "on the machine") {
		t.Fatal(putBack, out.String(), posted())
	}
	if err := appRollbackCommand([]string{"payments", "v1", "--code-only", "--yes"}, strings.NewReader(""), &out); err != nil || len(putBack) != 3 {
		t.Fatal(err, putBack)
	}
	if err := appRollbackCommand([]string{"payments", "v9", "--yes"}, strings.NewReader(""), &out); err == nil || !strings.Contains(err.Error(), "no v9") {
		t.Fatal(err)
	}
}

func TestAppRollbackNeedsTheDataSnapshot(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	b.takeSnapshot = func(kind, label string) (appSnapshot, error) {
		return appSnapshot{}, errors.New("restic isn't installed")
	}
	appTestMerge(t, b, "Add a supplier list")
	b.release(appReleaseRequest{host: "Olga", Notes: "Suppliers."})
	appTestMerge(t, b, "Add a search box")
	b.release(appReleaseRequest{host: "Olga", Notes: "Search."})
	// Releases from before v0.55.0, or whose snapshot failed, roll back
	// their code only.
	if _, err := b.release(appReleaseRequest{Version: 1, Data: true, host: "Olga"}); err == nil || !strings.Contains(err.Error(), "Roll back to v1 without its data puts back its code alone") {
		t.Fatal(err)
	}
}

// A restore swaps what the snapshot holds and nothing else: the peers'
// NetBird identities and the dev box's setup key, which no snapshot has,
// stay where they are.
func TestAppRestoreKeepsTheIdentities(t *testing.T) {
	dir, restored := t.TempDir(), t.TempDir()
	write := func(root, rel, text string) {
		os.MkdirAll(filepath.Dir(filepath.Join(root, rel)), 0o700)
		os.WriteFile(filepath.Join(root, rel), []byte(text), 0o600)
	}
	write(dir, "net/production/key", "peer")
	write(dir, "dev/netbird/config.json", "dev peer")
	write(dir, filepath.Join("dev", appDevSetupKey), "setup key")
	write(dir, "dev/home/notes.md", "now")
	write(dir, "app/data.db", "now")
	write(restored, "dev/home/notes.md", "then")
	write(restored, "app/data.db", "then")
	if err := appSwapRestored(dir, restored, false); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]string{"net/production/key": "peer", "dev/netbird/config.json": "dev peer", filepath.Join("dev", appDevSetupKey): "setup key", "dev/home/notes.md": "then", "app/data.db": "then"} {
		if data, _ := os.ReadFile(filepath.Join(dir, rel)); string(data) != want {
			t.Errorf("%s: %q, want %q", rel, data, want)
		}
	}
}

// A restore whose swap was cut off left production's data set aside
// (.restore-<id>-old) and no app/. The next restore puts it back in
// app/ first: also when that restore then fails.
func TestRestoreDataRecoversASwapThatWasCutOff(t *testing.T) {
	setupAppTest(t)
	writeAppForAdmin(t, testAppConfig())
	dir := appDir("payments")
	os.RemoveAll(filepath.Join(dir, "app"))
	aside := filepath.Join(dir, ".restore-snap0001-old")
	os.MkdirAll(aside, 0o700)
	writeTestFile(t, filepath.Join(aside, "data.db"), "production's data", 0o600)
	saved := appRestic
	appRestic = func(env []string, dir string, args ...string) (string, error) {
		return "", errors.New("the repository doesn't answer")
	}
	t.Cleanup(func() { appRestic = saved })
	if err := appRestoreData("payments", "snap0001"); err == nil {
		t.Fatal("restored without restic")
	}
	if got := readTestFile(t, filepath.Join(dir, "app", "data.db")); got != "production's data" || fileExists(aside) {
		t.Fatalf("production's data isn't back in app/: %q", got)
	}
}

// A whole-app restore that was cut off in its swap left the app's own
// files set aside. The next restore puts them back first: it began by
// removing them.
func TestRestoreRecoversAWholeSwapThatWasCutOff(t *testing.T) {
	dir := t.TempDir()
	write := func(root, rel, text string) {
		os.MkdirAll(filepath.Dir(filepath.Join(root, rel)), 0o700)
		os.WriteFile(filepath.Join(root, rel), []byte(text), 0o600)
	}
	old := filepath.Join(dir, ".restore-snap0001-old")
	// Cut off with app/ and dev/home set aside, and the snapshot's app/
	// already in.
	write(old, appSwapMark, "")
	write(old, "app/data.db", "now")
	write(old, "dev/home/notes.md", "now")
	write(dir, "app/data.db", "then")
	write(dir, "dev/netbird/config.json", "dev peer")
	// A data restore's folder set aside is another shape, and stays.
	write(dir, ".restore-snap0002-old/data.db", "a data restore's")
	if err := appSwapRecover(dir); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]string{"app/data.db": "now", "dev/home/notes.md": "now", "dev/netbird/config.json": "dev peer",
		".restore-snap0002-old/data.db": "a data restore's"} {
		if data, _ := os.ReadFile(filepath.Join(dir, rel)); string(data) != want {
			t.Errorf("%s: %q, want %q", rel, data, want)
		}
	}
	if fileExists(old) {
		t.Error("the folder set aside is still there")
	}
}

// A forget that a restart cut short leaves a lock that shuts every
// restic out. hi clears a dead restic's lock and runs the command again;
// a running restic's lock stays, and the command fails as it did.
func TestResticGetsPastAStaleLock(t *testing.T) {
	var ran []string
	stale := true
	run := func(env []string, dir string, args ...string) (string, error) {
		ran = append(ran, args[0])
		switch {
		case args[0] == "unlock":
			return "", nil
		case stale && len(ran) == 1:
			return "", appResticError{code: appResticLocked, text: "repository is already locked exclusively"}
		case !stale:
			return "", appResticError{code: appResticLocked, text: "repository is already locked exclusively"}
		}
		return "the list", nil
	}
	if out, err := appResticPastStaleLock(run, nil, "", "snapshots", "--json"); err != nil || out != "the list" || strings.Join(ran, " ") != "snapshots unlock snapshots" {
		t.Fatal(out, err, ran)
	}
	// A restic that runs holds the lock: unlock leaves it.
	ran, stale = nil, false
	if _, err := appResticPastStaleLock(run, nil, "", "backup"); err == nil || strings.Join(ran, " ") != "backup unlock backup" {
		t.Fatal(err, ran)
	}
	// A command that waits for the lock itself isn't run twice.
	ran = nil
	if _, err := appResticPastStaleLock(run, nil, "", "forget", "--retry-lock", "30m"); err == nil || strings.Join(ran, " ") != "forget" {
		t.Fatal(err, ran)
	}
	// Another failure goes back as it is.
	ran = nil
	other := func(env []string, dir string, args ...string) (string, error) {
		ran = append(ran, args[0])
		return "", appResticError{code: 10, text: "no repository"}
	}
	if _, err := appResticPastStaleLock(other, nil, "", "snapshots"); err == nil || len(ran) != 1 {
		t.Fatal(err, ran)
	}
}
