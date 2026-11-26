package pipeline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/SilenWang/patentlint-go/internal/docx"
	"github.com/SilenWang/patentlint-go/internal/parser"
)

// cnTwParity mirrors tools/dump_cn_tw_parity.py output (derived facts from the
// frozen wheel). Only the parser-level fields are asserted here; the rule
// layer has its own per-check parity test.

type cnTwParity struct {
	Fixtures []struct {
		Fixture      string          `json:"fixture"`
		Jurisdiction string          `json:"jurisdiction"`
		Loader       json.RawMessage `json:"loader"`
		Detection    struct {
			LikelyPatent bool   `json:"likely_patent"`
			Reason       string `json:"reason"`
		} `json:"detection"`
		Document json.RawMessage `json:"document"`
	} `json:"fixtures"`
}

type cnLoaderParity struct {
	Sections []struct {
		HeaderText string   `json:"header_text"`
		Paragraphs []string `json:"paragraphs"`
		NumprFlags []bool   `json:"numpr_flags"`
	} `json:"sections"`
	HasTrackedChanges bool `json:"has_tracked_changes"`
}

type cnDocumentParity struct {
	PatentType              string            `json:"patent_type"`
	Title                   string            `json:"title"`
	TechnicalField          []string          `json:"technical_field"`
	Background              []string          `json:"background"`
	Summary                 []string          `json:"summary"`
	DrawingsDescription     []string          `json:"drawings_description"`
	DetailedDescription     []string          `json:"detailed_description"`
	Claims                  []claimParity     `json:"claims"`
	AbstractText            string            `json:"abstract_text"`
	AbstractCharCount       int               `json:"abstract_char_count"`
	ParagraphNumbers        []int             `json:"paragraph_numbers"`
	FigureCount             int               `json:"figure_count"`
	FigureRefs              []string          `json:"figure_refs"`
	HasParagraphNumbering   bool              `json:"has_paragraph_numbering"`
	SectionSourceStrategies map[string]string `json:"section_source_strategies"`
	SectionOrder            []string          `json:"section_order"`
}

type claimParity struct {
	ID                int    `json:"id"`
	Text              string `json:"text"`
	Independent       bool   `json:"independent"`
	MultipleDependent bool   `json:"multiple_dependent"`
	MethodClaim       bool   `json:"method_claim"`
	Dependencies      []int  `json:"dependencies"`
	QuotedReferences  []int  `json:"quoted_references"`
}

func loadCNTWParity(t *testing.T) cnTwParity {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "cn_tw_parity.json"))
	if err != nil {
		t.Fatalf("read cn/tw parity data: %v", err)
	}
	var p cnTwParity
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("parse cn/tw parity data: %v", err)
	}
	return p
}

func eqJSON(t *testing.T, label string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s mismatch\n got: %#v\nwant: %#v", label, got, want)
	}
}

