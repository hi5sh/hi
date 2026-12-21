package cli

// The dev page's chat: a Claude Code session in the dev box, read from its
// transcript (~/.claude/projects/<the worktree>/<session>.jsonl, which
// Claude Code writes as it goes) and rendered as a conversation, beside
// the same session in the terminal. What an owner writes goes to the agent
// through herdr, as if typed, so the chat and the terminal stay one
// session.

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// appDevChatEntry is one thing in a conversation, as the page draws it.
type appDevChatEntry struct {
	T       string    `json:"t"`                 // user, text, thinking, tool, result, title, note
	Text    string    `json:"text,omitempty"`    // what was said, or a tool's result
	ID      string    `json:"id,omitempty"`      // a tool call's, to put its result with it
	Name    string    `json:"name,omitempty"`    // the tool
	Summary string    `json:"summary,omitempty"` // the tool call in a line
	Detail  string    `json:"detail,omitempty"`  // the tool call's input
	Error   bool      `json:"error,omitempty"`   // a result that failed
	At      time.Time `json:"at,omitzero"`
	UUID    string    `json:"uuid,omitempty"` // a message's, which the rewind timeline names
	// Images are the pictures the entry names, as paths in the dev box: a
	// file a tool read or wrote, or one a message names. The page shows
	// them, as in Orca (api/chat/image).
	Images []string `json:"images,omitempty"`
	// Task is the background task a tool's result started (a command,
	// an agent, a monitor); Ended are those Claude Code says ended.
	Task  string   `json:"task,omitempty"`
	Ended []string `json:"ended,omitempty"`
}

// appDevWorker is a background task of the session that still runs: the
// chat's workers pill shows them.
type appDevWorker struct {
	Task    string    `json:"task"`
	Name    string    `json:"name"`              // the tool that started it
	Summary string    `json:"summary,omitempty"` // the tool call in a line
	Detail  string    `json:"detail,omitempty"`  // the command, for Bash
	At      time.Time `json:"at,omitzero"`
}

// appDevWorkers are the workers still running at the end of entries.
func appDevWorkers(entries []appDevChatEntry) []appDevWorker {
	tools := map[string]appDevChatEntry{}
	var workers []appDevWorker
	for _, entry := range entries {
		switch {
		case entry.T == "tool":
			tools[entry.ID] = entry
		case entry.T == "result" && entry.Task != "":
			tool := tools[entry.ID]
			worker := appDevWorker{Task: entry.Task, Name: tool.Name, Summary: tool.Summary, At: tool.At}
			if tool.Name == "Bash" {
				worker.Detail = tool.Detail
			}
			workers = append(workers, worker)
		}
		for _, task := range entry.Ended {
			workers = slices.DeleteFunc(workers, func(w appDevWorker) bool { return w.Task == task })
		}
	}
	return workers
}

var (
	appDevTaskIDs    = regexp.MustCompile(`<task-id>([^<]+)</task-id>`)
	appDevTaskStatus = regexp.MustCompile(`<status>([^<]+)</status>`)
)

// appDevTaskEnded are the tasks a task notification says ended: one with
// a status (completed, failed, killed, stopped), or a monitor that
// expired. A monitor's other events, or an agent resumed, have none.
func appDevTaskEnded(text string) []string {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "<task-notification>") {
		return nil
	}
	m := appDevTaskStatus.FindStringSubmatch(text)
	expired := strings.Contains(text, "<event>[Monitor expired")
	if !expired && (m == nil || m[1] == "running") {
		return nil
	}
	var ended []string
	for _, m := range appDevTaskIDs.FindAllStringSubmatch(text, -1) {
		ended = append(ended, strings.TrimSpace(m[1]))
	}
	return ended
}

// appDevTaskStoppedPattern finds the task a TaskStop result names: one it
// stopped, or one already gone. Claude Code sends no task notification
// for a task stopped this way, so without it the workers pill kept it.
// Patterns the chat's polls use, made once.
var (
	appDevNotAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)
	appDevTaskUUID = regexp.MustCompile(`^[0-9a-f-]{36}$`)
)

var appDevTaskStoppedPattern = regexp.MustCompile(`^\s*(?:\{"message":"|<tool_use_error>)?(?:Error: )?(?:Successfully stopped task|No task found with ID): ([\w-]+)`)

// appDevTaskStopped is the task a TaskStop result says has ended, if any.
func appDevTaskStopped(text string) []string {
	if m := appDevTaskStoppedPattern.FindStringSubmatch(text); m != nil {
		return []string{m[1]}
	}
	return nil
}

