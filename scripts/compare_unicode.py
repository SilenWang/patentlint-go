#!/usr/bin/env python3
"""Compare the Go and CPython Unicode baselines.

Usage: compare_unicode.py <go.json> <py.json>

Exit 0 only when every predicate count and code-point hash matches. The
versions are printed but not compared: CPython reports the UCD version, Go
reports its toolchain version, and the point of the check is that the tables
agree.
"""

from __future__ import annotations

import json
import sys

KEYS = ("word", "digit", "letter", "number", "space")


def main() -> int:
    go = json.load(open(sys.argv[1], encoding="utf-8"))
    py = json.load(open(sys.argv[2], encoding="utf-8"))

    print(f"go       : {go['go_version']} unicode {go['unicode_version']} ({go['go_runtime']})")
    print(f"cpython  : {py['python_version']} UCD {py['unidata_version']}")

    failures = 0
    for key in KEYS:
        gc, pc = go["counts"][key], py["counts"][key]
        gh, ph = go["hashes"][key], py["hashes"][key]
        ok = gc == pc and gh == ph
        print(f"{key:7s} go={gc:6d} py={pc:6d} hash_match={gh == ph} {'OK' if ok else 'MISMATCH'}")
        if not ok:
            failures += 1

    # A hard guard: the migration locks Go 1.26, whose UCD must be 15.0.0.
    if go["unicode_version"] != "15.0.0":
        print(f"MISMATCH go unicode.Version={go['unicode_version']} expected 15.0.0")
        failures += 1

    if failures:
        print(f"RESULT: FAIL ({failures} predicate mismatches)")
        return 1
    print("RESULT: PASS (all 5 predicates identical on every code point)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
