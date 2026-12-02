package cli

// The coder's work in a Slack window (hi_slack_dev_window.md): /hi dev
// here in an app's channel opens a window on the dev box's work, which
// the server redraws while it is open, from what the app's service reads
// of the agent's session (app_devwatch.go). The window takes a message
// for the agent, and answers to its questions, as the dev page's chat
// does. Only the app's owners and developers open it.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/slack-go/slack"
)

const (
	// devWatchCallback is the window's; devWatchSpaceAction its work
	// picker, devWatchAnswerAction (and a number) its question's options.
	devWatchCallback     = "dev_watch"
	devWatchSpaceAction  = "dev_watch_space"
	devWatchAnswerAction = "dev_watch_answer"
	devWatchMessage      = "message"
	// devWatchBlocks is how many blocks the steps may take of Slack's 100,
	// and devWatchText how much text, of its 250 KB.
	devWatchBlocks = 80
	devWatchText   = 60 << 10
)

// devWatchEvery is how often a window is redrawn, at most; devWatchMost
// how long it is followed; devWatchSpread how often Slack may be asked,
// across all the windows (Slack allows about 100 updates a minute). Tests
// shorten them.
var (
	devWatchEvery  = 2 * time.Second
	devWatchMost   = time.Hour
	devWatchSpread = time.Second
)

// devWatchCall asks the app's service for its window; ok is false when
// the app isn't running. Tests replace it.
var devWatchCall = func(app string, request appDevWatchRequest) (appDevWatchView, bool, error) {
	var view appDevWatchView
	ok, err := appHostCall(app, "/devwatch", request, &view)
	return view, ok, err
}

// devWatch is one open window.
type devWatch struct {
	mu        sync.Mutex
	drawing   sync.Mutex
	app, user string
	name      string // the person's, for the queue
	viewID    string
	workspace string
	// input counts the messages sent, and names the text box after it: a
	// new name empties it, and the same keeps what is being typed.
	input int
	done  string // what became of the last message or answer
	last  appDevWatchView
	drawn string // the blocks last sent
	stop  chan struct{}
	ended bool
}

// devWatches are the server's open windows, by view ID.
type devWatches struct {
	mu   sync.Mutex
	open map[string]*devWatch
}

var devWatching = devWatches{open: map[string]*devWatch{}}

// devWatchRunning counts the windows' work running, which tests wait for.
var devWatchRunning sync.WaitGroup

// devWatchGo runs a window's work in the background.
func devWatchGo(work func()) {
	devWatchRunning.Add(1)
	go func() {
		defer devWatchRunning.Done()
		work()
	}()
}

func (d *devWatches) get(viewID string) *devWatch {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.open[viewID]
}

func (d *devWatches) put(w *devWatch) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.open[w.viewID] = w
}

func (d *devWatches) drop(viewID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if w := d.open[viewID]; w != nil {
		delete(d.open, viewID)
		close(w.stop)
	}
}

func (d *devWatches) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.open)
}

// devHereApp is the app /hi dev here is about: the channel's, or the one
// named first (/hi <app> dev here). ok is false for any other command.
func devHereApp(command slack.SlashCommand) (string, bool) {
	words := strings.Fields(strings.ToLower(command.Text))
	switch {
	case len(words) == 2 && words[0] == "dev" && words[1] == "here":
		return appChannelApp(command.ChannelID, ""), true
	case len(words) == 3 && words[1] == "dev" && words[2] == "here":
		if _, err := loadTeam(words[0]); err != nil {
			return "", true
		}
		return words[0], true
	}
	return "", false
}