// appDevBackgroundTask is the task a tool's result says it started.
func appDevBackgroundTask(raw json.RawMessage) string {
	var result struct {
		Background string `json:"backgroundTaskId"` // Bash
		Task       string `json:"taskId"`           // Monitor
		Async      bool   `json:"isAsync"`          // Agent
		Agent      string `json:"agentId"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &result) != nil {
		return ""
	}
	switch {
	case result.Background != "":
		return result.Background
	case result.Task != "":
		return result.Task
	case result.Async:
		return result.Agent
	}
	return ""
}

// appDevChatAgent is the agent in a workspace, as herdr sees it.
type appDevChatAgent struct {
	Pane    string `json:"pane,omitempty"`
	Agent   string `json:"agent,omitempty"`  // claude, codex, ...
	Status  string `json:"status,omitempty"` // working, idle, blocked, done
	Running bool   `json:"running"`
	// From the agent's hooks (app_devhooks.go), when they say: the tool
	// running, what it waits for, and since when it's been as it is.
	Tool    string    `json:"tool,omitempty"`
	Waiting string    `json:"waiting,omitempty"`
	Since   time.Time `json:"since,omitzero"`
}

// appDevChatView is what the page asks for: the session, its entries
// after the offset it has, and the agent.
type appDevChatView struct {
	Session string `json:"session,omitempty"` // the transcript, in the box
	ID      string `json:"id,omitempty"`      // Claude Code's or Codex's session id
	// SessionAgent is whose the session is: claude or codex.
	SessionAgent string            `json:"session_agent,omitempty"`
	Offset       int64             `json:"offset"`           // where the page reads from next
	Reset        bool              `json:"reset,omitempty"`  // a new session, or one that shrank: start again
	Hidden       int               `json:"hidden,omitempty"` // earlier entries left out
	Entries      []appDevChatEntry `json:"entries"`
	Agent        appDevChatAgent   `json:"agent"`
	Screen       string            `json:"screen,omitempty"` // the terminal, when the agent waits for an answer
	Ask          *appDevAsk        `json:"ask,omitempty"`    // what it asks there, as options to tap
	// Activity is Claude Code's own line while it works, from the
	// terminal: "Crafting… (7s · ↓ 556 tokens · thought for 4s)".
	Activity string `json:"activity,omitempty"`
	Note     string `json:"note,omitempty"`
	// Turns are the conversation's messages the page has (appDevTurns):
	// after a rewind, a branch they aren't the start of is drawn again.
	Turns string `json:"turns,omitempty"`
	// Model and Effort are what Claude Code answers with now, and Choose
	// says the person may pick them: the app's admin lets them
	// (hi app models), and Claude Code runs here.
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	Choose bool   `json:"choose,omitempty"`
	// Pick is the picker: the models and efforts the admins let the
	// app's developers pick, and what the agent answers with now.
	Pick *appDevPickView `json:"pick,omitempty"`
	// Queue is the messages that wait for the agent's turn to end
	// (app_devqueue.go).
	Queue []appDevQueued `json:"queue,omitempty"`
	// Workers are the session's background tasks still running, when the
	// page reads it from the start (Claude Code's only).
	Workers []appDevWorker `json:"workers,omitempty"`
	// Context is how full the conversation is (app_devcontext.go), when
	// its file says: Claude Code's and Codex's.
	Context *appDevContext `json:"context,omitempty"`
}

const (
	appDevChatFirst     = 400      // entries a first load sends
	appDevChatResultMax = 6000     // a tool result's text
	appDevChatInputMax  = 4000     // a tool call's input
	appDevChatTextMax   = 64 << 10 // what an owner sends
	appDevChatFilesMax  = 20 << 20 // the files with a message, together
)

// appDevChatFiles reads the files the page sends with a message: a name,
// and the file in base64.
func appDevChatFiles(body map[string]any) ([]appAttachment, error) {
	list, _ := body["files"].([]any)
	var files []appAttachment
	total := 0
	for _, item := range list {
		file, _ := item.(map[string]any)
		name, _ := file["name"].(string)
		data, _ := file["data"].(string)
		raw, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return nil, fmt.Errorf("couldn't read %s: %w", name, err)
		}
		total += len(raw)
		if total > appDevChatFilesMax {
			return nil, fmt.Errorf("the files come to more than %s", formatDataSize(appDevChatFilesMax))
		}
		files = append(files, appAttachment{Name: name, Data: raw})
	}
	return files, nil
}

// appDevSaveChatFiles puts a message's files in the box's home,
// ~/hi/chat/<workspace>, and says where they are in the box, for the
// agent to read them.
func appDevSaveChatFiles(team, workspace string, files []appAttachment) ([]string, error) {
	home, dir := appDevHome(team), appDevResultsDir(team, "chat", workspace)
	if len(files) > 0 {
		if err := boxedMkdirAll(home, dir, 0o700); err != nil {
			return nil, err
		}
	}
	var paths []string
	for _, file := range files {
		// One word, so the path reads as one in the message.
		name := strings.Join(strings.Fields(filepath.Base(strings.TrimSpace(file.Name))), "-")
		name = appUniqueFileName(dir, strings.TrimLeft(name, "."))
		// A new file, never one there already: a name the box took, with
		// a link or a file, moves on to the next.
		ext := filepath.Ext(name)
		stem := strings.TrimSuffix(name, ext)
		err := boxedCreateFile(home, filepath.Join(dir, name), file.Data, 0o600)
		for i := 2; errors.Is(err, fs.ErrExist) && i < 100; i++ {
			name = fmt.Sprintf("%s-%d%s", stem, i, ext)
			err = boxedCreateFile(home, filepath.Join(dir, name), file.Data, 0o600)
		}
		if err != nil {
			return nil, err
		}
		paths = append(paths, "/box/home/hi/chat/"+workspace+"/"+name)
	}
	return paths, nil
}

// appDevClaudeDir is Claude Code's folder of transcripts for a working
// directory: its path with every character but letters and digits as -.
func appDevClaudeDir(cwd string) string {
	return "/box/home/.claude/projects/" + appDevNotAlnum.ReplaceAllString(cwd, "-")
}

// devChatAgent finds the agent in a workspace, with its session's
// transcript when herdr knows it.
func devChatAgent(team, workspace string) (appDevChatAgent, string, error) {
	var panes struct {
		Panes []struct {
			Pane    string `json:"pane_id"`
			Agent   string `json:"agent"`
			Status  string `json:"agent_status"`
			CWD     string `json:"cwd"`
			Session *struct {
				Kind  string `json:"kind"`
				Value string `json:"value"`
			} `json:"agent_session"`
		} `json:"panes"`
	}
	if err := appDevHerdr(team, &panes, "pane", "list", "--workspace", workspace); err != nil {
		return appDevChatAgent{}, "", err
	}
	agent := appDevChatAgent{}
	session := ""
	for _, pane := range panes.Panes {
		if agent.Pane == "" {
			agent.Pane = pane.Pane // the workspace's first pane, for a resume
		}
		if pane.Agent == "" {
			continue
		}
		agent = appDevChatAgent{Pane: pane.Pane, Agent: pane.Agent, Status: pane.Status, Running: true}
		herdrSession := ""
		if pane.Session != nil {
			herdrSession = pane.Session.Value
		}
		status, hook := appDevHookStatus(team, workspace, pane.Agent, pane.Status, herdrSession, time.Now())
		agent.Status = status
		if hook != nil {
			agent.Tool, agent.Waiting, agent.Since = hook.Tool, hook.Waiting, hook.Since
		}
		switch {
		case pane.Session != nil && strings.HasSuffix(pane.Session.Value, ".jsonl"):
			session = pane.Session.Value
		case pane.Agent == "codex":
			// herdr knows Codex's session by its id, or not at all: its file,
			// else the newest Codex session of the folder.
			if pane.Session != nil {
				session = appDevCodexSessionByID(team, pane.Session.Value)
			}
			if session == "" && pane.CWD != "" {
				session = appDevLatestCodexSession(team, pane.CWD)
			}
		case pane.Agent == "agy":
			// herdr doesn't know agy's conversation: its hooks do, else the
			// folder's newest.
			if id := appDevHookSession(team, workspace, "agy"); appDevAgyIDPattern.MatchString(id) {
				if host, ok := appDevHostPath(team, appDevAgyBrain+"/"+id+appDevAgyTranscript); ok && fileExists(host) {
					session = appDevAgyBrain + "/" + id + appDevAgyTranscript
				}
			}
			if session == "" && pane.CWD != "" {
				session = appDevLatestAgySession(team, pane.CWD)
			}
		case pane.Session != nil && pane.Session.Value != "" && pane.CWD != "":
			session = appDevClaudeDir(pane.CWD) + "/" + pane.Session.Value + ".jsonl"
		}
		break
	}
	return agent, session, nil
}

// appDevSpaceCWD is the folder a workspace's agents run in: its worktree,
// or the project's own clone.
func appDevSpaceCWD(team, workspace string) string {
	if spaces, err := appDevSpacesCached(team); err == nil {
		for _, space := range spaces {
			if space.ID == workspace && space.Path != "" {
				return space.Path
			}
		}
	}
	return "/box/repo"
}

// appDevNewer is the newer of two sessions' files, or the one there is.
func appDevNewer(team, a, b string) string {
	if a == "" || b == "" {
		return firstNonEmpty(a, b)
	}
	at := func(session string) time.Time {
		host, ok := appDevHostPath(team, session)
		if !ok {
			return time.Time{}
		}
		info, err := os.Lstat(host)
		if err != nil {
			return time.Time{}
		}
		return info.ModTime()
	}
	if at(b).After(at(a)) {
		return b
	}
	return a
}

// appDevLatestSession is the newest transcript of a working directory,
// for a workspace whose agent has stopped: of its worktree as it is now,
// not of earlier work in the same folder (appDevWorktreeBorn).
func appDevLatestSession(team, cwd string) string {
	dir := appDevClaudeDir(cwd)
	host, ok := appDevHostPath(team, dir)
	if !ok {
		return ""
	}
	entries, _ := os.ReadDir(host)
	best, newest := "", appDevWorktreeBorn(team, cwd)
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || !strings.HasSuffix(entry.Name(), ".jsonl") || !info.Mode().IsRegular() {
			continue
		}
		if !info.ModTime().Before(newest) {
			best, newest = dir+"/"+entry.Name(), info.ModTime()
		}
	}
	return best
}

var (
	appDevReminder     = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)
	appDevSlashCommand = regexp.MustCompile(`(?s)<command-name>(.*?)</command-name>.*?(?:<command-args>(.*?)</command-args>)?`)
	appDevTaskSummary  = regexp.MustCompile(`(?s)<summary>(.*?)</summary>`)
	appDevLocalTags    = regexp.MustCompile(`(?s)</?(local-command-stdout|local-command-stderr|local-command-caveat|command-message|command-name|command-args|bash-input|bash-stdout|bash-stderr)>`)
)

// appDevChatText is a message's text as people read it: without hi's and
// Claude Code's reminders, and a slash command as itself.
func appDevChatText(text string) (string, string) {
	text = strings.TrimSpace(appDevReminder.ReplaceAllString(text, ""))
	if m := appDevSlashCommand.FindStringSubmatch(text); m != nil && strings.HasPrefix(text, "<command") {
		return "note", strings.TrimSpace(m[1] + " " + m[2])
	}
	if strings.Contains(text, "<local-command-caveat>") {
		return "", ""
	}
	if strings.HasPrefix(text, "<local-command-std") || strings.HasPrefix(text, "<bash-") {
		return "note", strings.TrimSpace(appDevLocalTags.ReplaceAllString(text, ""))
	}
	if strings.HasPrefix(text, "<task-notification>") {
		// Claude Code's word that a command it left running is done, in the
		// person's turn: a note, by what its summary says.
		if m := appDevTaskSummary.FindStringSubmatch(text); m != nil {
			return "note", html.UnescapeString(strings.TrimSpace(m[1]))
		}
		return "note", "A background task finished"
	}
	if strings.HasPrefix(text, "[Request interrupted by user") {
		return "note", "Interrupted"
	}
	return "user", text
}

func appDevClip(text string, max int) string {
	if len(text) <= max {
		return text
	}
	cut := max
	for cut > 0 && !utf8RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + fmt.Sprintf("\n… (%s more)", formatDataSize(int64(len(text)-cut)))
}

func utf8RuneStart(b byte) bool { return b&0xC0 != 0x80 }

// appDevToolSummary is a tool call in a line: the command, the file, the
// pattern, as the page lists it.
func appDevToolSummary(name string, input map[string]any, cwd string) string {
	str := func(key string) string { s, _ := input[key].(string); return strings.TrimSpace(s) }
	short := func(p string) string {
		if cwd != "" && strings.HasPrefix(p, cwd+"/") {
			return strings.TrimPrefix(p, cwd+"/")
		}
		return p
	}
	switch name {
	case "Bash":
		if d := str("description"); d != "" {
			return d
		}
		line, _, _ := strings.Cut(str("command"), "\n")
		return line
	case "Read", "Edit", "Write", "MultiEdit", "NotebookEdit":
		return short(firstNonEmpty(str("file_path"), str("notebook_path")))
	case "Grep", "Glob":
		return firstNonEmpty(str("pattern"), str("glob"))
	case "WebFetch":
		return str("url")
	case "WebSearch":
		return str("query")
	case "Task", "Agent":
		return firstNonEmpty(str("description"), str("subagent_type"))
	case "TodoWrite":
		return "the to-do list"
	case "AskUserQuestion":
		if questions, _ := input["questions"].([]any); len(questions) > 0 {
			first, _ := questions[0].(map[string]any)
			if q, _ := first["question"].(string); q != "" {
				return q
			}
		}
	}
	keys := make([]string, 0, len(input))
	for key := range input {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if s, ok := input[key].(string); ok && s != "" {
			line, _, _ := strings.Cut(s, "\n")
			return line
		}
	}
	return ""
}

// appDevResultText is a tool result's text.
func appDevResultText(content any) string {
	switch c := content.(type) {
	case string:
		return c
	case []any:
		var parts []string
		for _, item := range c {
			block, _ := item.(map[string]any)
			switch block["type"] {
			case "text":
				s, _ := block["text"].(string)
				parts = append(parts, s)
			case "image":
				parts = append(parts, "[a picture]")
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

// appDevChatEntries are a transcript record's entries; most records
// (Claude Code's own bookkeeping) have none.
func appDevChatEntries(line []byte) []appDevChatEntry {
	var record struct {
		Type      string          `json:"type"`
		IsMeta    bool            `json:"isMeta"`
		Sidechain bool            `json:"isSidechain"`
		Compact   bool            `json:"isCompactSummary"`
		CWD       string          `json:"cwd"`
		Timestamp time.Time       `json:"timestamp"`
		Title     string          `json:"aiTitle"`
		Message   json.RawMessage `json:"message"`
		UUID      string          `json:"uuid"`
		Result    json.RawMessage `json:"toolUseResult"`
		// A message sent while Claude works is an attachment: a queued
		// command, which Claude reads with its next tool's result.
		Attachment struct {
			Type   string `json:"type"`
			Prompt string `json:"prompt"`
			Mode   string `json:"commandMode"`
		} `json:"attachment"`
	}
	if json.Unmarshal(line, &record) != nil || record.Sidechain {
		return nil
	}
	at := record.Timestamp
	switch record.Type {
	case "ai-title":
		if record.Title != "" {
			return []appDevChatEntry{{T: "title", Text: record.Title}}
		}
		return nil
	case "attachment":
		if a := record.Attachment; a.Type == "queued_command" && (a.Mode == "" || a.Mode == "prompt") {
			if kind, said := appDevChatText(a.Prompt); kind != "" && said != "" {
				return []appDevChatEntry{{T: kind, Text: said, At: at, UUID: record.UUID, Images: appDevImages(said, record.CWD), Ended: appDevTaskEnded(a.Prompt)}}
			}
		} else if ended := appDevTaskEnded(a.Prompt); a.Type == "queued_command" && len(ended) > 0 {
			// Read in the middle of a turn: no note, only the workers it ends.
			return []appDevChatEntry{{T: "ended", Ended: ended, At: at}}
		}
		return nil
	case "user", "assistant":
	default:
		return nil
	}
	var message struct {
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(record.Message, &message) != nil {
		return nil
	}
	if record.Type == "user" && record.Compact {
		return []appDevChatEntry{{T: "note", Text: "The conversation was compacted", At: at}}
	}
	var text string
	if json.Unmarshal(message.Content, &text) == nil {
		if record.Type == "user" {
			if record.IsMeta {
				return nil
			}
			kind, said := appDevChatText(text)
			if kind == "" || said == "" {
				return nil
			}
			return []appDevChatEntry{{T: kind, Text: said, At: at, UUID: record.UUID, Images: appDevImages(said, record.CWD), Ended: appDevTaskEnded(text)}}
		}
		return []appDevChatEntry{{T: "text", Text: text, At: at, UUID: record.UUID, Images: appDevImages(text, record.CWD)}}
	}
	var blocks []map[string]any
	if json.Unmarshal(message.Content, &blocks) != nil {
		return nil
	}
	var entries []appDevChatEntry
	var said []string
	for _, block := range blocks {
		kind, _ := block["type"].(string)
		switch {
		case kind == "text" && record.Type == "assistant":
			if s, _ := block["text"].(string); strings.TrimSpace(s) != "" {
				entries = append(entries, appDevChatEntry{T: "text", Text: s, At: at, UUID: record.UUID, Images: appDevImages(s, record.CWD)})
			}
		case kind == "text":
			if s, _ := block["text"].(string); !record.IsMeta {
				said = append(said, s)
			}
		case kind == "image" && record.Type == "user":
			said = append(said, "[a picture]")
		case kind == "thinking":
			if s, _ := block["thinking"].(string); strings.TrimSpace(s) != "" {
				entries = append(entries, appDevChatEntry{T: "thinking", Text: appDevClip(s, appDevChatResultMax), At: at})
			}
		case kind == "tool_use":
			name, _ := block["name"].(string)
			id, _ := block["id"].(string)
			input, _ := block["input"].(map[string]any)
			detail, _ := json.MarshalIndent(input, "", "  ")
			if command, ok := input["command"].(string); ok && name == "Bash" {
				detail = []byte(command)
			}
			var images []string
			if file, _ := input["file_path"].(string); name == "Read" || name == "Write" {
				images = appDevImages(file, record.CWD)
			}
			entries = append(entries, appDevChatEntry{T: "tool", ID: id, Name: name, Summary: appDevToolSummary(name, input, record.CWD),
				Detail: appDevClip(string(detail), appDevChatInputMax), At: at, Images: images})
		case kind == "tool_result":
			id, _ := block["tool_use_id"].(string)
			failed, _ := block["is_error"].(bool)
			text := appDevResultText(block["content"])
			entries = append(entries, appDevChatEntry{T: "result", ID: id, Text: appDevClip(text, appDevChatResultMax), Error: failed, At: at,
				Task: appDevBackgroundTask(record.Result), Ended: appDevTaskStopped(text)})
		}
	}
	if len(said) > 0 {
		if kind, text := appDevChatText(strings.Join(said, "\n")); kind != "" && text != "" {
			entries = append([]appDevChatEntry{{T: kind, Text: text, At: at, UUID: record.UUID, Images: appDevImages(text, record.CWD),
				Ended: appDevTaskEnded(strings.Join(said, "\n"))}}, entries...)
		}
	}
	return entries
}

// appDevImagePattern finds a picture's path in a message: absolute, from
// the home (~/), or relative to the session's folder; not a URL's.
var appDevImagePattern = regexp.MustCompile("(?i)(?:^|[\\s(\\[<\"'`])((?:~/|\\.{1,2}/|/)?[\\w.@+-]+(?:/[\\w.@+-]+)*\\.(?:png|jpe?g|gif|webp))\\b")

