package analysis

import (
	"sort"
	"strconv"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/parser"
	"github.com/SilenWang/patentlint-go/internal/patent"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// CN claims checks, mirrors patentlint.analysis.cn_claims (check layer; the
// antecedent walker and spec-support adapters live in cn_walker.go /
// cn_spec_support.go).

var cnDepConnect = `所(?:述|记载|揭示|描述)的?`

var cnDepFormatSingle = rx.MustCompile(`权利要求\s*\d+[\s\S]*?` + cnDepConnect)

const (
	cnRangeSeparator    = `(?:~|至|到|[‐-―\-])`
	cnAnyItemQuantifier = `任\s*(?:意\s*)?(?:一|何)?\s*项`
)

var cnDepFormatMulti = rx.MustCompile(
	`权利要求\s*\d+` +
		`(?:` +
		`\s*` + cnRangeSeparator + `\s*(?:权利要求\s*)?\d+` +
		`(?:\s*(?:中(?:\s*的)?\s*)?` + cnAnyItemQuantifier + `)?` +
		`|` +
		`(?:\s*(?:或|、)\s*(?:权利要求\s*)?\d+)+` +
		`(?:\s*(?:中(?:\s*的)?\s*)?` + cnAnyItemQuantifier + `)?` +
		`)` +
		`[\s\S]*?` + cnDepConnect,
)

var cnIndefiniteWordingRe = rx.MustCompile(`例如|诸如|较佳|优选`)

var cnClaimNumPrefixRe = rx.MustCompile(`^[\s\u3000]*\d+\s*[.．。、]\s*`)

var cnCJKUnitTokens = `重量百分比|重量份|重量比|质量百分比|` +
	`体积百分比|体积比|原子百分比|` +
	`摩尔百分比|摩尔比|摩尔|` +
	`毫米|公釐|公分|公尺|公里|` +
	`微米|纳米|奈米|皮米|` +
	`英寸|英吋|英尺|英里|` +
	`毫克|公克|微克|奈克|皮克|纳克|` +
	`公斤|千克|公吨|盎司|磅|` +
	`毫升|公升|微升|奈升|皮升|纳升|` +
	`立方厘米|立方公分|立方米|` +
	`毫秒|微秒|纳秒|皮秒|` +
	`分钟|小时|秒钟|` +
	`千帕|百帕|兆帕|毫帕|微帕|` +
	`大气压|毫巴|` +
	`摄氏|华氏|开尔文|` +
	`千焦|兆焦|毫焦|焦耳|` +
	`千卡|卡路里|` +
	`千瓦|兆瓦|毫瓦|微瓦|` +
	`电子伏特|` +
	`毫伏|微伏|千伏|伏特|` +
	`毫安|微安|千安|安培|` +
	`毫摩尔|微摩尔|摩尔|` +
	`百万分之|百分之|` +
	`千赫|兆赫|吉赫|赫|` +
	`千比特|兆比特|比特|字节|` +
	`克|升|份|个|颗|片|秒|天|日|月|年|度|帕|巴|瓦|` +
	`倍率|倍|` +
	`结晶面|晶面|平面|方向|面`

var cnBareNumeral = rx.MustCompile(
	`(?<!\()(?<=[\u4e00-\u9fff])\s?\d{2,4}(?!\))` +
		`(?!\d)` +
		`(?!\s*(?:` + cnCJKUnitTokens + `))`,
)

var cnBareLatinRef = rx.MustCompile(
	`(?<!\()(?<=[\u4e00-\u9fff])` +
		`\s?[A-Z]{1,5}\d{1,4}[a-zA-Z]?` +
		`(?!\))(?![A-Za-z0-9])`,
)

var cnSubjectRe = rx.MustCompile(`所述的(.+?)(?:[，,]|$)`)
var cnLeadingQuantifierRe = rx.MustCompile(`^(?:一种|一个|该|所述|所述的)\s*`)
var cnDepPreambleConnect = `(?:所(?:述|记载|揭示|描述)的?|的)?`
var cnDepPrefixRe = rx.MustCompile(
	`^(?:如|根据|依据|依)?权利要求\s*\d+` +
		`(?:\s*(?:~|至|到)\s*\d+)?` +
		`(?:\s*(?:或|、)\s*\d+)*` +
		`(?:\s*中\s*任一?项)?` +
		`\s*` + cnDepPreambleConnect,
)
var cnIndepPrefixRe = rx.MustCompile(`^(?:一种|一个)\s*`)
var cnSubjectEndRe = rx.MustCompile(`(?:[，,；。]|其特征在于|其改良在于|其中)`)
var cnClaimDotPrefixRe = rx.MustCompile(`^\s*\d+\s*[.．]\s*`)

var cnTransitionPhrases = rx.MustCompile(`其特征在于|其特征是|其改进在于`)
var cnTWTerms = rx.MustCompile(`请求项|請求項`)
var cnSpecRefRe = rx.MustCompile(`如说明书|如图|参见说明书|参见图|参照说明书|参照附图`)

var cnOmnibusLangRe = rx.MustCompile(
	`如说明书(?:及附图)?(?:所述|所描述|所记载)` +
		`|如说明书和附图(?:所述|所描述|所示|所描述的)` +
		`|如(?:附图|图)\s*\d*(?:所示|所述|所描述)` +
		`|基本上如说明书(?:所述|所描述)` +
		`|如(?:前述|前文)(?:所述|所描述)说明书`,
)

var cnMarkushOpenRe = rx.MustCompile(`选自由[^，。；]{0,80}?(包括|具有|含有)`)
var cnMarkushClosedRe = rx.MustCompile(`选自由[^，。；]{0,80}?组成`)
var cnCRMMediumRe = rx.MustCompile(
	`(?:计算机|机器)\s*可读(?:存储)?(?:介质|媒体)` +
		`|存储介质` +
		`|记录介质`,
)
var cnNonTransitoryRe = rx.MustCompile(`非暂态|非暂时性|非临时性`)

func dedupeClaimIDs(ids []int) []int {
	seen := map[int]bool{}
	out := []int{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func claimByID(claims []patent.Claim, id int) (patent.Claim, bool) {
	for _, c := range claims {
		if c.ID == id {
			return c, true
		}
	}
	return patent.Claim{}, false
}

func cnClaimPreamble(claims []patent.Claim, id int) string {
	if c, ok := claimByID(claims, id); ok {
		if c.Text == "" {
			return ""
		}
		return firstRunes(c.Text, 80)
	}
	return ""
}

func claimFindings(claims []patent.Claim, ids []int, limit, preambleLen int) []contract.Value {
	out := []contract.Value{}
	for i, cid := range ids {
		if i >= limit {
			break
		}
		out = append(out, Obj(
			I("claim_id", cid),
			S("preamble", firstRunes(cnClaimPreamble(claims, cid), preambleLen)),
		))
	}
	return out
}

func claimIDsCSV(ids []int) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.Itoa(id)
	}
	return strings.Join(parts, ", ")
}

// CheckCNClaimsSequential mirrors check_claims_sequential.
func CheckCNClaimsSequential(doc *parser.CnPatentDocument) []contract.CheckItem {
	claims := doc.Claims
	if len(claims) == 0 {
		return checked(NewCheck("pass", "No claims to check.",
			"check.cn.claims.sequential.pass").Reference("审查指南"))
	}
	for i, claim := range claims {
		expected := i + 1
		if claim.ID != expected {
			return checked(NewCheck("amend",
				"Claim numbering is not sequential: expected "+strconv.Itoa(expected)+
					", found "+strconv.Itoa(claim.ID)+".",
				"check.cn.claims.sequential.amend").
				DetailsKey("details.cn.claimsSequential").
				Params(Obj(I("expected", expected), I("found", claim.ID))).
				Reference("审查指南").
				Diag(dx(
					I("expected_id", expected),
					I("found_id", claim.ID),
					I("total_claims", len(claims)),
					I("gap_position", i),
					B("is_backward", claim.ID < expected),
					S("preamble", firstRunes(claim.Text, 80)),
				)))
		}
	}
	return checked(NewCheck("pass", "Claim numbers are sequential.",
		"check.cn.claims.sequential.pass").Reference("审查指南"))
}

// CheckCNDependencyFormat mirrors check_dependency_format.
func CheckCNDependencyFormat(doc *parser.CnPatentDocument) []contract.CheckItem {
	dependents := []patent.Claim{}
	for _, c := range doc.Claims {
		if !c.Independent {
			dependents = append(dependents, c)
		}
	}
	if len(dependents) == 0 {
		return checked(NewCheck("pass", "No dependent claims to check.",
			"check.cn.claims.dependencyFormat.pass").Reference("专利法实施细则 §25"))
	}

	bad := []int{}
	for _, claim := range dependents {
		if claim.MultipleDependent {
			if !cnDepFormatMulti.Match(claim.Text) {
				bad = append(bad, claim.ID)
			}
		} else if !cnDepFormatSingle.Match(claim.Text) {
			bad = append(bad, claim.ID)
		}
	}

	if len(bad) > 0 {
		bad = dedupeClaimIDs(bad)
		claimsStr := claimIDsCSV(bad)
		return checked(NewCheck("amend",
			strconv.Itoa(len(bad))+" dependent claim(s) lack proper dependency format (claims: "+claimsStr+").",
			"check.cn.claims.dependencyFormat.amend").
			Details(strconv.Itoa(len(bad)) + " claims").
			DetailsKey("details.cn.dependencyFormat").
			Params(Obj(I("count", len(bad)), V("claims", Ints(bad)))).
			Reference("专利法实施细则 §25").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_dependents", len(dependents)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", bad[0]),
				V("findings", claimFindings(doc.Claims, bad, 5, 80)),
			)))
	}
	return checked(NewCheck("pass", "All dependent claims use proper dependency format.",
		"check.cn.claims.dependencyFormat.pass").Reference("专利法实施细则 §25"))
}

