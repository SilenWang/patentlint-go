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
// .check_numeral_consistency: MPEP § 608.01(g) / Rule 43(7) EPC - the same
// reference numeral must not label two different elements. Same element with
// different numerals is legal and deliberately not flagged.
//
// Severity is the oracle's advisory re-tier: conflicts are surfaced as a single
// "verify" item with zero grade impact, every conflict visible.
//
// Declared gap: the oracle's `_merge_suffix_clusters_us` union-find naming
// cluster and `_prune_fn_safe_outliers` substring pruning are approximated by
// the simpler rules below (suffix-merge on the shortest representative and
// ordinal/substring pruning for single-occurrence outliers). Both only ever
// REMOVE false positives in the oracle, so the residual difference is in the
// direction of extra findings, never silently hidden ones.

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

var (
	// Latin-prefix designators (LD1, HD2, R1, IC3, Q1a).
	refnumLatinPrefix = rx.MustCompile(
		`(?:(?:the|a|an|said|each|first|second|third|fourth|fifth)\s+)?`+
			`((?:[a-z]{2,15}\s+){0,3}[a-z]{2,15})\s+([A-Z]{1,4}\d{1,4}[a-z]?)`+
			`(?![\dA-Za-z])`,
		rx.IgnoreCase)
	refnumLatinParen = rx.MustCompile(
		`((?:[a-z]{2,15}\s+){0,3}[a-z]{2,15})\s*\(([A-Z]{1,4}\d{1,4}[a-z]?)\)`,
		rx.IgnoreCase)

	numeralExact = rx.MustCompile(`(?<!\d)`)
)

// latinPrefixDenylist mirrors the oracle's _LATIN_PREFIX_DENYLIST families that
// appear in ordinary technical prose rather than as reference designators.
var latinPrefixDenylist = map[string]bool{
	"B2B": true, "B2C": true, "V02": true, "P2P": true, "CDMA": true,
	"CO2": true, "H2O": true, "O2": true, "N2": true, "MP3": true, "MP4": true,
	"HTTP": true, "HTTPS": true, "TCP": true, "UDP": true, "USB": true,
	"RAM": true, "ROM": true, "CPU": true, "GPU": true, "JPEG": true, "PNG": true,
	"CD3": true, "CD8": true, "CD28": true, "CLDN18": true, "IGG4": true,
	"IL7R": true, "TNF": true, "IFN": true, "HBA1C": true,
}

// d1ContentStopwords carry no element-name meaning for conflict comparison.
var d1ContentStopwords = map[string]bool{
	"the": true, "of": true, "and": true, "or": true, "but": true,
	"with": true, "without": true, "for": true, "from": true, "into": true,
	"onto": true, "upon": true, "a": true, "an": true, "to": true,
	"in": true, "on": true, "at": true, "by": true, "as": true,
	"is": true, "are": true, "said": true, "each": true, "this": true, "that": true,
}

// d1ClauseWords are clause markers: a captured "name" containing one is a
// sentence fragment, not an element name.
var d1ClauseWords = map[string]bool{
	"is": true, "are": true, "was": true, "were": true, "not": true,
	"that": true, "which": true, "wherein": true, "when": true, "while": true,
}

// d1NonNounVerbHeads are curated verb heads that can never name an element.
var d1NonNounVerbHeads = map[string]bool{
	"comprises": true, "includes": true, "contains": true, "provides": true,
	"defines": true, "forms": true, "extends": true, "exceeds": true,
	"corresponds": true, "relates": true, "supports": true, "enables": true,
	"allows": true, "causes": true, "maintains": true, "controls": true,
	"presents": true, "constitutes": true, "flows": true, "uses": true,
	"meets": true, "reaches": true, "satisfies": true, "crosses": true,
}

// numeralPair is one (numeral, ordinal-keyed name) observation.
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

// d1HeadNoun splits an ordinal prefix from the head noun.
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

// ExtractNumeralNamePairs returns every (numeral, ordinal-keyed name) pair.
func ExtractNumeralNamePairs(specText string) []numeralPair {
	pairs := []numeralPair{}
	runes := []rune(specText)
	seen := map[string]bool{}

	collect := func(re *rx.Regex, latin bool) {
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

			canonical := numStr
			if latin {
				upper := strings.ToUpper(numStr)
				prefix := strings.TrimRight(upper, "0123456789abcdefghijklmnopqrstuvwxyz")
				if latinPrefixDenylist[prefix] || latinPrefixDenylist[upper] {
					continue
				}
				canonical = upper
			} else {
				digits := ""
				for _, r := range numStr {
					if r >= '0' && r <= '9' {
						digits += string(r)
					} else {
						break
					}
				}
				if len(strings.TrimRight(numStr, "'\u2032")) >= 5 {
					continue
				}
				if digits != "" {
					n, _ := strconv.Atoi(digits)
					canonical = strconv.Itoa(n) + numStr[len(digits):]
				}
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
			if !isPlausibleElementName(name) {
				continue
			}
			pairs = append(pairs, numeralPair{Numeral: canonical, Name: name})
		}
	}
	collect(refnumAfterNoun, false)
	collect(refnumParens, false)
	collect(refnumLatinPrefix, true)
	collect(refnumLatinParen, true)
	return pairs
}

