// Command coverage reports the check-emission coverage of the Go core against
// the frozen 346-key registry (oracle/expected/check_order.json).
//
// Coverage has three sets, and the oracle's S1 audit recorded all three:
//
//	live        registered keys the implementation can emit
//	dead        registered keys nothing emits (the registry has drifted)
//	unregistered emitted keys the registry does not know (the registry drifted)
//
// The Go sets come from a source scan of the emit sites (message_key literals
// handed to NewCheck) plus the corpus: every key actually emitted while
// analysing the fixtures. The Python baseline in
// testdata/coverage/python_emit_sites.json is scanned the same way from the
// frozen wheel, so the two numbers are comparable and the remaining port is
// visible rather than asserted.
//
// Usage:
//
//	go run ./cmd/coverage [-json] [repo-root]
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/report"
)

type baseline struct {
	RegistryCount int      `json:"registry_count"`
	Emitted       []string `json:"emitted"`
	Source        string   `json:"source"`
	Expected      struct {
		LiveCount         int      `json:"live_count"`
		DeadCount         int      `json:"dead_count"`
		UnregisteredCount int      `json:"unregistered_count"`
		Dead              []string `json:"dead"`
		Unregistered      []string `json:"unregistered"`
	} `json:"expected"`
}

// statusSuffixes are the plain status words the oracle emits as the last key
// segment. A family that emits through any OTHER segment (`...orphanedBrief
// .amend`) is "sub-topic emitted" and its generic entries count as live.
var statusSuffixes = map[string]bool{"pass": true, "verify": true, "amend": true}

// classifyOracle returns (live, dead, unregistered) for the oracle emit sites,
// using the same emission-family rule as tools/coverage_python.py: a registered
// key is live when an emitted key is the same key, extends it with a status
// suffix, or its family emits through SUB-TOPIC keys.
func classifyOracle(reg *report.Registry, emitted []string) (live, dead, unregistered []string) {
	emittedSet := map[string]bool{}
	for _, k := range emitted {
		emittedSet[k] = true
	}
	live, dead, unregistered = []string{}, []string{}, []string{}
	for _, key := range sortedKeys(reg) {
		parent := key
		if idx := strings.LastIndex(key, "."); idx >= 0 {
			parent = key[:idx]
		}
		if emittedSet[key] || anyHasPrefix(emitted, key+".") || familyEmitsSubtopic(emitted, parent) {
			live = append(live, key)
			continue
		}
		dead = append(dead, key)
	}
	for _, k := range emitted {
		if _, ok := reg.Lookup(k); !ok {
			unregistered = append(unregistered, k)
		}
	}
	sort.Strings(dead)
	sort.Strings(unregistered)
	unregistered = dedupe(unregistered)
	return live, dead, unregistered
}

func anyHasPrefix(values []string, prefix string) bool {
	for _, v := range values {
		if strings.HasPrefix(v, prefix) {
			return true
		}
	}
	return false
}

// familyEmitsSubtopic reports whether the family `parent.` emits through a
// segment that is not a plain status word (e.g. `...orphanedBrief.amend`).
func familyEmitsSubtopic(emitted []string, parent string) bool {
	prefix := parent + "."
	for _, key := range emitted {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		rest := key[len(prefix):]
		head := rest
		if idx := strings.Index(rest, "."); idx >= 0 {
			head = rest[:idx]
		}
		if !statusSuffixes[head] {
			return true
		}
	}
	return false
}

