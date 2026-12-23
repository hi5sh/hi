# `hi watch`: a team watched from outside

Status: Approved (2026-10-22). Built: release 1 in v1.4.0, 2 in v1.5.0, 3 in v1.6.0, 4 in v1.7.0.
Mostly ended: since v2.6.34 the server watches nothing, and each app
watches itself ([hi_app_ops.md](hi_app_ops.md)). The rules live on there;
the server's side, `hi server watch`, is history.

Superseded (2026-10-29, v2.6.32 to v2.6.34) by
[hi_app_ops.md](hi_app_ops.md): the rules run on the team's own
machine, a dead team or machine is an outside heartbeat service's to
notice, and the server watches nothing. The rules, bills, and advisories
below are still how the team's watcher works; the server's side, the
pushes, and release 4 (keys, revoke, cut off) are gone. This spec stays
the record of what was built.

Dependencies: [hi_server.md](hi_server.md) (the server, its
Slack app, client reports, the audit log, the device key),
[hi_app.md](hi_app.md) (the broker, `__serve` under systemd),
[hi_app_jobs.md](hi_app_jobs.md) (incidents, which this
reuses), [hi_box.md](hi_box.md) (the egress proxy and its
network log), [hi_app_snapshots.md](hi_app_snapshots.md)
(releases and their snapshots), [hi_bun.md](hi_bun.md) (the
dependency review), [hi_net.md](hi_net.md) (NetBird).

## Goal

A team runs for weeks on one machine with nobody looking. hi already
notices a lot from inside: a job that stalls, production's app that
stops, a member's task that fails. All of that is noticed by the broker,
on the team's machine, in the team's own process. Three kinds of trouble
it can't see:

- **The machine itself.** A power cut, a full disk, a lost network, a
  broker in a restart loop. Nothing on the machine says so, because the
  thing that would say it is what stopped.
- **Its own compromise.** The lead reads any page people link (its
  allowlist is `*`), and an app box has the whole internet with no proxy.
  A lead talked into sending the project somewhere, or a dependency that
  phones home, leaves traces in logs on the same machine it controls.
- **Old code turning bad.** A package that was fine when it merged gets an
  advisory a month later. Nobody re-checks what production runs.

So:

- **Every team sends a heartbeat to its hi server.** The server notices
  when one stops, which is the only way to notice a machine that died.
- **Every release declares what it runs**, as a bill of materials
  (CycloneDX), kept with the release and sent to the server.
- **The server matches those bills against free advisory feeds every
  night** and opens an incident in the team when production runs
  something known to be vulnerable, most urgently something known to be
  exploited.
- **The server reads the team's network log and health as they arrive**,
  with plain rules, no model, and raises what looks wrong.
- **It can stop a team in steps**, from cutting its internet to pausing
  its boxes, and only the steps that can be undone happen without a
  person.
- **People hear about it outside the team's channel**, because the lead
  can post in that channel.

## What there is today

- The broker watches production's and the preview's jobs, production's
  app, and members' tasks, and opens incidents (`team_incidents.go`).
- Members' and the lead's boxes reach the internet only through the
  proxy, which logs one line per decision to `run/proxy/network.log`:
  time, `allow` or `deny`, host. It logs no sizes. The lead's box uses
  `--dns 127.0.0.1`, so it can't look names up around the proxy.
- An app box (preview, production) runs on its own network with full
  internet and no proxy. Nothing records where it connects.
- A task that changes a JavaScript project's packages gets a dependency
  review, and a newly trusted install script needs an owner's yes
  (`team_deps.go`). Nothing checks packages for known advisories, and
  nothing checks again after the merge.
- A connected client reports user, hostname, hi version, OS, and online
  to the server on every command, and a user timer sends a heartbeat
  every 5 minutes (hi_server.md §6). A team doesn't report anything.
- Snapshots go to a restic repository, and offsite when set. Nobody is
  told when the last one is old.
- The server can stop compute from Slack, with the audit log. It can't
  stop a team.

## Where the watcher runs

On the hi server, as part of `hi server`. Not in the team's broker, and
not on the team's machine:

- the broker is one of the things being watched, and a machine that died
  can't report its own death;
- a compromised team must not be able to change its own watcher, its
  rules, or its records;
- the server already has what this needs: a Slack app separate from the
  teams', approvers, the audit log, the device keys, and `/hi` commands.

### What it can and can't see

Two kinds of compromise, with different answers:

- **A box is compromised**: the lead talked into something, a member
  steered by a page it read, a package that phones home. The proxy, the
  broker, `__serve`, and the device key are outside every box, so the
  heartbeat, its network lines, and the obeying of a freeze stay honest.
  This is the case the rules are for, and freeze and pause answer it.
- **The machine is compromised**: whoever controls it holds the device
  key, so from then on it can send any heartbeat, any network lines, and
  ignore a freeze while saying it obeyed. What the server already has,
  the heartbeats and network lines sent before, stays as it was: the copy
  off the machine is a record of the past, not a guarantee of the future.
  Only steps that don't need the machine's help answer this: revoke and
  cut off.

