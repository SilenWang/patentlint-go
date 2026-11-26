package analysis

import (
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/parser"
)

// EPC drawings checks (G3), mirrors patentlint.analysis.epc_drawings.

// CheckFigureCountEPC is the informational figure-count tile.
func CheckFigureCountEPC(fullText string) []contract.CheckItem {
	count := len(ExtractFigureIDs(fullText))
	return checked(NewCheck("pass",
		"Detected "+itoa(count)+" figure(s).",
		"check.epc.drawings.figureCount.pass").
		Params(Obj(S("count", itoa(count)))).
		Reference("Rule 46(2)(a) EPC").
		Diag(dx(I("figure_count", count))))
}

// CheckSingleFigureLabelEPC is the Guidelines F-V § 1.2 advisory.
func CheckSingleFigureLabelEPC(fullText string) []contract.CheckItem {
	if !IsSingleFigure(fullText) {
		return checked(NewCheck("pass",
			"More than one figure detected - single-figure label check not applicable.",
			"check.epc.drawings.singleFigureLabel.pass").
			Reference("EPO Guidelines F-V § 1.2"))
	}
	if !UsesWrongLabelForSingleFigure(fullText) {
		return checked(NewCheck("verify",
			"Single figure detected but no Fig./FIG./Figure label found near it.",
			"check.epc.drawings.singleFigureLabel.verify").
			Reference("EPO Guidelines F-V § 1.2"))
	}
	return checked(NewCheck("pass",
		"Single figure labeled.",
		"check.epc.drawings.singleFigureLabel.pass").
		Reference("EPO Guidelines F-V § 1.2"))
}

// CheckPriorArtLabelingEPC is the Rule 46(2)(h) prior-art labeling advisory.
func CheckPriorArtLabelingEPC(fullText string) []contract.CheckItem {
	drawingsText := parser.ExtractDescriptionOfDrawingsSection(fullText)
	if drawingsText == "" {
		return checked(NewCheck("pass",
			"No drawings description to check.",
			"check.epc.drawings.priorArtLabeling.pass").
			Reference("Rule 46(2)(h) EPC"))
	}
	if ContainsPriorArtReferences(drawingsText) {
		return checked(NewCheck("verify",
			"Drawings description references prior art - verify the figure(s) are labeled accordingly per Rule 46(2)(h) EPC.",
			"check.epc.drawings.priorArtLabeling.verify").
			Reference("Rule 46(2)(h) EPC"))
	}
	return checked(NewCheck("pass",
		"No prior-art references in drawings description.",
		"check.epc.drawings.priorArtLabeling.pass").
		Reference("Rule 46(2)(h) EPC"))
}

// CheckFiguresSequentialEPC verifies Rule 46(2)(a) figure numbering.
func CheckFiguresSequentialEPC(fullText string) []contract.CheckItem {
	if strings.TrimSpace(fullText) == "" {
		return checked(NewCheck("pass",
			"No drawings text to check.",
			"check.epc.drawings.figuresSequential.pass").
			Reference("Rule 46(2)(a) EPC"))
	}
	if AreFiguresSequential(fullText) {
		return checked(NewCheck("pass",
			"Figures appear in sequential order.",
			"check.epc.drawings.figuresSequential.pass").
			Reference("Rule 46(2)(a) EPC"))
	}
	missing := ComputeMissingFigureNumbers(fullText)
	suffixViolations := ComputeSuffixViolations(fullText)

	missingText := "see diagnostic"
	var details contract.Value
	values := make([]string, len(missing))
	for i, n := range missing {
		values[i] = itoa(n)
	}
	if len(values) > 0 {
		missingText = strings.Join(values, ", ")
		details = missingText
	}
	msg := "Figures are not sequential. Missing figure number(s): " + missingText + "."

	var firstMissing contract.Value
	if len(missing) > 0 {
		firstMissing = int64(missing[0])
	}
	var suffixSample contract.Value
	if len(suffixViolations) > 0 {
		sample := suffixViolations
		if len(sample) > 10 {
			sample = sample[:10]
		}
		vals := make([]contract.Value, len(sample))
		for i, m := range sample {
			vals[i] = m
		}
		suffixSample = vals
	}
	item := NewCheck("amend", msg, "check.epc.drawings.figuresSequential.amend").
		Params(Obj(S("detail", missingText))).
		Reference("Rule 46(2)(a) EPC").
		Diag(dx(
			I("missing_count", len(missing)),
			V("missing_numbers", Ints(missing)),
			V("first_missing", firstMissing),
			I("suffix_violations_count", len(suffixViolations)),
			V("suffix_violations", suffixSample),
		))
	if s, ok := details.(string); ok {
		item = item.Details(s)
	}
	return checked(item)
}

// RunG3DrawingsChecks runs the G3 checks in canonical order.
func RunG3DrawingsChecks(fullText string) []contract.CheckItem {
	out := []contract.CheckItem{}
	out = append(out, CheckFigureCountEPC(fullText)...)
	out = append(out, CheckSingleFigureLabelEPC(fullText)...)
	out = append(out, CheckPriorArtLabelingEPC(fullText)...)
	out = append(out, CheckFiguresSequentialEPC(fullText)...)
	return out
}
