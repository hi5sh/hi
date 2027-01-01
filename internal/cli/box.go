package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// hi box runs a shell or a command, or for hi agent a coding agent, in a
// rootless container with the project and nothing else from the home
// folder, and a network whose only way out is hi's proxy. See
// docs/specs/approved/hi_box.md and hi_agent.md.

// boxPresets are the hosts each network preset allows. An agent's own hosts
// come from hi agent (agentHosts), not from a preset.
var boxPresets = map[string][]string{
	"locked": {},
	"dev": {
		"github.com", "codeload.github.com", "objects.githubusercontent.com", "raw.githubusercontent.com",
		"release-assets.githubusercontent.com", "api.github.com",
		"pypi.org", "files.pythonhosted.org", "download.pytorch.org",
		"registry.npmjs.org", "registry.yarnpkg.com",
		"proxy.golang.org", "sum.golang.org", "storage.googleapis.com",
		"crates.io", "static.crates.io", "index.crates.io",
		"huggingface.co", "cdn-lfs.huggingface.co", "cas-bridge.xethub.hf.co",
		"skills.sh", "www.skills.sh",
		// Downloads development needs, read-only and run by the projects
		// themselves: Playwright's browsers, uv, Debian's and Ubuntu's
		// packages, npm's CDNs, and Hugging Face's file CDN.
		"cdn.playwright.dev", "playwright.download.prss.microsoft.com", "releases.astral.sh",
		"deb.debian.org", "security.debian.org", "archive.ubuntu.com", "security.ubuntu.com",
		"cdn.jsdelivr.net", "unpkg.com", "cdn.hf.co",
	},
	"open": {"*"},
}

// boxPresetHosts is a preset's allowlist.
func boxPresetHosts(network string) []string {
	return append([]string{}, boxPresets[network]...)
}

// boxRiskyFiles run on the host later, so diff flags changes to them.
var boxRiskyFiles = regexp.MustCompile(`(^|/)(Makefile|GNUmakefile|Justfile|justfile|package\.json|\.envrc|\.vscode/(tasks|launch|settings)\.json|\.github/workflows/[^/]+|\.gitlab-ci\.yml|\.pre-commit-config\.yaml|\.husky/[^/]+|setup\.py|pyproject\.toml|\.git/hooks/[^/]+|\.devcontainer/[^/]+|Dockerfile)$`)

var boxNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// boxMeta is box.json in the box's state folder.
type boxMeta struct {
	Name     string `json:"name"`
	Agent    string `json:"agent"` // claude, codex, hermes, agy, shell, or run
	Root     string `json:"root"`
	Workdir  string `json:"workdir"`
	Worktree bool   `json:"worktree"`
	Branch   string `json:"branch,omitempty"`
	Base     string `json:"base,omitempty"`
	// GitDir and GitCommon are the worktree's git folder and the project's,
	// as hi made them: the box can write the files that say where they are
	// (boxWorkGit).
	GitDir     string    `json:"git_dir,omitempty"`
	GitCommon  string    `json:"git_common,omitempty"`
	Network    string    `json:"network"`
	GPU        bool      `json:"gpu,omitempty"`
	Data       bool      `json:"data,omitempty"`
	Image      string    `json:"image"`
	Engine     string    `json:"engine"`
	ProxyIP    string    `json:"proxy_ip"`
	Background bool      `json:"background,omitempty"`
	Prompt     string    `json:"prompt,omitempty"`
	NotGit     bool      `json:"not_git,omitempty"`
	TaskFile   string    `json:"task_file,omitempty"`
	Model      string    `json:"model,omitempty"`
	Bundles    []string  `json:"bundles,omitempty"`
	Skills     []string  `json:"skills,omitempty"`
	Created    time.Time `json:"created"`

	// Untrusted boxes review code someone else may have written for agents
	// to read: hi's own image, and the agent without the project's settings.
	Untrusted bool `json:"untrusted,omitempty"`
	// BudgetUSD is Claude Code's own spending limit for the run.
	BudgetUSD float64 `json:"budget_usd,omitempty"`
	// NoProjectSettings runs the agent without the project's own settings,
	// for a project someone else wrote (hi app adopt), on the project's
	// image as usual.
	NoProjectSettings bool `json:"no_project_settings,omitempty"`
	// Team is the team and role a member's box works for, as
	// team:role: its proxy takes the team's sign-in and falls back to
	// OpenRouter (app_subscriptions.go).
	Team string `json:"team,omitempty"`
	// Effort is how hard the agent thinks: low, medium, high, xhigh, or
	// max; the agent's own default when empty.
	Effort string `json:"effort,omitempty"`
	// Session is hi agent --session: the folder that keeps the agent's
	// conversation across boxes (agent_session.go).
	Session string `json:"session,omitempty"`
	// Payer is hi agent --payer: who pays for what the agent asks
	// (box_payer.go). It has folders in it, and no key.
	Payer *boxPayer `json:"payer,omitempty"`
	// Role is hi agent --role: a role of an agency (box_role.go).
	Role *boxRole `json:"role,omitempty"`
}

