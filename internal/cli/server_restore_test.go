package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// With restic on the machine: an app and the server's state go to a
// bucket (a folder here), a restore test brings each back and changes
// nothing, and after the machine is "lost" (its server folder, vault,
// vault key, admin settings, and app gone) hi server restore brings the
// server back with its vault, opened by the recovery key alone, and the
// app with its settings from that vault.
func TestServerRestoreRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("restic isn't installed")
	}
	setupServerBackupsTest(t)
	vaultTest(t)
	t.Setenv("HI_ADMIN_DIR", filepath.Join(t.TempDir(), "admin"))
	if _, err := initVault(vaultSlotFile); err != nil {
		t.Fatal(err)
	}
	words := vaultTestWords(t)
	os.MkdirAll(adminDir(), 0o700)
	writeTestFile(t, filepath.Join(adminDir(), "admin.json"), `{"admins":[]}`, 0o600)
	secrets, _ := loadAppSecrets("payments")
	secrets.OpenRouterAPIKey = "sk-or-kept-in-the-vault"
	if err := saveAppSecrets("payments", secrets); err != nil {
		t.Fatal(err)
	}
	bucket := filepath.Join(t.TempDir(), "bucket")
	if err := saveServerBackups(serverBackups{Bucket: bucket, Name: "prod1", Claim: "old"}); err != nil {
		t.Fatal(err)
	}
	writeSecretFile(serverBucketSecret(serverBackupsDir()), []byte(`{"key_id":"","secret":""}`), 0o600)
	if err := appSnapshotRepo("payments"); err != nil {
		t.Fatal(err)
	}
	if _, err := appTakeSnapshot("payments", appSnapshotDaily, "", appNoPause); err != nil {
		t.Fatal(err)
	}
	if err := appCopyOffsite("payments", false); err != nil {
		t.Fatal(err)
	}
	// The Slack channels' log, which goes in a snapshot of its own.
	slackRoot := filepath.Join(t.TempDir(), "share", "slack-ingest")
	savedRoot := slackIngestRoot
	slackIngestRoot = func() string { return slackRoot }
	t.Cleanup(func() { slackIngestRoot = savedRoot })
	os.MkdirAll(filepath.Join(slackRoot, "C0PRODLAMP"), 0o700)
	writeTestFile(t, filepath.Join(slackRoot, "C0PRODLAMP", "2026-12-01.jsonl"), `{"ts":"1796000000.000100","name":"Anna","text":"Dim to 1%"}`+"\n", 0o600)
	var out bytes.Buffer
	if err := serverBackupsState(false, &out); err != nil {
		t.Fatal(err, out.String())
	}
	if !strings.Contains(out.String(), "The Slack channels' log is in the bucket too") {
		t.Fatal(out.String())
	}
	if !fileExists(filepath.Join(bucket, "prod1", "apps", "payments", "config")) || !fileExists(filepath.Join(bucket, "prod1", "server", "config")) {
		t.Fatal("not in the bucket")
	}

	// The restore test: both come back whole, and nothing is left.
	out.Reset()
	if err := serverBackupsCommand([]string{"test-restore"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err, out.String())
	}
	if !strings.Contains(out.String(), "App payments: snapshot") || !strings.Contains(out.String(), "The server's state: snapshot") {
		t.Fatal(out.String())
	}
	if status := loadAppSnapshotStatus("payments"); status.RestoreTested.IsZero() || status.RestoreTestFailed != "" {
		t.Fatalf("%+v", status)
	}
	if loadServerStateStatus().RestoreTested.IsZero() {
		t.Fatal("the server's test isn't in its status")
	}
	if dir, _ := serverRestoreTestDir(""); fileExists(filepath.Join(dir, "payments")) || fileExists(filepath.Join(dir, "server")) {
		t.Fatal("a restore test left its folder")
	}

	// The machine is lost.
	orgDir := serverBackupsDir()
	for _, gone := range []string{orgDir, vaultDir(), os.Getenv("HI_VAULT_KEY_DIR"), adminDir(), appDir("payments"), appSnapshotsDir("payments"), slackRoot} {
		if err := os.RemoveAll(gone); err != nil {
			t.Fatal(err)
		}
	}
	vaultForget()
	if vaultExists() {
		t.Fatal("the vault is still there")
	}

	// A wrong recovery key opens nothing, and leaves nothing.
	apps := t.TempDir()
	if err := serverRestoreCommand([]string{"--from", bucket + "/prod1", "--no-start", "--apps-folder", apps}, strings.NewReader("wrong words\n"), &out); err == nil {
		t.Fatal("restored with wrong words")
	}
	if fileExists(filepath.Join(orgDir, "config.json")) || vaultExists() {
		t.Fatal("a refused restore left the server's state")
	}
	// hi server backups shows the state's own folder, .../prod1/server:
	// given as --from, the error names the folder above.
	wrong := serverRestoreCommand([]string{"--from", bucket + "/prod1/server", "--no-start", "--apps-folder", apps}, strings.NewReader(words+"\n"), &out)
	if wrong == nil || !strings.Contains(wrong.Error(), "the one above: hi server restore --from "+bucket+"/prod1") {
		t.Fatal(wrong)
	}
	// A restore that fails after the server's folder and vault are in
	// place takes them out again, so the next one isn't refused ("this
	// machine runs a server already").
	restic, restores := appRestic, 0
	appRestic = func(env []string, dir string, args ...string) (string, error) {
		if args[0] == "restore" {
			if restores++; restores == 2 {
				return "", errors.New("the bucket stopped answering")
			}
		}
		return restic(env, dir, args...)
	}
	err := serverRestoreCommand([]string{"--from", bucket + "/prod1", "--no-start", "--apps-folder", apps}, strings.NewReader(words+"\n"), &out)
	appRestic = restic
	if err == nil || !strings.Contains(err.Error(), "the Slack channels' log") || !strings.Contains(err.Error(), "run hi server restore again") {
		t.Fatal(err, out.String())
	}
	if fileExists(filepath.Join(orgDir, "config.json")) || vaultExists() || fileExists(filepath.Join(adminDir(), "admin.json")) {
		t.Fatal("a restore that failed midway left half a server")
	}
	out.Reset()
	if err := serverRestoreCommand([]string{"--from", bucket + "/prod1", "--no-start", "--apps-folder", apps}, strings.NewReader(words+"\n"), &out); err != nil {
		t.Fatal(err, out.String())
	}
	t.Log(out.String())
	if !fileExists(filepath.Join(orgDir, "config.json")) || !fileExists(filepath.Join(adminDir(), "admin.json")) {
		t.Fatal("the server's folder or the admin page's settings aren't back")
	}
	if data, err := os.ReadFile(filepath.Join(slackRoot, "C0PRODLAMP", "2026-12-01.jsonl")); err != nil || !strings.Contains(string(data), "Dim to 1%") {
		t.Fatalf("the Slack channels' log isn't back: %v\n%s", err, out.String())
	}
	vaultForget()
	if _, err := openVault(); err != nil {
		t.Fatal("the vault doesn't open by itself on this machine:", err)
	}
	if _, err := loadApp("payments"); err != nil {
		t.Fatal("the app isn't back:", err)
	}
	if secrets, err := loadAppSecrets("payments"); err != nil || secrets.OpenRouterAPIKey != "sk-or-kept-in-the-vault" {
		t.Fatal("the app's settings aren't back from the vault:", secrets.OpenRouterAPIKey, err)
	}
	if !fileExists(filepath.Join(apps, "app-payments", appConfigFile)) {
		t.Fatal("the app isn't in --apps-folder")
	}
	// This machine claims the folder now, and backs up there.
	b := loadServerBackups()
	var claim serverClaim
	data, _ := os.ReadFile(filepath.Join(bucket, "prod1", serverClaimName))
	json.Unmarshal(data, &claim)
	if b.Claim == "" || b.Claim == "old" || claim.Claim != b.Claim || b.Bucket != bucket {
		t.Fatalf("%+v %+v", b, claim)
	}
	if config, _ := loadApp("payments"); config.backups().Offsite != filepath.Join(bucket, "prod1", "apps", "payments") {
		t.Fatal(config.backups())
	}
	// A drill on another "new machine": all comes back, nothing claims the
	// folder, and the copy has no bucket to write to.
	claimed, _ := os.ReadFile(filepath.Join(bucket, "prod1", serverClaimName))
	for _, gone := range []string{orgDir, vaultDir(), os.Getenv("HI_VAULT_KEY_DIR"), adminDir(), appDir("payments"), appSnapshotsDir("payments"), filepath.Join(apps, "app-payments")} {
		os.RemoveAll(gone)
	}
	vaultForget()
	out.Reset()
	if err := serverRestoreCommand([]string{"--from", bucket + "/prod1", "--drill", "--apps-folder", apps}, strings.NewReader(words+"\n"), &out); err != nil {
		t.Fatal(err, out.String())
	}
	if now, _ := os.ReadFile(filepath.Join(bucket, "prod1", serverClaimName)); !bytes.Equal(now, claimed) {
		t.Fatal("a drill took the folder over")
	}
	if b := loadServerBackups(); b.on() || b.Claim != "" {
		t.Fatalf("the drill's copy can write to the bucket: %+v", b)
	}
	if _, err := loadServerBucket(loadServerBackups()); err == nil {
		t.Fatal("the drill's copy kept the bucket's keys")
	}
	if config, _ := loadApp("payments"); config.backups().Offsite != "" {
		t.Fatal("a drilled app copies offsite:", config.backups())
	}
	if !strings.Contains(out.String(), "The drill is done") {
		t.Fatal(out.String())
	}
	// Once more is refused: this machine has a server now.
	if err := serverRestoreCommand([]string{"--from", bucket + "/prod1", "--no-start"}, strings.NewReader(words+"\n"), &out); err == nil || !strings.Contains(err.Error(), "runs a server already") {
		t.Fatal(err)
	}
}

