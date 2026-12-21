package cli

// A workspace is not a task (hi_app_dev_lasting_work.md): a task goes
// into a workspace that lasts, Work, as a message to its agent; a change
// says the tasks it finishes in its commits (Task: #13); Publish closes
// the tasks of the version it publishes and leaves the workspaces; and a
// ship brings its workspace's branch up to dev, so the work there goes on.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// appDevWorkBranch is the lasting workspace's branch, and appDevWorkMore
// those of the ones made after it: work-2, work-3.
const appDevWorkBranch = "work"

var appDevWorkMore = regexp.MustCompile(`^work-[0-9]+$`)

// appDevTakesTasks says a workspace can be sent tasks: a worktree of its
// own, not a security patch's (made from production), nor an inspection
// of a pushed branch, nor the one that draws the board.
func appDevTakesTasks(space appDevSpace) bool {
	return space.ID != "" && space.Path != "" && space.Patch == "" && space.Branch != appDevCanvasBranch && !strings.HasPrefix(space.Branch, appDevFolderOf(appDevInspectPrefix))
}

// appDevFolderOf is a branch as herdr names its worktree's folder, which
// the page knows a workspace's branch by.
func appDevFolderOf(branch string) string { return appHerdrFolder(branch) }

// ---------------------------------------------------------------------------
// where each task went

// appDevSent is a task sent into a workspace: its branch, who, when.
type appDevSent struct {
	Branch string    `json:"branch"`
	By     string    `json:"by,omitempty"`
	At     time.Time `json:"at"`
}

func appDevSentPath(team string) string { return filepath.Join(appDir(team), "dev-sent.json") }

// appDevSentTasks is where each task went, by its number.
func appDevSentTasks(team string) map[string]appDevSent {
	sent := map[string]appDevSent{}
	readJSONFile(appDevSentPath(team), &sent)
	return sent
}

// appDevChangeSent changes the record, one writer at a time.
func appDevChangeSent(team string, change func(map[string]appDevSent)) {
	if os.MkdirAll(appDir(team), 0o700) != nil {
		return
	}
	unlock, err := lockFile(appDevSentPath(team) + ".lock")
	if err != nil {
		return
	}
	defer unlock()
	sent := appDevSentTasks(team)
	change(sent)
	writeJSONFile(appDevSentPath(team), sent, 0o600)
}

// appDevForgetSent forgets the tasks sent into branch, when its workspace
// closes: they go back to Start.
func appDevForgetSent(team, branch string) {
	appDevChangeSent(team, func(sent map[string]appDevSent) {
		for n, s := range sent {
			if s.Branch == branch {
				delete(sent, n)
			}
		}
	})
}

// appDevOpenSent is where the open tasks of list went, for the page.
func appDevOpenSent(team string, list []appTicket) map[string]string {
	sent := appDevSentTasks(team)
	open := map[string]string{}
	for _, ticket := range list {
		if s, ok := sent[strconv.Itoa(ticket.Number)]; ok && ticket.State != "closed" {
			open[strconv.Itoa(ticket.Number)] = s.Branch
		}
	}
	return open
}

// ---------------------------------------------------------------------------
// Work, and sending a task into a workspace

