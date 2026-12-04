package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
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

// processIsHi says the process with this number is alive and is hi: a
// review's, a brainstorm's or a best-of's own process, which hi starts
// in more than one way. After a restart of the machine a number that is
// another program's made a run that had ended look alive: it could not
// be removed or started again.
func processIsHi(pid int) bool {
	if pid <= 0 {
		return false
	}
	if pid == os.Getpid() {
		return true
	}
	process, err := os.FindProcess(pid)
	if err != nil || process.Signal(syscall.Signal(0)) != nil {
		return false
	}
	arguments := processArguments(pid)
	if arguments == nil {
		return true
	}
	self, err := os.Executable()
	return err != nil || filepath.Base(arguments[0]) == filepath.Base(self)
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
