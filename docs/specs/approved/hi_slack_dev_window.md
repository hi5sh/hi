# The coder's work, live in Slack

Status: Approved (2026-12-02). Built in v2.6.347; Start something new
in v2.6.358.

Dependencies: [hi_slack_one_app.md](hi_slack_one_app.md)
(`@hi`, the router), [hi_app_dev.md](hi_app_dev.md) (the dev
page and its chat).

## Goal

The dev page's chat shows what Claude Code, Codex or agy does in the dev
box, step by step, and takes messages for it. People who work in the
app's channel want the same without leaving Slack:

- **`/hi dev here`** in an app's channel opens a Slack window on the
  coder's work, which follows it as it goes.
- In the window: the work's steps, the agent's state, its question with
  the options as buttons, and a box to write to the agent.

## Decided

1. **The command is `/hi dev here`.** `/hi dev` still sends the dev page
   link in a DM. `/hi <app> dev here` works in any channel.
2. **Who:** the people the dev page lets in, the app's owners and
   developers (`appBuilds`). They may also write to the agent. Nobody
   else sees the window, and the window is seen only by the person who
   opened it.

## What there is today

- The dev page's chat: `app_devchat.go`. The app's service reads the
  agent's session file in the dev box (`devChat`), and the page asks
  for what is new every few seconds. Messages go to the agent through
  herdr (`appDevChatPrompt`), or wait in the queue while it works
  (`devQueueAdd`). Answers to its questions: `answerDevAsk`.
- The server asks an app's service things on its host socket
  (`appHostCall`): `/say`, `/greet`, `/devlink`.
- `/hi dev` in an app's channel goes to the lead's plugin
  (`helper/hermes/__init__.py`), which DMs the link.

## The design

**Opening.** The server takes `/hi dev here` (the router leaves it to the
server). It checks the person may see the app's dev work, and opens the
window within Slack's 3 seconds. Then it fills it in.

**What the window shows** (Slack's limits: 100 blocks, 250 KB):

- **Work:** a picker of the dev box's pieces of work, as the dev page's
  Code tab lists them: a task's worktree or an agent at work, not
  herdr's home or the project's clone. It opens on the one that works
  now, else one that asks, else the first.
- **＋ Start something new,** last in the picker, and what a box with no
  work opens on: **What to do**, the **Agent** (Claude Code, Codex, agy
  when the box has it), and **Start**. As on the dev page, it files a
  task and starts it in a worktree of its own (`appDevStartNew`), and
  the window follows it.
- **State:** the agent and what it does: "Claude Code · working ·
  Crafting… (7s)".
- **Steps,** the last of them that fit: what people wrote, what the
  agent said, each tool call in a line with ✓, ✗ or … for its result.
  Thinking is left out. The rest is on the dev page.
- **A question** the agent asks, with its options as buttons.
- **Message the agent:** a text box, and **Send**. While the agent works,
  the message waits in the dev page's queue and goes at the end of its
  turn.
- **Open the dev page** for the whole session.

**Following.** While the window is open, the server asks the app's
service every 2 seconds (`POST /devwatch` on its host socket) and
redraws the window when something changed. With more windows open on
the server, each is redrawn less often, so all of them stay under
Slack's 100 updates a minute. It stops when the window closes (Slack's
`view_closed`), or after an hour, when the window says so.

**Send** keeps the window open (`response_action: update`) and empties
the box. What happened is said under the box: sent, or waiting for the
agent's turn to end, or why not.

Every text is cut to Slack's length for it, counted in characters: one
over (an option's 75) and Slack refuses the whole view. If Slack refuses
one anyway, the window says what Slack said, not "Reading the dev box…".

## To try in real Slack

1. Tried (2026-12-03): Slack scrolls a redrawn window to its top. The
   steps go newest first, under the question and the message box
   (v2.6.359). A long message comes whole, in parts cut between lines.
2. Slack sets a window's width; the desktop app's pop-out icon (next to
   ✕) opens it in a window of its own. Whether that one can be made
   larger.

## Later

- **Watch** on the lead's "started work on #12" message.
- A live timeline in the work's thread for the whole channel, with
  Slack's streaming messages (`chat.startStream`, task cards): at most
  10 minutes a message, steps' names only.