// appDevOpenLasting is a workspace that lasts, Work or Canvas, by its
// branch, made from dev when it isn't there, with its pane; made says hi
// made it now.
func appDevOpenLasting(config appConfig, branch, by string) (appDevSpace, string, bool, error) {
	for _, space := range appDevSpacesNow(config.Name) {
		if space.Branch == branch && space.ID != "" {
			return space, "", false, nil
		}
	}
	appDevBoxExec(config.Name, "git", "-C", "/box/repo", "fetch", "-q", "origin")
	// A branch left from one hi lost track of keeps its commits, aside.
	if out, _ := appDevBoxExec(config.Name, "git", "-C", "/box/repo", "rev-parse", "--verify", "-q", "refs/heads/"+branch); strings.TrimSpace(out) != "" {
		appDevBoxExec(config.Name, "git", "-C", "/box/repo", "branch", "-m", branch, branch+"-kept-"+time.Now().UTC().Format("20060102-150405"))
	}
	var created struct {
		Pane struct {
			ID string `json:"pane_id"`
		} `json:"root_pane"`
	}
	if err := appDevHerdr(config.Name, &created, "worktree", "create", "--cwd", "/box/repo", "--branch", branch, "--base", "origin/"+config.Branch, "--focus"); err != nil {
		return appDevSpace{}, "", false, err
	}
	appDevStarted(config.Name, branch, by)
	appDevSpacesForget()
	workspace, _, _ := strings.Cut(created.Pane.ID, ":")
	space := appDevSpace{ID: workspace, Label: branch, Branch: branch, Path: appDevWorktreeOf(config.Name, branch)}
	return space, created.Pane.ID, true, nil
}

// appDevSendRequest sends tasks into a workspace: the one named, or Work.
type appDevSendRequest struct {
	Numbers   []int
	Workspace string // herdr's id; "" for Work
	Agent     string // for a workspace that opens, or an agent that starts
	By        string // who, for the record and the task's note
	Via       string // where: "on the dev page", "in Slack"
}

// appDevSendResult says where the tasks went, and how.
type appDevSendResult struct {
	Workspace string `json:"workspace"`
	Branch    string `json:"branch"`
	Opened    bool   `json:"opened,omitempty"`  // Work opened for them
	Started   bool   `json:"started,omitempty"` // its agent started with them
	Queued    bool   `json:"queued,omitempty"`  // they wait for the agent's turn to end
	Text      string `json:"text"`
}

// appDevSpaceName is a workspace as the page names it.
func appDevSpaceName(branch string) string {
	switch branch {
	case appDevWorkBranch:
		return "Work"
	case appDevCanvasBranch:
		return "Canvas"
	}
	if appDevWorkMore.MatchString(branch) {
		return "Work " + strings.TrimPrefix(branch, "work-")
	}
	return branch
}

