package cli

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Bun is pinned: the box image, hi install bun, and hi's CI must name the
// same release and the same checksums, or a project checks on one Bun and
// runs on another.
func TestBunIsOneVersionEverywhere(t *testing.T) {
	release := regexp.MustCompile(`oven-sh/bun/releases/download/bun-v(\d+\.\d+\.\d+)\b`)
	sum := regexp.MustCompile(`\b[0-9a-f]{64}\b`)
	box := release.FindAllStringSubmatch(boxContainerfile, -1)
	if len(box) != 1 {
		t.Fatalf("the Containerfile names %d Bun releases, want one pinned release", len(box))
	}
	version := box[0][1]
	var bunStep string
	for _, step := range strings.Split(boxContainerfile, "\nRUN ") {
		if strings.Contains(step, "no Bun build") {
			bunStep = step
		}
	}
	boxSums := sum.FindAllString(bunStep, -1)
	if len(boxSums) != 2 {
		t.Fatalf("the Containerfile's Bun step has %d checksums, want x64 and aarch64", len(boxSums))
	}

	script := string(setupScript)
	if got := release.FindAllStringSubmatch(script, -1); len(got) != 1 || got[0][1] != version {
		t.Fatalf("install.sh: Bun %v, the box image: %s", got, version)
	}
	for _, s := range boxSums {
		if !strings.Contains(script, s) {
			t.Errorf("install.sh lacks the box image's Bun checksum %s", s)
		}
	}
	if strings.Contains(script, "bun/releases/latest") || strings.Contains(boxContainerfile, "bun/releases/latest") {
		t.Error("a latest Bun download is left")
	}

	for _, workflow := range []string{"helper.yml", "templates.yml"} {
		data, err := os.ReadFile("../../.github/workflows/" + workflow)
		if err != nil {
			t.Fatal(err)
		}
		pins := regexp.MustCompile(`bun-version: (\S+)`).FindAllStringSubmatch(string(data), -1)
		if len(pins) == 0 || slices.ContainsFunc(pins, func(pin []string) bool { return pin[1] != version }) {
			t.Errorf("%s: bun-version %v, the box image: %s", workflow, pins, version)
		}
	}
}
