package cli

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/slack-go/slack"
)

// What the server does when a person clicks a button or sends a form in Slack.

// handleInteraction acts on a button click or a submitted form. It runs
// after the Socket Mode request is acknowledged.
func (b *slackBridge) handleInteraction(callback slack.InteractionCallback) {
	s := b.server
	// A click on one of the Home tab's links: Slack opened the page.
	if callback.Type == slack.InteractionTypeBlockActions && len(callback.ActionCallback.BlockActions) > 0 &&
		strings.HasPrefix(callback.ActionCallback.BlockActions[0].ActionID, homeLinkAction) {
		return
	}
	// Create app, for the admin page's admins too (slack_app_create.go).
	if callback.Type == slack.InteractionTypeBlockActions && len(callback.ActionCallback.BlockActions) > 0 &&
		callback.ActionCallback.BlockActions[0].ActionID == appCreateAction {
		b.appCreateOpen(callback)
		return
	}
	// An app of the chat that is to be a hi app (chat_apps_promote.go).
	if callback.Type == slack.InteractionTypeBlockActions && len(callback.ActionCallback.BlockActions) > 0 &&
		slices.Contains([]string{chatPromoteYes, chatPromoteNo}, callback.ActionCallback.BlockActions[0].ActionID) {
		b.chatPromoteAnswer(callback)
		return
	}
	// The dev window, for the app's owners and developers
	// (slack_devwatch.go).
	if callback.View.CallbackID == devWatchCallback {
		switch callback.Type {
		case slack.InteractionTypeViewClosed:
			devWatching.drop(callback.View.ID)
		case slack.InteractionTypeBlockActions:
			b.devWatchAction(callback)
		}
		return
	}
	actor, ok := b.approver(callback.User.ID)
	reply := func(text string) {
		channel := callback.Channel.ID
		if channel == "" {
			channel = b.channel()
		}
		if _, err := b.api.PostEphemeral(channel, callback.User.ID, slack.MsgOptionText(text, false)); err != nil {
			fmt.Fprintf(s.log, "slack: %v\n", err)
		}
	}
	if !ok {
		// A linked user may stop their own machines, from the Home tab or a
		// direct message; nothing else.
		if linked, isLinked := b.linkedUser(callback.User.ID); isLinked && callback.Type == slack.InteractionTypeBlockActions &&
			len(callback.ActionCallback.BlockActions) > 0 && callback.ActionCallback.BlockActions[0].ActionID == "stop" {
			name := callback.ActionCallback.BlockActions[0].Value
			if lease, owns := s.ownLease(name, linked); owns {
				if err := s.stopLease(lease, linked); err != nil {
					reply(err.Error())
				}
				b.enqueue(func() { b.publishHome(callback.User.ID) })
				return
			}
		}
		s.audit("slack:"+callback.User.ID, "refused action", string(callback.Type), "not an approver")
		reply("Only approvers can do that. An admin adds approvers with `hi server approvers add`.")
		return
	}

	switch callback.Type {
	case slack.InteractionTypeViewSubmission:
		if callback.View.CallbackID != "deny" {
			return
		}
		reason := ""
		if block, ok := callback.View.State.Values["reason"]; ok {
			reason = strings.TrimSpace(block["reason"].Value)
		}
		if _, err := s.decide(callback.View.PrivateMetadata, actor, false, "", reason); err != nil {
			reply(err.Error())
		}
		return
	case slack.InteractionTypeBlockActions:
	default:
		return
	}
	if len(callback.ActionCallback.BlockActions) == 0 {
		return
	}
	action := callback.ActionCallback.BlockActions[0]
	var err error
	switch action.ActionID {
	case "approve":
		_, err = s.decide(action.Value, actor, true, "", "")
	case "enroll":
		id, group, _ := strings.Cut(action.Value, "|")
		_, err = s.decide(id, actor, true, group, "")
	case "deny":
		err = b.openDenyForm(callback.TriggerID, action.Value)
	case "stop":
		err = s.stopByName(action.Value, actor)
	case "stop_user":
		err = s.stopMatching(actor, func(lease serverLease) bool { return lease.User == action.Value })
	case "stop_all":
		err = s.stopMatching(actor, func(serverLease) bool { return true })
	}
	if err != nil {
		reply(err.Error())
		return
	}
	// A private /hi answer keeps no stale buttons: say what was done instead.
	if callback.Container.IsEphemeral && callback.ResponseURL != "" && strings.HasPrefix(action.ActionID, "stop") {
		done := map[string]string{
			"stop":      "Stopped `" + action.Value + "`.",
			"stop_user": "Stopped everything " + action.Value + " was running.",
			"stop_all":  "Stopped everything.",
		}[action.ActionID]
		if err := slackReplace(callback.ResponseURL, done); err != nil {
			fmt.Fprintf(s.log, "slack: %v\n", err)
		}
	}
}

