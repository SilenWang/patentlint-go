#!/usr/bin/env bash
# S2 acceptance: re-analyse every US and EPC fixture and compare byte for byte
# with the frozen oracle. Dependency-loop fixtures must fail with the contract
# error. CN/TW belong to S3.
set -euo pipefail
cd "$(dirname "$0")/.."

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

pass=0
fail=0
for fixture in oracle/fixtures/*.docx; do
  name=$(basename "$fixture" .docx)
  case "$name" in
    cn_*|tw_*) continue ;;
  esac
  if [[ "$name" == *_cycle ]]; then
    if go run ./cmd/analyze "$fixture" >"$tmp/$name.out" 2>"$tmp/$name.err"; then
      echo "FAIL $name: expected a contract error"
      fail=$((fail+1))
    elif grep -q '^PL_ERR:claim_cycle|' "$tmp/$name.out"; then
      echo "ok   $name (frozen contract error)"
      pass=$((pass+1))
    else
      echo "FAIL $name: unexpected error"
      cat "$tmp/$name.err"
      fail=$((fail+1))
    fi
    continue
  fi
  go run ./cmd/analyze -out "$tmp/$name.json" "$fixture"
  if cmp -s "$tmp/$name.json" "oracle/expected/fixtures/$name.json"; then
    echo "ok   $name (byte-identical)"
    pass=$((pass+1))
  else
    echo "FAIL $name differs from oracle/expected/fixtures/$name.json"
    fail=$((fail+1))
  fi
done

echo "== analyze:diff: $pass passed, $fail failed =="
[[ "$fail" -eq 0 ]]
