#!/usr/bin/env python
"""Generate deterministic long / adversarial DOCX drafts for the S4 benchmarks.

The documents are synthetic and never committed: the benchmark script writes
them into a temporary directory, so the frozen oracle is untouched.

    pixi run python scripts/gen_stress_docx.py --out /tmp/long.docx --paragraphs 1800
    pixi run python scripts/gen_stress_docx.py --out /tmp/adv.docx --mode adversarial

`long` mirrors a US filing's shape (title, background, summary, detailed
description, 20 claims, abstract); `adversarial` repeats long unpunctuated runs
to exercise the regex timeout guards and the paragraph buffer.
"""
from __future__ import annotations

import argparse
from pathlib import Path

from docx import Document


def build_long(document: Document, paragraphs: int, chars: int) -> None:
    document.add_heading("SYSTEM AND METHOD FOR LOCAL PATENT DRAFT ANALYSIS", level=1)
    document.add_heading("BACKGROUND", level=2)
    for i in range(max(paragraphs // 6, 2)):
        document.add_paragraph(
            f"[{i + 1:04d}] Patent drafters review claim support manually. "
            "Existing tools upload the draft to a remote service, which is unacceptable for privileged material."
        )
    document.add_heading("SUMMARY", level=2)
    for i in range(max(paragraphs // 8, 2)):
        document.add_paragraph(
            f"[{i + 1:04d}] A local analyzer receives a DOCX package and reports rule findings without network access. "
            "The analyzer bounds decompression, XML depth and regular-expression matching time."
        )
    document.add_heading("DETAILED DESCRIPTION", level=2)
    for i in range(paragraphs):
        document.add_paragraph(
            f"[{i + 1:04d}] The processor executes instructions stored in the memory to analyse the patent draft. "
            f"The disclosure describes embodiment {i + 1} of the scoring pipeline in sufficient detail. "
            + "The system stores intermediate results in memory and never transmits the document."
        )
    document.add_heading("CLAIMS", level=2)
    document.add_paragraph("What is claimed is:")
    document.add_paragraph("1. A system comprising: a processor; and a memory storing instructions that, when executed, cause the system to analyze a patent draft locally.")
    for i in range(2, 21):
        document.add_paragraph(f"{i}. The system of claim {i - 1}, wherein the memory stores a scoring rule set.")
    document.add_heading("ABSTRACT", level=2)
    document.add_paragraph(
        "A local patent draft analyzer loads a document into memory, applies drafting rules in a worker, "
        "and reports findings without uploading the draft."
    )


def build_adversarial(document: Document, paragraphs: int, chars: int) -> None:
    document.add_heading("ADVERSARIAL DRAFT", level=1)
    run = "a" * max(chars, 1000) + "b"
    for i in range(max(paragraphs // 40, 4)):
        document.add_paragraph(f"[{i + 1:04d}] " + run)
    document.add_heading("CLAIMS", level=2)
    document.add_paragraph("1. A method comprising: " + ("x" * max(chars, 1000)) + ".")
    document.add_paragraph("2. The method of claim 1, wherein " + ("y" * max(chars, 1000)) + ".")


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", required=True)
    parser.add_argument("--paragraphs", type=int, default=1800)
    parser.add_argument("--chars", type=int, default=120)
    parser.add_argument("--mode", choices=["long", "adversarial"], default="long")
    args = parser.parse_args()

    document = Document()
    if args.mode == "long":
        build_long(document, args.paragraphs, args.chars)
    else:
        build_adversarial(document, args.paragraphs, args.chars)
    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    document.save(out)
    print(f"{out} {out.stat().st_size} bytes ({args.mode}, {args.paragraphs} paragraphs, {args.chars} chars)")


if __name__ == "__main__":
    main()
