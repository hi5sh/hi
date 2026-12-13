package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// A team's long-term memory is Hindsight: a server in a container of its
// own on the team's network, with its database in the team's memory/
// folder, and Hermes' hindsight plugin in the lead, which keeps every turn
// there and recalls what matters before each one. Hermes' built-in memory
// is a small notepad; Hindsight holds the facts, people, and decisions of
// the whole channel and finds them by meaning.
//
// The server's model calls go through the team's proxy, which adds the
// OpenRouter key, so no key enters a container; its embeddings and
// reranking run in the container. The plugin is the one Hermes' catalog
// pins, and its one client library is installed once on this machine and
// mounted read-only, so the lead's box installs nothing.

// The version, the image and the search models: app_memory_hindsight.go.
const (
	appHindsightAiohttpRetry = "aiohttp-retry==2.9.1"
	appHindsightPort         = 8888
	appHindsightHostIP       = 200 // the server's address on the team's /24
	appHindsightPlugin       = "hindsight"
	appHindsightReady        = 5 * time.Minute
)

// appMemoryOn says whether the team uses Hindsight; team.json's
// "memory": "off" leaves the lead with Hermes' built-in memory alone.
func appMemoryOn(config appConfig) bool { return config.Memory != "off" }

func appMemoryContainer(team string) string { return "hi-box-app-" + team + "-memory" }

// appMemoryIP is the server's address: the proxy's /24, at .200.
func appMemoryIP(proxyIP string) string {
	return proxyIP[:strings.LastIndex(proxyIP, ".")+1] + fmt.Sprint(appHindsightHostIP)
}

func hiShareDir() string {
	base, _ := xdgData()
	return filepath.Join(base, "hi")
}

// appHindsightSite installs the plugin's client library, once per
// machine, in a folder of its own: Hermes' Python has everything else it
// needs.
func appHindsightSite(runtime hermesRuntime) (string, error) {
	return appHindsightSiteFor(runtime, appHindsightVersion())
}

// appHindsightSiteFor is the client library of one Hindsight version.
func appHindsightSiteFor(runtime hermesRuntime, version string) (string, error) {
	site := filepath.Join(hiShareDir(), "hindsight-client-"+version)
	if fileExists(filepath.Join(site, "hindsight_client")) {
		return site, nil
	}
	// The apps start at once after an update: one installs, the others
	// wait and find it there. Without the lock they shared the .part
	// folder, and one's rename failed, or removed what another had
	// mounted.
	if err := os.MkdirAll(hiShareDir(), 0o700); err != nil {
		return "", err
	}
	unlock, err := lockFile(site + ".lock")
	if err != nil {
		return "", err
	}
	defer unlock()
	if fileExists(filepath.Join(site, "hindsight_client")) {
		return site, nil
	}
	python := runtime.Command[0]
	partial := site + ".part"
	os.RemoveAll(partial)
	out, err := exec.Command(python, "-m", "pip", "install", "--quiet", "--disable-pip-version-check", "--no-deps",
		"--target", partial, "hindsight-client=="+version, appHindsightAiohttpRetry).CombinedOutput()
	if err != nil {
		os.RemoveAll(partial)
		return "", fmt.Errorf("installing Hindsight's client: %s", qFirstLine(strings.TrimSpace(string(out)), err.Error()))
	}
	os.RemoveAll(site)
	return site, os.Rename(partial, site)
}

// appHindsightCatalog is the plugin as Hermes' catalog pins it.
type appHindsightCatalog struct{ Repo, SHA, Subdir string }

