package cli

// hi app users: the app's own sign-in (docs/specs/approved/hi_app_users.md).
// With it on, production's and Stage's internal addresses let in only
// people signed in with their own link from hi, sent in a Slack DM (the
// app's /hi command, or the sign-in page) or by email, and the relay tells
// the app who each one is, in headers it sets itself:
//
//	X-Hi-Email   their email
//	X-Hi-Name    their name, URL-encoded UTF-8
//	X-Hi-Groups  their Slack user groups' handles, comma-separated
//	X-Hi-Level   owner, developer, contributor, or user
//
// Who may sign in: everyone with a level in the app, and, as the owners
// choose, the members of the app's Slack channel and of Slack user groups.
// hi checks again as people use the app, so someone who leaves the channel
// or a group, or loses their level, is out within minutes.

import (
	"fmt"
	"html/template"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/slack-go/slack"
)

// appUsers is who may sign in to the app besides the people with a level;
// nil in team.json is sign-in off.
type appUsers struct {
	// Channel lets in the members of the app's Slack channel.
	Channel bool `json:"channel,omitempty"`
	// Groups lets in the members of these Slack user groups, by handle
	// (buyers, not @buyers).
	Groups []string `json:"groups,omitempty"`
}

const (
	// appUsersSlackFresh is how long hi trusts what Slack said about the
	// channel's members and the user groups.
	appUsersSlackFresh = 5 * time.Minute
	// appUsersRetry is how soon hi asks Slack again after it failed.
	appUsersRetry = time.Minute
	// appUsersWhoFresh is how long a key's person is kept, for the
	// requests of one page.
	appUsersWhoFresh = 30 * time.Second
	// appLevelUser is someone the sign-in lets in who has no level.
	appLevelUser = "user"
)

// appUsersState is the broker's memory of the sign-in: team.json as last
// read, and what Slack said, so a page's requests don't each ask.
type appUsersState struct {
	mu sync.Mutex

	config   appConfig
	configOK bool
	modified time.Time
	size     int64

	channel       string
	members       map[string]bool
	membersAt     time.Time
	membersFailed time.Time

	groups       map[string][]string // handle: members
	groupsAt     time.Time
	groupsFailed time.Time

	emails map[string]string // Slack member ID: email

	who map[string]appUsersSeen // key: who it is
}

type appUsersSeen struct {
	identity netExposeIdentity
	at       time.Time
}

// appUsersGroupSource is a Slack connection that lists user groups: the
// live one, and tests' (usergroups:read).
type appUsersGroupSource interface {
	userGroups() (map[string][]string, error)
}

func (l *liveTeamChannel) userGroups() (map[string][]string, error) {
	groups, err := l.api.GetUserGroups(slack.GetUserGroupsOptionIncludeUsers(true))
	if err != nil {
		return nil, err
	}
	all := map[string][]string{}
	for _, group := range groups {
		if group.Handle != "" && group.DateDelete.Time().IsZero() {
			all[strings.ToLower(group.Handle)] = group.Users
		}
	}
	return all, nil
}

// usersConfig is team.json, read again only when it changes: the relay
// asks on every request.
func (b *appBroker) usersConfig() (appConfig, bool) {
	info, err := os.Stat(filepath.Join(appDir(b.team), appConfigFile))
	b.users.mu.Lock()
	defer b.users.mu.Unlock()
	if err != nil {
		b.users.configOK = false
		return appConfig{}, false
	}
	if b.users.configOK && info.ModTime().Equal(b.users.modified) && info.Size() == b.users.size {
		return b.users.config, true
	}
	config, err := loadTeam(b.team)
	if err != nil {
		// Half written, or broken: keep what was there.
		return b.users.config, b.users.configOK
	}
	b.users.config, b.users.configOK, b.users.modified, b.users.size = config, true, info.ModTime(), info.Size()
	return config, true
}

// usersOn says whether the app's sign-in is on.
func (b *appBroker) usersOn() bool {
	config, ok := b.usersConfig()
	return ok && config.Users != nil
}

// inUsersChannel says whether a Slack member is in the app's channel, as
// Slack said within the last minutes.
func (b *appBroker) inUsersChannel(channel, user string) bool {
	if b.channel == nil || channel == "" {
		return false
	}
	b.users.mu.Lock()
	defer b.users.mu.Unlock()
	now := time.Now()
	stale := b.users.channel != channel || now.Sub(b.users.membersAt) > appUsersSlackFresh
	if stale && now.Sub(b.users.membersFailed) > appUsersRetry {
		if members, err := b.channel.members(channel); err == nil {
			b.users.members, b.users.membersAt, b.users.channel = map[string]bool{}, now, channel
			for _, id := range members {
				b.users.members[id] = true
			}
		} else {
			b.users.membersFailed = now
		}
	}
	return b.users.channel == channel && b.users.members[user]
}

