---
name: hi-dev-incidents
description: Look into the hi app's incidents and advisories from its dev box - what hi recorded when an app job or the app failed, or hi's watcher or the lead raised an alert - then note, fix, and close them. Use when the user asks why something broke, about errors, failures, outages, security advisories, or an incident number, asks to close an incident, or when hi dev status shows open incidents. Covers hi dev incidents, hi dev advisories, and hi dev patch.
---

# Incidents

```bash
hi dev incidents          # the open ones, then the last month's
hi dev incidents i-3      # one, with what hi knew and its timeline
hi dev incidents note i-3 "what you found or did"
hi dev incidents close i-3 --because "what you checked in production"
hi dev incidents same i-7 --as i-3   # i-7 was raised again for i-3
hi dev advisories         # advisories that match production's packages
hi dev patch              # hi's security patches, and how their checks went
hi dev patch ship         # hand this branch's patch to hi
hi dev task add "<title>" "<what you found>" --incident i-3
```

hi opens an incident when one of the app's jobs fails or stops reporting,
the app doesn't answer or its background work doesn't run, hi's watcher
sees something wrong, or the lead raises an alert. Each has what hi knew when it
opened (the job's state, the app's last lines, the error) and a timeline
of what was done.

To look into one:

1. Read it, then the code it points to, on the branch production runs
   (`git log origin/<branch>`; hi dev status says which version).
2. Reproduce it on the preview if you can.
3. Fix it on a branch, with a test, and ship it the usual way; tell the
   user it needs a release to reach production.

The incident closes when hi sees the job or the app well again, or the
advisory gone after a release. An alert the lead raised has no such check:
close it yourself once you checked production, when the user asks you to.
A close and a note go in the incident's record and Slack thread, in the
name of the person whose workspace you work in.

For an advisory known to be exploited, hi may start a **security patch**
by itself: a workspace whose branch starts from production, not dev.
Change only package.json and the lockfile there. Commit, and run
`hi dev patch ship` within 2 hours; `hi dev ship` refuses that branch. hi
checks it, and then releases it or waits for an owner's yes. Then make the
same update on dev, on a branch of its own, with `hi dev ship`.

A task started from an incident (Incidents on the dev page, or
`--incident` on hi dev task add) is linked to it: hi says in the incident
when the task's work is in production.

An incident marked for the machine (its kernel, hi's images, its backups)
is for the machine's admins. Don't work on it; tell the user an admin
fixes it ("ask your IT team").

Tell the user what you found; post in the channel (hi dev say) only when
they ask.
