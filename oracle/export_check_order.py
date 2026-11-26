#!/usr/bin/env python3
"""Export the canonical check order registry and the emission order actually
observed for every frozen fixture.

Two artifacts:

1. oracle/expected/check_order.json — the 346-key registry (bucket, group,
   idx). Used by cmd/orderreport to report monotonicity and unregistered keys.
2. testdata/order/baseline.json — per fixture and per section, the observed
   message_key sequence, its sha256, and registry membership. This is the
   emission-order baseline: production order is emission order, and
   `sort_key` is never called at runtime, so the sequence itself is the
   contract.
"""

from __future__ import annotations

import hashlib
import json
from pathlib import Path

from patentlint.check_order import CANONICAL_CHECK_ORDER

ROOT = Path(__file__).resolve().parent.parent
EXPECTED = ROOT / "oracle" / "expected"
BASELINE = ROOT / "testdata" / "order" / "baseline.json"

SECTIONS = ("specification_checks", "claims_checks", "abstract_checks", "drawings_checks")


def main() -> int:
    registry = {
        key: {
            "bucket": int(bucket),
            "bucket_name": bucket.name,
            "group": int(group),
            "group_name": group.name,
            "idx": int(idx),
        }
        for key, (bucket, group, idx) in CANONICAL_CHECK_ORDER.items()
    }
    (EXPECTED / "check_order.json").write_text(
        json.dumps({"count": len(registry), "entries": registry}, indent=1, ensure_ascii=False) + "\n",
        encoding="utf-8",
    )

    baseline = {"registry_count": len(registry), "fixtures": []}
    for path in sorted((EXPECTED / "fixtures").glob("*.json")):
        data = json.loads(path.read_text(encoding="utf-8"))
        entry = {"fixture": path.stem, "sections": {}}
        for section in SECTIONS:
            keys = [c["message_key"] for c in data.get(section) or []]
            unregistered = [k for k in keys if k not in registry]
            violations = []
            prev = None
            for k in keys:
                e = registry.get(k)
                if e is None:
                    continue  # unregistered keys keep their emission slot
                cur = (e["bucket"], e["group"], e["idx"])
                if prev is not None and cur < prev:
                    violations.append({"key": k, "prev": prev, "cur": cur})
                prev = cur
            entry["sections"][section] = {
                "count": len(keys),
                "sha256": hashlib.sha256("\n".join(keys).encode()).hexdigest(),
                "unregistered": unregistered,
                "registry_order_violations": violations,
            }
        baseline["fixtures"].append(entry)

    BASELINE.parent.mkdir(parents=True, exist_ok=True)
    BASELINE.write_text(json.dumps(baseline, indent=1, ensure_ascii=False) + "\n", encoding="utf-8")

    total_checks = sum(s["count"] for f in baseline["fixtures"] for s in f["sections"].values())
    unreg = sorted({
        k
        for f in baseline["fixtures"]
        for s in f["sections"].values()
        for k in s["unregistered"]
    })
    viol = sum(
        len(s["registry_order_violations"])
        for f in baseline["fixtures"]
        for s in f["sections"].values()
    )
    print(
        f"registry={len(registry)} fixtures={len(baseline['fixtures'])} "
        f"checks={total_checks} unregistered={len(unreg)} registry_violations={viol}"
    )
    for k in unreg:
        print("  unregistered:", k)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
