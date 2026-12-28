package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// hi agent best-of: the plan and the start of a run.

func startBestOf(options boxOptions, flags bestOfFlags, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(options.words) == 0 {
		return usageError{`usage: hi agent best-of <n> "<task>"`}
	}
	n, err := strconv.Atoi(options.words[0])
	if err != nil {
		return usageError{fmt.Sprintf("unknown best-of command %q; hi agent best-of help lists them", options.words[0])}
	}
	least := 2
	if flags.score != "" {
		least = 1
	}
	if n < least || n > bestOfMaxBoxes {
		return usageError{fmt.Sprintf("n is between %d and %d, not %d", least, bestOfMaxBoxes, n)}
	}
	switch {
	case options.name != "":
		return usageError{"best-of names its boxes itself; --name doesn't go with it"}
	case options.here || options.worktree:
		return usageError{"every best-of box gets its own worktree; --here and --worktree don't go with it"}
	}
	loop, err := parseBestOfLoop(flags)
	if err != nil {
		return err
	}
	options.words = options.words[1:]
	task, err := agentTask(&options, stdin)
	if err != nil {
		return err
	}
	if task == "" {
		return usageError{`best-of needs a task: hi agent best-of <n> "<task>"`}
	}
	root, inGit := boxProjectRoot()
	if !inGit {
		return errors.New("best-of needs a git repository: each box works on its own branch")
	}
	if err := checkBestOfValidateData(loop, root); err != nil {
		return err
	}
	var maxTime time.Duration
	if flags.limit != "" {
		if maxTime, err = time.ParseDuration(flags.limit); err != nil || maxTime < time.Minute {
			return usageError{fmt.Sprintf("--max is a duration of a minute or more, such as 45m or 2h, not %q", flags.limit)}
		}
	}
	info := stdout
	if options.json {
		info = stderr
	}
	// The project's devcontainer.json can give every box the GPU; then
	// scores take turns too.
	if devcontainer, err := readBoxDevcontainer(root); err == nil && devcontainer != nil && devcontainer.Customizations.Hi.GPU {
		options.gpu = true
	}
	kind, err := applyFrontMatter("", &options, stdin, info)
	if err != nil {
		return err
	}
	kinds, models, err := bestOfAgents(flags.agents, kind, nil)
	if err != nil {
		return err
	}
	if len(kinds) > n {
		return usageError{fmt.Sprintf("--agents names %d agents for %d boxes, so %d of them would never run; ask for %d boxes: hi agent best-of %d …",
			len(kinds), n, len(kinds)-n, len(kinds), len(kinds))}
	}
	if options.model != "" {
		for _, other := range kinds {
			if other != kinds[0] {
				return usageError{"--model goes with one agent; with several, name each one's model in --agents, such as --agents claude:opus,hermes:qwen/qwen3.8-max-0902"}
			}
		}
		if !agentModelName.MatchString(options.model) {
			return fmt.Errorf("%q isn't a model name", options.model)
		}
	}
	check := flags.check
	if check == "" && loop == nil {
		if !bestOfHasMakeCheck(root) {
			return usageError{`this project's Makefile has no check target; give the check with --check, such as --check "go test ./..."`}
		}
		check = "make check"
	}

	id := nextBestOfID()
	if loop != nil {
		loop.Branch = "best-of/" + id + "/best"
	}
	run := bestOfRun{ID: id, Prompt: task, TaskFile: options.taskFile, Root: root, Base: boxGit(root, "rev-parse", "HEAD"),
		Check: check, Score: flags.score, MaxSeconds: int(maxTime / time.Second), Created: time.Now().UTC(), Loop: loop, Warnings: []string{}}
	run.Options = bestOfOptions{Network: options.network, Allow: options.allow, GPU: options.gpu, Data: options.data,
		Image: options.image, Memory: options.memory, Bundles: options.bundles}
	for i := 0; i < n; i++ {
		agent := kinds[i%len(kinds)]
		run.Options.Agents = append(run.Options.Agents, agent)
		run.Options.Models = append(run.Options.Models, firstNonEmpty(models[i%len(models)], options.model, defaultAgentModel(agent)))
	}
	if err := confirmBestOf(run, options, stdin, info); err != nil {
		return err
	}
	// The run's folder is claimed, not just made: another start that sat at
	// its question as long had the same number, and both wrote one run.json.
	if err := claimStateID(bestOfStateFile(), &run.ID, nextBestOfID); err != nil {
		return err
	}
	id = run.ID
	if loop != nil {
		loop.Branch = "best-of/" + id + "/best"
	}
	if loop != nil {
		return startBestOfLoop(&run, options, stdin, stdout, stderr)
	}
	if err := saveBestOf(&run); err != nil {
		return err
	}

	base := bestOfNameBase(filepath.Base(root))
	number := strings.TrimPrefix(id, "b-")
	for i, agent := range run.Options.Agents {
		box := options
		box.words = []string{task}
		box.name = fmt.Sprintf("%s-b%s-%d", base, number, i+1)
		box.branch = fmt.Sprintf("best-of/%s/%d", id, i+1)
		box.check, box.maxTime = check, maxTime
		box.model = run.Options.Models[i]
		meta, err := startBox(agent, box, stdin, info, stderr)
		if err != nil {
			if len(run.Boxes) == 0 {
				os.RemoveAll(bestOfStateFile(id))
				return err
			}
			return fmt.Errorf("started %d of %d boxes, then: %w\n  hi agent best-of show %s   the table for the boxes that started\n  hi agent best-of rm %s     remove them", len(run.Boxes), n, err, id, id)
		}
		billing, metered := agentBilling(agent)
		run.Boxes = append(run.Boxes, bestOfBox{Name: meta.Name, Agent: agent, Model: meta.Model, Branch: meta.Branch, State: "running", Billing: billing, Metered: metered,
			ChangedFiles: []string{}, Flags: []string{}})
		if err := saveBestOf(&run); err != nil {
			return err
		}
		if i == 0 {
			// The rest start with what the first was allowed, so its
			// questions aren't asked again.
			options.network = meta.Network
			options.allow = bestOfExtraHosts(meta, agent, options.allow)
		}
	}
	if options.detach {
		if options.json {
			return printBestOfJSON(run, stdout)
		}
		fmt.Fprintf(info, "\n%s: %d boxes are working in the background.\n  hi agent best-of show %s   the table so far\n  hi box attach <box>        follow one\n", id, n, id)
		return nil
	}
	if err := waitBestOf(&run, info); err != nil {
		return err
	}
	if options.json {
		if err := printBestOfJSON(run, stdout); err != nil {
			return err
		}
	} else {
		fmt.Fprintln(info)
		printBestOfTable(run, info)
	}
	for _, box := range run.Boxes {
		if run.good(box) {
			return nil
		}
	}
	return exitStatusError{code: 1, message: "no box passed the check"}
}