// devHere opens the window for /hi dev here.
func (b *slackBridge) devHere(command slack.SlashCommand, app string) map[string]any {
	respond := func(text string) map[string]any {
		return map[string]any{"response_type": "ephemeral", "text": text}
	}
	if app == "" {
		return respond("No app has this channel. Type `/hi dev here` in an app's channel, or `/hi <app> dev here`.")
	}
	config, err := loadTeam(app)
	if err != nil {
		return respond(err.Error())
	}
	if !appBuilds(config, command.UserID) {
		b.server.audit("slack:"+command.UserID, "refused command", "/hi "+command.Text, "not a developer of "+app)
		return respond(fmt.Sprintf("Only %s's owners and developers see its dev work.", app))
	}
	w := &devWatch{app: app, user: command.UserID, name: command.UserName, stop: make(chan struct{})}
	opened, err := b.api.OpenView(command.TriggerID, devWatchModal(w, nil, "Reading the dev box…"))
	if err != nil {
		fmt.Fprintf(b.server.log, "slack: the dev window: %v\n", err)
		return respond("Slack didn't open the window: " + err.Error())
	}
	if opened != nil {
		w.viewID = opened.ID
	}
	if w.viewID == "" {
		return nil
	}
	devWatching.put(w)
	devWatchGo(func() { b.devWatchLoop(w) })
	return nil
}

// devWatchLoop redraws a window until it closes, or for devWatchMost.
func (b *slackBridge) devWatchLoop(w *devWatch) {
	until := time.Now().Add(devWatchMost)
	for {
		b.devWatchDraw(w, appDevWatchRequest{})
		wait := max(devWatchEvery, time.Duration(devWatching.count())*devWatchSpread)
		select {
		case <-w.stop:
			return
		case <-time.After(wait):
		}
		if time.Now().After(until) {
			w.mu.Lock()
			w.ended = true
			w.drawn = ""
			w.mu.Unlock()
			b.devWatchDraw(w, appDevWatchRequest{})
			devWatching.drop(w.viewID)
			return
		}
	}
}

// devWatchDraw asks the app's service, with what the person did if
// anything, and redraws the window when it changed.
func (b *slackBridge) devWatchDraw(w *devWatch, request appDevWatchRequest) {
	// One draw at a time; w.mu only while the window's state is read or
	// changed, so Send answers Slack at once while a draw waits.
	w.drawing.Lock()
	defer w.drawing.Unlock()
	w.mu.Lock()
	ended := w.ended
	request.User, request.Name, request.Workspace = w.user, w.name, w.workspace
	w.mu.Unlock()
	var view appDevWatchView
	ok, err := false, error(nil)
	if !ended {
		view, ok, err = devWatchCall(w.app, request)
	}
	w.mu.Lock()
	problem := ""
	switch {
	case ended:
	case err != nil:
		problem = "hi couldn't read the dev box: " + err.Error()
	case !ok:
		problem = w.app + " isn't running. Start it on the admin page, then open this again."
	default:
		w.last = view
		if w.workspace == request.Workspace {
			w.workspace = view.Workspace // else the picker chose another since
		}
		if view.Done != "" {
			w.done = view.Done
		}
	}
	if acted := request.Send != "" || request.Answer > 0; acted && problem != "" {
		w.done = "Not sent."
	} else if acted && (!ok || view.Done == "") && !ended {
		w.done = ""
	}
	modal := devWatchModal(w, &w.last, problem)
	data, _ := json.Marshal(modal.Blocks)
	same := string(data) == w.drawn
	w.mu.Unlock()
	if same {
		return
	}
	if _, err := b.api.UpdateView(modal, "", "", w.viewID); err != nil {
		if strings.Contains(err.Error(), "not_found") {
			devWatchGo(func() { devWatching.drop(w.viewID) }) // closed without telling
			return
		}
		fmt.Fprintf(b.server.log, "slack: the dev window of %s: %v\n", w.app, err)
		return
	}
	w.mu.Lock()
	w.drawn = string(data)
	w.mu.Unlock()
}

// devWatchFor is the window a click or Send came from: an open one, or,
// after the server restarted, the same window followed again.
func (b *slackBridge) devWatchFor(callback slack.InteractionCallback) *devWatch {
	if w := devWatching.get(callback.View.ID); w != nil {
		return w
	}
	app := callback.View.PrivateMetadata
	config, err := loadTeam(app)
	if err != nil || !appBuilds(config, callback.User.ID) {
		return nil
	}
	w := &devWatch{app: app, user: callback.User.ID, name: callback.User.Name, viewID: callback.View.ID, stop: make(chan struct{})}
	devWatching.put(w)
	devWatchGo(func() { b.devWatchLoop(w) })
	return w
}

