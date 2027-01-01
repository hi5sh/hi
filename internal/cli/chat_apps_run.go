package cli

// An app of the chat while it runs: its box, a new version taking over from
// the old one with the data, sleep and wake. The box is a hi app's (appBox)
// with less: no network at all, no key, and no port on this machine, which
// every user of it could open. hi reaches the app through a socket in a
// folder that the box has too.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

const (
	// chatAppIdle is how long an app stays up after the last visit.
	chatAppIdle = 30 * time.Minute
	// chatAppPacked is how long asleep an app keeps its packages, which
	// are fetched again when it wakes.
	chatAppPacked = 7 * 24 * time.Hour
	// chatAppCopies is how many copies of the data an app keeps, while they
	// are under chatAppCopiesMost together.
	chatAppCopies     = 5
	chatAppCopiesMost = 200 << 20
	// chatAppServeDir is the box's folder with the socket.
	chatAppServeDir = "/run/hi-serve"
	// chatRunMost is the most that an app's running copy may weigh, with
	// its packages.
	chatRunMost = 3 << 30
)

// chatInstallMost is how long fetching an app's packages may take.
var chatInstallMost = 5 * time.Minute

// chatAppReady is how long a version may take to answer.
var chatAppReady = time.Minute

func chatAppBoxName(id string) string { return "hi-chatapp-" + id }

// chatApps are the apps as the service holds them: which are up, and what
// is being built.
type chatApps struct {
	s   *chatServer
	mu  sync.Mutex
	up  map[string]*chatAppUp
	one map[string]*sync.Mutex // each app starts, stops and changes once at a time
	// going are the builds this service follows, by app, and live what
	// the coder does now.
	going map[string]*chatBuilder
	// moving are those that become hi apps now.
	moving map[string]bool
	plans  map[string]chatPlanSeen
	doors  chatAppDoors
	// videos says that somebody asks now what the videos cost.
	videos atomic.Bool
	// book is who can be given an app that is promoted.
	book appUsersBook
	ctx  context.Context
	all  sync.WaitGroup
}

func (a *chatApps) init(s *chatServer) {
	a.s, a.ctx = s, context.Background()
	a.up, a.one, a.going, a.plans = map[string]*chatAppUp{}, map[string]*sync.Mutex{}, map[string]*chatBuilder{}, map[string]chatPlanSeen{}
	a.moving = map[string]bool{}
	a.book.people, a.book.groups = chatSlackEveryone, chatSlackGroups
	a.doors.init()
}

// chatAppUp is an app that runs.
type chatAppUp struct {
	person  string
	version int
	http    *http.Transport
	mcp     *appMCPServer // its tools
	out     *chatAppOut   // the sites it may reach

	mu   sync.Mutex
	used time.Time
	open int // requests being answered
	// over ends with this start of the app: another one may be behind the
	// same socket by then.
	over context.Context
	end  context.CancelFunc
}

func newChatAppUp(app chatApp, version int, socket string) *chatAppUp {
	up := &chatAppUp{person: app.Person, version: version, http: chatAppTransport(socket), used: time.Now()}
	up.mcp = chatAppMCPServer(app, up.http)
	up.over, up.end = context.WithCancel(context.Background())
	return up
}

func (u *chatAppUp) visit() (done func()) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.used = time.Now()
	u.open++
	return sync.OnceFunc(func() {
		u.mu.Lock()
		defer u.mu.Unlock()
		u.used = time.Now()
		u.open--
	})
}

func (u *chatAppUp) seen() (used time.Time, open int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.used, u.open
}

// only holds an app for a start, a stop, or a change of version.
func (a *chatApps) only(id string) (unlock func()) {
	one := a.lockOf(id)
	one.Lock()
	return one.Unlock
}

// onlyIfFree is only for who doesn't wait.
func (a *chatApps) onlyIfFree(id string) (unlock func(), free bool) {
	one := a.lockOf(id)
	return one.Unlock, one.TryLock()
}

func (a *chatApps) lockOf(id string) *sync.Mutex {
	a.mu.Lock()
	defer a.mu.Unlock()
	one := a.one[id]
	if one == nil {
		one = &sync.Mutex{}
		a.one[id] = one
	}
	return one
}

func (a *chatApps) isUp(id string) *chatAppUp {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.up[id]
}

// ---------------------------------------------------------------------------
// the engine, as the apps use it; tests replace it

