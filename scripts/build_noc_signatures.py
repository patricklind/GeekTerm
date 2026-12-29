#!/usr/bin/env python3
"""Build the licensed, deterministic CLI signature matcher resource."""

import csv
import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SOURCE = ROOT / "data/noc/network_log_signatures.csv"
OUTPUT = ROOT / "internal/noc/signatures.json"
FIELDS = {
    "id": "id", "vendor": "vendor", "platform": "platform",
    "subsystem": "subsystem", "message_id": "message_id",
    "pattern": "match_pattern", "template_pattern": "example_log", "event_class": "event_class",
    "fault_type": "fault_type", "meaning": "meaning",
    "safe_next_check": "safe_next_check", "possible_causes": "possible_causes",
    "operator_guidance": "operator_guidance", "source_title": "source_title",
    "source_url": "source_url", "confidence": "confidence",
    "source_license": "source_license", "upstream_commit": "upstream_commit",
    "example_log": "example_log",
}

with SOURCE.open(encoding="utf-8-sig", newline="") as handle:
    rows = list(csv.DictReader(handle))

eligible = [row for row in rows if row["source_license"] == "Apache-2.0"]
if len(rows) != 109 or len(eligible) != 109:
    raise SystemExit(f"expected 109 explicitly licensed parser rows, got {len(rows)} rows, {len(eligible)} Apache-2.0 rows")
for row in eligible:
    if not row["id"].startswith("NPL-") or not row["upstream_commit"] or not row["match_pattern"] or not row["source_url"]:
        raise SystemExit(f"incomplete provenance or matcher for {row['id']}")

def template_pattern(template: str) -> str:
    pieces = re.split(r"(\{[A-Za-z0-9_]+\})", template)
    body = "".join(r"[^\r\n]+?" if re.fullmatch(r"\{[A-Za-z0-9_]+\}", part) else re.escape(part) for part in pieces)
    return r"(?i)(?:^|\s)" + body + r"(?:$|\s)"

records = []
for row in eligible:
    record = {key: row[src] for key, src in FIELDS.items()}
    record["template_pattern"] = template_pattern(row["example_log"])
    records.append(record)

OUTPUT.parent.mkdir(parents=True, exist_ok=True)
OUTPUT.write_text(json.dumps(records, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
print(f"validated and wrote {len(eligible)} licensed match signatures to {OUTPUT.relative_to(ROOT)}")
