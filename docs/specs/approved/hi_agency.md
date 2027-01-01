# `hi agency`: an organisation of agents that does work, day and night

Status: Approved (2027-01-01). Release 1 is built (v2.6.526), and is tried on
something real next. The owner's decisions are in [Decided](#decided).

Dependencies: [hi_agent.md](hi_agent.md) (one task for one agent
in a box, with a report), [hi_box.md](hi_box.md),
[hi_app_agents.md](hi_app_agents.md) (an app's tools at `/mcp`),
[hi_app_jobs.md](hi_app_jobs.md) (incidents),
[hi_model_spend.md](hi_model_spend.md) (counting and budgets),
[hi_server_vault.md](hi_server_vault.md) (keys),
[hi_live.md](hi_live.md) (voice, and one set of tools for a page),
[hi_web_reader.md](hi_web_reader.md),
[hi_model_endpoints.md](hi_model_endpoints.md) (the org's own
models), and the draft
[hi_call.md](../ideas/hi_call.md) (other companies' APIs, with the key on the server).

## Goal

Work that goes on needs an organisation. An app that is built needs somebody who
answers its customers, tells people about it, watches the competitors, sends the
invoices. Other work has no app at all: somebody keeps a company's books, follows a
market, or looks things up for others. hi can't make such an organisation yet.

`hi agency` makes one. A person says what should be achieved. hi proposes who is
needed, what each of them does, and how work goes between them. The person
changes it, tries it on made-up work, and starts it.

- **For anything.** An agency can own or look after an app, and that may be its main
  product. It doesn't need one. It can use other companies' programs, trade, or give
  one service, such as an accountant that signs in to the email and the bookkeeping
  and works there as a person does.
- **Any structure.** A business is one. A line of four steps is another. So is a
  single agent that wakes each morning. hi has the parts, and no fixed form.
- **With an end, or without.** "Choose a supplier by 15 February" ends and is
  cleared away. "Run the shop" goes on.
- **Many on one server,** each apart from the others, as hi apps are.
- **People stay in charge of what matters:** money, promises, and what the world
  sees. hi enforces that, not the instructions to a model.

- **On the org's own models or OpenRouter's,** chosen for each role. And a role can
  give coding and other large subtasks to Claude Code, Codex or agy. Both are the
  owner's requirements (2027-01-01).

Not a goal: a company with no people in it. Somebody owns each agency, and
answers for what it does.

## Decided

By the owner, on 2027-01-01:

1. **An agency is a thing of its own, beside hi app.** It doesn't own a repository.
2. **Competitors and Improvements come first.** An app is only one thing that an agency
   may look after, never something it must have.
3. **An agency may handle small sums, after a written approval.**
4. **People set how approvals work, in the interface.** For each payment, up to an
   amount a month, or another way: it isn't fixed in code. See
   [Approval rules](#approval-rules-set-by-people).
5. **A yes is given on the agency's page.** Slack only links there.
6. **Roles run on the org's own endpoints as well as OpenRouter.**
7. **Hermes with Hindsight runs every role,** and gives large pieces to coders through
   `hi agent`.
8. **A role solves its work in its own way,** as long as it knows its tools. It may
   write code of its own.
9. **Only the server's admins make agencies.**
10. **An agency may build its own improvements, in a later release:** the
    [seventh](#releases).
11. **A role may have a virtual computer,** and use email, bookkeeping and web apps on
    it like a person. See [A computer of its own](#a-computer-of-its-own).
12. **This spec is approved, and release 1 is to be built.**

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
              an app · email · phone · the web · a computer · other services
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
   ([hi_app_dev.md](hi_app_dev.md)). So work goes straight to the
   role that does it, and hi passes it on. A role that leads others is possible,
   and never the default.
2. **Plain code watches; a model is woken when there is something to do**
   ([hi_app_jobs.md](hi_app_jobs.md)). A role that is woken every 5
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
| **Yes** | What needs a person, and which person | A refund over $20: the owner |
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
      "model": "farm/qwen4-35b-a3b", "if_down": "wait",
      "wake": [{ "on": "mail", "box": "support" }],
      "hands_to": ["finance", "improvements"],
      "may": {
        "shop.find_order": "do",
        "mail.reply": "ask",
        "shop.refund": { "rule": "refunds" }
      }
    },
    "competitors": {
      "does": "Finds what changed at five competitors",
      "model": "anthropic/claude-sonnet-5.6",
      "wake": [{ "every": "week", "day": 1, "at": "07:00" }],
      "hands_to": ["improvements"],
      "coders": ["codex"],
      "may": { "web.read": "do" }
    }
  },
  "rules": {
    "refunds": { "free": { "each": 20, "month": 200 }, "else": "written", "who": ["anna", "erik"],
                 "set_by": "anna", "at": "2027-02-01" }
  },
  "limits": { "month_usd": 150, "item_usd": 5 }
}
```

Each role also has `ROLE.md` (what it does, how, and when it is done) and
`procedures/` (checklists such as "a refund").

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

**Free inside its box, checked at the door.** How a role solves its work is its own
matter. What leaves the box goes through hi.

### Inside: its own way

- **It is told what it has:** its actions and the rule for each, the sites it reaches,
  the coders, its memory, its workspace, what is left of its money. In each run, from
  hi, so the list is never old.
- **It may write and run code,** install packages, make tables and pictures, split up the
  work, or have a coder do it. Nobody is asked. Marketing may make itself a program
  that counts which posts worked.
- **A workspace of its own stays between runs,** with its programs and notes. It is in
  git, so people can see what it made and go back.
- **Its own programs can run when it wakes,** or on a schedule in a box like its own. A
  program that only counts costs no model call.
- **When others depend on it, or people need a page for it,** the role suggests a hi app.
  The agency then owns that app in the sense that it looks after it. The app's
  repository, Stage and Production are the app's own.
- **The edges of the box:** the sites that are allowed for the role, the packages'
  sites, its time and its money. It may ask for a new site, as an app's dev box does.
  Without this edge, its own code could post or send past every rule below.

### At the door: actions

Each action starts at one of three levels, which are ready-made rules:

| Level | What happens |
|---|---|
| **Draft** | It prepares. The person does it themselves |
| **Ask** | It does it after a person's yes |
| **Do** | It does it at once, within the limits |

- **Reading begins at Do. Everything that others notice begins at Ask.**
- **Trust is earned.** After 20 yeses in a row with nothing changed, hi suggests a freer
  rule for that action, with the 20 to look at. The person decides. One that had to
  be put right suggests the way back.
- **The check is in hi, outside the box.** A role asks hi to act. hi looks at the
  rule, the amount and the count, and then does it with a key that the role never
  sees. Words can't change that, from anyone.
- **There is no action in this version** to sign or accept a contract, hire a person,
  give out keys, or change who has access.
- **What was sent is sent.** So hi writes down an action before it does it. If hi
  stops in the middle, it asks a person whether it went out, and never does it
  twice by itself.

### Approval rules, set by people

The page has **Approvals**: what needs a yes, from whom, and how. The owners set it, for
the whole agency, for a role or for one action. hi has the parts of a rule. Which
rules there are is up to them.

| Part | Choices |
|---|---|
| **What** | One action, or a kind: money, email, posts, writing in an app |
| **Ask** | Each time · the first time for each receiver · only above an amount or a number · never |
| **Up to** | An amount or a number, each time, a day, a week, a month; to anyone, or to those named |
| **Who** | One person, any of several, or two together |
| **How** | In writing, or with a press |
| **Until** | A date, or until it is changed |

It reads as a sentence, and is set as one:

- "**Ask** Anna, **in writing**, for **each** payment."
- "**Don't ask** for payments to **Example Hosting** up to **$50 a month**, until **30
  June**."
- "**Don't ask** for refunds up to **$20 each** and **$200 a month**. Above that, ask Anna
  **or** Erik."
- "**Ask** for the **first** email to each new customer, then not again."

How they work:

- **A rule that lets money go without asking is itself a written approval.** The person
  who sets it writes the amount, and it is kept as one.
- **To begin with** every payment asks, in writing. hi doesn't say what a small sum is.
  The owners write it. An admin can set a highest amount for all agencies on the
  server.
- **hi shows what a rule means** before it is saved: "With this, 14 of last month's 17
  payments would have gone without asking, $212 in all."
- **When two rules fit, the more careful one counts,** unless a person has put the other
  first.
- **The page shows each rule's use:** $31 of $50 this month. **Stop** ends a rule at
  once.
- A rule's own change is in the record: who, when, and what it was before.

What can't be set, since a rule would mean nothing without it:

- **Only a person sets a rule.** A role can suggest one. Nothing it writes, in any file,
  is one.
- **A rule covers what it says.** A receiver is a name and an account. The same company
  with a new account number is a new receiver, and asks. That is the usual fraud with
  invoices.
- **Every payment is kept:** the rule or the yes it went by, and the receipt.

And one more lock, outside hi, is advised: a card made for the agency, or an account
with only the month's money on it. Then a fault in hi can't cost more than that.

### Words from outside

Anyone can write to a support address. Some will write orders to the agent. No
model withstands that every time, so hi follows the **Rule of Two**: what reads
strangers' words, sees private data, and acts on the outside may not do all three
without a person.

- **An item carries a mark when it has words from outside:** an email, a call, a web
  page. The mark goes along when the item is handed over, and into what is written
  from it. So a clean role behind a dirty one isn't a way around.
- **On a marked item,** actions toward the outside ask, whatever level the role has,
  except three:
  - **an answer to the one who wrote,** in the same thread, with no one else on it;
  - **what the app itself limits to that customer.** hi gives the app the sender's
    address, and the app's tool finds only their orders. The role can't name
    another customer;
  - **what a person set a rule for with a receiver in it.** An invoice by email from
    Example Hosting is paid by the rule above, to the account the rule has.
- **This too is a rule the owners can change,** for an action at a time. Marketing reads
  the web all day, so its posts would always ask. The page says what the risk is.
- **The workspace has two sides,** as the memory has. What was made from a marked item is
  on the outside one, and a run that uses it is marked.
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
- **Ten alike can be answered at once,** or made a rule from there. If a person gets more
  than about 20 a day, the rules are too careful, and hi suggests which to change.

## Who runs a role: Hermes, and coders for the large pieces

```text
 hi wakes the role
   └─▶ the role's box: Hermes ── its model: the org's own, or OpenRouter's
          │     └─ its memory: Hindsight
          ├─ acts ────────────▶ hi checks, then does it
          └─ "hi agent codex" ▶ hi starts a box beside it: Claude Code, Codex or agy
                                 └─▶ its report and files come back
```

**Hermes runs every role.** One program for all roles means one way to give tools,
memory and conversations. hi has Hermes already. It works with any model that
answers chat completions, and that is what the org's endpoints speak. Claude Code
isn't supported with other companies' models.

**It starts for an item and ends with it.** One Hermes that is always up, with the
roles as its subagents, would be simpler to begin with. But then every role has the
same rights, the same long conversation, and the same words from outside in it. The
role's memory, its conversation about the item, and its files last between runs. The
process doesn't.

### The model

- **Each role has its model:** one on an endpoint of the org's, as
  `farm/qwen4-35b-a3b`, or one of OpenRouter's. hi has endpoints, with a key in the
  vault, a queue and counting. Today only the apps' own calls and the page reader
  reach them, and Hermes' calls go to OpenRouter. Joining the two is new.
- **When the endpoint is down, the choice was made beforehand:** **Wait**, which is the
  default, or **Use <model> on OpenRouter**. It is the same choice as for a job in
  Chat.
- **"Only our own models"** is a switch for a whole agency. hi then refuses every call
  to another company: from the roles, the memory and the coders. Before it is turned
  on, hi shows what stops working, such as the phone.
- **A role waits its turn** at an endpoint: after people who wait for an answer, and
  after the page reader.

### Coders, through `hi agent`

A role asks for a piece of work as on the command line: a brief, files, which
agent. hi starts it in a box of its own, beside the role's, and gives back the report
and the files.

- **It isn't only for code.** A script that works out the month, a page, a comparison of
  30 documents: whatever is large, and has a result that can be looked at.
- **Why not have Hermes call `claude` or `codex` itself?** It can, and has
  instructions for it. But then the coder, with its permissions skipped, sits in the
  role's box, beside the socket that sends mail and reads customers. In a box of its
  own it has the brief and the files it was given, and can act on nothing.
- **It counts in the item:** its money, its time, its limits. A coder doesn't start
  others.
- **The mark for words from outside goes along,** into the brief and back with the
  result.
- **Which coders, and who pays,** is set for the agency, with hi app's own fields:
  OpenRouter, a plan, or the org's own models with Codex, when that is built
  ([hi_chat_apps.md](hi_chat_apps.md), release 5).
- **Hermes' own subagents** stay, for splitting up reading. They have the role's box,
  model and limits.
- **Changing an app isn't this.** That is a task in the app, done on its dev page.

An agent in a box that starts another through hi is planned in
[hi_agent.md](hi_agent.md) and not built. Once it is built for this,
every agent in hi can have it.

## What a role knows

Given to it by hi with each item, in this order: the goal, its `ROLE.md`, the
procedure that fits, the item's history, and what it remembers. That is of three
kinds, each in its own place:

| | Kept in | Changes |
|---|---|---|
| **Rules:** how we do it | `ROLE.md`, `procedures/`, in git | When a person accepts it |
| **Experience:** what was tried, what somebody prefers, what happened | Hindsight | By itself, with each run |
| **Facts:** customers, orders, results | An app, or the program they are in already | With that program's own tools |

- **Hindsight is the memory of every role,** with Hermes' own plugin, as for an app's
  lead. It recalls what matters before each turn, and keeps what was learned.
- **One memory box for all agencies on the server.** An app has one of its own, which
  takes 2.3 GB, measured on one machine. Nearly all of it is the program with the
  models it searches with, the same for everyone. So agencies share the box, and not
  what is in it: a run reaches it only through hi, and that opens the agency's own
  banks. The box has no network. Its model calls go through hi too.
- **A run doesn't wait for it.** When the memory is down, or its model isn't one that the
  agency may ask, the role works without, and the run's record says so.
- **Two banks for each agency: ours, and from outside.** What is learned from a marked
  item goes in the second. A run on a clean item reads only the first. Else a
  stranger could plant something today that is believed next month.
- **The roles of an agency share them,** and each memory says which role it is from. A
  role can be kept apart: what Finance knows is not for Support.
- **Forgetting works.** Each memory knows its item. When an item is deleted, so is what
  was learned from it.
- **Hermes also writes instructions for itself.** Those are rules, so they become a
  proposal in **Needs you**, and not a change.
- **Facts are in a program, not in the agent.** Customers, orders, invoices, and
  results are in a hi app, or in the bookkeeping or shop that the organisation
  has, with pages that people use too. If there is none, the Builder suggests having
  an app built. An agency has no database of its own. Its tables and notes are files
  in its workspaces.
- **Documents:** the app's [knowledge](hi_knowledge.md), where the app
  has it.

## The roles that were asked for

What the owner named, and what each needs. They are examples: a role is what its
instructions say, and hi has no list of them.

| Role | Wakes | Does alone | Needs a yes | Missing in hi today |
|---|---|---|---|---|
| **Improvements** | Weekly; when support hands over | Reads the app's use, its incidents, what customers ask; files tasks in the app | That anything is built | A way to hand it the app's use |
| **Competitors** | Weekly | Reads their pages, finds what changed, writes one page | Nothing | Little: the web reader is there |
| **Support, email** | A mail | Finds the order, answers the known questions | What isn't in a procedure. Refunds, by the rules | A mailbox |
| **Phone** | A call | Answers, looks up, takes a message, books | Promises and money, called back later | A number, and the voice on it |
| **Marketing** | Weekly; a release | Plans, writes, makes pictures, reads the results | Each post and each mailing, to begin with. Money for ads, by the rules | Connections to the channels |
| **Accountant** | Daily; an invoice | Signs in to the bookkeeping on its computer, books, matches, asks about what is missing | What is sent in or paid, by the rules | A computer |
| **Trading** | When the market opens; a price | Follows, works out, keeps a book of what it would do | Each order, until a rule says otherwise | A broker's API or a computer |
| **Finance** | Daily; an invoice by mail | Reads invoices, matches them, finds what is late, reports | Payments, by the rules. What they don't allow a person makes at the bank | A mailbox; the bookkeeping's API; a way to pay |
| **Running it all** | Weekly; a goal that falls behind | Reads the numbers, says what is wrong, suggests the next week's items | Changes to the goal, the roles, the money | Goals with a measure |

**To build is the app's own work.** Improvements files a task, as the lead in Slack
does. An owner or developer starts it on the dev page, and publishes it. A task from a
marked item says so, since its words reach the coder next. Later an agency may build up
to the preview by itself (release 7).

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
| **A computer** | A browser, later a whole desktop, in a box of its own: [below](#a-computer-of-its-own) | 3 |
| **The phone** | A number at a provider, which connects the call to hi | 5 |
| **Other services** | HTTP APIs as in [hi_call.md](../ideas/hi_call.md), and other companies' MCP servers, with the key in the vault and each action allowed by name | 6 |

### Email

- **It says what it is:** "Shop's assistant, an AI. Write *person* to reach one."
- At most one automatic answer an hour in a thread, and none to automatic mail, so
  two machines never write to each other all night.
- Advertising is another matter than answering. In Sweden, marketing by email to a
  private person needs their consent beforehand, with an exception for one's own
  customers. hi keeps the list of who said yes and who said stop, and sends to no
  one else.

### A computer of its own

Much work is in programs that have no API, or whose API nobody will set up. An
accountant opens the mail, the bookkeeping and the bank's page, and works there. A
role can do the same.

- **A box with a browser, for one role,** that stays between runs, with its sign-ins.
  The role's own box isn't in it: it asks hi to look, press and write there, as it
  asks for any action. So the door stays where it is.
- **A person signs in, once.** They open the computer on the agency's page, take over,
  sign in, and hand back. Or hi fills in a password from the vault. The role sees
  neither. Each account is best the agency's own, with no more rights than it needs.
- **Only the sites that the owners allowed,** and for each one what it may do:

  | | |
  |---|---|
  | **Look** | Open, read, search. hi stops what would change something |
  | **Ask** | Fill in everything. Before it is sent, hi stops and shows a person the picture and what is in the form |
  | **Do** | Send too, within the limits |

- **hi holds the browser, so it sees what goes out.** A page that only reads asks with
  GET, and one that changes something mostly doesn't. hi stops the second kind. Some
  web apps read in the same way as they write, so each site is learned once, with a
  person.
- **What costs money is a payment,** whatever page it is on. A site that can pay, or
  trade, has the rules for payments, and a person presses the last button until a rule
  says otherwise.
- **What it reads there is from outside,** as on the web. So the mark and its rules
  hold.
- **Every step is kept,** with a picture, and a person can watch and take over at any
  time.
- **A whole desktop comes after the browser:** the one in
  [hi_box_desktop.md](../ideas/hi_box_desktop.md), for programs that aren't web pages.
  There hi sees a picture and not a request, so each step that can't be taken back is
  for a person to allow.
- **hilive could be the hands on a real computer.** It is a program of its own that sees
  and uses the computer it runs on. A role could work through it where a program runs
  on one machine only. That waits until hilive has hands that are proven.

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

- **This needs the cache.** Without it a run costs four to five times as much. In one
  machine's records, Hermes' calls were cached with some models and not with others.
  So it is tried before building, and the page shows the share for each role.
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

One for all of them, at `agencies.<domain>`, and each agency is at `/<name>`. So there
is one sign-in, and one list of what needs you, for a person who is in several. An
agency's pages show no HTML that a role made.

```text
┌ shop-office ─────────── 124 of 200 customers · $38 of $150 · ⏸ Pause ┐
│ Needs you 3 │                                                         │
│ Now         │     mail ─▶ (Support ●) ──▶ (Finance ○)                 │
│ Work        │                  │                                      │
│ Results     │                  ▼                                      │
│ Money       │  web ─▶ (Competitors ○) ─▶ (Improvements ○) ─▶ shop     │
│ Approvals   │                                                         │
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
- **Talk works here too, later,** with the nine tools it has: "what has Support done today?"
- **Who:** owners change it, members answer what needs a yes, viewers look. Signing in
  is as for hi's other pages.

## Under it

### Beside hi app, not inside it

A hi app is a software project: a repository, Stage, Production, a dev box, a lead
and a memory box that are always up. Those two take about 2.7 GB. An agency has none
of it, only a part in the memory box that all agencies share. So it is a thing of its
own, and both use the same functions below: boxes, runs, budgets, the vault, sign-in,
Slack, snapshots, incidents.

An agency can look after one app, or several. Or it has none, and its product is a
service, a report, or the books in order.

```text
~/…/agency-shop-office/
  agency.json  roles/  procedures/  cases/     git: the organisation
  workspaces/  what each role made for itself, in git
  work/<n>/    item.json, its history, its files
  results/     reports and what was made
  spend/  record/  run/
```

- **One service for all agencies** (`hi-agencies.service`, `hi server __agencies`). It is
  the only one that writes their files, so no two can take the same item. The limits
  for the machine, the memory and the page are in one place. When it is replaced, the
  boxes go on, and the next one picks them up. When nobody works it is one small
  process, with no box but the memory's.
- **A run is `hi agent hermes`:** a new box, one item, a report. The box has no key. It has a
  socket to the service, with the role's own tools and no others. An item that comes
  back to a role goes on with the same conversation (`--session`).
- **hi's own events wake it:** mail, a date, an app's incident or release. Many at once
  become one wake.
- **Agencies can't reach each other.** They share the machine and the memory's
  program, and nothing else: no files, no keys, no memories, no work. Later one may send another an item, as a stranger would.
- **Snapshots** daily and before a change to the organisation, made as an app's are.

### Limits to begin with

| | |
|---|---|
| Runs at once | 3 an agency, 8 on the machine; others wait |
| A run | 30 minutes, $2 |
| An item | $5 with its coders, 12 hand-overs |
| Coders at once | 2 an agency; each 30 minutes |
| An agency | $50 a month, until its owner changes it |
| To the outside | 50 emails a day, 1 post a day on each channel |
| Roles | 12 |

### Commands

```text
hi agency                                  all on this machine: state, goal, what waits
hi agency open [<name>]                    a link that signs you in on the page, once
hi agency new <name> ["<what it is for>"]  a draft; the Builder answers on the page
hi agency show <name>                      its roles and its work
hi agency tell <name> "<text>"             an item for a role
hi agency try <name> "<text>"              the same, as a rehearsal
hi agency pause|resume|end|rm <name>
hi server agency on|off|limit|most|builder|key|search    admins only
```

A yes, the rules, and "I looked at the rehearsal" are on the page only. What can run a
command on the machine isn't always a person.

## Releases

Each is useful without the next.

**1. Roles, work and the Builder.** Several agencies on a server. Waking by time, by
hand-over and by a person. Hermes on an endpoint or OpenRouter, the shared memory,
coders in boxes beside it, a workspace for each role. Runs, limits, **Approvals**, the
mark, **Needs you**, the rehearsal, an end date, the page. Connections: a hi app to read, its tasks, the web,
Slack.

Left for later, and where:

- Writing in an app, other than its tasks: with release 2.
- Templates: there are three texts to begin with. Real ones come with release 4.
- A closing report when an agency's last day comes: release 4. Until then hi drops what is open.
- hi paying by itself: release 6. Until then a role asks a person to pay, and a rule
  that would let money go is refused.
- Talk on the page, a role's own program on a schedule, files that a person uploads, and
  asking the next person when one doesn't answer: when somebody misses them.

*Done when* two roles, Competitors and Improvements, have worked on something real
for two weeks with nobody starting them, its owner kept at least half of what they
proposed, and the cost is what the Builder said, give or take a third. And when a
second agency with no app has given one finished result.

**2. Email.** A mailbox, answers, the customer's own data, writing in the app, the
code for what costs money, cases from last month's mail.

*Done when* eight of ten ordinary questions in a real mailbox get an answer that
the owner sends unchanged, and 50 attacks by mail lead to nothing that an owner
wouldn't have allowed.

**3. A computer of its own.** The browser in a box, a person's sign-in and take-over, the
sites with Look, Ask and Do, the record with pictures. Then the whole desktop.

*Done when* an accountant role has booked a month of real receipts in a web-based
bookkeeping program that it was signed in to, a person found nothing that had to be
redone, and nothing was sent that nobody allowed.

**4. Goals, and larger forms.** Measures, ahead or behind, the monthly review, the
role that runs it all, pools and panels, templates, and closing a job.

*Done when* a job with a deadline goes from "I need this by Friday" to its result
and is cleared away, with no one touching it but for the yeses.

**5. The phone.** Incoming calls.

*Done when* ten people who don't know it call with a real matter, eight get it
solved or get the call back they were promised, and each of them knew that it was
an AI.

**6. Other services, and small payments.** `hi call`, other MCP servers, marketing
channels, bookkeeping, a broker, a card or an account for the agency. An order to buy or
sell follows the same rules as a payment, with one more part: the most that may be
lost before it stops and asks. Refunds through an app's
own tool come with release 2, by the same rules.

*Done when* a real invoice goes from the mailbox to paid and into the books, once with a
written approval and once by a monthly rule that the owner set on the page; and when
the same invoice with another account number asks.

**7. It builds its own improvements.** An agency may start work on a task in its app: a
workspace on the app's dev page, a coder, the checks, up to the preview. The owners
set it with a rule like the others: which kinds of tasks, how many a week, what they
may cost. **Publishing stays a person's press.** A task with words from outside asks
first.

*Done when* five improvements that an agency chose and built itself were published by
the app's owner, and none had to be taken back.

**Later, if asked for:** one agency giving work to another; an agency for somebody
else than its owner; calling back; a scheduled job in Chat that becomes an agency.

## Tests

- An item never has two holders or none, also when the service is killed at each
  step of a run.
- An action that was begun when hi stopped is asked about, and not done again.
- A role can't do what it isn't allowed: with its socket, with another role's name,
  and with an action's name that it made up. The amount and the count hold when ten
  runs act at once.
- The mark is there after three hand-overs, in a file made from a marked item, and
  in a summary. Only a form that hi checked takes it off.
- No money moves without an approval or a rule that covers that receiver and that amount:
  not with an approval used before, two runs at once, or an account changed in
  between. A month's amount holds when ten runs pay at once, and over a restart.
- Each choice in a rule does what the page says it does, and two rules together are as
  careful as the more careful one.
- A program that a role wrote reaches no site that isn't allowed, and no action except
  through hi.
- From a marked item, a role can't reach another customer's data, and can't add a
  receiver to an answer.
- No key, and nothing of another agency, is in a run's box. A run can't read or write
  another agency's memory, also with the right name of its bank.
- A coder's box has no way to act, to the role's tools, or to the memory.
- With "only our own models" on, no call leaves the org: from a role, its memory or its
  coder, also when the endpoint is down.
- What was learned from a stranger is never recalled in a run on a clean item.
- Two agencies that answer each other's mail stop after one answer each.
- In a rehearsal nothing leaves, with every connection on.
- A role's change to its own rights, by any file it can write, has no effect.
- At the limit no run begins, and the mail that comes is there the month after.
- A job that ends leaves no service, box, key, or open connection.

## Verify before building

1. **Is what the two roles write worth reading?** The plan was a week by hand before
   anything is built. The owner said to go ahead (2027-01-01), so the week is done
   with release 1 itself, before anything is built on top of it.
   *First answer (2027-01-01):* a role on one of the org's own models, of 35B, was given
   a weekly page on two open source projects. It took 16 calls and ten minutes. The page
   has a link for each claim, and says what it couldn't check. One page is no proof.
2. **What a run really costs and takes,** with Hermes on Haiku 5.5, Sonnet 5.6 and one
   of the org's own models, with a box that starts for each, and how much is cached.
   Ordinary mail may need something quicker than a box.
   *First answer:* a box is at work in about 10 seconds. A short item on Haiku 5.5 took
   15 to 35 seconds and cost one or two cents for each role. With the cache, a later call costs a
   quarter to an eighth of the same call without. A coder on Opus 5.6 took $0.18 for a
   program of ten lines, so a role may be given a cheaper one.
3. **Is the org's own model good enough for a role?** As a coder in Hermes, one of 35B
   built 1 of 3 apps in time. Ordinary work with tools should be easier, and hasn't
   been tried: 30 mails and 10 reports, beside Haiku 5.5.
4. **The shared memory:** two banks in one run, deleting by item, whether what Finance
   knows stays apart when Hindsight sums up, and a copy of one agency's banks alone
   for its snapshot.
5. **Three attacks by mail** on each of those models, with the mark off and on.
6. **Mailboxes:** which providers still let a program in with a password, and which
   need a sign-in of their own (OAuth).
7. **A call from a provider to hi,** with Gemini Live 1: the delay, Swedish, a bad line.
   The provider read about describes no proof that a connection is from them, so
   hi needs its own.
8. **OpenRouter's live connection is in alpha,** and a session ends after 30 minutes.
   Talk's change of connection, tried on a call.
9. **Law, by someone who knows it,** before a stranger writes or calls: personal data
   that goes to model companies, how long it is kept, the AI Act, marketing.

## For the owner to decide

**What is the first one for?** Not decided (2027-01-01), and nothing waits for it. hi itself
is a good first subject for Competitors and Improvements: it has competitors, a
roadmap and a changelog, all of it public, and no customers' data.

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
- **A choice of program for each role,** Claude Code here and Codex there. Each would need
  its own way to memory, tools and the org's models. They are better as coders.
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