// sendTasks sends open tasks into a workspace as one message to its
// agent: at once when it waits, after its turn when it works, or as the
// first message of the agent hi starts there, on its last session.
func (b *appBroker) sendTasks(request appDevSendRequest) (appDevSendResult, error) {
	config, err := loadApp(b.team)
	if err != nil {
		return appDevSendResult{}, err
	}
	var numbers []int
	for _, n := range request.Numbers {
		if n > 0 && !slices.Contains(numbers, n) {
			numbers = append(numbers, n)
		}
	}
	switch {
	case len(numbers) == 0:
		return appDevSendResult{}, errors.New("name a task to send")
	case len(numbers) > appDevCombineMax:
		return appDevSendResult{}, fmt.Errorf("send %d tasks at most at once; search to show fewer", appDevCombineMax)
	}
	slices.Sort(numbers)
	var tickets []appTicket
	for _, n := range numbers {
		shown, err := appTicketDo(b.team, appTicketRequest{Action: "show", Number: n})
		if err != nil {
			return appDevSendResult{}, err
		}
		if shown.Ticket == nil {
			return appDevSendResult{}, fmt.Errorf("there is no task %d", n)
		}
		if shown.Ticket.State == "closed" {
			return appDevSendResult{}, fmt.Errorf("task #%d is closed; reopen it first", n)
		}
		tickets = append(tickets, *shown.Ticket)
	}
	agent := firstNonEmpty(request.Agent, "claude")
	var space appDevSpace
	pane, made := "", false
	if request.Workspace != "" {
		found := false
		for _, s := range appDevSpacesNow(b.team) {
			if s.ID == request.Workspace {
				space, found = s, true
			}
		}
		switch {
		case !found:
			return appDevSendResult{}, errAppDevWorkspaceGone
		case !appDevTakesTasks(space):
			return appDevSendResult{}, fmt.Errorf("%s doesn't take tasks: send them to Work, or start one in a new workspace", firstNonEmpty(space.Branch, space.Label))
		}
	} else {
		if err := appDevAgentOK(b.team, agent, false); err != nil {
			return appDevSendResult{}, err
		}
		if space, pane, made, err = appDevOpenLasting(config, appDevWorkBranch, request.By); err != nil {
			return appDevSendResult{}, err
		}
	}
	message := appDevSendMessage(config, tickets)
	result := appDevSendResult{Workspace: space.ID, Branch: space.Branch, Opened: made}
	name := appDevSpaceName(space.Branch)
	switch {
	case made:
		if err := appDevStartAgent(config, space.Branch, pane, agent, message); err != nil {
			return result, err
		}
		result.Started = true
	default:
		if err := b.giveAgent(config, space, agent, appDevQueued{Text: message, Shown: appDevSendShown(tickets), By: request.By}, &result); err != nil {
			return result, err
		}
	}
	appDevChangeSent(b.team, func(sent map[string]appDevSent) {
		for _, n := range numbers {
			sent[strconv.Itoa(n)] = appDevSent{Branch: space.Branch, By: request.By, At: time.Now().UTC()}
		}
	})
	via := firstNonEmpty(request.Via, "on the dev page")
	for _, n := range numbers {
		appTicketDo(b.team, appTicketRequest{Action: "comment", Number: n, Author: request.By,
			Body: fmt.Sprintf("Sent to %s (branch %s) in the dev box by %s %s.", name, space.Branch, request.By, via)})
	}
	what := "Task " + appDevNumbers(numbers)
	if len(numbers) > 1 {
		what = "Tasks " + appDevNumbers(numbers)
	}
	switch {
	case made:
		result.Text = fmt.Sprintf("%s went to %s, a new workspace that stays, with %s.", what, name, firstNonEmpty(devWatchAgentNames[agent], agent))
	case result.Started:
		result.Text = fmt.Sprintf("%s went to %s, whose agent starts again on its last session.", what, name)
	case result.Queued:
		result.Text = fmt.Sprintf("%s went to %s, and waits for the agent's current step.", what, name)
	default:
		result.Text = fmt.Sprintf("%s went to %s.", what, name)
	}
	return result, nil
}

// giveAgent gives a workspace's agent a message: at once when it waits,
// after its turn when it works, or as its first when hi starts it again.
func (b *appBroker) giveAgent(config appConfig, space appDevSpace, agent string, message appDevQueued, result *appDevSendResult) error {
	running, _, err := devChatAgent(b.team, space.ID)
	if err != nil {
		return err
	}
	switch {
	case !running.Running:
		if err := appDevResumeWith(config, space, running.Pane, agent, message.Text); err != nil {
			return err
		}
		result.Started = true
	case running.Status == "working" || running.Status == "blocked" || appDevChatPrompt(b.team, running, message.Text) != nil:
		// Busy, or asking something first: it waits for the turn's end.
		if err := b.devQueueAdd(space.ID, message); err != nil {
			return err
		}
		result.Queued = true
	}
	return nil
}

// appDevSendShown is a sent message as the chat's queue shows it.
func appDevSendShown(tickets []appTicket) string {
	parts := make([]string, len(tickets))
	for i, ticket := range tickets {
		parts[i] = fmt.Sprintf("#%d %s", ticket.Number, ticket.Title)
	}
	return "Task " + strings.Join(parts, "; ")
}

