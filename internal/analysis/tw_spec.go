package analysis

import (
	"sort"
	"strconv"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/parser"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// TW specification checks, mirrors patentlint.analysis.tw_specification.

var twCanonicalOrder = []string{
	"technical_field", "prior_art", "disclosure",
	"drawings_description", "embodiment", "symbol_table",
}

var (
	twSpecTrademarkRe     = rx.MustCompile(`[®™©]`)
	twModelNumberRe       = rx.MustCompile(`(?<![A-Za-z0-9])[A-Z]{2,}[- ]?\d{2,}[A-Z0-9\-]*(?![A-Za-z0-9])`)
	twClaimRefRe          = rx.MustCompile(`請求項\s*\d+(?:\s*(?:至|到|~|、|或)\s*(?:請求項\s*)?\d+)?[^。]{0,20}?(?:所(?:述|記載|揭示|描述)|[之的])`)
	twRefNumeralRe        = rx.MustCompile(`[(（](\d{1,4}[a-zA-Z]?)[)）]`)
	twFourDigitRe         = rx.MustCompile(`^\d{4}$`)
	twBracketSubheading   = rx.MustCompile(`^(?:【\d{4}】\s*)?\[.+\]$`)
	twSymbolTableEntry    = rx.MustCompile(`^[A-Za-z0-9~\-]+\s*(?:[‧·.…：:\t]\s*[‧·.…]*\s*|\s{2,}).+`)
	twBracketClaimMarker  = rx.MustCompile(`^\[\d+\]`)
	twEmptyParaNumOnly    = rx.MustCompile(`^【\d{4}】\s*$`)
	twCitationPara        = rx.MustCompile(`^(?:【\d{4}】\s*)?\[(?:專利文獻|非專利文獻)\s*\d+\].*$`)
	twAngleBracketHeading = rx.MustCompile(`^(?:【\d{4}】\s*)?＜{1,2}.+＞{1,2}$`)
	twSubsuffixDashRe     = rx.MustCompile(`(\d)-([A-Za-z])`)
)

var twIndigenousTerms = []string{
	"阿美族", "泰雅族", "排灣族", "布農族", "卑南族", "魯凱族", "鄒族",
	"賽夏族", "雅美族", "達悟族", "邵族", "噶瑪蘭族", "太魯閣族",
	"撒奇萊雅族", "賽德克族", "拉阿魯哇族", "卡那卡那富族",
	"原住民", "部落",
}

func twAllSpecSections(doc *parser.TwPatentDocument) []string {
	out := []string{}
	out = append(out, doc.TechnicalField...)
	out = append(out, doc.PriorArt...)
	out = append(out, doc.Disclosure...)
	out = append(out, doc.DrawingsDescription...)
	out = append(out, doc.Embodiment...)
	return out
}

func twAllSpecText(doc *parser.TwPatentDocument) string {
	return strings.Join(twAllSpecSections(doc), "\n")
}

func twSectionHasContent(paras []string) bool {
	for _, p := range paras {
		if pystr.Strip(p) != "" {
			return true
		}
	}
	return false
}

// CheckTWRequiredSections mirrors check_required_sections.
func CheckTWRequiredSections(doc *parser.TwPatentDocument) []contract.CheckItem {
	missing := []string{}
	if !doc.AbstractHeaderSeen || pystr.Strip(doc.AbstractText) == "" {
		missing = append(missing, "摘要")
	}
	if !twSectionHasContent(doc.TechnicalField) {
		missing = append(missing, "技術領域")
	}
	if !twSectionHasContent(doc.PriorArt) {
		missing = append(missing, "先前技術")
	}
	disclosureName := "發明內容"
	if doc.PatentType == parser.TwUtilityModel {
		disclosureName = "新型內容"
	}
	if !twSectionHasContent(doc.Disclosure) {
		missing = append(missing, disclosureName)
	}
	if !twSectionHasContent(doc.Embodiment) {
		missing = append(missing, "實施方式")
	}
	drawingsExist := len(doc.FigureRefs) > 0 || twSectionHasContent(doc.DrawingsDescription)
	if drawingsExist {
		if !twSectionHasContent(doc.DrawingsDescription) {
			missing = append(missing, "圖式簡單說明")
		}
		if len(doc.SymbolTable) == 0 {
			missing = append(missing, "符號說明")
		}
	}
	if !doc.ClaimsHeaderSeen || len(doc.Claims) == 0 {
		missing = append(missing, "申請專利範圍")
	}

	if len(missing) > 0 {
		sectionsStr := strings.Join(missing, ", ")
		items := make([]contract.Value, 0, len(missing))
		for _, s := range missing {
			items = append(items, Obj(S("kind", "section"), S("token", s)))
		}
		totalRequired := len(missing)
		if len(missing) <= 5 {
			totalRequired = 5
		}
		sample := missing
		if len(sample) > 10 {
			sample = sample[:10]
		}
		return checked(NewCheck("amend", "Missing required sections: "+sectionsStr,
			"check.tw.spec.requiredSections.amend").
			Details(sectionsStr).
			DetailsKey("details.tw.requiredSections").
			Params(Obj(
				S("sections", sectionsStr),
				V("flagged_phrases", Obj(V("items", items))),
			)).
			Reference("專利法 §25 第1項、專利法施行細則 §17").
			Diag(dx(
				I("missing_count", len(missing)),
				S("first_missing", missing[0]),
				I("claims_section_paragraph_count", doc.ClaimsSectionParagraphCount),
				B("claims_first_paragraph_starts_with_bracket", doc.ClaimsFirstParagraphStartsWithBracket),
				I("unknown_bracket_headers_in_claims", doc.UnknownBracketHeadersInClaims),
				V("missing_sections", Strs(sample)),
				I("total_required", totalRequired),
				B("abstract_header_seen", doc.AbstractHeaderSeen),
				B("claims_header_seen", doc.ClaimsHeaderSeen),
			)))
	}
	return checked(NewCheck("pass", "All required sections are present.",
		"check.tw.spec.requiredSections.pass").Reference("專利法 §25 第1項、專利法施行細則 §17"))
}

// CheckTWSectionOrdering mirrors check_section_ordering.
func CheckTWSectionOrdering(doc *parser.TwPatentDocument) []contract.CheckItem {
	canonicalIndex := map[string]int{}
	for i, name := range twCanonicalOrder {
		canonicalIndex[name] = i
	}
	indices := []int{}
	for _, s := range doc.SectionOrder {
		if idx, ok := canonicalIndex[s]; ok {
			indices = append(indices, idx)
		}
	}
	isSorted := true
	for i := 0; i+1 < len(indices); i++ {
		if indices[i] >= indices[i+1] {
			isSorted = false
			break
		}
	}
	if !isSorted {
		var firstDisorder contract.Value
		for i := 0; i+1 < len(indices); i++ {
			if indices[i] >= indices[i+1] {
				firstDisorder = int64(i)
				break
			}
		}
		order := doc.SectionOrder
		if len(order) > 10 {
			order = order[:10]
		}
		canon := twCanonicalOrder
		if len(canon) > 10 {
			canon = canon[:10]
		}
		return checked(NewCheck("amend", "Specification sections are not in the required order.",
			"check.tw.spec.sectionOrdering.amend").
			DetailsKey("details.tw.sectionOrdering").
			Reference("專利法施行細則 §17").
			Diag(dx(
				I("sections_seen", len(indices)),
				I("total_canonical_sections", len(twCanonicalOrder)),
				V("section_order_actual", Strs(order)),
				V("canonical_order", Strs(canon)),
				V("first_disorder_at", firstDisorder),
			)))
	}
	return checked(NewCheck("pass", "Specification sections are in the correct order.",
		"check.tw.spec.sectionOrdering.pass").Reference("專利法施行細則 §17"))
}

// CheckTWParagraphNumbering mirrors check_paragraph_numbering.
func CheckTWParagraphNumbering(doc *parser.TwPatentDocument) []contract.CheckItem {
	if !doc.HasParagraphNumbering {
		return checked(NewCheck("pass",
			"Paragraph numbering is absent (optional per 施行細則 §17).",
			"check.tw.spec.paragraphNumbering.pass").Reference("專利法施行細則 §17"))
	}
	nums := doc.ParagraphNumbers
	if len(nums) == 0 {
		return checked(NewCheck("pass", "Paragraph numbering correct.",
			"check.tw.spec.paragraphNumbering.pass").Reference("專利法施行細則 §17"))
	}
	badFormat := []string{}
	for _, n := range nums {
		if !twFourDigitRe.Match(n) {
			badFormat = append(badFormat, n)
		}
	}
	if len(badFormat) > 0 {
		sample := badFormat
		if len(sample) > 5 {
			sample = sample[:5]
		}
		examplesStr := strings.Join(sample, ", ")
		findings := []contract.Value{}
		for _, n := range sample {
			isDigits := true
			for _, r := range n {
				if r < '0' || r > '9' {
					isDigits = false
					break
				}
			}
			findings = append(findings, Obj(
				S("raw_value", firstRunes(n, 32)),
				I("charlen", len([]rune(n))),
				B("is_digits", isDigits),
			))
		}
		return checked(NewCheck("amend",
			strconv.Itoa(len(badFormat))+" paragraph(s) use non-[NNNN] format. Examples: "+examplesStr,
			"check.tw.spec.paragraphNumbering.amendFormat").
			DetailsKey("details.tw.paragraphNumbering").
			Params(Obj(I("count", len(badFormat)), S("examples", examplesStr))).
			Reference("專利法施行細則 §17").
			Diag(dx(
				I("flagged_count", len(badFormat)),
				I("total_paragraphs", len(nums)),
				V("findings", findings),
			)))
	}
	intNums := make([]int, len(nums))
	for i, n := range nums {
		intNums[i], _ = strconv.Atoi(n)
	}
	for i := 1; i < len(intNums); i++ {
		if intNums[i] != intNums[i-1]+1 {
			return checked(NewCheck("amend",
				"Paragraph numbering has a gap: ["+nums[i-1]+"] is followed by ["+nums[i]+"].",
				"check.tw.spec.paragraphNumbering.amendGap").
				DetailsKey("details.tw.paragraphNumbering").
				Params(Obj(S("prev", nums[i-1]), S("next", nums[i]))).
				Reference("專利法施行細則 §17").
				Diag(dx(
					I("gap_size", intNums[i]-intNums[i-1]),
					I("total_paragraphs", len(nums)),
					S("prev_value", nums[i-1]),
					S("next_value", nums[i]),
					I("gap_position", i),
					B("is_backward", intNums[i] < intNums[i-1]),
				)))
		}
	}
	return checked(NewCheck("pass", "Paragraph numbering is correct.",
		"check.tw.spec.paragraphNumbering.pass").Reference("專利法施行細則 §17"))
}

func isSkipParagraphEndingTW(text string) bool {
	if twBracketSubheading.Match(text) {
		return true
	}
	if twSymbolTableEntry.Match(text) {
		return true
	}
	if twEmptyParaNumOnly.Match(text) {
		return true
	}
	if twCitationPara.Match(text) {
		return true
	}
	if twAngleBracketHeading.Match(pystr.Strip(text)) {
		return true
	}
	return false
}

func twHasValidEnding(text string, relaxed bool) bool {
	runes := []rune(text)
	if len(runes) == 0 {
		return false
	}
	last := runes[len(runes)-1]
	if last == '。' || last == '！' || last == '？' {
		return true
	}
	if relaxed && (last == '；' || last == '：') {
		return true
	}
	if relaxed && (strings.HasSuffix(text, "；以及") || strings.HasSuffix(text, "；及")) {
		return true
	}
	return false
}

// CheckTWParagraphEnding mirrors check_paragraph_ending.
func CheckTWParagraphEnding(doc *parser.TwPatentDocument) []contract.CheckItem {
	sections := []struct {
		paras   []string
		relaxed bool
	}{
		{doc.TechnicalField, false},
		{doc.PriorArt, false},
		{doc.Disclosure, true},
		{doc.DrawingsDescription, true},
		{doc.Embodiment, true},
	}
	wordNumbers := doc.BodyParagraphWordNumbers
	wordsHave := doc.BodyParagraphWordNumberSet

	badParagraphs := []contract.Value{}
	badFindings := []contract.Value{}
	ordinal := 0
	for _, section := range sections {
		inClaimUnit := false
		for _, para := range section.paras {
			stripped := pystr.Strip(para)
			if stripped == "" {
				continue
			}
			ordinal++
			if isSkipParagraphEndingTW(stripped) {
				if twBracketSubheading.Match(stripped) {
					inClaimUnit = false
				}
				continue
			}
			hasValid := twHasValidEnding(stripped, section.relaxed)
			if section.relaxed && twBracketClaimMarker.Match(stripped) {
				inClaimUnit = !hasValid
				if !hasValid {
					continue
				}
			} else if section.relaxed && inClaimUnit {
				if hasValid {
					inClaimUnit = false
				}
				continue
			}
			if !hasValid {
				var label contract.Value = int64(ordinal)
				resolved := ""
				hasResolved := false
				for idx := ordinal - 1; idx >= 0 && idx < len(wordNumbers); idx-- {
					if idx < len(wordsHave) && wordsHave[idx] {
						resolved = wordNumbers[idx]
						hasResolved = true
						break
					}
				}
				if hasResolved {
					label = resolved
				}
				badParagraphs = append(badParagraphs, label)
				if len(badFindings) < 5 {
					runes := []rune(stripped)
					badFindings = append(badFindings, Obj(
						V("paragraph_label", label),
						I("last_char_codepoint", int(runes[len(runes)-1])),
						S("last_30_chars", lastRunes(stripped, 30)),
						B("relaxed_section", section.relaxed),
					))
				}
			}
		}
	}

	if len(badParagraphs) > 0 {
		parts := make([]string, len(badParagraphs))
		for i, p := range badParagraphs {
			switch v := p.(type) {
			case string:
				parts[i] = v
			case int64:
				parts[i] = strconv.FormatInt(v, 10)
			}
		}
		parasStr := strings.Join(parts, ", ")
		return checked(NewCheck("verify",
			strconv.Itoa(len(badParagraphs))+" paragraph(s) have invalid ending punctuation (paragraphs: "+parasStr+").",
			"check.tw.spec.paragraphEnding.verify").
			Details(strconv.Itoa(len(badParagraphs)) + " paragraphs").
			DetailsKey("details.tw.paragraphEnding").
			Params(Obj(I("count", len(badParagraphs)), V("paragraphs", badParagraphs))).
			Reference("專利審查基準").
			Diag(dx(
				I("flagged_count", len(badParagraphs)),
				I("total_paragraphs_scanned", ordinal),
				V("findings", badFindings),
			)))
	}
	return checked(NewCheck("pass", "All paragraphs have valid ending punctuation.",
		"check.tw.spec.paragraphEnding.pass").Reference("專利審查基準"))
}

func twFigureParentNum(fid string) (int, bool) {
	i := 0
	for i < len(fid) && fid[i] >= '0' && fid[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0, false
	}
	n, _ := strconv.Atoi(fid[:i])
	return n, true
}

// CheckTWFigureRefConsistency mirrors check_figure_ref_consistency.
func CheckTWFigureRefConsistency(doc *parser.TwPatentDocument) []contract.CheckItem {
	drawingsText := strings.Join(doc.DrawingsDescription, "\n")
	embodimentText := strings.Join(doc.Embodiment, "\n")
	if pystr.Strip(drawingsText) == "" {
		return checked(NewCheck("pass", "No 圖式簡單說明 to check.",
			"check.tw.spec.figureRefConsistency.pass").Reference("專利審查基準"))
	}
	drawings := map[int]bool{}
	for _, fid := range parser.ExtractTWFigureRefs(drawingsText) {
		if n, ok := twFigureParentNum(fid); ok {
			drawings[n] = true
		}
	}
	embodiment := map[int]bool{}
	for _, fid := range parser.ExtractTWFigureRefs(embodimentText) {
		if n, ok := twFigureParentNum(fid); ok {
			embodiment[n] = true
		}
	}
	onlyDrawings := []int{}
	for n := range drawings {
		if !embodiment[n] {
			onlyDrawings = append(onlyDrawings, n)
		}
	}
	onlyEmbodiment := []int{}
	for n := range embodiment {
		if !drawings[n] {
			onlyEmbodiment = append(onlyEmbodiment, n)
		}
	}
	sort.Ints(onlyDrawings)
	sort.Ints(onlyEmbodiment)
	if len(onlyDrawings) > 0 || len(onlyEmbodiment) > 0 {
		sampleD := onlyDrawings
		if len(sampleD) > 10 {
			sampleD = sampleD[:10]
		}
		sampleE := onlyEmbodiment
		if len(sampleE) > 10 {
			sampleE = sampleE[:10]
		}
		return checked(NewCheck("amend",
			"Figure references differ between 圖式簡單說明 and 實施方式.",
			"check.tw.spec.figureRefConsistency.amend").
			DetailsKey("details.tw.figureRefConsistency").
			Params(Obj(V("figure_ref_inconsistency", Obj(
				V("only_drawings", Ints(onlyDrawings)),
				V("only_embodiment", Ints(onlyEmbodiment)),
				S("jurisdiction", "tw"),
			)))).
			Reference("專利審查基準").
			Diag(dx(
				I("only_drawings_count", len(onlyDrawings)),
				I("only_embodiment_count", len(onlyEmbodiment)),
				I("total_drawings", len(drawings)),
				I("total_embodiment", len(embodiment)),
				V("only_drawings_sample", Ints(sampleD)),
				V("only_embodiment_sample", Ints(sampleE)),
			)))
	}
	return checked(NewCheck("pass", "Figure references are consistent across sections.",
		"check.tw.spec.figureRefConsistency.pass").Reference("專利審查基準"))
}

// CheckTWPatentTypeTerminology mirrors check_patent_type_terminology.
func CheckTWPatentTypeTerminology(doc *parser.TwPatentDocument) []contract.CheckItem {
	text := twAllSpecText(doc)
	forbidden := []string{}
	if doc.PatentType == parser.TwInvention {
		forbidden = []string{"本新型", "此新型"}
	} else if doc.PatentType == parser.TwUtilityModel {
		forbidden = []string{"本發明", "此發明"}
	}
	hits := []string{}
	for _, term := range forbidden {
		if strings.Contains(text, term) {
			hits = append(hits, term)
		}
	}
	if len(hits) > 0 {
		primary := hits[0]
		patentType := "invention"
		if doc.PatentType == parser.TwUtilityModel {
			patentType = "utility_model"
		}
		sample := hits
		if len(sample) > 10 {
			sample = sample[:10]
		}
		return checked(NewCheck("verify",
			"Patent type terminology mismatch: "+strings.Join(hits, ", ")+".",
			"check.tw.spec.patentTypeTerminology.verify").
			Details("Patent type mismatch: " + primary).
			DetailsKey("details.tw.patentTypeTerminology").
			Params(Obj(S("term", primary))).
			Reference("專利審查基準").
			Diag(dx(
				S("patent_type", patentType),
				I("mismatched_term_count", len(hits)),
				I("mismatched_term_codepoint", int('本')),
				V("mismatched_terms", Strs(sample)),
				I("first_match_position", runeIndex(text, hits[0])),
				I("spec_charlen", len([]rune(text))),
			)))
	}
	return checked(NewCheck("pass", "Patent type terminology is consistent.",
		"check.tw.spec.patentTypeTerminology.pass").Reference("專利審查基準"))
}

// CheckTWTitle mirrors check_title.
func CheckTWTitle(doc *parser.TwPatentDocument) []contract.CheckItem {
	title := doc.Title
	if pystr.Strip(title) == "" {
		return checked(NewCheck("amend", "Title is missing.",
			"check.tw.spec.title.amendMissing").
			DetailsKey("details.tw.titleMissing").
			Details("").
			Reference("專利審查基準").
			Diag(dx(
				S("reason_code", "missing"),
				I("title_charlen", 0),
				I("title_raw_charlen", len([]rune(doc.Title))),
				B("title_is_whitespace", doc.Title != "" && pystr.Strip(doc.Title) == ""),
			)))
	}
	items := []contract.Value{}
	kinds := []string{}
	tokens := []string{}
	if m := twSpecTrademarkRe.Search(title); m != nil {
		items = append(items, Obj(S("kind", "trademark"), S("token", m.Text())))
		kinds = append(kinds, "trademark")
		tokens = append(tokens, m.Text())
	}
	if m := twModelNumberRe.Search(title); m != nil {
		items = append(items, Obj(S("kind", "model"), S("token", m.Text())))
		kinds = append(kinds, "model")
		tokens = append(tokens, m.Text())
	}
	if len(items) > 0 {
		flaggedKinds := []contract.Value{}
		for _, k := range kinds {
			flaggedKinds = append(flaggedKinds, k)
		}
		tokensSample := []contract.Value{}
		for i, tok := range tokens {
			if i >= 5 {
				break
			}
			tokensSample = append(tokensSample, firstRunes(tok, 32))
		}
		return checked(NewCheck("amend", "Title contains prohibited content.",
			"check.tw.spec.title.amendContent").
			DetailsKey("details.tw.title").
			Params(Obj(V("title_prohibited_items", Obj(V("items", items))))).
			Reference("專利審查基準").
			Diag(dx(
				S("reason_code", "prohibited_content"),
				I("flagged_count", len(items)),
				I("title_charlen", len([]rune(title))),
				V("flagged_kinds", flaggedKinds),
				V("tokens_sample", tokensSample),
			)))
	}
	return checked(NewCheck("pass", "Title meets requirements.",
		"check.tw.spec.title.pass").Reference("專利審查基準"))
}

// CheckTWSpecClaimReference mirrors check_spec_claim_reference.
func CheckTWSpecClaimReference(doc *parser.TwPatentDocument) []contract.CheckItem {
	text := twAllSpecText(doc)
	if m := twClaimRefRe.Search(text); m != nil {
		snippet := firstRunes(m.Text(), 50)
		return checked(NewCheck("amend", "Specification references a specific claim.",
			"check.tw.spec.claimReference.amend").
			Details(snippet).
			DetailsKey("details.tw.claimReference").
			Params(Obj(S("detail", snippet))).
			Reference("專利法施行細則 §17").
			Diag(dx(
				I("hit_count", 1),
				I("snippet_charlen", len([]rune(snippet))),
				S("matched_phrase", firstRunes(m.Text(), 80)),
				I("match_position", m.Start()),
				I("spec_text_charlen", len([]rune(text))),
			)))
	}
	return checked(NewCheck("pass", "No claim references found in specification.",
		"check.tw.spec.claimReference.pass").Reference("專利法施行細則 §17"))
}

// CheckTWSymbolTablePresence mirrors check_symbol_table_presence.
func CheckTWSymbolTablePresence(doc *parser.TwPatentDocument) []contract.CheckItem {
	drawingsExist := len(doc.FigureRefs) > 0 || twSectionHasContent(doc.DrawingsDescription)
	symbolMissing := len(doc.SymbolTable) == 0
	if drawingsExist && symbolMissing {
		return checked(NewCheck("pass", "符號說明 absence flagged by requiredSections.",
			"check.tw.spec.symbolTablePresence.pass").Reference("專利法施行細則 §17"))
	}
	return checked(NewCheck("pass", "符號說明 section present.",
		"check.tw.spec.symbolTablePresence.pass").Reference("專利法施行細則 §17"))
}

// twNFKCDigits normalises full-width digits/letters to ASCII (the NFKC part
// that matters for symbol-table comparison).
func twNFKCDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 0xFF10 && r <= 0xFF19:
			b.WriteRune('0' + (r - 0xFF10))
		case r >= 0xFF21 && r <= 0xFF3A:
			b.WriteRune('A' + (r - 0xFF21))
		case r >= 0xFF41 && r <= 0xFF5A:
			b.WriteRune('a' + (r - 0xFF41))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// CheckTWSymbolTableConsistency mirrors check_symbol_table_consistency.
func CheckTWSymbolTableConsistency(doc *parser.TwPatentDocument) []contract.CheckItem {
	if len(doc.SymbolTable) == 0 {
		return checked(NewCheck("pass", "No 符號說明 to check.",
			"check.tw.spec.symbolTableConsistency.pass").Reference("專利審查基準"))
	}
	embodimentText := strings.Join(doc.Embodiment, "\n")
	specTextCmp := twNFKCDigits(twAllSpecText(doc))

	unreferenced := []string{}
	for _, entry := range doc.SymbolTable {
		parts := rx.MustCompile(`[~\-]`).Split(entry.Numeral)
		found := false
		for _, p := range parts {
			if pystr.Strip(p) == "" {
				continue
			}
			if strings.Contains(specTextCmp, twNFKCDigits(p)) {
				found = true
				break
			}
		}
		if !found {
			unreferenced = append(unreferenced, entry.Numeral)
		}
	}

	definedNumerals := map[string]bool{}
	for _, entry := range doc.SymbolTable {
		definedNumerals[entry.Numeral] = true
		for _, part := range rx.MustCompile(`[~\-]`).Split(entry.Numeral) {
			part = pystr.Strip(part)
			if part != "" {
				definedNumerals[part] = true
			}
		}
	}
	embodimentNumerals := map[string]bool{}
	for _, m := range twRefNumeralRe.FindAll(embodimentText) {
		embodimentNumerals[m.Group(1)] = true
	}
	undefined := []string{}
	for n := range embodimentNumerals {
		if !definedNumerals[n] {
			undefined = append(undefined, n)
		}
	}
	sort.Strings(undefined)

	if len(unreferenced) > 0 || len(undefined) > 0 {
		sort.Strings(unreferenced)
		unrefSample := unreferenced
		if len(unrefSample) > 10 {
			unrefSample = unrefSample[:10]
		}
		undefSample := undefined
		if len(undefSample) > 10 {
			undefSample = undefSample[:10]
		}
		unrefDiag := unreferenced
		if len(unrefDiag) > 5 {
			unrefDiag = unrefDiag[:5]
		}
		undefDiag := undefined
		if len(undefDiag) > 5 {
			undefDiag = undefDiag[:5]
		}
		unrefVals := make([]contract.Value, len(unrefDiag))
		for i, n := range unrefDiag {
			unrefVals[i] = firstRunes(n, 32)
		}
		undefVals := make([]contract.Value, len(undefDiag))
		for i, n := range undefDiag {
			undefVals[i] = firstRunes(n, 32)
		}
		return checked(NewCheck("verify", "符號說明 entries inconsistent with 實施方式.",
			"check.tw.spec.symbolTableConsistency.verify").
			DetailsKey("details.tw.symbolTableConsistency").
			Params(Obj(V("symbol_table_inconsistency", Obj(
				V("unreferenced", Strs(unrefSample)),
				V("undefined", Strs(undefSample)),
			)))).
			Reference("專利審查基準").
			Diag(dx(
				I("unreferenced_count", len(unreferenced)),
				I("undefined_count", len(undefined)),
				I("total_table_entries", len(doc.SymbolTable)),
				V("unreferenced_sample", unrefVals),
				V("undefined_sample", undefVals),
			)))
	}
	return checked(NewCheck("pass", "符號說明 entries consistent with specification.",
		"check.tw.spec.symbolTableConsistency.pass").Reference("專利審查基準"))
}

// CheckTWIndigenousTerms mirrors check_indigenous_terms.
func CheckTWIndigenousTerms(doc *parser.TwPatentDocument) []contract.CheckItem {
	text := twAllSpecText(doc)
	hits := []string{}
	for _, term := range twIndigenousTerms {
		if strings.Contains(text, term) {
			hits = append(hits, term)
		}
	}
	sort.Strings(hits)
	if len(hits) > 0 {
		items := make([]contract.Value, 0, len(hits))
		for _, t := range hits {
			items = append(items, Obj(S("kind", "term"), S("token", t)))
		}
		sample := hits
		if len(sample) > 10 {
			sample = sample[:10]
		}
		return checked(NewCheck("verify",
			"Indigenous terminology found: "+strings.Join(hits, ", ")+".",
			"check.tw.spec.indigenousTerms.verify").
			Details(strings.Join(hits, ", ")).
			DetailsKey("details.tw.indigenousTerms").
			Params(Obj(
				I("count", len(hits)),
				V("terms", Strs(hits)),
				V("flagged_phrases", Obj(V("items", items))),
			)).
			Reference("原住民族傳統智慧創作保護條例").
			Diag(dx(
				I("flagged_count", len(hits)),
				I("first_hit_charlen", len([]rune(hits[0]))),
				V("hit_terms", Strs(sample)),
				I("total_terms_scanned", len(twIndigenousTerms)),
			)))
	}
	return checked(NewCheck("pass", "No indigenous terminology references found.",
		"check.tw.spec.indigenousTerms.pass").Reference("原住民族傳統智慧創作保護條例"))
}

// twAllSpecTextForD1 concatenates the body sections scanned by D1/D3.
func twAllSpecTextForD1(doc *parser.TwPatentDocument) string {
	parts := []string{}
	parts = append(parts, doc.TechnicalField...)
	parts = append(parts, doc.PriorArt...)
	parts = append(parts, doc.Disclosure...)
	parts = append(parts, doc.Embodiment...)
	return strings.Join(parts, " ")
}

// twCNNumeralPairs reuses the CN pair extractor (the CJK comparison is
// script-agnostic) and returns (numeral, head noun) pairs.
func twCNNumeralPairs(text string) []struct{ numeral, name string } {
	out := []struct{ numeral, name string }{}
	seen := map[string]bool{}
	for _, m := range cnRefNumAfterNoun.FindAll(text) {
		rawNoun := m.GroupByName("noun")
		if countCJK(rawNoun) < 2 {
			continue
		}
		num := m.GroupByName("num")
		head := cnHeadNoun(rawNoun)
		if head == "" {
			continue
		}
		key := num + "\x00" + head
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, struct{ numeral, name string }{num, head})
	}
	return out
}

