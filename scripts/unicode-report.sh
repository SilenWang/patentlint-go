#!/usr/bin/env bash
# Unicode baseline: Go 1.26 tables vs CPython 3.12.7 (UCD 15).
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go run ./cmd/unicodereport > "$tmp/go.json"
python oracle/regex/unicode_baseline.py > "$tmp/py.json"
python scripts/compare_unicode.py "$tmp/go.json" "$tmp/py.json"
