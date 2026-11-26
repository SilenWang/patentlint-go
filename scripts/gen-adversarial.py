#!/usr/bin/env python
"""Generate the adversarial and long-document inputs the browser evidence runs use.

Nothing here is committed: `scripts/e2e-web.mjs` writes everything to a
temporary directory, so the frozen oracle's fixtures stay untouched.

    pixi run python scripts/gen-adversarial.py --out /tmp/s4-inputs

Files:
  truncated.docx    valid DOCX cut after 200 bytes          -> not_word_package
  encrypted.docx    OLE2 header + UTF-16 "EncryptedPackage" -> encrypted_office
  zip-bomb.docx     one 33 MiB document.xml                 -> zip_limit_exceeded
  long.docx         600-paragraph US-shaped filing           -> benchmark input
  adversarial.docx  6 MiB unpunctuated runs                  -> regex guard input
  slow.docx         24 MiB unpunctuated runs                 -> cancellation input
"""
from __future__ import annotations

import argparse
import zipfile
from pathlib import Path
from sys import path

path.insert(0, str(Path(__file__).resolve().parent))
from gen_stress_docx import build_adversarial, build_long  # noqa: E402

from docx import Document


def utf16le(text: str) -> bytes:
    return text.encode("utf-16-le")


def write_truncated(out: Path, source: Path) -> None:
    (out / "truncated.docx").write_bytes(source.read_bytes()[:200])


def write_encrypted(out: Path) -> None:
    ole2 = bytes([0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1])
    (out / "encrypted.docx").write_bytes(ole2 + utf16le("EncryptedPackage"))


def write_zip_bomb(out: Path) -> None:
    with zipfile.ZipFile(out / "zip-bomb.docx", "w", zipfile.ZIP_DEFLATED, compresslevel=9) as zf:
        zf.writestr("document.xml", b"\0" * (33 << 20))


def write_docx(out: Path, name: str, builder, **kwargs) -> None:
    document = Document()
    builder(document, **kwargs)
    document.save(out / name)


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", required=True)
    parser.add_argument("--fixtures", default="oracle/fixtures")
    args = parser.parse_args()
    out = Path(args.out)
    out.mkdir(parents=True, exist_ok=True)

    source = Path(args.fixtures) / "cn_ok.docx"
    write_truncated(out, source)
    write_encrypted(out)
    write_zip_bomb(out)
    write_docx(out, "long.docx", build_long, paragraphs=600, chars=120)
    write_docx(out, "adversarial.docx", build_adversarial, paragraphs=4, chars=1 << 20)
    write_docx(out, "slow.docx", build_adversarial, paragraphs=4, chars=4 << 20)

    for name in ("truncated.docx", "encrypted.docx", "zip-bomb.docx", "long.docx", "adversarial.docx", "slow.docx"):
        path = out / name
        print(f"{name}: {path.stat().st_size} bytes")


if __name__ == "__main__":
    main()