func readAppHindsightCatalog() (appHindsightCatalog, error) {
	var catalog appHindsightCatalog
	data, err := os.ReadFile(filepath.Join(hermesInstallDir(), "plugin-catalog", appHindsightPlugin+".yaml"))
	if err != nil {
		return catalog, fmt.Errorf("this Hermes has no hindsight plugin in its catalog: %w", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		key, value, ok := strings.Cut(line, ":")
		value = strings.Trim(strings.TrimSpace(value), `"`)
		switch {
		case !ok:
		case key == "repo":
			catalog.Repo = value
		case key == "sha":
			catalog.SHA = value
		case key == "subdir":
			catalog.Subdir = value
		}
	}
	if catalog.Repo == "" || len(catalog.SHA) != 40 {
		return catalog, fmt.Errorf("Hermes' catalog entry for hindsight has no repository and commit")
	}
	return catalog, nil
}

// appInstallHindsightPlugin puts the plugin in the lead's Hermes home, at
// the commit Hermes' catalog pins, unless that commit is there already.
func appInstallHindsightPlugin(lead string) error {
	catalog, err := readAppHindsightCatalog()
	if err != nil {
		return err
	}
	target := filepath.Join(lead, "plugins", appHindsightPlugin)
	stamp := filepath.Join(target, ".hermes-catalog.json")
	var installed struct {
		SHA string `json:"sha"`
	}
	if data, err := os.ReadFile(stamp); err == nil && json.Unmarshal(data, &installed) == nil && installed.SHA == catalog.SHA {
		return nil
	}
	// One download per commit on this machine; each team copies it.
	cache := filepath.Join(hiShareDir(), "hindsight-plugin-"+catalog.SHA[:12])
	if !fileExists(filepath.Join(cache, "plugin.yaml")) {
		checkout := cache + ".git"
		os.RemoveAll(checkout)
		for _, args := range [][]string{
			{"init", "-q", checkout},
			{"-C", checkout, "remote", "add", "origin", catalog.Repo},
			{"-C", checkout, "sparse-checkout", "set", firstNonEmpty(catalog.Subdir, ".")},
			{"-C", checkout, "fetch", "-q", "--depth", "1", "--filter=blob:none", "origin", catalog.SHA},
			{"-C", checkout, "checkout", "-q", "FETCH_HEAD"},
		} {
			if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
				os.RemoveAll(checkout)
				return fmt.Errorf("downloading Hermes' hindsight plugin: git %s: %s", args[len(args)-1], qFirstLine(strings.TrimSpace(string(out)), err.Error()))
			}
		}
		os.RemoveAll(cache)
		if err := os.Rename(filepath.Join(checkout, filepath.FromSlash(catalog.Subdir)), cache); err != nil {
			return err
		}
		os.RemoveAll(checkout)
	}
	os.RemoveAll(target)
	// A new team's lead has no plugins folder yet.
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if out, err := exec.Command("cp", "-a", cache, target).CombinedOutput(); err != nil {
		return fmt.Errorf("copying the hindsight plugin: %s", strings.TrimSpace(string(out)))
	}
	data, _ := json.MarshalIndent(map[string]string{"catalog_name": appHindsightPlugin, "repo": catalog.Repo, "sha": catalog.SHA,
		"tier": "community", "installed_at": time.Now().UTC().Format(time.RFC3339)}, "", "  ")
	return os.WriteFile(stamp, append(data, '\n'), 0o644)
}

// writeAppHindsightConfig points the plugin at the team's server, with a
// memory bank named after the team as it was made (appConfig.madeAs).
func writeAppHindsightConfig(lead, team, bank, memoryIP string) error {
	dir := filepath.Join(lead, "hindsight")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	settings := map[string]any{}
	readJSONFile(filepath.Join(dir, "config.json"), &settings) // the lead's own tuning stays
	settings["mode"] = "local_external"
	settings["api_url"] = fmt.Sprintf("http://%s:%d", memoryIP, appHindsightPort)
	settings["bank_id"] = "team-" + bank
	// Its "recalled N memories" and "saving to memory" lines are for
	// developers, not the people in the channel.
	settings["recall_indicator"] = false
	settings["retain_indicator"] = false
	delete(settings, "bank_id_template")
	if _, ok := settings["retain_context"]; !ok {
		settings["retain_context"] = appMemoryContext(team)
	}
	data, _ := json.MarshalIndent(settings, "", "  ")
	return os.WriteFile(filepath.Join(dir, "config.json"), append(data, '\n'), 0o600)
}

