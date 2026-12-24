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
  9,000 characters (about 200 notes). Again after a compaction.
- **Whole notes with a message or a task** whose words they match in
  meaning: at most five, each once a session.
- **On asking:** `hi dev memory`, `show <id>...`, `recall "<…>"`.
- **Keeping:** `hi dev memory keep "<title>" "<fact>"`. It shows the notes
  near it, so one that says the same is replaced (`--replace <id>`) and not
  doubled. What a note said before stays on record, out of the search. A
  note with a setting's value in it is refused.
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

## The test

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
| hi's | 21 of 21 | $0.128 | $0.078 |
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
  session. With few notes the difference is small in money.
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
