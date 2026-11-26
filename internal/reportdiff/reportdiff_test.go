package reportdiff

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIdenticalDocuments(t *testing.T) {
	doc := []byte(`{"grade":"A","checks":[{"id":1,"status":"pass"}]}` + "\n")
	res, err := Compare(doc, doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Identical || len(res.Differences) != 0 {
		t.Fatalf("identical docs reported diff: %+v", res)
	}
	if res.LeftSHA256 != res.RightSHA256 || len(res.LeftSHA256) != 64 {
		t.Fatalf("sha mismatch: %+v", res)
	}
}

func TestChangedPathIsAttributed(t *testing.T) {
	left := []byte(`{"grade":"A","checks":[{"id":1,"status":"pass","message":"ok"}],"meta":{"score":1.5}}`)
	right := []byte(`{"grade":"A","checks":[{"id":1,"status":"verify","message":"ok"}],"meta":{"score":1.5}}`)
	res, err := Compare(left, right, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Identical {
		t.Fatal("expected a difference")
	}
	if len(res.Differences) != 1 || res.Differences[0].Path != "checks[0].status" || res.Differences[0].Kind != KindChanged {
		t.Fatalf("unexpected diff: %+v", res.Differences)
	}
	if len(res.Unclassified) != 1 {
		t.Fatalf("unclassified = %d, want 1", len(res.Unclassified))
	}
}

func TestAddedAndRemovedPaths(t *testing.T) {
	left := []byte(`{"checks":[{"id":1},{"id":2}],"extra":true}`)
	right := []byte(`{"checks":[{"id":1}]}`)
	res, err := Compare(left, right, nil)
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]Kind{}
	for _, d := range res.Differences {
		paths[d.Path] = d.Kind
	}
	if paths["extra"] != KindRemoved {
		t.Errorf("extra: %v", paths["extra"])
	}
	if paths["checks[1]"] != KindRemoved {
		t.Errorf("checks[1]: %v", paths["checks[1]"])
	}
}

func TestScalarSpellingIsADifference(t *testing.T) {
	// 1e16 and 1e+16 decode to the same float; json.Number keeps the spelling
	// so a pydantic-version regression cannot hide behind float equality.
	left := []byte(`{"n":1e16}`)
	right := []byte(`{"n":1e+16}`)
	res, err := Compare(left, right, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Differences) != 1 || res.Differences[0].Path != "n" {
		t.Fatalf("expected a spelling difference, got %+v", res.Differences)
	}
}

func TestWhitelistRequiresSignature(t *testing.T) {
	left := []byte(`{"checks":[{"status":"verify"}]}`)
	right := []byte(`{"checks":[{"status":"pass"}]}`)
	unsigned := Whitelist{{Path: "checks[*].status", Kind: "changed", Reason: "known", Ticket: "SIL-1027"}}
	res, err := Compare(left, right, unsigned)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Whitelisted) != 0 || len(res.Unclassified) != 1 {
		t.Fatalf("unsigned entry absorbed a diff: %+v", res)
	}

	signed := Whitelist{{Path: "checks[*].status", Kind: "changed", Reason: "known", Ticket: "SIL-1027", SignedOffBy: "Sylens Wong"}}
	res, err = Compare(left, right, signed)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Whitelisted) != 1 || len(res.Unclassified) != 0 {
		t.Fatalf("signed entry did not absorb the diff: %+v", res)
	}
}

func TestMatchPathWildcards(t *testing.T) {
	cases := []struct {
		pattern, path string
		want          bool
	}{
		{"checks[*].status", "checks[3].status", true},
		{"checks[*].status", "checks[3].message", false},
		{"checks[*].status", "checks.status", false},
		{"meta.*.score", "meta.rubric.score", true},
		{"meta.*.score", "meta.score", false},
		{"rubric.**", "rubric.sections[2].letter", true},
		{"rubric.**", "checks[0].status", false},
		{"$", "$", true},
		{"", "anything", false},
	}
	for _, tc := range cases {
		if got := matchPath(tc.pattern, tc.path); got != tc.want {
			t.Errorf("matchPath(%q, %q) = %v, want %v", tc.pattern, tc.path, got, tc.want)
		}
	}
}

func TestFrozenReportsCompareClean(t *testing.T) {
	dir := filepath.Join("..", "..", "oracle", "expected", "fixtures")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		res, err := Compare(body, body, nil)
		if err != nil {
			t.Fatalf("%s: %v", e.Name(), err)
		}
		if !res.Identical || len(res.Differences) != 0 {
			t.Errorf("%s: self-comparison reported %d differences", e.Name(), len(res.Differences))
		}
		n++
	}
	if n == 0 {
		t.Fatal("no frozen reports found")
	}
	t.Logf("self-compared %d frozen reports: 0 differences", n)
}
