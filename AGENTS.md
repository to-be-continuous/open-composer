# open-composer — Agent Instructions

Strict Go CLI project

## Communication & Permissions

- Write English in ASD-STE100, and other languages in ISO 24495-1:2023 (plain, concise, active voice).
- Do not inspect external repositories without explicit permission.
- Do not write outside the active project directory without explicit permission.
- When asked *how* to do something, provide concise code snippets.

## Commands

- Install Git hooks: `lefthook install`
- Run hooks manually: `lefthook run pre-commit` / `lefthook run pre-push`
- Verify (silent on success): `./scripts/verify.sh`
- Tests: `./scripts/verify-golang.sh --unit`
- Lint: `./scripts/verify-golang.sh --lint`
- New worktree: `./scripts/new-worktree.sh <issue-number> <slug>`
- Goal prompt templates: `.agents/goal-template.md`
- Subagent contract: `.agents/subagent-common.md`

## Execution Guardrails

- **Verification first**: never claim a task is done without running `./scripts/verify.sh` (or the relevant test/build command).
- **Circuit breaker**: after 3 consecutive failures on the same error, stop and report the blocker clearly.
- **Lean context**: prefer targeted reads/greps over dumping entire files or long logs.
- **Dedicated tools**: prefer dedicated read/edit/write/grep tools over shell redirections (`sed`, heredocs, python patches).
- **Parallelism**: use at most 5 parallel subagents, 1 isolated branch/worktree per issue.
- **No auto-merge**: open a PR/MR for human review unless explicitly instructed otherwise.
- **TDD when requested**: write failing tests before implementation and verify they pass after.

## Context7 Documentation Lookup

Use `ctx7` to fetch current documentation whenever working with a library, framework, SDK, API, CLI tool, or cloud service:

1. Resolve: `npx ctx7@latest library <name> "<what to look up>"`
2. Fetch: `npx ctx7@latest docs <libraryId> "<what to look up>"` (max 3 commands per question, single concept per query, no secrets).
3. If a quota error occurs, report it instead of silently falling back to training data.

## Known Pitfalls (Ratchet)

Add one line here every time an agent makes a recurring mistake — or better, turn it into a test/lint rule in `./scripts/verify.sh`.

- *(empty)*
