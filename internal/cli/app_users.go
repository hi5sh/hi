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
// Each address, Stage and production, has a rule of its own: no sign-in,
// or who may sign in: the people with a level in the app (owners,
// developers, contributors) alone, or they and the members of the app's
// Slack channel, or people and Slack user groups chosen by name
// (app_users_chosen.go), or the whole Slack workspace (not its guests). hi
// checks again as people use the app, so someone who leaves the channel or a
// group, or loses their level, is out within minutes.

import (
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/slack-go/slack"
)

// appUsers is the app's sign-in, a rule for each address; nil in
// team.json, or no rule for an address, is no sign-in there.
type appUsers struct {
	Preview    *appUsersRule `json:"preview,omitempty"`
	Production *appUsersRule `json:"production,omitempty"`
	// Channel and Groups were one rule for both addresses, in hi 2.6.297
	// to 2.6.299; appUsersRuleFor reads them.
	Channel bool     `json:"channel,omitempty"`
	Groups  []string `json:"groups,omitempty"`
}

// The rule groups, for chosen Slack user groups, was in hi 2.6.297 to
// 2.6.300 and is no more: one kept reads as team, the closest with a
// sign-in, as an owner has seen it since. chosen is the rule for groups now.

// appUsersRule is who may sign in at an address: the people with a level
// always, and with Who, more of the app's Slack.
type appUsersRule struct {
	Who string `json:"who"` // team, channel, chosen, or workspace
	// People and Groups are those of chosen: Slack members, and Slack user
	// groups' handles (sales, not @sales).
	People []appUsersPerson `json:"people,omitempty"`
	Groups []string         `json:"groups,omitempty"`
}

const (
	appUsersApp       = "team"      // the people with a level alone
	appUsersChannel   = "channel"   // and the app's Slack channel
	appUsersChosen    = "chosen"    // and the people and Slack user groups chosen
	appUsersWorkspace = "workspace" // and the Slack workspace's members
	appUsersOff       = "off"       // no sign-in, in the commands and the page
)

// appUsersRuleFor is an address's rule, or nil for no sign-in there.
func appUsersRuleFor(config appConfig, slot string) *appUsersRule {
	users := config.Users
	switch {
	case users == nil:
		return nil
	case users.Preview == nil && users.Production == nil:
		// hi 2.6.297's one rule, for both addresses.
		if users.Channel {
			return &appUsersRule{Who: appUsersChannel}
		}
		return &appUsersRule{Who: appUsersApp}
	case slot == appSlotProduction:
		return appUsersKnown(users.Production)
	}
	return appUsersKnown(users.Preview)
}

// appUsersKnown is a kept rule as hi has it now: one it no longer has,
// such as groups, is team.
func appUsersKnown(rule *appUsersRule) *appUsersRule {
	if rule == nil {
		return nil
	}
	switch rule.Who {
	case appUsersApp, appUsersChannel, appUsersChosen, appUsersWorkspace:
		return rule
	}
	return &appUsersRule{Who: appUsersApp}
}

// appSetUsersRule sets an address's rule, nil for no sign-in, keeping
// the other's.
func appSetUsersRule(config *appConfig, slot string, rule *appUsersRule) {
	preview, production := appUsersRuleFor(*config, appSlotPreview), appUsersRuleFor(*config, appSlotProduction)
	if slot == appSlotProduction {
		production = rule
	} else {
		preview = rule
	}
	config.Users = nil
	if preview != nil || production != nil {
		config.Users = &appUsers{Preview: preview, Production: production}
	}
}

// appParseUsersRule reads a rule as people give it: off, team, channel,
// workspace, or chosen with whom.
func appParseUsersRule(who string, chosen []string, book *appUsersBook) (*appUsersRule, error) {
	switch who {
	case appUsersOff:
		return nil, nil
	case appUsersApp, appUsersChannel, appUsersWorkspace:
		return &appUsersRule{Who: who}, nil
	case appUsersChosen:
		return book.rule(chosen)
	}
	return nil, fmt.Errorf("%q isn't who may sign in: off, team, channel, chosen, or workspace", who)
}

