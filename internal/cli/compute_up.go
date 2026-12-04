package cli

import (
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

// hi compute up: a plan, a price, and a machine that starts.

func computeUpCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := newComputeFlags("up", stderr)
	on := flags.String("on", "", "provider")
	gpu := flags.String("gpu", "", "hardware")
	name := flags.String("name", "", "instance name")
	maxLifetime := &lifetimeFlag{value: defaultInstanceMax}
	flags.Var(maxLifetime, "max", "maximum lifetime: hours (2), 30m, 2d, or none")
	highMem := flags.Bool("high-mem", false, "high-RAM machine")
	yes := flags.Bool("yes", false, "skip confirmation")
	dryRun := flags.Bool("dry-run", false, "show without starting")
	image := flags.String("image", "", "container image")
	namespace := flags.String("namespace", "", "account or organization to bill")
	reason := flags.String("reason", "", "why you need it (managed providers)")
	noWait := flags.Bool("no-wait", false, "return while approval is pending (managed providers)")
	var data repeatedFlag
	flags.Var(&data, "data", "your team's data the machine may read: <org>/<name>")
	if err := parseComputeFlags(flags, args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return usageError{"usage: hi compute up [--on P] [--gpu HW] [--name N] [--max D] [--image I] [--namespace NS] [--high-mem] [--data ORG/NAME] [--reason R] [--no-wait] [--yes] [--dry-run]"}
	}

	provider, err := resolveProvider(*on, *gpu)
	if err != nil {
		return err
	}
	if *noWait && !isManaged(provider) {
		return usageError{"--no-wait applies only to providers managed by a hi server"}
	}
	request := upRequest{highMem: *highMem, max: maxLifetime.value, image: *image, namespace: *namespace,
		reason: *reason, noWait: *noWait}
	if request.hardware, err = resolveHardware(provider, *gpu); err != nil {
		return err
	}
	if err := validateLifetime(provider, request.max); err != nil {
		return err
	}
	if request.name, err = chooseInstanceName(*name, request.hardware.name); err != nil {
		return err
	}
	if request.data, err = checkDataUp(provider, request, data); err != nil {
		return err
	}
	return startInstance(provider, request, *yes, *dryRun, stdin, stdout, stderr)
}

