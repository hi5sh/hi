package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// hi agent brainstorm asks several agents the same question, each in a box
// of its own on a snapshot of the project, without seeing each other's
// answers. Each must write its idea, and may add artifacts that make it
// clearer; then one more agent compiles them into one proposal, or, in a
// team, the lead does. See docs/specs/approved/hi_agent_brainstorm.md.

const (
	brainstormMaxQuestion  = 32 << 10
	brainstormMaxResponse  = 256 << 10
	brainstormMaxArtifacts = 20
	brainstormMaxArtifact  = 5 << 20
	brainstormMaxTotal     = 20 << 20
	// brainstormGeminiModel is the model "gemini" names: Hermes, through
	// OpenRouter, with Google's Gemini.
	brainstormGeminiModel = "google/gemini-4-argon"
)

// brainstormDefaultAgents are the participants when none are named; the
// ones not ready on this machine are left out.
var brainstormDefaultAgents = []string{"codex", "claude", "gemini"}

// brainstorm is brainstorm.json in its folder.
type brainstorm struct {
	ID       string    `json:"id"`
	Name     string    `json:"name,omitempty"` // the project's name, as --name gives it
	Root     string    `json:"root"`
	Head     string    `json:"head"`
	Commit   string    `json:"commit"` // what the agents see: HEAD, --ref, or a snapshot of the working tree
	Ref      string    `json:"ref,omitempty"`
	Dirty    bool      `json:"dirty"`
	By       string    `json:"by,omitempty"`
	Created  time.Time `json:"created"`
	Ended    time.Time `json:"ended,omitzero"`
	Question string    `json:"question"`
	Context  string    `json:"context,omitempty"`
	// Data are folders the agents may read, at /data/<name>, read-only.
	Data []string `json:"data,omitempty"`
	// Web gives the agents the open internet, for looking at other
	// services; never with Data.
	Web        bool    `json:"web,omitempty"`
	MaxSeconds int     `json:"max_seconds"`
	Budget     float64 `json:"budget_usd,omitempty"`
	// NoProposal leaves the proposal to someone else: a team's lead.
	NoProposal bool `json:"no_proposal,omitempty"`

	State  string          `json:"state"` // running, done, stopped, or failed
	Phase  string          `json:"phase,omitempty"`
	Reason string          `json:"reason,omitempty"`
	PID    int             `json:"pid,omitempty"`
	Runs   []brainstormRun `json:"runs"`
}

// brainstormRun is one participant's idea, or the proposal.
type brainstormRun struct {
	ID        string   `json:"id"`   // codex, claude, gemini, claude-2, or proposal
	Kind      string   `json:"kind"` // idea or proposal
	Name      string   `json:"name"` // as the people say it: gemini
	Agent     string   `json:"agent"`
	Model     string   `json:"model,omitempty"`
	Box       string   `json:"box,omitempty"`
	State     string   `json:"state"` // waiting, running, done, failed, skipped, or stopped
	Note      string   `json:"note,omitempty"`
	Artifacts []string `json:"artifacts,omitempty"`
	CostUSD   float64  `json:"cost_usd,omitempty"`
	Seconds   int      `json:"seconds,omitempty"`
	Billing   string   `json:"billing,omitempty"`
	Started   string   `json:"started,omitempty"`
	TimedOut  bool     `json:"timed_out,omitempty"`
}

func brainstormStateFile(parts ...string) string {
	box := boxStateFile()
	if box == "" {
		return ""
	}
	return filepath.Join(append([]string{filepath.Dir(box), "brainstorms"}, parts...)...)
}

