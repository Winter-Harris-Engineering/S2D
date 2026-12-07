#!/usr/bin/env python3
"""Validate a product's release version and report whether it needs a release.

The server (with its web application and image) is released as vX.Y.Z, and the
CLI as cli-vX.Y.Z. Releases up to v0.1.1 carried both, so they count as CLI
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


def released(product: str) -> dict:
    """Map each released version of the product to its release tag."""
    tags = subprocess.check_output(["git", "tag", "--list", "v*", "cli-v*"], cwd=ROOT, text=True).splitlines()
    versions = {}
    for tag in sorted(tags, key=lambda tag: tag.startswith("cli-v")):
        match = re.fullmatch(rf"(cli-)?v{STABLE}", tag)
        if not match:
            continue
        version = tuple(map(int, match.group(2, 3, 4)))
        cli_tag = match.group(1) is not None
        if product == "server" and not cli_tag:
            versions[version] = tag
        if product == "cli" and (cli_tag or version <= LAST_COMBINED_RELEASE):
            versions[version] = tag
    return versions


parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
parser.add_argument("product", choices=("server", "cli"))
parser.add_argument("--github-output", action="store_true", help="print GitHub Actions step outputs")
args = parser.parse_args()

version = server_version() if args.product == "server" else source_version("internal/cli/version.go")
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
    print(f"tag={'v' if args.product == 'server' else 'cli-v'}{version}")
    print(f"publish={'false' if current in releases else 'true'}")
    print(f"previous={releases[newest] if newest and newest < current else ''}")
