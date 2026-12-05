package cli

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// hi serve llm --on local serves a model on this machine, in a box with
// no way out, behind a front that is its only way in, as systemd user
// units written as Quadlet files (hi_serve.md, How a served box runs).

const (
	serveHeadroom  = 8 << 30
	serveBoxPort   = 8080 // where llama-server listens in the box, and the front
	serveFirstPort = 8080
)

// These are replaced in tests.
var (
	serveSysRoot   = "" // a fake / with /sys, /dev, and /proc
	serveSystemctl = func(args ...string) (string, error) {
		command := exec.Command("systemctl", append([]string{"--user"}, args...)...)
		command.Env = userBusEnv()
		out, err := command.CombinedOutput()
		if err != nil {
			return string(out), fmt.Errorf("systemctl --user %s: %s", strings.Join(args, " "), qFirstLine(string(out), err.Error()))
		}
		return string(out), nil
	}
	serveJournal = func(stdout, stderr io.Writer, args ...string) error {
		command := exec.Command("journalctl", append([]string{"--user"}, args...)...)
		command.Env = userBusEnv()
		command.Stdout, command.Stderr = stdout, stderr
		return command.Run()
	}
	serveLingers    = func() bool { return appLingers() }
	serveGroupNames = func() []string {
		ids, _ := os.Getgroups()
		var names []string
		for _, id := range ids {
			if group, err := user.LookupGroupId(strconv.Itoa(id)); err == nil {
				names = append(names, group.Name)
			}
		}
		return names
	}
	servePortFree = func(host string, port int) bool {
		listener, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			return false
		}
		listener.Close()
		return true
	}
	serveHealthEvery = 2 * time.Second
	serveExecutable  = func() (string, error) {
		executable, err := os.Executable()
		if err != nil {
			return "", err
		}
		if resolved, err := filepath.EvalSymlinks(executable); err == nil {
			executable = resolved
		}
		return executable, nil
	}
)

func servePath(path string) string { return filepath.Join(serveSysRoot, path) }

// userBusEnv is the environment for systemctl --user: some SSH sessions,
// such as a rented machine's, start without XDG_RUNTIME_DIR, and systemd's
// user bus is then not found though the account lingers.
func userBusEnv() []string {
	env := os.Environ()
	if os.Getenv("XDG_RUNTIME_DIR") == "" {
		if dir := fmt.Sprintf("/run/user/%d", os.Getuid()); fileExists(dir) {
			env = append(env, "XDG_RUNTIME_DIR="+dir)
		}
	}
	return env
}

// ---------------------------------------------------------------------------
// serving

var serveNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// serveNameFor is the default name for a recipe: qwen3.8-flash-next is
// qwen3-8-flash-next.
func serveNameFor(recipe string) string {
	var name strings.Builder
	dash := false
	for _, r := range strings.ToLower(recipe) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			name.WriteRune(r)
			dash = false
		} else if !dash && name.Len() > 0 {
			name.WriteByte('-')
			dash = true
		}
	}
	return strings.Trim(name.String(), "-")
}

func checkServeName(name string) error {
	if !serveNamePattern.MatchString(name) || strings.HasSuffix(name, "-front") || strings.HasSuffix(name, "-") {
		return usageError{fmt.Sprintf("%q can't name a served thing: use lowercase letters, digits, and dashes, up to 40", name)}
	}
	if isServeWord(name) {
		return usageError{fmt.Sprintf("%q is one of hi serve's own words; choose another --name", name)}
	}
	return nil
}

// localRequest is hi serve llm --on local's options.
type localRequest struct {
	argument, quant, alias, extra, name, memory, backend string
	context, port                                        int
	portSet                                              bool
	max                                                  time.Duration
	yes, dryRun                                          bool
	share, org                                           bool
	reason                                               string
}

// localPlan is what serving a model here takes.
type localPlan struct {
	backend string
	recipe  serveRecipe
	profile localProfile
	model   hubModel
	need    int64 // on the host, and on the GPU where its memory is the host's
	vram    int64 // cuda: on the GPU
	limit   int64
	args    []string
	adhoc   bool
}

