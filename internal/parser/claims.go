package parser

import (
	"sort"
	"strconv"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/patent"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// US claim parsing, mirrors patentlint.parser.claims.

var (
	// depRef detects claim dependency references: "claim 1", "claims 1-3",
	// "according to claim 1", "as recited in claim 1", ...
	depRef = rx.MustCompile(`\b((according\s+to\s+)?|(as\s+(recited|set\s+forth|defined)\s+in\s+))?claims?\s+\d+(?:\s*(?:to|and|or|-)\s*\d+)?\b`, rx.IgnoreCase)

	// bodyCrossRef detects `(the|said) <NP up to 5 words> (of|according to|...)
	// claim N` inside a claim body - the English form of 引用記載型式.
	bodyCrossRef = rx.MustCompile(
		`\b(?:the|said)\s+[\w\-]+(?:\s+[\w\-]+){0,4}\s+(?:of|according\s+to|`+
			`as\s+(?:in|claimed\s+in|recited\s+in|set\s+forth\s+in|defined\s+in))\s*claims?\s+(\d+)\b`,
		rx.IgnoreCase)

	// claimBlock splits the claims section into individual claim blocks.
	claimBlock = rx.MustCompile(`(?m)^\s*(\d{1,3})\.\s*(.*?)(?=[\r\n]+\s*\d{1,3}\.\s|\z)`, rx.DotAll)

	// ofClaimFix repairs PDF whitespace collapse: "ofclaim N" -> "of claim N".
	ofClaimFix = rx.MustCompile(`\b(of|to|in|with|as)\s*(claims?)\b`, rx.IgnoreCase)

	// claimNumBoundaryFix repairs "claim 1wherein" -> "claim 1 wherein".
	claimNumBoundaryFix = rx.MustCompile(`(\bclaims?\s+\d+)([a-zA-Z])`, rx.IgnoreCase)

	// bareDepRef is the claim-word-less dependency preamble ("according to 1,").
	bareDepRef = rx.MustCompile(
		`\b(?:according\s+to|as\s+(?:recited|set\s+forth|defined|claimed)\s+in|`+
			`in\s+accordance\s+with)\s+(\d{1,3})\s*(?=(?:[,;.](?!\s*\d)|\bwherein\b|$))`,
		rx.IgnoreCase)

	multipleDep = rx.MustCompile(`claim(s)?\s+\d+\s*(to|and|or|-)\s*(claim(s)?\s+)?\d+`, rx.IgnoreCase)

	restrictiveAbsolutesClaim = rx.MustCompile(
		`\b(always|never|must|solely|every|required|essential|critical|vital)\b`+
			`|\b(key)(?=\s+(?:feature|aspect|factor|role|advantage|benefit|innovation`+
			`|point|characteristic|difference|distinction|parameter|requirement`+
			`|consideration|importance)s?\b)`, rx.IgnoreCase)

	indefiniteWordingClaim = rx.MustCompile(
		`\b(may|might|can|could|should|substantially|approximately|capable of|about`+
			`|generally|normally|typically|usually|relatively|fairly|reasonably`+
			`|essentially|similar|comparable|close|near|fast|slow|hard|soft|wide|narrow`+
			`|preferably|desirably|optionally|if desired|as desired|as needed|as appropriate`+
			`|where appropriate|in particular)\b`+
			`|\b(for example|such as|kind of|type of|and the like|or the like)\b`+
			`|(?<![A-Za-z])(?:e\.g\.|etc\.)`, rx.IgnoreCase)

	claimNumberOnly = rx.MustCompile(`\bclaims?\s*(\d+)\b`, rx.IgnoreCase)

	whereinWord = rx.MustCompile(`\bwherein\b`, rx.IgnoreCase)

	// nextWordDenylist mirrors re.match(r"(?i)least|most|several|many|few|each|
	// every|any|some|all", next_word): a prefix match, not a word match.
	quantifierPrefix = rx.MustCompile(`(?i)least|most|several|many|few|each|every|any|some|all`)

	leadingClaimHeaders  = rx.MustCompile(`(?is)^\s*CLAIMS\s*`)
	leadingClaimHeaders2 = rx.MustCompile(`(?is)^\s*(What\s+is\s+claimed\s+is|I\s+claim|We\s+(hereby\s+)?claim|Claimed\s+are)\s*:\s*`)
)

// bareDepPreambleWindow bounds the search for a bare dependency preamble when
// the claim has no comma at all.
const bareDepPreambleWindow = 100

// bareDepRefs lists claim numbers from a dependency preamble that omitted the
// word "claim", restricted to the claim preamble.
func bareDepRefs(text string) []int {
	bodyStart := pystr.Find(text, ",")
	if bodyStart == -1 {
		bodyStart = bareDepPreambleWindow
	}
	var out []int
	for _, m := range bareDepRef.FindAll(text) {
		if m.Start() >= bodyStart {
			continue
		}
		if n, err := strconv.Atoi(m.Group(1)); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// IsMethodClaim reports whether "method" appears before the first comma.
func IsMethodClaim(text string) bool {
	commaIdx := pystr.Find(text, ",")
	methodIdx := pystr.Find(pystr.Lower(text), "method")
	return methodIdx != -1 && (commaIdx == -1 || methodIdx < commaIdx)
}

// ParseDependencies extracts dependency claim numbers, dropping self-refs.
func ParseDependencies(text string, independent bool, claimNumber int) []int {
	if independent {
		return []int{}
	}
	var deps []int
	for _, m := range claimNumberOnly.FindAll(text) {
		if n, err := strconv.Atoi(m.Group(1)); err == nil {
			deps = append(deps, n)
		}
	}
	deps = append(deps, bareDepRefs(text)...)
	out := make([]int, 0, len(deps))
	for _, d := range deps {
		if d != claimNumber {
			out = append(out, d)
		}
	}
	return out
}

// ParseClaims parses raw claims-section text into Claim objects, stripping all
// known claims headers before splitting claim blocks.
func ParseClaims(claimsText string) []patent.Claim {
	cleaned := leadingClaimHeaders.ReplaceAll(claimsText, "")
	cleaned = leadingClaimHeaders2.ReplaceAll(cleaned, "")
	if pystr.Strip(cleaned) == "" {
		return []patent.Claim{}
	}
	claims := []patent.Claim{}
	for _, m := range claimBlock.FindAll(cleaned) {
		claimNumber, err := strconv.Atoi(m.Group(1))
		if err != nil {
			continue
		}
		body := pystr.Strip(m.Group(2))
		claimText := ofClaimFix.ReplaceAllFunc(body, func(mm *rx.Match) string {
			return pystr.Lower(mm.Group(1)) + " " + mm.Group(2)
		})
		claimText = claimNumBoundaryFix.ReplaceAllFunc(claimText, func(mm *rx.Match) string {
			return mm.Group(1) + " " + mm.Group(2)
		})

		independent := !(depRef.Match(claimText) || len(bareDepRefs(claimText)) > 0)
		multipleDependent := multipleDep.Match(claimText)
		method := IsMethodClaim(claimText)
		deps := ParseDependencies(claimText, independent, claimNumber)

		quoted := []int{}
		for _, cm := range bodyCrossRef.FindAll(claimText) {
			n, err := strconv.Atoi(cm.Group(1))
			if err != nil || n == claimNumber {
				continue
			}
			quoted = append(quoted, n)
		}
		sort.Ints(quoted)
		quoted = dedupeInts(quoted)

		claims = append(claims, patent.Claim{
			ID:                claimNumber,
			Text:              claimText,
			Independent:       independent,
			MultipleDependent: multipleDependent,
			MethodClaim:       method,
			Dependencies:      deps,
			QuotedReferences:  quoted,
		})
	}
	return claims
}

func dedupeInts(in []int) []int {
	if len(in) == 0 {
		return in
	}
	out := []int{in[0]}
	for _, v := range in[1:] {
		if v != out[len(out)-1] {
			out = append(out, v)
		}
	}
	return out
}

// parentheticalPreps are the prepositions that can open a parenthetical phrase
// right after "wherein,".
var parentheticalPreps = map[string]bool{
	"in": true, "on": true, "at": true, "for": true, "by": true, "with": true,
	"from": true, "of": true, "to": true, "during": true, "after": true,
	"before": true, "under": true, "over": true, "between": true, "among": true,
	"within": true, "along": true, "through": true, "across": true, "upon": true,
}

// wordsRequiringComma are the words that require a comma after "wherein".
var wordsRequiringComma = []string{
	"when", "after", "before", "during", "once", "while", "upon", "according",
	"unless", "provided that", "assuming", "contingent upon", "depending on",
	"because", "since", "due to", "owing to", "given that", "considering that",
	"whereas", "as opposed to", "relative to", "between", "among", "within", "based on",
	"if", "as", "on", "under", "in", "at", "for", "along",
}

func isParentheticalPrepPhrase(textAfterComma string) bool {
	stripped := pystr.Lower(pystr.Strip(textAfterComma))
	fields := pystr.Fields(stripped)
	first := ""
	if len(fields) > 0 {
		first = fields[0]
	}
	if !parentheticalPreps[first] {
		return false
	}
	secondComma := pystr.Find(stripped, ",")
	return secondComma > 0 && secondComma <= 60
}

// DetectWhereinIssue reports whether a claim has a wherein-comma problem.
func DetectWhereinIssue(claimText string) bool {
	for _, m := range whereinWord.FindAll(claimText) {
		following := pystr.Strip(rx.Slice(claimText, m.Start()+7, -1))
		if following == "" {
			continue
		}
		hasComma := strings.HasPrefix(following, ",")
		remaining := pystr.Lower(pystr.Strip(pystr.LStrip(strings.TrimPrefix(following, ","))))

		if hasComma && isParentheticalPrepPhrase(remaining) {
			continue
		}

		requiresComma := false
		for _, phrase := range wordsRequiringComma {
			if remaining == phrase {
				requiresComma = true
				break
			}
			if strings.Contains(phrase, " ") {
				if strings.HasPrefix(remaining, phrase+" ") {
					requiresComma = true
					break
				}
				continue
			}
			if strings.HasPrefix(remaining, phrase+" ") {
				afterPhrase := pystr.Strip(remaining[len(phrase):])
				tokens := pystr.Fields(afterPhrase)
				if len(tokens) > 0 {
					if !quantifierPrefix.Match(tokens[0]) {
						requiresComma = true
						break
					}
				}
			}
		}
		if (requiresComma && !hasComma) || (!requiresComma && hasComma) {
			return true
		}
	}
	return false
}

// DetectIncorrectWhereinCommas lists claim IDs with wrong wherein commas.
func DetectIncorrectWhereinCommas(claims []patent.Claim) []int {
	out := []int{}
	for _, c := range claims {
		if DetectWhereinIssue(c.Text) {
			out = append(out, c.ID)
		}
	}
	return out
}

func scanClaims(pattern *rx.Regex, claims []patent.Claim) patent.ClaimWordingResult {
	flagged := []int{}
	var parts strings.Builder
	for _, claim := range claims {
		for _, m := range pattern.FindAll(claim.Text) {
			matched := ""
			if len(m.Groups()) > 1 {
				matched = m.Group(1)
			}
			if matched == "" && len(m.Groups()) > 2 {
				matched = m.Group(2)
			}
			if matched == "" {
				matched = m.Text()
			}
			if !containsInt(flagged, claim.ID) {
				flagged = append(flagged, claim.ID)
			}
			parts.WriteString("[" + itoaInt(claim.ID) + "] → \"" + matched + "\"\n              ")
		}
	}
	return patent.ClaimWordingResult{ImproperClaims: flagged, FormattedPhrases: parts.String()}
}

// DetectRestrictiveAbsolutesInClaims flags MPEP § 2173.01 restrictive absolutes.
func DetectRestrictiveAbsolutesInClaims(claims []patent.Claim) patent.ClaimWordingResult {
	return scanClaims(restrictiveAbsolutesClaim, claims)
}

// DetectIndefiniteWordingInClaims flags MPEP § 2173.05(b)/(d) relative,
// optional and exemplary terminology.
func DetectIndefiniteWordingInClaims(claims []patent.Claim) patent.ClaimWordingResult {
	return scanClaims(indefiniteWordingClaim, claims)
}

func containsInt(xs []int, v int) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

func itoaInt(n int) string { return strconv.Itoa(n) }

// FindIndefiniteWording returns the distinct matched indefinite-wording tokens
// in text, sorted. The EPC engine reuses the US § 2173.05(b)/(d) pattern this
// way so the US and EPC violation lists cannot drift apart.
func FindIndefiniteWording(text string) []string {
	seen := map[string]bool{}
	for _, m := range indefiniteWordingClaim.FindAll(text) {
		seen[m.Text()] = true
	}
	out := make([]string, 0, len(seen))
	for tok := range seen {
		out = append(out, tok)
	}
	sort.Strings(out)
	return out
}
