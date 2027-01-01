package cli

// The coder's run. It is hi agent as it is for anyone: one run without a
// terminal, in a box, in a clone of its own (chat_apps_work.go), with a
// report at its end.
// The chat waits for a place, opens the gate (chat_apps_gate.go), shows
// each commit of a first build as it comes, and starts what a change made
// when it is done. The run is not the service's: it goes on while the
// service is started again, and the service finds it.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// chatBuildLook is how often a coder is looked at.
var chatBuildLook = 2 * time.Second

// chatBuildLive is what a coder does now.
type chatBuildLive struct {
	Step   string `json:"step,omitempty"`
	Steps  int    `json:"steps,omitempty"`
	Tokens int    `json:"tokens,omitempty"`
}

// chatBuilder follows one build.
type chatBuilder struct {
	a           *chatApps
	person, app string
	n           int
	gate        *chatGate
	placed      bool // counts among those that work

	// life ends when the app is deleted: nothing of the build goes on.
	life context.Context
	over context.CancelFunc
	// taken is the clone's commit that was looked at last.
	taken string

	mu   sync.Mutex
	why  string // why it was stopped
	halt chan struct{}
	live chatBuildLive
	seen time.Time // when a page last looked
}

// until is ctx for work that ends at once when the build is stopped, or,
// when it was stopped already, when the app is deleted.
func (b *chatBuilder) until(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, done := context.WithCancel(ctx)
	halt := b.halt
	if b.stopped() != "" {
		halt = nil
	}
	go func() {
		select {
		case <-halt:
		case <-b.life.Done():
		case <-ctx.Done():
		}
		done()
	}()
	return ctx, done
}

func (b *chatBuilder) stop(why string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.why == "" {
		b.why = why
		close(b.halt)
	}
}

func (b *chatBuilder) stopped() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.why
}

// chatStoppedByPerson is a stop that needs no explanation.
const chatStoppedByPerson = "You stopped it."

func (a *chatApps) builder(app string) *chatBuilder {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.going[app]
}

// follow takes on every build that nobody follows: new ones, and those
// from before the service was started again.
func (a *chatApps) follow(config chatConfig) {
	for _, app := range chatAppsOf("") {
		if b := app.build(); b != nil && b.going() {
			a.take(app, b.N)
		}
	}
}

// take follows an app's build from now on.
func (a *chatApps) take(app chatApp, n int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.going[app.ID] != nil || a.ctx.Err() != nil {
		return
	}
	b := &chatBuilder{a: a, person: app.Person, app: app.ID, n: n, halt: make(chan struct{}), seen: time.Now()}
	b.life, b.over = context.WithCancel(context.Background())
	a.going[app.ID] = b
	ctx := a.ctx
	a.all.Add(1)
	go func() {
		defer a.all.Done()
		defer b.over()
		again := false
		func() {
			defer func() {
				// One build's bug ends that build.
				if err := recover(); err != nil {
					a.s.logf("a build failed: %v", err)
					b.end(chatBuildFailed, "Something went wrong in Chat itself. Ask for it again.")
				}
			}()
			again = b.run(ctx)
		}()
		if b.gate != nil && ctx.Err() == nil {
			b.gate.close()
		} else if b.gate != nil {
			b.gate.server.Close() // the next service listens again
		}
		a.mu.Lock()
		delete(a.going, app.ID)
		a.mu.Unlock()
		if again {
			if app, ok := loadChatApp(b.person, b.app); ok {
				a.take(app, app.build().N)
			}
		}
	}()
}

func (b *chatBuilder) change(edit func(*chatApp, *chatBuild)) (chatApp, error) {
	return changeChatApp(b.person, b.app, func(app *chatApp) error {
		build := app.buildN(b.n)
		if build == nil {
			return errChatAppGone
		}
		edit(app, build)
		return nil
	})
}

// run takes the build from the state it is in to its end. It says whether
// the next one is to follow.
func (b *chatBuilder) run(ctx context.Context) (next bool) {
	for {
		app, ok := loadChatApp(b.person, b.app)
		build := app.buildN(b.n)
		if !ok || build == nil {
			return false
		}
		if build.Box == "" {
			if !b.place(ctx) {
				return b.leave(ctx)
			}
			if err := b.launch(ctx, app, *build); err != nil {
				var wait chatPlanWait
				if errors.As(err, &wait) {
					b.a.mu.Lock()
					b.placed = false
					b.a.mu.Unlock()
					b.change(func(_ *chatApp, build *chatBuild) { build.State, build.Why = chatBuildWaits, wait.text })
					if !b.pause(ctx, time.Minute) {
						return b.leave(ctx)
					}
					continue
				}
				b.end(chatBuildFailed, "The coder couldn't be started: "+strings.TrimSuffix(err.Error(), ".")+".")
				app, _ = loadChatApp(b.person, b.app)
				return b.next(app)
			}
			continue
		}
		b.a.mu.Lock()
		b.placed = true
		b.a.mu.Unlock()
		if b.gate == nil {
			// The service was started again: its key goes on.
			config, _ := loadChatConfig()
			gate, err := b.a.openGate(app, *build, chatOnOpenRouter(chatBuildMember(*build)), "", config.Apps.limits().USD, b.stop)
			if err != nil {
				b.a.s.logf("a build's gate: %v", err)
			}
			b.gate = gate
		}
		if !b.watch(ctx, *build) {
			return false // the service stops; the coder goes on
		}
		if b.finish(ctx) {
			continue // once more, with the log
		}
		app, _ = loadChatApp(b.person, b.app)
		return b.next(app)
	}
}

