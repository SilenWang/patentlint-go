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

// US claim-level structural analysis, mirrors patentlint.analysis.claims.

var (
	missingFinalPeriod = rx.MustCompile(`(?s)\.\s*$`)
	lineSplit          = rx.MustCompile(`\r?\n`)
	numberedLineEnd    = rx.MustCompile(`\d+\.$`)
	whereinLineStart   = rx.MustCompile(`(?i)^wherein `)
	differenceBetween  = rx.MustCompile(`(?i)\bdifference between\b`)

	usDepConnective = `(?:of|in|to|according\s+to|as\s+(?:in|claimed\s+in|recited\s+in|set\s+forth\s+in|defined\s+in|described\s+in)|claimed\s+in|recited\s+in|set\s+forth\s+in|defined\s+in|described\s+in|in\s+accordance\s+with|depending\s+(?:on|from))`
	usDepQuantifier = `(?:any\s+(?:one\s+)?of\s+|either\s+of\s+|one\s+of\s+)?`
	usDepInverted   = `\bas\s+claims?\s*\d+\s+(?:recites?|sets?\s+forth|describes?|defines?|claims?|states?)`
	usDepElided     = `\b(?:claimed|recited|set\s+forth|defined|described)\s+in\s+\d+\b`

	usDepFormat = rx.MustCompile(
		`(?:\b`+usDepConnective+`\s+`+usDepQuantifier+`claims?\s*\d+)|(?:`+usDepInverted+`)|(?:`+usDepElided+`)`,
		rx.IgnoreCase)

	meansPlusFunction = rx.MustCompile(`(?<!\bby\s)\b(means|step|mechanism|module)\s+for\s+\w+ing\b`, rx.IgnoreCase)

	transitions = rx.MustCompile(
		`,?\s*(?:(?:comprising\s*(?:the\s+steps?\s+of\s*)?|consisting\s+essentially\s+of|consisting\s+of|including|having)\s*:|wherein\b)`,
		rx.IgnoreCase)

	depPreamble = rx.MustCompile(
		`^(?:\d+\s*[.\-]?\s*)?(The|An?)\s+(.*?)\s+(?:of|according\s+to|as\s+in|as\s+claimed\s+in|as\s+recited\s+in|as\s+set\s+forth\s+in)?\s*claims?\s+(\d+)`,
		rx.IgnoreCase)

	methodNouns = map[string]bool{"method": true, "process": true, "technique": true, "procedure": true, "step": true}
	crmNouns    = map[string]bool{"medium": true, "memory": true, "storage": true}
	crmContext  = map[string]bool{"readable": true, "transitory": true, "non-transitory": true}

	preambleStop = rx.MustCompile(
		`\b(for|of|to|with|having|comprising|including|that|which|based\s+on|adapted\s+to|configured\s+to|capable\s+of|storing)\b`,
		rx.IgnoreCase)

	preambleLeadingArticle = rx.MustCompile(`^(?:a|an|the)\s+`)

	transitionPhrases = rx.MustCompile(
		`\b(?:comprising|comprises|consisting\s+essentially\s+of|consists\s+essentially\s+of|consisting\s+of|consists\s+of|including|includes|containing|contains|having|characterized\s+in\s+that|characterized\s+by)\b`,
		rx.IgnoreCase)

	transitionAtBoundary = rx.MustCompile(
		`\b(?:(?:comprising|comprises)\s*(?:the\s+steps?\s+of\s*)?|(?:consisting|consists)\s+essentially\s+of|(?:consisting|consists)\s+of|including|includes|containing|contains|having|characterized\s+by)\s*:|\bcharacterized\s+in\s+that\b`,
		rx.IgnoreCase)

	jepsonSpecial = rx.MustCompile(
		`\b(?:the\s+improvement\s+(?:comprising|which\s+comprises|wherein)|wherein\s+the\s+improvement(?:\s+comprises)?)\b`,
		rx.IgnoreCase)

	crmMedium = rx.MustCompile(
		`\b(?:computer[- ]?readable|machine[- ]?readable)\s+(?:storage\s+)?medium|\b(?:storage|recording)\s+medium`,
		rx.IgnoreCase)

	nonTransitory = rx.MustCompile(`\bnon[- ]?transitory\b`, rx.IgnoreCase)

	markushOpen = rx.MustCompile(`selected\s+from\s+(?:the|a)\s+group\s+(comprising|including|containing)`, rx.IgnoreCase)

	omnibusLang = rx.MustCompile(
		`\bsubstantially\s+as\s+(?:shown|described|illustrated)\b`+
			`|\bas\s+(?:herein|hereinbefore|hereinabove)\s+described\b`+
			`|\bas\s+(?:shown|described|illustrated|depicted)\s+in\s+(?:the\s+)?(?:figures?|drawings?|FIG)\b`+
			`|\bthe\s+invention\s+as\s+described\b`, rx.IgnoreCase)
)

