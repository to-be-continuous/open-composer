# open-composer

Strict Go CLI project

- Module: `github.com/to-be-continuous/open-composer`
- Project type: `cli`
- Minimum statement coverage: `85%`

## Quickstart (Nix + Go)

```bash
git init && git add .
nix flake update && git add flake.lock
nix flake check
nix develop --command ./scripts/verify-golang.sh --all
```

## Quality Gates

- `./scripts/verify-golang.sh --lint` — Nix (`treefmt`, `statix`, `deadnix`, `nixf-tidy`, `flake-checker`), Shell, YAML, secrets, CI schemas & `zizmor`, `go vet`, `golangci-lint` v2 (`gofumpt` + `gci` + strict linters), `nilaway`, and `deadcode`.
- `./scripts/verify-golang.sh --unit` — `CGO_ENABLED=1 go test -mod=readonly -race -shuffle=on -count=1 -covermode=atomic`, coverage threshold check (`>= 85%`), and hardened static build verification.
- `./scripts/verify-golang.sh --security` — `gosec` (SARIF), `govulncheck`, `osv-scanner` (SARIF), `semgrep` (`policy/semgrep-*.yml`), `conftest` (`policy/*.rego`), and `trivy fs` (CycloneDX SBOM + CVE/secret/misconfig scan).
- `./scripts/verify-golang.sh --deep` (alias `--fuzz`) — Bounded native fuzzing across all `Fuzz*` targets and `staticcheck -checks=all ./...`.
- `./scripts/verify-golang.sh --all` — Run every gate in order.

## Extension Points

Child templates extend this repository without editing base files:

- `nix/parts/20-<techno>.nix` — Extra Nix packages, environment variables, checks, or shell hooks.
- `scripts/verify.d/{lint,unit,security,deep}/*.sh` — Executable verification hooks.
- `policy/<techno>.rego` and `policy/semgrep-<techno>.yml` — Additional OPA and Semgrep policies.
- `.agents/stack-<techno>.md` — Stack-specific AI agent instructions.
- `.gitignore.d/20-<techno>.ignore` — Ignore rules synced into `.git/info/exclude`.
