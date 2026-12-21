# A workspace is not a task: tasks go into lasting work

Status: Approved (2026-12-21), with the owner's four decisions (at the
end). Release 1 built in v2.6.479, release 2 in v2.6.480, release 3
in v2.6.481: see "As built".

Dependencies: [hi_app_dev.md](hi_app_dev.md) (the dev box, herdr,
ship, Finish), [hi_app_dev_orca.md](hi_app_dev_orca.md) (sessions in
Chat, resume), [hi_app_incidents_dev.md](hi_app_incidents_dev.md) (a
task's link to its incident), [hi_app_lead_steps.md](hi_app_lead_steps.md)
(the lead starts a task from Slack), [hi_slack_dev_window.md](hi_slack_dev_window.md)
(Start something new in Slack).

## Goal

- **One session that lasts.** The agent keeps what it learned about the
  app from one task to the next. Starting a task is not a new worktree,
  a new branch and a new agent, with nothing remembered.
- **Start is instant.** A task goes into the workspace that is open, as
  a message to its agent, queued if the agent is busy.
- **Nothing removes a workspace by itself.** Publish and Done ✓ close
  tasks. A workspace goes only when someone closes it.
- **Parallel work is still there**, when someone asks for it: a new
  workspace, as today.

## What happens today

Each task is a piece of work of its own. Start on task #12 makes branch
`12-chart-misses-the-last-day` from dev, a worktree for it, a herdr
workspace, and a new agent that reads the task (`appDevStartIn`).

- **The branch is the link.** The page finds a task's workspace by the
  number at the start of the branch (`spaceFor`, `ticketOf` in
  dev.js), Finish closes the task named by the branch
  (`appDevFinish`), incidents find the change that fixed them the same
  way (`appTicketShipped`), and the lead in Slack reads it to start
  "one task at a time" (`appDevTaskInProgress`).
- **Publish removes workspaces.** Its dialog has "Then close the tasks
  of …, and remove their workspaces", checked by default (`openRelease`,
  `cleanUp` in dev.js). Done ✓ on a task whose work is in dev does the
  same for that one.
- **The session goes with the worktree.** Claude Code and Codex keep a
  conversation by the folder it ran in. A new worktree for each task is
  a new folder, so each task starts with an agent that knows nothing,
  and closing the worktree leaves no folder to resume in.

What already fits lasting work:

- **Ship keeps the branch.** It merges the dev box's branch into dev
  with `--no-ff` (`mergeDevBranch`). The same branch can ship again:
  the next merge takes only its new commits.
- **A message reaches a running agent**, or waits for the end of its
  turn when it is busy (`devWatchSend`, `devQueueAdd`).
- **Both agents resume with a first message**: `claude --continue
  "<text>"` and `codex resume --last "<text>"`.

## The flow, after

Olga opens the dev page. The Tasks list has #11, #12 and #13. She
presses **Start** on #11. No workspace is open, so hi opens **Work**,
a lasting workspace on branch `work`, with Claude Code told to work on
#11. She presses **Start** on #12 while Claude is busy: the task waits
in Work's queue and goes in when Claude's turn ends. Each task's button
now says **In Work**.

Claude commits #11 with `Task: #11` as the last line of its message.
Olga presses **Add to Preview**. hi reads the commits and shows "This
finishes #11". After the merge, Work's branch is brought up to dev, so
the next task starts from what dev has. Task #11 says **On Preview**.

On Friday Olga publishes v14. The dialog says "Close the tasks in this
version: #11, #12", checked. Both close with "Released in v14". Work
stays, with its agent and its session, for Monday.

## 1. Work: a lasting workspace

- **One for the app.** Branch `work`, workspace label "Work", made from
  dev the first time a task needs it. Everyone sends tasks there, and so
  does the lead in Slack.
- **More when asked.** "Start in a new workspace" on a task, and
  Start something new's "In a new workspace", make one as today: a
  branch named after the task, its own worktree and agent. A second
  lasting workspace is `work-2`, from + New in Workspaces.
- **Its folder stays the same** (`~/.herdr/worktrees/repo/work`), so the
  agent's sessions are there to resume.
- **Its agent** is the one chosen when it opens. The page remembers the
  last choice, as Start does now.

## 2. Start sends a task into the open workspace

- **Start** on a task sends it to the workspace open in Chat, if it is
  one a task can go into: a worktree, not a security patch or an
  inspection of a pushed branch. Otherwise it goes to Work, which opens
  if it isn't there.
