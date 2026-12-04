package cli

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slack-go/slack"
)

// appCreateTest is the org server's Slack bridge, with bob an approver,
// on a machine with the payments app, Olga (U07OWNER1) the admin page's
// admin, and the server's Slack app ready for apps. Jobs end as soon as
// they start, done.
func appCreateTest(t *testing.T) (*testServer, *fakeSlack, adminTest) {
	t.Helper()
	ts := liveFixture(t)
	fake := withSlack(t, ts)
	a := setupAdminTest(t)
	token, feed, make, invite := appServerSlackToken, appServerOpsFeed, appSlackMakeChannel, appSlackInvite
	every, greet, launch := appCreateWatchEvery, appCreateGreet, adminLaunch
	t.Cleanup(func() {
		appServerSlackToken, appServerOpsFeed, appSlackMakeChannel, appSlackInvite = token, feed, make, invite
		appCreateWatchEvery, appCreateGreet, adminLaunch = every, greet, launch
	})
	appServerSlackToken = func() (string, error) { return "xoxb-server", nil }
	// The server's ops channel, as the server's Slack app and the apps
	// see it.
	appServerOpsFeed = func() string { return "C0FEED" }
	ts.server.bridge().mu.Lock()
	ts.server.bridge().config.Channel = "C0FEED"
	ts.server.bridge().mu.Unlock()
	// The lead's default model, as OpenRouter keeps it.
	ids := appOpenRouterModelIDs
	t.Cleanup(func() { appOpenRouterModelIDs = ids })
	appOpenRouterModelIDs = func() ([]string, error) {
		return []string{"~openai/gpt-sol-latest", "anthropic/claude-opus-5.5", "openai/gpt-6.1-sol"}, nil
	}
	appSlackMakeChannel = func(token, name string, private bool, people []string) (string, error) {
		if name == "taken" {
			return "", errors.New("Slack has a channel #taken already")
		}
		return "C0" + strings.ToUpper(name), nil
	}
	appSlackInvite = func(string, string, []string) error { return nil }
	appCreateWatchEvery = 10 * time.Millisecond
	adminLaunch = func(job adminJob, hi string) error {
		a.mu.Lock()
		*a.jobs = append(*a.jobs, job)
		a.mu.Unlock()
		job.State, job.Ended = "done", time.Now().UTC()
		return saveAdminJob(job)
	}
	return ts, fake, a
}

// appCreateSubmission is the form, filled in.
func appCreateSubmission(user string, values map[string]slack.BlockAction) slack.InteractionCallback {
	var callback slack.InteractionCallback
	callback.Type = slack.InteractionTypeViewSubmission
	callback.User.ID = user
	callback.View.CallbackID = appCreateCallback
	state := &slack.ViewState{Values: map[string]map[string]slack.BlockAction{}}
	for block, action := range values {
		state.Values[block] = map[string]slack.BlockAction{block: action}
	}
	callback.View.State = state
	return callback
}

func appCreateValues(name string) map[string]slack.BlockAction {
	return map[string]slack.BlockAction{
		"name":    {Value: name},
		"kind":    {SelectedOption: slack.OptionBlockObject{Value: appCreateKindWeb}},
		"purpose": {Value: "Orders from  the shop,\nin one place"},
		"owners":  {SelectedUsers: []string{"U07OWNER1", "U07SAM"}},
		"model":   {Value: appDefaultLeadModel},
	}
}

