package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// The review's own process: it runs the agents and keeps the state.

// driveReview runs the investigations, checks their evidence, runs the
// adjudications, and writes the report. It runs in a process of its own,
// so the review outlives the terminal.
func driveReview(id string, log io.Writer) error {
	rv, err := loadReview(id)
	if err != nil {
		return err
	}
	rv.PID, rv.State, rv.Reason = os.Getpid(), "running", ""
	if err := saveReview(&rv); err != nil {
		return err
	}
	finish := func(state, reason string) error {
		rv.State, rv.Reason, rv.PID, rv.Phase, rv.Ended = state, reason, 0, "", time.Now().UTC()
		settleReview(&rv)
		fmt.Fprintf(log, "%s: %s %s\n", time.Now().Format(time.DateTime), state, reason)
		if err := saveReview(&rv); err != nil {
			return err
		}
		return writeReviewReport(rv)
	}
	if stopped := playReview(&rv, "investigate", log); stopped {
		collectReviewFindings(&rv)
		return finish("stopped", "stopped with hi agent review stop")
	}
	collectReviewFindings(&rv)
	planReviewJudges(&rv)
	if err := saveReview(&rv); err != nil {
		return err
	}
	if stopped := playReview(&rv, "adjudicate", log); stopped {
		return finish("stopped", "stopped with hi agent review stop")
	}
	investigated := 0
	for _, run := range rv.Runs {
		if run.Kind == "investigate" && run.State == "done" {
			investigated++
		}
	}
	if investigated == 0 {
		return finish("failed", "no investigation finished; hi agent review show "+rv.ID+" says why")
	}
	return finish("done", "")
}

func reviewStopRequested(id string) bool { return fileExists(reviewStateFile(id, "stop")) }

func reviewSpent(rv review) float64 {
	spent := 0.0
	for _, run := range rv.Runs {
		spent += run.CostUSD
	}
	return spent
}

// playReview starts the runs of one kind, up to --parallel at once, and
// collects each as it ends. It reports whether the review was stopped.
func playReview(rv *review, kind string, log io.Writer) bool {
	for {
		if reviewStopRequested(rv.ID) {
			for i := range rv.Runs {
				run := &rv.Runs[i]
				switch {
				case run.Kind != kind:
				case run.State == "running":
					reviewEndRun(*rv, run)
					run.State, run.Note = "stopped", "stopped before it finished"
				case run.State == "waiting":
					run.State, run.Note = "skipped", "the review was stopped"
				}
			}
			saveReview(rv)
			return true
		}
		running, waiting := 0, 0
		for i := range rv.Runs {
			run := &rv.Runs[i]
			if run.Kind != kind || run.State != "running" {
				continue
			}
			if bestOfBoxRunning(run.Box) {
				running++
				continue
			}
			collectReviewRun(rv, run)
			fmt.Fprintf(log, "%s: %s (%s) %s\n", time.Now().Format(time.DateTime), run.ID, run.Agent, describeReviewRun(*run))
			saveReview(rv)
		}
		for i := range rv.Runs {
			run := &rv.Runs[i]
			if run.Kind != kind || run.State != "waiting" {
				continue
			}
			if running >= rv.Parallel {
				waiting++
				continue
			}
			if spent := reviewSpent(*rv); rv.Budget > 0 && spent >= rv.Budget {
				run.State, run.Note = "skipped", fmt.Sprintf("the budget ($%.2f) was spent", rv.Budget)
				continue
			}
			if err := startReviewRun(rv, run, log); err != nil {
				run.State, run.Note = "failed", "didn't start: "+err.Error()
				fmt.Fprintf(log, "%s: %s didn't start: %v\n", time.Now().Format(time.DateTime), run.ID, err)
			} else {
				running++
			}
			saveReview(rv)
		}
		phase := reviewPhaseText(*rv, kind)
		if phase != rv.Phase {
			rv.Phase = phase
			saveReview(rv)
		}
		if running == 0 && waiting == 0 {
			return false
		}
		time.Sleep(reviewPoll)
	}
}

