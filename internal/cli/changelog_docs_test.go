package cli

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// docs/changelog.md has each release once, oldest first, so the newest
// is its last entry: the release workflow builds a tag only when that
// entry is the tag's. docs/roadmap.md holds plans, not releases.
func TestChangelogIsInVersionOrder(t *testing.T) {
	heading := regexp.MustCompile(`(?m)^### v(\d+)\.(\d+)\.(\d+)(?: and v\d+\.\d+\.\d+)? — \S`) // one old entry is for two versions
	data, err := os.ReadFile(repoPath("docs", "changelog.md"))
	if err != nil {
		t.Fatal(err)
	}
	if loose := regexp.MustCompile(`(?m)^### v\d.*$`).FindAllString(string(data), -1); len(loose) != len(heading.FindAllString(string(data), -1)) {
		t.Fatalf("an entry's heading isn't \"### vX.Y.Z — Title\": %d of %d are", len(heading.FindAllString(string(data), -1)), len(loose))
	}
	last := [3]int{}
	for _, m := range heading.FindAllStringSubmatch(string(data), -1) {
		var v [3]int
		for i := range v {
			for _, digit := range m[i+1] {
				v[i] = v[i]*10 + int(digit-'0')
			}
		}
		if !(v[0] > last[0] || v[0] == last[0] && (v[1] > last[1] || v[1] == last[1] && v[2] > last[2])) {
			t.Errorf("v%d.%d.%d comes after v%d.%d.%d", v[0], v[1], v[2], last[0], last[1], last[2])
		}
		last = v
	}
	if last == [3]int{} {
		t.Fatal("no entries")
	}
	roadmap, err := os.ReadFile(repoPath("docs", "roadmap.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(roadmap), "\n") {
		if strings.HasPrefix(line, "### v") {
			t.Errorf("a release in the roadmap, not the changelog: %s", line)
		}
	}
}
