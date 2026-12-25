#!/usr/bin/env bash
set -euo pipefail

failed=0

while IFS= read -r -d '' file; do
  diags="$(nixf-tidy --variable-lookup <"$file")"
  if [[ "$(jq 'length' <<<"$diags")" -gt 0 ]]; then
    echo "nixf-tidy FAIL: $file"
    jq -r '.[] | "  [\(.sname)] L\(.range.lCur.line + 1):\(.range.lCur.column + 1) \(.message)"' <<<"$diags"
    failed=1
  fi
done < <(find . -name '*.nix' -not -path './.git/*' -not -path './.direnv/*' -not -path './vendor/*' -print0)

exit "$failed"
