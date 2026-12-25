# Stack Rules — Go (open-composer, cli)

## Commands

- Fast lint gate (< 10s): `./scripts/verify-golang.sh --lint`
- Unit, race detector, synctest, PBT, coverage, and static build gate: `./scripts/verify-golang.sh --unit`
- Security SAST, SCA, OPA policy, Semgrep, and CycloneDX SBOM gate: `./scripts/verify-golang.sh --security`
- Deep fuzzing and strict staticcheck gate: `./scripts/verify-golang.sh --deep` (alias `--fuzz`)
- Full gate: `./scripts/verify-golang.sh --all`
- Format Nix, Shell, TOML, and Go files: `nix fmt`
- Format Go files and import order (`gofumpt` + `gci`): `golangci-lint fmt`

## Strict Go Rules (Go 1.26+ / 1.27+, Zero Tolerance)

1. **Error handling**: Never ignore returned errors (including `defer f.Close()` on writable files). Wrap errors with `fmt.Errorf("context: %w", err)` and inspect with `errors.Is` or `errors.AsType[T]` / `errors.As`.
2. **No `defer` inside loops**: Extract loop bodies into helper functions so resources close immediately.
3. **Context propagation**: Pass `ctx context.Context` as the first parameter on every I/O, network, or subprocess function. Never call `context.Background()` mid-request. Use `t.Context()` in tests.
4. **Goroutine lifecycle**: Tie every goroutine to `ctx.Done()` and synchronize shutdown explicitly (`sync.WaitGroup.Go` or a closed `done` channel). Use `testing/synctest` for deterministic time-based concurrency tests.
5. **Slice aliasing safety**: Use full slice expressions (`s[low:high:high]`), `slices.Clip(s)`, or `slices.Clone(s)` before returning or appending to shared slices.
6. **Concurrent map safety**: Protect shared maps with `sync.RWMutex` or confine them to a single owner goroutine. Always verify with `CGO_ENABLED=1 go test -race -shuffle=on`.
7. **HTTP timeouts**: Never use `http.DefaultClient`, `http.Get`, `http.Post`, or `http.ListenAndServe`. Always configure explicit `&http.Client{Timeout: ...}` and `&http.Server{ReadHeaderTimeout: ..., ReadTimeout: ..., WriteTimeout: ..., IdleTimeout: ...}`.
8. **Strict `//nolint` hygiene**: Every `//nolint` directive must name the exact linter and provide a concrete explanation (`nolintlint` enforces `require-specific: true` and `require-explanation: true`). Never suppress security findings without review.
9. **`golangci-lint` v2 schema only**: `.golangci.yml` uses `version: "2"` exclusively (`linters.settings`, `linters.exclusions.rules`, `formatters`, `--output.sarif.path`). Never introduce deprecated v1 keys (`linters-settings`, `issues.exclude-rules`, `--out-format`).
10. **Path traversal safety**: Use `os.OpenRoot` / `os.Root` for filesystem paths derived from external input.
11. **Clean `go.mod` under Nix**: Do not add CLI linters or generators to the root `go.mod` via `go get -tool`. Provide development tools in `nix/parts/*.nix` (with `GOTOOLCHAIN=local` and `GOWORK=off`).
12. **Separate CGO for tests and builds**: Use `CGO_ENABLED=1` for `go test -race` and `CGO_ENABLED=0` for static hardened builds (`-trimpath -buildvcs=false -buildmode=pie -ldflags="-s -w"`).
13. **Three-layer extension points**: Child templates extend `nix/parts/20-<techno>.nix`, `scripts/verify.d/{lint,unit,security,deep}/*.sh`, `policy/<techno>.rego`, `policy/semgrep-<techno>.yml`, `.agents/stack-<techno>.md`, and `.gitignore.d/20-<techno>.ignore`.
14. **Circuit breaker**: Stop after 3 consecutive failures on the same lint, race, coverage, or security error and report the exact blocker.
