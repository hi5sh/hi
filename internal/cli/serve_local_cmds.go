package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// hi serve stop, start, rm, status and logs, for a local model.

func localStop(record servedModel, stdout, stderr io.Writer) error {
	if !ownsUnits(record.Name) {
		return fmt.Errorf("the units of %s aren't labeled as hi serve's, so hi leaves them alone", record.Name)
	}
	if err := stopLocalUnits(record); err != nil {
		return err
	}
	err := changeServed(func(served map[string]servedModel) bool {
		current, ok := served[record.Name]
		current.Deadline = time.Time{}
		if ok {
			served[record.Name] = current
		}
		return ok
	})
	if err != nil {
		return err
	}
	tellOrg(record, "down", stderr)
	fmt.Fprintf(stdout, "Stopped %s, and kept it: hi serve start %s starts it again on port %d, and hi serve rm %s forgets it.\n",
		record.Name, record.Name, record.Port, record.Name)
	return nil
}

func serveStartCommand(args []string, stdout, stderr io.Writer) error {
	flags := newComputeFlags("serve start", stderr)
	maxLifetime := &lifetimeFlag{value: noLimit}
	flags.Var(maxLifetime, "max", "stop after this long")
	positional, err := parseInterspersedFlags(flags, args)
	if err != nil {
		return err
	}
	if len(positional) != 1 {
		return usageError{"usage: hi serve start <name> [--max <duration>]"}
	}
	served, err := loadServed()
	if err != nil {
		return err
	}
	record, ok := served[positional[0]]
	if !ok || record.Provider != "local" {
		return fmt.Errorf("%s isn't served on this machine; see hi serve ls", positional[0])
	}
	if !ownsUnits(record.Name) {
		return fmt.Errorf("the units of %s aren't labeled as hi serve's, so hi leaves them alone", record.Name)
	}
	if localState(record).running {
		return fmt.Errorf("%s is already running", record.Name)
	}
	m := detectServeMachine(backendOf(record))
	if len(m.problems) > 0 {
		return fmt.Errorf("this machine can't serve it now:\n  - %s", strings.Join(m.problems, "\n  - "))
	}
	if err := checkCUDA(m, record.CUDA); err != nil {
		return err
	}
	modelsDir, err := serveModelsDir()
	if err != nil {
		return err
	}
	if err := checkFits(m, record.Need, record.VRAM, 0, modelsDir, stdout, false); err != nil {
		return err
	}
	if record.servesShared() {
		// NetBird may have given this machine a new address since.
		if record.Address, err = shareAddress(); err != nil {
			return err
		}
		if err := ensureServeKeys(record); err != nil {
			return err
		}
	}
	// A front left from before, by a box that ended on its own, holds the
	// port: it goes first.
	serveSystemctl("stop", "hi-serve-"+record.Name+"-front.service")
	if !portsFree(record.Port, record.Address) {
		return fmt.Errorf("port %d on %s, where %s is served, is in use by something else", record.Port, portPlaces(record.Address), record.Name)
	}
	record.Deadline = time.Time{}
	if maxLifetime.value != noLimit {
		record.Deadline = computeNow().Add(maxLifetime.value)
	}
	record.Started = computeNow()
	served[record.Name] = record
	if err := updateServed(record); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "  start      hi-serve-%s on %s:%d\n", record.Name, portPlaces(record.Address), record.Port)
	if err := startLocal(record, stdout); err != nil {
		return err
	}
	if err := finishLocalStart(record, m, stdout); err != nil {
		return err
	}
	if record.Shared {
		fmt.Fprintf(stdout, "\nShared, with the same key, at %s.\n", record.sharedURL())
	}
	tellOrg(record, "up", stderr)
	return nil
}

