#!/usr/bin/env bash
set -euo pipefail

PROFILE="${1:-coverage.out}"
MIN_COVERAGE="${MIN_COVERAGE:-85}"

if [[ ! -f $PROFILE ]]; then
  echo "Coverage profile not found: $PROFILE" >&2
  exit 1
fi

total="$(go tool cover -func="$PROFILE" | awk '/^total:/ {gsub(/%/, "", $3); print $3}')"
if [[ -z $total ]]; then
  echo "Failed to parse total coverage from $PROFILE" >&2
  exit 1
fi

if awk -v cov="$total" -v min="$MIN_COVERAGE" 'BEGIN { exit !(cov + 0 < min + 0) }'; then
  printf 'Total statement coverage %s%% is below minimum %s%%\n' "$total" "$MIN_COVERAGE" >&2
  exit 1
fi
