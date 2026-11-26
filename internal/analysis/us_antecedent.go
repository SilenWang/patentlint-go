package analysis

import (
	"sort"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/patent"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// US antecedent-basis (§112(b)) walker, mirrors
// patentlint.analysis.claims.check_antecedent_basis.
//
// A finding fires when a definite reference ("the X" / "said X") in a claim has
// no matching introduction in the same claim or any ancestor claim. The intro
// pool is built from the ancestor chain (BFS over dependencies, not
// quoted_references - element-scoped traversal is a separate ADR), then three
// promoted forms are registered: the last word of multi-word Pattern-A intros,
// leading bigrams of participle-suffixed intros, and abbreviation intros. Lookups
// are bidirectional word-boundary matches plus the number-agnostic key, with
// bare-noun mentions (MPEP § 2173.05(e)) as the last tier.

var (
	// throughHoleContinuation restores a compound noun the NP core truncated at
	// `through` (#178).
	throughHoleContinuation = rx.MustCompile(`^\s+through\s+(?P<head>holes?)\b`, rx.IgnoreCase)
	bareCardinalTail        = rx.MustCompile(`^(?:two|three|four|five|six|seven|eight|nine|ten|\d+)$`, rx.IgnoreCase)
	orMoreTrail             = rx.MustCompile(`\s+or\s+(?:more|fewer|less)\b`)
	markushGroupTrail       = rx.MustCompile(`^\s+(?:consisting\s+of|of)\b`, rx.IgnoreCase)
	truncatedSelectorTrail  = rx.MustCompile(`^\s+(?:and|or|of|in|on|for|with)\b`, rx.IgnoreCase)
	nextWordRe              = rx.MustCompile(`^\s*([A-Za-z]+)`)
	introPatterns           = rx.MustCompile(introPatternsPattern, rx.IgnoreCase)
	definitePreceder        = rx.MustCompile(definitePrecederPattern, rx.IgnoreCase)
	formalPrefixSet         = formalPrefixes
)

// formalPrefixes is also referenced from the walker's confidence calculation.
var _ = formalPrefixSet

// ancestorChain returns [claim, ...ancestors] walking the full multi-parent BFS.
func ancestorChain(claim patent.Claim, all []patent.Claim) []patent.Claim {
	chain := []patent.Claim{claim}
	visited := map[int]bool{claim.ID: true}
	queue := append([]int{}, claim.Dependencies...)
	for len(queue) > 0 {
		parentID := queue[0]
		queue = queue[1:]
		if visited[parentID] {
			continue
		}
		visited[parentID] = true
		parent := findClaimByID(all, parentID)
		if parent == nil {
			continue
		}
		chain = append(chain, *parent)
		queue = append(queue, parent.Dependencies...)
	}
	return chain
}

// ExtractIntroductions returns every element-introduction phrase in text,
// bounded to the Pattern-A arms the walker relies on. Matches preceded by
// `the`/`said` are back-references and are filtered out.
func ExtractIntroductions(text string) []string {
	lowered := pystr.Lower(text)
	runes := []rune(lowered)
	refs := []string{}
	for _, m := range introPatterns.FindAll(lowered) {
		start := maxInt(0, m.Start()-8)
		preceding := string(runes[start:m.Start()])
		if definitePreceder.Match(preceding) {
			continue
		}
		if cleaned := cleanNounPhrase(pystr.Strip(m.Group(1))); cleaned != "" {
			refs = append(refs, cleaned)
		}
	}
	refs = append(refs, extractAbbreviationIntros(lowered)...)
	return refs
}

// ExtractPatternAIntros returns only the quantified/framed intros (no
// abbreviation arm) - the source of promoted head nouns.
func ExtractPatternAIntros(text string) []string {
	lowered := pystr.Lower(text)
	runes := []rune(lowered)
	refs := []string{}
	for _, m := range introPatterns.FindAll(lowered) {
		start := maxInt(0, m.Start()-8)
		if definitePreceder.Match(string(runes[start:m.Start()])) {
			continue
		}
		if cleaned := cleanNounPhrase(pystr.Strip(m.Group(1))); cleaned != "" {
			refs = append(refs, cleaned)
		}
	}
	return refs
}

// extractAbbreviationIntros mirrors utils.extract_abbreviation_intros: the
// acronym (plus a trailing word) from `<expansion> (ABBR) <word>`.
func extractAbbreviationIntros(text string) []string {
	re := rx.MustCompile(abbreviationPattern)
	out := []string{}
	runes := []rune(text)
	for _, m := range re.FindAll(text) {
		abbrev := pystr.Lower(m.Group(1))
		trailing := m.Group(2)
		if trailing != "" {
			out = append(out, abbrev+" "+pystr.Lower(trailing))
		}
		out = append(out, abbrev)
		_ = runes
	}
	return out
}

// wordBoundaryMatch reports whether needle occurs in haystack at word
// boundaries.
func wordBoundaryMatch(haystack, needle string) bool {
	if needle == "" || haystack == "" {
		return false
	}
	re := rx.MustCompile(`(?<![a-z0-9])` + regexpQuote(pystr.Lower(needle)) + `(?![a-z0-9])`)
	return re.Match(pystr.Lower(haystack))
}

// enNumberKey depluralizes only the last token (en_normalize.en_number_key).
func enNumberKey(term string) string {
	if term == "" {
		return term
	}
	idx := strings.LastIndex(term, " ")
	if idx >= 0 {
		return term[:idx] + " " + depluralizeWord(term[idx+1:])
	}
	return depluralizeWord(term)
}

func depluralizeWord(word string) string {
	switch word {
	case "bodies":
		return "body"
	case "processes":
		return "process"
	case "apparatus", "bus", "series", "species", "means":
		return word
	}
	if strings.HasSuffix(word, "ies") && len(word) > 4 {
		return word[:len(word)-3] + "y"
	}
	for _, suf := range []string{"ses", "xes", "zes", "ches", "shes"} {
		if strings.HasSuffix(word, suf) && len(word) > 4 {
			return word[:len(word)-2]
		}
	}
	if strings.HasSuffix(word, "s") && !strings.HasSuffix(word, "ss") && !strings.HasSuffix(word, "us") &&
		!strings.HasSuffix(word, "is") && len(word) > 3 {
		return word[:len(word)-1]
	}
	return word
}

// stripComparativeTail drops a trailing `than` clause.
func stripComparativeTail(words []string) []string {
	if len(words) == 0 {
		return words
	}
	if pystr.StripChars(pystr.Lower(words[len(words)-1]), ".,;:") != "than" {
		return words
	}
	out := words[:len(words)-1]
	if len(out) > 0 && comparativeTrailing[pystr.StripChars(pystr.Lower(out[len(out)-1]), ".,;:")] {
		out = out[:len(out)-1]
		for len(out) > 0 && comparativeCopula[pystr.StripChars(pystr.Lower(out[len(out)-1]), ".,;:")] {
			out = out[:len(out)-1]
		}
	}
	if len(out) == 0 {
		return words
	}
	return out
}

// stripMeasurementConditionTail drops a trailing `<prep> <number> <unit>`.
func stripMeasurementConditionTail(words []string) []string {
	for i := len(words) - 3; i > 0; i-- {
		if measurementConditionPreps[pystr.StripChars(pystr.Lower(words[i]), ".,;:")] &&
			len(words[i+1]) > 0 && words[i+1][0] >= '0' && words[i+1][0] <= '9' {
			return words[:i]
		}
	}
	return words
}

// stripContextualVerb strips a trailing noun/verb-ambiguous token when the
// following text proves verb use.
func stripContextualVerb(term, following string) string {
	words := pystr.Fields(term)
	if len(words) == 0 {
		return term
	}
	last := pystr.StripChars(pystr.Lower(words[len(words)-1]), ".,;:")
	complements, ok := contextualVerbStops[last]
	if !ok {
		return term
	}
	if m := nextWordRe.Search(following); m != nil && complements[pystr.Lower(m.Group(1))] {
		return strings.Join(words[:len(words)-1], " ")
	}
	return term
}

// stripTrailingAdverb drops a trailing manner adverb (and the bare verb behind
// it).
func stripTrailingAdverb(term string) string {
	words := pystr.Fields(term)
	if len(words) == 0 {
		return term
	}
	isAdverb := func(w string) bool {
		lw := pystr.StripChars(pystr.Lower(w), ".,;:")
		return trailingAdverbStops[lw] || directionalAdverbStops[lw]
	}
	if len(words) >= 3 && isAdverb(words[len(words)-2]) {
		words = words[:len(words)-2]
	}
	for len(words) > 1 && isAdverb(words[len(words)-1]) {
		words = words[:len(words)-1]
	}
	return strings.Join(words, " ")
}

// gerundDisplayHead mirrors utils.gerund_display_head.
func gerundDisplayHead(phrase string) string {
	words := pystr.Fields(phrase)
	if len(words) < 2 {
		return ""
	}
	rejectedGerund := func(tok string) bool {
		low := pystr.StripChars(pystr.Lower(tok), ".,;:")
		if ingVerbOnly[low] {
			return true
		}
		return strings.HasSuffix(low, "ing") && len(low) >= 6 && !ingNouns[low]
	}
	head := words[0]
	if !rejectedGerund(head) {
		return ""
	}
	for _, tok := range words[1:] {
		low := pystr.StripChars(pystr.Lower(tok), ".,;:")
		if displayPostModifiers[low] || rejectedGerund(low) {
			continue
		}
		return ""
	}
	return head
}

// stripDisplayNegation drops a trailing `not` for display.
func stripDisplayNegation(phrase string) string {
	words := pystr.Fields(phrase)
	if len(words) < 2 || pystr.StripChars(pystr.Lower(words[len(words)-1]), ".,;:") != "not" {
		return ""
	}
	return strings.Join(words[:len(words)-1], " ")
}

// documentDedupKey mirrors utils.make_document_dedup_key.
func documentDedupKey(term, referenceForm string) string {
	t := pystr.Lower(strings.Join(pystr.Fields(term), " "))
	r := pystr.Lower(strings.Join(pystr.Fields(referenceForm), " "))
	return t + "|" + r
}

// ancestorWithTerm returns the first proper ancestor whose text contains term.
func ancestorWithTerm(chain []patent.Claim, term string) (contract.Value, string) {
	termLower := pystr.Lower(pystr.Strip(term))
	if termLower == "" {
		return nil, ""
	}
	for _, anc := range chain[1:] {
		if strings.Contains(pystr.Lower(anc.Text), termLower) {
			return int64(anc.ID), anc.Text
		}
	}
	return nil, ""
}

// bareNounIntroduction reports an article-less, whole-phrase occurrence of term
// earlier in the claim or anywhere in an ancestor (MPEP § 2173.05(e)).
func bareNounIntroduction(claimText string, chain []patent.Claim, term string, refOffset int) bool {
	t := pystr.Lower(pystr.Strip(term))
	if t == "" || len(pystr.Fields(t)) < 2 {
		return false
	}
	if hasArticleLessMention(claimText, t, refOffset, true) {
		return true
	}
	for _, anc := range chain[1:] {
		if hasArticleLessMention(anc.Text, t, -1, false) {
			return true
		}
	}
	return false
}

func hasArticleLessMention(text, term string, before int, checkOffset bool) bool {
	low := pystr.Lower(text)
	runes := []rune(low)
	re := rx.MustCompile(`(?<![a-z0-9])` + regexpQuote(term) + `(?![a-z0-9])`)
	for _, m := range re.FindAll(low) {
		if checkOffset && m.Start() >= before {
			break
		}
		start := maxInt(0, m.Start()-6)
		preceding := string(runes[start:m.Start()])
		if !articleBefore.Match(preceding) {
			return true
		}
	}
	return false
}

var articleBefore = rx.MustCompile(`(?:^|[^a-z])(?:a|an|the|said)\s+$`, rx.IgnoreCase)

// computeConfidenceScore mirrors utils.compute_confidence_score for the US
// jurisdiction (the only caller here).
func computeConfidenceScore(term, prefix string, introsPool int, suggested *suggestedMatch) int64 {
	score := 50
	n := len([]rune(term))
	switch {
	case n > 0 && n <= 2:
		score += 8
	case n >= 5 && n <= 10:
		score += 5
	case n > 12:
		score -= 3
	}
	if strings.Contains(term, "(") || strings.Contains(term, "（") {
		score -= 12
	}
	if n > 0 && n <= 3 && isASCII(term) && isUpper(term) {
		score -= 18
	}
	if rx.MustCompile(`^第[一二三四五六七八九十百0-9]+`).Match(term) {
		score -= 5
	}
	lower := pystr.Lower(term)
	if strings.HasPrefix(lower, "first ") || strings.HasPrefix(lower, "second ") ||
		strings.HasPrefix(lower, "third ") || strings.HasPrefix(lower, "fourth ") ||
		strings.HasPrefix(lower, "fifth ") {
		score -= 10
	}
	if term != "" && isASCII(term) && !strings.Contains(term, " ") && !containsDigit(term) {
		score -= 5
	}
	if introsPool == 0 {
		score -= 5
	}
	if suggested != nil {
		if suggested.jaccard >= 0.75 {
			score += 5
		}
		if suggested.sameClaim {
			score += 8
		}
		if suggested.crossBranch && !suggested.sameClaim {
			score -= 10
		}
	}
	if formalPrefixes[pystr.Lower(pystr.Strip(prefix))] {
		score += 5
	}
	// R59: single ML-distilled high-precision path (US, intros_pool > 53.5,
	// ref_len <= 20.5).
	if introsPool > 53 {
		refLen := n + len([]rune(prefix)) + 1
		if refLen <= 20 {
			score += 25
		}
	}
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}
	return int64(score)
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}