// planLocal resolves a recipe or an ad hoc model for this machine, and
// asks the Hub for its files at the pinned revision.
func planLocal(argument, quant string, contextSize int, alias, extra, backend, memory string) (localPlan, error) {
	recipe, err := resolveServeRecipe(argument, quant, contextSize, alias, "")
	if err != nil {
		return localPlan{}, err
	}
	plan := localPlan{recipe: recipe, backend: backend}
	_, builtin := serveRecipes[strings.ToLower(argument)]
	profile, ok := recipe.local[backend]
	switch {
	case ok:
		plan.profile = profile
	case builtin:
		return localPlan{}, fmt.Errorf("the recipe %s has no %s profile; it runs on %s", recipe.name, backend, strings.Join(recipe.places(), ", "))
	case backend == backendCPU:
		return localPlan{}, errors.New("a model without a recipe isn't served on the CPU, which only a recipe's tested profile is for; serve it on a GPU")
	default:
		plan.adhoc = true
		plan.profile = localProfile{Image: serveDefaultImages[backend]}
		if backend == backendCUDA {
			plan.profile.CUDA = serveDefaultCUDA
		}
	}
	if extra != "" {
		extraArgs := strings.Fields(extra)
		if err := checkRecipeArgs(extraArgs); err != nil {
			return localPlan{}, usageError{err.Error()}
		}
		plan.args = extraArgs
	}
	plan.model, err = hubModelFiles(recipe.repo, recipe.revision, recipe.quant)
	if err != nil {
		return localPlan{}, err
	}
	switch {
	case plan.adhoc && backend == backendCUDA:
		// No measurement: the files and an estimate for the context's
		// cache on the GPU, and a little on the host.
		plan.vram = plan.model.size() + plan.model.size()*15/100 + 1<<30
		// The limit holds the model file's page cache as it loads: a
		// smaller one evicts it as it is read, and loading takes minutes.
		plan.need, plan.limit = 4<<30, max(16<<30, plan.model.size()+4<<30)
	case plan.adhoc:
		plan.need = plan.model.size() + plan.model.size()*15/100 + 1<<30
		plan.limit = plan.need
	default:
		plan.need, _ = parseSize(profile.Need)
		plan.limit, _ = parseSize(profile.Limit)
		if profile.VRAM != "" {
			plan.vram, _ = parseSize(profile.VRAM)
		}
	}
	if memory != "" {
		if plan.limit, err = parseSize(memory); err != nil {
			return localPlan{}, usageError{"--memory: " + err.Error()}
		}
	}
	return plan, nil
}

// serverArgs are llama-server's arguments in the box: hi's own, then the
// backend's, the recipe's, and --args.
func (p localPlan) serverArgs() []string {
	args := []string{"--host", "0.0.0.0", "--port", strconv.Itoa(serveBoxPort),
		"-m", "/models/" + p.model.first(), "-ngl", map[bool]string{true: "999", false: "0"}[usesGPU(p.backend)], "-c", strconv.Itoa(p.recipe.context), "--alias", p.recipe.alias}
	args = append(args, p.profile.Args...)
	args = append(args, p.recipe.common...)
	return append(args, p.args...)
}

