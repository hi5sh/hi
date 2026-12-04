package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strings"
	"time"
)

// The report of a brainstorm.

// writeBrainstormReport writes report.md: the question, the proposal, and
// every idea in full, with its artifacts.
func writeBrainstormReport(bs brainstorm) error {
	return os.WriteFile(brainstormStateFile(bs.ID, "report.md"), []byte(brainstormMarkdown(bs)), 0o600)
}

func brainstormMarkdown(bs brainstorm) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Brainstorm %s\n\n", bs.ID)
	var ideas []string
	for _, run := range bs.Runs {
		if run.Kind == "idea" {
			ideas = append(ideas, brainstormRunLabel(run))
		}
	}
	fmt.Fprintf(&b, "%s, at %s · %s · %s\n\n", strings.Join(ideas, ", "), shortCommit(bs.Commit), brainstormStateText(bs), firstNonEmpty(brainstormCostText(bs), "no cost reported"))
	b.WriteString("## The question\n\n" + reviewIndent(bs.Question, "> ") + "\n\n")
	if proposal, err := os.ReadFile(brainstormStateFile(bs.ID, "proposal.md")); err == nil {
		lead := ""
		for _, run := range bs.Runs {
			if run.Kind == "proposal" {
				lead = brainstormRunLabel(run)
			}
		}
		fmt.Fprintf(&b, "## The proposal, compiled by %s\n\n%s\n\n", lead, brainstormDemote(strings.TrimSpace(string(proposal))))
	} else if bs.NoProposal {
		b.WriteString("## The proposal\n\nLeft to whoever asked: the ideas follow.\n\n")
	}
	for _, run := range bs.Runs {
		if run.Kind != "idea" {
			continue
		}
		fmt.Fprintf(&b, "## %s's idea\n\n", brainstormRunLabel(run))
		response, err := os.ReadFile(brainstormStateFile(bs.ID, "ideas", run.ID, "response.md"))
		if err != nil {
			fmt.Fprintf(&b, "None: %s.\n\n", describeBrainstormRun(run))
			continue
		}
		b.WriteString(brainstormDemote(strings.TrimSpace(string(response))) + "\n\n")
		if len(run.Artifacts) > 0 {
			b.WriteString("Artifacts, in ideas/" + run.ID + "/artifacts/:\n\n")
			for _, artifact := range run.Artifacts {
				b.WriteString("- " + artifact + "\n")
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// brainstormDemote moves an agent's headings two levels down, so they sit
// under the report's own.
func brainstormDemote(text string) string {
	lines := strings.Split(text, "\n")
	fence := false
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fence = !fence
		}
		if !fence && strings.HasPrefix(line, "#") {
			lines[i] = "##" + line
		}
	}
	return strings.Join(lines, "\n")
}

func brainstormStateText(bs brainstorm) string {
	switch bs.State {
	case "running":
		return firstNonEmpty(bs.Phase, "running")
	case "done":
		done := 0
		for _, run := range bs.Runs {
			if run.Kind == "idea" && run.State == "done" {
				done++
			}
		}
		return fmt.Sprintf("%d of %d ideas", done, brainstormIdeas(bs))
	}
	return bs.State
}

func brainstormCostText(bs brainstorm) string {
	if spent := brainstormSpent(bs); spent > 0 {
		return fmt.Sprintf("$%.2f", spent)
	}
	return ""
}

func printBrainstormSummary(bs brainstorm, w io.Writer) {
	fmt.Fprintf(w, "Brainstorm %s · %s · %s · %s\n", bs.ID, homeTilde(bs.Root), brainstormStateText(bs), firstNonEmpty(brainstormCostText(bs), "no cost reported"))
	fmt.Fprintf(w, "  question  %s\n", reviewLine(bs.Question, 70))
	for _, run := range bs.Runs {
		fmt.Fprintf(w, "  %-9s %s: %s\n", run.ID, brainstormRunLabel(run), describeBrainstormRun(run))
	}
	if bs.Reason != "" && bs.State != "done" {
		fmt.Fprintf(w, "  %s\n", bs.Reason)
	}
	if bs.State != "running" {
		fmt.Fprintf(w, "The report: %s\n", homeTilde(brainstormStateFile(bs.ID, "report.md")))
	}
}

func printBrainstormJSON(bs brainstorm, w io.Writer) error {
	bs.PID = 0
	data, err := json.MarshalIndent(bs, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(data))
	return err
}

func followBrainstorm(id string, w io.Writer) error {
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	seen := map[string]string{}
	fmt.Fprintf(w, "\nFollowing %s. Ctrl+C stops following, not the brainstorm.\n", id)
	for {
		bs, err := loadBrainstorm(id)
		if err != nil {
			return err
		}
		for _, run := range bs.Runs {
			if run.State == "waiting" || seen[run.ID] == run.State {
				continue
			}
			seen[run.ID] = run.State
			if run.State == "running" {
				fmt.Fprintf(w, "  %s started\n", run.ID)
			} else {
				fmt.Fprintf(w, "  %s %s\n", run.ID, describeBrainstormRun(run))
			}
		}
		if bs.State != "running" {
			fmt.Fprintln(w)
			printBrainstormSummary(bs, w)
			if bs.State == "failed" {
				return exitStatusError{code: 1, message: bs.Reason}
			}
			return nil
		}
		select {
		case <-interrupts:
			return exitStatusError{code: 130, message: fmt.Sprintf("stopped following; the brainstorm goes on. hi agent brainstorm watch %s follows it again", id)}
		case <-time.After(min(brainstormPoll, 2*time.Second)):
		}
	}
}

func listBrainstorms(w io.Writer) error {
	entries, _ := os.ReadDir(brainstormStateFile())
	var all []brainstorm
	for _, entry := range entries {
		if bs, err := loadBrainstorm(entry.Name()); err == nil {
			all = append(all, bs)
		}
	}
	if len(all) == 0 {
		fmt.Fprintln(w, `No brainstorms yet. hi agent brainstorm "<question>" starts one.`)
		return nil
	}
	sort.Slice(all, func(a, b int) bool { return all[a].Created.After(all[b].Created) })
	fmt.Fprintf(w, "%-6s %-9s %-44s %-20s %s\n", "ID", "STATE", "QUESTION", "IDEAS", "COST")
	for _, bs := range all {
		fmt.Fprintf(w, "%-6s %-9s %-44s %-20s %s\n", bs.ID, bs.State, qClipWidth(reviewLine(bs.Question, 200), 44), brainstormStateText(bs), firstNonEmpty(brainstormCostText(bs), "–"))
	}
	return nil
}

func showBrainstorm(id string, flags brainstormFlags, w io.Writer) error {
	bs, err := loadBrainstorm(id)
	if err != nil {
		return err
	}
	switch {
	case flags.json:
		return printBrainstormJSON(bs, w)
	case flags.md:
		data, err := os.ReadFile(brainstormStateFile(id, "report.md"))
		if err != nil {
			return fmt.Errorf("%s has no report yet; it's written when the brainstorm ends (hi agent brainstorm watch %s)", id, id)
		}
		_, err = w.Write(data)
		return err
	}
	printBrainstormSummary(bs, w)
	return nil
}

func stopBrainstorm(id string, w io.Writer) error {
	bs, err := loadBrainstorm(id)
	if err != nil {
		return err
	}
	if bs.State != "running" {
		if bs.Ended.IsZero() {
			// Cut off before it ended: its boxes go, and the report has
			// what it did.
			for i := range bs.Runs {
				run := &bs.Runs[i]
				switch run.State {
				case "running":
					brainstormEndRun(bs, run)
					run.State, run.Note = "stopped", "stopped before it finished"
				case "waiting":
					run.State, run.Note = "skipped", "the brainstorm was stopped"
				}
			}
			bs.State, bs.Reason, bs.PID, bs.Phase, bs.Ended = "stopped", firstNonEmpty(bs.Reason, "stopped with hi agent brainstorm stop"), 0, "", time.Now().UTC()
			if err := saveBrainstorm(&bs); err != nil {
				return err
			}
			if err := writeBrainstormReport(bs); err != nil {
				return err
			}
			fmt.Fprintf(w, "%s was cut off; its boxes are removed and its report has what it did: hi agent brainstorm show %s\n", id, id)
			return nil
		}
		fmt.Fprintf(w, "%s has already ended (%s).\n", id, bs.State)
		return nil
	}
	if err := os.WriteFile(brainstormStateFile(id, "stop"), []byte("stop\n"), 0o600); err != nil {
		return err
	}
	fmt.Fprintf(w, "%s stops: its running boxes are removed, and the report has what was done so far.\n  hi agent brainstorm show %s\n", id, id)
	return nil
}

func removeBrainstorm(id string, yes bool, stdin io.Reader, w io.Writer) error {
	bs, err := loadBrainstorm(id)
	if err != nil {
		return err
	}
	if bs.State == "running" {
		return fmt.Errorf("%s is still running; hi agent brainstorm stop %s first", id, id)
	}
	if err := confirmRemove(fmt.Sprintf("Remove %s and its report?", id), boxOptions{yes: yes}, stdin, w); err != nil {
		return err
	}
	for i := range bs.Runs {
		if bs.Runs[i].Box != "" {
			brainstormEndRun(bs, &bs.Runs[i])
		}
	}
	boxGit(bs.Root, "update-ref", "-d", "refs/hi-brainstorm/"+bs.ID)
	if err := os.RemoveAll(brainstormStateFile(id)); err != nil {
		return err
	}
	fmt.Fprintf(w, "Removed %s.\n", id)
	return nil
}
