package cli

// hi chat: the org's chat in a terminal, with the same chats as the page
// (hi_chat.md, stage 5). The PIN and the chat key stay on this computer,
// as they stay in the browser there.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"
)

const chatCLIUsage = `Usage:
  hi chat connect <address>     Let this computer in: chat.<your org's domain>
  hi chat                       Chat here; /help shows what you can type
  hi chat "<question>"          One question, and its answer
  … | hi chat "<question>"      The same, with a program's output as a file

Options:
  -c                 Go on with the last chat
  --model <name>     A model by its name or ID; hi chat models lists them
  --web              The model may search the web
  --no-history       Keep nothing of it

  hi chat ls                    Your chats
  hi chat models                The models you can use
  hi chat lock                  Forget the PIN now
  hi chat disconnect            Sign this computer out

Your chats are the same as in the browser. The PIN is asked once in twelve hours.
`

// chatHome is this computer's own file: where the chat is, and its
// session. Key is the chat key, locked with a secret that the server
// gives out for twelve hours after the PIN.
type chatHome struct {
	URL   string `json:"url"`
	Token string `json:"token"`
	Key   string `json:"key,omitempty"`
	Model string `json:"model,omitempty"`
	Last  string `json:"last,omitempty"`
}

func chatHomePath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "hi", "chat.json"), nil
}

func (h chatHome) save() error {
	path, err := chatHomePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writeJSONFile(path, h, 0o600)
}

type chatTerminal struct {
	home   chatHome
	client *chatClient
	in     io.Reader
	out    io.Writer
	errOut io.Writer
	// answersOnly leaves everything but the answer out of out: it goes to
	// another program.
	answersOnly bool
	web, unkept bool
	model       string
	models      []chatModel
	defaultID   string

	id   string
	rev  string
	doc  chatDocument
	meta chatMeta
	mrev string
}