// FindMissingPeriods lists claims without a final period.
func FindMissingPeriods(claims []patent.Claim) []int {
	out := []int{}
	for _, c := range claims {
		if !missingFinalPeriod.Match(c.Text) {
			out = append(out, c.ID)
		}
	}
	return out
}

// HasExtraPeriods reports extra/misplaced periods in one claim.
func HasExtraPeriods(claimText string) bool {
	lines := lineSplit.Split(claimText)
	for i, rawLine := range lines {
		line := pystr.Strip(rawLine)
		if line == "" {
			continue
		}
		isLast := i == len(lines)-1
		if strings.Contains(line, "..") {
			return true
		}
		if strings.HasSuffix(line, ".") && !isLast {
			if !numberedLineEnd.Match(line) && !whereinLineStart.Match(line) && !differenceBetween.Match(line) {
				return true
			}
		}
	}
	return false
}

// FindExtraPeriods lists claims with extra/misplaced periods.
func FindExtraPeriods(claims []patent.Claim) []int {
	out := []int{}
	for _, c := range claims {
		if HasExtraPeriods(c.Text) {
			out = append(out, c.ID)
		}
	}
	return out
}

// FindMultipleDependents lists multiple-dependent claims.
func FindMultipleDependents(claims []patent.Claim) []int {
	out := []int{}
	for _, c := range claims {
		if c.MultipleDependent {
			out = append(out, c.ID)
		}
	}
	return out
}

// FindChainedMultiDependents lists multi-dependent claims that depend on
// another multi-dependent claim (§ 112(e)).
func FindChainedMultiDependents(claims []patent.Claim) []int {
	multi := map[int]bool{}
	for _, c := range claims {
		if c.MultipleDependent {
			multi[c.ID] = true
		}
	}
	if len(multi) == 0 {
		return []int{}
	}
	out := []int{}
	for _, c := range claims {
		if !c.MultipleDependent {
			continue
		}
		for _, dep := range c.Dependencies {
			if multi[dep] {
				out = append(out, c.ID)
				break
			}
		}
	}
	return out
}

// FindSelfDependentClaims lists claims that depend on themselves.
func FindSelfDependentClaims(claims []patent.Claim) []int {
	out := []int{}
	for _, c := range claims {
		if containsInt(c.Dependencies, c.ID) {
			out = append(out, c.ID)
		}
	}
	return out
}

// FindMalformedDependencyClaims lists dependent claims whose cross-reference
// uses no recognized MPEP § 608.01(n) form.
func FindMalformedDependencyClaims(claims []patent.Claim) []int {
	out := []int{}
	for _, c := range claims {
		if !c.Independent && len(c.Dependencies) > 0 && !usDepFormat.Match(c.Text) {
			out = append(out, c.ID)
		}
	}
	return out
}

// CountIndependent counts independent claims.
func CountIndependent(claims []patent.Claim) int {
	n := 0
	for _, c := range claims {
		if c.Independent {
			n++
		}
	}
	return n
}

