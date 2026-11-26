// Package locativematrix reconstructs the off-corpus locative/verb matrix that
// S3 used to measure the `位` display residual, and classifies what the Go
// walkers currently emit for it.
//
// The frozen corpus does not contain a case where the display form of a
// locative reference is wrong, so this matrix exists to keep the known-issue
// record honest: each case records the noun, the verb, the emitted findings and
// whether the term is the bare noun (clean), a noun plus a verb fragment
// (verb_residual) or a noun plus the single character `位` (wei_residual).
//
// The matrix is 6 nouns x 10 verbs x 2 jurisdictions = 120 cases, which is the
// shape of the S3 audit's "7/120" measurement. It is *not* the same sentence
// set S3 used; see docs/known-differences.md KD-001.
package locativematrix

import (
	"fmt"
	"sort"

	"github.com/SilenWang/patentlint-go/internal/analysis"
	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/parser"
	"github.com/SilenWang/patentlint-go/internal/patent"
)

// Case is one generated sentence.
type Case struct {
	ID           string `json:"id"`
	Jurisdiction string `json:"jurisdiction"`
	Noun         string `json:"noun"`
	Verb         string `json:"verb"`
	Body         string `json:"body"`
}

// Finding is the part of an antecedent finding this matrix compares.
type Finding struct {
	ClaimID       int64  `json:"claim_id"`
	Term          string `json:"term"`
	ReferenceForm string `json:"reference_form"`
}

// Result is one case plus what the walker emitted.
type Result struct {
	Case
	Findings       []Finding `json:"findings"`
	Classification string    `json:"classification"`
}

// Classifications, ordered by severity: a case is labelled with the first one
// that matches any of its findings.
const (
	ClassWeiResidual  = "wei_residual"
	ClassVerbResidual = "verb_residual"
	ClassClean        = "clean"
	ClassNoFinding    = "no_finding"
)

var nouns = map[string][]string{
	"CN": {"散热模组", "处理器", "基板", "存储器", "壳体", "镜头模组"},
	"TW": {"散熱模組", "處理器", "基板", "記憶體", "殼體", "鏡頭模組"},
}

var verbs = map[string][]string{
	"CN": {"位于", "位在", "设置于", "设于", "固定于", "耦接于", "耦接", "连接于", "穿设于", "形成于"},
	"TW": {"位於", "位在", "設置於", "設於", "固定於", "耦接於", "耦接", "連接於", "穿設於", "形成於"},
}

var preamble = map[string]string{
	"CN": "1. 一种系统，包括：处理器；以及基板。",
	"TW": "1. 一種系統，包括：處理器；以及基板。",
}

var bodyTail = map[string]string{
	"CN": "该基板上。",
	"TW": "該基板上。",
}

var dependentPrefix = map[string]string{
	"CN": "2. 如权利要求1所述的系统，其中",
	"TW": "2. 如請求項1所述之系統，其中",
}

// Cases returns the 120 generated sentences in a deterministic order.
func Cases() []Case {
	var out []Case
	for _, jur := range []string{"CN", "TW"} {
		for ni, noun := range nouns[jur] {
			for vi, verb := range verbs[jur] {
				out = append(out, Case{
					ID:           jur + "-" + pad(ni) + "-" + pad(vi),
					Jurisdiction: jur,
					Noun:         noun,
					Verb:         verb,
					Body:         "所述" + noun + verb + bodyTail[jur],
				})
			}
		}
	}
	return out
}

// Run executes every case and classifies the result.
func Run() []Result {
	cases := Cases()
	out := make([]Result, 0, len(cases))
	for _, c := range cases {
		res := Result{Case: c, Findings: []Finding{}}
		var findings []*contract.OrderedMap
		switch c.Jurisdiction {
		case "CN":
			doc := &parser.CnPatentDocument{Claims: []patent.Claim{
				{ID: 1, Text: preamble["CN"], Independent: true},
				{ID: 2, Text: dependentPrefix["CN"] + c.Body, Independent: false, Dependencies: []int{1}},
			}}
			findings = analysis.CheckCNAntecedentBasis(doc)
		case "TW":
			doc := &parser.TwPatentDocument{Claims: []patent.Claim{
				{ID: 1, Text: preamble["TW"], Independent: true},
				{ID: 2, Text: dependentPrefix["TW"] + c.Body, Independent: false, Dependencies: []int{1}},
			}}
			findings = analysis.CheckTWAntecedentBasis(doc)
		}
		hasWei, hasVerb := false, false
		for _, f := range findings {
			term, _ := lookup(f, "term").(string)
			claimID, _ := lookup(f, "claim_id").(int64)
			ref, _ := lookup(f, "reference_form").(string)
			res.Findings = append(res.Findings, Finding{ClaimID: claimID, Term: term, ReferenceForm: ref})
			switch {
			case hasSuffix(term, "位"):
				hasWei = true
			case term != c.Noun:
				hasVerb = true
			}
		}
		switch {
		case hasWei:
			res.Classification = ClassWeiResidual
		case hasVerb:
			res.Classification = ClassVerbResidual
		case len(res.Findings) > 0:
			res.Classification = ClassClean
		default:
			res.Classification = ClassNoFinding
		}
		out = append(out, res)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Summary counts the classifications across a run.
func Summary(results []Result) map[string]int {
	counts := map[string]int{}
	for _, r := range results {
		counts[r.Classification]++
	}
	counts["total"] = len(results)
	return counts
}

func lookup(m *contract.OrderedMap, key string) contract.Value {
	for i, k := range m.Keys {
		if k == key {
			return m.Vals[i]
		}
	}
	return nil
}

func hasSuffix(s, suffix string) bool {
	return len(s) >= len(suffix) && s[len(s)-len(suffix):] == suffix
}

func pad(n int) string { return fmt.Sprintf("%02d", n) }
