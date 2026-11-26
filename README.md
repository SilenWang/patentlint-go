# patentlint-go

PatentLint's analysis core, rewritten in Go and compiled to WebAssembly.
This repository is **stage S1** of the migration described in issue SIL-1025:
it freezes the Python oracle, establishes the Pixi workspace, and proves the
contract and compatibility layers before any patent rule is ported.

Nothing here analyses a document yet. That is deliberate: S1 exists so that
S2–S5 inherit a byte-exact target instead of a moving one.

## Status

| Deliverable | State | Evidence |
|---|---|---|
| Independent Go/WASM workspace, Pixi-pinned toolchain | done | `pixi.toml`, `pixi.lock`, `pixi run go version` → `go1.26.7` |
| Frozen wheel hash, dependency pins, 18 fixtures, normalized JSON oracle | done | `oracle/MANIFEST.json`, `oracle/expected/` |
| `ReportData` skeleton + pyFloat / ordered map / HTML / U+2028-2029 serializer + golden tests | done | `internal/contract`, `internal/jsonenc`, `pixi run test` |
| Regex compatibility layer + consistency harness | done | `internal/regexcompat`, `pixi run regex:harness` |
| Unicode and emission-order baselines | done | `pixi run unicode:report`, `pixi run order:report` |
| `docxgo/v2` runtime WASM spike | done | `pixi run wasm:build`, `internal/docxspike` |

## Quick start

```bash
pixi install                 # Go 1.26.7, Python 3.12.7, Node 22, pinned pydantic
pixi run test                # Go test suite
pixi run regex:harness       # 101,661-case regex matrix vs. CPython
pixi run wasm:build          # GOOS=js GOARCH=wasm build
pixi run verify              # every S1 acceptance check in sequence
```

The oracle regeneration step needs the PolyForm-Strict wheel, which is **not**
in this repository:

```bash
export PATENTLINT_WHEEL=/path/to/patentlint-1.0.0-py3-none-any.whl
pixi run oracle:refresh
```

See `docs/compliance.md` for why the wheel is not vendored, and
`docs/oracle.md` for the frozen numbers.

## Layout

```
internal/contract   ReportData model + byte-exact serializer + golden tests
internal/jsonenc    pyFloat, ordered maps, serde_json escaping rules
internal/regexcompat  Python re -> regexp2 dialect translation
internal/docxspike  docxgo/v2 read-only spike (paragraphs, tables, headers)
cmd/regexharness    regex consistency matrix runner
cmd/oraclecheck     contract-vs-oracle comparison
cmd/unicodereport   Unicode table baseline
cmd/orderreport     emission-order baseline
oracle/             fixtures, oracle generator, frozen expected JSON
docs/               contract, oracle, regex and compliance notes
```

## Boundaries

- The Python reference implementation is **not** redistributable
  (PolyForm-Strict-1.0.0). Only hashes, versions and derived expectations are
  committed, and only to this private repository.
- No patent rule is ported in S1. Rule behaviour changes must update the
  oracle and go through a version change, never a migrating refactor.
