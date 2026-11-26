package pipeline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SilenWang/patentlint-go/internal/jsonenc"
	"github.com/SilenWang/patentlint-go/internal/report"
)

// TestCNTWFixturesMatchOracle re-analyses every CN and TW fixture in the
// frozen corpus (docx, CNIPA XML and converter zip) and compares the report
// bytes with oracle/expected/fixtures. The four dependency-loop fixtures are
// the frozen contract errors.
func TestCNTWFixturesMatchOracle(t *testing.T) {
	reg, err := report.LoadRegistry()
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	dir := filepath.Join("..", "..", "oracle", "fixtures")
	expectedDir := filepath.Join("..", "..", "oracle", "expected", "fixtures")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read fixtures: %v", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		stem := name
		if idx := strings.Index(name, "."); idx >= 0 {
			stem = name[:idx]
		}
		if !strings.HasPrefix(stem, "cn_") && !strings.HasPrefix(stem, "tw_") {
			continue
		}
		t.Run(stem, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			var result *Result
			switch {
			case strings.HasSuffix(name, ".xml"):
				result, err = RunCNXML(raw)
			case strings.HasSuffix(name, ".zip"):
				result, err = RunCNZip(raw)
			case strings.HasPrefix(stem, "cn_"):
				result, err = RunCN(raw)
			default:
				result, err = RunTW(raw)
			}
			isCycle := stem == "cn_cycle" || stem == "tw_cycle2"
			if isCycle {
				if _, ok := err.(*CycleErrorWrapper); !ok {
					t.Fatalf("expected the frozen cycle contract error, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("analyse: %v", err)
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
				t.Fatalf("read expected: %v", err)
			}
			if string(got) != string(want) {
				t.Fatalf("report differs from oracle/expected/fixtures/%s.json", stem)
			}
		})
	}
}