// appDevImageKinds are the pictures the page shows.
var appDevImageKinds = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true}

// appDevImageMax is the most pictures one entry shows.
const appDevImageMax = 6

// appDevImages are the pictures a text names, as paths in the dev box:
// only those in its home or clone, which the page can show.
func appDevImages(text, cwd string) []string {
	var images []string
	seen := map[string]bool{}
	for _, match := range appDevImagePattern.FindAllStringSubmatch(text, -1) {
		p := match[1]
		switch {
		case strings.HasPrefix(p, "~/"):
			p = path.Join("/box/home", p[2:])
		case !strings.HasPrefix(p, "/"):
			if cwd == "" {
				continue
			}
			p = path.Join(cwd, p)
		}
		p = path.Clean(p)
		if _, ok := appDevHostPath("", p); !ok || seen[p] {
			continue
		}
		seen[p] = true
		images = append(images, p)
		if len(images) == appDevImageMax {
			break
		}
	}
	return images
}

// readDevChat reads a transcript's entries from offset to its last whole
// line, and where to read from next; shown, when not nil, says which
// records (by where they start) are the conversation's.
func readDevChat(home, file string, offset int64, shown func(int64) bool) ([]appDevChatEntry, int64, bool, error) {
	f, err := boxedOpenFile(home, file)
	if err != nil {
		return nil, offset, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, offset, false, err
	}
	reset := false
	if offset < 0 || offset > info.Size() {
		offset, reset = 0, true
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, reset, err
	}
	reader := bufio.NewReaderSize(f, 1<<20)
	var entries []appDevChatEntry
	parse := appDevChatEntries
	if strings.HasPrefix(filepath.Base(file), "rollout-") {
		parse = appDevCodexEntries // Codex's session (app_devcodex.go)
	} else if filepath.Base(file) == "transcript.jsonl" {
		parse = appDevAgyEntries // agy's (app_devagy.go)
	}
	for {
		line, n, err := appReadBoxLine(reader)
		if err != nil {
			break // a line still being written waits for the next read
		}
		if line != nil && (shown == nil || shown(offset)) {
			entries = append(entries, parse(bytes.TrimSpace(line))...)
		}
		offset += n
	}
	return entries, offset, reset, nil
}

