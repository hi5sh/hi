package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The brainstorm's own process.

// driveBrainstorm runs the ideas, all at once, then the proposal, and
// writes the report. It runs in a process of its own, so the brainstorm
// outlives the terminal.
func driveBrainstorm(id string, log io.Writer) error {
	bs, err := loadBrainstorm(id)
	if err != nil {
		return err
	}
	bs.PID, bs.State, bs.Reason = os.Getpid(), "running", ""
	if err := saveBrainstorm(&bs); err != nil {
		return err
	}
	finish := func(state, reason string) error {
		bs.State, bs.Reason, bs.PID, bs.Phase, bs.Ended = state, reason, 0, "", time.Now().UTC()
		fmt.Fprintf(log, "%s: %s %s\n", time.Now().Format(time.DateTime), state, reason)
		if err := saveBrainstorm(&bs); err != nil {
			return err
		}
		return writeBrainstormReport(bs)
	}
	if playBrainstorm(&bs, "idea", log) {
		return finish("stopped", "stopped with hi agent brainstorm stop")
	}
	ideas := 0
	for _, run := range bs.Runs {
		if run.Kind == "idea" && run.State == "done" {
			ideas++
		}
	}
	if ideas == 0 {
		for i := range bs.Runs {
			if bs.Runs[i].Kind == "proposal" {
				bs.Runs[i].State, bs.Runs[i].Note = "skipped", "no idea came back"
			}
		}
		return finish("failed", "no agent wrote an idea; hi agent brainstorm show "+bs.ID+" says why")
	}
	if playBrainstorm(&bs, "proposal", log) {
		return finish("stopped", "stopped with hi agent brainstorm stop")
	}
	return finish("done", "")
}

func brainstormSpent(bs brainstorm) float64 {
	spent := 0.0
	for _, run := range bs.Runs {
		spent += run.CostUSD
	}
	return spent
}

// playBrainstorm starts the runs of one kind, all at once, and collects
// each as it ends. It reports whether the brainstorm was stopped.
func playBrainstorm(bs *brainstorm, kind string, log io.Writer) bool {
	for {
		if fileExists(brainstormStateFile(bs.ID, "stop")) {
			for i := range bs.Runs {
				run := &bs.Runs[i]
				switch {
				case run.State == "running":
					brainstormEndRun(*bs, run)
					run.State, run.Note = "stopped", "stopped before it finished"
				case run.State == "waiting":
					run.State, run.Note = "skipped", "the brainstorm was stopped"
				}
			}
			saveBrainstorm(bs)
			return true
		}
		running := 0
		for i := range bs.Runs {
			run := &bs.Runs[i]
			if run.Kind != kind || run.State != "running" {
				continue
			}
			if bestOfBoxRunning(run.Box) {
				running++
				continue
			}
			collectBrainstormRun(bs, run)
			fmt.Fprintf(log, "%s: %s %s\n", time.Now().Format(time.DateTime), run.ID, describeBrainstormRun(*run))
			saveBrainstorm(bs)
		}
		for i := range bs.Runs {
			run := &bs.Runs[i]
			if run.Kind != kind || run.State != "waiting" {
				continue
			}
			if spent := brainstormSpent(*bs); bs.Budget > 0 && spent >= bs.Budget {
				run.State, run.Note = "skipped", fmt.Sprintf("the budget ($%.2f) was spent", bs.Budget)
				continue
			}
			if err := startBrainstormRun(bs, run, log); err != nil {
				run.State, run.Note = "failed", "didn't start: "+err.Error()
				fmt.Fprintf(log, "%s: %s didn't start: %v\n", time.Now().Format(time.DateTime), run.ID, err)
			} else {
				running++
			}
			saveBrainstorm(bs)
		}
		phase := brainstormPhaseText(*bs, kind)
		if phase != bs.Phase {
			bs.Phase = phase
			saveBrainstorm(bs)
		}
		if running == 0 {
			return false
		}
		time.Sleep(brainstormPoll)
	}
}

func brainstormPhaseText(bs brainstorm, kind string) string {
	if kind == "proposal" {
		return "writing the proposal"
	}
	total, ended := 0, 0
	for _, run := range bs.Runs {
		if run.Kind == kind {
			total++
			if run.State != "waiting" && run.State != "running" {
				ended++
			}
		}
	}
	return fmt.Sprintf("ideas: %d of %d in", ended, total)
}

