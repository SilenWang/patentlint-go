# S5 — dual run, difference attribution and release candidate

S5 closes the migration: it adds the dual-run path, the corpus-wide regression
and attribution report, the delivery documents, the release candidate build and
the final acceptance evidence. It changes no analysis behaviour — the frozen
corpus is still byte-identical.

## Deliverables and evidence

| Deliverable | Where | Evidence |
|---|---|---|
| Dual-run comparator (Go + browser) | `internal/reportdiff`, `cmd/reportdiff`, `web/lib/reportdiff.js` | `pixi run dualrun:diff` — 13/13 |
| Pyodide dual-run switch, difference report | `web/dualrun.js`, `index.html`, `window.PatentLint.dualRun` | `pixi run dualrun:web` — 11/11 |
| Full-corpus regression + attribution | `cmd/s5report` | `pixi run s5:regression` → `docs/evidence/s5/regression.json` |
| Off-corpus locative matrix | `internal/locativematrix`, `cmd/locative` | `pixi run s5:locative` → `docs/evidence/s5/locative-matrix.json` |
| Whitelist with signatures | `docs/whitelist.json`, `docs/whitelist.md` | empty and signed-rule enforced by both comparators |
| Licences / attribution / NOTICE | `NOTICE`, `docs/licenses.md` | `pixi run licenses:check` |
| Known differences, migration limits | `docs/known-differences.md`, `docs/migration-limits.md` | KD-001…KD-008 |
| Operational docs | `docs/runbook.md` | release / update / rollback / incident table |
| Release candidate, changelog | `CHANGELOG.md`, `docs/release-notes-1.0.0-rc.1.md`, `pixi.toml` version `1.0.0-rc.1` | `S5_VERSION=1.0.0-rc.1 pixi run web:build` |
| Incident drill | `scripts/rollback-drill.mjs` | `pixi run s5:drill` → `docs/evidence/s5/rollback-drill.json` |

## Acceptance mapping

| Acceptance item | Result | Evidence |
|---|---|---|
| Zero differences outside the whitelist on the agreed corpus | 27 fixtures: 23 reports byte-identical, 4 frozen contract errors reproduced, 0 unclassified differences | `docs/evidence/s5/regression.json` |
| Every difference attributable | comparator reports field path + kind; whitelist needs a signature; off-corpus residuals classified | `docs/evidence/s5/dualrun-diff.json`, `docs/evidence/s5/locative-matrix.json` |
| Rollback drill passes | broken release does not activate (7/7); core/pdf roll back independently (7/7) | `docs/evidence/s5/rollback-drill.json` |
| Licences and NOTICE complete | every Go module has an entry | `pixi run licenses:check` |
| Final docs for user-visible features, offline boundary, error copy, known limits | release notes + migration limits + known differences | `docs/release-notes-1.0.0-rc.1.md` |

## Numbers

### Regression (`s5:regression`)

- 27 fixtures; 23 reports, 4 contract errors.
- 23/23 reports byte-identical; 0 differences; 0 whitelisted; 0 unclassified.
- 0 check-item count mismatches; 0 rubric-letter mismatches.
- `docs/whitelist.json`: 0 entries (nothing to sign).

### Off-corpus matrix (`s5:locative`)

- 120 cases (6 nouns × 10 locative/connection verbs × CN/TW).
- `wei_residual`: **0** — the S3-audited 7/120 `位` residual is not reproducible
  on `main@9f76520` (KD-001, closed).
- `verb_residual`: 32 — 16 `耦接` (deliberate, KD-003), 8 `设于`, 8 `穿设于`
  (KD-002, display only).
- `clean`: 48; `no_finding`: 40.

### Dual run

- `dualrun:diff`: 23/23 reports self-compare clean; injected difference
  attributed to the same path by JS and Go (`claims_checks[13].status`);
  unsigned whitelist refused by both; number spelling and key-order-only
  changes reported. 13/13 checks.
- `dualrun:web`: panel present, off by default, `pyodide_not_configured`,
  `pyodide_load_failed` and `python_wheel_name_invalid` structured, analyzer
  usable afterwards, no unexpected console errors. The Pyodide-free compare
  tail also runs in Chromium: a byte-identical stub yields `identical`, and the
  frozen `cn_ok` oracle text yields the 5 expected `effective_weight` spelling
  differences. 11/11 checks.
- A live Pyodide run is not part of the harness (KD-004); it was exercised
  manually in ego-browser: `cn_ok` / `us_clean` / `tw_ok` complete and report
  the same 5 spelling differences, 0 errors.

### Incident drill (`s5:drill`)

- broken release: 7/7 PASS, old release remains offline-capable (131 s).
- independent rollback: 7/7 PASS (2.5 s).

### Release-candidate browser re-run (`1.0.0-rc.1`)

`S4_EVIDENCE=docs/evidence/s5/s4-recheck pixi run web:test` on the RC build
(`S5_VERSION=1.0.0-rc.1 pixi run web:build`, core 9,890,093 B):

| M8 row | M8 v1 gate | Measured | Result |
|---|---:|---:|---|
| core gzip | ≤ 3.0 MiB | 2,574,051 B | pass |
| first-load transfer | ≤ 3.6 MiB | 2,657,559 B | pass |
| cold start (4×, warm cache) | ≤ 3,000 ms | 286 ms | pass |
| `cn_ok` (4×) | ≤ 1,500 ms | 24 ms | pass |
| 600-paragraph draft (4×) | ≤ 15,000 ms | 9,251 / 8,794 / 8,933 ms | pass |
| cancel settles | ≤ 5,000 ms | 254 ms | pass |
| longest main-thread block | < 500 ms | 51 ms | pass |
| heap growth, three long runs | < 64 MiB | 0 B (page JS heap) | pass |

42/42 checks, 0 failures, 0 console errors; offline reload 229 ms; PDF package
0 requests before export, 1 on export, 13,050 B print view. Evidence:
`docs/evidence/s5/s4-recheck/evidence.json`. This is a re-run of the S4 harness
on the release candidate, not a replacement for the S4 evidence.

## M8 gate — v1 approved 2026-11-26

S5 initially found no user-issued number, device profile or network profile.
Sylens Wong then chose **Accept** in SIL-1025 comment
`01a2186a-0f26-7590-84d7-171757af03e2` (2026-11-26), so the S4 table is now
**M8 v1** with every threshold and the measurement profile unchanged
(`docs/m8-gate.md`). The release candidate is measured against M8 v1 and passes
every row. Changing a threshold is a new M8 version, not an edit.

## Re-run

```bash
pixi install
pixi run test
pixi run vet
pixi run analyze:diff              # 27/27
pixi run oracle:test
pixi run coverage                  # 333 emitted / 331 live
pixi run s5:regression
pixi run s5:locative
pixi run dualrun:diff
pixi run licenses:check
S5_VERSION=1.0.0-rc.1 pixi run web:build
pixi run web:wasm-check
pixi run web:test                  # 42 S4 browser checks, M8 v1 gate
pixi run dualrun:web
pixi run s5:drill
```
