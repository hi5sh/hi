# The chat: decisions made while building it

Status: Kept while [hi_chat.md](hi_chat.md) stages 0 to 5 are built
(started 2026-12-27). The owner asked for a first full build without
stopping, and to go through every larger decision afterwards. Each entry
says what was decided, why, what else was possible, and how hard it is to
change.

"Easy" is a setting or a few lines, "medium" is some days' work, and "hard"
means that everyone's chats have to be locked anew.

## The largest, to look at first

1. **The browser holds the key, and the server runs the models.** The
   server can't open a stored chat. While an answer is made, the text of that
   question is in the server's memory, because the server calls the model.
   Whoever controls the server while a person uses it could change it to
   read along. The page says so. A chat that the server never sees in the
   clear would need a model in the browser. *Hard to change.*
2. **A job's task isn't under the PIN.** A job runs while its person is
   away, so the server must be able to read what to do. The task is locked
   under a key in the server's vault: a copied disk or a backup can't open
   it, but a server admin with root could. The page says so where a job is
   made. The result goes back under the person's key. *Medium.*
3. **A network admin decides who reaches it.** On NetBird, the people who
   use Chat need access to the machine's admin address on port 443. `--host`
   puts it behind the IT team's own proxy, and `--entrance` on hi's office
   entrance. *Easy.*
4. **Only the text that leaves the org is checked** for keys and the org's
   own words. The org's own models get everything. *Easy.*

## Decisions

### Keys and sign-in

- **Files, one folder a person, and no database.** The draft said SQLite.
  The server can't search or sort what is locked, so a database would only
  hold blobs. Files are simple to back up, and one person's are deleted
  with one folder. *Medium.*
- **One key a person, locked twice**: under the PIN, and under the recovery
  key. A new PIN locks that one key again and no chat. *Hard.*
- **The PIN's lock needs a part from the server.** Six digits are a million
  tries, seconds for a computer with a copy of the disk. So the browser's
  half (Argon2id, 64 MB) isn't enough: the server gives its half only for a
  right PIN, and waits longer after each wrong one. The server's half is
  locked in its vault. *Hard.*
- **A try is counted before it is checked,** so that many at once gain
  nothing. *Easy.*
- **AES-256-GCM, HKDF and P-256**, because every browser has them built in.
  X25519 is newer and not in all. The one thing from a package is Argon2, as
  WebAssembly. The same known answers are tested in Go and in JavaScript.
  *Hard.*
- **Each box says whose and what it is,** so the server can't put one chat
  in another's place unseen. *Hard.*
- **An answer that ends with the page closed is locked to the person's
  public key.** The server can lock it, and can't open it again. *Medium.*
- **Sign-in is hi's own one-time code in Slack, as the apps have.** From
  the button in Slack Home it is a link that works once. Its code is in the
  part of the address that browsers don't send, so no proxy logs it. *Easy.*
- **The PIN is remembered for 12 hours, by a secret of the session.** The
  browser keeps the chat key locked under a secret that the server gives to
  that session only, and forgets at its end. *Easy.*
- **Easy PINs, such as 123456 or a date, are refused by the page.** Only the
  page can do it, because the server never sees a PIN. *Easy.*
- **Starting over deletes everything**: chats, files, jobs and keys, and
  Slack tells the person. It is for a lost PIN and a lost recovery key.
  *Easy.*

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
- **Search is in the browser,** over chats it has opened itself. The server
  can't search. A project's files are found by their words, not their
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
- **Someone who left is out within minutes.** Their chats stay, locked, until
  an admin deletes them. *Easy.*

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
- Keys for programs go on after a new PIN. Slack says so when a PIN changes.
- A made page's WebRTC, above.

The tests in a real browser found more, also fixed:

- A job made for "now" ran again each day.
- Ending what a program left running ended the box too, with the files it
  had made.
- "Lock now" without a connection didn't lock.

And a real run with one of the org's own models:

- A question asked before the list of models came hung without a word.
- While OpenRouter was away, each question to an own model waited for its
  list of models.
- A key that OpenRouter refuses was found by someone's first question. The
  admin page says it now, and people start with an own model.

A person who does this for a living should look at the keys and the sign-in
before many people use it.
