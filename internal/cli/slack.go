package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"
	"github.com/slack-go/slack/socketmode"
)

// The Slack bridge posts every request to a private channel, updates the
// message as it moves on, and takes approvals, denials, and stops from
// buttons and /hi. It connects over Socket Mode, an outbound WebSocket, so
// the server needs no public address. Every click is checked against the
// approvers list when it happens.

const slackManifest = `{
  "display_information": { "name": "hi", "description": "hi5 agent" },
  "features": {
    "app_home": { "home_tab_enabled": true, "messages_tab_enabled": true, "messages_tab_read_only_enabled": true },
    "bot_user": { "display_name": "hi", "always_online": true },
    "slash_commands": [
      { "command": "/hi", "description": "GPU compute and apps: status, stop, spend, budgets, apps", "usage_hint": "status | stop <name|@user|all> | spend | users | audit | budget <group> <usd> | link <user>", "should_escape": false }
    ]
  },
  "oauth_config": { "scopes": { "bot": ["app_mentions:read", "channels:history", "channels:manage", "channels:read", "chat:write", "commands", "files:read", "files:write", "groups:history", "groups:read", "groups:write", "im:write", "reactions:read", "reactions:write", "users:read", "users:read.email", "usergroups:read"] } },
  "settings": { "event_subscriptions": { "bot_events": ["app_home_opened", "app_mention", "message.channels", "message.groups", "reaction_added", "reaction_removed"] }, "interactivity": { "is_enabled": true }, "socket_mode_enabled": true, "org_deploy_enabled": false, "token_rotation_enabled": false }
}`

// slackServerScopes are the server's Slack app's, as its manifest asks
// for them. Since hi_slack_one_app.md the server's app is every app's bot
// too: it reads its apps' channels (history, files, reactions), and makes
// an app's two channels (channels:manage, groups:write). People never
// write to it in a DM, so it has no im:history or im:read, and the
// Messages tab is read-only; im:write is for hi's DMs to people.
var slackServerScopes = []string{"app_mentions:read", "channels:history", "channels:manage", "channels:read", "chat:write", "commands", "files:read", "files:write", "groups:history", "groups:read", "groups:write", "im:write", "reactions:read", "reactions:write", "users:read", "users:read.email", "usergroups:read"}

// slackReplace replaces a private message a button was clicked in; tests
// replace it.
var slackReplace = func(responseURL, text string) error {
	return slack.PostWebhook(responseURL, &slack.WebhookMessage{Text: text, ReplaceOriginal: true})
}

// slackWarnAt is the share of an instance's lifetime after which its thread
// gets a warning.
const slackWarnAt = 0.8

type slackConfig struct {
	BotToken string `json:"bot_token"`
	AppToken string `json:"app_token"`
	// Channel is the server's ops channel, the one place for admins and
	// operations (hi_slack_one_ops_channel.md): the server's approvals and
	// warnings, and the ops lines of every app on the server's Slack app.
	Channel string `json:"channel"`
	// OpsChannel was the ops feed, a second channel; loadSlackConfig makes
	// it the one channel and clears it.
	OpsChannel string `json:"ops_channel,omitempty"`
	// Approvers maps Slack member IDs to hi user names, so nobody can
	// approve their own request from Slack either.
	Approvers map[string]string `json:"approvers"`
	// Links maps Slack members to hi users who linked their account from
	// their own device, for the Home tab and direct messages.
	Links map[string]string `json:"links,omitempty"`
	// Off keeps the tokens but holds no connection: hi server slack off,
	// for a server that shared its Slack app with another (noteConnections).
	Off bool `json:"off,omitempty"`

	// read is the slack.json this was read as; see saveSlackConfig.
	read *jsonRead
}

func slackConfigPath(dir string) string { return filepath.Join(dir, "slack.json") }

