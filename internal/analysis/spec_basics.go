// Package analysis holds the rule engines that read like the oracle's
// patentlint.analysis modules: specification, claims, drawings, abstract for
// the US path, plus the EPC (G1-G7) engines.
package analysis

import (
	"strings"

	"github.com/SilenWang/patentlint-go/internal/patent"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// restrictiveWording is the MPEP 2111.01(II) narrowing lexicon. Deliberately
// narrower than the historical list: "invention", "particular", "specific" and
// "key" were removed because they dominated the verify noise with
// non-narrowing uses.
var restrictiveWording = rx.MustCompile(
	`(?i)\b(always|never|must|solely|every|required|essential|critical|vital` +
		`|necessary|imperative|indispensable)\b`)

// HasValidEnding reports whether a spec paragraph ends with valid punctuation.
func HasValidEnding(paragraphText string, isDescriptionOfDrawings bool) bool {
	t := strings.TrimSpace(paragraphText)
	base := strings.HasSuffix(t, ".") || strings.HasSuffix(t, ".\"") || strings.HasSuffix(t, ".\u201D") ||
		strings.HasSuffix(t, "!") || strings.HasSuffix(t, "!\"") || strings.HasSuffix(t, "!\u201D") ||
		strings.HasSuffix(t, "?") || strings.HasSuffix(t, "?\"") || strings.HasSuffix(t, "?\u201D") ||
		strings.HasSuffix(t, ":")
	if isDescriptionOfDrawings {
		return base || strings.HasSuffix(t, ";") || strings.HasSuffix(t, "; and")
	}
	return base
}

// AreParagraphsSequential reports whether paragraph numbers run +1 each step.
func AreParagraphsSequential(nums []int) bool {
	for i := 1; i < len(nums); i++ {
		if nums[i]-nums[i-1] != 1 {
			return false
		}
	}
	return true
}

// LastSequentialIndex returns the 1-based index where the run breaks, or len.
func LastSequentialIndex(nums []int) int {
	for i := 1; i < len(nums); i++ {
		if nums[i]-nums[i-1] != 1 {
			return i
		}
	}
	return len(nums)
}

// DetectRestrictiveWording flags restrictive wording in a spec paragraph.
func DetectRestrictiveWording(paragraphText string, paragraphNumber int) patent.SpecWordingResult {
	flagged := []int{}
	var parts strings.Builder
	for _, m := range restrictiveWording.FindAll(paragraphText) {
		parts.WriteString("[" + itoa(paragraphNumber) + "] → \"" + m.Text() + "\"\n              ")
		if !containsInt(flagged, paragraphNumber) {
			flagged = append(flagged, paragraphNumber)
		}
	}
	return patent.SpecWordingResult{FlaggedParagraphs: flagged, FormattedPhrases: parts.String()}
}
