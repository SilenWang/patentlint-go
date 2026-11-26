// Package docxspike is the read-only DOCX adapter proven in S1.
//
// It wraps docxgo/v2 and extracts exactly what the PatentLint core will need
// from a document: body paragraphs in order, table rows and cell text, and
// per-section default/first/even page headers. It intentionally exposes the
// places where docxgo/v2 is *not* sufficient, so later stages can implement
// them behind the same interface instead of discovering them mid-port.
package docxspike

import (
	"fmt"

	docx "github.com/mmonterroca/docxgo/v2"
	"github.com/mmonterroca/docxgo/v2/domain"
)

// HeaderKind names a header slot.
type HeaderKind string

const (
	HeaderDefault HeaderKind = "default"
	HeaderFirst   HeaderKind = "first"
	HeaderEven    HeaderKind = "even"
)

// HeaderView is one section's header slot after extraction.
type HeaderView struct {
	Section    int        `json:"section"`
	Kind       HeaderKind `json:"kind"`
	Queried    bool       `json:"queried"`
	Paragraphs int        `json:"paragraphs"`
	Tables     int        `json:"tables"`
	Text       string     `json:"text"`
}

// Capabilities records the docxgo/v2 gaps that S2 must supply itself. The
// values are compile-time facts about the adapter, not runtime probes.
type Capabilities struct {
	// NumberingDefinitions reports whether abstractNum -> level -> start is
	// parsed. docxgo/v2 keeps numbering.xml as an opaque payload and only
	// hydrates paragraph numId/ilvl, so display numbers ("0001") must be
	// computed by a numbering state machine.
	NumberingDefinitions bool `json:"numbering_definitions"`
	// RevisionDetection reports whether w:ins / w:del / w:sdt can be told
	// apart. docxgo/v2 drops them while rebuilding paragraph text; the
	// adapter must read the raw XML parts to detect tracked changes.
	RevisionDetection bool `json:"revision_detection"`
	// ZipLimits reports whether the reader enforces entry count / size /
	// total-size / XML depth. docxgo/v2 reads every part with io.ReadAll and
	// applies no limits.
	ZipLimits bool `json:"zip_limits"`
	// HeaderInheritance reports whether "no headerReference" can be
	// distinguished from "explicitly empty header". docxgo/v2 materializes
	// an empty header in the first case, so the signal is lost.
	HeaderInheritance bool `json:"header_inheritance"`
}

// Report is the adapter's output for one document.
type Report struct {
	Paragraphs   int          `json:"paragraphs"`
	Tables       int          `json:"tables"`
	Sections     int          `json:"sections"`
	BodyTexts    []string     `json:"body_texts"`
	TableCells   []string     `json:"table_cells"`
	Headers      []HeaderView `json:"headers"`
	Capabilities Capabilities `json:"capabilities"`
}

// Extract parses a DOCX byte slice. It never touches the filesystem, which is
// what makes it usable from GOOS=js.
func Extract(data []byte) (*Report, error) {
	doc, err := docx.OpenDocumentFromBytes(data)
	if err != nil {
		return nil, fmt.Errorf("open docx: %w", err)
	}

	rep := &Report{
		BodyTexts:  []string{},
		TableCells: []string{},
		Headers:    []HeaderView{},
		Capabilities: Capabilities{
			NumberingDefinitions: false,
			RevisionDetection:    false,
			ZipLimits:            false,
			HeaderInheritance:    false,
		},
	}

	for _, p := range doc.Paragraphs() {
		rep.BodyTexts = append(rep.BodyTexts, p.Text())
	}
	rep.Paragraphs = len(rep.BodyTexts)

	tables := doc.Tables()
	rep.Tables = len(tables)
	for _, t := range tables {
		for _, row := range t.Rows() {
			for _, cell := range row.Cells() {
				var text string
				for _, cp := range cell.Paragraphs() {
					text += cp.Text()
				}
				rep.TableCells = append(rep.TableCells, text)
			}
		}
	}

	sections := doc.Sections()
	rep.Sections = len(sections)
	kinds := []struct {
		kind domain.HeaderType
		name HeaderKind
	}{
		{domain.HeaderDefault, HeaderDefault},
		{domain.HeaderFirst, HeaderFirst},
		{domain.HeaderEven, HeaderEven},
	}
	for si, sec := range sections {
		for _, k := range kinds {
			view := HeaderView{Section: si, Kind: k.name, Queried: true}
			hdr, err := sec.Header(k.kind)
			if err == nil && hdr != nil {
				paras := hdr.Paragraphs()
				view.Paragraphs = len(paras)
				view.Tables = len(hdr.Tables())
				for _, p := range paras {
					view.Text += p.Text()
				}
			}
			rep.Headers = append(rep.Headers, view)
		}
	}

	return rep, nil
}

// NumberingResolver is the seam for the missing numbering engine. S2 supplies
// an implementation that parses word/numbering.xml (abstractNum -> level ->
// start / lvlText) and renders display numbers such as "0001" and "0109".
type NumberingResolver interface {
	DisplayNumber(paragraphIndex int) (string, error)
}

// RevisionScanner is the seam for tracked-change detection. S2 implements it
// over the raw w:ins / w:del / w:sdt XML because docxgo/v2 discards those
// elements while rebuilding paragraph text.
type RevisionScanner interface {
	HasTrackedChanges(data []byte) (bool, error)
}

// ZipGuard is the seam for container limits (entry count, per-entry size,
// total size, XML depth). It wraps the byte slice before docxgo sees it.
type ZipGuard interface {
	Check(data []byte) error
}
