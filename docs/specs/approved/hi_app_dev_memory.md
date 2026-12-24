# The dev box's memory

Status: Approved (2026-12-24). Release 1 built in v2.6.502.

Dependencies: [hi_app_dev.md](hi_app_dev.md) (the dev box),
[hi_app_dev_orca.md](hi_app_dev_orca.md) (the agents' hooks),
[hi_knowledge.md](hi_knowledge.md) (the app's other memory),
[hi_app_dev_lasting_work.md](hi_app_dev_lasting_work.md) (Work, tasks).

## Goal

The agents that build an app learn things the code can't say: what someone
decided and why, how a person wants things done, a trap of the box, an
outside system's odd behaviour. That should reach the next agent, whichever
it is and whichever workspace it is in.

Before this, Claude Code kept such notes in a memory of its own, in the
box's home. Codex didn't see them, nobody but Claude could list them, and
their index loads into every session, whole, up to 25 KB.

## What it is

- **Notes.** One fact each: a title of at most 90 characters that says the
  rule itself, and one to three sentences (at most 1,000 characters). They
  are in `dev-memory.json` in the app's folder, word for word, so
  snapshots and `hi app move` take them.
- **Titles at a session's start.** Every note's title, newest first, up to
  9,000 characters: about 135 notes, as agents write them. Again after a
  compaction.
- **For all work.** A note kept with `--always` is a rule with no topic of
  its own: a freeze, how someone wants to be shown a change. Its title
  comes before all others, whatever its age.
- **Whole notes with a message or a task** whose words they match in
  meaning: at most five, each once a session.
- **On asking:** `hi dev memory`, `show <id>...`, `recall "<…>"`.
- **Keeping:** `hi dev memory keep "<title>" "<fact>"`. It shows the notes
  near it, so one that says the same is replaced (`--replace <id>`) and not
  doubled. What a note said before stays on record, out of the search. A
  note with a setting's value in it is refused.
- **Beside the project's docs, not instead.** A rule or a decision about the
  app itself goes in both: the docs are where people read it, and the note
  reaches agents on other branches before the work is in dev.
- **On the machine:** `hi app dev <app> memory [show|rm|on|off]`.

It is on for every app that has Hindsight. While it is on, Claude Code's
own memory is off in the box, so there is one place to keep a note. hi
takes over the notes Claude Code had, once, and leaves its files. An
owner who set `autoMemoryEnabled` keeps that choice.

## How

- The agents' hooks bring the notes: `SessionStart` and `UserPromptSubmit`
  in Claude Code's settings and in Codex's `config.toml`. `hi dev task show`
  adds a task's. A hook that fails or is slow says nothing, and the turn
  goes on.
- Hindsight is only the search: a bank of its own, `<app>-dev`, with whole
  notes (`chunks`), no observations, and no reranker. No model reads a
  note, so keeping and finding cost nothing. The bank is made again from
  the file when it is lost.
- Without Hindsight running, the titles still come and notes are still
  kept; the bank gets them later.

## The first test: a small codebase

A small order system in Python, with notes about it. Eight tasks can only
be done right with a note (the finance file's last line, a week that starts
on Sunday), and two need none. Claude Code with Opus 5.6, headless, three
runs each, graded by a program. 140 or 20 other notes were around the right
ones. Cost is the list price.

| | Right | Cost a session | Without need of a note |
|---|---|---|---|
| **The message says what to do, 20 notes** | | | |
| No memory | 0 of 24 | $0.127 | $0.074 |
| Claude Code's own | 24 of 24 | $0.164 | $0.114 |
| hi's | 24 of 24 | $0.130 | $0.078 |
| **The same, 140 notes** | | | |
| Claude Code's own | 24 of 24 | $0.231 | $0.171 |
| hi's | 24 of 24 | $0.153 | $0.098 |
| Only told to ask | 16 of 24 | $0.135 | $0.074 |
| Matching notes, no titles | 23 of 24 | $0.131 | $0.077 |
| Titles, no matching notes | 24 of 24 | $0.158 | $0.100 |
| **"Do what TODO.md says", 140 notes** | | | |
| Claude Code's own | 24 of 24 | $0.242 | $0.196 |
| hi's | 24 of 24 | $0.159 | $0.118 |
| Only told to ask | 1 of 24 | $0.132 | $0.089 |
| Matching notes, no titles | 1 of 24 | $0.135 | $0.093 |
| Titles, no matching notes | 24 of 24 | $0.157 | $0.123 |
| **A task read with `hi dev task show`, 140 notes** | | | |
| Claude Code's own | 24 of 24 | $0.243 | $0.217 |
| hi's | 24 of 24 | $0.191 | $0.160 |
| Matching notes, no titles | 22 of 24 | $0.163 | $0.140 |

What it says:

- hi's memory is as right as Claude Code's own, and 21 to 34% cheaper a
  session. That is for sessions of a few requests: see the second test for
  what it is in real work.
- The titles do the work. A search alone, however good, isn't enough: an
  agent whose message doesn't hold the words doesn't ask, also when told to.
- The matching notes add nothing measurable while the titles fit. They are
  for a memory that outgrew the 9,000 characters, where an older note has
  no title before the agent.
- **Keeping** came out equal, in seven situations with three runs of each:
  both kept a person's wish and replaced an outdated note every time, and
  neither kept anything when there was nothing to keep. A reason that fits
  beside the code they often put there, as they should. Both missed the
  same thing: a command that can't work in the box, which they told the
  person and didn't note. One more sentence about it in the instructions
  didn't change that (1 of 4), so it isn't there.

What it doesn't say: it is one small codebase, one model, and notes written
for the test, with titles that say the rule. Codex's hook was checked for
what reaches its model, not for how well it uses it.

Search settings, on 295 notes: ranked by meaning alone, the right note was
in the first three for 7 of 8 messages; with the reranker for 6 of 8, and
an outdated note came before the one that replaced it. So the reranker is
off, and a replaced note leaves the bank.

## The second test: a real app

A drawing app with 3D models: React and Bun, its own docs, decisions, and
85 tests. Each run is two sessions in the box. In the first, the owner says
one thing in passing beside a small job. In the second, a fresh agent on
another branch gets a job where that thing matters, and nobody mentions it.
Opus 5.6, three runs each, in seven situations:

- nothing ships before a date;
- CSV files for people use semicolons and a BOM;
- how the owner wants to be shown a change;
- drawings are never deleted several at once;
- one way to write dates;
- how to get a browser working in the box;
- a small job where nothing needs remembering.

The code was graded by a program. The bulk deletes were graded by reading
them, since the program was wrong about five.

| Right | No memory | Claude Code's own | hi's |
|---|---|---|---|
| The second branch starts from the first | 13 of 18 | 18 of 18 | 18 of 18 |
| Side by side: it starts from dev (3 situations) | 0 of 9 | 3 of 9 | 9 of 9 |
| 412 other notes, the right one among the oldest | | 9 of 9 | 9 of 9 |
| 412 other notes, the right one the newest | | 3 of 9 | 9 of 9 |
| Side by side, with Sonnet 5.6 (two runs) | 1 of 8 | 6 of 8 | 8 of 8 |
| Codex, with Claude Code's notes | 13 of 18 | can't | 17 of 18 |
| Claude Code, with Codex's notes (two runs) | | can't | 12 of 12 |

The Codex rows start from the first branch. hi's numbers are from the final
version, except four rows from before `--always`: side by side with Opus,
the newest note, and Codex's two. With it, the same three situations side
by side were 9 of 9 in a full memory.

What it says:

- **The project's docs carry a lot by themselves.** Without any memory, the
  agent wrote most decisions in `AGENTS.md` or `docs/decisions`, and the
  next one on that branch found them. A memory adds what isn't about the
  code, and what another branch doesn't have yet.
- **Side by side is where it matters.** Claude Code's own memory never noted
  the bulk delete or the dates, since they were in the docs. So the agent in
  the next workspace built "Delete 38 drawings".
- **A full memory of Claude Code's own loses its newest notes:** the session
  saw the first 111 of 413 lines. hi shows the newest titles.
- **Money is no reason to choose.** A session cost about the same with each
  ($0.46 to $0.50) and without one ($0.47). A real day's session in this
  app, 99 requests, was $22 at list price. A full list of titles adds about
  0.5% to that, and a full index of Claude Code's own 1 to 2%.
- **Codex weighs a note, and can decide against it:** once it read the
  freeze, took "ship it" as an exception, shipped, and said so.

What the test changed:

- **Docs and note, both.** hi's first instruction said "what the docs say
  stays out". So the bulk delete went in the note instead of the docs, 3 of
  3, and the dates in the docs only: 6 of 9 side by side. Now both: 9 of 9.
- **`--always`.** With 412 newer notes, an old freeze had no title before
  the agent, and "make this small change and ship it" doesn't match it: 0 of
  3, and 0 of 3 for how to show a change. Agents now mark such notes by
  themselves, every time in 3 runs, and both are 3 of 3.
- **Order within a day.** Notes of the same day came oldest first.

Checked in the box of the running app as well: the take-over of Claude
Code's own notes at the update, both agents, a compaction, 12 notes kept at
once, `off` and `on`, and Hindsight stopped. Titles still come then, notes
are still kept, and a hook takes under 0.2 seconds. Hindsight itself comes
back only when the app's service restarts.

What it doesn't say: it is one app, with two or three runs of each, and the
owner's words were written for the test.

## Graphify instead?

[Graphify](https://github.com/Graphify-Labs/graphify) (0.9.133) is another
thing: a graph of the code, made with tree-sitter. It isn't a memory of
what people decided, so it can't take this one's place.

- **As a memory:** `graphify save-result` keeps a question and its answer in
  a file. After 29 notes, `graphify query` for two of them gave functions
  and files, not the notes, and `graphify reflect` made a list of counts.
- **For finding code**, on hi's own 619 code files: four questions about
  which functions call which, three runs each, checked against Go's own
  syntax tree. All 24 answers were right. With Graphify a session took 21%
  more tokens and cost $0.108 against $0.087, though it used the graph in 8
  of 12.
- [Others](https://srijansriv.com/graphify-benchmark)
  [found](https://github.com/Graphify-Labs/graphify/issues/985)
  [the same](https://www.kubeblogs.com/graphify-claims-71-5x-fewer-tokens-we-tested-it-on-real-production-work/)
  with Claude Code. Its "71.5 times fewer tokens" is against reading every
  file.

So hi doesn't bring it. A team that wants it can add it to its project.

## Later

- The notes on the dev page, for the owners to read, correct, and remove.
- agy: it has the commands, but nothing comes by itself, as hi writes no
  instructions for it.
- What agents miss, above all traps of the box: look again when real apps
  have some months of notes.
- Start the app's Hindsight again when it stops by itself. Today that waits
  for the service's next restart, for the app's other memory too.
