# The chat: decisions made while building it

Status: Kept while [hi_chat.md](hi_chat.md) stages 0 to 5 are built
(started 2026-12-27). The owner asked for a first full build without
stopping, and to go through every larger decision afterwards. Each entry
says what was decided, why, what else was possible, and how hard it is to
change.

"Easy" is a setting or a few lines, "medium" is some days' work, and "hard"
means that everyone's chats have to be encrypted anew.

## Changed by the owner on 2026-12-28

**No encryption for each person; the vault's is enough** (v2.6.505). The first
build locked each person's chats under a PIN and a recovery key, so that the
org couldn't open them. Now the server encrypts them with a key in hi's vault,
which opens when the hi server starts, as for the apps. What follows from it:

- **The PIN is gone, and not kept as a screen lock.** A person signs in as in
  the apps, or with the button in Slack, and is in. A PIN that protects
  nothing on the server would only look like more than it is. *Easy to add.*
- **Whoever runs the server's machine can read chats.** The page says so. The
  admin page still shows none, and has no button for it.
- **A forgotten PIN can't cost anyone their chats** any more.
- **The server could search, name and share chats now.** Nothing of that is
  built; the page still searches in the browser.
- **A page starts over when its person changes.** Before, another person's
  chats in the same browser had another key. Now each request says whose page
  it comes from, and the server refuses it when someone else is signed in.
- **Going back is hard**: chats from before would have to be encrypted anew.
  The code is in v2.6.503.

## The largest, to look at first

1. **The server has the key to the chats.** See above. *Hard to change.*
2. **A network admin decides who reaches it.** On NetBird, the people who
   use Chat need access to the machine's admin address on port 443. `--host`
   puts it behind the IT team's own proxy, and `--entrance` on hi's office
   entrance. *Easy.*
3. **Only the text that leaves the org is checked** for keys and the org's
   own words. The org's own models get everything. *Easy.*

## Decisions

### Keys and sign-in

- **Files, one folder a person, and no database.** The draft said SQLite.
  The page loads its lists itself, so a database would only hold blobs. Files
  are simple to back up, and one person's are deleted with one folder.
  *Medium.*
- **One key for the whole chat, in the vault,** made when the chat is first
  turned on. While the vault is locked the chat waits, as the apps do.
  *Medium.*
- **Each file says whose and what it is,** so one can't take another's place
  unseen. *Hard.*
- **Sign-in is hi's own one-time code in Slack, as the apps have.** From
  the button in Slack Home it is a link that works once. Its code is in the
  part of the address that browsers don't send, so no proxy logs it. *Easy.*
- **Delete everything** is in Settings: chats, files, jobs and keys, and
  Slack tells the person. *Easy.*

### Models and money

- **hi makes no switch by itself.** When one of the org's own models is
  down, the page offers the same model at OpenRouter and names it. The first
  time a chat goes from an own model to one outside, it says that the whole
  chat goes too. *Easy.*
- **hi picks the list when no admin did**: the newest of each well-known
  family, with who gets the text and about what a question costs. *Easy.*
- **OpenRouter is asked for companies that don't keep or train on the text.**
  A few models are missing because of it. *Easy.*
- **The limits are $20 and $40. An answer's cost is known when it ends,** so
  a person can pass their stop by the one that is running. Answers that run
  at the same time count with a guess of their cost, or many at once would
  all pass. One person has at most 12 at once, with jobs and keys. *Medium.*
- **After a stop the org's own models go on,** since they cost nothing. They
  have a limit of their own, tokens a day, off to begin with. *Easy.*
- **Other suppliers need their prices given,** because they don't say what a
  call cost. *Easy.*
- **Two places on each of the org's own servers are kept for people,** so
  jobs and apps can't fill them. *Easy.*

### The page

- **assistant-ui (MIT) for the message list and the writing box, and the rest
  is hi's own.** LibreChat is a whole server with its own accounts and
  database that keeps chats open. Open WebUI's licence keeps its brand on it.
  *Medium.*
- **The page is built, and the built files are in the repo.** Building hi
  needs no Node. A test fails when they differ from the sources, and the
  build stops at a licence that nobody has looked at. *Easy.*
- **Pictures from other addresses are never loaded; they are links.** An
  address can carry a chat's text away. *Easy.*
- **PDFs and pictures are read in the browser. Word, Excel and PowerPoint
  files go to the server's memory for a moment,** because hi has readers
  for them there and browsers have none this small. *Medium.*
- **Search is in the browser,** over chats it has opened itself. A project's files are found by their words, not their
  meaning. *Medium.*
- **When two devices change one chat, both changes stay,** as branches.
  *Medium.*

