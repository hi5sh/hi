package cli

// Build all on the board (docs/specs/approved/hi_app_dev_canvas.md,
// release 4): the page makes a task of each part and says which parts go
// to one agent; hi starts them, appCanvasAgents at a time, and the rest
// when their turn comes, with the page closed or not. What waits is in
// dev-canvas-build.json, in the app's folder, so a restart loses nothing.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// appCanvasAgents is how many agents a Build all has at work at once
// (canvas.js has the same, and a test compares them).
const appCanvasAgents = 3

// appCanvasBuildEvery is how often hi looks whose turn it is, and
// appCanvasBuildIdle how long an agent has nothing to do before its turn
// is over: between two steps it is idle for a moment. Tests make them
// short.
var (
	appCanvasBuildEvery = 15 * time.Second
	appCanvasBuildIdle  = 75 * time.Second
)

// appCanvasItem is a part to build, and its task.
type appCanvasItem struct {
	Part string `json:"part"`
	Task int    `json:"task"`
}

// appCanvasGroup is what one agent builds, in order.
type appCanvasGroup struct {
	ID    string          `json:"id"`
	Items []appCanvasItem `json:"items"`
	// Joined are all the parts joined to these: a part drawn to them later
	// goes to the same agent.
	Joined []string `json:"joined,omitempty"`
	// Own is a workspace of its own; else Branch, or Work when it is empty.
	Own    bool      `json:"own,omitempty"`
	Branch string    `json:"branch,omitempty"`
	Agent  string    `json:"agent,omitempty"`
	By     string    `json:"by"`
	User   string    `json:"user,omitempty"`
	At     time.Time `json:"at"`
	// Now starts it whatever else runs: someone asked for this one.
	Now      bool      `json:"now,omitempty"`
	Starting time.Time `json:"starting,omitzero"`
	Started  time.Time `json:"started,omitzero"`
	Idle     time.Time `json:"idle,omitzero"` // since when its agent does nothing
	Error    string    `json:"error,omitempty"`
}

func (g *appCanvasGroup) waits() bool { return g.Started.IsZero() && g.Error == "" }

func (g *appCanvasGroup) has(part string) bool {
	return slices.ContainsFunc(g.Items, func(item appCanvasItem) bool { return item.Part == part })
}

func appCanvasBuildPath(team string) string {
	return filepath.Join(appDir(team), "dev-canvas-build.json")
}

// loadAppCanvasBuild reads what waits. A damaged file is an empty one: the
// tasks are there, and Build starts them again.
func loadAppCanvasBuild(team string) []*appCanvasGroup {
	var groups []*appCanvasGroup
	if data, err := os.ReadFile(appCanvasBuildPath(team)); err != nil || json.Unmarshal(data, &groups) != nil {
		return nil
	}
	return slices.DeleteFunc(groups, func(g *appCanvasGroup) bool { return g == nil })
}