// These are replaced in tests.
var (
	brainstormPoll  = 3 * time.Second
	brainstormSpawn = func(id, root string) error {
		executable, err := os.Executable()
		if err != nil {
			return err
		}
		log, err := os.OpenFile(brainstormStateFile(id, "brainstorm.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		defer log.Close()
		command := exec.Command(executable, "agent", "brainstorm", "__run", id)
		command.Dir, command.Stdout, command.Stderr = root, log, log
		command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := command.Start(); err != nil {
			return err
		}
		return command.Process.Release()
	}
)

type brainstormFlags struct {
	question, agents, lead, ref, context string
	budget, limit, name                  string
	data                                 []string
	web, noProposal, yes, detach, json   bool
	md                                   bool
}

func runBrainstorm(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		printBrainstormUsage(stdout)
		return 0
	}
	var flags brainstormFlags
	var words []string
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
		case is("--question"):
			flags.question = value()
		case is("--agents"):
			flags.agents = value()
		case is("--lead"):
			flags.lead = value()
		case is("--ref"):
			flags.ref = value()
		case is("--context"):
			flags.context = value()
		case is("--data"):
			flags.data = append(flags.data, value())
		case is("--budget"):
			flags.budget = value()
		case is("--max"):
			flags.limit = value()
		case is("--name"):
			flags.name = value()
		case arg == "--web":
			flags.web = true
		case arg == "--no-proposal":
			flags.noProposal = true
		case arg == "--yes" || arg == "-y":
			flags.yes = true
		case arg == "--detach":
			flags.detach = true
		case arg == "--json":
			flags.json = true
		case arg == "--md":
			flags.md = true
		case strings.HasPrefix(arg, "-") && arg != "-":
			fmt.Fprintf(stderr, "hi: unknown option %s\n\n", arg)
			printBrainstormUsage(stderr)
			return 2
		default:
			words = append(words, arg)
		}
	}
	one := func(usage string) (string, error) {
		if len(words) != 2 {
			return "", usageError{"usage: hi agent brainstorm " + usage}
		}
		return words[1], nil
	}
	command := ""
	if len(words) > 0 {
		command = words[0]
	}
	var err error
	switch command {
	case "ls":
		err = listBrainstorms(stdout)
	case "show":
		var id string
		if id, err = one("show <id> [--md|--json]"); err == nil {
			err = showBrainstorm(id, flags, stdout)
		}
	case "watch":
		var id string
		if id, err = one("watch <id>"); err == nil {
			err = followBrainstorm(id, stdout)
		}
	case "stop":
		var id string
		if id, err = one("stop <id>"); err == nil {
			err = stopBrainstorm(id, stdout)
		}
	case "rm":
		var id string
		if id, err = one("rm <id> [--yes]"); err == nil {
			err = removeBrainstorm(id, flags.yes, stdin, stdout)
		}
	case "__run":
		var id string
		if id, err = one("__run <id>"); err == nil {
			err = driveBrainstorm(id, stdout)
		}
	default:
		question := strings.Join(words, " ")
		if flags.question != "" {
			if question != "" {
				err = usageError{"give the question once: as words, or --question <file.md>"}
				break
			}
			var data []byte
			if flags.question == "-" {
				data, err = io.ReadAll(io.LimitReader(stdin, brainstormMaxQuestion+1))
			} else {
				data, err = os.ReadFile(flags.question)
			}
			if err != nil {
				break
			}
			question = string(data)
		}
		err = startBrainstorm(strings.TrimSpace(question), flags, stdin, stdout, stderr)
	}
	return exitCode(err, stderr)
}

