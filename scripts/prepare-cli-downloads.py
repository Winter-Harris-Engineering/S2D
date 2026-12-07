#!/usr/bin/env python3
"""Stage a static release mirror for --release-api tests from verified CLI release sets.

The mirror serves releases/index.json as the release list (see
scripts/testdata/cli_release_server.py), releases/tags/TAG for each release, and
the assets under assets/TAG/. Server releases hold only a Compose file, so the
CLI and its installers must skip them.
"""

import argparse
import hashlib
import json
import re
import shutil
import tempfile
from pathlib import Path
from urllib.parse import urlsplit


ASSETS = (
    "s2d-linux-amd64",
    "s2d-linux-arm64",
    "s2d-windows-amd64.exe",
    "s2d-windows-arm64.exe",
    "install.sh",
    "install.ps1",
)
STABLE = r"(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)"


def verify(release_dir: Path) -> None:
    sums_path = release_dir / "SHA256SUMS"
    if not sums_path.is_file() or sums_path.is_symlink():
        raise ValueError("release is missing a regular SHA256SUMS file")
    lines = sums_path.read_text(encoding="ascii").splitlines()
    checksums = {}
    for line in lines:
        match = re.fullmatch(r"([0-9a-fA-F]{64})  ([A-Za-z0-9._-]+)", line)
        if not match or match.group(2) in checksums:
            raise ValueError("invalid or duplicate SHA256SUMS entry")
        checksums[match.group(2)] = match.group(1).lower()
    if set(checksums) != set(ASSETS):
        raise ValueError("SHA256SUMS must list exactly the four binaries and two installers")
    for name in ASSETS:
        asset = release_dir / name
        if not asset.is_file() or asset.is_symlink():
            raise ValueError(f"release is missing regular asset {name}")
        digest_state = hashlib.sha256()
        with asset.open("rb") as stream:
            while block := stream.read(1 << 20):
                digest_state.update(block)
        if digest_state.hexdigest() != checksums[name]:
            raise ValueError(f"release checksum mismatch for {name}")


def manifest(tag: str, names: tuple, public_base: str) -> dict:
    return {
        "tag_name": tag,
        "draft": False,
        "prerelease": False,
        "assets": [{"name": name, "browser_download_url": f"{public_base}/assets/{tag}/{name}"} for name in names],
    }


def prepare(output_dir: Path, public_base: str, releases: list, server_tags: list) -> None:
    if any(ord(char) < 32 for char in public_base):
        raise ValueError("public base URL contains control characters")
    parsed = urlsplit(public_base.rstrip("/"))
    if (
        parsed.scheme != "https"
        and not (parsed.scheme == "http" and parsed.hostname in ("localhost", "127.0.0.1", "::1"))
    ) or not parsed.netloc or parsed.username or parsed.password or parsed.query or parsed.fragment:
        raise ValueError("public base must be an HTTPS URL without credentials or query")
    public_base = public_base.rstrip("/")
    if output_dir.exists():
        raise FileExistsError(f"output directory already exists: {output_dir}")
    tags = [tag for tag, _ in releases] + server_tags
    if not releases or len(set(tags)) != len(tags):
        raise ValueError("give at least one CLI release and no tag twice")
    for tag, release_dir in releases:
        if not re.fullmatch(f"(cli-)?v{STABLE}", tag):
            raise ValueError(f"CLI release tag must be cli-vX.Y.Z or vX.Y.Z: {tag}")
        verify(release_dir)
    for tag in server_tags:
        if not re.fullmatch(f"v{STABLE}", tag):
            raise ValueError(f"server release tag must be vX.Y.Z: {tag}")

    output_dir.parent.mkdir(parents=True, exist_ok=True)
    staged = Path(tempfile.mkdtemp(prefix=".s2d-downloads-", dir=output_dir.parent))
    try:
        (staged / "releases" / "tags").mkdir(parents=True)
        listed = []
        for tag in server_tags:
            (staged / "assets" / tag).mkdir(parents=True)
            (staged / "assets" / tag / "compose.yaml").write_text("services: {}\n", encoding="utf-8")
            listed.append(manifest(tag, ("compose.yaml",), public_base))
        for tag, release_dir in releases:
            assets_dir = staged / "assets" / tag
            assets_dir.mkdir(parents=True)
            for name in (*ASSETS, "SHA256SUMS"):
                shutil.copy2(release_dir / name, assets_dir / name)
            listed.append(manifest(tag, (*ASSETS, "SHA256SUMS"), public_base))
        for release in listed:
            encoded = json.dumps(release, indent=2).encode() + b"\n"
            (staged / "releases" / "tags" / release["tag_name"]).write_bytes(encoded)
        (staged / "releases" / "index.json").write_bytes(json.dumps(listed, indent=2).encode() + b"\n")
        staged.replace(output_dir)
    finally:
        if staged.exists():
            shutil.rmtree(staged)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("output_dir", type=Path)
    parser.add_argument("public_base")
    parser.add_argument("--release", nargs=2, action="append", default=[], metavar=("TAG", "RELEASE_DIR"),
                        help="a verified CLI release set, tagged cli-vX.Y.Z or vX.Y.Z")
    parser.add_argument("--server-release", action="append", default=[], metavar="TAG",
                        help="a server release vX.Y.Z without the CLI; listed before the CLI releases")
    args = parser.parse_args()
    try:
        prepare(args.output_dir, args.public_base, [(tag, Path(path)) for tag, path in args.release], args.server_release)
    except (OSError, ValueError) as error:
        parser.exit(1, f"prepare-cli-downloads: {error}\n")
    print(f"Prepared the release mirror at {args.output_dir}")
