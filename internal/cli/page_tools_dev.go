package cli

// The dev page's tools (page_tools.go): look, open, start, tell, news,
// answer, stop, change, and ask_for. They reach every workspace, task and
// session of the app, not only what is open on the screen.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// devAsks is, in a request's context, whom hi asks its own dev page's routes
// for.
type devAsks struct{}

// devTools are the tools of one person, on the dev page of one app.
type devTools struct {
	b      *appBroker
	routes http.Handler // the dev page, with its gate
	person appPersonKey
	// by comes before a message, so that everyone sees whose it is.
	by string
	// here is the workspace that is open on the person's page, and page has
	// that page do something.
	here func() string
	page pageActs
	// changed has the page look again.
	changed func()
	// door is another program with a key, in place of a voice on the page
	// (door_dev.go).
	door *doorUse
}

const devWorkAbout = "Which workspace, by its name or its task's number, as when the person says «the coder on the login page». Leave it out only when they mean the one that is open."

func (d *devTools) tools() []pageTool {
	work := chatText(devWorkAbout)
	say := func(voice, program string) string { // the two differ in who shows things, and who waits
		if d.door != nil {
			return program
		}
		return voice
	}
	tell := map[string]any{"text": chatText("The whole request to the coder, in the person's language, as they would have typed it to it, with what you see that makes it clear"), "work": work}
	news := map[string]any{"work": work}
	if d.door == nil {
		tell["picture"] = map[string]any{"type": "boolean", "description": "true to send a picture of the shared screen along, as it is now: when the words alone don't show what is meant"}
	} else {
		news["wait"] = toolWaits
	}
	tools := []pageTool{
		{Name: "look", About: say("Find out how things stand in this app, to tell the person or to know it yourself. The screen stays as it is: when the person wants to see something, use open.", "Find out how things stand in this app."),
			Whats: []toolWhat{
				{"overview", "everything in short, begin there when you don't know where to look"}, {"tasks", "the open tasks"}, {"task", "one of them, in full"},
				{"work", "one workspace, with what its coder said last"}, {"changes", "the files changed in a workspace; with a file's path as name, what changed in it"},
				{"checks", "the tests and how they went"}, {"logs", "what the app wrote; name is production or preview"}, {"files", "a folder's files"}, {"file", "one file's text"},
				{"code", "search the code for the words in name"}, {"versions", "what was published"}, {"decisions", "what was decided for the app, and why"},
				{"incidents", "what went wrong in production"}, {"cost", "what the app's models cost this month"},
			},
			Args: chatObject([]string{"what"}, map[string]any{
				"name": chatText("Which one: a task's number, a path, words to search for, production or preview"),
				"work": work,
			}), Do: toolDo(d.look)},
		{Name: "open", About: say("Show something on the person's screen, when they say show, open or go to.", "Take up a workspace. From then on tell, news, answer and stop are about its coder, until you open another. Nothing moves on the person's screen."),
			Whats: []toolWhat{{"work", say("go to a workspace and its coder", "a workspace, by its name or its task's number")}, {"task", "a task"}, {"file", "a file of the open workspace"}, {"panel", "one of the page's panels"}},
			Args: chatObject([]string{"what", "name"}, map[string]any{
				"name": chatText(say("Which one: a workspace's name, a task's number, a file's path, or one of the panels "+strings.Join(devPanels, ", "), "Which one")),
			}), Do: toolDo(d.open)},
		{Name: "start", About: "Start something new.",
			Whats: []toolWhat{
				{"task", "write a task down, without starting it"}, {"work", "have the coder start on something new, from text, or on a task that is there, by its number as name"},
				{"conversation", "a new, empty conversation with the coder of the open workspace"}, {"sketch", "have new ideas for the app drawn on the canvas"},
				{"check", "run one of the checks, such as the tests, by its name"},
			},
			Args: chatObject([]string{"what"}, map[string]any{
				"name":  chatText("The number of a task that is there, a check's name, or for a new task a short title"),
				"text":  chatText("The whole request, in the person's language"),
				"apart": map[string]any{"type": "boolean", "description": "true for work in a workspace of its own, beside what the coder does now"},
				"work":  work,
			}), Do: toolDo(d.start)},
		{Name: "tell", About: "Pass the person's request or answer on to the coder. It returns at once. " + say("hi tells you later what came of it.", "news says later what came of it."),
			Args: chatObject([]string{"text"}, tell), Do: toolDo(d.tell), Picture: d.door != nil},
		{Name: "news", About: "How a coder stands now: whether it works, what it asks, and what it said last." + say("", " Also what came of what you asked the person for."),
			Args: chatObject([]string{}, news), Do: toolDo(d.news)},
		{Name: "answer", About: "Answer the question the coder waits with. Only with the person's own answer.",
			Args: chatObject([]string{"option"}, map[string]any{"option": map[string]any{"type": "integer", "description": "The number of the choice, from 1"}, "work": work}), Do: toolDo(d.answer)},
		{Name: "stop", About: "Stop what the coder does now. Only when the person asks for it.",
			Args: chatObject([]string{}, map[string]any{"work": work}), Do: toolDo(d.halt)},
		{Name: "change", About: "Change something that is there.",
			Whats: []toolWhat{
				{"model", "the coder's model, or how hard it thinks"}, {"task_title", "a task's title"}, {"task_text", "a task's words, all of them anew"}, {"task_note", "add a note to a task"},
				{"task_state", "close a task, or open it again"}, {"preview", "what the app's preview shows, a workspace's work or dev, which is what everyone added"},
			},
			Args: chatObject([]string{"what", "to"}, map[string]any{
				"name": chatText("The task's number"),
				"to":   chatText("What it becomes: a model's name, the words, closed or open, a workspace's name or dev"),
				"work": work,
			}), Do: toolDo(d.change)},
		{Name: "ask_for", About: say("Have hi's page ask the person, for what can't be undone or what others see. It isn't done until they press the button there, or tell you to.", toolAsksFor),
			Whats: []toolWhat{
				{"publish", "the preview becomes production"}, {"add", "a workspace's work goes on the preview, for the next version"}, {"finish", "done with a workspace"}, {"discard", "throw a workspace's work away"},
				{"roll_back", "production goes back to an earlier version, with its number as name"}, {"allow_site", "let the dev box reach a site the coder asks for"},
			},
			Args: chatObject([]string{"what"}, map[string]any{
				"name": chatText("A version's number, or a site"),
				"work": work,
			}), Do: toolDo(d.askFor)},
	}
	if d.door == nil { // who may get in is between the person and their voice
		for i := range tools {
			switch tools[i].Name {
			case "look":
				tools[i].Whats = append(tools[i].Whats, devWhoLooks...)
			case "ask_for":
				tools[i].Whats = append(tools[i].Whats, devWhoAsks...)
				devWhoArgs(tools[i].Args["properties"].(map[string]any))
			}
		}
	}
	return toolClean(d.gated(toolReady(tools, d.may())), redactQText)
}

