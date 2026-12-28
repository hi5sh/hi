package cli

// Promote: an app of the chat becomes a hi app (hi_chat_apps.md). An admin
// starts it; someone else asks, and an admin answers in the server's ops
// channel, which also hears of an admin's own. hi moves it without a model, with what the admin page's Create
// does. Until the new app answers, the one in the chat is only stopped: when
// anything goes wrong, it is back, and the new one is removed.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/slack-go/slack"
)

// The states of a promotion.
const (
	chatPromoteAsked    = "asked"    // an admin has it
	chatPromoteRefused  = "refused"  // an admin said no
	chatPromoteApproved = "approved" // the service takes it up
	chatPromoteMoving   = "moving"   // it becomes a hi app
	chatPromoteMoved    = "moved"    // it is one
	chatPromoteFailed   = "failed"   // it is an app of the chat, as before
)

const (
	// chatPromoteKept is how long the chat keeps its copy of an app that
	// is a hi app now.
	chatPromoteKept = 14 * 24 * time.Hour

	chatPromoteYes = "chat_promote_yes"
	chatPromoteNo  = "chat_promote_no"
)

// chatPromoteReady is how long the new app may take to answer, and
// chatPromoteLook how often hi looks.
var (
	chatPromoteReady = 10 * time.Minute
	chatPromoteLook  = 2 * time.Second
)

// chatPromote is an app's way to a hi app, in its record.
type chatPromote struct {
	// Ask is this request: an admin's click counts for the one they saw.
	Ask     string `json:"ask,omitempty"`
	State   string `json:"state"`
	Name    string `json:"name"` // the hi app's
	Purpose string `json:"purpose,omitempty"`
	// Channel is one that is there; "" makes one with the app's name.
	Channel string `json:"channel,omitempty"`
	Private bool   `json:"private,omitempty"`
	Data    bool   `json:"data,omitempty"`
	// Users is who may use it, beside its owner.
	Users *appUsersRule `json:"users,omitempty"`
	// Coder, Model and Effort are the new app's coder.
	Coder  string    `json:"coder,omitempty"`
	Model  string    `json:"model,omitempty"`
	Effort string    `json:"effort,omitempty"`
	Asked  time.Time `json:"asked"`
	By     string    `json:"by,omitempty"` // the admin who said yes or no
	Step   string    `json:"step,omitempty"`
	Why    string    `json:"why,omitempty"`
	Ended  time.Time `json:"ended,omitzero"`
	// Job creates it, Made is the channel hi made for it, which another
	// try takes, and Fresh says that no app with this name was here before,
	// so that nothing of one is lost when this one is taken away.
	Job   string `json:"job,omitempty"`
	Made  string `json:"made,omitempty"`
	Fresh bool   `json:"fresh,omitempty"`
	// Ops and OpsTS are the message with the question.
	Ops   string `json:"ops,omitempty"`
	OpsTS string `json:"ops_ts,omitempty"`
	// Cleared says that the chat's copy is deleted.
	Cleared bool `json:"cleared,omitempty"`
}

func (a chatApp) promoteIn(states ...string) bool {
	return a.Promote != nil && slices.Contains(states, a.Promote.State)
}

// moved says that it is a hi app now, and leaving that it becomes one: then
// nothing here changes it.
func (a chatApp) moved() bool { return a.promoteIn(chatPromoteMoved) }
func (a chatApp) leaving() bool {
	return a.promoteIn(chatPromoteApproved, chatPromoteMoving, chatPromoteMoved)
}

// left is why nothing can be done with it in the chat, or nil.
func (a chatApp) left() error {
	switch {
	case a.moved():
		return fmt.Errorf("%s is a hi app now, and is changed on its dev page", a.Name)
	case a.leaving():
		return fmt.Errorf("%s is being made a hi app: wait until that is done", a.Name)
	}
	return nil
}

// chatMovedApp is the hi app that an app of the chat became, also when it
// has another name since.
func chatMovedApp(app chatApp) (appConfig, bool) {
	if app.Promote == nil {
		return appConfig{}, false
	}
	for _, name := range append([]string{app.Promote.Name}, adminAppNames()...) {
		if config, err := loadApp(name); err == nil && config.FromChat != nil && config.FromChat.ID == app.ID {
			return config, true
		}
	}
	return appConfig{}, false
}

// ---------------------------------------------------------------------------
// the form