A team whose machine isn't connected to a hi server has no watcher. `hi
team up` says so once, and `hi app status` says so on every run. (See
[Open questions](#open-questions).)

## The heartbeat

`hi team __serve` posts to the server every 60 seconds, signed with the
machine's device key (`hi connect`):

```json
{
  "team": "payments",
  "at": "2026-10-22T09:14:00Z",
  "hi": "v1.3.0",
  "production": "v14",
  "bom": "sha256:4be1…",
  "parts": {
    "broker": "up",
    "lead": "up",
    "gateway": { "state": "up", "last_event": "2026-10-22T09:13:41Z" },
    "proxy": "up",
    "production": { "state": "up", "restarts_24h": 0 },
    "memory": "up"
  },
  "serve_restarts_24h": 0,
  "disk": { "team": 0.41, "containers": 0.63, "inodes": 0.12 },
  "oom_kills_24h": 0,
  "snapshot": { "last": "2026-10-22T03:00:12Z", "offsite": "2026-10-22T03:01:40Z" },
  "incidents_open": 1,
  "spend_1h_usd": 0.42,
  "key_usage_1h_usd": 0.42,
  "network": { "from": 1832211, "lines": ["2026-10-22T09:13:02Z allow api.github.com", "…"] }
}
```

| Field | Meaning |
|---|---|
| `production`, `bom` | the version production runs, and the digest of its bill of materials |
| `parts` | each part's state; `gateway.last_event` is the last message of any kind on the gateway's Slack socket, Slack's pings included, so a gateway that lost its socket while its process lives is seen |
| `serve_restarts_24h` | how often systemd started `__serve` again; a loop shows here and nowhere else |
| `disk` | the share used of the team's folder's file system, podman's storage, and inodes |
| `oom_kills_24h` | from the team's cgroups' `memory.events` |
| `snapshot` | when the last snapshot, and the last offsite copy, finished |
| `spend_1h_usd` | model spend through the team's proxy in the last hour |
| `spend_prev_1h_usd` | the same, in the hour before (v2.6.321) |
| `spend_by` | the last hour's three most costly sources: who, via, model, dollars (v2.6.321) |
| `key_usage_1h_usd` | what OpenRouter says the team's key spent in the last hour (`GET /api/v1/key`, which the broker asks with the key it holds) |
| `network` | the network log's lines from byte offset `from`, at most 2,000 |

The heartbeat carries the network log so the server keeps a copy off the
team's machine (see [What it can and can't see](#what-it-can-and-cant-see)
for how far that goes). The server answers with the offset it has kept up
to, and the next heartbeat sends on from there: a heartbeat that wasn't
answered sends the same lines again, and the server keeps each offset
once. While more than 2,000 lines wait, as after an hour offline,
`__serve` sends every 5 seconds until it has caught up. A network log
that was rotated or shortened starts again from 0, and the server notes
it in the team's record.

The server's answer also says what it wants done (see
[Stopping a team](#stopping-a-team)), usually nothing.

### A heartbeat that stops

No heartbeat for 3 minutes is an incident on the server: posted in the
server's watch channel and pushed to the team's owners (see
[Who is told](#who-is-told)). The team's channel can't hear it: the team
is what stopped. When heartbeats come again the thread says for how long
they stopped and what `serve_restarts_24h` says about why.

A stop that was meant isn't an incident. When systemd stops `__serve`, it
sends one last heartbeat with `"stopping": "restart"`, or `"down"` for
`hi app down`. After a restart (`hi update --restart`, a reboot) the
server waits 10 minutes instead of 3 for the next one; after a down it
waits for `hi app up`. A machine that loses its power sends nothing,
and is an incident after 3 minutes as before.

### Watching the server

The server pings an outside dead-man's switch every minute:
healthchecks.io (free for 20 checks, or self-hosted, it is open source),
set with `hi server watch --deadman <url>`. When the server stops, that
service emails or pushes the admins. Without one, `hi server status`
warns that nobody would know the server is down.

The same service can check production's public address from outside
(`hi net expose` domains), which finds a broken DNS record or certificate
that every check from inside passes.

## Bills of materials

Each release declares what production runs, as a
[CycloneDX 1.6](https://cyclonedx.org/) JSON file. hi makes it on the
machine, from git and the images, without running project code, as
`team_deps.go` reads lockfiles today:

- **the images**: the team's base image, the app's, Hindsight's, by
  digest, with their OS packages (Syft, `hi install syft`);
- **the app's packages**, from its lockfiles (`bun.lock`, `uv.lock`,
  `go.sum`, `package-lock.json`, …), at the release's commit;
- **hi and the agents**: hi's version, and Claude Code's, Codex's, and
  Hermes' as the boxes have them, as purls;
- **skills and MCP servers** installed for the team's roles, each with its
  source and commit: they are code the agents run;
- **models and providers** the team calls (CycloneDX `services`), and the
  hosts in each box's allowlist.

It is kept as `boms/<version>.cdx.json` in the team's folder, beside the
release's snapshot, and sent to the server. The heartbeat's `bom` names
the one production runs, so the server always knows which bill to check.
A preview gets one too, with no advisory incidents: it is someone's work
in progress.

**What runs differs from what was declared.** Agents and apps install
things at run time. Once a week hi runs Syft against production's
running box and compares it with the release's bill. A package that
isn't declared is an incident in the team's channel: either the bill
missed it, or something installed it.

## Advisories

The server keeps a copy of these, refreshed every night, all free:

| Source | Used for |
|---|---|
| [OSV.dev](https://osv.dev) bulk data | matching: it gathers GitHub's advisories, PyPI, npm, Go, crates, RubyGems, Debian, Ubuntu, and Alpine, by package and version |
| [CISA KEV](https://www.cisa.gov/known-exploited-vulnerabilities-catalog) | which advisories are known to be exploited |
| [FIRST EPSS](https://www.first.org/epss/) | how likely each is to be exploited in the next 30 days |

NVD isn't used for matching: it names products, not packages, and has
fallen far behind since 2024. OSV already carries its CVSS scores.

Matching is `osv-scanner` (Apache-2.0, Go, reads CycloneDX, works
offline) run against every production bill, after each refresh and when a
new bill arrives. Each advisory that matches production gets one of:

| When | What happens |
|---|---|
| in KEV | an incident in the team's channel at once, and a push to the owners |
| EPSS ≥ 0.1, or critical, with a fixed version | an incident in the team's channel |
| anything else with a fixed version | the team's weekly report |
| no fixed version | the weekly report, once |

An advisory incident wakes the lead like any other, with the advisory,
the package, which part of the bill it came from, and the fixed version.
The lead proposes the upgrade and waits for a yes, as for any work. The
reviewer's brief for that task names the advisory.

**Not affected.** An owner can say a match doesn't apply, with why:

```sh
hi app advisory payments ignore GHSA-xxxx-xxxx-xxxx --because "we never parse untrusted YAML"
```

It is kept as a VEX statement in the team's folder and sent to the
server, which stops raising it for that package, and raises it again when
the advisory changes.

**Before the merge.** The dependency review runs the same match on the
task's new and updated packages, and the reviewer's brief lists what
matches. A package with a KEV advisory can't be merged without an
owner's yes, like a trusted install script.

## What else the server watches

Every rule is plain code on the server, with no model, like the jobs
watcher. Each opens at most one incident until it clears.

**Health**, from the heartbeat:

- a part not `up` for 3 heartbeats in a row;
- nothing from Slack, not even its pings, for 10 minutes
  (`gateway.last_event` counts every message on the gateway's socket,
  which Slack pings while it is open): a gateway whose process lives but
  whose socket is gone. The server doesn't read the team's channel;
- `serve_restarts_24h` over 3, or production restarting more than 3 times
  in an hour;
- any OOM kill;
- disk or inodes over 85%, or full within 3 days at the last week's rate;
- no snapshot in 26 hours, or no offsite copy in 26 hours when offsite is
  set;
- model spend through the proxy over three times the team's 7-day
  hourly average and over $5 in two hours in a row: a loop. One such
  hour is a run someone started, such as a batch of checks, which ends
  on its own (v2.6.321). The incident says who spent, how, and on which
  model, and that calls on a Claude or ChatGPT plan aren't in it;
- the key spending more than the proxy counted, by over $1 in an hour:
  someone uses the team's key outside hi. The key never enters a box, so
  that spend can't show in the proxy, only in OpenRouter's count.

**Network**, from the lead's and members' network logs:

- more than 20 denies from one box in 10 minutes (often a member, or the
  lead, being steered somewhere it shouldn't go);
- a raw IP address, or a host on the server's list of paste, file-drop,
  and tunnel services (`watch-hosts.txt`, one per line, with a starter list);
- more than 50 MB sent to one host in an hour, from any box, unless the
  host is the model provider's, GitHub, or the team's own S3 bucket;
- a host added to a box's allowlist.

For these lines to say how much was sent, the proxy logs a second line
when a tunnel closes, after the decision line, which stays as it is:

```text
2026-10-22T09:13:02Z allow api.github.com
2026-10-22T09:13:05Z closed api.github.com 1204 88231 3.1
```

(bytes up, bytes down, seconds).

**App boxes.** Production and the preview keep their full internet: an
app talks to databases, mail servers, and WebSockets, which a CONNECT
proxy can't carry, and a proxy set through `HTTP_PROXY` is ignored by
many libraries, so its log would be both partial and easy to go around.
Instead they get a resolver of their own (`--dns` to a small resolver in
the team's proxy box) that answers every name and logs it as
`<time> resolve <host>`. That changes nothing for any protocol, and shows
where production connects by name. What it misses: connections to raw IP
addresses and lookups over DNS-over-HTTPS, so it doesn't stop a
determined program, and it records no sizes. A host production hasn't
looked up in 30 days is in a weekly note in the admin page's Activity,
not an incident and not a Slack post: apps call new services all the
time, and the hosts that matter (watch-hosts.txt, big uploads) are
incidents of their own (v2.6.319).

## Stopping a team

From the gentlest step to the hardest:

| Step | How | Undo | Works on a compromised machine |
|---|---|---|---|
| **Freeze** | every box's allowlist is emptied, and the proxies reread it within a second; the app boxes' public addresses stop and the boxes are disconnected from their network, so nothing reaches them and they reach nothing; the broker starts no tasks | `unfreeze` restores the allowlists, the network, and the addresses, with the same links | no |
| **Pause** | `podman pause` on every box of the team, which keeps their memory for a look later | `unpause` | no |
| **Revoke** | the team's OpenRouter key is disabled through OpenRouter's API, when the server made the key | a new key | **yes** |
| **Cut off** | the machine's peer is disabled in NetBird | enable it again | **yes**, for the mesh |

Freeze and pause go to the team in the answer to its heartbeat, which
`__serve` carries out and confirms in the next one. That needs the
machine to be on and honest; revoke and cut off don't, which is why they
exist.

Freeze takes production's pages down until it is undone: that is the
point when production runs something being exploited, and it is why a
freeze always pushes the owners at once.

**What happens on its own.** Freeze, for a KEV advisory that matches
a package production runs, for malware (an OSV `MAL-` advisory) in the
app's packages, or for a burst of sends to a host on `watch-hosts.txt`.
Nothing else. A package only the app's build uses (devDependencies, and
no process in production's box runs from it) doesn't freeze the app
since v2.6.467, and an exploited one gets a security patch, made from
production's commit and checked by hi (v2.6.468). Since v2.6.469 hi
releases it, the freeze waits 60 minutes for it, and hi ends its own
freeze for the advisory once production has the fix:
[hi_app_security_patch.md](hi_app_security_patch.md). Pause,
revoke, and cut off need an admin, from the server's watch channel
(buttons on the incident), `/hi app freeze|pause|revoke|cutoff <team>`,
or `hi server team … ` on the server box when Slack is down. Every step
is in the audit log, and posted in the incident's thread and in the
team's channel.

The lead can't stop, unfreeze, or quiet its own watcher. It can read the
incident and say in the channel what it knows.

## Who is told

- **The team's channel**: health and advisory incidents the lead can do
  something about (a full disk, an upgrade), as now.
- **The server's watch channel** (`#hi-watch` by default): everything,
  including what the team's channel hears. The teams' bots aren't in it.
