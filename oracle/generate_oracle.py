#!/usr/bin/env python3
"""Regenerate the frozen oracle from the pinned PatentLint wheel.

This script is the only place that runs the Python reference implementation.
It writes:
  oracle/expected/reportdata_empty.json   - contract skeleton (all defaults)
  oracle/expected/reportdata_full.json    - a fully populated ReportData
  oracle/expected/fixtures/<name>.json    - one normalized report per fixture
  oracle/expected/float_probes.json       - float formatting probes
  oracle/expected/case_index.json         - input/output sha256 + counts

Requires the wheel at oracle/vendor/ (see oracle/vendor/README.md) and the
exact dependency versions pinned in pixi.toml. Never run this with a different
pydantic: float formatting changes between minor versions.
"""

from __future__ import annotations

import hashlib
import json
import platform
import sys
from pathlib import Path

import pydantic
from patentlint.models import (
    CheckItem,
    ClaimTreeGroup,
    ClaimTreeRow,
    CompletenessGap,
    ImpactItem,
    Jurisdiction,
    ReportData,
    RubricGrade,
    RubricSection,
    SectionGrade,
    UnsupportedTerm,
)
from patentlint.pipeline import analyze_bytes

ROOT = Path(__file__).resolve().parent.parent
FIXTURES = ROOT / "oracle" / "fixtures"
OUT = ROOT / "oracle" / "expected"

JURISDICTION_BY_PREFIX = {
    "us_": "US",
    "epc_": "EPC",
    "cn_": "CN",
    "tw_": "TW",
    "empty": "US",
}