- **The message** says the task, how to read it, and how to mark it:
  "Next, task #13: Hide the cell references. Read it with hi dev task
  show 13, and ask me what isn't clear. Bring the branch up to dev
  first if it is behind (git fetch origin && git merge origin/dev). End
  each commit message for it with the line `Task: #13`." The task's
  incident or advisory brief and its files follow, as today.
- **Busy agent:** the message waits in the workspace's queue, as Chat's
  messages do, and the page says so. **No agent running:** hi starts the
  workspace's agent on its last session with the message
  (`claude --continue`, `codex resume --last`), or a new one when it has
  none.
- **hi keeps where each task went** (`dev/sent.json`: task, branch, who,
  when) and notes it on the task: "Sent to Work by Olga on the dev page."
  A task goes back to Start when it closes, or when its workspace closes
  before its work is in dev.
- **Send all.** Under the list, "Send all 3 tasks to Work" sends every
  task shown that isn't in a workspace, in one message, one task after
  another. It replaces v2.6.478's "Solve all N tasks in one task".
  Combined tasks made before still close the tasks they cover.

## 3. Which tasks a change finishes: `Task: #N`

- **The agent marks its commits** with a last line `Task: #13` (or
  `Task: #11, #13`), as the message asked. The marks travel with the
  commits, so they work for a pushed branch too.
- **At ship, hi reads them** in the commits that are new to dev, and
  keeps them on the change: `tickets` in its record (`t-5`).
- **Add to Preview shows them**, ticked, with the workspace's other
  open tasks not ticked, to change before the merge. `hi dev ship --task
  13` does the same from the box.
- **A task's own workspace** (branch `13-…`) finishes #13 when its
  commits name no task, as today.
- **Each task named is told:** "In dev as t-5, on Preview. hi closes it
  with the release." Its button says **On Preview**.
- **Incidents** follow the change's tasks into production, not the
  branch's name (`appTicketShipped`).

## 4. Tasks close at Publish

- Publish's checkbox becomes **"Close the tasks in this version: #11,
  #12"**, checked by default. They are the tasks of the changes the
  version adds. hi closes each with "Released in v14."
- **No workspace is removed.**
- **Done ✓ on a task** closes that task, at any time, with a note. It
  never removes a workspace.
- **Closing a workspace** is in its ⋯ menu: "Close workspace…". It asks
  first when the workspace has work that dev hasn't. A task's own
  workspace (branch `13-…`) keeps Done ✓ beside it, as today.

## 5. The branch keeps up with dev

- **After a ship**, hi brings the workspace's branch up to dev when its
  worktree has no other changes: a fast-forward to the merge it just
  made, so the next task starts from what dev has, others' work too.
- **When it can't** (new commits, changes not committed), it leaves the
  branch, and the next task's message says to merge dev first.
- **A conflict** at ship is the agent's to settle in the workspace, as
  now: Add to Preview says the files and the command.

## 6. Slack

- **The lead** sends a task to Work, instead of starting a workspace.
  "One task at a time from the channel" goes: a second task waits in
  Work's queue. It answers "Task #13 is sent to Work in the dev box"
  (or "… and waits for the agent's current step").
- **Start something new** in the Slack window and on the page files the
  task and sends it to the workspace followed, or to Work. "In a new
  workspace" is the way to a workspace of its own.

## 7. A session that lasts

- **Resume, not restart.** A lasting workspace's agent that stopped (the
  box restarted, someone typed /exit) comes back on its last session
  when the next task arrives.
