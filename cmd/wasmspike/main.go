// Command wasmspike proves that the read-only DOCX adapter runs inside
// GOOS=js GOARCH=wasm: it embeds a multi-section, multi-header fixture, parses
// it with docxgo/v2, and prints the extraction report.
//
// Native:  go run ./cmd/wasmspike
// Wasm:    GOOS=js GOARCH=wasm CGO_ENABLED=0 go build -o dist/wasmspike.wasm ./cmd/wasmspike
//          node "$(go env GOROOT)/lib/wasm/wasm_exec.js" dist/wasmspike.wasm
package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"

	"github.com/SilenWang/patentlint-go/internal/docxspike"
)

//go:embed assets/headers_multi.docx
var fixture []byte

func main() {
	rep, err := docxspike.Extract(fixture)
	if err != nil {
		fmt.Fprintln(os.Stderr, "wasmspike:", err)
		os.Exit(1)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", " ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(rep); err != nil {
		fmt.Fprintln(os.Stderr, "wasmspike:", err)
		os.Exit(1)
	}
}
