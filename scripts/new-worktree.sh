#!/usr/bin/env bash
set -euo pipefail

if [[ $# -lt 2 ]]; then
  echo "Usage: $0 <issue-number> <slug> [base-ref]"
  exit 1
fi

ISSUE="$1"
SLUG="$2"
BASE="${3:-HEAD}"
REPO_ROOT="$(git rev-parse --show-toplevel)"
WT_ROOT="${REPO_ROOT}-worktrees"
WT_DIR="${WT_ROOT}/issue-${ISSUE}-${SLUG}"
BRANCH="feat/${ISSUE}-${SLUG}"

mkdir -p "$WT_ROOT"
git worktree add -b "$BRANCH" "$WT_DIR" "$BASE"

if [[ -f "$REPO_ROOT/.worktreeinclude" ]]; then
  while IFS= read -r line || [[ -n "$line" ]]; do
    line="${line%%#*}"
    line="${line//[[:space:]]/}"
    [[ -z "$line" ]] && continue
    if [[ -e "$REPO_ROOT/$line" ]]; then
      cp -a "$REPO_ROOT/$line" "$WT_DIR/$line"
      echo "Copied: $line"
    fi
  done < "$REPO_ROOT/.worktreeinclude"
fi

echo "Worktree ready: $WT_DIR (branch: $BRANCH)"