// leave ends a build that never began, when it was stopped.
func (b *chatBuilder) leave(ctx context.Context) bool {
	if why := b.stopped(); why != "" {
		b.end(chatBuildStopped, why)
	}
	return false
}

// pause waits, unless the build is stopped or the service is.
func (b *chatBuilder) pause(ctx context.Context, wait time.Duration) bool {
	select {
	case <-ctx.Done():
	case <-b.halt:
	case <-time.After(wait):
		return true
	}
	return false
}

// place waits until the build may start.
func (b *chatBuilder) place(ctx context.Context) bool {
	for {
		config, _ := loadChatConfig()
		limits := config.Apps.limits()
		b.a.mu.Lock()
		mine, all := 0, 0
		for _, other := range b.a.going {
			if other != b && other.placed {
				all++
				if other.person == b.person {
					mine++
				}
			}
		}
		b.placed = mine < limits.Builds && all < limits.BuildsAll
		placed := b.placed
		b.a.mu.Unlock()
		if placed {
			return b.stopped() == ""
		}
		why := "It starts when one of your other builds is done."
		if mine < limits.Builds {
			why = "It starts when another build on this machine is done."
		}
		if app, ok := loadChatApp(b.person, b.app); !ok {
			return false
		} else if build := app.buildN(b.n); build == nil || build.Why != why {
			b.change(func(_ *chatApp, build *chatBuild) { build.State, build.Why = chatBuildWaits, why })
		}
		if !b.pause(ctx, chatBuildLook) {
			return false
		}
	}
}

// ---------------------------------------------------------------------------
// starting the coder

// chatBuildMember is the coder as the build's record has it.
func chatBuildMember(b chatBuild) appMember {
	return appMember{Agent: b.Coder, Model: b.Model, Effort: b.Effort, Provider: b.Payer}
}

// chatOnOpenRouter is a coder's model as OpenRouter names it: its own, or
// the fallback of one on a plan.
func chatOnOpenRouter(member appMember) string {
	if member.Agent == "codex" {
		return firstNonEmpty(member.Fallback, openAIOnOpenRouter(member.Model))
	}
	model, err := appClaudeFallback(member)
	if err != nil {
		return firstNonEmpty(member.Fallback, claudeOpenRouterModel(member.Model))
	}
	return model
}

