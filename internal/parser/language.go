package parser

import "github.com/SilenWang/patentlint-go/internal/pystr"

// Script helpers, mirrors patentlint.parser.language. Used by the jurisdiction
// detectors and (in later stages) the TW/CN abstract counters.

// IsCJKChar reports a CJK-script character: CJK Unified Ideographs,
// Extensions A-D, Hiragana, Katakana, Bopomofo and fullwidth ASCII variants.
func IsCJKChar(r rune) bool {
	switch {
	case r >= 0x4E00 && r <= 0x9FFF:
		return true
	case r >= 0x3400 && r <= 0x4DBF:
		return true
	case r >= 0x20000 && r <= 0x2A6DF:
		return true
	case r >= 0x2A700 && r <= 0x2B73F:
		return true
	case r >= 0x2B740 && r <= 0x2B81F:
		return true
	case r >= 0x3040 && r <= 0x309F:
		return true
	case r >= 0x30A0 && r <= 0x30FF:
		return true
	case r >= 0x3100 && r <= 0x312F:
		return true
	case r >= 0xFF01 && r <= 0xFF5E:
		return true
	}
	return false
}

// IsHangulChar reports a Korean Hangul character.
func IsHangulChar(r rune) bool {
	switch {
	case r >= 0xAC00 && r <= 0xD7AF:
		return true
	case r >= 0x1100 && r <= 0x11FF:
		return true
	case r >= 0x3130 && r <= 0x318F:
		return true
	case r >= 0xA960 && r <= 0xA97F:
		return true
	case r >= 0xD7B0 && r <= 0xD7FF:
		return true
	}
	return false
}

// IsKana reports a JP-specific kana character. Narrower than the raw blocks:
// the script=Common code points inside them (middle dot, double hyphen,
// prolonged sound mark, voicing marks) are routine in Traditional Chinese
// typography and must not flag a TW/CN draft as Japanese.
func IsKana(r rune) bool {
	switch {
	case r >= 0x3041 && r <= 0x3096:
		return true
	case r >= 0x309D && r <= 0x309F:
		return true
	case r >= 0x30A1 && r <= 0x30FA:
		return true
	case r >= 0x30FD && r <= 0x30FF:
		return true
	}
	return false
}

// IsEastAsian reports any East-Asian script character (CJK or Hangul).
func IsEastAsian(r rune) bool { return IsCJKChar(r) || IsHangulChar(r) }

// JpKanaCount counts JP-specific kana characters.
func JpKanaCount(text string) int {
	n := 0
	for _, r := range text {
		if IsKana(r) {
			n++
		}
	}
	return n
}

// JpKanaRatio is the kana share of non-whitespace characters.
func JpKanaRatio(text string) float64 {
	total, kana := 0, 0
	for _, r := range text {
		if pystr.IsSpace(r) {
			continue
		}
		total++
		if IsKana(r) {
			kana++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(kana) / float64(total)
}

// HangulRatio is the Hangul share of non-whitespace characters.
func HangulRatio(text string) float64 {
	total, hangul := 0, 0
	for _, r := range text {
		if pystr.IsSpace(r) {
			continue
		}
		total++
		if IsHangulChar(r) {
			hangul++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(hangul) / float64(total)
}

// CJKCount counts CJK-script characters.
func CJKCount(text string) int {
	n := 0
	for _, r := range text {
		if IsCJKChar(r) {
			n++
		}
	}
	return n
}

// CJKRatio is the CJK share of non-whitespace characters (Hangul excluded).
func CJKRatio(text string) float64 {
	total, cjk := 0, 0
	for _, r := range text {
		if pystr.IsSpace(r) {
			continue
		}
		total++
		if IsCJKChar(r) {
			cjk++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(cjk) / float64(total)
}

// EastAsianRatio is the East-Asian share of non-whitespace characters.
func EastAsianRatio(text string) float64 {
	total, asian := 0, 0
	for _, r := range text {
		if pystr.IsSpace(r) {
			continue
		}
		total++
		if IsEastAsian(r) {
			asian++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(asian) / float64(total)
}

// ContainsHangul reports at least one Hangul character.
func ContainsHangul(text string) bool {
	for _, r := range text {
		if IsHangulChar(r) {
			return true
		}
	}
	return false
}

// ContainsKana reports at least one JP-specific kana character.
func ContainsKana(text string) bool {
	for _, r := range text {
		if IsKana(r) {
			return true
		}
	}
	return false
}
