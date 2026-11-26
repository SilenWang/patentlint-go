# S3 status: CN + TW DOCX and CNIPA ST.36, byte-aligned

This file records what S3 delivers, how to reproduce every number, and what is
deliberately left as a documented precision layer. It follows the S2 audit
convention: every claim has a command, and no threshold is widened.

## Delivered

| Piece | Where | Verification |
|---|---|---|
| CN DOCX loader (五书 sections, page headers, `w:numPr` flags) | `internal/parser/cn_loader.go` | `TestCNLoaderAndParserParity` |
| CN 五书 grouping, body-anchor / page-header / claim-density tiers, INID fallback | `internal/parser/cn_sections.go` | `TestCNLoaderAndParserParity` |
| CN claim parser (`如权利要求N所述`, ranges, 或-lists, 前述权利要求中任一项) | `internal/parser/cn_claims.go` | `TestCNLoaderAndParserParity` |
| CN rules: 9 spec + 21 claims + 3 abstract + 3 drawings checks (36) | `internal/analysis/cn_*.go` | `TestCNTWFixturesMatchOracle`, `pixi run analyze:diff` |
| CN antecedent walker + spec-support (`专利法 §26 第4款`) | `internal/analysis/cn_walker.go` | `cn_unclear` byte-identical |
| TW DOCX loader (`【】` headers, Word claim numbering, 代表圖) | `internal/parser/tw_sections.go` | `TestTWLoaderAndParserParity` |
| TW claim parser (preamble-classified independence, quoted references) | `internal/parser/tw_sections.go` | `TestTWLoaderAndParserParity` |
| TW rules: 14 spec + 24 claims + 4 abstract + 2 drawings checks (44) | `internal/analysis/tw_*.go` | `TestCNTWFixturesMatchOracle` |
| TW antecedent walker (intro pool, reference capture, resolution, finding shape) + spec-support (5 tiers incl. symbol-table whitelist) | `internal/analysis/tw_walker.go` | `tw_ante` byte-identical (verify tile + 1 finding) |
| TW symbol table (ranges, letter prefixes) + `符號說明` consistency | `internal/parser/tw_sections.go`, `internal/analysis/tw_spec.go` | `TestTWLoaderAndParserParity` |
| D1 `numeralConsistency.amend` builders (CN + TW) | `internal/analysis/cn_spec.go`, `tw_spec.go` | `pixi run coverage` — registered key now has an emission site |
| CNIPA XML parser (cn-application-body, `p`/`claim`/`figref`, doc-page fallback) | `internal/parser/cnxml.go` | `TestParseCNIPAXML*` |
| CNIPA ZIP package routing | `internal/parser/cnxml.go` | `TestExtractCNXMLFromZIP*` |
| Unified input errors + container magic order | `internal/docx` (shared), `internal/parser/cnxml.go` | `TestParseCNIPAXMLErrors`, `TestExtractCNXMLFromZIPErrors` |
| Jurisdiction routing without `-jurisdiction` | `cmd/analyze/main.go` (`analyse`) | `TestInferJurisdiction`, `TestAnalyseRoutesWithoutJurisdictionFlag` |
| CN/TW positive + counter-example fixtures and full report snapshots | `oracle/fixtures/*` (see table below) | `pixi run analyze:diff` |
| Per-layer parity data (loader → document → claims) | `internal/pipeline/testdata/cn_tw_parity.json` | `tools/dump_cn_tw_parity.py`, parity tests |

## Evidence: every corpus byte matches the frozen oracle

```
$ pixi run analyze:diff
ok   cn_cycle (frozen contract error)
ok   cn_dtd (byte-identical)
ok   cn_ok (byte-identical)
ok   cn_rejects (byte-identical)
ok   cn_unclear (byte-identical)
ok   cn_xml (byte-identical)
ok   cn_zip (byte-identical)
ok   empty (byte-identical)
ok   epc_cycle (frozen contract error)
ok   epc_min (byte-identical)
ok   epc_xref (byte-identical)
ok   tw_ante (byte-identical)
ok   tw_cycle (byte-identical)
ok   tw_cycle2 (frozen contract error)
ok   tw_ok (byte-identical)
ok   tw_rejects (byte-identical)
ok   us_ab (byte-identical)
ok   us_big (byte-identical)
ok   us_clean (byte-identical)
ok   us_cycle (frozen contract error)
ok   us_notrans (byte-identical)
ok   us_noxref (byte-identical)
ok   us_self (byte-identical)
ok   us_table (byte-identical)
== analyze:diff: 24 passed, 0 failed ==
```

`byte-identical` is a `cmp` against `oracle/expected/fixtures/<name>.json`.
`cn_cycle` / `tw_cycle2` (with `us_cycle` / `epc_cycle`) are the frozen
*contract error* cases: a claim dependency loop makes the oracle raise
`RecursionError`, so `cmd/analyze` exits 3 with `PL_ERR:claim_cycle|…`.

