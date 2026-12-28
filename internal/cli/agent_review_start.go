package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// hi agent review: the plan, the questions, and the start.

func startReview(folder string, flags reviewFlags, stdin io.Reader, stdout, stderr io.Writer) error {
	info := stdout
	if flags.json {
		info = stderr
	}
	id, source := nextReviewID(), ""
	cleanup := func() {}
	if reviewIsURL(folder) {
		// A repository from elsewhere is cloned into the review's folder,
		// running nothing from it, and goes with the review.
		source = folder
		if err := claimStateID(reviewStateFile(), &id, nextReviewID); err != nil {
			return err
		}
		os.Chmod(reviewStateFile(), 0o700)
		cleanup = func() { os.RemoveAll(reviewStateFile(id)) }
		fmt.Fprintf(info, "Fetching %s; nothing from it runs on this machine.\n", source)
		folder = reviewStateFile(id, "source")
		if err := reviewFetch(source, folder); err != nil {
			cleanup()
			return err
		}
	}
	rv, err := planReview(folder, flags, id, source)
	if err != nil {
		cleanup()
		return err
	}
	if err := confirmReview(rv, flags.yes, stdin, info); err != nil {
		cleanup()
		return err
	}
	// The review starts now, not when the question was asked.
	rv.Created = time.Now().UTC()
	if source == "" {
		// Claimed, so two reviews that asked at once don't share one.
		if err := claimStateID(reviewStateFile(), &rv.ID, nextReviewID); err != nil {
			return err
		}
	} else if err := os.MkdirAll(reviewStateFile(rv.ID), 0o700); err != nil {
		return err
	}
	os.Chmod(reviewStateFile(), 0o700)
	if err := snapshotReview(rv); err != nil {
		os.RemoveAll(reviewStateFile(rv.ID))
		return err
	}
	fail := func(err error) error {
		reviewDropRef(*rv)
		os.RemoveAll(reviewStateFile(rv.ID))
		return err
	}
	// What changed since is worked out on the snapshot, uncommitted
	// changes included.
	if rv.Since != "" {
		if err := reviewSince(rv, rv.Since); err != nil {
			return fail(err)
		}
	}
	if rv.earlier != nil {
		data, err := json.Marshal(rv.earlier)
		if err == nil {
			err = os.WriteFile(reviewStateFile(rv.ID, "compare.json"), data, 0o600)
		}
		if err != nil {
			return fail(err)
		}
	}
	for _, path := range rv.Paths {
		if !reviewGitExists(rv.Root, rv.Commit, path) {
			reviewDropRef(*rv)
			os.RemoveAll(reviewStateFile(rv.ID))
			return fmt.Errorf("--path %s isn't in %s", path, shortCommit(rv.Commit))
		}
	}
	if err := saveReview(rv); err != nil {
		return err
	}
	if err := reviewSpawn(rv.ID, rv.Root); err != nil {
		reviewDropRef(*rv)
		os.RemoveAll(reviewStateFile(rv.ID))
		return fmt.Errorf("starting the review: %w", err)
	}
	if flags.detach && flags.json {
		return printReviewJSON(*rv, stdout)
	}
	if flags.detach || !isTerminal(stdin) && !flags.json {
		fmt.Fprintf(info, "%s runs in the background.\n  hi agent review watch %s   follow it\n  hi agent review show %s    its findings, once it ends\n  hi agent review stop %s    stop it and keep what's done\n",
			rv.ID, rv.ID, rv.ID, rv.ID)
		return nil
	}
	if err := followReview(rv.ID, info); err != nil {
		return err
	}
	if flags.json {
		final, err := loadReview(rv.ID)
		if err != nil {
			return err
		}
		return printReviewJSON(final, stdout)
	}
	return nil
}