// appDevSendMessage is what the agent is told of the tasks sent to it.
func appDevSendMessage(config appConfig, tickets []appTicket) string {
	var text strings.Builder
	if len(tickets) == 1 {
		t := tickets[0]
		fmt.Fprintf(&text, "Next, task #%d: %s. Read it with hi dev task show %d, and ask me what isn't clear before you start.", t.Number, t.Title, t.Number)
	} else {
		numbers := make([]int, len(tickets))
		titles := make([]string, len(tickets))
		for i, t := range tickets {
			numbers[i], titles[i] = t.Number, fmt.Sprintf("#%d %s", t.Number, t.Title)
		}
		fmt.Fprintf(&text, "Next, tasks %s, one after another: %s. Read each with hi dev task show <number>, and ask me what isn't clear before you start.", appDevNumbers(numbers), strings.Join(titles, "; "))
	}
	fmt.Fprintf(&text, " Bring this branch up to dev first if it is behind: git fetch origin && git merge origin/%s.", config.Branch)
	example := tickets[0].Number
	fmt.Fprintf(&text, " End each commit message with a line that names the task it is for, such as Task: #%d, so hi knows which tasks a change finishes.", example)
	for _, t := range tickets {
		text.WriteString(appTaskBrief(config.Name, t.Number))
		if len(t.Files) > 0 {
			fmt.Fprintf(&text, " #%d has files (%s): hi dev task files %d puts them in ~/hi/tasks/%d/.", t.Number, strings.Join(t.Files, ", "), t.Number, t.Number)
		}
	}
	return text.String()
}

// appDevResumeWith starts a workspace's agent again with a message: on
// the folder's last session, so it keeps what it learned there, else a
// new one.
func appDevResumeWith(config appConfig, space appDevSpace, pane, agent, message string) error {
	if pane == "" {
		return errors.New("the workspace has no pane to run the agent in")
	}
	command := ""
	if sessions := appDevSessions(config.Name, space.Path); len(sessions) > 0 {
		last := sessions[0]
		agent = last.Agent
		switch last.Agent {
		case "claude":
			model, effort := appDevStartChoice(config)
			command = "claude --model " + shellQuote(model) + " --effort " + shellQuote(effort) + " --resume " + shellQuote(last.ID) + " " + shellQuote(message)
		case "codex":
			command = "codex resume " + shellQuote(last.ID) + " " + shellQuote(message)
		}
	}
	if err := appDevTrust(config.Name, agent, space.Path); err != nil {
		return fmt.Errorf("%s's settings: %w", agent, err)
	}
	if command == "" {
		if err := appDevAgentOK(config.Name, agent, false); err != nil {
			return err
		}
		command = appDevAgentCommand(agent, message)
		if agent == "claude" {
			command = appDevClaudeCommand(config, message)
		}
	}
	return appDevHerdrDo(config.Name, "pane", "run", pane, command)
}

// ---------------------------------------------------------------------------
// which tasks a change finishes

var appDevTaskLine = regexp.MustCompile(`(?im)^task:[ \t]*(#[0-9]+(?:[ \t]*(?:,|and)[ \t]*#[0-9]+)*)[ \t.]*$`)

// appDevCommitTickets are the tasks the commits base..head name, in a last
// line such as Task: #13 (or Task: #11, #13).
func appDevCommitTickets(repo, base, head string) []int {
	if head == "" {
		return nil
	}
	span := head
	if base != "" {
		span = base + ".." + head
	}
	var numbers []int
	for _, line := range appDevTaskLine.FindAllStringSubmatch(boxGit(repo, "log", "--format=%B", span), -1) {
		for _, match := range appDevTaskNumber.FindAllStringSubmatch(line[1], -1) {
			if n, err := strconv.Atoi(match[1]); err == nil && n > 0 && !slices.Contains(numbers, n) {
				numbers = append(numbers, n)
			}
		}
	}
	slices.Sort(numbers)
	return numbers
}

// appDevTicketTitles is a change's title from its tasks': "Add part
// search; Hide the cell references".
func appDevTicketTitles(team string, numbers []int) string {
	var titles []string
	for _, n := range numbers {
		if shown, err := appTicketDo(team, appTicketRequest{Action: "show", Number: n}); err == nil && shown.Ticket != nil {
			titles = append(titles, shown.Ticket.Title)
		}
	}
	return strings.Join(titles, "; ")
}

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

