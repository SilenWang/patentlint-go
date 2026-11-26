#!/usr/bin/env python3
"""Freeze the Python-side expectations for the regex consistency matrix.

Matrix shape: len(patterns) x 47 inputs x 3 modes (search, match, fullmatch).
Each row is a compact JSON array:

    [pattern_index, input_index, mode_index, start, end]

start/end are code-point offsets of the first match, or -1/-1 when the
pattern does not match under that mode. Rows are emitted only when Python
compiled the pattern; a compile failure writes a row with mode -1:

    [pattern_index, -1, -1, -1, -1]

Python must report zero compile failures for the frozen wheel; the harness
treats an error row as a failure.
"""

from __future__ import annotations

import json
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent.parent
PATTERNS = ROOT / "testdata" / "regex" / "patterns.json"
INPUTS = ROOT / "oracle" / "regex" / "inputs.json"
OUT = ROOT / "testdata" / "regex" / "expected.jsonl"

MODES = ("search", "match", "fullmatch")


def main() -> int:
    entries = json.loads(PATTERNS.read_text(encoding="utf-8"))["entries"]
    inputs = json.loads(INPUTS.read_text(encoding="utf-8"))
    if len(inputs) != 47:
        raise SystemExit(f"input set must be 47 wide, found {len(inputs)}")

    rows: list[list[int]] = []
    compile_failures = 0
    for pi, entry in enumerate(entries):
        pat, flags = entry["p"], entry["flags"]
        try:
            rx = re.compile(pat, flags)
        except re.error as exc:
            compile_failures += 1
            rows.append([pi, -1, -1, -1, -1])
            print(f"COMPILE FAIL [{pi}] {pat[:80]!r}: {exc}", file=sys.stderr)
            continue
        for ii, text in enumerate(inputs):
            for mi, mode in enumerate(MODES):
                if mode == "search":
                    m = rx.search(text)
                elif mode == "match":
                    m = rx.match(text)
                else:
                    m = rx.fullmatch(text)
                if m is None:
                    rows.append([pi, ii, mi, -1, -1])
                else:
                    rows.append([pi, ii, mi, m.start(), m.end()])

    OUT.parent.mkdir(parents=True, exist_ok=True)
    with OUT.open("w", encoding="utf-8") as fh:
        for row in rows:
            fh.write(json.dumps(row, separators=(",", ":")) + "\n")

    cases = len(entries) * len(inputs) * len(MODES)
    print(
        f"patterns={len(entries)} inputs={len(inputs)} modes={len(MODES)} "
        f"cases={cases} rows={len(rows)} compile_failures={compile_failures} -> {OUT}"
    )
    return 1 if compile_failures else 0


if __name__ == "__main__":
    sys.exit(main())