func (b *slackBridge) openDenyForm(triggerID, id string) error {
	input := slack.NewPlainTextInputBlockElement(slackPlain("For example: use a 4090 instead"), "reason").WithMultiline(true)
	view := slack.ModalViewRequest{
		Type:            slack.VTModal,
		CallbackID:      "deny",
		PrivateMetadata: id,
		Title:           slackPlain("Deny " + id),
		Submit:          slackPlain("Deny"),
		Close:           slackPlain("Cancel"),
		Blocks: slack.Blocks{BlockSet: []slack.Block{
			slack.NewInputBlock("reason", slackPlain("Why? The requester sees this."), nil, input),
		}},
	}
	_, err := b.api.OpenView(triggerID, view)
	return err
}

func (s *orgServer) stopByName(name, actor string) error {
	s.mu.Lock()
	lease, ok := s.state.Leases[name]
	var copy serverLease
	if ok {
		copy = *lease
	}
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("%s is not running", name)
	}
	return s.stopLease(copy, actor)
}

func (s *orgServer) stopMatching(actor string, match func(serverLease) bool) error {
	s.mu.Lock()
	var chosen []serverLease
	for _, lease := range s.state.Leases {
		if match(*lease) {
			chosen = append(chosen, *lease)
		}
	}
	s.mu.Unlock()
	var failed []string
	for _, lease := range chosen {
		if err := s.stopLease(lease, actor); err != nil {
			failed = append(failed, err.Error())
		}
	}
	if len(failed) > 0 {
		return errors.New(strings.Join(failed, "; "))
	}
	return nil
}