// planReview checks the flags and works out the runs, before anything is
// made.
func planReview(folder string, flags reviewFlags, id, source string) (*review, error) {
	start := firstNonEmpty(folder, ".")
	absolute, err := filepath.Abs(start)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(absolute); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("%s isn't a folder", start)
	}
	root := boxGit(absolute, "rev-parse", "--show-toplevel")
	if root == "" {
		return nil, fmt.Errorf("%s isn't in a git repository; hi agent review reviews one commit of a repository", start)
	}
	head := boxGit(root, "rev-parse", "--verify", "-q", "HEAD")
	if head == "" {
		return nil, errors.New("the repository has no commits yet; commit something to review")
	}
	rv := &review{ID: id, Source: source, Root: root, Head: head, Created: time.Now().UTC(), State: "running", Runs: []reviewRun{}, Findings: []reviewFinding{}}
	rv.By = firstNonEmpty(boxGit(root, "config", "user.name"), os.Getenv("USER"))

	// A subfolder narrows the review to it.
	if real, _ := filepath.EvalSymlinks(absolute); real != "" {
		absolute = real
	}
	if realRoot, _ := filepath.EvalSymlinks(root); realRoot != "" && absolute != realRoot {
		if rel, err := filepath.Rel(realRoot, absolute); err == nil && !strings.HasPrefix(rel, "..") {
			rv.Paths = append(rv.Paths, filepath.ToSlash(rel))
		}
	}
	for _, path := range flags.paths {
		path = strings.Trim(filepath.ToSlash(filepath.Clean(strings.TrimSpace(path))), "/")
		if path == "" || path == "." || strings.HasPrefix(path, "..") {
			return nil, usageError{"--path is a folder inside the repository, such as --path api"}
		}
		rv.Paths = append(rv.Paths, path)
	}

	if flags.ref != "" {
		if rv.Commit = boxGit(root, "rev-parse", "--verify", "-q", flags.ref+"^{commit}"); rv.Commit == "" {
			return nil, fmt.Errorf("--ref %s isn't a commit in this repository", flags.ref)
		}
		rv.Ref = flags.ref
	} else {
		rv.Commit = head
		rv.Dirty = boxGit(root, "status", "--porcelain", "--untracked-files=normal") != ""
	}

	switch areas := strings.TrimSpace(flags.areas); areas {
	case "":
		rv.Areas = []string{"security", "correctness"}
	case "all":
		rv.Areas = append([]string{}, reviewAreas...)
	default:
		for _, area := range strings.Split(areas, ",") {
			if area = strings.TrimSpace(area); reviewAreaBriefs[strings.ToLower(area)] != "" {
				area = strings.ToLower(area)
			} else if area != "" {
				name, brief, err := reviewBrief(area, root, source == "")
				if err != nil {
					return nil, err
				}
				if rv.Briefs == nil {
					rv.Briefs = map[string]string{}
				}
				area, rv.Briefs[name] = name, brief
			}
			if area != "" && !slices.Contains(rv.Areas, area) {
				rv.Areas = append(rv.Areas, area)
			}
		}
	}
	if rv.Passes = 1; flags.passes != "" {
		if rv.Passes, err = strconv.Atoi(flags.passes); err != nil || rv.Passes < 1 || rv.Passes > reviewMaxPasses {
			return nil, usageError{fmt.Sprintf("--passes is 1 to %d, not %q", reviewMaxPasses, flags.passes)}
		}
	}
	if rv.Parallel = 3; flags.parallel != "" {
		if rv.Parallel, err = strconv.Atoi(flags.parallel); err != nil || rv.Parallel < 1 || rv.Parallel > bestOfMaxBoxes {
			return nil, usageError{fmt.Sprintf("--parallel is 1 to %d, not %q", bestOfMaxBoxes, flags.parallel)}
		}
	}
	limit := 30 * time.Minute
	if flags.limit != "" {
		if limit, err = time.ParseDuration(flags.limit); err != nil || limit < time.Minute {
			return nil, usageError{fmt.Sprintf("--max is a duration of a minute or more, such as 45m or 2h, not %q", flags.limit)}
		}
	}
	rv.MaxSeconds = int(limit / time.Second)
	if flags.budget != "" {
		if rv.Budget, err = strconv.ParseFloat(strings.TrimPrefix(flags.budget, "$"), 64); err != nil || rv.Budget <= 0 {
			return nil, usageError{fmt.Sprintf("--budget is dollars, such as --budget 20, not %q", flags.budget)}
		}
	}
	if flags.since != "" {
		if rv.SinceCommit = boxGit(root, "rev-parse", "--verify", "-q", flags.since+"^{commit}"); rv.SinceCommit == "" {
			return nil, fmt.Errorf("--since %s isn't a commit in this repository", flags.since)
		}
		rv.Since = flags.since
	}
	if flags.compare != "" {
		earlier, err := loadReviewCompare(flags.compare)
		if err != nil {
			return nil, err
		}
		rv.Compare = &reviewCompare{From: flags.compare, FromID: earlier.ID, FromCommit: earlier.Commit, FromDate: earlier.Created, Items: []reviewCompareItem{}}
		rv.earlier = &earlier
	}
	rv.SARIF = flags.sarif
	if rv.Name = strings.TrimSpace(flags.name); len(rv.Name) > 60 || strings.ContainsAny(rv.Name, "/\n") {
		return nil, usageError{"--name is the project's name, such as --name payments"}
	}
	if flags.fixes != "" {
		data, err := os.ReadFile(flags.fixes)
		if err == nil {
			err = json.Unmarshal(data, &rv.Fixes)
		}
		if err != nil {
			return nil, fmt.Errorf("--fixes: %w", err)
		}
	}
	if flags.out != "" {
		if rv.Out, err = filepath.Abs(flags.out); err != nil {
			return nil, err
		}
	}
	if flags.context != "" {
		data, err := os.ReadFile(flags.context)
		if err != nil {
			return nil, fmt.Errorf("--context: %w", err)
		}
		if len(data) > reviewMaxContext {
			return nil, fmt.Errorf("--context is %d KB; keep it under %d KB, the facts the reviewers can't see in the code", len(data)>>10, reviewMaxContext>>10)
		}
		rv.Context = strings.TrimSpace(string(data))
	}

	if flags.payers != "" {
		data, err := os.ReadFile(flags.payers)
		if err == nil {
			err = json.Unmarshal(data, &rv.Payers)
		}
		for _, payer := range rv.Payers {
			if err == nil {
				err = payer.check()
			}
		}
		if err != nil {
			return nil, fmt.Errorf("--payers: %w", err)
		}
	}
	kinds, models, err := bestOfAgents(flags.agents, "", rv.Payers)
	if err != nil {
		return nil, err
	}
	for i := range models {
		models[i] = firstNonEmpty(models[i], defaultAgentModel(kinds[i]))
	}
	for a, area := range rv.Areas {
		for pass := 1; pass <= rv.Passes; pass++ {
			k := (a + pass - 1) % len(kinds)
			billing, metered := rv.billing(kinds[k])
			rv.Runs = append(rv.Runs, reviewRun{ID: fmt.Sprintf("%s-%d", area, pass), Kind: "investigate", Area: area,
				Agent: kinds[k], Model: models[k], State: "waiting", Billing: billing, Metered: metered})
		}
	}
	if flags.judge != "" {
		judges, judgeModels, err := parseBestOfAgents(flags.judge)
		if err != nil {
			return nil, err
		}
		if len(judges) != 1 {
			return nil, usageError{"--judge names one agent, such as --judge codex"}
		}
		if err := agentReadyFor(judges[0], rv.Payers[judges[0]]); err != nil {
			return nil, err
		}
		rv.Judges, rv.JudgeModels = judges, []string{firstNonEmpty(judgeModels[0], defaultAgentModel(judges[0]))}
	} else {
		// The investigators' agents, then the other agents ready here.
		for i, kind := range kinds {
			if !slices.Contains(rv.Judges, kind) {
				rv.Judges, rv.JudgeModels = append(rv.Judges, kind), append(rv.JudgeModels, models[i])
			}
		}
		for _, kind := range agentOrder {
			if !slices.Contains(rv.Judges, kind) && agentReady(kind) == nil {
				rv.Judges, rv.JudgeModels = append(rv.Judges, kind), append(rv.JudgeModels, defaultAgentModel(kind))
			}
		}
		// Only the judges a finding can go to: for each investigator's
		// agent, the first that isn't it.
		var judges, judgeModels []string
		for j, judge := range rv.Judges {
			for _, kind := range kinds {
				if reviewJudgeFor(rv.Judges, kind) == judge && !slices.Contains(judges, judge) {
					judges, judgeModels = append(judges, judge), append(judgeModels, rv.JudgeModels[j])
				}
			}
		}
		rv.Judges, rv.JudgeModels = judges, judgeModels
	}
	return rv, nil
}

