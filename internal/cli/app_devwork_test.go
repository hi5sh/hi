package cli

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// appTestDevBranch commits a file on a branch of the dev box's clone.
func appTestDevBranch(t *testing.T, branch, file, text, subject string) {
	t.Helper()
	clone := filepath.Join(appDevDir("payments"), "repo")
	if !fileExists(filepath.Join(clone, ".git")) {
		if err := prepareAppDevRepo("payments"); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"checkout", "-q", "-B", branch, "main"}} {
		if out, err := appGit(clone, args...); err != nil {
			t.Fatal(out, err)
		}
	}
	os.MkdirAll(filepath.Dir(filepath.Join(clone, file)), 0o700)
	os.WriteFile(filepath.Join(clone, file), []byte(text), 0o600)
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", subject}} {
		if out, err := appGit(clone, args...); err != nil {
			t.Fatal(out, err)
		}
	}
}

// The dev box puts its branch on the preview and ships it into dev, as
// work the versions and the release list.
func TestAppDevPreviewAndShip(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	appTestRunnable(b)
	appTestDevBranch(t, "chart", "src/chart.ts", "export const days = 31\n", "Show the last day on the chart")

	for _, bad := range []string{"../etc", "-x", "nope"} {
		if _, err := b.previewDevBranch(bad); err == nil {
			t.Fatal("previewed", bad)
		}
	}
	state, err := b.previewDevBranch("chart")
	if err != nil || state.Source != "box/chart" || !strings.Contains(state.Label, "not in dev yet") {
		t.Fatalf("%+v %v", state, err)
	}

	result, err := b.shipDevBranch(appDevShipRequest{Branch: "chart", By: "Ian"})
	if err != nil {
		t.Fatal(err)
	}
	task := result.Task
	if task.Role != appDevRole || task.Status != "merged" || task.Title != "Show the last day on the chart" || task.Merged == "" || task.AddedBy != "Ian" {
		t.Fatalf("%+v", task)
	}
	if data, ok := appGitShow(b.repo, "main", "src/chart.ts"); !ok || !strings.Contains(data, "31") {
		t.Fatal("not in dev:", data)
	}
	if result.Preview.Source != "main" {
		t.Fatalf("dev isn't on the preview: %+v", result.Preview)
	}
	view, err := appVersionsReport("payments")
	if err != nil || len(view.Changes) != 1 || view.Changes[0].ID != task.ID || appTaskAskedBy(view.Changes[0]) != "built in the dev box" {
		t.Fatalf("%+v %v", view, err)
	}
	saveAppSlot("payments", result.Preview)
	if status, err := b.devStatus(); err != nil || status.Preview != "dev, 1 change, nothing released yet" {
		t.Fatalf("%+v %v", status, err)
	}
	// Released since: the preview of the same dev is called what dev is now.
	boxGit(b.repo, "branch", "-f", appProductionBranch, "main")
	saveAppVersions("payments", appVersions{Production: 1})
	if status, err := b.devStatus(); err != nil || status.Preview != "dev, the same as production v1" {
		t.Fatalf("%+v %v", status, err)
	}
	if _, err := b.shipDevBranch(appDevShipRequest{Branch: "chart"}); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatal("shipped twice:", err)
	}

	// A branch that conflicts with dev says how to fix it in the box.
	appTestDevBranch(t, "chart-two", "src/chart.ts", "export const days = 7\n", "Show a week")
	if _, err := b.shipDevBranch(appDevShipRequest{Branch: "chart-two", Title: "A week"}); err == nil || !strings.Contains(err.Error(), "git rebase origin/main") {
		t.Fatal(err)
	}
	if status := boxGit(b.repo, "status", "--porcelain"); status != "" {
		t.Fatal("a merge was left half done:", status)
	}
}