// CheckCNIndefiniteWording mirrors check_indefinite_wording_cn.
func CheckCNIndefiniteWording(doc *parser.CnPatentDocument) []contract.CheckItem {
	flagged := []int{}
	phrases := []contract.Value{}
	for _, c := range doc.Claims {
		found := []string{}
		for _, m := range cnIndefiniteWordingRe.FindAll(c.Text) {
			if !containsStringVal(found, m.Text()) {
				found = append(found, m.Text())
			}
		}
		sort.Strings(found)
		if len(found) > 0 {
			flagged = append(flagged, c.ID)
			for _, tok := range found {
				phrases = append(phrases, Obj(I("location", c.ID), S("token", tok), S("kind", "term")))
			}
		}
	}
	if len(flagged) == 0 {
		return checked(NewCheck("pass", "未检测到不确定或例示性用语。",
			"check.cn.claims.indefiniteWording.pass").Reference("审查指南 第二部分第二章 §3.2.2"))
	}
	sample := phrases
	if len(sample) > 5 {
		sample = sample[:5]
	}
	return checked(NewCheck("verify", "检测到不确定或例示性用语，建议核实权利要求是否清楚。",
		"check.cn.claims.indefiniteWording.verify").
		DetailsKey("details.cn.indefiniteWordingClaims").
		Params(Obj(
			S("list", pyStr(flagged)),
			S("claims", claimIDsCSV(flagged)),
			V("flagged_phrases", Obj(V("items", phrases))),
		)).
		Reference("审查指南 第二部分第二章 §3.2.2").
		Diag(dx(
			I("flagged_claim_count", len(flagged)),
			I("flagged_phrase_count", len(phrases)),
			V("flagged_claims_sample", Ints(flagged[:minInt(5, len(flagged))])),
			V("flagged_phrases_sample", sample),
		)))
}