// CheckTWNumeralConsistency mirrors check_numeral_consistency_tw.
func CheckTWNumeralConsistency(doc *parser.TwPatentDocument) []contract.CheckItem {
	specText := twAllSpecTextForD1(doc)
	if specText == "" {
		return checked(NewCheck("pass", "無附圖標記一致性問題（說明書為空）。",
			"check.tw.spec.numeralConsistency.pass").Reference("專利法施行細則 §19 第2款"))
	}
	pairs := twCNNumeralPairs(specText)
	if len(pairs) == 0 {
		return checked(NewCheck("pass", "未檢測到附圖標記。",
			"check.tw.spec.numeralConsistency.pass").Reference("專利法施行細則 §19 第2款"))
	}
	byNum := map[string]map[string]int{}
	for _, p := range pairs {
		if byNum[p.numeral] == nil {
			byNum[p.numeral] = map[string]int{}
		}
		byNum[p.numeral][p.name]++
	}
	conflicts := []string{}
	for num, names := range byNum {
		total := 0
		keys := []string{}
		for name, c := range names {
			total += c
			keys = append(keys, name)
		}
		if total < 3 || len(keys) < 2 {
			continue
		}
		qualifying := []string{}
		for _, name := range keys {
			if names[name] >= 2 {
				qualifying = append(qualifying, name)
			}
		}
		if len(qualifying) < 2 {
			continue
		}
		disjoint := false
		for i := 0; i < len(qualifying); i++ {
			for j := i + 1; j < len(qualifying); j++ {
				if !shareCJKChar(qualifying[i], qualifying[j]) {
					disjoint = true
				}
			}
		}
		if disjoint {
			conflicts = append(conflicts, num)
		}
	}
	if len(conflicts) == 0 {
		return checked(NewCheck("pass", "附圖標記與所指稱元件名稱一致。",
			"check.tw.spec.numeralConsistency.pass").Reference("專利法施行細則 §19 第2款"))
	}
	sort.Strings(conflicts)
	return checked(buildTWD1CheckItem(conflicts, "verify", "verify"))
}

