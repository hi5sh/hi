# Entrances and DNS views: more than one way to reach a machine's apps

Status: Approved (2026-12-11). Releases 1 and 2 built in v2.6.438, release 3 (the admin page) is not; see [As built (release 1)](#as-built-release-1) and [As built (release 2)](#as-built-release-2).

Dependencies: [hi_app_internal.md](hi_app_internal.md) (each
app's NetBird peer and its relays' sockets),
[hi_app_addresses.md](hi_app_addresses.md) (the names an app's
addresses have), [hi_net_domain_googleclouddns.md](hi_net_domain_googleclouddns.md)
(`hi net domain`: DNS providers, the wildcard certificate, several machines
on one domain), [hi_app_users.md](hi_app_users.md) (sign-in in
front of an app), [hi_people.md](hi_people.md) (sign-in by
email), [hi_admin.md](hi_admin.md) (the Network view).

## Goal

Today an app is reached in one way: through its own NetBird peer. People
need the VPN even when they sit next to the machine. Organisations set up
their networks in different ways, so hi must not have one fixed answer.
Some examples:

- People in the office reach the apps over the office network, without the
  VPN. People away from the office use the VPN, as today.
- A site has no VPN at all. The apps are only on the local network.
- The IT team runs its own reverse proxy and wants hi to answer plain http
  on one port behind it.
- Several hi machines share one domain, each with its own apps.

So hi gets two settings per machine, and one per app:

- **Entrances**: where the machine answers. The NetBird peers are one
  entrance; a listener on the machine's own address is another.
- **DNS views**: who gives which answer for an app's name. A DNS view is
  one place that holds records (public DNS, the NetBird network's DNS, the
  office DNS) and the entrance that its records point at.
- **For each app**: which entrances it is on.

With no new settings, hi works as today: one view, the domain's DNS,
pointing at the apps' peers.

## Words

| Word | Meaning |
|---|---|
| Entrance | A place where hi answers requests for the apps: `peer` (each app's NetBird peer, as today) or a listener on an address and port of the machine |
| Gate | What an entrance asks before it lets a request in: a sign-in, an allowed network, or nothing |
| DNS view | A set of records that one group of devices reads, and the entrance those records point at |
| Split DNS | The same name gives different answers in different views |

## Setups this must allow

Each row is a setup that hi must support through settings alone, with no
code for one organisation. Addresses are examples.

| Setup | Entrances | DNS views |
|---|---|---|
| A. Today | `peer` | public DNS → `peer` |
| B. Office LAN, public DNS has the LAN address | `peer`, `lan` on `10.0.0.10:443` | public DNS → `lan`; NetBird zone, by hand → `peer` |
| C. Office LAN, the office DNS has the LAN address | `peer`, `lan` | public DNS → `peer`; office DNS (RFC 2136, or by hand) → `lan` |
| D. LAN only, no VPN | `lan` | office DNS or public DNS → `lan` |
| E. The IT team's proxy in front | `proxy` on `10.0.0.10:8080`, plain http | kept by the IT team; hi prints what to ask for |
| F. Several machines | each machine its own `lan` | each machine writes only its own apps' records, in every view |

B was tested on one organisation's network on 2026-12-11; see
[Findings](#findings-2026-12-11).

## Entrances

```bash
hi net entrance add lan --listen 10.0.0.10:443
hi net entrance add lan --listen enp6s0:443          # the interface's address, as it changes
hi net entrance add proxy --listen 10.0.0.10:8080 --tls none --trust-proxy 10.0.0.5
hi net entrance list
hi net entrance rm lan
```

`peer` is always there and can't be removed. It is today's behaviour.

An entrance's settings:

- **`--listen <address>:<port>`**: an IP address or an interface name.
  hi never listens on all addresses (`0.0.0.0`) unless it is named.
- **`--tls`**:
  - `domain` (the default when the machine has `hi net domain`): the
    wildcard certificate hi already keeps.
  - `cert <fullchain> <key>`: a certificate the IT team gives, as in
    `hi app addresses --cert`.
  - `none`: plain http, for a proxy that ends TLS. Links then say https
    only if `--https` is set.

  With `domain` or `cert`, port 80 on the same address redirects to
  https, if hi may listen there.
- **`--gate`**: see [Gates](#gates).
- **`--allow <cidr,…>`**: only these networks may connect. The default is
  any, because the gate signs people in.
- **`--trust-proxy <address,…>`**: the addresses whose
  `X-Forwarded-For` and `X-Forwarded-Proto` hi believes. Without this,
  hi uses the address that connected.

**Ports under 1024.** hi runs without root. To listen on 443, an admin
gives one permission once. `hi net entrance add` checks for it first, and
if it is missing, it prints the command and says what it does:

```text
hi can't listen on port 443: this machine lets normal users listen only from port 1024 up.
Ask an admin to run (once):
  echo 'net.ipv4.ip_unprivileged_port_start=443' | sudo tee /etc/sysctl.d/60-hi-ports.conf
  sudo sysctl --system
Or listen on 8443, and ask your IT team to forward 443 to it.
```

### How an entrance works

- **It is a small service of its own**, `hi-entrance.service`, one per
  machine for all of the machine's entrances. Apps keep running when it
  stops. When it stops, people still reach the apps through their peers.
  It doesn't depend on hi server (see "A front door at the server" in
  [hi_net_domain_googleclouddns.md](hi_net_domain_googleclouddns.md)).
- **It sends each name to the app's relay.** It reads the name from TLS
  (SNI) and the `Host` header. It finds the app and the address in the same
  table that `appHTTPSHosts` uses. Then it passes the request to that
  address's socket, `appInternalSocket(app, address)`, the same socket the
  peer uses. A name it doesn't know gets a 421 and a short page, never
  another app.
- **It tells the relay which entrance the request came through**, in a
  header that it sets and that the relay accepts only on that socket.
  It also sends the visitor's address. The relay uses both for the gate
  and the request log. (On the peer, the visitor's address is lost in
  NetBird's userspace stack; here it is real.)
- **It follows changes without a restart**: new apps, removed apps, new
  names, a renewed certificate.

### Gates

On `peer`, NetBird's access rules decide who comes in. On any other
entrance those rules don't apply, so the entrance has its own gate:

| Gate | What happens | Default for |
|---|---|---|
| `signin` | Sign-in is always needed, as with `hi app users` on, even if the app has it off. The app's rule for who may sign in still applies. | every entrance except `peer` |
| `app` | The app's own `hi app users` setting decides, as on `peer` | — |
| `open` | No sign-in. Only with `--allow`, so an open entrance is always limited to named networks | — |

The dev page always asks for a person's own link or sign-in, on every
entrance, as today.

## DNS views

```bash
hi net dns list
hi net dns add public  --domain                         # the provider of hi net domain
hi net dns add vpn     --by-hand --netbird --check-with netbird
hi net dns add office  --provider rfc2136 --server 10.0.0.2 --key-file office.key
hi net dns add office  --by-hand                        # hi prints the records to ask the IT team for
hi net dns point public lan
hi net dns point vpn peer
hi net dns rm office
```

A view has:

- **Where its records are kept**:
  - `--domain`: the provider of `hi net domain` (Google Cloud DNS,
    Cloudflare, Route 53, Gandi, Hetzner, DigitalOcean, RFC 2136).
  - `--provider <kind>`: any of those kinds, with its own key, for a
    second server such as an office DNS. The key is kept in the vault.
  - `--by-hand`: hi writes nothing. `hi net dns show <view>` prints the
    records an admin or the IT team adds. With `--netbird`, it prints
    them in the words of NetBird's dashboard (DNS → Zones: zone,
    hostname, type, content, TTL), for a custom zone that an admin keeps
    there. hi doesn't use NetBird's API for DNS: an organisation may not
    give out a token with DNS rights.
  - `--check-with <resolver>` (by hand only): a DNS server that answers
    as the view does, so hi can see whether the records are in place.
    `--check-with netbird` is NetBird's resolver on the machine: hi finds
    it (on Linux, the DNS server NetBird gives its interface, the peer's
    own address). It sees the zone only if the machine's own peer is
    in one of the zone's groups, so `hi net dns show` says to add it.
    Without `--check-with`, an admin confirms that the records are there:
    `hi net dns done <view>`.
- **What its records point at**: an entrance. `peer` means each app's
  own NetBird address. Any other entrance means that entrance's address.

Rules:

- **A machine with `hi net domain` has the view `public`** (`--domain`,
  pointing at `peer`) from the start. That is today's behaviour, under a
  name.
- **hi writes only the names of its own apps' addresses that are on the
  view's entrance.** If an app isn't on `lan`, a view pointing at `lan`
  gets no record for it. A view that points at `peer` gets every app, as
  today.
- **Several machines**: in providers with TXT records, hi keeps the
  `hi machine=` mark beside each record, as `hi net domain` does now.
  Records kept by hand are the admin's: `hi net dns show` lists only
  this machine's apps, so each machine's admin adds its own.
- **The order of a change.** When an app goes onto `lan` and that moves a
  view's records away from `peer`, every view that still needs `peer`
  must have its record first (in setup B, the NetBird zone). hi writes
  the views it can write and reads them back. For a view kept by hand,
  it prints the records and waits: the app shows **Waiting for records
  in vpn**, with the records to add. When `--check-with` sees them, or an
  admin runs `hi net dns done vpn`, hi changes the view that moves. Taking
  an app off `lan` runs in the reverse order: hi moves the public record
  back to `peer` first, then says which records by hand can now be
  removed. Nobody loses the app between the two steps.
- **The certificate** still comes from DNS-01 in the `--domain` view. A
  view that points at a private address doesn't change that.
- **hi's own checks don't use the machine's resolver.** They ask each
  view's provider, or its `--check-with` server, directly, and connect to each entrance by its
  address. The machine may itself be in a view that gives the other
  answer.

## For each app

```bash
hi app entrances demo                       # where demo is reachable, per address, with the names and views
hi app entrances demo lan on                # production and Stage
hi app entrances demo lan on --dev          # also the dev page
hi app entrances demo lan off
```

- `peer` stays on for every app. It is how the lead's links, the dev
  boxes, and NetBird users reach the app today.
- **The default for a new app** is a machine setting:
  `hi net entrance default lan on`. It starts off, so nothing changes
  until an admin chooses.
- **The dev page** is off on other entrances by default. On `peer` the
  network's rules can keep people off its port. A listener can't do that.
- The app's links (DMs, the dev page, the address file, sign-in return
  addresses) don't change: the names are the same in every view.

## The admin page

The Network view gets two lists:

- **Entrances**: each one's address, port, TLS, gate, allowed networks,
  whether it answers, and how many requests it handled today.
- **DNS views**: each one's place, what it points at, and for each app
  the record it should have, with what the provider (or the
  `--check-with` server) gives now. For a view kept by hand, the records
  to add, in a block to copy.
  An entry that differs shows **Fix**.

Each app's page shows its entrances, with an on/off switch for each.
Changing one is logged with the admin's name. Adding entrances and views
stays a command, because it needs keys and ports.

## Limits to tell people

These go in `hi net dns show` and in the guide:

- **A view only works on the devices that read it.** In setup B, a VPN
  user's device must use NetBird's DNS. Devices where NetBird's DNS is
  turned off (`--disable-dns`, or a group under "Disable DNS management"),
  Android with Private DNS on, and browsers with their own DNS-over-HTTPS
  server get the public answer. Away from the office, that answer fails.
- **Some DNS servers drop public answers that point at private
  addresses** (protection against DNS rebinding). Before setup B, test
  from a device on the office network:
  `nslookup 10.1.2.3.nip.io` should give `10.1.2.3`.
- **On Windows, `nslookup` asks one server directly** and skips the rules
  that NetBird sets up for its domains. Use `Resolve-DnsName`, which
  follows the same rules as the browser.
- **A public record with a private address** shows the machine's LAN
  address to anyone. The app names are public already.

## Findings (2026-12-11)

Setup B was tested by hand on one organisation's network, before any
code:

- The office firewall passed public answers with `10.x` addresses through,
  both from its DNS servers and from public resolvers. It replaced answers
  for a blocked domain category with its own block page. That was a
  category block, not rebinding protection.
- A NetBird custom zone for the apps' domain, sent to one group, answered
  that group's peers ahead of public DNS (`aa` flag, from NetBird's own
  resolver). Names in the domain that the zone didn't hold still
  resolved from public DNS. The zone doesn't hide the rest of the domain.
- The zone's answer was used on Linux (systemd-resolved), macOS, and
  Windows (`Resolve-DnsName`). Android wasn't tested.
- Office networks on other subnets reached the server's subnet through a
  router.

## Releases

1. **Entrances**: `hi net entrance`, `hi-entrance.service`, routing by
   name to the relays' sockets, the `signin`, `app`, and `open` gates,
   `--allow`, `--trust-proxy`, the port check. `hi app entrances`. DNS stays
   by hand: `hi app entrances` prints the records to ask for.
2. **DNS views**: `hi net dns` with `--domain`, `--provider`, and
   `--by-hand` (with `--netbird` and `--check-with`), the order of a
   change with its wait for records by hand, and the checks.
3. **The admin page**: the two lists, the switches, **Fix**, and the
   records to add by hand.

Later, if an organisation wants it: NetBird zones written through
NetBird's API, with a token that has DNS rights.

### As built (release 1)

What release 1 does differently from the plan above:

- **Two gates, not three.** `open` is `app` with `--allow`: `--gate app`
  needs `--allow`, so an entrance without a sign-in is always limited to
  named networks. An app with no sign-in of its own then answers
  without one; an app with `hi app users` on asks, as on its peer.
- **`--tls cert` is not built.** `domain` (the default; it needs
  `hi net domain`) and `none` are. Without the machine's domain,
  `hi net entrance add` asks for `--tls none` or the domain first.
- **A socket of the app's own for the entrances**, not the peer's:
  `<app's service folder>-entrance/http.sock`. No box and no peer mounts
  that folder, so the app's service believes the headers the entrances'
  service sets there (`X-Hi-Entrance`, `-Address`, `-Gate`, `-Client`,
  `-Proto`) and removes them everywhere else. It checks the app is on
  that entrance at that address itself, and has its relays for each gate.
- **Who signs in on a `signin` entrance** when the app has no rule of its
  own: the Slack workspace's members, not its guests
  (`appUsersRuleIn`). The peer still asks only by the app's own rule.
- **Names**: each address's name from the IT team, the one host name for
  production, or the machine's domain names (with `-preview` beside
  `-stage`). Two apps with one name on one entrance: the first by name
  keeps it.