func containsStringVal(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// CheckCNExcessClaimsCount mirrors check_excess_claims_count_cn.
func CheckCNExcessClaimsCount(doc *parser.CnPatentDocument) []contract.CheckItem {
	total := len(doc.Claims)
	if total <= 10 {
		return checked(NewCheck("pass",
			"未检测到 CNIPA 超项费触发条件（权利要求总数 "+strconv.Itoa(total)+" 项，实施细则 §93 免费阈值为 10 项以内）。",
			"check.cn.claims.excessClaims.pass").
			Reference("专利法实施细则 §93; CNIPA 收费办法").
			Diag(dx(I("total_count", total))))
	}
	return checked(NewCheck("verify",
		"权利要求总数 "+strconv.Itoa(total)+" 项，超过 CNIPA 之 10 项免费阈值 -- 自第 11 项起每项加收超项费。请对照当前 CNIPA 收费办法核实规费。",
		"check.cn.claims.excessClaims.verify").
		Reference("专利法实施细则 §93; CNIPA 收费办法").
		Diag(dx(I("total_count", total), I("excess_count", total-10))))
}

// CheckCNSelfDependent mirrors check_self_dependent.
func CheckCNSelfDependent(doc *parser.CnPatentDocument) []contract.CheckItem {
	bad := []int{}
	for _, c := range doc.Claims {
		for _, d := range c.Dependencies {
			if d == c.ID {
				bad = append(bad, c.ID)
				break
			}
		}
	}
	bad = dedupeClaimIDs(bad)
	if len(bad) > 0 {
		claimsStr := claimIDsCSV(bad)
		return checked(NewCheck("amend", "Self-dependent claims found: "+claimsStr+".",
			"check.cn.claims.selfDependent.amend").
			Details(claimsStr).
			DetailsKey("details.cn.selfDependent").
			Params(Obj(V("claims", Ints(bad)))).
			Reference("专利法实施细则 §25").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", bad[0]),
				V("findings", claimFindings(doc.Claims, bad, 5, 80)),
			)))
	}
	return checked(NewCheck("pass", "No self-dependent claims.",
		"check.cn.claims.selfDependent.pass").
		DetailsKey("details.cn.pass.selfDependent").Reference("专利法实施细则 §25"))
}

// CheckCNIndependentPreamble mirrors check_independent_preamble.
func CheckCNIndependentPreamble(doc *parser.CnPatentDocument) []contract.CheckItem {
	bad := []int{}
	for _, claim := range doc.Claims {
		if !claim.Independent {
			continue
		}
		body := pystr.LStrip(cnClaimNumPrefixRe.ReplaceAll(claim.Text, ""))
		if !strings.HasPrefix(body, "一种") {
			bad = append(bad, claim.ID)
		}
	}
	if len(bad) > 0 {
		bad = dedupeClaimIDs(bad)
		claimsStr := claimIDsCSV(bad)
		return checked(NewCheck("verify",
			"Independent claim(s) not opening with 「一种」: "+claimsStr+".",
			"check.cn.claims.independentPreamble.verify").
			Details(claimsStr).
			DetailsKey("details.cn.independentPreamble").
			Params(Obj(I("count", len(bad)), V("claims", Ints(bad)))).
			Reference("审查指南 第二部分第二章 §3.1.1 (canonical example form)").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", bad[0]),
			)))
	}
	return checked(NewCheck("pass", "All independent claims open with 「一种」.",
		"check.cn.claims.independentPreamble.pass").
		Reference("审查指南 第二部分第二章 §3.1.1 (canonical example form)"))
}

