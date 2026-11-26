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

// CN specification checks, mirrors patentlint.analysis.cn_specification.

var cnCanonicalOrder = []string{
	"technical_field", "background", "summary", "drawings_description", "detailed_description",
}

var cnSectionNames = map[string]string{
	"technical_field":      "技术领域",
	"background":           "背景技术",
	"summary":              "发明内容",
	"drawings_description": "附图说明",
	"detailed_description": "具体实施方式",
}

var (
	cnParaNumPrefixRe  = rx.MustCompile(`^\[(\d{4})\]`)
	cnFigureCaptionRe  = rx.MustCompile(`^\s*图\s*\d+[A-Za-z]?\s*$`)
	cnParaNumStripRe   = rx.MustCompile(`^\[\d{4}\][\s\u3000\t]*`)
	cnFigureRefRe      = rx.MustCompile(`图\s*(\d+)`)
	cnClaimRefRe       = rx.MustCompile(`权利要求\s*\d+[^所。]{0,20}所述`)
	cnSpecTrademarkRe  = rx.MustCompile(`[®™©]`)
	cnSpecCommercialRe = rx.MustCompile(`[A-Z0-9]{2,}-\d{2,}|(?:Model|型号)`, rx.IgnoreCase)
)

var cnNonProseBodyPatterns = []*rx.Regex{
	rx.MustCompile(`^\[(?:化|表|式)\s*\d+[A-Za-z]?\s*\].*$`),
	rx.MustCompile(`^\[[^\]]{1,20}\]\s*$`),
	rx.MustCompile(`^[＜〈<][^＞〉>]+[＞〉>]\s*$`),
	rx.MustCompile(`^\([^)]*(?:\([^)]*\)[^)]*)*\)\s*$`),
	rx.MustCompile(`^（[^）]*(?:（[^）]*）[^）]*)*）\s*$`),
	rx.MustCompile(`^$`),
	rx.MustCompile(`^\[(?:专利文献|非专利文献)\s*\d+\].*$`),
}

func cnAllParagraphs(doc *parser.CnPatentDocument) []string {
	out := []string{}
	out = append(out, doc.TechnicalField...)
	out = append(out, doc.Background...)
	out = append(out, doc.Summary...)
	out = append(out, doc.DrawingsDescription...)
	out = append(out, doc.DetailedDescription...)
	return out
}

func cnAllSpecText(doc *parser.CnPatentDocument) string {
	return strings.Join(cnAllParagraphs(doc), "\n")
}

func isSkipParagraphEndingCN(text string) bool {
	if cnFigureCaptionRe.Match(text) {
		return true
	}
	body := pystr.Strip(cnParaNumStripRe.ReplaceAll(text, ""))
	for _, p := range cnNonProseBodyPatterns {
		if p.Match(body) {
			return true
		}
	}
	return false
}