func (b *chatBuilder) launch(ctx context.Context, app chatApp, build chatBuild) error {
	config, ok := loadChatConfig()
	if !ok || !config.Apps.On {
		return errors.New("apps in Chat are off")
	}
	coder, err := config.Apps.chosen(app.Coder, app.Model, app.Effort)
	if err != nil {
		// What was chosen isn't offered any more.
		if coder, err = config.Apps.chosen("", "", ""); err != nil {
			return err
		}
	}
	now := time.Now()
	payer, member, err := b.a.payer(config, coder, now)
	if err != nil {
		return err
	}
	if payer.Provider == appProviderOpenRouter {
		if err := chatMayCall(config, b.person, false, now); err != nil {
			return err
		}
		if _, err := chatOpenRouterKey(config); err != nil {
			return fmt.Errorf("OpenRouter can't be paid: %w", err)
		}
	}
	limits := config.Apps.limits()
	dir := chatAppBuildDir(app.Person, app.ID, build.N)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	build.Box = fmt.Sprintf("ca-%s-%d", app.ID, build.N)
	left := time.Duration(limits.Minutes) * time.Minute
	task := chatBuildTask(config, app, build, dir)
	if build.Again {
		build.Box += "r"
		left = max(left-now.Sub(build.Began), 3*time.Minute)
		data, _ := os.ReadFile(filepath.Join(dir, "again.md"))
		task = string(data)
	}
	key := randomToken(32)
	if b.gate != nil {
		b.gate.close()
	}
	if b.gate, err = b.a.openGate(app, build, chatOnOpenRouter(member), key, limits.USD, b.stop); err != nil {
		return err
	}
	payer.Gate = b.gate.dir
	taskFile, payerFile := filepath.Join(dir, "task.md"), filepath.Join(dir, "payer.json")
	if err := os.WriteFile(taskFile, []byte(task), 0o600); err != nil {
		return err
	}
	if err := writeJSONFile(payerFile, payer, 0o600); err != nil {
		return err
	}
	work, err := chatCloneForCoder(app)
	if err != nil {
		return err
	}
	b.taken = ""
	if _, there := loadChatApp(app.Person, app.ID); !there {
		appRemoveAll(chatAppRunDir(app.ID))
		return errChatAppGone
	}
	args := []string{"agent", member.Agent, "--detach", "--json", "--name", build.Box, "--here", "--no-devcontainer",
		"--session", filepath.Join(chatAppDir(app.Person, app.ID), "session"), "--task-file", taskFile, "--payer", payerFile,
		"--max-time", left.Round(time.Second).String(), "--effort", firstNonEmpty(member.Effort, appDefaultEffort), "--memory", "8g"}
	if model := appRunModel(member); model != "" {
		args = append(args, "--model", model)
	}
	if files := filepath.Join(dir, "files"); fileExists(files) {
		args = append(args, "--files", files)
	}
	for _, site := range chatCheckSites(append(slices.Clone(app.Sites), app.Reach...)) {
		args = append(args, "--allow", site, "--allow", "*."+site)
	}
	// The record first: a service that stops here finds the box.
	if _, err := b.change(func(_ *chatApp, at *chatBuild) {
		at.State, at.Why, at.Box, at.Key = chatBuildWorks, "", build.Box, b.gate.key
		at.Coder, at.Model, at.Effort, at.Payer = member.Agent, member.Model, member.Effort, payer.Provider
		if at.Began.IsZero() {
			at.Began = now.UTC()
		}
	}); err != nil {
		return err
	}
	if out, err := chatHi(ctx, work, args...); err != nil {
		defer appRemoveAll(work)
		chatHi(context.WithoutCancel(ctx), chatDir(), "box", "rm", "--force", build.Box)
		b.change(func(_ *chatApp, at *chatBuild) { at.Box = "" })
		return errors.New(chatLastLines(out, 2, err))
	}
	if _, there := loadChatApp(app.Person, app.ID); !there {
		// Deleted while its coder was being started.
		defer appRemoveAll(chatAppRunDir(app.ID))
		chatHi(context.WithoutCancel(ctx), chatDir(), "box", "rm", "--force", build.Box)
		return errChatAppGone
	}
	return nil
}

// chatPlanWait is a plan that is used up, with no fallback.
type chatPlanWait struct{ text string }

func (e chatPlanWait) Error() string { return e.text }

// chatCoderKeys and chatCoderEvents are the folders the coders' proxies
// share: the sign-ins of the plans, and what the plans said of their use.
func chatCoderKeys() string   { return filepath.Join(chatDir(), "coder-keys") }
func chatCoderEvents() string { return filepath.Join(chatDir(), "coder-events") }

// payer is who pays for a build, and the coder as it runs with that: a
// plan while there is enough of it, and OpenRouter.
func (a *chatApps) payer(config chatConfig, coder chatCoder, now time.Time) (boxPayer, appMember, error) {
	member := coder.Member
	member.Provider = appProvider(member)
	payer := boxPayer{Provider: member.Provider, Role: "chat", Keys: chatCoderKeys(), Events: chatCoderEvents(), Fallback: member.Fallback, NoFallback: coder.NoFallback,
		Whose: " for Chat's coders"}
	for _, dir := range []string{payer.Keys, payer.Events} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return payer, member, err
		}
	}
	if payer.Provider == appProviderOpenRouter {
		return payer, member, nil
	}
	if err := chatPlanKeys(config, payer.Provider, now); err != nil {
		return payer, member, err
	}
	plan := a.plan(config, payer.Provider, now)
	why := ""
	switch most := config.Apps.limits().Plan; {
	case plan.problem != "":
		why = plan.problem
	case plan.limited:
		why = "it is used up for now"
	case plan.known && plan.used*100 >= float64(most):
		why = fmt.Sprintf("%.0f%% of its week is used, and builds stop at %d%%", plan.used*100, most)
	default:
		return payer, member, nil
	}
	name := map[string]string{appProviderClaude: "Claude", appProviderChatGPT: "ChatGPT"}[payer.Provider]
	if coder.NoFallback {
		return payer, member, chatPlanWait{text: fmt.Sprintf("It waits for the %s plan: %s.", name, why)}
	}
	a.s.logf("a build goes to OpenRouter and not to the %s plan: %s", name, why)
	member.Model, member.Provider, member.Fallback = chatOnOpenRouter(member), appProviderOpenRouter, ""
	payer.Provider, payer.Fallback = appProviderOpenRouter, ""
	return payer, member, nil
}