// devWatchAction acts on the window's picker and question buttons.
func (b *slackBridge) devWatchAction(callback slack.InteractionCallback) {
	w := b.devWatchFor(callback)
	if w == nil || len(callback.ActionCallback.BlockActions) == 0 {
		return
	}
	action := callback.ActionCallback.BlockActions[0]
	switch {
	case action.ActionID == devWatchSpaceAction:
		w.mu.Lock()
		w.workspace, w.done = action.SelectedOption.Value, ""
		w.mu.Unlock()
		b.devWatchDraw(w, appDevWatchRequest{})
	case strings.HasPrefix(action.ActionID, devWatchAnswerAction):
		number, label, _ := strings.Cut(action.Value, "|")
		index, _ := strconv.Atoi(number)
		b.devWatchDraw(w, appDevWatchRequest{Answer: index, Label: label})
	}
}

// devWatchSubmit is Send: the window stays open, with its text box
// emptied, while the message goes to the agent.
func (b *slackBridge) devWatchSubmit(callback slack.InteractionCallback) map[string]any {
	w := b.devWatchFor(callback)
	if w == nil {
		return nil // the window closes
	}
	w.mu.Lock()
	text := ""
	if callback.View.State != nil {
		text = strings.TrimSpace(callback.View.State.Values[devWatchInputBlock(w.input)][devWatchMessage].Value)
	}
	if text != "" {
		w.input++
		w.done = "Sending…"
	}
	modal := devWatchModal(w, &w.last, "")
	data, _ := json.Marshal(modal.Blocks)
	w.drawn = string(data)
	w.mu.Unlock()
	devWatchGo(func() { b.devWatchDraw(w, appDevWatchRequest{Send: text}) })
	return map[string]any{"response_action": "update", "view": modal}
}

// devWatchInputBlock is the text box's block ID for a count of messages.
func devWatchInputBlock(input int) string {
	return fmt.Sprintf("%s-%d", devWatchMessage, input)
}

// devWatchAgentNames are the agents as people know them.
var devWatchAgentNames = map[string]string{"claude": "Claude Code", "codex": "Codex", "agy": "agy"}

