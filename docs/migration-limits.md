# Migration limits — what moved, what did not

The Go/WASM core is a behaviour-compatible reimplementation of PatentLint's
local analysis pipeline, not a line-by-line translation. This page states the
boundary in product terms; `docs/known-differences.md` has the item-by-item
difference record and `docs/s3-status.md` the precision layers.

## In scope and delivered

| Capability | State | Evidence |
|---|---|---|
| US / EPC / CN / TW DOCX analysis | byte-identical on the frozen corpus | `pixi run analyze:diff` 27/27 |
| CNIPA ST.36 `.xml` and converter `.zip` | byte-identical (`cn_xml`, `cn_zip`, `cn_dtd`) | same |
| Check emission coverage | 333 emitted / 331 live / 15 unported / 2 unregistered | `pixi run coverage` |
| Rubric grading, section scores, claim trees | identical | frozen reports |
| Structured input errors | 12 codes, frozen wording for upstream errors | `internal/wasmapi` tests |
| Offline install, update, independent rollback | automated | `web:update-check`, `web:rollback-check` |
| Local print/PDF export | system fonts, lazy package | `docs/evidence/s4` |

## Deliberately not ported (behaviour can only add `verify` findings)

- CN/TW noun-cleaning lexeme guards beyond the fixture-facing contract.
- CN antecedent R32/R52/R68 bridging, the `該等` contamination pass, DYM
  Jaccard suggestions.
- TW R9 possessive, R32/R52 bridging, R61b/R61c DYM, R66 predicate tails.
- The TW specification-support cleaning cascade and inventory filters
  (approximated).

Sixteen **check keys** are not emitted by Go (15 unported + differences in the
registry reconciliation); the coverage gate pins the exact set so it cannot
grow silently. See `docs/s3-status.md` for the per-key table.

## Out of scope (never part of this app)

- Accounts, server-side analysis, cloud storage, collaboration.
- Batch/multi-file analysis; the app handles one draft at a time.
- OCR for scanned PDFs or images. (The report carries `has_scanned_fallback`
  because the contract has the field; the app does not OCR.)
- Network fetching of any document, font or rule source.
- Automatic rule changes: any behaviour change updates the oracle first and
  ships as a separate version change (parent issue constraint).

## Resource boundary

| Bound | Value |
|---|---|
| Input file | 16 MiB (client and WASM core) |
| Analysis wall clock | 30 s, then the worker is terminated |
| DOCX part / total / entries | 32 MiB / 128 MiB / 1024 |
| One regex match | 5 s |
| Zustand of the browser | main thread stays interactive (≤ 50 ms gaps measured) |

A 24 MiB unpunctuated draft cannot finish inside 30 s; that is a guard, not a
throughput target. See `docs/m8-gate.md`.

## Display vs behaviour

Two display-level residuals are documented (KD-001 closed/not reproducible,
KD-002 open): a verb fragment can stay on an element name in some off-corpus
locative phrases. Findings, claim attribution and counts are unaffected; the
frozen corpus is byte-identical.

## Compliance boundary

- Public source, original work only: no wheel, no Python source, no
  redistribution of the reference implementation.
- The oracle JSON is derived behaviour, kept as a test fixture.
- The optional Pyodide dual run reads the wheel from the user's disk only.

## Operating limits

- Single maintainer surface: the release checklist in `docs/runbook.md` is the
  contract for publishing.
- **M8 v1** was approved by Sylens Wong on 2026-11-26 (SIL-1025 comment
  `01a2186a-0f26-7590-84d7-171757af03e2`): the S4 thresholds and profile,
  unchanged. A later change is a new M8 version (`docs/m8-gate.md`).
- The service worker keeps one previous release. Rolling back two versions
  requires re-uploading the older artifacts.
