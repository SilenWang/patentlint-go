#!/usr/bin/env python3
"""Generate the multi-section header fixture used by the docxgo spike.

Kept under testdata/docx (not oracle/fixtures) because it is a structural
probe for the DOCX reader, not an analysis fixture.

Each section gets its own header part: `is_linked_to_previous = False` must be
set *before* writing text, otherwise python-docx edits the inherited part and
silently overwrites a previous section's header.

Usage: python oracle/fixtures/make_headers_multi.py
"""

from __future__ import annotations

from pathlib import Path

from docx import Document
from docx.enum.section import WD_SECTION

ROOT = Path(__file__).resolve().parent.parent.parent
OUT = ROOT / "testdata" / "docx" / "headers_multi.docx"


def set_header(section, text: str, first: bool = False, even: bool = False) -> None:
    if first:
        section.different_first_page_header_footer = True
        slot = section.first_page_header
    elif even:
        slot = section.even_page_header
    else:
        slot = section.header
    slot.is_linked_to_previous = False
    slot.paragraphs[0].text = text


def main() -> int:
    doc = Document()

    s0 = doc.sections[0]
    set_header(s0, "SECTION-ONE DEFAULT HEADER")
    set_header(s0, "SECTION-ONE FIRST-PAGE HEADER", first=True)
    set_header(s0, "SECTION-ONE EVEN-PAGE HEADER", even=True)
    doc.add_paragraph("Title of the synthetic multi-section document")
    doc.add_paragraph("BACKGROUND")

    s1 = doc.add_section(WD_SECTION.NEW_PAGE)
    set_header(s1, "SECTION-TWO DEFAULT HEADER")
    doc.add_paragraph("SUMMARY")
    table = doc.add_table(rows=2, cols=2)
    table.cell(0, 0).text = "1. A system comprising a processor."
    table.cell(0, 1).text = "independent"
    table.cell(1, 0).text = "2. The system of claim 1, wherein the processor analyzes."
    table.cell(1, 1).text = "dependent"

    s2 = doc.add_section(WD_SECTION.NEW_PAGE)
    set_header(s2, "SECTION-THREE DEFAULT HEADER")
    doc.add_paragraph("CLAIMS")
    doc.add_paragraph("1. A system comprising: a processor; and a memory.")
    doc.add_paragraph("2. The system of claim 1, wherein the memory stores instructions.")
    doc.add_paragraph("ABSTRACT")
    doc.add_paragraph("A system analyses a patent draft locally.")

    OUT.parent.mkdir(parents=True, exist_ok=True)
    doc.save(OUT)
    print(f"wrote {OUT} ({OUT.stat().st_size} bytes)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
