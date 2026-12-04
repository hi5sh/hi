package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"golang.org/x/term"
)

const (
	defaultInstanceMax = 4 * time.Hour
	defaultRunMax      = time.Hour
)

// watchInterval is how often the lifetime watcher looks; tests shorten it.
var watchInterval = 30 * time.Second

// computeProvider is the provider-specific part of `hi compute`. Everything
// else (limits, state, confirmation, SSH, tunnels) is shared.
type computeProvider interface {
	name() string
	check() providerStatus
	hardware() ([]computeHardware, error)
	// maxLifetime is the provider's own limit, or zero for none.
	maxLifetime() time.Duration
	// enforcesLifetime reports whether the provider stops instances at --max
	// itself; otherwise hi runs a local watcher.
	enforcesLifetime() bool
	reservedPorts() map[int]string
	account() (string, error)
	validateRun(request runRequest) error
	create(request upRequest, stdout, stderr io.Writer) error
	list() ([]computeInstance, error)
	stop(name string, stdout, stderr io.Writer) error
	ssh(name string) (sshTarget, error)
	runJob(request runRequest, stdin io.Reader, stdout, stderr io.Writer) (int, error)
	logs(name string, follow bool, lines int, stdin io.Reader, stdout, stderr io.Writer) error
	wait(name string, stdout, stderr io.Writer) (int, error)
	upCommand(request upRequest) []string
	runCommand(request runRequest) []string
}

type providerStatus struct {
	installed bool
	signedIn  bool
	hints     []string
}

type computeHardware struct {
	name   string
	kind   string
	memory string
	rate   string
	paid   bool
	// note is extra information such as "none free right now".
	note string
}

type computeInstance struct {
	name     string
	hardware string
	shape    string
	detail   string
	state    string
	// managed, created, and deadline come from the provider when it records
	// them itself, such as Hugging Face job labels and timeouts.
	managed  bool
	created  time.Time
	deadline time.Time
}

// historyProvider can also find instances that have finished, for logs,
// wait, and status after the fact.
type historyProvider interface {
	lookup(name string) (computeInstance, error)
}

type upRequest struct {
	name      string
	hardware  computeHardware
	highMem   bool
	max       time.Duration
	image     string
	namespace string
	// serve, when set, makes the instance run this model server itself.
	serve *serveRecipe
	// reason, noWait, and publicKey are for managed providers: the reason
	// approvers see, returning while approval is pending, and the SSH key
	// the instance should accept.
	reason    string
	noWait    bool
	publicKey string
	// brokered means an org server starts this for a connected device; the
	// server has no SSH access to the instance.
	brokered bool
	// data are the team's repositories the machine may read through the
	// org server (--data).
	data []dataRunRef
}

// runRequest is either a Python script (script, args) or a container image
// with a command (image, command).
type runRequest struct {
	name      string
	hardware  computeHardware
	highMem   bool
	max       time.Duration
	env       []string
	secrets   []string
	detach    bool
	namespace string
	script    string
	args      []string
	image     string
	command   []string
}

type sshTarget struct {
	options     []string
	destination string
	// hint explains the most likely cause when ssh fails, such as a key
	// that is not registered with the provider.
	hint string
	// warning is shown before every connection, such as the Community
	// Cloud warning about secrets.
	warning string
}

// reach finds how to SSH to an instance and shows its warning, if any.
func reach(provider computeProvider, name string, stderr io.Writer) (sshTarget, error) {
	target, err := provider.ssh(name)
	if err == nil && target.warning != "" {
		fmt.Fprintf(stderr, "%s\n\n", target.warning)
	}
	return target, err
}

func withSSHHint(target sshTarget, err error) error {
	if err != nil && target.hint != "" {
		return fmt.Errorf("%w\n%s", err, target.hint)
	}
	return err
}

// computeRecord is what hi remembers locally about instances it started.
type computeRecord struct {
	Name       string    `json:"name"`
	Provider   string    `json:"provider"`
	Hardware   string    `json:"hardware"`
	Created    time.Time `json:"created"`
	Deadline   time.Time `json:"deadline"`
	WatcherPID int       `json:"watcher_pid,omitempty"`
	Namespace  string    `json:"namespace,omitempty"`
	// Starting is set while the provider creates the machine: the record
	// and its watcher come first, so a wait that fails, or Ctrl-C, never
	// leaves a paid machine without its --max.
	Starting bool `json:"starting,omitempty"`
}

// computeStartingFor is how long a record still starting is kept while
// its provider doesn't list the machine yet.
const computeStartingFor = time.Hour