// gated has each tool look first whether the person may still be here: some
// ask no route of the page.
func (d *devTools) gated(tools []pageTool) []pageTool {
	for i := range tools {
		do := tools[i].Do
		tools[i].Do = func(ctx context.Context, args json.RawMessage) (string, error) {
			request, err := http.NewRequestWithContext(context.WithValue(ctx, devAsks{}, d.person), http.MethodGet, "http://127.0.0.1"+appDevPagePrefix, nil)
			if err != nil {
				return "", err
			}
			if _, _, err := d.b.devPagePerson(request); err != nil {
				return "", err
			}
			return do(ctx, args)
		}
	}
	return tools
}

// devPanels are the dev page's panels, by the names people see.
var devPanels = []string{"tasks", "incidents", "workspaces", "files", "search", "checks", "decisions", "users", "sign-in", "keys", "knowledge", "changes", "logs", "preview", "publish", "data", "costs", "usage", "system"}

// ask asks one of the dev page's routes, as the person.
func (d *devTools) ask(ctx context.Context, method, path string, body, into any) error {
	return ownJSON(context.WithValue(ctx, devAsks{}, d.person), d.routes, method, appDevPagePrefix+"api/"+path, body, into)
}

// devSight is the page as the person has it.
type devSight struct {
	appDevPageView
	tickets []appTicket
	sent    map[string]string // the workspace a task went into, by its branch
	names   []string          // the workspaces' names, in their order
	door    bool              // it is for a program, which has no screen
}

func (d *devTools) sight(ctx context.Context) (devSight, error) {
	var s devSight
	if err := d.ask(ctx, http.MethodGet, "state", nil, &s.appDevPageView); err != nil {
		return s, err
	}
	// What the page lists as work: the others are the box's own. A key for one
	// workspace sees no other.
	s.Workspaces = slices.DeleteFunc(s.Workspaces, func(space appDevSpace) bool {
		return space.Path == "" && space.Agent == "" || d.door != nil && d.door.key.Of != "" && devSpaceKey(space) != d.door.key.Of
	})
	var tasks struct {
		Tickets []appTicket       `json:"tickets"`
		Sent    map[string]string `json:"sent"`
	}
	d.ask(ctx, http.MethodGet, "tickets", nil, &tasks) // without them, the names are shorter
	s.tickets, s.sent, s.door = tasks.Tickets, tasks.Sent, d.door != nil
	for _, space := range s.Workspaces {
		s.names = append(s.names, s.nameOf(space))
	}
	return s, nil
}

// devTaskOf is the task a workspace was made for, from its branch, 0 for
// none.
func devTaskOf(space appDevSpace) int {
	number, _, _ := strings.Cut(space.Branch, "-")
	n, _ := strconv.Atoi(number)
	return n
}

// nameOf is a workspace's name, as the page shows it.
func (s devSight) nameOf(space appDevSpace) string {
	if n := devTaskOf(space); n > 0 {
		for _, ticket := range s.tickets {
			if ticket.Number == n {
				return fmt.Sprintf("#%d %s", n, ticket.Title)
			}
		}
	}
	switch rest, more := strings.CutPrefix(space.Branch, "work-"); {
	case space.Branch == "work":
		return "Work"
	case space.Branch == "canvas":
		return "Canvas"
	case more:
		return "Work " + rest
	}
	return firstNonEmpty(space.Label, space.Branch, space.ID)
}

// space is the workspace a person means, or the open one.
func (s devSight) space(said, open string) (appDevSpace, string, error) {
	if strings.TrimSpace(said) == "" {
		for i, space := range s.Workspaces {
			if space.ID == open {
				return space, s.names[i], nil
			}
		}
		return appDevSpace{}, "", errors.New("no workspace is open: say which one")
	}
	i, err := toolFind("workspace", said, s.names)
	if err != nil {
		return appDevSpace{}, "", err
	}
	return s.Workspaces[i], s.names[i], nil
}

// workspace is space, for a tool that needs nothing else of the page.
func (d *devTools) workspace(ctx context.Context, said string) (id, name string, err error) {
	if open := d.here(); strings.TrimSpace(said) == "" && open != "" && d.door == nil {
		return open, "", nil
	}
	s, err := d.sight(ctx)
	if err != nil {
		return "", "", err
	}
	space, name, err := s.space(said, d.here())
	return space.ID, name, err
}