type chatAppEngine interface {
	// ready is why this machine can't have boxes, or nil.
	ready() error
	// start starts an app's box, and running, stop and logs are of it.
	start(box appBox) error
	running(name string) bool
	stop(name string)
	logs(name string, lines int) string
	// still does something while the box stands still.
	still(name string, work func() error) error
	// fetch runs a program in a project's folder with the package
	// registries to reach, in a box that is gone afterwards.
	fetch(ctx context.Context, name, dir, script string) error
	// pack writes the commits that a coder's clone has and base hasn't to
	// a file, as a bundle: chatPackScript, in a box without a network.
	pack(ctx context.Context, name, work, base string, rest bool, to string) error
}

var chatAppBoxes chatAppEngine = liveChatAppEngine{}

type liveChatAppEngine struct{}

func (liveChatAppEngine) ready() error {
	_, _, err := detectBoxEngine()
	return err
}

func (liveChatAppEngine) start(box appBox) error {
	engine, _, err := detectBoxEngine()
	if err != nil {
		return err
	}
	image, err := engine.ensureBaseImage(io.Discard, io.Discard)
	if err != nil {
		return err
	}
	if box.Hi, err = adminExecutable(); err != nil {
		return err
	}
	if chatHasCPUs(engine) {
		box.More = append(box.More, "--cpus", "2")
	}
	box.More = append(box.More, "--pids-limit", "512")
	return box.start(engine, image)
}

// chatHasCPUs says the engine can limit a box's processors: as a user
// without root it needs the cpu controller, which not every machine gives.
var chatHasCPUs = sync.OnceValue(func() func(boxEngine) bool {
	var once sync.Once
	var has bool
	return func(engine boxEngine) bool {
		once.Do(func() {
			if engine.name != "podman" {
				has = true
				return
			}
			out, err := engine.output("info", "--format", "{{.Host.CgroupControllers}}")
			has = err == nil && slices.Contains(strings.Fields(strings.Trim(strings.TrimSpace(out), "[]")), "cpu")
		})
		return has
	}
})()

func (liveChatAppEngine) running(name string) bool {
	engine, _, err := detectBoxEngine()
	return err == nil && engine.state(name) == "running"
}

func (liveChatAppEngine) stop(name string) {
	if engine, _, err := detectBoxEngine(); err == nil {
		engine.output("stop", "-t", "10", name)
		engine.output("rm", "-f", name)
	}
}

func (liveChatAppEngine) still(name string, work func() error) error {
	engine, _, err := detectBoxEngine()
	if err != nil {
		return err
	}
	if _, err := engine.output("pause", name); err != nil {
		return err
	}
	defer func() {
		if _, err := engine.output("unpause", name); err != nil {
			engine.output("rm", "-f", name) // the next visit starts it on its data
		}
	}()
	return work()
}

func (liveChatAppEngine) logs(name string, lines int) string {
	engine, _, err := detectBoxEngine()
	if err != nil {
		return ""
	}
	return engine.lastLines(name, lines)
}

func (liveChatAppEngine) fetch(ctx context.Context, name, dir, script string) error {
	defer chatHi(context.Background(), dir, "box", "rm", "--force", name)
	if out, err := chatHi(ctx, dir, "box", "run", "--name", name, "--network", "dev", "--no-devcontainer", "--memory", "4g", "--", "sh", "-c", script); err != nil {
		return errors.New(chatLastLines(out, 8, err))
	}
	return nil
}

// chatHi runs this hi in a folder: hi agent and hi box, as people run
// them. What it leaves running isn't stopped with the service.
var chatHi = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
	hi, err := adminExecutable()
	if err != nil {
		return nil, err
	}
	name, all := appOutsideService(hi, args)
	command := exec.CommandContext(ctx, name, all...)
	var stdout, stderr bytes.Buffer
	command.Dir, command.Stdout, command.Stderr = dir, &stdout, &stderr
	// A folder without a repository isn't taken for a part of one above it.
	command.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(dir))
	command.WaitDelay = 5 * time.Second
	if err := command.Run(); err != nil {
		if stdout.Len() > 0 {
			return stdout.Bytes(), errors.New(chatLastLines(stderr.Bytes(), 3, err))
		}
		return stderr.Bytes(), err
	}
	return stdout.Bytes(), nil
}

// chatLastLines is what a program said last, or its error.
func chatLastLines(out []byte, n int, err error) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	text := strings.TrimSpace(strings.Join(lines[max(0, len(lines)-n):], "\n"))
	if text == "" && err != nil {
		return err.Error()
	}
	return text
}

// ---------------------------------------------------------------------------
// starting one

// errChatAppStart is a version that didn't start, with what its log says.
type errChatAppStart struct{ text, log string }

func (e errChatAppStart) Error() string { return e.text }

// chatFetchScript gets what the app needs to run: its box has no network.
const chatFetchScript = `set -e
if grep -qE '^install[[:space:]]*:' Makefile 2>/dev/null; then make install
elif [ -f bun.lock ]; then bun install --frozen-lockfile --silent
elif [ -f package.json ]; then bun install --silent
fi
if [ -f uv.lock ]; then uv sync --frozen --quiet; fi`