var (
	computeProviders = []computeProvider{colabProvider{}, newHFProvider(), newRunpodProvider(), newShadeformProvider()}
	computeNow       = time.Now
	// startComputeWatcher is replaced in tests so no background process starts.
	startComputeWatcher = spawnComputeWatcher
)

func runCompute(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	restore, err := withManagedProviders()
	if err != nil {
		return exitCode(err, stderr)
	}
	defer restore()
	if len(args) == 0 {
		if !isTerminal(stdin) {
			printComputeUsage(stdout)
			return 0
		}
		return exitCode(computeMenu(stdin, stdout, stderr), stderr)
	}

	command, rest := args[0], args[1:]
	if !strings.HasPrefix(command, "__") {
		reviveComputeWatchers()
	}
	// hi compute <command> --help: some commands read a machine's name
	// before any flag, and asked every provider for one called --help. An
	// instance's name starts with a letter, and what follows -- (a run's own
	// arguments) is never looked at here.
	if len(rest) > 0 && (rest[0] == "-h" || rest[0] == "--help") && !strings.HasPrefix(command, "__") {
		printComputeUsage(stdout)
		return 0
	}
	if command == "help" || command == "-h" || command == "--help" {
		printComputeUsage(stdout)
		return 0
	}
	if code, ok := runSubcommand(computeCommands(), command, rest, stdin, stdout, stderr); ok {
		return code
	}
	fmt.Fprintf(stderr, "hi: unknown compute command %q\n\n", command)
	printComputeUsage(stderr)
	return 2
}

// coded is for a command that gives its own exit status when it has no
// error (a run's, a wait's).
func coded(do func(commandCall) (int, error)) func(commandCall) int {
	return func(c commandCall) int {
		code, err := do(c)
		if err != nil {
			return exitCode(err, c.stderr)
		}
		return code
	}
}

func computeCommands() []subcommand {
	return []subcommand{
		{names: []string{"providers"}, run: func(c commandCall) error { return computeProvidersCommand(c.stdout) }},
		{names: []string{"hardware"}, run: func(c commandCall) error { return computeHardwareCommand(c.rest, c.stdout, c.stderr) }},
		{names: []string{"up"}, run: func(c commandCall) error { return computeUpCommand(c.rest, c.stdin, c.stdout, c.stderr) }},
		{names: []string{"ls"}, run: func(c commandCall) error { return computeListCommand(c.rest, c.stdin, c.stdout, c.stderr) }},
		{names: []string{"status"}, run: func(c commandCall) error { return computeStatusCommand(c.rest, c.stdout, c.stderr) }},
		{names: []string{"ssh"}, run: func(c commandCall) error { return computeSSHCommand(c.rest, c.stdin, c.stdout, c.stderr) }},
		{names: []string{"tunnel"}, run: func(c commandCall) error { return computeTunnelCommand(c.rest, c.stdin, c.stdout, c.stderr) }},
		{names: []string{"stop"}, run: func(c commandCall) error { return computeStopCommand(c.rest, c.stdin, c.stdout, c.stderr) }},
		{names: []string{"run"}, status: coded(func(c commandCall) (int, error) { return computeRunCommand(c.rest, c.stdin, c.stdout, c.stderr) })},
		{names: []string{"serve"}, run: func(c commandCall) error { return computeServeCommand(c.rest, c.stdin, c.stdout, c.stderr) }},
		{names: []string{"logs"}, run: func(c commandCall) error { return computeLogsCommand(c.rest, c.stdin, c.stdout, c.stderr) }},
		{names: []string{"__serve-ls"}, hidden: true, run: func(c commandCall) error { return serveListCommand(c.rest, c.stdout, c.stderr) }},
		{names: []string{"billing"}, run: func(c commandCall) error { return computeBillingCommand(c.rest, c.stdout, c.stderr) }},
		{names: []string{"requests"}, run: func(c commandCall) error { return computeRequestsCommand(c.rest, c.stdout, c.stderr) }},
		{names: []string{"extend"}, run: func(c commandCall) error { return computeExtendCommand(c.rest, c.stdin, c.stdout, c.stderr) }},
		{names: []string{"live"}, run: func(c commandCall) error { return computeLiveCommand(c.rest, c.stdin, c.stdout, c.stderr) }},
		{names: []string{"wait"}, status: coded(func(c commandCall) (int, error) { return computeWaitCommand(c.rest, c.stdout, c.stderr) })},
		{names: []string{"proxy"}, run: func(c commandCall) error { return computeProxyCommand(c.rest, c.stdin, c.stdout, c.stderr) }},
		{names: []string{"__watch"}, hidden: true, status: func(c commandCall) int {
			if len(c.rest) != 1 {
				return 2
			}
			return exitCode(watchComputeInstance(c.rest[0], c.stdout, c.stderr), c.stderr)
		}},
	}
}