// CountDependent counts dependent claims.
func CountDependent(claims []patent.Claim) int {
	n := 0
	for _, c := range claims {
		if !c.Independent {
			n++
		}
	}
	return n
}

// AreClaimsSequential reports whether claim numbers run +1 each step.
func AreClaimsSequential(nums []int) bool { return AreParagraphsSequential(nums) }

// LastSequentialClaimIndex returns the 1-based gap position, or len.
func LastSequentialClaimIndex(nums []int) int { return LastSequentialIndex(nums) }

func findClaimByID(claims []patent.Claim, id int) *patent.Claim {
	for i := range claims {
		if claims[i].ID == id {
			return &claims[i]
		}
	}
	return nil
}

// GetDependencyChainSafe is GetDependencyChain with the cycle error returned
// instead of panicking, for report builders that must not crash the process.
func GetDependencyChainSafe(claim patent.Claim, all []patent.Claim) (chain string, err error) {
	defer func() {
		if r := recover(); r != nil {
			if ce, ok := r.(*CycleError); ok {
				err = ce
				return
			}
			panic(r)
		}
	}()
	return GetDependencyChain(claim, all), nil
}

// GetDependencyChain renders the primary (first-parent) dependency chain.
func GetDependencyChain(claim patent.Claim, all []patent.Claim) string {
	return getDependencyChain(claim, all, 0)
}

func getDependencyChain(claim patent.Claim, all []patent.Claim, depth int) string {
	if claim.Independent {
		return strconv.Itoa(claim.ID)
	}
	if len(claim.Dependencies) > 0 {
		parentID := claim.Dependencies[0]
		if parentID == claim.ID {
			return "SELF"
		}
		parent := findClaimByID(all, parentID)
		if parent == nil {
			return strconv.Itoa(claim.ID) + " → <Undefined> " + strconv.Itoa(parentID)
		}
		if containsInt(parent.Dependencies, parentID) {
			return strconv.Itoa(claim.ID) + " → " + strconv.Itoa(parentID)
		}
		// Guard against pathological dependency graphs: the oracle recurses
		// until CPython's stack limit raises RecursionError, which the frozen
		// contract records as an error outcome (us_cycle.docx). Mirror that
		// with an explicit depth budget instead of a Go stack overflow.
		if depth > cycleDepthLimit {
			panic(&CycleError{ClaimID: claim.ID})
		}
		return strconv.Itoa(claim.ID) + " → " + getDependencyChain(*parent, all, depth+1)
	}
	return strconv.Itoa(claim.ID)
}

// cycleDepthLimit is the recursion budget for dependency chains. The oracle
// raises RecursionError on a dependency loop; the Go core turns the same input
// into CycleError, which the CLI/API surface as the frozen contract error.
const cycleDepthLimit = 900

// CycleError reports a claim dependency loop. It mirrors the oracle's
// RecursionError outcome: a contract error, not a report.
type CycleError struct{ ClaimID int }

func (e *CycleError) Error() string {
	return "claim dependency loop detected at claim " + strconv.Itoa(e.ClaimID)
}