// devWatchModal is the window, from the service's view (nil before the
// first), with a problem in place of the steps when there is one.
func devWatchModal(w *devWatch, view *appDevWatchView, problem string) slack.ModalViewRequest {
	title := w.app + " · dev"
	if len(title) > 24 {
		title = appDevClip(w.app, 24)
	}
	var blocks []slack.Block
	context := func(text string) {
		blocks = append(blocks, slack.NewContextBlock("", slack.NewTextBlockObject(slack.MarkdownType, appDevClip(text, 2900), false, false)))
	}
	if view != nil && len(view.Spaces) > 1 {
		var options []*slack.OptionBlockObject
		var chosen *slack.OptionBlockObject
		for _, space := range view.Spaces[:min(len(view.Spaces), 100)] {
			label := space.Label
			if space.Status != "" && space.Agent != "" {
				label += " · " + space.Status
			}
			option := slack.NewOptionBlockObject(space.ID, slackPlain(appDevClip(label, 75)), nil)
			options = append(options, option)
			if space.ID == view.Workspace {
				chosen = option
			}
		}
		picker := slack.NewOptionsSelectBlockElement(slack.OptTypeStatic, slackPlain("Work"), devWatchSpaceAction, options...)
		picker.InitialOption = chosen
		blocks = append(blocks, slack.NewSectionBlock(slack.NewTextBlockObject(slack.MarkdownType, "*Work*", false, false), nil,
			slack.NewAccessory(picker)))
	} else if view != nil && len(view.Spaces) == 1 {
		context("*Work:* " + devWatchEscape(view.Spaces[0].Label))
	}
	switch {
	case w.ended:
		context(fmt.Sprintf("Stopped following after %s. Type `/hi dev here` to follow it again.", formatDuration(devWatchMost)))
	case problem != "":
		context(":warning: " + devWatchEscape(problem))
	case view != nil:
		if state := devWatchState(view.Chat); state != "" {
			context(state)
		}
	}
	if view != nil {
		blocks = append(blocks, slack.NewDividerBlock())
		blocks = append(blocks, devWatchSteps(view.Chat)...)
		if ask := view.Chat.Ask; ask != nil && view.Chat.Agent.Status == "blocked" {
			blocks = append(blocks, devWatchAsk(ask)...)
		}
		if n := len(view.Chat.Queue); n > 0 {
			context(fmt.Sprintf("%d %s for the agent's turn to end.", n, map[bool]string{true: "message waits", false: "messages wait"}[n == 1]))
		}
	}
	if w.done != "" {
		context(devWatchEscape(w.done))
	}
	box := slack.NewPlainTextInputBlockElement(slackPlain("Write to the agent"), devWatchMessage)
	box.Multiline = true
	blocks = append(blocks, slack.NewInputBlock(devWatchInputBlock(w.input), slackPlain("Message the agent"), nil, box).WithOptional(true))
	if view != nil && view.DevPage != "" {
		open := slack.NewButtonBlockElement(homeLinkAction+"-devpage", "dev page", slackPlain("Open the dev page"))
		open.URL = view.DevPage
		blocks = append(blocks, slack.NewActionBlock("", open))
	}
	return slack.ModalViewRequest{
		Type:            slack.VTModal,
		CallbackID:      devWatchCallback,
		Title:           slackPlain(title),
		Close:           slackPlain("Close"),
		Submit:          slackPlain("Send"),
		Blocks:          slack.Blocks{BlockSet: blocks},
		PrivateMetadata: w.app,
		NotifyOnClose:   true,
	}
}

// devWatchState is the agent's line: who, what it does, since when.
func devWatchState(chat appDevChatView) string {
	agent := chat.Agent
	if !agent.Running {
		return firstNonEmpty(devWatchEscape(chat.Note), "No agent runs in this work.")
	}
	parts := []string{"*" + firstNonEmpty(devWatchAgentNames[agent.Agent], agent.Agent) + "*", firstNonEmpty(agent.Status, "idle")}
	switch {
	case chat.Activity != "":
		parts = append(parts, devWatchEscape(chat.Activity))
	case agent.Tool != "":
		parts = append(parts, devWatchEscape(agent.Tool))
	case agent.Waiting != "":
		parts = append(parts, "waits for "+devWatchEscape(agent.Waiting))
	}
	return strings.Join(parts, " · ")
}

