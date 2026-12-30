package cli

// Who may open the app, and who works on it: the dev page's Sign-in and Users,
// for the person's voice. It looks them up here, and ask_for puts a change
// before the person: what it is now, and what it becomes. The page changes it
// when they press, or tell the voice to (talk_asks.go). Another program gets
// none of this (door_dev.go).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

var (
	devWhoLooks = []toolWhat{{"sign_in", "who may open Stage and production"}, {"users", "the app's owners, developers and contributors, and who else is in its Slack channel"}}
	devWhoAsks  = []toolWhat{
		{"sign_in", "who may open an address of the app, with stage, production or both as name, and to, and people"},
		{"user_level", "make somebody a developer or a contributor of the app, or take that away, with the person as name, and to"},
	}
)

// devWhoArgs are what ask_for takes for them.
func devWhoArgs(args map[string]any) {
	args["name"] = chatText("A version's number, a site, an address (stage, production or both), or a person's name")
	args["to"] = chatText("For user_level: developer, contributor or none. For sign_in: off (no sign-in, everyone who can reach it gets in), team (owners, developers and contributors alone), channel (they and the app's Slack channel), workspace (they and the whole Slack workspace), chosen (they and just those in people), add or remove (those in people come to those chosen, or go)")
	args["people"] = chatText("For sign_in with chosen, add or remove: the names of people, and of Slack groups as @name, with commas between them")
}

// toolList is some names: with commas between them, or as a list.
type toolList []string

func (l *toolList) UnmarshalJSON(data []byte) error {
	var text string
	if json.Unmarshal(data, &text) != nil {
		var list []string
		if err := json.Unmarshal(data, &list); err != nil {
			return err
		}
		text = strings.Join(list, ",")
	}
	*l = nil
	for _, name := range strings.Split(text, ",") {
		if name = strings.TrimSpace(name); name != "" {
			*l = append(*l, name)
		}
	}
	return nil
}

// toolPerson is toolFind for people: somebody whose name is only like the one
// said is told of, and not taken.
func toolPerson(said string, names []string) (int, error) {
	i, err := toolFind("person", said, names)
	if err != nil {
		return -1, err
	}
	if has := toolWords(names[i]); slices.ContainsFunc(toolWords(said), func(word string) bool { return !slices.Contains(has, word) }) && !strings.EqualFold(said, names[i]) {
		return -1, fmt.Errorf("nobody is called just %q. The nearest is «%s»: ask the person if they mean them", clipRunes(said, 80), names[i])
	}
	return i, nil
}

// ---------------------------------------------------------------------------
// look

func (d *devTools) lookWho(ctx context.Context, what string) (string, error) {
	if d.door != nil {
		return "", errors.New("who may get in, a program doesn't see: the person looks on the page")
	}
	if what == "sign_in" {
		var view appUsersView
		if err := d.ask(ctx, http.MethodGet, "signin", nil, &view); err != nil {
			return "", err
		}
		return toolLines([]string{"Stage: " + view.Preview.words() + ".", "Production: " + view.Production.words() + ".", devSignInNote(view)}, 3), nil
	}
	var view appDevPeopleView
	if err := d.ask(ctx, http.MethodGet, "people", nil, &view); err != nil {
		return "", err
	}
	names, lines := devPeopleNames(view.People), []string{}
	for _, level := range [][2]string{{appLevelOwner, "Owners"}, {appLevelDeveloper, "Developers"}, {appLevelContributor, "Contributors"}, {appLevelNone, "In the app's Slack channel, without a level"}} {
		has := []string{}
		for i, person := range view.People {
			if person.Level == level[0] {
				has = append(has, names[i])
			}
		}
		if len(has) > 0 {
			lines = append(lines, level[1]+": "+toolNames(has, 40)+".")
		}
	}
	if view.ChannelError != "" {
		lines = append(lines, view.ChannelError+".")
	}
	return strings.Join(lines, "\n"), nil
}

// words say who gets in, as the commands and the ops channel do.
func (p appUsersPick) words() string {
	if p.Who == appUsersOff {
		return appUsersRuleText(nil)
	}
	return appUsersRuleText(&appUsersRule{Who: p.Who, People: p.People, Groups: p.Groups})
}

