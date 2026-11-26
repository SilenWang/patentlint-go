#!/usr/bin/env python3
"""Extract every regex literal PatentLint touches, from two sources:

1. Runtime: hook `re.compile` before importing every patentlint module, so
   patterns assembled at import time (f-strings, joins) are captured.
2. Static: walk the AST for `re.<fn>("literal")` call sites.

The union is written to testdata/regex/patterns.json. This is the pattern set
for the consistency matrix; see docs/regex.md for how it relates to the
84,741-case figure audited in SIL-1023.
"""

from __future__ import annotations

import ast
import glob
import importlib
import json
import pkgutil
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent.parent
OUT = ROOT / "testdata" / "regex" / "patterns.json"


def extract() -> dict:
    captured: list[tuple[str, int]] = []
    orig_compile = re.compile

    def patched(pattern, flags=0):  # type: ignore[no-untyped-def]
        if isinstance(pattern, str):
            captured.append((pattern, int(flags)))
        return orig_compile(pattern, flags)

    re.compile = patched  # type: ignore[assignment]
    import patentlint

    failures: list[tuple[str, str]] = []
    for mod in pkgutil.walk_packages(patentlint.__path__, "patentlint."):
        try:
            importlib.import_module(mod.name)
        except Exception as exc:  # noqa: BLE001 - report, do not abort
            failures.append((mod.name, str(exc)[:120]))
    re.compile = orig_compile  # type: ignore[assignment]

    ast_patterns: set[tuple[str, int]] = set()
    base = patentlint.__path__[0]
    for path in glob.glob(base + "/**/*.py", recursive=True):
        try:
            tree = ast.parse(Path(path).read_text(encoding="utf-8"))
        except SyntaxError:
            continue
        for node in ast.walk(tree):
            if (
                isinstance(node, ast.Call)
                and isinstance(node.func, ast.Attribute)
                and isinstance(node.func.value, ast.Name)
                and node.func.value.id == "re"
                and node.args
                and isinstance(node.args[0], ast.Constant)
                and isinstance(node.args[0].value, str)
            ):
                flags = 0
                if len(node.args) > 1 and isinstance(node.args[1], ast.Constant) and isinstance(node.args[1].value, int):
                    flags = node.args[1].value
                for kw in node.keywords:
                    if kw.arg == "flags" and isinstance(kw.value, ast.Constant) and isinstance(kw.value.value, int):
                        flags = kw.value.value
                ast_patterns.add((node.args[0].value, flags))

    merged: dict[tuple[str, int], None] = {}
    for item in list(captured) + list(ast_patterns):
        merged[item] = None
    union = [{"p": pat, "flags": flags} for pat, flags in sorted(merged)]
    by_pattern: dict[str, set[int]] = {}
    for pat, flags in merged:
        by_pattern.setdefault(pat, set()).add(flags)
    return {
        "runtime_unique": len(set(captured)),
        "ast_unique": len(ast_patterns),
        "union": len(union),
        "distinct_patterns": len(by_pattern),
        "import_failures": failures,
        "entries": union,
    }


def main() -> int:
    data = extract()
    if data["import_failures"]:
        print("import failures:", data["import_failures"], file=sys.stderr)
    OUT.parent.mkdir(parents=True, exist_ok=True)
    # ensure_ascii keeps lone-surrogate literals representable in JSON.
    OUT.write_text(json.dumps(data, ensure_ascii=True, indent=0) + "\n", encoding="utf-8")
    print(
        f"patterns: union={data['union']} "
        f"(runtime={data['runtime_unique']}, ast={data['ast_unique']}) -> {OUT}"
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
