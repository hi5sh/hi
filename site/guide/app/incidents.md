---
title: When something goes wrong
description: "A hi app watches its long work without anyone looking: a job that fails or stops moving, or production's app that stops or stops answering, opens an incident, and the lead handles what it can on its own, asks the owners about the rest, and logs what it did."
---

An app often does long work of its own: a backfill that downloads and
classifies years of records, an import, a nightly recalculation. It runs
for hours or days, and nobody watches it. When it stops on a bad record,
crashes, or is killed, nothing says so, and the people find out days
later, when they ask.

A hi app watches that work for them. The app says what each job is
doing, hi notices when a job stops, and the lead deals with it: on its
own when it can, by asking the owners when it shouldn't decide alone.

## The app reports its jobs

A job is a named piece of long work, such as `backfill-classify`. While
it runs, the app writes `$HI_JOBS_DIR/<job>.json` every few minutes
(to a temporary name, then renamed):

```json
{
  "state": "running",
  "done": 8272,
  "total": 533386,
  "unit": "releases",
  "stall_after": "30m",
  "at": "2026-10-18T14:02:11Z",
  "item": "338809a1",
  "error": ""
}
```

`state` is `running`, `blocked` (it stopped on purpose and needs a
decision), `failed`, or `done`. `stall_after` is how long the count may
stay the same before hi alerts, 30 minutes unless the job says otherwise:
a job that waits on a slow, rate-limited service can say `2h`.

An app that would rather not write JSON runs hi, which is in its box:

```sh
"$HI" app job backfill-classify --done 8272 --total 533386 --unit releases
"$HI" app job backfill-classify --blocked --item 338809a1 --error "no text and no readable PDF"
"$HI" app job backfill-classify --finished
```

When you build long work in the dev box, ask your agent to report it as
a job, and to have a job that stops on its own (too many failures in a
row, a limit) say so first. A second opinion (`hi dev review`) is a good
place to check that nothing would stop silently.

Long work runs off the thread that answers requests, in a worker thread
or a process of its own, with short writes to the database: a backfill
that holds the app's only thread makes production stop answering.
Switching the work off so the app answers is no fix: production must
answer *and* its work must move. Work the app holds back on purpose (off by a setting, or
paused until someone says) writes `blocked`, with how to resume it, so
the lead asks you rather than taking it for dead.

A job's workers run in one box at a time: at a release, the old
version's stop before the new version's start (see
[The app's workers at a release](/guide/app/releases/#the-apps-workers-at-a-release)).

An app from before hi watched jobs may have long work that doesn't
report. The first time hi starts an app that has merged work and no
job, it posts in the channel and the lead checks the app, then files a
task for the owners to fix what hi can't see.

**A job never skips an item on its own.** In some jobs one record doesn't
matter. In others every later value depends on the one before: a series
built from the last value, a running balance. Skipping an item silently
makes everything after it wrong, and only the people know which kind a
job is. So a job stops (`blocked`) on an item it can't process, unless
the people gave a rule for that case.

## The app's watcher

Besides its jobs, the app watches itself, on its machine, every minute,
with plain rules and no model: parts that are down, an app that keeps
restarting, boxes killed for memory, a disk filling up, snapshots that
stopped, model spend that runs away, the app's key used outside hi.
Each is an incident in the app's App Ops channel (or the server's ops
channel, without one), which closes when it clears. One that only an admin
of the machine can fix, such as snapshots that stopped, goes to the
server's ops channel, with a line in the app's. `hi app watch payments` shows the watcher
and what it has open.

It also matches what production runs against known advisories once a
day. One that is known to be exploited, or likely to be, or malware, is
an incident like any other, and an exploited one calls the owners by name. hi
makes a security patch for an exploited one (below); otherwise the lead
files a task for the upgrade, which the owners make in the dev box. An
advisory in hi's base image is fixed with `hi app rebuild`. The rest
come once a week in one message.

```sh
hi app bom payments                     # production's bill of materials (CycloneDX)
hi app advisories payments              # what matches production now
hi app advisory payments ignore GHSA-xxxx-xxxx-xxxx --because "we never parse untrusted YAML"
```

An ignored advisory stays quiet until the advisory itself changes.

### Security patches

For an advisory known to be exploited in one of the app's npm packages,
with a fixed version in the same major version, hi makes the update
itself. Nobody has to press anything:

1. hi starts a workspace in the dev box, "Security patch: vite 8.3.4 →
   8.3.7", on a branch `patch/vite-8.3.7` from production's commit. Dev's
   unreleased work isn't in it. The app's coder updates the one package
   and runs `hi dev patch ship`.
2. hi checks the patch: only `package.json` and the lockfile changed,
   only that package's version, a fixed version in the same major
   version, the advisory gone with nothing new exploited, critical, or
   with an install script, `make test`, and the app on Stage.
3. hi releases it: production becomes the version it was plus the
   update, as a release of its own.
4. The agent makes the same update on dev, and ships it. Until dev has
   it, a release of dev that would take the old version back is refused.

While hi patches, the app keeps running: the freeze waits 60 minutes,
and the incident says until when. If the patch is in production by then,
there is no freeze. If a check fails, or the time is up, the app
freezes. If hi froze the app for the advisory, it ends that freeze
itself once production no longer has it, unless another incident opened
since; the ops channels say so. Every other freeze waits for an admin.

If a check fails, the patch stops, the incident says which check, and a
task is filed for people. Its workspace stays to look at. So it does if
the agent hasn't handed the patch to hi within 2 hours (it may be stuck,
or waiting for an answer in its workspace), or hi's checks haven't ended
within an hour. `make test` runs twice before it counts as failed: a
test that only ran out of time on a busy machine doesn't stop a patch.
Shipped again and stopped again, a patch adds to its task.

