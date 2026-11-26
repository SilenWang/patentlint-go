#!/usr/bin/env python3
"""Dump the CN/TW parser and per-check facts from the frozen wheel.

Run with the pinned Pixi environment (python 3.12.7, pydantic 2.10.5) and the
PolyForm-Strict wheel installed (`pixi run python -m pip install --no-deps
<wheel>`). The output is derived data (section groupings, parsed claim fields,
one CheckItem list per check function) committed as
internal/pipeline/testdata/cn_tw_parity.json so the Go port can be pinned
layer by layer without the wheel.

Usage: pixi run python tools/dump_cn_tw_parity.py oracle/fixtures <out.json>
"""
from __future__ import annotations

import json
import sys
from pathlib import Path

from patentlint.analysis import (
    cn_abstract as cnabs,
    cn_claims as cncl,
    cn_spec_support as cnss,
    cn_specification as cnspec,
    tw_abstract as twabs,
    tw_claims as twcl,
    tw_cross_reference as twxref,
    tw_spec_support as twss,
    tw_specification as twspec,
)
from patentlint.parser.claims_cn import parse_cn_claims_docx
from patentlint.parser.docx_loader import load_docx_cn, load_docx_tw
from patentlint.parser.sections_cn import (
    classify_document_cn,
    extract_cn_sections_from_docx,
)
from patentlint.parser.sections_tw import classify_document_tw, extract_tw_sections

FIX = Path(sys.argv[1])
OUT = Path(sys.argv[2])


def checks(fn, *args, **kwargs):
    out = []
    for c in fn(*args, **kwargs):
        if hasattr(c, "model_dump_json"):
            out.append(json.loads(c.model_dump_json()))
        else:
            out.append(c)
    return out


def claim_rows(claims):
    return [
        {
            "id": c.id,
            "text": c.text,
            "independent": c.independent,
            "multiple_dependent": c.multiple_dependent,
            "method_claim": c.method_claim,
            "dependencies": list(c.dependencies),
            "quoted_references": list(c.quoted_references),
        }
        for c in claims
    ]


def symbol_rows(entries):
    return [{"numeral": e.numeral, "name": e.name} for e in entries]