- **The team's owners, by push** (ntfy): a stopped heartbeat, a KEV
  advisory, anything that froze the team. Slack is where the team is; a
  push reaches a person when the team's Slack is the problem. Each team
  has a topic of its own on an ntfy server that needs a token to read
  (self-hosted, or a paid account), set with `hi server watch --ntfy
  <url> --ntfy-token <token>`; `hi server watch subscribe <team>` gives an
  owner the link for their team's topic. On a public ntfy server a
  topic's name is its only secret, so hi doesn't use one. A push says
  only the team, what happened in a line, and the incident's link: the
  detail stays on the server and in Slack.

## Commands

```text
hi server watch                    what every team's heartbeat says now, and open watch incidents
hi server watch --deadman <url>    the outside dead-man's switch the server pings
hi server watch --ntfy <url> --ntfy-token <token>   where owners' pushes go
hi server watch subscribe <team>   the link an owner opens to get the team's pushes
/hi teams                          the same in Slack
/hi app freeze|unfreeze|pause|unpause|revoke|cutoff <team>

hi app bom <name> [version]       production's bill of materials, or a release's
hi app advisories <name>          what matches production now, and what was ignored
hi app advisory <name> ignore <id> --because "<why>"
```

## Releases

1. **Heartbeat.** `__serve` sends it; the server shows it, opens
   incidents for a stopped one, pings the dead-man's switch, and pushes
   owners. Health rules, including the key's spend outside hi. This
   closes the largest blind spot by itself.