// ---------------------------------------------------------------------------
// look

func (d *devTools) look(ctx context.Context, ask toolAsk) (string, error) {
	name := string(ask.Name)
	in := func(route string, more url.Values) (string, error) { // a route of a workspace
		id, _, err := d.workspace(ctx, ask.Work)
		if err != nil {
			return "", err
		}
		if more == nil {
			more = url.Values{}
		}
		more.Set("workspace", id)
		return route + "?" + more.Encode(), nil
	}
	switch ask.What {
	case "overview", "":
		s, err := d.sight(ctx)
		if err != nil {
			return "", err
		}
		return s.overview(d.b.team, d.here()), nil
	case "tasks":
		s, err := d.sight(ctx)
		if err != nil {
			return "", err
		}
		return s.tasks(), nil
	case "task":
		return d.lookTask(ctx, name)
	case "work":
		return d.lookWork(ctx, firstNonEmpty(ask.Work, name))
	case "changes":
		return d.lookChanges(ctx, in, name)
	case "checks":
		route, err := in("checks", nil)
		if err != nil {
			return "", err
		}
		var got struct {
			Checks []appDevCheck   `json:"checks"`
			Run    *appDevCheckRun `json:"run"`
		}
		if err := d.ask(ctx, http.MethodGet, route, nil, &got); err != nil {
			return "", err
		}
		return devChecksText(got.Checks, got.Run), nil
	case "logs":
		slot := appSlotProduction
		if strings.Contains(strings.ToLower(name), "preview") {
			slot = appSlotPreview
		}
		var view appDevLogView
		if err := d.ask(ctx, http.MethodGet, "logs?source=output&slot="+slot, nil, &view); err != nil {
			return "", err
		}
		return devLogText(view), nil
	case "files", "file":
		return d.lookFile(ctx, ask.Work, name, ask.What == "file")
	case "code":
		route, err := in("search", url.Values{"q": {name}})
		if err != nil {
			return "", err
		}
		var got struct {
			Matches []appDevSearchMatch `json:"matches"`
			More    bool                `json:"more"`
		}
		if err := d.ask(ctx, http.MethodGet, route, nil, &got); err != nil {
			return "", err
		}
		if len(got.Matches) == 0 {
			return "Nothing in the code has that.", nil
		}
		lines := []string{}
		for _, match := range got.Matches {
			if devSecretFile(match.Path) {
				match.Text = "(a file that may have keys: the person reads it on the page)"
			}
			lines = append(lines, fmt.Sprintf("%s:%d «%s»", match.Path, match.Line, clipRunes(strings.TrimSpace(match.Text), 160)))
		}
		return toolLines(lines, 40), nil
	case "versions":
		s, err := d.sight(ctx)
		if err != nil {
			return "", err
		}
		lines := []string{fmt.Sprintf("Production runs version %d.", s.Status.Production)}
		for _, release := range s.Releases {
			lines = append(lines, fmt.Sprintf("Version %d, %s, by %s: «%s»", release.Version, toolAgo(release.Released), firstNonEmpty(release.By, "somebody"), clipRunes(release.Notes, 300)))
		}
		return toolLines(lines, 12), nil
	case "decisions":
		return d.lookDecisions(ctx, name)
	case "sign_in", "users":
		return d.lookWho(ctx, ask.What)
	case "incidents":
		s, err := d.sight(ctx)
		if err != nil {
			return "", err
		}
		if len(s.Incidents) == 0 {
			return "No incident is open.", nil
		}
		lines := []string{}
		for _, one := range s.Incidents {
			line := fmt.Sprintf("Incident %s, since %s, %s: «%s» %s", one.ID, toolAgo(one.Opened), one.Status, one.Title, clipRunes(one.Detail, 400))
			if n := len(one.Events); n > 0 {
				line += " The last of it: «" + clipRunes(one.Events[n-1].Result, 400) + "»"
			}
			lines = append(lines, line)
		}
		return toolLines(lines, 10), nil
	case "cost":
		var got struct {
			Spend modelSpend `json:"spend"`
		}
		if err := d.ask(ctx, http.MethodGet, "spend?month="+time.Now().Format("2006-01"), nil, &got); err != nil {
			return "", err
		}
		lines := []string{fmt.Sprintf("This month the app's models cost %s, for %s.", formatDollars(got.Spend.USD), toolCount(got.Spend.Calls, "call", "calls"))}
		for _, row := range got.Spend.ByWho {
			lines = append(lines, fmt.Sprintf("%s: %s", row.Name, formatDollars(row.USD)))
		}
		return toolLines(lines, 12), nil
	}
	return "", fmt.Errorf("there is no %q to look at", clipRunes(ask.What, 40))
}

// line is a workspace, in a line.
func (s devSight) line(i int, open string) string {
	space := s.Workspaces[i]
	var parts []string
	switch {
	case space.Agent == "":
		parts = append(parts, "no agent runs in it")
	case space.Status == "working":
		parts = append(parts, "its coder works"+devSince(space.Since))
	case space.Status == "blocked":
		parts = append(parts, "its coder waits for the person: "+firstNonEmpty(space.Waiting, "it asks something"))
	case space.Status == "done":
		parts = append(parts, "its coder is done, and nobody looked yet")
	default:
		parts = append(parts, "its coder waits for the next request")
	}
	if space.Ahead > 0 {
		parts = append(parts, toolCount(space.Ahead, "commit isn't", "commits aren't")+" on the preview yet")
	}
	if space.Dirty {
		parts = append(parts, "it has changes that aren't committed")
	}
	if space.Shipped {
		parts = append(parts, "its work is on the preview")
	}
	if space.Note != "" {
		parts = append(parts, "the coder's note: «"+clipRunes(space.Note, 200)+"»")
	}
	name := "«" + s.names[i] + "»"
	if space.ID == open {
		name += map[bool]string{false: " (open on the screen)", true: " (the open one)"}[s.door]
	}
	return name + ": " + strings.Join(parts, "; ") + "."
}