func loadSlackConfig(dir string) (*slackConfig, error) {
	data, err := readSecretFile(serverSlackSecret(dir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var config slackConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("read %s: %w", slackConfigPath(dir), err)
	}
	if config.Approvers == nil {
		config.Approvers = map[string]string{}
	}
	if config.OpsChannel != "" {
		// The ops feed and the approvals channel were two channels; the
		// feed, where the apps post, is the one now.
		config.Channel, config.OpsChannel = config.OpsChannel, ""
	}
	if plain, err := json.Marshal(config); err == nil {
		config.read = &jsonRead{data: plain}
	}
	return &config, nil
}

// slackConfigMu is for the writers of slack.json in this process; a lock
// on a file beside it is for the hi server slack commands.
var slackConfigMu sync.Mutex

// As saveTeam does for app.json, a save keeps what another writer
// changed since this config was read: someone linking their account
// while an admin changes the approvers, or hi server slack off while the
// server saves. Each wrote the whole file, and one change was lost.
func saveSlackConfig(dir string, config slackConfig) error {
	if config.read != nil {
		slackConfigMu.Lock()
		defer slackConfigMu.Unlock()
		if unlock, err := appFlock(slackConfigPath(dir) + ".lock"); err == nil {
			defer unlock()
		}
		if current, err := loadSlackConfig(dir); err == nil && current != nil && current.read != nil && !bytes.Equal(current.read.data, config.read.data) {
			if now, err := json.Marshal(config); err == nil {
				var merged slackConfig
				if json.Unmarshal(jsonMergeChanges(config.read.data, current.read.data, now, 2), &merged) == nil {
					merged.read = config.read
					config = merged
				}
			}
		}
	}
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	if err := writeSecretFile(serverSlackSecret(dir), append(data, '\n'), 0o600); err != nil {
		return err
	}
	if config.read != nil {
		config.read.data, _ = json.Marshal(config)
	}
	return nil
}

// slackAPI is the part of Slack the bridge uses; tests replace it.
type slackAPI interface {
	PostMessage(channelID string, options ...slack.MsgOption) (string, string, error)
	UpdateMessage(channelID, timestamp string, options ...slack.MsgOption) (string, string, string, error)
	PostEphemeral(channelID, userID string, options ...slack.MsgOption) (string, error)
	OpenView(triggerID string, view slack.ModalViewRequest) (*slack.ViewResponse, error)
	UpdateView(view slack.ModalViewRequest, externalID, hash, viewID string) (*slack.ViewResponse, error)
	// PublishViewContext, not PublishView: slack-go's PublishView sends
	// "hash": "" when given none, and Slack then refuses to replace a Home
	// tab drawn before (hash_conflict).
	PublishViewContext(ctx context.Context, request slack.PublishViewContextRequest) (*slack.ViewResponse, error)
}

type slackBridge struct {
	server *orgServer
	api    slackAPI
	client *slack.Client

	mu     sync.Mutex
	config slackConfig
	links  slackLinks

	queue chan func()
	// router hands the apps on the server's bot their events
	// (slack_router.go).
	router *slackRouter
	// ingest records the channels apps record without taking part
	// (slack_ingest.go).
	ingest *slackIngest
	// sharedWarned is when the ops channel last heard that another
	// program holds the same Slack app (noteConnections).
	sharedWarned time.Time
}

func newSlackBridge(server *orgServer, config slackConfig, api slackAPI) *slackBridge {
	bridge := &slackBridge{server: server, api: api, config: config, queue: make(chan func(), 256)}
	go func() {
		for job := range bridge.queue {
			job()
		}
	}()
	return bridge
}

// enqueue runs Slack calls one at a time, in order, off the request path.
func (b *slackBridge) enqueue(job func()) {
	select {
	case b.queue <- job:
	default:
		fmt.Fprintln(b.server.log, "slack: too many updates queued; dropping one")
	}
}

func (b *slackBridge) approver(slackUser string) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	name, ok := b.config.Approvers[slackUser]
	return name, ok
}

func (b *slackBridge) channel() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.config.Channel
}

// opsFeed is the server's ops channel, which every app on the server's
// Slack app posts its ops lines in (app_ops_feed.go).
func (b *slackBridge) opsFeed() string {
	return b.channel()
}

// ---------------------------------------------------------------------------
// notifications from the server

// notifyRequest posts or updates the request's message.
func (s *orgServer) notifyRequest(id string) {
	if s.slack == nil {
		return
	}
	s.slack.enqueue(func() { s.slack.syncRequest(id) })
}

// notifyThread adds a line to the request's thread.
func (s *orgServer) notifyThread(id, text string) {
	if s.slack == nil {
		return
	}
	s.mu.Lock()
	var requester, name string
	if request, ok := s.state.Requests[id]; ok {
		requester, name = request.User, request.Name
	}
	s.mu.Unlock()
	if requester != "" {
		s.notifyUser(requester, fmt.Sprintf("`%s`: %s", name, text))
	}
	s.slack.enqueue(func() {
		s.mu.Lock()
		request, ok := s.state.Requests[id]
		ts := ""
		if ok {
			ts = request.SlackTS
		}
		s.mu.Unlock()
		if ts == "" {
			return
		}
		if _, _, err := s.slack.api.PostMessage(s.slack.channel(), slack.MsgOptionText(slackEscape(text), false),
			slack.MsgOptionTS(ts)); err != nil {
			fmt.Fprintf(s.log, "slack: %v\n", err)
		}
	})
}

// notifyChannel posts a message of its own.
func (s *orgServer) notifyChannel(text string) {
	if s.slack == nil {
		return
	}
	s.slack.enqueue(func() {
		if _, _, err := s.slack.api.PostMessage(s.slack.channel(), slack.MsgOptionText(slackEscape(text), false)); err != nil {
			fmt.Fprintf(s.log, "slack: %v\n", err)
		}
	})
}

