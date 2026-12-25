#!/usr/bin/env bash
set -euo pipefail

# 1. Verify cached module cryptographic hashes against go.sum.
go mod verify

# 2. Fail if go.mod or go.sum has drift or unused dependencies.
tidy_diff="$(go mod tidy -diff)"
if [[ -n $tidy_diff ]]; then
  echo "go.mod/go.sum is not tidy; run 'go mod tidy':" >&2
  printf '%s\n' "$tidy_diff" >&2
  exit 1
fi

# 3. Forbid placeholder Nix vendorHash values.
if grep -Eq 'vendorHash\s*=\s*(lib\.fakeHash|"sha256-A{10,})' nix/parts/*.nix; then
  echo "Placeholder vendorHash found in nix/parts/*.nix" >&2
  exit 1
fi
