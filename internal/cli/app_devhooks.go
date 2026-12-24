package cli

// The agents' state from their hooks (docs/specs/approved/hi_app_dev_orca.md,
// release 2). herdr reads each agent's state off its screen: working,
// idle, blocked, done. Claude Code says more, and says it exactly, through
// hooks: a prompt sent, a tool about to run and done, a permission or a
// question asked, stopped. Codex says when a turn is done, through its
// notify program. agy has hooks of its own, in ~/.gemini/config/hooks.json:
// before and after each model call and tool, and stopped. hi writes all three into the dev box's settings, beside the
// owners' own, herdr's, and Orca's; each runs hi dev __hook, which hands
// the event to the broker's socket and never fails the agent's turn. The
// broker keeps each workspace's last state, and the page's dots and the
// chat's status come from it, with herdr's where a hook says nothing.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// appDevHookCommand is what the agents' settings run, by its path in the
// box: a session over SSH has the same.
const appDevHookCommand = "/box/bin/hi dev __hook"

// appDevHookTrust is how long a hook's word stands against herdr's: a
// turn stopped with Esc says nothing to the hooks, so after this, where
// herdr sees the agent idle, it is.
const appDevHookTrust = 15 * time.Second

// appDevClaudeHookEvents are Claude Code's events hi listens to.
var appDevClaudeHookEvents = []string{
	"SessionStart", "SessionEnd", "UserPromptSubmit",
	"PreToolUse", "PostToolUse", "PostToolUseFailure", "PermissionRequest",
	"Notification", "PreCompact", "Stop", "StopFailure",
}

// appDevHookEvent is one event, as hi dev __hook sends it to the broker.
type appDevHookEvent struct {
	Workspace string `json:"workspace"` // herdr's, from the agent's environment
	Pane      string `json:"pane,omitempty"`
	Agent     string `json:"agent"` // claude, codex, agy
	Event     string `json:"event"` // Claude Code's hook_event_name; Stop for Codex's turn
	Session   string `json:"session,omitempty"`
	Tool      string `json:"tool,omitempty"`
	Kind      string `json:"kind,omitempty"` // a notification's type, a session start's source
	Subagent  bool   `json:"subagent,omitempty"`
	File      string `json:"file,omitempty"` // that a tool changes, from the worktree's root
}

// appDevHookState is a workspace's agent, as its hooks last said.
type appDevHookState struct {
	Agent   string    `json:"agent"`
	State   string    `json:"state"` // working, blocked, idle
	Since   time.Time `json:"since"` // in this state
	At      time.Time `json:"at"`    // the last event
	Tool    string    `json:"tool,omitempty"`
	Waiting string    `json:"waiting,omitempty"` // what it waits for, when blocked
	Session string    `json:"session,omitempty"`
	Pane    string    `json:"pane,omitempty"`
	File    string    `json:"file,omitempty"` // changed last, this turn
}

var (
	appDevHooksMu sync.Mutex
	appDevHooks   = map[string]map[string]appDevHookState{} // team, then workspace
)

var appDevHookWorkspace = regexp.MustCompile(`^[A-Za-z0-9_:.-]{1,64}$`)

// appDevHookRecord takes an event into its workspace's state.
func appDevHookRecord(team string, event appDevHookEvent, now time.Time) {
	if !appDevHookWorkspace.MatchString(event.Workspace) || (event.Agent != "claude" && event.Agent != "codex" && event.Agent != "agy") {
		return
	}
	appDevHooksMu.Lock()
	defer appDevHooksMu.Unlock()
	spaces := appDevHooks[team]
	if spaces == nil {
		spaces = map[string]appDevHookState{}
		appDevHooks[team] = spaces
	}
	for id, state := range spaces {
		if now.Sub(state.At) > 24*time.Hour {
			delete(spaces, id)
		}
	}
	prev, had := spaces[event.Workspace]
	if had && (prev.Agent != event.Agent || event.Session != "" && prev.Session != "" && prev.Session != event.Session) {
		prev, had = appDevHookState{}, false // another agent, or another session: start again
	}
	next, keep := appDevHookNext(prev, event, now)
	if !keep {
		delete(spaces, event.Workspace)
		return
	}
	spaces[event.Workspace] = next
}

