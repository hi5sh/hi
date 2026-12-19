# Security patches: no freeze for what production doesn't run, and a fix out within the hour

Status: Approved (2026-12-17), with the owner's three decisions (at the
end). Release 1 built in v2.6.467, release 2 in v2.6.468, release 3 in
v2.6.469, release 4 in v2.6.472: see "As built". All four are built.
Release 4's daily patches were replaced in v2.6.476 by the owners'
weekly notice, the owner's decision 4 (2026-12-18).

Dependencies: [hi_watch.md](hi_watch.md) (advisories, freeze, who is
told), [hi_app_incidents_dev.md](hi_app_incidents_dev.md) (incidents,
Start work, a task's link to its incident), [hi_app_dev.md](hi_app_dev.md)
(the dev box, ship), [hi_app_jobs.md](hi_app_jobs.md) (the lead and
incidents).

## Goal

- **No freeze for a package production doesn't run.** A tool that only
  builds the app can't be exploited through production's pages.
- **A simple fix reaches production without a person**, within the
  hour, when the owners allow it: one package updated within its major
  version, checked by hi, not by the agent's word.
- **A patch carries the fix and nothing else.** It is made from
  production, so work in dev that isn't released yet stays in dev.
- **A freeze hi made for an advisory ends when the fix is out**, without
  waiting for an admin, when nothing else looks wrong.

## What happens today

On one machine, one morning in December 2026, a vite advisory
(GHSA-p4f5-76q4-ffq7, "network-exposed development server permits
remote code execution") was added to CISA's list of known-exploited
vulnerabilities (KEV). Two apps on the machine, here "orders" and
"portal", had vite in their lockfiles.

| App | Frozen | Unfrozen | Down | Patched |
|---|---|---|---|---|
| orders | 08:44 | 10:15, an admin by hand | 1 h 31 m | yes, a release of dev with "Upgrade Vite to 7.3.8" |
| portal | 08:32 | 10:19, an admin by hand | 1 h 47 m | no: production still ran the old vite hours later |

- **Neither app ran vite in production.** Both build their pages with
  vite when production starts, then serve the files with Node. Both
  leads said so within two minutes of the incident, in its record.
  hi froze them anyway: `advisoryRulesLocked` (`app_advisories.go`)
  freezes for any KEV advisory whose package is in the app's lockfile.
- **A freeze stops the fix too.** It empties every box's allowlist and
  the broker starts no task (`app_watch_stop.go`), so nobody can work
  on the update while production is down.
- **The lead waits for a yes**, as the incident's text tells it ("The
  lead proposes the upgrade and waits for a yes"), and the owners first
  heard of it in Slack.
- **A release ships all of dev.** portal's dev had a developer's
  unreleased work in it, so the update couldn't go out alone: "I can't
  patch, do you intend to publish this release?"
- **Only an admin unfreezes**, on the admin page or with
  `hi app unfreeze`. The developer who updated orders' package closed
  its incident 2 minutes before an admin unfroze it.

## 1. Live or build-time only

For each advisory in the app's own packages (part `app`), hi decides
whether production runs the package. The advisory record gets a field
`use`: `live`, `build`, or `unknown`.

- **build**: the lockfile reaches the package only from
  `devDependencies` (hi walks the lockfile's graph from `package.json`:
  npm's, pnpm's, bun's, and yarn's), **and** no process in production's
  box runs from it (no command line under `node_modules/<package>/`,
  read from the box's `/proc` when the watcher checks).
- **live**: the package is reached from `dependencies`, or a process in
  production's box runs from it: an app that starts `vite` as its server
  runs vite live, whatever `package.json` says.
- **unknown**: anything else, such as a lockfile hi can't walk. Unknown
  counts as live.

What changes:

- **No freeze for build.** The incident opens as today, says "only when
  the app is built, not in production's pages", and the patch (part 2)
  follows as for a live one, without the hurry.
- **Malicious packages freeze**, build or live. An OSV `MAL-`
  advisory is code that runs when it is installed, which is during the
  build. (Before v2.6.467 they didn't freeze at all: with no CVE they
  were never KEV, and with no fixed version they were only in the
  weekly report.)
- The dev page's Advisories and `hi app incidents` say which, so a
  person sees why there was no freeze.

Python's and Rust's lockfiles count as unknown in the first release.

## 2. A patch made from production

When an advisory in the app's own packages has a fixed version, hi
starts a patch itself. Nobody has to press anything.

- **From production's commit.** hi makes a branch `patch/<package>-<version>`
  from the commit production runs, in the dev box's clone. Dev's
  unreleased work isn't in it.
- **The app's coder does the change**, in a workspace of its own named
  "Security patch: vite 8.3.4 → 8.3.7", started as Start work starts
  one (`appDevStartIn`), with the app's default coder agent. Its brief:
  update only this package, to the lowest fixed version in its major
  version (or an override for a package that comes in through another);
  change no code; run the build and `make test`; then `hi dev patch
  ship`. The agent can handle each package manager's quirks; it doesn't
  decide whether the patch is simple (part 3). With a `bun.lock`, the
  brief also says to pass `--minimum-release-age-excludes=<package>`:
  the fix is often younger than the three days hi's templates require
  (since v2.6.477).
- **One patch per package and fixed version.** A second advisory fixed
  by the same version joins the patch that runs.
- **No fixed version in the same major version**: no patch. A task is
  filed for the incident (`--incident`), as today, for people.

## 3. What "simple" means: hi's checks

`hi dev patch ship` hands the branch to the broker, which checks it.
Every check must pass; none asks the agent.

1. **Only package files changed**: `package.json` files and the
   lockfile. No other file in the diff.
2. **Only that package's version changed in `package.json`**: hi parses
   both and compares. A change to `scripts`, to another package, or to
   anything else fails the check.
3. **The same major version, to a fixed version**: the new version is
   in the advisory's `fixed` list, or later in the same major version.
4. **The advisory is gone, and nothing new came in**: hi scans the
   branch's lockfile as it scans production's. No new KEV or critical
   advisory, and no newly added package with an install script.
5. **The app's tests pass**: `make test`, when the Makefile has it.
6. **The app starts on Stage and answers**, as a branch on the preview
   does today (`previewDevBranch`), with the preview's own data.

If a check fails, the patch stops. hi says which check failed in the
incident and files a task for people, linked to it. The workspace stays
for a person to look at.

## 4. The release

A patch that passes goes out as a release of its own: production plus
the one update. If production is v16, the patch is v17, listed as
"Security update: vite 8.3.4 → 8.3.7 (GHSA-…)", from v16.

Each app has a setting, **Security patches**, on the dev page (owners)
and on the admin page:

| Choice | An exploited advisory (KEV) | Other advisories |
|---|---|---|
| **On their own** (default) | released when the checks pass | no patch: the owners' weekly notice (v2.6.476) |
| **Ask first** | waits for a yes | no patch: the owners' weekly notice (v2.6.476) |
| **Off** | as today: a task for people | nothing |

- **A yes is one tap**: "Release patch" on the incident in Slack and on
  the dev page, for owners. The release says who said yes, or "hi, by
  the app's security patch setting" when nobody had to.
- **Dev gets the same update.** In the same workspace, the agent makes
  the update on dev as well, and ships it into dev with the usual
  checks. If dev already has a fixed version, there's nothing to do. If
  it fails, a task is filed: the next release of dev must not take the
  old version back to production, and `hi dev ship` already refuses a
  KEV package (`app_devwork.go`).
- **The incident closes** when the watcher's next check after the
  release no longer finds the advisory, as it does today.

## 5. Freeze and unfreeze

**Patch first.** For a live (or unknown) KEV advisory in the app's own
packages, with a fixed version in the same major version and the
setting On their own, hi doesn't freeze at once:

- It tells the owners at once, in the incident and as a push, that hi
  is patching and **freezes at a given time, 60 minutes later**, unless
  the patch is in production by then.
- If the patch is out in time, there's no freeze at all.
- If a check fails, or 60 minutes pass, hi freezes as today.
- With no fixed version in the major version, or with Ask first or Off,
  hi freezes at once, as today.
- `hi server watch --patch-first 60m|off` sets the window for every app
  on the server; `off` freezes at once.

**hi ends its own freeze.** hi unfreezes the app itself when all of
these hold:

- the freeze was the watcher's, for this advisory: `by` is the watcher,
  and the reason names the advisory;
- production now runs a release with the fix, and the watcher's check
  after it no longer finds the advisory;
- no other watch incident opened for the app since the freeze, such as
  a burst of sends or a denied address from production's box.

It says so in the incident, in the app's ops channel, and in the
server's ops channel, where an admin can freeze it again. Any other
freeze waits for an admin, as today. The lead still can't unfreeze.

A patch can't be made while the app is frozen: a freeze empties the
dev box's allowlist. So a patch runs before the freeze (the 60
minutes), or after an admin unfreezes. A way for a patch through a
freeze is "Not in this".

## That morning, again

- Both apps: vite is build, so no freeze.
- Both apps: a patch from production starts within a minute, with vite
  7.3.8 and 8.3.7. The checks take a few minutes: the build, the tests,
  and Stage.
- portal: v17 is production v16 plus vite 8.3.7, released on its own
  (On their own, KEV). The developer's unreleased work stays in dev, and
  dev gets the update as a change of its own.

## Releases

1. **Live or build** (part 1): the `use` field, no freeze for build,
   `MAL-` still freezes, the dev page and CLI say which. On its own this
   would have kept both apps up that morning.
2. **The patch and its checks** (parts 2 and 3), released only with a
   yes (part 4, Ask first for everything), and dev's update.
3. **On their own, patch first, hi's unfreeze** (part 4's default and
   part 5).
4. **One patch a day** for advisories that aren't KEV. Replaced in
   v2.6.476 by the owners' weekly notice: see decision 4.

## Tests

- `use`: a package from `devDependencies` only is build; reached from
  `dependencies` it's live; running in production's box (a stand-in
  `/proc`) it's live whatever `package.json` says; a lockfile hi can't
  walk is unknown. Each of npm's, pnpm's, bun's, and yarn's lockfiles.
- No freeze for a build KEV, a freeze for a live one, and a freeze for a
  build `MAL-` advisory.
- The patch branch starts from production's commit, not dev's, with
  dev ahead of production.
- Each check of part 3 fails on its own: another file, `scripts`
  changed, another package changed, a new major version, the advisory
  still there, a new KEV, a new install script, `make test` failing,
  Stage not answering.
- A patch release is production plus the update; the next release of
  dev keeps the fixed version.
- Patch first: no freeze when the patch is out within the window; a
  freeze at the window's end; a freeze at once without a fixed version
  in the major version.
- hi's unfreeze: only its own freeze for that advisory, only after the
  fix, and not after another watch incident.
- Ask first: nothing released without a yes; the yes is an owner's.

## Decisions (2026-12-17)

1. **On their own** for KEV advisories, released when hi's checks pass;
   **a yes** for the daily patches of other advisories (until v2.6.475;
   see decision 4).
2. **The patch-first window is 60 minutes.**
3. **hi ends its own freeze** for an advisory, on the conditions in
   part 5. Every other freeze still waits for an admin.
4. **No patch for the other advisories; a weekly notice to the owners**
   (2026-12-18, after the first real daily patches). An automatic patch,
   even one an owner releases, costs more than it saves for advisories
   not known to be exploited: most are never exploited, many are in
   packages only the build uses, hi's checks are only as good as the
   app's tests (one app's suite already failed 30 tests), and a version
   days old may be one a hacked maintainer published. So: on Monday at
   8, the app's ops channel lists the advisories in its packages that
   have a fix, once a week old, and owners start the ones they want with
   Start work, through dev and Publish.

