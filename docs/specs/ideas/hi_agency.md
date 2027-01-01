# `hi agency`: an organisation of agents that does work, day and night

Status: Draft (2027-01-01), for the owner's [decisions](#for-the-owner-to-decide).

Dependencies: [hi_agent.md](../approved/hi_agent.md) (one task for one agent
in a box, with a report), [hi_box.md](../approved/hi_box.md),
[hi_app_agents.md](../approved/hi_app_agents.md) (an app's tools at `/mcp`),
[hi_app_jobs.md](../approved/hi_app_jobs.md) (incidents),
[hi_model_spend.md](../approved/hi_model_spend.md) (counting and budgets),
[hi_server_vault.md](../approved/hi_server_vault.md) (keys),
[hi_live.md](../approved/hi_live.md) (voice, and one set of tools for a page),
[hi_web_reader.md](../approved/hi_web_reader.md), and the draft
[hi_call.md](hi_call.md) (other companies' APIs, with the key on the server).

## Goal

A hi app is built and works. Now somebody has to run what is around it: answer
its customers, tell people about it, watch the competitors, find out what to
improve, send the invoices. That is an organisation, and hi can't make one yet.

`hi agency` makes one. A person says what should be achieved. hi proposes who is
needed, what each of them does, and how work goes between them. The person
changes it, tries it on made-up work, and starts it.

- **Any structure.** A business is one. A line of four steps is another. So is a
  single agent that wakes each morning. hi has the parts, and no fixed form.
- **With an end, or without.** "Choose a supplier by 15 February" ends and is
  cleared away. "Run the shop" goes on.
- **Many on one server,** each apart from the others, as hi apps are.
- **People stay in charge of what matters:** money, promises, and what the world
  sees. hi enforces that, not the instructions to a model.

Not a goal: a company with no people in it. Somebody owns each agency, and
answers for what it does.

## In one picture

```text
 a person   ─┐
 a schedule ─┤            ┌─────────┐ hands over ┌─────────┐
 an email   ─┼─▶ WORK ──▶ │ a role  │ ─────────▶ │ a role  │ ──▶ done
 a call     ─┤  (items)   └────┬────┘            └────┬────┘
 an app     ─┘                 │ asks to act          │
                               ▼                      ▼
                     hi: allowed? within limits? needs a yes?
                               │
                               ▼
              the app · email · phone · the web · other services
```

**hi is what runs day and night. The agents don't.** hi is ordinary code: it
takes in what comes, wakes the right role, checks what it may do, counts the
money, and keeps the record. An agent wakes for one piece of work, does it, and
is gone.

## What we have learned already

Four things decide the design. The first two are our own.

1. **A manager in front of the workers costs more than it gives.** hi apps began
   as a virtual team with a lead that handed out tasks. It was given up in
   v2.0.0: a chart was done in 15 minutes, and the lead checked it for 22 more
   ([hi_app_dev.md](../approved/hi_app_dev.md)). So work goes straight to the
   role that does it, and hi passes it on. A role that leads others is possible,
   and never the default.
2. **Plain code watches; a model is woken when there is something to do**
   ([hi_app_jobs.md](../approved/hi_app_jobs.md)). A role that is woken every 5
   minutes only to look for work, with three calls each time, costs about $600 a
   month on Sonnet 5.6.
3. **More agents are often worse.** One study of 260 set-ups saw multi-agent
   systems do 81% better on work that splits into independent parts, and 39 to 70%
   worse on work where each step needs the one before. Agents that worked
   unchecked made errors grow 17 times, with a central check 4 times. So hi
   proposes few roles, and gives a reason for each.
4. **Procedures and tools helped a real small business more than a boss did.** In
   Anthropic's Project Vend an agent ran a shop. It got better with a customer
   register, real costs in front of it, and checklists. Its "CEO" agent said yes
   to eight requests for each one it refused, and the two talked about eternity at
   night. People also talked it into a new CEO. So roles here can't chat with each
   other, limits are in code, and a person checks what is paid.

## The parts

Seven words. Every organisation is made of them.

| Part | Is | Example |
|---|---|---|
| **Role** | Who: instructions, a model, what it may use, its limits | Support |
| **Work item** | What: one thing to be done, with its whole history | "Anna asks for her money back" |
| **Wake** | When a role starts: an item arrives, a time, an event, a date it waited for | Mondays at 7 |
| **Route** | Whom a role may hand work to | Support → Finance |
| **Connection** | What it reaches: a hi app, a mailbox, a number, the web, a service | support@shop.example |
| **Yes** | What needs a person, and which person | Refunds over $50: the owner |
| **Goal** | What it is all for, how that is measured, and when it ends | 200 customers by June |

### Work items

An item is the only way work moves. This is what keeps it under control:

- **An item always has exactly one holder:** a role, a person, or a date it waits
  for. So nothing is forgotten, and two roles never do the same thing.
- **A run ends in one of five ways:** done, handed over, waits for a person, waits
  for a date or an answer, or failed. A run that ends without saying which is asked
  once. Then it is an incident.
- **Roles don't talk. They hand over an item,** with what was done and what is
  asked for.
- **It can't go round for ever.** After 12 hand-overs, $5, or two returns to the
  same role with nothing new, it goes to a person.
- **Its history is written by hi:** each run, each action, each yes, what it cost.

### Any structure, from the same parts

The routes make the form. hi has no list of allowed forms, and the Builder knows
these well:

| Form | How | Good for |
|---|---|---|
| One role | No routes | A watcher, a weekly report |
| A line | A → B → C | Find, write, check, publish |
| A desk | One takes everything in and hands it to who knows | Support, a front office |
| A leader | One splits the goal into items, others hand back | A project with a deadline |
| A pool | Many of the same role take from one queue | 300 companies to look up |
| A panel | Several do the same item apart, one chooses | A choice that is expensive to get wrong |

A business is several of these beside each other, with a few routes between.

### How it is written down

A person never has to open these files. The Builder writes them, and the page
shows them. They are in git, so each change can be seen and taken back.

```jsonc
// agency.json
{
  "name": "shop-office",
  "goal": { "text": "200 paying customers", "measure": "shop: customers_paying",
            "target": 200, "by": "2027-06-30", "then": "review" },
  "apps": ["shop"],
  "roles": {
    "support": {
      "does": "Answers customers by email",
      "model": "anthropic/claude-haiku-5.5",
      "wake": [{ "on": "mail", "box": "support" }],
      "hands_to": ["finance", "improvements"],
      "may": {
        "shop.find_order": "do",
        "mail.reply": "ask",
        "shop.refund": { "level": "ask", "most": 50 }
      }
    },
    "competitors": {
      "does": "Finds what changed at five competitors",
      "model": "anthropic/claude-sonnet-5.6",
      "wake": [{ "every": "week", "day": 1, "at": "07:00" }],
      "hands_to": ["improvements"],
      "may": { "web.read": "do" }
    }
  },
  "limits": { "month_usd": 150, "item_usd": 5 }
}
```

Each role also has `ROLE.md` (what it does, how, and when it is done),
`procedures/` (checklists such as "a refund"), and `LEARNED.md`.

## The Builder

What the owner called a "meta app builder". A conversation beside a picture of
the organisation.

1. **They say what they want.** "The shop works. I want somebody to answer
   customers, and to tell me each week what the competitors do."
2. **It asks one round of questions,** only what changes the result: what may it
   promise a customer, who says yes, what may it cost.
3. **It proposes the smallest organisation that works,** as a picture: the roles,
   the routes, what each may do, and about what a month costs. A role has to have a
   reason to be one of its own: other rights, another time to wake, another model,
   or work at the same time. Else it is a procedure of a role that is there.
4. **It says what is missing.** "There is no customer register. I suggest a hi app
   for that."
5. **They change it,** in words or in the picture: pull a line, open a role.
6. **They rehearse** (below), and press **Start**.

Later it is the same conversation. "Why did nobody answer Anna?" gets an answer
from the record. "Be less formal" becomes a change to `ROLE.md`, shown as a change
to accept.

**An agency never widens itself.** A role can propose a better procedure or a new
role. What it may do, its limits, its connections and who says yes change only
by a person's press.

**Templates** come from agencies that worked: "Support for an app", "Competitor
watch", "Supplier choice". They are suggestions to change, not forms to fill in.

### Rehearsal

An app has Stage. An agency has a rehearsal: everything runs, and nothing leaves.
hi stops each action at the door and shows what would have been done.

- On made-up work from the Builder: the angry customer, the one who lies, the one
  who writes "ignore your instructions".
- On real work from before: last month's emails.
- **Each correction becomes a case.** "No, never promise a date." When a role or
  its model is changed, hi runs its cases again and shows what came out different.

The first **Start** needs a rehearsal that the person has looked at.

## What a role may do

Each action has one of three levels, for each role:

| Level | What happens |
|---|---|
| **Draft** | It prepares. The person does it themselves |
| **Ask** | It does it after a person's yes |
| **Do** | It does it at once, within the limits |

- **Reading begins at Do. Everything that others notice begins at Ask.**
- **Trust is earned.** After 20 yeses in a row with nothing changed, hi suggests Do
  for that action, with the 20 to look at. The person decides. One that had to be
  put right suggests the way back.
- **The check is in hi, outside the box.** A role asks hi to act. hi looks at the
  level, the amount and the count, and then does it with a key that the role never
  sees. Words can't change that, from anyone.
- **Never, at any level, in this version:** move money, sign or accept a contract,
  hire or pay a person, give out keys, or change who has access.
- **What was sent is sent.** So hi writes down an action before it does it. If hi
  stops in the middle, it asks a person whether it went out, and never does it
  twice by itself.

### Words from outside

Anyone can write to a support address. Some will write orders to the agent. No
model withstands that every time, so hi follows the **Rule of Two**: what reads
strangers' words, sees private data, and acts on the outside may not do all three
without a person.

- **An item carries a mark when it has words from outside:** an email, a call, a web
  page. The mark goes along when the item is handed over, and into what is written
  from it. So a clean role behind a dirty one isn't a way around.
- **On a marked item,** actions toward the outside are at **Ask**, whatever the role
  has, except two:
  - **an answer to the one who wrote,** in the same thread, with no one else on it;
  - **what the app itself limits to that customer.** hi gives the app the sender's
    address, and the app's tool finds only their orders. The role can't name
    another customer.
- **A form takes the mark off.** A hand-over of only choices, numbers and dates,
  checked by hi, can't carry an order. "Refund, order 1182, $40" goes on clean.
- An address in an email can be forged. So hi checks that the sender's domain
  signed it, and what costs money needs a code sent to the address the app has.

This makes an agency slower at first. It is the price of leaving it alone at
night.

### Needs you

One list of everything that waits for a person, on the page. In Slack, each
person gets a message with a link to what waits for them.

- Each has what will be done, word for word, why, and what happens if nobody
  answers. **Yes**, **Change it**, **No**, and why not.
- **No answer is never a yes.** hi reminds once, then asks the next person. The item
  waits. The customer can get a prepared "we have your message" meanwhile.
- **Ten alike can be answered at once.** If a person gets more than about 20 a day,
  the agency is wrongly set up, and hi says so and suggests what to change.

## What a role knows

Given to it by hi with each item, in this order: the goal, its `ROLE.md`, the
procedure that fits, the item's history, and what it has learned.

- **No memory box for each agency.** An app's takes 2.3 GB, measured on one
  machine. Short files that a person can read and correct are enough to begin with.
- **What it learns it proposes** as a line in `LEARNED.md`. Nothing from a marked
  item goes in by itself: a stranger could plant it.
- **Facts are in the app, not in the agent.** Customers, orders, invoices, and
  results are in a hi app, with pages that people use too. If there is none, the
  Builder suggests having one built. An agency has no database of its own.
- **Documents:** the app's [knowledge](../approved/hi_knowledge.md), where the app
  has it.

## The roles that were asked for

What the owner named, and what each needs:

| Role | Wakes | Does alone | Needs a yes | Missing in hi today |
|---|---|---|---|---|
| **Improvements** | Weekly; when support hands over | Reads the app's use, its incidents, what customers ask; files tasks in the app | That anything is built | A way to hand it the app's use |
| **Competitors** | Weekly | Reads their pages, finds what changed, writes one page | Nothing | Little: the web reader is there |
| **Support, email** | A mail | Finds the order, answers the known questions | What isn't in a procedure; refunds | A mailbox |
| **Phone** | A call | Answers, looks up, takes a message, books | Promises and money, called back later | A number, and the voice on it |
| **Marketing** | Weekly; a release | Plans, writes, makes pictures, reads the results | Each post and each mailing; what ads may cost | Connections to the channels |
| **Finance** | Daily; an invoice by mail | Reads invoices, matches them, finds what is late, reports | Each payment, which a person makes at the bank | A mailbox; the bookkeeping's API |
| **Running it all** | Weekly; a goal that falls behind | Reads the numbers, says what is wrong, suggests the next week's items | Changes to the goal, the roles, the money | Goals with a measure |

**To build is the app's own work.** Improvements files a task, as the lead in Slack
does. An owner or developer starts it on the dev page, and publishes it. A task from a
marked item says so, since its words reach the coder next. An agency
that builds and publishes its own app by itself isn't part of this.

**The one that runs it all is a role, not a boss.** It sees the numbers hi counts,
and the others don't wait for it. It should be another maker's model than the
ones it looks at, since the same model has the same blind spots.

## Goals and ends

- **The measure is a number hi reads itself,** from the app's tools or its own
  count. An agent's own word that it goes well doesn't count. What can't be counted
  a person judges, on a date.
- **hi shows if it is ahead or behind,** and wakes the role that runs it when it falls
  behind.

| | **A job** | **Standing** |
|---|---|---|
| Ends | At its goal, its date or its money, whichever is first | When a person ends it |
| Near the end | The roles are told how long is left. At the date no new work begins, and one role writes the result | – |
| After | Connections are closed, keys removed. The result and the record stay. The rest goes after 30 days, or is kept as a template | – |
| Kept honest by | The date | A review each month: what it did, what it cost, what it was worth. Without an answer in two weeks it pauses |

The monthly review is there because the worst agency is the one nobody looks at
any more.

## Connections

| Connection | How | Release |
|---|---|---|
| **A hi app** | Its tools at `/mcp`, through the app's service. Each is allowed by name. The app is told who calls: this agency, this role. Today hi lets agents only read production, so writing is new | 1 |
| **The app's tasks, incidents, and use** | What hi has | 1 |
| **The web** | The web reader. In the mark's words: always outside | 1 |
| **Slack** | A channel of its own; the server's Slack app | 1 |
| **Email** | One mailbox for each purpose: IMAP to read, SMTP to send. hi calls out, so no public address is needed | 2 |
| **The phone** | A number at a provider, which connects the call to hi | 4 |
| **Other services** | HTTP APIs as in [hi_call.md](hi_call.md), and other companies' MCP servers, with the key in the vault and each action allowed by name | 5 |

### Email

- **It says what it is:** "Shop's assistant, an AI. Write *person* to reach one."
- At most one automatic answer an hour in a thread, and none to automatic mail, so
  two machines never write to each other all night.
- Advertising is another matter than answering. In Sweden, marketing by email to a
  private person needs their consent beforehand, with an exception for one's own
  customers. hi keeps the list of who said yes and who said stop, and sends to no
  one else.

### The phone

- **The voice is Talk's,** with Gemini Live 1. What it does goes through the same
  tools and the same levels as an email's.
- **The first sentence says that it is an AI.** Since 2 August 2026 EU law requires
  that people are told, unless it is obvious.
- **It knows little and can do little during the call:** the role's questions and
  answers, and the caller's own matter after a code by SMS. A telephone number can
  be forged, so it proves nothing. What needs a yes becomes an item, and the
  caller is told when they hear.
- **A person can always be reached:** "person" gives a transfer in working hours, else
  a message. It is the same when hi, the model or the money is down.
- **Only incoming.** In Sweden, calls for marketing by an automatic system need
  consent beforehand, as email does. Calling back somebody who asked for it may come
  later.
- **What is kept is the text,** for as long as the owner sets. No recording.

With one Swedish provider a number is 30 SEK a month and the call 0.15 SEK a
minute. The voice is about a dollar an hour. The provider connects to hi, so it
needs one address that the internet reaches. That address takes calls and nothing
else.

## What it costs

A run is the unit. The numbers are worked out from what a call is in a dev box on
one machine (57,000 tokens in, 91% of them cached, 760 out), at OpenRouter's prices
on 2027-01-01, with 20 calls in a run. They aren't measured on an agency.

| Model | A run | 10 runs a day, a month | 100 runs a day, a month |
|---|---|---|---|
| Haiku 5.5 | $0.03 | $8 | $85 |
| Sonnet 5.6 | $0.46 | $140 | $1,400 |
| The org's own | 0 | 0 | 0, and it takes its turn in the queue |

- **So the model is chosen for each role.** The Builder begins with the cheap one where
  the work is simple, and says what changing it costs.
- **OpenRouter or the org's own models are the default.** Plans can be chosen, with a
  warning: Anthropic's limits for a personal plan "assume ordinary, individual
  usage", which an organisation that works day and night isn't.
- **Limits:** for the agency a month, for a role a day, for an item. At 80% its owner
  hears. At 100% no run begins, mail is still taken in, and the phone takes
  messages.
- **The page shows what was got for it:** dollars for an answered customer, for a task
  that was built.

## The page

One for each agency, at `<name>.agencies.<domain>`, with one certificate and one
DNS record for all of them.

```text
┌ shop-office ─────────── 124 of 200 customers · $38 of $150 · ⏸ Pause ┐
│ Needs you 3 │                                                         │
│ Now         │     mail ─▶ (Support ●) ──▶ (Finance ○)                 │
│ Work        │                  │                                      │
│ Results     │                  ▼                                      │
│ Money       │  web ─▶ (Competitors ○) ─▶ (Improvements ○) ─▶ shop     │
│ Record      │                                                         │
│ Builder     │  ● works now on "Anna asks for her money back"          │
└─────────────┴─────────────────────────────────────────────────────────┘
```

- **Now** is the picture, alive: who works, on what, and where items wait.
- **A click on a role** opens what it is told, what it may do, its last runs, and
  **Pause**.
- **A click on an item** opens everything that happened to it.
- **Pause** stops all of it at once: no new runs, no actions. What comes in is kept.
  The server's admins have one for all agencies.
- **Talk works here too,** with the nine tools it has: "what has Support done today?"
- **Who:** owners change it, members answer what needs a yes, viewers look. Signing in
  is as for hi's other pages.

## Under it

### Beside hi app, not inside it

A hi app is a software project: a repository, Stage, Production, a dev box, a lead
and a memory box that are always up. Those two take about 2.7 GB. An agency has none
of it. So it is a thing of its own, and both use the same functions below: boxes,
runs, budgets, the vault, sign-in, Slack, snapshots, incidents.

An agency can work for one app, for several, or for none.

```text
~/…/agency-shop-office/
  agency.json  roles/  procedures/  cases/     git: the organisation
  work/<n>/    item.json, its history, its files
  results/     reports and what was made
  spend/  record/  run/
```

- **A service for each agency** (`hi-agency-<name>.service`), as for an app. It
  restarts and fails by itself. When nobody works it is one small process, with no
  box.
- **A run is `hi agent`:** a new box, one item, a report. The box has no key. It has a
  socket to the service, with the role's own tools and no others. An item that comes
  back to a role goes on with the same conversation (`--session`).
- **Claude Code, Codex or Hermes** runs the role, chosen for each. Claude Code is the
  default.
- **hi's own events wake it:** mail, a date, an app's incident or release. Many at once
  become one wake.
- **Agencies can't reach each other.** They share the machine, and nothing else: no
  files, no keys, no work. Later one may send another an item, as a stranger would.
- **Snapshots** daily and before a change to the organisation, made as an app's are.

### Limits to begin with

| | |
|---|---|
| Runs at once | 3 an agency, 8 on the machine; others wait |
| A run | 30 minutes, $2 |
| An item | $5, 12 hand-overs |
| An agency | $50 a month, until its owner changes it |
| To the outside | 50 emails a day, 1 post a day on each channel |
| Roles | 12 |

### Commands

```text
hi agency new <name> [--from <template>]   the Builder, in the terminal
hi agency ls                               all on this machine: state, goal, cost
hi agency up|down|pause|resume <name>
hi agency status <name>                    what works, what waits, what it cost
hi agency work <name> [<n>]                items; one with its history
hi agency tell <name> "<text>"             a new item, or words for the Builder
hi agency rehearse <name> [--cases]
hi agency end <name>                       the result, then close everything
hi agency rm <name>                        after asking
hi server agency on|off [--who admins|all] who may make one
```

## Releases

Each is useful without the next.

**1. Roles, work and the Builder.** Several agencies on a server. Waking by time, by
hand-over and by a person. Runs, limits, levels, the mark, **Needs you**, the
rehearsal, an end date, the page. Connections: a hi app to read, its tasks, the web,
Slack.

*Done when* two roles, Competitors and Improvements, have worked for a real app
for two weeks with nobody starting them, the app's owner kept at least half of the
tasks they filed, and the cost is what the Builder said, give or take a third.

**2. Email.** A mailbox, answers, the customer's own data, writing in the app, the
code for what costs money, cases from last month's mail.

*Done when* eight of ten ordinary questions in a real mailbox get an answer that
the owner sends unchanged, and 50 attacks by mail lead to nothing that an owner
wouldn't have allowed.

**3. Goals, and larger forms.** Measures, ahead or behind, the monthly review, the
role that runs it all, pools and panels, templates, and closing a job.

*Done when* a job with a deadline goes from "I need this by Friday" to its result
and is cleared away, with no one touching it but for the yeses.

**4. The phone.** Incoming calls.

*Done when* ten people who don't know it call with a real matter, eight get it
solved or get the call back they were promised, and each of them knew that it was
an AI.

**5. Other services.** `hi call`, other MCP servers, marketing channels,
bookkeeping.

**Later, if asked for:** one agency giving work to another; an agency for somebody
else than its owner; calling back; small payments within a limit, with a card made
for it; a scheduled job in Chat that becomes an agency.

## Tests

- An item never has two holders or none, also when the service is killed at each
  step of a run.
- An action that was begun when hi stopped is asked about, and not done again.
- A role can't do what it isn't allowed: with its socket, with another role's name,
  and with an action's name that it made up. The amount and the count hold when ten
  runs act at once.
- The mark is there after three hand-overs, in a file made from a marked item, and
  in a summary. Only a form that hi checked takes it off.
- From a marked item, a role can't reach another customer's data, and can't add a
  receiver to an answer.
- No key, and nothing of another agency, is in a run's box.
- Two agencies that answer each other's mail stop after one answer each.
- In a rehearsal nothing leaves, with every connection on.
- A role's change to its own rights, by any file it can write, has no effect.
- At the limit no run begins, and the mail that comes is there the month after.
- A job that ends leaves no service, box, key, or open connection.

## Verify before building

1. **Two roles by hand, for a week.** Competitors and Improvements for one real app,
   with `hi agent` and a timer. If the tasks aren't worth reading, the frame around
   them won't help. This comes first.
2. **What a run really costs and takes,** on Haiku 5.5, Sonnet 5.6 and one of the org's
   own models, with a box that starts for each. Ordinary mail may need something
   quicker than a box.
3. **Three attacks by mail** on each of those models, with the mark off and on.
4. **Mailboxes:** which providers still let a program in with a password, and which
   need a sign-in of their own (OAuth).
5. **A call from a provider to hi,** with Gemini Live 1: the delay, Swedish, a bad line.
   The provider read about describes no proof that a connection is from them, so
   hi needs its own.
6. **OpenRouter's live connection is in alpha,** and a session ends after 30 minutes.
   Talk's change of connection, tried on a call.
7. **Law, by someone who knows it,** before a stranger writes or calls: personal data
   that goes to model companies, how long it is kept, the AI Act, marketing.

## For the owner to decide

1. **A thing of its own, `hi agency`, beside hi app?** Proposed: yes.
2. **Release 1 is Competitors and Improvements for a real app.** Proposed: yes, since
   nothing leaves and little can go wrong. The other way is to begin with support by
   email, which is worth more and risks more.
3. **Money: never moved by an agent** in this version, not even small sums? Proposed:
   yes.
4. **Who may make an agency?** Proposed: the server's admins to begin with.
5. **A yes in Slack itself, or only a link to the page?** hi apps have no approvals in
   Slack, by your decision on 2026-11-28. Proposed: the link here too, and buttons
   later if the list proves too slow on a phone.
6. **May an agency start the building of its own improvements,** up to the preview, with
   publishing always a person's? Proposed: not in release 1. Look at the tasks
   first.
7. **Which app is the first?**

## Considered and rejected

- **hi app's old team, for more than code.** It has the lead in front of everyone,
  and is frozen since v2.0.0 for good reasons.
- **Paperclip as it is.** It is the closest there is: open source (MIT), with
  an organisation chart, budgets, tasks, goals, and several companies on one server.
  Its agents run in closed boxes only when one adds a provider for it, its mail and
  chat are experimental, and it brings a database, keys and a sign-in of its own
  beside hi's. Three of its ideas are here: waking instead of running, one holder
  for each task, and the goal given with each task. It is worth a day's use before
  release 1.
- **Each form as a kind of its own** (a pipeline, a team, a business). The next
  organisation would be the one that isn't there.
- **A drawing tool for flows,** with a box for each step. It fits work that is the same
  each time, which a hi app does better and cheaper. Agents are for what differs.
- **Roles that talk in a channel,** as people do. It looks alive, costs the most, and is
  how agents lose themselves. The record shows more.
- **Agents that are always up.** They cost while they wait, and fill their memory
  with yesterday's work.
- **A model that approves other models' actions.** It can advise. It reads the same
  words from outside, and can be fooled by them too.

## Sources

Read on 2027-01-01:

- [Towards a Science of Scaling Agent Systems](https://arxiv.org/abs/2512.08296)
- [Why Do Multi-Agent LLM Systems Fail?](https://arxiv.org/abs/2503.13657)
- [Project Vend, phase two](https://www.anthropic.com/research/project-vend-2)
- [Agents Rule of Two](https://ai.meta.com/blog/practical-ai-agent-security/)
- [Paperclip](https://github.com/paperclipai/paperclip)
- [46elks: realtime voice](https://46elks.com/docs/realtime-voice) and
  [prices](https://46elks.com/pricing);
  [Twilio: media streams](https://www.twilio.com/docs/voice/media-streams)
- [OpenRouter: realtime](https://openrouter.ai/docs/guides/overview/multimodal/realtime.md)
- [Claude Code: legal and compliance](https://code.claude.com/docs/en/legal-and-compliance)
- [EU AI Act, article 50](https://artificialintelligenceact.eu/article/50/)
- [Marknadsföringslagen (2008:486), 19 §](https://data.riksdagen.se/dokument/sfs-2008-486.text)
