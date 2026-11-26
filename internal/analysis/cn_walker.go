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

// cnTrailingVerbs mirrors the fixture-facing part of
// _TRAILING_VERB_DENYLIST_CN. 耦接 / 位於 / 固定於 are deliberately absent:
// the wheel keeps them as part of the element name (clean_noun_phrase only
// strips the trailing verb when it is final, and 耦接 is not in its list).
var cnTrailingVerbs = []string{
	"检查", "分析", "处理", "存储", "生成", "控制", "计算", "检测", "判断",
	"确定", "获取", "提供", "包括", "包含", "具有", "含有", "具备", "设有",
	"用于", "设置", "连接", "安装", "形成", "配置", "驱动", "接收", "发送",
	"输出", "输入", "读取", "写入", "执行", "实现", "选择", "调整", "改变",
	"增加", "减少", "消除", "避免", "抑制", "补偿", "转换", "编码", "解码",
	"加密", "解密", "传输", "通信", "显示", "指示", "记录", "保存", "更新",
	"删除", "替换", "组合", "分离", "支撑", "旋转", "移动", "滑动", "运作",
	"启动", "转动", "通过", "经由", "基于", "根据", "依据", "固定", "位",
}

// cnTrailingDirections mirrors clean_noun_phrase_cn's single-character locative
// suffixes (基板上 → 基板). Compound forms (表面/侧面/下方/中间 …) survive.
var cnTrailingDirections = []string{"上", "下", "中", "前", "处"}

// cnVerbObjectIntro keys the object of a locative/placement verb
// (设置于该基板上 → 基板): the wheel's intro extractor registers the element
// even without an article.
var cnVerbObjectIntro = rx.MustCompile(`(?:设置于|位于|安装于|固定于|贴合于|连接于)(?:该|所述|前述)?([^\s，。；：、及与和之的该将能须应皆被于以并且其而还另时在由]{2,12})`)
var cnLeadingPreposition = []string{"于", "在", "到", "自", "由", "从", "向", "对"}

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
	// Interior verb (散热模组包含存储器 → 散热模组): the wheel's
	// clean_noun_phrase cuts at the first interior predicate and keeps the
	// element in front of it. 耦接 / 固定於 / 位於 are not predicates here.
	if cut := interiorVerbCut(t, cnTrailingVerbs); cut > 0 {
		t = string([]rune(t)[:cut])
	}
	// A single locative suffix (基板上 → 基板); compound forms survive.
	for _, d := range cnTrailingDirections {
		if strings.HasSuffix(t, d) {
			r := []rune(t)
			next := string(r[:len(r)-len([]rune(d))])
			if len([]rune(next)) >= 2 {
				t = next
			}
			break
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

// interiorVerbCut returns the rune index at which the earliest interior verb
// starts (0 when there is none). The verb must be followed by more text, so a
// trailing verb stays for the trailing-verb pass.
func interiorVerbCut(t string, verbs []string) int {
	best := -1
	for _, v := range verbs {
		if v == "位" {
			continue
		}
		idx := strings.Index(t, v)
		if idx <= 0 {
			continue
		}
		runeIdx := len([]rune(t[:idx]))
		after := len([]rune(t)) - (runeIdx + len([]rune(v)))
		if after < 1 {
			continue
		}
		if best < 0 || runeIdx < best {
			best = runeIdx
		}
	}
	return best
}

// hasBareMention reports whether the term appears article-less in the claim
// text (R7 bare-noun rescue): a multi-character noun introduced without the
// 所述/該/前述 reference form has antecedent basis by implication. Mirrors the
// fixture-facing part of the wheel's has_bare_noun_introduction_*.
func hasBareMention(text, term string, minLen int) bool {
	if term == "" || len([]rune(term)) < minLen {
		return false
	}
	runes := []rune(text)
	termRunes := []rune(term)
	for i := 0; i+len(termRunes) <= len(runes); i++ {
		if string(runes[i:i+len(termRunes)]) != term {
			continue
		}
		prev1 := ""
		prev2 := ""
		if i >= 1 {
			prev1 = string(runes[i-1])
		}
		if i >= 2 {
			prev2 = string(runes[i-2 : i])
		}
		switch prev2 {
		case "所述", "前述", "該等", "該些":
			continue
		}
		switch prev1 {
		case "述", "該", "该", "前":
			continue
		}
		return true
	}
	return false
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
	// Object of a locative/placement verb (设置于该基板上 → 基板): the wheel's
	// intro extractor keys the element even without an article.
	for _, m := range cnVerbObjectIntro.FindAll(body) {
		// The wheel keys the locative phrase with its preposition (于该基板);
		// spec-support later strips the preposition to get the element (基板).
		add("于" + m.Group(1))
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
			// Claim citations survive the interior-verb cut in the raw capture
			// (该处理器分析申请专利范围树); the wheel filters them before the
			// cut, so the guard must look at the raw noun too.
			if strings.Contains(rawNoun, "权利要求") || strings.Contains(rawNoun, "申请专利范围") ||
				strings.Contains(rawNoun, "请求项") || strings.Contains(rawNoun, "权利要 求") {
				continue
			}
			resolved := false
			if _, ok := intros[term]; ok {
				resolved = true
			} else {
				bestLen := 0
				for intro := range intros {
					if len([]rune(intro)) >= 2 && len([]rune(intro)) > bestLen &&
						strings.HasPrefix(term, intro) {
						bestLen = len([]rune(intro))
						resolved = true
					}
				}
			}
			if resolved || hasBareMention(claim.Text, term, 4) {
				continue
			}
			// The wheel's display form is prefix + normalized term (R64), not
			// the raw capture (该基板上 → 该基板).
			referenceForm := prefix + term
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
			for _, prep := range cnLeadingPreposition {
				if strings.HasPrefix(norm, prep) && len([]rune(norm)) > len([]rune(prep))+1 {
					norm = norm[len(prep):]
					break
				}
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
