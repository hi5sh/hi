package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/slack-go/slack"
)

// What the server's messages in Slack look like: text, buttons, a request, a served model.

// slackText is formatted text that Slack shows verbatim: it never turns
// @names, #channels, or URLs into mentions or links.
func slackText(text string) *slack.TextBlockObject {
	return slack.NewTextBlockObject(slack.MarkdownType, text, false, true)
}

// slackEscape makes text from users and providers show as typed, so a
// reason can't mention @channel or fake a link.
func slackEscape(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
}

func slackPlain(text string) *slack.TextBlockObject {
	return slack.NewTextBlockObject(slack.PlainTextType, text, false, false)
}

func slackButton(actionID, value, label string, style slack.Style) *slack.ButtonBlockElement {
	button := slack.NewButtonBlockElement(actionID, value, slackPlain(label))
	if style != "" {
		button = button.WithStyle(style)
	}
	return button
}

func stopButton(name string) *slack.ButtonBlockElement {
	return slackButton("stop", name, "Stop", slack.StyleDanger).WithConfirm(slack.NewConfirmationBlockObject(
		slackPlain("Stop "+name+"?"), slackText("It is terminated along with everything on its disk."),
		slackPlain("Stop it"), slackPlain("Cancel")))
}

// hourlyRate reads "$0.49/h".
func hourlyRate(rate string) float64 {
	var hourly float64
	fmt.Sscanf(rate, "$%f/h", &hourly)
	return hourly
}

func formatDollars(amount float64) string {
	return fmt.Sprintf("$%.2f", amount)
}

// aboutDollars describes a cost estimate, such as "about $0.04".
func aboutDollars(amount float64) string {
	if amount < 0.005 {
		return "under $0.01"
	}
	return "about " + formatDollars(amount)
}

