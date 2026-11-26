// Package reportdiff compares two normalized ReportData documents and
// attributes every difference to a whitelist entry.
//
// The migration contract is byte identity on the frozen corpus, so the byte
// comparison in scripts/analyze-diff.sh stays the gate. This package answers
// the second question the S5 audit asks: when two implementations disagree,
// *which field* disagreed, and was that disagreement signed off. The browser
// dual-run view (web/dualrun.js) uses the same path and whitelist vocabulary,
// so a difference reported in the tab can be pasted into an issue verbatim.
package reportdiff

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

// Kind is how a path differs between the two documents.
type Kind string

const (
	// KindChanged means both documents have the path but the values differ.
	KindChanged Kind = "changed"
	// KindAdded means the path exists only in the right-hand (Python) document.
	KindAdded Kind = "added"
	// KindRemoved means the path exists only in the left-hand (Go) document.
	KindRemoved Kind = "removed"
)

// AnyKind is the whitelist wildcard for Kind.
const AnyKind = "any"

// Difference is one attributed field-level disagreement.
type Difference struct {
	Path  string `json:"path"`
	Kind  Kind   `json:"kind"`
	Left  any    `json:"left,omitempty"`
	Right any    `json:"right,omitempty"`
}

// Entry is one line of the signed-off whitelist. A difference is only
// absorbed when the entry matches its path and kind *and* carries a signature:
// an unsigned entry is documentation, not approval.
type Entry struct {
	Path        string `json:"path"`
	Kind        string `json:"kind"`
	Reason      string `json:"reason"`
	Ticket      string `json:"ticket,omitempty"`
	SignedOffBy string `json:"signed_off_by,omitempty"`

	// Fields are bound at load time for the human-readable report.
}

// Whitelist is the ordered list of accepted differences.
type Whitelist []Entry

// Result is the outcome of comparing two documents.
type Result struct {
	Identical    bool         `json:"identical"`
	LeftSHA256   string       `json:"left_sha256"`
	RightSHA256  string       `json:"right_sha256"`
	Differences  []Difference `json:"differences"`
	Whitelisted  []Difference `json:"whitelisted"`
	Unclassified []Difference `json:"unclassified"`
}

// Signed reports whether any whitelist entry is actually approved.
func (w Whitelist) Signed() bool {
	for _, e := range w {
		if strings.TrimSpace(e.SignedOffBy) != "" {
			return true
		}
	}
	return false
}

// Match returns the signed-off entry that covers d, if any.
func (w Whitelist) Match(d Difference) (Entry, bool) {
	for _, e := range w {
		if strings.TrimSpace(e.SignedOffBy) == "" {
			continue
		}
		if e.Kind != "" && e.Kind != AnyKind && e.Kind != string(d.Kind) {
			continue
		}
		if matchPath(e.Path, d.Path) {
			return e, true
		}
	}
	return Entry{}, false
}

// matchPath matches a dot-separated path pattern. Segments are object keys or
// array indices written as [0]; the wildcards are "*" (one object key) and
// "[*]" (one array index). A trailing ".**" accepts every descendant, which is
// useful when a whole subtree (for example one check item) is a known
// difference. Empty pattern matches nothing.
func matchPath(pattern, path string) bool {
	if pattern == "" {
		return false
	}
	if pattern == path {
		return true
	}
	if strings.HasSuffix(pattern, ".**") {
		prefix := strings.TrimSuffix(pattern, ".**")
		return matchPrefix(prefix, path)
	}
	ps := splitPath(pattern)
	ts := splitPath(path)
	if len(ps) != len(ts) {
		return false
	}
	for i := range ps {
		if ps[i] == "*" || ps[i] == "[*]" {
			if ps[i] == "[*]" && !isIndexSegment(ts[i]) {
				return false
			}
			if ps[i] == "*" && isIndexSegment(ts[i]) {
				return false
			}
			continue
		}
		if ps[i] != ts[i] {
			return false
		}
	}
	return true
}

// matchPrefix matches a pattern prefix against a path prefix, then accepts any
// remaining path as long as the prefix itself matched segment by segment.
func matchPrefix(pattern, path string) bool {
	ps := splitPath(pattern)
	ts := splitPath(path)
	if len(ps) > len(ts) {
		return false
	}
	for i := range ps {
		if ps[i] == "*" || ps[i] == "[*]" {
			continue
		}
		if ps[i] != ts[i] {
			return false
		}
	}
	return true
}