// source has a version's files in its own folder, with their packages, and
// says where. prev is the version before, whose packages it shares when
// they are the same ones.
func (a *chatApps) source(ctx context.Context, app chatApp, v chatAppVersion, prev int) (string, error) {
	src := filepath.Join(chatAppRunDir(app.ID), fmt.Sprintf("src-%d", v.N))
	ready := src + ".ready"
	if data, err := os.ReadFile(ready); err == nil && strings.TrimSpace(string(data)) == v.Commit && fileExists(src) {
		return src, nil
	}
	os.Remove(ready)
	if err := appRemoveAll(src); err != nil {
		return "", err
	}
	if err := os.MkdirAll(src, 0o700); err != nil {
		return "", err
	}
	if err := appCopyCommit(chatAppRepo(app.Person, app.ID), v.Commit, src); err != nil {
		return "", fmt.Errorf("copying the code: %w", err)
	}
	if _, err := os.Lstat(filepath.Join(src, ".git")); err == nil {
		return "", errors.New("the project has a .git among its files")
	}
	before := filepath.Join(chatAppRunDir(app.ID), fmt.Sprintf("src-%d", prev))
	shared := false
	if prev > 0 && prev != v.N && fileExists(before+".ready") && chatPackagesOf(src) == chatPackagesOf(before) {
		shared = true
		for _, name := range []string{"node_modules", ".venv"} {
			// -T: a link of that name among the project's files isn't followed.
			if from := filepath.Join(before, name); fileExists(from) {
				if out, err := exec.CommandContext(ctx, "cp", "-alT", from, filepath.Join(src, name)).CombinedOutput(); err != nil {
					a.s.logf("sharing an app's packages: %s", qFirstLine(string(out), err.Error()))
					shared = false
					appRemoveAll(filepath.Join(src, name))
				}
			}
		}
	}
	if !shared && (fileExists(filepath.Join(src, "package.json")) || fileExists(filepath.Join(src, "uv.lock")) || fileExists(filepath.Join(src, "Makefile"))) {
		// The project says how its packages are installed, so it can also
		// not end.
		fetching, done := context.WithTimeout(ctx, chatInstallMost)
		err := chatAppBoxes.fetch(fetching, "ca-"+app.ID+"-f", src, chatFetchScript)
		late := fetching.Err() != nil && ctx.Err() == nil
		done()
		if late {
			return "", errChatAppStart{text: fmt.Sprintf("fetching its packages took longer than %s", chatInstallMost)}
		}
		if err != nil {
			return "", errChatAppStart{text: "its packages couldn't be fetched", log: err.Error()}
		}
	}
	return src, writeFileAtomic(ready, []byte(v.Commit+"\n"), 0o600)
}

