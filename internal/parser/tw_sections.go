package parser

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/docx"
	"github.com/SilenWang/patentlint-go/internal/patent"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// TW document structure, loader and section/claim/symbol parsers. Mirrors
// patentlint.parser.sections_tw / claims_tw / symbol_table_tw / docx_loader.

type TwPatentType string

const (
	TwInvention    TwPatentType = "INVENTION"
	TwUtilityModel TwPatentType = "UTILITY_MODEL"
)

// SymbolEntry mirrors patentlint.models.SymbolEntry.
type SymbolEntry struct {
	Numeral string
	Name    string
}

// TwPatentDocument mirrors patentlint.models.TwPatentDocument.
type TwPatentDocument struct {
	PatentType                            TwPatentType
	Title                                 string
	TechnicalField                        []string
	PriorArt                              []string
	Disclosure                            []string
	DrawingsDescription                   []string
	Embodiment                            []string
	SymbolTable                           []SymbolEntry
	Claims                                []patent.Claim
	AbstractText                          string
	AbstractCharCount                     int
	RepresentativeDrawing                 *string
	RepresentativeDrawingSymbols          []SymbolEntry
	FigureRefs                            []string
	ParagraphNumbers                      []string
	HasParagraphNumbering                 bool
	BodyParagraphWordNumbers              []string
	BodyParagraphWordNumberSet            []bool
	SectionOrder                          []string
	BracketlessSectionHeaders             []string
	AbstractHeaderSeen                    bool
	ClaimsHeaderSeen                      bool
	ClaimsSectionParagraphCount           int
	ClaimsFirstParagraphStartsWithBracket bool
	UnknownBracketHeadersInClaims         int
	InputFormat                           string
}

var (
	twHeaderSeparators = rx.MustCompile(`[\s\u3000\u00a0\u2000-\u200b\ufeff]+`)
	twBracketHeader    = rx.MustCompile(`^【([^\d].+?)】(.*)$`)
	twClaimLabel       = rx.MustCompile(`^(?:請求項|請求|權利要求|權利範圍|第)\s*(\d+)\s*項?$`)
	twParaNumPattern   = rx.MustCompile(`^【(\d{4})】`)
	twClaimNum         = rx.MustCompile(`^[\s\u3000]*(\d+)\s*[.．](?!\d)\s*`, rx.Multiline)
	twIndepPreamble    = rx.MustCompile(`^(?:一種|一個)\s*`)
	twOrNums           = rx.MustCompile(`(\d+)`)
	twDepPattern       = rx.MustCompile(
		`(?:如|依據|根據|依)?\s*` +
			`(?:請求項|申請專利範圍)\s*` +
			`第?\s*(\d+)\s*項?` +
			`(?:\s*(?:~|至|到)\s*(?:(?:請求項|申請專利範圍)\s*)?第?\s*(\d+)\s*項?)?` +
			`((?:\s*(?:或|、)\s*(?:(?:請求項|申請專利範圍)\s*)?第?\s*\d+\s*項?)*)` +
			`(?:\s*中\s*任一?項)?` +
			`\s*(?:所(?:述|記載|揭示|描述))?[之的]?`,
	)
	twPrecedingClaimsDep = rx.MustCompile(
		`(?:如|依據|根據|依)?\s*` +
			`(?:` +
			`(?:前述|以上|前面|前列|前)\s*請求項\s*(?:中\s*)?任\s*[一]?\s*項?` +
			`|` +
			`任\s*[一]?\s*(?:前述|以上|前面|前列)\s*請求項` +
			`)` +
			`\s*(?:所(?:述|記載|揭示|描述))?[之的]?`,
	)
	twSymbolPattern   = rx.MustCompile(`^([A-Za-z0-9~～\-]+(?:\s*[、,，]\s*[A-Za-z0-9~～\-]+)*)\s*(?:[‧·.…：:\t]\s*[‧·.…]*\s*|\s{2,})(.+)$`)
	twNumeralSepRe    = rx.MustCompile(`[、,，]`)
	twRangeRe         = rx.MustCompile(`^(\d+)\s*[~～\-]\s*(\d+)$`)
	twLetterRangeOpen = rx.MustCompile(`^([A-Z][A-Za-z]*?)(\d+)\s*[~～\-]\s*\1[nN]$`)
	twLetterRangeEnum = rx.MustCompile(`^([A-Z][A-Za-z]*?)(\d+)\s*[~～\-]\s*\1(\d+)$`)
	twFigureRefRe     = rx.MustCompile(`(?<![地縮意程構略草藍版拼製])圖\s*(\d+(?:\([a-zA-Z]\)|[a-zA-Z])?)`)
)