// devChat is the page's view of a workspace's session, from offset on.
func (b *appBroker) devChat(workspace, known, turns string, offset int64) (appDevChatView, error) {
	view, err := b.devChatLog(workspace, known, turns, offset)
	if err != nil {
		return view, err
	}
	// A question in the terminal isn't in the transcript until it's
	// answered, nor is what Claude is doing right now; a question comes
	// before a session, too, and from Codex.
	// herdr misses Claude Code's review of its answers, which has no "Esc
	// to cancel" under it, so Claude's screen is read whatever herdr says.
	if agent := view.Agent; agent.Running && (agent.Status == "blocked" || agent.Status == "working" || agent.Agent == "claude" || agent.Agent == "agy") {
		if text, ansi, err := devChatScreen(b.team, agent.Pane); err == nil {
			ask := appDevReadAsk(text, ansi)
			if ask != nil && view.SessionAgent == "claude" && view.Session != "" {
				// The question's own words and previews, from the transcript.
				if host, ok := appDevHostPath(b.team, view.Session); ok {
					appDevAskWithQuestions(ask, appDevAskPending(appDevHome(b.team), host))
				}
			}
			if agent.Agent == "codex" {
				// A question Codex asked while it works: from its session.
				if async := b.devCodexAsyncAsk(text, view.Session); async != nil {
					ask = async
				}
			}
			if agent.Status != "blocked" && (appDevAskTabbed(ask) || appDevAskDialog(text, ask) || ask != nil && ask.Async) {
				view.Agent.Status = "blocked"
			}
			if view.Agent.Status == "blocked" {
				view.Screen = text
				view.Ask = ask
			} else if agent.Status == "working" && agent.Agent == "claude" {
				view.Activity = appDevActivity(text)
			} else if agent.Agent == "agy" {
				// herdr can't tell agy thinking from idle: its spinner can.
				if activity := appDevAgyActivity(text); activity != "" {
					view.Agent.Status, view.Activity = "working", activity
				}
			}
			if agent.Agent == "agy" && view.SessionAgent == "agy" {
				// agy says its model and effort under its box.
				name, effort := appDevAgyNow(text)
				view.Model, view.Effort = name, effort
				b.devChatPicker(&view, appAgyFamily(name), name, effort)
			}
		}
	}
	return view, nil
}

