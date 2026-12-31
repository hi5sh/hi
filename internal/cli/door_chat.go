package cli

// The door of the chat (door.go): a person's chats, projects, jobs and apps
// for a program with a key of theirs, at the chat's address with /mcp. It
// asks and keeps here what the page does for the voice, so it works with no
// page open.
//
// As with the voice, what only the org's own models have read stays in the
// org: such a program has a model of somebody else's behind it.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

func chatDoors() doorBook { return doorBook{filepath.Join(chatDir(), "doors.json")} }

// doorPageFirst is how long a page that is open has to keep an answer itself,
// and doorPageDoes how long it takes at most to do what the person pressed.
var (
	doorPageFirst = 2 * time.Second
	doorPageDoes  = 6 * time.Second
)

// chatDoorMay are the chat's tools that make sense without a page, and
// chatDoorOne those of a key for one chat.
var (
	chatDoorMay = map[string][]string{
		"look": nil, "open": {"chat", "new_chat"}, "start": nil, "tell": nil, "news": nil, "answer": nil, "stop": nil, "change": nil, "ask_for": nil,
	}
	chatDoorOne = map[string][]string{
		"look": {"chat", "apps", "models"}, "tell": nil, "news": nil, "answer": nil, "stop": nil, "change": {"model", "web", "title"},
		"ask_for": {"delete_chat", "delete_app", "share_app", "promote_app", "allow_site"},
	}
)

func (c *chatTools) may() map[string][]string {
	if c.door == nil {
		return nil
	}
	may := chatDoorMay
	if c.door.key.Of != "" {
		may = chatDoorOne
	}
	if c.door.key.Looks {
		may = doorLooks(may)
	}
	return may
}

const chatDoorAbout = `This is Chat, where the people of an organization talk with AI models, in hi. There are chats, projects that hold chats and files, jobs that a model does by itself, and apps that a coder built in a chat.
A chat has a model of its own, which answers what you tell it. What the organization's own models answer stays there: you can write to such a chat, and the person reads it. %s
`

func (s *chatServer) doorPerson(key doorKey) (chatPerson, chatConfig, error) {
	config, ok := loadChatConfig()
	if !ok || !config.On {
		return chatPerson{}, config, errors.New("the chat is off")
	}
	person, ok := loadChatPerson(key.Person)
	if !ok || !s.door.may(config, chatKnown{Email: person.Email, Slack: person.slackID(), Name: person.Name}) {
		return chatPerson{}, config, errors.New("the person of this key may not use Chat now")
	}
	return person, config, nil
}

func (s *chatServer) doorRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		doorServe(w, r, chatSameOrigin, chatDoors(), &s.desk, func(key doorKey) (mcpServer, error) {
			person, _, err := s.doorPerson(key)
			if err != nil {
				return mcpServer{}, err
			}
			start := "Begin with look."
			if key.Of != "" {
				start = "This key is for one chat."
			}
			return mcpServer{
				name:  "hi-chat",
				about: fmt.Sprintf(chatDoorAbout, start) + fmt.Sprintf(doorRules, person.label()),
				tools: s.doorTools(key, person).tools(),
			}, nil
		})
	})
	mux.HandleFunc("GET /api/doors", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		replyJSON(w, http.StatusOK, map[string]any{"keys": chatDoors().of(who.person.ID), "url": chatURL(who.config) + "mcp"})
	}))
	mux.HandleFunc("POST /api/doors", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		var ask struct {
			Name  string `json:"name"`
			Lasts string `json:"lasts"`
			Looks bool   `json:"looks"`
			Chat  string `json:"chat"`
			Zone  string `json:"zone"`
		}
		if !chatRead(w, r, 4<<10, &ask) {
			return
		}
		key := doorKey{Name: ask.Name, Person: who.person.ID, Looks: ask.Looks, Of: ask.Chat, Zone: talkZone(ask.Zone).String()}
		if ask.Chat != "" {
			var meta chatMeta
			data, err := []byte(nil), error(errChatGone)
			if chatIDPattern.MatchString(ask.Chat) {
				data, err = chatReadItem(who.person.ID, "meta", ask.Chat)
			}
			if err != nil || json.Unmarshal(data, &meta) != nil {
				replyError(w, http.StatusBadRequest, errors.New("this chat isn't kept, so no program can reach it"))
				return
			}
			// Its name is the person's own words, which are on disk only
			// encrypted.
			key.OfName = "one chat"
		}
		secret, err := chatDoors().add(key, ask.Lasts)
		if err != nil {
			replyError(w, http.StatusBadRequest, err)
			return
		}
		replyJSON(w, http.StatusOK, map[string]string{"key": secret})
	}))
	mux.HandleFunc("DELETE /api/doors/{id}", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		chatDone(w, chatDoors().drop(who.person.ID, r.PathValue("id")))
	}))
	// What the person's programs ask them for, and whether one changed
	// something: a page looks here often.
	mux.HandleFunc("GET /api/doors/now", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		wishes, turn := s.desk.waiting(who.person.ID)
		replyJSON(w, http.StatusOK, map[string]any{"wishes": wishes, "turn": turn})
	}))
	mux.HandleFunc("POST /api/doors/wish/{id}", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		var ask struct {
			State string `json:"state"`
			Told  string `json:"told"`
		}
		if !chatRead(w, r, 16<<10, &ask) {
			return
		}
		if ask.State == "closed" { // the page's question is: hi sees what became of it
			ask.State = "no"
			if s.wishDone(r.Context(), who.person.ID, s.desk.args(who.person.ID, r.PathValue("id"))) {
				ask.State = "done"
			}
		}
		if err := s.desk.act(who.person.ID, r.PathValue("id"), ask.State, ask.Told); err != nil {
			replyError(w, http.StatusConflict, err)
			return
		}
		chatDone(w, nil)
	}))
}

