package pipeline

import (
	"strings"

	"github.com/SilenWang/patentlint-go/internal/analysis"
	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/docx"
	"github.com/SilenWang/patentlint-go/internal/parser"
	"github.com/SilenWang/patentlint-go/internal/patent"
	"github.com/SilenWang/patentlint-go/internal/report"
)

// RunUS mirrors patentlint.pipeline._run_pipeline: detect, extract sections,
// parse claims, run every rule engine, then grade.
func RunUS(data []byte) (*Result, error) {
	loaded, err := LoadUS(data, docx.Limits{})
	if err != nil {
		return nil, err
	}
	fullText := loaded.FullText

	likelyPatent, detectionReason := parser.ClassifyDocument(fullText)
	title := parser.ExtractTitle(fullText)

	claimsSection := parser.ExtractClaimsSection(fullText)
	abstractSection := parser.ExtractAbstractSection(fullText)
	drawingsSection := parser.ExtractDescriptionOfDrawingsSection(fullText)
	crossRefSection := parser.ExtractCrossReferenceSection(fullText)
	backgroundSection := parser.ExtractBackgroundSection(fullText)
	detailedDescSection := parser.ExtractDetailedDescriptionSection(fullText)
	summarySection := parser.ExtractSummarySection(fullText)

	claims := parser.ParseClaims(claimsSection)

	r := &Result{
		Jurisdiction:            contract.JurisdictionUS,
		Title:                   title,
		LikelyPatent:            likelyPatent,
		DetectionReason:         string(detectionReason),
		HasTrackedChanges:       loaded.HasTrackedChanges,
		ParagraphCount:          len(loaded.ParagraphNumberings),
		ImproperSpecParagraphs:  loaded.ImproperSpecParagraphs,
		ImproperSpecPhrases:     loaded.ImproperSpecPhrases,
		MissingEndingParagraphs: loaded.MissingEndingParagraphs,
		CrossReferenceText:      crossRefSection,
		Claims:                  claims,
		ParagraphsSequential:    analysis.AreParagraphsSequential(loaded.ParagraphNumberings),
		LastSequentialParagraph: analysis.LastSequentialIndex(loaded.ParagraphNumberings),
	}

	// --- Claims analysis ---
	if len(claims) > 0 {
		claimIDs := make([]int, len(claims))
		for i, c := range claims {
			claimIDs[i] = c.ID
		}
		r.PunctuationChecks = analysis.CheckClaimPunctuation(claims)
		r.ExcessClaimsChecks = analysis.CheckExcessClaimsCount(claims)
		r.MultipleDependentClaims = analysis.FindMultipleDependents(claims)
		r.ChainedMultiDepClaims = analysis.FindChainedMultiDependents(claims)
		r.SelfDependentClaims = analysis.FindSelfDependentClaims(claims)
		r.ClaimsSequential = analysis.AreClaimsSequential(claimIDs)
		r.LastSequentialClaim = analysis.LastSequentialClaimIndex(claimIDs)
		restrictive := parser.DetectRestrictiveAbsolutesInClaims(claims)
		r.RestrictiveAbsoluteClaims = restrictive.ImproperClaims
		r.RestrictiveAbsolutePhrases = restrictive.FormattedPhrases
		indefinite := parser.DetectIndefiniteWordingInClaims(claims)
		r.IndefiniteWordingClaims = indefinite.ImproperClaims
		r.IndefiniteWordingPhrases = indefinite.FormattedPhrases
		r.MeansPlusFunctionClaims = analysis.DetectMeansPlusFunction(claims)
		// §112(b)/(a) walkers (S2 remaining work - see docs/s2-status.md).
		r.AntecedentBasisIssues = analysis.CheckAntecedentBasis(claims)
		specText := parser.ExtractSupportText(fullText)
		r.UnsupportedTerms = analysis.CheckSpecSupport(claims, specText)
		analysis.AnnotateTermInSpec(r.AntecedentBasisIssues, specText)
		analysis.AttachCrossReferences(r.AntecedentBasisIssues, r.UnsupportedTerms)
		r.IndependentClaimsCount = analysis.CountIndependent(claims)
		r.DependentClaimsCount = analysis.CountDependent(claims)
		r.PreambleChecks = analysis.CheckPreambleConsistency(claims)
		r.TransitionChecks = analysis.CheckClaimTransitions(claims)
		r.SpecialFormatChecks = analysis.CheckSpecialClaimFormats(claims)
	} else {
		r.ClaimsSequential = true
		r.RestrictiveAbsoluteClaims = []int{}
		r.IndefiniteWordingClaims = []int{}
		r.MultipleDependentClaims = []int{}
		r.ChainedMultiDepClaims = []int{}
		r.SelfDependentClaims = []int{}
		r.MeansPlusFunctionClaims = []int{}
		r.AntecedentBasisIssues = []*contract.OrderedMap{}
		r.UnsupportedTerms = []patent.UnsupportedTerm{}
		r.PreambleChecks = []contract.CheckItem{}
		r.TransitionChecks = []contract.CheckItem{}
		r.SpecialFormatChecks = []contract.CheckItem{}
	}

	// --- Drawings analysis ---
	r.FiguresSequential = true
	if drawingsSection != "" {
		r.FiguresCount = analysis.GetFigureCount(drawingsSection)
		r.FiguresSequential = analysis.AreFiguresSequential(drawingsSection)
		if !r.FiguresSequential {
			r.FiguresMissing = analysis.ComputeMissingFigureNumbers(drawingsSection)
			r.FiguresSuffixViolations = analysis.ComputeSuffixViolations(drawingsSection)
		}
	}
	r.SingleFigure = analysis.IsSingleFigure(fullText)
	if r.SingleFigure {
		r.WrongLabelForSingleFigure = analysis.UsesWrongLabelForSingleFigure(fullText)
	}
	if drawingsSection != "" {
		r.ContainsPriorArtInDrawings = analysis.ContainsPriorArtReferences(drawingsSection)
	}

	// --- Reference numerals / abstract ---
	refSpecText := detailedDescSection + "\n" + summarySection + "\n" + drawingsSection
	if strings.TrimSpace(refSpecText) != "" {
		for _, p := range analysis.ExtractNumeralNamePairs(refSpecText) {
			n := 0
			for _, ch := range p.Numeral {
				if ch < '0' || ch > '9' {
					break
				}
				n = n*10 + int(ch-'0')
			}
			r.ReferenceNumerals = append(r.ReferenceNumerals, patent.ReferenceNumeral{
				Number:      n,
				ElementName: p.Name,
				Occurrences: 1,
			})
		}
	}

	r.AbstractWordCount = analysis.CountWords(abstractSection)
	if abstractSection != "" {
		r.AbstractStructureGood = analysis.IsSingleParagraphAndFinal(fullText, abstractSection)
		r.AbstractImpliedPhrases = analysis.DetectImpliedPhrases(abstractSection)
		r.AbstractLegalPhraseologyFormatted = analysis.DetectLegalPhraseology(abstractSection)
		r.AbstractLegalPhraseologyItems = analysis.DetectLegalPhraseologyItems(abstractSection)
		r.AbstractMeritLanguageFormatted = analysis.DetectMeritLanguage(abstractSection)
		r.AbstractMeritLanguageItems = analysis.DetectMeritLanguageItems(abstractSection)
	} else {
		r.AbstractStructureGood = true
	}
	r.AbstractHasImpliedPhrase = len(r.AbstractImpliedPhrases) > 0
	r.AbstractText = abstractSection

	// --- Spec checks ---
	r.RequiredSectionsChecks = analysis.CheckRequiredSections(fullText)
	scopeLimitText := strings.Join(nonEmpty(backgroundSection, summarySection, detailedDescSection), " ")
	r.ScopeLimitChecks = analysis.CheckScopeLimitWording(scopeLimitText)
	r.NumeralConsistencyChecks = analysis.CheckNumeralConsistency(scopeLimitText)
	r.FigureXrefChecks = analysis.CheckFigureCrossReferences(drawingsSection, detailedDescSection)
	r.SequenceListingMismatch = analysis.HasSequenceListingMismatch(fullText)

	if crossRefSection != "" {
		r.CrossReferenceCitations = parser.DetectPriorArtCitations(crossRefSection)
	}
	if backgroundSection != "" {
		r.PriorArtCitations = parser.DetectPriorArtCitations(backgroundSection)
	}

	// --- Jurisdiction mismatch + rubric ---
	suggested := parser.DetectJurisdictionMismatch(fullText, "US")
	r.JurisdictionMismatch = suggested != ""
	r.SuggestedJurisdiction = suggested

	reg, err := report.LoadRegistry()
	if err != nil {
		return nil, err
	}
	rd, err := r.reportForGrading(reg)
	if err != nil {
		return nil, err
	}
	allChecks := flatten(rd.SpecificationChecks, rd.ClaimsChecks, rd.DrawingsChecks, rd.AbstractChecks)
	gap := report.CompletenessGap(
		title,
		len(claims) > 0,
		strings.TrimSpace(detailedDescSection) != "" || strings.TrimSpace(backgroundSection) != "",
		r.AbstractWordCount > 0,
	)
	r.RubricGrade = report.ComputeGrade(reg, contract.JurisdictionUS, allChecks, r.FiguresCount > 0, gap)
	return r, nil
}

// reportForGrading builds the ReportData used to ground the grade. The grade is
// computed from exactly the checks the drafter sees, so this runs before the
// rubric is attached.
func (r *Result) reportForGrading(reg *report.Registry) (*contract.ReportData, error) {
	saved := r.RubricGrade
	r.RubricGrade = nil
	rd, err := r.ToReportData(reg)
	r.RubricGrade = saved
	return rd, err
}

func flatten(lists ...[]contract.CheckItem) []contract.CheckItem {
	out := []contract.CheckItem{}
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}

func nonEmpty(xs ...string) []string {
	out := []string{}
	for _, x := range xs {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}
