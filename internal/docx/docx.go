// Package docx reads a Word .docx package the way the manufacturing oracle
// (python-docx 1.2.0) does, but without cgo and without materialising a full
// object model.
//
// The reader is deliberately explicit about the four things docxgo/v2 cannot
// supply (declared as gaps in S1, see internal/docxspike):
//
//   - paragraph numbering: numId -> abstractNumId -> level -> start is parsed
//     from word/numbering.xml so display numbers ("0001", "0109", "1.") can be
//     computed by a state machine;
//   - revisions: w:ins / w:del / w:sdt are detected and, for text extraction,
//     excluded exactly like python-docx (which reads only the direct w:r and
//     w:hyperlink children of a paragraph);
//   - ZIP/XML resource limits: entry count, per-entry and total uncompressed
//     size, XML nesting depth and node count are all bounded;
//   - header inheritance: "no headerReference" (inherit the previous section)
//     is distinguishable from "explicitly empty header".
//
// Text extraction follows python-docx `CT_P.text` byte for byte: a paragraph's
// text is the concatenation of its direct `w:r` and `w:hyperlink` children,
// where a run contributes `w:t` text, "\t" for `w:tab` and `w:ptab`, "\n" for
// `w:br` (textWrapping) and `w:cr`, and "-" for `w:noBreakHyphen`. Runs nested
// in `w:ins`, `w:del`, `w:tbl` or `w:sdt` are not part of the paragraph text.
package docx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Error codes mirror patentlint.parser.file_format.INPUT_ERROR_MESSAGES so the
// error contract survives the rewrite.
const (
	CodeEmptyFile     = "empty_file"
	CodeLegacyDoc     = "legacy_doc"
	CodeEncryptedMS   = "encrypted_office"
	CodePDFNotDocx    = "pdf_not_docx"
	CodeRTFNotDocx    = "rtf_not_docx"
	CodeNotWordPack   = "not_word_package"
	CodeUnreadableDx  = "unreadable_docx"
	CodeZipLimit      = "zip_limit_exceeded"
	CodeXMLDepthLimit = "xml_depth_exceeded"
	CodeXMLNodeLimit  = "xml_node_limit_exceeded"
	CodeXMLNotPatent  = "xml_not_patent"
	CodeXMLMalformed  = "xml_malformed"
	CodeZipNoXML      = "zip_no_xml"
	CodeZipCorrupt    = "zip_corrupt"
)

// InputError is an unsupported-input failure carrying a stable machine code.
// Its message is "PL_ERR:<code>|<english fallback>", matching
// patentlint.parser.file_format.UnsupportedInputError.
type InputError struct {
	Code    string
	Message string
}

func (e *InputError) Error() string { return "PL_ERR:" + e.Code + "|" + e.Message }

func inputError(code string) *InputError {
	msg, ok := InputErrorMessages[code]
	if !ok {
		msg = "This file could not be analysed."
	}
	return &InputError{Code: code, Message: msg}
}

// InputErrorMessages holds the English fallbacks for the error codes above.
var InputErrorMessages = map[string]string{
	CodeEmptyFile:    "This file is empty. Check that the upload finished, then try again.",
	CodeLegacyDoc:    "This looks like a legacy .doc file. Open it in Word and re-save it as .docx, then upload it again.",
	CodeEncryptedMS:  "This file is password protected, so its text cannot be read. Remove the password in Word and upload it again.",
	CodePDFNotDocx:   "This is a PDF, not a Word file. PatentLint checks the .docx draft you write in Word, before it is converted for filing.",
	CodeRTFNotDocx:   "This looks like an RTF file. Open it in Word and re-save it as .docx, then upload it again.",
	CodeNotWordPack:  "This is an Office or Zip file, but not a Word document. Check that you uploaded the .docx specification.",
	CodeUnreadableDx: "This file could not be read as a .docx document. It may be corrupted. Try opening it in Word and re-saving it.",
	CodeZipLimit:     "This document expands to more data than the analyzer allows. Reduce embedded images or split the document.",
	CodeXMLDepthLimit: "This document's XML is nested deeper than the analyzer allows. " +
		"Try re-saving it from Word.",
	CodeXMLNodeLimit: "This document's XML has more elements than the analyzer allows. " +
		"Try re-saving it from Word.",
	CodeXMLNotPatent: "This XML file is not a CNIPA patent document. Export the filing XML " +
		"from the CNIPA editor and upload that instead.",
	CodeXMLMalformed: "This XML file could not be parsed. It may be incomplete or corrupted.",
	CodeZipNoXML:     "No CNIPA patent XML was found in this Zip package. Upload the Zip produced by the CNIPA editor, or the .xml file directly.",
	CodeZipCorrupt:   "This Zip file could not be opened. It may be corrupted.",
}

