package parser

import (
	"strings"

	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// anySectionHeader matches ANY recognised section header as a standalone
// paragraph (^[ \t]*(?:...)[ \t]*$, MULTILINE | IGNORECASE).
var anySectionHeader = rx.MustCompile(`^[ \t]*(?:`+strings.Join(sectionHeaderPatterns, "|")+`)[ \t]*$`,
	rx.Multiline|rx.IgnoreCase)

// FirstSectionHeader returns the rune offset of the first standalone section
// header in text, or -1. It is the boundary every title/required-section scan
// uses for "the block before the specification proper".
func FirstSectionHeader(text string) int {
	m := anySectionHeader.Search(text)
	if m == nil {
		return -1
	}
	return m.Start()
}

// findNextHeader returns the rune offset of the next standalone section header
// after pos, or -1.
func findNextHeader(text string, pos int) int {
	m := anySectionHeader.SearchFrom(text, pos)
	if m == nil {
		return -1
	}
	return m.Start()
}

func boundary(text string, match *rx.Match) int {
	if end := findNextHeader(text, match.End()); end >= 0 {
		return end
	}
	return len([]rune(text))
}

// ExtractClaimsSection extracts the Claims section. The claims start header
// must be a standalone paragraph and claim 1 must follow it; the section ends
// at the next standalone ABSTRACT header.
func ExtractClaimsSection(text string) string {
	m := claimsStartHeader.Search(text)
	if m == nil {
		return ""
	}
	afterHeader := rx.Slice(text, m.End(), -1)
	if !claimOne.Match(afterHeader) {
		return ""
	}
	rest := rx.Slice(text, m.Start(), -1)
	end := len([]rune(text))
	if e := abstractHeaderAll.Search(rest); e != nil {
		end = m.Start() + e.Start()
	}
	return pystr.Strip(rx.Slice(text, m.Start(), end))
}

var (
	claimsStartHeader = rx.MustCompile(
		`^[ \t]*(CLAIMS|What\s+is\s+claimed\s+is\s*:?|I\s+claim\s*:?|We\s+(?:hereby\s+)?claim\s*:?|Claimed\s+are\s*:?)[ \t]*$`,
		rx.IgnoreCase|rx.Multiline)
	claimOne = rx.MustCompile(`1\.\s+`)

	abstractHeaderAll = rx.MustCompile(
		`^[ \t]*ABSTRACT(?:\s+OF\s+(?:THE\s+)?(?:DISCLOSURE|INVENTION))?[ \t]*$`,
		rx.IgnoreCase|rx.Multiline)

	abstractHeader = abstractHeaderAll

	referenceNumeralsRe = rx.MustCompile(`\b(?:reference numerals|reference numbers)\b`, rx.IgnoreCase)

	crossReferenceHeader = rx.MustCompile(
		`^[ \t]*(`+
			`CROSS[- ]?REFERENCES?\s+TO\s+RELATED\s+(?:PATENT\s+)?APPLICATIONS?`+
			`|REFERENCE\s+TO\s+RELATED\s+(?:APPLICATIONS?|PATENTS?)`+
			`|RELATED\s+APPLICATIONS?`+
			`)[ \t]*$`,
		rx.IgnoreCase|rx.Multiline)

	backgroundHeader = rx.MustCompile(
		`^[ \t]*(`+
			`BACKGROUND(?:\s+(?:OF\s+(?:THE\s+)?)?(?:DISCLOSURE|INVENTION|ART))?`+
			`|DESCRIPTION\s+OF\s+(?:THE\s+)?(?:RELATED\s+ART|PRIOR\s+ART)`+
			`|PRIOR\s+ART`+
			`|FIELD\s+AND\s+BACKGROUND\s+OF\s+(?:THE\s+)?INVENTION`+
			`)[ \t]*$`,
		rx.IgnoreCase|rx.Multiline)

	drawingsHeader = rx.MustCompile(
		`^[ \t]*(?:BRIEF\s+)?DESCRIPTION\s+OF\s+(?:THE\s+)?(?:SEVERAL\s+VIEWS\s+OF\s+(?:THE\s+)?)?(?:DRAWINGS|FIGURES)[ \t]*$`,
		rx.IgnoreCase|rx.Multiline)

	summaryHeader = rx.MustCompile(
		`^[ \t]*(?:BRIEF\s+)?SUMMARY(?:\s+OF\s+(?:THE\s+)?(?:INVENTION|DISCLOSURE))?[ \t]*$`,
		rx.IgnoreCase|rx.Multiline)

	detailedDescStrictRe = rx.MustCompile(
		`^[ \t]*(?:`+DetailedDescStrict+`)[ \t]*$`, rx.IgnoreCase|rx.Multiline)
	detailedDescVariantRe = rx.MustCompile(
		`^[ \t]*(?:`+DetailedDescVariant+`)[ \t]*$`, rx.IgnoreCase|rx.Multiline)

	supportTextClaimsHeader = rx.MustCompile(
		`^[ \t]*(?:CLAIMS|What\s+is\s+claimed\s+is\s*:?|I\s+claim\s*:?|We\s+(?:hereby\s+)?claim\s*:?|Claimed\s+are\s*:?)[ \t]*$`,
		rx.IgnoreCase|rx.Multiline)

	enClaimPreamble = rx.MustCompile(`^\s*\d+\.\s+(?:A|An|The)\s+`, rx.Multiline|rx.IgnoreCase)

	priorArtCitation = rx.MustCompile(`(\d{1,9}(?:[/,.\-\s]?\d{1,9}){5,})`)

	titleLabel = rx.MustCompile(
		"^[ \t]*TITLE(?:[ \t]+OF(?:[ \t]+THE)?[ \t]+INVENTION)?"+
			"[ \t]*[:.\u2013-]?[ \t]*(.*)$", rx.IgnoreCase)
	numberedParagraph = rx.MustCompile(`^[ \t]*[\[(]\s*\d{1,5}\s*[\])]`)
)

// documentLabels are document-level labels that sit above the title in a filed
// specification: not section headers, and not the title either.
var documentLabels = map[string]bool{
	"specification": true, "patent application": true, "utility patent application": true,
	"patent": true, "application": true, "description": true,
	"provisional patent application": true, "non-provisional patent application": true,
	"nonprovisional patent application": true,
}

// ExtractAbstractSection extracts the Abstract, ending before "reference
// numerals/numbers".
func ExtractAbstractSection(text string) string {
	m := abstractHeader.Search(text)
	if m == nil {
		return ""
	}
	rest := rx.Slice(text, m.Start(), -1)
	end := len([]rune(rest))
	if e := referenceNumeralsRe.Search(rest); e != nil {
		end = e.Start()
	}
	return pystr.Strip(rx.Slice(rest, 0, end))
}

// ExtractCrossReferenceSection extracts the Cross-Reference section.
func ExtractCrossReferenceSection(text string) string {
	m := crossReferenceHeader.Search(text)
	if m == nil {
		return ""
	}
	return pystr.Strip(rx.Slice(text, m.Start(), boundary(text, m)))
}

// ExtractBackgroundSection extracts the Background section.
func ExtractBackgroundSection(text string) string {
	m := backgroundHeader.Search(text)
	if m == nil {
		return ""
	}
	return pystr.Strip(rx.Slice(text, m.Start(), boundary(text, m)))
}

// ExtractDescriptionOfDrawingsSection extracts the Brief Description of
// Drawings section.
func ExtractDescriptionOfDrawingsSection(text string) string {
	m := drawingsHeader.Search(text)
	if m == nil {
		return ""
	}
	return pystr.Strip(rx.Slice(text, m.Start(), boundary(text, m)))
}

// ExtractDetailedDescriptionSection extracts the Detailed Description section,
// trying the USPTO heading first and then the measured variants.
func ExtractDetailedDescriptionSection(text string) string {
	m := detailedDescStrictRe.Search(text)
	if m == nil {
		m = detailedDescVariantRe.Search(text)
	}
	if m == nil {
		return ""
	}
	return pystr.Strip(rx.Slice(text, m.Start(), boundary(text, m)))
}

// ExtractSummarySection extracts the Summary section.
func ExtractSummarySection(text string) string {
	m := summaryHeader.Search(text)
	if m == nil {
		return ""
	}
	return pystr.Strip(rx.Slice(text, m.Start(), boundary(text, m)))
}

// ExtractSupportText is the description text claim terms are checked against
// (35 USC 112(a)): Summary + Detailed Description when a detailed-description
// heading is found, otherwise the whole description before the claims header
// with the abstract removed.
func ExtractSupportText(text string) string {
	detailed := ExtractDetailedDescriptionSection(text)
	if detailed != "" {
		return ExtractSummarySection(text) + "\n" + detailed
	}
	body := text
	if m := supportTextClaimsHeader.Search(text); m != nil {
		body = rx.Slice(text, 0, m.Start())
	}
	abstract := ExtractAbstractSection(body)
	if abstract != "" {
		return pystr.Replace(body, abstract, "")
	}
	return body
}

// DetectionReason mirrors patentlint.parser.detection.DetectionReason.
type DetectionReason string

const (
	ReasonPatentDetected      DetectionReason = "patent_detected"
	ReasonContentMissing      DetectionReason = "content_missing"
	ReasonCrossScriptJapanese DetectionReason = "cross_script_japanese"
	ReasonCrossScriptKorean   DetectionReason = "cross_script_korean"
	ReasonWeakSignal          DetectionReason = "weak_signal"
)

// Rejection thresholds: a ratio >= this share of non-whitespace content is
// strong evidence of the named foreign script.
const (
	JPKanaRejectionRatio = 0.005
	HangulRejectionRatio = 0.005
)

// ClassifyDocument reports whether full_text is a US patent draft, and why.
func ClassifyDocument(fullText string) (bool, DetectionReason) {
	if anySectionHeader.Match(fullText) || enClaimPreamble.Match(fullText) {
		return true, ReasonPatentDetected
	}
	if JpKanaRatio(fullText) >= JPKanaRejectionRatio {
		return false, ReasonCrossScriptJapanese
	}
	if HangulRatio(fullText) >= HangulRejectionRatio {
		return false, ReasonCrossScriptKorean
	}
	return false, ReasonContentMissing
}

// ExtractTitle extracts the patent title from the block preceding the first
// section header.
func ExtractTitle(fullText string) string {
	candidate := fullText
	if m := anySectionHeader.Search(fullText); m != nil {
		candidate = rx.Slice(fullText, 0, m.Start())
	}
	return SelectTitleLine(candidate)
}

// SelectTitleLine picks the title out of the text preceding the first section
// header. Resolution order: explicit TITLE label, last usable line, last line.
func SelectTitleLine(preHeaderBlock string) string {
	var lines []string
	for _, ln := range strings.Split(preHeaderBlock, "\n") {
		if s := pystr.Strip(ln); s != "" {
			lines = append(lines, s)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	for i, line := range lines {
		m := titleLabel.Search(line)
		if m == nil || m.Start() != 0 {
			continue
		}
		if labelled := pystr.Strip(m.Group(1)); labelled != "" {
			return labelled
		}
		for _, following := range lines[i+1:] {
			if !numberedParagraph.Match(following) {
				return following
			}
		}
		break
	}
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		if numberedParagraph.Match(line) {
			continue
		}
		trimmed := pystr.StripChars(line, ":.")
		if documentLabels[strings.ToLower(pystr.Strip(trimmed))] {
			continue
		}
		return line
	}
	return lines[len(lines)-1]
}

// DetectPriorArtCitations returns comma-joined long numeric sequences, the
// original citation heuristic.
func DetectPriorArtCitations(text string) string {
	matches := priorArtCitation.FindAll(text)
	parts := make([]string, 0, len(matches))
	for _, m := range matches {
		parts = append(parts, pystr.Strip(m.Text()))
	}
	return strings.Join(parts, ", ")
}