// chatPlanKeys puts the plan's sign-in where the proxies read it: the
// shared Claude token of the settings, or the machine's ChatGPT token.
// Claude's own sign-in of the machine is mounted by hi agent.
func chatPlanKeys(config chatConfig, provider string, now time.Time) error {
	if provider == appProviderChatGPT {
		renewed := renewMachineChatGPT(now)
		grant, err := readCodexChatGPT()
		if err != nil {
			return err
		}
		if renewed != nil {
			return renewed
		}
		return writeChatGPTToken(filepath.Join(chatCoderKeys(), appChatGPTKeyFile), grant)
	}
	file := filepath.Join(chatCoderKeys(), appClaudeKeyFile)
	if config.Apps.ClaudeFrom == "" {
		os.Remove(file)
		return nil
	}
	token, err := vaultSharedValue(config.Apps.ClaudeFrom)
	if err != nil {
		return fmt.Errorf("the shared Claude token: %w", err)
	}
	return writeFileAtomic(file, []byte(strings.TrimSpace(token)+"\n"), 0o600)
}

// chatPlanSeen is how much of a plan is used, as last seen.
type chatPlanSeen struct {
	at      time.Time
	used    float64 // of its week, 0 to 1
	known   bool
	limited bool
	problem string
}

// plan asks how much of a plan is used, every few minutes at most.
func (a *chatApps) plan(config chatConfig, provider string, now time.Time) chatPlanSeen {
	a.mu.Lock()
	seen, ok := a.plans[provider]
	a.mu.Unlock()
	if ok && now.Sub(seen.at) < 3*time.Minute {
		return seen
	}
	seen = chatAskPlan(config, provider, now)
	seen.at = now
	a.mu.Lock()
	a.plans[provider] = seen
	a.mu.Unlock()
	return seen
}

// chatAskPlan reads it from what the plan told the proxies, and from the
// plan itself where it says it; tests replace it.
var chatAskPlan = func(config chatConfig, provider string, now time.Time) chatPlanSeen {
	health := &appSigninHealth{Kind: provider}
	var cred appSigninCred
	check := checkClaude
	if provider == appProviderChatGPT {
		cred, check = appChatGPTCred(appSecrets{}), checkChatGPT
	} else if config.Apps.ClaudeFrom != "" {
		token, err := vaultSharedValue(config.Apps.ClaudeFrom)
		cred = appSigninCred{kind: "claude", source: config.Apps.ClaudeFrom, token: strings.TrimSpace(token), problem: errString(err)}
	} else {
		cred = machineClaudeCred("this machine isn't signed in to Claude")
	}
	if cred.problem != "" {
		return chatPlanSeen{problem: cred.problem}
	}
	for _, event := range chatPlanEvents(provider, now) {
		health.apply(event)
	}
	health.SignedOut = "" // the sign-in may be a new one: ask
	if err := check(cred, health, now); err != nil && !health.WeeklyKnown {
		return chatPlanSeen{} // it can't say; the plan itself will
	}
	health.settle(now)
	return chatPlanSeen{used: health.WeeklyUsed, known: health.WeeklyKnown, limited: health.Limited, problem: health.SignedOut}
}

// chatPlanEvents are what the proxies saw of a plan this week.
func chatPlanEvents(provider string, now time.Time) []appSigninEvent {
	var events []appSigninEvent
	entries, _ := os.ReadDir(chatCoderEvents())
	for _, entry := range entries {
		path := filepath.Join(chatCoderEvents(), entry.Name())
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if now.Sub(info.ModTime()) > 8*24*time.Hour {
			os.Remove(path)
			continue
		}
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		lines := bufio.NewScanner(file)
		lines.Buffer(make([]byte, 64<<10), 1<<20)
		for lines.Scan() {
			if event, ok := parseAppSigninEvent(lines.Text()); ok && event.kind == provider {
				events = append(events, event)
			}
		}
		file.Close()
	}
	slices.SortStableFunc(events, func(a, b appSigninEvent) int { return a.at.Compare(b.at) })
	return events
}

// ---------------------------------------------------------------------------
// while it works

// chatCoderRuns says whether the coder's box still works.
var chatCoderRuns = func(box string) bool {
	engine, _, err := detectBoxEngine()
	return err == nil && engine.state("hi-box-"+box) == "running"
}

func chatBuildBranch(box string) string { return "hi-box/" + box }

