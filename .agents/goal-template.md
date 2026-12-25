# `/goal` Templates — open-composer

Copy one of the templates below before you start a long `/goal`. This limits context drift and keeps validation deterministic.

---

## 1. Batch `/goal` (Multiple Issues)

```markdown
/goal Process the target open issues: <list of IDs or label, max 5>.

Scope and delegation:
- Read `AGENTS.md` and `.agents/subagent-common.md` before you take any action.
- Check `agent-state/issues.json` to prevent duplicate work.
- Use 1 branch, 1 worktree (`./scripts/new-worktree.sh`), and 1 subagent for each issue (max 5 in parallel).
- Do not edit the same files in two parallel subagents.

Guardrails:
- Do not push directly to `main`.
- Do not auto-merge. Open one PR/MR for each issue (mark it as *draft* if blocked).
- Stop an issue after 3 consecutive failures on the same error, and document the blocker.

Completion criteria:
- `./scripts/verify.sh` returns `PASS` on each branch.
- `lefthook run pre-commit` passes with no errors.

Required final report:
Concise table: `Issue | Branch | PR/MR | Verify | Risks / Blockers`.
```

---

## 2. Focused `/goal` (Single Task or Refactor)

```markdown
/goal <clear objective in 1 sentence>.

Context:
- Target files or modules: <paths>.
- Out of scope: <what you must NOT change>.

Constraints:
- Work on a dedicated branch `<feat/fix/...>` (do not push directly to `main`).
- Follow the rules in `AGENTS.md`.
- Stop after 3 consecutive failures on the same error, and explain the blocker.

Completion criteria:
- <verifiable criterion 1>
- <verifiable criterion 2>
- `./scripts/verify.sh` returns `PASS`.
```
