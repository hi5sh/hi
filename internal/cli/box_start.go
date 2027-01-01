package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Starting a box: the image, the mounts, the proxy, the network.

// startBox starts a box for kind: shell, run, or an agent from hi agent.
// An agent with a prompt starts in the background, and startBox returns
// its box at once; everything else runs in the terminal until it ends.
func startBox(kind string, options boxOptions, stdin io.Reader, stdout, stderr io.Writer) (meta boxMeta, err error) {
	engine, warning, err := detectBoxEngine()
	if err != nil {
		return meta, err
	}
	if warning != "" {
		fmt.Fprintln(stderr, "hi: "+warning)
	}
	root, inGit := "", false
	if options.role != nil {
		// A box wrote in this folder before, also what git reads: hi doesn't
		// run git there, and takes nothing from it.
		if kind != "hermes" || options.payer == nil || options.payer.Gate == "" {
			return meta, errors.New("--role is for hi agent hermes with a payer that has a gate")
		}
		root, options.here, options.noDevcontainer = options.role.Folder, true, true
	} else {
		root, inGit = boxProjectRoot()
	}
	home, _ := os.UserHomeDir()
	if root == "" || root == "/" || strings.HasPrefix(home+"/", root+"/") {
		return meta, fmt.Errorf("run hi box in a project folder, not in %s: the box gets the whole folder", firstNonEmpty(root, "/"))
	}
	var devcontainer *boxDevcontainer
	if !options.untrusted && !options.noDevcontainer {
		if devcontainer, err = readBoxDevcontainer(root); err != nil {
			return meta, err
		}
	}
	if devcontainer != nil && len(devcontainer.ignored) > 0 {
		fmt.Fprintf(stdout, "Ignoring %s from %s: they run on the host or widen the box.\n", strings.Join(devcontainer.ignored, ", "), filepath.Base(devcontainer.path))
	}
	var custom boxCustomizations
	if devcontainer != nil {
		custom = devcontainer.Customizations.Hi
	}
	network := firstNonEmpty(options.network, custom.Network, "dev")
	if _, ok := boxPresets[network]; !ok {
		return meta, fmt.Errorf("devcontainer.json asks for network %q; use locked, dev, or open", network)
	}
	// A repository asks for more, and the user grants it, once: an open
	// network is every site, and the team's data is what the org lends.
	if options.network == "" && network == "open" && !boxDomainDecision(root+" (network: open)", []string{"every site (network: open)"}, stdin, stdout) {
		fmt.Fprintln(stdout, "The box gets the dev network instead; --network open gives it every site.")
		network = "dev"
	}
	if !options.data && custom.Data && !boxDomainDecision(root+" (data)", []string{"your team's data, through the server (data: true)"}, stdin, stdout) {
		fmt.Fprintln(stdout, "The box gets no team data; --data gives it.")
		custom.Data = false
	}
	gpu := options.gpu || custom.GPU
	if gpu {
		if _, err := os.Stat("/dev/kfd"); err != nil {
			return meta, errors.New("--gpu needs an AMD GPU with ROCm (/dev/kfd); install it with hi install strix")
		}
	}

	data := options.data || custom.Data

	// Bundles: their skills' files, and the network they need, before
	// anything is made.
	// The project's bundles come first; --bundle adds to them. Their network
	// is asked about like any other bundle's.
	var bundles *bundlePlan
	var bundleHosts []string
	bundleNames := mergeBundleNames(custom.Bundles, options.bundles)
	if len(bundleNames) > 0 {
		if options.image != "" || (devcontainer != nil && (devcontainer.Image != "" || devcontainer.Build.Dockerfile != "")) {
			if len(options.bundles) == 0 {
				return meta, errors.New("the bundles in devcontainer.json build their image on hi's own base image, so they don't go with its image or Dockerfile yet")
			}
			return meta, errors.New("--bundle builds its image on hi's own base image, so it doesn't go with --image or an image from devcontainer.json yet")
		}
		all, err := loadAllBundles(stderr)
		if err != nil {
			return meta, err
		}
		if bundles, err = planBundles(bundleNames, all); err != nil {
			if len(custom.Bundles) > 0 {
				err = fmt.Errorf("%w (devcontainer.json asks for %s)", err, strings.Join(custom.Bundles, ", "))
			}
			return meta, err
		}
		if network, bundleHosts, err = bundles.widen(network, options.allow, stdin, stdout); err != nil {
			return meta, err
		}
	}
	// With or without bundles: the check was among the bundles' lines, so
	// a box with none got the data and an open network.
	if data && network == "open" {
		return meta, errors.New("--data doesn't go with an open network: an agent reading untrusted pages could be told to pass the team's data on; run the data work in a separate box")
	}
	if bundles != nil {
		if err := bundles.fetchSkills(stdout); err != nil {
			return meta, err
		}
	}

	agent := agentKinds[kind]
	prompt := ""
	if agent {
		prompt = strings.Join(options.words, " ")
	}
	name := options.name
	if name == "" {
		name = nextBoxName(filepath.Base(root))
	} else if !boxNamePattern.MatchString(name) {
		return meta, fmt.Errorf("a box name has lowercase letters, digits, and dashes, up to 40: %q", name)
	}
	stateDir := boxStateFile(name)
	if existing, err := loadBoxMeta(name); err == nil {
		// shell in a running box opens another shell there.
		if kind == "shell" && engine.state("hi-box-"+name) == "running" {
			return meta, engine.interactive(stdin, stdout, stderr, "exec", "-it", "hi-box-"+name, "bash")
		}
		return meta, fmt.Errorf("box %s already exists (%s); attach with hi box attach %s, or remove it with hi box rm %s", name, existing.Agent, name, name)
	}
	if err := os.MkdirAll(filepath.Join(stateDir, "home"), 0o700); err != nil {
		return meta, err
	}
	cleanup := func() { os.RemoveAll(stateDir) }

	var dataSetup *boxData
	if data {
		if dataSetup, err = prepareBoxData(stateDir); err != nil {
			cleanup()
			return meta, err
		}
	}
	meta = boxMeta{Name: name, Agent: kind, Root: root, Network: network, GPU: gpu, Data: data, Engine: engine.name,
		Created: time.Now().UTC(), Background: agent && prompt != "", Prompt: qClip(prompt), TaskFile: options.taskFile}
	if agent {
		meta.Model, meta.Untrusted, meta.BudgetUSD = options.model, options.untrusted, options.budgetUSD
		meta.NoProjectSettings, meta.Team, meta.Effort, meta.Session = options.noProjectSettings, options.team, options.effort, options.session
		meta.Payer, meta.Role = options.payer, options.role
	}
	// Agents get a worktree in a git repository, and work in place outside
	// one.
	meta.NotGit = !inGit
	useWorktree := (agent && !options.here && inGit) || options.worktree
	var mounts []string
	var gitCommon string
	if inGit {
		gitCommon = boxGit(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	}
	if useWorktree {
		if !inGit {
			cleanup()
			return meta, errors.New("--worktree needs a git repository; without it, the box works in the folder itself")
		}
		meta.Worktree = true
		meta.Branch = firstNonEmpty(options.branch, "hi-box/"+name)
		from := firstNonEmpty(options.from, "HEAD")
		meta.Base = boxGit(root, "rev-parse", from)
		work := filepath.Join(stateDir, "work")
		var out bytes.Buffer
		if err := boxCommand(nil, &out, &out, "git", "-C", root, "worktree", "add", "-q", "-b", meta.Branch, work, from); err != nil {
			cleanup()
			return meta, fmt.Errorf("git worktree add: %s", qFirstLine(out.String(), err.Error()))
		}
		meta.Workdir = work
		meta.GitDir, meta.GitCommon = boxGit(work, "rev-parse", "--absolute-git-dir"), gitCommon
		mounts = append(mounts, work+":"+work)
		if dirty := boxGit(root, "status", "--porcelain"); dirty != "" && options.from == "" {
			fmt.Fprintln(stdout, "Note: the box starts from your last commit; uncommitted changes in the project are not in it.")
		}
	} else if options.role != nil {
		meta.Workdir = "/work"
		mounts = append(mounts, options.role.mounts()...)
	} else {
		meta.Workdir, _ = os.Getwd()
		mounts = append(mounts, root+":"+root)
		if agent {
			if err := saveFolderSnapshot(name, root, stdout); err != nil {
				cleanup()
				return meta, err
			}
		}
	}
	mounts = append(mounts, options.mounts...)
	if gitCommon != "" {
		mounts = append(mounts, gitCommon+":"+gitCommon)
		// The agent may commit, but not plant hooks or change git's settings,
		// in the project's git folder or a submodule's (modules/…), which
		// git on this machine reads too. A missing hooks folder is made
		// first, so the box can't make one.
		for _, gitDir := range boxGitDirs(gitCommon) {
			os.MkdirAll(filepath.Join(gitDir, "hooks"), 0o755)
			for _, part := range []string{"hooks", "config"} {
				if _, err := os.Stat(filepath.Join(gitDir, part)); err == nil {
					mounts = append(mounts, filepath.Join(gitDir, part)+":"+filepath.Join(gitDir, part)+":ro")
				}
			}
		}
	}

	// The allowlist: the preset, the project's domains once allowed, and
	// --allow.
	hosts := boxPresetHosts(network)
	if len(custom.Domains) > 0 && boxDomainDecision(root, custom.Domains, stdin, stdout) {
		hosts = append(hosts, custom.Domains...)
	}
	if options.role == nil {
		hosts = append(hosts, agentHosts[kind]...)
	}
	hosts = append(hosts, options.allow...)
	hosts = append(hosts, bundleHosts...)
	if data {
		hosts = append(hosts, boxDataHosts...)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "allow"), []byte(strings.Join(hosts, "\n")+"\n"), 0o600); err != nil {
		cleanup()
		return meta, err
	}

	baseImage, err := engine.ensureBaseImage(stdout, stderr)
	if err != nil {
		removeBoxWorktree(meta, true)
		cleanup()
		return meta, err
	}
	meta.Image = baseImage
	imageCached := false
	switch {
	case bundles != nil:
		if meta.Image, imageCached, err = bundles.ensureImage(engine, baseImage, stdout, stderr); err != nil {
			removeBoxWorktree(meta, true)
			cleanup()
			return meta, err
		}
		meta.Bundles, meta.Skills = bundles.bundleNames(), bundles.skillNames()
	case options.image != "":
		meta.Image = options.image
	case devcontainer != nil && devcontainer.Image != "":
		meta.Image = devcontainer.Image
	case devcontainer != nil && devcontainer.Build.Dockerfile != "":
		dir := filepath.Dir(devcontainer.path)
		context := filepath.Join(dir, firstNonEmpty(devcontainer.Build.Context, "."))
		dockerfile := filepath.Join(dir, devcontainer.Build.Dockerfile)
		// The image is built on this machine from the project's own files:
		// a context of ../.. would put the home folder in it.
		for _, path := range []string{context, dockerfile} {
			if !boxInside(path, root) {
				removeBoxWorktree(meta, true)
				cleanup()
				return meta, fmt.Errorf("devcontainer.json builds from %s, outside the project; hi builds only from the project's own files", path)
			}
		}
		if meta.Image, err = engine.ensureProjectImage(dockerfile, context, devcontainer.Build.Args, stdout, stderr); err != nil {
			removeBoxWorktree(meta, true)
			cleanup()
			return meta, err
		}
	}

	fail := func(err error) error {
		teardownBox(engine, meta)
		removeBoxWorktree(meta, true)
		cleanup()
		return err
	}
	if err := startBoxNetwork(engine, &meta, stateDir, kind, dataSetup); err != nil {
		return meta, fail(err)
	}

	run := []string{"run", "--name", "hi-box-" + name, "--hostname", name, "--network", "hi-box-" + name, "--dns", "127.0.0.1"}
	switch {
	case meta.Background:
		run = append(run, "-d")
	case isTerminal(stdin):
		run = append(run, "-it")
	default:
		run = append(run, "-i")
	}
	run = append(run, engine.userArgs()...)
	run = append(run, boxHardening(options.memory)...)
	if gpu {
		run = append(run, engine.gpuArgs()...)
	}
	homeDir := filepath.Join(stateDir, "home")
	run = append(run, "-v", homeDir+":/box/home", "-e", "HOME=/box/home", "-w", meta.Workdir)
	for _, mount := range mounts {
		run = append(run, "-v", mount)
	}
	proxy := fmt.Sprintf("http://%s:%d", meta.ProxyIP, boxProxyPort)
	env := map[string]string{
		"HTTPS_PROXY": proxy, "HTTP_PROXY": proxy, "https_proxy": proxy, "http_proxy": proxy,
		"NO_PROXY": boxNoProxy + "," + meta.ProxyIP, "no_proxy": boxNoProxy + "," + meta.ProxyIP,
		"HI_BOX": name, "PATH": "/opt/codex/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
	}
	if meta.Payer != nil && meta.Payer.Gate != "" {
		// A build in Chat: what its coder makes with AI models goes through
		// the gate (box_payer.go).
		env["OPENROUTER_BASE_URL"] = fmt.Sprintf("http://%s:%d%s", meta.ProxyIP, boxInjectPort, boxMakePath)
		env["OPENROUTER_API_KEY"] = boxClaudePlacehold
	}
	if bundles != nil {
		// The bundle image's tools come first. Chrome ignores HTTPS_PROXY,
		// so agent-browser passes the proxy to it.
		env["PATH"] = "/opt/hi/venv/bin:/opt/hi/npm/bin:/opt/hi/bin:" + env["PATH"]
		if bundles.chrome {
			env["AGENT_BROWSER_PROXY"] = proxy
			env["AGENT_BROWSER_PROXY_BYPASS"] = "localhost,127.0.0.1"
		}
		if err := bundles.installSkills(homeDir); err != nil {
			return meta, fail(err)
		}
	}
	if data {
		// hf and huggingface_hub reach the server through the proxy's data
		// listener, which puts the hi data token in place of this one.
		env["HF_ENDPOINT"] = fmt.Sprintf("http://%s:%d", meta.ProxyIP, boxDataPort)
		env["HF_TOKEN"] = boxClaudePlacehold
	}
	for _, key := range []string{"name", "email"} {
		if options.role != nil {
			break
		}
		if value := boxGit(root, "config", "user."+key); value != "" {
			upper := strings.ToUpper(key)
			env["GIT_AUTHOR_"+upper], env["GIT_COMMITTER_"+upper] = value, value
		}
	}
	if devcontainer != nil {
		for key, value := range devcontainer.ContainerEnv {
			env[key] = value
		}
	}
	var command []string
	switch kind {
	case "shell":
		command = []string{"bash"}
	case "run":
		command = options.words
	default:
		command, err = agentBoxSetup(kind, prompt, meta, homeDir, &run, env)
		if err == nil && (options.check != "" || options.score != "") && prompt != "" {
			command = bestOfBoxCommand(command, options.maxTime, options.score != "")
			env["HI_CHECK"], env["HI_SCORE"] = options.check, options.score
			if options.scoreMax > 0 {
				env["HI_SCORE_MAX"] = strconv.Itoa(int(options.scoreMax / time.Second))
			}
		} else if err == nil && options.maxTime > 0 && prompt != "" {
			command = agentTimedCommand(command, options.maxTime)
		}
	}
	if err != nil {
		return meta, fail(err)
	}
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		run = append(run, "-e", key+"="+env[key])
	}
	run = append(run, meta.Image)
	if post := devcontainer.postCreate(); post != "" {
		run = append(run, "sh", "-c", post+` && exec "$@"`, "sh")
	}
	run = append(run, command...)

	if err := saveBoxMeta(meta); err != nil {
		return meta, fail(err)
	}
	if bundles != nil {
		bundles.printPlan(meta.Image, imageCached, network, stdout)
	}
	describeBox(meta, gpu, stdout)
	if meta.Background {
		if _, err := engine.output(run...); err != nil {
			return meta, fail(err)
		}
		return meta, nil
	}
	err = engine.interactive(stdin, stdout, stderr, run...)
	engine.output("stop", "-t", "2", "hi-box-"+name+"-proxy")
	syncCodexAuth(meta)
	switch kind {
	case "run":
		// Pass the command's own status on.
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return meta, exitStatusError{code: exitErr.ExitCode(), message: fmt.Sprintf("the command exited with status %d", exitErr.ExitCode())}
		}
	default:
		fmt.Fprintf(stdout, "\nBox %s has stopped. hi box diff %s shows its work; hi box rm %s removes it.\n", name, name, name)
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return meta, nil // the agent or shell's own exit status
		}
		return meta, err
	}
	return meta, nil
}