// renderSlackRequest draws a request's message as it stands now.
func renderSlackRequest(request serverRequest, lease *serverLease, group string, knownUser bool, now time.Time) (string, []slack.Block) {
	for _, field := range []*string{&request.Hostname, &request.Reason, &request.DenyReason, &request.Error,
		&request.Image, &request.Progress, &request.Approved, &request.Name, &request.Hardware, &request.Agent,
		&request.Budget, &request.Waits} {
		*field = slackEscape(*field)
	}
	who := fmt.Sprintf("*%s*", request.User)
	switch {
	case request.Owner != "":
		who = fmt.Sprintf("🤖 *%s* (%s, owner %s, %s)", request.User, group, request.Owner, request.Hostname)
	case group != "" && request.Agent != "":
		who = fmt.Sprintf("*%s* via %s (%s, %s)", request.User, request.Agent, group, request.Hostname)
	case group != "":
		who = fmt.Sprintf("*%s* (%s, %s)", request.User, group, request.Hostname)
	}
	if request.Kind == "enroll" {
		switch request.State {
		case "pending":
			text := fmt.Sprintf("🟡 *%s* wants to join from *%s*\nDevice key `%s`", request.User, request.Hostname, request.Device)
			var buttons []slack.BlockElement
			if request.Owner != "" && !knownUser {
				text = fmt.Sprintf("🟡 🤖 Agent *%s* (owner %s) wants to join from *%s*\nDevice key `%s`",
					request.User, request.Owner, request.Hostname, request.Device)
				buttons = append(buttons, slackButton("enroll", request.ID+"|agents", "Approve as agent", slack.StylePrimary))
				buttons = append(buttons, slackButton("deny", request.ID, "Deny…", slack.StyleDanger))
				return text, []slack.Block{slack.NewSectionBlock(slackText(text), nil, nil), slack.NewActionBlock("act-"+request.ID, buttons...)}
			}
			if knownUser {
				text = fmt.Sprintf("🟡 *%s* (%s) wants to add a device: *%s*\nDevice key `%s`", request.User, group, request.Hostname, request.Device)
				buttons = append(buttons, slackButton("enroll", request.ID+"|", "Approve", slack.StylePrimary))
			} else {
				buttons = append(buttons,
					slackButton("enroll", request.ID+"|staff", "Approve as staff", slack.StylePrimary),
					slackButton("enroll", request.ID+"|students", "Approve as student", ""))
			}
			buttons = append(buttons, slackButton("deny", request.ID, "Deny…", slack.StyleDanger))
			return text, []slack.Block{slack.NewSectionBlock(slackText(text), nil, nil), slack.NewActionBlock("act-"+request.ID, buttons...)}
		case "approved":
			text := fmt.Sprintf("🟢 *%s* joined as %s from %s · approved by %s", request.User, request.Group, request.Hostname, request.DecidedBy)
			return text, []slack.Block{slack.NewSectionBlock(slackText(text), nil, nil)}
		case "denied":
			text := fmt.Sprintf("🔴 *%s* from %s was not let in · denied by %s", request.User, request.Hostname, request.DecidedBy)
			if request.DenyReason != "" {
				text += ": " + request.DenyReason
			}
			return text, []slack.Block{slack.NewSectionBlock(slackText(text), nil, nil)}
		default:
			text := fmt.Sprintf("⌛ *%s* from %s · %s with no decision", request.User, request.Hostname, request.State)
			return text, []slack.Block{slack.NewSectionBlock(slackText(text), nil, nil)}
		}
	}

	if request.Kind == "extend" {
		return renderSlackExtend(request, who)
	}
	if request.Kind == "serve" {
		return renderSlackServe(request, who)
	}
	maximum := time.Duration(request.MaxSeconds) * time.Second
	cost := hourlyRate(request.Rate) * maximum.Hours()
	summary := fmt.Sprintf("*%s · %s* · %s · max %s → at most %s", request.Provider, request.Hardware, request.Rate,
		formatDuration(maximum), formatDollars(cost))
	if request.Image != "" {
		summary += " · image `" + request.Image + "`"
	}
	reason := "> " + strings.ReplaceAll(request.Reason, "\n", "\n> ")
	var status string
	var actions []slack.BlockElement
	switch request.State {
	case "pending":
		status = fmt.Sprintf("🟡 %s requests compute · `%s`", who, request.Name)
		actions = []slack.BlockElement{
			slackButton("approve", request.ID, "Approve", slack.StylePrimary),
			slackButton("deny", request.ID, "Deny…", slack.StyleDanger),
		}
	case "starting":
		status = fmt.Sprintf("🔵 %s · `%s` · approved by %s · starting on %s", who, request.Name, request.DecidedBy,
			request.Provider)
		note := "_Starting usually takes 1–3 minutes. The circle turns 🟢 when it's ready._"
		if request.Progress != "" {
			note += " Latest: " + request.Progress
		}
		status += "\n" + note
	case "running":
		status = fmt.Sprintf("🟢 %s · `%s` · approved by %s · running", who, request.Name, request.DecidedBy)
		if lease != nil {
			// Times, not durations: the message is only redrawn when something happens.
			status += fmt.Sprintf(" since %s, stops at %s", lease.Started.Local().Format("15:04"), lease.Deadline.Local().Format("15:04"))
			actions = []slack.BlockElement{stopButton(request.Name)}
		}
	case "stopped":
		ran := request.Ended.Sub(request.Started)
		status = fmt.Sprintf("⚪ %s · `%s` · approved by %s · stopped by %s · ran %s, %s", who, request.Name,
			request.DecidedBy, describeStopper(request.StoppedBy), formatDuration(ran),
			aboutDollars(hourlyRate(request.Rate)*ran.Hours()))
	case "denied":
		status = fmt.Sprintf("🔴 %s · `%s` · denied by %s", who, request.Name, request.DecidedBy)
		if request.DenyReason != "" {
			status += ": " + request.DenyReason
		}
	case "failed":
		status = fmt.Sprintf("❌ %s · `%s` · approved by %s · could not start: %s", who, request.Name, request.DecidedBy,
			strings.ReplaceAll(request.Error, "\n", " "))
	case "expired":
		status = fmt.Sprintf("⌛ %s · `%s` · expired with no decision", who, request.Name)
	default:
		status = fmt.Sprintf("%s · `%s` · %s", who, request.Name, request.State)
	}
	if request.Approved != "" {
		summary += fmt.Sprintf(" (approved %s, which was sold out)", request.Approved)
	}
	text := status + "\n" + summary + "\n" + reason
	if isCommunityHardware(request.Hardware) {
		text += "\n⚠️ *Community Cloud*: a third-party host. No API tokens, passwords, or sensitive data on it."
	}
	if request.Budget != "" && (request.State == "pending" || request.OverBudget) {
		mark := "💸"
		if request.OverBudget {
			mark = "⚠️"
		}
		text += "\n" + mark + " " + request.Budget
	}
	if request.Waits != "" && request.State == "pending" {
		text += "\n🧑‍⚖️ Waits for a person: " + request.Waits + ". To approve the like by itself: the admin page, Server, Budgets and approval."
	}
	blocks := []slack.Block{slack.NewSectionBlock(slackText(text), nil, nil)}
	if len(actions) > 0 {
		blocks = append(blocks, slack.NewActionBlock("act-"+request.ID, actions...))
	}
	return status, blocks
}

