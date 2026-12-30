package cli

// The chat's model at work in an app: it uses the app's own tools (/mcp,
// app_mcp.go) as the person who has the app. Before the first change of an
// answer hi copies the app's data, so that the person can undo the answer.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	// chatAppMCP is an app's MCP server, through its socket.
	chatAppMCP = "http://app" + appMCPPath
	// chatHandLasts is how long one of an app's tools may take, and
	// chatHandText how much of its answer a model gets.
	chatHandLasts = time.Minute
	chatHandText  = 30_000
	// chatToolsLast is how long an app has to say what tools it has.
	chatToolsLast = 20 * time.Second
	// chatUndoMost is how many answers can be undone, for chatUndoLasts.
	chatUndoMost  = 3
	chatUndoLasts = 7 * 24 * time.Hour
	// chatUndoCopies is what the copies before the newest may weigh together:
	// an app with up to 500 MB in it has all three.
	chatUndoCopies = 1 << 30
	// chatAppStatusTool is the template's own: an app with nothing else has
	// no tools yet.
	chatAppStatusTool = "app_status"
)

// chatAppTool is one of an app's tools, as its record has it.
type chatAppTool struct {
	Name  string `json:"name"`
	Reads bool   `json:"reads,omitempty"` // and changes nothing, as the app says
}

// chatAppUndo is an app's data from before an answer changed something.
type chatAppUndo struct {
	Run string    `json:"run"` // the answer
	At  time.Time `json:"at"`
	// Did is how often which tool changed something.
	Did map[string]int `json:"did"`
}

func chatAppUndoDir(app chatApp) string {
	return filepath.Join(chatAppDir(app.Person, app.ID), "undo")
}

// chatAppIdentity says who asks an app for something: its person, on
// their page and through its tools.
func chatAppIdentity(person chatPerson) http.Header {
	header := http.Header{}
	header.Set(netExposeEmailHeader, person.Email)
	header.Set(netExposeNameHeader, url.PathEscape(person.label()))
	header.Set(netExposeGroupsHeader, "")
	header.Set(netExposeLevelHeader, "owner")
	return header
}