// boxHostBinary resolves an installed agent to its real file.
func boxHostBinary(name string) (string, error) {
	path, err := boxLookPath(name)
	if err != nil {
		home, _ := os.UserHomeDir()
		path = filepath.Join(home, ".local", "bin", name)
		if _, statErr := os.Stat(path); statErr != nil {
			return "", err
		}
	}
	return filepath.EvalSymlinks(path)
}

// startBoxNetwork creates the box's internal network and starts its proxy,
// which is also on a normal network.
func startBoxNetwork(engine boxEngine, meta *boxMeta, stateDir string, kind string, data *boxData) error {
	network := "hi-box-" + meta.Name
	hash := fnv.New32a()
	hash.Write([]byte(meta.Name))
	var lastErr error
	for attempt := uint32(0); attempt < 40; attempt++ {
		third := (hash.Sum32()+attempt*37)%250 + 1
		subnet := fmt.Sprintf("10.234.%d.0/24", third)
		args := []string{"network", "create", "--internal", "--subnet", subnet}
		if engine.name == "podman" {
			args = append(args, "--disable-dns")
		}
		if _, lastErr = engine.output(append(args, network)...); lastErr == nil {
			meta.ProxyIP = fmt.Sprintf("10.234.%d.2", third)
			break
		}
	}
	if meta.ProxyIP == "" {
		return fmt.Errorf("could not create the box's network: %w", lastErr)
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	proxy := "hi-box-" + meta.Name + "-proxy"
	args := []string{"create", "--name", proxy, "--network", network, "--ip", meta.ProxyIP}
	args = append(args, engine.userArgs()...)
	args = append(args, "--cap-drop=ALL", "--security-opt", "no-new-privileges", "--memory", "256m",
		"-v", executable+":/usr/local/bin/hi:ro", "-v", stateDir+":/state")
	secret := "-"
	switch kind {
	case "claude":
		payer, err := agentPayer(*meta)
		if err != nil {
			return err
		}
		machine := ""
		if payer == nil || payer.Provider == appProviderClaude {
			// This machine's sign-in, after the payer's own when it has one.
			source, err := boxClaudeSecret()
			if err == nil {
				args = append(args, "-v", source+":/secrets/claude:ro")
				machine = "/secrets/claude"
			} else if payer == nil {
				return err
			}
		}
		secret = machine
		if payer != nil {
			if args, secret, err = payer.proxyArgs(*meta, args, machine); err != nil {
				return err
			}
		}
	case "codex":
		// With a payer, its models are asked through the proxy, and no
		// sign-in is in the box.
		payer, err := agentPayer(*meta)
		if err != nil {
			return err
		}
		if payer != nil {
			if args, secret, err = payer.proxyArgs(*meta, args, ""); err != nil {
				return err
			}
		}
	case "agy":
		// Only the proxy sees the Gemini API key, for gemini-api.
		if _, ok := geminiReady(); ok {
			args = append(args, "-v", geminiKeyPath()+":/secrets/gemini:ro")
			secret = "gemini:/secrets/gemini"
		}
	case "hermes":
		if meta.Role != nil {
			// All that it asks goes to the gate.
			args = append(args, "-v", meta.Payer.Gate+":"+boxGateDir, "-e", boxGateEnv+"="+boxGateDir+"/gate.sock")
			secret = boxGateOnly
			break
		}
		// Only the proxy sees Hermes' .env, and takes only the OpenRouter
		// key from it.
		args = append(args, "-v", hermesEnvPath()+":/secrets/hermes.env:ro")
		secret = "openrouter:/secrets/hermes.env"
	}
	if keys, ok := strings.CutPrefix(kind, "team:"); ok {
		// A team's own OpenRouter key comes first, then this machine's,
		// when Hermes here has a .env.
		args = append(args, "-v", keys+":/secrets/team:ro")
		secret = "openrouter:/secrets/team/openrouter.env"
		if fileExists(hermesEnvPath()) {
			args = append(args, "-v", hermesEnvPath()+":/secrets/hermes.env:ro")
			secret += ",/secrets/hermes.env"
		}
		// And the lead's Slack tokens, when hi put them there, and the
		// team's ChatGPT access token, when it has roles on ChatGPT.
		args = append(args, "-e", boxSlackKeysEnv+"=/secrets/team", "-e", boxChatGPTEnv+"=/secrets/team/"+appChatGPTKeyFile, "-e", boxOriginatorEnv+"=hermes-agent",
			"-e", boxWhoEnv+"=lead")
	}
	if team, ok := strings.CutPrefix(kind, "dev:"); ok {
		// A team's dev box: Claude Code and Codex on the team's sign-ins.
		var err error
		if args, secret, err = appDevProxyArgs(team, args); err != nil {
			return err
		}
		// Its DNS, on port 53, and MongoDB's port (box_proxy_tls.go).
		args = append(args, "--sysctl", "net.ipv4.ip_unprivileged_port_start=53",
			"-e", boxSelfEnv+"="+meta.ProxyIP, "-e", boxTLSPortsEnv+"="+boxDatabasePorts)
	}
	if data != nil && data.address != "" {
		// The server's name may resolve only on the host, through NetBird.
		args = append(args, "--add-host", data.host+":"+data.address)
	}
	args = append(args, boxBaseImage(), "/usr/local/bin/hi", "box", "__proxy", "/state/allow", "/state/network.log", secret)
	if data != nil {
		args = append(args, "/state/"+boxDataTokenFile, data.upstream)
	}
	if _, err := engine.output(args...); err != nil {
		return err
	}
	if _, err := engine.output("network", "connect", engine.defaultNetwork(), proxy); err != nil {
		return err
	}
	_, err = engine.output("start", proxy)
	return err
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func describeBox(meta boxMeta, gpu bool, stdout io.Writer) {
	where := meta.Workdir
	switch {
	case meta.Worktree:
		where = fmt.Sprintf("%s (branch %s)", meta.Workdir, meta.Branch)
	case agentKinds[meta.Agent] && meta.NotGit:
		where += " (not a git repository: it works in place)"
	case agentKinds[meta.Agent]:
		where += " (it works in place)"
	}
	parts := []string{fmt.Sprintf("network %s", meta.Network)}
	if meta.Model != "" {
		parts = append([]string{"model " + meta.Model}, parts...)
	}
	if meta.Data {
		parts = append(parts, "hi data through the server")
	}
	if gpu {
		parts = append(parts, "GPU: shares the host kernel and GPU driver")
	}
	fmt.Fprintf(stdout, "Box %s: %s in %s, %s.\n", meta.Name, meta.Agent, where, strings.Join(parts, ", "))
}

// boxProjectRoot is the git repository's root, or the current folder.
func boxProjectRoot() (string, bool) {
	if root := boxGit(".", "rev-parse", "--show-toplevel"); root != "" {
		return root, true
	}
	wd, _ := os.Getwd()
	return wd, false
}

// boxInside says path is root or under it, links followed.
func boxInside(path, root string) bool {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(base, resolved)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

// boxGitDirs are a repository's git folder and its submodules' (each a
// folder under modules/ with a config of its own, nested as submodules
// nest).
func boxGitDirs(gitCommon string) []string {
	dirs := []string{gitCommon}
	filepath.WalkDir(filepath.Join(gitCommon, "modules"), func(path string, entry os.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			return nil
		}
		if info, err := os.Lstat(filepath.Join(path, "config")); err == nil && info.Mode().IsRegular() && fileExists(filepath.Join(path, "HEAD")) {
			dirs = append(dirs, path)
		}
		return nil
	})
	return dirs
}

// boxWorktreeClean says a box's worktree has nothing uncommitted. A git
// that fails to say, such as on a worktree whose project moved, isn't
// clean: boxGit's "" for a failure read as no changes, and rm removed the
// work.
func boxWorktreeClean(meta boxMeta) bool {
	var out bytes.Buffer
	if err := boxWorkGitTo(meta, &out, "status", "--porcelain"); err != nil {
		return false
	}
	return strings.TrimSpace(out.String()) == ""
}

// boxWorkGit is boxGit in a box's worktree, which the box can write in. A
// git that looks for its settings there finds the box's: a .git, or a
// commondir, that leads to a folder with a config of the box's own, whose
// core.fsmonitor or filter is a command that git runs, on this machine. So
// git is told where the project's git folder is, whose config the box
// can't write, and looks into no repository inside the worktree.
func boxWorkGit(meta boxMeta, args ...string) string {
	var out bytes.Buffer
	if err := boxWorkGitTo(meta, &out, args...); err != nil {
		return ""
	}
	return strings.TrimSpace(out.String())
}

func boxWorkGitTo(meta boxMeta, out io.Writer, args ...string) error {
	all := []string{"-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "core.quotePath=false", args[0]}
	if args[0] == "status" || args[0] == "diff" {
		all = append(all, "--ignore-submodules=dirty")
	}
	all = append(all, args[1:]...)
	if meta.GitDir == "" || meta.GitCommon == "" {
		// A box from before hi kept them.
		return boxCommand(nil, out, io.Discard, "git", append([]string{"-C", meta.Workdir}, all...)...)
	}
	command := exec.Command("git", append([]string{"-C", meta.Workdir}, all...)...)
	command.Env = append(os.Environ(), "GIT_DIR="+meta.GitDir, "GIT_COMMON_DIR="+meta.GitCommon, "GIT_WORK_TREE="+meta.Workdir)
	command.Stdout = out
	return command.Run()
}

func boxGit(dir string, args ...string) string {
	var out bytes.Buffer
	if err := boxCommand(nil, &out, io.Discard, "git", append([]string{"-C", dir}, args...)...); err != nil {
		return ""
	}
	return strings.TrimSpace(out.String())
}

func nextBoxName(project string) string {
	base := strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(project), "-"), "-")
	if base == "" {
		base = "box"
	}
	if len(base) > 30 {
		base = base[:30]
	}
	for n := 1; ; n++ {
		name := fmt.Sprintf("%s-%d", base, n)
		if !fileExists(boxStateFile(name)) {
			return name
		}
	}
}

func saveBoxMeta(meta boxMeta) error {
	return writeJSONFile(boxStateFile(meta.Name, "box.json"), meta, 0o600)
}

func loadBoxMeta(name string) (boxMeta, error) {
	var meta boxMeta
	data, err := os.ReadFile(boxStateFile(name, "box.json"))
	if err != nil {
		return meta, fmt.Errorf("no box named %s; hi box ls lists them", name)
	}
	return meta, json.Unmarshal(data, &meta)
}

// withBox runs an action on the box named in the arguments.
func withBox(options boxOptions, action func(boxEngine, boxMeta) error) error {
	if len(options.words) != 1 {
		return usageError{"name one box; hi box ls lists them"}
	}
	meta, err := loadBoxMeta(options.words[0])
	if err != nil {
		return err
	}
	engine := boxEngine{name: meta.Engine}
	if engine.bin, err = boxLookPath(meta.Engine); err != nil {
		return fmt.Errorf("%s made this box but is not installed now", meta.Engine)
	}
	return action(engine, meta)
}