func printBrainstormUsage(w io.Writer) {
	fmt.Fprintln(w, `hi agent brainstorm asks several agents the same question, each in a box of its
own on a snapshot of this project, without seeing each other's answers. Each
writes its idea, with artifacts that make it clearer if it likes (a sketch, a
diagram, a prototype, a table); then one more agent compiles them into one
proposal. Nothing in the project is changed.

usage:
  hi agent brainstorm "<question>"      ask the agents; or --question <file.md|->
  hi agent brainstorm ls                brainstorms, their state, and cost
  hi agent brainstorm show <id>         the proposal and each idea; --md the whole report, --json the record
  hi agent brainstorm watch <id>        follow one; Ctrl+C stops following, not the brainstorm
  hi agent brainstorm stop <id>         stop it, keeping what's done
  hi agent brainstorm rm <id>           remove one and its report

options:
  --agents a,b,c       who takes part, each with :model if you like; gemini is Hermes with Google's
                       Gemini (default: codex, claude, and gemini, those ready here)
  --lead <agent>       who compiles the proposal (default: the first that took part)
  --no-proposal        leave the proposal to you: the ideas only
  --context <file.md>  what the agents should know that the project doesn't show
  --data <dir>         a folder the agents may read, at /data/<name>, read-only; give it again for more
  --web                let the agents look at the internet, such as other services; not with --data
  --ref <ref>          a commit, branch, or tag instead of the working tree
  --name <name>        what to call the project in box names (default: its folder's name)
  --budget <usd>       no run starts once agents have reported this many dollars
  --max <duration>     the time limit for each run (default 20m)
  --detach             start and return; hi agent brainstorm watch <id> follows it
  --json               the record as JSON on stdout when it ends
  --yes                start without asking

Reports are in ~/.local/state/hi/brainstorms/<id>/ (report.md, proposal.md, and each idea), readable only by you.`)
}

// parseBrainstormAgents reads --agents: claude, codex, hermes, and gemini,
// each with a model if given. Named agents must be ready; without a list,
// the default ones that are ready take part.
func parseBrainstormAgents(list string) (names, kinds, models []string, left []string, err error) {
	given := list != ""
	if !given {
		list = strings.Join(brainstormDefaultAgents, ",")
	}
	for _, item := range strings.Split(list, ",") {
		name, model, _ := strings.Cut(strings.TrimSpace(item), ":")
		if name == "" {
			continue
		}
		kind := name
		if name == "gemini" {
			kind, model = "hermes", firstNonEmpty(model, brainstormGeminiModel)
		}
		if !agentKinds[kind] {
			return nil, nil, nil, nil, fmt.Errorf("--agents takes claude, codex, gemini, hermes, and agy, not %q", name)
		}
		if model != "" && !agentModelName.MatchString(model) {
			return nil, nil, nil, nil, fmt.Errorf("%q isn't a model name", model)
		}
		if err := agentReady(kind); err != nil {
			if given {
				return nil, nil, nil, nil, fmt.Errorf("%s: %w", name, err)
			}
			left = append(left, name)
			continue
		}
		names, kinds, models = append(names, name), append(kinds, kind), append(models, firstNonEmpty(model, defaultAgentModel(kind)))
	}
	if len(kinds) == 0 {
		if given {
			return nil, nil, nil, nil, usageError{"--agents needs at least one agent, such as --agents codex,claude,gemini"}
		}
		_, err := chooseAgent()
		return nil, nil, nil, nil, err
	}
	if len(kinds) > bestOfMaxBoxes {
		return nil, nil, nil, nil, usageError{fmt.Sprintf("a brainstorm takes at most %d agents", bestOfMaxBoxes)}
	}
	return names, kinds, models, left, nil
}

