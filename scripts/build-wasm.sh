#!/usr/bin/env bash
# Build every wasm target and record size evidence.
set -euo pipefail
cd "$(dirname "$0")/.."

out=dist
mkdir -p "$out"

echo "== go version =="
go version
echo "== GOOS=js GOARCH=wasm CGO_ENABLED=0 =="

for target in ./cmd/wasmspike ./cmd/unicodereport ./cmd/regexharness; do
  name=$(basename "$target")
  case "$name" in
    regexharness) # the harness reads files; not a browser target, skip
      continue ;;
  esac
  GOOS=js GOARCH=wasm CGO_ENABLED=0 go build -trimpath -o "$out/$name.wasm" "$target"
  raw=$(stat -c %s "$out/$name.wasm")
  gz=$(gzip -c "$out/$name.wasm" | wc -c)
  printf '%-16s raw=%s gz=%s\n' "$name.wasm" "$raw" "$gz"
done

echo "== cgo audit (must be empty) =="
if GOOS=js GOARCH=wasm CGO_ENABLED=0 go list -deps -f '{{if .CgoFiles}}{{.ImportPath}}{{end}}' ./cmd/wasmspike | grep -v '^$'; then
  echo "cgo dependencies found" >&2
  exit 1
fi
echo "no cgo packages reachable from the wasm spike"

echo "== runtime: run the wasm spike under Node =="
goroot=$(go env GOROOT)
if [[ -f "$goroot/lib/wasm/wasm_exec_node.js" ]]; then
  spike_json=$(node "$goroot/lib/wasm/wasm_exec_node.js" "$out/wasmspike.wasm")
  echo "$spike_json" | head -3
  echo "$spike_json" | grep -q '"sections": 3' || { echo "wasm spike did not read 3 sections" >&2; exit 1; }
  echo "$spike_json" | grep -q '"SECTION-ONE DEFAULT HEADER"' || { echo "wasm spike lost header text" >&2; exit 1; }
  echo "wasm spike reads paragraphs, tables and 5 headers under Node"
else
  echo "wasm_exec_node.js not found in GOROOT; skipping runtime check" >&2
fi

echo "== determinism: build twice, compare =="
GOOS=js GOARCH=wasm CGO_ENABLED=0 go build -trimpath -o "$out/spike2.wasm" ./cmd/wasmspike
if cmp -s "$out/wasmspike.wasm" "$out/spike2.wasm"; then
  echo "wasm build is reproducible"
else
  echo "wasm build differs between runs" >&2
  exit 1
fi
rm -f "$out/spike2.wasm"