// noCapacityError means the provider has none of the chosen hardware free.
type noCapacityError struct{ error }

func (e noCapacityError) Unwrap() error { return e.error }

type usageError struct{ message string }

func (e usageError) Error() string { return e.message }

// helpRequested is --help on a command that shares compute's flag parsing:
// it says where the help is, and a command with its own usage, such as hi
// init, finds flag.ErrHelp in it and prints that instead.
type helpRequested struct{ usageError }

func (helpRequested) Unwrap() error { return flag.ErrHelp }

func exitCode(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	fmt.Fprintf(stderr, "hi: %v\n", err)
	var usage usageError
	if errors.As(err, &usage) || errors.Is(err, flag.ErrHelp) {
		return 2
	}
	var status exitStatusError
	if errors.As(err, &status) {
		return status.code
	}
	return 1
}

func printComputeUsage(w io.Writer) {
	fmt.Fprintln(w, `hi compute runs work on rented remote machines.

Usage:
  hi compute                          Guided menu (in a terminal)
  hi compute providers                Show configured providers
  hi compute hardware [--on P]        List hardware and prices; --community: RunPod Community Cloud
  hi compute up [options]             Start an instance
  hi compute ls                       List instances
  hi compute status <name>            Show one instance
  hi compute ssh <name> [-- cmd...]   Open a shell or run one command
  hi compute tunnel <name> <port>[:<local>]
                                      Forward a remote port to localhost
  hi compute logs <name> [--follow]   Show setup and server logs
  hi compute stop [<name> | --all]    Stop instances; without a name, pick from a list
  hi compute serve <recipe | owner/repo-GGUF --quant Q> [options]
                                      Serve a model with llama.cpp and tunnel
                                      its OpenAI-compatible API here (hi serve llm)
  hi compute run [options] <script.py> [-- args...]
  hi compute run [options] <image> -- <command...>
                                      Run to completion, streaming logs
  hi compute wait <name>...           Wait for detached runs to finish
  hi compute billing [ACCOUNT]        Show or choose who pays (Hugging Face); --clear: automatic again
  hi compute requests [<id> [--wait [--timeout 10m]]] [--json]
                                      Your requests to the server (when connected)
  hi compute extend <name> <duration> Ask the server for more time
  hi compute live [--once]            Live view of your managed machines and budget
  hi compute proxy <name>             The SSH transport, for ssh's ProxyCommand (Colab)

Options for up and run:
  --on <provider>    colab, hf, runpod, or shadeform (default: inferred from --gpu, or
                     $HI_COMPUTE_PROVIDER, or the only signed-in provider)
  --gpu <hardware>   Hardware name from hi compute hardware (default: CPU; on Shadeform,
                     the cheapest free GPU)
  --name <name>      Instance name (default: generated)
  --max <duration>   Stop after this long, e.g. 30m or 4h
  --high-mem         Request a high-RAM machine (Colab)
  --env KEY=VALUE    Environment variable for run; repeatable
  --secret KEY       Pass $KEY as an encrypted secret (Hugging Face)
  --data ORG/NAME[/PATTERN]
                     run: download your team's data into data/NAME before the script
                     starts, through the server (hi data). up (RunPod, Shadeform):
                     the machine's shells get HF_ENDPOINT and HF_TOKEN to read
                     ORG/NAME through the server until --max
  --detach           run: return after starting (Hugging Face)
  --image <image>    up: container image (Hugging Face, RunPod); run takes it as its argument
  --namespace <ns>   Account to bill this once (Hugging Face; see billing)
  --yes              Skip the cost confirmation
  --dry-run          Show what would happen without starting anything
  --reason <text>    up, serve: why you need it; approvers see it (managed providers)
  --no-wait          up: return while approval is pending, exit status 3

Connected to a hi server (hi server join), the providers it manages go through
it and need an approval; a denied request exits with status 4. Colab and
providers it doesn't manage use your own keys as before.

Options for serve (plus --on, --gpu, --name, --max, --yes, --dry-run):
  --quant <quant>    GGUF quant, e.g. Q4_K_M (recipes have a default)
  --ctx <tokens>     Context length
  --port <port>      Local port for the API (default 8080)
  --args "<args>"    Extra llama-server arguments

Providers: colab, hf, runpod, shadeform (h100 picks the cheapest free H100;
           h100@lambdalabs picks a cloud)
Recipes:   qwen3.8-flash-next (Colab G4, Hugging Face rtx-pro-6000)`)
}

