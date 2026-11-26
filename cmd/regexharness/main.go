// Command regexharness replays the frozen Python regex expectations against
// dlclark/regexp2 (the engine selected for the Go core) and reports compile
// failures and behavioral differences.
//
// It reads:
//
//	testdata/regex/patterns.json  - {"patterns": [...]}
//	oracle/regex/inputs.json      - 47 probe strings
//	testdata/regex/expected.jsonl - [patternIdx, inputIdx, modeIdx, start, end]
//
// and writes a JSON report to stdout. A non-zero exit means the matrix is not
// clean.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/SilenWang/patentlint-go/internal/regexcompat"

	"github.com/dlclark/regexp2"
)

var modes = []string{"search", "match", "fullmatch"}

type patternEntry struct {
	Pattern string `json:"p"`
	Flags   int    `json:"flags"`
}

type patternFile struct {
	Entries []patternEntry `json:"entries"`
}

type report struct {
	Cases           int           `json:"cases"`
	Patterns        int           `json:"patterns"`
	Inputs          int           `json:"inputs"`
	Modes           int           `json:"modes"`
	CompileFailures int           `json:"compile_failures"`
	Mismatches      int           `json:"mismatches"`
	MismatchSamples []mismatch    `json:"mismatch_samples,omitempty"`
	CompileSamples  []compileFail `json:"compile_failures_sample,omitempty"`
	Shim            bool          `json:"shim"`
}

type mismatch struct {
	PatternIndex int    `json:"pattern_index"`
	InputIndex   int    `json:"input_index"`
	Mode         string `json:"mode"`
	WantStart    int    `json:"want_start"`
	WantEnd      int    `json:"want_end"`
	GotStart     int    `json:"got_start"`
	GotEnd       int    `json:"got_end"`
	Pattern      string `json:"pattern"`
}

type compileFail struct {
	PatternIndex int    `json:"pattern_index"`
	Pattern      string `json:"pattern"`
	Error        string `json:"error"`
}

func main() {
	root := flag.String("root", ".", "repository root")
	shimOn := flag.Bool("shim", true, "apply Python->.NET pattern rewrites")
	maxSamples := flag.Int("samples", 20, "maximum mismatch samples to report")
	flag.Parse()

	entries, err := loadPatterns(filepath.Join(*root, "testdata", "regex", "patterns.json"))
	if err != nil {
		fatal(err)
	}
	inputs, err := loadInputs(filepath.Join(*root, "oracle", "regex", "inputs.json"))
	if err != nil {
		fatal(err)
	}
	expected, err := loadExpected(filepath.Join(*root, "testdata", "regex", "expected.jsonl"))
	if err != nil {
		fatal(err)
	}

	rep := report{Patterns: len(entries), Inputs: len(inputs), Modes: len(modes), Shim: *shimOn}

	compiledSearch := make([]*regexp2.Regexp, len(entries)) // pattern as-is
	compiledMatch := make([]*regexp2.Regexp, len(entries))  // \A(?:pattern)
	compiledFull := make([]*regexp2.Regexp, len(entries))   // \A(?:pattern)\z
	failed := make([]bool, len(entries))
	for i, ent := range entries {
		src := ent.Pattern
		if *shimOn {
			src = regexcompat.Translate(ent.Pattern, ent.Flags&256 != 0)
		}
		opts := optionsFor(ent.Flags)
		var errs []string
		if r, e := regexp2.Compile(src, opts); e != nil {
			errs = append(errs, e.Error())
		} else {
			compiledSearch[i] = r
		}
		if r, e := regexp2.Compile(`\A(?:`+src+`)`, opts); e != nil {
			errs = append(errs, e.Error())
		} else {
			compiledMatch[i] = r
		}
		if r, e := regexp2.Compile(`\A(?:`+src+`)\z`, opts); e != nil {
			errs = append(errs, e.Error())
		} else {
			compiledFull[i] = r
		}
		if len(errs) > 0 {
			failed[i] = true
			rep.CompileFailures++
			if len(rep.CompileSamples) < *maxSamples {
				rep.CompileSamples = append(rep.CompileSamples, compileFail{PatternIndex: i, Pattern: truncate(ent.Pattern, 160), Error: errs[0]})
			}
		}
	}

	// Index expected rows by (pattern, input, mode).
	type want struct{ start, end int }
	wants := make(map[[3]int]want, len(expected))
	for _, row := range expected {
		if len(row) != 5 {
			fatal(fmt.Errorf("bad expected row: %v", row))
		}
		wants[[3]int{row[0], row[1], row[2]}] = want{row[3], row[4]}
	}

	for pi := range entries {
		if failed[pi] {
			continue
		}
		for ii := range inputs {
			for mi := range modes {
				rep.Cases++
				w, ok := wants[[3]int{pi, ii, mi}]
				if !ok {
					fatal(fmt.Errorf("missing expectation for pattern %d input %d mode %d", pi, ii, mi))
				}
				var re *regexp2.Regexp
				switch mi {
				case 0:
					re = compiledSearch[pi]
				case 1:
					re = compiledMatch[pi]
				default:
					re = compiledFull[pi]
				}
				gotStart, gotEnd := -1, -1
				if re != nil {
					m, err := re.FindStringMatch(inputs[ii])
					if err != nil {
						fatal(fmt.Errorf("match error pattern %d: %w", pi, err))
					}
					if m != nil {
						gotStart, gotEnd = m.Index, m.Index+m.Length
					}
				}
				if gotStart != w.start || gotEnd != w.end {
					rep.Mismatches++
					if len(rep.MismatchSamples) < *maxSamples {
						rep.MismatchSamples = append(rep.MismatchSamples, mismatch{
							PatternIndex: pi,
							InputIndex:   ii,
							Mode:         modes[mi],
							WantStart:    w.start,
							WantEnd:      w.end,
							GotStart:     gotStart,
							GotEnd:       gotEnd,
							Pattern:      truncate(entries[pi].Pattern, 160),
						})
					}
				}
			}
		}
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", " ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(rep); err != nil {
		fatal(err)
	}
	if rep.CompileFailures > 0 || rep.Mismatches > 0 {
		os.Exit(1)
	}
}

func loadPatterns(path string) ([]patternEntry, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var pf patternFile
	if err := json.Unmarshal(b, &pf); err != nil {
		return nil, err
	}
	return pf.Entries, nil
}

// optionsFor maps CPython re flags to regexp2 options.
func optionsFor(flags int) regexp2.RegexOptions {
	var o regexp2.RegexOptions = regexp2.None
	if flags&2 != 0 { // re.IGNORECASE
		o |= regexp2.IgnoreCase
	}
	if flags&8 != 0 { // re.MULTILINE
		o |= regexp2.Multiline
	}
	if flags&16 != 0 { // re.DOTALL
		o |= regexp2.Singleline
	}
	if flags&64 != 0 { // re.VERBOSE
		o |= regexp2.IgnorePatternWhitespace
	}
	return o
}

func loadInputs(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []string
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func loadExpected(path string) ([][]int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out [][]int
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var row []int
		if err := json.Unmarshal(line, &row); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, sc.Err()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "regexharness:", err)
	os.Exit(2)
}

var _ = sort.Ints