// chatPromoteForm is what the page shows before anything is done.
type chatPromoteForm struct {
	Name     string              `json:"name"`
	Purpose  string              `json:"purpose"`
	May      bool                `json:"may"` // they create apps themselves; else an admin does
	Problem  string              `json:"problem,omitempty"`
	Bytes    int64               `json:"bytes"`
	Brief    string              `json:"brief"`
	Channels []adminSlackChannel `json:"channels"`
	Domain   string              `json:"domain,omitempty"`
	// Going says that a coder works on it: that comes first.
	Going bool `json:"going,omitempty"`
}

// chatPromoteAsk is the form, sent.
type chatPromoteAsk struct {
	Name    string `json:"name"`
	Purpose string `json:"purpose"`
	Channel string `json:"channel"`
	Private bool   `json:"private"`
	Data    bool   `json:"data"`
	// Who may use it: team (its owner alone, to begin with), channel,
	// workspace, or chosen with whom.
	Who    string   `json:"who"`
	Chosen []string `json:"chosen"`
	Coder  string   `json:"coder"`
	Model  string   `json:"model"`
	Effort string   `json:"effort"`
}

// chatMayPromote says whether someone creates hi apps themselves.
func chatMayPromote(person chatPerson) bool {
	admins, ok := loadAdminConfig()
	return ok && homeIsAdmin(admins, person.slackID(), person.Email)
}

// chatPromoteName is a name that a hi app can have, from a chat app's.
func chatPromoteName(name string) string {
	slug := chatAppSlug(name)
	short := func(room int) string { return strings.Trim(slug[:min(len(slug), room)], "-") }
	for n := 1; n < 20; n++ {
		one := short(20)
		if n > 1 {
			one = fmt.Sprintf("%s-%d", short(17), n)
		}
		if adminNewNameProblem(one) == nil {
			return one
		}
	}
	return ""
}

// chatPromoteProblem is why this server makes no hi apps now, or "".
var chatPromoteProblem = func() string {
	if _, err := appServerSlackReady(); err != nil {
		return "A hi app has a channel in Slack, and this server can't make one: " + err.Error()
	}
	if appServerOpsFeed() == "" {
		return "The server's Slack app has no ops channel. An admin gives it one on the admin page, under Server → Slack."
	}
	if err := hermesInstalled(); err != nil {
		return err.Error()
	}
	return ""
}

func (a *chatApps) promoteForm(who chatAsker, app chatApp) chatPromoteForm {
	form := chatPromoteForm{Name: chatPromoteName(app.Name), Purpose: app.About, May: chatMayPromote(who.person), Problem: chatPromoteProblem(),
		Bytes: chatFolderSize(chatAppData(app.Person, app.ID)), Channels: []adminSlackChannel{}}
	if b := app.build(); b != nil {
		form.Going = b.going()
	}
	if domain, ok := loadHiDomain(); ok {
		form.Domain = domain.Domain
	}
	if v := app.version(app.Now); v != nil {
		form.Brief, _ = appGitShow(chatAppRepo(app.Person, app.ID), v.Commit, "docs/brief.md")
	}
	if form.Problem == "" {
		form.Channels = a.promoteChannels(who.person)
	}
	return form
}

// promoteChannels are the channels that the person and hi are both in, and
// that no app has.
func (a *chatApps) promoteChannels(person chatPerson) []adminSlackChannel {
	list := []adminSlackChannel{}
	client := chatSlackNow()
	if client == nil || person.slackID() == "" {
		return list
	}
	channels, err := client.channelsOf(person.slackID())
	if err != nil {
		a.s.logf("someone's channels in Slack: %v", err)
	}
	ops := appServerOpsFeed()
	for _, channel := range channels {
		if channel.ID != ops && appChannelApp(channel.ID, "") == "" {
			list = append(list, channel)
		}
	}
	return list
}

func chatSlackEveryone() ([]adminSlackPerson, error) {
	client := chatSlackNow()
	if client == nil {
		return nil, errors.New("the server has no Slack app")
	}
	return client.everyone()
}

func chatSlackGroups() ([]appUsersGroup, error) {
	client := chatSlackNow()
	if client == nil {
		return nil, errors.New("the server has no Slack app")
	}
	return client.groups()
}

// promoteFind are people and groups for the form. A guest in Slack doesn't
// see who else is there, so not here either.
func (a *chatApps) promoteFind(person chatPerson, text string) ([]appUsersFound, error) {
	if client := chatSlackNow(); client != nil && person.slackID() != "" {
		if active, guest, err := client.userActive(person.slackID()); err != nil || !active || guest {
			return nil, errors.New("Slack doesn't show guests who else is there: take the channel, and ask an admin to add people later")
		}
	}
	return a.book.find(text)
}

