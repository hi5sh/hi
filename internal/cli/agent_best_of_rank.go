package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
)

// Ranking the attempts, and the table.

// rankBestOf orders the boxes and works out the run's best box and its
// warnings. Without a judge, the order is: good boxes (see good) that
// changed something with an agent that finished, then the other good
// boxes, the running ones, and the rest; within each, the better score,
// then fewer flagged files, then a smaller diff, then a shorter run.
func rankBestOf(run *bestOfRun) {
	tier := func(box bestOfBox) int {
		switch {
		case run.good(box) && box.AgentStatus == "done" && box.Files > 0:
			return 0
		case run.good(box):
			return 1
		case box.State == "running":
			return 2
		case box.State == "finished":
			return 3
		}
		return 4
	}
	sort.SliceStable(run.Boxes, func(i, j int) bool {
		a, b := run.Boxes[i], run.Boxes[j]
		if tier(a) != tier(b) {
			return tier(a) < tier(b)
		}
		if a.Score != nil && b.Score != nil && *a.Score != *b.Score {
			return run.better(*a.Score, *b.Score)
		}
		if len(a.Flags) != len(b.Flags) {
			return len(a.Flags) < len(b.Flags)
		}
		if a.Added+a.Removed != b.Added+b.Removed {
			return a.Added+a.Removed < b.Added+b.Removed
		}
		if a.AgentSeconds != b.AgentSeconds {
			return a.AgentSeconds < b.AgentSeconds
		}
		return a.Name < b.Name
	})
	run.Best, run.Warnings = "", []string{}
	good, finished := 0, 0
	for i := range run.Boxes {
		run.Boxes[i].Rank = i + 1
		box := run.Boxes[i]
		if box.State == "finished" {
			finished++
		}
		if run.good(box) {
			good++
		}
		if run.Best == "" && tier(box) == 0 && !box.Discarded {
			run.Best = box.Name
		}
	}
	if run.Score == "" && good >= 2 && good == len(run.Boxes) && !bestOfTestsTouched(*run) {
		run.Warnings = append(run.Warnings, "every box passed, and no box changed a test or has a test named after the files it changed: the check may not test this task, so read the diffs")
	}
	if finished == len(run.Boxes) && finished > 0 && good == 0 {
		if run.Score != "" {
			run.Warnings = append(run.Warnings, "no box has a score")
		} else {
			run.Warnings = append(run.Warnings, "no box passed the check")
		}
	}
}

var bestOfTestFile = regexp.MustCompile(`(^|/)(tests?|spec|__tests__)/|(^|/)test_[^/]*$|_test\.[A-Za-z]+$|\.(test|spec)\.[A-Za-z]+$|(^|/)[^/]*Tests?\.[A-Za-z]+$`)

// bestOfTestsTouched reports whether any box changed a test, or changed a
// file that a test in the project is named after (loader.py and
// test_loader.py). It is a hint about the check, not coverage.
func bestOfTestsTouched(run bestOfRun) bool {
	var stems []string
	for _, box := range run.Boxes {
		for _, path := range box.ChangedFiles {
			if bestOfTestFile.MatchString(path) {
				return true
			}
			name := filepath.Base(path)
			if stem := strings.TrimSuffix(name, filepath.Ext(name)); len(stem) >= 3 {
				stems = append(stems, strings.ToLower(stem))
			}
		}
	}
	if len(stems) == 0 {
		return false
	}
	for _, path := range strings.Split(boxGit(run.Root, "ls-tree", "-r", "--name-only", run.Base), "\n") {
		if !bestOfTestFile.MatchString(path) {
			continue
		}
		name := strings.ToLower(filepath.Base(path))
		for _, stem := range stems {
			if strings.Contains(name, stem) {
				return true
			}
		}
	}
	return false
}

func bestOfTaskText(run bestOfRun, width int) string {
	prompt := strings.Join(strings.Fields(run.Prompt), " ")
	if run.TaskFile != "" {
		prompt = filepath.Base(run.TaskFile)
	}
	if len([]rune(prompt)) > width {
		prompt = string([]rune(prompt)[:width-1]) + "…"
	}
	return prompt
}