func TestSlackCreateAppFormOpensForAdminsOnly(t *testing.T) {
	ts, fake, _ := appCreateTest(t)
	bridge := ts.server.bridge()
	// An approver: the form, with them as its first owner.
	if response := bridge.slashResponse(slack.SlashCommand{UserID: "UBOB", Text: "app create", TriggerID: "t1"}); response != nil {
		t.Fatalf("the command answered: %v", response)
	}
	// One of the admin page's admins who isn't an approver: the form too.
	if response := bridge.slashResponse(slack.SlashCommand{UserID: "U07OWNER1", Text: "app create", TriggerID: "t2"}); response != nil {
		t.Fatalf("the admin got: %v", response)
	}
	fake.mu.Lock()
	views := append([]slack.ModalViewRequest(nil), fake.views...)
	fake.mu.Unlock()
	if len(views) != 2 || views[0].CallbackID != appCreateCallback {
		t.Fatalf("views: %+v", views)
	}
	data, _ := json.Marshal(views[0].Blocks)
	for _, want := range []string{`"block_id":"name"`, `"block_id":"kind"`, `"block_id":"channel"`, `"initial_users":["UBOB"]`, appDefaultLeadModel, "No spend limit"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("the form is missing %s:\n%s", want, data)
		}
	}
	// Anyone else is told who creates apps.
	response := bridge.slashResponse(slack.SlashCommand{UserID: "USTRANGER", Text: "app create", TriggerID: "t3"})
	if text, _ := response["text"].(string); text != appCreateRefusal {
		t.Fatalf("a stranger got: %v", response)
	}
	if response := bridge.slashResponse(slack.SlashCommand{UserID: "UBOB", Text: "app"}); !strings.Contains(response["text"].(string), "/hi app create") {
		t.Fatalf("/hi app: %v", response)
	}
	// The Home tab: Create app for the people who may.
	bridge.publishHome("UBOB")
	bridge.publishHome("USTRANGER")
	if !strings.Contains(fake.home("UBOB"), appCreateAction) || strings.Contains(fake.home("USTRANGER"), appCreateAction) {
		t.Fatalf("homes:\n%s\n%s", fake.home("UBOB"), fake.home("USTRANGER"))
	}
	bridge.handleInteraction(click(appCreateAction, "create", "U07OWNER1"))
	fake.mu.Lock()
	opened := len(fake.views)
	fake.mu.Unlock()
	if opened != 3 {
		t.Fatalf("the Home tab's button opened %d forms", opened-2)
	}
}

func TestSlackRoutesHiAppToTheServer(t *testing.T) {
	router := &slackRouter{channels: map[string]string{"C07PAYMENTS": "payments"}}
	payload, _ := json.Marshal(map[string]any{"command": "/hi", "text": "app create", "channel_id": "C07PAYMENTS"})
	if app, _ := router.route(slackTestRequest("slash_commands", "e1", string(payload))); app != "" {
		t.Fatalf("/hi app create in payments' channel went to %s", app)
	}
	payload, _ = json.Marshal(map[string]any{"command": "/hi", "text": "dev", "channel_id": "C07PAYMENTS"})
	if app, _ := router.route(slackTestRequest("slash_commands", "e2", string(payload))); app != "payments" {
		t.Fatalf("/hi dev went to %q", app)
	}
}

func TestSlackCreateAppFormSaysWhatIsWrong(t *testing.T) {
	ts, _, _ := appCreateTest(t)
	bridge := ts.server.bridge()
	values := appCreateValues("Orders!")
	values["channel"] = slack.BlockAction{SelectedConversation: "C07PAYMENTS"}
	values["private"] = slack.BlockAction{SelectedOptions: []slack.OptionBlockObject{{Value: "private"}}}
	values["owners"] = slack.BlockAction{}
	values["model"] = slack.BlockAction{Value: "not a model"}
	response := bridge.appCreateSubmit(appCreateSubmission("UBOB", values))
	problems, _ := response["errors"].(map[string]string)
	if response["response_action"] != "errors" || len(problems) != 5 || !strings.Contains(problems["channel"], "payments app's channel") {
		t.Fatalf("response: %v", response)
	}
	for _, name := range []string{"payments", "admin", "app"} {
		response := bridge.appCreateSubmit(appCreateSubmission("UBOB", appCreateValues(name)))
		if problems, _ := response["errors"].(map[string]string); problems["name"] == "" {
			t.Fatalf("%s: %v", name, response)
		}
	}
	// The server's ops channel is every app's.
	values = appCreateValues("orders")
	values["channel"] = slack.BlockAction{SelectedConversation: "C0FEED"}
	if problems, _ := bridge.appCreateSubmit(appCreateSubmission("UBOB", values))["errors"].(map[string]string); !strings.Contains(problems["channel"], "ops channel") {
		t.Fatalf("the ops channel: %v", problems)
	}
	if problems, _ := bridge.appCreateSubmit(appCreateSubmission("USTRANGER", appCreateValues("orders")))["errors"].(map[string]string); problems["name"] != appCreateRefusal {
		t.Fatalf("a stranger: %v", problems)
	}
}