### Tools

- **The web is on for models outside and off for the org's own,** since a
  search leaves the org. It is a switch by the writing box. A model can open
  only pages that a search or the person gave it, so it can't put a chat's
  text in an address it makes up. *Easy.*
- **The web is searched through OpenRouter** until the org has a Firecrawl
  key for it, at about a cent a question. *Easy.*
- **A made page has no network at all,** so it can't use libraries from
  elsewhere. It can't carry anything away or reach the chat. Known gap:
  browsers have no rule that closes WebRTC, so a page made with bad intent
  could send out what is in the page itself. *Medium.*
- **Code runs in a closed box**: no network, none of this machine's folders,
  2 GB of memory, 3 minutes a run, gone after 30 minutes. Its files are in
  memory. Ubuntu's packages, renewed each week; python-pptx alone comes from
  PyPI, by its checksum. *Easy to add packages.*
- **What a tool brings back is cleaned without asking**: keys, and the words
  that a rule of the org stops. The same goes for what an own model said
  before, when the chat moves to a model outside. *Easy.*

### Apps

Release 1 of [hi_chat_apps.md](hi_chat_apps.md), v2.6.507. What the owner
decided is in the spec; these came up while building it.

- **The coder is hi's own `hi agent`, and the app's box is a hi app's.** The
  chat starts both as a person at a terminal would, so there is one way to
  run a coder and one way to run an app. *Medium.*
- **An app has no port on this machine, but a socket in a folder.** The spec
  said a port on 127.0.0.1. Every user of the machine could open that, and
  the app would believe whoever they said they were. *Medium.*
- **AI models come through the port that leads out** (v2.6.525), and not
  through a socket of their own. Every app has that port already, so apps from
  before can use it after their next start. *Easy.*
- **An app that tries a model without a yes asks for it once.** A "no" stays: only
  the person turns it on then. *Easy.*
- **An app has no network at all,** not even to look up a name. Its packages
  are fetched before it starts, in another box that has the registries and
  not the data. *Easy.*
- **A build's calls to OpenRouter go through a gate in the chat's service.**
  The coder's proxy has a key that is good for one build. The gate puts the
  chat's key on the call, asks for the chosen model whatever the box asks
  for, counts what it cost, and stops at the limits. So OpenRouter's key is
  neither in the box nor in its proxy, and a build is counted as it goes and
  not at its end. *Medium.*
- **The coder works in a clone, and hi never runs git in it.** A coder can
  write what it wants in the project's git folder, also settings that git runs
  as commands. So a box without a network, which has only that clone, packs the
  new commits, and hi takes them into the app's repository, which no box can
  write in. *Medium.*
- **What a box can write, hi reads without following links out of it:** the
  coder's log, the project's files, the app's socket. *Medium.*
- **A change of version is noted before it begins.** If the service ends in
  the middle, the next one first puts the data back as it was. *Easy.*
- **On a plan, the plan's own limits count, and 80% of its week.** What the
  plan refuses goes to OpenRouter through the same gate, at the person's
  cost, unless an admin says that builds wait. *Easy.*
- **The first build shows each commit; a change shows its end.** Someone who
  waits for a new app wants to see it grow. Someone who uses one doesn't want
  it to change three times under their hands. While they type in it, a new
  version waits for a click. *Easy.*
- **A version that doesn't start goes back to the coder once, with the log.**
  After that the old one stays, with its data as it was. *Easy.*
- **Each version keeps a copy of the data as it left it,** the last five and
  200 MB together. Going back is a version of its own, so nothing is lost by
  it. *Easy.*
- **A coder starts where it left off,** in the same conversation. Another
  coder begins anew and reads the project. *Easy.*
- **A repository's dev container isn't used for a coder's box.** A coder
  could write one, and the next build would run what it says. *Easy.*
- **The sign-in of an app hangs on that of the chat.** Its address gives a
  ticket for a minute, good once, and then a cookie for this address alone.
  Who signs out of the chat is out of the apps too. *Medium.*
- **A second wildcard, `*.chat-apps.<domain>`, with a certificate of its
  own.** One for each app would write every app's name into the public list of
  certificates. Behind the IT team's own proxy there are no apps until it can
  pass that name on. *Medium.*
- **The lead sees no code and gets no word when a build ends.** It can look
  when it is asked. An answer to nobody's question would cost money and say
  what the card says. *Easy.*
- **An app's code and data aren't encrypted one by one, as chats are.** A
  database that runs can't be. The first card says so. *Hard.*

Known, and left: an app's page can't load from or send to other sites, but
two ways have no rule in any browser: WebRTC, and an address that the page
opens. An app is its maker's alone in this release, so it would be their own
data that a coder with bad intent sent out.

