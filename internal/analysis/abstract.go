package analysis

import (
	"strings"

	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// Abstract analysis, mirrors patentlint.analysis.abstract.

var (
	sentenceSplit = rx.MustCompile(`(?<=[.!?])\s+`)

	legalPhraseologyAbstract = rx.MustCompile(
		`(?i)\b(means|said|compris(?:e|es|ed|ing)|wherein|thereof|the same)\b`)

	meritLanguageAbstract = rx.MustCompile(
		`(?i)\b(novel|innovative|unique|important|significant|merit|advantag(?:e|es)|present invention)\b`)

	abstractBodyStrip = rx.MustCompile(`^ABSTRACT[\s\S]*?\n`)
)

// impliedPhrases are the abstract-opening phrases MPEP § 608.01(b) discourages.
var impliedPhrases = []string{"is provided", "are provided", "disclosure"}

// CountWords counts whitespace-separated words in the abstract.
func CountWords(abstractText string) int {
	stripped := pystr.Strip(abstractText)
	if stripped == "" {
		return 0
	}
	return len(pystr.Fields(stripped))
}

// IsSingleParagraphAndFinal reports a single-paragraph abstract that ends the
// document with proper punctuation.
func IsSingleParagraphAndFinal(documentText, abstractText string) bool {
	body := pystr.Strip(abstractBodyStrip.ReplaceAll(abstractText, ""))
	singleParagraph := !strings.Contains(body, "\n")
	atEnd := strings.HasSuffix(pystr.Strip(documentText), body)
	properEnding := strings.HasSuffix(body, ".") || strings.HasSuffix(body, "!") || strings.HasSuffix(body, "?")
	return singleParagraph && atEnd && properEnding
}

// DetectImpliedPhrases returns the implied phrases present in the first
// sentence, preserving list order.
func DetectImpliedPhrases(abstractText string) []string {
	sentences := sentenceSplit.Split(abstractText)
	if len(sentences) == 0 {
		return []string{}
	}
	firstLower := pystr.Lower(sentences[0])
	out := []string{}
	for _, phrase := range impliedPhrases {
		if strings.Contains(firstLower, phrase) {
			out = append(out, phrase)
		}
	}
	return out
}

// DetectLegalPhraseology renders the matched legal-phraseology tokens the way
// the oracle formats them for display.
func DetectLegalPhraseology(abstractText string) string {
	var b strings.Builder
	for _, m := range legalPhraseologyAbstract.FindAll(abstractText) {
		b.WriteString("→ \"" + m.Text() + "\"\n        ")
	}
	return b.String()
}

// DetectLegalPhraseologyItems lists the matched legal-phraseology tokens.
func DetectLegalPhraseologyItems(abstractText string) []string {
	out := []string{}
	for _, m := range legalPhraseologyAbstract.FindAll(abstractText) {
		out = append(out, m.Text())
	}
	return out
}

// DetectMeritLanguage renders the matched merit-language tokens.
func DetectMeritLanguage(abstractText string) string {
	var b strings.Builder
	for _, m := range meritLanguageAbstract.FindAll(abstractText) {
		b.WriteString("→ \"" + m.Text() + "\"\n        ")
	}
	return b.String()
}

// DetectMeritLanguageItems lists the matched merit-language tokens.
func DetectMeritLanguageItems(abstractText string) []string {
	out := []string{}
	for _, m := range meritLanguageAbstract.FindAll(abstractText) {
		out = append(out, m.Text())
	}
	return out
}
