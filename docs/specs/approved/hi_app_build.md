# Build once per release

Status: Approved (2026-11-30). Not built yet: next up on the roadmap.

Dependencies: [hi_app.md](hi_app.md) (previews, production, releases),
[hi_watch.md](hi_watch.md) (bills of materials, the weekly look),
[hi_app_adopt.md](hi_app_adopt.md) (the survey). Followed by
[hi_app_downloads.md](../ideas/hi_app_downloads.md) (programs an app
downloads), which fetches into the build this spec adds.

## Goal

Today every start of an app's box does the whole job again: hi copies
the commit, and the run target installs the packages, builds the app,
and downloads what else it needs, from the network, then starts it. That
happens at a release, a rollback, a restart after a crash, `hi app
rebuild`, and a change of settings.

- **Production can't come back without the network.** When the package
  registry or GitHub is down, or a package version is gone, a crashed
  production stays down, and a rollback to yesterday's version fails.
- **A release moves production before it knows the new version starts.**
  `versions.json` says v5 while the box still serves v4, and the broker
  tries v5 again every 30 minutes.
- **Starts are slow and can fail in two ways that look alike.** The box
  has 30 minutes to answer, since installs run inside the start; "the
  install failed" and "the app didn't answer" are one error.
- **The build runs beside production's data and settings.** Install
  scripts run with `/data` and the app's secrets mounted.
- **The bill of materials describes lockfiles, not what runs.** Nothing
  compares what the install put on disk with what the lockfile pins.

After this:

- A version is **built once**, in a box with no data and no settings,
  and the result is **kept**.
- Every start of that version copies the kept build and **only starts
  it**. Restarts and rollbacks to a kept build need no network.
- **A release builds first.** When the build fails, nothing is released,
  and the error is the build's own.

## The design

### Two steps in the project

- **Build**: `make hi-build`, when the Makefile has that target. It
  installs from the lockfiles exactly as they pin, builds, and fetches
  anything else the app needs. It writes only inside `/app`.
- **Start**: as today: `make hi-run`, else `make run`, else the
  `package.json` start script. When the project has a build, its start
  installs, builds, and downloads nothing.
- **Defaults** for a project without a Makefile, as `appRunCommand`
  chooses today:

  | Project | Build | Start |
  |---|---|---|
  | `package.json` and `bun.lock` | `bun install --frozen-lockfile`, then `bun run build` when it has a build script | `bun run start` |
  | `package.json` and `package-lock.json` | `npm ci --no-audit --no-fund`, then `npm run build` when it has one | `npm start` |

- **A project with no build step** works as today: its start does
  everything. hi says once, in the release's result and to the lead:
  "v5 installs its packages at every start, so production needs the
  network to start again; add a `hi-build` target."
- Only `hi-build` counts, never `build`: a project's own `build` target
  may mean something else (a Docker image, a release archive).

### The build box

- The same base image, hardening, and memory limit as the app's box, and
  the team's resolver, which logs every host it looks up.
- `/app` is a fresh copy of the commit (`git archive`), as today.
- **Not mounted**: `/data`, the app's settings, the models socket, jobs,
  workers. hi's own variables are set, with `HI_BUILD=1`. `PORT` and
  `HI_DATA_DIR` aren't: a build that reads them is a mistake.
- **A package cache of the app's own**, at `/cache`, kept between
  builds: `XDG_CACHE_HOME`, `npm_config_cache`, `BUN_INSTALL_CACHE_DIR`,
  `YARN_CACHE_FOLDER`, `UV_CACHE_DIR`, and `PIP_CACHE_DIR` point there.
  A rebuild that changes few packages fetches few.
- At most 30 minutes. Its output goes to `build.log`; a failure gives the
  last 15 lines and the log's place.

### What hi keeps

```text
run/builds/<commit:12>-<runtime>/
  app/          the folder as the build left it; never changed after
  build.log
  build.json    commit, runtime, started, took, size, what it installed
```

- `<runtime>` is a short digest of the base image's OS release and
  runtimes (Node, Bun, Python, as the bill lists them), **not** the
  image's ID. `hi app rebuild` with Ubuntu's fixes keeps the builds; a
  new Node or Python builds again, since native modules depend on it.
- **Kept**: production's build, the builds of the two releases before
  it (what a rollback goes to), and the preview's. Others are removed a
  day after nothing uses them. Builds count in the disk rule's app
  folder.

### Starting from a build

- `show()` copies the kept build to the slot's folder
  (`run/app-<slot>-<port>`, as today) with `cp -a --reflink=auto`, and
  starts it. The app may write in its folder; the build stays as built.
- A built app has **5 minutes** to answer. One with no build step keeps
  30.
- When the build to start isn't there (removed, or the runtime changed),
  hi builds it first. When that fails, the box that runs stays, and the
  error says so.

### When builds happen

