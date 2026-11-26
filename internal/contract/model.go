// Package contract holds a byte-exact Go model of PatentLint's `ReportData`
// as frozen from patentlint 1.0.0 (models.py). Field order, nullability and
// default values are part of the contract: they are serialized in declaration
// order and no field is omitted.
//
// This package deliberately contains no analysis logic. It is the skeleton
// that later stages populate; its only job today is to prove that the Go
// serializer can reproduce the oracle bytes.
package contract

import "github.com/SilenWang/patentlint-go/internal/jsonenc"

// Jurisdiction mirrors patentlint.models.Jurisdiction (str Enum).
type Jurisdiction string

const (
	JurisdictionUS  Jurisdiction = "US"
	JurisdictionCN  Jurisdiction = "CN"
	JurisdictionTW  Jurisdiction = "TW"
	JurisdictionEPC Jurisdiction = "EPC"
)

// RubricSection mirrors patentlint.models.RubricSection (str Enum).
type RubricSection string

const (
	SectionSpecification         RubricSection = "specification"
	SectionDrawings              RubricSection = "drawings"
	SectionClaims                RubricSection = "claims"
	SectionAntecedentSpecSupport RubricSection = "antecedent_spec_support"
	SectionAbstract              RubricSection = "abstract"
)

// Value is any JSON value that can appear inside a free-form Python dict.
// Supported dynamic types: nil, string, bool, int64, float64, *OrderedMap,
// []Value.
type Value any

// OrderedMap is a JSON object that preserves insertion order, matching a
// Python dict. encoding/json would sort the keys, which is a contract
// violation for details_params / diagnostics / antecedent_basis_issues.
type OrderedMap struct {
	Keys []string
	Vals []Value
}

// NewOrderedMap returns an empty ordered map.
func NewOrderedMap() *OrderedMap { return &OrderedMap{} }

// Set appends or replaces a key, preserving first-insertion order exactly
// like a Python dict.
func (m *OrderedMap) Set(key string, v Value) *OrderedMap {
	for i, k := range m.Keys {
		if k == key {
			m.Vals[i] = v
			return m
		}
	}
	m.Keys = append(m.Keys, key)
	m.Vals = append(m.Vals, v)
	return m
}

// Len reports the number of entries.
func (m *OrderedMap) Len() int {
	if m == nil {
		return 0
	}
	return len(m.Keys)
}

// CheckItem mirrors patentlint.models.CheckItem (8 fields, no span/offset).
type CheckItem struct {
	Status        string
	Message       string
	MessageKey    string
	Details       *string
	DetailsKey    *string
	DetailsParams *OrderedMap
	Reference     *string
	Diagnostics   *OrderedMap
}

// ClaimTreeRow mirrors patentlint.models.ClaimTreeRow.
type ClaimTreeRow struct {
	ClaimID   int64
	ClaimType string
	Chain     string
	ClaimText string
}

// ClaimTreeGroup mirrors patentlint.models.ClaimTreeGroup.
type ClaimTreeGroup struct {
	Label string
	Rows  []ClaimTreeRow
}

// UnsupportedTerm mirrors patentlint.models.UnsupportedTerm.
type UnsupportedTerm struct {
	ClaimNumber  int64
	Phrase       string
	TiersChecked []string
	CrossRef     *string
}

// SectionGrade mirrors patentlint.models.SectionGrade.
type SectionGrade struct {
	Section         RubricSection
	Weight          int64
	EffectiveWeight float64
	Score           int64
	FixCount        int64
	ReviewCount     int64
	PassCount       int64
	Applicable      bool
}

// ImpactItem mirrors patentlint.models.ImpactItem.
type ImpactItem struct {
	MessageKey string
	Section    RubricSection
	Status     string
	Delta      int64
}

// CompletenessGap mirrors patentlint.models.CompletenessGap.
type CompletenessGap struct {
	MissingSections []string
}

// RubricGrade mirrors patentlint.models.RubricGrade.
type RubricGrade struct {
	RubricVersion   string
	Score           int64
	Letter          string
	CapReason       *string
	SectionGrades   []SectionGrade
	ImpactList      []ImpactItem
	CompletenessGap *CompletenessGap
}