// CheckCNRequiredSections mirrors check_required_sections.
func CheckCNRequiredSections(doc *parser.CnPatentDocument) []contract.CheckItem {
	missing := []string{}
	validAnchor := map[string]bool{"body_anchor": true, "page_header": true}

	if pystr.Strip(doc.AbstractText) == "" {
		missing = append(missing, "摘要")
	}

	required := []struct {
		key   string
		paras []string
	}{
		{"technical_field", doc.TechnicalField},
		{"background", doc.Background},
		{"summary", doc.Summary},
		{"detailed_description", doc.DetailedDescription},
	}
	for _, r := range required {
		hasContent := false
		for _, p := range r.paras {
			if pystr.Strip(p) != "" {
				hasContent = true
				break
			}
		}
		if !hasContent {
			missing = append(missing, cnSectionNames[r.key])
		}
	}

	if len(doc.FigureRefs) > 0 {
		hasDrawings := false
		for _, p := range doc.DrawingsDescription {
			if pystr.Strip(p) != "" {
				hasDrawings = true
				break
			}
		}
		if !hasDrawings {
			missing = append(missing, cnSectionNames["drawings_description"])
		}
	}

	claimsAnchor := validAnchor[doc.SectionSourceStrategies["claims"]]
	if !claimsAnchor || len(doc.Claims) == 0 {
		missing = append(missing, "权利要求书")
	}

	if len(missing) > 0 {
		sectionsStr := strings.Join(missing, ", ")
		items := make([]contract.Value, 0, len(missing))
		for _, s := range missing {
			items = append(items, Obj(S("kind", "section"), S("token", s)))
		}
		sample := missing
		if len(sample) > 10 {
			sample = sample[:10]
		}
		return checked(NewCheck("amend", "Missing required sections: "+sectionsStr,
			"check.cn.spec.requiredSections.amend").
			Details(sectionsStr).
			DetailsKey("details.cn.requiredSections").
			Params(Obj(
				S("sections", sectionsStr),
				V("flagged_phrases", Obj(V("items", items))),
			)).
			Reference("专利法 §26 第1款、专利法实施细则 §20").
			Diag(dx(
				I("missing_count", len(missing)),
				S("first_missing", missing[0]),
				V("missing_sections", Strs(sample)),
				S("input_format", doc.InputFormat),
				V("claims_strategy", nilIfEmptyString(doc.SectionSourceStrategies["claims"])),
				I("claims_count", len(doc.Claims)),
			)))
	}
	return checked(NewCheck("pass", "All required sections are present.",
		"check.cn.spec.requiredSections.pass").Reference("专利法 §26 第1款、专利法实施细则 §20"))
}

// CheckCNSectionOrdering mirrors check_section_ordering.
func CheckCNSectionOrdering(doc *parser.CnPatentDocument) []contract.CheckItem {
	canonicalIndex := map[string]int{}
	for i, name := range cnCanonicalOrder {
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
		canon := cnCanonicalOrder
		if len(canon) > 10 {
			canon = canon[:10]
		}
		return checked(NewCheck("amend", "Specification sections are not in the required order.",
			"check.cn.spec.sectionOrdering.amend").
			DetailsKey("details.cn.sectionOrdering").
			Reference("专利法实施细则 §20").
			Diag(dx(
				I("sections_seen", len(indices)),
				I("total_canonical_sections", len(cnCanonicalOrder)),
				V("section_order_actual", Strs(order)),
				V("canonical_order", Strs(canon)),
				V("first_disorder_at", firstDisorder),
			)))
	}
	return checked(NewCheck("pass", "Specification sections are in the correct order.",
		"check.cn.spec.sectionOrdering.pass").Reference("专利法实施细则 §20"))
}

