package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"
)

// hi agent best-of runs one task in several boxes at once, checks each
// result the same way, and helps a person keep the best one. hi runs the
// check itself, in the box, after the agent ends, so an agent that says
// its tests pass is checked, not believed. With --score it runs rounds
// and keeps a result only when it beats the best so far
// (agent_best_of_loop.go). See docs/specs/approved/hi_agent_best_of.md.

const (
	bestOfMaxBoxes = 8
	// bestOfTail is how many lines of the check's output a run keeps.
	bestOfTail = 50
)

// bestOfRun is run.json in the run's state folder.
type bestOfRun struct {
	ID         string        `json:"id"`
	Prompt     string        `json:"prompt"`
	TaskFile   string        `json:"task_file,omitempty"`
	Root       string        `json:"root"`
	Base       string        `json:"base"`
	Check      string        `json:"check,omitempty"`
	Score      string        `json:"score,omitempty"`
	MaxSeconds int           `json:"max_seconds,omitempty"`
	Created    time.Time     `json:"created"`
	Options    bestOfOptions `json:"options"`
	// Boxes are the run's boxes, or for a run with rounds, the current
	// round's.
	Boxes     []bestOfBox `json:"boxes"`
	Loop      *bestOfLoop `json:"loop,omitempty"`
	Kept      string      `json:"kept,omitempty"`
	Discarded bool        `json:"discarded,omitempty"`
	// Best and Warnings are worked out each time the table is shown.
	Best     string   `json:"best,omitempty"`
	Warnings []string `json:"warnings"`
}

// bestOfOptions are the box options every box of the run gets, kept so
// rounds started later get them too.
type bestOfOptions struct {
	Agents  []string `json:"agents"` // one per box, in order
	Models  []string `json:"models"`
	Network string   `json:"network,omitempty"`
	Allow   []string `json:"allow,omitempty"`
	GPU     bool     `json:"gpu,omitempty"`
	Data    bool     `json:"data,omitempty"`
	Image   string   `json:"image,omitempty"`
	Memory  string   `json:"memory,omitempty"`
	Bundles []string `json:"bundles,omitempty"`
}

func (o bestOfOptions) box() boxOptions {
	return boxOptions{network: o.Network, allow: o.Allow, gpu: o.GPU, data: o.Data, image: o.Image,
		memory: firstNonEmpty(o.Memory, "16g"), bundles: o.Bundles}
}

// bestOfBox is one box of a run and what was measured once it finished.
type bestOfBox struct {
	Rank         int          `json:"rank"`
	Name         string       `json:"name"`
	Agent        string       `json:"agent"`
	Model        string       `json:"model,omitempty"`
	Branch       string       `json:"branch"`
	State        string       `json:"state"`                  // running, finished, or gone
	AgentStatus  string       `json:"agent_status,omitempty"` // done, failed, or timed_out
	AgentExit    int          `json:"agent_exit"`
	AgentSeconds int          `json:"agent_seconds,omitempty"`
	Seconds      int          `json:"seconds,omitempty"` // the whole box, with the check
	Contract     string       `json:"contract,omitempty"`
	Idea         string       `json:"idea,omitempty"` // the agent's summary, on one line
	Check        *bestOfCheck `json:"check"`
	Score        *float64     `json:"score,omitempty"`
	ScoreSeconds int          `json:"score_seconds,omitempty"`
	ScoreOutput  string       `json:"score_output,omitempty"` // the last 50 lines
	// Snapshot is the git tree of the files as the agent left them, taken
	// in the box before the check and score could write anything.
	Snapshot     string   `json:"snapshot,omitempty"`
	Files        int      `json:"files"`
	Added        int      `json:"added"`
	Removed      int      `json:"removed"`
	ChangedFiles []string `json:"changed_files"`
	Flags        []string `json:"flags"`
	Outside      []string `json:"outside,omitempty"` // changed files outside --edit
	// Validation is --validate's result, from a container of its own.
	Validation *bestOfValidation `json:"validation,omitempty"`
	Tokens     *agentTokens      `json:"tokens,omitempty"`
	CostUSD    float64           `json:"cost_usd,omitempty"`
	// Billing is how the agent is paid for here, such as a Claude Max
	// subscription or OpenRouter; Metered means its dollars are billed,
	// not a value at API prices.
	Billing   string `json:"billing,omitempty"`
	Metered   bool   `json:"metered,omitempty"`
	Discarded bool   `json:"discarded,omitempty"`
}

type bestOfCheck struct {
	Exit    int    `json:"exit"`
	Seconds int    `json:"seconds"`
	Output  string `json:"output"` // the last 50 lines
}

