#!/usr/bin/env bash
# Fail when a Go module dependency has no entry in NOTICE.
#
#   pixi run licenses:check
#
# The browser package is the Go binary + wasm_exec.js, so every module in the
# build graph must be attributable. Build- and test-only Pixi packages are
# listed separately in docs/licenses.md.
set -euo pipefail
cd "$(dirname "$0")/.."

missing=0
while IFS= read -r module; do
  [[ -z "$module" ]] && continue
  if ! grep -qF "$module" NOTICE; then
    echo "MISSING NOTICE entry: $module"
    missing=1
  fi
done < <(go list -m -f '{{if not .Main}}{{.Path}}{{end}}' all)

if [[ "$missing" -ne 0 ]]; then
  echo "licenses: NOTICE is incomplete" >&2
  exit 1
fi
echo "licenses: every Go module in the build graph has a NOTICE entry"
