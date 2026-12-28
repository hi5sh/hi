package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slack-go/slack"
)

// chatPromoteWorld is a chat with apps on a machine that makes hi apps: a
// new app's job is hi app new itself, and its start is the test's.
type chatPromoteWorld struct {
	*chatAppsWorld
	ts    *testServer
	fake  *fakeSlack
	admin adminTest
	// starts is hi app up; the app answers when it returns nil.
	starts func(name string) error
	made   []string // the channels that hi made
}

func newChatPromoteWorld(t *testing.T) *chatPromoteWorld {
	t.Helper()
	ts, fake, a := appCreateTest(t)
	dir := os.Getenv("HI_ADMIN_DIR")
	w := &chatPromoteWorld{chatAppsWorld: newChatAppsWorld(t), ts: ts, fake: fake, admin: a}
	t.Setenv("HI_ADMIN_DIR", dir)
	if err := saveAdminConfig(adminConfig{Reach: adminReachLocal, Admins: []adminPerson{{Name: "Anna", Slack: "U0ANNA0001", Added: time.Now()}}}); err != nil {
		t.Fatal(err)
	}
	w.starts = func(name string) error { return chatPromoteAnswers(name) }
	appOpenRouterModelIDs = func() ([]string, error) {
		return []string{"~openai/gpt-sol-latest", chatCoderStart("claude").Member.Model, chatCoderStart("codex").Member.Model}, nil
	}
	make := appSlackMakeChannel
	appSlackMakeChannel = func(token, name string, private bool, people []string) (string, error) {
		w.made = append(w.made, name)
		return make(token, name, private, people)
	}
	look, ready, coder := chatPromoteLook, chatPromoteReady, chatHi
	chatPromoteLook, chatPromoteReady = 5*time.Millisecond, 5*time.Second
	chatHi = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		if args[0] != "app" {
			return coder(ctx, dir, args...)
		}
		code, out, errs := runHi(args...)
		if code != 0 {
			return []byte(out + errs), errors.New("exit status 1")
		}
		return []byte(out), nil
	}
	t.Cleanup(func() { w.leaves(); chatPromoteLook, chatPromoteReady, chatHi = look, ready, coder })
	adminLaunch = func(job adminJob, hi string) error {
		go func() {
			job.State = "done"
			if code, out, errs := runHi(job.Args...); code != 0 {
				job.State, job.Error = "failed", strings.TrimSpace(out+errs)
				os.WriteFile(adminJobLogPath(job.ID), []byte(job.Error+"\n"), 0o600)
			} else if err := w.starts(job.App); err != nil {
				job.State, job.Error = "failed", err.Error()
				os.WriteFile(adminJobLogPath(job.ID), []byte("hi: "+job.Error+"\n"), 0o600)
			} else {
				os.Remove(adminDraftPath(job.App))
			}
			job.Ended = time.Now().UTC()
			saveAdminJob(job)
		}()
		return nil
	}
	return w
}

// chatPromoteAnswers is production, up.
func chatPromoteAnswers(name string) error {
	versions, err := loadAppVersions(name)
	if err != nil {
		return err
	}
	release, _ := versions.release(1)
	return saveAppSlot(name, appPreview{Slot: appSlotProduction, URL: "https://" + name + ".corp.example", Commit: release.Commit})
}

func (w *chatPromoteWorld) promotes(c *chatTester, id string, more map[string]any) error {
	ask := map[string]any{"name": "loans", "purpose": "Who has what", "data": true, "coder": "claude", "who": "team"}
	for key, value := range more {
		ask[key] = value
	}
	return c.do("POST", "/api/apps/"+id+"/promote", ask, nil)
}

func (w *chatPromoteWorld) promoted(c *chatTester, id, state string) *chatPromoteView {
	w.t.Helper()
	var view *chatPromoteView
	for range 1500 {
		if view = w.view(c, id).Promote; view != nil && view.State == state {
			return view
		}
		time.Sleep(10 * time.Millisecond)
	}
	w.t.Fatalf("the promotion isn't %s: %+v\n%s", state, view, w.log)
	return nil
}