// chatPackagesOf is what says which packages a project has.
func chatPackagesOf(src string) string {
	hash := sha256.New()
	for _, name := range []string{"package.json", "bun.lock", "bunfig.toml", "uv.lock", "Makefile"} {
		data, _ := boxedReadFile(src, filepath.Join(src, name))
		fmt.Fprintf(hash, "%s %d\n", name, len(data))
		hash.Write(data)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// start puts a version in the app's box, and waits until it answers. Its
// caller holds the app.
func (a *chatApps) start(ctx context.Context, config chatConfig, app chatApp, v chatAppVersion, prev int) (*chatAppUp, error) {
	src, err := a.source(ctx, app, v, prev)
	if err != nil {
		return nil, err
	}
	command, err := appRunCommand(src)
	if err != nil {
		return nil, errChatAppStart{text: "it has no way to start: a Makefile with a run target that listens on $PORT"}
	}
	run, data := chatAppRunDir(app.ID), chatAppData(app.Person, app.ID)
	serve, address := filepath.Join(run, "s"), filepath.Join(run, "address")
	for _, dir := range []string{serve, address, data} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	socket := filepath.Join(serve, "app.sock")
	os.Remove(socket)
	if err := os.WriteFile(filepath.Join(address, filepath.Base(appBoxAddressFile)), []byte(chatAppURL(config, "", app.ID)+"\n"), 0o600); err != nil {
		return nil, err
	}
	envFile := filepath.Join(run, "env")
	if err := os.WriteFile(envFile, []byte(chatAppEnv()), 0o600); err != nil {
		return nil, err
	}
	name := chatAppBoxName(app.ID)
	chatAppBoxes.stop(name)
	out, err := openChatAppOut(app, a.aiDoor(app))
	if err != nil {
		return nil, err
	}
	if err := chatAppBoxes.start(appBox{
		Name: name, Hostname: "app", Src: src, Memory: fmt.Sprintf("%dm", config.Apps.limits().MemoryMB), Network: []string{"--network", "none"},
		Mounts: []string{"-v", data + ":" + appBoxDataDir, "-v", serve + ":" + chatAppServeDir, "-v", address + ":" + filepath.Dir(appBoxAddressFile) + ":ro",
			"-v", filepath.Join(run, "o") + ":" + chatAppOutDir + ":ro"},
		More:    []string{"--label", chatAppLabel + "=" + app.ID},
		EnvFile: envFile,
		First:   []string{"--serve", chatAppServeDir + "/app.sock", chatAppOutDir + "/out.sock", strconv.Itoa(boxProxyPort), command},
	}); err != nil {
		out.close()
		return nil, err
	}
	up := newChatAppUp(app, v.N, socket)
	up.out = out
	client := &http.Client{Timeout: 10 * time.Second, Transport: up.http, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	fail := func(text string) (*chatAppUp, error) {
		log := strings.TrimSpace(chatAppBoxes.logs(name, 25))
		chatAppBoxes.stop(name)
		out.close()
		return nil, errChatAppStart{text: text, log: log}
	}
	if err := appWaitAnswer(client, "http://app/", 150*time.Millisecond, func() bool { return chatAppBoxes.running(name) && ctx.Err() == nil }, chatAppReady); errors.Is(err, errAppStopped) {
		return fail("it stopped before it answered")
	} else if err != nil {
		return fail(fmt.Sprintf("it didn't answer on $PORT within %s", chatAppReady))
	}
	if response, err := client.Get("http://app/"); err != nil {
		return fail("it stopped answering")
	} else if response.Body.Close(); response.StatusCode >= 500 {
		return fail("its first page answers " + response.Status)
	}
	writeJSONFile(filepath.Join(run, "up.json"), chatAppWas{Version: v.N, Out: true}, 0o600)
	a.mu.Lock()
	a.up[app.ID] = up
	a.mu.Unlock()
	up.out.follow(app)
	a.learnTools(app, up)
	return up, nil
}

const chatAppLabel = "sh.hi5.chatapp"

// chatAppWas is up.json: what is up, for the next service.
type chatAppWas struct {
	Version int  `json:"version"`
	Out     bool `json:"out,omitempty"` // it has a way to the sites it may reach
}

// chatAppEnv are the variables of an app's box: a hi app's names, for what
// a chat app has.
func chatAppEnv() string {
	return "HOME=/tmp\nPORT=" + strconv.Itoa(appPreviewPort) + "\nHOST=0.0.0.0\nHI_DATA_DIR=" + appBoxDataDir +
		"\nHI_SLOT=" + appSlotProduction + "\nHI_PUBLIC_URL_FILE=" + appBoxAddressFile + "\nHI=" + appBoxRelay +
		"\nOPENROUTER_BASE_URL=" + chatAIBase + "\nOPENROUTER_API_KEY=" + boxClaudePlacehold + "\n" + chatAppOutEnv()
}

func chatAppTransport(socket string) *http.Transport {
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return chatAppDial(ctx, socket) }}
	transport.MaxIdleConnsPerHost, transport.IdleConnTimeout = 8, time.Minute
	return transport
}

// chatAppDial connects to an app's socket. Its folder is the app's to
// write in: a link there would lead to another app's socket, or to any
// other of this machine.
func chatAppDial(ctx context.Context, socket string) (net.Conn, error) {
	fd, err := unix.Open(socket, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: socket, Err: err}
	}
	defer unix.Close(fd)
	var is unix.Stat_t
	if err := unix.Fstat(fd, &is); err != nil {
		return nil, err
	}
	if is.Mode&unix.S_IFMT != unix.S_IFSOCK {
		return nil, errors.New("the app's socket isn't one")
	}
	return (&net.Dialer{}).DialContext(ctx, "unix", fmt.Sprintf("/proc/self/fd/%d", fd))
}

// ---------------------------------------------------------------------------
// a new version takes over

// chatAppMove is a change of version that has begun, in the app's folder
// until it is done. The new version may have changed the data by then, so
// whoever finds this after the service ended in the middle puts it back
// first.
type chatAppMove struct {
	From int `json:"from"` // the version whose copy of the data is good, or 0 for none
	// Back says that the copy is being put back: when it isn't there any
	// more, it is in its place.
	Back bool `json:"back,omitempty"`
}

func chatAppMoveFile(app chatApp) string {
	return filepath.Join(chatAppDir(app.Person, app.ID), "move.json")
}

