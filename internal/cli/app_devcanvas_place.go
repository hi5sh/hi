package cli

// Where what an agent draws goes on the board: by the lines, from what
// uses on the left to what is used on the right, on free paper. What is on
// the board already never moves. hi tries some hundred orders and keeps
// the one where no line runs through a part, few lines cross, and the
// drawing has about a screen's shape.

import (
	"maps"
	"math"
	"math/rand"
	"slices"
	"sort"
)

const (
	appCanvasGapX  = 112 // between a part and what it uses: room for the line
	appCanvasGapY  = 52
	appCanvasLane  = 34 // a column's room for a line that passes it
	appCanvasNoteW = 176
	appCanvasNear  = 22 // from a part to its note (canvas.js counts to 70)
	appCanvasTall  = 4  // more than this in the first column, and some go to the right side
)

// appCanvasBox is a thing's place on the board.
type appCanvasBox struct{ x, y, w, h float64 }

func (a appCanvasBox) hits(b appCanvasBox, gap float64) bool {
	return a.x < b.x+b.w+gap && b.x < a.x+a.w+gap && a.y < b.y+b.h+gap && b.y < a.y+a.h+gap
}

func (c *appCanvas) box(id string) appCanvasBox {
	part := c.Parts[id]
	size := appCanvasSizes[part.Kind]
	if size[0] == 0 {
		size = appCanvasSizes["part"] // a kind hi doesn't know, which tidy refuses
	}
	if part.Kind == "part" && part.pictured() {
		size = appCanvasSizes["page"] // room for the picture
	}
	return appCanvasBox{part.X, part.Y, size[0], size[1]}
}

func (c *appCanvas) put1(id string, at appCanvasBox) {
	c.Parts[id].X, c.Parts[id].Y = math.Round(at.x), math.Round(at.y)
}

// taken is every place in use, without the parts still to place.
func (c *appCanvas) taken(waiting map[string]bool) []appCanvasBox {
	var boxes []appCanvasBox
	for _, id := range c.partIDs() {
		if !waiting[id] {
			boxes = append(boxes, c.box(id))
		}
	}
	for _, note := range c.Notes {
		boxes = append(boxes, appCanvasBox{note.X, note.Y, appCanvasNoteW, appCanvasNoteHeight(note.Text)})
	}
	for _, ink := range c.Ink {
		boxes = append(boxes, appCanvasBox{ink.X, ink.Y, ink.W, ink.H})
	}
	return boxes
}

func appCanvasFree(at appCanvasBox, taken []appCanvasBox, gap float64) bool {
	for _, box := range taken {
		if at.hits(box, gap) {
			return false
		}
	}
	return true
}

func (c *appCanvas) sortedLines() []*appCanvasLine {
	lines := make([]*appCanvasLine, 0, len(c.Lines))
	for _, line := range c.Lines {
		lines = append(lines, line)
	}
	sort.Slice(lines, func(i, j int) bool {
		if lines[i].From != lines[j].From {
			return lines[i].From < lines[j].From
		}
		return lines[i].To < lines[j].To
	})
	return lines
}

// appCanvasRoute is the way the page draws a line from a to b (route in
// canvas.js), as points on it.
func appCanvasRoute(a, b appCanvasBox) [][2]float64 {
	ax, ay, bx, by := a.x+a.w/2, a.y+a.h/2, b.x+b.w/2, b.y+b.h/2
	gapX, gapY := math.Abs(bx-ax)-(a.w+b.w)/2, math.Abs(by-ay)-(a.h+b.h)/2
	var p [4][2]float64
	if gapX >= 40 && gapX*7 > gapY || gapY < 20 {
		side := 1.0
		if bx < ax {
			side = -1
		}
		from, to := ax+side*a.w/2, bx-side*b.w/2
		pull := max(36, math.Abs(to-from)*.45)
		p = [4][2]float64{{from, ay}, {from + side*pull, ay}, {to - side*pull, by}, {to, by}}
	} else {
		side := 1.0
		if by < ay {
			side = -1
		}
		from, to := ay+side*a.h/2, by-side*b.h/2
		pull := max(36, math.Abs(to-from)*.45)
		p = [4][2]float64{{ax, from}, {ax, from + side*pull}, {bx, to - side*pull}, {bx, to}}
	}
	points := make([][2]float64, 0, 17)
	for i := range 17 {
		t := float64(i) / 16
		u := 1 - t
		var at [2]float64
		for k := range 2 {
			at[k] = u*u*u*p[0][k] + 3*u*u*t*p[1][k] + 3*u*t*t*p[2][k] + t*t*t*p[3][k]
		}
		points = append(points, at)
	}
	return points
}

