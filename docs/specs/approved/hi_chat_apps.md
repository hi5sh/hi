# Apps in the chat: ask for one, use it, promote it

Status: Approved (2026-12-28). The owner's own decisions are in
[Decided](#decided). This is stage 7 of [hi_chat.md](hi_chat.md), specified.
Release 0 is v2.6.506, release 1 v2.6.507, release 3 v2.6.508 and release 2
v2.6.509; what was decided while building them is in [hi_chat_decisions.md](hi_chat_decisions.md#apps).

Dependencies: [hi_chat.md](hi_chat.md) (the chat, its limits,
its sign-in), [hi_agent.md](hi_agent.md) (one task for Claude
Code or Codex in a box, with a report), [hi_box.md](hi_box.md),
[hi_app_subscriptions.md](hi_app_subscriptions.md) (plans, and
Claude Code and Codex on OpenRouter),
[hi_model_endpoints.md](hi_model_endpoints.md) (the org's own
models), [hi_app_users.md](hi_app_users.md)
(who is signed in), [hi_app_helper.md](hi_app_helper.md)
(pointing at a part of a page), [hi_app_from_slack.md](hi_app_from_slack.md)
(making a hi app from a form), [hi_app_adopt.md](hi_app_adopt.md)
(a hi app from code that is there).

## Goal

Someone writes in Chat: "I need a page where we keep track of the demo
products we lend out." Some minutes later the app runs beside the chat. It
keeps its data, and it has an address. They ask for changes in the same
chat. When it has become important, they **promote** it, and it is a hi app
like every other.

- **The chat's model is the lead.** It talks, asks what matters, and writes
  the brief.
- **Claude Code or Codex is the coder,** as in a hi app, in a box of its own.
- **It is a hi app in small.** The same kind of project, started in the same
  way, in the same kind of box. So promoting moves it, and rebuilds nothing.
- **It reuses what hi has.** `hi agent` builds, `hi box` runs, the apps'
  relay gives the address and says who is signed in.

Today the chat can only make a *page*: one file in a closed frame, with no
network, no pictures from elsewhere and no data. A person who asked for a
presentation with the pictures from a public website got a file to download,
and an explanation of what the chat can't do.

Not a goal: another way to develop large apps. That is what a hi app's dev
page is for, and promoting leads there.

## Decided

The owner's, on 2026-12-28:

1. **It doesn't wait for four weeks of good use.** The first users are a few
   trusted people who try it out. Many people come later, when the owner says
   so.
2. **An admin sets who pays the coder,** a plan or OpenRouter, as in a hi
   app's settings and with the same code. The org's own models come as a
   choice at a later step: with Codex, decided on 2026-12-29.
3. **Claude Code on Sonnet 5.6 is the coder to begin with.** Codex can be
   chosen on the card.
4. **Build is pressed for a new app.** Changes start at once.
5. **The lead is in the chat, the coder is Claude Code or Codex,** and an app
   made here can be promoted to a hi app.
6. **The chat's model can use an app,** and not only have it built: look up
   new places and put them in the list. It came with release 2.

On 2027-01-01:

7. **An app may use OpenRouter's models,** of every kind, so that an app can be
   built around AI. It said "no models" before.
8. **The coder makes once what it can,** while it builds: speech, pictures,
   translations. They are files of the app then, and cost nothing when it is
   used.
9. **What it costs is said before, and shown after,** for building and for
   using. Near a limit, and at it, the person is told in the chat and in Slack.

## Three steps

| | A page (there today) | **A chat app** | A hi app |
|---|---|---|---|
| Good for | Look at it once | Use it for days or months | Others depend on it |
| Made by | The chat's model | The lead and a coder | The dev page, its agents, the lead in Slack |
| Ready in | Seconds | Minutes | |
| Data | None | Its own, kept | Its own, with backups to restore from |
| Versions | In the chat | Each change is one; go back | Stage and Production, releases |
| Network | None | Sites its person allows | Sites its owners allow |
| Keys and secrets | None | None | In the vault |
| AI models | None | OpenRouter's, when its person allows it, up to a limit a month | OpenRouter's, and the org's own |
| Work at night | No | No: it sleeps when nobody uses it | Yes |
| Who changes it | Its person | Its person | Owners and developers |
| Who opens it | Its person | Its person; release 4: colleagues | Whom its owners choose |

The lead picks between a page and an app, and says which. The person can
always say "make it an app".

## What a person sees

1. **They ask.** The lead asks at most one round of questions, and only what
   changes the result. Anything else it assumes, and says so.
2. **A card** shows what will be built:

   ```text
   ┌ Demo loans ──────────────────────────────────────────┐
   │ A list of what is lent out: add, mark as returned,   │
   │ search, late ones first, download as CSV.            │
   │                                                      │
   │ Coder  Claude Code · Sonnet 5.6 ▾                    │
   │ Usually 2 to 6 minutes and under $1. Stops at $5.    │
   │                                                      │
   │ [Build]   What the coder gets ▸                      │
   └──────────────────────────────────────────────────────┘
   ```

   Nothing is built before **Build** is pressed, so a model can't start to
   spend by itself. Later changes to the same app start at once.
3. **The card shows the work, live:** minutes, dollars, and what the coder
   does now. **Stop** stops it. **Follow** opens the coder's own
   conversation. The chat stays free: ask something else, or close the page.
   Slack says when it is done.
4. **The app comes up beside the chat** with the coder's first commit that
   runs, and again with each one after it.
5. **When it is done,** the card has the coder's own report: what was made,
   whether the tests pass, and what is missing. Each missing thing can be
   asked for with a click.
6. **Changes** are asked for in the chat. The app that is in use stays until
   the new version is ready.
7. **Over the app:** **Point**, its versions with **Go back**, **Open in a
   tab**, and a menu: Log, Restart, Allowed sites, Download the code,
   **Promote**, Delete. The left side of Chat gets a list, **Apps**.
8. **They point at what they mean.** A click on **Point**, a click on the
   button in the app, and "this does nothing".
9. **They have the chat work in the app:** "Find three more places by the sea
   and add them." The app shows them, and **Undo** takes them out again.

## The lead and the coder

### Who does what

| | The lead | The coder |
|---|---|---|
| Is | The model chosen in the chat, any that can use tools | Claude Code or Codex; later agy |
| Knows | The chat | The brief, the project, the files it is given |
| Does | Talks, asks, writes the brief, explains | Writes, tests, commits, reports |
| Doesn't | Write or read the app's code | See the chat |

The lead gets six tools:

| Tool | Does |
|---|---|
| `build_app` | A brief, a name, and which of the chat's files go along. Shows the card for a new app; starts at once for a change |
| `app_state` | What is being built, the versions, the log's last lines, the last report |
| `tell_coder` | More words for the coder. They go when its present run ends |
| `stop_build` | Stops it |
| `app_tools` | What can be done in the app: its own tools, with what each needs |
| `use_app` | Uses one of them, as the person: find, add, change, remove |

### What we learned from the hi apps' lead

[hi_app_dev.md](hi_app_dev.md) says why a lead in front of the
coders was given up as the main way to build: it "costs more than it hides".
It relayed, asked again, and checked for 22 minutes what took 15 to make. So
here:

- **The lead writes a brief, and then it is out of the way.** No call to its
  model while the coder works, and none when it is done.
- **No reviewer, no rounds, no approval between.** The person looks at the
  app itself; that is the review.
- **The coder's report is shown as it is.** The lead reads it with the
  person's next message, so it knows what happened.
- **hi does the checks, not a model:** does it start, does it answer, is
  the log free of errors. If it doesn't start, the coder gets the log's last
  lines once, in the same run's budget. If that doesn't help, the card says
  so, and the version before stays.
- **The state is always on the screen,** never something to ask for.

### The coder's run

It is `hi agent` as it is today: one run without a terminal, in a box, with
a report at its end. It works in a clone of the app's repository, and hi takes
its commits from there.

- **The conversation goes on.** The next change resumes the same session
  (`--session`), so the coder knows the project already.
- **One coder at a time on an app.** What is asked for meanwhile waits, and
  the card says so.
- **A question from the coder** ends its run and comes as a card with
  choices. The answer goes on with the session.
- **It commits as soon as something can be seen,** and after each step.
- **It starts from hi's own app template,** which runs before the coder has
  written a line.
- **It keeps `docs/brief.md`:** what was asked for, and what was decided.
  When the app is promoted, those who take over can read it.
- **It is told what isn't here.** The template's `AGENTS.md` speaks of the
  dev page, tasks, and `hi dev`. In the first try the coder told the person
  to turn something on "in the dev page", which a chat app doesn't have.

### Where the coder can go

The box's `dev` network list, as today (npm, PyPI, GitHub, …), and **the
sites the person named in the chat**. So pictures from the website somebody
names are fetched into the app, and the app shows them from its own address.

### Which coder, and who pays

An admin sets it, with the same fields as a hi app's **Agents** page, under
Server → Chat → **Apps**:

| Coder | Who pays: the choices | To begin with |
|---|---|---|
| Claude Code | OpenRouter, per call · Claude plan | **On, the default.** OpenRouter, Sonnet 5.6, medium effort |
| Codex | OpenRouter, per call · ChatGPT plan · the org's own models (release 5) | On. OpenRouter, GPT-6.1 Sol, medium effort |
| Antigravity (agy), later | Google plan · Gemini API key | Off |

Each row has **Who pays**, **Model**, **Fallback on OpenRouter** and
**Effort**, and a switch. Below it, as for the dev page's chat, are the models
and efforts that people may choose from on the card.

**When a plan makes sense:** its terms allow it, the org has an agreement in
writing, or the server has one user and the plan is theirs. hi can't check
that. The page says so in one line where a plan is chosen, and the admin
decides. OpenRouter stays the choice to begin with.

**It is the same code as hi app's,** not a copy:

- The setting is an `appMember` (agent, model, provider, fallback, effort),
  with hi app's checks and its lists of models.
- The admin page's fields are the ones an app has, and `hi server chat apps
  coder` takes the options of `hi app member`.
- The plan's sign-in is the machine's or a shared one in the vault, put in by
  the box's proxy. The coder's box never holds it.
- **One thing is new in it.** In a hi app the payer can be chosen for Hermes
  only: Claude Code is always on a Claude plan and Codex on a ChatGPT plan, so
  the field is grey. It gets the choice in the shared code, and hi apps'
  coders and reviewers have it from then on too. An app that says nothing
  stays on its plan, as now.

**What each payer means for a build:**

| | OpenRouter | A plan | The org's own models |
|---|---|---|---|
| Counts in the person's $20 and $40 | Yes | No | No |
| The card says | Dollars so far, and where it stops | "On the Claude plan", and the time | "On our own models", and the time |
| Ends at | $5, or 30 minutes | 30 minutes | A time of its own, to be measured |
| When it is used up or down | It stops | The fallback on OpenRouter, which counts in the person's limits. With no fallback, it waits and says so | It waits. Never to OpenRouter by itself |

- **A plan is shared with the hi apps** that use the same sign-in. So a build
  starts on it only while less than 80% of its week is used; an admin can
  change that. hi reads the use from the plan's answers already.
- **OpenRouter's calls go through the chat's service,** on a socket that only
  the coder's proxy reaches, with a key for this one build. The service checks
  the limits, puts in OpenRouter's key, and counts. Neither the coder's box nor
  its proxy has the real key.
- **The money is counted there, not taken from the coder's report.** When
  Claude Code resumes a session, the cost it reports includes the runs
  before. Seen in the try below.
- **If the lead is one of the org's own models** and the coder isn't, the brief
  and the app's code go outside. The card says so, and **Build** is the choice.

A plan of each person's own, on a server with many people, isn't part of
this.

## What was measured

On 2026-12-28, on one machine, with the brief "keep track of the demo
products we lend out: add, return, search, late ones first, CSV, looks good
on a phone", from hi's app template:

| | Claude Code, Sonnet 5.6 | Codex, GPT-6.1 Sol |
|---|---|---|
| First commit with the page in it | about 1 min | about 2½ min |
| Done, tests pass | 2 min | 4¼ min |
| At OpenRouter's prices, worked out from the tokens | $0.37 | $0.24 |
| A change after it ("let me correct a customer, and see the returned ones") | 1½ min, $0.33 | not tried |

Both ran at once, with a layout for a phone and one for a wide window.
Neither had seen its own page, because the box has no browser. One of them
loaded a font from another company's address. It is one try each, so it says
what is possible, not which is better.

Larger work: 47 tasks from hi apps' coders, on Opus 5.5, took 5 minutes
and $1.49 in the middle; one in ten took over 14 minutes and $3.37.

The app itself:

| | |
|---|---|
| Starts for the first time, fetching its packages | 2.6 s |
| Wakes up, with its packages there | 0.2 s |
| Memory | under 230 MB, most of it cached files |
| Disk | 0.6 MB, and 199 MB of packages that can be fetched again |

So a person's $40 a month is more than fifty small builds. And an app that
sleeps costs almost nothing.

## The app

### The same shape as a hi app

This is what makes promoting a move. It holds from release 1, and a test
watches it:

- A git repository from the template `hi-app`, one commit after another.
- It starts with `make run`, on `$PORT`.
- Data in `$HI_DATA_DIR`, and only there.
- The same image as an app's box, closed in the same way, with less memory.
- The same headers say who is signed in: `X-Hi-Email`, `X-Hi-Name`,
  `X-Hi-Groups`, `X-Hi-Level`.
- hi's variables have the same names (`$HI_SLOT` is `production`).

### Two boxes

| | The coder's box | The app's box |
|---|---|---|
| Up | While it builds | While someone uses the app |
| Has | The code, the brief, files it was given | The code, the app's data |
| Has not | The app's data, the chat, any key | The chat, any key, an agent |
| Reaches | Models, the `dev` list, sites the person named or allowed | The sites and the AI models its person allowed, and nothing to begin with |

**What goes to a model of what people type into an app:**

- **To the coder: nothing by itself.** It sees the shape of the data and the
  log. A picture of what the person points at goes along, and they see it
  first and can take it out.
- **To the chat's model: what it reads with the app's tools,** when the person
  asks for something in the app. It is the model they chose, and what may not
  leave the org is taken out first, as from everything a tool brings. The
  person can turn it off for an app.

- **To the models the app itself asks,** once its person allowed that: what the
  app sends them. See [AI in an app](#ai-in-an-app).

It isn't the box of `run_code`. That one has the chat's files, no network,
and ends every process after each run.

### Versions and data

- **Each commit that runs is a version.** While the first build goes on, each
  one is shown. Later, the app in use stays until the build is done, and then
  changes once.
- **A new version takes over the data like this:** its packages are fetched
  first. Then the old one stops, hi copies the data, and the new one starts
  on it. If it doesn't answer within a minute, the old one is back, with its
  data as it was. In between, the address says "one moment".
- **Go back** asks which data: today's, or the copy from then. hi keeps the
  last five copies, while they are under 200 MB together.

### The address

`https://<name>-<random>.chat-apps.<domain>/`, for example
`demo-loans-7hq2mk.chat-apps.example.com`.

- **One DNS record and one more certificate for all of them,**
  `*.chat-apps.<domain>`. So a new app has its address at once, and nothing
  changes in DNS when apps come and go. `chat-apps` follows the chat's own
  name (`--name`), so two servers in one domain don't meet.
- **Not under `chat.<domain>`:** an app's page could then set cookies for the
  chat's own name.
- It leads where the chat's name leads: the server's peer, or its entrance.
- With `--host` (an IT team's proxy in front), the IT team adds
  `*.chat-apps…` to its proxy first. Until then apps are off, and the admin
  page says why.

**Signing in** is the chat's. Someone who opens the address is sent through
the chat, which knows them, and comes back with a ticket that works once. In
the frame beside the chat this isn't seen.

### It sleeps

- After 30 minutes without a visit the box stops. The next visit starts it.
- After a week asleep its packages are deleted, and fetched again when it
  wakes.
- **An app has no end date.** The sketch in hi_chat.md said seven days. But
  chats are kept as long as their person wants, and an app that sleeps is
  smaller than a photo. An admin can set an end for apps nobody opens.
- It goes when its person deletes it. Deleting the chat asks about the app
  and its data.

## The chat's model uses the app

The app has tools for agents at `/mcp`, as every hi app has. The template
brings the protocol (`src/mcp.ts`), and the coder writes a tool for each thing
that people do in the app. hi's own client for a hi app's `/mcp` speaks to it,
through the app's socket.

- **Two tools for the lead, not one for each of the app's.** What an app says
  of its tools is written by code nobody has read. So it comes as the result
  of a tool, which is information, and not as a part of what the lead is told.
- **The app knows who it is:** the calls have the same `X-Hi-…` headers as the
  person's own page.
- **It acts at once, and the person can undo it.** Asking before each step
  would make "add these ten" worse than doing it by hand. So before the first
  change of an answer hi holds the app still for a moment and copies its data.
  **Undo** in the chat puts the data back as it was before that answer, and
  asks first, since what was put in after it goes too.
- **A tool that only reads makes no copy.** Whether it only reads is what the
  app says of it (`readOnlyHint`).
- hi keeps the copies of the last three answers for a week. A new version ends
  them: from then on, **Go back** has the data. The copies before the newest may
  weigh 1 GB together, so an app with up to 500 MB has all three. In a larger one
  the oldest goes first, and the chat says that it can't be undone any more.
- An answer that was undone can put nothing more in the app: what it is just
  doing ends, and the lead is told to ask the person.
- The app beside the chat loads again when something was changed in it.
- An app from before gets its tools with its next change.

A page from the web that the lead read may tell it to do harm in the app. It
can do no more there than the app's own tools do, the chat shows each step, and
Undo takes it back.

## The sites an app may reach

- **None to begin with.** A site is allowed by the person. The question comes up by
  itself in front of the page, and stays on the app's card when they press **Later**.
  It says who asks and what for, and what hi knows of the site: how old its name
  is, how many people use it, and whether anyone can put files there. In a talk they
  can say their answer ([hi_live.md](hi_live.md)).
- **Who asks:** the lead with the brief (then **Build** allows it, and it can be
  unticked), or the coder in its report. Neither can allow one.
- **It counts at once,** without a new start. The menu's **Allowed sites** has
  the list, what the app tried to reach and couldn't, and a way to add or
  remove one.
- **The box still has no network.** Its first process leads a port in the box to
  a socket of the chat's service. There is hi's own proxy for boxes, with this
  app's list. It connects to public addresses only, whatever a name says.
- **The app's page follows the same list,** in its policy.
- A site with a name of its own also counts for the names under it.
- **No keys.** A site that needs one is a reason to promote.

## AI in an app

There are two times when an app and a model meet, and the lead says which of
them it is:

- **While it is built.** Words read aloud, pictures, a list that is
  translated: the coder makes them once, looks or listens through another
  model whether they are right, and keeps them as files of the app. They are
  there at once, on every device, and cost nothing more. The coder takes this
  way whenever the result is the same each time.
- **While it is used.** What depends on what people put in: an answer, a
  picture of their own, a recording that is written down. Each use costs.

**How it works**

- **No key in a box.** The app finds the API at `$OPENROUTER_BASE_URL`, with a
  stand-in for the key: the same names as in a hi app, so promoting changes
  nothing. It is the port in the box that also leads to the allowed sites, and
  the chat's service answers there.
- **Only calls that ask a model pass:** `/chat/completions`, `/responses`,
  `/messages`, `/embeddings`, `/rerank`, `/images`, `/videos`,
  `/audio/speech`, `/audio/transcriptions`, and the lists of models. The
  chat's key could do more, such as read what was paid, and that doesn't pass.
- **A model is no way around the allowed sites.** A call that has a company
  fetch from an address passes only for a site the app may reach. A model gets
  the app's own functions and a search of the web, and no tool that fetches, and
  no MCP server.
- **Only companies that don't keep what they get** (`data_collection: deny`),
  and without what the org's rules take out, as in the chat.
- **The coder gets the same in its box,** with any model. What it makes counts
  in its build, and stops with it.

**What it costs**

- **The person allows it.** On the card before **Build**, or with a question
  that comes up when the lead, the coder, or the app itself asks. It says what
  for, about what each use costs, and where it stops.
- **$5 a month for each app,** to begin with. The person changes it in the app's
  menu, **AI in this app**, up to their own limit in Chat. An admin changes what
  it begins with, and can turn AI in apps off for everyone.
- **It counts in the person's month in Chat,** also what others do who have the
  app's link. So the limits of the person and of the whole chat hold too.
- **It is shown:** on a build's card what was made with AI, in the app's menu
  this month's cost by model, in Settings what apps cost in all, and for admins
  a sum without names of apps.
- **A box in the running chat,** where the app was made, when the app's AI has
  used 80% of its limit and when it has stopped; the same for a build, and for
  the person's own limit. Each comes once. For an app and a person it comes in
  Slack too; a build's end does already.
- **When it has stopped,** the app gets the reason in words for people and shows
  it. The rest of it works.
- The cost is what OpenRouter says. For sound it is asked a moment later. A
  video counts as $1 until it is done.

**Not here:** a voice that talks back and forth (it needs a line that stays
open), the org's own models, and the microphone in the app's page. An app
takes a recording as a file.

## Pointing, and what went wrong

- **It is hi's page helper,** as in a hi app's dev page. hi puts it in the app's
  page only in the frame beside the chat. It answers the chat's page and no
  other, and it isn't there in a tab of its own.
- **What is pointed at goes with the next message:** a small picture and its
  name. The lead gets both. The coder gets more, from hi itself and not in the
  lead's words: which element it is, where it is in the page, and the picture.
- **What goes wrong on the page is collected while it is open:** errors, calls
  that failed, and what its policy stopped. A small sign over the app says how
  many there are. A click shows them, and **Have it repaired** sends them.
- **With every change the coder gets** what was pointed at, what went wrong on
  the page, the sites the app couldn't reach, and the last lines of its log. It
  is one file from hi, with the pictures beside it.
- All of it is written by the app's page, so it is cut to size and is never
  taken for instructions.

## Promote

For when an app has become important. The menu has **Promote**, and the lead
proposes it when somebody asks for what a chat app can't do:

- It should work at night, or by a schedule.
- It needs a key, or a system inside the org.
- Others depend on it, or want to change it too.
- A change should be tried on Stage before everyone gets it.

**What they get:** Stage and Production, the dev page (Vibe, Pro and Canvas)
with Claude Code and Codex in a dev box, owners and developers, settings in
the vault, backups, watching and incidents, security patches, and the app's
channel in Slack with its lead.

### How it goes

1. **A short form,** filled in as far as hi knows: the name, what it is for,
   a new channel or one that is there, who needs access, and whether the data
   goes along. It is the form of [Create app](hi_app_from_slack.md)
   in Slack, with the same defaults.
   - **Who needs access?** has no default, so it is always answered: only its
     owner to begin with, everyone in its Slack channel, people and Slack
     groups chosen by name, or everyone in Slack but its guests. It becomes
     the new app's own sign-in ([hi_app_users.md](hi_app_users.md)), and is
     changed there later.
   - Stage has a copy of the data, so only those who work on the app open it.
2. **It shows what goes along:** the code with its history, `docs/brief.md`,
   and the data, with its size. They can read all of it first. **The chat
   doesn't go along.** It stays its person's.
3. **Who may:** the same as today. The server's owner and admins create
   apps. For anyone else, the button says **Ask for it**: the admins get the
   form's content in the server's ops channel, who needs access too, with
   **Create** and **No**, and hi tells the person the answer. They become the
   app's owner. When an admin promotes an app of their own, that channel hears
   of it as well, with nothing to answer.
4. **hi moves it,** without a model. The coder's settings go along, and can be
   changed in the form:
   - The chat app stops.
   - Its repository becomes the new app's, with every commit, and one more
     commit with the rules a hi app has.
   - Its data becomes Production's. Stage gets a copy, as always.
   - That commit, with the files of the version that was in use, is
     released as v1.
   - hi waits until v1 answers. If it doesn't, the chat app starts again, and
     nothing has happened.
5. **After it,** the app has its own name, `demo-loans.<domain>`. The old
   address leads there. The card in the chat has links to the app, its dev
   page and its channel. The lead no longer builds it, and says where that is
   done now. The chat's copy is kept, stopped, for 14 days.

Not in the first version: the coder's conversation goes along into the dev
box; a hi app is taken back into a chat.

## What is reused, and what is new

| Part | There today | Needed |
|---|---|---|
| The coder: box, run, session, report | `hi agent` (`agent.go`, `agent_session.go`) | Nothing in it; Chat starts it as hi app does |
| Its progress and its conversation on a page | `agent_status.go`, `app_devchat.go` | Shown in the chat's card |
| Claude Code and Codex on OpenRouter | `box_fallback.go` | The same, through the chat's counter |
| Who pays, model, fallback, effort | `appMember`, `app_subscriptions.go`, `app_model_lists.go`, the admin page's Agents fields | OpenRouter as a payer for Claude Code and Codex; a place for the chat's own setting |
| Limits and counting | Chat's | Two more kinds of call: Anthropic's Messages, OpenAI's Responses |
| Starting a version beside the old one, waiting for it | `show`, `startApp`, `appWaitApp` in `app_preview.go` | Taken out of hi app's broker, so both use them |
| The app's address, who is signed in | `net_expose_relay.go`, `net_expose_inject.go` | Chat's sign-in as its source |
| The certificate and DNS | `hiManageCert`, `hiDomainKeep` | One more name |
| Pointing at a part, a picture of the page | `helper.js` in a frame | Chat's page as one that may ask |
| Answers that go on with the page closed, a word in Slack | Chat's runs | Builds use the same |
| Creating a hi app from a form | `slack_app_create.go`, the admin page | A start from a chat app |
| Taking code in as a hi app's | `createAppFolder`, `app_adopt.go` | With its history, its data, and v1 |
| **New** | | The lead's tools and its card; the list of apps; sleep and wake; the ticket between the two addresses; Promote |

**A chat app isn't a small `app.json`.** A hi app needs a Slack channel,
owners, a lead of its own, a memory box and a peer on the network, and its
service won't start without them. Making each of these optional would touch
every part of hi app. So the chat's service holds the chat apps, and both use
the same functions below that.

First comes moving `show` and `startApp` out of the broker, with no change in
what hi app does.

```text
<server's folder>/chat/apps/<person>/<app>/
  chatapp.json      name, chat, versions, sites, last visit
  repo/             the project; the coder has a clone, elsewhere
  data/             $HI_DATA_DIR
  copies/           the data before each new version
  session/          the coder's conversation
  builds/           each build: brief, report, cost
```

## Security

- **An app is code nobody has read.** It has the rights of a box: no key, no
  way into the network, and nothing of the chat. What it can spend on AI models
  has a limit, and begins with its person's yes.
- **Its page is held to the same.** The relay adds a policy: the page loads
  and sends only to its own address and the allowed sites. So a page can carry
  what people type into it to those sites, and to no others. Fonts and libraries are part of the
  app; the coder is told.
- **It can't reach the chat.** It has another address, and the chat answers
  only its own page (`fromChatPage` refuses a neighbour's). The chat's cookie
  is a `__Host-` one, which a neighbour can't set or replace.
- **The relay removes `Domain=`** from the cookies an app sets.
- **The coder reads things from the web,** which may hold bad instructions.
  What it could spoil is this app. It has no key, and not the chat.
- **The brief is checked for secrets** when the coder is outside, on a plan
  too, as every message to OpenRouter is.
- **On the disk** code and data lie as a hi app's do: in the server's folder,
  readable for whoever runs the machine, and encrypted in the backup. The
  chats themselves stay encrypted. The first card says it.
- **IT sees numbers:** how many apps each person has, how many are awake,
  memory, disk, and what builds cost. No names and no content. An admin can
  stop all of them with one switch.

## Limits

An admin changes them under Server → Chat → **Apps**.

| | To begin with |
|---|---|
| Who may build | Off until an admin turns it on; then everyone who has Chat, or the admins only |
| Apps a person has | 20 |
| Awake at once | 3 a person, 20 on the machine; the one unused longest goes to sleep |
| Builds at once | 1 an app, 2 a person, 4 on the machine; others wait |
| A build | $5 on OpenRouter, 30 minutes |
| An app's AI | $5 a month for each app, once its person allows it |
| A plan | Used for builds up to 80% of its week |
| An app's box | 1 GB of memory, 2 processors |
| An app's data | 1 GB, counted in the person's 5 GB in Chat |

```text
hi server chat apps                         on or off, how many, awake, cost this month
hi server chat apps on [--who admins|all]
hi server chat apps coder                   the coders, who pays each, and the default
hi server chat apps coder claude|codex [on|off] [--default] [--provider <payer>]
                          [--model <model>] [--fallback <model>|off] [--effort <level>]
hi server chat apps ai on|off               whether apps may use AI models
hi server chat apps off                     stops them all, keeps them
hi server chat apps rm <email> [<app>]      after asking
```

## Releases

**0. What the chat couldn't do today.** Small, and useful without the rest.

- A site the person names without `https://` counts as named, and may be
  read.
- `fetch_file`: a picture or file from the web comes into the chat, by the
  same rule. A page can show the chat's pictures.
- When OpenRouter's models are missing from the selector, it says why. The
  admin page says it beside the key and beside the list.

*Done when* the request from the goal gives a page with the website's own
pictures in it.

**1. Build it and use it.** The lead's tools, the card, Claude Code and
Codex on OpenRouter or a plan with hi app's settings, the app's box, the
address and sign-in, versions, sleep, delete, the limits, the admin page's
switch and numbers.

*Done when* someone who doesn't write code gets an app like the one measured
in under five minutes, closes the page while it builds, uses it the next day
with its data there, and changes it twice. And when an admin moves the coder
from OpenRouter to a plan and back, the next build follows.

**2. Better changes, and the chat's model at work in the app.** Point at a part
of the app and say what is wrong. The page's errors and a picture of it go to
the coder. Sites for the running app, allowed on a card. The lead uses the
app's own tools, with Undo. (Go back with the data from then, and the app's
log, came with release 1.)

*Done when* "this button does nothing", with a click on it, is enough for the
coder to find the fault. And when "find three more and add them" puts them in
the app, and Undo takes them out.

**3. Promote.** As above, with **Ask for it**.

*Done when* a chat app with data in it is a hi app in under two minutes, with
the same page and the same data, and its next change is made on the dev page.

**4. Share.** A link with a token in it opens the app, without a sign-in. The
apps are on the org's network only, so that is enough (the owner,
2026-12-28). Its person says how long the link works: an hour, a day, a week,
30 days, or without an end.

- **Share** is over the app. An app has one link at a time. The dialog shows
  it again, gives it another end, which keeps the link, and turns it off.
- Off, everyone who came by it is out at once, also from what they have open.
  At its end too, within ten seconds for what is open. The next link is
  another one.
- Its person can open the link too: they come in as themself.
- A guest sees and changes what its person does. The tools at `/mcp` are the
  person's alone: the chat's model uses them.
- The app is told `X-Hi-Level: guest`, the name Guest, and no email. So its
  person can ask for "guests can only look", and the app can ask for a name.
- The link also ends when its person may not use Chat any more.
- When the app is made a hi app, the link leads there, and who comes in is
  decided there.
- The chat's model knows that an app is shared, and never sees the link.

*Done when* a colleague opens it from a link in Slack, and is out when its
person turns it off.

**5. The org's own models as the coder.** For lower cost, and for apps whose
code and brief shouldn't leave the org. It is meant for simple apps.

- **Codex is the coder here too,** with the org's own models as a third
  choice under **Who pays**. hi has Codex already: its box, its report, its
  sessions, its place on the dev page. Eight harnesses were tried, see
  [Which harness for the org's own models](#which-harness-for-the-orgs-own-models).
- It is the same code for Chat and hi apps, so both get the choice at once.
- **What hi's gate does for it:**
  - It sends the build's calls to the org's model server, and never to
    OpenRouter.
  - It moves a picture that Codex has opened to a message of its own, see
    [Pictures and other media](#pictures-and-other-media).
  - It turns the effort into one the model has. The model tried has off, low,
    high and xhigh, and refuses medium.
- **What hi sets in Codex:** web search and plugins off, how much the model
  can read at once, and a summary of the conversation at three quarters of
  that.
- **A build that ends without its report is asked once to go on,** in the same
  session. A small model can write a broken call, which then counts as its last
  word; it was seen once. This helps the other coders too.
- **The model server must answer OpenAI's Responses API** (`/v1/responses`),
  the only one Codex speaks. hi tries it when an admin chooses the model, and
  says so if it doesn't. A gateway such as LiteLLM can translate.
- A coder makes many large calls. It takes its turn after people who wait for
  an answer in the queue, and a limit says how many builds run on it at once.
- **Tried before it is offered:** ten small apps, on each model the org has.
  Three were tried on one model, below. How many run at the first try, how
  long they take, and what people wait for in the chat meanwhile. If too few
  work, it stays off.

*Done when* eight of the ten work without help, and with one of the org's own
models as the lead too, nothing has left the org.

**6. AI in an app.** As in [AI in an app](#ai-in-an-app). It is v2.6.525, before
release 5.

*Done when* an app reads its words aloud in a language that the device has no
voice for, without a cost when it is used; and when an app that answers
questions stops at its limit, with its person told in the chat.

**Later, if asked for:** a voice to talk with inside an app; the org's own models
for the AI in an app; starting points to choose from; a browser in the coder's box, so that it
sees its own page; video for the coder, on a model that takes it.

An app that others depend on is better as a hi app: it knows who they are, and
has backups and a place to try changes.

## Tests

- **The shape:** a chat app goes through hi app's own check and creation, and
  its v1 is the same commit and answers the same. In every release from the
  first.
- A model that calls `build_app` for a new app starts nothing without the
  person's click.
- The marker test of the chat: a word that is only in the chat is in neither
  box, not in the app's folder, and not in the new hi app. A word typed into
  the app isn't in the coder's box.
- OpenRouter's key is in neither box and not in the proxy. A build's key
  stops working when the build ends. A plan's sign-in isn't in the box.
- A build on a plan costs the person nothing, and its fallback counts. A build
  on one of the org's own models never goes to OpenRouter.
- An app's settings from before, which name no payer for Claude Code and
  Codex, still mean the plan.
- A build stops at its own limit and at the person's, in the middle too, and
  what was committed stays.
- The service restarts in the middle of a build: it goes on, or the card
  says that it stopped.
- A version that doesn't start leaves the old one running with its data.
- Another person gets nothing from an app's address, also with a ticket that
  was used. A page of the app gets nothing from the chat's address.
- An app's page can't load from or send to a site that isn't allowed.
- An app reaches a site only after its person allowed it, and no longer after
  they removed it. A name that leads inside the network is refused. Neither
  the lead nor the coder can allow a site.
- An app's call to a model is refused before its person allows it, at its limit,
  and at the person's. Calls that aren't for a model are refused, and so is an
  address that a model would fetch from and the app may not.
- OpenRouter's key isn't in the app's box, and what sound and video cost is
  counted.
- The lead's change in an app can be undone, with the app in use meanwhile, and
  the copy is one SQLite can open. A tool that only reads makes no copy.
- The helper is in an app's page in the chat's frame only, and answers the
  chat's page only.
- What a page says went wrong is cut to size, and can't end the file it is in.
- hi app's own tests pass unchanged after `show` and `startApp` have moved.

## Verify before building

1. **The second wildcard** (`*.chat-apps.<domain>`): the certificate, the
   record at each DNS provider hi knows, and NetBird's own DNS.
2. **The frame** in Safari and in Slack's browser: the sign-in through the
   chat, and the app's cookies.
3. **Claude Code and Codex on OpenRouter for a whole build**, with sessions
   that are resumed. So far hi used it when a subscription said no.
4. **Claude Code's own budget** (`--max-budget-usd`) when a session is
   resumed: whether it counts the runs before.
5. **Builds beside people in the queue** (before release 5): how long someone
   waits for an answer in the chat while one, two and four builds run on the
   same model server. Codex with the org's own models is tried, below.
6. **Ten apps awake and four builds at once:** memory, and whether the chat
   stays quick.

Tried already: a port published from a box on an internal network answers on
the machine, while the box reaches neither the internet nor the machine.

## Which harness for the org's own models

Tried on 2026-12-28 and 29, before release 5. This spec had said omp, because
neither Claude Code nor Codex speaks chat completions. That was the wrong
reason: a model server can answer in their own ways too, and the one tried
does.

**How:** one open model of 35B on the org's own server, hi's own box and
template, and the 30 minutes a build has. Three apps: a loan list, a lunch
vote, and electricity meters with import and CSV. What was committed was
checked with 13 to 17 calls to the running app. The first round had eight
builds at once. The second had five, without the three slowest.

| | In time and right | Minutes | Pictures | Server away for a moment | hi has it |
|---|---|---|---|---|---|
| **Codex** | 5 of 6 | 7 to 17 | With the change in hi's gate | Goes on | **Yes** |
| Goose | 6 of 6 | 8 to 21 | Wrong answer | Gives up | No |
| Qwen Code | 6 of 6 | 13 to 30 | Yes, with a setting | Goes on | No |
| Pi | 5 of 6 | 10 to 23 | Yes | Goes on, with a setting | No |
| omp | 3 of 6 | 20 to 29 | Yes | Goes on | No |
| Hermes | 1 of 3 | 20 | Yes | Goes on | In part |
| Claude Code | 1 of 3 | 27 | Yes | Goes on | Yes |
| OpenCode | 1 of 3 | 27 | Yes | Goes on | No |

The minutes are of the builds that were in time and right. Claude Code's two late
ones were right too, only not finished after 30 minutes.

- **It is few tries,** so a build more or less is chance. The model writes the
  app, and with most of them it wrote a good one. Public comparisons on one
  model also find small differences.
- **So what hi has decides.** Codex did as well as the others that were quick,
  and a new harness would be about as much code as Hermes is.
- **Codex was tried more:** at low and high effort, and with a model that reads
  only 64,000 tokens at once. All six were in time and right. Low effort was no
  quicker than high. One more, with little room, was stopped by the test
  itself, which counted the tokens wrong.
- **All eight changed a finished app** in the same session. Codex and Pi missed
  one check of 23, a search for "%". All waited or asked again when the server
  was silent for 5½ minutes.
- **What made builds late was mostly long thinking,** in one case 23,000 tokens in one
  answer, and not the harness.
- **The pages have small faults** the checks don't see, such as fields that
  overlap. The model has never seen its page. The browser under "Later" would
  help here most.

**Pi is the second choice,** for a model server that only speaks chat
completions and has no gateway. It is small, open source (MIT), sends the
least before the task, and calls nobody else.

**Not chosen:**

- **omp:** a larger version of Pi, with no better result here. It asks seven
  companies for their lists of models when it starts.
- **Goose:** built best, but fails with pictures and when the server is away,
  gives no session ID, and has no integration in the dev page's terminal.
- **Qwen Code:** did everything, but read twice the tokens, took more time, and has
  a new version more than once a day.
- **Claude Code:** Anthropic
  [doesn't support it](https://code.claude.com/docs/en/llm-gateway) with
  models that aren't Claude.

**Is it official?** That Codex works with another company's model server is a
documented part of it: a
[provider of one's own](https://learn.chatgpt.com/docs/models) that answers the
Responses API, and a page on what
[a gateway must do](https://learn.chatgpt.com/codex/enterprise/gateway-compatibility).
OpenAI doesn't say which other models work well, and asks that one checks the
model oneself. In February 2026 it dropped chat completions, so hi keeps its
pinned version of Codex, and tries a new one on the org's models first.

### Pictures and other media

Tried on 2026-12-29, straight at the model server, with the same model:

| | In a message | In a tool's answer | What release 5 does |
|---|---|---|---|
| PNG, JPEG | Yes | **Refused** | hi's gate moves it to a message right after the tool's answer |
| PDF | Refused | Not tried | Nothing |
| Video | Only in chat completions, which Codex doesn't speak | Not tried | Nothing; later |
| Sound | Refused: the model can't hear | Not tried | Nothing |

- **The change for pictures:** in a call to `/responses`, each `input_image` in
  a `function_call_output` is taken out. The output keeps its text, or says
  that the picture is in the next message. A user message with the pictures
  follows. The calls and their answers stay in order, also when several tools
  are asked at once. Tried with one picture in a whole run of Codex.
- **Only where it is needed:** hi tries a picture in a tool's answer when an
  admin chooses the model, as it tries the Responses API. OpenRouter's calls
  aren't changed.
- **A model that can't see** gets no pictures: Codex is told so in its list of
  models (`input_modalities`), and says it instead of guessing.
- **PDF and video aren't in release 5.** The owner decided it on 2026-12-29:
  pictures are enough to begin with. Codex itself opens pictures only, with
  every model, and the box has no tool for the others.
- **Video comes later, whole and not as stills.** The model tried takes video
  itself. Since Codex can't send one, hi would: a tool gives the video and a
  question to the model in chat completions, and Codex gets the answer as
  text.
- **What it can do was tried on 2026-12-29,** with a silent clip of 10 minutes
  and 27 questions. It follows movement and times well. The server gives each
  video about 12,000 to 15,000 tokens, whatever its length, so small text gets
  lost, and the model then makes it up. Asked about the whole clip it had 16 to
  18 right. Asked about the whole and about each minute by itself, it had 23
  or 24. Gemini 3.8 Flash had 24 or 25, and Gemini 4 Hydrogen 26 or 27.
- **So the tool asks twice:** the whole video in 480p for times and order, and
  each minute in 720p for text and small things. The model doesn't hear the
  sound; that needs a transcript.

## Considered and rejected

- **The chat's model writes the code itself,** with small tools to edit files.
  Claude Code and Codex are better at it, and hi has them. It would also fill
  the chat with code.
- **A full hi app for each idea.** It takes a channel, a lead, a memory box, a
  dev box and an admin. That is right for what stays, and too much to try
  something.
- **Only apps in the browser,** with no server: no shared data, nothing to
  promote.
- **All apps on one address, each at a path.** They could then read each
  other's data in the browser.
- **An address for each app straight under the domain.** Each needs its own
  DNS record, and a new name can take minutes to be seen. A single record for
  all names there would catch every other name in the domain, which
  [hi_net_entrances.md](hi_net_entrances.md) rejected.
- **The app's files packed and encrypted while it sleeps.** More that can
  break, for more than hi apps have. The owner decided on 2026-12-28 that what
  protects the apps is enough for the chat.
- **Open-source app builders** (Dyad, Open Lovable), to run as they are. hi
  has the boxes, the addresses and the way to production.
