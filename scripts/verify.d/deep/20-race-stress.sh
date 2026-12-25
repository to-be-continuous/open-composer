#!/usr/bin/env bash
set -euo pipefail

# Multi-iteration race and shuffle stress pass across Ergo actors and HTTP handlers.
env CGO_ENABLED=1 go test \
  -mod=readonly \
  -race \
  -shuffle=on \
  -count=3 \
  -timeout=5m \
  ./...