func TestCNLoaderAndParserParity(t *testing.T) {
	parity := loadCNTWParity(t)
	fixtureDir := filepath.Join("..", "..", "oracle", "fixtures")
	for _, fx := range parity.Fixtures {
		if fx.Jurisdiction != "CN" {
			continue
		}
		fx := fx
		t.Run(fx.Fixture, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(fixtureDir, fx.Fixture))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			var wantLoader cnLoaderParity
			if err := json.Unmarshal(fx.Loader, &wantLoader); err != nil {
				t.Fatalf("parse loader parity: %v", err)
			}
			var wantDoc cnDocumentParity
			if err := json.Unmarshal(fx.Document, &wantDoc); err != nil {
				t.Fatalf("parse document parity: %v", err)
			}

			loaded, err := parser.LoadCN(raw, docx.Limits{})
			if err != nil {
				t.Fatalf("LoadCN: %v", err)
			}
			eqJSON(t, "has_tracked_changes", loaded.HasTrackedChanges, wantLoader.HasTrackedChanges)
			if len(loaded.Sections) != len(wantLoader.Sections) {
				t.Fatalf("section count: got %d want %d", len(loaded.Sections), len(wantLoader.Sections))
			}
			for i, want := range wantLoader.Sections {
				got := loaded.Sections[i]
				eqJSON(t, "section.header_text", got.HeaderText, want.HeaderText)
				eqJSON(t, "section.paragraphs", got.Paragraphs, want.Paragraphs)
				eqJSON(t, "section.numpr_flags", got.NumprFlags, want.NumprFlags)
			}

			allParas := loaded.AllCNParagraphs()
			likely, reason := parser.ClassifyDocumentCN(allParas)
			eqJSON(t, "likely_patent", likely, fx.Detection.LikelyPatent)
			eqJSON(t, "detection_reason", string(reason), fx.Detection.Reason)

			doc := parser.ExtractCNSections(loaded.Sections)
			eqJSON(t, "patent_type", string(doc.PatentType), wantDoc.PatentType)
			eqJSON(t, "title", doc.Title, wantDoc.Title)
			eqJSON(t, "technical_field", doc.TechnicalField, wantDoc.TechnicalField)
			eqJSON(t, "background", doc.Background, wantDoc.Background)
			eqJSON(t, "summary", doc.Summary, wantDoc.Summary)
			eqJSON(t, "drawings_description", doc.DrawingsDescription, wantDoc.DrawingsDescription)
			eqJSON(t, "detailed_description", doc.DetailedDescription, wantDoc.DetailedDescription)
			eqJSON(t, "abstract_text", doc.AbstractText, wantDoc.AbstractText)
			eqJSON(t, "abstract_char_count", doc.AbstractCharCount, wantDoc.AbstractCharCount)
			eqJSON(t, "paragraph_numbers", doc.ParagraphNumbers, wantDoc.ParagraphNumbers)
			eqJSON(t, "figure_count", doc.FigureCount, wantDoc.FigureCount)
			eqJSON(t, "figure_refs", doc.FigureRefs, wantDoc.FigureRefs)
			eqJSON(t, "has_paragraph_numbering", doc.HasParagraphNumbering, wantDoc.HasParagraphNumbering)
			eqJSON(t, "section_source_strategies", doc.SectionSourceStrategies, wantDoc.SectionSourceStrategies)
			eqJSON(t, "section_order", doc.SectionOrder, wantDoc.SectionOrder)

			if len(doc.Claims) != len(wantDoc.Claims) {
				t.Fatalf("claim count: got %d want %d", len(doc.Claims), len(wantDoc.Claims))
			}
			for i, want := range wantDoc.Claims {
				got := doc.Claims[i]
				eqJSON(t, "claim.id", got.ID, want.ID)
				eqJSON(t, "claim.text", got.Text, want.Text)
				eqJSON(t, "claim.independent", got.Independent, want.Independent)
				eqJSON(t, "claim.multiple_dependent", got.MultipleDependent, want.MultipleDependent)
				eqJSON(t, "claim.method_claim", got.MethodClaim, want.MethodClaim)
				eqJSON(t, "claim.dependencies", got.Dependencies, want.Dependencies)
				eqJSON(t, "claim.quoted_references", got.QuotedReferences, want.QuotedReferences)
			}
		})
	}
}

type twLoaderParity struct {
	Paragraphs           []string  `json:"paragraphs"`
	ParagraphWordNumbers []*string `json:"paragraph_word_numbers"`
	HasTrackedChanges    bool      `json:"has_tracked_changes"`
}

