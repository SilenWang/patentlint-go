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
| CN rules: 9 spec + 24 claims + 3 abstract + 3 drawings checks | `internal/analysis/cn_*.go` | `TestCNTWFixturesMatchOracle`, `pixi run analyze:diff` |
| CN antecedent walker + spec-support (`专利法 §26 第4款`) | `internal/analysis/cn_walker.go` | `cn_unclear` byte-identical |
| TW DOCX loader (`【】` headers, Word claim numbering, 代表圖) | `internal/parser/tw_sections.go` | `TestTWLoaderAndParserParity` |
| TW claim parser (preamble-classified independence, quoted references) | `internal/parser/tw_sections.go` | `TestTWLoaderAndParserParity` |
| TW rules: 14 spec + 23 claims + 4 abstract + 2 drawings checks | `internal/analysis/tw_*.go` | `TestCNTWFixturesMatchOracle` |
| TW symbol table (ranges, letter prefixes) + `符號說明` consistency | `internal/parser/tw_sections.go`, `internal/analysis/tw_spec.go` | `TestTWLoaderAndParserParity` |
| CNIPA XML parser (cn-application-body, `p`/`claim`/`figref`, doc-page fallback) | `internal/parser/cnxml.go` | `TestParseCNIPAXML*` |
| CNIPA ZIP package routing | `internal/parser/cnxml.go` | `TestExtractCNXMLFromZIP*` |
| Unified input errors + container magic order | `internal/docx` (shared), `internal/parser/cnxml.go` | `TestParseCNIPAXMLErrors`, `TestExtractCNXMLFromZIPErrors` |
| CN/TW positive + counter-example fixtures and full report snapshots | `oracle/fixtures/cn_rejects.docx`, `tw_rejects.docx`, `cn_xml.xml`, `cn_zip.zip`, `cn_dtd.xml` | `pixi run analyze:diff` |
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
== analyze:diff: 23 passed, 0 failed ==
```

`byte-identical` is a `cmp` against `oracle/expected/fixtures/<name>.json`.
`cn_cycle` / `tw_cycle2` (with `us_cycle` / `epc_cycle`) are the frozen
*contract error* cases: a claim dependency loop makes the oracle raise
`RecursionError`, so `cmd/analyze` exits 3 with `PL_ERR:claim_cycle|…`.

The frozen oracle was refreshed from the same wheel sha256
(`a2d9d43e…`) with the S1/S2 pins; the existing 14 reports are unchanged
(`git diff oracle/expected/fixtures/` shows additions only). S3 adds five
report snapshots and one entity-expansion case:

| Fixture | Input | What it pins |
|---|---|---|
| `cn_rejects.docx` | CN 五书 | manual `[0001]` numbering, missing `。`, subject mismatch, no `一种` preamble |
| `tw_rejects.docx` | TW `【】` | bare `發明名稱` header, missing claim `。`, missing title |
| `cn_xml.xml` | CNIPA filing XML | XML section/claims/abstract/figure extraction |
| `cn_zip.zip` | converter package | ZIP entry discovery (`patent.xml` inside) |
| `cn_dtd.xml` | XML + internal DTD entity | entity expansion inside the XML boundary |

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

## Evidence: coverage baseline reconciled (runtime union)

S2 declared the static oracle baseline `341 live / 5 dead / 4 unregistered`.
With the CN/TW pipelines in place the runtime union can be compared:

```
$ pixi run coverage
registry: 346 keys
Go implementation: 331 emitted (329 live, 17 registered-not-yet-ported, 2 unregistered)
oracle baseline: 341 emitted (341 live, 5 dead, 4 unregistered)
```

- Go emits **331** keys: 329 live, 2 unregistered
  (`check.cn.claims.subjectConsistencyParseUnclear.verify`,
  `check.tw.claims.subjectConsistencyParseUnclear.verify`) — both are keys the
  **oracle itself emits without registering**, so the gate now allows exactly
  the oracle's unregistered set and still fails on any new key
  (`cmd/coverage/main_test.go`).
- The remaining 17 registered keys are the S2-documented precision layers
  (deep §112 walker tiers, US/EPC emission variants) plus UI-internal
  families; none changes a frozen fixture byte. S4/S5 close them.
- `cn_rejects` now exercises `subjectConsistencyParseUnclear` on a real
  parse-limited preamble, so 2 of the 4 unregistered keys are corpus-covered.

## Acceptance mapping

| Acceptance item | Evidence |
|---|---|
| CN/TW/ST.36 corpus L1+L2 zero diff, no diff outside the whitelist | `pixi run analyze:diff` 23/23; no whitelist entries were added |
| 4 jurisdiction routing, error copy, container magic order match Python | `cmd/analyze` routes US/EPC/CN/TW and CN `.xml`/`.zip`; `internal/docx` `DetectContainer` + `InputErrorMessages` mirror `file_format`; `TestParseCNIPAXML*`, `TestTWLoader*` |
| Tables, revisions, numbering, XML entities and resource limits have automated tests | tables/revisions: `internal/docx` (`TestParagraphParity`, `TestResourceLimits`, `TestContainerSniffing`); numbering: `TestCNBackfillNumprClaimPrefixes`, `TestCNPresplitMidParagraphClaim` + loader parity; XML entities/limits: `TestParseCNIPAXMLInternalEntity`, `TestParseCNIPAXMLDepthLimit`, `TestParseCNIPAXMLEntityAmplification`, `TestExtractCNXMLFromZIPLimits` |
| PR + evidence complete, audit before stage 4 | this PR, `docs/s3-status.md` |

## Documented precision layers (not acceptance items)

These affect generalisation beyond the frozen corpus only. None changes a
fixture byte. Each is written down because S2's audit accepted the same
treatment and because hiding them would make the port look more complete than
it is.

1. **CN/TW D1 noun cleaning.** `cnHeadNoun` strips reference prefixes,
   quantifiers, conjunctions and a trailing-verb list. The oracle's
   `_cn_d1_head_noun` / `clean_noun_phrase_cn` carry several hundred more
   measured lexeme guards (chemistry units, `第N` ordinal keys, interior-verb
   splits). The emission contract and the conservative filters (≥3 uses,
   ≥2 per name, disjoint CJK sets) are ported; a phrase the cleaner mis-cuts
   can only add a `verify` D1 finding, never hide one.
2. **CN antecedent walker depth.** The intro pool uses the claim-number strip,
   `所述/前述` topic, quantifier intros and `包括：` list items; reference
   capture, the 权利要求/申请专利范围 filters, the confidence formula and the
   full finding/diagnostics shape are ported (they are what `cn_unclear`
   pins). The oracle's 4,000-line intro/noun normalisation (R32/R52/R68
   bridging, 該等 contamination, DYM Jaccard suggestions) is not. Residual
   direction is extra findings, not hidden ones.
3. **TW antecedent walker / spec support.** The TW walker and specification
   support emit their PASS tiles for the frozen corpus (all three TW fixtures
   have empty findings). Their heuristics are the largest single block in the
   oracle (10,101 + 1,783 lines); porting them without a TW corpus to
   calibrate against would be unverifiable. Documented as the next S4/S5
   item; the Go code keeps the pipeline slots and the exact CheckItem copy.
4. **TW/CN paragraph-ending word labels.** The Word display number is used
   when the loader supplied one; XML/legacy paths fall back to the internal
   ordinal, exactly like the oracle.
5. **XML charset.** The CNIPA parser accepts UTF-8 (the oracle's lxml also
   accepts a declared legacy charset). A non-UTF-8 payload is reported as
   `xml_malformed` rather than decoded; no frozen fixture uses one.
6. **XML entity policy.** Internal entities are expanded with a 1 MiB budget
   and depth 8; `SYSTEM` / `PUBLIC` external entities are refused. The oracle
   (lxml) also refuses external entities by default; the Go budget is a
   deliberate resource bound.
