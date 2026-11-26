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

// TW claims checks, mirrors patentlint.analysis.tw_claims (check layer; the
// antecedent walker and specification-support adapters are documented in
// docs/s3-status.md and emit their PASS tiles for the frozen corpus).

const twDepConnect = `(?:所(?:述|記載|揭示|描述))?[之的]?`

var (
	twDepFormat = rx.MustCompile(
		`(?:請求項|申請專利範圍)\s*第?\s*\d+\s*項?` +
			`(?:\s*(?:~|至|到)\s*(?:(?:請求項|申請專利範圍)\s*)?第?\s*\d+\s*項?)?` +
			`(?:\s*(?:或|、)\s*(?:(?:請求項|申請專利範圍)\s*)?第?\s*\d+\s*項?)*` +
			`(?:\s*中\s*任一?項)?` +
			`\s*` + twDepConnect,
	)
	twIndefiniteWordingRe = rx.MustCompile(`例如|諸如|較佳|優選`)
	twClaimNumPrefixRe    = rx.MustCompile(`^[\s\u3000]*\d+\s*[.．]\s*`)
	twDepPrefixRe         = rx.MustCompile(
		`^(?:如|依據|根據|依)?(?:請求項|申請專利範圍第)\s*\d+` +
			`(?:項)?` +
			`(?:\s*(?:~|至|到)\s*\d+(?:項)?)?` +
			`(?:\s*(?:或|、)\s*\d+(?:項)?)*` +
			`(?:\s*中\s*任一?項)?` +
			`\s*` + `(?:所(?:述|記載|揭示|描述)[之的]|[之的])`,
	)
	twIndepPrefixRe    = rx.MustCompile(`^(?:一種|一個)\s*`)
	twSubjectEndRe     = rx.MustCompile(`(?:[，,；。]|其特徵在於|其改良在於|其中)`)
	twLeadingQuantRe   = rx.MustCompile(`^(?:一種|一個|該|所述|所述的)\s*`)
	twSpecDrawingRefRe = rx.MustCompile(
		`如說明書所(?:述|記載|揭示|描述)` +
			`|如圖\d*所示|參見說明書|參見圖|見說明書|見圖`,
	)
	twClaimNumeralRe  = rx.MustCompile(`\((\d+)\)`)
	twMarkushOpenTW   = rx.MustCompile(`選自由[^，。；]{0,80}?(包括|具有|含有)`)
	twMarkushClosedTW = rx.MustCompile(`選自由[^，。；]{0,80}?組成`)
	twOmnibusLangTW   = rx.MustCompile(
		`如說明書(?:及附圖)?(?:所述|所描述|所記載)` +
			`|如說明書和附圖(?:所述|所描述|所示|所描述的)` +
			`|如(?:附圖|圖)\s*\d*(?:所示|所述|所描述)` +
			`|基本上如說明書(?:所述|所描述)` +
			`|如(?:前述|前文)(?:所述|所描述)說明書`,
	)
	twCRMMediumRe     = rx.MustCompile(`(?:電腦|機器)\s*可讀(?:儲存)?媒體|儲存媒體|記錄媒體`)
	twNonTransitoryTW = rx.MustCompile(`非暫態|非暫時性`)
	twBareNumeralTW   = rx.MustCompile(
		`(?<!\()(?<=[\u4e00-\u9fff])` +
			`(?<!第)(?<!請求項)(?<!至)` +
			`\s?\d{2,4}` +
			`(?!\))` +
			`(?!\d)` +
			`(?!\s*[°℃%μµΩΩa-zA-Z])` +
			`(?!\s*(?:` + cnCJKUnitTokens + `))`,
	)
	twBareLatinRefTW = rx.MustCompile(
		`(?<!\()(?<=[\x{4E00}-\x{9FFF}])` +
			`\s?[A-Z]{1,5}\d{1,4}[a-zA-Z]?` +
			`(?!\))(?![A-Za-z0-9])`,
	)
)

var twTransitionPhrases = []string{
	"其特徵在於", "其改良在於",
	"包含", "包括", "其中包括",
	"具備", "具有",
}

var twCNIPATerms = []string{
	"权利要求", "说明书", "背景技术", "具体实施方式", "发明内容", "附图说明", "其特征在于",
}

func twClaimPreamble(claims []patent.Claim, id int) string {
	for _, c := range claims {
		if c.ID == id {
			return firstRunes(c.Text, 120)
		}
	}
	return ""
}

func twClaimFindings(claims []patent.Claim, ids []int, limit, preambleLen int) []contract.Value {
	out := []contract.Value{}
	for i, cid := range ids {
		if i >= limit {
			break
		}
		preamble := ""
		for _, c := range claims {
			if c.ID == cid {
				preamble = firstRunes(c.Text, preambleLen)
				break
			}
		}
		out = append(out, Obj(I("claim_id", cid), S("preamble", preamble)))
	}
	return out
}

// CheckTWClaimsSequential mirrors check_claims_sequential.
func CheckTWClaimsSequential(doc *parser.TwPatentDocument) []contract.CheckItem {
	if len(doc.Claims) == 0 {
		return checked(NewCheck("pass", "No claims to check.",
			"check.tw.claims.sequential.pass").Reference("專利審查基準"))
	}
	for i, claim := range doc.Claims {
		expected := i + 1
		if claim.ID != expected {
			return checked(NewCheck("amend",
				"Claim numbering is not sequential: expected "+strconv.Itoa(expected)+
					", found "+strconv.Itoa(claim.ID)+".",
				"check.tw.claims.sequential.amend").
				DetailsKey("details.tw.claimsSequential").
				Params(Obj(I("expected", expected), I("found", claim.ID))).
				Reference("專利審查基準").
				Diag(dx(
					I("expected_id", expected),
					I("found_id", claim.ID),
					I("total_claims", len(doc.Claims)),
					I("gap_position", i),
					B("is_backward", claim.ID < expected),
					S("preamble", firstRunes(claim.Text, 80)),
				)))
		}
	}
	return checked(NewCheck("pass", "Claim numbers are sequential.",
		"check.tw.claims.sequential.pass").Reference("專利審查基準"))
}

