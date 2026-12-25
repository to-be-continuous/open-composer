#!/usr/bin/env bash
set -euo pipefail

export NIX_ABORT_ON_WARN=true
export GOTOOLCHAIN=local
export GOWORK=off

MODE="${1:---lint}"
PROJECT_TYPE="cli"
FUZZ_TIME="${GO_FUZZ_TIME:-5s}"
SARIF_DIR="${VERIFY_SARIF_DIR:-}"

run_quiet() {
  local label="$1"
  shift
  local out
  if ! out="$("$@" 2>&1)"; then
    echo "FAIL [$label]: $*"
    echo "$out"
    return 1
  fi
  echo "PASS [$label]"
}

has_go_files() {
  find . -name '*.go' -not -path './.git/*' -not -path './.direnv/*' -not -path './vendor/*' -print -quit | grep -q .
}

run_shellcheck() {
  shopt -s globstar nullglob
  local files=(scripts/**/*.sh .githooks/*)
  if ((${#files[@]} > 0)); then
    shellcheck --severity=style "${files[@]}"
  fi
}

run_gitlab_schema() {
  shopt -s nullglob
  local files=()
  if [[ -f .gitlab-ci.yml ]]; then
    files+=(.gitlab-ci.yml)
  fi
  files+=(.gitlab/ci/*.yml)
  if ((${#files[@]} > 0)); then
    check-jsonschema --builtin-schema gitlab-ci "${files[@]}"
  fi
}

run_golangci_fmt() {
  local diff_out
  diff_out="$(golangci-lint fmt --diff)"
  if [[ -n $diff_out ]]; then
    printf '%s\n' "$diff_out"
    return 1
  fi
}

run_golangci_lint() {
  local args=(run)
  if [[ -n $SARIF_DIR ]]; then
    mkdir -p "$SARIF_DIR"
    args+=("--output.sarif.path=${SARIF_DIR}/golangci-lint.sarif")
  fi
  golangci-lint "${args[@]}"
}

run_deadcode() {
  local dead_out
  if [[ $PROJECT_TYPE == "library" ]]; then
    dead_out="$(deadcode -test ./...)"
  else
    dead_out="$(deadcode ./...)"
  fi
  if [[ -n $dead_out ]]; then
    printf '%s\n' "$dead_out"
    return 1
  fi
}

run_semgrep() {
  shopt -s nullglob
  local configs=(policy/semgrep-*.yml)
  if ((${#configs[@]} == 0)); then
    return 0
  fi
  local args=()
  local cfg
  for cfg in "${configs[@]}"; do
    args+=(--config "$cfg")
  done
  semgrep "${args[@]}" --error --quiet .
}

run_conftest() {
  shopt -s nullglob
  local policies=(policy/*.rego)
  if ((${#policies[@]} == 0)); then
    return 0
  fi
  go list -m -json all | jq -s '{modules: .}' | conftest test --parser json --policy policy -
}

run_fuzz_all() {
  local pkg
  local target
  local fuzz_list
  while IFS= read -r pkg; do
    [[ -z $pkg ]] && continue
    fuzz_list="$(go test -mod=readonly -list '^Fuzz' "$pkg" 2>/dev/null | grep '^Fuzz' || true)"
    while IFS= read -r target; do
      [[ -z $target ]] && continue
      env CGO_ENABLED=1 go test \
        -mod=readonly \
        -run='^$' \
        -fuzz="^${target}$" \
        -fuzztime="$FUZZ_TIME" \
        -fuzzminimizetime=2s \
        "$pkg"
    done <<<"$fuzz_list"
  done < <(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' ./...)
}

run_hooks() {
  local phase="$1"
  local hook_dir="scripts/verify.d/${phase}"
  local failed=0
  local hook
  shopt -s nullglob
  for hook in "${hook_dir}"/*.sh; do
    if [[ -x $hook ]]; then
      run_quiet "hook:${phase}:$(basename "$hook")" "$hook" || failed=1
    fi
  done
  return "$failed"
}

run_build() {
  if [[ $PROJECT_TYPE == "library" ]]; then
    env CGO_ENABLED=0 go build -mod=readonly ./...
  else
    env CGO_ENABLED=0 go build \
      -mod=readonly \
      -trimpath \
      -buildvcs=false \
      -buildmode=pie \
      -ldflags="-s -w" \
      ./...
  fi
}

run_lint() {
  local failed=0

  run_quiet "treefmt" nix fmt -- --fail-on-change || failed=1
  run_quiet "statix" statix check . || failed=1
  run_quiet "deadnix" deadnix --fail . || failed=1
  run_quiet "nixf-tidy" ./scripts/check-nixf.sh || failed=1
  run_quiet "flake-checker" flake-checker --fail-mode || failed=1
  run_quiet "shellcheck" run_shellcheck || failed=1
  run_quiet "yamllint" yamllint -s . || failed=1
  run_quiet "secrets" betterleaks dir . --redact || failed=1

  if [[ -f .gitlab-ci.yml || -d .gitlab/ci ]]; then
    run_quiet "gitlab-ci-schema" run_gitlab_schema || failed=1
  fi

  if [[ -d .github ]]; then
    run_quiet "actionlint" actionlint || failed=1
    run_quiet "zizmor" zizmor --persona=pedantic .github || failed=1
  fi

  run_quiet "golangci-config" golangci-lint config verify || failed=1

  if has_go_files; then
    run_quiet "go-vet" go vet ./... || failed=1
    run_quiet "golangci-fmt" run_golangci_fmt || failed=1
    run_quiet "golangci-lint" run_golangci_lint || failed=1
    run_quiet "nilaway" nilaway ./... || failed=1
    run_quiet "deadcode" run_deadcode || failed=1
  else
    echo "PASS [go-lint] (no .go files yet)"
  fi

  run_hooks lint || failed=1
  return "$failed"
}

run_unit() {
  local failed=0

  if has_go_files; then
    run_quiet "go-test-race" env CGO_ENABLED=1 go test \
      -mod=readonly \
      -race \
      -shuffle=on \
      -count=1 \
      -timeout=5m \
      -covermode=atomic \
      -coverprofile=coverage.out \
      ./... || failed=1
    if [[ -f coverage.out ]]; then
      run_quiet "go-coverage" ./scripts/check-coverage.sh coverage.out || failed=1
    fi
    run_quiet "go-build" run_build || failed=1
  else
    echo "PASS [go-unit] (no .go files yet)"
  fi

  run_hooks unit || failed=1
  return "$failed"
}

run_security() {
  local failed=0

  if has_go_files; then
    run_quiet "gosec" gosec -fmt sarif -out gosec.sarif ./... || failed=1
    run_quiet "govulncheck" govulncheck ./... || failed=1
    run_quiet "osv-scanner" osv-scanner scan source --allow-no-lockfiles --format sarif --output-file osv.sarif . || failed=1
  else
    echo "PASS [go-security] (no .go files yet)"
  fi

  run_quiet "semgrep" run_semgrep || failed=1
  run_quiet "conftest-opa" run_conftest || failed=1
  run_quiet "sbom-cyclonedx" trivy fs \
    --skip-dirs .direnv \
    --skip-dirs .git \
    --skip-dirs vendor \
    --format cyclonedx \
    --output sbom-golang.cdx.json \
    . || failed=1
  run_quiet "trivy-fs" trivy fs \
    --skip-dirs .direnv \
    --skip-dirs .git \
    --skip-dirs vendor \
    --scanners vuln,secret,misconfig \
    --severity HIGH,CRITICAL \
    --exit-code 1 \
    --format sarif \
    --output trivy-golang.sarif \
    . || failed=1

  run_hooks security || failed=1
  return "$failed"
}

run_deep() {
  local failed=0

  if has_go_files; then
    run_quiet "go-fuzz" run_fuzz_all || failed=1
    run_quiet "staticcheck" staticcheck -checks=all ./... || failed=1
  else
    echo "PASS [go-deep] (no .go files yet)"
  fi

  run_hooks deep || failed=1
  return "$failed"
}

case "$MODE" in
--lint) run_lint ;;
--unit) run_unit ;;
--security) run_security ;;
--deep | --fuzz) run_deep ;;
--all)
  run_lint
  run_unit
  run_security
  run_deep
  ;;
*)
  echo "Usage: $0 [--lint|--unit|--security|--deep|--fuzz|--all]" >&2
  exit 2
  ;;
esac
