package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// People say a name in their own way, and a model hears it in its own.
func TestToolFind(t *testing.T) {
	names := []string{"Work", "#12 Fix the login page", "#13 A page for prices", "Canvas", "Budget 2027"}
	for said, want := range map[string]int{
		"work": 0, "Work": 0, "12": 1, "#12": 1, "the login page": 1, "log in": 1, "login": 1, "prices page": 2, "budget2027": 4, "the canvas workspace": 3, "the prices one": 2, "Fix the login page": 1,
	} {
		if i, err := toolFind("workspace", said, names); err != nil || i != want {
			t.Errorf("%q: %d %v", said, i, err)
		}
	}
	for said, want := range map[string]string{"page": "more than one", "invoices": "no workspace is called", "the invoices": "no workspace is called", "": "say which workspace", "!": "say which workspace"} {
		if i, err := toolFind("workspace", said, names); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %d %v", said, i, err)
		}
	}
	if _, err := toolFind("job", "x", nil); err == nil || err.Error() != "there is no job" {
		t.Error(err)
	}
}

// The voice sends its arguments as it likes: a number for a word, too.
func TestToolAsk(t *testing.T) {
	got := ""
	do := toolDo(func(_ context.Context, ask toolAsk) (string, error) {
		got = string(ask.Name) + "|" + ask.What
		return "", nil
	})
	for args, want := range map[string]string{`{"what":"task","name":12}`: "12|task", `{"name":" 12 "}`: "12|", `{"name":null}`: "|", `{}`: "|"} {
		if _, err := do(t.Context(), json.RawMessage(args)); err != nil || got != want {
			t.Errorf("%s: %q %v", args, got, err)
		}
	}
	if _, err := do(t.Context(), json.RawMessage(`{"name":{"a":1}}`)); err == nil {
		t.Error("an object as a name")
	}
}

// toolTester uses the tools as the voice does, and is the open page.
type toolTester struct {
	t     *testing.T
	tools func() []pageTool
	mu    sync.Mutex
	page  []string // what the page was asked
}

func (p *toolTester) act(_ context.Context, name string, args any) (string, error) {
	data, _ := json.Marshal(args)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.page = append(p.page, name+" "+string(data))
	return "on the page", nil
}

// asked are what the page was asked since the last time.
func (p *toolTester) asked() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	defer func() { p.page = nil }()
	return strings.Join(p.page, "\n")
}

func (p *toolTester) use(name, args string) (string, error) {
	p.t.Helper()
	list := p.tools()
	i := slices.IndexFunc(list, func(tool pageTool) bool { return tool.Name == name })
	if i < 0 || list[i].Do == nil {
		p.t.Fatalf("no %s", name)
	}
	return list[i].Do(p.t.Context(), json.RawMessage(args))
}

func (p *toolTester) says(name, args string, want ...string) {
	p.t.Helper()
	text, err := p.use(name, args)
	if err != nil {
		p.t.Errorf("%s %s: %v", name, args, err)
	}
	for _, words := range want {
		if !strings.Contains(text, words) {
			p.t.Errorf("%s %s: %q isn't in %s", name, args, words, text)
		}
	}
}

func (p *toolTester) refuses(name, args, want string) {
	p.t.Helper()
	if text, err := p.use(name, args); err == nil || !strings.Contains(err.Error(), want) {
		p.t.Errorf("%s %s: %s %v", name, args, text, err)
	}
}

// Both pages have the same nine tools.
func TestToolNames(t *testing.T) {
	want := []string{"look", "open", "start", "tell", "news", "answer", "stop", "change", "ask_for"}
	for place, tools := range map[string][]pageTool{"the dev page": (&devTools{}).tools(), "the chat": (&chatTools{clean: redactQText}).tools()} {
		names := []string{}
		for _, tool := range tools {
			names = append(names, tool.Name)
			if _, err := json.Marshal(tool.Args); err != nil || tool.About == "" {
				t.Errorf("%s in %s: %v", tool.Name, place, err)
			}
		}
		if !slices.Equal(names, want) {
			t.Errorf("%s: %v", place, names)
		}
	}
}