// checkFits refuses a model that doesn't fit in memory or on the disk:
// the GPU's memory where it has its own, and the host's.
func checkFits(m serveMachine, need, vram, download int64, modelsDir string, stdout io.Writer, estimated bool) error {
	room := m.room()
	measured := "with its context"
	if estimated {
		measured = "by estimate (the files and 15% for the context)"
	}
	if vram > 0 && vram > m.vramRoom() {
		return fmt.Errorf("it needs %s of GPU memory %s, and the GPU has %s free, less %s of headroom. It is %s short, so nothing was started",
			sizeText(vram), measured, sizeText(m.nvidia.free), sizeText(serveVRAMHeadroom), sizeText(vram-m.vramRoom()))
	}
	host := ""
	if vram > 0 {
		host, measured = " on the host", "besides"
		if estimated {
			measured = "besides, by estimate"
		}
	}
	if need > room {
		return fmt.Errorf("it needs %s%s %s, and this machine has %s for it: %s available, less %s that apps' boxes may still take and %s of headroom. It is %s short, so nothing was started",
			sizeText(need), host, measured, sizeText(room), sizeText(m.memAvailable), sizeText(m.appsReserve), sizeText(serveHeadroom), sizeText(need-room))
	}
	free, err := freeDisk(modelsDir)
	if err != nil {
		return err
	}
	if download > 0 && free < download+download/10 {
		return fmt.Errorf("it needs %s to download, with 10%% to spare, and %s has %s free: %s short, so nothing was started",
			sizeText(download+download/10), modelsDir, sizeText(free), sizeText(download+download/10-free))
	}
	disk := "the model is here"
	if download > 0 {
		disk = fmt.Sprintf("%s to download, %s free", sizeText(download), sizeText(free))
	}
	if vram > 0 {
		fmt.Fprintf(stdout, "  check      it needs %s of GPU memory and %s on the host: fits, %s and %s left; %s\n",
			sizeText(vram), sizeText(need), sizeText(m.vramRoom()-vram), sizeText(room-need), disk)
		return nil
	}
	fmt.Fprintf(stdout, "  check      it needs %s %s: fits, %s left; %s\n", sizeText(need), measured, sizeText(room-need), disk)
	return nil
}