// devSignInNote is what holds beside the two rules.
func devSignInNote(view appUsersView) string {
	notes := []string{}
	if view.Public {
		notes = append(notes, "The app also has a public address, which asks for no sign-in.")
	}
	if len(view.Entrances) > 0 {
		notes = append(notes, "Through the machine's own address ("+strings.Join(view.Entrances, ", ")+") people sign in anyway: where there is no sign-in, anyone in the app's Slack workspace gets in there.")
	}
	return strings.Join(notes, " ")
}

// devPeopleNames are people's names, with the ID beside those that two have.
func devPeopleNames(people []appDevPerson) []string {
	times, names := map[string]int{}, []string{}
	for _, person := range people {
		times[strings.ToLower(person.Name)]++
	}
	for _, person := range people {
		name := person.Name
		if times[strings.ToLower(name)] > 1 {
			name += " (" + person.ID + ")"
		}
		names = append(names, name)
	}
	return names
}

// ---------------------------------------------------------------------------
// ask_for

// devWhoWish is the change that the page asks the person about.
func (d *devTools) devWhoWish(ctx context.Context, ask toolAsk) (map[string]any, error) {
	if d.door != nil {
		return nil, errors.New("who may get in, a program can't ask for: the person changes it on the page")
	}
	if ask.What == "user_level" {
		return d.levelWish(ctx, string(ask.Name), string(ask.To))
	}
	return d.signInWish(ctx, string(ask.Name), strings.ToLower(string(ask.To)), ask.People)
}

func (d *devTools) levelWish(ctx context.Context, name, to string) (map[string]any, error) {
	level := appParseLevel(to)
	switch level {
	case "no", "nothing", "remove", "user":
		level = appLevelNone
	case appLevelOwner:
		return nil, errors.New("an admin of the machine changes the owners, on the admin page: nobody does it here")
	case appLevelDeveloper, appLevelContributor, appLevelNone:
	default:
		return nil, errors.New("say what they become: developer, contributor or none")
	}
	var view appDevPeopleView
	if err := d.ask(ctx, http.MethodGet, "people", nil, &view); err != nil {
		return nil, err
	}
	names := devPeopleNames(view.People)
	i, err := toolPerson(name, names)
	if err != nil {
		return nil, fmt.Errorf("%w. Only those with a level and those in the app's Slack channel are here", err)
	}
	person := view.People[i]
	switch person.Level {
	case appLevelOwner:
		return nil, fmt.Errorf("«%s» is an owner, and an admin of the machine changes the owners, on the admin page", names[i])
	case level:
		return nil, fmt.Errorf("«%s» is that already", names[i])
	}
	return map[string]any{"id": person.ID, "name": names[i], "level": person.Level, "to": level, "data": view.PreviewData}, nil
}

// devAddressWish is what an address becomes. The page sends Who and Chosen, and
// shows Now and Then.
type devAddressWish struct {
	Slot   string   `json:"slot"`
	Label  string   `json:"label"`
	Now    string   `json:"now"`
	Then   string   `json:"then"`
	Who    string   `json:"who"`
	Chosen []string `json:"chosen"`
}