- **Compaction is the agent's own.** Claude Code and Codex compact a
  conversation when it fills. The page shows how full Work's session is,
  and a **Compact** button sends `/compact` between tasks. (Claude Code
  also compacts a long conversation left idle, by default: its
  `idleCompaction` setting. hi doesn't depend on it either way.)
- **A fresh start is a click:** "New session" in Chat's session menu,
  in the same workspace.

## Older workspaces

Workspaces made before keep their branch named after their task, and
work as they do now: their task is found by the branch, Done ✓ beside
them finishes them and closes the task. New tasks don't make them
unless someone asks for a new workspace.

## Releases

1. **Nothing removes a workspace by itself.** Publish's checkbox closes
   the version's tasks and keeps the workspaces. Done ✓ on a task
   closes only the task. After a ship, hi brings a clean workspace's
   branch up to dev. (Tasks are still found by branch here.)
2. **Tasks go into Work.** Work; Start, Send all and the lead send into
   a workspace; `dev/sent.json`; `Task: #N` read at ship and kept on the
   change; Add to Preview's task list; In Work and On Preview in Tasks;
   Publish and incidents by the change's tasks; Start something new into
   Work.
3. **A session that lasts.** How full the session is; Compact; the
   guide (site/guide/app/dev.md) rewritten for lasting work. (Resuming
   with the task's message came in release 2.)

## Tests

- Release 1: the release closes the tasks of its changes, by branch,
  and leaves the workspaces; Done ✓ on a task with a workspace leaves
  the workspace; a ship fast-forwards a clean worktree and leaves one
  with new commits.
- Release 2: Start with no workspace opens Work and starts its agent
  with the message; Start with a busy agent queues; a second Start
  sends into the same workspace; the lead sends instead of refusing a
  second task; trailers are read, deduplicated, and limited to the new
  commits; the page's ticks replace them; a task's own branch with no
  trailer finishes its task; Publish closes by the change's tasks;
  `appTicketShipped` finds a task shipped from Work; closing a
  workspace sends its unshipped tasks back to Start.
- Release 2 (resume): an agent not running resumes on the folder's
  newest session; a workspace with no session starts a new one.
- Release 3: the gauge reads the latest answer's tokens, on from where
  it last read, and a compaction with the size it happened at; Compact
  sends /compact or queues it; New session stops the agent and starts
  it again with the open tasks sent there.
- The page, in headless Chromium: Start, In Work, On Preview, Send all,
  the Publish checkbox.

## Decisions (2026-12-21)

1. **A task closes at Publish**, for the tasks in the version, checked
   by default, and by Done ✓ at any time. Not when it reaches Preview.
2. **One shared Work workspace** for the app. Everyone and the lead send
   there; more workspaces only when someone asks.
3. **The agent marks its commits** with `Task: #N`; Add to Preview shows
   what it found, to confirm or change.
4. **"Solve all in one task" becomes "Send all to the workspace"**: no
   combined task. Combined tasks made before still close their tasks.

## Not in this

- **Take-out on a lasting branch.** Taking a change out of dev reverts
  its merge. When the branch is then brought up to dev, the revert comes
  with it, and the workspace has the change out too. "Add it again" picks
  the change by its record, as now (`appBranchTakenOut`), not by the
  branch's head. Release 2 tests this; a smarter way waits for a case.
- **Two people in one session.** Work is shared: two people's tasks
  queue in one conversation. A team that wants its own sessions makes
  more workspaces.
- **Other kinds of work stay apart**: security patches (made from
  production), inspections of pushed branches, and pushed branches each
  keep a workspace of their own.

## As built (v2.6.479): release 1

- **Publish** sends `close_tasks`; `release()` closes the tasks of the
  release's changes after the incidents hear (`closeReleasedTasks`), not
  for a rollback. A change's tasks are its `tickets`, else its branch's
  number (`appChangeTickets`); a combined task's covered tasks close
  with it. The dialog lists the open ones ("Close the tasks in this
  version: #1 and #2"); `cleanUp` and its Finish calls are gone.
- **Done ✓ on a task** asks for a note and closes it. It never calls
  Finish. Done ✓ beside a task's own workspace, in Workspaces, still
  does.
- **After a ship** of a dev box branch, `catchUpDevBranch` fast-forwards
  its worktree to dev when the worktree is clean and still at the
  commit that shipped. `hi dev ship` and Add to Preview say so; `hi dev
  ship` no longer says to press Done ✓.
- Tests stub the dev box in `setupAppTest`, as a ship now asks it.

## As built (v2.6.480): release 2

- **Work** is branch `work`, made by `appDevOpenWork` from dev, with
  `herdr worktree create`. A `work` branch with no workspace (hi lost
  it) is renamed `work-kept-<time>` first, so its commits stay.
- **Sending** is `sendTasks` (`POST api/send`; developers may): open
  tasks only, 30 at most, into the workspace named, else Work, which
  opens with the agent asked for. Its agent gets one message
  (`appDevSendMessage`): the tasks, how to read them, to merge dev first
  when behind, and to end commits with `Task: #N`, then each task's
  incident or advisory brief and files. A waiting agent gets it at once
  (`appDevChatPrompt`); a working or blocked one, or one asking
  something, gets it from the chat's queue; a stopped one starts again
  with it on the folder's newest session (`claude --resume <id>`,
  `codex resume <id>`; a new agent when there is none). Each task's
  note says who sent it where.
- **Where each task went** is `dev-sent.json` in the app's folder: task,
  branch, who, when. `api/tickets` gives the open ones as `sent`; Finish
  forgets the branch's.
- **Ship** reads the `Task:` lines of the commits new to dev
  (`appDevCommitTickets`: `Task: #13`, `Task: #11, #13`, `Task: #13 and
  #14`, any case, a line of its own) unless the page's ticks or `hi dev
  ship --task` say them (`tickets_set`), keeps them on the change
  (`appTask.Tickets`), takes its title from theirs when none was given,
  and notes on each task that it is in dev. A change added again after a
  take-out keeps its tasks.
- **Add to Preview** on a workspace that isn't one task's asks first
  (`GET api/ship/tasks`): the tasks its commits name, ticked, and the
  others sent into it, not ticked. Merge into preview takes the
  commits' word.
- **The page:** Start sends to the workspace open in Chat when it takes
  tasks and isn't one task's own, else to Work; the Start dialog asks
  for the agent only when Work isn't there. Rows say In Work, Open (a
  workspace of its own), On Preview, or Start; "Send all N tasks to
  Work" replaces "Solve all in one task"; the task's ⋯ has "Start in a
  new workspace…". Workspaces shows Work's tasks, and "Close
  workspace…" in its ⋯ instead of Done ✓. Changes from a lasting branch
  are each their own in Publish (`sameWork` groups only a task's own
  branch). Start something new sends to Work unless "In a new
  workspace" is ticked; combining a pushed branch keeps a workspace of
  its own.
- **Slack:** the lead's `hi app task start` sends to Work; a task already
  in a workspace says where; a second waits in the queue. The Slack
  window's Start something new sends to the work it follows (when that
  isn't one task's own) or to Work.
- **Incidents and advisories:** Start work sends the new task to Work;
  `appTicketShipped` finds a task's change by `appChangeTickets`.
- **The agents' instructions** (`appDevInstructions`, the hi-dev-ship
  skill) and the lead's hi-team skill say Work, `Task: #N`, and that the
  workspace stays.
- **Gone:** `POST api/ticket/combine` and `appDevCombineTickets` (decision
  4). Combined tasks made before still close the tasks they cover.
- **Not changed:** `hi app dev <app> start <task>` on the machine still
  makes a task's own workspace.

## As built (v2.6.481): release 3

- **How full** (`app_devcontext.go`): `api/chat` gives `context`:
  `tokens` (the latest answer's input, with the cache read and written,
  for Claude Code; Codex's `last_token_usage.input_tokens`), `window`
  (1M for Claude's models since Opus 4.6 and Sonnet 4.6, 200k before, by
  the model the latest answer names; Codex's `model_context_window`),
  `compacted` (a `compact_boundary`, or Codex's `compacted`, since the
  last answer; tokens are then the size after), and `auto` (the size
  Claude Code last compacted at on its own, from `preTokens`). hi reads
  each session's file on from where it last stopped, so a poll costs
  only what was written since. agy says nothing, and shows no gauge.
- **The gauge** is a ring and a percent beside the picker in Chat's
  box, against `auto` when Claude Code compacted on its own before in
  the session (in testing it did at 368k of a 1M window), else the
  window. Amber from 70%, red from 90%. A click opens the conversation's
  dialog: what it holds, **Compact**, **New session**.
- **Compact** (`POST api/chat/compact`; developers may): `/compact` by
  `herdr agent prompt` when the agent waits, else into the chat's queue.
  No agent running: refused, as it compacts when it runs again.
- **New session** (`POST api/chat/new-session`; developers may; also
  **New session here** in the workspace menu, for the open workspace):
  the agent ends as Ctrl+C ends it, then starts again (Claude Code on
  the admins' model and effort, or Codex), with a first message: the
  branch, the open tasks sent to the workspace, and to look at `git
  status` and `git log` and wait. Its conversation starts at once, so
  the chat follows it. A workspace with no worktree of its own has none.
- **The guide** says Work's flow in one place ("Work, a workspace that
  stays") and has a section "A conversation that lasts".
- **Not in it:** hi doesn't compact by itself; a gauge in Workspaces.

## Fixed in v2.6.482

- The gauge measured a Claude session against the model's 1M window
  until it had compacted once. Claude Code's default auto-compact window
  for a 1M model is 400k, where it compacts at about 367k (its docs, and
  the 367,711 seen in testing), so a session about to compact showed
  37%. `context.limit` is now that window: 400k for a model with a 1M
  window, the model's window otherwise, and the model's window once a
  conversation is past 400k (someone ran `/autocompact 1M`). hi sets no
  compaction option in the dev box.
- Release 3 said Claude Code doesn't compact while idle. It does, by
  default, for conversations of 200k tokens or more (`idleCompaction`,
  `CLAUDE_CODE_IDLE_COMPACT_MIN_TOKENS`). The guide says so now.
