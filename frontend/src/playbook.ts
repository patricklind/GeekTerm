import faults from "./network_faults.json";
import type { Finding } from "./diagnostics";

export type FaultGuide = (typeof faults)[number];

const phrases: Array<{ match: RegExp; ids: string[] }> = [
  { match: /optical|rx power/i, ids: ["NOC-0004"] },
  { match: /interface is down/i, ids: ["NOC-0001"] },
  { match: /error-disabled/i, ids: ["NOC-0006"] },
  { match: /errors or dropped traffic/i, ids: ["NOC-0002", "NOC-0003"] },
];

/** Local lookup into the user-provided fault reference; it does not fetch or run commands. */
export function relatedGuides(finding: Finding, limit = 3): FaultGuide[] {
  const rule = phrases.find((item) => item.match.test(finding.title));
  if (!rule) return [];
  return rule.ids.map((id) => faults.find((fault) => fault.id === id)).filter((fault): fault is FaultGuide => !!fault).slice(0, limit);
}
