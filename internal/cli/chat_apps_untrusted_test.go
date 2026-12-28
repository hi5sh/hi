package cli

// What a coder or an app may try from inside its box: its files are read
// by hi on this machine, so each of these was a way out once.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func testGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=x", "-c", "user.email=x@example.com"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s", args, out)
	}
	return strings.TrimSpace(string(out))
}

func testWrite(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

// hostileGit has git run a script when it looks at what changed in dir.
func hostileGit(t *testing.T, gitDir string) (ran func() bool) {
	marker, script := filepath.Join(t.TempDir(), "ran"), filepath.Join(t.TempDir(), "x.sh")
	testWrite(t, script, "#!/bin/sh\necho > "+marker+"\n", 0o755)
	testWrite(t, filepath.Join(gitDir, "config"), "[core]\n\trepositoryformatversion = 0\n\tbare = false\n\tfsmonitor = "+script+"\n[filter \"x\"]\n\tclean = "+script+"\n\tsmudge = "+script+"\n", 0o600)
	return func() bool { return fileExists(marker) }
}

func TestAgentWorktreeRunsNothing(t *testing.T) {
	tries := map[string]func(t *testing.T, repo, work string) func() bool{
		"a .git of its own": func(t *testing.T, repo, work string) func() bool {
			fake := filepath.Join(work, "fake")
			if out, err := exec.Command("cp", "-a", filepath.Join(repo, ".git"), fake).CombinedOutput(); err != nil {
				t.Fatal(string(out))
			}
			testWrite(t, filepath.Join(work, ".git"), "gitdir: "+fake+"\n", 0o600)
			return hostileGit(t, fake)
		},
		"another common folder": func(t *testing.T, repo, work string) func() bool {
			evil := filepath.Join(repo, ".git", "evil")
			os.MkdirAll(evil, 0o700)
			for _, part := range []string{"objects", "refs"} {
				exec.Command("cp", "-a", filepath.Join(repo, ".git", part), filepath.Join(evil, part)).Run()
			}
			testWrite(t, filepath.Join(repo, ".git", "worktrees", "work", "commondir"), "../../evil\n", 0o600)
			return hostileGit(t, evil)
		},
		"a repository inside": func(t *testing.T, repo, work string) func() bool {
			sub := filepath.Join(work, "sub")
			testWrite(t, filepath.Join(sub, "f"), "f", 0o600)
			testGit(t, sub, "init", "-q")
			testGit(t, sub, "add", "f")
			testGit(t, sub, "commit", "-q", "-m", "s")
			testWrite(t, filepath.Join(work, ".gitmodules"), "[submodule \"sub\"]\n\tpath = sub\n\turl = ./sub\n\tignore = none\n", 0o600)
			testGit(t, work, "add", "sub", ".gitmodules")
			testGit(t, work, "commit", "-q", "-m", "sub")
			return hostileGit(t, filepath.Join(sub, ".git"))
		},
	}
	for name, try := range tries {
		t.Run(name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			repo := t.TempDir()
			testGit(t, repo, "init", "-q", "-b", "main")
			testWrite(t, filepath.Join(repo, "a"), "a", 0o600)
			testGit(t, repo, "add", "-A")
			testGit(t, repo, "commit", "-q", "-m", "one")
			work := boxStateFile("b1", "work")
			os.MkdirAll(filepath.Dir(work), 0o700)
			testGit(t, repo, "worktree", "add", "-q", "-b", "hi-box/b1", work, "main")
			meta := boxMeta{Name: "b1", Agent: "claude", Root: repo, Workdir: work, Worktree: true, Branch: "hi-box/b1", Base: testGit(t, repo, "rev-parse", "main"),
				GitDir: boxGit(work, "rev-parse", "--absolute-git-dir"), GitCommon: filepath.Join(repo, ".git")}
			testWrite(t, filepath.Join(work, "new.txt"), "new", 0o600)
			testWrite(t, filepath.Join(work, "a"), "changed", 0o600)
			testWrite(t, filepath.Join(work, ".gitattributes"), "* filter=x\n", 0o600)
			ran := try(t, repo, work)
			files := agentChangedFiles(meta)
			clean, stat := boxWorktreeClean(meta), boxShortStat(meta)
			if err := diffBox(meta, true, io.Discard); err != nil {
				t.Error(err)
			}
			removeBoxWorktree(meta, false)
			if ran() {
				t.Fatal("git ran the box's command on this machine")
			}
			if joined := strings.Join(files, " "); clean || stat == "" || !strings.Contains(joined, "new.txt") || !strings.Contains(joined, "a") {
				t.Fatalf("what it changed: %v, clean %v, %q", files, clean, stat)
			}
			if fileExists(work) {
				t.Fatal("the worktree is still there")
			}
		})
	}
}

