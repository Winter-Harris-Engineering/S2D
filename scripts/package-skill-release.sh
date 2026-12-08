#!/usr/bin/env bash
# Package an agent skill release: the committed s2d-project-management skill
# folder as a zip, and its SHA256SUMS. Agents install the skill from the release
# tag; the zip serves manual installs, such as uploading it to a Claude app.
set -euo pipefail

[[ $# -eq 2 ]] || { echo 'Usage: package-skill-release.sh X.Y.Z OUTPUT_DIR' >&2; exit 2; }
VERSION="$1"
OUTPUT_DIR="$2"
SKILL=s2d-project-management
[[ "$VERSION" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || { echo 'Version must be X.Y.Z' >&2; exit 2; }
PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
[[ ! -e "$OUTPUT_DIR" ]] || { echo 'Output directory already exists' >&2; exit 1; }
DECLARED="$(python3 "$PROJECT_ROOT/scripts/check-release-version.py" skill)"
[[ "$DECLARED" == "$VERSION" ]] || { echo "The skill declares version $DECLARED; expected $VERSION" >&2; exit 1; }
mkdir -p -- "$OUTPUT_DIR"
OUTPUT_DIR="$(cd "$OUTPUT_DIR" && pwd)"

# Archive the commit rather than the working tree, with the skill folder at the
# zip root as skill uploads expect.
git -C "$PROJECT_ROOT" archive --format=zip --prefix="$SKILL/" -o "$OUTPUT_DIR/$SKILL.zip" "HEAD:skills/$SKILL"
python3 - "$OUTPUT_DIR/$SKILL.zip" "$SKILL" <<'PY'
import sys
import zipfile

archive, skill = sys.argv[1:]
if f"{skill}/SKILL.md" not in zipfile.ZipFile(archive).namelist():
    raise SystemExit(f"{archive} does not contain {skill}/SKILL.md")
PY
(cd "$OUTPUT_DIR" && sha256sum "$SKILL.zip" > SHA256SUMS)
echo "Packaged the $SKILL skill v$VERSION in $OUTPUT_DIR"
