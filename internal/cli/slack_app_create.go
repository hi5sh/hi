package cli

// A new app from Slack (hi_app_from_slack.md, release 1): the server's
// admins and owner click Create app on @hi's Home tab, or type /hi app
// create, and fill in one form. hi answers the wizard's other steps with
// the defaults the admin page offers (the server's keys and sign-ins, its
// NetBird key and domain, no heartbeat, no spend limit, no Git), makes
// the channel or takes one @hi is in, and runs the admin page's Create
// job. @hi says how it goes in the app's channel, and the lead says hello
// there once it runs. What goes wrong is said in that thread and in the
// ops channel; the draft stays on the admin page, to fix and create again.

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/slack-go/slack"
)

const (
	// appCreateAction is the Home tab's Create app button.
	appCreateAction = "app_create"
	// appCreateCallback is the form's.
	appCreateCallback = "app_create"

	appCreateKindWeb    = "web"
	appCreateKindServer = "server"
)

// appCreateForm is what the form gives.
type appCreateForm struct {
	Name, Kind, Purpose, Channel, Model string
	Private                             bool
	Owners                              []string
}

// appCreateServerPurpose is said after the purpose of a server app, so its
// agents know: hi still asks / whether production answers (app_health.go).
const appCreateServerPurpose = "A server app with no web page: it answers / with its status only."

// appCreateWatchEvery is how often @hi looks at the job that creates the
// app, and appCreateWatchMost how long; appCreateGreetFor how long it
// tries to reach the new app's service for the lead's hello. Tests
// shorten them.
var (
	appCreateWatchEvery = 5 * time.Second
	appCreateWatchMost  = time.Hour
	appCreateGreetFor   = 10 * time.Minute
	appCreateGreetEvery = 10 * time.Second
)

// appCreateStart creates the app as the admin page's Create does; tests
// replace it.
var appCreateStart = func(name string, by adminPerson) (adminJob, error) {
	executable, err := adminExecutable()
	if err != nil {
		return adminJob{}, err
	}
	return (&adminServer{hi: executable, log: os.Stderr}).adminCreate(name, by)
}

// appCreateGreet asks the new app's service for the lead's hello; ok is
// false while the service isn't there yet. Tests replace it.
var appCreateGreet = func(name string, request appGreetRequest) (bool, error) {
	return appHostCall(name, "/greet", request, &struct{}{})
}

// appCreator is the person who may create apps from Slack, as the draft
// and the job name them: one of the admin page's admins or its owner, by
// member ID or email, or one of the server's approvers.
func (b *slackBridge) appCreator(slackUser string) (adminPerson, bool) {
	email := b.homeEmail(slackUser)
	if config, ok := loadAdminConfig(); ok {
		for _, admin := range config.Admins {
			if admin.Slack != "" && admin.Slack == slackUser || admin.Email != "" && strings.EqualFold(admin.Email, email) {
				person := admin
				person.Slack, person.Email = slackUser, firstNonEmpty(admin.Email, email)
				return person, true
			}
		}
	}
	if name, ok := b.approver(slackUser); ok {
		return adminPerson{Name: name, Slack: slackUser, Email: email}, true
	}
	return adminPerson{}, false
}

// appCreateRefusal is what someone who may not create apps is told.
const appCreateRefusal = "Only the server's admins create apps. Ask your IT team."

// appCommand is /hi app …: create opens the form.
func (b *slackBridge) appCommand(command slack.SlashCommand, words []string) map[string]any {
	respond := func(text string) map[string]any {
		return map[string]any{"response_type": "ephemeral", "text": text}
	}
	if len(words) == 0 || words[0] != "create" || len(words) > 1 {
		return respond("`/hi app create` opens the form for a new app.")
	}
	if _, ok := b.appCreator(command.UserID); !ok {
		b.server.audit("slack:"+command.UserID, "refused command", "/hi "+command.Text, "not an admin")
		return respond(appCreateRefusal)
	}
	if _, err := b.api.OpenView(command.TriggerID, appCreateView(command.UserID)); err != nil {
		fmt.Fprintf(b.server.log, "slack: the Create app form: %v\n", err)
		return respond("Slack didn't open the form: " + err.Error())
	}
	return nil
}

