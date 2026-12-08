# CLI release operations

GitHub Releases publish the server and the standalone `s2d` CLI as separate releases, and `ghcr.io/winter-harris-engineering/s2d` publishes the server image. The web app shows when a server release is available, and host operators apply it with the release's update script. `s2d update` installs the newest CLI release.

## Release contract

The server and the CLI each have their own version and releases:

- **Server releases** are tagged `vX.Y.Z`. The version is in `internal/core/version.go`, `web/package.json`, and both root version fields in `web/package-lock.json`. Assets are `compose.yaml`, which pins the matching `X.Y.Z` server image tag, `setup-s2d.sh`, `setup-s2d.ps1`, `update-s2d.sh`, `update-s2d.ps1`, the CLI installers `install.sh` and `install.ps1`, and `THIRD_PARTY_NOTICES.txt`. The newest server release is always the repository's latest release, so the README's `releases/latest/download/` links reach the setup scripts and installers.
- **CLI releases** are tagged `cli-vX.Y.Z`. The version is in `internal/cli/version.go`. Assets are the Linux and Windows AMD64/ARM64 binaries, `SHA256SUMS`, and `THIRD_PARTY_NOTICES.txt`. A CLI release is never marked latest.

Releases up to `v0.1.1` carried both products, so a `vX.Y.Z` release that includes the CLI binaries also counts as a CLI release.

To release a product, bump its version in the pull request. A successful push to `main` publishes each product whose version has no release yet, so one merge can release the server, the CLI, or both. A push that keeps both versions merges without publishing, and CI rejects a version below its product's newest release. Run `python3 scripts/check-release-version.py server` or `python3 scripts/check-release-version.py cli` to print a version and apply the same check. Release tags and assets are immutable in the normal workflow. Both clients use API `v1`, and a CLI release must work with the current server release.

`THIRD_PARTY_NOTICES.txt` reproduces the licenses of the Go modules, Go standard library, and production web packages that the server, CLI, and web application distribute. `scripts/third-party-notices.py` generates it for each release, and the server image includes it at `/usr/share/doc/s2d/` and serves it as `/THIRD_PARTY_NOTICES.txt`. Run `make notices` to generate it locally.

The release jobs require the test and security jobs to pass. The CLI job packages the binaries and publishes the CLI release without marking it latest. The server job runs after it. It builds both multi-platform images in a runner-local registry and scans each image and architecture before authenticating to GHCR. It rehearses deployment and runs the ARM64 candidates, then copies the verified image indexes to GHCR with their digests preserved. The image is named after the repository that runs the workflow, `ghcr.io/OWNER/REPOSITORY` in lowercase, so a fork publishes its own image and its `compose.yaml` pins that image. It publishes the server release as latest and moves app `latest` to the versioned digest. A final job confirms that the repository's latest release is the newest server release, marks that release latest again if it is not, and fails if that does not hold. Resolve any partial publication before starting another release. The release jobs use the job-scoped `GITHUB_TOKEN` with `contents: write`, and the server job also with `packages: write`.

Before making the repository public, follow the [release checklist](release-checklist.md). Require the `test` and `security` jobs on protected branches and confirm [GHCR package visibility](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility) for anonymous pulls.

## Find updates

The server's update check and `update-s2d` pick the highest stable `vX.Y.Z` release that includes `compose.yaml`, so they ignore CLI releases. See [hosting](hosting.md#updates).

The CLI reads anonymous metadata from `https://api.github.com/repos/Winter-Harris-Engineering/S2D/releases`. It reads every page of the release list and picks the highest stable CLI release: a `cli-vX.Y.Z` release, or a `vX.Y.Z` release that includes the CLI binary for its platform. A pinned version reads `cli-vX.Y.Z`, then `vX.Y.Z`. The installers select releases the same way. The CLI accepts only assets under the selected release's path, follows GitHub's HTTPS asset delivery redirects, and verifies SHA256 and the binary's `version --json` before replacing an installation. It never sends an S2D server token. The checksum comes from the same release, so publisher account compromise remains a trust risk; this is integrity checking, not independent signing. `--release-api` and installer equivalents retain a controlled mirror option for testing.

## Verify releases

Check the Actions run and each published release's assets. For a server release, also check the app GHCR tag and the published image platforms. Once the repository and package are public, verify that the GitHub latest API returns the newest server release, a clean Linux CLI installation, and an installation using the released Compose file with anonymous image pulls. Test Windows installation and deferred replacement before claiming those paths verified.

The Linux installer runs under `sh` and hands its verified installation logic to Bash. It requires Bash, curl, Python 3, and `sha256sum`; it defaults to `~/.local/bin/s2d`. The Windows PowerShell installer defaults to `%LOCALAPPDATA%\s2d\bin\s2d.exe`. Both add their destination to persistent user PATH if needed. Open a new terminal after a PATH change. Run piped, as the README shows, the PowerShell installer also adds its destination to the current session's PATH. It does its work in its own scope, so the session's other variables and preferences stay unchanged, and a failure reports an error without closing the window.

To install a specific version, or into another folder, pass the installer's options without saving it:

```bash
curl -fsSL https://github.com/Winter-Harris-Engineering/S2D/releases/latest/download/install.sh | bash -s -- --version X.Y.Z --install-dir ~/bin
```

```powershell
& ([scriptblock]::Create((irm https://github.com/Winter-Harris-Engineering/S2D/releases/latest/download/install.ps1))) -Version X.Y.Z -InstallDir C:\Tools\s2d
```

`--version`/`-Version` selects a pinned release. `s2d update --check` compares against the newest CLI release, `s2d update` installs it, and `s2d update --version X.Y.Z` permits an explicit downgrade. Linux replacement is atomic; Windows replacement completes after the running CLI exits and reports `pending` until then.
