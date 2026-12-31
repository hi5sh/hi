package cli

// The chat's tools (page_tools.go), with the dev page's names: look, open,
// start, tell, news, answer, stop, change, and ask_for. They reach every
// chat, project, job and app of the person, not only what is open on the
// screen.
//
// What only the org's own models have read stays in the org: of that, a tool
// brings names, and no words.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// chatAsks is, in a request's context, whom hi asks its own chat's routes
// for: a person's ID.
type chatAsks struct{}

// chatOwnWay is an http.Client's way to the chat's own routes, in this
// process, for one person.
type chatOwnWay struct {
	routes http.Handler
	person string
}

func (o chatOwnWay) RoundTrip(r *http.Request) (*http.Response, error) {
	answer := &ownAnswer{header: http.Header{}}
	if r.Body == nil {
		r.Body = http.NoBody
	}
	o.routes.ServeHTTP(answer, r.WithContext(context.WithValue(r.Context(), chatAsks{}, o.person)))
	return &http.Response{StatusCode: answer.status, Header: answer.header, Body: io.NopCloser(&answer.body), Request: r}, nil
}

// chatTools are the tools of one person, in the chat.
type chatTools struct {
	client *chatClient
	// here is the chat that is open on the person's page, "" for a new one,
	// and page has that page do something.
	here func() string
	page pageActs
	// changed has the page look again.
	changed func()
	// zone is the person's time zone.
	zone  string
	clean func(string) string
	// door is another program with a key, in place of a voice on the page
	// (door_chat.go). It has the server, for the person.
	door   *doorUse
	s      *chatServer
	person string
}

// chats are the chats these tools reach: all of the person's, or the one that
// a key is for.
func (c *chatTools) chats(ctx context.Context) ([]chatListed, error) {
	list, err := c.client.chats(ctx)
	if c.door != nil && c.door.key.Of != "" {
		list = slices.DeleteFunc(list, func(chat chatListed) bool { return chat.ID != c.door.key.Of })
	}
	return list, err
}

func newChatTools(s *chatServer, person string) *chatTools {
	return &chatTools{
		client: &chatClient{url: "http://127.0.0.1", http: &http.Client{Transport: chatOwnWay{s.mux, person}}},
		clean: func(text string) string {
			config, _ := loadChatConfig()
			return chatCleaned(config, text)
		},
	}
}

