---
name: hi-dev-tasks
description: Read, file, comment on, edit, and close the hi app's tasks from its dev box (GitHub Issues, GitLab issues, or hi's own). Use when the user mentions tasks, tickets, issues, bugs reported by the team, ideas to work on, what to do next, or wants something written down for later.
---

# The app's tasks

Ideas, suggestions, and bug reports from the app's Slack channel become
tasks. They live where the app's repository is: GitHub Issues, GitLab
issues, or hi's own when it is on neither. `hi dev task` works the same
for all three; hi runs gh or glab on the machine, so you need no token.

```bash
hi dev task list              # open tasks
hi dev task list --closed     # all of them
hi dev task show 12           # one, with its comments
hi dev task add "Chart misses the last day" "What happens, and how to see it"
echo "Long text" | hi dev task add "Title" -
hi dev task comment 12 "Fixed; on the preview now"
echo "The whole new text" | hi dev task edit 12 [--title "..."] -
hi dev task close 12 "Not needed any more"
hi dev task files 12          # its attachments, into ~/hi/tasks/12/
hi dev task comment 12 "Before and after" --attach before.png --attach after.png
```

A task's attachments (pictures, PDFs, whatever people shared with it)
are kept by hi on the app's machine, whichever forge has the task:
`hi dev task show` lists them, and `hi dev task files` fetches them.
Look at them before you start: a picture often says more than the
text. A reference such as `[image: image-3fa9c1.png]` in the text is one
of those files.

## How to use them

- **Starting work:** read the task. Stay in the workspace you are in: Work
  (branch `work`) takes one task after another, so don't make a branch for
  each task. End each commit message with a line that names the task:
  `Task: #12`.
- **While working:** comment when there is something the reporter should
  know, such as a link to the preview.
- **When it ships:** don't close it. `hi dev ship` says which tasks the
  change finishes, and hi notes it on each. They close when an owner or a
  developer publishes a version with the change. Close a task yourself
  only when the user asks, such as one nobody needs any more.
- **Found something on the way** that isn't this work: file it instead of
  fixing it now, unless the user asks.