// buildTWD1CheckItem mirrors _build_tw_d1_check_item, including the amend
// branch the registry declares (the frozen wheel emits the ADVISORY verify
// tier; the amend implementation stays reachable for the registered key).
func buildTWD1CheckItem(conflicts []string, status, suffix string) *Check {
	inlineParts := conflicts
	if len(inlineParts) > 3 {
		inlineParts = inlineParts[:3]
	}
	inline := strings.Join(inlineParts, "；")
	if len(conflicts) > 3 {
		inline += "（另 " + strconv.Itoa(len(conflicts)-3) + " 處）"
	}
	if status == "amend" {
		return NewCheck("amend",
			strconv.Itoa(len(conflicts))+" 個元件代表符號的使用前後不一致。範例："+inline,
			"check.tw.spec.numeralConsistency.amend").
			DetailsKey("details.tw.numeralConsistency").
			Params(Obj(
				I("count", len(conflicts)),
				V("findings", []contract.Value{}),
				I("extra", 0),
				S("inline_summary", inline),
			)).
			Reference("專利法施行細則 §19 第2款").
			Diag(dx(
				I("conflict_count", len(conflicts)),
				I("instance_collisions", 0),
				I("element_collisions", 0),
				V("samples", []contract.Value{}),
			))
	}
	return NewCheck("verify",
		strconv.Itoa(len(conflicts))+" 個元件代表符號可能使用不一致，建議複查。範例："+inline,
		"check.tw.spec.numeralConsistency.verify").
		DetailsKey("details.tw.numeralConsistency").
		Params(Obj(
			I("count", len(conflicts)),
			V("findings", []contract.Value{}),
			I("extra", 0),
			S("inline_summary", inline),
		)).
		Reference("專利法施行細則 §19 第2款").
		Diag(dx(
			I("conflict_count", len(conflicts)),
			I("instance_collisions", 0),
			I("element_collisions", 0),
			V("samples", []contract.Value{}),
		))
}

