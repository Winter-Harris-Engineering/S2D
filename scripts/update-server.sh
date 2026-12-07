#!/usr/bin/env bash
# Update an S2D installation to the newest release from the release repository
# selected under Administration -> Updates. Run it in the installation folder.
set -euo pipefail

usage() {
  echo 'Usage: update-s2d.sh [--version X.Y.Z] [--compose-file PATH]' >&2
}

die() {
  echo "$*" >&2
  exit 1
}

# older A B succeeds when version A precedes version B.
older() {
  local -a left right
  local index
  IFS=. read -r -a left <<< "$1"
  IFS=. read -r -a right <<< "$2"
  for index in 0 1 2; do
    (( 10#${left[index]} < 10#${right[index]} )) && return 0
    (( 10#${left[index]} > 10#${right[index]} )) && return 1
  done
  return 1
}

VERSION=""
COMPOSE_SOURCE=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --version|--compose-file)
      [[ $# -ge 2 ]] || { usage; exit 2; }
      if [[ "$1" == --version ]]; then VERSION="${2#v}"; else COMPOSE_SOURCE="$2"; fi
      shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) usage; exit 2 ;;
  esac
done
VERSION_PATTERN='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
[[ -z "$VERSION" || "$VERSION" =~ $VERSION_PATTERN ]] || die 'Enter a version such as 0.2.0.'
[[ -f compose.yaml && -f .env ]] || die 'Run update-s2d.sh in the S2D installation folder, beside compose.yaml and .env.'
docker compose version >/dev/null 2>&1 || die 'Docker Compose v2 is required.'

server() {
  docker compose exec -T s2d s2d-server "$@"
}
running_version() {
  server version 2>/dev/null | sed -n 's/.*"version":"\([0-9][0-9.]*\)".*/\1/p'
}

CURRENT="$(running_version || true)"
[[ "$CURRENT" =~ $VERSION_PATTERN ]] || die 'S2D is not running. Start it with docker compose up -d, then run the update again.'

scratch="$(mktemp -d .s2d-update.XXXXXX)"
trap 'rm -rf -- "$scratch"' EXIT

TARGET=""
if [[ -n "$COMPOSE_SOURCE" ]]; then
  [[ -f "$COMPOSE_SOURCE" ]] || die "$COMPOSE_SOURCE was not found."
  cp -- "$COMPOSE_SOURCE" "$scratch/compose.yaml"
else
  # The running server reads the release repository and access token saved on
  # the Updates page, so the token never leaves it.
  TARGET="$(server release-version ${VERSION:+"$VERSION"})" || die 'Could not find the release; the message above explains why.'
  server release-asset compose.yaml "$TARGET" > "$scratch/compose.yaml" || die 'Could not download the release Compose file.'
  # A newer release can also improve this script; keep it for after the update.
  server release-asset update-s2d.sh "$TARGET" > "$scratch/update-s2d.sh" 2>/dev/null || rm -f -- "$scratch/update-s2d.sh"
fi

mapfile -t IMAGES < <(docker compose --project-directory . -f "$scratch/compose.yaml" config --images 2>/dev/null || true)
[[ ${#IMAGES[@]} -eq 1 ]] || die 'The release Compose file is not valid for this installation; compose.yaml was not changed.'
RELEASE="${IMAGES[0]##*:}"
[[ "$RELEASE" =~ $VERSION_PATTERN ]] || die "The release Compose file pins ${IMAGES[0]}, not a release version."
[[ -z "$TARGET" || "$RELEASE" == "$TARGET" ]] || die "The S2D $TARGET release Compose file installs $RELEASE."
if [[ "$RELEASE" == "$CURRENT" ]]; then
  echo "S2D $CURRENT is already running."
  exit 0
fi
if older "$RELEASE" "$CURRENT" && [[ "$VERSION" != "$RELEASE" ]]; then
  die "This would replace S2D $CURRENT with older $RELEASE. Add --version $RELEASE to confirm."
fi

BACKUP="/data/s2d-before-$RELEASE-$(date -u +%Y%m%dT%H%M%SZ).db"
if ! output="$(server backup "$BACKUP" 2>&1)"; then
  echo "$output" >&2
  die 'The database backup failed, so S2D was not updated.'
fi
echo "Backed up the database to $BACKUP in the s2d-data volume."

cp -p -- compose.yaml compose.yaml.previous
mv -f -- "$scratch/compose.yaml" compose.yaml
echo "Updating S2D $CURRENT to $RELEASE."
if ! docker compose up -d --remove-orphans --wait --wait-timeout 300; then
  die "S2D $RELEASE did not become ready. The earlier Compose file is saved as compose.yaml.previous, and the database backup is $BACKUP. See \"Recover from a failed update\" in the hosting guide."
fi
NOW="$(running_version || true)"
[[ "$NOW" == "$RELEASE" ]] || die "S2D reports version ${NOW:-unknown} after the update; expected $RELEASE."
if [[ -s "$scratch/update-s2d.sh" ]]; then
  chmod 755 "$scratch/update-s2d.sh"
  mv -f -- "$scratch/update-s2d.sh" update-s2d.sh
fi
echo "S2D $RELEASE is running."
