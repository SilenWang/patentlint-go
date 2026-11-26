package pipeline

import (
	"strconv"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/analysis"
	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/patent"
	"github.com/SilenWang/patentlint-go/internal/report"
)

// Result mirrors patentlint.models.AnalysisResult: the flat analysis facts the
// report adapters turn into ReportData.
type Result struct {
	Jurisdiction    contract.Jurisdiction
	PatentType      *string
	Title           string
	LikelyPatent    bool
	DetectionReason string

	HasTrackedChanges  bool
	HasScannedFallback bool

	ParagraphCount          int
	ImproperSpecParagraphs  []int
	ImproperSpecPhrases     string
	ParagraphsSequential    bool
	LastSequentialParagraph int
	MissingEndingParagraphs []int
	SequenceListingMismatch bool
	CrossReferenceText      string
	CrossReferenceCitations string
	PriorArtCitations       string

	FiguresCount               int
	FiguresSequential          bool
	FiguresMissing             []int
	FiguresSuffixViolations    []*contract.OrderedMap
	ContainsPriorArtInDrawings bool
	SingleFigure               bool
	WrongLabelForSingleFigure  bool

	Claims                     []patent.Claim
	RestrictiveAbsoluteClaims  []int
	RestrictiveAbsolutePhrases string
	IndefiniteWordingClaims    []int
	IndefiniteWordingPhrases   string
	IndependentClaimsCount     int
	DependentClaimsCount       int
	ClaimsSequential           bool
	LastSequentialClaim        int
	PunctuationChecks          []contract.CheckItem
	ExcessClaimsChecks         []contract.CheckItem
	MultipleDependentClaims    []int
	ChainedMultiDepClaims      []int
	SelfDependentClaims        []int
	MeansPlusFunctionClaims    []int
	AntecedentBasisIssues      []*contract.OrderedMap
	PreambleChecks             []contract.CheckItem
	TransitionChecks           []contract.CheckItem
	SpecialFormatChecks        []contract.CheckItem
	UnsupportedTerms           []patent.UnsupportedTerm

	ReferenceNumerals        []patent.ReferenceNumeral
	RequiredSectionsChecks   []contract.CheckItem
	FigureXrefChecks         []contract.CheckItem
	ScopeLimitChecks         []contract.CheckItem
	NumeralConsistencyChecks []contract.CheckItem

	AbstractWordCount                 int
	AbstractText                      string
	AbstractStructureGood             bool
	AbstractHasImpliedPhrase          bool
	AbstractImpliedPhrases            []string
	AbstractLegalPhraseologyFormatted string
	AbstractLegalPhraseologyItems     []string
	AbstractMeritLanguageFormatted    string
	AbstractMeritLanguageItems        []string

	JurisdictionMismatch   bool
	SuggestedJurisdiction  string
	EpcUnsupportedLanguage string

	RubricGrade *contract.RubricGrade

	// EPC (G1-G7) pre-computed check lists.
	EpcSpecificationChecks []contract.CheckItem
	EpcClaimsChecks        []contract.CheckItem
	EpcAbstractChecks      []contract.CheckItem
	EpcDrawingsChecks      []contract.CheckItem

	// CN/TW pre-computed check lists.
	CNSpecificationChecks []contract.CheckItem
	CNClaimsChecks        []contract.CheckItem
	CNAbstractChecks      []contract.CheckItem
	CNDrawingsChecks      []contract.CheckItem
	TWSpecificationChecks []contract.CheckItem
	TWClaimsChecks        []contract.CheckItem
	TWAbstractChecks      []contract.CheckItem
	TWDrawingsChecks      []contract.CheckItem
}

// TotalClaims is independent + dependent.
func (r *Result) TotalClaims() int { return r.IndependentClaimsCount + r.DependentClaimsCount }

func (r *Result) specificationChecks() []contract.CheckItem {
	switch r.Jurisdiction {
	case contract.JurisdictionEPC:
		return r.EpcSpecificationChecks
	case contract.JurisdictionCN:
		return r.CNSpecificationChecks
	case contract.JurisdictionTW:
		return r.TWSpecificationChecks
	}
	return r.usSpecificationChecks()
}

func (r *Result) claimsChecks() []contract.CheckItem {
	switch r.Jurisdiction {
	case contract.JurisdictionEPC:
		return r.EpcClaimsChecks
	case contract.JurisdictionCN:
		return r.CNClaimsChecks
	case contract.JurisdictionTW:
		return r.TWClaimsChecks
	}
	return r.usClaimsChecks()
}

func (r *Result) abstractChecks() []contract.CheckItem {
	switch r.Jurisdiction {
	case contract.JurisdictionEPC:
		return r.EpcAbstractChecks
	case contract.JurisdictionCN:
		return r.CNAbstractChecks
	case contract.JurisdictionTW:
		return r.TWAbstractChecks
	}
	return r.usAbstractChecks()
}

func (r *Result) drawingsChecks() []contract.CheckItem {
	switch r.Jurisdiction {
	case contract.JurisdictionEPC:
		return r.EpcDrawingsChecks
	case contract.JurisdictionCN:
		return r.CNDrawingsChecks
	case contract.JurisdictionTW:
		return r.TWDrawingsChecks
	}
	return r.usDrawingsChecks()
}

