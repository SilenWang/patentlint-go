package analysis

import (
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/patent"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// Connection-relationship clarity check (TW + CN parity), mirrors
// patentlint.analysis.connection_relationships.

type ConnectionConfig struct {
	IndepPreambleRe     *rx.Regex
	MethodPreambleRe    *rx.Regex
	CRMPreambleRe       *rx.Regex
	CompositionGenusRe  *rx.Regex
	MPFMarkerRe         *rx.Regex
	TransitionRe        *rx.Regex
	ComponentSplitterRe *rx.Regex
	PrimaryVerbs        []string
	ExtendedVerbs       []string
	Reference           string
	MessageKeyPrefix    string
	DetailsKey          string
}

var cnConnectionConfig = &ConnectionConfig{
	IndepPreambleRe:     rx.MustCompile(`^[\s\u3000]*(?:一种|一個|一种|一个)`),
	MethodPreambleRe:    rx.MustCompile(`^[\s\u3000]*(?:一种|一个)[^，,。\n]{0,40}方法[，,。 \u3000]`),
	CRMPreambleRe:       rx.MustCompile(`^[\s\u3000]*(?:一种|一个)[^，,。\n]{0,40}(?:存储介质|存储媒介|计算机程序|计算机可读)`),
	CompositionGenusRe:  rx.MustCompile(`^[\s\u3000]*(?:一种|一个)[^，,。\n]{0,40}(?:组合物|混合物|树脂组合物|药剂组合物|组成物)`),
	MPFMarkerRe:         rx.MustCompile(`手段`),
	TransitionRe:        rx.MustCompile(`包括|包含|含有|具备|具有`),
	ComponentSplitterRe: rx.MustCompile(`；|;|、|及|与|和|以及`),
	PrimaryVerbs: []string{
		"连接", "互相连接", "相连接", "设置于", "设置在",
		"设有", "安装于", "安装在", "安装有",
		"形成于", "形成有", "被构造为", "构造为", "构造成",
		"容纳",
		"旋转", "转动", "移动", "滑动",
		"对应设置", "对应于", "延伸于", "延伸至",
	},
	ExtendedVerbs: []string{
		"耦接", "接触", "连结", "附接", "固定于", "配置于",
		"嵌合", "邻接", "贯穿", "横跨", "平行于", "垂直于",
		"焊接", "铆接", "卡扣", "卡接", "锁固", "粘接",
		"枢接于", "枢接", "铰接于", "铰接", "贴合", "贴附于",
		"围绕", "环绕", "支撑", "夹持", "突出于", "突出",
		"电性连接", "通信连接", "通讯连接", "连通",
	},
	Reference:        "审查指南 第二部分 第二章 §3.2.1",
	MessageKeyPrefix: "check.cn.claims.connectionRelationships",
	DetailsKey:       "details.cn.connectionRelationships",
}

var twConnectionConfig = &ConnectionConfig{
	IndepPreambleRe:     rx.MustCompile(`^[\s\u3000]*(?:一種|一個)`),
	MethodPreambleRe:    rx.MustCompile(`^[\s\u3000]*(?:一種|一個)[^，,。\n]{0,40}方法[，,。 \u3000]`),
	CRMPreambleRe:       rx.MustCompile(`^[\s\u3000]*(?:一種|一個)[^，,。\n]{0,40}(?:儲存媒體|存儲媒體|電腦程式|電腦程序|電腦可讀)`),
	CompositionGenusRe:  rx.MustCompile(`^[\s\u3000]*(?:一種|一個)[^，,。\n]{0,40}(?:組成物|組合物|混合物|樹脂組成物|藥劑組成物)`),
	MPFMarkerRe:         rx.MustCompile(`手段`),
	TransitionRe:        rx.MustCompile(`包括|包含|含有|具備|具有`),
	ComponentSplitterRe: rx.MustCompile(`；|;|、|及|與|和|以及`),
	PrimaryVerbs: []string{
		"連接", "互相連接", "相連接", "設置於", "設置在",
		"設有", "安裝於", "安裝在", "安裝有",
		"形成於", "形成有", "被構造為", "構造為", "構造成",
		"容納",
		"旋轉", "轉動", "移動", "滑動",
		"對應設置", "對應於", "延伸於", "延伸至",
	},
	ExtendedVerbs: []string{
		"耦接", "接觸", "連結", "附接", "固定於", "配置於",
		"嵌合", "鄰接", "貫穿", "橫跨", "平行於", "垂直於",
		"焊接", "鉚接", "卡接", "扣合", "鎖固", "黏接",
		"樞接於", "樞接", "鉸接於", "鉸接", "貼合", "貼附於",
		"圍繞", "環繞", "支撐", "夾持", "突出於", "突出",
		"電性連接", "通信連接", "通訊連接", "連通",
	},
	Reference:        "專利審查基準 第二篇第一章 §2.4",
	MessageKeyPrefix: "check.tw.claims.connectionRelationships",
	DetailsKey:       "details.tw.connectionRelationships",
}

var (
	connLeadingMarkRe         = rx.MustCompile(`^[\s\u3000]*(?:[\(（][^\)）]{1,4}[\)）]|\d+[\.．、])\s*`)
	connCJKRe                 = rx.MustCompile(`[\u4e00-\u9fff]`)
	connNewlineSemiSplitRe    = rx.MustCompile(`[\n\r]+|；|;`)
	connFunctionalClauseRe    = rx.MustCompile(`^所述[\u4e00-\u9fffA-Za-z0-9]{1,20}(?:还|還)?(?:用于|用於|用以|被|位于|位於)`)
	connTrailingClauseIntroRe = rx.MustCompile(`[，,]\s*(?:其中|且|并(?:且)?|或(?:者)?)\s*$`)
	connClaimNumPrefixRe      = rx.MustCompile(`^\s*\d+\s*[\.．、]\s*`)
)

var connContinuationPrefixes = []string{
	"其中", "以及", "并且", "并", "或者", "或",
	"响应于", "響應於", "基于", "基於", "根据", "根據",
	"为", "為", "能够", "能夠", "被", "包括", "包含", "含有",
	"在所述", "当所述", "當所述",
}

var connNameTerminators = []string{"，", ",", "。", "．", "；", ";", "(", "（", " ", "\n", "\t"}

func stripClaimPrefix(text string) string {
	return connClaimNumPrefixRe.ReplaceAll(text, "")
}

func connInScope(claim patent.Claim, cfg *ConnectionConfig) bool {
	if !claim.Independent {
		return false
	}
	text := stripClaimPrefix(claim.Text)
	if !cfg.IndepPreambleRe.Match(text) {
		return false
	}
	if cfg.MethodPreambleRe.Match(text) {
		return false
	}
	if cfg.CRMPreambleRe.Match(text) {
		return false
	}
	if cfg.CompositionGenusRe.Match(text) {
		return false
	}
	if cfg.MPFMarkerRe.Match(text) {
		return false
	}
	return true
}

func connExtractComponents(text string, cfg *ConnectionConfig) []string {
	match := cfg.TransitionRe.Search(text)
	if match == nil {
		return []string{}
	}
	tail := rx.Slice(text, match.End(), len([]rune(text)))

	var raw []string
	if strings.Contains(tail, "\n") || strings.Contains(tail, "\r") {
		raw = connNewlineSemiSplitRe.Split(tail)
	} else {
		raw = cfg.ComponentSplitterRe.Split(tail)
	}

	components := []string{}
	for _, fragment := range raw {
		cleaned := strings.TrimLeft(fragment, ":：；; \t\u3000")
		cleaned = connLeadingMarkRe.ReplaceAll(cleaned, "")
		cleaned = pystr.Strip(cleaned)
		for _, sentinel := range []string{"。", "．"} {
			if idx := strings.Index(cleaned, sentinel); idx >= 0 {
				cleaned = cleaned[:idx]
			}
		}
		skip := false
		for _, p := range connContinuationPrefixes {
			if strings.HasPrefix(cleaned, p) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		if connFunctionalClauseRe.Match(cleaned) {
			continue
		}
		if strings.HasSuffix(cleaned, "：") || strings.HasSuffix(cleaned, ":") {
			inner := strings.TrimRight(cleaned, "：:")
			inner = connTrailingClauseIntroRe.ReplaceAll(inner, "")
			inlineParts := cfg.ComponentSplitterRe.Split(inner)
			inlineComponents := []string{}
			for _, p := range inlineParts {
				p = pystr.Strip(p)
				if len(connCJKRe.FindAll(p)) >= 2 {
					inlineComponents = append(inlineComponents, p)
				}
			}
			if len(inlineComponents) >= 2 {
				components = append(components, inlineComponents...)
			}
			continue
		}
		if len(connCJKRe.FindAll(cleaned)) >= 2 {
			if !strings.Contains(cleaned, "，") && !strings.Contains(cleaned, ",") {
				if len(connCJKRe.FindAll(cleaned)) > 20 {
					continue
				}
			}
			components = append(components, cleaned)
		}
	}
	return components
}

func connComponentName(componentText string) string {
	text := pystr.Strip(componentText)
	cut := len([]rune(text))
	for _, sep := range connNameTerminators {
		idx := strings.Index(text, sep)
		if idx > 0 {
			runeIdx := len([]rune(text[:idx]))
			if runeIdx < cut {
				cut = runeIdx
			}
		}
	}
	return pystr.Strip(rx.Slice(text, 0, cut))
}

func connHasConnectionVerb(text string, cfg *ConnectionConfig) bool {
	for _, v := range cfg.PrimaryVerbs {
		if strings.Contains(text, v) {
			return true
		}
	}
	for _, v := range cfg.ExtendedVerbs {
		if strings.Contains(text, v) {
			return true
		}
	}
	return false
}

// CheckConnectionRelationships mirrors check_connection_relationships.
func CheckConnectionRelationships(claims []patent.Claim, cfg *ConnectionConfig) []contract.CheckItem {
	type flagged struct {
		id          int
		count       int
		sampleComps []string
		sampleNames []string
	}
	flaggedList := []flagged{}

	for _, claim := range claims {
		if !connInScope(claim, cfg) {
			continue
		}
		components := connExtractComponents(claim.Text, cfg)
		if len(components) < 2 {
			continue
		}
		if connHasConnectionVerb(claim.Text, cfg) {
			continue
		}
		sample := components
		if len(sample) > 3 {
			sample = sample[:3]
		}
		names := make([]string, len(sample))
		for i, c := range sample {
			names[i] = connComponentName(c)
		}
		flaggedList = append(flaggedList, flagged{claim.ID, len(components), sample, names})
	}

	if len(flaggedList) == 0 {
		return checked(NewCheck("pass",
			"All independent apparatus claims describe component connections.",
			cfg.MessageKeyPrefix+".pass").Reference(cfg.Reference))
	}

	claimsByID := map[int]patent.Claim{}
	for _, c := range claims {
		claimsByID[c.ID] = c
	}
	items := []contract.CheckItem{}
	for _, f := range flaggedList {
		namesInline := strings.Join(f.sampleNames, ", ")
		if f.count > len(f.sampleNames) {
			namesInline += ", etc."
		}
		namesVals := make([]contract.Value, len(f.sampleNames))
		charLens := make([]contract.Value, len(f.sampleNames))
		for i, n := range f.sampleNames {
			namesVals[i] = n
			charLens[i] = int64(len([]rune(n)))
		}
		compsVals := make([]contract.Value, len(f.sampleComps))
		for i, c := range f.sampleComps {
			compsVals[i] = c
		}
		claimText := claimsByID[f.id].Text
		// Per-claim diagnostics slice: only this claim's finding.
		perClaim := Obj(
			I("flagged_count", len(flaggedList)),
			I("total_claims", len(claims)),
			V("findings", []contract.Value{
				Obj(
					I("claim_id", f.id),
					I("component_count", f.count),
					I("sample_count", len(f.sampleNames)),
					V("sample_names", namesVals),
					V("sample_name_charlens", charLens),
					I("claim_text_charlen", len([]rune(claimText))),
				),
			}),
		)
		items = append(items, NewCheck("verify",
			"Independent claim "+itoaInt(f.id)+" lists "+namesInline+
				" without a structural connection verb.",
			cfg.MessageKeyPrefix+".verify").
			DetailsKey(cfg.DetailsKey).
			Params(Obj(
				I("claim_id", f.id),
				I("component_count", f.count),
				V("sample_components", compsVals),
				V("sample_names", namesVals),
			)).
			Diag(perClaim).
			Reference(cfg.Reference).Item())
	}
	return items
}

func itoaInt(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