// CheckExcessClaimsCount flags claims above the 37 CFR 1.16(h)/(i) fee-free
// thresholds.
func CheckExcessClaimsCount(claims []patent.Claim) []contract.CheckItem {
	total := len(claims)
	indep := CountIndependent(claims)
	overTotal := total > 20
	overIndep := indep > 3
	if !overTotal && !overIndep {
		return checked(NewCheck("pass",
			"No excess-claims fee triggers detected ("+itoa(total)+" total, "+itoa(indep)+
				" independent - within 37 CFR 1.16(h)/(i) fee-free thresholds).",
			"check.claims.excessClaims.pass").
			Reference("37 CFR 1.16(h)(i); 35 U.S.C. § 41(a)(2)").
			Diag(dx(I("total_count", total), I("independent_count", indep))))
	}
	issues := []string{}
	if overTotal {
		issues = append(issues, "total claims "+itoa(total)+" exceeds 20")
	}
	if overIndep {
		issues = append(issues, "independent claims "+itoa(indep)+" exceeds 3")
	}
	return checked(NewCheck("verify",
		"Excess-claims fees may apply ("+strings.Join(issues, "; ")+"). "+
			"37 CFR 1.16(h) charges per-claim fee for each independent claim above 3; "+
			"37 CFR 1.16(i) charges per-claim fee for each claim above 20. Verify your filing fee.",
		"check.claims.excessClaims.verify").
		Reference("37 CFR 1.16(h)(i); 35 U.S.C. § 41(a)(2)").
		Diag(dx(
			I("total_count", total),
			I("independent_count", indep),
			B("over_total", overTotal),
			B("over_indep", overIndep),
		)))
}

// DetectMeansPlusFunction lists claims invoking § 112(f) means-plus-function.
func DetectMeansPlusFunction(claims []patent.Claim) []int {
	out := []int{}
	for _, c := range claims {
		if meansPlusFunction.Match(c.Text) {
			out = append(out, c.ID)
		}
	}
	return out
}

func extractHeadNoun(preambleText string) string {
	text := pystr.Strip(preambleLeadingArticle.ReplaceAll(pystr.Strip(preambleText), ""))
	if text == "" {
		return ""
	}
	if idx := pystr.Find(text, ","); idx > 0 {
		text = pystr.Strip(text[:idx])
	}
	if m := preambleStop.Search(text); m != nil {
		text = pystr.Strip(text[:m.Start()])
	}
	words := pystr.Fields(pystr.Lower(text))
	if len(words) == 0 {
		return ""
	}
	return strings.Join(words, " ")
}

func classifyEntity(headNoun, fullPreamble string) string {
	words := pystr.Fields(pystr.Lower(headNoun))
	for _, w := range words {
		if methodNouns[w] {
			return "method"
		}
	}
	for _, w := range words {
		if crmNouns[w] {
			preambleLower := pystr.Lower(fullPreamble)
			for ctx := range crmContext {
				if strings.Contains(preambleLower, ctx) {
					return "crm"
				}
			}
		}
	}
	return "product"
}

type headInfo struct {
	noun   string
	entity string
}

func preambleHeadInfo(claim patent.Claim) *headInfo {
	if claim.Independent {
		tm := transitions.Search(claim.Text)
		if tm == nil {
			return nil
		}
		preambleText := pystr.Strip(rx.Slice(claim.Text, 0, tm.Start()))
		head := extractHeadNoun(preambleText)
		if head == "" {
			return nil
		}
		return &headInfo{noun: head, entity: classifyEntity(head, preambleText)}
	}
	dm := depPreamble.Search(claim.Text)
	if dm == nil || dm.Start() != 0 {
		return nil
	}
	depRaw := pystr.Strip(dm.Group(2))
	head := extractHeadNoun(depRaw)
	if head == "" {
		return nil
	}
	return &headInfo{noun: head, entity: classifyEntity(head, depRaw)}
}

func headsMatch(depHead, parentHead string) bool {
	if depHead == "" || parentHead == "" {
		return false
	}
	a := pystr.Strip(pystr.Lower(depHead))
	b := pystr.Strip(pystr.Lower(parentHead))
	if a == b {
		return true
	}
	return strings.Contains(a, b) || strings.Contains(b, a)
}

func allImmediateParents(claim patent.Claim, all []patent.Claim) []patent.Claim {
	if claim.Independent {
		return nil
	}
	out := []patent.Claim{}
	for _, id := range claim.Dependencies {
		if p := findClaimByID(all, id); p != nil {
			out = append(out, *p)
		}
	}
	return out
}