// appDevHookNext is a state after an event, and whether to keep one.
func appDevHookNext(prev appDevHookState, event appDevHookEvent, now time.Time) (appDevHookState, bool) {
	next := prev
	next.Agent, next.At = event.Agent, now
	if event.Session != "" {
		next.Session = event.Session
	}
	if event.Pane != "" {
		next.Pane = event.Pane
	}
	if next.State == "" {
		next.State = "idle"
	}
	if event.File != "" && len(event.File) <= 300 {
		next.File = event.File
	}
	set := func(state, tool, waiting string) {
		if state != next.State {
			next.Since = now
		}
		next.State, next.Tool, next.Waiting = state, tool, waiting
		if state == "idle" || event.Event == "UserPromptSubmit" {
			next.File = "" // this turn's
		}
	}
	if event.Subagent {
		// A subagent's tools run inside the main agent's: it works on.
		if event.Event != "SubagentStop" && next.State != "blocked" {
			set("working", next.Tool, "")
		}
		return next, true
	}
	switch event.Event {
	case "SessionEnd":
		return appDevHookState{}, false
	case "SessionStart":
		if event.Kind != "compact" { // a compaction goes on with the turn
			set("idle", "", "")
		}
	case "UserPromptSubmit":
		set("working", "", "")
		next.Since = now // a new turn
	case "PreToolUse":
		switch event.Tool {
		case "AskUserQuestion", "ask_question": // Claude Code's, agy's
			set("blocked", "", "a question")
		case "ExitPlanMode":
			set("blocked", "", "a plan to approve")
		default:
			set("working", event.Tool, "")
		}
	case "PostToolUse", "PostToolUseFailure":
		set("working", "", "")
	case "PermissionRequest":
		set("blocked", "", "permission"+appDevHookFor(event.Tool))
	case "Notification":
		switch event.Kind {
		case "permission_prompt":
			if next.State != "blocked" {
				set("blocked", "", "permission")
			}
		case "elicitation_dialog":
			set("blocked", "", "an answer for a tool")
		case "idle_prompt":
			if next.State != "idle" {
				set("idle", "", "")
			}
		}
	case "PreCompact", "PreInvocation", "PostInvocation":
		// Claude Code compacting; agy calling its model, or done with a
		// call's tools: at work, whatever it was doing before.
		set("working", "", "")
	case "Stop", "StopFailure":
		set("idle", "", "")
	}
	if next.Since.IsZero() {
		next.Since = now
	}
	return next, true
}

func appDevHookFor(tool string) string {
	if tool == "" {
		return ""
	}
	return " for " + tool
}

// appDevHookSession is the session a workspace's agent's hooks last
// spoke for: agy's conversation, which herdr doesn't know.
func appDevHookSession(team, workspace, agent string) string {
	appDevHooksMu.Lock()
	defer appDevHooksMu.Unlock()
	if state, ok := appDevHooks[team][workspace]; ok && state.Agent == agent {
		return state.Session
	}
	return ""
}

// appDevHookStatus is a workspace's agent's state, from herdr's and its
// hooks': the hooks', for as long as herdr's agent and session are the
// ones they spoke for, unless they've been quiet a while and herdr sees
// otherwise. The state from the hooks comes back when it's the one used,
// for what it adds: the tool, what it waits for, and since when.
func appDevHookStatus(team, workspace, agent, herdr, session string, now time.Time) (string, *appDevHookState) {
	appDevHooksMu.Lock()
	state, ok := appDevHooks[team][workspace]
	appDevHooksMu.Unlock()
	if !ok || agent == "" || state.Agent != agent || session != "" && state.Session != "" && !strings.Contains(session, state.Session) {
		return herdr, nil
	}
	stale := now.Sub(state.At) > appDevHookTrust
	status := state.State
	switch state.State {
	case "working":
		if stale && (herdr == "idle" || herdr == "done") {
			status = herdr
		}
	case "idle":
		if herdr == "done" || stale && (herdr == "working" || herdr == "blocked") {
			status = herdr
		}
	}
	if status != state.State {
		return status, nil
	}
	return status, &state
}

