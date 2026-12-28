# `hi app users`: the app knows who is signed in

Status: Approved (2026-11-29), built in v2.6.297; v2.6.298 put hi's own
paths behind it and added signing out; v2.6.299 the dev page's Sign-in
panel; v2.6.300 a rule for each address, and anyone in the workspace;
v2.6.301 took away the rule for chosen Slack user groups.

Dependencies: [hi_app_helper_signin.md](hi_app_helper_signin.md) (a
person's own link and key, from `/hi` in Slack), [hi_people.md](hi_people.md)
(people by email, signing in by email), [hi_app_internal.md](hi_app_internal.md)
(the internal relays in front of production and Stage),
[hi_app_sso.md](hi_app_sso.md) (its Later item "the person, for the app").

## Goal

Apps need to know who uses them: to show their name, keep
what they did, and decide what they may do. Until the organisation's own
sign-in (Keycloak) is in place, they had none. NetBird's reverse proxy
sent `X-NetBird-User` for a while, but the apps no longer go through it,
and building on NetBird would tie the apps to it.

hi already signs people in: `/hi <app>` in Slack sends a person their own
link, and the sign-in pages send one by Slack or email. Until now the key
in that link reached only hi's own pages (`/__hi/`). With `hi app users`
on, it signs people in to the app itself, and hi tells the app who they
are.

## What people see

- Someone opens production or Stage without a sign-in. hi shows **Sign in
  to <app>**: they type their work email and get a link and a code in a
  Slack DM, or by email. Or they type `/hi <app>` in Slack and get their
  links in a DM.
- The link signs them in for 14 days, as the links do now. They land on
  the page they asked for.
- `/__hi/sign-out` (a link or a button in the app) signs this browser
  out and shows the sign-in page. Other devices, and the links in the
  person's DM, keep working. A page on another site can't sign someone
  out.
- Someone the app doesn't let in gets nothing sent ("If … may sign in
  here, a link is on its way"), and `/hi <app>` tells them to ask the
  owners.

## Who may sign in

Stage and production each have a rule of their own, one of:

| Rule | Who gets in |
|---|---|
| `off` | No sign-in: everyone who can reach the address, and the app isn't told who they are |
| `team` | Owners, developers, and contributors |
| `channel` | They, and the members of the app's Slack channel |
| `chosen` | They, and the people and Slack user groups chosen by name (hi 2.6.511) |
| `workspace` | They, and anyone in the app's Slack workspace, but its guests |

So Stage can be the team's alone while production is the whole
workspace's. The people with a level can always sign in where there is a
rule. `/hi <app>` and the sign-in page send someone without a level the
links of the addresses whose rule lets them in.

hi checks again while people use the app: what Slack says about the
channel, a person's account, and their groups is at most 5 minutes old,
and a key's person at most 30 seconds. Someone who leaves the channel or
the workspace, or loses their level, is out within minutes, link or not. Someone let in by the channel
or the workspace must also have an active Slack account: Slack can list a
deactivated person in a channel. hi lists the channel's member IDs alone
and asks about the one person signing in, so a big channel doesn't hit
Slack's limits. While Slack doesn't answer, hi goes on with what it said
last for up to an hour; after that, only the people with a level get in
until it answers.

The app knows people by their email, so someone hi has no email for
(the Slack app lacks `users:read.email`, and the machine doesn't know
them) isn't let in, and the service's log says why.

`chosen` keeps a person's Slack member ID and a group's handle. A person who
joins the group gets in within minutes, and one who leaves it is out. A group
that gets another handle lets nobody in until it is chosen again. A Slack
guest who was chosen gets in: somebody meant them. Everyone chosen must be in
the app's Slack workspace.

People who sign in only as users (no level) aren't added to the machine's
People list; that list stays the people with a level.

## What the app gets

On every request that reaches the app, the relay sets:

| Header | Value |
|---|---|
| `X-Hi-Email` | their email, lowercase |
| `X-Hi-Name` | their name, URL-encoded UTF-8 |
| `X-Hi-Groups` | their Slack user groups' handles, comma-separated, or empty |
| `X-Hi-Level` | `owner`, `developer`, `contributor`, or `user` |

The groups need the Slack app's `usergroups:read` scope (hi 2.6.306): both
manifests ask for it, and a Slack app made before then lists it among
the scopes it lacks until someone adds it and reinstalls. Without it,
`X-Hi-Groups` is empty.

The relay removes these headers from every request it gets, on every
relay, sign-in on or not, so only it sets them. The app's ports listen on
127.0.0.1 only, so nothing on the network reaches the app without the
relay. The app never sees the key or its cookie.

A request without a sign-in never reaches the app, nor hi's own paths
there (the helper, `/docs/`, `/llms.txt`): a page load (or a page in the
dev page's Preview, which may frame the sign-in page) is sent to
`/__hi/sign-in?next=<page>`, and anything else gets 401 with
`X-Hi-Sign-In: /__hi/sign-in`. Only the sign-in's own paths answer
without one: its page, `/__hi/sign-out`, and the link by Slack or email.
`next` is a page of the same address, never the sign-in's, and the key
the sign-in made is never replaced by one in `next`.

## How it works

- `team.json` has `users`: `{"preview": {"who": "team"}, "production":
  {"who": "workspace"}}`; no rule for an address is
  no sign-in there, and no `users` none anywhere. hi 2.6.297 to 2.6.299
  kept one rule for both (`{"channel": true}`); hi reads it as that rule
  on both addresses. A `groups` rule (hi 2.6.300) reads as `team`. The
  relay reads it again when it changes, so a change applies from the
  next request.
- A link's `hi_user` key goes, as before, into a cookie for each of hi's
  routes (SameSite=Strict), and now also into `hi_app` for the whole
  address (HttpOnly, SameSite=Lax, so a link from Slack opens signed in;
  Secure on https). Only the internal relays set `hi_app`.
- The relay asks the service who a key is: the key must be one hi made and
  not ended (`people.json`), and its person must still be let in (above).
  The email comes from the machine's people, else from Slack
  (`users:read.email`).
- The sign-in page, `/__hi/sign-out`, `/__hi/api/email`,
  `/__hi/api/email/code`, and `/__hi/email` are served with the helper
  off too. hi's routes know a person by the app's cookie as well as by
  their own.
- The email and Slack sign-in, and `/hi`, let in the app's users as well
  as the people with a level. Their DM says the links sign them in; it
  has no Report and no dev page.
- `hi dev web` says when sign-in is on, and the hi-dev-web skill tells the
  agents how the app reads the headers.

## On the dev page

**Sign-in**, the shield in the left panel, the owners' (a developer gets
403, as for Users), hidden in Vibe mode until someone shows it:

- **Stage** and **Production**, each with one choice of five, as radio
  buttons: No sign-in; Owners, developers, and contributors; Members of
  the app's Slack channel; People and Slack groups you choose; Anyone in
  the app's Slack workspace. The fourth has a field that finds people and
  groups by a part of a name.
- Turning sign-in on or off for an address asks first; the rest applies
  at once. The app's ops channel hears each change.

## Commands

```text
hi app users <app>                                    each address's rule
hi app users <app> stage|production|both off|team|channel|workspace
hi app users <app> stage|production|both chosen @sales,ann@example.com
```

## Not in this release

- **Public addresses** (`hi net expose`, a process of its own) keep their
  link key and send no `X-Hi-*` headers. `on` says so when the app has
  one.
- **The admin page** doesn't show or change the setting yet.
- **Scripts calling the app's API** without a browser: they need tokens
  of their own, later.
- **The organisation's sign-in** (Keycloak, through `hi app sso`) can
  later fill the same headers, so apps don't change when it comes.

## Not chosen

- **A rule for Slack user groups alone** (hi 2.6.300). The owners took it
  away: the channel and the workspace were enough to say who gets in. On
  2026-12-28 the owner wanted Promote in the chat to ask which people, group
  or team need the app, so `chosen` came, for groups and people alike. A
  `groups` rule kept from then still reads as `team`.

- **NetBird's identity** (`X-NetBird-User` from its reverse proxy, or
  looking up a device's NetBird address). The proxy is no longer in front
  of the apps; inside the team's peer, NetBird's userspace mode hands hi
  every connection from 127.0.0.1, so hi can't see the device; and it
  would tie who-is-who to NetBird.
- **Slack's own "Sign in with Slack"** (OpenID Connect): one click, but
  every app address must be registered with the Slack app, which hi's
  links don't need.