func chatAppMCPServer(app chatApp, transport http.RoundTripper) *appMCPServer {
	person, _ := loadChatPerson(app.Person)
	return &appMCPServer{name: "hi-chat", header: chatAppIdentity(person),
		client: &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// chatVoiceRun is a talk in which the voice uses an app's page, and
// chatVoicePrefix is before it where the answers of a chat have their IDs.
var chatVoiceRun = regexp.MustCompile(`^[0-9a-f]{12}$`)

const chatVoicePrefix = "voice-"

var chatAppToolName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// tools are what can be done in an app that is up.
func (u *chatAppUp) tools(ctx context.Context) ([]appMCPTool, error) {
	ctx, cancel := context.WithTimeout(ctx, chatToolsLast)
	defer cancel()
	raw, err := u.mcp.tools(ctx, chatAppMCP)
	if errors.Is(err, errAppNoMCP) && !errors.Is(err, errAppNotUp) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var tools []appMCPTool
	for _, one := range raw {
		var tool appMCPTool
		if json.Unmarshal(one, &tool) == nil && chatAppToolName.MatchString(tool.Name) && tool.Name != chatAppStatusTool && len(tools) < 60 {
			tools = append(tools, tool)
		}
	}
	return tools, nil
}

// learnTools keeps which tools an app has, for the lead to know of them
// while it sleeps.
func (a *chatApps) learnTools(app chatApp, up *chatAppUp) {
	a.mu.Lock()
	if a.ctx.Err() != nil {
		a.mu.Unlock()
		return
	}
	a.all.Add(1)
	a.mu.Unlock()
	go func() {
		defer a.all.Done()
		found, err := up.tools(a.ctx)
		if err != nil {
			return
		}
		tools := make([]chatAppTool, len(found))
		for i, tool := range found {
			tools[i] = chatAppTool{Name: tool.Name, Reads: tool.Annotations.ReadOnlyHint}
		}
		if now, ok := loadChatApp(app.Person, app.ID); ok && !slices.Equal(now.Tools, tools) {
			changeChatApp(app.Person, app.ID, func(app *chatApp) error { app.Tools = tools; return nil })
		}
	}()
}

// hands is an app that the chat's model may use, up, with its tools.
func (a *chatApps) hands(ctx context.Context, config chatConfig, app chatApp) (*chatAppUp, []appMCPTool, error) {
	if app.Shut {
		return nil, nil, errors.New("the person doesn't let you use this app. They can change it in the menu over the app")
	}
	up, err := a.wake(ctx, config, app, false)
	if err != nil {
		return nil, nil, err
	}
	tools, err := up.tools(ctx)
	if errors.Is(err, errAppNotUp) {
		// It ended by itself, and nobody noticed yet.
		a.letGo(app.ID, up)
		if up, err = a.wake(ctx, config, app, false); err == nil {
			tools, err = up.tools(ctx)
		}
	}
	if err != nil {
		return nil, nil, err
	}
	if len(tools) == 0 {
		return nil, nil, errors.New("this app has no tools for you yet. A change can add them: say so to the person, and use build_app when they want it, with what is to be done in the app from here")
	}
	return up, tools, nil
}

// useTool uses one of an app's tools for the answer run.
func (a *chatApps) useTool(ctx context.Context, config chatConfig, app chatApp, run, name string, args json.RawMessage) (text string, changed bool, err error) {
	up, tools, err := a.hands(ctx, config, app)
	if err != nil {
		return "", false, err
	}
	defer up.visit()()
	at := slices.IndexFunc(tools, func(tool appMCPTool) bool { return tool.Name == name })
	if at < 0 {
		names := make([]string, len(tools))
		for i, tool := range tools {
			names[i] = tool.Name
		}
		return "", false, fmt.Errorf("the app has no tool %q. It has %s", name, strings.Join(names, ", "))
	}
	if changed = !tools[at].Annotations.ReadOnlyHint; changed {
		if err := a.keepBefore(app, up, run, name); err != nil {
			return "", false, err
		}
		// The page beside the chat shows what is new, also after a tool
		// that broke off in the middle.
		defer changeChatApp(app.Person, app.ID, func(app *chatApp) error { app.Touched = time.Now().UTC(); return nil })
	}
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage(`{}`)
	}
	params, err := json.Marshal(map[string]any{"name": name, "arguments": args})
	if err != nil {
		return "", changed, err
	}
	ctx, cancel := context.WithTimeout(ctx, chatHandLasts)
	defer cancel()
	// Undo, or a new version, ends what is under way: it would write into
	// the data that was just put back.
	defer context.AfterFunc(up.over, cancel)()
	answer, err := up.mcp.ask(ctx, chatAppMCP, appMCPMessage{JSONRPC: "2.0", ID: json.RawMessage(`"hi-chat"`), Method: "tools/call", Params: params})
	if err != nil && up.over.Err() != nil {
		err = errors.New("the app was started anew in the middle of this, by Undo or a new version. Look at what is in it before you go on")
	}
	if err != nil {
		return "", changed, err
	}
	if answer.Error != nil {
		return "", changed, errors.New(clipRunes(answer.Error.Message, 2000))
	}
	var result struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(answer.Result, &result); err != nil {
		return "", changed, errors.New("the app gave an answer that can't be read")
	}
	var parts []string
	for _, part := range result.Content {
		if part.Type == "text" {
			parts = append(parts, part.Text)
		} else {
			parts = append(parts, "["+clipRunes(part.Type, 20)+", which isn't shown here]")
		}
	}
	text = strings.Join(parts, "\n")
	if short := clipRunes(text, chatHandText); short != text {
		text = short + "\n[cut here: ask for less at once]"
	}
	if result.IsError {
		return "", changed, errors.New(firstNonEmpty(text, "the app says it didn't work"))
	}
	return firstNonEmpty(text, "Done."), changed, nil
}

// keepBefore copies an app's data before an answer changes it for the first
// time. The app is held still meanwhile, so the copy is of one moment.
func (a *chatApps) keepBefore(app chatApp, up *chatAppUp, run, tool string) error {
	defer a.only(app.ID)()
	if a.isUp(app.ID) != up {
		return errors.New("the app is being changed just now, so nothing was done: try again")
	}
	app, ok := loadChatApp(app.Person, app.ID)
	if !ok {
		return errChatAppGone
	}
	if slices.Contains(app.Undone, run) {
		// Half of an answer would be in the app, and the page says undone.
		return errors.New("the person undid what this answer changed in the app, so nothing was changed now. Stop changing it, and ask them what they want")
	}
	if slices.Contains(app.Cut, run) {
		return nil
	}
	is := func(undo chatAppUndo) bool { return undo.Run == run }
	if !slices.ContainsFunc(app.Undo, is) {
		err := chatAppBoxes.still(chatAppBoxName(app.ID), func() error {
			return chatCopyData(chatAppData(app.Person, app.ID), filepath.Join(chatAppUndoDir(app), run))
		})
		if err != nil {
			a.s.logf("copying an app's data before a change: %v", err)
			return errors.New("the app's data can't be copied now, so nothing was changed: without a copy the person couldn't undo it")
		}
	}
	_, err := changeChatApp(app.Person, app.ID, func(app *chatApp) error {
		at := slices.IndexFunc(app.Undo, is)
		if at < 0 {
			at = len(app.Undo)
			app.Undo = append(app.Undo, chatAppUndo{Run: run, At: time.Now().UTC(), Did: map[string]int{}})
		}
		app.Undo[at].Did[tool]++
		chatDropUndo(app, time.Now())
		return nil
	})
	return err
}

// cutUndo leaves an app only these copies.
func (app *chatApp) cutUndo(kept []chatAppUndo) {
	for _, undo := range app.Undo {
		if !slices.ContainsFunc(kept, func(one chatAppUndo) bool { return one.Run == undo.Run }) {
			app.Cut = append(app.Cut, undo.Run)
		}
	}
	app.Undo, app.Cut = kept, app.Cut[max(0, len(app.Cut)-20):]
}

// chatDropUndo keeps the copies of the last answers, within their limits:
// the newest whatever its size.
func chatDropUndo(app *chatApp, now time.Time) {
	dir, total := chatAppUndoDir(*app), int64(0)
	kept := []chatAppUndo{}
	for i := len(app.Undo) - 1; i >= 0; i-- {
		undo := app.Undo[i]
		if len(kept) > 0 {
			total += chatFolderSize(filepath.Join(dir, undo.Run))
		}
		if len(kept) < chatUndoMost && total <= chatUndoCopies && now.Sub(undo.At) < chatUndoLasts {
			kept = append(kept, undo)
		}
	}
	slices.Reverse(kept)
	app.cutUndo(kept)
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if !slices.ContainsFunc(kept, func(undo chatAppUndo) bool { return undo.Run == entry.Name() }) {
			appRemoveAll(filepath.Join(dir, entry.Name()))
		}
	}
}

