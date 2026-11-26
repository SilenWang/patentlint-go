package wasmapi

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SilenWang/patentlint-go/internal/pipeline"
)

type caseIndex struct {
	Fixtures []struct {
		Fixture      string `json:"fixture"`
		Jurisdiction string `json:"jurisdiction"`
		Outcome      string `json:"outcome"`
	} `json:"fixtures"`
}

func fixtureDir(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", "oracle", "fixtures")
}

func utf16le(s string) []byte {
	out := make([]byte, 0, len(s)*2)
	for _, r := range s {
		out = append(out, byte(r), byte(r>>8))
	}
	return out
}

// TestAnalyzeMatchesOracle is the browser contract's core claim: the envelope
// carries the same ReportData bytes the CLI writes, for every frozen report.
func TestAnalyzeMatchesOracle(t *testing.T) {
	indexPath := filepath.Join("..", "..", "oracle", "expected", "case_index.json")
	rawIndex, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatalf("read case index: %v", err)
	}
	var index caseIndex
	if err := json.Unmarshal(rawIndex, &index); err != nil {
		t.Fatalf("parse case index: %v", err)
	}
	seen := 0
	for _, tc := range index.Fixtures {
		tc := tc
		if tc.Outcome != "report" {
			continue
		}
		seen++
		t.Run(tc.Fixture, func(t *testing.T) {
			input, err := os.ReadFile(filepath.Join(fixtureDir(t), tc.Fixture))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			expected, err := os.ReadFile(filepath.Join("..", "..", "oracle", "expected", "fixtures", strings.TrimSuffix(tc.Fixture, filepath.Ext(tc.Fixture))+".json"))
			if err != nil {
				t.Fatalf("read expected: %v", err)
			}
			for run := 0; run < 2; run++ {
				resp := Analyze(input, tc.Fixture, tc.Jurisdiction)
				if !resp.OK {
					t.Fatalf("analysis failed: %+v", resp.Error)
				}
				if !bytes.Equal(resp.Report, expected) {
					t.Fatalf("report bytes differ from oracle (%d vs %d bytes)", len(resp.Report), len(expected))
				}
				if resp.Meta.ReportSha256 == "" || resp.Meta.ElapsedMs < 0 {
					t.Fatalf("meta not populated: %+v", resp.Meta)
				}
			}
		})
	}
	if seen < 20 {
		t.Fatalf("only %d report fixtures exercised; expected the full frozen set", seen)
	}
}

func TestAnalyzeInfersJurisdiction(t *testing.T) {
	input, err := os.ReadFile(filepath.Join(fixtureDir(t), "cn_ok.docx"))
	if err != nil {
		t.Fatal(err)
	}
	resp := Analyze(input, "cn_ok.docx", "")
	if !resp.OK {
		t.Fatalf("analysis failed: %+v", resp.Error)
	}
	if resp.Meta.Jurisdiction != "CN" {
		t.Fatalf("jurisdiction = %q, want CN", resp.Meta.Jurisdiction)
	}
}

func TestAnalyzeStructuredErrors(t *testing.T) {
	zipBomb := func() []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, err := zw.Create("document.xml")
		if err != nil {
			t.Fatal(err)
		}
		// 33 MiB of zeros compresses to ~33 KiB; MaxPartBytes is 32 MiB.
		if _, err := w.Write(make([]byte, 33<<20)); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}()

	ole2 := []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1}

	cases := []struct {
		name string
		raw  []byte
		file string
		jur  string
		code string
	}{
		{"empty", nil, "draft.docx", "US", "empty_file"},
		{"pdf", []byte("%PDF-1.7\n%fake"), "draft.docx", "US", "pdf_not_docx"},
		{"rtf", []byte("{\\rtf1\\ansi"), "draft.docx", "US", "rtf_not_docx"},
		{"legacy doc", append(append([]byte{}, ole2...), utf16le("WordDocument")...), "draft.docx", "US", "legacy_doc"},
		{"encrypted", append(append([]byte{}, ole2...), utf16le("EncryptedPackage")...), "draft.docx", "US", "encrypted_office"},
		{"truncated zip", []byte("PK\x03\x04garbage"), "draft.docx", "US", "not_word_package"},
		{"zip bomb", zipBomb, "draft.docx", "US", "zip_limit_exceeded"},
		{"unknown jurisdiction", []byte("x"), "draft.docx", "XX", "unknown_jurisdiction"},
		{"unsupported CN type", []byte("x"), "draft.txt", "CN", "unsupported_file_type"},
		{"oversize", make([]byte, MaxInputBytes+1), "big.docx", "US", "input_too_large"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := Analyze(tc.raw, tc.file, tc.jur)
			if resp.OK {
				t.Fatalf("expected failure, got a report")
			}
			if resp.Error == nil || resp.Error.Code != tc.code {
				t.Fatalf("code = %+v, want %s", resp.Error, tc.code)
			}
			if resp.Error.Message == "" {
				t.Fatal("error message is empty")
			}
			if resp.Meta == nil || resp.Meta.Jurisdiction == "" {
				t.Fatalf("meta missing: %+v", resp.Meta)
			}
			// The envelope must stay serializable for postMessage.
			if _, err := json.Marshal(resp); err != nil {
				t.Fatalf("marshal response: %v", err)
			}
		})
	}
}

func TestAnalyzeRecoversPanic(t *testing.T) {
	original := analyseFn
	defer func() { analyseFn = original }()
	analyseFn = func(string, string, []byte) (*pipeline.Result, error) { panic("boom") }

	resp := Analyze([]byte("x"), "draft.docx", "US")
	if resp.OK || resp.Error == nil || resp.Error.Code != "internal_error" {
		t.Fatalf("panic was not converted to internal_error: %+v", resp)
	}
	if _, err := json.Marshal(resp); err != nil {
		t.Fatalf("marshal: %v", err)
	}
}

func TestAnalyzeCycleIsContractError(t *testing.T) {
	input, err := os.ReadFile(filepath.Join(fixtureDir(t), "us_cycle.docx"))
	if err != nil {
		t.Fatal(err)
	}
	resp := Analyze(input, "us_cycle.docx", "US")
	if resp.OK || resp.Error == nil || resp.Error.Code != "claim_cycle" {
		t.Fatalf("response = %+v, want claim_cycle", resp)
	}
}