func devSince(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return ", since " + formatDuration(time.Since(at))
}

func (s devSight) overview(team, open string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "The app %s. The person is %s.\n", team, map[bool]string{true: "one of its owners", false: "one of its developers"}[s.Level == appLevelOwner])
	if s.Status.Production > 0 {
		fmt.Fprintf(&b, "Production runs version %d. ", s.Status.Production)
	} else {
		b.WriteString("Nothing is published yet. ")
	}
	if n := len(s.Changes); n > 0 {
		titles := []string{}
		for _, change := range s.Changes {
			titles = append(titles, change.Title)
		}
		fmt.Fprintf(&b, "The preview has %s for the next version: %s.\n", toolCount(n, "change", "changes"), toolNames(titles, 8))
	} else {
		b.WriteString("The preview has nothing new to publish.\n")
	}
	if branch := s.Status.PreviewBranch; branch != "" {
		fmt.Fprintf(&b, "The preview shows the work of %s now, not dev.\n", branch)
	}
	if len(s.Workspaces) == 0 {
		b.WriteString("No work is open.\n")
	} else {
		lines := []string{}
		for i := range s.Workspaces {
			lines = append(lines, s.line(i, open))
		}
		b.WriteString("Workspaces:\n" + toolLines(lines, 12) + "\n")
	}
	if n := len(s.tickets); n > 0 {
		fmt.Fprintf(&b, "%s open.\n", toolCount(n, "task is", "tasks are"))
	}
	for _, incident := range s.Incidents {
		fmt.Fprintf(&b, "Incident %s is %s: «%s»\n", incident.ID, incident.Status, clipRunes(incident.Title, 200))
	}
	for _, want := range s.Access.Asks {
		fmt.Fprintf(&b, "A coder asks to reach the site %s. An owner allows it.\n", want.Host)
	}
	return strings.TrimSpace(b.String())
}

func (s devSight) tasks() string {
	if len(s.tickets) == 0 {
		return "There are no open tasks."
	}
	where := map[string]string{}
	for i, space := range s.Workspaces {
		where[space.Branch] = s.names[i]
	}
	lines := []string{}
	for _, ticket := range s.tickets {
		line := fmt.Sprintf("#%d «%s»", ticket.Number, clipRunes(ticket.Title, 160))
		if name := where[s.sent[strconv.Itoa(ticket.Number)]]; name != "" {
			line += ", in the workspace «" + name + "»"
		}
		for _, change := range s.Changes {
			if slices.Contains(change.Tickets, ticket.Number) {
				line += ", on the preview"
				break
			}
		}
		lines = append(lines, line)
	}
	return fmt.Sprintf("%s:\n%s", toolCount(len(lines), "open task", "open tasks"), toolLines(lines, 40))
}

// devNumber is a task's number, as people say it: 12, #12, task 12.
func devNumber(said string) (int, error) {
	for _, word := range toolWords(said) {
		if n, err := strconv.Atoi(word); err == nil && n > 0 {
			return n, nil
		}
	}
	return 0, errors.New("say the task's number")
}

// devIsNumber says that a name is a task's number and nothing else.
func devIsNumber(said string) bool {
	words := toolWords(said)
	if len(words) == 2 && (words[0] == "task" || words[0] == "number") {
		words = words[1:]
	}
	_, err := devNumber(said)
	return err == nil && len(words) == 1
}

// task is the task a person means, by its number or its words.
func (d *devTools) task(ctx context.Context, said string) (appTicket, error) {
	number, err := devNumber(said)
	if err != nil {
		s, seen := d.sight(ctx)
		if seen != nil {
			return appTicket{}, seen
		}
		titles := []string{}
		for _, ticket := range s.tickets {
			titles = append(titles, ticket.Title)
		}
		i, err := toolFind("task", said, titles)
		if err != nil {
			return appTicket{}, err
		}
		number = s.tickets[i].Number
	}
	var ticket appTicket
	return ticket, d.ask(ctx, http.MethodGet, "ticket?number="+strconv.Itoa(number), nil, &ticket)
}

func (d *devTools) lookTask(ctx context.Context, said string) (string, error) {
	ticket, err := d.task(ctx, said)
	if err != nil {
		return "", err
	}
	lines := []string{fmt.Sprintf("Task #%d, %s, made %s: «%s»", ticket.Number, firstNonEmpty(ticket.State, "open"), toolAgo(ticket.Created), ticket.Title)}
	if text := strings.TrimSpace(ticket.Body); text != "" {
		lines = append(lines, "«"+clipRunes(text, 3500)+"»")
	}
	comments := ticket.Comments
	if len(comments) > 5 {
		lines = append(lines, fmt.Sprintf("It has %d notes. The last ones:", len(comments)))
		comments = comments[len(comments)-5:]
	}
	for _, comment := range comments {
		lines = append(lines, fmt.Sprintf("%s, %s: «%s»", firstNonEmpty(comment.Author, "Somebody"), toolAgo(comment.At), clipRunes(strings.TrimSpace(comment.Body), 500)))
	}
	return strings.Join(lines, "\n"), nil
}

