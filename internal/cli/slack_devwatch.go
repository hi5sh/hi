package cli

// The coder's work in a Slack window (hi_slack_dev_window.md): /hi dev
// here in an app's channel opens a window on the dev box's work, which
// the server redraws while it is open, from what the app's service reads
// of the agent's session (app_devwatch.go). The window takes a message
// for the agent, and answers to its questions, as the dev page's chat
// does. Only the app's owners and developers open it.

import (
	"encoding/json"
	"errors"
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
	// devWatchNew is the picker's Start something new; devWatchAgentBlock
	// and devWatchAgentAction the agent it starts.
	devWatchNew         = "new"
	devWatchAgentBlock  = "agent"
	devWatchAgentAction = "dev_watch_agent"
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
	// starting is Start something new, picked; loaded says the app's
	// service answered once.
	starting, loaded bool
}

// startMode says the window starts new work: picked, or the box has none.
// Under w.mu.
func (w *devWatch) startMode() bool {
	return !w.ended && (w.starting || w.loaded && len(w.last.Spaces) == 0)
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
		w.last, w.loaded = view, true
		if w.workspace == request.Workspace {
			w.workspace = view.Workspace // else the picker chose another since
		}
		if view.Done != "" {
			w.done = view.Done
		}
	}
	if acted := request.Send != "" || request.Answer > 0 || request.Start != ""; acted && problem != "" {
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
		detail := err.Error()
		var refused slack.SlackErrorResponse
		if errors.As(err, &refused) && len(refused.ResponseMetadata.Messages) > 0 {
			detail += ": " + strings.Join(refused.ResponseMetadata.Messages, "; ")
		}
		fmt.Fprintf(b.server.log, "slack: the dev window of %s: %s\n", w.app, detail)
		// Say so in the window, not "Reading the dev box…" for ever; the
		// same view isn't sent again until it changes.
		w.mu.Lock()
		w.drawn = string(data)
		fallback := devWatchModal(w, nil, "Slack didn't take this view ("+detail+"). Open the dev page to follow the work.")
		w.mu.Unlock()
		b.api.UpdateView(fallback, "", "", w.viewID)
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
		if action.SelectedOption.Value == devWatchNew {
			w.starting, w.done = true, ""
		} else {
			w.workspace, w.starting, w.done = action.SelectedOption.Value, false, ""
		}
		w.drawn = "" // the mode changed: draw even if the service's answer didn't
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
	text, agent, block := "", "", devWatchInputBlock(w.input)
	if callback.View.State != nil {
		text = strings.TrimSpace(callback.View.State.Values[block][devWatchMessage].Value)
		agent = callback.View.State.Values[devWatchAgentBlock][devWatchAgentAction].SelectedOption.Value
	}
	request := appDevWatchRequest{Send: text}
	if w.startMode() {
		if text == "" {
			w.mu.Unlock()
			return map[string]any{"response_action": "errors", "errors": map[string]string{block: "Say what to do."}}
		}
		request = appDevWatchRequest{Start: text, Agent: agent}
		w.starting = false
		w.loaded = false // until the new work is listed
	}
	if text != "" {
		w.input++
		w.done = map[bool]string{true: "Starting…", false: "Sending…"}[request.Start != ""]
	}
	modal := devWatchModal(w, &w.last, "")
	data, _ := json.Marshal(modal.Blocks)
	w.drawn = string(data)
	w.mu.Unlock()
	devWatchGo(func() { b.devWatchDraw(w, request) })
	return map[string]any{"response_action": "update", "view": modal}
}