// An admin's app becomes a hi app through hi app's own creation: with its
// history, its data and v1, and with no word of the chat.
func TestChatAppBecomesAHiApp(t *testing.T) {
	w := newChatPromoteWorld(t)
	c := w.login("U0ANNA0001")
	question := chatQuestion("run0000001", chatTestModel, "My secret word is zebrafish.")
	if _, err := c.chatClient.ask(t.Context(), question, func(chatEvent) {}); err != nil {
		t.Fatal(err)
	}
	app := w.chatAppsWorld.made(c, "Demo loans")
	v := w.opens(c, app.ID)
	if response, _ := v.ask("POST", "/notes", "a drill"); response.StatusCode != http.StatusOK {
		t.Fatal(response.Status)
	}
	var form chatPromoteForm
	if err := c.do("GET", "/api/apps/"+app.ID+"/promote", nil, &form); err != nil {
		t.Fatal(err)
	}
	if !form.May || form.Name != "demo-loans" || form.Problem != "" || form.Bytes == 0 || !strings.Contains(form.Brief, "A list of Demo loans.") {
		t.Fatalf("%+v", form)
	}
	// The ops channel is no app's.
	if len(form.Channels) != 1 || form.Channels[0].ID != "C0LOANS" {
		t.Fatalf("%+v", form.Channels)
	}
	if err := w.promotes(c, app.ID, map[string]any{"channel": "C0FEED"}); err == nil {
		t.Fatal("the ops channel was taken")
	}
	if err := w.promotes(c, app.ID, map[string]any{"name": "payments"}); err == nil {
		t.Fatal("another app's name was taken")
	}
	for _, bad := range []map[string]any{{"who": ""}, {"who": "off"}, {"who": "anyone"}, {"who": "chosen"}, {"who": "chosen", "chosen": []string{"@nobody"}}, {"who": "chosen", "chosen": []string{"U0NOBODY00"}}} {
		if err := w.promotes(c, app.ID, bad); err == nil || w.view(c, app.ID).Promote != nil {
			t.Fatal("it was taken without saying who needs access:", bad, err)
		}
	}
	if err := w.promotes(c, app.ID, nil); err != nil {
		t.Fatal(err)
	}
	view := w.promoted(c, app.ID, chatPromoteMoved)
	// An admin's own is told to the ops channel too, with nothing to answer.
	// The word that it's done comes a moment after its state.
	chatEventually(t, "a word in the ops channel", func() bool { return strings.Contains(w.slack.told("C0FEED"), "is a hi app now") })
	if told := w.slack.told("C0FEED"); !strings.Contains(told, "<@U0ANNA0001> makes *Demo loans*, an app from Chat, the hi app `loans`") || strings.Contains(told, chatPromoteYes) ||
		!strings.Contains(told, "Who needs access: its owner.") || !strings.Contains(told, "changed 1700000000.000100: :package: *Demo loans* from Chat is a hi app now: https://loans.corp.example\n<@U0ANNA0001> is its owner. Who can use it: its owner.") {
		t.Fatal(told)
	}
	if view.URL != "https://loans.corp.example" || view.Gone || view.By != "Anna" {
		t.Fatalf("%+v", view)
	}

	config, err := loadApp("loans")
	if err != nil {
		t.Fatal(err)
	}
	if config.FromChat == nil || config.FromChat.ID != app.ID || config.Channel != "C0LOANS" || config.Purpose != "Who has what" || appLevel(config, "U0ANNA0001") != appLevelOwner {
		t.Fatalf("%+v %+v", config.FromChat, config)
	}
	// Its address asks for a sign-in, on Stage too: the data is there as well.
	for _, slot := range []string{appSlotProduction, appSlotPreview} {
		if rule := appUsersRuleFor(config, slot); rule == nil || rule.Who != appUsersApp {
			t.Fatalf("%s is open: %+v", slot, config.Users)
		}
	}
	if coder := config.Members["coder"]; coder.Agent != "claude" || appProvider(coder) != appProviderOpenRouter {
		t.Fatalf("the coder: %+v", coder)
	}
	repo := filepath.Join(appDir("loans"), "repo")
	versions, _ := loadAppVersions("loans")
	release, ok := versions.release(1)
	head := boxGit(repo, "rev-parse", "HEAD")
	if !ok || versions.Production != 1 || release.Commit != head || release.Approval == nil || release.Approval.Name != "Anna" ||
		boxGit(repo, "rev-parse", appProductionBranch) != head || boxGit(repo, "rev-parse", appReleaseTag(1)+"^{commit}") != head {
		t.Fatalf("%+v at %s", versions, head)
	}
	if got := chatTestRead(filepath.Join(repo, "page.txt")); got != "page of Demo loans" {
		t.Fatalf("the project: %q", got)
	}
	if log := boxGit(repo, "log", "--format=%s"); !strings.Contains(log, "First") || !strings.HasPrefix(log, "Make Demo loans a hi app") {
		t.Fatal(log)
	}
	if status := boxGit(repo, "status", "--porcelain"); status != "" || boxGit(repo, "remote") != "" {
		t.Fatalf("not clean: %s", status)
	}
	rules := chatTestRead(filepath.Join(repo, "AGENTS.md"))
	if strings.Contains(rules, chatRulesHead) || !strings.Contains(rules, strings.TrimSpace(appAgentsFile)) {
		t.Fatal(rules)
	}
	if got := chatTestRead(filepath.Join(appSlotDataDir("loans", appSlotProduction), "notes.txt")); got != "a drill" {
		t.Fatalf("its data: %q", got)
	}
	// Nothing of the chat is in the new app.
	filepath.WalkDir(appDir("loans"), func(path string, entry os.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if data, _ := os.ReadFile(path); strings.Contains(string(data), "zebrafish") {
				t.Errorf("%s has a word from the chat", path)
			}
		}
		return nil
	})

	// The old address leads to the new one; nothing is changed here now.
	response, _ := v.ask("GET", "/", "", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "document", "Accept", "text/html")
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != view.URL {
		t.Fatal(response.Status, response.Header)
	}
	if err := c.do("POST", "/api/apps/"+app.ID+"/change", map[string]any{"chat": chatTestChat, "brief": "More."}, nil); err == nil {
		t.Fatal("it was changed in the chat")
	}
	if err := w.promotes(c, app.ID, map[string]any{"name": "loans-2"}); err == nil {
		t.Fatal("it was promoted twice")
	}
	// Two weeks later its files here are gone, and the link still leads on.
	w.s.apps.clearMoved(time.Now().Add(chatPromoteKept / 2))
	if !fileExists(chatAppData(c.person, app.ID)) {
		t.Fatal("the chat's copy is gone early")
	}
	w.s.apps.clearMoved(time.Now().Add(chatPromoteKept + time.Hour))
	if fileExists(chatAppData(c.person, app.ID)) || fileExists(chatAppRepo(c.person, app.ID)) || w.view(c, app.ID).Promote.URL != view.URL {
		t.Fatal("the chat's copy")
	}
}