// appCreateOpen opens the form from the Home tab's button.
func (b *slackBridge) appCreateOpen(callback slack.InteractionCallback) {
	if _, ok := b.appCreator(callback.User.ID); !ok {
		b.server.audit("slack:"+callback.User.ID, "refused action", appCreateAction, "not an admin")
		b.appCreateTell(callback.User.ID, "", appCreateRefusal)
		return
	}
	if _, err := b.api.OpenView(callback.TriggerID, appCreateView(callback.User.ID)); err != nil {
		fmt.Fprintf(b.server.log, "slack: the Create app form: %v\n", err)
		b.appCreateTell(callback.User.ID, "", "Slack didn't open the form: "+err.Error())
	}
}

// appCreateView is the form. Its block IDs are the fields' names, which
// its errors name too.
func appCreateView(creator string) slack.ModalViewRequest {
	option := func(value, text, description string) *slack.OptionBlockObject {
		var about *slack.TextBlockObject
		if description != "" {
			about = slackPlain(description)
		}
		return slack.NewOptionBlockObject(value, slackPlain(text), about)
	}
	name := slack.NewPlainTextInputBlockElement(slackPlain("orders"), "name")
	web := option(appCreateKindWeb, "Web app", "Pages people open, with a server and a database")
	kind := slack.NewRadioButtonsBlockElement("kind", web,
		option(appCreateKindServer, "Server app", "No web page: a service, an integration, or jobs that run on their own"))
	kind.InitialOption = web
	purpose := slack.NewPlainTextInputBlockElement(slackPlain("For example: the finance team tracks supplier payments"), "purpose")
	purpose.Multiline = true
	channel := slack.NewOptionsSelectBlockElement(slack.OptTypeConversations, slackPlain("A new channel"), "channel")
	channel.Filter = &slack.SelectBlockElementFilter{Include: []string{"public", "private"}, ExcludeExternalSharedChannels: true, ExcludeBotUsers: true}
	private := slack.NewCheckboxGroupsBlockElement("private", option("private", "Make the new channel private", ""))
	owners := slack.NewOptionsMultiSelectBlockElement(slack.MultiOptTypeUser, slackPlain("People"), "owners").WithInitialUsers(creator)
	model := slack.NewPlainTextInputBlockElement(slackPlain(appDefaultLeadModel), "model")
	model.InitialValue = appDefaultLeadModel
	blocks := []slack.Block{
		slack.NewInputBlock("name", slackPlain("Name"), slackPlain("Lowercase letters, digits and dashes, up to 20."), name),
		slack.NewInputBlock("kind", slackPlain("Kind"), nil, kind),
		slack.NewInputBlock("purpose", slackPlain("What it is for"), slackPlain("The agents read this first."), purpose).WithOptional(true),
		slack.NewInputBlock("channel", slackPlain("Channel"), slackPlain("Empty: hi makes #<name>. Or pick a channel, and type /invite @hi there first."), channel).WithOptional(true),
		slack.NewInputBlock("private", slackPlain("Private"), nil, private).WithOptional(true),
		slack.NewInputBlock("owners", slackPlain("Owners"), slackPlain("Owners build the app and decide what goes to production."), owners),
		slack.NewInputBlock("model", slackPlain("Lead's model"), slackPlain("An OpenRouter model."), model),
		slack.NewContextBlock("defaults", slackPlain("Uses the server's keys. No spend limit. Addresses on the server's network. Change these later on the admin page.")),
	}
	return slack.ModalViewRequest{
		Type:       slack.VTModal,
		CallbackID: appCreateCallback,
		Title:      slackPlain("Create app"),
		Submit:     slackPlain("Create"),
		Close:      slackPlain("Cancel"),
		Blocks:     slack.Blocks{BlockSet: blocks},
	}
}

