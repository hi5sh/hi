---
title: The folder and backups
description: "Everything a hi app knows and has made lives in one folder; hi snapshots it daily and before every release, restores it, rolls production back with its data, and copies it offsite."
---

Everything an app knows and has made is in one folder: `app-<name>` in
the folder where you ran `hi app new`, or wherever `--dir` puts it. hi
finds it by name from anywhere, through a link in `~/.local/share/hi/apps`.

| Path | What |
|---|---|
| `app.json` | Purpose, channel, owners, members, and the heartbeat's URL. The app's settings and keys are in the server's [vault](/guide/reference/vault/), encrypted, at `hi/app/<name>/` (on a machine without one, in `secrets.json` here, readable only by you) |
| `lead/` | The lead's Hermes home: `SOUL.md`, its memory, its sessions |
| `repo/` | The project's git repository, which dev and production are branches of; `repo/docs/specs/` holds the specs, one file per feature |
| `dev/` | The dev box: its home (the agents' conversations, herdr's sessions, the worktrees), its clone of the project, the owners' SSH keys, and its NetBird identity |
| `versions.json` | The releases: each version's number, notes, and who released it |
| `tasks/` | A record of each piece of work shipped into dev, which the versions and release notes read; older apps' tasks too |
| `tickets/` | The app's tasks, when its repository is on neither GitHub nor GitLab |
| `reviews/`, `brainstorms/` | Deep reviews and brainstorms, with their reports |
| `incidents/` | What went wrong while nobody looked, and what the lead did about it, one file each; `rules.json`, the owners' decisions about the app's jobs. See [When something goes wrong](/guide/app/incidents/) |
| `knowledge/` | The documents in the app's Knowledge |
| `channel/` | The channel's log, a file per day, and the files people shared |
| `memory/` | The lead's long-term memory: Hindsight's database |
| `memory.before-<version>/` | Its copy from before a newer Hindsight; only the newest is kept |
| `app/` | Production's data: what the app keeps in `$HI_DATA_DIR` |
| `dev-memory.json` | [What the dev box's agents remember](/guide/app/dev/#what-the-agents-remember): their notes |
| `dev-canvas.json` | The dev page's [Canvas](/guide/app/dev/#canvas-draw-the-app): the app drawn as parts |
| `dev-canvas-files/` | The pictures and files people put on that board |
| `run/` | What hi keeps while the app runs: sockets, its own state, the network log, and Stage's data. Snapshots hold only the network log |

The containers are rebuilt from the folder on every start. To move the
app to another folder on this machine, stop it, move the folder, and start
it by its new folder: `hi app up ~/projects/app-payments`. To move it to
another machine, use `hi app move`: the app's settings and keys are in this
server's vault, so a folder you copy yourself doesn't have them.

`hi app move` takes a running app to another machine with hi:

```sh
hi app machines                          # this machine's key for moving apps
hi app machines add <machine> <key>      # on the other machine: take apps from this one
hi app move payments <machine> --check   # what the other machine has and lacks for it
hi app move payments <machine>           # asks first
```

hi copies the folder while the app runs, takes a snapshot, stops the app
for about a minute, copies the last changes, and starts it there, at the
same addresses, with its snapshots and its settings. It waits for running
tasks unless you add `--now`. The folder here stays as it was at the
move, with a note of where the app went; delete it when you no longer
want it.

`secrets.json` is
listed in the folder's `.gitignore`, in case the folder sits inside a
repository. `lead/SOUL.md`
is the lead's identity: edit it to change how the lead works, then
`hi app up payments` to restart it. Conversations already going follow
the new SOUL.md from their next message.

## Snapshots and restore

The code is in git, but the lead's memory, the work records, the dev
box's home, the channel's log, and the app's data are only in the app's
folder. hi snapshots them:

- **every day**, around 03:00, while the app is up;
- **before every release**, and before production goes back to an earlier
  one, so each version has the data and memory as they were when it went
  out;
- **when you ask**: `hi app snapshot payments`.

The app keeps running. hi waits until no merge or release is half done,
pauses the lead, its memory, the dev box, and production for about a second while
restic copies the folder, and lets them go. A snapshot of an idle app adds
a few kilobytes: restic stores only what changed, encrypted.

```sh
hi app snapshots payments
```

```text
ID        TAKEN             WHY          SIZE      NEW
cfd8fa7c  2026-10-13 03:12  daily        226.2 MB  208.6 MB
2938aa9e  2026-10-14 03:40  daily        226.2 MB  30.1 KB
5d1e0b77  2026-10-14 11:02  before v4    226.3 MB  41.9 KB
```

To put the app back as it was, name a snapshot by its ID, `latest`, the
version it was taken before (`v4`), or a day (`2026-10-13`, its last):

```sh
hi app restore payments v4
```

hi says what it puts back and asks first. It stops the app, takes a
snapshot of how things are now, puts back the folder as the snapshot
has it, and starts the app again. That is the lead's memory, the work
records, the channel's log, the incidents, reviews, and brainstorms,
production's data, and `dev/`: the dev box is rewound too, its home, its
clone, the worktrees, and the agents' conversations. Work there since the
snapshot is only in the snapshot taken first. The code in `repo/` stays
as it is unless you add `--code`, and so do the app's settings
(`app.json`, `secrets.json`). The ops channel hears what happened, with the
snapshot that undoes it.

Snapshots live in `~/.local/share/hi/app-snapshots/<name>/`, outside the
app's folder; the key they are encrypted with is in the server's vault
(`hi/app/<name>/snapshots`). They stay when the app is removed, until
`hi app rm --purge`. hi keeps the last 7 days, 4 weeks, and 6 months, every
snapshot from the last week, and every snapshot taken before a release.
When a snapshot fails, the owners hear about it in the ops channel, and
`hi app status` says so until one works.

## Rollback

When a release goes wrong, production can go back to an earlier version
two ways:

- **The code alone** puts back v3's code and keeps production's data as
  it is. That's right when the new version is merely wrong.
- **The code and the data** puts back v3's code *and* production's data
  as v3 left it, from the snapshot taken when production moved on. That's
  for a release that damaged the data. What was entered since is set
  aside in a snapshot, and rolling forward the same way puts it back.

An owner rolls back on the [dev page](/guide/app/dev/#the-dev-page):
under Published versions, **Roll back to v3** for the code alone, or **…and its
data** for both. The click is the yes, logged with their name. The lead
can't roll back; it asks the owners when it thinks a release should be
undone. On the machine, an admin runs it directly:

```sh
hi app rollback payments v3              # asks first; code and data
hi app rollback payments v3 --code-only  # the code alone
```

Neither touches the lead's memory, the work records, or the channel's
log; that is `hi app restore`.

## Offsite copies

A copy on the same disk doesn't survive the disk. An admin gives the
server an S3-compatible bucket (Hetzner, Cloudflare R2, Backblaze B2, AWS,
and others) once, on the admin page's **Backups** or with:

```sh
hi server backups --bucket s3:https://s3.eu-central-003.backblazeb2.com/acme-backups
```

and every app's snapshots are copied there too, each app to
`<server>/apps/<app>/`, after its daily snapshot and before each release.
hi asks for the bucket's keys without echoing them. An app that must go
elsewhere gets a bucket of its own:

```sh
hi app backups payments --offsite s3:https://fsn1.your-objectstorage.com/acme-backups/payments
```

Add `--region` for a bucket outside `us-east-1` (hi reads it from a
Backblaze, Wasabi, or AWS host itself), and `--keep 14,8,12` to keep
more daily, weekly, and monthly snapshots. The bucket can only be read with
the snapshots' key, so keep a copy of it somewhere other than this machine:

```sh
hi app backups payments --show-key
```

After losing the machine, `hi app restore payments --from s3:https://…`
brings the app back on another one from the bucket alone (see
[After losing the machine](/guide/reference/vault/#after-losing-the-machine)).

## The app's data

An app box keeps what it must not lose in
`$HI_DATA_DIR` (`/data`). Production's is the app's `app/` folder, which
outlives every release and is in every snapshot. The app's own folder is a
fresh copy of the code at each release, so anything written there is
lost. The project's `AGENTS.md` tells the agents to keep data in
`$HI_DATA_DIR`.

Production owns the data, and Stage runs on a fork of it from the
last release, in `run/preview-base/` with its own writes in
`run/preview-data/`. [Stage and production data](/guide/app/data/)
shows how, step by step, with the commands.
