#!/usr/bin/env bash
set -euo pipefail

PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
COVERAGE_PROFILE="${1:-$PROJECT_ROOT/coverage.out}"

cd "$PROJECT_ROOT"
go test ./... -coverprofile="$COVERAGE_PROFILE"

# The displayed percentage rounds to one decimal place. Inspect the profile as
# well so a single missed statement cannot be reported as 100.0%.
UNCOVERED="$(awk 'NR > 1 && $2 > 0 && $3 == 0 { print $1 }' "$COVERAGE_PROFILE")"
if [[ -n "$UNCOVERED" ]]; then
  echo "backend has uncovered statement blocks:" >&2
  echo "$UNCOVERED" >&2
  exit 1
fi

COVERAGE="$(go tool cover -func="$COVERAGE_PROFILE" | awk '/^total:/ { print $3 }')"
if [[ "$COVERAGE" != "100.0%" ]]; then
  echo "backend statement coverage is $COVERAGE; expected 100.0%" >&2
  exit 1
fi

echo "backend statement coverage: $COVERAGE"