// ReportData mirrors patentlint.models.ReportData: 23 top-level fields in
// declaration order.
type ReportData struct {
	Jurisdiction      Jurisdiction
	PatentType        *string
	ParagraphCount    int64
	TotalClaims       int64
	IndependentCount  int64
	DependentCount    int64
	FigureCount       int64
	AbstractWordCount int64

	SpecificationChecks []CheckItem
	ClaimsChecks        []CheckItem
	AbstractChecks      []CheckItem
	DrawingsChecks      []CheckItem

	ClaimTrees            []ClaimTreeGroup
	AntecedentBasisIssues []*OrderedMap
	UnsupportedTerms      []UnsupportedTerm

	LikelyPatent           bool
	PatentDetectionReason  *string
	HasTrackedChanges      bool
	HasScannedFallback     bool
	JurisdictionMismatch   bool
	SuggestedJurisdiction  *string
	EpcUnsupportedLanguage *string

	RubricGrade *RubricGrade
}

// AppendTo writes the report in pydantic declaration order.
func (r *ReportData) AppendTo(e *jsonenc.Encoder) {
	e.BeginObject()
	e.Key("jurisdiction")
	e.String(string(r.Jurisdiction))
	e.Key("patent_type")
	writeStringPtr(e, r.PatentType)
	e.Key("paragraph_count")
	e.Int(r.ParagraphCount)
	e.Key("total_claims")
	e.Int(r.TotalClaims)
	e.Key("independent_count")
	e.Int(r.IndependentCount)
	e.Key("dependent_count")
	e.Int(r.DependentCount)
	e.Key("figure_count")
	e.Int(r.FigureCount)
	e.Key("abstract_word_count")
	e.Int(r.AbstractWordCount)

	e.Key("specification_checks")
	writeCheckItems(e, r.SpecificationChecks)
	e.Key("claims_checks")
	writeCheckItems(e, r.ClaimsChecks)
	e.Key("abstract_checks")
	writeCheckItems(e, r.AbstractChecks)
	e.Key("drawings_checks")
	writeCheckItems(e, r.DrawingsChecks)

	e.Key("claim_trees")
	e.BeginArray()
	for i := range r.ClaimTrees {
		r.ClaimTrees[i].appendTo(e)
	}
	e.EndArray()

	e.Key("antecedent_basis_issues")
	e.BeginArray()
	for _, m := range r.AntecedentBasisIssues {
		writeOrderedMap(e, m)
	}
	e.EndArray()

	e.Key("unsupported_terms")
	e.BeginArray()
	for i := range r.UnsupportedTerms {
		r.UnsupportedTerms[i].appendTo(e)
	}
	e.EndArray()

	e.Key("likely_patent")
	e.Bool(r.LikelyPatent)
	e.Key("patent_detection_reason")
	writeStringPtr(e, r.PatentDetectionReason)
	e.Key("has_tracked_changes")
	e.Bool(r.HasTrackedChanges)
	e.Key("has_scanned_fallback")
	e.Bool(r.HasScannedFallback)
	e.Key("jurisdiction_mismatch")
	e.Bool(r.JurisdictionMismatch)
	e.Key("suggested_jurisdiction")
	writeStringPtr(e, r.SuggestedJurisdiction)
	e.Key("epc_unsupported_language")
	writeStringPtr(e, r.EpcUnsupportedLanguage)

	e.Key("rubric_grade")
	if r.RubricGrade == nil {
		e.Null()
	} else {
		r.RubricGrade.appendTo(e)
	}
	e.EndObject()
}

// MarshalJSON makes ReportData usable with encoding/json consumers while
// keeping the contract writer as the single source of truth.
func (r *ReportData) MarshalJSON() ([]byte, error) {
	return r.Encode(), nil
}

func writeCheckItems(e *jsonenc.Encoder, items []CheckItem) {
	e.BeginArray()
	for i := range items {
		items[i].appendTo(e)
	}
	e.EndArray()
}

func (c *CheckItem) appendTo(e *jsonenc.Encoder) {
	e.BeginObject()
	e.Key("status")
	e.String(c.Status)
	e.Key("message")
	e.String(c.Message)
	e.Key("message_key")
	e.String(c.MessageKey)
	e.Key("details")
	writeStringPtr(e, c.Details)
	e.Key("details_key")
	writeStringPtr(e, c.DetailsKey)
	e.Key("details_params")
	writeOrderedMapPtr(e, c.DetailsParams)
	e.Key("reference")
	writeStringPtr(e, c.Reference)
	e.Key("diagnostics")
	writeOrderedMapPtr(e, c.Diagnostics)
	e.EndObject()
}

func (r *ClaimTreeRow) appendTo(e *jsonenc.Encoder) {
	e.BeginObject()
	e.Key("claim_id")
	e.Int(r.ClaimID)
	e.Key("claim_type")
	e.String(r.ClaimType)
	e.Key("chain")
	e.String(r.Chain)
	e.Key("claim_text")
	e.String(r.ClaimText)
	e.EndObject()
}

