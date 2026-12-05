package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// hi team __serve runs one team in the foreground, under systemd: the
// lead's box with Hermes' Slack gateway, its proxy, and the broker. When
// the lead stops, so does serve, and systemd starts it again.

// appLeadHosts is the lead's allowlist: any site, so it can read the
// links people give it. The box is still its boundary: no credentials, and
// its model calls go through the proxy's token listener.
var appLeadHosts = []string{"*"}

// appTrustInBox is where the lead's box sees the CA bundle it trusts.
const appTrustInBox = "/box/trust"

func appServe(name string, stdout, stderr io.Writer) error {
	config, err := loadApp(name)
	if err != nil {
		return err
	}
	if err := appNeedsServer(name); err != nil {
		return err
	}
	appWaitForVault(config, stderr)
	if vaultExists() {
		for _, f := range []secretFile{appSecretsSecret(name), appSnapshotKeySecret(name)} {
			if _, err := moveSecretFile(f); err != nil {
				fmt.Fprintf(stderr, "hi: %v\n", err)
			}
		}
	}
	if err := moveAppHeartbeat(name); err != nil {
		fmt.Fprintf(stderr, "hi: the heartbeat's move to app.json: %v\n", err)
	}
	secrets, err := loadAppSecrets(name)
	if err != nil {
		return fmt.Errorf("the app's Slack tokens: %w", err)
	}
	if secrets.LeadAPIKey == "" {
		secrets.LeadAPIKey = netExposeKey() + netExposeKey()
		if err := saveAppSecrets(name, secrets); err != nil {
			return err
		}
	}
	if err := appSyncHelper(config); err != nil {
		return err
	}
	if err := hermesInstalled(); err != nil {
		return err
	}
	if err := appHasOpenRouterKey(name); err != nil {
		return err
	}
	runtime, err := loadHermesRuntime()
	if err != nil {
		return err
	}
	// The lead talks in Slack.
	if runtime, err = hermesWithExtra(runtime, "slack", stderr); err != nil {
		return err
	}
	engine, warning, err := detectBoxEngine()
	if err != nil {
		return err
	}
	if warning != "" {
		fmt.Fprintln(stderr, "hi: "+warning)
	}
	hi, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(hi); err == nil {
		hi = resolved
	}
	dir := appDir(name)
	proxyDir, brokerDir, home := filepath.Join(dir, "run", "proxy"), appBrokerDir(name), filepath.Join(dir, "run", "home")
	specs, err := appPrepareSpecs(config)
	if err != nil {
		return err
	}
	for _, sub := range []string{proxyDir, brokerDir, home, filepath.Join(dir, "lead"), appTaskDir(name), filepath.Join(appChannelDir(name), "files"), appWebStore(name), appReviewsDir(name), appBrainstormsDir(name), appAgyDir(name)} {
		if err := os.MkdirAll(sub, 0o700); err != nil {
			return err
		}
	}

	meta := boxMeta{Name: "app-" + name, Agent: "hermes", Engine: engine.name, Network: "team", Created: time.Now().UTC()}
	container := "hi-box-" + meta.Name
	// Whatever a crash left behind goes first, the memory server before the
	// network it is on.
	engine.output("rm", "-f", appMemoryContainer(name))
	teardownBox(engine, meta)
	appUnpauseLeftovers(engine, name, stderr)
	memorySite := ""
	leadHosts := appLeadHosts
	if stop := loadAppWatchStop(name); stop.Frozen {
		leadHosts = appLeadFrozenHosts // the freeze holds across a restart
	}
	if err := os.WriteFile(filepath.Join(proxyDir, "allow"), []byte(strings.Join(leadHosts, "\n")+"\n"), 0o600); err != nil {
		return err
	}
	if meta.Image, err = engine.ensureBaseImage(stdout, stderr); err != nil {
		return err
	}
	if err := writeAppKeys(name, secrets); err != nil {
		return err
	}
	if appUsesChatGPT(config) {
		// The lead's first call already has the token; a sign-in that
		// doesn't work sends it to its fallback, and the channel hears.
		if err := prepareAppChatGPT(name, time.Now()); err != nil {
			fmt.Fprintf(stderr, "hi: the app's ChatGPT sign-in: %v\n", err)
		}
	}
	// The lead's box gets placeholders for the Slack tokens, which its
	// proxy swaps for the real ones (box_slack.go).
	trustDir, boxSecrets := filepath.Join(dir, "run", "trust"), secrets
	var sharedChannels []string
	feed := ""
	if appUsesServerSlack(config) {
		sharedChannels = config.appChannels()
		if appOnOpsFeed(config) {
			feed = config.OpsChannel
		}
	}
	swapSlack, err := prepareAppSlackSwap(appKeysDir(name), trustDir, secrets, sharedChannels, feed)
	if err != nil {
		return fmt.Errorf("the lead's Slack tokens: %w", err)
	}
	if swapSlack {
		boxSecrets.SlackBotToken, boxSecrets.SlackAppToken = boxSlackBotPlacehold, boxSlackAppPlacehold
	} else {
		fmt.Fprintln(stderr, "hi: this machine has no CA bundle, so the lead's box holds the real Slack tokens this time")
	}
	if err := startBoxNetwork(engine, &meta, proxyDir, "team:"+appKeysDir(name), nil); err != nil {
		teardownBox(engine, meta)
		return err
	}
	defer teardownBox(engine, meta)

	// The lead's long-term memory: Hindsight on the team's network.
	memoryIP := ""
	if site, ok := appPrepareMemory(engine, config, runtime, stderr); ok {
		if err := startAppMemory(engine, config, meta.ProxyIP); err != nil {
			fmt.Fprintf(stderr, "hi: the lead's long-term memory (Hindsight) is off this time: %v\n", err)
		} else {
			defer engine.output("stop", "-t", "20", appMemoryContainer(name))
			if err := appWaitMemory(engine, name); err != nil {
				fmt.Fprintf(stderr, "hi: the lead's long-term memory (Hindsight) is off this time: %v\n", err)
				engine.output("rm", "-f", appMemoryContainer(name))
			} else {
				memoryIP, memorySite = appMemoryIP(meta.ProxyIP), site
			}
		}
	}
	if err := writeAppLead(config, boxSecrets, meta.ProxyIP, memoryIP); err != nil {
		return err
	}
	if n, err := refreshAppLeadPrompts(filepath.Join(appDir(name), "lead")); err != nil {
		fmt.Fprintf(stderr, "hi: the lead's conversations keep their old SOUL.md until they end: %v\n", err)
	} else if n > 0 {
		fmt.Fprintf(stderr, "hi: %d of the lead's conversations pick up SOUL.md as it is now on their next message.\n", n)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// A new memory model or thinking (Server → Models, or the app's own)
	// starts the memory box again, not the app.
	if memoryIP != "" {
		go appKeepMemoryModel(ctx.Done(), engine, name, meta.ProxyIP, stderr)
	}
	// A deploy the last broker didn't finish gives the old box its
	// workers back.
	clearWorkersYields(name)
	broker := newAppBroker(name, hi)
	appNoteServeStart(name)
	slackChannel := appLiveChannel(config, secrets.SlackBotToken)
	broker.channel = slackChannel
	serveBroker, err := broker.listen(ctx, filepath.Join(brokerDir, appSocketName))
	if err != nil {
		return fmt.Errorf("the broker's socket: %w", err)
	}
	serveHost, err := broker.listenHost(ctx, appHostSocket(name))
	if err != nil {
		return fmt.Errorf("the broker's socket for this machine: %w", err)
	}
	serveDev, err := broker.listenDev(ctx)
	if err != nil {
		return fmt.Errorf("the dev box's socket: %w", err)
	}
	serveWeb, err := broker.listenWeb(ctx)
	if err != nil {
		return fmt.Errorf("the helper's sockets: %w", err)
	}
	serveDevPage, err := broker.listenDevPage(ctx)
	if err != nil {
		return fmt.Errorf("the dev page's sockets: %w", err)
	}
	serveWeb = append(serveWeb, serveDevPage...)
	serveInternal, err := broker.listenInternal(ctx, stderr)
	if err != nil {
		return fmt.Errorf("the internal addresses' sockets: %w", err)
	}
	serveWeb = append(serveWeb, serveInternal...)
	leadAPI := filepath.Join(brokerDir, appLeadAPISocket)
	broker.lead = appLeadAPI(leadAPI, secrets.LeadAPIKey)
	// One of hi's sockets that stops serving stops the app: the lead ran
	// on half-working until it ended by itself, and nobody was told. The
	// service starts it again, with all its sockets.
	brokerFailure := appWatchListeners(ctx, append([]func() error{serveBroker, serveHost, serveDev}, serveWeb...), func(err error) {
		fmt.Fprintf(stderr, "hi: one of app %s's sockets stopped serving, so the app starts again: %v\n", name, err)
		for ctx.Err() == nil {
			engine.output("stop", "-t", "20", container)
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second): // the lead's box wasn't up yet
			}
		}
	})
	broker.resume()
	if err := broker.commitSpecs(); err != nil {
		fmt.Fprintf(stderr, "hi: committing the specs: %v\n", err)
	}
	// Both channels' logs: the ops channel's in channel/ops (app_ops.go).
	for _, channel := range config.appChannels() {
		go appWatchChannel(ctx.Done(), name, channel, slackChannel, stderr)
	}
	broker.pollChannel = func() error {
		var failed error
		for _, channel := range config.appChannels() {
			if err := appPollChannel(name, channel, slackChannel, time.Now()); err != nil {
				failed = err
			}
		}
		return failed
	}
	go broker.keepLinks(ctx.Done(), stderr)
	// The team's heartbeat, while it runs (app_heartbeat.go).
	go broker.keepHeartbeat(ctx.Done())
	// The memory of the Slack channels the app records (slack_ingest_memory.go).
	go broker.keepSlackMemory(ctx.Done(), stderr)
	go broker.keepDevPage(ctx.Done(), stderr)
	// One DM for an agent that waits with nobody on the dev page (app_devneeds.go).
	go broker.keepNeedsYou(ctx.Done(), stderr)
	// The chat's queued messages, sent as their agents get free (app_devqueue.go).
	broker.devQueueStop = ctx.Done()
	broker.devQueued.mu.Lock()
	broker.devQueued.load(broker.team)
	if len(broker.devQueued.queues) > 0 {
		broker.devQueueStart()
	}
	broker.devQueued.mu.Unlock()
	go broker.keepHTTPS(ctx.Done(), stderr)
	broker.wakeLead = func(name, prompt, deliver string) error {
		// A job that runs once, in a minute, with the hi-team skill; its
		// answer goes to the thread.
		args := append(append([]string{"exec", container}, runtime.Command...), "cron", "create", "1m", prompt,
			"--name", name, "--repeat", "1", "--skill", "hi-team", "--deliver", deliver, "--failure-deliver", "local")
		if out, err := engine.output(args...); err != nil {
			return fmt.Errorf("%s", qFirstLine(strings.TrimSpace(out), err.Error()))
		}
		return nil
	}
	go broker.startPreview(stderr)
	go broker.keepUpstream(ctx.Done(), stderr)
	go broker.keepPushed(ctx.Done(), stderr)
	go broker.watchJobs(ctx.Done(), stderr)
	go broker.keepWatched(ctx.Done(), stderr)
	go broker.keepSubscriptions(ctx.Done(), stderr)
	go broker.keepDevSites(ctx.Done(), stderr)
	go func() {
		// The owners' dev box keeps running across restarts of the service.
		if err := startAppDev(config, hi, stderr, stderr); err != nil {
			fmt.Fprintf(stderr, "hi: the dev box: %v\n", err)
		}
		// The org server's freeze or pause holds across the restart: the
		// boxes this start made, and the dev box, are held again.
		broker.holdWatchStop(stderr)
		// v2.5.0's production and preview peers: the team's one peer has
		// every address now.
		if engine, _, err := detectBoxEngine(); err == nil {
			stopAppPeers(engine, name)
		}
		keepAppPeer(ctx.Done(), name, hi, stderr)
	}()
	startAppResolver(name, hi, ctx.Done(), stderr)
	go func() {
		if err := broker.serveModels(ctx); err != nil {
			fmt.Fprintf(stderr, "hi: the app's models (OpenRouter) are off this time: %v\n", err)
		}
	}()
	go appEnsureChannelJob(engine, runtime, container, filepath.Join(dir, "lead"), ctx.Done(), stderr)
	go appKeepLeadAPI(engine, container, leadAPI, ctx.Done(), stderr)

	// The lead's output reaches the journal through this process, so the
	// engine keeps no second copy.
	run := []string{"run", "--rm", "--init", "--log-driver", "none", "--name", container, "--hostname", name + "-lead", "--network", "hi-box-" + meta.Name, "--dns", "127.0.0.1"}
	run = append(run, engine.userArgs()...)
	run = append(run, boxHardening("4g")...)
	run = append(run,
		"-v", home+":/box/home",
		"-v", filepath.Join(dir, "lead")+":/box/home/.hermes",
		// The specs are the owners' since hi 2.4: the lead reads them.
		"-v", specs+":/team/specs:ro",
		"-v", filepath.Join(dir, "repo")+":/team/repo:ro",
		// The dev box's clone, as the owners have it: unshipped work, and
		// files they put there for the lead (hi 2.6.332).
		"-v", appLeadDevMount(name)+":/team/dev:ro",
		"-v", appChannelDir(name)+":"+appChannelInBox+":ro",
		"-v", appWebStore(name)+":"+appWebInBox+":ro",
		"-v", appReviewsDir(name)+":/team/reviews:ro",
		"-v", appBrainstormsDir(name)+":/team/brainstorms:ro",
		"-v", appAgyDir(name)+":/team/agy:ro",
		"-v", brokerDir+":/team/run",
		"-v", hi+":/usr/local/bin/hi:ro",
		"-w", "/team")
	if err := hermesMounts(runtime, filepath.Join(dir, "lead"), &run); err != nil {
		return err
	}
	noProxy := boxNoProxy + "," + meta.ProxyIP
	if memorySite != "" {
		run = append(run, "-v", memorySite+":"+memorySite+":ro")
		noProxy += "," + memoryIP
	}
	proxy := fmt.Sprintf("http://%s:%d", meta.ProxyIP, boxProxyPort)
	env := map[string]string{
		"HTTPS_PROXY": proxy, "HTTP_PROXY": proxy, "https_proxy": proxy, "http_proxy": proxy,
		"NO_PROXY": noProxy, "no_proxy": noProxy,
		"HOME": "/box/home", "HERMES_HOME": "/box/home/.hermes", "HI_BOX": meta.Name, "HI_TEAM": name,
		// What people type for the plugin's command: /hi-<app>, or /hi <app>
		// on the server's bot.
		"HI_SLACK_COMMAND": appSlashCommand(name),
		appSocketEnv:       "/team/run/" + appSocketName,
		// The box is the boundary, so Hermes doesn't ask before commands,
		// doesn't install into its home, and keeps its locks in the box.
		"HERMES_YOLO_MODE": "1", "HERMES_DISABLE_LAZY_INSTALLS": "1", "PYTHONDONTWRITEBYTECODE": "1",
		"HERMES_GATEWAY_LOCK_DIR": "/box/home/.locks",
		"PATH":                    "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
	}
	if memorySite != "" {
		// Hindsight's client, beside Hermes' own packages.
		env["PYTHONPATH"] = memorySite
	}
	if swapSlack {
		// The public roots and the CA the proxy speaks to Slack with.
		run = append(run, "-v", trustDir+":"+appTrustInBox+":ro")
		bundle := appTrustInBox + "/" + boxSlackBundle
		for _, key := range []string{"SSL_CERT_FILE", "REQUESTS_CA_BUNDLE", "CURL_CA_BUNDLE", "NODE_EXTRA_CA_CERTS"} {
			env[key] = bundle
		}
	}
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		run = append(run, "-e", key+"="+env[key])
	}
	command := runtime.Command
	if memorySite != "" {
		var ok bool
		if command, ok = hermesWithSite(command, memorySite); !ok {
			fmt.Fprintln(stderr, "hi: Hermes runs in a way hi doesn't know, so the lead may not find Hindsight's client and keep to Hermes' built-in memory")
		}
	}
	if with, ok := hermesWithSlackStatus(command); ok {
		command = with
	}
	run = append(append(run, meta.Image), command...)
	run = append(run, "gateway", "run", "--accept-hooks")

	// systemd stops the team with SIGTERM; the lead gets time to finish
	// what it is saying.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, os.Interrupt)
	defer signal.Stop(signals)
	var stopped atomic.Bool
	go func() {
		if _, ok := <-signals; ok {
			stopped.Store(true)
			// A stop that was asked for: the next start isn't a restart
			// for the watcher (app_watch.go).
			appNoteServeStop(name)
			engine.output("stop", "-t", "20", container)
		}
	}()
	fmt.Fprintf(stdout, "App %s: the lead is starting in %s: %s.\n", name, container, appMemberLabel(appMember{Agent: "hermes", Model: firstNonEmpty(config.Members["lead"].Model, "Hermes' default"),
		Provider: config.Members["lead"].Provider, Fallback: config.Members["lead"].Fallback}))
	err = engine.interactive(nil, stdout, stderr, run...)
	cancel()
	if stopped.Load() {
		fmt.Fprintf(stdout, "App %s stopped.\n", name)
		return nil
	}
	if failure := brokerFailure(); failure != nil {
		return fmt.Errorf("the broker: %w", failure)
	}
	if err == nil {
		err = errors.New("the lead stopped")
	}
	return fmt.Errorf("app %s: %w; systemd starts it again", name, err)
}