func isUpper(s string) bool {
	hasLetter := false
	for _, r := range s {
		if r >= 'a' && r <= 'z' {
			return false
		}
		if r >= 'A' && r <= 'Z' {
			hasLetter = true
		}
	}
	return hasLetter
}

func containsDigit(s string) bool {
	for _, r := range s {
		if r >= '0' && r <= '9' {
			return true
		}
	}
	return false
}

type suggestedMatch struct {
	term        string
	claimID     int
	crossBranch bool
	jaccard     float64
	sameClaim   bool
}

// tokenSetJaccard is utils.token_set_jaccard.
func tokenSetJaccard(a, b string) float64 {
	ta := map[string]bool{}
	for _, w := range pystr.Fields(pystr.Lower(a)) {
		ta[w] = true
	}
	tb := map[string]bool{}
	for _, w := range pystr.Fields(pystr.Lower(b)) {
		tb[w] = true
	}
	if len(ta) == 0 || len(tb) == 0 {
		return 0
	}
	inter := 0
	for w := range ta {
		if tb[w] {
			inter++
		}
	}
	return float64(inter) / float64(len(ta)+len(tb)-inter)
}

// CheckAntecedentBasis runs the §112(b) walker and returns finding dicts.
func CheckAntecedentBasis(claims []patent.Claim) []*contract.OrderedMap {
	issues := []*contract.OrderedMap{}

	// All-prior-claims intro registry (did-you-mean fallback only).
	allIntros := map[string]int{}
	sortedClaims := append([]patent.Claim{}, claims...)
	sort.SliceStable(sortedClaims, func(i, j int) bool { return sortedClaims[i].ID < sortedClaims[j].ID })
	for _, c := range sortedClaims {
		for _, phrase := range ExtractIntroductions(c.Text) {
			if _, ok := allIntros[phrase]; !ok {
				allIntros[phrase] = c.ID
			}
		}
	}

	for _, claim := range claims {
		chain := ancestorChain(claim, claims)
		claimTextLower := pystr.Lower(claim.Text)
		runes := []rune(claimTextLower)

		// Dep-preamble masking, only when entity-consistent with the parent.
		bodyScanText := claimTextLower
		depM := depPreamble.Search(claim.Text)
		depMatched := depM != nil && depM.Start() == 0
		if depMatched {
			depHeadStr := pystr.Strip(depM.Group(2))
			parentID := atoiStr(depM.Group(3))
			depHead := extractHeadNoun(depHeadStr)
			parent := findClaimByID(claims, parentID)
			parentHead := ""
			if parent != nil {
				if info := preambleHeadInfo(*parent); info != nil {
					parentHead = info.noun
				}
			}
			if depHead != "" && parentHead != "" && headsMatch(depHead, parentHead) {
				offset := depM.End()
				bodyScanText = strings.Repeat(" ", offset) + string(runes[minInt(offset, len(runes)):])
			}
		}

		// Intro pool from the ancestor chain.
		introsByTerm := map[string]int{}
		record := func(phrase string, ancestorID int) {
			if phrase == "" {
				return
			}
			existing, ok := introsByTerm[phrase]
			if !ok || ancestorID < existing {
				introsByTerm[phrase] = ancestorID
			}
		}
		contextualIntros := map[string]bool{}
		abbrevIntros := map[string]bool{}
		for _, ancestor := range chain {
			ancestorLower := pystr.Lower(ancestor.Text)
			for _, phrase := range ExtractIntroductions(ancestorLower) {
				record(phrase, ancestor.ID)
			}
			for _, abbrev := range extractAbbreviationIntros(ancestor.Text) {
				record(abbrev, ancestor.ID)
				if isAlpha(abbrev) && len([]rune(abbrev)) >= 2 && len([]rune(abbrev)) <= 5 {
					abbrevIntros[abbrev] = true
				}
			}
			_ = contextualIntros
		}

		// Head-noun promotion from multi-word Pattern-A intros.
		type phraseOwner struct {
			phrase string
			owner  int
		}
		patternAPhrases := []phraseOwner{}
		for _, ancestor := range chain {
			for _, phrase := range ExtractPatternAIntros(ancestor.Text) {
				patternAPhrases = append(patternAPhrases, phraseOwner{phrase, ancestor.ID})
			}
		}
		lastWordCount := map[string]int{}
		for _, p := range patternAPhrases {
			words := pystr.Fields(p.phrase)
			if len(words) < 2 {
				continue
			}
			lw := pystr.StripChars(words[len(words)-1], " ,.;:()")
			lastWordCount[lw]++
		}
		for _, p := range patternAPhrases {
			words := pystr.Fields(p.phrase)
			if len(words) < 2 {
				continue
			}
			lastWord := pystr.StripChars(words[len(words)-1], " ,.;:()")
			if len([]rune(lastWord)) < 4 || skipTerms[lastWord] || quantifierStops[lastWord] {
				continue
			}
			if _, ok := introsByTerm[lastWord]; ok {
				continue
			}
			if lastWordCount[lastWord] > 1 {
				continue
			}
			record(lastWord, p.owner)
		}

		intros := make([]string, 0, len(introsByTerm))
		for phrase := range introsByTerm {
			intros = append(intros, phrase)
		}
		introsByNumberKey := map[string]int{}
		for phrase, owner := range introsByTerm {
			key := enNumberKey(phrase)
			if _, ok := introsByNumberKey[key]; !ok {
				introsByNumberKey[key] = owner
			}
		}

		// Pattern-A intro offsets for THIS claim, and the intros reachable only
		// through arms that carry no offset (never vetoed by the R48 ordering
		// test).
		patternAOffsets := map[string][]int{}
		for _, om := range introPatterns.FindAll(claimTextLower) {
			start := maxInt(0, om.Start()-8)
			if definitePreceder.Match(string(runes[start:om.Start()])) {
				continue
			}
			cleaned := cleanNounPhrase(pystr.Strip(om.Group(1)))
			if cleaned == "" {
				continue
			}
			patternAOffsets[cleaned] = append(patternAOffsets[cleaned], om.Start())
		}
		nonPatternA := map[string]bool{}
		for _, phrase := range ExtractIntroductions(claimTextLower) {
			if _, ok := patternAOffsets[phrase]; !ok {
				nonPatternA[phrase] = true
			}
		}

		seen := map[string]bool{}
		for _, m := range definiteRef.FindAll(bodyScanText) {
			rawNoun := pystr.Strip(m.GroupByName("noun"))
			if ext := throughHoleContinuation.Search(bodyScanText[minInt(m.End(), len(runes)):]); ext != nil && bareCardinalTail.Match(rawNoun) {
				rawNoun = rawNoun + " through " + ext.GroupByName("head")
			}
			rawWords := stripMeasurementConditionTail(stripComparativeTail(pystr.Fields(rawNoun)))
			rawNoun = strings.Join(rawWords, " ")
			term := cleanNounPhrase(rawNoun)
			term = stripContextualVerb(term, safeSlice(runes, m.End()))
			term = stripTrailingAdverb(term)
			if term == "" {
				continue
			}
			termLower := pystr.Lower(term)
			if quantifierStops[termLower] {
				continue
			}
			if cardinalWords[termLower] && orMoreTrail.Match(safeSlice(runes, m.End())) {
				continue
			}
			fields := pystr.Fields(term)
			if len(fields) > 0 && (cataphoricLeading[pystr.Lower(fields[0])]) {
				continue
			}
			if (predicativeAdjectives[termLower] && truncatedSelectorTrail.Match(safeSlice(runes, m.End()))) ||
				termLower == "respective" {
				continue
			}
			if termLower == "group" && markushGroupTrail.Match(safeSlice(runes, m.End())) {
				continue
			}

			hasBasis := false
			for _, intro := range intros {
				if wordBoundaryMatch(intro, term) && wordBoundaryMatch(term, intro) {
					hasBasis = true
					break
				}
			}
			if !hasBasis {
				if _, ok := introsByNumberKey[enNumberKey(term)]; ok {
					hasBasis = true
				}
			}
			if !hasBasis && len(abbrevIntros) > 0 {
				termWords := pystr.Fields(term)
				if len(termWords) >= 2 && len(termWords) <= 4 {
					all := true
					for _, w := range termWords {
						if !abbrevIntros[w] {
							all = false
							break
						}
					}
					hasBasis = all
				}
			}
			// R59: a reference that over-captured a predicate resolves against
			// the drafter's own introduction of the head, when the remainder
			// reads as a predicate tail.
			if !hasBasis {
				words := pystr.Fields(term)
				for n := len(words) - 1; n > 0; n-- {
					head := strings.Join(words[:n], " ")
					if !headHasBasis(head, intros, introsByTerm, claim.ID, claim.Text, chain, m.Start(), patternAOffsets, nonPatternA) {
						continue
					}
					if isPredicateTail(words[n:], safeSlice(runes, m.End()), head, string(runes[:m.Start()]), "") {
						hasBasis = true
					}
					break
				}
			}

			// R48: basis must precede the reference. Never veto inside the
			// dependent-claim preamble (a back-reference by construction).
			inDepPreamble := depMatched && m.Start() < depM.End()
			if hasBasis && !inDepPreamble {
				exactMatching := []string{}
				for _, intro := range intros {
					if wordBoundaryMatch(intro, term) && wordBoundaryMatch(term, intro) {
						exactMatching = append(exactMatching, intro)
					}
				}
				if len(exactMatching) > 0 {
					ancestorBasis := false
					for _, i := range exactMatching {
						if introsByTerm[i] != claim.ID {
							ancestorBasis = true
							break
						}
					}
					if !ancestorBasis {
						allPatternA := true
						for _, i := range exactMatching {
							if _, ok := patternAOffsets[i]; !ok {
								allPatternA = false
								break
							}
						}
						if allPatternA {
							anyNonPatternA := false
							for _, i := range exactMatching {
								if nonPatternA[i] {
									anyNonPatternA = true
									break
								}
							}
							if !anyNonPatternA {
								afterReference := true
								for _, i := range exactMatching {
									min := -1
									for _, o := range patternAOffsets[i] {
										if min < 0 || o < min {
											min = o
										}
									}
									if min >= 0 && min <= m.Start() {
										afterReference = false
										break
									}
								}
								if afterReference {
									hasBasis = false
								}
							}
						}
					}
				}
			}

			// Wave AI: an introduction whose capture ran into its own reduced
			// relative clause still gives basis to the bare element.
			if !hasBasis {
				owners := participleClosedIntros(term, intros)
				if len(owners) > 0 && ownersHaveBasis(owners, introsByTerm, claim.ID, patternAOffsets, nonPatternA, m.Start()) {
					hasBasis = true
				}
			}
			// Wave S: `<frame> of <term>` recital, on the same introduced frame.
			basisTexts := []string{}
			for _, ancestor := range chain[1:] {
				basisTexts = append(basisTexts, pystr.Lower(ancestor.Text))
			}
			basisTexts = append(basisTexts, string(runes[:m.Start()]))
			if !hasBasis && ofFrameHasBasis(term, string(runes[:m.Start()]), basisTexts) {
				hasBasis = true
			}
			// R26: a referential participle names the element its chain acts on.
			if !hasBasis {
				if rest := referentialParticipleRest(term, basisTexts); rest != "" {
					if headHasBasis(rest, intros, introsByTerm, claim.ID, claim.Text, chain, m.Start(), patternAOffsets, nonPatternA) {
						hasBasis = true
					}
				}
			}
			if !hasBasis && bareNounIntroduction(claim.Text, chain, term, m.Start()) {
				hasBasis = true
			}
			if hasBasis {
				continue
			}
			if skipTerms[termLower] || strings.HasPrefix(termLower, "fig") || strings.HasPrefix(termLower, "claim") {
				continue
			}

			prefix := pystr.Lower(m.GroupByName("prefix"))
			referenceForm := prefix + " " + term
			dedupKey := term + "\x00" + referenceForm
			if seen[dedupKey] {
				continue
			}
			seen[dedupKey] = true

			// Did-you-mean: highest-Jaccard intro (threshold 2/3, or 0.5 with
			// a stemming improvement), then the cross-claim fallback registry.
			const minJaccard = 2.0 / 3.0
			var best *suggestedMatch
			bestScore := 0.0
			bestStemDiff := -1
			termTokens := map[string]bool{}
			for _, w := range pystr.Fields(pystr.Lower(term)) {
				termTokens[w] = true
			}
			accept := func(score float64, rawDiff, stemDiff int) bool {
				if score+1e-9 >= minJaccard {
					return true
				}
				return score >= 0.5 && stemDiff < rawDiff
			}
			symDiffLen := func(intro string) (int, int) {
				introTokens := map[string]bool{}
				for _, w := range pystr.Fields(pystr.Lower(intro)) {
					introTokens[w] = true
				}
				diff := map[string]bool{}
				for w := range termTokens {
					if !introTokens[w] {
						diff[w] = true
					}
				}
				for w := range introTokens {
					if !termTokens[w] {
						diff[w] = true
					}
				}
				stems := map[string]bool{}
				for w := range diff {
					stems[stemEnglish(w)] = true
				}
				return len(diff), len(stems)
			}
			for _, intro := range intros {
				score := tokenSetJaccard(term, intro)
				rawDiff, stemDiff := symDiffLen(intro)
				if !accept(score, rawDiff, stemDiff) {
					continue
				}
				if score > bestScore || (score == bestScore && (bestStemDiff < 0 || stemDiff < bestStemDiff)) {
					bestScore = score
					bestStemDiff = stemDiff
					best = &suggestedMatch{term: intro, claimID: introsByTerm[intro], jaccard: score, sameClaim: introsByTerm[intro] == claim.ID}
				}
			}
			fbBestScore := bestScore
			fbBestStemDiff := bestStemDiff
			for fbIntro, fbCid := range allIntros {
				if fbCid >= claim.ID {
					continue
				}
				if _, ok := introsByTerm[fbIntro]; ok {
					continue
				}
				score := tokenSetJaccard(term, fbIntro)
				rawDiff, stemDiff := symDiffLen(fbIntro)
				if !accept(score, rawDiff, stemDiff) {
					continue
				}
				if score > fbBestScore || (score == fbBestScore && (fbBestStemDiff < 0 || stemDiff < fbBestStemDiff)) {
					fbBestScore = score
					fbBestStemDiff = stemDiff
					best = &suggestedMatch{term: fbIntro, claimID: fbCid, jaccard: score, crossBranch: true}
				}
			}

			diag := Obj(
				S("prefix", prefix),
				I("term_charlen", len([]rune(term))),
				I("intros_pool_size", len(introsByTerm)),
				B("has_suggested_match", best != nil),
				B("suggested_cross_branch", best != nil && best.crossBranch),
			)
			confidence := computeConfidenceScore(term, prefix, len(introsByTerm), best)

			ancID, ancText := ancestorWithTerm(chain, term)

			displayTerm := term
			if g := gerundDisplayHead(term); g != "" {
				displayTerm = g
			} else if n := stripDisplayNegation(term); n != "" {
				displayTerm = n
			}
			displayRef := referenceForm
			if displayTerm != term {
				displayRef = prefix + " " + displayTerm
			}

			finding := Obj(
				I("claim_id", claim.ID),
				S("term", displayTerm),
				S("reference_form", displayRef),
				I("reference_offset", m.Start()),
				S("claim_text", claim.Text),
				V("suggested_match", suggestedMap(best)),
				V("cross_ref", nil),
				V("diagnostics", diag),
				S("document_dedup_key", documentDedupKey(term, referenceForm)),
				I64("confidence_score", confidence),
				V("ancestor_claim_ids", Ints(chainIDs(chain[1:]))),
				V("ancestor_match_claim_id", ancID),
				V("ancestor_match_text", nilIfEmptyString(ancText)),
			)
			issues = append(issues, finding)
		}
	}

	sort.SliceStable(issues, func(i, j int) bool {
		a, b := issues[i], issues[j]
		ai, _ := findingMap(a, "claim_id")
		bi, _ := findingMap(b, "claim_id")
		if asInt64(ai) != asInt64(bi) {
			return asInt64(ai) < asInt64(bi)
		}
		at, _ := findingMap(a, "term")
		bt, _ := findingMap(b, "term")
		if asString(at) != asString(bt) {
			return asString(at) < asString(bt)
		}
		ar, _ := findingMap(a, "reference_form")
		br, _ := findingMap(b, "reference_form")
		return asString(ar) < asString(br)
	})
	return issues
}

