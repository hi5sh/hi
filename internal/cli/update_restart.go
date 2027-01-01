package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// After an update, a running `hi server run` (or `hi org run`, from before) or
// app (`hi app __serve`, `hi team __serve` in older units) still runs the
// old binary until it restarts. hi update finds them, and the systemd unit
// that runs them, and offers to restart them.

// These are replaced in tests.
var (
	updateProcRoot   = "/proc"
	updateIsTerminal = isTerminal
	updateRun        = func(stdin io.Reader, stdout, stderr io.Writer, name string, args ...string) error {
		command := exec.Command(name, args...)
		command.Stdin, command.Stdout, command.Stderr = stdin, stdout, stderr
		return command.Run()
	}
)

// staleServer is an org server, or a team, running a binary that has since
// been replaced.
type staleServer struct {
	pid  int
	unit string // such as hi-server.service, or "" when systemd doesn't run it
	user bool   // a systemd --user unit
	team string // the team's name; "" for a hi server
	// admin is the admin page (hi server __page), a user service.
	admin bool
	// entrance is the entrances' service (hi net entrance __serve).
	entrance bool
	chat     bool // the org's chat (hi server __chat)
	agencies bool // the agencies (hi server __agencies)
	// front is the served thing whose front this is (hi serve, on this
	// machine): hi run in a container, from the host's binary.
	front string
}

// what names it in a sentence.
func (s staleServer) what() string {
	if s.team != "" {
		return "App " + s.team
	}
	if s.admin {
		return "The admin page"
	}
	if s.entrance {
		return "The entrances"
	}
	if s.chat {
		return "The chat"
	}
	if s.agencies {
		return "The agencies' service"
	}
	if s.front != "" {
		return "The front of " + s.front
	}
	return "A hi server"
}

// staleServers lists hi servers started from path whose binary has been
// replaced since: Linux shows their executable as "<path> (deleted)".
func staleServers(path string) []staleServer {
	entries, err := os.ReadDir(updateProcRoot)
	if err != nil {
		return nil
	}
	var servers []staleServer
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		dir := filepath.Join(updateProcRoot, entry.Name())
		executable, err := os.Readlink(filepath.Join(dir, "exe"))
		if err != nil {
			continue
		}
		command, err := os.ReadFile(filepath.Join(dir, "cmdline"))
		if err != nil {
			continue
		}
		args := strings.Split(strings.TrimRight(string(command), "\x00"), "\x00")
		server := staleServer{pid: pid}
		if len(args) >= 4 && args[1] == "serve" && args[2] == "__front" {
			// The front runs the host's binary under another path, mounted
			// into its container: it is old when it isn't the file at path.
			running, err := os.Stat(filepath.Join(dir, "exe"))
			installed, statErr := os.Stat(path)
			if err != nil || statErr != nil || os.SameFile(running, installed) {
				continue
			}
			server.unit, server.user = systemdUnit(filepath.Join(dir, "cgroup"))
			name, ok := strings.CutPrefix(strings.TrimSuffix(server.unit, "-front.service"), "hi-serve-")
			if !ok || !server.user || !strings.HasSuffix(server.unit, "-front.service") {
				continue
			}
			server.front = name
			servers = append(servers, server)
			continue
		}
		if executable != path+" (deleted)" {
			continue
		}
		switch {
		case len(args) >= 3 && args[1] == "server" && args[2] == "run":
		case len(args) == 4 && args[1] == "app" && args[2] == "__serve":
			server.team = args[3]
		case len(args) == 3 && args[1] == "server" && args[2] == "__page":
			server.admin = true
		case len(args) == 3 && args[1] == "server" && args[2] == "__chat":
			server.chat = true
		case len(args) == 3 && args[1] == "server" && args[2] == "__agencies":
			server.agencies = true
		case len(args) == 4 && args[1] == "net" && args[2] == "entrance" && args[3] == "__serve":
			server.entrance = true
		default:
			continue
		}
		server.unit, server.user = systemdUnit(filepath.Join(dir, "cgroup"))
		servers = append(servers, server)
	}
	return servers
}