// CheckCNForwardDependency mirrors check_forward_dependency.
func CheckCNForwardDependency(doc *parser.CnPatentDocument) []contract.CheckItem {
	bad := []int{}
	for _, c := range doc.Claims {
		for _, d := range c.Dependencies {
			if d > c.ID {
				bad = append(bad, c.ID)
				break
			}
		}
	}
	bad = dedupeClaimIDs(bad)
	if len(bad) > 0 {
		return checked(NewCheck("amend", "Forward-referencing claims found: "+claimIDsCSV(bad)+".",
			"check.cn.claims.forwardDependency.amend").
			Details(claimIDsCSV(bad)).
			DetailsKey("details.cn.forwardDependency").
			Params(Obj(V("claims", Ints(bad)))).
			Reference("专利法实施细则 §25").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", bad[0]),
				V("findings", claimFindings(doc.Claims, bad, 5, 80)),
			)))
	}
	return checked(NewCheck("pass", "No forward-referencing dependencies.",
		"check.cn.claims.forwardDependency.pass").
		DetailsKey("details.cn.pass.forwardDependency").Reference("专利法实施细则 §25"))
}

// CheckCNSingleSentence mirrors check_single_sentence.
func CheckCNSingleSentence(doc *parser.CnPatentDocument) []contract.CheckItem {
	bad := []int{}
	var sampleLastCp contract.Value
	for _, claim := range doc.Claims {
		text := pystr.Strip(claim.Text)
		periodCount := strings.Count(text, "。")
		if periodCount != 1 || !strings.HasSuffix(text, "。") {
			bad = append(bad, claim.ID)
			if sampleLastCp == nil && text != "" {
				r := []rune(text)
				sampleLastCp = int64(r[len(r)-1])
			}
		}
	}
	if len(bad) > 0 {
		bad = dedupeClaimIDs(bad)
		claimsStr := claimIDsCSV(bad)
		return checked(NewCheck("amend",
			strconv.Itoa(len(bad))+" claim(s) have invalid sentence structure (claims: "+claimsStr+").",
			"check.cn.claims.singleSentence.amend").
			Details(strconv.Itoa(len(bad)) + " claims").
			DetailsKey("details.cn.singleSentence").
			Params(Obj(I("count", len(bad)), V("claims", Ints(bad)))).
			Reference("审查指南 第二部分第二章").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_claims", len(doc.Claims)),
				V("sample_last_codepoint", sampleLastCp),
			)))
	}
	return checked(NewCheck("pass", "All claims are single sentences ending with 。.",
		"check.cn.claims.singleSentence.pass").
		DetailsKey("details.cn.pass.singleSentence").Reference("审查指南 第二部分第二章"))
}

func refNumeralFindingDiagCN(cid int, claims []patent.Claim) *contract.OrderedMap {
	text := ""
	if c, ok := claimByID(claims, cid); ok {
		text = c.Text
	}
	var m *rx.Match
	if mm := cnBareNumeral.Search(text); mm != nil {
		m = mm
	} else {
		m = cnBareLatinRef.Search(text)
	}
	if m == nil {
		return Obj(I("claim_id", cid), V("first_match", nil), V("context_after", nil))
	}
	return Obj(
		I("claim_id", cid),
		V("first_match", m.Text()),
		V("context_after", rx.Slice(text, m.End(), m.End()+8)),
	)
}

// CheckCNReferenceNumeralParentheses mirrors check_reference_numeral_parentheses.
func CheckCNReferenceNumeralParentheses(doc *parser.CnPatentDocument) []contract.CheckItem {
	bad := []int{}
	for _, claim := range doc.Claims {
		if cnBareNumeral.Match(claim.Text) || cnBareLatinRef.Match(claim.Text) {
			bad = append(bad, claim.ID)
		}
	}
	if len(bad) > 0 {
		bad = dedupeClaimIDs(bad)
		claimsStr := claimIDsCSV(bad)
		findings := []contract.Value{}
		for i, cid := range bad {
			if i >= 5 {
				break
			}
			findings = append(findings, refNumeralFindingDiagCN(cid, doc.Claims))
		}
		return checked(NewCheck("verify",
			strconv.Itoa(len(bad))+" claim(s) have unparenthesized reference numerals (claims: "+claimsStr+").",
			"check.cn.claims.refNumeralParens.verify").
			Details(strconv.Itoa(len(bad)) + " claims").
			DetailsKey("details.cn.refNumeralParens").
			Params(Obj(I("count", len(bad)), V("claims", Ints(bad)))).
			Reference("审查指南").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", bad[0]),
				V("findings", findings),
			)))
	}
	return checked(NewCheck("pass", "All reference numerals in claims are parenthesized.",
		"check.cn.claims.refNumeralParens.pass").Reference("审查指南"))
}

