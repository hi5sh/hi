package cli

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/slack-go/slack"
)

// What hi app new checks with Slack: the bot's scopes, and the channel.

// appSlackChecker checks scopes and the channel with Slack; tests replace
// it.
type appSlackChecker interface {
	// scopes are what the bot token was granted.
	scopes(botToken string) ([]string, error)
	channel(botToken, channel string) (name string, member bool, err error)
}

var appSlack appSlackChecker = liveAppSlack{}

type liveAppSlack struct{}

func (liveAppSlack) scopes(botToken string) ([]string, error) {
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

func (liveAppSlack) channel(botToken, channel string) (string, bool, error) {
	info, err := newSlackClient(botToken).GetConversationInfo(&slack.GetConversationInfoInput{ChannelID: channel})
	if err != nil {
		return "", false, err
	}
	return info.Name, info.IsMember, nil
}

// appAnswers is what --from reads: app.json's fields, and a repository