func suggestedMap(s *suggestedMatch) contract.Value {
	if s == nil {
		return nil
	}
	m := Obj(S("term", s.term), I("claim_id", s.claimID))
	if s.crossBranch {
		m.Set("cross_branch", true)
	}
	return m
}

func chainIDs(claims []patent.Claim) []int {
	out := make([]int, len(claims))
	for i, c := range claims {
		out[i] = c.ID
	}
	return out
}

func isAlpha(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}

func safeSlice(runes []rune, start int) string {
	if start >= len(runes) {
		return ""
	}
	return string(runes[start:])
}

// contextualVerbStops mirrors utils._CONTEXTUAL_VERB_STOPS.
var contextualVerbStops = map[string]map[string]bool{
	"output":   setOf("to", "from", "by", "with", "via", "on", "into", "onto", "toward", "towards"),
	"input":    setOf("to", "from", "by", "with", "via", "on", "into", "onto"),
	"scans":    setOf("a", "an", "the"),
	"clamps":   setOf("a", "an", "the"),
	"monitors": setOf("a", "an", "the"),
	"drives":   setOf("a", "an", "the"),
	"join":     setOf("a", "an", "the"),
	"sandwich": setOf("a", "an", "the"),
}

func setOf(words ...string) map[string]bool {
	out := map[string]bool{}
	for _, w := range words {
		out[w] = true
	}
	return out
}

