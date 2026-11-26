package analysis

import (
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/parser"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// EPC specification checks (G1 structure + G2 content), mirrors
// patentlint.analysis.epc_specification.

var (
	epcDescriptionOrder = []string{
		"technical_field", "background_art", "summary", "drawings_description", "detailed_description",
	}

	epcOrderTechnicalField = rx.MustCompile(
		`^[ \t]*(?:TECHNICAL\s+FIELD|FIELD\s+OF\s+THE\s+(?:INVENTION|DISCLOSURE))[ \t]*$`,
		rx.Multiline|rx.IgnoreCase)
	epcOrderBackground = rx.MustCompile(
		`^[ \t]*BACKGROUND(?:\s+(?:OF\s+(?:THE\s+)?)?(?:DISCLOSURE|INVENTION|ART))?[ \t]*$`,
		rx.Multiline|rx.IgnoreCase)
	epcOrderSummary = rx.MustCompile(
		`^[ \t]*(?:BRIEF\s+)?SUMMARY(?:\s+OF\s+(?:THE\s+)?(?:INVENTION|DISCLOSURE))?[ \t]*$`,
		rx.Multiline|rx.IgnoreCase)
	epcOrderDrawings = rx.MustCompile(
		`^[ \t]*(?:BRIEF\s+)?DESCRIPTION\s+OF\s+(?:THE\s+)?(?:DRAWINGS|FIGURES)[ \t]*$`,
		rx.Multiline|rx.IgnoreCase)
	epcOrderDisclosure = rx.MustCompile(
		`^[ \t]*DISCLOSURE\s+OF\s+(?:THE\s+)?INVENTION[ \t]*$`,
		rx.Multiline|rx.IgnoreCase)
	epcOrderDetailed = rx.MustCompile(
		`^[ \t]*DETAILED\s+DESCRIPTION(?:\s+.*)?[ \t]*$`,
		rx.Multiline|rx.IgnoreCase)

	epcParaNumber = rx.MustCompile(`\[(\d{4})\]`)
	epcFigurePara = rx.MustCompile(`^\[\d+\]|^FIG\.\s*\d+\w?|^Fig\.\s*\d+\w?`)

	epcClaimReference = rx.MustCompile(
		`\b(?:as\s+claimed\s+in\s+claims?\s+\d+`+
			`|according\s+to\s+claims?\s+\d+`+
			`|in\s+claims?\s+\d+(?:\s+to\s+\d+)?\s+(?:above|herein|specifies|recites|requires|provides|states)`+
			`|claims?\s+\d+(?:\s+to\s+\d+)?\s+(?:above|specifies|recites|requires|provides|states)`+
			`|recited\s+in\s+claims?\s+\d+`+
			`|set\s+forth\s+in\s+claims?\s+\d+)\b`,
		rx.IgnoreCase)
)

// CheckTitleRequiredEPC verifies a title is present (Rule 41(2)(b) EPC).
func CheckTitleRequiredEPC(fullText string) []contract.CheckItem {
	title := parser.ExtractTitleEPC(fullText)
	if title == "" {
		return checked(NewCheck("amend",
			"Title missing - EPC Rule 41(2)(b) requires a title of the invention.",
			"check.epc.spec.titleRequired.amend").
			Reference("Rule 41(2)(b) EPC").
			Diag(dx(I("title_charlen", 0))))
	}
	if n := len([]rune(title)); n > 500 {
		return checked(NewCheck("verify",
			"Title appears unusually long; verify it identifies the invention concisely.",
			"check.epc.spec.titleRequired.verify").
			Params(Obj(S("count", itoa(n)))).
			Reference("Rule 41(2)(b) EPC").
			Diag(dx(I("title_charlen", n))))
	}
	return checked(NewCheck("pass",
		"Title present per EPC Rule 41(2)(b).",
		"check.epc.spec.titleRequired.pass").
		Reference("Rule 41(2)(b) EPC"))
}

// CheckRequiredSectionsEPC verifies Art. 78(1) + Rule 41 + Rule 42(1) sections.
func CheckRequiredSectionsEPC(fullText string) []contract.CheckItem {
	descriptionPresent := parser.ExtractTechnicalFieldSectionEPC(fullText) != "" ||
		parser.ExtractBackgroundSection(fullText) != "" ||
		parser.ExtractSummarySection(fullText) != "" ||
		parser.ExtractDetailedDescriptionSection(fullText) != ""

	ordered := []struct {
		name string
		ok   bool
	}{
		{"Title", parser.ExtractTitleEPC(fullText) != ""},
		{"Description", descriptionPresent},
		{"Claims", parser.ExtractClaimsSection(fullText) != ""},
		{"Abstract", parser.ExtractAbstractSection(fullText) != ""},
	}
	missing := []string{}
	for _, s := range ordered {
		if !s.ok {
			missing = append(missing, s.name)
		}
	}
	if len(missing) > 0 {
		items := make([]*contract.OrderedMap, 0, len(missing))
		for _, name := range missing {
			items = append(items, Obj(S("kind", "section"), S("token", name)))
		}
		return checked(NewCheck("amend",
			"Missing required sections per EPC Art. 78(1): "+strings.Join(missing, ", ")+".",
			"check.epc.spec.requiredSections.amend").
			Details(strings.Join(missing, ", ")).
			DetailsKey("details.missingSections").
			Params(Obj(
				S("list", strings.Join(missing, ", ")),
				S("sections", strings.Join(missing, ", ")),
				V("flagged_phrases", Obj(V("items", Objs(items)))),
			)).
			Reference("Art. 78(1) EPC; Rule 41(2)(b) EPC; Rule 42(1) EPC; Rule 47 EPC").
			Diag(dx(
				I("missing_count", len(missing)),
				V("missing_sections", Strs(missing)),
				S("first_missing", missing[0]),
			)))
	}
	return checked(NewCheck("pass",
		"Required sections per EPC Art. 78(1) + Rule 42(1) are present.",
		"check.epc.spec.requiredSections.pass").
		Reference("Art. 78(1) EPC; Rule 42(1) EPC"))
}

// CheckSectionOrderingEPC verifies the Rule 42(1) sub-section order.
func CheckSectionOrderingEPC(fullText string) []contract.CheckItem {
	starts := map[string]int{}
	if m := epcOrderTechnicalField.Search(fullText); m != nil {
		starts["technical_field"] = m.Start()
	}
	if m := epcOrderBackground.Search(fullText); m != nil {
		starts["background_art"] = m.Start()
	}
	if m := epcOrderSummary.Search(fullText); m != nil {
		starts["summary"] = m.Start()
	} else if m := epcOrderDisclosure.Search(fullText); m != nil {
		starts["summary"] = m.Start()
	}
	if m := epcOrderDrawings.Search(fullText); m != nil {
		starts["drawings_description"] = m.Start()
	}
	if m := epcOrderDetailed.Search(fullText); m != nil {
		starts["detailed_description"] = m.Start()
	}

	if len(starts) < 2 {
		return checked(NewCheck("pass",
			"Section ordering check skipped (insufficient sub-sections to evaluate).",
			"check.epc.spec.sectionOrdering.pass").
			Reference("Rule 42(1) EPC"))
	}
	observed := make([]string, 0, len(starts))
	for k := range starts {
		observed = append(observed, k)
	}
	sortByValue(observed, starts)
	canonical := append([]string{}, observed...)
	pos := map[string]int{}
	for i, k := range epcDescriptionOrder {
		pos[k] = i
	}
	sortByIndex(canonical, pos)

	if !sameOrder(observed, canonical) {
		return checked(NewCheck("amend",
			"Description sub-sections out of EPC Rule 42(1) order. Observed: "+
				strings.Join(observed, " → ")+". Expected: "+strings.Join(canonical, " → ")+".",
			"check.epc.spec.sectionOrdering.amend").
			Params(Obj(
				S("observed", strings.Join(observed, " → ")),
				S("expected", strings.Join(canonical, " → ")),
			)).
			Reference("Rule 42(1) EPC").
			Diag(dx(
				V("observed_order", Strs(observed)),
				V("expected_order", Strs(canonical)),
			)))
	}
	return checked(NewCheck("pass",
		"Description sub-sections appear in Rule 42(1) EPC canonical order.",
		"check.epc.spec.sectionOrdering.pass").
		Reference("Rule 42(1) EPC"))
}

// CheckParagraphNumberingEPC is the advisory paragraph-numbering check (EPO
// Guidelines F-II § 4.5).
func CheckParagraphNumberingEPC(fullText string) []contract.CheckItem {
	numbers := []int{}
	for _, m := range epcParaNumber.FindAll(fullText) {
		numbers = append(numbers, atoiStr(m.Group(1)))
	}
	if len(numbers) == 0 {
		return checked(NewCheck("pass",
			"No paragraph numbering detected - EPC does not mandate paragraph numbers.",
			"check.epc.spec.paragraphNumbering.pass").
			Reference("EPO Guidelines F-II § 4.5"))
	}
	expected := make([]int, len(numbers))
	for i := range numbers {
		expected[i] = numbers[0] + i
	}
	if !sameInts(numbers, expected) {
		firstGap := -1
		for i := range numbers {
			if numbers[i] != expected[i] {
				firstGap = i
				break
			}
		}
		msg := "Paragraph numbers detected but not strictly sequential. " +
			"Starting at [" + pad4(numbers[0]) + "], expected up to [" + pad4(expected[len(expected)-1]) +
			"]; found " + itoa(len(numbers)) + " numbers ending at [" + pad4(numbers[len(numbers)-1]) + "]."
		diag := dx(
			I("total_numbers", len(numbers)),
			I("first_number", numbers[0]),
			I("last_number", numbers[len(numbers)-1]),
			V("first_gap_index", nilIfNegative(firstGap)),
		)
		return checked(NewCheck("verify", msg, "check.epc.spec.paragraphNumbering.verify").
			Params(Obj(
				S("first", pad4(numbers[0])),
				S("expected", pad4(expected[len(expected)-1])),
				S("count", itoa(len(numbers))),
				S("last", pad4(numbers[len(numbers)-1])),
			)).
			Reference("EPO Guidelines F-II § 4.5").
			Diag(diag))
	}
	return checked(NewCheck("pass",
		"Paragraph numbers sequential from ["+pad4(numbers[0])+"] to ["+pad4(numbers[len(numbers)-1])+"].",
		"check.epc.spec.paragraphNumbering.pass").
		Reference("EPO Guidelines F-II § 4.5"))
}

// CheckParagraphEndingEPC is the advisory paragraph-ending check.
func CheckParagraphEndingEPC(fullText string) []contract.CheckItem {
	description := parser.ExtractDescriptionSectionEPC(fullText)
	if description == "" {
		return checked(NewCheck("pass",
			"No description body extracted to check.",
			"check.epc.spec.paragraphEnding.pass"))
	}
	paragraphs := []string{}
	for _, p := range strings.Split(description, "\n\n") {
		if s := pystr.Strip(p); s != "" {
			paragraphs = append(paragraphs, s)
		}
	}
	if len(paragraphs) == 0 {
		return checked(NewCheck("pass", "No paragraphs to check.",
			"check.epc.spec.paragraphEnding.pass"))
	}
	flagged := []int{}
	for i, para := range paragraphs {
		if parser.IsEPCHeaderParagraph(para) {
			continue
		}
		if epcFigurePara.Match(para) {
			continue
		}
		if !strings.HasSuffix(para, ".") && !strings.HasSuffix(para, "!") &&
			!strings.HasSuffix(para, "?") && !strings.HasSuffix(para, ":") &&
			!strings.HasSuffix(para, ";") {
			flagged = append(flagged, i+1)
		}
	}
	if len(flagged) > 0 {
		parts := make([]string, 0, minInt(len(flagged), 20))
		for i, n := range flagged {
			if i >= 20 {
				break
			}
			parts = append(parts, itoa(n))
		}
		return checked(NewCheck("verify",
			itoa(len(flagged))+" paragraph(s) end without standard terminal punctuation. "+
				"This is a drafting-hygiene advisory; no specific EPC rule mandates it.",
			"check.epc.spec.paragraphEnding.verify").
			Params(Obj(S("count", itoa(len(flagged))))).
			Details(strings.Join(parts, ", ")).
			Diag(dx(
				I("flagged_count", len(flagged)),
				I("total_paragraphs", len(paragraphs)),
				V("first_flagged", int64(flagged[0])),
			)))
	}
	return checked(NewCheck("pass",
		"All paragraphs end with standard terminal punctuation.",
		"check.epc.spec.paragraphEnding.pass"))
}

// RunG1SpecStructureChecks runs the G1 checks in canonical order.
func RunG1SpecStructureChecks(fullText string) []contract.CheckItem {
	out := []contract.CheckItem{}
	out = append(out, CheckRequiredSectionsEPC(fullText)...)
	out = append(out, CheckSectionOrderingEPC(fullText)...)
	out = append(out, CheckParagraphNumberingEPC(fullText)...)
	out = append(out, CheckParagraphEndingEPC(fullText)...)
	return out
}

// CheckFigureRefConsistencyEPC reuses the US figure cross-reference helper and
// re-keys it into the EPC namespace (Rule 46(2)(h) EPC).
func CheckFigureRefConsistencyEPC(fullText string) []contract.CheckItem {
	brief := parser.ExtractDescriptionOfDrawingsSection(fullText)
	detailed := parser.ExtractDetailedDescriptionSection(fullText)
	results := CheckFigureCrossReferences(brief, detailed)
	if len(results) == 0 {
		return checked(NewCheck("pass",
			"No figure references detected - figure-reference consistency is vacuously satisfied.",
			"check.epc.spec.figureRefConsistency.pass").
			Reference("Rule 46(2)(h) EPC"))
	}
	keyMap := map[string]string{
		"checks.figure_xref_orphaned_brief":    "check.epc.spec.figureRefConsistency.orphanedBrief.amend",
		"checks.figure_xref_orphaned_detailed": "check.epc.spec.figureRefConsistency.orphanedDetailed.amend",
		"checks.figure_xref_pass":              "check.epc.spec.figureRefConsistency.pass",
	}
	detailsKeyMap := map[string]string{
		"details.orphanedBriefFigures":    "details.epc.orphanedBriefFigures",
		"details.orphanedDetailedFigures": "details.epc.orphanedDetailedFigures",
	}
	reKeyed := make([]contract.CheckItem, 0, len(results))
	for _, item := range results {
		if mapped, ok := keyMap[item.MessageKey]; ok {
			item.MessageKey = mapped
		}
		if item.DetailsKey != nil {
			if mapped, ok := detailsKeyMap[*item.DetailsKey]; ok {
				item.DetailsKey = &mapped
			}
		}
		ref := "Rule 46(2)(h) EPC"
		item.Reference = &ref
		reKeyed = append(reKeyed, item)
	}
	return reKeyed
}

// CheckNumeralConsistencyEPC reuses D1 and re-keys it to the EPC namespace.
func CheckNumeralConsistencyEPC(fullText string) []contract.CheckItem {
	description := parser.ExtractDescriptionSectionEPC(fullText)
	results := CheckNumeralConsistency(description)
	reKeyed := make([]contract.CheckItem, 0, len(results))
	for _, item := range results {
		item.MessageKey = strings.ReplaceAll(item.MessageKey, "check.spec.numeralConsistency", "check.epc.spec.numeralConsistency")
		ref := "Rule 43(7) EPC; Rule 46(2)(h) EPC"
		item.Reference = &ref
		reKeyed = append(reKeyed, item)
	}
	return reKeyed
}

// CheckTitleContentEPC flags trademarks / model numbers in the title.
func CheckTitleContentEPC(fullText string) []contract.CheckItem {
	title := parser.ExtractTitleEPC(fullText)
	if title == "" {
		return checked(NewCheck("pass",
			"No title content to check.",
			"check.epc.spec.titleContent.pass").
			Reference("Rule 41(2)(b) EPC; EPO Guidelines F-II § 4"))
	}
	items := []KV{}
	if tm := titleTrademark.Search(title); tm != nil {
		items = append(items, KV{"kind", "trademark"}, KV{"token", tm.Text()})
	}
	if mn := titleModelNum.Search(title); mn != nil {
		items = append(items, KV{"kind", "model"}, KV{"token", mn.Text()})
	}
	if len(items) > 0 {
		tokens := []string{}
		kinds := []contract.Value{}
		tokenSample := []contract.Value{}
		for _, it := range items {
			if it.K == "token" {
				tokens = append(tokens, it.V.(string))
			} else if it.K == "kind" {
				kinds = append(kinds, it.V)
			}
		}
		for i, t := range tokens {
			if i >= 5 {
				break
			}
			tokenSample = append(tokenSample, runePrefix(t, 32))
		}
		return checked(NewCheck("amend",
			"Title contains prohibited content (trademark or model number) - EPO Guidelines F-II § 4 require a descriptive title of the invention.",
			"check.epc.spec.titleContent.amend").
			Details(strings.Join(tokens, ", ")).
			Reference("Rule 41(2)(b) EPC; EPO Guidelines F-II § 4").
			Diag(dx(
				I("flagged_count", len(items)),
				I("title_charlen", len([]rune(title))),
				V("flagged_kinds", kinds),
				V("tokens_sample", tokenSample),
			)))
	}
	return checked(NewCheck("pass",
		"Title contains no trademark or model-number tokens.",
		"check.epc.spec.titleContent.pass").
		Reference("Rule 41(2)(b) EPC; EPO Guidelines F-II § 4"))
}

// CheckClaimReferenceInSpecEPC flags claim-number references in the description
// (Guidelines F-IV § 4.3).
func CheckClaimReferenceInSpecEPC(fullText string) []contract.CheckItem {
	description := parser.ExtractDescriptionSectionEPC(fullText)
	if description == "" {
		return checked(NewCheck("pass",
			"No description body to check.",
			"check.epc.spec.claimReferenceInSpec.pass").
			Reference("EPO Guidelines F-IV § 4.3"))
	}
	if m := epcClaimReference.Search(description); m != nil {
		snippet := runePrefix(m.Text(), 80)
		return checked(NewCheck("amend",
			"Description references a specific claim - Guidelines F-IV § 4.3 requires the description to stand on its own.",
			"check.epc.spec.claimReferenceInSpec.amend").
			Details(snippet).
			DetailsKey("details.epc.claimReferenceInSpec").
			Params(Obj(S("detail", snippet))).
			Reference("EPO Guidelines F-IV § 4.3").
			Diag(dx(
				I("snippet_charlen", len([]rune(snippet))),
				S("matched_phrase", runePrefix(m.Text(), 80)),
				I("match_position", m.Start()),
				I("description_charlen", len([]rune(description))),
			)))
	}
	return checked(NewCheck("pass",
		"No claim references found in description.",
		"check.epc.spec.claimReferenceInSpec.pass").
		Reference("EPO Guidelines F-IV § 4.3"))
}

// RunG2SpecContentChecks runs the G2 checks in canonical order.
func RunG2SpecContentChecks(fullText string) []contract.CheckItem {
	out := []contract.CheckItem{}
	out = append(out, CheckFigureRefConsistencyEPC(fullText)...)
	out = append(out, CheckNumeralConsistencyEPC(fullText)...)
	out = append(out, CheckTitleRequiredEPC(fullText)...)
	out = append(out, CheckTitleContentEPC(fullText)...)
	out = append(out, CheckClaimReferenceInSpecEPC(fullText)...)
	return out
}

// --- small helpers ---

func pad4(n int) string {
	s := itoa(n)
	for len(s) < 4 {
		s = "0" + s
	}
	return s
}

func nilIfNegative(n int) contract.Value {
	if n < 0 {
		return nil
	}
	return int64(n)
}

func sameInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sameOrder(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sortByValue(xs []string, values map[string]int) {
	for i := 1; i < len(xs); i++ {
		for j := i; j > 0 && values[xs[j]] < values[xs[j-1]]; j-- {
			xs[j], xs[j-1] = xs[j-1], xs[j]
		}
	}
}

func sortByIndex(xs []string, pos map[string]int) {
	for i := 1; i < len(xs); i++ {
		for j := i; j > 0 && pos[xs[j]] < pos[xs[j-1]]; j-- {
			xs[j], xs[j-1] = xs[j-1], xs[j]
		}
	}
}