## Not in this

- **A major version, or a change to code.** Those are tasks for people,
  as today.
- **A patch through a freeze**: a narrow opening in a freeze for the
  package registry. Only if the 60 minutes turn out too short.
- **The images' and the machine's advisories.** They are fixed by
  rebuilding hi's image or updating the machine, which admins do.
- **Whether the app calls the vulnerable code.** hi decides live or
  build by package and process, not by reading the app's code.
- **Python's and Rust's lockfiles** for `use` and patches, after npm's.

## As built (v2.6.467): release 1

- **The bill says which packages only build the app.** Each of the app's
  npm packages in production's bill has `hi:use` `live` or `build`
  (`app_lockuse.go`; bills are revision 3, made again at the first
  heartbeat). package-lock.json says it itself (`dev: true`), and so do
  pnpm's lockfiles before version 9. bun.lock, yarn.lock (Yarn 1, and 2
  and later, which list a workspace's dependencies and devDependencies
  as one, so hi reads each workspace's package.json), and pnpm 9's are
  followed from the project's package.json files: reached from
  dependencies (and optional and peer ones) is live, reached only from
  devDependencies is build. A package hi can't place has no `hi:use`;
  a dependency production needs that the lockfile doesn't have leaves
  the whole lockfile without one. Yarn's patched packages (its builtin
  fixes for typescript, resolve, fsevents) are reached with their base.