// splitPath turns "checks[3].message" into ["checks", "[3]", "message"].
func splitPath(p string) []string {
	var out []string
	var cur strings.Builder
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case '.':
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		case '[':
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
			j := i
			for j < len(p) && p[j] != ']' {
				j++
			}
			if j < len(p) {
				out = append(out, p[i:j+1])
				i = j
			}
		default:
			cur.WriteByte(p[i])
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func isIndexSegment(s string) bool {
	return len(s) >= 3 && s[0] == '[' && s[len(s)-1] == ']'
}

// Compare decodes both documents with json.Number (so integer and float
// spellings stay distinguishable) and walks them in a stable key order.
// left is the Go/WASM report, right is the Python (oracle/Pyodide) report.
func Compare(left, right []byte, wl Whitelist) (Result, error) {
	lv, err := decode(left)
	if err != nil {
		return Result{}, fmt.Errorf("decode left report: %w", err)
	}
	rv, err := decode(right)
	if err != nil {
		return Result{}, fmt.Errorf("decode right report: %w", err)
	}
	res := Result{
		LeftSHA256:   sha256Hex(left),
		RightSHA256:  sha256Hex(right),
		Differences:  []Difference{},
		Whitelisted:  []Difference{},
		Unclassified: []Difference{},
	}
	walk("", lv, rv, &res.Differences)
	res.Identical = bytes.Equal(left, right)
	if !res.Identical && len(res.Differences) == 0 {
		// Bytes differ but the decoded trees are equal: serialization drift
		// (key order, float spelling, trailing newline). Attribute it to the
		// document root instead of hiding it behind Identical=false.
		res.Differences = append(res.Differences, Difference{
			Path:  "$",
			Kind:  KindChanged,
			Left:  string(left),
			Right: string(right),
		})
	}
	sort.SliceStable(res.Differences, func(i, j int) bool {
		return res.Differences[i].Path < res.Differences[j].Path
	})
	for _, d := range res.Differences {
		if _, ok := wl.Match(d); ok {
			res.Whitelisted = append(res.Whitelisted, d)
		} else {
			res.Unclassified = append(res.Unclassified, d)
		}
	}
	return res, nil
}

func decode(body []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

func sha256Hex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func walk(path string, left, right any, out *[]Difference) {
	switch l := left.(type) {
	case map[string]any:
		r, ok := right.(map[string]any)
		if !ok {
			*out = append(*out, Difference{Path: rootPath(path), Kind: KindChanged, Left: left, Right: right})
			return
		}
		keys := make([]string, 0, len(l)+len(r))
		seen := map[string]bool{}
		for k := range l {
			keys = append(keys, k)
			seen[k] = true
		}
		for k := range r {
			if !seen[k] {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			lv, lok := l[k]
			rv, rok := r[k]
			child := join(path, k)
			switch {
			case lok && rok:
				walk(child, lv, rv, out)
			case lok:
				*out = append(*out, Difference{Path: child, Kind: KindRemoved, Left: lv})
			default:
				*out = append(*out, Difference{Path: child, Kind: KindAdded, Right: rv})
			}
		}
	case []any:
		r, ok := right.([]any)
		if !ok {
			*out = append(*out, Difference{Path: rootPath(path), Kind: KindChanged, Left: left, Right: right})
			return
		}
		n := len(l)
		if len(r) > n {
			n = len(r)
		}
		for i := 0; i < n; i++ {
			child := fmt.Sprintf("%s[%d]", path, i)
			switch {
			case i < len(l) && i < len(r):
				walk(child, l[i], r[i], out)
			case i < len(l):
				*out = append(*out, Difference{Path: child, Kind: KindRemoved, Left: l[i]})
			default:
				*out = append(*out, Difference{Path: child, Kind: KindAdded, Right: r[i]})
			}
		}
	default:
		if !scalarEqual(left, right) {
			*out = append(*out, Difference{Path: rootPath(path), Kind: KindChanged, Left: left, Right: right})
		}
	}
}

func scalarEqual(a, b any) bool {
	an, aok := a.(json.Number)
	bn, bok := b.(json.Number)
	if aok && bok {
		return an.String() == bn.String()
	}
	return a == b
}

func rootPath(p string) string {
	if p == "" {
		return "$"
	}
	return p
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// LoadWhitelist reads a JSON array of Entry. A missing file is an empty
// whitelist, not an error: the frozen corpus currently needs none.
func LoadWhitelist(path string) (Whitelist, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Whitelist{}, nil
		}
		return nil, err
	}
	var wl Whitelist
	if err := json.Unmarshal(body, &wl); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return wl, nil
}