func (d *devTools) signInWish(ctx context.Context, name, to string, people []string) (map[string]any, error) {
	var slots []string
	words := toolWords(name)
	has := func(any ...string) bool {
		return slices.ContainsFunc(any, func(word string) bool { return slices.Contains(words, word) })
	}
	if has("stage", "staging", "preview", "both", "all") {
		slots = append(slots, appSlotPreview)
	}
	if has("production", "prod", "live", "both", "all") {
		slots = append(slots, appSlotProduction)
	}
	if len(slots) == 0 {
		return nil, errors.New("say which address: stage, production or both")
	}
	named := slices.Contains([]string{appUsersChosen, "add", "remove"}, to)
	switch {
	case named && len(people) == 0:
		return nil, errors.New("say who, with people")
	case !named && !slices.Contains([]string{appUsersOff, appUsersApp, appUsersChannel, appUsersWorkspace}, to):
		return nil, errors.New("say who may open it, with to: off, team, channel, workspace, chosen, add or remove")
	case !named && len(people) > 0:
		return nil, errors.New("people go with chosen, add or remove")
	}
	var view appUsersView
	if err := d.ask(ctx, http.MethodGet, "signin", nil, &view); err != nil {
		return nil, err
	}
	var said appUsersPick // those named, for chosen and add
	if named && to != "remove" {
		for _, one := range people {
			found, err := d.signInPerson(ctx, one)
			if err != nil {
				return nil, err
			}
			said = said.with(found)
		}
	}
	addresses, same := []devAddressWish{}, []string{}
	for _, slot := range slots {
		was, label := view.Preview, appAddressLabel(slot)
		if slot == appSlotProduction {
			was = view.Production
		}
		next := appUsersPick{Who: to}
		switch to {
		case appUsersChosen:
			next.People, next.Groups = said.People, said.Groups
		case "add", "remove":
			if was.Who != appUsersChosen {
				return nil, fmt.Errorf("%s has no list of people: it has %s. A list would come in place of that. Ask the person if they want that, and then take chosen", label, was.words())
			}
			next = appUsersPick{Who: appUsersChosen, People: slices.Clone(was.People), Groups: slices.Clone(was.Groups)}
			if to == "add" {
				for _, one := range said.found() {
					next = next.with(one)
				}
				break
			}
			for _, one := range people {
				left := next.found()
				names := []string{}
				for _, has := range left {
					names = append(names, has.Name)
				}
				i, err := toolPerson(one, names)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", label, err)
				}
				next = appUsersPick{Who: appUsersChosen}
				for _, stays := range slices.Delete(left, i, i+1) {
					next = next.with(stays)
				}
			}
			if len(next.found()) == 0 {
				return nil, fmt.Errorf("then nobody would be left in the list for %s: ask the person who is to open it instead", label)
			}
		}
		if next.words() == was.words() {
			same = append(same, label+" is that already: "+was.words())
			continue
		}
		picks := []string{}
		for _, one := range next.found() {
			picks = append(picks, one.Pick)
		}
		addresses = append(addresses, devAddressWish{Slot: slot, Label: label, Now: appCapitalize(was.words()), Then: appCapitalize(next.words()), Who: next.Who, Chosen: picks})
	}
	if len(addresses) == 0 {
		return nil, errors.New(strings.Join(same, ". "))
	}
	return map[string]any{"addresses": addresses, "note": devSignInNote(view)}, nil
}

// signInPerson is a person or a Slack group of the workspace, by the name.
func (d *devTools) signInPerson(ctx context.Context, said string) (appUsersFound, error) {
	find := func(text string) ([]appUsersFound, []string, error) {
		var got struct {
			Found []appUsersFound `json:"found"`
		}
		err := d.ask(ctx, http.MethodGet, "signin/find?q="+url.QueryEscape(text), nil, &got)
		names := []string{}
		for _, one := range got.Found {
			names = append(names, strings.TrimSpace(one.Name+" ("+one.Note)+")") // two may have one name
		}
		return got.Found, names, err
	}
	found, names, err := find(said)
	if err != nil {
		return appUsersFound{}, err
	}
	if len(found) > 0 {
		i, err := toolPerson(said, names)
		if err != nil {
			return appUsersFound{}, err
		}
		return found[i], nil
	}
	// Heard wrong, maybe: who has a part of the name.
	var near []string
	for _, word := range toolWords(said) {
		if len([]rune(word)) < 3 {
			continue
		}
		_, names, err := find(word)
		if err != nil {
			return appUsersFound{}, err
		}
		for _, name := range names {
			if !slices.Contains(near, name) {
				near = append(near, name)
			}
		}
	}
	if len(near) > 0 {
		return appUsersFound{}, fmt.Errorf("nobody in Slack is called %q. Near it are %s: ask the person if they mean one of them", clipRunes(said, 80), toolNames(near, 6))
	}
	return appUsersFound{}, fmt.Errorf("nobody in Slack, and no Slack group, is called %q: ask the person how it is written", clipRunes(said, 80))
}

// found are those chosen, groups first, as the page sends them.
func (p appUsersPick) found() []appUsersFound {
	all := []appUsersFound{}
	for _, handle := range p.Groups {
		all = append(all, appUsersFound{Pick: "@" + handle, Name: "@" + handle})
	}
	for _, one := range p.People {
		all = append(all, appUsersFound{Pick: one.ID, Name: firstNonEmpty(one.Name, one.ID)})
	}
	return all
}

// with is the pick with one more chosen.
func (p appUsersPick) with(one appUsersFound) appUsersPick {
	if handle, group := strings.CutPrefix(one.Pick, "@"); group {
		if !slices.Contains(p.Groups, handle) {
			p.Groups = append(p.Groups, handle)
		}
	} else if !slices.ContainsFunc(p.People, func(has appUsersPerson) bool { return has.ID == one.Pick }) {
		p.People = append(p.People, appUsersPerson{ID: one.Pick, Name: one.Name})
	}
	return p
}