// promoteUsers is the rule of the new app's address, from the form.
func (a *chatApps) promoteUsers(ask chatPromoteAsk) (*appUsersRule, error) {
	if ask.Who == "" || ask.Who == appUsersOff {
		return nil, errors.New("say who needs access")
	}
	return appParseUsersRule(ask.Who, ask.Chosen, &a.book)
}

// chatPromoteUsers says who may use the new app, for people.
func chatPromoteUsers(rule *appUsersRule) string {
	if rule == nil {
		return ""
	}
	switch rule.Who {
	case appUsersChannel:
		return "everyone in its Slack channel"
	case appUsersWorkspace:
		return "everyone in Slack, but not its guests"
	case appUsersChosen:
		return "its owner, " + rule.chosenText()
	}
	return "its owner"
}

// promote is the form's button: it starts the move, or asks an admin.
func (a *chatApps) promote(who chatAsker, app chatApp, ask chatPromoteAsk) error {
	if !who.config.mayHaveApps(who.person) {
		return errors.New("apps aren't on for you in Chat")
	}
	if problem := chatPromoteProblem(); problem != "" {
		return errors.New(problem)
	}
	ask.Name, ask.Purpose = strings.ToLower(strings.TrimSpace(ask.Name)), clipRunes(strings.Join(strings.Fields(ask.Purpose), " "), 600)
	if err := adminNewNameProblem(ask.Name); err != nil {
		return err
	}
	if _, err := loadAdminDraft(ask.Name); err == nil {
		return fmt.Errorf("a new app named %s is under way on the admin page: take another name", ask.Name)
	}
	if ask.Channel != "" && !slices.ContainsFunc(a.promoteChannels(who.person), func(c adminSlackChannel) bool { return c.ID == ask.Channel }) {
		return errors.New("that channel can't be taken: you and hi are both in it, and it is no other app's")
	}
	if _, err := who.config.Apps.chosen(ask.Coder, ask.Model, ask.Effort); err != nil {
		return err
	}
	if firstNonEmpty(who.person.slackID(), who.person.Email) == "" {
		return errors.New("a hi app has an owner with an email address or a Slack account, and yours isn't known here")
	}
	for _, other := range chatAppsOf("") {
		if other.ID != app.ID && other.Promote != nil && !other.moved() && other.promoteIn(chatPromoteAsked, chatPromoteApproved, chatPromoteMoving) && other.Promote.Name == ask.Name {
			return fmt.Errorf("another app is to be %s already: take another name", ask.Name)
		}
	}
	users, err := a.promoteUsers(ask)
	if err != nil {
		return err
	}
	may := chatMayPromote(who.person)
	next := chatPromote{Users: users, Ask: randomHex(6), State: chatPromoteAsked, Name: ask.Name, Purpose: ask.Purpose, Channel: ask.Channel, Private: ask.Private && ask.Channel == "", Data: ask.Data,
		Coder: ask.Coder, Model: ask.Model, Effort: ask.Effort, Asked: time.Now().UTC()}
	if may {
		next.State, next.By = chatPromoteApproved, who.person.label()
	}
	app, err = changeChatApp(app.Person, app.ID, func(app *chatApp) error {
		switch b := app.build(); {
		case app.left() != nil:
			return app.left()
		case app.promoteIn(chatPromoteAsked):
			return errors.New("an admin was asked already")
		case app.Now == 0:
			return errors.New("nothing of this app runs yet")
		case b != nil && b.going():
			return errors.New("the coder works on this app: wait until it is done, or stop it")
		}
		if was := app.Promote; was != nil && was.Name == next.Name {
			next.Made = was.Made
		}
		app.Promote = &next
		return nil
	})
	if err != nil {
		return err
	}
	ops, ts, err := chatPromoteQuestion(who, app, may)
	if err != nil && may {
		a.s.logf("the ops channel: %v", err) // it needs no answer
		a.moves()
		return nil
	}
	_, changed := changeChatApp(app.Person, app.ID, func(app *chatApp) error {
		if app.Promote == nil || app.Promote.Ask != next.Ask {
			return nil // taken back meanwhile, and asked anew perhaps
		}
		if err != nil {
			app.Promote = nil // nobody was asked
		} else {
			app.Promote.Ops, app.Promote.OpsTS = ops, ts
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("the admins couldn't be asked in Slack: %w", err)
	}
	if may {
		a.moves()
	}
	return changed
}

// takeBack ends a question that no admin has answered.
func (a *chatApps) takeBack(app chatApp) error {
	var was chatPromote
	app, err := changeChatApp(app.Person, app.ID, func(app *chatApp) error {
		if !app.promoteIn(chatPromoteAsked) {
			return errors.New("an admin has answered already")
		}
		was, app.Promote = *app.Promote, nil
		return nil
	})
	if err != nil {
		return err
	}
	if client := chatSlackNow(); client != nil && was.OpsTS != "" {
		if err := client.settleIn(was.Ops, was.OpsTS, fmt.Sprintf("The question about *%s* from Chat was taken back.", slackEscape(app.Name))); err != nil {
			a.s.logf("the ops channel: %v", err)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// an admin's answer in Slack

// chatPromoteQuestion tells the server's ops channel of a promotion: with
// two buttons, or without when an admin's own is on its way.
func chatPromoteQuestion(who chatAsker, app chatApp, may bool) (channel, ts string, err error) {
	client := chatSlackNow()
	if client == nil {
		return "", "", errors.New("the server has no Slack app")
	}
	p, asker := app.Promote, slackEscape(who.person.label())
	if id := who.person.slackID(); id != "" {
		asker = "<@" + id + ">"
	}
	text := fmt.Sprintf("%s has an app in Chat, *%s*, and asks to make it a hi app: `%s`.", asker, slackEscape(app.Name), p.Name)
	if may {
		text = fmt.Sprintf("%s makes *%s*, an app from Chat, the hi app `%s`. This takes a few minutes.", asker, slackEscape(app.Name), p.Name)
	}
	if p.Purpose != "" {
		text += "\n>" + slackEscape(p.Purpose)
	}
	text += "\n" + asker + " becomes its owner. Who needs access: " + slackEscape(chatPromoteUsers(p.Users)) + "."
	if p.Data {
		text += fmt.Sprintf(" What is in it goes along (%s).", appDataSize(chatFolderSize(chatAppData(app.Person, app.ID))))
	} else {
		text += " It starts empty."
	}
	if p.Channel != "" {
		text += " Its channel is <#" + p.Channel + ">."
	} else {
		text += " hi makes the channel #" + p.Name + "."
	}
	text += " A coding agent wrote it, and nobody has read its code."
	channel = appServerOpsFeed()
	if may {
		ts, err = client.askIn(channel, text, nil)
		return channel, ts, err
	}
	ts, err = client.askIn(channel, text, []appSlackButton{{Action: chatPromoteYes, Value: app.ID + ":" + p.Ask, Label: "Create", Primary: true}, {Action: chatPromoteNo, Value: app.ID + ":" + p.Ask, Label: "No"}})
	return channel, ts, err
}

// chatPromoteAnswer is an admin's click on one of the two buttons. The
// chat's service sees the yes in the app's record.
func (b *slackBridge) chatPromoteAnswer(callback slack.InteractionCallback) {
	action := callback.ActionCallback.BlockActions[0]
	person, ok := b.appCreator(callback.User.ID)
	if !ok {
		b.server.audit("slack:"+callback.User.ID, "refused action", action.ActionID, "not an admin")
		b.appCreateTell(callback.User.ID, "", appCreateRefusal)
		return
	}
	yes := action.ActionID == chatPromoteYes
	id, ask, _ := strings.Cut(action.Value, ":")
	app, there := chatAppByID(id)
	name := firstNonEmpty(person.Name, person.Email)
	if there {
		var err error
		if app, err = changeChatApp(app.Person, app.ID, func(app *chatApp) error {
			if !app.promoteIn(chatPromoteAsked) {
				return errors.New("this was answered already, or taken back")
			}
			if app.Promote.Ask != ask {
				return errors.New("this request was taken back, and there is a newer one: answer that")
			}
			app.Promote.State, app.Promote.By = chatPromoteRefused, name
			if yes {
				app.Promote.State = chatPromoteApproved
			} else {
				app.Promote.Ended = time.Now().UTC()
			}
			return nil
		}); err != nil {
			b.appCreateTell(callback.User.ID, "", "Nothing was changed: "+slackEscape(err.Error())+".")
			return
		}
	}
	text := "This app isn't in Chat any more."
	switch {
	case there && yes:
		b.server.audit("slack:"+callback.User.ID, "create app", app.Promote.Name, "from the chat")
		text = fmt.Sprintf("<@%s> said yes to `%s`, the app *%s* from Chat. hi makes it now; this takes a few minutes.", callback.User.ID, app.Promote.Name, slackEscape(app.Name))
	case there:
		text = fmt.Sprintf("<@%s> said no to making *%s* from Chat a hi app.", callback.User.ID, slackEscape(app.Name))
		if owner, ok := loadChatPerson(app.Person); ok && owner.slackID() != "" {
			b.appCreateTell(owner.slackID(), "", fmt.Sprintf("<@%s> said no to making *%s* a hi app. It stays in Chat as it is. Ask them why.", callback.User.ID, slackEscape(app.Name)))
		}
	}
	b.enqueue(func() {
		if _, _, _, err := b.api.UpdateMessage(callback.Channel.ID, callback.Message.Timestamp, slack.MsgOptionText(text, false), slack.MsgOptionBlocks(slack.NewSectionBlock(slackText(text), nil, nil))); err != nil {
			fmt.Fprintf(b.server.log, "slack: %v\n", err)
		}
	})
}

// ---------------------------------------------------------------------------
// the move

// moves takes up the apps that an admin said yes to, and those whose move
// the service left when it was stopped.
func (a *chatApps) moves() {
	for _, app := range chatAppsOf("") {
		if !app.promoteIn(chatPromoteApproved, chatPromoteMoving) {
			continue
		}
		if b := app.build(); b != nil && b.going() {
			continue // what is being built comes first
		}
		a.mu.Lock()
		if a.moving[app.ID] || a.ctx.Err() != nil {
			a.mu.Unlock()
			continue
		}
		a.moving[app.ID] = true
		ctx := a.ctx
		a.all.Add(1)
		a.mu.Unlock()
		go func() {
			defer a.all.Done()
			defer func() {
				a.mu.Lock()
				delete(a.moving, app.ID)
				a.mu.Unlock()
			}()
			a.move(ctx, app)
		}()
	}
}

// move makes one app a hi app, or leaves it as it was.
func (a *chatApps) move(ctx context.Context, app chatApp) {
	config, err := a.makeHiApp(ctx, app)
	if ctx.Err() != nil {
		return // the service stops: it goes on after its start
	}
	person, _ := loadChatPerson(app.Person)
	tell := func(slackID, text string) {
		if slackID == "" {
			return
		}
		if err := chatTell(slackID, text); err != nil {
			a.s.logf("telling someone about their app: %v", err)
		}
	}
	if errors.Is(err, errChatAppGone) {
		a.unmake(app)
		return
	}
	if err != nil {
		a.s.logf("an app of the chat didn't become a hi app: %v", err)
		a.unmake(app)
		app, changed := changeChatApp(app.Person, app.ID, func(app *chatApp) error {
			p := app.Promote
			p.State, p.Why, p.Step, p.Job, p.Ended = chatPromoteFailed, clipRunes(err.Error(), 600), "", "", time.Now().UTC()
			return nil
		})
		if changed != nil {
			return
		}
		tell(person.slackID(), fmt.Sprintf("*%s* didn't become a hi app: %s. It is in Chat as before: %s", slackEscape(app.Name), slackEscape(app.Promote.Why), chatURLNow()+"c/"+app.Chat))
		if client := chatSlackNow(); client != nil && app.Promote.OpsTS != "" {
			client.settleIn(app.Promote.Ops, app.Promote.OpsTS, fmt.Sprintf(":warning: *%s* from Chat didn't become the hi app `%s`: %s", slackEscape(app.Name), app.Promote.Name, slackEscape(app.Promote.Why)))
		}
		return
	}
	app, err = changeChatApp(app.Person, app.ID, func(app *chatApp) error {
		p := app.Promote
		p.State, p.Why, p.Step, p.Ended, p.Channel = chatPromoteMoved, "", "", time.Now().UTC(), config.Channel
		return nil
	})
	if err != nil {
		return
	}
	appRemoveAll(chatAppRunDir(app.ID))
	adminRecord(app.Promote.By, config.Name, "made an app of "+person.label()+" in the chat a hi app")
	links := chatMovedLinks(config)
	text := fmt.Sprintf(":package: *%s* from Chat is a hi app now", slackEscape(app.Name))
	if links.URL != "" {
		text += ": " + links.URL
	}
	client := chatSlackNow()
	if client == nil {
		return
	}
	users := chatPromoteUsers(app.Promote.Users)
	if users != "" {
		users = " Who can use it: " + slackEscape(users) + "."
	}
	if app.Promote.OpsTS != "" {
		owner := slackEscape(person.label())
		if id := person.slackID(); id != "" {
			owner = "<@" + id + ">"
		}
		client.settleIn(app.Promote.Ops, app.Promote.OpsTS, text+"\n"+owner+" is its owner."+users)
	}
	asker := ""
	if id := person.slackID(); id != "" {
		asker = " <@" + id + "> is its owner."
		later := ""
		if users != "" {
			later = users + " You change that there, under Sign-in."
		}
		tell(id, text+"\nWrite to @hi in <#"+config.Channel+"> to talk to its lead; `/hi dev` there opens its dev page, where it is changed from now on."+later)
	}
	ts, err := client.askIn(config.Channel, text+"."+asker+users+" Write to @hi here to talk to its lead; `/hi dev` here opens its dev page.", nil)
	if err != nil {
		a.s.logf("the new app's channel: %v", err)
		return
	}
	appCreateHello(config.Name, appGreetRequest{Thread: ts, Who: person.slackID()}, a.s.log)
}

// chatURLNow is the chat's address with today's settings.
func chatURLNow() string {
	config, _ := loadChatConfig()
	return chatURL(config)
}

// makeHiApp makes the new app with the admin page's job, and waits until its
// production answers.
func (a *chatApps) makeHiApp(ctx context.Context, app chatApp) (appConfig, error) {
	step := func(text string, edit func(*chatPromote)) error {
		var err error
		app, err = changeChatApp(app.Person, app.ID, func(app *chatApp) error {
			if !app.promoteIn(chatPromoteApproved, chatPromoteMoving) {
				return errors.New("it was stopped")
			}
			app.Promote.State, app.Promote.Step = chatPromoteMoving, text
			if edit != nil {
				edit(app.Promote)
			}
			return nil
		})
		return err
	}
	var none appConfig
	if draft, err := loadAdminDraft(app.Promote.Name); err == nil && app.Promote.Job == "" && draft.Job != "" && draft.Answers.ChatApp != nil && draft.Answers.ChatApp.App == app.ID {
		// The service was stopped as its job began: this is that job.
		if err := step("Making the new app: its project, its data and its agents", func(p *chatPromote) { p.Job = draft.Job }); err != nil {
			return none, err
		}
	}
	if app.Promote.Job == "" {
		// Asked once: a try that the service left half has made some.
		p, begins := *app.Promote, app.promoteIn(chatPromoteApproved)
		if err := step("Stopping it in the chat", func(p *chatPromote) {
			if begins {
				p.Fresh = !vaultRemovedApp(p.Name) && !fileExists(appSnapshotsDir(p.Name))
			}
		}); err != nil {
			return none, err
		}
		unlock := a.only(app.ID)
		a.sleep(app)
		err := a.settle(app)
		unlock()
		if err != nil {
			return none, err
		}
		a.unmake(app) // what a try before left, when the service was stopped
		if err := step("Preparing its settings and its channel", nil); err != nil {
			return none, err
		}
		by := adminPerson{Name: firstNonEmpty(p.By, "an admin")}
		owner, ok := loadChatPerson(app.Person)
		if !ok {
			return none, errors.New("its person isn't known in the chat any more")
		}
		if err := a.promoteDraft(app, owner, by); err != nil {
			return none, err
		}
		job, err := appCreateStart(p.Name, by)
		if err != nil {
			return none, err
		}
		if err := step("Making the new app: its project, its data and its agents", func(p *chatPromote) { p.Job = job.ID }); err != nil {
			return none, err
		}
	}
	if err := appCreateWatch(ctx, app.Promote.Job); err != nil {
		return none, err
	}
	if err := step("Starting it at its own address", nil); err != nil {
		return none, err
	}
	config, ok := chatMovedApp(app)
	if !ok {
		return none, errors.New("the new app isn't there")
	}
	versions, err := loadAppVersions(config.Name)
	if err != nil {
		return none, err
	}
	release, _ := versions.release(1)
	for start := time.Now(); ; {
		if state, ok := loadAppSlot(config.Name, appSlotProduction); ok && release.Commit != "" && state.Commit == release.Commit {
			return config, nil // hi keeps this once it answered
		}
		if time.Since(start) > chatPromoteReady {
			return none, fmt.Errorf("the new app didn't answer within %s", chatPromoteReady)
		}
		select {
		case <-ctx.Done():
			return none, ctx.Err()
		case <-time.After(chatPromoteLook):
		}
	}
}

// promoteDraft fills in what the admin page's New app asks for.
func (a *chatApps) promoteDraft(app chatApp, owner chatPerson, by adminPerson) error {
	p := app.Promote
	if _, err := adminStartDraft(p.Name, "", by.Name, nil); err != nil {
		return err
	}
	if _, err := adminChangeDraft(p.Name, func(draft *adminDraft) error {
		draft.Answers.Purpose = p.Purpose
		draft.Answers.ChatApp = &appChatSource{Person: app.Person, App: app.ID, Data: p.Data, By: by.Name}
		if p.Users != nil {
			// Stage has a copy of the data: only those who work on the app
			// open it.
			appSetUsersRule(&draft.Answers.appConfig, appSlotProduction, p.Users)
			appSetUsersRule(&draft.Answers.appConfig, appSlotPreview, &appUsersRule{Who: appUsersApp})
		}
		return nil
	}); err != nil {
		return err
	}
	owners := []string{firstNonEmpty(owner.slackID(), owner.Email)}
	config, _ := loadChatConfig()
	machine := adminNewMachineOf(p.Name)
	for _, step := range appCreateSteps(appCreateForm{Name: p.Name, Kind: appCreateKindWeb, Owners: owners, Model: appDefaultLeadModel}, machine) {
		if step.Step == "members" {
			chatPromoteMembers(&step, config.Apps, p, machine)
		}
		if _, err := adminSaveStep(step); err != nil {
			return fmt.Errorf("%s: %w", appCreateStepWords[step.Step], err)
		}
	}
	// Last, so that settings that don't work leave no empty channel.
	if channel := firstNonEmpty(p.Channel, p.Made); channel != "" {
		if _, err := adminSaveStep(adminStepInput{Name: p.Name, Step: "channel", Channel: channel}); err != nil {
			return fmt.Errorf("the channel: %w", err)
		}
	} else {
		draft, err := adminMakeDraftChannels(p.Name, "", p.Private, adminPerson{Name: owner.label(), Slack: owner.slackID()})
		if err != nil {
			return fmt.Errorf("the channel: %w", err)
		}
		if _, err := changeChatApp(app.Person, app.ID, func(app *chatApp) error { app.Promote.Made = draft.Answers.Channel; return nil }); err != nil {
			return err
		}
	}
	return nil
}

// chatPromoteMembers gives the new app the chat's coder, paid as in the
// chat. Its reviewer is on the machine's ChatGPT plan as in every new app,
// and on OpenRouter where there is none.
func chatPromoteMembers(step *adminStepInput, config chatAppsConfig, p *chatPromote, machine adminNewMachine) {
	coder, err := config.chosen(p.Coder, p.Model, p.Effort)
	if err != nil { // changed since
		coder = config.coder(firstNonEmpty(config.first(), chatCoderKinds[0]))
	}
	step.Members["coder"] = coder.Member
	if coder.Member.Agent == "claude" && appProvider(coder.Member) == appProviderClaude && config.ClaudeFrom != "" {
		step.ClaudeFrom, step.ClaudeMachine = "shared/"+config.ClaudeFrom, false
	}
	if !machine.ChatGPT && !machine.CodexKey {
		step.Members["reviewer"] = chatCoderStart("codex").Member
	}
}

// unmake takes away what of a new app is there: its draft, and the app
// itself. Only when it is this one's.
func (a *chatApps) unmake(app chatApp) {
	name := app.Promote.Name
	if draft, err := loadAdminDraft(name); err == nil && draft.Answers.ChatApp != nil && draft.Answers.ChatApp.App == app.ID {
		if err := adminDiscardDraft(name); err != nil {
			a.s.logf("the draft of a new app: %v", err)
		}
	}
	config, ok := chatMovedApp(app)
	if !ok {
		return
	}
	args := []string{"app", "rm", config.Name, "--yes"}
	if app.Promote.Fresh {
		args = append(args, "--purge")
	}
	if out, err := chatHi(context.Background(), chatDir(), args...); err != nil {
		a.s.logf("removing a new app that didn't start: %s", chatLastLines(out, 3, err))
	}
}

// clearMoved deletes the chat's copy of the apps that are hi apps for a
// while. Their records stay, for the links in the chat.
func (a *chatApps) clearMoved(now time.Time) {
	for _, app := range chatAppsOf("") {
		if !app.moved() || app.Promote.Cleared || now.Sub(app.Promote.Ended) < chatPromoteKept {
			continue
		}
		if _, ok := chatMovedApp(app); !ok {
			continue // the hi app is gone: this copy is the last one
		}
		dir := chatAppDir(app.Person, app.ID)
		var failed error
		for _, part := range []string{"repo", "data", "copies", "session", "builds"} {
			if err := appRemoveAll(dir + string(os.PathSeparator) + part); err != nil {
				failed = err
			}
		}
		if failed != nil {
			a.s.logf("the chat's copy of a hi app: %v", failed)
			continue
		}
		changeChatApp(app.Person, app.ID, func(app *chatApp) error { app.Promote.Cleared = true; return nil })
	}
}

// ---------------------------------------------------------------------------
// what is shown

// chatPromoteView is a promotion as the app's person sees it.
type chatPromoteView struct {
	State string    `json:"state"`
	Name  string    `json:"name"`
	By    string    `json:"by,omitempty"`
	Step  string    `json:"step,omitempty"`
	Why   string    `json:"why,omitempty"`
	Asked time.Time `json:"asked"`
	Ended time.Time `json:"ended,omitzero"`
	Kept  time.Time `json:"kept,omitzero"` // the chat's copy, until then
	// Users is who may use it, as its owner has set it since.
	Users string `json:"users,omitempty"`
	// Gone says that the hi app was removed since.
	Gone bool `json:"gone,omitempty"`
	chatAppLinks
}

type chatAppLinks struct {
	URL     string `json:"url,omitempty"`
	Dev     string `json:"dev,omitempty"`
	Channel string `json:"channel,omitempty"`
}

// chatMovedLinks are a hi app's addresses, for its owner.
func chatMovedLinks(config appConfig) chatAppLinks {
	links := chatAppLinks{Dev: appInternalURL(config.Name, appAddressDev)}
	if appPeerNameGuessed(config.Name, links.Dev) {
		links.Dev = ""
	}
	if state, ok := loadAppSlot(config.Name, appSlotProduction); ok {
		links.URL = state.URL
	}
	if slackIDPattern.MatchString(config.Channel) {
		links.Channel = homeChannelURL(config.Channel)
	}
	return links
}

func chatPromoteViewOf(app chatApp) *chatPromoteView {
	p := app.Promote
	if p == nil {
		return nil
	}
	view := &chatPromoteView{State: p.State, Name: p.Name, By: p.By, Step: p.Step, Why: p.Why, Asked: p.Asked, Ended: p.Ended}
	if !app.moved() {
		return view
	}
	if !p.Cleared {
		view.Kept = p.Ended.Add(chatPromoteKept)
	}
	if config, ok := chatMovedApp(app); ok {
		view.Name, view.chatAppLinks = config.Name, chatMovedLinks(config)
		view.Users = chatPromoteUsers(appUsersRuleFor(config, appSlotProduction))
	} else {
		view.Gone = true
	}
	return view
}

// toMoved sends a visit of the old address to the hi app.
func (a *chatApps) toMoved(w http.ResponseWriter, r *http.Request, config chatConfig, app chatApp) {
	w.Header().Set("Cache-Control", "no-store")
	view := chatPromoteViewOf(app)
	if !netExposePageLoad(r) && !netExposeFrameLoad(r) {
		replyJSON(w, http.StatusGone, map[string]string{"error": app.Name + " has another address now: load the page again"})
		return
	}
	if view.URL == "" {
		chatAppPage(w, config, http.StatusNotFound, "It moved", app.Name+" is a hi app now, and has no address at the moment.", false)
		return
	}
	http.Redirect(w, r, view.URL, http.StatusSeeOther)
}

// movedWords is a promotion for the lead.
func (a chatApp) movedWords(b io.Writer) {
	view := chatPromoteViewOf(a)
	switch {
	case view == nil:
	case view.Gone:
		fmt.Fprintf(b, "  It was made a hi app, %s, which was removed since. It can't be changed from here.\n", view.Name)
	case a.moved():
		fmt.Fprintf(b, "  It is a hi app now, %s, at %s. It isn't changed from this chat any more, but on its dev page%s, or by its lead in its Slack channel.\n", view.Name, firstNonEmpty(view.URL, "its own address"), map[bool]string{true: " (" + view.Dev + ")"}[view.Dev != ""])
	case a.leaving():
		fmt.Fprintf(b, "  It is being made a hi app now. Nothing can be changed until that is done.\n")
	case view.State == chatPromoteAsked:
		fmt.Fprintf(b, "  An admin was asked to make it a hi app, and hasn't answered.\n")
	}
}