func splitOrdinalKey(keyed string) (string, string) {
	if idx := strings.Index(keyed, "|"); idx >= 0 {
		return keyed[:idx], keyed[idx+1:]
	}
	return "", keyed
}

func isLatinPrefix(num string) bool {
	return num != "" && !isAllDigits(string(num[0]))
}

// contentWords returns the distinguishing word set, with plural variants added.
func contentWords(name string) map[string]bool {
	out := map[string]bool{}
	for _, w := range pystr.Fields(pystr.Lower(name)) {
		if len([]rune(w)) <= 2 || d1ContentStopwords[w] {
			continue
		}
		out[w] = true
		if len(w) >= 6 && strings.HasSuffix(w, "ies") {
			out[w[:len(w)-3]+"y"] = true
		}
		if len(w) >= 6 && strings.HasSuffix(w, "es") {
			out[w[:len(w)-2]] = true
		}
		if len(w) >= 5 && strings.HasSuffix(w, "s") &&
			!strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us") &&
			!strings.HasSuffix(w, "is") && !strings.HasSuffix(w, "ies") {
			out[w[:len(w)-1]] = true
		}
	}
	return out
}

// d1HeadIsNonNoun reports a tail token that can never head an element name.
func d1HeadIsNonNoun(word string) bool {
	w := pystr.StripChars(pystr.Lower(word), ".,;:")
	if adverbStops[w] || verbStops[w] || ingVerbOnly[w] || d1NonNounVerbHeads[w] {
		return true
	}
	if strings.HasSuffix(w, "ed") && len(w) >= 4 && !edNouns[w] {
		return true
	}
	if strings.HasSuffix(w, "ly") && len(w) >= 5 && !lyNounAllowlist[w] {
		return true
	}
	return false
}

// isPlausibleElementName rejects clause fragments and verb-headed captures.
func isPlausibleElementName(keyedName string) bool {
	_, head := splitOrdinalKey(keyedName)
	words := pystr.Fields(head)
	if len(words) == 0 {
		return false
	}
	if d1HeadIsNonNoun(words[len(words)-1]) {
		return false
	}
	for _, w := range words {
		if d1ClauseWords[pystr.StripChars(pystr.Lower(w), ".,;:")] {
			return false
		}
	}
	return true
}

func displayD1Name(keyed string) string {
	ordinal, head := splitOrdinalKey(keyed)
	if ordinal != "" {
		return ordinal + " " + head
	}
	return head
}

// mergeSuffixClusters collapses un-stripped leading-subject variants onto the
// shortest surface form (the oracle's union-find does the same, with a wider
// suffix test).
func mergeSuffixClusters(counts map[string]int) map[string]int {
	names := make([]string, 0, len(counts))
	for name := range counts {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		li := len([]rune(displayD1Name(names[i])))
		lj := len([]rune(displayD1Name(names[j])))
		if li != lj {
			return li < lj
		}
		return names[i] < names[j]
	})
	out := map[string]int{}
	for _, name := range names {
		representative := name
		for _, shorter := range names {
			if shorter == name {
				break
			}
			shortSurface := displayD1Name(shorter)
			longSurface := displayD1Name(name)
			if len(pystr.Fields(shortSurface)) < 2 {
				continue
			}
			if strings.HasSuffix(longSurface, " "+shortSurface) || strings.HasSuffix(longSurface, "-"+shortSurface) {
				representative = shorter
				break
			}
		}
		out[representative] += counts[name]
	}
	return out
}

// pruneFNSafeOutliers drops single-occurrence ordinal variants and substring
// fragments of the canonical name.
func pruneFNSafeOutliers(records []d1Outlier, canonicalName string) []d1Outlier {
	norm := func(keyed string) string {
		_, head := splitOrdinalKey(keyed)
		return strings.ReplaceAll(pystr.Lower(head), " ", "")
	}
	cn := norm(canonicalName)
	kept := []d1Outlier{}
	for _, o := range records {
		if o.Count == 1 && cn != "" {
			on := norm(o.Name)
			if on != "" {
				if on == cn && o.Name != canonicalName {
					continue
				}
				if on != cn && (strings.Contains(cn, on) || strings.Contains(on, cn)) {
					continue
				}
			}
		}
		kept = append(kept, o)
	}
	return kept
}