// extractSubjectWithPath mirrors _extract_subject_with_path.
func extractSubjectWithPath(claimText string) (string, string) {
	text := pystr.Strip(cnClaimDotPrefixRe.ReplaceAll(claimText, ""))
	runes := []rune(text)
	if m := cnDepPrefixRe.MatchAt(text, 0); m != nil {
		remainder := rx.Slice(text, m.End(), len(runes))
		if em := cnSubjectEndRe.Search(remainder); em != nil {
			return pystr.Strip(rx.Slice(remainder, 0, em.Start())), "dep_prefix"
		}
		return pystr.Strip(remainder), "dep_prefix"
	}
	if m := cnIndepPrefixRe.MatchAt(text, 0); m != nil {
		body := rx.Slice(text, m.End(), len(runes))
		if em := cnSubjectEndRe.Search(body); em != nil {
			return pystr.Strip(rx.Slice(body, 0, em.Start())), "indep_prefix"
		}
		return pystr.Strip(body), "indep_prefix"
	}
	if em := cnSubjectEndRe.Search(text); em != nil {
		return pystr.Strip(rx.Slice(text, 0, em.Start())), "fallthrough"
	}
	if m := cnSubjectRe.Search(claimText); m != nil {
		return pystr.Strip(m.Group(1)), "subject_re"
	}
	return pystr.Strip(text), "fallthrough"
}

func normalizeSubject(subject string) string {
	return pystr.Strip(cnLeadingQuantifierRe.ReplaceAll(subject, ""))
}

// CheckCNSubjectNameConsistency mirrors check_subject_name_consistency.
func CheckCNSubjectNameConsistency(doc *parser.CnPatentDocument) []contract.CheckItem {
	dependents := []patent.Claim{}
	for _, c := range doc.Claims {
		if !c.Independent {
			dependents = append(dependents, c)
		}
	}
	if len(dependents) == 0 {
		return checked(NewCheck("pass", "No dependent claims to check.",
			"check.cn.claims.subjectConsistency.pass").Reference("审查指南 第二部分第二章"))
	}

	mismatchIDs := []int{}
	unclearIDs := []int{}
	var mismatchFP, unclearFP *contract.OrderedMap

	for _, claim := range dependents {
		if len(claim.Dependencies) == 0 {
			continue
		}
		parentID := claim.Dependencies[0]
		parent, ok := claimByID(doc.Claims, parentID)
		if !ok {
			continue
		}
		depRaw, depPath := extractSubjectWithPath(claim.Text)
		parentRaw, parentPath := extractSubjectWithPath(parent.Text)
		depSubject := normalizeSubject(depRaw)
		parentSubject := normalizeSubject(parentRaw)

		if depPath == "fallthrough" || parentPath == "fallthrough" {
			unclearIDs = append(unclearIDs, claim.ID)
			if unclearFP == nil {
				unclearFP = Obj(
					S("dep_path", depPath),
					S("parent_path", parentPath),
					I("dep_subject_charlen", len([]rune(depSubject))),
					I("parent_subject_charlen", len([]rune(parentSubject))),
				)
			}
			continue
		}
		if depSubject == "" || parentSubject == "" {
			continue
		}
		if depSubject == parentSubject {
			continue
		}
		if strings.HasSuffix(parentSubject, depSubject) || strings.HasSuffix(depSubject, parentSubject) {
			continue
		}
		mismatchIDs = append(mismatchIDs, claim.ID)
		if mismatchFP == nil {
			mismatchFP = Obj(
				S("dep_path", depPath),
				S("parent_path", parentPath),
				I("dep_subject_charlen", len([]rune(depSubject))),
				I("parent_subject_charlen", len([]rune(parentSubject))),
			)
		}
	}

	results := []contract.CheckItem{}
	if len(mismatchIDs) > 0 {
		mismatchIDs = dedupeClaimIDs(mismatchIDs)
		claimsStr := claimIDsCSV(mismatchIDs)
		results = append(results, NewCheck("verify",
			strconv.Itoa(len(mismatchIDs))+" dependent claim(s) have inconsistent subject matter (claims: "+claimsStr+").",
			"check.cn.claims.subjectConsistency.verify").
			Details(strconv.Itoa(len(mismatchIDs))+" claims").
			DetailsKey("details.cn.subjectConsistency").
			Params(Obj(I("count", len(mismatchIDs)), V("claims", Ints(mismatchIDs)))).
			Reference("审查指南 第二部分第二章").
			Diag(mismatchFP).Item())
	}
	if len(unclearIDs) > 0 {
		unclearIDs = dedupeClaimIDs(unclearIDs)
		claimsStr := claimIDsCSV(unclearIDs)
		results = append(results, NewCheck("verify",
			strconv.Itoa(len(unclearIDs))+" dependent claim(s) with an unrecognized preamble - couldn't verify subject consistency (claims: "+claimsStr+").",
			"check.cn.claims.subjectConsistencyParseUnclear.verify").
			Details(strconv.Itoa(len(unclearIDs))+" claims").
			DetailsKey("details.cn.subjectConsistencyParseUnclear").
			Params(Obj(I("count", len(unclearIDs)), V("claims", Ints(unclearIDs)))).
			Reference("审查指南 第二部分第二章").
			Diag(unclearFP).Item())
	}
	if len(results) > 0 {
		return results
	}
	return checked(NewCheck("pass", "Dependent claim subject matter is consistent.",
		"check.cn.claims.subjectConsistency.pass").Reference("审查指南 第二部分第二章"))
}

