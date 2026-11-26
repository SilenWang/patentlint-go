# S4 — offline-installable browser build

S4 turns the Go/WASM analysis core from S1–S3 into an installable, offline PWA.
The analysis behaviour is unchanged: every frozen report is still byte-identical
to the oracle, and the `analyze:diff` / `oracle:test` / coverage baselines are
the same as S3. This document records the browser architecture, the resource
bounds, the package/update/rollback model, the measured numbers and how to
re-run them.

The numeric performance gate was not defined in SIL-1029 or anywhere else in
the workspace, so S4 wrote the table in `docs/m8-gate.md` and asked for a
decision. Sylens Wong approved it unchanged as **M8 v1** on 2026-11-26 (SIL-1025
comment `01a2186a-0f26-7590-84d7-171757af03e2`).

## What is new

| Area | Files |
|---|---|
| Shared analysis routing (CLI + WASM) | `internal/analyze/analyze.go` |
| Browser envelope, error codes, input cap | `internal/wasmapi/api.go`, `api_test.go` |
| `GOOS=js GOARCH=wasm` entry points | `cmd/pwa/main.go`, `cmd/pwa/main_stub.go` |
| App shell / worker / service worker | `web/index.html`, `web/app.js`, `web/app.css`, `web/worker.js`, `web/sw.template.js` |
| Lazy print/PDF package | `web/pdf/report.js` |
| Manifest + icons | `web/manifest.webmanifest`, `web/icons/`, `scripts/make-icons.py` |
| Build / serve / evidence tooling | `scripts/web-build.sh`, `scripts/web-serve.py`, `scripts/web_release.py`, `scripts/e2e-web.mjs`, `scripts/web-update-check.mjs`, `scripts/web-rollback-check.mjs`, `scripts/web-wasm-check.mjs`, `scripts/gen-adversarial.py` |
| Evidence | `docs/evidence/s4/evidence.json` + six screenshots |

The CLI now delegates to `internal/analyze`; `cmd/analyze` keeps its exit code
and output bytes. `internal/wasmapi` is the only browser-specific contract and
is covered by Go tests (oracle parity for all 23 report fixtures, structured
errors for empty/PDF/RTF/legacy/encrypted/truncated/zip-bomb/oversize, panic
recovery, claim cycle).

## Worker protocol

The tab owns the UI and the data; the worker owns WASM. Cancellation and
timeout are main-thread decisions because synchronous WASM cannot be
interrupted from inside the worker: the main thread terminates the worker and
starts a fresh one.

```
main → worker   {type:"init", coreUrl, wasmExecUrl, coreSha256, coreVersion}
main → worker   {type:"analyze", id, bytes: ArrayBuffer (transferred), filename, jurisdiction}
worker → main   {type:"ready", build, version, initMs}
worker → main   {type:"progress", id, stage}
worker → main   {type:"result", id, envelope}
worker → main   {type:"internal-error", id, error}
```

Envelope (from `internal/wasmapi`):

```json
{"ok": true, "report": {...ReportData...}, "meta": {"build": "...", "inputBytes": 0, "elapsedMs": 0, "reportSha256": "...", "jurisdiction": "US"}}
{"ok": false, "error": {"code": "encrypted_office", "message": "...", "details": {...}}}
```

Error codes are the frozen upstream input errors (`empty_file`,
`pdf_not_docx`, `rtf_not_docx`, `legacy_doc`, `encrypted_office`,
`zip_limit_exceeded`, `not_word_package`, `unsupported_file_type`,
`unknown_jurisdiction`, `claim_cycle`) plus `input_too_large` and
`internal_error`. `reportSha256` is the SHA-256 of the exact report bytes the
CLI would write, so the browser path inherits the oracle assertion.

## Resource bounds

| Bound | Value | Where |
|---|---|---|
| Input file before it reaches WASM | 16 MiB | `wasmapi.MaxInputBytes`, mirrored by the drop zone |
| Analysis wall-clock timeout | 30 s | `app.js`; worker is terminated on expiry |
| Worker start timeout | 20 s | `app.js` |
| Cancel | immediate worker termination | `app.js` |
| DOCX part / total / entries | 32 MiB / 128 MiB / 1024 | `internal/docx.DefaultLimits` |
| One regex match | 5 s | `internal/rx.Timeout` |
| PDF package | loaded only on first export | `web/pdf/report.js` |

The zip-bomb, truncated, encrypted, oversize and claim-cycle cases all return a
structured error and leave the page interactive; see the evidence below. The
24 MiB unpunctuated draft cannot finish inside the bound: the page settles on
the `timeout` error at 30.0 s, stays responsive (50 ms worst gap), and a clean
analysis succeeds immediately afterwards. The 6 MiB adversarial draft does
finish (25.2 s), which is the catastrophic-regex guard doing its job without
tripping the hard limit.

## Packages, cache layout and updates

`S4_VERSION=s4.0.0 pixi run web:build` produces (the version string is
embedded in the artifacts, so the numbers below correspond to `s4.0.0`; the
default `s4-<short sha>` build differs by a few bytes):

```
web/dist/core-<version>.wasm      9,890,087 B raw / 2,574,062 B gzip
web/dist/wasm_exec-<version>.js         16,992 B
web/dist/pdf-report-<version>.js         9,320 B raw / 3,555 B gzip
web/release.json                  app/core/pdf version + sha256 + bytes + gzipBytes
web/sw.js                         generated from sw.template.js with a release id
```

