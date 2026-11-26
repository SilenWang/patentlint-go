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

// RunCN mirrors the CN .docx branch of patentlint.pipeline.analyze_bytes.
func RunCN(data []byte) (*Result, error) {
	loaded, err := parser.LoadCN(data, docx.Limits{})
	if err != nil {
		return nil, err
	}
	allParas := loaded.AllCNParagraphs()
	likelyPatent, detectionReason := parser.ClassifyDocumentCN(allParas)
	doc := parser.ExtractCNSections(loaded.Sections)
	suggested := parser.DetectJurisdictionMismatch(strings.Join(allParas, "\n"), "CN")
	return runCNPipeline(doc, loaded.HasTrackedChanges, likelyPatent, string(detectionReason), suggested)
}

// RunCNXML mirrors the CNIPA XML branch: no detector runs, so the report
// carries likely_patent=true and a null detection reason (the oracle's
// analyse_bytes behaviour).
func RunCNXML(data []byte) (*Result, error) {
	doc, err := parser.ParseCNIPAXML(data)
	if err != nil {
		return nil, err
	}
	return runCNPipeline(doc, false, true, "", "")
}

// RunCNZip mirrors the CNIPA converter-package branch.
func RunCNZip(data []byte) (*Result, error) {
	xmlData, _, err := parser.ExtractCNXMLFromZIP(data, docx.Limits{})
	if err != nil {
		return nil, err
	}
	doc, err := parser.ParseCNIPAXML(xmlData)
	if err != nil {
		return nil, err
	}
	return runCNPipeline(doc, false, true, "", "")
}