The frozen oracle was refreshed from the pinned wheel
(`a2d9d43e…`) with the S1/S2 dependency pins; the previously frozen reports
are unchanged (`git diff oracle/expected/fixtures/` shows additions only).
S3 adds six report snapshots and one entity-expansion case:

| Fixture | Input | What it pins |
|---|---|---|
| `cn_rejects.docx` | CN 五书 | manual `[0001]` numbering, missing `。`, subject mismatch, no `一种` preamble |
| `tw_rejects.docx` | TW `【】` | bare `發明名稱` header, missing claim `。`, missing title |
| `tw_ante.docx` | TW `【】` + one un-introduced reference | `antecedentBasis.verify` tile, one `散熱模組` finding (pool 5, confidence 35 after the spec cross-check) |
| `cn_xml.xml` | CNIPA filing XML | XML section/claims/abstract/figure extraction |
| `cn_zip.zip` | converter package | ZIP entry discovery (`patent.xml` inside) |
| `cn_dtd.xml` | XML + internal DTD entity | entity expansion inside the XML boundary |

`tw_ante.docx` is the audit's counter-example: Python emits
`check.tw.claims.antecedentBasis.verify` with one finding, and the Go walker
reproduces that report byte for byte (term `散熱模組`, `reference_offset` 16,
`intros_pool_size` 5, `ancestor_claim_ids` `[2, 1]`).

## Evidence: the parsing layers agree before any rule runs

`TestCNLoaderAndParserParity` / `TestTWLoaderAndParserParity` pin the
intermediate facts against `tools/dump_cn_tw_parity.py` output:

- CN: Word sections (header text, paragraphs, `w:numPr` flags), tracked
  changes, detector reason, `CnPatentDocument` (title, five subsections,
  claims with dependencies + quoted references, abstract, paragraph numbers,
  figure refs/count, section strategies + order).
- TW: loader paragraphs + Word display numbers, `【】` classification, title
  precedence, symbol table entries, representative drawing, figure refs,
  paragraph numbers, `section_order`, bracketless headers, claims.

Both use the frozen corpus, so a parser change that shifts a section boundary
fails before it can quietly change a rule result.

## Evidence: coverage reconciled (runtime union, per key)

```
$ pixi run coverage
registry: 346 keys
Go implementation: 335 emitted (333 live, 13 registered-not-yet-ported, 2 unregistered)
oracle baseline: 341 emitted (341 live, 5 dead, 4 unregistered)
```

Definitions used by `cmd/coverage` (same family rule as `tools/coverage_python.py`):
a registered key is **live** when an emitted key is the same key, extends it
with a status suffix, or its family emits through a sub-topic key; **dead**
when nothing emits it; **unregistered** when an emitted key is absent from the
registry.

The 13 registered keys the Go core does not emit are **8 live + 5 dead**:

| # | Key | Class | Why it is not emitted |
|---|---|---|---|
| 1 | `check.cn.claims.subjectConsistencyParseUnclear` | live | Go emits the `.verify` sub-key the oracle emits (itself unregistered); the parent key is never emitted by either implementation |
| 2 | `check.tw.claims.subjectConsistencyParseUnclear` | live | same family rule, TW side |
| 3 | `check.epc.spec.figureRefConsistency.amend` | live | EPC G2 precision layer (S2 scope, unchanged by S3) |
| 4 | `check.epc.spec.figureRefConsistency.verify` | live | EPC G2 precision layer (S2 scope) |
| 5 | `check.epc.spec.numeralConsistency.amend` | live | EPC D1 not ported in S2; S5 precision item |
| 6 | `check.epc.spec.numeralConsistency.pass` | live | EPC D1 not ported in S2; S5 precision item |
| 7 | `check.epc.spec.numeralConsistency.verify` | live | EPC D1 not ported in S2; S5 precision item |
| 8 | `check.spec.numeralConsistency.amend` | live | US D1 amend tier; S2 ported the US D1 verify/pass behaviour |
| 9 | `check.cn.claims.connectionRelationships.pass` | dead | the check emits only the `.verify`/`.pass` sub-keys through the shared helper; the parent is never emitted by the oracle either |
| 10 | `check.cn.claims.connectionRelationships.verify` | dead | same |
| 11 | `check.tw.claims.connectionRelationships.pass` | dead | same |
| 12 | `check.tw.claims.connectionRelationships.verify` | dead | same |
| 13 | `check.tw.spec.symbolTablePresence.amend` | dead | the check only emits `.pass` (deferred to requiredSections) |

- **Unregistered (Go: 2)** — `check.cn.claims.subjectConsistencyParseUnclear.verify`,
  `check.tw.claims.subjectConsistencyParseUnclear.verify`. The oracle's own
  unregistered set has 4 entries (those two plus
  `check.epc.spec.figureRefConsistency.orphanedBrief.amend` /
  `.orphanedDetailed.amend`). The coverage gate allows the **oracle's 4** and
  fails on any other key; Go currently lands on 2 of the 4.
