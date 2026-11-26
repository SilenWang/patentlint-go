// Command analyze runs the Go analysis core on a .docx and writes the
// normalized ReportData JSON on stdout - the same bytes patentlint's
// `ReportData.model_dump_json() + "\n"` produces.
//
// It exists so acceptance can be checked the same way the oracle was frozen:
//
//	go run ./cmd/analyze -jurisdiction US oracle/fixtures/us_clean.docx
//	cmp <(go run ./cmd/analyze -jurisdiction US oracle/fixtures/us_clean.docx) \
//	    oracle/expected/fixtures/us_clean.json
//
// A dependency loop (us_cycle / epc_cycle) is a frozen contract error, not a
// report: it exits 3 and prints "PL_ERR:claim_cycle|...".
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/SilenWang/patentlint-go/internal/analyze"
	"github.com/SilenWang/patentlint-go/internal/pipeline"
)

func main() {
	jurisdiction := flag.String("jurisdiction", "", "US, EPC, CN or TW (defaults to the fixture name prefix)")
	out := flag.String("out", "", "write the report to this file instead of stdout")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: analyze [-jurisdiction US|EPC|CN|TW] <file.docx>")
		os.Exit(2)
	}
	path := flag.Arg(0)
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read %s: %v\n", path, err)
		os.Exit(2)
	}
	jur := *jurisdiction
	if jur == "" {
		jur = inferJurisdiction(path)
	}

	result, err := analyse(path, jur, raw)
	if err != nil {
		if ce, ok := err.(*pipeline.CycleErrorWrapper); ok {
			fmt.Printf("PL_ERR:claim_cycle|%s\n", ce.Error())
			os.Exit(3)
		}
		fmt.Fprintf(os.Stderr, "analyze: %v\n", err)
		os.Exit(1)
	}

	body, err := analyze.EncodeReport(result)
	if err != nil {
		if ce, ok := err.(*pipeline.CycleErrorWrapper); ok {
			fmt.Printf("PL_ERR:claim_cycle|%s\n", ce.Error())
			os.Exit(3)
		}
		fmt.Fprintf(os.Stderr, "report: %v\n", err)
		os.Exit(1)
	}

	if *out != "" {
		if err := os.WriteFile(*out, body, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write %s: %v\n", *out, err)
			os.Exit(1)
		}
		return
	}
	os.Stdout.Write(body)
}

// analyse keeps the CLI's historic helper name; routing lives in
// internal/analyze so the WASM entry point shares it.
func analyse(path, jur string, raw []byte) (*pipeline.Result, error) {
	return analyze.Analyse(path, jur, raw)
}

func inferJurisdiction(path string) string { return analyze.Infer(path) }
