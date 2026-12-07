#!/usr/bin/env python3
"""Build the assets for a server release: its Compose file, host scripts, and CLI installers."""

import argparse
from pathlib import Path
import re
import shutil


ROOT = Path(__file__).resolve().parent.parent


parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("version")
parser.add_argument("image", help="app image repository")
parser.add_argument("output", type=Path)
args = parser.parse_args()

if not re.fullmatch(r"(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)", args.version):
    parser.error("version must be X.Y.Z")
if not re.fullmatch(r"[a-z0-9][a-z0-9.-]*(?::[0-9]+)?/[a-z0-9][a-z0-9._/-]*", args.image):
    parser.error("image must be an untagged registry repository")

compose = (ROOT / "compose.yaml").read_text(encoding="utf-8")
build = "    build: .\n"
if compose.count(build) != 1 or "build:" in compose.replace(build, ""):
    raise SystemExit("Expected exactly one app build in compose.yaml")
compose = compose.replace(build, f"    image: {args.image}:{args.version}\n")

args.output.mkdir(parents=True, exist_ok=True)
(args.output / "compose.yaml").write_text(compose, encoding="utf-8", newline="\n")
# The repository's host scripts are published under the asset names that the
# README, the setup scripts, and the Updates page use. The CLI installers are
# here so the README's latest-release links find them; they look up the newest
# CLI release themselves.
for source, asset in (
    ("setup-server.sh", "setup-s2d.sh"), ("setup-server.ps1", "setup-s2d.ps1"),
    ("update-server.sh", "update-s2d.sh"), ("update-server.ps1", "update-s2d.ps1"),
    ("install.sh", "install.sh"), ("install.ps1", "install.ps1"),
):
    shutil.copyfile(ROOT / "scripts" / source, args.output / asset)