type boxOptions struct {
	name     string
	worktree bool
	here     bool
	gpu      bool
	data     bool
	network  string
	image    string
	memory   string
	allow    []string
	force    bool
	all      bool
	yes      bool
	full     bool
	detach   bool          // hi agent
	json     bool          // hi agent
	taskFile string        // hi agent
	model    string        // hi agent
	branch   string        // hi agent best-of: the worktree's branch
	from     string        // hi agent best-of: the commit the worktree starts from
	mounts   []string      // hi agent best-of: more mounts, host:box:ro
	check    string        // hi agent best-of: run after the agent, by hi
	score    string        // hi agent best-of: run after the check, in the box's turn
	maxTime  time.Duration // hi agent best-of: the agent's time limit
	scoreMax time.Duration // hi agent best-of: the score's time limit
	bundles  []string
	words    []string
	// fromBrief holds what a task file's front matter asked for, to ask
	// about before it widens the box (agent.go).
	fromBrief *agentFrontMatter
	// untrusted is for hi agent review: hi's own image without the
	// project's devcontainer.json, and the agent without its settings.
	untrusted bool
	budgetUSD float64 // hi agent review and --max-budget-usd: Claude Code's own spending limit
	// noProjectSettings is hi agent --no-project-settings: the agent
	// without the project's hooks, MCP servers, and permissions.
	noProjectSettings bool
	// team is hi agent --team <team>:<role>, for a team's member.
	team string
	// effort is hi agent --effort: how hard the agent thinks.
	effort  string
	session string
	// payer is hi agent --payer <file>, for hi's own services.
	payer *boxPayer
	// role is hi agent --role <file>: a role of an agency (box_role.go).
	role *boxRole
	// noDevcontainer leaves the project's devcontainer.json out: an agent
	// may have written it, and its image is built outside the box.
	noDevcontainer bool
}

func boxStateFile(parts ...string) string {
	path, err := qStatePath("")
	if err != nil {
		return ""
	}
	// hi q's state folder is ~/.local/state/hi/q; boxes live next to it.
	return filepath.Join(append([]string{filepath.Dir(filepath.Clean(path)), "box"}, parts...)...)
}