// CheckTWDependencyFormat mirrors check_dependency_format.
func CheckTWDependencyFormat(doc *parser.TwPatentDocument) []contract.CheckItem {
	dependents := []patent.Claim{}
	for _, c := range doc.Claims {
		if !c.Independent {
			dependents = append(dependents, c)
		}
	}
	if len(dependents) == 0 {
		return checked(NewCheck("pass", "No dependent claims to check.",
			"check.tw.claims.dependencyFormat.pass").Reference("專利法施行細則 §18"))
	}
	bad := []int{}
	for _, claim := range dependents {
		if !twDepFormat.Match(claim.Text) {
			bad = append(bad, claim.ID)
		}
	}
	if len(bad) > 0 {
		claimsStr := claimIDsCSV(bad)
		return checked(NewCheck("amend",
			strconv.Itoa(len(bad))+" claim(s) with unrecognized dependency format (claims: "+claimsStr+").",
			"check.tw.claims.dependencyFormat.amend").
			Details(strconv.Itoa(len(bad)) + " claims").
			DetailsKey("details.tw.dependencyFormat").
			Params(Obj(I("count", len(bad)), V("claims", Ints(bad)))).
			Reference("專利法施行細則 §18").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_dependents", len(dependents)),
				I("flagged_claim_id", bad[0]),
				V("findings", twClaimFindings(doc.Claims, bad, 5, 80)),
			)))
	}
	return checked(NewCheck("pass", "All dependency references use recognized format.",
		"check.tw.claims.dependencyFormat.pass").Reference("專利法施行細則 §18"))
}

// CheckTWIndependentPreamble mirrors check_independent_preamble.
func CheckTWIndependentPreamble(doc *parser.TwPatentDocument) []contract.CheckItem {
	bad := []int{}
	for _, claim := range doc.Claims {
		if !claim.Independent {
			continue
		}
		body := pystr.LStrip(twClaimNumPrefixRe.ReplaceAll(claim.Text, ""))
		if !strings.HasPrefix(body, "一種") {
			bad = append(bad, claim.ID)
		}
	}
	if len(bad) > 0 {
		bad = dedupeClaimIDs(bad)
		sort.Ints(bad)
		claimsStr := claimIDsCSV(bad)
		return checked(NewCheck("verify",
			"Independent claim(s) not opening with 「一種」: "+claimsStr+".",
			"check.tw.claims.independentPreamble.verify").
			Details(claimsStr).
			DetailsKey("details.tw.independentPreamble").
			Params(Obj(I("count", len(bad)), V("claims", Ints(bad)))).
			Reference("專利審查基準 + TIPO 偵錯系統 Table 1 #20").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", bad[0]),
			)))
	}
	return checked(NewCheck("pass", "All independent claims open with 「一種」.",
		"check.tw.claims.independentPreamble.pass").
		Reference("專利審查基準 + TIPO 偵錯系統 Table 1 #20"))
}

// CheckTWIndefiniteWording mirrors check_indefinite_wording_tw.
func CheckTWIndefiniteWording(doc *parser.TwPatentDocument) []contract.CheckItem {
	flagged := []int{}
	phrases := []contract.Value{}
	for _, c := range doc.Claims {
		found := []string{}
		for _, m := range twIndefiniteWordingRe.FindAll(c.Text) {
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
		return checked(NewCheck("pass", "未偵測到不明確或例示性用語。",
			"check.tw.claims.indefiniteWording.pass").Reference("專利審查基準 第二篇第一章"))
	}
	sample := phrases
	if len(sample) > 5 {
		sample = sample[:5]
	}
	return checked(NewCheck("verify", "偵測到不明確或例示性用語，建議核實請求項是否明確。",
		"check.tw.claims.indefiniteWording.verify").
		DetailsKey("details.tw.indefiniteWordingClaims").
		Params(Obj(
			S("list", pyStr(flagged)),
			S("claims", claimIDsCSV(flagged)),
			V("flagged_phrases", Obj(V("items", phrases))),
		)).
		Reference("專利審查基準 第二篇第一章").
		Diag(dx(
			I("flagged_claim_count", len(flagged)),
			I("flagged_phrase_count", len(phrases)),
			V("flagged_claims_sample", Ints(flagged[:minInt(5, len(flagged))])),
			V("flagged_phrases_sample", sample),
		)))
}

// CheckTWExcessClaimsCount mirrors check_excess_claims_count_tw.
func CheckTWExcessClaimsCount(doc *parser.TwPatentDocument) []contract.CheckItem {
	total := len(doc.Claims)
	if total <= 10 {
		return checked(NewCheck("pass",
			"未偵測到 TIPO 超項費觸發條件（請求項總數 "+strconv.Itoa(total)+" 項，專利規費收取準則 §5 免費門檻為 10 項以內）。",
			"check.tw.claims.excessClaims.pass").
			Reference("專利規費收取準則 §5").
			Diag(dx(I("total_count", total))))
	}
	return checked(NewCheck("verify",
		"請求項總數 "+strconv.Itoa(total)+" 項，超過 TIPO 之 10 項免費門檻 -- 自第 11 項起每項加收超項費。請對照當前 TIPO 收費辦法查核規費。",
		"check.tw.claims.excessClaims.verify").
		Reference("專利規費收取準則 §5").
		Diag(dx(I("total_count", total), I("excess_count", total-10))))
}

// CheckTWSelfDependent mirrors check_self_dependent.
func CheckTWSelfDependent(doc *parser.TwPatentDocument) []contract.CheckItem {
	bad := []int{}
	for _, c := range doc.Claims {
		if containsIntVal(c.Dependencies, c.ID) {
			bad = append(bad, c.ID)
		}
	}
	if len(bad) > 0 {
		claimsStr := claimIDsCSV(bad)
		return checked(NewCheck("amend", "Self-dependent claims found: "+claimsStr+".",
			"check.tw.claims.selfDependent.amend").
			Details(claimsStr).
			DetailsKey("details.tw.selfDependent").
			Params(Obj(V("claims", Ints(bad)))).
			Reference("專利法施行細則 §18").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", bad[0]),
				V("findings", twClaimFindings(doc.Claims, bad, 5, 80)),
			)))
	}
	return checked(NewCheck("pass", "No self-dependent claims.",
		"check.tw.claims.selfDependent.pass").Reference("專利法施行細則 §18"))
}

