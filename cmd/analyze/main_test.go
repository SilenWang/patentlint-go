package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SilenWang/patentlint-go/internal/report"
)

func TestInferJurisdiction(t *testing.T) {
	cases := map[string]string{
		"oracle/fixtures/us_clean.docx": "US",
		"oracle/fixtures/epc_min.docx":  "EPC",
		"oracle/fixtures/cn_ok.docx":    "CN",
		"oracle/fixtures/cn_xml.xml":    "CN",
		"oracle/fixtures/cn_zip.zip":    "CN",
		"oracle/fixtures/tw_ok.docx":    "TW",
		"oracle/fixtures/empty.docx":    "US",
		"draft.docx":                    "US",
	}
	for path, want := range cases {
		if got := inferJurisdiction(path); got != want {
			t.Errorf("inferJurisdiction(%q) = %q, want %q", path, got, want)
		}
	}
}

// TestAnalyseRoutesWithoutJurisdictionFlag exercises the same path the CLI
// takes when `-jurisdiction` is omitted: the name prefix selects the
// jurisdiction, and CN then routes .docx/.xml/.zip to the right loader.
func TestAnalyseRoutesWithoutJurisdictionFlag(t *testing.T) {
	dir := filepath.Join("..", "..", "oracle", "fixtures")
	files := []string{
		"us_clean.docx",
		"epc_min.docx",
		"cn_ok.docx",
		"cn_xml.xml",
		"cn_zip.zip",
		"tw_ok.docx",
	}
	for _, name := range files {
		name := name
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			jur := inferJurisdiction(path)
			result, err := analyse(path, jur, raw)
			if err != nil {
				t.Fatalf("analyse(%s, %s): %v", name, jur, err)
			}
			reg, err := report.LoadRegistry()
			if err != nil {
				t.Fatalf("registry: %v", err)
			}
			if _, err := result.ToReportData(reg); err != nil {
				t.Fatalf("report %s: %v", name, err)
			}
		})
	}
}

func TestAnalyseRejectsWrongContainer(t *testing.T) {
	if _, err := analyse("draft.txt", "CN", []byte("x")); err == nil {
		t.Fatal("expected an unsupported-type error for CN + .txt")
	}
	if _, err := analyse("draft.docx", "XX", []byte("x")); err == nil {
		t.Fatal("expected an unknown-jurisdiction error")
	}
}