func runChat(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "help", "-h", "--help":
			fmt.Fprint(stdout, chatCLIUsage)
			return 0
		case "connect":
			if len(args) != 2 {
				fmt.Fprint(stderr, "usage: hi chat connect <address>\n")
				return 2
			}
			return exitCode(chatConnect(args[1], stdin, stdout, stderr), stderr)
		case "disconnect":
			return exitCode(chatDisconnect(stdout), stderr)
		}
	}
	flags := flag.NewFlagSet("hi chat", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	goOn := flags.Bool("c", false, "")
	model := flags.String("model", "", "")
	web := flags.Bool("web", false, "")
	unkept := flags.Bool("no-history", false, "")
	words, err := parseInterspersedFlags(flags, args)
	if err != nil {
		fmt.Fprintf(stderr, "hi chat: %v\n%s", err, chatCLIUsage)
		return 2
	}
	return exitCode(func() error {
		var home chatHome
		path, err := chatHomePath()
		if err != nil {
			return err
		}
		if !readJSONFile(path, &home) || home.Token == "" {
			return errors.New("this computer isn't in your org's chat yet: hi chat connect chat.<your org's domain>")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		t := &chatTerminal{home: home, client: chatClientTo(home.URL, home.Token), in: stdin, out: stdout, errOut: stderr, web: *web, unkept: *unkept, model: *model}
		if file, ok := stdout.(*os.File); !ok || !term.IsTerminal(int(file.Fd())) {
			t.answersOnly = true
		}
		what := strings.Join(words, " ")
		if what == "lock" {
			t.home.Key = ""
			if err := t.home.save(); err != nil {
				return err
			}
			if err := t.client.call(ctx, http.MethodPost, "/api/lock", map[string]any{}, nil); err != nil {
				return err
			}
			fmt.Fprintln(stdout, "Locked: hi chat asks for your PIN the next time.")
			return nil
		}
		if err := t.unlock(ctx); err != nil {
			return err
		}
		switch what {
		case "ls":
			return t.list(ctx)
		case "models":
			return t.listModels(ctx)
		}
		if err := t.pickModel(ctx, firstNonEmpty(t.model, home.Model)); err != nil {
			return err
		}
		if *goOn {
			if err := t.goOn(ctx, home.Last); err != nil {
				return err
			}
		} else {
			t.fresh()
		}
		// A pipe's text is a file of the question.
		var parts []chatMessagePart
		if file, ok := stdin.(*os.File); ok && !term.IsTerminal(int(file.Fd())) {
			data, err := io.ReadAll(io.LimitReader(stdin, 2<<20))
			if err != nil {
				return err
			}
			if text := strings.ToValidUTF8(string(data), "�"); strings.TrimSpace(text) != "" {
				if what == "" {
					what = text
				} else {
					parts = append(parts, chatMessagePart{T: "file", Name: "input.txt", Text: text, Mime: "text/plain", Size: int64(len(data))})
				}
			}
			if what == "" {
				return errors.New("there is no question")
			}
		}
		if what != "" {
			return t.question(ctx, what, parts)
		}
		stop() // Ctrl-C belongs to each answer here
		return t.talk()
	}(), stderr)
}

func chatClientTo(address, token string) *chatClient {
	return &chatClient{url: strings.TrimRight(address, "/"), token: token, http: &http.Client{
		// The token goes to the address the person gave, and nowhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// chatAddress reads what a person types for the chat's address.
func chatAddress(typed string) (string, error) {
	if !strings.Contains(typed, "://") {
		if chatLoopback(strings.SplitN(typed, "/", 2)[0]) {
			typed = "http://" + typed
		} else {
			typed = "https://" + typed
		}
	}
	parsed, err := url.Parse(typed)
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("%q isn't an address", typed)
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && chatLoopback(parsed.Host)) {
		return "", errors.New("the chat's address begins with https://")
	}
	return parsed.Scheme + "://" + parsed.Host, nil
}

func chatConnect(typed string, stdin io.Reader, stdout, stderr io.Writer) error {
	address, err := chatAddress(typed)
	if err != nil {
		return err
	}
	name, _ := os.Hostname()
	client := chatClientTo(address, "")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	var asked struct {
		Code   string    `json:"code"`
		Secret string    `json:"secret"`
		Until  time.Time `json:"until"`
	}
	if err := client.call(ctx, http.MethodPost, "/api/device", map[string]any{"name": name}, &asked); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Open %s/connect in your browser, and type this code there:\n\n    %s\n\nWaiting…\n", address, asked.Code)
	var got struct {
		Token string `json:"token"`
	}
	for got.Token == "" {
		select {
		case <-ctx.Done():
			return errors.New("stopped")
		case <-time.After(chatConnectWait):
		}
		err := client.call(ctx, http.MethodPost, "/api/device/take", map[string]any{"secret": asked.Secret}, &got)
		var refused chatAnswerError
		if errors.As(err, &refused) && refused.status == http.StatusAccepted {
			continue
		} else if err != nil {
			return err
		}
	}
	home := chatHome{URL: address, Token: got.Token}
	if err := home.save(); err != nil {
		return err
	}
	t := &chatTerminal{home: home, client: chatClientTo(address, got.Token), in: stdin, out: stdout, errOut: stderr}
	if err := t.unlock(ctx); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "This computer is in. Try: hi chat")
	return nil
}

var chatConnectWait = 2 * time.Second

func chatDisconnect(stdout io.Writer) error {
	path, err := chatHomePath()
	if err != nil {
		return err
	}
	var home chatHome
	if !readJSONFile(path, &home) {
		fmt.Fprintln(stdout, "This computer isn't in a chat.")
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	failed := chatClientTo(home.URL, home.Token).call(ctx, http.MethodPost, "/api/signout", map[string]any{}, nil)
	if err := os.Remove(path); err != nil {
		return err
	}
	if failed != nil {
		fmt.Fprintf(stdout, "This computer forgot the chat, but the chat wasn't told (%v). End it there under Settings, Keys.\n", failed)
		return nil
	}
	fmt.Fprintln(stdout, "This computer is signed out of the chat.")
	return nil
}

// unlock opens the chats: with what this computer kept while the PIN
// counts, else with the PIN.
func (t *chatTerminal) unlock(ctx context.Context) error {
	me, err := t.client.me(ctx)
	if err != nil {
		var refused chatAnswerError
		if errors.As(err, &refused) && refused.status == http.StatusUnauthorized || strings.Contains(err.Error(), "isn't signed in") {
			return fmt.Errorf("this computer isn't signed in any more: hi chat connect %s", t.home.URL)
		}
		return err
	}
	if me.Open && t.home.Key != "" {
		if box, err := base64.StdEncoding.DecodeString(t.home.Key); err == nil {
			if key, err := chatOpen(me.Secret, box, chatAbout(me.Person, "key", "terminal")); err == nil {
				t.client.person, t.client.key = me.Person, key
				return nil
			}
		}
	}
	keys, file := t.in, (*os.File)(nil)
	if one, ok := t.in.(*os.File); ok && term.IsTerminal(int(one.Fd())) {
		file = one
	} else if ok {
		// The question comes through a pipe; the PIN from the keyboard.
		if tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0); err == nil {
			defer tty.Close()
			file = tty
		} else {
			return errors.New("your PIN is needed: run hi chat once in a terminal first")
		}
	}
	for tries := 0; ; tries++ {
		fmt.Fprint(t.errOut, "PIN: ")
		var typed []byte
		if file != nil {
			typed, err = readSecret(file, t.errOut)
		} else {
			var line string
			line, err = readLine(keys)
			typed = []byte(line)
		}
		fmt.Fprintln(t.errOut)
		if err != nil {
			return errors.New("no PIN")
		}
		opened, err := t.client.open(ctx, me, strings.TrimSpace(string(typed)))
		if err == nil {
			box, err := chatLock(opened.Secret, t.client.key, chatAbout(me.Person, "key", "terminal"))
			if err != nil {
				return err
			}
			t.home.Key = base64.StdEncoding.EncodeToString(box)
			return t.home.save()
		}
		var refused chatAnswerError
		if !errors.As(err, &refused) || refused.body["wait"] != nil || tries >= 2 || file == nil {
			return err
		}
		fmt.Fprintln(t.errOut, err)
	}
}

func (t *chatTerminal) dim(text string) string {
	if t.answersOnly {
		return text
	}
	return lipgloss.NewStyle().Foreground(colorDim).Render(text)
}

// aside is a word to the person that is no part of the answer.
func (t *chatTerminal) aside(format string, args ...any) {
	fmt.Fprintln(t.errOut, t.dim(fmt.Sprintf(format, args...)))
}

func (t *chatTerminal) list(ctx context.Context) error {
	chats, err := t.client.chats(ctx)
	if err != nil {
		return err
	}
	for i, chat := range chats[:min(len(chats), 30)] {
		fmt.Fprintf(t.out, "%2d  %s  %s\n", i+1, chat.Changed.Local().Format("2006-01-02"), chatPlainLine(chat.Title))
	}
	if len(chats) == 0 {
		fmt.Fprintln(t.out, "No chats yet.")
	}
	return nil
}

// chatPlainLine is a text without what a terminal would obey.
func chatPlainLine(text string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 && r != '\n' && r != '\t' || r == 127 || r >= 0x80 && r < 0xa0 {
			return -1
		}
		return r
	}, text)
}

