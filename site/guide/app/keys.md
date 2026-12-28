---
title: Keys and settings
description: "Give a hi app its own OpenRouter key, its Claude and ChatGPT sign-ins, new Slack tokens, and the app's settings on the machine or the dev page, so no key is ever pasted into Slack or the code."
---

Nobody pastes a key into Slack: what the lead is given ends up in its
memory and in tasks, and what an agent is given ends up in the code,
where every copy of the project can read it. Keys go to the app on the
machine, or on the dev page, instead.

**Models.** The app calls OpenRouter's API at `$OPENROUTER_BASE_URL` with
`$OPENROUTER_API_KEY`, on Stage and in production. That key is a
placeholder: the call goes through a socket to hi's app service on the
machine, which puts the app's real key on it. The lead's own model calls
take the same key, through its proxy. Give the app a key of its own, or
change it, at any time; it applies to the next call:

```sh
hi app key payments openrouter            # asked for; it shows as *
hi app key payments openrouter --unset    # this machine's key again
```

**The org's own models.** When the server's admins add a model server
the org runs (an endpoint, as a DGX farm, in Server → Models or with
`hi server endpoint`), its models are at the same address, named
`<endpoint>/<model>` (`dgx/qwen4-35b-a3b`), at no cost. They come first
in `GET $OPENROUTER_BASE_URL/models`, each with its limits. hi puts the
endpoint's key on the call, and sends it to the OpenRouter model it is
when the endpoint is down. The dev box reaches only these, at
`$HI_MODELS_URL`, to try a prompt before the app sends thousands.