func isParentNameBleed(num, outlierName string, dominant map[string]string) bool {
	if num == "" || isAllDigits(string(num[0])) {
		return false
	}
	for parent, dom := range dominant {
		if parent != num && len(parent) >= 2 && strings.HasPrefix(num, parent) && dom == outlierName {
			return true
		}
	}
	return false
}

type d1Outlier struct {
	Name       string
	Count      int
	Confidence string
}

type d1Conflict struct {
	Numeral        string
	Canonical      string
	CanonicalCount int
	Outliers       []d1Outlier
	Case           string
	Confidence     string
}

// detectD1Conflicts builds canonical + outliers per numeral.
func detectD1Conflicts(pairs []numeralPair) []d1Conflict {
	byNumeral := map[string]map[string]int{}
	order := []string{}
	for _, p := range pairs {
		if _, ok := byNumeral[p.Numeral]; !ok {
			byNumeral[p.Numeral] = map[string]int{}
			order = append(order, p.Numeral)
		}
		byNumeral[p.Numeral][p.Name]++
	}
	dominant := map[string]string{}
	for num, counts := range byNumeral {
		byNumeral[num] = mergeSuffixClusters(counts)
		bestName, bestCount := "", -1
		for name, c := range byNumeral[num] {
			if c > bestCount || (c == bestCount && name < bestName) {
				bestName, bestCount = name, c
			}
		}
		if bestCount > 0 {
			dominant[num] = bestName
		}
	}

	sort.Slice(order, func(i, j int) bool {
		di, dj := leadingDigits(order[i]), leadingDigits(order[j])
		if (di != "") != (dj != "") {
			return di != ""
		}
		if di != "" && dj != "" && di != dj {
			return di < dj
		}
		return order[i] < order[j]
	})

	conflicts := []d1Conflict{}
	for _, num := range order {
		counts := byNumeral[num]
		threshold := 2
		if isLatinPrefix(num) {
			threshold = 1
		}
		names := make([]string, 0, len(counts))
		for name := range counts {
			names = append(names, name)
		}
		sort.Slice(names, func(i, j int) bool {
			if counts[names[i]] != counts[names[j]] {
				return counts[names[i]] > counts[names[j]]
			}
			return names[i] < names[j]
		})
		if len(names) == 0 {
			continue
		}
		canonicalName := names[0]
		canonicalCount := counts[canonicalName]
		if canonicalCount < threshold {
			continue
		}
		canonicalOrd, canonicalHead := splitOrdinalKey(canonicalName)
		canonicalWords := contentWords(canonicalHead)

		outliers := []d1Outlier{}
		caseInstance := false
		for _, name := range names[1:] {
			if name == canonicalName {
				continue
			}
			count := counts[name]
			if count == 1 && isParentNameBleed(num, name, dominant) {
				continue
			}
			otherOrd, otherHead := splitOrdinalKey(name)
			otherWords := contentWords(otherHead)
			if canonicalName != "" && name != canonicalName &&
				(strings.HasSuffix(name, " "+canonicalName) || strings.HasSuffix(name, "-"+canonicalName)) {
				continue
			}
			if canonicalHead != "" && otherHead != "" && otherOrd == canonicalOrd &&
				(strings.HasSuffix(otherHead, " "+canonicalHead) || otherHead == canonicalHead) {
				continue
			}
			if len(canonicalWords) > 0 && len(otherWords) > 0 && intersects(canonicalWords, otherWords) &&
				otherOrd != canonicalOrd && (canonicalOrd != "" || otherOrd != "") {
				outliers = append(outliers, d1Outlier{Name: name, Count: count})
				caseInstance = true
				continue
			}
			canonicalUnique := difference(canonicalWords, otherWords)
			otherUnique := difference(otherWords, canonicalWords)
			if len(canonicalWords) > 0 && len(otherWords) > 0 &&
				len(canonicalUnique) > 0 && len(otherUnique) > 0 {
				outliers = append(outliers, d1Outlier{Name: name, Count: count})
			}
		}
		outliers = pruneFNSafeOutliers(outliers, canonicalName)
		if len(outliers) == 0 {
			continue
		}
		for i := range outliers {
			oWords := contentWords(splitOrdinalHead(outliers[i].Name))
			sharesContent := intersects(canonicalWords, oWords)
			strongCanonical := canonicalCount >= 10
			weakOutlier := outliers[i].Count == 1
			if caseInstance || sharesContent || !weakOutlier || !strongCanonical {
				outliers[i].Confidence = "fix"
			} else {
				outliers[i].Confidence = "review"
			}
		}
		severity := "review"
		for _, o := range outliers {
			if o.Confidence == "fix" {
				severity = "fix"
				break
			}
		}
		conflicts = append(conflicts, d1Conflict{
			Numeral:        num,
			Canonical:      canonicalName,
			CanonicalCount: canonicalCount,
			Outliers:       outliers,
			Case:           map[bool]string{true: "instance", false: "element"}[caseInstance],
			Confidence:     severity,
		})
	}
	return conflicts
}

