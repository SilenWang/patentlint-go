#!/usr/bin/env python3
"""Generate the S3 CN/TW/ST.36 fixtures.

Run with the pinned Pixi environment (python-docx 1.2.0). Writes:
  oracle/fixtures/cn_xml.xml      CNIPA filing XML (cn-application-body)
  oracle/fixtures/cn_zip.zip      the same XML inside a converter package
  oracle/fixtures/cn_rejects.docx CN counter-example (numbering, claims, title)
  oracle/fixtures/tw_rejects.docx TW counter-example (bracketless headers,
                                  symbol-table coverage, claim punctuation)
  oracle/fixtures/cn_dtd.xml      XML with a DTD entity declaration (the
                                  entity-expansion boundary case)

The expected reports are produced by oracle/generate_oracle.py, which maps the
fixture prefix to a jurisdiction (cn_ -> CN, tw_ -> TW).
"""
from __future__ import annotations

import zipfile
from pathlib import Path

from docx import Document
from docx.enum.section import WD_SECTION
from docx.shared import Pt

ROOT = Path(__file__).resolve().parent.parent
FIX = ROOT / "oracle" / "fixtures"

CN_XML = """<?xml version="1.0" encoding="UTF-8"?>
<cn-application-body>
  <application-reference appl-type="invention"/>
  <description>
    <invention-title>一种专利草稿检查系统</invention-title>
    <technical-field><p num="1">本发明涉及一种专利草稿检查系统。</p></technical-field>
    <background-art><p num="2">现有专利草稿容易出现错误。</p></background-art>
    <disclosure><p num="3">本发明提供一种专利草稿检查系统，包括处理器与存储器。</p></disclosure>
    <description-of-drawings><p num="4">图1为系统框图。</p></description-of-drawings>
    <mode-for-invention><p num="5">如图1所示，系统10包括处理器20与存储器30。</p></mode-for-invention>
  </description>
  <cn-claims>
    <claim num="1"><claim-text>1. 一种专利草稿检查系统，其特征在于，包括：处理器；以及存储器。</claim-text></claim>
    <claim num="2"><claim-text>2. 如权利要求1所述的系统，其特征在于，所述处理器分析权利要求树。</claim-text></claim>
  </cn-claims>
  <cn-abstract><p>本发明公开一种专利草稿检查系统，用于检查专利草稿的缺陷。</p></cn-abstract>
  <cn-drawings><figure num="1"/></cn-drawings>
</cn-application-body>
"""

CN_DTD = """<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE cn-application-body [
  <!ENTITY boom "aaaaaaaaaa">
]>
<cn-application-body>
  <description>
    <invention-title>&boom;</invention-title>
    <technical-field><p num="1">本发明涉及一种专利草稿检查系统。</p></technical-field>
  </description>
</cn-application-body>
"""


def make_cn_rejects() -> None:
    doc = Document()
    section = doc.sections[0]

    def para(text: str) -> None:
        doc.add_paragraph(text)

    para("说明书")
    para("一种专利草稿检查系统及其应用")          # title (no 发明名称: prefix)
    para("技术领域")
    para("[0001]本发明涉及一种专利草稿检查系统。")  # manual numbering -> amendDocx
    para("背景技术")
    para("现有草稿容易出现错误")                    # missing 。 -> paragraphEnding
    para("发明内容")
    para("本发明提供一种专利草稿检查系统，包括处理器与存储器。")
    para("附图说明")
    para("图1为系统框图。")
    para("具体实施方式")
    para("如图1所示，系统10包括处理器20与存储器30。")
    doc.add_section(WD_SECTION.NEW_PAGE)
    para("权利要求书")
    para("1. 专利草稿检查系统，包括处理器；以及存储器。")  # no 一种 -> preamble verify
    para("2. 如权利要求1所述的装置，其特征在于，所述处理器分析权利要求树。")  # subject mismatch
    doc.add_section(WD_SECTION.NEW_PAGE)
    para("说明书摘要")
    para("一种专利草稿检查系统，用于检查专利草稿的缺陷。")
    doc.save(FIX / "cn_rejects.docx")


def make_tw_rejects() -> None:
    doc = Document()
    doc.add_paragraph("發明名稱")                                  # bare header -> bracketFormat
    doc.add_paragraph("一種專利草稿檢查系統")
    doc.add_paragraph("【技術領域】本發明係關於一種專利草稿檢查系統。")
    doc.add_paragraph("【先前技術】習知專利草稿容易出現錯誤。")
    doc.add_paragraph("【發明內容】本發明提供一種專利草稿檢查系統，包含處理器與記憶體。")
    doc.add_paragraph("【圖式簡單說明】圖1為系統方塊圖。")          # no 【】 on 發明名稱
    doc.add_paragraph("【實施方式】如圖1所示，系統10包含處理器20與記憶體30。")
    doc.add_paragraph("【符號說明】")
    doc.add_paragraph("10:系統")
    doc.add_paragraph("【發明申請專利範圍】")
    doc.add_paragraph("1. 一種專利草稿檢查系統，其特徵在於，包含：一處理器；以及一記憶體")  # missing 。
    doc.add_paragraph("2. 如請求項1所述之一種專利草稿檢查系統，其特徵在於，該處理器分析請求項樹。")
    doc.add_paragraph("【發明摘要】")
    doc.add_paragraph("一種專利草稿檢查系統，用於檢查專利草稿之缺失。")
    doc.save(FIX / "tw_rejects.docx")


def make_st36() -> None:
    (FIX / "cn_xml.xml").write_text(CN_XML, encoding="utf-8")
    (FIX / "cn_dtd.xml").write_text(CN_DTD, encoding="utf-8")
    with zipfile.ZipFile(FIX / "cn_zip.zip", "w", zipfile.ZIP_DEFLATED) as zf:
        zf.writestr("patent.xml", CN_XML)
        zf.writestr("readme.txt", "CNIPA converter package\n")


if __name__ == "__main__":
    make_cn_rejects()
    make_tw_rejects()
    make_st36()
    print("wrote S3 fixtures")
