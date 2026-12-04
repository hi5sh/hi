package cli

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/slack-go/slack"
)

// What hi app new checks with Slack: the tokens, their scopes, the channel.

// appSlackChecker checks tokens and the channel with Slack; tests replace
// it.
type appSlackChecker interface {
	botIdentity(botToken string) (workspace, botUser string, err error)
	// scopes are what the bot token was granted.
	scopes(botToken string) ([]string, error)
	checkAppToken(appToken string) error
	channel(botToken, channel string) (name string, member bool, err error)
}

var appSlack appSlackChecker = liveTeamSlack{}

type liveTeamSlack struct{}

func (liveTeamSlack) botIdentity(botToken string) (string, string, error) {
	response, err := newSlackClient(botToken).AuthTest()
	if err != nil {
		return "", "", err
	}
	return response.Team, response.UserID, nil
}

func (liveTeamSlack) scopes(botToken string) ([]string, error) {
	request, _ := http.NewRequest(http.MethodPost, "https://slack.com/api/auth.test", nil)
	request.Header.Set("Authorization", "Bearer "+botToken)
	response, err := (&http.Client{Timeout: 15 * time.Second}).Do(request)
	if err != nil {
		return nil, err
	}
	response.Body.Close()
	// A 429 or a 5xx has no scopes header: Slack couldn't say, which isn't
	// every scope missing.
	header := response.Header.Get("X-OAuth-Scopes")
	if response.StatusCode != http.StatusOK || header == "" {
		return nil, fmt.Errorf("Slack answered %s without the token's scopes", response.Status)
	}
	return strings.Split(header, ","), nil
}

// appSlackScopes are what a team's Slack app asks for in its manifest.
// Not assistant:write, for Slack's thinking line: Slack grants it only to
// an app with its agent experience on, which a team's app leaves off; an
// app made before v2.6.8 may have it, and the lead still uses it.
var appSlackScopes = []string{
	"app_mentions:read", "channels:history", "channels:read", "chat:write", "commands", "files:read", "files:write",
	"groups:history", "groups:read", "im:history", "im:read", "im:write", "reactions:read", "reactions:write", "users:read",
	// Finding people by email: the same person in every app, and sign-in
	// by email (hi_people.md).
	"users:read.email",
	// Their Slack user groups, for X-Hi-Groups (hi_app_users.md).
	"usergroups:read",
}

// appMissingScopes are the scopes the team's app needs that the bot token
// lacks: an app made from another manifest, or one not reinstalled after
// its scopes changed. None when Slack can't be asked.
func appMissingScopes(botToken string) []string { return slackMissingScopes(botToken, appSlackScopes) }

// slackMissingScopes are those of want the bot token lacks; none when
// Slack can't be asked.
func slackMissingScopes(botToken string, want []string) []string {
	granted, err := appSlack.scopes(botToken)
	if err != nil {
		return nil
	}
	has := map[string]bool{}
	for _, scope := range granted {
		has[strings.TrimSpace(scope)] = true
	}
	var missing []string
	for _, scope := range want {
		if !has[scope] {
			missing = append(missing, scope)
		}
	}
	return missing
}

// appScopesAdvice says how to give the app the scopes it lacks.
func appScopesAdvice(missing []string) string {
	advice := fmt.Sprintf("the Slack app lacks %s, so the lead can't read what people share or post everything it should. In Slack's app settings (api.slack.com/apps), add them under OAuth & Permissions → Bot Token Scopes, then Reinstall to Workspace", strings.Join(missing, ", "))
	var lost []string
	if slices.Contains(missing, "commands") || slices.Contains(missing, "im:write") {
		lost = append(lost, "/hi-<name>, which DMs owners their link to the dev page")
	}
	if slices.Contains(missing, "im:history") || slices.Contains(missing, "im:read") {
		lost = append(lost, "talking to the lead in a DM")
	}
	if scopesOnly(missing) {
		// Scopes alone: no command or event to add.
		var why []string
		if slices.Contains(missing, "users:read.email") {
			why = append(why, "hi can't find people by their email (one person across the apps, and signing in by email as the Slack account they are)")
		}
		if slices.Contains(missing, "usergroups:read") {
			why = append(why, "the app gets no one's Slack user groups (X-Hi-Groups)")
		}
		it := "it"
		if len(missing) > 1 {
			it = "them"
		}
		return fmt.Sprintf("the Slack app lacks %s, so %s. In Slack's app settings (api.slack.com/apps), add %s under OAuth & Permissions → Bot Token Scopes, then Reinstall to Workspace", strings.Join(missing, ", "), strings.Join(why, ", and "), it)
	}
	if len(lost) > 0 {
		// These need the manifest's command and events too, not just
		// scopes.
		advice = fmt.Sprintf("the Slack app lacks %s, so %s can't work. In Slack's app settings (api.slack.com/apps), open App Manifest, replace it with the one hi app manifest <name> prints, Save, then Reinstall to Workspace", strings.Join(missing, ", "), strings.Join(lost, ", and "))
	}
	return advice
}

// scopesOnly says whether the missing scopes need no command or event in
// the manifest: adding them under Bot Token Scopes is enough.
func scopesOnly(missing []string) bool {
	for _, scope := range missing {
		if scope != "users:read.email" && scope != "usergroups:read" {
			return false
		}
	}
	return len(missing) > 0
}

func (liveTeamSlack) checkAppToken(appToken string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, _, err := newSlackClient("", slack.OptionAppLevelToken(appToken)).StartSocketModeContext(ctx)
	return err
}

func (liveTeamSlack) channel(botToken, channel string) (string, bool, error) {
	info, err := newSlackClient(botToken).GetConversationInfo(&slack.GetConversationInfoInput{ChannelID: channel})
	if err != nil {
		return "", false, err
	}
	return info.Name, info.IsMember, nil
}

// appAnswers is what --from reads: app.json's fields, and a repository
