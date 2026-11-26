package analysis

import (
	"sort"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/patent"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
	"github.com/kljensen/snowball"
)

// Claim-term / spec-support analysis, mirrors patentlint.analysis.claims
// .check_spec_support and utils.extract_noun_phrases.
//
// The extractor's shape follows the oracle: a noun phrase is the run of words
// after "the"/"said"/"a"/"an" that contains no stop word, cleaned by stripping
// trailing verbs, participles and adverbs. The morphology tables themselves are
// extracted from the frozen wheel (lexicon_gen.go) so the two implementations
// cannot silently disagree on what a verb is.

var (
	npCore = `(?:(?!` + stopWordsPattern + `\b)\w+(?:[-\u2010\u2011]\w+)*\s+){0,5}(?:(?!` +
		stopWordsPattern + `\b)\w+(?:[-\u2010\u2011]\w+)*)`

	definiteRef   = rx.MustCompile(`\b(?P<prefix>the|said)\s+(?P<noun>`+npCore+`)`, rx.IgnoreCase)
	indefiniteRef = rx.MustCompile(`\b(?:a|an)\s+(`+npCore+`)`, rx.IgnoreCase)

	trailingReciprocal = rx.MustCompile(`(?:\s+[a-z]+(?:ing|ed))?\s+(?:each\s+other|one\s+another)[.,;:]*$`, rx.IgnoreCase)

	coordinatorNext  = rx.MustCompile(`\s*(?:,\s*)?(?:and|or|and/or)\s+\S`)
	objectDeterminer = rx.MustCompile(`\s+(?:a|an|the|said|each)\b`)
	predicativeAdj   = rx.MustCompile(`\s*(?:not\s+)?[a-z-]{3,}(?:ed|able|ible|ant|ent|ive|ary)\b`)
	partitiveOneOf   = rx.MustCompile(`\s+(?:ones?\s+)?of\s+(?:the|a|an|said|these|those|each)\b`)
	trailingCardinal = rx.MustCompile(`^(?:two|three|four|five|six|seven|eight|nine|ten|\d+)$`)

	claimTransition = rx.MustCompile(
		`,?\s*(?:(?:comprising\s*(?:the\s+steps?\s+of\s*)?|consisting\s+essentially\s+of|consisting\s+of|including|having)\s*:|wherein\b)`,
		rx.IgnoreCase)
)

// copularVerbs / edNouns / etc. come from lexicon_gen.go.

func isLikelyThirdPersonVerb(word string) bool {
	if len(word) < 6 {
		return false
	}
	if esNouns[word] {
		return false
	}
	for _, s := range verbSuffixes {
		if strings.HasSuffix(word, s) {
			return true
		}
	}
	return false
}

func isTrailingLyAdverb(w string) bool {
	if !strings.HasSuffix(w, "ly") || len(w) < 4 {
		return false
	}
	return !lyNounAllowlist[w]
}

// shouldStripTrailing mirrors utils._should_strip_trailing.
func shouldStripTrailing(raw string) bool {
	w := pystr.StripChars(pystr.Lower(raw), ".,;:")
	if adverbStops[w] || verbStops[w] || ingVerbOnly[w] || prepositionStops[w] ||
		trailingFunctionWords[w] {
		return true
	}
	if isLikelyThirdPersonVerb(w) {
		return true
	}
	if isTrailingLyAdverb(w) {
		return true
	}
	if strings.HasSuffix(w, "ed") && len(w) >= 4 && !edNouns[w] {
		return true
	}
	if strings.HasSuffix(w, "ing") && len(w) >= 6 && !ingNouns[w] {
		return true
	}
	return false
}

// cleanNounPhrase strips trailing verbs, adverbs and function words.
//
// When the strip loop would consume the whole phrase, the raw capture is kept:
// the loop cannot be trusted on a phrase made entirely of verb-ambiguous
// tokens (`the defects`), and an empty term would silently drop a finding.
func cleanNounPhrase(phrase string) string {
	original := pystr.Strip(phrase)
	words := pystr.Fields(original)
	for len(words) > 0 {
		last := pystr.StripChars(pystr.Lower(words[len(words)-1]), ".,;:")
		if trailingCardinal.Match(last) && len(words) > 1 {
			words = words[:len(words)-1]
			continue
		}
		if !shouldStripTrailing(words[len(words)-1]) {
			break
		}
		// "outputs"/"inputs" stay a head noun unless a preposition/article
		// precedes them, and standalone they are nouns too.
		if strings.HasSuffix(last, "uts") {
			if len(words) < 2 {
				break
			}
			prev := pystr.StripChars(pystr.Lower(words[len(words)-2]), ".,;:")
			if prev == "the" || prev == "a" || prev == "an" || prev == "said" || prev == "of" {
				break
			}
		}
		words = words[:len(words)-1]
	}
	if len(words) == 0 {
		return original
	}
	// Drop leading determiners/possessives left after cleaning.
	for len(words) > 0 {
		first := pystr.Lower(words[0])
		if first == "a" || first == "an" || first == "the" || first == "said" {
			words = words[1:]
			continue
		}
		break
	}
	return strings.Join(words, " ")
}