func (g *ClaimTreeGroup) appendTo(e *jsonenc.Encoder) {
	e.BeginObject()
	e.Key("label")
	e.String(g.Label)
	e.Key("rows")
	e.BeginArray()
	for i := range g.Rows {
		g.Rows[i].appendTo(e)
	}
	e.EndArray()
	e.EndObject()
}

func (u *UnsupportedTerm) appendTo(e *jsonenc.Encoder) {
	e.BeginObject()
	e.Key("claim_number")
	e.Int(u.ClaimNumber)
	e.Key("phrase")
	e.String(u.Phrase)
	e.Key("tiers_checked")
	e.BeginArray()
	for _, t := range u.TiersChecked {
		e.String(t)
	}
	e.EndArray()
	e.Key("cross_ref")
	writeStringPtr(e, u.CrossRef)
	e.EndObject()
}

func (s *SectionGrade) appendTo(e *jsonenc.Encoder) {
	e.BeginObject()
	e.Key("section")
	e.String(string(s.Section))
	e.Key("weight")
	e.Int(s.Weight)
	e.Key("effective_weight")
	e.Float(s.EffectiveWeight)
	e.Key("score")
	e.Int(s.Score)
	e.Key("fix_count")
	e.Int(s.FixCount)
	e.Key("review_count")
	e.Int(s.ReviewCount)
	e.Key("pass_count")
	e.Int(s.PassCount)
	e.Key("applicable")
	e.Bool(s.Applicable)
	e.EndObject()
}

func (i *ImpactItem) appendTo(e *jsonenc.Encoder) {
	e.BeginObject()
	e.Key("message_key")
	e.String(i.MessageKey)
	e.Key("section")
	e.String(string(i.Section))
	e.Key("status")
	e.String(i.Status)
	e.Key("delta")
	e.Int(i.Delta)
	e.EndObject()
}

func (g *CompletenessGap) appendTo(e *jsonenc.Encoder) {
	e.BeginObject()
	e.Key("missing_sections")
	e.BeginArray()
	for _, s := range g.MissingSections {
		e.String(s)
	}
	e.EndArray()
	e.EndObject()
}

func (r *RubricGrade) appendTo(e *jsonenc.Encoder) {
	e.BeginObject()
	e.Key("rubric_version")
	e.String(r.RubricVersion)
	e.Key("score")
	e.Int(r.Score)
	e.Key("letter")
	e.String(r.Letter)
	e.Key("cap_reason")
	writeStringPtr(e, r.CapReason)
	e.Key("section_grades")
	e.BeginArray()
	for i := range r.SectionGrades {
		r.SectionGrades[i].appendTo(e)
	}
	e.EndArray()
	e.Key("impact_list")
	e.BeginArray()
	for i := range r.ImpactList {
		r.ImpactList[i].appendTo(e)
	}
	e.EndArray()
	e.Key("completeness_gap")
	if r.CompletenessGap == nil {
		e.Null()
	} else {
		r.CompletenessGap.appendTo(e)
	}
	e.EndObject()
}

func writeOrderedMapPtr(e *jsonenc.Encoder, m *OrderedMap) {
	if m == nil {
		e.Null()
		return
	}
	writeOrderedMap(e, m)
}

func writeOrderedMap(e *jsonenc.Encoder, m *OrderedMap) {
	if m == nil {
		e.Null()
		return
	}
	e.BeginObject()
	for i, k := range m.Keys {
		e.Key(k)
		writeValue(e, m.Vals[i])
	}
	e.EndObject()
}

func writeValue(e *jsonenc.Encoder, v Value) {
	switch x := v.(type) {
	case nil:
		e.Null()
	case string:
		e.String(x)
	case bool:
		e.Bool(x)
	case int:
		e.Int(int64(x))
	case int64:
		e.Int(x)
	case float64:
		e.Float(x)
	case *OrderedMap:
		writeOrderedMap(e, x)
	case []Value:
		e.BeginArray()
		for _, item := range x {
			writeValue(e, item)
		}
		e.EndArray()
	default:
		// Unknown dynamic values are a programming error in the caller, but
		// silently emitting null is safer than producing invalid JSON.
		e.Null()
	}
}

// writeStringPtr writes a nullable string: nil becomes JSON null.
func writeStringPtr(e *jsonenc.Encoder, p *string) {
	if p == nil {
		e.Null()
		return
	}
	e.String(*p)
}
