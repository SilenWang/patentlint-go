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
| size | 5,785,064 B raw / 1,587,796 B gzip |
| two builds byte-compare | identical |

Measured value. The size is **not an acceptance threshold**: it moves with the
build inputs (Go toolchain, embedded fixture, module graph) and the measurement
is only meaningful next to the commit that produced it. The wasm binary also
embeds Go's VCS stamp, so the figure below is from a **clean** checkout; an
uncommitted tree reports a few bytes more (5,785,070 B raw measured dirty).

| Measurement | Toolchain | Commit | raw | gzip |
|---|---|---|---|---|
| this line | Go 1.26.7 | S2 tip, clean tree | 5,785,064 B | 1,587,796 B |
| S1 audit | Go 1.26.7 | `8328d05` | 5,785,064 B | 1,587,800 B |

The few-byte gzip difference between the two measured runs is build-input
noise, not a regression. The figure is a spike size, not a budget: it includes
docxgo and the embedded fixture. S4 owns the real budget.

## Gaps S2 closes with `internal/docx`

The adapter exposes each gap as an interface and a test that fails if docxgo
ever grows the feature, so the plan cannot silently drift. S2 answers them with
`internal/docx`, a cgo-free reader (`archive/zip` + `encoding/xml`) whose text
extraction matches python-docx 1.2.0 paragraph for paragraph
(`internal/docx/testdata/parity.json`, generated from the oracle's own
python-docx and asserted by `TestParagraphParity`).

| Gap | S2 answer |
|---|---|
| numbering definitions | `docx.Numbering` parses `num -> abstractNum -> lvl -> start/lvlText`; `Document.Numbering.Start(numId, ilvl)` feeds the loader's display-number state machine (`[0001]` / `1.`), and `Level()` exposes `lvlText` for the TW `0001/0109` form |
| tracked changes | `Document.Revisions` records every `w:ins` / `w:del` with id/author/date; `HasTrackedChanges` is the oracle's flag |
| ZIP / XML limits | `Limits` bounds entries, per-part and total uncompressed bytes, XML depth and node count, and the paragraph count; `TestResourceLimits` exercises each bound |
| header inheritance | `Section.HeaderRefs` distinguishes "no reference" from "empty header", and `HeaderTextResolved` applies ECMA-376 §17.10.5 inheritance (`HeaderTextDirect` stays for python-docx parity) |

Table paragraphs are read (`Document.TableParagraphs`) but excluded from
`Document.Paragraphs`, exactly like python-docx: a claim typed into a table is
therefore not analysed, which is the frozen `us_table.docx` behaviour.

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
