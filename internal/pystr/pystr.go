// Package pystr provides the subset of CPython 3.12 str semantics that the
// analysis code depends on. CPython and Go disagree on a few points that
// matter byte-for-byte in a report (which characters count as whitespace for
// strip/split, and how “str.split()“ collapses runs), so those are
// implemented explicitly instead of relying on strings.TrimSpace/Fields.
package pystr

import (
	"strings"
	"unicode"
)

// IsSpace reports CPython's str.isspace() for a rune. It differs from
// unicode.IsSpace in one direction: CPython also treats U+001C..U+001F
// (file/group/record/unit separators) as whitespace.
func IsSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x1c, 0x1d, 0x1e, 0x1f, 0x85, 0xa0:
		return true
	case 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000:
		return true
	}
	if r >= 0x2000 && r <= 0x200a {
		return true
	}
	return unicode.IsSpace(r)
}

// Strip implements str.strip(): remove leading and trailing Python-whitespace.
func Strip(s string) string { return strings.TrimFunc(s, IsSpace) }

// LStrip implements str.lstrip().
func LStrip(s string) string { return strings.TrimLeftFunc(s, IsSpace) }

// RStrip implements str.rstrip().
func RStrip(s string) string { return strings.TrimRightFunc(s, IsSpace) }

// StripChars implements str.strip(chars) for an ASCII character set.
func StripChars(s, chars string) string { return strings.Trim(s, chars) }

// Fields implements str.split() with no argument: split on runs of
// Python-whitespace, dropping leading/trailing empty fields.
//
// The returned slice is never nil, so len()/indexing behave like a Python list.
func Fields(s string) []string {
	out := []string{}
	start := -1
	for i, r := range s {
		if IsSpace(r) {
			if start >= 0 {
				out = append(out, s[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		out = append(out, s[start:])
	}
	return out
}

// Split implements str.split(sep) for a literal separator, keeping empty
// fields (CPython keeps them, unlike Fields).
func Split(s, sep string) []string {
	if sep == "" {
		panic("pystr.Split: empty separator")
	}
	return strings.Split(s, sep)
}

// SplitN implements str.split(sep, maxsplit).
func SplitN(s, sep string, n int) []string {
	return strings.SplitN(s, sep, n+1)
}

// Count implements str.count(sub) for a non-overlapping literal substring.
func Count(s, sub string) int {
	if sub == "" {
		return len([]rune(s)) + 1
	}
	return strings.Count(s, sub)
}

// Find implements str.find: byte index of the first occurrence, or -1.
// Inputs are UTF-8; callers only use this for ASCII needles, where byte and
// rune indices agree.
func Find(s, sub string) int { return strings.Index(s, sub) }

// RFind implements str.rfind.
func RFind(s, sub string) int { return strings.LastIndex(s, sub) }

// Lower implements str.lower() for the ASCII/Latin range that patent text
// uses. CPython's full case mapping for non-Latin scripts has no Go analogue
// in the standard library; the US/EPC paths operate on ASCII input, and CN/TW
// paths use it only on ASCII keywords.
func Lower(s string) string { return strings.ToLower(s) }

// Upper implements str.upper() (same caveat as Lower).
func Upper(s string) string { return strings.ToUpper(s) }

// Replace implements str.replace(old, new) with no count limit.
func Replace(s, old, new string) string { return strings.ReplaceAll(s, old, new) }

// IndexByte is a helper for callers that need byte offsets.
func IndexByte(s string, b byte) int { return strings.IndexByte(s, b) }