// CheckCNParagraphNumbering mirrors check_paragraph_numbering.
func CheckCNParagraphNumbering(doc *parser.CnPatentDocument) []contract.CheckItem {
	switch doc.InputFormat {
	case "xml":
		nums := doc.ParagraphNumbers
		if len(nums) > 0 {
			counts := map[int]int{}
			for _, n := range nums {
				counts[n]++
			}
			duplicates := []int{}
			for n, c := range counts {
				if c > 1 {
					duplicates = append(duplicates, n)
				}
			}
			sort.Ints(duplicates)
			if len(duplicates) > 0 {
				parts := make([]string, len(duplicates))
				for i, n := range duplicates {
					parts[i] = strconv.Itoa(n)
				}
				sample := duplicates
				if len(sample) > 10 {
					sample = sample[:10]
				}
				return checked(NewCheck("amend",
					"Duplicate paragraph numbers detected: paragraphs "+strings.Join(parts, ", ")+".",
					"check.cn.spec.paragraphNumbering.amendXmlDuplicate").
					DetailsKey("details.cn.paragraphNumberingXml").
					Params(Obj(I("count", len(duplicates)), V("paragraphs", Ints(duplicates)))).
					Reference("审查指南").
					Diag(dx(
						S("reason_code", "duplicate"),
						I("duplicate_count", len(duplicates)),
						I("total_paragraphs", len(nums)),
						V("duplicate_sample", Ints(sample)),
						I("first_duplicate", duplicates[0]),
					)))
			}
			for i := 1; i < len(nums); i++ {
				if nums[i] != nums[i-1]+1 {
					return checked(NewCheck("amend",
						"Paragraph numbering has a gap: paragraph "+strconv.Itoa(nums[i-1])+
							" is followed by "+strconv.Itoa(nums[i])+".",
						"check.cn.spec.paragraphNumbering.amendXmlGap").
						DetailsKey("details.cn.paragraphNumberingXml").
						Params(Obj(I("prev", nums[i-1]), I("next", nums[i]))).
						Reference("审查指南").
						Diag(dx(
							S("reason_code", "gap"),
							I("gap_size", nums[i]-nums[i-1]),
							I("total_paragraphs", len(nums)),
							I("prev_value", nums[i-1]),
							I("next_value", nums[i]),
							I("gap_position", i),
							B("is_backward", nums[i] < nums[i-1]),
						)))
				}
			}
		}
	case "docx":
		if doc.HasParagraphNumbering {
			sample := doc.ParagraphNumbers
			if len(sample) > 5 {
				sample = sample[:5]
			}
			sampleStrs := make([]string, len(sample))
			for i, n := range sample {
				sampleStrs[i] = strconv.Itoa(n)
			}
			var total contract.Value
			if len(doc.ParagraphNumbers) > 0 {
				total = int64(len(doc.ParagraphNumbers))
			}
			return checked(NewCheck("amend",
				"Manual paragraph numbering found in .docx - CNIPA forbids this.",
				"check.cn.spec.paragraphNumbering.amendDocx").
				DetailsKey("details.cn.paragraphNumberingDocx").
				Reference("审查指南").
				Diag(dx(
					S("reason_code", "manual_docx_numbering"),
					V("total_paragraphs", total),
					V("sample_numbers", Strs(sampleStrs)),
				)))
		}
	}
	return checked(NewCheck("pass", "Paragraph numbering is correct.",
		"check.cn.spec.paragraphNumbering.pass").Reference("审查指南"))
}

// CheckCNParagraphEnding mirrors check_paragraph_ending.
func CheckCNParagraphEnding(doc *parser.CnPatentDocument) []contract.CheckItem {
	sections := []struct {
		paras   []string
		relaxed bool
	}{
		{doc.TechnicalField, false},
		{doc.Background, false},
		{doc.Summary, true},
		{doc.DrawingsDescription, true},
		{doc.DetailedDescription, true},
	}

	badParagraphs := []contract.Value{}
	badFindings := []contract.Value{}
	ordinal := 0
	lastParaNum := ""
	hasLastParaNum := false

	for _, section := range sections {
		for _, para := range section.paras {
			stripped := pystr.Strip(para)
			if stripped == "" {
				continue
			}
			ordinal++
			if m := cnParaNumPrefixRe.MatchAt(stripped, 0); m != nil {
				lastParaNum = m.Group(1)
				hasLastParaNum = true
			}
			if isSkipParagraphEndingCN(stripped) {
				continue
			}
			runes := []rune(stripped)
			last := runes[len(runes)-1]
			valid := last == '。' || last == '！' || last == '？'
			if section.relaxed {
				valid = valid || last == '；' || last == '：'
			}
			if valid {
				continue
			}
			if section.relaxed && (strings.HasSuffix(stripped, "；以及") || strings.HasSuffix(stripped, "；及")) {
				continue
			}
			var label contract.Value
			if hasLastParaNum {
				label = "[" + lastParaNum + "]"
			} else {
				label = int64(ordinal)
			}
			badParagraphs = append(badParagraphs, label)
			if len(badFindings) < 5 {
				badFindings = append(badFindings, Obj(
					V("paragraph_label", label),
					I("last_char_codepoint", int(last)),
					S("last_30_chars", lastRunes(stripped, 30)),
					B("relaxed_section", section.relaxed),
				))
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
			"check.cn.spec.paragraphEnding.verify").
			Details(strconv.Itoa(len(badParagraphs)) + " paragraphs").
			DetailsKey("details.cn.paragraphEnding").
			Params(Obj(I("count", len(badParagraphs)), V("paragraphs", badParagraphs))).
			Reference("审查指南").
			Diag(dx(
				I("flagged_count", len(badParagraphs)),
				I("total_paragraphs_scanned", ordinal),
				V("findings", badFindings),
			)))
	}
	return checked(NewCheck("pass", "All paragraphs have valid ending punctuation.",
		"check.cn.spec.paragraphEnding.pass").Reference("审查指南"))
}

