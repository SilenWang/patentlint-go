# Known differences and migration limits

Everything here is outside the frozen corpus unless stated otherwise. The
frozen corpus itself is byte-identical: `pixi run analyze:diff` → 27/27 and
`pixi run s5:regression` → 23/23 reports, 4/4 contract errors, 0 unclassified
differences (`docs/evidence/s5/regression.json`).

Each entry states its direction. A difference that can only add a `verify`
finding is safer than one that can hide a finding; none of the entries below
hides one.

## KD-001 — TW/CN `位於`/`位于` single-character `位` residual

- **Status:** closed — not reproducible on `main@9f76520`.
- **Source:** S3 audit, "off-corpus matrix 7/120, 0 extra findings, 0 missing
  findings". `docs/s3-status.md` described it as "`位於` → `位` residual is cut".
- **S5 measurement:** a reconstructed 120-case matrix (6 nouns × 10 locative /
  connection verbs × CN/TW) emits **0/120** terms ending in `位`
  (`pixi run s5:locative`, `docs/evidence/s5/locative-matrix.json`). The
  regression guard `TestNoWeiResidual` fails the build if one reappears.
- **Why the numbers differ:** the S3 matrix's sentence set was not committed, so
  S5 rebuilt the matrix from its description; it is the same *shape* (120), not
  the same 120 sentences. The `位` class is therefore reported as
  "not reproducible" rather than "fixed in S5" — no S5 commit touched the
  locative normaliser.
- **Direction:** display only. Even in the S3 record it changed the `term` /
  `reference_form` text, not the number of findings or their claim attribution.
- **Wording correction:** `docs/s3-status.md` now says the locative display
  normaliser strips the `位` left by `位於`; it does not claim a bit-exact match
  with the wheel's display form for every phrase.
- **Re-run:** `pixi run s5:locative && pixi test ./internal/locativematrix/`

## KD-002 — verb fragment left on the display term (`设于` → `设`, `穿设于` → `穿设`)

- **Status:** open — documented, display-only.
- **Evidence:** the same 120-case matrix: 32/120 `verb_residual` cases. 16 are
  `耦接` (KD-003, expected), 8 are `设于/設於` leaving `设/設`, 8 are
  `穿设于/穿設於` leaving `穿設`.
- **Effect:** the emitted `term` and `reference_form` carry the fragment
  (for example `散热模组设`). The finding is still attached to the right claim
  and the right noun, and the count is unchanged; no finding is added or lost
  relative to the noun-only form.
- **Not in the frozen corpus:** every frozen CN/TW fixture is byte-identical,
  so this does not affect the oracle contract.
- **Direction:** cosmetic in the report text. If a future rule keys on the
  display term, this becomes behavioural and needs an oracle update first.
- **Re-run:** `pixi run s5:locative`; `TestResidualsAreKnown` fails on any new
  fragment class.

## KD-003 — `耦接` stays part of the element name