// appBrokerDir holds the broker's socket. A socket's path must be short,
// so it lives in the user's runtime folder when there is one.
func appBrokerDir(name string) string {
	if runtime := os.Getenv("XDG_RUNTIME_DIR"); runtime != "" && fileExists(runtime) {
		return filepath.Join(runtime, "hi-app-"+name)
	}
	return filepath.Join(appDir(name), "run", "broker")
}

// appLeadMaxTurns caps the model calls in one turn of the lead's; few
// answers need more than 20. appLeadBudgetWarning has Hermes tell the
// lead once, at 45 of them, to keep what it found before the cap. Both
// were set for google/gemini-3.8-flash: on team orbit, 2026-10-18 to
// 10-20, 11 of 286 turns hit the cap, mostly reading /team/repo/src.
// Re-check them on another model (docs/specs/approved/hi_app_lead_steps.md).
const (
	appLeadMaxTurns      = 60
	appLeadBudgetWarning = 0.75
	// appLeadSilentCall is how many seconds the lead waits for a model
	// call's first word before it retries or falls back.
	appLeadSilentCall = 120
)

// appLeadModelSettings is the model part of the lead's config.yaml. On
// OpenRouter, a custom provider at the team's proxy, which puts the key in.
// On ChatGPT, a named provider at the proxy's ChatGPT route, in the
// Responses API: a plain custom provider would drop codex_responses for
// any host but OpenAI's (both found on gpu1, 2026-10-23). Hermes falls back to the same model on OpenRouter,
// through the proxy too, when ChatGPT refuses: at once for a sign-in that
// doesn't work, after its retries for a limit, back on ChatGPT the next
// turn, or once the plan's limit resets.
func appLeadModelSettings(config appConfig, proxyIP string) string {
	host := readHermesModelConfig(filepath.Join(hermesHome(), "config.yaml"))
	lead := config.Members["lead"]
	openRouter := fmt.Sprintf("http://%s:%d/api/v1", proxyIP, boxInjectPort)
	apiMode := firstNonEmpty(host.APIMode, "chat_completions")
	if appProvider(lead) == appProviderChatGPT {
		return "model:\n  default: " + openAIOnChatGPT(lead.Model) + "\n  provider: custom:hi-chatgpt\n" +
			"providers:\n" +
			fmt.Sprintf("  hi-chatgpt:\n    api: http://%s:%d%s\n    api_key: %s\n    transport: codex_responses\n    discover_models: false\n",
				proxyIP, boxInjectPort, strings.TrimSuffix(chatGPTPath, "/"), boxClaudePlacehold) +
			fmt.Sprintf("  hi-openrouter:\n    api: %s\n    api_key: %s\n    transport: %s\n    discover_models: false\n", openRouter, boxClaudePlacehold, apiMode) +
			// The entry carries its own address and key: without them Hermes
			// looks for an OpenRouter key of its own, which the box hasn't.
			"fallback_providers:\n  - provider: custom:hi-openrouter\n    model: " + appLeadOpenRouterModel(config) + "\n" +
			fmt.Sprintf("    base_url: %s\n    api_key: %s\n    api_mode: %s\n", openRouter, boxClaudePlacehold, apiMode)
	}
	settings := "model:\n"
	if model := openAIOnOpenRouter(firstNonEmpty(lead.Model, host.Default)); model != "" {
		settings += "  default: " + model + "\n"
	}
	return settings + fmt.Sprintf("  provider: custom\n  base_url: %s\n  api_key: %s\n  api_mode: %s\n", openRouter, boxClaudePlacehold, apiMode)
}