// CheckTWCircularDependency mirrors check_circular_dependency.
func CheckTWCircularDependency(doc *parser.TwPatentDocument) []contract.CheckItem {
	claimsByID := map[int]patent.Claim{}
	for _, c := range doc.Claims {
		claimsByID[c.ID] = c
	}
	hasCycle := func(startID int) []int {
		visited := map[int]bool{}
		path := []int{}
		current := startID
		for {
			c, ok := claimsByID[current]
			if !ok {
				return nil
			}
			if visited[current] {
				return path
			}
			visited[current] = true
			path = append(path, current)
			if c.Independent || len(c.Dependencies) == 0 {
				return nil
			}
			current = c.Dependencies[0]
		}
	}
	for _, claim := range doc.Claims {
		if claim.Independent {
			continue
		}
		cycle := hasCycle(claim.ID)
		if len(cycle) == 0 {
			continue
		}
		terminalID := cycle[len(cycle)-1]
		if terminal, ok := claimsByID[terminalID]; ok && len(terminal.Dependencies) == 1 && terminal.Dependencies[0] == terminalID {
			continue
		}
		parts := make([]string, len(cycle))
		for i, id := range cycle {
			parts[i] = strconv.Itoa(id)
		}
		claimsStr := strings.Join(parts, " → ")
		cycleSample := cycle
		if len(cycleSample) > 10 {
			cycleSample = cycleSample[:10]
		}
		return checked(NewCheck("amend", "Circular dependency chain found: "+claimsStr+".",
			"check.tw.claims.circularDependency.amend").
			Details(claimsStr).
			DetailsKey("details.tw.circularDependency").
			Params(Obj(S("claims", claimsStr))).
			Reference("專利法施行細則 §18").
			Diag(dx(
				I("cycle_length", len(cycle)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", cycle[0]),
				V("cycle_claim_ids", Ints(cycleSample)),
				V("findings", twClaimFindings(doc.Claims, cycle, 5, 80)),
			)))
	}
	return checked(NewCheck("pass", "No circular dependencies.",
		"check.tw.claims.circularDependency.pass").Reference("專利法施行細則 §18"))
}

func twCollectCycleMemberIDs(doc *parser.TwPatentDocument) map[int]bool {
	claimsByID := map[int]patent.Claim{}
	for _, c := range doc.Claims {
		claimsByID[c.ID] = c
	}
	cycleIDs := map[int]bool{}
	for _, claim := range doc.Claims {
		if claim.Independent {
			continue
		}
		visited := map[int]bool{}
		path := []int{}
		current := claim.ID
		for {
			c, ok := claimsByID[current]
			if !ok {
				break
			}
			if visited[current] {
				for _, id := range path {
					cycleIDs[id] = true
				}
				break
			}
			visited[current] = true
			path = append(path, current)
			if c.Independent || len(c.Dependencies) == 0 {
				break
			}
			current = c.Dependencies[0]
		}
	}
	return cycleIDs
}

// CheckTWForwardDependency mirrors check_forward_dependency.
func CheckTWForwardDependency(doc *parser.TwPatentDocument) []contract.CheckItem {
	cycleIDs := twCollectCycleMemberIDs(doc)
	bad := []int{}
	for _, c := range doc.Claims {
		if cycleIDs[c.ID] {
			continue
		}
		for _, d := range c.Dependencies {
			if d > c.ID {
				bad = append(bad, c.ID)
				break
			}
		}
	}
	if len(bad) > 0 {
		return checked(NewCheck("amend", "Forward-referencing claims found: "+claimIDsCSV(bad)+".",
			"check.tw.claims.forwardDependency.amend").
			Details(claimIDsCSV(bad)).
			DetailsKey("details.tw.forwardDependency").
			Params(Obj(V("claims", Ints(bad)))).
			Reference("專利法施行細則 §18").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", bad[0]),
				V("findings", twClaimFindings(doc.Claims, bad, 5, 80)),
			)))
	}
	return checked(NewCheck("pass", "No forward dependencies.",
		"check.tw.claims.forwardDependency.pass").Reference("專利法施行細則 §18"))
}