// changeAppCanvasBuild changes what waits, one writer at a time.
func changeAppCanvasBuild(team string, change func([]*appCanvasGroup) ([]*appCanvasGroup, error)) error {
	unlock, err := lockFile(appCanvasBuildPath(team) + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	groups, err := change(loadAppCanvasBuild(team))
	if err != nil {
		return err
	}
	if len(groups) == 0 {
		if err := os.Remove(appCanvasBuildPath(team)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return writeJSONFile(appCanvasBuildPath(team), groups, 0o600)
}

// appCanvasBuildRequest is Build on the page: the groups to start, or the
// parts not to build after all.
type appCanvasBuildRequest struct {
	Groups []appCanvasGroup `json:"groups,omitempty"`
	Stop   []string         `json:"stop,omitempty"`
}

// queueBuild takes groups into what waits.
func (b *appBroker) queueBuild(request appCanvasBuildRequest, by, user string, now time.Time) error {
	if len(request.Groups) > appCanvasMaxParts || len(request.Stop) > appCanvasMaxParts {
		return fmt.Errorf("build %d parts at most at once", appCanvasMaxParts)
	}
	for _, group := range request.Groups {
		if len(group.Items) == 0 || len(group.Items) > appCanvasMaxParts || len(group.Joined) > appCanvasMaxParts || len(group.Branch) > 200 {
			return errors.New("say which parts to build")
		}
		for _, item := range group.Items {
			if !appCanvasID.MatchString(item.Part) || item.Task <= 0 {
				return errors.New("say which part to build, and its task")
			}
		}
		if err := appDevAgentOK(b.team, firstNonEmpty(group.Agent, "claude"), false); err != nil {
			return err
		}
	}
	return changeAppCanvasBuild(b.team, func(groups []*appCanvasGroup) ([]*appCanvasGroup, error) {
		var refused error
		// takeOut takes parts out of what waits. One that starts now has its
		// agent already: it is stopped there, not here.
		takeOut := func(parts []string) {
			for _, g := range groups {
				if !g.Started.IsZero() {
					continue
				}
				if !g.Starting.IsZero() {
					for _, part := range parts {
						if g.has(part) {
							refused = errors.New("hi starts it at this moment. Stop its agent in its chat")
						}
					}
					continue
				}
				g.Items = slices.DeleteFunc(g.Items, func(item appCanvasItem) bool { return slices.Contains(parts, item.Part) })
			}
			groups = slices.DeleteFunc(groups, func(g *appCanvasGroup) bool { return len(g.Items) == 0 })
		}
		takeOut(request.Stop)
		if refused != nil {
			return nil, refused
		}
		for i := range request.Groups {
			group := request.Groups[i]
			var parts []string
			for _, item := range group.Items {
				parts = append(parts, item.Part)
			}
			takeOut(parts)
			if refused != nil {
				refused = nil // it starts already: nothing more to do for it
				continue
			}
			group.ID = strconv.FormatInt(now.UnixNano()+int64(i), 36)
			group.By, group.User, group.At = by, user, now.UTC()
			group.Starting, group.Started, group.Idle, group.Error = time.Time{}, time.Time{}, time.Time{}, ""
			group.Agent = firstNonEmpty(group.Agent, "claude")
			into := (*appCanvasGroup)(nil)
			for _, g := range groups {
				if !g.waits() || !g.Starting.IsZero() || group.Now || group.Own {
					continue
				}
				if slices.ContainsFunc(g.Items, func(item appCanvasItem) bool { return slices.Contains(group.Joined, item.Part) }) {
					into = g // joined to parts that wait: the same agent builds it, after them
				}
			}
			if into != nil {
				into.Items = append(into.Items, group.Items...)
				into.Joined = group.Joined
				continue
			}
			// Work is for one group at a time: another that isn't joined to it
			// gets a workspace of its own.
			if !group.Own && group.Branch == "" {
				for _, g := range groups {
					if g.waits() && !g.Own && (g.Branch == "" || g.Branch == appDevWorkBranch) {
						group.Own = true
					}
				}
			}
			groups = append(groups, &group)
		}
		return groups, nil
	})
}

// keepCanvasBuild starts what waits, as its turn comes, until done.
func (b *appBroker) keepCanvasBuild(done <-chan struct{}, stderr io.Writer) {
	ticker := time.NewTicker(appCanvasBuildEvery)
	defer ticker.Stop()
	for {
		b.canvasBuildNext(stderr)
		select {
		case <-done:
			return
		case <-ticker.C:
		}
	}
}

// canvasBuildNext starts every group whose turn it is.
func (b *appBroker) canvasBuildNext(stderr io.Writer) {
	b.devCanvasBuild.Lock()
	defer b.devCanvasBuild.Unlock()
	for {
		group, err := b.canvasBuildTurn(time.Now())
		if err != nil {
			fmt.Fprintf(stderr, "hi: what waits on the board: %v\n", err)
			return
		}
		if group == nil {
			return
		}
		branch, err := b.canvasBuildStart(*group)
		changeAppCanvasBuild(b.team, func(groups []*appCanvasGroup) ([]*appCanvasGroup, error) {
			for i, g := range groups {
				if g.ID != group.ID {
					continue
				}
				g.Starting = time.Time{}
				switch {
				case err != nil:
					g.Error = err.Error()
				case branch == "": // nothing of it was left to build
					return slices.Delete(groups, i, i+1), nil
				default:
					g.Started, g.Branch = time.Now().UTC(), branch
				}
				break
			}
			return groups, nil
		})
	}
}

// canvasBuildTurn is the next group to start, marked as starting, or nil.
// It forgets the started ones that are done. The caller holds
// devCanvasBuild, so a group marked before is one a restart cut off.
func (b *appBroker) canvasBuildTurn(now time.Time) (*appCanvasGroup, error) {
	if !slices.ContainsFunc(loadAppCanvasBuild(b.team), (*appCanvasGroup).waits) {
		return nil, nil // the usual case
	}
	appDevSpacesForget()
	spaces, err := appDevSpaces(b.team)
	if err != nil {
		return nil, nil // the dev box doesn't run: they wait for it
	}
	in := map[string]appDevSpace{}
	for _, space := range spaces {
		if space.Branch != "" {
			in[space.Branch] = space
		}
	}
	busy := func(space appDevSpace) bool { return space.Status == "working" || space.Status == "blocked" }
	var next *appCanvasGroup
	err = changeAppCanvasBuild(b.team, func(groups []*appCanvasGroup) ([]*appCanvasGroup, error) {
		running := 0
		groups = slices.DeleteFunc(groups, func(g *appCanvasGroup) bool {
			g.Starting = time.Time{}
			if g.Started.IsZero() {
				return false
			}
			space, ok := in[g.Branch]
			switch {
			case !ok && now.Sub(g.Started) > appCanvasBuildIdle:
				return true
			case !ok || busy(space):
				g.Idle = time.Time{}
			case g.Idle.IsZero():
				g.Idle = now.UTC()
			case now.Sub(g.Idle) >= appCanvasBuildIdle:
				return true
			}
			running++
			return false
		})
		for _, g := range groups {
			if !g.waits() {
				continue
			}
			// One whose agent runs already takes no other's turn.
			space, open := in[firstNonEmpty(g.Branch, appDevWorkBranch)]
			if g.Now || running < appCanvasAgents || !g.Own && open && space.Agent != "" {
				g.Starting = now.UTC()
				one := *g
				next = &one
				break
			}
		}
		return groups, nil
	})
	return next, err
}

// canvasBuildStart starts a group, and says on the board where its parts
// are built. The parts taken off the board meanwhile, and the tasks that
// are done or that someone started, are left out: branch is empty when
// nothing is left. So one a restart cut off starts nothing twice.
func (b *appBroker) canvasBuildStart(group appCanvasGroup) (branch string, err error) {
	config, err := loadApp(b.team)
	if err != nil {
		return "", err
	}
	board, err := loadAppCanvas(b.team)
	if err != nil {
		return "", err
	}
	spaces, sent := appDevSpacesNow(b.team), appDevSentTasks(b.team)
	var items []appCanvasItem
	var numbers []int
	for _, item := range group.Items {
		if board.Parts[item.Part] == nil {
			continue
		}
		shown, err := appTicketDo(b.team, appTicketRequest{Action: "show", Number: item.Task})
		if err != nil {
			return "", err
		}
		if shown.Ticket == nil || shown.Ticket.State == "closed" || appCanvasTaken(spaces, sent, item.Task) {
			continue
		}
		items, numbers = append(items, item), append(numbers, item.Task)
	}
	if len(items) == 0 {
		return "", nil
	}
	mark := func(items []appCanvasItem, branch string) error {
		_, _, err := changeAppCanvas(b.team, func(c *appCanvas) error {
			var ops []appCanvasOp
			for _, item := range items {
				ops = append(ops, appCanvasOp{Op: "task", ID: item.Part, N: item.Task, Branch: branch})
			}
			return c.apply(ops, group.By)
		})
		return err
	}
	workspace, opened := "", false
	for _, space := range spaces {
		if !group.Own && space.Branch == firstNonEmpty(group.Branch, appDevWorkBranch) && appDevTakesTasks(space) {
			workspace = space.ID
		}
	}
	// The workspace it was for is closed since: one of its own.
	if workspace == "" && group.Branch != "" && group.Branch != appDevWorkBranch {
		group.Own = true
	}
	if group.Own {
		branch, workspace, err = appDevStartPage(config, numbers[0], group.Agent, group.By)
		appDevStartedUser(b.team, branch, group.User)
		if branch == "" {
			return "", err
		}
		opened = true
		if markErr := mark(items, branch); markErr != nil {
			return branch, markErr
		}
		if err != nil { // the workspace is there, its agent isn't
			return branch, err
		}
		if numbers = numbers[1:]; len(numbers) > 0 {
			// The rest follow when its agent is there: before, hi would start
			// another in the same folder.
			b.awaitAgent(workspace, 40*time.Second)
		}
	}
	for some := range slices.Chunk(numbers, appDevCombineMax) {
		result, err := b.sendTasks(appDevSendRequest{Numbers: some, Workspace: workspace, Agent: group.Agent, By: group.By, Via: "on the board"})
		if err != nil {
			return branch, err
		}
		if result.Opened {
			appDevStartedUser(b.team, result.Branch, group.User)
			b.awaitAgent(result.Workspace, 40*time.Second)
		}
		branch, workspace = result.Branch, result.Workspace
	}
	if !opened {
		if err := mark(items, branch); err != nil {
			return branch, err
		}
	}
	return branch, nil
}

// awaitAgent waits until an agent runs in a workspace, for a while.
func (b *appBroker) awaitAgent(workspace string, most time.Duration) {
	for end := time.Now().Add(most); time.Now().Before(end); time.Sleep(time.Second) {
		if agent, _, err := devChatAgent(b.team, workspace); err == nil && agent.Running {
			return
		}
	}
}

// appCanvasTaken says a task has a workspace: its own, or the one it was
// sent to, as the page's spaceFor.
func appCanvasTaken(spaces []appDevSpace, sent map[string]appDevSent, number int) bool {
	n := strconv.Itoa(number)
	went := sent[n].Branch
	return slices.ContainsFunc(spaces, func(space appDevSpace) bool {
		return space.Branch == n || strings.HasPrefix(space.Branch, n+"-") || went != "" && space.Branch == went
	})
}

// appCanvasWait is a part that waits for its turn, or that hi couldn't
// start.
type appCanvasWait struct {
	Turn     int    `json:"turn,omitempty"` // 1 for the next
	Starting bool   `json:"starting,omitempty"`
	After    string `json:"after,omitempty"` // the part its agent builds before it
	Error    string `json:"error,omitempty"`
}

// appCanvasWaits is what waits, by part, for the page.
func appCanvasWaits(team string) map[string]appCanvasWait {
	waits, turn := map[string]appCanvasWait{}, 0
	for _, g := range loadAppCanvasBuild(team) {
		if !g.Started.IsZero() {
			continue
		}
		wait := appCanvasWait{Starting: !g.Starting.IsZero(), Error: g.Error}
		if g.Error == "" && !wait.Starting {
			turn++
			wait.Turn = turn
		}
		for i, item := range g.Items {
			if i > 0 {
				wait.After = g.Items[i-1].Part
			}
			waits[item.Part] = wait
		}
	}
	return waits
}
