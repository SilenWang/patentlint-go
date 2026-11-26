#!/usr/bin/env bash
# Regenerate the oracle from the pinned wheel. Requires PATENTLINT_WHEEL.
set -euo pipefail
cd "$(dirname "$0")/.."

if [[ -z "${PATENTLINT_WHEEL:-}" ]]; then
  echo "PATENTLINT_WHEEL is required (PolyForm-Strict wheel is not vendored)" >&2
  exit 2
fi

want=$(python3 -c 'import json;print(json.load(open("oracle/MANIFEST.json"))["wheel"]["sha256"])')
got=$(sha256sum "$PATENTLINT_WHEEL" | cut -d' ' -f1)
if [[ "$want" != "$got" ]]; then
  echo "refusing to refresh: wheel sha256 $got != manifest $want" >&2
  exit 1
fi

mkdir -p oracle/vendor
cp "$PATENTLINT_WHEEL" oracle/vendor/patentlint-1.0.0-py3-none-any.whl
python -m pip install --no-deps --no-index --force-reinstall oracle/vendor/patentlint-1.0.0-py3-none-any.whl >/dev/null

python oracle/generate_oracle.py
python oracle/export_check_order.py
python oracle/regex/extract_patterns.py
python oracle/regex/generate_expected.py
python oracle/make_manifest.py

echo "oracle refreshed; review git diff before committing"
