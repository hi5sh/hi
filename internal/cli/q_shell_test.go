package cli

import "testing"

// A command is checked as bash and runs in the person's shell. Where
// the two read it differently, it is never "read-only", which --yes
// runs without asking.
func TestReadOnlyIsOnlyKnownInAShellReadAsBash(t *testing.T) {
	for _, c := range []struct {
		shell, command string
		want           bool
	}{
		{"bash", "ls *(x)", true},
		{"sh", "ls", true},
		{"zsh", "ls -la", true},
		{"zsh", "ls *(e:'rm -rf x':)", false},
		{"fish", "ls", false},
		{"nu", "ls", false},
	} {
		if got := qShellReadAsBash(c.shell, c.command); got != c.want {
			t.Errorf("%s, %q: %v", c.shell, c.command, got)
		}
	}
	// What the check itself says of zsh's pattern: read-only, as bash.
	if risk := assessCommand("ls *(e:'rm -rf x':)", "/home/a").risk; risk != qReadOnly {
		t.Logf("the bash check classes zsh's pattern %v", risk)
	}
}