func TestDevTools(t *testing.T) {
	b, ran := appTestDevPage(t)
	box := appDevBoxExec
	appDevBoxExec = func(team string, command ...string) (string, error) {
		if strings.HasPrefix(strings.Join(command, " "), "herdr pane list") {
			return `{"result":{"panes":[{"pane_id":"w2:p1","agent":"claude","agent_status":"working","focused":true}]}}`, nil
		}
		return box(team, command...)
	}
	t.Cleanup(func() { appDevBoxExec = box })
	b.running = func(string) bool { return true }
	handler := b.devPageHandler()
	person, _, _ := b.webUser(func() appConfig { config, _ := loadApp("payments"); return config }(), appTestOwnerKey)
	p := &toolTester{t: t}
	changed := 0
	d := &devTools{b: b.appBroker, routes: handler, person: person, by: "By voice: ", here: func() string { return "w2" }, page: p.act, changed: func() { changed++ }}
	p.tools = d.tools

	// A task is written down, read, changed and closed.
	p.says("start", `{"what":"task","name":"A chart for sales","text":"Show the sales of each month."}`, "task #1", "Nobody works on it")
	p.says("look", `{"what":"tasks"}`, "1 open task", "#1 «A chart for sales»")
	p.says("look", `{"what":"task","name":"the sales chart"}`, "Show the sales of each month.")
	p.says("look", `{"what":"task","name":1}`, "Task #1, open")
	p.says("change", `{"what":"task_title","name":"1","to":"A chart of the sales"}`, "is called «A chart of the sales»")
	p.says("change", `{"what":"task_note","name":"#1","to":"In green."}`, "has the note")
	p.says("look", `{"what":"task","name":"1"}`, "«A chart of the sales»", "Show the sales of each month.", "In green.")
	if changed != 3 {
		t.Errorf("the page looked again %d times", changed)
	}

	// The workspace of a task has the task's name.
	p.says("look", `{}`, "The person is one of its owners", "«#1 A chart of the sales» (open on the screen): its coder works", "1 task is open", "nothing new to publish")
	p.says("look", `{"what":"work"}`, "its coder works")
	p.says("open", `{"what":"work","name":"sales"}`)
	p.says("open", `{"what":"task","name":"1"}`)
	p.says("open", `{"what":"panel","name":"publish"}`)
	if asked := p.asked(); asked != `open {"id":"w2","name":"#1 A chart of the sales","what":"work"}`+"\n"+`open {"name":"A chart of the sales","number":1,"what":"task"}`+"\n"+`open {"name":"publish","what":"panel"}` {
		t.Errorf("the page was asked %s", asked)
	}
	p.refuses("open", `{"what":"work","name":"invoices"}`, "no workspace is called")
	p.refuses("open", `{"what":"panel","name":"kitchen"}`, "no panel is called")

	// To the open workspace the page passes it on. To another, hi does.
	p.says("tell", `{"text":"Make it green","picture":true}`)
	if asked := p.asked(); asked != `tell {"picture":true,"text":"Make it green"}` {
		t.Errorf("the page was asked %s", asked)
	}
	d.here = func() string { return "" }
	p.refuses("tell", `{"text":"Make it green"}`, "no workspace is open")
	p.says("tell", `{"text":"Make it green","work":"sales"}`, "The coder of «#1 A chart of the sales» is at work. It gets this when its turn ends.")
	if queue := b.devQueue("w2"); len(queue) != 1 || queue[0].Text != "By voice: Make it green" || queue[0].By != "Olga" {
		t.Errorf("%+v", queue)
	}
	d.here = func() string { return "w2" }
	p.says("stop", `{}`, "Stopped")
	if !slices.ContainsFunc(*ran, func(line string) bool {
		return strings.HasPrefix(line, "herdr agent send-keys") && strings.HasSuffix(line, "esc")
	}) {
		t.Errorf("nothing was stopped: %v", *ran)
	}
	p.refuses("answer", `{"option":1}`, "asks nothing")

	// Work on a task that is there makes no second one.
	p.says("start", `{"what":"work","name":"task 1","text":"Begin with March"}`)
	p.says("look", `{"what":"task","name":"1"}`, "By voice: Begin with March")
	p.says("look", `{"what":"tasks"}`, "1 open task")
	p.asked()

	// What a person presses themselves is asked, and only what can be done.
	p.refuses("ask_for", `{"what":"publish"}`, "nothing new to publish")
	p.refuses("ask_for", `{"what":"roll_back","name":"7"}`, "which earlier version")
	p.refuses("ask_for", `{"what":"burn"}`, `no "burn"`)
	p.says("ask_for", `{"what":"discard"}`)
	if asked := p.asked(); asked != `ask_for {"id":"w2","name":"#1 A chart of the sales","what":"discard"}` {
		t.Errorf("the page was asked %s", asked)
	}
	p.says("change", `{"what":"task_state","name":"1","to":"closed"}`, "closed now")
	p.says("look", `{"what":"tasks"}`, "no open tasks")
	p.refuses("look", `{"what":"file","name":".env"}`, "keys may be in that file")

	// It is what the person may do, now: not what they could when they came.
	d.person = appPersonKey{User: "U07ASKER1", Name: "Ari", Ends: time.Now().Add(time.Hour)}
	p.refuses("look", `{}`, "owners and developers")
	p.refuses("news", `{}`, "owners and developers")
	p.refuses("open", `{"what":"panel","name":"logs"}`, "owners and developers")
	config, _ := loadApp("payments")
	config.Developers = []string{"U07ASKER1"}
	saveApp(config)
	p.says("look", `{}`, "one of its developers")
	p.refuses("ask_for", `{"what":"roll_back","name":"1"}`, "only the app's owners")
	if err := d.ask(t.Context(), http.MethodPost, "rollback", map[string]any{"version": 1}, nil); err == nil || !strings.Contains(err.Error(), "only the app's owners") {
		t.Errorf("a developer's roll back: %v", err)
	}
}

