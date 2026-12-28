package cli

// The coder's own copy of an app's project. A coder can write anything in
// the folder it works in, also in its .git: settings that git runs as
// commands, refs and objects that lead into other repositories. So it
// works in a clone, and hi never runs git there: a box without a network,
// which has that clone and nothing else, packs the commits, and hi takes
// them into the app's repository, which no box can write in.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// chatCommitsMost is the most that the commits of one build may weigh.
	chatCommitsMost = 256 << 20
	chatCommitsTime = 3 * time.Minute
)

// chatAppWork is where an app's coder works.
func chatAppWork(id string) string { return filepath.Join(chatAppRunDir(id), "work") }

// chatCloneForCoder makes the coder's copy anew. It shares no file with the
// app's repository.
func chatCloneForCoder(app chatApp) (string, error) {
	work := chatAppWork(app.ID)
	if err := appRemoveAll(work); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(work), 0o700); err != nil {
		return "", err
	}
	repo := chatAppRepo(app.Person, app.ID)
	if out, err := appGitCommand(repo, "clone", "-q", "--no-hardlinks", "--no-tags", "--single-branch", "--branch", "main", "--", repo, work).CombinedOutput(); err != nil {
		return "", fmt.Errorf("git clone: %s", qFirstLine(string(out), err.Error()))
	}
	for _, args := range append([][]string{{"remote", "remove", "origin"}}, chatCoderName...) {
		if out, err := appGitCommand(work, args...).CombinedOutput(); err != nil {
			return "", fmt.Errorf("git %s: %s", args[0], qFirstLine(string(out), err.Error()))
		}
	}
	return work, nil
}

// chatCoderName is whose name is on the coder's commits: not that of
// whoever runs the machine.
var chatCoderName = [][]string{{"config", "user.name", "The coder in Chat"}, {"config", "user.email", "chat@hi.invalid"}}

// chatPackScript packs what is new since the commit $1, and with $2 also
// what isn't committed. It runs in the box. Nothing new is no output.
const chatPackScript = `set -e
if [ -n "$2" ] && [ -n "$(git status --porcelain)" ]; then
  git add -A >&2 && git commit -q --no-verify -m "What the coder left at its end" >&2
fi
[ "$(git rev-parse HEAD)" = "$1" ] || git bundle create -q - HEAD "^$1"`

var chatCommitPattern = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// chatCloneHead is the commit a coder's clone is at, as far as its files
// say it plainly; it only tells hi when to look.
func chatCloneHead(work string) string {
	read := func(name string) string {
		data, err := boxedReadFileLimit(work, filepath.Join(work, ".git", name), 1<<10)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(data))
	}
	head := read("HEAD")
	if ref, ok := strings.CutPrefix(head, "ref: "); ok && filepath.IsLocal(ref) {
		head = read(ref)
	}
	if !chatCommitPattern.MatchString(head) {
		return ""
	}
	return head
}

// chatTakeCommits brings a coder's commits into the app's repository, on
// branch, and says whether there are any. rest takes along what the coder
// didn't commit.
func chatTakeCommits(ctx context.Context, app chatApp, branch string, rest bool) (bool, error) {
	repo, work := chatAppRepo(app.Person, app.ID), chatAppWork(app.ID)
	if !fileExists(work) {
		return false, nil
	}
	base := boxGit(repo, "rev-parse", "main")
	pack := filepath.Join(chatAppRunDir(app.ID), "commits.bundle")
	defer os.Remove(pack)
	if err := chatAppBoxes.pack(ctx, "hi-chatpack-"+app.ID, work, base, rest, pack); err != nil {
		return false, err
	}
	if info, err := os.Stat(pack); err != nil || info.Size() == 0 {
		return false, err
	}
	// What git would only warn of is refused: a .git among the files, or a
	// path that leads out of their folder.
	args := []string{"-c", "fetch.fsckObjects=true", "-c", "gc.auto=0", "-c", "maintenance.auto=false"}
	for _, what := range []string{"hasDot", "hasDotdot", "hasDotgit", "fullPathname", "emptyName"} {
		args = append(args, "-c", "fetch.fsck."+what+"=error")
	}
	defer boxGit(repo, "update-ref", "-d", chatIncoming)
	if out, err := appGitCommand(repo, append(args, "fetch", "-q", "--no-tags", "--no-write-fetch-head", pack, "+HEAD:"+chatIncoming)...).CombinedOutput(); err != nil {
		return false, fmt.Errorf("git fetch: %s", qFirstLine(string(out), err.Error()))
	}
	if err := chatCheckTree(ctx, repo, chatIncoming); err != nil {
		return false, err
	}
	if out, err := appGitCommand(repo, "update-ref", "refs/heads/"+branch, chatIncoming).CombinedOutput(); err != nil {
		return false, fmt.Errorf("git update-ref: %s", qFirstLine(string(out), err.Error()))
	}
	return true, nil
}

// chatIncoming is where a coder's commits lie until they were looked at.
const chatIncoming = "refs/hi/incoming"

var (
	// chatTreeFiles and chatTreeMost are the most files and folders that a
	// project may have, and what they may weigh: a small bundle can unpack
	// to any size.
	chatTreeFiles = 50_000
	chatTreeMost  = int64(1 << 30)
)

