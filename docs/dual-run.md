# Dual-run: Python reference vs Go/WASM

"双跑" has two layers. They answer the same question at different costs, and
S5 delivers both.

| Layer | Runs where | Needs the wheel | Needs a network | What it proves |
|---|---|---|---|---|
| Build / acceptance | `pixi run analyze:diff`, `pixi run s5:regression` | yes (`PATENTLINT_WHEEL`) | no | Byte identity on the frozen corpus and any corpus you point it at |
| Runtime, opt-in | Browser tab, `web/dualrun.js` | yes (file picker) | Pyodide URL only | Field-level agreement for the document in front of the user |

The runtime layer never replaces the build layer: the browser view compares
parsed JSON trees, while `analyze:diff` / `s5:regression` compare the exact
bytes the CLI and the WASM core emit.

## Build-layer dual run

```bash
export PATENTLINT_WHEEL=/path/to/patentlint-1.0.0-py3-none-any.whl
pixi run oracle:test        # verify the pinned wheel hash
pixi run analyze:diff       # Go vs frozen oracle, fixture by fixture
pixi run s5:regression      # machine-readable report + attribution
```

`docs/evidence/s5/regression.json` is the S5 record: 27 fixtures, 23 reports,
4 frozen contract errors, 0 unclassified differences, 0 check-item mismatches.
`docs/whitelist.json` is empty because nothing needed accepting; the format and
the signature rule are in `docs/known-differences.md`.

## Runtime dual run (optional, off by default)

1. Analyze a document with the local Go/WASM core as usual.
2. Open **Compare with the Python reference (optional)** and tick **Enable the
   dual-run view**.
3. Enter a Pyodide index URL (for example
   `https://cdn.jsdelivr.net/pyodide/v0.27.7/full/`) and choose your own
   `patentlint-1.0.0-py3-none-any.whl`. Keep the PEP 427 filename; a renamed
   `patentlint.whl` is refused with `python_wheel_name_invalid`.
4. Press **Compare this draft**.

The view loads Pyodide, installs the pinned Python dependencies
(`pydantic==2.10.5`, `python-docx==1.2.0`, `snowballstemmer==2.2.0`, `click`),
installs the wheel, runs `patentlint.pipeline.analyze_bytes`, and diffs the
result against the Go report. The table shows `path`, `kind`
(`changed`/`added`/`removed`), both values, and whether a signed whitelist entry
covers it. **Download JSON** gives the full result for an issue comment.

### Why it is opt-in

- The wheel is **PolyForm-Strict-1.0.0** and must not be redistributed, so it
  cannot be shipped, cached or fetched by the app on its own.
- Pyodide is a ~10 MB runtime. Putting it in the offline package would multiply
  the first-load transfer for a diagnostic feature.
- Neither file is written to a cache the service worker controls. After a
  reload the view is unloaded and the app is back to Go/WASM only.

### Failure codes

| Code | Meaning |
|---|---|
| `pyodide_not_configured` | No Pyodide URL or no wheel; nothing was requested |
| `pyodide_load_failed` | The Pyodide script could not load (offline, blocked, wrong URL) |
| `python_wheel_missing` | A wheel URL was given but returned non-200 |
| `python_wheel_name_invalid` | The filename is not PEP 427; rename to e.g. `patentlint-1.0.0-py3-none-any.whl` |
| `python_wheel_install_failed` | micropip refused the wheel (dependency conflict) |
| `python_dependency_failed` | The pinned pydantic/python-docx versions are unavailable in that Pyodide |
| `python_analysis_failed` | The reference raised on this document (for example a claim cycle) |
| `go_report_missing` | No Go report yet; analyze first |

The Go analysis keeps working after any of these; the error panel is local to
the dual-run section.

## Evidence

- `pixi run dualrun:diff` — comparator contract: 23/23 frozen reports
  self-compare clean, the injected difference is attributed to the same path by
  both implementations (`claims_checks[13].status`), unsigned whitelist entries
  are refused by both, number spellings and key-order-only changes are reported.
  Writes `docs/evidence/s5/dualrun-diff.json`.
- `pixi run dualrun:web` — headless Chrome: the panel exists, is off by
  default, both missing Pyodide and an unreachable Pyodide URL produce
  structured errors while the analyzer stays usable, and the Pyodide-free
  compare tail (`window.PatentLint.dualRunCompare`) runs in Chromium with a
  stub Python output: a byte-identical stub yields `identical`, and the frozen
  `cn_ok` oracle text yields the 5 expected `effective_weight` spelling
  differences. It also proves a non-PEP-427 wheel name returns
  `python_wheel_name_invalid` before any network call. Writes
  `docs/evidence/s5/dualrun-web.json` and `docs/evidence/s5/dualrun-ui.png`.

A live Pyodide run is **not** part of the CI harness: it needs the
PolyForm-Strict wheel and a Pyodide build that can install the pinned
dependencies. It was exercised manually in ego-browser (Chromium) on
2026-11-27: `cn_ok`, `us_clean` and `tw_ok` all completed and reported the same
5 `effective_weight` spelling differences with zero errors. This boundary and
the known difference are recorded as KD-004 in `docs/known-differences.md`; the
build-layer dual run still covers byte identity wherever the wheel is available.