// writeAppLead writes what hi owns in the lead's Hermes home on every
// start: its settings, its .env, and the hi-team skill. SOUL.md and the
// memories are the lead's own and are left alone.
func writeAppLead(config appConfig, secrets appSecrets, proxyIP, memoryIP string) error {
	lead := filepath.Join(appDir(config.Name), "lead")
	settings := appLeadModelSettings(config, proxyIP)
	settings += "terminal:\n  backend: local\n  cwd: /team\n"
	settings += "approvals:\n  mode: \"off\"\n"
	settings += "updates:\n  check: false\n"
	// hi-team gives the channel /hi (app_people.go).
	settings += "plugins:\n  auto_update_check_hours: 0\n  enabled:\n    - " + appLeadPlugin + "\n"
	if memoryIP != "" {
		settings += "    - " + appHindsightPlugin + "\n"
		settings += "memory:\n  provider: " + appHindsightPlugin + "\n"
	}
	// No "Hermes is shutting down" or "back online" posts in the channel on
	// every restart of the team.
	settings += "gateway:\n  platforms:\n    slack:\n      gateway_restart_notification: false\n"
	// A DM is one conversation, as in a chat app, not a thread per message.
	settings += "      dm_top_level_threads_as_sessions: false\n"
	// A scheduled job's message is just its text, without Hermes' "Cronjob
	// Response" heading and "To stop or manage this job" line.
	settings += "cron:\n  wrap_response: false\n"
	// The web tools from the providers that need no key, Exa first and
	// then Parallel, Firecrawl, and Keenable when one fails: they search
	// and read pages. Left to itself Hermes picks DuckDuckGo, which can't
	// read a page, so the lead couldn't read the docs it found (team
	// quarry, 2026-10-26).
	settings += "web:\n  backend: exa\n"
	// The app's own tools, from its /mcp, on production (those that only
	// read) and on the preview (app_mcp.go). Hermes passes a server only
	// the environment it's given, so the bridge is told the broker's socket.
	settings += "mcp_servers:\n"
	for _, server := range []struct{ name, slot string }{{"app", appSlotProduction}, {"app_preview", appSlotPreview}} {
		settings += fmt.Sprintf("  %s:\n    command: hi\n    args: [app, mcp, %s]\n    env:\n      %s: /team/run/%s\n    tools:\n      resources: false\n      prompts: false\n",
			server.name, server.slot, appSocketEnv, appSocketName)
	}
	// No "Interrupting current task" reply, with its /busy tip, when someone
	// writes while the lead is working: the lead still takes the message.
	// Slack's thinking indicator names what the lead does, without the
	// paths and commands, which the channel has no use for.
	// No "💾 Self-improvement review: Skill … patched" after a turn: the
	// review still runs and saves what it learned, but the people in the
	// thread have no use for the notice (team orbit, 2026-10-24).
	settings += "display:\n  busy_ack_enabled: false\n  live_status: verb\n  memory_notifications: \"off\"\n"
	if appProvider(config.Members["lead"]) != appProviderOpenRouter {
		// Hermes would tell the thread each time it falls back; hi tells
		// the channel once (app_subscriptions.go).
		settings += "  suppress_warning_notifications: true\n"
	}
	// A turn that keeps calling tools stops and answers with what it has:
	// the lead talks and hands work to members, and a lead stuck searching
	// the code ran 200 calls in 13 minutes before anyone saw a word.
	// The proxy's address is private, so Hermes takes it for a model on
	// this machine and waits 15 minutes for a call that sends nothing; the
	// models are ChatGPT's and OpenRouter's, so it gives up after the
	// usual 2, and retries or falls back (team orbit, 2026-10-23: a
	// release waited on a ChatGPT call that never answered).
	settings += fmt.Sprintf("agent:\n  max_turns: %d\n  budget_warning_ratio: %g\n  reasoning_effort: %s\n  local_stream_stale_timeout: %d\n",
		appLeadMaxTurns, appLeadBudgetWarning, appEffort(config.Members["lead"]), appLeadSilentCall)
	if err := os.WriteFile(filepath.Join(lead, "config.yaml"), []byte(settings), 0o600); err != nil {
		return err
	}
	env := []string{
		"OPENROUTER_API_KEY=" + boxClaudePlacehold,
		"SLACK_BOT_TOKEN=" + secrets.SlackBotToken,
		"SLACK_APP_TOKEN=" + firstNonEmpty(secrets.SlackAppToken, map[bool]string{true: boxSlackAppPlacehold}[appUsesServerSlack(config)]),
		// Its channels, the main one and the ops one (app_ops.go), and DMs
		// with the people who may ask for work: the plugin drops anyone
		// else's (app_people.go).
		"SLACK_ALLOWED_CHANNELS=" + strings.Join(config.appChannels(), ","),
		"SLACK_HOME_CHANNEL=" + config.Channel,
		// On the server's bot, nobody DMs the lead (hi_slack_one_app.md).
		"SLACK_DISABLE_DMS=" + fmt.Sprint(appUsesServerSlack(config)),
		// It answers when @-mentioned, and then follows that thread without
		// a fresh @, as it does threads it started, except for a reply that
		// opens by @-mentioning someone else. The broker logs the rest of
		// the channel for it (app_channel.go).
		"SLACK_REQUIRE_MENTION=true",
		"SLACK_IGNORE_OTHER_USER_MENTIONS=true",
	}
	if secrets.LeadAPIKey != "" {
		// Hermes' API server, inside the box only: the helper in the app
		// reaches the lead through it (app_helper.go).
		env = append(env, "API_SERVER_ENABLED=true", "API_SERVER_HOST=127.0.0.1",
			fmt.Sprintf("API_SERVER_PORT=%d", appLeadAPIPort), "API_SERVER_KEY="+secrets.LeadAPIKey)
	}
	// Everyone in the channel may talk with the lead (hi 2.4).
	env = append(env, "SLACK_ALLOW_ALL_USERS=true")
	if err := os.WriteFile(filepath.Join(lead, ".env"), []byte(strings.Join(env, "\n")+"\n"), 0o600); err != nil {
		return err
	}
	if !fileExists(filepath.Join(lead, "SOUL.md")) {
		if err := os.WriteFile(filepath.Join(lead, "SOUL.md"), []byte(appSoul(config)), 0o600); err != nil {
			return err
		}
	} else if err := updateAppSoul(filepath.Join(lead, "SOUL.md"), config); err != nil {
		return err
	}
	if memoryIP != "" {
		if err := writeAppHindsightConfig(lead, config.Name, config.madeAs(), memoryIP); err != nil {
			return err
		}
	}
	plugin := filepath.Join(lead, "plugins", appLeadPlugin)
	if err := os.MkdirAll(plugin, 0o700); err != nil {
		return err
	}
	for name, data := range map[string][]byte{"plugin.yaml": appLeadPluginManifest, "__init__.py": appLeadPluginSource} {
		if err := os.WriteFile(filepath.Join(plugin, name), data, 0o600); err != nil {
			return err
		}
	}
	ack := filepath.Join(lead, "hooks", "hi-dm-ack")
	if err := os.MkdirAll(ack, 0o700); err != nil {
		return err
	}
	for name, data := range map[string][]byte{"HOOK.yaml": appLeadAckManifest, "handler.py": appLeadAckSource} {
		if err := os.WriteFile(filepath.Join(ack, name), data, 0o600); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Join(lead, "scripts"), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(lead, "scripts", appChannelScript), []byte(appChannelWatchScript), 0o700); err != nil {
		return err
	}
	notes := filepath.Join(lead, "skills", appNotesSkill, "SKILL.md")
	if !fileExists(notes) {
		if err := os.MkdirAll(filepath.Dir(notes), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(notes, []byte(appNotes(config)), 0o600); err != nil {
			return err
		}
	}
	return writeAppSkill(filepath.Join(lead, "skills", "hi-team"), appSkill(config), notes)
}

func appEnsureChannelJob(engine boxEngine, runtime hermesRuntime, container, lead string, done <-chan struct{}, stderr io.Writer) {
	jobs := filepath.Join(lead, "cron", "jobs.json")
	for attempt := 0; attempt < 30; attempt++ {
		select {
		case <-done:
			return
		case <-time.After(5 * time.Second):
		}
		var store struct {
			Jobs []struct {
				Name string `json:"name"`
			} `json:"jobs"`
		}
		if data, err := os.ReadFile(jobs); err == nil && json.Unmarshal(data, &store) == nil {
			for _, job := range store.Jobs {
				if job.Name == appChannelJob {
					return
				}
			}
		}
		args := append(append([]string{"exec", container}, runtime.Command...),
			"cron", "create", "every 15m", appChannelPrompt, "--name", appChannelJob, "--script", appChannelScript,
			"--skill", "hi-team", "--deliver", "local", "--failure-deliver", "local")
		out, err := engine.output(args...)
		if err == nil {
			return
		}
		if attempt == 29 {
			fmt.Fprintf(stderr, "hi: adding the lead's channel-watch job: %s\n", qFirstLine(strings.TrimSpace(out), err.Error()))
		}
	}
}

// writeAppSkill writes hi's hi-team skill, but keeps the lead's own edits:
// Hermes improves its skills as it works. hi replaces the skill only when
// its own text changed, in a new hi, and keeps the lead's last version
// beside it.
// The lead's edits to hi's text move to its notes skill (notes) when hi
// replaces the text: each paragraph hi didn't write.
func writeAppSkill(dir, text, notes string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path, stamp, previous := filepath.Join(dir, "SKILL.md"), filepath.Join(dir, ".hi-sha256"), filepath.Join(dir, ".hi-text")
	sum := func(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
	written, _ := os.ReadFile(stamp)
	current, err := os.ReadFile(path)
	switch {
	case err != nil:
		// Not there yet.
	case strings.TrimSpace(string(written)) == sum([]byte(text)):
		return nil // hi's text is the same: whatever the lead made of it stays
	case strings.TrimSpace(string(written)) != sum(current):
		// The lead changed it, and hi has new instructions.
		if err := os.WriteFile(path+".lead", current, 0o600); err != nil {
			return err
		}
		if old, err := os.ReadFile(previous); err == nil && sum(old) == strings.TrimSpace(string(written)) {
			if err := appendAppNotes(notes, appLeadParagraphs(string(old), string(current))); err != nil {
				return err
			}
		}
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(previous, []byte(text), 0o600); err != nil {
		return err
	}
	return os.WriteFile(stamp, []byte(sum([]byte(text))+"\n"), 0o600)
}

func appManifest(config appConfig) string {
	data, _ := json.MarshalIndent(appManifestData(config), "", "  ")
	return string(data)
}

// appManifestData is the manifest, for appManifest's JSON and
// appManifestYAML. The app has the lead's name; its bot, the lead's
// handle.
func appManifestData(config appConfig) map[string]any {
	description := firstNonEmpty(config.Purpose, "A hi app")
	description = clipRunes(description, 139)
	lead := "the " + config.Name + " app's lead"
	if config.Members["lead"].Name != "" {
		lead = appLeadTitle(config)
	}
	manifest := map[string]any{
		"display_information": map[string]any{"name": appLeadName(config), "description": description, "background_color": "#1a1a2e"},
		"features": map[string]any{
			"bot_user": map[string]any{"display_name": appBotHandle(config), "always_online": true},
			// The DM is hi's, for people's private links: they read it,
			// and write in the channel.
			"app_home":       map[string]any{"home_tab_enabled": false, "messages_tab_enabled": true, "messages_tab_read_only_enabled": false},
			"slash_commands": []map[string]any{{"command": appSlashCommand(config.Name), "description": "A private link to the app's chat with " + lead, "should_escape": false}},
		},
		"oauth_config": map[string]any{"scopes": map[string]any{"bot": appSlackScopes}},
		"settings": map[string]any{
			"event_subscriptions":    map[string]any{"bot_events": []string{"app_home_opened", "app_mention", "message.channels", "message.groups", "message.im", "reaction_added", "reaction_removed"}},
			"interactivity":          map[string]any{"is_enabled": true},
			"org_deploy_enabled":     false,
			"socket_mode_enabled":    true,
			"token_rotation_enabled": false,
		},
	}
	return manifest
}

func updateAppSoul(path string, config appConfig) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	old := false
	for _, mark := range appSoulBuilds {
		old = old || strings.Contains(string(data), mark)
	}
	if !old {
		soul := string(data)
		for _, rewrite := range appSoulRewrites {
			soul = strings.Replace(soul, rewrite[0], rewrite[1], 1)
		}
		soul = appSoulCommands.ReplaceAllString(soul, "hi app $1")
		if soul == string(data) {
			return nil
		}
		return os.WriteFile(path, []byte(soul), 0o600)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "SOUL.before-2.4.md"), data, 0o600); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(appSoul(config)), 0o600)
}