// devShipTickets settles the tasks a ship finishes, before the merge:
// those its commits new to dev name, unless they were given; and its
// title from theirs, when none was given.
func (b *appBroker) devShipTickets(request *appDevShipRequest, head string) {
	if !request.TicketsSet {
		dev := ""
		if config, err := loadApp(b.team); err == nil {
			dev = config.Branch
		}
		request.Tickets = appDevCommitTickets(b.repo, boxGit(b.repo, "merge-base", dev, head), head)
	}
	if strings.TrimSpace(request.Title) == "" && len(request.Tickets) > 0 {
		request.Title = appClipText(appDevTicketTitles(b.team, request.Tickets), 150)
	}
}

// devTellShipped notes on each task a change finishes that it is in dev.
func (b *appBroker) devTellShipped(task appTask) {
	for _, n := range task.Tickets {
		appTicketDo(b.team, appTicketRequest{Action: "comment", Number: n, Author: firstNonEmpty(task.AddedBy, "hi"),
			Body: fmt.Sprintf("In dev as %s (“%s”), on the preview. hi closes this task when a version with it is published.", task.ID, task.Title)})
	}
}

// devStartNewInto is Start something new into a workspace: the words
// filed as a task, which goes to the workspace named, or to Work.
func (b *appBroker) devStartNewInto(by, text, agent string, files []appAttachment, workspace, via string) (appTicket, appDevSendResult, error) {
	text = strings.TrimSpace(text)
	switch {
	case text == "":
		return appTicket{}, appDevSendResult{}, errors.New("say what it's for")
	case len(text) > appDevChatTextMax:
		return appTicket{}, appDevSendResult{}, fmt.Errorf("that's longer than %s", formatDataSize(appDevChatTextMax))
	case appDevAgentOK(b.team, firstNonEmpty(agent, "claude"), false) != nil:
		return appTicket{}, appDevSendResult{}, appDevAgentOK(b.team, firstNonEmpty(agent, "claude"), false)
	}
	ticket, err := appDevAddTicket(b.team, by, appDevNewTitle(text), text, files)
	if err != nil {
		return appTicket{}, appDevSendResult{}, err
	}
	sent, err := b.sendTasks(appDevSendRequest{Numbers: []int{ticket.Number}, Workspace: workspace, Agent: agent, By: by, Via: via})
	if err != nil {
		err = fmt.Errorf("task #%d is filed, but it didn't go to a workspace: %w", ticket.Number, err)
	}
	return ticket, sent, err
}

// appDevTicketBrief is a task as Add to Preview lists it.
type appDevTicketBrief struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
}

// devShipCandidates are the open tasks a ship of branch may finish: those
// its commits new to dev name, and the others sent into its workspace.
func (b *appBroker) devShipCandidates(branch string) (named, sent []appDevTicketBrief) {
	named, sent = []appDevTicketBrief{}, []appDevTicketBrief{}
	open := map[int]string{}
	if list, err := appDevPageTickets(b.team, false); err == nil {
		for _, ticket := range list.Tickets {
			if ticket.State != "closed" {
				open[ticket.Number] = ticket.Title
			}
		}
	}
	var numbers []int
	if head, err := b.fetchDevBranch(branch); err == nil {
		if config, err := loadApp(b.team); err == nil {
			numbers = appDevCommitTickets(b.repo, boxGit(b.repo, "merge-base", config.Branch, head), head)
		}
	}
	for _, n := range numbers {
		if title, ok := open[n]; ok {
			named = append(named, appDevTicketBrief{n, title})
		}
	}
	var others []int
	for key, s := range appDevSentTasks(b.team) {
		n, _ := strconv.Atoi(key)
		if _, ok := open[n]; ok && s.Branch == branch && !slices.Contains(numbers, n) {
			others = append(others, n)
		}
	}
	slices.Sort(others)
	for _, n := range others {
		sent = append(sent, appDevTicketBrief{n, open[n]})
	}
	return named, sent
}