// ---------------------------------------------------------------------------
// providers and hardware

func computeProvidersCommand(stdout io.Writer) error {
	for _, provider := range computeProviders {
		status := provider.check()
		state := "ready"
		switch {
		case !status.installed:
			state = "not installed"
		case !status.signedIn:
			state = "not signed in"
		}
		if isManaged(provider) && state == "ready" {
			state = "managed by " + provider.(*managedProvider).url
		} else if isManaged(provider) {
			state = "managed, but " + state
		}
		fmt.Fprintf(stdout, "%-8s %s\n", provider.name(), state)
		for _, hint := range status.hints {
			fmt.Fprintf(stdout, "         %s\n", hint)
		}
	}
	return nil
}

func computeHardwareCommand(args []string, stdout, stderr io.Writer) error {
	flags := newComputeFlags("hardware", stderr)
	on := flags.String("on", "", "provider")
	community := flags.Bool("community", false, "RunPod Community Cloud")
	if err := parseComputeFlags(flags, args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return usageError{"usage: hi compute hardware [--on <provider>] [--community]"}
	}
	if *community {
		return communityHardwareCommand(*on, stdout)
	}
	providers := computeProviders
	if *on != "" {
		provider, err := providerByName(*on)
		if err != nil {
			return err
		}
		providers = []computeProvider{provider}
	}
	for _, provider := range providers {
		table := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		options, err := provider.hardware()
		if err != nil {
			fmt.Fprintf(stderr, "hi: %s hardware: %v\n", provider.name(), err)
			continue
		}
		notes := false
		for _, hardware := range options {
			notes = notes || hardware.note != ""
		}
		header := "PROVIDER\tHARDWARE\tKIND\tMEMORY\tRATE"
		if notes {
			header += "\tNOW"
		}
		fmt.Fprintln(table, header)
		for _, hardware := range options {
			row := fmt.Sprintf("%s\t%s\t%s\t%s\t%s",
				provider.name(), hardware.name, hardware.kind, hardware.memory, hardware.rate)
			if notes {
				row += "\t" + hardware.note
			}
			fmt.Fprintln(table, row)
		}
		table.Flush()
		if account, err := provider.account(); err == nil && account != "" {
			fmt.Fprintf(stdout, "\n%s\n", account)
		}
	}
	return nil
}

// communityHardwareCommand lists RunPod Community Cloud GPUs, with the
// warning about secrets.
func communityHardwareCommand(on string, stdout io.Writer) error {
	if on != "" && on != "runpod" {
		return usageError{"--community applies to RunPod only"}
	}
	provider, err := providerByName("runpod")
	if err != nil {
		return err
	}
	lister, ok := provider.(interface {
		communityHardware() ([]computeHardware, error)
	})
	if !ok {
		return usageError{"--community is not available for the managed RunPod yet"}
	}
	options, err := lister.communityHardware()
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s\n\n", communityWarning)
	table := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "PROVIDER\tHARDWARE\tKIND\tMEMORY\tRATE\tNOW")
	for _, hardware := range options {
		fmt.Fprintf(table, "runpod\t%s\t%s\t%s\t%s\t%s\n", hardware.name, hardware.kind, hardware.memory, hardware.rate, hardware.note)
	}
	return table.Flush()
}

func providerByName(name string) (computeProvider, error) {
	for _, provider := range computeProviders {
		if provider.name() == strings.ToLower(name) {
			return provider, nil
		}
	}
	return nil, usageError{fmt.Sprintf("unknown provider %q; available: %s", name, providerNames())}
}

func providerNames() string {
	names := make([]string, 0, len(computeProviders))
	for _, provider := range computeProviders {
		names = append(names, provider.name())
	}
	return strings.Join(names, ", ")
}