// devChatLog is the session's entries, from its transcript.
func (b *appBroker) devChatLog(workspace, known, turns string, offset int64) (appDevChatView, error) {
	agent, session, err := devChatAgent(b.team, workspace)
	if err != nil {
		return appDevChatView{}, err
	}
	view := appDevChatView{Agent: agent, Entries: []appDevChatEntry{}}
	if agent.Running && agent.Agent != "claude" && agent.Agent != "codex" && agent.Agent != "agy" {
		view.Note = "The chat shows Claude Code's, Codex's, and agy's sessions; " + agent.Agent + "'s is in the terminal."
		return view, nil
	}
	if session == "" {
		// No agent, or one herdr doesn't know the session of: the
		// folder's newest, of the agent running, else of either.
		cwd := appDevSpaceCWD(b.team, workspace)
		kind := ""
		if agent.Running {
			kind = agent.Agent
		}
		session = appDevLatestOf(b.team, cwd, kind)
	}
	if session == "" {
		view.Note = "No session here yet."
		if agent.Running && agent.Agent == "codex" {
			view.Note = "No Codex session here yet."
		} else if agent.Running {
			view.Note = "No Claude Code session here yet."
		}
		return view, nil
	}
	codex, agy := appDevIsCodexSession(session), appDevIsAgySession(session)
	if !codex && !agy && !strings.HasPrefix(path.Clean(session), "/box/home/.claude/projects/") {
		return view, fmt.Errorf("%s isn't a Claude Code, Codex, or agy session", session)
	}
	host, _ := appDevHostPath(b.team, session)
	view.Session, view.ID = session, strings.TrimSuffix(path.Base(session), ".jsonl")
	switch {
	case codex:
		view.ID, view.SessionAgent = appDevCodexID(session), "codex"
	case agy:
		view.ID, view.SessionAgent = appDevAgyID(session), "agy"
		// Its questions are in its transcript before they're answered.
		if agent.Running && agent.Agent == "agy" && appDevAgyAsking(b.team, host) {
			view.Agent.Status, view.Agent.Waiting = "blocked", firstNonEmpty(view.Agent.Waiting, "a question")
		}
	default:
		view.SessionAgent = "claude"
	}
	codex = codex || agy // neither is Claude Code's: no rewind, model, or effort
	if session != known {
		offset, view.Reset = 0, true
	}
	var shown func(int64) bool
	if !codex {
		var now string
		var follows bool
		shown, now, follows = appDevChatBranch(appDevHome(b.team), host, turns)
		if !follows {
			offset, view.Reset = 0, true // a rewind: the conversation's branch again
		}
		view.Turns = now
	}
	entries, next, shrank, err := readDevChat(appDevHome(b.team), host, offset, shown)
	if err != nil {
		return view, err
	}
	view.Offset, view.Reset = next, view.Reset || shrank
	if offset == 0 && !codex {
		// The page follows them from here on, by the entries it gets.
		view.Workers = appDevWorkers(entries)
	}
	if offset == 0 && len(entries) > appDevChatFirst {
		// A long session: the last of it, from a turn's start.
		cut := len(entries) - appDevChatFirst
		for cut < len(entries) && entries[cut].T != "user" {
			cut++
		}
		if cut == len(entries) {
			cut = len(entries) - appDevChatFirst
		}
		view.Hidden, entries = cut, entries[cut:]
	}
	view.Entries = entries
	// The picker: what the session's agent answers with now, and what the
	// admins let its developers pick (app_devmodels.go). agy's is on its
	// screen, which devChat reads.
	if context, ok := appDevSessionContext(host, view.SessionAgent); ok && host != "" {
		view.Context = &context
	}
	switch view.SessionAgent {
	case "claude":
		view.Model, view.Effort = b.devChatModel(view.ID, host)
		b.devChatPicker(&view, appClaudeFamily(view.Model), appClaudeLabel(view.Model), view.Effort)
	case "codex":
		model, effort, at := appDevCodexNow(appDevHome(b.team), host)
		model, effort = b.devChatChosen(view.ID, at, model, effort)
		view.Model, view.Effort = model, effort
		family, _ := appCodexFamily(model)
		b.devChatPicker(&view, family, appCodexLabel(model), effort)
	}
	return view, nil
}

// devChatPicker puts the picker in the view, when the app's admin lets
// its developers pick, and the session's agent is the one running.
func (b *appBroker) devChatPicker(view *appDevChatView, model, label, effort string) {
	config, err := loadApp(b.team)
	if err != nil || config.LockModels || !view.Agent.Running || view.Agent.Agent != view.SessionAgent {
		return
	}
	view.Choose = true
	view.Pick = appDevPickFor(config, view.SessionAgent, model, label, effort)
}

// devChatChosen is the model and effort a session answers with: its last
// turn's, or what was picked in the chat since.
func (b *appBroker) devChatChosen(session string, at time.Time, model, effort string) (string, string) {
	b.devChoiceMu.Lock()
	defer b.devChoiceMu.Unlock()
	if choice, ok := b.devChoices[session]; ok {
		if choice.At.After(at) {
			return firstNonEmpty(choice.Model, model), firstNonEmpty(choice.Effort, effort)
		}
		delete(b.devChoices, session)
	}
	return model, effort
}

// appDevModels are the models the chat picks from, as Claude Code's
// /model takes them: each the latest of its kind.
var appDevModels = []string{"fable", "opus", "sonnet", "haiku"}

// appDevChoice is a model or effort picked in the chat, and when.
type appDevChoice struct {
	Model, Effort string
	At            time.Time
}

// devChatModel is the model and effort Claude Code answers with in a
// session: its last answer's, or what was picked since.
func (b *appBroker) devChatModel(session, host string) (model, effort string) {
	model, effort, at := appDevChatModel(appDevHome(b.team), host)
	return b.devChatChosen(session, at, model, effort)
}

// appDevChatModel reads the transcript's last answer for its model and
// effort.
// Opened under the dev box's home, as appDevCodexNow.
func appDevChatModel(home, host string) (model, effort string, at time.Time) {
	file, err := boxedOpenFile(home, host)
	if err != nil {
		return "", "", at
	}
	defer file.Close()
	const tail = 256 << 10
	if info, err := file.Stat(); err == nil && info.Size() > tail {
		file.Seek(info.Size()-tail, io.SeekStart)
	}
	data, _ := io.ReadAll(file)
	lines := strings.Split(string(data), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if !strings.Contains(lines[i], `"type":"assistant"`) {
			continue
		}
		var entry struct {
			Type      string    `json:"type"`
			Timestamp time.Time `json:"timestamp"`
			Effort    string    `json:"effort"`
			Message   struct {
				Model string `json:"model"`
			} `json:"message"`
		}
		if json.Unmarshal([]byte(lines[i]), &entry) != nil || entry.Type != "assistant" || !strings.HasPrefix(entry.Message.Model, "claude-") {
			continue
		}
		return entry.Message.Model, entry.Effort, entry.Timestamp
	}
	return "", "", at
}