2. **Bills and advisories.** Bills at release, the nightly match, KEV and
   EPSS, advisory incidents, `ignore`, the check in the dependency review.
3. **Network rules and stopping.** The proxy's `closed` lines with
   sizes, the network rules, freeze and pause (with the app boxes), the
   app boxes' logging resolver, the weekly comparison of what runs with
   what was declared.
4. **Revoke and cut off**, once the server makes the teams' OpenRouter
   keys and holds a NetBird API token.

A model reading the incidents to say what they likely mean comes, if at
all, after these, and only reads.

## Tests

- A heartbeat signed with another device's key is refused; one from a
  team the machine doesn't own is refused.
- Three missed heartbeats open one incident and one push; heartbeats again
  close it with the time they stopped; `hi app down` opens none.
- The network lines a heartbeat carries are kept once, also when the
  heartbeat is retried; a backlog of 10,000 lines arrives whole, in
  order, at 2,000 a heartbeat.
- A `stopping: restart` heartbeat and 5 minutes of silence open nothing;
  10 minutes do. A `stopping: down` waits for `hi app up`.
- Key usage $2 over the proxy's spend in an hour opens one incident.
- A bill made from a fixture project names its lockfile's packages, the
  images' digests, hi's version, and its skills, and making it runs no
  project code.
