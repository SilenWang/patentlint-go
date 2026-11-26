package contract

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func readExpected(t *testing.T, name string) []byte {
	t.Helper()
	p := filepath.Join("..", "..", "oracle", "expected", name)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return b
}

// TestEmptyShellMatchesOracle locks the 23 top-level fields, their
// declaration order, null vs. [] vs. false defaults, and the trailing
// newline convention against the Python oracle.
func TestEmptyShellMatchesOracle(t *testing.T) {
	rd := &ReportData{
		Jurisdiction:          JurisdictionUS,
		LikelyPatent:          true,
		SpecificationChecks:   []CheckItem{},
		ClaimsChecks:          []CheckItem{},
		AbstractChecks:        []CheckItem{},
		DrawingsChecks:        []CheckItem{},
		ClaimTrees:            []ClaimTreeGroup{},
		AntecedentBasisIssues: []*OrderedMap{},
		UnsupportedTerms:      []UnsupportedTerm{},
	}
	want := readExpected(t, "reportdata_empty.json")
	got := append(rd.Encode(), '\n')
	if !bytes.Equal(got, want) {
		t.Fatalf("empty shell mismatch\n got: %s\nwant: %s", got, want)
	}
}

// TestFullSampleRoundTrip proves the Go model carries every field of a fully
// populated report, including ordered maps, and re-serializes byte-identically.
func TestFullSampleRoundTrip(t *testing.T) {
	want := readExpected(t, "reportdata_full.json")
	rd, err := LoadReportData(want)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	got := append(rd.Encode(), '\n')
	if !bytes.Equal(got, want) {
		t.Fatalf("full sample mismatch\n got: %s\nwant: %s", got, want)
	}
}

// TestFixtureRoundTrip runs the same round-trip over every frozen report.
func TestFixtureRoundTrip(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "oracle", "expected", "fixtures", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no frozen fixture reports found")
	}
	for _, p := range paths {
		p := p
		t.Run(filepath.Base(p), func(t *testing.T) {
			want, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			rd, err := LoadReportData(want)
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			got := append(rd.Encode(), '\n')
			if !bytes.Equal(got, want) {
				// Report the first differing offset to keep the log readable.
				i := 0
				for i < len(got) && i < len(want) && got[i] == want[i] {
					i++
				}
				lo := i - 60
				if lo < 0 {
					lo = 0
				}
				hi := i + 60
				if hi > len(want) {
					hi = len(want)
				}
				t.Fatalf("mismatch at byte %d\n got: %q\nwant: %q", i, got[lo:min(hi, len(got))], want[lo:hi])
			}
		})
	}
}