// AnnotateTermInSpec adds term_in_spec and applies the -15 confidence penalty
// when the term is absent from the description (utils.annotate_term_in_spec).
func AnnotateTermInSpec(findings []*contract.OrderedMap, specText string) {
	if specText == "" {
		for _, f := range findings {
			f.Set("term_in_spec", false)
		}
		return
	}
	for _, f := range findings {
		term, _ := findingMap(f, "term")
		termStr := pystr.Strip(asString(term))
		inSpec := termStr != "" && strings.Contains(specText, termStr)
		f.Set("term_in_spec", inSpec)
		if !inSpec {
			if v, ok := findingMap(f, "confidence_score"); ok {
				score := asInt64(v) - 15
				if score < 0 {
					score = 0
				}
				f.Set("confidence_score", score)
			}
		}
	}
}

// AttachCrossReferences links antecedent and spec-support findings on the same
// (claim, term) pair (ADR-091 Option Y).
func AttachCrossReferences(antecedent []*contract.OrderedMap, unsupported []patent.UnsupportedTerm) {
	abPairs := map[string]bool{}
	for _, item := range antecedent {
		cid, _ := findingMap(item, "claim_id")
		term, _ := findingMap(item, "term")
		abPairs[itoa(int(asInt64(cid)))+"\x00"+pystr.Lower(asString(term))] = true
	}
	specPairs := map[string]bool{}
	for _, ut := range unsupported {
		specPairs[itoa(ut.ClaimNumber)+"\x00"+pystr.Lower(ut.Phrase)] = true
	}
	for _, item := range antecedent {
		cid, _ := findingMap(item, "claim_id")
		term, _ := findingMap(item, "term")
		if specPairs[itoa(int(asInt64(cid)))+"\x00"+pystr.Lower(asString(term))] {
			item.Set("cross_ref", "spec_support")
		}
	}
	for i := range unsupported {
		key := itoa(unsupported[i].ClaimNumber) + "\x00" + pystr.Lower(unsupported[i].Phrase)
		if abPairs[key] {
			unsupported[i].CrossRef = "antecedent"
		}
	}
}