// confirmReview says what the review will do and cost, and asks.
func confirmReview(rv *review, yes bool, stdin io.Reader, w io.Writer) error {
	what := shortCommit(rv.Commit)
	switch {
	case rv.Ref != "":
		what = rv.Ref + " (" + what + ")"
	case rv.Dirty:
		what += " with your uncommitted changes"
	}
	where := homeTilde(rv.Root)
	if rv.Source != "" {
		where = rv.Source
	}
	fmt.Fprintf(w, "Review %s of %s at %s.\n", rv.ID, where, what)
	if len(rv.Paths) > 0 {
		fmt.Fprintf(w, "  only       %s\n", strings.Join(rv.Paths, ", "))
	}
	if rv.Since != "" {
		fmt.Fprintf(w, "  focus      what changed since %s (%s)\n", rv.Since, shortCommit(rv.SinceCommit))
	}
	for _, area := range rv.Areas {
		if rv.Briefs[area] != "" {
			fmt.Fprintf(w, "  brief      %s: %s\n", area, reviewLine(rv.Briefs[area], 70))
		}
	}
	fmt.Fprintf(w, "  areas      %s\n", strings.Join(rv.Areas, ", "))
	var runs []string
	for _, run := range rv.Runs {
		runs = append(runs, fmt.Sprintf("%s (%s)", run.ID, run.Agent))
	}
	fmt.Fprintf(w, "  reviewers  %s: %s\n", plural(len(rv.Runs), "run"), strings.Join(runs, ", "))
	fmt.Fprintf(w, "  checking   %s\n", reviewJudgeText(*rv))
	fmt.Fprintln(w, "  boxes      locked network (each agent's own hosts only), hi's image, the project's agent settings off;")
	fmt.Fprintln(w, "             agents are told to read, not run, and nothing they change is kept")
	if rv.Context != "" {
		fmt.Fprintf(w, "  context    %s given to every agent\n", plural(len(strings.Split(rv.Context, "\n")), "line"))
	} else {
		fmt.Fprintln(w, "  context    none: findings will say what they assume; --context tells the agents how the app is run")
	}
	fmt.Fprintf(w, "  limit      %s for each run, %d at once\n", formatDuration(time.Duration(rv.MaxSeconds)*time.Second), rv.Parallel)
	if rv.Budget > 0 {
		fmt.Fprintf(w, "  budget     $%.2f: no run starts once it's spent; runs already going can take it over\n", rv.Budget)
	} else {
		fmt.Fprintln(w, "  budget     none; --budget sets one")
	}
	seen := map[string]bool{}
	var paid []string
	for _, kind := range append(reviewRunAgents(*rv), rv.Judges...) {
		if seen[kind] {
			continue
		}
		seen[kind] = true
		billing, _ := rv.billing(kind)
		paid = append(paid, fmt.Sprintf("%s: %s", kind, firstNonEmpty(billing, "unknown")))
	}
	fmt.Fprintf(w, "  paid       %s\n", strings.Join(paid, "; "))
	if containsAny(append(reviewRunAgents(*rv), rv.Judges...), "codex") && rv.Budget > 0 {
		fmt.Fprintln(w, "             Codex reports only tokens, so its runs don't count against --budget")
	}
	fmt.Fprintf(w, "  code goes  to %s, as with any hi agent run\n", reviewProviders(*rv))
	report := homeTilde(reviewStateFile(rv.ID)) + ", readable only by you"
	if rv.SARIF {
		report += "; with report.sarif"
	}
	if rv.Out != "" {
		report += "; and a copy in " + homeTilde(rv.Out)
	}
	fmt.Fprintf(w, "  report     %s\n", report)
	if rv.Compare != nil {
		fmt.Fprintf(w, "  compare    with %s (%s, at %s)\n", rv.Compare.FromID, rv.Compare.FromDate.Format("2006-01-02"), shortCommit(rv.Compare.FromCommit))
	}
	if yes {
		return nil
	}
	if !isTerminal(stdin) {
		return errors.New("hi agent review needs confirmation; rerun with --yes once the cost is agreed")
	}
	fmt.Fprint(w, "Start? [y/N] ")
	if !answeredYes(stdin) {
		return errors.New("nothing was started")
	}
	return nil
}