func (d *devTools) lookWork(ctx context.Context, said string) (string, error) {
	s, err := d.sight(ctx)
	if err != nil {
		return "", err
	}
	space, name, err := s.space(said, d.here())
	if err != nil {
		return "", err
	}
	view, err := d.b.devWatchChat(space.ID)
	if err != nil {
		return "", err
	}
	lines := []string{s.line(slices.Index(s.names, name), d.here()), talkCoderText(view)}
	var past struct {
		Sessions []appDevSession `json:"sessions"`
	}
	if d.ask(ctx, http.MethodGet, "chat/sessions?workspace="+space.ID, nil, &past) == nil && len(past.Sessions) > 1 {
		titles := []string{}
		for _, session := range past.Sessions {
			if !session.Live && session.Title != "" {
				titles = append(titles, session.Title)
			}
		}
		if len(titles) > 0 {
			lines = append(lines, "Earlier conversations in it: "+toolNames(titles, 6)+".")
		}
	}
	return strings.Join(lines, "\n"), nil
}

func (d *devTools) lookChanges(ctx context.Context, in func(string, url.Values) (string, error), file string) (string, error) {
	route, err := in("git", nil)
	if err != nil {
		return "", err
	}
	var view appDevGitView
	if err := d.ask(ctx, http.MethodGet, route, nil, &view); err != nil {
		return "", err
	}
	if file != "" {
		for kind, list := range map[string][]appDevGitFile{"change": view.Changes, "staged": view.Staged} {
			paths := []string{}
			for _, one := range list {
				paths = append(paths, one.Path)
			}
			i, err := toolFind("changed file", file, paths)
			if err != nil {
				continue
			}
			if devSecretFile(paths[i]) {
				return "", errDevSecretFile
			}
			if list[i].Status == "?" {
				kind = "new"
			}
			if route, err = in("git/diff", url.Values{"kind": {kind}, "path": {paths[i]}}); err != nil {
				return "", err
			}
			var got struct{ Diff string }
			if err := d.ask(ctx, http.MethodGet, route, nil, &got); err != nil {
				return "", err
			}
			return paths[i] + ":\n" + clipRunes(got.Diff, 6000), nil
		}
		return "", fmt.Errorf("%s has no change that isn't committed", clipRunes(file, 80))
	}
	lines := []string{fmt.Sprintf("The branch %s has %s that dev hasn't.", view.Branch, toolCount(view.Ahead, "commit", "commits"))}
	for _, commit := range view.Commits {
		if commit.New {
			lines = append(lines, fmt.Sprintf("Commit %s, %s: «%s»", commit.Short, toolAgo(commit.At), clipRunes(commit.Subject, 160)))
		}
	}
	for _, file := range append(slices.Clone(view.Staged), view.Changes...) {
		lines = append(lines, fmt.Sprintf("Not committed: %s, %d lines more, %d less", file.Path, file.Added, file.Removed))
	}
	if len(view.Conflicts) > 0 {
		lines = append(lines, toolCount(len(view.Conflicts), "file has", "files have")+" a conflict.")
	}
	return toolLines(lines, 40), nil
}

func devChecksText(checks []appDevCheck, run *appDevCheckRun) string {
	names := []string{}
	for _, check := range checks {
		names = append(names, check.Name)
	}
	lines := []string{}
	if len(names) == 0 {
		lines = append(lines, "There are no checks to run here.")
	} else {
		lines = append(lines, "The checks: "+toolNames(names, 12)+".")
	}
	switch {
	case run == nil || run.Name == "":
		return strings.Join(append(lines, "None ran yet."), "\n")
	case run.Running:
		lines = append(lines, fmt.Sprintf("«%s» runs now%s.", run.Name, devSince(run.Started)))
	case run.Stopped:
		lines = append(lines, fmt.Sprintf("«%s» was stopped, %s.", run.Name, toolAgo(run.Finished)))
	case run.Exit == 0 && run.Error == "":
		lines = append(lines, fmt.Sprintf("«%s» passed, %s.", run.Name, toolAgo(run.Finished)))
	default:
		lines = append(lines, fmt.Sprintf("«%s» failed, %s. %s", run.Name, toolAgo(run.Finished), run.Error))
	}
	if out := strings.TrimSpace(terminalCodes.ReplaceAllString(run.Output, "")); out != "" {
		lines = append(lines, "The end of what it wrote:\n«"+toolEnd(out, 2500)+"»")
	}
	return strings.Join(lines, "\n")
}

func devLogText(view appDevLogView) string {
	if len(view.Lines) == 0 {
		return firstNonEmpty(view.Note, "The app wrote nothing.")
	}
	lines := []string{}
	for _, line := range view.Lines[max(0, len(view.Lines)-60):] {
		mark := ""
		if line.Error {
			mark = " (an error)"
		}
		lines = append(lines, line.At.Local().Format("15:04:05")+mark+" «"+clipRunes(strings.TrimSpace(line.Text), 300)+"»")
	}
	return "What " + view.Slot + " wrote last, the newest at the end:\n" + toolEnd(strings.Join(lines, "\n"), 7000)
}

// devSecretFile says a file is one that keys are kept in: no tool reads it.
func devSecretFile(file string) bool {
	name := strings.ToLower(path.Base(file))
	return strings.HasPrefix(name, ".env") || strings.HasPrefix(name, "id_") || name == ".netrc" || name == ".npmrc" || name == ".pgpass" ||
		strings.Contains(name, "secret") || strings.Contains(name, "credential") || slices.Contains([]string{".pem", ".key", ".p12", ".pfx", ".kdbx"}, path.Ext(name))
}

var errDevSecretFile = errors.New("keys may be in that file: nobody reads it but the person, on the page")

