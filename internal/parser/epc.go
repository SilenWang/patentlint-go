package parser

import (
	"strings"

	"github.com/SilenWang/patentlint-go/internal/patent"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// EPC (European Patent Convention) English-draft parsing, mirrors
// patentlint.parser.sections_epc and patentlint.parser.claims_epc.
//
// EPC drafts follow Rule 42(1) EPC for the description (technical field,
// background art, disclosure, figures, embodiments) and Rule 43 EPC for the
// claims. The English header vocabulary overlaps the US set, so the extractors
// delegate to the US ones and add the EPC-only variants.

// epcHeaderPatterns is the US master list plus the EPC-specific headings.
var epcHeaderPatterns = append(append([]string{}, sectionHeaderPatterns...),
	`DISCLOSURE\s+OF\s+(?:THE\s+)?INVENTION`,
	`SUMMARY\s+OF\s+(?:THE\s+)?DISCLOSURE`,
	`BACKGROUND\s+ART`,
	`DETAILED\s+DESCRIPTION\s+OF\s+(?:THE\s+)?EMBODIMENT(?:S)?`,
	`WAYS?\s+OF\s+CARRYING\s+OUT(?:\s+THE\s+INVENTION)?`,
)

var epcAnyHeader = rx.MustCompile(`^[ \t]*(?:`+strings.Join(epcHeaderPatterns, "|")+`)[ \t]*$`,
	rx.Multiline|rx.IgnoreCase)

var (
	epcTechnicalFieldHeader = rx.MustCompile(
		`^[ \t]*(?:FIELD\s+OF\s+THE\s+(?:INVENTION|DISCLOSURE)|TECHNICAL\s+FIELD|`+
			`FIELD\s+AND\s+BACKGROUND\s+OF\s+(?:THE\s+)?INVENTION)[ \t]*$`,
		rx.Multiline|rx.IgnoreCase)

	epcDisclosureHeader = rx.MustCompile(`^[ \t]*DISCLOSURE\s+OF\s+(?:THE\s+)?INVENTION[ \t]*$`,
		rx.Multiline|rx.IgnoreCase)

	epcDetailedHeader = rx.MustCompile(`^[ \t]*DETAILED\s+DESCRIPTION(?:\s+.*)?[ \t]*$`,
		rx.Multiline|rx.IgnoreCase)
)

// ExtractTitleEPC extracts the title per Rule 41(2)(b) EPC, bounded by the EPC
// header set.
func ExtractTitleEPC(fullText string) string {
	candidate := fullText
	if m := epcAnyHeader.Search(fullText); m != nil {
		candidate = rx.Slice(fullText, 0, m.Start())
	}
	return SelectTitleLine(candidate)
}

// ExtractTechnicalFieldSectionEPC extracts the Rule 42(1)(a) section.
func ExtractTechnicalFieldSectionEPC(fullText string) string {
	m := epcTechnicalFieldHeader.Search(fullText)
	if m == nil {
		return ""
	}
	end := len([]rune(fullText))
	if next := epcAnyHeader.SearchFrom(fullText, m.End()); next != nil {
		end = next.Start()
	}
	return pystr.Strip(rx.Slice(fullText, m.Start(), end))
}

// ExtractDescriptionSectionEPC concatenates the Rule 42 sub-sections in order,
// separated by blank lines.
func ExtractDescriptionSectionEPC(fullText string) string {
	parts := []string{
		ExtractTechnicalFieldSectionEPC(fullText),
		ExtractBackgroundSection(fullText),
		ExtractSummarySection(fullText),
		ExtractDescriptionOfDrawingsSection(fullText),
		ExtractDetailedDescriptionSection(fullText),
	}
	nonEmpty := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			nonEmpty = append(nonEmpty, p)
		}
	}
	return strings.Join(nonEmpty, "\n\n")
}

// --- EPC claim parsing ------------------------------------------------------