// CheckTWSingleSentence mirrors check_single_sentence.
func CheckTWSingleSentence(doc *parser.TwPatentDocument) []contract.CheckItem {
	missingPeriod := []int{}
	multiSentence := []int{}
	var sampleMissingCp, sampleMultiCp contract.Value
	for _, claim := range doc.Claims {
		text := pystr.Strip(claim.Text)
		periodCount := strings.Count(text, "。")
		runes := []rune(text)
		var lastCp contract.Value
		if len(runes) > 0 {
			lastCp = int64(runes[len(runes)-1])
		}
		if periodCount == 0 {
			missingPeriod = append(missingPeriod, claim.ID)
			if sampleMissingCp == nil && lastCp != nil {
				sampleMissingCp = lastCp
			}
		} else if periodCount > 1 || !strings.HasSuffix(text, "。") {
			multiSentence = append(multiSentence, claim.ID)
			if sampleMultiCp == nil && lastCp != nil {
				sampleMultiCp = lastCp
			}
		}
	}
	items := []contract.CheckItem{}
	if len(missingPeriod) > 0 {
		claimsStr := claimIDsCSV(missingPeriod)
		items = append(items, NewCheck("amend",
			strconv.Itoa(len(missingPeriod))+" claim(s) missing ending period (claims: "+claimsStr+").",
			"check.tw.claims.singleSentence.amendMissingPeriod").
			Details(strconv.Itoa(len(missingPeriod))+" claims").
			DetailsKey("details.tw.singleSentenceMissingPeriod").
			Params(Obj(I("count", len(missingPeriod)), V("claims", Ints(missingPeriod)))).
			Reference("專利法施行細則 §18").
			Diag(dx(
				I("flagged_count", len(missingPeriod)),
				I("total_claims", len(doc.Claims)),
				V("sample_last_codepoint", sampleMissingCp),
			)).Item())
	}
	if len(multiSentence) > 0 {
		claimsStr := claimIDsCSV(multiSentence)
		items = append(items, NewCheck("amend",
			strconv.Itoa(len(multiSentence))+" claim(s) not written as a single sentence (claims: "+claimsStr+").",
			"check.tw.claims.singleSentence.amendMultiSentence").
			Details(strconv.Itoa(len(multiSentence))+" claims").
			DetailsKey("details.tw.singleSentenceMultiSentence").
			Params(Obj(I("count", len(multiSentence)), V("claims", Ints(multiSentence)))).
			Reference("專利法施行細則 §18").
			Diag(dx(
				I("flagged_count", len(multiSentence)),
				I("total_claims", len(doc.Claims)),
				V("sample_last_codepoint", sampleMultiCp),
			)).Item())
	}
	if len(items) > 0 {
		return items
	}
	return checked(NewCheck("pass", "All claims are single sentences.",
		"check.tw.claims.singleSentence.pass").Reference("專利法施行細則 §18"))
}

func twRefNumeralFindingDiag(cid int, claims []patent.Claim) *contract.OrderedMap {
	text := ""
	for _, c := range claims {
		if c.ID == cid {
			text = c.Text
			break
		}
	}
	var m *rx.Match
	if mm := twBareNumeralTW.Search(text); mm != nil {
		m = mm
	} else {
		m = twBareLatinRefTW.Search(text)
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

// CheckTWRefNumeralParens mirrors check_ref_numeral_parens.
func CheckTWRefNumeralParens(doc *parser.TwPatentDocument) []contract.CheckItem {
	bad := []int{}
	for _, claim := range doc.Claims {
		scanText := twDepFormat.ReplaceAllFunc(claim.Text, func(m *rx.Match) string {
			return strings.Repeat(" ", len([]rune(m.Text())))
		})
		if twBareNumeralTW.Match(scanText) || twBareLatinRefTW.Match(scanText) {
			bad = append(bad, claim.ID)
		}
	}
	if len(bad) > 0 {
		claimsStr := claimIDsCSV(bad)
		findings := []contract.Value{}
		for i, cid := range bad {
			if i >= 5 {
				break
			}
			findings = append(findings, twRefNumeralFindingDiag(cid, doc.Claims))
		}
		return checked(NewCheck("amend",
			strconv.Itoa(len(bad))+" claim(s) with reference numerals not in parentheses (claims: "+claimsStr+").",
			"check.tw.claims.refNumeralParens.amend").
			Details(strconv.Itoa(len(bad)) + " claims").
			DetailsKey("details.tw.refNumeralParens").
			Params(Obj(I("count", len(bad)), V("claims", Ints(bad)))).
			Reference("專利法施行細則 §19").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", bad[0]),
				V("findings", findings),
			)))
	}
	return checked(NewCheck("pass", "All reference numerals in claims are in parentheses.",
		"check.tw.claims.refNumeralParens.pass").Reference("專利法施行細則 §19"))
}

func twExtractSubjectWithPath(claimText string) (string, string) {
	text := pystr.Strip(twClaimNumPrefixRe.ReplaceAll(claimText, ""))
	runes := []rune(text)
	if m := twDepPrefixRe.MatchAt(text, 0); m != nil {
		remainder := rx.Slice(text, m.End(), len(runes))
		if em := twSubjectEndRe.Search(remainder); em != nil {
			return pystr.Strip(rx.Slice(remainder, 0, em.Start())), "dep_prefix"
		}
		return pystr.Strip(remainder), "dep_prefix"
	}
	if m := twIndepPrefixRe.MatchAt(text, 0); m != nil {
		body := rx.Slice(text, m.End(), len(runes))
		if cm := twDepPrefixRe.MatchAt(body, 0); cm != nil {
			body = rx.Slice(body, cm.End(), len([]rune(body)))
		}
		if em := twSubjectEndRe.Search(body); em != nil {
			return pystr.Strip(rx.Slice(body, 0, em.Start())), "indep_prefix"
		}
		return pystr.Strip(body), "indep_prefix"
	}
	if em := twSubjectEndRe.Search(text); em != nil {
		return pystr.Strip(rx.Slice(text, 0, em.Start())), "fallthrough"
	}
	return pystr.Strip(text), "fallthrough"
}