- S3 closes four previously-unemitted keys: TW `antecedentBasis.verify`, TW
  `specSupport.verify`, CN `numeralConsistency.amend`, TW
  `numeralConsistency.amend`. The D1 amend builders are real code paths
  (`buildCND1CheckItem` / `buildTWD1CheckItem`); the frozen wheel's call site
  is the ADVISORY `verify` tier, so amend is not emitted on the frozen corpus
  by either implementation — the key nevertheless has a reachable emission
  site, which is what the `live` classification records.
- Fixture check-item counts: CN 36 (9 spec / 21 claims / 3 abstract /
  3 drawings), TW 44 (14 / 24 / 4 / 2) — matching `oracle/expected/case_index.json`
  and the wheel re-run.

## Acceptance mapping

| Acceptance item | Evidence |
|---|---|
| CN/TW/ST.36 corpus L1+L2 zero diff, no diff outside the whitelist | `pixi run analyze:diff` 24/24; no whitelist entries were added |
| 4 jurisdiction routing, error copy, container magic order match Python | `cmd/analyze` routes US/EPC/CN/TW and CN `.xml`/`.zip`; `TestInferJurisdiction` / `TestAnalyseRoutesWithoutJurisdictionFlag` exercise the no-flag path; `internal/docx` `DetectContainer` + `InputErrorMessages` mirror `file_format` |
| CN/TW claims, dependency graph, antecedent/support, symbol table and all related rules | CN antecedent + §26 第4款 support (`cn_unclear`); TW antecedent + §26 第2項 support (`tw_ante`); all 36/44 check items byte-identical |
| Tables, revisions, numbering, XML entities and resource limits have automated tests | tables/revisions: `internal/docx` (`TestParagraphParity`, `TestResourceLimits`, `TestContainerSniffing`); numbering: `TestCNBackfillNumprClaimPrefixes`, `TestCNPresplitMidParagraphClaim` + loader parity; XML entities/limits: `TestParseCNIPAXMLInternalEntity`, `TestParseCNIPAXMLDepthLimit`, `TestParseCNIPAXMLEntityAmplification`, `TestExtractCNXMLFromZIPLimits` |
| PR + evidence complete, audit before stage 4 | this PR, `docs/s3-status.md` |

## Documented precision layers (not acceptance items)

These affect generalisation beyond the frozen corpus only. None changes a
fixture byte. Each is written down because hiding them would make the port look
more complete than it is.

1. **CN/TW D1 noun cleaning.** `cnHeadNoun` / `tw` pair extraction strips
   reference prefixes, quantifiers, conjunctions and a trailing-verb list. The
   oracle's `_cn_d1_head_noun` / `clean_noun_phrase_*` carry several hundred
   more measured lexeme guards (chemistry units, `第N` ordinal keys,
   interior-verb splits). The emission contract and the conservative filters
   (≥3 uses, ≥2 per name, disjoint CJK sets) are ported; a phrase the cleaner
   mis-cuts can only add a `verify` D1 finding, never hide one.
2. **CN antecedent walker depth.** Intro pool, reference capture, filters,
   confidence and the full diagnostics shape are ported (they are what
   `cn_unclear` pins). The oracle's R32/R52/R68 bridging, 該等 contamination
   pass and DYM Jaccard suggestions are not; residual direction is extra
   findings.
3. **TW antecedent walker depth.** The fixture-facing contract is ported end
   to end (pool with quantifier + bare-noun keys, prefix capture, exact /
   longest-prefix resolution, filters, symbol-table flags, confidence,
   diagnostics, ancestor enrichment) and `tw_ante` is byte-identical. The
   oracle's measured rescue tiers (R7 bare-noun, R9 possessive, R32/R52
   bridging, R61b/R61c symbol-table DYM and paren anchors, R66 predicate tails)
   are not ported. Residual direction is extra `verify` findings, never hidden
   ones; the `tipo_authoritative_anchor` field is emitted as `false` for the
   same reason (no paren-anchor silencing yet).
4. **TW specification support depth.** Five tiers (symbol table, normalized
   exact, raw exact, char window, numeral-stripped) and the inventory are
   ported; the oracle's `_normalize_for_spec_support_tw` cleaning cascade and
   `_build_inventory` filters are approximated. Residual direction: extra
   `verify` terms.
5. **TW/CN paragraph-ending word labels.** The Word display number is used
   when the loader supplied one; XML/legacy paths fall back to the internal
   ordinal, exactly like the oracle.
6. **XML charset.** The CNIPA parser accepts UTF-8 (the oracle's lxml also
   accepts a declared legacy charset). A non-UTF-8 payload is reported as
   `xml_malformed` rather than decoded; no frozen fixture uses one.
7. **XML entity policy.** Internal entities are expanded with a 1 MiB budget
   and depth 8; `SYSTEM` / `PUBLIC` external entities are refused. The oracle
   (lxml) also refuses external entities by default; the Go budget is a
   deliberate resource bound.