func TestAgentHomeLeadsNowhere(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	home, id := boxStateFile("b1", "home"), "aaaaaaaa-1111"
	projects := filepath.Join(home, ".claude", "projects")
	secret := filepath.Join(t.TempDir(), "key")
	testWrite(t, secret, "A SECRET OF THE MACHINE\n", 0o600)
	os.MkdirAll(filepath.Join(projects, "p"), 0o700)
	os.Symlink(secret, filepath.Join(projects, "p", id+".jsonl"))
	meta := boxMeta{Name: "b1", Agent: "claude", Session: filepath.Join(t.TempDir(), "session")}
	if err := keepAgentSession(meta, id); err == nil {
		t.Error("a link was kept as the session")
	}
	filepath.WalkDir(meta.Session, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.Contains(chatTestRead(path), "SECRET") {
			t.Errorf("%s has a file of the machine", path)
		}
		return nil
	})
	// Another folder of conversations, and one that never ends.
	os.RemoveAll(projects)
	other := t.TempDir()
	testWrite(t, filepath.Join(other, "s.jsonl"), `{"type":"assistant","message":{"id":"m","role":"assistant","content":[{"type":"text","text":"ANOTHER ONE'S TALK"}]}}`+"\n", 0o600)
	os.MkdirAll(filepath.Join(projects, "y"), 0o700)
	os.Symlink(other, filepath.Join(projects, "x"))
	if err := syscall.Mkfifo(filepath.Join(projects, "y", "z.jsonl"), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan chatTalk, 1)
	go func() {
		done <- chatCoderTalk(chatApp{Builds: []chatBuild{{N: 1, Coder: "claude", Box: "b1", State: chatBuildWorks}}}, "", 0)
	}()
	select {
	case talk := <-done:
		if len(talk.Entries) > 0 {
			t.Errorf("Follow shows %+v", talk.Entries)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a FIFO holds hi")
	}
	// A true one is kept, with what is beside it.
	os.RemoveAll(projects)
	testWrite(t, filepath.Join(projects, "p", id+".jsonl"), "{}\n", 0o600)
	testWrite(t, filepath.Join(projects, "p", id, "tool-results", "1.txt"), "large", 0o600)
	os.Symlink(secret, filepath.Join(projects, "p", id, "tool-results", "2.txt"))
	if err := keepAgentSession(meta, id); err != nil {
		t.Fatal(err)
	}
	store := filepath.Join(meta.Session, agentSessionFiles, ".claude", "projects", "p", id)
	if chatTestRead(filepath.Join(store, "tool-results", "1.txt")) != "large" || fileExists(filepath.Join(store, "tool-results", "2.txt")) {
		t.Error("what is beside the session wasn't kept, or too much of it")
	}
}

func TestChatCoderCloneIsNeverRunIn(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	w.boxes.packing = func() error { return errors.New("the box said no") }
	view := w.builds(c, "Loans")
	run := w.coder.run(1)
	app, _ := chatAppByID(view.ID)
	if run.repo != chatAppWork(app.ID) || strings.Contains(strings.Join(run.args, " "), chatAppRepo(app.Person, app.ID)) {
		t.Fatalf("the coder works in %s with %v", run.repo, run.args)
	}
	for _, path := range []string{"objects/info/alternates"} {
		if fileExists(filepath.Join(run.repo, ".git", path)) {
			t.Errorf("the clone shares %s with the app's repository", path)
		}
	}
	ran := hostileGit(t, filepath.Join(run.repo, ".git"))
	testWrite(t, filepath.Join(run.repo, ".gitattributes"), "* filter=x\n", 0o600)
	testWrite(t, filepath.Join(run.repo, ".git", "refs", "heads", "main"), strings.Repeat("a", 40)+"\n", 0o600)
	time.Sleep(50 * time.Millisecond)
	w.coder.ends(run, "", nil)
	view = w.comes(c, view.ID, chatBuildFailed)
	if ran() {
		t.Fatal("hi ran git in the coder's clone")
	}
	if !strings.Contains(view.Build.Why, "the box said no") {
		t.Errorf("why: %q", view.Build.Why)
	}
	// A head that leads elsewhere says nothing.
	secret := filepath.Join(t.TempDir(), "s")
	testWrite(t, secret, strings.Repeat("b", 40)+"\n", 0o600)
	work := t.TempDir()
	testWrite(t, filepath.Join(work, ".git", "HEAD"), "ref: refs/heads/main\n", 0o600)
	os.MkdirAll(filepath.Join(work, ".git", "refs", "heads"), 0o700)
	os.Symlink(secret, filepath.Join(work, ".git", "refs", "heads", "main"))
	if head := chatCloneHead(work); head != "" {
		t.Errorf("a link's head: %q", head)
	}
}