func (b *slackBridge) syncRequest(id string) {
	s := b.server
	s.mu.Lock()
	request, ok := s.state.Requests[id]
	if !ok {
		s.mu.Unlock()
		return
	}
	copy := *request
	var lease *serverLease
	if found, ok := s.state.Leases[copy.Name]; ok && found.Request == copy.ID {
		leaseCopy := *found
		lease = &leaseCopy
	}
	user, known := s.state.Users[copy.User]
	group := ""
	if known {
		group = user.Group
		if user.Kind == "agent" {
			copy.Owner = user.Owner
		}
	}
	s.mu.Unlock()

	text, blocks := renderSlackRequest(copy, lease, group, known, computeNow())
	options := []slack.MsgOption{slack.MsgOptionText(text, false), slack.MsgOptionBlocks(blocks...)}
	if copy.SlackTS != "" {
		if _, _, _, err := b.api.UpdateMessage(b.channel(), copy.SlackTS, options...); err != nil {
			fmt.Fprintf(s.log, "slack: update %s: %v\n", id, err)
		}
		return
	}
	// Post only what still needs attention; old requests stay quiet.
	switch copy.State {
	case "pending", "starting", "running":
	default:
		return
	}
	_, ts, err := b.api.PostMessage(b.channel(), options...)
	if err != nil {
		fmt.Fprintf(s.log, "slack: post %s: %v\n", id, err)
		return
	}
	s.mu.Lock()
	if request, ok := s.state.Requests[id]; ok {
		request.SlackTS = ts
		s.saveLocked()
	}
	s.mu.Unlock()
}

// ---------------------------------------------------------------------------
// rendering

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

// ---------------------------------------------------------------------------
// interactions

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

// ---------------------------------------------------------------------------
// connection

// run keeps the Socket Mode connection up until the context ends.
func (b *slackBridge) run(ctx context.Context) {
	for ctx.Err() == nil {
		client := socketmode.New(b.client)
		// Each connection's events end with it: the SDK never closes
		// Events, so a reader ranging over it would stay for good, one more
		// on every reconnect.
		round, cancel := context.WithCancel(ctx)
		go func() {
			for {
				var event socketmode.Event
				select {
				case <-round.Done():
					return
				case event = <-client.Events:
				}
				b.dispatch(event, client.Ack)
			}
		}()
		err := client.RunContext(round)
		cancel()
		// RunContext always ends with an error: the connection's, or the
		// context's when the server stops.
		if ctx.Err() == nil {
			fmt.Fprintf(b.server.log, "slack: %v; reconnecting in 10s\n", err)
			select {
			case <-ctx.Done():
			case <-time.After(10 * time.Second):
			}
		}
	}
}

// slackSharedWarnEvery is how often the ops channel hears that another
// program holds the server's Slack app.
const slackSharedWarnEvery = 24 * time.Hour

// noteConnections reads Slack's hello: how many programs hold a Socket
// Mode connection for this Slack app, this one too. Slack gives each event
// to one of them only, so with two hi servers on one Slack app each gets
// about half: a reply in a thread without @hi is one event and may go to
// the other server, which drops it (an @-mention is two events, so it
// mostly gets through).
func (b *slackBridge) noteConnections(n int, now time.Time) {
	if n <= 1 {
		return
	}
	fmt.Fprintf(b.server.log, "slack: Slack says %d programs are connected with this server's Slack app; each gets only some of the events\n", n)
	b.mu.Lock()
	if !b.sharedWarned.IsZero() && now.Sub(b.sharedWarned) < slackSharedWarnEvery {
		b.mu.Unlock()
		return
	}
	b.sharedWarned = now
	b.mu.Unlock()
	b.server.notifyChannel(fmt.Sprintf("Warning: %d programs are connected with this server's Slack app (@%s). "+
		"Slack gives each message to one of them only. So the apps on this server miss some messages, most often replies in a thread without @%s. "+
		"Each hi server must have its own Slack app: make one from `hi server slack manifest`, then run `hi server slack setup` on the other server.",
		n, appServerBotHandle, appServerBotHandle))
}

// dispatch handles one Socket Mode event: an app's goes to its lead
// (slack_router.go), the rest to the server's own handlers.
func (b *slackBridge) dispatch(event socketmode.Event, ack func(socketmode.Request, ...interface{})) {
	switch event.Type {
	case socketmode.EventTypeConnected:
		fmt.Fprintln(b.server.log, "slack: connected")
		// Events may have been lost while it wasn't.
		if b.ingest != nil {
			b.ingest.catchUpNow()
		}
		return
	case socketmode.EventTypeConnectionError:
		fmt.Fprintf(b.server.log, "slack: connection error: %v\n", event.Data)
		return
	case socketmode.EventTypeHello:
		if event.Request != nil {
			b.noteConnections(event.Request.NumConnections, time.Now())
		}
		return
	}
	if event.Request != nil && b.router != nil {
		if app, frame := b.router.route(*event.Request); app != "" {
			request := *event.Request
			b.router.forward(app, request, frame, ack)
			return
		}
		// An ingestion channel's events are recorded, never answered.
		if b.ingest != nil && b.ingest.take(*event.Request) {
			ack(*event.Request)
			return
		}
		// A message to @hi in the ops feed that no app took is told how.
		request := *event.Request
		go b.router.feedHelp(request)
	}
	switch event.Type {
	case socketmode.EventTypeInteractive:
		callback, ok := event.Data.(slack.InteractionCallback)
		// The Create app form is checked while Slack waits: its errors go
		// back with the ack, and the form stays open.
		if ok && callback.Type == slack.InteractionTypeViewSubmission && callback.View.CallbackID == appCreateCallback {
			if event.Request != nil {
				if response := b.appCreateSubmit(callback); response != nil {
					ack(*event.Request, response)
				} else {
					ack(*event.Request)
				}
			}
			return
		}
		// Send in the dev window keeps it open.
		if ok && callback.Type == slack.InteractionTypeViewSubmission && callback.View.CallbackID == devWatchCallback {
			if event.Request != nil {
				if response := b.devWatchSubmit(callback); response != nil {
					ack(*event.Request, response)
				} else {
					ack(*event.Request)
				}
			}
			return
		}
		if event.Request != nil {
			ack(*event.Request)
		}
		if ok {
			go b.handleInteraction(callback)
		}
	case socketmode.EventTypeEventsAPI:
		if event.Request != nil {
			ack(*event.Request)
		}
		if outer, ok := event.Data.(slackevents.EventsAPIEvent); ok {
			var opened *slackevents.AppHomeOpenedEvent
			switch inner := outer.InnerEvent.Data.(type) {
			case *slackevents.AppHomeOpenedEvent:
				opened = inner
			case slackevents.AppHomeOpenedEvent:
				opened = &inner
			}
			if opened != nil && opened.Tab == "home" {
				user := opened.User
				b.enqueue(func() { b.publishHome(user) })
			}
		}
	case socketmode.EventTypeSlashCommand:
		command, ok := event.Data.(slack.SlashCommand)
		if event.Request == nil {
			return
		}
		if !ok {
			ack(*event.Request)
			return
		}
		// A command that opened a form answers nothing more.
		if response := b.slashResponse(command); response != nil {
			ack(*event.Request, response)
		} else {
			ack(*event.Request)
		}
	}
}

