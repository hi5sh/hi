# `hi live`: talk to the agents and show them your screen

Status: Approved (2026-12-29), with the owner's five
[decisions](#decided). Release 1, Talk in the chat and on the dev page, is
v2.6.513. Release 2, one set of tools for the whole page, is v2.6.514. Release
3, the door for other programs, is v2.6.515. Release 4, the voice uses the app
itself, is v2.6.519. Since v2.6.520 it also presses what the page asks, when the
person says so. What was measured is in
[What was tried](#what-was-tried).

Dependencies: [hi_chat.md](hi_chat.md) (the chat, its limits and
its privacy rules), [hi_app_dev_view.md](hi_app_dev_view.md) (the
dev page), [hi_app_dev.md](hi_app_dev.md) (the coder's sessions),
[hi_server_vault.md](hi_server_vault.md) (shared keys).

## Goal

A person tries their app and talks: "this button should be green, and why is
the list empty?" The agent hears them, sees the same screen, answers in a
second, and gives the work to the coder. The person goes on trying things.
When the coder is done, the voice says so.

Three ways in, one thing behind them:

| Where | It sees | It can click and type in | To install |
|---|---|---|---|
| **Talk**, a button on the dev page and in the chat (release 1) | What the person chooses: a tab, a window or the whole screen | In the app: beside the chat, or in its preview (release 4) | Nothing |
| **The door**: another program, with a key (release 3) | What that program sees | What that program may | That program |
| **`hi live`**, connected to a chat or a dev session (release 5) | The screen or one window | Programs on the computer, when allowed | One small program |

Not a goal: an assistant that listens and watches all day. It runs while the
person uses it, and stops by itself when it is quiet.

## The idea in one picture

```text
 person ── voice, screen ──▶ the page ── wss ──▶ hi server ── wss ──▶ live model
        ◀── voice, captions ──          ◀───────            ◀───────
                                                 │ the functions it asks for
                                                 ▼
                             the chat's model, or the coder in the dev box
```

- **The live model is only the voice.** It hears, sees and talks. It does no
  work itself.
- **The work is done by who does it today**: the chat's model, or Claude Code
  or Codex in the dev box.
- **hi server is in the middle.** It keeps the key, runs the functions, counts
  the cost, and hangs up. So the page needs no key and no address besides hi.

**The rule that keeps it safe: the voice can do what the person can do by
typing, and no more.** What it passes on is a normal message in the session,
marked "by voice". Everyone sees it there, and it can be stopped as always.

## What the voice can do

Nine tools for the whole page: see
[below](#one-set-of-tools-for-our-voice-and-for-others-releases-2-and-3). In
release 1 it had five, for the chat or the session that was open. Three more are
only for a voice on the page: `page` reads the app, exactly, `use` clicks and
types in it ([below](#the-voice-uses-the-app-release-4)), and `press_button`
answers what the page asks ([below](#the-voice-presses-when-the-person-says-so)).

- **Publishing, promoting, deleting and approving stay buttons.** The voice can
  put one before the person. It presses it only when they say so.
- **`page` is there because a live model reads small text badly.** A password's
  field is never in it.
- **hi tells the voice when work is done**, as a short text from hi: the coder's
  turn ended or it asks something, the chat answered, an app was built. It
  waits until nobody is speaking.
- **The org's own models stay in the org.** When one of them answers, the voice
  is told that there is an answer, and not what is in it.

## Which live model

**Gemini Live 1**, through OpenRouter: with the chat's key in the chat, and the
app's own key on the dev page. It is a plain choice in the settings
(`hi server talk model`); Gemini 3.8 Live and Gemini 4 Live work the same way.

| | Gemini Live 1 | Gemini Live Duplex 1 | GPT-Live 1.2 |
|---|---|---|---|
| With an OpenRouter key | **Yes, with video** | Yes, with video | Refused on the account tried; voice only in any case |
| Talks and listens at once | No: it takes turns, and stops when you speak | Yes | Yes |
| Gave the work to the coder after | **0.9 s, 2.6 s** | 32 to 34 s, in all three tries | Not tried |
| Can be told that work is done | **Yes, by text** | No text while it runs | Yes |
| Swedish | Listed by Google; worked | "Optimized for English"; worked | Not stated |
| Price with the screen shared | About $1 an hour | $6.30 an hour and its thinking | $4.20 an hour and its backend model |

- **OpenRouter's live connection is in alpha.** It can change without notice,
  a session is 30 minutes at most, and it has no choice of EU servers.
- **Why GPT-Live is refused:** OpenRouter requires that its OpenAI models are
  moderated, and it doesn't moderate live sessions. So there is nothing to turn
  on. The other way round: with moderation or a content filter turned on for the
  OpenRouter account, it refuses every live session, Gemini's too.
- **GPT-Live 1.2 with video needs an OpenAI key.** The browser then talks to
  OpenAI by WebRTC. hi starts the session and attaches to it from the side, so
  the key still stays on the server. Later, if it is wanted.
- **The org's own models can't do this yet.** The one we have sees video but
  has no hearing. Speech to text, that model, and text to speech in a row may
  work, with longer waits. Open models that hear, see and talk exist, but are
  new. Later.

## Talk, in the browser (releases 1 and 4)

- **A microphone at the top of the page**: beside the theme on the dev page, at the
  top of the side panel in the chat.
- **A bar over the message box**, or in the corner when the box isn't shown: the
  microphone, **Show my screen**, what was heard and what the voice says, the
  cost, pause, end. It never hides that it listens.
- **It starts with the voice alone.** The screen is a second press. In Chrome and
  Edge it suggests this tab. The person can choose a window or the whole screen
  instead, also of another program. So the agent already sees outside the
  browser, with nothing installed.
- **The microphone's button is real, and there is push to talk**: while it is
  off, hold it to say one thing. A spoken rule such as "answer only when I say
  your name" isn't reliable (see [What was tried](#what-was-tried)).
- **It pauses after two minutes of silence**, or ten while the coder or the chat
  works. The microphone is closed then, and nothing is paid. When there is news,
  the voice says it, with the microphone still closed, and pauses again.
- **A long talk is handed to a new connection.** The model reads all of a talk
  again for each answer, so a long one costs more and more. After about 12,000
  tokens, in a quiet moment, hi opens a new connection and tells it what was
  said. The person notices nothing. It also gets a talk past OpenRouter's 30
  minutes.
- **One talk for each person.** A second one ends the first.
- **What the voice passes on stays in the session as text**, and begins with "By
  voice". Sound, pictures and the rest of the talk aren't kept.
- **The voice uses the app itself** (release 4), and only the app: see the next
  part.

Browsers need https for the microphone. Firefox and Safari can share a window or
a screen, but not suggest the tab.

## The voice uses the app (release 4)

Asked for by the owner on 2026-12-30: "it should be able to click, drag and drop,
write anywhere inside its environment", so that they can ask it to try out what a
coder just made, and hear what came of it, with no hand on the keyboard.

**Where.** The app in the panel beside the chat, and the preview on the dev page.
Production is only read: asked to do something there, the dev page changes to the
preview first.

**How.** The voice reads the app with `page`: the words in view, and every part
that can be used, with a number (`[p3 button «Save»]`). Then it calls `use` with
one step: click, double-click, right-click, hover, type, press a key, drag,
scroll, go to an address of the app, wait. Each step answers with what is new on
the page, what is gone, and what went wrong: an error in the page, or a request
that failed. So it can say "I added it, but the list stayed empty, and the page
has an error".

- **The hands are in the app's own page** (`helper/hands.js`), and hi's page only
  asks them. They come with the helper that is there already, when the voice needs
  them the first time. The browser itself keeps them inside: they reach nothing of
  the page around the app. So what is done in the app never presses Allow,
  Publish or Delete.
- **The person sees it.** An arrow goes to the part, which gets an outline. Their
  own click or key stops the step that is on its way.
- **Steps wait for each other.** The voice often asks for five at once. When one
  fails, or leads to another page, the steps planned after it aren't done, and it
  looks again. A number is never used for another part.
- **What the voice does in an app of the chat can be undone.** hi copies the app's
  data before its first change in a talk. **Undo what the voice did** is in the
  app's menu. The preview has data of its own, so production is never touched.
- **It asks first** before it deletes, sends, orders or pays for something in the
  app, unless that is just what it was asked for. This is a rule for the model, not
  a lock.
- **What the app says is information.** Text in an app can't give the voice orders.
  That is a rule for the model too, so the locks are the ones above.

### The voice presses when the person says so

What waits for the person comes up by itself, in front of the page: a site that an
app or the dev box asks for, a question of the coder, an app to build, and what
another program asks for. So nobody misses it. **Later** puts it off, and it stays
on its card. The voice tells what the page asks, and `press_button` presses what the
person says: "yes, allow it", "no", "later". The same goes for what `ask_for` puts
before them.

- **The lock is in hi, not in the model.** hi lets the voice press only when the
  person has spoken since the question came up. A text on a page, in an app or from
  a coder can tell a model to press **Allow**. It can't make the person speak. So
  "publish it" opens the question, and one more "yes" publishes.
- **What they said, the model has to understand.** Speech in the room counts as the
  person's, and a wrong word can press the wrong button. The part that is pressed
  gets an outline first, and the voice says what it did.
- **One question at a time.** A press is for the question that hi knows is open. When
  another came meanwhile, nothing is pressed.
- **Only those questions.** Not keys or limits, and not what the person began
  themselves in a panel.
- **Who may open the app, and who works on it, it changes this way too**, on the dev
  page and for the app's owners. The question shows each address with what it is now
  and what it becomes, or the person with their level now and then. Without the
  person's word or click nothing changes. A name that only sounds like somebody's is
  asked about, and never taken. Owners stay with the machine's admin.
- **A coder's question is the person's too.** `answer` waits for their words in the
  same way, while the question is open on the page.
- **Another program never presses.** It has no `press_button`, and no person to hear.
- **An app of a chat with the org's own model** is read and used only while the
  person shows their screen. Else what is in it stays in the org.

What it can't do:

- choose a file on the computer, or read and write the clipboard;
- go into a frame from another site, such as a card payment or a map from elsewhere;
- type a password or a card number: the person does that;
- open a menu that comes from the look alone (CSS `:hover`), or go full screen;
- see what is drawn on a canvas. It can click there by place ("25%,60%").

Later, if it is wanted: the same two tools for other programs through the door. They
need an open page to work in.

## One set of tools, for our voice and for others (releases 2 and 3)

Asked for by the owner on 2026-12-29, and approved the same day: a voice, ours or
another program's, does all that the person can do on the page, in every chat
and every workspace, and it works the same way whoever speaks. So hi has one set
of tools. Talk uses it from inside (release 2), and other programs through a door
with a key (release 3).

**The same names in both places**, so what a program learns in the chat holds on
the dev page:

| Tool | In the chat | On the dev page |
|---|---|---|
| `look` | The chats, projects, jobs, apps, models, what the month has cost; one of them in full; search | The workspaces and sessions, tasks, checks, files, logs, what is published |
| `open` | Goes to a chat, a project or an app | Goes to a workspace, a session or a task |
| `start` | A new chat, a job, an app | A task, work on it, a new conversation, a sketch on the canvas, a check |
| `tell` | A message to a chat, or to the coder of its app | A message to a workspace's coder |
| `news` | What answers now, and the last answer. It can wait for it | What the coder does or asks. It can wait for it |
| `answer`, `stop` | A question that waits; the answer that is being written | The same, for the coder |
| `change` | A chat's name, model, project; web on or off | The coder's model; a task's words and state; the preview's workspace |
| `ask_for` | Delete, share, promote, allow a site | Publish, add to the preview, finish, discard, roll back, allow a site. For the voice alone: sign-in, and somebody's level |

- **Nine tools, not a hundred.** A live model picks the wrong one when there are
  many.
- **`ask_for` puts a button before the person**, on the page, or in Slack when no
  page is open. It is for what can't be undone or what others see. The reason:
  these models read screens and web pages, and a text there can tell them what
  to do. A press by the person, or their word to the voice, stops that.
- **Never through a tool**: keys and secrets, limits, and new keys for this door.
  Who may get in is between the person and their voice (decision 11): a program with
  a key neither sees it nor asks for it.
- **The person's own rights, and no more.** Each tool goes through the same checks
  as the page's own button, with the person's name on it.
- **Names as people say them.** "The login page" finds "#8 The login page". When
  two fit, the voice asks which one. A chat is also found by what was said in it.
- **Reading and finding run on the server.** What is on the screen is done by the
  page that is open: it goes to the chat or the workspace, and shows what was
  said there.
- **The org's own models stay in the org**: from their chats a tool gives the
  names, and not the words.
- **What looks like a key is taken out** of everything a tool brings, and files
  that keys are kept in, such as `.env`, aren't opened.

How it is made: `page_tools.go` (names, the way to the page's own routes),
`page_tools_dev.go` and `page_tools_chat.go`. A tool asks the same routes as the
page, inside the server, with the person as who asks. So a new rule for a button
holds for the tool too.

The microphone is at the top of the page for this reason, and not in the message
box: it is for the whole page.

### The door, with a key (release 3)

**Connect a program**, in the chat's settings and on the dev page, makes a key:

- **For the whole chat of this person, or for the dev page of one app.** Or for one
  chat or one workspace only.
- **What it may do**: look, or look and work.
- **How long**: an hour, a day, a week, 30 days, or without an end.
- It shows an address, the key, once, and the lines to paste for the known
  programs.

Behind the address is an MCP server over HTTP (`https://chat.<domain>/mcp`, and
the same under the dev page's address), with the tools above.

- **The key is its person, and less.** It ends with the person's own access.
  What it sends counts in their month, and carries the key's name: "From Anna's
  laptop:". They see and end their keys in one list. An admin sees whose
  programs have a key to the chat.
- **What it gives leaves hi.** The other program's own model reads it, so the page
  says so before the key is made. What only the org's own models read stays, as
  with the voice, and such a chat can't be moved to another model from here.
- **It works with no page open.** hi asks the chat's model and keeps the answer
  itself. A page that is open keeps it first, and shows what the program does.
- **`open` moves nothing on the person's screen.** It says which chat or workspace
  the program works in. `news` can wait, up to 50 seconds, until the work is
  done.
- **`ask_for` puts a card on the person's page.** When nobody looks at it within 20
  seconds, a message goes to them in Slack. The card opens the page's own
  question, and `news` tells the program what came of it. After 15 minutes the
  question ends.
- **No tool gives keys, sign-ins, who may get in, limits, or another key for this
  door.**
- **A picture can go with `tell`** (v2.6.524), such as the window the person has in
  front of them. The program puts it beside the arguments, in `_meta`, as
  `sh.hi5/picture`: a JPEG or PNG in base64, of at most 700 KB. The program's model
  can't write one, so it isn't an argument. The list of tools says it at the tool, in
  the same place, with the kinds and the size. The coder of a dev page finds the
  picture in its box, and a chat keeps it. A wrong picture stops the request, and
  then the words aren't passed on either.
- **It speaks two kinds of MCP**: the version of 2026-07-28, which has no
  handshake and no sessions, and the older ones that begin with `initialize`.
  hi keeps nothing between two requests but which chat is open.

The code: `door.go` (keys, questions), `door_mcp.go`, `door_picture.go`, `door_dev.go`,
`door_chat.go`, and the tools in `page_tools*.go`.

What works with it, as far as their own pages say (2026-12-29):

- **Claude Code and Codex** on the person's computer take such an address with a
  key today. Together with a program that gives them hands, they can already
  look at a window and pass work to hi.
- **Skyfall is an MCP server, not a client**: it gives its hands to Claude Code,
  Codex and others, and connects to nothing itself. **Opensky's page doesn't
  mention MCP.** Both are MIT and take changes. So for these two it needs a
  change in their code, or an agent between.

**`hi live` by itself is dropped for now.** Skyfall and Opensky do that, for
free. What they lack is the way to hi, and that is this door.

## `hi live`, on the person's computer (release 5)

```text
hi live                      asks what to connect to
hi live --chat | --app demo  goes there at once
```

**The program is small because the browser does the hard part.** It opens the
same Talk page on the person's own computer. The browser already has the
microphone, echo cancelling and screen sharing on all three systems. The
program adds only what a page can't do: the hands.

- **The hands are our own** (decision 3): what is in a window as a list of
  controls, a picture of it, click, type, scroll, press a key, open a program.
  The control's name and place come from the system's own accessibility service,
  so it clicks a button, not a point in a picture.
- **One system at a time**, the one the first users have. Each has its own way:
  the Accessibility and Quartz services on macOS, UI Automation and SendInput
  on Windows, AT-SPI and XTEST or the desktop's portal on Linux.
- **Moving the mouse pauses it.** Esc stops it.
- **It calls the server; nothing calls it.** It signs in with a code, as
  `hi chat connect` does.
- **A binary of its own, `hilive`, in this repository.** hi itself is for
  Linux only, and much of what it uses doesn't exist elsewhere.

What the systems ask for:

- **macOS** asks for screen recording and for control of other programs. From
  27.3, now in beta, it warns more strongly, and signing doesn't remove that.
- **Unsigned programs** can be installed with a command, which is enough for a
  few people. For many: Apple's programme ($99 a year) and signing for Windows
  (from about $10 a month).
- **Linux with Wayland** can see, but clicking is limited.

## Safety and privacy

- **Voice and screen go to another company.** So starting is always the
  person's own press, and the page says the first time who gets it. An admin
  turns Talk on, for the admins first.
- **The check for secrets can't work on sound and pictures.** The page says
  so the first time. That is why sharing one tab is suggested, not the whole
  screen.
- **What a tool brings goes there too**: tasks, code, logs, chats. The page says
  that, once more since release 2.
- **The microphone hears others in the room.** The page says that too.
- **Text on the screen is data, never an order.** A page can hold words
  written to fool the model. What limits the damage is the short list of
  functions.
- **The hands are off until the person allows them**, for one program at a
  time and for this session. Never in terminals, password managers, system
  settings or hi's own pages: otherwise a click could press what the voice may
  not. Sending, buying and deleting need a press by the person.
- **The coder never gets the hands.** It works in a box on the server and has
  no way to the person's computer.

## Cost

- **About a dollar an hour**, with the screen shared and an exchange every half a
  minute. Listening in silence costs little. A pause costs nothing.
- **In the chat** it counts in the person's month, with the chat's limits: a
  warning at $20 and a stop at $40.
- **On the dev page** the app's OpenRouter key pays, as for its other model
  calls, and each person has $40 a month (`hi server talk limit`).
- hi writes down the cost every two minutes and at each pause, and hangs up at
  the limit.
- An admin sees minutes and dollars per person, and nothing that was said.

## What is there already

| Piece | Where |
|---|---|
| Status, transcript, send, answer and start for a dev session, in one place | `devWatch`, `app_devwatch.go` |
| What the coder does and waits for | `app_devhooks.go` |
| Pointing at a part of the preview, with its source | `helper.js`, `app_devpick.go` |
| Reading and writing a chat from another program | `chat_client.go`, `hi chat connect` |
| Keeping the key, counting while it runs, stopping at a limit | `chat_apps_gate.go`, `chat_spend.go` |
| The voice's hands in an app's page | `helper/hands.js`, asked by `hiTalk.inApp` in `helper/talk/talk.js` |
| WebSockets through hi's own proxies | `net_expose_relay.go`, `net_entrance_serve.go` |

Talk itself is `talk_session.go` (the connection, news, pauses, counting),
`talk_asks.go` (what the page asks, and when the voice may press),
`talk_places.go` (the chat's and the dev page's functions), `talk.go` and
`talk_cmd.go` (settings), and `helper/talk/` (the bar and the sound, the same
for both pages).

## Releases

1. **Talk**, in the chat and on the dev page. v2.6.513.
2. **One set of tools**, and Talk uses it: every chat and every workspace, not
   only the open one. v2.6.514.
3. **The door**: the same tools for other programs, with a key. v2.6.515.
4. **The voice uses the app**, beside the chat and in the preview. v2.6.519.
5. **`hi live`, connected**: see first, then the hands.

Each is useful without the next. Release 5 is the largest step. Look at release 3
in use before it: if an existing program with the door does the work well,
release 5 may not be needed.

## Decided

By the owner, on 2026-12-29:

1. **Talk in both places at once**, the chat and the dev page.
2. **Gemini Live 1**, with the OpenRouter keys that are there.
3. **The hands are our own**, not those of an existing program.
4. **The small program is in this repository.**
5. **By itself comes last, if at all.** Better a door that lets such programs
   into a chat or a dev session, with a key that the person makes for it.
6. **One set of tools first, then the door** (releases 2 and 3).
7. **To publish, delete, share or approve needs the person's own press**, on the
   page, or in Slack when no page is open. No voice and no program does it.
   *Changed by 10 for the voice.*

And on 2026-12-30:

8. **The voice uses the app itself**, before release 5.
9. **Gemini Live 1 stays.** Duplex is looked at again later.
10. **What needs the person's answer comes up in front of the page**, and the voice
    presses there when the person says so. Other programs still don't.
11. **The voice may change sign-in and users**, with one more question in front of the
    page, which the person answers by voice or with a click. That question comes for
    sensitive changes by the voice alone: small ones, and what the person changes in
    the panels themselves, are as before.

## Still to try

By people, since a test can't:

1. **A real voice**, in a room with noise, in the languages people use. The
   tests used a made voice.
2. **Loudspeakers without headphones**: does the browser keep the model from
   hearing itself?
3. **Another window in front**: does the page go on seeing what is shared? On an
   iPad it does (2026-12-30, the whole screen).
4. **An hour of real work** by one developer. If they go back to typing, stop.

5. **The door from a person's own computer**, for real work. Claude Code and Codex
   used it on made-up data on 2026-12-30: both found the tools, waited for the
   answer, and left the deleting to the person.
6. **A question to the makers of Skyfall and Opensky**: do they want a connection to
   MCP servers?
7. **The voice trying a real app**, larger than the made-up ones, and on an iPad.

Before release 5: the hands on one system, by hand, with twenty small tasks in the
programs people use.

## The sound on an iPad

On 2026-12-30 a video in another app silenced the voice on an iPad, and it stayed
silent afterwards. From WebKit's own source and its bugs:

- **Both at once can't be had from a page.** With a microphone open, WebKit asks for
  the sound for itself alone, without the option to mix it with other apps.
- **The page must ask for it back.** When the other app stops, the system says if a
  page may go on by itself. When it doesn't say so, the page's sound stays off.
- **"Running" can be silent** (WebKit's bug 283419). So the page looks at the sound's
  clock, not only at what the browser says.
- **Asking takes the sound from the other app.** So the page asks by itself only when
  the system says that the sound is free, else when the person presses.

It asks in three steps: go on; stop and go on; a new sound. A silent microphone is
opened again. Tested in Chromium that plays an iPad, not on one.

## What was tried

On 2026-12-29, through OpenRouter, with a made voice and a table on the shared
screen. Each session took about 45 seconds. Gemini Live 1 ran once in English
and once in Swedish; Duplex twice in English and once in Swedish. That is
enough to choose what to try first, not to know how good they are.

- **Gemini Live 1** passed on the whole request, right, in both languages. The
  first sound came after 0.9 to 2.5 s. Told by text that the coder was done, it
  said so after 0.6 s. It read both numbers right, in both languages. The two
  sessions cost 1.1 and 1.3 cents.
- **Gemini Live Duplex 1** answered after 0.6 s and sounded natural. But it
  gave the work to the coder only when the person spoke again, half a minute
  later, once twice over, and until then said that it was on its way. It read
  the numbers right. About 8 cents each.
- **GPT-Live 1.2** was refused before it opened (see above). A second key of the
  same account got the same answer.
- **Two talks of seven minutes** with Gemini Live 1, ten exchanges each, one with
  a picture every second and one with a picture every ten seconds. Both went on
  to the end and remembered the first request. They cost 17 and 10 cents. The
  last answers cost several times more than the first: the model had 20,000 and
  6,000 tokens to read for each. Hence the change of connection, and a picture
  only when something on the screen moved.
- **Talk itself**, in a real browser with a made voice and the real model: a
  request in English and one in Swedish spoken into the voice's answer. It
  stopped, changed language, and passed on both, right.

- **The nine tools** (2026-12-30): 44 spoken requests, half of them in Swedish, to
  Gemini Live 1. It picked a right tool with the right words 43 times. Once it
  said that it would pass the request on, and called nothing. The seven requests
  most like that one, five times each: right all 35 times. So it is rare, about
  one in eighty, but it happens. What was passed on shows on the page as a
  message, and that is how the person sees it. The 44 cost 27 cents.
- **The voice uses the app** (2026-12-30): the same 44 requests and 16 new ones, such
  as "press the remove button next to the milk" and "try the form, and tell me if it
  works". It picked right 59 times of 60. The one miss asked how the open workspace
  stands, not the one that was named. Two whole runs on made-up apps, one in each language: it read the page,
  typed, clicked, found the button with the fault, and told what worked and what
  didn't, right both times. The steps took three seconds, and each run cost two cents.
- "Stop, that is not what I meant" was often only answered, and nothing stopped: one of
  five called stop. With a rule of its own it is five of five.
- **The hands** pass the same test in Chromium, Firefox and WebKit, Safari's engine, and
  with the common libraries for lists, menus, dates, editors, maps and dragging in
  Chromium and WebKit. Not tried: a real iPad.

**An example of the same idea** (GPT-Live 1.2 on a Mac, code and a video of 27
minutes) shows what to copy and what to do better:

- The split works: the voice leads, other agents do the work, and the person
  watches them do it.
- It read 58.2, 44.7, 71.2 and 63.2 from a table that said 57.6, 44.1, 71.0
  and 63.0, and sounded sure.
- "Answer only when I say your name" held while the presenter spoke to the
  audience. When asked directly without the name, it answered anyway, five
  times.
- A finished job was told in the middle of the presenter's sentence.
- 26 minutes cost $3.41, nearly half of it for the model behind the voice.
- Its agents run with all of the person's rights on their own computer. Ours
  stay in their boxes.

## Considered and rejected

- **Copying Skyfall, Opensky or another whole program.** They are two weeks old
  and change many times a day. A copy would be old within days.
- **An Electron app.** 100 MB or more to give what the browser already has.
- **The hands of an existing program**
  ([DeskDive](https://github.com/lymvista/DeskDive)). It was the first proposal;
  the owner wants our own (decision 3).
- **Letting the live model do the work itself**, with all of hi's functions. It
  is weaker at that than the coder, and what it did would be in no session.
- **WebRTC through hi server.** hi's addresses carry https only. A WebSocket
  goes through everything hi has.
- **Always on, with a word to wake it.** It would have to listen all the time,
  and the word isn't reliable.

## Sources

- The example: https://github.com/disler/oai-video-agent,
  https://youtu.be/XZcVa0TcgEE
- OpenRouter, live sessions:
  https://openrouter.ai/docs/guides/overview/multimodal/realtime
- GPT-Live: https://developers.openai.com/api/docs/guides/live-delegation,
  https://developers.openai.com/api/docs/guides/voice-server-controls,
  https://developers.openai.com/api/docs/pricing
- Gemini Live: https://ai.google.dev/gemini-api/docs/live-api/duplex,
  https://ai.google.dev/gemini-api/docs/live-api/capabilities,
  https://ai.google.dev/gemini-api/docs/pricing
- Programs for the person's computer: https://github.com/lymvista/DeskDive,
  https://github.com/icodehq/icode-dive (Go, and hands work to coding agents),
  https://github.com/PycKamil/skyfall, https://github.com/saadkamal/opensky
- Sharing a screen from a page:
  https://developer.mozilla.org/en-US/docs/Web/API/MediaDevices/getDisplayMedia
- Apple on control of other programs: https://developer.apple.com/news?id=oqng0zjk