func twNormalizeSubject(subject string) string {
	return pystr.Strip(twLeadingQuantRe.ReplaceAll(subject, ""))
}

// CheckTWSubjectConsistency mirrors check_subject_consistency.
func CheckTWSubjectConsistency(doc *parser.TwPatentDocument) []contract.CheckItem {
	dependents := []patent.Claim{}
	for _, c := range doc.Claims {
		if !c.Independent {
			dependents = append(dependents, c)
		}
	}
	if len(dependents) == 0 {
		return checked(NewCheck("pass", "No dependent claims to check.",
			"check.tw.claims.subjectConsistency.pass").Reference("專利審查基準"))
	}
	deps := []int{}
	unclear := []int{}
	var mismatchFP, unclearFP *contract.OrderedMap
	for _, claim := range dependents {
		if len(claim.Dependencies) == 0 {
			continue
		}
		parent, ok := claimByID(doc.Claims, claim.Dependencies[0])
		if !ok {
			continue
		}
		depRaw, depPath := twExtractSubjectWithPath(claim.Text)
		parentRaw, parentPath := twExtractSubjectWithPath(parent.Text)
		depSubject := twNormalizeSubject(depRaw)
		parentSubject := twNormalizeSubject(parentRaw)
		if depPath == "fallthrough" || parentPath == "fallthrough" {
			unclear = append(unclear, claim.ID)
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
		if depSubject != "" && parentSubject != "" && depSubject != parentSubject {
			if strings.HasSuffix(parentSubject, "之"+depSubject) || strings.HasSuffix(depSubject, "之"+parentSubject) {
				continue
			}
			deps = append(deps, claim.ID)
			if mismatchFP == nil {
				mismatchFP = Obj(
					S("dep_path", depPath),
					S("parent_path", parentPath),
					I("dep_subject_charlen", len([]rune(depSubject))),
					I("parent_subject_charlen", len([]rune(parentSubject))),
				)
			}
		}
	}
	results := []contract.CheckItem{}
	if len(deps) > 0 {
		claimsStr := claimIDsCSV(deps)
		results = append(results, NewCheck("verify",
			strconv.Itoa(len(deps))+" dependent claim(s) with inconsistent subject matter (claims: "+claimsStr+").",
			"check.tw.claims.subjectConsistency.verify").
			Details(strconv.Itoa(len(deps))+" claims").
			DetailsKey("details.tw.subjectConsistency").
			Params(Obj(I("count", len(deps)), V("claims", Ints(deps)))).
			Reference("專利審查基準").
			Diag(mismatchFP).Item())
	}
	if len(unclear) > 0 {
		claimsStr := claimIDsCSV(unclear)
		results = append(results, NewCheck("verify",
			strconv.Itoa(len(unclear))+" dependent claim(s) with an unrecognized preamble - couldn't verify subject consistency (claims: "+claimsStr+").",
			"check.tw.claims.subjectConsistencyParseUnclear.verify").
			Details(strconv.Itoa(len(unclear))+" claims").
			DetailsKey("details.tw.subjectConsistencyParseUnclear").
			Params(Obj(I("count", len(unclear)), V("claims", Ints(unclear)))).
			Reference("專利審查基準").
			Diag(unclearFP).Item())
	}
	if len(results) > 0 {
		return results
	}
	return checked(NewCheck("pass", "All dependent claim subject matter matches parent.",
		"check.tw.claims.subjectConsistency.pass").Reference("專利審查基準"))
}

// CheckTWTransitionPhrase mirrors check_transition_phrase.
func CheckTWTransitionPhrase(doc *parser.TwPatentDocument) []contract.CheckItem {
	independents := []patent.Claim{}
	for _, c := range doc.Claims {
		if c.Independent {
			independents = append(independents, c)
		}
	}
	if len(independents) == 0 {
		return checked(NewCheck("pass", "No independent claims to check.",
			"check.tw.claims.transitionPhrase.pass").Reference("專利法施行細則 §20"))
	}
	bad := []int{}
	for _, claim := range independents {
		found := false
		for _, phrase := range twTransitionPhrases {
			if strings.Contains(claim.Text, phrase) {
				found = true
				break
			}
		}
		if !found {
			bad = append(bad, claim.ID)
		}
	}
	if len(bad) > 0 {
		claimsStr := claimIDsCSV(bad)
		findings := []contract.Value{}
		for i, cid := range bad {
			if i >= 5 {
				break
			}
			findings = append(findings, Obj(I("claim_id", cid), S("preamble", twClaimPreamble(doc.Claims, cid))))
		}
		return checked(NewCheck("verify",
			strconv.Itoa(len(bad))+" independent claim(s) missing transitional phrase (claims: "+claimsStr+").",
			"check.tw.claims.transitionPhrase.verify").
			Details(strconv.Itoa(len(bad)) + " claims").
			DetailsKey("details.tw.transitionPhrase").
			Params(Obj(I("count", len(bad)), V("claims", Ints(bad)))).
			Reference("專利法施行細則 §20").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_independent", len(independents)),
				I("flagged_claim_id", bad[0]),
				V("findings", findings),
			)))
	}
	return checked(NewCheck("pass", "All independent claims contain a transitional phrase.",
		"check.tw.claims.transitionPhrase.pass").Reference("專利法施行細則 §20"))
}

