# Licences and third-party obligations

`NOTICE` is the authoritative list. This page records how it is kept true and
what each class of dependency means for distribution.

## Classes

| Class | Shipped to the browser? | Obligation |
|---|---|---|
| Go standard library + `wasm_exec.js` | yes (compiled into the core) | BSD 3-Clause notice retained in `NOTICE` |
| `docxgo/v2`, `regexp2`, `snowball` | yes (linked into the core) | MIT: retain copyright + permission notice |
| PatentLint Python wheel | **no** | PolyForm-Strict-1.0.0: not redistributable; never committed |
| Pyodide | **no** — loaded at runtime from a user-supplied URL | MPL-2.0 applies to Pyodide itself, not to this repository |
| Pixi toolchain and PyPI oracle packages | **no** — build/test only | their licences apply while running tasks |

## Why the wheel is not vendored

PatentLint 1.0.0 is PolyForm-Strict. The Go implementation is a clean-room
reimplementation of observable behaviour, and the frozen oracle JSON is derived
output used as a test fixture. `docs/compliance.md` states the boundary and the
rules that keep it: no wheel, no Python source, private repository, oracle JSON
reviewed first if disclosure risk changes.

The optional browser dual run does not weaken this: the wheel is read from the
user's disk in their own browser and is never fetched by the app on its own,
written to the service worker cache, or committed.

## Keeping NOTICE true

```bash
pixi run licenses:check
```

walks `go list -m all`, skips the main module, and fails when any module path
is missing from `NOTICE`. Run it in the release checklist (`docs/runbook.md`).

When adding a dependency:

1. `pixi add ...` or `go get ...` (Pixi-managed toolchain).
2. Add a `NOTICE` entry with the module path, pinned version, licence name and
   URL, and one line saying what it is used for.
3. Run `pixi run licenses:check` and `pixi run test`.
4. If the dependency is browser-only JavaScript, also add its licence here and
   decide whether it belongs to the offline package at all.

## Point-in-time statement

Versions in `NOTICE` are those pinned on 2026-11-26 (`pixi.lock`, `go.sum`).
`go.sum` is authoritative for what was actually linked into the release
candidate; `pixi.lock` for the oracle tooling.