// devChatChoose picks the session's model or effort with the agent's own
// commands, as someone would type them: Claude Code's /model and /effort,
// Codex's /model with --reasoning, agy's /model and /effort. Only what
// the admins let the app's developers pick.
func (b *appBroker) devChatChoose(agent appDevChatAgent, session, model, effort string) error {
	config, err := loadApp(b.team)
	if err != nil {
		return err
	}
	kind, known := appDevPickerKinds[agent.Agent]
	picks, _, _ := appDevAllowed(config, agent.Agent)
	switch {
	case config.LockModels:
		return errors.New("the app's admin keeps the chat's model and effort as they are")
	case !agent.Running || !known:
		return errors.New("the model and effort are picked for Claude Code, Codex, or agy, and none runs here")
	case agent.Status == "working" || agent.Status == "blocked":
		return fmt.Errorf("%s is busy: pick it when it's done", appDevPickerKinds[agent.Agent].Name)
	case model == "" && effort == "":
		return errors.New("a model or an effort")
	case model != "" && !slices.Contains(appDevKindIDs(agent.Agent), model):
		return fmt.Errorf("the model is %s, not %q", strings.Join(appDevKindIDs(agent.Agent), ", "), model)
	case effort != "" && !slices.Contains(kind.Efforts, effort):
		return fmt.Errorf("the effort is %s, not %q", strings.Join(kind.Efforts, ", "), effort)
	case model != "" && !slices.Contains(picks.Models, model), effort != "" && !slices.Contains(picks.Efforts, effort):
		return fmt.Errorf("the server's admins don't let this app use %s: ask one of them to allow it on the admin page", firstNonEmpty(model, effort))
	}
	commands, err := appDevPickCommands(b.team, agent.Agent, model, effort)
	if err != nil {
		return err
	}
	for _, command := range commands {
		if err := appDevHerdrDo(b.team, "agent", "prompt", agent.Pane, command); err != nil {
			return err
		}
	}
	if session != "" {
		b.devChoiceMu.Lock()
		if b.devChoices == nil {
			b.devChoices = map[string]appDevChoice{}
		}
		choice := b.devChoices[session]
		if model != "" {
			choice.Model = model
			if agent.Agent == "claude" {
				choice.Model = "claude-" + model
			} else if slug := strings.TrimPrefix(commands[0], "/model "); agent.Agent == "codex" {
				choice.Model, _, _ = strings.Cut(slug, " ")
			}
		}
		if effort != "" {
			choice.Effort = effort
		}
		choice.At = time.Now()
		b.devChoices[session] = choice
		b.devChoiceMu.Unlock()
	}
	return nil
}

// devChatScreen is what an agent's terminal shows, as text and with its
// colors, which say what's selected where the text doesn't.
func devChatScreen(team, pane string) (text, ansi string, err error) {
	ansi, err = appDevBoxExec(team, "herdr", "pane", "read", pane, "--source", "visible", "--lines", "40", "--format", "ansi")
	text = appDevANSI.ReplaceAllString(strings.ReplaceAll(ansi, "\r", ""), "")
	return strings.TrimRight(appDevScreenMain(text), "\n "), ansi, err
}

// appDevScreenMain is a screen without Codex's Command Center, the list of
// its sessions it draws on the left, behind a │, when ← opens it: read
// with it, a question took in the sessions' lines. Its name is left of
// the │ at its top and in its footer ("^x a focus Command Center"); the
// top may have scrolled away.
func appDevScreenMain(text string) string {
	lines := strings.Split(text, "\n")
	named := false
	for _, line := range lines {
		left, _, ok := strings.Cut(line, "│")
		named = named || ok && strings.Contains(left, "Command Center")
	}
	if !named {
		return text
	}
	// The divider: the column a │ is at on most lines.
	at := map[int]int{}
	for _, line := range lines {
		if i := strings.Index(line, "│"); i >= 0 {
			at[utf8.RuneCountInString(line[:i])]++
		}
	}
	column, most := -1, 0
	for c, n := range at {
		if n > most || n == most && c < column {
			column, most = c, n
		}
	}
	if column < 0 || most*2 < len(lines) {
		return text
	}
	for i, line := range lines {
		runes := []rune(line)
		switch {
		case len(runes) > column && runes[column] == '│':
			lines[i] = string(runes[column+1:])
		case len(runes) > column:
			lines[i] = string(runes[column:])
		default:
			lines[i] = ""
		}
		lines[i] = strings.TrimPrefix(lines[i], " ")
	}
	return strings.Join(lines, "\n")
}

