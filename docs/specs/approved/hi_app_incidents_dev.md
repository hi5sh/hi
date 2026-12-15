# Incidents and advisories on the dev page: see them, start work, close them

Status: Approved (2026-12-15), with the two decisions at the end. Built
in v2.6.462: see "As built".

Dependencies: [hi_app_jobs.md](hi_app_jobs.md) (incidents, the lead's
commands), [hi_watch.md](hi_watch.md) (the watcher, advisories, who is
told), [hi_app_dev.md](hi_app_dev.md) (the dev box, tasks, workspaces),
[hi_app_dev_view.md](hi_app_dev_view.md) (what the dev box reads),
[hi_slack_one_ops_channel.md](hi_slack_one_ops_channel.md) (App Ops and
the server's ops channel).

## Goal

- **A developer sees the app's incidents and advisories** on the dev
  page, in Vibe mode too, with a count of the open ones.
- **A developer can start work on one** from where they see it, as they
  start work on a task.
- **Work done for an incident closes it** once that work is in
  production and the cause is gone. Nobody has to remember to close it.
- **The app's people see only the app's work.** What only an admin of
  the machine can fix is marked as such, and the lead isn't woken for it.

## What happens today

These numbers come from one app on a dev machine, "reports" on dev1,
from October to December 2026.

- **The dev page hides incidents.** Open incidents are at the bottom of
  the System pane (`helper/dev/page.html`, `incidents-box`). System has
  no badge, and Vibe mode, the default, hides it. The only buttons are
  Restart and Close, for owners. Asked by an owner where the list is,
  the dev box's agent couldn't say.
- **The dev page doesn't show advisories at all**, and `hi dev` has no
  command for them. Only the admin page lists them.
- **The dev box can only read incidents** (`hi dev incidents`). An owner
  in the dev page's chat asked it to close five incidents it had checked
  were fixed. It couldn't.
- **Nothing links an incident to the work that fixes it.** The lead
  raised a stalled job as an alert. The fix went through two tasks, was
  merged and released. The lead's last note said "don't close on the
  merge; check production after the release". Nothing told the incident
  when the release happened, so it stayed "waiting" for 7 weeks. The
  lead raised the same stall three more times, and each is a separate
  incident.
- **The machine's incidents go into the app's list.** The app's watcher
  opens an app incident for every event. It ignores `Tell`, the flag
  that says the app can act (`tellLocal` in `app_watch_local.go`). On
  one day the app got 18 incidents for the machine's kernel, each with
  the same fix (`apt full-upgrade` and a reboot). The lead was woken for
  each one and asked the owners 18 times. Since then the kernel's
  advisories share one incident (`advisoryGrouped`), but that incident
  still wakes the lead, which can't fix it.

## Why not a task for every incident

We considered opening a task for each incident and closing it when the
incident closes. We don't, because:

- **Most incidents are short.** The app had 95 incidents in two months.
  Most closed on their own within hours: a DNS blip, a site that
  answered 429. As tasks, they would bury the real work.
- **Tasks can be public.** For an app on GitHub or GitLab, a task is an
  issue there. An open advisory is a hole that isn't fixed yet, and an
  issue in a public repository announces it. Incident details also hold
  production's logs and items.
- **They end differently.** An incident ends when its cause is gone, and
  hi can often check that. A task ends when its work is done. A merge
  isn't a fix in production. If each one closed the other, things would
  close wrongly in both directions.
- **Some aren't the app's work** (the kernel, hi's base image).

A task is still made when a person starts work on an incident (release
2). That is how all work on the dev page goes: Start something new files
a task too.

## Who acts

Every incident gets one more field, `acts`: `app` or `machine`. hi sets
it when it opens the incident, from what opened it:

| What opened it | Acts | Why |
|---|---|---|
| a job, production down, workers stuck, a member's failed task | app | as now |
| `hi app alert` (the lead, a member) | app | as now |
| an advisory in the app's own packages | app | the app's lockfile has the fix |
| unknown software (`undeclared`, `uncovered`) | app | the fix is a lockfile in the project |
| restarts, out of memory, disk, spend | app | as now: the lead and the developers can act |
| an advisory in the machine's kernel | machine | `apt full-upgrade` and a reboot, with sudo |
| an advisory in hi's base image | machine | `hi app rebuild` on the machine |
| an advisory in the memory image | machine | `hi update` on the machine |
| a missed snapshot or offsite copy | machine | the machine's backups, set by an admin |
| the key used outside hi | machine | already not told to the lead |

An incident for the machine:

- **doesn't wake the lead.** The lead can't act, and it only asks the
  owners to ask someone else;
- **goes to the server's ops channel** (`appServerOpsFeed`), where the
  admins are. The app's ops channel gets one line with the link, so the
  app's people know why something may stop for a reboot;
- **stays in the app's record**, marked `machine`, so the app's history
  stays whole;
- **says which command an admin runs**, and "ask your IT team", as it
  does now.

Incidents from before this have no `acts`. hi reads them as `app`.

## The Incidents pane

A new pane on the dev page, in the left panel after Tasks:

- **Icon and badge.** A warning icon, as on the admin page. The badge
  counts the open incidents with `acts: app`. The pane shows in Vibe
  mode too.
- **Incidents list.** Open first, then those waiting for a person, then
  the last month's closed ones, folded. Each row shows its number, type,
  title, when it opened, and its last event.
- **Advisories list.** Production's matches in the app's own packages:
  the advisory, the package and version, the fixed version, and why it
  matters (exploited, critical, EPSS). Ignored ones are folded, with who
  ignored each one and why.
- **For the machine's admins.** Open `machine` incidents, in a short
  list below the others: read-only, no badge, with the command an admin
  runs.

Buttons on an app incident:

| Button | Who | What it does |
|---|---|---|
| Start work | developers, owners | release 2 |
| Make a task | developers, owners | release 2 |
| Note | developers, owners | a line in the incident's record and thread |
| Restart | owners | as in the System pane now |
| Close | see question 2 | asks why; the reason goes in the record and thread |

Buttons on an advisory: Start work, and Ignore (owners: asks why, then
does what `hi app advisory ignore` does).

Other changes:

- **System pane.** It loses its incident list, and keeps one line: "3
  open incidents, in Incidents".
- **Needs you (the bell).** It also lists incidents that wait for a
  person, where the lead asked the owners (`waiting`).

## Starting work from an incident

**Start work** opens the dialog that starts a task: pick an agent, then
Start. hi then:

1. Files a task for it. On hi's own tasks, the task holds the incident's
   title and detail. On GitHub or GitLab, the task holds only the type
   and number ("Security update, incident i-40"). The details stay on
   the machine, where `hi dev incidents i-40` reads them.
2. Starts the task's workspace and agent, as Start does for any task.
   The agent's first message names the incident, says to read it with
   `hi dev incidents <id>`, and says that the incident closes once the
   fix is in production. For an advisory, it also names the package and
   the fixed version.
3. Links the task and the incident. The incident's record gets "task
   #12, started by <name>"; the task's text names the incident.

**Make a task** does step 1 and step 3 only, for work to do later. When
the fix needs a change to the code, the lead files the task with `hi app
task add --incident <id>`, which makes the same link.

**Same as.** An alert raised for an incident that is already open can be
closed as "same as i-30" (on the dev page, and `hi app incidents same
<id> --as i-30` for the lead, `hi dev incidents same` in the dev box).
Its events and tasks move to i-30, so one incident holds the whole
story.

## What closes an incident

A linked task's work is in production when the release's commit holds
the commit the work was shipped as (`git merge-base --is-ancestor`). At
that release, hi notes in each linked incident: "the work for task #12
is in production v35". Then:

| Kind | Closes when |
|---|---|
| job, production down, workers | the check passes, as now (the job moves, production answers) |
| advisory | the match after the release doesn't find it; a release starts a match already |
| watch rules (disk, restarts, …) | the rule clears, as now |
| member's failed task | the work after it is done, as now |
| alert | nothing checks an alert. At the release, hi wakes the lead once to check production. The lead closes it with why, or notes what is left |

A task closed without its work in production changes nothing on the
incident. An incident that closes doesn't close its task: the task may
hold more work.

## The dev box

```text
hi dev incidents [<id>]                           as now: open ones and the last month's
hi dev incidents note <id> "<text>"               a note, in the record and the thread
hi dev incidents close <id> --because "<why>"     see question 2
hi dev incidents same <id> --as <id>              an alert raised again
hi dev advisories                                 production's matches in the app's own packages
```

A note or a close from the dev box is recorded as "the dev box, for
<name>", with the name of the person whose chat or terminal asked.

## Releases

1. **Who acts, and the pane.** The `acts` field, the routing of
   `machine` incidents (no lead, the server's ops channel), the
   Incidents pane with both lists, Note and Close, Ignore on
   advisories, the line in System, waiting incidents in Needs you, and
   `hi dev advisories`. The routing alone fixes the kernel flood, and
   could ship first by itself.
2. **Work from an incident.** Start work, Make a task, `hi app task add
   --incident`, the link in both records, the note at release, waking
   the lead for a released alert, and Same as.
3. **The dev box.** `hi dev incidents note|close|same`.

## Tests

- A kernel advisory opens one incident marked `machine`, in the server's
  ops channel, with one line in the app's ops channel. The lead isn't
  woken.
- An app-package advisory opens an `app` incident and wakes the lead, as
  now.
- An incident saved before this release reads as `app`.
- The badge counts open `app` incidents only. The pane shows in Vibe
  mode.
- Start work on an incident, for an app whose tasks are on GitHub: the
  issue holds the type and number, not the title, detail, package, or
  advisory ID.
- A release whose commit holds a linked task's shipped commit notes it
  in the incident. One that doesn't hold it adds no note.
- A released alert wakes the lead once, not at every later release.
- Same as moves the events and closes the duplicate. Closing a closed
  incident, or one that is its own duplicate, is refused.
- `hi dev incidents close` without `--because` is refused, as the lead's
  close is.

## Decisions (2026-12-15)

1. **The machine's incidents on the dev page** are shown read-only, in a
   fold below the app's incidents: the app's people see why the app may
   stop for a reboot.
2. **Developers close incidents** too, on the dev page and from the dev
   box, recorded with their name. Restart stays an owner's.

## Not in this

- Opening a task for every incident.
- A model that reads incidents and says what they likely mean.
- Pages or calls outside Slack and ntfy (no on-call rota).
- Changes to the admin page, apart from showing `acts` on each incident.

## As built (v2.6.462)

Code: `app_incident_work.go` (links, Start work, the release check,
the dev page's and the dev box's routes), `app_incidents.go` (`acts`,
`tasks`, `same_as`, the routing), `appIncidentActs` in
`app_watch_local.go`, and the Incidents pane in `helper/dev/`.

- **Who acts**: `acts` is set only to `machine`; empty is the app's.
  The watcher's network rules (denies, raw addresses, watched hosts,
  large sends) stay the app's, as before. An app on the server's ops
  channel gets its machine incidents there, with no second line.
- **The server's ops channel**: a post there from an app with an ops
  channel of its own is a feed line ("*app* · …"), its thread the app's,
  as for an app on the feed.
- **Start work on an advisory** without an incident (one for the weekly
  report) files a task too. Which advisory it is for is kept on the
  machine (`incidents/advisory-tasks.json`), so the agent is told even
  when the task's text on GitHub doesn't say.
- **The release check** follows a task's branch in the dev box (`<n>-…`):
  its last ship into dev, not taken out since. A branch pushed from a
  person's own machine, and the lead's members' tasks, aren't followed.
- **The dev box's name for a person** is who started the workspace the
  command ran in (the dev page's Start, or Start something new);
  otherwise "the dev box".
- **On the machine**, `hi app task <name> add … --incident i-3` links
  the task in the incident's record without posting in its thread.
- **Restart** is under ⋯ on an incident of a job, production, or its
  workers, for owners.
- `hi app incidents` names the watcher's incidents "hi's watcher", not
  "alert", and lists each one's tasks and whether it is the machine's.
