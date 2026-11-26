#!/usr/bin/env python3
"""Write oracle/MANIFEST.json.

The manifest is the frozen fingerprint of the reference baseline: wheel hash,
pinned dependency versions, fixture hashes, and hashes of every expected
artifact. It is generated offline (no wheel required) so reviewers can verify
the baseline without the PolyForm-Strict binary.

Run after `oracle:refresh`; `pixi run oracle:test` refuses to proceed when the
manifest and the expected files disagree.
"""

from __future__ import annotations

import hashlib
import json
import platform
import shutil
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
ORACLE = ROOT / "oracle"

WHEEL_NAME = "patentlint-1.0.0-py3-none-any.whl"
WHEEL_SHA256 = "a2d9d43e1303d07f5edecd18659a52c6241b3a11cd920fd2e0e5b656b4f1e8da"


def sha256(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def tool_version(cmd: list[str]) -> str | None:
    try:
        out = subprocess.run(cmd, capture_output=True, text=True, timeout=30, check=False)
    except (OSError, subprocess.TimeoutExpired):
        return None
    text = (out.stdout or out.stderr).strip().splitlines()
    return text[0] if text else None


def main() -> int:
    try:
        from importlib.metadata import version

        pydantic_version = version("pydantic")
        docx_version = version("python-docx")
        snowball_version = version("snowballstemmer")
    except Exception as exc:  # noqa: BLE001
        raise SystemExit(f"manifest requires the oracle environment: {exc}")

    fixtures = []
    fixture_paths = sorted(
        list((ORACLE / "fixtures").glob("*.docx"))
        + list((ORACLE / "fixtures").glob("*.xml"))
        + list((ORACLE / "fixtures").glob("*.zip"))
    )
    for docx_path in fixture_paths:
        fixtures.append({
            "name": docx_path.name,
            "sha256": sha256(docx_path),
            "bytes": docx_path.stat().st_size,
        })

    expected = []
    for path in sorted((ORACLE / "expected").rglob("*")):
        if path.is_file():
            expected.append({
                "path": str(path.relative_to(ROOT)),
                "sha256": sha256(path),
                "bytes": path.stat().st_size,
            })

    matrix_patterns = json.loads((ROOT / "testdata" / "regex" / "patterns.json").read_text())
    matrix_expected = ROOT / "testdata" / "regex" / "expected.jsonl"
    matrix_inputs = json.loads((ROOT / "oracle" / "regex" / "inputs.json").read_text())

    manifest = {
        "schema": 1,
        "wheel": {
            "name": WHEEL_NAME,
            "sha256": WHEEL_SHA256,
            "vendored": False,
            "reason": "PolyForm-Strict-1.0.0 prohibits redistribution; see docs/compliance.md",
        },
        "toolchain": {
            "python": platform.python_version(),
            "pydantic": pydantic_version,
            "python-docx": docx_version,
            "snowballstemmer": snowball_version,
            "go": tool_version(["go", "version"]),
            "node": tool_version(["node", "--version"]),
        },
        "fixtures": fixtures,
        "expected": expected,
        "regex_matrix": {
            "patterns_file": "testdata/regex/patterns.json",
            "patterns_sha256": sha256(ROOT / "testdata" / "regex" / "patterns.json"),
            "entries": matrix_patterns["union"],
            "distinct_patterns": matrix_patterns["distinct_patterns"],
            "inputs": len(matrix_inputs),
            "modes": 3,
            "cases": matrix_patterns["union"] * len(matrix_inputs) * 3,
            "expected_file": "testdata/regex/expected.jsonl",
            "expected_sha256": sha256(matrix_expected),
        },
    }
    out = ORACLE / "MANIFEST.json"
    out.write_text(json.dumps(manifest, indent=1, ensure_ascii=False) + "\n", encoding="utf-8")
    print(f"wrote {out.relative_to(ROOT)}: {len(fixtures)} fixtures, {len(expected)} expected files")
    return 0


if __name__ == "__main__":
    sys.exit(main())