func runCNPipeline(doc *parser.CnPatentDocument, hasTrackedChanges, likelyPatent bool, detectionReason, suggested string) (*Result, error) {

	paraCount := len(doc.ParagraphNumbers)
	if paraCount == 0 {
		paraCount = len(doc.TechnicalField) + len(doc.Background) + len(doc.Summary) +
			len(doc.DrawingsDescription) + len(doc.DetailedDescription)
	}

	specChecks := []contract.CheckItem{}
	if hasTrackedChanges {
		specChecks = append(specChecks, analysis.NewCheck("amend",
			"Document contains tracked changes (revisions). Accept or reject all changes before filing.",
			"check.cn.spec.trackedChanges.amend").
			Reference("专利法实施细则 §20").
			Diag(analysis.Obj(analysis.S("reason_code", "tracked_changes_present"))).Item())
	}
	specChecks = append(specChecks, analysis.CheckCNRequiredSections(doc)...)
	specChecks = append(specChecks, analysis.CheckCNSectionOrdering(doc)...)
	specChecks = append(specChecks, analysis.CheckCNParagraphNumbering(doc)...)
	specChecks = append(specChecks, analysis.CheckCNParagraphEnding(doc)...)
	specChecks = append(specChecks, analysis.CheckCNFigureRefConsistency(doc)...)
	specChecks = append(specChecks, analysis.CheckCNNumeralConsistency(doc)...)
	specChecks = append(specChecks, analysis.CheckCNPatentTypeTerminology(doc)...)
	specChecks = append(specChecks, analysis.CheckCNTitle(doc)...)
	specChecks = append(specChecks, analysis.CheckCNSpecClaimReference(doc)...)

	claimsChecks := []contract.CheckItem{}
	claimsChecks = append(claimsChecks, analysis.CheckCNClaimsSequential(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckCNDependencyFormat(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckCNIndependentPreamble(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckCNSelfDependent(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckCNForwardDependency(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckCNSingleSentence(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckCNReferenceNumeralParentheses(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckCNSubjectNameConsistency(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckCNTransitionPhrase(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckCNDependentOrdering(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckCNTWTerminology(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckCNClaimsSpecReference(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckCNMultiMultiDependency(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckCNConnectionRelationships(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckCNExcessClaimsCount(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckCNIndefiniteWording(doc)...)

	antecedent := analysis.CheckCNAntecedentBasis(doc)
	specText := strings.Join(concatCN(doc.TechnicalField, doc.Background, doc.Summary,
		doc.DrawingsDescription, doc.DetailedDescription), "\n")
	analysis.AnnotateTermInSpec(antecedent, specText)
	if len(antecedent) > 0 {
		claimsChecks = append(claimsChecks, analysis.CNAntecedentTile(antecedent, len(doc.Claims)))
	} else {
		claimsChecks = append(claimsChecks, analysis.NewCheck("pass",
			"All referenced terms have antecedent basis.",
			"check.cn.claims.antecedentBasis.pass").Reference("审查指南").Item())
	}

	unsupported := analysis.CheckCNSpecSupport(doc, antecedent)
	analysis.AttachCrossReferencesCN(antecedent, unsupported)
	if len(unsupported) > 0 {
		specParaCount := len(doc.TechnicalField) + len(doc.Background) + len(doc.Summary) +
			len(doc.DrawingsDescription) + len(doc.DetailedDescription)
		claimsChecks = append(claimsChecks, analysis.CNSpecSupportTile(unsupported, len(doc.Claims), specParaCount))
	} else {
		claimsChecks = append(claimsChecks, analysis.NewCheck("pass",
			"All claim terms supported by the specification.",
			"check.cn.claims.specSupport.pass").Reference("专利法 §26 第4款").Item())
	}

	claimsChecks = append(claimsChecks, analysis.CheckCNOmnibusClaims(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckCNMarkushOpenTransition(doc)...)
	claimsChecks = append(claimsChecks, analysis.CheckCNCRMNonTransitory(doc)...)

	abstractChecks := []contract.CheckItem{}
	abstractChecks = append(abstractChecks, analysis.CheckCNAbstractCharCount(doc)...)
	abstractChecks = append(abstractChecks, analysis.CheckCNAbstractTitleMatch(doc)...)
	abstractChecks = append(abstractChecks, analysis.CheckCNCommercialLanguage(doc)...)

	drawingsChecks := []contract.CheckItem{}
	drawingsChecks = append(drawingsChecks, analysis.CheckCNFigureCount(doc)...)
	drawingsChecks = append(drawingsChecks, analysis.CheckCNDrawingsPriorArt(doc)...)
	drawingsChecks = append(drawingsChecks, analysis.CheckCNFiguresSequential(doc)...)

	r := &Result{
		Jurisdiction:           contract.JurisdictionCN,
		PatentType:             strPtr(string(doc.PatentType)),
		Title:                  doc.Title,
		LikelyPatent:           likelyPatent,
		DetectionReason:        detectionReason,
		HasTrackedChanges:      hasTrackedChanges,
		HasScannedFallback:     doc.HasDocPageFallback,
		ParagraphCount:         paraCount,
		Claims:                 doc.Claims,
		IndependentClaimsCount: analysis.CountIndependent(doc.Claims),
		DependentClaimsCount:   analysis.CountDependent(doc.Claims),
		FiguresCount:           doc.FigureCount,
		AbstractWordCount:      doc.AbstractCharCount,
		AbstractText:           doc.AbstractText,
		AntecedentBasisIssues:  analysis.AntecedentMaps(antecedent),
		UnsupportedTerms:       unsupported,

		CNSpecificationChecks: specChecks,
		CNClaimsChecks:        claimsChecks,
		CNAbstractChecks:      abstractChecks,
		CNDrawingsChecks:      drawingsChecks,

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
	specBody := strings.Join(concatCN(doc.TechnicalField, doc.Background, doc.Summary, doc.DetailedDescription), "")
	gap := report.CompletenessGap(
		doc.Title,
		len(doc.Claims) > 0,
		pystr.Strip(specBody) != "",
		pystr.Strip(doc.AbstractText) != "",
	)
	hasDrawings := doc.FigureCount > 0 || len(doc.FigureRefs) > 0
	r.RubricGrade = report.ComputeGrade(reg, contract.JurisdictionCN, allChecks, hasDrawings, gap)
	return r, nil
}

func concatCN(parts ...[]string) []string {
	out := []string{}
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func strPtr(s string) *string { return &s }
