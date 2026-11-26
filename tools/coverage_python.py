#!/usr/bin/env python3
"""Dump the oracle's check-emission sites for cmd/coverage.

Run under the S1 Pixi environment with the frozen wheel importable, e.g.

    PYTHONPATH=oracle/vendor/unpacked pixi run python tools/coverage_python.py \
        testdata/coverage/python_emit_sites.json

Emission-site rules (they reproduce the S1 audit's 341 live / 5 dead / 4
unregistered exactly):

1. every ``CheckItem(message_key=...)`` argument - literal, or an f-string with
   a single ``{suffix}`` placeholder expanded over pass/verify/amend;
2. every ``{"message_key": "..."}`` dict value;
3. every re-key mapping whose *values* are check keys (the EPC figure-xref
   table), because those values become emitted keys at runtime;
4. every ``.replace("<old>", "<new>")`` applied to a message key (the EPC
   numeral-consistency re-namespacing);
5. the registry module (``check_order.py``) and the rubric's advisory-key set
   are EXCLUDED: they list keys, they do not emit them. Including them would
   make every registered key look live;
6. a registered key counts as LIVE when an emitted key is the same key, starts
   with ``<key>.``, or the key's family is emitted through SUB-TOPIC keys. The
   last rule is what the two textbook families need:
     * ``check.epc.spec.figureRefConsistency.amend`` / ``.verify`` - the family
       emits ``...figureRefConsistency.orphanedBrief.amend`` and
       ``...orphanedDetailed.amend``, i.e. the generic status entry is replaced
       by sub-topic entries, so the family counts as emitted;
     * ``check.tw.spec.symbolTablePresence.amend`` - the family emits only
       ``...Presence.pass`` (a plain status key), so the un-emitted ``.amend``
       stays dead.
   A family counts as sub-topic-emitted when some emitted key under
   ``<parent>.`` continues with a segment that is NOT a status word.

The output is derived data (key strings only) and is committed so the Go
coverage tool can diff its own emission surface against the oracle's without the
wheel present.
"""
from __future__ import annotations

import ast
import json
import re
import sys
from pathlib import Path

KEY_RE = re.compile(r"^(check|checks|claims)\.[A-Za-z0-9_.]+$")
STATUS_SUFFIXES = ("pass", "verify", "amend")
# Files that reference keys without emitting them.
SKIP_FILES = {"check_order.py", "rubric.py", "i18n.py", "cli.py"}
SKIP_DIRS = {"api", "__pycache__"}


def joined_values(node: ast.JoinedStr) -> set[str]:
    parts: list[str] = []
    holes = 0
    for element in node.values:
        if isinstance(element, ast.Constant):
            parts.append(element.value if isinstance(element.value, str) else "")
        else:
            parts.append("{}")
            holes += 1
    template = "".join(parts)
    if holes == 0:
        return {template}
    if holes == 1:
        return {template.replace("{}", suffix) for suffix in STATUS_SUFFIXES}
    return set()


def const_str(node: ast.AST) -> str | None:
    if isinstance(node, ast.Constant) and isinstance(node.value, str):
        return node.value
    if isinstance(node, ast.JoinedStr):
        values = joined_values(node)
        return next(iter(values)) if len(values) == 1 else None
    return None


def collect_emit_sites(package_root: Path) -> set[str]:
    emitted: set[str] = set()
    replace_pairs: list[tuple[str, str]] = []
    for path in package_root.rglob("*.py"):
        if path.name in SKIP_FILES or SKIP_DIRS & set(path.parts):
            continue
        tree = ast.parse(path.read_text(encoding="utf-8"))
        for node in ast.walk(tree):
            if isinstance(node, ast.Call):
                for kw in node.keywords:
                    if kw.arg != "message_key":
                        continue
                    value = kw.value
                    if isinstance(value, ast.Constant) and isinstance(value.value, str):
                        emitted.add(value.value)
                    elif isinstance(value, ast.JoinedStr):
                        emitted |= {k for k in joined_values(value) if KEY_RE.match(k)}
                if (
                    isinstance(node.func, ast.Attribute)
                    and node.func.attr == "replace"
                    and len(node.args) == 2
                ):
                    old, new = (const_str(arg) for arg in node.args)
                    if old and new:
                        replace_pairs.append((old, new))
            elif isinstance(node, ast.Dict):
                for key, value in zip(node.keys, node.values):
                    text = const_str(value)
                    if not text or not KEY_RE.match(text):
                        continue
                    if isinstance(key, ast.Constant) and key.value == "message_key":
                        emitted.add(text)
                    else:
                        # Mapping table value (re-key tables).
                        emitted.add(text)
    for old, new in replace_pairs:
        for key in list(emitted):
            emitted.add(key.replace(old, new))
    return {key for key in emitted if KEY_RE.match(key)}


def family_has_subtopic(parent: str, emitted: set[str]) -> bool:
    """True when the family emits through sub-topic keys, not plain statuses."""
    prefix = parent + "."
    for key in emitted:
        if not key.startswith(prefix):
            continue
        rest = key[len(prefix):]
        head = rest.split(".", 1)[0]
        if head not in STATUS_SUFFIXES:
            return True
    return False


def classify(registry: set[str], emitted: set[str]) -> tuple[set[str], set[str], set[str]]:
    """Return (live, dead, unregistered) using the emission-family rule."""
    live: set[str] = set()
    for key in registry:
        parent = key.rsplit(".", 1)[0]
        if key in emitted or any(e.startswith(key + ".") for e in emitted):
            live.add(key)
            continue
        if family_has_subtopic(parent, emitted) and any(e.startswith(parent + ".") for e in emitted):
            live.add(key)
    return live, registry - live, emitted - registry


def main() -> int:
    import patentlint

    out_path = Path(sys.argv[1])
    registry_path = Path(sys.argv[2]) if len(sys.argv) > 2 else Path("oracle/expected/check_order.json")
    registry = set(json.loads(registry_path.read_text())["entries"])
    package_root = Path(patentlint.__file__).resolve().parent
    emitted = collect_emit_sites(package_root)
    live, dead, unreg = classify(registry, emitted)
    document = {
        "source": f"patentlint {getattr(patentlint, '__version__', '1.0.0')} emission sites (AST)",
        "registry_count": len(registry),
        "emitted": sorted(emitted),
        "expected": {
            "live_count": len(live),
            "dead_count": len(dead),
            "unregistered_count": len(unreg),
            "dead": sorted(dead),
            "unregistered": sorted(unreg),
        },
    }
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(json.dumps(document, indent=1) + "\n", encoding="utf-8")
    print(
        f"wrote {out_path}: {len(emitted)} emit sites; "
        f"live={len(live)} dead={len(dead)} unregistered={len(unreg)}"
    )
    if (len(live), len(dead), len(unreg)) != (341, 5, 4):
        print("WARNING: differs from the S1 audit baseline 341/5/4", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