func TestSlackCreateAppMakesTheChannelAndTheApp(t *testing.T) {
	ts, fake, a := appCreateTest(t)
	var mu sync.Mutex
	var greeted []string
	appCreateGreet = func(name string, request appGreetRequest) (bool, error) {
		mu.Lock()
		defer mu.Unlock()
		greeted = append(greeted, name+" "+request.Thread+" "+request.Who)
		return true, nil
	}
	if response := ts.server.bridge().appCreateSubmit(appCreateSubmission("U07OWNER1", appCreateValues("orders"))); response != nil {
		t.Fatalf("response: %v", response)
	}
	eventually(t, ts, "the app is created", func() bool {
		_, updates, _, _ := fake.snapshot()
		for _, text := range updates {
			if strings.Contains(text, ":white_check_mark:") {
				return true
			}
		}
		return false
	})
	posts, updates, _, _ := fake.snapshot()
	if len(posts) == 0 || !strings.Contains(posts[len(posts)-1], "is creating the app *orders* here") {
		t.Fatalf("posts: %v", posts)
	}
	ts1 := strings.SplitN(posts[len(posts)-1], ":", 2)[0]
	if !strings.Contains(updates[ts1], "created the app *orders*") {
		t.Fatalf("updates: %v", updates)
	}
	// The job got the form's answers and the defaults.
	a.mu.Lock()
	jobs := append([]adminJob(nil), *a.jobs...)
	a.mu.Unlock()
	if len(jobs) != 1 || jobs[0].By != "Olga" {
		t.Fatalf("jobs: %+v", jobs)
	}
	answers, _, err := appAnswersFromFile("orders", jobs[0].Args[6])
	if err != nil {
		t.Fatal(err)
	}
	config := answers.appConfig
	if config.Channel != "C0ORDERS" || config.OpsChannel != "C0FEED" || !appUsesServerSlack(config) ||
		strings.Join(config.Owners, ",") != "U07OWNER1,U07SAM" || config.Purpose != "Orders from the shop, in one place" ||
		config.Members["lead"].Model != appDefaultLeadModel || answers.Empty || answers.Template != "" || answers.GitHub != "" {
		t.Fatalf("answers: %+v", answers)
	}
	eventually(t, ts, "the lead's hello", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(greeted) == 1 && greeted[0] == "orders "+ts1+" U07OWNER1"
	})
}

func TestSlackCreateAppSaysWhatFailed(t *testing.T) {
	ts, fake, _ := appCreateTest(t)
	// The channel can't be made: no app, the person hears why in a DM, and
	// the ops channel hears it too.
	if response := ts.server.bridge().appCreateSubmit(appCreateSubmission("U07OWNER1", appCreateValues("taken"))); response != nil {
		t.Fatalf("response: %v", response)
	}
	eventually(t, ts, "the failure is told", func() bool {
		posts, _, _, _ := fake.snapshot()
		told := map[bool]bool{}
		for _, post := range posts {
			if strings.Contains(post, ":warning:") && strings.Contains(post, "#taken already") {
				told[strings.Contains(post, "<@U07OWNER1> created the app")] = true
			}
		}
		return told[true] && told[false]
	})
	if _, err := loadApp("taken"); err == nil {
		t.Fatal("the app was made")
	}
}

func TestSlackCreateAppStepsTakeTheMachinesDefaults(t *testing.T) {
	form := appCreateForm{Name: "jobs", Kind: appCreateKindServer, Owners: []string{"UBOB"}, Model: "gpt-sol-latest"}
	byStep := func(steps []adminStepInput) map[string]adminStepInput {
		out := map[string]adminStepInput{}
		for _, step := range steps {
			out[step.Step] = step
		}
		return out
	}
	steps := byStep(appCreateSteps(form, adminNewMachine{Shared: []string{"openrouter", "claude"}, NetBird: true, Domain: "dev-jobs.corp.example", ChatGPT: true}))
	if steps["code"].Code.Kind != "empty" || steps["models"].OpenRouterFrom != "shared/openrouter" || steps["members"].ClaudeFrom != "shared/claude" ||
		steps["members"].ChatGPTSignIn != "machine" || steps["network"].NetBirdFrom != appNetBirdFromServer || steps["network"].Addresses != appAddressesDomain {
		t.Fatalf("steps: %+v", steps)
	}
	form.Kind = appCreateKindWeb
	steps = byStep(appCreateSteps(form, adminNewMachine{Claude: true}))
	if steps["code"].Code.Kind != "new" || steps["models"].OpenRouterFrom != "" || !steps["members"].ClaudeMachine || steps["members"].ChatGPTSignIn != "" ||
		steps["network"].NetBirdFrom != "later" || steps["network"].Addresses != appAddressesNetBird {
		t.Fatalf("steps: %+v", steps)
	}
}