// chatCheckTree looks at the files of a commit before they are written
// anywhere: how many, how large, and none that git itself wouldn't take,
// which an older git doesn't check in a bundle.
func chatCheckTree(ctx context.Context, repo, commit string) error {
	ctx, done := context.WithCancel(ctx)
	defer done()
	command := exec.CommandContext(ctx, "git", "-C", repo, "ls-tree", "-r", "-t", "-l", "-z", commit)
	out, err := command.StdoutPipe()
	if err != nil {
		return err
	}
	if err := command.Start(); err != nil {
		return err
	}
	defer func() {
		done() // it may have far to go
		command.Wait()
	}()
	lines := bufio.NewScanner(out)
	lines.Split(func(data []byte, end bool) (int, []byte, error) {
		if i := bytes.IndexByte(data, 0); i >= 0 {
			return i + 1, data[:i], nil
		}
		return 0, nil, nil
	})
	files, total := 0, int64(0)
	for lines.Scan() {
		about, name, _ := strings.Cut(lines.Text(), "\t")
		if fields := strings.Fields(about); len(fields) == 4 {
			size, _ := strconv.ParseInt(fields[3], 10, 64)
			total += size
		}
		if files++; files > chatTreeFiles || total > chatTreeMost {
			return fmt.Errorf("the project has more than %d files, or more than %d MB", chatTreeFiles, chatTreeMost>>20)
		}
		for _, part := range strings.Split(name, "/") {
			if part == ".." || strings.EqualFold(part, ".git") {
				return fmt.Errorf("the project has a file that git doesn't take: %q", clipRunes(name, 100))
			}
		}
	}
	if err := lines.Err(); err != nil {
		return err
	}
	return command.Wait()
}

// chatMerge puts a coder's branch on main. A coder that wrote the commit it
// began with anew has a branch that doesn't follow on main: then what its
// files are becomes the next commit there.
func chatMerge(repo, branch string) error {
	git := func(args ...string) error {
		if out, err := appGitCommand(repo, append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...).CombinedOutput(); err != nil {
			return errors.New(qFirstLine(string(out), err.Error()))
		}
		return nil
	}
	if appGitCommand(repo, "merge-base", "--is-ancestor", "main", branch).Run() == nil {
		return git("merge", "-q", "--ff-only", branch)
	}
	commit := boxGit(repo, "commit-tree", branch+"^{tree}", "-p", "main", "-m", firstNonEmpty(boxGit(repo, "log", "-1", "--format=%s", branch), "A change"))
	if commit == "" {
		return errors.New("the coder's work doesn't follow on the version before")
	}
	return git("merge", "-q", "--ff-only", commit)
}

// pack runs chatPackScript in a box that has the clone and no network, and
// writes its output to a file of hi's.
func (liveChatAppEngine) pack(ctx context.Context, name, work, base string, rest bool, to string) error {
	engine, _, err := detectBoxEngine()
	if err != nil {
		return err
	}
	image, err := engine.ensureBaseImage(io.Discard, io.Discard)
	if err != nil {
		return err
	}
	ctx, done := context.WithTimeout(ctx, chatCommitsTime)
	defer done()
	also := ""
	if rest {
		also = "rest"
	}
	run := append([]string{"run", "--rm", "--init", "--name", name, "--network", "none"}, engine.userArgs()...)
	run = append(run, boxHardening("2g")...)
	run = append(run, "-v", work+":/work", "-w", "/work", "-e", "HOME=/tmp",
		"-e", "GIT_CONFIG_COUNT=1", "-e", "GIT_CONFIG_KEY_0=safe.directory", "-e", "GIT_CONFIG_VALUE_0=*", image, "sh", "-c", chatPackScript, "sh", base, also)
	bin, args := appOutsideService(engine.bin, run)
	engine.output("rm", "-f", name)
	defer engine.output("rm", "-f", name)
	return chatRunTo(exec.CommandContext(ctx, bin, args...), to, chatCommitsMost)
}

// chatRunTo runs a command whose output is a new file, of at most most.
func chatRunTo(command *exec.Cmd, to string, most int64) error {
	os.Remove(to)
	file, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	var stderr strings.Builder
	output := &chatLimitedWriter{to: file, left: most}
	command.Stdout, command.Stderr, command.WaitDelay = output, &chatLimitedWriter{to: &stderr, left: 64 << 10, drop: true}, 5*time.Second
	err = command.Run()
	if output.over {
		return fmt.Errorf("it is more than %d MB", most>>20)
	}
	if err != nil {
		return errors.New(chatLastLines([]byte(stderr.String()), 2, err))
	}
	return nil
}

// chatLimitedWriter takes left bytes, and then ends its writer or, with
// drop, passes the rest over.
type chatLimitedWriter struct {
	to   io.Writer
	left int64
	drop bool
	over bool
}

func (w *chatLimitedWriter) Write(data []byte) (int, error) {
	if int64(len(data)) > w.left {
		w.over = true
		if !w.drop {
			return 0, errors.New("too much")
		}
		w.to.Write(data[:w.left])
		w.left = 0
		return len(data), nil
	}
	w.left -= int64(len(data))
	return w.to.Write(data)
}