func (c *chatTools) tools() []pageTool {
	chat := chatText("Which chat, by its name. Leave it out for the one that is open.")
	say := func(voice, program string) string { // the two differ in who shows things, and who waits
		if c.door != nil {
			return program
		}
		return voice
	}
	tell := map[string]any{
		"text": chatText("The whole request, in the person's language, as they would have typed it, with what you see that makes it clear"),
		"to":   toolChoice("chat, unless the person wants something changed in the app beside the chat: then coder, who changes it", "chat", "coder"),
		"name": chat,
	}
	news := pageTool{Name: "news", About: "How the open chat stands now: whether it is answering, its last answer, and what the app beside it does." + say("", " Also what came of what you asked the person for."), Args: chatObject([]string{}, map[string]any{})}
	stop := pageTool{Name: "stop", About: "Stop the answer that is being written, or the coder of the app beside the chat. Only when the person asks for it.",
		Args: chatObject([]string{}, map[string]any{"what": toolChoice("What to stop", "answer", "coder")})}
	if c.door == nil { // the page itself does those two
		tell["picture"] = map[string]any{"type": "boolean", "description": "true to send a picture of the shared screen along, as it is now: when the words alone don't show what is meant"}
	} else {
		news.Args = chatObject([]string{}, map[string]any{"wait": toolWaits})
		news.Do, stop.Do = toolDo(c.news), toolDo(c.halt)
	}
	return toolClean(toolReady([]pageTool{
		{Name: "look", About: say("Find out what there is, to tell the person or to know it yourself. The screen stays as it is: when the person wants to see something, use open.", "Find out what there is."),
			Whats: []toolWhat{
				{"overview", "everything in short, begin there when you don't know where to look"}, {"chats", "the newest chats, or those with the words in name"}, {"chat", "what was said in one chat"},
				{"projects", "all of them, or one by its name"}, {"jobs", "all of them, or one by its name"}, {"apps", "all of them, or one by its name"}, {"models", "all of them, or one by its name"}, {"cost", "what this month cost"},
			},
			Args: chatObject([]string{"what"}, map[string]any{
				"name": chatText("Which one, by its name, or the words to search the chats for"),
			}), Do: toolDo(c.look)},
		{Name: "open", About: say("Show something on the person's screen, when they say show, open or go to.", "Take up a chat. From then on tell, news, stop and change are about it, until you open another. Nothing moves on the person's screen."),
			Whats: []toolWhat{{"chat", "one by its name, or by what it is about"}, {"new_chat", "a new, empty chat"}, {"project", "one by its name"}, {"app", "one by its name"}, {"jobs", "the list of jobs"}, {"apps", "the list of apps"}, {"settings", "the settings"}},
			Args: chatObject([]string{"what"}, map[string]any{
				"name": chatText("Which one, by its name"),
			}), Do: toolDo(c.open)},
		{Name: "start", About: "Start something new.",
			Whats: []toolWhat{
				{"chat", "a new chat, with its first message"}, {"app", "have an app built: a new chat, where the model asks what it needs, and the page asks the person whether to build it"},
				{"job", "something a model does by itself, now or at set times, also when the page is closed"},
			},
			Args: chatObject([]string{"what", "text"}, map[string]any{
				"text":    chatText("The whole request, in the person's language. For a job only what it does each time, without when"),
				"name":    chatText("A short name for a job"),
				"project": chatText("The project for a new chat, by its name"),
				"every":   toolChoice("When a job runs", "now", "once", "hour", "day", "weekday", "week", "month"),
				"at":      chatText("A job's time, as 08:30"),
				"on":      chatText("The day of a job that runs once, as 2027-01-31"),
				"day":     map[string]any{"type": "integer", "description": "A weekly job's day, from 0 for Sunday to 6 for Saturday; a monthly job's, from 1 to 28"},
			}), Do: toolDo(c.start)},
		{Name: "tell", About: "Pass the person's request or answer on to the chat. It returns at once. " + say("hi tells you later what came of it.", "news says later what came of it."),
			Args: chatObject([]string{"text"}, tell), Do: toolDo(c.tell), Picture: c.door != nil},
		news,
		{Name: "answer", About: "Answer the question that an app's coder waits with. Only with the person's own answer.",
			Args: chatObject([]string{}, map[string]any{
				"option": map[string]any{"type": "integer", "description": "The number of the choice, from 1"},
				"text":   chatText("The answer in words, when it is none of the choices"),
				"name":   chatText("Which app, by its name, when more than one asks"),
			}), Do: toolDo(c.answer)},
		stop,
		{Name: "change", About: "Change something that is there.",
			Whats: []toolWhat{
				{"model", "the open chat's model"}, {"web", "whether its model may search the web, on or off"}, {"title", "a chat's name"}, {"project", "the project a chat is in, or none"},
				{"job", "a job is paused, goes on, runs now, or stops what it does"},
			},
			Args: chatObject([]string{"what", "to"}, map[string]any{
				"name": chatText("Which chat or job, by its name. Leave it out for the open chat"),
				"to":   chatText("What it becomes: a model's name, on or off, the new name, a project's name or none, or for a job pause, resume, run or stop"),
			}), Do: toolDo(c.change)},
		{Name: "ask_for", About: say("Have hi's page ask the person, for what can't be undone or what others see. It isn't done until they press the button there, or tell you to.", toolAsksFor),
			Whats: []toolWhat{
				{"delete_chat", "delete a chat"}, {"delete_job", "delete a job"}, {"delete_app", "delete an app"}, {"share_app", "a link to an app, for others"},
				{"promote_app", "make a real hi app of it"}, {"allow_site", "let an app reach a site it asks for"},
			},
			Args: chatObject([]string{"what"}, map[string]any{
				"name": chatText("Which one, by its name. Leave it out for the open chat, or the app beside it"),
			}), Do: toolDo(c.askFor)},
	}, c.may()), c.clean)
}

func (c *chatTools) get(ctx context.Context, path string, into any) error {
	return c.client.call(ctx, http.MethodGet, path, nil, into)
}

// ---------------------------------------------------------------------------
// what there is

type chatProjectItem struct {
	ID           string `json:"-"`
	Name         string `json:"name"`
	Instructions string `json:"instructions"`
	Files        []struct {
		Name string `json:"name"`
	} `json:"files"`
}