func sortedFigureNumbers(set map[string]bool) []string {
	out := []string{}
	for k := range set {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		a, _ := strconv.Atoi(out[i])
		b, _ := strconv.Atoi(out[j])
		return a < b
	})
	return out
}

// CheckCNFigureRefConsistency mirrors check_figure_reference_consistency.
func CheckCNFigureRefConsistency(doc *parser.CnPatentDocument) []contract.CheckItem {
	drawingsText := strings.Join(doc.DrawingsDescription, "\n")
	detailText := strings.Join(doc.DetailedDescription, "\n")

	if pystr.Strip(drawingsText) == "" && pystr.Strip(detailText) == "" {
		return checked(NewCheck("pass", "No drawings sections to check.",
			"check.cn.spec.figureRefConsistency.pass").Reference("审查指南"))
	}

	drawings := map[string]bool{}
	for _, m := range cnFigureRefRe.FindAll(drawingsText) {
		drawings[m.Group(1)] = true
	}
	detail := map[string]bool{}
	for _, m := range cnFigureRefRe.FindAll(detailText) {
		detail[m.Group(1)] = true
	}

	onlyDrawings := []string{}
	for k := range drawings {
		if !detail[k] {
			onlyDrawings = append(onlyDrawings, k)
		}
	}
	onlyDetail := []string{}
	for k := range detail {
		if !drawings[k] {
			onlyDetail = append(onlyDetail, k)
		}
	}
	onlyDrawings = sortedFigureNumbers(mapSet(onlyDrawings))
	onlyDetail = sortedFigureNumbers(mapSet(onlyDetail))

	if len(onlyDrawings) > 0 || len(onlyDetail) > 0 {
		toInts := func(xs []string) []contract.Value {
			out := make([]contract.Value, len(xs))
			for i, x := range xs {
				n, _ := strconv.Atoi(x)
				out[i] = int64(n)
			}
			return out
		}
		onlyDrawingsVals := toInts(onlyDrawings)
		onlyDetailVals := toInts(onlyDetail)
		sampleD := onlyDrawings
		if len(sampleD) > 10 {
			sampleD = sampleD[:10]
		}
		sampleE := onlyDetail
		if len(sampleE) > 10 {
			sampleE = sampleE[:10]
		}
		return checked(NewCheck("amend",
			"Figure references differ between 附图说明 and 具体实施方式.",
			"check.cn.spec.figureRefConsistency.amend").
			DetailsKey("details.cn.figureRefConsistency").
			Params(Obj(
				V("figure_ref_inconsistency", Obj(
					V("only_drawings", onlyDrawingsVals),
					V("only_embodiment", onlyDetailVals),
					S("jurisdiction", "cn"),
				)),
			)).
			Reference("审查指南").
			Diag(dx(
				I("only_drawings_count", len(onlyDrawings)),
				I("only_embodiment_count", len(onlyDetail)),
				I("total_drawings", len(drawings)),
				I("total_detail", len(detail)),
				V("only_drawings_sample", toInts(sampleD)),
				V("only_embodiment_sample", toInts(sampleE)),
			)))
	}
	return checked(NewCheck("pass", "Figure references are consistent across sections.",
		"check.cn.spec.figureRefConsistency.pass").Reference("审查指南"))
}

func mapSet(xs []string) map[string]bool {
	m := map[string]bool{}
	for _, x := range xs {
		m[x] = true
	}
	return m
}

