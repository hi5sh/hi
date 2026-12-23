# Upkeep backlog

What is left for the cleanup sprints. See [README.md](README.md) for
how a sprint goes. Newest state: after v2.6.500 (2026-12-23), for the
docs; the rest after v2.6.418 (2026-12-05).

Marks: **ask first** = needs the owner's word before the work.
**closed once** = the owner said no on 2026-12-05; ask before reopening.

## Check on a real machine

Fixed and tested in unit tests, but never tried for real.

- [ ] A whole-app restore that is cut off midway (`appSwapRecover`).
- [ ] `hi q` in fish and in zsh: a proposal is never marked read-only
      when the shell does not read it as bash.
- [ ] `hi box allow` refused on the box of a frozen app.
- [ ] The AI usage log going aside at the turn of a month.
- [ ] The OpenRouter and Gemini key injectors after their path checks.
- [ ] `hi update` on a machine where the server is not a user unit.
- [ ] One Slack message in and one answer out on the production
      machine after v2.6.418.
- [ ] Apps on the server's Slack app: a reply in a thread without
      `@hi`, a file, and a site's Allow button. (From the roadmap.)
- [ ] The dev page's editor links (VS Code, Cursor, Zed, Orca) on a real
      app's dev box. (From the roadmap.)
- [ ] The agents' state from hi's hooks on a real app's dev box: a turn,
      a permission in auto mode, a question, Esc, and Codex's turn. (From
      the roadmap.)

## Small bugs and known limits

- [ ] **closed once** A corrupt Slack ingest record loses its apps and
      posts the welcomes again. Its maps never shrink.
- [ ] **closed once** A preview's `show()` can hold `previewMu` for up
      to 30 minutes.
- [ ] **closed once** `--budget` can go a little over: runs in flight
      are not counted when a new run starts.
- [ ] A failed copy to production waits for the keeper, up to a minute.
- [ ] `copyData` is not restarted after a failure.
- [ ] The dev page's state reads `app.json` five times per view. Small
      files, so low value.
- [ ] `peopleMu` is held across one Slack call (bounded at 30 s).
- [ ] A `podman exec` that hangs is given up after 2 minutes, but its
      process stays.
- [ ] `hi update --restart` can restart an app while restic removes
      old snapshots. Harmless since v2.6.413 (the lock is cleared), but
      the update could wait for it.
- [ ] One app on the production machine still has old `box:team-…`
      keys in its watch state. `hi app up <name>` moves them; it
      restarts the app, so pick a quiet moment.