// resolveProvider picks --on, then $HI_COMPUTE_PROVIDER, then the only ready
// provider that offers the requested hardware.
func resolveProvider(on, hardware string) (computeProvider, error) {
	if on == "" {
		on = os.Getenv("HI_COMPUTE_PROVIDER")
	}
	if on != "" {
		return providerByName(on)
	}
	var ready []computeProvider
	for _, provider := range computeProviders {
		if status := provider.check(); status.installed && status.signedIn {
			ready = append(ready, provider)
		}
	}
	if len(ready) > 1 && hardware != "" {
		var offering []computeProvider
		for _, provider := range ready {
			if _, err := resolveHardware(provider, hardware); err == nil {
				offering = append(offering, provider)
			}
		}
		if len(offering) == 1 {
			return offering[0], nil
		}
	}
	switch len(ready) {
	case 1:
		return ready[0], nil
	case 0:
		return nil, usageError{"no provider is ready; run `hi compute providers`"}
	default:
		return nil, usageError{fmt.Sprintf(
			"several providers are ready (%s); choose one with --on or set HI_COMPUTE_PROVIDER", providerNames())}
	}
}

// resolveHardware finds a hardware name; without one it picks the provider's
// first, cheapest CPU option.
func resolveHardware(provider computeProvider, name string) (computeHardware, error) {
	options, err := provider.hardware()
	if err != nil {
		return computeHardware{}, err
	}
	if name == "" && len(options) > 0 {
		return options[0], nil
	}
	var names []string
	for _, hardware := range options {
		if strings.EqualFold(hardware.name, name) {
			return hardware, nil
		}
		names = append(names, hardware.name)
	}
	if lookup, ok := provider.(interface {
		lookupHardware(string) (computeHardware, error)
	}); ok {
		if hardware, err := lookup.lookupHardware(name); err == nil {
			return hardware, nil
		}
	}
	return computeHardware{}, usageError{fmt.Sprintf(
		"unknown %s hardware %q; choose one of: %s", provider.name(), name, strings.Join(names, ", "))}
}

// ---------------------------------------------------------------------------
// helpers

func newComputeFlags(name string, stderr io.Writer) *flag.FlagSet {
	flags := flag.NewFlagSet("hi compute "+name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return flags
}

// parseInterspersedFlags accepts flags before and after positional
// arguments, as in `hi compute logs qwen -n 100`.
func parseInterspersedFlags(flags *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := parseComputeFlags(flags, args); err != nil {
			return nil, err
		}
		args = flags.Args()
		if len(args) == 0 {
			return positional, nil
		}
		if args[0] == "--" {
			return append(positional, args[1:]...), nil
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
}

// helpCommand is where a command that shares compute's flag parsing has
// its help: newComputeFlags names them all "hi compute <command>".
func helpCommand(name string) string {
	words := strings.Fields(strings.TrimPrefix(name, "hi compute "))
	switch {
	case len(words) >= 2 && words[0] == "net" && words[1] == "expose":
		return "hi net expose help"
	case len(words) >= 1 && words[0] == "serve":
		return "hi serve help"
	case len(words) >= 1 && words[0] == "data":
		return "hi data help"
	case len(words) >= 1 && words[0] == "org":
		return "hi server help"
	}
	return "hi compute help"
}

func parseComputeFlags(flags *flag.FlagSet, args []string) error {
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpRequested{usageError{"see `" + helpCommand(flags.Name()) + "`"}}
		}
		return usageError{err.Error()}
	}
	return nil
}

func isTerminal(r io.Reader) bool {
	file, ok := r.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}

// confirm asks a yes/no question. Without a terminal it never prompts and
// requires --yes instead.
func confirm(stdin io.Reader, stdout io.Writer, yes bool, question string) error {
	if yes {
		return nil
	}
	if !isTerminal(stdin) {
		return errors.New("confirmation needed; rerun with --yes")
	}
	fmt.Fprintf(stdout, "%s [y/N] ", question)
	answer, err := readLine(stdin)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if answer = strings.ToLower(strings.TrimSpace(answer)); answer == "y" || answer == "yes" {
		return nil
	}
	return errors.New("cancelled")
}

func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Round(time.Second)/time.Second))
	}
	d = d.Round(time.Minute)
	hours := int(d / time.Hour)
	minutes := int((d % time.Hour) / time.Minute)
	switch {
	case hours > 0 && minutes > 0:
		return fmt.Sprintf("%dh%02dm", hours, minutes)
	case hours > 0:
		return fmt.Sprintf("%dh", hours)
	default:
		return fmt.Sprintf("%dm", minutes)
	}
}

// computeBilledNamespace is the account a start bills, as the provider
// resolves it now: kept in the record, so the machine is still found when
// the default changes later (hi compute billing, a shell without
// HI_HF_NAMESPACE).
func computeBilledNamespace(provider computeProvider, request upRequest) string {
	if hf, ok := provider.(*hfProvider); ok {
		if namespace, err := hf.defaultNamespace(request.namespace); err == nil {
			return namespace
		}
	}
	return request.namespace
}
