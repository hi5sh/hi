package cli

// The coder's work in a Slack window (hi_slack_dev_window.md): the server
// asks the app's service on its host socket (POST /devwatch) for what the
// window shows, as the dev page's chat asks for its own: the workspaces,
// the one followed, and its session's last steps. The same request takes
// a message for the agent, or an answer to its question.

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

// appDevWatchKeep is how many of a session's last entries the service
// keeps for the windows: more than a window shows.
const appDevWatchKeep = 200

// appDevWatchNoWork is what the window says when the dev box has no work.
const appDevWatchNoWork = "The dev box has no work open. Start something new here, or ask @hi in the app's channel for something to build."

// appDevWatchWork are the dev box's pieces of work, as the dev page's
// Code tab lists them: a task's worktree or an agent at work, not
// herdr's home or the project's clone.
func appDevWatchWork(spaces []appDevSpace) []appDevSpace {
	var work []appDevSpace
	for _, space := range spaces {
		if space.Path != "" || space.Agent != "" {
			work = append(work, space)
		}
	}
	return work
}

// appDevWatchRequest is the server's: whose window, the workspace it
// follows ("" for the one hi picks), and what the person did.
type appDevWatchRequest struct {
	User      string `json:"user"`
	Name      string `json:"name,omitempty"` // as the queue says who wrote
	Workspace string `json:"workspace,omitempty"`
	Send      string `json:"send,omitempty"`
	// Answer is an option of the agent's question, counted from 1, and
	// Label its words, which the screen must still show.
	Answer int    `json:"answer,omitempty"`
	Label  string `json:"label,omitempty"`
	// Start is Start something new: what to do, filed as a task that goes
	// to the workspace followed, or to Work (with Agent, when it opens).
	Start string `json:"start,omitempty"`
	Agent string `json:"agent,omitempty"`
}

// appDevWatchSpace is a workspace, for the window's picker.
type appDevWatchSpace struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Agent  string `json:"agent,omitempty"`
	Status string `json:"status,omitempty"`
}

// appDevWatchView is what the window shows.
type appDevWatchView struct {
	Spaces    []appDevWatchSpace `json:"spaces"`
	Workspace string             `json:"workspace,omitempty"`
	Chat      appDevChatView     `json:"chat"`
	DevPage   string             `json:"dev_page,omitempty"`
	// Agents are those Start something new may start: claude, codex, and
	// agy when the box has it.
	Agents []string `json:"agents,omitempty"`
	// Done says what became of a message or an answer.
	Done string `json:"done,omitempty"`
}

// appDevWatchSession is a workspace's session as the service last read it,
// so each window's request reads only what is new.
type appDevWatchSession struct {
	session, turns string
	offset         int64
	hidden         bool
	entries        []appDevChatEntry
}

// appDevWatchCache is the sessions read for the windows, by workspace.
type appDevWatchCache struct {
	mu       sync.Mutex
	sessions map[string]*appDevWatchSession
}

var appDevWatched = appDevWatchCache{sessions: map[string]*appDevWatchSession{}}

// appDevWatchSpacesOf lists the dev box's workspaces; tests replace it.
var appDevWatchSpacesOf = appDevSpacesCached

// appDevWatchPick is the workspace a window follows: the one asked for,
// else the one that works now, else one that asks, else the first.
func appDevWatchPick(spaces []appDevSpace, asked string) string {
	for _, space := range spaces {
		if space.ID == asked {
			return asked
		}
	}
	for _, status := range []string{"working", "blocked"} {
		for _, space := range spaces {
			if space.Agent != "" && space.Status == status {
				return space.ID
			}
		}
	}
	for _, space := range spaces {
		if space.Agent != "" {
			return space.ID
		}
	}
	if len(spaces) > 0 {
		return spaces[0].ID
	}
	return ""
}

// devWatch answers the server's request for a window.
func (b *appBroker) devWatch(request appDevWatchRequest) (appDevWatchView, error) {
	config, err := loadApp(b.team)
	if err != nil {
		return appDevWatchView{}, err
	}
	if !slackIDPattern.MatchString(request.User) || !appBuilds(config, request.User) {
		return appDevWatchView{}, fmt.Errorf("only %s's owners and developers see its dev work", b.team)
	}
	view := appDevWatchView{Spaces: []appDevWatchSpace{}, Agents: []string{"claude", "codex"}}
	if appDevHasAgy(b.team) {
		view.Agents = append(view.Agents, "agy")
	}
	if strings.TrimSpace(request.Start) != "" {
		var workspace string
		view.Done, workspace, err = b.devWatchStart(config, request)
		if err != nil {
			view.Done = "Not started: " + err.Error()
		}
		if workspace != "" {
			request.Workspace = workspace
		}
	}
	spaces, err := appDevWatchSpacesOf(b.team)
	if err != nil {
		return view, err
	}
	spaces = appDevWatchWork(spaces)
	for _, space := range spaces {
		label := firstNonEmpty(space.Title, space.Label, space.Branch, space.ID)
		if space.Label != "" && space.Title != "" && space.Label != space.Title {
			label = space.Label + " · " + space.Title
		}
		view.Spaces = append(view.Spaces, appDevWatchSpace{ID: space.ID, Label: label, Agent: space.Agent, Status: space.Status})
	}
	if page, ok := loadAppDevPage(b.team); ok {
		view.DevPage = appDevPageAddress(page.URL)
	}
	view.Workspace = appDevWatchPick(spaces, request.Workspace)
	if view.Workspace == "" {
		view.Chat.Note = appDevWatchNoWork
		if strings.TrimSpace(request.Send) != "" || request.Answer > 0 {
			view.Done = "Not sent: no agent works in the dev box yet."
		}
		return view, nil
	}
	switch {
	case strings.TrimSpace(request.Start) != "":
	case strings.TrimSpace(request.Send) != "":
		view.Done, err = b.devWatchSend(view.Workspace, request)
	case request.Answer > 0:
		view.Done, err = b.devWatchAnswer(view.Workspace, request)
	}
	if err != nil {
		view.Done = "Not sent: " + err.Error()
	}
	view.Chat, err = b.devWatchChat(view.Workspace)
	return view, err
}

