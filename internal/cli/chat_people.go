package cli

// Who a person is in the chat (hi_chat.md, Signing in). A person has one
// record, which both their email and their Slack member ID lead to; what
// they keep is under the record's own number, so a new email address
// changes nothing.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/slack-go/slack"
)

// chatPerson is people/<id>/person.json.
type chatPerson struct {
	ID    string `json:"id"`
	Name  string `json:"name,omitempty"`
	Email string `json:"email,omitempty"`
	// Emails and Slack are every address and member ID that led here.
	Emails []string  `json:"emails,omitempty"`
	Slack  []string  `json:"slack,omitempty"`
	Added  time.Time `json:"added"`
	Seen   time.Time `json:"seen,omitzero"`
}

func chatPeopleDir() string           { return filepath.Join(chatDir(), "people") }
func chatPersonDir(id string) string  { return filepath.Join(chatPeopleDir(), id) }
func chatPersonPath(id string) string { return filepath.Join(chatPersonDir(id), "person.json") }
func newChatID() string               { return randomHex(16) }
func (p chatPerson) label() string    { return firstNonEmpty(p.Name, p.Email, p.ID) }
func (p chatPerson) slackID() string  { return firstOf(p.Slack) }
func firstOf(list []string) (s string) { // "" for none
	if len(list) > 0 {
		s = list[0]
	}
	return s
}

func loadChatPerson(id string) (chatPerson, bool) {
	var person chatPerson
	if !chatIDPattern.MatchString(id) || !readJSONFile(chatPersonPath(id), &person) || person.ID != id {
		return chatPerson{}, false
	}
	return person, true
}

// chatPeople are everyone who came to the chat, by name.
func chatPeople() []chatPerson {
	entries, _ := os.ReadDir(chatPeopleDir())
	people := []chatPerson{}
	for _, entry := range entries {
		if person, ok := loadChatPerson(entry.Name()); ok {
			people = append(people, person)
		}
	}
	sort.Slice(people, func(i, j int) bool {
		return strings.ToLower(people[i].label()) < strings.ToLower(people[j].label())
	})
	return people
}

// chatPeopleLock holds the people for a change.
func chatPeopleLock() (func(), error) {
	if err := os.MkdirAll(chatPeopleDir(), 0o700); err != nil {
		return nil, err
	}
	return lockFile(filepath.Join(chatPeopleDir(), ".lock"))
}

func saveChatPerson(person chatPerson) error {
	if err := os.MkdirAll(chatPersonDir(person.ID), 0o700); err != nil {
		return err
	}
	return writeJSONFile(chatPersonPath(person.ID), person, 0o600)
}

// changeChatPerson changes one person's record under the lock.
func changeChatPerson(id string, change func(*chatPerson) error) (chatPerson, error) {
	unlock, err := chatPeopleLock()
	if err != nil {
		return chatPerson{}, err
	}
	defer unlock()
	person, ok := loadChatPerson(id)
	if !ok {
		return chatPerson{}, errors.New("the chat doesn't know this person any more")
	}
	if err := change(&person); err != nil {
		return person, err
	}
	return person, saveChatPerson(person)
}

// chatPersonFor is the record of someone hi knows by an email, a Slack
// member ID, or both, made when it isn't there. The Slack ID finds them
// first: an email address can change, and can go to someone else later.
func chatPersonFor(email, slackID, name string) (chatPerson, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" && slackID == "" {
		return chatPerson{}, errors.New("a person has an email address or a Slack account")
	}
	unlock, err := chatPeopleLock()
	if err != nil {
		return chatPerson{}, err
	}
	defer unlock()
	people := chatPeople()
	find := func(is func(chatPerson) bool) int { return slices.IndexFunc(people, is) }
	i := -1
	if slackID != "" {
		i = find(func(p chatPerson) bool { return slices.Contains(p.Slack, slackID) })
	}
	if i < 0 && email != "" {
		// By email, but not someone whose own Slack account is another one:
		// the address was theirs, and is another person's now.
		i = find(func(p chatPerson) bool {
			return slices.Contains(p.Emails, email) && (slackID == "" || len(p.Slack) == 0)
		})
	}
	person := chatPerson{ID: newChatID(), Added: time.Now().UTC()}
	if i >= 0 {
		person = people[i]
	}
	before := person
	if slackID != "" && !slices.Contains(person.Slack, slackID) {
		person.Slack = append(slices.Clone(person.Slack), slackID)
	}
	if email != "" {
		person.Email = email
		if !slices.Contains(person.Emails, email) {
			person.Emails = append(slices.Clone(person.Emails), email)
		}
		// The address is theirs alone from now on.
		for _, other := range people {
			if other.ID != person.ID && slices.Contains(other.Emails, email) {
				other.Emails = slices.DeleteFunc(slices.Clone(other.Emails), func(e string) bool { return e == email })
				if other.Email == email {
					other.Email = firstOf(other.Emails)
				}
				if err := saveChatPerson(other); err != nil {
					return chatPerson{}, err
				}
			}
		}
	}
	if name != "" {
		person.Name = name
	}
	if i >= 0 && person.Name == before.Name && person.Email == before.Email && len(person.Slack) == len(before.Slack) && len(person.Emails) == len(before.Emails) {
		return person, nil
	}
	return person, saveChatPerson(person)
}