Instead of a key you paste, the app can use a
[shared key](/guide/reference/vault/#shared-keys) from the vault
(`--from shared/<name>`): one key several apps use, changed in one place.
Its Claude members can too, for their token:

```sh
hi app signin payments claude --from shared/claude
```

The setup wizard and the app's **Agents** on the admin page offer the
server's shared keys for both, and make a new one in place.

**The lead on a ChatGPT plan.** The lead can run on a ChatGPT plan the
company already pays for, instead of OpenRouter by the token. `hi app new`
asks who pays for it; for an app that exists:

```sh
hi app signin payments chatgpt                  # a code to type on any device
hi app member payments lead --provider chatgpt  # the plan's best model
hi app member payments lead --provider chatgpt --model gpt-6-luna
hi app member payments lead --model gpt-sol-latest  # the newest Sol, always
```

The sign-in is the app's own, apart from Codex's on the machine, so
neither ever spends the other's single-use refresh token. Only the app's
service refreshes it, and no box holds it: the app's proxy puts the
token on the lead's calls to ChatGPT. `hi app signin payments chatgpt
--machine` uses the machine's sign-in (Codex's) instead. Codex renews it,
and so does hi, three days before it runs out.

When ChatGPT refuses the lead (the sign-in stopped working, or the plan
reached its usage limit), the lead carries on with the same model on
OpenRouter, billed per token. The server's ops channel hears it once, with
the apps on that sign-in and what to do. It goes back to ChatGPT on its own when it can. `hi app status` shows
a role on its fallback. A model the plan has and OpenRouter hasn't gets a
fallback of your choice: `--fallback <model on OpenRouter>`. The lead's
memory (Hindsight) uses OpenRouter, with the model set in Server → Models
on the admin page (`z-ai/glm-5.3-flash` by default), unless app.json names
one (`"memory_model": "google/gemini-3.8-flash"`); the helper's answers use
the lead's model, through OpenRouter.
hi counts what each of these calls cost from OpenRouter's answer, asking
for it when the caller didn't.

**Claude Code or Codex on OpenRouter.** The coder and the reviewer run on a
plan unless you say otherwise. To pay for each call instead, with no plan
at all:

```sh
hi app member payments coder --provider openrouter --model anthropic/claude-sonnet-5.6
hi app member payments coder --provider claude      # back to the plan
```

The same choice is **Who pays**, on the app's **Agents** on the admin page
and in the form for a new app.

**Claude Code on the app's Claude plan.** Claude Code in the dev box,
and the app's Claude members in a deep review, run on this machine's
Claude sign-in unless the app has a token of its own, from
`claude setup-token` signed in to the account that pays (it lasts a year).
`hi app new` asks for it; for an app that exists:

```sh
hi app signin payments claude             # asked for; it shows as *
hi app signin payments claude --machine   # this machine's sign-in again
```

When Claude refuses (the sign-in stopped working, or the plan reached its
limit), the box's proxy sends the same call to OpenRouter,
with the model's name there (`claude-opus-5-5` is `anthropic/claude-opus-5.5`),
and keeps to OpenRouter for 15 minutes before it tries Claude again. The
server's ops channel hears it once, as for the lead. A short rate limit isn't a
refusal: Claude Code waits and retries itself.

**Codex on the app's ChatGPT plan.** Codex in the dev box uses the
app's ChatGPT sign-in (`hi app signin <name> chatgpt`), or this machine's
Codex sign-in when the app has none, and the box holds neither: Codex
there calls ChatGPT through its proxy with a placeholder for a key, and
nothing in the box refreshes a token. When ChatGPT refuses it, the proxy
sends the call to the same model on OpenRouter, and the server's ops
channel hears it once. A machine whose Codex is on an API key keeps it, as before.

**Antigravity (agy) on the app's own Google account.** agy can work in
the dev box beside Claude Code and Codex, but differently from them the
box holds its sign-in: agy calls Google at an address of its own, which
the box's proxy can't put a sign-in on. Anyone with SSH into the dev box
(the app's owners and developers) can copy it. So give the app a Google
account of its own, made for it and on a Google AI Pro or Ultra plan,
never someone's personal one:

1. Make the Google account for the app, and give it the plan.
2. On a computer with agy (`hi install agy`), sign in to agy as that
   account, in a folder of its own so your own sign-in stays:

   ```sh
   export HOME=$(mktemp -d) && agy     # sign in with the app's account, then /exit
   ```

   The sign-in is the file `$HOME/.gemini/antigravity-cli/antigravity-oauth-token`.
3. On the app's machine:

   ```sh
   hi app signin payments agy --file antigravity-oauth-token
   rm antigravity-oauth-token
   hi app up payments         # restarts it; or the next hi update --restart
   ```

From then on the dev box has `agy`, the box reaches Google's agy sites,
and Start and **+ New** on the dev page offer **Antigravity**. agy keeps
its sign-in fresh in the box itself. `hi app signin payments agy --unset`
takes it away again, and `--machine` uses this machine's own agy
sign-in instead, after a warning: only where everyone with SSH into the
box may have it. The dev page's Keys view, **Keys and sign-ins**, says
which the app has.

**Signing in again from Slack.** When a sign-in stops working, the
server's ops channel hears it once. An owner signs the app in again with a
command in any Slack channel, without the machine:

- `/hi payments signin chatgpt` sends that owner, and nobody else, a code
  in a DM to type at OpenAI on any device. The app's service waits for
  it and keeps the new sign-in; the DM says when it's done.
- `/hi payments signin claude` sends a one-time page on the app,
  good for 15 minutes, where the owner pastes a token from
  `claude setup-token`. The token never goes through Slack.

Only owners may: a sign-in decides whose subscription pays. On the
machine, `hi app signin payments chatgpt|claude` does the same, and so
does [the admin page](/guide/app/admin/) for the machine's admins.

**How hard the lead thinks.** The lead thinks at medium effort unless
app.json says otherwise; hi passes it to Hermes (`reasoning_effort`),
since the machine's own settings don't reach its box:

```sh
hi app member payments lead --effort high
```

**Slack.** The app's bot is the server's Slack app, `@hi`, so the app
has no Slack tokens of its own. The server's tokens are set on the admin
page, under Server → Slack.

The lead's box doesn't hold the Slack tokens either. It has placeholders,
and the app's proxy puts the real tokens on the lead's calls to Slack's
API. For that, the proxy answers the box's connections to `slack.com` and
`files.slack.com` itself, with a certificate from a CA of the app's own,
which the box trusts and which can vouch for `slack.com` only. Every other
site the lead reaches stays a plain tunnel. On a machine without a bundle
of public certificates to add the CA to, hi says so when the app starts,
and the box holds the real tokens.

**Settings.** Other keys and settings the app needs reach its boxes, and
nothing else: not the lead, and not the dev box unless you say so. The lead and the dev box's
agents see their names, so the code reads the right variable.

```sh
hi app env payments WEATHER_API_KEY=…     # or WEATHER_API_KEY alone, to be asked
hi app env payments                       # their names
hi app env payments --unset WEATHER_API_KEY
```

Some services take a file instead: a certificate with its private key,
such as a MongoDB Atlas X.509 user's `.pem`. Give it as a file; hi keeps
it, and the app's boxes get it read-only, with its path in the variable:

```sh
hi app env payments --file MONGODB_CERT=~/Downloads/X509-cert-123.pem
```

In the app, `$MONGODB_CERT` is `/hi-files/MONGODB_CERT`; hand that path to
the driver (`tlsCertificateKeyFile` for MongoDB). The file you gave isn't
needed on the machine afterwards: keep the original in a password manager
or vault. Like a value, it can be for Stage or production only
(`--stage`, `--production`), and `--unset` removes it. It never reaches
the dev box or the repository, and snapshots don't copy it.

Set with a command, these don't reach the dev box: its agents could read
them. (The dev page's first choice does include it.) The dev box gets
settings of its own, such as a test database's address and certificate;
its agents have them from its next start:

```sh
hi app env payments --dev MONGODB_URI=mongodb+srv://test-cluster.abcd.mongodb.net/
hi app env payments --dev --file MONGODB_CERT=~/Downloads/test-user.pem
hi app dev payments restart        # when the agents are idle
```

A setting is readable by the app's code, which the agents write; the
OpenRouter key and the Slack tokens never are.

### Where settings are kept

On the machine, an app's settings and keys are in the server's
[vault](/guide/reference/vault/), encrypted on disk, with every version
kept: `hi server vault history hi/app/payments/production` shows who
changed which names, and `rollback` puts an old version back.

### How settings reach a box

A box gets its settings as files in memory, never on the machine's disk:

| In the box | What |
|------------|------|
| `/run/hi/settings/<NAME>` | one file per setting, holding its value |
| `/run/hi/settings.env` | all of them, `NAME='value'` a line |
| `/hi-files/<NAME>` | a file setting, such as a certificate |

The app gets them as environment variables when it starts too. hi gives
the engine none of them, so they aren't in podman's `config.json` on disk
or in `podman inspect`, and a copied disk doesn't have them.

**A change** rewrites the files within a minute, each in one step, so
the app never reads half a value. Nothing restarts: a running process's
environment can't be changed from outside, so it keeps the values it
started with, and the app decides whether to read the files again. Three
ways to get a new value:

- read `/run/hi/settings/<NAME>` when you need it, or watch the folder;
- `hi-env <command>` in the box runs a command, such as a worker, with
  the settings as they are now;
- ask hi to restart or signal the app on a change:

```sh
hi app env payments --on-change restart   # new boxes beside the old, on the same links, no gap
hi app env payments --on-change SIGHUP    # the app gets SIGHUP (or SIGUSR1, SIGUSR2)
hi app env payments --on-change files     # back to the default: the files change, nothing else
```

app.json keeps the choice as `on_settings_change`. hi never sends a
signal unless asked: SIGHUP's default ends a Node or Python process. A
new box that doesn't start keeps the old one running, as at a release.
A file setting is at most 1 MiB; bigger files belong in the app's data.

The dev box gets the same files, at the same paths. A new shell has the
new values; herdr's agents have them from the dev box's next start.

Owners set them on the [dev page](/guide/app/dev/#the-dev-page) too, in
the **Keys** view, **Env variables**: a name, a value that is never shown
again (or a file, at most 32 KB there), and where it goes: **Dev box,
preview, and production** (the default), **Preview and production**,
**Preview only** (Stage), **Production only**, or **Dev box only**. In the
dev box, `hi dev settings KEY=VALUE` sets only Stage's own value.

The lead itself never joins your NetBird network: the machine runs the
app and its addresses. The dev box does, as a peer of its own that only
the owners reach (see [Joining NetBird](/guide/app/dev/#joining-netbird)).

New app repositories tell the agents to give the project a `make run`
that listens on `0.0.0.0` at `$PORT`, so every project starts the same
way.
