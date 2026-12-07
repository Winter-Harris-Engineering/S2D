#!/usr/bin/env python3
"""Stage a public, static CLI download tree from a verified release set."""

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


def prepare(version: str, release_dir: Path, output_dir: Path, public_base: str) -> None:
    if not re.fullmatch(r"(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)", version):
        raise ValueError("version must be X.Y.Z")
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
        digest = digest_state.hexdigest()
        if digest != checksums[name]:
            raise ValueError(f"release checksum mismatch for {name}")

    output_dir.parent.mkdir(parents=True, exist_ok=True)
    staged = Path(tempfile.mkdtemp(prefix=".s2d-downloads-", dir=output_dir.parent))
    try:
        assets_dir = staged / "assets" / f"v{version}"
        assets_dir.mkdir(parents=True)
        for name in (*ASSETS, "SHA256SUMS"):
            shutil.copy2(release_dir / name, assets_dir / name)
        for name in ("install.sh", "install.ps1"):
            shutil.copy2(release_dir / name, staged / name)
        manifest = {
            "tag_name": f"v{version}",
            "draft": False,
            "prerelease": False,
            "assets": [
                {
                    "name": name,
                    "browser_download_url": f"{public_base}/assets/v{version}/{name}",
                }
                for name in (*ASSETS, "SHA256SUMS")
            ],
        }
        encoded = json.dumps(manifest, indent=2).encode() + b"\n"
        (staged / "releases" / "tags").mkdir(parents=True)
        (staged / "releases" / "tags" / f"v{version}").write_bytes(encoded)
        (staged / "releases" / "latest").write_bytes(encoded)
        staged.replace(output_dir)
    finally:
        if staged.exists():
            shutil.rmtree(staged)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("version")
    parser.add_argument("release_dir", type=Path)
    parser.add_argument("output_dir", type=Path)
    parser.add_argument("public_base")
    args = parser.parse_args()
    try:
        prepare(args.version, args.release_dir, args.output_dir, args.public_base)
    except (OSError, ValueError) as error:
        parser.exit(1, f"prepare-cli-downloads: {error}\n")
    print(f"Prepared public CLI downloads at {args.output_dir}")
