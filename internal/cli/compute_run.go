package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// hi compute run: a command on a machine, and its files.

func computeRunCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	flags := newComputeFlags("run", stderr)
	on := flags.String("on", "", "provider")
	gpu := flags.String("gpu", "", "hardware")
	name := flags.String("name", "", "run name")
	maxLifetime := &lifetimeFlag{value: defaultRunMax}
	flags.Var(maxLifetime, "max", "maximum run time: hours (2), 30m, 2d, or none")
	highMem := flags.Bool("high-mem", false, "high-RAM machine")
	yes := flags.Bool("yes", false, "skip confirmation")
	dryRun := flags.Bool("dry-run", false, "show without starting")
	detach := flags.Bool("detach", false, "return after submission")
	namespace := flags.String("namespace", "", "account or organization to bill")
	var env repeatedFlag
	var secrets repeatedFlag
	var data repeatedFlag
	flags.Var(&env, "env", "KEY=VALUE")
	flags.Var(&secrets, "secret", "secret name")
	flags.Var(&data, "data", "your team's data to download first: <org>/<name>[/<folder or pattern>]")
	if err := parseComputeFlags(flags, args); err != nil {
		return 0, err
	}
	if flags.NArg() == 0 {
		return 0, usageError{"usage: hi compute run [options] <script.py> [-- args...]\n" +
			"       hi compute run [options] <image> -- <command> [args...]"}
	}

	request := runRequest{
		highMem:   *highMem,
		max:       maxLifetime.value,
		detach:    *detach,
		namespace: *namespace,
		secrets:   secrets,
	}
	target, rest := flags.Arg(0), flags.Args()[1:]
	if len(rest) > 0 && rest[0] == "--" {
		rest = rest[1:]
	}
	if strings.HasSuffix(target, ".py") {
		if _, err := os.Stat(target); err != nil {
			return 0, fmt.Errorf("script %s: %w", target, err)
		}
		request.script, request.args = target, rest
	} else {
		if len(rest) == 0 {
			return 0, usageError{"give the command to run in the image after --, e.g. `hi compute run python:3.12 -- python -c 'print(1)'`"}
		}
		request.image, request.command = target, rest
	}
	for _, entry := range env {
		if key, _, ok := strings.Cut(entry, "="); !ok || key == "" {
			return 0, usageError{fmt.Sprintf("invalid --env %q; use KEY=VALUE", entry)}
		}
	}
	request.env = env

	provider, err := resolveProvider(*on, *gpu)
	if err != nil {
		return 0, err
	}
	if err := provider.validateRun(request); err != nil {
		return 0, err
	}
	if request.hardware, err = resolveHardware(provider, *gpu); err != nil {
		return 0, err
	}
	if err := validateLifetime(provider, request.max); err != nil {
		return 0, err
	}
	if *name != "" {
		if request.name, err = chooseInstanceName(*name, request.hardware.name); err != nil {
			return 0, err
		}
	}

	what := request.script
	if what == "" {
		what = request.image
	}
	fmt.Fprintf(stdout, "Run %s on %s %s (%s%s), %s.\n",
		what, provider.name(), request.hardware.name, request.hardware.rate,
		billedSuffix(provider, request.namespace), describeLifetime(request.max))
	if len(data) > 0 {
		if request.script == "" {
			return 0, usageError{"--data works with script runs (hi compute run --data <org>/<name> script.py)"}
		}
		for _, value := range data {
			ref, err := parseDataRunRef(value)
			if err != nil {
				return 0, err
			}
			fmt.Fprintf(stdout, "First downloads %s into %s on the instance, through the server.\n",
				value, defaultDataFolder(dataItem{ID: ref.id}))
		}
	}
	if *dryRun {
		fmt.Fprintf(stdout, "Would run: %s\n", strings.Join(provider.runCommand(request), " "))
		return 0, nil
	}
	if err := requireStatus(provider); err != nil {
		return 0, err
	}
	if request.max == noLimit {
		name := request.name
		if name == "" {
			name = "this run"
		}
		if err := confirmNoLimit(provider, name, stdin, stdout, *yes); err != nil {
			return 0, err
		}
	} else if request.hardware.paid {
		if err := confirm(stdin, stdout, *yes, "Start it?"); err != nil {
			return 0, err
		}
	}
	if len(data) > 0 {
		// The links last about an hour, so they are asked for only now.
		cleanup, err := prepareDataRun(&request, data, provider.name(), stderr)
		if err != nil {
			return 0, err
		}
		defer cleanup()
	}
	return provider.runJob(request, stdin, stdout, stderr)
}

// billedSuffix names the paying account for providers that bill one.
func billedSuffix(provider computeProvider, namespace string) string {
	biller, ok := provider.(interface{ billedTo(string) string })
	if !ok {
		return ""
	}
	if account := biller.billedTo(namespace); account != "" {
		return ", billed to " + account
	}
	return ""
}

func computeBillingCommand(args []string, stdout, stderr io.Writer) error {
	flags := newComputeFlags("billing", stderr)
	clear := flags.Bool("clear", false, "choose the account automatically again")
	positional, err := parseInterspersedFlags(flags, args)
	if err != nil {
		return err
	}
	if len(positional) > 1 || (*clear && len(positional) == 1) {
		return usageError{"usage: hi compute billing [ACCOUNT | --clear]"}
	}
	choice := ""
	if len(positional) == 1 {
		choice = positional[0]
	}
	for _, provider := range computeProviders {
		if status := provider.check(); !status.installed || !status.signedIn {
			continue
		}
		if hf, ok := provider.(*hfProvider); ok {
			fmt.Fprintln(stdout, "Hugging Face:")
			if err := hf.billing(choice, *clear, stdout); err != nil {
				return err
			}
			if choice != "" || *clear {
				return nil
			}
			fmt.Fprintln(stdout)
			continue
		}
		if choice == "" && !*clear {
			if account, err := provider.account(); err == nil && account != "" {
				fmt.Fprintf(stdout, "%s\n\n", account)
			}
		}
	}
	if choice != "" || *clear {
		return errors.New("choosing an account applies to Hugging Face; sign in with `hi login hf`")
	}
	return nil
}

func computeWaitCommand(args []string, stdout, stderr io.Writer) (int, error) {
	if len(args) == 0 {
		return 0, usageError{"usage: hi compute wait <name>..."}
	}
	worst := 0
	for _, argument := range args {
		provider, name, err := findInstance(argument)
		if err != nil {
			return 0, err
		}
		code, err := provider.wait(name, stdout, stderr)
		if err != nil {
			return 0, err
		}
		if code != 0 {
			worst = code
		}
	}
	return worst, nil
}

type repeatedFlag []string

func (r *repeatedFlag) String() string     { return strings.Join(*r, ",") }
func (r *repeatedFlag) Set(v string) error { *r = append(*r, v); return nil }