// --- R59 predicate-tail resolution -----------------------------------------

var (
	objectStartRe        = rx.MustCompile(objectStartPattern)
	prepositionStartRe   = rx.MustCompile(prepositionStartPattern)
	wardAdverbRe         = rx.MustCompile(wardAdverbPattern)
	temporalSubordinator = rx.MustCompile(temporalSubordinatorPattern)
	clauseEndRe          = rx.MustCompile(`\s*(?:[,;.:]|$)`)
	tail3sgRe            = rx.MustCompile(`^[a-z-]+(?:s|es)$`)
)

// isPredicateTail reports whether tail reads as a predicate run onto a complete
// noun phrase (claims._is_predicate_tail).
func isPredicateTail(tail []string, following, head, preceding, rawFollowing string) bool {
	if len(tail) == 0 {
		return false
	}
	first := pystr.Lower(tail[0])
	if predicateTailAdverbs[first] {
		return true
	}
	for _, suf := range predicateTailAdverbSuffixes {
		if len(first) > 5 && strings.HasSuffix(first, suf) {
			return true
		}
	}
	if len(tail) == 1 && wardAdverbRe.Match(first) &&
		(prepositionStartRe.Match(following) || clauseEndRe.Match(following)) {
		return true
	}
	rest := strings.Join(tail[1:], " ")
	if strings.HasSuffix(first, "ing") && len(first) > 5 {
		probe := following
		if rest != "" {
			probe = rest + " " + following
		}
		if objectStartRe.Match(" " + probe) {
			return true
		}
	}
	if len(tail) == 1 && tail3sgRe.Match(first) &&
		!strings.HasSuffix(first, "ss") && !strings.HasSuffix(first, "is") &&
		!strings.HasSuffix(first, "us") && !strings.HasSuffix(first, "ics") &&
		(objectStartRe.Match(following) || prepositionStartRe.Match(following)) {
		return true
	}
	if len(tail) == 1 && (irregularParticipleTails[first] ||
		(len(first) > 4 && strings.HasSuffix(first, "ed") && !edNotParticiple[first])) &&
		temporalSubordinator.Match(following) {
		return true
	}
	if copularTailVerbs[first] && len(tail) == 2 && predicativeAdj.Match(" "+tail[1]) {
		return true
	}
	return false
}

