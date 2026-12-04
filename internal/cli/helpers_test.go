package cli

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Helpers only tests use. They live here, not beside the code they
// reach into, so that nothing unused ships in the binary.

// adminBoxesForget empties the admin page's cache of boxes.
func adminBoxesForget() {
	adminBoxesCache.Lock()
	adminBoxesCache.at, adminBoxesCache.boxes = map[string]time.Time{}, map[string][]adminBox{}
	adminBoxesCache.Unlock()
}

// appTestDevSettings are the values the dev box gets.
func appTestDevSettings(team string) map[string]string {
	values, _, _ := appSlotSettings(team, appSlotDev)
	return values
}

// writeTeamAppFiles writes a slot's settings folder and gives the folder
// of its file settings, which its box mounts at /hi-files.
func writeTeamAppFiles(team, slot string) (string, error) {
	dir, _, err := writeAppSlotSettings(team, slot)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "files"), nil
}

// appSpendSince adds up what model calls cost through hi since from.
func appSpendSince(team string, from time.Time) float64 {
	total, _ := appSpendBetween(team, from, time.Now().UTC().Add(time.Minute))
	return total
}

// newNetExposeRelayWithKey is the relay of a --link exposure to a
// service that stays where it is.
func newNetExposeRelayWithKey(target, key string, expires time.Time, log io.Writer) http.Handler {
	return newNetExposeRelayTo(func() string { return target }, key, expires, log, nil, nil)
}

// readSkillBundle reads and checks one bundle file in this repository's
// bundles/, where every skill comes from a repository at a commit.
func readSkillBundle(path string) (skillBundle, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return skillBundle{}, err
	}
	return parseSkillBundle(data, path, false)
}

// flush waits for queued Slack calls.
func (b *slackBridge) flush() {
	done := make(chan struct{})
	b.queue <- func() { close(done) }
	<-done
}

func secretFileExists(f secretFile) bool {
	_, err := readSecretFile(f)
	return err == nil
}