func serveRemoveCommand(args []string, stdout, stderr io.Writer) error {
	flags := newComputeFlags("serve rm", stderr)
	positional, err := parseInterspersedFlags(flags, args)
	if err != nil {
		return err
	}
	if len(positional) != 1 {
		return usageError{"usage: hi serve rm <name>"}
	}
	served, err := loadServed()
	if err != nil {
		return err
	}
	record, ok := served[positional[0]]
	if !ok {
		return fmt.Errorf("%s isn't served; see hi serve ls", positional[0])
	}
	if record.Provider != "local" {
		return fmt.Errorf("%s is on %s, where stopping it ends it: hi serve stop %s", record.Name, record.Provider, record.Name)
	}
	if fileExists(filepath.Join(serveQuadletDir(), "hi-serve-"+record.Name+".container")) {
		if !ownsUnits(record.Name) {
			return fmt.Errorf("the units of %s aren't labeled as hi serve's, so hi leaves them alone", record.Name)
		}
		stopLocalUnits(record)
		// Quadlet's network units stay active once they made the network:
		// stopped here, so serving the name again makes it again.
		networks := []string{"hi-serve-" + record.Name + "-network.service", "hi-serve-" + record.Name + "-front-network.service"}
		serveSystemctl(append([]string{"stop"}, networks...)...)
		serveSystemctl(append([]string{"reset-failed"}, networks...)...)
		for _, unit := range []string{".network", "-front.network", ".container", "-front.container"} {
			os.Remove(filepath.Join(serveQuadletDir(), "hi-serve-"+record.Name+unit))
		}
		serveSystemctl("daemon-reload")
	}
	if path, err := boxLookPath("podman"); err == nil {
		engine := boxEngine{name: "podman", bin: path}
		filter := "label=hi.serve=" + record.Name
		if out, err := engine.output("ps", "-aq", "--filter", filter); err == nil && strings.TrimSpace(out) != "" {
			engine.output(append([]string{"rm", "-f"}, strings.Fields(out)...)...)
		}
		if out, err := engine.output("network", "ls", "-q", "--filter", filter); err == nil && strings.TrimSpace(out) != "" {
			engine.output(append([]string{"network", "rm"}, strings.Fields(out)...)...)
		}
	}
	tellOrg(record, "rm", stderr)
	os.RemoveAll(serveKeysDir(record.Name))
	delete(served, record.Name)
	if err := changeServed(func(served map[string]servedModel) bool {
		delete(served, record.Name)
		return true
	}); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Removed %s. Its model stays in %s; hi serve models rm %s deletes it.\n", record.Name,
		filepath.Join("~/.local/share/hi/models", record.ModelDir), record.Repo)
	return nil
}