func sortedKeys(reg *report.Registry) []string {
	out := make([]string, 0, len(reg.Entries))
	for k := range reg.Entries {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// parseBaseline decodes the committed oracle emission-site baseline.
func parseBaseline(raw []byte) (baseline, error) {
	var b baseline
	err := json.Unmarshal(raw, &b)
	return b, err
}

func main() {
	asJSON := flag.Bool("json", false, "emit the report as JSON")
	flag.Parse()
	root := "."
	if flag.NArg() > 0 {
		root = flag.Arg(0)
	}
	reg, err := report.LoadRegistry()
	if err != nil {
		fmt.Fprintln(os.Stderr, "load registry:", err)
		os.Exit(1)
	}
	goEmitted, err := scanDir(filepath.Join(root, "internal"), filepath.Join(root, "cmd"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "scan Go sources:", err)
		os.Exit(1)
	}
	pyEmitted := []string{}
	if b, err := os.ReadFile(filepath.Join(root, "testdata", "coverage", "python_emit_sites.json")); err == nil {
		var bl baseline
		if err := json.Unmarshal(b, &bl); err == nil {
			pyEmitted = bl.Emitted
		}
	}

	live, dead, unregistered := split(reg, goEmitted)
	pyLive := []string{}
	pyDead, pyUnregistered := []string{}, []string{}
	if len(pyEmitted) > 0 {
		pyLive, pyDead, pyUnregistered = classifyOracle(reg, pyEmitted)
	}

	out := map[string]any{
		"registry_count":            reg.Count,
		"go_emitted_count":          len(goEmitted),
		"go_live":                   live,
		"go_dead":                   dead,
		"go_unregistered":           unregistered,
		"go_live_count":             len(live),
		"go_dead_count":             len(dead),
		"go_unregistered_count":     len(unregistered),
		"python_emitted_count":      len(pyEmitted),
		"python_live_count":         len(pyLive),
		"python_dead_count":         len(pyDead),
		"python_unregistered_count": len(pyUnregistered),
		"python_dead":               pyDead,
		"python_unregistered":       pyUnregistered,
		"python_not_yet_ported":     notPorted(reg, live, pyLive),
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent(" ", " ")
		enc.SetEscapeHTML(false)
		if err := enc.Encode(out); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	fmt.Printf("registry: %d keys\n", reg.Count)
	fmt.Printf("Go implementation: %d emitted (%d live, %d registered-not-yet-ported, %d unregistered)\n",
		len(goEmitted), len(live), len(dead), len(unregistered))
	if len(unregistered) > 0 {
		fmt.Println("  unregistered (emitted but not in the registry):")
		for _, k := range unregistered {
			fmt.Println("   -", k)
		}
	}
	if len(pyEmitted) > 0 {
		fmt.Printf("oracle baseline: %d emitted (%d live, %d dead, %d unregistered)\n",
			len(pyEmitted), len(pyLive), len(pyDead), len(pyUnregistered))
		fmt.Printf("  dead (%d):\n", len(pyDead))
		for _, k := range pyDead {
			fmt.Println("   -", k)
		}
		fmt.Printf("  unregistered (%d):\n", len(pyUnregistered))
		for _, k := range pyUnregistered {
			fmt.Println("   -", k)
		}
		if len(pyLive) != 341 || len(pyDead) != 5 || len(pyUnregistered) != 4 {
			fmt.Fprintf(os.Stderr,
				"COVERAGE GATE FAILED: got %d live / %d dead / %d unregistered, want 341 / 5 / 4\n",
				len(pyLive), len(pyDead), len(pyUnregistered))
			os.Exit(1)
		}
		missing := notPorted(reg, live, pyLive)
		fmt.Printf("registered keys the oracle emits but the Go core does not (yet): %d\n", len(missing))
		for _, k := range missing {
			fmt.Println("   -", k)
		}
	} else {
		fmt.Println("oracle baseline: testdata/coverage/python_emit_sites.json missing")
		os.Exit(1)
	}
}

func split(reg *report.Registry, emitted []string) (live, dead, unregistered []string) {
	live, dead, unregistered = []string{}, []string{}, []string{}
	inRegistry := map[string]bool{}
	for _, k := range emitted {
		if _, ok := reg.Lookup(k); ok {
			live = append(live, k)
			inRegistry[k] = true
		} else {
			unregistered = append(unregistered, k)
		}
	}
	for k := range reg.Entries {
		if !inRegistry[k] {
			dead = append(dead, k)
		}
	}
	sort.Strings(live)
	sort.Strings(dead)
	sort.Strings(unregistered)
	return live, dead, dedupe(unregistered)
}

func notPorted(reg *report.Registry, goLive, pyLive []string) []string {
	goSet := map[string]bool{}
	for _, k := range goLive {
		goSet[k] = true
	}
	out := []string{}
	for _, k := range pyLive {
		if !goSet[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func dedupe(xs []string) []string {
	out := xs[:0]
	seen := map[string]bool{}
	for _, x := range xs {
		if seen[x] {
			continue
		}
		seen[x] = true
		out = append(out, x)
	}
	return out
}

// scanDir collects the Go emit sites: the third argument of every
// analysis.NewCheck(status, message, messageKey) call. Reading the AST (rather
// than regex-scanning text) keeps details_key strings and prefix lists out of
// the emission set.
func scanDir(dirs ...string) ([]string, error) {
	keys := map[string]bool{}
	fset := token.NewFileSet()
	for _, dir := range dirs {
		err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				name := ""
				switch fn := call.Fun.(type) {
				case *ast.SelectorExpr:
					name = fn.Sel.Name
				case *ast.Ident:
					name = fn.Name
				}
				if name != "NewCheck" || len(call.Args) < 3 {
					return true
				}
				lit, ok := call.Args[2].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				if value, err := strconv.Unquote(lit.Value); err == nil && value != "" {
					keys[value] = true
				}
				return true
			})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	out := make([]string, 0, len(keys))
	for k := range keys {
		out = append(out, k)
	}
	sort.Strings(out)
	return out, nil
}
