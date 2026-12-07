#!/usr/bin/env bash
set -euo pipefail

PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TEMP_DIR="$(mktemp -d /tmp/s2d-cli-update.XXXXXX)"
SERVER_PID=""
cleanup() {
  if [[ -n "$SERVER_PID" ]]; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf -- "$TEMP_DIR"
}
trap cleanup EXIT

cd "$PROJECT_ROOT"
case "$(uname -m)" in
  x86_64|amd64) HOST_ARCH=amd64 ;;
  aarch64|arm64) HOST_ARCH=arm64 ;;
  *) echo 'CLI release E2E requires an AMD64 or ARM64 host' >&2; exit 1 ;;
esac
HOST_ASSET="s2d-linux-$HOST_ARCH"
[[ -x "bin/cli/$HOST_ASSET" ]] || make cli
CURRENT_VERSION="$("bin/cli/$HOST_ASSET" version --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["version"])')"
# The candidate is the next CLI release. Server releases in the next minor
# series are newer still, and the CLI and its installers must skip them.
read -r CANDIDATE_VERSION SERVER_SERIES < <(python3 - "$CURRENT_VERSION" <<'PY'
import sys
major, minor, patch = map(int, sys.argv[1].split('.'))
print(f'{major}.{minor}.{patch + 1} {major}.{minor + 1}')
PY
)
mkdir -p "$TEMP_DIR/release" "$TEMP_DIR/public"
for platform in linux-amd64 linux-arm64 windows-amd64 windows-arm64; do
  GOOS="${platform%-*}"
  GOARCH="${platform#*-}"
  ASSET="s2d-$platform"
  [[ "$GOOS" == windows ]] && ASSET+='.exe'
  CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" go build -trimpath -ldflags="-s -w -X s2d/internal/cli.Version=$CANDIDATE_VERSION" -o "$TEMP_DIR/release/$ASSET" ./cmd/s2d
done
(cd "$TEMP_DIR/release" && sha256sum s2d-linux-amd64 s2d-linux-arm64 s2d-windows-amd64.exe s2d-windows-arm64.exe > SHA256SUMS)
# The current version stands in for a release from before the split, when vX.Y.Z
# releases carried the CLI.
scripts/package-cli-release.sh "$CURRENT_VERSION" "$TEMP_DIR/package"
python3 scripts/testdata/cli_release_server.py "$TEMP_DIR/public" "$TEMP_DIR/port" &
SERVER_PID=$!
for _ in {1..40}; do
  [[ -s "$TEMP_DIR/port" ]] && break
  kill -0 "$SERVER_PID" 2>/dev/null || { echo 'CLI release fixture exited' >&2; exit 1; }
  sleep 0.1
done
[[ -s "$TEMP_DIR/port" ]] || { echo 'CLI release fixture did not start' >&2; exit 1; }
PUBLIC_BASE="http://127.0.0.1:$(cat "$TEMP_DIR/port")/downloads/s2d-cli"
RELEASE_API="$PUBLIC_BASE/releases"
# The server releases fill the first page of the list, so the candidate is on
# the second.
SERVER_RELEASES=()
for index in $(seq 0 104); do
  SERVER_RELEASES+=(--server-release "v$SERVER_SERIES.$index")
done
python3 scripts/prepare-cli-downloads.py "$TEMP_DIR/public/downloads/s2d-cli" "$PUBLIC_BASE" "${SERVER_RELEASES[@]}" \
  --release "v$CURRENT_VERSION" "$TEMP_DIR/package" --release "cli-v$CANDIDATE_VERSION" "$TEMP_DIR/release"
cp -a "$TEMP_DIR/release" "$TEMP_DIR/release-bad"
printf 'corrupt' >> "$TEMP_DIR/release-bad/$HOST_ASSET"
if python3 scripts/prepare-cli-downloads.py "$TEMP_DIR/public/downloads/invalid" "$PUBLIC_BASE" --release "cli-v$CANDIDATE_VERSION" "$TEMP_DIR/release-bad"; then
  echo 'Corrupt release set unexpectedly prepared for publication' >&2
  exit 1
