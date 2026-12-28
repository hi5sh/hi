package cli

// Code that a model writes in a chat runs in a box of its own: one for
// each chat, without a network, with nothing of this machine in it, and
// gone half an hour after its last use. The box's files are in its
// memory alone, and hi reaches them only through commands in the box, so
// no path of this machine is ever opened for it.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	chatBoxLasts    = 30 * time.Minute // after its last use
	chatBoxMost     = 8                // on this machine at once
	chatBoxMine     = 3                // for one person
	chatBoxRun      = 3 * time.Minute  // one program
	chatBoxOutput   = 30_000           // letters of output that the model gets
	chatBoxFiles    = 40               // files that one run can show
	chatBoxFileMost = 50 << 20
	chatBoxHeldMost = 512 << 20 // everyone's files waiting for a box
	// chatPackMost is how much of what code made goes along with an answer
	// that waits for its person.
	chatPackMost = 12 << 20
)

// chatCodeContainerfile is Ubuntu's own Python with what people make
// numbers, charts and files with: the packages are Ubuntu's, so a new
// build has their fixes. Only python-pptx, which Ubuntu doesn't have,
// comes from PyPI, by its checksum; it is Python alone.
const chatCodeContainerfile = `FROM docker.io/library/ubuntu:26.04
RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get upgrade -y \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
    python3 python3-numpy python3-pandas python3-scipy python3-matplotlib python3-openpyxl \
    python3-docx python3-xlsxwriter python3-typing-extensions python3-pypdf python3-reportlab python3-pil python3-sympy \
    python3-yaml python3-bs4 python3-lxml fonts-dejavu fonts-liberation2 \
    poppler-utils jq file unzip zip procps ca-certificates curl \
 && curl -fsSLo /tmp/pptx.whl https://files.pythonhosted.org/packages/d9/4f/00be2196329ebbff56ce564aa94efb0fbc828d00de250b1980de1a34ab49/python_pptx-1.0.2-py3-none-any.whl \
 && echo "160838e0b8565a8b1f67947675886e9fea18aa5e795db7ae531606d68e785cba  /tmp/pptx.whl" | sha256sum -c - \
 && python3 -m zipfile -e /tmp/pptx.whl /usr/lib/python3/dist-packages && rm /tmp/pptx.whl \
 && rm -rf /var/lib/apt/lists/* \
 && mkdir /work && chmod 1777 /work
WORKDIR /work
`

func chatCodeImage() string {
	digest := sha256.Sum256([]byte(chatCodeContainerfile))
	return "localhost/hi-chat-code:" + hex.EncodeToString(digest[:])[:12]
}

// chatBox is a chat's box, or the files that wait for one.
type chatBox struct {
	name, person string
	mu           sync.Mutex // one program at a time
	started      atomic.Bool
	used         time.Time
	held         map[string][]byte // files that the box doesn't have yet
}

type chatBoxes struct {
	mu sync.Mutex
	of map[string]*chatBox // by person and chat
}

func (b *chatBoxes) get(person, chat string) *chatBox {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.of[person+"/"+chat]
}

// ready gives a chat's box, a new one when there is none.
func (b *chatBoxes) ready(person, chat string) *chatBox {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.of == nil {
		b.of = map[string]*chatBox{}
	}
	key := person + "/" + chat
	box := b.of[key]
	if box == nil {
		digest := sha256.Sum256([]byte(key))
		box = &chatBox{name: "hi-chat-" + hex.EncodeToString(digest[:])[:20], person: person, held: map[string][]byte{}}
		b.of[key] = box
	}
	box.used = time.Now()
	return box
}