// appCreateFormOf reads the submitted form.
func appCreateFormOf(state *slack.ViewState) appCreateForm {
	var form appCreateForm
	if state == nil {
		return form
	}
	value := func(block string) slack.BlockAction {
		return state.Values[block][block]
	}
	form.Name = strings.ToLower(strings.TrimSpace(value("name").Value))
	form.Kind = firstNonEmpty(value("kind").SelectedOption.Value, appCreateKindWeb)
	form.Purpose = strings.Join(strings.Fields(value("purpose").Value), " ")
	form.Channel = value("channel").SelectedConversation
	form.Private = len(value("private").SelectedOptions) > 0
	form.Owners = slices.Compact(slices.Sorted(slices.Values(value("owners").SelectedUsers)))
	form.Model = strings.TrimSpace(value("model").Value)
	return form
}

// appCreateSubmit checks the form while Slack waits, which must be quick:
// what is wrong goes back to its field, and the form stays open. A form
// that passes closes, and the app is made in the background.
func (b *slackBridge) appCreateSubmit(callback slack.InteractionCallback) map[string]any {
	person, ok := b.appCreator(callback.User.ID)
	form := appCreateFormOf(callback.View.State)
	problems := map[string]string{}
	switch {
	case !ok:
		problems["name"] = appCreateRefusal
	default:
		if err := adminNewNameProblem(form.Name); err != nil {
			problems["name"] = err.Error()
		} else if _, err := loadAdminDraft(form.Name); err == nil {
			problems["name"] = fmt.Sprintf("A new app named %s is under way on the admin page already: carry on with it there (New app), or discard it.", form.Name)
		}
	}
	if form.Channel != "" {
		switch other := appChannelApp(form.Channel, ""); {
		case other != "":
			problems["channel"] = fmt.Sprintf("That's the %s app's channel. Pick another, or leave it empty for a new one.", other)
		case form.Channel == b.opsFeed():
			problems["channel"] = "That's the server's ops channel, every app's. Pick another, or leave it empty for a new one."
		default:
			if token, err := appServerSlackToken(); err != nil {
				problems["channel"] = err.Error()
			} else if _, err := appCheckChannel(appServerBotHandle, token, form.Channel); err != nil {
				problems["channel"] = err.Error()
			}
		}
		if form.Private {
			problems["private"] = "This is for a new channel. The channel you picked stays as it is."
		}
	}
	if len(form.Owners) == 0 {
		problems["owners"] = "Pick at least one owner."
	}
	if !agentModelName.MatchString(form.Model) {
		problems["model"] = fmt.Sprintf("That isn't a model's name, such as %s.", appDefaultLeadModel)
	}
	if len(problems) > 0 {
		return map[string]any{"response_action": "errors", "errors": problems}
	}
	b.server.audit("slack:"+callback.User.ID, "create app", form.Name, "from Slack")
	go b.appCreateRun(form, person)
	return nil
}

// appCreateTell writes to the person in @hi's DM, or in a thread of a
// channel.
func (b *slackBridge) appCreateTell(channel, thread, text string) {
	options := []slack.MsgOption{slack.MsgOptionText(text, false), slack.MsgOptionDisableLinkUnfurl()}
	if thread != "" {
		options = append(options, slack.MsgOptionTS(thread))
	}
	b.enqueue(func() {
		if _, _, err := b.api.PostMessage(channel, options...); err != nil {
			fmt.Fprintf(b.server.log, "slack: creating an app: %v\n", err)
		}
	})
}