// trimSpecSupportPredicateTail mirrors claims._trim_spec_support_predicate_tail.
func trimSpecSupportPredicateTail(phrase string) string {
	words := pystr.Fields(phrase)
	lowered := make([]string, len(words))
	for i, w := range words {
		lowered[i] = pystr.Lower(w)
	}
	for i := 1; i < len(lowered); i++ {
		if lowered[i] == "further" {
			return strings.Join(words[:i], " ")
		}
	}
	if len(words) > 1 && lowered[len(lowered)-1] == "only" && lowered[len(lowered)-2] != "read" {
		return strings.Join(words[:len(words)-1], " ")
	}
	return strings.Join(words, " ")
}

// isHeadlessCoordinatedModifier mirrors utils._is_headless_coordinated_modifier.
func isHeadlessCoordinatedModifier(phrase, following string) bool {
	fields := pystr.Fields(phrase)
	if len(fields) == 0 {
		return false
	}
	last := fields[len(fields)-1]
	if idx := strings.LastIndex(last, "-"); idx >= 0 {
		last = last[idx+1:]
	}
	return len(last) >= 4 && strings.HasSuffix(last, "ed") && !edNouns[last] && coordinatorNext.Match(following)
}

// ExtractNounPhrases mirrors utils.extract_noun_phrases: deduplicated,
// sorted lowercase noun phrases.
func ExtractNounPhrases(text string) []string {
	phrases := map[string]bool{}
	lowered := pystr.Lower(text)
	runes := []rune(lowered)

	add := func(phrase string) {
		cleaned := cleanNounPhrase(phrase)
		if cleaned != "" {
			phrases[cleaned] = true
		}
	}
	for _, m := range indefiniteRef.FindAll(lowered) {
		raw := strings.TrimSpace(m.Group(1))
		raw = pystr.Strip(trailingReciprocal.ReplaceAll(raw, ""))
		following := ""
		if m.End() < len(runes) {
			following = string(runes[m.End():])
		}
		cleaned := cleanNounPhrase(raw)
		if cleaned != "" && isHeadlessCoordinatedModifier(cleaned, following) {
			continue
		}
		trimmed := trimSpecSupportPredicateTail(cleaned)
		add(trimmed)
	}
	for _, m := range definiteRef.FindAll(lowered) {
		noun := m.GroupByName("noun")
		raw := strings.TrimSpace(noun)
		raw = pystr.Strip(trailingReciprocal.ReplaceAll(raw, ""))
		following := ""
		if m.End() < len(runes) {
			following = string(runes[m.End():])
		}
		cleaned := cleanNounPhrase(raw)
		if cleaned == "" {
			continue
		}
		if cleaned == raw && objectDeterminer.Match(following) {
			// A lone -s word followed by an object determiner is the clause's
			// verb, not the head noun.
			fields := pystr.Fields(cleaned)
			last := fields[len(fields)-1]
			if strings.HasSuffix(last, "s") && !strings.HasSuffix(last, "ss") &&
				!strings.HasSuffix(last, "is") && !strings.HasSuffix(last, "us") &&
				!strings.HasSuffix(last, "ics") && len(fields) >= 2 {
				cleaned = strings.Join(fields[:len(fields)-1], " ")
			}
		}
		// Copular tail: "the X remain unchanged".
		fields := pystr.Fields(cleaned)
		if len(fields) >= 2 && (fields[len(fields)-1] == "remain" || fields[len(fields)-1] == "remains" ||
			fields[len(fields)-1] == "stay" || fields[len(fields)-1] == "stays") &&
			predicativeAdj.Match(" "+strings.TrimPrefix(raw, cleaned)) {
			cleaned = strings.Join(fields[:len(fields)-1], " ")
		}
		if isHeadlessCoordinatedModifier(cleaned, following) {
			continue
		}
		add(trimSpecSupportPredicateTail(cleaned))
	}
	out := make([]string, 0, len(phrases))
	for p := range phrases {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// stemEnglish returns the Snowball English stem, matching snowballstemmer's
// "english" stemmer used by the oracle.
func stemEnglish(word string) string {
	s, err := snowball.Stem(word, "english", true)
	if err != nil {
		return word
	}
	return s
}

// isPositionalPartitive reports `a last one of the plurality of X`.
func isPositionalPartitive(phraseLower, bodyLower string) bool {
	words := pystr.Fields(phraseLower)
	if len(words) > 0 && (words[len(words)-1] == "one" || words[len(words)-1] == "ones") {
		words = words[:len(words)-1]
	}
	if len(words) == 0 {
		return false
	}
	for _, w := range words {
		if !positionalPartitiveWords[w] {
			return false
		}
	}
	escaped := regexpQuote(phraseLower)
	for _, m := range rx.MustCompile(`\b` + escaped + `\b`).FindAll(bodyLower) {
		if partitiveOneOf.Match(string([]rune(bodyLower)[m.End():])) {
			return true
		}
	}
	return false
}

// regexpQuote escapes a literal for the regexp2 dialect.
func regexpQuote(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\', '.', '+', '*', '?', '(', ')', '|', '[', ']', '{', '}', '^', '$':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// stemsWithinWindow is Tier 2: every phrase word needs an inflection of itself
// inside one window, and the spec word may differ by at most two characters.
func stemsWithinWindow(phraseWords, phraseStems []string, stemPositions map[string][]stemPos) bool {
	lists := make([][]int, 0, len(phraseWords))
	for i, word := range phraseWords {
		hits := []int{}
		for _, p := range stemPositions[phraseStems[i]] {
			if absInt(len([]rune(p.word))-len([]rune(word))) <= 2 {
				hits = append(hits, p.idx)
			}
		}
		if len(hits) == 0 {
			return false
		}
		lists = append(lists, hits)
	}
	// Smallest range holding one position from every list.
	type cursor struct{ list, idx int }
	cursors := make([]cursor, len(lists))
	high := 0
	for i := range lists {
		if lists[i][0] > high {
			high = lists[i][0]
		}
	}
	for {
		best := -1
		for i := range cursors {
			if best == -1 || lists[i][cursors[i].idx] < lists[best][cursors[best].idx] {
				best = i
			}
		}
		low := lists[best][cursors[best].idx]
		if high-low < windowSize {
			return true
		}
		cursors[best].idx++
		if cursors[best].idx >= len(lists[best]) {
			return false
		}
		next := lists[best][cursors[best].idx]
		if next > high {
			high = next
		}
	}
}

type stemPos struct {
	idx  int
	word string
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// CheckSpecSupport flags claim noun phrases with no support in the description
// text: exact, stemmed-within-window, word-window, then hyphen-variant tiers.
func CheckSpecSupport(claims []patent.Claim, specText string) []patent.UnsupportedTerm {
	specLower := pystr.Lower(specText)
	specWords := pystr.Fields(specLower)
	specStems := make([]string, len(specWords))
	stemPositions := map[string][]stemPos{}
	for i, w := range specWords {
		specStems[i] = stemEnglish(w)
		stemPositions[specStems[i]] = append(stemPositions[specStems[i]], stemPos{i, w})
	}

	specHasHyphen := strings.Contains(specLower, "-")
	specDehyphen := dehyphen(specLower)

	unsupported := []patent.UnsupportedTerm{}
	for _, claim := range claims {
		body := claim.Text
		if tm := claimTransition.Search(claim.Text); tm != nil {
			body = rx.Slice(claim.Text, tm.End(), -1)
		}
		phrases := ExtractNounPhrases(body)
		bodyLower := pystr.Lower(body)

		for _, phrase := range phrases {
			phrase = trimSpecSupportPredicateTail(phrase)
			phraseLower := pystr.Lower(phrase)
			if phraseLower == "" {
				continue
			}
			if phraseLower == "group" && rx.MustCompile(`\bgroup\s+(?:consisting\s+of|of)\b`).Match(bodyLower) {
				continue
			}
			if isPositionalPartitive(phraseLower, bodyLower) {
				continue
			}
			if genericTerms[phraseLower] || boilerplateTerms[phraseLower] {
				continue
			}
			fields := pystr.Fields(phraseLower)
			if len(fields) > 0 && cataphoricLeading[fields[0]] {
				continue
			}
			if len(fields) == 1 && genericTerms[phraseLower] {
				continue
			}

			tiers := []string{"exact"}
			if strings.Contains(specLower, phraseLower) {
				continue
			}

			tiers = append(tiers, "stemmed")
			phraseStems := make([]string, len(fields))
			for i, w := range fields {
				phraseStems[i] = stemEnglish(w)
			}
			if len(phraseStems) > 0 && stemsWithinWindow(fields, phraseStems, stemPositions) {
				continue
			}

			tiers = append(tiers, "word_window")
			if len(fields) >= 2 {
				found := false
				for i := 0; i+len(fields) <= len(specWords); i++ {
					window := map[string]bool{}
					for j := i; j < minInt(len(specWords), i+windowSize); j++ {
						window[specWords[j]] = true
					}
					all := true
					for _, w := range fields {
						if !window[w] {
							all = false
							break
						}
					}
					if all {
						found = true
						break
					}
				}
				if found {
					continue
				}
			}

			if strings.Contains(phraseLower, "-") || specHasHyphen {
				tiers = append(tiers, "hyphen_variant")
				if strings.Contains(specDehyphen, dehyphen(phraseLower)) {
					continue
				}
			}

			unsupported = append(unsupported, patent.UnsupportedTerm{
				ClaimNumber:  claim.ID,
				Phrase:       phrase,
				TiersChecked: tiers,
			})
		}
	}
	return unsupported
}

// dehyphen mirrors claims._dehyphen: hyphens (and Unicode hyphens) become
// spaces so `low-flow` matches `low flow`.
func dehyphen(text string) string {
	out := strings.NewReplacer("-", " ", "\u2010", " ", "\u2011", " ").Replace(text)
	return out
}
