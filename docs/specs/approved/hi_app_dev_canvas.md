# Canvas: draw the app as parts, and build them

Status: Approved (2026-12-21). An experiment: a third mode beside Vibe
and Pro, which stay as they are. All built: releases 1 to 5 in v2.6.484 to
v2.6.488. Releases 6 (v2.6.490) and 7 (v2.6.491) came of its first day in
use (2026-12-22).

Dependencies: [hi_app_dev_lasting_work.md](hi_app_dev_lasting_work.md)
(Work, sending tasks, `Task: #N`), [hi_app_dev_orca.md](hi_app_dev_orca.md)
(Chat, the queue, the agents' hooks), [hi_app_helper.md](hi_app_helper.md)
(the bridge between the Preview's page and the dev page),
[hi_pages_design.md](hi_pages_design.md) (the themes).

## Goal

A person opens a new app and sees an empty board and one box: "What do
you want to make?" They write it. An agent draws the app on the board as
**parts**: pages, data, jobs, services outside. The person moves them,
changes them, adds their own, joins some with lines and leaves others
free. Then they press Build, and watch the drawing become the app.

- **The board shows the app, not the agents.** A part stays when its
  agent is done. Agents come to a part, work, and leave.
- **You see what is real.** An idea is drawn in blue pencil. What an
  agent builds is being inked. What is on Stage or live is solid. This
  can be read from far away, without a label.
- **Lines mean something.** Joined parts are built by one agent, one
  after another. A part with no line gets an agent of its own, beside the
  others.
- **What is on the board is what the agent knows.** A part's words, its
  lines, and the notes and drawings next to it are its brief. Nothing is
  hidden in a chat someone had last week.

Not a goal: to replace Vibe or Pro, to draw flow charts for their own
sake, or to program by connecting nodes. A line is a relation between
two parts, not a wire that carries values.

## Where the ideas come from

- **Excalidraw:** a blank page, no setup, a line that looks drawn, so
  nobody is afraid to change it.
- **Miro:** solid cards that hold real things, joined by lines, several
  people on one board.
- **Infinitary** (getinfinitary.com and its two-hour video): one agent
  that splits a wish into tasks for others; a start with nothing but a
  prompt; an agent's question comes as a card with choices, not as a line
  in a long chat; talking to one piece of work at a time; when the work
  is done, the screen is calm again. Its problem at 10 agents or more:
  cards in a heap in the middle of the screen. Here a question stays at
  its part.

Its screen shows who works. Ours shows what is made. That is the main
difference, and why hi can do this with little new behind it: hi knows
already what is a task, what is on Stage, and what is live.

## What a person sees

There is a clickable prototype of this, with made-up data and simulated
agents. It shows the flow of release 2, with a simple form of release
3's page pictures and question cards.

### The marks

| A part is | It looks like | hi knows it from |
|---|---|---|
| An idea | Blue pencil, crossed corners, written by hand | It has no task |
| Waiting | The same, with "Waits: Prices" | Its task is sent, others are before it |
| Being built | An ink line runs round the pencil; the agent's marker is at it | Its task is sent, and the workspace's agent works |
| Asking | A red pencil ring round it | The workspace's agent waits for an answer |
| On Stage | Solid ink; its name is marked yellow | A change on Stage names its task (`changes[].tickets`) |
| Live | Solid, with a shadow, no pencil left | A release has a change that names its task, or an agent drew it from the code |
| Real, being changed | Stays solid; a pencil runs round it | It was live or on Stage, and has an open task |

Blue pencil, ink and a red pencil are what a draughtsman uses: sketch in
blue, ink what is final, correct in red. In a dark theme the paper is
dark and the ink is light.

### The kinds of part

Each has a shape of its own, to tell apart from far away. They are the
headings `docs/map.md` has already.

| Kind | Shape | Example |
|---|---|---|
| Page | A window with its address | Price overview, `/` |
| Data | A cylinder | Prices |
| Job | A pill | Read the price lists, 06:00 |
| Outside service | A six-sided label | The suppliers' price lists |
| Part | A plain box | Anything else, or not decided yet |

Beside parts there are **notes** (a slip of blue paper), **pencil**
drawings, and **lines**. That is all. No frames, no colours to pick, no
icons to choose.

### The empty board

- The box in the middle, the same as Start something new: words,
  pictures, files, the agent to use.
- Or no words at all: double-click anywhere makes a part.
- When the first part is there, the box moves to the bottom and stays.
- An app that has something already (no longer the welcome page) gets a
  second button: **Draw this app**. An agent draws what is there, solid,
  from `docs/map.md`.

### Working on the board

- **The box at the bottom talks to what you picked.** Nothing picked: to
  the board ("add a page for returns", "what is missing?"). A part
  picked: to that part ("To Price overview").
- **A picked part** opens a panel beside the board. An idea shows its
  name, what it should do, its kind, and Build. A part in work or built
  shows its conversation. That is today's Chat, with the queue, the
  questions, the model, the pictures and Rewind, in another place.
- **Double-click** a part or a note to edit it: its words are ready to
  write, and a part's panel opens at About. On empty paper, it makes a
  new part.
- **Lines:** drag from a part's round handle to another part. Dropped on
  empty paper, it makes a new part, joined.
- **Distance:** far away, only names and marks. Near, the words. Very
  near, a page shows itself (release 3).
- **Build all:** before the click, each part says who builds it and in
  what order: "Agent 1, second".
- **One main button**, top right, says what comes next: Build all 6,
  Building 2 and 3 wait, 1 question for you, Publish v2.
- **Not on the board:** workspaces and open tasks that belong to no part
  are in a small tray, "Not on the board (3)". Nothing is hidden because
  someone uses Canvas. Dragging one onto the board makes a part of it, or
  adds it to the part it lands on.
- **Keys:** V move, A part, N note, P pencil, / the box, Shift+1 show
  all, Delete, Ctrl+Z, arrows to move a part, Tab from part to part.
- **Undo** is for the board. It never stops an agent and never undoes
  code; Rewind does that.

## Which agent builds what

One rule for people: **joined parts share an agent, a free part has its
own.** hi picks the workspace so:

1. The part's own last workspace, when it is still open.
2. Else the workspace of a part it is joined to, directly or through
   others.
3. Else, for joined parts, **Work**, unless another group is in it; then
   a new workspace for the group.
4. Else, for a free part, a workspace of its own.

Someone who knows better picks "In a new workspace" in Build's menu.

Why not one agent for each part: joined parts change the same files.
Agents side by side would build against data that isn't there yet and
meet in a merge conflict. One after another is what Work's queue does
today. Why not one agent for all: free parts are where time is won.

**The order** follows the lines: what is used comes before what uses it.
hi files the tasks in that order, since `send` puts them in the order of
their numbers.

**At most three** workspaces start from one Build all; the rest wait. The
dev box has 16 GB, and the agents share the app's sign-in and its limits.

## What a task from the board says

Build makes one task for each part, so everything after it is as today:
`Task: #13` in the commits, Add to Preview, Publish closes it.

> **Price alert** (job)
>
> When a price goes up more than 5%, say so in Slack.
>
> Uses: **Prices** (data, on Stage since task #12).
> Note beside it: "Not on weekends."
> Picture: what is drawn beside the part (`board-price-alert.png`).
>
> This is a part on the app's board: `hi dev canvas show price-alert`.

- **The picture** is drawn by the browser from the pencil lines and notes
  near the part, and attached as any picture is today. A page drawn by
  hand is a real brief.
- **A part is not a task.** It has many over time. "Show VAT too" on a
  live page is a new task on the same part.

## How it is built

### The page: beside, not inside

`dev.js` has 7,800 lines in one closed function. Canvas doesn't go in it.

- **New files:** `helper/dev/canvas.js`, `helper/dev/canvas.css`, and the
  handwriting font. They load the first time someone picks Canvas. Vibe
  and Pro load nothing new.
- **A small door in dev.js**, `window.hiDev`: read the state and the
  tasks, hear when they change, `api`, `toast`, the picture box, open a
  workspace's chat, open a panel's view, open Publish and Add to Preview.
- **dev.js changes in five places:** the mode's name when it is read back;
  a third row in the mode menu ("Canvas, Experimental"); `applyMode` puts
  `mode-canvas` on the page and starts the board; `keepSide` keeps
  nothing in Canvas, so the panels are as they were on the way back; and
  the two refreshes tell the board.
- **Chat isn't copied or moved.** `mode-canvas` puts the same `#chat`
  over the board as a panel, for the workspace of the picked part. The
  side panels open over the board when asked for (Publish, Preview, Keys)
  and close again.
- **Going back is safe.** A dev page from before this release reads mode
  `canvas` as Vibe.

### The board: our own, no library

| | Licence | Fits? |
|---|---|---|
| tldraw 5 | Its own; in production it needs a key, and use inside a company counts as commercial | No |
| Excalidraw | MIT | No: React, 45 MB unpacked, its own look, and our cards can't live in it |
| React Flow | MIT | No: React, and the dev page has no build step |
| Our own | | Yes |

What is needed is small: one layer that moves and scales, parts as HTML,
lines and pencil as SVG in the same layer. The prototype does all of it
(pan, zoom, pinch, drag, join, pencil, undo, the pencil look, light and
dark, a phone) in one page of about 420 dense lines, styles and made-up
agents included, and no library. HTML parts give us real text boxes, screen readers and frames
for free.

The pencil line is two passes with a small shake and corners that cross.
The same part always gets the same line (a seed kept with it), so it
doesn't flicker when it is drawn again. The font is Architects Daughter
(OFL, 13 KB, has å ä ö), kept in `third_party/` as Geist is.

Text from the board goes into the page as text only, never as HTML. The
page's Content-Security-Policy doesn't change.

### The board's file

`dev-canvas.json` in the app's folder, beside `dev-sent.json`: so it is in
the snapshots, and moves with the app.

```json
{ "v": 1, "rev": 212,
  "parts": { "price-alert": { "kind": "job", "name": "Price alert",
      "brief": "When a price goes up more than 5%, say so in Slack.",
      "x": 330, "y": 150, "seed": 11, "tasks": [14, 22], "branch": "work",
      "files": ["src/alert.ts"], "by": "Olga", "at": "2027-01-11T09:12:00Z" } },
  "lines": { "l4": { "from": "price-alert", "to": "prices" } },
  "notes": { "n2": { "x": 20, "y": 262, "text": "Not on weekends" } },
  "ink": { "k1": { "d": "M12 40Q…" } } }
```

- **Not in git.** A file in the project would differ on each branch,
  conflict with the agents' work, and put a commit behind every drag.
  `docs/map.md` stays what the code says of itself; the board has what
  people want too.
- **Changes, not the whole file.** The page sends what changed: this
  part's place, that part's words. hi takes them one at a time under a
  lock and counts `rev` up. The last one to write a field wins; two people
  who move two parts lose nothing.
- **The state is never stored.** Idea, building, On Stage and live are
  worked out from the tasks, the workspaces and the changes each time, so
  the board can't say something hi doesn't know. `GET api/canvas` adds
  the version each task was released in, from the releases hi keeps: a
  task closed by hand makes no part live. The one thing kept is
  `"from": "code"`, on parts that Draw this app found, which have no
  task. No percentages: hi has no way to know one.
- **The branch, not the workspace's number.** herdr numbers workspaces
  again when the dev box restarts.
- **Limits:** 500 parts, 2,000 other things, 2 MB; a brief up to 20,000 characters.

### What hi gets new, release by release

| | New behind the page | Changed behind the page |
|---|---|---|
| 1 | `app_devcanvas.go`: `GET` and `POST api/canvas`; two files served | Nothing |
| 2 | `hi dev canvas`, a skill, placing parts, a route that starts a sketch | Tasks don't go into the sketching workspace |
| 3 | The helper sends a picture of its page when asked | Nothing |
| 4 | The hook says which file; the board kept at each release | Build all's queue goes on with the page closed |
| 5 | Pointers over the presence socket | The socket takes one more message |
| 6 | `app_devcanvas_files.go`: `GET` and `POST api/canvas/file` | A task can take files the board has |
| 7 | `app_devcanvas_links.go`: `POST api/canvas/link`, `GET api/canvas/live` | The page may frame itself (`frame-src 'self'`) |

Build uses today's routes as they are: `ticket`, `start`, `send`,
`chat`, `ship`, `release`.

## Releases

### Release 1: a board you draw and build from

By hand, no sketching agent yet. It answers the first question: does it
feel good to build an app from a drawing?

- Canvas in the mode menu, marked Experimental, each person's own choice.
- The empty board with the box. Here it makes one part of what you wrote
  and builds it: Start something new, on a board.
- Parts, lines, notes, pencil, undo, zoom, the keys, touch.
- Build on a part, with the parts it uses first; the brief, with the
  picture.
- The marks, from what hi knows. The picked part's chat in the panel. A
  red ring opens the question there.
- Not on the board: the tray.
- One board for the app, the same for everyone who opens it, up to date
  within 5 seconds.

Done when:

- On a new app, an owner draws three joined parts and a free one, builds
  them, answers a question, and publishes, without leaving Canvas.
- Two people move different parts at the same time and lose nothing.
- **Vibe and Pro are as before:** pictures of both at three widths before
  and after are the same, and neither loads a new file.
- 200 parts pan and zoom without stutter on a laptop.

### Release 2: the agent draws

This is the release the idea is about.

- **Write, and an agent draws the parts.** They appear one by one, in
  pencil. It doesn't write code. Build is the person's.
- **The agent that draws has a workspace of its own**, "Canvas" (branch
  `canvas`), which stays, as Work does. So you can sketch the next thing
  while Work builds, and it remembers what you talked about. It ships
  nothing, and tasks aren't sent there.
- **`hi dev canvas`** in the dev box, for every agent: `show` (the board
  as short text), `apply` (many parts and lines at once), `set`, `line`,
  `note`, `rm`. The agent says what is joined to what. hi decides where it
  goes: by the lines, from left to right, on free paper, never moving what
  a person placed. It tries some hundred orders and keeps the one where no
  line runs through a part. When too many parts stand in the first column,
  the jobs go to the right side: pages, data, jobs, services.
- **`hi-dev-canvas`**, the skill: how to cut an app into parts. Three to
  eight for a first sketch; a part is something a person would name; ask
  when two cuts are as good; no part for "tests" or "setup".
- **Draw this app**, from `docs/map.md` and the code, solid.
- **An agent that builds a part keeps it true:** its files, its page's
  address, and its words when they changed.
- **Undo takes back a whole sketch** in one step.

Done when: "an app that reads our suppliers' price lists…" gives a sketch
a person would build with at most two changes, in 9 of 10 tries on ten
different wishes; and Draw this app names every page and table of an app
we know.

Tried on 2026-12-21 with Claude Code (Opus, medium effort): ten wishes, one
in Swedish, gave ten sketches of two to six parts, in 10 to 14 seconds and
for about $0.12 each. By our own reading, all ten are worth building with
at most two changes. Draw this app, on a test app with five pages and four
tables, found the page and the table its map leaves out. It put the page
of one order in Orders, and the order lines in the orders, and said the
first.

### Release 3: the app itself on the board

- **A page part shows its page:** a picture from Stage, made by the
  helper's script, which can draw the page it is in already. Very near,
  the page itself in a frame, to click in. One live frame at a time, the
  rest are pictures.
- **Point at a part of the page** (⌖) from the board, as in the Preview.
- **A job** shows its last run and its error; **an outside service** says
  when its key is missing; an incident puts a red ring on the part that
  has its task.
- **The question on the part:** its choices as buttons beside the red
  ring, answered without opening the chat.

As built: the pictures are taken by the browser that looks at the board, in
a frame that can only run its scripts, and stay in that tab. So nobody sees
what someone else's sign-in shows, and hi stores no page. A page that
doesn't answer is given up after 2.5 seconds, and three in a row end it
until the next version. The live page opens with a click (**Use it here**),
not by coming near: a page under the pointer would take the wheel, and
nobody could zoom out again. A frame can't tell that its page never came
(the browser shows a grey page of its own), so the board waits for the
word of hi's script in it. Without that word it asks hi whether the app
answers, and loads the page again when it does (v2.6.494). A part says the name its job reports with and
the names of its settings (`--job`, `--keys`), never a value.

### Release 4: build the whole drawing

- **Build all** with the page closed: hi keeps the order and the limit of
  three, and starts what waits when its turn comes.
- **The agent's marker goes to the part whose file it edits.** The hook
  sends the tool's name today; it sends the file too.
- **Add to Preview and Publish on the board**, with the dialogs of today.
- **The board as it was at v3, v4, v5:** a copy is kept with each
  release, to look back at.
- "Is this still true?": the agent compares the board with the map and
  says what differs.

As built: the page makes the tasks, as only it can draw a part's sketch
for its task, and gives hi the groups; from there nothing needs the page.
What waits is in `dev-canvas-build.json`. An agent's turn ends when it has
had nothing to do for 75 seconds, or its workspace is closed. One that
asks something keeps its turn, so nobody comes back to ten questions. Hi
leaves out a part that was taken off the board, and a task that is closed
or that someone started, so a restart in the middle starts nothing twice.
Agents started in Vibe or Pro don't count. The marker follows Claude Code
and Antigravity; Codex's hook doesn't name a file. The check changes the
board, in one step to undo, where the draft said it would only tell: the
agent has the answer at hand, and a list of differences is work for a
person. It never takes a part off.

### Release 5: together

- Others' pointers and what they hold, live.
- The board as a list: for phones, and for people who use a screen
  reader. (Until then the board works by touch and with the keys, and
  each part has a spoken name.)

As built: a window says where its person is only while Canvas is shown,
at most 20 times a second, and only while someone else is there. Hi
passes on the newest of each window, checks that places are numbers and
names are parts' ids, and puts the name and the colour on it from who is
signed in, so no window can speak for another. Nothing of it is kept, and
it does not count as face time. A person's own other windows are not told.
The same line says that the board changed, so others' changes and an
agent's drawing are there at once, not at the next look (every few
seconds). A part someone drags moves for all; the last words written
still win, and the panel says who else writes there. The list is the same
parts in groups, by what they need from people: a question first, the live
ones last. A phone starts with it. What a part uses can be changed under
About, in both, so no line has to be drawn by hand. A screen reader is
told when a part asks something, stops, is done, or is live.

### Release 6: pictures and files

The owner's wish: with nothing picked, drop a file or a picture on the
board, or paste a screenshot, and it becomes an idea there. Then it is
turned into the real thing, a page or whatever part, and the file is what
the coder builds with.

- **It is a part of no kind yet,** with the picture as its face, where the
  pointer is. Not a new sort of thing: so lines, undo, pointers, the list
  and the board at each release work on it as they are.
- **Make it a** page, data, a job, or an outside service: one click, over
  it on the board or in About. It stays where it is, with its picture.
  Words under What it should do are enough too. Before that it is only
  material, and Build all leaves it alone.
- **On a part,** dropped or pasted, a file is that part's. When its task
  is made already, the task gets it too. When the part is in the app, the
  file goes into the box, for the change someone writes.
- **To the agent:** the files go with the task, and its text says to look
  at them first. Material that is joined to a part by a line goes with
  it. What is pencilled over a picture is drawn on it, in the task's
  `board.png`. `hi dev canvas files <part>` gets them in the dev box.
- **Kept** in `dev-canvas-files`, in the app's folder, each named by what
  is in it. 50 MB for one, 20 on a part, 500 MB in all. One that no board
  names, now's or a release's, goes after a week, as Undo can bring its
  part back.
- An SVG or a web page someone drops is a file to download, never shown:
  it could run on the dev page's address.

### Release 7: links and texts

The owner's wish: paste an address, and the page shows in a small box, as
a picture does, live when that can be. Paste a text, and it is context for
the coder. Both are a part of no kind yet, as in release 6.

**What a live page can do, and can't.** It loads in the person's own
browser. So a check for robots, or a block of the server's address,
doesn't stop it, and a page on the company's network shows too. But:

- A site can say that no other page may show it (`frame-ancestors`,
  `X-Frame-Options`), and browsers keep to that. Many large sites do. hi
  doesn't take such a page through its own server to get round it: that is
  a crawler again, and it would run the site's code under hi's address.
- hi can't see into it, and so neither can the agent.

So hi does both:

- **hi reads the page, once,** with the machine's web box
  (`hi_web_reader.md`): the top of it as a picture, 800 by at most 2,000
  pixels, and its text. They are files on the part, as any other, and go
  with its task. The rules for reading the web hold: robots.txt, no
  address inside the network, no way round a site that refuses. Each read
  is in the app's web log, at no credits.
- **The page itself:** **Use it here** opens it in its card, to scroll and
  click. When its site doesn't allow that, **Open it** opens a tab.
- **hi couldn't take a picture,** and the site allows a frame: the card
  shows the page itself, small, to look at only. Four at most at a time,
  those in view.
- **hi couldn't read it:** the text for the agent says so, and why. About
  tells the person to paste a screenshot, which the agent can use.
- **An address of a picture or a PDF** is that file.
- **A text** is a `.txt` file, or `.tsv` when it is a table. Its card shows
  how it begins. Cells copied from a sheet come as a picture and as words:
  one part has both.
- In a field, or the box at the bottom, what is pasted is only words.

**Safety.** The live page is in a frame in a frame: the inner page of hi's
(`api/canvas/live`) runs nothing, and only it may frame the web, so the
dev page's own policy stays narrow. It answers a frame of the dev page
only: opened by itself, it would show any site under hi's address. A site
in it can't leave its frame. It can learn the dev page's address, as
browsers tell a framed page who frames it. **Agents can't put a link on the
board:** a live page loads in everyone's browser, which would be a way out
of the dev box, past its sites. A page's text is marked as material for
the agent, not as something asked of it.

### Later, if it is liked

- **Two takes:** the same page by Claude and by Codex, side by side; keep
  one.
- **A mock-up in the part** before it is built, to click in.
- **Parts from another app:** copy one, with its brief.

## What needs a new design behind it, and is left out

- **A Stage for each part.** An app has one Stage. Two free parts can't
  both be tried alone at the same time; Add to Preview puts them on it
  together. A Stage per workspace means more boxes, data forks and
  addresses. It would help Vibe and Pro as much, so it is a spec of its
  own.
- **Parts released on their own.** Publish releases dev, all of it.
- **Agents that talk to each other** across workspaces. What one must
  tell the other is on the board, where people see it.
- **Two people typing in the same words at once.** The last one wins.

## Risks

- **The drawing and the app drift apart.** The usual end of a diagram.
  Here the marks are worked out, not drawn; the agent that builds a part
  updates it; release 4 has the check. If release 2 doesn't keep it true
  without people's help, that is a reason to stop.
- **A nice toy.** Drawing can feel like progress. Build is always one
  click away, and release 1 has no colours or frames to play with.
- **More agents, more use.** Three at most from one Build all, and the
  board says how many before the click.
- **Free parts that turn out to touch the same files** conflict at Add to
  Preview, as two workspaces do today. The agent settles it; hi suggests
  a line between them.
- **A big app is a big board.** Over about 40 parts it needs grouping. Not
  before someone has that problem.
- **dev.js changes under it.** Canvas uses only `window.hiDev`, and a test
  checks that everything it uses is there.

## Is it worth keeping

An experiment needs an end. Four weeks after release 2:

- **Keep** when at least two people chose Canvas on 5 or more days, and
  half of what they built started from a part.
- **Else take it out:** four files of the page, one of hi's, the font, the
  five places in dev.js, one skill. The boards' files stay in the apps'
  folders. Tasks and workspaces don't notice.

hi counts, by person and day, only the days the board was used and the
parts built from it.

## Tests

- **Go:** changes to the board one at a time and at once; limits; who may
  (owners and developers); a damaged file; placing parts (no overlap,
  what people placed stays); the order and the choice of workspace.
- **In Chromium**, on a stand-in server with the page's real
  Content-Security-Policy: draw, join, pencil, undo, build, a question,
  publish; light and dark; a phone. The prototype's checks are the start.
- **Vibe and Pro:** the pictures before and after, in every release.

## The owner's decisions (2026-12-21)

1. **The box on an empty board sketches first**, from release 2. "Build
   it at once" is beside it.
2. **Joined parts share an agent**, one after another.
3. **The agent that draws has a workspace of its own**, "Canvas".
4. **No pause after release 2.** All five releases are built one after
   another.
