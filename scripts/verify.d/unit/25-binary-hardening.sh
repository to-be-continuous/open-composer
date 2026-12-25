#!/usr/bin/env bash
set -euo pipefail

tmp_dir="$(mktemp -d)"
trap 'rm -rf "$tmp_dir"' EXIT

build_hardened() {
  local out_bin="$1"
  env CGO_ENABLED=0 go build \
    -mod=readonly \
    -trimpath \
    -buildvcs=false \
    -buildmode=pie \
    -ldflags="-s -w" \
    -o "$out_bin" \
    ./cmd/open-composer
}

bin_a="${tmp_dir}/open-composer-a"
bin_b="${tmp_dir}/open-composer-b"
build_hardened "$bin_a"
build_hardened "$bin_b"

# 1. Assert bit-for-bit reproducible builds.
hash_a="$(sha256sum "$bin_a" | awk '{print $1}')"
hash_b="$(sha256sum "$bin_b" | awk '{print $1}')"
if [[ $hash_a != "$hash_b" ]]; then
  printf 'Non-reproducible build detected: %s != %s\n' "$hash_a" "$hash_b" >&2
  exit 1
fi

# 2. Assert PIE (ET_DYN + DF_1_PIE) and GNU_RELRO ELF headers.
if ! readelf -h "$bin_a" | grep -qE 'Type:[[:space:]]+DYN'; then
  echo "Binary is not built as PIE (ET_DYN)" >&2
  exit 1
fi
if ! readelf -d "$bin_a" | grep -qE 'FLAGS_1.*PIE'; then
  echo "Binary is missing DF_1_PIE dynamic flag" >&2
  exit 1
fi
if ! readelf -lW "$bin_a" | grep -q 'GNU_RELRO'; then
  echo "Binary is missing GNU_RELRO segment" >&2
  exit 1
fi

# 3. Assert zero shared library dependencies (CGO_ENABLED=0 static Go runtime).
if readelf -d "$bin_a" 2>/dev/null | grep -q '(NEEDED)'; then
  echo "Binary links against shared libraries (NEEDED); expected CGO_ENABLED=0 build" >&2
  exit 1
fi

# 4. Assert non-executable stack (no RWE GNU_STACK).
if readelf -lW "$bin_a" | grep 'GNU_STACK' | grep -q 'RWE'; then
  echo "Binary has executable stack (RWE GNU_STACK)" >&2
  exit 1
fi

# 5. Assert stripped symbols and debug sections.
if readelf -S "$bin_a" | grep -qE '\.(debug_info|symtab)\b'; then
  echo "Binary still contains debug or symbol table sections" >&2
  exit 1
fi

# 6. Assert -trimpath removed local workspace path from the binary.
if grep -Fqa "$PWD" "$bin_a"; then
  echo "Binary leaks local workspace path despite -trimpath" >&2
  exit 1
fi
