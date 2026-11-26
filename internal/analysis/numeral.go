package analysis

import (
	"sort"
	"strconv"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// Reference-numeral consistency (D1), mirrors patentlint.analysis.specification
// .check_numeral_consistency: the same numeral must not label two different
// elements (MPEP § 608.01(g)). Same element with different numerals is legal
// and deliberately not flagged.
//
// Scope note: the oracle's D1 carries a large precision layer (outlier pruning,
// denylists, Latin-prefix designators, unit/decade filters) tuned against a real
// 705-draft corpus. This port keeps the structure - canonical name per numeral,
// outliers flagged when they share no content word - and the pure-digit
// extraction path with the year/unit/keyword filters. Conflicts it reports use
// the same message keys and payload shape; the pruning heuristics are the
// declared gap until the S2 corpus fixtures land (see docs/s2-status.md).

var (
	refnumAfterNoun = rx.MustCompile(
		`(?<![.\d])(?:(?:the|a|an|said|each|first|second|third|fourth|fifth)\s+)?`+
			`((?:[a-z]{2,15}\s+){0,3}[a-z]{2,15})\s+(\d{2,4}[a-z]?)`+
			`(?![\dA-Za-z])(?!\.\d)(?![%％°])(?!\([\dN])(?!\s*:)`,
		rx.IgnoreCase)

	refnumParens = rx.MustCompile(`((?:[a-z]{2,15}\s+){0,3}[a-z]{2,15})\s*\((\d{2,4}[a-z]?)\)`, rx.IgnoreCase)

	unitSuffix = rx.MustCompile(`^\s*(?:mmHg|mmH2O|µm|um|μm|nm|pm|fm|Å|angstrom|mm|cm|dm|km|m|in|ft|yd|mil|mile|miles|` +
		`days?|hours?|minutes?|seconds?|hr|hrs|min|mins|sec|secs|ms|µs|μs|us|ns|ps|fs|s|` +
		`kHz|MHz|GHz|THz|Hz|kV|mV|µV|μV|V|kA|mA|µA|μA|A|` +
		`kg|mg|µg|μg|g|lb|lbs|oz|W|kW|MW|GW|mW|J|kJ|MJ|` +
		`Pa|kPa|MPa|GPa|bar|psi|rpm|ppm|ppb|phr|wt|vol|%|°|°C|K|mol|mM|µM|μM|nM|pM|M)\b`)
)

var refnumExcludeKeywords = map[string]bool{
	"claim": true, "claims": true, "fig": true, "figs": true, "figure": true, "figures": true,
	"paragraph": true, "step": true, "table": true, "example": true, "embodiment": true,
	"equation": true, "patent": true, "no": true, "number": true, "page": true, "version": true,
	"vol": true, "chapter": true, "section": true, "part": true, "item": true,
	"approximately": true, "about": true, "phr": true, "wt": true,
	"ppm": true, "ppb": true, "rpm": true, "psi": true, "bar": true,
	"than": true, "over": true, "under": true, "exceed": true, "exceeds": true,
}

var d1LeadingFunctionWords = map[string]bool{
	"the": true, "a": true, "an": true, "said": true, "each": true, "of": true,
	"to": true, "in": true, "on": true, "at": true, "for": true, "with": true,
	"by": true, "from": true, "and": true, "or": true, "is": true, "are": true,
	"includes": true, "including": true, "comprises": true, "comprising": true,
	"has": true, "having": true, "least": true, "one": true,
	"plurality": true, "plural": true, "first": true, "second": true,
	"third": true, "fourth": true, "fifth": true, "sixth": true, "seventh": true,
	"eighth": true, "ninth": true, "tenth": true, "another": true, "other": true,
}

var d1OrdinalWords = map[string]bool{
	"first": true, "second": true, "third": true, "fourth": true, "fifth": true,
	"sixth": true, "seventh": true, "eighth": true, "ninth": true, "tenth": true,
}

// numeralPair is one (numeral, element-name) observation.
type numeralPair struct {
	Numeral string
	Name    string
}

func isYear(s string) bool {
	if len(s) != 4 {
		return false
	}
	if !(strings.HasPrefix(s, "19") || strings.HasPrefix(s, "20")) {
		return false
	}
	_, err := strconv.Atoi(s)
	return err == nil
}

func d1HeadNoun(phrase string) (string, string) {
	words := pystr.Fields(pystr.Lower(phrase))
	hasPlurality := false
	for _, w := range words {
		if w == "plurality" {
			hasPlurality = true
		}
	}
	lastArticle := -1
	for i, w := range words {
		switch w {
		case "the", "a", "an", "said":
			lastArticle = i
		}
	}
	if lastArticle >= 0 && lastArticle < len(words)-1 {
		words = words[lastArticle+1:]
	}
	for len(words) > 0 && d1LeadingFunctionWords[words[0]] && !d1OrdinalWords[words[0]] {
		words = words[1:]
	}
	ordinal := ""
	if len(words) > 0 && d1OrdinalWords[words[0]] {
		ordinal = words[0]
		words = words[1:]
	}
	for len(words) > 0 && d1LeadingFunctionWords[words[0]] && !d1OrdinalWords[words[0]] {
		words = words[1:]
	}
	for len(words) > 0 && d1LeadingFunctionWords[words[len(words)-1]] {
		words = words[:len(words)-1]
	}
	if len(words) == 0 {
		return ordinal, ""
	}
	if len(words) == 1 && len(words[0]) < 2 {
		return ordinal, ""
	}
	if hasPlurality {
		words[len(words)-1] = singularize(words[len(words)-1])
	}
	return ordinal, strings.Join(words, " ")
}

func singularize(word string) string {
	if len(word) <= 3 || strings.HasSuffix(word, "ss") {
		return word
	}
	if strings.HasSuffix(word, "ies") {
		return word[:len(word)-3] + "y"
	}
	for _, suf := range []string{"ses", "xes", "zes", "ches", "shes"} {
		if strings.HasSuffix(word, suf) {
			return word[:len(word)-2]
		}
	}
	if strings.HasSuffix(word, "s") {
		return word[:len(word)-1]
	}
	return word
}

// ExtractNumeralNamePairs returns every (numeral, head-noun) observation.
func ExtractNumeralNamePairs(specText string) []numeralPair {
	pairs := []numeralPair{}
	runes := []rune(specText)
	seen := map[string]bool{}
	for _, re := range []*rx.Regex{refnumAfterNoun, refnumParens} {
		for _, m := range re.FindAll(specText) {
			noun := pystr.Lower(pystr.Strip(m.Group(1)))
			numStr := m.Group(2)
			if isYear(numStr) {
				continue
			}
			skip := false
			for _, w := range pystr.Fields(noun) {
				if refnumExcludeKeywords[w] {
					skip = true
					break
				}
			}
			if skip {
				continue
			}
			afterEnd := minInt(len(runes), m.End()+12)
			if m.End() <= len(runes) && unitSuffix.Match(string(runes[m.End():afterEnd])) {
				continue
			}
			beforeStart := maxInt(0, m.Start()-2)
			if strings.Contains(string(runes[beforeStart:m.Start()]), "[") {
				continue
			}
			digits := ""
			for _, r := range numStr {
				if r >= '0' && r <= '9' {
					digits += string(r)
				} else {
					break
				}
			}
			canonical := numStr
			if digits != "" {
				n, _ := strconv.Atoi(digits)
				canonical = strconv.Itoa(n) + numStr[len(digits):]
			}
			key := canonical + "\x00" + itoa(m.Start())
			if seen[key] {
				continue
			}
			seen[key] = true
			ordinal, head := d1HeadNoun(noun)
			if head == "" {
				continue
			}
			name := head
			if ordinal != "" {
				name = ordinal + "|" + head
			}
			pairs = append(pairs, numeralPair{Numeral: canonical, Name: name})
		}
	}
	return pairs
}

type d1Conflict struct {
	Numeral        string
	Canonical      string
	CanonicalCount int
	Outliers       []d1Outlier
}

type d1Outlier struct {
	Name  string
	Count int
}

func contentWords(name string) map[string]bool {
	out := map[string]bool{}
	for _, w := range pystr.Fields(pystr.Lower(name)) {
		if d1LeadingFunctionWords[w] {
			continue
		}
		if _, err := strconv.Atoi(w); err == nil {
			continue
		}
		out[w] = true
	}
	return out
}

func namesFormRealConflict(a, b string) bool {
	if a == b {
		return false
	}
	wa, wb := contentWords(a), contentWords(b)
	if len(wa) == 0 || len(wb) == 0 {
		return false
	}
	shared := false
	for w := range wa {
		if wb[w] {
			shared = true
			break
		}
	}
	return !shared
}

func detectD1Conflicts(pairs []numeralPair) []d1Conflict {
	byNumeral := map[string]map[string]int{}
	order := []string{}
	for _, p := range pairs {
		if byNumeral[p.Numeral] == nil {
			byNumeral[p.Numeral] = map[string]int{}
			order = append(order, p.Numeral)
		}
		byNumeral[p.Numeral][p.Name]++
	}
	conflicts := []d1Conflict{}
	for _, numeral := range order {
		counts := byNumeral[numeral]
		canonical, canonicalCount := "", 0
		for name, n := range counts {
			if n > canonicalCount || (n == canonicalCount && name < canonical) {
				canonical, canonicalCount = name, n
			}
		}
		if canonicalCount < 3 {
			continue
		}
		outliers := []d1Outlier{}
		for name, n := range counts {
			if name == canonical {
				continue
			}
			if !namesFormRealConflict(name, canonical) {
				continue
			}
			outliers = append(outliers, d1Outlier{Name: name, Count: n})
		}
		if len(outliers) == 0 {
			continue
		}
		sort.Slice(outliers, func(i, j int) bool {
			if outliers[i].Count != outliers[j].Count {
				return outliers[i].Count > outliers[j].Count
			}
			return outliers[i].Name < outliers[j].Name
		})
		conflicts = append(conflicts, d1Conflict{
			Numeral:        numeral,
			Canonical:      canonical,
			CanonicalCount: canonicalCount,
			Outliers:       outliers,
		})
	}
	return conflicts
}

func displayD1Name(keyed string) string {
	if idx := strings.Index(keyed, "|"); idx >= 0 {
		return keyed[idx+1:]
	}
	return keyed
}

func inlineConflict(c d1Conflict) string {
	parts := make([]string, 0, len(c.Outliers))
	for _, o := range c.Outliers {
		parts = append(parts, displayD1Name(o.Name)+" ("+itoa(o.Count)+"×)")
	}
	return "#" + c.Numeral + ": " + displayD1Name(c.Canonical) + " (" + itoa(c.CanonicalCount) +
		"×) vs " + strings.Join(parts, ", ")
}

// CheckNumeralConsistency is the D1 check.
func CheckNumeralConsistency(specText string) []contract.CheckItem {
	const reference = "MPEP § 608.01(g)"
	pass := func(message string) []contract.CheckItem {
		return []contract.CheckItem{NewCheck("pass", message, "check.spec.numeralConsistency.pass").
			Reference(reference).Item()}
	}
	if specText == "" {
		return pass("Reference numerals are consistent (no spec text).")
	}
	pairs := ExtractNumeralNamePairs(specText)
	if len(pairs) == 0 {
		return pass("No reference numerals detected.")
	}
	conflicts := detectD1Conflicts(pairs)
	if len(conflicts) == 0 {
		return pass("Reference numerals are consistent across the specification.")
	}

	sample := conflicts
	if len(sample) > 8 {
		sample = sample[:8]
	}
	findings := make([]contract.Value, 0, len(sample))
	for _, c := range sample {
		outliers := make([]contract.Value, 0, len(c.Outliers))
		for _, o := range c.Outliers {
			outliers = append(outliers, Obj(
				S("name", displayD1Name(o.Name)),
				I("count", o.Count),
				S("confidence", "fix"),
			))
		}
		findings = append(findings, Obj(
			S("numeral", c.Numeral),
			S("canonical", displayD1Name(c.Canonical)),
			I("canonical_count", c.CanonicalCount),
			V("outliers", outliers),
			S("case", "element"),
			S("confidence", "fix"),
		))
	}
	inlineParts := make([]string, 0, 3)
	for i, c := range conflicts {
		if i >= 3 {
			break
		}
		inlineParts = append(inlineParts, inlineConflict(c))
	}
	inline := strings.Join(inlineParts, "; ")
	if len(conflicts) > 3 {
		inline += " (+" + itoa(len(conflicts)-3) + " more)"
	}
	extra := len(conflicts) - 8
	if extra < 0 {
		extra = 0
	}
	return []contract.CheckItem{NewCheck("verify",
		itoa(len(conflicts))+" reference numeral(s) with possibly inconsistent naming - please review. Examples: "+inline,
		"check.spec.numeralConsistency.verify").
		DetailsKey("details.numeralConsistency").
		Params(Obj(
			I("count", len(conflicts)),
			V("findings", findings),
			I("extra", extra),
			S("inline_summary", inline),
		)).
		Reference(reference).
		Diag(Obj(
			I("conflict_count", len(conflicts)),
			I("instance_collisions", 0),
			I("element_collisions", len(conflicts)),
			V("samples", findings),
		)).Item()}
}
