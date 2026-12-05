# Upkeep

Work that comes back at an interval: the weekly cleanup sprint, and any
other round of refactors, bug hunts and cleanups.

This folder is a journal for the agents and people who do that work.
Take notes here, make plans here, and leave here what the next sprint
should do.

## The weekly cleanup sprint

- **When:** at the end of each week, with the AI usage that is left.
- **What:** refactors, bug hunts, cleanups, docs that drifted from the
  code, old paths that can go.
- **Not:** new features. Those are in [the roadmap](../roadmap.md).

## The files

| File | What it holds |
| --- | --- |
| [backlog.md](backlog.md) | What is left to do, by kind. Pick from here. |
| [journal/](journal/) | One file per sprint, named by ISO week: `2026-W49.md`. |

## How a sprint goes

1. Read `backlog.md` and the newest file in `journal/`.
2. Pick what fits the usage that is left. Low risk first. Put several
   small items in one release when the risk is low.
3. Start `journal/<year>-W<week>.md` from the template below. Write the
   plan before the work, and notes as you go.
4. Do the work. Every bug fix has a test. Run the full checks before a
   tag (`go test -race ./...`), and test on the dev machine before any
   machine that runs real apps.
5. At the end:
   - Tick or remove what is done in `backlog.md`.
   - Add what you found and did not fix.
   - Write "For the next sprint" in the journal file.
   - Release entries still go at the end of
     [the changelog](../changelog.md).

## Rules

- **Simple English, short lines.** A person reads this on Monday.
- **Say why.** An item left open has its reason on the same line.
- **Ask before the risky ones.** Items marked *ask first* need the
  owner's word: they change what people see, a file format, or locking.
- **No secrets.** This repository is public: no keys, tokens or
  passwords, ever.
- **Open security weaknesses are listed here**, under Security in the
  backlog. The owner decided this on 2026-12-05: the machines are
  inside a VPN and nobody else uses the system. Say what is weak and
  where; do not write a working attack.
- **No real names** of organizations, teams or internal hosts. Say "the
  dev machine" and "the production machine".
- **Do not reopen what the owner closed** without asking. The backlog
  says which items those are.

## Journal template

```markdown
# <year>-W<week> — <one line on the sprint>

## Plan
- [ ] ...

## Notes
- What I saw, what surprised me, what I checked and how.

## Done
- vX.Y.Z — ...

## Found, not fixed
- ... (also added to backlog.md)

## For the next sprint
- ...
```
