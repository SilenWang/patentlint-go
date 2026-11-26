package pipeline

import (
	"strings"

	"github.com/SilenWang/patentlint-go/internal/analysis"
	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/docx"
	"github.com/SilenWang/patentlint-go/internal/parser"
	"github.com/SilenWang/patentlint-go/internal/report"
)

// RunEPC mirrors patentlint.pipeline._run_epc_pipeline: English EPC drafts,
// G1/G2 for the description, G3 for drawings, G4/G5/G6 for claims, G7 for the
// abstract, then the shared rubric pass.
func RunEPC(data []byte) (*Result, error) {
	loaded, err := LoadUS(data, docx.Limits{})
	if err != nil {
		return nil, err
	}
	fullText := loaded.FullText

	title := parser.ExtractTitleEPC(fullText)
	abstractText := parser.ExtractAbstractSection(fullText)
	abstractWordCount := len(strings.Fields(abstractText))
	claimsSection := parser.ExtractClaimsSection(fullText)
	claims := parser.ParseClaimsEPC(claimsSection)

	specChecks := analysis.RunG1SpecStructureChecks(fullText)
	specChecks = append(specChecks, analysis.RunG2SpecContentChecks(fullText)...)
	drawingsChecks := analysis.RunG3DrawingsChecks(fullText)
	descriptionText := parser.ExtractDescriptionSectionEPC(fullText)
	claimsChecks := analysis.RunG4ClaimsStructureChecks(claims)
	claimsChecks = append(claimsChecks, analysis.RunG5ClaimsCrossJurisdictionChecks(claims)...)
	g6, abIssues, ssTerms := analysis.RunG6Section112Checks(claims, descriptionText)
	claimsChecks = append(claimsChecks, g6...)
	abstractChecks := analysis.RunG7AbstractChecks(abstractText, title)

	figuresCount := len(analysis.ExtractFigureIDs(fullText))
	epcUnsupported := parser.DetectEPCUnsupportedLanguage(fullText)
	suggested := parser.DetectJurisdictionMismatch(fullText, "EPC")

	// The walkers annotate findings against the description and cross-link the
	// two finding families exactly as the US pipeline does.
	analysis.AnnotateTermInSpec(abIssues, descriptionText)
	analysis.AttachCrossReferences(abIssues, ssTerms)

	r := &Result{
		Jurisdiction:           contract.JurisdictionEPC,
		Title:                  title,
		LikelyPatent:           true,
		HasTrackedChanges:      loaded.HasTrackedChanges,
		Claims:                 claims,
		IndependentClaimsCount: analysis.CountIndependent(claims),
		DependentClaimsCount:   analysis.CountDependent(claims),
		AntecedentBasisIssues:  abIssues,
		UnsupportedTerms:       ssTerms,
		AbstractWordCount:      abstractWordCount,
		AbstractText:           abstractText,
		// figure_count is intentionally not populated: the oracle's EPC result
		// never assigns AnalysisResult.figures_count, so the report carries 0
		// while the G3 figureCount check reports the real count.

		JurisdictionMismatch:   suggested != "",
		SuggestedJurisdiction:  suggested,
		EpcUnsupportedLanguage: epcUnsupported,
		EpcSpecificationChecks: specChecks,
		EpcClaimsChecks:        claimsChecks,
		EpcAbstractChecks:      abstractChecks,
		EpcDrawingsChecks:      drawingsChecks,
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
	gap := report.CompletenessGap(
		title,
		len(claims) > 0,
		strings.TrimSpace(descriptionText) != "",
		strings.TrimSpace(abstractText) != "",
	)
	r.RubricGrade = report.ComputeGrade(reg, contract.JurisdictionEPC, allChecks, figuresCount > 0, gap)
	return r, nil
}