// CheckTWSymbolTableCoverage mirrors check_symbol_table_coverage_tw.
func CheckTWSymbolTableCoverage(doc *parser.TwPatentDocument) []contract.CheckItem {
	if len(doc.SymbolTable) == 0 {
		return checked(NewCheck("pass", "符號說明 not present (separate check).",
			"check.tw.spec.symbolTableCoverage.pass").Reference("專利法施行細則 §19 第2款"))
	}
	specText := twAllSpecTextForD1(doc)
	if specText == "" {
		return checked(NewCheck("pass", "符號說明 coverage check skipped (no spec body text).",
			"check.tw.spec.symbolTableCoverage.pass").Reference("專利法施行細則 §19 第2款"))
	}
	pairs := twCNNumeralPairs(specText)
	usedNumerals := map[string]string{}
	counts := map[string]int{}
	for _, p := range pairs {
		display := p.name
		if idx := strings.Index(p.name, "|"); idx >= 0 {
			display = p.name[idx+1:]
		}
		if _, ok := usedNumerals[p.numeral]; !ok {
			usedNumerals[p.numeral] = display
		}
		counts[p.numeral]++
	}
	if len(usedNumerals) == 0 {
		return checked(NewCheck("pass", "符號說明 coverage check skipped (no numerals in spec body).",
			"check.tw.spec.symbolTableCoverage.pass").Reference("專利法施行細則 §19 第2款"))
	}

	declared := map[string]bool{}
	for _, entry := range doc.SymbolTable {
		for _, piece := range rx.MustCompile(`[~\-、,，]`).Split(entry.Numeral) {
			piece = pystr.Strip(piece)
			if piece == "" {
				continue
			}
			declared[piece] = true
			digits := ""
			for _, r := range piece {
				if r >= '0' && r <= '9' {
					digits += string(r)
				}
			}
			if digits != "" {
				n, err := strconv.Atoi(digits)
				if err == nil {
					declared[strconv.Itoa(n)] = true
				}
			}
		}
	}
	undeclared := []string{}
	for num := range usedNumerals {
		if declared[num] {
			continue
		}
		minCount := 3
		if num != "" && ((num[0] >= 'A' && num[0] <= 'Z') || (num[0] >= 'a' && num[0] <= 'z')) {
			minCount = 2
		}
		if counts[num] < minCount {
			continue
		}
		undeclared = append(undeclared, num)
	}
	declaredNames := map[string]bool{}
	for _, entry := range doc.SymbolTable {
		if entry.Name != "" {
			declaredNames[pystr.Strip(entry.Name)] = true
		}
	}
	filtered := []string{}
	for _, n := range undeclared {
		if !declaredNames[usedNumerals[n]] {
			filtered = append(filtered, n)
		}
	}
	undeclared = filtered
	sort.Strings(undeclared)

	if len(undeclared) == 0 {
		return checked(NewCheck("pass", "符號說明 coverage complete.",
			"check.tw.spec.symbolTableCoverage.pass").Reference("專利法施行細則 §19 第2款"))
	}

	grouped := map[string][]string{}
	for _, num := range undeclared {
		grouped[usedNumerals[num]] = append(grouped[usedNumerals[num]], num)
	}
	type group struct {
		name        string
		numerals    []string
		refnumCount int
		occurrences int
	}
	groups := []group{}
	for name, nums := range grouped {
		sort.Slice(nums, func(i, j int) bool { return numeralLess(nums[i], nums[j]) })
		occ := 0
		for _, n := range nums {
			occ += counts[n]
		}
		groups = append(groups, group{name, nums, len(nums), occ})
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].refnumCount != groups[j].refnumCount {
			return groups[i].refnumCount > groups[j].refnumCount
		}
		return numeralLess(groups[i].numerals[0], groups[j].numerals[0])
	})

	sample := groups
	if len(sample) > 10 {
		sample = sample[:10]
	}
	extra := 0
	if len(groups) > 10 {
		extra = len(groups) - 10
	}
	findings := []contract.Value{}
	for _, g := range sample {
		findings = append(findings, Obj(
			V("numerals", Strs(g.numerals)),
			I("numerals_count", len(g.numerals)),
			I("occurrences", g.occurrences),
			I("name_charlen", len([]rune(g.name))),
		))
	}
	inlineParts := []string{}
	for i, g := range groups {
		if i >= 3 {
			break
		}
		numsStr := twFormatNumerals(g.numerals)
		if g.refnumCount > 1 {
			numsStr += ", " + strconv.Itoa(g.refnumCount) + " refnums"
		}
		if g.name != "" {
			inlineParts = append(inlineParts, `"`+g.name+`" (`+numsStr+`)`)
		} else {
			inlineParts = append(inlineParts, "("+numsStr+")")
		}
	}
	inline := strings.Join(inlineParts, "; ")
	if len(groups) > 3 {
		inline += " (+" + strconv.Itoa(len(groups)-3) + " more groups)"
	}
	tableSample := []contract.Value{}
	for i, e := range doc.SymbolTable {
		if i >= 10 {
			break
		}
		tableSample = append(tableSample, e.Numeral)
	}
	return checked(NewCheck("amend",
		strconv.Itoa(len(groups))+" undeclared element(s) covering "+strconv.Itoa(len(undeclared))+
			" 附圖標記，未列於符號說明："+inline,
		"check.tw.spec.symbolTableCoverage.amend").
		DetailsKey("details.tw.symbolTableCoverage").
		Params(Obj(
			I("count", len(groups)),
			I("refnum_count", len(undeclared)),
			V("findings", findings),
			I("extra", extra),
			S("inline_summary", inline),
		)).
		Reference("專利法施行細則 §19 第2款").
		Diag(dx(
			I("undeclared_count", len(undeclared)),
			I("group_count", len(groups)),
			I("symbol_table_size", len(doc.SymbolTable)),
			V("findings", findings),
			V("parsed_table_numerals_sample", tableSample),
		)))
}

