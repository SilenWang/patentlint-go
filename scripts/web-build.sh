#!/usr/bin/env bash
# Build the installable PWA: WASM core, print/PDF package, icons, release.json
# and the generated service worker.
#
#   pixi run web:build                      # version = s4-<short sha>
#   S5_VERSION=1.0.0-rc.1 pixi run web:build  # release-candidate version
#   S4_VERSION=s4.0.0 pixi run web:build      # reproduce the S4 evidence numbers
#
# Every artifact path carries its version, so a later rollback only repoints
# release.json at files that are still on disk and still in the SW cache.
set -euo pipefail
cd "$(dirname "$0")/.."

version="${S5_VERSION:-${S4_VERSION:-${1:-}}}"
if [[ -z "$version" ]]; then
  version="s4-$(git rev-parse --short HEAD 2>/dev/null || echo local)"
fi
if [[ ! "$version" =~ ^[A-Za-z0-9._-]+$ ]]; then
  echo "invalid version '$version' (allowed: letters, digits, . _ -)" >&2
  exit 2
fi

echo "== icons =="
pixi run python scripts/make-icons.py

echo "== wasm core ($version) =="
mkdir -p web/dist
GOOS=js GOARCH=wasm CGO_ENABLED=0 go build -trimpath -buildvcs=false \
  -ldflags "-s -w -X github.com/SilenWang/patentlint-go/internal/wasmapi.Build=$version" \
  -o "web/dist/core-$version.wasm" ./cmd/pwa
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" "web/dist/wasm_exec-$version.js"

echo "== print/PDF package =="
sed "s/__PDF_VERSION__/$version/" web/pdf/report.js > "web/dist/pdf-report-$version.js"

echo "== release manifest =="
pixi run python scripts/web_release.py new "$version" web/dist web/release.json
pixi run python scripts/web_release.py sw web/release.json web/sw.template.js web/sw.js

echo "== cgo audit =="
if GOOS=js GOARCH=wasm CGO_ENABLED=0 go list -deps -f '{{if .CgoFiles}}{{.ImportPath}}{{end}}' ./cmd/pwa | grep -v '^$'; then
  echo "cgo dependencies found in the browser core" >&2
  exit 1
fi
echo "no cgo packages reachable from cmd/pwa"

echo "== shell listing =="
ls -l web/dist/core-"$version".wasm web/dist/wasm_exec-"$version".js web/dist/pdf-report-"$version".js web/release.json web/sw.js
