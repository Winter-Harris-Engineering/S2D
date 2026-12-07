#!/bin/sh
# The public one-liner pipes this script into a shell; the verified installer
# uses Bash.
exec bash -s -- "$@" <<'S2D_INSTALL_BASH'
#!/usr/bin/env bash
set -euo pipefail

# Everything runs from main, so a download that stops early runs nothing. The
# body is not indented, so its Python here-documents keep their layout.
main() {
RELEASE_API="${S2D_RELEASE_API:-https://api.github.com/repos/Winter-Harris-Engineering/S2D/releases}"
INSTALL_DIR="${S2D_INSTALL_DIR:-$HOME/.local/bin}"
VERSION=""

usage() {
  echo 'Usage: install.sh [--version X.Y.Z] [--install-dir PATH] [--release-api URL]' >&2
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version|--install-dir|--release-api)
      [[ $# -ge 2 ]] || { usage; exit 2; }
      case "$1" in
        --version) VERSION="$2" ;;
        --install-dir) INSTALL_DIR="$2" ;;
        --release-api) RELEASE_API="$2" ;;
      esac
      shift 2 ;;
    *) usage; exit 2 ;;
  esac
done

for tool in curl python3 sha256sum; do
  command -v "$tool" >/dev/null || { echo "install.sh requires $tool" >&2; exit 1; }
done

case "$(uname -s)" in
  Linux) PLATFORM=linux ;;
  *) echo 'This installer supports Linux; use install.ps1 on Windows.' >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) echo 'No s2d CLI release exists for this CPU architecture.' >&2; exit 1 ;;
esac
ASSET="s2d-$PLATFORM-$ARCH"

RELEASE_BASE="$(python3 - "$RELEASE_API" "$VERSION" <<'PY'
import ipaddress
import re
import sys
from urllib.parse import urlsplit

base, version = sys.argv[1:]
parsed = urlsplit(base)
host = parsed.hostname or ''
try:
    loopback = ipaddress.ip_address(host).is_loopback
except ValueError:
    loopback = host == 'localhost'
if parsed.username or parsed.password or parsed.query or parsed.fragment or not parsed.path.endswith('/releases') or (parsed.scheme != 'https' and not (parsed.scheme == 'http' and loopback)):
    raise SystemExit('release API must be an HTTPS /releases URL without credentials or query')
if version and not re.fullmatch(r'v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)', version):
    raise SystemExit('version must be X.Y.Z')
print(base.rstrip('/'))
PY
)"
VERSION="${VERSION#v}"

mkdir -p -- "$INSTALL_DIR"
INSTALL_DIR="$(cd "$INSTALL_DIR" && pwd -P)"
TEMP_DIR="$(mktemp -d "$INSTALL_DIR/.s2d-install.XXXXXX")"
trap 'rm -rf -- "$TEMP_DIR"' EXIT

# Prints the HTTP status and saves the body, so a missing tag can be told apart.
fetch_release_json() {
  curl --silent --show-error --max-time 30 --max-filesize 8388608 --output "$2" --write-out '%{http_code}' "$1"
}

# CLI releases are tagged cli-vX.Y.Z. A vX.Y.Z release is a server release, and
# counts only when it includes the CLI, as releases did before the two were
# released separately. The list is not ordered by version, so read every page.
RELEASE_FILES=()
if [[ -z "$VERSION" ]]; then
  for page in {1..10}; do
    RELEASE_FILES+=("$TEMP_DIR/releases-$page.json")
    STATUS="$(fetch_release_json "$RELEASE_BASE?per_page=100&page=$page" "${RELEASE_FILES[-1]}")"
    [[ "$STATUS" == 200 ]] || { echo "Release list request returned HTTP $STATUS" >&2; exit 1; }
    COUNT="$(python3 -c 'import json,sys; print(len(json.load(open(sys.argv[1], encoding="utf-8"))))' "${RELEASE_FILES[-1]}")"
    [[ "$COUNT" == 100 ]] || break
  done
else
  for tag in "cli-v$VERSION" "v$VERSION"; do
    STATUS="$(fetch_release_json "$RELEASE_BASE/tags/$tag" "$TEMP_DIR/release.json")"
    [[ "$STATUS" == 404 ]] || break
  done
  [[ "$STATUS" == 200 || "$STATUS" == 404 ]] || { echo "Release request returned HTTP $STATUS" >&2; exit 1; }
  [[ "$STATUS" == 200 ]] || { echo "No CLI release $VERSION is published for this platform" >&2; exit 1; }
  RELEASE_FILES=("$TEMP_DIR/release.json")
fi

