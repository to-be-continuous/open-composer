# Subagent Contract — open-composer

Read `AGENTS.md` and this file before taking any action.

## Isolation Rules

- Work **only** inside your assigned branch and git worktree.
- Never push directly to `main`.
- Never merge pull requests/merge requests automatically.
- Before starting, verify your issue is not already claimed in `agent-state/issues.json`.

## Execution Loop

1. Confirm assigned issue ID, branch name, and acceptance criteria.
2. Mark the issue as `in_progress` in your work summary (do not fight other agents over the same files).
3. Implement the smallest clean change that satisfies the issue.
4. Run `./scripts/verify.sh`. If it fails 3 consecutive times on the same error, stop and report the blocker.
5. Commit with a clear conventional message (`feat:`, `fix:`, `test:`, `chore:`).
6. Open a PR/MR targeting `main` (draft if any check is skipped or blocked).

## Required Final Report

Return only a concise handoff:
- Issue & branch
- Files changed
- Verification result (`PASS` / `FAIL` + exact command)
- Remaining risks or blockers