func runBox(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		printBoxUsage(stdout)
		return 0
	}
	command, rest := args[0], args[1:]
	if command == "__proxy" {
		return runBoxProxy(rest, stderr)
	}
	if command == "__forward" {
		return runBoxForward(rest, stderr)
	}
	if command == "__memory-door" {
		return runMemoryDoor(rest, stderr)
	}
	options, err := parseBoxOptions(command, rest)
	if err != nil {
		fmt.Fprintf(stderr, "hi: %v\n\n", err)
		printBoxUsage(stderr)
		return 2
	}
	switch command {
	case "claude", "codex":
		fmt.Fprintf(stderr, "hi: agents moved: use hi agent %s, with the same options\n", command)
		return 2
	case "shell", "run":
		_, err := startBox(command, options, stdin, stdout, stderr)
		return exitCode(err, stderr)
	case "ls":
		return exitCode(listBoxes(stdout), stderr)
	case "attach":
		return exitCode(withBox(options, func(engine boxEngine, meta boxMeta) error { return attachBox(engine, meta, stdin, stdout, stderr) }), stderr)
	case "diff":
		return exitCode(withBox(options, func(_ boxEngine, meta boxMeta) error { return diffBox(meta, options.full, stdout) }), stderr)
	case "stop":
		return exitCode(withBox(options, func(engine boxEngine, meta boxMeta) error { return stopBox(engine, meta, stdout) }), stderr)
	case "rm":
		if options.all {
			return exitCode(removeAllBoxes(options, stdin, stdout), stderr)
		}
		return exitCode(withBox(options, func(engine boxEngine, meta boxMeta) error { return removeBox(engine, meta, options.force, stdout) }), stderr)
	case "allow":
		return exitCode(allowBox(options, stdout), stderr)
	case "token":
		fmt.Fprintln(stderr, "hi: the Claude token moved: use hi agent token claude")
		return 2
	}
	fmt.Fprintf(stderr, "hi: unknown box command %q\n\n", command)
	printBoxUsage(stderr)
	return 2
}

func printBoxUsage(w io.Writer) {
	fmt.Fprintln(w, `hi box runs a shell or a command in a rootless container that holds the
project and nothing else from your home folder, with no way out but hi's
proxy. Coding agents run in boxes with hi agent.

usage:
  hi box shell                    a shell in a box for this project
  hi box run -- <command>         run one command in a box and exit with its status
  hi box ls                       boxes, their state, branch, and changes
  hi box attach <name>            follow a box's agent, or take over its terminal
  hi box diff <name> [--full]     what the box changed, flagging files that run on the host
  hi box allow <name> [<domain>]  let a box reach a domain; without one, list what was blocked
  hi box stop|rm <name> [--force]
  hi box rm --all [--force] [--yes]
                                  remove every box after one question; boxes with
                                  uncommitted work are kept unless --force

options when starting:
  --name <name>          the box's name (default: the project and a number)
  --network locked|dev|open
                         locked: nothing (an agent's own hosts only); dev (default):
                         GitHub and package registries; open: everything, still logged
  --allow <domain>       one more domain (repeat it)
  --gpu                  the AMD GPU (Strix Halo)
  --data                 the team's Hugging Face data through the server (hi data);
                         the box gets a placeholder token, the proxy the real one
  --worktree             a new git worktree (agents always get one)
  --here                 work in the project folder itself, not a worktree
  --image <image>        another image; devcontainer.json's image or Dockerfile is used too
  --bundle a,b           skills and their tools from bundles (hi bundle ls), on an image built once
  --memory <size>        memory limit (default 16g)`)
}