// startSlack connects the bridge when slack.json exists.
func (s *orgServer) startSlack(ctx context.Context) error {
	config, err := loadSlackConfig(s.dir)
	if err != nil || config == nil {
		return err
	}
	if config.Off {
		fmt.Fprintln(s.log, "slack: off; hi server slack on connects it again")
		return nil
	}
	// A server that had two channels, approvals and the ops feed, keeps
	// the feed alone (loadSlackConfig): the file says so from now on.
	var was slackConfig
	if data, err := readSecretFile(serverSlackSecret(s.dir)); err == nil && json.Unmarshal(data, &was) == nil && was.OpsChannel != "" {
		if err := saveSlackConfig(s.dir, *config); err != nil {
			fmt.Fprintf(s.log, "slack: %v\n", err)
		}
	}
	client := newSlackClient(config.BotToken, slack.OptionAppLevelToken(config.AppToken))
	s.slack = newSlackBridge(s, *config, client)
	s.slack.client = client
	if was.OpsChannel != "" && was.Channel != config.Channel {
		fmt.Fprintf(s.log, "slack: the approvals channel %s and the ops feed %s are one channel now: %s\n", was.Channel, was.OpsChannel, config.Channel)
		s.movedSlackChannel(config.Channel)
	}
	// The apps on the server's bot: their sockets, kept with their app.json.
	router := newSlackRouter(s.slack)
	s.slack.router = router
	s.slack.ingest = newSlackIngest(newLiveTeamChannel(config.BotToken), s.log)
	go s.slack.ingest.run(ctx)
	if moved := s.alignAppsOps(*config); len(moved) > 0 {
		fmt.Fprintf(s.log, "slack: %s post in the ops channel %s now\n", strings.Join(moved, ", "), config.Channel)
	}
	router.refresh()
	go func() {
		defer router.close()
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(30 * time.Second):
				router.refresh()
			}
		}
	}()
	go s.slack.run(ctx)
	if len(config.Approvers) == 0 {
		fmt.Fprintln(s.log, "slack: warning: no approvers yet; add one with `hi server approvers add`")
	}
	return nil
}

// ---------------------------------------------------------------------------
// commands

func orgSlackCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("slack", stderr)
	positional, err := flags.parse(args)
	if err != nil {
		return err
	}
	switch {
	case len(positional) == 1 && positional[0] == "manifest":
		fmt.Fprintln(stdout, slackManifest)
		return nil
	case len(positional) >= 1 && len(positional) <= 2 && positional[0] == "ops":
		return orgSlackOpsCommand(*dirFlag, positional[1:], stdout)
	case len(positional) == 1 && (positional[0] == "off" || positional[0] == "on"):
		return orgSlackOnOff(*dirFlag, positional[0] == "on", stdout)
	case len(positional) == 1 && positional[0] == "setup":
	default:
		return usageError{"usage: hi server slack setup | manifest | ops [<channel ID>] | off | on"}
	}
	dir, err := orgDirectory(*dirFlag)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "config.json")); err != nil {
		return fmt.Errorf("no server in %s; run `hi server init` first", dir)
	}
	existing, err := loadSlackConfig(dir)
	if err != nil {
		return err
	}
	config := slackConfig{Approvers: map[string]string{}}
	if existing != nil {
		// New tokens keep who approves, and everyone's /hi link.
		config.Approvers, config.Links = existing.Approvers, existing.Links
	}
	// The org's owner and admins approve.
	for _, person := range loadOrgPeople(dir).all() {
		config.Approvers[person.Slack] = person.Name
	}
	if isTerminal(stdin) {
		fmt.Fprintln(stdout, "Create the Slack app from the manifest (`hi server slack manifest`) first.")
	}
	if config.AppToken, err = readSetting("App-Level Token with connections:write (xapp-…)", true, stdin, stdout); err != nil {
		return err
	}
	if config.BotToken, err = readSetting("Bot User OAuth Token (xoxb-…)", true, stdin, stdout); err != nil {
		return err
	}
	if config.Channel, err = readSetting("Channel ID of the private ops channel, for admins (C…)", false, stdin, stdout); err != nil {
		return err
	}
	team, user, err := slackSetupCheck(config)
	if err != nil {
		return err
	}
	if err := saveSlackConfig(dir, config); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Slack is set up for workspace %s as @%s, posting in %s.\n", team, user, config.Channel)
	if len(config.Approvers) == 0 {
		fmt.Fprintln(stdout, "Add approvers: hi server approvers add <Slack member ID> --name <hi user name>")
	}
	fmt.Fprintf(stdout, "Restart the server to connect: %s\n", orgRestartLine())
	return nil
}