// ownersHaveBasis implements the R48 ordering test over the intros that match
// a head: an intro owned by an ancestor always counts; an intro from this claim
// counts only when it is not a Pattern-A intro that appears after the reference.
func ownersHaveBasis(owners []string, introsByTerm map[string]int, claimID int, patternAOffsets map[string][]int, nonPatternA map[string]bool, refOffset int) bool {
	for _, i := range owners {
		if introsByTerm[i] != claimID {
			return true
		}
	}
	allPatternA := true
	for _, i := range owners {
		if _, ok := patternAOffsets[i]; !ok {
			allPatternA = false
			break
		}
	}
	if !allPatternA {
		return true
	}
	for _, i := range owners {
		if nonPatternA[i] {
			return true
		}
	}
	for _, i := range owners {
		offsets := patternAOffsets[i]
		min := -1
		for _, o := range offsets {
			if min < 0 || o < min {
				min = o
			}
		}
		if min >= 0 && min <= refOffset {
			return true
		}
	}
	return false
}

// headHasBasis reports whether any intro matching head carries basis, including
// the number-agnostic and bare-mention tiers.
func headHasBasis(head string, intros []string, introsByTerm map[string]int, claimID int, claimText string, chain []patent.Claim, refOffset int, patternAOffsets map[string][]int, nonPatternA map[string]bool) bool {
	hl := pystr.Lower(head)
	if quantifierStops[hl] {
		return false
	}
	if len(pystr.Fields(hl)) > 0 && containsDigit(pystr.Fields(hl)[0]) {
		return false
	}
	owners := []string{}
	for _, i := range intros {
		if wordBoundaryMatch(i, head) && wordBoundaryMatch(head, i) {
			owners = append(owners, i)
		}
	}
	if len(owners) == 0 && strings.Contains(head, " ") {
		key := enNumberKey(head)
		for _, i := range intros {
			if enNumberKey(i) == key {
				owners = append(owners, i)
			}
		}
	}
	if len(owners) == 0 {
		return freshBareHeadMention(head, claimText, chain, refOffset)
	}
	return ownersHaveBasis(owners, introsByTerm, claimID, patternAOffsets, nonPatternA, refOffset)
}