// slashResponse answers /hi privately. Anything that stops instances is a
// button, so it is confirmed and checked again when clicked.
func (b *slackBridge) slashResponse(command slack.SlashCommand) map[string]any {
	s := b.server
	respond := func(text string, blocks ...slack.Block) map[string]any {
		response := map[string]any{"response_type": "ephemeral", "text": text}
		if len(blocks) > 0 {
			response["blocks"] = blocks
		}
		return response
	}
	if fields := strings.Fields(command.Text); len(fields) == 2 && fields[0] == "link" {
		return respond(b.startLink(command.UserID, strings.ToLower(slackName(fields[1]))))
	}
	if strings.TrimSpace(command.Text) == "unlink" {
		return respond(b.unlink(command.UserID))
	}
	// /hi app …: the admin page's admins too, who may not be approvers
	// (hi_app_from_slack.md).
	if fields := strings.Fields(command.Text); len(fields) > 0 && strings.ToLower(fields[0]) == "app" {
		return b.appCommand(command, fields[1:])
	}
	// /hi dev here: the dev window, for the app's owners and developers.
	if app, ok := devHereApp(command); ok {
		return b.devHere(command, app)
	}
	if _, ok := b.approver(command.UserID); !ok {
		s.audit("slack:"+command.UserID, "refused command", "/hi "+command.Text, "not an approver")
		return respond("Only approvers can use /hi. An admin adds approvers with `hi server approvers add`.")
	}
	fields := strings.Fields(command.Text)
	for i, field := range fields {
		fields[i] = slackName(field)
	}
	s.mu.Lock()
	leases := make([]serverLease, 0, len(s.state.Leases))
	for _, lease := range s.state.Leases {
		leases = append(leases, *lease)
	}
	pending := 0
	var starting []serverRequest
	for _, request := range s.state.Requests {
		switch request.State {
		case "pending":
			pending++
		case "starting":
			starting = append(starting, *request)
		}
	}
	s.mu.Unlock()
	sort.Slice(starting, func(i, j int) bool { return starting[i].Name < starting[j].Name })
	startingText := ""
	for _, request := range starting {
		startingText += fmt.Sprintf("\n`%s` · *%s* · %s/%s · starting", slackEscape(request.Name), request.User,
			request.Provider, slackEscape(request.Hardware))
	}
	sort.Slice(leases, func(i, j int) bool { return leases[i].Name < leases[j].Name })
	now := computeNow()

	switch {
	case len(fields) == 0 || fields[0] == "status":
		if len(leases) == 0 {
			text := "Nothing is running. " + waitingText(pending)
			if len(starting) > 0 {
				text = fmt.Sprintf("%d starting. %s%s", len(starting), waitingText(pending), startingText)
			}
			return respond(text, slack.NewSectionBlock(slackText(text), nil, nil))
		}
		var rate float64
		blocks := []slack.Block{}
		for _, lease := range leases {
			rate += hourlyRate(lease.Rate)
			line := fmt.Sprintf("`%s` · *%s* · %s/%s · %s · up %s, stops %s", lease.Name, lease.User, lease.Provider,
				lease.Hardware, lease.Rate, formatDuration(now.Sub(lease.Started)), lease.Deadline.Local().Format("15:04"))
			blocks = append(blocks, slack.NewSectionBlock(slackText(line), nil, slack.NewAccessory(stopButton(lease.Name))))
		}
		header := fmt.Sprintf("%d running, %s/h now. %s%s", len(leases), formatDollars(rate), waitingText(pending), startingText)
		return respond(header, append([]slack.Block{slack.NewSectionBlock(slackText(header), nil, nil)}, blocks...)...)
	case fields[0] == "stop" && len(fields) == 2 && fields[1] == "all":
		if len(leases) == 0 {
			return respond("Nothing is running.")
		}
		text := fmt.Sprintf("Stop all %d running instances?", len(leases))
		return respond(text, slack.NewSectionBlock(slackText(text), nil, nil),
			slack.NewActionBlock("stop-all", slackButton("stop_all", "all", "Stop all", slack.StyleDanger)))
	case fields[0] == "stop" && len(fields) == 3 && fields[1] == "user":
		return stopUserResponse(fields[2], leases, respond)
	case fields[0] == "stop" && len(fields) == 2:
		for _, lease := range leases {
			if lease.Name == fields[1] {
				text := fmt.Sprintf("`%s` · *%s* · %s/%s · up %s", lease.Name, lease.User, lease.Provider, lease.Hardware,
					formatDuration(now.Sub(lease.Started)))
				return respond(text, slack.NewSectionBlock(slackText(text), nil, slack.NewAccessory(stopButton(lease.Name))))
			}
		}
		// Not an instance: `/hi stop alice` means alice's instances.
		for _, lease := range leases {
			if lease.User == fields[1] {
				return stopUserResponse(fields[1], leases, respond)
			}
		}
		for _, request := range starting {
			if request.Name == fields[1] || request.User == fields[1] {
				return respond(fmt.Sprintf("`%s` is still starting. Stop it once it runs: its message in the channel "+
					"gets a Stop button, or try `/hi stop %s` again in a minute.", slackEscape(request.Name), slackEscape(fields[1])))
			}
		}
		return respond(fmt.Sprintf("Nothing called %s is running, and no user by that name has anything running. "+
			"See `/hi status`.", slackEscape(fields[1])))
	case fields[0] == "spend" && len(fields) <= 1:
		text := s.spendSummary(monthStart(now), now)
		return respond(text, slack.NewSectionBlock(slackText(slackEscape(text)), nil, nil))
	case fields[0] == "users" && len(fields) == 1:
		text := s.usersSummary(now)
		return respond(text, slackLineSections(strings.Split(slackEscape(text), "\n"), 40)...)
	case fields[0] == "audit" && len(fields) <= 2:
		who := ""
		if len(fields) == 2 {
			who = fields[1]
		}
		text := s.recentAudit(who, 15)
		return respond(text, slackLineSections(strings.Split(slackEscape(text), "\n"), 40)...)
	case fields[0] == "budget" && (len(fields) == 3 || (len(fields) == 4 && fields[2] == "total")):
		actor, _ := b.approver(command.UserID)
		text, err := s.setBudget(fields[1], fields[len(fields)-1], len(fields) == 4, actor)
		if err != nil {
			return respond(err.Error())
		}
		s.notifyChannel(text)
		return respond(text)
	}
	return respond("Usage: `/hi status`, `/hi stop <name | @user | all>`, `/hi spend`, `/hi users`, " +
		"`/hi audit [user]`, `/hi budget <group> <usd>` (each user), `/hi budget <group> total <usd>`, `/hi app create`, `/hi dev here` (in an app's channel)")
}
