package contract

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/SilenWang/patentlint-go/internal/jsonenc"
)

// LoadReportData parses a normalized oracle report into the contract model
// without losing insertion order.
//
// encoding/json cannot be used for this: it decodes objects into maps, which
// drops key order, and key order is part of the contract (Python dicts are
// ordered and pydantic serializes in dict order). This loader walks the
// token stream and builds OrderedMap values instead.
func LoadReportData(data []byte) (*ReportData, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	m, ok := v.(*OrderedMap)
	if !ok {
		return nil, fmt.Errorf("report root is %T, want object", v)
	}
	return reportFromMap(m)
}

func decodeValue(dec *json.Decoder) (Value, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			m := NewOrderedMap()
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, ok := kt.(string)
				if !ok {
					return nil, fmt.Errorf("object key is %T", kt)
				}
				val, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				m.Set(key, val)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return m, nil
		case '[':
			arr := []Value{}
			for dec.More() {
				val, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, val)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return arr, nil
		}
		return nil, fmt.Errorf("unexpected delim %v", t)
	case string:
		return t, nil
	case bool:
		return t, nil
	case nil:
		return nil, nil
	case json.Number:
		// Keep integers as int64 and everything else as float64 so the
		// contract writer emits the same literal as pydantic.
		if i, err := t.Int64(); err == nil {
			return i, nil
		}
		f, err := t.Float64()
		if err != nil {
			return nil, err
		}
		return f, nil
	}
	return nil, fmt.Errorf("unexpected token %T", tok)
}

func get(m *OrderedMap, key string) (Value, bool) {
	for i, k := range m.Keys {
		if k == key {
			return m.Vals[i], true
		}
	}
	return nil, false
}

func mustGet(m *OrderedMap, key string) Value {
	v, ok := get(m, key)
	if !ok {
		panic(fmt.Sprintf("contract: missing key %q", key))
	}
	return v
}

func asString(v Value) string {
	switch x := v.(type) {
	case string:
		return x
	default:
		panic(fmt.Sprintf("contract: want string, got %T", v))
	}
}

func asStringPtr(v Value) *string {
	if v == nil {
		return nil
	}
	s := asString(v)
	return &s
}

func asInt(v Value) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			panic(fmt.Sprintf("contract: %v", err))
		}
		return i
	default:
		panic(fmt.Sprintf("contract: want integer, got %T", v))
	}
}

func asFloat(v Value) float64 {
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()
		if err != nil {
			panic(fmt.Sprintf("contract: %v", err))
		}
		return f
	case int64:
		return float64(n)
	case float64:
		return n
	default:
		panic(fmt.Sprintf("contract: want number, got %T", v))
	}
}

func asBool(v Value) bool {
	b, ok := v.(bool)
	if !ok {
		panic(fmt.Sprintf("contract: want bool, got %T", v))
	}
	return b
}

func asArray(v Value) []Value {
	if v == nil {
		return nil
	}
	a, ok := v.([]Value)
	if !ok {
		panic(fmt.Sprintf("contract: want array, got %T", v))
	}
	return a
}

func asMap(v Value) *OrderedMap {
	if v == nil {
		return nil
	}
	m, ok := v.(*OrderedMap)
	if !ok {
		panic(fmt.Sprintf("contract: want object, got %T", v))
	}
	return m
}

