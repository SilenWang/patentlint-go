#!/usr/bin/env bash
# Check-emission coverage against the frozen 346-key registry.
set -euo pipefail
cd "$(dirname "$0")/.."
go run ./cmd/coverage "$@"