- **Changes**: the apps on each entrance are read every 10 seconds, the
  certificate every minute; adding or removing an entrance restarts
  `hi-entrance.service`. `hi update --restart` restarts it too.
- **Port 80** sends people on to https only for an entrance on port 443,
  and only where users may listen on 80.

### As built (release 2)

- **The machine domain's view leads the other names to the peers.** A
  view that points at an entrance has no record for an app that isn't
  on it, except the domain's view: there such names lead to the app's
  peer, as before views. That keeps today's public names for apps not
  on the entrance, and for dev pages without `--dev`. It also helps VPN
  users whose devices don't ask NetBird's DNS. So taking an app off an
  entrance moves its public names back to the peer at once.
- **Each app's service writes its records** in the views hi writes,
  every minute: `--provider` views first, then the domain's. Before it
  moves a name away from the peer, every other view that leads that name
  to the peer must have it. A `--provider` view has it once hi wrote it.
  A view kept by hand has it once `--check-with` answers with it, or an
  admin ran `hi net dns done`. Until then the name stays at the peer,
  and the app's `dns-wait` file names the views, which `hi net dns`,
  `hi net dns show`, and `hi app entrances` show.
- **A check takes only the server's own answer** (the `aa` flag). NetBird's
  resolver passes names its zones don't have on to public DNS, and so it
  does for a zone the machine's peer doesn't get. Before a name moves,
  public DNS still has the peer's address, so that answer would look like
  the record is there. Found on the first machine (v2.6.439).
