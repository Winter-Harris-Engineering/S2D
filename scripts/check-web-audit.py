#!/usr/bin/env python3
"""Gate web dependencies while allowing only the known unpatched dev-tool advisory."""

import json
import os
import subprocess
from pathlib import Path


WEB = Path(__file__).resolve().parent.parent / "web"
KNOWN_DEV_ADVISORY = "GHSA-fc5q-39xc-vjpf"


def audit(*options):
    npm = "npm.cmd" if os.name == "nt" else "npm"
    result = subprocess.run([npm, "audit", "--json", *options], cwd=WEB,
                            capture_output=True, text=True, check=False)
    try:
        report = json.loads(result.stdout)
        vulnerabilities = report["vulnerabilities"]
    except (ValueError, KeyError, TypeError) as error:
        raise SystemExit("npm audit did not return a vulnerability report: " + result.stderr[-300:]) from error
    if result.returncode not in (0, 1) or "error" in report:
        raise SystemExit("npm audit failed: " + result.stderr[-300:])
    return vulnerabilities, result.returncode


production, production_exit = audit("--omit=dev")
if production_exit or production:
    raise SystemExit("Production web dependencies have npm audit findings")

all_dependencies, _ = audit()
direct_advisories = {
    advisory["url"].rsplit("/", 1)[-1]
    for finding in all_dependencies.values()
    for advisory in finding["via"]
    if isinstance(advisory, dict)
}
if all_dependencies and direct_advisories != {KNOWN_DEV_ADVISORY}:
    raise SystemExit("Unexpected development dependency advisory: " + ", ".join(sorted(direct_advisories)))


explained = {
    name for name, finding in all_dependencies.items()
    if any(isinstance(cause, dict) for cause in finding["via"])
}
while True:
    next_explained = explained | {
        name for name, finding in all_dependencies.items()
        if any(isinstance(cause, str) and cause in explained for cause in finding["via"])
    }
    if next_explained == explained:
        break
    explained = next_explained
if explained != set(all_dependencies):
    raise SystemExit("A development dependency finding is not explained by the known advisory")
print("Production web audit clean; full audit has " +
      ("only known unpatched Picomatch dev-tool advisory" if all_dependencies else "no findings"))
