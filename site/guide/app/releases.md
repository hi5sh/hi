---
title: Dev and production
description: "A hi app's project has two versions: dev, where the owners ship work from the dev box and people try it on Stage, and production, which moves on a click on the dev page by an owner or a developer, as numbered releases an owner can undo."
---

The project has two versions:

- **Dev** is where the owners' work goes, with `hi dev ship` from the
  [dev box](/guide/app/dev/). Stage shows it, on a fork of
  production's data, for the people to try.
- **Production** is the version people rely on, on a `production` branch
  of its own, with a link of its own. It changes when an owner or a
  developer publishes it from the dev page. There is one exception: when
  production uses a package with a hole that attackers already use, hi
  updates that package, checks it, and releases it by itself. An owner can
  change that (see
  [Security patches](/guide/app/incidents/#security-patches)). Each release
  gets the next number: v1, v2, and so on, tagged `release-1`, `release-2`.

Each runs in a box of its own on the app's machine: the dev box where
the work is built, Stage, and production, each with its own data. See
[The app's boxes](/guide/app/#the-apps-boxes).

## Release

In the dev page's Publish panel, **Publish v4** shows under the Preview
when dev has work production hasn't (the page calls Stage the Preview,
and a release publishing). It opens the release notes, drafted from dev's changes; edit them
in the people's words and click Publish. hi takes a snapshot, moves
production, and gives Stage a new fork of production's data. Tick **Notify
in Slack** to say it in the app's channel too (off by default). That is one
line; the notes are on the changelog page it links to:

> New PROD version (v16) :rocket: -> App: link - Docs: link - Changelog: link

Owners and developers release (Publish, on the dev page). The click is their yes, logged
as "Anna on the dev page" in the versions. Work
shipped into dev doesn't reach the channel; their agent says what it wants
to with `hi dev say`. At the first release, only an owner can tick
**Start production with a copy of the preview's data**; a developer's first
release starts it empty. Going back is the owners'.

## Going back

The dev page lists the releases, under Published versions. Each one production can go back to has
**Roll back to v3**, which puts back v3's code and keeps production's data
as it is, and, when hi kept production's data as v3 left it, **…and its
data**, which puts that back too. hi snapshots production first, and the
channel gets "PROD back on v3". See [Rollback](/guide/app/folder/#rollback)
for which to choose.

When the owners want everything in dev since the last release gone,
**Clear the preview (back to v3)**, beside Publish, sets dev's code back to what production
runs. What dev had stays in the project's history, and Stage shows
production's code.

On the machine, an admin can do the same without the page:

```sh
hi app rollback payments v3              # code and data; asks first
hi app rollback payments v3 --code-only  # the code alone
```

`hi app status payments` shows production's version and what dev has on
top of it; the lead's `hi app versions` shows the same, and it answers
people's "is it out yet?" from it.

## The app's workers at a release

A release, a rollback, or a restart starts the new version in a box
beside the old one, on the same data, and moves the address to it once
it answers: the app's pages never go down. An app's background workers
(a backfill, a queue, a model call per record) must not run in both boxes
at once. They would do the same work twice, and the new version could
fail to start because the old one's workers hold the database.

So one box of production, and one of Stage, runs the workers at a
time. hi holds a lock for that box, and while it does, the file named by
`$HI_WORKERS_FILE` exists inside it. The app starts its workers once the
file exists and stops them when it goes away. At each release:

1. hi tells the old box to let go, and its workers file goes away.
2. The app stops its workers, putting back what it had in hand, and
   creates `$HI_WORKERS_FILE.stopped`. An app that doesn't say so gets
   30 seconds (`hi app env <name> HI_WORKERS_GRACE=120` for longer, up
   to 300).
3. hi starts the new version. It opens the data with no workers writing,
   migrates, answers, and takes the workers over.
4. The address moves, and the old box is removed.

If the new version doesn't start, hi removes it and the old box takes its
workers back. `hi app jobs <name>` starts with which box runs them, and
when production's box has waited five minutes for them, hi opens an
incident.

The project's `AGENTS.md` gives the agents this rule. An app written
before hi handed workers over keeps running them in both boxes for that
minute, as before; the first time hi starts the app, the lead checks the
app and files a task for the owners to change it. The release after
that change still overlaps; the ones after it don't.
