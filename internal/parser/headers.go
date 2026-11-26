// Package parser turns document text into the structural pieces the analysis
// rules consume, mirroring patentlint.parser: US/EPC section extraction, title
// selection, claim parsing and the jurisdiction/language detectors.
package parser

// Section header vocabulary, mirrors patentlint.parser.sections.
//
// The master list of recognised standalone section headers (USPTO form plus the
// variants real filings use). Each pattern is anchored by the caller with
// ^[ \t]* ... [ \t]*$ under MULTILINE, so a header only matches on its own
// paragraph line.
const (
	embodimentModifier = `(?:(?:EXEMPLARY|PREFERRED|EXAMPLE|ILLUSTRATIVE|ILLUSTRATED|SPECIFIC|` +
		`DISCLOSED|PARTICULAR|VARIOUS|CERTAIN)\s+)?`

	DetailedDescStrict = `DETAILED\s+DESCRIPTION(?:\s+OF\s+(?:THE\s+)?(?:EXEMPLARY\s+|PREFERRED\s+)?` +
		`(?:EMBODIMENTS?|INVENTION|DISCLOSURE))?`

	DetailedDescVariant = `(?:DETAILED|DETAIL)\s+DESCRIPTION\s+OF\s+(?:THE\s+)?` + embodimentModifier +
		`(?:EMBODIMENTS?|INVENTION|DISCLOSURE|DRAWINGS|FIGURES)` +
		`|DESCRIPTION\s+OF\s+(?:THE\s+)?` + embodimentModifier + `EMBODIMENTS?` +
		`|(?:(?:BEST|PREFERRED)\s+)?MODES?\s+(?:FOR|OF)\s+(?:CARRYING\s+OUT|PRACTICING|IMPLEMENTING)` +
		`(?:\s+THE\s+(?:INVENTION|DISCLOSURE))?` +
		`|MODE\s+FOR\s+(?:THE\s+)?INVENTION`
)

// sectionHeaderPatterns is the master alternation, in the original order.
var sectionHeaderPatterns = []string{
	`CROSS[- ]REFERENCES?\s+TO\s+RELATED(?:\s+(?:PATENT\s+)?APPLICATIONS?)?`,
	`REFERENCE\s+TO\s+RELATED\s+(?:APPLICATIONS?|PATENTS?)`,
	`RELATED\s+APPLICATIONS?`,
	`FIELD\s+OF\s+THE\s+(?:INVENTION|DISCLOSURE)`,
	`TECHNICAL\s+FIELD`,
	`FIELD\s+AND\s+BACKGROUND\s+OF\s+(?:THE\s+)?INVENTION`,
	`BACKGROUND(?:\s+(?:OF\s+(?:THE\s+)?)?(?:DISCLOSURE|INVENTION|ART))?`,
	`DESCRIPTION\s+OF\s+(?:THE\s+)?(?:RELATED\s+ART|PRIOR\s+ART)`,
	`PRIOR\s+ART`,
	`(?:BRIEF\s+)?SUMMARY(?:\s+OF\s+(?:THE\s+)?(?:INVENTION|DISCLOSURE))?`,
	`OBJECT(?:\s+AND\s+SUMMARY)?\s+OF\s+(?:THE\s+)?INVENTION`,
	`DISCLOSURE\s+OF\s+INVENTION`,
	`(?:BRIEF\s+)?DESCRIPTION\s+OF\s+(?:THE\s+)?(?:SEVERAL\s+VIEWS\s+OF\s+(?:THE\s+)?)?(?:DRAWINGS|FIGURES)`,
	DetailedDescStrict,
	DetailedDescVariant,
	`DESCRIPTION\s+OF\s+(?:THE\s+)?INVENTION`,
	`BEST\s+MODE\s+FOR\s+CARRYING\s+OUT`,
	`CLAIMS`,
	`What\s+is\s+claimed\s+is\s*:?`,
	`I\s+claim\s*:?`,
	`We\s+(?:hereby\s+)?claim\s*:?`,
	`Claimed\s+are\s*:?`,
	`ABSTRACT(?:\s+OF\s+(?:THE\s+)?(?:DISCLOSURE|INVENTION))?`,
}
