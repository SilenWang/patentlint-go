package analysis

import (
	"strconv"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/parser"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// TW abstract and drawings/cross-reference checks, mirrors
// patentlint.analysis.tw_abstract and tw_cross_reference.

var twCommercialTerms = []string{
	"最優", "最佳", "世界領先", "國際領先", "國內首創", "填補空白",
}

var twTitleConjRe = rx.MustCompile(`以及|及|和|與`)

// CheckTWAbstractCharCount mirrors check_abstract_char_count.
func CheckTWAbstractCharCount(doc *parser.TwPatentDocument) []contract.CheckItem {
	count := doc.AbstractCharCount
	if count > 250 {
		return checked(NewCheck("amend",
			"Abstract has "+strconv.Itoa(count)+" characters (over 250 limit).",
			"check.tw.abstract.charCount.amend").
			Details(strconv.Itoa(count) + " characters").
			DetailsKey("details.tw.abstractCharCount").
			Params(Obj(S("count", strconv.Itoa(count)))).
			Reference("專利法施行細則 §21").
			Diag(dx(
				I("char_count", count),
				I("threshold", 250),
				I("overage", count-250),
				I("abstract_text_charlen", len([]rune(doc.AbstractText))),
				S("first_30_chars", firstRunes(doc.AbstractText, 30)),
				S("last_30_chars", lastRunes(doc.AbstractText, 30)),
			)))
	}
	return checked(NewCheck("pass",
		"Abstract has "+strconv.Itoa(count)+" characters (within 250 limit).",
		"check.tw.abstract.charCount.pass").
		Params(Obj(S("count", strconv.Itoa(count)))).
		Reference("專利法施行細則 §21"))
}

// CheckTWAbstractTitleMatch mirrors check_abstract_title_match.
func CheckTWAbstractTitleMatch(doc *parser.TwPatentDocument) []contract.CheckItem {
	title := pystr.Strip(doc.Title)
	abstract := pystr.Strip(doc.AbstractText)
	if abstract == "" || title == "" {
		return checked(NewCheck("pass", "Abstract or title empty - skipping title match check.",
			"check.tw.abstract.titleMatch.pass").Reference("專利審查基準"))
	}
	if strings.Contains(abstract, title) {
		return checked(NewCheck("pass", "Title appears in the abstract.",
			"check.tw.abstract.titleMatch.pass").Reference("專利審查基準"))
	}
	halves := []string{}
	for _, h := range twTitleConjRe.Split(title) {
		if h != "" {
			halves = append(halves, h)
		}
	}
	allLong := len(halves) >= 2
	allPresent := allLong
	for _, h := range halves {
		if len([]rune(h)) < 2 {
			allLong = false
		}
		if !strings.Contains(abstract, h) {
			allPresent = false
		}
	}
	if allLong && allPresent {
		return checked(NewCheck("pass", "All compound-title halves appear in the abstract.",
			"check.tw.abstract.titleMatch.passCompound").
			Params(Obj(S("halves", strings.Join(halves, "、")))).
			Reference("專利審查基準"))
	}
	halfLens := []contract.Value{}
	for i, h := range halves {
		if i >= 5 {
			break
		}
		halfLens = append(halfLens, int64(len([]rune(h))))
	}
	return checked(NewCheck("verify", "Title does not appear in the abstract.",
		"check.tw.abstract.titleMatch.verify").
		DetailsKey("details.tw.abstractTitleMatch").
		Params(Obj(S("detail", title))).
		Reference("專利審查基準").
		Diag(dx(
			I("title_charlen", len([]rune(title))),
			I("abstract_charlen", len([]rune(abstract))),
			I("compound_halves", len(halves)),
			S("title_first_30", firstRunes(title, 30)),
			S("abstract_first_30", firstRunes(abstract, 30)),
			V("halves_charlens", halfLens),
		)))
}

// CheckTWCommercialLanguage mirrors check_commercial_language.
func CheckTWCommercialLanguage(doc *parser.TwPatentDocument) []contract.CheckItem {
	abstract := doc.AbstractText
	found := []string{}
	for _, term := range twCommercialTerms {
		if strings.Contains(abstract, term) {
			found = append(found, term)
		}
	}
	if len(found) > 0 {
		termsStr := strings.Join(found, ", ")
		items := []contract.Value{}
		for _, t := range found {
			items = append(items, Obj(S("kind", "phrase"), S("token", t)))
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
		return checked(NewCheck("amend", "Commercial language found in abstract: "+termsStr+".",
			"check.tw.abstract.commercialLanguage.amend").
			Details(termsStr).
			DetailsKey("details.tw.commercialLanguage").
			Params(Obj(
				S("terms", termsStr),
				V("flagged_phrases", Obj(V("items", items))),
			)).
			Reference("專利法施行細則 §21").
			Diag(dx(
				I("hit_count", len(found)),
				I("total_terms_scanned", len(twCommercialTerms)),
				I("abstract_charlen", len([]rune(abstract))),
				V("findings", findings),
			)))
	}
	return checked(NewCheck("pass", "No commercial language found in abstract.",
		"check.tw.abstract.commercialLanguage.pass").Reference("專利法施行細則 §21"))
}

// CheckTWRepresentativeDrawing mirrors check_representative_drawing.
func CheckTWRepresentativeDrawing(doc *parser.TwPatentDocument) []contract.CheckItem {
	hasDrawings := len(doc.FigureRefs) > 0
	if !hasDrawings {
		return checked(NewCheck("pass", "No drawings - representative drawing not required.",
			"check.tw.abstract.representativeDrawing.pass").Reference("專利法施行細則 §21"))
	}
	if doc.RepresentativeDrawing == nil || *doc.RepresentativeDrawing == "" {
		return checked(NewCheck("verify", "No representative drawing designation found.",
			"check.tw.abstract.representativeDrawing.verify").
			DetailsKey("details.tw.representativeDrawing").
			Reference("專利法施行細則 §21").
			Diag(dx(
				S("reason_code", "missing_designation"),
				B("has_drawings", true),
				I("figure_ref_count", len(doc.FigureRefs)),
				I("abstract_charlen", len([]rune(doc.AbstractText))),
			)))
	}
	return checked(NewCheck("pass", "Representative drawing designated.",
		"check.tw.abstract.representativeDrawing.pass").Reference("專利法施行細則 §21"))
}

func twNormalizeSymbolNumeral(numeral string) string {
	return strings.ToLower(twSubsuffixDashRe.ReplaceAll(pystr.Strip(numeral), "$1$2"))
}

// CheckTWSymbolVsRepDrawing mirrors check_symbol_vs_rep_drawing.
func CheckTWSymbolVsRepDrawing(doc *parser.TwPatentDocument) []contract.CheckItem {
	if len(doc.RepresentativeDrawingSymbols) == 0 {
		return []contract.CheckItem{}
	}
	symbolMap := map[string]string{}
	for _, entry := range doc.SymbolTable {
		symbolMap[twNormalizeSymbolNumeral(entry.Numeral)] = entry.Name
	}
	type mismatch struct {
		kind      string
		numeral   string
		repName   string
		tableName string
		hasTable  bool
	}
	mismatches := []mismatch{}
	for _, sym := range doc.RepresentativeDrawingSymbols {
		key := twNormalizeSymbolNumeral(sym.Numeral)
		tableName, ok := symbolMap[key]
		if !ok {
			mismatches = append(mismatches, mismatch{"not_in_table", sym.Numeral, sym.Name, "", false})
		} else if tableName != sym.Name {
			mismatches = append(mismatches, mismatch{"name_mismatch", sym.Numeral, sym.Name, tableName, true})
		}
	}
	if len(mismatches) > 0 {
		notInTable, nameMismatch := 0, 0
		for _, m := range mismatches {
			if m.kind == "not_in_table" {
				notInTable++
			} else {
				nameMismatch++
			}
		}
		mismatchVals := []contract.Value{}
		for i, m := range mismatches {
			if i >= 10 {
				break
			}
			var tableName contract.Value
			if m.hasTable {
				tableName = m.tableName
			}
			mismatchVals = append(mismatchVals, Obj(
				S("kind", m.kind),
				S("numeral", m.numeral),
				S("rep_name", m.repName),
				V("table_name", tableName),
			))
		}
		findings := []contract.Value{}
		for i, m := range mismatches {
			if i >= 5 {
				break
			}
			var tableNameLen contract.Value
			if m.hasTable {
				tableNameLen = int64(len([]rune(m.tableName)))
			}
			findings = append(findings, Obj(
				S("kind", m.kind),
				V("numeral", nilIfEmptyString(m.numeral)),
				I("numeral_charlen", len([]rune(m.numeral))),
				I("rep_name_charlen", len([]rune(m.repName))),
				V("table_name_charlen", tableNameLen),
			))
		}
		tableSample := []contract.Value{}
		for i, e := range doc.SymbolTable {
			if i >= 10 {
				break
			}
			tableSample = append(tableSample, e.Numeral)
		}
		repSample := []contract.Value{}
		for i, s := range doc.RepresentativeDrawingSymbols {
			if i >= 10 {
				break
			}
			repSample = append(repSample, s.Numeral)
		}
		return checked(NewCheck("verify", "Representative drawing symbols inconsistent with symbol table.",
			"check.tw.crossRef.symbolVsRepDrawing.verify").
			DetailsKey("details.tw.symbolVsRepDrawing.description").
			Params(Obj(V("symbol_mismatch_triples", Obj(V("mismatches", mismatchVals))))).
			Reference("專利審查基準").
			Diag(dx(
				I("not_in_table_count", notInTable),
				I("name_mismatch_count", nameMismatch),
				I("total_rep_symbols", len(doc.RepresentativeDrawingSymbols)),
				I("total_table_entries", len(doc.SymbolTable)),
				V("parsed_table_numerals_sample", tableSample),
				V("parsed_rep_numerals_sample", repSample),
				V("findings", findings),
			)))
	}
	return checked(NewCheck("pass", "Representative drawing symbols consistent with symbol table.",
		"check.tw.crossRef.symbolVsRepDrawing.pass").
		DetailsKey("details.tw.symbolVsRepDrawing.description").Reference("專利審查基準"))
}

// CheckTWBracketFormat mirrors check_bracket_format.
func CheckTWBracketFormat(doc *parser.TwPatentDocument) []contract.CheckItem {
	flagged := doc.BracketlessSectionHeaders
	if len(flagged) == 0 {
		return checked(NewCheck("pass", "All section headers use the required 【】 bracket format.",
			"check.tw.crossRef.bracketFormat.pass").Reference("專利法施行細則 §17"))
	}
	headersStr := strings.Join(flagged[:minInt(10, len(flagged))], ", ")
	items := make([]contract.Value, 0, len(flagged))
	for _, h := range flagged {
		items = append(items, Obj(S("kind", "header"), S("token", h)))
	}
	findings := []contract.Value{}
	for i, h := range flagged {
		if i >= 5 {
			break
		}
		var first, last contract.Value
		if h != "" {
			r := []rune(h)
			first = int64(r[0])
			last = int64(r[len(r)-1])
		}
		findings = append(findings, Obj(
			I("header_charlen", len([]rune(h))),
			V("first_char_codepoint", first),
			V("last_char_codepoint", last),
		))
	}
	sampleHeaders := []contract.Value{}
	for i, h := range flagged {
		if i >= 5 {
			break
		}
		sampleHeaders = append(sampleHeaders, firstRunes(h, 32))
	}
	return checked(NewCheck("amend",
		"Section headers not in the required 【】 bracket format: "+headersStr+".",
		"check.tw.crossRef.bracketFormat.amend").
		Params(Obj(
			S("headers", headersStr),
			V("flagged_phrases", Obj(V("items", items))),
		)).
		Reference("專利法施行細則 §17").
		Diag(dx(
			I("flagged_count", len(flagged)),
			V("findings", findings),
			V("sample_headers", sampleHeaders),
		)))
}

// CheckTWFigureCount mirrors check_figure_count.
func CheckTWFigureCount(doc *parser.TwPatentDocument) []contract.CheckItem {
	count := len(doc.FigureRefs)
	return checked(NewCheck("pass", strconv.Itoa(count)+" figure(s) found.",
		"check.tw.drawings.figureCount.pass").
		Params(Obj(S("count", strconv.Itoa(count)))).
		Reference("專利審查基準"))
}

// CheckTWFiguresSequential mirrors check_figures_sequential.
func CheckTWFiguresSequential(doc *parser.TwPatentDocument) []contract.CheckItem {
	numbers := map[int]bool{}
	for _, fid := range doc.FigureRefs {
		if n, ok := twFigureParentNum(fid); ok {
			numbers[n] = true
		}
	}
	if len(numbers) == 0 {
		return checked(NewCheck("pass", "No figures found.",
			"check.tw.drawings.figuresSequential.passNone").Reference("專利審查基準"))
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
		sample := missing
		if len(sample) > 10 {
			sample = sample[:10]
		}
		return checked(NewCheck("amend",
			"Figure numbers are not sequential; missing: "+pyStr(missing)+".",
			"check.tw.drawings.figuresSequential.amend").
			Params(Obj(
				V("figure_list", Ints(missing)),
				S("found_max", strconv.Itoa(maxN)),
			)).
			Reference("專利審查基準").
			Diag(dx(
				I("missing_count", len(missing)),
				I("found_max", maxN),
				I("total_figures_found", len(numbers)),
				V("missing_sample", Ints(sample)),
				I("first_missing", missing[0]),
			)))
	}
	return checked(NewCheck("pass", "Figures 1-"+strconv.Itoa(maxN)+" are numbered sequentially.",
		"check.tw.drawings.figuresSequential.pass").
		Params(Obj(S("found_max", strconv.Itoa(maxN)))).
		Reference("專利審查基準"))
}