- **What production's box runs.** Every 5 minutes, and at once in a new
  box, the broker lists production's processes (`podman top … etime
  args`) and sends the npm packages a process that has run 10 minutes or
  more runs from (a path in node_modules; a `.bin` link followed in the
  app's folder) in the heartbeat, `processes`. A younger process is the
  build. Where hi can't list them (Docker), the heartbeat has none.
- **Use.** Each advisory has `lock` (the bill's `hi:use`) and `use`:
  `live` when a process runs from the package (a list under 15 minutes
  old), else `lock`. Without a recent list, a package already known as
  build stays so, and any other is unknown. Unknown counts as live. `use`
  is kept in advisories.json, and carried over when the advisories are
  matched again.
- **The freeze.** A KEV advisory (or malware) in the app's own packages
  freezes the app when its incident opens, unless `use` is build and it
  isn't malware. An open incident whose package turns from build to live
  freezes it then, once ("a process in production's box now runs from
  vite 8.3.4, …; until now only the app's build used it").
- **The incident** for a build-only package is titled "<app>'s build
  uses vite 8.3.4, which has …; production doesn't run it", says why hi
  didn't freeze, isn't pushed to the owners, and the lead is still told.
  Malware is "known to be malicious (malware)", tier kev, with its own
  fix text: remove the package and change the secrets the boxes could
  read.
- **Pages.** The dev page's Advisories says "Only the build uses it…"
  under such a package, and "Malware"; one more line in its notes. The
  admin page's Advisories and `hi app advisories` say "only the build
  uses it" and "malware" (`MALWARE`).

## As built (v2.6.468): release 2

- **What starts a patch.** After each heartbeat, the broker looks at
  production's advisories (`app_patch.go`): a KEV advisory in the app's
  own npm packages, not malware and not ignored, whatever its `use`.
  The target is the lowest fixed version after production's, in the same
  major version (for 0.x, the same minor), and for several advisories of
  one package and version, the version that fixes them all. One patch
  per package, version, target, and production commit, in
  `patches.json` in the app's folder; a second advisory the same version
  fixes joins it. One patch runs at a time for an app; the others start
  at a later heartbeat. With no fixed version in the major version, hi
  says so once in the incident, and starts nothing.
- **The workspace.** herdr makes `patch/<package>-<version>` from
  production's commit (`--base <commit>`), labelled "Security patch: vite
  8.3.4 → 8.3.7", not focused, with the app's coder agent (its `coder`
  member's, else Claude). Its brief: the one update (an override for a
  package that comes in through another), no other file, the build and
  `make test`, `hi dev patch ship`; then the same update on a branch from
  dev, and `hi dev ship`. If the workspace doesn't start, the patch fails
  as below.
- **`hi dev patch ship`** takes the branch from the dev box, records the
  commit, and runs the six checks in the background; `hi dev patch`
  lists the patches and their checks. The checks, in order, stop at the
  first that fails:
  1. the diff from production's commit has only `package.json` files and
     lockfiles (not under node_modules), and starts there;
  2. each `package.json` compares equal once the package's own entries
     (in dependencies, devDependencies, optional and peer ones, and an
     override of it in `overrides`, `resolutions`, `pnpm.overrides`) are
     taken out;
  3. each new version of the package in a lockfile is in production's
     major version and the target or later;
  4. no lockfile still has the old version; no new trustedDependencies;
     OSV has no advisory the patch was for, none KEV and none critical,
     for what it brings; no package it adds runs an install script (the
     npm registry's `scripts` and `hasInstallScript`; hi can't ask: it
     fails);
  5. `make test` in the workspace, as the box's user, when the Makefile
     has a test target (15 minutes at most), with the worktree on the
     checked commit;
  6. the branch on Stage (`previewDevBranch`, with a fresh fork of
     production's data) until it answers, and the branch unchanged.
- **A failed check** stops the patch: the incident says which check and
  why, a task is filed for people and linked to it (on GitHub or GitLab
  without the advisory's name), and the workspace stays.
- **The release.** A patch that passed waits for an owner: **Release
  patch** in Incidents, Advisories, on the dev page (owners only). The
  release is production's commit plus the update, the next version,
  with notes "Security update: vite 8.3.4 → 8.3.7 (GHSA-…)", the owner's
  name as its yes, and posted in the channel as any release. If
  production moved since the patch was made, the patch is stale and
  nothing is released. hi says so in the incident; the watcher's next
  check closes it as before.
- **Dev keeps the fix.** A release of dev is refused while dev's
  lockfiles still have a version a released patch replaced, with what to
  do.
- **The setting.** Security patches: Ask first (the default) or Off, in
  the watcher's `config.json` beside auto-freeze: `hi app watch <app>
  --patches ask|off`, the admin page's Watcher, and the dev page for
  owners. "On their own" comes with release 3.
- **Not yet.** A "Release patch" button in Slack: the incident's thread
  says to release on the dev page. hi's buttons are on the server's
  Slack app only, and an app's own needs its owners' Slack IDs checked;
  with release 3.

## As built (v2.6.469): release 3

- **On their own** is the default: `patches` "" or `on` in the
  watcher's `config.json`; `ask` and `off` as before. A KEV patch that
  passes hi's checks is released at once (`checkPatch`), its yes
  "hi, by the app's security patch setting". If that release fails, the
  patch waits for an owner as with Ask first. With Ask first, the
  incident's note links to the dev page's patches (`#patches`).