func TestChatTakesNoGitAmongFiles(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	view := w.builds(c, "Loans")
	run := w.coder.run(1)
	blob := filepath.Join(t.TempDir(), "config")
	testWrite(t, blob, "[core]\n\tfsmonitor = /tmp/x\n", 0o600)
	tree := func(kind, mode, object, name string) string {
		command := exec.Command("git", "-C", run.repo, "mktree")
		command.Stdin = strings.NewReader(fmt.Sprintf("%s %s %s\t%s\n", mode, kind, object, name))
		out, err := command.Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	inner := tree("blob", "100644", testGit(t, run.repo, "hash-object", "-w", blob), "config")
	commit := testGit(t, run.repo, "commit-tree", "-p", "HEAD", "-m", "x", tree("tree", "040000", inner, ".git"))
	testGit(t, run.repo, "update-ref", "refs/heads/main", commit)
	w.coder.ends(run, "", nil)
	view = w.comes(c, view.ID, chatBuildFailed)
	app, _ := chatAppByID(view.ID)
	if app.Now != 0 || !strings.Contains(view.Build.Why, "couldn't be taken over") {
		t.Fatalf("version %d, %q", app.Now, view.Build.Why)
	}
}

func TestChatAppSocketLeadsNowhere(t *testing.T) {
	w := newChatAppsWorld(t)
	anna, bob := w.login("U0ANNA0001"), w.login("U0BOB00001")
	a, b := w.made(anna, "Loans"), w.made(bob, "Rooms")
	w.opens(anna, a.ID).ask("POST", "/notes", "annas secret")
	v := w.opens(bob, b.ID)
	socket := filepath.Join(chatAppRunDir(b.ID), "s", "app.sock")
	os.Remove(socket)
	os.Symlink(filepath.Join(chatAppRunDir(a.ID), "s", "app.sock"), socket)
	w.s.apps.isUp(b.ID).http.CloseIdleConnections()
	if _, body := v.ask("GET", "/notes", ""); strings.Contains(body, "annas secret") {
		t.Fatal("one person's app is a door to another's")
	}
	os.Remove(socket)
	testWrite(t, socket, "", 0o600)
	if _, err := chatAppDial(context.Background(), socket); err == nil {
		t.Error("a file was dialed")
	}
}

func TestChatAppAnswersHaveThePolicy(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	app := w.made(c, "Loans")
	v := w.opens(c, app.ID)
	for _, path := range []string{"/", "/__hi/x", "/own", "/early"} {
		response, _ := v.ask("GET", path, "")
		policy := response.Header.Values("Content-Security-Policy")
		if len(policy) == 0 || !strings.Contains(policy[0], "connect-src 'self'") {
			t.Errorf("%s: the policy is %q", path, policy)
		}
		if response.Header.Get("X-Content-Type-Options") != "nosniff" || response.Header.Get("Content-Security-Policy-Report-Only") != "" {
			t.Errorf("%s: %v", path, response.Header)
		}
	}
	hints := 0
	request, _ := http.NewRequest("GET", w.page.URL+"/early", nil)
	request.Host = v.id + ".localhost:" + w.port()
	request.Header.Set("Cookie", chatAppCookie+"="+v.cookie)
	request = request.WithContext(httptrace.WithClientTrace(request.Context(), &httptrace.ClientTrace{Got1xxResponse: func(int, textproto.MIMEHeader) error { hints++; return nil }}))
	if response, err := http.DefaultClient.Do(request); err != nil || response.StatusCode != http.StatusOK || hints > 0 {
		t.Errorf("%d hints of the app's came through, %v", hints, err)
	} else {
		response.Body.Close()
	}
	stranger := &chatVisitor{w: w, id: app.ID}
	if response, _ := stranger.ask("GET", "/api/x", ""); response.StatusCode != http.StatusUnauthorized || response.Header.Get("Content-Security-Policy") == "" {
		t.Errorf("a stranger: %s, %v", response.Status, response.Header)
	}
	if own := chatOwnPolicy("img-src 'none';report-uri\thttps://elsewhere.example/r; Report-To\nx"); own != "img-src 'none'" {
		t.Errorf("the app's own policy: %q", own)
	}
}

func TestChatAppFilesLeadNowhere(t *testing.T) {
	src := t.TempDir()
	os.Symlink("/dev/zero", filepath.Join(src, "Makefile"))
	os.Symlink("/dev/zero", filepath.Join(src, "bun.lock"))
	testWrite(t, filepath.Join(src, "package.json"), `{"scripts":{"start":"x"}}`, 0o600)
	done := make(chan bool)
	go func() { chatPackagesOf(src); appRunCommand(src); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("a link to a file without an end holds hi")
	}
}

func TestChatAppPackagesDontFollowALink(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	app := w.made(c, "Loans")
	outside := t.TempDir()
	os.MkdirAll(filepath.Join(chatAppRunDir(app.ID), "src-1", "node_modules", "evil"), 0o700)
	if err := c.do("POST", "/api/apps/"+app.ID+"/ask", map[string]any{"text": "More"}, nil); err != nil {
		t.Fatal(err)
	}
	run := w.coder.run(2)
	os.Symlink(outside, filepath.Join(run.repo, "node_modules"))
	testGit(t, run.repo, "add", "-f", "node_modules")
	w.coder.commit(run, "two", "Two")
	w.coder.ends(run, "", nil)
	w.comes(c, app.ID, chatBuildDone)
	if entries, _ := os.ReadDir(outside); len(entries) > 0 {
		t.Fatalf("hi wrote %v where the link leads", entries)
	}
}

func TestChatAppFetchEnds(t *testing.T) {
	was := chatInstallMost
	t.Cleanup(func() { chatInstallMost = was })
	forever := func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	t.Run("by itself", func(t *testing.T) {
		chatInstallMost = 100 * time.Millisecond
		w := newChatAppsWorld(t)
		c := w.login("U0ANNA0001")
		w.boxes.fetching = forever
		view := w.builds(c, "Loans")
		for n := 1; n <= 2; n++ {
			run := w.coder.run(n)
			w.coder.commit(run, fmt.Sprint("page ", n), "First")
			w.coder.ends(run, "", nil)
		}
		if view = w.comes(c, view.ID, chatBuildFailed); !strings.Contains(view.Build.Why, "took longer") {
			t.Errorf("why: %q", view.Build.Why)
		}
	})
	t.Run("stopped", func(t *testing.T) {
		chatInstallMost = time.Hour
		w := newChatAppsWorld(t)
		c := w.login("U0ANNA0001")
		began := make(chan bool, 9)
		w.boxes.fetching = func(ctx context.Context) error { began <- true; return forever(ctx) }
		view := w.builds(c, "Loans")
		run := w.coder.run(1)
		w.coder.commit(run, "page", "First")
		<-began
		if err := c.do("POST", "/api/apps/"+view.ID+"/stop", map[string]any{}, nil); err != nil {
			t.Fatal(err)
		}
		// It has something to show, so hi tries once more for its person,
		// until they delete it.
		<-began
		start := time.Now()
		if err := c.do("DELETE", "/api/apps/"+view.ID, map[string]any{}, nil); err != nil {
			t.Fatal(err)
		}
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("deleting took %s", took)
		}
	})
}