// slackTokensProblem says what's wrong with the tokens' shapes, or "".
// An empty one isn't checked: the page keeps the one there is.
func slackTokensProblem(appToken, botToken string) string {
	switch {
	case appToken != "" && !strings.HasPrefix(appToken, "xapp-"):
		return "the app-level token starts with xapp-; create one under Basic Information with connections:write"
	case botToken != "" && !strings.HasPrefix(botToken, "xoxb-"):
		return "the bot token starts with xoxb-; find it under OAuth & Permissions"
	}
	return ""
}

// slackSetupCheck says whether Slack takes the server's tokens and its
// channel: it posts there to say so. It answers the bot's workspace and
// its name. Tests replace it.
var slackSetupCheck = func(config slackConfig) (team, user string, err error) {
	if problem := slackTokensProblem(config.AppToken, config.BotToken); problem != "" {
		return "", "", errors.New(problem)
	}
	if !strings.HasPrefix(config.Channel, "C") && !strings.HasPrefix(config.Channel, "G") {
		return "", "", errors.New("use the channel's ID, such as C0123456789, not its name; it is at the bottom of the channel's details")
	}
	client := newSlackClient(config.BotToken)
	auth, err := client.AuthTest()
	if err != nil {
		return "", "", fmt.Errorf("Slack rejected the bot token: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, _, err := newSlackClient(config.BotToken, slack.OptionAppLevelToken(config.AppToken)).StartSocketModeContext(ctx); err != nil {
		return "", "", fmt.Errorf("Slack rejected the app-level token (it needs connections:write): %w", err)
	}
	if _, _, err := client.PostMessage(config.Channel, slack.MsgOptionText(
		"hi server is connected. Requests to use GPUs, warnings, and reports will appear here.", false)); err != nil {
		if strings.Contains(err.Error(), "not_in_channel") || strings.Contains(err.Error(), "channel_not_found") {
			return "", "", fmt.Errorf("the app can't post in %s; invite it with `/invite @%s` in the channel", config.Channel, auth.User)
		}
		return "", "", fmt.Errorf("post to the channel: %w", err)
	}
	return auth.Team, auth.User, nil
}

// slackManifestURL opens Slack's new-app dialog with the manifest filled
// in. Slack's dialog turns a link's newlines into spaces and keeps the
// indent, so the link carries the manifest compact.
func slackManifestURL(manifest string) string {
	compact := manifest
	var buffer bytes.Buffer
	if json.Compact(&buffer, []byte(manifest)) == nil {
		compact = buffer.String()
	}
	return "https://api.slack.com/apps?new_app=1&manifest_json=" + url.QueryEscape(compact)
}

// readSetting reads one value: hidden in a terminal, or a line from stdin.
func readSetting(label string, secret bool, stdin io.Reader, stdout io.Writer) (string, error) {
	if file, ok := stdin.(*os.File); ok && isTerminal(stdin) {
		fmt.Fprintf(stdout, "%s: ", label)
		if secret {
			value, err := readSecret(file, stdout)
			fmt.Fprintln(stdout)
			return strings.TrimSpace(string(value)), err
		}
		line, err := readLine(stdin)
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		return strings.TrimSpace(line), nil
	}
	line, err := readLine(stdin)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if strings.TrimSpace(line) == "" {
		return "", fmt.Errorf("no %s given", label)
	}
	return strings.TrimSpace(line), nil
}

func orgApproversCommand(args []string, stdout, stderr io.Writer) error {
	flags, dirFlag := orgFlags("approvers", stderr)
	name := flags.String("name", "", "the approver's hi user name")
	as := flags.String("as", currentUserName(), "who is acting")
	positional, err := flags.parse(args)
	if err != nil {
		return err
	}
	dir, err := orgDirectory(*dirFlag)
	if err != nil {
		return err
	}
	running := false
	if _, err := os.Stat(filepath.Join(dir, "admin.sock")); err == nil {
		running = true
	}
	var approvers map[string]string
	switch {
	case len(positional) == 1 && positional[0] == "list":
		if running {
			err = adminCall(*dirFlag, http.MethodGet, "/admin/approvers", nil, &approvers)
		} else if config, loadErr := loadSlackConfig(dir); loadErr != nil {
			err = loadErr
		} else if config != nil {
			approvers = config.Approvers
		}
		if err != nil {
			return err
		}
		if len(approvers) == 0 {
			fmt.Fprintln(stdout, "No approvers yet.")
			return nil
		}
		table := newTable(stdout)
		fmt.Fprintln(table, "SLACK MEMBER\tHI USER")
		ids := make([]string, 0, len(approvers))
		for id := range approvers {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			fmt.Fprintf(table, "%s\t%s\n", id, approvers[id])
		}
		return table.Flush()
	case len(positional) == 2 && positional[0] == "add":
		if *name == "" || !validServerName(*name) {
			return usageError{"usage: hi server approvers add <Slack member ID> --name <hi user name>"}
		}
		if !strings.HasPrefix(positional[1], "U") && !strings.HasPrefix(positional[1], "W") {
			return usageError{"use the Slack member ID, such as U0123456789: profile → ⋮ → Copy member ID"}
		}
	case len(positional) == 2 && positional[0] == "remove":
	default:
		return usageError{"usage: hi server approvers add <member ID> --name <user> | remove <member ID> | list"}
	}
	body := map[string]string{"as": *as, "id": positional[1], "name": *name, "action": positional[0]}
	if running {
		if err := adminCall(*dirFlag, http.MethodPost, "/admin/approvers", body, nil); err != nil {
			return err
		}
	} else {
		config, err := loadSlackConfig(dir)
		if err != nil {
			return err
		}
		if config == nil {
			return errors.New("Slack is not set up; run `hi server slack setup` first")
		}
		if positional[0] == "add" {
			config.Approvers[positional[1]] = *name
		} else {
			delete(config.Approvers, positional[1])
		}
		if err := saveSlackConfig(dir, *config); err != nil {
			return err
		}
	}
	if positional[0] == "add" {
		fmt.Fprintf(stdout, "%s can now approve and stop from Slack as %s.\n", positional[1], *name)
	} else {
		fmt.Fprintf(stdout, "%s can no longer approve or stop from Slack.\n", positional[1])
	}
	return nil
}

// slackSetupInput is the admin page's Slack setup: empty tokens keep the
// ones there are.
type slackSetupInput struct {
	As       string `json:"as"`
	AppToken string `json:"app_token"`
	BotToken string `json:"bot_token"`
	Channel  string `json:"channel"`
}

// slackSetupHandler sets Slack up from the admin page, as hi server slack
// setup does on the machine: check reads the workspace and the channels
// the app is in; the setup itself posts in the channel, keeps the tokens,
// and connects at once when Slack wasn't running yet.
func (s *orgServer) slackSetupHandler(mux *http.ServeMux) {
	// An app came onto the server's bot, or left it (hi app slack shared):
	// its socket and channels now, not at the next refresh.
	mux.HandleFunc("POST /admin/slack/apps", func(w http.ResponseWriter, r *http.Request) {
		if s.slack == nil || s.slack.router == nil {
			writeAPIError(w, http.StatusConflict, "the server's Slack app isn't connected: Server → Slack on the admin page")
			return
		}
		if config, err := loadSlackConfig(s.dir); err == nil && config != nil {
			s.alignAppsOps(*config)
		}
		s.slack.router.refresh()
		writeJSON(w, http.StatusOK, map[string]any{"apps": s.slack.router.apps()})
	})
	// The ops channel (hi_slack_one_ops_channel.md): the server's and
	// every app's operations. The apps move with it.
	mux.HandleFunc("POST /admin/slack/ops", func(w http.ResponseWriter, r *http.Request) {
		var input slackSetupInput
		json.NewDecoder(io.LimitReader(r.Body, serverMaxBody)).Decode(&input)
		s.slackSetup.Lock()
		defer s.slackSetup.Unlock()
		text, err := s.setOpsChannel(strings.TrimSpace(input.Channel))
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.audit(input.As, "moved the ops channel", input.Channel, "")
		writeJSON(w, http.StatusOK, map[string]any{"text": text})
	})
	merge := func(input slackSetupInput) (slackConfig, error) {
		config := slackConfig{Approvers: map[string]string{}}
		existing, err := loadSlackConfig(s.dir)
		if err != nil {
			return config, err
		}
		if existing != nil {
			config = *existing
		}
		if problem := slackTokensProblem(input.AppToken, input.BotToken); problem != "" {
			return config, errors.New(problem)
		}
		if input.AppToken != "" {
			config.AppToken = input.AppToken
		}
		if input.BotToken != "" {
			config.BotToken = input.BotToken
		}
		if input.Channel != "" {
			config.Channel = input.Channel
		}
		switch {
		case config.AppToken == "":
			return config, errors.New("paste the app-level token (xapp-…)")
		case config.BotToken == "":
			return config, errors.New("paste the bot token (xoxb-…)")
		}
		return config, nil
	}
	mux.HandleFunc("POST /admin/slack/check", func(w http.ResponseWriter, r *http.Request) {
		var input slackSetupInput
		json.NewDecoder(io.LimitReader(r.Body, serverMaxBody)).Decode(&input)
		config, err := merge(input)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		team, user, err := slackWhoAmI(config.BotToken)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "Slack rejected the bot token: "+err.Error())
			return
		}
		// A Slack app made from an older manifest lacks scopes: the page
		// says which, and takes the channel's ID when it can't list them.
		answer := map[string]any{"team": team, "user": user, "channel": config.Channel}
		var problems []string
		if missing := slackMissingScopes(config.BotToken, slackServerScopes); len(missing) > 0 {
			answer["missing_scopes"] = missing
			problems = append(problems, "The Slack app lacks "+strings.Join(missing, ", ")+
				": in Slack's app settings (api.slack.com/apps → the app), add them under OAuth & Permissions → Bot Token Scopes, then Reinstall to Workspace, and check again.")
		}
		if channels, err := adminSlackChannels(config.BotToken); err != nil {
			if !strings.Contains(err.Error(), "missing_scope") {
				problems = append(problems, "Slack didn't list the channels the app is in ("+err.Error()+").")
			}
			problems = append(problems, "Until it can, give the channel's ID.")
		} else {
			answer["channels"] = channels
		}
		if len(problems) > 0 {
			answer["channels_problem"] = strings.Join(problems, " ")
		}
		writeJSON(w, http.StatusOK, answer)
	})
	mux.HandleFunc("POST /admin/slack", func(w http.ResponseWriter, r *http.Request) {
		var input slackSetupInput
		json.NewDecoder(io.LimitReader(r.Body, serverMaxBody)).Decode(&input)
		s.slackSetup.Lock()
		defer s.slackSetup.Unlock()
		config, err := merge(input)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		if config.Channel == "" {
			writeAPIError(w, http.StatusBadRequest, "choose the ops channel")
			return
		}
		var oldChannel string
		if existing, _ := loadSlackConfig(s.dir); existing != nil {
			oldChannel = existing.Channel
		}
		// The org's owner and admins approve.
		for _, person := range loadOrgPeople(s.dir).all() {
			config.Approvers[person.Slack] = person.Name
		}
		team, user, err := slackSetupCheck(config)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := saveSlackConfig(s.dir, config); err != nil {
			writeAPIError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(input.As, "set up Slack", config.Channel, team)
		if oldChannel != "" && oldChannel != config.Channel {
			s.movedSlackChannel(config.Channel)
		}
		s.alignAppsOps(config)
		text := "Slack is set up in " + team + " as @" + user + ", posting in the channel."
		restart := false
		if s.slack == nil && s.runCtx != nil {
			if err := s.startSlack(s.runCtx); err != nil {
				fmt.Fprintf(s.log, "slack: %v\n", err)
				restart = true
			}
		} else {
			// The bridge that runs has the old tokens: a restart takes the new.
			restart = true
		}
		writeJSON(w, http.StatusOK, map[string]any{"text": text, "restart": restart})
	})
}