// Limits bounds a package read. Zero fields fall back to DefaultLimits.
type Limits struct {
	// MaxEntries caps the number of ZIP directory entries.
	MaxEntries int
	// MaxPartBytes caps one decompressed part (document.xml, numbering.xml...).
	MaxPartBytes int64
	// MaxTotalBytes caps the sum of all decompressed part sizes.
	MaxTotalBytes int64
	// MaxXMLDepth caps element nesting inside one part.
	MaxXMLDepth int
	// MaxXMLNodes caps element count inside one part.
	MaxXMLNodes int
	// MaxParagraphs caps body paragraphs expanded into memory.
	MaxParagraphs int
}

// DefaultLimits are the production bounds. They are far above any real filing
// (a 200-page specification is well under 2 MiB of XML) and far below what
// would exhaust a browser tab.
func DefaultLimits() Limits {
	return Limits{
		MaxEntries:    1024,
		MaxPartBytes:  32 << 20,  // 32 MiB
		MaxTotalBytes: 128 << 20, // 128 MiB
		MaxXMLDepth:   256,
		MaxXMLNodes:   2_000_000,
		MaxParagraphs: 200_000,
	}
}

// Or fills zero fields with the production defaults.
func (l Limits) Or() Limits { return l.or() }

func (l Limits) or() Limits {
	d := DefaultLimits()
	if l.MaxEntries == 0 {
		l.MaxEntries = d.MaxEntries
	}
	if l.MaxPartBytes == 0 {
		l.MaxPartBytes = d.MaxPartBytes
	}
	if l.MaxTotalBytes == 0 {
		l.MaxTotalBytes = d.MaxTotalBytes
	}
	if l.MaxXMLDepth == 0 {
		l.MaxXMLDepth = d.MaxXMLDepth
	}
	if l.MaxXMLNodes == 0 {
		l.MaxXMLNodes = d.MaxXMLNodes
	}
	if l.MaxParagraphs == 0 {
		l.MaxParagraphs = d.MaxParagraphs
	}
	return l
}

// RevisionKind names a tracked-change element.
type RevisionKind string

const (
	RevisionInsert RevisionKind = "w:ins"
	RevisionDelete RevisionKind = "w:del"
)

// Revision is one tracked change found in the body.
type Revision struct {
	Kind   RevisionKind
	ID     string
	Author string
	Date   string
}

// Paragraph is one body-level w:p.
//
// Text uses python-docx semantics (see package doc). NumID is the raw w:numId
// value, empty when the paragraph has no w:numPr or numId="0" (which Word
// treats as "no numbering").
type Paragraph struct {
	Text     string
	NumID    string
	ILvl     int
	HasNumPr bool
	// HasSectionBreak reports a w:sectPr inside this paragraph's w:pPr, i.e.
	// this paragraph ends a Word section.
	HasSectionBreak bool
	// Style is the w:pPr/w:pStyle val ("" when absent).
	Style string
}

