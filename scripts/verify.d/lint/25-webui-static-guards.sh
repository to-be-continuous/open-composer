#!/usr/bin/env bash
set -euo pipefail

# 1. Forbid JavaScript or TypeScript assets under internal/webui.
js_files="$(find internal/webui -type f \( -name '*.js' -o -name '*.mjs' -o -name '*.cjs' -o -name '*.ts' \))"
if [[ -n $js_files ]]; then
  echo "Forbidden JS/TS files found in internal/webui:" >&2
  printf '%s\n' "$js_files" >&2
  exit 1
fi

# 2. Forbid script tags, inline JS handlers, javascript: URLs, and inline style attributes in templates.
if grep -RniE '(<script|\bon[a-z]+\s*=|javascript:|\bstyle\s*=)' internal/webui/templates/; then
  echo "Forbidden JS or inline style marker found in internal/webui/templates/" >&2
  exit 1
fi

# 3. Guard CSS asset size headroom (<= 20,000 B) inside the 48,000 B combined HTML+CSS budget.
css_max=20000
css_bytes="$(wc -c <internal/webui/assets/app.css)"
if ((css_bytes > css_max)); then
  printf 'internal/webui/assets/app.css is %d bytes (limit %d bytes)\n' "$css_bytes" "$css_max" >&2
  exit 1
fi