// CheckCNPatentTypeTerminology mirrors check_patent_type_terminology.
func CheckCNPatentTypeTerminology(doc *parser.CnPatentDocument) []contract.CheckItem {
	text := cnAllSpecText(doc)
	inventionTerms := []string{"本发明", "此发明"}
	utilityTerms := []string{"本实用新型", "此实用新型"}
	invCount := strings.Count(text, inventionTerms[0]) + strings.Count(text, inventionTerms[1])
	utilCount := strings.Count(text, utilityTerms[0]) + strings.Count(text, utilityTerms[1])

	if invCount > 0 && utilCount > 0 {
		minority := ""
		if invCount >= utilCount {
			for _, t := range utilityTerms {
				if strings.Contains(text, t) {
					minority = t
					break
				}
			}
			if minority == "" {
				minority = utilityTerms[0]
			}
		} else {
			for _, t := range inventionTerms {
				if strings.Contains(text, t) {
					minority = t
					break
				}
			}
			if minority == "" {
				minority = inventionTerms[0]
			}
		}
		minCount, maxCount := invCount, utilCount
		if minCount > maxCount {
			minCount, maxCount = maxCount, minCount
		}
		return checked(NewCheck("verify", "Mixed patent type terminology found.",
			"check.cn.spec.patentTypeTerminology.verify").
			Details("Minority term: " + minority).
			DetailsKey("details.cn.patentTypeTerminology").
			Params(Obj(S("term", minority))).
			Reference("审查指南").
			Diag(dx(
				I("invention_count", invCount),
				I("utility_count", utilCount),
				S("minority_term", minority),
				I("minority_count", minCount),
				I("majority_count", maxCount),
			)))
	}
	return checked(NewCheck("pass", "Patent type terminology is consistent.",
		"check.cn.spec.patentTypeTerminology.pass").Reference("审查指南"))
}

// CheckCNTitle mirrors check_title.
func CheckCNTitle(doc *parser.CnPatentDocument) []contract.CheckItem {
	title := doc.Title
	if pystr.Strip(title) == "" {
		return checked(NewCheck("amend", "Title is missing.",
			"check.cn.spec.title.amendMissing").
			DetailsKey("details.cn.titleMissing").
			Details("").
			Reference("审查指南 第一部分第一章").
			Diag(dx(
				S("reason_code", "missing"),
				I("title_charlen", 0),
				I("title_raw_charlen", len([]rune(doc.Title))),
				B("title_is_whitespace", doc.Title != "" && pystr.Strip(doc.Title) == ""),
			)))
	}

	results := []contract.CheckItem{}

	cjkCount := len(cnCJKCharRe.FindAll(title))
	if cjkCount > 25 {
		results = append(results, NewCheck("amend",
			"Title has "+strconv.Itoa(cjkCount)+" Chinese characters (max 25).",
			"check.cn.spec.title.amendLength").
			DetailsKey("details.cn.titleLength").
			Params(Obj(I("count", cjkCount))).
			Reference("审查指南 第一部分第一章").
			Diag(dx(
				S("reason_code", "length"),
				I("cjk_count", cjkCount),
				I("threshold", 25),
				I("overage", cjkCount-25),
				I("title_charlen", len([]rune(title))),
				S("first_30_chars", firstRunes(title, 30)),
			)).Item())
	}

	items := []contract.Value{}
	kinds := []string{}
	tokens := []string{}
	if m := cnSpecTrademarkRe.Search(title); m != nil {
		items = append(items, Obj(S("kind", "trademark"), S("token", m.Text())))
		kinds = append(kinds, "trademark")
		tokens = append(tokens, m.Text())
	}
	if m := cnSpecCommercialRe.Search(title); m != nil {
		items = append(items, Obj(S("kind", "commercial"), S("token", m.Text())))
		kinds = append(kinds, "commercial")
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
		results = append(results, NewCheck("amend", "Title contains prohibited content.",
			"check.cn.spec.title.amendContent").
			DetailsKey("details.cn.titleContent").
			Params(Obj(V("title_prohibited_items", Obj(V("items", items))))).
			Reference("审查指南 第一部分第一章").
			Diag(dx(
				S("reason_code", "prohibited_content"),
				I("flagged_count", len(items)),
				I("title_charlen", len([]rune(title))),
				V("flagged_kinds", flaggedKinds),
				V("tokens_sample", tokensSample),
			)).Item())
	}

	if len(results) == 0 {
		results = append(results, NewCheck("pass", "Title is acceptable.",
			"check.cn.spec.title.pass").Reference("审查指南 第一部分第一章").Item())
	}
	return results
}