// room takes the boxes away that make place for one more: a person's own
// oldest first. A box that works is never taken.
func (b *chatBoxes) room(person string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for {
		var all, mine int
		var oldest, oldestMine string
		for key, box := range b.of {
			if !box.started.Load() {
				continue
			}
			all++
			if box.person == person {
				mine++
			}
			if !box.mu.TryLock() {
				continue
			}
			box.mu.Unlock()
			if oldest == "" || box.used.Before(b.of[oldest].used) {
				oldest = key
			}
			if box.person == person && (oldestMine == "" || box.used.Before(b.of[oldestMine].used)) {
				oldestMine = key
			}
		}
		take := ""
		switch {
		case mine >= chatBoxMine:
			take = oldestMine
		case all >= chatBoxMost:
			take = firstNonEmpty(oldestMine, oldest)
		default:
			return nil
		}
		if take == "" {
			return errors.New("every place for running code is taken now; try again in a minute")
		}
		chatDropBox(b.of[take].name)
		delete(b.of, take)
	}
}

// sweep removes the boxes nobody used for a while; all of them with
// everything.
func (b *chatBoxes) sweep(everything bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for key, box := range b.of {
		if !everything {
			if time.Since(box.used) < chatBoxLasts || !box.mu.TryLock() {
				continue
			}
			box.mu.Unlock()
		}
		if box.started.Load() {
			chatDropBox(box.name)
		}
		delete(b.of, key)
	}
}

// dropAll removes a person's boxes, and with them their files.
func (b *chatBoxes) dropAll(person string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for key, box := range b.of {
		if box.person == person {
			if box.started.Load() {
				chatDropBox(box.name)
			}
			delete(b.of, key)
		}
	}
}

func (b *chatBoxes) drop(person, chat string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if box := b.of[person+"/"+chat]; box != nil {
		if box.started.Load() {
			chatDropBox(box.name)
		}
		delete(b.of, person+"/"+chat)
	}
}

// ---------------------------------------------------------------------------
// the engine

// chatBoxEngine runs one command of the engine; tests replace it.
var chatBoxEngine = func(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, args ...string) error {
	engine, _, err := detectBoxEngine()
	if err != nil {
		return err
	}
	name, all := engine.bin, args
	if len(args) > 0 && args[0] == "run" {
		name, all = appOutsideService(engine.bin, args)
	} else if engine.name == "podman" {
		all = append([]string{"--events-backend", "none"}, args...)
	}
	command := exec.CommandContext(ctx, name, all...)
	command.Stdin, command.Stdout, command.Stderr = stdin, stdout, stderr
	command.WaitDelay = 5 * time.Second
	return command.Run()
}

func chatDropBox(name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	chatBoxEngine(ctx, nil, io.Discard, io.Discard, "rm", "-f", "-t", "0", name)
}

const chatBoxLabel = "sh.hi5.chat=code"

// chatBoxLeftovers removes what an earlier run of the service left.
func chatBoxLeftovers() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var out bytes.Buffer
	if chatBoxEngine(ctx, nil, &out, io.Discard, "ps", "-aq", "--filter", "label="+chatBoxLabel) == nil {
		for _, id := range strings.Fields(out.String()) {
			chatDropBox(id)
		}
	}
}

// chatBoxArgs start a box. It isn't this machine's user in there
// (rootless podman's 1000 is a number nobody has here), its own files
// can't be changed, and what it writes is in memory, which counts as its
// own.
func chatBoxArgs(name string) []string {
	return []string{"run", "-d", "--rm", "--name", name, "--label", chatBoxLabel, "--hostname", "box",
		"--network", "none", "--read-only", "--user", "1000:1000", "--cap-drop=ALL", "--security-opt", "no-new-privileges",
		"--pids-limit", "256", "--memory", "2g", "--memory-swap", "2g", "--cpus", "2",
		"--tmpfs", "/work:rw,size=600m,mode=1777", "--tmpfs", "/tmp:rw,size=300m,mode=1777",
		"-e", "HOME=/tmp", "-e", "MPLCONFIGDIR=/tmp/mpl", "-e", "MPLBACKEND=Agg", "-e", "PYTHONDONTWRITEBYTECODE=1", "-e", "LANG=C.UTF-8",
		// The first program can't be killed from inside, so "kill -9 -1"
		// after a run ends all others; it also reaps them.
		"--entrypoint", "sh", chatCodeImage(), "-c", "while :; do sleep 60 & wait; done"}
}