func (c *chatTools) projects(ctx context.Context) ([]chatProjectItem, error) {
	var items []chatItem
	if err := c.get(ctx, "/api/items/project", &items); err != nil {
		return nil, err
	}
	list := []chatProjectItem{}
	for _, item := range items {
		one := chatProjectItem{ID: item.ID}
		if json.Unmarshal(item.Value, &one) == nil {
			list = append(list, one)
		}
	}
	return list, nil
}

func (c *chatTools) jobs(ctx context.Context) ([]chatJob, error) {
	var got struct{ Jobs []chatJob }
	return got.Jobs, c.get(ctx, "/api/jobs", &got)
}

func (c *chatTools) apps(ctx context.Context) ([]chatAppView, error) {
	var got struct{ Apps []chatAppView }
	err := c.get(ctx, "/api/apps", &got)
	if c.door != nil && c.door.key.Of != "" {
		got.Apps = slices.DeleteFunc(got.Apps, func(app chatAppView) bool { return app.Chat != c.door.key.Of })
	}
	return got.Apps, err
}

func (c *chatTools) models(ctx context.Context) (list []chatModel, first string, err error) {
	var got struct {
		Models  []chatModel
		Default string
	}
	err = c.get(ctx, "/api/models", &got)
	return got.Models, got.Default, err
}

// called gives the one of a list that a person means, by its name.
func called[T any](kind, said string, list []T, name func(T) string) (T, error) {
	names := []string{}
	for _, one := range list {
		names = append(names, name(one))
	}
	i, err := toolFind(kind, said, names)
	if err != nil {
		var none T
		return none, err
	}
	return list[i], nil
}

// chatTitle is a chat's name. Until it has one, the page shows its first
// words, and those stay in the org when its own model reads them.
func chatTitle(chat chatListed) string {
	if chat.Untitled && chatOwnModel(chat.Model) {
		return "without a name yet, with the org's own model"
	}
	return firstNonEmpty(chat.Title, "without a name")
}

// chat is the chat a person means, or the open one.
func (c *chatTools) chat(ctx context.Context, said string) (chatListed, error) {
	list, err := c.chats(ctx)
	if err != nil {
		return chatListed{}, err
	}
	if said == "" {
		open := c.here()
		for _, chat := range list {
			if chat.ID == open {
				return chat, nil
			}
		}
		return chatListed{}, errors.New("no chat that is kept is open: say which one")
	}
	chat, err := called("chat", said, list, chatTitle)
	var none toolNoneCalled
	if !errors.As(err, &none) {
		return chat, err
	}
	// Or they said what it is about.
	switch found, _ := c.search(ctx, list, said); len(found) {
	case 0:
		return chat, err
	case 1:
		return found[0], nil
	default:
		names := []string{}
		for _, one := range found {
			names = append(names, chatTitle(one))
		}
		return chat, fmt.Errorf("no chat is called %q, but these speak of it: %s. Ask the person which one", clipRunes(said, 80), toolNames(names, 8))
	}
}

func chatOwnModel(model string) bool { return strings.HasPrefix(model, chatViaOwn+":") }

// chatToldOutside are the messages of a chat that another company's model has
// read already. The rest is the org's own.
func chatToldOutside(doc chatDocument, model string) (told []*chatMessage, kept int) {
	branch := doc.branch()
	last, own := 0, chatOwnModel(model)
	for i, message := range branch {
		if message.Role == "assistant" && !chatOwnModel(message.Model) {
			last, own = i+1, chatOwnModel(model)
		} else if message.Role == "assistant" {
			own = true
		}
	}
	if !own {
		last = len(branch)
	}
	return branch[:last], len(branch) - last
}

const chatKeptWords = "The org's own model answers there, and what was said stays in the org: the person reads it on the page."

// ---------------------------------------------------------------------------
// look

func (c *chatTools) look(ctx context.Context, ask toolAsk) (string, error) {
	name := string(ask.Name)
	if c.door != nil {
		c.settle(ctx) // no page may be open that keeps what came
	}
	switch ask.What {
	case "overview", "":
		return c.overview(ctx)
	case "chats":
		return c.lookChats(ctx, name)
	case "chat":
		chat, err := c.chat(ctx, name)
		if err != nil {
			return "", err
		}
		return c.lookChat(ctx, chat)
	case "projects":
		return c.lookProjects(ctx, name)
	case "jobs":
		return c.lookJobs(ctx, name)
	case "apps":
		return c.lookApps(ctx, name)
	case "models":
		list, _, err := c.models(ctx)
		if err != nil {
			return "", err
		}
		if name != "" {
			model, err := called("model", name, list, func(m chatModel) string { return m.Name })
			if err != nil {
				return "", err
			}
			list = []chatModel{model}
		}
		lines := []string{}
		for _, model := range list {
			line := fmt.Sprintf("«%s», from %s", model.Name, model.To)
			if model.About > 0 {
				line += ", about " + formatDollars(model.About) + " a question"
			}
			if model.Down != "" {
				line += ", not there now: " + model.Down
			}
			lines = append(lines, line)
		}
		return toolLines(lines, 40), nil
	case "cost":
		return c.lookCost(ctx)
	}
	return "", fmt.Errorf("there is no %q to look at", clipRunes(ask.What, 40))
}

