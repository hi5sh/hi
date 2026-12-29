# `hi live`: talk to the agents and show them your screen

Status: Draft (2026-12-29). Nothing is built. Three live models were tried
that day; the results are in [What was tried](#what-was-tried). The choices
under [To decide](#to-decide) are the owner's.

Dependencies: [hi_chat.md](../approved/hi_chat.md) (the chat, its limits and
its privacy rules), [hi_app_dev_view.md](../approved/hi_app_dev_view.md) (the
dev page), [hi_app_dev.md](../approved/hi_app_dev.md) (the coder's sessions),
[hi_server_vault.md](../approved/hi_server_vault.md) (shared keys).

## Goal

A person tries their app and talks: "this button should be green, and why is
the list empty?" The agent hears them, sees the same screen, answers in a
second, and gives the work to the coder. The person goes on trying things.
When the coder is done, the voice says so.

Three places, one thing behind them:

| Where | It sees | It can click and type in | To install |
|---|---|---|---|
| **Talk**, a button on the dev page and in the chat | The browser tab, or what the person chooses to share | The app's preview (release 3) | Nothing |
| **`hi live`**, connected to a chat or a dev session | The screen or one window | Programs on the computer, when allowed (release 4) | One small program |
| **`hi live`** by itself, with the person's own key | The same | The same (release 5) | The same program |

Not a goal: an assistant that listens and watches all day. It runs while the
person uses it, and stops by itself when it is quiet.

## The idea in one picture

```text
 person ── voice, screen ──▶ the page ── wss ──▶ hi server ── wss ──▶ live model
        ◀── voice, captions ─          ◀───────            ◀───────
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

## What it can do

The live model gets a few functions, not the whole of hi:

| Function | What it does |
|---|---|
| `tell` | Sends the person's request to the connected session |
| `news` | What the coder does now, what it asks, its last answer |
| `answer` | Answers a question the coder waits with |
| `stop` | Stops the coder's turn |
| `page` | What the page says as text: the address, the text in view, the part the person points at, errors |

- **Building a new app, publishing, promoting and approving stay buttons.**
  The voice can explain them. It can't press them.
- **`page` is there because a live model reads small text badly.** In the
  example below it read four numbers from a table, and all four were wrong. On
  hi's own pages we have the text itself, so the voice asks for that.
- **When the coder is done, hi tells the voice**, as a short text from hi. It
  waits until nobody is speaking.

## Which live model

**Gemini Live 1 first**, through OpenRouter with the server's shared key.
It is a plain choice in the settings, and others can be added.

| | Gemini Live 1 | Gemini Live Duplex 1 | GPT-Live 1.2 |
|---|---|---|---|
| With an OpenRouter key | **Yes, with video** | Yes, with video | Refused on the account tried; voice only in any case |
| Talks and listens at once | No: it takes turns, and stops when you speak | Yes | Yes |
| Gave the work to the coder after | **0.9 s, 2.6 s** | 32 to 34 s, in all three tries | Not tried |
| Can be told that work is done | **Yes, by text** | No text while it runs | Yes |
| Swedish | Listed by Google; worked | "Optimized for English"; worked | Not stated |
| Price with the screen shared | About $1 an hour in our short test | $6.30 an hour and its thinking | $4.20 an hour and its backend model |

- **OpenRouter's live connection is in alpha.** It can change without notice,
  a session is 30 minutes at most, and it has no choice of EU servers.
- **GPT-Live 1.2 with video needs an OpenAI key.** The browser then talks to
  OpenAI by WebRTC. hi starts the session and attaches to it from the side, so
  the key still stays on the server. Later, if it is wanted.
- **The org's own models can't do this yet.** The one we have sees video but
  has no hearing. Speech to text, that model, and text to speech in a row may
  work, with longer waits. Open models that hear, see and talk exist, but are
  new. Later.

## Talk, in the browser (releases 1 to 3)

- **Talk** opens a small bar: what is shared, captions of both sides, mute,
  pause, and what it has cost. It never hides that it listens.
- **It starts with the voice alone.** **Show my screen** is a second press. In
  Chrome and Edge it suggests this tab. The person can choose a window or the
  whole screen instead, also of another program. So the agent already sees
  outside the browser, with nothing installed.
- **Mute is a real button, and there is push to talk.** A spoken rule such as
  "answer only when I say your name" isn't reliable (see
  [What was tried](#what-was-tried)).
- **It pauses after a minute of silence** and costs nothing then. One press
  goes on, with a short summary of what was said.
- **The transcript stays in the session as text.** Sound and pictures aren't
  kept.
- **On the dev page** it is connected to the workspace that is open. In the
  chat it is connected to that chat, and the chat's model answers with
  everything it has: web, code, apps.
- **Clicking in the preview** (release 3): open an address, click, type and
  scroll in the app under development, and only there. The part is outlined
  before it is clicked.

Browsers need https for the microphone. On a server without a domain, Talk
says so. Firefox and Safari can share a window or a screen, but not suggest
the tab.

## `hi live`, on the person's computer (releases 4 and 5)

```text
hi live                      asks what to connect to
hi live --chat | --app demo  goes there at once
hi live --alone              no server: your own OpenRouter key
```

**The program is small because the browser does the hard part.** It opens the
same Talk page on the person's own computer. The browser already has the
microphone, echo cancelling and screen sharing on all three systems. The
program adds only what a page can't do: the hands.

- **For the hands it uses an existing open-source program**, through MCP.
  [DeskDive](https://github.com/lymvista/DeskDive) is the first to try. By its
  own account: one file under 25 MB, for macOS, Windows and Linux with X11;
  moving the mouse pauses it; an agent can't press its Confirm; programs can
  be blocked. MIT or Apache 2.0. A fixed version with a checksum. If it
  disappoints, the piece can be replaced.
- **It calls the server; nothing calls it.** It signs in with a code, as
  `hi chat connect` does.
- **A binary of its own, `hilive`, in this repository.** hi itself is for
  Linux only, and much of what it uses doesn't exist elsewhere. A small
  program that uses none of that can be built for all three on one machine.
- **By itself** it has the same engine. The key is kept in the system's
  keychain, and the work goes to Claude Code or Codex on the same computer.

What the systems ask for:

- **macOS** asks for screen recording and for control of other programs. From
  27.3, now in beta, it warns more strongly, and signing doesn't remove that.
- **Unsigned programs** can be installed with a command, which is enough for a
  few people. For many: Apple's programme ($99 a year) and signing for Windows
  (from about $10 a month).
- **Linux with Wayland** can see, but clicking is limited.

## Safety and privacy

- **Voice and screen go to another company.** So starting is always the
  person's own press, and the bar says which model gets it. An admin turns
  Talk on, for the admins first.
- **The check for secrets can't work on sound and pictures.** The page says
  so the first time. That is why sharing one tab is suggested, not the whole
  screen.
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

- It counts in the same limits as the chat: a warning at $20 and a stop at $40
  a month. On the dev page, the app pays, as for its other model calls.
- hi counts while the session runs and hangs up at the limit.
- An admin sees minutes and dollars per person, and nothing that was said.

## What is there already

| Piece | Where |
|---|---|
| Status, transcript, send, answer and start for a dev session, in one place | `devWatch`, `app_devwatch.go` |
| What the coder does and waits for | `app_devhooks.go` |
| Pointing at a part of the preview, with its source | `helper.js`, `app_devpick.go` |
| Reading and writing a chat from another program | `chat_client.go`, `hi chat connect` |
| Keeping the key, counting while it runs, stopping at a limit | `chat_apps_gate.go`, `chat_spend.go` |
| WebSockets through hi's own proxies | `net_expose_relay.go`, `net_entrance_serve.go` |

New: the live connection itself, the Talk bar, counting by time and by sound,
news to the voice when the coder is done, and the small program. The chat's
page blocks the microphone today (`Permissions-Policy`), so that opens for the
page itself.

## Releases

1. **Talk on the dev page.** Voice, the shared tab, the five functions, news
   when the coder is done, the bar, the limits. First because the wait for the
   coder is longest there, and nearly everything it needs is there.
2. **Talk in the chat.**
3. **Clicking and typing in the preview.**
4. **`hi live`, connected.** See first, then the hands.
5. **`hi live` by itself.**

Each is useful without the next. After release 1, people use it for some weeks
before release 4 is started: it is the largest step, and the programs it builds
on are two weeks old.

## To decide

The owner's. The first choice is the proposal.

1. **The dev page first**, then the chat. Or the chat first.
2. **Gemini Live 1 with the key we have.** Or GPT-Live 1.2 with an OpenAI key:
   a more natural talk, for about four times the price.
3. **The hands from an existing program.** Or our own: more control, and a lot
   to keep up on three systems.
4. **The small program in this repository.** Or in a repository of its own.
   They share the page, the sign-in and the protocol, so apart they would have
   to be changed in step. It can move out later if it finds users of its own.
5. **By itself comes last.** Skyfall, Opensky and others do that today, for
   free. Ours would be worth it because of the connection to hi.

## Verify before building

Before release 1, with a rough page that isn't released:

1. **A real person's voice**, in a room with noise, in the languages people
   use. The tests used a made voice.
2. **Loudspeakers without headphones**: does the browser keep the model from
   hearing itself?
3. **30 minutes in one session**: the cost (a longer talk may cost more a
   minute), what it forgets, and starting again when OpenRouter ends it.
4. **Reading the preview**: numbers and small text by video against `page`.
5. **An hour of real work** by one developer. If they go back to typing, stop.

Before release 4: DeskDive on each system, by hand, with twenty small tasks in
the programs people use.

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
- **GPT-Live 1.2** was refused before it opened: OpenRouter wants its OpenAI
  models moderated and doesn't moderate live sessions. A second key of the same
  account got the same answer.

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