// setOpsChannel makes channel the server's ops channel: its approvals and
// warnings, and the ops lines of every app on its Slack app, go there
// (hi_slack_one_ops_channel.md).
func (s *orgServer) setOpsChannel(channel string) (string, error) {
	config, err := loadSlackConfig(s.dir)
	if err != nil {
		return "", err
	}
	if config == nil || config.BotToken == "" {
		return "", errors.New("set up the server's Slack app first")
	}
	if channel == "" || channel == "off" {
		return "", errors.New("the server always has an ops channel; give another channel's ID to move it")
	}
	if channel == config.Channel {
		return "The ops channel stays as it is.", nil
	}
	for _, name := range adminAppNames() {
		if app, err := loadTeam(name); err == nil && appUsesServerSlack(app) && app.Channel == channel {
			return "", fmt.Errorf("that is the app channel of %s; the ops channel is a channel of its own", name)
		}
	}
	name, err := appCheckChannel(appServerBotHandle, config.BotToken, channel)
	if err != nil {
		return "", err
	}
	config.Channel = channel
	if err := saveSlackConfig(s.dir, *config); err != nil {
		return "", err
	}
	s.movedSlackChannel(channel)
	moved := s.alignAppsOps(*config)
	text := "The ops channel is #" + name + ". The server's approvals and warnings, and every app's ops lines, go there."
	if len(moved) > 0 {
		text += " " + strings.Join(moved, ", ") + " moved to it."
	}
	return text, nil
}