| Event | Build |
|---|---|
| Preview of dev | Builds dev's commit, then starts it. The error says which step failed. |
| Release | Builds the commit first, or reuses the preview's build of the same commit. Then production moves. A failed build releases nothing. |
| Rollback | The kept build of that version. When it's gone, built again first; a failed build rolls back nothing. |
| Crash, settings, `hi app up`, address work | The kept build: no install, no network. |
| `hi app rebuild`, same runtimes | The kept build. |
| `hi app rebuild`, new runtimes | Builds again before the box moves. On failure the old box keeps running, and an incident says why. |

### What the build installed

- After a build, hi lists what it installed (`node_modules` and Python
  environments anywhere in `/app`, as the weekly look does) into
  `build.json`, and compares it with the bill's lockfile packages. A
  package the lockfile doesn't pin means the install isn't frozen: the
  release's result and the lead hear which.
- The hosts the build looked up beyond the package registries (from the
  resolver's log) go in `build.json` and the result: "the build fetched
  from github.com and fastdl.mongodb.org". They are what
  [hi_app_downloads.md](../ideas/hi_app_downloads.md) declares.
- **The weekly look** compares production's folder with its build's
  list. Anything new was installed while the app ran, which is what the
  `undeclared` incident is for. Its detail says "installed after the
  build" rather than "the bill missed them".

### Projects, templates, and agents

- **hi's templates**: `webapp` (and so `hi-app`) gets `hi-build: bun
  install --frozen-lockfile --silent`, and its `run` stops installing. A
  person running it by hand runs `make hi-build run`.
- **The survey** (`hi-dev-survey`) splits the run target: installs,
  builds, and downloads into `hi-build`, starting into `hi-run` or
  `run`.
- **The app's rules** (`AGENTS.md`): the build installs and fetches; the
  start only starts, and reads settings at start, not at build.
- **The dev page** shows a preview's or release's build log under the
  version, and "built 3 minutes ago, 412 packages, 180 MB".

### Moving to it

- Nothing changes at `hi update`. An app's next start (a release, a
  preview) builds when it has a build step; otherwise it starts as
  before.
- An app whose start installs gets one note to its lead after the update,
  with the task to add `hi-build`. An adopted app whose run target
  downloads into `$HI_DATA_DIR` moves those downloads into the build.

## Releases

1. **Build and start apart**: `hi-build` and the defaults, the build
   box, kept builds and their pruning, starts from a copy, release and
   rollback building first, the 5-minute start, the templates, the
   survey's split, the note to leads. Tag after the race detector.
2. **What the build installed**: `build.json`'s list against the bill,
   the hosts it fetched from, the weekly look against the build, and the
   dev page's build log.

## Tests

- A project with `hi-build` builds once: preview, release of the same
  commit, a crash restart, and a settings change start it without
  running the build again.
- A build fails: the preview's error is the build's last lines; a
  release says nothing was released, and `versions.json` and the
  production branch don't move.
- A rollback to a kept build works with the network off (the build box's
  resolver refusing every host); to a removed build, it builds first.
- Builds are kept for production, the two releases before, and the
  preview, and others go after a day.
- A new runtime builds again; a new base image with the same runtimes
  doesn't.
- The build box has no `/data`, no settings, and `HI_BUILD=1`.
- A project with no build step starts as today, with the 30 minutes, and
  the release says it installs at every start.
- The defaults for Bun and npm projects without a Makefile.
- Release 2: a package installed while the app runs is an `undeclared`
  incident; an install that isn't frozen is in the release's result.

## Decisions

1. **The build gets no settings.** A change of settings then never needs
   a build, and no secret is kept in a build folder. An app that puts
   settings into its pages at build time (Vite's `VITE_*`) reads them at
   start instead; the survey checks for it.
2. **Builds are keyed by commit and runtime**, not by the base image's
   ID, so Ubuntu's fixes don't cost a build.
3. **A copy per start**, not the build folder itself: an app may write in
   its folder, and the build must stay as built for the next start.
   `--reflink` makes the copy cheap where the disk allows it. Both are
   `/app` in their boxes, so paths a build writes (a venv's) stay true.
4. **Only `hi-build`.** A project's own `build` target is left alone.

## Open questions

1. Settings at build time: is reading at start enough, or do some apps
   need public settings in the build (making the build's key include
   them)?
2. How many releases before production to keep: two, or set per app?
3. Should the build box have more memory than the app's box? Bundlers
   (Next.js, webpack) can use several GB.
4. Previews: reuse the installed packages across commits while the
   lockfile is the same (a layer by lockfile digest)? Not in the first
   release.
5. Should a built app's start be kept off the package registries (the
   resolver refusing them), so a start that installs fails loudly rather
   than quietly needing the network?

## Not in this

- Building somewhere other than the app's machine, or sharing builds
  between machines. `hi app move` builds again on the new machine.
- Container images of the app's own (a Dockerfile): an app still runs
  in hi's base image.
- Programs the app downloads: [hi_app_downloads.md](../ideas/hi_app_downloads.md).