// settle ends a change of version that didn't come to its end: the version
// in use keeps its data as it was. Its caller holds the app.
func (a *chatApps) settle(app chatApp) error {
	data := chatAppData(app.Person, app.ID)
	if !fileExists(data) && fileExists(data+".old") {
		if err := os.Rename(data+".old", data); err != nil {
			return err
		}
	}
	var move chatAppMove
	if !readJSONFile(chatAppMoveFile(app), &move) {
		return nil
	}
	if move.From == app.Now {
		a.sleep(app)
		if move.From == 0 {
			if err := appRemoveAll(data); err != nil {
				return err
			}
			if err := os.MkdirAll(data, 0o700); err != nil {
				return err
			}
		} else if kept := chatAppCopy(app.Person, app.ID, move.From); fileExists(kept) {
			move.Back = true
			err := writeJSONFile(chatAppMoveFile(app), move, 0o600)
			if err == nil {
				err = chatMoveData(kept, data)
			}
			if err != nil {
				return fmt.Errorf("putting the app's data back: %w", err)
			}
		} else if !move.Back {
			return errors.New("the copy of its data from before the last change is missing")
		}
	}
	return os.Remove(chatAppMoveFile(app))
}

// show starts a commit as the app's next version. The one in use stops,
// its data is copied, and the new one starts on it. When that doesn't
// answer, the old one is back with its data as it was.
func (a *chatApps) show(ctx context.Context, person, id, commit, title string) (chatAppVersion, error) {
	defer a.only(id)()
	config, _ := loadChatConfig()
	app, ok := loadChatApp(person, id)
	if !ok {
		return chatAppVersion{}, errChatAppGone
	}
	return a.takeOver(ctx, config, app, commit, title, 0)
}

// takeOver is show for who holds the app; data is a version whose data it
// starts on, or 0 for today's.
func (a *chatApps) takeOver(ctx context.Context, config chatConfig, app chatApp, commit, title string, data int) (chatAppVersion, error) {
	if err := a.settle(app); err != nil {
		return chatAppVersion{}, err
	}
	n := 1
	for _, v := range app.Versions {
		n = max(n, v.N+1)
	}
	next := chatAppVersion{N: n, Commit: commit, Title: clipRunes(title, 200), At: time.Now().UTC()}
	if _, err := a.source(ctx, app, next, app.Now); err != nil {
		return next, err // the one in use wasn't touched
	}
	current, wasUp := app.version(app.Now), a.isUp(app.ID) != nil
	folder, kept := chatAppData(app.Person, app.ID), ""
	a.sleep(app)
	if current != nil {
		kept = chatAppCopy(app.Person, app.ID, current.N)
		if err := chatCopyData(folder, kept); err != nil {
			return next, fmt.Errorf("copying the app's data: %w", err)
		}
	}
	if err := writeJSONFile(chatAppMoveFile(app), chatAppMove{From: app.Now}, 0o600); err != nil {
		return next, err
	}
	back := func(why error) (chatAppVersion, error) {
		if err := a.settle(app); err != nil {
			a.s.logf("going back to an app's version before: %v", err)
		} else if wasUp && current != nil {
			if _, err := a.start(context.WithoutCancel(ctx), config, app, *current, 0); err != nil {
				a.s.logf("starting an app's version before again: %v", err)
			}
		}
		a.dropSource(app.ID, next.N)
		return next, why
	}
	if data > 0 {
		if err := chatCopyData(chatAppCopy(app.Person, app.ID, data), folder); err != nil {
			return back(fmt.Errorf("the data from then: %w", err))
		}
	}
	if !wasUp {
		// What was just built is shown also when nothing else can sleep.
		if err := a.roomAwake(config, app.Person); err != nil {
			a.s.logf("one more app is awake than may be: %v", err)
		}
	}
	if _, err := a.start(ctx, config, app, next, app.Now); err != nil {
		return back(err)
	}
	_, err := changeChatApp(app.Person, app.ID, func(app *chatApp) error {
		if v := app.version(app.Now); v != nil {
			v.Kept = kept != ""
		}
		app.Versions, app.Now, app.Full = append(app.Versions, next), next.N, false
		app.cutUndo(nil) // Go back has the data from now on
		if len(app.Versions) > 100 {
			app.Versions = slices.Clone(app.Versions[len(app.Versions)-100:])
		}
		return nil
	})
	if err != nil {
		a.sleep(app)
		return next, err
	}
	os.Remove(chatAppMoveFile(app))
	// A version's commit stays, also when the coder's branch leaves it.
	boxGit(chatAppRepo(app.Person, app.ID), "update-ref", fmt.Sprintf("refs/hi/versions/%d", next.N), next.Commit)
	// Only now: until here, the copy was the way back.
	changeChatApp(app.Person, app.ID, func(app *chatApp) error { chatDropCopies(app); chatDropUndo(app, time.Now()); return nil })
	if current != nil {
		a.dropSource(app.ID, current.N)
	}
	return next, nil
}

