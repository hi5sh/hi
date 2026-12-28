package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// environmentPlumbing are the HI_ variables that pass between hi's own
// processes: a person never sets or reads one, so the reference page
// leaves them out. Each says what it is for.
var environmentPlumbing = map[string]string{
	"HI_ADMIN_BY":           "the admin page's job: who started it",
	"HI_ADMIN_TERM":         "marks the admin page's terminal",
	"HI_ASKPASS_TOKEN":      "the admin page's sudo askpass",
	"HI_APP_SOCKET":         "the lead's box: the broker's socket",
	"HI_DEV_SOCKET":         "the dev box: the broker's socket",
	"HI_BOX_ASK":            "the box proxy: where to ask about a new host",
	"HI_BOX_CHATGPT":        "the box proxy: a ChatGPT plan's sign-in",
	"HI_BOX_EVENTS":         "the box proxy: its events log",
	"HI_BOX_FALLBACK":       "the box proxy: fall back to OpenRouter",
	"HI_BOX_FALLBACK_MODEL": "the box proxy: the model to fall back to",
	"HI_BOX_KEY":            "a box's placeholder key for Codex",
	"HI_BOX_ORIGINATOR":     "the box proxy: the originator header",
	"HI_BOX_PUBLIC_ONLY":    "the box proxy: refuse private addresses",
	"HI_BOX_GATE":           "the box proxy: the socket OpenRouter's calls go through",
	"HI_BOX_PAID":           "the box proxy: a file with the calls OpenRouter pays for",
	"HI_BOX_ROLE":           "the box proxy: whose calls these are",
	"HI_BOX_SELF":           "the box proxy: its own address",
	"HI_BOX_SLACK_KEYS":     "the box proxy: Slack's tokens",
	"HI_BOX_TLS_PORTS":      "the box proxy: database ports",
	"HI_BOX_WHO":            "the box proxy: who a model call is for",
	"HI_CHECK":              "best-of: --check, in the box",
	"HI_SCORE":              "best-of: --score, in the box",
	"HI_SCORE_MAX":          "best-of: the score's time limit, in the box",
	"HI_CLOUD":              "a rented machine: its cloud",
	"HI_MANAGED":            "a rented machine: started through a server",
	"HI_DATA_REPOS":         "a rented machine: its data repositories",
	"HI_FOREGROUND":         "a rented job: stay in the foreground",
	"HI_SCRIPT_B64":         "a rented job: its script",
	"HI_GEMINI_URL":         "a box: Gemini through the proxy",
	"HI_SLACK_CHANNELS":     "the lead's box: its Slack channels",
	"HI_SLACK_COMMAND":      "the lead's box: its slash command",
	"HI_SLACK_OPS_FEED":     "the lead's box: the ops channel",
	"HI_SLACK_SHARED":       "the lead's box: on the server's Slack app",
	"HI_TEAM":               "the dev box: the app's name",
	"HI_TEST_VAULT":         "the tests: a vault for every test",
}

// A new HI_ variable is on the reference page, or is plumbing by name:
// the page doesn't fall behind the code.
func TestEnvironmentPageNamesEveryVariable(t *testing.T) {
	page, err := os.ReadFile(repoPath("site", "guide", "reference", "environment.md"))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	pattern := regexp.MustCompile(`HI_[A-Z0-9_]+`)
	files, _ := filepath.Glob("*.go")
	scripts, _ := filepath.Glob(repoPath("scripts", "*"))
	more, _ := filepath.Glob(repoPath("scripts", "*", "*"))
	for _, file := range append(append(files, scripts...), more...) {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			continue // a folder
		}
		for _, name := range pattern.FindAllString(string(data), -1) {
			// HI_BOX_ and HI_Q_ are a comment's "HI_BOX_*".
			if !strings.HasSuffix(name, "_") && names[name] == "" {
				names[name] = filepath.Base(file)
			}
		}
	}
	if len(names) < 50 {
		t.Fatalf("found only %d variables: the search is broken", len(names))
	}
	var missing, both, stale []string
	for name, file := range names {
		documented := strings.Contains(string(page), "`"+name+"`")
		_, plumbing := environmentPlumbing[name]
		switch {
		case !documented && !plumbing:
			missing = append(missing, name+" ("+file+")")
		case documented && plumbing:
			both = append(both, name)
		}
	}
	for name := range environmentPlumbing {
		if names[name] == "" {
			stale = append(stale, name)
		}
	}
	sort.Strings(missing)
	sort.Strings(both)
	sort.Strings(stale)
	if len(missing) > 0 {
		t.Errorf("not on site/guide/reference/environment.md, and not in environmentPlumbing:\n  %s", strings.Join(missing, "\n  "))
	}
	if len(both) > 0 {
		t.Errorf("on the page and in environmentPlumbing; take them out of one: %s", strings.Join(both, ", "))
	}
	if len(stale) > 0 {
		t.Errorf("in environmentPlumbing but not in the code any more: %s", strings.Join(stale, ", "))
	}
}