// appCreateRun makes the app: the draft with the form's answers and the
// defaults, the channel, then the admin page's Create job, which it
// watches. It runs in the background.
func (b *slackBridge) appCreateRun(form appCreateForm, person adminPerson) {
	name := form.Name
	channel, ts := "", ""
	// failed says what went wrong in the progress message, or in the
	// person's DM before there is one, and in the ops channel.
	failed := func(err error) {
		fmt.Fprintf(b.server.log, "slack: creating app %s: %v\n", name, err)
		text := fmt.Sprintf(":warning: *%s* wasn't created: %s", name, slackEscape(err.Error()))
		if _, draftErr := loadAdminDraft(name); draftErr == nil {
			text += "\nIts draft is on the admin page, under New app: fix it there and press Create, or discard it."
		}
		if ts != "" {
			b.enqueue(func() {
				if _, _, _, err := b.api.UpdateMessage(channel, ts, slack.MsgOptionText(text, false)); err != nil {
					fmt.Fprintf(b.server.log, "slack: %v\n", err)
				}
			})
		} else {
			b.appCreateTell(person.Slack, "", text)
		}
		if ops := b.opsFeed(); ops != "" {
			b.appCreateTell(ops, "", fmt.Sprintf(":warning: <@%s> created the app *%s* from Slack, and it failed: %s", person.Slack, name, slackEscape(err.Error())))
		}
	}
	draft, err := adminStartDraft(name, "", person.Name, nil)
	if err != nil {
		failed(err)
		return
	}
	if !appUsesServerSlack(draft.Answers.appConfig) {
		failed(errors.New("the server's Slack app isn't ready for apps: Server → Slack on the admin page"))
		return
	}
	purpose := form.Purpose
	if form.Kind == appCreateKindServer {
		purpose = strings.TrimSpace(strings.TrimRight(purpose, ".") + ". " + appCreateServerPurpose)
		purpose = strings.TrimPrefix(purpose, ". ")
	}
	if _, err := adminChangeDraft(name, func(draft *adminDraft) error {
		draft.Answers.Purpose = purpose
		return nil
	}); err != nil {
		failed(err)
		return
	}
	if form.Channel == "" {
		if draft, err = adminMakeDraftChannels(name, "", "", form.Private, true, person); err != nil {
			failed(fmt.Errorf("the channel: %w", err))
			return
		}
	} else if draft, err = adminSaveStep(adminStepInput{Name: name, Step: "channel", Channel: form.Channel}); err != nil {
		failed(fmt.Errorf("the channel: %w", err))
		return
	}
	channel = draft.Answers.Channel
	// The progress message, in the app's channel from now on.
	_, ts, err = b.api.PostMessage(channel, slack.MsgOptionText(fmt.Sprintf(":hourglass_flowing_sand: <@%s> is creating the app *%s* here. Its lead answers in a few minutes.", person.Slack, name), false))
	if err != nil {
		fmt.Fprintf(b.server.log, "slack: creating app %s: %v\n", name, err)
		ts = ""
	}
	for _, step := range appCreateSteps(form, adminNewMachineOf(name)) {
		if _, err := adminSaveStep(step); err != nil {
			failed(fmt.Errorf("%s: %w", appCreateStepWords[step.Step], err))
			return
		}
	}
	job, err := appCreateStart(name, person)
	if err != nil {
		failed(err)
		return
	}
	if err := appCreateWatch(job.ID); err != nil {
		failed(err)
		return
	}
	if ts != "" {
		text := fmt.Sprintf(":white_check_mark: <@%s> created the app *%s*. Write to @hi here to talk to its lead; `/hi dev` here opens its dev page.", person.Slack, name)
		b.enqueue(func() {
			if _, _, _, err := b.api.UpdateMessage(channel, ts, slack.MsgOptionText(text, false)); err != nil {
				fmt.Fprintf(b.server.log, "slack: %v\n", err)
			}
		})
		appCreateHello(name, appGreetRequest{Thread: ts, Who: person.Slack}, b.server.log)
	}
}