// wishDone says whether what a program asked its person for is so now. The
// page may still be at it when its question closes.
func (s *chatServer) wishDone(ctx context.Context, person string, wish map[string]any) bool {
	c := newChatTools(s, person)
	id, _ := wish["id"].(string)
	is := func() bool {
		switch wish["what"] {
		case "delete_chat":
			_, err := c.client.load(ctx, "meta", id, &chatMeta{})
			_, gone := chatRefusedWith(err, http.StatusNotFound)
			return gone
		case "delete_job":
			jobs, err := c.jobs(ctx)
			return err == nil && !slices.ContainsFunc(jobs, func(job chatJob) bool { return job.ID == id })
		}
		var app chatAppView
		err := c.get(ctx, "/api/apps/"+id, &app)
		_, gone := chatRefusedWith(err, http.StatusNotFound)
		switch wish["what"] {
		case "delete_app":
			return gone
		case "share_app":
			return err == nil && app.Share != nil
		case "promote_app":
			return err == nil && app.Promote != nil
		}
		return err == nil && len(app.Wants) == 0
	}
	for end := time.Now().Add(doorPageDoes); id != "" && time.Now().Before(end) && ctx.Err() == nil; time.Sleep(doorLooksEach / 4) {
		if is() {
			return true
		}
	}
	return false
}

func (s *chatServer) doorTools(key doorKey, person chatPerson) *chatTools {
	c := newChatTools(s, person.ID)
	c.zone = key.Zone
	c.door = &doorUse{desk: &s.desk, key: key, tell: func(wish doorWish) {
		config, _ := loadChatConfig()
		text := fmt.Sprintf(":raised_hand: *%s* asks you for something in Chat. Look at it, and press the button there: %s", slackEscape(wish.From), chatURL(config))
		if err := chatTell(person.slackID(), text); err != nil {
			s.logf("telling someone what a program asks for: %v", err)
		}
	}}
	c.s, c.person, c.here = s, person.ID, c.door.here
	c.changed = func() { s.desk.changed(person.ID) }
	c.page = c.atDoor
	return c
}

// atDoor does what the open page does for the voice.
func (c *chatTools) atDoor(ctx context.Context, name string, args any) (string, error) {
	ask, _ := args.(map[string]any)
	text := func(name string) string { value, _ := ask[name].(string); return value }
	key := c.door.key
	switch name {
	case "open":
		switch text("what") {
		case "chat":
			c.door.desk.set(key.ID, func(at *doorAt) { at.open = text("id") })
			chat, err := c.chat(ctx, "")
			if err != nil {
				return "", err
			}
			return c.lookChat(ctx, chat)
		case "new_chat":
			c.door.desk.set(key.ID, func(at *doorAt) { at.open = "" })
			return "The next thing you tell begins a new chat.", nil
		}
		return "", nil
	case "start":
		return c.doorAsk(ctx, "", text("project"), text("text"))
	case "tell":
		if ask["to"] == "coder" {
			return c.doorCoder(ctx, text("text"))
		}
		return c.doorAsk(ctx, firstNonEmpty(text("chat"), c.here()), "", text("text"))
	case "change":
		return c.doorChange(ctx, text("what"), text("id"), ask["on"] == true)
	case "ask_for":
		return c.door.desk.ask(key, chatWishWords(ask), ask, c.door.tell)
	}
	return "", errors.New("only the page does that")
}

