//go:build js && wasm

// Command pwa is the browser entry point of the analysis core. The Web Worker
// instantiates this module and calls
//
//	patentlintAnalyze(bytes: Uint8Array, filename: string, jurisdiction: string) -> string
//
// which returns the JSON envelope documented in internal/wasmapi. The worker
// owns the request id, deadline and cancel semantics; the core only answers
// one question at a time.
//
// Build:
//
//	GOOS=js GOARCH=wasm CGO_ENABLED=0 go build -trimpath \
//	  -ldflags "-s -w -X github.com/SilenWang/patentlint-go/internal/wasmapi.Build=$VERSION" \
//	  -o web/dist/core.wasm ./cmd/pwa
package main

import (
	"syscall/js"

	"github.com/SilenWang/patentlint-go/internal/wasmapi"
)

func main() {
	js.Global().Set("patentlintAnalyze", js.FuncOf(analyze))
	js.Global().Set("patentlintBuild", js.ValueOf(wasmapi.Build))
	// Keep the Go runtime alive for the lifetime of the Worker.
	select {}
}

func analyze(_ js.Value, args []js.Value) (result any) {
	defer func() {
		if r := recover(); r != nil {
			// A panic here means the bridge itself was misused (wrong argument
			// types). Report it as an envelope instead of killing the worker.
			result = `{"ok":false,"error":{"code":"internal_error","message":"The analyzer bridge rejected this request."}}`
		}
	}()
	if len(args) < 3 {
		return `{"ok":false,"error":{"code":"bad_request","message":"analyze expects bytes, filename and jurisdiction."}}`
	}
	src := args[0]
	if src.Type() != js.TypeObject || src.Get("byteLength").Type() != js.TypeNumber {
		return `{"ok":false,"error":{"code":"bad_request","message":"analyze expects a Uint8Array."}}`
	}
	raw := make([]byte, src.Get("byteLength").Int())
	js.CopyBytesToGo(raw, src)
	resp := wasmapi.Analyze(raw, args[1].String(), args[2].String())
	out, err := wasmapi.Marshal(resp)
	if err != nil {
		return `{"ok":false,"error":{"code":"internal_error","message":"The analyzer could not serialize its response."}}`
	}
	return out
}
