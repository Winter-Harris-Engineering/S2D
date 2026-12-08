#!/usr/bin/env python3
"""Validate a product's release version and report whether it needs a release.

The server (with its web application and image) is released as vX.Y.Z, the
CLI as cli-vX.Y.Z, and the s2d-project-management agent skill as skill-vX.Y.Z.
Releases up to v0.1.1 carried both the server and the CLI, so they count as CLI
releases too.

Prints the version. With --github-output, prints version, tag, publish, and the
previous release tag as GitHub Actions step outputs.
"""

import argparse
import json
import re
import subprocess
from pathlib import Path


ROOT = Path(__file__).resolve().parent.parent
STABLE = r"(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)"
LAST_COMBINED_RELEASE = (0, 1, 1)
TAG_PREFIXES = {"server": "v", "cli": "cli-v", "skill": "skill-v"}
SKILL = "s2d-project-management"


def source_version(path: str) -> str:
    source = (ROOT / path).read_text(encoding="utf-8")
    match = re.search(rf'^var Version = "({STABLE})"$', source, re.MULTILINE)
    if not match:
        raise SystemExit(f"{path} must declare a stable X.Y.Z version")
    return match.group(1)


def server_version() -> str:
    version = source_version("internal/core/version.go")
    for name in ("web/package.json", "web/package-lock.json"):
        data = json.loads((ROOT / name).read_text(encoding="utf-8"))
        if data["version"] != version:
            raise SystemExit(f"{name} version {data['version']} differs from {version}")
        if name.endswith("lock.json") and data["packages"][""]["version"] != version:
            raise SystemExit(f"{name} root package version differs from {version}")
    return version


def skill_version() -> str:
    """Read the skill version from its plugin marketplace entry.

    The README pins gh skill installs to the release tag, because gh otherwise
    installs from the repository's latest release, which is the server's.
    """
    marketplace = json.loads((ROOT / ".claude-plugin/marketplace.json").read_text(encoding="utf-8"))
    entries = [entry for entry in marketplace["plugins"] if entry["name"] == SKILL]
    if len(entries) != 1:
        raise SystemExit(f".claude-plugin/marketplace.json must list {SKILL} once")
    version = entries[0].get("version", "")
    if not re.fullmatch(STABLE, version):
        raise SystemExit(f".claude-plugin/marketplace.json must give {SKILL} a stable X.Y.Z version")
    pinned = f"{SKILL}@skill-v{version}"
    if pinned not in (ROOT / "README.md").read_text(encoding="utf-8"):
        raise SystemExit(f"README.md must install the current skill release with gh skill install ... {pinned}")
    return version


def released(product: str) -> dict:
    """Map each released version of the product to its release tag."""
    patterns = [prefix + "*" for prefix in TAG_PREFIXES.values()]
    tags = subprocess.check_output(["git", "tag", "--list", *patterns], cwd=ROOT, text=True).splitlines()
    versions = {}
    # For a version tagged both vX.Y.Z and cli-vX.Y.Z, the cli-v tag wins.
    for tag in sorted(tags, key=lambda tag: tag.startswith("cli-v")):
        match = re.fullmatch(rf"(cli-|skill-)?v{STABLE}", tag)
        if not match:
            continue
        version = tuple(map(int, match.group(2, 3, 4)))
        kind = {None: "server", "cli-": "cli", "skill-": "skill"}[match.group(1)]
        if kind == product or (product == "cli" and kind == "server" and version <= LAST_COMBINED_RELEASE):
            versions[version] = tag
    return versions


parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
parser.add_argument("product", choices=tuple(TAG_PREFIXES))
parser.add_argument("--github-output", action="store_true", help="print GitHub Actions step outputs")
args = parser.parse_args()

if args.product == "server":
    version = server_version()
elif args.product == "cli":
    version = source_version("internal/cli/version.go")
else:
    version = skill_version()
current = tuple(map(int, version.split(".")))
releases = released(args.product)
newest = max(releases, default=None)
# An unchanged version merges without a release; a lower one is a mistake.
if newest and current < newest:
    raise SystemExit(f"{args.product} version {version} is older than its newest release {releases[newest]}")
if not args.github_output:
    print(version)
else:
    print(f"version={version}")
    print(f"tag={TAG_PREFIXES[args.product]}{version}")
    print(f"publish={'false' if current in releases else 'true'}")
    print(f"previous={releases[newest] if newest and newest < current else ''}")