// undo puts an app's data back as it was before an answer. What was put in
// after it goes too.
func (a *chatApps) undo(ctx context.Context, config chatConfig, app chatApp, run string) error {
	defer a.only(app.ID)()
	app, ok := loadChatApp(app.Person, app.ID)
	if !ok {
		return errChatAppGone
	}
	if err := app.left(); err != nil {
		return err
	}
	at := slices.IndexFunc(app.Undo, func(undo chatAppUndo) bool { return undo.Run == run })
	if at < 0 || !fileExists(filepath.Join(chatAppUndoDir(app), run)) {
		return errors.New("this can't be undone any more")
	}
	if err := a.settle(app); err != nil {
		return err
	}
	wasUp := a.isUp(app.ID) != nil
	a.sleep(app)
	if err := chatMoveData(filepath.Join(chatAppUndoDir(app), run), chatAppData(app.Person, app.ID)); err != nil {
		return fmt.Errorf("putting the app's data back: %w", err)
	}
	app, err := changeChatApp(app.Person, app.ID, func(app *chatApp) error {
		// The page tells the lead, at each step that was undone (chat.js).
		for _, one := range app.Undo[at:] {
			app.Undone = append(app.Undone, one.Run)
		}
		app.Undone = app.Undone[max(0, len(app.Undone)-100):]
		app.Undo, app.Touched = app.Undo[:at], time.Now().UTC()
		chatDropUndo(app, time.Now())
		return nil
	})
	if v := app.version(app.Now); err == nil && wasUp && v != nil {
		_, err = a.start(ctx, config, app, *v, 0)
	}
	return err
}