// bestOfAgents is the agents to take in turn: --agents, else the brief's
// agent, else the first one ready. Each comes with the model it named
// after a colon, such as hermes:qwen/qwen3.8-max-0902, or "". payers are
// those that aren't on this machine's own sign-in.
func bestOfAgents(list, kind string, payers map[string]*boxPayer) ([]string, []string, error) {
	if list == "" {
		if kind == "" {
			chosen, err := chooseAgent()
			return []string{chosen}, []string{""}, err
		}
		return []string{kind}, []string{""}, agentReady(kind)
	}
	kinds, models, err := parseBestOfAgents(list)
	if err != nil {
		return nil, nil, err
	}
	checked := map[string]bool{}
	for _, name := range kinds {
		if !checked[name] {
			checked[name] = true
			if err := agentReadyFor(name, payers[name]); err != nil {
				return nil, nil, err
			}
		}
	}
	return kinds, models, nil
}

func parseBestOfAgents(list string) ([]string, []string, error) {
	var kinds, models []string
	for _, item := range strings.Split(list, ",") {
		name, model, _ := strings.Cut(strings.TrimSpace(item), ":")
		if name == "" {
			continue
		}
		if !agentKinds[name] {
			return nil, nil, fmt.Errorf("--agents takes claude, codex, hermes, and agy, not %q", name)
		}
		if model != "" && !agentModelName.MatchString(model) {
			return nil, nil, fmt.Errorf("%q isn't a model name", model)
		}
		kinds, models = append(kinds, name), append(models, model)
	}
	if len(kinds) == 0 {
		return nil, nil, usageError{"--agents needs at least one agent, such as --agents claude,codex"}
	}
	return kinds, models, nil
}

var makeCheckTarget = regexp.MustCompile(`(?m)^check\s*:`)

// bestOfHasMakeCheck reports whether the project's Makefile has a check
// target, without running make.
func bestOfHasMakeCheck(root string) bool {
	for _, name := range []string{"GNUmakefile", "makefile", "Makefile"} {
		if data, err := os.ReadFile(filepath.Join(root, name)); err == nil {
			return makeCheckTarget.Match(data)
		}
	}
	return false
}

