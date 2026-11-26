// Command unicodereport prints the Go-side Unicode baseline that the oracle
// must match. It scans every code point and counts the characters accepted by
// the predicates Python's `re` uses, then hashes the sorted code point lists.
//
// The Python counterpart is oracle/regex/unicode_baseline.py; scripts/
// unicode-report.sh diffs the two.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"unicode"
)

type report struct {
	GoVersion      string            `json:"go_version"`
	UnicodeVersion string            `json:"unicode_version"`
	GoRuntime      string            `json:"go_runtime"`
	Counts         map[string]int    `json:"counts"`
	Hashes         map[string]string `json:"hashes"`
}

func hashInts(xs []int) string {
	h := sha256.New()
	for _, x := range xs {
		var b [4]byte
		b[0] = byte(x >> 24)
		b[1] = byte(x >> 16)
		b[2] = byte(x >> 8)
		b[3] = byte(x)
		h.Write(b[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// pythonSpace is the exact set CPython's re \s accepts under UCD 15.
var pythonSpace = []rune{
	'\t', '\n', '\v', '\f', '\r', ' ', 0x1c, 0x1d, 0x1e, 0x1f,
	0x85, 0xa0, 0x1680,
	0x2000, 0x2001, 0x2002, 0x2003, 0x2004, 0x2005, 0x2006, 0x2007, 0x2008, 0x2009, 0x200a,
	0x2028, 0x2029, 0x202f, 0x205f, 0x3000,
}

func isPythonSpace(r rune) bool {
	for _, s := range pythonSpace {
		if r == s {
			return true
		}
	}
	return false
}

func main() {
	var word, digit, letter, number, space []int
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if r >= 0xD800 && r <= 0xDFFF {
			continue // surrogates are not characters
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' {
			word = append(word, int(r))
		}
		if unicode.Is(unicode.Nd, r) {
			digit = append(digit, int(r))
		}
		if unicode.IsLetter(r) {
			letter = append(letter, int(r))
		}
		if unicode.IsNumber(r) {
			number = append(number, int(r))
		}
		if isPythonSpace(r) {
			space = append(space, int(r))
		}
	}
	rep := report{
		GoVersion:      runtime.Version(),
		UnicodeVersion: unicode.Version,
		GoRuntime:      runtime.GOOS + "/" + runtime.GOARCH,
		Counts: map[string]int{
			"word":     len(word),
			"digit":    len(digit),
			"letter":   len(letter),
			"number":   len(number),
			"space":    len(space),
			"rune_max": unicode.MaxRune,
		},
		Hashes: map[string]string{
			"word":   hashInts(word),
			"digit":  hashInts(digit),
			"letter": hashInts(letter),
			"number": hashInts(number),
			"space":  hashInts(space),
		},
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", " ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(rep); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
