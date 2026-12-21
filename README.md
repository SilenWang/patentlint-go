# patentlint-go

PatentLint's analysis core, rewritten in Go and compiled to WebAssembly, with an
offline-installable PWA around it. It checks a US, EPC, CN or TW patent draft
against drafting rules entirely inside the browser tab: no account, no server,
no file upload.

> [!NOTE]
> **This is primarily a learning project.** Both its product form — a browser
> tool that grades a patent draft against drafting rules — and the logic behind
> the checks are modelled on [patentlint.com](https://patentlint.com). What is
> modelled is that product's *observable* behaviour — the reports it produces,
> check by check, captured here as the frozen oracle. The implementation itself
> is written from scratch against that behaviour: it contains none of the
> reference's code, and no PolyForm-Strict wheel or Python source lives in this
> repository or in any build of it (see [Boundaries](#boundaries)).

![The PatentLint home page: drop a draft, pick a jurisdiction, analyse locally](docs/screenshot-home.png)

## What it is

- **US / EPC / CN / TW `.docx`** drafts: section and claim structure,
  specification-support walkers, rubric scoring.
- **CNIPA ST.36 `.xml` / `.zip`** submissions for CN.
- **Byte-exact parity with the frozen Python oracle** on the whole 27-fixture
  corpus: 23 reports identical to the byte, 4 frozen contract errors
  reproduced, 0 unclassified differences.
- **Offline PWA**: WASM worker with a 16 MiB input cap, versioned
  service-worker caches, update and rollback safety, lazy print/PDF package.

## Quick start

[Pixi](https://pixi.sh) is the only prerequisite. Go 1.26, Python 3.12 and
Node 22 all come from the pinned workspace (`pixi.lock`); nothing is installed
globally.

```bash
pixi install
pixi run web:build                  # WASM core, PDF package, icons, sw.js
pixi run web:serve -- --port 4173   # http://localhost:4173
```

Analyse a draft from the CLI instead:

```bash
pixi run go run ./cmd/analyze -jurisdiction US oracle/fixtures/us_clean.docx
pixi run go run ./cmd/analyze -jurisdiction CN oracle/fixtures/cn_xml.xml
```

Checks:

```bash
pixi run test           # Go test suite, including the oracle parity tests
pixi run analyze:diff   # every frozen fixture vs the oracle, byte for byte
pixi run web:test       # offline reload, bad inputs, cancel, bench, PDF
pixi task list          # every task in the workspace
```

## Docs

| Document | Covers |
|---|---|
| `docs/contract.md` | the frozen `ReportData` contract |
| `docs/oracle.md` | the oracle, fixtures, pinned wheel hash |
| `docs/docx.md` | DOCX reading: numbering, headers, revisions, ZIP/XML limits |
| `docs/regex.md` | the CPython `re` → `regexp2` compatibility layer |
| `docs/compliance.md` | licence and clean-room boundary |
| `docs/known-differences.md` | known differences from the reference implementation |
| `docs/migration-limits.md` | what the migration does not cover |
| `docs/runbook.md` | release, update, rollback, incident handling |
| `docs/m8-gate.md` | the approved performance gate |
| `docs/release-notes-1.0.0-rc.1.md` | release notes for `1.0.0-rc.1` |
| `CHANGELOG.md` | version history |

## Boundaries

- This is a clean-room reimplementation of the **observable behaviour** of
  PatentLint 1.0.0 (PolyForm-Strict-1.0.0); its product form and the checks it
  reports follow [patentlint.com](https://patentlint.com) (see the note above).
  It redistributes none of the original implementation: the wheel
  (`patentlint-1.0.0-py3-none-any.whl`) and the Python source are **not** in
  this repository and are not part of any package built from it.
  `oracle/MANIFEST.json` pins the wheel's sha256 and the versions the frozen
  fixtures were derived from; `oracle/expected/` holds derived output used as a
  test fixture.
- Regenerating the oracle, or using the optional in-browser Pyodide comparison,
  needs the wheel supplied by the operator (`PATENTLINT_WHEEL`); see
  `docs/compliance.md` and `docs/dual-run.md`.
- Rule behaviour changes update the oracle and go through a version change,
  never a migrating refactor.
- **M8 v1** (`docs/m8-gate.md`) was approved by Sylens Wong on 2026-11-26;
  changing a threshold is a new M8 version.