func reviewPhaseText(rv review, kind string) string {
	total, ended := 0, 0
	for _, run := range rv.Runs {
		if run.Kind == kind {
			total++
			if run.State != "waiting" && run.State != "running" {
				ended++
			}
		}
	}
	if kind == "investigate" {
		return fmt.Sprintf("investigating: %d of %d done", ended, total)
	}
	return fmt.Sprintf("checking findings: %d of %d done", ended, total)
}

func describeReviewRun(run reviewRun) string {
	text := run.State
	switch run.State {
	case "done":
		if run.Kind == "investigate" {
			text = "found " + plural(run.Found, "thing")
			if run.Found == 0 {
				text = "found nothing to report"
			}
		} else {
			text = "checked " + plural(run.Found, "finding")
		}
	case "failed", "skipped", "stopped":
		if run.Note != "" {
			text += ": " + run.Note
		}
	}
	if run.TimedOut && run.State == "done" {
		text += ", then ran out of time"
	}
	var parts []string
	if run.Seconds > 0 {
		parts = append(parts, formatAgentElapsed(time.Duration(run.Seconds)*time.Second))
	}
	if run.CostUSD > 0 {
		parts = append(parts, fmt.Sprintf("$%.2f", run.CostUSD))
	}
	if len(parts) > 0 {
		text += " (" + strings.Join(parts, ", ") + ")"
	}
	return text
}

// budgetShare is one run's part of a budget when atOnce runs go at one
// time: what is left, in equal parts. What a run doesn't spend is there
// for the runs after it.
func budgetShare(budget, spent float64, atOnce int) float64 {
	return max((budget-spent)/float64(max(atOnce, 1)), 0.01)
}

// startReviewRun starts one run's box on the reviewed commit.
func startReviewRun(rv *review, run *reviewRun, log io.Writer) error {
	task, err := reviewTask(*rv, *run)
	if err != nil {
		return err
	}
	box := boxOptions{network: "locked", memory: "16g", untrusted: true, model: run.Model,
		words: []string{task}, from: rv.Commit, maxTime: time.Duration(rv.MaxSeconds) * time.Second}
	box.name = reviewBoxName(*rv, *run)
	box.branch = "hi-review/" + rv.ID + "/" + run.ID
	box.payer = rv.Payers[run.Agent]
	if _, metered := rv.billing(run.Agent); metered && run.Agent == "claude" && rv.Budget > 0 {
		// A share of what is left: the runs that go at one time each got
		// all of it, and spent the budget once each.
		atOnce := 0
		for _, other := range rv.Runs {
			if _, metered := rv.billing(other.Agent); metered && other.Agent == "claude" && other.Kind == run.Kind && (other.State == "waiting" || other.State == "running") {
				atOnce++
			}
		}
		box.budgetUSD = budgetShare(rv.Budget, reviewSpent(*rv), min(atOnce, rv.Parallel))
	}
	// A box or branch left from an earlier attempt at this run goes first.
	if meta, err := loadBoxMeta(box.name); err == nil {
		reviewRemoveBox(*rv, meta)
	}
	if boxGit(rv.Root, "rev-parse", "--verify", "-q", "refs/heads/"+box.branch) != "" {
		boxGit(rv.Root, "branch", "-D", box.branch)
	}
	meta, err := startBox(run.Agent, box, nil, log, log)
	if err != nil {
		return err
	}
	run.Box, run.State, run.Started = meta.Name, "running", time.Now().UTC().Format(time.RFC3339)
	return nil
}

// billing is what an agent's runs in the review are paid with.
func (rv *review) billing(kind string) (plan string, metered bool) {
	if payer := rv.Payers[kind]; payer != nil && payer.Provider == appProviderOpenRouter {
		return "OpenRouter, per call", true
	}
	return agentBilling(kind)
}

