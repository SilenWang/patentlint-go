package analysis

import (
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// Antecedent-basis diagnostic extraction, mirrors
// patentlint.diagnostic_extractors.extract_antecedent_basis. The finding dicts
// are produced by the §112(b) walker; this file only reshapes them for the
// payload, anchoring the excerpt on the FLAGGED reference rather than the first
// mention.

// Context window sizes, picked by the script of the analysed text.
const (
	contextWindowLatin  = 80
	contextWindowJA     = 60
	contextWindowHangul = 45
	contextWindowHan    = 35

	ancestorWindowLatin  = 16
	ancestorWindowJA     = 12
	ancestorWindowHangul = 10
	ancestorWindowHan    = 7

	termMax     = 80
	matchMax    = 120
	preambleMax = 60
	sampleSize  = 5
)

var (
	bodyCrossRefDigits = rx.MustCompile(`\bclaims?\s+(\d+)\b`)
	bodyCrossRefCJK    = rx.MustCompile(`(?:請求項|权利要求|權利要求)\s*(\d+)`)
	nextWordAfterTerm  = rx.MustCompile(`\s*([A-Za-z一-鿿]{1,20})`)
)

// contextWindowFor picks the per-script context window.
func contextWindowFor(text string) int {
	if text == "" {
		return contextWindowLatin
	}
	n := len([]rune(text))
	kana, han, hangul := 0, 0, 0
	for _, r := range text {
		switch {
		case r >= 0x3040 && r <= 0x30FF:
			kana++
		case r >= 0x4E00 && r <= 0x9FFF:
			han++
		case r >= 0xAC00 && r <= 0xD7AF:
			hangul++
		}
	}
	if kana >= 3 {
		return contextWindowJA
	}
	if n > 0 && float64(han)/float64(n) > 0.3 {
		return contextWindowHan
	}
	if n > 0 && float64(hangul)/float64(n) > 0.3 {
		return contextWindowHangul
	}
	return contextWindowLatin
}

func ancestorWindowFor(text string) int {
	switch contextWindowFor(text) {
	case contextWindowJA:
		return ancestorWindowJA
	case contextWindowHangul:
		return ancestorWindowHangul
	case contextWindowHan:
		return ancestorWindowHan
	}
	return ancestorWindowLatin
}

// refSpan returns the walker's own span for the flagged reference when the
// offset is valid.
func refSpan(text, referenceForm string, refOffset contract.Value) (int, int, bool) {
	if text == "" || referenceForm == "" || refOffset == nil {
		return 0, 0, false
	}
	off, ok := refOffset.(int64)
	if !ok || off < 0 {
		return 0, 0, false
	}
	start := int(off)
	runes := []rune(text)
	end := start + len([]rune(referenceForm))
	if end > len(runes) {
		return 0, 0, false
	}
	if pystr.Lower(string(runes[start:end])) != pystr.Lower(referenceForm) {
		return 0, 0, false
	}
	return start, end, true
}

// runeIndexWithin is the rune offset of the last occurrence of sub in s
// (Python str.rfind returns code-point indices; strings.LastIndex returns a
// byte index, which is wrong for multi-byte CJK prefixes).
func runeIndexWithin(s, sub string) int {
	if sub == "" {
		return -1
	}
	byteIdx := pystr.RFind(pystr.Lower(s), pystr.Lower(sub))
	if byteIdx < 0 {
		return -1
	}
	return len([]rune(s[:byteIdx]))
}

// excerptAroundReference anchors the trail on the flagged reference.
func excerptAroundReference(text, term, referenceForm string, refOffset contract.Value) (beforeCtx, afterCtx contract.Value, offset contract.Value) {
	if text == "" || term == "" {
		return nil, nil, nil
	}
	runes := []rune(text)
	idx := -1
	if start, _, ok := refSpan(text, referenceForm, refOffset); ok {
		inner := runeIndexWithin(referenceForm, term)
		if inner < 0 {
			inner = maxInt(0, len([]rune(referenceForm))-len([]rune(term)))
		}
		idx = start + inner
	} else if referenceForm != "" {
		refIdx := pystr.Find(pystr.Lower(text), pystr.Lower(referenceForm))
		if refIdx >= 0 {
			refIdx = len([]rune(text[:refIdx]))
			inner := runeIndexWithin(referenceForm, term)
			if inner < 0 {
				inner = maxInt(0, len([]rune(referenceForm))-len([]rune(term)))
			}
			idx = refIdx + inner
		}
	}
	if idx < 0 {
		last := pystr.RFind(pystr.Lower(text), pystr.Lower(term))
		if last < 0 {
			return nil, nil, nil
		}
		idx = len([]rune(text[:last]))
	}
	window := contextWindowFor(text)
	start := maxInt(0, idx-window)
	if start < idx {
		beforeCtx = string(runes[start:idx])
	}
	end := minInt(len(runes), idx+len([]rune(term)))
	if end+window > end && end < len(runes) {
		afterCtx = string(runes[end:minInt(len(runes), end+window)])
	}
	return beforeCtx, afterCtx, int64(idx)
}

func excerptAround(text, target string, before, after int, caseInsensitive bool) (contract.Value, contract.Value, contract.Value) {
	if text == "" || target == "" {
		return nil, nil, nil
	}
	runes := []rune(text)
	idx := -1
	if caseInsensitive {
		idx = pystr.Find(pystr.Lower(text), pystr.Lower(target))
	} else {
		idx = pystr.Find(text, target)
	}
	if idx < 0 {
		return nil, nil, nil
	}
	idx = len([]rune(text[:idx]))
	var beforeCtx, afterCtx contract.Value
	if idx-before >= 0 {
		beforeCtx = string(runes[maxInt(0, idx-before):idx])
	}
	end := idx + len([]rune(target))
	if end < len(runes) {
		afterCtx = string(runes[end:minInt(len(runes), end+after)])
	}
	return beforeCtx, afterCtx, int64(idx)
}

// findingMap reads a field from a walker finding dict.
func findingMap(m *contract.OrderedMap, key string) (contract.Value, bool) {
	if m == nil {
		return nil, false
	}
	for i, k := range m.Keys {
		if k == key {
			return m.Vals[i], true
		}
	}
	return nil, false
}

func findingString(m *contract.OrderedMap, key string) string {
	v, ok := findingMap(m, key)
	if !ok {
		return ""
	}
	s, _ := v.(string)
	return s
}

func truncateValue(s string, n int) contract.Value {
	if s == "" {
		return nil
	}
	return runePrefix(s, n)
}

// ExtractAntecedentBasis builds the §112(b) diagnostics payload.
func ExtractAntecedentBasis(findings []*contract.OrderedMap, totalClaims int) *contract.OrderedMap {
	if len(findings) == 0 {
		return &contract.OrderedMap{}
	}
	sample := findings
	if len(sample) > sampleSize {
		sample = sample[:sampleSize]
	}

	bodyCrossRefs := map[int64][]contract.Value{}
	for _, f := range findings {
		v, ok := findingMap(f, "claim_id")
		if !ok {
			continue
		}
		cid, _ := v.(int64)
		if _, seen := bodyCrossRefs[cid]; seen {
			continue
		}
		ct := findingString(f, "claim_text")
		refs := map[int]bool{}
		for _, m := range bodyCrossRefDigits.FindAll(ct) {
			n := atoiStr(m.Group(1))
			refs[n] = true
		}
		for _, m := range bodyCrossRefCJK.FindAll(ct) {
			n := atoiStr(m.Group(1))
			refs[n] = true
		}
		list := []int{}
		for r := range refs {
			if int64(r) != cid {
				list = append(list, r)
			}
		}
		sortInts(list)
		vals := make([]contract.Value, 0, minInt(len(list), 10))
		for i, r := range list {
			if i >= 10 {
				break
			}
			vals = append(vals, int64(r))
		}
		bodyCrossRefs[cid] = vals
	}

	outFindings := make([]contract.Value, 0, len(sample))
	for _, f := range sample {
		term := findingString(f, "term")
		claimText := findingString(f, "claim_text")
		refForm := findingString(f, "reference_form")
		refOffset, _ := findingMap(f, "reference_offset")
		before, after, offset := excerptAroundReference(claimText, term, refForm, refOffset)

		runes := []rune(claimText)
		var npBoundary contract.Value
		if offset != nil {
			endPos := int(offset.(int64)) + len([]rune(term))
			if endPos >= 0 && endPos < len(runes) {
				npBoundary = string(runes[endPos])
			}
		}
		var refMarkerBefore contract.Value
		if offset != nil && offset.(int64) > 0 {
			off := int(offset.(int64))
			for _, marker := range []string{"所述", "前述", "該等", "該些", "該", "said ", "the "} {
				start := off - len([]rune(marker))
				if start >= 0 && strings.HasSuffix(pystr.Lower(string(runes[start:off])), pystr.Lower(marker)) {
					refMarkerBefore = strings.TrimSpace(marker)
					break
				}
			}
		}
		var nextWord contract.Value
		if offset != nil {
			endPos := int(offset.(int64)) + len([]rune(term))
			if endPos < len(runes) {
				tail := string(runes[endPos:minInt(len(runes), endPos+32)])
				if m := nextWordAfterTerm.Search(tail); m != nil {
					nextWord = m.Group(1)
				}
			}
		}

		// Same-claim earlier-introduction signal.
		termEarlier := false
		refPos := -1
		if term != "" && claimText != "" {
			haystack := pystr.Lower(claimText)
			if start, _, ok := refSpan(claimText, refForm, refOffset); ok {
				refPos = start
			} else if refForm != "" {
				if p := pystr.Find(haystack, pystr.Lower(refForm)); p >= 0 {
					refPos = len([]rune(claimText[:p]))
				}
			}
			if refPos < 0 {
				if p := pystr.RFind(haystack, pystr.Lower(term)); p >= 0 {
					refPos = len([]rune(claimText[:p]))
				}
			}
			if refPos > 0 {
				termEarlier = strings.Contains(pystr.Lower(string(runes[:refPos])), pystr.Lower(term))
			}
		}

		var introMarker contract.Value
		var introCtxBefore, introCtxAfter, introOffset contract.Value
		if termEarlier && claimText != "" {
			earlyIdx := pystr.Find(pystr.Lower(claimText), pystr.Lower(term))
			if earlyIdx >= 0 {
				earlyRuneIdx := len([]rune(claimText[:earlyIdx]))
				limit := len(runes)
				if refPos > 0 {
					limit = refPos
				}
				if earlyRuneIdx >= 0 && earlyRuneIdx < limit {
					w := ancestorWindowFor(claimText)
					if earlyRuneIdx-w >= 0 && earlyRuneIdx > 0 {
						introCtxBefore = string(runes[maxInt(0, earlyRuneIdx-w):earlyRuneIdx])
					}
					eEnd := earlyRuneIdx + len([]rune(term))
					if eEnd < len(runes) {
						introCtxAfter = string(runes[eEnd:minInt(len(runes), eEnd+w)])
					}
					introOffset = int64(earlyRuneIdx)
					introMarker = "article_less"
					for _, mk := range []string{"所述", "前述", "該等", "該些", "該", "said ", "the "} {
						s := earlyRuneIdx - len([]rune(mk))
						if s >= 0 && strings.HasSuffix(pystr.Lower(string(runes[s:earlyRuneIdx])), pystr.Lower(mk)) {
							introMarker = strings.TrimSpace(mk)
							break
						}
					}
				}
			}
		}

		suggested, hasSuggested := findingMap(f, "suggested_match")
		var didYouMean, didYouMeanClaimID, didYouMeanSource contract.Value
		if hasSuggested && suggested != nil {
			if om, ok := suggested.(*contract.OrderedMap); ok {
				if v, ok := findingMap(om, "term"); ok {
					didYouMean = truncateValue(asString(v), termMax)
				}
				if v, ok := findingMap(om, "claim_id"); ok {
					didYouMeanClaimID = v
				}
				if v, ok := findingMap(om, "source"); ok {
					didYouMeanSource = truncateValue(asString(v), 40)
				}
			}
		}
		var category contract.Value
		if v, ok := findingMap(f, "category"); ok {
			category = truncateValue(asString(v), 40)
		}

		var cidVal contract.Value
		if v, ok := findingMap(f, "claim_id"); ok {
			cidVal = v
		}
		claimRefs := bodyCrossRefs[asInt64(cidVal)]

		out := Obj(
			V("claim_id", cidVal),
			V("term", truncateValue(term, termMax)),
			V("reference_form", truncateValue(refForm, 40)),
			V("did_you_mean", didYouMean),
			V("did_you_mean_claim_id", didYouMeanClaimID),
			V("np_boundary_char", npBoundary),
			V("next_word_after_term", nextWord),
			I("term_word_count", len(pystr.Fields(term))),
			B("term_earlier_in_claim", termEarlier),
			V("intro_candidate_marker", introMarker),
			V("intro_candidate_offset", introOffset),
			V("intro_candidate_context_before", introCtxBefore),
			V("intro_candidate_context_after", introCtxAfter),
			V("ref_marker_before", refMarkerBefore),
			V("body_cross_refs", claimRefs),
			V("did_you_mean_source", didYouMeanSource),
			V("category", category),
			V("char_offset", offset),
			V("context_before", before),
			V("context_after", after),
			I("claim_text_charlen", len([]rune(claimText))),
		)
		if v, ok := findingMap(f, "term_in_symbol_table"); ok {
			out.Set("term_in_symbol_table", v)
		}

		if anc, ok := findingMap(f, "ancestor_claim_ids"); ok {
			ancText := findingString(f, "ancestor_match_text")
			var ancBefore, ancAfter, ancOffset contract.Value
			if ancText != "" {
				w := ancestorWindowFor(ancText)
				ancBefore, ancAfter, ancOffset = excerptAround(ancText, term, w, w, true)
			}
			out.Set("ancestor_claim_ids", anc)
			out.Set("term_in_ancestor_text", ancText != "")
			if v, ok := findingMap(f, "ancestor_match_claim_id"); ok {
				out.Set("ancestor_match_claim_id", v)
			} else {
				out.Set("ancestor_match_claim_id", nil)
			}
			out.Set("ancestor_char_offset", ancOffset)
			out.Set("ancestor_context_before", ancBefore)
			out.Set("ancestor_context_after", ancAfter)
		}
		outFindings = append(outFindings, out)
	}

	claimIDs := map[int64]bool{}
	for _, f := range findings {
		if v, ok := findingMap(f, "claim_id"); ok {
			if id, ok := v.(int64); ok {
				claimIDs[id] = true
			}
		}
	}
	return Obj(
		I("issue_count", len(findings)),
		I("claim_count", len(claimIDs)),
		I("total_claims", totalClaims),
		V("findings", outFindings),
	)
}

func asString(v contract.Value) string {
	s, _ := v.(string)
	return s
}

func asInt64(v contract.Value) int64 {
	n, _ := v.(int64)
	return n
}

func atoiStr(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	return n
}

func sortInts(xs []int) {
	for i := 1; i < len(xs); i++ {
		for j := i; j > 0 && xs[j] < xs[j-1]; j-- {
			xs[j], xs[j-1] = xs[j-1], xs[j]
		}
	}
}