// appDevANSI is a terminal's escape sequence: a color, a cursor's move.
var appDevANSI = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[()][0-9A-Za-z]`)

// appDevActivityLine is Claude Code's spinner line: a glyph, a word with
// an ellipsis, and what it has done so far in brackets.
var appDevActivityLine = regexp.MustCompile(`^\s*[^\sA-Za-z0-9]\s+([A-Z][A-Za-z'-]*…)\s*(\([^)]*\))?`)

// appDevActivity is the last spinner line on Claude Code's screen, without
// the "esc to interrupt" the chat says with its Stop button.
func appDevActivity(screen string) string {
	lines := strings.Split(screen, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		m := appDevActivityLine.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		detail := strings.Trim(m[2], "()")
		var kept []string
		for _, part := range strings.Split(detail, "·") {
			if part = strings.TrimSpace(part); part != "" && !strings.Contains(part, "esc to interrupt") {
				kept = append(kept, part)
			}
		}
		if len(kept) == 0 {
			return m[1]
		}
		return m[1] + " (" + strings.Join(kept, " · ") + ")"
	}
	return ""
}

// appDevAgyActivityLine is agy's line while it works: a braille spinner,
// then what it does ("⣷ Editing files...").
var appDevAgyActivityLine = regexp.MustCompile(`^\s*[\x{2801}-\x{28FF}]\s+(\S.*?)\s*$`)

// appDevAgyActivity is agy's spinner line on its screen, its words
// without the dots, or "" when it isn't at work.
func appDevAgyActivity(screen string) string {
	lines := strings.Split(strings.TrimRight(screen, "\n "), "\n")
	for i := len(lines) - 1; i >= 0 && i >= len(lines)-12; i-- {
		if m := appDevAgyActivityLine.FindStringSubmatch(lines[i]); m != nil {
			text := strings.TrimRight(strings.TrimSuffix(m[1], "..."), ".… ")
			if utf8.RuneCountInString(text) > 160 {
				text = string([]rune(text)[:160]) + "…"
			}
			return text + "…"
		}
	}
	return ""
}

// appDevHerdrDo runs herdr in the box for what it does, not what it says.
func appDevHerdrDo(team string, args ...string) error {
	if text, err := appDevBoxExec(team, append([]string{"herdr"}, args...)...); err != nil {
		return fmt.Errorf("herdr %s: %s", args[0]+" "+args[1], qFirstLine(strings.TrimSpace(text), err.Error()))
	}
	return nil
}

// appDevChatKeys are the keys the chat may press: an answer to a
// question in the terminal, or Esc to stop.
var appDevChatKeys = map[string]bool{"esc": true, "enter": true, "up": true, "down": true, "left": true, "right": true, "tab": true, "space": true,
	"1": true, "2": true, "3": true, "4": true, "5": true, "6": true, "7": true, "8": true, "9": true, "y": true, "n": true}

// devChatRoutes are the chat's: a session's entries, a message, keys, and
// resuming a session whose agent stopped. For the owners only.
func (b *appBroker) devChatRoutes(mux *http.ServeMux, builder func(http.ResponseWriter, *http.Request) (appPersonKey, bool),
	reply func(http.ResponseWriter, int, any), failure func(http.ResponseWriter, int, error)) {
	workspaceOK := appDevWorkspaceID
	mux.HandleFunc("GET "+appDevPagePrefix+"api/chat", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		workspace := r.URL.Query().Get("workspace")
		if !workspaceOK.MatchString(workspace) {
			failure(w, http.StatusBadRequest, fmt.Errorf("%q isn't a workspace", workspace))
			return
		}
		offset, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
		view, err := b.devChat(workspace, r.URL.Query().Get("session"), r.URL.Query().Get("turns"), offset)
		if err != nil {
			failure(w, http.StatusBadGateway, err)
			return
		}
		view.Queue = b.devQueue(workspace)
		reply(w, http.StatusOK, view)
	})
	act := func(w http.ResponseWriter, r *http.Request, do func(agent appDevChatAgent, session string, body map[string]any) error) {
		if _, ok := builder(w, r); !ok {
			return
		}
		var body map[string]any
		if err := decodeBody(r, appDevChatTextMax+appDevChatFilesMax/3*4+64<<10, &body); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		workspace, _ := body["workspace"].(string)
		if !workspaceOK.MatchString(workspace) {
			failure(w, http.StatusBadRequest, fmt.Errorf("%q isn't a workspace", workspace))
			return
		}
		agent, session, err := devChatAgent(b.team, workspace)
		if err == nil {
			err = do(agent, session, body)
		}
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{})
	}
	mux.HandleFunc("POST "+appDevPagePrefix+"api/chat/send", func(w http.ResponseWriter, r *http.Request) {
		act(w, r, func(agent appDevChatAgent, _ string, body map[string]any) error {
			if !agent.Running {
				return errors.New("no agent is running in this workspace; resume the session, or start one from the task")
			}
			text, err := appDevChatMessage(b.team, body["workspace"].(string), body)
			if err != nil {
				return err
			}
			return appDevChatPrompt(b.team, agent, text)
		})
	})
	// A picture an entry names (appDevImages), from the dev box's home or
	// clone: a picture only, never another file.
	mux.HandleFunc("GET "+appDevPagePrefix+"api/chat/image", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		p := path.Clean(r.URL.Query().Get("path"))
		if !appDevImageKinds[strings.ToLower(path.Ext(p))] || !strings.HasPrefix(p, "/") {
			failure(w, http.StatusBadRequest, fmt.Errorf("%q isn't a picture in the dev box", p))
			return
		}
		base, host, ok := appDevBoxBase(b.team, p)
		if !ok {
			failure(w, http.StatusNotFound, fmt.Errorf("%s isn't in the dev box's home or clone", p))
			return
		}
		root, rel, err := boxedOpen(base, host)
		if err != nil {
			failure(w, http.StatusNotFound, err)
			return
		}
		defer root.Close()
		serveDevFile(w, r, root, filepath.ToSlash(rel), false)
	})
	// Fork: a new chat from one of the agent's responses (app_devfork.go).
	mux.HandleFunc("POST "+appDevPagePrefix+"api/chat/fork", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		var body struct {
			Workspace string `json:"workspace"`
			UUID      string `json:"uuid"`
		}
		if err := decodeBody(r, 4<<10, &body); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		if !workspaceOK.MatchString(body.Workspace) || body.UUID == "" {
			failure(w, http.StatusBadRequest, errors.New("name the workspace and the response to fork from"))
			return
		}
		id, err := b.devChatFork(body.Workspace, body.UUID)
		if err != nil {
			failure(w, http.StatusConflict, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{"session": id})
	})
	// A message for when the agent's turn ends: into the queue.
	mux.HandleFunc("POST "+appDevPagePrefix+"api/chat/queue", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		act(w, r, func(agent appDevChatAgent, _ string, body map[string]any) error {
			if !agent.Running {
				return errors.New("no agent is running in this workspace; resume the session, or start one from the task")
			}
			workspace := body["workspace"].(string)
			text, err := appDevChatMessage(b.team, workspace, body)
			if err != nil {
				return err
			}
			shown, _ := body["shown"].(string)
			return b.devQueueAdd(workspace, appDevQueued{Text: text, Shown: firstNonEmpty(strings.TrimSpace(shown), text), By: person.Name})
		})
	})
	// Steer: a queued message now, into the turn that runs; or out of the
	// queue, unsent.
	mux.HandleFunc("POST "+appDevPagePrefix+"api/chat/queue/steer", func(w http.ResponseWriter, r *http.Request) {
		act(w, r, func(agent appDevChatAgent, _ string, body map[string]any) error {
			if !agent.Running {
				return errors.New("no agent is running in this workspace; resume the session, or start one from the task")
			}
			id, _ := body["id"].(string)
			item, err := b.devQueueTake(body["workspace"].(string), id)
			if err != nil {
				return err
			}
			if err := appDevChatPrompt(b.team, agent, item.Text); err != nil {
				b.devQueuePutBack(body["workspace"].(string), item) // back in, first
				return err
			}
			return nil
		})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/chat/queue/remove", func(w http.ResponseWriter, r *http.Request) {
		act(w, r, func(_ appDevChatAgent, _ string, body map[string]any) error {
			id, _ := body["id"].(string)
			_, err := b.devQueueTake(body["workspace"].(string), id)
			return err
		})
	})
	// A picture pasted into the terminal: the box's clipboard is empty, so
	// the page puts the picture in the box and pastes its path, which
	// Claude Code takes as the picture.
	mux.HandleFunc("POST "+appDevPagePrefix+"api/term/files", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		var body map[string]any
		if err := decodeBody(r, appDevChatFilesMax/3*4+64<<10, &body); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		files, err := appDevChatFiles(body)
		if err == nil && len(files) == 0 {
			err = errors.New("no file to put in the box")
		}
		var paths []string
		if err == nil {
			paths, err = appDevSaveChatFiles(b.team, "terminal", files)
		}
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, map[string]any{"paths": paths})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/chat/model", func(w http.ResponseWriter, r *http.Request) {
		act(w, r, func(agent appDevChatAgent, session string, body map[string]any) error {
			model, _ := body["model"].(string)
			effort, _ := body["effort"].(string)
			id, _ := body["session"].(string)
			return b.devChatChoose(agent, firstNonEmpty(id, path.Base(strings.TrimSuffix(session, ".jsonl"))), model, effort)
		})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/chat/keys", func(w http.ResponseWriter, r *http.Request) {
		act(w, r, func(agent appDevChatAgent, _ string, body map[string]any) error {
			list, _ := body["keys"].([]any)
			if !agent.Running || len(list) == 0 || len(list) > 4 {
				return errors.New("no agent to press keys for")
			}
			args := []string{"agent", "send-keys", agent.Pane}
			for _, item := range list {
				key, _ := item.(string)
				if !appDevChatKeys[key] {
					return fmt.Errorf("the chat doesn't press %q", key)
				}
				args = append(args, key)
			}
			return appDevHerdrDo(b.team, args...)
		})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/chat/answer", func(w http.ResponseWriter, r *http.Request) {
		act(w, r, func(agent appDevChatAgent, session string, body map[string]any) error {
			var text []string
			list, _ := body["text"].([]any)
			for _, item := range list {
				line, _ := item.(string)
				text = append(text, line)
			}
			index, _ := body["option"].(float64)
			label, _ := body["label"].(string)
			typed, _ := body["typed"].(string)
			return b.answerDevAsk(agent, session, text, int(index), label, typed)
		})
	})
	mux.HandleFunc("GET "+appDevPagePrefix+"api/chat/points", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		workspace := r.URL.Query().Get("workspace")
		if !workspaceOK.MatchString(workspace) {
			failure(w, http.StatusBadRequest, fmt.Errorf("%q isn't a workspace", workspace))
			return
		}
		view, err := b.devChatPoints(workspace)
		if err != nil {
			failure(w, http.StatusBadGateway, err)
			return
		}
		reply(w, http.StatusOK, view)
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/chat/rewind", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		var body struct{ Workspace, UUID, Mode string }
		if err := decodeBody(r, 4096, &body); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		if !workspaceOK.MatchString(body.Workspace) {
			failure(w, http.StatusBadRequest, fmt.Errorf("%q isn't a workspace", body.Workspace))
			return
		}
		text, err := b.devChatRewind(body.Workspace, body.UUID, body.Mode)
		if err != nil {
			failure(w, http.StatusConflict, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{"text": text})
	})
	// A workspace's sessions, both agents', newest first (app_devcodex.go).
	// Compact, and New session (app_devcontext.go): room in a conversation
	// that lasts.
	room := func(w http.ResponseWriter, r *http.Request, do func(workspace, by string) (string, error)) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var body struct {
			Workspace string `json:"workspace"`
		}
		if err := decodeBody(r, 4<<10, &body); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		if !workspaceOK.MatchString(body.Workspace) {
			failure(w, http.StatusBadRequest, fmt.Errorf("%q isn't a workspace", body.Workspace))
			return
		}
		text, err := do(body.Workspace, person.Name)
		if err != nil {
			failure(w, http.StatusConflict, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{"text": text})
	}
	mux.HandleFunc("POST "+appDevPagePrefix+"api/chat/compact", func(w http.ResponseWriter, r *http.Request) {
		room(w, r, b.devCompact)
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/chat/new-session", func(w http.ResponseWriter, r *http.Request) {
		room(w, r, func(workspace, _ string) (string, error) { return b.devNewSession(workspace) })
	})
	mux.HandleFunc("GET "+appDevPagePrefix+"api/chat/sessions", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		workspace := r.URL.Query().Get("workspace")
		if !workspaceOK.MatchString(workspace) {
			failure(w, http.StatusBadRequest, fmt.Errorf("%q isn't a workspace", workspace))
			return
		}
		sessions := appDevSessions(b.team, appDevSpaceCWD(b.team, workspace))
		if sessions == nil {
			sessions = []appDevSession{}
		}
		// The running agent's own, which the page opens rather than resumes.
		if agent, live, err := devChatAgent(b.team, workspace); err == nil && agent.Running && live != "" {
			for i := range sessions {
				if sessions[i].Session == live || strings.Contains(path.Base(live), sessions[i].ID) {
					sessions[i].Live = true
					break
				}
			}
		}
		reply(w, http.StatusOK, map[string]any{"sessions": sessions})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/chat/resume", func(w http.ResponseWriter, r *http.Request) {
		act(w, r, func(agent appDevChatAgent, _ string, body map[string]any) error {
			id, _ := body["session"].(string)
			who, _ := body["agent"].(string)
			if stop, _ := body["stop"].(bool); stop && agent.Running && appDevTaskUUID.MatchString(id) {
				// Picked from the page's session menu: the running agent ends
				// first, as Ctrl+C in the terminal ends it.
				stopped, err := appDevStopAgent(b.team, body["workspace"].(string), agent)
				if err != nil {
					return err
				}
				agent = stopped
			}
			if !agent.Running && agent.Pane != "" {
				// Trusted first, as a start: the resume never stops at its question.
				appDevTrust(b.team, firstNonEmpty(who, "claude"), appDevSpaceCWD(b.team, body["workspace"].(string)))
			}
			switch {
			case agent.Running:
				return errors.New("an agent is running in this workspace already: stop it first, with /exit or Ctrl+C in the terminal")
			case agent.Pane == "":
				return errors.New("the workspace has no pane to run the agent in")
			case !appDevTaskUUID.MatchString(id):
				return fmt.Errorf("%q isn't a session", id)
			case who == "codex":
				return appDevHerdrDo(b.team, "pane", "run", agent.Pane, "codex resume "+id)
			case who == "agy":
				if !appDevHasAgy(b.team) {
					return errors.New("the dev box has no agy now")
				}
				return appDevHerdrDo(b.team, "pane", "run", agent.Pane, "agy --dangerously-skip-permissions --conversation "+id)
			case who != "" && who != "claude":
				return fmt.Errorf("the agent is claude or codex, not %q", who)
			}
			return appDevHerdrDo(b.team, "pane", "run", agent.Pane, "claude --resume "+id)
		})
	})
}