// devWatchStart is Start something new from the window, as on the dev
// page: a task, sent to the workspace the window follows when it takes
// tasks and isn't one task's own, else to Work. It says what happened, and the workspace to follow.
func (b *appBroker) devWatchStart(config appConfig, request appDevWatchRequest) (string, string, error) {
	agent := firstNonEmpty(request.Agent, "claude")
	by := firstNonEmpty(request.Name, request.User)
	into := ""
	for _, space := range appDevSpacesNow(config.Name) {
		if space.ID == request.Workspace && appDevTakesTasks(space) && appDevTaskInProgress(space) == 0 {
			into = space.ID
		}
	}
	ticket, sent, err := b.devStartNewInto(by, request.Start, agent, nil, into, "in Slack")
	if sent.Opened {
		appDevStartedUser(b.team, sent.Branch, request.User)
	}
	appDevSpacesForget()
	if sent.Workspace == "" {
		return "", "", err
	}
	done := fmt.Sprintf("Filed task #%d. %s", ticket.Number, sent.Text)
	if err != nil {
		done += " " + err.Error()
	}
	return done, sent.Workspace, nil
}

// devWatchChat is the workspace's session: what is new since the last
// read, put after what the service kept.
func (b *appBroker) devWatchChat(workspace string) (appDevChatView, error) {
	cache := &appDevWatched
	cache.mu.Lock()
	defer cache.mu.Unlock()
	kept := cache.sessions[b.team+"/"+workspace]
	if kept == nil {
		kept = &appDevWatchSession{}
	}
	view, err := b.devChat(workspace, kept.session, kept.turns, kept.offset)
	if err != nil {
		return view, err
	}
	if view.Reset || view.Session != kept.session {
		kept = &appDevWatchSession{hidden: view.Hidden > 0}
	}
	kept.session, kept.turns, kept.offset = view.Session, view.Turns, view.Offset
	kept.entries = append(kept.entries, view.Entries...)
	if len(kept.entries) > appDevWatchKeep {
		kept.entries, kept.hidden = append([]appDevChatEntry{}, kept.entries[len(kept.entries)-appDevWatchKeep:]...), true
	}
	cache.sessions[b.team+"/"+workspace] = kept
	view.Entries = append([]appDevChatEntry{}, kept.entries...)
	if kept.hidden {
		view.Hidden = 1
	}
	view.Queue = b.devQueue(workspace)
	return view, nil
}

// devWatchSend gives the agent a message from the window: at once when
// it waits for one, else in the queue, which sends it when its turn ends.
func (b *appBroker) devWatchSend(workspace string, request appDevWatchRequest) (string, error) {
	agent, _, err := devChatAgent(b.team, workspace)
	if err != nil {
		return "", err
	}
	if !agent.Running {
		return "", errors.New("no agent runs in this work; start one on the dev page")
	}
	text, err := appDevChatMessage(b.team, workspace, map[string]any{"text": request.Send})
	if err != nil {
		return "", err
	}
	if agent.Status == "working" || agent.Status == "blocked" {
		by := firstNonEmpty(request.Name, request.User)
		if err := b.devQueueAdd(workspace, appDevQueued{Text: text, Shown: text, By: by}); err != nil {
			return "", err
		}
		return "Queued: the agent gets it when its turn ends.", nil
	}
	if err := appDevChatPrompt(b.team, agent, text); err != nil {
		return "", err
	}
	return "Sent.", nil
}

// devWatchAnswer picks an option of the agent's question, if it still
// asks it.
func (b *appBroker) devWatchAnswer(workspace string, request appDevWatchRequest) (string, error) {
	view, err := b.devChat(workspace, "", "", 0)
	if err != nil {
		return "", err
	}
	ask := view.Ask
	if ask == nil || request.Answer > len(ask.Options) || ask.Options[request.Answer-1].Label != request.Label {
		return "", errors.New("the agent doesn't ask that any more")
	}
	if err := b.answerDevAsk(view.Agent, view.Session, ask.Text, request.Answer-1, request.Label, ""); err != nil {
		return "", err
	}
	return "Answered: " + request.Label + ".", nil
}

// appDevPageAddress is the dev page's address without its query, which
// may carry a key: people open it signed in.
func appDevPageAddress(raw string) string {
	address, _, _ := strings.Cut(raw, "?")
	address, _, _ = strings.Cut(address, "#")
	return address
}
