---
title: NetBird network
description: Enroll a machine in the hi5 NetBird network with a setup key that never lands in shell history, and manage the connection afterwards.
---

[NetBird](https://netbird.io) connects hi5 machines in a private network.
`hi net` enrolls a machine without exposing the setup key: it never appears in
shell history, process lists, or output.

`hi install` installs NetBird first; `hi net` says so if it is missing.

## Enroll a machine

```sh
hi net
```

1. Paste the setup key when asked. Nothing is shown as you type.
2. Choose the machine's name in the network. Press Enter to use its hostname.

`hi` writes the key to a temporary file only you can read, runs
`netbird up --setup-key-file … --hostname …`, and deletes the file whether
enrollment succeeds, fails, or is interrupted.

> The old form `hi net <setup-key>` is refused, because it would put the key
> in your shell history.
{: .warning}

## Enroll from a script

Provide the key through a protected file or an environment variable:

```sh
chmod 600 netbird-key.txt
hi net --setup-key-file netbird-key.txt

HI_NETBIRD_SETUP_KEY="$KEY_FROM_YOUR_SECRET_STORE" hi net
```

`hi` refuses a key file that other users can read.

## Manage the connection

```sh
hi net status       # netbird status, unchanged
hi net down         # disconnect
hi net reconnect    # disconnect and reconnect with the stored enrollment
```

`reconnect` does not need the setup key again.

Which ports hi serves on NetBird, and the policies to ask for:
[Networking](/guide/reference/network/).

## A domain for the apps' addresses

[hi apps](/guide/app/) on this machine put their addresses and dev pages on
plain http at the app peer's NetBird name. `hi net domain` gives them
https names under a domain of yours instead, such as `dev.example.com`,
with a certificate browsers trust:

```sh
hi net domain dev.example.com --dns gandi   # asks for the provider's token, then an email
hi net domain                               # what's set
hi net domain --email ops@example.com       # where Let's Encrypt writes about the certificate
hi net domain --unset                       # back to plain http
```

Each app's production is then on `https://<app>.dev.example.com/`, its
Stage on `<app>-stage` (`<app>-preview`, its old name, still works for
now), and its dev page on `<app>-dev`. hi keeps
those names in the domain's DNS, pointing at the app's NetBird address,
so only the network reaches them (an app on an
[entrance](/guide/app/dev/#on-the-office-network-without-the-vpn) can have
its names lead there instead), and gets one wildcard certificate from
Let's Encrypt by proving the domain with a TXT record. `--dns` takes
`gandi`, `cloudflare`, `route53`, `hetzner`, `digitalocean`, `rfc2136`
(a DNS server of your own), or `googleclouddns` (Google Cloud DNS, with
`--key-file <key.json>`: a service account's key with DNS Administrator
on the zone; hi keeps it and you can delete the file); `--zone` names the zone when it isn't the
domain's registered part. hi checks that the token can read the zone
before it keeps it, in the server's [vault](/guide/reference/vault/), or
on a machine without one in `~/.local/share/hi/domain.json`, which only you
can read.

Several machines can share one domain. Beside each name, hi puts a TXT
record that names the machine (`hi machine=ws1 id=…`). hi refuses a name
that another machine's mark has, or that a record hi didn't make points
somewhere else. Each app's Network view says which machine has the name.
That app stays on its NetBird name until the name is free: rename the
app on one of the machines.

An app that moves to another machine (`hi app move`) takes its names
along: the new machine's marks take the old one's place. An app moved
by an hi from before v2.6.440 leaves them with the old machine. Once it
no longer runs there, run `hi net domain take <app>...` on the new
machine. The admin page's name goes along with a restored server
(`hi server restore`), from v2.6.441; from before that, run
`hi net domain take --admin-page`.

In NetBird's Access Control, let people reach the apps' peers on TCP 443
as well. See [The addresses on https](/guide/app/dev/#the-addresses-on-https).

## Share a service

To put a service on this machine on a temporary public address through
NetBird, see [Share a local service](/guide/workstation/expose/).