// CheckPreambleConsistency compares dependent-claim head nouns against their
// immediate parents (ADR-092).
func CheckPreambleConsistency(claims []patent.Claim) []contract.CheckItem {
	results := []contract.CheckItem{}
	hasIssue := false
	unclearIDs := []int{}
	var unclearFP *contract.OrderedMap

	for _, claim := range claims {
		if claim.Independent {
			continue
		}
		dm := depPreamble.Search(claim.Text)
		if dm == nil || dm.Start() != 0 {
			unclearIDs = append(unclearIDs, claim.ID)
			if unclearFP == nil {
				unclearFP = dx(B("dep_preamble_matched", false), I("claim_charlen", len([]rune(claim.Text))))
			}
			continue
		}
		article := dm.Group(1)
		parentClaimNum, _ := strconv.Atoi(dm.Group(3))

		depInfo := preambleHeadInfo(claim)
		if depInfo == nil {
			unclearIDs = append(unclearIDs, claim.ID)
			if unclearFP == nil {
				unclearFP = dx(B("dep_preamble_matched", true), B("head_noun_extracted", false))
			}
			continue
		}
		parents := allImmediateParents(claim, claims)
		parentInfos := []headInfo{}
		for _, p := range parents {
			if info := preambleHeadInfo(p); info != nil {
				parentInfos = append(parentInfos, *info)
			}
		}
		if len(parentInfos) == 0 {
			continue
		}

		if pystr.Lower(article) == "a" || pystr.Lower(article) == "an" {
			matchesParent := false
			for _, pi := range parentInfos {
				if headsMatch(depInfo.noun, pi.noun) {
					matchesParent = true
					break
				}
			}
			if matchesParent {
				results = append(results, NewCheck("amend",
					"Claim "+itoa(claim.ID)+": indefinite article '"+article+"' in dependent claim preamble (should be 'The').",
					"checks.preamble_indefinite_article").
					Details("Claim "+itoa(claim.ID)+" depends on claim "+itoa(parentClaimNum)).
					DetailsKey("details.preambleIndefiniteArticle").
					Params(Obj(
						S("claim", itoa(claim.ID)),
						S("parent", itoa(parentClaimNum)),
						S("article", article),
						S("noun", depInfo.noun),
					)).
					Diag(Obj(
						S("article", pystr.Lower(article)),
						I("dep_head_charlen", len([]rune(depInfo.noun))),
					)).Item())
				hasIssue = true
			}
			continue
		}

		matched := false
		for _, pi := range parentInfos {
			if headsMatch(depInfo.noun, pi.noun) && depInfo.entity == pi.entity {
				matched = true
				break
			}
		}
		if matched {
			continue
		}

		pNoun := parentInfos[0].noun
		pEntity := parentInfos[0].entity
		if depInfo.entity != pEntity {
			results = append(results, NewCheck("amend",
				"Claim "+itoa(claim.ID)+": cross-category mismatch ("+depInfo.entity+" depends on "+
					pEntity+" claim "+itoa(parentClaimNum)+").",
				"checks.preamble_cross_category_mismatch").
				Details("Dependent '"+depInfo.noun+"' vs parent '"+pNoun+"'").
				DetailsKey("details.nounMismatch").
				Params(Obj(S("dependent", depInfo.noun), S("independent", pNoun))).
				Diag(Obj(
					S("dep_entity", depInfo.entity),
					S("parent_entity", pEntity),
					I("dep_head_charlen", len([]rune(depInfo.noun))),
					I("parent_head_charlen", len([]rune(pNoun))),
				)).Item())
			hasIssue = true
		} else if depInfo.noun != pNoun {
			results = append(results, NewCheck("verify",
				"Claim "+itoa(claim.ID)+": preamble noun '"+depInfo.noun+"' differs from parent claim '"+pNoun+"'.",
				"checks.preamble_noun_mismatch").
				Details("Claim "+itoa(claim.ID)+" depends on claim "+itoa(parentClaimNum)).
				DetailsKey("details.preambleNounMismatch").
				Params(Obj(
					S("claim", itoa(claim.ID)),
					S("parent", itoa(parentClaimNum)),
					S("dependent", depInfo.noun),
					S("independent", pNoun),
				)).
				Diag(Obj(
					I("dep_head_charlen", len([]rune(depInfo.noun))),
					I("parent_head_charlen", len([]rune(pNoun))),
				)).Item())
			hasIssue = true
		}
	}

	if len(unclearIDs) > 0 {
		parts := make([]string, len(unclearIDs))
		for i, id := range unclearIDs {
			parts[i] = itoa(id)
		}
		results = append(results, NewCheck("verify",
			itoa(len(unclearIDs))+" dependent claim(s) with an unrecognized preamble - couldn't verify preamble consistency (claims: "+
				strings.Join(parts, ", ")+").",
			"checks.preamble_parse_unclear").
			Details(itoa(len(unclearIDs))+" claims").
			DetailsKey("details.preambleParseUnclear").
			Params(Obj(I("count", len(unclearIDs)), V("claims", Ints(unclearIDs)))).
			Diag(unclearFP).Item())
		hasIssue = true
	}

	if !hasIssue {
		results = append(results, NewCheck("pass",
			"Claim preambles are consistent.",
			"checks.preamble_cross_category_pass").Item())
	}
	return results
}

