#!/usr/bin/env bash
# Verify screen-reader speech on a private display and disposable server.
set -euo pipefail
if [[ "${S2D_A11Y_PRIVATE_BUS:-0}" != "1" ]]; then
  exec dbus-run-session -- env S2D_A11Y_PRIVATE_BUS=1 bash "$0" "$@"
fi
project_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export S2D_A11Y_OUTPUT="${S2D_A11Y_OUTPUT:-$(mktemp -d /tmp/s2d-a11y.XXXXXX)}"
if [[ "$S2D_A11Y_OUTPUT" != /* || -e "$S2D_A11Y_OUTPUT/config" ]]; then
  echo 'S2D_A11Y_OUTPUT must be a fresh absolute output directory.' >&2
  exit 1
fi
printf 'Accessibility audit output: %s\n' "$S2D_A11Y_OUTPUT"
export S2D_A11Y_ESPEAK="${S2D_A11Y_ESPEAK:-$(command -v espeak-ng)}"
export S2D_A11Y_XDOTOOL="${S2D_A11Y_XDOTOOL:-$(command -v xdotool)}"
export S2D_A11Y_ROOT="$project_root"
mkdir -p "$S2D_A11Y_OUTPUT"/{config/modules,orca,audio,logs,runtime}
chmod 700 "$S2D_A11Y_OUTPUT/runtime"
export XDG_RUNTIME_DIR="$S2D_A11Y_OUTPUT/runtime"
export XDG_CONFIG_HOME="$S2D_A11Y_OUTPUT/xdg-config"
export XDG_CACHE_HOME="$S2D_A11Y_OUTPUT/xdg-cache"
export GSETTINGS_BACKEND=memory
export LANG=en_US.UTF-8
export LC_ALL=en_US.UTF-8
export SPEECHD_ADDRESS="unix_socket:$S2D_A11Y_OUTPUT/speech.sock"
export GTK_MODULES=gail:atk-bridge
export NO_AT_BRIDGE=0
export PLAYWRIGHT_BROWSERS_PATH="${PLAYWRIGHT_BROWSERS_PATH:-$(node -e 'process.stdout.write(require("node:path").join(require("node:os").homedir(), ".cache/ms-playwright"))')}"
cat > "$S2D_A11Y_OUTPUT/config/speechd.conf" <<'EOF'
LogLevel 3
DefaultLanguage "en-US"
AddModule "capture" "sd_generic" "capture.conf"
DefaultModule "capture"
AudioOutputMethod "alsa"
AudioALSADevice "null"
EOF
# sd_generic escapes DATA before inserting it into its command template.
python3 - <<'PYCONFIG'
import os
from pathlib import Path
config = r"""GenericExecuteSynth "printf %s \'$DATA\' | python3 """ + os.environ['S2D_A11Y_ROOT'] + r"""/scripts/a11y/capture.py"
GenericLanguage "en" "en-US" "utf-8"
GenericLanguage "en-us" "en-US" "utf-8"
GenericLanguage "c" "en-US" "utf-8"
AddVoice "en" "MALE1" "en-us"
DefaultVoice "en-us"
"""
(Path(os.environ['S2D_A11Y_OUTPUT']) / 'config/modules/capture.conf').write_text(config)
PYCONFIG
cat > "$S2D_A11Y_OUTPUT/orca/user-settings.conf" <<'EOF'
{"general":{"firstStart":false,"activeProfile":["Default","default"],"startingProfile":["Default","default"],"enableSpeech":true,"enableBraille":false,"sayAllOnLoad":false},"profiles":{"default":{"profile":["Default","default"],"enableSpeech":true,"enableBraille":false,"sayAllOnLoad":false}},"pronunciations":{},"keybindings":{}}
EOF
pids=()
cleanup() {
 for pid in "${pids[@]}"; do kill "$pid" 2>/dev/null || true; done
 sleep 0.3
 for pid in "${pids[@]}"; do kill -KILL "$pid" 2>/dev/null || true; done
 wait || true
}
trap cleanup EXIT
"${S2D_A11Y_XVFB:-Xvfb}" -displayfd 3 -screen 0 1280x900x24 -nolisten tcp 3> "$S2D_A11Y_OUTPUT/display" > "$S2D_A11Y_OUTPUT/xvfb.log" 2>&1 & pids+=("$!")
for _ in {1..40}; do
  [[ -s "$S2D_A11Y_OUTPUT/display" ]] && break
  kill -0 "${pids[0]}"
  sleep 0.1
done
export DISPLAY=":$(cat "$S2D_A11Y_OUTPUT/display")"
speech-dispatcher -s -C "$S2D_A11Y_OUTPUT/config" -S "$S2D_A11Y_OUTPUT/speech.sock" -P "$S2D_A11Y_OUTPUT/speech.pid" -L "$S2D_A11Y_OUTPUT/logs" -t 0 > "$S2D_A11Y_OUTPUT/speech-server.log" 2>&1 & pids+=("$!")
sleep 1
orca -u "$S2D_A11Y_OUTPUT/orca" --debug-file "$S2D_A11Y_OUTPUT/orca.log" > "$S2D_A11Y_OUTPUT/orca-console.log" 2>&1 & pids+=("$!")
fixture_dir="$(mktemp -d "$S2D_A11Y_OUTPUT/fixture.XXXXXX")"
audit_port="$(node -e 'const net = require("node:net"); const server = net.createServer(); server.listen(0,"127.0.0.2",()=>{ const port=server.address().port; server.close(()=>process.stdout.write(String(port))); });')"
export S2D_A11Y_URL="http://127.0.0.2:$audit_port"
export S2D_A11Y_SETUP_TOKEN="a11y-setup-token-${fixture_dir##*.}"
env S2D_ADDRESS="127.0.0.2:$audit_port" S2D_DATABASE_PATH="$fixture_dir/s2d.db" S2D_PUBLIC_URL="$S2D_A11Y_URL" S2D_WEB_DIR="$project_root/web/dist" S2D_SECURE_COOKIES=false S2D_SETUP_TOKEN="$S2D_A11Y_SETUP_TOKEN" "$project_root/bin/s2d-server" > "$S2D_A11Y_OUTPUT/server.log" 2>&1 & pids+=("$!")
for _ in {1..40}; do
  kill -0 "${pids[-1]}"
  curl --fail --silent "$S2D_A11Y_URL/api/v1/ready" >/dev/null && break
  sleep 0.25
done
kill -0 "${pids[-1]}"
curl --fail --silent "$S2D_A11Y_URL/api/v1/ready" >/dev/null
node "$project_root/scripts/a11y/audit.mjs"
