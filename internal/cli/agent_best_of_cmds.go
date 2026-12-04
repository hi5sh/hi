package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

// hi agent best-of ls, show, keep and rm.

func listBestOf(options boxOptions, stdout io.Writer) error {
	entries, _ := os.ReadDir(bestOfStateFile())
	runs := []bestOfRun{}
	for _, entry := range entries {
		if run, err := loadBestOf(entry.Name()); err == nil {
			runs = append(runs, run)
		}
	}
	if options.json {
		sort.Slice(runs, func(i, j int) bool { return runs[i].Created.After(runs[j].Created) })
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(runs)
	}
	if len(runs) == 0 {
		fmt.Fprintln(stdout, `No best-of runs. Start one with hi agent best-of 3 "<task>".`)
		return nil
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].Created.After(runs[j].Created) })
	table := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "RUN\tSTATE\tBOXES\tRESULT\tTASK\tAGE")
	for _, run := range runs {
		if run.Loop == nil {
			before, _ := json.Marshal(run)
			measureBestOf(&run)
			if after, _ := json.Marshal(run); string(after) != string(before) {
				saveBestOf(&run)
			}
		}
		running, passed := 0, 0
		for _, box := range run.Boxes {
			if box.State == "running" {
				running++
			}
			if run.good(box) {
				passed++
			}
		}
		state, result := "done", fmt.Sprintf("%d passed", passed)
		switch {
		case run.Loop != nil:
			state, result = run.Loop.stateText(run), run.Loop.resultText()
		case run.Kept != "":
			state = "kept " + run.Kept
		case run.Discarded:
			state = "removed"
		case running > 0:
			state = fmt.Sprintf("running (%d left)", running)
		}
		boxes := len(run.Boxes)
		if run.Loop != nil {
			boxes = len(run.Options.Agents)
		}
		fmt.Fprintf(table, "%s\t%s\t%d\t%s\t%s\t%s\n", run.ID, state, boxes, result, bestOfTaskText(run, 40), formatDuration(time.Since(run.Created)))
	}
	return table.Flush()
}

// loadAndMeasureBestOf loads the run named in the arguments and measures
// the boxes that finished since it was last looked at. A run with rounds
// is measured by its own process.
func loadAndMeasureBestOf(id string) (bestOfRun, error) {
	run, err := loadBestOf(id)
	if err != nil || run.Loop != nil {
		return run, err
	}
	measureBestOf(&run)
	return run, saveBestOf(&run)
}

func showBestOf(options boxOptions, stdout io.Writer) error {
	if len(options.words) != 2 {
		return usageError{"usage: hi agent best-of show <run> [--full]"}
	}
	run, err := loadAndMeasureBestOf(options.words[1])
	if err != nil {
		return err
	}
	if options.json {
		return printBestOfJSON(run, stdout)
	}
	if run.Loop != nil {
		fmt.Fprint(stdout, bestOfLoopView(run, 0, 0, bestOfLiveProgress(run, nil)))
		if options.full && run.Loop.BestCommit != "" {
			var out bytes.Buffer
			boxCommand(nil, &out, io.Discard, "git", "-C", run.Root, "log", "-p", "--reverse", run.Base+".."+run.Loop.Branch)
			fmt.Fprintf(stdout, "\n%s", out.String())
		}
		return nil
	}
	printBestOfTable(run, stdout)
	if !options.full {
		return nil
	}
	rankBestOf(&run)
	for _, box := range run.Boxes {
		meta, err := loadBoxMeta(box.Name)
		if err != nil || box.State != "finished" {
			continue
		}
		fmt.Fprintf(stdout, "\n#%d ", box.Rank)
		if err := diffBox(meta, true, stdout); err != nil {
			fmt.Fprintf(stdout, "%s: %v\n", box.Name, err)
		}
	}
	return nil
}

