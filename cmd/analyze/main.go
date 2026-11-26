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
	"strings"

	"github.com/SilenWang/patentlint-go/internal/jsonenc"
	"github.com/SilenWang/patentlint-go/internal/pipeline"
	"github.com/SilenWang/patentlint-go/internal/report"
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

	var result *pipeline.Result
	switch strings.ToUpper(jur) {
	case "US":
		result, err = pipeline.RunUS(raw)
	case "EPC":
		result, err = pipeline.RunEPC(raw)
	case "CN":
		switch {
		case strings.HasSuffix(strings.ToLower(path), ".xml"):
			result, err = pipeline.RunCNXML(raw)
		case strings.HasSuffix(strings.ToLower(path), ".zip"):
			result, err = pipeline.RunCNZip(raw)
		case strings.HasSuffix(strings.ToLower(path), ".docx"):
			result, err = pipeline.RunCN(raw)
		default:
			fmt.Fprintf(os.Stderr, "Unsupported file type for CN jurisdiction: %s\n", path)
			os.Exit(1)
		}
	case "TW":
		result, err = pipeline.RunTW(raw)
	default:
		fmt.Fprintf(os.Stderr, "unknown jurisdiction %q\n", jur)
		os.Exit(2)
	}
	if err != nil {
		if ce, ok := err.(*pipeline.CycleErrorWrapper); ok {
			fmt.Printf("PL_ERR:claim_cycle|%s\n", ce.Error())
			os.Exit(3)
		}
		fmt.Fprintf(os.Stderr, "analyze: %v\n", err)
		os.Exit(1)
	}

	reg, err := report.LoadRegistry()
	if err != nil {
		fmt.Fprintf(os.Stderr, "registry: %v\n", err)
		os.Exit(1)
	}
	rd, err := result.ToReportData(reg)
	if err != nil {
		if ce, ok := err.(*pipeline.CycleErrorWrapper); ok {
			fmt.Printf("PL_ERR:claim_cycle|%s\n", ce.Error())
			os.Exit(3)
		}
		fmt.Fprintf(os.Stderr, "report: %v\n", err)
		os.Exit(1)
	}

	enc := jsonenc.New()
	rd.AppendTo(enc)
	body := append(enc.Bytes(), '\n')

	if *out != "" {
		if err := os.WriteFile(*out, body, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write %s: %v\n", *out, err)
			os.Exit(1)
		}
		return
	}
	os.Stdout.Write(body)
}

func inferJurisdiction(path string) string {
	base := path
	if idx := strings.LastIndex(base, "/"); idx >= 0 {
		base = base[idx+1:]
	}
	switch {
	case strings.HasPrefix(base, "epc_"):
		return "EPC"
	case strings.HasPrefix(base, "cn_"):
		return "CN"
	case strings.HasPrefix(base, "tw_"):
		return "TW"
	}
	return "US"
}