// chatWishWords say what the person is asked, after "asks you to".
func chatWishWords(ask map[string]any) string {
	name := fmt.Sprintf("«%v»", ask["name"])
	switch ask["what"] {
	case "delete_chat":
		return "delete the chat " + name
	case "delete_job":
		return "delete the job " + name
	case "delete_app":
		return "delete the app " + name
	case "share_app":
		return "share the app " + name + " with a link"
	case "promote_app":
		return "promote the app " + name + " to a real hi app"
	}
	return "let the app " + name + " reach the site it asks for"
}

// ---------------------------------------------------------------------------
// asking

// chatPageTools are what a chat's model gets, by the person's settings, as
// the page chooses it. A program's words are never remembered of the person.
func (c *chatTools) chatPageTools(ctx context.Context, model chatModel, settings chatPageSettings) ([]string, error) {
	me, err := c.client.me(ctx)
	if err != nil {
		return nil, err
	}
	tools, web := []string{}, c.door.desk.where(c.door.key.ID).web
	if web != nil && *web || web == nil && !model.own() {
		tools = append(tools, chatToolWeb)
	}
	if settings.Pages == nil || *settings.Pages {
		tools = append(tools, chatToolPages)
	}
	if (settings.Code == nil || *settings.Code) && !me.NoCode {
		tools = append(tools, chatToolCode)
	}
	if me.Apps {
		tools = append(tools, chatToolApps)
	}
	return tools, nil
}

type chatPageSettings struct {
	Model  string `json:"model"`
	Effort string `json:"effort"`
	Pages  *bool  `json:"pages"`
	Code   *bool  `json:"code"`
}

