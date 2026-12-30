package cli

// The door of an app's dev page (door.go): the app's tasks, workspaces and
// coders for a program with a key of an owner or a developer, at the page's
// address with mcp at its end.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func (b *appBroker) devDoors() doorBook { return doorBook{filepath.Join(appDir(b.team), "doors.json")} }

// devDoorMay are the tools of the dev page that make sense without a page.
var devDoorMay = map[string][]string{
	"look": nil, "open": {"work"}, "start": nil, "tell": nil, "news": nil, "answer": nil, "stop": nil, "change": nil, "ask_for": nil,
}

// devDoorOne are those of a key for one workspace.
var devDoorOne = map[string][]string{
	"look": {"work", "changes", "checks", "files", "file", "code"}, "start": {"conversation", "check"}, "tell": nil, "news": nil, "answer": nil, "stop": nil,
	"change": {"model"}, "ask_for": {"add", "finish", "discard"},
}

// doorLooks leaves the tools that change nothing.
func doorLooks(may map[string][]string) map[string][]string {
	looks := map[string][]string{}
	for _, name := range []string{"look", "open", "news"} {
		if whats, in := may[name]; in {
			looks[name] = whats
		}
	}
	return looks
}

// devSpaceKey is what a workspace is known by after the dev box restarts, when
// its number may be another's.
func devSpaceKey(space appDevSpace) string { return firstNonEmpty(space.Branch, space.Label) }

func (d *devTools) may() map[string][]string {
	if d.door == nil {
		return nil
	}
	may := devDoorMay
	if d.door.key.Of != "" {
		may = devDoorOne
	}
	if d.door.key.Looks {
		may = doorLooks(may)
	}
	return may
}

const devDoorAbout = `This is the dev page of the app %q in hi. An agent, called the coder, changes the app's code in a workspace of its own; there can be several, each with its coder. What is written down to do is a task. What the coders made goes on the preview, and from there it is published to production.
Give the work to a coder with tell or start: it has the code, and you don't. %s
`

// devDoor answers a program at the dev page.
func (b *appBroker) devDoor(w http.ResponseWriter, r *http.Request, page http.Handler) {
	doorServe(w, r, func(r *http.Request) bool { return appDevSameOrigin(b.team, r) }, b.devDoors(), &b.doorDesk, func(key doorKey) (mcpServer, error) {
		config, err := loadApp(b.team)
		if err != nil {
			return mcpServer{}, err
		}
		if !appBuilds(config, key.Person) {
			return mcpServer{}, errors.New("the person of this key isn't one of the app's owners and developers now")
		}
		start := "Begin with look."
		if key.Of != "" {
			start = fmt.Sprintf("This key is for one workspace, «%s».", key.OfName)
		}
		return mcpServer{
			name:  "hi-" + b.team,
			about: fmt.Sprintf(devDoorAbout, b.team, start) + fmt.Sprintf(doorRules, key.Label),
			tools: b.devDoorTools(key, page).tools(),
		}, nil
	})
}

func (b *appBroker) devDoorTools(key doorKey, page http.Handler) *devTools {
	use := &doorUse{desk: &b.doorDesk, key: key, tell: func(wish doorWish) {
		if b.channel == nil {
			return
		}
		text := fmt.Sprintf(":raised_hand: *%s* asks you to %s, in the %s app.", slackEscape(wish.From), slackEscape(wish.Words), appBotName(b.team))
		if link := appDevPageAt(b.team, "ask-"+wish.ID); link != "" {
			text += " Look at it, and press the button there: " + link
		}
		if _, _, err := b.channel.dm(key.Person, text); err != nil {
			fmt.Fprintf(os.Stderr, "hi: a DM about what a program asks for: %v\n", err)
		}
	}}
	d := &devTools{b: b, routes: page, person: appPersonKey{User: key.Person, Name: key.Label}, by: key.by(), here: func() string { return b.devDoorHere(use) }, changed: func() { b.doorDesk.changed(key.Person) }, door: use}
	d.page = d.atDoor
	return d
}

// devDoorHere is the workspace that a program works in.
func (b *appBroker) devDoorHere(use *doorUse) string {
	if use.key.Of == "" {
		return use.here()
	}
	spaces, _ := appDevSpacesCached(b.team)
	for _, space := range spaces {
		if devSpaceKey(space) == use.key.Of {
			return space.ID
		}
	}
	return ""
}

// atDoor does what the open page does for the voice.
func (d *devTools) atDoor(ctx context.Context, name string, args any) (string, error) {
	ask, _ := args.(map[string]any)
	switch name {
	case "open":
		id, _ := ask["id"].(string)
		if ask["what"] != "work" || id == "" {
			return "", nil
		}
		d.door.desk.set(d.door.key.ID, func(at *doorAt) { at.open = id })
		return d.lookWork(ctx, "")
	case "ask_for":
		return d.door.desk.ask(d.door.key, devWishWords(ask), ask, d.door.tell)
	}
	return "", errors.New("only the page does that")
}