// renderSlackServe draws a request to name a model on a team's machine to
// the org.
func renderSlackServe(request serverRequest, who string) (string, []slack.Block) {
	what := fmt.Sprintf("`%s` · %s on %s, at %s · no cost", orgModelID(request.Name), slackEscape(request.Model),
		request.Hostname, slackEscape(request.Endpoint))
	var status string
	var actions []slack.BlockElement
	switch request.State {
	case "pending":
		status = fmt.Sprintf("🟡 %s wants to serve a model to hi server ai: %s", who, what)
		actions = []slack.BlockElement{
			slackButton("approve", request.ID, "Approve", slack.StylePrimary),
			slackButton("deny", request.ID, "Deny…", slack.StyleDanger),
		}
	case "approved":
		status = fmt.Sprintf("🟢 %s serves %s · approved by %s", who, what, request.DecidedBy)
	case "denied":
		status = fmt.Sprintf("🔴 %s · %s · denied by %s", who, what, request.DecidedBy)
		if request.DenyReason != "" {
			status += ": " + request.DenyReason
		}
	case "withdrawn":
		status = fmt.Sprintf("⚪ %s · %s · withdrawn", who, what)
	case "failed":
		status = fmt.Sprintf("❌ %s · %s · %s", who, what, request.Error)
	default:
		status = fmt.Sprintf("⌛ %s · %s · %s with no decision", who, what, request.State)
	}
	text := status + "\n> " + strings.ReplaceAll(request.Reason, "\n", "\n> ") +
		"\n_Devices would reach it through this server, signed; the machine's owner can stop it at any time._"
	blocks := []slack.Block{slack.NewSectionBlock(slackText(text), nil, nil)}
	if len(actions) > 0 {
		blocks = append(blocks, slack.NewActionBlock("act-"+request.ID, actions...))
	}
	return status, blocks
}

// renderSlackExtend draws a request for more time on a running instance.
func renderSlackExtend(request serverRequest, who string) (string, []slack.Block) {
	extra := time.Duration(request.MaxSeconds) * time.Second
	what := fmt.Sprintf("`%s` %s longer · %s/%s · %s → at most %s more", request.Name, formatDuration(extra),
		request.Provider, request.Hardware, request.Rate, formatDollars(hourlyRate(request.Rate)*extra.Hours()))
	var status string
	var actions []slack.BlockElement
	switch request.State {
	case "pending":
		status = fmt.Sprintf("🟡 %s asks for more time: %s", who, what)
		actions = []slack.BlockElement{
			slackButton("approve", request.ID, "Approve", slack.StylePrimary),
			slackButton("deny", request.ID, "Deny…", slack.StyleDanger),
		}
	case "approved":
		status = fmt.Sprintf("🟢 %s · %s · approved by %s", who, what, request.DecidedBy)
	case "denied":
		status = fmt.Sprintf("🔴 %s · %s · denied by %s", who, what, request.DecidedBy)
		if request.DenyReason != "" {
			status += ": " + request.DenyReason
		}
	case "failed":
		status = fmt.Sprintf("❌ %s · %s · %s", who, what, request.Error)
	default:
		status = fmt.Sprintf("⌛ %s · %s · %s with no decision", who, what, request.State)
	}
	text := status + "\n> " + strings.ReplaceAll(request.Reason, "\n", "\n> ")
	if request.Budget != "" && (request.State == "pending" || request.OverBudget) {
		text += "\n💸 " + request.Budget
	}
	blocks := []slack.Block{slack.NewSectionBlock(slackText(text), nil, nil)}
	if len(actions) > 0 {
		blocks = append(blocks, slack.NewActionBlock("act-"+request.ID, actions...))
	}
	return status, blocks
}

// slackName turns "@alice" or Slack's "<@U123|alice>" into "alice".
func slackName(field string) string {
	if strings.HasPrefix(field, "<@") && strings.HasSuffix(field, ">") {
		if _, name, found := strings.Cut(strings.TrimSuffix(field, ">"), "|"); found {
			return name
		}
	}
	return strings.TrimPrefix(field, "@")
}

func waitingText(pending int) string {
	switch pending {
	case 0:
		return "Nothing is waiting for a decision."
	case 1:
		return "1 request is waiting for a decision."
	}
	return fmt.Sprintf("%d requests are waiting for a decision.", pending)
}

func stopUserResponse(user string, leases []serverLease, respond func(string, ...slack.Block) map[string]any) map[string]any {
	count := 0
	for _, lease := range leases {
		if lease.User == user {
			count++
		}
	}
	if count == 0 {
		return respond(user + " has nothing running.")
	}
	noun := "instance"
	if count > 1 {
		noun = "instances"
	}
	text := fmt.Sprintf("Stop %s's %d %s?", user, count, noun)
	return respond(text, slack.NewSectionBlock(slackText(text), nil, nil),
		slack.NewActionBlock("stop-user", slackButton("stop_user", user, "Stop them", slack.StyleDanger)))
}

func describeStopper(stoppedBy string) string {
	switch stoppedBy {
	case "limit":
		return "its time limit"
	case "gone":
		return "the provider (it disappeared)"
	case "":
		return "someone"
	}
	return stoppedBy
}