func appMemoryContext(team string) string {
	return "the " + team + " app's Slack channel: the people, and the app's lead"
}

// appPrepareMemory readies everything the lead's memory needs before the
// team starts: the image, the client library, and the plugin. Any failure
// leaves the team on Hermes' built-in memory, with a line in the journal.
func appPrepareMemory(engine boxEngine, config appConfig, runtime hermesRuntime, stderr io.Writer) (site string, ok bool) {
	if !appMemoryOn(config) {
		return "", false
	}
	fail := func(err error) (string, bool) {
		fmt.Fprintf(stderr, "hi: the lead's long-term memory (Hindsight) is off this time: %v\n", err)
		return "", false
	}
	image := appHindsightImage()
	if _, err := engine.output("image", "exists", image); err != nil {
		fmt.Fprintf(stderr, "hi: downloading Hindsight's image (%s, about 2.2 GB) for the lead's memory\n", image)
		if out, err := engine.output("pull", "-q", image); err != nil {
			return fail(fmt.Errorf("%s pull: %s", engine.name, qFirstLine(strings.TrimSpace(out), err.Error())))
		}
	}
	site, err := appHindsightSite(runtime)
	if err != nil {
		return fail(err)
	}
	if err := appInstallHindsightPlugin(filepath.Join(appDir(config.Name), "lead")); err != nil {
		return fail(err)
	}
	return site, true
}

// appMemoryModel is the model Hindsight keeps the app's memory with, by
// chat completions on OpenRouter: the app's memory_model, else the
// server's (Server → Models on the admin page, server_models.go), whose
// default is z-ai/glm-5.3-flash at medium thinking. Never the lead's
// model by default: on team orbit, 2026-10-23, saving and condensing
// memories on openai/gpt-6.1-sol cost about $2 in five hours.
func appMemoryModel(config appConfig) string {
	if config.MemoryModel != "" {
		return config.MemoryModel
	}
	return loadServerModels().Memory.Model
}

// appMemoryLabel is what a memory box was started with: its model and
// thinking, as a label on the box, so a change restarts it
// (appKeepMemoryModel).
func appMemoryLabel(config appConfig) string {
	return appMemoryModel(config) + " " + firstNonEmpty(appMemoryThinking(config), "-")
}

// startAppMemory starts the team's Hindsight server on its network, once
// its folder is moved to the version and the search models it runs
// (appMoveMemory).
func startAppMemory(engine boxEngine, config appConfig, proxyIP string, stderr io.Writer) error {
	data := filepath.Join(appDir(config.Name), "memory")
	if err := os.MkdirAll(data, 0o700); err != nil {
		return err
	}
	// The models first: embedding the facts again needs them, and a box
	// started again after hi agent update finds them there.
	if err := appHindsightModels(engine, appHindsightImage()); err != nil {
		return err
	}
	if err := appMoveMemory(engine, config.Name, data, stderr); err != nil {
		return err
	}
	model := appMemoryModel(config)
	proxy := fmt.Sprintf("http://%s:%d", proxyIP, boxProxyPort)
	run := []string{"run", "-d", "--rm", "--init", "--name", appMemoryContainer(config.Name), "--hostname", config.Name + "-memory",
		"--label", "hi.memory-model=" + appMemoryLabel(config), "--label", "hi.memory-hindsight=" + appHindsightBoxLabel(),
		"--network", "hi-box-app-" + config.Name, "--ip", appMemoryIP(proxyIP), "--dns", "127.0.0.1"}
	run = append(run, engine.userArgs()...)
	run = append(run, boxHardening("4g")...)
	run = append(run, "-v", data+":/home/hindsight/.pg0",
		// The API only: its web console stays off.
		"-e", "HINDSIGHT_ENABLE_CP=false",
		"-e", "HTTPS_PROXY="+proxy, "-e", "HTTP_PROXY="+proxy, "-e", "NO_PROXY="+boxNoProxy+","+proxyIP,
		"-e", "HINDSIGHT_API_LLM_PROVIDER=openai",
		"-e", fmt.Sprintf("HINDSIGHT_API_LLM_BASE_URL=http://%s:%d/api/v1", proxyIP, boxInjectPort),
		"-e", "HINDSIGHT_API_LLM_API_KEY="+boxClaudePlacehold)
	run = append(run, appHindsightEnv()...)
	if model != "" {
		run = append(run, "-e", "HINDSIGHT_API_LLM_MODEL="+model)
	}
	// How much it thinks: storing, consolidating and reflecting alike.
	if thinking := appMemoryThinking(config); thinking != "" {
		run = append(run, "-e", "HINDSIGHT_API_LLM_REASONING_EFFORT="+thinking)
	}
	run = append(run, appHindsightImage())
	if out, err := engine.output(run...); err != nil {
		return fmt.Errorf("%s run: %s", engine.name, qFirstLine(strings.TrimSpace(out), err.Error()))
	}
	return nil
}

