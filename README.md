# patentlint-go

PatentLint's analysis core, rewritten in Go and compiled to WebAssembly.
S1 froze the Python oracle, the Pixi workspace and the contract/compatibility
layers. S2 added the US and EPC analysis chains. S3 added CN, TW and CNIPA
ST.36, byte-identical to the oracle. **S4 makes it installable**: a Go/WASM
worker, an offline-first service worker with per-release caches, a lazy
print/PDF package, structured error handling and a low-end browser benchmark.
**S5 hardens the delivery**: a dual-run path (Go/WASM vs the Python reference,
with field-level difference attribution), a corpus-wide regression report, a
signed whitelist, an optional in-browser Pyodide comparison, licences/NOTICE,
known-difference and runbook docs, and the `1.0.0-rc.1` release candidate.
Analysis behaviour is unchanged (`pixi run analyze:diff` → 27/27). See
`docs/s5-status.md` for the S5 evidence, `docs/s4-status.md` for the browser
contract, and `docs/m8-gate.md` for the approved M8 v1 performance gate.

## Status

| Deliverable | State | Evidence |
|---|---|---|
| Independent Go/WASM workspace, Pixi-pinned toolchain | done | `pixi.toml`, `pixi.lock`, `pixi run go version` → `go1.26.7` |
| Frozen wheel hash, dependency pins, 18 fixtures, normalized JSON oracle | done | `oracle/MANIFEST.json`, `oracle/expected/` |
| `ReportData` skeleton + pyFloat / ordered map / HTML / U+2028-2029 serializer + golden tests | done | `internal/contract`, `internal/jsonenc`, `pixi run test` |
| Regex compatibility layer + consistency harness | done | `internal/regexcompat`, `pixi run regex:harness` |
| Unicode and emission-order baselines | done | `pixi run unicode:report`, `pixi run order:report` |
| `docxgo/v2` runtime WASM spike | done | `pixi run wasm:build`, `internal/docxspike` |
| DOCX reader (numbering, headers, revisions, ZIP/XML limits) | done (S2) | `internal/docx`, `TestParagraphParity` |
| US chain: sections, claims, spec, §112 walkers, rubric, report | done (S2) | `pixi run analyze:diff` — 8/8 reports byte-identical + the frozen cycle error |
| EPC chain (G1–G7) | done (S2) | `pixi run analyze:diff` — `epc_min` / `epc_xref` byte-identical, `epc_cycle` frozen contract error |
| Check-emission coverage 341 live / 5 dead / 4 unregistered | done (S2) | `pixi run coverage`, gate in `cmd/coverage/main_test.go` |
| CN DOCX chain: 五书 grouping, claim parser, 9+21+3+3 checks (36) | done (S3) | `pixi run analyze:diff` — `cn_ok` / `cn_unclear` / `cn_rejects` byte-identical |
| TW DOCX chain: `【】` grouping, symbol table, 14+24+4+2 checks (44) | done (S3) | `pixi run analyze:diff` — `tw_ok` / `tw_rejects` / `tw_ante` byte-identical |
| TW antecedent walker + §26 第2項 spec support | done (S3) | `tw_ante` — `antecedentBasis.verify` tile + one finding |
| CNIPA XML / ZIP (ST.36) + unified input errors | done (S3) | `cn_xml`, `cn_zip`, `cn_dtd` byte-identical; `TestParseCNIPAXML*` |
| Coverage reconciled with the runtime union (Go 333 emitted; per-key 6 live + 9 dead table) | done (S3) | `pixi run coverage`, `docs/s3-status.md` |
| Browser worker protocol, 16 MiB cap, timeout/cancel, structured errors | done (S4) | `internal/wasmapi`, `pixi run web:test` |
| Offline PWA: manifest, versioned SW caches, update + failed-install safety, independent rollback | done (S4) | `web/`, `pixi run web:update-check`, `pixi run web:rollback-check` |
| Lazy print/PDF package (9,320 B, system CJK fonts) | done (S4) | `web/pdf/report.js`, `docs/evidence/s4/pdf-print-view.png` |
| Low-end bounds and browser evidence | done (S4; M8 v1 approved 2026-11-26) | `docs/evidence/s4/evidence.json`, `docs/m8-gate.md` |
| Dual-run comparator (Go + browser) and difference attribution | done (S5) | `internal/reportdiff`, `web/lib/reportdiff.js`, `pixi run dualrun:diff` — 13/13 |
| Optional Pyodide comparison, off by default, fails closed; compare tail covered in Chromium | done (S5; browser defect fixed 2026-11-27) | `web/dualrun.js`, `pixi run dualrun:web` — 11/11 |
| Corpus-wide regression + attribution report | done (S5) | `pixi run s5:regression` → `docs/evidence/s5/regression.json` |
| Off-corpus locative matrix and residual classification | done (S5) | `pixi run s5:locative` → `docs/evidence/s5/locative-matrix.json` |
| Release candidate `1.0.0-rc.1`, changelog, NOTICE, runbook | done (S5) | `CHANGELOG.md`, `NOTICE`, `docs/runbook.md` |
| Incident drill (broken release + independent rollback) | done (S5) | `pixi run s5:drill` → `docs/evidence/s5/rollback-drill.json` |