// CheckCNTransitionPhrase mirrors check_transition_phrase.
func CheckCNTransitionPhrase(doc *parser.CnPatentDocument) []contract.CheckItem {
	independents := []patent.Claim{}
	for _, c := range doc.Claims {
		if c.Independent {
			independents = append(independents, c)
		}
	}
	if len(independents) == 0 {
		return checked(NewCheck("pass", "No independent claims to check.",
			"check.cn.claims.transitionPhrase.pass").Reference("审查指南"))
	}
	bad := []int{}
	for _, claim := range independents {
		if !cnTransitionPhrases.Match(claim.Text) {
			bad = append(bad, claim.ID)
		}
	}
	if len(bad) > 0 {
		bad = dedupeClaimIDs(bad)
		claimsStr := claimIDsCSV(bad)
		findings := []contract.Value{}
		for i, cid := range bad {
			if i >= 5 {
				break
			}
			findings = append(findings, Obj(
				I("claim_id", cid),
				S("preamble", firstRunes(cnClaimPreamble(doc.Claims, cid), 120)),
			))
		}
		return checked(NewCheck("verify",
			strconv.Itoa(len(bad))+" independent claim(s) lack a transition phrase (claims: "+claimsStr+").",
			"check.cn.claims.transitionPhrase.verify").
			Details(strconv.Itoa(len(bad)) + " claims").
			DetailsKey("details.cn.transitionPhrase").
			Params(Obj(I("count", len(bad)), V("claims", Ints(bad)))).
			Reference("审查指南").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_independent", len(independents)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", bad[0]),
				V("findings", findings),
			)))
	}
	return checked(NewCheck("pass", "All independent claims contain a transition phrase.",
		"check.cn.claims.transitionPhrase.pass").
		DetailsKey("details.cn.pass.transitionPhrase").Reference("审查指南"))
}

// CheckCNTWTerminology mirrors check_tw_terminology.
func CheckCNTWTerminology(doc *parser.CnPatentDocument) []contract.CheckItem {
	type hit struct {
		cid   int
		token string
	}
	hits := []hit{}
	seen := map[string]bool{}
	for _, claim := range doc.Claims {
		for _, m := range cnTWTerms.FindAll(claim.Text) {
			token := m.Text()
			key := strconv.Itoa(claim.ID) + "\x00" + token
			if seen[key] {
				continue
			}
			seen[key] = true
			hits = append(hits, hit{claim.ID, token})
		}
	}
	if len(hits) > 0 {
		items := make([]contract.Value, 0, len(hits))
		for _, h := range hits {
			items = append(items, Obj(S("kind", "term"), S("token", h.token), I("location", h.cid)))
		}
		findings := []contract.Value{}
		for i, h := range hits {
			if i >= 5 {
				break
			}
			findings = append(findings, Obj(I("claim_id", h.cid), S("token", h.token)))
		}
		return checked(NewCheck("amend", "Taiwan-specific terminology found in claims.",
			"check.cn.claims.twTerminology.amend").
			DetailsKey("details.cn.twTerminology").
			Params(Obj(V("flagged_phrases", Obj(V("items", items))))).
			Reference("").
			Diag(dx(
				I("flagged_claim_id", hits[0].cid),
				I("hit_count", len(hits)),
				I("total_claims", len(doc.Claims)),
				V("findings", findings),
			)))
	}
	return checked(NewCheck("pass", "No Taiwan-specific terminology found.",
		"check.cn.claims.twTerminology.pass").Reference(""))
}

// CheckCNClaimsSpecReference mirrors check_claims_spec_reference.
func CheckCNClaimsSpecReference(doc *parser.CnPatentDocument) []contract.CheckItem {
	bad := []int{}
	type hit struct {
		cid   int
		token string
	}
	hits := []hit{}
	seen := map[string]bool{}
	for _, claim := range doc.Claims {
		for _, m := range cnSpecRefRe.FindAll(claim.Text) {
			token := m.Text()
			key := strconv.Itoa(claim.ID) + "\x00" + token
			if seen[key] {
				continue
			}
			seen[key] = true
			hits = append(hits, hit{claim.ID, token})
			if !containsIntVal(bad, claim.ID) {
				bad = append(bad, claim.ID)
			}
		}
	}
	if len(bad) > 0 {
		bad = dedupeClaimIDs(bad)
		claimsStr := claimIDsCSV(bad)
		items := make([]contract.Value, 0, len(hits))
		for _, h := range hits {
			items = append(items, Obj(S("kind", "reference"), S("token", h.token), I("location", h.cid)))
		}
		return checked(NewCheck("amend",
			strconv.Itoa(len(bad))+" claim(s) reference the specification or drawings (claims: "+claimsStr+").",
			"check.cn.claims.specReference.amend").
			Details(strconv.Itoa(len(bad)) + " claims").
			DetailsKey("details.cn.claimsSpecReference").
			Params(Obj(
				I("count", len(bad)),
				V("claims", Ints(bad)),
				V("flagged_phrases", Obj(V("items", items))),
			)).
			Reference("审查指南 第二部分第二章").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_claims", len(doc.Claims)),
				I("hit_count", len(hits)),
			)))
	}
	return checked(NewCheck("pass", "No claims reference the specification or drawings.",
		"check.cn.claims.specReference.pass").Reference("审查指南 第二部分第二章"))
}

