package analysis

import (
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/parser"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// Specification checks, mirrors patentlint.analysis.specification.

var (
	titleTrademark = rx.MustCompile(`[®™©]`)
	titleModelNum  = rx.MustCompile(`\b[A-Z]{2,}[- ]?\d{2,}[A-Z0-9\-]*\b`)
	scopeLimitWord = rx.MustCompile(`\bthe\s+(?:present\s+)?invention\b|\bthis\s+invention\b`, rx.IgnoreCase)
	seqMention     = rx.MustCompile(`(?i)SEQ\.?\s*(ID|NO)\.?\s*(NO\.)?`)
	seqStatement   = rx.MustCompile(`(?i)STATEMENT REGARDING SEQUENCE LISTING`)
)

// CheckRequiredSections checks required and optional sections per MPEP
// § 608.01(a). Brief Description of Drawings is conditionally required by
// 37 CFR 1.74, detected through figure references anywhere in the body.
func CheckRequiredSections(fullText string) []contract.CheckItem {
	results := []contract.CheckItem{}

	titleText := pystr.Strip(fullText)
	if m := parser.FirstSectionHeader(fullText); m >= 0 {
		titleText = pystr.Strip(rx.Slice(fullText, 0, m))
	}
	hasTitle := titleText != "" && len([]rune(titleText)) < 500

	sections := map[string]bool{
		"Title of the Invention":                  hasTitle,
		"Cross-Reference to Related Applications": parser.ExtractCrossReferenceSection(fullText) != "",
		"Background of the Invention":             parser.ExtractBackgroundSection(fullText) != "",
		"Brief Summary of the Invention":          parser.ExtractSummarySection(fullText) != "",
		"Brief Description of the Drawings":       parser.ExtractDescriptionOfDrawingsSection(fullText) != "",
		"Detailed Description of the Invention":   parser.ExtractDetailedDescriptionSection(fullText) != "",
		"Claims":                                  parser.ExtractClaimsSection(fullText) != "",
		"Abstract of the Disclosure":              parser.ExtractAbstractSection(fullText) != "",
	}

	drawingsExist := len(ExtractFigureIDs(fullText)) > 0

	required := []string{
		"Title of the Invention",
		"Background of the Invention",
		"Brief Summary of the Invention",
		"Detailed Description of the Invention",
		"Claims",
		"Abstract of the Disclosure",
	}
	if drawingsExist {
		required = append(required[:3], append([]string{"Brief Description of the Drawings"}, required[3:]...)...)
	}
	optional := []string{"Cross-Reference to Related Applications"}

	missingRequired := []string{}
	for _, name := range required {
		if !sections[name] {
			missingRequired = append(missingRequired, name)
		}
	}

	if len(missingRequired) > 0 {
		items := make([]*contract.OrderedMap, 0, len(missingRequired))
		for _, s := range missingRequired {
			items = append(items, Obj(S("kind", "section"), S("token", s)))
		}
		results = append(results, NewCheck("amend",
			"Missing required sections: "+strings.Join(missingRequired, ", "),
			"checks.required_sections_missing").
			Details(strings.Join(missingRequired, ", ")).
			DetailsKey("details.missingSections").
			Params(Obj(
				S("list", strings.Join(missingRequired, ", ")),
				V("flagged_phrases", Obj(V("items", Objs(items)))),
			)).
			Diag(dx(
				I("missing_count", len(missingRequired)),
				I("total_required", len(required)),
				V("missing_sections", Strs(truncateStrings(missingRequired, 10))),
				B("drawings_exist", drawingsExist),
				V("first_missing", nullableString(missingRequired, 0)),
			)).Item())
	} else {
		results = append(results, NewCheck("pass",
			"All required sections per MPEP § 608.01(a) are present.",
			"checks.required_sections_pass").Item())
	}

	for _, name := range optional {
		if !sections[name] {
			results = append(results, NewCheck("verify",
				"Optional section not found: "+name+". Include if applicable.",
				"checks.optional_section_missing").
				Details(name).
				DetailsKey("details.optionalSectionGuidance").
				Params(Obj(S("name", name))).
				Diag(dx(
					S("section_name", name),
					I("total_optional", len(optional)),
					I("section_name_charlen", len([]rune(name))),
				)).Item())
		}
	}
	return results
}

func nullableString(xs []string, i int) contract.Value {
	if i < len(xs) {
		return xs[i]
	}
	return nil
}

// CheckScopeLimitWording detects "the (present) invention" / "this invention"
// in the US spec body (MPEP § 2111 + Phillips v. AWH).
func CheckScopeLimitWording(specBodyText string) []contract.CheckItem {
	const reference = "MPEP § 2111; Phillips v. AWH Corp"
	const referenceFull = "MPEP § 2111; Phillips v. AWH Corp 415 F.3d 1303"

	if specBodyText == "" {
		return []contract.CheckItem{NewCheck("pass",
			"No scope-limiting phrases detected in specification.",
			"check.spec.scopeLimitWording.pass").Reference(reference).Item()}
	}
	matches := scopeLimitWord.FindAll(specBodyText)
	if len(matches) == 0 {
		return []contract.CheckItem{NewCheck("pass",
			"No scope-limiting phrases detected in specification.",
			"check.spec.scopeLimitWording.pass").Reference(reference).Item()}
	}

	runes := []rune(specBodyText)
	total := len(runes)
	samples := make([]contract.Value, 0, 5)
	for i, m := range matches {
		if i >= 5 {
			break
		}
		start := maxInt(0, m.Start()-24)
		end := minInt(total, m.End()+24)
		snippet := pystr.Strip(strings.ReplaceAll(string(runes[start:end]), "\n", " "))
		samples = append(samples, Obj(S("phrase", m.Text()), S("context", snippet)))
	}
	count := len(matches)
	samplePhrases := make([]contract.Value, 0, len(samples))
	for _, s := range samples {
		if om, ok := s.(*contract.OrderedMap); ok {
			for i, k := range om.Keys {
				if k == "phrase" {
					samplePhrases = append(samplePhrases, om.Vals[i])
				}
			}
		}
	}
	extra := count - 5
	if extra < 0 {
		extra = 0
	}
	return []contract.CheckItem{NewCheck("verify",
		"Found "+itoa(count)+" use(s) of 'the (present) invention' / 'this invention' in the specification.",
		"check.spec.scopeLimitWording.verify").
		DetailsKey("details.scopeLimitWording").
		Params(Obj(
			I("count", count),
			V("samples", samples),
			I("extra", extra),
		)).
		Reference(referenceFull).
		Diag(dx(
			I("match_count", count),
			V("sample_phrases", samplePhrases),
		)).Item()}
}

// CheckTitle checks title length and prohibited content (MPEP § 606 /
// § 608.01).
func CheckTitle(title string) []contract.CheckItem {
	clean := pystr.Strip(title)
	if clean == "" {
		return []contract.CheckItem{NewCheck("amend",
			"Title is missing from specification.",
			"check.spec.title.amendMissing").
			DetailsKey("details.titleMissing").
			Reference("MPEP § 606").
			Diag(dx(
				S("reason_code", "missing"),
				I("title_charlen", 0),
				I("title_raw_charlen", len([]rune(title))),
				B("title_is_whitespace", title != "" && pystr.Strip(title) == ""),
			)).Item()}
	}

	results := []contract.CheckItem{}
	charlen := len([]rune(clean))
	if charlen > 500 {
		results = append(results, NewCheck("amend",
			"Title has "+itoa(charlen)+" characters (MPEP § 606 hard cap is 500).",
			"check.spec.title.amendLength").
			DetailsKey("details.titleLength").
			Params(Obj(I("count", charlen))).
			Reference("MPEP § 606").
			Diag(dx(
				S("reason_code", "length"),
				I("char_count", charlen),
				I("threshold", 500),
				I("overage", charlen-500),
				S("first_30_chars", runePrefix(clean, 30)),
				S("last_30_chars", runeSuffix(clean, 30)),
			)).Item())
	}

	items := []KV{}
	if tm := titleTrademark.Search(clean); tm != nil {
		items = append(items, KV{"kind", "trademark"}, KV{"token", tm.Text()})
	}
	if mn := titleModelNum.Search(clean); mn != nil {
		items = append(items, KV{"kind", "model"}, KV{"token", mn.Text()})
	}
	if len(items) > 0 {
		flagged := make([]contract.Value, 0, len(items))
		kinds := make([]contract.Value, 0, len(items))
		tokens := make([]string, 0, len(items))
		for _, it := range items {
			flagged = append(flagged, Obj(it))
		}
		for _, it := range items {
			if it.K == "kind" {
				kinds = append(kinds, it.V)
			}
			if it.K == "token" {
				tokens = append(tokens, it.V.(string))
			}
		}
		tokenSample := make([]contract.Value, 0, len(tokens))
		for i, t := range tokens {
			if i >= 5 {
				break
			}
			tokenSample = append(tokenSample, runePrefix(t, 32))
		}
		results = append(results, NewCheck("amend",
			"Title contains prohibited content (trademark or model number).",
			"check.spec.title.amendContent").
			DetailsKey("details.titleContent").
			Params(Obj(V("title_prohibited_items", Obj(V("items", flagged))))).
			Reference("MPEP § 608.01").
			Diag(dx(
				S("reason_code", "prohibited_content"),
				I("flagged_count", len(items)),
				I("title_charlen", charlen),
				V("flagged_kinds", kinds),
				V("tokens_sample", tokenSample),
			)).Item())
	}

	wordCount := len(pystr.Fields(clean))
	if wordCount > 15 && charlen <= 500 && len(items) == 0 {
		results = append(results, NewCheck("verify",
			"Title has "+itoa(wordCount)+" words - MPEP § 606 recommends a short, specific title.",
			"check.spec.title.verify").
			DetailsKey("details.titleWordCount").
			Params(Obj(I("count", wordCount))).
			Reference("MPEP § 606").
			Diag(dx(
				S("reason_code", "wordy"),
				I("word_count", wordCount),
				I("threshold", 15),
				I("title_charlen", charlen),
				S("first_30_chars", runePrefix(clean, 30)),
			)).Item())
	}

	if len(results) == 0 {
		results = append(results, NewCheck("pass",
			"Title meets MPEP § 606 requirements.",
			"check.spec.title.pass").Reference("MPEP § 606").Item())
	}
	return results
}

// HasSequenceListingMismatch reports a SEQ ID NO mention with no sequence
// listing statement.
func HasSequenceListingMismatch(fullText string) bool {
	return seqMention.Match(fullText) && !seqStatement.Match(fullText)
}

func runePrefix(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func runeSuffix(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[len(r)-n:])
}