Measured on 2026-12-28, on OpenRouter: a list with a form, search and a
history took Claude Code on Sonnet 5.6 2 to 3 minutes and $0.50 to $0.65,
with a first part to look at after 90 seconds. A change took 99 seconds and
$0.38. A list by Codex took 6 minutes and $0.61. An app that is awake uses
about 20 MB of memory.

**Promote** (release 3, built before release 2, which adds comfort and not a
way out):

- **It is hi app's own creation, with one more source.** The chat's service
  fills in the admin page's draft and starts its job, `hi app new` and
  `hi app up`. An app from the chat differs only in where its project and its
  data come from. *Instead of:* a second way to make an app, which would fall
  behind the first.
- **v1 is one commit more than what ran in the chat:** the same files, with a
  hi app's rules in the place of the chat's. So dev and Production are equal
  at the start. *Instead of:* releasing the chat's commit itself, after which
  the first thing the dev page shows is a change nobody made.
- **Nothing is given up before the new app answers.** The chat's app is only
  stopped until then. If anything fails, the new app is removed, the old one
  is back, and its person reads why. The channel that was made stays for the
  next try, because Slack doesn't give a channel's name back.
- **Settings are checked before the channel is made,** so that a wrong
  setting leaves no empty channel.
- **An admin's click only says yes.** The server that hears it in Slack
  writes that in the app's record, and the chat's service does the work, and
  goes on with it after a restart.
- **Anyone may ask, and becomes the owner.** The admin who says yes doesn't
  become one, and gets into the app as admins do.
- **The chat finds its hi app by a mark in it,** not by its name, so a
  renamed app is still found by the old address.
- **The old address leads on for good.** After 14 days the chat's copy goes,
  but not when the hi app is gone: then that copy is the last one, and stays.
- **The data goes along unless its person says no.** They read that others may
  see it.
- **Not in the form:** who may use the app. It starts as every hi app does.

**The chat's model at work in an app, sites, and pointing** (release 2,
v2.6.509). The owner asked on 2026-12-28 that the chat's model can use an app
itself; the rest was in the spec.

- **The lead has two tools for all apps, and not one for each of an app's.**
  What an app says of its tools is written by code nobody has read. This way
  it is something the lead looked up, and not a part of its instructions. It
  also costs nothing in chats that don't touch an app. *Easy.*
- **The lead acts at once, and Undo takes it back.** *Instead of:* a click
  before each change, which would make "add these ten" worse than doing it by
  hand. *Medium.*
- **Undo is a copy of all the app's data from before the answer,** and not the
  change turned around, because hi can't know what a tool did. So it also takes
  what was typed in since, and says so before it does. The app stands still
  for some hundredths of a second while hi copies. *Medium.*
- **An app says itself whether a tool only reads.** A tool that says so and
  changes something can't be undone. The coder's rules say what depends on it.
  *Instead of:* a copy before every look, also in an app with much in it.
  *Easy.*
- **A new version ends Undo.** The copies may not fit its database. Go back has
  the data from then on. *Easy.*
- **An app reaches no site until its person allows it.** The lead and the coder
  can only ask. *Instead of:* sites that hi finds harmless, as in a hi app's dev
  box: what goes to a site from here is what a person typed in, and not code.
  *Easy.*
- **With Build the sites are ticked already.** They stand on the card that is
  pressed anyway, with what hi knows of each. *Easy.*
- **"No" to a site is for good,** or the coder would ask again after each
  change. **Allowed sites** in the menu can still allow it. *Easy.*
- **The box still has no network.** A port in it leads to a socket, and there
  is hi's proxy for boxes with this app's list. So a change of the list counts
  at once, without a new start. *Medium.*
- **Pointing is the page helper of hi apps,** in the page only while it is in
  the chat's frame, and it answers the chat's page alone. *Easy.*
- **hi gives the coder what was pointed at, not the lead.** The lead sees the
  picture and a name. The element, the page's errors and the log go to the coder
  as a file from hi, so nothing is lost or invented on the way. *Easy.*
- **What the page and the log say is cleaned** of keys and of what the org's
  rules hold back, since nobody saw it before it goes to the coder. *Easy.*
- **An app from before gets its tools with its next change.** Its coder gets the
  new rules with the task, and puts them in the project. *Instead of:* building
  all apps anew at somebody's cost. *Easy.*
- **Antigravity isn't a coder in the chat yet.** `hi agent` can't go on in its
  conversation, and its sign-in would be in the box, where the code it runs could
  read it. With Claude Code and Codex the sign-in stays outside. It needs the
  same first. *Easy.*