// ---------------------------------------------------------------------------
// who may come in

// chatKnown is someone at the door: who they are, before they have a
// record.
type chatKnown struct {
	Email, Slack, Name string
}

// chatSlack is the server's Slack app, as the chat asks it; tests
// replace it. nil without one.
type chatSlack interface {
	appUsersActiveSource
	appUsersMemberSource
	// byEmail and byID are a member's other half, and their name.
	byEmail(email string) (id, name string)
	byID(id string) (email, name string)
	dm(user, text string) (string, string, error)
	// askIn is a message in a channel with buttons, or none, and settleIn
	// changes it to one without. channelsOf are those that hi and someone
	// are both in.
	askIn(channel, text string, buttons []appSlackButton) (ts string, err error)
	settleIn(channel, ts, text string) error
	channelsOf(user string) ([]adminSlackChannel, error)
	// everyone and groups are who can be given an app, by name.
	everyone() ([]adminSlackPerson, error)
	groups() ([]appUsersGroup, error)
}

type liveChatSlack struct {
	*liveAppChannel
	token string
}

func (s liveChatSlack) byEmail(email string) (string, string) {
	return appSlackUserByEmail(s.token, email)
}
func (s liveChatSlack) askIn(channel, text string, buttons []appSlackButton) (string, error) {
	options := []slack.MsgOption{slack.MsgOptionText(text, false), slack.MsgOptionDisableLinkUnfurl()}
	if len(buttons) > 0 {
		options = append(options, slackButtonBlocks(text, buttons))
	}
	_, ts, err := s.api.PostMessage(channel, options...)
	return ts, err
}
func (s liveChatSlack) settleIn(channel, ts, text string) error {
	_, _, _, err := s.api.UpdateMessage(channel, ts, slack.MsgOptionText(text, false), slack.MsgOptionBlocks(slack.NewSectionBlock(slackText(text), nil, nil)))
	return err
}
func (s liveChatSlack) channelsOf(user string) ([]adminSlackChannel, error) {
	return adminSlackShared(s.token, user)
}
func (s liveChatSlack) everyone() ([]adminSlackPerson, error) { return adminSlackPeople(s.token) }
func (s liveChatSlack) groups() ([]appUsersGroup, error)      { return appSlackGroups(s.token) }
func (s liveChatSlack) byID(id string) (string, string)       { return appSlackUserEmail(s.token, id) }

var chatSlackNow = func() chatSlack {
	dir := adminOrgDir()
	if dir == "" {
		return nil
	}
	config, err := loadSlackConfig(dir)
	if err != nil || config == nil || config.Off || config.BotToken == "" {
		return nil
	}
	return liveChatSlack{newLiveAppChannel(config.BotToken), config.BotToken}
}

// chatDoor remembers what Slack said about people, for a few minutes: the
// chat asks at every request.
type chatDoor struct {
	mu      sync.Mutex
	seen    map[string]chatDoorSeen // by who, and the rule
	members map[string]bool
	of      string // the channel of members
	at      time.Time
}

type chatDoorSeen struct {
	ok bool
	at time.Time
}