fi
[[ ! -e "$TEMP_DIR/public/downloads/invalid" ]] || { echo 'Failed publication left a visible download tree' >&2; exit 1; }

mkdir -p "$TEMP_DIR/home"
# Install the way the README does: piped into bash.
cat scripts/install.sh | HOME="$TEMP_DIR/home" bash -s -- --release-api "$RELEASE_API" --install-dir "$TEMP_DIR/installed"
[[ "$("$TEMP_DIR/installed/s2d" version --json)" == "{\"version\":\"$CANDIDATE_VERSION\"}" ]]
grep -q "export PATH=.*$TEMP_DIR/installed" "$TEMP_DIR/home/.profile"
[[ "$(HOME="$TEMP_DIR/home" bash --login -c 'command -v s2d')" == "$TEMP_DIR/installed/s2d" ]]
cat scripts/install.sh | HOME="$TEMP_DIR/home" sh -s -- --version "$CANDIDATE_VERSION" --release-api "$RELEASE_API" --install-dir "$TEMP_DIR/pinned"
[[ "$("$TEMP_DIR/pinned/s2d" version --json)" == "{\"version\":\"$CANDIDATE_VERSION\"}" ]]
# A download that stops early installs nothing: mid-script, and with the closing
# call to main missing.
INSTALLER_SIZE="$(wc -c <scripts/install.sh)"
for cut in 200 $((INSTALLER_SIZE / 2)) $((INSTALLER_SIZE - 27)); do
  head -c "$cut" scripts/install.sh | HOME="$TEMP_DIR/home" bash -s -- --release-api "$RELEASE_API" --install-dir "$TEMP_DIR/truncated" >/dev/null 2>&1 || true
  [[ ! -e "$TEMP_DIR/truncated" ]] || { echo "A truncated installer ($cut bytes) created $TEMP_DIR/truncated" >&2; exit 1; }
done
cat scripts/install.sh | HOME="$TEMP_DIR/home" sh -s -- --version "v$CURRENT_VERSION" --release-api "$RELEASE_API" --install-dir "$TEMP_DIR/pinned-combined"
[[ "$("$TEMP_DIR/pinned-combined/s2d" version --json)" == "{\"version\":\"$CURRENT_VERSION\"}" ]]
if cat scripts/install.sh | HOME="$TEMP_DIR/home" sh -s -- --version "$SERVER_SERIES.0" --release-api "$RELEASE_API" --install-dir "$TEMP_DIR/pinned-server" 2> "$TEMP_DIR/pinned-server.err"; then
  echo 'A server release was installed as the CLI' >&2
  exit 1
fi
grep -q "No CLI release $SERVER_SERIES.0 is published" "$TEMP_DIR/pinned-server.err"
[[ ! -e "$TEMP_DIR/pinned-server/s2d" ]]

mkdir -p "$TEMP_DIR/updating" "$TEMP_DIR/failure"
cp "bin/cli/$HOST_ASSET" "$TEMP_DIR/updating/s2d"
cp "bin/cli/$HOST_ASSET" "$TEMP_DIR/failure/s2d"
"$TEMP_DIR/updating/s2d" update --check --release-api "$RELEASE_API" | grep -q "Available: $CANDIDATE_VERSION"
"$TEMP_DIR/updating/s2d" update --version "$CANDIDATE_VERSION" --release-api "$RELEASE_API"
[[ "$("$TEMP_DIR/updating/s2d" version --json)" == "{\"version\":\"$CANDIDATE_VERSION\"}" ]]
"$TEMP_DIR/updating/s2d" update --release-api "$RELEASE_API" | grep -q 'already installed'
# A pinned downgrade reads the release from before the split; then update returns
# to the newest CLI release.
"$TEMP_DIR/updating/s2d" update --version "$CURRENT_VERSION" --release-api "$RELEASE_API" | grep -q "to v$CURRENT_VERSION"
[[ "$("$TEMP_DIR/updating/s2d" version --json)" == "{\"version\":\"$CURRENT_VERSION\"}" ]]
"$TEMP_DIR/updating/s2d" update --release-api "$RELEASE_API" | grep -q "to v$CANDIDATE_VERSION"
[[ "$("$TEMP_DIR/updating/s2d" version --json)" == "{\"version\":\"$CANDIDATE_VERSION\"}" ]]
if "$TEMP_DIR/updating/s2d" update --version "$SERVER_SERIES.0" --release-api "$RELEASE_API" 2> "$TEMP_DIR/server-update.err"; then
  echo 'A server release was installed as the CLI' >&2
  exit 1