func startInstance(
	provider computeProvider,
	request upRequest,
	yes, dryRun bool,
	stdin io.Reader,
	stdout, stderr io.Writer,
) error {
	switch {
	case provider.name() == "colab" && (request.image != "" || request.namespace != ""):
		return usageError{"--image and --namespace do not apply to Colab"}
	case provider.name() != "colab" && request.highMem:
		return usageError{"--high-mem applies to Colab only; choose larger --gpu hardware instead"}
	case provider.name() != "hf" && request.namespace != "":
		return usageError{"--namespace applies to Hugging Face only"}
	}
	records, err := loadComputeRecords()
	if err != nil {
		return err
	}
	if _, exists := records[request.name]; exists {
		return fmt.Errorf("an instance named %q already exists; choose another --name", request.name)
	}

	var deadline time.Time
	if request.max != noLimit {
		deadline = computeNow().Add(request.max)
	}
	fmt.Fprintf(stdout, "Start %s/%s on %s (%s%s), %s.\n",
		provider.name(), request.name, request.hardware.name, request.hardware.rate,
		billedSuffix(provider, request.namespace), describeLifetime(request.max))

	if dryRun {
		fmt.Fprintf(stdout, "Would run: %s\n", strings.Join(provider.upCommand(request), " "))
		if len(request.data) > 0 {
			fmt.Fprintf(stdout, "Would give it a token to read %s through the server.\n", dataRefIDs(request.data))
		}
		return nil
	}
	if err := requireStatus(provider); err != nil {
		return err
	}
	if isCommunityHardware(request.hardware.name) {
		fmt.Fprintf(stdout, "\n%s\n\n", communityWarning)
	}
	if isManaged(provider) {
		if err := prepareManagedStart(&request, stdin, stdout); err != nil {
			return err
		}
	}
	if request.max == noLimit {
		if err := confirmNoLimit(provider, request.name, stdin, stdout, yes); err != nil {
			return err
		}
	} else if request.hardware.paid {
		if err := confirm(stdin, stdout, yes, "Start it?"); err != nil {
			return err
		}
	}

	// The data token comes first: a refusal costs nothing yet.
	var access apiRunAccess
	if len(request.data) > 0 {
		if access, err = requestDataUp(request); err != nil {
			return err
		}
	}
	// installData hands the machine its data token once it is up.
	installData := func() error {
		if len(request.data) == 0 {
			return nil
		}
		if err := installDataUp(provider, request, access, stdout); err != nil {
			return fmt.Errorf("%s is up, but hi could not give it your team's data: %w\nIt still bills; stop it with hi compute stop %s", request.name, err, request.name)
		}
		return nil
	}

	// Billing starts when the machine is created, not when it is ready.
	created := computeNow()
	if isManaged(provider) {
		// The server keeps the record and enforces the limit.
		if err := provider.create(request, stdout, stderr); err != nil {
			return err
		}
		if err := installData(); err != nil {
			return err
		}
		printNextSteps(request.name, stdout)
		return nil
	}

	// The record and its watcher before the machine: creating can wait
	// minutes for it to be ready (RunPod's SSH), and a wait that fails, or
	// Ctrl-C, still leaves a machine that bills until --max.
	record := computeRecord{
		Name:      request.name,
		Provider:  provider.name(),
		Hardware:  request.hardware.name,
		Created:   created,
		Deadline:  deadline,
		Namespace: computeBilledNamespace(provider, request),
		Starting:  true,
	}
	if err := saveComputeRecord(record); err != nil {
		return err
	}
	if provider.enforcesLifetime() || deadline.IsZero() {
		// The provider stops the instance itself, or there is no deadline.
	} else if pid, err := startComputeWatcher(request.name); err != nil {
		fmt.Fprintf(stderr, "hi: warning: could not start the lifetime watcher: %v\n", err)
		fmt.Fprintf(stderr, "hi: stop the instance yourself with `hi compute stop %s`\n", request.name)
	} else if pid > 0 {
		record.WatcherPID = pid
		if err := saveComputeRecord(record); err != nil {
			return err
		}
	}
	if err := provider.create(request, stdout, stderr); err != nil {
		// A provider that didn't answer may have made it all the same, and
		// its list can lag: only a clear refusal means nothing was made.
		var unsure computeUnsure
		if listed, ok := computeInstanceListed(provider, request.name); ok && !listed && !errors.As(err, &unsure) {
			removeComputeRecord(request.name) // nothing was made; its watcher ends with it
		} else if !deadline.IsZero() {
			fmt.Fprintf(stderr, "hi: %s may still be starting, or failed after it was made; hi stops it at %s, or stop it now with `hi compute stop %s`\n",
				request.name, deadline.Local().Format("15:04"), request.name)
		}
		return err
	}
	record.Starting = false
	if records, err := loadComputeRecords(); err == nil {
		if saved, ok := records[request.name]; ok {
			record.WatcherPID = saved.WatcherPID
		}
	}
	if err := saveComputeRecord(record); err != nil {
		return err
	}
	if err := installData(); err != nil {
		return err
	}

	printNextSteps(request.name, stdout)
	return nil
}

func printNextSteps(name string, stdout io.Writer) {
	fmt.Fprintf(stdout, "\n%s is up. Next:\n", name)
	fmt.Fprintf(stdout, "  hi compute ssh %s\n", name)
	fmt.Fprintf(stdout, "  hi compute tunnel %s 8000\n", name)
	fmt.Fprintf(stdout, "  hi compute stop %s\n", name)
}

// noLimit is the lifetime that means "run until stopped".
const noLimit time.Duration = 0

// parseLifetime reads a --max value: a number of hours ("2", "1.5"), a Go
// duration ("30m", "1h30m"), days ("2d"), or "none" for no limit.
func parseLifetime(value string) (time.Duration, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "none", "never", "unlimited", "no-limit":
		return noLimit, nil
	}
	invalid := fmt.Errorf("invalid lifetime %q; use hours such as 2 or 1.5, or 30m, 1h30m, 2d, or none", value)
	// At least a second, which doesn't round to 0, noLimit, and at most a
	// year; inf and nan aren't a time at all. A machine's --max is a minute
	// or more (validateLifetime).
	hours := func(count float64) (time.Duration, error) {
		if math.IsNaN(count) || math.IsInf(count, 0) || count*float64(time.Hour) < float64(time.Second) || count > 366*24 {
			return 0, invalid
		}
		return time.Duration(count * float64(time.Hour)).Round(time.Second), nil
	}
	if count, err := strconv.ParseFloat(value, 64); err == nil {
		return hours(count)
	}
	if days, ok := strings.CutSuffix(value, "d"); ok {
		count, err := strconv.ParseFloat(days, 64)
		if err != nil {
			return 0, invalid
		}
		return hours(count * 24)
	}
	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0, invalid
	}
	return hours(duration.Hours())
}