// may says whether someone may use the chat, by the rule as it is now. It
// trusts Slack's last word for five minutes, and for an hour while Slack
// doesn't answer.
func (d *chatDoor) may(config chatConfig, who chatKnown) bool {
	key := config.who() + " " + config.Channel + " " + who.Slack + " " + strings.ToLower(who.Email)
	now := time.Now()
	d.mu.Lock()
	seen, known := d.seen[key]
	d.mu.Unlock()
	if known && now.Sub(seen.at) < appUsersSlackFresh {
		return seen.ok
	}
	ok, err := d.ask(config, who, now)
	if err != nil {
		return known && now.Sub(seen.at) < appUsersSlackStale && seen.ok
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.seen == nil || len(d.seen) > 10000 {
		d.seen = map[string]chatDoorSeen{}
	}
	d.seen[key] = chatDoorSeen{ok: ok, at: now}
	return ok
}

func (d *chatDoor) ask(config chatConfig, who chatKnown, now time.Time) (bool, error) {
	// The server's admins come in by every rule: they run it.
	if admins, ok := loadAdminConfig(); ok && homeIsAdmin(admins, who.Slack, who.Email) {
		return true, nil
	}
	if config.who() == chatWhoAdmins {
		return false, nil
	}
	if config.who() == chatWhoTeam {
		people := loadMachinePeople()
		return who.Slack != "" && people.find(who.Slack) >= 0 || who.Email != "" && people.find(who.Email) >= 0, nil
	}
	client := chatSlackNow()
	if client == nil || who.Slack == "" {
		return false, nil
	}
	active, guest, err := client.userActive(who.Slack)
	if err != nil || !active {
		return false, err
	}
	if config.who() == chatWhoWorkspace {
		return !guest, nil
	}
	d.mu.Lock()
	fresh := d.members != nil && d.of == config.Channel && now.Sub(d.at) < appUsersSlackFresh
	in := d.members[who.Slack]
	d.mu.Unlock()
	if fresh {
		return in, nil
	}
	ids, err := client.memberIDs(config.Channel)
	if err != nil {
		return false, err
	}
	members := map[string]bool{}
	for _, id := range ids {
		members[id] = true
	}
	d.mu.Lock()
	d.members, d.of, d.at = members, config.Channel, now
	d.mu.Unlock()
	return members[who.Slack], nil
}

// chatKnownByEmail and chatKnownBySlack fill in the other half: hi's own
// list of people first, then Slack.
func chatKnownByEmail(email string) chatKnown {
	who := chatKnown{Email: strings.ToLower(email)}
	if client := chatSlackNow(); client != nil {
		who.Slack, who.Name = client.byEmail(who.Email)
	}
	if person, ok := loadMachinePeople().person(who.Email); ok {
		who.Name = firstNonEmpty(who.Name, person.Name)
		who.Slack = firstNonEmpty(who.Slack, firstOf(person.Slack))
	}
	return who
}

func chatKnownBySlack(id string) chatKnown {
	who := chatKnown{Slack: id}
	if client := chatSlackNow(); client != nil {
		who.Email, who.Name = client.byID(id)
	}
	if person, ok := loadMachinePeople().person(id); ok {
		who.Email, who.Name = firstNonEmpty(who.Email, person.Email), firstNonEmpty(who.Name, person.Name)
	}
	return who
}

// chatRemovePerson deletes a person and everything of theirs.
func chatRemovePerson(id string) error {
	if !chatIDPattern.MatchString(id) {
		return errors.New("that isn't a person's number")
	}
	unlock, err := chatPeopleLock()
	if err != nil {
		return err
	}
	defer unlock()
	if err := os.RemoveAll(chatPersonDir(id)); err != nil {
		return err
	}
	if err := errors.Join(chatDropKeys(id), chatDoors().drop(id, ""), chatDropApps(id)); err != nil {
		return err
	}
	return chatEndSessions(id, "")
}

// chatFindPerson is a person by their email, Slack ID, name, or number, as
// an admin types it.
func chatFindPerson(text string) (chatPerson, error) {
	text = strings.TrimSpace(strings.Trim(strings.TrimSpace(text), "<@>"))
	var found []chatPerson
	for _, person := range chatPeople() {
		if person.ID == text || slices.Contains(person.Emails, strings.ToLower(text)) || slices.Contains(person.Slack, text) {
			return person, nil
		}
		if strings.EqualFold(person.Name, text) {
			found = append(found, person)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return chatPerson{}, fmt.Errorf("nobody called %q has been in the chat", text)
	}
	return chatPerson{}, fmt.Errorf("%d people are called %q: give an email address", len(found), text)
}

// chatDeleteAll deletes everything a person keeps, and not who they are.
func chatDeleteAll(id string) error {
	unlock, err := chatItemLock(id)
	if err != nil {
		return err
	}
	defer unlock()
	return os.RemoveAll(filepath.Join(chatPersonDir(id), "items"))
}