func (c *chatTools) lookCost(ctx context.Context) (string, error) {
	var use chatMyUse
	if err := c.get(ctx, "/api/use", &use); err != nil {
		return "", err
	}
	text := fmt.Sprintf("This month cost %s, for %s.", formatDollars(use.USD), toolCount(use.Calls, "call", "calls"))
	if use.Stop > 0 {
		text += " The month's limit is " + formatDollars(use.Stop) + "."
	}
	return strings.TrimSpace(text + " " + use.Over), nil
}

func (c *chatTools) overview(ctx context.Context) (string, error) {
	chats, err := c.chats(ctx)
	if err != nil {
		return "", err
	}
	where := " on the screen"
	if c.door != nil {
		where = " at your side"
	}
	open := "A new chat is open" + where + "."
	if at := slices.IndexFunc(chats, func(chat chatListed) bool { return chat.ID == c.here() }); at >= 0 {
		open = "The chat «" + chatTitle(chats[at]) + "» is open" + where + "."
	}
	parts := []string{open}
	for _, part := range []func() (string, error){
		func() (string, error) { return c.lookChats(ctx, "") },
		func() (string, error) { return c.lookProjects(ctx, "") },
		func() (string, error) { return c.lookJobs(ctx, "") },
		func() (string, error) { return c.lookApps(ctx, "") },
		func() (string, error) { return c.lookCost(ctx) },
	} {
		if text, err := part(); err == nil && text != "" {
			parts = append(parts, clipRunes(text, 1500))
		}
	}
	return strings.Join(parts, "\n"), nil
}

// answering are the chats whose answer is being written.
func (c *chatTools) answering(ctx context.Context) map[string]bool {
	var runs []struct {
		Chat string
		Done bool
	}
	c.get(ctx, "/api/runs", &runs)
	now := map[string]bool{}
	for _, run := range runs {
		if !run.Done {
			now[run.Chat] = true
		}
	}
	return now
}

func (c *chatTools) lookChats(ctx context.Context, words string) (string, error) {
	list, err := c.chats(ctx)
	if err != nil {
		return "", err
	}
	around := map[string]string{}
	if words != "" {
		if list, around = c.search(ctx, list, words); len(list) == 0 {
			return "No chat has those words.", nil
		}
	}
	if len(list) == 0 {
		return "There are no chats yet.", nil
	}
	projects := map[string]string{}
	if all, err := c.projects(ctx); err == nil {
		for _, project := range all {
			projects[project.ID] = project.Name
		}
	}
	answers, lines := c.answering(ctx), []string{}
	for _, chat := range list {
		line := "«" + chatTitle(chat) + "», " + toolAgo(chat.Changed)
		if chat.ID == c.here() {
			line += ", the open one"
		}
		if name := projects[chat.Project]; name != "" {
			line += ", in the project «" + name + "»"
		}
		switch {
		case answers[chat.ID]:
			line += ", its model is answering"
		case chat.Unread:
			line += ", with an answer that nobody opened yet"
		}
		if text := around[chat.ID]; text != "" {
			line += ": «" + text + "»"
		}
		lines = append(lines, line)
	}
	return "Chats, the newest first:\n" + toolLines(lines, 20), nil
}

// chatSearchMost is how many chats a search reads: the newest.
const chatSearchMost = 400

// search finds the chats with all the words in their name or in what was
// said, and where.
func (c *chatTools) search(ctx context.Context, list []chatListed, said string) (found []chatListed, around map[string]string) {
	words := toolWords(said)
	around = map[string]string{}
	has := func(text string) bool {
		text = strings.ToLower(text)
		return len(words) > 0 && !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(text, word) })
	}
	for i, chat := range list {
		if has(chatTitle(chat)) {
			found = append(found, chat)
			continue
		}
		var doc chatDocument
		if i >= chatSearchMost || ctx.Err() != nil {
			continue
		}
		if _, err := c.client.load(ctx, "chat", chat.ID, &doc); err != nil {
			continue
		}
		told, _ := chatToldOutside(doc, chat.Model)
		for _, message := range told {
			if text := message.text(); has(text) {
				found = append(found, chat)
				around[chat.ID] = toolAround(text, words[0], 160)
				break
			}
		}
	}
	return found, around
}

