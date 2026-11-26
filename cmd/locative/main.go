// Command locative regenerates the off-corpus locative/verb matrix evidence.
//
//	pixi run s5:locative        # writes docs/evidence/s5/locative-matrix.json
//
// The output is deterministic: same inputs, same bytes.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/SilenWang/patentlint-go/internal/locativematrix"
)

type document struct {
	Schema      string             `json:"schema"`
	Description string             `json:"description"`
	Shape       map[string]any     `json:"shape"`
	Summary     map[string]int     `json:"summary"`
	Cases       []locativematrix.Result `json:"cases"`
}

func main() {
	out := flag.String("out", "", "write the matrix here instead of stdout")
	flag.Parse()

	results := locativematrix.Run()
	summary := locativematrix.Summary(results)
	doc := document{
		Schema: "s5-locative-matrix/1",
		Description: "Off-corpus locative/verb matrix: 6 nouns x 10 verbs x CN/TW. " +
			"wei_residual means the emitted display term ends with the single character 位; " +
			"verb_residual means a verb fragment (for example 耦接 or 係) stuck to the noun; " +
			"clean means the term is the bare noun. Only the display form is compared here; " +
			"finding counts per case are in the case records.",
		Shape: map[string]any{
			"nouns_per_jurisdiction": 6,
			"verbs_per_jurisdiction": 10,
			"jurisdictions":          []string{"CN", "TW"},
			"cases":                  len(results),
			"note": "This is the S3 audit's matrix shape, not the S3 sentence set; see docs/known-differences.md KD-001.",
		},
		Summary: summary,
		Cases:   results,
	}
	body, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		fail("encode: %v", err)
	}
	body = append(body, '\n')
	if *out != "" {
		if dir := filepath.Dir(*out); dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				fail("mkdir: %v", err)
			}
		}
		if err := os.WriteFile(*out, body, 0o644); err != nil {
			fail("write %s: %v", *out, err)
		}
		fmt.Fprintf(os.Stderr, "locative: %d cases, %d wei_residual, %d verb_residual -> %s\n",
			summary["total"], summary[locativematrix.ClassWeiResidual], summary[locativematrix.ClassVerbResidual], *out)
		return
	}
	os.Stdout.Write(body)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "locative: "+format+"\n", args...)
	os.Exit(1)
}
