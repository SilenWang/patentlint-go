# S2 status: US + EPC chains ported and byte-aligned

This file records what S2 delivers, how it is verified, and what remains. Every
number here has a command that reproduces it.

## Delivered

| Piece | Where | Verification |
|---|---|---|
| DOCX reader (ZIP/XML, paragraphs, tables, numbering, sections/headers, revisions, limits) | `internal/docx` | `TestParagraphParity` (405 paragraphs vs python-docx 1.2.0), `TestResourceLimits`, `TestContainerSniffing` |
| Text/parse layer (US + EPC sections, titles, claim parsers, detection, mismatch) | `internal/parser` | `TestLoaderAndParserParity` (18 fixtures) |
| US rule engines (spec, claims, §112 walkers, drawings, abstract) | `internal/analysis` | `TestUSFixturesMatchOracle` |
| EPC rule engines (G1–G7) | `internal/analysis/epc_*.go` | `TestEPCFixturesMatchOracle` |
| Report assembly (emission order) + rubric + registry | `internal/pipeline`, `internal/report` | oracle byte diff |
| Analysis CLI + coverage reporter | `cmd/analyze`, `cmd/coverage` | `pixi run analyze:diff`, `pixi run coverage` |

## Evidence: both corpora are byte-identical

```
$ pixi run analyze:diff
ok   empty (byte-identical)
ok   epc_cycle (frozen contract error)
ok   epc_min (byte-identical)
ok   epc_xref (byte-identical)
ok   us_ab (byte-identical)
ok   us_big (byte-identical)
ok   us_clean (byte-identical)
ok   us_cycle (frozen contract error)
ok   us_notrans (byte-identical)
ok   us_noxref (byte-identical)
ok   us_self (byte-identical)
ok   us_table (byte-identical)
== analyze:diff: 12 passed, 0 failed ==
```

`byte-identical` is a `cmp` against `oracle/expected/fixtures/<name>.json`: check
order, `details_params` key order, diagnostics fingerprints, claim trees,
`antecedent_basis_issues`, `unsupported_terms` and `rubric_grade` all match.
`us_cycle` / `epc_cycle` are the frozen *contract error* cases (a claim
dependency loop makes the oracle raise `RecursionError` inside
`_build_claim_trees`); the Go core raises `CycleErrorWrapper` and `cmd/analyze`
prints `PL_ERR:claim_cycle|…`, exit 3.

EPC notes worth knowing:

- `RunEPC` deliberately does **not** populate `figures_count`: the oracle never
  assigns `AnalysisResult.figures_count` on the EPC path, so the report carries
  `figure_count: 0` while the G3 `figureCount` check reports the real count.
  `epc_min` pinned this.
- EPC G6 reuses the US §112 walkers after normalising the EPC dependency
  preambles ("any preceding claim", "any one of claims N to M") to
  "according to claim 1", exactly as `check_antecedent_basis_epc` does.

## Evidence: parsing layers agree before any rule runs

`TestLoaderAndParserParity` (18 fixtures) pins the intermediate facts the rules
consume: loader full-text hash, numberings, missing endings, restrictive wording,
all section extractors, the 23 parsed claims (ids, text, independence,
multi-dependency, method flag, dependencies, quoted references) and the
jurisdiction/language detectors.

`TestParagraphParity` pins the DOCX layer against python-docx itself: paragraph
text, numbering ids, section-break flags, table count, tracked changes, section
header text and the loader-level full-text hash.

## Evidence: coverage reproduces the audit's 341 / 5 / 4

`pixi run coverage` scans the oracle's emit sites (Python AST over the frozen
wheel; committed as `testdata/coverage/python_emit_sites.json`) and the Go
core's emit sites (`go/ast` over `analysis.NewCheck` calls), then classifies
against the frozen 346-key registry.

```
registry: 346 keys
Go implementation: 163 emitted (163 live, 183 registered-not-yet-ported, 0 unregistered)
oracle baseline: 341 emitted (341 live, 5 dead, 4 unregistered)
```

