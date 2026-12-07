#!/usr/bin/env bash
# Run the server setup script the ways the README and hosting guide show: piped
# from a download, with the prompt or a hostname argument, and as a saved file.
# It serves freshly packaged release assets on loopback and needs no Docker.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TEMP_DIR="$(mktemp -d /tmp/s2d-setup-e2e.XXXXXX)"
HTTP_PID=""
cleanup() {
  if [[ -n "$HTTP_PID" ]]; then
    kill "$HTTP_PID" 2>/dev/null || true
    wait "$HTTP_PID" 2>/dev/null || true
  fi
  rm -rf -- "$TEMP_DIR"
}
trap cleanup EXIT

for tool in curl python3 script setsid; do
  command -v "$tool" >/dev/null || { echo "e2e-setup.sh requires $tool" >&2; exit 1; }
done

ASSETS="$TEMP_DIR/assets"
python3 "$ROOT/scripts/package-server-release.py" 0.0.0 registry.example.test/s2d "$ASSETS"
PORT="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()')"
python3 -m http.server "$PORT" --bind 127.0.0.1 --directory "$ASSETS" >"$TEMP_DIR/http.log" 2>&1 &
HTTP_PID=$!
BASE="http://127.0.0.1:$PORT"
curl --retry 10 --retry-connrefused --fail --silent --show-error "$BASE/setup-s2d.sh" >/dev/null
export S2D_COMPOSE_URL="$BASE/compose.yaml"
PIPED="curl -fsSL '$BASE/setup-s2d.sh' | bash"

installed() { # FOLDER ORIGIN
  cmp "$ASSETS/compose.yaml" "$1/compose.yaml"
  cmp "$ASSETS/update-s2d.sh" "$1/update-s2d.sh"
  test -x "$1/update-s2d.sh"
  [[ "$(cat "$1/.env")" == "S2D_PUBLIC_URL=$2" ]]
  [[ "$(find "$1" -mindepth 1 -printf '%f\n' | LC_ALL=C sort | tr '\n' ' ')" == '.env compose.yaml update-s2d.sh ' ]]
}
untouched() { # FOLDER
  [[ -z "$(find "$1" -mindepth 1)" ]] || { echo "Setup left files in $1" >&2; exit 1; }
}

# The README command: piped, asking for the hostname on the terminal. script(1)
# gives the pipeline a terminal and types the answer into it.
mkdir "$TEMP_DIR/prompted"
(cd "$TEMP_DIR/prompted" && printf 'https://s2d.example.com/\n' | script -qec "$PIPED" /dev/null) >"$TEMP_DIR/prompted.log"
grep -q 'S2D server hostname' "$TEMP_DIR/prompted.log"
installed "$TEMP_DIR/prompted" https://s2d.example.com

# Piped with the hostname as an argument, which needs no terminal.
mkdir "$TEMP_DIR/argument"
(cd "$TEMP_DIR/argument" && curl -fsSL "$BASE/setup-s2d.sh" | bash -s -- s2d.example.com:8443)
installed "$TEMP_DIR/argument" https://s2d.example.com:8443

# A saved copy still reads the answer from standard input.
mkdir "$TEMP_DIR/saved"
(cd "$TEMP_DIR/saved" && printf 's2d.example.com\n' | bash "$ASSETS/setup-s2d.sh")
installed "$TEMP_DIR/saved" https://s2d.example.com

# Piped without a terminal or an argument, setup explains how to pass the hostname.
mkdir "$TEMP_DIR/no-terminal"
if (cd "$TEMP_DIR/no-terminal" && setsid -w bash -c "$PIPED" </dev/null 2>"$TEMP_DIR/no-terminal.err"); then
  echo 'Piped setup ran without a hostname' >&2
  exit 1
fi
grep -q 'bash -s -- s2d.example.com' "$TEMP_DIR/no-terminal.err"
untouched "$TEMP_DIR/no-terminal"

mkdir "$TEMP_DIR/invalid"
if (cd "$TEMP_DIR/invalid" && curl -fsSL "$BASE/setup-s2d.sh" | bash -s -- https://example.com/path 2>/dev/null); then
  echo 'Piped setup accepted a hostname with a path' >&2
  exit 1
fi
untouched "$TEMP_DIR/invalid"

# A download that stops early runs nothing: mid-script, and with the closing
# call to main missing.
SIZE="$(wc -c <"$ASSETS/setup-s2d.sh")"
for cut in 100 $((SIZE / 2)) $((SIZE - 12)); do
  mkdir "$TEMP_DIR/truncated-$cut"
  (cd "$TEMP_DIR/truncated-$cut" && head -c "$cut" "$ASSETS/setup-s2d.sh" | bash -s -- s2d.example.com >/dev/null 2>&1) || true
  untouched "$TEMP_DIR/truncated-$cut"
done
echo 'Setup E2E passed: piped with prompt and argument, saved file, no terminal, invalid hostname, truncated download'
