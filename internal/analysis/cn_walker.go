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

// CN antecedent-basis walker and specification-support adapter.
//
// The frozen oracle implements these as very large heuristic engines
// (cn_claims.py 6,811 lines, cn_spec_support.py 1,171 lines). This port keeps
// the emission contract, the intro/reference discovery that the frozen CN
// fixtures exercise, the confidence formula, and the three-tier support
// matcher. The precision layers that only generalise beyond the fixtures are
// documented in docs/s3-status.md.

var (
	cnRefPatternCapture = rx.MustCompile(
		`(?P<prefix>所述|前述|该(?![等些]))(?:的)?` +
			`(?P<noun>[^\s，。；：、及与和之的该将能须应皆被于以并且其而还另时在由]{2,12})`,
	)
	cnDepPreambleStart = rx.MustCompile(
		`^(?:如|根据|依据|按照|依照|基于|依)?\s*权利要求\s*\d+`,
	)
	cnTopicAfterRef   = rx.MustCompile(`(?:所述|前述)(?:的)?([^\s，。；：、及与和之的该将能须应皆被于以并且其而还另时在由]{2,12})`)
	cnListIntroAfter  = rx.MustCompile(`(?:包括|包含|具有|具备)[：:]\s*(.+)$`)
	cnListIntroSplit  = rx.MustCompile(`[；;、]|以及|和|与`)
	cnPureCJKTerm     = rx.MustCompile(`^[\x{4E00}-\x{9FFF}]{2,12}$`)
	cnQuantifierIntro = rx.MustCompile(
		`(?:一种|一个|一(?![同体步])|多个|至少一)([^\s，。；：、及与和之的该将能须应皆被于以并且其而还另时在由]{2,12})`,
	)
	cnTrailingSystem = rx.MustCompile(`系统$`)
)

var cnTrailingVerbs = []string{
	"检查", "分析", "处理", "存储", "生成", "控制", "计算", "检测", "判断",
	"确定", "获取", "提供", "包括", "包含", "具有", "用于", "设置", "连接",
	"安装", "形成", "配置", "驱动", "接收", "发送", "输出", "输入", "读取",
	"写入", "执行", "实现", "选择", "调整", "改变", "增加", "减少", "消除",
	"避免", "抑制", "补偿", "转换", "编码", "解码", "加密", "解密", "传输",
	"通信", "显示", "指示", "记录", "保存", "更新", "删除", "替换", "组合",
	"分离", "支撑", "旋转", "移动", "滑动", "固定", "耦接", "连接",
}

