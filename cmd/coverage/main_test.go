package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SilenWang/patentlint-go/internal/report"
)

// TestOracleCoverageMatchesAuditBaseline is the coverage gate: the oracle's
// emission sites must classify as exactly 341 live / 5 dead / 4 unregistered
// against the frozen 346-key registry. The numbers come from the S1 audit and
// are what S2 acceptance requires; a drift means either the baseline file was
// regenerated from a different wheel or the classification rule changed.
func TestOracleCoverageMatchesAuditBaseline(t *testing.T) {
	root := filepath.Join("..", "..")
	reg, err := report.LoadRegistry()
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "testdata", "coverage", "python_emit_sites.json"))
	if err != nil {
		t.Fatalf("read baseline: %v", err)
	}
	baseline, err := parseBaseline(raw)
	if err != nil {
		t.Fatalf("parse baseline: %v", err)
	}
	live, dead, unregistered := classifyOracle(reg, baseline.Emitted)
	if len(live) != 341 || len(dead) != 5 || len(unregistered) != 4 {
		t.Fatalf("coverage = %d live / %d dead / %d unregistered, want 341 / 5 / 4\ndead: %v\nunregistered: %v",
			len(live), len(dead), len(unregistered), dead, unregistered)
	}
	if baseline.Expected.LiveCount != len(live) || baseline.Expected.DeadCount != len(dead) ||
		baseline.Expected.UnregisteredCount != len(unregistered) {
		t.Fatalf("baseline declares %d/%d/%d but the rule computes %d/%d/%d",
			baseline.Expected.LiveCount, baseline.Expected.DeadCount, baseline.Expected.UnregisteredCount,
			len(live), len(dead), len(unregistered))
	}
	// The Go core may only emit keys the registry knows, plus the four
	// keys the oracle itself emits without registering (S3 runtime union).
	// Any other unregistered key is a port bug.
	knownUnregistered := map[string]bool{}
	for _, key := range unregistered {
		knownUnregistered[key] = true
	}
	if goEmitted, err := scanDir(filepath.Join(root, "internal"), filepath.Join(root, "cmd")); err != nil {
		t.Fatalf("scan Go emit sites: %v", err)
	} else {
		for _, key := range goEmitted {
			if _, ok := reg.Lookup(key); ok {
				continue
			}
			if !knownUnregistered[key] {
				t.Errorf("Go emits unregistered key %q (not in the oracle's unregistered set)", key)
			}
		}
	}
}

// TestS3CoverageAccounting pins the post-audit accounting: the unreachable
// numeralConsistency.amend branches are gone, so the portable Go surface is
// 331 registry-live keys with 15 registered-but-unemitted keys. Of those 15,
// 6 are live in the oracle (not yet ported) and 9 are dead for the same reason
// (the wheel's f-string suffix templates expand to amend/pass variants that no
// call site ever emits). The oracle baseline itself stays 341/5/4.
func TestS3CoverageAccounting(t *testing.T) {
	root := filepath.Join("..", "..")
	reg, err := report.LoadRegistry()
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	goEmitted, err := scanDir(filepath.Join(root, "internal"), filepath.Join(root, "cmd"))
	if err != nil {
		t.Fatalf("scan Go emit sites: %v", err)
	}
	live, dead, _ := split(reg, goEmitted)
	if len(live) != 331 || len(dead) != 15 {
		t.Fatalf("Go surface = %d live / %d unemitted, want 331 / 15\ndead: %v", len(live), len(dead), dead)
	}
	for _, key := range []string{
		"check.cn.spec.numeralConsistency.amend",
		"check.tw.spec.numeralConsistency.amend",
	} {
		for _, emitted := range goEmitted {
			if emitted == key {
				t.Fatalf("Go must not emit the unreachable key %q", key)
			}
		}
	}

	raw, err := os.ReadFile(filepath.Join(root, "testdata", "coverage", "python_emit_sites.json"))
	if err != nil {
		t.Fatalf("read baseline: %v", err)
	}
	baseline, err := parseBaseline(raw)
	if err != nil {
		t.Fatalf("parse baseline: %v", err)
	}
	pyLive, _, _ := classifyOracle(reg, baseline.Emitted)
	missing := notPorted(reg, live, pyLive)
	if len(missing) != 10 {
		t.Fatalf("not-ported = %d, want 10: %v", len(missing), missing)
	}
}