// devWishWords say what the person is asked, after "asks you to".
func devWishWords(ask map[string]any) string {
	name := fmt.Sprintf("«%v»", ask["name"])
	switch ask["what"] {
	case "publish":
		return "publish the preview"
	case "add":
		return "add " + name + " to the preview"
	case "finish":
		return "finish " + name
	case "discard":
		return "throw away the work in " + name
	case "roll_back":
		return fmt.Sprintf("go back to version %v in production", ask["number"])
	}
	return fmt.Sprintf("let the dev box reach %v", ask["name"])
}

// doorNews is news for a program: it can wait, and hears what became of what
// it asked the person for. none is why there is no coder to tell of.
func (d *devTools) doorNews(ctx context.Context, id string, none error, wait int) (string, error) {
	d.door.waits(ctx, wait, func() bool {
		if none != nil {
			return false
		}
		view, err := d.b.devWatchChat(id)
		return err == nil && view.Agent.Running && view.Agent.Status == "working"
	})
	lines := d.door.desk.came(d.door.key.ID)
	if none != nil {
		if len(lines) == 0 {
			return "", none
		}
		return strings.Join(lines, "\n"), nil
	}
	view, err := d.b.devWatchChat(id)
	if err != nil {
		return "", err
	}
	return strings.Join(append(lines, talkCoderText(view)), "\n"), nil
}

// ---------------------------------------------------------------------------
// the page's side

func (b *appBroker) devDoorRoutes(mux *http.ServeMux, builder func(http.ResponseWriter, *http.Request) (appPersonKey, bool), reply func(http.ResponseWriter, int, any), failure func(http.ResponseWriter, int, error), decode func(http.ResponseWriter, *http.Request, any) bool) {
	mux.HandleFunc("GET "+appDevPagePrefix+"api/doors", func(w http.ResponseWriter, r *http.Request) {
		if person, ok := builder(w, r); ok {
			reply(w, http.StatusOK, map[string]any{"keys": b.devDoors().of(person.User), "url": appDevDoorURL(b.team), "app": b.team})
		}
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/doors", func(w http.ResponseWriter, r *http.Request) {
		var ask struct {
			Name      string `json:"name"`
			Lasts     string `json:"lasts"`
			Looks     bool   `json:"looks"`
			Workspace string `json:"workspace"`
			Called    string `json:"called"`
			Zone      string `json:"zone"`
		}
		person, ok := builder(w, r)
		if !ok || !decode(w, r, &ask) {
			return
		}
		of := ""
		if ask.Workspace != "" {
			spaces, _ := appDevSpacesCached(b.team)
			at := slices.IndexFunc(spaces, func(space appDevSpace) bool { return space.ID == ask.Workspace && devSpaceKey(space) != "" })
			if at < 0 {
				failure(w, http.StatusBadRequest, errors.New("this workspace isn't there now"))
				return
			}
			of = devSpaceKey(spaces[at])
		}
		secret, err := b.devDoors().add(doorKey{Name: ask.Name, Person: person.User, Label: person.Name, Of: of, OfName: clipRunes(ask.Called, 90), Looks: ask.Looks, Zone: ask.Zone}, ask.Lasts)
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{"key": secret})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/doors/end", func(w http.ResponseWriter, r *http.Request) {
		var ask struct {
			ID string `json:"id"`
		}
		person, ok := builder(w, r)
		if !ok || !decode(w, r, &ask) {
			return
		}
		if ask.ID == "" {
			failure(w, http.StatusBadRequest, errors.New("say which key"))
			return
		}
		if err := b.devDoors().drop(person.User, ask.ID); err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{})
	})
	mux.HandleFunc("POST "+appDevPagePrefix+"api/doors/wish", func(w http.ResponseWriter, r *http.Request) {
		var ask struct {
			ID    string `json:"id"`
			State string `json:"state"`
			Told  string `json:"told"`
		}
		person, ok := builder(w, r)
		if !ok || !decode(w, r, &ask) {
			return
		}
		if err := b.doorDesk.act(person.User, ask.ID, ask.State, ask.Told); err != nil {
			failure(w, http.StatusConflict, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{})
	})
}

// appDevDoorURL is where a program finds the tools. An address that needs a
// key of its own keeps it.
func appDevDoorURL(team string) string {
	page, ok := loadAppDevPage(team)
	if !ok || page.URL == "" {
		return ""
	}
	link, err := url.Parse(page.URL)
	if err != nil {
		return ""
	}
	link.Path, link.Fragment = appDevPagePrefix+"mcp", ""
	return link.String()
}
