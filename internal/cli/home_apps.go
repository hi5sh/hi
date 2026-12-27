package cli

// Your apps, at the top of the server's Slack Home tab
// (hi_slack_one_app.md, release 1): every app on the server's machine the
// person is in, with a button for each page their level opens (the dev
// page for owners and developers, Stage and Production for everyone with
// a level) and the app's channel; above them, the admin page for the
// server's admins and owner.
// The buttons are links: each page signs people in as it does anyway, so
// the Home tab never holds a sign-in link.

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/slack-go/slack"
)

// homeLinkAction starts the action ID of the Home tab's link buttons:
// Slack sends a click on them as well, which the bridge lets go.
const homeLinkAction = "home_link"

// homeApp is one app on the Home tab.
type homeApp struct {
	Name, Level                       string
	Dev, Stage, Production, ChannelID string
}

// homeAppsOf are the apps on this machine that the person is in, by their
// Slack member ID or their email, as an app's levels name people.
func homeAppsOf(slackUser, email string) []homeApp {
	var apps []homeApp
	for _, name := range adminAppNames() {
		config, err := loadApp(name)
		if err != nil {
			continue
		}
		level := appLevel(config, slackUser)
		who := slackUser
		if level == appLevelNone && email != "" {
			for _, id := range []string{email, strings.ToLower(email)} {
				if level = appLevel(config, id); level != appLevelNone {
					who = id
					break
				}
			}
		}
		if level == appLevelNone {
			continue
		}
		app := homeApp{Name: name, Level: level, ChannelID: config.Channel}
		if appBuilds(config, who) {
			if dev := appInternalURL(name, appAddressDev); dev != "" && !appPeerNameGuessed(name, dev) {
				app.Dev = dev
			}
		}
		for _, slot := range []string{appSlotPreview, appSlotProduction} {
			if state, ok := loadAppSlot(name, slot); ok && state.URL != "" && !appPeerNameGuessed(name, state.URL) {
				if slot == appSlotPreview {
					app.Stage = state.URL
				} else {
					app.Production = state.URL
				}
			}
		}
		apps = append(apps, app)
	}
	sort.Slice(apps, func(i, j int) bool { return apps[i].Name < apps[j].Name })
	return apps
}

// homeLinkButton is a button that opens a page.
func homeLinkButton(what, label, link string) *slack.ButtonBlockElement {
	return slack.NewButtonBlockElement(homeLinkAction+"_"+what, what, slackPlain(label)).WithURL(link)
}

// homeChannelURL opens a channel in Slack.
func homeChannelURL(channel string) string {
	return "https://slack.com/app_redirect?channel=" + url.QueryEscape(channel)
}

// renderHomeApps is the Your apps part of the Home tab; admin is the admin
// page's address, for the server's admins, or "", chat the org's chat's
// (chat_reach.go), for those who may use it, or "", and create says they
// may create apps (Create app, slack_app_create.go).
func renderHomeApps(apps []homeApp, admin, chat string, create bool) []slack.Block {
	var blocks []slack.Block
	var server []slack.BlockElement
	if chat != "" {
		server = append(server, homeLinkButton("chat", "Chat", chat))
	}
	if admin != "" {
		server = append(server, homeLinkButton("admin", "Admin page", admin))
	}
	if create {
		server = append(server, slackButton(appCreateAction, "create", "Create app", ""))
	}
	if len(server) > 0 {
		blocks = append(blocks, homeHeader("Your server"), slack.NewActionBlock("home-admin", server...))
	}
	blocks = append(blocks, homeHeader("Your apps"))
	if len(apps) == 0 {
		blocks = append(blocks, homeContext("You're in no app on this server. Ask an app's owner to add you."))
	}
	for _, app := range apps {
		blocks = append(blocks, slack.NewSectionBlock(slackText(fmt.Sprintf("*%s* · %s", slackEscape(app.Name), app.Level)), nil, nil))
		var buttons []slack.BlockElement
		if app.Dev != "" {
			buttons = append(buttons, homeLinkButton("dev", "Dev page", app.Dev))
		}
		if app.Stage != "" {
			buttons = append(buttons, homeLinkButton("stage", "Stage", app.Stage))
		}
		if app.Production != "" {
			buttons = append(buttons, homeLinkButton("production", "Production", app.Production))
		}
		if app.ChannelID != "" {
			buttons = append(buttons, homeLinkButton("channel", "Channel", homeChannelURL(app.ChannelID)))
		}
		if len(buttons) > 0 {
			blocks = append(blocks, slack.NewActionBlock("home-app-"+app.Name, buttons...))
		} else {
			blocks = append(blocks, homeContext("No address yet."))
		}
	}
	return blocks
}

// homeEmail is a person's email in the workspace, asked of Slack once an
// hour at most: the Home tab is drawn each time it is opened.
func (b *slackBridge) homeEmail(slackUser string) string {
	homeEmails.mu.Lock()
	cached, ok := homeEmails.of[slackUser]
	homeEmails.mu.Unlock()
	if ok && time.Since(cached.at) < time.Hour {
		return cached.email
	}
	email := homeSlackEmail(b, slackUser)
	homeEmails.mu.Lock()
	homeEmails.of[slackUser] = homeEmailEntry{email: email, at: time.Now()}
	homeEmails.mu.Unlock()
	return email
}

type homeEmailEntry struct {
	email string
	at    time.Time
}

var homeEmails = struct {
	mu sync.Mutex
	of map[string]homeEmailEntry
}{of: map[string]homeEmailEntry{}}

// homeSlackEmail asks Slack for a member's email (users:read.email); tests
// replace it.
var homeSlackEmail = func(b *slackBridge, slackUser string) string {
	if b.client == nil {
		return ""
	}
	info, err := b.client.GetUserInfo(slackUser)
	if err != nil || info == nil {
		return ""
	}
	return info.Profile.Email
}

// homeAdminURL is the admin page's address, when the machine has one and
// the person is one of the server's admins or its owner: a Slack approver,
// or on the page's own list by member ID or email.
func homeAdminURL(slackUser, email string, approver bool) string {
	config, ok := loadAdminConfig()
	if !ok || config.Reach == adminReachLocal {
		return ""
	}
	if !approver && !homeIsAdmin(config, slackUser, email) {
		return ""
	}
	return adminURL(config)
}

func homeIsAdmin(config adminConfig, slackUser, email string) bool {
	for _, admin := range config.Admins {
		if admin.Slack != "" && admin.Slack == slackUser || admin.Email != "" && strings.EqualFold(admin.Email, email) {
			return true
		}
	}
	return false
}