// ToReportData mirrors AnalysisResult.to_report_data.
func (r *Result) ToReportData(reg *report.Registry) (*contract.ReportData, error) {
	trees, err := r.buildClaimTrees()
	if err != nil {
		return nil, err
	}
	rd := &contract.ReportData{
		Jurisdiction:           r.Jurisdiction,
		PatentType:             r.PatentType,
		ParagraphCount:         int64(r.ParagraphCount),
		TotalClaims:            int64(r.TotalClaims()),
		IndependentCount:       int64(r.IndependentClaimsCount),
		DependentCount:         int64(r.DependentClaimsCount),
		FigureCount:            int64(r.FiguresCount),
		AbstractWordCount:      int64(r.AbstractWordCount),
		SpecificationChecks:    nonNilChecks(r.specificationChecks()),
		ClaimsChecks:           nonNilChecks(r.claimsChecks()),
		AbstractChecks:         nonNilChecks(r.abstractChecks()),
		DrawingsChecks:         nonNilChecks(r.drawingsChecks()),
		ClaimTrees:             trees,
		AntecedentBasisIssues:  nonNilMaps(r.AntecedentBasisIssues),
		UnsupportedTerms:       unsupportedTerms(r.UnsupportedTerms),
		LikelyPatent:           r.LikelyPatent,
		PatentDetectionReason:  nilIfEmpty(r.DetectionReason),
		HasTrackedChanges:      r.HasTrackedChanges,
		HasScannedFallback:     r.HasScannedFallback,
		JurisdictionMismatch:   r.JurisdictionMismatch,
		SuggestedJurisdiction:  nilIfEmpty(r.SuggestedJurisdiction),
		EpcUnsupportedLanguage: nilIfEmpty(r.EpcUnsupportedLanguage),
		RubricGrade:            r.RubricGrade,
	}
	return rd, nil
}

func nonNilChecks(xs []contract.CheckItem) []contract.CheckItem {
	if xs == nil {
		return []contract.CheckItem{}
	}
	return xs
}

func nonNilMaps(xs []*contract.OrderedMap) []*contract.OrderedMap {
	if xs == nil {
		return []*contract.OrderedMap{}
	}
	return xs
}

func unsupportedTerms(xs []patent.UnsupportedTerm) []contract.UnsupportedTerm {
	out := make([]contract.UnsupportedTerm, 0, len(xs))
	for _, ut := range xs {
		tiers := ut.TiersChecked
		if tiers == nil {
			tiers = []string{}
		}
		var cross *string
		if ut.CrossRef != "" {
			c := ut.CrossRef
			cross = &c
		}
		out = append(out, contract.UnsupportedTerm{
			ClaimNumber:  int64(ut.ClaimNumber),
			Phrase:       ut.Phrase,
			TiersChecked: tiers,
			CrossRef:     cross,
		})
	}
	return out
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	v := s
	return &v
}

// buildClaimTrees mirrors AnalysisResult._build_claim_trees: US/EPC split
// apparatus from method claims; other jurisdictions use one group.
func (r *Result) buildClaimTrees() ([]contract.ClaimTreeGroup, error) {
	if len(r.Claims) == 0 {
		return []contract.ClaimTreeGroup{}, nil
	}
	productRows := []contract.ClaimTreeRow{}
	methodRows := []contract.ClaimTreeRow{}
	var err error
	for _, claim := range r.Claims {
		var chain string
		chain, err = analysis.GetDependencyChainSafe(claim, r.Claims)
		if err != nil {
			if ce, ok := err.(*analysis.CycleError); ok {
				return nil, &CycleErrorWrapper{ClaimID: ce.ClaimID}
			}
			return nil, err
		}
		display := strings.ReplaceAll(chain, " → ", " ← ")
		claimType := "Dependent"
		if claim.Independent {
			claimType = "Independent"
		}
		row := contract.ClaimTreeRow{
			ClaimID:   int64(claim.ID),
			ClaimType: claimType,
			Chain:     display,
			ClaimText: claim.Text,
		}
		if claim.MethodClaim {
			methodRows = append(methodRows, row)
		} else {
			productRows = append(productRows, row)
		}
	}
	allRows := len(productRows) + len(methodRows)
	if allRows == 0 {
		return []contract.ClaimTreeGroup{}, nil
	}
	trees := []contract.ClaimTreeGroup{}
	if r.Jurisdiction == contract.JurisdictionUS || r.Jurisdiction == contract.JurisdictionEPC {
		if len(productRows) > 0 {
			trees = append(trees, contract.ClaimTreeGroup{Label: "Apparatus Claims", Rows: productRows})
		}
		if len(methodRows) > 0 {
			trees = append(trees, contract.ClaimTreeGroup{Label: "Method Claims", Rows: methodRows})
		}
		return trees, nil
	}
	return []contract.ClaimTreeGroup{{Label: "Claims", Rows: append(productRows, methodRows...)}}, nil
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// CycleErrorWrapper reports a claim dependency loop as the frozen contract
// error. The oracle raises RecursionError inside _build_claim_trees (via
// get_dependency_chain); us_cycle.docx / epc_cycle.docx freeze that outcome, so
// the Go core must fail the same way rather than overflow its own stack.
type CycleErrorWrapper struct{ ClaimID int }

func (e *CycleErrorWrapper) Error() string {
	return "claim dependency loop: claim " + itoa(e.ClaimID) + " depends on itself transitively"
}