// userGroups are the handles of the Slack user groups a member is in, as
// Slack said within the last minutes; none without usergroups:read.
func (b *appBroker) userGroups(user string) []string {
	source, ok := b.channel.(appUsersGroupSource)
	if !ok || user == "" {
		return nil
	}
	b.users.mu.Lock()
	defer b.users.mu.Unlock()
	now := time.Now()
	if now.Sub(b.users.groupsAt) > appUsersSlackFresh && now.Sub(b.users.groupsFailed) > appUsersRetry {
		if groups, err := source.userGroups(); err == nil {
			b.users.groups, b.users.groupsAt = groups, now
		} else {
			b.users.groupsFailed = now
		}
	}
	var handles []string
	for handle, members := range b.users.groups {
		if slices.Contains(members, user) {
			handles = append(handles, handle)
		}
	}
	slices.Sort(handles)
	return handles
}

// usersEmail is a Slack member's email, asked of Slack once.
func (b *appBroker) usersEmail(user string) string {
	b.users.mu.Lock()
	email, ok := b.users.emails[user]
	b.users.mu.Unlock()
	if ok {
		return email
	}
	secrets, err := loadTeamSecrets(b.team)
	if err != nil || secrets.SlackBotToken == "" {
		return ""
	}
	email, _ = appSlackUserEmail(secrets.SlackBotToken, user)
	if email != "" {
		b.users.mu.Lock()
		if b.users.emails == nil {
			b.users.emails = map[string]string{}
		}
		b.users.emails[user] = email
		b.users.mu.Unlock()
	}
	return email
}

// appUsersIDs are every entry the app's lists, the channel, and the
// groups may have for someone: their email and their Slack member IDs.
func appUsersIDs(user string) []string {
	if person, ok := loadMachinePeople().person(user); ok {
		return person.ids()
	}
	return []string{user}
}

// usersLevel is someone's level in the app, the highest of their
// entries', or appLevelUser when the sign-in lets them in without one,
// or "" when it doesn't let them in.
func (b *appBroker) usersLevel(config appConfig, user string) string {
	ids := appUsersIDs(user)
	best := appLevelNone
	for _, id := range ids {
		switch level := appLevel(config, id); {
		case level == appLevelOwner:
			return level
		case level == appLevelDeveloper, level == appLevelContributor && best == appLevelNone:
			best = level
		}
	}
	if best != appLevelNone {
		return best
	}
	if config.Users == nil {
		return ""
	}
	for _, id := range ids {
		if !slackIDPattern.MatchString(id) {
			continue
		}
		if config.Users.Channel && b.inUsersChannel(config.Channel, id) {
			return appLevelUser
		}
		if len(config.Users.Groups) > 0 {
			for _, handle := range b.userGroups(id) {
				if slices.Contains(config.Users.Groups, handle) {
					return appLevelUser
				}
			}
		}
	}
	return ""
}

// usersMay says whether the sign-in lets someone in: with a level, or as
// one of the app's users.
func (b *appBroker) usersMay(config appConfig, user string) bool {
	return b.usersLevel(config, user) != ""
}

// usersWho is the person a key lets into the app now, for the relay: nobody
// for a key that ended, or whose person the sign-in no longer lets in.
func (b *appBroker) usersWho(key string) (netExposeIdentity, bool) {
	now := time.Now()
	b.users.mu.Lock()
	if seen, ok := b.users.who[key]; ok && now.Sub(seen.at) < appUsersWhoFresh {
		b.users.mu.Unlock()
		return seen.identity, true
	}
	b.users.mu.Unlock()
	config, ok := b.usersConfig()
	if !ok || config.Users == nil {
		return netExposeIdentity{}, false
	}
	person, ok, _ := b.webUser(config, key)
	if !ok {
		return netExposeIdentity{}, false
	}
	level := b.usersLevel(config, person.User)
	if level == "" {
		return netExposeIdentity{}, false
	}
	identity := netExposeIdentity{Name: person.Name, Level: level}
	known, isKnown := loadMachinePeople().person(person.User)
	switch {
	case isKnown && known.Email != "":
		identity.Email = known.Email
		identity.Name = firstNonEmpty(known.Name, person.Name)
	case appIsEmail(person.User):
		identity.Email = strings.ToLower(person.User)
	case slackIDPattern.MatchString(person.User):
		identity.Email = b.usersEmail(person.User)
	}
	slackID := ""
	if slackIDPattern.MatchString(person.User) {
		slackID = person.User
	} else if isKnown && len(known.Slack) > 0 {
		slackID = known.Slack[0]
	}
	identity.Groups = b.userGroups(slackID)
	b.users.mu.Lock()
	if b.users.who == nil {
		b.users.who = map[string]appUsersSeen{}
	}
	for old, seen := range b.users.who {
		if now.Sub(seen.at) >= appUsersWhoFresh {
			delete(b.users.who, old)
		}
	}
	b.users.who[key] = appUsersSeen{identity: identity, at: now}
	b.users.mu.Unlock()
	return identity, true
}