// Section is one Word section with its header slots resolved two ways:
// HeaderTextDirect is the part referenced by this section (python-docx's
// per-section view; "" when the section inherits), HeaderTextResolved applies
// ECMA-376 inheritance from the previous section.
type Section struct {
	Index int
	// HeaderRefs maps "default" | "first" | "even" to a header part name.
	HeaderRefs map[string]string
	// HeaderTextDirect maps kind -> text of the referenced part (missing = "").
	HeaderTextDirect map[string]string
	// HeaderTextResolved maps kind -> text after inheritance.
	HeaderTextResolved map[string]string
	// HeaderInheritedFrom maps kind -> section index the header came from,
	// or -1 when nothing was inherited (first section without a reference).
	HeaderInheritedFrom map[string]int
}

// NumberingLevel is one level definition of an abstract numbering.
type NumberingLevel struct {
	Start  int
	Format string
	Text   string // w:lvlText, e.g. "%1" or "%1."
	IsLgl  bool
	Suff   string
}

// NumberingInstance is one <w:num> mapping.
type NumberingInstance struct {
	AbstractID string
	// LevelOverride holds num-level w:start overrides keyed by ilvl.
	LevelOverride map[int]int
}

// Numbering is the parsed word/numbering.xml.
type Numbering struct {
	Instances map[string]NumberingInstance
	Abstract  map[string]map[int]NumberingLevel
}

// Start returns the start value for a numbering instance/level, defaulting to
// 1 like the oracle's _get_numbering_start.
func (n *Numbering) Start(numID string, ilvl int) int {
	if n == nil {
		return 1
	}
	inst, ok := n.Instances[numID]
	if !ok {
		return 1
	}
	if v, ok := inst.LevelOverride[ilvl]; ok {
		return v
	}
	levels, ok := n.Abstract[inst.AbstractID]
	if !ok {
		return 1
	}
	lvl, ok := levels[ilvl]
	if !ok {
		return 1
	}
	if lvl.Start <= 0 {
		return 1
	}
	return lvl.Start
}

// Level returns the level definition for an instance/level.
func (n *Numbering) Level(numID string, ilvl int) (NumberingLevel, bool) {
	if n == nil {
		return NumberingLevel{}, false
	}
	inst, ok := n.Instances[numID]
	if !ok {
		return NumberingLevel{}, false
	}
	levels, ok := n.Abstract[inst.AbstractID]
	if !ok {
		return NumberingLevel{}, false
	}
	lvl, ok := levels[ilvl]
	return lvl, ok
}

// Document is the parsed package.
type Document struct {
	// Paragraphs are the body-level w:p elements, in document order. Paragraphs
	// inside tables are excluded, exactly like python-docx Document.paragraphs.
	Paragraphs []Paragraph
	// TableParagraphs are paragraphs inside w:tbl, in document order.
	TableParagraphs   []Paragraph
	Tables            int
	Sections          []Section
	Revisions         []Revision
	HasTrackedChanges bool
	Numbering         *Numbering
	// BodyText is "\n".join(p.Text for p in Paragraphs) without any
	// normalization (python-docx level). The loaders normalize per paragraph.
	BodyText string
}

// ErrNotDocx is returned for a well-formed ZIP that is not a Word package.
var ErrNotDocx = errors.New("not a Word package")

// container magic numbers, mirroring patentlint.parser.file_format.
var (
	zipMagic    = []byte{'P', 'K', 0x03, 0x04}
	ole2Magic   = []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1}
	pdfMagic    = []byte("%PDF")
	rtfMagic    = []byte("{\\rtf")
	ole2Word    = []byte{0x57, 0x00, 0x6f, 0x00, 0x72, 0x00, 0x64, 0x00, 0x44, 0x00, 0x6f, 0x00, 0x63, 0x00, 0x75, 0x00, 0x6d, 0x00, 0x65, 0x00, 0x6e, 0x00, 0x74, 0x00}                                                 // "WordDocument" UTF-16LE
	ole2Encrypt = []byte{0x45, 0x00, 0x6e, 0x00, 0x63, 0x00, 0x72, 0x00, 0x79, 0x00, 0x70, 0x00, 0x74, 0x00, 0x65, 0x00, 0x64, 0x00, 0x50, 0x00, 0x61, 0x00, 0x63, 0x00, 0x6b, 0x00, 0x61, 0x00, 0x67, 0x00, 0x65, 0x00} // "EncryptedPackage" UTF-16LE
)

