import type { Highlight } from "./api";
import { compile, spans, type Rule } from "./match";

let rules: Rule[] = [], kinds: Record<string, Rule[]> = {};
onmessage = (e: MessageEvent<{ id: number; rules?: Highlight[]; kinds?: Record<string, Highlight[]>; kind?: string; lines?: string[] }>) => {
  const { id, rules: list, lines, kind = "" } = e.data;
  if (list) { rules = compile(list); kinds = {}; }
  // The user's own rules come first, so they win over those of the equipment.
  for (const [k, l] of Object.entries(e.data.kinds ?? {})) kinds[k] = [...rules, ...compile(l)];
  if (lines) postMessage({ id, found: lines.map((l) => spans(l, kinds[kind] ?? rules)) });
};