// CheckCNSpecClaimReference mirrors check_spec_claim_reference.
func CheckCNSpecClaimReference(doc *parser.CnPatentDocument) []contract.CheckItem {
	badParagraphs := []int{}
	firstSnippet := ""
	ordinal := 0
	for _, para := range cnAllParagraphs(doc) {
		stripped := pystr.Strip(para)
		if stripped == "" {
			continue
		}
		ordinal++
		if m := cnClaimRefRe.Search(stripped); m != nil {
			badParagraphs = append(badParagraphs, ordinal)
			if firstSnippet == "" {
				firstSnippet = firstRunes(m.Text(), 50)
			}
		}
	}

	if len(badParagraphs) > 0 {
		parts := make([]string, len(badParagraphs))
		for i, n := range badParagraphs {
			parts[i] = strconv.Itoa(n)
		}
		parasStr := strings.Join(parts, ", ")

		sampleFindings := []contract.Value{}
		scanOrd := 0
		for _, para := range cnAllParagraphs(doc) {
			stripped := pystr.Strip(para)
			if stripped == "" {
				continue
			}
			scanOrd++
			found := false
			for _, n := range badParagraphs {
				if n == scanOrd {
					found = true
					break
				}
			}
			if !found {
				continue
			}
			m := cnClaimRefRe.Search(stripped)
			if m == nil {
				continue
			}
			sampleFindings = append(sampleFindings, Obj(
				I("paragraph_ordinal", scanOrd),
				S("matched_phrase", firstRunes(m.Text(), 80)),
			))
			if len(sampleFindings) >= 5 {
				break
			}
		}
		return checked(NewCheck("amend",
			"Specification references claims in "+strconv.Itoa(len(badParagraphs))+" paragraph(s) (paragraphs: "+parasStr+").",
			"check.cn.spec.claimReference.amend").
			Details(firstSnippet).
			DetailsKey("details.cn.specClaimReference").
			Params(Obj(
				I("count", len(badParagraphs)),
				V("paragraphs", Ints(badParagraphs)),
				S("snippet", firstSnippet),
			)).
			Reference("专利法实施细则 §20").
			Diag(dx(
				I("flagged_count", len(badParagraphs)),
				I("total_paragraphs_scanned", ordinal),
				V("findings", sampleFindings),
			)))
	}
	return checked(NewCheck("pass", "No claim references found in specification.",
		"check.cn.spec.claimReference.pass").Reference("专利法实施细则 §20"))
}

// ---------------------------------------------------------------------------
// D1 reference-numeral consistency (CN). The noun-cleaning heuristics are a
// documented precision layer (see docs/s3-status.md); this port keeps the
// emission contract (three distinct PASS messages plus the advisory VERIFY
// shape) and the conservative filters that stop measurement values from being
// read as reference numerals.
// ---------------------------------------------------------------------------

var cnRefNumAfterNoun = rx.MustCompile(
	`(?P<noun>[A-Za-z]{0,5}[\x{4E00}-\x{9FFF}]{2,12})\s*(?P<num>\d{2,4}[a-z]?)`,
)

var cnD1Prefixes = []string{"该等", "所述的", "所述", "前述", "该", "本", "其"}

var cnD1LeadingVerbs = []string{
	"包括", "包含", "具有", "具备", "含有", "设有", "设置于", "连接于",
	"固定于", "安装于", "耦合于", "用于", "用以", "通过", "经由",
}

var cnD1Conjunctions = []string{"与", "和", "及", "以及"}

func cnHeadNoun(raw string) string {
	s := pystr.Strip(raw)
	for _, p := range cnD1Prefixes {
		if strings.HasPrefix(s, p) {
			s = pystr.LStrip(s[len(p):])
		}
	}
	for _, v := range cnD1LeadingVerbs {
		if idx := strings.LastIndex(s, v); idx >= 0 && idx+len(v) < len(s) {
			s = s[idx+len(v):]
		}
	}
	for _, c := range cnD1Conjunctions {
		if idx := strings.LastIndex(s, c); idx >= 0 && idx+len(c) < len(s) {
			s = s[idx+len(c):]
		}
	}
	for _, q := range []string{"一", "一个", "一种", "第一", "第二", "第三", "第四"} {
		if strings.HasPrefix(s, q) && len([]rune(s)) > len([]rune(q))+1 {
			s = s[len(q):]
		}
	}
	if strings.HasSuffix(s, "图") {
		return ""
	}
	if len([]rune(s)) < 2 {
		return ""
	}
	return s
}