// DetectContainer classifies raw bytes, ignoring the file extension. The
// return values match patentlint.parser.file_format.detect_container.
func DetectContainer(data []byte) string {
	switch {
	case len(data) == 0:
		return "empty"
	case len(data) >= 4 && bytes.HasPrefix(data, zipMagic):
		return "zip"
	case len(data) >= 8 && bytes.HasPrefix(data, ole2Magic):
		if bytes.Contains(data, ole2Encrypt) {
			return "encrypted_office"
		}
		if bytes.Contains(data, ole2Word) {
			return "legacy_doc"
		}
		return "ole2"
	case bytes.HasPrefix(data, pdfMagic):
		return "pdf"
	case bytes.HasPrefix(data, rtfMagic):
		return "rtf"
	}
	trimmed := bytes.TrimLeft(data, " \t\r\n\f\v")
	if bytes.HasPrefix(trimmed, []byte("<?xml")) || bytes.HasPrefix(trimmed, []byte("<")) {
		return "xml"
	}
	return "unknown"
}

// GuardWordBytes rejects bytes that are definitely not a .docx package.
func GuardWordBytes(data []byte) error {
	switch DetectContainer(data) {
	case "zip":
		return nil
	case "empty":
		return inputError(CodeEmptyFile)
	case "legacy_doc", "ole2":
		return inputError(CodeLegacyDoc)
	case "encrypted_office":
		return inputError(CodeEncryptedMS)
	case "pdf":
		return inputError(CodePDFNotDocx)
	case "rtf":
		return inputError(CodeRTFNotDocx)
	}
	return inputError(CodeUnreadableDx)
}