// watch follows the coder until its box ends. false is a service that
// stops: the coder goes on without it.
func (b *chatBuilder) watch(ctx context.Context, build chatBuild) bool {
	reader := newAgentProgressReader(build.Coder, boxStateFile(build.Box, "home"))
	halted := false
	for {
		runs := chatCoderRuns(build.Box)
		progress := reader.poll()
		b.mu.Lock()
		b.live = chatBuildLive{Step: chatStepWords(progress.step, progress.turn), Steps: progress.steps, Tokens: progress.in + progress.out}
		b.mu.Unlock()
		if !halted {
			b.showCommit(ctx, build.Box)
		}
		if !runs {
			return true
		}
		if halted {
			// It was told to stop.
			if !b.pause(ctx, 0) && ctx.Err() != nil {
				return false
			}
			time.Sleep(200 * time.Millisecond)
			continue
		}
		if !b.pause(ctx, chatBuildLook) {
			if ctx.Err() != nil {
				return false
			}
			halted = true
			if out, err := chatHi(ctx, chatDir(), "box", "stop", build.Box); err != nil {
				b.a.s.logf("stopping a build: %s", chatLastLines(out, 1, err))
				return true
			}
		}
	}
}

// showCommit starts the newest commit of a first build, so that its person
// sees the app grow. A change waits for its end: the app is in use.
func (b *chatBuilder) showCommit(ctx context.Context, box string) {
	app, ok := loadChatApp(b.person, b.app)
	if !ok {
		b.stop("The app was deleted.")
		return
	}
	build := app.buildN(b.n)
	if build == nil || slices.ContainsFunc(app.Builds, func(other chatBuild) bool { return other.N < b.n && other.State == chatBuildDone }) {
		return
	}
	head := chatCloneHead(chatAppWork(b.app))
	if head == "" || head == b.taken {
		return
	}
	b.taken = head
	ctx, done := b.until(ctx)
	defer done()
	if _, err := chatTakeCommits(ctx, app, chatBuildBranch(box), false); err != nil {
		if ctx.Err() == nil {
			b.a.s.logf("taking a build's commit: %v", err)
		}
		return
	}
	repo := chatAppRepo(b.person, b.app)
	commit := boxGit(repo, "rev-parse", "-q", "--verify", "refs/heads/"+chatBuildBranch(box))
	if commit == "" || commit == build.Shown || commit == boxGit(repo, "rev-parse", "main") {
		return
	}
	title := boxGit(repo, "log", "-1", "--format=%s", commit)
	_, err := b.a.show(ctx, b.person, b.app, commit, title)
	b.change(func(_ *chatApp, build *chatBuild) { build.Shown = commit })
	var start errChatAppStart
	if err != nil && !errors.As(err, &start) {
		b.a.s.logf("showing a build's commit: %v", err)
	}
}

// ---------------------------------------------------------------------------
// at its end

// chatCoderReport is the end of a run as the coder told it.
type chatCoderReport struct {
	Status    string   `json:"status"`
	Summary   string   `json:"summary"`
	Tests     string   `json:"tests"`
	FollowUps []string `json:"follow_ups"`
	Question  string   `json:"question"`
	Choices   []string `json:"choices"`
	// Sites are those the app is to reach, for its person to allow, and AI
	// says that it calls AI models while it is used.
	Sites []chatAppWant `json:"sites"`
	AI    *chatAIAsk    `json:"ai"`
}

