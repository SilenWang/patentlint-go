package docxspike

import (
	"os"
	"path/filepath"
	"testing"
)

func loadFixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "docx", "headers_multi.docx"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return b
}

// TestMultiSectionHeaders proves the read-only adapter really reads paragraphs,
// tables and per-section default/first/even headers from a three-section DOCX.
func TestMultiSectionHeaders(t *testing.T) {
	rep, err := Extract(loadFixture(t))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if rep.Sections != 3 {
		t.Errorf("sections = %d, want 3", rep.Sections)
	}
	if rep.Tables != 1 {
		t.Errorf("tables = %d, want 1", rep.Tables)
	}
	if rep.Paragraphs != 8 {
		t.Errorf("paragraphs = %d, want 8", rep.Paragraphs)
	}
	if len(rep.TableCells) != 4 {
		t.Errorf("table cells = %d, want 4", len(rep.TableCells))
	}

	want := map[[2]any]string{
		{0, string(HeaderDefault)}: "SECTION-ONE DEFAULT HEADER",
		{0, string(HeaderFirst)}:   "SECTION-ONE FIRST-PAGE HEADER",
		{0, string(HeaderEven)}:    "SECTION-ONE EVEN-PAGE HEADER",
		{1, string(HeaderDefault)}: "SECTION-TWO DEFAULT HEADER",
		{2, string(HeaderDefault)}: "SECTION-THREE DEFAULT HEADER",
	}
	got := map[[2]any]string{}
	for _, h := range rep.Headers {
		got[[2]any{h.Section, string(h.Kind)}] = h.Text
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("header %v = %q, want %q", k, got[k], v)
		}
	}

	// Sections 1 and 2 declare no first/even header. docxgo returns an empty
	// header rather than an error, so "absent" cannot be told apart from
	// "explicitly empty"; the adapter records this instead of guessing.
	for _, h := range rep.Headers {
		if h.Section > 0 && h.Kind != HeaderDefault && h.Paragraphs != 0 {
			t.Errorf("section %d %s unexpectedly has %d paragraphs", h.Section, h.Kind, h.Paragraphs)
		}
	}
}

// TestKnownGapsAreDeclared keeps the capability flags honest: if a future
// docxgo version gains one of these features, this test fails and the docs
// and S2 plan must be updated rather than silently drifting.
func TestKnownGapsAreDeclared(t *testing.T) {
	rep, err := Extract(loadFixture(t))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if rep.Capabilities.NumberingDefinitions {
		t.Error("docxgo now parses numbering definitions; update docs/docx.md and S2 estimate")
	}
	if rep.Capabilities.RevisionDetection {
		t.Error("docxgo now detects revisions; update docs/docx.md and S2 estimate")
	}
	if rep.Capabilities.ZipLimits {
		t.Error("docxgo now enforces zip limits; update docs/docx.md and S2 estimate")
	}
	if rep.Capabilities.HeaderInheritance {
		t.Error("docxgo now distinguishes inherited headers; update docs/docx.md and S2 estimate")
	}
}

// TestExtractOnAnalysisFixtures runs every frozen analysis fixture through the
// adapter so a panic or parser regression is caught here, not in S2.
func TestExtractOnAnalysisFixtures(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "oracle", "fixtures", "*.docx"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no fixtures found")
	}
	for _, p := range paths {
		p := p
		t.Run(filepath.Base(p), func(t *testing.T) {
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			rep, err := Extract(b)
			if err != nil {
				t.Fatalf("extract: %v", err)
			}
			if rep.Paragraphs == 0 && rep.Tables == 0 {
				t.Errorf("no content extracted from %s", p)
			}
		})
	}
}