// CheckClaimTransitions verifies every independent claim has a recognized
// transitional phrase.
func CheckClaimTransitions(claims []patent.Claim) []contract.CheckItem {
	results := []contract.CheckItem{}
	for _, claim := range claims {
		if !claim.Independent {
			continue
		}
		hasTransition := transitionAtBoundary.Match(claim.Text)
		if !hasTransition {
			if !strings.Contains(claim.Text, ":") {
				hasTransition = transitionPhrases.Match(claim.Text)
			} else {
				preColon := strings.SplitN(claim.Text, ":", 2)[0]
				hasTransition = transitionPhrases.Match(preColon)
			}
		}
		if !hasTransition {
			results = append(results, NewCheck("amend",
				"Claim "+itoa(claim.ID)+" is missing a transitional phrase (e.g., 'comprising', 'consisting of')",
				"check.claims.missingTransition").
				Details("Claim "+itoa(claim.ID)+" does not contain a recognized transitional phrase. Every claim must include a transitional phrase such as 'comprising', 'consisting of', 'consisting essentially of', 'including', 'containing', 'characterized by', or 'characterized in that' between the preamble and the claim body.").
				DetailsKey("check.claims.missingTransitionDetails").
				Params(Obj(S("claimNumber", itoa(claim.ID)))).
				Diag(dx(
					I("flagged_claim_id", claim.ID),
					B("has_colon", strings.Contains(claim.Text, ":")),
					I("total_claims", len(claims)),
					S("preamble", runePrefix(claim.Text, 120)),
					I("claim_text_charlen", len([]rune(claim.Text))),
				)).Item())
		}
	}
	if len(results) == 0 {
		results = append(results, NewCheck("pass",
			"All claims contain transitional phrases.",
			"check.claims.transitionsPresent").Item())
	}
	return results
}

// specialFormatDiagnostics mirrors diagnostic_extractors.extract_special_format.
func specialFormatDiagnostics(claim patent.Claim, kind string) *contract.OrderedMap {
	return Obj(
		I64("flagged_claim_id", int64(claim.ID)),
		S("kind", kind),
		V("preamble", claimPreamble(claim.Text)),
		I("claim_text_charlen", len([]rune(claim.Text))),
	)
}

// claimPreamble mirrors diagnostic_extractors._claim_preamble (60 chars,
// None for empty text).
func claimPreamble(text string) contract.Value {
	if text == "" {
		return nil
	}
	return runePrefix(text, 60)
}

