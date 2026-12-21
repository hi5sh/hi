package cli

// The lead starts work on a task in the dev box when an owner asks in
// Slack, as Start does on the dev page: the task goes to Work, the
// lasting workspace, and waits there behind the agent's current step
// (hi_app_dev_lasting_work.md).

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
)

// appDevTaskBranch is a task's number in its branch, such as 12 in
// 12-chart-misses-the-last-day (appDevTicketBranch).
var appDevTaskBranch = regexp.MustCompile(`^([0-9]+)(?:-|$)`)

// appDevTaskInProgress is the task number a workspace of its own works
// on, by its branch, or 0.
func appDevTaskInProgress(space appDevSpace) int {
	match := appDevTaskBranch.FindStringSubmatch(space.Branch)
	if match == nil || space.Path == "" {
		return 0
	}
	number, _ := strconv.Atoi(match[1])
	return number
}

// appDevTaskWhere is the workspace a task is worked in, by its branch:
// the one it went into, or a workspace of its own; "" for none.
func appDevTaskWhere(team string, number int, spaces []appDevSpace) string {
	went := appDevSentTasks(team)[strconv.Itoa(number)].Branch
	for _, space := range spaces {
		if space.Path != "" && (space.Branch == went || appDevTaskInProgress(space) == number) {
			return space.Branch
		}
	}
	return ""
}

// appDevTaskLink is the dev page's link that opens on a task's work,
// for the channel: without the address's key, which a public dev page's
// URL has. Owners open it signed in, from the link in their DM.
func appDevTaskLink(team string, number int) string {
	page, ok := loadAppDevPage(team)
	if !ok {
		return ""
	}
	link, err := url.Parse(page.URL)
	if err != nil {
		return ""
	}
	link.RawQuery, link.Fragment = "", fmt.Sprintf("task-%d", number)
	return link.String()
}

// leadStart is hi app task start <n> from the lead, for user, who asked.
func (b *appBroker) leadStart(number int, user string) (string, error) {
	config, err := loadApp(b.team)
	if err != nil {
		return "", err
	}
	if !slackIDPattern.MatchString(user) || !appBuilds(config, user) {
		return "", fmt.Errorf("only the app's owners and developers start work in the dev box (%s); offer to tell them it's ready", appPeople(slices.Concat(config.Owners, config.Developers)))
	}
	shown, err := appTicketDo(b.team, appTicketRequest{Action: "show", Number: number})
	if err != nil {
		return "", err
	}
	if shown.Ticket == nil {
		return "", fmt.Errorf("there is no task %d", number)
	}
	if shown.Ticket.State == "closed" {
		return "", fmt.Errorf("task %d is closed; an owner reopens it on the dev page", number)
	}
	spaces, err := appDevSpaces(b.team)
	if err != nil {
		return "", fmt.Errorf("the dev box isn't answering, so nothing started: %w", err)
	}
	progress := func(text string) string {
		if link := appDevTaskLink(b.team, number); link != "" {
			return text + " You should follow the progress in the developer view: " + link
		}
		return text + " You should follow the progress on the dev page."
	}
	if where := appDevTaskWhere(b.team, number, spaces); where != "" {
		return progress(fmt.Sprintf("Task #%d is already in progress, in %s!", number, appDevSpaceName(where))), nil
	}
	name := user
	if b.channel != nil {
		name = firstNonEmpty(b.channel.userName(user), user)
	}
	sent, err := b.sendTasks(appDevSendRequest{Numbers: []int{number}, Agent: "claude", By: name, Via: "in Slack, through the lead"})
	if sent.Opened {
		appDevStartedUser(b.team, sent.Branch, user)
	}
	if err != nil {
		if sent.Branch == "" {
			return "", fmt.Errorf("the dev box didn't take it, so nothing started: %w", err)
		}
		return "", err
	}
	fmt.Fprintf(os.Stderr, "app %s: the lead sent task %d to %s for %s\n", b.team, number, sent.Branch, name)
	if sent.Queued {
		return progress(fmt.Sprintf("Task #%d is sent to %s in the dev box. It waits for the agent's current step.", number, appDevSpaceName(sent.Branch))), nil
	}
	return progress(fmt.Sprintf("Task #%d is now in progress, in %s!", number, appDevSpaceName(sent.Branch))), nil
}