`release.json` is the only pointer the page reads. It names the current core
and PDF artifacts, their SHA-256, and the previous package pair. The worker
re-hashes `core.wasm` with `crypto.subtle` before instantiation and refuses a
mismatch (`integrity_error`).

Caches are namespaced per release:

```
pl-shell-<release-id>   shell + release.json
pl-core-<release-id>    core + wasm_exec
pl-pdf-<release-id>     pdf-report
```

A new service worker fetches every artifact before writing any cache, then
writes into its own release-namespaced caches. A failed install therefore
cannot overwrite the active release's caches; the old worker keeps serving.
Activation claims clients and prunes all release triples except the current one
and `release.json.previous` (when present). The previous triple is what makes an
offline rollback possible without a rebuild: artifact filenames are versioned
and both versions stay on disk.

`scripts/web_release.py rollback <core|pdf|all>` rewrites `release.json` and
recomputes the release id. `pixi run web:update-check` proves:

- a new release shows the update banner, activates after the button, and caches
  its own core;
- a release whose core URL 404s does **not** activate, leaves the previous core
  cached, and the app still reloads and analyzes offline;
- `core` and `pdf` roll back independently (`pixi run web:rollback-check`).

To roll back a bad package in production, restore the previous artifact names
in `release.json` (or run the rollback command against it), deploy, and let the
new service worker install the previous triple. The page's next reload uses it;
the old release remains in `previous` for the reverse operation.

## PDF export

The export path uses the browser's own print-to-PDF engine: the lazily loaded
`pdf-report-<version>.js` renders a self-contained print document (A4, check
groups, claim trees, CJK text), opens it and calls `print()`. It is 9,320 B and
adds no font payload; Chinese/Japanese/Korean text uses the system fonts, which
is the right trade-off for a local tool that must stay installable on a phone.
A JS PDF library would add a bundle plus a CJK font (the system Noto Sans CJK
collection alone is 19.5 MB) for a feature used after analysis rather than
during it. The package is loaded on first export only, cached separately, and
can be rolled back without touching the analysis core.

## Measured evidence

Environment: headless Chrome, 4× CPU throttle for the low-end profile,
412×915 @ DPR 2.625, local static server with gzip. Generated by
`pixi run web:evidence` (writes `docs/evidence/s4/evidence.json`).

| Check | Result |
|---|---|
| Shell/core/pdf pre-cached after first load | pass (`pl-shell-*`, `pl-core-*`, `pl-pdf-*`) |
| First load transfer | 2,639,603 B gzip (core 2,574,062 B once) |
| Offline reload → ready | 240 ms; offline `cn_ok` analysis 78 ms, oracle sha match |
| Desktop `cn_ok` | A / 98, 36 checks, 2 review / 34 pass |
| Cold start (4× throttle, cached) | 267 ms; worker init 95 ms |
| `cn_ok` (4× throttle) | 23 ms |
| 600-paragraph / 27,205-word draft (4×) | 9,100 ms (three runs: 9,146 / 9,100 / 8,822 ms) |
| Worst main-thread gap during analysis | 51 ms |
| Page JS heap growth over three long runs | 0 B |
| Cancel latency | 255 ms |
| 6 MiB adversarial draft | finishes in 25.2 s, 50 ms worst gap |
| Truncated / encrypted / zip-bomb / oversize / cycle | structured codes, 0–50 ms main-thread gap |
| 24 MiB unpunctuated draft | hits the 30 s timeout, 50 ms worst gap, next run clean |
| PDF package requests before export | 0; one request on export; print view 13,042 B with CJK |
| Console errors | none |

Memory note: Chrome does not expose `performance.memory` in a dedicated worker
(`meta.heapBytes` is 0), and WASM linear memory is not observable from page
JavaScript. The repeat-run delta above is the page-side JS heap, and it is used
only to show there is no per-run leak; it is not a peak-RSS measurement.

## Screenshots

Captured by `pixi run web:test` in the same run that produced `evidence.json`.

![Desktop report](evidence/s4/desktop-report.png)

![Mobile report at 412x915](evidence/s4/mobile-report.png)

![Offline reload serving the cached report](evidence/s4/offline-reload.png)

![Encrypted document error](evidence/s4/error-encrypted.png)

![Print/PDF view with CJK text](evidence/s4/pdf-print-view.png)

![Failed update still works offline](evidence/s4/update-after-failed-release.png)

## Re-run

```bash
pixi install
pixi run test                 # includes internal/wasmapi oracle/error tests
pixi run analyze:diff         # 27 passed (unchanged from S3)
pixi run oracle:test          # manifest 28/28, fixtures 27/27, regex matrix 101,661
pixi run coverage             # 333 emitted / 331 live (same as S3)
S4_VERSION=s4.0.0 pixi run web:build   # reproduce the numbers in this document
# plain `pixi run web:build` uses s4-<short sha> and shifts the byte counts slightly
pixi run web:wasm-check       # built WASM in Node: 27 passed
pixi run web:test             # browser evidence, 42 checks
pixi run web:update-check     # update / failed-install / offline behaviour
pixi run web:rollback-check   # independent core/pdf rollback
pixi run web:serve -- --port 4173   # inspect manually
```

S3 behaviour is untouched; the known `位於/位于` `位`-sticking residual remains
deferred to S5 (see `docs/s3-status.md`).