A patch goes out with **Release patch**, never through the preview: it
isn't under "Not on the preview yet", and Add to Preview refuses its
branch. Publish sends dev, with all of dev's unreleased work. When a
release of dev brings the same update, the patch shows "Production has
the fix", and its task closes.

When a patch is released, or production has the fix another way, Stage
goes back to dev if it still shows the patch, and the patch's agent
hears it in its chat: its workspace is done, to close with Discard. A
patch that stops tells its agent too, so it doesn't ship it again.

The setting is **Security patches**, on the dev page for owners, on the
admin page, and on the machine:

```sh
hi app watch payments --patches on     # the default: hi releases the patch
hi app watch payments --patches ask    # an owner clicks Release patch on the dev page; the app freezes at once
hi app watch payments --patches off    # a task for people; the app freezes at once
hi app watch payments --patch-first 30m   # how long the freeze waits, or off
```

A frozen app's dev box reaches no package registry: with Ask first, the
patch starts once an admin unfreezes the app.

hi makes no patch on its own for the other advisories, those not known
to be exploited. A critical one, or one likely to be exploited, is an
incident, as before. The rest are in the **owners' weekly notice**, on
Monday at 8 in the app's ops channel:

- the app's packages with an advisory and a fixed version, production's
  first, each with its severity and the version that fixes it;
- only once the advisory is a week old: a version published by someone
  who took over a maintainer's account is most often found within days;
- new ones since last week marked; no notice when there is nothing.

An owner starts the ones they want with **Start work**, in Incidents →
Advisories on the dev page: a task, and an agent updates the package in
dev. It goes out with Publish, like other work.

The watcher also reads the app's network logs, and the names the app
looks up: bursts of refused sites, raw addresses, paste and tunnel sites
(`watch/watch-hosts.txt` in the app's folder), large uploads, and a site
added to a box's list. It can stop the app: a **freeze** cuts every box
off from the internet, the dev box too (the lead keeps Slack), and pauses the app; a
**pause** stops every box. A burst of sends to a paste site, an
exploited advisory in a package production runs, or malware in the app's
packages freezes it on its own (`hi app watch payments --auto-freeze off`
makes them wait for an owner). A package only the build uses, one in
devDependencies that no process in production runs from, doesn't: its
incident says so, and the app keeps running. An admin does it, and undoes
it, on the admin page (**Freeze…**, **Unfreeze**, **Pause…**, **Unpause**)
or on the machine:

```sh
hi app freeze payments --why "looking into the paste site"
hi app unfreeze payments --why "it was the test suite"
hi app pause|unpause payments --why "…"
```

The app says so in the ops channel. `hi dev ship` refuses work that
brings in a package with an advisory known to be exploited, or that
trusts a new package's install script.

An app can't say that it stopped, or that its machine did: its
**heartbeat** does, to an outside service (see
[Set up an app](/guide/app/setup/), step 7).

## What hi watches

Every minute hi reads production's jobs, and Stage's. It opens an
**incident** when:

- a job is `blocked` or `failed`;
- a job is `running`, but its count hasn't moved in `stall_after`;
- a job is `running`, but hasn't written in `stall_after`: whatever ran it
  died without saying so;
- production's app stopped on its own (hi starts it again, and says how it
  ended and its last lines);