func reportFromMap(m *OrderedMap) (*ReportData, error) {
	rd := &ReportData{
		Jurisdiction:           Jurisdiction(asString(mustGet(m, "jurisdiction"))),
		PatentType:             asStringPtr(mustGet(m, "patent_type")),
		ParagraphCount:         asInt(mustGet(m, "paragraph_count")),
		TotalClaims:            asInt(mustGet(m, "total_claims")),
		IndependentCount:       asInt(mustGet(m, "independent_count")),
		DependentCount:         asInt(mustGet(m, "dependent_count")),
		FigureCount:            asInt(mustGet(m, "figure_count")),
		AbstractWordCount:      asInt(mustGet(m, "abstract_word_count")),
		LikelyPatent:           asBool(mustGet(m, "likely_patent")),
		PatentDetectionReason:  asStringPtr(mustGet(m, "patent_detection_reason")),
		HasTrackedChanges:      asBool(mustGet(m, "has_tracked_changes")),
		HasScannedFallback:     asBool(mustGet(m, "has_scanned_fallback")),
		JurisdictionMismatch:   asBool(mustGet(m, "jurisdiction_mismatch")),
		SuggestedJurisdiction:  asStringPtr(mustGet(m, "suggested_jurisdiction")),
		EpcUnsupportedLanguage: asStringPtr(mustGet(m, "epc_unsupported_language")),
	}
	for _, k := range []string{"specification_checks", "claims_checks", "abstract_checks", "drawings_checks"} {
		items, err := checkItemsFrom(asArray(mustGet(m, k)))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", k, err)
		}
		switch k {
		case "specification_checks":
			rd.SpecificationChecks = items
		case "claims_checks":
			rd.ClaimsChecks = items
		case "abstract_checks":
			rd.AbstractChecks = items
		case "drawings_checks":
			rd.DrawingsChecks = items
		}
	}
	for _, v := range asArray(mustGet(m, "claim_trees")) {
		g := asMap(v)
		group := ClaimTreeGroup{Label: asString(mustGet(g, "label"))}
		for _, rv := range asArray(mustGet(g, "rows")) {
			r := asMap(rv)
			group.Rows = append(group.Rows, ClaimTreeRow{
				ClaimID:   asInt(mustGet(r, "claim_id")),
				ClaimType: asString(mustGet(r, "claim_type")),
				Chain:     asString(mustGet(r, "chain")),
				ClaimText: asString(mustGet(r, "claim_text")),
			})
		}
		rd.ClaimTrees = append(rd.ClaimTrees, group)
	}
	for _, v := range asArray(mustGet(m, "antecedent_basis_issues")) {
		rd.AntecedentBasisIssues = append(rd.AntecedentBasisIssues, asMap(v))
	}
	for _, v := range asArray(mustGet(m, "unsupported_terms")) {
		u := asMap(v)
		term := UnsupportedTerm{
			ClaimNumber: asInt(mustGet(u, "claim_number")),
			Phrase:      asString(mustGet(u, "phrase")),
			CrossRef:    asStringPtr(mustGet(u, "cross_ref")),
		}
		for _, t := range asArray(mustGet(u, "tiers_checked")) {
			term.TiersChecked = append(term.TiersChecked, asString(t))
		}
		rd.UnsupportedTerms = append(rd.UnsupportedTerms, term)
	}
	if rg := mustGet(m, "rubric_grade"); rg != nil {
		grade, err := rubricFrom(asMap(rg))
		if err != nil {
			return nil, err
		}
		rd.RubricGrade = grade
	}
	return rd, nil
}

func checkItemsFrom(arr []Value) ([]CheckItem, error) {
	items := make([]CheckItem, 0, len(arr))
	for _, v := range arr {
		m := asMap(v)
		items = append(items, CheckItem{
			Status:        asString(mustGet(m, "status")),
			Message:       asString(mustGet(m, "message")),
			MessageKey:    asString(mustGet(m, "message_key")),
			Details:       asStringPtr(mustGet(m, "details")),
			DetailsKey:    asStringPtr(mustGet(m, "details_key")),
			DetailsParams: asMap(mustGet(m, "details_params")),
			Reference:     asStringPtr(mustGet(m, "reference")),
			Diagnostics:   asMap(mustGet(m, "diagnostics")),
		})
	}
	return items, nil
}

func rubricFrom(m *OrderedMap) (*RubricGrade, error) {
	g := &RubricGrade{
		RubricVersion: asString(mustGet(m, "rubric_version")),
		Score:         asInt(mustGet(m, "score")),
		Letter:        asString(mustGet(m, "letter")),
		CapReason:     asStringPtr(mustGet(m, "cap_reason")),
	}
	for _, v := range asArray(mustGet(m, "section_grades")) {
		s := asMap(v)
		g.SectionGrades = append(g.SectionGrades, SectionGrade{
			Section:         RubricSection(asString(mustGet(s, "section"))),
			Weight:          asInt(mustGet(s, "weight")),
			EffectiveWeight: asFloat(mustGet(s, "effective_weight")),
			Score:           asInt(mustGet(s, "score")),
			FixCount:        asInt(mustGet(s, "fix_count")),
			ReviewCount:     asInt(mustGet(s, "review_count")),
			PassCount:       asInt(mustGet(s, "pass_count")),
			Applicable:      asBool(mustGet(s, "applicable")),
		})
	}
	for _, v := range asArray(mustGet(m, "impact_list")) {
		i := asMap(v)
		g.ImpactList = append(g.ImpactList, ImpactItem{
			MessageKey: asString(mustGet(i, "message_key")),
			Section:    RubricSection(asString(mustGet(i, "section"))),
			Status:     asString(mustGet(i, "status")),
			Delta:      asInt(mustGet(i, "delta")),
		})
	}
	if cg := mustGet(m, "completeness_gap"); cg != nil {
		c := asMap(cg)
		gap := &CompletenessGap{}
		for _, s := range asArray(mustGet(c, "missing_sections")) {
			gap.MissingSections = append(gap.MissingSections, asString(s))
		}
		g.CompletenessGap = gap
	}
	return g, nil
}

// Encode is the canonical serializer used by the tests and the oracle check
// command.
func (r *ReportData) Encode() []byte {
	e := jsonenc.New()
	r.AppendTo(e)
	return e.Bytes()
}