- **A name that moved stays** while the check can't answer, so a resolver
  that fails for a minute doesn't move names back and forth.
- **`--check-with netbird`** finds the resolver as the DNS server
  systemd-resolved has for the interface with a NetBird address
  (100.64.0.0/10), or that address on port 53. A machine that isn't on
  NetBird itself can't use it: `hi net dns done` instead.
- **`hi net dns done <view> <app>...`** vouches for only these apps'
  records and keeps the rest of the list. The first machine's own peer
  stays out of the NetBird zone, so hi can't check it there, and
  `hi net dns done <view>` alone would vouch for every app's records,
  most of which nobody added (v2.6.440).
- **`--zone`** with `--by-hand` names the zone the admin keeps (NetBird's
  zone), so `show` gives each name relative to it.
- **Views are kept** in the apps' settings (`dns_views`); a `--provider`
  view's token in the vault (`hi/machine/dns-<view>`). `hi net dns rm`
  of a `--provider` view takes this machine's records out of it.
- **An entrance a view leads to** can't be removed until the view points
  elsewhere. A view can't point at an entrance behind a proxy
  (`--tls none`) or one that listens on every address.
- **Not built**: the default entrance for new apps (`hi net entrance
  default`).

## Tests

- Routing: each name reaches its app's address; an unknown name gets 421;
  a name of a removed app stops at once; SNI and `Host` that disagree are
  refused.