func (t *chatTerminal) readModels(ctx context.Context) error {
	if t.models != nil {
		return nil
	}
	var got struct {
		Models  []chatModel `json:"models"`
		Default string      `json:"default"`
		Problem string      `json:"problem"`
	}
	if err := t.client.call(ctx, http.MethodGet, "/api/models", nil, &got); err != nil {
		return err
	}
	t.models, t.defaultID = got.Models, got.Default
	if len(got.Models) == 0 {
		return errors.New(firstNonEmpty(got.Problem, "the chat has no models now"))
	}
	return nil
}

func (t *chatTerminal) listModels(ctx context.Context) error {
	if err := t.readModels(ctx); err != nil {
		return err
	}
	for _, model := range t.models {
		note := "goes to " + model.To
		if model.Group == "own" {
			note = "the org's own"
		}
		if model.Down != "" {
			note += ", " + model.Down
		}
		if model.ID == t.defaultID {
			note += ", the first choice"
		}
		fmt.Fprintf(t.out, "%-34s %-44s %s\n", model.Name, model.ID, t.dim(note))
	}
	return nil
}

// pickModel finds a model by its ID, or by a part of its name.
func (t *chatTerminal) pickModel(ctx context.Context, wanted string) error {
	if err := t.readModels(ctx); err != nil {
		return err
	}
	if wanted == "" {
		wanted = t.defaultID
	}
	if i := slices.IndexFunc(t.models, func(m chatModel) bool { return m.ID == wanted }); i >= 0 {
		t.model = t.models[i].ID
		return nil
	}
	var fits []string
	for _, model := range t.models {
		if strings.Contains(strings.ToLower(model.Name+" "+model.ID), strings.ToLower(wanted)) {
			fits = append(fits, model.ID)
		}
	}
	switch len(fits) {
	case 0:
		return fmt.Errorf("there is no model %q; hi chat models lists them", wanted)
	case 1:
		t.model = fits[0]
		return nil
	}
	return fmt.Errorf("%q fits more than one: %s", wanted, strings.Join(fits, ", "))
}

