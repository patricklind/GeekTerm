#!/usr/bin/env python3
"""Validate and regenerate the bundled GeekTerm NOC catalogue from its source CSV."""
import csv
import difflib
import hashlib
import json
import pathlib
import re
import sys
import urllib.parse

ROOT = pathlib.Path(__file__).resolve().parents[1]
SOURCE = ROOT / "data/noc/network_faults_v2.csv"
OUTPUT = ROOT / "frontend/src/network_faults.json"
FIELDS = [
    "id", "category", "title", "symptoms", "checks", "causes", "remediation",
    "validation", "triage_path", "evidence_to_capture", "change_risk_rollback",
    "severity", "escalation", "vendors", "commands", "sources", "confidence", "last_reviewed",
]
REQUIRED = ["id", "category", "title", "symptoms", "checks", "causes", "remediation", "validation", "severity"]


def main() -> int:
    with SOURCE.open(encoding="utf-8-sig", newline="") as handle:
        reader = csv.DictReader(handle)
        if reader.fieldnames != FIELDS:
            raise ValueError(f"unexpected columns: {reader.fieldnames}")
        rows = list(reader)
    if len(rows) != 500:
        raise ValueError(f"expected 500 scenarios, found {len(rows)}")
    ids = [row["id"] for row in rows]
    if len(set(ids)) != len(ids):
        raise ValueError("scenario IDs are not unique")
    for row in rows:
        for field in REQUIRED:
            if not row[field].strip():
                raise ValueError(f"{row['id']} has an empty {field}")
        for raw in filter(None, (part.strip() for part in row["sources"].split(";"))):
            url = urllib.parse.urlparse(raw)
            if url.scheme not in {"http", "https"} or not url.netloc:
                raise ValueError(f"{row['id']} has an invalid source URL: {raw}")
        # The source contains context-dependent advisory severities. Preserve each
        # exact value; do not silently coerce it to P1/P2/P3.
        if not re.match(r"^P[1-3](?:\b|\s|$)", row["severity"]):
            raise ValueError(f"{row['id']} has an unrecognized advisory severity: {row['severity']}")
    OUTPUT.write_text(json.dumps(rows, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    digest = hashlib.sha256(SOURCE.read_bytes()).hexdigest()
    normalized_titles: dict[str, list[str]] = {}
    for row in rows:
        normalized_titles.setdefault(" ".join(row["title"].casefold().split()), []).append(row["id"])
    duplicate_titles = [ids for ids in normalized_titles.values() if len(ids) > 1]
    near_titles = []
    titles = [(row["id"], " ".join(row["title"].casefold().split())) for row in rows]
    for index, (left_id, left) in enumerate(titles):
        for right_id, right in titles[index + 1:]:
            if left != right and difflib.SequenceMatcher(None, left, right).ratio() >= 0.90:
                near_titles.append((left_id, right_id))
    print(f"Validated {len(rows)} scenarios; CSV SHA-256 {digest}")
    print(f"Duplicate normalized titles: {len(duplicate_titles)}; near-title pairs >= 0.90: {len(near_titles)}")
    if near_titles:
        print("Near-title examples: " + ", ".join(f"{left}/{right}" for left, right in near_titles[:10]))
    print(f"Wrote {OUTPUT.relative_to(ROOT)}")
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except (OSError, ValueError) as error:
        print(f"NOC catalogue validation failed: {error}", file=sys.stderr)
        raise SystemExit(1)