// reviewProjectName is what a review calls the project: --name, the
// repository's name from its URL, or its folder's.
func reviewProjectName(rv review) string {
	switch {
	case rv.Name != "":
		return rv.Name
	case rv.Source != "":
		return strings.TrimSuffix(path.Base(strings.TrimRight(rv.Source, "/")), ".git")
	}
	return filepath.Base(rv.Root)
}

func reviewBoxName(rv review, run reviewRun) string {
	base := bestOfNameBase(reviewProjectName(rv))
	name := fmt.Sprintf("%s-%s-%s", base, rv.ID, run.ID)
	if len(name) > 40 {
		name = fmt.Sprintf("%s-%s-%s", base[:max(1, len(base)-(len(name)-40))], rv.ID, run.ID)
	}
	return strings.Trim(name, "-")
}

// collectReviewRun reads what a run's agent left, keeps it, and removes the
// box, its worktree, and its branch: nothing an agent changed is kept.
func collectReviewRun(rv *review, run *reviewRun) {
	meta, err := loadBoxMeta(run.Box)
	if err != nil {
		run.State, run.Note = "failed", "its box is gone"
		return
	}
	engine := boxEngine{name: meta.Engine}
	if engine.bin, err = boxLookPath(meta.Engine); err != nil {
		run.State, run.Note = "failed", meta.Engine+" isn't installed now"
		return
	}
	engine.output("stop", "-t", "2", "hi-box-"+meta.Name+"-proxy")
	report := collectAgentReport(engine, meta)
	run.CostUSD, run.Seconds = report.CostUSD, report.Seconds
	run.Model = firstNonEmpty(report.Model, run.Model)
	if data, err := boxedReadFileLimit(boxStateFile(meta.Name, "home"), boxStateFile(meta.Name, "home", agentResultDir, "agent.json"), 1<<20); err == nil {
		var timed struct {
			Exit    int `json:"agent_exit"`
			Seconds int `json:"agent_seconds"`
		}
		if json.Unmarshal(data, &timed) == nil {
			run.TimedOut = timed.Exit == 124 || timed.Exit == 137
			run.Seconds = firstPositive(timed.Seconds, run.Seconds)
		}
	}
	name := "findings.json"
	if run.Kind == "adjudicate" {
		name = "verdicts.json"
	}
	// The box's home is the box's: a link there, or a file without end, is
	// not what the review reads (app_boxed.go).
	home := boxStateFile(meta.Name, "home")
	data, err := boxedReadFile(home, filepath.Join(home, agentResultDir, name))
	switch {
	case err != nil:
		run.State, run.Note = "failed", "it wrote no "+name
		if run.TimedOut {
			run.Note += "; it ran out of time"
		} else if report.Status == "failed" {
			run.Note += fmt.Sprintf("; the agent failed (exit status %d)", report.ExitCode)
		}
	default:
		if err := os.WriteFile(reviewStateFile(rv.ID, run.ID+".json"), data, 0o600); err != nil {
			run.State, run.Note = "failed", err.Error()
		} else if count, err := reviewCountResults(data, run.Kind); err != nil {
			run.State, run.Note = "failed", name+" isn't what was asked for: "+err.Error()
		} else {
			run.State, run.Found = "done", count
		}
	}
	reviewRemoveBox(*rv, meta)
}

func firstPositive(values ...int) int {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

// reviewEndRun stops a running box and removes it.
func reviewEndRun(rv review, run *reviewRun) {
	if meta, err := loadBoxMeta(run.Box); err == nil {
		reviewRemoveBox(rv, meta)
	}
}

func reviewRemoveBox(rv review, meta boxMeta) {
	engine := boxEngine{name: meta.Engine}
	if bin, err := boxLookPath(meta.Engine); err == nil {
		engine.bin = bin
		removeBox(engine, meta, true, io.Discard)
	} else {
		os.RemoveAll(boxStateFile(meta.Name))
	}
	if meta.Branch != "" && boxGit(rv.Root, "rev-parse", "--verify", "-q", "refs/heads/"+meta.Branch) != "" {
		boxGit(rv.Root, "branch", "-D", meta.Branch)
	}
}
