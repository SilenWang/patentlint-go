# M8 performance gate — proposed, pending user confirmation

> **S5 status (2026-11-26): still unconfirmed.** S5 re-checked SIL-1025, SIL-1029
> and SIL-1027 (body and every comment thread) for a user-issued M8 number,
> device profile or network profile. None exists: every mention is the S4
> proposal below, and the S4 audit explicitly handed "正式 M8 数值" to the user
> before S5 sign-off. S5 therefore records this table as the **working gate used
> for release-candidate evidence**, not as an approved product requirement. The
> release candidate cannot be signed as final until the user picks one of:
>
> 1. **accept** the table below as M8 v1 (it has headroom over every measured
>    value and is enforced by `scripts/e2e-web.mjs`);
> 2. **replace** it with real numbers plus a device/network profile, after which
>    `pixi run web:test` must be re-run and the table/constant block updated;
> 3. **defer**: record that v1.0.0-rc.1 ships under the working gate with this
>    limitation documented in `docs/release-notes-1.0.0-rc.1.md`.
>
> Codes, tests and the PWA package do not depend on which option is chosen; the
> choice governs the final acceptance statement and the support matrix, not the
> implementation.

SIL-1029 requires the browser build to "meet the M8 gate or a user-confirmed
adjusted threshold". No numeric M8 definition exists in SIL-1025, SIL-1029, the
squad briefs, or the repository; the only reference is the phrase "the real
budget is S4's" in `docs/s3-status.md`. Rather than silently invent a pass/fail
claim, S4 proposes the table below, measures against it, and asks the user to
confirm or replace it. `scripts/e2e-web.mjs` fails if a measured value exceeds
the provisional gate.

## Proposed thresholds

Profile: headless Chrome, 4× CPU throttle, 412×915 @ DPR 2.625, gzip static
host. This approximates a mid-range phone rather than a desktop.

| ID | Metric | Proposed gate | Measured (S4) | Result |
|---|---|---|---|---|
| M8.1 | Browser core, gzip | ≤ 3.0 MiB (3,145,728 B) | 2,574,062 B | pass |
| M8.2 | First-load transfer (shell + core + PDF, gzip) | ≤ 3.6 MiB (3,774,873 B) | 2,639,603 B | pass |
| M8.3 | Cold start to analyzer ready (4× throttle, warm cache) | ≤ 3,000 ms | 267 ms | pass |
| M8.4 | `cn_ok` analysis (4× throttle) | ≤ 1,500 ms | 23 ms | pass |
| M8.5 | 600-paragraph / 27,205-word draft (4× throttle) | ≤ 15,000 ms | 9,100 ms | pass |
| M8.6 | Cancel settles | ≤ 5,000 ms | 255 ms | pass |
| M8.7 | Longest single main-thread block during analysis | < 500 ms | 51 ms | pass |
| M8.8 | Heap growth across three identical long runs | < 64 MiB | 0 B (page JS heap) | pass |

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

## Open question

If the user has a different M8 number (for example a specific device, a network
profile, or a peak-memory ceiling), replace the constant block at the top of
`scripts/e2e-web.mjs` and this table, then rerun `pixi run web:test`. The current
table is the implementer's proposal with headroom above the first measurements,
not a confirmed product requirement.
