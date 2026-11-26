# Frozen oracle

Everything downstream is measured against the artifacts described here. If a
number changes, the oracle changed and the migration must be re-baselined.

## Pinned inputs

| Item | Value |
|---|---|
| Wheel | `patentlint-1.0.0-py3-none-any.whl` |
| Wheel sha256 | `a2d9d43e1303d07f5edecd18659a52c6241b3a11cd920fd2e0e5b656b4f1e8da` |
| Python source size | 53 modules, 46,566 lines |
| Oracle runtime | CPython 3.12.7 |
| pydantic | 2.10.5 |
| python-docx | 1.2.0 |
| snowballstemmer | 2.2.0 |
| Go toolchain | 1.26.7 (UCD 15, matches CPython 3.12) |
| Fixtures | 24 files (21 DOCX, 1 CNIPA XML, 1 converter ZIP, 1 XML with an internal DTD entity), sha256 per file in `MANIFEST.json` |

The pydantic pin is load-bearing: 2.14.x formats `1e16` as `1e+16`, while
2.10.5 emits `1e16`. `pixi.toml` sets `PYTHONNOUSERSITE=1` so a host-installed
pydantic cannot leak into the oracle environment.

## Normalization

`oracle/generate_oracle.py` serializes with `ReportData.model_dump_json()` and
appends one `\n`. Nothing else is normalized:

- key order is the pydantic declaration order and **is part of the contract**;
- `null`, `[]`, `{}` and `""` are distinct and preserved;
- floats use pydantic's shortest round-trip format.

`oracle/expected/reportdata_empty.json` is the contract skeleton; the Go
`ReportData` with zero values must reproduce it byte for byte.

## Frozen cases

| File | Content |
|---|---|
| `reportdata_empty.json` | 23 top-level fields at defaults |
| `reportdata_full.json` | every field populated, including nested rubric, ordered maps and nullable flags |
| `float_probes.json` | 21 float encodings, including NaN/±Inf → `null` |
| `fixtures/*.json` | 20 normalized reports (one per non-error fixture) |
| `case_index.json` | input/output sha256, check-item counts, rubric letter |

### CNIPA ST.36 fixtures

S3 adds the CN XML/ZIP routes to the frozen corpus:

- `cn_xml.xml` — CNIPA filing XML (`cn-application-body`, `description`,
  `cn-claims`, `cn-abstract`, `cn-drawings`), route `CN` + `.xml`.
- `cn_zip.zip` — the same XML inside a converter package (`patent.xml`),
  route `CN` + `.zip`.
- `cn_dtd.xml` — an internal DTD entity (`<!ENTITY mark "…">`) referenced from
  `<invention-title>`; pins the entity-expansion boundary.

### Error cases

Four fixtures produce a `RecursionError` in the oracle because they encode a
claim dependency cycle: `cn_cycle`, `epc_cycle`, `tw_cycle2`, `us_cycle`.
`case_index.json` records them with `outcome: "recursion_error"`,
`error_type`, and the CPython recursion limit (1000). They are part of the
frozen behaviour, not fixture failures: S2 must reproduce the same failure
boundary, and any future change to that boundary is an oracle version change.

## Regenerating

```bash
export PATENTLINT_WHEEL=/path/to/patentlint-1.0.0-py3-none-any.whl
pixi run oracle:refresh     # verifies sha256, reinstalls the wheel, rewrites expected/
pixi run oracle:test        # Go contract output vs. frozen expected/
```

`oracle:refresh` must be run with the pinned pydantic; the script aborts on any
other version.