// Who may open the app and who works on it: the voice looks, and has the page
// ask with what changes. A name that only sounds like somebody's is no name.
func TestDevToolsWho(t *testing.T) {
	b, _ := appTestDevPage(t)
	handler := b.devPageHandler()
	was := appUsersBookOf
	t.Cleanup(func() { appUsersBookOf = was })
	book := &appUsersBook{
		people: func() ([]adminSlackPerson, error) {
			return []adminSlackPerson{{ID: "U07ANNA01", RealName: "Anna Berg", Email: "anna@example.com"}, {ID: "U07ANNA02", RealName: "Anna Lind", Email: "lind@example.com"},
				{ID: "U07BO0001", RealName: "Bo Ek", Email: "bo@example.com"}, {ID: "U07BO0002", RealName: "Bo Ek", Email: "bo.ek@example.com"}}, nil
		},
		groups: func() ([]appUsersGroup, error) {
			return []appUsersGroup{{Handle: "sales", Name: "Sales", Members: 5}}, nil
		},
	}
	appUsersBookOf = func(string) *appUsersBook { return book }
	config, _ := loadApp("payments")
	config.Contributors = []string{"U07ASKER1"}
	appSetUsersRule(&config, appSlotProduction, &appUsersRule{Who: appUsersChosen, People: []appUsersPerson{{ID: "U07ANNA02", Name: "Anna Lind"}}})
	saveApp(config)
	owner, _, _ := b.webUser(config, appTestOwnerKey)
	p := &toolTester{t: t}
	d := &devTools{b: b.appBroker, routes: handler, person: owner, by: "By voice: ", here: func() string { return "w2" }, page: p.act, changed: func() {}}
	p.tools = d.tools
	who := func() []map[string]any {
		t.Helper()
		var ask struct {
			Addresses []map[string]any `json:"addresses"`
		}
		line := p.asked()
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "ask_for ")), &ask); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		return ask.Addresses
	}

	p.says("look", `{"what":"sign_in"}`, "Stage: no sign-in: everyone", "Production: sign-in, for owners, developers, and contributors, and Anna Lind.")
	p.says("look", `{"what":"users"}`, "Owners: «", "Contributors: «")
	p.says("open", `{"what":"panel","name":"sign in"}`)
	p.says("open", `{"what":"panel","name":"users"}`)
	p.asked()

	p.says("ask_for", `{"what":"sign_in","name":"both","to":"channel"}`)
	if got := who(); len(got) != 2 || got[0]["slot"] != "preview" || got[1]["slot"] != "production" || got[0]["who"] != "channel" || !strings.HasPrefix(got[0]["now"].(string), "No sign-in") || !strings.Contains(got[1]["then"].(string), "Slack channel") {
		t.Errorf("%v", got)
	}
	p.says("ask_for", `{"what":"sign_in","name":"Stage","to":"chosen","people":"Anna Berg, @sales"}`)
	if got := who(); len(got) != 1 || fmt.Sprint(got[0]["chosen"]) != "[@sales U07ANNA01]" || !strings.Contains(got[0]["then"].(string), "@sales and Anna Berg") {
		t.Errorf("%v", got)
	}
	p.says("ask_for", `{"what":"sign_in","name":"production","to":"add","people":["Anna Berg"]}`)
	if got := who(); fmt.Sprint(got[0]["chosen"]) != "[U07ANNA02 U07ANNA01]" {
		t.Errorf("%v", got)
	}
	// Who is meant, the person says.
	p.refuses("ask_for", `{"what":"sign_in","name":"stage","to":"chosen","people":"Anna"}`, "more than one person")
	p.refuses("ask_for", `{"what":"sign_in","name":"stage","to":"chosen","people":"Bo Ek"}`, "bo.ek@example.com")
	p.refuses("ask_for", `{"what":"sign_in","name":"stage","to":"chosen","people":"Anna Berk"}`, "Near it are «Anna Berg (anna@example.com)»")
	p.refuses("ask_for", `{"what":"sign_in","name":"stage","to":"chosen","people":"Zlatan"}`, "nobody in Slack")
	p.refuses("ask_for", `{"what":"sign_in","name":"stage","to":"chosen"}`, "say who")
	p.refuses("ask_for", `{"what":"sign_in","name":"stage","to":"team","people":"Anna Berg"}`, "people go with chosen")
	p.refuses("ask_for", `{"what":"sign_in","name":"stage","to":"everyone"}`, "with to: off")
	p.refuses("ask_for", `{"what":"sign_in","name":"the dev page","to":"team"}`, "which address")
	p.refuses("ask_for", `{"what":"sign_in","name":"stage","to":"off"}`, "is that already")
	// A list doesn't take the place of a rule unasked, and is never empty.
	p.refuses("ask_for", `{"what":"sign_in","name":"stage","to":"add","people":"Anna Berg"}`, "has no list")
	p.refuses("ask_for", `{"what":"sign_in","name":"production","to":"remove","people":"Anna Lind"}`, "nobody would be left")
	p.refuses("ask_for", `{"what":"sign_in","name":"production","to":"remove","people":"Anna Berg"}`, "The nearest is «Anna Lind»")

	people := b.devPeopleView(config).People
	i := slices.IndexFunc(people, func(one appDevPerson) bool { return one.ID == "U07ASKER1" })
	name := people[i].Name
	p.says("ask_for", `{"what":"user_level","name":"`+name+`","to":"developer"}`)
	if asked := p.asked(); !strings.Contains(asked, `"id":"U07ASKER1"`) || !strings.Contains(asked, `"level":"contributor"`) || !strings.Contains(asked, `"to":"developer"`) {
		t.Errorf("%s", asked)
	}
	p.refuses("ask_for", `{"what":"user_level","name":"`+name+`","to":"contributor"}`, "is that already")
	p.refuses("ask_for", `{"what":"user_level","name":"`+name+`","to":"owner"}`, "an admin of the machine")
	p.refuses("ask_for", `{"what":"user_level","name":"`+name+`","to":"king"}`, "developer, contributor or none")
	p.refuses("ask_for", `{"what":"user_level","name":"Zlatan","to":"developer"}`, "no person is called")
	if asked := p.asked(); asked != "" {
		t.Errorf("the page was asked %s", asked)
	}
	// Nothing has changed: that is the page's, after the person's yes.
	if now, _ := loadApp("payments"); appLevel(now, "U07ASKER1") != appLevelContributor || appUsersRuleFor(now, appSlotPreview) != nil {
		t.Error("something changed without a yes")
	}

	// A developer doesn't see it, and another program never does.
	config.Contributors, config.Developers = nil, []string{"U07ASKER1"}
	saveApp(config)
	d.person = appPersonKey{User: "U07ASKER1", Name: "Ari", Ends: time.Now().Add(time.Hour)}
	for _, args := range []string{`{"what":"sign_in","name":"stage","to":"team"}`, `{"what":"user_level","name":"Olga","to":"none"}`} {
		p.refuses("ask_for", args, "only the app's owners")
	}
	p.refuses("look", `{"what":"sign_in"}`, "owners")
	p.refuses("look", `{"what":"users"}`, "owners")
	d.person, d.door = owner, &doorUse{key: doorKey{Label: "Codex"}}
	for _, tool := range d.tools() {
		if data, _ := json.Marshal(tool.Args); strings.Contains(string(data)+tool.About, "sign_in") || strings.Contains(string(data)+tool.About, "user_level") {
			t.Errorf("%s tells a program of it: %s", tool.Name, data)
		}
	}
	p.refuses("look", `{"what":"sign_in"}`, "a program doesn't see")
	p.refuses("ask_for", `{"what":"sign_in","name":"stage","to":"team"}`, "a program can't ask")
}

