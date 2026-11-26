// Command reportdiff attributes the difference between two normalized
// ReportData documents.
//
// It is the command-line twin of the browser dual-run view and the harness the
// JavaScript comparator (`web/lib/reportdiff.js`) is checked against:
//
//	go run ./cmd/reportdiff -left a.json -right b.json -whitelist docs/whitelist.json
//
// Exit status: 0 when identical or every difference is whitelisted, 4 when an
// unclassified difference remains, 2 on usage/IO errors. The JSON goes to
// stdout (or -out), so callers can diff the two implementations' paths.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/SilenWang/patentlint-go/internal/reportdiff"
)

func main() {
	leftPath := flag.String("left", "", "Go/WASM report JSON")
	rightPath := flag.String("right", "", "Python report JSON")
	whitelistPath := flag.String("whitelist", "docs/whitelist.json", "signed-off whitelist")
	out := flag.String("out", "", "write the result here instead of stdout")
	flag.Parse()
	if *leftPath == "" || *rightPath == "" {
		fmt.Fprintln(os.Stderr, "usage: reportdiff -left <go.json> -right <python.json> [-whitelist docs/whitelist.json]")
		os.Exit(2)
	}
	left, err := os.ReadFile(*leftPath)
	if err != nil {
		fail("read left: %v", err)
	}
	right, err := os.ReadFile(*rightPath)
	if err != nil {
		fail("read right: %v", err)
	}
	wl, err := reportdiff.LoadWhitelist(*whitelistPath)
	if err != nil {
		fail("load whitelist: %v", err)
	}
	res, err := reportdiff.Compare(left, right, wl)
	if err != nil {
		fail("compare: %v", err)
	}
	body, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		fail("encode: %v", err)
	}
	body = append(body, '\n')
	if *out != "" {
		if err := os.WriteFile(*out, body, 0o644); err != nil {
			fail("write %s: %v", *out, err)
		}
	} else {
		os.Stdout.Write(body)
	}
	if len(res.Unclassified) > 0 {
		os.Exit(4)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "reportdiff: "+format+"\n", args...)
	os.Exit(2)
}