func keepBestOf(options boxOptions, stdin io.Reader, stdout io.Writer) error {
	if len(options.words) != 3 {
		return usageError{"usage: hi agent best-of keep <run> <box>"}
	}
	run, err := loadAndMeasureBestOf(options.words[1])
	if err != nil {
		return err
	}
	if run.Loop != nil {
		return fmt.Errorf("%s keeps its gains itself, on %s; git merge %s takes them", run.ID, run.Loop.Branch, run.Loop.Branch)
	}
	if run.Kept != "" || run.Discarded {
		return fmt.Errorf("%s is already settled; hi agent best-of show %s shows it", run.ID, run.ID)
	}
	rankBestOf(&run)
	which := options.words[2]
	keep := -1
	for i, box := range run.Boxes {
		if box.Name == which || strconv.Itoa(box.Rank) == strings.TrimPrefix(which, "#") {
			keep = i
		}
	}
	if keep < 0 {
		return fmt.Errorf("%s has no box %s; hi agent best-of show %s lists them", run.ID, which, run.ID)
	}
	kept := run.Boxes[keep]
	switch kept.State {
	case "running":
		return fmt.Errorf("%s is still working; wait for it, or stop it with hi box stop %s first", kept.Name, kept.Name)
	case "gone":
		return fmt.Errorf("%s is gone", kept.Name)
	}
	var others []int
	for i, box := range run.Boxes {
		if i != keep && !box.Discarded {
			others = append(others, i)
		}
	}
	if len(others) > 0 {
		fmt.Fprintf(stdout, "Keep %s on %s, and remove these boxes with their branches and work:\n", kept.Name, kept.Branch)
		for _, i := range others {
			note := ""
			if run.Boxes[i].State == "running" {
				note = "   still working: it is stopped"
			}
			fmt.Fprintf(stdout, "  %s (%s)%s\n", run.Boxes[i].Name, run.Boxes[i].Branch, note)
		}
		if err := confirmRemove(fmt.Sprintf("Remove %s?", bestOfBoxes(len(others), "", "")), options, stdin, stdout); err != nil {
			return err
		}
	}
	for _, i := range others {
		discardBestOfBox(run, &run.Boxes[i])
	}
	run.Kept = kept.Name
	if err := saveBestOf(&run); err != nil {
		return err
	}
	// Work the agent left uncommitted goes on the branch too, as it was
	// before the check ran, so git merge takes all of it.
	if meta, err := loadBoxMeta(kept.Name); err == nil && kept.Snapshot != "" && fileExists(meta.Workdir) {
		head := boxGit(meta.Workdir, "rev-parse", "HEAD")
		if head != "" && boxGit(meta.Workdir, "rev-parse", "HEAD^{tree}") != kept.Snapshot {
			if commit, err := bestOfCommitTree(meta.Root, kept.Snapshot, head, "Work "+kept.Name+" left uncommitted\n\nCommitted by hi agent best-of keep."); err == nil {
				boxGit(meta.Workdir, "reset", "-q", commit)
				fmt.Fprintf(stdout, "Committed the work %s left uncommitted as %s.\n", kept.Name, commit[:min(12, len(commit))])
			}
		}
	}
	review, merge := "hi box diff "+kept.Name, "git merge "+kept.Branch
	width := max(len(review), len(merge)) + 3
	fmt.Fprintf(stdout, "Kept %s. Its work is on %s:\n  %-*sreview it\n  %-*smerge it, then hi box rm %s\n",
		kept.Name, kept.Branch, width, review, width, merge, kept.Name)
	return nil
}

// bestOfCommitTree makes a commit of tree on parent, with the project's
// git identity, or hi's when it has none.
func bestOfCommitTree(dir, tree, parent, message string) (string, error) {
	var args []string
	if boxGit(dir, "config", "user.name") == "" || boxGit(dir, "config", "user.email") == "" {
		args = append(args, "-c", "user.name=hi agent best-of", "-c", "user.email=hi@localhost")
	}
	args = append(args, "commit-tree", tree, "-p", parent, "-m", message)
	var out, problem bytes.Buffer
	if err := boxCommand(nil, &out, &problem, "git", append([]string{"-C", dir}, args...)...); err != nil {
		return "", fmt.Errorf("git commit-tree: %s", qFirstLine(problem.String(), err.Error()))
	}
	return strings.TrimSpace(out.String()), nil
}