// CheckCNMultiMultiDependency mirrors check_multi_multi_dependency.
func CheckCNMultiMultiDependency(doc *parser.CnPatentDocument) []contract.CheckItem {
	multiDepIDs := map[int]bool{}
	for _, c := range doc.Claims {
		if c.MultipleDependent {
			multiDepIDs[c.ID] = true
		}
	}
	bad := []int{}
	for _, claim := range doc.Claims {
		if !claim.MultipleDependent {
			continue
		}
		for _, d := range claim.Dependencies {
			if multiDepIDs[d] {
				bad = append(bad, claim.ID)
				break
			}
		}
	}
	if len(bad) > 0 {
		bad = dedupeClaimIDs(bad)
		claimsStr := claimIDsCSV(bad)
		return checked(NewCheck("amend",
			"Multiple-dependent claim(s) depend on other multiple-dependent claims: "+claimsStr+".",
			"check.cn.claims.multiMultiDep.amend").
			Details(claimsStr).
			DetailsKey("details.cn.multiMultiDep").
			Params(Obj(V("claims", Ints(bad)))).
			Reference("专利法实施细则 §25").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_multi_dep", len(multiDepIDs)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", bad[0]),
				V("findings", claimFindings(doc.Claims, bad, 5, 80)),
			)))
	}
	return checked(NewCheck("pass", "No chained multiple dependencies.",
		"check.cn.claims.multiMultiDep.pass").
		DetailsKey("details.cn.pass.multiMultiDep").Reference("专利法实施细则 §25"))
}

// CheckCNDependentOrdering mirrors check_dependent_ordering.
func CheckCNDependentOrdering(doc *parser.CnPatentDocument) []contract.CheckItem {
	claims := doc.Claims
	if len(claims) == 0 {
		return checked(NewCheck("pass", "No claims to check.",
			"check.cn.claims.dependentOrdering.pass").Reference("审查指南 第二部分第二章"))
	}
	indepPositions := []int{}
	for i, c := range claims {
		if c.Independent {
			indepPositions = append(indepPositions, i)
		}
	}
	if len(indepPositions) < 2 {
		return checked(NewCheck("pass", "Dependent claim ordering is correct.",
			"check.cn.claims.dependentOrdering.pass").Reference("审查指南 第二部分第二章"))
	}

	var rootIndependent func(claimID int, visited map[int]bool) (int, bool)
	rootIndependent = func(claimID int, visited map[int]bool) (int, bool) {
		if visited[claimID] {
			return 0, false
		}
		visited[claimID] = true
		c, ok := claimByID(claims, claimID)
		if !ok {
			return 0, false
		}
		if c.Independent {
			return c.ID, true
		}
		if len(c.Dependencies) > 0 {
			return rootIndependent(c.Dependencies[0], visited)
		}
		return 0, false
	}

	for idx := 0; idx < len(indepPositions)-1; idx++ {
		currentIndepPos := indepPositions[idx]
		nextIndepPos := indepPositions[idx+1]
		currentIndepID := claims[currentIndepPos].ID
		for j := nextIndepPos + 1; j < len(claims); j++ {
			c := claims[j]
			if c.Independent {
				continue
			}
			root, ok := rootIndependent(c.ID, map[int]bool{})
			if ok && root == currentIndepID {
				return checked(NewCheck("amend",
					"Dependent claims are not grouped with their independent claim.",
					"check.cn.claims.dependentOrdering.amend").
					DetailsKey("details.cn.dependentOrdering").
					Reference("审查指南 第二部分第二章").
					Diag(dx(
						I("total_claims", len(claims)),
						I("total_independent", len(indepPositions)),
						I("stranded_claim_id", c.ID),
						I("expected_after_independent_id", currentIndepID),
						I("actual_position", j),
						S("stranded_preamble", firstRunes(c.Text, 80)),
					)))
			}
		}
	}
	return checked(NewCheck("pass", "Dependent claim ordering is correct.",
		"check.cn.claims.dependentOrdering.pass").Reference("审查指南 第二部分第二章"))
}

// CheckCNConnectionRelationships mirrors check_connection_relationships_cn.
func CheckCNConnectionRelationships(doc *parser.CnPatentDocument) []contract.CheckItem {
	return CheckConnectionRelationships(doc.Claims, cnConnectionConfig)
}

