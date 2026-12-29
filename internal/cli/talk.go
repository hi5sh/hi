package cli

// Talk (docs/specs/approved/hi_live.md): a person speaks with a chat or a
// dev session, and shows it their screen. This file is its settings, who
// may use it, and what it cost. talk_session.go is a talk, talk_places.go
// the chat's and the dev page's, and talk_cmd.go hi server talk.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// Who may talk. "" is nobody: an admin turns it on.
const (
	talkWhoAdmins = "admins" // the server's owner and admins, for trying it
	talkWhoAll    = "all"    // everyone who has the chat or the dev page
)

const (
	talkModelDefault = "google/gemini-live-1"
	// talkMostDefault is what a person may use on the dev pages, in dollars
	// a month. In the chat, the chat's own limits count.
	talkMostDefault = 40.0
)

// talkModels are the live models that take a screen, a function call, and a
// text while they run, through OpenRouter.
var talkModels = []struct{ ID, Name, To string }{
	{"google/gemini-live-1", "Gemini Live 1", "Google"},
	{"google/gemini-3.8-live", "Gemini 3.8 Live", "Google"},
	{"google/gemini-4-live", "Gemini 4 Live", "Google"},
}

// talkConfig is talk.json. No secret is in it.
type talkConfig struct {
	Who   string `json:"who,omitempty"`
	Model string `json:"model,omitempty"`
	// Most is the dollars a month for a person on the dev pages; nil is
	// hi's start value, and 0 no limit.
	Most  *float64  `json:"most,omitempty"`
	Since time.Time `json:"since,omitzero"`
	By    string    `json:"by,omitempty"`
}

func (c talkConfig) model() string { return firstNonEmpty(c.Model, talkModelDefault) }

func (c talkConfig) most() float64 {
	if c.Most != nil {
		return *c.Most
	}
	return talkMostDefault
}

// talkModelName is a model as people read it, and the company it is from.
func talkModelName(id string) (name, to string) {
	for _, m := range talkModels {
		if m.ID == id {
			return m.Name, m.To
		}
	}
	return id, "its maker"
}

// talkDir is in the server's own folder, so its backup takes it along; ""
// where there is no server.
func talkDir() string {
	dir, err := orgDirectory("")
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "talk")
}

func loadTalkConfig() talkConfig {
	var config talkConfig
	readJSONFile(filepath.Join(talkDir(), "talk.json"), &config)
	return config
}

func saveTalkConfig(config talkConfig) error {
	return writeJSONFile(filepath.Join(talkDir(), "talk.json"), config, 0o600)
}

// talkMay says whether someone may talk, by the rule as it is now.
func talkMay(config talkConfig, slackID, email string) bool {
	switch config.Who {
	case talkWhoAll:
		return true
	case talkWhoAdmins:
		admins, ok := loadAdminConfig()
		return ok && homeIsAdmin(admins, slackID, email)
	}
	return false
}

var errTalkOff = errors.New("Talk isn't on for you: an admin turns it on (Server → Chat → Talk)")

// ---------------------------------------------------------------------------
// what it cost

// talkUse is a piece of a talk. Never a word of it.
type talkUse struct {
	At time.Time `json:"at"`
	// Person is the chat's ID of them, or their Slack ID on a dev page.
	Person string `json:"person"`
	Name   string `json:"name,omitempty"`
	// Place is chat, or app:<name>.
	Place   string  `json:"place"`
	Model   string  `json:"model"`
	Seconds int     `json:"seconds"`
	USD     float64 `json:"usd"`
}

const talkPlaceChat = "chat"

func talkUsagePath(month string) string {
	return filepath.Join(talkDir(), "usage", month+".jsonl")
}

func talkUses(month time.Time) []talkUse {
	file, err := os.Open(talkUsagePath(chatMonth(month)))
	if err != nil {
		return nil
	}
	defer file.Close()
	var uses []talkUse
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		var use talkUse
		if json.Unmarshal(lines.Bytes(), &use) == nil {
			uses = append(uses, use)
		}
	}
	return uses
}

func talkNote(use talkUse) error {
	return chatAppendLine(talkUsagePath(chatMonth(use.At)), use)
}

