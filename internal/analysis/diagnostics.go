package analysis

import (
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/patent"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// PhraseItem is one parsed flagged-phrase entry: the location (paragraph or
// claim number), the matched token and the display kind.
type PhraseItem struct {
	Location int
	Token    string
	Kind     string
}

// formattedPhraseRe parses the `[N] → "word"\n              ` shape produced by
// the wording detectors.
var formattedPhraseRe = rx.MustCompile(`\[(\d+)\]\s+→\s+"([^"]+)"`)

// ParseFormattedPhrases parses detector output into structured items,
// de-duplicating (location, token-lowercase) pairs while preserving
// first-seen order.
func ParseFormattedPhrases(formatted, kind string) []PhraseItem {
	items := []PhraseItem{}
	if formatted == "" {
		return items
	}
	seen := map[string]bool{}
	for _, m := range formattedPhraseRe.FindAll(formatted) {
		loc := 0
		for _, r := range m.Group(1) {
			loc = loc*10 + int(r-'0')
		}
		token := m.Group(2)
		key := itoa(loc) + "\x00" + strings.ToLower(token)
		if seen[key] {
			continue
		}
		seen[key] = true
		items = append(items, PhraseItem{Location: loc, Token: token, Kind: kind})
	}
	return items
}

// PhraseItemsMap builds details_params.flagged_phrases as
// {"items": [{location, token, kind}, ...]}.
func PhraseItemsMap(items []PhraseItem) *contract.OrderedMap {
	children := make([]contract.Value, 0, len(items))
	for _, it := range items {
		children = append(children, Obj(
			I("location", it.Location),
			S("token", it.Token),
			S("kind", it.Kind),
		))
	}
	return Obj(V("items", children))
}

// PhraseSamples builds diagnostics.flagged_phrases_sample entries.
func PhraseSamples(items []PhraseItem, limit int) contract.Value {
	if len(items) == 0 {
		return nil
	}
	out := make([]contract.Value, 0, limit)
	for i, it := range items {
		if i >= limit {
			break
		}
		out = append(out, Obj(
			I("location", it.Location),
			S("token", runePrefix(it.Token, 80)),
			S("kind", it.Kind),
		))
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ExtractSpecSupport mirrors diagnostic_extractors.extract_spec_support.
func ExtractSpecSupport(terms []patent.UnsupportedTerm, totalClaims int) *contract.OrderedMap {
	if len(terms) == 0 {
		return &contract.OrderedMap{}
	}
	sample := terms
	if len(sample) > 5 {
		sample = sample[:5]
	}
	findings := make([]contract.Value, 0, len(sample))
	for _, ut := range sample {
		phrase := ut.Phrase
		firstChars := runePrefix(phrase, 2)
		lastChar := ""
		if r := []rune(phrase); len(r) > 0 {
			lastChar = string(r[len(r)-1])
		}
		hasLeading := false
		for _, m := range []string{"所述", "前述", "該等", "該些", "該", "said ", "the "} {
			if strings.HasPrefix(phrase, m) {
				hasLeading = true
				break
			}
		}
		var crossRef contract.Value
		if ut.CrossRef != "" {
			crossRef = ut.CrossRef
		}
		findings = append(findings, Obj(
			V("claim_id", int64(ut.ClaimNumber)),
			V("phrase", nilIfEmptyString(runePrefix(phrase, 80))),
			V("tiers_checked", Strs(ut.TiersChecked)),
			V("cross_ref", crossRef),
			I("phrase_charlen", len([]rune(phrase))),
			V("phrase_first_chars", nilIfEmptyString(firstChars)),
			V("phrase_last_char", nilIfEmptyString(lastChar)),
			B("has_leading_ref_marker", hasLeading),
		))
	}
	claimIDs := map[int]bool{}
	for _, ut := range terms {
		claimIDs[ut.ClaimNumber] = true
	}
	return Obj(
		I("issue_count", len(terms)),
		I("claim_count", len(claimIDs)),
		I("total_claims", totalClaims),
		V("spec_paragraph_count", nil),
		V("findings", findings),
	)
}

func nilIfEmptyString(s string) contract.Value {
	if s == "" {
		return nil
	}
	return s
}
