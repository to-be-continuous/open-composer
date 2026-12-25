#!/usr/bin/env bash
set -euo pipefail

# 1. Enforce strict total statement coverage (>= 88%).
MIN_COVERAGE=88 ./scripts/check-coverage.sh coverage.out

# 2. Enforce minimum per-package statement coverage (>= 75%) on every internal/* package.
min_pkg_cov=75
failed=0
while IFS= read -r line; do
  if [[ $line =~ ^ok[[:space:]]+([^[:space:]]+)[[:space:]].*coverage:[[:space:]]+([0-9]+(\.[0-9]+)?)% ]]; then
    pkg="${BASH_REMATCH[1]}"
    cov="${BASH_REMATCH[2]}"
    if awk -v c="$cov" -v m="$min_pkg_cov" 'BEGIN { exit !(c + 0 < m + 0) }'; then
      printf 'Package %s statement coverage %s%% is below minimum %s%%\n' "$pkg" "$cov" "$min_pkg_cov" >&2
      failed=1
    fi
  fi
done < <(CGO_ENABLED=0 go test -mod=readonly -cover ./internal/...)

exit "$failed"