// talkOver says why a person may not go on talking on a dev page this
// month: they used what they may.
func talkOver(config talkConfig, person string, now time.Time) error {
	most := config.most()
	if most <= 0 {
		return nil
	}
	spent := 0.0
	for _, use := range talkUses(now) {
		if use.Person == person && use.Place != talkPlaceChat {
			spent += use.USD
		}
	}
	if spent < most {
		return nil
	}
	return chatOverError{text: fmt.Sprintf("You have used %s of your %s for Talk this month. It is there again on %s, or when an admin raises the limit.", formatDollars(spent), formatDollars(most), chatNextMonth(now))}
}

// talkPersonUse is a person's month, in numbers: what an admin sees.
type talkPersonUse struct {
	Name    string  `json:"name"`
	Place   string  `json:"place"`
	Minutes int     `json:"minutes"`
	USD     float64 `json:"usd"`
	Last    string  `json:"last"`

	seconds int
}

func talkPeopleUse(uses []talkUse) []talkPersonUse {
	by := map[string]*talkPersonUse{}
	for _, use := range uses {
		key := use.Person + "\n" + use.Place
		one := by[key]
		if one == nil {
			one = &talkPersonUse{Place: use.Place}
			by[key] = one
		}
		one.Name = firstNonEmpty(use.Name, one.Name, use.Person)
		one.seconds += use.Seconds
		one.USD += use.USD
		one.Last = max(one.Last, use.At.UTC().Format(time.DateOnly))
	}
	list := []talkPersonUse{}
	for _, one := range by {
		one.Minutes = (one.seconds + 59) / 60
		list = append(list, *one)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].USD != list[j].USD {
			return list[i].USD > list[j].USD
		}
		return list[i].Name+list[i].Place < list[j].Name+list[j].Place
	})
	return list
}

// ---------------------------------------------------------------------------
// changing it

// talkChange is one change; nil leaves a thing as it is.
type talkChange struct {
	Who   *string `json:"who,omitempty"` // off, admins, all
	Model *string `json:"model,omitempty"`
	Most  *string `json:"most,omitempty"` // dollars, off, or default
}

func talkWhoWords(who string) string {
	switch who {
	case talkWhoAdmins:
		return "on for the server's owner and admins"
	case talkWhoAll:
		return "on for everyone who has the chat or a dev page"
	}
	return "off"
}

func talkDo(change talkChange, by string) (string, error) {
	if err := os.MkdirAll(talkDir(), 0o700); err != nil {
		return "", err
	}
	unlock, err := lockFile(filepath.Join(talkDir(), ".lock"))
	if err != nil {
		return "", err
	}
	defer unlock()
	config := loadTalkConfig()
	var said []string
	if change.Who != nil {
		who := *change.Who
		if who == "off" {
			who = ""
		}
		if !slices.Contains([]string{"", talkWhoAdmins, talkWhoAll}, who) {
			return "", errors.New("Talk is off, or on for admins or all")
		}
		config.Who, config.By, config.Since = who, by, time.Now().UTC()
		said = append(said, "Talk is "+talkWhoWords(who)+".")
	}
	if change.Model != nil {
		id := strings.TrimSpace(*change.Model)
		if id == "default" {
			id = ""
		}
		config.Model = id
		if name, to := talkModelName(config.model()); to == "its maker" {
			return "", fmt.Errorf("%q isn't a model Talk works with: %s", id, talkModelIDs())
		} else {
			said = append(said, "Talk uses "+name+", from "+to+", through OpenRouter.")
		}
	}
	if change.Most != nil {
		value, set, err := chatReadLimit(*change.Most)
		if err != nil {
			return "", err
		}
		if !set {
			value = nil
		}
		config.Most = value
		if most := config.most(); most > 0 {
			said = append(said, "On the dev pages, a person may talk for "+formatDollars(most)+" a month.")
		} else {
			said = append(said, "On the dev pages, Talk has no limit.")
		}
	}
	if len(said) == 0 {
		return "", errors.New("nothing to change")
	}
	return strings.Join(said, " "), saveTalkConfig(config)
}

func talkModelIDs() string {
	var ids []string
	for _, m := range talkModels {
		ids = append(ids, m.ID)
	}
	return strings.Join(ids, ", ")
}
