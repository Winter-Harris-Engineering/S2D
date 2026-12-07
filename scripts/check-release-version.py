#!/usr/bin/env python3
"""Validate the one version used by server, web, CLI, and GitHub release."""

import json
import re
import subprocess
from pathlib import Path


ROOT = Path(__file__).resolve().parent.parent
source = (ROOT / "internal/core/version.go").read_text(encoding="utf-8")
match = re.search(r'^var Version = "([0-9]+\.[0-9]+\.[0-9]+)"$', source, re.MULTILINE)
if not match:
    raise SystemExit("internal/core/version.go must declare a stable X.Y.Z version")
version = match.group(1)
for name in ("web/package.json", "web/package-lock.json"):
    data = json.loads((ROOT / name).read_text(encoding="utf-8"))
    if data["version"] != version:
        raise SystemExit(f"{name} version {data['version']} differs from {version}")
    if name.endswith("lock.json") and data["packages"][""]["version"] != version:
        raise SystemExit(f"{name} root package version differs from {version}")

tags = subprocess.check_output(["git", "tag", "--list", "v*"], cwd=ROOT, text=True).splitlines()
stable = [tuple(map(int, tag[1:].split("."))) for tag in tags if re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", tag)]
# An unchanged version merges without a release; a lower one is a mistake.
if stable and tuple(map(int, version.split("."))) < max(stable):
    raise SystemExit(f"release version {version} is older than the latest tag v{'.'.join(map(str, max(stable)))}")
print(version)
