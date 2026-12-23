# Knowledge from Google Drive folders

Status: Draft (2026-12-13), for the owner's decisions. Open questions at
the end.

Dependencies: [hi_knowledge.md](../approved/hi_knowledge.md) (sources,
the reader, the knowledge bank, the estimate, `X-Hi-For`),
[hi_slack_ingest.md](../approved/hi_slack_ingest.md) (a source the
server records once for every app), [hi_model_endpoints.md](../approved/hi_model_endpoints.md)
(pages read on the org's own models), the server's vault.

## Goal

An app learns from the Google Drive folders its team works in, as it
learns from its Slack channels. Example: lamp-dev's team keeps its test
reports, drawings and meeting notes in a shared drive. A developer adds
the folder "Lamp / Tests" to the app's knowledge, and the app answers
"which housing variant ran coolest?" with the value, the file and the
page, also for a report put there yesterday.

- **A folder is a source**, beside Slack channels and the app's own
  collections. Its files go through the same reader and into the same
  knowledge bank.
- **It stays current.** A new file, a new version, a rename, a move and a
  delete reach the knowledge within minutes. A file taken out of the
  folder leaves the memory at once.
- **Read once for the server.** As with a Slack channel, the server keeps
  one copy of the folder and reads each file once; each app that has the
  folder stores its pages in its own memory.
- **Nobody reads more than Drive lets them.** An answer for a person
  leaves out files they can't open in Drive (as private Slack channels
  are left out today).
- **The cost is known first.** Adding a folder shows what reading and
  storing it costs, as adding a Slack channel with history does.

## Why

- The knowledge spec named Drive folders as the next source (its decision
  10). Teams keep their documents in Drive, not in Slack: a report shared
  in Slack once is in a channel; the 40 reports beside it in the folder
  are not.
- Today a developer copies files from Drive into a collection by hand,
  or builds a Drive sync inside the app: its own key, its own polling,
  its own reader. That is the 800 lines of document memory the knowledge
  spec was made to save, again.
- Copies go stale. A report edited in Drive keeps its old numbers in the
  app's knowledge.

## What hi has already

- **Sources and the reader** (hi_knowledge.md): PDFs, pictures, Office
  files, CAD and text into pages; pages kept beside the file and read
  once; one memory item per page, with the file, page and source; read
  again only where a page changed.
- **A source the server records once**: Slack channels (hi_slack_ingest.md).
  The server keeps the files in `slack-ingest/<channel>/files/`, reads
  them once, and each subscribed app retains the pages in its bank.
- **Per-person filtering**: `X-Hi-For` with the person's email leaves out
  private channels they aren't in.
- **The estimate and the read-again flow**, and pages read on the org's
  own models at no cost (the Pages part on an endpoint).
- **The vault's shared keys** for a credential the server holds.

## The design

### The server's Drive connection

One Google connection per server, as there is one Slack app: an admin
sets it up once on the admin page (Server → Sources → Google Drive) or
with `hi server drive`. hi keeps the credential in the vault
(`hi/server/drive`), never in a box.

Two ways, by what the org's Google Workspace allows (open question 1):

| Way | Set up | Works when |
|---|---|---|
| **Service account** (recommended) | The admin makes a service account in a Google Cloud project with the Drive API on, and gives hi its JSON key. People share a folder with its address (`hi-drive@<project>.iam.gserviceaccount.com`) as Viewer, or add it to a shared drive. | The Workspace lets files be shared with addresses outside the domain, or the admin allows that one address. |
| **A Workspace user for hi** | The admin makes a user (`hi@corp.example`) and signs it in once on the admin page (OAuth, read-only Drive scope); hi keeps its refresh token. People share folders with that user. | Sharing is limited to the domain. The user takes a license. |

Read-only scopes only (`drive.readonly`): hi never writes to Drive.

### Adding a folder

An owner of the app pastes a folder link (or a shared drive's) in the
Knowledge view's Sources, or runs `hi app knowledge <app> add <link>`.

1. hi checks the connection can open the folder. If it can't, it says
   whom to share it with: "Share the folder with
   hi-drive@<project>.iam.gserviceaccount.com as Viewer, then try again."
2. hi lists the folder, with its subfolders, and gives the estimate
   before anything is read: files by kind, pages (PDF pages are known
   only once a file is downloaded: hi estimates them by size until then),
   what reading costs (nothing on an endpoint), what storing costs, and
   how long it takes.
3. The owner confirms. The folder is recorded once for the server; this
   app subscribes to it. Another app that adds the same folder later
   reads nothing again and pays only its own storing.

A folder has the same choices as a Slack channel: a label, and "from"
(only files changed since a date, or all).

### Keeping it current

- **Changes, not listings.** hi keeps a Drive changes token per
  connection (`changes.getStartPageToken`, then `changes.list` with
  shared drives included) and asks for changes every 5 minutes. One call
  covers every folder the connection sees.
- **No webhook.** Drive push notifications need an address on the
  internet; servers are behind the org's network. Polling every 5
  minutes is a few hundred calls an hour, far under Drive's quotas.
- **What a change does:**
  - a new file in a recorded folder (or a subfolder): downloaded, read,
    stored in each subscribed app;
  - a new version (`md5Checksum` or `modifiedTime` changed): downloaded
    again; the reader reads the pages, and the memory gets again only the
    pages whose text changed;
  - renamed: the memory items' file name updated, nothing read again;
  - moved out of the recorded folders, trashed or deleted: removed from
    every app's memory at once (the knowledge spec's decision 10); its
    copy and pages deleted from the server;
  - moved into a recorded folder: as a new file.