const (
	// appUsersSlackFresh is how long hi trusts what Slack said about the
	// channel's members and the user groups.
	appUsersSlackFresh = 5 * time.Minute
	// appUsersRetry is how soon hi asks Slack again after it failed.
	appUsersRetry = time.Minute
	// appUsersSlackStale is how long hi goes on with what Slack last said
	// while it can't ask again; after that, only the people with a level
	// get in until Slack answers.
	appUsersSlackStale = time.Hour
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
	// asking is held while Slack is asked, in place of mu: each relayed
	// request takes mu for team.json (usersConfig), and all of them
	// waited while Slack paged through a channel.
	asking sync.Mutex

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

	active map[string]appUsersActive // Slack member ID: whether their account is

	who map[string]appUsersSeen // key: who it is
}

type appUsersSeen struct {
	identity netExposeIdentity
	ok       bool
	at       time.Time
}

type appUsersActive struct {
	active, guest bool
	at            time.Time
}

// appUsersMemberSource is a Slack connection that lists a channel's
// member IDs alone, without asking about each person; the live one.
type appUsersMemberSource interface {
	memberIDs(channel string) ([]string, error)
}

func (l *liveAppChannel) memberIDs(channel string) ([]string, error) {
	var all []string
	cursor := ""
	for page := 0; page < 50; page++ {
		members, next, err := l.api.GetUsersInConversation(&slack.GetUsersInConversationParameters{ChannelID: channel, Cursor: cursor, Limit: 1000})
		if err != nil {
			return nil, err
		}
		all = append(all, members...)
		if next == "" {
			break
		}
		cursor = next
	}
	return all, nil
}

// appUsersActiveSource is a Slack connection that says whether a
// member's account is active (not deactivated, and not a bot), and
// whether it is a guest's.
type appUsersActiveSource interface {
	userActive(user string) (active, guest bool, err error)
}

func (l *liveAppChannel) userActive(user string) (bool, bool, error) {
	info, err := l.api.GetUserInfo(user)
	if err != nil {
		return false, false, err
	}
	return !info.Deleted && !info.IsBot, info.IsRestricted || info.IsUltraRestricted, nil
}

// appUsersGroupSource is a Slack connection that lists user groups: the
// live one, and tests' (usergroups:read).
type appUsersGroupSource interface {
	userGroups() (map[string][]string, error)
}