// confirmBestOf says what the run costs and asks before anything starts.
func confirmBestOf(run bestOfRun, options boxOptions, stdin io.Reader, w io.Writer) error {
	n := len(run.Options.Agents)
	from := run.Base[:min(12, len(run.Base))]
	if loop := run.Loop; loop != nil {
		fmt.Fprintf(w, "Best-of %s: %s a round, %s, from %s.\n", run.ID, bestOfBoxes(n, "", ""), loop.roundsText(), from)
	} else {
		fmt.Fprintf(w, "Best-of %s: %d boxes on the same task, from %s.\n", run.ID, n, from)
	}
	fmt.Fprintf(w, "  agents  %s\n", strings.Join(run.Options.Agents, ", "))
	if run.Score != "" {
		direction := "lower is better"
		if !run.Loop.Lower {
			direction = "higher is better"
		}
		fmt.Fprintf(w, "  score   %s (%s), run by hi after each agent ends", run.Score, direction)
		if options.gpu {
			fmt.Fprint(w, ", one box at a time")
		}
		fmt.Fprintln(w)
		fmt.Fprintf(w, "  check   %s\n", firstNonEmpty(run.Check, "none; a score is enough"))
		if len(run.Loop.Edit) > 0 {
			fmt.Fprintf(w, "  edit    only %s\n", strings.Join(run.Loop.Edit, ", "))
		}
		beats := "beats the best so far"
		if run.Loop.MinGain > 0 {
			beats += " by more than " + formatScore(run.Loop.MinGain)
		}
		if loop := run.Loop; loop.Validate != "" {
			data := "no data folder"
			if loop.ValidateData != "" {
				data = loop.ValidateData + " at /box/data"
			}
			fmt.Fprintf(w, "  gate    %s, run by hi after each round in a container without network (%s)\n", loop.Validate, data)
			fmt.Fprintf(w, "  keeps   a result only if it %s and its validation is no worse than the highest so far", beats)
			if loop.ValidateSlack > 0 {
				fmt.Fprintf(w, " by more than %s", formatScore(loop.ValidateSlack))
			}
			fmt.Fprintf(w, "; hi commits it to %s\n", loop.Branch)
			if loop.Folds > 0 {
				fmt.Fprintf(w, "  folds   %s\n", loop.foldsText())
			}
		} else {
			fmt.Fprintf(w, "  keeps   a result only if it %s; hi commits it to %s\n", beats, run.Loop.Branch)
		}
	} else {
		fmt.Fprintf(w, "  check   %s, run by hi in each box when its agent ends\n", run.Check)
	}
	if run.MaxSeconds > 0 {
		fmt.Fprintf(w, "  limit   %s for each agent\n", formatDuration(time.Duration(run.MaxSeconds)*time.Second))
	} else {
		fmt.Fprintln(w, "  limit   none; --max sets one for each agent")
	}
	if loop := run.Loop; loop != nil {
		fmt.Fprintf(w, "  stops   %s\n", loop.stopsText())
		if loop.Rounds > 0 {
			fmt.Fprintf(w, "  cost    up to %d agent runs; after the first round hi knows what a round costs\n", n*loop.Rounds)
		} else {
			fmt.Fprintf(w, "  cost    %d agent runs a round, with no end set\n", n)
		}
		if loop.Budget > 0 && containsAny(run.Options.Agents, "codex", "hermes") {
			fmt.Fprintln(w, "Note: --budget counts what Claude Code reports at API prices (on a subscription, usage, not a bill); Codex reports only tokens.")
		}
		if loop.Rounds == 0 && loop.Deadline.IsZero() && loop.Budget == 0 && loop.Patience == 0 {
			fmt.Fprintf(w, "Note: nothing ends this run but hi agent best-of stop %s.\n", run.ID)
		}
	} else {
		fmt.Fprintf(w, "  cost    about %d times the tokens of one run\n", n)
	}
	if options.gpu && n > 2 && run.Score == "" {
		fmt.Fprintf(w, "Note: the %d boxes share one GPU and its memory.\n", n)
	}
	if options.yes {
		return nil
	}
	if !isTerminal(stdin) {
		return errors.New("best-of needs confirmation; rerun with --yes once the cost is agreed")
	}
	fmt.Fprint(w, "Start? [y/N] ")
	if !answeredYes(stdin) {
		return errors.New("nothing was started")
	}
	return nil
}

func containsAny(list []string, items ...string) bool {
	for _, item := range items {
		if slices.Contains(list, item) {
			return true
		}
	}
	return false
}

