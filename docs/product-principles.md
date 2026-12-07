# Product principles

s2d is a small, dependable home for a software development team's work. Its first release is intentionally narrow: organizations, teams, projects, people, and issues should be easy to understand and manage.

## Humans first

- Keep the current quiet, clean visual language. Show the work and its next action before metadata, controls, or explanation.
- Use familiar names, plain language, and predictable placement. Hide implementation details such as generated slugs unless they help someone complete a task.
- Keep UI headings self-explanatory. Do not add subtitles or helper paragraphs that merely describe a page, section, or familiar control. Preserve user-authored descriptions, useful empty/error states, field requirements, and guidance about non-obvious consequences.
- Make a project readable at a glance, then let people progressively inspect issue details, activity, ownership, and access. Do not silently hide work because it falls beyond one page.
- Preserve accessible semantics and keyboard paths. A visual shortcut must not be the only way to complete an action.
- Prefer focused screens and small, reversible interactions over crowded dashboards or speculative configuration.

## One platform, two interfaces

- The web app is the primary human workspace: a calm board/list view, clear forms, and visible permission boundaries.
- The CLI keeps concise, memorable human commands for common work. It also offers structured JSON access to the same versioned API for automation and AI agents. Neither client has a private protocol or a separate authorization model.
- Machine output is stable JSON; human output is succinct prose or compact tables. Errors are explicit, and destructive actions require an explicit HTTP method or named command.
- AI agents operate as accountable users with normal scoped credentials. They do not bypass permissions, edit the database directly, or rely on hidden server state.

## Engineering boundaries

- Keep Go server, domain, persistence, CLI, and React UI modules small and clearly owned. Prefer a simple single-node architecture until measured needs justify more infrastructure.
- Enforce authorization on the server for every path, including machine-oriented commands. Keep the breakglass administrator exceptional, not the normal operating identity.
- Ship complete vertical slices: documented behavior, unit/integration coverage, real browser and built-CLI E2E, and recovery checks. Statement coverage remains 100%; meaningful branch and adversarial coverage should keep improving.
- Preserve an operational path: explicit configuration, HTTPS, secure cookies, backups, tested restore, and a safe first administrator bootstrap.
- Track product decisions and development work durably. Release only what has a clear support boundary; document the rest as known limitations or backlog.
