# Bun in boxes, templates, and teams

Status: Approved (2026-10-15). Slice 1 is built (v0.61.0), slice 2 (v0.63.0), slice 3 (v0.64.0), and slice 4 (v0.66.0). Bun is pinned, at 1.5.0, since v2.6.477 (2026-12-19).

Dependencies: `hi box` (the base image), `hi init` (the `web` template and
its layers), `hi install`, [hi_app.md](hi_app.md) (the preview, merges,
and approvals), [hi_app_helper.md](hi_app_helper.md) (the helper
script), and, for the preview check, [hi_web.md](../ideas/hi_web.md).

## Goal

Make the JavaScript side of hi as fast and as predictable as uv made the
Python side.

hi's boxes, the `web` template, and every hi app that builds a web app run
JavaScript through npm and Node.js. Each preview of a task's branch runs
`npm ci` first, and each `make check` runs four separate tools. Until the
base image moved to Node.js 24 from nodejs.org, the box had Ubuntu's Node.js
18, which the `web` template can't build on.

[Bun](https://bun.com) is one binary that installs packages, runs scripts
and tests, type-checks, bundles, and serves. Anthropic has owned it since
December 2025, and Claude Code ships as a Bun executable, so hi already
depends on it indirectly. In the base image it installs the `web` template
in about a second and runs its Vite build, Vitest tests, Biome, and type
check unchanged (see [Findings](#findings)).

hi's part is:

- **Bun in every box and on the workstation**, one pinned release;
- **templates that use it**, first as the package manager and runner, later
  as the whole stack for small apps;
- **previews that use it** when a project has a `bun.lock`;
- **a dependency review** before a task with new packages is merged.

Not in scope: hi itself stays in Go. Node.js stays in the box, because Bun
is not fully Node-compatible yet and some tools, such as `agent-browser`,
expect `node` and `npm`.

## The box and the workstation

Bun is pinned, as Node.js is. The base image installs one release: the
zip for the architecture (Bun names its Linux builds `x64` and `aarch64`)
from `github.com/oven-sh/bun/releases/download/bun-v<version>/`, checked
against the sums in the Containerfile, into `/usr/local/bin` with a
`bunx` link. `hi install bun` installs the same zip, checked against the
same sums, into `~/.local/bin` with hi's other tools, since `hi init web`
runs `bun install` on the workstation. hi's CI (the helper's tests and
the templates' checks) sets up the same version, and a test fails when
the three differ.

Until v2.6.477 Bun was the latest release when the image was built. The
image is tagged by its Containerfile's hash, so a box kept the Bun it was
built with, and machines drifted apart: on 2026-12-19 aiw9's newest image
had Bun 1.4.4 while 1.5.0 was out. Both 1.4 and 1.5 changed behavior in a
minor version, so moving to a new Bun is now a hi release: the new
version and sums in `box_engine.go` and `scripts/install.sh`, the
templates' checks on it, and a line in the changelog. The new
Containerfile gives a new image tag; `hi app rebuild <app>` builds it on
a machine, and every app's preview and production move to it within
minutes. Bun's own installer would put it in
`~/.bun/bin` and edit the shell profile. When a template's setup command
is a tool `hi install` knows and it is missing, `hi init` says to run
`hi install <tool>` instead of failing on a missing program.

## Templates

### `web`, step 1: Bun as the package manager and runner

The code doesn't change. The tooling does:

| Today | With Bun |
|---|---|
| `package-lock.json` | `bun.lock` |
| `layer.json` setup: `npm ci` | `bun install --frozen-lockfile` |
| `npx --no-install tsc` | `bun check` |
| `npx --no-install biome ci .` | `bun run biome ci .` |
| `npx --no-install vitest run` | `bun run vitest run` |
| `npx --no-install vite build` | `bun run vite build` |

`bun run <tool>` runs a tool from `node_modules/.bin` and, like
`npx --no-install`, fails rather than download one that isn't installed.
It still runs a tool on Node.js unless it is told `--bun`. That's the
default here: Bun installs and starts things, and Node.js runs Vite and
Vitest, which are tested on it. `--bun` can follow once team projects have
shown it to be safe.

Since v2.6.477 (Bun 1.5, which runs Vitest's tests) there is no Vitest:
`bun test` runs the tests, with happy-dom's document from `[test]
environment` in `bunfig.toml`, and they import from `bun:test`
(`@types/bun` has the types). That is 18 fewer packages to install and
review. The Makefile runs `bun test --environment=happy-dom`, so a
project made before, whose tests still import from `vitest` and whose
`bunfig.toml` has no `[test]`, passes its check after `hi init --update`
too; the upgrade notes show it how to drop Vitest. Vite still builds on
Node.js.

`make check` fails while a `package-lock.json` is there, and says to run
`bun install`, which turns it into `bun.lock`, and then delete it. That is
also how a `web` project made before Bun moves over: `hi init --update`
brings the new Makefile and upgrade notes for `bunfig.toml`, and the
check says what to do.

The template also gets a `bunfig.toml` with a safe install default:

```toml
[install]
minimumReleaseAge = 259200   # 3 days: a package hijacked today isn't installed today
```

The lockfile is frozen with `--frozen-lockfile` on each command that
installs (setup, `make check`, previews), not in `bunfig.toml`, where it
would also stop the coder's `bun add`.

Bun already runs no package's install scripts unless the package is in
`trustedDependencies`. The template ships with that list empty.

### `app`, step 2: Bun as the whole stack

A second template, in this repository with the other general ones (the
private repository is for finance's), for the apps hi teams are asked for
most often, such as a form, a table, or a small dashboard for a few admins.
It uses one runtime and two packages, React and React DOM:

- the server is `Bun.serve` in `src/server.ts`, with its API routes, and
  serves `src/index.html` as an HTML import, which Bun bundles with the
  React pages when the server starts (`make dev` with hot reload);
- data lives in SQLite through `bun:sqlite`, in `app.db` in
  `$HI_DATA_DIR` (`data/` without it), with numbered migrations counted by
  `PRAGMA user_version`;
- tests use `bun test`: the database, the server on a random port with an
  in-memory database, and the pages with happy-dom (`src/test-dom.ts`,
  preloaded, which keeps Bun's own `fetch` and `Response` for the server's
  tests);
- `make run` installs and starts the server on `0.0.0.0:$PORT`, as the
  preview expects;
- `bun run build` makes `dist/app`, one executable with the pages inside,
  which `make check` builds every time; `--trim` leaves out the parts of
  Bun the app never calls (since v2.6.477: Bun 1.5 puts all of `bun` in
  the executable, 160 MB without it, 89 MB with it);
- `HELP.md`, the guide the team helper answers from, starts with the one
  page there is.

The example is a list of notes: enough to show a route, a table, a form,
and a test of each, and small enough to delete.

There is no Node.js, Vite, or Vitest in it; Biome's command is the one
tool Bun starts that ships as a Node script, and Bun runs it as Node when
Node isn't installed.

A new team's project starts from it (slice 4): nearly every team builds
a web app, so `hi app new` writes the hidden `team-app` layer on the
host, where `hi` is, since members' boxes have none. `team-app` is `app`
with a welcome page instead of the notes. Someone signed in through Slack
gets a message box in the middle of the page, "What should your app do?":
sent, it moves over and fades into the helper's panel, which opens and
sends it to the lead. For anyone else an arrow points at the helper's
button with "Press the chat button to start". Once the panel is open
the page says what the chat is for, beside the panel (above it on a
phone), following what `<hi-helper>` tells the page. `db.ts` has no tables
yet, and the server has the page and `/healthz`. The first feature
replaces the welcome page. The helper's chat box needs nothing from the project: hi adds
it to every page it relays. hi adds the team's rules to `AGENTS.md`, the
purpose to `README.md`, and the lead's `docs/specs/`, and leaves out the
`hi` skill, which is about a tool the members don't have. The lead's
instructions say to build on it and to choose another stack only when the
people need something it can't do. While the project is still that blank
app (no commit but hi app new's outside the lead's specs), `hi app up`
puts it on the preview when none is up, so the people's own links from
`/hi` work at once; after the first merge, the lead makes the previews.
`empty` in the wizard, or
`"empty": true` with `--from`, keeps the old start: a README, the rules,
and the specs folder.

Fewer packages means fewer to install, update, review, and allow through
the box proxy. The coder still gets React and TypeScript, so its usual
habits carry over.

## Team previews

`teamRunCommand` picks how a project starts. Bun is added between `make run`
and npm:

1. A Makefile with a `run` target: `make run`.
2. A `start` script and a `bun.lock`: `bun install --frozen-lockfile &&
   bun run start`.
3. A `package-lock.json`: `npm ci && npm start`, as today.
4. A `package.json` only: `npm install && npm start`, as today.

The lead's instructions say "make run, or bun run start, or npm start". A
preview restarts on every task branch, so install time is most of the wait
between the coder's push and a working link.

## Dependency review

When a task changes a `package.json`, `bun.lock`, or `package-lock.json`,
the broker compares them with where the task started, from git on the
host, without running anything from the project:

- the direct dependencies added, removed, and updated, from `package.json`;
- every package the lockfile adds, removes, or updates, counting what the
  direct ones need;
- names new in `trustedDependencies`;
- a `package.json` whose dependencies changed while its lockfile didn't,
  so the frozen install in checks and previews would fail.

The reviewer's brief gets this as a Packages section, with what to check:
that the work needs each new package, that it is widely used, maintained,
and licensed for the use, and that the install and `bun audit` (or
`npm audit`) pass in its box.

Bun runs a package's install script only when the package is in
`trustedDependencies` or on Bun's own list of vetted packages (367 in Bun
1.4.3, such as esbuild and sharp); every other package's script is
blocked, even with an empty `trustedDependencies`. So a name new in
`trustedDependencies` is what lets new code run on every machine that
installs the app, and `hi app merge` refuses it without an owner's yes:
`hi app merge t-4 --approval <id>`, a yes of its own, never one that
approved something else. The lead asks in plain words: "t-4 needs sharp,
which runs its own code when it's installed, to resize the photos. May
it?"

After a merge, `hi app merge` prints what changed in the packages, and the
lead tells the people in plain words what each new package is for.

`bun audit --audit-level=high` runs in the `web` template's `make check`,
so a high or critical advisory fails the check like a failing test.

`bun pm diff` compares two versions of one package, not two lockfiles, so
hi reads the lockfiles itself. The lockfile records no install scripts;
only an install shows them (`bun pm untrusted`), which is the reviewer's
to run in its box.

## Later

- **A preview check.** Before the lead says a preview is ready, a short
  script opens it with `Bun.WebView`, visits each page in the app's route
  list, and collects console errors and a screenshot of each. On Linux,
  `Bun.WebView` drives an installed Chrome. [hi_web.md](../ideas/hi_web.md)'s `check`
  command does the same with Lightpanda, so only one of them should be
  built; see the open questions.
- **Bundles.** `agent_bundle.go` installs npm packages with
  `npm install -g --prefix /opt/hi/npm`. `bun add -g` is faster but puts
  them elsewhere, so `NODE_PATH` and the bundle images change with it.
- **Single-file production.** `bun build --compile` for servers, and
  `--compile --target=browser` for apps that are one HTML page.

## Releases

1. Bun in the base image and in `hi install`; `web` on Bun as package
   manager and runner; previews that use `bun.lock` (v0.61.0).
2. The dependency review in `hi app merge`, and `bun audit` in
   `make check` (v0.63.0).
3. The `app` template (v0.64.0).
4. A new team's project starts as a blank web app (v0.66.0), on the
   preview from the start (v0.67.0), with a welcome page that walks the
   people to the helper; tests for the helper (v0.68.0).
5. The preview check, if `hi web` doesn't cover it.

## Risks

- **A young rewrite.** Bun 1.4 (2026-08-20) moved from Zig to Rust, and
  1.4.2 fixed regressions two weeks later; 1.5 changed defaults such as
  `Bun.serve`'s production mode. hi took the latest release until
  v2.6.477 and pins one since, so a new Bun reaches boxes only through a
  hi release whose templates' checks passed on it. Before a bump, the
  templates' `make check` and the apps' tests run on the new version
  (as on 2026-12-19 for 1.5.0, see Findings).
- **Node compatibility.** Bun's own notes say it isn't fully Node-compatible
  yet. Running tools on Node.js by default (no `--bun`) and keeping npm
  previews as a fallback keeps a team project from depending on the gaps.
- **Two lockfiles.** A project with both `package-lock.json` and `bun.lock`
  drifts. `hi init` writes one, and the check fails if both exist.
- **Unsanitized Markdown.** `Bun.markdown` passes raw HTML and `javascript:`
  links through. Nothing in hi or the templates renders what people typed
  with it.

## Open questions

- The preview check: `Bun.WebView` with the box's Chrome, or
  `hi web check` with Lightpanda? Lightpanda is lighter; WebView is already
  in the box once Bun is.
- Should the box move tools to `--bun` once a few team projects run cleanly,
  or stay on Node.js for anything Bun didn't write?
- Is three days the right `minimumReleaseAge`? A security patch's fix is
  often younger: since v2.6.477 the patch's brief says to pass
  `--minimum-release-age-excludes=<package>` for that one package. A
  lockfile that has it installs with the setting on, so checks and
  previews need nothing more.

## Findings

### Bun 1.5

On 2026-12-19, with Bun 1.5.0 (released 2026-12-18): every built-in
template's `make check` and the helper's 21 tests pass unchanged; a fresh
`bun install` leaves the templates' `bun.lock` files byte for byte, so
hi's lockfile readers need no change. Copies of aiw9's apps pass their
tests (94, 187, and 455 of 456; the one is a timing test that passes
alone on 1.5.0 and 1.4.5) and `bun check`. The `bun` binary is 159 MB
(107 MB in 1.4.5), and `bun build --compile` makes 162 to 176 MB
executables, 89 to 103 MB with `--trim`. The template's server, idle for
two minutes, used 30 ms of CPU and 27 MB on 1.5.0, 40 ms and 36 MB on
1.4.5. `bun lint` with its defaults found 3 of the 9 problems Biome's
recommended rules found in a test file, so the templates keep Biome.
With `minimumReleaseAge` at three days, `bun add` of a two-day-old
version fails ("blocked by minimum-release-age") unless
`--minimum-release-age-excludes` names the package; `bun install
--frozen-lockfile` then installs it with the setting on.

### Slice 3

On 2026-10-16, with Bun 1.4.3, `hi init app` and `make check` (audit,
Biome, `bun check`, six tests, and the executable) pass in the base image;
`make run` answers on `$PORT` and writes `app.db` to `$HI_DATA_DIR`. The
executable is 92 MB and serves the pages and the API with nothing else
installed.

### Slice 1

On 2026-10-15, with Bun 1.4.3: in the new base image, `hi init web` and
`make check` pass in 1.2 s; in a `hi box` on the `dev` network, through
its proxy, `bun install` takes under a second. `bun check` reported the
same error as `tsc` for a type error.

### Before

Measured on 2026-10-15 on the Strix Halo host, with the `web` template in
the base image (`localhost/hi-box`):

| | Base image with Ubuntu's Node.js 18 | Same image, Bun 1.4.3 added |
|---|---|---|
| Install | `npm ci` works, warns `EBADENGINE` | `bun install`: 109 packages, 1.1 s, from `package-lock.json` |
| `vite build` | fails: `node:util` has no `styleText` | 254 ms |
| `vitest run` | not run | 1 passed, 0.48 s |
| `biome ci .` | not run | clean |
| Type check | `tsc` not run | `bun check`: no errors in 4 files, 98 ms |

Moving the base image to Node.js 24.21.0 from nodejs.org fixed the build
without Bun: `npm ci` and `make check` pass in the new image. Bun is about
making the same steps faster and the dependencies smaller, not about making
them work.

## Sources

- [Bun blog: release notes](https://bun.com/blog)
- [Bun 1.5](https://bun.com/blog/bun-v1.5)
- [Bun 1.4](https://bun.com/blog/bun-v1.4)
- [Bun 1.3.12: `Bun.WebView` and `Bun.cron`](https://bun.com/blog/bun-v1.3.12)
- [bunfig.toml reference](https://bun.com/docs/runtime/bunfig)
- [Anthropic acquires Bun](https://anthropic.com/news/anthropic-acquires-bun-as-claude-code-reaches-usd1b-milestone)
- [Node.js releases](https://nodejs.org/dist/index.json)
