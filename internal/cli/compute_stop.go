package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
)

// hi compute stop: one machine, or all of them.

func computeStopCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := newComputeFlags("stop", stderr)
	all := flags.Bool("all", false, "stop every instance")
	yes := flags.Bool("yes", false, "skip confirmation")
	positional, err := parseInterspersedFlags(flags, args)
	if err != nil {
		return err
	}
	if len(positional) > 1 || (*all && len(positional) == 1) {
		return usageError{"usage: hi compute stop [<name> | --all] [--yes]"}
	}
	if !*all && len(positional) == 0 {
		// Without a name, pick from what is running.
		if !isTerminal(stdin) {
			return stopNeedsName(stdout, stderr)
		}
		return pickAndStop(newMenuUI(stdin, stdout), stdout, stderr)
	}

	if !*all {
		provider, name, err := findInstance(positional[0])
		if err != nil {
			return err
		}
		return stopInstance(provider, name, stdout, stderr)
	}

	listed, err := listInstances(stdout, stderr)
	if err != nil {
		return err
	}
	if len(listed) == 0 {
		fmt.Fprintln(stdout, "No instances are running.")
		return nil
	}
	fmt.Fprintln(stdout, "This stops:")
	for _, item := range listed {
		fmt.Fprintf(stdout, "  %s/%s (%s)\n", item.provider, item.instance.name, item.instance.hardware)
	}
	if err := confirm(stdin, stdout, *yes, "Stop all of them?"); err != nil {
		return err
	}
	var failed []string
	for _, item := range listed {
		provider, _ := providerByName(item.provider)
		if err := stopInstance(provider, item.instance.name, stdout, stderr); err != nil {
			fmt.Fprintf(stderr, "hi: %v\n", err)
			failed = append(failed, item.instance.name)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("could not stop: %s", strings.Join(failed, ", "))
	}
	return nil
}

// stopNeedsName explains a bare stop without a terminal, listing the names.
func stopNeedsName(stdout, stderr io.Writer) error {
	listed, err := listInstances(stdout, stderr)
	if err != nil {
		return err
	}
	if len(listed) == 0 {
		fmt.Fprintln(stdout, "No instances are running.")
		return nil
	}
	names := make([]string, len(listed))
	for i, item := range listed {
		names[i] = item.provider + "/" + item.instance.name
	}
	return usageError{"name what to stop, or use --all: " + strings.Join(names, ", ")}
}

// pickAndStop lists what is running and stops the chosen instance, or all of
// them, after confirming.
func pickAndStop(ui menuUI, stdout, stderr io.Writer) error {
	var listed []listedInstance
	var err error
	ui.busy("Checking what is running…", func() { listed, err = listInstances(stdout, stderr) })
	if err != nil {
		return err
	}
	if len(listed) == 0 {
		fmt.Fprintln(stdout, "No instances are running.")
		return nil
	}
	labels := make([]string, 0, len(listed)+1)
	for _, item := range listed {
		labels = append(labels, fmt.Sprintf("%s/%s  %s  %s",
			item.provider, item.instance.name, item.instance.hardware, limitText(item)))
	}
	if len(listed) > 1 {
		labels = append(labels, fmt.Sprintf("Stop all %d of them", len(listed)))
	}
	choice, err := ui.choose("Which instance do you want to stop?", labels, false)
	if err != nil {
		return nil
	}
	chosen := listed
	question := fmt.Sprintf("Stop all %d instances?", len(listed))
	if choice < len(listed) {
		chosen = listed[choice : choice+1]
		question = fmt.Sprintf("Stop %s? It is released along with everything on its disk.", listed[choice].instance.name)
	}
	if yes, err := ui.confirm(question, "", false); err != nil || !yes {
		fmt.Fprintln(stdout, "Nothing was stopped.")
		return nil
	}
	var failed []string
	for _, item := range chosen {
		provider, err := providerByName(item.provider)
		if err == nil {
			err = stopInstance(provider, item.instance.name, stdout, stderr)
		}
		if err != nil {
			ui.failure(err)
			failed = append(failed, item.instance.name)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("could not stop: %s", strings.Join(failed, ", "))
	}
	return nil
}

func stopInstance(provider computeProvider, name string, stdout, stderr io.Writer) error {
	if err := provider.stop(name, stdout, stderr); err != nil {
		return fmt.Errorf("stop %s/%s: %w", provider.name(), name, err)
	}
	records, err := loadComputeRecords()
	if err != nil {
		return err
	}
	// The watcher, if that process is still it: after a restart of the
	// machine the number can be another program's.
	if record, ok := records[name]; ok && record.WatcherPID > 0 && record.WatcherPID != os.Getpid() && processRuns(record.WatcherPID, "compute", "__watch") {
		if process, err := os.FindProcess(record.WatcherPID); err == nil {
			_ = process.Signal(syscall.SIGTERM)
		}
	}
	return removeComputeRecord(name)
}