func serveLocalCommand(request localRequest, stdin io.Reader, stdout, stderr io.Writer) error {
	if request.backend == "" {
		request.backend = defaultServeBackend()
	} else if !isServeBackend(request.backend) {
		return usageError{fmt.Sprintf("--backend %s: hi serve knows %s", request.backend, strings.Join(serveBackends, ", "))}
	}
	served, err := loadServed()
	if err != nil {
		return err
	}
	name := request.name
	if name == "" {
		recipe, known := serveRecipes[strings.ToLower(request.argument)]
		if known {
			name = serveNameFor(recipe.name)
		} else {
			_, repo, _ := strings.Cut(request.argument, "/")
			name = serveNameFor(strings.TrimSuffix(strings.TrimSuffix(repo, "-GGUF"), "-gguf"))
		}
	}
	if err := checkServeName(name); err != nil {
		return err
	}
	if existing, ok := served[name]; ok {
		if existing.Provider == "local" {
			return fmt.Errorf("%s is already served here (%s); hi serve start %s starts it again, or choose another --name", name, localState(existing).text, name)
		}
		return fmt.Errorf("%s is already served on %s; choose another --name", name, existing.Provider)
	}

	address := ""
	if request.share || request.org {
		if address, err = shareAddress(); err != nil {
			return err
		}
	}
	if request.org {
		if _, err := serveOrgClient(); err != nil {
			return err
		}
	}

	m := detectServeMachine(request.backend)
	if len(m.problems) > 0 {
		return fmt.Errorf("this machine can't serve it yet:\n  - %s", strings.Join(m.problems, "\n  - "))
	}
	fmt.Fprintf(stdout, "  detect     %s; %s available, apps' boxes may still take %s\n", m.describe(), sizeText(m.memAvailable), sizeText(m.appsReserve))

	plan, err := planLocal(request.argument, request.quant, request.context, request.alias, request.extra, request.backend, request.memory)
	if err != nil {
		return err
	}
	modelsDir, err := serveModelsDir()
	if err != nil {
		return err
	}
	if err := checkCUDA(m, plan.profile.CUDA); err != nil {
		return err
	}
	modelDir := filepath.Join(modelsDir, modelDirName(plan.recipe.repo))
	download := toDownload(modelDir, plan.model)
	if err := checkFits(m, plan.need, plan.vram, download, modelsDir, stdout, plan.adhoc); err != nil {
		return err
	}
	port := request.port
	if request.portSet {
		if !portsFree(port, address) || portTaken(served, port) {
			return fmt.Errorf("port %d on %s is in use; choose another --port", port, portPlaces(address))
		}
	} else if port, err = freeServePort(served, address); err != nil {
		return err
	}
	record := servedModel{
		Name: name, Provider: "local", Kind: "llm", Recipe: plan.recipe.name, Model: plan.recipe.alias,
		Repo: plan.recipe.repo, Quant: plan.recipe.quant, Revision: plan.model.Revision, Backend: request.backend,
		Image: plan.profile.Image, Need: plan.need, VRAM: plan.vram, CUDA: plan.profile.CUDA, Memory: plan.limit, Context: plan.recipe.context,
		Args: plan.serverArgs(), ModelDir: modelDirName(plan.recipe.repo), Port: port,
		URL: fmt.Sprintf("http://127.0.0.1:%d", port), Started: computeNow(),
		Shared: request.share, Org: request.org, Address: address,
	}
	if request.max != noLimit {
		record.Deadline = computeNow().Add(request.max)
	}
	if plan.profile.Tested != "" {
		fmt.Fprintf(stdout, "Recipe %s, tested on %s.\n", plan.recipe.name, plan.profile.Tested)
	}
	describeDownload(plan.model, modelDir, download, stdout)

	if request.dryRun {
		executable, _ := serveExecutable()
		fmt.Fprintf(stdout, "\nWould pull %s, and write these units to %s:\n", plan.profile.Image, serveQuadletDir())
		for _, unit := range serveUnits(record, executable, modelsDir, true) {
			fmt.Fprintf(stdout, "\n--- %s\n%s", unit.name, unit.content)
		}
		if !record.Deadline.IsZero() {
			fmt.Fprintf(stdout, "\nand a timer that runs hi serve stop %s at %s.\n", name, record.Deadline.Format("2006-01-02 15:04"))
		}
		fmt.Fprintf(stdout, "\nThe API would be http://127.0.0.1:%d/v1, model %s.", port, plan.recipe.alias)
		if record.servesShared() {
			fmt.Fprintf(stdout, " Also %s, with a key.", record.sharedURL())
		}
		if record.Org {
			fmt.Fprintf(stdout, " The server would be asked to add it to hi server ai as %s.", orgModelID(name))
		}
		fmt.Fprintln(stdout, " Nothing was changed.")
		return nil
	}
	if download > 0 {
		if err := confirm(stdin, stdout, request.yes, fmt.Sprintf("Download %s and serve it?", sizeText(download))); err != nil {
			return err
		}
	}
	fmt.Fprintf(stdout, "  download   %s:%s at %s into %s\n", plan.recipe.repo, plan.recipe.quant, shortCommit(plan.model.Revision), modelDir)
	if err := downloadModel(modelDir, plan.model, stdout); err != nil {
		return err
	}
	if err := pullServeImage(m.engine, plan.profile.Image, request.backend, stdout, stderr); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "  start      hi-serve-%s: a box with %s, no way out, the model read-only, behind its front on %s:%d\n", name,
		map[bool]string{true: "the GPU", false: "the CPU only"}[usesGPU(request.backend)], portPlaces(address), port)
	if err := ensureServeKeys(record); err != nil {
		return err
	}
	served[name] = record
	if err := updateServed(record); err != nil {
		return err
	}
	if err := startLocal(record, stdout); err != nil {
		return err
	}
	finishLocalStart(record, m, stdout)
	if record.Shared {
		printShareHandOver(record, readServeKey(name, serveSharedKey), stdout)
	}
	if record.Org {
		named, err := nameToOrg(record, request.reason, stdout)
		if err != nil {
			return fmt.Errorf("%w\nIt runs here; hi serve rm %s, then serve it again with --org, to ask again", err, name)
		}
		return updateServed(named)
	}
	return nil
}

// updateServed writes one record back.
func updateServed(record servedModel) error {
	return changeServed(func(served map[string]servedModel) bool {
		served[record.Name] = record
		return true
	})
}

// portsFree reports a port free on 127.0.0.1 and, for a shared server,
// on the NetBird address.
func portsFree(port int, address string) bool {
	return servePortFree("127.0.0.1", port) && (address == "" || servePortFree(address, port))
}

func portPlaces(address string) string {
	if address == "" {
		return "127.0.0.1"
	}
	return "127.0.0.1 and " + address
}