// chatHandShow is what the page shows of a tool that was used.
type chatHandShow struct {
	App     string `json:"app"`
	Name    string `json:"name"`
	Tool    string `json:"tool"`
	Changed bool   `json:"changed,omitempty"`
}

// chatToolWords are an app's tools for the lead: all that it says of them
// was written by the app.
func chatToolWords(app chatApp, tools []appMCPTool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "The tools of %s (app %s), for use_app:\n", app.Name, app.ID)
	for _, tool := range tools {
		kind := "changes something"
		if tool.Annotations.ReadOnlyHint {
			kind = "only reads"
		}
		fmt.Fprintf(&b, "\n%s (%s): %s\n", tool.Name, kind, clipRunes(strings.Join(strings.Fields(tool.About), " "), 800))
		if len(tool.Schema) > 0 {
			schema, _ := json.Marshal(tool.Schema)
			b.WriteString("  args: " + clipRunes(string(schema), 4000) + "\n")
		}
	}
	return clipRunes(b.String(), 40_000)
}

// handTools are the two tools with which the lead uses an app.
func (s *chatServer) handTools(turn *chatTurn, ask chatAsk, mine func(string) (chatApp, error)) []chatTool {
	id := chatText("The app's id, as in demo-loans-7hq2mk")
	return []chatTool{{
		Name:  "app_tools",
		About: "What you can do in an app of this chat, as the person who has it: the app's own tools, with what each needs. Look here before you use one of them for the first time.",
		Args:  chatObject([]string{"app"}, map[string]any{"app": id}),
		Do: func(ctx context.Context, args json.RawMessage) (string, any, error) {
			var given struct{ App string }
			json.Unmarshal(args, &given)
			app, err := mine(given.App)
			if err != nil {
				return "", nil, err
			}
			_, tools, err := s.apps.hands(ctx, turn.config, app)
			if err != nil {
				return "", nil, err
			}
			return chatToolWords(app, tools), chatHandShow{App: app.ID, Name: app.Name}, nil
		},
	}, {
		Name: "use_app",
		About: "Use one of an app's own tools for the person: find something in their app, add, change or remove it.\n" +
			"Read what is there before you add to it, so that nothing is in it twice. Change only what the person asked for. What you put in comes from them or from what you looked up now, never from memory, with its link where the app has a place for one. " +
			"It counts at once. The person sees each step, and can undo all that one answer changed: so do what they asked without asking again, and say in a sentence what you did.",
		Args: chatObject([]string{"app", "tool", "args"}, map[string]any{
			"app":  id,
			"tool": chatText("The tool's name, from app_tools"),
			"args": map[string]any{"type": "object", "description": "Its arguments, as app_tools says"},
		}),
		Do: func(ctx context.Context, args json.RawMessage) (string, any, error) {
			var given struct {
				App  string          `json:"app"`
				Tool string          `json:"tool"`
				Args json.RawMessage `json:"args"`
			}
			if json.Unmarshal(args, &given) != nil || given.Tool == "" {
				return "", nil, errors.New("give app, tool and args")
			}
			var text string
			if json.Unmarshal(given.Args, &text) == nil && text != "" { // some models write it as a text
				given.Args = json.RawMessage(text)
			}
			var object map[string]any
			if len(given.Args) > 0 && json.Unmarshal(given.Args, &object) != nil {
				return "", nil, errors.New("args is an object, as app_tools says")
			}
			app, err := mine(given.App)
			if err != nil {
				return "", nil, err
			}
			said, changed, err := s.apps.useTool(ctx, turn.config, app, ask.Run, strings.TrimSpace(given.Tool), given.Args)
			return said, chatHandShow{App: app.ID, Name: app.Name, Tool: given.Tool, Changed: changed}, err
		},
	}}
}