// Someone else asks; only an admin's click makes it.
func TestChatPromoteAsksAnAdmin(t *testing.T) {
	w := newChatPromoteWorld(t)
	c := w.login("U0BOB00001")
	app := w.chatAppsWorld.made(c, "Demo loans")
	if err := w.promotes(c, app.ID, map[string]any{"channel": "C0LOANS"}); err != nil {
		t.Fatal(err)
	}
	if view := w.view(c, app.ID).Promote; view == nil || view.State != chatPromoteAsked {
		t.Fatalf("%+v", view)
	}
	asked := w.slack.told("C0FEED")
	for _, want := range []string{"<@U0BOB00001>", "`loans`", "<#C0LOANS>", "[Create|" + chatPromoteYes + "|" + app.ID + ":", "[No|" + chatPromoteNo} {
		if !strings.Contains(asked, want) {
			t.Fatalf("%s isn't in %s", want, asked)
		}
	}
	bridge := w.ts.server.bridge()
	// The buttons as they are now, and one that is kept from before.
	answer := func(action, who string) slack.InteractionCallback {
		value := app.ID
		if p := mustApp(t, app.ID).Promote; p != nil {
			value += ":" + p.Ask
		}
		return click(action, value, who)
	}
	old := answer(chatPromoteYes, "U0ANNA0001")
	w.s.apps.moves()
	bridge.handleInteraction(answer(chatPromoteYes, "U0BOB00001")) // not an admin
	if view := w.view(c, app.ID).Promote; view.State != chatPromoteAsked {
		t.Fatalf("%+v", view)
	}
	bridge.handleInteraction(answer(chatPromoteNo, "U0ANNA0001"))
	if view := w.view(c, app.ID).Promote; view.State != chatPromoteRefused || view.By != "Anna" {
		t.Fatalf("%+v", view)
	}
	// A no can't be turned by an old button; asking again can.
	bridge.handleInteraction(answer(chatPromoteYes, "U0ANNA0001"))
	if view := w.view(c, app.ID).Promote; view.State != chatPromoteRefused {
		t.Fatalf("%+v", view)
	}
	if err := w.promotes(c, app.ID, map[string]any{"channel": "C0LOANS"}); err != nil {
		t.Fatal(err)
	}
	if err := c.do("DELETE", "/api/apps/"+app.ID+"/promote", nil, nil); err != nil || w.view(c, app.ID).Promote != nil {
		t.Fatal("taken back", err)
	}
	var found struct{ Found []appUsersFound }
	if err := c.do("GET", "/api/apps/"+app.ID+"/promote/find?q=ann", nil, &found); err != nil || len(found.Found) != 1 || found.Found[0].Pick != "U0ANNA0001" {
		t.Fatalf("%+v %v", found, err)
	}
	if err := w.promotes(c, app.ID, map[string]any{"channel": "C0LOANS", "data": false, "who": "chosen", "chosen": []string{"@sales", "U0ANNA0001"}}); err != nil {
		t.Fatal(err)
	}
	// The first question's buttons are no answer to this one.
	for _, late := range []slack.InteractionCallback{old, click(chatPromoteYes, app.ID, "U0ANNA0001"), click(chatPromoteNo, old.ActionCallback.BlockActions[0].Value, "U0ANNA0001")} {
		if bridge.handleInteraction(late); mustApp(t, app.ID).Promote.State != chatPromoteAsked {
			t.Fatalf("an old button changed the new request: %+v", mustApp(t, app.ID).Promote)
		}
	}
	bridge.handleInteraction(answer(chatPromoteYes, "U0ANNA0001"))
	w.s.apps.moves() // the service's next look
	w.promoted(c, app.ID, chatPromoteMoved)
	config, err := loadApp("loans")
	if err != nil || appLevel(config, "U0BOB00001") != appLevelOwner || appLevel(config, "U0ANNA0001") != appLevelNone || config.Channel != "C0LOANS" || len(w.made) != 0 {
		t.Fatalf("%v %+v %v", err, config, w.made)
	}
	if rule := appUsersRuleFor(config, appSlotProduction); rule == nil || rule.Who != appUsersChosen || !rule.names("U0ANNA0001") || !slices.Equal(rule.Groups, []string{"sales"}) {
		t.Fatalf("%+v", config.Users)
	}
	if rule := appUsersRuleFor(config, appSlotPreview); rule == nil || rule.Who != appUsersApp {
		t.Fatalf("Stage: %+v", config.Users)
	}
	chatEventually(t, "a word in the ops channel", func() bool { return strings.Contains(w.slack.told("C0FEED"), "Who can use it:") })
	if told := w.slack.told("C0FEED"); !strings.Contains(told, "Who needs access: its owner, @sales and Anna") || !strings.Contains(told, "Who can use it: its owner, @sales and Anna.") {
		t.Fatal(told)
	}
	if view := w.view(c, app.ID).Promote; view.Users != "its owner, @sales and Anna" {
		t.Fatalf("%+v", view)
	}
	if fileExists(filepath.Join(appSlotDataDir("loans", appSlotProduction), "notes.txt")) {
		t.Fatal("its data went along")
	}
}