func (d *devTools) lookFile(ctx context.Context, work, file string, whole bool) (string, error) {
	root := "repo"
	if open := d.here(); work != "" || open != "" {
		s, err := d.sight(ctx)
		if err != nil {
			return "", err
		}
		space, _, err := s.space(work, open)
		if err != nil {
			return "", err
		}
		if space.Path != "" && space.Branch != "" {
			root = space.Branch
		}
	}
	at := url.Values{"root": {root}, "path": {strings.Trim(file, "/ ")}}
	if !whole {
		var entries []appDevFileEntry
		if err := d.ask(ctx, http.MethodGet, "files/list?"+at.Encode(), nil, &entries); err != nil {
			return "", err
		}
		names := []string{}
		for _, entry := range entries {
			if entry.Dir {
				entry.Name += "/"
			}
			names = append(names, entry.Name)
		}
		return toolLines(names, 150), nil
	}
	if file == "" {
		return "", errors.New("say which file")
	}
	if devSecretFile(file) {
		return "", errDevSecretFile
	}
	answer, err := ownCall(context.WithValue(ctx, devAsks{}, d.person), d.routes, http.MethodGet, appDevPagePrefix+"api/files/raw?"+at.Encode(), nil)
	if err != nil {
		return "", err
	}
	if data := answer.body.Bytes(); bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return "", errors.New("that file isn't text")
	}
	return clipRunes(answer.body.String(), 7000), nil
}

func (d *devTools) lookDecisions(ctx context.Context, name string) (string, error) {
	var decisions []appDecision
	if err := d.ask(ctx, http.MethodGet, "decisions", nil, &decisions); err != nil {
		return "", err
	}
	if len(decisions) == 0 {
		return "No decisions are written down.", nil
	}
	titles, lines := []string{}, []string{}
	for _, one := range decisions {
		titles = append(titles, one.Number+" "+one.Title)
		lines = append(lines, fmt.Sprintf("%s «%s» %s", one.Number, one.Title, clipRunes(one.Summary, 160)))
	}
	if name != "" {
		i, err := toolFind("decision", name, titles)
		if err != nil {
			return "", err
		}
		return clipRunes(decisions[i].Text, 6000), nil
	}
	return toolLines(lines, 30), nil
}

// ---------------------------------------------------------------------------
// the others

func (d *devTools) open(ctx context.Context, ask toolAsk) (string, error) {
	name := string(ask.Name)
	switch ask.What {
	case "work":
		id, name, err := d.workspace(ctx, name)
		if err != nil {
			return "", err
		}
		return d.page(ctx, "open", map[string]any{"what": "work", "id": id, "name": name})
	case "task":
		ticket, err := d.task(ctx, name)
		if err != nil {
			return "", err
		}
		return d.page(ctx, "open", map[string]any{"what": "task", "number": ticket.Number, "name": ticket.Title})
	case "file":
		return d.page(ctx, "open", map[string]any{"what": "file", "path": strings.TrimLeft(name, "/ ")})
	case "panel":
		i, err := toolFind("panel", name, devPanels)
		if err != nil {
			return "", err
		}
		return d.page(ctx, "open", map[string]any{"what": "panel", "name": devPanels[i]})
	}
	return "", fmt.Errorf("there is no %q to open", clipRunes(ask.What, 40))
}

// goTo has the page go to a workspace, after something started there.
func (d *devTools) goTo(ctx context.Context, workspace string) {
	d.changed()
	if d.door != nil {
		d.door.told()
	}
	if workspace != "" {
		d.page(ctx, "open", map[string]any{"what": "work", "id": workspace})
	}
}

func (d *devTools) start(ctx context.Context, ask toolAsk) (string, error) {
	text, name := strings.TrimSpace(ask.Text), string(ask.Name)
	switch ask.What {
	case "task":
		title := firstNonEmpty(name, qFirstLine(text, ""))
		if title == "" {
			return "", errors.New("say what the task is")
		}
		var made appTicket
		if err := d.ask(ctx, http.MethodPost, "ticket", map[string]any{"title": clipRunes(title, 120), "body": text}, &made); err != nil {
			return "", err
		}
		d.changed()
		return fmt.Sprintf("It is task #%d, «%s». Nobody works on it yet.", made.Number, made.Title), nil
	case "work":
		return d.startWork(ctx, ask, text, name)
	case "conversation":
		id, _, err := d.workspace(ctx, ask.Work)
		if err != nil {
			return "", err
		}
		var got struct{ Text string }
		if err := d.ask(ctx, http.MethodPost, "chat/new-session", map[string]any{"workspace": id}, &got); err != nil {
			return "", err
		}
		d.changed()
		return firstNonEmpty(got.Text, "A new conversation is open."), nil
	case "sketch":
		if text == "" {
			return "", errors.New("say what to draw")
		}
		var got struct{ Text string }
		if err := d.ask(ctx, http.MethodPost, "canvas/sketch", map[string]any{"text": d.by + text}, &got); err != nil {
			return "", err
		}
		d.changed()
		return firstNonEmpty(got.Text, "The agent draws it on the canvas."), nil
	case "check":
		id, _, err := d.workspace(ctx, ask.Work)
		if err != nil {
			return "", err
		}
		var got struct {
			Checks []appDevCheck `json:"checks"`
		}
		if err := d.ask(ctx, http.MethodGet, "checks?workspace="+id, nil, &got); err != nil {
			return "", err
		}
		names := []string{}
		for _, check := range got.Checks {
			names = append(names, check.Name)
		}
		i := 0
		if name != "" || len(names) != 1 {
			if i, err = toolFind("check", name, names); err != nil {
				return "", err
			}
		}
		if err := d.ask(ctx, http.MethodPost, "checks", map[string]any{"workspace": id, "action": "run", "name": names[i]}, nil); err != nil {
			return "", err
		}
		d.page(ctx, "open", map[string]any{"what": "panel", "name": "checks"})
		return "«" + names[i] + "» runs now. look at checks says how it went.", nil
	}
	return "", fmt.Errorf("there is no %q to start", clipRunes(ask.What, 40))
}