// dropSource removes a version's own copy of the files: git has them.
func (a *chatApps) dropSource(id string, n int) {
	src := filepath.Join(chatAppRunDir(id), fmt.Sprintf("src-%d", n))
	os.Remove(src + ".ready")
	appRemoveAll(src)
}

// chatCopyData makes to a copy of from, whole or not at all.
func chatCopyData(from, to string) error {
	half := to + ".half"
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	if err := appRemoveAll(half); err != nil {
		return err
	}
	if out, err := exec.Command("cp", "-a", "--reflink=auto", from, half).CombinedOutput(); err != nil {
		appRemoveAll(half)
		return errors.New(qFirstLine(string(out), err.Error()))
	}
	return chatMoveData(half, to)
}

// chatMoveData puts from in the place of to.
func chatMoveData(from, to string) error {
	old := to + ".old"
	if err := appRemoveAll(old); err != nil {
		return err
	}
	if err := os.Rename(to, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		os.Rename(old, to)
		return err
	}
	return appRemoveAll(old)
}

// chatDropCopies keeps the newest copies of the data, within their limits.
func chatDropCopies(app *chatApp) {
	n, total := 0, int64(0)
	for i := len(app.Versions) - 1; i >= 0; i-- {
		v := &app.Versions[i]
		if !v.Kept {
			continue
		}
		folder := chatAppCopy(app.Person, app.ID, v.N)
		n, total = n+1, total+chatFolderSize(folder)
		if n > chatAppCopies || total > chatAppCopiesMost {
			v.Kept = false
			appRemoveAll(folder)
		}
	}
}

// goBack puts an earlier version in use: with today's data, or as it left
// it. It is a commit of its own, so that the coder goes on from there.
func (a *chatApps) goBack(ctx context.Context, person, id string, n int, then bool) error {
	defer a.only(id)()
	config, _ := loadChatConfig()
	app, ok := loadChatApp(person, id)
	if !ok {
		return errChatAppGone
	}
	if b := app.build(); b != nil && b.going() {
		return errors.New("the coder works on this app: wait until it is done, or stop it")
	}
	v := app.version(n)
	switch {
	case app.left() != nil:
		return app.left()
	case v == nil:
		return errors.New("this version isn't there any more")
	case n == app.Now:
		return errors.New("this version is in use")
	case then && !v.Kept:
		return errors.New("the data from then isn't kept any more")
	}
	repo := chatAppRepo(person, id)
	title := fmt.Sprintf("Back to version %d", n)
	if err := a.settle(app); err != nil {
		return err
	}
	for _, args := range [][]string{{"read-tree", "-u", "--reset", v.Commit}, {"commit", "-q", "--allow-empty", "-m", title}} {
		if out, err := appGitCommand(repo, args...).CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %s", args[0], qFirstLine(string(out), err.Error()))
		}
	}
	data := 0
	if then {
		data = n
	}
	_, err := a.takeOver(ctx, config, app, boxGit(repo, "rev-parse", "HEAD"), title, data)
	return err
}

// ---------------------------------------------------------------------------
// asleep and awake

// letGo forgets an app that is up: this one, when it is given.
func (a *chatApps) letGo(id string, only *chatAppUp) {
	a.mu.Lock()
	up := a.up[id]
	if up == nil || only != nil && up != only {
		a.mu.Unlock()
		return
	}
	delete(a.up, id)
	a.mu.Unlock()
	up.end()
	up.http.CloseIdleConnections()
	up.out.close()
}

// sleep stops an app's box. Its caller holds the app.
func (a *chatApps) sleep(app chatApp) {
	a.letGo(app.ID, nil)
	chatAppBoxes.stop(chatAppBoxName(app.ID))
	os.Remove(filepath.Join(chatAppRunDir(app.ID), "up.json"))
}

var errChatAppNothing = errors.New("this app has nothing to show yet")

// awake is the app, up: started when it slept.
func (a *chatApps) awake(ctx context.Context, config chatConfig, app chatApp) (*chatAppUp, error) {
	if up := a.isUp(app.ID); up != nil {
		return up, nil
	}
	defer a.only(app.ID)()
	if up := a.isUp(app.ID); up != nil {
		return up, nil
	}
	app, ok := loadChatApp(app.Person, app.ID)
	if !ok {
		return nil, errChatAppGone
	}
	if err := app.left(); err != nil {
		return nil, err
	}
	if err := a.settle(app); err != nil {
		return nil, err
	}
	v := app.version(app.Now)
	switch {
	case v == nil:
		return nil, errChatAppNothing
	case app.Full:
		return nil, fmt.Errorf("this app keeps more than the %d MB it may. Ask for a change in the chat that keeps less, or ask an admin for more room", config.Apps.limits().DataMB)
	}
	if a.adopt(app) {
		return a.isUp(app.ID), nil
	}
	if err := a.roomAwake(config, app.Person); err != nil {
		return nil, err
	}
	return a.start(ctx, config, app, *v, 0)
}