// systemdUnit reads the service a process belongs to from its cgroup, such
// as 0::/user.slice/user-1000.slice/user@1000.service/app.slice/hi-server.service.
func systemdUnit(cgroupPath string) (string, bool) {
	data, err := os.ReadFile(cgroupPath)
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(data), "\n") {
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 {
			continue
		}
		segments := strings.Split(parts[2], "/")
		for i := len(segments) - 1; i >= 0; i-- {
			if strings.HasSuffix(segments[i], ".service") {
				if strings.HasPrefix(segments[i], "user@") {
					return "", false // the user's manager itself, not a unit in it
				}
				return segments[i], strings.Contains(parts[2], "/user@")
			}
		}
	}
	return "", false
}

// restartStaleServers offers to restart servers that run an old binary.
// mode is "ask", "yes", or "no".
func restartStaleServers(path, newVersion, mode string, stdin io.Reader, stdout, stderr io.Writer) error {
	var failed []string
	for _, server := range staleServers(path) {
		if server.unit == "" {
			fmt.Fprintf(stdout, "%s (process %d) still runs the old version; restart it to run %s.\n", server.what(), server.pid, newVersion)
			continue
		}
		down := "It is down for about a second."
		if server.front != "" {
			down = "Open connections to " + server.front + " drop; the model keeps running."
		}
		if server.team != "" {
			down = "Its lead restarts, which takes about half a minute; the app stays up, and moves to new boxes with the new hi in the next few minutes."
		}
		if server.admin {
			down = "The page is down for a second; its jobs go on."
		}
		if server.entrance {
			down = "The apps' addresses on the machine's own entrances are down for a second; their NetBird addresses aren't."
		}
		if server.chat {
			down = "The chat is down for a few seconds; answers being written are kept for their people as far as they came."
		}
		if server.agencies {
			down = "The agencies' page is down for a few seconds; the roles that work now go on in their boxes."
		}
		command := []string{"systemctl", "restart", server.unit}
		switch {
		case server.user:
			command = []string{"systemctl", "--user", "restart", server.unit}
		case os.Geteuid() != 0:
			command = append([]string{"sudo"}, command...)
		}
		// sudo can't ask without a terminal, such as from the admin page's
		// Update hi: -n fails at once where it would ask, and the rest are
		// restarted all the same.
		if command[0] == "sudo" && !updateIsTerminal(stdin) {
			command = append([]string{"sudo", "-n"}, command[1:]...)
		}
		line := strings.Join(command, " ")
		if mode == "no" || (mode == "ask" && !updateIsTerminal(stdin)) {
			fmt.Fprintf(stdout, "%s still runs the old version. Restart it to run %s:\n  %s\n", server.unit, newVersion, line)
			continue
		}
		if mode == "ask" {
			fmt.Fprintf(stdout, "%s still runs the old version. Restart it now so it runs %s? %s [Y/n] ", server.unit, newVersion, down)
			answer, _ := readLine(stdin)
			if answer = strings.ToLower(strings.TrimSpace(answer)); answer != "" && answer != "y" && answer != "yes" {
				fmt.Fprintf(stdout, "Not restarted. When you are ready:\n  %s\n", line)
				continue
			}
		}
		if server.team != "" && !appWaitIdle(server.team, server.pid, stdout) {
			fmt.Fprintf(stdout, "App %s is still busy, so it isn't restarted. When it is done:\n  %s\n", server.team, line)
			continue
		}
		fmt.Fprintf(stdout, "$ %s\n", line)
		if err := updateRun(stdin, stdout, stderr, command[0], command[1:]...); err != nil {
			failed = append(failed, fmt.Sprintf("%s failed: %v", line, err))
			continue // one that fails doesn't keep the others on the old hi
		}
		check := []string{"is-active", "--quiet", server.unit}
		if server.user {
			check = append([]string{"--user"}, check...)
		}
		if err := updateRun(nil, io.Discard, io.Discard, "systemctl", check...); err != nil {
			logs := "journalctl -u " + server.unit
			if server.user {
				logs = "journalctl --user -u " + server.unit
			}
			failed = append(failed, fmt.Sprintf("%s did not come back up; check `%s`", server.unit, logs))
			continue
		}
		fmt.Fprintf(stdout, "%s runs %s.\n", server.unit, newVersion)
	}
	if len(failed) > 0 {
		return errors.New(strings.Join(failed, "\n"))
	}
	return nil
}
