package analysis

import (
	"sort"
	"strconv"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/patent"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// Brief Description of Drawings analysis, mirrors patentlint.analysis.drawings.

var figurePattern = rx.MustCompile(
	`(FIG(?:S)?\.?|Figure(?:s)?)\s*(\d+)(?:\(([a-zA-Z])\)|([a-zA-Z]))?`+
		`(?:\s*(?:-|~|to|and|through)\s*(?:(FIG(?:S)?\.?|Figure(?:s)?)\s*)?(\d+)(?:\(([a-zA-Z])\)|([a-zA-Z]))?)?`,
	rx.IgnoreCase)

var (
	trimLeadingNumber = rx.MustCompile(`^\[\d+\]\s*`)
	figureLineStart   = rx.MustCompile(`(?i)^(FIG(?:S)?\.?|Figure(?:s)?)\b`)
	singleFigureMax   = rx.MustCompile(`(?i)(FIG\.?|Fig\.?|Figure)\s*(\d+)`)
	wrongSingleLabel  = rx.MustCompile(`(?i)(FIG\.?|Fig\.?|Figure)\s*1`)
	priorArtInDrawing = rx.MustCompile(`\bart\b|\bconventional\b|\btraditional\b|\bprior art\b`)
)

// truncateToWords keeps the first maxWords whitespace-separated words.
func truncateToWords(line string, maxWords int) string {
	words := pystr.Fields(line)
	if len(words) > maxWords {
		words = words[:maxWords]
	}
	return strings.Join(words, " ")
}

func extractSuffix(parenGroup, bareGroup string) string {
	if parenGroup != "" {
		return strings.ToUpper(parenGroup)
	}
	if bareGroup != "" {
		return strings.ToUpper(bareGroup)
	}
	return ""
}

// CountFigureRange counts figures in a range (FIG. 1-5 or FIG. 2A-2D).
func CountFigureRange(startFig, endFig, startSuffix, endSuffix string) int {
	start, _ := strconv.Atoi(startFig)
	end, _ := strconv.Atoi(endFig)
	if start == end && startSuffix != "" && endSuffix != "" {
		return int(endSuffix[0]) - int(startSuffix[0]) + 1
	}
	return end - start + 1
}

// GetFigureCount counts figures, considering only the first 8 words of each
// line.
func GetFigureCount(text string) int {
	total := 0
	for _, line := range strings.Split(text, "\n") {
		truncated := truncateToWords(line, 8)
		for _, m := range figurePattern.FindAll(truncated) {
			startSuffix := extractSuffix(m.Group(3), m.Group(4))
			endFig := figureGroup(m, 6)
			endSuffix := extractSuffix(m.Group(7), m.Group(8))
			if endFig != "" {
				total += CountFigureRange(m.Group(2), endFig, startSuffix, endSuffix)
			} else {
				total++
			}
		}
	}
	return total
}

// figureGroup reads a capture group, returning "" for a non-participating
// group. regexp2 reports non-participating groups as "" already; the helper
// keeps the call sites readable.
func figureGroup(m *rx.Match, i int) string { return m.Group(i) }

// ExtractFigureReferences returns the ordered figure references from the
// drawings section.
func ExtractFigureReferences(text string) []patent.FigureReference {
	refs := []patent.FigureReference{}
	for _, line := range strings.Split(text, "\n") {
		trimmed := pystr.Strip(trimLeadingNumber.ReplaceAll(line, ""))
		if !figureLineStart.Match(trimmed) {
			continue
		}
		truncated := truncateToWords(trimmed, 8)
		for _, m := range figurePattern.FindAll(truncated) {
			startNum, _ := strconv.Atoi(m.Group(2))
			startSuffix := extractSuffix(m.Group(3), m.Group(4))
			startAlpha := " "
			if startSuffix != "" {
				startAlpha = string(startSuffix[0])
			}
			endFigStr := m.Group(6)
			endSuffix := extractSuffix(m.Group(7), m.Group(8))
			if endFigStr != "" {
				endNum, _ := strconv.Atoi(endFigStr)
				if startNum != endNum {
					for i := startNum; i <= endNum; i++ {
						refs = append(refs, patent.FigureReference{Number: i, Suffix: " "})
					}
				} else if startSuffix != "" && endSuffix != "" {
					for a := int(startAlpha[0]); a <= int(endSuffix[0]); a++ {
						refs = append(refs, patent.FigureReference{Number: startNum, Suffix: string(rune(a))})
					}
				} else {
					refs = append(refs, patent.FigureReference{Number: startNum, Suffix: startAlpha})
				}
			} else {
				refs = append(refs, patent.FigureReference{Number: startNum, Suffix: startAlpha})
			}
		}
	}
	return refs
}

// AreFiguresSequential reports whether figures are listed in order.
func AreFiguresSequential(text string) bool {
	refs := ExtractFigureReferences(text)
	if len(refs) == 0 {
		return true
	}
	prev := refs[0]
	for _, cur := range refs[1:] {
		if cur.Number == prev.Number {
			if !prev.HasSuffix() || !cur.HasSuffix() {
				return false
			}
			if int(cur.Suffix[0]) != int(prev.Suffix[0])+1 {
				return false
			}
		} else if cur.Number != prev.Number+1 {
			return false
		}
		prev = cur
	}
	return true
}

// ComputeMissingFigureNumbers returns the sorted gap list of parent figure
// numbers in 1..max.
func ComputeMissingFigureNumbers(text string) []int {
	refs := ExtractFigureReferences(text)
	if len(refs) == 0 {
		return []int{}
	}
	present := map[int]bool{}
	maxN := 0
	for _, r := range refs {
		present[r.Number] = true
		if r.Number > maxN {
			maxN = r.Number
		}
	}
	out := []int{}
	for i := 1; i <= maxN; i++ {
		if !present[i] {
			out = append(out, i)
		}
	}
	sort.Ints(out)
	return out
}

// ComputeSuffixViolations returns sub-figure suffix ordering violations.
func ComputeSuffixViolations(text string) []*contract.OrderedMap {
	refs := ExtractFigureReferences(text)
	violations := []*contract.OrderedMap{}
	if len(refs) < 2 {
		return violations
	}
	prev := refs[0]
	for _, cur := range refs[1:] {
		if cur.Number == prev.Number {
			if !prev.HasSuffix() || !cur.HasSuffix() {
				violations = append(violations, Obj(
					I("parent", cur.Number),
					S("kind", "missing_suffix"),
					S("first", prev.Suffix),
					S("second", cur.Suffix),
				))
			} else {
				prevOrd := int(prev.Suffix[0])
				curOrd := int(cur.Suffix[0])
				switch {
				case curOrd == prevOrd+1:
					// in order
				case curOrd <= prevOrd:
					violations = append(violations, Obj(
						I("parent", cur.Number),
						S("kind", "out_of_order"),
						S("after", prev.Suffix),
						S("got", cur.Suffix),
					))
				default:
					violations = append(violations, Obj(
						I("parent", cur.Number),
						S("kind", "gap"),
						S("after", prev.Suffix),
						S("expected", string(rune(prevOrd+1))),
						S("got", cur.Suffix),
					))
				}
			}
		}
		prev = cur
	}
	return violations
}

// IsSingleFigure reports exactly one figure (FIG. 1 only).
func IsSingleFigure(text string) bool {
	maxFig := 0
	found := false
	for _, m := range singleFigureMax.FindAll(text) {
		n, _ := strconv.Atoi(m.Group(2))
		if n > maxFig {
			maxFig = n
		}
		found = true
		if n > 1 {
			return false
		}
	}
	return found && maxFig == 1
}

// UsesWrongLabelForSingleFigure reports "FIG. 1" instead of "The Figure".
func UsesWrongLabelForSingleFigure(text string) bool { return wrongSingleLabel.Match(text) }

// ExtractFigureIDs returns every figure identifier in text as a normalized
// set ("1", "2A", "3").
func ExtractFigureIDs(text string) map[string]bool {
	ids := map[string]bool{}
	for _, m := range figurePattern.FindAll(text) {
		startNum, _ := strconv.Atoi(m.Group(2))
		startSuffix := extractSuffix(m.Group(3), m.Group(4))
		endFigStr := m.Group(6)
		endSuffix := extractSuffix(m.Group(7), m.Group(8))
		if endFigStr != "" {
			endNum, _ := strconv.Atoi(endFigStr)
			if startNum == endNum && startSuffix != "" && endSuffix != "" {
				for a := int(startSuffix[0]); a <= int(endSuffix[0]); a++ {
					ids[strconv.Itoa(startNum)+string(rune(a))] = true
				}
			} else {
				for i := startNum; i <= endNum; i++ {
					ids[strconv.Itoa(i)] = true
				}
			}
			continue
		}
		if startSuffix != "" {
			ids[strconv.Itoa(startNum)+startSuffix] = true
		} else {
			ids[strconv.Itoa(startNum)] = true
		}
	}
	return ids
}

func figParentAndSuffix(figID string) (string, string) {
	numPart, alphaPart := "", ""
	for _, r := range figID {
		if r >= '0' && r <= '9' {
			numPart += string(r)
		} else {
			alphaPart += string(r)
		}
	}
	return numPart, alphaPart
}

func reconcileSubfigureCoverage(orphans []string, otherSide map[string]bool) []string {
	otherBareParents := map[string]bool{}
	otherParentsWithSub := map[string]bool{}
	for o := range otherSide {
		p, s := figParentAndSuffix(o)
		if s == "" {
			otherBareParents[p] = true
		} else {
			otherParentsWithSub[p] = true
		}
	}
	kept := []string{}
	for _, figID := range orphans {
		parent, suffix := figParentAndSuffix(figID)
		if suffix != "" {
			if otherBareParents[parent] {
				continue
			}
		} else if otherParentsWithSub[parent] {
			continue
		}
		kept = append(kept, figID)
	}
	return kept
}

// sortFigIDs orders figure ids by (parent number, suffix).
func sortFigIDs(ids []string) []string {
	out := append([]string{}, ids...)
	sort.SliceStable(out, func(i, j int) bool {
		ni, si := figParentAndSuffix(out[i])
		nj, sj := figParentAndSuffix(out[j])
		a, _ := strconv.Atoi(ni)
		b, _ := strconv.Atoi(nj)
		if a != b {
			return a < b
		}
		return si < sj
	})
	return out
}

func setDifference(a, b map[string]bool) []string {
	out := []string{}
	for k := range a {
		if !b[k] {
			out = append(out, k)
		}
	}
	return out
}

func figIDSample(ids map[string]bool) []contract.Value {
	sorted := sortFigIDs(keys(ids))
	if len(sorted) > 5 {
		sorted = sorted[:5]
	}
	return Strs(sorted)
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// CheckFigureCrossReferences compares figure references between the Brief
// Description and the Detailed Description.
func CheckFigureCrossReferences(briefDescription, detailedDescription string) []contract.CheckItem {
	if pystr.Strip(briefDescription) == "" && pystr.Strip(detailedDescription) == "" {
		return []contract.CheckItem{}
	}
	briefFigs := ExtractFigureIDs(briefDescription)
	detailedFigs := ExtractFigureIDs(detailedDescription)
	if len(briefFigs) == 0 && len(detailedFigs) == 0 {
		return []contract.CheckItem{}
	}

	results := []contract.CheckItem{}

	orphanedBrief := reconcileSubfigureCoverage(sortFigIDs(setDifference(briefFigs, detailedFigs)), detailedFigs)
	orphanedDetailed := reconcileSubfigureCoverage(sortFigIDs(setDifference(detailedFigs, briefFigs)), briefFigs)

	if len(orphanedBrief) > 0 {
		figList := strings.Join(orphanedBrief, ", ")
		results = append(results, NewCheck("amend",
			"FIG(s). "+figList+" described in Brief Description of Drawings but not referenced in Detailed Description.",
			"checks.figure_xref_orphaned_brief").
			Details(figList).
			DetailsKey("details.orphanedBriefFigures").
			Params(Obj(S("list", figList))).
			Diag(dx(
				I("orphan_count", len(orphanedBrief)),
				I("total_brief", len(briefFigs)),
				I("total_detailed", len(detailedFigs)),
				V("orphans", Strs(truncateStrings(orphanedBrief, 10))),
				V("brief_figs_sample", figIDSample(briefFigs)),
				V("detailed_figs_sample", figIDSample(detailedFigs)),
			)).Item())
	}

	if len(orphanedDetailed) > 0 {
		figList := strings.Join(orphanedDetailed, ", ")
		results = append(results, NewCheck("amend",
			"FIG(s). "+figList+" referenced in Detailed Description but not described in Brief Description of Drawings.",
			"checks.figure_xref_orphaned_detailed").
			Details(figList).
			DetailsKey("details.orphanedDetailedFigures").
			Params(Obj(S("list", figList))).
			Diag(dx(
				I("orphan_count", len(orphanedDetailed)),
				I("total_brief", len(briefFigs)),
				I("total_detailed", len(detailedFigs)),
				V("orphans", Strs(truncateStrings(orphanedDetailed, 10))),
				V("brief_figs_sample", figIDSample(briefFigs)),
				V("detailed_figs_sample", figIDSample(detailedFigs)),
			)).Item())
	}

	if len(orphanedBrief) == 0 && len(orphanedDetailed) == 0 {
		results = append(results, NewCheck("pass",
			"All figure references are consistent between Brief Description of Drawings and Detailed Description.",
			"checks.figure_xref_pass").Item())
	}
	return results
}

func truncateStrings(xs []string, n int) []string {
	if len(xs) > n {
		return xs[:n]
	}
	return xs
}

// ContainsPriorArtReferences reports prior-art wording in the drawings section.
func ContainsPriorArtReferences(text string) bool { return priorArtInDrawing.Match(text) }