// Slack doesn't show a guest who else is there, and neither does the form.
func TestChatPromoteFindIsntForGuests(t *testing.T) {
	w := newChatPromoteWorld(t)
	c := w.login("U0ANNA0001")
	app := w.chatAppsWorld.made(c, "Demo loans")
	w.slack.mu.Lock()
	w.slack.guests["U0ANNA0001"] = true
	w.slack.mu.Unlock()
	if err := w.s.apps.book.read(); err != nil {
		t.Fatal(err)
	}
	if found, err := w.s.apps.promoteFind(mustPerson(t, mustApp(t, app.ID).Person), "bo"); err == nil {
		t.Fatalf("a guest saw %+v", found)
	}
}

// When the new app doesn't start, it is taken away, and the one in the chat
// is as it was. Another try takes the channel that was made.
func TestChatPromoteFailsWhole(t *testing.T) {
	w := newChatPromoteWorld(t)
	c := w.login("U0ANNA0001")
	app := w.chatAppsWorld.made(c, "Demo loans")
	v := w.opens(c, app.ID)
	v.ask("POST", "/notes", "a drill")
	w.starts = func(string) error { return errors.New("no room on the disk") }
	if err := w.promotes(c, app.ID, nil); err != nil {
		t.Fatal(err)
	}
	view := w.promoted(c, app.ID, chatPromoteFailed)
	if !strings.Contains(view.Why, "no room on the disk") {
		t.Fatalf("%+v", view)
	}
	if _, err := loadApp("loans"); err == nil {
		t.Fatal("the new app is still there")
	}
	if fileExists(adminDraftPath("loans")) {
		t.Fatal("its draft is still there")
	}
	if _, body := v.ask("GET", "/notes", ""); body != "a drill" {
		t.Fatalf("the app in the chat: %q", body)
	}
	w.starts = func(name string) error { return chatPromoteAnswers(name) }
	if err := w.promotes(c, app.ID, nil); err != nil {
		t.Fatal(err)
	}
	w.promoted(c, app.ID, chatPromoteMoved)
	if !slices.Equal(w.made, []string{"loans"}) {
		t.Fatalf("channels: %v", w.made)
	}
}