func describeDownload(model hubModel, dir string, download int64, stdout io.Writer) {
	if download == 0 {
		return
	}
	fmt.Fprintf(stdout, "\nFrom the Hub: %s at %s, %s in %d %s, into %s\n", model.Repo, model.Revision, sizeText(model.size()),
		len(model.Files), map[bool]string{true: "file", false: "files"}[len(model.Files) == 1], dir)
	for _, file := range model.Files {
		fmt.Fprintf(stdout, "  %s  %s\n", file.Path, sizeText(file.Size))
	}
	license := "see the model's page"
	if model.License != "" {
		license = model.License
	}
	fmt.Fprintf(stdout, "License: %s, https://huggingface.co/%s\n\n", license, model.Repo)
}

func portTaken(served map[string]servedModel, port int) bool {
	for _, record := range served {
		if record.Provider == "local" && record.Port == port {
			return true
		}
	}
	return false
}

func freeServePort(served map[string]servedModel, address string) (int, error) {
	for port := serveFirstPort; port < serveFirstPort+100; port++ {
		if !portTaken(served, port) && portsFree(port, address) {
			return port, nil
		}
	}
	return 0, fmt.Errorf("no free port from 8080 to 8179 on %s; choose one with --port", portPlaces(address))
}

func pullServeImage(engine boxEngine, image, backend string, stdout, stderr io.Writer) error {
	if engine.exists("image", image) {
		return nil
	}
	fmt.Fprintf(stdout, "  pull       %s (once; %s)\n", image, serveImageSizes[backend])
	if err := engine.interactive(nil, stdout, stderr, "pull", image); err != nil {
		return fmt.Errorf("podman pull %s: %w", image, err)
	}
	return nil
}

// startLocal writes a served thing's units and starts them, then waits
// until it is healthy. If it doesn't come up, it is left stopped.
func startLocal(record servedModel, stdout io.Writer) error {
	if err := writeServeUnits(record, true); err != nil {
		return err
	}
	if _, err := serveSystemctl("daemon-reload"); err != nil {
		return err
	}
	box, front := "hi-serve-"+record.Name+".service", "hi-serve-"+record.Name+"-front.service"
	// The timer of --max before the server: a server whose timer couldn't
	// be made never starts, so none runs past a limit nothing enforces.
	if !record.Deadline.IsZero() {
		if err := writeMaxTimer(record); err != nil {
			stopLocalUnits(record)
			return fmt.Errorf("the timer that stops it at its limit (--max): %w; it wasn't started", err)
		}
	}
	if _, err := serveSystemctl("start", box, front); err != nil {
		stopLocalUnits(record)
		return fmt.Errorf("%w\nPodman makes the units from the files in %s; it is kept, stopped: hi serve logs %s", err, serveQuadletDir(), record.Name)
	}
	if err := waitForLocal(record, stdout); err != nil {
		var tail strings.Builder
		serveJournal(&tail, io.Discard, "-u", box, "-n", "20", "-o", "cat", "--no-pager")
		stopLocalUnits(record)
		if tail.Len() > 0 {
			fmt.Fprintf(stdout, "\nThe end of its log:\n%s\n", strings.TrimRight(tail.String(), "\n"))
		}
		return fmt.Errorf("%w; it is kept, stopped: hi serve logs %s, then hi serve start %s or hi serve rm %s", err, record.Name, record.Name, record.Name)
	}
	return nil
}

// finishLocalStart says a model is ready, and how to look at it and stop it.
func finishLocalStart(record servedModel, m serveMachine, stdout io.Writer) {
	fmt.Fprintf(stdout, "  ready      OpenAI-compatible API: http://127.0.0.1:%d/v1   model: %s\n", record.Port, record.Model)
	if !record.Deadline.IsZero() {
		fmt.Fprintf(stdout, "\nIt stops at %s (--max).\n", record.Deadline.Format("2006-01-02 15:04"))
	} else {
		fmt.Fprintln(stdout, "\nIt keeps running, and comes back after a reboot, until you stop it.")
	}
	fmt.Fprintf(stdout, "  hi serve status %s   its address, health, and memory\n  hi serve logs %s     its log\n  hi serve stop %s     stop it, and keep it to start again\n", record.Name, record.Name, record.Name)
	if !m.lingers {
		fmt.Fprintf(stdout, "\nIt stops when you log out, and doesn't start at boot, until you run:\n  sudo loginctl enable-linger %s\n", currentUserName())
	}
}

