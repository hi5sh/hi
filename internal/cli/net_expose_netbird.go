package cli

import (
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

// netbird expose, shared with hi server expose.

var exposeNameLine = regexp.MustCompile(`Name:\s*(\S+)`)

// startNetbirdExpose runs `netbird expose` and returns once it prints the
// URL. The process keeps the service until it is stopped.
func startNetbirdExpose(args []string, timeout time.Duration) (cmd *exec.Cmd, url, name string, err error) {
	return startNetbirdExposeWith(exposeCommand, args, timeout)
}

// startNetbirdExposeWith runs netbird expose through command: NetBird's
// CLI, or podman exec in a peer's container.
func startNetbirdExposeWith(command string, args []string, timeout time.Duration) (cmd *exec.Cmd, url, name string, err error) {
	cmd = exec.Command(command, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, "", "", err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return nil, "", "", fmt.Errorf("netbird expose: %w; is NetBird installed (hi install netbird)?", err)
	}
	type found struct{ url, name string }
	result := make(chan found, 1)
	var mu sync.Mutex
	var output strings.Builder
	go func() {
		buffer := make([]byte, 4096)
		var seen found
		var text strings.Builder
		sent := false
		for {
			n, readErr := stdout.Read(buffer)
			if n > 0 && !sent {
				text.Write(buffer[:n])
				mu.Lock()
				output.Write(buffer[:n])
				mu.Unlock()
				if match := exposeNameLine.FindStringSubmatch(text.String()); match != nil {
					seen.name = match[1]
				}
				if match := exposeURLLine.FindStringSubmatch(text.String()); match != nil {
					seen.url = match[1]
					result <- seen
					sent = true
				}
			}
			if readErr != nil {
				if !sent {
					close(result)
				}
				return
			}
		}
	}()
	select {
	case got, ok := <-result:
		if !ok {
			cmd.Wait()
			mu.Lock()
			text := strings.TrimSpace(output.String())
			mu.Unlock()
			if strings.Contains(text, "not enabled") {
				text += "; a NetBird admin turns on Peer Expose in Settings > Clients"
			}
			return nil, "", "", fmt.Errorf("netbird expose: %s", text)
		}
		return cmd, got.url, got.name, nil
	case <-time.After(timeout):
		cmd.Process.Kill()
		cmd.Wait()
		return nil, "", "", errors.New("netbird expose gave no address in time")
	}
}
