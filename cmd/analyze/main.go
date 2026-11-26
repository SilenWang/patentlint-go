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

	result, err := analyse(path, jur, raw)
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

// analyse routes a document to its jurisdiction pipeline. CN additionally
// routes by container: the CNIPA parser reads .xml and converter .zip
// packages, while .docx goes through the 五书 loader.
func analyse(path, jur string, raw []byte) (*pipeline.Result, error) {
	switch strings.ToUpper(jur) {
	case "US":
		return pipeline.RunUS(raw)
	case "EPC":
		return pipeline.RunEPC(raw)
	case "CN":
		lower := strings.ToLower(path)
		switch {
		case strings.HasSuffix(lower, ".xml"):
			return pipeline.RunCNXML(raw)
		case strings.HasSuffix(lower, ".zip"):
			return pipeline.RunCNZip(raw)
		case strings.HasSuffix(lower, ".docx"):
			return pipeline.RunCN(raw)
		default:
			return nil, &unsupportedTypeError{path: path}
		}
	case "TW":
		return pipeline.RunTW(raw)
	}
	return nil, &unknownJurisdictionError{jur: jur}
}

type unsupportedTypeError struct{ path string }

func (e *unsupportedTypeError) Error() string {
	return "Unsupported file type for CN jurisdiction: " + e.path
}

type unknownJurisdictionError struct{ jur string }

func (e *unknownJurisdictionError) Error() string { return "unknown jurisdiction " + e.jur }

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
