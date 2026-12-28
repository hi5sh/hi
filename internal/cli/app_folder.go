package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// The folder and the repository hi app new makes, from a template.

// createAppFolder makes the folder, the repository, and the lead's first
// files.
func createAppFolder(config *appConfig, secrets appSecrets, clone string, empty bool, adopt *appAdoption, chat *appChatSource, stdout io.Writer) error {
	dir := appDir(config.Name)
	// A new team's addresses are internal only (hi_app_internal.md).
	if config.Public == nil {
		config.Public = &appPublic{}
	}
	for _, sub := range []string{"lead", "tasks", "run", "logs"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			return err
		}
	}
	if err := saveAppSecrets(config.Name, secrets); err != nil {
		return err
	}
	// In case the folder is inside a repository or a synced folder.
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("secrets.json\nrun/\n"), 0o600); err != nil {
		return err
	}
	repo := filepath.Join(dir, "repo")
	if chat != nil {
		if err := appTakeChatApp(config, *chat, repo, stdout); err != nil {
			return err
		}
	} else if adopt != nil {
		if err := os.Rename(adopt.stage, repo); err != nil {
			return err
		}
		adopt.stage = ""
	} else if clone != "" {
		fmt.Fprintf(stdout, "Cloning %s…\n", clone)
		// A project on a GitLab this machine's glab is signed in to is
		// fetched, and pushed to, through glab, set in the app's
		// repository only, as for a new GitLab project.
		// "--": a source that starts with a dash is an address, not an option.
		args := []string{"clone", "-q", "--", clone, repo}
		gitlabHost, _, gitlab := appGitLabSource(clone)
		if gitlab {
			key, value := appGitLabCredential(gitlabHost)
			args = append([]string{"-c", key + "=" + value}, args...)
		}
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("git clone: %s", qFirstLine(string(out), err.Error()))
		}
		if gitlab {
			key, value := appGitLabCredential(gitlabHost)
			if out, err := appGit(repo, "config", key, value); err != nil {
				return fmt.Errorf("git config: %s", out)
			}
		}
		// The team pushes merges back to a URL. A folder on this machine is
		// usually someone's working copy, which git won't push into, so its
		// owner pulls from the team instead.
		if info, err := os.Stat(clone); err == nil && info.IsDir() {
			fmt.Fprintf(stdout, "The app works on its own copy; get its work with: git pull %s %s\n", repo, firstNonEmpty(boxGit(repo, "branch", "--show-current"), "main"))
		} else {
			config.Remote = clone
		}
		if boxGit(repo, "rev-parse", "--verify", "-q", "HEAD") == "" {
			return errors.New("the repository has no commits yet; push a first commit, or let the app start a new one")
		}
	} else if err := newAppRepo(*config, repo, empty); err != nil {
		return err
	}
	// A cloned or empty project still needs a template that exists.
	if config.Template != "" && (clone != "" || empty) {
		if _, _, err := appComposeTemplate(*config); err != nil {
			return err
		}
	}
	config.Branch = firstNonEmpty(boxGit(repo, "branch", "--show-current"), "main")
	if adopt != nil {
		if err := appSetUpAdopted(config, adopt, repo, stdout); err != nil {
			return err
		}
	}
	if err := saveApp(*config); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "lead", "SOUL.md"), []byte(appSoul(*config)), 0o600)
}

// appComposeTemplate composes the team's template, team-app or one that
// extends it.
func appComposeTemplate(config appConfig) (*composedTemplate, *templateCatalog, error) {
	catalog := &templateCatalog{}
	var err error
	if config.Template == "" {
		catalog.layers, err = builtinTemplateLayers()
	} else {
		catalog, err = loadTemplateCatalog(os.Stderr)
	}
	if err != nil {
		return nil, nil, err
	}
	name := firstNonEmpty(config.Template, hiAppTemplate)
	if config.Template != "" && !appIsTemplate(catalog, name) {
		return nil, nil, fmt.Errorf("%q isn't an app template: one that extends %s (hi init --list shows the templates)", name, hiAppTemplate)
	}
	composed, err := composeTemplateAllowingHidden(catalog.layers, name, map[string]string{"name": config.Name})
	if err != nil {
		return nil, nil, err
	}
	return composed, catalog, nil
}

// appTemplates are the templates a team can start from: those that
// extend team-app, by name.
func appTemplates(catalog *templateCatalog) []*templateLayer {
	var templates []*templateLayer
	for _, key := range sortedKeys(catalog.layers) {
		if key != hiAppTemplate && appIsTemplate(catalog, key) {
			templates = append(templates, catalog.layers[key])
		}
	}
	return templates
}

// appIsTemplate says whether a template extends team-app.
func appIsTemplate(catalog *templateCatalog, name string) bool {
	layer, ok := catalog.layers[name]
	if !ok || (layer.Hidden && name != hiAppTemplate) {
		return false
	}
	chain, err := layerChain(catalog.layers, name)
	if err != nil {
		return false
	}
	for _, layer := range chain {
		if layer.Name == hiAppTemplate {
			return true
		}
	}
	return false
}

