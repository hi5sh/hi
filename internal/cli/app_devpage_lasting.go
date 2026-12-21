package cli

// A workspace is not a task (hi_app_dev_lasting_work.md): Publish closes
// the tasks of the version it publishes and leaves the workspaces, and a
// ship brings its workspace's branch up to dev, so the work there goes on.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// appChangeTickets are the tasks a change in dev finishes: those it names,
// else the task its branch was made for (box/12-chart-misses-the-last-day).
func appChangeTickets(task appTask) []int {
	if len(task.Tickets) > 0 {
		return task.Tickets
	}
	branch, ok := strings.CutPrefix(task.Branch, appDevBranchRef(""))
	if !ok {
		return nil
	}
	if match := appDevTaskBranch.FindStringSubmatch(branch); match != nil {
		if n, err := strconv.Atoi(match[1]); err == nil && n > 0 {
			return []int{n}
		}
	}
	return nil
}

// appDevCloseTickets closes the open tasks numbers with note, and says
// which it closed.
func appDevCloseTickets(team string, numbers []int, note, by string) []int {
	var closed []int
	for _, n := range numbers {
		result, err := appTicketDo(team, appTicketRequest{Action: "show", Number: n})
		if err != nil || result.Ticket == nil || result.Ticket.State == "closed" {
			continue
		}
		if _, err := appTicketDo(team, appTicketRequest{Action: "close", Number: n, Body: note, Author: by}); err == nil {
			closed = append(closed, n)
		}
	}
	return closed
}

// closeReleasedTasks closes the tasks of the changes a release brought,
// and those their combined tasks cover; by is who published it.
func (b *appBroker) closeReleasedTasks(release appRelease, by string) []int {
	byID := map[string]appTask{}
	for _, task := range loadAppTasks(b.team) {
		byID[task.ID] = task
	}
	var closed []int
	for _, change := range release.Changes {
		id, _, _ := strings.Cut(change, " ")
		task, ok := byID[id]
		if !ok {
			continue
		}
		note := fmt.Sprintf("Released in v%d, with %s (“%s”). Closed by %s with the release.", release.Version, task.ID, task.Title, by)
		for _, n := range appChangeTickets(task) {
			if slices.Contains(closed, n) {
				continue
			}
			shown, err := appTicketDo(b.team, appTicketRequest{Action: "show", Number: n})
			if err != nil || shown.Ticket == nil {
				continue
			}
			if shown.Ticket.State != "closed" {
				closed = append(closed, appDevCloseTickets(b.team, []int{n}, note, by)...)
			}
			var covered []int
			for _, c := range appDevCovered(shown.Ticket.Body) {
				if c != n && !slices.Contains(closed, c) {
					covered = append(covered, c)
				}
			}
			closed = append(closed, appDevCloseTickets(b.team, covered, note, by)...)
		}
	}
	slices.Sort(closed)
	return closed
}

// catchUpDevBranch brings a dev box branch that just shipped up to dev,
// when its worktree is as it shipped: a fast-forward to the merge, so
// the next work there starts from what dev has. It says what it did, or
// "" when it left the branch.
func (b *appBroker) catchUpDevBranch(branch, head, dev string) string {
	list, err := appDevBoxExec(b.team, "git", "-C", "/box/repo", "worktree", "list", "--porcelain")
	if err != nil {
		return ""
	}
	path := appWorktreeOfBranch(list, branch)
	if path == "" || path == "/box/repo" {
		return ""
	}
	if status, err := appDevBoxExec(b.team, "git", "-C", path, "status", "--porcelain"); err != nil || strings.TrimSpace(status) != "" {
		return ""
	}
	if now, err := appDevBoxExec(b.team, "git", "-C", path, "rev-parse", "HEAD"); err != nil || strings.TrimSpace(now) != head {
		return ""
	}
	if _, err := appDevBoxExec(b.team, "git", "-C", path, "fetch", "-q", "origin"); err != nil {
		return ""
	}
	if _, err := appDevBoxExec(b.team, "git", "-C", path, "merge", "--ff-only", "-q", "origin/"+dev); err != nil {
		return ""
	}
	return fmt.Sprintf("%s is up to date with dev, for the next work.", branch)
}
