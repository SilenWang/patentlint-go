#!/usr/bin/env bash
# Full S1 acceptance sweep.
set -euo pipefail
cd "$(dirname "$0")/.."
echo "===== 1/6 go test ====="
go test ./...
echo "===== 2/6 oracle:test ====="
bash scripts/oracle-test.sh
echo "===== 3/6 regex:harness ====="
bash scripts/regex-harness.sh
echo "===== 4/6 unicode:report ====="
bash scripts/unicode-report.sh
echo "===== 5/6 order:report ====="
bash scripts/order-report.sh
echo "===== 6/6 wasm:build ====="
bash scripts/build-wasm.sh
echo "===== S1 ACCEPTANCE: PASS ====="