func reviewRunAgents(rv review) []string {
	var kinds []string
	for _, run := range rv.Runs {
		if run.Kind == "investigate" && !slices.Contains(kinds, run.Agent) {
			kinds = append(kinds, run.Agent)
		}
	}
	return kinds
}

func reviewJudgeText(rv review) string {
	investigators := reviewRunAgents(rv)
	if len(rv.Judges) == 1 && slices.Contains(investigators, rv.Judges[0]) {
		return fmt.Sprintf("%s checks every finding, in a fresh session", rv.Judges[0])
	}
	if len(rv.Judges) == 1 {
		return fmt.Sprintf("%s checks every finding", rv.Judges[0])
	}
	return fmt.Sprintf("each finding by an agent that didn't raise it (%s)", strings.Join(rv.Judges, ", "))
}

func reviewProviders(rv review) string {
	names := map[string]string{"claude": "Anthropic", "codex": "OpenAI", "hermes": "OpenRouter", "agy": "Google"}
	var providers []string
	for _, kind := range append(reviewRunAgents(rv), rv.Judges...) {
		if name := names[kind]; !slices.Contains(providers, name) {
			providers = append(providers, name)
		}
	}
	return strings.Join(providers, " and ")
}

// snapshotReview freezes what's reviewed as a commit under
// refs/hi-review/<id>. A working tree with changes becomes a commit on
// HEAD, made through a temporary index, so the branch, the index, and the
// files stay as they were. Ignored files stay out, as they would in a
// commit.
func snapshotReview(rv *review) error {
	if rv.Dirty {
		commit, err := snapshotWorkingTree(rv.Root, rv.Head, reviewStateFile(rv.ID, "index"), "hi agent review", "review@hi5.sh", "hi agent review "+rv.ID+": the working tree")
		if err != nil {
			return err
		}
		rv.Commit = commit
	}
	if boxGit(rv.Root, "update-ref", "refs/hi-review/"+rv.ID, rv.Commit) == "" && boxGit(rv.Root, "rev-parse", "-q", "--verify", "refs/hi-review/"+rv.ID) == "" {
		return fmt.Errorf("couldn't keep the snapshot at refs/hi-review/%s", rv.ID)
	}
	return nil
}