// appCanvasThrough says a line's way runs through a box.
func appCanvasThrough(way [][2]float64, box appCanvasBox) bool {
	for _, p := range way[1 : len(way)-1] {
		if p[0] > box.x-6 && p[0] < box.x+box.w+6 && p[1] > box.y-6 && p[1] < box.y+box.h+6 {
			return true
		}
	}
	return false
}

func appCanvasCross(a, b [][2]float64) bool {
	turn := func(p, q, r [2]float64) bool {
		return (r[1]-p[1])*(q[0]-p[0]) > (q[1]-p[1])*(r[0]-p[0])
	}
	for i := 0; i+2 < len(a); i += 2 {
		for j := 0; j+2 < len(b); j += 2 {
			if turn(a[i], b[j], b[j+2]) != turn(a[i+2], b[j], b[j+2]) && turn(a[i], a[i+2], b[j]) != turn(a[i], a[i+2], b[j+2]) {
				return true
			}
		}
	}
	return false
}

// placeParts finds a place for each new part: beside the part it is joined
// to when that is on the board, else with the other new ones, in columns,
// beside or under what is there. It says at which side each part's note
// has room.
func (c *appCanvas) placeParts(fresh []string, notes []appCanvasDrawNote) map[string]string {
	sides := map[string]string{}
	if len(fresh) == 0 {
		return sides
	}
	waiting := map[string]bool{}
	for _, id := range fresh {
		waiting[id] = true
	}
	// Those joined to what is there, one step at a time.
	for again := true; again; {
		again = false
		for _, id := range fresh {
			if waiting[id] && c.placeBeside(id, waiting) {
				delete(waiting, id)
				again = true
			}
		}
	}
	var rest []string
	for _, id := range fresh {
		if waiting[id] {
			rest = append(rest, id)
		}
	}
	if len(rest) > 0 {
		noted := map[string]float64{}
		for _, note := range notes {
			if note.At != "" {
				noted[note.At] = max(noted[note.At], appCanvasNoteHeight(note.Text))
			}
		}
		c.layOut(rest, noted, sides, c.taken(waiting))
	}
	return sides
}

// placeBeside puts a part next to those on the board it is joined to: at
// their left when it uses them, at their right when they use it, as near
// as is free, where no line runs through a part.
func (c *appCanvas) placeBeside(id string, waiting map[string]bool) bool {
	type joint struct {
		other appCanvasBox
		uses  bool
	}
	var joints []joint
	var ways [][][2]float64 // the lines that are there
	me := c.box(id)
	for _, line := range c.sortedLines() {
		switch {
		case line.From == id && !waiting[line.To]:
			joints = append(joints, joint{c.box(line.To), true})
		case line.To == id && !waiting[line.From]:
			joints = append(joints, joint{c.box(line.From), false})
		case !waiting[line.From] && !waiting[line.To]:
			ways = append(ways, appCanvasRoute(c.box(line.From), c.box(line.To)))
		}
	}
	if len(joints) == 0 {
		return false
	}
	taken := c.taken(waiting)
	best, least := me, math.Inf(1)
	for _, joint := range joints {
		x := joint.other.x + joint.other.w + appCanvasGapX
		if joint.uses {
			x = joint.other.x - me.w - appCanvasGapX
		}
		for across := -3; across <= 3; across++ {
			for down := -24; down <= 24; down++ {
				at := appCanvasBox{x + float64(across)*(me.w+appCanvasGapX), joint.other.y + (joint.other.h-me.h)/2 + float64(down)*40, me.w, me.h}
				cost := 0.0
				for _, other := range joints {
					cost += math.Hypot(at.x+at.w/2-other.other.x-other.other.w/2, 1.3*(at.y+at.h/2-other.other.y-other.other.h/2)) / float64(len(joints))
					// What it uses is right of it, what uses it left.
					if (at.x+at.w/2 < other.other.x+other.other.w/2) != other.uses {
						cost += 300
					}
				}
				if cost >= least || !appCanvasFree(at, taken, 36) {
					continue
				}
				for _, other := range joints {
					way := appCanvasRoute(at, other.other)
					for _, box := range taken {
						if box != other.other && appCanvasThrough(way, box) {
							cost += 600
						}
					}
				}
				for _, way := range ways {
					if appCanvasThrough(way, at) {
						cost += 600
					}
				}
				if cost < least {
					best, least = at, cost
				}
			}
		}
	}
	if math.IsInf(least, 1) { // no room at all: under everything
		all := appCanvasAll(taken)
		best = appCanvasBox{all.x, all.y + all.h + appCanvasGapY, me.w, me.h}
	}
	c.put1(id, best)
	return true
}

