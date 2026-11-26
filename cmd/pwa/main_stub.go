//go:build !(js && wasm)

// The browser entry point only builds for GOOS=js GOARCH=wasm. This stub keeps
// `go build ./...` and `go vet ./...` usable on the host toolchain.
package main

func main() {}
