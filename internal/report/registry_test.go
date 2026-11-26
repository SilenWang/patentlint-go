package report

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// TestRegistryMatchesOracle fails when the embedded copy of the check registry
// drifts from the frozen oracle export. The copy exists so the WASM build can
// map keys to rubric sections without a filesystem; a silent divergence would
// change rubric bucketing in the browser only.
func TestRegistryMatchesOracle(t *testing.T) {
	embedded, err := registryFS.ReadFile("check_order.json")
	if err != nil {
		t.Fatalf("read embedded registry: %v", err)
	}
	oracle, err := os.ReadFile(filepath.Join("..", "..", "oracle", "expected", "check_order.json"))
	if err != nil {
		t.Fatalf("read oracle registry: %v", err)
	}
	if !bytes.Equal(embedded, oracle) {
		t.Fatal("internal/report/check_order.json differs from oracle/expected/check_order.json")
	}
	reg, err := LoadRegistry()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if reg.Count != 346 || len(reg.Entries) != 346 {
		t.Fatalf("registry has %d/%d keys, want 346", reg.Count, len(reg.Entries))
	}
}

// TestRubricSectionWeights pins the weights sum and the section order the
// SectionGrade list is emitted in.
func TestRubricSectionWeights(t *testing.T) {
	total := 0
	for _, w := range sectionWeights {
		total += w
	}
	if total != 100 {
		t.Fatalf("section weights sum to %d, want 100", total)
	}
	want := []string{"specification", "drawings", "claims", "antecedent_spec_support", "abstract"}
	if len(sectionOrder) != len(want) {
		t.Fatalf("section order has %d entries, want %d", len(sectionOrder), len(want))
	}
	for i, s := range sectionOrder {
		if string(s) != want[i] {
			t.Fatalf("section order[%d] = %s, want %s", i, s, want[i])
		}
	}
}
