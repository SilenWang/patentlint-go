# M8 performance gate — v1, approved 2026-11-26

**Status: approved.** Sylens Wong accepted the S4 proposal unchanged as
**M8 v1** on 2026-11-26, in SIL-1025 comment
`01a2186a-0f26-7590-84d7-171757af03e2` ("Accept"). The thresholds, measurement
profile and method below are exactly the S4 proposal — no number changed when
it was approved. The gate is enforced by `scripts/e2e-web.mjs`; `pixi run web:test`
fails on any measured value beyond a limit.

SIL-1029 required the browser build to "meet the M8 gate or a user-confirmed
adjusted threshold". No numeric definition existed in SIL-1025, SIL-1029, the
squad briefs or the repository, so S4 wrote the table below, measured against
it and asked for a decision. M8 v1 is that decision.

## M8 v1 thresholds

Profile: headless Chrome, 4× CPU throttle, 412×915 @ DPR 2.625, gzip static
host. This approximates a mid-range phone rather than a desktop.

| ID | Metric | Gate | Measured (S4) | Result |
|---|---|---|---|---|
| M8.1 | Browser core, gzip | ≤ 3.0 MiB (3,145,728 B) | 2,574,062 B | pass |
| M8.2 | First-load transfer (shell + core + PDF, gzip) | ≤ 3.6 MiB (3,774,873 B) | 2,639,603 B | pass |
| M8.3 | Cold start to analyzer ready (4× throttle, warm cache) | ≤ 3,000 ms | 267 ms | pass |
| M8.4 | `cn_ok` analysis (4× throttle) | ≤ 1,500 ms | 23 ms | pass |
| M8.5 | 600-paragraph / 27,205-word draft (4× throttle) | ≤ 15,000 ms | 9,100 ms | pass |
| M8.6 | Cancel settles | ≤ 5,000 ms | 255 ms | pass |
| M8.7 | Longest single main-thread block during analysis | < 500 ms | 51 ms | pass |
| M8.8 | Heap growth across three identical long runs | < 64 MiB | 0 B (page JS heap) | pass |

The S5 release-candidate re-run measured 2,574,051 B / 2,657,559 B / 286 ms /
24 ms / 9,251 ms / 254 ms / 51 ms / 0 B on the same profile; every row stays
inside the gate (M8.6 is the cancel-settle time, M8.7 the worst main-thread
gap). See `docs/evidence/s5/s4-recheck/evidence.json`.

Not gated, but bounded and evidenced:

- A 24 MiB unpunctuated draft is stopped by the 30 s analysis timeout, the
  page stays interactive (50 ms worst gap), and the next analysis succeeds.
  A 6 MiB adversarial draft completes in 25.2 s. This is a guard, not a
  throughput target.
- Abnormally shaped inputs (truncated, encrypted, zip-bomb, oversize, claim
  cycle) return structured errors in ≤ 90 ms.
- Offline reload reaches the analyzer in 240 ms on the same cached profile.

## How it is measured

- Sizes come from `web/release.json` (`bytes`, `gzipBytes`, produced by
  `scripts/web_release.py`) and from the evidence server's byte ledger, which
  counts gzip bodies actually served on the first load.
- Times are wall-clock in the page around `PatentLint.analyze`, plus the
  worker's own `meta.workerElapsedMs`.
- Main-thread responsiveness is a 50 ms interval timer; the reported value is
  the largest gap while the worker runs.
- Heap is `performance.memory.usedJSHeapSize` sampled after each run. The
  worker does not expose `performance.memory` in Chrome, and WASM linear memory
  is not readable from page JavaScript, so this gate tests leak growth, not
  peak resident memory.
- The long draft is generated per run by `scripts/gen_stress_docx.py`; it is not
  committed and is not part of the oracle.

## Change control

M8 v1 is a product commitment. Changing a threshold, the device profile or the
network profile is a **new M8 version**, not an edit:

1. Get the owner's decision on the new numbers/profile (an issue comment is
   enough; record it here).
2. Update the constant block at the top of `scripts/e2e-web.mjs` and this table
   in the same commit.
3. Re-run `pixi run web:test`, attach the evidence, and state any release that
   shipped under the previous version.
4. Bump the version label in this document (`M8 v2`, …) and list the affected
   release notes.
