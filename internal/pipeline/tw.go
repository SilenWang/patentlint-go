package pipeline

import (
	"strings"

	"github.com/SilenWang/patentlint-go/internal/analysis"
	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/docx"
	"github.com/SilenWang/patentlint-go/internal/parser"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/report"
)

// RunTW mirrors patentlint.pipeline._run_tw_pipeline.
func RunTW(data []byte) (*Result, error) {
	loaded, err := parser.LoadTW(data, docx.Limits{})
	if err != nil {
		return nil, err
	}
	likelyPatent, detectionReason := parser.ClassifyDocumentTW(loaded.Paragraphs)
	doc := parser.ExtractTWSections(loaded.Paragraphs, loaded.ParagraphWordNumbers, loaded.ParagraphHasWordNumbers)
	suggested := parser.DetectJurisdictionMismatch(strings.Join(loaded.Paragraphs, "\n"), "TW")

	paraCount := len(doc.ParagraphNumbers)
	if paraCount == 0 {
		paraCount = len(doc.TechnicalField) + len(doc.PriorArt) + len(doc.Disclosure) +
			len(doc.DrawingsDescription) + len(doc.Embodiment)
	}

	specChecks := []contract.CheckItem{}
	specChecks = append(specChecks, analysis.CheckTWRequiredSections(doc)...)
	specChecks = append(specChecks, analysis.CheckTWSectionOrdering(doc)...)
	specChecks = append(specChecks, analysis.CheckTWParagraphNumbering(doc)...)
	specChecks = append(specChecks, analysis.CheckTWParagraphEnding(doc)...)
	specChecks = append(specChecks, analysis.CheckTWBracketFormat(doc)...)
	specChecks = append(specChecks, analysis.CheckTWFigureRefConsistency(doc)...)
	specChecks = append(specChecks, analysis.CheckTWNumeralConsistency(doc)...)
	specChecks = append(specChecks, analysis.CheckTWPatentTypeTerminology(doc)...)
	specChecks = append(specChecks, analysis.CheckTWTitle(doc)...)
	specChecks = append(specChecks, analysis.CheckTWSpecClaimReference(doc)...)
	specChecks = append(specChecks, analysis.CheckTWSymbolTablePresence(doc)...)
	specChecks = append(specChecks, analysis.CheckTWSymbolTableCoverage(doc)...)
	specChecks = append(specChecks, analysis.CheckTWSymbolTableConsistency(doc)...)
	specChecks = append(specChecks, analysis.CheckTWIndigenousTerms(doc)...)

	claimsChecks := []contract.CheckItem{}
	claimsChecks = append(claimsChecks, analysis.CheckTWClaimsSequential(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWDependencyFormat(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWIndependentPreamble(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWSelfDependent(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWCircularDependency(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWForwardDependency(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWSingleSentence(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWRefNumeralParens(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWSubjectConsistency(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWTransitionPhrase(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWCNTerminology(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWSpecDrawingRef(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWMultiDepOnMultiDep(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWMultiDepAlternative(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWTitleSubjectMatch(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWClaimsSymbolTableConsistency(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWConnectionRelationships(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWExcessClaimsCount(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWIndefiniteWording(doc)...)

	twAntecedent := analysis.CheckTWAntecedentBasis(doc)
	twSpecText := strings.Join(concatCN(doc.TechnicalField, doc.PriorArt, doc.Disclosure,
		doc.DrawingsDescription, doc.Embodiment), "\n")
	analysis.AnnotateTermInSpec(twAntecedent, twSpecText)
	twUnsupported := analysis.CheckTWSpecSupport(doc)
	analysis.AttachCrossReferencesTW(twAntecedent, twUnsupported)
	if len(twAntecedent) > 0 {
		claimsChecks = append(claimsChecks, analysis.TWAntecedentTile(twAntecedent, len(doc.Claims)))
	} else {
		claimsChecks = append(claimsChecks, analysis.NewCheck("pass",
			"All referenced terms have antecedent basis.",
			"check.tw.claims.antecedentBasis.pass").Reference("專利法 §26 第2項").Item())
	}
	if len(twUnsupported) > 0 {
		specParaCount := len(doc.TechnicalField) + len(doc.PriorArt) + len(doc.Disclosure) +
			len(doc.DrawingsDescription) + len(doc.Embodiment)
		claimsChecks = append(claimsChecks, analysis.TWSpecSupportTile(twUnsupported, len(doc.Claims), specParaCount))
	} else {
		claimsChecks = append(claimsChecks, analysis.NewCheck("pass",
			"All claim terms supported by the specification.",
			"check.tw.claims.specSupport.pass").Reference("專利法 §26 第2項").Item())
	}

	claimsChecks = append(claimsChecks, analysis.CheckTWMarkushOpenTransition(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWOmnibusClaims(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckTWCRMNonTransitory(doc)...)

	abstractChecks := []contract.CheckItem{}
	abstractChecks = append(abstractChecks, analysis.CheckTWAbstractCharCount(doc)...)
	abstractChecks = append(abstractChecks, analysis.CheckTWAbstractTitleMatch(doc)...)
	abstractChecks = append(abstractChecks, analysis.CheckTWCommercialLanguage(doc)...)
	abstractChecks = append(abstractChecks, analysis.CheckTWRepresentativeDrawing(doc)...)

	specChecks = append(specChecks, analysis.CheckTWSymbolVsRepDrawing(doc)...)

	drawingsChecks := []contract.CheckItem{}
	drawingsChecks = append(drawingsChecks, analysis.CheckTWFigureCount(doc)...)
	drawingsChecks = append(drawingsChecks, analysis.CheckTWFiguresSequential(doc)...)

	r := &Result{
		Jurisdiction:           contract.JurisdictionTW,
		PatentType:             strPtr(string(doc.PatentType)),
		Title:                  doc.Title,
		LikelyPatent:           likelyPatent,
		DetectionReason:        string(detectionReason),
		HasTrackedChanges:      loaded.HasTrackedChanges,
		ParagraphCount:         paraCount,
		Claims:                 doc.Claims,
		IndependentClaimsCount: analysis.CountIndependent(doc.Claims),
		DependentClaimsCount:   analysis.CountDependent(doc.Claims),
		FiguresCount:           len(doc.FigureRefs),
		AbstractWordCount:      doc.AbstractCharCount,
		AbstractText:           doc.AbstractText,
		AntecedentBasisIssues:  twAntecedent,
		UnsupportedTerms:       twUnsupported,

		TWSpecificationChecks: specChecks,
		TWClaimsChecks:        claimsChecks,
		TWAbstractChecks:      abstractChecks,
		TWDrawingsChecks:      drawingsChecks,

		JurisdictionMismatch:  suggested != "",
		SuggestedJurisdiction: suggested,
	}

	reg, err := report.LoadRegistry()
	if err != nil {
		return nil, err
	}
	rd, err := r.reportForGrading(reg)
	if err != nil {
		return nil, err
	}
	allChecks := flatten(rd.SpecificationChecks, rd.ClaimsChecks, rd.DrawingsChecks, rd.AbstractChecks)
	specBody := strings.Join(concatCN(doc.TechnicalField, doc.PriorArt, doc.Disclosure, doc.Embodiment), "")
	gap := report.CompletenessGap(
		doc.Title,
		len(doc.Claims) > 0,
		pystr.Strip(specBody) != "",
		pystr.Strip(doc.AbstractText) != "",
	)
	hasDrawings := len(doc.FigureRefs) > 0 || len(doc.DrawingsDescription) > 0
	r.RubricGrade = report.ComputeGrade(reg, contract.JurisdictionTW, allChecks, hasDrawings, gap)
	return r, nil
}
