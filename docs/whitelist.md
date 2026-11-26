# Difference whitelist — format, signature and current state

`docs/whitelist.json` lists differences that a reviewer has accepted. The
comparators (`internal/reportdiff`, `web/lib/reportdiff.js`) only absorb a
difference when the matching entry carries `signed_off_by`; an entry without a
signature is documentation and the difference is still reported as
unclassified.

## Current state

```json
[]
```

- Frozen corpus: **0 entries**, because all 27 fixtures are byte-identical
  (`pixi run analyze:diff` 27/27, `pixi run s5:regression` 23/23 reports,
  4/4 contract errors, 0 unclassified).
- Nothing to sign off for this release candidate.
- Off-corpus residuals (`docs/known-differences.md` KD-001…KD-008) are **not**
  whitelist entries: they do not occur in the corpus, they are display-only or
  environment limits, and the comparators never see them unless the corpus is
  extended.

## Entry format

```json
[
  {
    "path": "claims_checks[*].status",
    "kind": "changed",
    "reason": "S3 audit: Go emits verify where the reference emits pass for a bare term",
    "ticket": "SIL-1027",
    "signed_off_by": "Sylens Wong"
  }
]
```

| Field | Required | Meaning |
|---|---|---|
| `path` | yes | Dot path as the comparator prints it: `checks[3].status`, `rubric.score`, `$` for a root/serialization difference |
| `kind` | no | `changed`, `added`, `removed` or `any`; omitted means any |
| `reason` | yes | One sentence a reviewer can judge; no "known issue" placeholders |
| `ticket` | recommended | Issue that records the decision |
| `signed_off_by` | **yes** | A named approver; empty/absent means the entry does not absorb |

Path wildcards: `*` matches one object key, `[*]` one array index, and a
trailing `.**` matches that subtree. Examples:

- `claims_checks[*].diagnostics` — any claim check's diagnostics object
- `rubric.**` — the whole rubric subtree
- `$` — bytes differ but the decoded trees are equal (key order / float
  spelling)

## How a difference gets whitelisted

1. Reproduce it: `pixi run reportdiff:diff` is not a task; use
   `pixi run go run ./cmd/reportdiff -left <go.json> -right <python.json>` or
   the browser dual-run view.
2. Write the entry, run the comparator again, confirm the difference moves from
   `unclassified` to `whitelisted`.
3. Get the approver's name into `signed_off_by`. Do not sign your own
   implementation's differences.
4. Record the decision in the issue and, if it is user-visible, in
   `docs/known-differences.md`.
5. Re-run `pixi run s5:regression`; the report's `whitelist.signed_entries`
   must match the intended count.

## What must never be whitelisted

- A missing finding or a wrong claim attribution on the frozen corpus. Those
  are contract failures; fix the implementation or change the oracle in a
  separate version change.
- A blanket `**` path. The wildcard exists for a reviewed subtree, not to
  silence a class of differences.
- Anything without a named approver.
