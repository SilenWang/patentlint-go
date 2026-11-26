#!/usr/bin/env bash
# Verify the frozen oracle hashes and that the Go contract reproduces them.
set -euo pipefail
cd "$(dirname "$0")/.."

echo "== manifest + contract =="
go run ./cmd/oraclecheck .

echo "== determinism: three identical runs =="
for i in 1 2 3; do
  go run ./cmd/oraclecheck . > "/tmp/oraclecheck.$i.txt"
done
if cmp -s /tmp/oraclecheck.1.txt /tmp/oraclecheck.2.txt && cmp -s /tmp/oraclecheck.2.txt /tmp/oraclecheck.3.txt; then
  echo "three runs byte-identical"
else
  echo "runs differ" >&2
  exit 1
fi
rm -f /tmp/oraclecheck.1.txt /tmp/oraclecheck.2.txt /tmp/oraclecheck.3.txt

if [[ -n "${PATENTLINT_WHEEL:-}" ]]; then
  echo "== wheel hash =="
  want=$(python3 -c 'import json,sys;print(json.load(open("oracle/MANIFEST.json"))["wheel"]["sha256"])')
  got=$(sha256sum "$PATENTLINT_WHEEL" | cut -d' ' -f1)
  if [[ "$want" != "$got" ]]; then
    echo "wheel hash mismatch: $got != $want" >&2
    exit 1
  fi
  echo "wheel sha256 matches manifest"
else
  echo "PATENTLINT_WHEEL not set: skipping wheel hash check (frozen expected/ is already verified)"
fi