func (b bestOfBox) passed() bool { return b.Check != nil && b.Check.Exit == 0 }

// good reports whether a box's result counts: it finished, passed the
// check, has a score when the run is scored, and stayed inside --edit.
func (run bestOfRun) good(box bestOfBox) bool {
	switch {
	case box.State != "finished" || box.Discarded || len(box.Outside) > 0:
		return false
	case run.Check != "" && !box.passed():
		return false
	case run.Score != "" && box.Score == nil:
		return false
	}
	return true
}

// better reports whether score a beats b in the run's direction.
func (run bestOfRun) better(a, b float64) bool {
	if run.Loop != nil && !run.Loop.Lower {
		return a > b
	}
	return a < b
}

func bestOfStateFile(parts ...string) string {
	box := boxStateFile()
	if box == "" {
		return ""
	}
	return filepath.Join(append([]string{filepath.Dir(box), "best-of"}, parts...)...)
}

// bestOfFlags are best-of's own flags; the rest are hi agent's.
type bestOfFlags struct {
	agents, check, limit, score      string
	rounds, within, budget, patience string
	minGain, then                    string
	validate, validateData           string
	validateSlack                    string
	folds, fold, foldEvery           string
	edit                             []string
	lower, higher, now, roundsGiven  bool
}

func runBestOf(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		printBestOfUsage(stdout)
		return 0
	}
	var rest []string
	var flags bestOfFlags
	yes := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		value := func() string {
			if _, after, ok := strings.Cut(arg, "="); ok {
				return after
			}
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		is := func(name string) bool { return arg == name || strings.HasPrefix(arg, name+"=") }
		switch {
		case arg == "--":
			rest = append(rest, args[i:]...)
			i = len(args)
		case is("--agents"):
			flags.agents = value()
		case is("--check"), is("--score"):
			name, text := strings.SplitN(arg, "=", 2)[0], value()
			if strings.TrimSpace(text) == "" {
				fmt.Fprintf(stderr, "hi: %s needs a command, such as %s \"go test ./...\"\n", name, name)
				return 2
			}
			if name == "--check" {
				flags.check = text
			} else {
				flags.score = text
			}
		case is("--max"):
			flags.limit = value()
		case is("--rounds"):
			flags.rounds, flags.roundsGiven = value(), true
		case is("--for"):
			flags.within = value()
		case is("--budget"):
			flags.budget = value()
		case is("--patience"):
			flags.patience = value()
		case is("--min-gain"):
			flags.minGain = value()
		case is("--validate"):
			if flags.validate = value(); strings.TrimSpace(flags.validate) == "" {
				fmt.Fprintln(stderr, `hi: --validate needs a command, such as --validate "make validate"`)
				return 2
			}
		case is("--validate-data"):
			flags.validateData = value()
		case is("--validate-slack"):
			flags.validateSlack = value()
		case is("--folds"):
			flags.folds = value()
		case is("--fold"):
			if flags.fold = value(); strings.TrimSpace(flags.fold) == "" {
				fmt.Fprintln(stderr, `hi: --fold needs a command, such as --fold "make fold"`)
				return 2
			}
		case is("--fold-every"):
			flags.foldEvery = value()
		case is("--then"):
			if flags.then = value(); strings.TrimSpace(flags.then) == "" {
				fmt.Fprintln(stderr, `hi: --then needs a command, such as --then "make results"`)
				return 2
			}
		case is("--edit"):
			for _, path := range strings.Split(value(), ",") {
				if path = strings.TrimPrefix(strings.TrimSpace(path), "./"); path != "" {
					flags.edit = append(flags.edit, path)
				}
			}
		case arg == "--lower":
			flags.lower = true
		case arg == "--higher":
			flags.higher = true
		case arg == "--now":
			flags.now = true
		case arg == "--yes" || arg == "-y":
			yes = true
		default:
			rest = append(rest, arg)
		}
	}
	options, err := parseBoxOptions("agent", rest)
	if err != nil {
		fmt.Fprintf(stderr, "hi: %v\n\n", err)
		printBestOfUsage(stderr)
		return 2
	}
	options.yes = yes
	command := ""
	if len(options.words) > 0 {
		command = options.words[0]
	}
	switch command {
	case "ls":
		return exitCode(listBestOf(options, stdout), stderr)
	case "show":
		return exitCode(showBestOf(options, stdout), stderr)
	case "keep":
		return exitCode(keepBestOf(options, stdin, stdout), stderr)
	case "rm":
		return exitCode(removeBestOf(options, stdin, stdout), stderr)
	case "watch":
		if len(options.words) != 2 {
			return exitCode(usageError{"usage: hi agent best-of watch <run>"}, stderr)
		}
		return exitCode(watchBestOf(options.words[1], stdin, stdout), stderr)
	case "stop":
		return exitCode(stopBestOf(options, flags.now, stdout), stderr)
	case "resume":
		return exitCode(resumeBestOf(options, flags, stdin, stdout), stderr)
	case "__loop":
		if len(options.words) != 2 {
			return 2
		}
		return exitCode(driveBestOf(options.words[1], stdout), stderr)
	}
	return exitCode(startBestOf(options, flags, stdin, stdout, stderr), stderr)
}

