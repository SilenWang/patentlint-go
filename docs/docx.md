# DOCX adapter (docxgo/v2) spike

S1 proves what `github.com/mmonterroca/docxgo/v2` v2.16.0 can and cannot do
for the PatentLint core, by running it on real fixtures rather than reading its
README.

## What is proven

`internal/docxspike` extracts, from a byte slice only:

- body paragraphs in document order (`Document.Paragraphs()` → `Text()`);
- tables with rows, cells and cell paragraph text;
- every section, with default / first-page / even-page headers
  (`Section.Header(domain.HeaderDefault|HeaderFirst|HeaderEven)`).

Evidence (`pixi run test`, `pixi run wasm:build`):

| Fixture | Result |
|---|---|
| `testdata/docx/headers_multi.docx` (3 sections, 5 header parts, 1 table) | 8 paragraphs, 1 table / 4 cells, 3 sections, all 5 headers read with the right text |
| 18 frozen analysis fixtures | every fixture parses; no panic; non-empty content |

## WASM

`cmd/wasmspike` embeds the multi-section fixture and parses it with no
filesystem access.

| Check | Result |
|---|---|
| `GOOS=js GOARCH=wasm CGO_ENABLED=0 go build` | succeeds |
| cgo packages reachable from the spike | none |
| `node wasm_exec_node.js dist/wasmspike.wasm` | prints the full report: 3 sections, 5 headers, table cells |
| size | 5,784,946 B raw / 1,587,695 B gzip |
| two builds byte-compare | identical |

The size figure is a spike, not a budget: it includes docxgo and the embedded
fixture. S4 owns the real budget.

## Gaps that S2 must close

The adapter exposes each gap as an interface and a test that fails if docxgo
ever grows the feature, so the plan cannot silently drift.

| Gap | Evidence | Seam |
|---|---|---|
| `numbering.xml` definitions are not parsed | docxgo keeps the payload opaque and hydrates only `numId/ilvl`; `abstractNum` appears nowhere outside its tests | `NumberingResolver.DisplayNumber` — S2 implements abstractNum → level → start/lvlText and the `0001` / `0109` state machine |
| tracked changes are dropped, not detected | paragraph rebuild only keeps `r/hyperlink/fldSimple/bookmark`; `w:ins`/`w:del`/`w:sdt` fall through | `RevisionScanner.HasTrackedChanges` — S2 scans the raw XML parts; the oracle already freezes `has_tracked_changes` |
| no ZIP / XML resource limits | every part is read with `io.ReadAll`; no entry count, per-entry size, total size or depth check | `ZipGuard.Check` — S2 enforces limits before docxgo sees the bytes |
| "no headerReference" is indistinguishable from "empty header" | a missing reference materializes an empty header, so multi-section inheritance cannot be expressed | adapter reports `capabilities.header_inheritance=false`; S2 must read `w:sectPr` references directly |
| single `Document` is not thread-safe | documented by the library | one document per Worker; no shared instances |

## Deliberate non-goals in S1

- No rule logic, no claim parsing, no numbering rendering.
- No modification path: the spike only opens documents read-only.
- No real-world corpus: the 18 fixtures are synthetic probes, and the S2
  acceptance requires real US/EPC samples.

## Reproduce

```bash
pixi run test          # includes TestMultiSectionHeaders and TestKnownGapsAreDeclared
pixi run wasm:build    # builds, runs under Node, checks reproducibility
```
