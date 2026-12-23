---
name: hi-dev-settings
description: See the names of the hi app's settings (environment variables such as API keys) from its dev box, and set the preview's own values. Use when the app needs a key or setting, the preview lacks one, or the user asks what settings the app gets. Covers hi dev settings.
---

# The app's settings

```bash
hi dev settings                      # the names of the settings the app gets; never values
hi dev settings QUOTES_URL=https://sandbox.example.com
printf %s "$VALUE" | hi dev settings QUOTES_KEY     # a secret from stdin
hi dev settings --unset QUOTES_URL   # the preview no longer gets its own value
```

The app gets its settings as environment variables. The box sets **the
preview's own values**: production keeps what it has. A setting marked
"production only" isn't in the preview at all, often a key that sends,
posts, orders, or pays per call; the app must do without it there, or the
preview gets a test key of its own.

A setting marked "a file" is a file, such as a database's certificate
with its private key: its variable holds the file's path in the box
(`/hi-files/<NAME>`, read-only). Hand the path to the library
(`tlsCertificateKeyFile` for MongoDB); never copy or print the file.

This dev box gets only its own settings, never the preview's or
production's: a test database's address and certificate, say. An owner
sets them on the dev page (Keys, Env variables, "Dev box only"). A new one
is in `/run/hi/settings/<NAME>` within a minute, and in each new shell.
You have it in your own environment after the dev box restarts. When the
work needs one it lacks, tell the user which.

- Within a minute of a change the preview has it as a file,
  `/run/hi/settings/<NAME>`; its environment has it from its next start:
  run `hi dev preview` again for that now.
- No value is ever shown, here or anywhere: don't ask for one back.
- Production's settings are the owners': they set them on the dev page
  (Keys, Env variables), a file such as a certificate too. An admin can
  also do it on the machine (`hi app env <app> KEY=VALUE`). When production
  needs a new key, tell the user which one, and that an owner sets it.
- Don't put secrets in the code, the tasks, or Slack.
