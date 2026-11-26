// Package patent holds the analysis-domain types shared by the US and EPC rule
// engines: Claim, FigureReference and the wording-result shapes. It mirrors
// patentlint.models, minus the pydantic serialisation (the byte-exact report
// model lives in internal/contract).
package patent

// Claim mirrors patentlint.models.Claim.
//
// Dependencies are the statutory parent claims named in the preamble;
// QuotedReferences are body-embedded incorporation-by-reference forms. Keeping
// them apart lets statutory checks key off Dependencies while the antecedent
// walker traverses both.
type Claim struct {
	ID                int
	Text              string
	Independent       bool
	MultipleDependent bool
	MethodClaim       bool
	Dependencies      []int
	QuotedReferences  []int
}

// FigureReference mirrors patentlint.models.FigureReference. Suffix is a single
// character, " " when the figure number has no alpha suffix.
type FigureReference struct {
	Number int
	Suffix string
}

// HasSuffix reports whether the figure carries an alpha suffix.
func (f FigureReference) HasSuffix() bool {
	return f.Suffix != "" && f.Suffix != " " && suffixTrimmed(f.Suffix) != ""
}

func suffixTrimmed(s string) string {
	out := ""
	for _, r := range s {
		switch r {
		case ' ', '\t', '\n', '\r', '\v', '\f':
			continue
		}
		out += string(r)
	}
	return out
}

// String renders "2A" / "2" like the Python __str__.
func (f FigureReference) String() string {
	s := itoa(f.Number)
	if f.HasSuffix() {
		return s + f.Suffix
	}
	return s
}

func itoa(n int) string {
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

// ClaimWordingResult mirrors patentlint.models.ClaimWordingResult.
type ClaimWordingResult struct {
	ImproperClaims   []int
	FormattedPhrases string
}

// SpecWordingResult mirrors patentlint.models.SpecWordingResult.
type SpecWordingResult struct {
	FlaggedParagraphs []int
	FormattedPhrases  string
}

// ReferenceNumeral mirrors patentlint.models.ReferenceNumeral.
type ReferenceNumeral struct {
	Number      int
	ElementName string
	Occurrences int
}

// UnsupportedTerm mirrors patentlint.models.UnsupportedTerm.
type UnsupportedTerm struct {
	ClaimNumber  int
	Phrase       string
	TiersChecked []string
	CrossRef     string
}
