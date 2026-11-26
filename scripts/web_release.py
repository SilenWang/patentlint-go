#!/usr/bin/env python
"""Assemble release.json and the generated service worker.

Two packages are versioned independently so either can be rolled back without
touching the other:

  core  dist/core-<version>.wasm + dist/wasm_exec-<version>.js
  pdf   dist/pdf-report-<version>.js

`release.json` always carries the current package pair plus `previous`, which
scripts/rollback.sh swaps in. Because artifact paths embed the version, the old
files stay on disk (and in the service-worker cache) and a rollback never needs
a rebuild.

Usage:
  python scripts/web_release.py new <version> <dist-dir> <release.json>
  python scripts/web_release.py rollback <core|pdf|all> <release.json>
  python scripts/web_release.py sw <release.json> <template> <out>
"""
from __future__ import annotations

import gzip
import hashlib
import json
import sys
from datetime import datetime, timezone
from pathlib import Path


def sha256(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def artifact(path: Path, version: str, url: str) -> dict:
    raw = path.read_bytes()
    return {
        "version": version,
        "url": url,
        "sha256": sha256(path),
        "bytes": len(raw),
        "gzipBytes": len(gzip.compress(raw, 9)),
    }


def read_release(path: Path) -> dict | None:
    if not path.exists():
        return None
    try:
        return json.loads(path.read_text())
    except json.JSONDecodeError:
        return None


def shell_digest() -> str:
    digest = hashlib.sha256()
    for name in ("index.html", "app.js", "app.css", "worker.js", "manifest.webmanifest"):
        digest.update(Path("web", name).read_bytes())
    return digest.hexdigest()


def make_id(release: dict) -> str:
    return "-".join([
        release["app"],
        release["core"]["version"],
        release["pdf"]["version"],
        release["core"]["sha256"][:8],
        release["pdf"]["sha256"][:8],
        shell_digest()[:8],
    ])


def cmd_new(argv: list[str]) -> int:
    if len(argv) != 3:
        print(__doc__, file=sys.stderr)
        return 2
    version, dist_arg, release_arg = argv
    dist = Path(dist_arg)
    release_path = Path(release_arg)

    core_path = dist / f"core-{version}.wasm"
    exec_path = dist / f"wasm_exec-{version}.js"
    pdf_path = dist / f"pdf-report-{version}.js"
    for path in (core_path, exec_path, pdf_path):
        if not path.is_file():
            print(f"missing build artifact: {path}", file=sys.stderr)
            return 1

    previous = read_release(release_path)
    previous_block = None
    if previous and previous.get("app") != version:
        previous_block = {
            "app": previous.get("app"),
            "id": previous.get("id") or make_id(previous),
            "core": previous.get("core"),
            "pdf": previous.get("pdf"),
        }

    release = {
        "app": version,
        "generatedAt": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "core": artifact(core_path, version, f"/dist/core-{version}.wasm"),
        "pdf": artifact(pdf_path, version, f"/dist/pdf-report-{version}.js"),
        "previous": previous_block,
    }
    release["core"]["wasmExec"] = f"/dist/wasm_exec-{version}.js"
    release["id"] = make_id(release)
    release_path.write_text(json.dumps(release, indent=2, sort_keys=True) + "\n")
    prune(dist, release)
    print(
        f"release {version}: core {release['core']['bytes']} B "
        f"(gzip {release['core']['gzipBytes']} B), pdf {release['pdf']['bytes']} B "
        f"(gzip {release['pdf']['gzipBytes']} B)"
    )
    return 0


def keep_set(release: dict) -> set[str]:
    names: set[str] = set()
    for rel in (release, release.get("previous") or {}):
        if not rel:
            continue
        if rel.get("core"):
            names.add(Path(rel["core"]["url"]).name)
            names.add(Path(rel["core"].get("wasmExec", "")).name)
        if rel.get("pdf"):
            names.add(Path(rel["pdf"]["url"]).name)
    return names


def prune(dist: Path, release: dict) -> None:
    keep = keep_set(release)
    for path in dist.iterdir():
        if not path.is_file():
            continue
        if path.name.startswith(("core-", "wasm_exec-", "pdf-report-")) and path.name not in keep:
            path.unlink()


def cmd_rollback(argv: list[str]) -> int:
    if len(argv) != 2:
        print(__doc__, file=sys.stderr)
        return 2
    target, release_arg = argv
    if target not in ("core", "pdf", "all"):
        print("rollback target must be core, pdf or all", file=sys.stderr)
        return 2
    release_path = Path(release_arg)
    release = read_release(release_path)
    if not release:
        print(f"no readable release at {release_path}", file=sys.stderr)
        return 1
    previous = release.get("previous")
    if not previous or not previous.get("core") or not previous.get("pdf"):
        print("no previous release to roll back to", file=sys.stderr)
        return 1

    old = {"app": release["app"], "id": release.get("id") or make_id(release), "core": release["core"], "pdf": release["pdf"]}
    if target in ("core", "all"):
        release["core"] = previous["core"]
    if target in ("pdf", "all"):
        release["pdf"] = previous["pdf"]
    release["previous"] = old
    release["id"] = make_id(release)
    release["rolledBackAt"] = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    release_path.write_text(json.dumps(release, indent=2, sort_keys=True) + "\n")
    print(f"rolled back {target}: core {release['core']['version']}, pdf {release['pdf']['version']}")
    return 0


def cmd_sw(argv: list[str]) -> int:
    if len(argv) != 3:
        print(__doc__, file=sys.stderr)
        return 2
    release_arg, template_arg, out_arg = argv
    release = read_release(Path(release_arg))
    if not release:
        print(f"no readable release at {release_arg}", file=sys.stderr)
        return 1
    release_id = release.get("id") or make_id(release)
    template = Path(template_arg).read_text()
    Path(out_arg).write_text(template.replace("__RELEASE_ID__", release_id))
    print(f"sw.js release id {release_id}")
    return 0


def main(argv: list[str]) -> int:
    if not argv:
        print(__doc__, file=sys.stderr)
        return 2
    command, rest = argv[0], argv[1:]
    handlers = {"new": cmd_new, "rollback": cmd_rollback, "sw": cmd_sw}
    if command not in handlers:
        print(__doc__, file=sys.stderr)
        return 2
    return handlers[command](rest)


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