// toolAround is the piece of a text that a word is in.
func toolAround(text, word string, most int) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	at := strings.Index(strings.ToLower(string(runes)), word)
	if at < 0 {
		at = 0
	}
	from := max(0, len([]rune(string(runes)[:min(at, len(string(runes)))]))-most/3)
	return string(runes[from:min(len(runes), from+most)])
}

func (c *chatTools) lookChat(ctx context.Context, chat chatListed) (string, error) {
	var doc chatDocument
	if _, err := c.client.load(ctx, "chat", chat.ID, &doc); err != nil {
		return "", err
	}
	told, kept := chatToldOutside(doc, chat.Model)
	lines := []string{"The chat «" + chatTitle(chat) + "», last changed " + toolAgo(chat.Changed) + "."}
	if c.answering(ctx)[chat.ID] {
		lines = append(lines, "Its model is answering now.")
	}
	if len(told) > 8 {
		lines = append(lines, fmt.Sprintf("It has %d messages. The last ones:", len(told)))
		told = told[len(told)-8:]
	}
	for i, message := range told {
		who, most := "The person", 700
		if message.Role == "assistant" {
			who = "The answer"
		}
		if i >= len(told)-2 {
			most = 2500
		}
		text := strings.TrimSpace(message.text())
		if text == "" {
			text = "(no words)"
		}
		lines = append(lines, who+": «"+clipRunes(text, most)+"»")
	}
	if kept > 0 {
		lines = append(lines, chatKeptWords)
	}
	return strings.Join(lines, "\n"), nil
}

func (c *chatTools) lookProjects(ctx context.Context, name string) (string, error) {
	list, err := c.projects(ctx)
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		return "There are no projects.", nil
	}
	chats, err := c.chats(ctx)
	if err != nil {
		return "", err
	}
	in := func(project string) (titles []string) {
		for _, chat := range chats {
			if chat.Project == project {
				titles = append(titles, chatTitle(chat))
			}
		}
		return titles
	}
	if name != "" {
		project, err := called("project", name, list, func(p chatProjectItem) string { return p.Name })
		if err != nil {
			return "", err
		}
		files := []string{}
		for _, file := range project.Files {
			files = append(files, file.Name)
		}
		text := "The project «" + project.Name + "»."
		if titles := in(project.ID); len(titles) > 0 {
			text += " Its chats: " + toolNames(titles, 20) + "."
		}
		if len(files) > 0 {
			text += " Its files: " + toolNames(files, 20) + "."
		}
		return text, nil
	}
	lines := []string{}
	for _, project := range list {
		lines = append(lines, fmt.Sprintf("«%s», %s, %s", project.Name, toolCount(len(in(project.ID)), "chat", "chats"), toolCount(len(project.Files), "file", "files")))
	}
	return "Projects:\n" + toolLines(lines, 20), nil
}

var chatJobStates = map[string]string{"running": "works now", "waiting": "waits for its model", "done": "was done", "failed": "didn't work", "stopped": "was stopped", "over": "stopped at its limit"}

func (w chatWhen) words() string {
	switch w.Every {
	case "now":
		return "once"
	case "once":
		return "once, on " + w.On + " at " + w.At
	case "hour":
		return "every hour, " + strings.TrimPrefix(w.At, "00:") + " past"
	case "weekday":
		return "every working day at " + w.At
	case "week":
		return "every " + time.Weekday(w.Day).String() + " at " + w.At
	case "month":
		return fmt.Sprintf("day %d of every month at %s", w.Day, w.At)
	}
	return "every day at " + w.At
}