- With a fixed OSV, KEV, and EPSS copy, a KEV match opens an incident
  and a push, a low one goes to the weekly report, an ignored one raises
  nothing until its advisory changes.
- A task adding a package with a KEV advisory can't be merged without an
  owner's yes.
- The proxy writes a `closed` line with sizes for a tunnel, and the
  decision line as before.
- Freeze empties every allowlist, disconnects the app boxes, stops their
  addresses, and the broker refuses a new task; unfreeze restores the
  allowlists, the network, and the same links exactly; both are in the
  audit log.
- An app box's lookups are logged as `resolve` lines, and a Postgres or
  SMTP connection from it works as before.
- A push carries no more than the team, a line, and a link.
- The lead's socket has no command that changes the watcher.

## Decisions

- **On the server, not the machine.** A watcher on the machine dies with
  it and can be changed by what compromised it. The server already has a
  separate Slack app, approvers, an audit log, and device keys.
- **Push, not poll.** The team sends heartbeats; the server needs no way
  into the team's machine, and silence is itself the signal.
- **No model decides.** The lead reads pages anyone links, and the logs
  carry what those pages said. A model that can freeze a team can be
  talked into freezing it, or into staying quiet. Rules decide, as for
  jobs.
- **Only what can be undone happens alone.** Freeze and pause lose
  nothing. A wrong freeze costs an hour; revoking a key or cutting a
  machine off costs more and needs a person.
- **CycloneDX, not SPDX.** It has fields for services, ML models, and
  VEX, which a team's bill needs, and osv-scanner and Dependency-Track
  read it.
- **OSV, not NVD, for matching.** OSV names packages and versions; NVD
  names products and is months behind. KEV and EPSS only rank.
- **No packet capture.** Traffic is TLS through CONNECT: a capture shows
  the host, which the proxy already logs, and the sizes, which it now
  logs too.
- **The network log leaves the machine.** A copy the team can't change
  after the fact is worth more than one more rule. It protects the past,
  not what a compromised machine sends from then on.
- **Freeze includes production's app.** The advisory that freezes on its
  own is about what production runs; a freeze that left the app box
  reachable would stop everything but the thing at risk.
- **A resolver, not a proxy, for app boxes.** It breaks no protocol. It
  misses raw IPs and DNS-over-HTTPS, and the spec says so rather than
  promise a log it can't keep.
- **People are told outside the team's channel** for what matters most,
  because the lead posts there.

## Open questions

- **Teams without a server.** Some teams may run on a machine never
  connected to a hi server. A watcher could run in a separate user on the
  same machine, which covers advisories and network rules but not a dead
  machine. Is that worth building, or should a team need a server?
- **Dependency-Track.** OWASP Dependency-Track does bills, matching,
  policies, and VEX as a service (Java and PostgreSQL). With many teams
  it may be worth running beside the server instead of osv-scanner.
- **Automatic freeze.** Now that freeze takes production's pages down, is
  freezing on its own, for the two cases above, what owners want, or
  should every step wait for an admin at first?
- **The server making OpenRouter keys.** Revoke needs the server to own
  each team's key (OpenRouter's provisioning keys). Today people paste
  a key into `hi app key`.
- **Other teams' channels.** Should the watch channel be per server, or
  per group of teams?

## Not in this

- Watching machines that run no team (`hi compute` instances, which the
  server already tracks, and workstations).
- Scanning the project's code for secrets or bugs; the reviewer does
  that.
- Intrusion detection inside the boxes (process or system-call tracing).
- Keeping logs other than the network log off the machine; the snapshots'
  offsite copy covers the rest a day late.

## As built (release 1, v1.4.0)

Code: `team_watch.go` (the team's side), `server_watch.go` (the
server's).

- **The heartbeat** goes to `POST /v1/watch/heartbeat` on the signed
  client API, every minute from `__serve`, every 5 seconds while more
  than 2,000 network lines wait. Each part is an object
  (`{"state": "up|down|off", "detail", ...}`); production's has
  `restarts_1h` and `restarts_24h`, counted from the team's "Production's
  app stopped" incidents. `serve_restarts_24h` comes from
  `run/serve-starts.log`, which `__serve` appends to when it starts.
  OOM kills are each team box's `oom_kill` in its cgroup's
  `memory.events`, as increases since the last heartbeat.
- **The network log** goes as `{"from", "to", "lines", "rotated"}`, whole
  lines only, and the answer's `network_kept` is where the next starts.
  A heartbeat from before the server's offset is skipped, one after it
  is kept with a line noting the gap. The server keeps it in
  `watch/teams/<team>/network.log`.
- **Spend through hi**: the app's models proxy writes each call's cost to
  `run/spend.log`, and the lead's proxy (which Hindsight's calls go
  through too) writes a `spend <usd>` line in the network log. The key's
  usage is `GET /api/v1/key`'s `usage`, sampled each heartbeat; both are
  summed over the same window, up to an hour from the oldest sample
  within it (`spend_window_minutes`). A team on this machine's shared
  key reports no key usage, since others spend on that key too.
