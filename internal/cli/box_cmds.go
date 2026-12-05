package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

// hi box ls, stop, logs, allow and the rest.

func listBoxes(stdout io.Writer) error {
	entries, _ := os.ReadDir(boxStateFile())
	table := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	count := 0
	for _, entry := range entries {
		meta, err := loadBoxMeta(entry.Name())
		if err != nil {
			continue
		}
		if count == 0 {
			fmt.Fprintln(table, "NAME\tAGENT\tSTATE\tBRANCH\tCHANGES\tAGE")
		}
		count++
		state := "gone"
		if path, err := boxLookPath(meta.Engine); err == nil {
			engine := boxEngine{name: meta.Engine, bin: path}
			state = firstNonEmpty(engine.state("hi-box-"+meta.Name), "gone")
			// A box that ended leaves its proxy to stop; one with no
			// container yet, still pulling its image, needs it.
			if (state == "exited" || state == "stopped") && engine.state("hi-box-"+meta.Name+"-proxy") == "running" {
				engine.output("stop", "-t", "2", "hi-box-"+meta.Name+"-proxy")
			}
		}
		changes := "-"
		if meta.Worktree {
			changes = firstNonEmpty(boxShortStat(meta), "none")
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\t%s\n", meta.Name, meta.Agent, state, firstNonEmpty(meta.Branch, "-"), changes, formatDuration(time.Since(meta.Created)))
	}
	leads := appLeadBoxes()
	if count == 0 && len(leads) == 0 {
		fmt.Fprintln(stdout, "No boxes. Start one with hi box shell, hi box run, or hi agent.")
		return nil
	}
	if count == 0 {
		fmt.Fprintln(stdout, "No boxes of your own.")
	} else if err := table.Flush(); err != nil {
		return err
	}
	if len(leads) > 0 {
		fmt.Fprintln(stdout, "\nApp leads, run by hi app (hi app status <app>; hi app down <app> stops one):")
		for _, line := range leads {
			fmt.Fprintln(stdout, "  "+line)
		}
	}
	return nil
}

// boxShortStat is "3 files +40 -2, 1 new" for a worktree box, counting
// uncommitted work too.
func boxShortStat(meta boxMeta) string {
	if !fileExists(meta.Workdir) {
		return ""
	}
	stat := boxGit(meta.Workdir, "diff", "--shortstat", meta.Base)
	number := func(pattern string) string {
		if match := regexp.MustCompile(`(\d+) ` + pattern).FindStringSubmatch(stat); match != nil {
			return match[1]
		}
		return "0"
	}
	var parts []string
	if stat != "" {
		parts = append(parts, fmt.Sprintf("%s files +%s -%s", number("files? changed"), number("insertions?"), number("deletions?")))
	}
	if untracked := boxUntracked(meta.Workdir); len(untracked) > 0 {
		parts = append(parts, fmt.Sprintf("%d new", len(untracked)))
	}
	return strings.Join(parts, ", ")
}

func attachBox(engine boxEngine, meta boxMeta, stdin io.Reader, stdout, stderr io.Writer) error {
	container := "hi-box-" + meta.Name
	switch state := engine.state(container); {
	case state == "running" && !meta.Background:
		fmt.Fprintln(stdout, "Taking over the box's terminal.")
		return engine.interactive(stdin, stdout, stderr, "attach", container)
	case state == "running":
		return engine.interactive(nil, stdout, stderr, "logs", "-f", container)
	case state == "":
		return fmt.Errorf("box %s's container is gone; hi box rm %s cleans up", meta.Name, meta.Name)
	default:
		fmt.Fprintf(stdout, "%s has %s. Its output:\n", meta.Name, state)
		return engine.interactive(nil, stdout, stderr, "logs", container)
	}
}

func diffBox(meta boxMeta, full bool, stdout io.Writer) error {
	if !meta.Worktree {
		changes, ok, complete := folderChanges(meta.Name, meta.Root)
		switch {
		case ok && len(changes) == 0:
			fmt.Fprintf(stdout, "%s has changed nothing in %s.\n", meta.Name, meta.Root)
		case ok:
			fmt.Fprintf(stdout, "Changed in %s since %s started:\n", meta.Root, meta.Name)
			for _, change := range changes {
				fmt.Fprintf(stdout, "  %-8s %s\n", change.Status, change.Path)
			}
			if !complete {
				fmt.Fprintln(stdout, "The folder has too many files to compare them all.")
			}
		case meta.NotGit:
			fmt.Fprintf(stdout, "%s worked in %s itself.\n", meta.Name, meta.Root)
		default:
			fmt.Fprintf(stdout, "%s worked in %s itself; see its changes there with git status.\n", meta.Name, meta.Root)
		}
		return nil
	}
	if !fileExists(meta.Workdir) {
		return fmt.Errorf("the worktree %s is gone", meta.Workdir)
	}
	commits := boxGit(meta.Workdir, "log", "--oneline", meta.Base+"..HEAD")
	// Unquoted, tab-separated, and no renames: a path with a space, an
	// accent, or moved is read whole, so its warning shows.
	files := boxGit(meta.Workdir, "-c", "core.quotePath=false", "diff", "--no-renames", "--name-status", meta.Base)
	for _, path := range boxUntracked(meta.Workdir) {
		files = strings.TrimSpace(files + "\nnew\t" + path)
	}
	if commits == "" && files == "" {
		fmt.Fprintf(stdout, "%s has changed nothing yet.\n", meta.Name)
		return nil
	}
	fmt.Fprintf(stdout, "%s on %s, from %s:\n", meta.Name, meta.Branch, meta.Base[:min(12, len(meta.Base))])
	if commits != "" {
		fmt.Fprintf(stdout, "\nCommits\n%s\n", qIndent(commits, "  "))
	}
	if uncommitted := boxGit(meta.Workdir, "status", "--porcelain"); uncommitted != "" {
		fmt.Fprintln(stdout, "\nNot committed yet: the files marked below include work in the worktree.")
	}
	fmt.Fprintln(stdout, "\nFiles")
	var risky []string
	for _, line := range strings.Split(files, "\n") {
		status, path, ok := strings.Cut(line, "\t")
		if !ok || path == "" {
			continue
		}
		fields := []string{status}
		mark := ""
		if boxRiskyFiles.MatchString(path) {
			mark = "   ⚠ runs on the host later"
			risky = append(risky, path)
		}
		fmt.Fprintf(stdout, "  %s %s%s\n", fields[0], path, mark)
	}
	if len(risky) > 0 {
		fmt.Fprintf(stdout, "\nRead %s before you run anything from this branch on your machine.\n", strings.Join(risky, ", "))
	}
	fmt.Fprintf(stdout, "\nThe work is on the branch %s in %s. Merge it there after review:\n  git merge %s\n", meta.Branch, meta.Root, meta.Branch)
	if full {
		var out bytes.Buffer
		boxCommand(nil, &out, io.Discard, "git", "-C", meta.Workdir, "diff", meta.Base)
		fmt.Fprintf(stdout, "\n%s", out.String())
	}
	return nil
}

func stopBox(engine boxEngine, meta boxMeta, stdout io.Writer) error {
	engine.output("stop", "-t", "5", "hi-box-"+meta.Name)
	engine.output("stop", "-t", "2", "hi-box-"+meta.Name+"-proxy")
	fmt.Fprintf(stdout, "Stopped %s. Its files and branch are kept; hi box rm %s removes it.\n", meta.Name, meta.Name)
	return nil
}

func teardownBox(engine boxEngine, meta boxMeta) {
	engine.output("rm", "-f", "hi-box-"+meta.Name)
	engine.output("rm", "-f", "hi-box-"+meta.Name+"-proxy")
	engine.output("network", "rm", "hi-box-"+meta.Name)
}

func removeBox(engine boxEngine, meta boxMeta, force bool, stdout io.Writer) error {
	if meta.Worktree && fileExists(meta.Workdir) && !force {
		if !boxWorktreeClean(meta.Workdir) {
			return fmt.Errorf("%s has work that isn't committed in %s, or git can't say (git -C %s status); commit it on the branch, or remove the box anyway with --force", meta.Name, meta.Workdir, meta.Workdir)
		}
	}
	teardownBox(engine, meta)
	syncCodexAuth(meta)
	removeBoxWorktree(meta, force)
	if err := os.RemoveAll(boxStateFile(meta.Name)); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Removed %s.", meta.Name)
	if meta.Worktree && boxGit(meta.Root, "rev-parse", "--verify", "-q", meta.Branch) != "" {
		if boxGit(meta.Root, "rev-parse", meta.Branch) == meta.Base {
			boxGit(meta.Root, "branch", "-D", meta.Branch)
		} else {
			fmt.Fprintf(stdout, " Its branch %s is kept; delete it with git branch -D %s.", meta.Branch, meta.Branch)
		}
	}
	fmt.Fprintln(stdout)
	return nil
}

func removeBoxWorktree(meta boxMeta, force bool) {
	if !meta.Worktree || meta.Workdir == "" {
		return
	}
	args := []string{"worktree", "remove", meta.Workdir}
	if force {
		args = []string{"worktree", "remove", "--force", meta.Workdir}
	}
	boxGit(meta.Root, args...)
	boxGit(meta.Root, "worktree", "prune")
	// A box that never started, or is removed by force, takes its branch
	// when nothing was committed on it: the next start makes the same one.
	if force && meta.Branch != "" && meta.Base != "" && boxGit(meta.Root, "rev-parse", "--verify", "-q", meta.Branch) == meta.Base {
		boxGit(meta.Root, "branch", "-D", meta.Branch)
	}
}

var boxDomainPattern = regexp.MustCompile(`^(\*\.)?([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}$`)

// allowBox adds a domain to a box's allowlist, which its proxy rereads at
// once, or lists what the box was refused.
func allowBox(options boxOptions, stdout io.Writer) error {
	if len(options.words) == 0 || len(options.words) > 2 {
		return usageError{"usage: hi box allow <name> [<domain>]"}
	}
	meta, err := loadBoxMeta(options.words[0])
	if err != nil {
		return err
	}
	if len(options.words) == 1 {
		blocked := map[string]int{}
		for _, line := range boxReadLines(boxStateFile(meta.Name, "network.log"), 5000) {
			fields := strings.Fields(line)
			if len(fields) == 3 && fields[1] == "blocked" {
				blocked[fields[2]]++
			}
		}
		if len(blocked) == 0 {
			fmt.Fprintf(stdout, "%s hasn't been refused anything.\n", meta.Name)
			return nil
		}
		fmt.Fprintf(stdout, "%s was refused:\n", meta.Name)
		hosts := make([]string, 0, len(blocked))
		for host := range blocked {
			hosts = append(hosts, host)
		}
		sort.Strings(hosts)
		for _, host := range hosts {
			fmt.Fprintf(stdout, "  %s (%s)\n", host, strconv.Itoa(blocked[host])+" times")
		}
		fmt.Fprintf(stdout, "Allow one with hi box allow %s <domain>.\n", meta.Name)
		return nil
	}
	domain := strings.ToLower(strings.TrimSpace(options.words[1]))
	if !boxDomainPattern.MatchString(domain) {
		return fmt.Errorf("%q is not a domain such as files.pythonhosted.org", domain)
	}
	if app := boxFrozenBy(boxStateFile(meta.Name, "allow")); app != "" {
		return fmt.Errorf("%s is a box of the app %s, which is frozen: its boxes reach nothing until hi app unfreeze %s", meta.Name, app, app)
	}
	file, err := os.OpenFile(boxStateFile(meta.Name, "allow"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.WriteString(domain + "\n"); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s may now reach %s and its subdomains. No restart needed.\n", meta.Name, strings.TrimPrefix(domain, "*."))
	return nil
}

// boxUntracked lists new files the box hasn't added to git, without
// touching its index.
func boxUntracked(dir string) []string {
	out := boxGit(dir, "-c", "core.quotePath=false", "ls-files", "--others", "--exclude-standard")
	if out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

// removeAllBoxes removes every box after one confirmation. Boxes with
// uncommitted work are kept unless --force; branches with commits are kept
// as with a single rm.
func removeAllBoxes(options boxOptions, stdin io.Reader, stdout io.Writer) error {
	if len(options.words) > 0 {
		return usageError{"hi box rm --all takes no box names"}
	}
	entries, _ := os.ReadDir(boxStateFile())
	var boxes []boxMeta
	for _, entry := range entries {
		if meta, err := loadBoxMeta(entry.Name()); err == nil {
			boxes = append(boxes, meta)
		}
	}
	if len(boxes) == 0 {
		fmt.Fprintln(stdout, "No boxes to remove.")
		return nil
	}
	var remove []boxMeta
	fmt.Fprintln(stdout, "hi box rm --all removes these boxes, with their containers and worktrees:")
	for _, meta := range boxes {
		dirty := meta.Worktree && fileExists(meta.Workdir) && !boxWorktreeClean(meta.Workdir)
		note := ""
		switch {
		case dirty && !options.force:
			note = "   kept: uncommitted work (use --force to remove it too)"
		case dirty:
			note = "   ⚠ uncommitted work is lost"
			remove = append(remove, meta)
		default:
			remove = append(remove, meta)
		}
		fmt.Fprintf(stdout, "  %s (%s, %s)%s\n", meta.Name, meta.Agent, firstNonEmpty(meta.Branch, meta.Root), note)
	}
	if len(remove) == 0 {
		fmt.Fprintln(stdout, "Nothing to remove.")
		return nil
	}
	if !options.yes {
		if !isTerminal(stdin) {
			return errors.New("removing every box needs confirmation; rerun with --yes")
		}
		fmt.Fprintf(stdout, "Remove %d boxes? Branches with commits are kept. [y/N] ", len(remove))
		answer, _ := readLine(stdin)
		if answer = strings.ToLower(strings.TrimSpace(answer)); answer != "y" && answer != "yes" {
			fmt.Fprintln(stdout, "Nothing removed.")
			return nil
		}
	}
	var failed []string
	for _, meta := range remove {
		engine := boxEngine{name: meta.Engine}
		path, err := boxLookPath(meta.Engine)
		if err != nil {
			failed = append(failed, meta.Name+" ("+meta.Engine+" is not installed)")
			continue
		}
		engine.bin = path
		if err := removeBox(engine, meta, options.force, stdout); err != nil {
			failed = append(failed, meta.Name+" ("+err.Error()+")")
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("could not remove %s", strings.Join(failed, ", "))
	}
	return nil
}

// mergeBundleNames gives the project's bundles, then the ones --bundle adds,
// each once.
func mergeBundleNames(project, flags []string) []string {
	var names []string
	for _, name := range append(append([]string{}, project...), flags...) {
		if name = strings.TrimSpace(name); name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// boxFrozenBy names the app whose freeze emptied this allowlist, or "".
// A host added to it then would let the box out again, until the app's
// service next started and emptied the list once more.
func boxFrozenBy(allowFile string) string {
	for _, app := range adminAppNames() {
		state := loadAppWatchStop(app)
		if _, held := state.Allow[allowFile]; held && state.Frozen {
			return app
		}
	}
	return ""
}
