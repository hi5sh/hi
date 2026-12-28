---
title: Chat
description: "A chat for the whole org at one address: many models, the org's own among them, with chats encrypted on your server, a monthly limit, projects, pages, code, jobs and a terminal."
---

`hi server chat` gives everyone in the org one place to talk to models. The
chats are encrypted on your own server. The IT team sees who used what and
what it cost, and the admin page shows no chat.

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

## Signing in, and who can read a chat

People sign in as in hi's apps: with a one-time code by Slack or email, or
straight in with the **Chat** button in Slack. A browser stays signed in for
two weeks after its last use.

The server encrypts everything that people keep in Chat, with a key in its
[vault](/guide/reference/vault/). The vault opens when the server starts, and
Chat with it. While the vault is locked, Chat waits, as the apps do.

| Who | Can they read a chat? |
|---|---|
| Another person in the org | No |
| An admin, on the admin page | No, there is no such button |
| Someone with a copy of the disk or a backup, without the vault's key | No |
| Someone who runs the server's machine (root, or the `hi` account) | **Yes, they could**: the server has the key |
| OpenRouter and the company behind the model | What is sent to that model |

The page shows people this table before they start, and what IT sees of
their use.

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
- **The web**: search and read, with links to the sources. Name a site, as
  `corp.example`, and the model may read its pages and bring its pictures
  and files into the chat.
- **Pages**: a model makes a page, a drawing or a text beside the chat. It
  runs closed in, without a network, and each version is kept. It can show
  the chat's pictures: yours, those from the web, and those that code made.
- **Code**: a model runs Python on your files in a closed box, and gives
  back charts and files.
- **Memory** and **saved prompts**, which you type with `/`.
- **Jobs** run now or on a schedule, at most once an hour, with the page
  closed. Slack says when one is done, but not what it says.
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
