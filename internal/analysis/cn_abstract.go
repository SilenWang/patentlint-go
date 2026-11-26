package analysis

import (
	"strconv"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/parser"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// CN abstract and drawings checks, mirrors patentlint.analysis.cn_abstract.

var (
	cnFigNumRe       = rx.MustCompile(`(?:图|附图)\s*(\d+)`)
	cnTitleConjRe    = rx.MustCompile(`以及|及|和|与`)
	cnPriorArtMarker = rx.MustCompile(`现有技术|已知技术|背景技术`)
	cnPriorArtLabel  = rx.MustCompile(`(?:图|附图)\s*\d+[^。；\n]{0,30}(?:现有技术|已知技术|背景技术)|(?:现有技术|已知技术|背景技术)[^。；\n]{0,30}(?:图|附图)\s*\d+`)
	cnCJKCharRe      = rx.MustCompile(`[\u4e00-\u9fff]`)
)

const compoundHalfMinChars = 2

var cnCommercialTerms = []string{
	"最优", "最佳", "世界领先", "国际领先", "国内领先",
	"国内首创", "填补空白", "首次发现", "首次提出", "独家",
}

func lastRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[len(r)-n:])
}

func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// CheckCNAbstractCharCount mirrors check_abstract_char_count.
func CheckCNAbstractCharCount(doc *parser.CnPatentDocument) []contract.CheckItem {
	count := doc.AbstractCharCount
	if count > 300 {
		return checked(NewCheck("amend",
			"Abstract has "+strconv.Itoa(count)+" characters (max 300).",
			"check.cn.abstract.charCount.amend").
			Details(strconv.Itoa(count) + " characters").
			DetailsKey("details.cn.abstractCharCount").
			Params(Obj(S("count", strconv.Itoa(count)))).
			Reference("专利法实施细则 §26").
			Diag(dx(
				I("char_count", count),
				I("threshold", 300),
				I("overage", count-300),
				I("abstract_text_charlen", len([]rune(doc.AbstractText))),
				S("first_30_chars", firstRunes(doc.AbstractText, 30)),
				S("last_30_chars", lastRunes(doc.AbstractText, 30)),
			)))
	}
	return checked(NewCheck("pass",
		"Abstract has "+strconv.Itoa(count)+" characters (within 300 limit).",
		"check.cn.abstract.charCount.pass").
		Params(Obj(S("count", strconv.Itoa(count)))).
		Reference("专利法实施细则 §26"))
}

// CheckCNAbstractTitleMatch mirrors check_abstract_title_match.
func CheckCNAbstractTitleMatch(doc *parser.CnPatentDocument) []contract.CheckItem {
	title := pystr.Strip(doc.Title)
	abstract := pystr.Strip(doc.AbstractText)

	if abstract == "" {
		return checked(NewCheck("verify",
			"Abstract is empty - cannot verify title match.",
			"check.cn.abstract.titleMatch.verify").
			DetailsKey("details.cn.abstractTitleMatch").
			Reference("审查指南").
			Diag(dx(
				S("reason_code", "empty_abstract"),
				I("title_charlen", len([]rune(title))),
				I("abstract_raw_charlen", len([]rune(doc.AbstractText))),
				B("abstract_is_whitespace", doc.AbstractText != "" && pystr.Strip(doc.AbstractText) == ""),
			)))
	}

	if title == "" {
		return checked(NewCheck("verify",
			"Title does not appear in the abstract.",
			"check.cn.abstract.titleMatch.verify").
			DetailsKey("details.cn.abstractTitleMatch").
			Reference("审查指南").
			Diag(dx(
				S("reason_code", "empty_title"),
				I("abstract_charlen", len([]rune(abstract))),
				I("title_raw_charlen", len([]rune(doc.Title))),
				B("title_is_whitespace", doc.Title != "" && pystr.Strip(doc.Title) == ""),
			)))
	}

	if strings.Contains(abstract, title) {
		return checked(NewCheck("pass", "Title appears in the abstract.",
			"check.cn.abstract.titleMatch.pass").Reference("审查指南"))
	}

	halves := []string{}
	for _, h := range cnTitleConjRe.Split(title) {
		if h != "" {
			halves = append(halves, h)
		}
	}
	allLongEnough := len(halves) >= 2
	for _, h := range halves {
		if len([]rune(h)) < compoundHalfMinChars {
			allLongEnough = false
		}
	}
	allPresent := allLongEnough
	for _, h := range halves {
		if !strings.Contains(abstract, h) {
			allPresent = false
		}
	}
	if allLongEnough && allPresent {
		return checked(NewCheck("pass", "All compound-title halves appear in the abstract.",
			"check.cn.abstract.titleMatch.passCompound").
			Params(Obj(S("halves", strings.Join(halves, "、")))).
			Reference("审查指南"))
	}

	halfLens := []contract.Value{}
	for i, h := range halves {
		if i >= 5 {
			break
		}
		halfLens = append(halfLens, int64(len([]rune(h))))
	}
	return checked(NewCheck("verify", "Title does not appear in the abstract.",
		"check.cn.abstract.titleMatch.verify").
		DetailsKey("details.cn.abstractTitleMatch").
		Reference("审查指南").
		Diag(dx(
			I("title_charlen", len([]rune(title))),
			I("abstract_charlen", len([]rune(abstract))),
			I("compound_halves", len(halves)),
			S("title_first_30", firstRunes(title, 30)),
			S("abstract_first_30", firstRunes(abstract, 30)),
			V("halves_charlens", halfLens),
		)))
}

