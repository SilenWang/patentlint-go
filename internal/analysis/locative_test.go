package analysis

import (
	"testing"

	"github.com/SilenWang/patentlint-go/internal/parser"
	"github.com/SilenWang/patentlint-go/internal/patent"
)

func TestCNLocativePhrases(t *testing.T) {
	cases := []struct {
		body string
		want [][3]interface{}
	}{
		{"所述散热模组设置于该基板上。", [][3]interface{}{{int64(2), "散热模组", int64(55)}}},
		{"该处理器上设置有存储器。", nil},
		{"该基板固定于该基板。", nil},
		{"所述散热模组位于该基板上。", [][3]interface{}{{int64(2), "散热模组", int64(55)}}},
		{"所述散热模组连接该处理器。", [][3]interface{}{{int64(2), "散热模组", int64(55)}}},
		{"所述散热模组耦接该处理器。", [][3]interface{}{{int64(2), "散热模组耦接", int64(60)}}},
		{"所述散热模组包含存储器。", [][3]interface{}{{int64(2), "散热模组", int64(55)}}},
	}
	for _, tc := range cases {
		doc := &parser.CnPatentDocument{Claims: []patent.Claim{
			{ID: 1, Text: "1. 一种系统，包括：处理器；以及基板。", Independent: true},
			{ID: 2, Text: "2. 如权利要求1所述的系统，其中" + tc.body, Independent: false, Dependencies: []int{1}},
		}}
		got := [][3]interface{}{}
		for _, it := range CheckCNAntecedentBasis(doc) {
			cid, _ := findingMap(it, "claim_id")
			term, _ := findingMap(it, "term")
			conf, _ := findingMap(it, "confidence_score")
			got = append(got, [3]interface{}{asInt64(cid), asString(term), asInt64(conf)})
		}
		if len(got) != len(tc.want) {
			t.Errorf("%s: findings = %v, want %v", tc.body, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%s: finding[%d] = %v, want %v", tc.body, i, got[i], tc.want[i])
			}
		}
	}
}

func TestTWLocativePhrases(t *testing.T) {
	cases := []struct {
		body string
		want [][3]interface{}
	}{
		{"所述散熱模組設置於該基板上。", [][3]interface{}{{int64(2), "散熱模組", int64(55)}}},
		{"該處理器上設置有記憶體。", nil},
		{"該基板固定於該基板。", nil},
		{"該散熱模組位於該處理器上。", [][3]interface{}{{int64(2), "散熱模組", int64(50)}}},
		{"所述散熱模組耦接該處理器。", [][3]interface{}{{int64(2), "散熱模組耦接", int64(60)}}},
		{"所述散熱模組連接該處理器。", [][3]interface{}{{int64(2), "散熱模組", int64(55)}}},
		{"所述散熱模組包含記憶體。", [][3]interface{}{{int64(2), "散熱模組", int64(55)}}},
	}
	for _, tc := range cases {
		doc := &parser.TwPatentDocument{Claims: []patent.Claim{
			{ID: 1, Text: "1. 一種系統，包括：處理器；以及基板。", Independent: true},
			{ID: 2, Text: "2. 如請求項1所述之系統，其中" + tc.body, Independent: false, Dependencies: []int{1}},
		}}
		got := [][3]interface{}{}
		for _, it := range CheckTWAntecedentBasis(doc) {
			cid, _ := findingMap(it, "claim_id")
			term, _ := findingMap(it, "term")
			conf, _ := findingMap(it, "confidence_score")
			got = append(got, [3]interface{}{asInt64(cid), asString(term), asInt64(conf)})
		}
		if len(got) != len(tc.want) {
			t.Errorf("%s: findings = %v, want %v", tc.body, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%s: finding[%d] = %v, want %v", tc.body, i, got[i], tc.want[i])
			}
		}
	}
}

// TestCNDisplayForm checks the display reference_form is prefix + normalized
// term (该基板), not the raw capture (该基板上).
func TestCNDisplayForm(t *testing.T) {
	doc := &parser.CnPatentDocument{Claims: []patent.Claim{
		{ID: 1, Text: "1. 一种系统，包括：处理器；以及基板。", Independent: true},
		{ID: 2, Text: "2. 如权利要求1所述的系统，其中所述散热模组设置于该基板上。", Independent: false, Dependencies: []int{1}},
	}}
	issues := CheckCNAntecedentBasis(doc)
	if len(issues) != 1 {
		t.Fatalf("findings = %d", len(issues))
	}
	form, _ := findingMap(issues[0], "reference_form")
	if asString(form) != "所述散热模组" {
		t.Fatalf("reference_form = %q, want 所述散热模组", asString(form))
	}
}
