// Command orderreport recomputes the emission-order baseline from the frozen
// oracle reports and compares it with testdata/order/baseline.json.
//
// Production order is emission order: patentlint never sorts check lists at
// runtime and `sort_key` has no call sites, so the observed key sequence is
// the contract. This command also lists keys that are not in the 346-key
// registry, which must keep their emission slot rather than being reordered.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

type baseline struct {
	RegistryCount int `json:"registry_count"`
	Fixtures      []struct {
		Fixture  string `json:"fixture"`
		Sections map[string]struct {
			Count                   int      `json:"count"`
			SHA256                  string   `json:"sha256"`
			Unregistered            []string `json:"unregistered"`
			RegistryOrderViolations []any    `json:"registry_order_violations"`
		} `json:"sections"`
	} `json:"fixtures"`
}

type registry struct {
	Count   int `json:"count"`
	Entries map[string]struct {
		Bucket int `json:"bucket"`
		Group  int `json:"group"`
		Idx    int `json:"idx"`
	} `json:"entries"`
}

var sections = []string{"specification_checks", "claims_checks", "abstract_checks", "drawings_checks"}

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	baseBytes, err := os.ReadFile(filepath.Join(root, "testdata", "order", "baseline.json"))
	if err != nil {
		fmt.Println("FAIL read baseline:", err)
		os.Exit(2)
	}
	var base baseline
	if err := json.Unmarshal(baseBytes, &base); err != nil {
		fmt.Println("FAIL parse baseline:", err)
		os.Exit(2)
	}

	regBytes, err := os.ReadFile(filepath.Join(root, "oracle", "expected", "check_order.json"))
	if err != nil {
		fmt.Println("FAIL read registry:", err)
		os.Exit(2)
	}
	var reg registry
	if err := json.Unmarshal(regBytes, &reg); err != nil {
		fmt.Println("FAIL parse registry:", err)
		os.Exit(2)
	}

	failures := 0
	totalChecks := 0
	unregSet := map[string]struct{}{}
	violations := 0

	for _, fx := range base.Fixtures {
		path := filepath.Join(root, "oracle", "expected", "fixtures", fx.Fixture+".json")
		raw, err := os.ReadFile(path)
		if err != nil {
			fmt.Println("FAIL read fixture:", err)
			failures++
			continue
		}
		var data map[string]any
		if err := json.Unmarshal(raw, &data); err != nil {
			fmt.Printf("FAIL parse %s: %v\n", fx.Fixture, err)
			failures++
			continue
		}
		for _, sec := range sections {
			items, _ := data[sec].([]any)
			keys := make([]string, 0, len(items))
			for _, it := range items {
				m, _ := it.(map[string]any)
				k, _ := m["message_key"].(string)
				keys = append(keys, k)
			}
			totalChecks += len(keys)
			sum := sha256.Sum256([]byte(joinNl(keys)))
			gotHash := hex.EncodeToString(sum[:])
			want, ok := fx.Sections[sec]
			if !ok {
				fmt.Printf("FAIL %s/%s missing from baseline\n", fx.Fixture, sec)
				failures++
				continue
			}
			if gotHash != want.SHA256 || len(keys) != want.Count {
				fmt.Printf("FAIL %s/%s order changed: count %d→%d hash %s→%s\n",
					fx.Fixture, sec, want.Count, len(keys), want.SHA256[:12], gotHash[:12])
				failures++
			}
			for _, k := range keys {
				if _, ok := reg.Entries[k]; !ok {
					unregSet[k] = struct{}{}
				}
			}
			prev := [3]int{-1, -1, -1}
			first := true
			for _, k := range keys {
				e, ok := reg.Entries[k]
				if !ok {
					continue // unregistered keys keep their slot
				}
				cur := [3]int{e.Bucket, e.Group, e.Idx}
				if !first && less(cur, prev) {
					violations++
				}
				prev, first = cur, false
			}
		}
	}

	unreg := make([]string, 0, len(unregSet))
	for k := range unregSet {
		unreg = append(unreg, k)
	}
	sort.Strings(unreg)

	fmt.Printf("registry: %d keys, baseline registry_count %d\n", reg.Count, base.RegistryCount)
	fmt.Printf("fixtures: %d, checks: %d\n", len(base.Fixtures), totalChecks)
	fmt.Printf("unregistered emission keys: %d\n", len(unreg))
	for _, k := range unreg {
		fmt.Println("  ", k)
	}
	fmt.Printf("registry-order violations: %d\n", violations)

	if failures > 0 || violations > 0 {
		fmt.Printf("RESULT: FAIL (%d fixture mismatches, %d order violations)\n", failures, violations)
		os.Exit(1)
	}
	fmt.Println("RESULT: PASS (emission order matches baseline; unregistered keys keep their slot)")
}

func joinNl(xs []string) string {
	out := ""
	for i, x := range xs {
		if i > 0 {
			out += "\n"
		}
		out += x
	}
	return out
}

func less(a, b [3]int) bool {
	if a[0] != b[0] {
		return a[0] < b[0]
	}
	if a[1] != b[1] {
		return a[1] < b[1]
	}
	return a[2] < b[2]
}
