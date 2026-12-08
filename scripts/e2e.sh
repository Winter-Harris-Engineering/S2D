#!/usr/bin/env bash
set -euo pipefail

PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
E2E_TEMP_DIR="$(mktemp -d /tmp/s2d-e2e.XXXXXX)"
SERVER_PID=""
SSO_PID=""
SERVER_LOG="$E2E_TEMP_DIR/server.log"

if [[ -z "${S2D_E2E_BASE_URL:-}" && -z "${S2D_E2E_ADDRESS:-}" ]]; then
  read -r E2E_LOOPBACK E2E_PORT E2E_CONNECTION <<< "$(node -e '
    const net = require("net");
    const host = "127.0.0.2";
    const report = (server, port, mode) => server.close(() => process.stdout.write(`${host} ${port} ${mode}`));
    const fallback = () => {
      const server = net.createServer();
      server.once("error", () => process.exit(1));
      server.listen({ host, port: 0, exclusive: true }, () => report(server, server.address().port, "url"));
    };
    const server = net.createServer();
    server.once("error", fallback);
    server.listen({ host, port: 8080, exclusive: true }, () => report(server, 8080, "bare"));
  ')"
  BASE_URL="http://$E2E_LOOPBACK:$E2E_PORT"
  SERVER_ADDRESS="$E2E_LOOPBACK:$E2E_PORT"
  if [[ "$E2E_CONNECTION" == "bare" ]]; then
    SERVER_HOST="${S2D_E2E_SERVER_HOST:-$E2E_LOOPBACK}"
  else
    SERVER_HOST="${S2D_E2E_SERVER_HOST:-$BASE_URL}"
  fi
else
  BASE_URL="${S2D_E2E_BASE_URL:-http://127.0.0.2:8080}"
  SERVER_ADDRESS="${S2D_E2E_ADDRESS:-127.0.0.2:8080}"
  SERVER_HOST="${S2D_E2E_SERVER_HOST:-127.0.0.2}"
fi

cleanup() {
  local status=$?
  if [[ -n "$SSO_PID" ]] && kill -0 "$SSO_PID" 2>/dev/null; then
    kill "$SSO_PID" 2>/dev/null || true
    wait "$SSO_PID" 2>/dev/null || true
  fi
  if [[ -n "$SERVER_PID" ]] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  if [[ $status -ne 0 ]] && [[ -f "$SERVER_LOG" ]]; then
    sed -n '1,240p' "$SERVER_LOG" >&2
    if [[ -f "$E2E_TEMP_DIR/sso.log" ]]; then tail -100 "$E2E_TEMP_DIR/sso.log" >&2; fi
  fi
  if [[ "$E2E_TEMP_DIR" == /tmp/s2d-e2e.* ]]; then
    rm -rf -- "$E2E_TEMP_DIR"
  fi
}
trap cleanup EXIT

cd "$PROJECT_ROOT"
case "$(uname -m)" in
  x86_64|amd64) HOST_ARCH=amd64 ;;
  aarch64|arm64) HOST_ARCH=arm64 ;;
  *) echo 'End-to-end CLI requires an AMD64 or ARM64 host' >&2; exit 1 ;;
esac
if [[ -f "$PROJECT_ROOT/.env" ]]; then
  set -a
  source "$PROJECT_ROOT/.env"
  set +a
fi
if [[ "${S2D_E2E_SKIP_BUILD:-0}" != "1" ]]; then
  make
  make cli
fi

"$PROJECT_ROOT/scripts/e2e-cli-update.sh"
"$PROJECT_ROOT/scripts/e2e-setup.sh"

# The journey proves the token the server generates and logs, so a preset
# S2D_SETUP_TOKEN from a developer's .env must not reach this server.
env -u S2D_SETUP_TOKEN \
  S2D_ADDRESS="$SERVER_ADDRESS" \
  S2D_DATABASE_PATH="$E2E_TEMP_DIR/s2d.db" \
  S2D_PUBLIC_URL="$BASE_URL" \
  S2D_WEB_DIR="$PROJECT_ROOT/web/dist" \
  S2D_SECURE_COOKIES=false \
  "$PROJECT_ROOT/bin/s2d-server" >"$SERVER_LOG" 2>&1 &
SERVER_PID=$!

sleep 0.1
if ! kill -0 "$SERVER_PID" 2>/dev/null; then
  echo "s2d server exited immediately; it may not have been able to bind $SERVER_ADDRESS" >&2
  exit 1
fi

for _ in {1..40}; do
  if curl --fail --silent "$BASE_URL/api/v1/health" >/dev/null; then
    break
  fi
  if ! kill -0 "$SERVER_PID" 2>/dev/null; then
    echo "s2d server exited before becoming healthy" >&2
    exit 1
  fi
  sleep 0.25
done
curl --fail --silent "$BASE_URL/api/v1/health" >/dev/null
# Complete setup the way an operator does: with the token the server logged.
SETUP_TOKEN="$(node -e '
  for (const line of require("fs").readFileSync(process.argv[1], "utf8").split("\n")) {
    try { const token = JSON.parse(line).setup_token; if (token) { process.stdout.write(token); break; } } catch {}
  }' "$SERVER_LOG")"
