package cli

// A session that lasts (docs/specs/approved/hi_app_dev_lasting_work.md,
// release 3): how full a workspace's conversation is, and the two ways to
// make room in it. Compact sends the agent's own /compact, now or when
// its turn ends; New session starts the agent again with an empty
// conversation, in the same workspace and on the same branch.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// appDevContext is how full a session's conversation is.
type appDevContext struct {
	// Tokens is what the agent's latest call sent: the conversation's
	// size now.
	Tokens int `json:"tokens"`
	// Window is the model's context window.
	Window int `json:"window,omitempty"`
	// Limit is the window Claude Code compacts within when it's left on
	// auto, as hi leaves it in the dev box: 400k for the models with a 1M
	// window. It compacts a little before it (about 367k).
	Limit int `json:"limit,omitempty"`
	// Compacted says the conversation was compacted since the agent last
	// answered; Tokens is then its size after, when the agent said it.
	Compacted bool `json:"compacted,omitempty"`
	// Auto is the size at which the agent last compacted on its own, in
	// this session: Claude Code does before the window is full.
	Auto int `json:"auto,omitempty"`
}

const (
	// appDevClaudeWindow is the context window of Claude's models since
	// Opus 4.6 and Sonnet 4.6; appDevClaudeOldWindow the older ones'.
	appDevClaudeWindow    = 1_000_000
	appDevClaudeOldWindow = 200_000
	// appDevClaudeAuto is Claude Code's auto-compact window for a model
	// with a 1M window, its default (/autocompact auto): it compacts at
	// about 367k, not near 1M.
	appDevClaudeAuto = 400_000
)

// appDevClaudeOld is the models with a 200k-token window, by their ids:
// Claude 3, Opus 4, 4.1 and 4.5, Sonnet 4 and 4.5, Haiku 4.5.
var appDevClaudeOld = regexp.MustCompile(`^claude-(3-|(opus|sonnet)-4-20|opus-4-[15](-|$)|sonnet-4-5(-|$)|haiku-4-5(-|$))`)

// appDevClaudeWindowOf is a Claude model's context window.
func appDevClaudeWindowOf(model string) int {
	if appDevClaudeOld.MatchString(model) {
		return appDevClaudeOldWindow
	}
	return appDevClaudeWindow
}

// appDevContextRead keeps how far each session's file was read: a chat
// asks every second and a half, and reads only what was written since.
var appDevContextRead = struct {
	sync.Mutex
	files map[string]*appDevContextFile
}{files: map[string]*appDevContextFile{}}

type appDevContextFile struct {
	offset  int64
	context appDevContext
	model   string // Claude's, as its latest answer names it
	used    time.Time
}

// appDevContextKept is how long a file nobody asked about stays known.
const appDevContextKept = 10 * time.Minute

// appDevSessionContext is how full the session in the file host is, of
// kind claude or codex; false when it doesn't say yet.
func appDevSessionContext(host, kind string) (appDevContext, bool) {
	info, err := os.Stat(host)
	if err != nil || kind != "claude" && kind != "codex" {
		return appDevContext{}, false
	}
	key := kind + "\x00" + host
	appDevContextRead.Lock()
	defer appDevContextRead.Unlock()
	for other, file := range appDevContextRead.files {
		if time.Since(file.used) > appDevContextKept {
			delete(appDevContextRead.files, other)
		}
	}
	state := appDevContextRead.files[key]
	if state == nil || info.Size() < state.offset {
		// New, or shorter than read: a rewind wrote it again.
		state = &appDevContextFile{}
		appDevContextRead.files[key] = state
	}
	state.used = time.Now()
	if info.Size() > state.offset {
		if file, err := os.Open(host); err == nil {
			if _, err := file.Seek(state.offset, io.SeekStart); err == nil {
				reader := bufio.NewReaderSize(file, 256<<10)
				for {
					line, err := reader.ReadBytes('\n')
					if err != nil {
						break // a line still being written waits for the next read
					}
					state.offset += int64(len(line))
					appDevContextLine(state, kind, line)
				}
			}
			file.Close()
		}
	}
	context := state.context
	if kind == "claude" {
		context.Window = appDevClaudeWindowOf(state.model)
		context.Limit = context.Window
		if context.Window > appDevClaudeAuto && context.Tokens <= appDevClaudeAuto {
			// Past it, someone raised the window (/autocompact 1M).
			context.Limit = appDevClaudeAuto
		}
	}
	return context, context.Tokens > 0 || context.Compacted
}