fi
grep -q "no CLI release $SERVER_SERIES.0 is published" "$TEMP_DIR/server-update.err"

# Exercise machine output with the actual self-replacing binary as well.
mkdir -p "$TEMP_DIR/json-updating"
cp "bin/cli/$HOST_ASSET" "$TEMP_DIR/json-updating/s2d"
"$TEMP_DIR/json-updating/s2d" update --check --release-api "$RELEASE_API" --json > "$TEMP_DIR/check.json" 2> "$TEMP_DIR/json-stderr"
[[ ! -s "$TEMP_DIR/json-stderr" ]]
"$TEMP_DIR/json-updating/s2d" update --version "$CANDIDATE_VERSION" --release-api "$RELEASE_API" --json > "$TEMP_DIR/update.json" 2> "$TEMP_DIR/json-stderr"
[[ ! -s "$TEMP_DIR/json-stderr" ]]
[[ "$("$TEMP_DIR/json-updating/s2d" version --json)" == "{\"version\":\"$CANDIDATE_VERSION\"}" ]]
"$TEMP_DIR/json-updating/s2d" update --release-api "$RELEASE_API" --json > "$TEMP_DIR/unchanged.json" 2> "$TEMP_DIR/json-stderr"
[[ ! -s "$TEMP_DIR/json-stderr" ]]
python3 - "$TEMP_DIR" "$CURRENT_VERSION" "$CANDIDATE_VERSION" <<'PYJSON'
import json,sys,pathlib
root,current,target=sys.argv[1:]
for filename,state,installed in [('check.json','checked',current),('update.json','updated',current),('unchanged.json','unchanged',target)]:
    assert json.loads((pathlib.Path(root)/filename).read_text()) == {'currentVersion':installed,'targetVersion':target,'status':state}
PYJSON

BEFORE="$(sha256sum "$TEMP_DIR/failure/s2d")"
printf '%064d  %s\n' 0 "$HOST_ASSET" > "$TEMP_DIR/public/downloads/s2d-cli/assets/cli-v$CANDIDATE_VERSION/SHA256SUMS"
if "$TEMP_DIR/failure/s2d" update --release-api "$RELEASE_API" --json > "$TEMP_DIR/failed-stdout" 2> "$TEMP_DIR/failed-stderr"; then
  echo 'Corrupt CLI release unexpectedly installed' >&2
  exit 1
fi
[[ ! -s "$TEMP_DIR/failed-stdout" ]]
python3 - "$TEMP_DIR/failed-stderr" <<'PYJSON'
import json,sys
error=json.load(open(sys.argv[1]))
assert 'SHA256' in error['error']
PYJSON
AFTER="$(sha256sum "$TEMP_DIR/failure/s2d")"
[[ "$BEFORE" == "$AFTER" ]] || { echo 'Failed update changed the installed CLI' >&2; exit 1; }
echo 'CLI release E2E passed: package, paged mixed release list, install, pinned installs of both tag forms, human/JSON check/update/unchanged/error contracts, pinned update and downgrade, server releases skipped, checksum failure, retained binary'
