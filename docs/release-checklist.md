# Release checklist

Use the [development workflow](development-workflow.md) and [CLI release contract](cli-distribution.md) to prepare each candidate. Record the commit, scanner versions and database dates, checks completed, and dispositions of findings in the maintainer handoff.

## Review the candidate

- Validate the version of each product you release with `scripts/check-release-version.py server`, `cli`, or `skill`, and run `make test`, vet, race, web lint and build, and the browser, CLI, deployment, and update rehearsals. Run the first-public-release checks in a fresh checkout with no prior release tags.
- Trace every HTTP route from its authentication and role checks to its object and parent lookup. Review anonymous, disabled, unrelated organization, same-organization nonmember, viewer, editor, owner, and administrator cases. Check session revocation, comment authorship, direct and inherited grants, membership removal, and access to child records by ID and number. Verify the role behavior against the [API contract](api.md).
- Review bootstrap, password and device login, OAuth state and session binding, token lifetime, CSRF, cookie settings, backup/restore, the release repository token and update script, and artifact trust. Check credential handling in responses, logs, examples, fixtures, and release automation.
- Run the CI secret, dependency and image scans, plus static analysis for Go, TypeScript, Python, shell and workflows. Triage applicable findings privately. Resolve exploitable authorization and credential issues and unresolved High or Critical findings before shipping. Record remaining findings and their applicability.
- Review dependency and asset licenses. Generate notices with `make notices` and confirm every new dependency appears with its license text; the generator fails when a Go module ships no license file and warns when an npm package ships none. Retain the project's [MIT License](../LICENSE). Consider publishing an SBOM and signed build provenance alongside the release.

## Publish and verify

Confirm there is no conflicting Git tag, GitHub release, or versioned GHCR image. Verify the Actions run before announcing the release.

- For a server release, confirm `v#.#.#` points to the commit and contains `compose.yaml`, the server setup and update scripts, the CLI installers, and `THIRD_PARTY_NOTICES.txt`. Confirm app `#.#.#` and `latest` resolve to the same digest, with Linux AMD64 and ARM64 manifests.
- For a CLI release, confirm `cli-v#.#.#` points to the commit and contains the CLI binaries, `SHA256SUMS`, and `THIRD_PARTY_NOTICES.txt`.
- For a skill release, confirm `skill-v#.#.#` points to the commit and contains `s2d-project-management.zip` and `SHA256SUMS`. Run the README's `gh skill install` command and one marketplace install in a throwaway project, and confirm each installed `SKILL.md` matches the tag.
- Confirm the repository's latest release is the newest server release.
- Smoke-test a fresh [hosted installation](hosting.md) and a clean CLI install using the published artifacts. Verify setup protection, health/version, sign-in, and project access with throwaway test data.