// appUsersText says who may sign in, for people.
func appUsersText(config appConfig) string {
	if config.Users == nil {
		return "off: production and Stage let in everyone who can reach them, and the app isn't told who they are"
	}
	who := []string{"the people with a level in the app (owners, developers, contributors)"}
	if config.Users.Channel {
		who = append(who, "the members of the app's Slack channel")
	}
	for _, handle := range config.Users.Groups {
		who = append(who, "@"+handle)
	}
	return "on: production and Stage let in only people signed in with their own link, and the app gets who they are (X-Hi-Email, X-Hi-Name, X-Hi-Groups, X-Hi-Level). Who may sign in: " + strings.Join(who, ", ")
}

// appUsersCommand is hi app users <app> [on [--channel] [--group <handle>[,<handle>]] | off],
// on the machine.
func appUsersCommand(args []string, stdout io.Writer) error {
	usage := usageError{"usage: hi app users <app> [on [--channel] [--group <handle>[,<handle>]] | off]"}
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return usage
	}
	config, err := loadTeam(args[0])
	if err != nil {
		return err
	}
	if len(args) == 1 {
		fmt.Fprintf(stdout, "Sign-in for the %s app is %s.\n", args[0], appUsersText(config))
		return nil
	}
	switch args[1] {
	case "off":
		if len(args) != 2 {
			return usage
		}
		config.Users = nil
	case "on":
		users := &appUsers{}
		for i := 2; i < len(args); i++ {
			switch arg := args[i]; {
			case arg == "--channel":
				users.Channel = true
			case arg == "--group" && i+1 < len(args):
				i++
				for _, handle := range strings.Split(args[i], ",") {
					handle = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(handle), "@"))
					if handle == "" {
						continue
					}
					if !appUsersHandle(handle) {
						return fmt.Errorf("%q isn't a Slack user group's handle, such as buyers", handle)
					}
					if !slices.Contains(users.Groups, handle) {
						users.Groups = append(users.Groups, handle)
					}
				}
			default:
				return usage
			}
		}
		config.Users = users
	default:
		return usage
	}
	if err := saveTeam(config); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Sign-in for the %s app is %s.\n", args[0], appUsersText(config))
	if config.Users != nil {
		fmt.Fprintf(stdout, "It applies from the next request. People get their link with %s in Slack, or on the sign-in page, by Slack or email.\n", appSlashCommand(args[0]))
		if len(config.Users.Groups) > 0 {
			fmt.Fprintln(stdout, "Slack user groups need the usergroups:read scope on the app's Slack app (api.slack.com/apps → OAuth & Permissions → Bot Token Scopes, then Reinstall to Workspace).")
		}
		if config.Public != nil && (config.Public.Production || config.Public.Preview) {
			fmt.Fprintln(stdout, "The app's public addresses don't sign in yet: they keep their link key, and the app gets no X-Hi-Email from them.")
		}
	}
	return nil
}

// appUsersHandle says a Slack user group handle looks like one.
func appUsersHandle(handle string) bool {
	if len(handle) > 80 {
		return false
	}
	for _, c := range handle {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return handle != ""
}

// usersWhoByEmail is who someone signing in with an email is in the app:
// the entry of its lists that is theirs, as appWhoByEmail finds it, or,
// with the sign-in on, their Slack account when the channel or a group
// lets them in. who is "" when the app doesn't let them in.
func (b *appBroker) usersWhoByEmail(config appConfig, email string) (who, name string) {
	who, name = appWhoByEmail(config, email)
	if who != "" || config.Users == nil {
		return who, name
	}
	if person, ok := loadMachinePeople().person(email); ok {
		for _, id := range person.Slack {
			if b.usersMay(config, id) {
				return id, firstNonEmpty(person.Name, name)
			}
		}
	}
	secrets, _ := loadTeamSecrets(config.Name)
	if secrets.SlackBotToken == "" {
		return "", name
	}
	id, slackName := appSlackUserByEmail(secrets.SlackBotToken, email)
	if id == "" || !b.usersMay(config, id) {
		return "", name
	}
	return id, firstNonEmpty(slackName, name)
}

// usersSignInPage is GET /__hi/sign-in: where the relay sends a page load
// without a sign-in. Someone asks for a link by Slack or by email, and
// types its code here, or opens the link.
func (b *appBroker) usersSignInPage(slot string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		next := r.URL.Query().Get("next")
		if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") {
			next = "/"
		}
		if !b.usersOn() {
			http.Redirect(w, r, next, http.StatusSeeOther)
			return
		}
		nonce := mailRandom()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'nonce-"+nonce+"'; connect-src 'self'; form-action 'self'; frame-ancestors 'self'; base-uri 'none'")
		appUsersSignInTemplate.Execute(w, map[string]any{
			"What":    appBotName(b.team) + " (" + appAddressLabel(slot) + ")",
			"App":     appBotName(b.team),
			"Command": appSlashCommand(b.team),
			"Next":    next,
			"Nonce":   nonce,
		})
	}
}

