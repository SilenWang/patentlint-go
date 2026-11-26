package analysis

import (
	"testing"

	"github.com/SilenWang/patentlint-go/internal/parser"
	"github.com/SilenWang/patentlint-go/internal/patent"
)

// TestTWConfidenceFormalPrefix pins the formal-register +5: the wheel's
// _FORMAL_PREFIXES adds 5 for 所述/前述, so the annotated confidence is 40 for
// 所述 and 35 for 該 (both 50/55 before the spec cross-check's -15).
func TestTWConfidenceFormalPrefix(t *testing.T) {
	doc := &parser.TwPatentDocument{
		Claims: []patent.Claim{
			{ID: 1, Text: "1. 一種系統，包含：一處理器。", Independent: true},
			{ID: 2, Text: "2. 如請求項1所述之系統，其中所述散熱模組連接該處理器。", Independent: false, Dependencies: []int{1}},
			{ID: 3, Text: "3. 如請求項1所述之系統，其中該散熱模組連接該處理器。", Independent: false, Dependencies: []int{1}},
		},
		TechnicalField: []string{"本發明係關於一種系統。"},
	}
	issues := CheckTWAntecedentBasis(doc)
	if len(issues) != 2 {
		t.Fatalf("findings = %d, want 2 (one per claim)", len(issues))
	}
	before := map[int]int64{}
	for _, it := range issues {
		cid, _ := findingMap(it, "claim_id")
		score, _ := findingMap(it, "confidence_score")
		before[int(asInt64(cid))] = asInt64(score)
	}
	if before[2] != 55 || before[3] != 50 {
		t.Fatalf("pre-annotate confidence = %v, want claim2 55 (所述 +5) / claim3 50 (該)", before)
	}
	AnnotateTermInSpec(issues, "本發明係關於一種系統。")
	for _, it := range issues {
		cid, _ := findingMap(it, "claim_id")
		score, _ := findingMap(it, "confidence_score")
		got := asInt64(score)
		want := int64(35)
		if int(asInt64(cid)) == 2 {
			want = 40
		}
		if got != want {
			t.Fatalf("claim %d annotated confidence = %d, want %d", asInt64(cid), got, want)
		}
	}
}

// TestTWDedupIsPerClaim pins the audit fix: the same un-introduced term in two
// different claims emits one finding per claim, not one per document.
func TestTWDedupIsPerClaim(t *testing.T) {
	doc := &parser.TwPatentDocument{
		Claims: []patent.Claim{
			{ID: 1, Text: "1. 一種系統，包含：一處理器。", Independent: true},
			{ID: 2, Text: "2. 如請求項1所述之系統，其中該散熱模組連接該處理器。", Independent: false, Dependencies: []int{1}},
			{ID: 3, Text: "3. 如請求項1所述之系統，其中該散熱模組連接該處理器。", Independent: false, Dependencies: []int{1}},
		},
	}
	issues := CheckTWAntecedentBasis(doc)
	if len(issues) != 2 {
		t.Fatalf("findings = %d, want 2 (per-claim dedup)", len(issues))
	}
	ids := map[int64]bool{}
	for _, it := range issues {
		cid, _ := findingMap(it, "claim_id")
		ids[asInt64(cid)] = true
	}
	if !ids[2] || !ids[3] {
		t.Fatalf("claim ids = %v, want 2 and 3", ids)
	}
}
