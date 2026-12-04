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

// hi agent review follow, ls, show, stop, rm.

// followReview prints the review's progress until it ends, then its
// findings. Ctrl+C stops following, not the review.
func followReview(id string, w io.Writer) error {
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	seen := map[string]string{}
	first := true
	for {
		rv, err := loadReview(id)
		if err != nil {
			return err
		}
		if first {
			fmt.Fprintf(w, "\nFollowing %s. Ctrl+C stops following, not the review.\n", rv.ID)
			first = false
		}
		for _, run := range rv.Runs {
			state := run.State
			if state == "waiting" || seen[run.ID] == state {
				continue
			}
			seen[run.ID] = state
			if state == "running" {
				fmt.Fprintf(w, "  %s (%s) started\n", run.ID, run.Agent)
			} else {
				fmt.Fprintf(w, "  %s (%s) %s\n", run.ID, run.Agent, describeReviewRun(run))
			}
		}
		if rv.State != "running" {
			fmt.Fprintln(w)
			printReviewSummary(rv, false, w)
			if rv.State == "failed" {
				return exitStatusError{code: 1, message: rv.Reason}
			}
			return nil
		}
		select {
		case <-interrupts:
			return exitStatusError{code: 130, message: fmt.Sprintf("stopped following; the review goes on. hi agent review watch %s follows it again", id)}
		case <-time.After(min(reviewPoll, 2*time.Second)):
		}
	}
}

func listReviews(w io.Writer) error {
	entries, _ := os.ReadDir(reviewStateFile())
	var reviews []review
	for _, entry := range entries {
		if rv, err := loadReview(entry.Name()); err == nil {
			reviews = append(reviews, rv)
		}
	}
	if len(reviews) == 0 {
		fmt.Fprintln(w, "No reviews yet. hi agent review starts one.")
		return nil
	}
	sort.Slice(reviews, func(a, b int) bool { return reviews[a].Created.After(reviews[b].Created) })
	fmt.Fprintf(w, "%-6s %-9s %-34s %-24s %-28s %s\n", "ID", "STATE", "REPOSITORY", "AREAS", "FINDINGS", "COST")
	for _, rv := range reviews {
		where := firstNonEmpty(rv.Source, homeTilde(rv.Root)) + " @ " + shortCommit(rv.Commit)
		fmt.Fprintf(w, "%-6s %-9s %-34s %-24s %-28s %s\n", rv.ID, rv.State, qClipWidth(where, 34), qClipWidth(strings.Join(rv.Areas, ","), 24),
			reviewCountsText(rv), reviewCostText(rv))
	}
	return nil
}

func qClipWidth(text string, width int) string {
	if len([]rune(text)) <= width {
		return text
	}
	return "…" + string([]rune(text)[len([]rune(text))-width+1:])
}

func reviewCountsText(rv review) string {
	if rv.State == "running" {
		return rv.Phase
	}
	counts := map[string]int{}
	for _, f := range rv.Findings {
		counts[f.Verdict]++
	}
	text := fmt.Sprintf("%d confirmed, %d uncertain", counts["confirmed"], counts["uncertain"])
	if counts["unchecked"] > 0 {
		text += fmt.Sprintf(", %d unchecked", counts["unchecked"])
	}
	return text
}

func reviewCostText(rv review) string {
	spent := reviewSpent(rv)
	if spent == 0 {
		return "–"
	}
	return fmt.Sprintf("$%.2f", spent)
}

func showReview(id string, flags reviewFlags, w io.Writer) error {
	rv, err := loadReview(id)
	if err != nil {
		return err
	}
	switch {
	case flags.json:
		return printReviewJSON(rv, w)
	case flags.sarif:
		if rv.State == "running" {
			return fmt.Errorf("%s is still running; its findings come when it ends", id)
		}
		data, err := reviewSARIF(rv)
		if err != nil {
			return err
		}
		if err := writeReviewSARIF(rv); err != nil {
			return err
		}
		_, err = fmt.Fprintln(w, string(data))
		return err
	case flags.html:
		file, err := writeReviewHTML(rv)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "Wrote %s; open it in a browser. It loads nothing and only you can read it.\n", homeTilde(file))
		return nil
	case flags.md:
		data, err := os.ReadFile(reviewStateFile(id, "report.md"))
		if err != nil {
			return fmt.Errorf("%s has no report yet; it's written when the review ends (hi agent review watch %s)", id, id)
		}
		_, err = w.Write(data)
		return err
	}
	printReviewSummary(rv, flags.rejected, w)
	return nil
}

func printReviewJSON(rv review, w io.Writer) error {
	rv.PID = 0
	data, err := json.MarshalIndent(rv, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(data))
	return err
}

func stopReview(id string, w io.Writer) error {
	rv, err := loadReview(id)
	if err != nil {
		return err
	}
	if rv.State != "running" {
		// A review cut off before it ended still gets its boxes removed and
		// a report of what it did.
		if rv.Ended.IsZero() {
			for i := range rv.Runs {
				run := &rv.Runs[i]
				switch run.State {
				case "running":
					reviewEndRun(rv, run)
					run.State, run.Note = "stopped", "stopped before it finished"
				case "waiting":
					run.State, run.Note = "skipped", "the review was stopped"
				}
			}
			rv.State, rv.Reason, rv.PID, rv.Phase, rv.Ended = "stopped", firstNonEmpty(rv.Reason, "stopped with hi agent review stop"), 0, "", time.Now().UTC()
			if len(rv.Findings) == 0 {
				collectReviewFindings(&rv)
			}
			settleReview(&rv)
			if err := saveReview(&rv); err != nil {
				return err
			}
			if err := writeReviewReport(rv); err != nil {
				return err
			}
			fmt.Fprintf(w, "%s was cut off; its boxes are removed and its report has what it did: hi agent review show %s\n", id, id)
			return nil
		}
		fmt.Fprintf(w, "%s has already ended (%s).\n", id, rv.State)
		return nil
	}
	if err := os.WriteFile(reviewStateFile(id, "stop"), []byte("stop\n"), 0o600); err != nil {
		return err
	}
	fmt.Fprintf(w, "%s stops: its running boxes are removed, and the report has what was done so far.\n  hi agent review show %s\n", id, id)
	return nil
}

func removeReview(id string, yes bool, stdin io.Reader, w io.Writer) error {
	rv, err := loadReview(id)
	if err != nil {
		return err
	}
	if rv.State == "running" {
		return fmt.Errorf("%s is still running; hi agent review stop %s first", id, id)
	}
	if err := confirmRemove(fmt.Sprintf("Remove %s and its report?", id), boxOptions{yes: yes}, stdin, w); err != nil {
		return err
	}
	for i := range rv.Runs {
		if rv.Runs[i].Box != "" {
			reviewEndRun(rv, &rv.Runs[i])
		}
	}
	reviewDropRef(rv)
	if err := os.RemoveAll(reviewStateFile(id)); err != nil {
		return err
	}
	fmt.Fprintf(w, "Removed %s.\n", id)
	return nil
}
