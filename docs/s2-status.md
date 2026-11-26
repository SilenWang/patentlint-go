# S2 status: US chain ported, EPC chain outstanding

This file records what the S2 branch delivers, how it was verified, and what the
next stage must pick up. It is written to be checked: every number here has a
command that reproduces it.

## Delivered

| Piece | Where | Verification |
|---|---|---|
| DOCX reader (ZIP/XML, paragraphs, tables, numbering, sections/headers, revisions, limits) | `internal/docx` | `TestParagraphParity` compares 405 paragraphs across all 18 fixtures with a dump produced by python-docx 1.2.0 (`testdata/parity.json`); `TestResourceLimits`, `TestContainerSniffing` |
| Text/parse layer (sections, title, claim parsing, detection, mismatch) | `internal/parser` | `internal/pipeline/TestLoaderAndParserParity` — loader facts, all section extractors, 23 parsed claims, detection and mismatch for 18 fixtures |
| US rule engines (spec, claims, §112 walkers, drawings, abstract) | `internal/analysis` | `internal/pipeline/oracle_test.go` |
| Report assembly (emission order) + rubric + registry | `internal/pipeline`, `internal/report` | oracle byte diff below |
| Analysis CLI | `cmd/analyze` | `pixi run analyze:diff` |
| Coverage reporter | `cmd/coverage` | `pixi run coverage` |

## Evidence: US corpus is byte-identical

```
$ pixi run analyze:diff
ok   empty (byte-identical)
ok   us_ab (byte-identical)
ok   us_big (byte-identical)
ok   us_clean (byte-identical)
ok   us_cycle (frozen contract error)
ok   us_notrans (byte-identical)
ok   us_noxref (byte-identical)
ok   us_self (byte-identical)
ok   us_table (byte-identical)
== analyze:diff: 9 passed, 0 failed ==
```

`us_cycle.docx` is the frozen *contract error* case (a claim dependency loop makes
the oracle raise `RecursionError` inside `_build_claim_trees`); the Go core raises
`CycleErrorWrapper` and `cmd/analyze` prints `PL_ERR:claim_cycle|…`, exit 3.

The comparison is byte-exact against `oracle/expected/fixtures/<name>.json`,
including check order, `details_params` key order, diagnostics fingerprints,
claim trees, `antecedent_basis_issues`, `unsupported_terms` and `rubric_grade`.

## Evidence: parsing layers agree with the oracle before any rule runs

`TestLoaderAndParserParity` (18 fixtures) pins the intermediate facts the rules
consume, not just the final report:

- loader: `full_text` sha256, paragraph/claim numberings, missing-ending
  paragraphs, restrictive-wording paragraphs and phrases, tracked-changes flag;
- sections: title, claims, abstract, drawings, cross-reference, background,
  detailed description, summary, support-text sha256;
- claims: id, text, independence, multiple-dependency, method flag,
  dependencies, quoted references;
- detectors: US/EPC jurisdiction mismatch, EPC unsupported language.

`TestParagraphParity` pins the DOCX layer against python-docx itself: paragraph
text, numbering ids, section-break flags, table count, tracked changes, section
header text and the loader-level full-text hash.

## Coverage of the frozen registry

`pixi run coverage` scans the Go emit sites (`analysis.NewCheck` third argument,
via `go/ast`) and the oracle's emit sites (the `message_key` kwargs of
`CheckItem(...)`, via Python `ast`, committed in
`testdata/coverage/python_emit_sites.json`).

Current output:

| Set | Count |
|---|---|
| frozen registry (`oracle/expected/check_order.json`) | 346 |
| Go emit sites (this branch) | 86 — all registered, 0 unregistered |
| oracle emit sites (same scan) | 336 — 334 registered, 2 unregistered, 12 dead |
| registered keys the oracle emit-site scan finds but Go does not (yet) | 248 |

The S1 audit reported **341 live / 5 dead / 4 unregistered** from its own
instrumentation (runtime union over all four pipelines). The tool here scans emit
*sites* statically, so the numbers differ in a way that is enumerable, not
mysterious: keys composed through variables or multi-placeholder f-strings are
invisible to a static scan, and two of the audit's four "unregistered" keys are
in fact registry keys emitted with a `.verify` suffix
(`check.{cn,tw}.claims.subjectConsistencyParseUnclear`). Reconciling the audit's
number exactly needs the S3/S4 pipelines in place (runtime union), and that is
listed as remaining work below.

## Remaining work (not delivered on this branch)

1. **EPC chain (G1–G7).** `epc_specification.py`, `epc_claims.py`,
   `epc_abstract.py`, `epc_drawings.py`, `parser/sections_epc.py` and
   `parser/claims_epc.py` are not ported. `cmd/analyze -jurisdiction EPC` exits 4
   with a message saying so, and `analyze:diff` skips `epc_*`. The EPC G6 checks
   reuse the §112 walkers, which are already ported and US-verified, so the
   remaining work is the EPC rule bodies plus their fixtures (`epc_min`,
   `epc_xref`, `epc_cycle`).
2. **D1 reference-numeral depth.** `internal/analysis/numeral.go` implements the
   canonical-vs-outlier structure, pure-digit extraction and the
   year/unit/keyword filters. The oracle's precision layer (Latin-prefix
   designators, denylists, name-pruning heuristics) is not ported; the US fixtures
   only exercise the "consistent" and "no numerals" paths, both of which match.
3. **§112 walker tiers.** The port covers the intro pool, head/bigram promotion,
   bidirectional word-boundary matching, number-agnostic keys, abbreviation
   bridging, R48 ordering veto, R59 predicate-tail resolution, bare-noun
   introductions and the did-you-mean layer. The deepest corpus-tuned tiers
   (`known_intro_with_predicate_tail` beyond the 3sg/-ing/adverb classes,
   `step_nominalization_has_basis`, `of_frame_has_basis`,
   `referential_participle_rest`, `participle_closed_intros`) are not ported.
   They are additive-only in the oracle (they can silence a finding, never
   manufacture one), so the risk they carry is false positives on long real
   drafts — exactly what the S5 double-run measures.
4. **CN/TW chains and CNIPA ST.36** — S3 by plan.
5. **Runtime registry reconciliation** (above) — after S3/S4 land.

## Deliberate choices worth reviewing

- **Own reader instead of docxgo/v2 for production.** docxgo drops `w:ins`,
  `w:del` and `w:sdt`, has no numbering definitions and no ZIP/XML limits (S1
  recorded all four as gaps with failing-guard tests). `internal/docx` answers
  them on `archive/zip` + `encoding/xml`; the docxgo spike stays as the
  compatibility probe, and `internal/docxspike` keeps failing if docxgo ever
  grows a capability.
- **Lexicon as generated data.** `internal/analysis/lexicon_gen.go` is generated
  from the frozen wheel by `tools/coverage_python.py`'s sibling
  (`tools/gen_lexicon.py`): verb/adverb/preposition stops, `_NP_CORE`'s stop-word
  fragment, predicate-tail classes. Hand-retyping a 4,000-character regex was the
  alternative; generating it removes a whole class of silent divergence.
- **Registry embedded, not re-generated.** `internal/report/check_order.json` is
  a byte copy of the frozen oracle registry; `TestRegistryMatchesOracle` fails if
  it drifts.
