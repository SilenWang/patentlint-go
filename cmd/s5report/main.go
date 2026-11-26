// Command s5report produces the S5 full-corpus regression and attribution
// report.
//
// It re-analyses every frozen fixture with the Go core, compares the report
// bytes with the frozen oracle output, attributes any semantic difference
// through internal/reportdiff and the signed-off whitelist, and writes one
// deterministic JSON document. The output contains no timestamps or absolute
// paths, so two runs on the same inputs are byte-identical.
//
//	pixi run s5:regression        # writes docs/evidence/s5/regression.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/analyze"
	"github.com/SilenWang/patentlint-go/internal/pipeline"
	"github.com/SilenWang/patentlint-go/internal/reportdiff"
)

type caseFixture struct {
	Fixture      string `json:"fixture"`
	Jurisdiction string `json:"jurisdiction"`
	Outcome      string `json:"outcome"`
	OutputSHA256 string `json:"output_sha256"`
	CheckItems   int    `json:"check_items"`
	RubricLetter string `json:"rubric_letter"`
	ErrorType    string `json:"error_type"`
}

type caseIndex struct {
	GeneratedWith map[string]string `json:"generated_with"`
	Fixtures      []caseFixture     `json:"fixtures"`
}

type fixtureResult struct {
	Fixture           string   `json:"fixture"`
	Jurisdiction      string   `json:"jurisdiction"`
	GoOutcome         string   `json:"go_outcome"`
	OracleOutcome     string   `json:"oracle_outcome"`
	OutcomeMatches    bool     `json:"outcome_matches"`
	ByteIdentical     *bool    `json:"byte_identical,omitempty"`
	GoSHA256          string   `json:"go_sha256,omitempty"`
	OracleSHA256      string   `json:"oracle_sha256,omitempty"`
	CheckItems        int      `json:"check_items,omitempty"`
	OracleCheckItems  int      `json:"oracle_check_items,omitempty"`
	RubricLetter      string   `json:"rubric_letter,omitempty"`
	OracleRubric      string   `json:"oracle_rubric,omitempty"`
	Differences       int      `json:"differences"`
	Whitelisted       int      `json:"whitelisted"`
	Unclassified      int      `json:"unclassified"`
	UnclassifiedPaths []string `json:"unclassified_paths,omitempty"`
}

type summary struct {
	Total              int `json:"total"`
	Reports            int `json:"reports"`
	ContractErrors     int `json:"contract_errors"`
	ByteIdentical      int `json:"byte_identical_reports"`
	ReportsWithDiffs   int `json:"reports_with_differences"`
	Whitelisted        int `json:"whitelisted_differences"`
	Unclassified       int `json:"unclassified_differences"`
	OutcomeMismatches  int `json:"outcome_mismatches"`
	CheckItemMismatches int `json:"check_item_mismatches"`
}

type whitelistInfo struct {
	Path     string `json:"path"`
	Entries  int    `json:"entries"`
	Signed   int    `json:"signed_entries"`
	Note     string `json:"note"`
}

type document struct {
	Schema    string          `json:"schema"`
	Oracle    map[string]any  `json:"oracle"`
	Whitelist whitelistInfo   `json:"whitelist"`
	Fixtures  []fixtureResult `json:"fixtures"`
	Summary   summary         `json:"summary"`
}

