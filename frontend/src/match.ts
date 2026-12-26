// Finding the words to colour. Also runs in a worker, so it uses nothing but
// the language itself.
import type { Colour, Highlight } from "./api";

export interface Rule { re: RegExp; color: Colour }
export interface Span { from: number; to: number; color: Colour }

export function compile(list: Highlight[]): Rule[] {
  return list.flatMap(({ pattern, color, case: exact }) => {
    try { return [{ re: new RegExp(pattern, exact ? "g" : "gi"), color }]; } catch { return []; }
  });
}

/** Where the rules match. The first rule wins where two overlap. */
export function spans(text: string, rules: Rule[]): Span[] {
  const out: Span[] = [];
  for (const { re, color } of rules) {
    re.lastIndex = 0;
    for (let m = re.exec(text); m; m = re.exec(text)) {
      if (!m[0]) { re.lastIndex++; continue; }
      const from = m.index, to = from + m[0].length;
      if (!out.some((s) => from < s.to && to > s.from)) out.push({ from, to, color });
    }
  }
  return out;
}
