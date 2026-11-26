package pipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/SilenWang/patentlint-go/internal/docx"
	"github.com/SilenWang/patentlint-go/internal/parser"
	"github.com/SilenWang/patentlint-go/internal/patent"
)

type parserParity struct {
	Fixtures []struct {
		Fixture                 string `json:"fixture"`
		FullTextSHA256          string `json:"full_text_sha256"`
		ParagraphNumberings     []int  `json:"paragraph_numberings"`
		ClaimNumberings         []int  `json:"claim_numberings"`
		MissingEndingParagraphs []int  `json:"missing_ending_paragraphs"`
		ImproperSpecParagraphs  []int  `json:"improper_spec_paragraphs"`
		ImproperSpecPhrases     string `json:"improper_spec_phrases"`
		HasTrackedChanges       bool   `json:"has_tracked_changes"`
		LikelyPatent            bool   `json:"likely_patent"`
		PatentDetectionReason   string `json:"patent_detection_reason"`
		Title                   string `json:"title"`
		ClaimsSection           string `json:"claims_section"`
		AbstractSection         string `json:"abstract_section"`
		DrawingsSection         string `json:"drawings_section"`
		CrossReferenceSection   string `json:"cross_reference_section"`
		BackgroundSection       string `json:"background_section"`
		DetailedDescription     string `json:"detailed_description_section"`
		SummarySection          string `json:"summary_section"`
		SupportTextSHA256       string `json:"support_text_sha256"`
		Claims                  []struct {
			ID                int    `json:"id"`
			Text              string `json:"text"`
			Independent       bool   `json:"independent"`
			MultipleDependent bool   `json:"multiple_dependent"`
			MethodClaim       bool   `json:"method_claim"`
			Dependencies      []int  `json:"dependencies"`
			QuotedReferences  []int  `json:"quoted_references"`
		} `json:"claims"`
		USMismatch             string `json:"us_mismatch"`
		EPCMismatch            string `json:"epc_mismatch"`
		EPCUnsupportedLanguage string `json:"epc_unsupported_language"`
	} `json:"fixtures"`
}

func loadParserParity(t *testing.T) parserParity {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "parser_parity.json"))
	if err != nil {
		t.Fatalf("read parser parity data: %v", err)
	}
	var p parserParity
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("parse parser parity data: %v", err)
	}
	return p
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// TestLoaderAndParserParity pins the loader, section extraction, title
// selection, claim parsing and detector output against the frozen Python
// oracle for all 18 fixtures.
func TestLoaderAndParserParity(t *testing.T) {
	parity := loadParserParity(t)
	fixtureDir := filepath.Join("..", "..", "oracle", "fixtures")
	for _, fx := range parity.Fixtures {
		fx := fx
		t.Run(fx.Fixture, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(fixtureDir, fx.Fixture))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			loaded, err := LoadUS(raw, docx.Limits{})
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			if got := sha256Hex(loaded.FullText); got != fx.FullTextSHA256 {
				t.Errorf("full_text sha256 = %s, want %s", got, fx.FullTextSHA256)
			}
			checkIntSlice(t, "paragraph_numberings", loaded.ParagraphNumberings, fx.ParagraphNumberings)
			checkIntSlice(t, "claim_numberings", loaded.ClaimNumberings, fx.ClaimNumberings)
			checkIntSlice(t, "missing_ending_paragraphs", loaded.MissingEndingParagraphs, fx.MissingEndingParagraphs)
			checkIntSlice(t, "improper_spec_paragraphs", loaded.ImproperSpecParagraphs, fx.ImproperSpecParagraphs)
			if loaded.ImproperSpecPhrases != fx.ImproperSpecPhrases {
				t.Errorf("improper_spec_phrases = %q, want %q", loaded.ImproperSpecPhrases, fx.ImproperSpecPhrases)
			}
			if loaded.HasTrackedChanges != fx.HasTrackedChanges {
				t.Errorf("has_tracked_changes = %v, want %v", loaded.HasTrackedChanges, fx.HasTrackedChanges)
			}

			ft := loaded.FullText
			likely, reason := parser.ClassifyDocument(ft)
			if likely != fx.LikelyPatent {
				t.Errorf("likely_patent = %v, want %v", likely, fx.LikelyPatent)
			}
			if string(reason) != fx.PatentDetectionReason {
				t.Errorf("detection reason = %q, want %q", reason, fx.PatentDetectionReason)
			}
			if got := parser.ExtractTitle(ft); got != fx.Title {
				t.Errorf("title = %q, want %q", got, fx.Title)
			}
			claimsSection := parser.ExtractClaimsSection(ft)
			if claimsSection != fx.ClaimsSection {
				t.Errorf("claims_section = %q, want %q", claimsSection, fx.ClaimsSection)
			}
			checkString(t, "abstract_section", parser.ExtractAbstractSection(ft), fx.AbstractSection)
			checkString(t, "drawings_section", parser.ExtractDescriptionOfDrawingsSection(ft), fx.DrawingsSection)
			checkString(t, "cross_reference_section", parser.ExtractCrossReferenceSection(ft), fx.CrossReferenceSection)
			checkString(t, "background_section", parser.ExtractBackgroundSection(ft), fx.BackgroundSection)
			checkString(t, "detailed_description_section", parser.ExtractDetailedDescriptionSection(ft), fx.DetailedDescription)
			checkString(t, "summary_section", parser.ExtractSummarySection(ft), fx.SummarySection)
			if got := sha256Hex(parser.ExtractSupportText(ft)); got != fx.SupportTextSHA256 {
				t.Errorf("support_text sha256 = %s, want %s", got, fx.SupportTextSHA256)
			}

			claims := parser.ParseClaims(claimsSection)
			if len(claims) != len(fx.Claims) {
				t.Fatalf("claims = %d, want %d", len(claims), len(fx.Claims))
			}
			for i, want := range fx.Claims {
				got := claims[i]
				if got.ID != want.ID || got.Text != want.Text || got.Independent != want.Independent ||
					got.MultipleDependent != want.MultipleDependent || got.MethodClaim != want.MethodClaim {
					t.Errorf("claim %d = %+v, want id=%d text=%q indep=%v multi=%v method=%v",
						i, got, want.ID, want.Text, want.Independent, want.MultipleDependent, want.MethodClaim)
				}
				if !reflect.DeepEqual(got.Dependencies, want.Dependencies) {
					t.Errorf("claim %d dependencies = %v, want %v", i, got.Dependencies, want.Dependencies)
				}
				if !reflect.DeepEqual(got.QuotedReferences, want.QuotedReferences) {
					t.Errorf("claim %d quoted_references = %v, want %v", i, got.QuotedReferences, want.QuotedReferences)
				}
			}

			checkString(t, "us_mismatch", parser.DetectJurisdictionMismatch(ft, "US"), fx.USMismatch)
			checkString(t, "epc_mismatch", parser.DetectJurisdictionMismatch(ft, "EPC"), fx.EPCMismatch)
			checkString(t, "epc_unsupported_language", parser.DetectEPCUnsupportedLanguage(ft), fx.EPCUnsupportedLanguage)
		})
	}
}

func checkIntSlice(t *testing.T, name string, got, want []int) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

func checkString(t *testing.T, name, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %q, want %q", name, got, want)
	}
}

// TestClaimsTypeUnused keeps the patent import meaningful for readers: the
// parity struct is intentionally shape-identical to patent.Claim.
var _ = patent.Claim{}