func removeBestOf(options boxOptions, stdin io.Reader, stdout io.Writer) error {
	if len(options.words) != 2 {
		return usageError{"usage: hi agent best-of rm <run>"}
	}
	run, err := loadAndMeasureBestOf(options.words[1])
	if err != nil {
		return err
	}
	if run.Loop != nil && bestOfDriverAlive(run) {
		return fmt.Errorf("%s is still running; hi agent best-of stop %s --now stops it first", run.ID, run.ID)
	}
	var remove []int
	for i, box := range run.Boxes {
		if !box.Discarded && box.Name != run.Kept {
			remove = append(remove, i)
		}
	}
	if run.Loop != nil && run.Loop.BestCommit == "" && boxGit(run.Root, "rev-parse", "--verify", "-q", "refs/heads/"+run.Loop.Branch) != "" {
		// A run without a gain leaves nothing worth a branch.
		boxGit(run.Root, "branch", "-D", run.Loop.Branch)
		fmt.Fprintf(stdout, "Deleted %s: it had no gains.\n", run.Loop.Branch)
	}
	if len(remove) == 0 {
		fmt.Fprintf(stdout, "%s has no boxes left to remove.\n", run.ID)
		return nil
	}
	fmt.Fprintf(stdout, "Remove these boxes of %s, with their branches and work:\n", run.ID)
	for _, i := range remove {
		fmt.Fprintf(stdout, "  %s (%s)\n", run.Boxes[i].Name, run.Boxes[i].Branch)
	}
	if err := confirmRemove(fmt.Sprintf("Remove %s?", bestOfBoxes(len(remove), "", "")), options, stdin, stdout); err != nil {
		return err
	}
	for _, i := range remove {
		discardBestOfBox(run, &run.Boxes[i])
	}
	if run.Kept == "" && run.Loop == nil {
		run.Discarded = true
	}
	if run.Loop != nil {
		run.Boxes = []bestOfBox{}
	}
	if err := saveBestOf(&run); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Removed %s.\n", bestOfBoxes(len(remove), "", ""))
	if run.Loop != nil && run.Loop.BestCommit != "" {
		fmt.Fprintf(stdout, "The gains stay on %s; git branch -D %s deletes them.\n", run.Loop.Branch, run.Loop.Branch)
	}
	return nil
}

func confirmRemove(question string, options boxOptions, stdin io.Reader, stdout io.Writer) error {
	if options.yes {
		return nil
	}
	if !isTerminal(stdin) {
		return errors.New("removing boxes needs confirmation; rerun with --yes")
	}
	fmt.Fprintf(stdout, "%s [y/N] ", question)
	answer, _ := readLine(stdin)
	if answer = strings.ToLower(strings.TrimSpace(answer)); answer != "y" && answer != "yes" {
		return errors.New("nothing was removed")
	}
	return nil
}

// discardBestOfBox removes a box, its worktree, and its branch, which only
// this run used.
func discardBestOfBox(run bestOfRun, box *bestOfBox) {
	if meta, err := loadBoxMeta(box.Name); err == nil {
		engine := boxEngine{name: meta.Engine}
		if engine.bin, err = boxLookPath(meta.Engine); err == nil {
			removeBox(engine, meta, true, io.Discard)
		}
	}
	if box.Branch != "" && boxGit(run.Root, "rev-parse", "--verify", "-q", "refs/heads/"+box.Branch) != "" {
		boxGit(run.Root, "branch", "-D", box.Branch)
	}
	os.RemoveAll(bestOfStateFile(run.ID, "turns", box.Name))
	if box.State == "running" {
		box.State = "gone"
	}
	box.Discarded = true
}
