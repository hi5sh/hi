---
title: How the app works
description: "From a request in Slack to production: the lead files what people ask for as tasks, the owners build it with coding agents in the dev box and release it from the dev page, and the lead watches the app and remembers the people."
---

## From a request to production

Someone in the channel asks for something: an idea, a suggestion, a bug
report, or feedback from the app (f-12). The lead shapes it into a task
before it files:

1. **It looks first**: at the open tasks, adding to one that is there
   rather than filing it twice; at the app's docs and code, for how it
   works now; and, when it touches something outside the app (a data
   source, a service, a library, a rule), at the web and that thing's own
   docs.
2. **It talks it through** with the person: what it found, in plain
   words, the choices there are, an idea of its own when it has a good
   one, and the two or three questions that decide it.
3. **It files the task when they agree**, and says its number. The
   task is written for the owner's coding agent: what they want and why,
   what it should do, how the app does it now and where in the code,
   what the lead found with its links, and what's still open.

A typo or a bug with clear steps it files at once; most tasks take a
round or two of talk.

The lead files tasks only for the app's contributors, developers, and
owners, whom the owners choose; being in the channel isn't enough. For
anyone else it still answers, files nothing, and says an owner can make
them a contributor on the dev page.

The owners pick tasks up in the app's [dev box](/guide/app/dev/), with
Claude Code or Codex. Their agent builds the change in Work, the
workspace that stays, puts it on Stage with `hi dev preview`, and takes it
into dev with `hi dev ship`. Production moves when an owner or a developer
clicks **Publish** on the dev page. Only an urgent
[security patch](/guide/app/incidents/#security-patches) goes out by itself.

When someone asks how far something is, the lead answers from the
tasks and the versions (`hi app versions` in its box): filed, started,
in dev to try on Stage, or in production. It doesn't promise when:
the owners decide what comes next.

## What the lead does, and doesn't

The lead is Hermes, in the app's Slack channel. It doesn't build,
merge, or release, and starts work in the dev box only when an owner or
a developer asks it to. It:

- **helps people use the app**, in the channel, from the user
  docs, the specs, and dev's code, which it reads but can't change;
- **shapes what people ask for into tasks**: it reads the code, the
  docs, and the web, talks it through, and files it (`hi app task add`
  and `comment` in its box; the owners close them);
- **starts a task** in the dev box when an owner or a developer asks
  ("start on #9"): it goes to Work, the workspace that stays, and waits
  there while the agent is busy. The lead answers with the dev page's
  link to follow it (`hi app task start`);
- **answers what's the status of something** from the tasks and the
  versions;
- **watches the system**: incidents, jobs, a new version of a project the
  app [adopted](/guide/app/adopt/), and the backups. It restarts the app
  once per incident on its own and asks the owners about the rest (see
  [When something goes wrong](/guide/app/incidents/));
- **says what's the owners'**: anything that changes the app, its data,
  its settings, or what production runs.

## Who may do what

| Who | What they do |
|---|---|
| Anyone in the channel | Talk with the lead in the channel; anyone with the app's link sends feedback from its helper, which goes to the channel |
| Contributors | All of that, and the lead files what they ask for as tasks; a bug they report from the helper, signed in with their own link, becomes a task too |
| Developers | What contributors do, build in the dev box, publish from the dev page, and handle incidents (start work, note, close), in Vibe mode or Pro mode, as each likes |
| Owners | All of that, and the rest of the dev page: Roll back, set dev back to production, Stage's data to production (also at a release), the helper, restarts in an incident, security patches, jobs' rules, and settings |
| An admin on the machine | Change the owners, and roll back, copy data, turn the helper on or off, and set settings with `hi app`, without anyone's yes |

Each action on the dev page is a click by an owner or a developer, logged with their name
("Anna on the dev page") in the versions. Nothing in
Slack moves production: the lead has no command that can.

## The members

`app.json` still lists the members: the lead, a coder, and a reviewer.
They no longer get tasks. They decide which sign-ins the app keeps
(Claude, ChatGPT, OpenRouter), which the lead and the dev box use, and
the coder's and reviewer's agents take turns in a
[deep review](/guide/app/reviews/#a-deep-review). See
[Change a member](/guide/app/setup/#change-a-member).

## The lead in the channel

The lead answers when someone @-mentions it (`@hi`). In that
thread, and in a thread the lead started, it answers every reply
without a fresh @, except one that opens by @-mentioning someone else
(`@anna what do you think?`); elsewhere in the channel people talk among
themselves. It still follows everything: hi keeps a log of the channel,
threads and shared files included, in the app's `channel/` folder, and
every 15 minutes the lead reads what's new and keeps what matters in its
memory: a decision made in passing, a link or a video someone shared, who
cares about what. `hi app channel payments --since 2h` shows you the log.

The channel gets what the lead answers, what an owner's agent posts with
`hi dev say`, and a new production version when whoever publishes it ticks
**Notify in Slack**. Incidents and warnings go to the ops channel. Work in
progress stays in the dev box and on the dev page.

## The lead's memory

The lead's long-term memory is [Hindsight](https://github.com/hindsightai/hindsight):
a memory server that runs beside the lead, keeps the facts, people, and
decisions from every conversation, and recalls the ones that matter before
the lead answers. It runs in a container of its own on the app's private
network, with its database in the app's `memory/` folder. Its model calls
go through the app's proxy like the lead's, so it holds no keys. The
first `hi app up` downloads its image, about 2.2 GB, and its search
models, about 0.5 GB, once for the machine. They find a Swedish fact for
an English question, and the other way. To do without it, set
`"memory": "off"` in `app.json`; the lead then keeps Hermes' small
built-in notepad only.

Hindsight updates as the agents do: `hi agent versions` shows a newer
one, and `hi agent update` (or **Update agents** on the admin page) moves
the machine to it. Each app's memory moves within a minute: hi copies its
folder to `memory.before-<version>` first, as a newer Hindsight changes
the database for good. When hi changes the search models, every fact is
embedded again before the memory starts, in a minute or a few.

The memory is for the people and the conversation. Facts about the app
belong in the project, where the owners' agents read them: the lead puts
what it learns in the task, and the owners put it in the docs. The dev
box's agents have [a memory of their own](/guide/app/dev/#what-the-agents-remember).

## SOUL.md

`lead/SOUL.md` is the lead's identity, and yours to edit. When a
paragraph hi wrote in it changes in a later hi, and you didn't edit that
paragraph, hi puts the new text in on the app's next start. What you
wrote stays.

## The project's map

The project has a map for the agents, `docs/map.md`: what it already has
(pages, routes, tables, shared code) and where each lives, the agents'
counterpart to the user docs (see [The app's docs](/guide/app/docs/)).
The dev box's instructions tell its agents to read it before building,
to extend what it lists rather than build something beside it, and to
keep it current in the same work. Why it's built as it is goes in
`docs/decisions/`.