// A server that listened on the old machine's address listens on this
// one's; one on a peer of its own keeps none.
func TestServerRestoreListen(t *testing.T) {
	dir := t.TempDir()
	saved := hostIsHere
	hostIsHere = func(host string) bool { return host == "127.0.0.1" }
	t.Cleanup(func() { hostIsHere = saved })
	var out bytes.Buffer
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"listen":"127.0.0.1:7373"}`), 0o600)
	if err := serverRestoreListen(dir, &out); err != nil || out.Len() != 0 {
		t.Fatal(err, out.String())
	}
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"listen":"100.100.9.9:7373","peer":{"id":"abc","name":"x-server"}}`), 0o600)
	if err := serverRestoreListen(dir, &out); err != nil {
		t.Fatal(err)
	}
	if config, _ := loadServerConfig(dir); config.Listen != "" || config.Peer == nil {
		t.Fatalf("%+v", config)
	}
}

// The key of the server's snapshots is in the bucket, sealed, also when
// a later step of the backup fails: without it nothing there opens.
func TestServerStateKeyIsSealedBeforeWhatCanFail(t *testing.T) {
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("restic isn't installed")
	}
	setupServerBackupsTest(t)
	vaultTest(t)
	t.Setenv("HI_ADMIN_DIR", filepath.Join(t.TempDir(), "admin"))
	if _, err := initVault(vaultSlotFile); err != nil {
		t.Fatal(err)
	}
	vaultTestWords(t)
	bucket := filepath.Join(t.TempDir(), "bucket")
	if err := saveServerBackups(serverBackups{Bucket: bucket, Name: "prod1", Claim: "old"}); err != nil {
		t.Fatal(err)
	}
	writeSecretFile(serverBucketSecret(serverBackupsDir()), []byte(`{"key_id":"","secret":""}`), 0o600)
	slackRoot := filepath.Join(t.TempDir(), "share", "slack-ingest")
	savedRoot, savedRestic := slackIngestRoot, appRestic
	slackIngestRoot = func() string { return slackRoot }
	appRestic = func(env []string, dir string, args ...string) (string, error) {
		if slices.Contains(args, "hi-server-slack") {
			return "", errors.New("the bucket doesn't answer")
		}
		return savedRestic(env, dir, args...)
	}
	t.Cleanup(func() { slackIngestRoot, appRestic = savedRoot, savedRestic })
	os.MkdirAll(filepath.Join(slackRoot, "C0PRODLAMP"), 0o700)
	var out bytes.Buffer
	if err := serverBackupsState(false, &out); err == nil || !strings.Contains(err.Error(), "the Slack channels' log") {
		t.Fatal(err, out.String())
	}
	if !fileExists(filepath.Join(bucket, "prod1", "server", appSealedKeyName)) {
		t.Fatal("the server's state is in the bucket, and its key isn't")
	}
	if loadServerStateStatus().KeySealed == "" {
		t.Fatal("the status doesn't say the key is sealed")
	}
}