mapfile -t RELEASE_INFO < <(python3 - "$RELEASE_API" "$ASSET" "$VERSION" "${RELEASE_FILES[@]}" <<'PY'
import json
import re
import sys
from urllib.parse import urlsplit

base, binary, requested, *paths = sys.argv[1:]
STABLE = r'(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)'

def includes(release, name):
    return any(item.get('name') == name for item in release.get('assets', []))

def cli_version(release):
    tag = release.get('tag_name', '')
    match = re.fullmatch('cli-v' + STABLE, tag) or (re.fullmatch('v' + STABLE, tag) if includes(release, binary) else None)
    if not match or release.get('draft') or release.get('prerelease'):
        return None
    return tuple(int(part) for part in match.groups())

if requested:
    release = json.load(open(paths[0], encoding='utf-8'))
    if release.get('tag_name', '').startswith('v') and not includes(release, binary):
        raise SystemExit('No CLI release ' + requested + ' is published for this platform')
    if not cli_version(release):
        raise SystemExit('release is not a stable s2d version')
else:
    candidates = []
    for path in paths:
        for release in json.load(open(path, encoding='utf-8')):
            version = cli_version(release)
            if version:
                candidates.append((version, release.get('tag_name', '').startswith('cli-v'), release))
    if not candidates:
        raise SystemExit('no stable CLI release is published')
    release = max(candidates, key=lambda candidate: candidate[:2])[2]
tag = release['tag_name']
version = '.'.join(map(str, cli_version(release)))
if requested and requested != version:
    raise SystemExit('release tag does not match requested version')
assets = release.get('assets', [])
origin = urlsplit(base)
def asset_url(name):
    matches = [item.get('browser_download_url', '') for item in assets if item.get('name') == name]
    if len(matches) != 1:
        raise SystemExit('release must contain exactly one ' + name)
    value = matches[0]
    parsed = urlsplit(value)
    same_origin = origin.netloc != 'api.github.com' and parsed.scheme == origin.scheme and parsed.netloc == origin.netloc and bool(parsed.path)
    repo = origin.path[len('/repos/'):-len('/releases')] if origin.path.startswith('/repos/') and origin.path.endswith('/releases') else ''
    github_asset = (origin.scheme == 'https' and origin.netloc == 'api.github.com'
                    and origin.path == '/repos/' + repo + '/releases' and len(repo.split('/')) == 2
                    and parsed.scheme == 'https' and parsed.netloc == 'github.com'
                    and parsed.path == '/' + repo + '/releases/download/' + tag + '/' + name)
    if any(ord(char) < 32 for char in value) or not (same_origin or github_asset) or parsed.query or parsed.fragment or parsed.username or parsed.password:
        raise SystemExit('unsafe release asset URL for ' + name)
    return value
print(version)
print(asset_url('SHA256SUMS'))
print(asset_url(binary))
PY
)
[[ ${#RELEASE_INFO[@]} -eq 3 ]] || { echo 'Invalid release metadata' >&2; exit 1; }
TARGET_VERSION="${RELEASE_INFO[0]}"
curl --fail --silent --show-error --location --max-redirs 3 --proto-redir '=https' --max-time 30 --max-filesize 65536 "${RELEASE_INFO[1]}" -o "$TEMP_DIR/SHA256SUMS"
EXPECTED="$(awk -v name="$ASSET" '$2 == name { count++; value=$1 } END { if (count == 1) print value }' "$TEMP_DIR/SHA256SUMS")"
[[ "$EXPECTED" =~ ^[[:xdigit:]]{64}$ ]] || { echo "Missing or invalid checksum for $ASSET" >&2; exit 1; }
curl --fail --silent --show-error --location --max-redirs 3 --proto-redir '=https' --max-time 120 --max-filesize 134217728 "${RELEASE_INFO[2]}" -o "$TEMP_DIR/$ASSET"
ACTUAL="$(sha256sum "$TEMP_DIR/$ASSET")"
ACTUAL="${ACTUAL%% *}"
[[ "${ACTUAL,,}" == "${EXPECTED,,}" ]] || { echo 'CLI asset SHA256 mismatch' >&2; exit 1; }
chmod 755 "$TEMP_DIR/$ASSET"
REPORTED="$("$TEMP_DIR/$ASSET" version --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["version"])')"
[[ "$REPORTED" == "$TARGET_VERSION" ]] || { echo 'CLI asset reports the wrong version' >&2; exit 1; }
mv -f -- "$TEMP_DIR/$ASSET" "$INSTALL_DIR/s2d"
echo "Installed s2d v$TARGET_VERSION at $INSTALL_DIR/s2d"
case ":$PATH:" in
  *":$INSTALL_DIR:"*) ;;
  *)
    PROFILE="$HOME/.profile"
    case "${SHELL:-}" in
      */zsh) PROFILE="$HOME/.zprofile" ;;
      */bash)
        if [[ -e "$HOME/.bash_profile" ]]; then
          PROFILE="$HOME/.bash_profile"
        elif [[ -e "$HOME/.bash_login" ]]; then
          PROFILE="$HOME/.bash_login"
        fi ;;
    esac
    python3 - "$PROFILE" "$INSTALL_DIR" <<'PY'
from pathlib import Path
import shlex
import sys

profile, directory = Path(sys.argv[1]), sys.argv[2]
line = 'export PATH=' + shlex.quote(directory) + ':"$PATH"'
existing = profile.read_text(encoding='utf-8') if profile.exists() else ''
if line not in existing.splitlines():
    with profile.open('a', encoding='utf-8') as stream:
        if existing and not existing.endswith('\n'):
            stream.write('\n')
        stream.write('# s2d CLI\n' + line + '\n')
PY
    echo "Added $INSTALL_DIR to $PROFILE. Open a new login shell to use s2d from any directory."
    ;;
esac
}

main "$@"
S2D_INSTALL_BASH
