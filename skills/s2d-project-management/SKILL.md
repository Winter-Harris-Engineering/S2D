---
name: s2d-project-management
description: Use when planning, tracking, triaging, or reporting software work in an S2D project through its CLI or native JSON API. Covers project and issue selection, milestones, labels, status updates, evidence, and safe automation; not deployment or administrator setup.
---

# S2D project management

Use S2D as the durable development board when the user asks to manage work there. A read-only status question does not authorize ticket changes. This workflow targets the S2D CLI v0.1.0 or later.

## Establish identity and scope

1. Use the installed `s2d` or the repository's built `bin/cli/s2d-<platform>` executable (`make cli` builds it). Check `version --json` and command-specific `--help`; help works offline before configuration or login.
2. Inspect `projects current --json`, `whoami --json`, `organizations list --json`, and `projects list --json`. Reuse the existing connection. Run `server <host-or-origin>` only to configure or intentionally change it: selecting even the same server clears login and active project. Use `login` when authentication is needed; `--no-browser` supports headless sessions. Never record passwords, tokens, or the private CLI configuration in tickets or the repository.
3. Resolve the user's intended organization and project from live data. Prefer explicit `--project <id>` for automation; names/slugs may be ambiguous. Do not assume this repository's S2D product project is the target of another team's work. Inspect and respect a user-selected active project; never set one merely because only one project is accessible. Only run `projects use <name-or-slug-or-id>` when the user intends to save a default. With no default, supply `--project`; commands otherwise explain the missing scope. Explicit overrides never change the default.
4. Before creating work, read that project's milestones, labels, and issues with `--json`, then `issues show` for likely duplicates and acceptance criteria. Friendly list commands return the complete set; native API collections require explicit cursor traversal. Issue numbers are local to a project, so always pair a number with the verified project.

## Plan and complete work

- Keep each issue small enough to verify and close independently. Put the outcome in the title, reason and scope in the description, and observable completion checks in `--acceptance-notes`.
- Reuse milestones for delivery outcomes and a small stable label vocabulary. Due dates are commitments; assign only when the responsible user is known and eligible. Set priority by impact and urgency, not age.
- Use `backlog`, `ready`, `in_progress`, and `done` to reflect reality. Explain blocked work in a comment. After implementation, test the affected journey, add concise evidence using `issues comment --body-file <path> --json`, then mark done and read back the exact comment and status. Report only checks actually performed, distinguishing operator reports from independent verification.
- Use JSON on writes as well as reads. Create/update/comment results retain their API envelope and resource IDs; use those returned identities for subsequent work. If delivery is uncertain after a connection failure, inspect the target before retrying a create or comment to avoid duplicates.
- Report the project, issue number/link, status, verification, and remaining limitations. Respect viewer/editor/owner permissions and the user's authorized scope.

## Choose the interface

Prefer friendly `issues`, `labels`, and `milestones` commands. Use installed help for supported flags and the [command reference](references/commands.md) for scope, result shapes, clearing fields, and advanced filters. Do not invent flags.

For capabilities without friendly commands, inspect the [API contract](../../../docs/api.md) and use `s2d api` through the same configured server and ordinary scoped credential. Paths are relative to `/api/v1` and omit the leading slash, such as `projects/PROJECT_ID/milestones`, so Git Bash on Windows passes them unchanged. API paths are unaffected by the active project. Follow `page.nextCursor` until the relevant set is complete. Do not bypass server permissions or send credentials to another host.

Permanent issue deletion requires an explicit user request. Read the exact project and issue first, then use `issues delete --confirm --json`; discussion and activity are removed, an audit event remains, and the number is never reused. Never delete unfinished work merely to hide it. Label/milestone deletion clears issue references; verify the target and intended consequence before using those commands.