// CheckSpecialClaimFormats detects Jepson, CRM, Markush and omnibus formats.
func CheckSpecialClaimFormats(claims []patent.Claim) []contract.CheckItem {
	results := []contract.CheckItem{}
	for _, claim := range claims {
		if claim.Independent && jepsonSpecial.Match(claim.Text) {
			diag := specialFormatDiagnostics(claim, "jepson")
			diag.Set("total_claims", int64(len(claims)))
			diag.Set("reason_code", "jepson_format")
			results = append(results, NewCheck("verify",
				"Claim "+itoa(claim.ID)+" uses Jepson format - preamble elements are treated as admitted prior art (MPEP § 2129)",
				"claims.jepsonPriorArt").
				Details("Claim "+itoa(claim.ID)+" is drafted in Jepson format. Under MPEP § 2129, the elements recited in the preamble of a Jepson claim are treated as an implied admission that they are prior art. Verify that this admission is intentional.").
				DetailsKey("claims.jepsonPriorArtDetails").
				Params(Obj(S("claimNumber", itoa(claim.ID)))).
				Diag(diag).Item())
		}

		if claim.Independent && crmMedium.Match(claim.Text) && !nonTransitory.Match(claim.Text) {
			diag := specialFormatDiagnostics(claim, "crm_non_transitory")
			diag.Set("total_claims", int64(len(claims)))
			diag.Set("reason_code", "missing_non_transitory_qualifier")
			results = append(results, NewCheck("amend",
				"Claim "+itoa(claim.ID)+": computer-readable medium claim is missing 'non-transitory' qualifier",
				"claims.crmNonTransitory").
				Details("Claim "+itoa(claim.ID)+" recites a computer-readable medium without the 'non-transitory' qualifier. Without this qualifier, the claim covers transitory signals (e.g., carrier waves), which are not patent-eligible subject matter under 35 U.S.C. § 101. Add 'non-transitory' before the medium term.").
				DetailsKey("claims.crmNonTransitoryDetails").
				Params(Obj(S("claimNumber", itoa(claim.ID)))).
				Diag(diag).Item())
		}

		if m := markushOpen.Search(claim.Text); m != nil {
			transition := m.Group(1)
			results = append(results, NewCheck("amend",
				"Claim "+itoa(claim.ID)+": Markush group uses open-ended '"+transition+"' instead of 'consisting of'",
				"claims.markushOpenTransition").
				Details("Claim "+itoa(claim.ID)+" contains a Markush group using '"+transition+"' instead of the required 'consisting of'. Markush groups must use closed transitional language per MPEP § 2117. Using open-ended language may result in an improper Markush grouping rejection.").
				DetailsKey("claims.markushOpenTransitionDetails").
				Params(Obj(S("claimNumber", itoa(claim.ID)), S("transition", transition))).
				Diag(dx(
					I("flagged_claim_id", claim.ID),
					S("transition", pystr.Lower(transition)),
					I("total_claims", len(claims)),
					S("matched_phrase", runePrefix(m.Text(), 120)),
					S("preamble", runePrefix(claim.Text, 120)),
				)).Item())
		}

		wordCount := len(pystr.Fields(claim.Text))
		if om := omnibusLang.Search(claim.Text); wordCount < 50 && om != nil {
			results = append(results, NewCheck("amend",
				"Claim "+itoa(claim.ID)+" appears to be an omnibus claim",
				"claims.omnibusClaim").
				Details("Claim "+itoa(claim.ID)+" references the description or drawings without reciting specific technical features. Omnibus claims are categorically rejected under 35 U.S.C. § 112(b) in U.S. utility patents (MPEP § 2173.05(r)). Rewrite the claim to recite specific structural or method limitations.").
				DetailsKey("claims.omnibusClaimDetails").
				Params(Obj(S("claimNumber", itoa(claim.ID)))).
				Diag(dx(
					I("flagged_claim_id", claim.ID),
					I("word_count", wordCount),
					I("total_claims", len(claims)),
					S("matched_phrase", runePrefix(om.Text(), 120)),
					S("preamble", runePrefix(claim.Text, 120)),
				)).Item())
		}
	}
	if len(results) == 0 {
		results = append(results, NewCheck("pass",
			"No special claim format issues detected.",
			"claims.specialFormatsPass").Item())
	}
	return results
}

