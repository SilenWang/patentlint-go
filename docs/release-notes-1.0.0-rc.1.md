# PatentLint 1.0.0-rc.1 — release notes

PatentLint checks a US, EPC, CN or TW patent draft against drafting rules and
returns a graded report. Analysis runs entirely on your device: the Go core is
WebAssembly in a worker, the app is installable and works offline after the
first load, and no document is uploaded.

This is the first release candidate of the Go/WASM implementation. Its report
output is byte-identical to the frozen Python reference on all 27 corpus cases:

```
pixi run analyze:diff     27 passed, 0 failed
pixi run s5:regression    23/23 reports byte-identical, 4/4 contract errors, 0 unclassified
```

## What you get

- **Four jurisdictions in one app.** US (USPTO), EPC (EPO), CN (CNIPA, including
  ST.36 XML and converter ZIP packages) and TW (TIPO) DOCX drafts.
- **A graded report.** Sections, claims, antecedent basis, support, drawings and
  abstract checks, with a rubric grade, per-section scores and a claim tree.
  Review and Fix items are drafting prompts, not legal advice.
- **Offline install.** After the first load the app shell, analysis core and
  PDF export are cached separately and work with the network off. Analysis of
  a cached document after an offline reload takes ~78 ms on the reference
  profile.
- **Local export.** Print/PDF uses the browser's own engine with system CJK
  fonts; the export package (9,320 B) loads only when you first export.
- **Reversible updates.** A new version is offered with a banner. If it fails
  to install, the old one keeps working offline. The analysis core and the PDF
  package can be rolled back independently.
- **Optional dual-run.** A diagnostic view can run the original Python
  implementation in the tab and show field-level differences, if you supply
  Pyodide and your own PatentLint wheel. It is off by default.

## Error messages you may see

| Message | What to do |
|---|---|
| This file is not a Word `.docx` package | Re-save as `.docx`; PDF/RTF/legacy `.doc` are not accepted |
| This draft is password-protected | Remove the protection and retry |
| The document is too large or too deeply nested | Reduce embedded objects / re-save |
| The claim dependency graph has a cycle | Fix the claim references; the reference implementation fails the same way |
| This file is larger than 16 MiB | Split the draft; the browser cap is 16 MiB |
| Analysis timed out | Try again; a very large unpunctuated document can hit the 30 s bound |

All errors are structured and leave the app usable for the next file.

## Offline boundary

- First load needs the network for the shell + core (~2.6 MB gzip).
- After install, analysis and export work offline.
- The optional dual-run view needs the network for Pyodide on every fresh
  session; it is not cached.

## Known limitations

- **M8 gate is provisional.** The performance table in `docs/m8-gate.md` is the
  S4 proposal with headroom over measured values; it has not been confirmed by
  the product owner. This release candidate is measured against it and passes
  every row, but the final release needs a confirmed threshold, device profile
  and network profile.
- **Peak memory is not measured.** Only per-run leak growth is.
- **Corpus is synthetic.** No real customer drafts are part of the regression;
  see `docs/known-differences.md` KD-006.
- **Display text can differ off-corpus.** Some locative phrases keep a verb
  fragment in the element name (KD-002); findings, claims and counts are
  unaffected.
- **In-browser Python comparison is unverified end-to-end** in this environment
  (KD-004); use the command-line dual run when you have the wheel.

## Licence

This build is private and not redistributed. It is a clean-room
reimplementation of PatentLint's observable behaviour (PolyForm-Strict-1.0.0).
The original wheel and Python source are not included. Third-party notices are
in `NOTICE`; the compliance boundary is in `docs/compliance.md`.
