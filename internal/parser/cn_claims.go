package parser

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/patent"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// CN claim parser, mirrors patentlint.parser.claims_cn.

// cnClaimNum is "^[\s\u3000]*(\d+)\s*(?:[.．](?!\d)|[。、])\s*" with
// re.MULTILINE: "1.", "1．", "1。", "1、".
var cnClaimNum = rx.MustCompile(`^[\s\u3000]*(\d+)\s*(?:[.．](?!\d)|[。、])\s*`, rx.Multiline)

// midParagraphClaimBoundary inserts a newline before a digit+dot token that
// follows sentence-end punctuation plus whitespace (or two whitespace chars)
// and is followed by a claim-start content character.
var midParagraphClaimBoundary = rx.MustCompile(
	`(?:(?<=[。；！？])[\s\u3000]+|(?<=[\s\u3000]{2}))` +
		`(\d+)[\s\u3000]*[.．。、][\s\u3000]*` +
		`(?=[一如根其权依包对将在本])`,
)

const (
	numspecRange  = `\d+\s*[至到\-]\s*\d+(?:\s*中?\s*任[一意]\s*项)?`
	numspecEnum   = `\d+(?:\s*[、,]\s*\d+)+(?:\s*或\s*\d+)?`
	numspecOr     = `\d+\s*或\s*\d+`
	numspecSingle = `\d+`
)

var cnDependency = rx.MustCompile(
	`(?:如|根据|依据|按照|依照|基于|依)?\s*权利要求\s*` +
		`(?P<spec>(?:` + numspecRange + `|` + numspecEnum + `|` + numspecOr + `|` + numspecSingle + `))` +
		`\s*(?:所(?:述|记载|揭示|描述)的?)?`,
)

var cnPrecedingClaimsDep = rx.MustCompile(
	`(?:如|根据|依据|按照|依照|基于|依)?\s*` +
		`(?:` +
		`(?:前述|以上|前面|前)\s*权利要求\s*(?:中\s*)?任\s*[一]?\s*项?` +
		`|` +
		`任\s*[一]?\s*(?:前述|以上|前面)\s*权利要求` +
		`)` +
		`\s*(?:所(?:述|记载|揭示|描述)的?)?`,
)

var pySpaceRun = rx.MustCompile(`\s+`)
var depRangeFull = rx.MustCompile(`^(\d+)[至到\-](\d+)(?:中?任[一意]项)?$`)

// expandDependencySpec mirrors _expand_dependency_spec.
func expandDependencySpec(spec string) []int {
	s := pySpaceRun.ReplaceAll(spec, "")
	if m := depRangeFull.FullMatch(s); m != nil {
		a, _ := strconv.Atoi(m.Group(1))
		b, _ := strconv.Atoi(m.Group(2))
		lo, hi := a, b
		if lo > hi {
			lo, hi = hi, lo
		}
		out := make([]int, 0, hi-lo+1)
		for i := lo; i <= hi; i++ {
			out = append(out, i)
		}
		return out
	}
	parts := regexp.MustCompile(`[、,或]`).Split(s, -1)
	out := []int{}
	for _, p := range parts {
		if isASCIIDigits(p) {
			n, err := strconv.Atoi(p)
			if err == nil {
				out = append(out, n)
			}
		}
	}
	return out
}

func isASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// ParseCNClaims mirrors parse_cn_claims_docx.
func ParseCNClaims(text string) []patent.Claim {
	if strings.TrimSpace(text) == "" {
		return []patent.Claim{}
	}
	text = midParagraphClaimBoundary.ReplaceAllFunc(text, func(m *rx.Match) string {
		return "\n" + pystr.LStrip(m.Text())
	})

	matches := cnClaimNum.FindAll(text)
	if len(matches) == 0 {
		return []patent.Claim{}
	}

	claims := make([]patent.Claim, 0, len(matches))
	for i, match := range matches {
		num, _ := strconv.Atoi(match.Group(1))
		start := match.Start()
		end := len([]rune(text))
		if i+1 < len(matches) {
			end = matches[i+1].Start()
		}
		claimText := strings.TrimFunc(rx.Slice(text, start, end), pystr.IsSpace)

		deps := []int{}
		for _, depMatch := range cnDependency.FindAll(claimText) {
			deps = append(deps, expandDependencySpec(depMatch.GroupByName("spec"))...)
		}
		if len(deps) == 0 && cnPrecedingClaimsDep.Match(claimText) {
			for n := 1; n < num; n++ {
				deps = append(deps, n)
			}
		}
		deps = dedupeSortedExcept(deps, num)

		quoted := []int{}
		for _, depMatch := range cnDependency.FindAll(claimText) {
			for _, ref := range expandDependencySpec(depMatch.GroupByName("spec")) {
				if ref != num {
					quoted = append(quoted, ref)
				}
			}
		}
		quoted = dedupeSorted(quoted)

		claims = append(claims, patent.Claim{
			ID:                num,
			Text:              claimText,
			Independent:       len(deps) == 0,
			Dependencies:      deps,
			QuotedReferences:  quoted,
			MultipleDependent: len(deps) > 1,
			MethodClaim:       false,
		})
	}
	return claims
}

func dedupeSortedExcept(xs []int, drop int) []int {
	seen := map[int]bool{}
	out := []int{}
	for _, x := range xs {
		if x == drop || seen[x] {
			continue
		}
		seen[x] = true
		out = append(out, x)
	}
	sort.Ints(out)
	if out == nil {
		out = []int{}
	}
	return out
}

func dedupeSorted(xs []int) []int {
	seen := map[int]bool{}
	out := []int{}
	for _, x := range xs {
		if seen[x] {
			continue
		}
		seen[x] = true
		out = append(out, x)
	}
	sort.Ints(out)
	if out == nil {
		out = []int{}
	}
	return out
}
