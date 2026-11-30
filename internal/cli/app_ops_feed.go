package cli

// The server's ops channel (hi_slack_ops_feed.md,
// hi_slack_one_ops_channel.md): one Slack channel for admins, the server's
// approvals and warnings, and the operations of every app on the server's
// Slack app, set once on the server (Server → Slack, or hi server slack
// ops). An app on
// it posts each notice there as one short line, "*app* · …", and the rest
// in that line's thread. hi keeps the line's timestamp in the app's keys
// (ops-threads), so the server hands the app the replies in its threads
// alone, and the lead's proxy lets it answer there and nowhere else in
// the feed.

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// appOpsThreadsFile is in the app's keys, which its proxy mounts: the
	// feed's threads that are the app's, a Slack timestamp a line.
	appOpsThreadsFile = "ops-threads"
	// appOpsThreadsKeep is how long a thread stays the app's: a reply to
	// a warning weeks later still reaches its lead.
	appOpsThreadsKeep = 90 * 24 * time.Hour
	// appOpsThreadsPrune is the file's size past which old threads go.
	appOpsThreadsPrune = 256 << 10
	// appOpsHeadMax is how long a notice's first line may be before hi
	// cuts it at its first sentence.
	appOpsHeadMax = 140
)

// appServerOpsFeed is the server's ops channel, or "" when the server has
// no Slack app.
// Tests replace it.
var appServerOpsFeed = func() string {
	dir := adminOrgDir()
	if dir == "" {
		return ""
	}
	config, err := loadSlackConfig(dir)
	if err != nil || config == nil {
		return ""
	}
	return config.Channel
}

// appOnOpsFeed says the app's ops channel is the server's ops feed.
func appOnOpsFeed(config appConfig) bool {
	if !appUsesServerSlack(config) || config.OpsChannel == "" || config.OpsChannel == config.Channel {
		return false
	}
	return config.OpsChannel == appServerOpsFeed()
}

var appOpsThreadsMu sync.Mutex

func appOpsThreadsPath(app string) string { return filepath.Join(appKeysDir(app), appOpsThreadsFile) }

// appNoteOpsThread makes a thread in the feed the app's.
func appNoteOpsThread(app, ts string) error {
	if app == "" || ts == "" {
		return nil
	}
	appOpsThreadsMu.Lock()
	defer appOpsThreadsMu.Unlock()
	path := appOpsThreadsPath(app)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = file.WriteString(ts + "\n")
	info, statErr := file.Stat()
	file.Close()
	if err != nil {
		return err
	}
	if statErr == nil && info.Size() > appOpsThreadsPrune {
		// Rare: a few years of notices. The old threads go.
		var kept []string
		for thread := range readOpsThreads(path, time.Now()) {
			kept = append(kept, thread)
		}
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, []byte(strings.Join(kept, "\n")+"\n"), 0o600); err != nil {
			return err
		}
		return os.Rename(tmp, path)
	}
	return nil
}

// appOwnsOpsThread says a thread in the feed is the app's.
func appOwnsOpsThread(app, ts string) bool {
	return ts != "" && readOpsThreads(appOpsThreadsPath(app), time.Now())[ts]
}

// readOpsThreads reads an ops-threads file: the threads of the last 90
// days.
func readOpsThreads(path string, now time.Time) map[string]bool {
	threads := map[string]bool{}
	file, err := os.Open(path)
	if err != nil {
		return threads
	}
	defer file.Close()
	oldest := appSlackTS(now.Add(-appOpsThreadsKeep))
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		if ts := strings.TrimSpace(lines.Text()); ts != "" && !appTSBefore(ts, oldest) {
			threads[ts] = true
		}
	}
	return threads
}

// appOpsSplit is a notice as the feed shows it: a short first line, and
// the rest for its thread. The first line is the notice's own, cut at its
// first sentence when it is long.
func appOpsSplit(text string) (head, rest string) {
	text = strings.TrimSpace(text)
	head, rest, _ = strings.Cut(text, "\n")
	if len(head) > appOpsHeadMax {
		if end := appOpsSentenceEnd(head); end > 0 {
			rest = strings.TrimSpace(head[end:] + "\n" + rest)
			head = head[:end]
		}
	}
	return strings.TrimSpace(head), strings.TrimSpace(rest)
}

// appOpsSentenceEnd is where a line's first sentence ends, after its
// full stop, or 0: past a few words, and not inside a link or code.
func appOpsSentenceEnd(line string) int {
	inLink, inCode := false, false
	for i := 0; i < len(line)-1; i++ {
		switch line[i] {
		case '<':
			inLink = true
		case '>':
			inLink = false
		case '`':
			inCode = !inCode
		case '.', '!', '?':
			if inLink || inCode || i < 20 || line[i+1] != ' ' {
				continue
			}
			if before := strings.ToLower(line[max(0, i-3):i]); strings.HasSuffix(before, "e.g") || strings.HasSuffix(before, "i.e") {
				continue
			}
			return i + 1
		}
	}
	return 0
}

// appOpsHead is a line in the feed: the app's name first, as every app
// posts there.
func appOpsHead(app, text string) string { return "*" + app + "* · " + text }

// appOpsPoster is what posts a notice: a line, and a reply in its thread.
type appOpsPoster struct {
	post   func(text string) (string, error)
	postIn func(thread, text string) error
}

// appPostOps posts a notice in the app's ops channel: its first line, and
// the rest in that line's thread, so the channel stays quiet. In the
// server's ops feed the line names the app, and its thread is the app's.
func appPostOps(poster appOpsPoster, app string, feed bool, text string) (string, error) {
	head, rest := appOpsSplit(text)
	if feed {
		head = appOpsHead(app, head)
	}
	ts, err := poster.post(head)
	if err != nil {
		return ts, err
	}
	if feed {
		appNoteOpsThread(app, ts)
	}
	if rest != "" {
		// The line is out; the rest is said as well as Slack lets it.
		poster.postIn(ts, rest)
	}
	return ts, nil
}
