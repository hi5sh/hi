package cli

// The sign-in's rule for people and Slack user groups chosen by name: who
// needs an app, when that is neither its channel nor everybody
// (hi_app_users.md). An owner chooses them on the dev page, an admin with hi
// app users, and whoever promotes an app of the chat in its form.

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/slack-go/slack"
)

const (
	appUsersBookFresh = 10 * time.Minute
	appUsersChosenMax = 200
	appUsersFindMax   = 8
)

// appUsersPerson is someone chosen: their Slack account, and their name as
// it was then, for people to read.
type appUsersPerson struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// appUsersGroup is a Slack user group.
type appUsersGroup struct {
	Handle  string `json:"handle"`
	Name    string `json:"name"`
	Members int    `json:"members"`
}

// names says that a Slack account is one of the people chosen.
func (r *appUsersRule) names(id string) bool {
	return slices.ContainsFunc(r.People, func(one appUsersPerson) bool { return one.ID == id })
}

// chosenText names the groups and people, for people.
func (r *appUsersRule) chosenText() string {
	var all []string
	for _, handle := range r.Groups {
		all = append(all, "@"+handle)
	}
	for _, one := range r.People {
		all = append(all, firstNonEmpty(one.Name, one.ID))
	}
	return adminAnd(all)
}

// appUsersFound is someone, or a group, that can be chosen. Pick is what
// chooses it.
type appUsersFound struct {
	Pick string `json:"pick"` // a member's ID, or @handle
	Name string `json:"name"`
	Note string `json:"note,omitempty"`
}

// appUsersBook is a Slack workspace's people and user groups, to choose
// from. It asks Slack for all of them, and remembers them for a while.
type appUsersBook struct {
	people func() ([]adminSlackPerson, error)
	groups func() ([]appUsersGroup, error)

	mu      sync.Mutex
	at      time.Time
	all     []appUsersFound
	words   []string // what of each is searched, in all's order
	members map[string]string
}

var (
	appUsersBooks   = map[string]*appUsersBook{} // by the app
	appUsersBooksMu sync.Mutex
)

// appUsersBookOf is the workspace of an app's Slack app. Tests replace it.
var appUsersBookOf = func(app string) *appUsersBook {
	appUsersBooksMu.Lock()
	defer appUsersBooksMu.Unlock()
	if book := appUsersBooks[app]; book != nil {
		return book
	}
	token := func() (string, error) {
		secrets, err := loadAppSecrets(app)
		if err == nil && secrets.SlackBotToken == "" {
			err = errors.New("the app has no Slack app, so nobody can be chosen by name")
		}
		return secrets.SlackBotToken, err
	}
	book := &appUsersBook{
		people: func() ([]adminSlackPerson, error) {
			token, err := token()
			if err != nil {
				return nil, err
			}
			return adminSlackPeople(token)
		},
		groups: func() ([]appUsersGroup, error) {
			token, err := token()
			if err != nil {
				return nil, err
			}
			return appSlackGroups(token)
		},
	}
	appUsersBooks[app] = book
	return book
}

// appSlackGroups are a workspace's user groups; tests replace it.
var appSlackGroups = func(token string) ([]appUsersGroup, error) {
	groups, err := newSlackClient(token).GetUserGroups(slack.GetUserGroupsOptionIncludeUsers(true))
	if err != nil {
		return nil, err
	}
	var all []appUsersGroup
	for _, group := range groups {
		if group.Handle != "" && group.DateDelete == 0 {
			all = append(all, appUsersGroup{Handle: strings.ToLower(group.Handle), Name: group.Name, Members: len(group.Users)})
		}
	}
	return all, nil
}

// read asks Slack, unless it did a moment ago. The caller holds mu.
func (b *appUsersBook) read() error {
	if b.members != nil && time.Since(b.at) < appUsersBookFresh {
		return nil
	}
	people, err := b.people()
	if err != nil {
		if b.members != nil {
			return nil // what it said last
		}
		return fmt.Errorf("Slack didn't say who is there: %w", err)
	}
	// Without the scope for them, or a plan that has them, there are none.
	groups, _ := b.groups()
	b.all, b.words, b.members, b.at = nil, nil, map[string]string{}, time.Now()
	slices.SortFunc(groups, func(x, y appUsersGroup) int { return cmp.Compare(x.Handle, y.Handle) })
	for _, group := range groups {
		note := "1 person"
		if group.Members != 1 {
			note = fmt.Sprintf("%d people", group.Members)
		}
		b.all = append(b.all, appUsersFound{Pick: "@" + group.Handle, Name: "@" + group.Handle, Note: "group, " + note})
		b.words = append(b.words, strings.ToLower(group.Handle+" "+group.Name))
		b.members["@"+group.Handle] = group.Handle
	}
	for _, one := range people {
		name := firstNonEmpty(one.RealName, one.Name)
		b.all = append(b.all, appUsersFound{Pick: one.ID, Name: name, Note: one.Email})
		b.words = append(b.words, strings.ToLower(name+" "+one.Name+" "+one.Email))
		b.members[one.ID] = name
		if one.Email != "" {
			b.members[strings.ToLower(one.Email)] = one.ID
		}
	}
	return nil
}

// find are the first people and groups with these letters at the start of a
// word of their name, and then those with them anywhere.
func (b *appUsersBook) find(text string) ([]appUsersFound, error) {
	text = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(text), "@"))
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.read(); err != nil {
		return nil, err
	}
	first, then := []appUsersFound{}, []appUsersFound{}
	if text == "" {
		return first, nil
	}
	for i, words := range b.words {
		switch {
		case strings.Contains(" "+words, " "+text):
			first = append(first, b.all[i])
		case strings.Contains(words, text):
			then = append(then, b.all[i])
		}
	}
	first = append(first, then...)
	return first[:min(len(first), appUsersFindMax)], nil
}

// rule is the one for those chosen: members' IDs or emails, and groups as
// @handle, also with commas between them. Each must be in the workspace.
func (b *appUsersBook) rule(chosen []string) (*appUsersRule, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.read(); err != nil {
		return nil, err
	}
	rule := &appUsersRule{Who: appUsersChosen}
	for _, one := range strings.FieldsFunc(strings.Join(chosen, ","), func(r rune) bool { return r == ',' || r == ' ' }) {
		if strings.HasPrefix(one, "@") {
			handle, ok := b.members[strings.ToLower(one)]
			if !ok {
				return nil, fmt.Errorf("Slack has no user group %s", one)
			}
			if !slices.Contains(rule.Groups, handle) {
				rule.Groups = append(rule.Groups, handle)
			}
			continue
		}
		id := one
		if strings.Contains(one, "@") {
			id = b.members[strings.ToLower(one)]
		}
		name, ok := b.members[id]
		if !ok || !slackIDPattern.MatchString(id) {
			return nil, fmt.Errorf("nobody in Slack is %s: give an email, a member's ID, or a user group as @name", one)
		}
		if !rule.names(id) {
			rule.People = append(rule.People, appUsersPerson{ID: id, Name: name})
		}
	}
	switch n := len(rule.People) + len(rule.Groups); {
	case n == 0:
		return nil, errors.New("choose at least one person or Slack user group")
	case n > appUsersChosenMax:
		return nil, fmt.Errorf("%d are too many to choose one by one: take a Slack user group, or the app's channel", n)
	}
	return rule, nil
}