// appCanvasSpot is a part in a column, or, with no id, the lane of a line
// that passes the column.
type appCanvasSpot struct {
	id     string
	w, h   float64
	near   []*appCanvasSpot // in the columns before and after
	y      float64          // its middle
	placed bool
}

// layOut places parts that nothing on the board is joined to: a column for
// each step along the lines, those with no line in rows below, all of it
// on free paper.
func (c *appCanvas) layOut(ids []string, noted map[string]float64, sides map[string]string, taken []appCanvasBox) {
	among := map[string]bool{}
	for _, id := range ids {
		among[id] = true
	}
	used, uses, joined := map[string][]string{}, map[string][]string{}, map[string]bool{}
	var lines []*appCanvasLine
	for _, line := range c.sortedLines() {
		if among[line.From] && among[line.To] {
			lines = append(lines, line)
			used[line.To] = append(used[line.To], line.From)
			uses[line.From] = append(uses[line.From], line.To)
			joined[line.From], joined[line.To] = true, true
		}
	}
	var lone, first, jobs, half []string
	for _, id := range ids {
		switch {
		case !joined[id]:
			lone = append(lone, id)
		case len(used[id]) == 0:
			first = append(first, id)
			if c.Parts[id].Kind == "job" {
				jobs = append(jobs, id)
			}
			if len(first)%2 == 0 {
				half = append(half, id)
			}
		}
	}
	// What uses the rest is at the left. When that is too many for one
	// column, jobs may go to the other side, or every second one.
	rights := [][]string{nil}
	if len(first) > appCanvasTall {
		if len(jobs) > 0 && len(jobs) < len(first) {
			rights = append(rights, jobs)
		}
		rights = append(rights, half)
	}
	places, least := map[string]appCanvasBox{}, math.Inf(1)
	for _, right := range rights {
		column := appCanvasColumns(ids, joined, used, uses, right)
		now, at, score := c.arrange(ids, column, lines, noted)
		if score < least {
			places, least = now, score
			maps.Copy(sides, at)
		}
	}

	block := appCanvasAllOf(places)
	if len(lone) > 0 {
		y := block.y + block.h
		if len(places) > 0 {
			y += appCanvasGapY * 1.6
		}
		for start := 0; start < len(lone); start += 4 {
			row := lone[start:min(start+4, len(lone))]
			over, high, x := 0.0, 0.0, block.x
			for _, id := range row {
				if noted[id] > 0 {
					sides[id] = "above"
					over = max(over, noted[id]+appCanvasNear)
				}
			}
			for _, id := range row {
				box := c.box(id)
				places[id] = appCanvasBox{x, y + over, box.w, box.h}
				x += box.w + appCanvasGapX*.6
				high = max(high, box.h)
			}
			y += over + high + appCanvasGapY
		}
	}
	// All of it as one block, beside or under what is there: where the
	// board stays nearest to a screen's shape.
	all := make([]appCanvasBox, 0, 2*len(places))
	for id, box := range places {
		all = append(all, box)
		switch sides[id] {
		case "left":
			all = append(all, appCanvasBox{box.x - appCanvasNoteW - appCanvasNear, box.y, appCanvasNoteW, noted[id]})
		case "right":
			all = append(all, appCanvasBox{box.x + box.w + appCanvasNear, box.y, appCanvasNoteW, noted[id]})
		case "above":
			all = append(all, appCanvasBox{box.x, box.y - noted[id] - appCanvasNear, appCanvasNoteW, noted[id]})
		}
	}
	block = appCanvasAll(all)
	dx, dy := -block.x-block.w/2, -block.y-block.h/2
	if len(taken) > 0 {
		there := appCanvasAll(taken)
		if appCanvasShape(there.w+block.w+160, max(there.h, block.h)) <= appCanvasShape(max(there.w, block.w), there.h+block.h+130) {
			dx, dy = there.x+there.w+160-block.x, there.y+there.h/2-block.y-block.h/2
		} else {
			dx, dy = there.x-block.x, there.y+there.h+130-block.y
		}
	}
	for id, box := range places {
		box.x, box.y = box.x+dx, box.y+dy
		c.put1(id, box)
	}
}