// CheckClaimPunctuation checks claim punctuation per MPEP § 608.01(m).
func CheckClaimPunctuation(claims []patent.Claim) []contract.CheckItem {
	results := []contract.CheckItem{}
	textByID := map[int]string{}
	for _, c := range claims {
		textByID[c.ID] = pystr.Strip(c.Text)
	}

	for _, claimID := range FindMissingPeriods(claims) {
		text := textByID[claimID]
		var lastCP contract.Value
		var lastCharClass string
		r := []rune(text)
		if len(r) > 0 {
			lastCP = int64(r[len(r)-1])
			last := r[len(r)-1]
			switch {
			case last >= '0' && last <= '9':
				lastCharClass = "digit"
			case isLetterRune(last):
				lastCharClass = "letter"
			default:
				lastCharClass = "punct"
			}
		} else {
			lastCharClass = "empty"
		}
		results = append(results, NewCheck("amend",
			"Claim "+itoa(claimID)+" does not end with a period.",
			"claims.missingPeriod").
			Details("Claim "+itoa(claimID)+" is missing its final period. Every claim must end with a single period per MPEP § 608.01(m).").
			DetailsKey("claims.missingPeriodDetails").
			Params(Obj(S("claimNumber", itoa(claimID)))).
			Diag(dx(
				I("flagged_claim_id", claimID),
				V("last_codepoint", lastCP),
				S("last_char_class", lastCharClass),
				I("claim_text_charlen", len(r)),
				I("total_claims", len(claims)),
				S("last_30_chars", runeSuffix(text, 30)),
			)).Item())
	}

	for _, claimID := range FindExtraPeriods(claims) {
		text := textByID[claimID]
		results = append(results, NewCheck("amend",
			"Claim "+itoa(claimID)+" contains extra or misplaced periods.",
			"claims.extraPeriod").
			Details("Claim "+itoa(claimID)+" has periods in unexpected positions. A claim should contain only one period at the very end per MPEP § 608.01(m).").
			DetailsKey("claims.extraPeriodDetails").
			Params(Obj(S("claimNumber", itoa(claimID)))).
			Diag(dx(
				I("flagged_claim_id", claimID),
				I("period_count", strings.Count(text, ".")),
				I("claim_text_charlen", len([]rune(text))),
				I("total_claims", len(claims)),
				S("preamble", runePrefix(text, 80)),
			)).Item())
	}

	for _, claimID := range parser.DetectIncorrectWhereinCommas(claims) {
		text := textByID[claimID]
		results = append(results, NewCheck("verify",
			"Claim "+itoa(claimID)+": review comma usage after 'wherein'.",
			"claims.whereinComma").
			Details("Claim "+itoa(claimID)+" may have incorrect comma placement around a 'wherein' clause. Review punctuation per MPEP § 608.01(m).").
			DetailsKey("claims.whereinCommaDetails").
			Params(Obj(S("claimNumber", itoa(claimID)))).
			Diag(dx(
				I("flagged_claim_id", claimID),
				I("total_claims", len(claims)),
				S("reason_code", "wherein_comma_irregular"),
				S("preamble", runePrefix(text, 120)),
				I("wherein_count", strings.Count(pystr.Lower(text), "wherein")),
			)).Item())
	}

	if len(results) == 0 {
		results = append(results, NewCheck("pass",
			"Claim punctuation is correct.",
			"claims.punctuationPass").Item())
	}
	return results
}

func isLetterRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r > 127
}

// sortedUniqueInts returns the sorted unique claim ids of findings.
func sortedUniqueInts(xs []int) []int {
	set := map[int]bool{}
	for _, x := range xs {
		set[x] = true
	}
	out := make([]int, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}