def cn_fixture(path: Path) -> dict:
    loaded = load_docx_cn(path)
    all_paras = [p for s in loaded.sections for p in s.paragraphs]
    likely, reason = classify_document_cn(all_paras)
    doc = extract_cn_sections_from_docx(loaded.sections)

    row = {
        "fixture": path.name,
        "jurisdiction": "CN",
        "loader": {
            "sections": [
                {
                    "header_text": s.header_text,
                    "paragraphs": list(s.paragraphs),
                    "numpr_flags": list(s.numpr_flags),
                }
                for s in loaded.sections
            ],
            "has_tracked_changes": loaded.has_tracked_changes,
        },
        "detection": {"likely_patent": likely, "reason": reason.value},
        "document": {
            "patent_type": doc.patent_type.value,
            "title": doc.title,
            "technical_field": list(doc.technical_field),
            "background": list(doc.background),
            "summary": list(doc.summary),
            "drawings_description": list(doc.drawings_description),
            "detailed_description": list(doc.detailed_description),
            "claims": claim_rows(doc.claims),
            "abstract_text": doc.abstract_text,
            "abstract_char_count": doc.abstract_char_count,
            "paragraph_numbers": list(doc.paragraph_numbers),
            "figure_count": doc.figure_count,
            "figure_refs": list(doc.figure_refs),
            "has_paragraph_numbering": doc.has_paragraph_numbering,
            "input_format": doc.input_format,
            "has_doc_page_fallback": doc.has_doc_page_fallback,
            "section_source_strategies": dict(doc.section_source_strategies),
            "section_order": list(doc.section_order),
        },
        "checks": {
            "specification": {
                "required_sections": checks(cnspec.check_required_sections, doc),
                "section_ordering": checks(cnspec.check_section_ordering, doc),
                "paragraph_numbering": checks(cnspec.check_paragraph_numbering, doc),
                "paragraph_ending": checks(cnspec.check_paragraph_ending, doc),
                "figure_ref_consistency": checks(cnspec.check_figure_reference_consistency, doc),
                "numeral_consistency": checks(cnspec.check_numeral_consistency_cn, doc),
                "patent_type_terminology": checks(cnspec.check_patent_type_terminology, doc),
                "title": checks(cnspec.check_title, doc),
                "claim_reference": checks(cnspec.check_spec_claim_reference, doc),
            },
            "claims": {
                "sequential": checks(cncl.check_claims_sequential, doc),
                "dependency_format": checks(cncl.check_dependency_format, doc),
                "independent_preamble": checks(cncl.check_independent_preamble, doc),
                "self_dependent": checks(cncl.check_self_dependent, doc),
                "forward_dependency": checks(cncl.check_forward_dependency, doc),
                "single_sentence": checks(cncl.check_single_sentence, doc),
                "ref_numeral_parens": checks(cncl.check_reference_numeral_parentheses, doc),
                "subject_consistency": checks(cncl.check_subject_name_consistency, doc),
                "transition_phrase": checks(cncl.check_transition_phrase, doc),
                "dependent_ordering": checks(cncl.check_dependent_ordering, doc),
                "tw_terminology": checks(cncl.check_tw_terminology, doc),
                "spec_reference": checks(cncl.check_claims_spec_reference, doc),
                "multi_multi_dep": checks(cncl.check_multi_multi_dependency, doc),
                "connection_relationships": checks(cncl.check_connection_relationships_cn, doc),
                "excess_claims": checks(cncl.check_excess_claims_count_cn, doc),
                "indefinite_wording": checks(cncl.check_indefinite_wording_cn, doc),
                "omnibus": checks(cncl.check_omnibus_claims, doc),
                "markush_open_transition": checks(cncl.check_markush_open_transition, doc),
                "crm_non_transitory": checks(cncl.check_crm_non_transitory_cn, doc),
                "antecedent_basis": checks(cncl.check_antecedent_basis_cn, doc),
            },
            "abstract": {
                "char_count": checks(cnabs.check_abstract_char_count, doc),
                "title_match": checks(cnabs.check_abstract_title_match, doc),
                "commercial_language": checks(cnabs.check_commercial_language, doc),
            },
            "drawings": {
                "figure_count": checks(cnabs.check_figure_count, doc),
                "prior_art": checks(cnabs.check_drawings_prior_art, doc),
                "figures_sequential": checks(cnabs.check_figures_sequential, doc),
            },
        },
    }
    # spec-support is a pipeline-level adapter (returns UnsupportedTerm rows,
    # not CheckItems); dump the structured terms and the emitted tile.
    unsupported = cnss.check_spec_support_cn(doc)
    row["spec_support_terms"] = [
        {
            "claim_number": t.claim_number,
            "phrase": t.phrase,
            "tiers_checked": list(t.tiers_checked),
            "cross_ref": t.cross_ref,
        }
        for t in unsupported
    ]
    row["antecedent_issues"] = cncl.check_antecedent_basis_cn(doc)
    return row