## Quick start

```bash
pixi install                 # Go 1.26.7, Python 3.12.7, Node 22, pinned pydantic
pixi run test                # Go test suite (includes the oracle parity tests)
pixi run analyze:diff        # US/EPC/CN/TW reports (docx, XML, ZIP) vs the frozen oracle
pixi run coverage            # check-emission coverage vs the 346-key registry
pixi run regex:harness       # 101,661-case regex matrix vs. CPython
pixi run wasm:build          # GOOS=js GOARCH=wasm build
pixi run verify              # every S1 acceptance check in sequence

# S4 browser build and evidence
pixi run web:build           # WASM core, PDF package, icons, release.json, sw.js
pixi run web:wasm-check      # built WASM in Node against every frozen report
pixi run web:test            # offline reload, abnormal inputs, cancel, 4x bench, PDF
pixi run web:update-check    # update activation + broken release safety
pixi run web:rollback-check  # core and PDF roll back independently
pixi run web:serve -- --port 4173

# S5 delivery checks
pixi run s5:regression       # 27 fixtures: bytes + attribution -> docs/evidence/s5
pixi run s5:locative         # 120-case off-corpus locative matrix
pixi run dualrun:diff        # JS and Go comparators agree
pixi run dualrun:web         # dual-run UI + compare tail in headless Chromium
pixi run licenses:check      # every Go module is in NOTICE
pixi run s5:drill            # broken release + independent rollback drill
S5_VERSION=1.0.0-rc.1 pixi run web:build
```

Analyse one document:

```bash
pixi run go run ./cmd/analyze -jurisdiction US oracle/fixtures/us_clean.docx
pixi run go run ./cmd/analyze -jurisdiction CN oracle/fixtures/cn_ok.docx
pixi run go run ./cmd/analyze -jurisdiction TW oracle/fixtures/tw_ok.docx
pixi run go run ./cmd/analyze -jurisdiction CN oracle/fixtures/cn_xml.xml
pixi run go run ./cmd/analyze -jurisdiction CN oracle/fixtures/cn_zip.zip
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
internal/contract     ReportData model + byte-exact serializer + golden tests
internal/jsonenc      pyFloat, ordered maps, serde_json escaping rules
internal/regexcompat  Python re -> regexp2 dialect translation
internal/rx           regexp2 facade: Python flags, rune indices, timeout
internal/pystr        CPython str semantics (strip/split/space classes)
internal/docx         DOCX reader: paragraphs, tables, numbering, headers, revisions, limits
internal/docxspike    docxgo/v2 read-only spike (paragraphs, tables, headers)
internal/parser       US/EPC sections + CN 五书/TW 【】 loaders + claim parsers
                      + CNIPA XML/ZIP (ST.36)
internal/patent       Claim / FigureReference domain types
internal/analysis     US/EPC/CN/TW rule engines, walkers, D1 numerals
internal/pipeline     loaders, per-jurisdiction pipelines, report assembly
internal/report       frozen registry + rubric scorer
internal/analyze      shared jurisdiction routing + report encoding (CLI and WASM)
internal/wasmapi      browser envelope, input cap, structured errors
internal/reportdiff   ReportData difference attribution + signed whitelist
internal/locativematrix  120-case off-corpus locative matrix
cmd/pwa               GOOS=js GOARCH=wasm entry point
cmd/analyze           analyse a .docx -> normalized ReportData JSON
cmd/coverage          live/dead/unregistered check-key coverage
cmd/regexharness      regex consistency matrix runner
cmd/oraclecheck       contract-vs-oracle + frozen-hash verification
cmd/unicodereport     Unicode table baseline
cmd/orderreport       emission-order baseline
cmd/s5report          corpus-wide regression + attribution report
cmd/locative          off-corpus locative matrix evidence
cmd/reportdiff        CLI difference attribution
web/                  PWA shell, worker, service worker template, print/PDF package,
                      optional dual-run view + shared reportdiff module
oracle/               fixtures, oracle generator, frozen expected JSON
docs/                 contract, oracle, regex, compliance and stage status notes
```

## Boundaries

- The Python reference implementation is **not** redistributable
  (PolyForm-Strict-1.0.0). Only hashes, versions and derived expectations are
  committed, and only to this private repository.
- No patent rule is ported in S1. Rule behaviour changes must update the
  oracle and go through a version change, never a migrating refactor.
- **M8 v1** (`docs/m8-gate.md`) was approved by Sylens Wong on 2026-11-26:
  the S4 table, unchanged. `1.0.0-rc.1` is measured against it and passes every
  row; changing a threshold is a new M8 version.
- The optional Pyodide dual run reads the wheel from the user's disk only; see
  `docs/dual-run.md` and KD-004 in `docs/known-differences.md`.
