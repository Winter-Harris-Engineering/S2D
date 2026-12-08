#!/usr/bin/env bash
set -euo pipefail

[[ $# -eq 2 ]] || { echo 'Usage: e2e-hosting.sh X.Y.Z CANDIDATE_IMAGE_REPOSITORY' >&2; exit 2; }
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="$1"
IMAGE="$2"
TEMP_DIR="$(mktemp -d /tmp/s2d-hosting-e2e.XXXXXX)"
PROJECT="s2dhostinge2e${TEMP_DIR##*.}"
PROJECT="${PROJECT,,}"
INSTALL="$TEMP_DIR/install"
ASSETS="$TEMP_DIR/assets"
HTTP_PID=""

installed_compose() {
  (cd "$INSTALL" && docker compose -p "$PROJECT" "$@")
}

cleanup() {
  if [[ -f "$INSTALL/compose.yaml" && -f "$INSTALL/.env" ]]; then
    installed_compose down -v >/dev/null 2>&1 || true
  fi
  if [[ -n "$HTTP_PID" ]]; then
    kill "$HTTP_PID" 2>/dev/null || true
    wait "$HTTP_PID" 2>/dev/null || true
  fi
  if [[ "$TEMP_DIR" == /tmp/s2d-hosting-e2e.* ]]; then rm -rf -- "$TEMP_DIR"; fi
}
trap cleanup EXIT

reserve_port() {
  python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()'
}

ASSET_PORT="$(reserve_port)"
export S2D_HOST_PORT="$(reserve_port)"
export S2D_COMPOSE_URL="http://127.0.0.1:$ASSET_PORT/compose.yaml"
unset S2D_PUBLIC_URL
mkdir "$INSTALL" "$TEMP_DIR/invalid"
python3 "$ROOT/scripts/package-server-release.py" "$VERSION" "$IMAGE" "$ASSETS"
python3 -m http.server "$ASSET_PORT" --bind 127.0.0.1 --directory "$ASSETS" >"$TEMP_DIR/http.log" 2>&1 &
HTTP_PID=$!
curl --retry 10 --retry-connrefused --fail --silent --show-error "$S2D_COMPOSE_URL" >/dev/null

if (cd "$TEMP_DIR/invalid" && printf 'https://example.com/path\n' | bash "$ASSETS/setup-s2d.sh"); then
  echo 'Setup accepted a hostname with a path' >&2
  exit 1
fi
test ! -e "$TEMP_DIR/invalid/compose.yaml"
test ! -e "$TEMP_DIR/invalid/.env"
if (cd "$TEMP_DIR/invalid" && printf 's2d.example.com\n' |
  S2D_COMPOSE_URL="$S2D_COMPOSE_URL/missing" bash "$ASSETS/setup-s2d.sh"); then
  echo 'Setup accepted a failed download' >&2
  exit 1
fi
test ! -e "$TEMP_DIR/invalid/compose.yaml"
test ! -e "$TEMP_DIR/invalid/.env"

# Install the way the README does: the setup script piped from the release.
(cd "$INSTALL" && curl -fsSL "http://127.0.0.1:$ASSET_PORT/setup-s2d.sh" | bash -s -- https://s2d.example.com/)
cmp "$ASSETS/compose.yaml" "$INSTALL/compose.yaml"
cmp "$ASSETS/update-s2d.sh" "$INSTALL/update-s2d.sh"
test -x "$INSTALL/update-s2d.sh"
grep -Fx 'S2D_PUBLIC_URL=https://s2d.example.com' "$INSTALL/.env"
if (cd "$INSTALL" && printf 'other.example.com\n' | bash "$ASSETS/setup-s2d.sh"); then
  echo 'Setup accepted an existing installation' >&2
  exit 1
fi
grep -Fx 'S2D_PUBLIC_URL=https://s2d.example.com' "$INSTALL/.env"

installed_compose config --format json | jq -e --arg image "$IMAGE" --arg version "$VERSION" '
  (.services | keys) == ["s2d"]
  and .services.s2d.image == ($image + ":" + $version)
  and (.services.s2d | has("build") | not)
  and ([.services.s2d.volumes[]?.source] | all(. != "/var/run/docker.sock"))
  and .services.s2d.environment.S2D_PUBLIC_URL == "https://s2d.example.com"
' >/dev/null
installed_compose up -d --wait --wait-timeout 120
curl --fail --silent --show-error "http://127.0.0.1:$S2D_HOST_PORT/api/v1/health" |
  jq -e --arg version "$VERSION" '.version == $version' >/dev/null
(cd "$INSTALL" && COMPOSE_PROJECT_NAME="$PROJECT" ./update-s2d.sh --compose-file compose.yaml) |
  grep -F "S2D $VERSION is already running." >/dev/null

# Complete first setup as the hosting guide describes, with the logged token.
SETUP_TOKEN="$(installed_compose logs --no-log-prefix s2d | jq -Rrn '[inputs | fromjson? | .setup_token // empty] | first // empty')"
if [[ ! "$SETUP_TOKEN" =~ ^[A-Za-z0-9_-]{32}$ ]]; then
  echo 'docker compose logs s2d did not show a one-time setup token' >&2
  exit 1
fi
SERVER_LOGS="$(installed_compose logs --no-log-prefix s2d)"
if [[ "$(grep -F -A 1 '"setup_token"' <<<"$SERVER_LOGS" | tail -n 1)" != "S2D setup token: $SETUP_TOKEN" ||
  "$(grep -c -F -e "$SETUP_TOKEN" <<<"$SERVER_LOGS")" != 2 ]]; then
  echo 'docker compose logs s2d did not show the token on its own plain line' >&2
  exit 1
fi
SETUP_URL="http://127.0.0.1:$S2D_HOST_PORT/api/v1/setup"
setup_request() {
  jq -cn --arg token "$1" '{displayName: "Hosting Admin", email: "hosting-e2e@example.test", password: "correct horse battery staple", setupToken: $token}' |
    curl --silent --show-error --output /dev/null --write-out '%{http_code}' -H 'Content-Type: application/json' --data @- "$SETUP_URL"
}
[[ "$(setup_request wrong-setup-token-0123456789)" == 403 ]] || { echo 'Setup accepted a wrong token' >&2; exit 1; }
[[ "$(setup_request "$SETUP_TOKEN")" == 201 ]] || { echo 'Setup rejected the logged token' >&2; exit 1; }
curl --fail --silent --show-error "$SETUP_URL" | jq -e '.setupRequired == false' >/dev/null
echo "Published hosting E2E passed for S2D $VERSION"