func startBrainstorm(question string, flags brainstormFlags, stdin io.Reader, stdout, stderr io.Writer) error {
	info := stdout
	if flags.json {
		info = stderr
	}
	if question == "" {
		return usageError{`usage: hi agent brainstorm "<question>", or --question <file.md>`}
	}
	if len(question) > brainstormMaxQuestion {
		return fmt.Errorf("the question is %d KB; keep it under %d KB, and put the rest in --context", len(question)>>10, brainstormMaxQuestion>>10)
	}
	bs, left, err := planBrainstorm(question, flags)
	if err != nil {
		return err
	}
	if err := confirmBrainstorm(bs, left, flags.yes, stdin, info); err != nil {
		return err
	}
	bs.Created = time.Now().UTC()
	// Claimed, so two starts that asked at once don't share one.
	if err := claimStateID(brainstormStateFile(), &bs.ID, nextBrainstormID); err != nil {
		return err
	}
	os.Chmod(brainstormStateFile(), 0o700)
	fail := func(err error) error {
		boxGit(bs.Root, "update-ref", "-d", "refs/hi-brainstorm/"+bs.ID)
		os.RemoveAll(brainstormStateFile(bs.ID))
		return err
	}
	if bs.Dirty {
		commit, err := snapshotWorkingTree(bs.Root, bs.Head, brainstormStateFile(bs.ID, "index"), "hi agent brainstorm", "brainstorm@hi5.sh", "hi agent brainstorm "+bs.ID+": the working tree")
		if err != nil {
			return fail(err)
		}
		bs.Commit = commit
	}
	if boxGit(bs.Root, "update-ref", "refs/hi-brainstorm/"+bs.ID, bs.Commit) == "" && boxGit(bs.Root, "rev-parse", "-q", "--verify", "refs/hi-brainstorm/"+bs.ID) == "" {
		return fail(fmt.Errorf("couldn't keep the snapshot at refs/hi-brainstorm/%s", bs.ID))
	}
	if err := os.WriteFile(brainstormStateFile(bs.ID, "question.md"), []byte(bs.Question+"\n"), 0o600); err != nil {
		return fail(err)
	}
	if err := saveBrainstorm(bs); err != nil {
		return fail(err)
	}
	if err := brainstormSpawn(bs.ID, bs.Root); err != nil {
		return fail(fmt.Errorf("starting the brainstorm: %w", err))
	}
	if flags.detach && flags.json {
		return printBrainstormJSON(*bs, stdout)
	}
	if flags.detach || !isTerminal(stdin) && !flags.json {
		fmt.Fprintf(info, "%s runs in the background.\n  hi agent brainstorm watch %s   follow it\n  hi agent brainstorm show %s    the proposal and each idea, once it ends\n  hi agent brainstorm stop %s    stop it and keep what's done\n",
			bs.ID, bs.ID, bs.ID, bs.ID)
		return nil
	}
	if err := followBrainstorm(bs.ID, info); err != nil {
		return err
	}
	if flags.json {
		final, err := loadBrainstorm(bs.ID)
		if err != nil {
			return err
		}
		return printBrainstormJSON(final, stdout)
	}
	return nil
}