// CheckTWCNTerminology mirrors check_cn_terminology.
func CheckTWCNTerminology(doc *parser.TwPatentDocument) []contract.CheckItem {
	allText := []string{}
	for _, c := range doc.Claims {
		allText = append(allText, c.Text)
	}
	text := strings.Join(allText, " ")
	found := []string{}
	for _, term := range twCNIPATerms {
		if strings.Contains(text, term) {
			found = append(found, term)
		}
	}
	if len(found) > 0 {
		items := make([]contract.Value, 0, len(found))
		for _, t := range found {
			items = append(items, Obj(S("kind", "term"), S("token", t)))
		}
		findings := []contract.Value{}
		for _, term := range found {
			for _, c := range doc.Claims {
				if !strings.Contains(c.Text, term) {
					continue
				}
				if len(findings) >= 5 {
					break
				}
				findings = append(findings, Obj(I("claim_id", c.ID), S("token", term)))
			}
			if len(findings) >= 5 {
				break
			}
		}
		return checked(NewCheck("amend", "CNIPA terminology found: "+strings.Join(found, ", ")+".",
			"check.tw.claims.cnTerminology.amend").
			Details(strings.Join(found, ", ")).
			DetailsKey("details.tw.cnTerminology").
			Params(Obj(
				S("detail", strings.Join(found, ", ")),
				V("flagged_phrases", Obj(V("items", items))),
			)).
			Diag(dx(
				I("hit_count", len(found)),
				I("total_terms_scanned", len(twCNIPATerms)),
				V("findings", findings),
			)))
	}
	return checked(NewCheck("pass", "Claims use correct TIPO terminology.",
		"check.tw.claims.cnTerminology.pass"))
}

// CheckTWSpecDrawingRef mirrors check_spec_drawing_ref.
func CheckTWSpecDrawingRef(doc *parser.TwPatentDocument) []contract.CheckItem {
	foundRefs := []string{}
	for _, claim := range doc.Claims {
		for _, m := range twSpecDrawingRefRe.FindAll(claim.Text) {
			foundRefs = append(foundRefs, m.Text())
		}
	}
	if len(foundRefs) > 0 {
		unique := dedupeStrings(foundRefs)
		sort.Strings(unique)
		detail := strings.Join(unique, "、")
		items := make([]contract.Value, 0, len(unique))
		for _, r := range unique {
			items = append(items, Obj(S("kind", "reference"), S("token", r)))
		}
		findings := []contract.Value{}
		for _, c := range doc.Claims {
			if len(findings) >= 5 {
				break
			}
			if m := twSpecDrawingRefRe.Search(c.Text); m != nil {
				findings = append(findings, Obj(
					I("claim_id", c.ID),
					S("matched_phrase", firstRunes(m.Text(), 80)),
				))
			}
		}
		return checked(NewCheck("amend", "Claims reference specification or drawings.",
			"check.tw.claims.specDrawingRef.amend").
			DetailsKey("details.tw.specDrawingRef").
			Params(Obj(
				S("detail", detail),
				V("flagged_phrases", Obj(V("items", items))),
			)).
			Reference("專利法施行細則 §19").
			Diag(dx(
				I("hit_count", len(foundRefs)),
				I("unique_patterns", len(unique)),
				V("findings", findings),
			)))
	}
	return checked(NewCheck("pass", "No specification or drawing references in claims.",
		"check.tw.claims.specDrawingRef.pass").Reference("專利法施行細則 §19"))
}

func dedupeStrings(xs []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, x := range xs {
		if seen[x] {
			continue
		}
		seen[x] = true
		out = append(out, x)
	}
	return out
}

// CheckTWMultiDepOnMultiDep mirrors check_multi_dep_on_multi_dep.
func CheckTWMultiDepOnMultiDep(doc *parser.TwPatentDocument) []contract.CheckItem {
	multiDepIDs := map[int]bool{}
	for _, c := range doc.Claims {
		if c.MultipleDependent {
			multiDepIDs[c.ID] = true
		}
	}
	if len(multiDepIDs) == 0 {
		return checked(NewCheck("pass", "No multi-dependent-on-multi-dependent claims.",
			"check.tw.claims.multiDepOnMultiDep.pass").Reference("專利法施行細則 §18"))
	}
	claimsByID := map[int]patent.Claim{}
	for _, c := range doc.Claims {
		claimsByID[c.ID] = c
	}
	var getAllDeps func(claimID int, visited map[int]bool)
	getAllDeps = func(claimID int, visited map[int]bool) {
		if visited[claimID] {
			return
		}
		visited[claimID] = true
		if c, ok := claimsByID[claimID]; ok {
			for _, d := range c.Dependencies {
				getAllDeps(d, visited)
			}
		}
	}
	bad := []int{}
	for _, claim := range doc.Claims {
		if !claim.MultipleDependent {
			continue
		}
		visited := map[int]bool{}
		getAllDeps(claim.ID, visited)
		delete(visited, claim.ID)
		for d := range visited {
			if multiDepIDs[d] {
				bad = append(bad, claim.ID)
				break
			}
		}
	}
	if len(bad) > 0 {
		claimsStr := claimIDsCSV(bad)
		return checked(NewCheck("amend",
			"Multi-dependent claim depends on another multi-dependent claim: "+claimsStr+".",
			"check.tw.claims.multiDepOnMultiDep.amend").
			Details(claimsStr).
			DetailsKey("details.tw.multiDepOnMultiDep").
			Params(Obj(V("claims", Ints(bad)))).
			Reference("專利法施行細則 §18").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_multi_dep", len(multiDepIDs)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", bad[0]),
				V("findings", twClaimFindings(doc.Claims, bad, 5, 80)),
			)))
	}
	return checked(NewCheck("pass", "No multi-dependent-on-multi-dependent claims.",
		"check.tw.claims.multiDepOnMultiDep.pass").Reference("專利法施行細則 §18"))
}

