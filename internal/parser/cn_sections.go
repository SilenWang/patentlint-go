package parser

import (
	"sort"
	"strconv"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/patent"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// CN document structure + section extraction, mirrors
// patentlint.parser.sections_cn (五書模板 + publication-export recovery).

// CnPatentType mirrors patentlint.models.CnPatentType.
type CnPatentType string

const (
	CnInvention    CnPatentType = "INVENTION"
	CnUtilityModel CnPatentType = "UTILITY_MODEL"
)

// DocxSection mirrors patentlint.parser.docx_loader.DocxSection.
type DocxSection struct {
	HeaderText string
	Paragraphs []string
	NumprFlags []bool
}

// CnPatentDocument mirrors patentlint.models.CnPatentDocument.
type CnPatentDocument struct {
	PatentType              CnPatentType
	Title                   string
	TechnicalField          []string
	Background              []string
	Summary                 []string
	DrawingsDescription     []string
	DetailedDescription     []string
	Claims                  []patent.Claim
	AbstractText            string
	AbstractCharCount       int
	ParagraphNumbers        []int
	FigureCount             int
	FigureRefs              []string
	HasParagraphNumbering   bool
	InputFormat             string
	HasDocPageFallback      bool
	SectionSourceStrategies map[string]string
	SectionOrder            []string
}

var (
	headerSpec            = rx.MustCompile(`说明书(?!摘要|附图)`)
	headerClaims          = rx.MustCompile(`权利要求书?`)
	headerAbstract        = rx.MustCompile(`说明书摘要|摘要(?!附图)`)
	headerAbstractDrawing = rx.MustCompile(`摘要附图`)
	headerSeparators      = rx.MustCompile(`[\s\u3000\u00a0\u2000-\u200b\ufeff]+`)
	headerDrawings        = rx.MustCompile(`说明书附图`)

	paraNumPattern = rx.MustCompile(`^\[(\d{4})\]`)

	inidTitleRe    = rx.MustCompile(`^\(54\)\s*(?:发明|实用新型|外观设计)名称\s*$`)
	inidAbstractRe = rx.MustCompile(`^\(57\)\s*摘要\s*$`)
	inidCodeRe     = rx.MustCompile(`^\(\d{2}\)`)

	baCompact        = rx.MustCompile(`\s+`)
	baClaimsRe       = rx.MustCompile(`^权利要求书?(?:\d+/\d+页)?$`)
	baSpecRe         = rx.MustCompile(`^说明书(?:\d+/\d+页)?$`)
	baAbstractRe     = rx.MustCompile(`^(?:说明书摘要|摘要)(?:\d+/\d+页)?$`)
	baAbstractDrawRe = rx.MustCompile(`^(?:说明书)?摘要附图(?:\d+/\d+页)?$`)
	baDrawingsRe     = rx.MustCompile(`^(?:说明书)?附图(?:\d+/\d+页)?$`)
	docPageGuardRe   = rx.MustCompile(`^doc-?page`, rx.IgnoreCase)

	claimStartRe      = rx.MustCompile(`^\s*\d+\s*[.．。、]`)
	figureRefRe       = rx.MustCompile(`图\s*(\d+[a-zA-Z]?)`)
	twBracketHeaderRe = rx.MustCompile(`^【[^\d].+?】`, rx.Multiline)
	cnNumberedClaimRe = rx.MustCompile(`^\s*\d+[.．。]\s*`, rx.Multiline)
)

const claimDensityMin = 3

// specSubsections mirrors _SPEC_SUBSECTIONS in declaration order.
var specSubsections = []struct {
	Key   string
	Regex *rx.Regex
}{
	{"technical_field", rx.MustCompile(`^[\s\u3000]*技术领域[\s\u3000]*$`)},
	{"background", rx.MustCompile(`^[\s\u3000]*背景技术[\s\u3000]*$`)},
	{"background", rx.MustCompile(`^[\s\u3000]*先前技术[\s\u3000]*$`)},
	{"background", rx.MustCompile(`^[\s\u3000]*先前技术文献[\s\u3000]*$`)},
	{"background", rx.MustCompile(`^[\s\u3000]*专利文献[\s\u3000]*$`)},
	{"background", rx.MustCompile(`^[\s\u3000]*非专利文献[\s\u3000]*$`)},
	{"summary", rx.MustCompile(`^[\s\u3000]*发明内容[\s\u3000]*$`)},
	{"drawings_description", rx.MustCompile(`^[\s\u3000]*附图说明[\s\u3000]*$`)},
	{"detailed_description", rx.MustCompile(`^[\s\u3000]*具体实施方式[\s\u3000]*$`)},
}

func cnCompact(text string) string {
	return pystr.Strip(baCompact.ReplaceAll(text, ""))
}

// classifyBodyAnchor mirrors _classify_body_anchor.
func classifyBodyAnchor(text string) string {
	if text == "" {
		return ""
	}
	if docPageGuardRe.Match(text) {
		return ""
	}
	compact := cnCompact(text)
	if compact == "" {
		return ""
	}
	switch {
	case baAbstractDrawRe.Match(compact):
		return "abstract_drawing"
	case baAbstractRe.Match(compact):
		return "abstract"
	case baDrawingsRe.Match(compact):
		return "drawings"
	case baClaimsRe.Match(compact):
		return "claims"
	case baSpecRe.Match(compact):
		return "specification"
	}
	return ""
}

// identifySection mirrors _identify_section (search, not match).
func identifySection(headerText string) string {
	if headerText == "" {
		return ""
	}
	headerText = headerSeparators.ReplaceAll(headerText, "")
	if headerText == "" {
		return ""
	}
	switch {
	case headerAbstractDrawing.Match(headerText):
		return "abstract_drawing"
	case headerAbstract.Match(headerText):
		return "abstract"
	case headerDrawings.Match(headerText):
		return "drawings"
	case headerClaims.Match(headerText):
		return "claims"
	case headerSpec.Match(headerText):
		return "specification"
	}
	return ""
}

func anySubsectionHeader(para string) bool {
	for _, s := range specSubsections {
		if s.Regex.Match(para) {
			return true
		}
	}
	return false
}

// mergePublicationContinuations mirrors _merge_publication_continuations.
func mergePublicationContinuations(paragraphs []string) []string {
	found := false
	for _, p := range paragraphs {
		if paraNumPattern.Match(p) {
			found = true
			break
		}
	}
	if !found {
		out := make([]string, len(paragraphs))
		copy(out, paragraphs)
		return out
	}

	merged := []string{}
	current := ""
	hasCurrent := false
	for _, para := range paragraphs {
		if paraNumPattern.Match(para) {
			if hasCurrent {
				merged = append(merged, current)
			}
			current = para
			hasCurrent = true
			continue
		}
		if anySubsectionHeader(para) {
			if hasCurrent {
				merged = append(merged, current)
				hasCurrent = false
			}
			merged = append(merged, para)
			continue
		}
		if hasCurrent {
			current = pystr.RStrip(current) + pystr.LStrip(para)
		} else {
			merged = append(merged, para)
		}
	}
	if hasCurrent {
		merged = append(merged, current)
	}
	return merged
}

// splitSpecSubsections mirrors _split_spec_subsections.
func splitSpecSubsections(paragraphs []string) (map[string][]string, []string) {
	paragraphs = mergePublicationContinuations(paragraphs)
	result := map[string][]string{
		"technical_field":      {},
		"background":           {},
		"summary":              {},
		"drawings_description": {},
		"detailed_description": {},
	}
	sectionOrder := []string{}
	currentKey := ""
	hasCurrent := false
	for _, para := range paragraphs {
		matched := ""
		for _, s := range specSubsections {
			if s.Regex.Match(para) {
				matched = s.Key
				break
			}
		}
		if matched != "" {
			currentKey = matched
			hasCurrent = true
			seen := false
			for _, k := range sectionOrder {
				if k == matched {
					seen = true
					break
				}
			}
			if !seen {
				sectionOrder = append(sectionOrder, matched)
			}
			continue
		}
		if hasCurrent {
			result[currentKey] = append(result[currentKey], para)
		}
	}
	return result, sectionOrder
}

func detectParagraphNumbering(paragraphs []string) (bool, []int) {
	nums := []int{}
	for _, para := range paragraphs {
		if m := paraNumPattern.MatchAt(para, 0); m != nil {
			n, _ := strconv.Atoi(m.Group(1))
			nums = append(nums, n)
		}
	}
	sort.Ints(nums)
	return len(nums) > 0, nums
}

func extractInidTitleAbstract(sections []DocxSection) (string, []string) {
	paras := []string{}
	for _, s := range sections {
		paras = append(paras, s.Paragraphs...)
	}

	title := ""
	for i, p := range paras {
		if inidTitleRe.Match(pystr.Strip(p)) {
			limit := i + 5
			if limit > len(paras) {
				limit = len(paras)
			}
			for j := i + 1; j < limit; j++ {
				candidate := pystr.Strip(paras[j])
				if candidate != "" {
					title = candidate
					break
				}
			}
			break
		}
	}

	abstractParas := []string{}
	inAbstract := false
	for _, p := range paras {
		stripped := pystr.Strip(p)
		if inidAbstractRe.Match(stripped) {
			inAbstract = true
			continue
		}
		if !inAbstract {
			continue
		}
		compact := cnCompact(stripped)
		if baClaimsRe.Match(compact) || baSpecRe.Match(compact) ||
			baAbstractDrawRe.Match(compact) || baDrawingsRe.Match(compact) {
			break
		}
		if inidCodeRe.Match(stripped) {
			break
		}
		if stripped != "" {
			abstractParas = append(abstractParas, stripped)
		}
	}
	return title, abstractParas
}

func extractCNTitle(paragraphs []string) string {
	for _, para := range paragraphs {
		for _, s := range specSubsections {
			if s.Regex.Match(para) {
				return ""
			}
		}
		if pystr.Strip(para) != "" {
			return pystr.Strip(para)
		}
	}
	return ""
}

func extractFigureRefs(text string) []string {
	out := []string{}
	for _, m := range figureRefRe.FindAll(text) {
		out = append(out, m.Text())
	}
	return out
}

func countFiguresFromDescriptions(paragraphs []string) int {
	nums := map[string]bool{}
	for _, para := range paragraphs {
		for _, m := range figureRefRe.FindAll(para) {
			nums[m.Group(1)] = true
		}
	}
	return len(nums)
}

// ClassifyDocumentCN mirrors classify_document_cn.
func ClassifyDocumentCN(paragraphs []string) (bool, DetectionReason) {
	fullText := strings.Join(paragraphs, "\n")

	if JpKanaRatio(fullText) >= JPKanaRejectionRatio {
		return false, ReasonCrossScriptJapanese
	}
	if HangulRatio(fullText) >= HangulRejectionRatio {
		return false, ReasonCrossScriptKorean
	}
	if twBracketHeaderRe.Match(fullText) {
		return false, ReasonContentMissing
	}
	for _, para := range paragraphs {
		stripped := pystr.Strip(para)
		for _, s := range specSubsections {
			if s.Regex.Match(stripped) {
				return true, ReasonPatentDetected
			}
		}
		switch stripped {
		case "权利要求书", "权利要求", "说明书摘要":
			return true, ReasonPatentDetected
		}
	}
	if len(cnNumberedClaimRe.FindAll(fullText)) >= 3 && CJKRatio(fullText) >= 0.20 {
		return true, ReasonPatentDetected
	}
	return false, ReasonContentMissing
}

// cnSections is the page-header tier result.
type cnPageHeaderTier struct {
	Spec     []string
	Claims   []string
	Abstract []string
	Numpr    []bool
}

func collectCNByPageHeader(sections []DocxSection) cnPageHeaderTier {
	out := cnPageHeaderTier{Spec: []string{}, Claims: []string{}, Abstract: []string{}, Numpr: []bool{}}
	for _, section := range sections {
		part := identifySection(section.HeaderText)
		switch part {
		case "specification":
			out.Spec = append([]string{}, section.Paragraphs...)
		case "claims":
			out.Claims = append([]string{}, section.Paragraphs...)
			if len(section.NumprFlags) > 0 {
				out.Numpr = append([]bool{}, section.NumprFlags...)
			} else {
				out.Numpr = make([]bool, len(section.Paragraphs))
			}
		case "abstract":
			out.Abstract = append([]string{}, section.Paragraphs...)
		}
	}
	return out
}

type cnBodyAnchorTier struct {
	Spec        []string
	Claims      []string
	Abstract    []string
	Numpr       []bool
	AnchorCount int
}

// collectByBodyAnchor mirrors _collect_by_body_anchor.
func collectByBodyAnchor(sections []DocxSection) cnBodyAnchorTier {
	out := cnBodyAnchorTier{Spec: []string{}, Claims: []string{}, Abstract: []string{}, Numpr: []bool{}}

	flatParas := []string{}
	flatNumpr := []bool{}
	for _, section := range sections {
		flags := section.NumprFlags
		if len(flags) == 0 || len(flags) != len(section.Paragraphs) {
			flags = make([]bool, len(section.Paragraphs))
		}
		flatParas = append(flatParas, section.Paragraphs...)
		flatNumpr = append(flatNumpr, flags...)
	}

	current := ""
	seenAnchors := map[string]bool{}
	for i, para := range flatParas {
		hasNumpr := flatNumpr[i]
		anchor := classifyBodyAnchor(para)
		subMatch := anySubsectionHeader(para)

		if anchor != "" {
			if !seenAnchors[anchor] {
				out.AnchorCount++
				seenAnchors[anchor] = true
			}
			switch anchor {
			case "claims":
				current = "claims"
				continue
			case "specification":
				current = "specification"
				continue
			case "abstract":
				current = "abstract"
				continue
			case "drawings", "abstract_drawing":
				current = ""
				continue
			}
		}

		if subMatch {
			if !seenAnchors["specification"] {
				seenAnchors["specification"] = true
				out.AnchorCount++
			}
			current = "specification"
		}

		switch current {
		case "claims":
			out.Claims = append(out.Claims, para)
			out.Numpr = append(out.Numpr, hasNumpr)
		case "specification":
			out.Spec = append(out.Spec, para)
		case "abstract":
			out.Abstract = append(out.Abstract, para)
		}
	}
	return out
}

// collectByClaimDensity mirrors _collect_by_claim_density.
func collectByClaimDensity(sections []DocxSection) ([]string, []bool) {
	flatParas := []string{}
	flatNumpr := []bool{}
	for _, section := range sections {
		flags := section.NumprFlags
		if len(flags) == 0 || len(flags) != len(section.Paragraphs) {
			flags = make([]bool, len(section.Paragraphs))
		}
		flatParas = append(flatParas, section.Paragraphs...)
		flatNumpr = append(flatNumpr, flags...)
	}

	bestStart, bestEnd, bestLen := -1, -1, 0
	i := 0
	for i < len(flatParas) {
		if claimStartRe.Match(flatParas[i]) || flatNumpr[i] {
			lastClaimStart := i
			starts := 1
			j := i + 1
			for j < len(flatParas) {
				if claimStartRe.Match(flatParas[j]) || flatNumpr[j] {
					lastClaimStart = j
					starts++
					j++
					continue
				}
				if classifyBodyAnchor(flatParas[j]) != "" {
					break
				}
				if anySubsectionHeader(flatParas[j]) {
					break
				}
				j++
			}
			if starts >= claimDensityMin && starts > bestLen {
				bestStart = i
				bestEnd = lastClaimStart + 1
				bestLen = starts
			}
			i = j + 1
		} else {
			i++
		}
	}
	if bestStart < 0 {
		return []string{}, []bool{}
	}
	return append([]string{}, flatParas[bestStart:bestEnd]...), append([]bool{}, flatNumpr[bestStart:bestEnd]...)
}

// presplitMidParagraph mirrors _presplit_mid_paragraph.
func presplitMidParagraph(paragraphs []string, numprFlags []bool) ([]string, []bool) {
	outParas := []string{}
	outFlags := []bool{}
	for i, para := range paragraphs {
		npFlag := false
		if i < len(numprFlags) {
			npFlag = numprFlags[i]
		}
		split := midParagraphClaimBoundary.ReplaceAllFunc(para, func(m *rx.Match) string {
			return "\n" + pystr.LStrip(m.Text())
		})
		if !strings.Contains(split, "\n") {
			outParas = append(outParas, para)
			outFlags = append(outFlags, npFlag)
			continue
		}
		chunks := []string{}
		for _, c := range pystr.Split(split, "\n") {
			if pystr.Strip(c) != "" {
				chunks = append(chunks, pystr.Strip(c))
			}
		}
		for j, chunk := range chunks {
			outParas = append(outParas, chunk)
			if j == 0 {
				outFlags = append(outFlags, npFlag)
			} else {
				outFlags = append(outFlags, false)
			}
		}
	}
	return outParas, outFlags
}

// backfillNumprPrefixes mirrors _backfill_numpr_prefixes.
func backfillNumprPrefixes(paragraphs []string, numprFlags []bool) []string {
	if len(paragraphs) == 0 {
		return paragraphs
	}
	out := []string{}
	counter := 0
	for i, para := range paragraphs {
		hasNumpr := false
		if i < len(numprFlags) {
			hasNumpr = numprFlags[i]
		}
		if claimStartRe.Match(para) {
			out = append(out, para)
			// counter = int(re.match(r"\s*(\d+)", para).group(1))
			trimmed := pystr.LStrip(para)
			n := 0
			for _, r := range trimmed {
				if r < '0' || r > '9' {
					break
				}
				n = n*10 + int(r-'0')
			}
			counter = n
			continue
		}
		if hasNumpr {
			counter++
			out = append(out, strconv.Itoa(counter)+". "+para)
			continue
		}
		out = append(out, para)
	}
	return out
}

// ExtractCNSections mirrors extract_cn_sections_from_docx.
func ExtractCNSections(sections []DocxSection) *CnPatentDocument {
	ba := collectByBodyAnchor(sections)
	ph := collectCNByPageHeader(sections)

	strategies := map[string]string{
		"claims":        "none",
		"specification": "none",
		"abstract":      "none",
	}
	var specParagraphs, claimsParagraphs, abstractParagraphs []string
	var claimsNumpr []bool

	if ba.AnchorCount >= 2 && len(ba.Claims) > 0 {
		specParagraphs = ba.Spec
		claimsParagraphs = ba.Claims
		claimsNumpr = ba.Numpr
		abstractParagraphs = ba.Abstract
		if len(ba.Claims) > 0 {
			strategies["claims"] = "body_anchor"
		}
		if len(ba.Spec) > 0 {
			strategies["specification"] = "body_anchor"
		}
		if len(ba.Abstract) > 0 {
			strategies["abstract"] = "body_anchor"
		}
	} else if len(ph.Claims) > 0 || len(ph.Spec) > 0 {
		specParagraphs = ph.Spec
		claimsParagraphs = ph.Claims
		claimsNumpr = ph.Numpr
		abstractParagraphs = ph.Abstract
		if len(ph.Claims) > 0 {
			strategies["claims"] = "page_header"
		}
		if len(ph.Spec) > 0 {
			strategies["specification"] = "page_header"
		}
		if len(ph.Abstract) > 0 {
			strategies["abstract"] = "page_header"
		}
	} else {
		cdClaims, cdNumpr := collectByClaimDensity(sections)
		if len(cdClaims) > 0 {
			specParagraphs = ba.Spec
			claimsParagraphs = cdClaims
			claimsNumpr = cdNumpr
			abstractParagraphs = ba.Abstract
			strategies["claims"] = "claim_density"
			if len(ba.Spec) > 0 {
				strategies["specification"] = "body_anchor"
			}
			if len(ba.Abstract) > 0 {
				strategies["abstract"] = "body_anchor"
			}
		} else {
			specParagraphs = []string{}
			claimsParagraphs = []string{}
			claimsNumpr = []bool{}
			abstractParagraphs = []string{}
		}
	}

	claimsParagraphs, claimsNumpr = presplitMidParagraph(claimsParagraphs, claimsNumpr)
	claimsParagraphs = backfillNumprPrefixes(claimsParagraphs, claimsNumpr)

	subsections, sectionOrder := splitSpecSubsections(specParagraphs)
	title := extractCNTitle(specParagraphs)

	allSpecParas := []string{}
	for _, paras := range subsections {
		allSpecParas = append(allSpecParas, paras...)
	}
	hasNumbering, paraNums := detectParagraphNumbering(allSpecParas)

	claimsText := strings.Join(claimsParagraphs, "\n")
	claims := ParseCNClaims(claimsText)

	abstractText := pystr.Strip(strings.Join(abstractParagraphs, "\n"))

	if title == "" || abstractText == "" {
		inidTitle, inidAbstract := extractInidTitleAbstract(sections)
		if title == "" && inidTitle != "" {
			title = inidTitle
		}
		if abstractText == "" && len(inidAbstract) > 0 {
			abstractParagraphs = inidAbstract
			abstractText = pystr.Strip(strings.Join(abstractParagraphs, "\n"))
		}
	}

	abstractCharCount := len([]rune(strings.NewReplacer("\n", "", " ", "", "\u3000", "").Replace(abstractText)))

	detailText := strings.Join(subsections["detailed_description"], "\n")
	drawingsDescText := strings.Join(subsections["drawings_description"], "\n")
	allRefsText := detailText + "\n" + drawingsDescText
	figureRefs := extractFigureRefs(allRefsText)
	figureCount := countFiguresFromDescriptions(subsections["drawings_description"])

	bodyText := strings.Join(allSpecParas, " ")
	patentType := CnInvention
	if strings.Count(bodyText, "本实用新型") > strings.Count(bodyText, "本发明") {
		patentType = CnUtilityModel
	}

	return &CnPatentDocument{
		PatentType:              patentType,
		Title:                   title,
		TechnicalField:          subsections["technical_field"],
		Background:              subsections["background"],
		Summary:                 subsections["summary"],
		DrawingsDescription:     subsections["drawings_description"],
		DetailedDescription:     subsections["detailed_description"],
		Claims:                  claims,
		AbstractText:            abstractText,
		AbstractCharCount:       abstractCharCount,
		ParagraphNumbers:        paraNums,
		FigureCount:             figureCount,
		FigureRefs:              figureRefs,
		HasParagraphNumbering:   hasNumbering,
		InputFormat:             "docx",
		SectionSourceStrategies: strategies,
		SectionOrder:            sectionOrder,
	}
}
