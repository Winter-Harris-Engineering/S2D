#!/usr/bin/env bash
set -euo pipefail

[[ $# -eq 2 ]] || { echo 'Usage: package-cli-release.sh X.Y.Z OUTPUT_DIR' >&2; exit 2; }
VERSION="$1"
OUTPUT_DIR="$2"
[[ "$VERSION" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || { echo 'Version must be X.Y.Z' >&2; exit 2; }
PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
[[ ! -e "$OUTPUT_DIR" ]] || { echo 'Output directory already exists' >&2; exit 1; }
make -C "$PROJECT_ROOT" cli CLI_VERSION="$VERSION"
mkdir -p -- "$OUTPUT_DIR"
OUTPUT_DIR="$(cd "$OUTPUT_DIR" && pwd)"

for asset in s2d-linux-amd64 s2d-linux-arm64 s2d-windows-amd64.exe s2d-windows-arm64.exe; do
  [[ -s "$PROJECT_ROOT/bin/cli/$asset" ]] || { echo "Missing $asset; run make cli" >&2; exit 1; }
  cp -- "$PROJECT_ROOT/bin/cli/$asset" "$OUTPUT_DIR/$asset"
done
cp -- "$PROJECT_ROOT/scripts/install.sh" "$PROJECT_ROOT/scripts/install.ps1" "$OUTPUT_DIR/"

case "$(uname -m)" in
  x86_64|amd64) HOST_ARCH=amd64 ;;
  aarch64|arm64) HOST_ARCH=arm64 ;;
  *) echo 'Cannot verify this CLI release on the current CPU architecture' >&2; exit 1 ;;
esac
REPORTED="$("$OUTPUT_DIR/s2d-linux-$HOST_ARCH" version --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["version"])')"
[[ "$REPORTED" == "$VERSION" ]] || { echo "Built CLI reports $REPORTED; expected $VERSION" >&2; exit 1; }
(cd "$OUTPUT_DIR" && sha256sum s2d-linux-amd64 s2d-linux-arm64 s2d-windows-amd64.exe s2d-windows-arm64.exe install.sh install.ps1 > SHA256SUMS)
echo "Packaged s2d CLI v$VERSION in $OUTPUT_DIR"
