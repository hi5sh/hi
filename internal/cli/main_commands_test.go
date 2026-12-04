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

// The same for hi app: its table, hi app help, and the reference.
func TestHelpAndReferenceNameEveryAppCommand(t *testing.T) {
	var help bytes.Buffer
	printTeamUsage(&help)
	reference, err := os.ReadFile(repoPath("site", "guide", "reference", "commands.md"))
	if err != nil {
		t.Fatal(err)
	}
	// "hi app freeze|unfreeze <name>" names two; the reference writes | as \|.
	named := func(text []byte, pattern string) map[string]bool {
		found := map[string]bool{}
		for _, m := range regexp.MustCompile(pattern).FindAllSubmatch(text, -1) {
			for _, name := range regexp.MustCompile(`\\?\|`).Split(string(m[1]), -1) {
				found[name] = true
			}
		}
		return found
	}
	const words = `([a-z][a-z-]*(?:\\?\|[a-z][a-z-]*)*)`
	inHelp := named(help.Bytes(), `(?m)^  hi app `+words)
	inReference := named(reference, "(?m)^\\| `hi app "+words)
	known := map[string]bool{"channel": true} // the lead's, and the machine's by name
	for name := range appLeadCommands {
		known[name] = true
	}
	seen := map[string]bool{}
	for _, command := range appCommands() {
		for _, name := range command.names {
			if seen[name] {
				t.Errorf("%s is in the table twice", name)
			}
			seen[name] = true
			known[name] = known[name] || !command.hidden
		}
		if (command.run == nil) == (command.status == nil) {
			t.Errorf("%s: run or status, one of the two", command.names[0])
		}
		if command.hidden {
			continue
		}
		if !slices.ContainsFunc(command.names, func(name string) bool { return inHelp[name] }) {
			t.Errorf("hi app %s isn't in hi app help", command.names[0])
		}
		if !slices.ContainsFunc(command.names, func(name string) bool { return inReference[name] }) {
			t.Errorf("hi app %s isn't in site/guide/reference/commands.md", command.names[0])
		}
	}
	for name := range inHelp {
		if !known[name] {
			t.Errorf("hi app help names hi app %s, which isn't a command", name)
		}
	}
	for name := range inReference {
		if !known[name] {
			t.Errorf("the command reference names hi app %s, which isn't a command", name)
		}
	}
}
