package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A combined task is one task for many: the dev page's "Solve these tasks
// in one" files it for the open tasks not started yet, and starts it like
// any other. Its text ends with a "Covers #11, #12 and #13." line, which
// the agent reads, and which Finish reads to close them all once its work
// is in dev. hi keeps which task covers which too (tickets/covers.json),
// for the page's list, as the forges list tasks without their text.

// appDevCombineMax is the most tasks one combined task covers.
const appDevCombineMax = 30

var appDevCoversLine = regexp.MustCompile(`(?m)^Covers (#\d+(?:(?:, | and )#\d+)*)\.\s*$`)
var appDevTaskNumber = regexp.MustCompile(`#(\d+)`)

// appDevCovered is the tasks a combined task's text says it covers.
func appDevCovered(body string) []int {
	line := appDevCoversLine.FindStringSubmatch(body)
	if line == nil {
		return nil
	}
	var numbers []int
	for _, match := range appDevTaskNumber.FindAllStringSubmatch(line[1], -1) {
		if n, err := strconv.Atoi(match[1]); err == nil && n > 0 && !slices.Contains(numbers, n) {
			numbers = append(numbers, n)
		}
	}
	return numbers
}

// appDevNumbers says task numbers as people do: "#11, #12 and #13".
func appDevNumbers(numbers []int) string {
	names := make([]string, len(numbers))
	for i, n := range numbers {
		names[i] = "#" + strconv.Itoa(n)
	}
	return adminAnd(names)
}

// appDevCombineTickets files one task that covers the open tasks numbers,
// and says on each that it's covered.
func appDevCombineTickets(team, by string, numbers []int) (appTicket, error) {
	var unique []int
	for _, n := range numbers {
		if n > 0 && !slices.Contains(unique, n) {
			unique = append(unique, n)
		}
	}
	switch {
	case len(unique) < 2:
		return appTicket{}, errors.New("choose two tasks or more to solve in one")
	case len(unique) > appDevCombineMax:
		return appTicket{}, fmt.Errorf("one task covers %d tasks at most; search to show fewer", appDevCombineMax)
	}
	slices.Sort(unique)
	lines := []string{"Solve these tasks in one piece of work:", ""}
	for _, n := range unique {
		result, err := appTicketDo(team, appTicketRequest{Action: "show", Number: n})
		if err != nil {
			return appTicket{}, err
		}
		if result.Ticket == nil {
			return appTicket{}, fmt.Errorf("there is no task %d", n)
		}
		if result.Ticket.State == "closed" {
			return appTicket{}, fmt.Errorf("task #%d is closed already; load the tasks again", n)
		}
		lines = append(lines, fmt.Sprintf("- #%d %s", n, result.Ticket.Title))
	}
	list := appDevNumbers(unique)
	lines = append(lines, "",
		"Read each with hi dev task show <number>. When this work is in dev and finished, hi closes them too.",
		"", "Covers "+list+".")
	title := "Solve tasks " + list
	if len(title) > 70 {
		title = fmt.Sprintf("Solve %d tasks: #%d to #%d", len(unique), unique[0], unique[len(unique)-1])
	}
	ticket, err := appDevAddTicket(team, by, title, strings.Join(lines, "\n"), nil)
	if err != nil {
		return appTicket{}, err
	}
	appDevSaveCovers(team, ticket.Number, unique)
	for _, n := range unique {
		appTicketDo(team, appTicketRequest{Action: "comment", Number: n, Author: by,
			Body: fmt.Sprintf("Covered by task #%d, filed by %s on the dev page. hi closes this task when that one's work is in dev.", ticket.Number, by)})
	}
	return ticket, nil
}

// appDevCloseCovered closes the open tasks a combined task covers, once
// its work shipped as shipped, and says which it closed.
func appDevCloseCovered(team string, combined appTicket, shipped, by string) []int {
	defer appDevSaveCovers(team, combined.Number, nil)
	var closed []int
	for _, n := range appDevCovered(combined.Body) {
		if n == combined.Number {
			continue
		}
		result, err := appTicketDo(team, appTicketRequest{Action: "show", Number: n})
		if err != nil || result.Ticket == nil || result.Ticket.State == "closed" {
			continue
		}
		note := fmt.Sprintf("Shipped into dev with task #%d as %s; finished by %s.", combined.Number, shipped, by)
		if _, err := appTicketDo(team, appTicketRequest{Action: "close", Number: n, Body: note, Author: by}); err == nil {
			closed = append(closed, n)
		}
	}
	return closed
}

func appDevCoversPath(team string) string { return filepath.Join(appTicketsDir(team), "covers.json") }

// appDevCovers is which combined task covers which tasks, by its number.
func appDevCovers(team string) map[string][]int {
	covers := map[string][]int{}
	readJSONFile(appDevCoversPath(team), &covers)
	return covers
}

// appDevSaveCovers keeps the tasks combined covers, or forgets it at none.
func appDevSaveCovers(team string, combined int, numbers []int) {
	if os.MkdirAll(appTicketsDir(team), 0o700) != nil {
		return
	}
	unlock, err := lockFile(filepath.Join(appTicketsDir(team), ".covers.lock"))
	if err != nil {
		return
	}
	defer unlock()
	covers := appDevCovers(team)
	key := strconv.Itoa(combined)
	if _, had := covers[key]; !had && len(numbers) == 0 {
		return
	}
	if len(numbers) == 0 {
		delete(covers, key)
	} else {
		covers[key] = numbers
	}
	writeJSONFile(appDevCoversPath(team), covers, 0o600)
}

// appDevOpenCovers is the covers of the combined tasks open in list.
func appDevOpenCovers(team string, list []appTicket) map[string][]int {
	covers := appDevCovers(team)
	open := map[string][]int{}
	for _, ticket := range list {
		if numbers, ok := covers[strconv.Itoa(ticket.Number)]; ok && ticket.State != "closed" {
			open[strconv.Itoa(ticket.Number)] = numbers
		}
	}
	return open
}
