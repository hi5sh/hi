package cli

// What a person is told of in the chat itself: a limit that is near, or was
// reached. Each is a box in the running chat, where it happened, so that who
// works there sees it without Slack. hi keeps what it says and nothing of
// the chat.

import (
	"path/filepath"
	"slices"
	"time"
)

// chatNotice is one box.
type chatNotice struct {
	// Key names what it tells, so that it is told once.
	Key  string    `json:"key"`
	At   time.Time `json:"at"`
	Chat string    `json:"chat"`
	// App is set for one about an app, and About is what of it: ai or build.
	App   string `json:"app,omitempty"`
	About string `json:"about,omitempty"`
	// Stop says that something stopped; else it is a warning.
	Stop bool   `json:"stop,omitempty"`
	Text string `json:"text"`
}

const (
	chatNoticesKept = 100
	// chatNoticesFor is how long one stays: longer than the month it is of.
	chatNoticesFor = 62 * 24 * time.Hour
)

func chatNoticesPath(person string) string {
	return filepath.Join(chatPersonDir(person), "notices.json")
}

func chatNoticesOf(person string) []chatNotice {
	notices := []chatNotice{}
	readJSONFile(chatNoticesPath(person), &notices)
	return notices
}

// chatAddNotice puts a box in a person's chat. fresh is false when they were
// told before.
func chatAddNotice(person string, n chatNotice) (fresh bool, err error) {
	if !fileExists(chatPersonPath(person)) {
		return false, nil // they are gone
	}
	unlock, err := lockFile(filepath.Join(chatPersonDir(person), ".notices.lock"))
	if err != nil {
		return false, err
	}
	defer unlock()
	notices, now := chatNoticesOf(person), time.Now().UTC()
	if slices.ContainsFunc(notices, func(one chatNotice) bool { return one.Key == n.Key }) {
		return false, nil
	}
	if n.At.IsZero() {
		n.At = now
	}
	notices = append(slices.DeleteFunc(notices, func(one chatNotice) bool { return now.Sub(one.At) > chatNoticesFor }), n)
	return true, writeJSONFile(chatNoticesPath(person), notices[max(0, len(notices)-chatNoticesKept):], 0o600)
}
