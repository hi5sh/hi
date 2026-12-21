package cli

import (
	"io"
	"os/exec"
	"slices"
	"testing"
)

// A dev box started from a systemd unit, such as the admin page's job
// that restarts the dev boxes, gets its monitor in a scope of its own:
// in the job's cgroup, systemd stops it, and the box, when the job ends.
func TestBoxEngineOutsideService(t *testing.T) {
	if _, err := exec.LookPath("systemd-run"); err != nil {
		t.Skip("no systemd-run here")
	}
	var calls [][]string
	saved := boxCommand
	boxCommand = func(stdin io.Reader, stdout, stderr io.Writer, name string, args ...string) error {
		calls = append(calls, append([]string{name}, args...))
		return nil
	}
	t.Cleanup(func() { boxCommand = saved })
	engine := boxEngine{name: "podman", bin: "/usr/bin/podman"}

	t.Setenv("INVOCATION_ID", "")
	engine.outsideService().output("run", "-d", "box")
	t.Setenv("INVOCATION_ID", "abc")
	engine.output("start", "box")
	engine.outsideService().output("start", "box")
	engine.outsideService().output("rm", "-f", "box")

	want := [][]string{
		{"/usr/bin/podman", "run", "-d", "box"},
		{"/usr/bin/podman", "start", "box"},
		{"systemd-run", "--user", "--scope", "--quiet", "--collect", "--", "/usr/bin/podman", "start", "box"},
		{"/usr/bin/podman", "rm", "-f", "box"},
	}
	if !slices.EqualFunc(calls, want, slices.Equal) {
		t.Fatalf("calls:\n%q\nwant:\n%q", calls, want)
	}
}
