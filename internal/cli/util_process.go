package cli

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"syscall"
)

// processRuns says the process with this number is alive and was started
// with these words among its arguments, in this order: hi's own process
// for an exposure (net expose) or a machine's watcher (compute __watch).
// A number alone says little: once its process ends, the system gives it
// to another, and a signal meant for hi's would stop that one. Where
// the system doesn't show a process's arguments, alive is all hi knows.
func processRuns(pid int, words ...string) bool {
	if pid <= 0 {
		return false
	}
	if pid == os.Getpid() {
		return true // this process itself
	}
	process, err := os.FindProcess(pid)
	if err != nil || process.Signal(syscall.Signal(0)) != nil {
		return false
	}
	return processHasWords(processArguments(pid), words)
}

// processArguments are a process's arguments, or nil where the system
// doesn't show them. A test has its own.
var processArguments = func(pid int) []string {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil || len(data) == 0 {
		return nil
	}
	var arguments []string
	for _, part := range bytes.Split(bytes.TrimRight(data, "\x00"), []byte{0}) {
		arguments = append(arguments, string(part))
	}
	return arguments
}

func processHasWords(arguments, words []string) bool {
	if arguments == nil {
		return true
	}
	for i := range arguments {
		if i+len(words) <= len(arguments) && slices.Equal(arguments[i:i+len(words)], words) {
			return true
		}
	}
	return false
}
