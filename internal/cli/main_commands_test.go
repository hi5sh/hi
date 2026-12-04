package cli

import (
	"bytes"
	"os"
	"regexp"
	"slices"
	"testing"
)

// The command table, hi's help, and the guide's command reference name
// the same commands: one a person can type is in all three, and neither
// text names one that isn't there.
func TestHelpAndReferenceNameEveryCommand(t *testing.T) {
	var help bytes.Buffer
	printUsage(&help)
	reference, err := os.ReadFile(repoPath("site", "guide", "reference", "commands.md"))
	if err != nil {
		t.Fatal(err)
	}
	named := func(text []byte, pattern string) map[string]bool {
		found := map[string]bool{}
		for _, m := range regexp.MustCompile(pattern).FindAllSubmatch(text, -1) {
			found[string(m[1])] = true
		}
		return found
	}
	inHelp := named(help.Bytes(), `(?m)^  hi ([a-z][a-z-]*)`)
	inReference := named(reference, "(?m)^\\| `hi ([a-z][a-z-]*)")
	known := map[string]bool{}
	seen := map[string]bool{}
	for _, command := range commands() {
		for _, name := range command.names {
			if seen[name] {
				t.Errorf("%s is in the table twice", name)
			}
			seen[name] = true
			known[name] = known[name] || !command.hidden
		}
		if command.hidden || command.names[0] == "help" || command.names[0] == "version" {
			continue
		}
		if !slices.ContainsFunc(command.names, func(name string) bool { return inHelp[name] }) {
			t.Errorf("hi %s isn't in hi help", command.names[0])
		}
		if !slices.ContainsFunc(command.names, func(name string) bool { return inReference[name] }) {
			t.Errorf("hi %s isn't in site/guide/reference/commands.md", command.names[0])
		}
	}
	for name := range inHelp {
		if !known[name] {
			t.Errorf("hi help names hi %s, which isn't a command people type", name)
		}
	}
	for name := range inReference {
		if !known[name] {
			t.Errorf("the command reference names hi %s, which isn't a command people type", name)
		}
	}
}

func TestAnUnknownCommandSaysSoAndOldPlumbingStillRuns(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"nosuch"}, nil, &stdout, &stderr); code != 2 || !bytes.Contains(stderr.Bytes(), []byte(`hi: unknown command "nosuch"`)) {
		t.Fatalf("%d %s", code, stderr.String())
	}
	stderr.Reset()
	// hi team answers only for what old units start.
	if code := run([]string{"team", "ls"}, nil, &stdout, &stderr); code != 2 || !bytes.Contains(stderr.Bytes(), []byte(`hi: unknown command "team"`)) {
		t.Fatalf("%d %s", code, stderr.String())
	}
	stdout.Reset()
	if code := run([]string{"--version"}, nil, &stdout, &stderr); code != 0 || stdout.String() != "hi "+version+"\n" {
		t.Fatalf("%d %q", code, stdout.String())
	}
}