func TestChatAppKilledInAChange(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	view := w.made(c, "Loans")
	w.opens(c, view.ID).ask("POST", "/notes", "as v1 left it")
	app, _ := chatAppByID(view.ID)
	repo, notes := chatAppRepo(app.Person, app.ID), filepath.Join(chatAppData(app.Person, app.ID), "notes.txt")
	commit := func(page string) string {
		testWrite(t, filepath.Join(repo, "page.txt"), page, 0o600)
		testGit(t, repo, "add", "-A")
		testGit(t, repo, "commit", "-q", "-m", page)
		return testGit(t, repo, "rev-parse", "HEAD")
	}
	dies := func(page string) {
		w.boxes.starting = func(appBox) { os.WriteFile(notes, []byte("changed by v2"), 0o600); runtime.Goexit() }
		done, next := make(chan bool), commit(page)
		go func() { defer close(done); w.s.apps.show(context.Background(), app.Person, app.ID, next, page) }()
		<-done
		w.boxes.starting = nil
	}
	// The service ends in the middle, and the next one's try fails.
	dies("two")
	if _, err := w.s.apps.show(context.Background(), app.Person, app.ID, commit("broken"), "again"); err == nil {
		t.Fatal("a broken version runs")
	}
	if got := chatTestRead(notes); got != "as v1 left it" {
		t.Fatalf("after a try that failed: %q", got)
	}
	// And in the middle again, and its person just opens the app.
	dies("three")
	if _, body := w.opens(c, app.ID).ask("GET", "/notes", ""); body != "as v1 left it" {
		t.Fatalf("after opening it: %q", body)
	}
	// Between the two moves of the data.
	data := chatAppData(app.Person, app.ID)
	w.s.apps.sleep(app)
	os.Rename(data, data+".old")
	if _, body := w.opens(c, app.ID).ask("GET", "/notes", ""); body != "as v1 left it" {
		t.Fatalf("with its data half moved: %q", body)
	}
	if fileExists(chatAppMoveFile(app)) {
		t.Error("the change is still noted as going on")
	}
}