- **Status:** open — deliberate, mirrors the wheel.
- **Evidence:** 16/120 matrix cases; S3 recorded the same rule ("`耦接` and
  `固定於` stay part of the name").
- **Direction:** matches the reference by construction; listed so a reviewer
  does not read the matrix count as a defect.

## KD-004 — browser dual run works; numeric spelling is reported as a difference

- **Status:** open — verified browser support boundary, not an environment
  limitation any more.
- **Fixed defect (2026-11-27, SIL-1027):** the compare tail passed JSON
  *strings* to `sha256Hex`, and browser `crypto.subtle.digest` accepts only
  `ArrayBuffer` / `ArrayBufferView`. Every live dual run therefore failed at
  the last step with `pyodide_load_failed` + `TypeError: … digest … not of type
  '(ArrayBuffer or ArrayBufferView)'`. Node's `Buffer.from(string)` hashed the
  same strings, so `dualrun:diff` never saw it. `sha256Hex` now UTF-8 encodes a
  string with `TextEncoder`; Node still hashes the identical bytes.
- **Verified in Chromium (ego-browser, Pyodide 0.27.7, pydantic 2.10.5 /
  python-docx 1.2.0 from the Pyodide CDN, local
  `patentlint-1.0.0-py3-none-any.whl`):** `cn_ok`, `us_clean` and `tw_ok` each
  complete the Python leg and the compare tail, reporting 5 differences each
  and 0 errors.
- **Known difference — `effective_weight` spelling:** the five
  `rubric_grade.section_grades[*].effective_weight` fields arrive as `10.0`,
  `15.0`, `20.0`, `20.0`, `45.0` from Python and as `10`, `15`, `20`, `20`,
  `45` after the decoded Go report is re-serialised for comparison. That is a
  JSON *spelling* difference only: same numeric value, same grade, no change to
  findings or thresholds. The comparator deliberately keeps number spellings,
  so it lists them as 5 unclassified differences instead of hiding them; no
  whitelist entry is signed for them. The browser regression in
  `pixi run dualrun:web` reproduces exactly this set from the frozen
  `cn_ok` oracle text.
- **Wheel filename requirement:** the wheel must keep its PEP 427 name, e.g.
  `patentlint-1.0.0-py3-none-any.whl`. Renaming it to `patentlint.whl` used to
  surface micropip's bare `InvalidWheelFilename` traceback; it now returns the
  structured `python_wheel_name_invalid` error with the expected pattern.
- **Still not in the harness:** the live Pyodide download/install leg (network,
  ~10 MB runtime, PolyForm-Strict wheel). The Pyodide-free tail (string hashing
  + compare) is covered in Chromium with a stub Python output, and the
  comparator contract against Go is covered by `pixi run dualrun:diff` (13/13).
- **Mitigation:** byte-level dual run against the same version needs no
  browser wherever the wheel exists: `PATENTLINT_WHEEL=… pixi run analyze:diff`
  and `pixi run s5:regression`.

## KD-005 — peak memory is not measured

- **Status:** open — measurement boundary, unchanged from S4.
- Chrome exposes no `performance.memory` inside a dedicated worker, and WASM
  linear memory is not readable from page JavaScript. M8.8 therefore proves
  "no per-run JS-heap growth", not peak RSS. The 16 MiB input cap, 32/128 MiB
  DOCX part/total limits and the 30 s wall clock are the enforced bounds.

## KD-006 — no real customer drafts in the corpus

- **Status:** open — data availability.
- The 27 frozen fixtures are synthetic and were generated by the S1 scripts.
  "Real sample" regression is therefore limited to the fixtures plus the
  generated adversarial/long-draft inputs. A real-draft corpus can be added
  without code changes: drop files into a directory and run
  `pixi run go run ./cmd/analyze` against them; byte comparison needs the
  Python output for the same files.
- **Direction:** unknown until measured. The S5 known-difference record is the
  place to log anything the first real corpus surfaces.

## KD-007 — non-UTF-8 CNIPA XML

- **Status:** open — documented in `docs/s3-status.md`.
- The CNIPA parser accepts UTF-8 (the oracle's lxml also accepts a declared
  legacy charset). A non-UTF-8 payload is reported as `xml_malformed` rather
  than decoded. No frozen fixture uses one.
- **Direction:** a document the oracle could read may be rejected. It fails
  loudly with a structured code, never silently.

## KD-008 — precision layers recorded by S1–S3

- **Status:** open — documented, no frozen-corpus effect.
- The CN/TW noun cleaners, antecedent walkers and TW specification-support
  tiers implement the fixture-facing contract but not every measured lexeme
  guard or rule (R9/R32/R52/R61/R66, DYM suggestions, the full cleaning
  cascade). Residual direction is extra `verify` findings, never hidden ones.
  See `docs/s3-status.md` "Documented precision layers".

## Whitelist status

`docs/whitelist.json` is empty. The frozen corpus needs no accepted
differences, so there is nothing to sign. A difference only becomes whitelisted
when an entry carries `signed_off_by`; unsigned entries are documentation and
the comparator still reports the difference as unclassified
(`internal/reportdiff`, `web/lib/reportdiff.js` both enforce this).
