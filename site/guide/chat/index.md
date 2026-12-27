---
title: Chat
description: "A chat for the whole org at one address: many models, the org's own among them, each person's chats encrypted under their PIN, with a monthly limit, projects, pages, code, jobs and a terminal."
---

`hi server chat` gives everyone in the org one place to talk to models. Each
person's chats are encrypted under a PIN that only they know. The IT team
sees who used what and what it cost, and can't open a chat.

## Turn it on

You need a hi server with its [admin page](/guide/app/admin/), a
[domain](/guide/reference/network/), and the server's Slack app.

```sh
hi server chat on --who admins      # try it yourself first
hi server chat on --who workspace   # then everyone in Slack, but no guests
```

It is at `chat.<domain>`, and a **Chat** button is in the Slack app's Home
tab. People need to reach that address: with NetBird, give them access to
the admin page's peer on port 443. If the IT team has its own proxy with
TLS, use `--host chat.corp.example`.

Models at OpenRouter need a key: the server's, or one of the chat's own
(`hi server chat key shared/<name>`). The org's
own models (`hi server endpoint`) are in the list too.

Tell people what IT sees before they start. The page tells them as well.

## The PIN and the recovery key

- A person signs in with a one-time code or the button in Slack, and then
  types a six-digit PIN. The browser remembers it for 12 hours.
- The first time, the page shows a recovery key of 24 words. Save it: it
  opens the chats when the PIN is forgotten.
- Without the PIN and the recovery key nobody can open the chats, and
  nobody can bring them back.

**What it protects from.** A stolen disk, a backup, and an admin who looks
in the files: none of them has a readable chat. **What it doesn't.** To
answer a question the server has its text in memory, and the model's
company gets it. Someone who controls the server while you use it could
change it to read along.

## Models and limits

The list says who gets the text, and about what a question costs. When one
of the org's own models is down, the page offers the same model at
OpenRouter. It never switches by itself.

Each person gets a word in Slack at $20 in a month, and stops at $40. Change
it for everyone or for one person in **Server → Chat** on the admin page, or
with `hi server chat limit`. After a stop, the org's own models still
answer.

Before a message leaves the org, hi looks for keys and passwords in it, and
for the org's own words that an admin has added. It stops the message, or
asks first.

## What it can do

- **Projects** keep chats, files and instructions together.
- **The web**: search and read, with links to the sources.
- **Pages**: a model makes a page, a drawing or a text beside the chat. It
  runs closed in, without a network, and each version is kept.
- **Code**: a model runs Python on your files in a closed box, and gives
  back charts and files.
- **Memory** and **saved prompts**, which you type with `/`.
- **Jobs** run now or on a schedule, at most once an hour, with the page
  closed. Slack says when one is done, but not what it says. A job's task is
  readable for the server, which has to run it.
- **Keys** for your own scripts, at `https://chat.<domain>/v1`, as OpenAI's
  API. They end after a week, and at a limit you choose.

## In a terminal

```sh
hi chat connect chat.corp.example
hi chat "What does exit code 137 mean?"
make 2>&1 | hi chat "Why does this fail?"
```

Connecting shows a code. Type it on the chat's page, never one that someone
else sent you. The chats are the same as in the browser.