The gate in `cmd/coverage/main_test.go` fails if those three numbers drift, and
the Go core may not emit any key the registry does not know. Full lists:

- **dead (5)** — registered, no emission site anywhere:
  `check.cn.claims.connectionRelationships.pass`,
  `check.cn.claims.connectionRelationships.verify`,
  `check.tw.claims.connectionRelationships.pass`,
  `check.tw.claims.connectionRelationships.verify`,
  `check.tw.spec.symbolTablePresence.amend`
  (its family only emits the `.pass` form).
- **unregistered (4)** — emitted, absent from the registry:
  `check.epc.spec.figureRefConsistency.orphanedBrief.amend`,
  `check.epc.spec.figureRefConsistency.orphanedDetailed.amend`,
  `check.cn.claims.subjectConsistencyParseUnclear.verify`,
  `check.tw.claims.subjectConsistencyParseUnclear.verify`.

Classification rules (documented in `tools/coverage_python.py` and mirrored in
`cmd/coverage`): the registry module and the rubric's advisory-key set are
excluded (they list keys, they do not emit them); a registered key is live when
an emitted key is the same key, extends it with a status suffix, or its family
emits through sub-topic keys (which is what makes
`check.epc.spec.figureRefConsistency.amend`/`.verify` live while
`check.tw.spec.symbolTablePresence.amend` stays dead).

## S1 audit carry-forward

1. `docs/docx.md`: wasm size is the value measured on a clean S2 tree
   (raw 5,785,064 B / gzip 1,587,796 B, twice-built identical) and is marked build-input
   dependent, not an acceptance threshold; the audit's `8328d05` numbers sit
   beside it.
2. `pixi.toml`: `regex:harness` now says 721×47×3 / 101,661.
3. `oracle:test` verifies the 18 fixture sha256 values and the regex matrix
   `patterns_sha256` / `expected_sha256`; tampering with one fixture byte makes
   it fail.

## Remaining precision layers (documented, not acceptance items)

These only affect generalisation beyond the frozen corpus; none changes a
fixture byte, and each is a case where the oracle REMOVES false positives, so
the residual difference is in the direction of extra findings, never hidden
ones.

1. **D1 naming clusters.** `_merge_suffix_clusters_us` (union-find over
   suffix-equivalent names) is approximated by a shortest-representative suffix
   merge; the Latin-prefix denylist is a curated subset rather than the full
   table.
2. **§112 walker tiers.** Ported: intro pool, head/bigram promotion,
   bidirectional word-boundary matching, number-agnostic keys, abbreviation
   bridging, R48 ordering veto, R59 predicate-tail resolution (adverb / -ing /
   3sg / participle / copular), participles-closed intros, `of`-frame recital,
   referential participles, bare-noun introductions, did-you-mean.
   Not ported: `step_nominalization_has_basis`, `bare_nominal_has_basis`,
   `extract_contextual_cleaned_intros`, `subordinate_clause_final_verb_stem`
   (beyond the 3sg class), and the distributive `each of the Xs` frame.
3. **Runtime registry reconciliation.** The 341/5/4 figure is the static
   emit-site union; a runtime union over all four pipelines becomes possible
   once CN/TW (S3) exist and is the natural way to re-confirm the count.

## Deliberate choices worth reviewing

- **Own reader instead of docxgo/v2 for production.** docxgo drops `w:ins`,
  `w:del` and `w:sdt`, has no numbering definitions and no ZIP/XML limits (S1
  recorded all four as gaps with failing-guard tests). `internal/docx` answers
  them on `archive/zip` + `encoding/xml`; the docxgo spike stays as the
  compatibility probe.
- **Lexicon as generated data.** `internal/analysis/lexicon_gen.go` is generated
  from the frozen wheel (`tools/gen_lexicon.py`): verb/adverb/preposition stops,
  the `_NP_CORE` stop-word fragment and the predicate-tail classes. Hand-retyping
  a 4,000-character regex was the alternative.
- **Registry embedded, not regenerated.** `internal/report/check_order.json` is a
  byte copy of the frozen oracle registry; `TestRegistryMatchesOracle` fails if
  it drifts.