// ---------------------------------------------------------------------------
// the agents' settings in the box

// appDevClaudeHooks puts hi's hooks in Claude Code's settings, beside the
// rest, and says whether it changed them.
func appDevClaudeHooks(settings map[string]any) bool {
	hooks, _ := settings["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	command := appDevHookCommand + " claude"
	changed := false
	for _, event := range appDevClaudeHookEvents {
		groups, _ := hooks[event].([]any)
		found := false
		for _, group := range groups {
			entries, _ := group.(map[string]any)["hooks"].([]any)
			for _, entry := range entries {
				if hook, _ := entry.(map[string]any); hook != nil && hook["command"] == command {
					found = true
				}
			}
		}
		if !found {
			hooks[event] = append(groups, map[string]any{"hooks": []any{map[string]any{"type": "command", "command": command, "timeout": 5}}})
			changed = true
		}
	}
	if changed {
		settings["hooks"] = hooks
	}
	return changed
}

// appDevAgyHookName is hi's hook among agy's, by its name.
const appDevAgyHookName = "hi-status"

// appDevAgyHooks puts hi's hook in agy's hooks.json, beside the others,
// and says whether it changed them.
func appDevAgyHooks(hooks map[string]any) bool {
	handler := func() map[string]any {
		return map[string]any{"type": "command", "command": appDevHookCommand + " agy", "timeout": 5}
	}
	every := func() []any { return []any{map[string]any{"matcher": "*", "hooks": []any{handler()}}} }
	want := map[string]any{
		"SessionStart":   []any{handler()},
		"PreInvocation":  []any{handler()},
		"PostInvocation": []any{handler()},
		"PreToolUse":     every(),
		"PostToolUse":    every(),
		"Stop":           []any{handler()},
	}
	before, _ := json.Marshal(hooks[appDevAgyHookName])
	after, _ := json.Marshal(want)
	if bytes.Equal(before, after) {
		return false
	}
	hooks[appDevAgyHookName] = want
	return true
}

// appDevCodexNotify is Codex's notify program in the box: hi, for each
// turn done. A top-level key, so before the config's tables.
const appDevCodexNotify = `notify = ["/box/bin/hi", "dev", "__hook", "codex"]` + "\n"

// appDevCodexHooks are hi's hooks in Codex's config.toml, tables, so
// after its top-level keys: what the app's memory has for a session and a
// message (app_devmemory.go). Codex takes hooks from its hooks.json too,
// where herdr's is.
var appDevCodexHooks = func() string {
	var text strings.Builder
	for _, event := range []string{"SessionStart", "UserPromptSubmit"} {
		fmt.Fprintf(&text, "\n[[hooks.%[1]s]]\n[[hooks.%[1]s.hooks]]\ntype = \"command\"\ncommand = \"%[2]s codex-memory\"\ntimeout = 5\n", event, appDevHookCommand)
	}
	return text.String()
}()

// ---------------------------------------------------------------------------
// hi dev __hook, in the box

// appDevHookFile is the file a tool changes, from its input's first key
// that names one, as the board's parts name files: from the worktree's
// root. It is empty for one outside it, and for an input hi can't read.
func appDevHookFile(root string, input json.RawMessage, keys ...string) string {
	fields := map[string]any{}
	json.Unmarshal(input, &fields)
	file := ""
	for _, key := range keys {
		if name, ok := fields[key].(string); ok && file == "" {
			file = name
		}
	}
	if root == "" || file == "" {
		return ""
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(root, file)
	}
	rel, err := filepath.Rel(root, file)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return ""
	}
	return rel
}

