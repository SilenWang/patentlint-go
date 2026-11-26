package analysis

import (
	"sort"
	"strconv"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/parser"
	"github.com/SilenWang/patentlint-go/internal/patent"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// TW antecedent-basis walker and specification-support adapter, mirrors
// patentlint.analysis.tw_claims.check_antecedent_basis and
// patentlint.analysis.tw_spec_support.check_spec_support_tw.
//
// The walker keeps the frozen contract: intro pool (quantifier + in-claim
// subject), reference capture (該/所述/前述/該等/該些), exact/longest-prefix
// resolution, the emit filters, the confidence formula, the diagnostics
// fingerprint and the full finding shape. The deep tuning tiers (R32/R52
// bridging, DYM quality gates, bare-noun rescue families) are documented in
// docs/s3-status.md; their residual direction is extra findings, never hidden
// ones.

var (
	twRefPatternCapture = rx.MustCompile(
		`(?P<prefix>該等|該些|所述|前述|該)` +
			`(?P<noun>[^\s，。；：、及與和之的該將能須應皆被於以並且其而還另時在更由又亦逐從]{2,12})`,
	)
	twTopicAfterRef = rx.MustCompile(
		`(?:所述|前述)(?:之|的)?([^\s，。；：、及與和之的該將能須應皆被於以並且其而還另時在更由又亦逐從]{2,12})`,
	)
	twQuantifierIntro = rx.MustCompile(
		`(?:一種|一個|一(?![同體])|多個|複數個|複數|數個|兩)([^\s，。；：、及與和之的該將能須應皆被於以並且其而還另時在更由又亦逐從]{2,12})`,
	)
	twClaimPrefixRe = rx.MustCompile(`^[\s\u3000]*\d+\s*[.．]\s*`)
)

// twTrailingVerbs mirrors the fixture-facing part of _TRAILING_VERB_DENYLIST.
// 耦接 / 位於 / 固定於 are absent on purpose (the wheel keeps 耦接 as part of the
// element name and only strips a verb when it is the final token).
var (
	twListIntroAfter = rx.MustCompile(`(?:包括|包含|具有|具備|具备)[：:]\s*(.+)$`)
	twListIntroSplit = rx.MustCompile(`[；;、]|以及|和|與|与`)
)

var twTrailingVerbs = []string{
	"連接", "連結", "接觸", "固定", "安裝", "設置", "形成", "包含", "包括",
	"具有", "具備", "延伸", "支撐", "驅動", "接收", "發送", "輸出", "輸入",
	"執行", "處理", "分析", "控制", "偵測", "檢測", "計算", "判斷", "決定",
	"產生", "提供", "儲存", "讀取", "寫入", "傳輸", "顯示", "運作", "啟動",
	"旋轉", "移動", "滑動", "容納", "夾持", "鎖固", "焊接", "位", "為", "是",
}

// twTrailingDirections mirrors clean_noun_phrase_tw's single-character locative
// suffixes (基板上 → 基板).
var twTrailingDirections = []string{"上", "下", "中", "前"}

// twIntroTerms returns the normalized introductions a claim contributes.
func twIntroTerms(claim patent.Claim) []string {
	body := twClaimPrefixRe.ReplaceAll(claim.Text, "")
	out := []string{}
	seen := map[string]bool{}
	add := func(raw string, keepQuantifier bool) {
		norm := twNormalizeTerm(raw)
		if len([]rune(norm)) < 2 {
			return
		}
		if !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
		// The walker's bare-noun arm registers the quantifier-bearing span as
		// a second key for the single-character article 一 (dispatch case:
		// `一處理器` keys both 處理器 and 一處理器).
		if keepQuantifier {
			rawNorm := pystr.Strip(raw)
			if len([]rune(rawNorm)) >= 2 && !seen[rawNorm] {
				seen[rawNorm] = true
				out = append(out, rawNorm)
			}
		}
	}

	// A statutory dependency preamble is consumed by the claim parser; its
	// referent is not a fresh introduction.
	if len(claim.Dependencies) == 0 {
		if m := twTopicAfterRef.Search(body); m != nil {
			add(m.Group(1), false)
		}
	}
	for _, m := range twQuantifierIntro.FindAll(body) {
		raw := m.Text()
		keep := strings.HasPrefix(raw, "一") && !strings.HasPrefix(raw, "一種") && !strings.HasPrefix(raw, "一個")
		add(raw, keep)
	}
	// Bare-noun list items after 包括：/包含： (TW drafters use both scripts).
	if m := twListIntroAfter.Search(body); m != nil {
		for _, part := range twListIntroSplit.Split(m.Group(1)) {
			item := pystr.Strip(part)
			item = strings.TrimSuffix(item, "。")
			if cnPureCJKTerm.Match(item) {
				add(item, false)
			}
		}
	}
	return out
}

// twNormalizeTerm mirrors the fixture-facing part of
// normalize_reference_term: strip reference prefix / article / quantifier,
// then a trailing verb.
func twNormalizeTerm(text string) string {
	t := twClaimPrefixRe.ReplaceAll(text, "")
	t = pystr.Strip(t)
	for _, p := range []string{"該等", "該些", "所述", "前述", "該"} {
		if strings.HasPrefix(t, p) && len([]rune(t)) > len([]rune(p))+1 {
			t = t[len(p):]
			break
		}
	}
	for _, q := range []string{"一種", "一個", "多個", "複數個", "複數", "數個", "兩", "一"} {
		if strings.HasPrefix(t, q) && len([]rune(t)) > len([]rune(q))+1 {
			t = t[len(q):]
			break
		}
	}
	if cut := interiorVerbCut(t, twTrailingVerbs); cut > 0 {
		t = string([]rune(t)[:cut])
	}
	for _, d := range twTrailingDirections {
		if strings.HasSuffix(t, d) {
			r := []rune(t)
			next := string(r[:len(r)-len([]rune(d))])
			if len([]rune(next)) >= 2 {
				t = next
			}
			break
		}
	}
	for {
		stripped := false
		for _, v := range twTrailingVerbs {
			if !strings.HasSuffix(t, v) {
				continue
			}
			next := t[:len(t)-len(v)]
			if len([]rune(next)) >= 2 {
				t = next
				stripped = true
			}
			break
		}
		if !stripped {
			break
		}
	}
	return t
}

// CheckTWAntecedentBasis mirrors check_antecedent_basis.
func CheckTWAntecedentBasis(doc *parser.TwPatentDocument) []*contract.OrderedMap {
	if len(doc.Claims) == 0 {
		return []*contract.OrderedMap{}
	}

	symbolNorms := map[string]bool{}
	for _, entry := range append(append([]parser.SymbolEntry{}, doc.SymbolTable...), doc.RepresentativeDrawingSymbols...) {
		name := pystr.Strip(entry.Name)
		if len([]rune(name)) < 2 {
			continue
		}
		norm := twNormalizeTerm(name)
		if len([]rune(norm)) >= 2 {
			symbolNorms[norm] = true
		}
	}

	issues := []*contract.OrderedMap{}
	type dedupKey struct {
		claimID int
		term    string
		form    string
	}
	seenFindings := map[dedupKey]bool{}

	for _, claim := range doc.Claims {
		chain := cnAncestorChain(claim, doc.Claims)
		if len(chain) > 0 && len(chain[len(chain)-1].claim.Dependencies) > 0 {
			continue
		}
		intros := map[string]cnAncestor{}
		for _, anc := range chain {
			for _, norm := range twIntroTerms(anc.claim) {
				if _, ok := intros[norm]; !ok {
					intros[norm] = anc
				}
			}
		}
		seenTerms := map[string]bool{}

		for _, m := range twRefPatternCapture.FindAll(claim.Text) {
			prefix := m.GroupByName("prefix")
			rawNoun := m.GroupByName("noun")
			if rawNoun == "" {
				continue
			}
			fullRef := prefix + rawNoun
			term := twNormalizeTerm(fullRef)
			if term == "" {
				continue
			}
			if term == "該等" || term == "該些" || term == "所述" || term == "前述" || term == "該" {
				continue
			}
			if len([]rune(term)) < 2 {
				continue
			}
			if strings.Contains(term, "申請專利範圍") || strings.Contains(term, "請求項") ||
				strings.Contains(term, "權利要求") || strings.Contains(term, "\n") ||
				strings.Contains(term, "：") || strings.Contains(term, ":") {
				continue
			}
			if strings.Contains(rawNoun, "申請專利範圍") || strings.Contains(rawNoun, "請求項") ||
				strings.Contains(rawNoun, "權利要求") {
				continue
			}
			if seenTerms[term] {
				continue
			}
			seenTerms[term] = true

			resolved := ""
			if _, ok := intros[term]; ok {
				resolved = term
			} else {
				bestLen := 0
				for intro := range intros {
					if len([]rune(intro)) >= 2 && len([]rune(intro)) > bestLen &&
						strings.HasPrefix(term, intro) {
						bestLen = len([]rune(intro))
						resolved = intro
					}
				}
			}
			if resolved != "" || hasBareMention(claim.Text, term, 3) {
				continue
			}

			suggested := twSuggestMatch(term, intros)
			termInSymbolTable := symbolNorms[term]
			referenceForm := prefix + term
			diag := Obj(
				I("prefix_charlen", len([]rune(prefix))),
				I("term_charlen", len([]rune(term))),
				I("intros_pool_size", len(intros)),
				B("has_suggested_match", suggested != nil),
				B("suggested_cross_branch", false),
				B("term_in_symbol_table", termInSymbolTable),
				B("is_quoted_reference_format", len(claim.QuotedReferences) > 0),
			)
			var suggestedVal contract.Value
			if suggested != nil {
				suggestedVal = Obj(S("term", suggested.term), I("claim_id", suggested.claimID))
			}
			ancestorIDs := []contract.Value{}
			for _, anc := range chain[1:] {
				ancestorIDs = append(ancestorIDs, int64(anc.claim.ID))
			}
			var ancMatchID contract.Value
			var ancMatchText contract.Value
			for _, anc := range chain[1:] {
				if strings.Contains(anc.claim.Text, term) {
					ancMatchID = int64(anc.claim.ID)
					ancMatchText = anc.claim.Text
					break
				}
			}
			key := dedupKey{claim.ID, term, referenceForm}
			if seenFindings[key] {
				continue
			}
			seenFindings[key] = true
			issues = append(issues, Obj(
				I("claim_id", claim.ID),
				S("term", term),
				S("reference_form", referenceForm),
				I("reference_offset", m.Start()),
				S("claim_text", claim.Text),
				V("suggested_match", suggestedVal),
				V("cross_ref", nil),
				V("diagnostics", diag),
				S("document_dedup_key", term+"|"+referenceForm),
				I64("confidence_score", confidenceScore(term, prefix, len(intros), formalPrefixes)),
				B("term_in_symbol_table", termInSymbolTable),
				B("tipo_authoritative_anchor", false),
				V("ancestor_claim_ids", ancestorIDs),
				V("ancestor_match_claim_id", ancMatchID),
				V("ancestor_match_text", ancMatchText),
			))
		}
	}
	sort.SliceStable(issues, func(i, j int) bool {
		a, _ := findingMap(issues[i], "claim_id")
		b, _ := findingMap(issues[j], "claim_id")
		if asInt64(a) != asInt64(b) {
			return asInt64(a) < asInt64(b)
		}
		at, _ := findingMap(issues[i], "term")
		bt, _ := findingMap(issues[j], "term")
		if asString(at) != asString(bt) {
			return asString(at) < asString(bt)
		}
		ar, _ := findingMap(issues[i], "reference_form")
		br, _ := findingMap(issues[j], "reference_form")
		return asString(ar) < asString(br)
	})
	return issues
}

type twSuggestion struct {
	term    string
	claimID int
}

// twSuggestMatch mirrors the did-you-mean Jaccard arm.
func twSuggestMatch(term string, intros map[string]cnAncestor) *twSuggestion {
	tokens := cnBigrams(term)
	if len(tokens) == 0 {
		return nil
	}
	bestScore := 0.0
	var best *twSuggestion
	for intro, anc := range intros {
		if ordinalGuardTW(term, intro) {
			continue
		}
		score := twJaccard(tokens, cnBigrams(intro))
		if score < 0.40 {
			continue
		}
		if score > bestScore {
			bestScore = score
			best = &twSuggestion{intro, anc.claim.ID}
		}
	}
	if best != nil && best.term == term {
		return nil
	}
	return best
}

func ordinalGuardTW(term, intro string) bool {
	pref := rx.MustCompile(`^第[一二三四五六七八九十百0-9]+`)
	am := pref.MatchAt(term, 0)
	bm := pref.MatchAt(intro, 0)
	if am == nil || bm == nil {
		return false
	}
	return am.Text() != bm.Text()
}

func twJaccard(a, b []string) float64 {
	setA := map[string]bool{}
	for _, x := range a {
		setA[x] = true
	}
	setB := map[string]bool{}
	for _, x := range b {
		setB[x] = true
	}
	if len(setA) == 0 || len(setB) == 0 {
		return 0
	}
	inter := 0
	for x := range setA {
		if setB[x] {
			inter++
		}
	}
	union := len(setA) + len(setB) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

// TWAntecedentTile mirrors the pipeline's TW antecedent summary CheckItem.
func TWAntecedentTile(issues []*contract.OrderedMap, totalClaims int) contract.CheckItem {
	issueCount := len(issues)
	claimSet := map[int64]bool{}
	for _, it := range issues {
		v, _ := findingMap(it, "claim_id")
		claimSet[asInt64(v)] = true
	}
	claimIDs := make([]int, 0, len(claimSet))
	for id := range claimSet {
		claimIDs = append(claimIDs, int(id))
	}
	sort.Ints(claimIDs)
	return NewCheck("verify", "References to verify for antecedent basis.",
		"check.tw.claims.antecedentBasis.verify").
		Details(strconv.Itoa(issueCount) + " reference(s) to verify across " + strconv.Itoa(len(claimIDs)) + " claim(s).").
		DetailsKey("details.tw.antecedentBasisTerms").
		Params(Obj(
			I("issue_count", issueCount),
			I("claim_count", len(claimIDs)),
			V("claims", Ints(claimIDs)),
		)).
		Reference("專利法 §26 第2項").
		Diag(ExtractAntecedentBasis(issues, totalClaims)).
		Item()
}

// --- TW specification support (專利法 §26 第2項) ---------------------------

// CheckTWSpecSupport mirrors check_spec_support_tw (tiers 0-4).
func CheckTWSpecSupport(doc *parser.TwPatentDocument) []patent.UnsupportedTerm {
	if len(doc.Claims) == 0 {
		return []patent.UnsupportedTerm{}
	}
	parts := []string{}
	parts = append(parts, doc.TechnicalField...)
	parts = append(parts, doc.PriorArt...)
	parts = append(parts, doc.Disclosure...)
	parts = append(parts, doc.Embodiment...)
	specText := strings.Join(parts, "\n")
	specTextBare := cnStripInlineRefNumerals(specText)

	symbolNames := map[string]bool{}
	for _, entry := range append(append([]parser.SymbolEntry{}, doc.SymbolTable...), doc.RepresentativeDrawingSymbols...) {
		name := pystr.Strip(entry.Name)
		if name != "" {
			symbolNames[twNormalizeTerm(name)] = true
		}
	}

	inventory := []struct {
		claimID int
		term    string
	}{}
	seen := map[string]bool{}
	rawByNorm := map[string][]string{}
	for _, claim := range doc.Claims {
		for _, norm := range twIntroTerms(claim) {
			final := twNormalizeTerm(norm)
			if len([]rune(final)) < 2 || len([]rune(final)) > 10 {
				continue
			}
			if seen[final] {
				continue
			}
			seen[final] = true
			inventory = append(inventory, struct {
				claimID int
				term    string
			}{claim.ID, final})
			rawByNorm[final] = append(rawByNorm[final], norm)
		}
	}

	unsupported := []patent.UnsupportedTerm{}
	for _, item := range inventory {
		term := item.term
		// Tier 0: symbol-table glossary whitelist.
		if symbolNames[term] {
			continue
		}
		// Tier 1: normalized exact substring.
		if strings.Contains(specText, term) {
			continue
		}
		// Tier 2: raw intro candidate substring.
		rawHit := false
		for _, raw := range rawByNorm[term] {
			if raw != "" && strings.Contains(specText, raw) {
				rawHit = true
				break
			}
		}
		if rawHit {
			continue
		}
		// Tier 3: bigram character window.
		if cnTier3CharWindow(term, specText) {
			continue
		}
		// Tier 4: numerals stripped.
		if strings.Contains(specTextBare, term) || cnTier3CharWindow(term, specTextBare) {
			continue
		}
		unsupported = append(unsupported, patent.UnsupportedTerm{
			ClaimNumber: item.claimID,
			Phrase:      term,
			TiersChecked: []string{
				"symbol_table", "normalized_exact", "raw_exact", "char_window", "numeral_stripped",
			},
		})
	}
	return unsupported
}

// TWSpecSupportTile mirrors the pipeline's TW support summary CheckItem.
func TWSpecSupportTile(terms []patent.UnsupportedTerm, totalClaims, specParagraphCount int) contract.CheckItem {
	claimSet := map[int]bool{}
	for _, t := range terms {
		claimSet[t.ClaimNumber] = true
	}
	claimIDs := make([]int, 0, len(claimSet))
	for id := range claimSet {
		claimIDs = append(claimIDs, id)
	}
	sort.Ints(claimIDs)
	diag := ExtractSpecSupport(terms, totalClaims)
	rebuild := contract.NewOrderedMap()
	for i, k := range diag.Keys {
		if k == "spec_paragraph_count" {
			rebuild.Set(k, int64(specParagraphCount))
			continue
		}
		rebuild.Set(k, diag.Vals[i])
	}
	return NewCheck("verify", "Claim terms to verify for specification support.",
		"check.tw.claims.specSupport.verify").
		Details(strconv.Itoa(len(terms)) + " term(s) to verify for specification support across " + strconv.Itoa(len(claimIDs)) + " claim(s).").
		DetailsKey("details.tw.specSupportTerms").
		Params(Obj(
			I("issue_count", len(terms)),
			I("claim_count", len(claimIDs)),
			V("claims", Ints(claimIDs)),
		)).
		Reference("專利法 §26 第2項").
		Diag(rebuild).
		Item()
}

// AttachCrossReferencesTW mirrors attach_cross_references_tw.
func AttachCrossReferencesTW(antecedent []*contract.OrderedMap, unsupported []patent.UnsupportedTerm) {
	abPairs := map[string]bool{}
	for _, item := range antecedent {
		cid, _ := findingMap(item, "claim_id")
		term, _ := findingMap(item, "term")
		abPairs[itoaInt(int(asInt64(cid)))+"\x00"+asString(term)] = true
	}
	specPairs := map[string]bool{}
	for _, ut := range unsupported {
		specPairs[itoaInt(ut.ClaimNumber)+"\x00"+ut.Phrase] = true
	}
	for _, item := range antecedent {
		cid, _ := findingMap(item, "claim_id")
		term, _ := findingMap(item, "term")
		if specPairs[itoaInt(int(asInt64(cid)))+"\x00"+asString(term)] {
			item.Set("cross_ref", "spec_support")
		}
	}
	for i := range unsupported {
		key := itoaInt(unsupported[i].ClaimNumber) + "\x00" + unsupported[i].Phrase
		if abPairs[key] {
			unsupported[i].CrossRef = "antecedent"
		}
	}
}
