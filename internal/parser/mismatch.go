package parser

import (
	"strings"

	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// Jurisdiction-mismatch detection, mirrors
// patentlint.parser.jurisdiction_mismatch: a cheap pre-pipeline pass that
// suggests a different supported jurisdiction when the draft clearly belongs
// to one. It is deliberately conservative - ambiguity returns "".

const (
	sampleCharLimit = 10_000
	sampleParaLimit = 50

	// CJK ratio thresholds.
	cjkHigh = 0.30
	cjkLow  = 0.10

	// enMarkerMinDelta is the marker-count delta required before suggesting an
	// EPC <-> US switch.
	enMarkerMinDelta = 2

	figCasedMin = 5

	// epcNonEnMarkerMin is how many distinct DE / FR markers must fire before
	// an EPC draft is flagged as non-English.
	epcNonEnMarkerMin = 6
)

var cjkHanRe = rx.MustCompile(`[\x{4E00}-\x{9FFF}\x{3400}-\x{4DBF}]`)

var figCasedRe = rx.MustCompile(`\bFIG\.`)
var figMixedRe = rx.MustCompile(`\bFig\.|\bfig\.`)

var whitespaceRunRe = rx.MustCompile(`\s+`)

var tipoMarkers = []string{
	"【中文發明名稱】", "【中文新型名稱】", "【發明摘要】", "【新型摘要】",
	"【申請專利範圍】", "【發明申請專利範圍】", "【新型申請專利範圍】",
	"【發明說明】", "【技術領域】", "【先前技術】", "【發明內容】", "【實施方式】",
	"【圖式簡單說明】", "【符號說明】", "【摘要】", "請求項", "符號說明",
}

var cnipaMarkers = []string{
	"权利要求书", "权利要求", "技术领域", "背景技术", "发明内容",
	"具体实施方式", "附图说明", "实用新型内容",
}

var epcMarkers = []string{
	"european patent", "european patent application", "european patent office",
	"epc ", " epc", "article 84", "article 56", "article 83", "article 78",
	"article 123", "rule 43", "rule 42", "rule 47", "characterised in that",
	"characterising portion", "any preceding claim", "any one of claims",
	"epo guidelines",
}

var usMarkers = []string{
	"uspto", "united states patent and trademark office", "35 u.s.c.", "35 usc",
	" mpep ", "mpep §", "mpep section", "non-transitory computer-readable",
	"non-transitory computer readable", "method of claim", "system of claim",
	"device of claim", "apparatus of claim",
}

var usStrongMarkers = []string{
	"uspto", "united states patent and trademark office", "35 u.s.c.", "35 usc",
	" mpep ", "mpep §", "mpep section", "non-transitory computer-readable",
	"non-transitory computer readable",
}

var deMarkers = []string{
	" der ", " die ", " das ", " den ", " dem ", " des ", " ein ", " eine ",
	" einen ", " einer ", " und ", " ist ", " sind ", " nicht ", " auch ",
	" auf ", " mit ", " für ", " wird ", " werden ", " dadurch gekennzeichnet",
	"patentansprüche", "beschreibung", "erfindung", "ausführungsbeispiel",
	"ansprüche", "merkmale", "gemäß",
}

var frMarkers = []string{
	" le ", " la ", " les ", " un ", " une ", " des ", " du ", " de la ",
	" et ", " est ", " sont ", " dans ", " avec ", " pour ", " que ", " qui ",
	"caractérisé en ce que", "revendications", "revendication", "description",
	"invention", "abrégé", "selon la revendication", "mode de réalisation",
}

// sampleText bounds the text to the first ~50 paragraphs / ~10k chars.
func sampleText(text string) string {
	if text == "" {
		return ""
	}
	if paras := strings.Split(text, "\n"); len(paras) > sampleParaLimit {
		text = strings.Join(paras[:sampleParaLimit], "\n")
	}
	if r := []rune(text); len(r) > sampleCharLimit {
		return string(r[:sampleCharLimit])
	}
	return text
}

func cjkRatioSample(text string) float64 {
	if text == "" {
		return 0
	}
	nonspace := 0
	for _, r := range text {
		if !pystr.IsSpace(r) {
			nonspace++
		}
	}
	if nonspace == 0 {
		return 0
	}
	return float64(len(cjkHanRe.FindAll(text))) / float64(nonspace)
}

func countMarkers(text string, markers []string) int {
	n := 0
	for _, m := range markers {
		n += strings.Count(text, m)
	}
	return n
}

// DetectEPCUnsupportedLanguage reports "de" / "fr" when an EPC-selected draft
// is not English, or "" when English/ambiguous.
func DetectEPCUnsupportedLanguage(text string) string {
	sample := sampleText(text)
	if sample == "" {
		return ""
	}
	lower := " " + whitespaceRunRe.ReplaceAll(pystr.Lower(sample), " ") + " "
	de, fr := 0, 0
	for _, m := range deMarkers {
		if strings.Contains(lower, m) {
			de++
		}
	}
	for _, m := range frMarkers {
		if strings.Contains(lower, m) {
			fr++
		}
	}
	if de >= epcNonEnMarkerMin && de > fr {
		return "de"
	}
	if fr >= epcNonEnMarkerMin && fr > de {
		return "fr"
	}
	return ""
}

// DetectJurisdictionMismatch suggests "US", "CN", "TW", "EPC" or "" (no
// mismatch / ambiguous).
func DetectJurisdictionMismatch(text, selected string) string {
	sample := sampleText(text)
	if sample == "" {
		return ""
	}
	cjk := cjkRatioSample(sample)
	tipo := countMarkers(sample, tipoMarkers)
	cnipa := countMarkers(sample, cnipaMarkers)
	norm := whitespaceRunRe.ReplaceAll(pystr.Lower(sample), " ")
	epcM := countMarkers(norm, epcMarkers)
	usM := countMarkers(norm, usMarkers)
	usStrong := countMarkers(norm, usStrongMarkers)

	figCased := len(figCasedRe.FindAll(text))
	figMixed := len(figMixedRe.FindAll(text))
	if figCased >= figCasedMin && figCased > figMixed*2 {
		usM += 2
	}

	switch selected {
	case "US":
		if cjk > cjkHigh {
			if tipo > cnipa {
				return "TW"
			}
			if cnipa > tipo {
				return "CN"
			}
			return "CN"
		}
		if epcM-usM >= enMarkerMinDelta && epcM > 0 {
			return "EPC"
		}
		return ""
	case "CN":
		if cjk < cjkLow {
			if epcM-usM >= enMarkerMinDelta && epcM > 0 {
				return "EPC"
			}
			return "US"
		}
		if tipo > cnipa && tipo > 0 {
			return "TW"
		}
		return ""
	case "TW":
		if cjk < cjkLow {
			if epcM-usM >= enMarkerMinDelta && epcM > 0 {
				return "EPC"
			}
			return "US"
		}
		if cnipa > tipo && cnipa > 0 {
			return "CN"
		}
		return ""
	case "EPC":
		if cjk > cjkHigh {
			if tipo > cnipa {
				return "TW"
			}
			if cnipa > tipo {
				return "CN"
			}
			return "CN"
		}
		if usM-epcM >= enMarkerMinDelta && usStrong >= 1 {
			return "US"
		}
		return ""
	}
	return ""
}