// CheckCNCommercialLanguage mirrors check_commercial_language.
func CheckCNCommercialLanguage(doc *parser.CnPatentDocument) []contract.CheckItem {
	abstract := doc.AbstractText
	found := []string{}
	for _, term := range cnCommercialTerms {
		if strings.Contains(abstract, term) {
			found = append(found, term)
		}
	}

	if len(found) > 0 {
		termsStr := strings.Join(found, ", ")
		itemMaps := make([]contract.Value, 0, len(found))
		for _, t := range found {
			itemMaps = append(itemMaps, Obj(S("kind", "phrase"), S("token", t)))
		}
		findings := []contract.Value{}
		for i, term := range found {
			if i >= 5 {
				break
			}
			findings = append(findings, Obj(
				S("token", term),
				I("match_position", runeIndex(abstract, term)),
			))
		}
		return checked(NewCheck("amend",
			"Commercial language found in abstract: "+termsStr+".",
			"check.cn.abstract.commercialLanguage.amend").
			Details(termsStr).
			DetailsKey("details.cn.commercialLanguage").
			Params(Obj(
				S("terms", termsStr),
				V("flagged_phrases", Obj(V("items", itemMaps))),
			)).
			Reference("专利法实施细则 §26").
			Diag(dx(
				I("hit_count", len(found)),
				I("total_terms_scanned", len(cnCommercialTerms)),
				I("abstract_charlen", len([]rune(abstract))),
				V("findings", findings),
			)))
	}
	return checked(NewCheck("pass", "No commercial language found in abstract.",
		"check.cn.abstract.commercialLanguage.pass").Reference("专利法实施细则 §26"))
}

func runeIndex(haystack, needle string) int {
	idx := strings.Index(haystack, needle)
	if idx < 0 {
		return -1
	}
	return len([]rune(haystack[:idx]))
}

// containsPriorArtReferencesCN mirrors drawings.contains_prior_art_references_cn.
func containsPriorArtReferencesCN(text string) bool {
	if !cnPriorArtMarker.Match(text) {
		return false
	}
	for _, para := range strings.Split(text, "\n") {
		if cnPriorArtLabel.Match(para) {
			return true
		}
	}
	return false
}

// CheckCNDrawingsPriorArt mirrors check_drawings_prior_art.
func CheckCNDrawingsPriorArt(doc *parser.CnPatentDocument) []contract.CheckItem {
	text := strings.Join(doc.DrawingsDescription, "\n")
	if text != "" && containsPriorArtReferencesCN(text) {
		return checked(NewCheck("verify",
			"Prior-art references found in 附图说明 - verify figure labeling.",
			"check.cn.drawings.priorArt.verify").
			Reference("审查指南 第一部分第一章 §4.2").
			Diag(dx(
				S("reason_code", "prior_art_marker_found"),
				I("drawings_paragraph_count", len(doc.DrawingsDescription)),
				I("drawings_charlen", len([]rune(text))),
				S("first_30_chars", firstRunes(text, 30)),
			)))
	}
	return checked(NewCheck("pass", "No prior-art references found in 附图说明.",
		"check.cn.drawings.priorArt.pass").Reference("审查指南 第一部分第一章 §4.2"))
}

// CheckCNFigureCount mirrors check_figure_count.
func CheckCNFigureCount(doc *parser.CnPatentDocument) []contract.CheckItem {
	count := doc.FigureCount
	return checked(NewCheck("pass", strconv.Itoa(count)+" figure(s) found.",
		"check.cn.drawings.figureCount.pass").
		Params(Obj(S("count", strconv.Itoa(count)))).
		Reference("审查指南"))
}

// CheckCNFiguresSequential mirrors check_figures_sequential.
func CheckCNFiguresSequential(doc *parser.CnPatentDocument) []contract.CheckItem {
	numbers := map[int]bool{}
	for _, fid := range doc.FigureRefs {
		if m := cnFigNumRe.Search(fid); m != nil {
			n := 0
			for _, r := range m.Group(1) {
				n = n*10 + int(r-'0')
			}
			numbers[n] = true
		}
	}

	if len(numbers) == 0 {
		return checked(NewCheck("pass", "No figures found.",
			"check.cn.drawings.figuresSequential.passNone").Reference("审查指南"))
	}

	maxN := 0
	for n := range numbers {
		if n > maxN {
			maxN = n
		}
	}
	missing := []int{}
	for i := 1; i <= maxN; i++ {
		if !numbers[i] {
			missing = append(missing, i)
		}
	}

	if len(missing) > 0 {
		missingVals := make([]contract.Value, len(missing))
		for i, n := range missing {
			missingVals[i] = int64(n)
		}
		sample := missing
		if len(sample) > 10 {
			sample = sample[:10]
		}
		return checked(NewCheck("amend",
			"Figure numbers are not sequential; missing: "+pyStr(missing)+".",
			"check.cn.drawings.figuresSequential.amend").
			Params(Obj(
				V("figure_list", missingVals),
				S("found_max", strconv.Itoa(maxN)),
			)).
			Reference("审查指南").
			Diag(dx(
				I("missing_count", len(missing)),
				I("found_max", maxN),
				I("total_figures_found", len(numbers)),
				V("missing_sample", Ints(sample)),
				I("first_missing", missing[0]),
			)))
	}
	return checked(NewCheck("pass", "Figures 1-"+strconv.Itoa(maxN)+" are numbered sequentially.",
		"check.cn.drawings.figuresSequential.pass").
		Params(Obj(S("found_max", strconv.Itoa(maxN)))).
		Reference("审查指南"))
}
