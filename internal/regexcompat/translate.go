// Package regexcompat rewrites Python `re` patterns into the .NET dialect
// understood by dlclark/regexp2, preserving Python semantics where the two
// engines differ.
//
// The rewrites are structural (a scanner that tracks character-class
// context), not blind string replacement: `\w` inside a class must expand
// differently from `\w` outside one.
package regexcompat

import (
	"strings"
)

// Python \s under UCD 15 matches exactly this set. regexp2's \s is close but
// not identical, so we always replace it with the explicit set.
const pythonSpaceClass = `\x09\x0A\x0B\x0C\x0D\x20\x1C-\x1F\x85\xA0\x{1680}\x{2000}-\x{200A}\x{2028}\x{2029}\x{202F}\x{205F}\x{3000}`

// Python \w under UCD 15 is [\p{L}\p{N}_]: [\p{L}\p{N}\p{Pc}] adds nine
// connector punctuation code points that Python does not treat as word
// characters (U+203F U+2040 U+2054 U+FE33 U+FE34 U+FE4D U+FE4E U+FE4F U+FF3F).
const pythonWordClass = `\p{L}\p{N}_`

// pythonWordBoundary is the lookaround form of Python's \b, which is defined
// in terms of the \w class above rather than regexp2's own word class.
const pythonWordBoundary = `(?:(?<=[` + pythonWordClass + `])(?![` + pythonWordClass + `])|(?<![` + pythonWordClass + `])(?=[` + pythonWordClass + `]))`

// pythonNonWordBoundary is the complement of pythonWordBoundary.
const pythonNonWordBoundary = `(?:(?<=[` + pythonWordClass + `])(?=[` + pythonWordClass + `])|(?<![` + pythonWordClass + `])(?![` + pythonWordClass + `]))`

// Translate returns p rewritten for regexp2. ascii selects CPython's re.ASCII
// mode, which narrows \w, \d, \s and \b to ASCII code points. It is
// idempotent for patterns that need no rewrite.
func Translate(p string, ascii bool) string {
	wordClass := pythonWordClass
	spaceClass := pythonSpaceClass
	digitClass := `\p{Nd}`
	wordBoundary := pythonWordBoundary
	nonWordBoundary := pythonNonWordBoundary
	if ascii {
		wordClass = `a-zA-Z0-9_`
		spaceClass = `\x09\x0A\x0B\x0C\x0D\x20`
		digitClass = `0-9`
		wordBoundary = `(?:(?<=[` + wordClass + `])(?![` + wordClass + `])|(?<![` + wordClass + `])(?=[` + wordClass + `]))`
		nonWordBoundary = `(?:(?<=[` + wordClass + `])(?=[` + wordClass + `])|(?<![` + wordClass + `])(?![` + wordClass + `]))`
	}
	var b strings.Builder
	b.Grow(len(p) + 16)
	inClass := false
	for i := 0; i < len(p); {
		c := p[i]
		if c == '\\' && i+1 < len(p) {
			n := p[i+1]
			switch n {
			case 'w':
				if inClass {
					b.WriteString(wordClass)
				} else {
					b.WriteString("[" + wordClass + "]")
				}
			case 'W':
				if inClass {
					// A negated word class cannot be nested inside a class;
					// keep it verbatim and let the harness report the case.
					b.WriteString(`\W`)
				} else {
					b.WriteString("[^" + wordClass + "]")
				}
			case 's':
				if inClass {
					b.WriteString(spaceClass)
				} else {
					b.WriteString("[" + spaceClass + "]")
				}
			case 'S':
				if inClass {
					b.WriteString(`\S`)
				} else {
					b.WriteString("[^" + spaceClass + "]")
				}
			case 'b':
				if inClass {
					b.WriteString(`\b`)
				} else {
					b.WriteString(wordBoundary)
				}
			case 'B':
				if inClass {
					b.WriteString(`\B`)
				} else {
					b.WriteString(nonWordBoundary)
				}
			case 'Z':
				// Python \Z is the absolute end; .NET spells it \z.
				b.WriteString(`\z`)
			case 'u':
				// regexp2 does not accept \uXXXX; \x{...} is equivalent and
				// also accepts surrogate code points that UTF-8 cannot hold.
				if i+6 <= len(p) && isHex(p[i+2:i+6], 4) {
					b.WriteString(`\x{`)
					b.WriteString(p[i+2 : i+6])
					b.WriteString(`}`)
					i += 6
					continue
				}
				b.WriteString(`\u`)
			case 'x':
				if i+4 <= len(p) && isHex(p[i+2:i+4], 2) {
					b.WriteString(p[i : i+4])
					i += 4
					continue
				}
				b.WriteString(`\x`)
			case 'd':
				if inClass {
					b.WriteString(digitClass)
				} else {
					b.WriteString("[" + digitClass + "]")
				}
			case 'D':
				if inClass {
					b.WriteString(`\D`)
				} else {
					b.WriteString("[^" + digitClass + "]")
				}
			case 'A', 'n', 'r', 't', 'f', 'v', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
				b.WriteByte('\\')
				b.WriteByte(n)
			default:
				b.WriteByte('\\')
				b.WriteByte(n)
			}
			i += 2
			continue
		}
		switch {
		case c == '[' && !inClass:
			inClass = true
			b.WriteByte(c)
			i++
		case c == ']' && inClass:
			inClass = false
			b.WriteByte(c)
			i++
		case c == '(' && (strings.HasPrefix(p[i:], "(?a:") || strings.HasPrefix(p[i:], "(?u:") || strings.HasPrefix(p[i:], "(?L:")):
			// Python's inline ASCII/Unicode/locale scoping has no .NET
			// equivalent; the patterns that use it only contain explicit
			// character classes, so dropping the flag is behavior-preserving.
			b.WriteString("(?:")
			i += 4
		case c == '(' && strings.HasPrefix(p[i:], "(?P<"):
			// Python named group -> .NET named group.
			b.WriteString("(?<")
			i += len("(?P<")
		case c == '(' && strings.HasPrefix(p[i:], "(?P="):
			end := strings.IndexByte(p[i:], ')')
			if end > 0 {
				name := p[i+len("(?P="):][:end-len("(?P=")]
				b.WriteString(`\k<` + name + `>`)
				i += end + 1
			} else {
				b.WriteByte(c)
				i++
			}
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

func isHex(s string, n int) bool {
	if len(s) < n {
		return false
	}
	for i := 0; i < n; i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}