func parseBoxOptions(command string, args []string) (boxOptions, error) {
	options := boxOptions{memory: "16g"}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		value := func() (string, error) { return flagValue(args, &i) }
		var err error
		var text string
		switch {
		case arg == "--":
			options.words = append(options.words, args[i+1:]...)
			i = len(args)
		case arg == "--worktree":
			options.worktree = true
		case arg == "--here":
			options.here = true
		case arg == "--no-devcontainer":
			options.noDevcontainer = true
		case arg == "--gpu":
			options.gpu = true
		case arg == "--data":
			options.data = true
		case arg == "--all" && command == "rm":
			options.all = true
		case (arg == "--yes" || arg == "-y") && command == "rm":
			options.yes = true
		case arg == "--force" || arg == "-f":
			options.force = true
		case arg == "--full":
			options.full = true
		case arg == "--detach" && command == "agent":
			options.detach = true
		case arg == "--json" && command == "agent":
			options.json = true
		case command == "agent" && (flagIs(arg, "--task-file")):
			options.taskFile, err = value()
		case command == "agent" && (flagIs(arg, "--model")):
			options.model, err = value()
		case command == "agent" && (flagIs(arg, "--from")):
			options.from, err = value()
		case command == "agent" && arg == "--no-project-settings":
			options.noProjectSettings = true
		case command == "agent" && (flagIs(arg, "--effort")):
			if options.effort, err = value(); err == nil && !slices.Contains(agentEfforts, options.effort) {
				err = fmt.Errorf("--effort is %s, not %q", strings.Join(agentEfforts, ", "), options.effort)
			}
		case command == "agent" && (flagIs(arg, "--team")):
			if options.team, err = value(); err == nil {
				if team, role, ok := strings.Cut(options.team, ":"); !ok || !appNamePattern.MatchString(team) || !appRolePattern.MatchString(role) {
					err = fmt.Errorf("--team is <team>:<role>, such as payments:coder, not %q", options.team)
				}
			}
		case command == "agent" && (flagIs(arg, "--payer")):
			if text, err = value(); err == nil {
				options.payer, err = readBoxPayer(text)
			}
		case command == "agent" && (flagIs(arg, "--role")):
			if text, err = value(); err == nil {
				options.role, err = readBoxRole(text)
			}
		case command == "agent" && (flagIs(arg, "--max-time")):
			if text, err = value(); err == nil {
				if options.maxTime, err = time.ParseDuration(text); err != nil || options.maxTime < time.Second {
					err = fmt.Errorf("--max-time is a time, such as 30m, not %q", text)
				}
			}
		case command == "agent" && (flagIs(arg, "--max-budget-usd")):
			if text, err = value(); err == nil {
				if options.budgetUSD, err = strconv.ParseFloat(text, 64); err != nil || options.budgetUSD <= 0 {
					err = fmt.Errorf("--max-budget-usd is dollars, such as 10, not %q", text)
				}
			}
		case command == "agent" && (flagIs(arg, "--session")):
			if text, err = value(); err == nil {
				if options.session, err = filepath.Abs(text); err == nil {
					if strings.Contains(options.session, ":") {
						err = fmt.Errorf("--session can't have a colon in its path: %s", options.session)
					} else {
						err = os.MkdirAll(options.session, 0o700)
					}
				}
			}
		case command == "agent" && (flagIs(arg, "--files")):
			text, err = value()
			if err == nil {
				var dir string
				if dir, err = filepath.Abs(text); err == nil {
					if info, statErr := os.Stat(dir); statErr != nil || !info.IsDir() {
						err = fmt.Errorf("--files is a folder: %s", text)
					} else if strings.Contains(dir, ":") {
						err = fmt.Errorf("--files can't have a colon in its path: %s", dir)
					} else {
						options.mounts = append(options.mounts, dir+":"+agentFilesInBox+":ro")
					}
				}
			}
		case flagIs(arg, "--bundle"):
			text, err = value()
			for _, name := range strings.Split(text, ",") {
				if name = strings.TrimSpace(name); name != "" && !slices.Contains(options.bundles, name) {
					options.bundles = append(options.bundles, name)
				}
			}
		case flagIs(arg, "--name"):
			options.name, err = value()
		case flagIs(arg, "--network"):
			options.network, err = value()
			if err == nil {
				if _, ok := boxPresets[options.network]; !ok {
					return options, fmt.Errorf("--network is locked, dev, or open, not %q", options.network)
				}
			}
		case flagIs(arg, "--image"):
			options.image, err = value()
		case flagIs(arg, "--memory"):
			options.memory, err = value()
		case flagIs(arg, "--allow"):
			text, err = value()
			options.allow = append(options.allow, text)
		case strings.HasPrefix(arg, "-") && arg != "-" && command != "run":
			return options, fmt.Errorf("unknown option %s", arg)
		default:
			// An agent's task, a box's name, or run's command.
			if command == "run" {
				options.words = append(options.words, args[i:]...)
				i = len(args)
			} else {
				options.words = append(options.words, arg)
			}
		}
		if err != nil {
			return options, err
		}
	}
	if command == "run" && len(options.words) == 0 {
		return options, errors.New("usage: hi box run -- <command>")
	}
	if options.here && options.worktree {
		return options, errors.New("--here and --worktree don't go together")
	}
	return options, nil
}
