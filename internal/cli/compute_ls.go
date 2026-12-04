package cli

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
)

// hi compute ls and status: what runs, and what it costs.

type listedInstance struct {
	provider string
	instance computeInstance
	record   *computeRecord
}

func computeListCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) != 0 {
		return usageError{"usage: hi compute ls"}
	}
	listed, err := listInstances(stdout, stderr)
	if err != nil {
		return err
	}
	defer func() {
		for _, provider := range computeProviders {
			if account, err := provider.account(); err == nil && account != "" {
				fmt.Fprintf(stdout, "\n%s\n", account)
			}
		}
	}()
	if len(listed) == 0 {
		fmt.Fprintln(stdout, "No instances are running.")
		return nil
	}

	now := computeNow()
	table := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "NAME\tPROVIDER\tHARDWARE\tUP\tSTOPS IN")
	for _, item := range listed {
		up, stopsIn := "-", "-"
		name := item.instance.name
		switch {
		case item.record != nil:
			up = formatDuration(now.Sub(item.record.Created))
			stopsIn = stopsInText(item.record.Deadline, now)
		case item.instance.managed && !item.instance.created.IsZero():
			up = formatDuration(now.Sub(item.instance.created))
			stopsIn = stopsInText(item.instance.deadline, now)
		case !item.instance.managed:
			name += " (not started by hi)"
		}
		hardware := item.instance.hardware
		if item.instance.shape != "" && item.instance.shape != "Standard" {
			hardware += " " + item.instance.shape
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", name, item.provider, hardware, up, stopsIn)
	}
	table.Flush()
	return nil
}

func stopsInText(deadline, now time.Time) string {
	if deadline.IsZero() {
		return "no limit"
	}
	return formatDuration(deadline.Sub(now))
}

// listInstances reconciles provider listings with local records. It forgets
// records whose instance is gone and stops instances past their deadline.
func listInstances(stdout, stderr io.Writer) ([]listedInstance, error) {
	listed, _, err := listInstancesFrom(stdout, stderr)
	return listed, err
}

// listInstancesFrom is listInstances, and the providers it listed: one it
// couldn't ask says nothing about what is gone.
func listInstancesFrom(stdout, stderr io.Writer) ([]listedInstance, map[string]bool, error) {
	records, err := loadComputeRecords()
	if err != nil {
		return nil, nil, err
	}
	asked := map[string]bool{}
	now := computeNow()
	var listed []listedInstance
	for _, provider := range computeProviders {
		if status := provider.check(); !status.installed || !status.signedIn {
			continue
		}
		instances, err := provider.list()
		if err != nil {
			// One provider that can't list, such as a sign-in that expired,
			// doesn't hide the others; its records are kept as they are.
			fmt.Fprintf(stderr, "hi: list %s instances: %v; the other providers' are listed\n", provider.name(), err)
			continue
		}
		asked[provider.name()] = true
		seen := map[string]bool{}
		for _, instance := range instances {
			item := listedInstance{provider: provider.name(), instance: instance}
			if record, ok := records[instance.name]; ok && record.Provider == provider.name() {
				seen[instance.name] = true
				if !record.Deadline.IsZero() && !now.Before(record.Deadline) {
					fmt.Fprintf(stdout, "%s passed its maximum lifetime; stopping it.\n", instance.name)
					if err := stopInstance(provider, instance.name, stdout, stderr); err != nil {
						fmt.Fprintf(stderr, "hi: %v\n", err)
					} else {
						continue
					}
				}
				item.record = &record
			}
			listed = append(listed, item)
		}
		if isManaged(provider) {
			// The server lists its own; a record here is a machine this
			// device started itself before it joined, which its watcher
			// stops with the provider's own sign-in (computeDirectProvider).
			continue
		}
		for name, record := range records {
			if record.Provider == provider.name() && !seen[name] {
				if record.Starting && now.Sub(record.Created) < computeStartingFor {
					continue // still being made: not listed yet
				}
				if err := removeComputeRecord(name); err != nil {
					return nil, nil, err
				}
			}
		}
	}
	sort.Slice(listed, func(i, j int) bool { return listed[i].instance.name < listed[j].instance.name })
	return listed, asked, nil
}

func computeStatusCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) != 1 {
		return usageError{"usage: hi compute status <name>"}
	}
	name := instanceName(args[0])
	listed, err := listInstances(stdout, stderr)
	if err != nil {
		return err
	}
	for _, item := range listed {
		if item.instance.name == name {
			printInstanceStatus(item.provider, item.instance, item.record, stdout)
			return nil
		}
	}
	provider, _, err := findInstance(args[0])
	if err != nil {
		return err
	}
	if history, ok := provider.(historyProvider); ok {
		if instance, err := history.lookup(name); err == nil {
			printInstanceStatus(provider.name(), instance, nil, stdout)
			return nil
		}
	}
	return fmt.Errorf("no instance named %q", name)
}

func printInstanceStatus(provider string, instance computeInstance, record *computeRecord, stdout io.Writer) {
	now := computeNow()
	fmt.Fprintf(stdout, "Name:      %s\n", instance.name)
	fmt.Fprintf(stdout, "Provider:  %s\n", provider)
	fmt.Fprintf(stdout, "Hardware:  %s\n", instance.hardware)
	if instance.state != "" {
		fmt.Fprintf(stdout, "State:     %s\n", instance.state)
	}
	if instance.shape != "" {
		fmt.Fprintf(stdout, "Shape:     %s\n", instance.shape)
	}
	if instance.detail != "" {
		fmt.Fprintf(stdout, "Details:   %s\n", instance.detail)
	}
	created, deadline := instance.created, instance.deadline
	if record != nil {
		created, deadline = record.Created, record.Deadline
	}
	switch {
	case !created.IsZero():
		fmt.Fprintf(stdout, "Started:   %s (%s ago)\n",
			created.Local().Format("2006-01-02 15:04"), formatDuration(now.Sub(created)))
		if deadline.IsZero() {
			fmt.Fprintln(stdout, "Stops at:  never; no time limit")
		} else {
			fmt.Fprintf(stdout, "Stops at:  %s (in %s)\n",
				deadline.Local().Format("2006-01-02 15:04"), formatDuration(deadline.Sub(now)))
		}
	case !instance.managed:
		fmt.Fprintln(stdout, "Limits:    none; not started by hi")
	}
}

// instanceName accepts both `qwen` and `colab/qwen`.
func instanceName(argument string) string {
	if _, name, found := strings.Cut(argument, "/"); found {
		return name
	}
	return argument
}

// findInstance returns the provider running the named instance.
func findInstance(argument string) (computeProvider, string, error) {
	name := instanceName(argument)
	if !validLookupName(name) {
		return nil, "", usageError{fmt.Sprintf("invalid instance name %q", argument)}
	}
	if prefix, _, found := strings.Cut(argument, "/"); found {
		provider, err := providerByName(prefix)
		return provider, name, err
	}
	records, err := loadComputeRecords()
	if err != nil {
		return nil, "", err
	}
	if record, ok := records[name]; ok {
		// A record is a machine this device started itself, with its own
		// sign-in: after it joined a server, the server's provider of the
		// same name doesn't know the machine, and couldn't stop it.
		provider, err := computeDirectProvider(record.Provider)
		return provider, name, err
	}
	var listErrors []string
	for _, provider := range computeProviders {
		if status := provider.check(); !status.installed || !status.signedIn {
			continue
		}
		instances, err := provider.list()
		if err != nil {
			listErrors = append(listErrors, fmt.Sprintf("%s: %v", provider.name(), err))
			continue
		}
		for _, instance := range instances {
			if instance.name == name {
				return provider, name, nil
			}
		}
	}
	for _, provider := range computeProviders {
		history, ok := provider.(historyProvider)
		if !ok {
			continue
		}
		if status := provider.check(); !status.installed || !status.signedIn {
			continue
		}
		if _, err := history.lookup(name); err == nil {
			return provider, name, nil
		}
	}
	if len(listErrors) > 0 {
		return nil, "", fmt.Errorf("no instance named %q among the providers that answered (%s); name its provider, such as shadeform/%s",
			name, strings.Join(listErrors, "; "), name)
	}
	return nil, "", fmt.Errorf("no instance named %q; see `hi compute ls`", name)
}