// CheckCNNumeralConsistency mirrors check_numeral_consistency_cn.
func CheckCNNumeralConsistency(doc *parser.CnPatentDocument) []contract.CheckItem {
	specText := cnAllSpecText(doc)
	if specText == "" {
		return checked(NewCheck("pass", "无附图标记一致性问题（说明书为空）。",
			"check.cn.spec.numeralConsistency.pass").Reference("专利法实施细则 §21 第2款"))
	}

	pairs := []struct {
		numeral string
		name    string
	}{}
	seen := map[string]bool{}
	for _, m := range cnRefNumAfterNoun.FindAll(specText) {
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
		pairs = append(pairs, struct {
			numeral string
			name    string
		}{num, head})
	}
	if len(pairs) == 0 {
		return checked(NewCheck("pass", "未检测到附图标记。",
			"check.cn.spec.numeralConsistency.pass").Reference("专利法实施细则 §21 第2款"))
	}

	// Count per (numeral, name); conflict requires >=3 total uses of the
	// numeral, >=2 uses per name, and a disjoint CJK char set between names.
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
		return checked(NewCheck("pass", "附图标记与所指代构件名称一致。",
			"check.cn.spec.numeralConsistency.pass").Reference("专利法实施细则 §21 第2款"))
	}
	sort.Strings(conflicts)
	return checked(buildCND1CheckItem(conflicts, "verify", "verify"))
}

// buildCND1CheckItem mirrors _build_cn_d1_check_item. The frozen wheel's call
// site is the ADVISORY verify tier; the amend branch is kept (and emitted from
// this builder) so the registered `numeralConsistency.amend` key has a real
// implementation instead of being unreachable.
func buildCND1CheckItem(conflicts []string, status, suffix string) *Check {
	inlineParts := conflicts
	if len(inlineParts) > 3 {
		inlineParts = inlineParts[:3]
	}
	inline := strings.Join(inlineParts, "；")
	if len(conflicts) > 3 {
		inline += "（另 " + strconv.Itoa(len(conflicts)-3) + " 处）"
	}
	if status == "amend" {
		return NewCheck("amend",
			strconv.Itoa(len(conflicts))+" 个附图标记的使用前后不一致。范例："+inline,
			"check.cn.spec.numeralConsistency.amend").
			DetailsKey("details.cn.numeralConsistency").
			Params(Obj(
				I("count", len(conflicts)),
				V("findings", []contract.Value{}),
				I("extra", 0),
				S("inline_summary", inline),
			)).
			Reference("专利法实施细则 §21 第2款").
			Diag(dx(
				I("conflict_count", len(conflicts)),
				I("instance_collisions", 0),
				I("element_collisions", 0),
				V("samples", []contract.Value{}),
			))
	}
	return NewCheck("verify",
		strconv.Itoa(len(conflicts))+" 个附图标记可能使用不一致，建议复查。范例："+inline,
		"check.cn.spec.numeralConsistency.verify").
		DetailsKey("details.cn.numeralConsistency").
		Params(Obj(
			I("count", len(conflicts)),
			V("findings", []contract.Value{}),
			I("extra", 0),
			S("inline_summary", inline),
		)).
		Reference("专利法实施细则 §21 第2款").
		Diag(dx(
			I("conflict_count", len(conflicts)),
			I("instance_collisions", 0),
			I("element_collisions", 0),
			V("samples", []contract.Value{}),
		))
}

func countCJK(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x4E00 && r <= 0x9FFF {
			n++
		}
	}
	return n
}

func shareCJKChar(a, b string) bool {
	seen := map[rune]bool{}
	for _, r := range a {
		if r >= 0x4E00 && r <= 0x9FFF {
			seen[r] = true
		}
	}
	for _, r := range b {
		if seen[r] {
			return true
		}
	}
	return false
}