func (c *chatTools) lookJobs(ctx context.Context, name string) (string, error) {
	list, err := c.jobs(ctx)
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		return "There are no jobs.", nil
	}
	long := name != ""
	if long {
		job, err := called("job", name, list, func(j chatJob) string { return j.Name })
		if err != nil {
			return "", err
		}
		list = []chatJob{job}
	}
	lines := []string{}
	for _, job := range list {
		line := "«" + job.Name + "», " + job.When.words()
		if job.Paused {
			line += ", paused " + job.Why
		} else if !job.Next.IsZero() && job.When.Every != "now" {
			line += ", next on " + job.Next.In(job.where()).Format("2 January at 15:04")
		}
		if n := len(job.Runs); n > 0 {
			last := job.Runs[n-1]
			line += fmt.Sprintf(". The last one %s, %s", firstNonEmpty(chatJobStates[last.State], last.State), toolAgo(last.At))
		}
		if long && !chatOwnModel(job.Model) {
			line += ". What it does: «" + clipRunes(job.Task, 2000) + "»"
		} else if long {
			line += ". " + chatKeptWords
		}
		lines = append(lines, line)
	}
	return "Jobs:\n" + toolLines(lines, 20), nil
}

func (c *chatTools) lookApps(ctx context.Context, name string) (string, error) {
	list, err := c.apps(ctx)
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		return "There are no apps.", nil
	}
	if name != "" {
		app, err := called("app", name, list, func(a chatAppView) string { return a.Name })
		if err != nil {
			return "", err
		}
		if err := c.get(ctx, "/api/apps/"+app.ID, &app); err != nil {
			return "", err
		}
		return chatAppLine(app, true), nil
	}
	lines := []string{}
	for _, app := range list {
		lines = append(lines, chatAppLine(app, false))
	}
	return "Apps:\n" + toolLines(lines, 20), nil
}

func chatAppLine(app chatAppView, long bool) string {
	line := "«" + app.Name + "»"
	if app.About != "" {
		line += ", " + clipRunes(app.About, 200)
	}
	if app.Now > 0 {
		line += fmt.Sprintf(", version %d", app.Now)
	} else {
		line += ", not built yet"
	}
	if build := app.Build; build != nil {
		switch {
		case build.State == "asks":
			line += ". Its coder asks: «" + clipRunes(build.Question, 600) + "»"
			for i, choice := range build.Choices {
				line += fmt.Sprintf(" %d. «%s»", i+1, clipRunes(choice, 200))
			}
		case app.Going:
			line += ". Its coder works on it" + devSince(build.Began)
		case build.Why != "":
			line += ". The last change didn't work: " + clipRunes(build.Why, 300)
		}
		if long && build.Text != "" {
			line += ". What the coder said last: «" + clipRunes(build.Text, 1800) + "»"
		}
	}
	for _, want := range app.Wants {
		line += ". It asks to reach the site " + want.Site
	}
	if app.Share != nil {
		line += ". Others have a link to it"
	}
	if app.Promote != nil {
		line += ". Promote: " + app.Promote.State
	}
	return line + "."
}

// ---------------------------------------------------------------------------
// the others

func (c *chatTools) open(ctx context.Context, ask toolAsk) (string, error) {
	name, show := string(ask.Name), map[string]any{"what": ask.What}
	switch ask.What {
	case "chat":
		chat, err := c.chat(ctx, name)
		if err != nil {
			return "", err
		}
		show["id"], show["name"] = chat.ID, chatTitle(chat)
	case "project":
		list, err := c.projects(ctx)
		if err != nil {
			return "", err
		}
		project, err := called("project", name, list, func(p chatProjectItem) string { return p.Name })
		if err != nil {
			return "", err
		}
		show["id"], show["name"] = project.ID, project.Name
	case "app":
		app, err := c.app(ctx, name)
		if err != nil {
			return "", err
		}
		show["id"], show["name"], show["chat"] = app.ID, app.Name, app.Chat
	case "new_chat", "jobs", "apps", "settings":
	default:
		return "", fmt.Errorf("there is no %q to open", clipRunes(ask.What, 40))
	}
	return c.page(ctx, "open", show)
}

// app is the app a person means, or the one of the open chat.
func (c *chatTools) app(ctx context.Context, said string) (chatAppView, error) {
	list, err := c.apps(ctx)
	if err != nil {
		return chatAppView{}, err
	}
	if said == "" {
		if mine := slices.DeleteFunc(slices.Clone(list), func(app chatAppView) bool { return app.Chat != c.here() || app.Chat == "" }); len(mine) == 1 {
			return mine[0], nil
		}
	}
	return called("app", said, list, func(a chatAppView) string { return a.Name })
}