// chatImageState is whether the box's image is here.
var chatImage struct {
	sync.Mutex
	making bool
	err    error
}

func chatImageThere(ctx context.Context) bool {
	return chatBoxEngine(ctx, nil, io.Discard, io.Discard, "image", "inspect", chatCodeImage()) == nil
}

// chatMakeImage builds the image when it isn't there, or is a week old:
// Ubuntu's packages get fixes.
func chatMakeImage(ctx context.Context) error {
	chatImage.Lock()
	if chatImage.making {
		chatImage.Unlock()
		return errors.New("the box is being made ready")
	}
	chatImage.making = true
	chatImage.Unlock()
	err := func() error {
		var made bytes.Buffer
		if chatBoxEngine(ctx, nil, &made, io.Discard, "image", "inspect", "--format", "{{.Created.Unix}}", chatCodeImage()) == nil {
			if at, err := strconv.ParseInt(strings.TrimSpace(made.String()), 10, 64); err != nil || time.Since(time.Unix(at, 0)) < 7*24*time.Hour {
				return nil
			}
		}
		dir, err := os.MkdirTemp("", "hi-chat-image-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		file := filepath.Join(dir, "Containerfile")
		if err := os.WriteFile(file, []byte(chatCodeContainerfile), 0o644); err != nil {
			return err
		}
		var said bytes.Buffer
		if err := chatBoxEngine(ctx, nil, &said, &said, "build", "--pull=newer", "--no-cache", "-t", chatCodeImage(), "-f", file, dir); err != nil {
			lines := strings.Split(strings.TrimSpace(said.String()), "\n")
			return fmt.Errorf("building the box for code: %w: %s", err, lines[len(lines)-1])
		}
		return nil
	}()
	chatImage.Lock()
	chatImage.making, chatImage.err = false, err
	chatImage.Unlock()
	return err
}

// tend makes the image, looks again each day, and removes old boxes.
func (b *chatBoxes) tend(ctx context.Context, logf func(string, ...any)) {
	chatBoxLeftovers()
	image := func() {
		if config, ok := loadChatConfig(); ok && !config.NoCode {
			if err := chatMakeImage(ctx); err != nil && ctx.Err() == nil {
				logf("%v", err)
			}
		}
	}
	go image()
	sweep, day := time.NewTicker(time.Minute), time.NewTicker(24*time.Hour)
	defer sweep.Stop()
	defer day.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sweep.C:
			b.sweep(false)
		case <-day.C:
			go image()
		}
	}
}

// ---------------------------------------------------------------------------
// files

// chatBoxPath is a file's place in the box, or "" for a bad name.
func chatBoxPath(name string) string {
	if name == "" || len(name) > 300 || strings.ContainsAny(name, "\x00\n\r") || path.IsAbs(name) {
		return ""
	}
	clean := path.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return ""
	}
	return "/work/" + clean
}

// heldBytes are the files that wait for a box, everyone's and a person's.
func (b *chatBoxes) heldBytes(person string) (all, mine int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, box := range b.of {
		for _, data := range box.held {
			all += int64(len(data))
			if box.person == person {
				mine += int64(len(data))
			}
		}
	}
	return all, mine
}

// hold keeps a file for a chat's box, which gets it at its next run.
func (b *chatBoxes) hold(person, chat, name string, data []byte) error {
	place := chatBoxPath(name)
	if place == "" {
		return errors.New("a file can't have this name")
	}
	if all, mine := b.heldBytes(person); all+int64(len(data)) > chatBoxHeldMost || mine+int64(len(data)) > chatBoxHeldMost/4 {
		return errChatHeldFull
	}
	box := b.ready(person, chat)
	b.mu.Lock()
	defer b.mu.Unlock()
	box.held[strings.TrimPrefix(place, "/work/")] = data
	return nil
}

