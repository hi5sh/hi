package cli

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// The watcher that stops a machine at its --max.

func spawnComputeWatcher(name string) (int, error) {
	executable, err := os.Executable()
	if err != nil {
		return 0, err
	}
	directory, err := computeStateDirectory()
	if err != nil {
		return 0, err
	}
	logFile, err := os.OpenFile(filepath.Join(directory, name+".watch.log"),
		os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return 0, err
	}
	defer logFile.Close()

	command := exec.Command(executable, "compute", "__watch", name)
	command.Stdout = logFile
	command.Stderr = logFile
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := command.Start(); err != nil {
		return 0, err
	}
	pid := command.Process.Pid
	return pid, command.Process.Release()
}

// reviveComputeWatchers starts a watcher again for each machine with a
// deadline whose watcher is gone: the machine restarted, or the process
// was killed. Each hi compute command does it, so a machine past its
// --max is stopped by the next one, whichever it is, not only by hi
// compute ls. (Nothing runs it when no hi compute command is typed
// after a restart: the provider's own limit, where it has one, and the
// watchdog on the machine are what stop it then.)
func reviveComputeWatchers() {
	records, err := loadComputeRecords()
	if err != nil {
		return
	}
	for name, record := range records {
		// No watcher was started for it: its provider stops it itself.
		if record.Deadline.IsZero() || record.WatcherPID == 0 || record.WatcherPID == os.Getpid() {
			continue
		}
		if processRuns(record.WatcherPID, "compute", "__watch", name) {
			continue
		}
		pid, err := startComputeWatcher(name)
		if err != nil || pid == 0 {
			continue
		}
		record.WatcherPID = pid
		saveComputeRecord(record)
	}
}

// watchComputeInstance stops an instance at its deadline. It compares wall
// clock time on every tick so a suspended laptop still stops it on resume.
//
// A stop that fails, such as on a resume before the network is back, is
// tried again on the next tick: the watcher ends only once the machine
// is stopped, or its provider lists it no more.
func watchComputeInstance(name string, stdout, stderr io.Writer) error {
	for {
		records, err := loadComputeRecords()
		if err != nil {
			fmt.Fprintf(stderr, "%s: %v; trying again\n", computeNow().Format(time.RFC3339), err)
			time.Sleep(watchInterval)
			continue
		}
		record, ok := records[name]
		if !ok || record.Deadline.IsZero() {
			return nil
		}
		if !computeNow().Before(record.Deadline) {
			provider, err := computeDirectProvider(record.Provider)
			if err != nil {
				return err
			}
			fmt.Fprintf(stdout, "%s: %s reached its maximum lifetime; stopping it\n",
				computeNow().Format(time.RFC3339), name)
			err = stopInstance(provider, name, stdout, stderr)
			if err == nil {
				return nil
			}
			if listed, ok := computeInstanceListed(provider, name); ok && !listed {
				fmt.Fprintf(stdout, "%s: %s isn't there any more\n", computeNow().Format(time.RFC3339), name)
				return removeComputeRecord(name)
			}
			fmt.Fprintf(stderr, "%s: %v; trying again\n", computeNow().Format(time.RFC3339), err)
		}
		time.Sleep(watchInterval)
	}
}

// computeInstanceListed says whether a provider lists an instance; ok is
// false when it couldn't list.
func computeInstanceListed(provider computeProvider, name string) (listed, ok bool) {
	instances, err := provider.list()
	if err != nil {
		return false, false
	}
	for _, instance := range instances {
		if instance.name == name {
			return true, true
		}
	}
	return false, true
}

// computeDirectProviders are the providers before an org server took any
// over (withManagedProviders): a record is always a machine this device
// started itself, and stops with its own sign-in.
var computeDirectProviders []computeProvider

func computeDirectProvider(name string) (computeProvider, error) {
	for _, provider := range computeDirectProviders {
		if provider.name() == strings.ToLower(name) {
			return provider, nil
		}
	}
	return providerByName(name)
}
