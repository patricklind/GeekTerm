import { expect, test } from "vitest";
import css from "./style.css?raw";

// What is read must stand out from what it lies on, in both themes. The limits
// are those of WCAG 2: 4.5 for text, 3 for the edge of a field and for signs.
const tokens = (start: string) => Object.fromEntries([...css.slice(css.indexOf(start)).split("}")[0].matchAll(/--([\w-]+):\s*(#[\da-f]{3,8})/g)].map((m) => [m[1], m[2]]));
const light = (hex: string) => {
  const full = hex.length === 4 ? [...hex.slice(1)].map((c) => c + c).join("") : hex.slice(1);
  const [r, g, b] = [0, 2, 4].map((i) => parseInt(full.slice(i, i + 2), 16) / 255).map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const contrast = (a: string, b: string) => { const [x, y] = [light(a), light(b)].sort((m, n) => n - m); return (x + 0.05) / (y + 0.05); };
const PAIRS: [string, string[], number][] = [
  ["text", ["bg", "panel", "raised", "field", "pick", "term"], 7],
  ["dim", ["bg", "panel", "raised", "field", "term"], 4.5],
  ["accent", ["bg", "panel", "raised", "soft"], 4.5],
  ["bad", ["bg", "panel", "raised"], 4.5],
  ["warn", ["bg", "panel", "raised"], 4.5],
  ["on-accent", ["accent"], 4.5],
  ["edge", ["bg", "panel", "raised", "field"], 3],
  ["accent", ["pick", "field"], 3],
];

test.each([["dark", ":root {"], ["light", ':root[data-theme="light"] {']])("the colours of the %s theme can be read", (_, start) => {
  const all = { ...tokens(":root {"), ...tokens(start) };
  const weak = PAIRS.flatMap(([on, under, least]) => under.map((u) => [`${on} on ${u}`, contrast(all[on], all[u]), least] as const)).filter(([, got, least]) => !(got >= least));
  expect(weak).toEqual([]);
  expect(contrast("#fff", all.badbg)).toBeGreaterThanOrEqual(4.5);
  expect(contrast("#fff", all.prod)).toBeGreaterThanOrEqual(4.5);
  for (const u of ["term", "panel", "bg"]) expect(contrast(all.prod, all[u])).toBeGreaterThanOrEqual(3);
});