// appDevHookClient hands an agent's hook event to the broker. Whatever
// goes wrong, it says nothing and succeeds: an agent's turn never waits
// on it, nor fails for it.
func appDevHookClient(args []string, stdin io.Reader, stdout io.Writer) {
	var agy []byte
	if len(args) > 0 && args[0] == "agy" {
		// agy waits for an answer from each hook: none of hi's, so it goes
		// on as it would without. Before a tool, that's "ask": agy's own
		// permissions decide, as --dangerously-skip-permissions does in the
		// box; an empty answer there denies the tool.
		agy, _ = io.ReadAll(io.LimitReader(stdin, 4<<20))
		var input struct {
			Event string `json:"hookEventName"`
		}
		json.Unmarshal(agy, &input)
		if input.Event == "PreToolUse" {
			io.WriteString(stdout, `{"decision":"ask"}`+"\n")
		} else {
			io.WriteString(stdout, "{}\n")
		}
	}
	var claude []byte
	if len(args) > 0 && (args[0] == "claude" || args[0] == "codex-memory") {
		// The app's memory is for every session, also one herdr doesn't
		// run. Codex runs its hook for this alone.
		claude, _ = io.ReadAll(io.LimitReader(stdin, 4<<20))
		appDevMemoryHook(claude, stdout)
	}
	workspace := os.Getenv("HERDR_WORKSPACE_ID")
	if len(args) == 0 || workspace == "" {
		return // not an agent herdr runs: someone's own session, over SSH
	}
	event := appDevHookEvent{Workspace: workspace, Pane: os.Getenv("HERDR_PANE_ID"), Agent: args[0]}
	switch args[0] {
	case "agy":
		var input struct {
			Event        string `json:"hookEventName"`
			Conversation string `json:"conversationId"`
			CWD          string `json:"cwd"`
			ToolCall     struct {
				Name string          `json:"name"`
				Args json.RawMessage `json:"args"`
			} `json:"toolCall"`
		}
		if json.Unmarshal(agy, &input) != nil {
			return
		}
		event.Event, event.Session, event.Tool = input.Event, input.Conversation, input.ToolCall.Name
		event.File = appDevHookFile(input.CWD, input.ToolCall.Args, "TargetFile")
	case "claude":
		var input struct {
			Event   string          `json:"hook_event_name"`
			Session string          `json:"session_id"`
			Tool    string          `json:"tool_name"`
			Notice  string          `json:"notification_type"`
			Source  string          `json:"source"`
			AgentID string          `json:"agent_id"`
			CWD     string          `json:"cwd"`
			Input   json.RawMessage `json:"tool_input"`
		}
		if json.Unmarshal(claude, &input) != nil {
			return
		}
		event.Event, event.Session, event.Tool, event.Subagent = input.Event, input.Session, input.Tool, input.AgentID != ""
		event.Kind = firstNonEmpty(input.Notice, input.Source)
		if strings.HasSuffix(input.Tool, "Edit") || input.Tool == "Write" { // Edit, MultiEdit, NotebookEdit
			event.File = appDevHookFile(firstNonEmpty(os.Getenv("CLAUDE_PROJECT_DIR"), input.CWD), input.Input, "file_path", "notebook_path")
		}
	case "codex":
		// Codex passes its notice as the last argument.
		var input struct {
			Type   string `json:"type"`
			Thread string `json:"thread-id"`
		}
		if len(args) < 2 || json.Unmarshal([]byte(args[len(args)-1]), &input) != nil || input.Type != "agent-turn-complete" {
			return
		}
		event.Event, event.Session = "Stop", input.Thread
	default:
		return
	}
	socket := firstNonEmpty(os.Getenv(appDevSocketEnv), appDevSocketInBox)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	client := unixHTTPClient(socket, 0)
	data, _ := json.Marshal(event)
	request, err := http.NewRequestWithContext(ctx, "POST", "http://team/hook", bytes.NewReader(data))
	if err != nil {
		return
	}
	if response, err := client.Do(request); err == nil {
		response.Body.Close()
	}
}
