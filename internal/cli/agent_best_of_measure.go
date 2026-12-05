package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A best-of run waits for its attempts and measures each.

// waitBestOf waits for every box, measuring each as it finishes. Ctrl+C
// stops waiting, not the boxes.
func waitBestOf(run *bestOfRun, w io.Writer) error {
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	finished := make(chan int, len(run.Boxes))
	waiting := 0
	for i, box := range run.Boxes {
		meta, err := loadBoxMeta(box.Name)
		if err != nil {
			finished <- i
			waiting++
			continue
		}
		engine := boxEngine{name: meta.Engine}
		if engine.bin, err = boxLookPath(meta.Engine); err != nil {
			return fmt.Errorf("%s made this box but is not installed now", meta.Engine)
		}
		waiting++
		go func() {
			engine.interactive(nil, io.Discard, io.Discard, "wait", "hi-box-"+box.Name)
			finished <- i
		}()
	}
	fmt.Fprintf(w, "\nWaiting for %d boxes. hi box attach <box> follows one; Ctrl+C stops waiting, not the boxes.\n", waiting)
	for ; waiting > 0; waiting-- {
		select {
		case i := <-finished:
			box := &run.Boxes[i]
			measureBestOfBox(run, box)
			// The run as it is on disk now, with this box's measure in it:
			// a keep or rm in another terminal meanwhile stays.
			if current, err := loadBestOf(run.ID); err == nil && len(current.Boxes) == len(run.Boxes) {
				current.Boxes[i] = *box
				*run = current
				box = &run.Boxes[i]
			}
			if err := saveBestOf(run); err != nil {
				return err
			}
			fmt.Fprintf(w, "  %s (%s) %s\n", box.Name, box.Agent, describeBestOfFinish(*run, *box))
		case <-interrupts:
			return exitStatusError{code: 130, message: fmt.Sprintf("stopped waiting; the boxes keep working. hi agent best-of show %s shows the table", run.ID)}
		}
	}
	return nil
}

func describeBestOfFinish(run bestOfRun, box bestOfBox) string {
	agent := "finished"
	switch box.AgentStatus {
	case "timed_out":
		agent = "ran out of time"
	case "failed":
		agent = fmt.Sprintf("failed (exit status %d)", box.AgentExit)
	}
	if box.AgentSeconds > 0 {
		agent += " after " + formatAgentElapsed(time.Duration(box.AgentSeconds)*time.Second)
	}
	switch {
	case box.State == "gone":
		return "is gone"
	case box.State == "running":
		return "is still working"
	case run.Check != "" && box.Check == nil:
		return agent + "; its check didn't run"
	case run.Check != "" && !box.passed():
		return fmt.Sprintf("%s; check failed (exit status %d)", agent, box.Check.Exit)
	case run.Score != "" && box.Score == nil:
		return agent + "; no score: " + bestOfLastLine(box.ScoreOutput)
	case run.Score != "":
		return fmt.Sprintf("%s; score %s in %s", agent, formatScore(*box.Score), formatDuration(time.Duration(box.ScoreSeconds)*time.Second))
	}
	return fmt.Sprintf("%s; check passed in %s", agent, formatDuration(time.Duration(box.Check.Seconds)*time.Second))
}

// measureBestOf measures every box that has finished since the last look.
func measureBestOf(run *bestOfRun) {
	for i := range run.Boxes {
		measureBestOfBox(run, &run.Boxes[i])
	}
}