func refreshAppLeadPrompts(lead string) (int, error) {
	db := filepath.Join(lead, "state.db")
	if !fileExists(db) || !fileExists(filepath.Join(lead, "SOUL.md")) {
		return 0, nil
	}
	out, err := exec.Command("python3", "-I", "-c", appLeadPromptsScript, db, filepath.Join(lead, "SOUL.md")).Output()
	if err != nil {
		return 0, err
	}
	var result struct {
		Refreshed int    `json:"refreshed"`
		Error     string `json:"error"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		return 0, err
	}
	if result.Error != "" {
		return 0, errors.New(result.Error)
	}
	return result.Refreshed, nil
}

// appSpecsPath is where the lead's specs live in the project: versioned
// with the code, pushed with it, and read by the members.
const appSpecsPath = "docs/specs"

// appPrepareSpecs makes the project's specs folder, the lead's
// /team/specs, and moves in the specs of a team made before it lived there.
func appPrepareSpecs(config appConfig) (string, error) {
	specs := filepath.Join(appDir(config.Name), "repo", filepath.FromSlash(appSpecsPath))
	if err := os.MkdirAll(specs, 0o755); err != nil {
		return "", err
	}
	old := filepath.Join(appDir(config.Name), "specs")
	if entries, err := os.ReadDir(old); err == nil {
		for _, entry := range entries {
			target := filepath.Join(specs, entry.Name())
			if entry.Name() == "briefs" {
				// The lead's scratch work, not the project's: its home folder.
				target = filepath.Join(appDir(config.Name), "run", "home", "briefs")
				os.MkdirAll(filepath.Dir(target), 0o700)
			}
			if !fileExists(target) {
				if err := os.Rename(filepath.Join(old, entry.Name()), target); err != nil {
					return "", err
				}
			}
		}
		os.Remove(old) // only once it's empty
	}
	if readme := filepath.Join(specs, "README.md"); !fileExists(readme) {
		if err := os.WriteFile(readme, []byte(appSpecsReadme(config)), 0o644); err != nil {
			return "", err
		}
	}
	return specs, nil
}

func appSpecsReadme(config appConfig) string {
	return fmt.Sprintf(`# %s: specs

The lead keeps one file per feature here: what was agreed with the people,
in their words, with the list of things they can try to see it works, and
the technical breakdown for the team. Each file says the feature's status.
notes/ holds the lead's notes for the team: research, how outside services
behave, and what the people shared, one topic a file.

The project: %s
`, config.Name, config.Purpose)
}

// appLeadDevMount is the dev box's clone for the lead's box, made empty
// when the app has no dev box yet: the mount needs a folder.
func appLeadDevMount(name string) string {
	repo := filepath.Join(appDevDir(name), "repo")
	os.MkdirAll(repo, 0o700)
	return repo
}

// appWatchListeners runs each of the app's listeners, and calls failed
// once, with the error, when one of them ends while the app still runs
// (ctx isn't done). What it returns gives that error, or nil.
func appWatchListeners(ctx context.Context, serves []func() error, failed func(error)) func() error {
	var first atomic.Pointer[error]
	for _, serve := range serves {
		go func() {
			err := serve()
			if ctx.Err() != nil {
				return // the app stops: its listeners end with it
			}
			if err == nil {
				err = errors.New("a listener ended")
			}
			if first.CompareAndSwap(nil, &err) {
				failed(err)
			}
		}()
	}
	return func() error {
		if err := first.Load(); err != nil {
			return *err
		}
		return nil
	}
}