// bestOfBoxCommand wraps an agent's command: the agent runs under the time
// limit, whatever it left running is stopped, the files it left are
// snapshotted as a git tree, and then the check and the score run on that
// state. With turn, the check and score wait until hi puts a go file in
// /box/turn, so scores are taken one box at a time. check.json holds the
// exit statuses and times; the box exits with the agent's status.
func bestOfBoxCommand(command []string, limit time.Duration, turn bool) []string {
	results := "/box/home/" + agentResultDir
	run := `"$@"`
	if limit > 0 {
		run = fmt.Sprintf(`timeout -k 30 %d "$@"`, int(limit/time.Second))
	}
	script := `start=$(date +%s); ` + run + `; status=$?; ended=$(date +%s); ` +
		`kill -9 -1 2>/dev/null; ` +
		`git add -A >/dev/null 2>&1 && git write-tree > ` + results + `/tree.txt 2>/dev/null; ` +
		`printf '{"agent_exit":%d,"agent_seconds":%d}\n' "$status" $((ended-start)) > ` + results + `/agent.json; `
	if turn {
		script += `while [ ! -e /box/turn/go ]; do sleep 2; done; `
	}
	script += `checked=$(date +%s); check=0; ` +
		`if [ -n "$HI_CHECK" ]; then sh -c "$HI_CHECK" < /dev/null > ` + results + `/check.log 2>&1; check=$?; fi; ` +
		`scored=$(date +%s); score=255; ` +
		`if [ -n "$HI_SCORE" ] && [ "$check" = 0 ]; then timeout -k 10 "${HI_SCORE_MAX:-0}" sh -c "$HI_SCORE" < /dev/null > ` + results + `/score.log 2>&1; score=$?; fi; ` +
		`finished=$(date +%s); ` +
		`printf '{"agent_exit":%d,"agent_seconds":%d,"check_exit":%d,"check_seconds":%d,"score_exit":%d,"score_seconds":%d}\n' ` +
		`"$status" $((ended-start)) "$check" $((scored-checked)) "$score" $((finished-scored)) > ` + results + `/check.json; ` +
		`exit $status`
	return append([]string{"sh", "-c", script, "sh"}, command...)
}

// bestOfExtraHosts is what the first box was allowed beyond its preset and
// its own agent's hosts, for the boxes after it.
func bestOfExtraHosts(meta boxMeta, agent string, allow []string) []string {
	hosts := append([]string{}, allow...)
	data, err := os.ReadFile(boxStateFile(meta.Name, "allow"))
	if err != nil {
		return hosts
	}
	skip := append(boxPresetHosts(meta.Network), agentHosts[agent]...)
	if meta.Data {
		skip = append(skip, boxDataHosts...)
	}
	for _, host := range strings.Split(string(data), "\n") {
		if host = strings.TrimSpace(host); host != "" && !slices.Contains(skip, host) && !slices.Contains(hosts, host) {
			hosts = append(hosts, host)
		}
	}
	return hosts
}

func bestOfNameBase(project string) string {
	base := strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(project), "-"), "-")
	if base == "" {
		base = "box"
	}
	if len(base) > 24 {
		base = strings.TrimRight(base[:24], "-")
	}
	return base
}

// claimStateID makes the folder of a run's ID under dir, which no other
// start has made: when *id is taken meanwhile, the next one, from next.
func claimStateID(dir string, id *string, next func() string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for range 1000 {
		err := os.Mkdir(filepath.Join(dir, *id), 0o700)
		if err == nil {
			return nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return err
		}
		*id = next()
	}
	return errors.New("no free run number")
}

func nextBestOfID() string {
	entries, _ := os.ReadDir(bestOfStateFile())
	highest := 0
	for _, entry := range entries {
		if number, err := strconv.Atoi(strings.TrimPrefix(entry.Name(), "b-")); err == nil && number > highest {
			highest = number
		}
	}
	return fmt.Sprintf("b-%d", highest+1)
}

func saveBestOf(run *bestOfRun) error {
	data, err := json.MarshalIndent(run, "", "  ")
	if err != nil {
		return err
	}
	path := bestOfStateFile(run.ID, "run.json")
	return writeFileAtomic(path, append(data, '\n'), 0o600)
}

func loadBestOf(id string) (bestOfRun, error) {
	var run bestOfRun
	data, err := os.ReadFile(bestOfStateFile(id, "run.json"))
	if err != nil {
		return run, fmt.Errorf("no best-of run %s; hi agent best-of ls lists them", id)
	}
	return run, json.Unmarshal(data, &run)
}
