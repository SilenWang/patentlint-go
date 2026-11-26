#!/usr/bin/env python3
"""Print the CPython-side Unicode baseline for the same predicates as
cmd/unicodereport, so the two reports can be diffed field by field."""

from __future__ import annotations

import hashlib
import json
import platform
import re
import sys
import unicodedata

# Compile once; matching each single character against \w, \d, \s.
W = re.compile(r"\w")
D = re.compile(r"\d")
S = re.compile(r"\s")
L = re.compile(r"[^\W\d_]")  # letters are the non-digit word characters


def hash_ints(xs: list[int]) -> str:
    h = hashlib.sha256()
    for x in xs:
        h.update(x.to_bytes(4, "big"))
    return h.hexdigest()


def main() -> int:
    word: list[int] = []
    digit: list[int] = []
    letter: list[int] = []
    number: list[int] = []
    space: list[int] = []
    for cp in range(0x110000):
        if 0xD800 <= cp <= 0xDFFF:
            continue
        ch = chr(cp)
        if W.fullmatch(ch):
            word.append(cp)
        if D.fullmatch(ch):
            digit.append(cp)
        if S.fullmatch(ch):
            space.append(cp)
        cat = unicodedata.category(ch)
        if cat.startswith("L"):
            letter.append(cp)
        if cat.startswith("N"):
            number.append(cp)
    rep = {
        "python_version": platform.python_version(),
        "unidata_version": unicodedata.unidata_version,
        "counts": {
            "word": len(word),
            "digit": len(digit),
            "letter": len(letter),
            "number": len(number),
            "space": len(space),
            "rune_max": 0x10FFFF,
        },
        "hashes": {
            "word": hash_ints(word),
            "digit": hash_ints(digit),
            "letter": hash_ints(letter),
            "number": hash_ints(number),
            "space": hash_ints(space),
        },
    }
    json.dump(rep, sys.stdout, indent=1)
    sys.stdout.write("\n")
    return 0


if __name__ == "__main__":
    sys.exit(main())