// appWaitMemory waits until the server answers, which takes a minute or
// so on its first start, while it sets up its database.
func appWaitMemory(engine boxEngine, team string) error {
	deadline := time.Now().Add(appHindsightReady)
	for {
		out, err := engine.output("exec", appMemoryContainer(team), "python", "-c",
			fmt.Sprintf("import urllib.request; urllib.request.urlopen('http://127.0.0.1:%d/health', timeout=3)", appHindsightPort))
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			logs := engine.lastLines(appMemoryContainer(team), 5)
			return fmt.Errorf("Hindsight didn't answer within %s: %s", appHindsightReady, qFirstLine(strings.TrimSpace(logs), qFirstLine(out, err.Error())))
		}
		time.Sleep(3 * time.Second)
	}
}

// appKeepMemoryModel looks at the app's memory box every minute
// (appCheckMemory): what it stores is on disk, and a box started again is
// back in a minute or so.
func appKeepMemoryModel(done <-chan struct{}, engine boxEngine, team, proxyIP string, stderr io.Writer) {
	for {
		select {
		case <-done:
			return
		case <-time.After(time.Minute):
		}
		appCheckMemory(engine, team, proxyIP, stderr)
	}
}

// appCheckMemory is one look at the memory box: it is started again when
// it is gone (it runs with --rm, so one that stopped or never started
// leaves nothing), and when its model or thinking changed.
func appCheckMemory(engine boxEngine, team, proxyIP string, stderr io.Writer) {
	config, err := loadApp(team)
	if err != nil || !appMemoryOn(config) {
		return
	}
	want := appMemoryLabel(config) + "|" + appHindsightBoxLabel()
	out, err := engine.output("container", "inspect", "--format", `{{index .Config.Labels "hi.memory-model"}}|{{index .Config.Labels "hi.memory-hindsight"}}`, appMemoryContainer(team))
	gone := err != nil && strings.Contains(strings.ToLower(err.Error()), "no such")
	switch {
	case gone:
		fmt.Fprintln(stderr, "hi: the memory box is gone; starting it again")
	case err != nil || strings.TrimSpace(out) == want:
		return // the engine didn't answer, or all is as it should be
	default:
		fmt.Fprintf(stderr, "hi: the memory runs with %s now; starting it again\n", strings.ReplaceAll(want, "|", ", Hindsight "))
		engine.output("stop", "-t", "20", appMemoryContainer(team))
	}
	engine.output("rm", "-f", appMemoryContainer(team))
	if err := startAppMemory(engine, config, proxyIP, stderr); err != nil {
		fmt.Fprintf(stderr, "hi: starting the memory again: %v\n", err)
		return
	}
	if err := appWaitMemory(engine, team); err != nil {
		fmt.Fprintf(stderr, "hi: the memory after its start: %v\n", err)
	}
}