// The service is restarted in the middle: the move goes on, once.
func TestChatPromoteGoesOnAfterARestart(t *testing.T) {
	w := newChatPromoteWorld(t)
	c := w.login("U0ANNA0001")
	app := w.chatAppsWorld.made(c, "Demo loans")
	began, goOn := make(chan struct{}), make(chan struct{})
	w.starts = func(name string) error { close(began); <-goOn; return chatPromoteAnswers(name) }
	if err := w.promotes(c, app.ID, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-began:
	case <-time.After(20 * time.Second):
		t.Fatalf("it didn't begin: %+v", w.view(c, app.ID).Promote)
	}
	w.leaves()
	if view := w.view(c, app.ID).Promote; view.State != chatPromoteMoving {
		t.Fatalf("%+v", view)
	}
	// Nothing is done with it meanwhile, and it isn't deleted.
	for _, one := range [][2]string{{"DELETE", ""}, {"POST", "/restart"}, {"POST", "/open"}} {
		if err := c.do(one[0], "/api/apps/"+app.ID+one[1], map[string]any{"to": "/"}, nil); err == nil && one[1] != "/open" {
			t.Fatalf("%v went on", one)
		}
	}
	close(goOn)
	w.serves()
	w.s.apps.moves()
	w.promoted(c, app.ID, chatPromoteMoved)
	w.admin.mu.Lock()
	defer w.admin.mu.Unlock()
	if len(w.made) != 1 {
		t.Fatalf("channels: %v", w.made)
	}
}

// Only the chat's service says which app becomes one.
func TestAppFromAnswersTakesNoChatApp(t *testing.T) {
	w := newChatPromoteWorld(t)
	c := w.login("U0ANNA0001")
	app := w.chatAppsWorld.made(c, "Demo loans")
	answers := json.RawMessage(`{"chat_app":{"person":"` + c.person + `","app":"` + app.ID + `"}}`)
	draft, err := adminStartDraft("loans", "", "Anna", answers)
	if err != nil || draft.Answers.ChatApp != nil {
		t.Fatalf("%v %+v", err, draft.Answers.ChatApp)
	}
	config := testAppConfig()
	config.Name = "loans"
	if err := appTakeChatApp(&config, appChatSource{Person: c.person, App: app.ID}, filepath.Join(t.TempDir(), "repo"), &lockedBuffer{}); err == nil {
		t.Fatal("an app that nobody promotes was taken")
	}
}