- **Patch first** (`app_patch_watch.go`). When the incident for a live KEV
  advisory opens (or a build-only one turns live), with On their own, a
  window, a fixed version in the major version, no patch that stopped,
  and an app not frozen already, the watcher keeps the time the freeze
  comes (`patch_first` in its state) instead of freezing. The incident
  says "hi makes a security patch … The app freezes at 14:32 UTC unless
  the patch is in production by then", and still calls the owners. At
  each heartbeat the freeze comes when the time is up, when the patch
  stopped (failed, or no fixed version), or when the setting changed.
  A released patch holds it off 30 minutes more, for the match that
  closes the incident. When the incident closes, the time is dropped.
- **The window** is per app, not per server: `hi app watch <app>
  --patch-first 5m…4h|off` (`patch_first` in `config.json`; 60 minutes
  when empty). The spec's `hi server watch` is gone since apps watch
  themselves. The watcher now rereads the whole `config.json` at each
  heartbeat, not only auto-freeze.
- **The fix text.** When hi patches the advisory, the incident no
  longer says the lead proposes the upgrade. With Ask first or Off, or
  no window, it says the patch starts once an admin unfreezes the app:
  a frozen dev box reaches no registry, and hi starts no patch while the
  app is frozen.
- **hi ends its own freeze.** The watcher keeps the freeze it asked for
  an advisory (`advisory_freeze`: the rule and the request's ID). When
  that advisory's incident closes, it asks to unfreeze if the app is
  still frozen by that request (the app's last request done is its ID),
  the advisory is gone from production's match (an owner's ignore isn't
  a fix), no other watch incident opened for the app since the freeze,
  and no other exploited advisory in production's packages is open.
  Otherwise the incident's close says why the app stays frozen. The
  unfreeze is posted in the app's ops channel as "hi ended its own
  freeze of the app (watch: …)", with the command to freeze it again,
  and in the server's ops channel when that is another channel.
- **Time limits (v2.6.470).** A patch whose agent hasn't run `hi dev
  patch ship` within 2 hours, or whose checks haven't ended within an
  hour of it (the service restarted during them), stops as a failed
  check does: a task for people, the incident told, and the app's next
  patch may start. The agent may still ship it later, which checks it
  again.
- **Not yet.** A "Release patch" button in Slack, for Ask first: the
  note's link to the dev page stands in. Patches for advisories that
  aren't KEV are release 4.

## As built (v2.6.472): release 4

- **One patch a day** for the advisories not known to be exploited, in
  the app's own npm packages, not ignored, with a fixed version in the
  package's line, with On their own and with Ask first (none with Off).
  After the exploited ones: a day's patch starts only when no patch
  runs and none for an exploited advisory starts, 24 hours after the
  last day's (`daily` in `patches.json`).
- **Which first** (`appPatchDailyPlans`): an incident's (critical, or
  likely to be exploited) before the weekly report's, a package
  production runs before one only the build uses, then by severity and
  EPSS. One already made from production's commit, whatever became of
  it, isn't made again; the next one is.
- **Its release always waits for an owner's yes**, whatever the setting:
  only an exploited advisory's patch is released by hi. The patch keeps
  the worst severity of its advisories, which the dev page shows ("daily
  patch, high").
- **Who hears.** Without an incident (an advisory in the weekly report),
  a patch ready, released, or stopped is posted in the app's ops
  channel, with the link to Release patch on the dev page; its start is
  only in the app's record.
- **The brief** says to ship within 2 hours, and how the release goes;
  without an incident, the agent says why it stopped with `hi dev say`.

## After the first real patches (v2.6.473-474)

- **The workspace's folder.** herdr names it after the branch with each
  "/" and "." a "-" (patch-react-router-7-18-5). hi took the folder for
  the branch, so the tests check failed every patch (v2.6.473), and the
  dev page listed the workspace under a branch that doesn't exist, whose
  Add to Preview failed (v2.6.474). hi asks git for both.
- **One task per patch.** Shipped again and stopped again, a patch
  comments on its task while it is open (v2.6.473-474).
- **make test twice.** A suite that ran the whole of a big app's tests
  at once on a busy machine timed tests out; the second run decides.
- **Not through the preview.** A patch's workspace isn't listed as work
  for dev, and hi dev ship refuses its branch. An owner published dev,
  which had the agent's copy of the update and nothing else, rather than
  Release patch: the same result that time, all of dev's unreleased work
  another time.
- **Fixed.** A patch whose old version production no longer has, after
  a release since its own, is "fixed": its open task closes with why.

## As built (v2.6.476): decision 4

- **No daily patch.** `startPatches` makes patches for KEV advisories
  only, as in release 3; release 4's planner is gone. Patches made from
  v2.6.472 to v2.6.475 keep their records (`severity` shows on the dev
  page).
- **The owners' notice** (`appOwnerNotice`, `app_advisories_owners.go`),
  from each app's own watcher at its heartbeat: due after Monday 8:00 in
  the machine's time, once a week; the first time it only starts
  counting, so it never comes on the day of the update.
  - It lists the app's advisories of the report tier (not ignored, not
    KEV, not an incident's) with a fixed version, grouped by package and
    version, with the version in the package's line that fixes them all;
    production's packages first, then by severity.
  - **A week old**: an advisory whose OSV `published` date (records
    fetched since v2.6.476), or else `modified` (no earlier), is less
    than 7 days ago waits, and the notice says how many wait.
  - `_(new)_` marks a package not in last week's notice
    (`owners_listed`); no notice with nothing to list; at most 15 lines.
  - It links to the dev page's `#advisories`, Incidents → Advisories,
    where Start work files a task and starts an agent.
  - In the ops channel (`watchEvent.ops`), and the app's record. The
    admins' weekly report, in Activity, is unchanged.

