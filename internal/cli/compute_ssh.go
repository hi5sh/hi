package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// hi compute ssh, tunnel and proxy: a way into a machine.

func computeSSHCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return usageError{"usage: hi compute ssh <name> [-- command...]"}
	}
	remote := args[1:]
	if len(remote) > 0 {
		if remote[0] != "--" {
			return usageError{"usage: hi compute ssh <name> [-- command...]"}
		}
		remote = remote[1:]
	}
	provider, name, err := findInstance(args[0])
	if err != nil {
		return err
	}
	target, err := reach(provider, name, stderr)
	if err != nil {
		return err
	}
	defer reportActivity(provider, name, "ssh")()
	sshArgs := append([]string{}, target.options...)
	if len(remote) == 0 {
		sshArgs = append(sshArgs, "-t")
	}
	sshArgs = append(sshArgs, target.destination)
	sshArgs = append(sshArgs, remote...)
	return withSSHHint(target, runSSH(sshArgs, stdin, stdout, stderr))
}

func computeTunnelCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) != 2 {
		return usageError{"usage: hi compute tunnel <name> <port>[:<local-port>]"}
	}
	remotePort, localPort, err := parsePortPair(args[1])
	if err != nil {
		return err
	}
	provider, name, err := findInstance(args[0])
	if err != nil {
		return err
	}
	if reason, reserved := provider.reservedPorts()[remotePort]; reserved {
		return fmt.Errorf("port %d on %s is %s; serve on another port such as 8000", remotePort, provider.name(), reason)
	}
	target, err := reach(provider, name, stderr)
	if err != nil {
		return err
	}
	defer reportActivity(provider, name, "tunnel")()
	sshArgs := append([]string{"-N", "-o", "ExitOnForwardFailure=yes"}, target.options...)
	sshArgs = append(sshArgs,
		"-L", fmt.Sprintf("127.0.0.1:%d:127.0.0.1:%d", localPort, remotePort),
		target.destination)

	fmt.Fprintf(stdout, "Forwarding http://127.0.0.1:%d to %s port %d. Press Ctrl+C to close.\n",
		localPort, name, remotePort)

	// Catch Ctrl+C here so ssh ends but hi can still offer to stop the instance.
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	tunnelErr := runTunnel(provider, name, sshArgs, stdin, stdout, stderr)
	signal.Stop(interrupts)
	fmt.Fprintln(stdout)

	// A tunnel also ends when its instance is stopped, from another terminal
	// or by the lifetime watcher; that is not an error.
	if running, err := instanceRunning(provider, name); err == nil && !running {
		fmt.Fprintf(stdout, "Tunnel closed: %s is no longer running.\n", name)
		return nil
	}

	if isTerminal(stdin) {
		if confirm(stdin, stdout, false, fmt.Sprintf("Stop %s now?", name)) == nil {
			return stopInstance(provider, name, stdout, stderr)
		}
		fmt.Fprintf(stdout, "%s is still running. Reconnect with: hi compute tunnel %s %s\n", name, name, args[1])
		return nil
	}
	var exitErr *exec.ExitError
	if errors.As(tunnelErr, &exitErr) && len(interrupts) > 0 {
		return nil
	}
	return withSSHHint(target, tunnelErr)
}

func instanceRunning(provider computeProvider, name string) (bool, error) {
	instances, err := provider.list()
	if err != nil {
		return false, err
	}
	for _, instance := range instances {
		if instance.name == name {
			return true, nil
		}
	}
	return false, nil
}

func parsePortPair(value string) (int, int, error) {
	remoteText, localText, hasLocal := strings.Cut(value, ":")
	remote, err := parsePort(remoteText)
	if err != nil {
		return 0, 0, err
	}
	local := remote
	if hasLocal {
		if local, err = parsePort(localText); err != nil {
			return 0, 0, err
		}
	}
	return remote, local, nil
}

func parsePort(value string) (int, error) {
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		return 0, usageError{fmt.Sprintf("invalid port %q", value)}
	}
	return port, nil
}

func computeProxyCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) != 1 {
		return usageError{"usage: hi compute proxy <name>"}
	}
	provider, name, err := findInstance(args[0])
	if err != nil {
		return err
	}
	target, err := provider.ssh(name)
	if err != nil {
		return err
	}
	for i := 0; i+1 < len(target.options); i++ {
		if value, ok := strings.CutPrefix(target.options[i+1], "ProxyCommand="); ok {
			return runInteractive(stdin, stdout, stderr, "sh", "-c", value)
		}
	}
	return fmt.Errorf("%s instances are reached directly; no proxy is needed", provider.name())
}

// tunnelCheckEvery is shortened in tests.
var tunnelCheckEvery = 30 * time.Second

// runTunnel runs ssh and ends it when the instance stops. Some gateways,
// such as Hugging Face's, keep answering keep-alives after the job is gone,
// so ssh alone would never notice.
func runTunnel(provider computeProvider, name string, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		return errors.New("ssh is not installed; install openssh-client")
	}
	command := exec.Command(ssh, args...)
	command.Stdin = stdin
	command.Stdout = stdout
	command.Stderr = stderr
	if err := command.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	ticker := time.NewTicker(tunnelCheckEvery)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			return err
		case <-ticker.C:
			if running, err := instanceRunning(provider, name); err == nil && !running {
				_ = command.Process.Signal(syscall.SIGTERM)
				<-done
				return nil
			}
		}
	}
}

func runSSH(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		return errors.New("ssh is not installed; install openssh-client")
	}
	return runInteractive(stdin, stdout, stderr, ssh, args...)
}