// finish takes what the coder made, and starts it. again says that the
// coder gets one more try, with the log.
func (b *chatBuilder) finish(ctx context.Context) (again bool) {
	ctx = context.WithoutCancel(ctx)
	app, err := b.change(func(_ *chatApp, build *chatBuild) { build.State, build.Why = chatBuildStarts, "" })
	if err != nil {
		return false
	}
	build, repo := *app.buildN(b.n), chatAppRepo(b.person, b.app)
	out, waitErr := chatHi(ctx, repo, "agent", "wait", "--json", build.Box)
	var report agentReport
	json.Unmarshal(out, &report)
	chatKeepSession(build.Box, report)
	var said chatCoderReport
	json.Unmarshal(report.Report, &said)
	text := firstNonEmpty(strings.TrimSpace(report.Text), said.Summary)
	if said.Summary != "" && !strings.Contains(text, said.Summary) {
		text = said.Summary
	}
	// What it said first: a service that ends here finds no box to ask, and
	// then goes by what is kept.
	if text != "" || said.Question != "" {
		b.change(func(_ *chatApp, at *chatBuild) {
			at.Text, at.Tests, at.FollowUps = clipRunes(text, 6000), said.Tests, chatShortList(said.FollowUps, 6)
			at.Question, at.Choices = clipRunes(said.Question, 1000), chatShortList(said.Choices, 6)
		})
	} else if build.Text != "" {
		said.Question, waitErr = build.Question, nil
	}
	if wants, _ := chatWants(said.Sites, "coder"); len(wants) > 0 {
		b.change(func(app *chatApp, _ *chatBuild) { app.want(wants) })
	}
	if said.AI.clean() != nil {
		b.change(func(app *chatApp, _ *chatBuild) { app.wantAI(said.AI, "coder") })
	}
	branch := chatBuildBranch(build.Box)
	// Its box is gone before its clone is read: nothing changes under hi.
	chatHi(ctx, repo, "box", "rm", "--force", build.Box)
	// Stop doesn't end this: what was made so far is its person's.
	_, takeErr := chatTakeCommits(b.life, app, branch, true)
	if boxGit(repo, "rev-parse", "-q", "--verify", "refs/heads/"+branch) != "" {
		err := chatMerge(repo, branch)
		if takeErr == nil {
			takeErr = err
		}
		if err == nil {
			boxGit(repo, "branch", "-D", branch)
		}
	}
	if takeErr != nil {
		b.a.s.logf("taking a build's work: %v", takeErr)
	} else {
		appRemoveAll(chatAppWork(b.app))
	}
	stopped := b.stopped()
	head := boxGit(repo, "rev-parse", "main")
	now := app.version(app.Now)
	made := head != "" && (now == nil || boxGit(repo, "rev-parse", now.Commit+"^{tree}") != boxGit(repo, "rev-parse", "main^{tree}")) && boxGit(repo, "rev-list", "--count", "main") != "1"
	if !made && stopped == "" && said.Question == "" && (report.Status == "failed" || waitErr != nil && report.Status == "") {
		b.end(chatBuildFailed, chatFailedWords(build, report, waitErr, b.took(build)))
		return false
	}
	if !made && takeErr != nil && stopped == "" {
		b.end(chatBuildFailed, "What the coder made couldn't be taken over: "+strings.TrimSuffix(takeErr.Error(), ".")+".")
		return false
	}
	if made && (stopped == "" || now == nil) {
		cut, done := b.until(ctx)
		_, err := b.a.show(cut, b.person, b.app, head, boxGit(repo, "log", "-1", "--format=%s", head))
		done()
		stopped = b.stopped()
		var start errChatAppStart
		switch {
		case errors.As(err, &start) && !build.Again && stopped == "" && said.Question == "":
			dir := chatAppBuildDir(b.person, b.app, b.n)
			if err := os.WriteFile(filepath.Join(dir, "again.md"), []byte(chatAgainTask(start)), 0o600); err == nil {
				b.change(func(_ *chatApp, build *chatBuild) {
					build.Again, build.Box, build.State, build.Text = true, "", chatBuildWorks, ""
				})
				return true
			}
			fallthrough
		case err != nil:
			why := "The new version doesn't run: " + err.Error() + "."
			if now != nil {
				why += " The version before is still there."
			}
			if stopped != "" {
				why = stopped
			}
			b.end(chatBuildFailed, why)
			return false
		}
	}
	switch {
	case stopped != "":
		b.end(chatBuildStopped, stopped)
	case said.Question != "":
		b.end(chatBuildAsks, "")
	default:
		b.end(chatBuildDone, "")
	}
	return false
}

func (b *chatBuilder) took(build chatBuild) time.Duration { return time.Since(build.Began) }

// chatFailedWords says why a coder made nothing, for its person.
func chatFailedWords(build chatBuild, report agentReport, err error, took time.Duration) string {
	config, _ := loadChatConfig()
	if minutes := config.Apps.limits().Minutes; took >= time.Duration(minutes)*time.Minute {
		return fmt.Sprintf("It took longer than %d minutes, and was stopped.", minutes)
	}
	text := firstNonEmpty(clipRunes(strings.TrimSpace(report.Text), 400), strings.Join(report.Warnings, "; "), errString(err))
	return strings.TrimSuffix("The coder ended without a result: "+text, ".") + "."
}

func chatShortList(list []string, most int) []string {
	var short []string
	for _, one := range list {
		if one = strings.TrimSpace(one); one != "" && len(short) < most {
			short = append(short, clipRunes(one, 300))
		}
	}
	return short
}

// chatKeepSession keeps the conversation of a run that was stopped before
// it said its number: the file's name has it.
func chatKeepSession(box string, report agentReport) {
	meta, err := loadBoxMeta(box)
	if err != nil || report.SessionID != "" {
		return // hi agent wait kept it
	}
	reader := newAgentProgressReader(meta.Agent, boxStateFile(box, "home"))
	reader.poll()
	if name := strings.TrimSuffix(filepath.Base(reader.path), ".jsonl"); reader.path != "" {
		if meta.Agent == "codex" && len(name) > 36 {
			name = name[len(name)-36:]
		}
		keepAgentSession(meta, name)
	}
}