func newAppRepo(config appConfig, repo string, empty bool) error {
	var entries []initEntry
	if empty {
		files := map[string]string{
			"README.md":                 strings.TrimRight("# "+config.Name+"\n\n"+config.Purpose, "\n") + "\n",
			"AGENTS.md":                 appAgentsFile,
			appSpecsPath + "/README.md": appSpecsReadme(config),
		}
		for _, name := range sortedKeys(files) {
			entries = append(entries, initEntry{path: name, data: []byte(files[name])})
		}
	} else {
		var err error
		if entries, err = hiAppEntries(config); err != nil {
			return err
		}
	}
	return appStartRepo(config.Name, repo, entries, "Start the "+config.Name+" app's project")
}

// appStartRepo makes a repository with its first files, on main.
func appStartRepo(name, repo string, entries []initEntry, message string) error {
	if err := os.MkdirAll(repo, 0o755); err != nil {
		return err
	}
	if err := writeInitFiles(repo, entries); err != nil {
		return err
	}
	author := []string{"-c", "user.name=" + firstNonEmpty(boxGit(repo, "config", "user.name"), "hi app "+name),
		"-c", "user.email=" + firstNonEmpty(boxGit(repo, "config", "user.email"), "team-"+name+"@hi.invalid")}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, append(author, "commit", "-q", "-m", message)} {
		if out, err := appGitCommand(repo, args...).CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %s", args[0], qFirstLine(string(out), err.Error()))
		}
	}
	return nil
}

// hiAppTemplate is what a new team's project starts from: the app
// template with a blank page, since nearly every team builds a web app.
// The helper's chat box needs nothing from it: hi adds it to every page.
const hiAppTemplate = "hi-app"

// hiAppEntries are the files of a new team's project: the template's,
// with the team's purpose in README.md, the team's rules in AGENTS.md, and
// the lead's specs folder. The template's skills are left out: they are
// about hi, which the members' boxes don't have.
func hiAppEntries(config appConfig) ([]initEntry, error) {
	return hiProjectEntries(config, titleName(config.Name), appAgentsFile, map[string]string{appSpecsPath + "/README.md": appSpecsReadme(config)})
}

// hiProjectEntries are the template's files with a title, the rules for
// the coders, and more files of their own.
func hiProjectEntries(config appConfig, title, rules string, more map[string]string) ([]initEntry, error) {
	composed, catalog, err := appComposeTemplate(config)
	if err != nil {
		return nil, err
	}
	composed.Skills = nil
	readme := string(composed.Files["README.md"])
	_, rest, _ := strings.Cut(readme, "\n\n")
	head := "# " + title + "\n\n"
	if config.Purpose != "" {
		head += config.Purpose + "\n\n"
	}
	composed.Files["README.md"] = []byte(head + rest)
	composed.Files["AGENTS.md"] = append(composed.Files["AGENTS.md"], "\n"+rules...)
	for path, text := range more {
		composed.Files[path] = []byte(text)
	}
	entries, skillSources, err := templateEntries(catalog, composed)
	if err != nil {
		return nil, err
	}
	metadata, err := templateMetadata(composed, entries, skillSources, config.Name, nil)
	if err != nil {
		return nil, err
	}
	return append(entries, initEntry{path: templateMetadataPath, data: metadata}), nil
}

const appAgentsFile = `# Working on this project

This project is a hi app: its owners build it with coding agents in the
app's dev box, for the people in its Slack channel. The people may not
read code, so the code, its tests, and its docs must explain themselves.

- docs/specs/ is what was agreed, feature by feature. Larger work starts
  with its spec, agreed with the owner; keep a feature's spec current with
  its code.
- docs/map.md is the map of what the project already has and where it
  lives. Read it before adding anything, extend what it lists rather than
  building beside it, and keep it current in the same work as a change.
  A technical choice someone shouldn't undo by accident gets a short file
  in docs/decisions/.
- Do one piece of work at a time. End each commit message with a line that
  names its task, such as Task: #13. If something else needs doing, file it
  as a task (hi dev task add) rather than fixing it on the way.
- Every change comes with tests for what it must do. Run them before you
  ship, and say whether they pass.
- Data the app must keep (the people's entries, uploads, a database) goes
  in the folder named by $HI_DATA_DIR, never in the project's own folder,
  which is a fresh copy of the code at every release.
- $HI_SLOT is preview or production. Work in the background that costs
  money (a model call per item), reads an outside service a lot (a
  backfill, a scrape), or does something outside the app (sends mail,
  posts, places orders) runs in full only when $HI_SLOT is production; in
  a preview it runs on a small sample, such as the last few days. Preview
  and production run at the same time. Production owns the data; the
  preview runs on a fork of it from the last release, and what it writes
  stays its own. A setting may be production's only: code that needs it
  does without it in the preview.
- Background workers start once the file named by $HI_WORKERS_FILE
  exists and stop when it goes away: at a release hi stops the old
  version's workers before the new version starts. When the last one has
  stopped, the app creates $HI_WORKERS_FILE.stopped. Without the
  variable, as in the tests, they run as before. The database waits for
  a lock rather than failing (SQLite: a busy timeout of 10 s or more).
- The project starts with ` + "`make run`" + `: a Makefile run target that starts the
  app on the port in $PORT (8080 if it's unset), listening on 0.0.0.0, so
  hi can put it on the app's preview.
- Commit your work on your branch with a message that says what changed and
  why. There is no push: hi dev ship merges the branch into dev, and an
  owner or a developer releases dev to production.
- Keep README.md current: what the project does, how to run it, how to
  test it.
`

// appBotName is the bot's handle in Slack: the team's name, so people
// write @payments. Apps made before v0.48.0 are named team-<name>.
func appBotName(name string) string { return name }