func (c *chatTools) start(ctx context.Context, ask toolAsk) (string, error) {
	text := strings.TrimSpace(ask.Text)
	if text == "" {
		return "", errors.New("there was no text")
	}
	switch ask.What {
	case "chat", "app":
		first := map[string]any{"text": text}
		if ask.Project != "" {
			list, err := c.projects(ctx)
			if err != nil {
				return "", err
			}
			project, err := called("project", ask.Project, list, func(p chatProjectItem) string { return p.Name })
			if err != nil {
				return "", err
			}
			first["project"] = project.ID
		}
		return c.page(ctx, "start", first)
	case "job":
		return c.startJob(ctx, ask, text)
	}
	return "", fmt.Errorf("there is no %q to start", clipRunes(ask.What, 40))
}

// startJob makes a job as the page's own form does, with the model the
// person uses.
func (c *chatTools) startJob(ctx context.Context, ask toolAsk, text string) (string, error) {
	var settings struct{ About, Model string }
	c.client.load(ctx, "settings", "settings", &settings)
	list, first, err := c.models(ctx)
	if err != nil {
		return "", err
	}
	model := settings.Model
	if !slices.ContainsFunc(list, func(m chatModel) bool { return m.ID == model }) {
		if chatOwnModel(model) {
			return "", errors.New("the person's model isn't there now, and another would take the task out of the org: they make the job on the page")
		}
		model = first
	}
	when := chatWhen{Every: firstNonEmpty(ask.Every, "now"), At: firstNonEmpty(ask.At, "08:00"), On: ask.On, Day: ask.Day}
	if when.Every == "month" && when.Day == 0 {
		when.Day = 1
	}
	job := map[string]any{"name": firstNonEmpty(string(ask.Name), clipRunes(qFirstLine(text, ""), 60)), "task": text, "about": settings.About, "model": model, "most": chatJobMost,
		"tools": []string{chatToolWeb}, "when": when, "zone": c.zone}
	if chatOwnModel(model) {
		job["tools"] = []string{} // the words of a search leave the org
	}
	if err := c.client.call(ctx, http.MethodPost, "/api/jobs", job, nil); err != nil {
		if found := (chatAnswerError{}); errors.As(err, &found) && found.status == http.StatusUnprocessableEntity {
			return "", errors.New(found.Error() + ". The org asks the person to look at that first: they make the job on the page")
		}
		return "", err
	}
	c.changed()
	c.page(ctx, "open", map[string]any{"what": "jobs"})
	if when.Every == "now" {
		return "The job has started. Its result becomes a chat.", nil
	}
	return "The job is made: " + when.words() + ".", nil
}

func (c *chatTools) tell(ctx context.Context, ask toolAsk) (string, error) {
	text := strings.TrimSpace(ask.Text)
	if text == "" {
		return "", errors.New("there was no text")
	}
	said := map[string]any{"text": text, "picture": ask.Picture}
	if ask.Name != "" {
		chat, err := c.chat(ctx, string(ask.Name))
		if err != nil {
			return "", err
		}
		said["chat"] = chat.ID
	}
	if ask.To == "coder" {
		said["to"] = "coder"
	}
	return c.page(ctx, "tell", said)
}

func (c *chatTools) answer(ctx context.Context, ask toolAsk) (string, error) {
	list, err := c.apps(ctx)
	if err != nil {
		return "", err
	}
	list = slices.DeleteFunc(list, func(app chatAppView) bool { return app.Build == nil || app.Build.State != "asks" })
	if len(list) == 0 {
		return "", errors.New("no coder asks anything now. What the chat itself asks, answer with tell")
	}
	app := list[0]
	if ask.Name != "" || len(list) > 1 {
		if app, err = called("app", string(ask.Name), list, func(a chatAppView) string { return a.Name }); err != nil {
			return "", err
		}
	}
	text := strings.TrimSpace(ask.Text)
	if n := ask.Option; n > 0 {
		if n > len(app.Build.Choices) {
			return "", fmt.Errorf("there are %d choices", len(app.Build.Choices))
		}
		text = app.Build.Choices[n-1]
	}
	if text == "" {
		return "", errors.New("give the number of the choice, or the answer in words")
	}
	defer c.changed()
	said := "You asked: " + app.Build.Question + "\nThe answer: " + text // as the page's own buttons say it
	return "The coder of «" + app.Name + "» has the answer: " + text + ".", c.client.call(ctx, http.MethodPost, "/api/apps/"+app.ID+"/ask", map[string]any{"text": said}, nil)
}