- **Sharing changed** (`permissions` in the change): the file's readers
  updated (see below). A file the connection can no longer open is
  removed, as deleted.

### Google's own files

Google Docs, Sheets and Slides have no bytes to download: hi exports
them.

| Kind | Exported as | Then |
|---|---|---|
| Docs | Markdown (`text/markdown`) | Read as text, in parts. Pictures in the document: exported as `.docx` instead, and read as a Word file, each picture through the page model. |
| Sheets | `.xlsx` | Read as a spreadsheet, each sheet as a table. |
| Slides | `.pptx` | Read as slides, with notes and each picture. |
| Drawings | PNG | Through the page model. |
| Forms, Sites, maps, shortcuts | — | Not read; listed as skipped. A shortcut to a file in another folder is followed once. |

Drive limits an export to 10 MB; a larger document is listed as skipped,
with the reason.

Other files (PDF, Office, pictures, CAD, text) are downloaded as they
are, up to the reader's limits.

### Where hi keeps it

On the server, beside the Slack copies:

```text
drive/<folder id>/
  folder.json          the folder: name, link, who added it, the apps on it, from
  files/<file id>/     the file (or its export), its version, its readers
  files/<file id>.pages/  the reader's pages, as for any file
```

Each subscribed app's memory gets one item per page, with the source
`drive`, the folder's label, the file's name and Drive link, its path
in the folder, and its modified time. Answers cite the file, the page and
the link.

### Who may read what

Drive decides who opens a file; the knowledge follows it.

- For each file hi keeps its readers from Drive's permissions: people
  (emails), groups, the domain, or anyone with the link.
- An answer for a person (`X-Hi-For` with their email) leaves out files
  they can't open. Groups need their members: hi expands them through
  Google's Directory API when the admin grants it (open question 3);
  without it, a file shared only with a group is left out of answers for
  a person and kept for the app's own code.
- Calls without `X-Hi-For` (the app's own code, background jobs) see every
  file in the folder, as they see private Slack channels today. The app's
  developers keep any further limits in the app (knowledge decision 9).

### The Knowledge view and commands

- Sources lists each folder beside the channels: its label, files,
  pages, what is read, the last change seen, and what failed and why
  (too large, a kind hi doesn't read, no access).
- The admin page's Server → Sources shows the connection, the folders
  the server records, and which apps have each.

```text
hi server drive                                the connection, and the folders recorded
hi server drive key <file.json>                set the service account's key (into the vault)
hi server drive signin                         or: sign in the Workspace user, in a browser
hi app knowledge <app> add <folder link> [--label l] [--from 30d|all|<date>] [--yes]
hi app knowledge <app> remove <folder>         its memory items leave this app
hi dev knowledge                               lists folders as sources, as channels
```

`$HI_KNOWLEDGE_URL` gains nothing new: search, recall and ask take
`"source": "drive"` and `"folders": [...]` as they take channels.

### Cost

- Reading: the Pages part, at no cost on the org's endpoint (or the
  OpenRouter price when it is down). Office files and text without
  pictures cost nothing.
- Storing: the memory's model, per page, as for an upload; shown before
  the folder is added, and after each day's changes in the Cost view.
- A folder that changes often (a file saved every few minutes) is read
  again at most once an hour per file.

### Security

- One read-only credential, in the vault. Boxes never see it; the app's
  code never calls Drive.
- hi reads only folders an owner added and the connection was given; it
  never lists a whole Drive.
- Removing a folder, or Drive taking access away, deletes the copies, the
  pages and the memory items.
- The audit log records who added and removed each folder.

## Releases

1. **One folder, read and kept current.** The connection (service
   account), `hi server drive`, adding a folder with its estimate,
   reading, changes every 5 minutes, deletes leaving at once, Google's
   own files exported. Answers for a person leave out files they can't
   open, by people and the domain.
2. **The view and the admin page.** Sources in the Knowledge view and
   Server → Sources; the Workspace-user way; groups through the
   Directory API when granted; shortcuts.

## Open questions

1. **Which connection?** Does the org's Workspace allow sharing with a
   service account's address? If not: a Workspace user for hi (a
   license), or a service account with domain-wide delegation acting as
   that user.
2. **Shared drives or folders?** Recording a whole shared drive is
   simpler for teams that have one per product; a folder is finer. Both,
   or folders only to start?
3. **Groups.** May hi read group members through the Directory API (an
   admin role for the connection), or are group-shared files left out of
   answers for people?
4. **Who may add a folder?** Owners of the app who can open the folder
   themselves (hi can't check that without their sign-in), or any owner,
   once the folder is shared with hi?
5. **History.** Read the whole folder when added, or only files changed in
   the last 90 days, as a channel's default "from"?

## Considered and rejected

- **The app syncs Drive itself.** Every app would keep a key, a poller and
  a reader, and each would read the same files again.
- **Drive push notifications.** They need a public HTTPS address; polling
  every 5 minutes is enough.
- **Hindsight's own file reader for Drive files.** It drops pictures and
  pages (knowledge spec, Why).
- **Copying the folder into a collection.** A collection is the app's
  own; a folder is shared by the server's apps and changes in Drive.