def sha256(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def jurisdiction_for(name: str) -> str:
    for prefix, jur in JURISDICTION_BY_PREFIX.items():
        if name.startswith(prefix):
            return jur
    raise SystemExit(f"no jurisdiction mapping for fixture {name}")


def normalized_json(model) -> str:
    """Serialize exactly like the browser report and add a trailing newline."""
    return model.model_dump_json() + "\n"


def empty_shell() -> str:
    """A ReportData with every optional field at its default value."""
    rd = ReportData(
        paragraph_count=0,
        total_claims=0,
        independent_count=0,
        dependent_count=0,
        figure_count=0,
        abstract_word_count=0,
        specification_checks=[],
        claims_checks=[],
        abstract_checks=[],
        drawings_checks=[],
        claim_trees=[],
    )
    return normalized_json(rd)


def full_sample() -> str:
    """A populated ReportData that exercises every field and nested model.

    Values are synthetic but type-correct; the point is field order,
    nullability and encoding, not analysis truth.
    """
    rd = ReportData(
        jurisdiction=Jurisdiction.CN,
        patent_type="invention",
        paragraph_count=42,
        total_claims=3,
        independent_count=1,
        dependent_count=2,
        figure_count=2,
        abstract_word_count=55,
        specification_checks=[
            CheckItem(
                status="amend",
                message="Paragraph numbering is not sequential.",
                message_key="check.cn.spec.numbering.amend",
                details="Expected [0001], found [0001].",
                details_key="check.cn.spec.numbering.amend.details",
                details_params={"found": "0001", "expected": "0002", "count": 2},
                reference="CN Guidelines Part II Ch. 2 §2.2",
                diagnostics={"extraction_path": "fallthrough", "matched": False, "charlen": 13},
            ),
            CheckItem(
                status="pass",
                message="Specification title present.",
                message_key="check.cn.spec.title.pass",
            ),
        ],
        claims_checks=[
            CheckItem(
                status="verify",
                message="Claim 2 may lack antecedent basis for 'the processor'.",
                message_key="check.cn.claims.antecedentBasis.verify",
                details_params={"claim": 2, "term": "the processor"},
            )
        ],
        abstract_checks=[],
        drawings_checks=[
            CheckItem(status="pass", message="Figure labels are sequential.", message_key="check.cn.drawings.sequential.pass")
        ],
        claim_trees=[
            ClaimTreeGroup(
                label="Product Claims",
                rows=[
                    ClaimTreeRow(claim_id=1, claim_type="Independent", chain="1", claim_text="一种装置…"),
                    ClaimTreeRow(claim_id=2, claim_type="Dependent", chain="2 ← 1", claim_text="根据权利要求1…"),
                ],
            )
        ],
        antecedent_basis_issues=[
            {"claim": 2, "term": "the processor", "first_seen": 1, "ok": False}
        ],
        unsupported_terms=[
            UnsupportedTerm(
                claim_number=2,
                phrase="the processor",
                tiers_checked=["exact", "stemmed"],
                cross_ref="[0005]",
            )
        ],
        likely_patent=True,
        patent_detection_reason="content_and_script",
        has_tracked_changes=True,
        has_scanned_fallback=False,
        jurisdiction_mismatch=True,
        suggested_jurisdiction="TW",
        epc_unsupported_language="de",
        rubric_grade=RubricGrade(
            rubric_version="1.0",
            score=87,
            letter="B+",
            cap_reason="1 FIX caps grade at B-",
            section_grades=[
                SectionGrade(
                    section=RubricSection.CLAIMS,
                    weight=45,
                    effective_weight=0.5,
                    score=90,
                    fix_count=1,
                    review_count=2,
                    pass_count=7,
                    applicable=True,
                ),
                SectionGrade(
                    section=RubricSection.DRAWINGS,
                    weight=10,
                    effective_weight=0.0,
                    score=100,
                    fix_count=0,
                    review_count=0,
                    pass_count=0,
                    applicable=False,
                ),
            ],
            impact_list=[
                ImpactItem(
                    message_key="check.cn.claims.antecedentBasis.verify",
                    section=RubricSection.CLAIMS,
                    status="verify",
                    delta=3,
                )
            ],
            completeness_gap=CompletenessGap(missing_sections=["abstract"]),
        ),
    )
    return normalized_json(rd)


def float_probes() -> list[dict]:
    values = [
        0.0,
        -0.0,
        1.0,
        20.0,
        0.1,
        0.0001,
        0.00001,
        1e-6,
        1.5e-7,
        1e15,
        1e16,
        1.2345678901234567,
        123456789012345.0,
        1.7976931348623157e308,
        5e-324,
        2.2250738585072014e-308,
        0.5,
        3.141592653589793,
        float("nan"),
        float("inf"),
        float("-inf"),
    ]
    out = []
    for v in values:
        payload = ReportData(
            paragraph_count=0,
            total_claims=0,
            independent_count=0,
            dependent_count=0,
            figure_count=0,
            abstract_word_count=0,
            specification_checks=[],
            claims_checks=[],
            abstract_checks=[],
            drawings_checks=[],
            claim_trees=[],
            rubric_grade=RubricGrade(
                section_grades=[SectionGrade(
                    section=RubricSection.CLAIMS,
                    weight=45,
                    effective_weight=v,
                    score=0,
                )]
            ),
        ).model_dump_json()
        # Pull out just the encoded number for a readable probe file.
        marker = '"effective_weight":'
        start = payload.index(marker) + len(marker)
        end = payload.index(",", start)
        out.append({"input_repr": repr(v), "encoded": payload[start:end]})
    return out


def main() -> int:
    if pydantic.VERSION != "2.10.5":
        raise SystemExit(f"oracle requires pydantic 2.10.5, found {pydantic.VERSION}")
    OUT.mkdir(parents=True, exist_ok=True)
    (OUT / "fixtures").mkdir(exist_ok=True)

    (OUT / "reportdata_empty.json").write_text(empty_shell(), encoding="utf-8")
    (OUT / "reportdata_full.json").write_text(full_sample(), encoding="utf-8")
    (OUT / "float_probes.json").write_text(
        json.dumps(float_probes(), indent=1, ensure_ascii=False) + "\n", encoding="utf-8"
    )

    index = {
        "generated_with": {
            "python": platform.python_version(),
            "pydantic": pydantic.VERSION,
        },
        "fixtures": [],
    }
    fixture_paths = sorted(
        list(FIXTURES.glob("*.docx")) + list(FIXTURES.glob("*.xml")) + list(FIXTURES.glob("*.zip"))
    )
    for docx in fixture_paths:
        jur = jurisdiction_for(docx.name)
        raw = docx.read_bytes()
        entry = {
            "fixture": docx.name,
            "jurisdiction": jur,
            "input_sha256": sha256(docx),
        }
        try:
            result = analyze_bytes(raw, docx.name, jurisdiction=Jurisdiction(jur))
            rd = result.to_report_data()
            text = normalized_json(rd)
            out_path = OUT / "fixtures" / (docx.stem + ".json")
            out_path.write_text(text, encoding="utf-8")
            data = json.loads(text)
            checks = sum(
                len(data.get(k) or [])
                for k in ("specification_checks", "claims_checks", "abstract_checks", "drawings_checks")
            )
            entry.update({
                "outcome": "report",
                "output_sha256": hashlib.sha256(text.encode()).hexdigest(),
                "check_items": checks,
                "rubric_letter": (data.get("rubric_grade") or {}).get("letter"),
            })
            print(f"{docx.name:20s} {jur:4s} checks={checks}")
        except RecursionError as exc:
            # The two `*_cycle` fixtures describe a claim dependency loop. The
            # Python oracle recurses until CPython's stack limit and raises.
            # Freeze that as a contract error, not as a fixture failure.
            entry.update({
                "outcome": "recursion_error",
                "error_type": type(exc).__name__,
                "error_message": "maximum recursion depth exceeded",
                "python_recursion_limit": sys.getrecursionlimit(),
            })
            print(f"{docx.name:20s} {jur:4s} RecursionError (frozen as contract error)")
        index["fixtures"].append(entry)

    (OUT / "case_index.json").write_text(
        json.dumps(index, indent=1, ensure_ascii=False) + "\n", encoding="utf-8"
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