// lifetimeFlag is --max as a flag.Value.
type lifetimeFlag struct{ value time.Duration }

func (l *lifetimeFlag) String() string {
	if l == nil || l.value == noLimit {
		return "none"
	}
	return formatDuration(l.value)
}

func (l *lifetimeFlag) Set(value string) error {
	duration, err := parseLifetime(value)
	if err != nil {
		return err
	}
	l.value = duration
	return nil
}

func describeLifetime(lifetime time.Duration) string {
	if lifetime == noLimit {
		return "with no time limit"
	}
	return "stopping after " + formatDuration(lifetime) + " at " + computeNow().Add(lifetime).Format("15:04")
}

// confirmNoLimit makes sure an unlimited machine is intended; it keeps
// billing until someone stops it.
func confirmNoLimit(provider computeProvider, name string, stdin io.Reader, stdout io.Writer, yes bool) error {
	fmt.Fprintf(stdout, "\nWarning: %s has no time limit. It keeps running, and costing money, until you stop it\n", name)
	fmt.Fprintf(stdout, "with `hi compute stop %s`, even if you close this terminal or forget about it.\n", name)
	if limit := provider.maxLifetime(); limit > 0 {
		fmt.Fprintf(stdout, "(%s still ends it after %s.)\n", provider.name(), formatDuration(limit))
	}
	return confirm(stdin, stdout, yes, "Are you sure you want no time limit?")
}

func validateLifetime(provider computeProvider, lifetime time.Duration) error {
	if lifetime < 0 {
		return usageError{"--max must be greater than zero"}
	}
	if lifetime != noLimit && lifetime < time.Minute {
		return usageError{"--max is at least a minute, such as 30m or 2"}
	}
	if limit := provider.maxLifetime(); limit > 0 && lifetime > limit {
		return usageError{fmt.Sprintf("--max %s exceeds the %s limit of %s",
			formatDuration(lifetime), provider.name(), formatDuration(limit))}
	}
	return nil
}

func chooseInstanceName(name, hardware string) (string, error) {
	if name == "" {
		return computeNameFrom(hardware) + "-" + randomHex(2), nil
	}
	if !validInstanceName(name) {
		return "", usageError{fmt.Sprintf(
			"invalid name %q; use 1-32 lowercase letters, digits, or hyphens, starting with a letter", name)}
	}
	return name, nil
}

// computeNameFrom is the start of a name hi makes from the hardware's: up
// to the @ of its region or cloud (rtx-4090@community), in the letters,
// digits, and dashes a name takes, at most 27 of them so the suffix fits.
func computeNameFrom(hardware string) string {
	hardware, _, _ = strings.Cut(strings.ToLower(hardware), "@")
	var name strings.Builder
	for _, char := range hardware {
		switch {
		case char >= 'a' && char <= 'z' || char >= '0' && char <= '9':
			name.WriteRune(char)
		case name.Len() > 0 && !strings.HasSuffix(name.String(), "-"):
			name.WriteByte('-')
		}
	}
	text := strings.Trim(name.String(), "-")
	if len(text) > 27 {
		text = strings.TrimRight(text[:27], "-")
	}
	if text == "" || text[0] < 'a' || text[0] > 'z' {
		text = "gpu-" + text
	}
	return strings.TrimRight(text, "-")
}

func validInstanceName(name string) bool {
	if len(name) == 0 || len(name) > 32 || name[0] < 'a' || name[0] > 'z' || name[len(name)-1] == '-' {
		return false
	}
	for _, char := range name {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' {
			return false
		}
	}
	return true
}

// validLookupName also accepts provider IDs such as Hugging Face job IDs,
// which may start with a digit.
func validLookupName(name string) bool {
	if len(name) == 0 || len(name) > 64 {
		return false
	}
	for _, char := range name {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' {
			return false
		}
	}
	return true
}

func requireStatus(provider computeProvider) error {
	status := provider.check()
	if status.installed && status.signedIn {
		return nil
	}
	message := provider.name() + " is not ready"
	if len(status.hints) > 0 {
		message += "; " + strings.Join(status.hints, "; ")
	}
	return errors.New(message)
}