- **The gateway** is read from Hermes' `gateway_state.json`, which it
  rewrites every few seconds: up when the gateway runs, its Slack
  platform says `connected`, and the file is under two minutes old. That
  replaces "every message on the socket, Slack's pings included", which
  hi can't see: the socket is a tunnel through the proxy. The lead's box
  can write that file, so a compromised lead could hide a dead gateway;
  the other parts are read from outside the boxes.
- **Stops**: a SIGTERM sends `"stopping": "restart"` before the lead
  stops; `hi app down` then sends `"down"`, which wins. After a restart
  the server waits 10 minutes, after a down until the next heartbeat,
  which also closes an incident a silence opened.
- **Who owns a team**: the first device that sends its heartbeat. A
  heartbeat for the same team from another device is refused until
  `hi server watch forget <team>`.
- **Incidents** are the server's own (`w-1`, `w-2`), in
  `watch/state.json`, one per rule and team until it clears, posted in
  `--channel` or else the approvals channel, with the closing in the
  thread, and in the audit log. Those the lead can act on come back in
  the heartbeat's answer as `tell`; the team opens a `watch` incident for
  each once and closes it when the server's is gone from the list. A
  key used outside hi is never told to the team.
- **Pushes** go only for a stopped heartbeat in this release, to
  `<ntfy>/hi-watch-<team>` with the token as a bearer. The spend rule
  waits for 24 hourly samples before it judges. The new team's first
  day has no snapshot rule.
- **The dead-man's switch** is a GET every minute from the server's
  30-second tick. `hi server watch` warns without one, and without
  pushes; there is no `hi server status`.
- `/hi teams` in Slack answers with the same text as `hi server watch`.
- The proxy's `closed` lines with sizes stay in release 3, with the
  network rules that read them.

## As built (release 2, v1.5.0)

Code: `team_bom.go` (bills, `hi app bom`, `advisories`, `advisory`),
`server_advisories.go` (OSV, KEV, EPSS, matching, the report), and the
dependency review in `team_deps.go`.

- **No Syft.** hi makes the bill itself, as CycloneDX 1.6: the app's
  `bun.lock`, `package-lock.json`, `uv.lock`, and `go.mod` at the
  release's commit; each image's OS packages from `dpkg-query`, run in
  the image with no network (by image ID, cached); the runtimes in it
  (node, bun, uv, python3); hi; Claude Code and Codex as npm packages,
  at the machine's versions; Hermes at the lead's version and commit;
  the lead's skills by name; and OpenRouter (with each role's model),
  Slack, and the lead's allowlist as services. Each matchable component
  carries `hi:osv:ecosystem`, `hi:osv:name`, and `hi:osv:version`: for
  an OS package, its source package, which is what Ubuntu's and
  Debian's advisories name. Skills record no source or commit yet: hi
  doesn't keep one for them.
