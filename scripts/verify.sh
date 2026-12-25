#!/usr/bin/env bash
set -euo pipefail

run_quiet() {
  local label="$1"
  shift
  local cmd="$*"
  local out
  if ! out="$(bash -c "$cmd" 2>&1)"; then
    echo "FAIL [$label]: $cmd"
    echo "$out"
    exit 1
  fi
  echo "PASS [$label]"
}

run_quiet "lint" "./scripts/verify-golang.sh --lint"
run_quiet "test" "./scripts/verify-golang.sh --unit"