var twSectionMap = map[string]string{
	"發明名稱": "title", "新型名稱": "title", "中文發明名稱": "title", "中文新型名稱": "title",
	"技術領域": "technical_field", "先前技術": "prior_art", "背景技術": "prior_art",
	"先前技術文獻": "prior_art", "專利文獻": "prior_art", "非專利文獻": "prior_art",
	"發明內容": "disclosure", "新型內容": "disclosure",
	"圖式簡單說明": "drawings_description", "實施方式": "embodiment", "符號說明": "symbol_table",
	"申請專利範圍": "claims", "發明申請專利範圍": "claims", "新型申請專利範圍": "claims",
	"摘要": "abstract", "發明摘要": "abstract", "新型摘要": "abstract",
	"代表圖": "representative_drawing", "指定代表圖": "representative_drawing",
	"代表圖之符號簡單說明": "representative_drawing_symbols",
}

var twBodySectionKeys = map[string]bool{
	"technical_field": true, "prior_art": true, "disclosure": true,
	"drawings_description": true, "embodiment": true, "symbol_table": true,
}

var twSkipHeaders = map[string]bool{
	"發明說明書": true, "新型說明書": true, "英文發明名稱": true, "英文新型名稱": true,
}

var twUtilityModelKeywords = map[string]bool{
	"新型摘要": true, "新型說明書": true, "新型內容": true,
	"新型申請專利範圍": true, "新型名稱": true, "中文新型名稱": true,
}

var twSubSectionNames = map[string]bool{
	"先前技術文獻": true, "專利文獻": true, "非專利文獻": true,
}

var twCanonicalSectionNames = map[string]bool{}

func init() {
	for k := range twSectionMap {
		if !twSubSectionNames[k] {
			twCanonicalSectionNames[k] = true
		}
	}
	for k := range twSkipHeaders {
		if !twSubSectionNames[k] {
			twCanonicalSectionNames[k] = true
		}
	}
}

var twVariantBracketPairs = [][2]string{
	{"[", "]"}, {"〔", "〕"}, {"(", ")"}, {"（", "）"},
}

func twFindBracketlessSectionHeaders(paragraphs []string) []string {
	seen := map[string]bool{}
	findings := []string{}
	for _, para := range paragraphs {
		stripped := pystr.Strip(para)
		if stripped == "" {
			continue
		}
		if twBracketHeader.Match(stripped) {
			continue
		}
		candidate := ""
		switch {
		case twCanonicalSectionNames[stripped]:
			candidate = stripped
		case strings.HasPrefix(stripped, "【") && !strings.Contains(stripped, "】"):
			inner := pystr.Strip(stripped[3:])
			if twCanonicalSectionNames[inner] {
				candidate = stripped
			}
		case strings.HasSuffix(stripped, "】") && !strings.Contains(stripped, "【"):
			inner := pystr.Strip(stripped[:len(stripped)-3])
			if twCanonicalSectionNames[inner] {
				candidate = stripped
			}
		default:
			for _, pair := range twVariantBracketPairs {
				if strings.HasPrefix(stripped, pair[0]) && strings.HasSuffix(stripped, pair[1]) {
					inner := pystr.Strip(stripped[len(pair[0]) : len(stripped)-len(pair[1])])
					if twCanonicalSectionNames[inner] {
						candidate = stripped
					}
					break
				}
			}
		}
		if candidate != "" && !seen[candidate] {
			seen[candidate] = true
			findings = append(findings, candidate)
			if len(findings) >= 50 {
				break
			}
		}
	}
	return findings
}