// CheckTWMultiDepAlternative mirrors check_multi_dep_alternative.
func CheckTWMultiDepAlternative(doc *parser.TwPatentDocument) []contract.CheckItem {
	multiDeps := []patent.Claim{}
	for _, c := range doc.Claims {
		if c.MultipleDependent {
			multiDeps = append(multiDeps, c)
		}
	}
	if len(multiDeps) == 0 {
		return checked(NewCheck("pass", "All multi-dependent claims use alternative form.",
			"check.tw.claims.multiDepAlternative.pass").Reference("專利法施行細則 §18"))
	}
	bad := []int{}
	for _, claim := range multiDeps {
		if !strings.Contains(claim.Text, "或") && !strings.Contains(claim.Text, "任一項") {
			bad = append(bad, claim.ID)
		}
	}
	if len(bad) > 0 {
		claimsStr := claimIDsCSV(bad)
		findings := []contract.Value{}
		for i, cid := range bad {
			if i >= 5 {
				break
			}
			findings = append(findings, Obj(I("claim_id", cid), S("preamble", twClaimPreamble(doc.Claims, cid))))
		}
		return checked(NewCheck("amend",
			"Multi-dependent claim(s) not in alternative form: "+claimsStr+".",
			"check.tw.claims.multiDepAlternative.amend").
			Details(claimsStr).
			DetailsKey("details.tw.multiDepAlternative").
			Params(Obj(V("claims", Ints(bad)))).
			Reference("專利法施行細則 §18").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_multi_dep", len(multiDeps)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", bad[0]),
				V("findings", findings),
			)))
	}
	return checked(NewCheck("pass", "All multi-dependent claims use alternative form.",
		"check.tw.claims.multiDepAlternative.pass").Reference("專利法施行細則 §18"))
}

// CheckTWTitleSubjectMatch mirrors check_title_subject_match.
func CheckTWTitleSubjectMatch(doc *parser.TwPatentDocument) []contract.CheckItem {
	passItem := func() contract.CheckItem {
		return NewCheck("pass", "Title consistent with independent claim subjects.",
			"check.tw.claims.titleSubjectMatch.pass").Reference("專利審查基準").Item()
	}
	if doc.Title == "" || len(doc.Claims) == 0 {
		return []contract.CheckItem{passItem()}
	}
	independents := []patent.Claim{}
	for _, c := range doc.Claims {
		if c.Independent {
			independents = append(independents, c)
		}
	}
	if len(independents) == 0 {
		return []contract.CheckItem{passItem()}
	}
	titleNorm := twNormalizeSubject(doc.Title)
	subjects := []string{}
	for _, claim := range independents {
		subj, _ := twExtractSubjectWithPath(claim.Text)
		subj = twNormalizeSubject(subj)
		if subj != "" {
			subjects = append(subjects, subj)
		}
	}
	if len(subjects) == 0 {
		return []contract.CheckItem{passItem()}
	}
	for _, subj := range subjects {
		if strings.Contains(titleNorm, subj) || strings.Contains(subj, titleNorm) {
			return []contract.CheckItem{passItem()}
		}
	}
	subjectsStr := strings.Join(subjects, "、")
	items := make([]contract.Value, 0, len(subjects))
	for _, s := range subjects {
		items = append(items, Obj(S("kind", "subject"), S("token", s)))
	}
	sample := subjects
	if len(sample) > 5 {
		sample = sample[:5]
	}
	sampleVals := make([]contract.Value, len(sample))
	for i, s := range sample {
		sampleVals[i] = firstRunes(s, 32)
	}
	return checked(NewCheck("verify",
		"Title '"+doc.Title+"' may not match independent claim subjects: "+subjectsStr+".",
		"check.tw.claims.titleSubjectMatch.verify").
		DetailsKey("details.tw.titleSubjectMatch").
		Params(Obj(
			S("title", doc.Title),
			S("subjects", subjectsStr),
			V("flagged_phrases", Obj(V("items", items))),
		)).
		Reference("專利審查基準").
		Diag(dx(
			I("title_charlen", len([]rune(titleNorm))),
			I("subject_count", len(subjects)),
			I("total_independent", len(independents)),
			S("title_first_30", firstRunes(doc.Title, 30)),
			V("subjects_sample", sampleVals),
		)))
}

// CheckTWClaimsSymbolTableConsistency mirrors check_claims_symbol_table_consistency.
func CheckTWClaimsSymbolTableConsistency(doc *parser.TwPatentDocument) []contract.CheckItem {
	if len(doc.SymbolTable) == 0 {
		return checked(NewCheck("pass", "No 符號說明 entries to check against claims.",
			"check.tw.claims.symbolTableConsistency.pass").Reference("專利法施行細則 §19"))
	}
	numeralToClaims := map[string][]int{}
	order := []string{}
	for _, claim := range doc.Claims {
		for _, m := range twClaimNumeralRe.FindAll(claim.Text) {
			numeral := m.Group(1)
			if _, ok := numeralToClaims[numeral]; !ok {
				order = append(order, numeral)
			}
			found := false
			for _, id := range numeralToClaims[numeral] {
				if id == claim.ID {
					found = true
					break
				}
			}
			if !found {
				numeralToClaims[numeral] = append(numeralToClaims[numeral], claim.ID)
			}
		}
	}
	if len(numeralToClaims) == 0 {
		return checked(NewCheck("pass", "Claims contain no reference numerals; consistency check not applicable.",
			"check.tw.claims.symbolTableConsistency.noClaimNumerals").Reference("專利法施行細則 §19"))
	}
	symbolNumerals := map[string]bool{}
	for _, entry := range doc.SymbolTable {
		for _, m := range rx.MustCompile(`\d+`).FindAll(entry.Numeral) {
			symbolNumerals[m.Text()] = true
		}
	}
	missing := []string{}
	for numeral := range numeralToClaims {
		if !symbolNumerals[numeral] {
			missing = append(missing, numeral)
		}
	}
	if len(missing) > 0 {
		sort.Slice(missing, func(i, j int) bool {
			a, _ := strconv.Atoi(missing[i])
			b, _ := strconv.Atoi(missing[j])
			return a < b
		})
		locations := []contract.Value{}
		for _, n := range missing {
			claims := append([]int{}, numeralToClaims[n]...)
			sort.Ints(claims)
			locations = append(locations, Obj(S("numeral", n), V("claims", Ints(claims))))
		}
		sample := missing
		if len(sample) > 10 {
			sample = sample[:10]
		}
		return checked(NewCheck("verify", "Reference numerals in claims undefined in 符號說明.",
			"check.tw.claims.symbolTableConsistency.verify").
			DetailsKey("details.tw.claims.symbolTableConsistency.missingFromTable").
			Params(Obj(V("numerals_with_locations", locations))).
			Reference("專利法施行細則 §19").
			Diag(dx(
				I("missing_count", len(missing)),
				I("total_claim_numerals", len(numeralToClaims)),
				I("total_symbol_numerals", len(symbolNumerals)),
				V("missing_sample", Strs(sample)),
				S("first_missing", missing[0]),
			)))
	}
	return checked(NewCheck("pass", "All reference numerals in claims are defined in 符號說明.",
		"check.tw.claims.symbolTableConsistency.pass").Reference("專利法施行細則 §19"))
}