// alone has one thing of a kind happen at a time for the person, until the
// function it gives is called.
func (c *chatTools) alone(kind string) func() {
	lock, _ := c.s.turns.LoadOrStore(kind+" "+c.person, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	return lock.(*sync.Mutex).Unlock
}

// doorAsk asks a question in a chat, or in a new one, and keeps it there. Its
// answer is kept when it is done, by a page that is open or here.
func (c *chatTools) doorAsk(ctx context.Context, id, project, text string) (string, error) {
	defer c.alone("ask")()
	var settings chatPageSettings
	c.client.load(ctx, "settings", "settings", &settings)
	list, first, err := c.models(ctx)
	if err != nil {
		return "", err
	}
	fresh, now := id == "", time.Now().UTC()
	doc, meta, rev := chatDocument{V: 1}, chatMeta{}, ""
	if fresh {
		id = newChatID()
		meta = chatMeta{Untitled: true, Made: now, Project: project, Model: firstNonEmpty(c.door.desk.where(c.door.key.ID).model, settings.Model, first)}
		line, _, _ := strings.Cut(text, "\n")
		meta.Title = clipRunes(line, 60)
	} else {
		c.settle(ctx)
		if c.answering(ctx)[id] {
			return "", errors.New("the chat is still answering. Wait for it with news, then tell it")
		}
		if rev, err = c.client.load(ctx, "meta", id, &meta); err != nil {
			return "", err
		}
		if _, err := c.client.load(ctx, "chat", id, &doc); err != nil {
			return "", err
		}
	}
	at := slices.IndexFunc(list, func(m chatModel) bool { return m.ID == firstNonEmpty(meta.Model, settings.Model, first) })
	if at < 0 {
		return "", errors.New("the model of this chat isn't there now. Look at the models, and change it")
	}
	model := list[at]
	if model.Down != "" {
		return "", fmt.Errorf("%s isn't there now: %s", model.Name, model.Down)
	}
	question := &chatMessage{ID: newChatID(), Parent: doc.Head, Role: "user", At: now, Parts: []chatMessagePart{{T: "text", Text: c.door.key.by() + text}}}
	shown, with := doorPictureOf(ctx), ""
	switch {
	case shown != nil && model.Pictures:
		question.Parts = append(question.Parts, chatMessagePart{T: "image", Name: shown.Name, Mime: shown.Mime, Size: int64(len(shown.Data)), URL: shown.url()})
		with = " The picture is with it."
	case shown != nil:
		shown, with = nil, " Without the picture: this model reads none."
	}
	if doc.Messages == nil {
		doc.Messages = map[string]*chatMessage{}
	}
	doc.Messages[question.ID], doc.Head = question, question.ID
	tools, err := c.chatPageTools(ctx, model, settings)
	if err != nil {
		return "", err
	}
	branch := doc.branch()
	if slices.Contains(tools, chatToolCode) || slices.Contains(tools, chatToolApps) {
		if err := c.client.giveFiles(ctx, id, branch); err != nil {
			return "", err
		}
	}
	picture := func(part chatMessagePart) string { return c.client.dataURL(ctx, part) }
	if !model.Pictures {
		picture = nil
	}
	run := newChatID()
	ask := map[string]any{"run": run, "chat": id, "parent": question.ID, "model": model.ID, "messages": chatForModel(branch, doc.Removed, picture),
		"about": c.client.about(ctx, meta.Project, text), "tools": tools, "effort": settings.Effort, "zone": c.zone}
	if slices.Contains(tools, chatToolApps) {
		ask["seen"] = chatSeenIn(branch)
	}
	if err := c.client.call(ctx, http.MethodPost, "/api/runs", ask, nil); err != nil {
		return "", chatDoorRefused(err)
	}
	// Now it is asked, so it is kept, also when the program goes away.
	ctx = context.WithoutCancel(ctx)
	defer c.changed()
	if shown != nil { // the chat names it, and keeps it beside
		part := &question.Parts[len(question.Parts)-1]
		part.File, part.URL = newChatID(), ""
		err = c.client.putFile(ctx, "/api/items/file/"+part.File, shown.Data)
	}
	if err == nil {
		err = c.client.changeDoc(ctx, id, fresh, func(doc *chatDocument) bool {
			if doc.Messages[question.Parent] == nil {
				question.Parent = doc.Head
			}
			doc.Messages[question.ID], doc.Head = question, question.ID
			return true
		})
	}
	if err == nil {
		_, _, err = c.client.changeMeta(ctx, id, rev, meta, func(meta *chatMeta) { meta.Changed = now })
	}
	if err != nil {
		c.client.call(ctx, http.MethodPost, "/api/runs/"+run+"/stop", map[string]any{}, nil)
		return "", fmt.Errorf("the question can't be kept: %w", err)
	}
	c.door.desk.set(c.door.key.ID, func(at *doorAt) { at.open = id })
	go c.keepWhenDone(ctx, run)
	if fresh {
		return "The new chat has it, and " + model.Name + " answers. It is the open chat now." + with, nil
	}
	return model.Name + " answers now." + with, nil
}

// chatDoorRefused says why the chat took something not. What the org's rules
// found is for the person, who sees the text.
func chatDoorRefused(err error) error {
	refused, found := chatRefusedWith(err, http.StatusUnprocessableEntity)
	if !found {
		return err
	}
	if stops, _ := refused.body["stops"].(bool); stops {
		return errors.New(refused.Error() + ". This may not leave the organization, and nothing was sent")
	}
	return errors.New(refused.Error() + ". The organization asks the person to look at such a text first: they send it on the page. Nothing was sent")
}

// chatSeenIn is what the person pointed at in each app since its coder heard
// of it last: seenIn in helper/chat/src/chat.js.
func chatSeenIn(branch []*chatMessage) []chatSeen {
	points := map[string][]chatPoint{}
	for _, message := range branch {
		for _, part := range message.Parts {
			if point := part.Point; point != nil {
				one := chatPoint{Page: point.Page, Ref: point.Ref}
				if part.T == "image" {
					one.Picture = part.Name
				}
				points[point.App] = append(points[point.App], one)
			} else if part.T == "tool" && part.Done && part.Why == "" && (part.Name == "build_app" || part.Name == "tell_coder") {
				var data struct{ App string }
				json.Unmarshal(part.Data, &data)
				delete(points, data.App)
			}
		}
	}
	seen := []chatSeen{}
	for app, points := range points {
		seen = append(seen, chatSeen{App: app, Points: points})
	}
	return seen
}

// doorCoder has the coder of the open chat's app change it.
func (c *chatTools) doorCoder(ctx context.Context, text string) (string, error) {
	app, err := c.app(ctx, "")
	if err != nil {
		return "", errors.New("no app is beside the open chat: open the chat of the app first")
	}
	defer c.changed()
	defer c.door.told()
	if err := c.client.call(ctx, http.MethodPost, "/api/apps/"+app.ID+"/ask", map[string]any{"text": c.door.key.by() + text}, nil); err != nil {
		return "", chatDoorRefused(err)
	}
	said := "The coder of «" + app.Name + "» has it."
	if doorPictureOf(ctx) != nil { // nor does it from the page's own voice
		said += " Without the picture: the coder of a chat's app gets only words."
	}
	return said, nil
}

// doorChange is the model of the open chat, and whether it searches the web.
func (c *chatTools) doorChange(ctx context.Context, what, id string, on bool) (string, error) {
	if what == "web" {
		c.door.desk.set(c.door.key.ID, func(at *doorAt) { at.web = &on })
		if on {
			return "The model may search the web for what you tell it from now on.", nil
		}
		return "The model doesn't search the web for what you tell it from now on.", nil
	}
	if c.here() == "" {
		c.door.desk.set(c.door.key.ID, func(at *doorAt) { at.model = id })
		return "The next new chat has this model.", nil
	}
	chat, err := c.chat(ctx, "")
	if err != nil {
		return "", err
	}
	if chatOwnModel(chat.Model) && !chatOwnModel(id) {
		return "", errors.New("this chat is with the organization's own model, and stays there: with another one, all of it would leave. The person can change that on the page")
	}
	defer c.changed()
	_, _, err = c.client.changeMeta(ctx, chat.ID, chat.Rev, chat.chatMeta, func(meta *chatMeta) { meta.Model = id })
	return "The chat has this model now.", err
}

// ---------------------------------------------------------------------------
// answers

// keepWhenDone keeps an answer when it is there, if no page does.
func (c *chatTools) keepWhenDone(ctx context.Context, id string) {
	run := c.s.runs.get(c.person, id)
	if run == nil {
		return
	}
	for {
		_, done, changed := run.since(0)
		if done {
			break
		}
		<-changed
		if c.s.runs.get(c.person, id) == nil {
			return // everything of the person was deleted
		}
	}
	time.Sleep(doorPageFirst)
	c.settle(ctx)
}

// settle keeps the answers that ended and that no page keeps, and what waits
// in the inbox for one.
func (c *chatTools) settle(ctx context.Context) {
	defer c.alone("settle")()
	kept := 0
	for _, run := range c.s.runs.ended(c.person, doorPageFirst) {
		left := chatLeft{What: "answer", Run: run.ask.Run, Chat: run.ask.Chat, Parent: run.ask.Parent, Model: run.ask.Model, At: time.Now().UTC()}
		events, _, _ := run.since(0)
		// Through JSON, as from the inbox: the files that code made go along.
		data, err := json.Marshal(c.s.packFiles(ctx, c.person, run.ask.Chat, chatJoinEvents(events)))
		if err == nil {
			err = json.Unmarshal(data, &left.Events)
		}
		if err == nil {
			err = c.client.keepAnswer(ctx, left)
		}
		if err == nil {
			err = c.client.call(ctx, http.MethodPost, "/api/runs/"+run.ask.Run+"/saved", map[string]any{}, nil)
		}
		if _, gone := chatRefusedWith(err, http.StatusNotFound); err != nil && !gone { // a page was faster
			c.s.logf("keeping the answer to a program: %v", err)
			continue
		}
		kept++
	}
	var inbox []chatItem
	c.get(ctx, "/api/inbox", &inbox)
	for _, item := range inbox {
		var left chatLeft
		if c.get(ctx, "/api/inbox/"+item.ID, &left) != nil {
			continue // a page took it
		}
		if err := c.client.keepAnswer(ctx, left); err != nil {
			c.s.logf("keeping what waited for someone: %v", err)
			continue
		}
		c.client.call(ctx, http.MethodDelete, "/api/inbox/"+item.ID, nil, nil)
		kept++
	}
	if kept > 0 {
		c.changed()
	}
}

// ended are a person's answers that ended a while ago and that nobody kept.
func (a *chatRuns) ended(person string, ago time.Duration) []*chatRun {
	a.mu.Lock()
	defer a.mu.Unlock()
	list := []*chatRun{}
	for _, run := range a.of {
		run.mu.Lock()
		if run.person.ID == person && !run.ask.Unsaved && run.done && !run.saved && time.Since(run.ended) >= ago {
			list = append(list, run)
		}
		run.mu.Unlock()
	}
	return list
}

// ofChat are the answers of a chat that are being written, or aren't kept yet.
func (a *chatRuns) ofChat(person, chat string) []*chatRun {
	a.mu.Lock()
	defer a.mu.Unlock()
	list := []*chatRun{}
	for _, run := range a.of {
		run.mu.Lock()
		if run.person.ID == person && run.ask.Chat == chat && !run.ask.Unsaved && !run.saved {
			list = append(list, run)
		}
		run.mu.Unlock()
	}
	return list
}

// news says how the open chat stands. It can wait for the answer, and tells
// what became of what the program asked the person for.
func (c *chatTools) news(ctx context.Context, ask toolAsk) (string, error) {
	if c.door == nil {
		return "", errors.New("only the page knows")
	}
	var apps []chatAppView
	c.door.waits(ctx, ask.Wait, func() bool {
		c.settle(ctx)
		apps, _ = c.apps(ctx)
		apps = slices.DeleteFunc(apps, func(app chatAppView) bool { return app.Chat != c.here() || app.Chat == "" })
		return len(c.s.runs.ofChat(c.person, c.here())) > 0 || slices.ContainsFunc(apps, func(app chatAppView) bool { return app.Going })
	})
	parts := c.door.desk.came(c.door.key.ID)
	chat, err := c.chat(ctx, "")
	if err != nil { // none is, or it is deleted now
		return strings.Join(append(parts, "No chat is open."), "\n"), nil
	}
	if len(c.s.runs.ofChat(c.person, chat.ID)) > 0 {
		parts = append(parts, "The chat «"+chatTitle(chat)+"» is still being answered. Ask again with wait.")
	} else {
		var doc chatDocument
		if _, err := c.client.load(ctx, "chat", chat.ID, &doc); err != nil {
			return "", err
		}
		told, kept := chatToldOutside(doc, chat.Model)
		switch {
		case kept > 0:
			parts = append(parts, "Nothing is being written in the chat «"+chatTitle(chat)+"» now. "+chatKeptWords)
		case len(told) == 0:
			parts = append(parts, "The chat «"+chatTitle(chat)+"» is empty.")
		default:
			last := told[len(told)-1]
			parts = append(parts, "The answer in the chat «"+chatTitle(chat)+"» is complete, and nothing more is being written. It is: «"+clipRunes(strings.TrimSpace(chatAnswerText(last)), 12000)+"»")
		}
	}
	for _, app := range apps {
		if one, err := c.appNow(ctx, app); err == nil {
			parts = append(parts, "The app beside it: "+one)
		}
	}
	return strings.Join(parts, "\n"), nil
}

// chatAnswerText is an answer in words, with why it has none.
func chatAnswerText(message *chatMessage) string {
	text := message.text()
	for _, part := range message.Parts {
		if part.T == "error" {
			text += "\n(" + firstNonEmpty(part.Text, "It was stopped.") + ")"
		}
	}
	return firstNonEmpty(strings.TrimSpace(text), "(no words)")
}

// appNow is an app with what its coder said last, to a program that may hear
// it.
func (c *chatTools) appNow(ctx context.Context, app chatAppView) (string, error) {
	err := c.get(ctx, "/api/apps/"+app.ID, &app)
	return chatAppLine(app, true), err
}

// halt stops the answer that is being written, or the coder.
func (c *chatTools) halt(ctx context.Context, ask toolAsk) (string, error) {
	if c.door == nil {
		return "", errors.New("only the page does that")
	}
	defer c.changed()
	if ask.What == "coder" {
		app, err := c.app(ctx, "")
		if err != nil {
			return "", errors.New("no app is beside the open chat")
		}
		return "The coder of «" + app.Name + "» is stopped.", c.client.call(ctx, http.MethodPost, "/api/apps/"+app.ID+"/stop", map[string]any{}, nil)
	}
	stopped := 0
	for _, run := range c.s.runs.ofChat(c.person, c.here()) {
		if _, done, _ := run.since(0); !done {
			run.stop()
			stopped++
		}
	}
	if stopped == 0 {
		return "Nothing is being written in the open chat now.", nil
	}
	return "It is stopped.", nil
}
