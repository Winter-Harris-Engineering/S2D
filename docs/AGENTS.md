# Documentation instructions

Read the [repository instructions](../AGENTS.md) and the [documentation index](README.md) before editing this directory.

## Placement

- Keep the root README focused on what S2D does, how to start it, and where to find help. Put deployment steps and operational detail in [hosting](hosting.md).
- Keep versioned HTTP contracts and permission requirements in [REST API](api.md). Put runnable CLI examples in [CLI usage](cli-usage.md) and packaging and update behavior in [CLI release operations](cli-distribution.md).
- Document development commands and acceptance checks in [Development workflow](development-workflow.md). Route operator trust boundaries through [Safety](../SAFETY.md) and vulnerability reports through [Security policy](../SECURITY.md).
- Date measurements and describe the source version and environment. Keep historical release notes and measurements distinct from current instructions.

## Writing and examples

- Write for the person running the command or making a decision. Use task-oriented headings, exact UI labels and flag names, and direct links to the owning guide.
- Use relative links for repository files. When maintaining a section heading, check incoming anchors. Update the [index](README.md) when a guide is added, moved, or retired.
- Specify the shell, working directory, prerequisites, and expected result where they matter. Use `example.com` hostnames, throwaway accounts, and disposable data. Keep local paths, deployment identities, unpublished findings, tokens, and live credentials out of the public tree.
- Distinguish ordinary users, project viewers, editors and owners, installation administrators, and host operators. State the role and recovery requirements for privileged or destructive operations.
- Document safe first setup, credential handling, and trust boundaries beside the relevant action. Keep user-authored descriptions and actionable UI guidance as described in the [product principles](product-principles.md).

## Verify before handoff

- Check commands and stated behavior against the current entry point and [CI](../.github/workflows/ci.yml). For a behavior change, update the matching guide and verify the real browser, CLI, or API journey in an isolated environment.
- Verify relative links, anchors, code fences, and `git diff --check`. Record which commands and platforms were actually verified and date the result.
- Review changes as part of the public snapshot. Treat documentation, examples, fixtures, generated reports, and release attachments as publishable data.