func TestAppRulesFromChat(t *testing.T) {
	text := appRulesFromChat("# The project\n\nIts own.\n\n" + chatAppRules + "\n```sh\n# a comment\n```\n\n# After\n\nKept.\n")
	if strings.Contains(text, chatRulesHead) || strings.Contains(text, "# a comment") || !strings.HasPrefix(text, "# The project\n\nIts own.\n\n# After\n\nKept.\n\n") || !strings.HasSuffix(text, appAgentsFile) {
		t.Fatal(text)
	}
	if appRulesFromChat("") != appAgentsFile {
		t.Fatal("nothing before")
	}
}

// Stage of an app from the chat is production's version on a copy of its
// data, once.
func TestAppFromChatHasAStage(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	changeApp := func(change func(*appConfig)) {
		config, err := loadApp("payments")
		if err != nil {
			t.Fatal(err)
		}
		change(&config)
		if err := saveApp(config); err != nil {
			t.Fatal(err)
		}
	}
	log := &lockedBuffer{}
	os.WriteFile(filepath.Join(b.repo, "Makefile"), []byte("run:\n\tserve\n"), 0o600)
	boxGit(b.repo, "add", "Makefile")
	boxGit(b.repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "It runs")
	boxGit(b.repo, "branch", "-f", appProductionBranch, "HEAD")
	b.startPreview(log)
	if _, ok := loadAppSlot("payments", appSlotPreview); ok {
		t.Fatal("an app that isn't from the chat")
	}
	data := appSlotDataDir("payments", appSlotProduction)
	os.MkdirAll(data, 0o700)
	os.WriteFile(filepath.Join(data, "notes.txt"), []byte("a drill"), 0o600)
	changeApp(func(c *appConfig) { c.FromChat = &appFromChat{ID: "demo-loans-abc123"} })
	b.startPreview(log)
	state, ok := loadAppSlot("payments", appSlotPreview)
	if !ok || state.URL == "" || state.Commit != boxGit(b.repo, "rev-parse", "HEAD") {
		t.Fatalf("%+v %s", state, log)
	}
}

// Every version that its person saw goes along, also one that the coder
// wrote anew since, and one that was gone back from.
func TestChatPromoteTakesEveryVersion(t *testing.T) {
	w := newChatPromoteWorld(t)
	c := w.login("U0ANNA0001")
	v := w.builds(c, "Loans")
	run := w.coder.run(1)
	w.coder.commit(run, "the first", "First")
	chatEventually(t, "the first version", func() bool { return mustApp(t, v.ID).Now == 1 })
	testWrite(t, filepath.Join(run.repo, "page.txt"), "the second", 0o600)
	testGit(t, run.repo, "add", "-A")
	testGit(t, run.repo, "commit", "-q", "--amend", "-m", "Second")
	w.coder.ends(run, "", nil)
	w.comes(c, v.ID, chatBuildDone)
	if err := c.do("POST", "/api/apps/"+v.ID+"/back", map[string]any{"version": 1}, nil); err != nil {
		t.Fatal(err)
	}
	app := mustApp(t, v.ID)
	if len(app.Versions) < 2 || app.Versions[0].Commit == app.Versions[1].Commit {
		t.Fatalf("%+v", app.Versions)
	}
	if err := w.promotes(c, v.ID, nil); err != nil {
		t.Fatal(err)
	}
	w.promoted(c, v.ID, chatPromoteMoved)
	if err := appRemoveAll(chatAppRepo(app.Person, app.ID)); err != nil { // after 14 days
		t.Fatal(err)
	}
	repo := filepath.Join(appDir("loans"), "repo")
	testGit(t, repo, "gc", "-q", "--prune=now")
	for _, one := range app.Versions {
		if at := boxGit(repo, "rev-parse", fmt.Sprintf("%s%d", appChatVersions, one.N)); at != one.Commit {
			t.Errorf("version %d is %q", one.N, at)
		}
	}
	for n, page := range []string{"the first", "the second"} {
		if text := boxGit(repo, "show", fmt.Sprintf("%s%d:page.txt", appChatVersions, n+1)); text != page {
			t.Errorf("version %d: %q", n+1, text)
		}
	}
}

func mustPerson(t *testing.T, id string) chatPerson {
	t.Helper()
	person, ok := loadChatPerson(id)
	if !ok {
		t.Fatal("no such person")
	}
	return person
}