type twDocumentParity struct {
	PatentType                            string         `json:"patent_type"`
	Title                                 string         `json:"title"`
	TechnicalField                        []string       `json:"technical_field"`
	PriorArt                              []string       `json:"prior_art"`
	Disclosure                            []string       `json:"disclosure"`
	DrawingsDescription                   []string       `json:"drawings_description"`
	Embodiment                            []string       `json:"embodiment"`
	SymbolTable                           []symbolParity `json:"symbol_table"`
	Claims                                []claimParity  `json:"claims"`
	AbstractText                          string         `json:"abstract_text"`
	AbstractCharCount                     int            `json:"abstract_char_count"`
	RepresentativeDrawing                 *string        `json:"representative_drawing"`
	RepresentativeDrawingSymbols          []symbolParity `json:"representative_drawing_symbols"`
	FigureRefs                            []string       `json:"figure_refs"`
	ParagraphNumbers                      []string       `json:"paragraph_numbers"`
	HasParagraphNumbering                 bool           `json:"has_paragraph_numbering"`
	BodyParagraphWordNumbers              []*string      `json:"body_paragraph_word_numbers"`
	SectionOrder                          []string       `json:"section_order"`
	BracketlessSectionHeaders             []string       `json:"bracketless_section_headers"`
	AbstractHeaderSeen                    bool           `json:"abstract_header_seen"`
	ClaimsHeaderSeen                      bool           `json:"claims_header_seen"`
	ClaimsSectionParagraphCount           int            `json:"claims_section_paragraph_count"`
	ClaimsFirstParagraphStartsWithBracket bool           `json:"claims_first_paragraph_starts_with_bracket"`
	UnknownBracketHeadersInClaims         int            `json:"unknown_bracket_headers_in_claims"`
	InputFormat                           string         `json:"input_format"`
}

type symbolParity struct {
	Numeral string `json:"numeral"`
	Name    string `json:"name"`
}

