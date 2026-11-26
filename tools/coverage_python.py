#!/usr/bin/env python3
"""Dump the oracle's check-emission sites (message_key values) for cmd/coverage.

Run under the S1 Pixi environment with the frozen wheel importable, e.g.

    PYTHONPATH=oracle/vendor/unpacked pixi run python tools/coverage_python.py \
        testdata/coverage/python_emit_sites.json

The output is derived data (key strings only) and is committed so the Go
coverage tool can diff its own emission surface against the oracle's without the
wheel present.
"""
from __future__ import annotations

import ast
import json
import sys
from pathlib import Path

SUFFIXES = ("pass", "verify", "amend")


def keys_from_call(call: ast.Call) -> set[str]:
    out: set[str] = set()
    for kw in call.keywords:
        if kw.arg != "message_key":
            continue
        value = kw.value
        if isinstance(value, ast.Constant) and isinstance(value.value, str):
            out.add(value.value)
        elif isinstance(value, ast.JoinedStr) and len(value.values) == 1:
            # f-string built from literal parts only (no placeholders).
            text = "".join(v.value for v in value.values if isinstance(v, ast.Constant))
            out.add(text)
        elif isinstance(value, ast.JoinedStr):
            parts, holes = [], 0
            for el in value.values:
                if isinstance(el, ast.Constant):
                    parts.append(el.value)
                else:
                    parts.append("{}")
                    holes += 1
            template = "".join(parts)
            if holes == 1:
                for suffix in SUFFIXES:
                    out.add(template.replace("{}", suffix))
    return out


def main() -> int:
    import patentlint

    root = Path(patentlint.__file__).resolve().parent
    registry = json.loads(
        (Path(sys.argv[2]) if len(sys.argv) > 2 else Path("oracle/expected/check_order.json")).read_text()
    )
    registry_keys = set(registry["entries"])
    emitted: set[str] = set()
    for path in root.rglob("*.py"):
        tree = ast.parse(path.read_text(encoding="utf-8"))
        for node in ast.walk(tree):
            if isinstance(node, ast.Call):
                fn = node.func
                name = getattr(fn, "id", None) or getattr(fn, "attr", None)
                if name in ("CheckItem", "_build_d1_check_item"):
                    emitted |= keys_from_call(node)
            if isinstance(node, ast.Dict):
                for k, v in zip(node.keys, node.values):
                    if isinstance(k, ast.Constant) and k.value == "message_key":
                        if isinstance(v, ast.Constant) and isinstance(v.value, str):
                            emitted.add(v.value)
    # Keep only keys the registry knows plus keys shaped like a full key; this
    # drops f-string fragments such as "amend.pass" produced by over-expansion.
    emitted = {k for k in emitted if k in registry_keys or k.count(".") >= 3}
    out = {
        "source": f"patentlint {getattr(patentlint, '__version__', '1.0.0')} message_key kwargs (AST)",
        "registry_count": len(registry_keys),
        "emitted": sorted(emitted),
    }
    Path(sys.argv[1]).parent.mkdir(parents=True, exist_ok=True)
    Path(sys.argv[1]).write_text(json.dumps(out, indent=1) + "\n", encoding="utf-8")
    print(f"wrote {sys.argv[1]}: {len(emitted)} emit sites ({len(emitted & registry_keys)} registered)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