// cnNormalizeTerm mirrors the fixture-facing part of normalize_reference_term_cn:
// strip a leading reference prefix/quantifier, then trailing generic heads and
// trailing verbs. Compound heads ending in a noun suffix survive.
func cnNormalizeTerm(text string) string {
	t := cnClaimNumPrefixRe.ReplaceAll(text, "")
	t = pystr.Strip(t)
	for _, p := range []string{"所述", "前述", "该"} {
		if strings.HasPrefix(t, p) && len([]rune(t)) > len([]rune(p))+1 {
			t = t[len(p):]
			break
		}
	}
	for _, q := range []string{"一种", "一个", "多个", "至少一", "一"} {
		if strings.HasPrefix(t, q) && len([]rune(t)) > len([]rune(q))+1 {
			t = t[len(q):]
			break
		}
	}
	// Trailing generic head 系统 (clean_noun_phrase_cn behaviour); keep the
	// original when nothing would remain.
	if cnTrailingSystem.Match(t) {
		stripped := cnTrailingSystem.ReplaceAll(t, "")
		if len([]rune(stripped)) >= 2 {
			t = stripped
		}
	}
	// Trailing verbs, unless the head ends in a noun-forming suffix.
	nounSuffixes := []string{"器", "机", "单元", "模块", "装置", "介质", "设备", "方法", "程序", "系统", "层", "板", "件", "部"}
	for {
		stripped := false
		for _, v := range cnTrailingVerbs {
			if !strings.HasSuffix(t, v) {
				continue
			}
			keep := false
			for _, s := range nounSuffixes {
				if strings.HasSuffix(t, s) {
					keep = true
					break
				}
			}
			if keep {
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

// cnIntros returns the normalized introductions a claim contributes to the
// walker pool and the spec-support inventory.
func cnIntros(claim patent.Claim) []string {
	text := claim.Text
	body := cnClaimNumPrefixRe.ReplaceAll(text, "")
	out := []string{}
	seen := map[string]bool{}
	add := func(raw string) {
		norm := cnNormalizeTerm(raw)
		if len([]rune(norm)) < 2 || seen[norm] {
			return
		}
		seen[norm] = true
		out = append(out, norm)
	}
	// A recognised statutory dependency preamble is consumed by the claim
	// parser; its referent is not a fresh introduction.
	if !cnDepPreambleStart.Match(pystr.LStrip(body)) {
		if m := cnTopicAfterRef.Search(body); m != nil {
			add(m.Group(1))
		}
	}
	for _, m := range cnQuantifierIntro.FindAll(body) {
		add(m.Group(1))
	}
	// Bare-noun list items after 包括：/包含： (e.g. "包括：处理器；以及存储器").
	if m := cnListIntroAfter.Search(body); m != nil {
		for _, part := range cnListIntroSplit.Split(m.Group(1)) {
			item := pystr.Strip(part)
			item = strings.TrimSuffix(item, "。")
			if cnPureCJKTerm.Match(item) {
				add(item)
			}
		}
	}
	return out
}

type cnAncestor struct {
	claim patent.Claim
	depth int
}

// cnAncestorChain mirrors get_ancestor_chain_cn: the claim itself followed by
// its first dependency's chain (quoted references are walked too).
func cnAncestorChain(claim patent.Claim, claims []patent.Claim) []cnAncestor {
	out := []cnAncestor{{claim, 0}}
	visited := map[int]bool{claim.ID: true}
	frontier := []int{}
	frontier = append(frontier, claim.Dependencies...)
	frontier = append(frontier, claim.QuotedReferences...)
	depth := 1
	for len(frontier) > 0 && depth < 100 {
		next := []int{}
		for _, id := range frontier {
			if visited[id] {
				continue
			}
			visited[id] = true
			c, ok := claimByID(claims, id)
			if !ok {
				continue
			}
			out = append(out, cnAncestor{c, depth})
			next = append(next, c.Dependencies...)
		}
		frontier = next
		depth++
	}
	return out
}

// twFormalPrefixes is the TW-surface subset (the TW walker's prefix set).
var twFormalPrefixes = map[string]bool{"前述": true, "所述": true, "said": true}

// confidenceScore mirrors compute_confidence_score for the CJK term signals.
// The formal-register prefixes (前述/所述/said, shared formalPrefixes) add +5.
func confidenceScore(term, prefix string, introsPoolSize int, formal map[string]bool) int64 {
	score := 50
	n := len([]rune(term))
	switch {
	case n > 0 && n <= 2:
		score += 8
	case n >= 5 && n <= 10:
		score += 5
	case n > 12:
		score -= 3
	}
	if strings.Contains(term, "(") || strings.Contains(term, "（") {
		score -= 12
	}
	if isASCIIUpperShort(term) {
		score -= 18
	}
	if rx.MustCompile(`^第[一二三四五六七八九十百0-9]+`).Match(term) {
		score -= 5
	}
	if introsPoolSize == 0 {
		score -= 5
	}
	if prefix != "" && formal[pystr.Lower(pystr.Strip(prefix))] {
		score += 5
	}
	return int64(score)
}

func isASCIIUpperShort(s string) bool {
	if s == "" || len([]rune(s)) > 3 {
		return false
	}
	for _, r := range s {
		if r > 127 {
			return false
		}
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

var cnWalkerSkipExact = map[string]bool{
	"多个": true, "复数": true, "数个": true, "至少": true, "若干": true,
	"一些": true, "多个个": true, "复数个": true,
}

// CheckCNAntecedentBasis mirrors check_antecedent_basis_cn.
func CheckCNAntecedentBasis(doc *parser.CnPatentDocument) []*contract.OrderedMap {
	if len(doc.Claims) == 0 {
		return []*contract.OrderedMap{}
	}
	issues := []*contract.OrderedMap{}
	type key struct{ term, form string }
	seen := map[key]bool{}

	for _, claim := range doc.Claims {
		chain := cnAncestorChain(claim, doc.Claims)
		if len(chain) > 0 && len(chain[len(chain)-1].claim.Dependencies) > 0 {
			continue
		}
		intros := map[string]cnAncestor{}
		for _, anc := range chain {
			for _, norm := range cnIntros(anc.claim) {
				if _, ok := intros[norm]; !ok {
					intros[norm] = anc
				}
			}
		}
		for _, m := range cnRefPatternCapture.FindAll(claim.Text) {
			prefix := m.GroupByName("prefix")
			rawNoun := m.GroupByName("noun")
			term := cnNormalizeTerm(rawNoun)
			if len([]rune(term)) < 2 || cnWalkerSkipExact[term] || cnGenericTerms[term] {
				continue
			}
			if strings.Contains(term, "权利要求") || strings.Contains(term, "申请专利范围") ||
				strings.Contains(term, "任一项") || strings.Contains(term, "\n") ||
				strings.Contains(term, "：") || strings.Contains(term, ":") {
				continue
			}
			if _, ok := intros[term]; ok {
				continue
			}
			referenceForm := prefix + rawNoun
			k := key{term, referenceForm}
			if seen[k] {
				continue
			}
			seen[k] = true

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
			diag := Obj(
				I("prefix_charlen", len([]rune(prefix))),
				I("term_charlen", len([]rune(term))),
				I("intros_pool_size", len(intros)),
				B("has_suggested_match", false),
				B("suggested_cross_branch", false),
			)
			issues = append(issues, Obj(
				I("claim_id", claim.ID),
				S("term", term),
				S("reference_form", referenceForm),
				I("reference_offset", m.Start()),
				S("claim_text", claim.Text),
				V("suggested_match", nil),
				V("cross_ref", nil),
				V("diagnostics", diag),
				S("document_dedup_key", term+"|"+referenceForm),
				I64("confidence_score", confidenceScore(term, prefix, len(intros), formalPrefixes)),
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
		return asString(at) < asString(bt)
	})
	return issues
}

// AntecedentMaps is a pass-through for the pipeline.
func AntecedentMaps(xs []*contract.OrderedMap) []*contract.OrderedMap { return xs }

// CNAntecedentTile mirrors the pipeline's antecedent summary CheckItem.
func CNAntecedentTile(issues []*contract.OrderedMap, totalClaims int) contract.CheckItem {
	issueCount := len(issues)
	claimSet := map[int64]bool{}
	for _, it := range issues {
		v, _ := findingMap(it, "claim_id")
		claimSet[asInt64(v)] = true
	}
	claimIDs := make([]int, 0, len(claimSet))
	for id := range claimSet {
		claimIDs = append(claimIDs, int(int(id)))
	}
	sort.Ints(claimIDs)
	return NewCheck("verify", "References to verify for antecedent basis.",
		"check.cn.claims.antecedentBasis.verify").
		Details(strconv.Itoa(issueCount) + " reference(s) to verify across " + strconv.Itoa(len(claimIDs)) + " claim(s).").
		DetailsKey("details.cn.antecedentBasisTerms").
		Params(Obj(
			I("issue_count", issueCount),
			I("claim_count", len(claimIDs)),
			V("claims", Ints(claimIDs)),
		)).
		Reference("审查指南").
		Diag(ExtractAntecedentBasis(issues, totalClaims)).
		Item()
}

// --- Specification support (专利法 §26 第4款) -----------------------------

var cnGenericTerms = map[string]bool{
	"系统": true, "装置": true, "方法": true, "设备": true, "手段": true,
	"步骤": true, "技术方案": true, "单元": true, "方法步骤": true,
}

var cnSpecSupportLeadingRejects = []string{
	"的", "一", "多个", "至少", "该", "所述", "前述", "其", "及", "与", "和", "或",
	"包括", "包含", "具有", "用于", "用以", "根据", "基于", "通过", "经由",
}

var cnConjunctions = []string{"以及", "及", "和", "与", "或"}

func cnStripInlineRefNumerals(text string) string {
	return rx.MustCompile(`[（(]\s*[A-Za-z0-9\-—–]+\s*[）)]?`).ReplaceAll(text, "")
}

func cnCollectSpecText(doc *parser.CnPatentDocument) string {
	parts := []string{}
	parts = append(parts, doc.TechnicalField...)
	parts = append(parts, doc.Summary...)
	parts = append(parts, doc.DetailedDescription...)
	return strings.Join(parts, "\n")
}

func cnBigrams(s string) []string {
	r := []rune(s)
	out := []string{}
	for i := 0; i+1 < len(r); i++ {
		out = append(out, string(r[i:i+2]))
	}
	if len(out) == 0 && len(r) == 1 {
		out = append(out, string(r[0]))
	}
	return out
}

func cnTier3CharWindow(term, specText string) bool {
	tokens := cnBigrams(term)
	if len(tokens) == 0 {
		return false
	}
	for _, tok := range tokens {
		if !strings.Contains(specText, tok) {
			return false
		}
	}
	const window = 30
	specRunes := []rune(specText)
	if len(specRunes) < window {
		return true
	}
	for i := 0; i+window <= len(specRunes); i++ {
		slice := string(specRunes[i : i+window])
		ok := true
		for _, tok := range tokens {
			if !strings.Contains(slice, tok) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// CheckCNSpecSupport mirrors check_spec_support_cn.
func CheckCNSpecSupport(doc *parser.CnPatentDocument, antecedent []*contract.OrderedMap) []patent.UnsupportedTerm {
	if len(doc.Claims) == 0 {
		return []patent.UnsupportedTerm{}
	}
	contamination := map[string]bool{}
	for _, it := range antecedent {
		cat, _ := findingMap(it, "category")
		if asString(cat) != "tw_contamination" {
			continue
		}
		term, _ := findingMap(it, "term")
		contamination[asString(term)] = true
	}

	specText := cnCollectSpecText(doc)
	specTextBare := cnStripInlineRefNumerals(specText)

	inventory := []struct {
		claimID int
		term    string
	}{}
	seen := map[string]bool{}
	for _, claim := range doc.Claims {
		for _, norm := range cnIntros(claim) {
			if len([]rune(norm)) < 2 || len([]rune(norm)) > 10 {
				continue
			}
			rejected := false
			for _, lead := range cnSpecSupportLeadingRejects {
				if strings.HasPrefix(norm, lead) && len([]rune(norm)) > len([]rune(lead)) {
					rejected = true
					break
				}
			}
			if rejected || cnGenericTerms[norm] || contamination[norm] {
				continue
			}
			if strings.HasSuffix(norm, "于") || (strings.HasSuffix(norm, "该") && !strings.HasSuffix(norm, "应该")) {
				continue
			}
			if seen[norm] {
				continue
			}
			seen[norm] = true
			inventory = append(inventory, struct {
				claimID int
				term    string
			}{claim.ID, norm})
		}
	}

	unsupported := []patent.UnsupportedTerm{}
	for _, item := range inventory {
		term := item.term
		// Tier 1.
		if strings.Contains(specText, term) {
			continue
		}
		// Tier 2 (raw form == normalized form in this port's intro path).
		if strings.Contains(specText, term) {
			continue
		}
		// Tier 3.
		if cnTier3CharWindow(term, specText) {
			continue
		}
		// Tier 4 - numerals stripped.
		if strings.Contains(specTextBare, term) || cnTier3CharWindow(term, specTextBare) {
			continue
		}
		unsupported = append(unsupported, patent.UnsupportedTerm{
			ClaimNumber: item.claimID,
			Phrase:      term,
			TiersChecked: []string{
				"normalized_exact", "raw_exact", "char_window", "numeral_stripped",
			},
		})
	}
	return unsupported
}

// AttachCrossReferencesCN mirrors attach_cross_references_cn.
func AttachCrossReferencesCN(antecedent []*contract.OrderedMap, unsupported []patent.UnsupportedTerm) {
	abPairs := map[string]bool{}
	for _, item := range antecedent {
		cid, _ := findingMap(item, "claim_id")
		term, _ := findingMap(item, "term")
		abPairs[itoaInt(int(asInt64(cid)))+"\x00"+pystr.Lower(asString(term))] = true
	}
	specPairs := map[string]bool{}
	for _, ut := range unsupported {
		specPairs[itoaInt(ut.ClaimNumber)+"\x00"+pystr.Lower(ut.Phrase)] = true
	}
	for _, item := range antecedent {
		cid, _ := findingMap(item, "claim_id")
		term, _ := findingMap(item, "term")
		if specPairs[itoaInt(int(asInt64(cid)))+"\x00"+pystr.Lower(asString(term))] {
			item.Set("cross_ref", "spec_support")
		}
	}
	for i := range unsupported {
		key := itoaInt(unsupported[i].ClaimNumber) + "\x00" + pystr.Lower(unsupported[i].Phrase)
		if abPairs[key] {
			unsupported[i].CrossRef = "antecedent"
		}
	}
}

// CNSpecSupportTile mirrors the pipeline's spec-support summary CheckItem.
func CNSpecSupportTile(terms []patent.UnsupportedTerm, totalClaims, specParagraphCount int) contract.CheckItem {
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
	// CN passes the real spec-paragraph count (US leaves it null).
	rebuild := contract.NewOrderedMap()
	for i, k := range diag.Keys {
		if k == "spec_paragraph_count" {
			rebuild.Set(k, int64(specParagraphCount))
			continue
		}
		rebuild.Set(k, diag.Vals[i])
	}
	return NewCheck("verify", "Claim terms to verify for specification support.",
		"check.cn.claims.specSupport.verify").
		Details(strconv.Itoa(len(terms)) + " term(s) to verify for specification support across " + strconv.Itoa(len(claimIDs)) + " claim(s).").
		DetailsKey("details.cn.specSupportTerms").
		Params(Obj(
			I("issue_count", len(terms)),
			I("claim_count", len(claimIDs)),
			V("claims", Ints(claimIDs)),
		)).
		Reference("专利法 §26 第4款").
		Diag(rebuild).
		Item()
}