// end closes the build, and tells its person when no page looks.
func (b *chatBuilder) end(state, why string) {
	app, err := b.change(func(app *chatApp, build *chatBuild) {
		build.State, build.Why, build.Box, build.Key, build.Ended = state, why, "", "", time.Now().UTC()
	})
	if err != nil {
		return
	}
	build := *app.buildN(b.n)
	b.mu.Lock()
	watched := time.Since(b.seen) < 20*time.Second
	b.mu.Unlock()
	if watched || build.Began.IsZero() || why == chatStoppedByPerson {
		return
	}
	person, ok := loadChatPerson(b.person)
	if !ok || person.slackID() == "" {
		return
	}
	text := app.Name + " is ready"
	switch state {
	case chatBuildFailed:
		text = app.Name + " couldn't be built"
	case chatBuildStopped:
		text = "The work on " + app.Name + " was stopped"
	case chatBuildAsks:
		text = "The coder of " + app.Name + " has a question"
	}
	config, _ := loadChatConfig()
	if err := chatTell(person.slackID(), text+": "+chatURL(config)+"c/"+app.Chat); err != nil {
		b.a.s.logf("telling someone that their app is ready: %v", err)
	}
}

// next starts what was asked for while the coder worked.
func (b *chatBuilder) next(app chatApp) bool {
	if len(app.Next) == 0 {
		return false
	}
	build := app.build()
	if build == nil || build.State == chatBuildStopped || app.Now == 0 {
		// There is nothing to change, or its person wants it to rest. What
		// they asked for isn't lost without a word.
		changeChatApp(b.person, b.app, func(app *chatApp) error {
			if last := app.build(); last != nil {
				last.Why = strings.TrimSpace(last.Why + " Not done, ask for it again: " + clipRunes(strings.Join(app.Next, "; "), 1000))
			}
			app.Next = nil
			return nil
		})
		return false
	}
	_, err := changeChatApp(b.person, b.app, func(app *chatApp) error {
		app.Builds = append(app.Builds, chatBuild{N: app.build().N + 1, Ask: strings.Join(app.Next, "\n\n"), State: chatBuildWaits, Asked: time.Now().UTC()})
		app.Next = nil
		return nil
	})
	return err == nil
}

// ---------------------------------------------------------------------------
// asking for one

// chatAppAsk is a new app, or a change to one.
type chatAppAsk struct {
	ID    string `json:"id"`
	Chat  string `json:"chat"`
	Name  string `json:"name"`
	About string `json:"about"`
	Brief string `json:"brief"`
	// Files are names of the chat's files that go along.
	Files []string `json:"files"`
	Sites []string `json:"sites"`
	// Reach are the sites the app itself may reach, as they were left
	// ticked on the card.
	Reach []string `json:"reach"`
	// AI is what it calls AI models for while it is used, as the card said
	// it; On is the person's yes, and Most their limit for a month.
	AI *struct {
		chatAIAsk
		On   bool    `json:"on"`
		Most float64 `json:"most"`
	} `json:"ai"`
	Coder  string `json:"coder"`
	Model  string `json:"model"`
	Effort string `json:"effort"`
}

// chatAppFile1 is a file that goes along with a brief.
type chatGiven struct {
	name string
	data []byte
}

const (
	chatBriefMost = 40_000
	chatGivenMost = 100 << 20 // all files of one build
)