Measured on 2026-12-28, on OpenRouter: a list of lighthouses with today's wind
from a weather service took Claude Code on Sonnet 5.6 3½ minutes and $0.76, with
five tools for the chat's model. "Find three and put them in" took Sonnet 5.6 16
seconds and $0.08: it read the list, searched the web once, and added them. A
click on a button and "make this one dark green" took 33 seconds and $0.15.

### Sharing an app (v2.6.510)

- **A link with a token, and no sign-in.** The owner's decision (2026-12-28): the
  apps are on the org's network only, and people choose how long a link works,
  or that it never expires. *Easy.*
- **One link for each app.** A list of links, with names, is more to look
  after than a small app needs. *Easy.*
- **The week is ticked first.** Long enough to be of use, and forgotten links
  end by themselves. *Easy.*
- **The link can be shown again.** Its token is computed from hi's key, so the
  page can show it, and the app's file doesn't hold it.
- **Each request asks whether the link still works.** A cookie that counts on
  its own would let people in for days after **Turn off**. What a guest has
  open, such as a stream, is ended too.
- **A link ends with its person's right to use Chat.** Otherwise someone who
  left could keep a way in. If others need the app, Promote it before.
- **A guest is told apart, not held back.** They do what the app's person does,
  since hi can't know which button only reads. The app sees the level guest, so
  a change can hold them back.
- **Guests don't reach the app's tools at `/mcp`.** An app that holds guests
  back on its pages may forget to do it there.

### After an independent review (v2.6.510)

- **A chat whose model is gone waits for a choice.** *Instead of:* going on with
  the first model there is. *Why:* the next model may send the whole chat to
  someone else. The org's first choice still takes its place when the chat then
  goes to nobody new, which means the same maker: behind OpenRouter are many. One
  of the org's own doesn't either: people would write what is for the org only,
  and it would go out when the other model is back.
- **The page and the terminal save only what they changed in a chat's record.**
  *Instead of:* the whole record, last one wins. *Why:* an old copy could put
  back the model that was chosen before.
- **Nor do new chats start outside** when an admin's first choice was one of the
  org's own and it is gone.
- **An answer that was undone is stopped,** and doesn't get to finish.
  *Instead of:* Undo waiting for it. *Why:* a person who presses Undo wants it to
  end, and half an answer in the app is worse than none.
- **1 GB for the older Undo copies of an app.** *Instead of:* 200 MB, which left
  one copy in a large app. *Cost:* disk, for a week at most.
- **An answer in the terminal keeps fields that it doesn't know,** so that the
  page can have new ones without a new `hi` on each person's computer.

### Who needs access (v2.6.511)

The owner asked that Promote's form also asks who, or which group or team,
needs the app.

- **It is a rule of every hi app, not a field of the form.** hi apps could be
  opened to those who work on them, to a Slack channel, or to all of Slack.
  Chosen people and Slack groups are new, and an owner changes them on the dev
  page. *Easy.*
- **A team is a Slack user group.** It is followed: who joins the group gets
  in, who leaves it is out. A team without a group has a channel, which can be
  the app's. *Easy.*
- **The form has no default.** The admins decide by this answer, so it should be
  somebody's. *Easy.*
- **Stage is for those who work on the app,** whatever is chosen: it has a copy
  of the data. *Easy.*
- **A Slack guest can't look people up in the form.** Slack doesn't show guests
  who else is there. *Easy.*

### The coder on the org's own models (release 5, not built)

