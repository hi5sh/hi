---
title: Agencies
description: "Organisations of AI agents that do work day and night: roles with instructions, limits and a memory, on your own server. What others notice needs a person's yes, by rules that you set."
---

`hi server agency` hosts agencies: organisations of AI agents that do work for
you, day and night. Each one has roles. A role wakes at a time, or when there
is work for it, does one piece of work in a closed box, and is gone. hi itself
is what runs all the time, so an agency with no work costs nothing.

An agency can look after a hi app. It doesn't have to: it can watch your
competitors, choose a supplier before February, or write a report each Friday.
One server hosts many, and they can't see each other.

## Turn it on

You need a hi server with its [admin page](/guide/app/admin/) and a
[domain](/guide/reference/network/).

```sh
hi server agency on                 # at agencies.<domain>
hi server agency limit 200          # dollars a month, for all together
hi agency open                      # a link that signs you in, once
```

- The server's admins make agencies. Its owners, members and viewers sign in with
  a code by Slack or email, as in hi's apps.
- Models at OpenRouter are paid with the chat's key, until you choose another with
  `hi server agency key`. The organisation's own models (`hi server endpoint`) work
  too, and a call to them costs nothing.
- To try it on one machine without a domain, use `hi server agency on --local`.

## Make one

1. **Say what it is for,** as you would tell a colleague.
2. **The Builder proposes an organisation:** the smallest one that works, as a picture, with
   what each role may do and about what a month costs. It says what is missing too.
3. **Change it in words,** and press **Take it over**. The Builder can't change anything by
   itself.
4. **Rehearse.** Give a role some work, and press **Rehearse it**. It works as on a real day,
   and nothing leaves.
5. Read the result, and say that you did. Then **Start** opens.

Later it is the same conversation. Ask it why something happened, or have it change a role.
It can't propose who the people are, or rules for approvals. Those are set by hand.

## What needs you

What a role asks for is under **Needs you**, and its owners get a message in Slack with a
link. The message has no text of the work in it.

- You see the text that goes out, word for word. Say **Yes**, **No**, or **Change it**.
- No answer is never a yes. hi reminds you once, a day later.
- If hi is stopped while it does something, it asks you whether it was done. It never does it
  twice by itself.

A role has a level for each thing it may do: it **does it alone**, **asks first**, or **only
prepares**. Reading starts at the first. What others notice starts at the second.

### Rules for approvals

Under **Approvals** the owners say what needs a yes, from whom, and how. A rule reads as a
sentence:

- "Don't ask for posts in Slack by Marketing up to 2 times a day; above that, ask the owners."
- "Ask Anna and Erik, both of them, in writing each time for payments."

Before you save a rule, hi says what it would have meant for the last 30 days. When two
rules fit, the more careful one counts.

hi can't pay by itself yet. A role can ask a person to pay, and the person writes that they
approve it, with the amount.

### Words from outside

A page on the web or a customer's text can hold orders to the agent. hi can't see whether a
model followed them. So a role that reads from outside has all its work marked, and what it
sends out asks a person, also when a rule says that it may go. A rule can include marked work.
Then a stranger can get that thing done without anyone looking, and the page says so.

Two roles can keep the mark away from each other. They hand over a form with only choices,
numbers and dates in it, and no words.

## What a role has

| | |
|---|---|
| A box | Linux with a terminal. It may write and run programs, and reaches only the sites that you allow |
| A workspace | Its files and programs, kept from run to run |
| A memory | What it learned, shared with the other roles or its own. What came from outside is kept apart |
| Coders | Claude Code or Codex for a large piece, if you allow it |
| The web | Search, and pages that it was given or found |
| A hi app | It reads the app's tasks, incidents and use, and files tasks for the people who build it |

It has no key. Every call goes through hi, which checks the rules and adds the key outside the
box.

**Not there yet:** email, the phone, a computer with a browser, other services, and payments.
They come in this order; see the [plan](https://github.com/hi5sh/hi/blob/main/docs/roadmap.md).

## Money

Each agency stops at $50 a month until its owner says another sum, an item at $5, and a run at
$2 or 30 minutes. At 80% the owners are told. At the limit nothing new begins, and the work
waits. **Money** shows what each role and model cost, and how much came from the cache.

**Ask only the organisation's own models** keeps an agency's text on your own model servers.
It then has no coders. It has a memory only if the server's memory model is your own too.

## When a role does it wrong

Open the item, write what should have been different, and press **Keep as a correction**. It is
a case now. After you changed the role or its model, run the cases again: hi shows the new
result beside the old one, and a cheap model says whether it looks as you wanted.

## Stop it

- **Pause** stops one agency: its runs end, and nothing leaves. The work goes on from there later.
- **Pause all agencies** is for the server's admins, on the first page.
- **End** closes its open work. What it made is kept until you delete the agency. An agency
  with a last day ends by itself.
- `hi server agency off` stops the service. The agencies are kept.

## Who can read it

What an agency does is on the server's disk, and isn't encrypted there as chats are. Its
people and the server's admins can read all of it. What a role reads and writes goes to
the company of its model, unless that is your own.