// ClassifyDocumentTW mirrors classify_document_tw.
func ClassifyDocumentTW(paragraphs []string) (bool, DetectionReason) {
	fullText := strings.Join(paragraphs, "\n")
	if JpKanaRatio(fullText) >= JPKanaRejectionRatio {
		return false, ReasonCrossScriptJapanese
	}
	if HangulRatio(fullText) >= HangulRejectionRatio {
		return false, ReasonCrossScriptKorean
	}
	bracketCount, qingCount, paraNumCount := 0, 0, 0
	for _, para := range paragraphs {
		stripped := pystr.Strip(para)
		if twBracketHeader.Match(stripped) {
			bracketCount++
		}
		if strings.Contains(stripped, "請求項") {
			qingCount++
		}
		if twParaNumPattern.Match(stripped) {
			paraNumCount++
		}
	}
	if bracketCount >= 1 || qingCount >= 1 || paraNumCount >= 3 {
		return true, ReasonPatentDetected
	}
	return false, ReasonContentMissing
}

// ParseTWClaims mirrors parse_tw_claims.
func ParseTWClaims(paragraphs []string) []patent.Claim {
	text := strings.Join(paragraphs, "\n")
	if pystr.Strip(text) == "" {
		return []patent.Claim{}
	}
	matches := twClaimNum.FindAll(text)
	if len(matches) == 0 {
		return []patent.Claim{}
	}
	claims := make([]patent.Claim, 0, len(matches))
	for i, match := range matches {
		num, _ := strconv.Atoi(match.Group(1))
		start := match.Start()
		end := len([]rune(text))
		if i+1 < len(matches) {
			end = matches[i+1].Start()
		}
		claimText := pystr.Strip(rx.Slice(text, start, end))
		body := pystr.LStrip(twClaimNum.ReplaceAll(claimText, ""))
		hasIndepPreamble := twIndepPreamble.Match(body)

		refs := []int{}
		for _, depMatch := range twDepPattern.FindAll(claimText) {
			depStart, _ := strconv.Atoi(depMatch.Group(1))
			depEndStr := depMatch.Group(2)
			orTail := depMatch.Group(3)
			if depEndStr != "" {
				depEnd, _ := strconv.Atoi(depEndStr)
				for n := depStart; n <= depEnd; n++ {
					refs = append(refs, n)
				}
			} else {
				refs = append(refs, depStart)
			}
			if orTail != "" {
				for _, m := range twOrNums.FindAll(orTail) {
					n, _ := strconv.Atoi(m.Group(1))
					refs = append(refs, n)
				}
			}
		}
		if len(refs) == 0 && twPrecedingClaimsDep.Match(claimText) {
			for n := 1; n < num; n++ {
				refs = append(refs, n)
			}
		}
		refs = dedupeSorted(refs)

		var deps, quoted []int
		independent := false
		if hasIndepPreamble {
			deps = []int{}
			quoted = refs
			independent = true
		} else {
			deps = refs
			quoted = []int{}
			independent = len(deps) == 0
		}
		claims = append(claims, patent.Claim{
			ID:                num,
			Text:              claimText,
			Independent:       independent,
			Dependencies:      deps,
			QuotedReferences:  quoted,
			MultipleDependent: len(deps) > 1,
			MethodClaim:       false,
		})
	}
	return claims
}

func twExpandNumeralToken(token string) []string {
	if m := twRangeRe.FullMatch(token); m != nil {
		start, _ := strconv.Atoi(m.Group(1))
		end, _ := strconv.Atoi(m.Group(2))
		if end < start || end-start > 30 {
			return []string{token}
		}
		out := []string{}
		for n := start; n <= end; n++ {
			out = append(out, strconv.Itoa(n))
		}
		return out
	}
	if m := twLetterRangeEnum.FullMatch(token); m != nil {
		prefix := m.Group(1)
		start, _ := strconv.Atoi(m.Group(2))
		end, _ := strconv.Atoi(m.Group(3))
		if end < start || end-start > 30 {
			return []string{token}
		}
		out := []string{}
		for n := start; n <= end; n++ {
			out = append(out, prefix+strconv.Itoa(n))
		}
		return out
	}
	if m := twLetterRangeOpen.FullMatch(token); m != nil {
		prefix := m.Group(1)
		start, _ := strconv.Atoi(m.Group(2))
		if start > 20 {
			return []string{token}
		}
		out := []string{}
		for n := start; n <= 20; n++ {
			out = append(out, prefix+strconv.Itoa(n))
		}
		return out
	}
	return []string{token}
}