// freshBareHeadMention reports an article-less mention of head earlier in the
// claim or anywhere in an ancestor.
func freshBareHeadMention(head, claimText string, chain []patent.Claim, refOffset int) bool {
	h := pystr.Lower(pystr.Strip(head))
	if h == "" {
		return false
	}
	if hasArticleLessMention(claimText, h, refOffset, true) {
		return true
	}
	for _, anc := range chain[1:] {
		if hasArticleLessMention(anc.Text, h, -1, false) {
			return true
		}
	}
	return false
}

// --- additive basis tiers (only ever silence a finding) ---------------------

var (
	participleCloseRe     = rx.MustCompile(`^([a-z]{3,}ed|set|held|sent|kept|built|put|formed)(?:\s+(?:apart|away|together|out|off|back|up|down))?$`)
	ofFrameBeforeRef      = rx.MustCompile(`\bthe\s+((?:[a-z-]+\s+){0,2}[a-z-]+)\s+of\s+$`)
	referentialParticiple = map[string]bool{
		"identified": true, "selected": true, "determined": true, "detected": true,
		"obtained": true, "received": true, "retrieved": true, "acquired": true,
		"calculated": true, "computed": true, "estimated": true, "extracted": true,
	}
)

// participleClosedIntros lists intros that are term plus only a participle.
func participleClosedIntros(term string, intros []string) []string {
	t := pystr.Lower(term)
	out := []string{}
	for _, intro := range intros {
		il := pystr.Lower(intro)
		if !strings.HasPrefix(il, t+" ") {
			continue
		}
		rest := il[len(t)+1:]
		m := participleCloseRe.Search(rest)
		if m == nil || m.Start() != 0 || m.End() != len([]rune(rest)) {
			continue
		}
		if edNotParticiple[m.Group(1)] {
			continue
		}
		out = append(out, intro)
	}
	return out
}

