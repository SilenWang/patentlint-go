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
