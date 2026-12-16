package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

// As saveApp does for app.json, a save keeps what another writer
// changed since this config was read: someone linking their account
// while an admin changes the approvers, or hi server slack off while the
// server saves. Each wrote the whole file, and one change was lost.
func saveSlackConfig(dir string, config slackConfig) error {
	if config.read != nil {
		slackConfigMu.Lock()
		defer slackConfigMu.Unlock()
		if unlock, err := lockFile(slackConfigPath(dir) + ".lock"); err == nil {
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
	// sharedSeen is how many connections in a row Slack's hello counted
	// more than one program for; reconnect ends the connection, for
	// another look.
	sharedSeen int
	reconnect  context.CancelFunc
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
	if s.bridge() == nil {
		return
	}
	s.bridge().enqueue(func() { s.bridge().syncRequest(id) })
}

// notifyThread adds a line to the request's thread.
func (s *orgServer) notifyThread(id, text string) {
	if s.bridge() == nil {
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
	s.bridge().enqueue(func() {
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
		if _, _, err := s.bridge().api.PostMessage(s.bridge().channel(), slack.MsgOptionText(slackEscape(text), false),
			slack.MsgOptionTS(ts)); err != nil {
			fmt.Fprintf(s.log, "slack: %v\n", err)
		}
	})
}

// notifyChannel posts a message of its own.
func (s *orgServer) notifyChannel(text string) {
	if s.bridge() == nil {
		return
	}
	s.bridge().enqueue(func() {
		if _, _, err := s.bridge().api.PostMessage(s.bridge().channel(), slack.MsgOptionText(slackEscape(text), false)); err != nil {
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
// connection

// run keeps the Socket Mode connection up until the context ends.
func (b *slackBridge) run(ctx context.Context) {
	for ctx.Err() == nil {
		client := socketmode.New(b.client)
		// Each connection's events end with it: the SDK never closes
		// Events, so a reader ranging over it would stay for good, one more
		// on every reconnect.
		round, cancel := context.WithCancel(ctx)
		b.mu.Lock()
		b.reconnect = cancel
		b.mu.Unlock()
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
		if ctx.Err() == nil && errors.Is(err, context.Canceled) {
			// Ended on purpose, to count the programs again (noteConnections).
			fmt.Fprintln(b.server.log, "slack: connecting again")
			continue
		}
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

// slackSharedRecheck is how long after a hello that counts more than one
// program the server connects again, to count once more.
var slackSharedRecheck = time.Minute

// noteConnections reads Slack's hello: how many programs hold a Socket
// Mode connection for this Slack app, this one too. Slack gives each event
// to one of them only, so with two hi servers on one Slack app each gets
// about half: a reply in a thread without @hi is one event and may go to
// the other server, which drops it (an @-mention is two events, so it
// mostly gets through).
//
// Slack ends a connection every few hours, and the hello of the next may
// still count the one that ended, this server's own: once, then never
// again. Another program holding the app is counted on every connection.
// So the warning waits for a second connection that counts more than one,
// made a minute later for that.
func (b *slackBridge) noteConnections(n int, now time.Time) {
	b.mu.Lock()
	if n <= 1 {
		b.sharedSeen = 0
		b.mu.Unlock()
		return
	}
	b.sharedSeen++
	if b.sharedSeen == 1 {
		reconnect := b.reconnect
		b.mu.Unlock()
		fmt.Fprintf(b.server.log, "slack: Slack says %d programs are connected with this server's Slack app, which may count this server's last connection; connecting again in %s to count again\n", n, slackSharedRecheck)
		if reconnect != nil {
			time.AfterFunc(slackSharedRecheck, reconnect)
		}
		return
	}
	fmt.Fprintf(b.server.log, "slack: Slack says %d programs are connected with this server's Slack app; each gets only some of the events\n", n)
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
				request := *event.Request
				slackOffReader(func() {
					if response := b.appCreateSubmit(callback); response != nil {
						ack(request, response)
					} else {
						ack(request)
					}
				})
			}
			return
		}
		// Send in the dev window keeps it open.
		if ok && callback.Type == slack.InteractionTypeViewSubmission && callback.View.CallbackID == devWatchCallback {
			if event.Request != nil {
				request := *event.Request
				slackOffReader(func() {
					if response := b.devWatchSubmit(callback); response != nil {
						ack(request, response)
					} else {
						ack(request)
					}
				})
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
		request := *event.Request
		slackOffReader(func() {
			if response := b.slashResponse(command); response != nil {
				ack(request, response)
			} else {
				ack(request)
			}
		})
	}
}

// slackOffReader runs what answers a slash command or a form: it calls
// Slack, and on the one reader of the connection a slow call held every
// app's events back for as long as it took. Tests run it in place.
var slackOffReader = func(work func()) { go work() }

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
	// Whole before anything reads it: handlers and the vault's callback
	// run while this does.
	bridge := newSlackBridge(s, *config, client)
	bridge.client = client
	bridge.router = newSlackRouter(bridge)
	bridge.ingest = newSlackIngest(newLiveAppChannel(config.BotToken), s.log)
	s.setBridge(bridge)
	if was.OpsChannel != "" && was.Channel != config.Channel {
		fmt.Fprintf(s.log, "slack: the approvals channel %s and the ops feed %s are one channel now: %s\n", was.Channel, was.OpsChannel, config.Channel)
		s.movedSlackChannel(config.Channel)
	}
	// The apps on the server's bot: their sockets, kept with their app.json.
	router := bridge.router
	go bridge.ingest.run(ctx)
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
	go bridge.run(ctx)
	if len(config.Approvers) == 0 {
		fmt.Fprintln(s.log, "slack: warning: no approvers yet; add one with `hi server approvers add`")
	}
	return nil
}