func (d *devTools) startWork(ctx context.Context, ask toolAsk, text, name string) (string, error) {
	var got struct {
		Text      string `json:"text"`
		Workspace string `json:"workspace"`
		Ticket    int    `json:"ticket"`
		Warning   string `json:"warning"`
	}
	// Where Start on the page would send it: into the open workspace, when
	// that takes any task, else into Work.
	into := ""
	if s, err := d.sight(ctx); err == nil && !ask.Apart {
		space, _, err := s.space(ask.Work, d.here())
		if err != nil && ask.Work != "" {
			return "", err
		}
		if ask.Work != "" || err == nil && space.Path != "" && space.Patch == "" && space.Branch != "canvas" && !strings.HasPrefix(space.Branch, "inspect") && devTaskOf(space) == 0 {
			into = space.ID
		}
	}
	number, err := 0, error(nil)
	if text == "" || devIsNumber(name) {
		ticket, err := d.task(ctx, name)
		if err != nil {
			return "", err
		}
		number = ticket.Number
		if text != "" { // what they said of it, for the coder
			if err := d.ask(ctx, http.MethodPost, "ticket/note", map[string]any{"number": number, "body": d.by + text}, nil); err != nil {
				return "", err
			}
		}
	}
	switch {
	case number > 0 && ask.Apart:
		err = d.ask(ctx, http.MethodPost, "start", map[string]any{"ticket": number, "agent": "claude"}, &got)
	case number > 0:
		err = d.ask(ctx, http.MethodPost, "send", map[string]any{"numbers": []int{number}, "workspace": into, "agent": "claude"}, &got)
	default:
		err = d.ask(ctx, http.MethodPost, "start-new", map[string]any{"text": d.by + text, "agent": "claude", "own": ask.Apart, "workspace": into}, &got)
	}
	if err != nil {
		return "", err
	}
	d.goTo(ctx, got.Workspace)
	said := firstNonEmpty(got.Text, "The coder starts on it.")
	if got.Ticket > 0 {
		said += fmt.Sprintf(" It is task #%d.", got.Ticket)
	}
	return strings.TrimSpace(said + " " + got.Warning), nil
}

func (d *devTools) tell(ctx context.Context, ask toolAsk) (string, error) {
	text := strings.TrimSpace(ask.Text)
	if text == "" {
		return "", errors.New("there was no text")
	}
	id, name, err := d.workspace(ctx, ask.Work)
	if err != nil {
		return "", err
	}
	if id == d.here() && d.door == nil { // the page sends it, with what the person points at
		return d.page(ctx, "tell", map[string]any{"text": text, "picture": ask.Picture})
	}
	view, err := d.b.devWatchChat(id)
	if err != nil {
		return "", err
	}
	route, said := "chat/send", "The coder of «"+name+"» has it."
	if view.Agent.Status == "working" || view.Agent.Status == "blocked" {
		route, said = "chat/queue", "The coder of «"+name+"» is at work. It gets this when its turn ends."
	}
	defer d.changed()
	if d.door != nil {
		defer d.door.told()
	}
	message := map[string]any{"workspace": id, "text": d.by + text, "shown": d.by + text}
	if picture := doorPictureOf(ctx); picture != nil {
		message["files"] = []map[string]string{{"name": picture.Name, "data": base64.StdEncoding.EncodeToString(picture.Data)}}
		said += " The picture is with it."
	}
	return said, d.ask(ctx, http.MethodPost, route, message, nil)
}

func (d *devTools) news(ctx context.Context, ask toolAsk) (string, error) {
	id, _, err := d.workspace(ctx, ask.Work)
	if d.door != nil {
		return d.doorNews(ctx, id, err, ask.Wait)
	}
	if err != nil {
		return "", err
	}
	view, err := d.b.devWatchChat(id)
	if err != nil {
		return "", err
	}
	return talkCoderText(view), nil
}

func (d *devTools) answer(ctx context.Context, ask toolAsk) (string, error) {
	if ask.Option < 1 {
		return "", errors.New("give the number of the choice")
	}
	id, _, err := d.workspace(ctx, ask.Work)
	if err != nil {
		return "", err
	}
	view, err := d.b.devWatchChat(id)
	switch {
	case err != nil:
		return "", err
	case view.Ask == nil:
		return "", errors.New("the coder asks nothing now")
	case view.Ask.Multi:
		return "", errors.New("this question takes several choices: the person ticks them on the page")
	case ask.Option > len(view.Ask.Options):
		return "", fmt.Errorf("there are %d choices", len(view.Ask.Options))
	}
	return d.b.devWatchAnswer(id, appDevWatchRequest{User: d.person.User, Name: d.person.Name, Answer: ask.Option, Label: view.Ask.Options[ask.Option-1].Label})
}

func (d *devTools) halt(ctx context.Context, ask toolAsk) (string, error) {
	id, _, err := d.workspace(ctx, ask.Work)
	if err != nil {
		return "", err
	}
	agent, _, err := devChatAgent(d.b.team, id)
	if err != nil {
		return "", err
	}
	if !agent.Running || agent.Status != "working" {
		return "", errors.New("the coder doesn't work now")
	}
	return "Stopped.", d.ask(ctx, http.MethodPost, "chat/keys", map[string]any{"workspace": id, "keys": []string{"esc"}}, nil)
}

