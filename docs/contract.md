# ReportData contract

The Go type in `internal/contract` mirrors `patentlint.models.ReportData` as
frozen from patentlint 1.0.0. This document records the rules that are easy
to break silently.

## Top-level fields (declaration order)

```
jurisdiction, patent_type,
paragraph_count, total_claims, independent_count, dependent_count,
figure_count, abstract_word_count,
specification_checks, claims_checks, abstract_checks, drawings_checks,
claim_trees, antecedent_basis_issues, unsupported_terms,
likely_patent, patent_detection_reason, has_tracked_changes,
has_scanned_fallback, jurisdiction_mismatch, suggested_jurisdiction,
epc_unsupported_language, rubric_grade
```

23 fields. Order is the contract; `encoding/json` with a map would reorder it.

## Nullability

| Shape | Encoding |
|---|---|
| `str \| None` | `null` when absent; never omitted |
| `list[...] = Field(default_factory=list)` | `[]`, never `null` |
| `section_source_strategies: dict = {}` | `{}`, never `null` |
| `reference=""` | `""` is a real value, not null |

The Go model uses pointers for nullable fields and non-nil empty slices for
list fields. `TestEmptyShellMatchesOracle` asserts all of this at once.

## CheckItem

Eight fields, in order: `status`, `message`, `message_key`, `details`,
`details_key`, `details_params`, `reference`, `diagnostics`.

There is **no span/offset field** in the current contract. `status` is one of
`pass` / `verify` / `amend`; UI labels (PASS / REVIEW / FIX) are not contract
values.

## Serialization rules (`internal/jsonenc`)

| Rule | Behaviour | Why the standard library is insufficient |
|---|---|---|
| HTML escaping | `<`, `>`, `&` are emitted literally | `encoding/json` escapes them by default |
| U+2028 / U+2029 | emitted literally | `encoding/json` escapes them even with `SetEscapeHTML(false)` |
| Map order | insertion order | `encoding/json` sorts map keys |
| Float | Python `repr` rules (below) | Go's shortest formatting differs |
| Non-finite floats | `null` | pydantic 2.10.5 emits `null` for NaN and ±Inf |

### pyFloat

Measured against pydantic 2.10.5 (`oracle/expected/float_probes.json`):

| Python value | Encoded |
|---|---|
| `20.0` | `20.0` |
| `0.00001` | `0.00001` |
| `1e-06` | `1e-6` |
| `1e+15` | `1000000000000000.0` |
| `1e+16` | `1e16` |
| `1.7976931348623157e+308` | `1.7976931348623157e308` |
| `nan`, `inf`, `-inf` | `null` |

Rules: shortest round-trip digits; fixed notation while the decimal exponent
is in `[-5, 15]`, scientific otherwise; integral fixed values get `.0`; the
exponent carries no `+` and no zero padding.

`effective_weight` is the field that actually triggers this path in a real
report; the golden tests cover it through `reportdata_full.json`.

## Adding a field

1. Regenerate the oracle (`pixi run oracle:refresh`) with the new contract.
2. Add the field to the Go struct **in declaration order**.
3. Update `AppendTo`, the loader, and `docs/contract.md` together.
4. `pixi run test` must pass without touching expected bytes.