// appCanvasColumns is each part's column: one right of the farthest part
// that uses it. Lines that go round in a circle are cut where the circle
// closes. Those of right come after what the others use, and what only
// they use after them.
func appCanvasColumns(ids []string, joined map[string]bool, used, uses map[string][]string, right []string) map[string]int {
	main, last := map[string]bool{}, -1
	var reach func(id string)
	reach = func(id string) {
		if !main[id] {
			main[id] = true
			for _, to := range uses[id] {
				reach(to)
			}
		}
	}
	for _, id := range ids {
		if joined[id] && len(used[id]) == 0 && !slices.Contains(right, id) {
			reach(id)
		}
	}
	if len(right) == 0 { // a circle nothing outside uses
		for _, id := range ids {
			main[id] = main[id] || joined[id]
		}
	}
	column, open := map[string]int{}, map[string]bool{}
	var walk func(id string) int
	walk = func(id string) int {
		if at, ok := column[id]; ok {
			return at
		}
		if open[id] {
			return -1
		}
		open[id] = true
		at := 0
		if !main[id] {
			at = last + 1
		}
		for _, user := range used[id] {
			if main[user] == main[id] {
				at = max(at, walk(user)+1)
			}
		}
		delete(open, id)
		column[id] = at
		return at
	}
	for _, side := range []bool{true, false} {
		most := last
		for _, id := range ids {
			if joined[id] && main[id] == side {
				most = max(most, walk(id))
			}
		}
		last = most
	}
	return column
}

