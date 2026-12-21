package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
)

// A combined task is one task for many: v2.6.478's "Solve these tasks in
// one" filed it for the open tasks not started yet. Its text ends with a
// "Covers #11, #12 and #13." line, which the agent reads, and which Finish
// and Publish read to close them all. Since v2.6.480 the page sends the
// tasks into one workspace instead (hi_app_dev_lasting_work.md), and the
// combined tasks made before close theirs as they did. hi keeps which task
// covers which too (tickets/covers.json), for the page's list, as the
// forges list tasks without their text.

// appDevCombineMax is the most tasks sent into a workspace at once.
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

// appDevCloseCovered closes the open tasks a combined task covers, once
// its work shipped as shipped, and says which it closed.
func appDevCloseCovered(team string, combined appTicket, shipped, by string) []int {
	defer appDevSaveCovers(team, combined.Number, nil)
	covered := slices.DeleteFunc(appDevCovered(combined.Body), func(n int) bool { return n == combined.Number })
	return appDevCloseTickets(team, covered, fmt.Sprintf("Shipped into dev with task #%d as %s; finished by %s.", combined.Number, shipped, by), by)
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
