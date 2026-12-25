#!/usr/bin/env bash
set -euo pipefail

# 1. Stricter gosec pass (low severity + low confidence).
gosec -quiet -severity low -confidence low ./...

# 2. Elevate Trivy filesystem scan to MEDIUM, HIGH, and CRITICAL.
trivy fs \
  --quiet \
  --skip-dirs .direnv \
  --skip-dirs .git \
  --skip-dirs vendor \
  --scanners vuln,secret,misconfig \
  --severity MEDIUM,HIGH,CRITICAL \
  --exit-code 1 \
  .

# 3. Verify every third-party GitHub Action in .github/ is pinned to a full 40-char commit SHA.
unpinned="$(
  grep -RnoE 'uses:[[:space:]]*[^[:space:]#]+' .github/workflows .github/actions 2>/dev/null |
    grep -vE 'uses:[[:space:]]*\./' |
    grep -vE '@[0-9a-f]{40}$' || true
)"
if [[ -n $unpinned ]]; then
  echo "Unpinned GitHub Actions detected (require full 40-char SHA):" >&2
  printf '%s\n' "$unpinned" >&2
  exit 1
fi