func (d *devTools) change(ctx context.Context, ask toolAsk) (string, error) {
	to := string(ask.To)
	if to == "" {
		return "", errors.New("say what it becomes")
	}
	switch ask.What {
	case "model":
		return d.changeModel(ctx, ask.Work, to)
	case "preview":
		if slices.Contains([]string{"dev", "everything", "all"}, strings.ToLower(to)) {
			return "The preview shows dev again, with what everyone added.", d.ask(ctx, http.MethodPost, "preview-dev", map[string]any{}, nil)
		}
		id, name, err := d.workspace(ctx, to)
		if err != nil {
			return "", err
		}
		defer d.changed()
		return "The preview shows the work of «" + name + "» now. Nothing else changed.", d.ask(ctx, http.MethodPost, "ship", map[string]any{"workspace": id, "preview": true}, nil)
	}
	ticket, err := d.task(ctx, string(ask.Name))
	if err != nil {
		return "", err
	}
	defer d.changed()
	switch ask.What {
	case "task_title":
		return fmt.Sprintf("Task #%d is called «%s» now.", ticket.Number, to), d.ask(ctx, http.MethodPost, "ticket/edit", map[string]any{"number": ticket.Number, "title": to, "body": ticket.Body}, nil)
	case "task_text":
		return fmt.Sprintf("Task #%d has the new text.", ticket.Number), d.ask(ctx, http.MethodPost, "ticket/edit", map[string]any{"number": ticket.Number, "title": ticket.Title, "body": to}, nil)
	case "task_note":
		return fmt.Sprintf("Task #%d has the note.", ticket.Number), d.ask(ctx, http.MethodPost, "ticket/note", map[string]any{"number": ticket.Number, "body": d.by + to}, nil)
	case "task_state":
		shut := !slices.Contains(toolWords(to), "open") && !slices.Contains(toolWords(to), "reopen")
		return fmt.Sprintf("Task #%d is %s now.", ticket.Number, map[bool]string{true: "closed", false: "open"}[shut]), d.ask(ctx, http.MethodPost, "ticket/state", map[string]any{"number": ticket.Number, "close": shut}, nil)
	}
	return "", fmt.Errorf("there is no %q to change", clipRunes(ask.What, 40))
}

func (d *devTools) changeModel(ctx context.Context, work, to string) (string, error) {
	id, _, err := d.workspace(ctx, work)
	if err != nil {
		return "", err
	}
	var view appDevChatView
	if err := d.ask(ctx, http.MethodGet, "chat?workspace="+id, nil, &view); err != nil {
		return "", err
	}
	if view.Pick == nil || !view.Choose {
		return "", errors.New("the coder's model can't be changed here now")
	}
	model, effort := view.Pick.Model, view.Pick.Effort
	words, names := toolWords(to), []string{}
	for _, m := range view.Pick.Models {
		names = append(names, firstNonEmpty(m.Label, m.ID))
	}
	// "Opus, high" is both, and "high" alone the effort.
	rest := slices.DeleteFunc(slices.Clone(words), func(word string) bool {
		if slices.Contains(view.Pick.Efforts, word) {
			effort = word
			return true
		}
		return word == "effort"
	})
	name := view.Pick.Label
	if len(rest) > 0 {
		i, err := toolFind("model", strings.Join(rest, " "), names)
		if err != nil {
			return "", err
		}
		model, name = view.Pick.Models[i].ID, names[i]
	}
	if err := d.ask(ctx, http.MethodPost, "chat/model", map[string]any{"workspace": id, "model": model, "effort": effort}, nil); err != nil {
		return "", err
	}
	d.changed()
	if effort != "" {
		name += ", with " + effort + " effort"
	}
	return "The coder answers with " + name + " now.", nil
}

// askFor puts the page's own button before the person. What it does, and
// whether they may, is the page's and its routes' as ever.
func (d *devTools) askFor(ctx context.Context, ask toolAsk) (string, error) {
	name := string(ask.Name)
	wish := map[string]any{"what": ask.What}
	s, err := d.sight(ctx)
	if err != nil {
		return "", err
	}
	owners := map[string]bool{"roll_back": true, "allow_site": true, "sign_in": true, "user_level": true}
	if owners[ask.What] && s.Level != appLevelOwner {
		return "", errors.New("only the app's owners do that, and the person isn't one")
	}
	switch ask.What {
	case "publish":
		if len(s.Changes) == 0 {
			return "", errors.New("the preview has nothing new to publish")
		}
	case "add", "finish", "discard":
		space, name, err := s.space(firstNonEmpty(ask.Work, name), d.here())
		if err != nil {
			return "", err
		}
		if ask.What == "add" && space.Ahead == 0 && !space.Out {
			return "", fmt.Errorf("«%s» has nothing for the preview: no commit in it is new", name)
		}
		wish["id"], wish["name"] = space.ID, name
	case "roll_back":
		version, err := devNumber(name)
		if err != nil || !slices.ContainsFunc(s.Releases, func(release appDevRelease) bool { return release.Version == version && version != s.Status.Production }) {
			return "", errors.New("say which earlier version, by its number")
		}
		wish["number"] = version
	case "allow_site":
		hosts := []string{}
		for _, want := range s.Access.Asks {
			hosts = append(hosts, want.Host)
		}
		i := 0
		if name != "" || len(hosts) != 1 {
			if i, err = toolFind("site asked for", name, hosts); err != nil {
				return "", err
			}
		}
		wish["name"] = hosts[i]
	case "sign_in", "user_level":
		if wish, err = d.devWhoWish(ctx, ask); err != nil {
			return "", err
		}
		wish["what"] = ask.What
	default:
		return "", fmt.Errorf("there is no %q to ask for", clipRunes(ask.What, 40))
	}
	return d.page(ctx, "ask_for", wish)
}