// The dev box's socket has nothing that moves production.
func TestAppDevSocketHasNoProduction(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	handler := b.devHandler()
	for _, path := range []string{"/release", "/rollback", "/restore", "/data/copy", "/task", "/merge", "/snapshot", "/owners"} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}")))
		if recorder.Code != http.StatusNotFound {
			t.Errorf("%s answered %d", path, recorder.Code)
		}
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/status", nil))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"dev"`) {
		t.Fatal(recorder.Code, recorder.Body.String())
	}
}

func TestAppTicketForge(t *testing.T) {
	setupAppTest(t)
	os.MkdirAll(appDir("payments"), 0o700)
	cases := map[string]appForge{
		"":                                          {Kind: "hi"},
		"/home/hi/projects/quarry":                  {Kind: "hi"},
		"https://github.com/acme/quarry.git":        {Kind: "github", Host: "github.com", Repo: "acme/quarry"},
		"git@github.com:acme/quarry.git":            {Kind: "github", Host: "github.com", Repo: "acme/quarry"},
		"https://gitlab.com/acme/tools/quarry":      {Kind: "gitlab", Host: "gitlab.com", Repo: "acme/tools/quarry"},
		"ssh://git@gitlab.example.com:2222/a/b.git": {Kind: "gitlab", Host: "gitlab.example.com", Repo: "a/b"},
		"https://bitbucket.org/acme/quarry.git":     {Kind: "hi"},
	}
	for remote, want := range cases {
		config := testAppConfig()
		config.Remote = remote
		saveApp(config)
		if got := appTicketForge("payments"); got != want {
			t.Errorf("%q: %+v, want %+v", remote, got, want)
		}
	}
}