var errChatHeldFull = errors.New("the server has no room for more files now")

// read is a file of a chat's box, also one that waits for it.
func (b *chatBoxes) read(ctx context.Context, person, chat, name string) ([]byte, error) {
	b.mu.Lock()
	box := b.of[person+"/"+chat]
	var held []byte
	if box != nil {
		held = box.held[strings.TrimPrefix(chatBoxPath(name), "/work/")]
	}
	b.mu.Unlock()
	switch {
	case box == nil:
		return nil, errChatGone
	case held != nil:
		return held, nil
	}
	return box.read(ctx, name)
}

type chatBoxFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	// Data is the file itself, beside an answer that waits for its person.
	Data []byte `json:"data,omitempty"`

	at string
}

// list are the box's files, with when each was changed.
func (box *chatBox) list(ctx context.Context) ([]chatBoxFile, error) {
	out := &chatLimited{most: 1 << 20} // a program can make any number of files
	if err := chatBoxEngine(ctx, nil, out, io.Discard, "exec", box.name, "find", "/work", "-xdev", "-maxdepth", "4", "-type", "f", "-not", "-path", "*/.*", "-printf", `%P\t%s\t%T@\0`); err != nil {
		return nil, errors.New("the box doesn't answer")
	}
	var files []chatBoxFile
	for _, line := range strings.Split(out.data.String(), "\x00") {
		if parts := strings.Split(line, "\t"); len(parts) == 3 && chatBoxPath(parts[0]) != "" {
			size, _ := strconv.ParseInt(parts[1], 10, 64)
			files = append(files, chatBoxFile{Name: parts[0], Size: size, at: parts[2]})
		}
	}
	return files, nil
}

func (box *chatBox) read(ctx context.Context, name string) ([]byte, error) {
	place := chatBoxPath(name)
	if place == "" || !box.started.Load() {
		return nil, errChatGone
	}
	out := &chatLimited{most: chatBoxFileMost}
	if err := chatBoxEngine(ctx, nil, out, io.Discard, "exec", box.name, "timeout", "20", "cat", "--", place); err != nil {
		return nil, errChatGone
	}
	if out.over {
		return nil, errors.New("this file is larger than 50 MB")
	}
	return out.data.Bytes(), nil
}

// chatLimited keeps the first part of what is written.
type chatLimited struct {
	data bytes.Buffer
	most int
	over bool
}

func (l *chatLimited) Write(p []byte) (int, error) {
	if left := l.most - l.data.Len(); len(p) > left {
		l.data.Write(p[:left])
		l.over = true
	} else {
		l.data.Write(p)
	}
	return len(p), nil
}

// ---------------------------------------------------------------------------
// the tool

