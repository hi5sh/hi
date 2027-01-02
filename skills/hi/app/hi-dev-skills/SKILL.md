---
name: hi-dev-skills
description: Find, add, update, and remove agent skills in this dev box, for Claude Code and Codex at once, from Anthropic's official skills and plugins, skills.sh, and any git repository. Use when the user asks for a skill or a plugin by name (frontend-design, ui-ux-pro-max, pdf...), asks whether they may install skills, asks which skills you have, or wants Codex to have a skill that Claude Code has.
---

# Skills from elsewhere

The owners may add skills to this box. No admin is needed: GitHub and
skills.sh are open here. Do it for them with `hi skill`; don't send
them to `/plugin` or `claude plugin install`, which only reach Claude Code.

```bash
hi skill find "ui design"                                     # search skills.sh
hi skill show anthropics/skills/frontend-design               # what it is; installs nothing
hi skill add anthropics/skills/frontend-design --global --yes # after the user said yes
hi skill ls --global                                          # what is here, from where
hi skill update --global --check                              # newer versions
hi skill rm frontend-design --global --yes
```

With `--global` a skill is written once, in `~/.agents/skills`, where Codex
reads it, and linked from `~/.claude/skills` for Claude Code. It stays when
the box restarts, and every workspace has it. Without `--global` it goes
into the project you stand in: commit it, and it ships with the app's code.
Take `--global` unless the user wants the skill in the repository.

## Where they come from

| Wanted | Source |
|---|---|
| Anthropic's skills (`frontend-design`, `pdf`, `docx`, `xlsx`, `webapp-testing`...) | `anthropics/skills/<name>` |
| A skill in an official Claude plugin | `anthropics/claude-plugins-official/<name>` |
| `ui-ux-pro-max` | `nextlevelbuilder/ui-ux-pro-max-skill/ui-ux-pro-max` |
| Anything else | `hi skill find`, or `owner/repo/<name>` from its GitHub page |

A plugin can have more than skills: commands, hooks, agents, MCP servers.
`hi skill` takes only its skills. When the user needs the rest, say that
it works in Claude Code only, and give them `/plugin` to type.

## Before you add one

- Run `hi skill show` and tell the user in a line or two what it does, who
  made it, its license, and its scripts. A skill is instructions from
  someone else that you will follow. If its maker isn't known, read its
  `SKILL.md` and scripts first.
- Copies are common on skills.sh: take the original, not the copy.
- If an audit says `high` or `critical`, tell the user. Never pass
  `--accept-risk` or `--force` by yourself.
- Some skills need a program or a package: `hi skill show` lists what they
  mention. If it isn't here, say so.

## After you added one

No restart is needed. This session may not list the new skill: load it by
its name with the Skill tool, or read `~/.agents/skills/<name>/SKILL.md`
and follow it. New sessions list it by themselves, in both agents.