func serveStatusCommand(args []string, stdout, stderr io.Writer) error {
	flags := newComputeFlags("serve status", stderr)
	positional, err := parseInterspersedFlags(flags, args)
	if err != nil {
		return err
	}
	if len(positional) != 1 {
		return usageError{"usage: hi serve status <name>"}
	}
	served, err := loadServed()
	if err != nil {
		return err
	}
	record, ok := served[instanceName(positional[0])]
	if !ok {
		return fmt.Errorf("%s isn't served; see hi serve ls", positional[0])
	}
	if record.Provider != "local" {
		fmt.Fprintf(stdout, "Name:     %s\nWhere:    %s\nModel:    %s (%s:%s)\nSince:    %s\n", record.Name, record.Provider, record.Model, record.Repo, record.Quant, record.Started.Format("2006-01-02 15:04"))
		fmt.Fprintf(stdout, "\nThe machine under it: hi compute status %s\n", record.Name)
		return nil
	}
	state := localState(record)
	unit := localUnit(record.Name)
	fmt.Fprintf(stdout, "Name:     %s\nKind:     %s\nWhere:    local (%s)\n", record.Name, record.kind(), backendOf(record))
	fmt.Fprintf(stdout, "State:    %s\n", state.text)
	if state.running && unit.since != "" {
		fmt.Fprintf(stdout, "Since:    %s\n", unit.since)
	}
	fmt.Fprintf(stdout, "Model:    %s (%s:%s at %s)\n", record.Model, record.Repo, record.Quant, shortCommit(record.Revision))
	if record.Recipe != "" {
		fmt.Fprintf(stdout, "Recipe:   %s\n", record.Recipe)
	}
	fmt.Fprintf(stdout, "Address:  http://127.0.0.1:%d/v1\n", record.Port)
	if record.servesShared() {
		fmt.Fprintf(stdout, "Shared:   %s, with a key (%s)\n", record.sharedURL(), sharedKeysText(record))
	}
	if record.Org {
		fmt.Fprintf(stdout, "Server:   %s\n", orgUpstreamState(record))
	}
	memory := fmt.Sprintf("needs %s in all; the box's host side is limited to %s", sizeText(record.Need), sizeText(record.Memory))
	switch {
	case record.VRAM > 0:
		memory = fmt.Sprintf("needs %s of GPU memory and %s on the host, where the box is limited to %s", sizeText(record.VRAM), sizeText(record.Need), sizeText(record.Memory))
	case !usesGPU(backendOf(record)):
		memory = fmt.Sprintf("needs %s, on the CPU; the box is limited to %s", sizeText(record.Need), sizeText(record.Memory))
	}
	if used := serveBoxMemory(record.Name); used > 0 {
		memory += fmt.Sprintf(", and uses %s of it now", sizeText(used))
	}
	fmt.Fprintf(stdout, "Memory:   %s\n", memory)
	fmt.Fprintf(stdout, "Image:    %s\n", record.Image)
	if !record.Deadline.IsZero() {
		fmt.Fprintf(stdout, "Stops:    %s (--max)\n", record.Deadline.Format("2006-01-02 15:04"))
	}
	fmt.Fprintf(stdout, "Units:    hi-serve-%s.service, hi-serve-%s-front.service\n", record.Name, record.Name)
	fmt.Fprintf(stdout, "\nConnect:  OPENAI_BASE_URL=http://127.0.0.1:%d/v1 with any API key, model %s\n", record.Port, record.Model)
	if record.Shared {
		fmt.Fprintf(stdout, "Shared:   OPENAI_BASE_URL=%s OPENAI_API_KEY=$(hi serve key %s)\n", record.sharedURL(), record.Name)
	}
	if record.Org {
		fmt.Fprintf(stdout, "Server:   hi q --model %s, on a device that joined the server\n", orgModelID(record.Name))
	}
	if state.text == "stopped: out of memory" {
		fmt.Fprintf(stdout, "\nThe kernel killed it for memory, so it stays stopped; hi serve start %s checks memory again first.\n", record.Name)
	}
	return nil
}

// serveBoxMemory is what a served box's cgroup holds now, or 0.
func serveBoxMemory(name string) int64 {
	path, err := boxLookPath("podman")
	if err != nil {
		return 0
	}
	engine := boxEngine{name: "podman", bin: path}
	out, err := engine.output("inspect", "--format", "{{.State.CgroupPath}}", "hi-serve-"+name)
	if err != nil {
		return 0
	}
	data, err := os.ReadFile(servePath(filepath.Join("/sys/fs/cgroup", strings.TrimSpace(out), "memory.current")))
	if err != nil {
		return 0
	}
	used, _ := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	return used
}

func localLogs(record servedModel, args []string, stdout, stderr io.Writer) error {
	flags := newComputeFlags("serve logs", stderr)
	follow := flags.Bool("follow", false, "keep printing new lines")
	lines := flags.Int("n", 40, "lines")
	if _, err := parseInterspersedFlags(flags, args); err != nil {
		return err
	}
	journal := []string{"-u", "hi-serve-" + record.Name + ".service", "-u", "hi-serve-" + record.Name + "-front.service",
		"-n", strconv.Itoa(*lines), "-o", "cat", "--no-pager"}
	if *follow {
		journal = append(journal, "-f")
	}
	return serveJournal(stdout, stderr, journal...)
}