// devWatchSteps are the session's last steps that fit: what people
// wrote, what the agent said, and its tool calls a line each, with how
// they ended.
func devWatchSteps(chat appDevChatView) []slack.Block {
	results := map[string]appDevChatEntry{}
	for _, entry := range chat.Entries {
		if entry.T == "result" && entry.ID != "" {
			results[entry.ID] = entry
		}
	}
	section := func(text string) slack.Block {
		return slack.NewSectionBlock(slack.NewTextBlockObject(slack.MarkdownType, text, false, false), nil, nil)
	}
	var steps [][]slack.Block // newest first
	var tools []string        // tool lines not yet put in a block, newest first
	flush := func() {
		for len(tools) > 0 {
			n := min(len(tools), 10)
			var elements []slack.MixedElement
			for i := n - 1; i >= 0; i-- {
				elements = append(elements, slack.NewTextBlockObject(slack.MarkdownType, tools[i], false, false))
			}
			steps = append(steps, []slack.Block{slack.NewContextBlock("", elements...)})
			tools = tools[n:]
		}
	}
	size, count := 0, 0
	full := false
	for i := len(chat.Entries) - 1; i >= 0 && !full; i-- {
		entry := chat.Entries[i]
		var text string
		switch entry.T {
		case "tool":
			mark := "…"
			if result, ok := results[entry.ID]; ok {
				mark = map[bool]string{true: ":x:", false: ":white_check_mark:"}[result.Error]
			}
			line := mark + " *" + devWatchEscape(entry.Name) + "*"
			if entry.Summary != "" {
				line += "  " + devWatchEscape(appDevClip(strings.ReplaceAll(entry.Summary, "\n", " "), 200))
			}
			if result, ok := results[entry.ID]; ok && result.Error {
				first, _, _ := strings.Cut(strings.TrimSpace(result.Text), "\n")
				line += " · " + devWatchEscape(appDevClip(first, 200))
			}
			tools = append(tools, line)
			size += len(line)
			continue
		case "user":
			text = ":speech_balloon: " + devWatchEscape(appDevClip(entry.Text, 1500))
		case "text":
			text = devWatchMrkdwn(appDevClip(entry.Text, 2900))
		case "title", "note":
			text = "_" + devWatchEscape(appDevClip(entry.Text, 300)) + "_"
		default:
			continue // thinking, results, and what the page alone draws
		}
		flush()
		steps = append(steps, []slack.Block{section(text)})
		size += len(text)
		count = len(steps)
		full = count >= devWatchBlocks || size >= devWatchText
	}
	flush()
	if len(steps) > devWatchBlocks {
		steps, full = steps[:devWatchBlocks], true
	}
	var blocks []slack.Block
	if full || chat.Hidden > 0 {
		blocks = append(blocks, slack.NewContextBlock("", slack.NewTextBlockObject(slack.MarkdownType, "_Earlier steps are on the dev page._", false, false)))
	}
	if len(steps) == 0 && chat.Note != "" && chat.Agent.Running {
		blocks = append(blocks, section("_"+devWatchEscape(chat.Note)+"_"))
	}
	for i := len(steps) - 1; i >= 0; i-- {
		blocks = append(blocks, steps[i]...)
	}
	return blocks
}

// devWatchAsk is the agent's question, with its options as buttons.
func devWatchAsk(ask *appDevAsk) []slack.Block {
	question := firstNonEmpty(ask.Question, strings.Join(ask.Text, "\n"))
	blocks := []slack.Block{slack.NewSectionBlock(slack.NewTextBlockObject(slack.MarkdownType,
		":raising_hand: "+devWatchEscape(appDevClip(question, 2800)), false, false), nil, nil)}
	var buttons []slack.BlockElement
	for i, option := range ask.Options[:min(len(ask.Options), 10)] {
		value := strconv.Itoa(i+1) + "|" + option.Label
		if len(value) > 2000 {
			continue
		}
		buttons = append(buttons, slack.NewButtonBlockElement(devWatchAnswerAction+strconv.Itoa(i+1), value, slackPlain(appDevClip(option.Label, 75))))
	}
	if len(buttons) > 0 {
		blocks = append(blocks, slack.NewActionBlock("", buttons...))
	}
	return blocks
}

// devWatchEscape makes text safe in Slack's mrkdwn.
func devWatchEscape(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
}

var (
	devWatchBold    = regexp.MustCompile(`\*\*(.+?)\*\*`)
	devWatchHeading = regexp.MustCompile(`(?m)^#{1,6}\s+(.+)$`)
	devWatchLink    = regexp.MustCompile(`\[([^\]\n]+)\]\((https?://[^)\s]+)\)`)
)

// devWatchMrkdwn is an agent's Markdown in Slack's mrkdwn: bold, headings
// and links; code blocks are the same in both.
func devWatchMrkdwn(text string) string {
	text = devWatchEscape(text)
	text = devWatchBold.ReplaceAllString(text, "*$1*")
	text = devWatchHeading.ReplaceAllString(text, "*$1*")
	return devWatchLink.ReplaceAllString(text, "<$2|$1>")
}