// slackClip fits text in Slack's limit of max characters, with … where
// it was cut: Slack counts characters, and refuses a view over a limit.
func slackClip(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return strings.TrimRight(string(runes[:max-1]), " ") + "…"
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
	title := slackClip(w.app+" · dev", 24)
	var blocks []slack.Block
	context := func(text string) {
		blocks = append(blocks, slack.NewContextBlock("", slack.NewTextBlockObject(slack.MarkdownType, slackClip(text, 2900), false, false)))
	}
	starting := view != nil && w.startMode()
	if view != nil && !w.ended {
		// The work there is, to follow, and Start something new.
		var options []*slack.OptionBlockObject
		var chosen *slack.OptionBlockObject
		for _, space := range view.Spaces[:min(len(view.Spaces), 99)] {
			label := space.Label
			if space.Status != "" && space.Agent != "" {
				label += " · " + space.Status
			}
			option := slack.NewOptionBlockObject(space.ID, slackPlain(slackClip(label, 75)), nil)
			options = append(options, option)
			if space.ID == view.Workspace && !starting {
				chosen = option
			}
		}
		fresh := slack.NewOptionBlockObject(devWatchNew, slackPlain("＋ Start something new"), nil)
		options = append(options, fresh)
		if starting {
			chosen = fresh
		}
		picker := slack.NewOptionsSelectBlockElement(slack.OptTypeStatic, slackPlain("Pick the work"), devWatchSpaceAction, options...)
		picker.InitialOption = chosen
		blocks = append(blocks, slack.NewSectionBlock(slack.NewTextBlockObject(slack.MarkdownType, "*Work*", false, false), nil,
			slack.NewAccessory(picker)))
	}
	switch {
	case w.ended:
		context(fmt.Sprintf("Stopped following after %s. Type `/hi dev here` to follow it again.", formatDuration(devWatchMost)))
	case problem != "":
		context(":warning: " + devWatchEscape(problem))
	case starting:
		context("Files what you write as a task, and starts it in a worktree of its own, as *Start something new* on the dev page does.")
	case view != nil:
		if state := devWatchState(view.Chat); state != "" {
			context(state)
		}
	}
	// Slack scrolls a window to its top when it is redrawn: what is new
	// goes there. The question, the box, then the steps, newest first.
	if view != nil && !starting {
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
	submit := "Send"
	if starting {
		submit = "Start"
		box := slack.NewPlainTextInputBlockElement(slackPlain("What should the agent do?"), devWatchMessage)
		box.Multiline = true
		blocks = append(blocks, slack.NewInputBlock(devWatchInputBlock(w.input), slackPlain("What to do"), nil, box).WithOptional(true))
		var agents []*slack.OptionBlockObject
		for _, agent := range view.Agents {
			agents = append(agents, slack.NewOptionBlockObject(agent, slackPlain(firstNonEmpty(devWatchAgentNames[agent], agent)), nil))
		}
		if len(agents) > 0 {
			pick := slack.NewOptionsSelectBlockElement(slack.OptTypeStatic, slackPlain("Agent"), devWatchAgentAction, agents...)
			pick.InitialOption = agents[0]
			blocks = append(blocks, slack.NewInputBlock(devWatchAgentBlock, slackPlain("Agent"), nil, pick))
		}
	} else {
		box := slack.NewPlainTextInputBlockElement(slackPlain("Write to the agent"), devWatchMessage)
		box.Multiline = true
		blocks = append(blocks, slack.NewInputBlock(devWatchInputBlock(w.input), slackPlain("Message the agent"), nil, box).WithOptional(true))
	}
	if view != nil && view.DevPage != "" {
		open := slack.NewButtonBlockElement(homeLinkAction+"-devpage", "dev page", slackPlain("Open the dev page"))
		open.URL = view.DevPage
		blocks = append(blocks, slack.NewActionBlock("", open))
	}
	if view != nil && !starting {
		blocks = append(blocks, slack.NewDividerBlock())
		blocks = append(blocks, devWatchSteps(view.Chat)...)
	}
	return slack.ModalViewRequest{
		Type:            slack.VTModal,
		CallbackID:      devWatchCallback,
		Title:           slackPlain(title),
		Close:           slackPlain("Close"),
		Submit:          slackPlain(submit),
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
	parts := []string{"*" + firstNonEmpty(devWatchAgentNames[agent.Agent], agent.Agent, "The agent") + "*", firstNonEmpty(agent.Status, "idle")}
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
			for _, line := range tools[:n] {
				elements = append(elements, slack.NewTextBlockObject(slack.MarkdownType, line, false, false))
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
				line += "  " + devWatchEscape(slackClip(strings.ReplaceAll(entry.Summary, "\n", " "), 200))
			}
			if result, ok := results[entry.ID]; ok && result.Error {
				first, _, _ := strings.Cut(strings.TrimSpace(result.Text), "\n")
				line += " · " + devWatchEscape(slackClip(first, 200))
			}
			tools = append(tools, line)
			size += len(line)
			continue
		case "user":
			text = ":speech_balloon: " + devWatchEscape(slackClip(entry.Text, 1500))
		case "text":
			// A long message in parts, cut between lines, so its
			// formatting holds: Slack takes 3000 characters a section.
			flush()
			var parts []slack.Block
			for _, part := range devWatchParts(entry.Text, 2400, 4) {
				parts = append(parts, section(devWatchMrkdwn(part)))
				size += len(part)
			}
			steps = append(steps, parts)
			count = len(steps)
			full = count >= devWatchBlocks || size >= devWatchText
			continue
		case "title", "note":
			text = "_" + devWatchEscape(slackClip(entry.Text, 300)) + "_"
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
	if len(steps) == 0 && chat.Note != "" && chat.Agent.Running {
		blocks = append(blocks, section("_"+devWatchEscape(chat.Note)+"_"))
	}
	for _, step := range steps {
		blocks = append(blocks, step...)
	}
	if full || chat.Hidden > 0 {
		blocks = append(blocks, slack.NewContextBlock("", slack.NewTextBlockObject(slack.MarkdownType, "_Earlier steps are on the dev page._", false, false)))
	}
	return blocks
}

// devWatchAsk is the agent's question, with its options as buttons.
func devWatchAsk(ask *appDevAsk) []slack.Block {
	question := firstNonEmpty(ask.Question, strings.Join(ask.Text, "\n"))
	blocks := []slack.Block{slack.NewSectionBlock(slack.NewTextBlockObject(slack.MarkdownType,
		":raising_hand: "+devWatchEscape(slackClip(question, 2400)), false, false), nil, nil)}
	var buttons []slack.BlockElement
	for i, option := range ask.Options[:min(len(ask.Options), 10)] {
		value := strconv.Itoa(i+1) + "|" + option.Label
		if len(value) > 2000 {
			continue
		}
		buttons = append(buttons, slack.NewButtonBlockElement(devWatchAnswerAction+strconv.Itoa(i+1), value, slackPlain(slackClip(option.Label, 75))))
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
	devWatchBullet  = regexp.MustCompile(`(?m)^(\s*)[-*]\s+`)
	devWatchLink    = regexp.MustCompile(`\[([^\]\n]+)\]\((https?://[^)\s]+)\)`)
)

// devWatchMrkdwn is an agent's Markdown in Slack's mrkdwn: bold, headings
// and links; code blocks are the same in both.
// devWatchParts cuts text into parts of at most max characters, between
// lines where it can, and at most most parts: the last says the rest is
// on the dev page.
func devWatchParts(text string, max, most int) []string {
	text = strings.TrimSpace(text)
	var parts []string
	for text != "" {
		runes := []rune(text)
		if len(runes) <= max {
			parts = append(parts, text)
			break
		}
		if len(parts) == most-1 {
			parts = append(parts, strings.TrimSpace(string(runes[:max-40]))+"\n_… the rest is on the dev page._")
			break
		}
		cut := string(runes[:max])
		if at := strings.LastIndex(cut, "\n"); at > len(cut)/2 {
			cut = cut[:at]
		} else if at := strings.LastIndex(cut, " "); at > len(cut)/2 {
			cut = cut[:at]
		}
		parts = append(parts, strings.TrimSpace(cut))
		text = strings.TrimSpace(text[len(cut):])
	}
	return parts
}

func devWatchMrkdwn(text string) string {
	text = devWatchEscape(text)
	text = devWatchBold.ReplaceAllString(text, "*$1*")
	text = devWatchHeading.ReplaceAllString(text, "*$1*")
	text = devWatchBullet.ReplaceAllString(text, "$1• ")
	return devWatchLink.ReplaceAllString(text, "<$2|$1>")
}