// newApp makes an app, and has its coder start.
func (a *chatApps) newApp(config chatConfig, person chatPerson, ask chatAppAsk, given []chatGiven) (chatApp, error) {
	if !config.mayHaveApps(person) {
		return chatApp{}, errors.New("apps aren't on for you in Chat")
	}
	ask.Name, ask.Brief = clipRunes(strings.Join(strings.Fields(ask.Name), " "), 60), strings.TrimSpace(ask.Brief)
	switch {
	case !chatAppIDPattern.MatchString(ask.ID) || !chatIDPattern.MatchString(ask.Chat):
		return chatApp{}, errors.New("the page sent an app that can't be read: reload it")
	case ask.Name == "" || ask.Brief == "":
		return chatApp{}, errors.New("an app has a name and a brief")
	case len(ask.Brief) > chatBriefMost:
		return chatApp{}, errors.New("the brief is too long for a small app")
	}
	if _, err := config.Apps.chosen(ask.Coder, ask.Model, ask.Effort); err != nil {
		return chatApp{}, err
	}
	if err := chatGivenFit(given); err != nil {
		return chatApp{}, err
	}
	if _, taken := chatAppByID(ask.ID); taken {
		return chatApp{}, errors.New("this app is being built already")
	}
	have := 0
	for _, app := range chatAppsOf(person.ID) {
		if !app.moved() {
			have++
		}
	}
	if have >= config.Apps.limits().Apps {
		return chatApp{}, fmt.Errorf("you have %d apps, which is as many as can be: delete one first", have)
	}
	if !chatHasRoom(person.ID, 1<<20) {
		return chatApp{}, errors.New("your space in Chat is full: delete an app or old chats first")
	}
	var reach []string
	for _, site := range ask.Reach {
		if site = appDevSiteHost(site); len(reach) >= chatReachMost || slices.Contains(reach, site) {
			continue
		}
		if err := boxSiteRefusal(site, "an app"); err != nil {
			return chatApp{}, err
		}
		reach = append(reach, site)
	}
	now := time.Now().UTC()
	app := chatApp{ID: ask.ID, Person: person.ID, Chat: ask.Chat, Name: ask.Name, About: clipRunes(strings.TrimSpace(ask.About), 400), Made: now,
		Coder: ask.Coder, Model: ask.Model, Effort: ask.Effort, Sites: chatCheckSites(ask.Sites), Reach: reach,
		Builds: []chatBuild{{N: 1, Ask: ask.Brief, State: chatBuildWaits, Asked: now}}}
	if ask.AI != nil && app.wantAI(&ask.AI.chatAIAsk, "") {
		if ask.AI.Most != 0 {
			if err := chatAIMostRefusal(config, person.ID, ask.AI.Most); err != nil {
				return chatApp{}, err
			}
		}
		app.AI.On, app.AI.No, app.AI.Most = ask.AI.On, !ask.AI.On, ask.AI.Most
	}
	if err := chatNewApp(app, ask.Brief); err != nil {
		return chatApp{}, err
	}
	if err := chatGiveFiles(app, 1, given); err != nil {
		chatDropApp(app)
		return chatApp{}, err
	}
	a.take(app, 1)
	return app, nil
}

// changeApp asks an app's coder for a change. While it works on another
// one, this waits its turn, and queued says so.
func (a *chatApps) changeApp(config chatConfig, person chatPerson, id, text string, given []chatGiven, sites []string) (app chatApp, queued bool, err error) {
	if !config.mayHaveApps(person) {
		return app, false, errors.New("apps aren't on for you in Chat")
	}
	if text = strings.TrimSpace(text); text == "" || len(text) > chatBriefMost {
		return app, false, errors.New("say what to change, in fewer words than a book")
	}
	if err := chatGivenFit(given); err != nil {
		return app, false, err
	}
	n := 0
	app, err = changeChatApp(person.ID, id, func(app *chatApp) error {
		for _, site := range chatCheckSites(sites) {
			if !slices.Contains(app.Sites, site) && len(app.Sites) < 20 {
				app.Sites = append(app.Sites, site)
			}
		}
		if err := app.left(); err != nil {
			return err
		}
		last := app.build()
		if n = 1; last != nil {
			n = last.N + 1
		}
		if last != nil && last.going() {
			if len(app.Next) >= 10 {
				return errors.New("there is a lot to do already: wait until the coder is done")
			}
			queued, app.Next = true, append(app.Next, text)
			return nil
		}
		app.Builds = append(app.Builds, chatBuild{N: n, Ask: text, State: chatBuildWaits, Asked: time.Now().UTC()})
		return nil
	})
	if err != nil {
		return app, queued, err
	}
	if err := chatGiveFiles(app, n, given); err != nil {
		return app, queued, err
	}
	if !queued {
		a.take(app, n)
	}
	return app, queued, nil
}

// chatCheckSites are the sites that are names of public sites.
func chatCheckSites(sites []string) []string {
	var good []string
	for _, site := range sites {
		site = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(site)), "www.")
		if boxDomainPattern.MatchString(site) && !strings.HasPrefix(site, "*") && !slices.Contains(good, site) && len(good) < 20 {
			good = append(good, site)
		}
	}
	return good
}

// chatGivenFit says whether the files may go along, before anything is
// begun.
func chatGivenFit(given []chatGiven) error {
	total := 0
	for _, file := range given {
		if total += len(file.data); total > chatGivenMost {
			return fmt.Errorf("the files for the coder have more than %d MB together", chatGivenMost>>20)
		}
	}
	return nil
}

// chatGiveFiles puts the files that go along where the coder's box gets
// them.
func chatGiveFiles(app chatApp, n int, given []chatGiven) error {
	if len(given) == 0 {
		return nil
	}
	dir := filepath.Join(chatAppBuildDir(app.Person, app.ID, n), "files")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for _, file := range given {
		if err := os.WriteFile(filepath.Join(dir, appAgyFreeName(dir, appSafeFileName(file.name))), file.data, 0o600); err != nil {
			return err
		}
	}
	return nil
}
