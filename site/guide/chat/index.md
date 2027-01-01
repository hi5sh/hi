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
- **Apps**: a model has a small app built for you, which keeps what you put
  in. See [Apps](#apps).
- **Code**: a model runs Python on your files in a closed box, and gives
  back charts and files.
- **Memory** and **saved prompts**, which you type with `/`.
- **Jobs** run now or on a schedule, at most once an hour, with the page
  closed. Slack says when one is done, but not what it says.
- **Keys** for your own scripts, at `https://chat.<domain>/v1`, as OpenAI's
  API. They end after a week, and at a limit you choose.

## Apps

Ask for something that you come back to: a list of what is lent out, a
register, a small tool. The model asks what matters and shows a card with
what it would have built. The question comes up in front of the page, and nothing
starts before you press **Build**.

- A coder, Claude Code or Codex, builds it in a closed box. That usually
  takes two to six minutes and costs under a dollar. You can close the page:
  Slack says when it is ready.
- The first part shows beside the chat while the coder goes on.
- For a change, say it in the chat, or click one of the coder's
  suggestions. The version you use stays until the new one runs, and what
  you put in stays too.
- **Point** at a part of the app, and say what you want of it. The coder gets
  a picture of it, and which part it is.
- When something goes wrong on the app's page, a number over the app says so.
  Click it to see what, and to have it repaired.
- **Version** has every version, and brings one back: with today's data, or
  as it was then.
- Each app has an address of its own, which opens for you, and for others only
  by a link you make. It sleeps when nobody uses it, and wakes in a second or
  two.
- An app sends no mail.
- Whoever runs the server's machine can read an app's code and data. Your
  chats stay encrypted.

**The chat's model can use the app too.** Ask "find three more places by the
sea and put them in", or "which of these are late?".

- It uses the app's own tools, as you. You see each step.
- **Undo** under the answer puts back what was in the app before it. What you
  put in yourself since then goes too.
- What it reads in the app goes to the model you chose. You can turn this off
  for an app in its menu.
- An app from before v2.6.509 gets such tools with its next change.

**Share** over an app makes a link for others. Anyone with it can open the
app, without signing in.

- You say how long it works: an hour, a day, a week, 30 days, or without an
  end. You can change that later, and the link stays the same.
- They see and change what is in the app, as you do. They don't see your chat.
- **Turn off the link**, and everyone who came by it is out at once.
- The app doesn't know who they are. Ask in the chat for what you want of
  that: "guests can only look", or "ask guests for their name".

**An app reaches no site on the web** until you allow it. When it needs one,
such as a weather service, a question comes up in front of the page: which site, and
what for. A question of the coder comes up in the same way.

- **Later** puts it off. It stays on the app's card.
- You say **Allow** or **No**. **Allowed sites** in the app's menu has the list.
- What you put in the app can go to the sites you allow.
- Only sites that need no key work here.

### AI in an app

An app can use every AI model that OpenRouter has: read words aloud, make pictures,
translate, answer questions, write down a recording. Ask for it in the chat.

- **What is the same each time is made once,** while the app is built: the words
  read aloud, its pictures. It usually costs cents, and nothing when you use the app.
- **What depends on what you put in costs a little each time.** The app asks you
  first: what for, about what each use costs, and where it stops.
- It is paid from your month in Chat. Each app stops at $5 a month, until you say
  another sum.
- **AI in this app** in the app's menu shows what it cost this month. You change the
  limit there, or turn it off.
- At 80% of the limit, and when it has stopped, a box in the chat tells you, and
  Slack does too. The rest of the app goes on working.
- What others do with your link costs you too.
- What the app sends goes to the company behind the model. hi chooses only companies
  that don't keep it.
- An app can't listen with the microphone. It can take a recording as a file.

When an app has become important, **Promote** in its menu makes it a
[hi app](/guide/app/): with an address for others too, a Slack channel with
a lead, a dev page, Stage and Production, backups, and the keys
it lacks here.

- The form asks **who needs access**: only you to begin with, everyone in the
  app's Slack channel, people and Slack groups you choose by name, or everyone
  in Slack but its guests. They sign in with a link from hi. You change it
  later on the app's dev page, under **Sign-in**.
- hi moves its code with every version, and what is in it, unless you say
  no. Your chat doesn't go along.
- It takes a few minutes, and the app is stopped meanwhile. If the new one
  doesn't start, the app in the chat is back as it was.
- An admin of the server creates it at once. Anyone else asks with the same
  form; the admins say yes or no in the server's ops channel in Slack, and
  you become its owner.
- The app's old address leads to the new one.

An admin turns apps on, under **Chat** on the admin page or with a command.
They begin with the server's admins:

```sh
hi server chat apps on                                  # for the admins, to try it
hi server chat apps on --who all                        # for everyone who has Chat
hi server chat apps coder claude --provider claude      # on a Claude plan
hi server chat apps coder claude --provider openrouter  # paid by the call
hi server chat apps limit dollars 3                     # the most a build may cost
hi server chat apps limit ai 2                          # the most an app's AI may cost a month
hi server chat apps ai off                              # no AI models in apps
```

On OpenRouter a build counts in the person's month. On a plan it costs them
nothing, except for the sounds and pictures it makes with AI; hi uses a plan for builds up to 80% of its week, and then goes on
with OpenRouter, or waits with `--fallback off`. Use a plan only if its
terms allow it for the people who build.

The apps' addresses, `<app>.chat-apps.<domain>`, need a name and a
certificate of their own. hi makes both when it runs the domain. Behind the
IT team's own proxy (`--host`) there are no apps yet.

## Talk

**Talk** is the microphone at the top of the side panel, and beside the theme on
an app's [dev page](/guide/app/dev/#talk-with-the-coder). You speak, a voice answers,
and what you ask for goes into the chat as a message that starts with "By
voice". The chat's own model does the work, as when you type.

It reaches the whole page, not only the chat that is open:

- "Open the chat about the kitchen tiles." "What did we say about grout?"
- "Start a new chat, and ask it for three names." "Write in the budget chat that
  the rent is higher."
- "Every Monday at eight, check what changed in the building rules."
- "Build a small app where I write down who borrowed a tool." "Tell its coder to
  make the title blue."
- "Use a smaller model here." "Put this chat in the kitchen project." "What did I
  spend this month?"

It also uses the app beside the chat for you: it clicks, types, chooses, drags and
scrolls there, and tells you what came of it.

- "Search for Gothenburg in the app." "Move the first card to Done."
- "Add a drill for Bo, press Remind them, and tell me if it works."
- "It doesn't work? Tell the coder what you saw."

You see an arrow go to each part. Click or press a key yourself, and it stops.

Good to know:

- **Show my screen** lets the voice see a tab, a window or the whole screen,
  also of another program. Then you can say "why is this one red?". Your browser asks
  which one. On some computers the system asks once more, and on a Mac you allow it for
  the browser first, under Privacy & Security. Small text is easier to read
  for the voice in one window than on a whole large screen.
- You can speak while it speaks: it stops and listens.
- What you asked for shows in the chat as a message. If it isn't there, say it
  again: now and then the voice says "I'll pass it on" and forgets.
- When the chat has answered, the voice tells you what matters of it. The
  whole answer is on the page.
- The microphone button turns the sound off (Alt+M). While it is off, hold the
  button to say one thing.
- After two minutes of silence it pauses, and your microphone is off. It still
  tells you when an answer or an app is ready. **Go on** goes on.
- On an iPad or an iPhone, one app at a time can have the sound. A
  video in another app takes it, and the microphone too. The bar says so. The voice
  comes back when that app stops, or press **Take it back**: that stops the other
  app. On a computer both play at once.
- The voice sees a video that you show, and doesn't get its sound.
- To delete, share or promote something, or to allow a website for an app, it opens
  the question on the page and tells you what it asks. Press the button, or say it:
  "yes, allow it", "no", "later".
- It presses only after you have spoken since the question came up. So "delete this
  chat" opens the question, and one more "yes" deletes it. It hears others in the
  room too.
- **Undo what the voice did**, in the app's menu, puts the app's data back as it was
  before the voice changed it.
- In the app it asks you first before it deletes, sends or pays for something, if you
  didn't ask for just that. It types no passwords and no card numbers, and it can't
  choose a file from your computer.

**What leaves the org.** Your voice goes to Google, through OpenRouter. So do
your screen while you show it, the answers it tells you of, and what it looks
up for you: your chats, projects, jobs and apps, and the text in the app that it uses.
Of what only the org's own models read, it gets the names and no words. It uses such a
chat's app only while you show your screen. What looks like a key is taken out. hi keeps no sound and no pictures, only the
messages. The check for secrets can't work on sound or on your screen: don't
show passwords or keys.

It costs about a dollar an hour, in your own month. An admin turns it on:

```sh
hi server talk on              # for the server's owner and admins, to try it
hi server talk on --who all    # for everyone who has the chat or a dev page
hi server talk limit 20        # dollars a month for each person, on the dev pages
```

## Connect a program

Claude Code, Codex, or another program on your own computer can use your chats for
you, also when the page is closed. It must speak
[MCP](https://modelcontextprotocol.io), and reach your server's address.

1. Open **Settings → Programs**. Say what the program is called.
2. Choose if it looks and works or only looks, if it reaches all your chats or one,
   and how long the key works: an hour, a day, a week, 30 days, or until you end it.
3. Copy the line for Claude Code or for Codex into a terminal. The key is shown
   once.

Then ask your program, for example: "Look in Chat what we decided about the
tiles", or "Ask the budget chat for a summary, and put it in this file".

Good to know:

- It does what you can do by typing: read and write chats, start jobs, have an app
  built, tell its coder what to change. Each of its messages begins with its
  name: "From Claude Code:".
- **It can't delete, share or promote anything, and it can't allow a website.** It
  asks you: a card comes on the page, or a message in Slack when you don't look at
  the page. You press the button.
- **What it reads leaves Chat.** The program gets it, and so does the company of
  the model that it uses. Of what only the org's own models read, it gets the
  names and no words.
- What the org's rules want you to look at first isn't sent. You send it on the
  page.
- What it asks the models here counts in your month.
- End a key under **Settings → Programs**. It also stops when you may not use Chat
  any more. An admin sees whose programs have a key, not what they do.

An app's dev page has the same: [Programs](/guide/app/dev/#connect-a-program).

## In a terminal

```sh
hi chat connect chat.corp.example
hi chat "What does exit code 137 mean?"
make 2>&1 | hi chat "Why does this fail?"
```

Connecting shows a code. Type it on the chat's page, never one that someone
else sent you. The chats are the same as in the browser.