// hi wraps gh and glab, and keeps its own tickets for a repository on
// neither.
func TestAppTickets(t *testing.T) {
	setupAppTest(t)
	os.MkdirAll(appDir("payments"), 0o700)
	config := testAppConfig()
	saveApp(config)
	do := func(args ...string) string {
		t.Helper()
		request, err := parseAppTicketArgs(args, strings.NewReader("Body from stdin\n"))
		if err != nil {
			t.Fatal(err)
		}
		request.Author = "the dev box"
		result, err := appTicketDo("payments", request)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		printAppTicketResult(request, result, &out)
		return out.String()
	}
	// hi's own.
	if out := do("add", "Chart misses the last day", "-"); !strings.Contains(out, "Filed #1") {
		t.Fatal(out)
	}
	do("add", "Export to CSV")
	do("comment", "1", "On the preview now")
	if out := do("close", "#1", "Shipped in t-3"); !strings.Contains(out, "Closed #1") {
		t.Fatal(out)
	}
	if out := do("list"); strings.Contains(out, "#1") || !strings.Contains(out, "#2") {
		t.Fatal(out)
	}
	if out := do("show", "1"); !strings.Contains(out, "Body from stdin") || !strings.Contains(out, "Shipped in t-3") || !strings.Contains(out, "(closed)") {
		t.Fatal(out)
	}
	for _, bad := range [][]string{{"show"}, {"show", "x"}, {"add"}, {"comment", "1"}, {"frob"}} {
		if _, err := parseAppTicketArgs(bad, strings.NewReader("")); err == nil {
			t.Error("took", bad)
		}
	}

	// GitHub, through gh.
	var calls []string
	var env []string
	answers := map[string]string{}
	previous := appForgeRun
	appForgeRun = func(e []string, name string, args ...string) (string, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		env = e
		for prefix, answer := range answers {
			if strings.HasPrefix(name+" "+strings.Join(args, " "), prefix) {
				return answer, nil
			}
		}
		return "", nil
	}
	t.Cleanup(func() { appForgeRun = previous })
	config.Remote = "https://github.com/acme/quarry.git"
	saveApp(config)
	answers["gh issue list"] = `[{"number":7,"title":"Dark mode","state":"OPEN","labels":[{"name":"idea"}],"author":{"login":"ann"},"url":"https://github.com/acme/quarry/issues/7"}]`
	answers["gh issue create"] = "https://github.com/acme/quarry/issues/8\n"
	if out := do("list"); !strings.Contains(out, "#7") || !strings.Contains(out, "Dark mode [idea]") || !strings.Contains(out, "acme/quarry") {
		t.Fatal(out)
	}
	if out := do("add", "A bug", "It breaks"); !strings.Contains(out, "Filed #8") {
		t.Fatal(out)
	}
	do("close", "8", "Fixed")
	if last := calls[len(calls)-1]; last != "gh issue close 8 --comment Fixed -R acme/quarry" {
		t.Fatal(last)
	}

	// A GitLab of one's own, through glab.
	calls = nil
	config.Remote = "git@gitlab.example.com:acme/quarry.git"
	saveApp(config)
	answers["glab issue list"] = `[{"iid":3,"title":"Faster charts","state":"opened","labels":["perf"],"author":{"username":"bo"},"web_url":"https://gitlab.example.com/acme/quarry/-/issues/3"}]`
	if out := do("list"); !strings.Contains(out, "#3") || !strings.Contains(out, "Faster charts [perf]") {
		t.Fatal(out)
	}
	if strings.Join(env, " ") != "GITLAB_HOST=gitlab.example.com" || !strings.HasSuffix(calls[0], "-R acme/quarry") {
		t.Fatal(env, calls)
	}
	// Its comments come from the API, without GitLab's own notes.
	answers["glab issue view 3"] = `{"iid":3,"title":"Faster charts","state":"opened","description":"Slow.","author":{"username":"bo"}}`
	answers["glab api projects/acme%2Fquarry/issues/3/notes"] = `[{"id":11,"body":"set status to **To do**","system":true,"author":{"username":"bo"}},{"id":12,"body":"Use the cache","system":false,"author":{"username":"ann"},"created_at":"2026-11-25T12:00:00Z","updated_at":"2026-11-25T12:00:00Z"}]`
	if out := do("show", "3"); !strings.Contains(out, "Use the cache") || strings.Contains(out, "set status") {
		t.Fatal(out)
	}
	calls = calls[:1]
	for _, action := range []appTicketRequest{{Action: "edit-comment", Number: 3, Comment: "12", Body: "Use the new cache"}, {Action: "delete-comment", Number: 3, Comment: "12"}} {
		if _, err := appTicketDo("payments", action); err != nil {
			t.Fatal(err)
		}
	}
	var writes []string
	for _, call := range calls {
		if strings.Contains(call, " -X ") {
			writes = append(writes, call)
		}
	}
	if strings.Join(writes, " | ") != "glab api -X PUT projects/acme%2Fquarry/issues/3/notes/12 -f body=Use the new cache | glab api -X DELETE projects/acme%2Fquarry/issues/3/notes/12" {
		t.Fatal(writes)
	}
	if _, err := appTicketDo("payments", appTicketRequest{Action: "delete-comment", Number: 3, Comment: "../1"}); err == nil {
		t.Fatal("a path was taken for a comment")
	}
	calls = calls[:1]
	do("close", "3", "Done")
	if strings.Join(calls[1:], " | ") != "glab issue note 3 -m Done -R acme/quarry | glab issue close 3 -R acme/quarry" {
		t.Fatal(calls)
	}
}