// Nobody gets in by saying that they are hi: who asks is in the context.
func TestToolsGate(t *testing.T) {
	b, _ := appTestDevPage(t)
	if code, _ := appTestDevPageCall(t, b.devPageHandler(), "", "GET", "api/state", nil); code != http.StatusUnauthorized {
		t.Errorf("%d", code)
	}
}

func TestChatTools(t *testing.T) {
	w := newChatWorld(t)
	anna, bob := w.login("U0ANNA0001"), w.login("U0BOB00001")
	server := w.s
	p := &toolTester{t: t}
	c := newChatTools(server, anna.person)
	open, changed := "", 0
	c.here, c.page, c.changed, c.zone = func() string { return open }, p.act, func() { changed++ }, "Europe/Stockholm"
	p.tools = c.tools

	p.says("look", `{}`, "A new chat is open", "There are no chats yet", "There are no projects", "There are no jobs", "This month cost")
	keep := func(who *chatTester, id, title, model, project string, said ...string) {
		t.Helper()
		doc := chatDocument{V: 1, Messages: map[string]*chatMessage{}}
		for i, text := range said {
			message := &chatMessage{ID: fmt.Sprintf("%s-message-%d", id, i), Parent: doc.Head, Role: "user", At: time.Now(), Parts: []chatMessagePart{{T: "text", Text: text}}}
			if i%2 == 1 {
				message.Role, message.Model = "assistant", model
			}
			doc.Messages[message.ID], doc.Head = message, message.ID
		}
		if _, err := who.save(t.Context(), "chat", id, "", doc); err != nil {
			t.Fatal(err)
		}
		if _, err := who.save(t.Context(), "meta", id, "", chatMeta{Title: title, Model: model, Project: project, Made: time.Now(), Changed: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	const outside, own = "or:anthropic/claude-sonnet-9", "own:farm/qwen4"
	if _, err := anna.save(t.Context(), "project", "project00001", "", map[string]any{"name": "Kitchen", "instructions": "Be short", "files": []map[string]string{{"name": "plan.pdf"}}}); err != nil {
		t.Fatal(err)
	}
	keep(anna, "chat00000001", "Tiles for the wall", outside, "project00001", "Which tiles?", "Take the zellige ones, in white. sk-or-"+"v1-0123456789abcdef0123456789abcdef")
	keep(anna, "chat00000002", "Salaries", own, "", "What does the zellige team earn?", "Quite a lot of zellige money.")
	if _, err := anna.save(t.Context(), "meta", "chat00000004", "", chatMeta{Title: "What does Bob earn", Untitled: true, Project: "project00001", Model: own, Made: time.Now(), Changed: time.Now()}); err != nil {
		t.Fatal(err)
	}
	keep(bob, "chat00000003", "Bob's own", outside, "", "zellige?", "Yes.")

	p.says("look", `{"what":"chats"}`, "«Tiles for the wall»", "in the project «Kitchen»", "«Salaries»")
	if text, _ := p.use("look", `{}`); strings.Contains(text, "earn") || !strings.Contains(text, "without a name yet") {
		t.Errorf("a chat without a name shows its words: %s", text)
	}
	p.says("look", `{"what":"projects","name":"kitchen"}`, "«Tiles for the wall»", "«plan.pdf»")
	// What the org's own model was told stays in the org, and so do keys.
	text, err := p.use("look", `{"what":"chats","name":"zellige"}`)
	if err != nil || !strings.Contains(text, "Tiles for the wall") || strings.Contains(text, "Salaries") || strings.Contains(text, "Bob") {
		t.Errorf("a search: %s %v", text, err)
	}
	text, err = p.use("look", `{"what":"chat","name":"tiles"}`)
	if err != nil || !strings.Contains(text, "zellige ones") || strings.Contains(text, "0123456789abcdef") {
		t.Errorf("a chat: %s %v", text, err)
	}
	text, err = p.use("look", `{"what":"chat","name":"salaries"}`)
	if err != nil || !strings.Contains(text, "stays in the org") || strings.Contains(text, "zellige") {
		t.Errorf("a chat of the org's own: %s %v", text, err)
	}

	p.says("open", `{"what":"chat","name":"tiles"}`)
	p.says("open", `{"what":"project","name":"Kitchen"}`)
	p.says("start", `{"what":"chat","text":"What is grout?","project":"kitchen"}`)
	p.says("tell", `{"text":"And in blue?","name":"tiles"}`)
	if asked := p.asked(); asked != strings.Join([]string{
		`open {"id":"chat00000001","name":"Tiles for the wall","what":"chat"}`, `open {"id":"project00001","name":"Kitchen","what":"project"}`,
		`start {"project":"project00001","text":"What is grout?"}`, `tell {"chat":"chat00000001","picture":false,"text":"And in blue?"}`}, "\n") {
		t.Errorf("the page was asked %s", asked)
	}
	p.refuses("open", `{"what":"chat","name":"bob"}`, "no chat is called")
	// By what was said in it, but not where only the org's own model read it.
	if chat, err := c.chat(t.Context(), "zellige"); err != nil || chat.ID != "chat00000001" {
		t.Errorf("%+v %v", chat, err)
	}

	// A new name keeps the rest of what is known of the chat.
	p.refuses("change", `{"what":"title","to":"White tiles"}`, "no chat that is kept is open")
	open = "chat00000001"
	p.says("change", `{"what":"title","to":"White tiles"}`, "«White tiles»")
	p.says("change", `{"what":"project","name":"salaries","to":"kitchen"}`, "«Kitchen»")
	list, _ := anna.chats(t.Context())
	for _, chat := range list {
		if chat.Project != "project00001" || chat.Model == "" || chat.Title == "Tiles for the wall" {
			t.Errorf("%+v", chat.chatMeta)
		}
	}
	p.says("change", `{"what":"model","to":"sonnet"}`)
	p.says("change", `{"what":"web","to":"off"}`)
	p.says("ask_for", `{"what":"delete_chat"}`)
	if asked := p.asked(); asked != `change {"id":"`+outside+`","what":"model"}`+"\n"+`change {"on":false,"what":"web"}`+"\n"+`ask_for {"id":"chat00000001","name":"White tiles","what":"delete_chat"}` {
		t.Errorf("the page was asked %s", asked)
	}

	// A job at eight every Monday, in the person's own time.
	p.says("start", `{"what":"job","text":"What changed in the rules for tiles?","name":"Rules","every":"week","day":1,"at":"08:00"}`, "every Monday at 08:00")
	p.says("look", `{"what":"jobs","name":"rules"}`, "What changed in the rules for tiles?", "next on")
	p.says("change", `{"what":"job","name":"rules","to":"pause it"}`, "is paused")
	p.says("look", `{"what":"jobs"}`, "«Rules», every Monday at 08:00, paused")
	p.refuses("start", `{"what":"job","text":"x","every":"week","at":"8 o'clock"}`, "time")
	jobs := server.jobs.list(anna.person)
	if len(jobs) != 1 || jobs[0].Zone != "Europe/Stockholm" || jobs[0].Model == "" {
		t.Errorf("%+v", jobs)
	}
	p.refuses("answer", `{"option":1}`, "no coder asks anything")
	p.refuses("ask_for", `{"what":"share_app","name":"tiles"}`, "there is no app")

	// Someone who lost the chat has no tools either.
	w.slack.mu.Lock()
	w.slack.gone["U0ANNA0001"] = true
	w.slack.mu.Unlock()
	server.door.mu.Lock()
	server.door.seen = nil
	server.door.mu.Unlock()
	p.refuses("look", `{}`, "sign in first")
}
