// Package rx is the small regular-expression facade the analysis code uses.
//
// Python `re` is the reference implementation for PatentLint's rules, so the
// facade hides the two places where dlclark/regexp2 differs:
//
//   - dialect: patterns go through regexcompat.Translate, which rewrites \w,
//     \s, \b, \Z and Python named groups for the .NET engine;
//   - indices: Go strings are bytes, but CPython string indices are code
//     points, so every index this package returns is a rune offset.
//
// Every regex carries a match timeout: a pathological draft must not be able
// to hang an analysis (see the resource-control acceptance in SIL-1025).
package rx

import (
	"time"
	"unicode/utf8"

	"github.com/SilenWang/patentlint-go/internal/regexcompat"

	"github.com/dlclark/regexp2"
)

// Flag mirrors the integer flags stored in the frozen regex matrix.
type Flag int

const (
	// IgnoreCase is CPython re.IGNORECASE (value 2).
	IgnoreCase Flag = 2
	// Multiline is CPython re.MULTILINE (value 8).
	Multiline Flag = 8
	// DotAll is CPython re.DOTALL (value 16).
	DotAll Flag = 16
	// ASCII is CPython re.ASCII (value 256).
	ASCII Flag = 256
)

// Timeout bounds one match attempt.
var Timeout = 5 * time.Second

// Regex is a compiled Python-dialect pattern.
type Regex struct {
	src string
	re  *regexp2.Regexp
}

// Compile compiles a Python `re` pattern with the given flags.
func Compile(pattern string, flagList ...Flag) (*Regex, error) {
	var flags Flag
	for _, f := range flagList {
		flags |= f
	}
	src := regexcompat.Translate(pattern, flags&ASCII != 0)
	opts := regexp2.None
	if flags&IgnoreCase != 0 {
		opts |= regexp2.IgnoreCase
	}
	if flags&Multiline != 0 {
		opts |= regexp2.Multiline
	}
	if flags&DotAll != 0 {
		opts |= regexp2.Singleline
	}
	opts |= regexp2.Unicode
	re, err := regexp2.Compile(src, opts)
	if err != nil {
		return nil, err
	}
	re.MatchTimeout = Timeout
	return &Regex{src: pattern, re: re}, nil
}

// MustCompile panics on an invalid pattern. Rule tables are package-level
// constants, so a failure here is a programming error caught by tests.
func MustCompile(pattern string, flagList ...Flag) *Regex {
	r, err := Compile(pattern, flagList...)
	if err != nil {
		panic("rx: " + err.Error() + " in pattern " + pattern)
	}
	return r
}

// String returns the original Python pattern.
func (r *Regex) String() string { return r.src }

// Match reports whether the pattern matches anywhere in s.
func (r *Regex) Match(s string) bool {
	m, err := r.re.FindStringMatch(s)
	return err == nil && m != nil
}

// MatchAt reports whether the pattern matches starting exactly at rune offset
// pos (Python `pattern.match(s, pos)`).
func (r *Regex) MatchAt(s string, pos int) *Match {
	m, err := r.re.FindStringMatchStartingAt(s, byteIndex(s, pos))
	if err != nil || m == nil {
		return nil
	}
	if m.Index != pos {
		return nil
	}
	return wrap(m)
}

// FullMatch reports whether the pattern matches the whole of s (Python
// `pattern.fullmatch(s)`).
func (r *Regex) FullMatch(s string) *Match {
	m, err := r.re.FindStringMatch(s)
	if err != nil || m == nil || m.Index != 0 || m.Length != utf8.RuneCountInString(s) {
		return nil
	}
	return wrap(m)
}

// Search returns the first match in s, or nil.
func (r *Regex) Search(s string) *Match { return r.SearchFrom(s, 0) }

// SearchFrom returns the first match at or after rune offset pos.
func (r *Regex) SearchFrom(s string, pos int) *Match {
	m, err := r.re.FindStringMatchStartingAt(s, byteIndex(s, pos))
	if err != nil || m == nil {
		return nil
	}
	return wrap(m)
}