// ParseTWSymbolTable mirrors parse_tw_symbol_table.
func ParseTWSymbolTable(lines []string) []SymbolEntry {
	entries := []SymbolEntry{}
	for _, line := range lines {
		stripped := pystr.Strip(line)
		if stripped == "" {
			continue
		}
		m := twSymbolPattern.MatchAt(stripped, 0)
		if m == nil {
			continue
		}
		numeralPart := pystr.Strip(m.Group(1))
		name := pystr.Strip(m.Group(2))
		if name == "" {
			continue
		}
		for _, numeral := range twNumeralSepRe.Split(numeralPart) {
			numeral = pystr.Strip(numeral)
			if numeral == "" {
				continue
			}
			for _, expanded := range twExpandNumeralToken(numeral) {
				entries = append(entries, SymbolEntry{Numeral: expanded, Name: name})
			}
		}
	}
	return entries
}

// ExtractTWFigureRefs mirrors TW_PARSER.extract over the combined drawings +
// embodiment text, returning ordered unique IDs.
func ExtractTWFigureRefs(text string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, m := range twFigureRefRe.FindAll(text) {
		raw := m.Group(1)
		id := twNormalizeNumeral(raw)
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func twNormalizeNumeral(raw string) string {
	// (\d+)(?:\(([a-zA-Z])\)|([a-zA-Z]))?
	i := 0
	for i < len(raw) && raw[i] >= '0' && raw[i] <= '9' {
		i++
	}
	num := raw[:i]
	suffix := ""
	if i < len(raw) {
		if raw[i] == '(' && i+2 < len(raw) && raw[i+2] == ')' {
			suffix = raw[i+1 : i+2]
		} else {
			suffix = raw[i : i+1]
		}
	}
	return num + strings.ToUpper(suffix)
}

// countCJKChars mirrors parser.language.count_cjk_chars.
func CountCJKChars(text string) int {
	n := 0
	for _, r := range text {
		if IsCJKChar(r) {
			n++
		}
	}
	return n
}

// ExtractTWSections mirrors extract_tw_sections.
func ExtractTWSections(paragraphs []string, wordNumbers []string, hasWordNumbers []bool) *TwPatentDocument {
	content := map[string][]string{
		"title": {}, "technical_field": {}, "prior_art": {}, "disclosure": {},
		"drawings_description": {}, "embodiment": {}, "symbol_table": {},
		"claims": {}, "abstract": {}, "representative_drawing": {},
		"representative_drawing_symbols": {},
	}
	bodyWordNums := map[string][]string{
		"technical_field": {}, "prior_art": {}, "disclosure": {},
		"drawings_description": {}, "embodiment": {},
	}
	bodyWordNumSet := map[string][]bool{
		"technical_field": {}, "prior_art": {}, "disclosure": {},
		"drawings_description": {}, "embodiment": {},
	}
	wordNumAt := func(idx int) (string, bool) {
		if idx < 0 || idx >= len(wordNumbers) {
			return "", false
		}
		if idx < len(hasWordNumbers) && !hasWordNumbers[idx] {
			return "", false
		}
		return wordNumbers[idx], true
	}

	isUtilityModel := false
	currentSection := ""
	sectionOrder := []string{}
	inSpecBody := false
	waitingForAbstractText := false
	specTitle := ""
	abstractTitle := ""
	abstractHeaderSeen := false
	claimsHeaderSeen := false
	inClaimsScope := false
	unknownBracketHeadersInClaims := 0

	for idx, para := range paragraphs {
		stripped := pystr.Strip(para)
		if stripped == "" {
			continue
		}
		if m := twBracketHeader.MatchAt(stripped, 0); m != nil {
			headerText := twHeaderSeparators.ReplaceAll(m.Group(1), "")
			inlineText := pystr.Strip(m.Group(2))
			if headerText == "中文" {
				waitingForAbstractText = true
				currentSection = "abstract"
				continue
			}
			waitingForAbstractText = false
			if twSkipHeaders[headerText] {
				if headerText == "發明說明書" || headerText == "新型說明書" {
					inSpecBody = true
				}
				if twUtilityModelKeywords[headerText] {
					isUtilityModel = true
				}
				currentSection = ""
				continue
			}
			if twUtilityModelKeywords[headerText] {
				isUtilityModel = true
			}
			if mapped, ok := twSectionMap[headerText]; ok {
				currentSection = mapped
				if twBodySectionKeys[mapped] && !containsStringSlice(sectionOrder, mapped) {
					sectionOrder = append(sectionOrder, mapped)
				}
				if mapped == "abstract" {
					abstractHeaderSeen = true
				}
				if mapped == "claims" {
					claimsHeaderSeen = true
					inClaimsScope = true
				} else {
					inClaimsScope = false
				}
				if inlineText != "" {
					switch mapped {
					case "title":
						if inSpecBody {
							specTitle = inlineText
						} else {
							abstractTitle = inlineText
						}
					case "representative_drawing":
						content[mapped] = append(content[mapped], inlineText)
					case "title_of_section":
					default:
						if mapped != "title" {
							content[mapped] = append(content[mapped], inlineText)
							if _, ok := bodyWordNums[mapped]; ok {
								bodyWordNums[mapped] = append(bodyWordNums[mapped], "")
								bodyWordNumSet[mapped] = append(bodyWordNumSet[mapped], false)
							}
						}
					}
				}
				continue
			}
			if inClaimsScope {
				if cm := twClaimLabel.MatchAt(headerText, 0); cm != nil {
					claimNum := cm.Group(1)
					synthetic := claimNum + "."
					if inlineText != "" {
						synthetic = claimNum + ". " + inlineText
					}
					content["claims"] = append(content["claims"], synthetic)
					currentSection = "claims"
					continue
				}
				unknownBracketHeadersInClaims++
			}
			currentSection = ""
			continue
		}
		if waitingForAbstractText {
			content["abstract"] = append(content["abstract"], stripped)
			waitingForAbstractText = false
			currentSection = "abstract"
			continue
		}
		if currentSection != "" {
			content[currentSection] = append(content[currentSection], stripped)
			if _, ok := bodyWordNums[currentSection]; ok {
				wn, has := wordNumAt(idx)
				bodyWordNums[currentSection] = append(bodyWordNums[currentSection], wn)
				bodyWordNumSet[currentSection] = append(bodyWordNumSet[currentSection], has)
			}
		}
	}

	patentType := TwInvention
	if isUtilityModel {
		patentType = TwUtilityModel
	}

	title := ""
	switch {
	case specTitle != "":
		title = specTitle
	case abstractTitle != "":
		title = abstractTitle
	case len(content["title"]) > 0:
		title = pystr.Strip(strings.Join(content["title"], " "))
	}

	bodySections := append(append(append(append(
		content["technical_field"], content["prior_art"]...), content["disclosure"]...),
		content["drawings_description"]...), content["embodiment"]...)
	paragraphNumbers := []string{}
	for _, para := range bodySections {
		if pm := twParaNumPattern.MatchAt(para, 0); pm != nil {
			paragraphNumbers = append(paragraphNumbers, pm.Group(1))
		}
	}
	bodyParagraphWordNumbers := append(append(append(append(
		bodyWordNums["technical_field"], bodyWordNums["prior_art"]...), bodyWordNums["disclosure"]...),
		bodyWordNums["drawings_description"]...), bodyWordNums["embodiment"]...)
	bodyParagraphWordNumberSet := append(append(append(append(
		bodyWordNumSet["technical_field"], bodyWordNumSet["prior_art"]...), bodyWordNumSet["disclosure"]...),
		bodyWordNumSet["drawings_description"]...), bodyWordNumSet["embodiment"]...)
	hasParagraphNumbering := len(paragraphNumbers) > 0
	for _, has := range bodyParagraphWordNumberSet {
		if has {
			hasParagraphNumbering = true
			break
		}
	}

	symbolTable := ParseTWSymbolTable(content["symbol_table"])
	repDrawingText := pystr.Strip(strings.Join(content["representative_drawing"], " "))
	var repDrawing *string
	if repDrawingText != "" {
		repDrawing = &repDrawingText
	}
	repSymbols := ParseTWSymbolTable(content["representative_drawing_symbols"])
	claims := ParseTWClaims(content["claims"])

	claimsSectionParagraphCount := len(content["claims"])
	claimsFirstStartsWithBracket := false
	if claimsSectionParagraphCount > 0 {
		claimsFirstStartsWithBracket = strings.HasPrefix(pystr.LStrip(content["claims"][0]), "【")
	}

	abstractText := pystr.Strip(strings.Join(content["abstract"], "\n"))
	abstractCharCount := CountCJKChars(abstractText)

	drawingsText := strings.Join(content["drawings_description"], "\n")
	embodimentText := strings.Join(content["embodiment"], "\n")
	figureRefs := ExtractTWFigureRefs(drawingsText + "\n" + embodimentText)

	bracketless := twFindBracketlessSectionHeaders(paragraphs)

	return &TwPatentDocument{
		PatentType:                            patentType,
		Title:                                 title,
		TechnicalField:                        content["technical_field"],
		PriorArt:                              content["prior_art"],
		Disclosure:                            content["disclosure"],
		DrawingsDescription:                   content["drawings_description"],
		Embodiment:                            content["embodiment"],
		SymbolTable:                           symbolTable,
		Claims:                                claims,
		AbstractText:                          abstractText,
		AbstractCharCount:                     abstractCharCount,
		RepresentativeDrawing:                 repDrawing,
		RepresentativeDrawingSymbols:          repSymbols,
		FigureRefs:                            figureRefs,
		ParagraphNumbers:                      paragraphNumbers,
		HasParagraphNumbering:                 hasParagraphNumbering,
		BodyParagraphWordNumbers:              bodyParagraphWordNumbers,
		BodyParagraphWordNumberSet:            bodyParagraphWordNumberSet,
		SectionOrder:                          sectionOrder,
		BracketlessSectionHeaders:             bracketless,
		AbstractHeaderSeen:                    abstractHeaderSeen,
		ClaimsHeaderSeen:                      claimsHeaderSeen,
		ClaimsSectionParagraphCount:           claimsSectionParagraphCount,
		ClaimsFirstParagraphStartsWithBracket: claimsFirstStartsWithBracket,
		UnknownBracketHeadersInClaims:         unknownBracketHeadersInClaims,
		InputFormat:                           "docx",
	}
}

// LoadedTWDocument mirrors patentlint.parser.docx_loader.LoadedTwDocument.
type LoadedTWDocument struct {
	Paragraphs              []string
	ParagraphWordNumbers    []string
	ParagraphHasWordNumbers []bool
	HasTrackedChanges       bool
}

// LoadTW mirrors load_docx_tw.
func LoadTW(data []byte, limits docx.Limits) (*LoadedTWDocument, error) {
	doc, err := docx.Parse(data, limits)
	if err != nil {
		return nil, err
	}

	claimsHeaders := map[string]bool{
		"申請專利範圍": true, "發明申請專利範圍": true, "新型申請專利範圍": true,
	}
	twBracketRe := rx.MustCompile(`^【(.+?)】`)

	paragraphs := []string{}
	wordNumbers := []string{}
	hasWordNumbers := []bool{}
	bodyNumID := ""
	numCounters := map[string]int{}
	inClaims := false
	claimCounter := 0

	for _, para := range doc.Paragraphs {
		text := pystr.Strip(NormalizeUnicode(para.Text))
		if text == "" {
			continue
		}
		paraNumID := para.NumID

		if hm := twBracketRe.MatchAt(text, 0); hm != nil {
			header := pystr.Strip(hm.Group(1))
			if claimsHeaders[header] {
				inClaims = true
				claimCounter = 0
				paragraphs = append(paragraphs, text)
				wordNumbers = append(wordNumbers, "")
				hasWordNumbers = append(hasWordNumbers, false)
				continue
			} else if inClaims {
				inClaims = false
			}
		}

		wordNum := ""
		hasWordNum := false
		if paraNumID != "" && !inClaims {
			if bodyNumID == "" {
				bodyNumID = paraNumID
			}
			if paraNumID == bodyNumID {
				numCounters[paraNumID]++
				wordNum = fmt.Sprintf("%04d", numCounters[paraNumID])
				hasWordNum = true
			}
		}

		if inClaims {
			if paraNumID != "" {
				claimCounter++
				paragraphs = append(paragraphs, strconv.Itoa(claimCounter)+". "+text)
			} else {
				paragraphs = append(paragraphs, text)
			}
			wordNumbers = append(wordNumbers, "")
			hasWordNumbers = append(hasWordNumbers, false)
		} else {
			paragraphs = append(paragraphs, text)
			wordNumbers = append(wordNumbers, wordNum)
			hasWordNumbers = append(hasWordNumbers, hasWordNum)
		}
	}

	return &LoadedTWDocument{
		Paragraphs:              paragraphs,
		ParagraphWordNumbers:    wordNumbers,
		ParagraphHasWordNumbers: hasWordNumbers,
		HasTrackedChanges:       doc.HasTrackedChanges,
	}, nil
}

func containsStringSlice(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}