- Gates: `signin` asks for a sign-in even when the app's `hi app users`
  is off; `app` follows it; `open` without `--allow` is refused.
  `--allow` closes the connection for other networks. The relay ignores
  the entrance header on any socket but the entrance's own.
- `--trust-proxy`: `X-Forwarded-For` is used only from the named
  addresses.
- The port check prints the admin's command when 443 isn't allowed, and
  doesn't touch the system.
- Views: records written only for the apps on the view's entrance; the
  order of a change (a view that keeps `peer` is written and read back
  first); a name with another machine's mark is refused.
- By hand: the public record doesn't move while a `--check-with` server
  gives the old answer or nothing, or until `hi net dns done`; taking an
  app off moves the public record back first, then lists the records to
  remove; `--netbird` prints the dashboard's fields.
- Setup A with no new settings behaves exactly as before.
- Stopping `hi-entrance.service` leaves the apps running and reachable on
  their peers.

## Considered and rejected

- **A LAN address for each container** (macvlan or ipvlan). It needs
  root, because rootless containers can't attach to the machine's network
  card. The IT team would also hand out an address for every app. The
  machine can't reach its own macvlan containers without extra setup, and
  switches may refuse more than one network hardware address on a port.
- **One wildcard record** (`*.corp.example` → one machine). It can't serve
  several machines, and it catches every other name in the domain.
- **The VPN routes the LAN** (a NetBird network route to the office
  subnet, and public DNS with the LAN address for everyone). Every VPN
  user would then reach the whole LAN, or a NetBird resource per machine.
  NetBird's rules can't tell apps on one address apart. It puts more on
  NetBird, not less.
- **Traefik or Caddy as the entrance.** For the same reasons as in
  [hi_net_domain_googleclouddns.md](hi_net_domain_googleclouddns.md):
  hi already has the certificate, the routing table, and the relays.

## Questions

- Should `signin` let in an app's people whose sign-in is only by Slack,
  or must the entrance also offer email sign-in? (Both exist; this asks
  which the sign-in page shows first.)
- How do apps on the same machine call each other when a view gives them
  the LAN address and the gate asks for a sign-in? One option: requests
  from the machine's own address skip the gate.
- IPv6: an AAAA record and a listener on an IPv6 address, from the start,
  or later?
- Which groups should a NetBird zone kept by hand be sent to? The
  people who use the apps, and the machine's own peer for
  `--check-with`. `hi net dns show` could name the groups from the apps'
  access policies, if hi can read them.
