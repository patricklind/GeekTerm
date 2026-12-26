import type { Highlight } from "./api";
import { compile, spans, type Rule } from "./match";

let rules: Rule[] = [];
onmessage = (e: MessageEvent<{ id: number; rules?: Highlight[]; lines?: string[] }>) => {
  const { id, rules: list, lines } = e.data;
  if (list) rules = compile(list);
  if (lines) postMessage({ id, found: lines.map((l) => spans(l, rules)) });
};