// appDevStopAgentWait is how long appDevStopAgent gives the agent to end.
var appDevStopAgentWait = 10 * time.Second

// appDevStopAgent ends a workspace's agent as Ctrl+C in its terminal
// does: the first stops what it's doing, the next two end it (Claude
// Code and Codex ask for a second). It answers the workspace's agent
// once none runs there, its shell's pane free for a resume.
func appDevStopAgent(team, workspace string, agent appDevChatAgent) (appDevChatAgent, error) {
	deadline := time.Now().Add(appDevStopAgentWait)
	for try := 0; ; try++ {
		if try%4 == 0 {
			for range 3 {
				if err := appDevHerdrDo(team, "pane", "send-keys", agent.Pane, "ctrl+c"); err != nil {
					return agent, err
				}
				time.Sleep(150 * time.Millisecond)
			}
		}
		now, _, err := devChatAgent(team, workspace)
		if err != nil {
			return agent, err
		}
		if !now.Running {
			return now, nil
		}
		if time.Now().After(deadline) {
			return now, errors.New("the agent didn't stop: end it with /exit in the terminal, then resume")
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// appDevLatestKept is how long the newest session of a folder is kept
// before hi looks again. The chat asks every second and a half, from
// every tab, and each look read every Codex session's first line.
var appDevLatestKept = 5 * time.Second

var appDevLatest = struct {
	sync.Mutex
	found map[string]appDevLatestFound
}{found: map[string]appDevLatestFound{}}

type appDevLatestFound struct {
	session string
	at      time.Time
}

// appDevLatestOf is a folder's newest session: of the agent that runs
// there (kind), or with none running, of any of the three.
func appDevLatestOf(team, cwd, kind string) string {
	key := team + "\x00" + cwd + "\x00" + kind
	appDevLatest.Lock()
	kept, ok := appDevLatest.found[key]
	appDevLatest.Unlock()
	if ok && time.Since(kept.at) < appDevLatestKept {
		return kept.session
	}
	claude, codex := "", ""
	if kind == "" || kind == "claude" {
		claude = appDevLatestSession(team, cwd)
	}
	if kind == "" || kind == "codex" {
		codex = appDevLatestCodexSession(team, cwd)
	}
	session := appDevNewer(team, claude, codex)
	if kind == "" || kind == "agy" {
		session = appDevNewer(team, session, appDevLatestAgySession(team, cwd))
	}
	appDevLatest.Lock()
	// Folders come and go with the work: the map holds the ones asked
	// about lately, no more.
	for other, found := range appDevLatest.found {
		if time.Since(found.at) > time.Minute {
			delete(appDevLatest.found, other)
		}
	}
	appDevLatest.found[key] = appDevLatestFound{session: session, at: time.Now()}
	appDevLatest.Unlock()
	return session
}