func describeBrainstormRun(run brainstormRun) string {
	text := run.State
	switch run.State {
	case "done":
		text = "wrote its idea"
		if run.Kind == "proposal" {
			text = "wrote the proposal"
		}
		if len(run.Artifacts) > 0 {
			text += ", with " + plural(len(run.Artifacts), "artifact")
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

// startBrainstormRun starts one run's box on the snapshot.
func startBrainstormRun(bs *brainstorm, run *brainstormRun, log io.Writer) error {
	network := "locked"
	if bs.Web {
		network = "open"
	}
	box := boxOptions{network: network, memory: "16g", untrusted: true, model: run.Model,
		words: []string{brainstormTask(*bs, *run)}, from: bs.Commit, maxTime: time.Duration(bs.MaxSeconds) * time.Second}
	box.name = brainstormBoxName(*bs, *run)
	box.branch = "hi-brainstorm/" + bs.ID + "/" + run.ID
	for _, dir := range bs.Data {
		box.mounts = append(box.mounts, dir+":/data/"+filepath.Base(dir)+":ro")
	}
	if run.Kind == "proposal" {
		box.mounts = append(box.mounts, brainstormStateFile(bs.ID, "ideas")+":/brainstorm:ro")
	}
	if _, metered := agentBilling(run.Agent); metered && run.Agent == "claude" && bs.Budget > 0 {
		// A share of what is left, as a review's runs get (budgetShare).
		atOnce := 0
		for _, other := range bs.Runs {
			if _, metered := agentBilling(other.Agent); metered && other.Agent == "claude" && other.Kind == run.Kind && (other.State == "waiting" || other.State == "running") {
				atOnce++
			}
		}
		box.budgetUSD = budgetShare(bs.Budget, brainstormSpent(*bs), atOnce)
	}
	// A box or branch left from an earlier attempt at this run goes first.
	if meta, err := loadBoxMeta(box.name); err == nil {
		brainstormRemoveBox(*bs, meta)
	}
	if boxGit(bs.Root, "rev-parse", "--verify", "-q", "refs/heads/"+box.branch) != "" {
		boxGit(bs.Root, "branch", "-D", box.branch)
	}
	meta, err := startBox(run.Agent, box, nil, log, log)
	if err != nil {
		return err
	}
	run.Box, run.State, run.Started = meta.Name, "running", time.Now().UTC().Format(time.RFC3339)
	return nil
}

func brainstormBoxName(bs brainstorm, run brainstormRun) string {
	base := bestOfNameBase(firstNonEmpty(bs.Name, filepath.Base(bs.Root)))
	name := fmt.Sprintf("%s-%s-%s", base, bs.ID, run.ID)
	if len(name) > 40 {
		name = fmt.Sprintf("%s-%s-%s", base[:max(1, len(base)-(len(name)-40))], bs.ID, run.ID)
	}
	return strings.Trim(name, "-")
}

// collectBrainstormRun keeps what a run's agent wrote, and removes its box,
// worktree, and branch: nothing it changed in the project is kept.
func collectBrainstormRun(bs *brainstorm, run *brainstormRun) {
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
	results := boxStateFile(meta.Name, "home", agentResultDir)
	if data, err := boxedResult(meta, "agent.json"); err == nil {
		var timed struct {
			Exit    int `json:"agent_exit"`
			Seconds int `json:"agent_seconds"`
		}
		if json.Unmarshal(data, &timed) == nil {
			run.TimedOut = timed.Exit == 124 || timed.Exit == 137
			run.Seconds = firstPositive(timed.Seconds, run.Seconds)
		}
	}
	name := "response.md"
	if run.Kind == "proposal" {
		name = "proposal.md"
	}
	data, err := brainstormReadFile(filepath.Join(results, name), brainstormMaxResponse)
	switch {
	case err != nil:
		run.State, run.Note = "failed", "it wrote no "+name
		if run.TimedOut {
			run.Note += "; it ran out of time"
		} else if report.Status == "failed" {
			run.Note += fmt.Sprintf("; the agent failed (exit status %d)", report.ExitCode)
		}
	case strings.TrimSpace(string(data)) == "":
		run.State, run.Note = "failed", name+" is empty"
	default:
		folder := brainstormStateFile(bs.ID, "ideas", run.ID)
		if run.Kind == "proposal" {
			folder = brainstormStateFile(bs.ID)
		}
		err := os.MkdirAll(folder, 0o700)
		if err == nil {
			err = os.WriteFile(filepath.Join(folder, name), data, 0o600)
		}
		if err != nil {
			run.State, run.Note = "failed", err.Error() // a write that failed is no idea kept
			break
		}
		run.State = "done"
		if run.Kind == "idea" {
			run.Artifacts = keepBrainstormArtifacts(filepath.Join(results, "artifacts"), filepath.Join(folder, "artifacts"))
		}
	}
	brainstormRemoveBox(*bs, meta)
}

// brainstormReadFile reads a regular file an agent left, up to limit
// bytes; a link is refused, since it could point anywhere on the host.
func brainstormReadFile(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s isn't a file", filepath.Base(path))
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("%s is over %d KB", filepath.Base(path), limit>>10)
	}
	return os.ReadFile(path)
}

// keepBrainstormArtifacts copies the files an agent left in artifacts/,
// regular files only and within the limits, and returns their paths.
func keepBrainstormArtifacts(from, to string) []string {
	var kept []string
	total := int64(0)
	filepath.WalkDir(from, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || len(kept) >= brainstormMaxArtifacts {
			return nil
		}
		rel, err := filepath.Rel(from, path)
		if err != nil || strings.HasPrefix(rel, "..") {
			return nil
		}
		data, err := brainstormReadFile(path, brainstormMaxArtifact)
		if err != nil || total+int64(len(data)) > brainstormMaxTotal {
			return nil
		}
		target := filepath.Join(to, rel)
		if os.MkdirAll(filepath.Dir(target), 0o700) != nil || os.WriteFile(target, data, 0o600) != nil {
			return nil
		}
		total += int64(len(data))
		kept = append(kept, filepath.ToSlash(rel))
		return nil
	})
	return kept
}

func brainstormEndRun(bs brainstorm, run *brainstormRun) {
	if meta, err := loadBoxMeta(run.Box); err == nil {
		brainstormRemoveBox(bs, meta)
	}
}

func brainstormRemoveBox(bs brainstorm, meta boxMeta) {
	engine := boxEngine{name: meta.Engine}
	if bin, err := boxLookPath(meta.Engine); err == nil {
		engine.bin = bin
		removeBox(engine, meta, true, io.Discard)
	} else {
		os.RemoveAll(boxStateFile(meta.Name))
	}
	if meta.Branch != "" && boxGit(bs.Root, "rev-parse", "--verify", "-q", "refs/heads/"+meta.Branch) != "" {
		boxGit(bs.Root, "branch", "-D", meta.Branch)
	}
}