// movedSlackChannel follows the server's channel to another: the bridge
// posts there, and open requests' cards are posted there afresh, since
// Slack updates a message only in its own channel.
func (s *orgServer) movedSlackChannel(channel string) {
	if s.slack == nil {
		return
	}
	s.slack.mu.Lock()
	s.slack.config.Channel = channel
	s.slack.mu.Unlock()
	var open []string
	s.mu.Lock()
	for id, request := range s.state.Requests {
		if request.SlackTS != "" {
			request.SlackTS = ""
			switch request.State {
			case "pending", "starting", "running":
				open = append(open, id)
			}
		}
	}
	s.saveLocked()
	s.mu.Unlock()
	sort.Strings(open)
	for _, id := range open {
		s.notifyRequest(id)
	}
}

// alignAppsOps puts every app on the server's Slack app on its ops
// channel, and answers the apps it moved. An app's ops channel is no
// choice of its own there.
func (s *orgServer) alignAppsOps(config slackConfig) []string {
	if config.Channel == "" {
		return nil
	}
	var moved []string
	for _, name := range adminAppNames() {
		app, err := loadTeam(name)
		if err != nil || !appUsesServerSlack(app) || app.OpsChannel == config.Channel {
			continue
		}
		if app.Channel == config.Channel {
			fmt.Fprintf(s.log, "slack: app %s's own channel is the server's ops channel; give it another: hi app slack channel %s <channel ID>\n", name, name)
			continue
		}
		app.OpsChannel = config.Channel
		if err := saveTeam(app); err != nil {
			fmt.Fprintf(s.log, "slack: moving %s to the ops channel: %v\n", name, err)
			continue
		}
		boxSlackSetChannels(appKeysDir(name), app.appChannels(), config.Channel)
		moved = append(moved, name)
	}
	if s.slack != nil && s.slack.router != nil {
		s.slack.router.refresh()
	}
	return moved
}

