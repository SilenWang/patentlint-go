// Command oraclecheck verifies that the Go contract still reproduces the
// frozen oracle byte for byte, and that every expected file still matches the
// hash recorded in oracle/MANIFEST.json.
//
// It is the executable form of `pixi run oracle:test`. Exit code 0 means:
//   - every manifest hash matches the file on disk;
//   - the empty ReportData skeleton serializes to reportdata_empty.json;
//   - every frozen fixture report loads into the contract model and
//     re-serializes to identical bytes.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
)

type manifest struct {
	Expected []struct {
		Path   string `json:"path"`
		SHA256 string `json:"sha256"`
	} `json:"expected"`
	// Fixtures are the 18 frozen .docx inputs. Their hashes were recorded in S1
	// but never checked; a regenerated fixture would silently change every
	// derived expectation, so oracle:test verifies them too.
	Fixtures []struct {
		Name   string `json:"name"`
		SHA256 string `json:"sha256"`
		Bytes  int    `json:"bytes"`
	} `json:"fixtures"`
	// RegexMatrix pins the 101,661-case matrix inputs and expectations.
	RegexMatrix struct {
		PatternsFile   string `json:"patterns_file"`
		PatternsSHA256 string `json:"patterns_sha256"`
		ExpectedFile   string `json:"expected_file"`
		ExpectedSHA256 string `json:"expected_sha256"`
		Entries        int    `json:"entries"`
		Inputs         int    `json:"inputs"`
		Modes          int    `json:"modes"`
		Cases          int    `json:"cases"`
	} `json:"regex_matrix"`
}

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	var failures int
	fail := func(format string, args ...any) {
		failures++
		fmt.Printf("FAIL "+format+"\n", args...)
	}

	// 1. Manifest hashes.
	mb, err := os.ReadFile(filepath.Join(root, "oracle", "MANIFEST.json"))
	if err != nil {
		fmt.Println("FAIL read manifest:", err)
		os.Exit(2)
	}
	var mf manifest
	if err := json.Unmarshal(mb, &mf); err != nil {
		fmt.Println("FAIL parse manifest:", err)
		os.Exit(2)
	}
	checked := 0
	for _, e := range mf.Expected {
		b, err := os.ReadFile(filepath.Join(root, e.Path))
		if err != nil {
			fail("read %s: %v", e.Path, err)
			continue
		}
		sum := sha256.Sum256(b)
		got := hex.EncodeToString(sum[:])
		if got != e.SHA256 {
			fail("hash mismatch %s: got %s want %s", e.Path, got, e.SHA256)
			continue
		}
		checked++
	}
	fmt.Printf("manifest: %d/%d expected files match\n", checked, len(mf.Expected))

	// 1b. Fixture inputs (carry-forward from the S1 audit).
	fx := 0
	for _, f := range mf.Fixtures {
		p := filepath.Join(root, "oracle", "fixtures", f.Name)
		b, err := os.ReadFile(p)
		if err != nil {
			fail("read fixture %s: %v", f.Name, err)
			continue
		}
		sum := sha256.Sum256(b)
		if got := hex.EncodeToString(sum[:]); got != f.SHA256 {
			fail("fixture hash mismatch %s: got %s want %s", f.Name, got, f.SHA256)
			continue
		}
		if f.Bytes != 0 && len(b) != f.Bytes {
			fail("fixture size mismatch %s: got %d want %d", f.Name, len(b), f.Bytes)
			continue
		}
		fx++
	}
	fmt.Printf("fixtures: %d/%d input hashes match\n", fx, len(mf.Fixtures))

	// 1c. Regex matrix oracle (patterns + expectations).
	regexOK := 0
	for _, item := range []struct{ file, want, label string }{
		{mf.RegexMatrix.PatternsFile, mf.RegexMatrix.PatternsSHA256, "patterns"},
		{mf.RegexMatrix.ExpectedFile, mf.RegexMatrix.ExpectedSHA256, "expected"},
	} {
		if item.file == "" || item.want == "" {
			fail("regex matrix %s pin missing from manifest", item.label)
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, item.file))
		if err != nil {
			fail("read %s: %v", item.file, err)
			continue
		}
		sum := sha256.Sum256(b)
		if got := hex.EncodeToString(sum[:]); got != item.want {
			fail("regex matrix %s hash mismatch %s: got %s want %s", item.label, item.file, got, item.want)
			continue
		}
		regexOK++
	}
	fmt.Printf("regex matrix: %d/2 oracle hashes match (%d patterns x %d inputs x %d modes = %d cases)\n",
		regexOK, mf.RegexMatrix.Entries, mf.RegexMatrix.Inputs, mf.RegexMatrix.Modes, mf.RegexMatrix.Cases)

	// 2. Empty skeleton.
	empty := &contract.ReportData{
		Jurisdiction:          contract.JurisdictionUS,
		LikelyPatent:          true,
		SpecificationChecks:   []contract.CheckItem{},
		ClaimsChecks:          []contract.CheckItem{},
		AbstractChecks:        []contract.CheckItem{},
		DrawingsChecks:        []contract.CheckItem{},
		ClaimTrees:            []contract.ClaimTreeGroup{},
		AntecedentBasisIssues: []*contract.OrderedMap{},
		UnsupportedTerms:      []contract.UnsupportedTerm{},
	}
	want, err := os.ReadFile(filepath.Join(root, "oracle", "expected", "reportdata_empty.json"))
	if err != nil {
		fmt.Println("FAIL read empty oracle:", err)
		os.Exit(2)
	}
	got := append(empty.Encode(), '\n')
	if string(got) == string(want) {
		fmt.Println("empty skeleton: byte-identical")
	} else {
		fail("empty skeleton differs from oracle")
	}

	// 3. Fixture round-trip.
	paths, _ := filepath.Glob(filepath.Join(root, "oracle", "expected", "fixtures", "*.json"))
	rt := 0
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			fail("read %s: %v", p, err)
			continue
		}
		rd, err := contract.LoadReportData(b)
		if err != nil {
			fail("load %s: %v", p, err)
			continue
		}
		out := append(rd.Encode(), '\n')
		if string(out) != string(b) {
			fail("round-trip mismatch %s", filepath.Base(p))
			continue
		}
		rt++
	}
	fmt.Printf("fixtures: %d/%d round-trip byte-identical\n", rt, len(paths))

	if failures > 0 {
		fmt.Printf("RESULT: FAIL (%d)\n", failures)
		os.Exit(1)
	}
	fmt.Println("RESULT: PASS")
	_ = strings.TrimSpace
}
