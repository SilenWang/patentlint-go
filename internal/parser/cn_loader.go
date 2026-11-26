package parser

import (
	"strings"

	"github.com/SilenWang/patentlint-go/internal/docx"
	"github.com/SilenWang/patentlint-go/internal/pystr"
)

// CN/TW docx loaders, mirrors patentlint.parser.docx_loader.load_docx_cn and
// load_docx_tw.

// invisibleChars are stripped from every paragraph before analysis (mirrors
// docx_loader._INVISIBLE_CHARS).
var invisibleChars = map[rune]string{
	'\u200b': "",
	'\u200c': "",
	'\u200d': "",
	'\ufeff': "",
	'\u00a0': " ",
}

// NormalizeUnicode strips invisible whitespace and turns NBSP into a regular
// space. Scope is exactly the five characters above.
func NormalizeUnicode(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range text {
		if dst, ok := invisibleChars[r]; ok {
			b.WriteString(dst)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// LoadedCNDocument mirrors patentlint.parser.docx_loader.LoadedCnDocument.
type LoadedCNDocument struct {
	Sections          []DocxSection
	HasTrackedChanges bool
}

func headerTextCN(raw string) string {
	if raw == "" {
		return ""
	}
	lines := []string{}
	for _, line := range strings.Split(raw, "\n") {
		line = pystr.Strip(NormalizeUnicode(line))
		if line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// LoadCN mirrors load_docx_cn: paragraphs grouped by Word section boundary,
// with each section's default page header and the per-paragraph w:numPr flag.
func LoadCN(data []byte, limits docx.Limits) (*LoadedCNDocument, error) {
	doc, err := docx.Parse(data, limits)
	if err != nil {
		return nil, err
	}

	sectionHeaders := make([]string, len(doc.Sections))
	for i, s := range doc.Sections {
		sectionHeaders[i] = headerTextCN(s.HeaderTextResolved["default"])
	}

	result := []DocxSection{}
	currentParas := []string{}
	currentNumpr := []bool{}
	sectionIdx := 0

	for _, para := range doc.Paragraphs {
		text := pystr.Strip(NormalizeUnicode(para.Text))
		if text != "" {
			currentParas = append(currentParas, text)
			currentNumpr = append(currentNumpr, para.NumID != "")
		}
		if para.HasSectionBreak {
			header := ""
			if sectionIdx < len(sectionHeaders) {
				header = sectionHeaders[sectionIdx]
			}
			result = append(result, DocxSection{HeaderText: header, Paragraphs: currentParas, NumprFlags: currentNumpr})
			currentParas = []string{}
			currentNumpr = []bool{}
			sectionIdx++
		}
	}

	header := ""
	if sectionIdx < len(sectionHeaders) {
		header = sectionHeaders[sectionIdx]
	}
	result = append(result, DocxSection{HeaderText: header, Paragraphs: currentParas, NumprFlags: currentNumpr})

	return &LoadedCNDocument{Sections: result, HasTrackedChanges: doc.HasTrackedChanges}, nil
}

// AllCNParagraphs flattens the loader sections in document order.
func (l *LoadedCNDocument) AllCNParagraphs() []string {
	out := []string{}
	for _, s := range l.Sections {
		out = append(out, s.Paragraphs...)
	}
	return out
}