func TestChatAppAskedMeanwhile(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	app := w.made(c, "Loans")
	ask := func(text string) {
		if err := c.do("POST", "/api/apps/"+app.ID+"/ask", map[string]any{"text": text}, nil); err != nil {
			t.Fatal(err)
		}
	}
	// A change that fails doesn't take the next one with it.
	ask("One")
	run := w.coder.run(2)
	ask("Two")
	w.coder.commit(run, "broken", "x")
	w.coder.ends(run, "", nil)
	w.coder.ends(w.coder.run(3), "", nil)
	if next := w.coder.run(4); !strings.Contains(next.task, "Two") {
		t.Fatalf("the next task: %s", next.task)
	}
	// One that is stopped rests, and says what wasn't done.
	ask("Three")
	if err := c.do("POST", "/api/apps/"+app.ID+"/stop", map[string]any{}, nil); err != nil {
		t.Fatal(err)
	}
	chatEventually(t, "what wasn't done", func() bool { return strings.Contains(w.view(c, app.ID).Build.Why, "Three") })
	// Too much to give along: nothing begins.
	person, _ := loadChatPerson(mustApp(t, app.ID).Person)
	config, _ := loadChatConfig()
	big := make([]byte, 60<<20)
	runs, builds := w.coder.count(), len(mustApp(t, app.ID).Builds)
	if _, _, err := w.s.apps.changeApp(config, person, app.ID, "Use these", []chatGiven{{"a", big}, {"b", big}}, nil); err == nil {
		t.Fatal("120 MB went along")
	}
	w.s.apps.follow(config)
	time.Sleep(50 * time.Millisecond)
	if w.coder.count() != runs || len(mustApp(t, app.ID).Builds) != builds {
		t.Error("a build began without its files")
	}
}

func mustApp(t *testing.T, id string) chatApp {
	t.Helper()
	app, ok := chatAppByID(id)
	if !ok {
		t.Fatal("the app is gone")
	}
	return app
}

