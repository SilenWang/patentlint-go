package report

import (
	"math"
	"sort"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
)

// Rubric scoring, mirrors patentlint.rubric: a deterministic aggregation of
// FIX/REVIEW/PASS findings into a letter grade. No judgment, no heuristics -
// same draft, same grade.

const (
	// RubricVersion is the frozen rubric version string.
	RubricVersion = "1.0"
	// FixDeduction is the per-FIX deduction on the 0-100 section scale.
	FixDeduction = 15
	// ReviewDeduction is the per-REVIEW deduction.
	ReviewDeduction = 3
)

// Section weights (jurisdiction-uniform, sum to 100).
var sectionWeights = map[contract.RubricSection]int{
	contract.SectionSpecification:         20,
	contract.SectionDrawings:              10,
	contract.SectionClaims:                45,
	contract.SectionAntecedentSpecSupport: 15,
	contract.SectionAbstract:              10,
}

// sectionOrder is the RubricSection enum declaration order.
var sectionOrder = []contract.RubricSection{
	contract.SectionSpecification,
	contract.SectionDrawings,
	contract.SectionClaims,
	contract.SectionAntecedentSpecSupport,
	contract.SectionAbstract,
}

// advisoryReviewKeys are informational REVIEWs: visible, zero grade impact.
var advisoryReviewKeys = map[string]bool{
	"check.spec.crossReference.verify":         true,
	"check.spec.priorArt.verify":               true,
	"check.drawings.priorArt.verify":           true,
	"check.claims.multipleDependent.verify":    true,
	"claims.jepsonPriorArt":                    true,
	"check.cn.drawings.priorArt.verify":        true,
	"check.tw.spec.indigenousTerms.verify":     true,
	"check.claims.antecedentBasis.verify":      true,
	"check.cn.claims.antecedentBasis.verify":   true,
	"check.tw.claims.antecedentBasis.verify":   true,
	"check.epc.claims.antecedentBasis.verify":  true,
	"checks.spec_support_unsupported_terms":    true,
	"check.cn.claims.specSupport.verify":       true,
	"check.tw.claims.specSupport.verify":       true,
	"check.epc.claims.specSupport.verify":      true,
	"check.spec.numeralConsistency.verify":     true,
	"check.cn.spec.numeralConsistency.verify":  true,
	"check.tw.spec.numeralConsistency.verify":  true,
	"check.epc.spec.numeralConsistency.verify": true,
}

var antecedentSpecSupportPrefixes = []string{
	"check.claims.antecedentBasis.",
	"check.cn.claims.antecedentBasis.",
	"check.tw.claims.antecedentBasis.",
	"check.epc.claims.antecedentBasis.",
	"checks.spec_support_",
	"check.cn.claims.specSupport.",
	"check.tw.claims.specSupport.",
	"check.epc.claims.specSupport.",
}

var drawingsKeyPrefixesFromOtherBuckets = []string{
	"check.cn.spec.figureRefConsistency.",
	"check.tw.spec.figureRefConsistency.",
	"check.epc.spec.figureRefConsistency.",
	"check.tw.spec.symbolTablePresence.",
	"check.tw.spec.symbolTableConsistency.",
	"check.tw.crossRef.symbolVsRepDrawing.",
	"check.tw.claims.symbolTableConsistency.",
}

var requiredSectionsAmendKeys = map[string]bool{
	"checks.required_sections_missing":      true,
	"check.cn.spec.requiredSections.amend":  true,
	"check.tw.spec.requiredSections.amend":  true,
	"check.epc.spec.requiredSections.amend": true,
}

var drawingsRelatedSectionLabels = map[string]bool{
	"圖式簡單說明":                            true,
	"符號說明":                              true,
	"附图说明":                              true,
	"Brief Description of the Drawings": true,
}

// SectionForMessageKey maps a message key to its rubric section.
func SectionForMessageKey(reg *Registry, messageKey string) contract.RubricSection {
	if messageKey == "" {
		return contract.SectionSpecification
	}
	for _, p := range antecedentSpecSupportPrefixes {
		if strings.HasPrefix(messageKey, p) {
			return contract.SectionAntecedentSpecSupport
		}
	}
	for _, p := range drawingsKeyPrefixesFromOtherBuckets {
		if strings.HasPrefix(messageKey, p) {
			return contract.SectionDrawings
		}
	}
	entry, ok := reg.Lookup(messageKey)
	if !ok {
		return contract.SectionSpecification
	}
	switch entry.Bucket {
	case BucketSpec:
		return contract.SectionSpecification
	case BucketDrawings:
		return contract.SectionDrawings
	case BucketAbstract:
		return contract.SectionAbstract
	}
	return contract.SectionClaims
}

