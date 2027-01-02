---
title: Build in the dev box
description: "Each hi app has a dev box: a long-lived box with the project, Claude Code, Codex, and herdr, where the app's owners build with their agents over SSH on the app's NetBird network."
---

The app's owners and developers build the app themselves, with coding
agents, in the app's **dev box**. The dev box is one long-lived [box](/guide/box/) per app:

- **The project:** a clone of the app's repository in `/box/repo`. The
  app's repository is its `origin`, read-only: the box fetches from it,
  and its commits stay in the box until they are taken into dev.
- **The agents:** Claude Code and Codex, on the app's sign-ins. As in any
  box, the sign-ins stay outside: the box's proxy puts them on the
  agents' calls. The agents don't ask before commands; the box is the
  boundary. Claude Code runs on Opus unless an owner picks another
  model with `/model` in the box, which stays its default.
- **The internet:** the box's proxy lets it reach what development needs
  (GitHub, npm, PyPI, Go modules, crates.io, Hugging Face, the agents'
  services), and nothing else until an owner allows it. See
  [Sites the box reaches](#sites-the-box-reaches).
- **[herdr](https://herdr.dev):** a terminal workspace manager for coding
  agents. Its server starts with the box and keeps the agents running
  when nobody is attached. Most work happens in **Work**, a workspace
  that stays (branch `work`) and takes one task after another (since
  v2.6.480); `herdr worktree create --branch <name>` gives work that
  must stay apart its own branch, worktree, and workspace.

The app's service starts the dev box, and leaves it running when it
restarts, so agents keep working through an update of hi. `hi app down`
stops it. Its home, with the agents' conversations and herdr's sessions,
is in the app's folder, `dev/`, and in the app's snapshots.

## From the box to production

Work leaves the box through `hi dev`, which talks to the app's service.
The agents know it from their skills (below), so you can just ask them to
"put it on Stage" or "ship it".

```bash
hi dev preview              # the current branch on Stage, with production's data
hi dev ship -m "Show the last day on the chart"   # into dev, and dev on Stage
hi dev status               # what production runs, what dev has, Stage, backups, incidents
hi dev web                  # the dev page, the addresses, and what is in front of them
hi dev say "The chart has the last day now; try it on Stage"   # in the app's channel
hi dev task list          # the app's tasks
```

- **Preview** puts a branch on Stage, the app's address for trying
  work. When it is new work there, and Stage's copy of production's data
  is over an hour old, Stage first gets a fresh one.
- **Ship** merges the branch into dev, records it as work, and puts dev
  on Stage. It finishes the tasks its new commits name in a
  `Task: #13` line (`--task 13,14` says them instead); they close when a
  version with it is published. The branch stays, for the next work. A
  branch that conflicts with dev says how to rebase it.
  A change that adds an install script to `trustedDependencies`, or a
  package with an exploited advisory, can't be shipped from the box.
- **Production** moves when an owner or a developer releases dev from the
  dev page, or when hi releases an urgent
  [security patch](/guide/app/incidents/#security-patches). The box can't release, roll back, restore, or change production's settings: those
  aren't on its connection to the app's service at all.

### Work from your own machine

Developers can also work on their own laptop, with their own editor and
agent, and push branches to the app's GitHub or GitLab project. hi
lists them on the dev page within 2 minutes, with **Try on Stage** and
**Add to Preview** in Publish. Start something new offers **Inspect**,
an agent that explains the push, and **Change it**, a workspace for an
agent to change it in. In the box, `hi dev branches` lists them, and
`git fetch origin` brings them in as `origin/pushed/<branch>`. See
[Work from your own machine](/guide/app/work-from-your-own-machine/) for the whole
workflow.

### Tasks

Ideas, suggestions, and bug reports become tasks where the app's
repository is: GitHub Issues on github.com, through `gh`; GitLab issues on
gitlab.com or a GitLab of your own, through `glab`; or hi's own in the
app's folder (`tickets/`) when it is on neither. hi runs `gh` and `glab`
on the machine with its sign-in, so the box holds no token.

```bash
hi dev task list [--closed]
hi dev task show 12
hi dev task add "Chart misses the last day" "What happens, and how to see it"
hi dev task comment 12 "On Stage now"
hi dev task edit 12 [--title "..."] -   # its whole new text, on stdin
hi dev task close 12 "Shipped in t-31"
hi dev task files 12            # its attachments, into ~/hi/tasks/12/
```

What people share with a request (a picture, a screenshot, a PDF) goes
with its task: when the lead files or comments from a thread in the
channel, hi attaches every file shared in that thread, once each; files
from elsewhere the lead attaches (`--attach <file>` with `add` or
`comment`). hi keeps them on the app's machine, in `tickets/files/<n>/`,
whichever forge has the task. `hi dev task show` lists the files, and
**Start** on the dev page tells the agent to fetch them.

On the dev page, **+** beside the search files one with a title,
what it's about, and files: paste or drop a picture into the text, or
pick files, and each is a pill where it went, **Image #1**, with a
preview along the box's bottom; ✕, Backspace, or Delete takes it out.
The task's text says `[image: image-1.png]` there, the name it has in
the task's files. A note on a task takes pictures the same way.
The task says which owner filed it. A task's title opens it in the
panel, and **View in full** in its ⋯ opens all of it: its
whole text with its links, its files (pictures shown, the rest to open or
download), its comments, and a note to add, with files of its own. There, the
task's ⋯ and each comment's copy it, quote it in a note, or edit it,
as on GitHub; a comment's also deletes it, with the files it attached,
and a file's ✕ removes it. A delete can't be undone,
and is logged with the name of whoever made it.

On the machine, `hi app task <app> ...` does the same.

### Images, media, and research

`hi dev agy "<task>"` has Google's Antigravity make what the app needs
and the agent can't: images and game assets, speech, music, video, a PDF
read, a question researched. It runs on the machine's Google plan and
Gemini key, so the agent asks first; see
[Images, media, and research](/guide/app/agy/).

### Reviews and brainstorms

```bash
hi dev review                       # a second opinion on the branch from the other agent
hi dev deep-review --budget 20      # several agents review the whole project
hi dev brainstorm question.md       # several agents' ideas on a hard question
```

- **A second opinion:** the other agent than the one you work with (Codex
  reviews Claude's work, Claude reviews Codex's) reads what the branch adds
  to dev, in a copy of its own, may run the tests, and changes nothing. Its
  report says whether to ship, what to change, and what to try on
  Stage. It runs in the box, in a few minutes, on the app's sign-ins.
- **A deep review** is [hi agent review](/guide/agent/review/) of the
  project, up to the budget you give ($50 at most from the box); it often
  takes an hour. The report lands in the box, in `~/hi/reviews/<id>/`.
- **A brainstorm** is [hi agent brainstorm](/guide/agent/brainstorm/):
  each agent works alone on the question, up to $10 in all; the ideas land
  in `~/hi/brainstorms/<id>/`, and your agent writes them up as one
  proposal.

The agents ask you for the budget before they start one of these.

### Data, settings, and incidents

```bash
hi dev data                         # production's and Stage's data
hi dev data fork                    # a new fork of production's data for Stage
hi dev settings                     # the names of the app's settings
hi dev settings QUOTES_URL=https://sandbox.example.com   # Stage's own value
hi dev incidents                    # what failed, and what hi recorded
```

### What Stage and production are doing

The box reaches neither app's sign-in, and it can't
publish, but its agents can see what's running, read-only, through the
app's service:

```bash
hi dev jobs                         # production's jobs and workers: state, progress, last error
hi dev jobs stage
hi dev logs --since 1h --grep research   # production's own output, its settings masked
hi dev logs stage --lines 500
hi dev tools production             # the app's MCP tools that only read
hi dev tools production list_suppliers '{"country":"SE"}'
hi dev mcp stage                    # the same as an MCP server, over stdio
```

In the logs, each value of the app's settings (8 characters or more)
shows as its name, `‹API_TOKEN›`, and `--grep` searches what's left. On
production only the app's tools marked `readOnlyHint` answer, as for the
lead; on Stage, every tool, on Stage's own copy of the data. Each read of
production is in the box's network log. The app's output can hold its
people's data: an admin turns production's view off with
`hi app dev <app> view production off` (Stage stays).

The box sets only Stage's settings and never sees a value;
production's settings and data are the owners', on the dev page, or an
admin's, on the machine.

### The agents' skills

The box's agents get skills made for hi's apps, kept current by each new
hi: `hi-dev-ship` (Stage and ship), `hi-dev-tasks`, `hi-dev-say`,
`hi-dev-status`, `hi-dev-web` (the dev page, the addresses, and what is in front of them), `hi-dev-review`, `hi-dev-canvas`, `hi-dev-brainstorm`, `hi-dev-data`,
`hi-dev-settings`, `hi-dev-incidents`, `hi-dev-agents` (the app's MCP
server, for agents), `hi-dev-agy` (Antigravity), `hi-dev-knowledge` (what the app
learns from Slack and documents), `hi-dev-read` (documents into text),
`hi-dev-models` (the organisation's own models), `hi-dev-firecrawl` (web
pages), `hi-dev-3d` (3D models), `hi-dev-skills` (more skills, below), and herdr's own. For a project the
app [adopted](/guide/app/adopt/), `hi-dev-survey` makes it run and maps
it, and `hi-dev-upstream` brings in the original's new versions
(`hi dev upstream`) and offers work back (`hi dev propose`). Their instructions (`~/.claude/CLAUDE.md`
and `~/.codex/AGENTS.md` in the box) start with a block hi writes about the
box: where the project is, how work moves, and how the app works; what
you write below it stays.

#### Add skills of your own

An owner can add more skills, without an admin. Ask the agent for it in the
Chat, in your own words:

> Add the skills frontend-design and ui-ux-pro-max.

It shows you what each one is, who made it, and its license, and adds it
when you say yes. Claude Code and Codex both get it, also Anthropic's
official skills. You don't have to restart anything, and the skill stays when
the box restarts. You can also do it yourself, in the Terminal:

```bash
hi skill find "ui design"                            # search skills.sh
hi skill add anthropics/skills/frontend-design --global
hi skill add nextlevelbuilder/ui-ux-pro-max-skill/ui-ux-pro-max --global
hi skill ls --global
```

- **For one app.** With `--global` the skills are in this app's dev box. Other
  apps don't get them. Without it they go into the project's code.
- **Official Claude plugins.** `hi skill add
  anthropics/claude-plugins-official/<skill>` takes a plugin's skills for both
  agents. Its commands, hooks, and agents work in Claude Code only: type
  `/plugin` there for those.
- **Read before you add.** A skill is instructions from someone else that the
  agents follow. More in [Skills](/guide/reference/skill/).

### What the agents remember

The box's agents learn things the code can't say: what someone decided and
why, how you want things done, a trap of the box, an outside system's odd
behaviour. They keep them as short notes in one memory for the app, which
Claude Code and Codex share, in every workspace.

- A session starts with the notes' titles. The notes that match your
  message or a task come whole with it.
- A rule for all work, such as "ship nothing before 14 January", comes
  first in every session.
- A rule or a decision about the app itself also goes in the project's
  docs, where you can read it.
- The agents keep notes by themselves. You can also ask: "remember that
  finance files end with a SUM line".
- A note that is wrong: say so, and the agent replaces it.
- Nothing in it is sent to a model to be kept or found, so it costs only
  the few lines an agent reads.

`hi dev memory` in the box lists the notes. On the machine, an admin has
`hi app dev <app> memory`, with `show <id>`, `rm <id>`, `off`, and `on`.
The notes are in the app's folder, so snapshots and a move take them.

While it is on, Claude Code's own memory is off in the box, and hi takes
over the notes it had. To keep Claude Code's own on as well, set
`"autoMemoryEnabled": true` in the box's `~/.claude/settings.json`. An app
with `"memory": "off"` has no such memory, and Claude Code keeps its own.

### Sites the box reaches

Without an ask, the box reaches what development needs (GitHub, the
package registries, Playwright's browsers, uv, Debian's and Ubuntu's
packages, jsDelivr and unpkg, Hugging Face), the app's own Stage and dev
page when they're on the internet, the organisation's domains once an
admin sets them (`hi people domains`), and the sites an admin allowed
for every app (`hi server sites`). The app's own production stays an ask,
also under the organisation's domain: an agent calling production's API
can change its data.

When the proxy refuses a site an agent needs, the agent asks the app's
owners for it, saying what for, and waits for their answer:

```bash
hi dev allow query1.finance.yahoo.com --why "daily price history for the game" --wait
```

The ask comes up in front of the dev page of an owner, by itself. **Later**
puts it off. It also shows as a card in the chat of the work that asked (in every
chat, for work without a workspace), with a count on **Keys**, and in
the ops channel (the app's channel, without one) with **Allow** and
**Say no** buttons that answer for an owner who clicks them, and a link.
Asks from one piece of work a moment apart share one post, with **Allow
all** and a pair of buttons for each.
**Allow** lets the box reach the site and its subdomains at once, and on
its next start; **Say no** tells the agent, which carries on without it.
Whichever answers, the channel's post then says who did, and an agent
that stopped waiting hears the answer in its session, so nobody has to
tell it. **Keys**, Sites, lists the sites the owners
allowed (**Remove** takes one off) and the ones the box was refused in
the last week that nobody asked for, to allow or dismiss. The app's
record keeps each site added.

#### hi's check

Before an ask reaches the owners, hi checks the site, and allows it by
itself when it vouches for it: the site's name is among the 100,000 most
used ([Tranco](https://tranco-list.eu/)'s list), was registered over a
year ago (its registry, over RDAP; a name whose registry doesn't say
needs to be among the 10,000 most used), no threat list names it (Quad9,
Cloudflare's 1.1.1.2), and nobody but its owner can make a name under it
or put files there: not a file share, a paste site, a tunnel, a request
catcher, a short link, a hosted database, or a name under `github.io`
and the like. The agent's reason and the site's pages never count: whoever
runs a site writes both.

A site hi allowed is the box's for 7 days, and the agent hears so at
once. The ops channel hears of them in one post a day, "hi allowed 2
sites for the dev box by itself today", with **Keep** (an owner's allow,
for good) and **Undo** (off, and a no) for each; Keys, Sites on the dev page
has the same, with the days left. hi allows ten a day at most, and stands
aside while the app is frozen or paused, or an incident about the dev box
is open. A site a threat list names goes to the owners with a warning,
its **Allow** asks again, and the check stops until an owner turns it on.
Anything the check doesn't vouch for goes to the owners as above, the
post saying what hi found ("not allowed by itself, example.com was
registered 30 days ago"). A site an owner said no to is never checked.

```sh
hi app dev payments sites check          # how it stands, and what it allowed
hi app dev payments sites check off      # every ask to the owners
hi app dev payments sites check rules    # on again (the default), also after a pause
hi app dev payments sites check watch    # the rules, and a model watching
```

With `watch`, a decision model, [Gemini Decision
1](https://openrouter.ai/google/gemini-decision-1) on the app's
OpenRouter key, judges each ask the rules send to the owners for its rank
or age (never a file share, a claimable name, or a site a threat list
names). hi fetches the site's front page from the machine, through the
same check that keeps the box out of the network, and the model answers
five questions with a probability each: is it run by a known
organisation or project; can others publish there or catch what's sent;
does it fit the agent's reason and the task; does the page try to
instruct; is it a sign-in or payment page. The agent's reason and the
page are marked as written by others. hi records what the model would
have done, and `hi app dev <app> sites check` says how often it agreed
with the owners, and which sites it would have allowed that they said no
to. It allows nothing yet: that waits until it has agreed for a few
weeks. The page, the reason, and the task's title go to Google through
OpenRouter, about a tenth of a cent an ask.

The admin page has the same, in the app's Network.

A database on the internet that speaks TLS on MongoDB's port, 27017,
such as MongoDB Atlas, is allowed the same way, by the name in its
`mongodb+srv://` address. The box's DNS then gives that name, and the
shards its SRV record names, and the proxy joins the driver's connection
to the database with TLS end to end, so a certificate signs in as it
would anywhere. Give the dev box its own database user, not
production's: `hi app env <app> --dev` ([Keys and
settings](/guide/app/keys/)). A dev box started before hi v2.6.24 gets
its DNS when it starts again (`hi app dev <app> restart`).

A site inside the network is never allowed, from the page or by an
agent: names under `.local`, `.internal` and the like, and any name that
resolves to the machine, its LAN, NetBird's peers (100.64.0.0/10) or a
cloud's metadata address. The proxy checks the address it connects to as
well, so a name allowed once can't later be pointed inside.

On the machine, an admin allows sites as the page does, a database's name
too, and the box reaches them at once:

```sh
hi app dev payments allow cluster0.abcd.mongodb.net --why "the test database"
hi app dev payments allow                       # what's allowed, and asks waiting
hi app dev payments allow --remove cluster0.abcd.mongodb.net
```

The list is about accidents and casual leaks, not a wall: an agent can
send what it reads to any site it may reach, GitHub included. Allow a
site for what the work needs, and say no to one nobody can explain.

## The dev page

`/hi <app> dev` in the app's Slack channel sends an owner or a developer
a private link to the app's **dev page**, in a DM; their links from
`/hi <app>` have it too. They work for 14 days, and asking again ends the
old ones. A developer's page has no Data, Users, or Sign-in view, and none of the owners'
buttons ([below](#owners-developers-and-contributors)). When the machine
sends email (`hi server mail`), a page whose link has ended also takes
their email: hi sends a link and a six-digit code, each good once, for
15 minutes.

The page installs as an app of its own, named for the app, with hi5's
icon: in Chrome or Edge, **Install** in the address bar or the menu (on
Android, **Add to home screen**, then **Install**); in Safari on an
iPhone or iPad, **Share**, then **Add to Home Screen**; in Safari on a
Mac, **File**, then **Add to Dock**. It opens in its own window, signed
in as the link left you. When the link's 14 days are over, open your new
link once and the app is signed in again. A browser installs only a page
on https, such as the dev page on the machine's domain or a public
address; a NetBird address on plain http stays a page in the browser.

The page is the work, Chat or the terminal, with a panel on each side
of it, as an editor's side bars, their views by the icons along their
tops. The left has what goes into the app: **Tasks**, **Incidents**,
**Workspaces**, **Files**, **Search**, **Checks**, **Decisions**,
**Users** and **Sign-in** (owners), **Keys**, and **Knowledge**. The right
has what comes out of it: **Source control**, **Logs**, **Preview**,
**Publish**, **Data** (owners), **Cost**, **Developer cost**, **Usage**,
and **System**. Each panel's inner edge drags it wider (a double click puts
it back), its ✕ hides it, and the buttons at either end of the bar
show and hide them; the page remembers each one's view, width, and
whether it's shown. On a narrow screen they lie over the work, one at a
time. An icon has a number for what's waiting: the open tasks, the
open incidents, the workspaces, the files changed (Source control), the changes to
publish, and the sites the dev box asked for; Checks and Logs have a
dot.

- **Tasks:** the app's tasks: it opens on the task the chat's
  workspace was started for (its text, pictures, and comments, a note
  to add, and **Done ✓**), and **←** goes to the list, each task's
  number and title, with **Open** and **Closed** and a search by words,
  number, or who asked for it (the one who asked the lead in the
  channel, or filed it on the page, not the account the forge shows); a
  dot shows a task with a workspace, and its agent's state. **Start**
  sends the task to the workspace open in the chat, if it takes tasks and
  isn't one task's own, or to **Work**, as
  a message to its agent (since v2.6.480). The agent keeps what it
  learned from the tasks before. A busy agent gets it when its turn
  ends; a stopped one starts again on its last session. The first time,
  when Work isn't there, Start asks which agent (Claude Code or Codex;
  it remembers your last) and opens Work from dev. The task's note says
  who sent it where. A task in a workspace has **In Work** instead (or
  **Open**, for a workspace of its own), and **On Preview** once a
  change on the preview finishes it. With two or more not started,
  **Send all N tasks to Work** sends them in one message. A task's ⋯ has
  **Start in a new workspace…**, for work that must stay apart: its own
  branch (its number and a few words of its title), worktree, and agent.
  `hi app dev <app> start <task> --agent claude` does that on the
  machine. **+** files a task.
  The agent ends each commit message with a line that names the task,
  such as `Task: #13`. **Add to Preview** on Work asks which tasks the
  change finishes, with those its commits name ticked.
  **Done ✓** closes a task once it's done. Its workspace stays, with
  its agent and its session, for the next work (since v2.6.479).
  A closed task's ⋯ has **Reopen**.
- **The page's words** (since v2.6.192): work goes from its workspace
  to the **Preview**, the next version, then to production with
  **Publish**. The preview is what the commands and the rest of this
  guide call Stage, and the next version is dev (`hi dev preview`,
  `hi dev ship`, `hi dev logs stage`).
- **Work, a workspace that stays** (since v2.6.480): tasks go to one
  agent, one after another, in **Work** (branch `work`), so it builds up
  what it knows of the app instead of starting cold for each task:
  - **Start** on a task sends it to Work's agent as a message. The first
    Start opens Work.
  - The agent ends each commit message with `Task: #13`, so hi knows
    which tasks a change finishes.
  - **Add to Preview** takes Work's new commits to the preview, with the
    tasks they finish. Work stays, and hi brings its branch up to dev.
  - **Publish** closes the tasks of the version. Nothing closes Work by
    itself.
  - When the conversation grows long, **Compact** it, or start a **New
    session** ([below](#a-conversation-that-lasts)).
  - Work that must stay apart gets a workspace of its own: **Start in a
    new workspace…** in a task's ⋯.
- **Workspaces:** the work in the dev box. **Work** shows the tasks sent
  to it; a workspace of its own shows its task's title (its branch on
  hover) and number. Each has its agent, where it is ("Not on the
  preview yet", "On the preview ✓", "Published ✓"), and its next step:
  **Add to Preview**, or, for a task's own workspace, **Done ✓** once
  it's there. **Open** shows its chat, **Editor ↗** opens it in [your
  own editor](#your-own-editor), and its **⋯** has **Preview only this
  change** (in Pro mode) and **Discard…**; Work's has **Close
  workspace…** ([below](#beside-the-chat)). **+ New** is at the top. Its
  dot is its agent's state: working, waiting for someone, idle, or done.
  Claude Code, Codex, and Antigravity tell hi through their hooks, which
  hi sets in the dev box, so the page also says what Claude runs ("Running Bash,
  for 3 min") or waits for ("Waits for permission for Edit", "a
  question"); the chat's top bar says the same.
- **Needs you** (the bell in the top bar): the workspaces whose agent
  waits for someone, with what for and how long, then those done since
  you last looked; a click opens its chat. First come the incidents
  where the lead asks the people, then, for an owner, the sites an agent
  asked the dev box to reach, with **Allow** and **Say no** right there. **Notify me** there turns on
  the browser's notifications while the page is open. An agent that has
  waited ten minutes while nobody's active on the page sends one Slack
  DM, to whoever started its work, or else to the app's owners, with a
  link to its chat.
  An agent also says where its work stands in a line of its own
  ("tests pass; waiting for the API key", `hi dev note`), on its
  workspace and in Needs you.
- **Production and Preview** (the globe in the top bar): opens either in
  a new tab, with its address under its name.
- **Who's here** (the pills in the top bar): one for each owner and
  developer on the page now, as on the [admin
  page](/guide/app/admin/).
- **Vibe mode, Pro mode, and Canvas** (the sparkle in the top bar, beside
  the theme): how much of the page shows, each person's own choice, kept in
  their browser. Everyone starts in **Vibe**: Tasks, Incidents, and
  Workspaces on the left, Chat or the terminal in the middle, and Preview
  and Publish on the right. **Pro** shows everything: also Files, Search,
  Checks, Decisions, Users, Sign-in, Keys, Knowledge, Source control, Logs,
  Data, Cost, Developer cost, Usage, System, and
  **Editor ↗**. **Customize Vibe mode…** picks what Vibe shows, a box
  each. Something on the page that opens a view Vibe hides (a site's ask
  opens Keys) shows it, until another is picked. It's a view, not a
  right: every developer has the terminal and SSH. **Canvas** is another
  way to work, an experiment ([below](#canvas-draw-the-app)).
- **Panels** (the columns icon, before the sparkle): **Three panels**,
  the left panel, the chat, and the right panel; or two panels, one
  with every view, the left panel's first: **Chat left, panel right**,
  or **Panel left, chat right**. Each person's own, kept in their
  browser.
- **Theme** (the half-filled circle in the top bar): Orca, the
  default, or Claude, Paseo, Zinc, Midnight, Ghostty, Pure black, Light,
  or Auto, which follows the computer's light or dark (Light, or Orca).
  This browser keeps it, for the dev pages and the admin page alike.
- **Antigravity:** with the app's own Google sign-in for agy
  ([keys](keys.md)), Start and **+ New** offer it beside Claude Code and
  Codex. Chat shows its session and its questions as Claude Code's, and
  the workspace menu has its conversations, to resume.
- **Codex in Chat:** Chat shows Codex's session as it shows Claude
  Code's.
- **The workspace menu** (the top bar's one drop-down): each workspace,
  with its status dot, its agent, and the title of the session its agent
  runs now, which it opens; under it its earlier sessions, every
  agent's, newest first (three, then **Show all**), then **+ New**. An
  earlier session resumes there, `claude --resume`,
  `codex resume`, or `agy --conversation` in its terminal; when an agent
  runs there, hi asks first, then stops it with Ctrl+C. The open
  workspace has **New session here** under it (since v2.6.481).

- **Notes on a diff** (Source control): the **+** beside a line of a
  file's diff adds a note on it, for the agent; **Send to the agent**
  puts all of them in the chat's box as one message, each with its file
  and line, for you to add to and send. They wait in this browser until
  you send or clear them.
- **Decisions:** the project's `docs/decisions/`, the technical choices
  nobody should undo by accident, as cards: each one's number, when it
  was written, its title, and its first paragraph, newest first, with a
  search. A card opens to all of it, with **Edit** (its Markdown) and
  **Delete**; **New decision** writes one, numbered after the last and
  named from its title. Each change is a commit to the app's branch,
  with who made it, as the specs are: no review, and the agents read it
  from there. A save over a change someone made since you opened it is
  refused, so open it again and make yours on theirs.
- **The work:** herdr, the dev box's workspaces and agents, in the
  browser, the same ones as over SSH.
  Closing the tab leaves the agents working. Ctrl+V pastes there as in
  a desktop terminal, a picture too: the page puts it in the box and
  pastes its path, which Claude Code shows as `[Image #1]`. **Chat** shows a
  workspace's Claude Code session as a conversation instead, as Claude
  Code's web view does: its answers as Markdown, each run of tool calls
  folded into a line ("Ran 3 commands, read 2 files") that opens to the
  commands and what they gave, and what it's doing now. What you write
  goes to the agent as if typed in the terminal, so the chat and the
  terminal are one session; **Stop** presses Esc. Beside the box, the
  model and the effort the agent answers with (Opus 5.5, Medium) pick
  another from the next message, with the agent's own commands: Claude
  Code's `/model` and `/effort`, Codex's `/model` with `--reasoning`
  (for that session only), agy's `/model` and `/effort`. The picker shows
  only the model families and efforts the server's admins show: all but
  Claude's Fable and Codex's Astra unless they say otherwise, on the
  admin page's Server → Models for every app, or in an app's Agents for
  that app (`hi app models <name> show codex models sol,luna`). Each new
  Claude task starts on the coder's model and effort, as the admins set
  them on Agents. `/model` in the Terminal isn't limited.
  The picker is there unless the app's admin keeps them as they are
  (`hi app models <name> off`, or in the admin page's Agents). Paste a picture
  (Ctrl+V), drop a file on the box, or pick one with the clip, and it
  goes with the message: a small preview over the box until you send,
  then a file in the box's `~/hi/chat/<workspace>/` that the agent is
  told about. A long paste (a log, a stack trace) folds into a line,
  `[pasted text #1 +40 lines]`, that opens when clicked and goes whole
  when you send. Until you send, the message, its pictures and pastes
  too, is kept in your browser, so a reload or a restart doesn't lose
  it. When the agent asks
  something in the terminal (a permission, a choice, a few questions in
  a row), the question comes up in front of the page of the open workspace,
  and **Later** leaves it as a card at the end of the conversation:
  tap an option, tick boxes, or open **Type something** and answer in
  your own words, and hi presses the keys for you. Claude Code's
  questions show as Claude wrote them, from its transcript: each
  option's whole label, its description, and its preview (the box
  Claude Code draws beside the options), in monospace, each colour's
  hex code in its colour. It works for Codex's
  approvals and questions too, and **The terminal** under the card has
  the screen and its keys for anything else. A workspace whose agent stopped
  shows its last session, with **Resume this session**. The right
  panel is beside the chat, the terminal, and the open files. Beside
  the terminal it follows the workspace you open in
  Workspaces ([below](#beside-the-chat)).
  Under each response of the agent: **Copy** (the whole response),
  **Fork** (Claude Code only), ↑ to the start of the response, and the time. **Fork**
  starts a new chat from that response: hi copies the conversation up
  to the end of its turn into a new Claude Code session and resumes it
  in the workspace. The chat before stays in the session menu.
  **Ctrl+Enter** (⌘Enter) steers: the message goes now, not in the queue.
  At the end of a response that changed files, a card says how many and
  their lines (**2 changed files +40 −3**), each **Added** or **Edited**;
  a click on one shows its changes, and its Copy copies them.
  **Pictures** the session names show as thumbnails, as in Orca: a
  picture the agent read or wrote (a screenshot it took), or one a
  message names (`shots/after.png`), from the dev box's home or clone. A
  click shows it whole.
  **Queued**: a message you send while the agent works waits in a box
  above the chat's box. hi sends the next one when the agent's turn
  ends, also with the page closed. **Steer** sends one now: the agent
  reads it when its current step ends. ✕ takes one out.
  **Workers**: work Claude Code runs in the background (a command, an
  agent, a monitor) shows as a pill above the chat's box: **2 workers**.
  A click shows each one: what it runs and when it started. A worker
  goes away when Claude Code says it ended.
  **Rewind** is on each of your messages in Chat: under the message,
  with **Copy** and the time it was sent, when the pointer is on it. It
  goes back to before that message, as Claude Code's `/rewind` does: a
  dialog shows the files that go back, then **Code and chat**, **Chat
  only**, or **Code only**. hi presses `/rewind`'s keys in the
  terminal for you, checking at each step that Claude Code shows what
  the chat does, and backs out if not; the message comes back in the
  chat's box, to change and send again. Restored files go back whole,
  and what shell commands changed stays, as with `/rewind`. Codex keeps
  no checkpoints of the code, so its messages have no Rewind. The workspaces
  listed are the work: Work, a task's own, or one with an agent at work
  (herdr's home and the project's own clone stay in the terminal). With
  none, or with **+ New**, the chat has **Start something new**: the
  chat's own message box, where the chat's is, with the agent to pick
  (Claude Code, Codex, or Antigravity) in place of the model. Say what to
  do, pasting or attaching pictures as you go (each an **Image #1** pill
  that ✕, Backspace, or Delete takes out), and send (Enter): hi files it in Tasks,
  pictures and all, and sends it to Work, like Start on a task. Tick
  **In a new workspace** to give it the task's own branch and worktree
  from dev and a new agent, its chat open. It ships, and is done, like
  any task. The chat is the
  default; the page remembers your choice. hi trusts the worktree for
  the agent before it starts or resumes there, so Claude Code, Codex,
  and Antigravity never stop at "Trust this folder?" in the terminal.
- <a id="beside-the-chat"></a>**The panels' views** for the work:
  - **Files** is the chat's workspace's files, a tree whose folders
    open in place: its worktree, or dev's clone for the project's own
    workspace; the list at the top picks another. A changed file is in
    git's colour (orange changed, green new, red deleted) with its lines
    added and removed and git's letter, and a folder with changes in it
    has a dot. A file opens in a tab of its own after **Chat** and
    **Terminal**, as many as you like, and the page
    keeps them open: text and code to edit, Markdown with **Preview**
    (the project's own pictures, and its links to other files), and
    pictures; anything else downloads. **Save**, or Ctrl+S, writes it,
    keeping its line endings, and the tree and **Source control** show
    the change. A tab you haven't changed follows the file as Claude
    edits it; one with changes not saved says so when the file changes
    under it, and a save never replaces a change it hasn't seen unless
    you choose **Save mine over it**. A file the chat links to opens in
    a tab too. **Upload**, or files dropped on the tree, go into the
    folder last opened; a file that's there already is replaced only
    when you say so. It shows nothing outside the project, nor writes
    in its `.git`.
  - **Source control** is the workspace's branch, how it stands against
    dev, and its changes not committed: **Staged** and **Changes**, each
    file with its lines added and removed and git's letter (M changed,
    U new, D deleted, R renamed). A file opens to its diff. **+**
    stages, **−** unstages, and **↶** discards: the file goes back as
    the last commit has it, and a new one is deleted, after you say so.
    **Commit** commits what's staged, or with nothing staged
    (**Commit all**) every change, as the dev box's author, as the
    agents commit. Under it, the branch's last commits, those dev
    hasn't in green. Once it has commits dev hasn't, **Preview only
    this** and **Add to Preview** are there too.
  - **Search** finds a word, or with **.\*** a regular expression, in
    the workspace's files, new ones too, not those git ignores; **Aa**
    matches case. The matches are by file, and one opens its file in a
    tab at its line. It shows the first 500.
  - **Checks** are the project's `make check`, `test`, `lint`,
    `typecheck`, and `fix`, or without a Makefile those scripts of its
    `package.json`, run in the dev box on the workspace, one at a time,
    for at most half an hour. Their output comes as they run, and
    **Stop** ends one. One that fails has **Fix with Claude**, which
    puts the end of its output in the chat's box for you to send; the
    icon has a red dot until one passes.
  - **Logs** are what production or Stage prints (**Output**, its
    errors in red) and the requests its address served (**Requests**,
    with their status: a 5xx in red, a 4xx in yellow), as they come;
    **!** shows the errors only. **↗** puts the lines you selected, or
    the last 40, in the chat's box. A release starts a new box, and its
    output from the start. Paths only: a link's key is never in them.
    Behind another view, new lines pulse a dot on its icon, red when
    one of them is an error; opening Logs clears it.
  - **Preview** is Stage or production, on its own address, in the
    panel: **⌖** points at a part of the page for the chat, **↻** loads
    it again, **↗** opens it in a new tab, **⤢**
    gives it the whole screen, over the page's bar and the panel's
    icons, and **✕** or Esc puts it back. It loads again when something
    new goes on Stage. When the address sends it on to another name,
    such as a sign-in your IT team's proxy puts in front of the app, the
    page can't show that inside itself, says where it went, and offers
    **Sign in and come back**: the tab goes through the app's addresses,
    signs in there, and comes back, and the Preview shows the app from
    then on, for as long as that sign-in lasts. The agents see it too,
    with `hi dev web`. An app that doesn't let other pages show it stays blank
    here; **↗** still opens it. It opens on Stage. Beside the drop-down,
    one button takes the work along: **Merge N changes into preview**
    while work waits, then **Publish vN** once it's all on Stage, which
    shows production when the new version is out.
  - **⌖** (or Alt+S): hover the page to outline a part, click it, and it
    goes into the chat's message as a pill where your cursor is,
    `[@1 button "Pay now"]`; Shift-click takes more, Alt+↑ the part
    around it, Esc stops. Write around the pills ("make [@1 …] green")
    and send: the agent gets, for each, the page, where on it, its
    selector and HTML, its picture, and the files in the workspace it's
    likely written in. Backspace takes a pill whole; hovering one
    outlines its part again. On a plain-HTTP address it needs the helper
    on for that address.
- **Add to Preview**, beside a piece of work not on the preview yet,
  adds it to the next version (dev, `hi dev ship` in the box), with its
  task's title for the version's notes, and puts the next version on the
  preview. Changes not committed stay in the worktree ("Unsaved changes:
  ask the agent to commit them"). Add several pieces of work and try
  them together on the preview, then **Publish** them at once.
  **Try on Stage**, beside it in Publish (or **Preview only this
  change** in its **⋯**), shows that one alone on the preview, with a
  copy of production's data at most an hour old, and adds nothing (`hi dev preview`);
  **Try on Stage again** once it has commits since. **Restore** puts
  the preview back as it was.

  When a piece of work changes the same lines as a change already on the
  preview, Add to Preview opens a dialog that stays until you choose:
  - **Ask the agent to combine them:** its agent brings in what's on
    the preview, makes both changes work together (asking you when they
    can't both be kept), and adds it again (`hi dev ship`). Its chat
    opens.
  - **Take out "…" and add this one instead**, when the change on the
    preview last is the one in the way: one step, which leaves the
    preview as it was if this one still doesn't go in. The change taken
    out stays in its workspace, "Taken out of the preview", and **Add
    again** puts it back.
  - **Ask for help in Slack:** hi posts what went wrong in the app's
    channel, to its other developers (its owners, when it has none), with the
    details and the branch.
  - **Cancel.** Under them, **Details, for whoever helps** has what git
    said. Other errors adding work open the same dialog, with **Ask
    for help in Slack** and **Cancel**.

  ```
  Add to Preview             it joins the next version; the preview shows that
  Try on Stage               the preview shows only it (nothing is added)
  Restore                    the preview shows the next version again
  Publish v16                the next version goes to production
  ```
- **Done ✓**, beside a task's own workspace in Workspaces, ends it once
  it's on the preview: its worktree, its herdr
  workspace with the agent in it, and its branch go, and its task closes
  ("Shipped into dev as t-31"). With work not on the preview, or unsaved
  changes, it's **Discard…** in its **⋯** instead, which asks first.
  `hi app dev <app> finish <branch>` does the same on the machine.
  Work has no Done ✓: **Close workspace…** in its ⋯ removes it, and its
  open tasks go back to Start.
- **After Add to Preview**, the workspace stays, and hi brings its
  branch up to dev when it has nothing else in it: the next work there
  starts from what dev has (since v2.6.479).
- **Publish:** at the top, **From your work to production**, top to
  bottom: the work **Not on the preview yet**, each with **Add to
  Preview** (and with two or more, **Merge N changes into preview**,
  which adds each in turn; one that clashes has its agent asked to
  combine them, which adds it when it's done); the **Preview** with its address, what it shows (the next
  version, "v15 + 2 changes", and those changes, each with who added
  it, who started its work when someone else did, its number and when;
  or "Shows only …" with
  **Restore**), and **Publish v16**; and **Production**,
  the version everyone uses. Under it:
  - **Publish v16** puts the next version in production, with notes
    drafted from its changes. **Notify in Slack** posts it in the app's
    channel (off by default). It also offers to close the
    tasks in the version ("Released in v16"), checked by default. The
    workspaces stay, for the next work (since v2.6.479).
    Owners and developers publish; at the first, only an owner may
    **Start production with a copy of the preview's data**. **Clear
    the preview (back to v15)**, an owner's, drops what was added since
    (see [Dev and production](/guide/app/releases/)).
  - **Published versions**, each with **Roll back**, of the code, or the
    code and its data.
  - **Addresses** (owners): each address's internal link and whether
    its NetBird peer has joined; **Make public** puts one on the
    internet too, with its link's key, and **Internal only** takes it
    off again. Both are an owner's click. The ops channel hears when
    one is made public.
- **Data:** production's data and Stage's side by side: how much
  each holds, when it was last written, and what Stage's is a copy
  of. Then what you can do with them:
  - **Copy production's data to the preview**, a fresh copy now; what
    Stage wrote itself is kept once, apart.
  - **Copy the preview's data to production**, with a snapshot of
    production's first.
  - **Take a snapshot now**, and the newest snapshots. Putting the app
    back as it was in one is an admin's, on the machine:
    `hi app restore <app> <snapshot>`.
  - **Start the preview empty at each publish**, for an app whose
    people's data Stage shouldn't show.
- **System:** what production runs, what dev has, Stage, backups,
  incidents, and jobs, and what an owner decides:
  - **The helper**, **On the preview** and **In production**.
  - **Rules for the app's jobs**, added and removed.

  Each click is the yes, logged with your name.
- **Incidents:** what went wrong in production, and the advisories in its
  packages (see [When something goes wrong](/guide/app/incidents/)):
  - **Incidents:** each open one has **Start work** (a task, and an agent
    on it), **Make a task**, **Note**, and **Close**. Its **⋯** has
    **Same as another incident…** and, for owners, **Restart production**
    or **Restart the preview**.
  - **Advisories:** **Start work** makes a task to update the package.
    Owners also have **Ignore…**, **Security patches** (**On their own**,
    **Ask first**, or **Off**), and **Release patch**.
- **Keys:** the keys, the settings, and what the dev box reaches:
  - **SSH key**: yours, for the dev box.
  - **Env variables**: the app's settings, its API keys among them, by
    name. An owner sets one for the dev box, preview, and production, for
    the preview and production, or for one of the three. The value is
    typed, a file (32 KB at most), or a shared key an admin gave the app.
    Nobody sees a value after that. The dev box's agents get a change at
    its next restart.
  - **Keys and sign-ins** (owners): whose OpenRouter key and Claude,
    ChatGPT, and Antigravity sign-ins the app uses, and the command an
    admin runs to change each.
  - **Sites**: the agents' asks, what the owners allowed, and what the box
    was refused lately (see
    [Sites the box reaches](#sites-the-box-reaches)); and **Web reads**,
    what the app reads through [Firecrawl](/guide/app/web/).

In the terminal, **Ctrl+Shift+F** (⌘F on a Mac), or the ⌕ at its
corner, finds a word in the scrollback: Enter for the next, Shift+Enter
for the one before, Esc to close. Links in it open in a tab, emoji and
Chinese, Japanese, or Korean characters take their right width, and a
picture shown with iTerm's protocol (`timg -p i`) shows in it.

On a phone or a tablet, a bar of keys
under the terminal has what a touch keyboard may lack: Paste, Esc, Tab,
Shift+Tab, Enter, the arrows, Space, Backspace, Del, Ctrl+C, Ctrl+D, and
a Ctrl that goes with the next key you type, such as Ctrl then R. It
stays above the keyboard while you type.

### Talk with the coder

The microphone at the top of the page starts a talk: you speak, a voice answers,
and what you ask for goes to the coder as a message that starts with "By
voice". An admin turns it on, for the admins first
(`hi server talk on`).

It reaches the whole page, not only the workspace that is open:

- "How is the login page going?" "Did the tests pass?" "Which tasks are left?"
- "Start on task twelve in a workspace of its own." "Write down a task for the
  export."
- "Go to the prices workspace." "Tell the coder on the login page to add a
  reset link."
- "Show me the logs." "Which file has this text?" "Draw me three ideas for the
  start page."

It also uses the preview for you: it clicks, types, chooses, drags and scrolls there.
So you can have it try what the coder just made:

- "Fill in the form with made-up values, save it, and tell me what happens."
- "Go to the orders page and drag the first one to Done."
- "That gave an error. Tell the coder what you did and what you saw."

Good to know:

- **Show my screen** lets the voice see this tab, another window or the whole
  screen. Try the app, and say what you want: "make this button green, and why
  is the list empty?".
- Click a part with **⌖** first, and it goes along with what you say.
- An arrow shows where it clicks in the preview. Click or press a key yourself, and
  it stops. It hears of errors in the page and of requests that fail.
- It uses only the preview, which has its own copy of the data. Production it only
  reads. It types no passwords and can't choose a file from your computer.
- When the coder works, your message waits until its turn ends, as when you
  type.
- The voice says when the coder is done, and reads its questions to you. Answer
  by voice, or on the page.
- It pauses after two minutes of silence, or ten while the coder works. Your
  microphone is off then. It still tells you when the coder is done.
- On an iPad or an iPhone, another app that plays takes the sound. The voice comes back
  after it, or with **Take it back**.
- To publish, put work on the preview, finish or discard it, roll back, or allow a
  website, it opens the question on the page and tells you what it asks. Press the
  button, or say it: "yes, publish it". It presses only after you have spoken since
  the question came up.
- An owner can have it change who gets in, and who works on the app: "only the Slack
  channel on Stage", "let Anna Berg open production too", "make Bo a developer". The
  page shows what it is now and what it becomes. Say yes or press **Change it**.
  Nothing changes before that. An admin of the machine changes the owners.
- It can't change keys, limits, or the settings in the other panels. It opens the
  panel for you.
- Files that keys are kept in, such as `.env`, stay closed to it.

Your voice, your screen while you show it, what the coder says, and what the voice
looks up for you (tasks, code, logs, the text of the preview, the names of who may open the app) go to Google through OpenRouter. What looks
like a key is taken out. hi keeps no sound and no pictures. It costs about a dollar an
hour, with the app's own OpenRouter key. More: [Talk](/guide/chat/#talk).

### Connect a program

Claude Code, Codex, or another program on your own computer can work with this app
for you, also when the page is closed. It must speak
[MCP](https://modelcontextprotocol.io), and reach the dev page's address.

Open **Keys → Programs** (in Pro mode). Say what the program is called, what it can
do, where, and how long the key works. Then copy the line for Claude Code or for
Codex into a terminal. The key is shown once.

- It looks at the tasks, the workspaces, the code, the checks and the logs, and tells
  the coders what to do. Each of its messages begins with its name: "From Claude
  Code:".
- A key can be for one workspace only, or only to look.
- **It can't publish, add work to the preview, discard work, roll back or allow a
  website.** It asks you: a card comes on the page, or a message in Slack when you
  don't look at the page. You press the button.
- **What it reads leaves hi.** The program gets it, and so does the company of the
  model that it uses. It never gets keys or the values of Env variables, and files
  such as `.env` stay closed.
- The key is yours. It stops when you end it, and when you aren't an owner or a
  developer of the app any more.

### Canvas: draw the app

An experiment, since v2.6.484. Pick **Canvas** in the mode menu (the
sparkle in the top bar). The page becomes a board: you draw the app as
parts, and agents build them. Vibe and Pro stay as they are, and you can
go back at any time. Everyone who works on the app sees the same board.

**Start.** On an empty board, write what you want to make and press Enter.
An agent draws it as parts, in about 15 seconds. Nothing is built yet.

- Its questions are on the board, as notes, and in the line over the box.
  **See the talk** opens its chat.
- Not right? Write what to change: "no page, only the alert". Or change a
  part yourself.
- One Undo takes back the whole drawing.
- **Build at once** draws nothing: an agent starts on what you wrote, as
  with Start something new.

The agent that draws has a workspace of its own, **Canvas**. It stays, and
remembers what you talked about. It writes no code and ships nothing.

**The app has something already?** Press **Draw this app** on the empty
board, or **Draw it** under Not on the board. The agent reads the app's map
and its code, and draws its pages, data, jobs and outside services.

**Draw it yourself:**

- Double-click anywhere: a new part. Write its name.
- Beside the board, say what it should do, and its kind: a page, data, a
  job, a service outside the app, or only a part.
- Drag from the round handle at a part's side to another part: the first
  uses the second. Drop it where nothing is, and a new part is there.
- A note or a pencil drawing beside a part belongs to it. It moves with
  the part, and the agent gets it: the drawing as a picture.

**Start from a picture or a file** (since v2.6.490). Click an empty place
on the board. Then paste a screenshot, or drop files there.

- Each one is an idea on the board. A picture shows itself. A screenshot
  waits for its name: write it, and press Enter.
- **Make it a:** Page, Data, Job, or Outside service. It is then a part,
  and you can build it. Nothing builds it before that.
- Its agent gets the file, and looks at it first. Under **What it should
  do**, write what the picture does not say.
- **More for the same part:** drop files on it, or pick it and paste. **Add
  pictures or files** in About does the same, on a phone too.
- **A picture for a part beside it:** draw a line between them. The
  picture goes with the part.
- **Draw on a picture** with the pencil to show what you mean. The agent
  sees your lines on it.
- A part that is in the app already: the file goes into the box. Write
  what to change, and send it.
- One file is 50 MB at most, a part has 20 at most, and the board 500 MB.

**Start from a web page or a text** (since v2.6.491). Paste a link or a
text on the board, or drag it there from another window. It is an idea, as
a picture is.

- **A link:** hi reads the page once, in some seconds. Its card shows a
  picture of it. The agent gets that picture and the page's text.
- **Use it here** opens the page itself in its card. Scroll and click in
  it. Some sites do not allow that: **Open it** opens them in a tab.
- You are not signed in on a page in a card, on most sites.
- **hi cannot read it?** This is so for pages inside your network, behind a
  sign-in, or closed to robots. The card can still show the page to you,
  but the agent sees only its address. Take a screenshot, pick the card,
  and paste it.
- **A text:** its card shows how it begins. The agent gets all of it. Good
  for a mail, terms, or a list of wishes.
- **Cells from a sheet** come as a table and a picture, on one card.
- With a part picked, what you paste goes on that part.

**Build.** **Build it** builds one part, and the parts it uses first.
**Build all**, at the top right, builds every idea on the board; point at
it to see who builds what, in which order. hi makes a task of each part.

- Joined parts go to one agent, one after another, in Work.
- A part with no line gets a workspace and an agent of its own.
- At most three agents work at a time. The rest waits for its turn, and hi
  starts it when an agent is done. You can close the page.
- A part that waits says so. Click it: **Build it now** does not wait for
  the others, **Don't build it** takes it out.
- One part, built by itself, starts at once.
- An agent that asks something keeps its turn until you answer.

**Read the board.** You see what is real:

| You see | It is |
| --- | --- |
| Blue pencil and handwriting | An idea. Nothing is built. |
| Ink going round it, and an agent's name | An agent builds it now. |
| Blue pencil, "Waits: …" | The same agent does another part first. |
| Blue pencil, "Waits for its turn" | Three agents work already. |
| A red ring | The agent asks you something. Click it. |
| Drawn in ink | Done, not on Stage yet. **Add … to Preview**, with the work's name, puts it there. |
| Yellow over the name | On Stage, to try. |
| Solid | Live, with its version. |
| Solid, with pencil going round it | Live, and being changed. |

**Agents use the board too.** `hi dev canvas` in the dev box shows it and
draws on it: `hi dev canvas help` lists the commands. The agent that builds
a part writes there which files it is in; you see them under **About**.

**See the app itself.** A page that is on Stage or live shows a picture of
itself on its part. Your browser takes the pictures, one page at a time, and
hi keeps none of them.

- **Use it here** opens the page itself in its part, to click in. Esc goes
  back to the board.
- **↻ Refresh**, over the page, loads it again. When the app restarts, hi
  says so and loads the page by itself as soon as the app answers.
- **⌖ Point at something**, over the page: click a button or a table, and it
  goes into what you write, with its picture.
- A page with no picture has no address yet, an address with a gap
  (`/orders/:id`), or a sign-in page in front.
- **A job** shows its last run, or the error that stopped it, when it
  [reports to hi](/guide/app/incidents/).
- **A service outside** says which setting production lacks.
- An open incident puts a red ring on the part that has its task or its job.

**Answer on the board.** When an agent asks something, its question stands
at the part, with the answers as buttons. **Answer in your own words** opens
the chat.

**An agent's name moves.** It stands at the part it builds. When the agent
changes a file of another part, it goes there, with the file's name. Codex
does not say which file it changes: its name stays at its part.

**Look back.** The clock, at the bottom left, has the board as it was at
each release, from v2.6.487 on. Parts that were new or changed in that
version say so. You can only look; **Back to now** or Esc ends it.

**Is the board still true?** is under the clock too. An agent compares the
board with the app: it draws what is missing, corrects what moved, and
leaves a note at a part the app no longer has. It takes nothing off the
board. One Undo takes all of it back.

**Change a part.** Pick it. The box at the bottom now talks to it: what you
write becomes a task, for the agent that has its work. While an agent
works on the part, its chat is beside the board.

**Work on it together.** Others who have the board open are on it, each in
their color (since v2.6.488):

- You see their pointer, and a frame round the part they picked. "Olga
  writes" means that they change its words.
- A part that someone drags moves for you too. New parts and words are
  there at once.
- Two people can write in one part. In the same field, the last words
  written stay.
- Your pointer is not kept, and nobody sees it when you use Vibe or Pro.

**The board as a list.** The button at the bottom left shows the parts as a
list, and back. A phone starts with the list; hi remembers your choice in
this browser.

- What needs you is at the top: questions, then problems. What is live is
  at the bottom.
- Click a part for the same panel as on the board. Answer an agent's
  question in the list.
- **Uses**, under About, joins two parts without drawing a line. It is
  there on the board too.
- It works with the keys alone: Tab to a part, Enter to open it, Esc to go
  back. A screen reader says when a part asks something, stops, is done, or
  is live.

**Not on the board**, at the bottom left, lists the open tasks and the work
that belong to no part. Drag one onto the board, or onto its part.

- **Keys:** V move, A part, N note, P pencil, / the box, Shift+1 all of
  it, Delete, Ctrl+Z. Hold Shift and drag to pick many.
- **Move and zoom:** drag the board, or use the wheel; Ctrl and the wheel
  zoom. Two fingers on a phone.
- Undo is for the board only. It never stops an agent or takes back work.
- To take a part off the board changes no code and closes no task.
- The board is in the app's folder with hi, not in the repository, and in
  every [snapshot](/guide/app/folder/#snapshots-and-restore).

### A conversation that lasts

Work's agent keeps one conversation from task to task (since v2.6.481):

- **How full it is:** the ring beside the model in Chat's message box,
  with a percent. It turns amber at 70% and red at 90%. It measures
  against where the agent compacted on its own before in this session.
  Before that, it measures against the window the agent compacts
  within (since v2.6.482):
  - Claude Code, on its default `/autocompact auto`: 400k tokens for
    Claude's models with a 1M window. It compacts at about 367k.
    `/autocompact 1M` in the terminal moves that to about 967k; the
    gauge follows once the conversation is past 400k.
  - Codex: the model's window, which Codex says.
- **Compacting on its own:** Claude Code compacts when the conversation
  reaches that point. It also compacts a long conversation (200k tokens
  or more) left idle, unless its `idleCompaction` setting is off.
- **Compact** (a click on the ring): the agent sums up the conversation
  and goes on from the summary (its own `/compact`). Between tasks is
  the best time. A busy agent compacts when its current step ends.
- **New session** (beside Compact, or **New session here** in the
  workspace menu): the agent ends, and starts again with an empty
  conversation, in the same workspace and on the same branch. Its first
  message names the open tasks sent there and asks it to look at where
  the work stands. The old session stays in the menu, to resume.
- **A stopped agent** (the box restarted, someone typed `/exit`) starts
  again on its last session when the next task arrives.

### The work in Slack

`/hi dev here` in the app's channel opens a Slack window on the dev
box's work (`/hi payments dev here` in any channel). It is for the
app's owners and developers, and only you see it.

- **Work:** pick the work to follow: Work, each workspace of its own,
  and each agent at work, as the dev page's Workspaces lists them. It opens on the
  work that runs now.
- **＋ Start something new**, at the end of the Work list: write what
  to do, pick the agent, and **Start**. hi files it as a task and sends
  it to the work the window follows, or to Work (the agent picked opens
  Work when it isn't there); the window then follows it. A box with no
  work opens on this.
- **The steps,** newest first, under the message box: what people
  wrote, what the agent said, and each tool call in a line: ✅ done, ❌
  failed, … running. The window follows the work while it is open, every
  few seconds. Slack shows a redrawn window from its top, so what is new
  is where you look.
- **A question** from the agent shows its options as buttons.
- **Message the agent** and **Send**: the agent gets it at once, or at
  the end of its turn while it works. The window stays open.
- **Open the dev page** has the whole session.

The window stops following after an hour; type `/hi dev here` again.
Slack sets the window's width. In the desktop app, the pop-out icon at
its top opens it in a window of its own.
`/hi dev` still sends your link to the dev page in a DM.

## Getting in over SSH

Owners and developers reach the dev box over SSH on your NetBird network,
at the app's peer, named `<app>`:

```bash
ssh box@orbit            # then: herdr
herdr --remote box@orbit # or from your own herdr
```

`hi app dev <app>` prints the name. An older app's peer may be named
`<app>-dev` (`ssh box@orbit-dev`). Several people may attach to the same
agent; they coordinate between themselves.

### Your own editor

Any editor that works over SSH works on the dev box. On the dev page,
**Editor ↗** beside a workspace (in Workspaces, and in the top bar for
the chat's) opens it there, on its worktree in the box. Before there's
any work, Workspaces lists the project's own clone (`/box/repo`) with
it, and the top bar opens that:

- **VS Code, Cursor, Zed:** a link; the browser asks your computer's
  editor to open it. VS Code needs Microsoft's **Remote - SSH**
  extension; the others have theirs built in. After the first, the
  button says your editor's name and opens it straight away; **▾** has
  the others.
- **[Orca](https://github.com/stablyai/orca):** the host, the user, and
  the project to type in, with Copy. Add the target, then the project
  `/box/repo` on it: each workspace on the page is one of its worktrees,
  which Orca hides until **Non-Orca worktrees, Show**.
- **Anything else over SSH** (a terminal, JetBrains Gateway, another
  editor): the `ssh` line for the workspace, and its host, port, user,
  and folder, each with Copy. The Keys view has the plain
  `ssh box@<peer>` line with Copy too.

These four bring their server to the dev box from your computer when
the box can't download it, so they need no site added. Another editor
may need its own sites in the box (Keys, Sites).

**Set up once**, in the same dialog:

1. Your SSH key in the dev box ([below](#owners-and-their-keys); developers
   paste theirs on the dev page's Keys view).
2. Your computer on the app's NetBird network, in a group that reaches
   the app's peer on port 22: your IT team's.
3. For an editor that lists the hosts in your SSH config (Orca, VS
   Code's Remote Explorer, JetBrains), and for a key ssh doesn't try by
   itself, this in `~/.ssh/config`, which the dialog has with your app's
   names:

   ```
   Host hi-orbit orbit.corp.example
     HostName orbit.corp.example
     User box
     # IdentityFile ~/.ssh/id_ed25519
   ```

The first time, your editor asks whether to trust the dev box; the
dialog shows its key's fingerprint (`SHA256:…`) to compare. Each editor
then puts its own server in the dev box, in a minute or so, and keeps it
there for the next time; the app's snapshots leave those out. The agents
keep working whether an editor is connected or not, and what you change
in the editor is in the workspace for them at once. Vibe mode hides
**Editor ↗** unless it's customized to show it.

### Joining NetBird

The app is on your NetBird network as one peer, such as
`orbit.corp.example`: production on port 80 (`http://orbit.corp.example/`), Stage
on 8080, the dev page on 8888, and SSH to the dev box on 22. An older
app's peer keeps its name, `orbit-dev`; rename it in NetBird's
dashboard if you like, and hi follows.
`hi app new` asks for a NetBird setup key at the end; for an app made
before, run `hi app dev <app> netbird`. In NetBird's dashboard:

1. **Add Peer → Server:** a one-off key, not ephemeral, with an
   auto-group such as `hi-orbit`.
2. **Access Control:** a policy from the people's group to that group,
   TCP ports 80 and 8080 (and 443 once the addresses are on https,
   below), and one from the group of its owners and developers, TCP
   8888 and 22 (and 443 on https).

hi uses the key once. After that the peer stays the same, with the same
name and address, also when it is replaced; hi doesn't keep the key, and
the peer's identity stays out of snapshots.

### A name for each address

Some IT teams keep names by hand and won't put several ports on one name.
Give each address a name of its own, which they keep:

```sh
hi app addresses payments names payments.example.com --https
# production payments.example.com, Stage stage.payments.example.com,
# the dev page dev.payments.example.com
hi app addresses payments names production=payments.example.com stage=staging.example.com dev=payments-dev.example.com
hi app addresses payments                  # the names, and what to ask the IT team for
```

They can point the names either way, and hi takes both at once:

- **A records** to the app's NetBird address, all on port 80: hi sends
  each name to its address. NetBird's policies then can't keep anyone off
  the dev page by its port; the dev page's own links do.
- **Their reverse proxy** (NetBird's reverse-proxy services, or their
  own), each name to the app's NetBird peer and its port: production
  80, Stage 8080, the dev page 8888. The dev page's port can stay closed
  to everyone but the owners' and developers' group.

`--https` is for TLS ended in front of hi, by their proxy: hi serves http,
and its links say https. Without it, the links say http.

**Stage** is the address where dev is tried before a release. `hi dev`
and some of hi's output still call it the preview, and `hi app`'s
commands take `stage` and `preview` both (`hi app data <app> stage
empty`, `--stage`).

### The addresses on https

On their NetBird names the addresses are plain http, which browsers keep
some things from: the clipboard's buttons, and the app's own use of
them. Give the machine a
domain of yours, and every app's production, Stage, and dev page move
to https, with a certificate browsers trust and nothing to install on
anyone's devices. An app stays off it when its setup said so, or after
`hi app addresses <app> netbird` (or a host name your IT team keeps):

```sh
hi net domain dev.example.com --dns gandi     # asks for the provider's token, then an email
hi net domain --email ops@example.com         # the email alone, later
```

The email is optional: Let's Encrypt writes to it if the certificate's
renewal keeps failing, well before it ends.

- **The names:** production is `https://<app>.dev.example.com/`,
  Stage `https://<app>-stage.dev.example.com/` (`<app>-preview`, its
  name before v2.6.275, still works for now), and the dev page
  `https://<app>-dev.dev.example.com/`. hi keeps their records in the
  domain's DNS, pointing at the app's NetBird address: anyone can look
  the names up, but only the network reaches them. The http addresses on
  the NetBird name keep working.
- **The certificate:** one for `*.dev.example.com` from Let's Encrypt,
  which hi gets by putting a TXT record in the zone (DNS-01) and renews
  before it ends. Nothing reaches the machine from outside, and the app
  names stay out of the certificates' public logs.
- **The DNS provider** is a setting: Gandi, Cloudflare, Amazon Route 53,
  Hetzner, DigitalOcean, Google Cloud DNS (`--dns googleclouddns
  --key-file <key.json>`, a service account's key), or a DNS server of
  your own that takes RFC 2136 updates. Give hi a token that may change only that zone's records; it
  stays on the machine, in the server's [vault](/guide/reference/vault/),
  encrypted. To move to another provider, run the command again with it.
- **NetBird:** the people's and the owners' Access Control policies need
  TCP 443 to the app's peer. The three names share that port, so the
  people can reach the dev page's name too; it still asks for an owner's
  link, as on its NetBird name. The peer starts again once when the
  addresses move, which ends SSH sessions to the dev box; the agents and
  the app keep running.

The owners get the dev page's new link in their DMs; `/hi <app> dev`
gives it too, and the dev page's Addresses show production's and
Stage's. `hi net domain` says what's set, and `hi net domain --unset`
puts the addresses back on their NetBird names (the records hi made stay
in the zone).

### On the office network, without the VPN

An app is reached through its NetBird peer, so people need the VPN even
at the office. An **entrance** is a second way in: a listener on an
address of the machine's own, such as its address on the office network.

```sh
hi net entrance add lan --listen 10.0.0.10:443   # or --listen eth0:443, the interface's address
hi app entrances payments lan on                 # production and Stage; --dev adds the dev page
hi app entrances payments                        # where the app is reachable, and by which names
hi net entrance                                  # the machine's entrances, and the apps on each
```

- **One service** answers for all the entrances: `hi-entrance.service`,
  a user service. It finds the app by the name in the request, and
  passes the request to the app's service. If it stops, the apps keep
  running, and their NetBird addresses keep working.
- **The names stay the same.** The entrance uses the app's names: on
  the machine's domain, or the names your IT team keeps. With
  `hi app entrances <app> <entrance> on`, hi prints the DNS records the
  office's devices need: each name, pointing at the entrance's address.
  The VPN keeps the NetBird address.
- **Sign-in.** On the NetBird peer, NetBird's Access Control decides who
  gets in. On an entrance it doesn't, so by default people always sign
  in (`--gate signin`). An app with no sign-in of its own
  (`hi app users`) then lets in the members of the Slack workspace, not
  its guests. The dev page's Sign-in panel and `hi app users` say so.
  `--gate app` uses the app's own setting instead, and needs `--allow`
  with the networks that may connect: no other network reaches any app
  through that entrance. To change an entrance, add it again with the
  same name; the apps on it stay on it.
- **TLS.** By default the entrance uses the machine's domain and its
  certificate (`hi net domain`). Behind a proxy that ends TLS, use
  `--tls none --https`, and `--trust-proxy <address>` so the entrance
  takes the visitor's address from the proxy.
- **Port 443.** hi runs without root. If the machine lets users listen
  only from port 1024 up, `hi net entrance add` prints the one command
  an admin runs, or listen on a higher port and have your IT team
  forward 443 to it.
- **The visitor's address** is real on an entrance, so the sign-in's
  limits and the app's own logs see who connected.

#### Two answers for one name: DNS views

One name can lead to the office address for people at the office, and to
the app's NetBird peer for people on the VPN. Each place the names are
kept is a **DNS view**, with the entrance its records lead to. The
machine's domain is the view `public`. At first it leads to the peers,
as it always has.

```sh
hi net dns add vpn --by-hand --netbird --check-with netbird   # a NetBird DNS zone an admin keeps
hi net dns show vpn          # the records to add in NetBird's dashboard, and which are there
hi net dns point public lan  # the public names of the apps on lan lead to the office address
hi net dns                   # the views, and the apps that wait for records
```

- **hi writes** the views on a provider: `--domain` (the zone of
  `hi net domain`) and `--provider <kind>` (another DNS server, such as
  the office's; hi asks for its token).
- **An admin keeps** a view `--by-hand`. `hi net dns show <view>` lists
  the records. With `--netbird` it uses the words of NetBird's dashboard
  (DNS → Zones). hi doesn't use NetBird's API for DNS.
- **hi checks** a view kept by hand with `--check-with`: a DNS server
  that answers as the view does. `netbird` is NetBird's resolver on the
  machine. It sees the zone only if the machine's own peer is in one of
  the zone's distribution groups. Without `--check-with`, an admin runs
  `hi net dns done <view>` once the records are there. When the
  machine's peer stays out of the zone, the admin vouches for one app
  at a time: `hi net dns done <view> <app>`.
- **Nobody loses an app.** Before a name moves away from the app's peer
  in one view, every other view that leads it to the peer must have its
  record. Until then the name stays at the peer, and
  `hi app entrances <app>` says what it waits for. Taking an app off an
  entrance moves its names back to the peer at once.
- **The other apps** keep their public names at their peers. A view
  other than the domain's has no record for an app that isn't on its
  entrance.
- **Devices that don't ask NetBird's DNS** get the public answer: NetBird
  with its DNS turned off, Android with Private DNS, browsers with their
  own DNS over HTTPS. Away from the office, that answer leads nowhere.
  On Windows, check with `Resolve-DnsName`, not `nslookup`.
- **Some DNS servers drop public answers with private addresses.** Before
  you point `public` at an office address, check from a device on the
  office network: `nslookup 10.1.2.3.nip.io` should give `10.1.2.3`.

### Owners, developers, and contributors

| Who | Set by | What they do |
|---|---|---|
| **Owners** | An admin of the machine (`hi app owners`) | Everything on the dev page and in the dev box, and production: releases, rollbacks, its data and settings, keys, sites, addresses, and who is a developer |
| **Developers** | An owner, on the dev page's Users view, or `hi app access <app> <ID> developer` | Build as owners do: the dev box, its agents' Chat, the terminal, files, SSH, the preview, adding to it, and publishing to production. Rollbacks and production's data and settings stay the owners'. How much of the dev page they see is their own choice: Vibe mode or Pro mode (below). Pro Devs and Vibe Devs, the two levels until v2.6.202, are both developers now |
| **Contributors** | An owner, on the dev page's Users view, or `hi app access` | Report bugs as tasks: to the lead in Slack, or from the app's [helper](/guide/app/helper/) signed in with their own link. They never reach the dev page or the dev box |
| **Viewers** | Whoever can open the app | Use it, with the helper's Ask and Feedback |

Terminal, an agent's chat, starting a task, uploading files, and SSH
are one level, not separate switches: they all run in the same dev box. A developer also has the dev
box's broker role, so **a developer can read production's data** through
Stage, with their own work on it, since Stage runs on a copy of it,
unless Stage starts empty (`hi app data <app> stage empty`).
The page says so when an owner makes someone a developer.

Nobody has a level for being in the app's channel. The dev page's **Users**
view (owners) lists everyone with a level and everyone in the channel,
owners first, with a radio per level and a search box. An admin changes
the owners. Without a level, someone can use the app and ask the lead
questions in the channel, but the lead files no tasks for them, and
`/hi <app>` gives them no link, unless the app's sign-in lets them in
(`hi app users`).

```bash
hi app access orbit                            # who is which, and their SSH keys
hi app access orbit U07ANNA001 developer      # a developer (pro and vibe say it too); also on the dev page: Users
hi app access orbit U07ANNA001 contributor    # no longer a developer: key and links end
hi app access orbit U07CLEO001 contributor     # may report bugs as tasks
hi app access orbit U07CLEO001 none            # no level: their links end
hi app access orbit key U07ANNA001 "$(cat ~/.ssh/id_ed25519.pub)"
```

Taking away someone's level counts at once: their next click is refused,
and an open terminal closes within seconds. Developers paste
their own SSH key on the dev page's Keys view; NetBird's policy for the
dev box has to let them reach it, as for the owners.

### Owners and their keys

An admin of the machine manages the owners, and each owner gives a public
SSH key once, on the dev page or here:

```bash
hi app owners orbit                             # the owners, and whose key the box has
hi app owners orbit add U07ANNA001
hi app owners orbit key U07ANNA001 "$(cat ~/.ssh/id_ed25519.pub)"
hi app owners orbit key U07ANNA001 --remove    # take a key out, such as a lost laptop's
hi app owners orbit remove U07ANNA001          # no longer an owner: key and links end
```

A new key replaces the old one at once. If the dev box's own host key
should change, `hi app dev orbit new-host-key` makes a new one; owners'
ssh then warns once that it changed.

## Commands

| Command | What it does |
|---|---|
| `hi app dev <app>` | Whether the dev box runs, its NetBird name, the owners' keys, and how to get in |
| `hi app dev <app> start <task> [--agent claude\|codex]` | A task's own branch, worktree, and herdr workspace in the dev box (the page's Start sends to Work instead) |
| `hi app dev <app> finish <branch> [--discard]` | Once it's shipped: its worktree, workspace, and branch go, and its task closes |
| `hi app dev <app> restart` | A new dev box; herdr brings the agents' conversations back |
| `hi app dev <app> netbird [<key file>]` | Join the app's NetBird network with a setup key (asked for, or from a file) |
| `hi app dev <app> new-host-key` | A new SSH host key for the dev box |
| `hi app owners <app> [add\|remove <member ID>]` | The app's owners, who build in the dev box |
| `hi app owners <app> key <member ID> <public key>\|--remove` | An owner's SSH key for the dev box |
| `hi app task <app> [list\|show\|add\|comment\|close]` | The app's tasks, on the machine |
| `hi dev preview [<branch>\|--dev]` | In the box: a branch on Stage; `--dev` puts dev back on it |
| `hi dev ship [<branch>] [-m <title>] [--task <n>]` | In the box: a branch into dev |
| `hi dev branches [--fetch]` | In the box: the branches people pushed to GitHub or GitLab from their own machines (`origin/pushed/<branch>` after `git fetch origin`) |
| `hi dev preview --pushed <branch>`, `hi dev ship --pushed <branch>` | In the box: a pushed branch on Stage, or into dev as its author's work |
| `hi app branches <app> [--fetch]` | On the machine: the branches pushed to the app's project |
| `hi dev status` | In the box: what runs where |
| `hi dev web` | In the box: where the people see the agent (the dev page and its Preview), the addresses, what each name points at and answers the machine, and what the Preview couldn't show |
| `hi dev say [--thread <ts>] <text\|->` | In the box: a message in the app's channel |
| `hi dev note "<a line>"` \| `--clear` | In the box: the agent's line on where its workspace's work stands, on the dev page and in Needs you, until the next |
| `hi dev memory [show <id>…\|recall "<…>"\|keep "<title>" "<fact>" [--always] [--replace <id>]\|rm <id>]` | In the box: what the agents learned about the app and share |
| `hi dev allow <site> --why <what for> [--wait]` | In the box: ask the owners for a site the proxy refused; alone, what's allowed and refused |
| `hi dev task [list\|show\|add\|comment\|edit\|close\|files]` | In the box: the app's tasks |
| `hi dev review [--with claude\|codex] [<notes>]` | In the box: a second opinion on the branch from the other agent |
| `hi dev deep-review --budget <usd>` | In the box: a multi-agent review of the project (also `list`, `show`, `stop`) |
| `hi dev brainstorm <question file\|->` | In the box: several agents' ideas (also `list`, `show`, `stop`) |
| `hi dev agy "<task>" [--file <path>]...` | In the box: Google's Antigravity makes images, media, or research on the machine, into `~/hi/agy/<id>/` (also `show`) |
| `hi dev data [fork]` | In the box: the app's data; a new fork for Stage |
| `hi dev settings [KEY=VALUE\|KEY\|--unset KEY]` | In the box: the settings' names; Stage's own values (`KEY` alone takes the value from stdin) |
| `hi dev incidents [<id>]` | In the box: incidents and what hi recorded |
| `hi dev incidents note\|close\|same <id>` | In the box: add a note, close one that is fixed, or join two |
| `hi dev advisories` | In the box: the advisories in production's packages |
| `hi dev patch [ship]` | In the box: hi's security patches; `ship` hands one to hi to check |
| `hi dev knowledge [messages\|file\|search\|recall\|ask\|docs\|read]` | In the box: the app's knowledge, and reading a document into text |
| `hi dev canvas [show\|files\|apply\|set\|line\|note\|rm]` | In the box: the app's board |
| `hi dev logs [stage\|production] [--lines N] [--since 30m] [--grep text]` | In the box: the app's own output, production by default, its settings' values masked |
| `hi dev jobs [stage\|production]` | In the box: the app's jobs and workers |
| `hi dev tools stage\|production [<tool> [<json>\|-]]` | In the box: the app's MCP tools (production: only those that read), or one tool's answer; `hi dev mcp` is the same over stdio |
| `hi dev upstream` | In the box, for an adopted project: where dev stands against the original, and its branches and tags into the box's clone |
| `hi dev propose <work> <description file\|->` | In the box, for an adopted project: offer shipped work to the original, as a draft pull request |