func printBestOfTable(run bestOfRun, w io.Writer) {
	run.Boxes = append([]bestOfBox{}, run.Boxes...)
	rankBestOf(&run)
	elapsed := 0
	running := 0
	for _, box := range run.Boxes {
		elapsed = max(elapsed, box.Seconds)
		if box.State == "running" {
			running++
		}
	}
	took := formatDuration(time.Duration(elapsed) * time.Second)
	if running > 0 {
		took = formatDuration(time.Since(run.Created)) + " so far"
	}
	fmt.Fprintf(w, "Best-of %s · %q · %d boxes · %s\n", run.ID, bestOfTaskText(run, 50), len(run.Boxes), took)
	if run.Check != "" {
		fmt.Fprintf(w, "Check: %s\n", run.Check)
	}
	if run.Score != "" {
		fmt.Fprintf(w, "Score: %s\n", run.Score)
	}
	fmt.Fprintln(w)
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	header := "  #\tBOX\tAGENT\tCHECK\tDIFF\tFLAGS\tTIME\tSPEND\tNOTE"
	if run.Score != "" {
		header = "  #\tBOX\tAGENT\tSCORE\tDIFF\tFLAGS\tTIME\tSPEND\tNOTE"
	}
	fmt.Fprintln(table, header)
	for _, box := range run.Boxes {
		check := "–"
		switch {
		case box.State == "running":
			check = "…"
		case run.Score != "" && box.Score != nil:
			check = formatScore(*box.Score)
		case run.Score != "":
			check = "–"
		case box.Check != nil && box.passed():
			check = "✓ " + formatDuration(time.Duration(box.Check.Seconds)*time.Second)
		case box.Check != nil:
			check = "✗ " + formatDuration(time.Duration(box.Check.Seconds)*time.Second)
		}
		diff := "–"
		if box.State == "finished" {
			diff = "none"
			if box.Files > 0 {
				diff = fmt.Sprintf("+%d −%d %df", box.Added, box.Removed, box.Files)
			}
		}
		flags := "–"
		if len(box.Flags) > 0 {
			flags = strings.Join(box.Flags, ",")
		}
		elapsed := "–"
		if box.AgentSeconds > 0 {
			elapsed = formatAgentElapsed(time.Duration(box.AgentSeconds) * time.Second)
		}
		spend := "–"
		switch {
		case box.CostUSD > 0:
			spend = fmt.Sprintf("$%.2f", box.CostUSD)
		case box.Tokens != nil:
			spend = formatTokenCount(box.Tokens.Input+box.Tokens.Output) + " tok"
		}
		fmt.Fprintf(table, "  %d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", box.Rank, box.Name, box.Agent, check, diff, flags, elapsed, spend, bestOfNote(run, box))
	}
	table.Flush()
	for _, warning := range run.Warnings {
		fmt.Fprintf(w, "\nNote: %s.\n", warning)
	}
	switch {
	case run.Loop != nil:
		// A run with rounds says what's next in its own view.
	case run.Kept != "":
		var branch string
		for _, box := range run.Boxes {
			if box.Name == run.Kept {
				branch = box.Branch
			}
		}
		fmt.Fprintf(w, "\nKept %s on %s. Review with hi box diff %s, merge with git merge %s.\n", run.Kept, branch, run.Kept, branch)
	case run.Discarded:
		fmt.Fprintln(w, "\nEvery box was removed.")
	case running > 0:
		fmt.Fprintf(w, "\n%s still working. hi agent best-of show %s shows the table again.\n", bestOfBoxes(running, " is", " are"), run.ID)
	case run.Best != "":
		fmt.Fprintln(w, "\nRanked by the check, then fewer flagged files and a smaller diff: read the diff before you keep one.")
		fmt.Fprintf(w, "  hi agent best-of keep %s %s     (or: hi box diff %s)\n", run.ID, run.Best, run.Best)
	default:
		fmt.Fprintf(w, "\nNo box is worth keeping. hi box attach <box> shows what an agent did; hi agent best-of rm %s removes them.\n", run.ID)
	}
}

// bestOfNote is the table's last column: why a box is where it is.
func bestOfNote(run bestOfRun, box bestOfBox) string {
	switch {
	case box.Name == run.Kept:
		return "kept"
	case box.Discarded:
		return "removed"
	case box.State == "gone":
		return "the box is gone"
	case box.State == "running":
		return "working"
	case len(box.Outside) > 0:
		return "changed " + strings.Join(box.Outside, ",") + ", outside --edit"
	case box.AgentStatus == "timed_out" && run.Score == "":
		return "ran out of time"
	case box.AgentStatus == "failed" && run.Score == "":
		return fmt.Sprintf("the agent failed (exit status %d)", box.AgentExit)
	case run.Check != "" && box.Check == nil:
		return "the check didn't run"
	case run.Check != "" && !box.passed():
		return "check: " + bestOfLastLine(box.Check.Output)
	case run.Score != "" && box.Score == nil:
		return "score: " + bestOfLastLine(box.ScoreOutput)
	case box.Files == 0:
		return "changed nothing"
	case run.Score != "" && box.Idea != "":
		return box.Idea
	case box.Contract == "partial" || box.Contract == "blocked":
		return "the agent says " + box.Contract
	}
	return ""
}

func bestOfLastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			if len([]rune(line)) > 60 {
				line = string([]rune(line)[:59]) + "…"
			}
			return line
		}
	}
	return "failed with no output"
}

func printBestOfJSON(run bestOfRun, stdout io.Writer) error {
	run.Boxes = append([]bestOfBox{}, run.Boxes...)
	rankBestOf(&run)
	data, err := json.MarshalIndent(run, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, string(data))
	return err
}