// SectionForCheck adds payload-aware routing for the monolithic
// requiredSections.amend check.
func SectionForCheck(reg *Registry, check contract.CheckItem) contract.RubricSection {
	key := check.MessageKey
	if requiredSectionsAmendKeys[key] && isDrawingsOnlyRequiredSections(check) {
		return contract.SectionDrawings
	}
	return SectionForMessageKey(reg, key)
}

func isDrawingsOnlyRequiredSections(check contract.CheckItem) bool {
	if check.DetailsParams == nil {
		return false
	}
	var sectionsValue contract.Value
	found := false
	for i, k := range check.DetailsParams.Keys {
		if k == "sections" {
			sectionsValue = check.DetailsParams.Vals[i]
			found = true
		}
	}
	if !found || sectionsValue == nil {
		return false
	}
	var labels []string
	switch v := sectionsValue.(type) {
	case string:
		for _, s := range strings.Split(v, ",") {
			if t := strings.TrimSpace(s); t != "" {
				labels = append(labels, t)
			}
		}
	case []contract.Value:
		for _, s := range v {
			if str, ok := s.(string); ok && str != "" {
				labels = append(labels, strings.TrimSpace(str))
			}
		}
	default:
		return false
	}
	if len(labels) == 0 {
		return false
	}
	for _, l := range labels {
		if !drawingsRelatedSectionLabels[l] {
			return false
		}
	}
	return true
}

// ComputeSectionScore returns 100 minus per-finding deductions, floored at 0.
func ComputeSectionScore(fixCount, reviewCount int) int64 {
	s := 100 - FixDeduction*fixCount - ReviewDeduction*reviewCount
	if s < 0 {
		return 0
	}
	return int64(s)
}

// LetterForScore maps a 0-100 score to a letter grade.
func LetterForScore(score int64) string {
	switch {
	case score >= 93:
		return "A"
	case score >= 90:
		return "A-"
	case score >= 87:
		return "B+"
	case score >= 83:
		return "B"
	case score >= 80:
		return "B-"
	case score >= 77:
		return "C+"
	case score >= 73:
		return "C"
	case score >= 70:
		return "C-"
	case score >= 67:
		return "D+"
	case score >= 63:
		return "D"
	case score >= 60:
		return "D-"
	}
	return "F"
}

// GateCapForFixCount applies the FIX-count gate.
func GateCapForFixCount(fixCount int) (int64, string) {
	switch fixCount {
	case 0:
		return 100, ""
	case 1:
		return 92, "1 FIX caps grade at A-"
	case 2:
		return 87, "2 FIX cap grade at B+"
	case 3:
		return 82, "3 FIX cap grade at B-"
	case 4:
		return 77, "4 FIX cap grade at C+"
	case 5:
		return 72, "5 FIX cap grade at C-"
	case 6:
		return 67, "6 FIX cap grade at D+"
	}
	return 59, itoa(fixCount) + " FIX cap grade at F"
}

// CompletenessGap reports which universally-required sections are empty.
func CompletenessGap(title string, hasClaims, hasSpecBody, hasAbstract bool) *contract.CompletenessGap {
	missing := []string{}
	if strings.TrimSpace(title) == "" {
		missing = append(missing, "title")
	}
	if !hasClaims {
		missing = append(missing, "claims")
	}
	if !hasSpecBody {
		missing = append(missing, "specification")
	}
	if !hasAbstract {
		missing = append(missing, "abstract")
	}
	if len(missing) == 0 {
		return nil
	}
	return &contract.CompletenessGap{MissingSections: missing}
}

// Applicability decides whether a section counts for this document.
func Applicability(jurisdiction contract.Jurisdiction, hasDrawings bool) map[contract.RubricSection]bool {
	app := map[contract.RubricSection]bool{
		contract.SectionSpecification:         true,
		contract.SectionClaims:                true,
		contract.SectionAntecedentSpecSupport: true,
		contract.SectionAbstract:              true,
		contract.SectionDrawings:              hasDrawings,
	}
	_ = jurisdiction // the applicability matrix is jurisdiction-uniform today
	return app
}