func (t *chatTerminal) modelNow() chatModel {
	for _, model := range t.models {
		if model.ID == t.model {
			return model
		}
	}
	return chatModel{ID: t.model, Name: t.model}
}

func (t *chatTerminal) fresh() {
	t.id, t.rev, t.mrev = newChatID(), "", ""
	t.doc, t.meta = chatDocument{V: 1, Messages: map[string]*chatMessage{}}, chatMeta{}
}

// goOn loads a chat, or with "" the newest.
func (t *chatTerminal) goOn(ctx context.Context, id string) error {
	chats, err := t.client.chats(ctx)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(chats, func(c chatListed) bool { return c.ID == id })
	if at < 0 {
		if len(chats) == 0 {
			return errors.New("there is no chat to go on with")
		}
		at = 0
	}
	t.fresh()
	t.id, t.meta, t.mrev = chats[at].ID, chats[at].chatMeta, chats[at].Rev
	if t.rev, err = t.client.load(ctx, "chat", t.id, &t.doc); err != nil {
		return err
	}
	if t.doc.Messages == nil {
		t.doc.Messages = map[string]*chatMessage{}
	}
	if t.home.Model == "" && t.meta.Model != "" {
		t.pickModel(ctx, t.meta.Model)
	}
	t.aside("Going on with: %s", chatPlainLine(t.meta.Title))
	return nil
}

// about is what every chat gets of its person: their own words about
// themselves, and what is remembered.
func (t *chatTerminal) about(ctx context.Context) string {
	var parts []string
	var settings struct {
		About  string `json:"about"`
		Memory *bool  `json:"memory"`
	}
	t.client.load(ctx, "settings", "settings", &settings)
	if text := strings.TrimSpace(settings.About); text != "" {
		parts = append(parts, "What the person says about themselves and how to answer:\n"+text)
	}
	if settings.Memory == nil || *settings.Memory {
		var items []struct {
			ID   string `json:"id"`
			Data []byte `json:"data"`
		}
		var notes []string
		if t.client.call(ctx, http.MethodGet, "/api/items/memory", nil, &items) == nil {
			for _, item := range items {
				var note struct {
					Text string `json:"text"`
				}
				if plain, err := chatOpen(t.client.key, item.Data, chatAbout(t.client.person, "memory", item.ID)); err == nil && json.Unmarshal(plain, &note) == nil && note.Text != "" {
					notes = append(notes, "- "+note.Text)
				}
			}
		}
		if len(notes) > 0 {
			parts = append(parts, "What you remember about them from other chats:\n"+strings.Join(notes, "\n"))
		}
	}
	return strings.Join(append(parts, "They read your answer in a terminal: keep the Markdown light."), "\n\n")
}

