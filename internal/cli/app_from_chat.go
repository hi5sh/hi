package cli

// A hi app that was an app in the chat (hi_chat_apps.md, Promote): hi app
// new takes its project over with every commit, and its data, and the
// version that was in use is production's v1 before the app starts. No
// model has a part in it.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// appChatSource is the chat app that a new app is made from, in the
// answers that the chat's service writes.
type appChatSource struct {
	Person string `json:"person"`
	App    string `json:"app"`
	// Data says that what is in it goes along.
	Data bool   `json:"data,omitempty"`
	By   string `json:"by,omitempty"` // who said yes
}

// appFromChat is app.json's record of it.
type appFromChat struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	By   string    `json:"by,omitempty"`
	At   time.Time `json:"at"`
}

// chatRulesHead begins the chat's own rules in a project's AGENTS.md.
var chatRulesHead, _, _ = strings.Cut(chatAppRules, "\n")

// appRulesFromChat is a chat app's AGENTS.md with a hi app's rules in the
// place of the chat's.
func appRulesFromChat(text string) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	var kept []string
	skip, fenced := false, false
	for _, line := range lines {
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
		}
		if !fenced && strings.HasPrefix(line, "# ") {
			skip = strings.TrimSpace(line) == chatRulesHead
		}
		if !skip {
			kept = append(kept, line)
		}
	}
	before := strings.TrimSpace(strings.Join(kept, "\n"))
	if before != "" {
		before += "\n\n"
	}
	return before + appAgentsFile
}

// appChatVersions are the versions from the chat, in the new app's repository:
// git show refs/hi/chat/3.
const appChatVersions = "refs/hi/chat/"

// appTakeChatApp makes a chat app's project and data the new app's: its
// repository in repo, with one more commit for the rules, released as v1.
// The chat's service holds the app stopped meanwhile. What it copies was
// written in boxes: nothing of it is run here, and no link in it is
// followed.
func appTakeChatApp(config *appConfig, from appChatSource, repo string, stdout io.Writer) error {
	app, ok := loadChatApp(from.Person, from.App)
	if !ok {
		return errChatAppGone
	}
	if app.Promote == nil || app.Promote.State != chatPromoteMoving {
		return fmt.Errorf("%s isn't being promoted: that is started in the chat", app.ID)
	}
	v := app.version(app.Now)
	if v == nil {
		return errChatAppNothing
	}
	fmt.Fprintf(stdout, "Taking over %s from the chat…\n", app.ID)
	source := chatAppRepo(app.Person, app.ID)
	if out, err := appGitCommand(source, "clone", "-q", "--no-hardlinks", "--no-tags", "--single-branch", "--branch", "main", "--", source, repo).CombinedOutput(); err != nil {
		return fmt.Errorf("git clone: %s", qFirstLine(string(out), err.Error()))
	}
	git := func(args ...string) error {
		if out, err := appGitCommand(repo, args...).CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %s", args[0], qFirstLine(string(out), err.Error()))
		}
		return nil
	}
	// Each version its person saw, also one that isn't in main's history: a
	// coder can write a commit anew.
	if err := git("fetch", "-q", "--no-tags", source, "+refs/hi/versions/*:"+appChatVersions+"*"); err != nil {
		return err
	}
	for _, one := range app.Versions {
		if at := boxGit(repo, "rev-parse", "--verify", "-q", fmt.Sprintf("%s%d^{commit}", appChatVersions, one.N)); at != one.Commit {
			if err := git("update-ref", fmt.Sprintf("%s%d", appChatVersions, one.N), one.Commit); err != nil && one.N == v.N {
				return fmt.Errorf("its version %d isn't whole: %w", one.N, err)
			} else if err != nil {
				fmt.Fprintf(stdout, "Its version %d isn't there any more.\n", one.N)
			}
		}
	}
	// The files are those of the version in use, whatever came after it.
	for _, args := range [][]string{{"remote", "remove", "origin"}, {"read-tree", "-u", "--reset", v.Commit}} {
		if err := git(args...); err != nil {
			return err
		}
	}
	rules, err := boxedReadFileLimit(repo, filepath.Join(repo, "AGENTS.md"), 1<<20)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		rules = nil // a link, or too large: hi's own rules alone
	}
	for path, text := range map[string]string{"AGENTS.md": appRulesFromChat(string(rules)), appSpecsPath + "/README.md": appSpecsReadme(*config)} {
		full := filepath.Join(repo, path)
		if err := boxedRemoveAll(repo, full); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if err := boxedMkdirAll(repo, filepath.Dir(full), 0o755); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if err := boxedWriteFile(repo, full, []byte(text), 0o644); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	author := []string{"-c", "user.name=hi app " + config.Name, "-c", "user.email=team-" + config.Name + "@hi.invalid"}
	now := time.Now().UTC()
	notes := fmt.Sprintf("%s, from the chat: its version %d.", app.Name, v.N)
	for _, args := range [][]string{
		{"add", "-A", "-f", "--", "AGENTS.md", appSpecsPath + "/README.md"},
		append(author, "commit", "-q", "--allow-empty", "--no-verify", "-m", "Make "+app.Name+" a hi app"),
		{"branch", "-f", appProductionBranch, "HEAD"},
		append(author, "tag", "-a", "-m", "Release v1\n\n"+notes, appReleaseTag(1), "HEAD"),
	} {
		if err := git(args...); err != nil {
			return err
		}
	}
	if from.Data {
		data := appSlotDataDir(config.Name, appSlotProduction)
		if err := appRemoveAll(data); err != nil {
			return err
		}
		if out, err := exec.Command("cp", "-aT", "--reflink=auto", chatAppData(app.Person, app.ID), data).CombinedOutput(); err != nil {
			return fmt.Errorf("copying its data: %s", qFirstLine(strings.TrimSpace(string(out)), err.Error()))
		}
	}
	approval := appApproval{Name: firstNonEmpty(from.By, currentUserName())}
	config.FromChat = &appFromChat{ID: app.ID, Name: app.Name, By: approval.Name, At: now}
	return saveAppVersions(config.Name, appVersions{Production: 1,
		Releases: []appRelease{{Version: 1, Commit: boxGit(repo, "rev-parse", "HEAD"), Notes: notes, Approval: &approval, Released: now}},
		History:  []appVersionEvent{{What: "release v1, from the chat", Approval: &approval, At: now, To: 1}}})
}

// appNewFromChat says the app is as it came from the chat: production runs
// it, dev has nothing more, and Stage never showed anything.
func appNewFromChat(config appConfig, repo string) bool {
	if config.FromChat == nil {
		return false
	}
	_, shown := loadAppSlot(config.Name, appSlotPreview)
	head := boxGit(repo, "rev-parse", "--verify", "-q", config.Branch)
	return !shown && head != "" && head == boxGit(repo, "rev-parse", "--verify", "-q", appProductionBranch)
}