// CheckTWConnectionRelationships mirrors check_connection_relationships_tw.
func CheckTWConnectionRelationships(doc *parser.TwPatentDocument) []contract.CheckItem {
	return CheckConnectionRelationships(doc.Claims, twConnectionConfig)
}

// CheckTWMarkushOpenTransition mirrors check_markush_open_transition_tw.
func CheckTWMarkushOpenTransition(doc *parser.TwPatentDocument) []contract.CheckItem {
	type pair struct {
		cid        int
		transition string
	}
	pairs := []pair{}
	for _, claim := range doc.Claims {
		m := twMarkushOpenTW.Search(claim.Text)
		if m != nil && !twMarkushClosedTW.Match(claim.Text) {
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
				S("preamble", twClaimPreamble(doc.Claims, p.cid)),
			))
		}
		return checked(NewCheck("amend",
			"Markush claim(s) use open-ended transition instead of 組成: "+claimsStr+".",
			"check.tw.claims.markushOpenTransition.amend").
			Details(claimsStr).
			DetailsKey("details.tw.markushOpenTransition").
			Params(Obj(V("claims", Ints(ids)), V("transitions", Strs(transitions)))).
			Reference("專利審查基準 第二篇第十章").
			Diag(dx(
				I("flagged_count", len(ids)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", ids[0]),
				V("transitions", Strs(transitions)),
				V("findings", findings),
			)))
	}
	return checked(NewCheck("pass", "Markush groups use the closed transition 組成.",
		"check.tw.claims.markushOpenTransition.pass").Reference("專利審查基準 第二篇第十章"))
}

// CheckTWOmnibusClaims mirrors check_omnibus_claims_tw.
func CheckTWOmnibusClaims(doc *parser.TwPatentDocument) []contract.CheckItem {
	ids := []int{}
	for _, claim := range doc.Claims {
		cjkCount := 0
		for _, r := range claim.Text {
			if r >= 0x4E00 && r <= 0x9FFF {
				cjkCount++
			}
		}
		if cjkCount < 40 && twOmnibusLangTW.Match(claim.Text) {
			ids = append(ids, claim.ID)
		}
	}
	if len(ids) > 0 {
		claimsStr := claimIDsCSV(ids)
		return checked(NewCheck("amend",
			"Omnibus claim(s) reference 說明書/附圖 instead of reciting features: "+claimsStr+".",
			"check.tw.claims.omnibus.amend").
			Details(claimsStr).
			DetailsKey("details.tw.omnibusClaims").
			Params(Obj(V("claims", Ints(ids)))).
			Reference("專利法 §26 第2項; 專利審查基準 第二篇").
			Diag(dx(
				I("flagged_count", len(ids)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", ids[0]),
				V("findings", twClaimFindings(doc.Claims, ids, 5, 80)),
			)))
	}
	return checked(NewCheck("pass", "No omnibus claims found.",
		"check.tw.claims.omnibus.pass").Reference("專利法 §26 第2項"))
}

// CheckTWCRMNonTransitory mirrors check_crm_non_transitory_tw.
func CheckTWCRMNonTransitory(doc *parser.TwPatentDocument) []contract.CheckItem {
	bad := []int{}
	for _, c := range doc.Claims {
		if c.Independent && twCRMMediumRe.Match(c.Text) && !twNonTransitoryTW.Match(c.Text) {
			bad = append(bad, c.ID)
		}
	}
	if len(bad) > 0 {
		claimsStr := claimIDsCSV(bad)
		return checked(NewCheck("amend",
			"Computer-readable medium claim(s) missing 非暫態/非暫時性: "+claimsStr+".",
			"check.tw.claims.crmNonTransitory.amend").
			Details(claimsStr).
			DetailsKey("details.tw.crmNonTransitory").
			Params(Obj(V("claims", Ints(bad)))).
			Reference("專利法 §21").
			Diag(dx(
				I("flagged_count", len(bad)),
				I("total_claims", len(doc.Claims)),
				I("flagged_claim_id", bad[0]),
				V("findings", twClaimFindings(doc.Claims, bad, 5, 80)),
			)))
	}
	return checked(NewCheck("pass", "No CRM claims missing 非暫態.",
		"check.tw.claims.crmNonTransitory.pass").Reference("專利法 §21"))
}