// adopt takes on an app whose box is up already, from before the service was
// started again.
func (a *chatApps) adopt(app chatApp) bool {
	var was chatAppWas
	run := chatAppRunDir(app.ID)
	if !readJSONFile(filepath.Join(run, "up.json"), &was) || was.Version != app.Now || !was.Out || !chatAppBoxes.running(chatAppBoxName(app.ID)) {
		return false
	}
	up := newChatAppUp(app, app.Now, filepath.Join(run, "s", "app.sock"))
	response, err := (&http.Client{Timeout: 5 * time.Second, Transport: up.http}).Get("http://app/")
	if err != nil {
		return false
	}
	response.Body.Close()
	if up.out, err = openChatAppOut(app, a.aiDoor(app)); err != nil {
		a.s.logf("an app's way to its sites: %v", err)
		return false
	}
	a.mu.Lock()
	a.up[app.ID] = up
	a.mu.Unlock()
	up.out.follow(app)
	return true
}

// roomAwake makes room for one more app: those unused longest go to sleep.
func (a *chatApps) roomAwake(config chatConfig, person string) error {
	limits := config.Apps.limits()
	for {
		a.mu.Lock()
		mine, all := 0, len(a.up)
		var idlest, idlestMine string
		var since, sinceMine time.Time
		for id, up := range a.up {
			used, open := up.seen()
			if up.person == person {
				mine++
				if open == 0 && (idlestMine == "" || used.Before(sinceMine)) {
					idlestMine, sinceMine = id, used
				}
			}
			if open == 0 && (idlest == "" || used.Before(since)) {
				idlest, since = id, used
			}
		}
		a.mu.Unlock()
		var drop string
		switch {
		case mine >= limits.Awake:
			if drop = idlestMine; drop == "" {
				return fmt.Errorf("you have %d apps open, which is as many as can be: close one", mine)
			}
		case all >= limits.AwakeAll:
			if drop = idlest; drop == "" {
				return errors.New("as many apps are open as this machine takes: try again in a while")
			}
		default:
			return nil
		}
		// Not under the other app's own lock: that would let two that wake
		// wait for each other. A start of it meanwhile starts it again.
		if app, ok := chatAppByID(drop); ok {
			a.noteVisit(app, since)
			a.sleep(app)
		} else {
			a.sleep(chatApp{ID: drop})
		}
	}
}

func (a *chatApps) noteVisit(app chatApp, at time.Time) {
	if up := a.isUp(app.ID); up != nil {
		at, _ = up.seen()
	}
	if at.IsZero() || at.Sub(app.Visited) < time.Minute {
		return
	}
	changeChatApp(app.Person, app.ID, func(app *chatApp) error { app.Visited = at.UTC(); return nil })
}

// chatStopBoxes stops all boxes of an app, whoever asks: the service, or
// a command beside it.
func chatStopBoxes(app chatApp) {
	chatAppBoxes.stop(chatAppBoxName(app.ID))
	for _, b := range app.Builds {
		if b.going() && b.Box != "" {
			chatHi(context.Background(), chatDir(), "box", "rm", "--force", b.Box)
		}
	}
}

// tend puts apps to sleep, frees what a long sleep doesn't need, and
// follows the builds, also after the service was started again.
func (a *chatApps) tend(ctx context.Context) {
	a.mu.Lock()
	a.ctx = ctx
	a.mu.Unlock()
	a.leftovers()
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for n := 0; ; n++ {
		config, ok := loadChatConfig()
		if on := ok && config.On && config.Apps.On; on {
			a.follow(config)
			a.moves()
			a.tendGuests(config)
			a.tendAwake(config, n%30 == 0)
			if a.videos.CompareAndSwap(false, true) {
				a.all.Go(func() {
					defer a.videos.Store(false)
					a.tendVideos(ctx, config)
				})
			}
			if n%360 == 0 {
				a.tendAsleep()
				a.clearMoved(time.Now())
			}
		} else {
			a.stopAll("Apps in Chat were turned off.")
		}
		select {
		case <-ctx.Done():
			a.all.Wait()
			return
		case <-tick.C:
		}
	}
}