// orgSlackOnOff is hi server slack off and on: off keeps the tokens and
// settings but the server holds no connection to Slack, so another server
// on the same Slack app gets every event; on connects again. Both take
// effect when the server starts again. Off is refused while an app on this
// machine is on the server's Slack app: its lead would hear nothing.
func orgSlackOnOff(dirFlag string, on bool, stdout io.Writer) error {
	dir, err := orgDirectory(dirFlag)
	if err != nil {
		return err
	}
	config, err := loadSlackConfig(dir)
	if err != nil {
		return err
	}
	if config == nil {
		return errors.New("the server's Slack app isn't set up: hi server slack setup")
	}
	if !on {
		var apps []string
		for name := range slackSharedApps() {
			apps = append(apps, name)
		}
		if len(apps) > 0 {
			sort.Strings(apps)
			return fmt.Errorf("these apps use the server's Slack app, so it stays on: %s", strings.Join(apps, ", "))
		}
	}
	if config.Off == !on {
		fmt.Fprintf(stdout, "The server's Slack app is %s already.\n", map[bool]string{true: "on", false: "off"}[on])
		return nil
	}
	config.Off = !on
	if err := saveSlackConfig(dir, *config); err != nil {
		return err
	}
	if on {
		fmt.Fprintln(stdout, "The server's Slack app is on. It connects when the server starts again: systemctl --user restart hi-server.service")
	} else {
		fmt.Fprintln(stdout, "The server's Slack app is off; its tokens stay. It disconnects when the server starts again: systemctl --user restart hi-server.service. hi server slack on turns it on.")
	}
	return nil
}

// orgSlackOpsCommand is hi server slack ops: the server's ops channel, one
// channel for admins and the operations of every app on its Slack app.
func orgSlackOpsCommand(dirFlag string, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		dir, err := orgDirectory(dirFlag)
		if err != nil {
			return err
		}
		config, err := loadSlackConfig(dir)
		if err != nil {
			return err
		}
		if config == nil || config.Channel == "" {
			fmt.Fprintln(stdout, "The server's Slack app isn't set up: hi server slack setup, or Server → Slack on the admin page.")
			return nil
		}
		fmt.Fprintf(stdout, "The ops channel is %s: the server's approvals and warnings, and the ops lines of every app on @%s. To move it: hi server slack ops <channel ID>\n", config.Channel, appServerBotHandle)
		return nil
	}
	var answer struct {
		Text string `json:"text"`
	}
	if err := adminOrgCall(http.MethodPost, "/admin/slack/ops", slackSetupInput{As: currentUserName(), Channel: args[0]}, &answer); err != nil {
		return err
	}
	fmt.Fprintln(stdout, answer.Text)
	return nil
}

// slackWhoAmI is the bot token's workspace and the bot's name. Tests
// replace it.
var slackWhoAmI = func(botToken string) (team, user string, err error) {
	auth, err := newSlackClient(botToken).AuthTest()
	if err != nil {
		return "", "", err
	}
	return auth.Team, auth.User, nil
}

// approversHandler lets the admin CLI change approvers while the server runs.
func (s *orgServer) approversHandler(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/approvers", func(w http.ResponseWriter, _ *http.Request) {
		approvers := map[string]string{}
		if s.slack != nil {
			s.slack.mu.Lock()
			for id, name := range s.slack.config.Approvers {
				approvers[id] = name
			}
			s.slack.mu.Unlock()
		} else if config, err := loadSlackConfig(s.dir); err == nil && config != nil {
			approvers = config.Approvers
		}
		writeJSON(w, http.StatusOK, approvers)
	})
	mux.HandleFunc("POST /admin/approvers", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			As     string `json:"as"`
			ID     string `json:"id"`
			Name   string `json:"name"`
			Action string `json:"action"`
		}
		json.NewDecoder(io.LimitReader(r.Body, serverMaxBody)).Decode(&input)
		config, err := loadSlackConfig(s.dir)
		if err != nil || config == nil {
			writeAPIError(w, http.StatusBadRequest, "Slack is not set up; run `hi server slack setup` first")
			return
		}
		if input.Action == "add" {
			config.Approvers[input.ID] = input.Name
		} else {
			delete(config.Approvers, input.ID)
		}
		if err := saveSlackConfig(s.dir, *config); err != nil {
			writeAPIError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if s.slack != nil {
			s.slack.mu.Lock()
			s.slack.config.Approvers = config.Approvers
			s.slack.mu.Unlock()
		}
		s.audit(input.As, input.Action+" approver", input.ID, input.Name)
		writeJSON(w, http.StatusOK, map[string]string{"ok": input.ID})
	})
}