- **Made after a release, within a minute**: the heartbeat makes the
  bill for production's version the first time it finds none, so a
  rollback and a release from before v1.5.0 get one too. It names it by
  digest, and the server answers `need_bom` until it has it (`POST
  /v1/watch/bom`, the file's bytes, checked against the digest). A
  preview's bill is made when asked (`hi app bom <team> preview`) and
  isn't matched.
- **OSV's API, not osv-scanner over bulk data.** The server asks
  `api.osv.dev` (`/v1/querybatch`, then `/v1/vulns/<id>`, 16 at a time,
  cached until an advisory's `modified` changes). That needs no second
  binary on the server and no bulk download, and gives the same
  database; what leaves the server is each package's ecosystem, name,
  and version. CISA's KEV feed is fetched once a day; FIRST's EPSS for
  the matched CVEs, once a day each.
- **Tiers** as specified; "critical" is GitHub's severity, or Ubuntu's or
  Debian's priority. An advisory incident is told to the team only for
  the app's own packages; an image's, the agents', and hi's go to the
  watch channel with what fixes them (for hi's base image: `hi app
  rebuild`, which builds it again with Ubuntu's current packages and
  restarts the team on it; since v2.6.10). The bill lists the image
  production's box runs, by ID, so an app still on the old image after
  a rebuild keeps the old image's advisories until it moves (since
  v2.6.131).
- **The kernel is the machine's** (since v2.6.128). A box runs on the
  machine's kernel, so an image's kernel packages (`linux-libc-dev`,
  headers) aren't matched; the bill lists the running kernel as part
  `machine` instead, and its incident tells the admin the machine itself
  needs `sudo apt full-upgrade` and a reboot, which someone with sudo
  there does, not `hi app rebuild`.
- **An image's advisories are counted, not listed.** On orbit's
  production (v17), the bill had 398 components (67 of the app's, 211 of
  the base image, 101 of the memory image) in 154 KB. OSV matched 3,195
  advisories: none in the app, 3,120 in the Ubuntu base image and 75 in
  Hindsight's, none of them exploited, likely, or critical with a fix.
  The first match took about two minutes, most of it fetching 3,194
  advisories once; a cached match, about as long, mostly EPSS. So a
  team's matched advisories are kept in `watch/teams/<team>/advisories.json`,
  not in `state.json`; the heartbeat's answer lists the team's own and
  the loud ones, and an image's rest as counts (`advisory_counts`); and
  the weekly report gives each image one line: how many, how many a
  newer package fixes, and how to build it again.
- **Ignoring**: `hi app advisory <team> ignore <id> --because` on the
  machine, which takes the advisory's `modified` from the server's last
  answer; kept in `advisories-ignored.json` and as CycloneDX VEX in
  `boms/vex.cdx.json`, sent with every heartbeat, applied at once, and
  void when the advisory changes. The lead can list
  (`hi app advisories`) but not ignore.
- **The dependency review** asks OSV directly from the team's machine for
  each package version a task adds or moves to, with KEV cached beside
  the teams. The reviewer's brief lists the advisories; a KEV one makes
  the merge ask for an owner's yes, recorded as the task's trust
  approval, as for an install script.

## As built (release 3, v1.6.0)

Code: `team_resolver.go`, `team_watch_stop.go`, `server_watch_network.go`,
and the proxy's lines in `box_proxy.go`.

- **The proxy** logs `closed <host> <bytes up> <bytes down> <seconds>`
  after a CONNECT tunnel or a plain request ends, and
  `allowlist-added <host>` when it rereads an allowlist that gained a
  host. The Slack token swap and the model injectors log no sizes; the
  model providers are exempt from the upload rule anyway.
- **The app's resolver** runs as a transient systemd service of its own,
  `hi-team-<name>-resolver` (Restart=always), started again by each
  `__serve` so it runs the current hi, and stopped by `hi app rm`. It
  listens on two ports on 127.0.0.1 chosen once (`run/resolver.json`),
  one per slot, so each name is logged as `resolve-production` or
  `resolve-preview` in `run/proxy/resolve.log`, and forwards each query,
  UDP or TCP, to the machine's first nameserver. An app box started
  from now on gets `--network pasta:-U,53:<port>,-T,53:<port>` and
  `--dns 127.0.0.1 --dns 169.254.1.1 --dns-option timeout:2 attempts:1`:
  pasta carries the box's port 53 to the resolver, and pasta's own DNS
  answers after two seconds when the resolver doesn't. Measured with
  hi's base image: a lookup took 55 ms, the published port and HTTPS
  worked as before; with no resolver, a lookup took 2.0 s. Only Podman
  has this; with Docker an app box looks up as before, unlogged. Boxes
  started before v1.6.0 get it at their next deploy.
- **More logs in the heartbeat**: `logs` beside `network` (the lead's,
  unchanged for a server from before), each with its name (`apps`,
  `box:<name>` for a member box that ran in the last day) and its own
  offset, answered in `logs_kept`; 2,000 lines in all per heartbeat.
  The server keeps them as `watch/teams/<team>/<name>.log`.
- **The rules** run as lines arrive, with no model, and each incident
  closes after a day without a repeat: more than 20 `blocked` lines
  from one log in 10 minutes; an `allowed` raw IP address; a host on
  `watch/watch-hosts.txt` (the server writes a starter list of paste,
  file-drop, tunnel, and request-catcher hosts, and reads it again when
  it changes), connected to or looked up; more than 50 MB up to one
  host in an hour, except OpenRouter, Anthropic, GitHub, and the
  snapshots' bucket (`exempt` in the heartbeat). `allowlist-added` is a
  note in the admin page's Activity, not an incident: an owner allowed
  the host (v2.6.319). A host production looks up that it hadn't in 30
  days goes in a weekly note in Activity, starting a week after its
  first lookup.
- **Freeze and pause** go in the heartbeat's answer as `do` (an ID, the
  action, who, why), until the team's next heartbeat says it did it
  (`stop.done`). Freeze writes the lead's allowlist down to `slack.com`,
  so the lead can say what happened (its model calls go through the
  proxy's injector, which no allowlist governs), empties each member
  box's, and pauses the app's boxes (`podman pause`), which keeps their
  links: nothing reaches them and they reach nothing. Pause pauses
  every container of the team and its member boxes. What was there is
  kept in `run/watch-stop.json` and put back exactly. While stopped, the
  broker starts no task, review, or deploy, and its own checks (jobs,
  answers, stops, workers) wait; the server doesn't count the team's
  parts as down.
- **What freezes on its own**: a burst to hosts on `watch-hosts.txt` (5
  connections or 1 MB in 10 minutes), and an advisory in KEV that
  matches the app's own packages. A KEV advisory in an image, an agent,
  or hi is an incident and a push, and waits for an admin: the app may
  never touch that package, and a freeze takes production's pages down.
  `hi server watch --auto-freeze off` makes both wait.
- **The weekly look** at production's box: the `node_modules` and `.venv`
  in the app's folder on the machine, and `dpkg-query` in the box,
  against the bill's npm, PyPI, and base image packages; a count and
  the first 30 go in the heartbeat as `undeclared`, an incident in the
  team's channel while there are any.
- `/hi app freeze|unfreeze|pause|unpause <team> <why>` in Slack, for
  approvers. Buttons on incidents aren't built.

## As built (release 4, v1.7.0)

Code: `server_watch_cutoff.go`, and `hi app key … --from-server` in
`team_watch_stop.go`.

- **The server's keys** are in `watch/keys.json` (0600): the OpenRouter
  provisioning key, the NetBird API token (and the management URL when
  it isn't the server's own NetBird's), and new team keys until their
  machine has them. `hi server watch --openrouter` and `--netbird` ask
  for them and check them before saving.
- **Keys**: `hi app key <team> openrouter --from-server` asks the server
  (`POST /v1/watch/key`, signed by the device that sends the team's
  heartbeats); it makes a key named after the team and machine, deletes
  the server-made one it replaces, keeps the hash, and returns the key
  once. The team saves it where it kept a pasted key; its proxies read
  it again for each call, so nothing restarts. A pasted key can't be
  revoked from the server, and `hi server watch` says so per team.
- **Revoke** sets the key `disabled` at OpenRouter. While revoked, the
  machine can't ask for a new one. **Rekey** makes a new key, deletes the
  old, and puts it in the next heartbeat's answer (`new_key`) until the
  team's heartbeat names its hash, then forgets it. An admin decides a
  machine is fit for a key again; the machine can't.
- **The team's machine** is the NetBird peer its heartbeats come from:
  the server notes the address each heartbeat arrives from.
- **Cut off**: where the account has peer approval
  (`settings.extra.peer_approval_enabled`), the peer is set
  `approval_required`; otherwise it leaves each of its groups but All,
  and the server names every enabled policy whose rules let All in,
  which still reaches it. On this team's NetBird account, read on
  2026-10-22, peer approval is off and the Default policy lets All reach
  All, so a cut off there would leave the machine reachable until one of
  those changes. **Reconnect** reverses exactly what was done.
- **No automatic step**: revoke, rekey, cut off, and reconnect are an
  admin's, from `hi server watch` or `/hi app …` for approvers. Each is
  in the audit log and the watch channel, and revoke and cut off push
  the owners.
- Not built: the server reading the key's usage at OpenRouter itself,
  which would make the "spent outside hi" rule hold on a compromised
  machine too; it still compares what the team reports.

## As built (v2.6.313): lockfiles hi reads, and what a bill can't see

An adopted Yarn project's production was reported as having 576
packages its bill didn't list: hi didn't read `yarn.lock`, so the bill
listed none of the app's packages, no advisory was matched against them,
and the weekly look counted every package in `node_modules`. Code:
`app_lockfiles.go`.

- **Lockfiles**: `bun.lock`, `package-lock.json`, `npm-shrinkwrap.json`,
  `yarn.lock` (Yarn 1, and 2 and later), `pnpm-lock.yaml` (5, 6, 9);
  `uv.lock`, `poetry.lock`, `pdm.lock`, `Pipfile.lock`, and
  `requirements*.txt` (and `requirements/*.txt`) lines pinned
  `name==version`; `go.mod`; `Cargo.lock`. Anywhere in the tree but
  `node_modules` and `.venv`. An alias is its real package; a workspace or
  folder isn't a package. The dependency review reads `yarn.lock` and
  `pnpm-lock.yaml` too.
- **What a bill can't see** goes in its metadata, one `hi:uncovered`
  property per ecosystem: a manifest (`package.json` with dependencies,
  `pyproject.toml` with dependencies, `setup.py`, `setup.cfg`, `Pipfile`,
  `Cargo.toml`) with no lockfile hi read for its ecosystem, or a
  requirements file's unpinned lines. Each lockfile read is a
  `hi:lockfile` property, with how many packages it pins.
- **Revision**: a bill names how hi made it (`hi:bom:revision`, now 2).
  One from an older revision is made again, so an update re-lists every
  production without a release.
- **The weekly look** walks the app's whole folder: every `node_modules`
  (a workspace's too) and every `site-packages` (`.venv`, `venv`, any
  folder). An ecosystem with packages there and none of the app's in the
  bill is one line in `undeclared.uncovered` ("npm: 543 packages in
  node_modules, and the bill lists none of the app's; …"), not a count of
  every package; the server makes it an incident of its own (rule
  `uncovered`), which says the fix is a lockfile in the project and that
  restarting production changes nothing. The look runs again at once
  when production's version or the bill's revision changes, once
  production's box runs the released commit; else weekly.
- **Adopting**: `hi app adopt`'s summary has a `lockfiles` line (what
  the bill will read, with counts) and a `not listed` line for each gap.
  The `hi-dev-survey` skill installs from the lockfile as it pins
  (`yarn install --immutable`, `npm ci`, `uv sync --frozen`, …) into the
  project's folder, commits a lockfile the project lacked, and pins each
  program its run target downloads by version and SHA-256.
- Not built: programs a run target downloads (a database server, a tool
  binary) aren't in the bill, and the weekly look doesn't see them;
  Gemfile.lock and composer.lock aren't read; Python installed outside
  the app's folder (the system's pip, Poetry's own venv folder) isn't
  seen.