- production's app hasn't answered for five minutes. hi asks `/` on its
  box's port every minute, and any answer counts but a server error (a
  `500` or a `503`). An app whose box runs but doesn't answer is often blocked by its own
  work, such as a job on the thread that serves requests, so hi leaves the
  box be and says which jobs it was running. The incident closes when the
  app answers again;
- the lead raised one.

An incident is one thread. hi posts it once, in the app's App Ops channel
(or the server's ops channel, without one), and wakes the lead there with
what it would otherwise spend its turn finding: the job's file, the app's
last lines, the rules for that job. A job that stays stuck isn't posted
again, and when it moves again hi says so in the thread and closes the
incident.

Watching costs nothing: no model reads the files. The lead is woken only
for an incident, once.

## What the lead does on its own

The lead is there so the people don't have to babysit the work. It acts
alone when the step can be undone, changes no result nobody has ruled on,
and stays within the app's budget:

- it waits, or retries, when the cause passes: a network error, a service
  that was down;
- it restarts the app once per incident. A second restart is the
  owners': the lead asks, and an owner clicks **Restart production** on the
  incident on the dev page. For an app that stopped answering while its
  box runs, the lead looks first: a restart starts the same work again;
- it applies a rule the owners gave;
- it files a task when the fix is a change to the code, and says its
  number in the incident's thread.

## What it asks you

It asks the owners when no rule covers a choice that changes results,
when a step can't be undone, when the fix is a change to the code, when
its own tries ran out, or when it isn't sure. It says what it found, what depends on it, and the
choices:

> backfill-classify stopped at release 338809a1 (2009-12-29): its page
> has no text and its PDF can't be read.
>
> Nothing later depends on this release's sentiment, so skipping it
> changes nothing else. Choices:
> 1. Tag it invalid and move on, and do the same from now on.
> 2. Tag this one invalid, and stop again at the next.
> 3. Leave the job stopped while someone looks.
>
> I'd take 1. Which?

An owner keeps the decision as the job's rule: under **Rules for the
app's jobs** on the dev page, the job's name and the rule in your words,
**Add the rule**. From then on the lead handles the case without asking.
A rule that no longer holds is removed there too. If nobody answers in a
day, hi reminds the owners once in the thread; nothing happens to the job
meanwhile.

## On the dev page

Each open incident is on the owners' [dev page](/guide/app/dev/#the-dev-page),
with **Restart production** (or **Restart the preview**, for Stage's), which
gives that app a new box, and **Close**, with why. Both are logged in the incident with the
owner's name, as the lead's steps are.

Waiting is a choice too. When the lead would leave production's work
stopped beyond the incident's own cause, such as until a fix is merged
and released, it says what waiting costs and asks, rather than waiting on
its own. A production incident about a job, the app, or its workers that
has stood for 4 hours with nobody asked gets a line to the owners in its
thread, once, so a stopped backlog never sits overnight unseen.

## What the lead did, and why

Everything the lead does for an incident is logged twice: as a line in
the incident's thread when it happens ("The lead, i-3: restarted the app.
Why: the job went silent while its box ran."), and in the incident's
record in the app's folder, `incidents/i-3.json`. hi writes the record
from the commands the lead runs, not from what the lead says it did. The
backups keep it with the rest of the folder.

| Command | What it does |
|---|---|
| `hi app jobs <name> [--stage]` | Each job's state, how far it is, how many a day (from hi's hourly counts), where it is, and its last error |
| `hi app incidents <name>` | The open incidents, then the last month's |
| `hi app incidents <name> i-3` | One incident's timeline: what hi saw, what the lead and the owners did and why |
| `hi app incidents <name> --rules` | Every rule the owners gave for the app's jobs, with who and when |
| `hi dev incidents [<id>]` | In the dev box: the same, read-only, for an owner's agent to look into |

Ask the lead "how many a day?" or "how far is the backfill?" and it reads
the same numbers. A job that hasn't written in a month is no longer
listed; the daily backups keep its history.