func splitOrdinalHead(keyed string) string {
	_, head := splitOrdinalKey(keyed)
	return head
}

func leadingDigits(s string) string {
	out := ""
	for _, r := range s {
		if r >= '0' && r <= '9' {
			out += string(r)
			continue
		}
		break
	}
	return out
}

func intersects(a, b map[string]bool) bool {
	for k := range a {
		if b[k] {
			return true
		}
	}
	return false
}

func difference(a, b map[string]bool) map[string]bool {
	out := map[string]bool{}
	for k := range a {
		if !b[k] {
			out[k] = true
		}
	}
	return out
}

// inlineConflict renders the oracle's one-line summary.
func inlineConflict(c d1Conflict) string {
	parts := []string{"\"" + displayD1Name(c.Canonical) + "\" (" + itoa(c.CanonicalCount) + "×)"}
	for i, o := range c.Outliers {
		if i >= 3 {
			break
		}
		parts = append(parts, "\""+displayD1Name(o.Name)+"\" ("+itoa(o.Count)+"×)")
	}
	if len(c.Outliers) > 3 {
		parts = append(parts, "…")
	}
	return "#" + c.Numeral + ": " + strings.Join(parts, ", ")
}

// numeralContextExcerpt returns a bounded excerpt around the numeral, preferring
// an occurrence immediately preceded by nameClean.
func numeralContextExcerpt(specText, numeral, nameClean string) contract.Value {
	if specText == "" || numeral == "" {
		return nil
	}
	re := rx.MustCompile(`(?<!\d)` + regexpQuote(numeral) + `(?!\d)`)
	matches := re.FindAll(specText)
	if len(matches) == 0 {
		return nil
	}
	chosen := matches[0]
	if nameClean != "" {
		needle := pystr.Lower(nameClean)
		adjacent := -1
		for _, m := range matches {
			before := pystr.Lower(pystr.Strip(string([]rune(specText)[:m.Start()])))
			if strings.HasSuffix(before, needle) {
				adjacent = m.Start()
				chosen = m
				break
			}
		}
		if adjacent < 0 {
			runes := []rune(specText)
			for _, m := range matches {
				start := maxInt(0, m.Start()-30)
				end := minInt(len(runes), m.End()+30)
				if strings.Contains(pystr.Lower(string(runes[start:end])), needle) {
					chosen = m
					break
				}
			}
		}
	}
	runes := []rune(specText)
	start := maxInt(0, chosen.Start()-12)
	end := minInt(len(runes), chosen.End()+12)
	snippet := strings.ReplaceAll(strings.ReplaceAll(string(runes[start:end]), "\n", " "), "\t", " ")
	snippet = strings.Join(pystr.Fields(snippet), " ")
	return "…" + snippet + "…"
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
	diagSamples := make([]contract.Value, 0, len(sample))
	for _, c := range sample {
		outliers := make([]contract.Value, 0, len(c.Outliers))
		for _, o := range c.Outliers {
			outliers = append(outliers, Obj(
				S("name", displayD1Name(o.Name)),
				I("count", o.Count),
				S("confidence", o.Confidence),
			))
		}
		findings = append(findings, Obj(
			S("numeral", c.Numeral),
			S("canonical", displayD1Name(c.Canonical)),
			I("canonical_count", c.CanonicalCount),
			V("outliers", outliers),
			S("case", c.Case),
			S("confidence", c.Confidence),
		))
		var topName contract.Value
		topCount := 0
		if len(c.Outliers) > 0 {
			topName = displayD1Name(c.Outliers[0].Name)
			topCount = c.Outliers[0].Count
		}
		var topCountVal contract.Value
		if len(c.Outliers) > 0 {
			topCountVal = int64(topCount)
		}
		diagSamples = append(diagSamples, Obj(
			S("numeral", c.Numeral),
			S("canonical", displayD1Name(c.Canonical)),
			I("canonical_count", c.CanonicalCount),
			V("top_outlier", topName),
			V("top_outlier_count", topCountVal),
			I("outliers_count", len(c.Outliers)),
			S("case", c.Case),
			V("context_excerpt", numeralContextExcerpt(specText, c.Numeral, displayD1Name(c.Canonical))),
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
	instanceCollisions := 0
	for _, c := range conflicts {
		if c.Case == "instance" {
			instanceCollisions++
		}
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
			I("instance_collisions", instanceCollisions),
			I("element_collisions", len(conflicts)-instanceCollisions),
			V("samples", diagSamples),
		)).Item()}
}