func (l *liveAppChannel) userGroups() (map[string][]string, error) {
	groups, err := l.api.GetUserGroups(slack.GetUserGroupsOptionIncludeUsers(true))
	if err != nil {
		return nil, err
	}
	all := map[string][]string{}
	for _, group := range groups {
		// date_delete is 0 for a group that is not deleted: JSONTime's
		// Time() makes that 1970, which isn't the zero time.
		if group.Handle != "" && group.DateDelete == 0 {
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
	config, err := loadApp(b.team)
	if err != nil {
		// Half written, or broken: keep what was there.
		return b.users.config, b.users.configOK
	}
	b.users.config, b.users.configOK, b.users.modified, b.users.size = config, true, info.ModTime(), info.Size()
	return config, true
}

// usersOn says whether an address has the app's sign-in.
func (b *appBroker) usersOn(slot string) bool {
	config, ok := b.usersConfig()
	return ok && appUsersRuleFor(config, slot) != nil
}

// inUsersChannel says whether a Slack member is in the app's channel, as
// Slack said within the last minutes.
func (b *appBroker) inUsersChannel(channel, user string) bool {
	if b.channel == nil || channel == "" {
		return false
	}
	b.users.asking.Lock()
	b.users.mu.Lock()
	now := time.Now()
	stale := b.users.channel != channel || now.Sub(b.users.membersAt) > appUsersSlackFresh
	ask := stale && now.Sub(b.users.membersFailed) > appUsersRetry
	b.users.mu.Unlock()
	if ask {
		list := b.channel.members
		if source, ok := b.channel.(appUsersMemberSource); ok {
			// The IDs alone: members asks Slack about each one, which a
			// big channel's limits don't allow. usersActive asks about
			// the one person instead.
			list = source.memberIDs
		}
		members, err := list(channel)
		b.users.mu.Lock()
		if err == nil {
			b.users.members, b.users.membersAt, b.users.channel = map[string]bool{}, now, channel
			for _, id := range members {
				b.users.members[id] = true
			}
		} else {
			b.users.membersFailed = now
		}
		b.users.mu.Unlock()
	}
	b.users.asking.Unlock()
	b.users.mu.Lock()
	defer b.users.mu.Unlock()
	return b.users.channel == channel && now.Sub(b.users.membersAt) < appUsersSlackStale && b.users.members[user]
}

// userGroups are the handles of the Slack user groups a member is in, as
// Slack said within the last minutes; none without usergroups:read.
func (b *appBroker) userGroups(user string) []string {
	source, ok := b.channel.(appUsersGroupSource)
	if !ok || user == "" {
		return nil
	}
	b.users.asking.Lock()
	b.users.mu.Lock()
	now := time.Now()
	ask := now.Sub(b.users.groupsAt) > appUsersSlackFresh && now.Sub(b.users.groupsFailed) > appUsersRetry
	b.users.mu.Unlock()
	if ask {
		groups, err := source.userGroups()
		b.users.mu.Lock()
		if err == nil {
			b.users.groups, b.users.groupsAt = groups, now
		} else {
			b.users.groupsFailed = now
		}
		b.users.mu.Unlock()
	}
	b.users.asking.Unlock()
	b.users.mu.Lock()
	defer b.users.mu.Unlock()
	if now.Sub(b.users.groupsAt) >= appUsersSlackStale {
		return nil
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
	secrets, err := loadAppSecrets(b.team)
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

// usersActive says whether a Slack member's account is active, and
// whether it is a guest's, as Slack said within the last minutes: someone
// deactivated may still be listed in a channel. A connection that can't
// say lets everyone through, and calls nobody a guest.
func (b *appBroker) usersActive(user string) (active, guest bool) {
	source, ok := b.channel.(appUsersActiveSource)
	if !ok {
		return true, false
	}
	now := time.Now()
	b.users.mu.Lock()
	seen, known := b.users.active[user]
	b.users.mu.Unlock()
	if known && now.Sub(seen.at) < appUsersSlackFresh {
		return seen.active, seen.guest
	}
	active, guest, err := source.userActive(user)
	if err != nil {
		// Slack didn't answer: what it said last, for a while.
		return known && now.Sub(seen.at) < appUsersSlackStale && seen.active, seen.guest
	}
	b.users.mu.Lock()
	if b.users.active == nil {
		b.users.active = map[string]appUsersActive{}
	}
	b.users.active[user] = appUsersActive{active: active, guest: guest, at: now}
	b.users.mu.Unlock()
	return active, guest
}

// appUsersIDs are every entry the app's lists, the channel, and the
// groups may have for someone: their email and their Slack member IDs.
func appUsersIDs(user string) []string {
	if person, ok := loadMachinePeople().person(user); ok {
		return person.ids()
	}
	return []string{user}
}

// appBestLevel is someone's level in the app, the highest of their
// entries' (their email's and each Slack account's).
func appBestLevel(config appConfig, user string) string {
	best := appLevelNone
	for _, id := range appUsersIDs(user) {
		switch level := appLevel(config, id); {
		case level == appLevelOwner:
			return level
		case level == appLevelDeveloper, level == appLevelContributor && best == appLevelNone:
			best = level
		}
	}
	return best
}

// usersLevel is someone's level in the app, the highest of their
// entries', or appLevelUser when an address's rule lets them in without
// one, or "" when it doesn't let them in. An address with no sign-in lets
// in only the people with a level, by this: the rest need no link.
func (b *appBroker) usersLevel(config appConfig, slot, user string) string {
	if best := appBestLevel(config, user); best != appLevelNone {
		return best
	}
	rule := appUsersRuleIn(config, slot)
	if rule == nil || rule.Who == appUsersApp {
		return ""
	}
	for _, id := range appUsersIDs(user) {
		if !slackIDPattern.MatchString(id) {
			continue
		}
		var in bool
		switch rule.Who {
		case appUsersChannel:
			in = b.inUsersChannel(config.Channel, id)
		case appUsersChosen:
			in = rule.names(id) || len(rule.Groups) > 0 && slices.ContainsFunc(b.userGroups(id), func(handle string) bool { return slices.Contains(rule.Groups, handle) })
		case appUsersWorkspace:
			// A member of the app's workspace: Slack knows them by this
			// ID, below.
			in = true
		}
		if !in {
			continue
		}
		if active, guest := b.usersActive(id); active && !(guest && rule.Who == appUsersWorkspace) {
			return appLevelUser
		}
	}
	return ""
}

// usersMay says whether an address's sign-in lets someone in: with a
// level, or as one of the app's users.
func (b *appBroker) usersMay(config appConfig, slot, user string) bool {
	return b.usersLevel(config, slot, user) != ""
}

// usersMayAny says whether someone may sign in at either address.
func (b *appBroker) usersMayAny(config appConfig, user string) bool {
	return b.usersMay(config, appSlotPreview, user) || b.usersMay(config, appSlotProduction, user)
}

// usersWho is the person a key lets in at an address now, for the relay:
// nobody for a key that ended, or whose person the address's rule no
// longer lets in.
func (b *appBroker) usersWho(slot, key string) (netExposeIdentity, bool) {
	now := time.Now()
	seenAs := slot + " " + key
	b.users.mu.Lock()
	if seen, ok := b.users.who[seenAs]; ok && now.Sub(seen.at) < appUsersWhoFresh {
		b.users.mu.Unlock()
		return seen.identity, seen.ok
	}
	b.users.mu.Unlock()
	config, ok := b.usersConfig()
	if !ok || appUsersRuleIn(config, slot) == nil {
		return netExposeIdentity{}, false
	}
	person, ok, _ := b.webUser(config, key)
	if !ok {
		return netExposeIdentity{}, false
	}
	level := b.usersLevel(config, slot, person.User)
	if level == "" {
		b.usersSeen(seenAs, netExposeIdentity{}, false, now)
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
	if identity.Email == "" {
		// The app knows people by their email: without one, nobody.
		b.mailLog("%s may use the %s app, but hi has no email for them: the Slack app needs users:read.email, or hi people link <email> %s", person.Name, b.team, person.User)
		b.usersSeen(seenAs, netExposeIdentity{}, false, now)
		return netExposeIdentity{}, false
	}
	b.usersSeen(seenAs, identity, true, now)
	return identity, true
}

// usersSeen keeps what usersWho found for a key, for the next requests:
// only keys hi made, so nobody fills it with made-up ones.
func (b *appBroker) usersSeen(key string, identity netExposeIdentity, ok bool, now time.Time) {
	b.users.mu.Lock()
	defer b.users.mu.Unlock()
	if b.users.who == nil {
		b.users.who = map[string]appUsersSeen{}
	}
	for old, seen := range b.users.who {
		if now.Sub(seen.at) >= appUsersWhoFresh {
			delete(b.users.who, old)
		}
	}
	b.users.who[key] = appUsersSeen{identity: identity, ok: ok, at: now}
}

// appUsersRuleText says who an address's rule lets in, for people.
func appUsersRuleText(rule *appUsersRule) string {
	if rule == nil {
		return "no sign-in: everyone who can reach it gets in, and the app isn't told who they are"
	}
	who := "owners, developers, and contributors"
	switch rule.Who {
	case appUsersChannel:
		who += ", and the members of the app's Slack channel"
	case appUsersChosen:
		who += ", and " + rule.chosenText()
	case appUsersWorkspace:
		who += ", and everyone in the app's Slack workspace (not its guests)"
	}
	return "sign-in, for " + who
}

// appUsersText says what each address does, for people.
func appUsersText(config appConfig) string {
	text := "Stage: " + appUsersRuleText(appUsersRuleFor(config, appSlotPreview)) + ". Production: " + appUsersRuleText(appUsersRuleFor(config, appSlotProduction)) + "."
	if entrances := appSignInEntrances(config); len(entrances) > 0 {
		text += " " + appEntrancesSignInText(entrances)
	}
	return text
}

// appEntrancesSignInText says what entrances with the sign-in gate do to
// the app's rule.
func appEntrancesSignInText(entrances []string) string {
	which := "entrance " + entrances[0]
	if len(entrances) > 1 {
		which = "entrances " + strings.Join(entrances, ", ")
	}
	return fmt.Sprintf("Through %s, people sign in anyway: where there is no sign-in, anyone in the app's Slack workspace gets in (an admin can let the app's setting decide there, with hi net entrance add <name> --listen <address:port> --gate app --allow <networks>).", which)
}

// appUsersSlot reads an address as people give it: stage (or preview),
// production, or both.
func appUsersSlot(text string) ([]string, bool) {
	switch text {
	case "stage", appSlotPreview:
		return []string{appSlotPreview}, true
	case appSlotProduction:
		return []string{appSlotProduction}, true
	case "both":
		return []string{appSlotPreview, appSlotProduction}, true
	}
	return nil, false
}

// appUsersCommand is hi app users <app> [stage|production|both off|team|channel|chosen <whom>|workspace],
// on the machine.
func appUsersCommand(args []string, stdout io.Writer) error {
	usage := usageError{"usage: hi app users <app> [stage|production|both off|team|channel|chosen <@group|email>,...|workspace]"}
	if len(args) == 0 || strings.HasPrefix(args[0], "-") || len(args) == 2 || len(args) > 2 && (len(args) > 3) != (args[2] == appUsersChosen) {
		return usage
	}
	config, err := loadApp(args[0])
	if err != nil {
		return err
	}
	if len(args) > 1 {
		slots, ok := appUsersSlot(args[1])
		if !ok {
			return usage
		}
		rule, err := appParseUsersRule(args[2], args[3:], appUsersBookOf(args[0]))
		if err != nil {
			return err
		}
		for _, slot := range slots {
			appSetUsersRule(&config, slot, rule)
		}
		if err := saveApp(config); err != nil {
			return err
		}
	}
	fmt.Fprintf(stdout, "The %s app's sign-in. %s\n", args[0], appUsersText(config))
	if len(args) > 1 && config.Users != nil {
		fmt.Fprintf(stdout, "It applies from the next request. People get their link with %s in Slack, or on the sign-in page, by Slack or email.\n", appSlashCommand(args[0]))
		if config.Public != nil && (config.Public.Production || config.Public.Preview) {
			fmt.Fprintln(stdout, "The app's public addresses don't sign in yet: they keep their link key, and the app gets no X-Hi-Email from them.")
		}
	}
	return nil
}

// usersWhoByEmail is who someone signing in with an email at an address
// is in the app: the entry of its lists that is theirs, as appWhoByEmail
// finds it, or their Slack account when the address's rule lets them in.
// who is "" when the address doesn't let them in.
func (b *appBroker) usersWhoByEmail(config appConfig, slot, email string) (who, name string) {
	who, name = appWhoByEmail(config, email)
	if who != "" || appUsersRuleIn(config, slot) == nil {
		return who, name
	}
	if person, ok := loadMachinePeople().person(email); ok {
		for _, id := range person.Slack {
			if b.usersMay(config, slot, id) {
				return id, firstNonEmpty(person.Name, name)
			}
		}
	}
	secrets, _ := loadAppSecrets(config.Name)
	if secrets.SlackBotToken == "" {
		return "", name
	}
	id, slackName := appSlackUserByEmail(secrets.SlackBotToken, email)
	if id == "" || !b.usersMay(config, slot, id) {
		return "", name
	}
	return id, firstNonEmpty(slackName, name)
}

// usersSignInPage is GET /__hi/sign-in: where the relay sends a page load
// without a sign-in. Someone asks for a link by Slack or by email, and
// types its code here, or opens the link.
func (b *appBroker) usersSignInPage(slot string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		next := appUsersNext(r.URL.Query().Get("next"))
		config, ok := b.usersConfig()
		if !ok || appUsersRuleIn(config, slot) == nil {
			http.Redirect(w, r, next, http.StatusSeeOther)
			return
		}
		// Signed in already, by the key's cookie for this path: on to the
		// page.
		if person, ok, _ := b.webUser(config, r.Header.Get(netExposeUserHeader)); ok && b.usersMay(config, slot, person.User) {
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, next, http.StatusSeeOther)
			return
		}
		// The dev page's Preview shows it in a frame.
		ancestors := append([]string{"'self'"}, appDevPageOrigins(b.team)...)
		nonce := mailRandom()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'nonce-"+nonce+"'; connect-src 'self'; form-action 'self'; frame-ancestors "+strings.Join(ancestors, " ")+"; base-uri 'none'")
		// "Send it by email" only when the machine sends email, and Slack's
		// button with the app's Slack: one of them always.
		_, email := loadMailSettings()
		appUsersSignInTemplate.Execute(w, map[string]any{
			"Email":   email,
			"Slack":   b.mailSlack() != nil || !email,
			"What":    appBotName(b.team) + " (" + appAddressLabel(slot) + ")",
			"App":     appBotName(b.team),
			"Command": appSlashCommand(b.team),
			"Next":    next,
			"Nonce":   nonce,
			"Out":     r.URL.Query().Has("out"),
		})
	}
}

// appUsersNext is where the sign-in goes on to: a page of this address,
// and never the sign-in's own pages.
func appUsersNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") ||
		strings.HasPrefix(next, netExposeSignInPath) || strings.HasPrefix(next, netExposeSignOutPath) {
		return "/"
	}
	// A browser drops tabs and line ends from an address, so "/\t/host"
	// is "//host" to it: another site. No path of an app has a control
	// character or a backslash in it.
	for _, r := range next {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return "/"
		}
	}
	// And it must still be a path on this site once parsed.
	if parsed, err := url.Parse(next); err != nil || parsed.Host != "" || parsed.Scheme != "" {
		return "/"
	}
	return next
}

// usersSignOut is /__hi/sign-out: this browser forgets the person's key,
// the app's cookie and hi's, and goes to the sign-in page. Other
// devices, and the links in their DM, keep working. A link from another
// site can't sign someone out.
func (b *appBroker) usersSignOut(slot string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			http.Error(w, "Sign out from the app's own page.", http.StatusForbidden)
			return
		}
		plain := r.Header.Get(netExposePlainHeader) != ""
		forget := func(name, path string) {
			http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: path, MaxAge: -1, Secure: !plain, HttpOnly: true})
		}
		forget(netExposeAppCookie, "/")
		for _, route := range appInternalHelper(b.team, slot).Routes {
			forget(netExposeUserCookie, route.Prefix)
		}
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, netExposeSignInPath+"?out=1", http.StatusSeeOther)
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
{{if .Out}}<p>You signed out. Sign in again here.</p>{{else}}<p>This app needs to know who you are.</p>{{end}}
<form id="ask">
<label for="email">Your work email</label>
<input id="email" type="email" autocomplete="email" required>
<div class="row">{{if .Slack}}<button type="submit" data-via="slack">Send a link to my Slack</button>{{end}}{{if .Email}}<button type="submit"{{if .Slack}} class="second"{{end}} data-via="email">Send it by email</button>{{end}}</div>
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
    // The key is the one hi just made: never one the page was sent with.
    wanted.searchParams.forEach((value, name) => { if (name !== "hi_user") target.searchParams.set(name, value); });
    target.hash = wanted.hash;
    location.href = target.href;
  } catch (error) { say(error.message, true); }
});
</script></body></html>
`))

// appUsersView is the dev page's Sign-in panel.
type appUsersView struct {
	Preview    appUsersPick `json:"preview"`
	Production appUsersPick `json:"production"`
	// Public says production or Stage is also on a public address, which
	// doesn't sign in yet.
	Public  bool   `json:"public,omitempty"`
	Command string `json:"command"`
	// Entrances are the app's entrances that ask for a sign-in whatever
	// the rule here (--gate signin): an address with no sign-in lets in
	// the Slack workspace's members through them.
	Entrances []string `json:"entrances,omitempty"`
}

// appUsersPick is an address's rule as the page shows it: who is off,
// team, channel, chosen, or workspace.
type appUsersPick struct {
	Who    string           `json:"who"`
	People []appUsersPerson `json:"people,omitempty"`
	Groups []string         `json:"groups,omitempty"`
}

func appUsersPickOf(rule *appUsersRule) appUsersPick {
	if rule == nil {
		return appUsersPick{Who: appUsersOff}
	}
	return appUsersPick{Who: rule.Who, People: rule.People, Groups: rule.Groups}
}

func (b *appBroker) usersView(config appConfig) appUsersView {
	view := appUsersView{Preview: appUsersPickOf(appUsersRuleFor(config, appSlotPreview)), Production: appUsersPickOf(appUsersRuleFor(config, appSlotProduction)),
		Command: appSlashCommand(b.team)}
	view.Public = config.Public != nil && (config.Public.Production || config.Public.Preview)
	view.Entrances = appSignInEntrances(config)
	return view
}

// devUsersRoutes are the dev page's Sign-in panel, the owners' alone
// (appDevDeveloperRoutes doesn't have them).
func (b *appBroker) devUsersRoutes(mux *http.ServeMux, builder func(http.ResponseWriter, *http.Request) (appPersonKey, bool),
	reply func(http.ResponseWriter, int, any), failure func(http.ResponseWriter, int, error)) {
	mux.HandleFunc("GET "+appDevPagePrefix+"api/signin", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		config, err := loadApp(b.team)
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, http.StatusOK, b.usersView(config))
	})
	// The people and Slack groups to choose from, by a part of a name.
	mux.HandleFunc("GET "+appDevPagePrefix+"api/signin/find", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		found, err := appUsersBookOf(b.team).find(r.URL.Query().Get("q"))
		if err != nil {
			failure(w, http.StatusBadGateway, err)
			return
		}
		reply(w, http.StatusOK, map[string]any{"found": found})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/signin", func(w http.ResponseWriter, r *http.Request) {
		person, ok := builder(w, r)
		if !ok {
			return
		}
		var request struct {
			Slot   string   `json:"slot"`
			Who    string   `json:"who"`
			Chosen []string `json:"chosen"`
		}
		if err := decodeBody(r, 64<<10, &request); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		if request.Slot != appSlotPreview && request.Slot != appSlotProduction {
			failure(w, http.StatusBadRequest, errors.New("say which address: preview or production"))
			return
		}
		rule, err := appParseUsersRule(request.Who, request.Chosen, appUsersBookOf(b.team))
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		config, err := loadApp(b.team)
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		was := appUsersRuleText(appUsersRuleFor(config, request.Slot))
		appSetUsersRule(&config, request.Slot, rule)
		if err := saveApp(config); err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		// Who gets in changes from the next request.
		b.users.mu.Lock()
		b.users.who = nil
		b.users.mu.Unlock()
		where := appAddressLabel(request.Slot)
		now := appUsersRuleText(rule)
		message := where + ": " + now + "."
		// The ops channel hears only of an address left open to everyone
		// who can reach it (hi_slack_one_ops_channel.md); the rest is
		// routine.
		if b.channel != nil && now != was && rule == nil {
			b.channel.post(config.opsChannel(), fmt.Sprintf(":shield: %s turned the %s app's sign-in off. %s: %s.", appMention(person.User), appBotName(b.team), where, now))
		}
		reply(w, http.StatusOK, map[string]any{"message": message, "view": b.usersView(config)})
	})
}