// question asks one question in the chat, shows the answer as it comes,
// and keeps both.
func (t *chatTerminal) question(ctx context.Context, text string, extra []chatMessagePart) error {
	now := time.Now().UTC()
	question := &chatMessage{ID: newChatID(), Parent: t.doc.Head, Role: "user", At: now, Parts: append(extra, chatMessagePart{T: "text", Text: text})}
	t.doc.Messages[question.ID] = question
	head := t.doc.Head
	t.doc.Head = question.ID
	run := newChatID()
	tools := []string{}
	if t.web {
		tools = append(tools, chatToolWeb)
	}
	ask := map[string]any{"run": run, "chat": t.id, "parent": question.ID, "model": t.model, "messages": chatForModel(t.doc.branch()), "about": t.about(ctx), "tools": tools, "unsaved": t.unkept, "zone": time.Now().Location().String()}
	if ask["zone"] == "Local" {
		ask["zone"] = ""
	}
	wrote := false
	tell := func(event chatEvent) {
		switch event.T {
		case chatEventText:
			fmt.Fprint(t.out, chatPlainLine(event.D))
			wrote = true
		case chatEventWait:
			t.aside("Waiting for a free place at the org's model…")
		case chatEventTool:
			if len(event.Args) > 0 {
				var args struct{ Query, URL string }
				json.Unmarshal(event.Args, &args)
				t.aside("[%s %s]", event.Name, chatPlainLine(firstNonEmpty(args.Query, args.URL)))
			}
		case chatEventError:
			if event.D != "" {
				t.aside("%s", chatPlainLine(event.D))
			}
		}
	}
	events, err := t.client.ask(ctx, ask, tell)
	var refused chatAnswerError
	if errors.As(err, &refused) && refused.status == http.StatusUnprocessableEntity {
		if ask["accept"] = t.accepts(refused); ask["accept"] == true {
			events, err = t.client.ask(ctx, ask, tell)
		}
	}
	if err != nil && ctx.Err() != nil {
		// Ctrl-C: the server stops too, and what came so far is kept.
		quick, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		t.client.call(quick, http.MethodPost, "/api/runs/"+run+"/stop", map[string]any{}, nil)
		ctx, err = quick, nil
		if len(events) == 0 {
			err = errors.New("stopped")
		}
	}
	if err != nil {
		delete(t.doc.Messages, question.ID)
		t.doc.Head = head
		return err
	}
	if wrote {
		fmt.Fprintln(t.out)
	}
	parts, use := chatPartsOf(events)
	answer := &chatMessage{ID: run, Parent: question.ID, Role: "assistant", At: time.Now().UTC(), Model: t.model, Parts: parts, Use: use}
	t.doc.Messages[run], t.doc.Head = answer, run
	if use != nil && !t.answersOnly {
		cost := ""
		if use.USD > 0 {
			cost = " · " + formatDollars(use.USD)
		}
		t.aside("%s · %s tokens%s", t.modelNow().Name, formatTokens(int(use.In+use.Out)), cost)
	}
	if t.unkept {
		return nil
	}
	if err := t.keep(ctx, text, answer); err != nil {
		return fmt.Errorf("the answer isn't kept: %w", err)
	}
	return t.client.call(ctx, http.MethodPost, "/api/runs/"+run+"/saved", map[string]any{}, nil)
}

// accepts shows what the check before sending found, and asks.
func (t *chatTerminal) accepts(refused chatAnswerError) bool {
	found, _ := refused.body["found"].([]any)
	for _, one := range found {
		item, _ := one.(map[string]any)
		what, _ := item["what"].(string)
		text, _ := item["text"].(string)
		fmt.Fprintf(t.errOut, "  %s: %s\n", what, chatPlainLine(text))
	}
	if stops, _ := refused.body["stops"].(bool); stops {
		fmt.Fprintln(t.errOut, "This may not leave the org. Nothing was sent. Take it out, or use one of the org's own models.")
		return false
	}
	file, ok := t.in.(*os.File)
	if !ok || !term.IsTerminal(int(file.Fd())) {
		return false
	}
	fmt.Fprintf(t.errOut, "The org asks you to look at this first. Send it to %s? [y/N] ", t.modelNow().To)
	line, _ := readLine(t.in)
	return strings.EqualFold(strings.TrimSpace(line), "y")
}

