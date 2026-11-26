// Package analyze owns the filename -> jurisdiction routing that both the CLI
// (cmd/analyze) and the browser entry point (cmd/pwa) share, so the WASM
// worker cannot drift from the command-line contract.
package analyze

import (
	"strings"

	"github.com/SilenWang/patentlint-go/internal/jsonenc"
	"github.com/SilenWang/patentlint-go/internal/pipeline"
	"github.com/SilenWang/patentlint-go/internal/report"
)

// UnsupportedTypeError reports a CN input whose container is not one of the
// three the CNIPA loader accepts (.docx, .xml, .zip).
type UnsupportedTypeError struct{ Path string }

func (e *UnsupportedTypeError) Error() string {
	return "Unsupported file type for CN jurisdiction: " + e.Path
}

// UnknownJurisdictionError reports a jurisdiction outside US/EPC/CN/TW.
type UnknownJurisdictionError struct{ Jurisdiction string }

func (e *UnknownJurisdictionError) Error() string {
	return "unknown jurisdiction " + e.Jurisdiction
}

// Analyse routes a document to its jurisdiction pipeline. CN additionally
// routes by container: the CNIPA parser reads .xml and converter .zip
// packages, while .docx goes through the 五书 loader.
func Analyse(path, jurisdiction string, raw []byte) (*pipeline.Result, error) {
	switch strings.ToUpper(jurisdiction) {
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
			return nil, &UnsupportedTypeError{Path: path}
		}
	case "TW":
		return pipeline.RunTW(raw)
	}
	return nil, &UnknownJurisdictionError{Jurisdiction: jurisdiction}
}

// Infer mirrors the CLI fallback: the fixture/draft name prefix selects the
// jurisdiction, US otherwise.
func Infer(path string) string {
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

// EncodeReport renders the ReportData JSON exactly like cmd/analyze does:
// pydantic declaration order, pyFloat and serde_json escaping, then one
// trailing newline. The browser returns the same bytes so a report can be
// diffed against the frozen oracle without a browser in the loop.
func EncodeReport(result *pipeline.Result) ([]byte, error) {
	reg, err := report.LoadRegistry()
	if err != nil {
		return nil, err
	}
	rd, err := result.ToReportData(reg)
	if err != nil {
		return nil, err
	}
	enc := jsonenc.New()
	rd.AppendTo(enc)
	return append(enc.Bytes(), '\n'), nil
}
