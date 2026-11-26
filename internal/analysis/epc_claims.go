package analysis

import (
	"sort"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/parser"
	"github.com/SilenWang/patentlint-go/internal/patent"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// EPC claim checks (G4 structure, G5 cross-jurisdiction, G6 § 112-equivalent),
// mirrors patentlint.analysis.epc_claims.

var (
	epcTransition = rx.MustCompile(
		`\b(?:compris(?:e|es|ing|ed)`+
			`|consist(?:s|ing|ed)\s+(?:essentially\s+)?of`+
			`|character(?:i[sz]ed)\s+(?:in\s+that|by)`+
			`|including|containing)\b`,
		rx.IgnoreCase)

	epcSentenceAbbrev = rx.MustCompile(`\b(e\.g\.|i\.e\.|etc\.|cf\.|et\s+al\.)`, rx.IgnoreCase)
	epcSentenceSplit  = rx.MustCompile(`\.\s+[A-Z]`)

	bareNumeralInClaim = rx.MustCompile(`(?<![\(\d\.\-])\b(\d{1,4}[a-zA-Z]?)\b(?![\)\d])`)

	claimSubjectRe = rx.MustCompile(
		`^\s*(?:A|An|The)\s+(.+?)(?=,|\s+comprising|\s+according to|\s+characteri[sz]ed|\s+wherein|$)`,
		rx.IgnoreCase|rx.DotAll)

	epcClaimSpecRef = rx.MustCompile(
		`\b(`+
			`see\s+paragraph\s+\[?\d+\]?`+
			`|as\s+(?:described|shown|illustrated|set\s+forth)\s+in\s+(?:paragraph|Figure|FIG\.?|Fig\.?)\s+\[?\d+\]?`+
			`|with\s+reference\s+to\s+(?:paragraph|Figure|FIG\.?|Fig\.?)\s+\[?\d+\]?`+
			`|in\s+paragraph\s+\[?\d+\]?`+
			`)\b`,
		rx.IgnoreCase)

	epcMarkushGood = rx.MustCompile(`selected\s+from\s+(?:the\s+)?group\s+consisting\s+of\b`, rx.IgnoreCase)
	epcMarkushBad  = rx.MustCompile(
		`selected\s+from\s+(?!(?:the\s+)?group\s+consisting\s+of)(?:[\w\s,]+?)\s+(?:or|and)\b`,
		rx.IgnoreCase)

	epcTwoPart = rx.MustCompile(`\bcharacter(?:i[sz]ed)\s+(?:in\s+that|by)\b`, rx.IgnoreCase)

	epcRestrictiveAbs = rx.MustCompile(
		`\b(always|never|must|solely|every|required|essential|critical|key|vital)\b`,
		rx.IgnoreCase)

	epcDepPreambleStrip = rx.MustCompile(
		`\b(?:according\s+to\s+any\s+preceding\s+claim`+
			`|according\s+to\s+any(?:\s+one)?\s+of\s+claims?\s+\d+(?:\s*(?:to|and|or|-)\s*\d+)?`+
			`|any\s+preceding\s+claim`+
			`|any(?:\s+one)?\s+of\s+claims?\s+\d+(?:\s*(?:to|and|or|-)\s*\d+)?)\b`,
		rx.IgnoreCase)

	epcParenContent = rx.MustCompile(`\([^()]*\)`)
)

// CheckClaimsSequentialEPC verifies Rule 43(5) numbering.
func CheckClaimsSequentialEPC(claims []patent.Claim) []contract.CheckItem {
	if len(claims) == 0 {
		return checked(NewCheck("pass", "No claims to check.", "check.epc.claims.sequential.pass").
			Reference("Rule 43(5) EPC"))
	}
	ids := make([]int, len(claims))
	for i, c := range claims {
		ids[i] = c.ID
	}
	gaps := []int{}
	for i := 1; i < len(ids); i++ {
		if ids[i]-ids[i-1] != 1 {
			for missing := ids[i-1] + 1; missing < ids[i]; missing++ {
				gaps = append(gaps, missing)
			}
		}
	}
	if ids[0] != 1 {
		prefix := []int{}
		for i := 1; i < ids[0]; i++ {
			prefix = append(prefix, i)
		}
		gaps = append(prefix, gaps...)
	}
	if len(gaps) > 0 {
		join := joinInts(gaps)
		return checked(NewCheck("amend",
			"Claims are not sequentially numbered. Missing claim(s): "+join+".",
			"check.epc.claims.sequential.amend").
			Params(Obj(S("claims", join))).
			Details(join).
			Reference("Rule 43(5) EPC").
			Diag(dx(
				I("missing_count", len(gaps)),
				V("missing_numbers", Ints(gaps)),
				V("first_missing", int64(gaps[0])),
				I("total_claims", len(claims)),
			)))
	}
	return checked(NewCheck("pass",
		"Claims numbered consecutively per Rule 43(5) EPC.",
		"check.epc.claims.sequential.pass").
		Reference("Rule 43(5) EPC"))
}

// CheckDependencyFormatEPC verifies Rule 43(4) explicit parent references.
func CheckDependencyFormatEPC(claims []patent.Claim) []contract.CheckItem {
	bad := []int{}
	for _, c := range claims {
		if !c.Independent && len(c.Dependencies) == 0 {
			bad = append(bad, c.ID)
		}
	}
	if len(bad) > 0 {
		join := joinInts(bad)
		return checked(NewCheck("amend",
			"Claim(s) "+join+" look dependent but do not explicitly reference a parent claim - Rule 43(4) EPC requires explicit reference (e.g., 'according to claim N').",
			"check.epc.claims.dependencyFormat.amend").
			Params(Obj(S("claims", join))).
			Details(join).
			Reference("Rule 43(4) EPC").
			Diag(dx(
				I("flagged_count", len(bad)),
				V("flagged_claim_id", int64(bad[0])),
			)))
	}
	return checked(NewCheck("pass",
		"All dependent claims explicitly reference a parent claim.",
		"check.epc.claims.dependencyFormat.pass").
		Reference("Rule 43(4) EPC"))
}

// CheckSelfDependentEPC verifies no claim depends on itself.
func CheckSelfDependentEPC(claims []patent.Claim) []contract.CheckItem {
	bad := []int{}
	for _, c := range claims {
		if containsInt(c.Dependencies, c.ID) {
			bad = append(bad, c.ID)
		}
	}
	if len(bad) > 0 {
		join := joinInts(bad)
		return checked(NewCheck("amend",
			"Self-dependent claim(s): "+join+".",
			"check.epc.claims.selfDependent.amend").
			Params(Obj(S("claims", join))).
			Details(join).
			Reference("Rule 43(4) EPC").
			Diag(dx(
				I("flagged_count", len(bad)),
				V("flagged_claim_id", int64(bad[0])),
			)))
	}
	return checked(NewCheck("pass", "No self-dependent claims.",
		"check.epc.claims.selfDependent.pass").Reference("Rule 43(4) EPC"))
}

// CheckForwardDependencyEPC verifies no claim depends on a later claim.
func CheckForwardDependencyEPC(claims []patent.Claim) []contract.CheckItem {
	bad := []int{}
	for _, c := range claims {
		for _, d := range c.Dependencies {
			if d > c.ID {
				bad = append(bad, c.ID)
				break
			}
		}
	}
	if len(bad) > 0 {
		join := joinInts(bad)
		return checked(NewCheck("amend",
			"Forward-referencing claim(s): "+join+".",
			"check.epc.claims.forwardDependency.amend").
			Params(Obj(S("claims", join))).
			Details(join).
			Reference("Rule 43(4) EPC").
			Diag(dx(
				I("flagged_count", len(bad)),
				V("flagged_claim_id", int64(bad[0])),
			)))
	}
	return checked(NewCheck("pass", "No forward dependencies.",
		"check.epc.claims.forwardDependency.pass").Reference("Rule 43(4) EPC"))
}

// CheckSingleSentencePerClaimEPC verifies one sentence per claim (F-IV § 4.10).
func CheckSingleSentencePerClaimEPC(claims []patent.Claim) []contract.CheckItem {
	bad := []int{}
	for _, c := range claims {
		masked := epcSentenceAbbrev.ReplaceAll(c.Text, "ABBR")
		if len(epcSentenceSplit.FindAll(masked)) >= 1 {
			bad = append(bad, c.ID)
		}
	}
	if len(bad) > 0 {
		join := joinInts(bad)
		return checked(NewCheck("verify",
			"Claim(s) "+join+" appear to contain multiple sentences - Guidelines F-IV § 4.10 prefers one sentence per claim.",
			"check.epc.claims.singleSentence.verify").
			Params(Obj(S("claims", join))).
			Details(join).
			Reference("Rule 43(4) EPC; EPO Guidelines F-IV § 4.10").
			Diag(dx(
				I("flagged_count", len(bad)),
				V("flagged_claim_id", int64(bad[0])),
			)))
	}
	return checked(NewCheck("pass",
		"All claims are single sentences per Guidelines F-IV § 4.10.",
		"check.epc.claims.singleSentence.pass").
		Reference("Rule 43(4) EPC; EPO Guidelines F-IV § 4.10"))
}

// CheckReferenceSignsInParensEPC verifies Rule 43(7) parenthesised reference
// signs.
func CheckReferenceSignsInParensEPC(claims []patent.Claim) []contract.CheckItem {
	type finding struct {
		claimID int
		token   string
	}
	flagged := []finding{}
	for _, c := range claims {
		stripped := epcParenContent.ReplaceAll(c.Text, "")
		runes := []rune(stripped)
		for _, m := range bareNumeralInClaim.FindAll(stripped) {
			token := m.Group(1)
			if len(token) == 4 && isAllDigits(token) {
				if n := atoiStr(token); n >= 1900 && n <= 2099 {
					continue
				}
			}
			before := pystr.Lower(string(runes[maxInt(0, m.Start()-8):m.Start()]))
			if strings.Contains(before, "claim") {
				continue
			}
			flagged = append(flagged, finding{c.ID, token})
		}
	}
	if len(flagged) > 0 {
		seenClaims := map[int]bool{}
		flaggedClaims := []int{}
		for _, f := range flagged {
			if !seenClaims[f.claimID] {
				seenClaims[f.claimID] = true
				flaggedClaims = append(flaggedClaims, f.claimID)
			}
		}
		sort.Ints(flaggedClaims)
		joinClaims := joinInts(flaggedClaims)
		seen := map[string]bool{}
		phrases := make([]contract.Value, 0, len(flagged))
		sample := make([]contract.Value, 0, 5)
		for _, f := range flagged {
			key := itoa(f.claimID) + "\x00" + f.token
			if seen[key] {
				continue
			}
			seen[key] = true
			phrase := Obj(I("location", f.claimID), S("token", f.token), S("kind", "reference"))
			phrases = append(phrases, phrase)
			if len(sample) < 5 {
				sample = append(sample, phrase)
			}
		}
		return checked(NewCheck("verify",
			"Claim(s) "+joinClaims+" contain bare numeral(s) not in parentheses - Rule 43(7) EPC prefers reference signs to be parenthesised.",
			"check.epc.claims.refSignsInParens.verify").
			Params(Obj(
				S("claims", joinClaims),
				V("flagged_phrases", Obj(V("items", phrases))),
			)).
			Reference("Rule 43(7) EPC").
			Diag(dx(
				I("flagged_count", len(flagged)),
				V("flagged_claim_id", int64(flaggedClaims[0])),
				I("flagged_phrase_count", len(phrases)),
				V("flagged_phrases_sample", sample),
			)))
	}
	return checked(NewCheck("pass",
		"Reference signs in claims are properly parenthesised.",
		"check.epc.claims.refSignsInParens.pass").
		Reference("Rule 43(7) EPC"))
}

// claimSubjectEPC extracts the subject noun phrase of a claim preamble.
func claimSubjectEPC(claimText string) string {
	m := claimSubjectRe.Search(claimText)
	if m == nil || m.Start() != 0 {
		return ""
	}
	return pystr.Lower(pystr.Strip(m.Group(1)))
}

// CheckSubjectConsistencyEPC compares dependent-claim subjects with parents
// (Guidelines F-IV § 3.4).
func CheckSubjectConsistencyEPC(claims []patent.Claim) []contract.CheckItem {
	byID := map[int]patent.Claim{}
	for _, c := range claims {
		byID[c.ID] = c
	}
	bad := []int{}
	for _, c := range claims {
		if c.Independent || len(c.Dependencies) == 0 {
			continue
		}
		depSubject := claimSubjectEPC(c.Text)
		if depSubject == "" {
			continue
		}
		anyMatch := false
		for _, parentID := range c.Dependencies {
			parent, ok := byID[parentID]
			if !ok {
				continue
			}
			parentSubject := claimSubjectEPC(parent.Text)
			if parentSubject == "" {
				continue
			}
			depHead := firstField(depSubject)
			parentHead := firstField(parentSubject)
			if depHead != "" && parentHead != "" &&
				(depHead == parentHead || strings.Contains(parentSubject, depHead) || strings.Contains(depSubject, parentHead)) {
				anyMatch = true
				break
			}
		}
		if !anyMatch {
			bad = append(bad, c.ID)
		}
	}
	if len(bad) > 0 {
		join := joinInts(bad)
		return checked(NewCheck("verify",
			"Claim(s) "+join+" may have a subject that does not match the parent claim - verify per Guidelines F-IV § 3.4.",
			"check.epc.claims.subjectConsistency.verify").
			Params(Obj(S("claims", join))).
			Details(join).
			Reference("EPO Guidelines F-IV § 3.4").
			Diag(dx(
				I("flagged_count", len(bad)),
				V("flagged_claim_id", int64(bad[0])),
			)))
	}
	return checked(NewCheck("pass",
		"Dependent-claim subjects match their parents.",
		"check.epc.claims.subjectConsistency.pass").
		Reference("EPO Guidelines F-IV § 3.4"))
}

// CheckTransitionPhraseEPC verifies the F-IV § 4.13 transitional phrase.
func CheckTransitionPhraseEPC(claims []patent.Claim) []contract.CheckItem {
	bad := []int{}
	for _, c := range claims {
		if c.Independent && !epcTransition.Match(c.Text) {
			bad = append(bad, c.ID)
		}
	}
	if len(bad) > 0 {
		join := joinInts(bad)
		return checked(NewCheck("verify",
			"Independent claim(s) "+join+" appear to lack an EPC-recognised transitional phrase (comprising / consisting of / characterised in that). Verify per Guidelines F-IV § 4.13.",
			"check.epc.claims.transitionPhrase.verify").
			Params(Obj(S("claims", join))).
			Details(join).
			Reference("EPO Guidelines F-IV § 4.13").
			Diag(dx(
				I("flagged_count", len(bad)),
				V("flagged_claim_id", int64(bad[0])),
			)))
	}
	return checked(NewCheck("pass",
		"All independent claims use an EPC-recognised transitional phrase.",
		"check.epc.claims.transitionPhrase.pass").
		Reference("EPO Guidelines F-IV § 4.13"))
}

// RunG4ClaimsStructureChecks runs the G4 checks in canonical order.
func RunG4ClaimsStructureChecks(claims []patent.Claim) []contract.CheckItem {
	out := []contract.CheckItem{}
	out = append(out, CheckClaimsSequentialEPC(claims)...)
	out = append(out, CheckDependencyFormatEPC(claims)...)
	out = append(out, CheckSelfDependentEPC(claims)...)
	out = append(out, CheckForwardDependencyEPC(claims)...)
	out = append(out, CheckSingleSentencePerClaimEPC(claims)...)
	out = append(out, CheckReferenceSignsInParensEPC(claims)...)
	out = append(out, CheckSubjectConsistencyEPC(claims)...)
	out = append(out, CheckTransitionPhraseEPC(claims)...)
	return out
}

// --- shared small helpers ---

func joinInts(xs []int) string {
	parts := make([]string, len(xs))
	for i, n := range xs {
		parts[i] = itoa(n)
	}
	return strings.Join(parts, ", ")
}

func firstField(s string) string {
	fields := pystr.Fields(s)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// CheckClaimsSpecReferenceEPC verifies Rule 43(6) self-contained claims.
func CheckClaimsSpecReferenceEPC(claims []patent.Claim) []contract.CheckItem {
	flagged := []int{}
	for _, c := range claims {
		stripped := epcParenContent.ReplaceAll(c.Text, "")
		if epcClaimSpecRef.Match(stripped) {
			flagged = append(flagged, c.ID)
		}
	}
	if len(flagged) > 0 {
		join := joinInts(flagged)
		return checked(NewCheck("amend",
			"Claim(s) "+join+" reference description or drawings - Rule 43(6) EPC requires claims to be self-contained.",
			"check.epc.claims.specReference.amend").
			Params(Obj(S("claims", join))).
			Details(join).
			Reference("Rule 43(6) EPC").
			Diag(dx(
				I("flagged_count", len(flagged)),
				V("flagged_claim_id", int64(flagged[0])),
			)))
	}
	return checked(NewCheck("pass",
		"No claim references description or drawings.",
		"check.epc.claims.specReference.pass").
		Reference("Rule 43(6) EPC"))
}

// CheckMultiDepOnMultiDepEPC verifies Rule 43(4) chained multi-dependency.
func CheckMultiDepOnMultiDepEPC(claims []patent.Claim) []contract.CheckItem {
	byID := map[int]patent.Claim{}
	for _, c := range claims {
		byID[c.ID] = c
	}
	bad := []int{}
	for _, c := range claims {
		if !c.MultipleDependent {
			continue
		}
		for _, parentID := range c.Dependencies {
			if parent, ok := byID[parentID]; ok && parent.MultipleDependent {
				bad = append(bad, c.ID)
				break
			}
		}
	}
	if len(bad) > 0 {
		join := joinInts(bad)
		return checked(NewCheck("amend",
			"Claim(s) "+join+" are multi-dependent claims that depend on another multi-dependent claim - Rule 43(4) EPC prohibits this.",
			"check.epc.claims.multiDepOnMultiDep.amend").
			Params(Obj(S("claims", join))).
			Details(join).
			Reference("Rule 43(4) EPC").
			Diag(dx(
				I("flagged_count", len(bad)),
				V("flagged_claim_id", int64(bad[0])),
			)))
	}
	return checked(NewCheck("pass",
		"No multi-dependent claim depends on another multi-dependent claim.",
		"check.epc.claims.multiDepOnMultiDep.pass").
		Reference("Rule 43(4) EPC"))
}

// CheckMarkushFormatEPC verifies the closed Markush form (F-IV § 4.20).
func CheckMarkushFormatEPC(claims []patent.Claim) []contract.CheckItem {
	bad := []int{}
	for _, c := range claims {
		if epcMarkushBad.Match(c.Text) && !epcMarkushGood.Match(c.Text) {
			bad = append(bad, c.ID)
		}
	}
	if len(bad) > 0 {
		join := joinInts(bad)
		return checked(NewCheck("verify",
			"Claim(s) "+join+" use a Markush-style alternative that may need the closed 'selected from the group consisting of' form per Guidelines F-IV § 4.20.",
			"check.epc.claims.markushFormat.verify").
			Params(Obj(S("claims", join))).
			Details(join).
			Reference("EPO Guidelines F-IV § 4.20").
			Diag(dx(
				I("flagged_count", len(bad)),
				V("flagged_claim_id", int64(bad[0])),
			)))
	}
	return checked(NewCheck("pass",
		"Markush groups (if any) use the closed format.",
		"check.epc.claims.markushFormat.pass").
		Reference("EPO Guidelines F-IV § 4.20"))
}

// CheckMeansPlusFunctionEPC flags functional "means for" language.
func CheckMeansPlusFunctionEPC(claims []patent.Claim) []contract.CheckItem {
	bad := []int{}
	for _, c := range claims {
		if meansPlusFunction.Match(c.Text) {
			bad = append(bad, c.ID)
		}
	}
	if len(bad) > 0 {
		join := joinInts(bad)
		return checked(NewCheck("verify",
			"Claim(s) "+join+" use functional 'means for / step for' language - confirm Art. 84 support and that the skilled person can identify the means without undue burden (Guidelines F-IV § 6.5).",
			"check.epc.claims.meansPlusFunction.verify").
			Params(Obj(S("claims", join))).
			Details(join).
			Reference("EPO Guidelines F-IV § 6.5; Art. 84 EPC").
			Diag(dx(
				I("flagged_count", len(bad)),
				V("flagged_claim_id", int64(bad[0])),
			)))
	}
	return checked(NewCheck("pass",
		"No functional 'means-plus-function' claim language detected.",
		"check.epc.claims.meansPlusFunction.pass").
		Reference("EPO Guidelines F-IV § 6.5"))
}

// CheckCRMNonTransitoryEPC flags CRM claims missing "non-transitory".
func CheckCRMNonTransitoryEPC(claims []patent.Claim) []contract.CheckItem {
	bad := []int{}
	for _, c := range claims {
		if c.Independent && crmMedium.Match(c.Text) && !nonTransitory.Match(c.Text) {
			bad = append(bad, c.ID)
		}
	}
	if len(bad) > 0 {
		join := joinInts(bad)
		return checked(NewCheck("verify",
			"Claim(s) "+join+" recite a computer-readable medium without the 'non-transitory' qualifier - confirm coverage of transitory signals is not unintended (Art. 52(2)(c) EPC; Guidelines G-II § 3.6).",
			"check.epc.claims.crmNonTransitory.verify").
			Params(Obj(S("claims", join))).
			Details(join).
			Reference("EPO Guidelines G-II § 3.6; Art. 52(2)(c) EPC").
			Diag(dx(
				I("flagged_count", len(bad)),
				V("flagged_claim_id", int64(bad[0])),
			)))
	}
	return checked(NewCheck("pass",
		"No computer-readable medium claims missing 'non-transitory'.",
		"check.epc.claims.crmNonTransitory.pass").
		Reference("EPO Guidelines G-II § 3.6"))
}

// CheckOmnibusClaimsEPC flags omnibus claims (Art. 84, F-IV § 4.17).
func CheckOmnibusClaimsEPC(claims []patent.Claim) []contract.CheckItem {
	bad := []int{}
	for _, c := range claims {
		if len(pystr.Fields(c.Text)) < 50 && omnibusLang.Match(c.Text) {
			bad = append(bad, c.ID)
		}
	}
	if len(bad) > 0 {
		join := joinInts(bad)
		return checked(NewCheck("amend",
			"Claim(s) "+join+" appear to be omnibus - they reference the description or drawings instead of reciting features. Art. 84 EPC clarity objection is likely (Guidelines F-IV § 4.17).",
			"check.epc.claims.omnibus.amend").
			Params(Obj(S("claims", join))).
			Details(join).
			Reference("EPO Guidelines F-IV § 4.17; Art. 84 EPC").
			Diag(dx(
				I("flagged_count", len(bad)),
				V("flagged_claim_id", int64(bad[0])),
			)))
	}
	return checked(NewCheck("pass", "No omnibus claims detected.",
		"check.epc.claims.omnibus.pass").Reference("EPO Guidelines F-IV § 4.17"))
}

// CheckExcessClaimsCountEPC flags Rule 45 fee thresholds.
func CheckExcessClaimsCountEPC(claims []patent.Claim) []contract.CheckItem {
	total := len(claims)
	if total <= 15 {
		return checked(NewCheck("pass",
			"No excess-claims fee triggers detected ("+itoa(total)+" total - within Rule 45 EPC fee-free threshold of 15).",
			"check.epc.claims.excessClaims.pass").
			Reference("Rule 45 EPC; Rule 162(1) EPC").
			Diag(dx(I("total_count", total))))
	}
	firstTier := minInt(total-15, 35)
	highTier := maxInt(0, total-50)
	return checked(NewCheck("verify",
		"Total claim count "+itoa(total)+" exceeds 15. Rule 45 EPC charges a per-claim fee for the 16th through 50th claim, with a higher per-claim fee from the 51st onward. Verify your filing fee.",
		"check.epc.claims.excessClaims.verify").
		Reference("Rule 45 EPC; Rule 162(1) EPC").
		Diag(dx(
			I("total_count", total),
			I("excess_first_tier", firstTier),
			I("excess_high_tier", highTier),
		)))
}

// CheckIndependentClaimCountEPC is the Rule 43(2) advisory.
func CheckIndependentClaimCountEPC(claims []patent.Claim) []contract.CheckItem {
	independents := []patent.Claim{}
	for _, c := range claims {
		if c.Independent {
			independents = append(independents, c)
		}
	}
	if len(independents) <= 1 {
		return checked(NewCheck("pass",
			"Single independent claim - Rule 43(2) EPC satisfied.",
			"check.epc.claims.independentClaimCount.pass").
			Reference("Rule 43(2) EPC"))
	}
	methods := 0
	for _, c := range independents {
		if c.MethodClaim {
			methods++
		}
	}
	nonMethods := len(independents) - methods
	if methods > 1 || nonMethods > 1 {
		return checked(NewCheck("verify",
			"Found "+itoa(len(independents))+" independent claims ("+itoa(methods)+" method, "+
				itoa(nonMethods)+" non-method). Rule 43(2) EPC limits to one independent claim per category unless a Rule 43(3) exception applies (interrelated products / different uses / alternative solutions). Verify.",
			"check.epc.claims.independentClaimCount.verify").
			Params(Obj(
				S("count", itoa(len(independents))),
				S("methods", itoa(methods)),
				S("nonMethods", itoa(nonMethods)),
			)).
			Reference("Rule 43(2) EPC; Rule 43(3) EPC").
			Diag(dx(
				I("independent_count", len(independents)),
				I("method_count", methods),
				I("non_method_count", nonMethods),
			)))
	}
	return checked(NewCheck("pass",
		"Independent claim count per category satisfies Rule 43(2) EPC.",
		"check.epc.claims.independentClaimCount.pass").
		Reference("Rule 43(2) EPC"))
}

// CheckTwoPartFormEPC is the Rule 43(1) advisory.
func CheckTwoPartFormEPC(claims []patent.Claim) []contract.CheckItem {
	independents := []patent.Claim{}
	for _, c := range claims {
		if c.Independent {
			independents = append(independents, c)
		}
	}
	if len(independents) == 0 {
		return checked(NewCheck("pass",
			"No independent claims to check for two-part form.",
			"check.epc.claims.twoPartForm.pass").
			Reference("Rule 43(1) EPC"))
	}
	hasTwoPart := false
	for _, c := range independents {
		if epcTwoPart.Match(c.Text) {
			hasTwoPart = true
			break
		}
	}
	if hasTwoPart {
		return checked(NewCheck("pass",
			"At least one independent claim uses the two-part form per Rule 43(1) EPC.",
			"check.epc.claims.twoPartForm.pass").
			Reference("Rule 43(1) EPC"))
	}
	return checked(NewCheck("verify",
		"No independent claim uses the two-part form (preamble + 'characterised in that'). Rule 43(1) EPC recommends this form where appropriate; verify whether the closest prior art warrants it.",
		"check.epc.claims.twoPartForm.verify").
		Reference("Rule 43(1) EPC").
		Diag(dx(I("independent_count", len(independents)))))
}

// RunG5ClaimsCrossJurisdictionChecks runs the G5 checks in canonical order.
func RunG5ClaimsCrossJurisdictionChecks(claims []patent.Claim) []contract.CheckItem {
	out := []contract.CheckItem{}
	out = append(out, CheckClaimsSpecReferenceEPC(claims)...)
	out = append(out, CheckMultiDepOnMultiDepEPC(claims)...)
	out = append(out, CheckMarkushFormatEPC(claims)...)
	out = append(out, CheckMeansPlusFunctionEPC(claims)...)
	out = append(out, CheckCRMNonTransitoryEPC(claims)...)
	out = append(out, CheckOmnibusClaimsEPC(claims)...)
	out = append(out, CheckIndependentClaimCountEPC(claims)...)
	out = append(out, CheckTwoPartFormEPC(claims)...)
	out = append(out, CheckExcessClaimsCountEPC(claims)...)
	return out
}

// CheckClaimPunctuationEPC verifies F-IV § 4.10 punctuation.
func CheckClaimPunctuationEPC(claims []patent.Claim) []contract.CheckItem {
	results := []contract.CheckItem{}
	for _, claimID := range FindMissingPeriods(claims) {
		results = append(results, NewCheck("amend",
			"Claim "+itoa(claimID)+" does not end with a period.",
			"check.epc.claims.punctuation.missingPeriod.amend").
			Params(Obj(S("claimNumber", itoa(claimID)))).
			Reference("EPO Guidelines F-IV § 4.10").
			Diag(dx(
				I("flagged_claim_id", claimID),
				I("total_claims", len(claims)),
			)).Item())
	}
	for _, claimID := range FindExtraPeriods(claims) {
		results = append(results, NewCheck("amend",
			"Claim "+itoa(claimID)+" contains extra or misplaced periods.",
			"check.epc.claims.punctuation.extraPeriod.amend").
			Params(Obj(S("claimNumber", itoa(claimID)))).
			Reference("EPO Guidelines F-IV § 4.10").
			Diag(dx(
				I("flagged_claim_id", claimID),
				I("total_claims", len(claims)),
			)).Item())
	}
	if len(results) == 0 {
		results = append(results, NewCheck("pass",
			"All claims end with a single period.",
			"check.epc.claims.punctuation.pass").
			Reference("EPO Guidelines F-IV § 4.10").Item())
	}
	return results
}

// CheckRestrictiveAbsolutesEPC flags F-IV § 4.7 absolutes.
func CheckRestrictiveAbsolutesEPC(claims []patent.Claim) []contract.CheckItem {
	flagged := []int{}
	phrases := []contract.Value{}
	for _, c := range claims {
		found := map[string]bool{}
		for _, m := range epcRestrictiveAbs.FindAll(c.Text) {
			found[m.Text()] = true
		}
		if len(found) == 0 {
			continue
		}
		tokens := make([]string, 0, len(found))
		for tok := range found {
			tokens = append(tokens, tok)
		}
		sort.Strings(tokens)
		flagged = append(flagged, c.ID)
		for _, tok := range tokens {
			phrases = append(phrases, Obj(I("location", c.ID), S("token", tok), S("kind", "phrase")))
		}
	}
	if len(flagged) > 0 {
		sample := phrases
		if len(sample) > 5 {
			sample = sample[:5]
		}
		return checked(NewCheck("verify",
			"Claim(s) "+joinInts(flagged)+" contain restrictive absolutes (must / essential / required / etc.). Verify per Guidelines F-IV § 4.7.",
			"check.epc.claims.restrictiveAbsolutes.verify").
			Params(Obj(
				S("claims", joinInts(flagged)),
				V("flagged_phrases", Obj(V("items", phrases))),
			)).
			Reference("EPO Guidelines F-IV § 4.7").
			Diag(dx(
				I("flagged_count", len(flagged)),
				V("flagged_claim_id", int64(flagged[0])),
				I("flagged_phrase_count", len(phrases)),
				V("flagged_phrases_sample", sample),
			)))
	}
	return checked(NewCheck("pass",
		"No restrictive absolutes detected in claims.",
		"check.epc.claims.restrictiveAbsolutes.pass").
		Reference("EPO Guidelines F-IV § 4.7"))
}

// CheckIndefiniteWordingEPC flags F-IV § 4.6 indefinite wording.
func CheckIndefiniteWordingEPC(claims []patent.Claim) []contract.CheckItem {
	flagged := []int{}
	phrases := []contract.Value{}
	for _, c := range claims {
		tokens := parser.FindIndefiniteWording(c.Text)
		if len(tokens) == 0 {
			continue
		}
		flagged = append(flagged, c.ID)
		for _, tok := range tokens {
			phrases = append(phrases, Obj(I("location", c.ID), S("token", tok), S("kind", "phrase")))
		}
	}
	if len(flagged) > 0 {
		sample := phrases
		if len(sample) > 5 {
			sample = sample[:5]
		}
		return checked(NewCheck("verify",
			"Claim(s) "+joinInts(flagged)+" contain indefinite or relative wording (may / substantially / such as / etc.). Verify per Guidelines F-IV § 4.6 + Art. 84.",
			"check.epc.claims.indefiniteWording.verify").
			Params(Obj(
				S("claims", joinInts(flagged)),
				V("flagged_phrases", Obj(V("items", phrases))),
			)).
			Details(joinInts(flagged)).
			Reference("EPO Guidelines F-IV § 4.6").
			Diag(dx(
				I("flagged_count", len(flagged)),
				V("flagged_claim_id", int64(flagged[0])),
				I("flagged_phrase_count", len(phrases)),
				V("flagged_phrases_sample", sample),
			)))
	}
	return checked(NewCheck("pass",
		"No indefinite or relative wording detected in claims.",
		"check.epc.claims.indefiniteWording.pass").
		Reference("EPO Guidelines F-IV § 4.6"))
}

// CheckAntecedentBasisEPC runs the US walker over EPC-preamble-normalised claims.
func CheckAntecedentBasisEPC(claims []patent.Claim) ([]contract.CheckItem, []*contract.OrderedMap) {
	pre := make([]patent.Claim, 0, len(claims))
	for _, c := range claims {
		clone := c
		clone.Text = epcDepPreambleStrip.ReplaceAll(c.Text, "according to claim 1")
		pre = append(pre, clone)
	}
	issues := CheckAntecedentBasis(pre)
	if len(issues) > 0 {
		return checked(NewCheck("verify",
			"Antecedent-basis walker flagged "+itoa(len(issues))+" possible issue(s). Verify per Art. 84 EPC + Guidelines F-IV § 4.5.",
			"check.epc.claims.antecedentBasis.verify").
			Params(Obj(S("count", itoa(len(issues))))).
			Reference("Art. 84 EPC; EPO Guidelines F-IV § 4.5").
			Diag(dx(I("issue_count", len(issues))))), issues
	}
	return checked(NewCheck("pass",
		"No antecedent-basis issues detected by walker.",
		"check.epc.claims.antecedentBasis.pass").
		Reference("Art. 84 EPC; EPO Guidelines F-IV § 4.5")), issues
}

// CheckSpecSupportEPC runs the US spec-support walker with an EPC summary.
func CheckSpecSupportEPC(claims []patent.Claim, specText string) ([]contract.CheckItem, []patent.UnsupportedTerm) {
	unsupported := CheckSpecSupport(claims, specText)
	if len(unsupported) > 0 {
		return checked(NewCheck("verify",
			"Spec-support walker flagged "+itoa(len(unsupported))+" possible unsupported claim term(s). Verify per Art. 84 EPC.",
			"check.epc.claims.specSupport.verify").
			Params(Obj(S("count", itoa(len(unsupported))))).
			Reference("Art. 84 EPC").
			Diag(dx(I("unsupported_count", len(unsupported))))), unsupported
	}
	return checked(NewCheck("pass",
		"No unsupported claim terms detected by walker.",
		"check.epc.claims.specSupport.pass").
		Reference("Art. 84 EPC")), unsupported
}

// RunG6Section112Checks runs the G6 checks in canonical order.
func RunG6Section112Checks(claims []patent.Claim, specText string) ([]contract.CheckItem, []*contract.OrderedMap, []patent.UnsupportedTerm) {
	out := []contract.CheckItem{}
	out = append(out, CheckClaimPunctuationEPC(claims)...)
	out = append(out, CheckRestrictiveAbsolutesEPC(claims)...)
	out = append(out, CheckIndefiniteWordingEPC(claims)...)
	abSummary, abIssues := CheckAntecedentBasisEPC(claims)
	out = append(out, abSummary...)
	ssSummary, ssTerms := CheckSpecSupportEPC(claims, specText)
	out = append(out, ssSummary...)
	return out, abIssues, ssTerms
}