- [ ] The memory box has Podman's default 64 MB of `/dev/shm`. On one
      dev machine's app (2026-12-12), Hindsight could not make a new
      bank: Postgres asked for 533 MB of shared memory ("could not resize
      shared memory segment ... No space left on device"). Other apps'
      boxes had no such error in a week. Give the box a larger
      `--shm-size`, or turn off Postgres's parallel queries; either
      starts each memory box again, so **ask first**.

## Old paths that can go later

Each waits for a condition. Check the condition on every machine first.

- [ ] The two-channel Slack migration (`OpsChannel` swap in the
      server's Slack settings). Goes when every server has started once
      with Slack on since v2.6.310. One server has Slack off.
- [ ] `hi app slack shared`, `appUsesServerSlack`, `appNeedsServerSlack`
      and the `slack_bot_token` / `slack_app_token` fields of an app's
      secrets. Go when no install can still hold an app with a Slack
      app of its own.
- [ ] `migrateAppWatchState` (old `box:team-…` keys). Goes when no
      watch state holds such a key.
- [ ] The provider name `server` in `q.json`. The dev machine's file
      still says it.
- [ ] `spend` lines in `parseCallLine`. Old network logs still hold
      them.
- [ ] `adminKeepOldName` (from v2.6.282).
- [ ] `OrgApart` and the `apart()` branches. Still serve an org with no
      owner yet.
- [ ] The vault's dual read path (`vaultKeepFiles`, `diskHoldsSecret`).
      A test says an older hi's resolver still reads files through an
      update.
- [ ] The per-app snapshot timer. A machine without the server's backup
      queue still uses it.
- [ ] `legacyAppConfigFile`, kept only for the restore's leave-out list.
- [ ] The stubs that print "isn't built yet" (`hi serve web|files|db`,
      `--on auto`). They go, or get built, with the serve specs.

## Shared helpers and structure

No bug behind these. Do one only when its file is being changed anyway,
or when the owner asks.

- [ ] **closed once** One generic "update a JSON store" helper. The
      four stores use four different locks, so it changes locking.
- [ ] **closed once** One HTTP JSON client helper. The calls differ in
      auth, limits and error text.
- [ ] **closed once** One size formatter. Five places print five forms
      on purpose; merging changes what people see.
- [ ] **closed once** One fake Slack for the tests (three today, for
      three interfaces).
- [ ] **closed once** Merge `dev-starts.json` and
      `dev-start-users.json`. A new file format.
- [ ] **closed once** One flag parser for the 28 hand-written loops.
      `flagIs`, `flagValue` and `answeredYes` are shared already.
- [ ] **closed once** An agent kind table for Claude, Codex and agy.
- [ ] **closed once** One background-run driver for review, brainstorm
      and best-of.
- [ ] **closed once** Compute: a `providerAPI` and `pollUntilReady`.
- [ ] **closed once** Split the largest functions: `appServe`,
      `startBox`, `appWizard`, `runBoxProxy`, `netExposeRun`,
      `computeServeCommand`.
- [ ] **closed once** Group the broker's mutexes and test hooks per
      feature in the `appBroker` struct.
- [ ] **closed once** The package split: `internal/fsx`, `textx`,
      `cliutil`, `orgapi`, then `templates`, `skill`, `q`, `vault`,
      `compute`, `serve`, `data`. And the 177 package-level test seams
      as struct fields, so tests can run in parallel.
- [ ] A `store` type with `update(fn)` for the org server.
- [ ] Slack ingest as its own unit, out of `slack.go`.
- [ ] One model client with a timeout and optional spend recording.
- [ ] The nine git calls that still build their own command (own auth,
      context or clone arguments).
- [ ] The Slack wrappers `post` / `postIn` / `dm` and
      `slackChannelIndex()` on one client.
- [ ] Small ones: `boxedTailLines`, `copyRegularTree` for
      `agentCopyTree` and `keepBrainstormArtifacts`, `recordDir` for
      incidents / tickets / feedback, `every(done, d, fn)`.

## Docs

- [ ] Three specs are marked "Mostly ended. Read it as history":
      `hi_app_rounds.md`, `hi_app_threads.md`, `hi_app_roles.md`. Not
      checked line by line against the code.
- [x] The guide after v2.6.416–418: read the Slack parts once more for
      text that still means an app's own Slack app.
- [ ] `templates/hi-app/team/roles/` (coder, devops, researcher,
      reviewer): `templates.go` loads the files and nothing reads them,
      so no agent gets them. Delete them with the code that loads them,
      or give their rules to the dev box's agents. The owner decides.

## Security

Open weaknesses. The machines are inside a VPN and only the owner's
people use the system today; look at these again before that changes.

- [ ] **closed once** The feedback rate limit is keyed on
      `X-Forwarded-For`, and the first entry is the client's own word.
      Which entry is right differs between NetBird's proxy and the VPN:
      it needs a live check. The per-day total still caps.
- [ ] **closed once** `hi q`: short options are a blocklist per command,
      not an allowlist as long options are. Brace patterns are not seen
      by the credential check.
- [ ] ssh to rented machines runs with `StrictHostKeyChecking=no`. The
      machines are new and IPs are reused; the providers give no host
      key to check against.
- [ ] Directory listings of a box's home follow links in the middle of
      a path. Names and times only, no file content.
- [ ] The lead's socket takes the `user` it is given, unchecked.
- [ ] An abandoned `hi app move`: what `start` already put in the
      target's vault stays there.

## Elsewhere

- A `--max` watcher that comes back at boot is a feature, not cleanup:
  see [the roadmap](../roadmap.md), "Later — hi compute".
