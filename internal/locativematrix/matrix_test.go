package locativematrix

import (
	"strings"
	"testing"
)

func TestMatrixShape(t *testing.T) {
	cases := Cases()
	if len(cases) != 120 {
		t.Fatalf("cases = %d, want 120", len(cases))
	}
	seen := map[string]bool{}
	for _, c := range cases {
		if seen[c.ID] {
			t.Fatalf("duplicate id %s", c.ID)
		}
		seen[c.ID] = true
		if c.Jurisdiction != "CN" && c.Jurisdiction != "TW" {
			t.Fatalf("%s: jurisdiction %q", c.ID, c.Jurisdiction)
		}
		if !strings.HasPrefix(c.Body, "所述") || !strings.Contains(c.Body, c.Noun) || !strings.Contains(c.Body, c.Verb) {
			t.Fatalf("%s: malformed sentence %q", c.ID, c.Body)
		}
	}
}

// TestNoWeiResidual is the S5 regression guard for KD-001: the single-character
// `位` display residual recorded by the S3 audit must not reappear.
func TestNoWeiResidual(t *testing.T) {
	results := Run()
	for _, r := range results {
		if r.Classification == ClassWeiResidual {
			t.Errorf("%s (%s): term ends with 位: %+v", r.ID, r.Body, r.Findings)
		}
	}
}

// TestResidualsAreKnown classifies every non-clean residual so a new one fails
// the build instead of silently entering the known-difference record.
func TestResidualsAreKnown(t *testing.T) {
	// Fragments deliberately kept in the display term because the wheel keeps
	// them there (S3: 耦接 / 固定於 stay part of the element name), plus the
	// fragments S5 recorded as KD-002.
	known := map[string]string{
		"耦接": "KD-003: wheel keeps 耦接 with the noun (S3 recorded)",
		"设":  "KD-002: 设于 leaves 設 on the display term",
		"設":  "KD-002: 設於 leaves 設 on the display term",
		"穿设": "KD-002: 穿设于 leaves 穿設 on the display term",
		"穿設": "KD-002: 穿設於 leaves 穿設 on the display term",
	}
	results := Run()
	for _, r := range results {
		if r.Classification != ClassVerbResidual {
			continue
		}
		for _, f := range r.Findings {
			if f.Term == r.Noun {
				continue
			}
			if _, ok := known[f.Term[len(r.Noun):]]; !ok {
				t.Errorf("%s (%s): unclassified residual term %q", r.ID, r.Body, f.Term)
			}
		}
	}
}

func TestFindingsStayOnTheDependentClaim(t *testing.T) {
	for _, r := range Run() {
		for _, f := range r.Findings {
			if f.ClaimID != 2 {
				t.Errorf("%s: finding on claim %d, want 2", r.ID, f.ClaimID)
			}
			if f.ReferenceForm == "" {
				t.Errorf("%s: empty reference_form", r.ID)
			}
		}
	}
}

func TestRunIsDeterministic(t *testing.T) {
	a, b := Run(), Run()
	if len(a) != len(b) {
		t.Fatalf("lengths differ: %d vs %d", len(a), len(b))
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Classification != b[i].Classification || len(a[i].Findings) != len(b[i].Findings) {
			t.Fatalf("run %d differs", i)
		}
	}
}