func numeralLess(a, b string) bool {
	ai, aok := numeralPrefixInt(a)
	bi, bok := numeralPrefixInt(b)
	if aok && bok {
		if ai != bi {
			return ai < bi
		}
		return a < b
	}
	if aok != bok {
		return aok
	}
	return a < b
}

func numeralPrefixInt(s string) (int, bool) {
	digits := ""
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits += string(r)
			continue
		}
		break
	}
	if digits == "" {
		return 0, false
	}
	n, _ := strconv.Atoi(digits)
	return n, true
}

func twFormatNumerals(nums []string) string {
	digits := []int{}
	nonDigits := []string{}
	for _, n := range nums {
		if v, ok := numeralPrefixInt(n); ok && len(n) == len(strconv.Itoa(v)) {
			digits = append(digits, v)
		} else {
			nonDigits = append(nonDigits, n)
		}
	}
	sort.Ints(digits)
	ranges := []string{}
	if len(digits) > 0 {
		start, end := digits[0], digits[0]
		for _, n := range digits[1:] {
			if n == end+1 {
				end = n
				continue
			}
			if start == end {
				ranges = append(ranges, strconv.Itoa(start))
			} else {
				ranges = append(ranges, strconv.Itoa(start)+"-"+strconv.Itoa(end))
			}
			start, end = n, n
		}
		if start == end {
			ranges = append(ranges, strconv.Itoa(start))
		} else {
			ranges = append(ranges, strconv.Itoa(start)+"-"+strconv.Itoa(end))
		}
	}
	return strings.Join(append(ranges, nonDigits...), ", ")
}