// snapshotWorkingTree commits the working tree on head through a temporary
// index, so the branch, the index, and the files stay as they were.
func snapshotWorkingTree(root, head, index, name, email, message string) (string, error) {
	defer os.Remove(index)
	git := func(args ...string) (string, error) {
		command := appGitCommand(root, args...)
		command.Env = append(os.Environ(), "GIT_INDEX_FILE="+index)
		var out, errs bytes.Buffer
		command.Stdout, command.Stderr = &out, &errs
		if err := command.Run(); err != nil {
			return "", fmt.Errorf("git %s: %s", args[0], qFirstLine(errs.String(), err.Error()))
		}
		return strings.TrimSpace(out.String()), nil
	}
	if _, err := git("read-tree", head); err != nil {
		return "", err
	}
	if _, err := git("add", "-A"); err != nil {
		return "", err
	}
	tree, err := git("write-tree")
	if err != nil {
		return "", err
	}
	return git("-c", "user.name="+name, "-c", "user.email="+email, "commit-tree", tree, "-p", head, "-m", message)
}

func reviewDropRef(rv review) {
	boxGit(rv.Root, "update-ref", "-d", "refs/hi-review/"+rv.ID)
}

func reviewGitExists(root, commit, path string) bool {
	return boxCommand(nil, io.Discard, io.Discard, "git", "-C", root, "cat-file", "-e", commit+":"+path) == nil
}

func nextReviewID() string {
	entries, _ := os.ReadDir(reviewStateFile())
	highest := 0
	for _, entry := range entries {
		if number, err := strconv.Atoi(strings.TrimPrefix(entry.Name(), "r-")); err == nil && number > highest {
			highest = number
		}
	}
	return fmt.Sprintf("r-%d", highest+1)
}

func saveReview(rv *review) error {
	data, err := json.MarshalIndent(rv, "", "  ")
	if err != nil {
		return err
	}
	path := reviewStateFile(rv.ID, "review.json")
	return writeFileAtomic(path, append(data, '\n'), 0o600)
}

func loadReview(id string) (review, error) {
	var rv review
	data, err := os.ReadFile(reviewStateFile(id, "review.json"))
	if err != nil {
		return rv, fmt.Errorf("no review %s; hi agent review ls lists them", id)
	}
	if err := json.Unmarshal(data, &rv); err != nil {
		return rv, err
	}
	// A review whose process is gone, without having ended, was cut off.
	if rv.State == "running" && (rv.PID == 0 && time.Since(rv.Created) > time.Minute || rv.PID > 0 && !processIsHi(rv.PID)) {
		rv.State, rv.Reason = "failed", "the review's process ended before the review did"
	}
	return rv, nil
}

// homeTilde writes a path in the home folder with ~.
func homeTilde(path string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(path, home+"/") {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}