func main() {
	fixturesDir := flag.String("fixtures", "oracle/fixtures", "frozen fixture directory")
	expectedDir := flag.String("expected", "oracle/expected", "frozen oracle directory")
	whitelistPath := flag.String("whitelist", "docs/whitelist.json", "signed-off difference whitelist")
	out := flag.String("out", "", "write the report here instead of stdout")
	flag.Parse()

	indexBody, err := os.ReadFile(filepath.Join(*expectedDir, "case_index.json"))
	if err != nil {
		fail("read case index: %v", err)
	}
	var index caseIndex
	if err := json.Unmarshal(indexBody, &index); err != nil {
		fail("parse case index: %v", err)
	}

	wl, err := reportdiff.LoadWhitelist(*whitelistPath)
	if err != nil {
		fail("load whitelist: %v", err)
	}
	signed := 0
	for _, e := range wl {
		if strings.TrimSpace(e.SignedOffBy) != "" {
			signed++
		}
	}

	doc := document{
		Schema: "s5-regression/1",
		Oracle: map[string]any{
			"case_index":       filepath.ToSlash(filepath.Join(*expectedDir, "case_index.json")),
			"fixtures":         len(index.Fixtures),
			"generated_with":   index.GeneratedWith,
			"reports_expected": countReports(index.Fixtures),
		},
		Whitelist: whitelistInfo{
			Path:    filepath.ToSlash(*whitelistPath),
			Entries: len(wl),
			Signed:  signed,
			Note:    "only entries with signed_off_by absorb a difference; unsigned entries are documentation",
		},
		Fixtures: []fixtureResult{},
	}

	fixtures := append([]caseFixture(nil), index.Fixtures...)
	sort.Slice(fixtures, func(i, j int) bool { return fixtures[i].Fixture < fixtures[j].Fixture })

	for _, cf := range fixtures {
		res := analyseFixture(*fixturesDir, *expectedDir, cf, wl)
		doc.Fixtures = append(doc.Fixtures, res)
		doc.Summary.Total++
		if res.OracleOutcome == "report" {
			doc.Summary.Reports++
		} else {
			doc.Summary.ContractErrors++
		}
		if res.ByteIdentical != nil && *res.ByteIdentical {
			doc.Summary.ByteIdentical++
		}
		if res.Differences > 0 {
			doc.Summary.ReportsWithDiffs++
		}
		doc.Summary.Whitelisted += res.Whitelisted
		doc.Summary.Unclassified += res.Unclassified
		if !res.OutcomeMatches {
			doc.Summary.OutcomeMismatches++
		}
		if res.OracleCheckItems > 0 && res.CheckItems != res.OracleCheckItems {
			doc.Summary.CheckItemMismatches++
		}
	}

	body, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		fail("encode report: %v", err)
	}
	body = append(body, '\n')
	if *out != "" {
		if dir := filepath.Dir(*out); dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				fail("create output dir: %v", err)
			}
		}
		if err := os.WriteFile(*out, body, 0o644); err != nil {
			fail("write %s: %v", *out, err)
		}
		fmt.Fprintf(os.Stderr, "s5report: %d fixtures, %d byte-identical, %d unclassified differences -> %s\n",
			doc.Summary.Total, doc.Summary.ByteIdentical, doc.Summary.Unclassified, *out)
		return
	}
	os.Stdout.Write(body)
}

func analyseFixture(fixturesDir, expectedDir string, cf caseFixture, wl reportdiff.Whitelist) fixtureResult {
	res := fixtureResult{
		Fixture:          cf.Fixture,
		Jurisdiction:     cf.Jurisdiction,
		OracleOutcome:    cf.Outcome,
		OracleCheckItems: cf.CheckItems,
		OracleRubric:     cf.RubricLetter,
	}
	path := filepath.Join(fixturesDir, cf.Fixture)
	raw, err := os.ReadFile(path)
	if err != nil {
		fail("read %s: %v", path, err)
	}
	result, err := analyze.Analyse(cf.Fixture, cf.Jurisdiction, raw)
	if err != nil {
		if _, ok := err.(*pipeline.CycleErrorWrapper); ok {
			res.GoOutcome = "recursion_error"
			res.OutcomeMatches = cf.Outcome == "recursion_error"
			return res
		}
		res.GoOutcome = "error"
		fail("%s: unexpected error: %v", cf.Fixture, err)
	}
	body, err := analyze.EncodeReport(result)
	if err != nil {
		fail("%s: encode: %v", cf.Fixture, err)
	}
	res.GoOutcome = "report"
	res.OutcomeMatches = cf.Outcome == "report"

	stem := strings.TrimSuffix(cf.Fixture, filepath.Ext(cf.Fixture))
	oracleBody, err := os.ReadFile(filepath.Join(expectedDir, "fixtures", stem+".json"))
	if err != nil {
		fail("%s: read oracle report: %v", cf.Fixture, err)
	}
	res.OracleSHA256 = cf.OutputSHA256
	identical, err := reportdiff.Compare(body, oracleBody, wl)
	if err != nil {
		fail("%s: compare: %v", cf.Fixture, err)
	}
	byteIdentical := identical.LeftSHA256 == identical.RightSHA256
	res.ByteIdentical = &byteIdentical
	res.GoSHA256 = identical.LeftSHA256
	res.Differences = len(identical.Differences)
	res.Whitelisted = len(identical.Whitelisted)
	res.Unclassified = len(identical.Unclassified)
	for _, d := range identical.Unclassified {
		res.UnclassifiedPaths = append(res.UnclassifiedPaths, d.Path)
	}
	var parsed struct {
		SpecificationChecks []any `json:"specification_checks"`
		ClaimsChecks        []any `json:"claims_checks"`
		AbstractChecks      []any `json:"abstract_checks"`
		DrawingsChecks      []any `json:"drawings_checks"`
		RubricGrade         struct {
			Letter string `json:"letter"`
		} `json:"rubric_grade"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		fail("%s: parse own report: %v", cf.Fixture, err)
	}
	res.CheckItems = len(parsed.SpecificationChecks) + len(parsed.ClaimsChecks) +
		len(parsed.AbstractChecks) + len(parsed.DrawingsChecks)
	res.RubricLetter = parsed.RubricGrade.Letter
	return res
}

func countReports(fixtures []caseFixture) int {
	n := 0
	for _, f := range fixtures {
		if f.Outcome == "report" {
			n++
		}
	}
	return n
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "s5report: "+format+"\n", args...)
	os.Exit(1)
}
