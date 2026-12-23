---
name: hi-dev-ship
description: Put work from this hi app's dev box on the app's preview, and ship it into dev. Use when the user wants to see a branch running with real data, try a change on the preview, share it with the team, merge or ship work, or asks how work gets to production. Covers hi dev preview and hi dev ship.
---

# Preview and ship from the dev box

You are in a hi app's **dev box**. The project is a clone in `/box/repo`.
Most work happens in **Work**, a workspace that lasts (branch `work`):
people send it one task after another, from the dev page or Slack, and
it ships many times. Work that must stay apart has its own branch and
worktree (`herdr worktree create --cwd /box/repo --branch <name>`). Your
commits stay in this clone until you ship them. There is no `git push`:
the app's repository is `origin`, read-only.

## How work moves

1. **Build and commit** on the work's branch. Run the tests first. End
   each commit message with a line that names the task it is for:
   `Task: #13` (or `Task: #11, #13`). hi reads these lines when it ships,
   to know which tasks the change finishes.
2. **Preview:** `hi dev preview` (the current branch) or `hi dev preview <branch>`.
   It puts the branch on the app's preview address, and prints the link.
   When it is new work there and the preview's data is over 1 hour old, the
   preview first gets a fresh copy of production's data, so the change is
   tried on real data (the hi-dev-data skill says when not). Give the user
   the link and say what to look at. The preview is one address: while it
   shows the branch it doesn't show dev, and trying it changes nothing in
   dev. `hi dev preview --dev` puts dev back on it, as Show dev on the
   dev page does.
3. **Ship:** `hi dev ship -m "<what it does, in a line the team understands>"`.
   It merges the branch into dev, records it as work with the tasks its
   commits name (`--task 13` says them instead), and puts dev on the
   preview. Ship only when the user says so. The people usually press
   **Add to Preview** on the dev page instead.
4. **Production** moves when an owner or a developer releases dev, on the
   dev page. (hi also releases a security patch of its own: the
   hi-dev-incidents skill.) You can't release,
   roll back, or restore from here, and shouldn't try another way.

After a ship, hi brings the branch up to dev when nothing else is in it.
When it can't (new commits, changes not committed), bring dev in before
the next task: `git fetch origin && git merge origin/<the app's branch>`.

## Branches people push from their own machines

Developers may also work on their own computers and push branches to the
app's GitHub or GitLab project. hi fetches them every 2 minutes on the
machine; you never reach GitHub or GitLab from the box, and don't need
to (don't ask to allow gitlab.com or github.com for this).

- `hi dev branches` lists them: who pushed, the commits dev hasn't, the
  files. `--fetch` makes hi look again now.
- `git fetch origin` brings them into the clone as
  `origin/pushed/<branch>`: read, test, or review them there.
- `hi dev preview --pushed <branch>` puts one on the preview as pushed;
  `hi dev ship --pushed <branch> -m "<title>"` adds it to dev as its
  author's work. Only when the user says so. People usually do both from
  the dev page.
- A workspace whose branch starts with `inspect/` is the dev page's
  **Inspect**: a checkout of a pushed branch to read, run, and explain.
  Don't commit there, and `hi dev ship` refuses it. Add the pushed branch
  itself with `hi dev ship --pushed <branch>`, once the user says so.
- Asked to combine one that conflicts with dev: in your worktree,
  `git fetch origin && git merge origin/pushed/<branch>`, resolve, test,
  and `hi dev ship` your branch.

## When the work is done

A shipped task closes when an owner or a developer publishes a version
with it (Publish's "Close the tasks in this version"), or with **Done ✓**
on the task. The workspace stays, with you in it, for the next task:
don't remove your own worktree. A workspace of its own for one task
(its branch starts with the task's number) has **Done ✓** beside it in
Workspaces, which removes it once its work is on the preview.

## When something goes wrong

- **Is it working on Stage or production?** Look, don't guess, and don't
  curl their addresses (they answer only the sign-in page):
  `hi dev jobs` (the app's jobs and workers: state, progress, last
  error), `hi dev logs [stage|production] --since 1h --grep <text>` (the
  app's own output, its settings masked), and `hi dev tools production`
  then `hi dev tools production <tool> '<json>'` (the app's MCP tools: on
  production only those that read). Production is the default; say
  `stage` for the preview. All of it only reads.

- **Conflicts:** `hi dev ship` says which files. Rebase on dev
  (`git fetch origin && git rebase origin/<branch>`), fix, test, ship again.
- **"adds ... to trustedDependencies"** or **"advisory known to be
  exploited":** the box can't ship that. Use another package or a fixed
  version, or tell the user an admin of the machine has to merge it.
- **"the app's service isn't answering":** it is restarting; try again in
  a minute.
- **A site the box can't reach** (a 403 from its proxy, "not allowed"): ask
  the app's owners for it right away, saying what it's for in a line, and
  wait for their answer:
  `hi dev allow query1.finance.yahoo.com --why "daily price history for the game" --wait`.
  They see it on the dev page and in the channel, and allow it with a tap;
  the box reaches it at once. If they say no, or don't answer in time, tell
  the user and carry on without it; never work around the proxy. Sites
  inside the network (the machine, its LAN, NetBird) are never allowed.
  The app's own Stage, the organisation's sites, and the usual downloads
  (packages, Playwright's browsers, Debian's and Ubuntu's packages) need
  no ask; the app's production does. Ask for the sites a piece of work
  needs together, one after another: they share one post. hi checks each
  site first and may allow it at once ("Allowed by hi's check for 7
  days"): then carry on, no need to wait. Say plainly what the site is
  for; the owners read it.
- **A database on the internet** that speaks TLS on MongoDB's port
  (27017), such as MongoDB Atlas: ask for its name the same way (the host
  in `mongodb+srv://<host>/`). Once it's allowed, the box's DNS gives it
  and the driver connects as it would anywhere; the shards its SRV record
  names come with it.
