#!/usr/bin/env bash
# Emission-order baseline (A4/A5): sequence hashes + unregistered keys.
set -euo pipefail
cd "$(dirname "$0")/.."
go run ./cmd/orderreport .