// ComputeGrade builds the rubric grade.
func ComputeGrade(reg *Registry, jurisdiction contract.Jurisdiction, allChecks []contract.CheckItem, hasDrawings bool, gap *contract.CompletenessGap) *contract.RubricGrade {
	if gap != nil && len(gap.MissingSections) > 0 {
		return &contract.RubricGrade{RubricVersion: RubricVersion, Score: 0, Letter: "-", CompletenessGap: gap}
	}

	fix := map[contract.RubricSection]int64{}
	review := map[contract.RubricSection]int64{}
	pass := map[contract.RubricSection]int64{}
	for _, c := range allChecks {
		section := SectionForCheck(reg, c)
		switch c.Status {
		case "amend":
			fix[section]++
		case "verify":
			if advisoryReviewKeys[c.MessageKey] {
				pass[section]++
			} else {
				review[section]++
			}
		case "pass":
			pass[section]++
		}
	}

	applicable := Applicability(jurisdiction, hasDrawings)
	totalApplicableWeight := 0
	for _, s := range sectionOrder {
		if applicable[s] {
			totalApplicableWeight += sectionWeights[s]
		}
	}
	if totalApplicableWeight == 0 {
		totalApplicableWeight = 1
	}

	grades := make([]contract.SectionGrade, 0, len(sectionOrder))
	overallWeighted := 0.0
	var totalFix int64
	for _, section := range sectionOrder {
		weight := sectionWeights[section]
		isApplicable := applicable[section]
		fixN := fix[section]
		revN := review[section]
		passN := pass[section]
		var secScore int64
		effectiveWeight := 0.0
		if isApplicable {
			secScore = ComputeSectionScore(int(fixN), int(revN))
			effectiveWeight = float64(weight) * 100 / float64(totalApplicableWeight)
			overallWeighted += float64(secScore) * (float64(weight) / float64(totalApplicableWeight))
			totalFix += fixN
		}
		grades = append(grades, contract.SectionGrade{
			Section:         section,
			Weight:          int64(weight),
			EffectiveWeight: pyRound1(effectiveWeight),
			Score:           secScore,
			FixCount:        fixN,
			ReviewCount:     revN,
			PassCount:       passN,
			Applicable:      isApplicable,
		})
	}

	// Floor rather than round: any non-zero deduction must visibly drop the
	// score below 100.
	overallScore := int64(overallWeighted)
	capMax, capReason := GateCapForFixCount(int(totalFix))
	finalScore := overallScore
	if capMax < finalScore {
		finalScore = capMax
	}
	var surfaced *string
	if capReason != "" && overallScore > capMax {
		r := capReason
		surfaced = &r
	}

	return &contract.RubricGrade{
		RubricVersion:   RubricVersion,
		Score:           finalScore,
		Letter:          LetterForScore(finalScore),
		CapReason:       surfaced,
		SectionGrades:   grades,
		ImpactList:      computeImpactList(reg, applicable, totalApplicableWeight, allChecks),
		CompletenessGap: nil,
	}
}

func computeImpactList(reg *Registry, applicable map[contract.RubricSection]bool, totalApplicableWeight int, allChecks []contract.CheckItem) []contract.ImpactItem {
	items := []contract.ImpactItem{}
	for _, check := range allChecks {
		if check.Status != "amend" && check.Status != "verify" {
			continue
		}
		if check.Status == "verify" && advisoryReviewKeys[check.MessageKey] {
			continue
		}
		section := SectionForCheck(reg, check)
		if !applicable[section] {
			continue
		}
		deduction := FixDeduction
		if check.Status == "verify" {
			deduction = ReviewDeduction
		}
		renorm := 0.0
		if totalApplicableWeight != 0 {
			renorm = float64(sectionWeights[section]) / float64(totalApplicableWeight)
		}
		delta := int64(pyRound(float64(deduction) * renorm))
		items = append(items, contract.ImpactItem{
			MessageKey: check.MessageKey,
			Section:    section,
			Status:     check.Status,
			Delta:      delta,
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Delta != items[j].Delta {
			return items[i].Delta > items[j].Delta
		}
		return items[i].MessageKey < items[j].MessageKey
	})
	if len(items) > 3 {
		items = items[:3]
	}
	return items
}

// pyRound implements CPython's round() for one decimal place
// (round-half-to-even), which differs from math.Round.
func pyRound1(v float64) float64 {
	return pyRoundN(v, 1)
}

func pyRound(v float64) float64 { return pyRoundN(v, 0) }

func pyRoundN(v float64, digits int) float64 {
	mult := math.Pow(10, float64(digits))
	scaled := v * mult
	floor := math.Floor(scaled)
	diff := scaled - floor
	var rounded float64
	switch {
	case diff > 0.5:
		rounded = floor + 1
	case diff < 0.5:
		rounded = floor
	default:
		// Halfway: round to even, like CPython's correctly-rounded dtoa path.
		if math.Mod(floor, 2) == 0 {
			rounded = floor
		} else {
			rounded = floor + 1
		}
	}
	return rounded / mult
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
