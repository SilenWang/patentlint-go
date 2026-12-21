# Runbook — release, update, rollback, incidents

Operational procedures for the PatentLint PWA. Everything runs through Pixi;
no global tool is assumed.

## Deployment shape

The site is static. Upload the contents of `web/` after a build:

```
index.html  app.js  app.css  dualrun.js  lib/reportdiff.js  worker.js
manifest.webmanifest  icons/  sw.js  release.json  dist/
```

`dist/` holds versioned artifacts: `core-<version>.wasm`,
`wasm_exec-<version>.js`, `pdf-report-<version>.js`. `release.json` is the only
pointer the page reads; `sw.js` carries the release id in its cache names.

Requirements: HTTPS (service worker + WebCrypto), `application/wasm` for the
core, `application/javascript` for `.js`, and no-cache for `/sw.js`,
`/release.json`, `/index.html`.

## Release candidate build

```bash
pixi install
S5_VERSION=1.0.0-rc.1 pixi run web:build
pixi run web:wasm-check          # built WASM vs every frozen report
pixi run test
pixi run analyze:diff            # 27/27
pixi run s5:regression           # 23/23 reports, 0 unclassified
pixi run dualrun:diff            # comparator contract, 13 checks
pixi run web:test                # M8 + offline + abnormal-input evidence (42 checks)
pixi run web:update-check        # update activation, failed release safety (7/7)
pixi run web:rollback-check      # independent core/pdf rollback (7/7)
pixi run dualrun:web             # dual-run UI + compare tail (headless Chrome)
```

`web:build` refuses cgo and prunes `dist/` to the current and previous release,
so the previous triple stays available for an offline rollback.

## Upload order

1. Upload `dist/` artifacts (new core, wasm_exec, pdf).
2. Upload `index.html`, `app.js`, `app.css`, `dualrun.js`, `lib/`, icons if changed.
3. Upload `release.json` and `sw.js` last.

Reason: a client that sees the new `release.json` must be able to fetch every
artifact it names. A failed fetch aborts install and the old worker keeps
serving its own caches; uploading the manifest last reduces that window.

## Update behaviour (already implemented)

- A new `sw.js` installs all three package caches (shell, core, pdf) before
  activating; a failure touches no cache the old worker uses.
- The page shows an update banner; activation happens after the user presses
  **Reload**, or on the next natural reload.
- Activation keeps the current and `release.json.previous` triples and prunes
  older ones.

## Rollback

Packages roll back independently; no rebuild is needed because both versions
stay on disk and in the service worker cache.

```bash
# core only (analysis regression), pdf only (export regression), or both
pixi run python scripts/web_release.py rollback core web/release.json
pixi run python scripts/web_release.py sw web/release.json web/sw.template.js web/sw.js
# upload release.json + sw.js
```

`docs/s4-status.md` and `docs/evidence/s4/evidence.json` record the automated
proof: core and PDF roll back independently, the previous release remains
offline-capable, and the reverse operation is possible because the rolled-back
pair is written back into `previous`.

### Incident decision table

| Symptom | Likely package | First action |
|---|---|---|
| Analyses wrong / crash on DOCX that used to pass | core | `rollback core`, then reproduce with `pixi run analyze:diff` on the same input |
| Exported PDF blank / CJK missing | pdf | `rollback pdf`; analysis is unaffected |
| App shell does not load at all | shell (app.js/index.html/css) | restore the previous `index.html`/`app.js`/`app.css` from the release commit; `sw.js` release id changes and clients reinstall |
| Update banner loops / blank page after update | shell or manifest | revert `release.json` + `sw.js` to the previous pair |
| Files rejected that the reference accepts | core rules | check `docs/known-differences.md` first; then roll back core and open an issue with the input |

Rules:

1. Roll back first, diagnose second. A rollback is one file change and does not
   lose data — files are processed locally and never stored.
2. Never edit an artifact in place; either roll `release.json` back or publish a
   new version.
3. After a rollback, re-run `pixi run web:rollback-check` on the restored
   `release.json` if you also published a new `sw.js`.

## Incident drill (S5)

The two automated scenarios are the drill:

```bash
pixi run web:update-check     # a broken release must not take over; the old one stays offline-capable
pixi run web:rollback-check   # core and pdf roll back independently, previous stays usable
pixi run s5:drill             # runs both and writes docs/evidence/s5/rollback-drill.json
```

Expected outcome: the broken release is refused, the page keeps analysing
offline with the previous core, the rollback repoints `release.json` to the
previous pair, and the reverse rollback is available.

## Dual-run troubleshooting

| Symptom | Check |
|---|---|
| `pyodide_not_configured` | Pyodide URL and wheel are both required; this is the default state |
| `pyodide_load_failed` | URL reachable from the browser? Pyodide is not cached offline by design |
| `python_dependency_failed` | The Pyodide build cannot satisfy the pinned pydantic/python-docx; use the build-layer dual run instead |
| Differences only in number spelling (`1e16` vs `1e+16`) | The Pyodide environment's pydantic differs; it is a real difference, not a comparator bug |

## Privacy and compliance

- No application request uploads a document; the only network calls in the
  default path are same-origin shell/core/pdf fetches.
- The dual-run view is the only opt-in network path (Pyodide URL + user's
  wheel URL, if used).
- The PolyForm-Strict wheel and Python source are never committed or published;
  making this repository public did not change that boundary (see
  `docs/compliance.md`).

## M8 gate

`docs/m8-gate.md` holds the approved **M8 v1** thresholds (Sylens Wong,
2026-11-26). The gate is enforced by `scripts/e2e-web.mjs`, which fails the run
on an exceeded value. Changing a threshold, the device profile or the network
profile is a **new M8 version**: get the owner's decision, update the constant
block and the table in one commit, and re-run `pixi run web:test` (see Change
control in `docs/m8-gate.md`).
