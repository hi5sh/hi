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

## What was found while building

Someone else's look at the code (another agent that hadn't written it, as
the spec's gate asks) found no way to read another person's chats, and none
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