// The skills and instructions go into the box's home; what an owner wrote
// around hi's block stays, and the block isn't added twice.
func TestAppDevKit(t *testing.T) {
	home := t.TempDir()
	previous := appDevHerdrSkill
	appDevHerdrSkill = func(string) (string, error) { return "---\nname: herdr\n---\n# Herdr\n", nil }
	// A herdr for the kit to find, on a machine that has none (CI).
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "herdr"), []byte("#!/bin/sh\n"), 0o755)
	previousLook := boxLookPath
	boxLookPath = func(name string) (string, error) {
		if name == "herdr" {
			return filepath.Join(bin, "herdr"), nil
		}
		return previousLook(name)
	}
	t.Cleanup(func() { appDevHerdrSkill, boxLookPath = previous, previousLook })
	os.MkdirAll(filepath.Join(home, ".claude"), 0o700)
	os.WriteFile(filepath.Join(home, ".claude", "CLAUDE.md"), []byte("My own notes.\n"), 0o600)
	// A skill hi wrote under its name before 2.5.14 goes.
	os.MkdirAll(filepath.Join(home, ".agents", "skills", "hi-dev-tickets"), 0o700)
	os.MkdirAll(filepath.Join(home, ".claude", "skills"), 0o700)
	os.Symlink(filepath.Join("..", "..", ".agents", "skills", "hi-dev-tickets"), filepath.Join(home, ".claude", "skills", "hi-dev-tickets"))
	// So does the Slack skill, hi-dev-knowledge since the knowledge.
	os.MkdirAll(filepath.Join(home, ".agents", "skills", "hi-dev-slack"), 0o700)
	os.Symlink(filepath.Join("..", "..", ".agents", "skills", "hi-dev-slack"), filepath.Join(home, ".claude", "skills", "hi-dev-slack"))
	config := testAppConfig()
	for i := 0; i < 2; i++ {
		if err := installAppDevKit(config, home); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Lstat(filepath.Join(home, ".claude", "skills", "hi-dev-tickets")); err == nil || fileExists(filepath.Join(home, ".agents", "skills", "hi-dev-tickets")) {
		t.Fatal("the old tickets skill is still there")
	}
	if _, err := os.Lstat(filepath.Join(home, ".claude", "skills", "hi-dev-slack")); err == nil || fileExists(filepath.Join(home, ".agents", "skills", "hi-dev-slack")) {
		t.Fatal("the old Slack skill is still there")
	}
	for _, name := range []string{"hi-dev-ship", "hi-dev-tasks", "hi-dev-say", "hi-dev-status", "hi-dev-review", "hi-dev-brainstorm", "hi-dev-data", "hi-dev-settings", "hi-dev-incidents", "hi-dev-survey", "hi-dev-upstream", "hi-dev-agents", "hi-dev-web", "hi-dev-firecrawl", "hi-dev-knowledge", "hi-dev-read", "hi-dev-3d", "hi-dev-models", "hi-dev-skills"} {
		data, err := os.ReadFile(filepath.Join(home, ".claude", "skills", name, "SKILL.md"))
		if err != nil || !strings.Contains(string(data), "name: "+name) {
			t.Fatal(name, err)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(home, ".agents", "skills", "herdr", "SKILL.md")); !strings.Contains(string(data), "# Herdr") {
		t.Fatal("no herdr skill")
	}
	claude, _ := os.ReadFile(filepath.Join(home, ".claude", "CLAUDE.md"))
	if strings.Count(string(claude), appDevBlockStart) != 1 || !strings.Contains(string(claude), "My own notes.") || !strings.Contains(string(claude), "payments app's dev box") ||
		!strings.Contains(string(claude), "## The app's knowledge") || !strings.Contains(string(claude), "$HI_KNOWLEDGE_URL") {
		t.Fatal(string(claude))
	}
	if codex, _ := os.ReadFile(filepath.Join(home, ".codex", "AGENTS.md")); !strings.Contains(string(codex), "hi dev ship merges it into dev (main)") {
		t.Fatal(string(codex))
	}
}

// The setup key goes as soon as the peer has joined.
func TestAppDevJoined(t *testing.T) {
	setupAppDevTest(t)
	previous := appDevJoinPoll
	appDevJoinPoll = 10 * time.Millisecond
	t.Cleanup(func() { appDevJoinPoll = previous })
	var on atomic.Bool
	previousOn := appPeerOnNetwork
	appPeerOnNetwork = func(string) bool { return on.Load() }
	t.Cleanup(func() { appPeerOnNetwork = previousOn })
	setAppDevNetBird("payments", "6F1A2B3C-4D5E-6F70-8192-A3B4C5D6E7F8")
	if appDevJoined("payments", 30*time.Millisecond) {
		t.Fatal("joined without an identity")
	}
	// NetBird's config is there from its first start, also when the key
	// was refused: the key stays until NetBird says the peer is on.
	os.MkdirAll(filepath.Join(appDevDir("payments"), "netbird"), 0o700)
	os.WriteFile(filepath.Join(appDevDir("payments"), "netbird", "default.json"), []byte("{}"), 0o600)
	if appDevJoined("payments", 30*time.Millisecond) || !fileExists(filepath.Join(appDevDir("payments"), appDevSetupKey)) {
		t.Fatal("took a config file for joined")
	}
	// The key goes once the peer has joined.
	go func() {
		time.Sleep(20 * time.Millisecond)
		on.Store(true)
	}()
	if !appDevJoined("payments", time.Second) || fileExists(filepath.Join(appDevDir("payments"), appDevSetupKey)) {
		t.Fatal("the key stayed")
	}
}

// What people share goes with the ticket: kept on the machine for any
// forge, and fetched in the box.
func TestAppTicketFiles(t *testing.T) {
	setupAppTest(t)
	os.MkdirAll(appDir("payments"), 0o700)
	saveApp(testAppConfig())
	picture := filepath.Join(t.TempDir(), "reference.jpg")
	os.WriteFile(picture, []byte("jpeg"), 0o600)
	request, err := parseAppTicketArgs([]string{"add", "Neon background", "Like this", "--attach", picture}, nil)
	if err != nil || len(request.Files) != 1 || request.Body != "Like this" {
		t.Fatalf("%+v %v", request, err)
	}
	request.Author = "the lead"
	result, err := appTicketDo("payments", request)
	if err != nil || result.Ticket == nil || len(result.Ticket.Files) != 1 || result.Ticket.Files[0] != "reference.jpg" {
		t.Fatalf("%+v %v", result, err)
	}
	shown, _ := appTicketDo("payments", appTicketRequest{Action: "show", Number: 1})
	if len(shown.Ticket.Comments) != 1 || !strings.Contains(shown.Ticket.Comments[0].Body, "hi dev task files 1") || len(shown.Ticket.Files) != 1 {
		t.Fatalf("%+v", shown.Ticket)
	}
	// A comment adds more; the same name is kept apart.
	more, _ := parseAppTicketArgs([]string{"comment", "1", "--attach", picture}, nil)
	if _, err := appTicketDo("payments", more); err != nil {
		t.Fatal(err)
	}
	files, err := appTicketDo("payments", appTicketRequest{Action: "files", Number: 1})
	if err != nil || len(files.Files) != 2 || files.Files[0].Name != "reference-2.jpg" || files.Files[1].Name != "reference.jpg" || string(files.Files[1].Data) != "jpeg" {
		t.Fatalf("%+v %v", files, err)
	}
	// In a box, they go to ~/hi/tasks/<n>/.
	home := t.TempDir()
	t.Setenv("HOME", home)
	var out strings.Builder
	if err := appSaveFetchedTicketFiles(1, files, &out); err != nil || !fileExists(filepath.Join(home, "hi", "tasks", "1", "reference-2.jpg")) {
		t.Fatal(err, out.String())
	}
	if _, err := appTicketDo("payments", appTicketRequest{Action: "files", Number: 9}); err == nil {
		t.Fatal("files for a task without any")
	}
}

// Two pieces of work that change the same lines: the second's conflict
// names its files; taking the first out for it is one step, undone when
// the second still doesn't go in; and work taken out goes back in.
func TestAppDevTakeOut(t *testing.T) {
	setupAppTest(t)
	b := newAppTestBroker(t)
	appTestRunnable(b)
	show := func(file string) string { data, _ := appGitShow(b.repo, "main", file); return data }
	appTestDevBranch(t, "font-fun", "src/styles.css", ".countdown { font-family: 'Press Start 2P' }\n", "A fun font")
	appTestDevBranch(t, "font-bold", "src/styles.css", ".countdown { font-family: 'Archivo Black' }\n", "A bold font")
	fun, err := b.shipDevBranch(appDevShipRequest{Branch: "font-fun"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.shipDevBranch(appDevShipRequest{Branch: "font-bold"})
	var conflict appDevConflictError
	if !errors.As(err, &conflict) || strings.Join(conflict.Files, ",") != "src/styles.css" || !strings.Contains(err.Error(), "git rebase origin/main") {
		t.Fatal(err)
	}
	if files := appDevChangeFiles(b.repo, fun.Task); strings.Join(files, ",") != "src/styles.css" {
		t.Fatal(files)
	}
	// Only the change dev has last.
	if _, err := b.shipDevBranch(appDevShipRequest{Branch: "font-bold", TakeOut: "t-99"}); err == nil || !strings.Contains(err.Error(), "changed since") {
		t.Fatal(err)
	}
	bold, err := b.shipDevBranch(appDevShipRequest{Branch: "font-bold", TakeOut: fun.Task.ID, By: "Iman"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(show("src/styles.css"), "Archivo Black") {
		t.Fatal("not in dev:", show("src/styles.css"))
	}
	changes := appDevChanges(b.repo, loadAppTasks("payments"))
	if len(changes) != 1 || changes[0].ID != bold.Task.ID {
		t.Fatalf("%+v", changes)
	}
	if appDevTakenOut(loadAppTasks("payments"), "font-fun") == nil || appDevTakenOut(loadAppTasks("payments"), "font-bold") != nil {
		t.Fatal("which is out")
	}
	if versions, _ := loadAppVersions("payments"); len(versions.History) == 0 || !strings.Contains(versions.History[len(versions.History)-1].What, "took "+fun.Task.ID+" out") {
		t.Fatalf("%+v", versions.History)
	}

	// All or nothing: taking the notes out doesn't make this one go in, so
	// the notes stay.
	appTestDevBranch(t, "notes", "NOTES.md", "v1\n", "Notes")
	notes, err := b.shipDevBranch(appDevShipRequest{Branch: "notes"})
	if err != nil {
		t.Fatal(err)
	}
	head := boxGit(b.repo, "rev-parse", "HEAD")
	appTestDevBranch(t, "both", "src/styles.css", ".countdown { font-family: serif }\n", "Serif")
	_, err = b.shipDevBranch(appDevShipRequest{Branch: "both", TakeOut: notes.Task.ID})
	if !errors.As(err, &conflict) {
		t.Fatal(err)
	}
	if boxGit(b.repo, "rev-parse", "HEAD") != head || boxGit(b.repo, "status", "--porcelain") != "" || show("NOTES.md") != "v1\n" {
		t.Fatal("dev isn't as it was")
	}
	if changes := appDevChanges(b.repo, loadAppTasks("payments")); len(changes) != 2 {
		t.Fatalf("%+v", changes)
	}

	// Work taken out goes back in: its change again, as a commit.
	appTestDevBranch(t, "readme", "README.md", "hi\n", "A readme")
	if _, err := b.shipDevBranch(appDevShipRequest{Branch: "readme", TakeOut: notes.Task.ID}); err != nil {
		t.Fatal(err)
	}
	if show("NOTES.md") != "" {
		t.Fatal("the notes are still in dev")
	}
	again, err := b.shipDevBranch(appDevShipRequest{Branch: "notes"})
	if err != nil {
		t.Fatal(err)
	}
	if show("NOTES.md") != "v1\n" || again.Task.Status != "merged" || appDevTakenOut(loadAppTasks("payments"), "notes") != nil {
		t.Fatalf("not back: %q %+v", show("NOTES.md"), again.Task)
	}
	if _, err := b.shipDevBranch(appDevShipRequest{Branch: "notes"}); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatal("added twice:", err)
	}
}

// Stuck on the dev page: Ask for help posts in the app's channel, to its
// other developers, else its owners, with what went wrong.
func TestAppDevHelp(t *testing.T) {
	b, _ := appTestDevPage(t)
	handler := b.devPageHandler()
	ask := map[string]any{"workspace": "w2", "what": "Adding “A bold font” to the preview conflicts with “A fun font”", "error": "font-bold conflicts with dev in src/styles.css"}
	if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/help", ask); code != http.StatusConflict || !strings.Contains(body, "isn't connected") {
		t.Fatal("without Slack:", code, body)
	}
	channel := &fakeAppChannel{}
	b.channel = channel
	if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/help", ask); code != 200 {
		t.Fatal(code, body)
	}
	posted := channel.calls[len(channel.calls)-1]
	if !strings.HasPrefix(posted, "post C07PAYMENTS :sos: <@U07OWNER1>, Olga needs a hand on the dev page: Adding “A bold font”") || !strings.Contains(posted, "(branch `1-chart`)") || !strings.Contains(posted, "\n> font-bold conflicts with dev in src/styles.css") {
		t.Fatal(posted)
	}
	config, _ := loadApp("payments")
	config.Developers = []string{"U07PRODEV1"}
	saveApp(config)
	appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/help", ask)
	if posted := channel.calls[len(channel.calls)-1]; !strings.Contains(posted, ":sos: <@U07PRODEV1>, Olga") {
		t.Fatal("not to the developers:", posted)
	}
}

// hi dev <command> --help shows its usage and posts nothing; an option
// alone is never a message.
func TestAppDevHelpIsNotText(t *testing.T) {
	var out strings.Builder
	if err := appDevClient([]string{"say", "--help"}, strings.NewReader(""), &out); err != nil || !strings.HasPrefix(out.String(), "  hi dev say [--thread <ts>]") || strings.Contains(out.String(), "hi dev note") {
		t.Fatalf("%v %q", err, out.String())
	}
	out.Reset()
	if err := appDevClient([]string{"task", "-h"}, strings.NewReader(""), &out); err != nil || !strings.Contains(out.String(), "hi dev task comment") || strings.Contains(out.String(), "hi dev review") {
		t.Fatalf("%v %q", err, out.String())
	}
	if usage := appDevCommandUsage("allow"); !strings.Contains(usage, "--wait waits up to 9 minutes") {
		t.Fatal(usage)
	}
	for _, words := range [][]string{{"--verbose"}, {"-x"}} {
		if _, err := appDevText(words, strings.NewReader("")); err == nil {
			t.Fatal(words)
		}
	}
	if text, err := appDevText([]string{"-5%", "on", "load"}, nil); err != nil || text != "-5% on load" {
		t.Fatal(text, err)
	}
	if text, err := appDevText([]string{"-"}, strings.NewReader("From stdin\n")); err != nil || text != "From stdin" {
		t.Fatal(text, err)
	}
}

// A change on the preview says who added it, and who started its work
// when someone else did; older changes fall back to the yes, then the
// starter.
func TestDevChangeSaysWho(t *testing.T) {
	starters := map[string]string{"11-section": "Ian", "12-ci": "Patric"}
	if c := appDevChangeOf(appTask{ID: "t-1", Branch: "box/11-section", AddedBy: "Iman"}, starters); c.By != "Iman" || c.Started != "Ian" {
		t.Fatalf("%+v", c)
	}
	if c := appDevChangeOf(appTask{ID: "t-2", Branch: "box/12-ci", AddedBy: "patric"}, starters); c.By != "patric" || c.Started != "" {
		t.Fatalf("same person, said twice: %+v", c)
	}
	if c := appDevChangeOf(appTask{ID: "t-3", Approval: &appApproval{Name: "Noor"}}, starters); c.By != "Noor" {
		t.Fatalf("%+v", c)
	}
	if c := appDevChangeOf(appTask{ID: "t-4", Branch: "box/11-section"}, starters); c.By != "Ian" || c.Started != "" {
		t.Fatalf("%+v", c)
	}
}