func (c *chatTools) change(ctx context.Context, ask toolAsk) (string, error) {
	to, name := string(ask.To), string(ask.Name)
	if to == "" {
		return "", errors.New("say what it becomes")
	}
	switch ask.What {
	case "model":
		list, _, err := c.models(ctx)
		if err != nil {
			return "", err
		}
		model, err := called("model", to, list, func(m chatModel) string { return m.Name })
		if err != nil {
			return "", err
		}
		return c.page(ctx, "change", map[string]any{"what": "model", "id": model.ID})
	case "web":
		return c.page(ctx, "change", map[string]any{"what": "web", "on": strings.EqualFold(to, "on") || strings.EqualFold(to, "true") || strings.EqualFold(to, "yes")})
	case "title":
		return "The chat is called «" + clipRunes(to, 100) + "» now.", c.changeMeta(ctx, name, func(meta *chatMeta) { meta.Title, meta.Untitled = clipRunes(to, 100), false })
	case "project":
		if slices.Contains([]string{"none", "no", "no project"}, strings.ToLower(to)) {
			return "The chat is in no project now.", c.changeMeta(ctx, name, func(meta *chatMeta) { meta.Project = "" })
		}
		list, err := c.projects(ctx)
		if err != nil {
			return "", err
		}
		project, err := called("project", to, list, func(p chatProjectItem) string { return p.Name })
		if err != nil {
			return "", err
		}
		return "The chat is in the project «" + project.Name + "» now.", c.changeMeta(ctx, name, func(meta *chatMeta) { meta.Project = project.ID })
	case "job":
		return c.changeJob(ctx, name, to)
	}
	return "", fmt.Errorf("there is no %q to change", clipRunes(ask.What, 40))
}

func (c *chatTools) changeMeta(ctx context.Context, said string, change func(*chatMeta)) error {
	chat, err := c.chat(ctx, said)
	if err != nil {
		return err
	}
	defer c.changed()
	_, _, err = c.client.changeMeta(ctx, chat.ID, chat.Rev, chat.chatMeta, change)
	return err
}

func (c *chatTools) changeJob(ctx context.Context, name, to string) (string, error) {
	list, err := c.jobs(ctx)
	if err != nil {
		return "", err
	}
	job, err := called("job", name, list, func(j chatJob) string { return j.Name })
	if err != nil {
		return "", err
	}
	for _, act := range []struct{ word, what, said string }{
		{"pause", "pause", "is paused"}, {"resume", "resume", "goes on"}, {"go on", "resume", "goes on"}, {"run", "run", "runs now"}, {"stop", "stop", "is stopped"},
	} {
		if strings.Contains(strings.ToLower(to), act.word) {
			defer c.changed()
			return "The job «" + job.Name + "» " + act.said + ".", c.client.call(ctx, http.MethodPost, "/api/jobs/"+job.ID+"/"+act.what, map[string]any{}, nil)
		}
	}
	return "", errors.New("a job can be paused, resumed, run or stopped")
}

// askFor has the page ask the person, with the button they would have
// pressed themselves.
func (c *chatTools) askFor(ctx context.Context, ask toolAsk) (string, error) {
	name, wish := string(ask.Name), map[string]any{"what": ask.What}
	switch ask.What {
	case "delete_chat":
		chat, err := c.chat(ctx, name)
		if err != nil {
			return "", err
		}
		wish["id"], wish["name"] = chat.ID, chatTitle(chat)
	case "delete_job":
		list, err := c.jobs(ctx)
		if err != nil {
			return "", err
		}
		job, err := called("job", name, list, func(j chatJob) string { return j.Name })
		if err != nil {
			return "", err
		}
		wish["id"], wish["name"] = job.ID, job.Name
	case "delete_app", "share_app", "promote_app", "allow_site":
		app, err := c.app(ctx, name)
		if err != nil {
			return "", err
		}
		if app.Now == 0 && (ask.What == "share_app" || ask.What == "promote_app") {
			return "", fmt.Errorf("«%s» isn't built yet", app.Name)
		}
		if c.door != nil { // what is so already has nothing to press
			for what, is := range map[string]bool{"share_app": app.Share != nil, "promote_app": app.Promote != nil, "allow_site": len(app.Wants) == 0} {
				if is && what == ask.What {
					return "", errors.New("there is nothing to ask for: " + chatAppLine(app, false))
				}
			}
		}
		wish["id"], wish["name"] = app.ID, app.Name
	default:
		return "", fmt.Errorf("there is no %q to ask for", clipRunes(ask.What, 40))
	}
	return c.page(ctx, "ask_for", wish)
}