// keep locks the chat and saves it. When the page changed it meanwhile,
// both copies' messages stay.
func (t *chatTerminal) keep(ctx context.Context, first string, answer *chatMessage) error {
	fresh := t.meta.Made.IsZero()
	for tries := 0; ; tries++ {
		rev, err := t.client.save(ctx, "chat", t.id, t.rev, t.doc)
		if err == nil {
			t.rev = rev
			break
		}
		var refused chatAnswerError
		if !errors.As(err, &refused) || refused.status != http.StatusConflict || tries > 3 {
			return err
		}
		if gone, _ := refused.body["gone"].(bool); gone {
			return errors.New("the chat was deleted meanwhile")
		}
		var theirs chatDocument
		if t.rev, err = t.client.load(ctx, "chat", t.id, &theirs); err != nil {
			return err
		}
		for id, message := range theirs.Messages {
			if t.doc.Messages[id] == nil {
				t.doc.Messages[id] = message
			}
		}
	}
	now := time.Now().UTC()
	t.meta.Changed, t.meta.Model = now, t.model
	if fresh {
		line, _, _ := strings.Cut(strings.TrimSpace(first), "\n")
		t.meta.Made, t.meta.Title = now, clipRunes(line, 60)
		var named struct {
			Title string `json:"title"`
		}
		text := "Question: " + clipRunes(first, 1000) + "\n\nAnswer: " + clipRunes(answer.text(), 600)
		if t.client.call(ctx, http.MethodPost, "/api/title", map[string]any{"model": t.model, "text": text}, &named) == nil && named.Title != "" {
			t.meta.Title = named.Title
		}
	}
	for tries := 0; ; tries++ {
		rev, err := t.client.save(ctx, "meta", t.id, t.mrev, t.meta)
		if err == nil {
			t.mrev = rev
			break
		}
		var refused chatAnswerError
		if !errors.As(err, &refused) || refused.status != http.StatusConflict || tries > 3 {
			return err
		}
		// A new name from the page stays; what is ours is the time.
		var theirs chatMeta
		if t.mrev, err = t.client.load(ctx, "meta", t.id, &theirs); err != nil {
			return err
		}
		theirs.Changed, theirs.Model = t.meta.Changed, t.meta.Model
		t.meta = theirs
	}
	if t.home.Last != t.id {
		t.home.Last = t.id
		return t.home.save()
	}
	return nil
}

// talk is hi chat without a question: one after the other, until Ctrl-D.
func (t *chatTerminal) talk() error {
	reader := newQLineReader(t.in, t.errOut, !t.answersOnly)
	reader.setPrompt("› ")
	t.aside("%s · %s · /help · Ctrl-D leaves", strings.TrimPrefix(t.home.URL, "https://"), t.modelNow().Name)
	for {
		line, err := reader.read()
		if err != nil {
			fmt.Fprintln(t.errOut)
			return nil
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		if strings.HasPrefix(line, "/") {
			left, err := t.slash(ctx, line)
			stop()
			if err != nil {
				t.aside("%v", err)
			}
			if left {
				return nil
			}
			continue
		}
		err = t.question(ctx, line, nil)
		stop()
		if err != nil {
			t.aside("%v", err)
		}
		fmt.Fprintln(t.out)
	}
}

func (t *chatTerminal) slash(ctx context.Context, line string) (left bool, err error) {
	command, rest, _ := strings.Cut(strings.TrimPrefix(line, "/"), " ")
	rest = strings.TrimSpace(rest)
	switch command {
	case "exit", "quit", "q":
		return true, nil
	case "new", "clear":
		t.fresh()
		t.aside("A new chat.")
	case "ls":
		return false, t.list(ctx)
	case "open":
		chats, err := t.client.chats(ctx)
		if err != nil {
			return false, err
		}
		var n int
		if _, err := fmt.Sscanf(rest, "%d", &n); err != nil || n < 1 || n > len(chats) {
			return false, errors.New("open which? /ls numbers them")
		}
		if err := t.goOn(ctx, chats[n-1].ID); err != nil {
			return false, err
		}
		for _, message := range t.doc.branch() {
			who := "You: "
			if message.Role != "user" {
				who = ""
			}
			fmt.Fprintf(t.out, "%s%s\n\n", who, chatPlainLine(message.text()))
		}
	case "models":
		return false, t.listModels(ctx)
	case "model":
		if rest == "" {
			t.aside("%s; /model <name> changes it, /models lists them", t.modelNow().Name)
			return false, nil
		}
		was := t.modelNow()
		if err := t.pickModel(ctx, rest); err != nil {
			return false, err
		}
		t.home.Model = t.model
		if next := t.modelNow(); was.Group == "own" && next.Group != "own" && len(t.doc.Messages) > 0 {
			t.aside("%s: your next question sends this whole chat so far to %s.", next.Name, next.To)
		} else {
			t.aside("%s", next.Name)
		}
		return false, t.home.save()
	case "web":
		t.web = !t.web
		t.aside("%s", map[bool]string{true: "The model may search the web. The words it searches for leave the org.", false: "The model doesn't search the web."}[t.web])
	default:
		fmt.Fprint(t.errOut, `  /new            a new chat
  /ls, /open 2    your chats, and one of them
  /model [name]   the model; /models lists them
  /web            search the web, or not
  /exit           leave (or Ctrl-D)
`)
	}
	return false, nil
}