// CheckCNOmnibusClaims mirrors check_omnibus_claims.
func CheckCNOmnibusClaims(doc *parser.CnPatentDocument) []contract.CheckItem {
	ids := DetectCNOmnibusClaims(doc)
	if len(ids) > 0 {
		claimsStr := claimIDsCSV(ids)
		return checked(NewCheck("amend",
			"Omnibus claim(s) reference the specification or drawings instead of reciting features: "+claimsStr+".",
			"check.cn.claims.omnibus.amend").
			Details(claimsStr).
			DetailsKey("details.cn.omnibusClaims").
			Params(Obj(V("claims", Ints(ids)))).
			Reference("审查指南 第二部分第二章 §3.3").
			Diag(dx(
				I("flagged_count", len(ids)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", ids[0]),
				V("findings", claimFindings(doc.Claims, ids, 5, 80)),
			)))
	}
	return checked(NewCheck("pass", "No omnibus claims found.",
		"check.cn.claims.omnibus.pass").Reference("审查指南 第二部分第二章 §3.3"))
}

// DetectCNOmnibusClaims mirrors detect_omnibus_claims_cn.
func DetectCNOmnibusClaims(doc *parser.CnPatentDocument) []int {
	out := []int{}
	for _, claim := range doc.Claims {
		cjkCount := 0
		for _, r := range claim.Text {
			if r >= 0x4E00 && r <= 0x9FFF {
				cjkCount++
			}
		}
		if cjkCount < 40 && cnOmnibusLangRe.Match(claim.Text) {
			out = append(out, claim.ID)
		}
	}
	return out
}

// CheckCNMarkushOpenTransition mirrors check_markush_open_transition.
func CheckCNMarkushOpenTransition(doc *parser.CnPatentDocument) []contract.CheckItem {
	type pair struct {
		cid        int
		transition string
	}
	pairs := []pair{}
	for _, claim := range doc.Claims {
		m := cnMarkushOpenRe.Search(claim.Text)
		if m != nil && !cnMarkushClosedRe.Match(claim.Text) {
			pairs = append(pairs, pair{claim.ID, m.Group(1)})
		}
	}
	if len(pairs) > 0 {
		ids := []int{}
		transitions := []string{}
		for _, p := range pairs {
			ids = append(ids, p.cid)
			if !containsStringVal(transitions, p.transition) {
				transitions = append(transitions, p.transition)
			}
		}
		sort.Strings(transitions)
		claimsStr := claimIDsCSV(ids)
		findings := []contract.Value{}
		for i, p := range pairs {
			if i >= 5 {
				break
			}
			findings = append(findings, Obj(
				I("claim_id", p.cid),
				S("open_transition", p.transition),
				S("preamble", firstRunes(cnClaimPreamble(doc.Claims, p.cid), 120)),
			))
		}
		return checked(NewCheck("amend",
			"Markush claim(s) use open-ended transition instead of 组成的: "+claimsStr+".",
			"check.cn.claims.markushOpenTransition.amend").
			Details(claimsStr).
			DetailsKey("details.cn.markushOpenTransition").
			Params(Obj(V("claims", Ints(ids)), V("transitions", Strs(transitions)))).
			Reference("审查指南 第二部分第十章 §9.3").
			Diag(dx(
				I("flagged_count", len(ids)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", ids[0]),
				V("transitions", Strs(transitions)),
				V("findings", findings),
			)))
	}
	return checked(NewCheck("pass", "Markush groups use closed transition 组成的.",
		"check.cn.claims.markushOpenTransition.pass").Reference("审查指南 第二部分第十章 §9.3"))
}

// DetectCNMarkushOpenTransition mirrors detect_markush_open_transition_cn.
func DetectCNMarkushOpenTransition(doc *parser.CnPatentDocument) []int {
	out := []int{}
	for _, claim := range doc.Claims {
		m := cnMarkushOpenRe.Search(claim.Text)
		if m != nil && !cnMarkushClosedRe.Match(claim.Text) {
			out = append(out, claim.ID)
		}
	}
	return out
}

// CheckCNCRMNonTransitory mirrors check_crm_non_transitory_cn.
func CheckCNCRMNonTransitory(doc *parser.CnPatentDocument) []contract.CheckItem {
	bad := []int{}
	for _, c := range doc.Claims {
		if c.Independent && cnCRMMediumRe.Match(c.Text) && !cnNonTransitoryRe.Match(c.Text) {
			bad = append(bad, c.ID)
		}
	}
	if len(bad) > 0 {
		claimsStr := claimIDsCSV(bad)
		return checked(NewCheck("amend",
			"Computer-readable medium claim(s) missing 非暂态/非暂时性: "+claimsStr+".",
			"check.cn.claims.crmNonTransitory.amend").
			Details(claimsStr).
			DetailsKey("details.cn.crmNonTransitory").
			Params(Obj(V("claims", Ints(bad)))).
			Reference("专利法 §25; 审查指南 第二部分第九章").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", bad[0]),
				V("findings", claimFindings(doc.Claims, bad, 5, 80)),
			)))
	}
	return checked(NewCheck("pass", "No CRM claims missing 非暂态.",
		"check.cn.claims.crmNonTransitory.pass").Reference("专利法 §25"))
}

func containsIntVal(xs []int, v int) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}