var appUsersSignInTemplate = template.Must(template.New("sign-in").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Sign in to {{.App}}</title>
<style>
:root { color-scheme: light dark; --bg: #f6f6f6; --card: #fff; --line: #ddd; --text: #222; --muted: #666; --accent: #0067b8; --bad: #b3261e; }
@media (prefers-color-scheme: dark) { :root { --bg: #1f1f1f; --card: #181818; --line: #2b2b2b; --text: #e7e7e7; --muted: #9d9d9d; --accent: #3b9eff; --bad: #f2b8b5; } }
body { margin: 0; min-height: 100vh; display: grid; place-items: center; background: var(--bg); color: var(--text); font: 15px/1.5 system-ui, sans-serif; }
main { width: min(26rem, calc(100vw - 2rem)); box-sizing: border-box; padding: 1.75rem; background: var(--card); border: 1px solid var(--line); border-radius: 10px; }
h1 { font-size: 1.15rem; margin: 0 0 .5rem; }
p { margin: 0 0 1rem; }
label { display: block; font-weight: 600; margin-bottom: .35rem; }
input { box-sizing: border-box; width: 100%; font: inherit; padding: .5rem .65rem; border: 1px solid var(--line); border-radius: 6px; background: var(--bg); color: var(--text); margin-bottom: .75rem; }
.row { display: flex; gap: .5rem; flex-wrap: wrap; }
button { font: inherit; font-weight: 600; padding: .5rem 1rem; border-radius: 6px; border: 1px solid var(--accent); background: var(--accent); color: #fff; cursor: pointer; }
button.second { background: transparent; color: var(--accent); }
button:disabled { opacity: .6; cursor: default; }
ul { margin: 1.25rem 0 0; padding-left: 1.1rem; color: var(--muted); font-size: .875rem; }
#note { margin: .75rem 0 0; }
#note.bad { color: var(--bad); }
[hidden] { display: none !important; }
</style></head>
<body><main>
<h1>Sign in to {{.What}}</h1>
<p>This app needs to know who you are.</p>
<form id="ask">
<label for="email">Your work email</label>
<input id="email" type="email" autocomplete="email" required>
<div class="row"><button type="submit" data-via="slack">Send a link to my Slack</button><button type="submit" class="second" data-via="email">Send it by email</button></div>
</form>
<form id="code" hidden>
<label for="digits">Code from the message</label>
<input id="digits" inputmode="numeric" autocomplete="one-time-code" required>
<button type="submit">Sign in</button>
</form>
<p id="note" role="status"></p>
<ul>
<li>Or type <strong>{{.Command}}</strong> in Slack. You get your links in a DM.</li>
<li>The link and the code work once, for 15 minutes.</li>
<li>Not let in? Ask the app's owners.</li>
</ul>
</main>
<script nonce="{{.Nonce}}">
const next = {{.Next}};
const note = document.getElementById("note");
const ask = document.getElementById("ask"), code = document.getElementById("code");
let request = "", via = "slack";
function say(text, bad) { note.textContent = text; note.className = bad ? "bad" : ""; }
async function post(path, body) {
  const response = await fetch(path, {method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(body)});
  const answer = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(answer.error || "That didn't work. Try again.");
  return answer;
}
ask.addEventListener("submit", async (event) => {
  event.preventDefault();
  via = (event.submitter && event.submitter.dataset.via) || "slack";
  const buttons = ask.querySelectorAll("button");
  buttons.forEach((b) => b.disabled = true);
  try {
    const answer = await post("/__hi/api/email", {email: document.getElementById("email").value, via});
    request = answer.request;
    say(answer.text, false);
    code.hidden = false;
    document.getElementById("digits").focus();
  } catch (error) { say(error.message, true); }
  buttons.forEach((b) => b.disabled = false);
});
code.addEventListener("submit", async (event) => {
  event.preventDefault();
  try {
    const answer = await post("/__hi/api/email/code", {request, code: document.getElementById("digits").value.trim()});
    const target = new URL(answer.go, location.href), wanted = new URL(next, location.href);
    target.pathname = wanted.pathname;
    wanted.searchParams.forEach((value, name) => target.searchParams.set(name, value));
    target.hash = wanted.hash;
    location.href = target.href;
  } catch (error) { say(error.message, true); }
});
</script></body></html>
`))