// leftovers takes on the apps that are up from before the service was
// started again, and removes the boxes of those that are gone.
func (a *chatApps) leftovers() {
	engine, _, err := detectBoxEngine()
	if err != nil {
		return
	}
	out, _ := engine.output("ps", "-a", "--filter", "label="+chatAppLabel, "--format", "{{.Names}}")
	for _, name := range strings.Fields(out) {
		if id, ok := strings.CutPrefix(name, chatAppBoxName("")); ok {
			app, there := chatAppByID(id)
			if !there {
				engine.output("rm", "-f", name)
				appRemoveAll(chatAppRunDir(id))
				continue
			}
			unlock := a.only(id)
			if err := a.settle(app); err != nil {
				a.s.logf("an app's change that didn't end: %v", err)
			}
			if a.isUp(id) == nil && !a.adopt(app) {
				a.sleep(app)
			}
			unlock()
		}
	}
}

func (a *chatApps) tendAwake(config chatConfig, weigh bool) {
	a.mu.Lock()
	ids := make([]string, 0, len(a.up))
	for id := range a.up {
		ids = append(ids, id)
	}
	a.mu.Unlock()
	for _, id := range ids {
		up := a.isUp(id)
		if up == nil {
			continue
		}
		app, ok := loadChatApp(up.person, id)
		used, open := up.seen()
		full := ok && weigh && (chatFolderSize(chatAppData(app.Person, id)) > int64(config.Apps.limits().DataMB)<<20 || chatRunSize(id) > chatRunMost)
		if ok && !full && (open > 0 || time.Since(used) < chatAppIdle) && chatAppBoxes.running(chatAppBoxName(id)) {
			continue
		}
		unlock, free := a.onlyIfFree(id)
		if !free {
			continue // it changes: the next look
		}
		if a.isUp(id) != up || ok && !full && (open > 0 || time.Since(used) < chatAppIdle) && chatAppBoxes.running(chatAppBoxName(id)) {
			unlock() // it stood still for a copy, or was started anew
			continue
		}
		if ok {
			a.noteVisit(app, used)
			a.sleep(app)
			if full {
				changeChatApp(app.Person, id, func(app *chatApp) error { app.Full = true; return nil })
			}
		} else {
			a.sleep(chatApp{ID: id})
		}
		unlock()
	}
}

// chatRunSize is what an app's own running copy weighs, without the
// coder's clone beside it.
func chatRunSize(id string) (size int64) {
	dirs, _ := filepath.Glob(filepath.Join(chatAppRunDir(id), "src-*"))
	for _, dir := range append(dirs, filepath.Join(chatAppRunDir(id), "s")) {
		size += chatFolderSize(dir)
	}
	return size
}

// tendAsleep frees the packages of the apps that sleep for long.
func (a *chatApps) tendAsleep() {
	for _, app := range chatAppsOf("") {
		if len(app.Undo) > 0 && time.Since(app.Undo[0].At) > chatUndoLasts {
			// Not while a copy is made that isn't in the record yet.
			if unlock, free := a.onlyIfFree(app.ID); free {
				changeChatApp(app.Person, app.ID, func(app *chatApp) error { chatDropUndo(app, time.Now()); return nil })
				unlock()
			}
		}
		last := app.Made
		if app.Visited.After(last) {
			last = app.Visited
		}
		if b := app.build(); b != nil && (b.going() || b.Ended.After(last)) {
			last = time.Now()
			if !b.going() {
				last = b.Ended
			}
		}
		if time.Since(last) > chatAppPacked && a.isUp(app.ID) == nil && fileExists(chatAppRunDir(app.ID)) {
			unlock, free := a.onlyIfFree(app.ID)
			if !free {
				continue
			}
			if a.isUp(app.ID) == nil {
				appRemoveAll(chatAppRunDir(app.ID))
			}
			unlock()
		}
	}
}

// stopAll stops every build and every app, and keeps them.
func (a *chatApps) stopAll(why string) {
	a.mu.Lock()
	builders := make([]*chatBuilder, 0, len(a.going))
	for _, b := range a.going {
		builders = append(builders, b)
	}
	var ids []string
	for id := range a.up {
		ids = append(ids, id)
	}
	a.mu.Unlock()
	for _, b := range builders {
		b.stop(why)
	}
	for _, id := range ids {
		unlock := a.only(id)
		app, ok := chatAppByID(id)
		if !ok {
			app = chatApp{ID: id}
		}
		a.sleep(app)
		unlock()
	}
}

// chatAppLog is what an app printed last, as its person and the coder see
// it.
func chatAppLog(app chatApp, lines int) string {
	return strings.TrimSpace(chatAppBoxes.logs(chatAppBoxName(app.ID), lines))
}