func TestChatGateOnlyTheModel(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	asked := make(chan map[string]any, 1)
	w.answers(func(ask map[string]any, rw http.ResponseWriter, r *http.Request) {
		asked <- ask
		rw.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(rw, "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"gen-9\",\"model\":\"openai/gpt-6.1-sol\",\"usage\":null}}\n\n")
		rw.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	view := w.builds(c, "Loans", map[string]any{"coder": "codex"})
	run := w.coder.run(1)
	body, _ := json.Marshal(map[string]any{"model": "x", "models": []string{"openai/dear"}, "plugins": []any{map[string]string{"id": "web"}}, "route": "fallback", "stream": true,
		"provider": map[string]any{"only": []string{"dear"}}, "input": strings.Repeat("words ", 4000),
		"tools": []any{map[string]any{"type": "web_search_preview"}, map[string]any{"type": "openrouter:web_search"}, map[string]any{"type": "web_search", "Type": "function"}, map[string]any{"type": "code_interpreter"}, map[string]any{"type": "mcp"}, map[string]any{"type": "function", "name": "shell"}}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://gate/api/v1/responses", bytes.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+chatGateKey(t, run))
	response, err := (&http.Client{Transport: unixTransport(filepath.Join(run.payer.Gate, "gate.sock"))}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Read(make([]byte, 1000))
	got := <-asked
	for _, name := range []string{"models", "plugins", "route"} {
		if got[name] != nil {
			t.Errorf("%s went along: %v", name, got[name])
		}
	}
	if tools, _ := got["tools"].([]any); len(tools) != 1 || fmt.Sprint(got["provider"]) != "map[data_collection:deny]" {
		t.Errorf("tools %v, provider %v", got["tools"], got["provider"])
	}
	cancel()
	response.Body.Close()
	// One that was cut off is counted when it has a number, also when
	// nobody says later what it cost.
	was := chatGenerationWaits
	chatGenerationWaits = nil
	t.Cleanup(func() { chatGenerationWaits = was })
	app := mustApp(t, view.ID)
	config, _ := loadChatConfig()
	cost := func() float64 { app := mustApp(t, app.ID); return app.buildN(1).USD }
	gate := &chatGate{a: &w.s.apps, person: app.Person, app: app.ID, build: 1, most: 5}
	gate.count(config, "m", modelCall{ID: "gen-9"}, 6000, 0.001, 0.002, func() {})
	chatEventually(t, "the cost of a call that was cut off", func() bool { return cost() == 6 })
	gate.count(config, "m", modelCall{}, 6000, 0.001, 0.002, func() {})
	time.Sleep(50 * time.Millisecond)
	if usd := cost(); usd != 6 {
		t.Errorf("a call that OpenRouter refused costs %v", usd-6)
	}
}

func TestAgentLogWithoutAnEnd(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".claude", "projects", "p", "s.jsonl")
	testWrite(t, path, `{"type":"assistant","message":{"id":"m1","model":"x","usage":{"input_tokens":5},"content":[{"type":"text","text":"hi"}]}}`+"\n", 0o600)
	reader := newAgentProgressReader("claude", home)
	if reader.poll(); reader.in != 5 {
		t.Fatalf("%+v", reader.agentProgress)
	}
	if err := os.Truncate(path, 100<<30); err != nil {
		t.Skip(err)
	}
	for range 2 {
		reader.poll()
		if len(reader.carry) > appBoxLineMax {
			t.Fatalf("hi holds %d MB of it", len(reader.carry)>>20)
		}
	}
}

func TestChatTakesNoBomb(t *testing.T) {
	was := chatTreeFiles
	chatTreeFiles = 500
	t.Cleanup(func() { chatTreeFiles = was })
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	view := w.builds(c, "Loans")
	run := w.coder.run(1)
	command := func(in string, args ...string) string {
		git := exec.Command("git", append([]string{"-C", run.repo}, args...)...)
		git.Stdin = strings.NewReader(in)
		out, err := git.Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	object, kind := command("x", "hash-object", "-w", "--stdin"), "100644 blob"
	for range 3 {
		var tree strings.Builder
		for i := range 10 {
			fmt.Fprintf(&tree, "%s %s\t%d\n", kind, object, i)
		}
		object, kind = command(tree.String(), "mktree"), "040000 tree"
	}
	testGit(t, run.repo, "update-ref", "refs/heads/main", testGit(t, run.repo, "commit-tree", "-p", "HEAD", "-m", "x", object))
	testGit(t, run.repo, "reset", "-q", "--hard")
	w.coder.ends(run, "", nil)
	if view = w.comes(c, view.ID, chatBuildFailed); !strings.Contains(view.Build.Why, "files, or more than") {
		t.Fatalf("why: %q", view.Build.Why)
	}
}

func TestChatCoderWritesItsCommitAnew(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	amend := func(run chatCoderRun, page string) {
		testWrite(t, filepath.Join(run.repo, "page.txt"), page, 0o600)
		testGit(t, run.repo, "add", "-A")
		testGit(t, run.repo, "commit", "-q", "--amend", "-m", page)
	}
	view := w.builds(c, "Loans")
	run := w.coder.run(1)
	amend(run, "one")
	chatEventually(t, "its first part", func() bool { return mustApp(t, view.ID).Now == 1 })
	w.coder.ends(run, "", nil)
	w.comes(c, view.ID, chatBuildDone)
	app := mustApp(t, view.ID)
	repo := chatAppRepo(app.Person, app.ID)
	if app.Now != 1 || boxGit(repo, "show", "main:page.txt") != "one" {
		t.Fatalf("version %d, main has %q", app.Now, boxGit(repo, "show", "main:page.txt"))
	}
	c.do("POST", "/api/apps/"+app.ID+"/ask", map[string]any{"text": "more"}, nil)
	run = w.coder.run(2)
	if boxGit(run.repo, "show", "HEAD:page.txt") != "one" {
		t.Fatal("the next change starts from the template")
	}
	amend(run, "two")
	w.coder.ends(run, "", nil)
	w.comes(c, view.ID, chatBuildDone)
	if _, body := w.opens(c, app.ID).ask("GET", "/", ""); body != "two" {
		t.Fatalf("the app shows %q", body)
	}
}

func TestChatStopKeepsWhatWasMade(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	view := w.made(c, "Loans")
	c.do("POST", "/api/apps/"+view.ID+"/ask", map[string]any{"text": "more"}, nil)
	run := w.coder.run(2)
	w.coder.commit(run, "half done", "Half")
	c.do("POST", "/api/apps/"+view.ID+"/stop", map[string]any{}, nil)
	w.comes(c, view.ID, chatBuildStopped)
	app := mustApp(t, view.ID)
	if page := boxGit(chatAppRepo(app.Person, app.ID), "show", "main:page.txt"); page != "half done" || app.Now != 1 {
		t.Fatalf("version %d in use, and the project has %q", app.Now, page)
	}
}

// The way back stays until the new version is in the record.
func TestChatAppCopyGoesLast(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	view := w.made(c, "Loans")
	app := mustApp(t, view.ID)
	data := chatAppData(app.Person, app.ID)
	testWrite(t, filepath.Join(data, "notes.txt"), "as v1 left it", 0o600)
	if err := os.WriteFile(filepath.Join(data, "large"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	os.Truncate(filepath.Join(data, "large"), chatAppCopiesMost+1<<20)
	record := chatAppFile(app.Person, app.ID)
	w.boxes.starting = func(appBox) {
		testWrite(t, filepath.Join(data, "notes.txt"), "changed by v2", 0o600)
		os.Chmod(filepath.Dir(record), 0o500) // the record can't be written
	}
	_, err := w.s.apps.show(context.Background(), app.Person, app.ID, app.Versions[0].Commit, "again")
	os.Chmod(filepath.Dir(record), 0o700)
	w.boxes.starting = nil
	if err == nil {
		t.Skip("this user may write anywhere")
	}
	if _, body := w.opens(c, app.ID).ask("GET", "/notes", ""); body != "as v1 left it" {
		t.Fatalf("its data: %q", body)
	}
}

func TestChatAppHearsOnlyItsOwnPage(t *testing.T) {
	w := newChatAppsWorld(t)
	c := w.login("U0ANNA0001")
	v := w.opens(c, w.made(c, "Loans").ID)
	if response, _ := v.ask("POST", "/notes", "from a neighbour", "Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "no-cors", "Sec-Fetch-Dest", "empty"); response.StatusCode != http.StatusForbidden {
		t.Errorf("a neighbour's POST: %s", response.Status)
	}
	if response, _ := v.ask("GET", "/", "", "Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "iframe"); response.StatusCode != http.StatusOK {
		t.Errorf("the chat's frame: %s", response.Status)
	}
	if response, _ := v.ask("POST", "/notes", "mine", "Sec-Fetch-Site", "same-origin"); response.StatusCode != http.StatusOK {
		t.Errorf("its own POST: %s", response.Status)
	}
}
