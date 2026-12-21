# Changelog

## Unreleased

### Changed

- The repository is **public**. `NOTICE`, `docs/compliance.md`,
  `docs/licenses.md`, `docs/runbook.md`, `docs/migration-limits.md`,
  `docs/release-notes-1.0.0-rc.1.md` and the README now describe a public
  clean-room reimplementation instead of a private one. The boundary that
  matters is unchanged: no PolyForm-Strict wheel and no Python source are
  committed, published or bundled.
- README is reduced to what the project is, a home-page screenshot, the Pixi
  quick start and a docs index; the per-stage status table it carried is
  dropped, and the evidence it summarised stays in `docs/s2-status.md` …
  `docs/s5-status.md`.
- README gains a short note at the top: this is a learning project whose
  product form and check logic follow [patentlint.com](https://patentlint.com),
  with the clean-room boundary (observable behaviour modelled, no wheel, no
  Python source) stated in the same breath.

### Added

- `docs/screenshot-home.png`, captured from the built PWA home page by
  `pixi run web:screenshot` (`scripts/home-screenshot.mjs`, headless Chrome
  over CDP).

## 1.0.0-rc.1 — 2026-11-26

First release candidate for the Go/WASM implementation, after S1–S4 passed
audit on `main@9f76520`. Analysis behaviour is unchanged: every frozen report
is still byte-identical to the oracle.

### Added

- **Dual-run attribution.** `internal/reportdiff` and its browser twin
  `web/lib/reportdiff.js` compare two normalized reports field by field, with
  the same path vocabulary (`checks[13].status`), kinds (`changed`/`added`/
  `removed`) and whitelist rules. `cmd/reportdiff` exposes it on the command
  line; `pixi run dualrun:diff` proves the two implementations agree.
- **S5 regression report.** `cmd/s5report` re-analyses all 27 frozen fixtures,
  compares bytes, attributes differences, and writes
  `docs/evidence/s5/regression.json`. `pixi run s5:regression`.
- **Off-corpus locative matrix.** `internal/locativematrix` + `cmd/locative`
  rebuild the 120-case matrix used by the S3 audit and classify display
  residuals; `pixi run s5:locative` writes `docs/evidence/s5/locative-matrix.json`.
- **Optional Pyodide dual-run view.** `web/dualrun.js`, the UI panel and
  `window.PatentLint.dualRun` run the Python reference in the tab against a
  user-supplied wheel, and diff it against the Go report. Off by default;
  neither Pyodide nor the wheel is bundled or cached.
- **Signed whitelist.** `docs/whitelist.json` plus `signed_off_by`; unsigned
  entries are documentation and never absorb a difference.
- **Delivery documents.** `NOTICE`, `docs/licenses.md`,
  `docs/known-differences.md`, `docs/dual-run.md`, `docs/migration-limits.md`,
  `docs/runbook.md`, `docs/s5-status.md`, `docs/whitelist.md`.

### Changed

- `docs/s3-status.md` locative wording now says the display normaliser strips
  the `位` left by `位於`, instead of implying an exact display match.
- S4 reproduction steps are pinned with `S5_VERSION=s4.0.0` (or `S4_VERSION`),
  so the published size numbers and the committed evidence line up.
- `S5_VERSION` is accepted by `scripts/web-build.sh` for release-candidate
  builds.

### Fixed

- None in analysis behaviour. S5 did not change the frozen corpus output,
  coverage (333/331) or the emission-order baseline.

### Known limitations

See `docs/known-differences.md`. The user-visible ones:

- **M8 v1** — the S4 table, unchanged — was approved by Sylens Wong on
  2026-11-26 (SIL-1025 comment `01a2186a-0f26-7590-84d7-171757af03e2`); see
  `docs/m8-gate.md`. Later threshold changes are new M8 versions.
- Peak memory is not measured; the gate proves no per-run leak.
- The in-browser Pyodide leg runs end-to-end, but reports 5 `effective_weight`
  number-spelling differences (`20.0` vs `20`) as unclassified (KD-004). The
  wheel must keep its PEP 427 filename.
- No real customer drafts in the corpus (KD-006).
- Non-UTF-8 CNIPA XML is rejected as `xml_malformed` (KD-007).
