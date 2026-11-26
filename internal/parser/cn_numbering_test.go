package parser

import "testing"

// CN claim paragraphs that carry Word auto-numbering (w:numPr) but no typed
// "N." prefix must be backfilled so the claim parser sees them (ADR-109).
func TestCNBackfillNumprClaimPrefixes(t *testing.T) {
	sections := []DocxSection{{
		HeaderText: "",
		Paragraphs: []string{
			"说明书",
			"技术领域",
			"本发明涉及一种测试系统。",
			"权利要求书",
			"一种测试系统，其特征在于，包括：处理器；以及存储器。",
			"如权利要求1所述的系统，其特征在于，所述处理器分析权利要求树。",
			"说明书摘要",
			"本发明公开一种测试系统。",
		},
		NumprFlags: []bool{false, false, false, false, true, true, false, false},
	}}
	doc := ExtractCNSections(sections)
	if len(doc.Claims) != 2 {
		t.Fatalf("claims = %d, want 2 (numPr backfill)", len(doc.Claims))
	}
	if doc.Claims[0].ID != 1 || doc.Claims[1].ID != 2 {
		t.Fatalf("claim ids = %d,%d", doc.Claims[0].ID, doc.Claims[1].ID)
	}
	if doc.Claims[1].Dependencies[0] != 1 {
		t.Fatalf("dependencies = %v", doc.Claims[1].Dependencies)
	}
}

// Two claims packed into one Word paragraph must be split before numbering so
// the backfill counter does not drift.
func TestCNPresplitMidParagraphClaim(t *testing.T) {
	paras := []string{"1. 一种测试系统，其特征在于，包括：处理器。  2. 如权利要求1所述的系统，其特征在于，所述处理器分析数据。"}
	out, flags := presplitMidParagraph(paras, []bool{false})
	if len(out) != 2 {
		t.Fatalf("presplit produced %d paragraphs: %#v", len(out), out)
	}
	if out[1][:2] != "2." {
		t.Fatalf("second chunk = %q", out[1])
	}
	if flags[0] || flags[1] {
		t.Fatalf("flags = %v", flags)
	}
}