func TestTWLoaderAndParserParity(t *testing.T) {
	parity := loadCNTWParity(t)
	fixtureDir := filepath.Join("..", "..", "oracle", "fixtures")
	for _, fx := range parity.Fixtures {
		if fx.Jurisdiction != "TW" {
			continue
		}
		fx := fx
		t.Run(fx.Fixture, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(fixtureDir, fx.Fixture))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			var wantLoader twLoaderParity
			if err := json.Unmarshal(fx.Loader, &wantLoader); err != nil {
				t.Fatalf("parse loader parity: %v", err)
			}
			var wantDoc twDocumentParity
			if err := json.Unmarshal(fx.Document, &wantDoc); err != nil {
				t.Fatalf("parse document parity: %v", err)
			}

			loaded, err := parser.LoadTW(raw, docx.Limits{})
			if err != nil {
				t.Fatalf("LoadTW: %v", err)
			}
			eqJSON(t, "paragraphs", loaded.Paragraphs, wantLoader.Paragraphs)
			eqJSON(t, "has_tracked_changes", loaded.HasTrackedChanges, wantLoader.HasTrackedChanges)
			gotW := make([]*string, len(loaded.ParagraphWordNumbers))
			for i := range loaded.ParagraphWordNumbers {
				if i < len(loaded.ParagraphHasWordNumbers) && loaded.ParagraphHasWordNumbers[i] {
					v := loaded.ParagraphWordNumbers[i]
					gotW[i] = &v
				}
			}
			eqJSON(t, "paragraph_word_numbers", gotW, wantLoader.ParagraphWordNumbers)

			likely, reason := parser.ClassifyDocumentTW(loaded.Paragraphs)
			eqJSON(t, "likely_patent", likely, fx.Detection.LikelyPatent)
			eqJSON(t, "detection_reason", string(reason), fx.Detection.Reason)

			doc := parser.ExtractTWSections(loaded.Paragraphs, loaded.ParagraphWordNumbers, loaded.ParagraphHasWordNumbers)
			eqJSON(t, "patent_type", string(doc.PatentType), wantDoc.PatentType)
			eqJSON(t, "title", doc.Title, wantDoc.Title)
			eqJSON(t, "technical_field", doc.TechnicalField, wantDoc.TechnicalField)
			eqJSON(t, "prior_art", doc.PriorArt, wantDoc.PriorArt)
			eqJSON(t, "disclosure", doc.Disclosure, wantDoc.Disclosure)
			eqJSON(t, "drawings_description", doc.DrawingsDescription, wantDoc.DrawingsDescription)
			eqJSON(t, "embodiment", doc.Embodiment, wantDoc.Embodiment)
			eqJSON(t, "abstract_text", doc.AbstractText, wantDoc.AbstractText)
			eqJSON(t, "abstract_char_count", doc.AbstractCharCount, wantDoc.AbstractCharCount)
			eqJSON(t, "figure_refs", doc.FigureRefs, wantDoc.FigureRefs)
			eqJSON(t, "paragraph_numbers", doc.ParagraphNumbers, wantDoc.ParagraphNumbers)
			eqJSON(t, "has_paragraph_numbering", doc.HasParagraphNumbering, wantDoc.HasParagraphNumbering)
			eqJSON(t, "section_order", doc.SectionOrder, wantDoc.SectionOrder)
			eqJSON(t, "bracketless_section_headers", doc.BracketlessSectionHeaders, wantDoc.BracketlessSectionHeaders)
			eqJSON(t, "abstract_header_seen", doc.AbstractHeaderSeen, wantDoc.AbstractHeaderSeen)
			eqJSON(t, "claims_header_seen", doc.ClaimsHeaderSeen, wantDoc.ClaimsHeaderSeen)
			eqJSON(t, "claims_section_paragraph_count", doc.ClaimsSectionParagraphCount, wantDoc.ClaimsSectionParagraphCount)
			eqJSON(t, "claims_first_paragraph_starts_with_bracket", doc.ClaimsFirstParagraphStartsWithBracket, wantDoc.ClaimsFirstParagraphStartsWithBracket)
			eqJSON(t, "unknown_bracket_headers_in_claims", doc.UnknownBracketHeadersInClaims, wantDoc.UnknownBracketHeadersInClaims)
			eqJSON(t, "representative_drawing", doc.RepresentativeDrawing, wantDoc.RepresentativeDrawing)

			gotSymbols := make([]symbolParity, len(doc.SymbolTable))
			for i, s := range doc.SymbolTable {
				gotSymbols[i] = symbolParity{s.Numeral, s.Name}
			}
			eqJSON(t, "symbol_table", gotSymbols, wantDoc.SymbolTable)
			gotRepSymbols := make([]symbolParity, len(doc.RepresentativeDrawingSymbols))
			for i, s := range doc.RepresentativeDrawingSymbols {
				gotRepSymbols[i] = symbolParity{s.Numeral, s.Name}
			}
			eqJSON(t, "representative_drawing_symbols", gotRepSymbols, wantDoc.RepresentativeDrawingSymbols)

			gotBodyNums := make([]*string, len(doc.BodyParagraphWordNumbers))
			for i := range doc.BodyParagraphWordNumbers {
				if i < len(doc.BodyParagraphWordNumberSet) && doc.BodyParagraphWordNumberSet[i] {
					v := doc.BodyParagraphWordNumbers[i]
					gotBodyNums[i] = &v
				}
			}
			eqJSON(t, "body_paragraph_word_numbers", gotBodyNums, wantDoc.BodyParagraphWordNumbers)

			if len(doc.Claims) != len(wantDoc.Claims) {
				t.Fatalf("claim count: got %d want %d", len(doc.Claims), len(wantDoc.Claims))
			}
			for i, want := range wantDoc.Claims {
				got := doc.Claims[i]
				eqJSON(t, "claim", claimParity{
					ID: got.ID, Text: got.Text, Independent: got.Independent,
					MultipleDependent: got.MultipleDependent, MethodClaim: got.MethodClaim,
					Dependencies: got.Dependencies, QuotedReferences: got.QuotedReferences,
				}, want)
			}
		})
	}
}
