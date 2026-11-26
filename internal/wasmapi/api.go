// Package wasmapi is the request/response contract between the browser worker
// and the analysis core. It is plain Go (no syscall/js), so every rule here is
// covered by `go test ./...` on the host as well as inside the WASM worker.
//
// The worker sends raw file bytes, a filename and a jurisdiction; the core
// answers with one JSON envelope:
//
//	{"ok":true,"report":{...},"meta":{...}}
//	{"ok":false,"error":{"code":"...","message":"...","details":{...}}}
//
// "report" is the same normalized ReportData JSON cmd/analyze writes, so the
// browser path is byte-comparable with the frozen oracle. Input failures reuse
// the frozen upstream codes (empty_file, encrypted_office, zip_limit_exceeded,
// claim_cycle, ...); "input_too_large", "timeout" and "cancelled" are
// transport-level outcomes produced by the worker, and "internal_error" is a
// recovered panic.
package wasmapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/SilenWang/patentlint-go/internal/analyze"
	"github.com/SilenWang/patentlint-go/internal/docx"
	"github.com/SilenWang/patentlint-go/internal/pipeline"
)

// MaxInputBytes caps the file the worker will copy into WASM memory. It is
// above any real filing (a 300-page DOCX is ~2 MiB) and low enough that a
// 4 GiB phone cannot be asked to allocate a hostile upload twice.
const MaxInputBytes = 16 << 20

// Build is stamped at link time by scripts/web-build.sh. It is surfaced in the
// UI and in every response so a cached worker cannot be mistaken for a new one.
var Build = "dev"

// analyseFn is a seam for the panic-recovery test.
var analyseFn = analyze.Analyse

// Error is the structured failure the UI renders. Message is user-facing.
type Error struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

// Meta records what the worker did with the input.
type Meta struct {
	Build        string `json:"build"`
	Jurisdiction string `json:"jurisdiction"`
	Filename     string `json:"filename"`
	InputBytes   int    `json:"inputBytes"`
	ElapsedMs    int64  `json:"elapsedMs"`
	ReportSha256 string `json:"reportSha256"`
}

// Response is the single envelope shape the worker posts back.
type Response struct {
	OK     bool            `json:"ok"`
	Report json.RawMessage `json:"report,omitempty"`
	Error  *Error          `json:"error,omitempty"`
	Meta   *Meta           `json:"meta,omitempty"`
}

// Analyze runs the routing + analysis + report assembly for one document.
// It never panics: a panic becomes an internal_error envelope so the worker
// can restart instead of dying mid-postMessage.
func Analyze(raw []byte, filename, jurisdiction string) (resp Response) {
	started := time.Now()
	meta := &Meta{Build: Build, Filename: filename, InputBytes: len(raw)}

	defer func() {
		if r := recover(); r != nil {
			resp = Response{OK: false, Error: &Error{
				Code:    "internal_error",
				Message: "The analyzer hit an internal error and was restarted. Try the document again; if it repeats, report it with the file.",
				Details: map[string]any{"panic": fmt.Sprint(r)},
			}, Meta: meta}
		}
	}()

	if jurisdiction == "" {
		jurisdiction = analyze.Infer(filename)
	}
	jurisdiction = strings.ToUpper(jurisdiction)
	meta.Jurisdiction = jurisdiction
	if len(raw) > MaxInputBytes {
		return failure("input_too_large",
			fmt.Sprintf("This file is %s; the browser analyzer accepts up to %s.", humanBytes(int64(len(raw))), humanBytes(MaxInputBytes)),
			map[string]any{"limitBytes": MaxInputBytes, "actualBytes": len(raw)}, meta)
	}
	if len(raw) == 0 {
		return failure(docx.CodeEmptyFile, docx.InputErrorMessages[docx.CodeEmptyFile], nil, meta)
	}
	switch jurisdiction {
	case "US", "EPC", "CN", "TW":
	default:
		return failure("unknown_jurisdiction",
			"Choose one of US, EPC, CN or TW before analyzing.",
			map[string]any{"jurisdiction": jurisdiction}, meta)
	}

	result, err := analyseFn(filename, jurisdiction, raw)
	if err != nil {
		return failureFromError(err, meta)
	}
	body, err := analyze.EncodeReport(result)
	if err != nil {
		return failureFromError(err, meta)
	}
	sum := sha256.Sum256(body)
	meta.ElapsedMs = time.Since(started).Milliseconds()
	meta.ReportSha256 = hex.EncodeToString(sum[:])
	return Response{OK: true, Report: json.RawMessage(body), Meta: meta}
}

// Marshal renders the envelope; it is the exact string the worker receives.
func Marshal(resp Response) (string, error) {
	b, err := json.Marshal(resp)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// failureFromError preserves the frozen upstream error codes. Anything
// unexpected is reported as analysis_failed rather than leaked as a Go error
// string.
func failureFromError(err error, meta *Meta) Response {
	switch e := err.(type) {
	case *docx.InputError:
		return failure(e.Code, e.Message, nil, meta)
	case *pipeline.CycleErrorWrapper:
		return failure("claim_cycle",
			"The claims reference each other in a loop, so no report can be built. Break the cycle and analyze again.",
			map[string]any{"claim": e.ClaimID}, meta)
	case *analyze.UnsupportedTypeError:
		return failure("unsupported_file_type",
			"CNIPA filings must be a .docx draft, an exported .xml, or a CNIPA .zip package.",
			map[string]any{"filename": e.Path}, meta)
	case *analyze.UnknownJurisdictionError:
		return failure("unknown_jurisdiction",
			"Choose one of US, EPC, CN or TW before analyzing.",
			map[string]any{"jurisdiction": e.Jurisdiction}, meta)
	}
	return failure("analysis_failed",
		"This document could not be analyzed. Check that it is the draft .docx you meant to upload.",
		nil, meta)
}

func failure(code, message string, details map[string]any, meta *Meta) Response {
	meta.ElapsedMs = 0
	return Response{OK: false, Error: &Error{Code: code, Message: message, Details: details}, Meta: meta}
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