// arrange finds places for parts in their columns: the best of some hundred
// orders, with its score, and the side each part's note goes to.
func (c *appCanvas) arrange(ids []string, column map[string]int, lines []*appCanvasLine, noted map[string]float64) (map[string]appCanvasBox, map[string]string, float64) {
	var columns [][]*appCanvasSpot
	spots, sides := map[string]*appCanvasSpot{}, map[string]string{}
	for _, id := range ids {
		at, ok := column[id]
		if !ok {
			continue
		}
		for len(columns) <= at {
			columns = append(columns, nil)
		}
		box := c.box(id)
		spots[id] = &appCanvasSpot{id: id, w: box.w, h: box.h}
		columns[at] = append(columns[at], spots[id])
	}
	// A note goes to the outside, where it costs no height; in between, over
	// its part.
	above := map[string]float64{}
	for i, column := range columns {
		for _, spot := range column {
			if noted[spot.id] == 0 {
				continue
			}
			switch i {
			case 0:
				sides[spot.id], spot.h = "left", max(spot.h, noted[spot.id])
			case len(columns) - 1:
				sides[spot.id], spot.h = "right", max(spot.h, noted[spot.id])
			default:
				sides[spot.id], above[spot.id] = "above", noted[spot.id]+appCanvasNear
				spot.h += above[spot.id]
			}
		}
	}
	// A line that passes a column has a lane in it.
	for _, line := range lines {
		from, to := column[line.From], column[line.To]
		last := spots[line.From]
		step := 1
		if to < from {
			step = -1
		}
		for at := from + step; at != to && from != to; at += step {
			lane := &appCanvasSpot{h: appCanvasLane, near: []*appCanvasSpot{last}}
			last.near = append(last.near, lane)
			columns[at] = append(columns[at], lane)
			last = lane
		}
		last.near = append(last.near, spots[line.To])
		spots[line.To].near = append(spots[line.To].near, last)
	}
	x := make([]float64, len(columns)) // each column's left, and its width
	wide := make([]float64, len(columns))
	for i, column := range columns {
		for _, spot := range column {
			wide[i] = max(wide[i], spot.w)
		}
		if i > 0 {
			x[i] = x[i-1] + wide[i-1] + appCanvasGapX
		}
	}
	read := func() map[string]appCanvasBox {
		places := map[string]appCanvasBox{}
		for i, column := range columns {
			for _, spot := range column {
				if spot.id != "" {
					box := c.box(spot.id)
					places[spot.id] = appCanvasBox{x[i] + (wide[i]-box.w)/2, spot.y - spot.h/2 + above[spot.id], box.w, box.h}
				}
			}
		}
		return places
	}
	places, least := map[string]appCanvasBox{}, math.Inf(1)
	order := rand.New(rand.NewSource(7)) // the same drawing gets the same places
	tries := 400
	if len(spots) > 16 {
		tries = max(12, 6000/len(spots)/len(spots)) // some tens of milliseconds, whatever the size
	}
	for try := 0; try < tries && len(columns) > 0; try++ {
		for _, column := range columns {
			if try > 0 {
				order.Shuffle(len(column), func(i, j int) { column[i], column[j] = column[j], column[i] })
			}
			for _, spot := range column {
				spot.placed = false
			}
		}
		appCanvasSettle(columns, try%2 == 1)
		now := read()
		if score := appCanvasScore(now, lines); score < least {
			places, least = now, score
		}
	}
	return places, sides, least
}

// appCanvasSettle gives each spot its height in its column: as near as is
// free to the middle of what it is joined to, lanes first, a few times over,
// from the left and from the right.
func appCanvasSettle(columns [][]*appCanvasSpot, fromRight bool) {
	settle := func(column []*appCanvasSpot) {
		wish := map[*appCanvasSpot]float64{}
		for i, spot := range column {
			sum, n := 0.0, 0.0
			for _, other := range spot.near {
				if other.placed {
					sum, n = sum+other.y, n+1
				}
			}
			wish[spot] = float64(i) * 10 // in the order of this try
			if n > 0 {
				wish[spot] = sum/n + float64(i)*.01
			}
		}
		turn := slices.Clone(column)
		sort.SliceStable(turn, func(i, j int) bool { return turn[i].id == "" && turn[j].id != "" })
		var down []*appCanvasSpot
		for _, spot := range turn {
			gap := func(other *appCanvasSpot) float64 {
				between := float64(appCanvasGapY)
				if spot.id == "" || other.id == "" {
					between = 24
				}
				return (spot.h+other.h)/2 + between
			}
			tops := []float64{wish[spot]}
			for _, other := range down {
				tops = append(tops, other.y-gap(other), other.y+gap(other))
			}
			best, least := wish[spot], math.Inf(1)
			for _, y := range tops {
				free := true
				for _, other := range down {
					free = free && math.Abs(y-other.y) >= gap(other)-.001
				}
				if away := math.Abs(y - wish[spot]); free && away < least {
					best, least = y, away
				}
			}
			spot.y, spot.placed = best, true
			down = append(down, spot)
		}
	}
	for sweep := range 5 {
		for i := range columns {
			if (sweep%2 == 1) != fromRight {
				i = len(columns) - 1 - i
			}
			settle(columns[i])
		}
	}
}

// appCanvasScore is how bad places are: lines through parts most, then
// lines that cross, then a shape that isn't a screen's, then long ways.
func appCanvasScore(places map[string]appCanvasBox, lines []*appCanvasLine) float64 {
	score := 0.0
	ways := make([][][2]float64, len(lines))
	for i, line := range lines {
		from, to := places[line.From], places[line.To]
		ways[i] = appCanvasRoute(from, to)
		score += .12 * math.Abs(from.y+from.h/2-to.y-to.h/2)
		for id, box := range places {
			if id != line.From && id != line.To && appCanvasThrough(ways[i], box) {
				score += 1000
			}
		}
		for j := range i {
			if lines[j].From != line.From && lines[j].To != line.To && appCanvasCross(ways[i], ways[j]) {
				score += 90
			}
		}
	}
	all := appCanvasAllOf(places)
	return score + .5*appCanvasShape(all.w, all.h)
}