var (
	epcDepRef = rx.MustCompile(
		`\b(any\s+preceding\s+claim`+
			`|any(?:\s+one)?\s+of\s+claims?\s+\d+(?:\s*(?:to|and|or|-)\s*\d+)?`+
			`|according\s+to\s+claims?\s+\d+(?:\s*(?:to|and|or|-)\s*\d+)?`+
			`|claims?\s+\d+(?:\s*(?:to|and|or|-)\s*\d+)?)\b`,
		rx.IgnoreCase)

	epcMultipleDep = rx.MustCompile(
		`any\s+preceding\s+claim`+
			`|any(?:\s+one)?\s+of\s+claims?\s+\d+\s*(?:to|and|or|-)\s*\d+`+
			`|claims?\s+\d+\s*(?:to|and|or|-)\s*(?:claims?\s+)?\d+`,
		rx.IgnoreCase)

	epcAnyPreceding = rx.MustCompile(`\bany\s+preceding\s+claim\b`, rx.IgnoreCase)
	epcRangeRef     = rx.MustCompile(`\bclaims?\s+(\d+)\s*(?:to|-)\s*(\d+)\b`, rx.IgnoreCase)
	epcCommaList    = rx.MustCompile(`\bclaims?\s+((?:\d+\s*(?:,|and|or)\s*)+\d+)\b`, rx.IgnoreCase)
	epcPairRef      = rx.MustCompile(`\bclaims?\s+(\d+)\s*(?:and|or)\s*(?:claims?\s+)?(\d+)\b`, rx.IgnoreCase)
	epcSimpleRef    = rx.MustCompile(`\bclaims?\s+(\d+)\b`, rx.IgnoreCase)
	digitsOnly      = rx.MustCompile(`\d+`)
)

// IsMethodClaimEPC reports a method claim: "method" or "process" before the
// first comma.
func IsMethodClaimEPC(text string) bool {
	commaIdx := pystr.Find(text, ",")
	lower := pystr.Lower(text)
	methodIdx := pystr.Find(lower, "method")
	processIdx := pystr.Find(lower, "process")
	earliest := -1
	if methodIdx != -1 {
		earliest = methodIdx
	}
	if processIdx != -1 && (earliest == -1 || processIdx < earliest) {
		earliest = processIdx
	}
	return earliest != -1 && (commaIdx == -1 || earliest < commaIdx)
}

// ParseDependenciesEPC resolves EPC dependency forms into concrete claim
// numbers: "any preceding claim" expands to 1..N-1, ranges expand, and
// "claim N and M" enumerates.
func ParseDependenciesEPC(text string, independent bool, claimNumber int) []int {
	if independent {
		return []int{}
	}
	deps := map[int]bool{}
	if epcAnyPreceding.Match(text) {
		for i := 1; i < claimNumber; i++ {
			deps[i] = true
		}
	}
	for _, m := range epcRangeRef.FindAll(text) {
		start, end := atoiSafe(m.Group(1)), atoiSafe(m.Group(2))
		if start <= end {
			for i := start; i <= end; i++ {
				deps[i] = true
			}
		}
	}
	for _, m := range epcCommaList.FindAll(text) {
		for _, n := range digitsOnly.FindStringAll(m.Group(1)) {
			deps[atoiSafe(n)] = true
		}
	}
	for _, m := range epcPairRef.FindAll(text) {
		deps[atoiSafe(m.Group(1))] = true
		deps[atoiSafe(m.Group(2))] = true
	}
	for _, m := range epcSimpleRef.FindAll(text) {
		deps[atoiSafe(m.Group(1))] = true
	}
	delete(deps, claimNumber)
	out := make([]int, 0, len(deps))
	for d := range deps {
		out = append(out, d)
	}
	sortIntsAsc(out)
	return out
}

// ParseClaimsEPC parses the EPC claims section into Claim objects.
func ParseClaimsEPC(claimsSection string) []patent.Claim {
	cleaned := leadingClaimHeaders.ReplaceAll(claimsSection, "")
	cleaned = leadingClaimHeaders2.ReplaceAll(cleaned, "")
	if pystr.Strip(cleaned) == "" {
		return []patent.Claim{}
	}
	claims := []patent.Claim{}
	for _, m := range claimBlock.FindAll(cleaned) {
		claimNumber := atoiSafe(m.Group(1))
		claimText := pystr.Strip(m.Group(2))
		independent := !epcDepRef.Match(claimText)
		multipleDependent := epcMultipleDep.Match(claimText)
		method := IsMethodClaimEPC(claimText)
		deps := ParseDependenciesEPC(claimText, independent, claimNumber)
		claims = append(claims, patent.Claim{
			ID:                claimNumber,
			Text:              claimText,
			Independent:       independent,
			MultipleDependent: multipleDependent,
			MethodClaim:       method,
			Dependencies:      deps,
			QuotedReferences:  []int{},
		})
	}
	return claims
}

func atoiSafe(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	return n
}

func sortIntsAsc(xs []int) {
	for i := 1; i < len(xs); i++ {
		for j := i; j > 0 && xs[j] < xs[j-1]; j-- {
			xs[j], xs[j-1] = xs[j-1], xs[j]
		}
	}
}

// IsEPCHeaderParagraph reports whether a paragraph is exactly a recognised EPC
// section header (used to skip headers in paragraph-ending checks).
func IsEPCHeaderParagraph(s string) bool {
	m := epcAnyHeader.Search(s)
	return m != nil && m.Start() == 0 && m.End() == len([]rune(s))
}

var _ = epcDisclosureHeader
var _ = epcDetailedHeader
