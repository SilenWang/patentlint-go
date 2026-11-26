#!/usr/bin/env python3
"""Dump python-docx 1.2.0 paragraph/numbering/section facts for parity tests.

Run with the S1 Pixi environment (python-docx 1.2.0). The output is derived
data (text plus numbering ids), committed as internal/docx/testdata/parity.json.
"""
from __future__ import annotations
import json, sys, glob, hashlib
from pathlib import Path

from docx import Document
from docx.oxml.ns import qn

FIX = Path(sys.argv[1])
OUT = Path(sys.argv[2])

def num(id_, ilvl):
    pPr = id_._element.find(qn("w:pPr"))
    if pPr is None: return None, 0
    numPr = pPr.find(qn("w:numPr"))
    if numPr is None: return None, 0
    numId = numPr.find(qn("w:numId"))
    ilvl_e = numPr.find(qn("w:ilvl"))
    il = int(ilvl_e.get(qn("w:val")) or 0) if ilvl_e is not None else 0
    if numId is None: return None, il
    v = numId.get(qn("w:val"))
    if v is None or v == "0": return None, il
    return v, il

def normalize(text):
    for src, dst in {"\u200b":"", "\u200c":"", "\u200d":"", "\ufeff":"", "\u00a0":" "}.items():
        text = text.replace(src, dst)
    return text

rows = []
for f in sorted(FIX.glob("*.docx")):
    d = Document(str(f))
    paras = []
    for p in d.paragraphs:
        nid, ilvl = num(p, 0)
        paras.append({
            "text": p.text,
            "num_id": nid or "",
            "ilvl": ilvl,
            "sect": (p._element.find(qn("w:pPr")) is not None
                     and p._element.find(qn("w:pPr")).find(qn("w:sectPr")) is not None),
        })
    body = d.element.body
    tracked = len(body.findall('.//' + qn('w:del'))) > 0 or len(body.findall('.//' + qn('w:ins'))) > 0
    sections = []
    for s in d.sections:
        h = s.header
        sections.append({
            "linked": h.is_linked_to_previous,
            "header": "\n".join(normalize(p.text).strip() for p in h.paragraphs
                                if normalize(p.text).strip()),
        })
    full = "\n".join(normalize(p.text).strip() for p in d.paragraphs)
    rows.append({
        "fixture": f.name,
        "paragraphs": paras,
        "sections": sections,
        "tables": len(d.tables),
        "has_tracked_changes": tracked,
        "full_text_sha256": hashlib.sha256(full.encode()).hexdigest(),
    })

OUT.parent.mkdir(parents=True, exist_ok=True)
OUT.write_text(json.dumps({"python_docx": "1.2.0", "fixtures": rows}, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
print(f"wrote {OUT} ({sum(len(r['paragraphs']) for r in rows)} paragraphs)")
