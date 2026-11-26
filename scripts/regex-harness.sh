#!/usr/bin/env bash
# Replay the frozen Python regex expectations through regexp2.
set -euo pipefail
cd "$(dirname "$0")/.."
go run ./cmd/regexharness -shim=true -samples="${SAMPLES:-10}" .