def tw_fixture(path: Path) -> dict:
    loaded = load_docx_tw(path)
    likely, reason = classify_document_tw(loaded.paragraphs)
    doc = extract_tw_sections(loaded.paragraphs, loaded.paragraph_word_numbers)

    row = {
        "fixture": path.name,
        "jurisdiction": "TW",
        "loader": {
            "paragraphs": list(loaded.paragraphs),
            "paragraph_word_numbers": list(loaded.paragraph_word_numbers),
            "has_tracked_changes": loaded.has_tracked_changes,
        },
        "detection": {"likely_patent": likely, "reason": reason.value},
        "document": {
            "patent_type": doc.patent_type.value,
            "title": doc.title,
            "technical_field": list(doc.technical_field),
            "prior_art": list(doc.prior_art),
            "disclosure": list(doc.disclosure),
            "drawings_description": list(doc.drawings_description),
            "embodiment": list(doc.embodiment),
            "symbol_table": symbol_rows(doc.symbol_table),
            "claims": claim_rows(doc.claims),
            "abstract_text": doc.abstract_text,
            "abstract_char_count": doc.abstract_char_count,
            "representative_drawing": doc.representative_drawing,
            "representative_drawing_symbols": symbol_rows(doc.representative_drawing_symbols),
            "figure_refs": list(doc.figure_refs),
            "paragraph_numbers": list(doc.paragraph_numbers),
            "has_paragraph_numbering": doc.has_paragraph_numbering,
            "body_paragraph_word_numbers": list(doc.body_paragraph_word_numbers),
            "section_order": list(doc.section_order),
            "bracketless_section_headers": list(doc.bracketless_section_headers),
            "abstract_header_seen": doc.abstract_header_seen,
            "claims_header_seen": doc.claims_header_seen,
            "claims_section_paragraph_count": doc.claims_section_paragraph_count,
            "claims_first_paragraph_starts_with_bracket": (
                doc.claims_first_paragraph_starts_with_bracket
            ),
            "unknown_bracket_headers_in_claims": doc.unknown_bracket_headers_in_claims,
            "input_format": doc.input_format,
        },
        "checks": {
            "specification": {
                "required_sections": checks(twspec.check_required_sections, doc),
                "section_ordering": checks(twspec.check_section_ordering, doc),
                "paragraph_numbering": checks(twspec.check_paragraph_numbering, doc),
                "paragraph_ending": checks(twspec.check_paragraph_ending, doc),
                "bracket_format": checks(twxref.check_bracket_format, doc),
                "figure_ref_consistency": checks(twspec.check_figure_ref_consistency, doc),
                "numeral_consistency": checks(twspec.check_numeral_consistency_tw, doc),
                "patent_type_terminology": checks(twspec.check_patent_type_terminology, doc),
                "title": checks(twspec.check_title, doc),
                "claim_reference": checks(twspec.check_spec_claim_reference, doc),
                "symbol_table_presence": checks(twspec.check_symbol_table_presence, doc),
                "symbol_table_coverage": checks(twspec.check_symbol_table_coverage_tw, doc),
                "symbol_table_consistency": checks(twspec.check_symbol_table_consistency, doc),
                "indigenous_terms": checks(twspec.check_indigenous_terms, doc),
                "symbol_vs_rep_drawing": checks(twxref.check_symbol_vs_rep_drawing, doc),
            },
            "claims": {
                "sequential": checks(twcl.check_claims_sequential, doc),
                "dependency_format": checks(twcl.check_dependency_format, doc),
                "independent_preamble": checks(twcl.check_independent_preamble, doc),
                "self_dependent": checks(twcl.check_self_dependent, doc),
                "circular_dependency": checks(twcl.check_circular_dependency, doc),
                "forward_dependency": checks(twcl.check_forward_dependency, doc),
                "single_sentence": checks(twcl.check_single_sentence, doc),
                "ref_numeral_parens": checks(twcl.check_ref_numeral_parens, doc),
                "subject_consistency": checks(twcl.check_subject_consistency, doc),
                "transition_phrase": checks(twcl.check_transition_phrase, doc),
                "cn_terminology": checks(twcl.check_cn_terminology, doc),
                "spec_drawing_ref": checks(twcl.check_spec_drawing_ref, doc),
                "multi_dep_on_multi_dep": checks(twcl.check_multi_dep_on_multi_dep, doc),
                "multi_dep_alternative": checks(twcl.check_multi_dep_alternative, doc),
                "title_subject_match": checks(twcl.check_title_subject_match, doc),
                "claims_symbol_table_consistency": checks(
                    twcl.check_claims_symbol_table_consistency, doc
                ),
                "connection_relationships": checks(twcl.check_connection_relationships_tw, doc),
                "excess_claims": checks(twcl.check_excess_claims_count_tw, doc),
                "indefinite_wording": checks(twcl.check_indefinite_wording_tw, doc),
                "markush_open_transition": checks(twcl.check_markush_open_transition_tw, doc),
                "omnibus": checks(twcl.check_omnibus_claims_tw, doc),
                "crm_non_transitory": checks(twcl.check_crm_non_transitory_tw, doc),
                "antecedent_basis": checks(twcl.check_antecedent_basis, doc),
            },
            "abstract": {
                "char_count": checks(twabs.check_abstract_char_count, doc),
                "title_match": checks(twabs.check_abstract_title_match, doc),
                "commercial_language": checks(twabs.check_commercial_language, doc),
                "representative_drawing": checks(twabs.check_representative_drawing, doc),
            },
            "drawings": {
                "figure_count": checks(twxref.check_figure_count, doc),
                "figures_sequential": checks(twxref.check_figures_sequential, doc),
            },
        },
    }
    unsupported = twss.check_spec_support_tw(doc)
    row["spec_support_terms"] = [
        {
            "claim_number": t.claim_number,
            "phrase": t.phrase,
            "tiers_checked": list(t.tiers_checked),
            "cross_ref": t.cross_ref,
        }
        for t in unsupported
    ]
    row["antecedent_issues"] = twcl.check_antecedent_basis(doc)
    return row


def main() -> None:
    rows = []
    for path in sorted(FIX.glob("*.docx")):
        if path.name.startswith("cn_"):
            rows.append(cn_fixture(path))
        elif path.name.startswith("tw_"):
            rows.append(tw_fixture(path))
    OUT.parent.mkdir(parents=True, exist_ok=True)
    OUT.write_text(
        json.dumps({"fixtures": rows}, ensure_ascii=False, indent=1) + "\n",
        encoding="utf-8",
    )
    print(f"wrote {OUT} ({len(rows)} fixtures)")


if __name__ == "__main__":
    main()