// run runs a program in the chat's box, and gives its output and the
// files it made or changed.
func (b *chatBoxes) run(ctx context.Context, person, chat, language, code string) (string, []chatBoxFile, error) {
	box := b.ready(person, chat)
	box.mu.Lock()
	defer box.mu.Unlock()
	defer func() {
		b.mu.Lock()
		box.used = time.Now()
		b.mu.Unlock()
	}()
	if !box.started.Load() {
		if !chatImageThere(ctx) {
			go chatMakeImage(context.WithoutCancel(ctx))
			return "", nil, errors.New("the place where code runs is being made ready on the server; it takes some minutes the first time. Answer without code, or try later")
		}
		if err := b.room(person); err != nil {
			return "", nil, err
		}
		var said bytes.Buffer
		chatDropBox(box.name)
		if err := chatBoxEngine(ctx, nil, io.Discard, &said, chatBoxArgs(box.name)...); err != nil {
			return "", nil, errors.New("a box for the code can't start: " + clipRunes(qFirstLine(said.String(), err.Error()), 200))
		}
		box.started.Store(true)
	}
	b.mu.Lock()
	held := box.held
	box.held = map[string][]byte{}
	b.mu.Unlock()
	for name, data := range held {
		if err := chatBoxEngine(ctx, bytes.NewReader(data), io.Discard, io.Discard, "exec", "-i", box.name, "sh", "-c", `mkdir -p "$(dirname "$1")" && cat > "$1"`, "sh", chatBoxPath(name)); err != nil {
			return "", nil, fmt.Errorf("%s can't be put in the box", name)
		}
	}
	before, err := box.list(ctx)
	if err != nil {
		// It ended by itself, or was removed: the next call starts one.
		box.started.Store(false)
		return "", nil, errors.New("the box ended, and its files with it; run it again")
	}
	command := []string{"python3", "-u", "-"}
	if language == "bash" {
		command = []string{"bash", "-s"}
	}
	limit, cancel := context.WithTimeout(ctx, chatBoxRun+15*time.Second)
	defer cancel()
	out := &chatLimited{most: 4 * chatBoxOutput}
	args := append([]string{"exec", "-i", "-w", "/work", box.name, "timeout", "-k", "5", strconv.Itoa(int(chatBoxRun.Seconds()))}, command...)
	err = chatBoxEngine(limit, strings.NewReader(code), out, out, args...)
	// Whatever it left running ends now.
	quick, done := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer done()
	chatBoxEngine(quick, nil, io.Discard, io.Discard, "exec", box.name, "sh", "-c", "kill -9 -1")
	if ctx.Err() != nil {
		return "", nil, ctx.Err()
	}
	text := strings.ToValidUTF8(out.data.String(), "�")
	if runes := []rune(text); len(runes) > chatBoxOutput {
		half := chatBoxOutput / 2
		text = string(runes[:half]) + "\n[…]\n" + string(runes[len(runes)-half:])
	}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit) && exit.ExitCode() == 124:
		text += fmt.Sprintf("\n[it took longer than %d minutes and was stopped]", int(chatBoxRun.Minutes()))
	case errors.As(err, &exit) && exit.ExitCode() == 137:
		text += "\n[it was ended: it took more than 2 GB of memory, or too long]"
	case err != nil:
		text += "\n[it ended with an error]"
	}
	after, err := box.list(quick)
	if err != nil {
		return text, nil, nil
	}
	var made []chatBoxFile
	for _, file := range after {
		if !slices.ContainsFunc(before, func(old chatBoxFile) bool { return old.Name == file.Name && old.at == file.at && old.Size == file.Size }) {
			made = append(made, file)
		}
	}
	return text, made[:min(len(made), chatBoxFiles)], nil
}

func (s *chatServer) codeTool(person, chat string) chatTool {
	return chatTool{
		Name: "run_code",
		About: "Run a program, for calculations, data, charts and files. It runs in a closed box: no network, so nothing can be installed or fetched. Python has numpy, pandas, scipy, matplotlib, openpyxl, python-docx, python-pptx, pypdf, reportlab, Pillow, sympy, PyYAML, BeautifulSoup and lxml. " +
			"The folder /work has the files of the person's messages, under their names, and keeps its files between runs in this chat for half an hour; variables don't stay. Print what you want to know. A file you write in /work is shown to the person to download, a picture is shown itself: don't write links to them. At most 3 minutes a run.",
		Args: chatObject([]string{"language", "code"}, map[string]any{
			"language": map[string]any{"type": "string", "enum": []string{"python", "bash"}},
			"code":     chatText("The program"),
		}),
		Do: func(ctx context.Context, args json.RawMessage) (string, any, error) {
			var ask struct {
				Language string `json:"language"`
				Code     string `json:"code"`
			}
			if json.Unmarshal(args, &ask) != nil || strings.TrimSpace(ask.Code) == "" {
				return "", nil, errors.New("give a language and the code")
			}
			text, files, err := s.boxes.run(ctx, person, chat, ask.Language, ask.Code)
			if err != nil {
				return "", nil, err
			}
			if strings.TrimSpace(text) == "" {
				text = "[no output]"
			}
			if len(files) > 0 {
				names := make([]string, len(files))
				for i, file := range files {
					names[i] = file.Name
				}
				text += "\n[files for the person: " + strings.Join(names, ", ") + "]"
			}
			return text, map[string]any{"files": files}, nil
		},
	}
}