// waitForLocal polls the server's health through its front until it
// answers, within the same 45 minutes as on rented hardware.
func waitForLocal(record servedModel, stdout io.Writer) error {
	started := time.Now()
	deadline := computeNow().Add(serveReadyWithin)
	last, lastPrinted := "", time.Now()
	client := &http.Client{Timeout: 5 * time.Second}
	health := fmt.Sprintf("http://127.0.0.1:%d/health", record.Port)
	for computeNow().Before(deadline) {
		unit := localUnit(record.Name)
		if unit.failed() || (unit.active == "inactive" && time.Since(started) > 5*time.Second) {
			if unit.status == "137" {
				return errors.New("the kernel killed it for memory while it loaded")
			}
			return fmt.Errorf("it stopped while starting (%s)", unit.describe())
		}
		state := "starting the box"
		if response, err := client.Get(health); err == nil {
			response.Body.Close()
			switch response.StatusCode {
			case http.StatusOK:
				fmt.Fprintf(stdout, "  [%s] ready after %s\n", computeNow().Format("15:04:05"), formatDuration(time.Since(started).Round(time.Second)))
				return nil
			case http.StatusServiceUnavailable:
				state = "loading the model"
			}
		}
		if state != last || time.Since(lastPrinted) > time.Minute {
			fmt.Fprintf(stdout, "  [%s] %s\n", computeNow().Format("15:04:05"), state)
			last, lastPrinted = state, time.Now()
		}
		time.Sleep(serveHealthEvery)
	}
	return fmt.Errorf("it was not ready after %s", formatDuration(serveReadyWithin))
}

// unitState is what systemd says of a unit.
type unitState struct {
	load, active, sub, result, status, since string
}

func (u unitState) failed() bool { return u.active == "failed" }

func (u unitState) describe() string {
	text := u.active
	if u.result != "" && u.result != "success" {
		text += ", " + u.result
	}
	if u.status != "" && u.status != "0" {
		text += ", exit status " + u.status
	}
	return text
}

func localUnit(name string) unitState {
	out, _ := serveSystemctl("show", "hi-serve-"+name+".service", "--property=LoadState,ActiveState,SubState,Result,ExecMainStatus,ActiveEnterTimestamp")
	var state unitState
	for _, line := range strings.Split(out, "\n") {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch key {
		case "LoadState":
			state.load = value
		case "ActiveState":
			state.active = value
		case "SubState":
			state.sub = value
		case "Result":
			state.result = value
		case "ExecMainStatus":
			state.status = value
		case "ActiveEnterTimestamp":
			state.since = value
		}
	}
	return state
}

// localStatus is a local server's state, as hi serve ls shows it.
type localStatus struct {
	text    string // starting, running, stopped, stopped: out of memory, or failed
	running bool
}

func localState(record servedModel) localStatus {
	unit := localUnit(record.Name)
	switch {
	case unit.active == "active" || unit.active == "reloading":
		client := &http.Client{Timeout: 2 * time.Second}
		if response, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/health", record.Port)); err == nil {
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return localStatus{"running", true}
			}
		}
		return localStatus{"starting", true}
	case unit.active == "activating":
		return localStatus{"starting", true}
	case unit.status == "137":
		return localStatus{"stopped: out of memory", false}
	case unit.failed() && unit.status == "0":
		// The server exited cleanly, and Podman's cleanup after it failed:
		// on Ubuntu 26.04, AppArmor's profile for pasta refuses Podman's
		// signal when the last container stops (hi_serve.md, Findings 6).
		return localStatus{"stopped", false}
	case unit.failed():
		return localStatus{"failed", false}
	default:
		return localStatus{"stopped", false}
	}
}