- **Codex, and not a new harness.** Eight were tried on one open model, with
  the same three apps. Codex did as well as the other quick ones, and hi
  already has it. The spec had said omp, for a reason that was wrong. Pi is the
  second choice, for a model server that Codex can't talk to. What was tried is
  in [hi_chat_apps.md](hi_chat_apps.md#which-harness-for-the-orgs-own-models).
  The owner said yes on 2026-12-29. *Easy, until it is built.*

### Jobs, keys and the terminal

- **At most one run an hour, 4 at once, and 2 for one person.** *Easy.*
- **Each run is a new chat,** so a daily job doesn't grow one chat that costs
  more each day. *Easy.*
- **A job that asks one of the org's own models waits up to a day when it is
  down,** and leaves its place to other jobs meanwhile. Its person can choose beforehand that it asks one outside instead.
  *Easy.*
- **Three failures in a row pause a job,** and Slack says so. *Easy.*
- **Slack says that a job is done, not which and not what.** Slack keeps
  messages, and the name of a job can say much. *Easy.*
- **Keys end after 7 days (30 at most) and at $5.** Each key counts in its
  person's limits. The check for secrets stops a call; the org's rules that
  only ask first are noted, because nobody is there to ask. *Easy.*
- **A terminal shows a code, and its person types it on the page.** The other
  way around, someone could send a person a link that lets a stranger's
  computer in. *Easy.*
- **`hi chat` has the chats and the web, and no pages, memory or code yet.**
  They need a screen, or more work. *Medium.*

### For the IT team

- **A service of its own, `hi-chat`.** It can be updated and fail without the
  server's. *Medium.*
- **Numbers, never names of chats.** Each person sees what IT sees of them.
  *Easy.*
- **`--who admins` is the first step**, to try it before everyone has it.
  Guests in Slack never have it. *Easy.*
- **Someone who left is out within minutes.** Their chats stay until an admin
  deletes them. *Easy.*

## What was found while building the apps

Before v2.6.507 was released, an agent that hadn't written the code looked at
it, as for the chat. It found these. All are fixed, each with a test
(`chat_apps_untrusted_test.go`):

- A coder could have hi run a command on the machine, through the settings of
  the git folder it works in. **This was also so for `hi agent`** in a
  worktree, since long before the chat.
- With links in its home folder, a coder could read files of the machine, or
  another person's conversation with a coder. Also in `hi agent`.
- "Download the code" could give out another repository on the machine.
- An app could put a link in the place of its socket, and so show another
  person's app.
- One line in a project could fill the service's memory, and a package
  install that never ends could hold up everyone's builds.
- A restart in the middle of a change could lose the data as it was before.
- An app's page could get around its policy, through one of hi's own answers
  or an early hint (HTTP 103).
- Some calls weren't counted when they were cut off, and what was asked for
  while a build failed was forgotten.

The same agent then attacked the fixes, and found no new way to the machine.
It found that a log or a project of the coder's could still grow without a
limit, and that work was lost when a coder wrote its last commit anew or its
person pressed Stop at the wrong moment. Those are fixed too.

Before v2.6.509 another agent looked at the new parts in the same way. These are
fixed, each with a test (`chat_apps_use_test.go`):

- A label in an app's page could name a site as if the person had, once they
  pointed at it. The coder and the chat's model could then fetch from there.
  What an app wrote now goes to the model as a file does.
- A site that was removed stayed open for a connection that was there already,
  and an app could hold thousands of connections of the chat's service.
- hi looked up a site's full name before its person allowed it. Whoever has the
  domain hears of that, so a name could carry words out. Now hi looks up only
  the domain until then.
- An app that never answered could hold up an answer, and one that had stopped
  was taken for an app without tools.
- A change that broke off half-way had no **Undo**.
- Two changes that waited together could mix up their pictures.

And before v2.6.510, on the links (`chat_apps_share_test.go`):

- A guest was out at the link's first end, also when it had got a later one.
- An app's own person who opened its link stayed in it as a guest.
- When a link was turned off, what a guest was just sending got an empty
  answer that looked like a yes.
- A guest's open stream went on after the app's person had lost Chat.
- An app's page could have put a service worker in the browser, which sees the
  links and tickets that let people in. Apps of the chat can't have one now.

## What was found while building

Someone else's look at the code (another agent that hadn't written it, as
the spec asks) found no way to read another person's chats, and none
to sign in as someone. It found these, all fixed, each with a test:

- An Excel file of 700 bytes could fill the machine's memory.
- 60 calls at once with one key all passed a limit of 3 cents.
- Scripts could take the places on the org's own servers that are kept for
  people.
- The 5 GB a person may keep weren't counted for small things.
- Slow or large uploads of one person could stop everyone's.
- A key could make an own model's server fetch an address in the network.
- A job that waited for its model kept a place from others for a day.
- A sign-in link that a colleague sends would have signed you in as them.
  The page asks first now.

Left as they are, and known:

- With `--host`, someone who reaches the machine's port beside the IT team's
  proxy can hide their address from the limit of sign-in tries. The limits
  for each email and for all hold.
- A made page's WebRTC, above.

The tests in a real browser found more, also fixed:

- A job made for "now" ran again each day.
- Ending what a program left running ended the box too, with the files it
  had made.

When the encryption was changed, they found one more, in the new code before
its release:

- A question from a page that was still open as one person could be saved in
  the chats of another, who had just signed in beside it.

And a real run with one of the org's own models:

- A question asked before the list of models came hung without a word.
- While OpenRouter was away, each question to an own model waited for its
  list of models.
- A key that OpenRouter refuses was found by someone's first question. The
  admin page says it now, and people start with an own model.

A person who does this for a living should look at the sign-in, and at what
keeps people apart, before many people use it.
