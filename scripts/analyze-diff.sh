#!/usr/bin/env bash
# Re-analyse every frozen fixture and compare byte for byte with the oracle.
#
# Covers all four jurisdictions and both CN input formats:
#   US / EPC / CN / TW .docx, plus CNIPA .xml and converter .zip packages.
# The four dependency-loop fixtures must fail with the frozen contract error.
set -euo pipefail
cd "$(dirname "$0")/.."

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# Fixtures frozen as a RecursionError in the oracle (contract error, exit 3).
error_fixtures=" cn_cycle epc_cycle tw_cycle2 us_cycle "

pass=0
fail=0
for fixture in oracle/fixtures/*.docx oracle/fixtures/*.xml oracle/fixtures/*.zip; do
  name=$(basename "$fixture")
  stem="${name%%.*}"
  case "$stem" in
    cn_*) jur=CN ;;
    tw_*) jur=TW ;;
    epc_*) jur=EPC ;;
    us_*|empty*) jur=US ;;
    *) echo "FAIL $name: no jurisdiction mapping"; fail=$((fail+1)); continue ;;
  esac
  if [[ "$error_fixtures" == *" $stem "* ]]; then
    if go run ./cmd/analyze -jurisdiction "$jur" "$fixture" >"$tmp/$stem.out" 2>"$tmp/$stem.err"; then
      echo "FAIL $stem: expected a contract error"
      fail=$((fail+1))
    elif grep -q '^PL_ERR:claim_cycle|' "$tmp/$stem.out"; then
      echo "ok   $stem (frozen contract error)"
      pass=$((pass+1))
    else
      echo "FAIL $stem: unexpected error"
      cat "$tmp/$stem.err"
      fail=$((fail+1))
    fi
    continue
  fi
  go run ./cmd/analyze -jurisdiction "$jur" -out "$tmp/$stem.json" "$fixture"
  if cmp -s "$tmp/$stem.json" "oracle/expected/fixtures/$stem.json"; then
    echo "ok   $stem (byte-identical)"
    pass=$((pass+1))
  else
    echo "FAIL $stem differs from oracle/expected/fixtures/$stem.json"
    fail=$((fail+1))
  fi
done

echo "== analyze:diff: $pass passed, $fail failed =="
[[ "$fail" -eq 0 ]]