// referentialParticipleRest returns the element a referential participle names,
// when the chain performs the act on it.
func referentialParticipleRest(term string, texts []string) string {
	words := pystr.Fields(term)
	if len(words) < 2 || !referentialParticiple[words[0]] {
		return ""
	}
	rest := strings.Join(words[1:], " ")
	stem := stemEnglish(words[0])
	act := rx.MustCompile(`\b([a-z]+)\s+(?:(?:a|an|the|said|one or more|at least one)\s+)?` +
		regexpQuote(rest) + `\b`)
	for _, text := range texts {
		for _, m := range act.FindAll(text) {
			if m.Group(1) != words[0] && stemEnglish(m.Group(1)) == stem {
				return rest
			}
		}
	}
	return ""
}

// ofFrameHasBasis reports `the <frame> of the <term>` repeating an introduced
// `a <frame> of <term>`.
func ofFrameHasBasis(term, preceding string, texts []string) bool {
	m := ofFrameBeforeRef.Search(preceding)
	if m == nil {
		return false
	}
	frame := m.Group(1)
	intro := rx.MustCompile(`\b(?:a|an)\s+` + regexpQuote(frame) + `\s+of\s+` + regexpQuote(term) + `\b`)
	for _, text := range texts {
		if intro.Match(text) {
			return true
		}
	}
	return false
}