// planBrainstorm checks the flags and works out the runs, before anything
// is made.
func planBrainstorm(question string, flags brainstormFlags) (*brainstorm, []string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, nil, err
	}
	root := boxGit(cwd, "rev-parse", "--show-toplevel")
	if root == "" {
		return nil, nil, errors.New("hi agent brainstorm runs in a project's git repository: the agents read a snapshot of it")
	}
	head := boxGit(root, "rev-parse", "--verify", "-q", "HEAD")
	if head == "" {
		return nil, nil, errors.New("the repository has no commits yet; commit something first")
	}
	bs := &brainstorm{ID: nextBrainstormID(), Root: root, Head: head, Question: question, State: "running", Runs: []brainstormRun{}}
	bs.By = firstNonEmpty(boxGit(root, "config", "user.name"), os.Getenv("USER"))
	if flags.ref != "" {
		if bs.Commit = boxGit(root, "rev-parse", "--verify", "-q", flags.ref+"^{commit}"); bs.Commit == "" {
			return nil, nil, fmt.Errorf("--ref %s isn't a commit in this repository", flags.ref)
		}
		bs.Ref = flags.ref
	} else {
		bs.Commit = head
		bs.Dirty = boxGit(root, "status", "--porcelain", "--untracked-files=normal") != ""
	}
	limit := 20 * time.Minute
	if flags.limit != "" {
		if limit, err = time.ParseDuration(flags.limit); err != nil || limit < time.Minute {
			return nil, nil, usageError{fmt.Sprintf("--max is a duration of a minute or more, such as 30m, not %q", flags.limit)}
		}
	}
	bs.MaxSeconds = int(limit / time.Second)
	if flags.budget != "" {
		if bs.Budget, err = strconv.ParseFloat(strings.TrimPrefix(flags.budget, "$"), 64); err != nil || bs.Budget <= 0 {
			return nil, nil, usageError{fmt.Sprintf("--budget is dollars, such as --budget 10, not %q", flags.budget)}
		}
	}
	if bs.Name = strings.TrimSpace(flags.name); len(bs.Name) > 60 || strings.ContainsAny(bs.Name, "/\n") {
		return nil, nil, usageError{"--name is the project's name, such as --name payments"}
	}
	if flags.context != "" {
		data, err := os.ReadFile(flags.context)
		if err != nil {
			return nil, nil, fmt.Errorf("--context: %w", err)
		}
		if len(data) > reviewMaxContext {
			return nil, nil, fmt.Errorf("--context is %d KB; keep it under %d KB", len(data)>>10, reviewMaxContext>>10)
		}
		bs.Context = strings.TrimSpace(string(data))
	}
	bs.Web = flags.web
	names := map[string]bool{}
	for _, folder := range flags.data {
		dir, err := filepath.Abs(folder)
		if err != nil {
			return nil, nil, err
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return nil, nil, fmt.Errorf("--data is a folder: %s", folder)
		}
		if strings.Contains(dir, ":") {
			return nil, nil, fmt.Errorf("--data can't have a colon in its path: %s", dir)
		}
		if names[filepath.Base(dir)] {
			return nil, nil, fmt.Errorf("two --data folders are called %s; each is /data/<its name> in the boxes", filepath.Base(dir))
		}
		names[filepath.Base(dir)] = true
		bs.Data = append(bs.Data, dir)
	}
	if bs.Web && len(bs.Data) > 0 {
		return nil, nil, usageError{"--web doesn't go with --data: an agent reading untrusted pages could be told to pass the data on. Brainstorm with one or the other"}
	}
	bs.NoProposal = flags.noProposal
	if bs.NoProposal && flags.lead != "" {
		return nil, nil, usageError{"--lead names who writes the proposal; --no-proposal leaves it out"}
	}

	names2, kinds, models, left, err := parseBrainstormAgents(flags.agents)
	if err != nil {
		return nil, nil, err
	}
	count := map[string]int{}
	for i := range kinds {
		count[names2[i]]++
		id := names2[i]
		if count[id] > 1 {
			id = fmt.Sprintf("%s-%d", id, count[id])
		}
		billing, _ := agentBilling(kinds[i])
		bs.Runs = append(bs.Runs, brainstormRun{ID: id, Kind: "idea", Name: names2[i], Agent: kinds[i], Model: models[i], State: "waiting", Billing: billing})
	}
	if !bs.NoProposal {
		lead := bs.Runs[0]
		if flags.lead != "" {
			names, kinds, models, _, err := parseBrainstormAgents(flags.lead)
			if err != nil {
				return nil, nil, err
			}
			if len(kinds) != 1 {
				return nil, nil, usageError{"--lead names one agent, such as --lead claude"}
			}
			billing, _ := agentBilling(kinds[0])
			lead = brainstormRun{Name: names[0], Agent: kinds[0], Model: models[0], Billing: billing}
		}
		lead.ID, lead.Kind, lead.State = "proposal", "proposal", "waiting"
		bs.Runs = append(bs.Runs, lead)
	}
	return bs, left, nil
}