// appCanvasShape is a screen's height that holds w by h.
func appCanvasShape(w, h float64) float64 { return max(w/1.7, h) }

func appCanvasAllOf(places map[string]appCanvasBox) appCanvasBox {
	boxes := make([]appCanvasBox, 0, len(places))
	for _, box := range places {
		boxes = append(boxes, box)
	}
	return appCanvasAll(boxes)
}

func appCanvasAll(boxes []appCanvasBox) appCanvasBox {
	if len(boxes) == 0 {
		return appCanvasBox{}
	}
	all := boxes[0]
	for _, b := range boxes[1:] {
		x, y := min(all.x, b.x), min(all.y, b.y)
		all = appCanvasBox{x, y, max(all.x+all.w, b.x+b.w) - x, max(all.y+all.h, b.y+b.h) - y}
	}
	return all
}

// placeNote is where a note goes: at the side placeParts kept for it, else
// over its part, beside or under it, where nothing is; one beside no part,
// under everything.
func (c *appCanvas) placeNote(at, text, side string) appCanvasBox {
	taken := c.taken(nil)
	note := appCanvasBox{0, 0, appCanvasNoteW, appCanvasNoteHeight(text)}
	if at == "" {
		if len(taken) > 0 {
			all := appCanvasAll(taken)
			note.x, note.y = all.x, all.y+all.h+70+appCanvasNear
		}
		return note
	}
	part := c.box(at)
	over := appCanvasBox{part.x, part.y - note.h - appCanvasNear, note.w, note.h}
	left := appCanvasBox{part.x - note.w - appCanvasNear, part.y, note.w, note.h}
	right := appCanvasBox{part.x + part.w + appCanvasNear, part.y, note.w, note.h}
	under := appCanvasBox{part.x, part.y + part.h + appCanvasNear, note.w, note.h}
	places := []appCanvasBox{over, {part.x + part.w - note.w, over.y, note.w, note.h}, under, right, left,
		{right.x, part.y + part.h - 20, note.w, note.h}, {left.x, part.y + part.h - 20, note.w, note.h}}
	switch side {
	case "left":
		places = append([]appCanvasBox{left}, places...)
	case "right":
		places = append([]appCanvasBox{right}, places...)
	}
	var ways [][][2]float64
	for _, line := range c.sortedLines() {
		ways = append(ways, appCanvasRoute(c.box(line.From), c.box(line.To)))
	}
	best, least := places[0], math.MaxInt
	for i, place := range places {
		cost := i
		if !appCanvasFree(place, taken, 8) {
			cost += 1000
		}
		for _, way := range ways {
			if appCanvasThrough(way, place) {
				cost += 10
			}
		}
		if cost < least {
			best, least = place, cost
		}
	}
	return best
}

// beside says which notes are each part's, as the page counts it: nearer
// to it than to any other, and near; and those that are no part's.
func (c *appCanvas) beside() (map[string][]string, []string) {
	near, loose := map[string][]string{}, []string{}
	ids := make([]string, 0, len(c.Notes))
	for id := range c.Notes {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		note := c.Notes[id]
		b := appCanvasBox{note.X, note.Y, appCanvasNoteW, appCanvasNoteHeight(note.Text)}
		best, least := "", 1e9
		for _, part := range c.partIDs() {
			p := c.box(part)
			x := max(b.x, min(p.x+p.w/2, b.x+b.w))
			y := max(b.y, min(p.y+p.h/2, b.y+b.h))
			if gap := math.Hypot(max(p.x-x, 0, x-p.x-p.w), max(p.y-y, 0, y-p.y-p.h)); gap < least {
				best, least = part, gap
			}
		}
		if best != "" && least <= 70 {
			near[best] = append(near[best], id)
		} else {
			loose = append(loose, id)
		}
	}
	return near, loose
}