// FindAll returns all non-overlapping matches.
func (r *Regex) FindAll(s string) []*Match {
	var out []*Match
	m, err := r.re.FindStringMatch(s)
	for err == nil && m != nil {
		out = append(out, wrap(m))
		m, err = r.re.FindNextMatch(m)
	}
	return out
}

// FindStringAll returns the matched substrings (Python `re.findall` with no
// capture groups).
func (r *Regex) FindStringAll(s string) []string {
	ms := r.FindAll(s)
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.Text())
	}
	return out
}

// ReplaceAll replaces every match with repl (Python `re.sub(pattern, repl, s)`).
func (r *Regex) ReplaceAll(s, repl string) string {
	out, err := r.re.Replace(s, repl, -1, -1)
	if err != nil {
		return s
	}
	return out
}

// ReplaceAllFunc replaces every match with fn(match) (Python
// `re.sub(pattern, callable, s)`).
func (r *Regex) ReplaceAllFunc(s string, fn func(*Match) string) string {
	var b []byte
	last := 0
	for _, m := range r.FindAll(s) {
		start := byteIndex(s, m.Index)
		end := byteIndex(s, m.Index+m.Length)
		b = append(b, s[last:start]...)
		b = append(b, fn(m)...)
		last = end
	}
	b = append(b, s[last:]...)
	return string(b)
}

// Split splits s on every match (Python `re.split`). Capture groups are not
// re-inserted; no rule in this port relies on that behaviour.
func (r *Regex) Split(s string) []string {
	ms := r.FindAll(s)
	if len(ms) == 0 {
		return []string{s}
	}
	out := make([]string, 0, len(ms)+1)
	last := 0
	for _, m := range ms {
		start := byteIndex(s, m.Index)
		end := byteIndex(s, m.Index+m.Length)
		out = append(out, s[last:start])
		last = end
	}
	out = append(out, s[last:])
	return out
}

// Match is one match with Python-style rune offsets and groups.
type Match struct {
	Index  int
	Length int
	groups []string
	text   string
	num    map[string]int
}

func wrap(m *regexp2.Match) *Match {
	groups := []string{}
	num := map[string]int{}
	for i, g := range m.Groups() {
		groups = append(groups, g.String())
		num[g.Name] = i
	}
	return &Match{Index: m.Index, Length: m.Length, groups: groups, text: m.String(), num: num}
}

// Text returns the whole match.
func (m *Match) Text() string { return m.text }

// Group returns capture group i (0 = whole match). Python returns "" for a
// group that did not participate, and the facade matches that.
func (m *Match) Group(i int) string {
	if m == nil || i < 0 || i >= len(m.groups) {
		return ""
	}
	return m.groups[i]
}

// GroupByName returns a named capture group.
func (m *Match) GroupByName(name string) string {
	if m == nil {
		return ""
	}
	i, ok := m.num[name]
	if !ok {
		return ""
	}
	return m.Group(i)
}

// Groups returns every capture group including group 0.
func (m *Match) Groups() []string { return m.groups }

// Start returns the rune offset of the match start.
func (m *Match) Start() int {
	if m == nil {
		return -1
	}
	return m.Index
}

// End returns the rune offset just past the match.
func (m *Match) End() int {
	if m == nil {
		return -1
	}
	return m.Index + m.Length
}

// byteIndex converts a rune offset to a byte offset in s.
func byteIndex(s string, runePos int) int {
	if runePos <= 0 {
		return 0
	}
	if runePos >= utf8.RuneCountInString(s) {
		return len(s)
	}
	i := 0
	for bytePos := range s {
		if i == runePos {
			return bytePos
		}
		i++
	}
	return len(s)
}

// Slice returns s[runeStart:runeEnd], matching Python slicing.
func Slice(s string, runeStart, runeEnd int) string {
	if runeStart < 0 {
		runeStart = 0
	}
	start := byteIndex(s, runeStart)
	end := len(s)
	if runeEnd >= 0 {
		end = byteIndex(s, runeEnd)
	}
	if end < start {
		return ""
	}
	return s[start:end]
}