// appDevContextLine reads one line of a session's file into what's known.
func appDevContextLine(state *appDevContextFile, kind string, line []byte) {
	if kind == "claude" {
		if !bytes.Contains(line, []byte(`"usage"`)) && !bytes.Contains(line, []byte(`"compact_boundary"`)) {
			return
		}
		var entry struct {
			Type      string `json:"type"`
			Subtype   string `json:"subtype"`
			Sidechain bool   `json:"isSidechain"`
			Message   struct {
				Model string `json:"model"`
				Usage *struct {
					Input       int `json:"input_tokens"`
					CacheRead   int `json:"cache_read_input_tokens"`
					CacheCreate int `json:"cache_creation_input_tokens"`
				} `json:"usage"`
			} `json:"message"`
			Compact *struct {
				Trigger string `json:"trigger"`
				Pre     int    `json:"preTokens"`
				Post    int    `json:"postTokens"`
			} `json:"compactMetadata"`
		}
		if json.Unmarshal(line, &entry) != nil || entry.Sidechain {
			return
		}
		switch {
		case entry.Type == "assistant" && entry.Message.Usage != nil:
			usage := entry.Message.Usage
			if sum := usage.Input + usage.CacheRead + usage.CacheCreate; sum > 0 {
				state.context.Tokens, state.context.Compacted = sum, false
				if strings.HasPrefix(entry.Message.Model, "claude-") {
					state.model = entry.Message.Model
				}
			}
		case entry.Type == "system" && entry.Subtype == "compact_boundary":
			state.context.Compacted, state.context.Tokens = true, 0
			if entry.Compact != nil {
				state.context.Tokens = entry.Compact.Post
				if entry.Compact.Trigger == "auto" && entry.Compact.Pre > 0 {
					state.context.Auto = entry.Compact.Pre
				}
			}
		}
		return
	}
	if !bytes.Contains(line, []byte(`"token_count"`)) && !bytes.Contains(line, []byte(`"compacted"`)) {
		return
	}
	var entry struct {
		Type    string `json:"type"`
		Payload struct {
			Type string `json:"type"`
			Info *struct {
				Last struct {
					Input int `json:"input_tokens"`
				} `json:"last_token_usage"`
				Window int `json:"model_context_window"`
			} `json:"info"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &entry) != nil {
		return
	}
	switch {
	case entry.Type == "event_msg" && entry.Payload.Type == "token_count" && entry.Payload.Info != nil:
		state.context.Tokens, state.context.Compacted = entry.Payload.Info.Last.Input, false
		if entry.Payload.Info.Window > 0 {
			state.context.Window = entry.Payload.Info.Window
		}
	case entry.Type == "compacted":
		state.context.Compacted, state.context.Tokens = true, 0
	}
}

// devCompact sends the agent's own /compact: now when it waits, else
// when its turn ends, from the chat's queue.
func (b *appBroker) devCompact(workspace, by string) (string, error) {
	agent, _, err := devChatAgent(b.team, workspace)
	switch {
	case err != nil:
		return "", err
	case !agent.Running:
		return "", errors.New("no agent runs in this workspace: it compacts when it runs again, from the next task or message")
	case agent.Agent != "claude" && agent.Agent != "codex":
		return "", fmt.Errorf("Compact is for Claude Code and Codex, not %s", agent.Agent)
	}
	who := appDevPickerKinds[agent.Agent].Name
	if agent.Status != "working" && agent.Status != "blocked" {
		if err := appDevChatPrompt(b.team, agent, "/compact"); err == nil {
			return who + " is compacting the conversation. The next task goes on from its summary.", nil
		}
	}
	if err := b.devQueueAdd(workspace, appDevQueued{Text: "/compact", Shown: "/compact", By: by}); err != nil {
		return "", err
	}
	return who + " compacts the conversation when its current step ends.", nil
}

// devNewSession starts a workspace's agent again with an empty
// conversation: the one running ends first. Its first message says where
// the work stands, so its conversation starts at once and the chat
// follows it.
func (b *appBroker) devNewSession(workspace string) (string, error) {
	config, err := loadApp(b.team)
	if err != nil {
		return "", err
	}
	var space appDevSpace
	if spaces, err := appDevSpacesCached(b.team); err == nil {
		for _, s := range spaces {
			if s.ID == workspace {
				space = s
			}
		}
	}
	if space.Path == "" {
		return "", errors.New("a new session is for a workspace with a worktree of its own")
	}
	agent, _, err := devChatAgent(b.team, workspace)
	if err != nil {
		return "", err
	}
	kind := agent.Agent
	if !agent.Running {
		kind = "claude"
		if latest := appDevLatestOf(b.team, space.Path, ""); appDevIsCodexSession(latest) {
			kind = "codex"
		}
	}
	if kind != "claude" && kind != "codex" {
		return "", fmt.Errorf("a new session is for Claude Code and Codex, not %s", kind)
	}
	if err := appDevAgentOK(b.team, kind, false); err != nil {
		return "", err
	}
	if agent.Running {
		if agent, err = appDevStopAgent(b.team, workspace, agent); err != nil {
			return "", err
		}
	}
	if agent.Pane == "" {
		return "", errors.New("the workspace has no pane to run the agent in")
	}
	if err := appDevTrust(b.team, kind, space.Path); err != nil {
		return "", fmt.Errorf("%s's settings: %w", kind, err)
	}
	message := appDevNewSessionMessage(b.team, space)
	command := appDevAgentCommand(kind, message)
	if kind == "claude" {
		command = appDevClaudeCommand(config, message)
	}
	if err := appDevHerdrDo(b.team, "pane", "run", agent.Pane, command); err != nil {
		return "", err
	}
	return appDevPickerKinds[kind].Name + " starts a new session in " + appDevSpaceName(space.Branch) + ", on the same branch.", nil
}

// appDevNewSessionMessage is a new session's first message: where the work
// stands, and the open tasks sent to the workspace.
func appDevNewSessionMessage(team string, space appDevSpace) string {
	var numbers []int
	for key, sent := range appDevSentTasks(team) {
		if n, err := strconv.Atoi(key); err == nil && sent.Branch == space.Branch {
			numbers = append(numbers, n)
		}
	}
	slices.Sort(numbers)
	var open []string
	for _, number := range numbers {
		if result, err := appTicketDo(team, appTicketRequest{Action: "show", Number: number}); err == nil && result.Ticket != nil && result.Ticket.State != "closed" {
			open = append(open, fmt.Sprintf("#%d %s", number, result.Ticket.Title))
		}
	}
	text := "This is a new session in this workspace, on branch " + space.Branch + "."
	if len(open) > 0 {
		text += " The open tasks sent here: " + strings.Join(open, "; ") + "."
	}
	return text + " See where the work stands with git status and git log --oneline -10 (a commit's Task: #N line names its task), say it in a few lines, and wait for the next message."
}