// Parse reads a .docx package from memory. It performs container sniffing,
// ZIP/XML limit enforcement and text/paragraph/numbering/section extraction.
func Parse(data []byte, limits Limits) (*Document, error) {
	lim := limits.or()
	if err := GuardWordBytes(data); err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, inputError(CodeNotWordPack)
	}
	if len(zr.File) > lim.MaxEntries {
		return nil, inputError(CodeZipLimit)
	}
	parts := make(map[string]*[]byte, len(zr.File))
	var total int64
	for _, f := range zr.File {
		size := int64(f.UncompressedSize64)
		if size > lim.MaxPartBytes {
			return nil, inputError(CodeZipLimit)
		}
		total += size
		if total > lim.MaxTotalBytes {
			return nil, inputError(CodeZipLimit)
		}
		name := strings.TrimPrefix(f.Name, "/")
		if _, ok := parts[name]; ok {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, inputError(CodeUnreadableDx)
		}
		buf, err := io.ReadAll(io.LimitReader(rc, lim.MaxPartBytes+1))
		rc.Close()
		if err != nil {
			return nil, inputError(CodeUnreadableDx)
		}
		if int64(len(buf)) > lim.MaxPartBytes {
			return nil, inputError(CodeZipLimit)
		}
		parts[name] = &buf
	}

	docPart, ok := parts["word/document.xml"]
	if !ok {
		return nil, inputError(CodeNotWordPack)
	}
	root, err := parseXMLTree(*docPart, lim)
	if err != nil {
		return nil, err
	}

	doc := &Document{
		Paragraphs:      []Paragraph{},
		TableParagraphs: []Paragraph{},
		Sections:        []Section{},
		Revisions:       []Revision{},
	}
	body := findChild(root, "body")
	if body == nil {
		return nil, inputError(CodeNotWordPack)
	}

	// Numbering definitions.
	if nb, ok := parts["word/numbering.xml"]; ok {
		if nroot, err := parseXMLTree(*nb, lim); err == nil {
			doc.Numbering = parseNumbering(nroot)
		}
	}

	// Relationship targets for header parts.
	headerTargets := map[string]string{}
	if rels, ok := parts["word/_rels/document.xml.rels"]; ok {
		if rroot, err := parseXMLTree(*rels, lim); err == nil {
			for _, rel := range children(rroot, "Relationship") {
				id := attr(rel, "Id")
				target := attr(rel, "Target")
				if id == "" || target == "" {
					continue
				}
				target = strings.TrimPrefix(target, "/")
				if !strings.HasPrefix(target, "word/") {
					target = "word/" + strings.TrimPrefix(target, "./")
				}
				headerTargets[id] = target
			}
		}
	}

	headerTextCache := map[string]string{}
	headerText := func(part string) string {
		if txt, ok := headerTextCache[part]; ok {
			return txt
		}
		txt := ""
		if hb, ok := parts[part]; ok {
			if hroot, err := parseXMLTree(*hb, lim); err == nil {
				var texts []string
				for _, p := range descendants(hroot, "p") {
					t := paragraphText(p)
					if strings.TrimSpace(t) != "" {
						texts = append(texts, t)
					}
				}
				txt = strings.Join(texts, "\n")
			}
		}
		headerTextCache[part] = txt
		return txt
	}

	// Walk the body.
	var currentRunCount []int
	_ = currentRunCount
	for _, node := range body.Kids {
		switch node.Name.Local {
		case "p":
			if len(doc.Paragraphs) >= lim.MaxParagraphs {
				return nil, inputError(CodeZipLimit)
			}
			p := mkParagraph(node)
			doc.Paragraphs = append(doc.Paragraphs, p)
			collectRevisions(node, doc)
			if p.HasSectionBreak {
				sect := child(node, "pPr")
				if sect != nil {
					if sp := child(sect, "sectPr"); sp != nil {
						doc.Sections = append(doc.Sections, mkSection(len(doc.Sections), sp, headerTargets, headerText))
					}
				}
			}
		case "tbl":
			doc.Tables++
			for _, p := range descendants(node, "p") {
				if len(doc.TableParagraphs) >= lim.MaxParagraphs {
					return nil, inputError(CodeZipLimit)
				}
				tp := mkParagraph(p)
				doc.TableParagraphs = append(doc.TableParagraphs, tp)
				collectRevisions(p, doc)
			}
		case "sectPr":
			doc.Sections = append(doc.Sections, mkSection(len(doc.Sections), node, headerTargets, headerText))
		}
	}
	// A package always has a final body-level sectPr; if the file omits it,
	// python-docx still reports one section, so mirror that.
	if len(doc.Sections) == 0 {
		doc.Sections = append(doc.Sections, Section{
			Index:               0,
			HeaderRefs:          map[string]string{},
			HeaderTextDirect:    map[string]string{"default": "", "first": "", "even": ""},
			HeaderTextResolved:  map[string]string{"default": "", "first": "", "even": ""},
			HeaderInheritedFrom: map[string]int{"default": -1, "first": -1, "even": -1},
		})
	}
	resolveHeaderInheritance(doc.Sections)

	doc.HasTrackedChanges = len(doc.Revisions) > 0

	lines := make([]string, len(doc.Paragraphs))
	for i, p := range doc.Paragraphs {
		lines[i] = p.Text
	}
	doc.BodyText = strings.Join(lines, "\n")
	return doc, nil
}

func mkParagraph(node *xnode) Paragraph {
	p := Paragraph{Text: paragraphText(node)}
	if pPr := child(node, "pPr"); pPr != nil {
		if style := child(pPr, "pStyle"); style != nil {
			p.Style = attr(style, "val")
		}
		if numPr := child(pPr, "numPr"); numPr != nil {
			p.HasNumPr = true
			if numID := child(numPr, "numId"); numID != nil {
				v := attr(numID, "val")
				if v != "" && v != "0" {
					p.NumID = v
				}
			}
			if ilvl := child(numPr, "ilvl"); ilvl != nil {
				if v, err := strconv.Atoi(attr(ilvl, "val")); err == nil {
					p.ILvl = v
				}
			}
		}
		if child(pPr, "sectPr") != nil {
			p.HasSectionBreak = true
		}
	}
	return p
}