// confirmBrainstorm says what the brainstorm will do and cost, and asks.
func confirmBrainstorm(bs *brainstorm, left []string, yes bool, stdin io.Reader, w io.Writer) error {
	what := shortCommit(bs.Commit)
	switch {
	case bs.Ref != "":
		what = bs.Ref + " (" + what + ")"
	case bs.Dirty:
		what += " with your uncommitted changes"
	}
	fmt.Fprintf(w, "Brainstorm %s on %s at %s.\n", bs.ID, homeTilde(bs.Root), what)
	fmt.Fprintf(w, "  question   %s\n", reviewLine(bs.Question, 70))
	var ideas []string
	for _, run := range bs.Runs {
		if run.Kind == "idea" {
			ideas = append(ideas, brainstormRunLabel(run))
		}
	}
	fmt.Fprintf(w, "  ideas      %s, each alone, without seeing the others\n", strings.Join(ideas, ", "))
	if len(left) > 0 {
		fmt.Fprintf(w, "             left out, not ready here: %s\n", strings.Join(left, ", "))
	}
	if bs.NoProposal {
		fmt.Fprintln(w, "  proposal   yours: the ideas only")
	} else {
		fmt.Fprintf(w, "  proposal   %s compiles the ideas into one\n", brainstormRunLabel(bs.Runs[len(bs.Runs)-1]))
	}
	if bs.Web {
		fmt.Fprintln(w, "  boxes      open network, to look at other services; the project's agent settings off")
	} else {
		fmt.Fprintln(w, "  boxes      locked network (each agent's own hosts only); the project's agent settings off")
	}
	for _, dir := range bs.Data {
		fmt.Fprintf(w, "  data       %s, read-only at /data/%s\n", homeTilde(dir), filepath.Base(dir))
	}
	if bs.Context != "" {
		fmt.Fprintf(w, "  context    %s given to every agent\n", plural(len(strings.Split(bs.Context, "\n")), "line"))
	}
	fmt.Fprintf(w, "  limit      %s for each run, the ideas all at once\n", formatDuration(time.Duration(bs.MaxSeconds)*time.Second))
	if bs.Budget > 0 {
		fmt.Fprintf(w, "  budget     $%.2f: no run starts once it's spent; runs already going can take it over\n", bs.Budget)
	} else {
		fmt.Fprintln(w, "  budget     none; --budget sets one")
	}
	seen := map[string]bool{}
	var paid []string
	for _, run := range bs.Runs {
		if !seen[run.Name] {
			seen[run.Name] = true
			paid = append(paid, fmt.Sprintf("%s: %s", run.Name, firstNonEmpty(run.Billing, "unknown")))
		}
	}
	fmt.Fprintf(w, "  paid       %s\n", strings.Join(paid, "; "))
	fmt.Fprintf(w, "  report     %s, readable only by you\n", homeTilde(brainstormStateFile(bs.ID)))
	if yes {
		return nil
	}
	if !isTerminal(stdin) {
		return errors.New("hi agent brainstorm needs confirmation; rerun with --yes once the cost is agreed")
	}
	fmt.Fprint(w, "Start? [y/N] ")
	answer, _ := readLine(stdin)
	if answer = strings.ToLower(strings.TrimSpace(answer)); answer != "y" && answer != "yes" {
		return errors.New("nothing was started")
	}
	return nil
}

func brainstormRunLabel(run brainstormRun) string {
	if run.Model != "" && run.Name == "gemini" {
		return "gemini (" + run.Model + ")"
	}
	return run.Name
}

func nextBrainstormID() string {
	entries, _ := os.ReadDir(brainstormStateFile())
	highest := 0
	for _, entry := range entries {
		if number, err := strconv.Atoi(strings.TrimPrefix(entry.Name(), "b-")); err == nil && number > highest {
			highest = number
		}
	}
	return fmt.Sprintf("b-%d", highest+1)
}

func saveBrainstorm(bs *brainstorm) error {
	return writeJSONFile(brainstormStateFile(bs.ID, "brainstorm.json"), bs, 0o600)
}

func loadBrainstorm(id string) (brainstorm, error) {
	var bs brainstorm
	data, err := os.ReadFile(brainstormStateFile(id, "brainstorm.json"))
	if err != nil {
		return bs, fmt.Errorf("no brainstorm %s; hi agent brainstorm ls lists them", id)
	}
	if err := json.Unmarshal(data, &bs); err != nil {
		return bs, err
	}
	// One whose process is gone, without having ended, was cut off.
	if bs.State == "running" && (bs.PID == 0 && time.Since(bs.Created) > time.Minute || bs.PID > 0 && !processIsHi(bs.PID)) {
		bs.State, bs.Reason = "failed", "the brainstorm's process ended before the brainstorm did"
	}
	return bs, nil
}