if [[ ! "$SETUP_TOKEN" =~ ^[A-Za-z0-9_-]{32}$ ]]; then
  echo 's2d server did not log a one-time setup token' >&2
  exit 1
fi
# A plain line after the JSON record repeats the token for copying, and no other
# line contains it.
if [[ "$(grep -F -A 1 '"setup_token"' "$SERVER_LOG" | tail -n 1)" != "S2D setup token: $SETUP_TOKEN" ||
  "$(grep -c -F -e "$SETUP_TOKEN" "$SERVER_LOG")" != 2 ]]; then
  echo 's2d server did not follow the setup token record with one plain token line' >&2
  exit 1
fi

go build -o "$E2E_TEMP_DIR/sso-fixture" scripts/testdata/sso_fixture.go
"$E2E_TEMP_DIR/sso-fixture" -data "$E2E_TEMP_DIR" -web "$PROJECT_ROOT/web/dist" -output "$E2E_TEMP_DIR/sso.json" >"$E2E_TEMP_DIR/sso.log" 2>&1 &
SSO_PID=$!
for _ in {1..40}; do
  if [[ -s "$E2E_TEMP_DIR/sso.json" ]]; then break; fi
  if ! kill -0 "$SSO_PID" 2>/dev/null; then echo 'SSO fixture exited before startup' >&2; exit 1; fi
  sleep 0.25
done
SSO_BASE_URL="$(node -p 'JSON.parse(require("fs").readFileSync(process.argv[1], "utf8")).baseURL' "$E2E_TEMP_DIR/sso.json")"
curl --fail --silent "$SSO_BASE_URL/api/v1/health" >/dev/null

cd "$PROJECT_ROOT/web"
S2D_E2E_SSO_URL="$SSO_BASE_URL" \
S2D_E2E_SSO_METADATA="$E2E_TEMP_DIR/sso.json" \
S2D_E2E_BASE_URL="$BASE_URL" \
S2D_E2E_SETUP_TOKEN="$SETUP_TOKEN" \
S2D_E2E_SERVER_HOST="$SERVER_HOST" \
S2D_E2E_CLI="$PROJECT_ROOT/bin/cli/s2d-linux-$HOST_ARCH" \
S2D_E2E_CLI_CONFIG="$E2E_TEMP_DIR/cli/config.json" \
S2D_E2E_ADMIN_USER="${ADMIN_USER:-E2E Administrator}" \
S2D_E2E_ADMIN_EMAIL="${ADMIN_EMAIL:-admin@s2d.test}" \
S2D_E2E_ADMIN_PASS="${ADMIN_PASS:-correct horse battery staple}" \
npm run test:e2e


cd "$PROJECT_ROOT"
BACKUP_PATH="$E2E_TEMP_DIR/backups/s2d.db"
RESTORED_PATH="$E2E_TEMP_DIR/restored/s2d.db"

env \
  S2D_DATABASE_PATH="$E2E_TEMP_DIR/s2d.db" \
  S2D_PUBLIC_URL="$BASE_URL" \
  S2D_SECURE_COOKIES=false \
  "$PROJECT_ROOT/bin/s2d-server" backup "$BACKUP_PATH"

if env \
  S2D_DATABASE_PATH="$E2E_TEMP_DIR/s2d.db" \
  S2D_PUBLIC_URL="$BASE_URL" \
  S2D_SECURE_COOKIES=false \
  "$PROJECT_ROOT/bin/s2d-server" backup "$BACKUP_PATH"; then
  echo "backup unexpectedly overwrote an existing destination" >&2
  exit 1
fi

env \
  S2D_DATABASE_PATH="$RESTORED_PATH" \
  S2D_PUBLIC_URL="$BASE_URL" \
  S2D_SECURE_COOKIES=false \
  "$PROJECT_ROOT/bin/s2d-server" restore "$BACKUP_PATH"

kill "$SERVER_PID"
wait "$SERVER_PID"
SERVER_PID=""

env \
  S2D_ADDRESS="$SERVER_ADDRESS" \
  S2D_DATABASE_PATH="$RESTORED_PATH" \
  S2D_PUBLIC_URL="$BASE_URL" \
  S2D_WEB_DIR="$PROJECT_ROOT/web/dist" \
  S2D_SECURE_COOKIES=false \
  "$PROJECT_ROOT/bin/s2d-server" >"$E2E_TEMP_DIR/restored-server.log" 2>&1 &
SERVER_PID=$!

for _ in {1..40}; do
  if curl --fail --silent "$BASE_URL/api/v1/ready" >/dev/null; then
    break
  fi
  if ! kill -0 "$SERVER_PID" 2>/dev/null; then
    echo "restored s2d server exited before becoming ready" >&2
    exit 1
  fi
  sleep 0.25
done
curl --fail --silent "$BASE_URL/api/v1/ready" >/dev/null
curl --fail --silent "$BASE_URL/api/v1/setup" | grep --quiet '"setupRequired":false'
