#!/usr/bin/env python3
"""Write the license notices for third-party software that S2D distributes.

The notices cover the Go standard library and Go modules linked into s2d-server
and the s2d CLI on every release platform, and the production npm packages that
the web application bundles. Each entry reproduces the license, NOTICE, and
PATENTS files that the package ships.

Run it from a checkout with the Go toolchain on PATH, after `npm ci` (or
`npm ci --omit=dev`) in web/.
"""

import argparse
import json
import os
import re
import subprocess
import sys
from pathlib import Path


ROOT = Path(__file__).resolve().parent.parent
PLATFORMS = (("linux", "amd64"), ("linux", "arm64"), ("windows", "amd64"), ("windows", "arm64"))
COMMANDS = {"s2d-server": "./cmd/s2d-server", "s2d CLI": "./cmd/s2d"}
NOTICE_NAME = re.compile(r"(?i)^(licen[cs]e|copying|copyright|notice|patents)([._-].*)?$")
RULE = "=" * 80


def notice_files(directory):
    """Return (name, text) for each license-like file at a package's root."""
    files = []
    for path in sorted(Path(directory).iterdir(), key=lambda item: item.name.lower()):
        if path.is_file() and NOTICE_NAME.match(path.name):
            files.append((path.name, path.read_text(encoding="utf-8", errors="replace").strip()))
    return files


def go(*args, env=None):
    return subprocess.run(["go", *args], cwd=ROOT, env=env, check=True, capture_output=True, text=True).stdout.strip()


def go_entries():
    """Collect linked Go modules for every release command and platform."""
    used_by = {}
    for goos, goarch in PLATFORMS:
        env = dict(os.environ, GOOS=goos, GOARCH=goarch, CGO_ENABLED="0")
        for command, package in COMMANDS.items():
            listing = go("list", "-deps", "-f",
                         "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}",
                         package, env=env)
            for line in filter(None, listing.splitlines()):
                path, version, directory = line.split("\t")
                used_by.setdefault((path, version, directory), set()).add(command)

    goroot = go("env", "GOROOT")
    entries = [{
        "name": "Go standard library", "version": go("env", "GOVERSION"),
        "used_by": set(COMMANDS), "files": notice_files(goroot),
    }]
    for (path, version, directory), commands in sorted(used_by.items()):
        files = notice_files(directory)
        if not files:
            raise SystemExit(f"Go module {path} {version} has no license file in {directory}")
        entries.append({"name": path, "version": version, "used_by": commands, "files": files})
    return entries


def declared_license(manifest):
    """Read the SPDX license from package.json, including the legacy forms."""
    declared = manifest.get("license")
    if isinstance(declared, dict):
        declared = declared.get("type")
    if not declared and isinstance(manifest.get("licenses"), list):
        declared = " OR ".join(item["type"] for item in manifest["licenses"] if isinstance(item, dict) and item.get("type"))
    return declared or None


def npm_entries():
    """Collect production packages from the web lockfile and node_modules."""
    lock = json.loads((ROOT / "web" / "package-lock.json").read_text(encoding="utf-8"))
    entries = []
    for key, meta in sorted(lock["packages"].items()):
        # Development-only packages build and test the app but are not shipped.
        if not key or meta.get("dev") or meta.get("devOptional") or meta.get("link"):
            continue
        directory = ROOT / "web" / key
        if not directory.is_dir():
            raise SystemExit(f"{key} is missing; run npm ci in web/ before generating notices")
        name = key.rsplit("node_modules/", 1)[1]
        files = notice_files(directory)
        manifest = json.loads((directory / "package.json").read_text(encoding="utf-8"))
        declared = declared_license(manifest) or meta.get("license")
        if not files:
            if not declared:
                raise SystemExit(f"npm package {name} declares no license and ships no license file")
            print(f"warning: {name} ships no license file; recording its declared license {declared}", file=sys.stderr)
            author = manifest.get("author")
            if isinstance(author, dict):
                author = author.get("name")
            note = f"This package ships no license file. Its package.json declares the license: {declared}"
            if author:
                note += f"\nAuthor: {author}"
            files = [("package.json", note)]
        entries.append({"name": name, "version": manifest.get("version", meta["version"]),
                        "used_by": {"web application"}, "license": declared, "files": files})
    return entries


def render(entries):
    lines = [
        "S2D third-party notices",
        "=======================",
        "",
        "S2D is distributed under the MIT License; see LICENSE. The S2D server, the s2d",
        "CLI, and the S2D web application include the third-party software listed",
        "below. Each component is distributed under its own license, reproduced here.",
        "",
        "Generated by scripts/third-party-notices.py for "
        + ", ".join(f"{goos}/{goarch}" for goos, goarch in PLATFORMS) + ".",
        "",
        "Contents",
        "--------",
    ]
    for entry in entries:
        license_name = f" ({entry['license']})" if entry.get("license") else ""
        lines.append(f"- {entry['name']} {entry['version']}{license_name}")
    for entry in entries:
        lines += ["", RULE, f"{entry['name']} {entry['version']}",
                  "Used by: " + ", ".join(sorted(entry["used_by"])), RULE]
        for filename, text in entry["files"]:
            lines += ["", f"--- {filename} ---", "", text]
    return "\n".join(lines) + "\n"


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--output", type=Path, required=True, help="notices file to write")
    args = parser.parse_args()
    entries = go_entries() + npm_entries()
    args.output.parent.mkdir(parents=True, exist_ok=True)
    args.output.write_text(render(entries), encoding="utf-8", newline="\n")
    print(f"Wrote notices for {len(entries)} components to {args.output}")


if __name__ == "__main__":
    main()
