export type FaultGuide = {
  id: string; category: string; title: string; symptoms: string; checks: string; causes: string;
  remediation: string; validation: string; triage_path: string; evidence_to_capture: string;
  change_risk_rollback: string; severity: string; escalation: string; vendors: string;
  commands: string; sources: string; confidence: string; last_reviewed: string;
};

export type MatchReason = { kind: "symptom" | "category" | "platform" | "support"; terms: string[] };
export type RankedFault = { guide: FaultGuide; score: number; reasons: MatchReason[] };

const words = (value: string): string[] => value.toLocaleLowerCase().normalize("NFKD")
  .replace(/[\u0300-\u036f]/g, "").match(/[a-z0-9][a-z0-9._/-]*/g) ?? [];
let catalogue: Promise<FaultGuide[]> | undefined;
const loadCatalogue = () => catalogue ??= import("./network_faults.json").then((module) => module.default as FaultGuide[]);

/** Deterministic local catalogue search. Context is only a hint, never proof. */
export async function rankFaults(query: string, context = "", limit = 500): Promise<RankedFault[]> {
  const terms = [...new Set(words(`${query} ${context}`))].filter((word) => word.length > 1).slice(0, 100);
  if (!terms.length) return [];
  const faults = await loadCatalogue();
  const queryTerms = new Set(words(query));
  return faults.map((guide) => {
    const symptom = words(`${guide.title} ${guide.symptoms}`);
    const category = words(guide.category);
    const platform = words(`${guide.vendors} ${guide.commands}`);
    const supporting = words(`${guide.checks} ${guide.causes} ${guide.remediation} ${guide.validation} ${guide.triage_path} ${guide.evidence_to_capture} ${guide.change_risk_rollback} ${guide.escalation} ${guide.confidence} ${guide.sources}`);
    let score = 0;
    const matchedSymptom: string[] = [], matchedCategory: string[] = [], matchedPlatform: string[] = [], matchedSupport: string[] = [];
    for (const term of terms) {
      const isQuery = queryTerms.has(term);
      if (symptom.includes(term)) { score += isQuery ? 5 : 2; matchedSymptom.push(term); }
      if (category.includes(term)) { score += isQuery ? 3 : 1; matchedCategory.push(term); }
      if (platform.includes(term)) { score += isQuery ? 3 : 2; matchedPlatform.push(term); }
      if (supporting.includes(term)) { score += isQuery ? 2 : 1; matchedSupport.push(term); }
    }
    const reasons: MatchReason[] = [];
    if (matchedSymptom.length) reasons.push({ kind: "symptom", terms: [...new Set(matchedSymptom)] });
    if (matchedCategory.length) reasons.push({ kind: "category", terms: [...new Set(matchedCategory)] });
    if (matchedPlatform.length) reasons.push({ kind: "platform", terms: [...new Set(matchedPlatform)] });
    if (matchedSupport.length) reasons.push({ kind: "support", terms: [...new Set(matchedSupport)] });
    return { guide, score, reasons };
  // Ignore a lone weak context hit; a close result needs at least one query
  // term in a primary field or a stronger combination of text evidence.
  }).filter((item) => item.score >= 3)
    .sort((a, b) => b.score - a.score || a.guide.id.localeCompare(b.guide.id))
    .slice(0, Math.max(0, Math.min(500, limit)));
}
