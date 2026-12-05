package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// What admins did: the record the page keeps.

// adminActivity is one line of activity.jsonl.
type adminActivity struct {
	At   time.Time `json:"at"`
	Who  string    `json:"who"`
	What string    `json:"what"`
	App  string    `json:"app,omitempty"`
	// Org marks the org server's audit, on its machine.
	Org bool `json:"org,omitempty"`
}

func adminActivityPath() string { return filepath.Join(adminDir(), "activity.jsonl") }

// adminRecord adds what an admin did to Activity.
func adminRecord(who, app, what string) {
	os.MkdirAll(adminDir(), 0o700)
	file, err := os.OpenFile(adminActivityPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	data, _ := json.Marshal(adminActivity{At: time.Now().UTC(), Who: who, What: what, App: app})
	file.Write(append(data, '\n'))
}

// appRecord adds what hi noticed or did for an app to Activity: news no
// one has to act on, kept off the ops channel, which hears only what needs
// someone (hi_slack_one_ops_channel.md). Plain text, not Slack's.
var appRecord = func(app, what string) {
	adminRecord("hi", app, what)
}

// adminActivities are the newest lines first, at most limit.
func adminActivities(limit int) []adminActivity {
	data, err := os.ReadFile(adminActivityPath())
	if err != nil {
		return []adminActivity{}
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	list := []adminActivity{}
	for i := len(lines) - 1; i >= 0 && len(list) < limit; i-- {
		var entry adminActivity
		if json.Unmarshal([]byte(lines[i]), &entry) == nil {
			list = append(list, entry)
		}
	}
	return list
}

// adminActor is who a change on the command line was made by.
func adminActor() string {
	return firstNonEmpty(os.Getenv("USER"), "an admin") + " on the machine"
}