// measureBestOfBox measures a box once it has finished: the agent's report,
// the check and score hi ran, and what changed. A finished box is measured
// once.
func measureBestOfBox(run *bestOfRun, box *bestOfBox) {
	if box.State == "finished" || box.State == "gone" || box.Discarded {
		return
	}
	meta, err := loadBoxMeta(box.Name)
	if err != nil {
		box.State = "gone"
		return
	}
	engine := boxEngine{name: meta.Engine}
	if engine.bin, err = boxLookPath(meta.Engine); err != nil {
		return
	}
	container := "hi-box-" + meta.Name
	switch engine.state(container) {
	case "running", "created", "configured", "initialized":
		box.State = "running"
		return
	}
	engine.output("stop", "-t", "2", container+"-proxy")
	syncCodexAuth(meta)
	report := collectAgentReport(engine, meta)
	box.State = "finished"
	box.Model = firstNonEmpty(report.Model, box.Model)
	box.AgentExit, box.Seconds, box.Tokens, box.CostUSD = report.ExitCode, report.Seconds, report.Tokens, report.CostUSD
	box.AgentStatus = "done"
	if report.Status == "failed" {
		box.AgentStatus = "failed"
	}
	var contract struct {
		Status  string `json:"status"`
		Summary string `json:"summary"`
	}
	json.Unmarshal(report.Report, &contract)
	box.Contract = contract.Status
	box.Idea = strings.Join(strings.Fields(firstNonEmpty(contract.Summary, qFirstLine(report.Text, ""))), " ")
	if len([]rune(box.Idea)) > 200 {
		box.Idea = string([]rune(box.Idea)[:199]) + "…"
	}

	var times struct {
		AgentExit    int `json:"agent_exit"`
		AgentSeconds int `json:"agent_seconds"`
		CheckExit    int `json:"check_exit"`
		CheckSeconds int `json:"check_seconds"`
		ScoreExit    int `json:"score_exit"`
		ScoreSeconds int `json:"score_seconds"`
	}
	if data, err := boxedResult(meta, "check.json"); err == nil && json.Unmarshal(data, &times) == nil {
		box.AgentSeconds = times.AgentSeconds
		if (times.AgentExit == 124 || times.AgentExit == 137) && run.MaxSeconds > 0 { // 137: killed after timeout's grace
			box.AgentStatus = "timed_out"
		}
		if run.Check != "" {
			output, _ := boxedResult(meta, "check.log")
			box.Check = &bestOfCheck{Exit: times.CheckExit, Seconds: times.CheckSeconds, Output: lastLines(string(output), bestOfTail)}
		}
		if run.Score != "" && times.CheckExit == 0 {
			output, _ := boxedResult(meta, "score.log")
			box.ScoreOutput, box.ScoreSeconds = lastLines(string(output), bestOfTail), times.ScoreSeconds
			if value, ok := lastNumber(string(output)); ok && times.ScoreExit == 0 {
				box.Score = &value
			} else if times.ScoreExit == 124 {
				box.ScoreOutput = strings.TrimSpace(box.ScoreOutput + "\nthe score ran out of time")
			}
		}
	}

	// What changed: from the snapshot when the box took one, so files the
	// check or score wrote don't count.
	box.ChangedFiles = report.ChangedFiles
	box.Added, box.Removed = 0, 0
	if data, err := boxedResult(meta, "tree.txt"); err == nil && meta.Base != "" {
		if tree := strings.TrimSpace(string(data)); boxGit(meta.Root, "cat-file", "-t", tree) == "tree" {
			box.Snapshot = tree
			// Both sides of a move, unquoted: a file moved in from outside
			// --edit is a change outside it, and café.py is itself.
			box.ChangedFiles = splitLines(boxGit(meta.Root, "-c", "core.quotePath=false", "diff", "--no-renames", "--name-only", meta.Base, tree))
			box.Added, box.Removed = numstatTotals(boxGit(meta.Root, "diff", "--numstat", meta.Base, tree))
		}
	}
	if box.Snapshot == "" {
		box.Added, box.Removed = bestOfLineCounts(meta)
	}
	if box.ChangedFiles == nil {
		box.ChangedFiles = []string{}
	}
	box.Files = len(box.ChangedFiles)
	box.Flags = []string{}
	for _, path := range box.ChangedFiles {
		if boxRiskyFiles.MatchString(path) {
			box.Flags = append(box.Flags, path)
		}
	}
	if run.Loop != nil {
		box.Outside = bestOfOutside(run.Loop.Edit, box.ChangedFiles)
		if box.Snapshot == "" && box.Files > 0 {
			// Without a snapshot hi can't tell the agent's files from the
			// score's, so the result can't be kept.
			box.Outside = append(box.Outside, "(no snapshot)")
		}
	}
}

func splitLines(text string) []string {
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// numstatTotals adds up git diff --numstat; binary files count as 0.
func numstatTotals(numstat string) (added, removed int) {
	for _, line := range strings.Split(numstat, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		plus, _ := strconv.Atoi(fields[0])
		minus, _ := strconv.Atoi(fields[1])
		added, removed = added+plus, removed+minus
	}
	return added, removed
}

// bestOfLineCounts is the lines added and removed since the box started,
// counting new files that aren't committed yet.
func bestOfLineCounts(meta boxMeta) (added, removed int) {
	if !fileExists(meta.Workdir) || meta.Base == "" {
		return 0, 0
	}
	added, removed = numstatTotals(boxGit(meta.Workdir, "diff", "--numstat", meta.Base))
	for _, path := range boxUntracked(meta.Workdir) {
		// The box wrote these: a link there isn't followed, so a file of
		// the machine's is never read for its lines.
		if info, err := os.Lstat(filepath.Join(meta.Workdir, path)); err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			continue
		}
		if data, err := boxedReadFileLimit(meta.Workdir, filepath.Join(meta.Workdir, path), 1<<20); err == nil {
			added += strings.Count(string(data), "\n")
			if len(data) > 0 && data[len(data)-1] != '\n' {
				added++
			}
		}
	}
	return added, removed
}

// bestOfOutside is the changed files that --edit doesn't allow: a path,
// a folder, or a glob.
func bestOfOutside(edit, files []string) []string {
	if len(edit) == 0 {
		return nil
	}
	var outside []string
	for _, path := range files {
		allowed := false
		for _, pattern := range edit {
			folder := strings.TrimSuffix(pattern, "/")
			if matched, _ := filepath.Match(pattern, path); matched || path == folder || strings.HasPrefix(path, folder+"/") {
				allowed = true
				break
			}
		}
		if !allowed {
			outside = append(outside, path)
		}
	}
	return outside
}

var bestOfNumber = regexp.MustCompile(`[-+]?(\d+\.?\d*|\.\d+)([eE][-+]?\d+)?`)

// lastNumber is the last number in a command's output: the score.
func lastNumber(text string) (float64, bool) {
	matches := bestOfNumber.FindAllString(text, -1)
	if len(matches) == 0 {
		return 0, false
	}
	value, err := strconv.ParseFloat(matches[len(matches)-1], 64)
	return value, err == nil
}

func formatScore(value float64) string { return strconv.FormatFloat(value, 'g', 6, 64) }

// bestOfBoxes is "1 box is" or "3 boxes are".
func bestOfBoxes(n int, one, many string) string {
	if n == 1 {
		return "1 box" + one
	}
	return fmt.Sprintf("%d boxes%s", n, many)
}

func lastLines(text string, count int) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) > count {
		lines = lines[len(lines)-count:]
	}
	return strings.Join(lines, "\n")
}