func mkSection(idx int, sectPr *xnode, headerTargets map[string]string, headerText func(string) string) Section {
	s := Section{
		Index:               idx,
		HeaderRefs:          map[string]string{},
		HeaderTextDirect:    map[string]string{"default": "", "first": "", "even": ""},
		HeaderTextResolved:  map[string]string{"default": "", "first": "", "even": ""},
		HeaderInheritedFrom: map[string]int{"default": -1, "first": -1, "even": -1},
	}
	for _, hr := range children(sectPr, "headerReference") {
		kind := attr(hr, "type")
		if kind == "" {
			kind = "default"
		}
		rid := attr(hr, "id")
		part := headerTargets[rid]
		if part == "" {
			continue
		}
		s.HeaderRefs[kind] = part
		s.HeaderTextDirect[kind] = headerText(part)
	}
	return s
}

// resolveHeaderInheritance applies ECMA-376 §17.10.5: a section without a
// headerReference of a given type continues the previous section's header.
func resolveHeaderInheritance(sections []Section) {
	var last map[string]string
	var lastIdx map[string]int
	for i := range sections {
		sec := &sections[i]
		if last == nil {
			last = map[string]string{}
			lastIdx = map[string]int{}
			for _, k := range []string{"default", "first", "even"} {
				last[k] = ""
				lastIdx[k] = -1
			}
		}
		for _, k := range []string{"default", "first", "even"} {
			if _, ok := sec.HeaderRefs[k]; ok {
				sec.HeaderTextResolved[k] = sec.HeaderTextDirect[k]
				sec.HeaderInheritedFrom[k] = i
				last[k] = sec.HeaderTextDirect[k]
				lastIdx[k] = i
				continue
			}
			sec.HeaderTextResolved[k] = last[k]
			sec.HeaderInheritedFrom[k] = lastIdx[k]
		}
	}
}

func collectRevisions(node *xnode, doc *Document) {
	for _, kind := range []string{"ins", "del"} {
		for _, n := range descendants(node, kind) {
			doc.Revisions = append(doc.Revisions, Revision{
				Kind:   RevisionKind("w:" + kind),
				ID:     attr(n, "id"),
				Author: attr(n, "author"),
				Date:   attr(n, "date"),
			})
		}
	}
}

func parseNumbering(root *xnode) *Numbering {
	n := &Numbering{
		Instances: map[string]NumberingInstance{},
		Abstract:  map[string]map[int]NumberingLevel{},
	}
	for _, an := range descendants(root, "abstractNum") {
		id := attr(an, "abstractNumId")
		if id == "" {
			continue
		}
		levels := map[int]NumberingLevel{}
		for _, lvl := range children(an, "lvl") {
			ilvl, err := strconv.Atoi(attr(lvl, "ilvl"))
			if err != nil {
				continue
			}
			def := NumberingLevel{Start: 1, Format: attr(child(lvl, "numFmt"), "val"), Text: attr(child(lvl, "lvlText"), "val")}
			if start := child(lvl, "start"); start != nil {
				if v, err := strconv.Atoi(attr(start, "val")); err == nil {
					def.Start = v
				}
			}
			if lgl := child(lvl, "isLgl"); lgl != nil {
				def.IsLgl = true
			}
			if suff := child(lvl, "suff"); suff != nil {
				def.Suff = attr(suff, "val")
			}
			levels[ilvl] = def
		}
		n.Abstract[id] = levels
	}
	for _, num := range descendants(root, "num") {
		id := attr(num, "numId")
		if id == "" {
			continue
		}
		inst := NumberingInstance{AbstractID: attr(child(num, "abstractNumId"), "val"), LevelOverride: map[int]int{}}
		for _, ov := range children(num, "lvlOverride") {
			if ilvl, err := strconv.Atoi(attr(ov, "ilvl")); err == nil {
				if start := child(ov, "startOverride"); start != nil {
					if v, err := strconv.Atoi(attr(start, "val")); err == nil {
						inst.LevelOverride[ilvl] = v
					}
				}
			}
		}
		n.Instances[id] = inst
	}
	return n
}