func printBestOfUsage(w io.Writer) {
	fmt.Fprintln(w, `hi agent best-of runs the same task in n boxes at once, runs a check in each
when its agent finishes, and ranks the results, so you keep the best one.
With --score it runs rounds, and keeps a result only when it beats the best so far.

usage:
  hi agent best-of <n> "<task>"     start n boxes (2 to 8) on the same task and wait for the table
  hi agent best-of <n> <brief.md>   the task is the file's contents; - reads it from stdin
  hi agent best-of ls [--json]      runs, their boxes, and their state
  hi agent best-of show <run> [--full]
                                    the table again; --full adds each box's diff
  hi agent best-of keep <run> <box> keep one box and its branch, remove the others
  hi agent best-of rm <run>         remove every box of a run and its branches

options:
  --agents claude,codex  the agents, taken in turn (default: the first one ready); a model
                         after a colon, such as hermes:qwen/qwen3.8-max-0902 (OpenRouter)
  --check "<command>"    how to check a result (default: make check, without --score);
                         hi runs it in each box after its agent ends, on the box's network
  --max <duration>       a time limit for each agent, such as 45m or 2h
  --yes                  start without asking; agents pass it only after their person agreed
  --detach               start and return; hi agent best-of show <run> has the table
  --json                 the run as JSON on stdout
  --model, --bundle, --network, --allow, --gpu, --data, --image, --memory
                         as for hi agent, for every box

rounds (n can be 1):
  --score "<command>"    hi runs it in each box after the check and takes the last
                         number it prints; with --gpu, one box at a time
  --lower | --higher     which way is better
  --rounds <n>|forever   how many rounds (default 1)
  --for <duration>       start no round after this long, such as 8h
  --budget <dollars>     start no round once agents have used this much at API prices
                         (what Claude Code reports; on a subscription, usage, not a bill)
  --patience <n>         stop after n rounds without a gain
  --min-gain <number>    a smaller gain is noise (default: any gain counts)
  --edit a,b             the files and folders an agent may change; anything else
                         disqualifies its result
  --then "<command>"     run it on this machine, in the project, when the rounds end
                         for any reason; HI_BEST_OF_RUN holds the run, the output
                         goes to the run's log

validation (with --score and --edit): keep a gain only if it holds on data agents never see
  --validate "<command>" after each round, hi runs it on each box's result in a container
                         of its own (no network, no .git, only the --edit files from the
                         box) and takes the last number it prints; same direction as
                         the score. The round's winner is kept only if it also passes here
  --validate-data <dir>  a folder outside the project, read-only at /box/data in the
                         validation container only; agents' boxes never get it
  --validate-slack <n>   how much lower than the highest so far (of the baseline and every
                         kept version) the validation number may be and still pass
                         (default 0: no lower at all)
  --folds <n>            walk the validation window forward through n folds, so it
                         doesn't wear out; each fold starts from a new baseline
  --fold "<command>"     moves to the next fold: hi runs it on this machine in a worktree
                         of the gains' tip, with HI_FOLD (the fold's number), HI_FOLDS,
                         HI_BEST_OF_RUN, HI_PROJECT, and HI_VALIDATE_DATA set, and commits
                         what it changed
  --fold-every <k>       move on after k rounds (default: when --patience runs out)
  hi agent best-of watch <run>      follow a run; q leaves the view, the run goes on
  hi agent best-of stop <run> [--now]
                                    stop after this round; --now stops the boxes too
  hi agent best-of resume <run> [--rounds n] [--for d] [--budget $] [--patience n] [--then cmd]
                                    go on from the best so far

Each box works on its own branch, best-of/<run>/<i>, from your last commit.
Nothing is merged or pushed: keep one, review it with hi box diff, and merge it.
With --score, hi alone commits: each gain is one commit on best-of/<run>/best.`)
}