// appCreateStepWords name the steps in what @hi says.
var appCreateStepWords = map[string]string{
	"people": "the owners", "members": "the agents", "models": "the models' key", "code": "the project",
	"network": "the network", "heartbeats": "the heartbeat",
}

// appCreateSteps are the wizard's steps after the channel, as the form
// and this machine answer them: the defaults the admin page offers.
func appCreateSteps(form appCreateForm, machine adminNewMachine) []adminStepInput {
	name := form.Name
	members := adminStepInput{Name: name, Step: "members", Members: map[string]appMember{"lead": {Agent: "hermes", Model: form.Model}}}
	// Codex reviews on this machine's ChatGPT sign-in; Claude codes with
	// the shared key named claude, else this machine's sign-in.
	if machine.ChatGPT {
		members.ChatGPTSignIn = "machine"
	}
	if slices.Contains(machine.Shared, "claude") {
		members.ClaudeFrom = "shared/claude"
	} else {
		members.ClaudeMachine = machine.Claude
	}
	models := adminStepInput{Name: name, Step: "models"}
	if slices.Contains(machine.Shared, "openrouter") {
		models.OpenRouterFrom = "shared/openrouter"
	}
	code := adminStepInput{Name: name, Step: "code", Code: adminDraftCode{Kind: "new"}}
	if form.Kind == appCreateKindServer {
		code.Code.Kind = "empty"
	}
	network := adminStepInput{Name: name, Step: "network", NetBirdFrom: "later", Addresses: appAddressesNetBird}
	if machine.NetBird {
		network.NetBirdFrom = appNetBirdFromServer
	}
	if machine.Domain != "" {
		network.Addresses = appAddressesDomain
	}
	return []adminStepInput{
		{Name: name, Step: "people", Owners: form.Owners},
		members, models, code, network,
		{Name: name, Step: "heartbeats"},
	}
}

// appCreateWatch waits for the job that creates the app, and says why it
// failed.
func appCreateWatch(id string) error {
	for start := time.Now(); time.Since(start) < appCreateWatchMost; time.Sleep(appCreateWatchEvery) {
		job, err := loadAdminJob(id)
		if err != nil {
			return err
		}
		if job.State == "running" && time.Since(job.Started) > 10*time.Second && !adminJobAlive(job.ID) {
			// Read again: it may have ended just now.
			if job, err = loadAdminJob(id); err == nil && job.State == "running" {
				return errors.New("its job stopped without saying how it ended; the admin page's Jobs has its output")
			}
		}
		switch job.State {
		case "done":
			return nil
		case "failed":
			why := job.Error
			if last := appCreateJobLastLine(id); last != "" {
				why = last
			}
			return fmt.Errorf("%s (the admin page's Jobs has its output)", firstNonEmpty(why, "its job failed"))
		}
	}
	return errors.New("its job is still running after an hour; the admin page's Jobs has its output")
}

// appCreateJobLastLine is the job's last line of output, which says what
// went wrong.
func appCreateJobLastLine(id string) string {
	output, _ := adminJobOutput(id, -1)
	lines := strings.Split(strings.TrimSpace(output), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return strings.TrimPrefix(line, "hi: ")
		}
	}
	return ""
}

// appCreateHello asks the new app's service for the lead's hello, once
// the service is there, in the background.
func appCreateHello(name string, request appGreetRequest, log interface{ Write([]byte) (int, error) }) {
	go func() {
		for start := time.Now(); time.Since(start) < appCreateGreetFor; time.Sleep(appCreateGreetEvery) {
			ok, err := appCreateGreet(name, request)
			if !ok {
				continue
			}
			if err != nil {
				fmt.Fprintf(log, "slack: app %s's hello: %v\n", name, err)
			}
			return
		}
		fmt.Fprintf(log, "slack: app %s's service didn't start within %s, so its lead said no hello\n", name, appCreateGreetFor)
	}()
}