// paragraphText mirrors python-docx CT_P.text: the direct w:r and w:hyperlink
// children only, in document order.
func paragraphText(p *xnode) string {
	var b strings.Builder
	for _, kid := range p.Kids {
		switch kid.Name.Local {
		case "r":
			writeRunText(&b, kid)
		case "hyperlink":
			for _, r := range kid.Kids {
				if r.Name.Local == "r" {
					writeRunText(&b, r)
				}
			}
		}
	}
	return b.String()
}

// writeRunText mirrors python-docx CT_R.text.
func writeRunText(b *strings.Builder, r *xnode) {
	for _, kid := range r.Kids {
		switch kid.Name.Local {
		case "t":
			b.WriteString(kid.Text)
		case "tab", "ptab":
			b.WriteString("\t")
		case "br":
			if t := attr(kid, "type"); t == "" || t == "textWrapping" {
				b.WriteString("\n")
			}
		case "cr":
			b.WriteString("\n")
		case "noBreakHyphen":
			b.WriteString("-")
		}
	}
}

// ---------------------------------------------------------------------------
// Minimal XML tree with resource limits
// ---------------------------------------------------------------------------

type xnode struct {
	Name  xml.Name
	Attrs []xml.Attr
	Kids  []*xnode
	Text  string
}

func attr(n *xnode, local string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.Attrs {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

func findChild(n *xnode, local string) *xnode {
	if n == nil {
		return nil
	}
	for _, k := range n.Kids {
		if k.Name.Local == local {
			return k
		}
	}
	return nil
}

func child(n *xnode, local string) *xnode { return findChild(n, local) }

func children(n *xnode, local string) []*xnode {
	if n == nil {
		return nil
	}
	var out []*xnode
	for _, k := range n.Kids {
		if k.Name.Local == local {
			out = append(out, k)
		}
	}
	return out
}

// descendants returns every descendant node (excluding n) with the local name,
// in document order.
func descendants(n *xnode, local string) []*xnode {
	var out []*xnode
	var walk func(*xnode)
	walk = func(cur *xnode) {
		for _, k := range cur.Kids {
			if k.Name.Local == local {
				out = append(out, k)
			}
			walk(k)
		}
	}
	if n != nil {
		walk(n)
	}
	return out
}

func parseXMLTree(data []byte, lim Limits) (*xnode, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = true
	// Word parts are UTF-8; keep the decoder lenient about unknown entities
	// the same way lxml is when they are predefined.
	dec.Entity = xml.HTMLEntity

	var root *xnode
	var stack []*xnode
	nodes := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, inputError(CodeUnreadableDx)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			nodes++
			if nodes > lim.MaxXMLNodes {
				return nil, inputError(CodeXMLNodeLimit)
			}
			if len(stack) >= lim.MaxXMLDepth {
				return nil, inputError(CodeXMLDepthLimit)
			}
			n := &xnode{Name: t.Name, Attrs: t.Attr}
			if len(stack) == 0 {
				root = n
			} else {
				parent := stack[len(stack)-1]
				parent.Kids = append(parent.Kids, n)
			}
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].Text += string(t)
			}
		}
	}
	if root == nil {
		return nil, inputError(CodeUnreadableDx)
	}
	return root, nil
}

// String is a debugging aid.
func (d *Document) String() string {
	return fmt.Sprintf("docx{paragraphs:%d tables:%d sections:%d revisions:%d}",
		len(d.Paragraphs), d.Tables, len(d.Sections), len(d.Revisions))
}
