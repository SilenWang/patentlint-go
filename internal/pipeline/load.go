// Package pipeline wires the loaders and rule engines into the two analysis
// entry points (US and EPC), mirroring patentlint.pipeline.
package pipeline

import (
	"strings"

	"github.com/SilenWang/patentlint-go/internal/analysis"
	"github.com/SilenWang/patentlint-go/internal/docx"
	"github.com/SilenWang/patentlint-go/internal/parser"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// LoadedDocument mirrors patentlint.parser.docx_loader.LoadedDocument: the
// full document text plus the numbering metadata extracted from Word's
// paragraph-numbering XML.
type LoadedDocument struct {
	FullText                string
	ParagraphNumberings     []int
	ClaimNumberings         []int
	MissingEndingParagraphs []int
	ImproperSpecParagraphs  []int
	ImproperSpecPhrases     string
	HasTrackedChanges       bool
	Sections                []docx.Section
	Document                *docx.Document
}

// invisibleChars are stripped from every paragraph before analysis.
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

// claimsHeader is the loader-level claims boundary. It is narrower than the
// section extractor's header list ("We hereby claim: " and "Claimed are:" do
// not end the spec here), mirroring docx_loader._CLAIMS_HEADER.
var claimsHeader = rx.MustCompile(`^(CLAIMS|What is claimed is|I claim|We claim)$`, rx.IgnoreCase)

// LoadUS mirrors patentlint.parser.docx_loader.load_docx:
//
//   - paragraphs are the body-level w:p elements only (tables are skipped, so
//     claims typed into a table are not found - matching the oracle);
//   - numbering state is tracked per numId, seeded from numbering.xml's
//     abstractNum -> level -> start;
//   - spec paragraphs before the claims header are checked for ending
//     punctuation and restrictive wording;
//   - numbered paragraphs are rebased to "[N] text" / "N. text" in the text
//     handed to the section extractors.
func LoadUS(data []byte, limits docx.Limits) (*LoadedDocument, error) {
	doc, err := docx.Parse(data, limits)
	if err != nil {
		return nil, err
	}

	rawLines := make([]string, len(doc.Paragraphs))
	for i, p := range doc.Paragraphs {
		rawLines[i] = NormalizeUnicode(p.Text)
		rawLines[i] = pystr.Strip(rawLines[i])
		doc.Paragraphs[i].Text = rawLines[i]
	}
	fullText := strings.Join(rawLines, "\n")

	drawingsSection := parser.ExtractDescriptionOfDrawingsSection(fullText)

	listStartNumbers := map[string]int{}
	beforeClaims := true
	loaded := &LoadedDocument{
		ParagraphNumberings:     []int{},
		ClaimNumberings:         []int{},
		MissingEndingParagraphs: []int{},
		ImproperSpecParagraphs:  []int{},
		Sections:                doc.Sections,
		Document:                doc,
	}
	var formattedLines []string
	var phraseParts []string

	for _, para := range doc.Paragraphs {
		paragraphText := pystr.Strip(NormalizeUnicode(para.Text))

		if claimsHeader.Match(paragraphText) {
			beforeClaims = false
		}

		inDrawings := drawingsSection != "" && paragraphText != "" && strings.Contains(drawingsSection, paragraphText)

		if para.NumID != "" {
			start := doc.Numbering.Start(para.NumID, para.ILvl)
			currentNum, ok := listStartNumbers[para.NumID]
			if !ok {
				currentNum = start
			}
			if paragraphText != "" {
				if beforeClaims {
					if !analysis.HasValidEnding(paragraphText, inDrawings) {
						loaded.MissingEndingParagraphs = append(loaded.MissingEndingParagraphs, currentNum)
					}
					formattedLines = append(formattedLines, "["+itoa(currentNum)+"] "+paragraphText)
					loaded.ParagraphNumberings = append(loaded.ParagraphNumberings, currentNum)

					wording := analysis.DetectRestrictiveWording(paragraphText, currentNum)
					for _, pn := range wording.FlaggedParagraphs {
						loaded.ImproperSpecParagraphs = appendUnique(loaded.ImproperSpecParagraphs, pn)
					}
					if wording.FormattedPhrases != "" {
						phraseParts = append(phraseParts, wording.FormattedPhrases)
					}
				} else {
					formattedLines = append(formattedLines, itoa(currentNum)+". "+paragraphText)
					loaded.ClaimNumberings = append(loaded.ClaimNumberings, currentNum)
				}
			}
			listStartNumbers[para.NumID] = currentNum + 1
		} else if paragraphText != "" {
			formattedLines = append(formattedLines, paragraphText)
		}
	}

	loaded.FullText = strings.Join(formattedLines, "\n")
	loaded.ImproperSpecPhrases = strings.Join(phraseParts, "")
	loaded.HasTrackedChanges = doc.HasTrackedChanges
	return loaded, nil
}

func appendUnique(xs []int, v int) []int {
	for _, x := range xs {
		if x == v {
			return xs
		}
	}
	return append(xs, v)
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
