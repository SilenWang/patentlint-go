package pipeline

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SilenWang/patentlint-go/internal/jsonenc"
	"github.com/SilenWang/patentlint-go/internal/report"
)

// TestUSFixturesMatchOracle is the S2 acceptance gate for the US chain: every
// frozen US fixture must reproduce oracle/expected/fixtures/<name>.json byte
// for byte, and the two dependency-loop fixtures must fail with the frozen
// contract error instead of producing a report.
//
// It is data-driven from the oracle directory, so a new fixture is picked up
// automatically once its expectation is frozen.
func TestUSFixturesMatchOracle(t *testing.T) {
	reg, err := report.LoadRegistry()
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	fixturesDir := filepath.Join("..", "..", "oracle", "fixtures")
	expectedDir := filepath.Join("..", "..", "oracle", "expected", "fixtures")

	entries, err := os.ReadDir(fixturesDir)
	if err != nil {
		t.Fatalf("read fixtures: %v", err)
	}
	checked := 0
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".docx") {
			continue
		}
		stem := strings.TrimSuffix(name, ".docx")
		// S2 covers US (and the empty document, which routes to US). CN/TW
		// belong to S3 and EPC to the EPC engine.
		if strings.HasPrefix(stem, "cn_") || strings.HasPrefix(stem, "tw_") || strings.HasPrefix(stem, "epc_") {
			continue
		}
		// Dependency-loop fixtures are the frozen contract error, covered by
		// TestUSDependencyLoopIsContractError.
		if strings.HasSuffix(stem, "_cycle") {
			continue
		}
		t.Run(stem, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(fixturesDir, name))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			result, err := RunUS(raw)
			if err != nil {
				if _, ok := err.(*CycleErrorWrapper); ok {
					t.Fatalf("unexpected dependency loop for %s: %v", stem, err)
				}
				t.Fatalf("analyze: %v", err)
			}
			rd, err := result.ToReportData(reg)
			if err != nil {
				t.Fatalf("report: %v", err)
			}
			enc := jsonenc.New()
			rd.AppendTo(enc)
			got := append(enc.Bytes(), '\n')
			want, err := os.ReadFile(filepath.Join(expectedDir, stem+".json"))
			if err != nil {
				t.Fatalf("read expectation: %v", err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("report differs from the oracle (%d bytes vs %d)\n%s",
					len(got), len(want), firstDifference(got, want))
			}
			checked++
		})
	}
	if checked < 8 {
		t.Fatalf("only %d US fixtures checked, expected at least 8", checked)
	}
}

// TestEPCFixturesMatchOracle is the S2 acceptance gate for the EPC chain.
func TestEPCFixturesMatchOracle(t *testing.T) {
	reg, err := report.LoadRegistry()
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	fixturesDir := filepath.Join("..", "..", "oracle", "fixtures")
	expectedDir := filepath.Join("..", "..", "oracle", "expected", "fixtures")
	for _, stem := range []string{"epc_min", "epc_xref"} {
		stem := stem
		t.Run(stem, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(fixturesDir, stem+".docx"))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			result, err := RunEPC(raw)
			if err != nil {
				t.Fatalf("analyze: %v", err)
			}
			rd, err := result.ToReportData(reg)
			if err != nil {
				t.Fatalf("report: %v", err)
			}
			enc := jsonenc.New()
			rd.AppendTo(enc)
			got := append(enc.Bytes(), '\n')
			want, err := os.ReadFile(filepath.Join(expectedDir, stem+".json"))
			if err != nil {
				t.Fatalf("read expectation: %v", err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("report differs from the oracle (%d bytes vs %d)\n%s",
					len(got), len(want), firstDifference(got, want))
			}
		})
	}
}

// TestEPCDependencyLoopIsContractError pins the epc_cycle outcome.
func TestEPCDependencyLoopIsContractError(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "oracle", "fixtures", "epc_cycle.docx"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	result, err := RunEPC(raw)
	if err != nil {
		if _, ok := err.(*CycleErrorWrapper); !ok {
			t.Fatalf("unexpected error type: %T %v", err, err)
		}
		return
	}
	reg, err := report.LoadRegistry()
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	if _, err := result.ToReportData(reg); err == nil {
		t.Fatal("expected a claim-cycle contract error, got a report")
	} else if _, ok := err.(*CycleErrorWrapper); !ok {
		t.Fatalf("unexpected error type: %T %v", err, err)
	}
}

// TestUSDependencyLoopIsContractError pins the us_cycle outcome: the oracle
// raises RecursionError inside _build_claim_trees, frozen as a contract error.
func TestUSDependencyLoopIsContractError(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "oracle", "fixtures", "us_cycle.docx"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	result, err := RunUS(raw)
	if err != nil {
		// A cycle during analysis is acceptable too, as long as it is the cycle
		// error and not a crash.
		if _, ok := err.(*CycleErrorWrapper); !ok {
			t.Fatalf("unexpected error type: %T %v", err, err)
		}
		return
	}
	reg, err := report.LoadRegistry()
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	if _, err := result.ToReportData(reg); err == nil {
		t.Fatal("expected a claim-cycle contract error, got a report")
	} else if _, ok := err.(*CycleErrorWrapper); !ok {
		t.Fatalf("unexpected error type: %T %v", err, err)
	}
}

// firstDifference renders the first differing offset so a failing acceptance
// run points at the exact field.
func firstDifference(got, want []byte) string {
	n := len(got)
	if len(want) < n {
		n = len(want)
	}
	for i := 0; i < n; i++ {
		if got[i] != want[i] {
			lo := i - 60
			if lo < 0 {
				lo = 0
			}
			return "first difference at byte " + itoa(i) + ":\n got  …" + string(got[lo:min(i+60, len(got))]) +
				"\n want …" + string(want[lo:min(i+60, len(want))])
		}
	}
	return "one report is a prefix of the other (lengths " + itoa(len(got)) + " / " + itoa(len(want)) + ")"
}
