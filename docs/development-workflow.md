# Development and handoff workflow

This process keeps a small, modular codebase and a calm human UI while making CLI and deployment changes safe to operate. It describes how to work, not what to prioritize next.

## Start a development session

1. Read the [product principles](product-principles.md) and [release contract](cli-distribution.md). Inspect the branch and worktree before editing; preserve unrelated changes. GitHub publishing targets `main`.
2. For requested S2D project-management work, follow the [repository skill](../skills/s2d-project-management/SKILL.md). Verify the server, ordinary account, organization, and project through the built CLI before changing the live board. Read likely duplicate issues and acceptance criteria first. A read-only question does not authorize ticket changes.
3. Agree on the task's scope; do not infer a priority from the order of handoff notes. Keep implementation, tests, and documentation in the same coherent change.

## Run locally

Requirements include Node 24+, npm, and a patched Go toolchain. Use Go 1.26.11 or newer in the 1.26 series, or Go 1.27.4 or newer in the 1.27 series.

CI and the production container build use Go 1.27.4.

```bash
make
./bin/s2d-server
```

Open `http://localhost:8080`. One `make` command installs the locked web dependencies, builds the production web application, and builds the server that hosts it. The first browser connection presents the breakglass administrator setup. Enter the token from the `S2D setup token:` line that the server printed to its console. Automated test environments can preset the token with `S2D_SETUP_TOKEN`; it must be 16 to 256 characters.

For frontend hot reload during UI development, keep `./bin/s2d-server` running and start Vite directly in another terminal:

```bash
cd web && npm run dev
```

The defaults work for local development. To override them, export values from `.env.example` into the server process environment.

To run the production container behind a same-host HTTPS reverse proxy, set the exact public HTTPS origin first:

```bash
export S2D_PUBLIC_URL=https://s2d.example.com
docker compose up -d --build
```

Compose binds only to host loopback on port 8080 and forces secure cookies. Complete the first-administrator setup with the token from `docker compose logs s2d` before opening public access.
See [hosting](hosting.md) for setup and updates.


## Implement and verify

Use `make cli` to cross-build Linux and Windows AMD64/ARM64 clients into `bin/cli/`.

- Keep core/domain, SQLite store, HTTP authorization, CLI, and React UI boundaries explicit. The browser and CLI use the same versioned API and server-side permissions. Favor focused UI changes that preserve the existing quiet visual language and keyboard paths.
- For a schema change, add a numbered transactional migration, an upgrade-from-existing-data test, and a future-schema refusal check. Preserve the single-writer database and durable issue-number invariants. Do not test against production data when an isolated snapshot or fixture will answer the question.
- Run `make test` and retain exactly 100% statement coverage across all Go packages and frontend source. Run `go vet ./...`, `go test -race ./...`, `cd web && npm run lint`, and `python3 scripts/check-web-audit.py` for a release-quality code change. The audit gate checks shipped dependencies and allows only the unpatched Picomatch advisory in build/test tools; any other advisory fails. A dependency update requires a clean `npm ci` and an audit check.
- Dependabot opens at most one grouped pull request per ecosystem each month, after a 7-day cooldown on new upstream releases. The Dependabot auto-merge workflow merges minor, patch, and GitHub Actions updates once `test` and `security` pass; security fixes that need a major upgrade wait for review. Plan major upgrades of application dependencies and images by hand. Dependency merges do not publish a release, so review `git log` since a product's last release tag before bumping its version.
- Extend and run `./scripts/e2e.sh` after the final behavior change. It builds the real server and Linux/Windows CLI binaries, then exercises the affected CLI commands through a terminal and the browser through Chromium against an isolated database. It also rehearses the Linux CLI installer, CLI updates, and the Linux server setup run the README's way, piped from a download. Verify the PowerShell setup and installer by hand in Windows PowerShell 5.1 and PowerShell 7 when they change. The existing journey is a baseline, not proof of a new feature unless it actually touches that feature. Rerun it after any late dependency or behavior fix.
- The full E2E runner also starts an isolated S2D server with local Microsoft OIDC and GitHub OAuth provider fixtures. This verifies browser redirects, Microsoft token signatures, PKCE, account linking, and SSO-based CLI approval without configuring a live provider. The production binary has no issuer override or verification bypass. Live provider configuration must be validated separately by the operator.
- When image delivery, schema, or update behavior changes, run `./scripts/e2e-deploy.sh`. It installs an earlier release in a disposable folder with the published Compose file, seeds real data, and updates it to the candidate with `update-s2d.sh`. Set `S2D_DEPLOY_E2E_BASE_REF` to the prior server release's tag for a release rehearsal; CI uses the newest `vX.Y.Z` tag. Without one, it builds `HEAD` as version 0.0.0. The candidate version is the server version in `web/package.json`. Check retained data and migration behavior. Finish with `git diff --check`. When the skill changes, validate it as [agent skill releases](cli-distribution.md#agent-skill-releases) describes.

## Release and handoff

- Record the actual commands, outcomes, image digest, production checks, and limitations in release notes. Do not claim a running digest without reading deployment status from the host.
- Complete the [release checklist](release-checklist.md) on the exact candidate before publishing.
- The server, the CLI, and the agent skill are released separately; see the [release contract](cli-distribution.md#release-contract). To release a product, bump its X.Y.Z version before merging: the server version in core, the web package, and its lockfile; the CLI version in `internal/cli/version.go`; or the skill version in `.claude-plugin/marketplace.json` together with the README's pinned `gh skill install` tag. Each successful push to `main` publishes every product whose version has no release yet; a push that keeps all three versions publishes nothing. After the full gate, GitHub Actions publishes a CLI release with the CLI binaries and checksums, then a server release with the verified Linux AMD64 and ARM64 app image, the matching Compose file, the server setup and update scripts, and the CLI installers. Verify the Actions run, GHCR tag digests and platforms, and anonymous asset downloads and image pulls once the repository and package are public. When Administration → Updates reports a server release, host operators apply it with `update-s2d.sh` and verify browser data and CLI access. `s2d update` installs a new CLI release.
- Close a work ticket only after its acceptance checks pass and leave a concise evidence comment. Permanent issue deletion requires an explicit user request and exact-target verification; report what was removed and that there is no in-app undo.
- Update `docs/` pages. Leave open work unranked unless the user has set priorities. Keep secrets and live database files out of the repository.
