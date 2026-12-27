# A chat of the org's own, on the hi server

Status: Approved (2026-12-27). Stages 0 to 5 are built (v2.6.503); what was decided on the way is in [hi_chat_decisions.md](hi_chat_decisions.md). The owner's own
decisions are in [Decided](#decided). Open questions at the end.
Stages 0 to 5 are specified here. Stages 6 to 11 are sketches: each gets a
spec of its own when its turn comes.

Dependencies: [hi_server.md](hi_server.md) (the server),
[hi_model_endpoints.md](hi_model_endpoints.md) (the org's own
models, the queue, failover), [hi_app_users.md](hi_app_users.md)
and [hi_people.md](hi_people.md) (who a person is, codes by
Slack or email), [hi_slack_one_app.md](hi_slack_one_app.md)
(the Home tab), [hi_model_spend.md](hi_model_spend.md) (what a
call cost), [hi_box.md](hi_box.md) (running code),
[hi_server_vault.md](hi_server_vault.md),
[hi_net_domain_googleclouddns.md](hi_net_domain_googleclouddns.md)
(https names), [hi_net_entrances.md](hi_net_entrances.md).
Related: [hi_knowledge_drive.md](../ideas/hi_knowledge_drive.md),
[hi_box_desktop.md](../ideas/hi_box_desktop.md), [hi_3d.md](hi_3d.md).

## Goal

The hi server gives everyone in the org a chat at `https://chat.<domain>/`:

- **One model selector:** OpenRouter's models (Claude and the rest) and the
  org's own. Which one gets your text is always your choice.
- **Private.** A person's chats are encrypted under their PIN. The org has
  no key to them.
- **Quick to open.** The **Chat** button on hi's Home tab in Slack knows
  who you are. You type your PIN once, and it is remembered for a while.
- **What people expect of a chat today:** projects, files, web search,
  code that runs, tasks on a schedule, and work that goes on with the
  browser closed and tells you in Slack.
- **IT sees use, not content:** who used which model, how much, and what
  it cost.
- **The place for experiments.** New tools (small apps, 3D, pictures, a
  person's own files) are tried here first.

The order matters. The chat has to be good at chatting before it gets
experiments, so everything after stage 5 waits for [the gate](#the-gate).

## Decided

The owner's, on 2026-12-27:

1. **The org can't open a chat.** It takes the person's ID and their PIN.
2. **ID + PIN is the way in.** The ID is the person's email or their Slack
   ID. From Slack it comes by itself. The PIN is 6 digits, typed once and
   remembered by a temporary cookie.
3. **The Slack button** opens the chat with the ID filled in. The PIN is
   asked if the cookie isn't there.
4. **A model selector**, and going from one of the org's models to
   OpenRouter is an active choice by the user, never automatic.
5. **OpenRouter, paid per token**, to start with. A setup for other
   suppliers comes later. People's own subscriptions: not now.
6. **Probably our own UI**, reusing code from a larger project where its
   licence allows. What all chats have is a must here too.
7. **Chats are kept as long as the person wants.** No time limit.
8. **Tools such as ArtCraft wait** until the basics are really good.
9. **Limits on spending**: a warn limit and a stop limit, set for users on
   the server's web page. To start with, $20 and $40 a month.
10. **The same login as hi's apps**, with its one-time code, if it fits. It
   does: see [Signing in](#signing-in-and-the-pin).
11. **A recovery key** that the person can save.

## The stages

| Stage | What people get | Needs |
|---|---|---|
| 0. Before building | The name is reserved. The UI's base is settled. | |
| 1. **The chat** | Chat, encrypted, with a model selector | 0 |
| 2. **Every day** | Projects, web search, memory, pages, answers that finish without you | 1 |
| 3. **Compute and schedules** | Code that runs, long jobs, tasks on a schedule, "done" in Slack | 2 |
| 4. **Keys and suppliers** | Keys that end, the org's own filter, IT's view, other suppliers | 1 |
| 5. **`hi chat`** | The same chats in a terminal | 4 |
| *The gate* | *The basics are good, and people use them* | 1 to 3 |
| 6. Drive and connectors | A person's Drive files; other services over MCP | gate |
| 7. Small apps | Something made in the chat, tried for a week, kept if it's good | gate |
| 8. Your own computer | The chat works in folders you choose on your computer | 5 |
| 9. Pictures and 3D | Pictures made and enlarged (x4, x8), a 3D model from a picture | 3 |
| 10. Computer use | The chat uses a desktop, first one in a box | 8 |
| 11. ArtCraft | A full picture, video and 3D studio the chat can drive | 6, 8, 9 |

Alongside from stage 1: [what other chats can do](#keeping-up-with-other-chats),
looked at once a month.

## What every chat has

Read on 2026-12-27 in the help pages of ChatGPT (C), Claude (Cl), Open
WebUI (O) and LibreChat (L). A missing letter means those pages didn't say
so, not that the product lacks it.

| Must have | Seen in | Stage |
|---|---|---|
| Streaming, stop, try again; a model selector | not looked up; taken as given | 1 |
| Edit a question, and branch from it | C, L | 1 |
| Files and pictures in a message | C, Cl, O, L | 1 |
| Search in your chats | C, L | 1 |
| A chat that isn't saved | C, O, L | 1 |
| Export | O, L | 1 |
| **Projects**: chats together, with instructions and files of their own | C, Cl, O, L | 2 |
| Web search, with its sources | C, O, L | 2 |
| Memory between chats, which you can read and change | C, O, L | 2 |
| Pages beside the chat (artifacts, canvas) | C, Cl, O, L | 2 |
| Saved prompts | O, L | 2 |
| Work that goes on with the page closed | Cl, O | 2, 3 |
| **Compute**: code that runs in a closed box and makes files | Cl, O, L | 3 |
| **Scheduled tasks** | C, O, L | 3 |
| A message when it's done | C, Cl | 3, in Slack |
| Connectors, MCP | C, Cl, O, L | 6 |
| Pictures made by a model | C, O, L | 9 |

Not planned until someone asks: voice, sharing a chat by link, agents that
people publish to each other.

## What hi has already

| Piece | Where | What the chat needs beyond it |
|---|---|---|
| The org's models, with a queue | `server_endpoints.go`, `endpoint_calls.go` | A turn for people who wait, and **no silent failover** (below) |
| OpenRouter with the server's key | `hi server ai` | It forces streaming off and stops after 90 s; the chat streams |
| The login: a link and a one-time code by Slack or email | `mail_signin.go`, made for any page | Nothing: the chat is one more page |
| The Home tab with buttons | `home_apps.go` | A **Chat** button |
| Https names and the certificate | `hi net domain` | The name `chat` |
| What a call cost | `model_calls.go` | Counted by person, not by app |
| Finding secrets in text | `redactQText` in `q_context.go` | The check before a message goes out |
| Reading documents | `knowledge_reader.go` | PDFs and pictures put in a chat |
| Reading and searching the web | the web box | Stage 2's web search |
| Closed boxes, with or without a GPU | `hi box`, `hi compute` | Stage 3's compute |

## Stage 0: before building

### Reserve the name

An app can be called `chat` today and would get `chat.<domain>`. This is a
small change and can go in the next release, before the rest is decided:

- `chat` joins `admin` as a name no new app may have: in `hi app new`, on
  the admin page, in Slack's **Create app**, and in `hi app rename`.
- The names an IT team picks (`hi app addresses`) may not be the chat's.
- An app that is called `chat` already keeps its name. The server then
  says so, and the chat gets another one: `hi server chat on --name <name>`.
- When several machines share a domain, the mark in DNS decides, as for
  apps: the first server to turn its chat on has the name.

### The UI: our own page, on assistant-ui

What may be reused, from the licences and the code itself (2026-12-27):

| Project | Licence | May we take code? | Does it fit? |
|---|---|---|---|
| **assistant-ui** | MIT | Yes | **Best.** Not a product but the parts of a chat, in React. Its *external store* mode lets our code own the messages. |
| LibreChat | MIT | Yes | The best to copy ideas and single parts from: it has projects, schedules and background tasks. Tied to its own server: in Projects 15 of 18 files use its data layer. |
| big-AGI | MIT | Yes | Keeps chats in the browser, as we must. 183,000 lines on another UI kit and its own server. |
| Hugging Face chat-ui | Apache 2.0 | Yes, with its notices | Svelte, with chats in its own MongoDB. |
| NextChat | MIT | Yes | Small, chats in the browser. Older look, few of the must-haves. |
| Vercel AI Elements | Apache 2.0 | Yes, with its notices | More React parts, if assistant-ui lacks one. |
| Open WebUI | Its own since April 2025 (v0.6.6) | Code from before that: yes (MIT, BSD-3). Later: only with its name and logo kept, over 50 users. | Look, don't take. |
| LobeHub | Its own | A derived work that is distributed needs a commercial licence | Look, don't take. (Its parts, `lobe-ui`, are MIT.) |

**Why not take a whole product.** They keep chats on their server and read
them there: to build the next question, to search, to make titles. With a
key only the person has, the server can't. That changes the core of any of
them, and we would carry the change through each of their releases.

**Tried.** A small page on assistant-ui 0.16.0, in Chromium, with a strict
Content-Security-Policy:

- An answer streamed in, with bold text and a table.
- The page encrypted the chat before it saved. The server's copy held none
  of the text. After a reload the chat was back.
- A script in the answer didn't run, and a picture link to another address
  was blocked.
- The whole page was 247 KB compressed.

What comes with this choice:

- **A build step.** hi's pages are plain JavaScript today. This one is
  React, built when hi is released, and put in the hi program as one file.
  Nothing more to install on the server.
- **Versions are pinned.** assistant-ui changes often and is before 1.0.
  Its ready-made parts are copied into our code and changed there.
- **Two of its services aren't used:** its cloud for chats, and its frame
  for untrusted pages, which loads from the makers' own address.
- Licence texts go in `third_party/`, as for the rest.

Before stage 1, two or three people use LibreChat and Open WebUI for a few
days and note what to copy and what to leave out. **Nothing confidential**
in them: neither says it encrypts chats with a person's own key.

## Stage 1: the chat

### What people see

One column of text and one box to write in. On the left, past chats,
which can be hidden. Nothing else is on screen until it is needed.

- Answers come as they are written. **Stop**, **Try again**, **Edit** a
  question (the old branch stays), **Copy**.
- Markdown, code with colours, tables and formulas. Pictures and PDFs
  dropped in the box.
- Search in all your chats. Rename, delete, export one or all.
- **Not saved**: a chat that is gone when you close it.
- Works on a phone, by keyboard, and with a screen reader.

### The model selector

Beside the box, always visible, with what each choice means:

- **OpenRouter**: "sent to Anthropic", with a price for a normal question.
  An admin picks which models are listed, so the list stays short.
- **Ours**: "stays in the org, no cost". The models the server already has
  (Server → Models).

The choice is remembered, and can change in the middle of a chat. Then the
whole chat so far goes to the new model; from **Ours** to OpenRouter the
page says that once.

**When one of our models is down**, nothing is sent anywhere else. The page
says so and offers **Wait** or **Send to <model> on OpenRouter**. Today a
call to one of the org's endpoints goes to OpenRouter by itself, for the
apps' sake; the chat and its keys turn that off. Work that runs without
the person asks beforehand: see [stage 3](#stage-3-compute-and-schedules).

People wait for these answers, while pages and apps' bulk work can wait.
The endpoint's queue takes pages first today. The chat gets a small share
of the slots kept for it: 2 of 8 by default.

### Who gets in

One rule, as an app's production has: `team`, `channel` or `workspace`
(anyone in the Slack workspace but its guests, the default). A person
taken out of the workspace is out within minutes.

### Signing in, and the PIN

Two steps, as the login says who you are and the PIN opens your chats:

| You come | Who you are | Then |
|---|---|---|
| From **Chat** on the Home tab in Slack | Slack has said it; your ID is filled in | PIN |
| To `chat.<domain>`, signed in before | Remembered | PIN |
| To `chat.<domain>`, not signed in | Your email, then the link or the one-time code | PIN |
| Any of these, with the PIN's cookie there | | Straight in |

**The login is the one hi's apps have**, not a new one: the same page, the
same DM or email with a link and a six-digit code, good once, for 15
minutes, and the same limits on tries. In the code it is one more
`mailSigninFlow`, beside the apps', the dev page's and the admin page's. It
lasts 14 days, as there. Each address has a sign-in of its own, so being
signed in to an app doesn't sign you in to the chat.

- **Email and Slack ID lead to the same chats.** hi keeps one record a
  person, with both. The encryption uses that record's own number, so a
  new email address changes nothing.
- **Why not ID and PIN alone.** An email address isn't a secret. Without
  the login, anyone on the network could try PINs on a colleague, lock them
  out, or choose the PIN before they do.
- **The Slack button's link** holds a ticket for that person, good once, for
  15 minutes, made new each time the Home tab opens. It stands for the
  login only: the PIN is still asked. An old ticket leads to the login page.
- **Five wrong PINs**: a wait of 15 minutes, then twice as long each time,
  and a DM to the person. Nothing is deleted. The recovery key works
  meanwhile.
- **What the cookie remembers** is a session, never the PIN. The opened key
  stays in the browser, locked with a secret that the server gives only to
  that session. After 12 hours, or **Lock now**, the server forgets the
  session and the PIN is asked again.

The first time, a person chooses their PIN, saves the recovery key, and is
shown the table under [What this protects](#what-this-protects-and-what-it-doesnt).

### The recovery key

24 words that open the chats when the PIN is forgotten. After using it, the
person chooses a new PIN.

- **Save as a file**, **Copy** (into a password manager) or **Print**. The
  page asks for two of the words back, so that a person who only clicks past
  it is stopped once.
- hi doesn't keep it and doesn't send it by Slack or email: then someone
  else could open the chats.
- **New recovery key**, with the chats open, makes another; the old one
  stops working.
- It takes a signed-in person as well. Someone who finds the paper can't
  use it alone.
- Forgotten PIN and lost recovery key: the chats are gone. Nobody can bring
  them back, and the page says so before the first message.

### Encryption

| | What it is | Where |
|---|---|---|
| **Chat key** | Random, one per person. Everything of theirs is encrypted under it: messages, titles, files, projects. | On the server only in locked copies |
| **PIN** | 6 digits. The browser makes a key from it (Argon2id). | Never leaves the browser |
| **Server's part** | Random, one per person. Both this and the PIN are needed. Given only for the right PIN. | The server's vault |
| **Recovery key** | 24 words, shown once. Opens the chat key when the PIN is forgotten. | With the person |
| **Key pair** | The server can lock an answer with the public half; only the chat key opens the private half. | Public half on the server |

- **A message, step by step.** The browser opens the chat and sends the
  messages the model needs. The server checks the limits, calls the model
  and streams the answer. The browser encrypts it and saves it. The server
  keeps the messages in memory only while the call runs, and never writes
  them to disk or a log, also not on an error.
- **A new PIN** makes a new locked copy of the chat key. No chat is
  encrypted again.
- **Search** runs in the browser, over chats it has opened.

What the server has in the clear: that a chat exists, its size and times,
and for each call the person, the model, the tokens and the cost.

**Encrypted from the first day.** Adding it later would mean chats that
were readable once, and are still in old backups.

### What this protects, and what it doesn't

The page says it in these words, and never says "end-to-end encrypted":

| Who | Can they read your chats? |
|---|---|
| Another person, also with your email address | No |
| An admin, on the admin page | No, there is no such button |
| Someone with a copy of the disk or a backup, without the vault's key | No |
| Someone who controls the server | **Yes, with some work**: by trying every PIN, or by changing hi's code |
| OpenRouter and the company behind the model | What you send to that model |
| Whoever runs one of the org's model servers | What you send to it, if they log it |

**What 6 digits are worth.** The ID isn't a secret, so the PIN carries all
of it, and there are a million of them. Measured on one ordinary 24-thread
machine, with the vault's key in hand, trying them all takes 1 hour with
Argon2id at 19 MB, and 4 hours at 64 MB, as the vault uses. A graphics card
is faster. The wait after five wrong tries stops people at the page, not
someone who controls the server.

So 6 digits keep out colleagues, an admin on the admin page, and whoever
finds a disk or a backup. Against someone who runs the server and sets out
to read a chat, "the org can't open a chat" is a rule the org keeps, not a
lock. The page says that too. Three things follow:

- **The server's part is what protects a copied disk or backup**, so it is
  in the vault, never beside the chats.
- hi has no command or button that tries PINs, and never gets one.
- A person who wants more may get a longer PIN or a passkey later. Nothing
  in the storage has to change for that.

### Https is needed

Browsers give a page its encryption functions only over https. So the
chat needs the machine's domain (`hi net domain`), or an IT team's proxy
that ends TLS. `hi server chat on` refuses a plain http address and says
why. (The proxy then sees messages pass, and the command says that too.)

### Keeping the page safe

The browser holds the key, so code that runs in the page can take it.

- A strict Content-Security-Policy: only the page's own scripts.
- An answer is text a model wrote. Its Markdown is cleaned, and **pictures
  from other addresses aren't loaded**: a page with bad instructions could
  make a model write a picture link that carries the chat away.
- Cookies are for `chat.<domain>` alone, since apps are on neighbouring
  names.
- What the chat makes (pages, small apps) never runs on the chat's own
  address.

### The check for secrets

Every message to OpenRouter passes a check on the server first. If it finds
an API key, a token, a private key, or a password in a link, it stops, and
the page shows what it found: **Remove it and send**, or **Cancel**. Fixed
rules, on the org's machine, without a model. It finds known shapes. It
doesn't understand what is confidential, and the page doesn't promise that.

### Limits on spending

OpenRouter is paid per token, and the org pays the bill, on one key. So one
person's mistake can empty the key for everyone, and for every app that
shares it. Each person has two limits a month, in dollars:

| Limit | What happens |
|---|---|
| **Warn** | A line in the chat and a DM from hi, once a month: "You have used $20 of your $40 in Chat this month." Everything goes on. |
| **Stop** | OpenRouter's models stop until the next month, or until an admin raises the limit. The org's own models go on. The page and a DM say so. |

- **Set on the server's web page**, Server → Chat → **Limits**: one line for
  everyone, and a list of people with what each has used this month. A
  person gets limits of their own there, higher or lower, or **No limit**.
  Either limit can be empty: only a warning, or only a stop.
- **For the whole chat together** too: the same two limits. The warning goes
  to the server's ops channel. The stop is for everyone's OpenRouter calls.
- To start with: warn at $20 and stop at $40 a person, and no limit for the
  whole until an admin sets one.
- A change counts from the next message, and is in Activity with who made
  it. The person gets a DM.
- The check comes before each call. So the last answer may go a little over
  the stop limit.
- It is a limit on use, not a price: nobody pays it, and someone who uses $3
  costs $3. Everyone sees their own use and limits in the chat.
- **The org's own models cost nothing**, so these limits don't touch them.
  An admin may set a stop for them in tokens a day, off at first, for when
  one person's work slows the rest.
- The chat gets an OpenRouter key of its own (a shared key in the vault),
  with a limit set at OpenRouter too. Then it can't stop the apps.

### Where it runs

- **A service of its own**, `hi-chat.service`. The server holds Slack and
  approvals; an experiment in the chat must not take them down.
- **Reached** as the admin page is, over the server's NetBird peer, and
  over the office entrance where there is one. Not public.
- **Data** in the server's folder: SQLite and encrypted files. It goes in
  the server's backup, encrypted as it is.
- **Nothing is deleted by age.** A chat goes when its person deletes it.
  Copies in backups go when those backups do.

```text
hi server chat                              on or off, address, people, this month
hi server chat on [--name chat] [--who team|channel|workspace]
hi server chat off                          stops it, keeps the chats
hi server chat models                       which of OpenRouter's models are listed
hi server chat limit [<email>|all] [--warn <dollars>|off] [--stop <dollars>|off]
                                            everyone's, one person's, or the whole chat's (all)
hi server chat rm <email>                   someone who left: deletes what nobody can open, after asking
```

The same is on the admin page, under Server → Chat.

`hi serve chat`, the idea's first name, isn't used: `hi serve` runs a
recipe on any machine, and this is a part of the server, as `hi server
endpoint` is.

## Stage 2: every day

- **Projects.** A project has a name, instructions, files, and its chats.
  Every chat in it starts with the instructions and can read the files.
  All of it is encrypted as chats are. A project is one person's; sharing
  one is a later question, since it needs a key that several people have.
- **Files in a project** are read once, by hi's reader. A few go to the
  model whole. For many, the browser picks the parts that fit the question,
  from an index it keeps encrypted: the server can't search what it can't
  read.
- **Web search**, through hi's web box, with the sources under the answer.
  The page shows the words that are searched for, since they leave the
  org. Off in a chat with **Ours** until turned on.
- **Memory.** Short notes about you and your work, encrypted, sent with
  each chat. You see each one when it is saved, and can change or remove
  them, or turn memory off.
- **Pages.** An HTML page, a document or a drawing the model makes, shown
  beside the chat in a closed frame: no network, no access to the chat.
  Older versions are kept.
- **Saved prompts**, with `/` in the box.
- **Close the page, and the answer still finishes.** The server locks it
  with your public key, and it is there when you come back.

## Stage 3: compute and schedules

### Compute

The model can write code and run it: work out a spreadsheet, draw a chart,
convert a file, check its own sums.

- **A closed box for each chat**, as `hi box` makes: Python and JavaScript
  with the common libraries, no network, limits on memory and time. A
  person can let one chat's box reach named sites.
- It gets only the files that are in the chat. What it makes comes back as
  files to download.
- The box and everything in it are deleted 30 minutes after its last use.
  Until then its files are readable on the server.
- **Larger work**, on a GPU or for hours, goes through `hi compute` and its
  approvals. Not in the first version.

### Jobs and schedules

- **A job** is work that takes minutes or hours: read a hundred pages, look
  something up in twenty places. Start it, and close the page.
- **A schedule** runs a task again: "every weekday at 7, what's new about
  these three suppliers". At most once an hour. You see each run and what
  it cost, and can pause it. After three failures in a row it pauses
  itself.
- Both count toward the person's limits, and stop at the stop limit. A job
  has a stop limit of its own, asked for when it starts.

**When it's done, hi tells you in Slack**: "Your job in Chat is done", with
a link. Not what it was about, unless you gave it a name for Slack: the
message stays in Slack in the clear. The result waits, locked with your
public key.

**What the server can read then.** It can't do the work without reading the
work, and you aren't there to open it. So this is an exception to the
encryption, and the page says it when you start one:

| | What the server can read | Until |
|---|---|---|
| An answer that finishes without you | That chat's messages, in memory | It's done |
| A job | Its instructions and the files you gave it | It's done |
| A schedule | The same | You delete it |

They are kept under a key in the vault. Everything else, past chats and
the rest of a project too, stays closed.

**If the model is down when you're away**, the choice is made beforehand:
**Wait** (the default) or **Use <model> on OpenRouter**. A job that waits
says so in Slack.

## Stage 4: keys, suppliers, and what IT sees

### Keys that end

In the chat, **Keys → New key**: a name, which models, how long (7 days;
at most 30), and a stop limit (at most what the person has left). The key is
shown once, with lines to paste:

```sh
export OPENAI_BASE_URL=https://chat.corp.example/v1
export OPENAI_API_KEY=hi_…
```

- It speaks OpenAI's API, for OpenRouter's models and the org's own.
- It is **hi's key, never OpenRouter's**: hi puts the real one in. So it
  can be ended at once, counted, and checked for secrets. hi made real
  OpenRouter keys for apps once (v2.6.163); nobody used them, and they
  were removed.
- It counts as the person. It stops when they lose access.
- It never fails over from one of our models to OpenRouter.
- The server keeps only its hash. A DM says when it ends in a day, and when
  it has used 80% of its limit. DMs hold numbers, never the title or text of
  a chat.

### Other suppliers

Server → Chat → **Suppliers**: beside OpenRouter, a supplier's own API with
the org's key (Anthropic, OpenAI, Google, any that speaks OpenAI's API). For
each: its key in the vault, its models, their prices, and whether people
see them. The selector then says who gets the text.

People's own subscriptions (Claude, ChatGPT) aren't in this spec. Whether
their terms allow it has to be read first.

### The org's own filter

The check for secrets gains words and patterns an admin adds: customer
numbers, a project's name. For each: warn or stop. It applies to the chat
and to keys. It records that a rule matched, for whom, and when. Never the
text.

### What IT sees

Server → Chat, for admins, by day, week and month: people who used it,
calls, tokens and cost, by person and by model; how full the org's models
were and how long people waited; the filter's matches; keys and their use.

Not there: titles, messages, or topics. **Every person sees the same
about themselves**, under **What IT sees**. The org may have to tell its
people about this record before it starts; the setup says so.

## Stage 5: `hi chat`

```text
hi chat connect https://chat.corp.example   the same login, then a key for this computer
hi chat                                     a chat in the terminal, with your past chats
hi chat "what does EXDEV mean?"             one answer
git diff | hi chat "what changed?"          with input
hi chat -c                                  go on with the last one
```

- The computer's key is like stage 4's, but lasts 90 days and is renewed
  by use. It is listed under **Keys**, and ended there.
- Chats are the same as in the browser. The PIN is asked once and
  remembered for 12 hours. `--no-history` asks for none and saves nothing.
- It needs no `hi server join`: that is for devices an admin approves.
- `hi q` stays what it is, a helper for shell commands.

**hi is released for Linux only**, so this stage is for Linux. macOS and
Windows are undecided; [stage 8](#8-your-own-computer) can't do without
them.

## The gate

Stage 6 and later start when all of this is true, over four weeks in a row:

- People come back: at least half of those who tried it used it that week.
- No chat was lost, and one was brought back from a backup as a test.
- The first words come within 2 seconds, at the busiest hour. (To be set
  from what stage 1 measures.)
- Scheduled tasks ran on time, and each told its person.
- What people said was in the way is fixed, or decided against.
- Someone other than its author has looked for ways to read another
  person's chats.

## Later stages, as sketches

### 6. Drive and connectors

- **Google Drive, as the person.** They connect their own account and pick
  files in Google's own dialog. hi sees only what they picked. Their Drive
  sign-in is kept under their chat key, so it works only while they have
  the chat open; a schedule that needs Drive is an exception like the ones
  in stage 3. This is apart from the apps' Drive source
  (hi_knowledge_drive.md), where the server reads folders for an app.
- **Folders are harder.** By what others report, picking a folder with
  Google's narrow permission doesn't give the files in it. Whole folders
  may need the wide read permission, which an IT team has to allow. Test
  first.
- **Other services over MCP.** An admin lists the servers that may be used;
  a person turns one on and signs in as themselves. A tool that changes
  something asks first.

### 7. Small apps

Three steps, each only when the one before isn't enough:

| | What it is | Lives |
|---|---|---|
| **A page** (stage 2) | One HTML file beside the chat, in a closed frame | In the chat, encrypted |
| **A small app** | A box with the app and its data, at an address of its own that you can share in the org | 7 days, then gone; longer if you ask |
| **A hi app** | **Keep it** hands the code and data to `hi app`: an owner, versions, backups, Slack | For good |

- A small app starts from the chat or from a **blueprint**: a template that
  works from the start (a form with a list, a dashboard over a
  spreadsheet, a calculator).
- It is light: no lead, no Slack channels, no network peer of its own.
  Each person may have a few, with a limit on memory.
- **Keep it** follows today's rule for who may create apps.
- A small app isn't private as a chat is. It says so when it is made.

Open-source builders of the same kind (Dyad, Open Lovable) are worth a
look for the blueprints and the editing, not to run: hi has the boxes, the
addresses and the way to production.

### 8. Your own computer

A small program on the person's computer, hi itself, opens chosen folders
to their chat:

```text
hi chat folder ~/Documents/quotes           read only
hi chat folder ~/Documents/quotes --write   may also change files
```

- It offers the folder as MCP tools: list, read, search, and with `--write`
  write, move and make folders. Nothing outside the folder.
- **It calls the server; nothing calls it.** So no port is open, and it
  works in every browser and from a phone. A web page alone can't do this:
  only Chrome and Edge let a page open a folder.
- Each change is shown first, as a list, with one yes for all of it.
  Deleted files go to the bin. **Undo** for the last change.
- It works only while the program runs. Its icon shows when it is used.
- What the chat reads goes to the model that is chosen. With one of
  OpenRouter's, the page says so the first time for each folder.
- A file may hold text written to fool the model. So a chat that has read
  from a folder asks before it sends anything anywhere else.
- **It needs hi on macOS and Windows**, which isn't decided. Without that,
  this stage is for people on Linux only.

### 9. Pictures and 3D

- **Pictures made by a model**, through OpenRouter: the simplest part, and
  what other chats have. First.
- **Larger pictures, x4 and x8.** Real-ESRGAN (BSD-3) keeps closer to the
  original; SeedVR2 (listed as Apache 2.0) invents more detail. Offer both,
  by what they do: "keep it true" and "make it sharp".
- **A 3D model from a picture**, shown in the chat, with GLB to download.
  TRELLIS.2 is MIT, but parts it uses have NVIDIA's own licence.
  Hunyuan3D's licence is reported to leave out the EU. **Read both
  licences before choosing.** Such a model is a surface for looking at,
  not a part to manufacture; hi_3d.md is for those.
- They run on the org's GPUs as a new kind in `hi serve`, one job at a
  time, after the chat's own model has what it needs. Most of these models
  expect an NVIDIA GPU.

### 10. Computer use

Two different things:

1. **A desktop in a box** (hi_box_desktop.md): the chat uses a browser or
   a program there, and the person watches and takes over. It can't touch
   the person's own computer. First.
2. **The person's own screen.** Opensky (macOS, Windows, Linux) and
   Skyfall (macOS) are open source (MIT) and do this today. They click and
   type; their pages mention neither MCP nor work on files and folders, so
   they don't replace stage 8. Freefall and DeskDive do the same and have
   an MCP server, which the chat could use. Choose when we get here: this
   field changes every month.

### 11. ArtCraft

[ArtCraft](https://github.com/storytold/artcraft) is an open-source studio
(MIT or Apache 2.0) for pictures, video and 3D scenes: layers, posing,
image to 3D, image to video. The wish is the whole suite in the chat, with
the chat able to use its tools, and files in Drive, a private folder, or on
the person's computer.

What stands in the way today:

- It is a desktop program. Its README names no web version, API or MCP
  server that a chat could use.
- It makes pictures through its own service and other companies', not on
  the org's models.

So first look at which way is shortest: ask its authors for a way in, add
one ourselves, or put its best tools (layers, posing a scene) in the chat
one at a time. By then stages 6, 8 and 9 have given it the files and the
models. Until then, people can install it as it is.

## Keeping up with other chats

Once a month an agent reads the release notes of the chats people compare
with (Claude, ChatGPT, Gemini, Open WebUI, LibreChat, and the computer-use
tools) and updates `docs/upkeep/chat-watch.md`: what is new, whether we
have it, whether it is worth having. At most three proposals a month. A
person decides; nothing is built from it by itself. It starts in stage 1
and costs little.

## Verify before building

For stage 1:

1. **Argon2id in a browser**, on an old phone, with 64 MB: under 2 seconds,
   else less memory, never under 19 MB with 2 passes. It runs as
   WebAssembly, which the page's Content-Security-Policy must allow.
2. **A long chat**: open one with 500 messages, and search 2,000 chats, in
   under a second on a phone.
3. **Slack** doesn't open the Home tab's button links by itself, which
   would use up the ticket.
4. **The org's model under load**: 20 people at once with pages being read:
   the time to the first word.
5. **The local gateway's own logs**: whether it keeps the text of calls.

For stage 2: a project with 200 files, its index kept and searched in a
browser: how large, how fast, on a phone.

## Tests

- The server's folder, database, logs and backup hold no word of a chat
  that has a marker in it: after a normal answer, an error, a closed page,
  and a crash in the middle. The same for a job, once it is done.
- Another person's session can't fetch a chat, also when they know its ID.
- A browser with someone's email and right PIN, but no login or ticket,
  gets nothing, and its tries don't lock the person out.
- The recovery key opens the chats and sets a new PIN; an old one, and one
  without a login, open nothing.
- The same person by Slack and by email sees the same chats, also after
  their email address changed.
- When the session ends, the key left in the browser opens nothing.
- One of our models that is down never leads to a call to OpenRouter, from
  the chat, a key, a job or a schedule, unless that was chosen.
- An answer with a picture link, a script, and an HTML form loads and runs
  nothing.
- At the warn limit, one line and one DM, once a month. At the stop limit,
  OpenRouter's models stop, for keys, jobs and schedules too, and the org's
  own go on. A person's own limit goes before everyone's.
- `chat` is refused as an app's name in all four places.

## Proposed

Not yet the owner's word:

1. The PIN is remembered for 12 hours.
2. assistant-ui as the base, with a build step.
3. A service of its own, `hi server chat`, not a kind of `hi serve`.
4. hi's own keys, never OpenRouter's.
5. IT sees numbers, and people see what IT sees.
6. "Compute" means code in a closed box. GPUs through `hi compute` later.

## Open questions

None of these stops stages 0 to 2.

1. **macOS and Windows.** Undecided. Needed before stage 8.
2. **May jobs and schedules use one of our models only**, or OpenRouter
   too? This draft: both, as chosen in the task. Needed before stage 3.

## Considered and rejected

- **Encryption with a key the server keeps.** Simple, and search and
  schedules would be easy. But then an admin can read every chat, and the
  promise is only words.
- **The PIN in the cookie.** A cookie is sent to the server with every
  request. The session and a locked key do the same for the person.
- **ID and PIN alone, without the login.** See "Why not ID and PIN alone".
- **A longer PIN from the start.** 8 random letters and digits would take
  over 300 years to try. The owner chose 6 digits, for ease.
- **A second key for the org**, for when someone leaves. Decided against
  (1): what nobody can open can only be deleted.
- **A passkey in place of the PIN.** Stronger, where it works. The function
  it needs is uneven on Windows and Linux without a password manager. A
  good addition later, as one more way to open the chat key.
- **The chat as a hi app.** It would get versions and Stage for free. But
  an app's owners can read its data, its models are counted to the app,
  and it can't hand out keys.
- **One of the existing products with the disk encrypted.** Protects a
  stolen disk only.
- **Real OpenRouter keys for people.** They go around the check for
  secrets, and hi sees their use only afterwards.

## Sources

Read on 2026-12-27.

- UI code and licences, cloned and read:
  https://github.com/assistant-ui/assistant-ui,
  https://github.com/danny-avila/LibreChat,
  https://github.com/enricoros/big-AGI,
  https://github.com/huggingface/chat-ui,
  https://github.com/ChatGPTNextWeb/NextChat,
  https://github.com/vercel/ai-elements,
  https://github.com/lobehub/lobe-ui, and Open WebUI's `LICENSE_HISTORY`.
  Also https://docs.openwebui.com/license/ and
  https://github.com/lobehub/lobehub/blob/main/LICENSE
- What chats have:
  https://help.openai.com/en/articles/10169521-projects-in-chatgpt,
  https://help.openai.com/en/articles/10291617-tasks-in-chatgpt,
  https://support.claude.com/en/articles/9517075-what-are-projects,
  https://support.claude.com/en/articles/12111783-create-and-edit-files-with-claude,
  https://docs.openwebui.com/features/,
  https://www.librechat.ai/docs/features
- Encryption: https://proton.me/blog/lumo-security-model,
  https://confer.to/blog/2025/12/passkey-encryption,
  https://developer.mozilla.org/en-US/docs/Web/API/SubtleCrypto,
  https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html
- Folders in a browser: https://caniuse.com/mdn-api_window_showdirectorypicker
- Slack's link buttons: https://docs.slack.dev/reference/block-kit/block-elements/button-element
- Computer use: https://github.com/saadkamal/opensky,
  https://github.com/PycKamil/skyfall,
  https://dev.to/ididmyown/open-source-alternatives-to-openai-skydive-freefall-opensky-and-deskdive-compared-3g10
- Studio: https://github.com/storytold/artcraft
- From search results only, to be read before stages 6 and 9: the licences
  of TRELLIS.2, Hunyuan3D, SeedVR2 and Real-ESRGAN, and what Google's
  `drive.file` permission gives for a folder.