// ---------------------------------------------------------------------------
// the page's side

func (s *chatServer) boxRoutes(mux *http.ServeMux) {
	chatOf := func(w http.ResponseWriter, r *http.Request) (string, bool) {
		chat := r.PathValue("chat")
		if !chatIDPattern.MatchString(chat) {
			replyError(w, http.StatusNotFound, errChatGone)
			return "", false
		}
		return chat, true
	}
	// The files the box has, so that the page sends only the others.
	mux.HandleFunc("GET /api/box/{chat}", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		chat, ok := chatOf(w, r)
		if !ok {
			return
		}
		names := []string{}
		if box := s.boxes.get(who.person.ID, chat); box != nil {
			s.boxes.mu.Lock()
			started := box.started.Load()
			for name := range box.held {
				names = append(names, name)
			}
			s.boxes.mu.Unlock()
			if started {
				files, _ := box.list(r.Context())
				for _, file := range files {
					names = append(names, file.Name)
				}
			}
		}
		replyJSON(w, http.StatusOK, map[string]any{"files": names})
	}))
	mux.HandleFunc("PUT /api/box/{chat}/files/{name...}", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		chat, ok := chatOf(w, r)
		if !ok {
			return
		}
		name := r.PathValue("name")
		if chatBoxPath(name) == "" || who.config.NoCode && !who.config.Apps.On {
			replyError(w, http.StatusBadRequest, errors.New("a file can't have this name"))
			return
		}
		if !s.wholeBody(w, r, who.person.ID, chatBoxFileMost, "a file for the box has at most 50 MB") {
			return
		}
		data, _ := io.ReadAll(r.Body)
		if err := s.boxes.hold(who.person.ID, chat, name, data); err != nil {
			replyError(w, http.StatusServiceUnavailable, err)
			return
		}
		chatDone(w, nil)
	}))
	mux.HandleFunc("GET /api/box/{chat}/files/{name...}", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		chat, ok := chatOf(w, r)
		if !ok {
			return
		}
		data, err := s.boxes.read(r.Context(), who.person.ID, chat, r.PathValue("name"))
		if err != nil {
			replyError(w, http.StatusNotFound, err)
			return
		}
		// Only ever a download: a page that code wrote must not open as the
		// chat's own.
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", "attachment")
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(data)
	}))
}

// packFiles puts what code made beside its result, in an answer that
// waits for its person: the box is gone before they come.
func (s *chatServer) packFiles(ctx context.Context, person, chat string, events []chatEvent) []chatEvent {
	if s.boxes.get(person, chat) == nil {
		return events
	}
	packed, left := slices.Clone(events), chatPackMost
	seen := map[string]bool{}
	// The last run that made a file has the file as it is.
	for i := len(packed) - 1; i >= 0; i-- {
		data, _ := packed[i].Data.(map[string]any)
		files, _ := data["files"].([]chatBoxFile)
		if len(files) == 0 {
			continue
		}
		next := make([]chatBoxFile, 0, len(files))
		for _, file := range files {
			if !seen[file.Name] && file.Size <= int64(left) {
				if content, err := s.boxes.read(ctx, person, chat, file.Name); err == nil {
					file.Data = content
					left -= len(content)
				}
			}
			seen[file.Name] = true
			next = append(next, file)
		}
		data = maps.Clone(data)
		data["files"] = next
		packed[i].Data = data
	}
	return packed
}
